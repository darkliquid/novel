package beats

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
)

const (
	onnxMeanPoolWeight = 0.7
	onnxMaxPoolWeight  = 0.3
)

// ForwardRequest carries a single non-autoregressive encoder forward-pass input batch (batch=1).
type ForwardRequest struct {
	InputIDs      []int64
	AttentionMask []int64
	TokenTypeIDs  []int64
	POSIDs        []int64
	EntityIDs     []int64
	DepIDs        []int64
	SeqLen        int
}

// ForwardOutput holds per-token salience probabilities in [0, 1] from one encoder forward pass.
type ForwardOutput struct {
	TokenScores []float32
}

// EncoderRunner isolates single-pass encoder inference so ONNX Runtime loading can be
// swapped or mocked in unit tests without requiring libonnxruntime on CI hosts.
type EncoderRunner interface {
	InputNames() []string
	Run(ctx context.Context, req ForwardRequest) (ForwardOutput, error)
	Close() error
}

// ONNXSummarizer runs a single forward pass of an INT8/FP32 encoder-only token/span
// classifier and routes selected clauses through the deterministic Go beat compressor.
type ONNXSummarizer struct {
	cfg       Config
	tokenizer *Tokenizer
	runner    EncoderRunner
	heuristic *HeuristicSummarizer
}

// NewONNXSummarizer opens the configured .onnx model and tokenizer via purego ONNX Runtime.
func NewONNXSummarizer(cfg Config) (*ONNXSummarizer, error) {
	modelPath := strings.TrimSpace(cfg.ModelPath)
	if modelPath == "" {
		return nil, errors.New("beats: onnx model path is empty")
	}
	tokPath := ResolveTokenizerPath(modelPath, cfg.TokenizerPath)
	if tokPath == "" {
		return nil, fmt.Errorf("beats: tokenizer.json or vocab.txt not found alongside %q", modelPath)
	}
	tok, err := LoadTokenizer(tokPath)
	if err != nil {
		return nil, err
	}
	runner, err := newORTRunner(modelPath, cfg.ORTLibraryPath)
	if err != nil {
		return nil, err
	}
	return NewONNXSummarizerWithRunner(cfg, tok, runner), nil
}

// NewONNXSummarizerWithRunner constructs an ONNXSummarizer with an injected Tokenizer and EncoderRunner.
func NewONNXSummarizerWithRunner(cfg Config, tok *Tokenizer, runner EncoderRunner) *ONNXSummarizer {
	return &ONNXSummarizer{
		cfg:       cfg,
		tokenizer: tok,
		runner:    runner,
		heuristic: NewHeuristicSummarizer(cfg),
	}
}

// ConfigSignature returns a stable cache key for this ONNX summarizer configuration.
func (o *ONNXSummarizer) ConfigSignature() string {
	if o == nil {
		return SourceONNXEncoder
	}
	return SourceONNXEncoder + "|" + o.cfg.CacheSignature()
}

// Summarize executes one encoder forward pass and returns cleaned beats and a one-sentence summary.
func (o *ONNXSummarizer) Summarize(ctx context.Context, in ParagraphInput) (SummaryResult, error) {
	det, err := o.SummarizeDetailed(ctx, in)
	if err != nil {
		return SummaryResult{}, err
	}
	return det.SummaryResult, nil
}

// SummarizeDetailed executes one encoder forward pass, maps token salience back to candidate
// clauses, compresses selected clauses deterministically, and returns structured beat pieces.
func (o *ONNXSummarizer) SummarizeDetailed(ctx context.Context, in ParagraphInput) (DetailedResult, error) {
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return DetailedResult{}, err
		}
	}
	if o == nil || o.runner == nil || o.tokenizer == nil {
		return DetailedResult{}, errors.New("beats: onnx summarizer is not initialized")
	}
	if strings.TrimSpace(in.Text) == "" && len(in.Tokens) == 0 && len(in.DialogueSpans) == 0 {
		return DetailedResult{
			Source: SourceONNXEncoder,
		}, nil
	}

	prepared := o.heuristic.prepareInput(in)
	clauses := extractCandidateClauses(prepared)
	if len(clauses) == 0 {
		return DetailedResult{
			Source: SourceONNXEncoder,
		}, nil
	}

	req, subwords := o.buildForwardRequest(prepared)
	if req.SeqLen == 0 {
		return DetailedResult{
			Source: SourceONNXEncoder,
		}, nil
	}
	out, err := o.runner.Run(ctx, req)
	if err != nil {
		return DetailedResult{}, err
	}

	return o.selectAndCleanClauses(clauses, subwords, out.TokenScores), nil
}

func (o *ONNXSummarizer) buildForwardRequest(in ParagraphInput) (ForwardRequest, []SubwordToken) {
	maxSeq := o.cfg.MaxSeqLen
	if maxSeq <= 0 {
		maxSeq = defaultMaxSeqLen
	}

	textForTok := in.Text
	var posMap []int
	if o.shouldUseInlineAnnotations() {
		textForTok, posMap = BuildInlineAnnotatedText(in)
	}

	subwords := o.tokenizer.Encode(textForTok, maxSeq)
	if len(posMap) > 0 {
		for i := range subwords {
			if subwords[i].IsSpecial {
				continue
			}
			if subwords[i].StartByte >= 0 && subwords[i].StartByte < len(posMap) {
				subwords[i].StartByte = posMap[subwords[i].StartByte]
			}
			if subwords[i].EndByte >= 0 && subwords[i].EndByte < len(posMap) {
				subwords[i].EndByte = posMap[subwords[i].EndByte]
			}
		}
	}

	n := len(subwords)
	inputIDs := make([]int64, n)
	attnMask := make([]int64, n)
	tokTypeIDs := make([]int64, n)
	for i, sw := range subwords {
		inputIDs[i] = sw.ID
		attnMask[i] = 1
	}
	posIDs, entityIDs, depIDs := AlignSubwordFeatures(subwords, in)

	return ForwardRequest{
		InputIDs:      inputIDs,
		AttentionMask: attnMask,
		TokenTypeIDs:  tokTypeIDs,
		POSIDs:        posIDs,
		EntityIDs:     entityIDs,
		DepIDs:        depIDs,
		SeqLen:        n,
	}, subwords
}

func (o *ONNXSummarizer) shouldUseInlineAnnotations() bool {
	if !o.cfg.InlineAnnotations {
		return false
	}
	for _, name := range o.runner.InputNames() {
		if name == "entity_ids" || name == "pos_ids" {
			return false
		}
	}
	return true
}

func (o *ONNXSummarizer) selectAndCleanClauses(
	clauses []candidateClause,
	subwords []SubwordToken,
	tokenScores []float32,
) DetailedResult {
	threshold := o.cfg.SalienceThreshold
	if threshold <= 0 {
		threshold = defaultSalienceThreshold
	}

	scored := make([]scoredClause, 0, len(clauses))
	for i, cl := range clauses {
		salience := poolClauseSalience(cl, subwords, tokenScores)
		beat, ok := compressClause(cl, salience)
		if !ok {
			continue
		}
		scored = append(scored, scoredClause{
			origIdx:    i,
			sentIdx:    cl.sentIdx,
			isDialogue: hasDialogueUnit(cl.units),
			score:      salience,
			beat:       beat,
		})
	}
	scored = coalesceElaborationClauses(scored)
	if len(scored) == 0 {
		return DetailedResult{
			Source: SourceONNXEncoder,
		}
	}

	kept := make([]scoredClause, 0, len(scored))
	for _, sc := range scored {
		if sc.score >= threshold {
			kept = append(kept, sc)
		}
	}
	if len(kept) == 0 {
		best := slices.MaxFunc(scored, compareScoredClause)
		kept = []scoredClause{best}
	}
	if o.cfg.MaxBeats > 0 && len(kept) > o.cfg.MaxBeats {
		slices.SortStableFunc(kept, func(a, b scoredClause) int {
			if c := cmp.Compare(b.score, a.score); c != 0 {
				return c
			}
			return cmp.Compare(a.origIdx, b.origIdx)
		})
		kept = kept[:o.cfg.MaxBeats]
		slices.SortFunc(kept, func(a, b scoredClause) int {
			return cmp.Compare(a.origIdx, b.origIdx)
		})
	}

	beats := make([]string, len(kept))
	rendered := make([]RenderedBeat, len(kept))
	bestIdx := 0
	for i, sc := range kept {
		beats[i] = sc.beat.Text
		rendered[i] = sc.beat
		if sc.score > kept[bestIdx].score {
			bestIdx = i
		}
	}
	return DetailedResult{
		Beats:    beats,
		OneLiner: formatOneLiner(kept[bestIdx].beat),
		Source:   SourceONNXEncoder,
		Rendered: rendered,
	}
}

func poolClauseSalience(cl candidateClause, subwords []SubwordToken, scores []float32) float64 {
	var (
		sum   float64
		peak  float64
		count int
	)
	for i, sw := range subwords {
		if i >= len(scores) || sw.IsSpecial || sw.EndByte <= sw.StartByte {
			continue
		}
		if sw.StartByte < cl.endByte && sw.EndByte > cl.startByte {
			val := float64(scores[i])
			sum += val
			if val > peak {
				peak = val
			}
			count++
		}
	}
	if count == 0 {
		return 0
	}
	mean := sum / float64(count)
	return onnxMeanPoolWeight*mean + onnxMaxPoolWeight*peak
}

// Close releases underlying ONNX Runtime session resources.
func (o *ONNXSummarizer) Close() error {
	if o == nil || o.runner == nil {
		return nil
	}
	return o.runner.Close()
}

// FallbackSummarizer attempts the configured ONNX encoder lazily and falls back
// gracefully to HeuristicSummarizer when the model or runtime library is absent.
type FallbackSummarizer struct {
	cfg       Config
	heuristic *HeuristicSummarizer

	mu          sync.Mutex
	initialized bool
	onnx        *ONNXSummarizer
}

// NewSummarizer returns HeuristicSummarizer when cfg.ModelPath is empty, or a
// FallbackSummarizer that lazily loads ONNXSummarizer and degrades cleanly to
// HeuristicSummarizer if the model or libonnxruntime is unavailable.
func NewSummarizer(cfg Config) Summarizer {
	if strings.TrimSpace(cfg.ModelPath) == "" {
		return NewHeuristicSummarizer(cfg)
	}
	return &FallbackSummarizer{
		cfg:       cfg,
		heuristic: NewHeuristicSummarizer(cfg),
	}
}

// ConfigSignature exposes the underlying configuration cache key for downstream caches.
func (f *FallbackSummarizer) ConfigSignature() string {
	return f.cfg.CacheSignature()
}

// Summarize delegates to ONNXSummarizer when available and falls back to HeuristicSummarizer.
func (f *FallbackSummarizer) Summarize(ctx context.Context, in ParagraphInput) (SummaryResult, error) {
	det, err := f.SummarizeDetailed(ctx, in)
	if err != nil {
		return SummaryResult{}, err
	}
	return det.SummaryResult, nil
}

// SummarizeDetailed delegates to ONNXSummarizer when available and falls back to HeuristicSummarizer.
func (f *FallbackSummarizer) SummarizeDetailed(ctx context.Context, in ParagraphInput) (DetailedResult, error) {
	if onnx := f.getONNX(); onnx != nil {
		res, err := onnx.SummarizeDetailed(ctx, in)
		if err == nil {
			return res, nil
		}
	}
	return f.heuristic.SummarizeDetailed(ctx, in)
}

func (f *FallbackSummarizer) getONNX() *ONNXSummarizer {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.initialized {
		f.initialized = true
		if s, err := NewONNXSummarizer(f.cfg); err == nil {
			f.onnx = s
		}
	}
	return f.onnx
}

// Close releases any lazily loaded ONNX Runtime session.
func (f *FallbackSummarizer) Close() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.onnx == nil {
		return nil
	}
	err := f.onnx.Close()
	f.onnx = nil
	return err
}
