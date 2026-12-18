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

	scoreEntityBase       = 2.6
	scoreEntityExtra      = 0.7
	scoreEntityCap        = 4.0
	scoreProperNoun       = 1.0
	scoreFiniteActionVerb = 1.8
	scoreLinkingOrModal   = 1.1
	scoreParticipleVerb   = 0.8
	scoreVerblessFragment = 0.3
	scoreSVOComplete      = 1.2
	scoreDialogueBase     = 1.6
	scoreDialogueRich     = 0.5
	scorePositionFirst    = 0.5
	scorePositionLast     = 0.35
	penaltyHedgingClause  = -3.0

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
			origIdx: i,
			score:   sc,
			beat:    beat,
		})
	}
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
	origIdx int
	score   float64
	beat    RenderedBeat
}

func extractCandidateClauses(in ParagraphInput) []candidateClause {
	units := buildClauseUnits(in)
	if len(units) == 0 {
		return nil
	}
	applyParticipialGuard(units, nil)
	return splitParagraphClauses(units)
}

func scoreClause(cl candidateClause, idx, total int, inheritedSubj bool) float64 {
	if isHedgingClauseUnits(cl.units) {
		return penaltyHedgingClause
	}
	score := scoreClauseEntities(cl.units)
	score += scoreClauseVerbAndStructure(cl.units, inheritedSubj)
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

	verbIdx := findFirstVerbIdx(units)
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

func compressClause(cl candidateClause, score float64) (RenderedBeat, bool) {
	trimmed := trimEdgePunct(cl.units)
	if len(trimmed) == 0 {
		return RenderedBeat{}, false
	}
	var (
		pieces []RenderedPiece
		ok     bool
	)
	if hasDialogueUnit(trimmed) {
		pieces, ok = compressDialogueClause(trimmed)
	} else {
		pieces, ok = compressNarrativeClause(trimmed)
	}
	if !ok || len(pieces) == 0 {
		return RenderedBeat{}, false
	}
	text := renderPiecesText(pieces)
	if strings.TrimSpace(text) == "" {
		return RenderedBeat{}, false
	}
	return RenderedBeat{
		Text:   text,
		Score:  score,
		Pieces: pieces,
	}, true
}

func compressDialogueClause(clause []clauseUnit) ([]RenderedPiece, bool) {
	pieces := make([]RenderedPiece, 0, len(clause))
	nonDialogue := make([]clauseUnit, 0, len(clause))

	for _, u := range clause {
		if u.kind == unitDialogue {
			pieces = append(pieces, RenderedPiece{
				Text:          u.text,
				InnerMentions: u.innerMentions,
				OrigStart:     u.start,
			})
		} else {
			nonDialogue = append(nonDialogue, u)
		}
	}

	tagPieces := extractSpeechTag(nonDialogue)
	if len(tagPieces) > 0 && !isRedundantGenericTag(tagPieces) {
		pieces = append(pieces, RenderedPiece{
			Text:           beatTagSep,
			IsSeparator:    true,
			NoLeadingSpace: true,
		})
		tagPieces[0].NoLeadingSpace = true
		pieces = append(pieces, tagPieces...)
	}

	if len(pieces) == 0 {
		return nil, false
	}
	return pieces, true
}

func isRedundantGenericTag(tagPieces []RenderedPiece) bool {
	if len(tagPieces) != dialogueTagMinSplitLen {
		return false
	}
	if tagPieces[0].Mention != nil || tagPieces[1].Mention != nil {
		return false
	}
	subj := strings.ToLower(strings.TrimSpace(tagPieces[0].Text))
	verb := strings.ToLower(strings.TrimSpace(tagPieces[1].Text))
	if verb != "said" {
		return false
	}
	switch subj {
	case "he", "she", "they", "i", "we":
		return true
	default:
		return false
	}
}

func extractSpeechTag(units []clauseUnit) []RenderedPiece {
	trimmed := trimEdgePunct(units)
	if len(trimmed) == 0 {
		return nil
	}
	emittedEntities := make(map[int]bool)
	verbIdx := findFirstVerbIdx(trimmed)

	var pieces []RenderedPiece
	if verbIdx >= 0 {
		subj := extractNPHead(trimmed[:verbIdx], emittedEntities)
		pieces = append(pieces, subj...)
		verbCore, _ := extractVerbCore(trimmed, verbIdx)
		pieces = append(pieces, verbCore...)
	} else {
		pieces = append(pieces, collectEntities(trimmed, emittedEntities)...)
	}

	pieces = append(pieces, rescueMissingEntities(trimmed, emittedEntities)...)
	return pieces
}

func compressNarrativeClause(clause []clauseUnit) ([]RenderedPiece, bool) {
	emittedEntities := make(map[int]bool)
	verbIdx := findFirstVerbIdx(clause)
	if verbIdx < 0 {
		return compressVerblessClause(clause, emittedEntities)
	}

	subjEnd := verbIdx
	if subjEnd > 0 && clause[subjEnd-1].kind == unitWord && isNegationWord(clause[subjEnd-1].lower) {
		subjEnd--
	}

	pieces := make([]RenderedPiece, 0, len(clause))
	pieces = append(pieces, extractNPHead(clause[:subjEnd], emittedEntities)...)

	verbStart := subjEnd
	verbPieces, afterVerb := extractVerbCore(clause, verbStart)
	pieces = append(pieces, verbPieces...)

	linking := endsWithLinkingVerb(clause[verbStart:afterVerb])
	objEnd := findObjectEnd(clause, afterVerb)
	objUnits := clause[afterVerb:objEnd]
	pieces = append(pieces, extractObjectOrPredicate(objUnits, linking, emittedEntities)...)

	if objEnd < len(clause) && isTrailingParticle(clause, objEnd) {
		pieces = append(pieces, unitToPiece(clause[objEnd]))
		objEnd++
	}

	ppPieces := extractSpatialPP(clause[objEnd:], emittedEntities)
	pieces = append(pieces, ppPieces...)

	pieces = append(pieces, rescueMissingEntities(clause, emittedEntities)...)
	if len(pieces) == 0 {
		return nil, false
	}
	return pieces, true
}

func compressVerblessClause(clause []clauseUnit, emitted map[int]bool) ([]RenderedPiece, bool) {
	pieces := collectEntities(clause, emitted)
	if len(pieces) == 0 {
		for _, u := range clause {
			if u.kind == unitWord && (strings.HasPrefix(u.tag, tagPrefixNoun) || u.tag == tagPronoun) {
				pieces = append(pieces, unitToPiece(u))
			}
		}
	}
	if len(pieces) == 0 {
		return nil, false
	}
	return pieces, true
}

func extractNPHead(units []clauseUnit, emitted map[int]bool) []RenderedPiece {
	entities := collectEntities(units, emitted)
	if len(entities) > 0 {
		return entities
	}
	for _, u := range slices.Backward(units) {
		if u.kind != unitWord {
			continue
		}
		if strings.HasPrefix(u.tag, tagPrefixNoun) || u.tag == tagPronoun || u.tag == tagEX {
			return []RenderedPiece{unitToPiece(u)}
		}
	}
	return nil
}

func extractVerbCore(clause []clauseUnit, start int) ([]RenderedPiece, int) {
	chain := make([]clauseUnit, 0)
	pos := start
	for pos < len(clause) {
		u := clause[pos]
		if u.kind != unitWord {
			break
		}
		if isVerbOrModalTag(u.tag) || isNegationWord(u.lower) {
			chain = append(chain, u)
			pos++
			continue
		}
		if strings.HasPrefix(u.tag, tagPrefixAdv) && hasFollowingVerb(clause, pos+1) {
			pos++
			continue
		}
		break
	}

	pieces := make([]RenderedPiece, 0, len(chain)+1)
	for i, u := range chain {
		if shouldDropAuxiliary(chain, i) {
			continue
		}
		pieces = append(pieces, unitToPiece(u))
	}

	if pos < len(clause) && isPhrasalParticleUnit(clause, pos) {
		pieces = append(pieces, unitToPiece(clause[pos]))
		pos++
	}
	return pieces, pos
}

func shouldDropAuxiliary(chain []clauseUnit, idx int) bool {
	u := chain[idx]
	if !isPureAuxiliary(u.lower) {
		return false
	}
	if idx+1 < len(chain) && isAttachedSuffix(chain[idx+1].text) {
		return false
	}
	for j := idx + 1; j < len(chain); j++ {
		if strings.HasPrefix(chain[j].tag, tagPrefixVerb) {
			return true
		}
	}
	return false
}

func isPureAuxiliary(lower string) bool {
	switch lower {
	case "had", "have", "has", "did", "do", "does":
		return true
	default:
		return false
	}
}

func isPhrasalParticleUnit(clause []clauseUnit, idx int) bool {
	u := clause[idx]
	if u.kind != unitWord {
		return false
	}
	if u.tag == tagParticle {
		return true
	}
	if !isDirectionalParticle(u.lower) {
		return false
	}
	return !hasPrepositionalObject(clause[idx+1:])
}

func isTrailingParticle(clause []clauseUnit, idx int) bool {
	u := clause[idx]
	if u.kind != unitWord {
		return false
	}
	if u.tag == tagParticle {
		return true
	}
	return isDirectionalParticle(u.lower) && !hasPrepositionalObject(clause[idx+1:])
}

func hasPrepositionalObject(rest []clauseUnit) bool {
	for _, u := range rest {
		if u.kind == unitPunct {
			return false
		}
		if u.kind == unitEntity {
			return true
		}
		if u.kind == unitWord {
			if u.tag == tagPrep || u.tag == tagTo || isVerbOrModalTag(u.tag) {
				return false
			}
			if u.tag == tagDT || u.tag == tagPRPPoss || u.tag == tagCD ||
				strings.HasPrefix(u.tag, tagPrefixNoun) ||
				strings.HasPrefix(u.tag, tagPrefixAdj) ||
				u.tag == tagPronoun {
				return true
			}
		}
	}
	return false
}

func findObjectEnd(clause []clauseUnit, start int) int {
	for i := start; i < len(clause); i++ {
		u := clause[i]
		if u.kind == unitPunct {
			return i
		}
		if u.kind == unitWord &&
			(u.tag == tagPrep || u.tag == tagTo || u.tag == tagParticle || isSpatialPrep(u.lower)) {
			return i
		}
	}
	return len(clause)
}

func extractObjectOrPredicate(units []clauseUnit, linking bool, emitted map[int]bool) []RenderedPiece {
	if len(units) == 0 {
		return nil
	}
	if linking {
		return extractPredicateComplement(units, emitted)
	}
	entities := collectEntities(units, emitted)
	if len(entities) > 0 {
		return entities
	}
	return extractObjectHead(units)
}

func extractPredicateComplement(units []clauseUnit, emitted map[int]bool) []RenderedPiece {
	entities := collectEntities(units, emitted)
	for _, u := range slices.Backward(units) {
		if u.kind == unitWord && (strings.HasPrefix(u.tag, tagPrefixAdj) || u.tag == tagVBN) {
			if len(entities) > 0 {
				return append(entities, unitToPiece(u))
			}
			return []RenderedPiece{unitToPiece(u)}
		}
	}
	if len(entities) > 0 {
		return entities
	}
	return extractObjectHead(units)
}

func extractObjectHead(units []clauseUnit) []RenderedPiece {
	for i, u := range units {
		if u.kind == unitWord && u.tag == tagVBG {
			out := []RenderedPiece{unitToPiece(u)}
			for j := len(units) - 1; j > i; j-- {
				v := units[j]
				if v.kind == unitWord && (strings.HasPrefix(v.tag, tagPrefixNoun) || v.tag == tagPronoun) {
					out = append(out, unitToPiece(v))
					break
				}
			}
			return out
		}
	}
	for _, u := range slices.Backward(units) {
		if u.kind != unitWord {
			continue
		}
		if strings.HasPrefix(u.tag, tagPrefixNoun) || u.tag == tagPronoun || u.tag == tagVBG {
			return []RenderedPiece{unitToPiece(u)}
		}
	}
	return nil
}

func extractSpatialPP(rest []clauseUnit, emitted map[int]bool) []RenderedPiece {
	for i := range rest {
		u := rest[i]
		if u.kind != unitWord || !isSpatialPrep(u.lower) {
			continue
		}
		ppUnits := collectPPBody(rest[i+1:])
		if len(ppUnits) == 0 {
			continue
		}
		if u.lower == "to" && ppUnits[0].kind == unitWord && strings.HasPrefix(ppUnits[0].tag, tagPrefixVerb) {
			continue
		}
		head := extractPPHead(ppUnits, emitted)
		if len(head) == 0 {
			continue
		}
		out := make([]RenderedPiece, 0, 1+len(head))
		out = append(out, unitToPiece(u))
		out = append(out, head...)
		return out
	}
	return nil
}

func collectPPBody(rest []clauseUnit) []clauseUnit {
	end := 0
	for end < len(rest) {
		u := rest[end]
		if u.kind == unitPunct {
			break
		}
		if u.kind == unitWord && (u.tag == tagPrep || u.tag == tagTo) {
			break
		}
		end++
	}
	return rest[:end]
}

func extractPPHead(units []clauseUnit, emitted map[int]bool) []RenderedPiece {
	entities := collectEntities(units, emitted)
	if len(entities) > 0 {
		return entities
	}
	for _, u := range slices.Backward(units) {
		if u.kind == unitWord && (strings.HasPrefix(u.tag, tagPrefixNoun) || u.tag == tagPronoun) {
			return []RenderedPiece{unitToPiece(u)}
		}
	}
	for _, u := range slices.Backward(units) {
		if u.kind == unitWord && strings.HasPrefix(u.tag, tagPrefixAdj) {
			return []RenderedPiece{unitToPiece(u)}
		}
	}
	return nil
}

func collectEntities(units []clauseUnit, emitted map[int]bool) []RenderedPiece {
	var out []RenderedPiece
	for _, u := range units {
		if u.kind == unitEntity && !emitted[u.start] {
			emitted[u.start] = true
			out = append(out, unitToPiece(u))
		}
	}
	return out
}

func rescueMissingEntities(clause []clauseUnit, emitted map[int]bool) []RenderedPiece {
	var out []RenderedPiece
	for _, u := range clause {
		if u.kind == unitEntity && !emitted[u.start] {
			emitted[u.start] = true
			out = append(out, unitToPiece(u))
		}
	}
	return out
}

func unitToPiece(u clauseUnit) RenderedPiece {
	if u.kind == unitEntity {
		m := u.mention
		return RenderedPiece{
			Text:    u.text,
			Mention: &m,
		}
	}
	return RenderedPiece{Text: u.text}
}

func renderPiecesText(pieces []RenderedPiece) string {
	var sb strings.Builder
	for i, p := range pieces {
		if i > 0 && !p.NoLeadingSpace && !isAttachedSuffix(p.Text) {
			sb.WriteByte(' ')
		}
		sb.WriteString(p.Text)
	}
	return sb.String()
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
	case "on", "off", "out", "up", "down", "away", "back", "round", "through":
		return true
	default:
		return false
	}
}

func isSpatialPrep(lower string) bool {
	switch lower {
	case "to", "into", "from", "toward", "towards", "onto", "through", "across",
		"down", "up", "over", "under", "behind", "beside", "against", "inside",
		"outside", "past", "along", "at", "in", "on":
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
