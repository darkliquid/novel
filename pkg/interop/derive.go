package interop

import (
	"fmt"
	stdhtml "html"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode"

	"github.com/darkliquid/novel/pkg/bible"
	"github.com/darkliquid/novel/pkg/core"
	"github.com/darkliquid/novel/pkg/linker"
	"github.com/darkliquid/novel/pkg/nlp"
	"github.com/darkliquid/novel/pkg/storage"
)

const (
	defaultDeriveMinMentions = 2
	snippetRadiusChars       = 90
	minAliasMatchLen         = 3
	maxCandidateWords        = 3
	weightHonorific          = 3
	weightHeadNoun           = 4
	weightContextCue         = 2
	weightNER                = 4
	leftContextBytes         = 36
	rightContextBytes        = 40
	minEdgeEntities          = 2
	minMidSentenceThreshold  = 5
)

var (
	properPhraseRe = regexp.MustCompile(
		`\b(?:[A-Z][a-zA-Z'’-]{1,})(?:\s+(?:of|the|and|de|van|von)?\s*[A-Z][a-zA-Z'’-]{1,}){0,2}\b`,
	)
	honorificPrefix = regexp.MustCompile(
		`\b(?:Captain|Capt\.|Lord|Lady|Dr\.|Mr\.|Mrs\.|Ms\.|Inspector|Professor|Prof\.|Father|Sister|Brother|King|Queen|Prince|Princess|Sir|Madam|Sergeant|Detective|Master)\s+([A-Z][a-zA-Z'’-]+(?:\s+[A-Z][a-zA-Z'’-]+)?)`,
	)
	sentenceStartSep = regexp.MustCompile(`(?:^|[.!?…]\s+|["“]\s*)$`)
)

// DeriveOptions configures automatic Story Bible entity, alias, and edge extraction.
type DeriveOptions struct {
	MinMentions    int  `json:"minMentions"`
	AutoLinkProse  bool `json:"autoLinkProse"`
	PopulateSheets bool `json:"populateSheets"`
	UseNER         bool `json:"useNER,omitempty"`
}

// DerivedEntity summarizes a single discovered Story Bible entity.
type DerivedEntity struct {
	ID         string        `json:"id"`
	Title      string        `json:"title"`
	Type       core.NoteType `json:"type"`
	Aliases    []string      `json:"aliases,omitempty"`
	Mentions   int           `json:"mentions"`
	FirstScene int           `json:"firstScene"`
}

// DeriveResult summarizes notes, edges, and scenes populated by DeriveBibleAndLinks.
type DeriveResult struct {
	NotesCreated  int             `json:"notesCreated"`
	EdgesCreated  int             `json:"edgesCreated"`
	ScenesUpdated int             `json:"scenesUpdated"`
	Entities      []DerivedEntity `json:"entities,omitempty"`
}

type entityCandidate struct {
	title       string
	mentions    int
	midSentence int
	scenes      map[int]bool
	firstScene  int
	scores      map[core.NoteType]int
	snippet     string
	aliases     []string
}

type edgeAcc struct {
	from         string
	to           string
	count        int
	setupSceneID string
}

// DeriveBibleAndLinks scans chapters for recurring proper nouns, infers their
// Bible archetypes and aliases, creates/updates Story Bible cards, wires
// co-occurrence edges, and optionally writes explicit prose link spans and scene sheets.
func DeriveBibleAndLinks(proj *storage.Project, opts DeriveOptions) (DeriveResult, error) {
	if opts.MinMentions <= 0 {
		opts.MinMentions = defaultDeriveMinMentions
	}
	chapters, err := proj.LoadAllChapters()
	if err != nil {
		return DeriveResult{}, err
	}
	g, err := bible.LoadGraph(proj)
	if err != nil {
		return DeriveResult{}, err
	}

	var tagger *nlp.Tagger
	if opts.UseNER {
		tagger = nlp.NewTagger()
	}

	candidates := collectProperNounCandidates(chapters, tagger)
	clustered := clusterCandidateAliases(candidates, opts.MinMentions)
	derived, createdCount, err := upsertDerivedNotes(proj, g, clustered)
	if err != nil {
		return DeriveResult{}, err
	}

	gz := linker.NewGazetteer(g)
	edgesCreated, scenesUpdated, err := linkChaptersAndSheets(proj, g, gz, chapters, opts)
	if err != nil {
		return DeriveResult{}, err
	}

	return DeriveResult{
		NotesCreated:  createdCount,
		EdgesCreated:  edgesCreated,
		ScenesUpdated: scenesUpdated,
		Entities:      derived,
	}, nil
}

func collectProperNounCandidates(chapters []core.Chapter, tagger *nlp.Tagger) map[string]*entityCandidate {
	cands := make(map[string]*entityCandidate)
	for _, ch := range chapters {
		for _, sc := range ch.Scenes {
			for _, p := range sc.Paragraphs {
				scanParagraphForCandidates(cands, p.PlainText, sc.GlobalNum, tagger)
			}
		}
	}
	return cands
}

func scanParagraphForCandidates(
	cands map[string]*entityCandidate,
	plain string,
	sceneNum int,
	tagger *nlp.Tagger,
) {
	if strings.TrimSpace(plain) == "" {
		return
	}
	var seenInPara map[string]bool
	if tagger != nil {
		seenInPara = make(map[string]bool)
	}
	for _, m := range honorificPrefix.FindAllStringSubmatchIndex(plain, -1) {
		phrase := normalizeCandidatePhrase(strings.TrimSpace(plain[m[0]:m[1]]))
		recordCandidate(cands, phrase, plain, m[0], m[1], sceneNum, core.NoteTypeCharacter, weightHonorific, true)
		if seenInPara != nil {
			seenInPara[phrase] = true
		}
	}
	for _, loc := range properPhraseRe.FindAllStringIndex(plain, -1) {
		raw := strings.TrimSpace(plain[loc[0]:loc[1]])
		before := plain[:loc[0]]
		if isIgnoredProperCandidate(raw, before) {
			continue
		}
		norm := normalizeCandidatePhrase(raw)
		if norm == "" || isIgnoredProperCandidate(norm, before) {
			continue
		}
		hintType, hintWeight := classifyContext(norm, plain, loc[0], loc[1])
		mid := !sentenceStartSep.MatchString(before) || strings.HasSuffix(raw, "'s") || strings.HasSuffix(raw, "’s")
		recordCandidate(cands, norm, plain, loc[0], loc[1], sceneNum, hintType, hintWeight, mid)
		if seenInPara != nil {
			seenInPara[norm] = true
		}
	}
	if tagger != nil {
		applyNERCandidates(cands, plain, sceneNum, tagger, seenInPara)
	}
}

func applyNERCandidates(
	cands map[string]*entityCandidate,
	plain string,
	sceneNum int,
	tagger *nlp.Tagger,
	seenInPara map[string]bool,
) {
	for _, ent := range tagger.ExtractEntities(plain) {
		noteType := nerLabelToNoteType(ent.Label)
		if noteType == "" {
			continue
		}
		norm := normalizeCandidatePhrase(ent.Text)
		if norm == "" || isIgnoredProperCandidate(norm, "") {
			continue
		}
		if c, exists := cands[norm]; exists {
			if !seenInPara[norm] {
				c.mentions++
				seenInPara[norm] = true
			}
			c.midSentence++
			c.scenes[sceneNum] = true
			if sceneNum < c.firstScene {
				c.firstScene = sceneNum
			}
			c.scores[noteType] += weightNER
			continue
		}
		start := strings.Index(plain, ent.Text)
		end := min(len(plain), len(ent.Text))
		if start >= 0 {
			end = start + len(ent.Text)
		} else {
			start = 0
		}
		recordCandidate(cands, norm, plain, start, end, sceneNum, noteType, weightNER, true)
		seenInPara[norm] = true
	}
}

func nerLabelToNoteType(label string) core.NoteType {
	switch label {
	case "PERSON":
		return core.NoteTypeCharacter
	case "GPE", "LOC", "LOCATION", "FAC", "FACILITY":
		return core.NoteTypeLocation
	case "ORG", "ORGANIZATION":
		return core.NoteTypeFaction
	default:
		return ""
	}
}

func recordCandidate(
	cands map[string]*entityCandidate,
	title, plain string,
	start, end, sceneNum int,
	hintType core.NoteType,
	weight int,
	midSentence bool,
) {
	c, exists := cands[title]
	if !exists {
		c = &entityCandidate{
			title:      title,
			scenes:     make(map[int]bool),
			firstScene: sceneNum,
			scores:     make(map[core.NoteType]int),
			snippet:    extractSnippet(plain, start, end),
		}
		cands[title] = c
	}
	c.mentions++
	if midSentence {
		c.midSentence++
	}
	c.scenes[sceneNum] = true
	if sceneNum < c.firstScene {
		c.firstScene = sceneNum
	}
	if hintType != "" && weight > 0 {
		c.scores[hintType] += weight
	}
}

func isContraction(phrase string) bool {
	lower := strings.ToLower(phrase)
	for _, suf := range []string{"'t", "’t", "'m", "’m", "'re", "’re", "'ve", "’ve", "'ll", "’ll", "'d", "’d"} {
		if strings.HasSuffix(lower, suf) {
			return true
		}
	}
	return false
}

func isIgnoredProperCandidate(phrase, before string) bool {
	if len([]rune(phrase)) < minAliasMatchLen || isContraction(phrase) {
		return true
	}
	words := strings.Fields(phrase)
	if len(words) == 0 || len(words) > maxCandidateWords {
		return true
	}
	if len(words) == 1 {
		if commonNonEntityCaps[phrase] {
			return true
		}
		// Avoid false positives when a single generic word starts a sentence and has no other role.
		if sentenceStartSep.MatchString(before) && commonSentenceOpeners[phrase] {
			return true
		}
	}
	return false
}

func normalizeCandidatePhrase(raw string) string {
	trimmed := strings.TrimSpace(raw)
	words := strings.Fields(trimmed)
	for i, w := range words {
		w = strings.TrimSuffix(w, "’s")
		w = strings.TrimSuffix(w, "'s")
		words[i] = w
	}
	trimmed = strings.Join(words, " ")
	if len(words) > 1 && words[0] == "The" && len(words[1]) > minAliasMatchLen {
		// Keep "The <Place/Order>" canonical for multi-word named entities unless it's just "The <Name>".
		return trimmed
	}
	return trimmed
}

func classifyContext(title, plain string, start, end int) (core.NoteType, int) {
	words := strings.Fields(title)
	lastWord := words[len(words)-1]
	if locationHeadNouns[lastWord] {
		return core.NoteTypeLocation, weightHeadNoun
	}
	if factionHeadNouns[lastWord] {
		return core.NoteTypeFaction, weightHeadNoun
	}
	if objectHeadNouns[lastWord] {
		return core.NoteTypeObject, weightHeadNoun
	}
	if eventHeadNouns[lastWord] {
		return core.NoteTypeEvent, weightHeadNoun
	}

	left := strings.ToLower(plain[max(0, start-leftContextBytes):start])
	right := strings.ToLower(plain[end:min(len(plain), end+rightContextBytes)])

	if hasAnyToken(right, dialogueVerbs) || hasAnyToken(left, characterLeadCues) ||
		strings.HasPrefix(plain[end:], "'s ") || strings.HasPrefix(plain[end:], "’s ") {
		return core.NoteTypeCharacter, weightContextCue
	}
	if hasAnySuffixPhrase(left, locationPreps) || hasAnyToken(right, locationRightCues) {
		return core.NoteTypeLocation, weightContextCue
	}
	if hasAnyToken(left, objectLeadVerbs) {
		return core.NoteTypeObject, weightContextCue
	}
	return core.NoteTypeCharacter, 1
}

func clusterCandidateAliases(cands map[string]*entityCandidate, minMentions int) []*entityCandidate {
	// Identify multi-word candidates first so single tokens ("Brandon") fold into "Brandon Lee".
	var multiWords []*entityCandidate
	for _, c := range cands {
		if len(strings.Fields(c.title)) >= 2 && c.mentions >= minMentions {
			multiWords = append(multiWords, c)
		}
	}
	slices.SortFunc(multiWords, func(a, b *entityCandidate) int {
		if b.mentions != a.mentions {
			return b.mentions - a.mentions
		}
		return strings.Compare(a.title, b.title)
	})

	absorbed := make(map[string]bool)
	for _, parent := range multiWords {
		parts := strings.Fields(parent.title)
		if parts[0] == "The" && len(parts) > 1 {
			withoutThe := strings.Join(parts[1:], " ")
			addAliasIfPresent(parent, withoutThe, cands, absorbed)
			continue
		}
		for _, tok := range parts {
			if len([]rune(tok)) < minAliasMatchLen || honorificTokens[tok] || locationHeadNouns[tok] ||
				factionHeadNouns[tok] || objectHeadNouns[tok] {
				continue
			}
			// Only fold tok if it isn't ambiguous across multiple unrelated multi-word entities.
			if countTokenParents(tok, multiWords) == 1 {
				addAliasIfPresent(parent, tok, cands, absorbed)
			}
		}
	}

	return filterAndSortCandidates(cands, absorbed, minMentions)
}

func filterAndSortCandidates(
	cands map[string]*entityCandidate,
	absorbed map[string]bool,
	minMentions int,
) []*entityCandidate {
	var kept []*entityCandidate
	for _, c := range cands {
		if absorbed[c.title] || c.mentions < minMentions {
			continue
		}
		if len(strings.Fields(c.title)) == 1 && c.mentions >= minMidSentenceThreshold && c.midSentence == 0 {
			continue
		}
		kept = append(kept, c)
	}
	slices.SortFunc(kept, func(a, b *entityCandidate) int {
		if a.firstScene != b.firstScene {
			return a.firstScene - b.firstScene
		}
		return b.mentions - a.mentions
	})
	return kept
}

func countTokenParents(tok string, parents []*entityCandidate) int {
	n := 0
	for _, p := range parents {
		if slices.Contains(strings.Fields(p.title), tok) {
			n++
		}
	}
	return n
}

func addAliasIfPresent(
	parent *entityCandidate,
	alias string,
	cands map[string]*entityCandidate,
	absorbed map[string]bool,
) {
	if child, ok := cands[alias]; ok && child != parent {
		parent.mentions += child.mentions
		for sc := range child.scenes {
			parent.scenes[sc] = true
		}
		for tp, sc := range child.scores {
			parent.scores[tp] += sc
		}
		if child.firstScene < parent.firstScene {
			parent.firstScene = child.firstScene
		}
		absorbed[alias] = true
	}
	if !slices.Contains(parent.aliases, alias) {
		parent.aliases = append(parent.aliases, alias)
	}
}

func resolveCandidateType(c *entityCandidate) core.NoteType {
	bestType := core.NoteTypeCharacter
	bestScore := -1
	order := []core.NoteType{
		core.NoteTypeLocation,
		core.NoteTypeFaction,
		core.NoteTypeObject,
		core.NoteTypeEvent,
		core.NoteTypeCharacter,
	}
	for _, tp := range order {
		if sc := c.scores[tp]; sc > bestScore {
			bestScore = sc
			bestType = tp
		}
	}
	return bestType
}

func upsertDerivedNotes(proj *storage.Project, g *bible.Graph, list []*entityCandidate) ([]DerivedEntity, int, error) {
	derived := make([]DerivedEntity, 0, len(list))
	created := 0
	for _, c := range list {
		if existing, ok := bible.ResolveNote(g, c.title); ok {
			mergedAliases := mergeUniqueStrings(existing.Aliases, c.aliases)
			if len(mergedAliases) != len(existing.Aliases) {
				existing.Aliases = mergedAliases
				if _, err := bible.UpsertNote(proj, g, existing); err != nil {
					return nil, 0, err
				}
			}
			derived = append(derived, DerivedEntity{
				ID:         existing.ID,
				Title:      existing.Title,
				Type:       existing.Type,
				Aliases:    existing.Aliases,
				Mentions:   c.mentions,
				FirstScene: c.firstScene,
			})
			continue
		}

		nt := resolveCandidateType(c)
		saved, err := bible.UpsertNote(proj, g, core.Note{
			Type:    nt,
			Title:   c.title,
			Aliases: c.aliases,
			Fields: map[string]string{
				"source":      "derived",
				"first_scene": strconv.Itoa(c.firstScene),
				"mentions":    strconv.Itoa(c.mentions),
			},
			Body: fmt.Sprintf("First observed in scene %d.\n\n> %s", c.firstScene, c.snippet),
		})
		if err != nil {
			return nil, 0, err
		}
		created++
		derived = append(derived, DerivedEntity{
			ID:         saved.ID,
			Title:      saved.Title,
			Type:       saved.Type,
			Aliases:    saved.Aliases,
			Mentions:   c.mentions,
			FirstScene: c.firstScene,
		})
	}
	return derived, created, nil
}

func linkChaptersAndSheets(
	proj *storage.Project,
	g *bible.Graph,
	gz *linker.Gazetteer,
	chapters []core.Chapter,
	opts DeriveOptions,
) (int, int, error) {
	edgesMap := make(map[string]*edgeAcc)
	scenesUpdated := 0

	for _, ch := range chapters {
		updated, cErr := deriveOneChapter(proj, g, gz, ch, opts, edgesMap)
		if cErr != nil {
			return 0, 0, cErr
		}
		scenesUpdated += updated
	}

	edgesCreated, err := persistDerivedEdges(proj, g, edgesMap)
	if err != nil {
		return 0, 0, err
	}
	return edgesCreated, scenesUpdated, nil
}

func deriveOneChapter(
	proj *storage.Project,
	g *bible.Graph,
	gz *linker.Gazetteer,
	ch core.Chapter,
	opts DeriveOptions,
	edgesMap map[string]*edgeAcc,
) (int, error) {
	sheetMap := loadSheetMap(proj, ch.ID, opts.PopulateSheets)
	chModified := false
	scenesUpdated := 0

	for sIdx := range ch.Scenes {
		sc := &ch.Scenes[sIdx]
		sceneEntCounts, linkedAny := scanAndAnnotateScene(gz, sc, opts.AutoLinkProse)
		if linkedAny {
			chModified = true
		}
		recordSceneCoOccurrences(edgesMap, sceneEntCounts, sc.ID)
		if opts.PopulateSheets && len(sceneEntCounts) > 0 {
			sheetMap[sc.SceneInChap] = buildDerivedSheet(sheetMap[sc.SceneInChap], ch.ID, *sc, g, sceneEntCounts)
			scenesUpdated++
		}
	}

	if chModified {
		if _, err := proj.SaveChapter(ch.ID, ch.Scenes); err != nil {
			return 0, err
		}
	}
	if opts.PopulateSheets && len(sheetMap) > 0 {
		if err := saveOrderedSheets(proj, ch.ID, sheetMap); err != nil {
			return 0, err
		}
	}
	return scenesUpdated, nil
}

func loadSheetMap(proj *storage.Project, chID string, enabled bool) map[int]core.SceneSheet {
	if !enabled {
		return nil
	}
	sheets, _ := proj.LoadSceneSheets(chID)
	m := make(map[int]core.SceneSheet, len(sheets))
	for _, sh := range sheets {
		m[sh.SceneInChap] = sh
	}
	return m
}

func scanAndAnnotateScene(gz *linker.Gazetteer, sc *core.Scene, autoLink bool) (map[string]int, bool) {
	counts := make(map[string]int)
	seenInScene := make(map[string]bool)
	modified := false

	for pIdx := range sc.Paragraphs {
		p := &sc.Paragraphs[pIdx]
		mentions := gz.ScanParagraph(*p, nil)
		for _, m := range mentions {
			counts[m.EntityID]++
		}
		if autoLink && len(mentions) > 0 {
			if annotateParagraphFirstMentions(p, mentions, seenInScene) {
				modified = true
			}
		}
	}
	return counts, modified
}

func annotateParagraphFirstMentions(p *core.Paragraph, mentions []linker.Mention, seenInScene map[string]bool) bool {
	if strings.Contains(p.HTML, "<span data-entity=") {
		return false
	}
	var toWrap []linker.Mention
	for _, m := range mentions {
		if m.MatchKind == linker.MatchExplicit || m.Ambiguous || seenInScene[m.EntityID] {
			continue
		}
		seenInScene[m.EntityID] = true
		toWrap = append(toWrap, m)
	}
	if len(toWrap) == 0 {
		return false
	}
	slices.SortFunc(toWrap, func(a, b linker.Mention) int {
		return a.StartByte - b.StartByte
	})
	plain := p.PlainText
	var b strings.Builder
	b.WriteString("<p>")
	cursor := 0
	for _, m := range toWrap {
		if m.StartByte < cursor || m.EndByte > len(plain) || m.StartByte >= m.EndByte {
			continue
		}
		b.WriteString(stdhtml.EscapeString(plain[cursor:m.StartByte]))
		fmt.Fprintf(&b, `<span data-entity="%s:%s">%s</span>`,
			stdhtml.EscapeString(string(m.NoteType)),
			stdhtml.EscapeString(m.EntityID),
			stdhtml.EscapeString(plain[m.StartByte:m.EndByte]))
		cursor = m.EndByte
	}
	b.WriteString(stdhtml.EscapeString(plain[cursor:]))
	b.WriteString("</p>")
	p.HTML = b.String()
	return true
}

func recordSceneCoOccurrences(edgesMap map[string]*edgeAcc, counts map[string]int, sceneID string) {
	if len(counts) < minEdgeEntities {
		return
	}
	ids := make([]string, 0, len(counts))
	for id := range counts {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for i := range ids {
		for j := i + 1; j < len(ids); j++ {
			a, b := ids[i], ids[j]
			key := a + "|" + b
			acc, ok := edgesMap[key]
			if !ok {
				acc = &edgeAcc{from: a, to: b, setupSceneID: sceneID}
				edgesMap[key] = acc
			}
			acc.count++
		}
	}
}

func persistDerivedEdges(proj *storage.Project, g *bible.Graph, edgesMap map[string]*edgeAcc) (int, error) {
	keys := make([]string, 0, len(edgesMap))
	for k := range edgesMap {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	created := 0
	for _, k := range keys {
		acc := edgesMap[k]
		cat := inferEdgeCategory(g.Notes[acc.from].Type, g.Notes[acc.to].Type)
		_, err := bible.AddOrUpdateEdge(proj, g, core.Edge{
			From:         acc.from,
			To:           acc.to,
			Category:     cat,
			Label:        fmt.Sprintf("co-occurs (%d scene(s))", acc.count),
			SetupSceneID: acc.setupSceneID,
		})
		if err != nil {
			return 0, err
		}
		created++
	}
	return created, nil
}

func inferEdgeCategory(a, b core.NoteType) core.EdgeCategory {
	switch {
	case a == core.NoteTypeLocation || b == core.NoteTypeLocation:
		return core.EdgeLocation
	case a == core.NoteTypeFaction || b == core.NoteTypeFaction:
		return core.EdgeMembership
	case a == core.NoteTypeObject || b == core.NoteTypeObject:
		return core.EdgeOwnership
	case a == core.NoteTypeEvent || b == core.NoteTypeEvent:
		return core.EdgeCausal
	default:
		return core.EdgeRelationship
	}
}

func buildDerivedSheet(
	base core.SceneSheet,
	chID string,
	sc core.Scene,
	g *bible.Graph,
	counts map[string]int,
) core.SceneSheet {
	if base.ID == "" {
		base.ID = sc.ID
		base.ChapterID = chID
		base.SceneInChap = sc.SceneInChap
	}
	type rankedID struct {
		id    string
		count int
	}
	var chars, locs []rankedID
	var allIDs []string
	for id, n := range counts {
		allIDs = append(allIDs, id)
		note := g.Notes[id]
		switch note.Type {
		case core.NoteTypeCharacter:
			chars = append(chars, rankedID{id: id, count: n})
		case core.NoteTypeLocation:
			locs = append(locs, rankedID{id: id, count: n})
		default:
		}
	}
	sort.Strings(allIDs)
	base.CastIDs = mergeUniqueStrings(base.CastIDs, allIDs)
	if base.POV == "" && len(chars) > 0 {
		slices.SortFunc(chars, func(a, b rankedID) int { return b.count - a.count })
		base.POV = chars[0].id
	}
	if base.LocationID == "" && len(locs) > 0 {
		slices.SortFunc(locs, func(a, b rankedID) int { return b.count - a.count })
		base.LocationID = locs[0].id
	}
	return base
}

func saveOrderedSheets(proj *storage.Project, chID string, m map[int]core.SceneSheet) error {
	keys := make([]int, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	out := make([]core.SceneSheet, 0, len(keys))
	for _, k := range keys {
		out = append(out, m[k])
	}
	return proj.SaveSceneSheets(chID, out)
}

func mergeUniqueStrings(base, extra []string) []string {
	out := slices.Clone(base)
	for _, item := range extra {
		if item != "" && !slices.Contains(out, item) {
			out = append(out, item)
		}
	}
	return out
}

func extractSnippet(plain string, start, end int) string {
	s := max(0, start-snippetRadiusChars/2)
	e := min(len(plain), end+snippetRadiusChars)
	for s > 0 && unicode.IsLetter(rune(plain[s])) {
		s--
	}
	for e < len(plain) && unicode.IsLetter(rune(plain[e])) {
		e++
	}
	return strings.Join(strings.Fields(plain[s:e]), " ")
}

func hasAnyToken(haystack string, tokens []string) bool {
	for _, tok := range tokens {
		if strings.Contains(haystack, tok) {
			return true
		}
	}
	return false
}

func hasAnySuffixPhrase(left string, phrases []string) bool {
	trimmed := strings.TrimRight(left, " \t\n\"'“‘(")
	for _, ph := range phrases {
		if strings.HasSuffix(trimmed, ph) {
			return true
		}
	}
	return false
}

var (
	commonNonEntityCaps = map[string]bool{ //nolint:gochecknoglobals // immutable stopword table
		"The": true, "And": true, "But": true, "For": true, "Nor": true, "Yet": true,
		"Yes": true, "No": true, "Well": true, "Now": true, "Then": true, "Here": true,
		"There": true, "This": true, "That": true, "These": true, "Those": true, "What": true,
		"When": true, "Where": true, "Who": true, "Why": true, "How": true, "Which": true,
		"She": true, "He": true, "They": true, "Her": true, "His": true, "Their": true,
		"Our": true, "You": true, "Your": true, "God": true, "Christ": true, "Monday": true,
		"Tuesday": true, "Wednesday": true, "Thursday": true, "Friday": true, "Saturday": true,
		"Sunday": true, "January": true, "February": true, "March": true, "April": true,
		"May": true, "June": true, "July": true, "August": true, "September": true,
		"October": true, "November": true, "December": true, "Chapter": true, "Part": true,
		"One": true, "Two": true, "Three": true, "Four": true, "Five": true,
		"Six": true, "Seven": true, "Eight": true, "Nine": true, "Ten": true,
	}
	commonSentenceOpeners = map[string]bool{ //nolint:gochecknoglobals // immutable sentence-start stopword set
		"After": true, "Before": true, "Under": true, "Over": true, "Inside": true,
		"Outside": true, "Behind": true, "Across": true, "Beneath": true, "Beside": true,
		"Maybe": true, "Perhaps": true, "Still": true, "Later": true, "Cold": true,
		"Soon": true, "Today": true, "Tonight": true, "Tomorrow": true, "Yesterday": true,
		"Once": true, "Twice": true, "First": true, "Second": true, "Finally": true,
		"Everything": true, "Nothing": true, "Someone": true, "Anyone": true, "Everyone": true,
		"Another": true, "Other": true, "Each": true, "Every": true, "Only": true, "Just": true,
		"Look": true, "Give": true, "Stay": true, "Right": true, "Back": true, "Wait": true,
	}
	honorificTokens = map[string]bool{ //nolint:gochecknoglobals // immutable title prefix set
		"Captain": true, "Capt.": true, "Lord": true, "Lady": true, "Dr.": true,
		"Mr.": true, "Mrs.": true, "Ms.": true, "Inspector": true, "Professor": true,
		"Prof.": true, "Father": true, "Sister": true, "Brother": true, "King": true,
		"Queen": true, "Prince": true, "Princess": true, "Sir": true, "Madam": true,
		"Sergeant": true, "Detective": true, "Master": true,
	}
	locationHeadNouns = map[string]bool{ //nolint:gochecknoglobals // immutable location noun set
		"Manor": true, "Tower": true, "City": true, "Street": true, "Tavern": true,
		"Inn": true, "Keep": true, "Citadel": true, "Hall": true, "Forest": true,
		"Woods": true, "Station": true, "Harbor": true, "Harbour": true, "Dock": true,
		"Docks": true, "District": true, "Gate": true, "Bridge": true, "Palace": true,
		"Temple": true, "Vault": true, "Room": true, "Square": true, "Alley": true,
		"Lane": true, "Road": true, "Quarter": true, "Bay": true, "Port": true,
		"Wharf": true, "Spire": true, "Sanctum": true, "Shrine": true, "Library": true,
	}
	factionHeadNouns = map[string]bool{ //nolint:gochecknoglobals // immutable faction noun set
		"Order": true, "Guild": true, "Ministry": true, "Council": true, "Syndicate": true,
		"Guard": true, "Legion": true, "House": true, "Clan": true, "Alliance": true,
		"Empire": true, "Bureau": true, "Agency": true, "Coven": true, "Brotherhood": true,
		"Academy": true, "Watch": true, "Crown": true, "Company": true, "League": true,
	}
	objectHeadNouns = map[string]bool{ //nolint:gochecknoglobals // immutable artifact noun set
		"Blade": true, "Sword": true, "Dagger": true, "Amulet": true, "Ring": true,
		"Key": true, "Codex": true, "Scroll": true, "Tome": true, "Stone": true,
		"Orb": true, "Chalice": true, "Compass": true, "Relic": true, "Lantern": true,
		"Mirror": true, "Ledger": true, "Pendant": true, "Seal": true,
	}
	eventHeadNouns = map[string]bool{ //nolint:gochecknoglobals // immutable event noun set
		"Battle": true, "War": true, "Siege": true, "Treaty": true, "Massacre": true,
		"Rebellion": true, "Festival": true, "Cataclysm": true, "Uprising": true, "Night": true,
	}
	dialogueVerbs = []string{ //nolint:gochecknoglobals // immutable dialogue cue list
		" said", " asked", " replied", " whispered", " shouted", " muttered",
		" nodded", " smiled", " frowned", " glanced", " murmured", " snapped",
		" sighed", " hesitated", " stepped", " turned", " looked",
	}
	characterLeadCues = []string{ //nolint:gochecknoglobals // immutable character lead cue list
		"tell ", "told ", "met ", "watched ", "followed ", "beside ",
	}
	locationPreps = []string{ //nolint:gochecknoglobals // immutable spatial preposition list
		"in", "at", "into", "inside", "toward", "towards", "across", "from",
		"outside", "entered", "arrived at", "left", "near", "beneath", "through",
	}
	locationRightCues = []string{ //nolint:gochecknoglobals // immutable spatial suffix cue list
		" lay quiet", " loomed", " smelled of", " echoed", " crowded with",
	}
	objectLeadVerbs = []string{ //nolint:gochecknoglobals // immutable artifact verb list
		"drew ", "wielded ", "unsheathed ", "pocketed ", "clutched ", "handed over ", "stole ",
	}
)
