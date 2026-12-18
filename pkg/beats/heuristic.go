package beats

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	"github.com/darkliquid/novel/pkg/core"
	"github.com/darkliquid/novel/pkg/lint/forensic"
	"github.com/darkliquid/novel/pkg/nlp"
)

const (
	beatTagSep = " — "

	scoreEntityBase        = 2.6
	scoreEntityExtra       = 0.7
	scoreEntityCap         = 4.0
	scoreProperNoun        = 1.0
	scoreFiniteActionVerb  = 1.8
	scoreLinkingOrModal    = 1.1
	scoreParticipleVerb    = 0.8
	scoreVerblessFragment  = 0.3
	scoreSVOComplete       = 1.2
	scoreDialogueBase      = 1.6
	scoreDialogueRich      = 0.5
	scorePositionFirst     = 0.5
	scorePositionLast      = 0.35
	penaltyHedgingClause   = -3.0
	penaltySubordinateLead = -0.6

	minRichDialogueWords    = 3
	adaptiveKeepAllLimit    = 4
	adaptiveMinKeptClauses  = 4
	adaptiveMaxBeatsNum     = 2
	adaptiveMaxBeatsDen     = 3
	adaptiveRelScoreFloor   = 0.35
	minPositiveClauseScore  = 0.0
	dialogueTagMinSplitLen  = 2
	sentencePunctLookbackOk = true
)

// HeuristicSummarizer is the default offline, dependency- and POS-aware extractive
// paragraph summarizer requiring zero external model files.
type HeuristicSummarizer struct {
	cfg    Config
	mu     sync.Mutex
	tagger *nlp.Tagger
	seg    *forensic.Segmenter
}

// NewHeuristicSummarizer constructs a deterministic heuristic Summarizer.
func NewHeuristicSummarizer(cfg Config) *HeuristicSummarizer {
	return &HeuristicSummarizer{cfg: cfg}
}

// ConfigSignature returns a stable cache key for this heuristic summarizer configuration.
func (h *HeuristicSummarizer) ConfigSignature() string {
	if h == nil {
		return SourceHeuristic
	}
	return SourceHeuristic + "|" + h.cfg.CacheSignature()
}

// Summarize condenses a single paragraph into crisp beats and a one-sentence summary.
func (h *HeuristicSummarizer) Summarize(ctx context.Context, in ParagraphInput) (SummaryResult, error) {
	det, err := h.SummarizeDetailed(ctx, in)
	if err != nil {
		return SummaryResult{}, err
	}
	return det.SummaryResult, nil
}

// SummarizeDetailed returns both SummaryResult and structured piece metadata for
// mention and separator span remapping.
func (h *HeuristicSummarizer) SummarizeDetailed(ctx context.Context, in ParagraphInput) (DetailedResult, error) {
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return DetailedResult{}, err
		}
	}
	if strings.TrimSpace(in.Text) == "" && len(in.Tokens) == 0 && len(in.DialogueSpans) == 0 {
		return DetailedResult{
			Source: SourceHeuristic,
		}, nil
	}

	prepared := h.prepareInput(in)
	clauses := extractCandidateClauses(prepared)
	if len(clauses) == 0 {
		return DetailedResult{
			Source: SourceHeuristic,
		}, nil
	}

	scored := make([]scoredClause, 0, len(clauses))
	for i, cl := range clauses {
		inheritedSubj := i > 0 && clauses[i-1].sentIdx == cl.sentIdx
		sc := scoreClause(cl, i, len(clauses), inheritedSubj)
		beat, ok := compressClause(cl, sc)
		if !ok {
			continue
		}
		scored = append(scored, scoredClause{
			origIdx:    i,
			sentIdx:    cl.sentIdx,
			isDialogue: hasDialogueUnit(cl.units),
			score:      sc,
			beat:       beat,
		})
	}
	scored = coalesceElaborationClauses(scored)
	return finalizeDetailedResult(scored, h.cfg.MaxBeats, SourceHeuristic), nil
}

// prepareInput reuses caller-supplied tokens without re-running NLP tagging.
// Only when no tokens, dialogue spans, or mentions were provided does it lazily tag in.Text.
func (h *HeuristicSummarizer) prepareInput(in ParagraphInput) ParagraphInput {
	if len(in.Tokens) > 0 || len(in.DialogueSpans) > 0 || len(in.Mentions) > 0 {
		if len(in.Tokens) > 0 {
			copied := in
			copied.Tokens = slices.Clone(in.Tokens)
			AnnotateShallowDeps(&copied)
			return copied
		}
		return in
	}
	if strings.TrimSpace(in.Text) == "" {
		return in
	}
	tagger, seg := h.ensureNLP()
	tagged := tagger.TagParagraph(in.Text, seg)
	return BuildParagraphInput(tagged, nil, nil)
}

func (h *HeuristicSummarizer) ensureNLP() (*nlp.Tagger, *forensic.Segmenter) {
	if h == nil {
		return nlp.NewTagger(), forensic.NewSegmenter(nil, nil)
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.tagger == nil {
		h.tagger = nlp.NewTagger()
	}
	if h.seg == nil {
		h.seg = forensic.NewSegmenter(nil, nil)
	}
	return h.tagger, h.seg
}

type scoredClause struct {
	origIdx    int
	sentIdx    int
	isDialogue bool
	score      float64
	beat       RenderedBeat
}

func extractCandidateClauses(in ParagraphInput) []candidateClause {
	units := buildClauseUnits(in)
	if len(units) == 0 {
		return nil
	}
	applyPossessiveGuard(units)
	applyNominalGuard(units)
	applyParticipialGuard(units, nil)
	return splitParagraphClauses(units)
}

func scoreClause(cl candidateClause, idx, total int, inheritedSubj bool) float64 {
	if isHedgingClauseUnits(cl.units) {
		return penaltyHedgingClause
	}
	score := scoreClauseEntities(cl.units)
	score += scoreClauseVerbAndStructure(cl.units, inheritedSubj)
	if cl.subordinateLead {
		score += penaltySubordinateLead
	}
	if idx == 0 {
		score += scorePositionFirst
	} else if total > 1 && idx == total-1 {
		score += scorePositionLast
	}
	return score
}

func scoreClauseEntities(units []clauseUnit) float64 {
	strongCount := 0
	propnCount := 0
	seen := make(map[string]bool)
	for _, u := range units {
		strongDelta, propnDelta := countUnitEntities(u, seen)
		strongCount += strongDelta
		propnCount += propnDelta
	}

	var score float64
	if strongCount > 0 {
		score = min(scoreEntityCap, scoreEntityBase+float64(strongCount-1)*scoreEntityExtra)
	}
	if propnCount > 0 && score < scoreEntityCap {
		score += min(scoreEntityCap-score, float64(propnCount)*scoreProperNoun)
	}
	return score
}

func countUnitEntities(u clauseUnit, seen map[string]bool) (int, int) {
	if u.kind == unitEntity || u.entityID != "" || isNamedNERLabel(u.nerLabel) || isNamedEntityType(u.entityType) {
		key := u.entityID
		if key == "" {
			key = u.lower
		}
		if !seen[key] {
			seen[key] = true
			return 1, 0
		}
		return 0, 0
	}
	if u.kind == unitDialogue {
		added := 0
		for _, im := range u.innerMentions {
			if !seen[im.EntityID] {
				seen[im.EntityID] = true
				added++
			}
		}
		return added, 0
	}
	if u.kind == unitWord && (u.nerLabel == nerLabelPropN || u.tag == tagNNP || u.tag == tagNNPS) {
		if !seen[u.lower] {
			seen[u.lower] = true
			return 0, 1
		}
	}
	return 0, 0
}

func isNamedNERLabel(lbl string) bool {
	switch lbl {
	case "PERSON", "GPE", "LOC", "ORG", "OBJECT", "EVENT":
		return true
	default:
		return false
	}
}

func isNamedEntityType(nt core.NoteType) bool {
	switch nt {
	case core.NoteTypeCharacter, core.NoteTypeLocation, core.NoteTypeFaction,
		core.NoteTypeObject, core.NoteTypeEvent:
		return true
	case core.NoteTypeRule, core.NoteTypeSecret, core.NoteTypePlot,
		core.NoteTypeTheme, core.NoteTypeIdea, core.NoteTypeQuestion:
		return false
	default:
		return false
	}
}

func scoreClauseVerbAndStructure(units []clauseUnit, inheritedSubj bool) float64 {
	if hasDialogueUnit(units) {
		score := scoreDialogueBase
		for _, u := range units {
			if u.kind == unitDialogue &&
				(len(u.innerMentions) > 0 || countAlphaWords(u.text) >= minRichDialogueWords) {
				score += scoreDialogueRich
				break
			}
		}
		return score
	}

	verbIdx := findClauseVerbIdx(units)
	if verbIdx < 0 {
		return scoreVerblessFragment
	}

	mainIdx := findMainVerbInChain(units, verbIdx)
	mainVerb := units[mainIdx]
	verbScore := classifyVerbScore(units[verbIdx:mainIdx+1], mainVerb)

	hasSubj := hasNominalInSlice(units[:verbIdx]) || (verbIdx == 0 && inheritedSubj)
	afterVerb := advancePastVerbChain(units, verbIdx)
	hasComplement := hasComplementInSlice(units[afterVerb:])
	if hasSubj && hasComplement {
		verbScore += scoreSVOComplete
	}
	return verbScore
}

func classifyVerbScore(chain []clauseUnit, mainVerb clauseUnit) float64 {
	hasFinite := isFiniteVerbTag(mainVerb.tag)
	hasModal := false
	for _, u := range chain {
		if isFiniteVerbTag(u.tag) {
			hasFinite = true
		}
		if u.tag == tagModal {
			hasModal = true
		}
	}
	if hasFinite && !nlp.IsLinkingVerb(mainVerb.lower) && !nlp.IsBeVerb(mainVerb.lower) {
		return scoreFiniteActionVerb
	}
	if hasFinite || hasModal {
		return scoreLinkingOrModal
	}
	return scoreParticipleVerb
}

func hasNominalInSlice(units []clauseUnit) bool {
	for _, u := range units {
		if u.kind == unitEntity {
			return true
		}
		if u.kind == unitWord && (strings.HasPrefix(u.tag, tagPrefixNoun) || u.tag == tagPronoun || u.tag == tagEX) {
			return true
		}
	}
	return false
}

func hasComplementInSlice(units []clauseUnit) bool {
	for _, u := range units {
		if u.kind == unitEntity {
			return true
		}
		if u.kind == unitWord && (strings.HasPrefix(u.tag, tagPrefixNoun) ||
			u.tag == tagPronoun ||
			strings.HasPrefix(u.tag, tagPrefixAdj) ||
			u.tag == tagVBN ||
			u.tag == tagVBG) {
			return true
		}
	}
	return false
}

func countAlphaWords(s string) int {
	count := 0
	inWord := false
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			if !inWord {
				count++
				inWord = true
			}
		} else {
			inWord = false
		}
	}
	return count
}

func finalizeDetailedResult(scored []scoredClause, maxBeats int, source string) DetailedResult {
	if len(scored) == 0 {
		return DetailedResult{
			Source: source,
		}
	}
	selected := selectScoredClauses(scored, maxBeats)
	beats := make([]string, len(selected))
	rendered := make([]RenderedBeat, len(selected))
	bestIdx := 0
	for i, sc := range selected {
		beats[i] = sc.beat.Text
		rendered[i] = sc.beat
		if sc.score > selected[bestIdx].score {
			bestIdx = i
		}
	}
	return DetailedResult{
		Beats:    beats,
		OneLiner: formatOneLiner(selected[bestIdx].beat),
		Source:   source,
		Rendered: rendered,
	}
}

func selectScoredClauses(scored []scoredClause, maxBeats int) []scoredClause {
	positive := make([]scoredClause, 0, len(scored))
	for _, sc := range scored {
		if sc.score > minPositiveClauseScore {
			positive = append(positive, sc)
		}
	}
	pool := positive
	if len(pool) == 0 {
		best := slices.MaxFunc(scored, compareScoredClause)
		return []scoredClause{best}
	}

	var limit int
	applyRelFloor := false
	switch {
	case maxBeats > 0 && maxBeats < len(pool):
		limit = maxBeats
	case maxBeats <= 0 && len(pool) > adaptiveKeepAllLimit:
		limit = max(adaptiveMinKeptClauses, (len(pool)*adaptiveMaxBeatsNum+adaptiveMaxBeatsNum)/adaptiveMaxBeatsDen)
		applyRelFloor = true
	default:
		return pool
	}

	ranked := slices.Clone(pool)
	slices.SortStableFunc(ranked, func(a, b scoredClause) int {
		if c := cmp.Compare(b.score, a.score); c != 0 {
			return c
		}
		return cmp.Compare(a.origIdx, b.origIdx)
	})
	topScore := ranked[0].score
	kept := make([]scoredClause, 0, min(limit, len(ranked)))
	for i, sc := range ranked {
		if len(kept) >= limit {
			break
		}
		if i > 0 && applyRelFloor && sc.score < topScore*adaptiveRelScoreFloor {
			break
		}
		kept = append(kept, sc)
	}
	slices.SortFunc(kept, func(a, b scoredClause) int {
		return cmp.Compare(a.origIdx, b.origIdx)
	})
	return kept
}

func compareScoredClause(a, b scoredClause) int {
	if c := cmp.Compare(a.score, b.score); c != 0 {
		return c
	}
	return cmp.Compare(b.origIdx, a.origIdx)
}

func formatOneLiner(beat RenderedBeat) string {
	raw := strings.TrimSpace(beat.Text)
	if raw == "" {
		return ""
	}
	if strings.Contains(raw, beatTagSep) {
		raw = strings.ReplaceAll(raw, beatTagSep, " ")
	}
	raw = capitalizeFirstLetter(raw)
	if hasSentenceEndPunct(raw) {
		return raw
	}
	return raw + "."
}

func capitalizeFirstLetter(s string) string {
	r, sz := utf8.DecodeRuneInString(s)
	if r == utf8.RuneError {
		return s
	}
	if unicode.IsLower(r) {
		return string(unicode.ToUpper(r)) + s[sz:]
	}
	return s
}

func hasSentenceEndPunct(s string) bool {
	trimmed := strings.TrimRight(s, `"'”’)]`)
	if trimmed == "" {
		return false
	}
	last, _ := utf8.DecodeLastRuneInString(trimmed)
	switch last {
	case '.', '!', '?', '…':
		return sentencePunctLookbackOk
	default:
		return false
	}
}

func isDirectionalParticle(lower string) bool {
	switch lower {
	case "in", "on", "off", "out", "up", "down", "away", "back", "round", "through":
		return true
	default:
		return false
	}
}

func isSpatialPrep(lower string) bool {
	switch lower {
	case "to", "into", "from", "toward", "towards", "onto", "through", "across",
		"down", "up", "over", "under", "underneath", "behind", "beside", "against",
		"inside", "outside", "past", "along", "at", "in", "on", "near",
		"beyond", "above", "below", "beneath", "around", "within", "throughout",
		"among", "amid":
		return true
	default:
		return false
	}
}

func isAttachedSuffix(s string) bool {
	if s == "" {
		return false
	}
	lower := strings.ToLower(s)
	if lower == "n't" || lower == "n’t" {
		return true
	}
	return strings.HasPrefix(s, "'") || strings.HasPrefix(s, "’")
}
