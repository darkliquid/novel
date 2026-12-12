package linker

import (
	"fmt"
	stdhtml "html"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/darkliquid/novel/pkg/bible"
	"github.com/darkliquid/novel/pkg/core"
	"github.com/darkliquid/novel/pkg/storage"
)

const (
	minPatternRunes     = 2
	minMetaLeakTitleLen = 8
	defaultMinUncarded  = 3
)

var (
	wikiLinkRe     = regexp.MustCompile(`\[\[([^\]\n]+)\]\]`)
	atLinkRe       = regexp.MustCompile(`\[([^\]\n]+)\]\(@([a-zA-Z0-9_:-]+)\)`)
	cosmosLinkRe   = regexp.MustCompile(`\[@([^\]\n]+)\]\(cosmos:([^)\n]+)\)`)
	midCapPhraseRe = regexp.MustCompile(`[,;:\w'’]\s+([A-Z][a-z]{2,}(?:\s+[A-Z][a-z]{2,}){0,2})\b`)
	rawPipeRe      = regexp.MustCompile(`(?:\[\[[^\]\n]+\|[^\]\n]+\]\]|[A-Za-z0-9'’"-]+\|[a-z][A-Za-z0-9'’" -]+)`)
)

// MatchKind describes how an entity occurrence in prose was resolved.
type MatchKind string

const (
	MatchExplicit   MatchKind = "explicit"
	MatchCanonical  MatchKind = "canonical"
	MatchAlias      MatchKind = "alias"
	MatchContextual MatchKind = "contextual"
)

// Mention records a resolved entity reference inside prose.
type Mention struct {
	EntityID   string        `json:"entityId"`
	NoteType   core.NoteType `json:"noteType"`
	Title      string        `json:"title"`
	Surface    string        `json:"surface"`
	MatchKind  MatchKind     `json:"matchKind"`
	ParaIdx    int           `json:"paragraphIndex"`
	StartByte  int           `json:"startByte"`
	EndByte    int           `json:"endByte"`
	Ambiguous  bool          `json:"ambiguous,omitempty"`
	Candidates []string      `json:"candidates,omitempty"`
}

// HygieneIssue reports link or proper-noun hygiene problems.
type HygieneIssue struct {
	Kind        string   `json:"kind"` // unknown_link | ambiguous_alias | meta_leak | raw_pipe | uncarded_noun
	Location    string   `json:"location"`
	Surface     string   `json:"surface"`
	Suggestions []string `json:"suggestions,omitempty"`
}

type patternEntry struct {
	pattern      string
	lower        string
	entityID     string
	noteType     core.NoteType
	title        string
	kind         MatchKind
	isContextual bool
}

type acNode struct {
	next    map[rune]int
	fail    int
	outputs []int
}

type spanHit struct {
	startByte int
	endByte   int
	entries   []patternEntry
}

// Gazetteer indexes all entity titles, aliases, and contextual aliases in an
// Aho-Corasick trie for single-pass linear-time scanning across prose.
type Gazetteer struct {
	nodes    []acNode
	patterns []patternEntry
	notes    map[string]core.Note
}

// NewGazetteer builds an Aho-Corasick matcher from all notes in the Story Bible.
func NewGazetteer(g *bible.Graph) *Gazetteer {
	gz := &Gazetteer{
		nodes: []acNode{{next: map[rune]int{}}},
		notes: g.Notes,
	}
	for _, n := range bible.ListNotes(g, "") {
		if shouldAutoMatchTitle(n.Type) {
			gz.addPattern(n.Title, n, MatchCanonical, false)
		}
		for _, al := range n.Aliases {
			gz.addPattern(al, n, MatchAlias, false)
		}
		for _, cal := range n.ContextualAliases {
			gz.addPattern(cal, n, MatchContextual, true)
		}
	}
	gz.buildFailureLinks()
	return gz
}

func shouldAutoMatchTitle(t core.NoteType) bool {
	return t != core.NoteTypeRule && t != core.NoteTypeTheme &&
		t != core.NoteTypeQuestion && t != core.NoteTypeIdea
}

func (gz *Gazetteer) addPattern(pat string, n core.Note, kind MatchKind, contextual bool) {
	pat = strings.TrimSpace(pat)
	if len([]rune(pat)) < minPatternRunes {
		return
	}
	lower := strings.ToLower(pat)
	idx := len(gz.patterns)
	gz.patterns = append(gz.patterns, patternEntry{
		pattern:      pat,
		lower:        lower,
		entityID:     n.ID,
		noteType:     n.Type,
		title:        n.Title,
		kind:         kind,
		isContextual: contextual,
	})
	cur := 0
	for _, r := range lower {
		nxt, ok := gz.nodes[cur].next[r]
		if !ok {
			nxt = len(gz.nodes)
			gz.nodes = append(gz.nodes, acNode{next: map[rune]int{}})
			gz.nodes[cur].next[r] = nxt
		}
		cur = nxt
	}
	gz.nodes[cur].outputs = append(gz.nodes[cur].outputs, idx)
}

func (gz *Gazetteer) buildFailureLinks() {
	var queue []int
	for _, child := range gz.nodes[0].next {
		gz.nodes[child].fail = 0
		queue = append(queue, child)
	}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		for r, nxt := range gz.nodes[cur].next {
			f := gz.nodes[cur].fail
			for f > 0 {
				if _, ok := gz.nodes[f].next[r]; ok {
					break
				}
				f = gz.nodes[f].fail
			}
			if target, ok := gz.nodes[f].next[r]; ok {
				gz.nodes[nxt].fail = target
				gz.nodes[nxt].outputs = append(gz.nodes[nxt].outputs, gz.nodes[target].outputs...)
			}
			queue = append(queue, nxt)
		}
	}
}

// ScanParagraph resolves explicit links and non-canonical aliases in a paragraph.
// activeCastIDs hints which characters/entities are active in the scene for
// contextual alias disambiguation.
func (gz *Gazetteer) ScanParagraph(p core.Paragraph, activeCastIDs []string) []Mention {
	activeSet := make(map[string]bool, len(activeCastIDs))
	for _, id := range activeCastIDs {
		activeSet[id] = true
	}

	mentions, occupied := gz.collectExplicitMentions(p, activeSet)
	if p.PlainText == "" {
		return mentions
	}

	spans := gz.findCandidateSpans(p.PlainText, occupied)
	mentions = append(mentions, selectNonOverlappingMentions(p, spans, occupied, activeSet)...)

	slices.SortFunc(mentions, func(a, b Mention) int {
		return a.StartByte - b.StartByte
	})
	return mentions
}

func (gz *Gazetteer) collectExplicitMentions(p core.Paragraph, activeSet map[string]bool) ([]Mention, [][2]int) {
	mentions := make([]Mention, 0, len(p.EntityRefs))
	occupied := make([][2]int, 0, len(p.EntityRefs))
	for _, ref := range p.EntityRefs {
		id := ref.EntityID
		if _, tail, ok := strings.Cut(id, ":"); ok {
			id = tail
		}
		n, exists := gz.notes[id]
		mentions = append(mentions, Mention{
			EntityID:  id,
			NoteType:  n.Type,
			Title:     n.Title,
			Surface:   ref.Surface,
			MatchKind: MatchExplicit,
			ParaIdx:   p.Index,
			StartByte: ref.Start,
			EndByte:   ref.End,
		})
		if exists {
			activeSet[id] = true
		}
		occupied = append(occupied, [2]int{ref.Start, ref.End})
	}
	return mentions, occupied
}

func (gz *Gazetteer) findCandidateSpans(plain string, occupied [][2]int) []spanHit {
	runes, byteOffsets := splitRunesWithByteOffsets(plain)
	hitsBySpan := make(map[[2]int][]patternEntry)

	state := 0
	for i, r := range runes {
		state = gz.stepState(state, unicode.ToLower(r))
		for _, pIdx := range gz.nodes[state].outputs {
			ent := gz.patterns[pIdx]
			startRune := i - len([]rune(ent.lower)) + 1
			if startRune < 0 || !isTokenBoundary(runes, startRune, i+1) {
				continue
			}
			sb, eb := byteOffsets[startRune], byteOffsets[i+1]
			if overlapsAny(sb, eb, occupied) || !caseCompatible(ent, plain[sb:eb]) {
				continue
			}
			sp := [2]int{sb, eb}
			hitsBySpan[sp] = append(hitsBySpan[sp], ent)
		}
	}

	spans := make([]spanHit, 0, len(hitsBySpan))
	for sp, ents := range hitsBySpan {
		spans = append(spans, spanHit{startByte: sp[0], endByte: sp[1], entries: ents})
	}
	slices.SortFunc(spans, func(a, b spanHit) int {
		la := a.endByte - a.startByte
		lb := b.endByte - b.startByte
		if la != lb {
			return lb - la
		}
		return a.startByte - b.startByte
	})
	return spans
}

func (gz *Gazetteer) stepState(state int, r rune) int {
	for state > 0 {
		if _, ok := gz.nodes[state].next[r]; ok {
			break
		}
		state = gz.nodes[state].fail
	}
	if nxt, ok := gz.nodes[state].next[r]; ok {
		return nxt
	}
	return 0
}

func selectNonOverlappingMentions(
	p core.Paragraph,
	spans []spanHit,
	occupied [][2]int,
	activeSet map[string]bool,
) []Mention {
	chosen := slices.Clone(occupied)
	var mentions []Mention
	for _, h := range spans {
		if overlapsAny(h.startByte, h.endByte, chosen) {
			continue
		}
		picked, ambiguous, cands := disambiguateEntries(h.entries, activeSet)
		if picked.entityID == "" {
			continue
		}
		activeSet[picked.entityID] = true
		chosen = append(chosen, [2]int{h.startByte, h.endByte})
		mentions = append(mentions, Mention{
			EntityID:   picked.entityID,
			NoteType:   picked.noteType,
			Title:      picked.title,
			Surface:    p.PlainText[h.startByte:h.endByte],
			MatchKind:  picked.kind,
			ParaIdx:    p.Index,
			StartByte:  h.startByte,
			EndByte:    h.endByte,
			Ambiguous:  ambiguous,
			Candidates: cands,
		})
	}
	return mentions
}

func splitRunesWithByteOffsets(plain string) ([]rune, []int) {
	runes := make([]rune, 0, len(plain))
	offsets := make([]int, 0, len(plain)+1)
	for idx, r := range plain {
		runes = append(runes, r)
		offsets = append(offsets, idx)
	}
	offsets = append(offsets, len(plain))
	return runes, offsets
}

func caseCompatible(ent patternEntry, surface string) bool {
	if ent.isContextual || strings.Contains(ent.pattern, " ") {
		return true
	}
	patRunes := []rune(ent.pattern)
	surfRunes := []rune(surface)
	if len(patRunes) == 0 || len(surfRunes) == 0 {
		return true
	}
	if unicode.IsUpper(patRunes[0]) && !unicode.IsUpper(surfRunes[0]) {
		return false
	}
	return true
}

// ResolveExplicitLinks converts [[target|alias]], [[target]], and [alias](@id)
// into NEO-compatible <span data-entity="type:id">alias</span> tags, returning
// any unresolved targets.
func ResolveExplicitLinks(g *bible.Graph, text string) (string, []string) {
	var unresolved []string
	resolveTag := func(target, alias string) string {
		n, ok := bible.ResolveNote(g, target)
		if !ok {
			unresolved = append(unresolved, target)
			return alias
		}
		return fmt.Sprintf(`<span data-entity="%s:%s">%s</span>`,
			stdhtml.EscapeString(string(n.Type)),
			stdhtml.EscapeString(n.ID),
			stdhtml.EscapeString(alias))
	}

	out := wikiLinkRe.ReplaceAllStringFunc(text, func(m string) string {
		inner := wikiLinkRe.FindStringSubmatch(m)[1]
		if tgt, al, ok := strings.Cut(inner, "|"); ok {
			return resolveTag(strings.TrimSpace(tgt), strings.TrimSpace(al))
		}
		tgt := strings.TrimSpace(inner)
		return resolveTag(tgt, tgt)
	})
	out = atLinkRe.ReplaceAllStringFunc(out, func(m string) string {
		parts := atLinkRe.FindStringSubmatch(m)
		return resolveTag(strings.TrimSpace(parts[2]), strings.TrimSpace(parts[1]))
	})
	out = cosmosLinkRe.ReplaceAllStringFunc(out, func(m string) string {
		parts := cosmosLinkRe.FindStringSubmatch(m)
		return resolveTag(strings.TrimSpace(parts[2]), strings.TrimSpace(parts[1]))
	})
	return out, unresolved
}

// ProperNounExtractor extracts proper-noun phrases from plain text (e.g. *nlp.Tagger).
type ProperNounExtractor interface {
	ExtractProperNounPhrases(text string) []string
}

type hygieneAuditState struct {
	notes       map[string]core.Note
	knownTokens map[string]bool
	metaTitles  []core.Note
	uncarded    map[string]map[int]bool
	issues      []HygieneIssue
	extractor   ProperNounExtractor
}

// AuditManuscriptHygiene checks chapters for unresolved links, raw pipes,
// meta-card title leaks, and recurring uncarded capitalized proper nouns.
func AuditManuscriptHygiene(g *bible.Graph, chapters []core.Chapter, minUncardedScenes int) []HygieneIssue {
	return auditManuscriptHygiene(g, chapters, minUncardedScenes, nil)
}

// AuditManuscriptHygieneWithPOS checks chapters like AuditManuscriptHygiene, using
// a POS-backed ProperNounExtractor (such as *nlp.Tagger) to catch sentence-initial
// uncarded proper nouns and suppress ALL-CAPS shouting false positives.
// If extractor is nil, it falls back to the default regex scan.
func AuditManuscriptHygieneWithPOS(
	g *bible.Graph,
	chapters []core.Chapter,
	minUncardedScenes int,
	extractor ProperNounExtractor,
) []HygieneIssue {
	return auditManuscriptHygiene(g, chapters, minUncardedScenes, extractor)
}

func auditManuscriptHygiene(
	g *bible.Graph,
	chapters []core.Chapter,
	minUncardedScenes int,
	extractor ProperNounExtractor,
) []HygieneIssue {
	if minUncardedScenes <= 0 {
		minUncardedScenes = defaultMinUncarded
	}
	state := newHygieneAuditState(g, extractor)
	for _, ch := range chapters {
		state.scanChapter(ch)
	}
	state.collectUncardedIssues(minUncardedScenes)
	return state.issues
}

func newHygieneAuditState(g *bible.Graph, extractor ProperNounExtractor) *hygieneAuditState {
	st := &hygieneAuditState{
		notes:       g.Notes,
		knownTokens: make(map[string]bool),
		uncarded:    make(map[string]map[int]bool),
		extractor:   extractor,
	}
	for _, n := range g.Notes {
		for tok := range strings.FieldsSeq(n.Title) {
			st.knownTokens[tok] = true
		}
		for _, al := range n.Aliases {
			for tok := range strings.FieldsSeq(al) {
				st.knownTokens[tok] = true
			}
		}
		if (n.Type == core.NoteTypeRule || n.Type == core.NoteTypeTheme || n.Type == core.NoteTypePlot) &&
			len(n.Title) >= minMetaLeakTitleLen {
			st.metaTitles = append(st.metaTitles, n)
		}
	}
	return st
}

func (st *hygieneAuditState) scanChapter(ch core.Chapter) {
	for _, sc := range ch.Scenes {
		loc := fmt.Sprintf("scene:%d (%s)", sc.GlobalNum, ch.ID)
		for _, p := range sc.Paragraphs {
			st.scanParagraph(p, sc.GlobalNum, loc)
		}
	}
}

func (st *hygieneAuditState) scanParagraph(p core.Paragraph, sceneNum int, loc string) {
	for _, ref := range p.EntityRefs {
		id := ref.EntityID
		if _, tail, ok := strings.Cut(id, ":"); ok {
			id = tail
		}
		if _, ok := st.notes[id]; !ok {
			st.issues = append(st.issues, HygieneIssue{
				Kind:     "unknown_link",
				Location: loc,
				Surface:  ref.EntityID,
			})
		}
	}
	if an := storage.InspectTextAnomalies(p.PlainText); an.Total > 0 {
		st.issues = append(st.issues, HygieneIssue{
			Kind:     "text_anomaly",
			Location: loc,
			Surface: fmt.Sprintf(
				"%d anomalies (invisible=%d spaces=%d hyphens=%d homoglyphs=%d nfc=%d ws=%d)",
				an.Total,
				an.InvisibleChars,
				an.AnomalousSpaces,
				an.AnomalousHyphens,
				an.Homoglyphs,
				an.NonNFC,
				an.WhitespaceCleanup,
			),
		})
	}
	if hit := rawPipeRe.FindString(p.PlainText); hit != "" {
		st.issues = append(st.issues, HygieneIssue{Kind: "raw_pipe", Location: loc, Surface: hit})
	}
	for _, mt := range st.metaTitles {
		if strings.Contains(p.PlainText, mt.Title) {
			st.issues = append(st.issues, HygieneIssue{Kind: "meta_leak", Location: loc, Surface: mt.Title})
		}
	}
	if st.extractor != nil {
		for _, phrase := range st.extractor.ExtractProperNounPhrases(p.PlainText) {
			st.recordUncardedCandidate(phrase, sceneNum)
		}
	} else {
		for _, m := range midCapPhraseRe.FindAllStringSubmatch(p.PlainText, -1) {
			st.recordUncardedCandidate(strings.TrimSpace(m[1]), sceneNum)
		}
	}
}

func (st *hygieneAuditState) recordUncardedCandidate(phrase string, sceneNum int) {
	parts := strings.Fields(phrase)
	if len(parts) == 0 || commonStopCaps[parts[0]] {
		return
	}
	for _, pt := range parts {
		if !st.knownTokens[pt] && !commonStopCaps[pt] {
			if st.uncarded[phrase] == nil {
				st.uncarded[phrase] = make(map[int]bool)
			}
			st.uncarded[phrase][sceneNum] = true
			return
		}
	}
}

func (st *hygieneAuditState) collectUncardedIssues(minScenes int) {
	var phrases []string
	for ph, scs := range st.uncarded {
		if len(scs) >= minScenes {
			phrases = append(phrases, ph)
		}
	}
	slices.Sort(phrases)
	for _, ph := range phrases {
		st.issues = append(st.issues, HygieneIssue{
			Kind:     "uncarded_noun",
			Location: fmt.Sprintf("%d scenes", len(st.uncarded[ph])),
			Surface:  ph,
		})
	}
}

func disambiguateEntries(entries []patternEntry, activeSet map[string]bool) (patternEntry, bool, []string) {
	if len(entries) == 1 {
		e := entries[0]
		if e.isContextual && len(activeSet) > 0 && !activeSet[e.entityID] {
			return patternEntry{}, false, nil
		}
		return e, false, nil
	}

	var activeMatches []patternEntry
	cands := make([]string, 0, len(entries))
	for _, e := range entries {
		cands = append(cands, e.entityID)
		if activeSet[e.entityID] {
			activeMatches = append(activeMatches, e)
		}
	}
	if len(activeMatches) == 1 {
		return activeMatches[0], false, nil
	}
	if len(activeMatches) > 1 {
		return activeMatches[0], true, cands
	}
	for _, e := range entries {
		if !e.isContextual {
			return e, len(entries) > 1, cands
		}
	}
	return entries[0], true, cands
}

func isTokenBoundary(runes []rune, start, end int) bool {
	if start > 0 && isWordRune(runes[start-1]) {
		return false
	}
	if end < len(runes) && isWordRune(runes[end]) {
		return false
	}
	return true
}

func isWordRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_'
}

func overlapsAny(start, end int, occupied [][2]int) bool {
	for _, span := range occupied {
		if start < span[1] && end > span[0] {
			return true
		}
	}
	return false
}

var commonStopCaps = map[string]bool{ //nolint:gochecknoglobals // immutable proper-noun stopword set
	"I": true, "The": true, "A": true, "An": true, "And": true, "But": true, "Or": true,
	"So": true, "Yet": true, "For": true, "Nor": true, "He": true, "She": true, "They": true,
	"We": true, "You": true, "It": true, "His": true, "Her": true, "Their": true, "Our": true,
	"Your": true, "Its": true, "This": true, "That": true, "These": true, "Those": true,
	"There": true, "Here": true, "Now": true, "Then": true, "Still": true, "Monday": true,
	"Tuesday": true, "Wednesday": true, "Thursday": true, "Friday": true, "Saturday": true,
	"Sunday": true, "January": true, "February": true, "March": true, "April": true, "May": true,
	"June": true, "July": true, "August": true, "September": true, "October": true, "November": true,
	"December": true, "British": true, "English": true, "Yes": true, "No": true, "Well": true,
	"Right": true, "Good": true, "Christ": true, "God": true,
}
