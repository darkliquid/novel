package beats

import (
	"context"
	"encoding/binary"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/darkliquid/novel/pkg/core"
	"github.com/darkliquid/novel/pkg/linker"
)

type mockEncoderRunner struct {
	inputs     []string
	lastReq    ForwardRequest
	scoreFn    func(req ForwardRequest) []float32
	closed     bool
	errOnRun   error
	invokedCnt int
}

func (m *mockEncoderRunner) InputNames() []string {
	return m.inputs
}

func (m *mockEncoderRunner) Run(_ context.Context, req ForwardRequest) (ForwardOutput, error) {
	m.invokedCnt++
	m.lastReq = req
	if m.errOnRun != nil {
		return ForwardOutput{}, m.errOnRun
	}
	return ForwardOutput{TokenScores: m.scoreFn(req)}, nil
}

func (m *mockEncoderRunner) Close() error {
	m.closed = true
	return nil
}

func writeTestWordPieceJSON(t *testing.T, dir string) string {
	t.Helper()
	tokPath := filepath.Join(dir, "tokenizer.json")
	content := `{
  "added_tokens": [
    {"id": 0, "content": "[PAD]", "special": true},
    {"id": 1, "content": "[UNK]", "special": true},
    {"id": 2, "content": "[CLS]", "special": true},
    {"id": 3, "content": "[SEP]", "special": true},
    {"id": 4, "content": "[ENT:CHARACTER]", "special": true},
    {"id": 5, "content": "[ENT:LOCATION]", "special": true}
  ],
  "normalizer": {"type": "BertNormalizer", "lowercase": true},
  "model": {
    "type": "WordPiece",
    "unk_token": "[UNK]",
    "continuing_subword_prefix": "##",
    "vocab": {
      "[PAD]": 0,
      "[UNK]": 1,
      "[CLS]": 2,
      "[SEP]": 3,
      "[ENT:CHARACTER]": 4,
      "[ENT:LOCATION]": 5,
      "kael": 6,
      "unlock": 7,
      "##ed": 8,
      "the": 9,
      "iron": 10,
      "gate": 11,
      "rain": 12,
      "fell": 13,
      "softly": 14,
      "quiet": 15,
      "##ly": 16,
      "élan": 17,
      "café": 18,
      ".": 19,
      ",": 20,
      "in": 21
    }
  }
}`
	if err := os.WriteFile(tokPath, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return tokPath
}

func TestTokenizerWordPieceUnigramAndVocabTxt(t *testing.T) {
	t.Parallel()

	t.Run("WordPiece tokenizer.json with subword UTF-8 byte offsets", func(t *testing.T) {
		t.Parallel()
		tokPath := writeTestWordPieceJSON(t, t.TempDir())
		tok, err := LoadTokenizer(tokPath)
		if err != nil {
			t.Fatalf("LoadTokenizer: %v", err)
		}
		text := "Kael unlocked Élan café."
		subwords := tok.Encode(text, 32)
		if len(subwords) < 6 {
			t.Fatalf("expected >=6 subwords, got %+v", subwords)
		}
		if !subwords[0].IsSpecial || subwords[0].ID != 2 {
			t.Fatalf("expected [CLS]=2 at index 0, got %+v", subwords[0])
		}
		if !subwords[len(subwords)-1].IsSpecial || subwords[len(subwords)-1].ID != 3 {
			t.Fatalf("expected [SEP]=3 at end, got %+v", subwords[len(subwords)-1])
		}
		for _, sw := range subwords {
			if sw.IsSpecial {
				continue
			}
			if sw.StartByte < 0 || sw.EndByte > len(text) || sw.StartByte >= sw.EndByte {
				t.Fatalf("invalid byte span on subword %+v for %q", sw, text)
			}
		}
		// "unlocked" must split into "unlock" (7) + "##ed" (8).
		if subwords[2].ID != 7 || subwords[3].ID != 8 {
			t.Fatalf("expected 'unlocked' -> [7, 8], got %+v", subwords[2:4])
		}
	})

	t.Run("Unigram tokenizer.json array vocab", func(t *testing.T) {
		t.Parallel()
		uniPath := filepath.Join(t.TempDir(), "unigram.json")
		uniJSON := `{
  "added_tokens": [
    {"id": 0, "content": "<s>", "special": true},
    {"id": 1, "content": "</s>", "special": true},
    {"id": 2, "content": "<unk>", "special": true}
  ],
  "normalizer": {"type": "Lowercase"},
  "model": {
    "type": "Unigram",
    "unk_id": 2,
    "vocab": [
      ["<s>", 0.0],
      ["</s>", 0.0],
      ["<unk>", 0.0],
      ["▁kael", -1.2],
      ["▁ran", -1.5]
    ]
  }
}`
		if err := os.WriteFile(uniPath, []byte(uniJSON), 0o600); err != nil {
			t.Fatal(err)
		}
		tok, err := LoadTokenizer(uniPath)
		if err != nil {
			t.Fatalf("LoadTokenizer unigram: %v", err)
		}
		subwords := tok.Encode("Kael ran", 16)
		if len(subwords) != 4 || subwords[1].ID != 3 || subwords[2].ID != 4 {
			t.Fatalf("unexpected unigram encoding: %+v", subwords)
		}
	})

	t.Run("vocab.txt loader and ResolveTokenizerPath", func(t *testing.T) {
		t.Parallel()
		subDir := filepath.Join(t.TempDir(), "vtxt")
		if err := os.MkdirAll(subDir, 0o750); err != nil {
			t.Fatal(err)
		}
		vPath := filepath.Join(subDir, "vocab.txt")
		if err := os.WriteFile(vPath, []byte("[PAD]\n[UNK]\n[CLS]\n[SEP]\nkael\nran\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		resolved := ResolveTokenizerPath(filepath.Join(subDir, "model.onnx"), "")
		if resolved != vPath {
			t.Fatalf("ResolveTokenizerPath = %q, want %q", resolved, vPath)
		}
		tok, err := LoadTokenizer(vPath)
		if err != nil {
			t.Fatalf("LoadTokenizer vocab.txt: %v", err)
		}
		subwords := tok.Encode("Kael ran", 16)
		if len(subwords) != 4 || subwords[1].ID != 4 || subwords[2].ID != 5 {
			t.Fatalf("unexpected vocab.txt encoding: %+v", subwords)
		}
	})
}

func TestAlignSubwordFeaturesAndInlineAnnotations(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	tok, err := LoadTokenizer(writeTestWordPieceJSON(t, dir))
	if err != nil {
		t.Fatal(err)
	}
	text := "Kael unlocked the Iron Gate."
	mentions := []linker.Mention{
		makeTestMention(text, "kael", core.NoteTypeCharacter, "Kael", "Kael"),
		makeTestMention(text, "iron-gate", core.NoteTypeLocation, "Iron Gate", "Iron Gate"),
	}
	in := tagInput(text, mentions)
	subwords := tok.Encode(text, 32)
	posIDs, entIDs, depIDs := AlignSubwordFeatures(subwords, in)
	if len(posIDs) != len(subwords) || len(entIDs) != len(subwords) || len(depIDs) != len(subwords) {
		t.Fatalf("feature length mismatch")
	}
	// Index 1 is "kael" -> character entity.
	if entIDs[1] != EntityIDCharacter {
		t.Fatalf("entIDs[1] (kael) = %d, want %d", entIDs[1], EntityIDCharacter)
	}
	// Index 2 & 3 are "unlock" + "##ed" -> verb root.
	if depIDs[2] != DepIDRoot || depIDs[3] != DepIDRoot {
		t.Fatalf("expected verb root dep on unlocked subwords, got %v", depIDs)
	}

	annotated, posMap := BuildInlineAnnotatedText(in)
	if !strings.Contains(annotated, "[ENT:CHARACTER] Kael") ||
		!strings.Contains(annotated, "[ENT:LOCATION] Iron Gate") {
		t.Fatalf("unexpected inline annotated text: %q", annotated)
	}
	if len(posMap) != len(annotated)+1 {
		t.Fatalf("posMap len = %d, want %d", len(posMap), len(annotated)+1)
	}
}

func TestONNXSummarizerWithMockRunner(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	tok, err := LoadTokenizer(writeTestWordPieceJSON(t, dir))
	if err != nil {
		t.Fatal(err)
	}

	text := "Rain fell softly. Kael unlocked the quiet Iron Gate."
	mentions := []linker.Mention{
		makeTestMention(text, "kael", core.NoteTypeCharacter, "Kael", "Kael"),
		makeTestMention(text, "iron-gate", core.NoteTypeLocation, "Iron Gate", "Iron Gate"),
	}
	in := tagInput(text, mentions)

	runner := &mockEncoderRunner{
		inputs: []string{"input_ids", "attention_mask", "pos_ids", "entity_ids", "dep_ids"},
		scoreFn: func(req ForwardRequest) []float32 {
			scores := make([]float32, req.SeqLen)
			for i := range req.SeqLen {
				// Score entity-bearing tokens high and atmospheric tokens low.
				if req.EntityIDs[i] != EntityIDNone {
					scores[i] = 0.95
				} else {
					scores[i] = 0.10
				}
			}
			return scores
		},
	}

	sum := NewONNXSummarizerWithRunner(Config{SalienceThreshold: 0.45}, tok, runner)
	res, err := sum.Summarize(context.Background(), in)
	if err != nil {
		t.Fatalf("Summarize: %v", err)
	}
	if runner.invokedCnt != 1 {
		t.Fatalf("expected single forward pass, got %d invocations", runner.invokedCnt)
	}
	if res.Source != SourceONNXEncoder {
		t.Fatalf("Source = %q, want %q", res.Source, SourceONNXEncoder)
	}
	if len(res.Beats) != 1 || res.Beats[0] != "Kael unlocked Iron Gate" {
		t.Fatalf("expected only high-salience cleaned beat, got %v", res.Beats)
	}
	if res.OneLiner != "Kael unlocked Iron Gate." {
		t.Fatalf("OneLiner = %q, want %q", res.OneLiner, "Kael unlocked Iron Gate.")
	}
	if err := sum.Close(); err != nil || !runner.closed {
		t.Fatalf("Close: err=%v closed=%v", err, runner.closed)
	}
}

func TestONNXSummarizerInlineAnnotationsAndLogitConversion(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	tok, err := LoadTokenizer(writeTestWordPieceJSON(t, dir))
	if err != nil {
		t.Fatal(err)
	}

	text := "Kael unlocked the quiet Iron Gate."
	mentions := []linker.Mention{
		makeTestMention(text, "kael", core.NoteTypeCharacter, "Kael", "Kael"),
		makeTestMention(text, "iron-gate", core.NoteTypeLocation, "Iron Gate", "Iron Gate"),
	}
	runner := &mockEncoderRunner{
		inputs: []string{"input_ids", "attention_mask"},
		scoreFn: func(req ForwardRequest) []float32 {
			scores := make([]float32, req.SeqLen)
			for i := range scores {
				scores[i] = 0.85
			}
			return scores
		},
	}
	sum := NewONNXSummarizerWithRunner(Config{InlineAnnotations: true}, tok, runner)
	res, err := sum.Summarize(context.Background(), tagInput(text, mentions))
	if err != nil {
		t.Fatalf("Summarize inline: %v", err)
	}
	// Verify [ENT:CHARACTER] token ID (4) was injected into input_ids.
	if !slices.Contains(runner.lastReq.InputIDs, 4) {
		t.Fatalf("expected inline [ENT:CHARACTER] token ID 4 in input_ids: %v", runner.lastReq.InputIDs)
	}
	if len(res.Beats) != 1 || res.Beats[0] != "Kael unlocked Iron Gate" {
		t.Fatalf("unexpected inline beats: %v", res.Beats)
	}

	// Verify 2-class softmax and 1-channel sigmoid logit conversions.
	probs2 := logitsToTokenProbs([]float32{-2.0, 2.0, 3.0, -3.0}, []int64{1, 2, 2}, 2)
	if probs2[0] <= 0.9 || probs2[1] >= 0.1 {
		t.Fatalf("unexpected binary softmax probs: %v", probs2)
	}
	probs1 := logitsToTokenProbs([]float32{0.0, 4.0}, []int64{1, 2}, 2)
	if math.Abs(float64(probs1[0])-0.5) > 1e-5 || probs1[1] <= 0.95 {
		t.Fatalf("unexpected sigmoid probs: %v", probs1)
	}
}

func TestNewSummarizerFallbackWhenModelMissing(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	// Empty model path -> heuristic directly.
	sEmpty := NewSummarizer(Config{})
	resEmpty, err := sEmpty.Summarize(ctx, ParagraphInput{Text: "Kael opened the gate."})
	if err != nil {
		t.Fatalf("Summarize empty model: %v", err)
	}
	if resEmpty.Source != SourceHeuristic || len(resEmpty.Beats) == 0 {
		t.Fatalf("unexpected empty-model result: %+v", resEmpty)
	}

	// Non-existent model path -> graceful fallback to heuristic without error.
	sMissing := NewSummarizer(Config{
		ModelPath: filepath.Join(t.TempDir(), "does-not-exist.onnx"),
	})
	resMissing, err := sMissing.Summarize(ctx, ParagraphInput{Text: "Kael opened the gate."})
	if err != nil {
		t.Fatalf("Summarize missing model: %v", err)
	}
	if resMissing.Source != SourceHeuristic || len(resMissing.Beats) == 0 {
		t.Fatalf("expected heuristic fallback for missing model, got %+v", resMissing)
	}
	if closer, ok := sMissing.(interface{ Close() error }); ok {
		if cErr := closer.Close(); cErr != nil {
			t.Fatalf("Close fallback: %v", cErr)
		}
	}
}

// TestONNXSummarizerLiveORT exercises the real purego libonnxruntime dynamic loader
// against a minimal programmatic ONNX opset-13 graph when libonnxruntime is installed.
func TestONNXSummarizerLiveORT(t *testing.T) {
	t.Parallel()
	if FindORTLibrary("") == "" {
		t.Skip("libonnxruntime shared library not installed on host")
	}

	dir := t.TempDir()
	tokPath := writeTestWordPieceJSON(t, dir)
	modelPath := filepath.Join(dir, "tiny_salience.onnx")
	if err := os.WriteFile(modelPath, buildMinimalEntitySalienceONNX(), 0o600); err != nil {
		t.Fatal(err)
	}

	sum, err := NewONNXSummarizer(Config{
		ModelPath:         modelPath,
		TokenizerPath:     tokPath,
		SalienceThreshold: 0.55,
	})
	if err != nil {
		t.Fatalf("NewONNXSummarizer live ORT: %v", err)
	}
	defer func() { _ = sum.Close() }()

	text := "Rain fell softly. Kael unlocked the quiet Iron Gate."
	mentions := []linker.Mention{
		makeTestMention(text, "kael", core.NoteTypeCharacter, "Kael", "Kael"),
		makeTestMention(text, "iron-gate", core.NoteTypeLocation, "Iron Gate", "Iron Gate"),
	}
	res, err := sum.Summarize(context.Background(), tagInput(text, mentions))
	if err != nil {
		t.Fatalf("live ORT Summarize: %v", err)
	}
	if res.Source != SourceONNXEncoder {
		t.Fatalf("Source = %q, want %q", res.Source, SourceONNXEncoder)
	}
	// Because entity_ids are > 0 on "Kael" and "Iron Gate" (sigmoid >= 0.73) and 0 on "Rain fell softly"
	// (sigmoid == 0.50 < 0.55), the live ONNX graph selects only the Kael clause.
	if len(res.Beats) != 1 || res.Beats[0] != "Kael unlocked Iron Gate" {
		t.Fatalf("live ORT Beats = %v, want [Kael unlocked Iron Gate]", res.Beats)
	}
	if res.OneLiner != "Kael unlocked Iron Gate." {
		t.Fatalf("live ORT OneLiner = %q, want %q", res.OneLiner, "Kael unlocked Iron Gate.")
	}
}

// buildMinimalEntitySalienceONNX builds a valid ONNX opset-13 ModelProto in pure protobuf wire
// bytes with inputs (input_ids, attention_mask, entity_ids : int64[1, seq_len]) and output
// logits = Cast(entity_ids, FLOAT) : float32[1, seq_len].
func buildMinimalEntitySalienceONNX() []byte {
	var pb []byte

	// NodeProto: Cast(input=["entity_ids"], output=["logits"], op_type="Cast", attr=[to=1 (FLOAT)])
	attrTo := append(pbString(1, "to"), pbVarintField(3, 1)...)
	attrTo = append(attrTo, pbVarintField(20, 2)...) // AttributeProto.INT = 2
	var castNode []byte
	castNode = append(castNode, pbString(1, "entity_ids")...)
	castNode = append(castNode, pbString(2, "logits")...)
	castNode = append(castNode, pbString(4, "Cast")...)
	castNode = append(castNode, pbBytes(5, attrTo)...)

	// Helper to build ValueInfoProto for a 2D tensor [1, "seq"] of elemType.
	makeTensorVI := func(name string, elemType uint64) []byte {
		dim0 := pbVarintField(1, 1) // dim_value = 1
		dim1 := pbString(2, "seq")  // dim_param = "seq"
		var shape []byte
		shape = append(shape, pbBytes(1, dim0)...)
		shape = append(shape, pbBytes(1, dim1)...)
		var tensorType []byte
		tensorType = append(tensorType, pbVarintField(1, elemType)...)
		tensorType = append(tensorType, pbBytes(2, shape)...)
		typeProto := pbBytes(1, tensorType)
		var vi []byte
		vi = append(vi, pbString(1, name)...)
		vi = append(vi, pbBytes(2, typeProto)...)
		return vi
	}

	// GraphProto: nodes, name, inputs (int64=7), output (float=1).
	var graph []byte
	graph = append(graph, pbBytes(1, castNode)...)
	graph = append(graph, pbString(2, "novel_beats_test")...)
	graph = append(graph, pbBytes(11, makeTensorVI("input_ids", 7))...)
	graph = append(graph, pbBytes(11, makeTensorVI("attention_mask", 7))...)
	graph = append(graph, pbBytes(11, makeTensorVI("entity_ids", 7))...)
	graph = append(graph, pbBytes(12, makeTensorVI("logits", 1))...)

	// OperatorSetIdProto: domain="" version=13.
	opset := pbVarintField(2, 13)

	// ModelProto: ir_version=7, opset_import=[13], graph.
	pb = append(pb, pbVarintField(1, 7)...)
	pb = append(pb, pbBytes(7, graph)...)
	pb = append(pb, pbBytes(8, opset)...)
	return pb
}

func pbVarint(v uint64) []byte {
	var buf [binary.MaxVarintLen64]byte
	n := binary.PutUvarint(buf[:], v)
	return buf[:n]
}

func pbVarintField(field uint64, val uint64) []byte {
	out := pbVarint(field << 3)
	return append(out, pbVarint(val)...)
}

func pbBytes(field uint64, data []byte) []byte {
	out := pbVarint((field << 3) | 2)
	out = append(out, pbVarint(uint64(len(data)))...)
	return append(out, data...)
}

func pbString(field uint64, s string) []byte {
	return pbBytes(field, []byte(s))
}
