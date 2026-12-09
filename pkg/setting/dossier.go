package setting

import (
	"cmp"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/darkliquid/novel/pkg/bible"
	"github.com/darkliquid/novel/pkg/core"
	"github.com/darkliquid/novel/pkg/storage"
)

const (
	defaultMaxDossierExcerpts = 25
	maxCanonSummaryRunes      = 240
)

// DossierOptions configures how BuildAuditDossier collects setting entity prose excerpts.
type DossierOptions struct {
	SettingFilter string
	MaxExcerpts   int // default 25 if <= 0
}

// ProseExcerpt captures one manuscript paragraph mentioning a setting entity.
type ProseExcerpt struct {
	ChapterID    string `json:"chapterId"`
	ChapterNum   int    `json:"chapterNum"`
	SceneNum     int    `json:"sceneNum"`
	ParagraphIdx int    `json:"paragraphIdx"`
	SpatialCue   bool   `json:"spatialCue,omitempty"`
	Text         string `json:"text"`
}

// EntityExcerpt pairs a canonical setting entity with its spatial edges and prose excerpts.
type EntityExcerpt struct {
	EntityID     string            `json:"entityId"`
	EntityTitle  string            `json:"entityTitle"`
	NoteType     core.NoteType     `json:"noteType"`
	SettingScope string            `json:"settingScope"`
	Fields       map[string]string `json:"fields,omitempty"`
	CanonSummary string            `json:"canonSummary,omitempty"`
	SpatialEdges []core.Edge       `json:"spatialEdges,omitempty"`
	Excerpts     []ProseExcerpt    `json:"excerpts"`
}

// AuditDossier packages canonical setting facts alongside ranked manuscript prose excerpts
// for hybrid deterministic + LLM continuity review.
type AuditDossier struct {
	BookID         string          `json:"bookId"`
	BookTitle      string          `json:"bookTitle"`
	Settings       []string        `json:"settings"`
	EntityExcerpts []EntityExcerpt `json:"entityExcerpts"`
	Markdown       string          `json:"markdown"`
}

type settingEntityRecord struct {
	note         core.Note
	settingScope string
}

// BuildAuditDossier collects setting-layer entities referenced in the project's
// manuscript prose, ranks excerpts with spatial/travel/rule cues first, attaches
// location edges, and renders a Markdown summary.
func BuildAuditDossier(proj *storage.Project, opts DossierOptions) (*AuditDossier, error) {
	if proj == nil {
		return nil, errors.New("setting: project is required")
	}

	maxExcerpts := opts.MaxExcerpts
	if maxExcerpts <= 0 {
		maxExcerpts = defaultMaxDossierExcerpts
	}

	layers, err := bible.LoadGraphLayers(proj)
	if err != nil {
		return nil, fmt.Errorf("setting: load graph layers: %w", err)
	}

	settings, entities, locationEdges := collectDossierSettingData(layers, opts.SettingFilter)

	chapters, err := proj.LoadAllChapters()
	if err != nil {
		return nil, fmt.Errorf("setting: load chapters: %w", err)
	}

	entityIDs := slices.Sorted(maps.Keys(entities))
	entityExcerpts := make([]EntityExcerpt, 0, len(entityIDs))
	for _, id := range entityIDs {
		rec := entities[id]
		excerpts := scanEntityExcerpts(rec.note, chapters)
		if len(excerpts) == 0 {
			continue
		}
		slices.SortFunc(excerpts, compareProseExcerpts)
		if len(excerpts) > maxExcerpts {
			excerpts = excerpts[:maxExcerpts]
		}
		var fields map[string]string
		if len(rec.note.Fields) > 0 {
			fields = maps.Clone(rec.note.Fields)
		}
		entityExcerpts = append(entityExcerpts, EntityExcerpt{
			EntityID:     rec.note.ID,
			EntityTitle:  rec.note.Title,
			NoteType:     rec.note.Type,
			SettingScope: rec.settingScope,
			Fields:       fields,
			CanonSummary: summarizeCanonBody(rec.note.Body),
			SpatialEdges: edgesForEntity(locationEdges, rec.note.ID),
			Excerpts:     excerpts,
		})
	}

	capDossierExcerpts(entityExcerpts, maxExcerpts)

	dossier := &AuditDossier{
		BookID:         bookIdentifier(proj),
		BookTitle:      proj.Manifest.Title,
		Settings:       settings,
		EntityExcerpts: entityExcerpts,
	}
	dossier.Markdown = renderDossierMarkdown(dossier)
	return dossier, nil
}

func collectDossierSettingData(
	layers []bible.GraphLayer,
	settingFilter string,
) ([]string, map[string]settingEntityRecord, []core.Edge) {
	filter := strings.TrimSpace(settingFilter)
	seenSettings := make(map[string]bool)
	var settings []string
	entities := make(map[string]settingEntityRecord)
	var locationEdges []core.Edge

	for _, layer := range layers {
		for _, edge := range layer.Edges {
			if edge.Category == core.EdgeLocation {
				locationEdges = append(locationEdges, edge)
			}
		}
		if !strings.HasPrefix(layer.Scope, settingScopePrefix) {
			continue
		}
		settingID := settingIDFromScope(layer.Scope)
		if !matchesSettingFilter(layer.Scope, settingID, filter) {
			continue
		}
		if settingID != "" && !seenSettings[settingID] {
			seenSettings[settingID] = true
			settings = append(settings, settingID)
		}

		noteIDs := slices.Sorted(maps.Keys(layer.Notes))
		for _, id := range noteIDs {
			note := layer.Notes[id]
			if !isDossierNoteType(note.Type) {
				continue
			}
			entities[id] = settingEntityRecord{
				note:         note,
				settingScope: layer.Scope,
			}
		}
	}
	return settings, entities, locationEdges
}

func matchesSettingFilter(scope, settingID, filter string) bool {
	if filter == "" {
		return true
	}
	return strings.EqualFold(scope, filter) || strings.EqualFold(settingID, filter)
}

func isDossierNoteType(t core.NoteType) bool {
	switch t {
	case core.NoteTypeLocation,
		core.NoteTypeFaction,
		core.NoteTypeRule,
		core.NoteTypeObject,
		core.NoteTypeEvent,
		core.NoteTypeCharacter:
		return true
	default:
		return false
	}
}

func scanEntityExcerpts(note core.Note, chapters []core.Chapter) []ProseExcerpt {
	terms := entitySearchTerms(note)
	if len(terms) == 0 {
		return nil
	}

	var excerpts []ProseExcerpt
	for _, ch := range chapters {
		for _, sc := range ch.Scenes {
			sceneNum := sc.GlobalNum
			if sceneNum == 0 {
				sceneNum = sc.SceneInChap
			}
			for _, p := range sc.Paragraphs {
				text := strings.TrimSpace(p.PlainText)
				if text == "" || !matchesAnyTerm(text, terms) {
					continue
				}
				excerpts = append(excerpts, ProseExcerpt{
					ChapterID:    ch.ID,
					ChapterNum:   ch.Number,
					SceneNum:     sceneNum,
					ParagraphIdx: p.Index,
					SpatialCue:   hasSpatialCue(text),
					Text:         text,
				})
			}
		}
	}
	return excerpts
}

func entitySearchTerms(note core.Note) []string {
	seen := make(map[string]bool)
	var terms []string
	add := func(raw string) {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			return
		}
		key := strings.ToLower(trimmed)
		if seen[key] {
			return
		}
		seen[key] = true
		terms = append(terms, trimmed)
	}
	add(note.Title)
	for _, alias := range note.Aliases {
		add(alias)
	}
	return terms
}

func matchesAnyTerm(text string, terms []string) bool {
	for _, term := range terms {
		if containsWordFold(text, term) {
			return true
		}
	}
	return false
}

func hasSpatialCue(text string) bool {
	cues := [...]string{
		"north",
		"south",
		"east",
		"west",
		"miles",
		"mile",
		"km",
		"kilometer",
		"minutes",
		"hours",
		"walk",
		"drive",
		"train",
		"across",
		"beside",
		"border",
		"district",
		"ward",
		"law",
		"rule",
		"forbidden",
		"founded",
	}
	for _, cue := range cues {
		if containsWordFold(text, cue) {
			return true
		}
	}
	return false
}

func containsWordFold(text, term string) bool {
	_, _, ok := findWordFoldSpan(text, term)
	return ok
}

func findWordFoldSpan(text, term string) (int, int, bool) {
	if term == "" || text == "" {
		return 0, 0, false
	}
	lowerText := strings.ToLower(text)
	lowerTerm := strings.ToLower(term)
	if len(lowerText) != len(text) {
		return findWordFoldSpanRunes(text, term)
	}

	offset := 0
	for offset <= len(lowerText)-len(lowerTerm) {
		idx := strings.Index(lowerText[offset:], lowerTerm)
		if idx < 0 {
			return 0, 0, false
		}
		start := offset + idx
		end := start + len(lowerTerm)
		if isWordBoundary(text, start, end) {
			return start, end, true
		}
		offset = start + 1
	}
	return 0, 0, false
}

func findWordFoldSpanRunes(text, term string) (int, int, bool) {
	textRunes := []rune(text)
	termRunes := []rune(term)
	if len(termRunes) == 0 || len(termRunes) > len(textRunes) {
		return 0, 0, false
	}

	byteOffsets := make([]int, len(textRunes)+1)
	pos := 0
	for i, r := range textRunes {
		byteOffsets[i] = pos
		pos += utf8.RuneLen(r)
	}
	byteOffsets[len(textRunes)] = pos

	for i := 0; i <= len(textRunes)-len(termRunes); i++ {
		if !runesEqualFold(textRunes[i:i+len(termRunes)], termRunes) {
			continue
		}
		start := byteOffsets[i]
		end := byteOffsets[i+len(termRunes)]
		if isWordBoundary(text, start, end) {
			return start, end, true
		}
	}
	return 0, 0, false
}

func runesEqualFold(a, b []rune) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if unicode.ToLower(a[i]) != unicode.ToLower(b[i]) {
			return false
		}
	}
	return true
}

func isWordBoundary(text string, start, end int) bool {
	if start > 0 {
		prev, _ := utf8.DecodeLastRuneInString(text[:start])
		if isWordRune(prev) {
			return false
		}
	}
	if end < len(text) {
		next, _ := utf8.DecodeRuneInString(text[end:])
		if isWordRune(next) {
			return false
		}
	}
	return true
}

func isWordRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r)
}

func compareProseExcerpts(a, b ProseExcerpt) int {
	if a.SpatialCue != b.SpatialCue {
		if a.SpatialCue {
			return -1
		}
		return 1
	}
	if c := cmp.Compare(a.ChapterNum, b.ChapterNum); c != 0 {
		return c
	}
	if c := cmp.Compare(a.SceneNum, b.SceneNum); c != 0 {
		return c
	}
	return cmp.Compare(a.ParagraphIdx, b.ParagraphIdx)
}

func capDossierExcerpts(entities []EntityExcerpt, maxTotal int) {
	total := 0
	for _, ent := range entities {
		total += len(ent.Excerpts)
	}
	if total <= maxTotal {
		return
	}

	type excerptRef struct {
		entityIdx  int
		excerptIdx int
		excerpt    ProseExcerpt
	}
	refs := make([]excerptRef, 0, total)
	for ei, ent := range entities {
		for xi, ex := range ent.Excerpts {
			refs = append(refs, excerptRef{entityIdx: ei, excerptIdx: xi, excerpt: ex})
		}
	}
	slices.SortFunc(refs, func(a, b excerptRef) int {
		if c := compareProseExcerpts(a.excerpt, b.excerpt); c != 0 {
			return c
		}
		return cmp.Compare(a.entityIdx, b.entityIdx)
	})

	keep := make([]map[int]bool, len(entities))
	for i := range maxTotal {
		ref := refs[i]
		if keep[ref.entityIdx] == nil {
			keep[ref.entityIdx] = make(map[int]bool)
		}
		keep[ref.entityIdx][ref.excerptIdx] = true
	}

	for ei := range entities {
		kept := make([]ProseExcerpt, 0, len(keep[ei]))
		for xi, ex := range entities[ei].Excerpts {
			if keep[ei][xi] {
				kept = append(kept, ex)
			}
		}
		entities[ei].Excerpts = kept
	}
}

func edgesForEntity(edges []core.Edge, entityID string) []core.Edge {
	var matched []core.Edge
	for _, edge := range edges {
		if edge.From == entityID || edge.To == entityID {
			matched = append(matched, edge)
		}
	}
	return matched
}

func summarizeCanonBody(body string) string {
	collapsed := strings.Join(strings.Fields(body), " ")
	if collapsed == "" {
		return ""
	}
	runes := []rune(collapsed)
	if len(runes) <= maxCanonSummaryRunes {
		return collapsed
	}
	return strings.TrimSpace(string(runes[:maxCanonSummaryRunes])) + "..."
}

func renderDossierMarkdown(dossier *AuditDossier) string {
	var sb strings.Builder
	title := dossier.BookTitle
	if title == "" {
		title = dossier.BookID
	}
	fmt.Fprintf(&sb, "# Setting Audit Dossier: %s\n\n", title)
	fmt.Fprintf(&sb, "- Book ID: `%s`\n", dossier.BookID)
	if len(dossier.Settings) > 0 {
		fmt.Fprintf(&sb, "- Settings: %s\n", strings.Join(dossier.Settings, ", "))
	}
	sb.WriteByte('\n')

	if len(dossier.EntityExcerpts) == 0 {
		sb.WriteString("No setting entity mentions found in manuscript prose.\n")
		return sb.String()
	}

	for _, ent := range dossier.EntityExcerpts {
		fmt.Fprintf(
			&sb,
			"## %s (`%s`, %s, `%s`)\n\n",
			ent.EntityTitle,
			ent.EntityID,
			ent.NoteType,
			ent.SettingScope,
		)
		if len(ent.Fields) > 0 {
			for _, key := range slices.Sorted(maps.Keys(ent.Fields)) {
				fmt.Fprintf(&sb, "- **%s:** %s\n", key, ent.Fields[key])
			}
		}
		if ent.CanonSummary != "" {
			fmt.Fprintf(&sb, "- **Canon Summary:** %s\n", ent.CanonSummary)
		}
		if len(ent.SpatialEdges) > 0 {
			sb.WriteString("- **Spatial Edges:** ")
			parts := make([]string, 0, len(ent.SpatialEdges))
			for _, edge := range ent.SpatialEdges {
				parts = append(parts, fmt.Sprintf("%s --[%s]--> %s", edge.From, edge.Label, edge.To))
			}
			sb.WriteString(strings.Join(parts, "; "))
			sb.WriteByte('\n')
		}
		sb.WriteString("\n### Excerpts\n\n")
		for _, ex := range ent.Excerpts {
			cue := ""
			if ex.SpatialCue {
				cue = " [spatial cue]"
			}
			fmt.Fprintf(
				&sb,
				"- `ch%d s%d p%d`%s: %s\n",
				ex.ChapterNum,
				ex.SceneNum,
				ex.ParagraphIdx,
				cue,
				ex.Text,
			)
		}
		sb.WriteByte('\n')
	}
	return sb.String()
}
