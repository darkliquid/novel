package edittools

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/darkliquid/novel/pkg/attribution"
	"github.com/darkliquid/novel/pkg/bible"
	"github.com/darkliquid/novel/pkg/core"
	"github.com/darkliquid/novel/pkg/storage"
)

// RenamePair maps an old term/entity name to its replacement.
type RenamePair struct {
	From string `json:"from" yaml:"from"`
	To   string `json:"to"   yaml:"to"`
}

// RenameSpec wraps a list of rename pairs loaded from YAML or JSON.
type RenameSpec struct {
	Pairs []RenamePair `json:"pairs" yaml:"pairs"`
}

// RenameOptions configures a manuscript-wide term/entity rename.
type RenameOptions struct {
	Pairs              []RenamePair
	Scopes             []Scope
	Chapters           []string
	WordBoundary       bool
	IgnoreCase         bool
	PreserveCase       bool
	DryRun             bool
	ContextRunes       int
	MaxPreviews        int
	Author             string
	IsAI               bool
	NoSnapshot         bool
	IncludeSharedNotes bool
}

// RenamePairSummary tracks replacement counts for one rename pair.
type RenamePairSummary struct {
	From         string `json:"from"`
	To           string `json:"to"`
	ChapterHits  int    `json:"chapterHits"`
	NoteHits     int    `json:"noteHits"`
	SheetHits    int    `json:"sheetHits"`
	ManifestHits int    `json:"manifestHits"`
	TotalHits    int    `json:"totalHits"`
}

// RenamePreview shows a single before/after rename excerpt.
type RenamePreview struct {
	Scope    Scope  `json:"scope"`
	Location string `json:"location"`
	Matched  string `json:"matched"`
	Before   string `json:"before"`
	After    string `json:"after"`
}

// RenameReport summarizes a dry-run or applied rename across project scopes.
type RenameReport struct {
	DryRun          bool                `json:"dryRun"`
	Snapshot        string              `json:"snapshot,omitempty"`
	Scopes          []Scope             `json:"scopes"`
	TotalMatches    int                 `json:"totalMatches"`
	ChaptersChanged int                 `json:"chaptersChanged"`
	NotesChanged    int                 `json:"notesChanged"`
	SheetsChanged   int                 `json:"sheetsChanged"`
	ManifestChanged bool                `json:"manifestChanged"`
	PairResults     []RenamePairSummary `json:"pairResults"`
	Previews        []RenamePreview     `json:"previews,omitempty"`
}

// LoadRenamePairs loads rename pairs from a YAML or JSON file supporting:
// (1) {pairs: [{from, to}]}, (2) [{from, to}], or (3) a flat {"old": "new"} map.
func LoadRenamePairs(path string) ([]RenamePair, error) {
	var wrapped RenameSpec
	if err := LoadSpecFile(path, &wrapped); err == nil && len(wrapped.Pairs) > 0 {
		return validateRenamePairs(wrapped.Pairs)
	}
	var direct []RenamePair
	if err := LoadSpecFile(path, &direct); err == nil && len(direct) > 0 {
		return validateRenamePairs(direct)
	}
	var kv map[string]string
	if err := LoadSpecFile(path, &kv); err != nil {
		return nil, err
	}
	if len(kv) == 0 {
		return nil, fmt.Errorf("edittools: rename map %q is empty", path)
	}
	pairs := make([]RenamePair, 0, len(kv))
	for k, v := range kv {
		pairs = append(pairs, RenamePair{From: k, To: v})
	}
	return validateRenamePairs(pairs)
}

func validateRenamePairs(pairs []RenamePair) ([]RenamePair, error) {
	out := make([]RenamePair, 0, len(pairs))
	for _, p := range pairs {
		if p.From == "" {
			return nil, errors.New("edittools: rename pair has empty 'from' value")
		}
		if p.From == p.To {
			continue
		}
		out = append(out, p)
	}
	if len(out) == 0 {
		return nil, errors.New("edittools: no non-trivial rename pairs provided")
	}
	return out, nil
}

// SortRenamePairsLongestFirst orders pairs by descending rune length of From
// (breaking ties lexicographically) so full names apply before partial names.
func SortRenamePairsLongestFirst(pairs []RenamePair) []RenamePair {
	sorted := slices.Clone(pairs)
	slices.SortFunc(sorted, func(a, b RenamePair) int {
		la := utf8.RuneCountInString(a.From)
		lb := utf8.RuneCountInString(b.From)
		if la != lb {
			return lb - la
		}
		return strings.Compare(a.From, b.From)
	})
	return sorted
}

// Rename applies longest-first term/entity renames across chapters (HTML-safe),
// Story Bible notes, scene sheets, and book manifest fields.
func Rename(proj *storage.Project, opts RenameOptions) (RenameReport, error) {
	validPairs, err := validateRenamePairs(opts.Pairs)
	if err != nil {
		return RenameReport{}, err
	}
	orderedPairs := SortRenamePairsLongestFirst(validPairs)
	scopes := opts.Scopes
	if len(scopes) == 0 {
		scopes = []Scope{ScopeChapters, ScopeNotes, ScopeSheets, ScopeManifest}
	}
	ctxRunes := opts.ContextRunes
	if ctxRunes <= 0 {
		ctxRunes = defaultContextRunes
	}
	maxPreviews := opts.MaxPreviews
	if maxPreviews == 0 {
		maxPreviews = defaultMaxPreviews
	}

	matchers := make([]TextMatcher, len(orderedPairs))
	pairResults := make([]RenamePairSummary, len(orderedPairs))
	for i, p := range orderedPairs {
		m, mErr := NewTextMatcher(MatchConfig{
			From:         p.From,
			To:           p.To,
			WordBoundary: opts.WordBoundary,
			IgnoreCase:   opts.IgnoreCase,
			PreserveCase: opts.PreserveCase,
		})
		if mErr != nil {
			return RenameReport{}, mErr
		}
		matchers[i] = m
		pairResults[i] = RenamePairSummary{From: p.From, To: p.To}
	}

	rep := RenameReport{
		DryRun:      opts.DryRun,
		Scopes:      scopes,
		PairResults: pairResults,
	}

	allChapters, err := proj.LoadAllChapters()
	if err != nil {
		return RenameReport{}, fmt.Errorf("edittools: load chapters: %w", err)
	}
	targetChapters, err := FilterChapters(proj, allChapters, opts.Chapters)
	if err != nil {
		return RenameReport{}, err
	}

	var chPlans []*preparedChapter
	if HasScope(scopes, ScopeChapters) {
		chPlans, err = planChapterRenames(targetChapters, matchers, &rep, ctxRunes, maxPreviews)
		if err != nil {
			return RenameReport{}, err
		}
	}

	var dirtyNotes []dirtyNotePlan
	var graph *bible.Graph
	if HasScope(scopes, ScopeNotes) {
		graph, dirtyNotes, err = planNoteRenames(proj, matchers, &rep, ctxRunes, maxPreviews, opts.IncludeSharedNotes)
		if err != nil {
			return RenameReport{}, err
		}
	}

	var dirtySheets map[string][]core.SceneSheet
	if HasScope(scopes, ScopeSheets) {
		dirtySheets, err = planSheetRenames(proj, targetChapters, matchers, &rep, ctxRunes, maxPreviews)
		if err != nil {
			return RenameReport{}, err
		}
	}

	if HasScope(scopes, ScopeManifest) {
		planManifestRenames(&proj.Manifest, matchers, &rep, ctxRunes, maxPreviews, opts.DryRun)
	}

	for i := range rep.PairResults {
		pr := &rep.PairResults[i]
		pr.TotalHits = pr.ChapterHits + pr.NoteHits + pr.SheetHits + pr.ManifestHits
		rep.TotalMatches += pr.TotalHits
	}

	if opts.DryRun || rep.TotalMatches == 0 {
		return rep, nil
	}

	if err := commitRenames(proj, chPlans, graph, dirtyNotes, dirtySheets, &rep, opts); err != nil {
		return RenameReport{}, err
	}
	return rep, nil
}

func planChapterRenames(
	chapters []core.Chapter,
	matchers []TextMatcher,
	rep *RenameReport,
	ctxRunes, maxPreviews int,
) ([]*preparedChapter, error) {
	plans, _ := buildChapterPlans(chapters)
	for _, plan := range plans {
		for sIdx := range plan.chapter.Scenes {
			sc := &plan.chapter.Scenes[sIdx]
			for mIdx, matcher := range matchers {
				hits, scPreviews, err := applyMatcherToScene(
					plan.chapter.Number, sc, matcher, mIdx+1, 0, ctxRunes,
					remainingPreviews(maxPreviews, len(rep.Previews)),
				)
				if err != nil {
					return nil, err
				}
				if hits == 0 {
					continue
				}
				plan.dirty = true
				plan.dirtyScenes[sc.ID] = true
				rep.PairResults[mIdx].ChapterHits += hits
				for _, pv := range scPreviews {
					rep.Previews = append(rep.Previews, RenamePreview{
						Scope:    ScopeChapters,
						Location: fmt.Sprintf("ch%d %s ¶%d", pv.ChapterNum, pv.SceneID, pv.ParaIdx),
						Matched:  pv.Matched,
						Before:   pv.Before,
						After:    pv.After,
					})
				}
			}
		}
		if plan.dirty {
			rep.ChaptersChanged++
		}
	}
	return plans, nil
}

type dirtyNotePlan struct {
	note       core.Note
	beforeBody string
}

func planNoteRenames(
	proj *storage.Project,
	matchers []TextMatcher,
	rep *RenameReport,
	ctxRunes, maxPreviews int,
	includeShared bool,
) (*bible.Graph, []dirtyNotePlan, error) {
	g, err := bible.LoadGraph(proj)
	if err != nil {
		return nil, nil, fmt.Errorf("edittools: load bible graph: %w", err)
	}
	var dirty []dirtyNotePlan
	for _, note := range bible.ListNotes(g, "") {
		if !includeShared && note.SourceScope != "" && note.SourceScope != "book" {
			continue
		}
		beforeBody := attribution.NotePlainText(note)
		changed := false
		for mIdx, matcher := range matchers {
			hits, previews := applyMatcherToNote(
				&note,
				matcher,
				ctxRunes,
				remainingPreviews(maxPreviews, len(rep.Previews)),
			)
			if hits > 0 {
				changed = true
				rep.PairResults[mIdx].NoteHits += hits
				rep.Previews = append(rep.Previews, previews...)
			}
		}
		if changed {
			dirty = append(dirty, dirtyNotePlan{note: note, beforeBody: beforeBody})
			rep.NotesChanged++
		}
	}
	return g, dirty, nil
}

func applyMatcherToNote(
	note *core.Note,
	matcher TextMatcher,
	ctxRunes, previewBudget int,
) (int, []RenamePreview) {
	hits := 0
	var previews []RenamePreview
	applyField := func(loc string, val *string) {
		updated, occs := ReplacePlain(*val, matcher, 0, ctxRunes)
		if len(occs) == 0 {
			return
		}
		*val = updated
		hits += len(occs)
		for _, occ := range occs {
			if previewBudget >= 0 && len(previews) >= previewBudget {
				break
			}
			previews = append(previews, RenamePreview{
				Scope:    ScopeNotes,
				Location: loc,
				Matched:  occ.Matched,
				Before:   occ.Before,
				After:    occ.After,
			})
		}
	}

	applyField("note:"+note.ID+":title", &note.Title)
	applyField("note:"+note.ID+":body", &note.Body)
	for i := range note.Aliases {
		applyField("note:"+note.ID+":alias", &note.Aliases[i])
	}
	for i := range note.ContextualAliases {
		applyField("note:"+note.ID+":contextualAlias", &note.ContextualAliases[i])
	}
	if len(note.Fields) > 0 {
		keys := make([]string, 0, len(note.Fields))
		for k := range note.Fields {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		for _, k := range keys {
			v := note.Fields[k]
			applyField("note:"+note.ID+":field."+k, &v)
			note.Fields[k] = v
		}
	}
	return hits, previews
}

func planSheetRenames(
	proj *storage.Project,
	chapters []core.Chapter,
	matchers []TextMatcher,
	rep *RenameReport,
	ctxRunes, maxPreviews int,
) (map[string][]core.SceneSheet, error) {
	dirty := make(map[string][]core.SceneSheet)
	for _, ch := range chapters {
		sheets, err := proj.LoadSceneSheets(ch.ID)
		if err != nil {
			return nil, fmt.Errorf("edittools: load sheets %s: %w", ch.ID, err)
		}
		chDirty := false
		for i := range sheets {
			shDirty := false
			for mIdx, matcher := range matchers {
				hits, previews := applyMatcherToSheet(
					&sheets[i], matcher, ctxRunes, remainingPreviews(maxPreviews, len(rep.Previews)),
				)
				if hits > 0 {
					shDirty = true
					chDirty = true
					rep.PairResults[mIdx].SheetHits += hits
					rep.Previews = append(rep.Previews, previews...)
				}
			}
			if shDirty {
				rep.SheetsChanged++
			}
		}
		if chDirty {
			dirty[ch.ID] = sheets
		}
	}
	return dirty, nil
}

func applyMatcherToSheet(
	sh *core.SceneSheet,
	matcher TextMatcher,
	ctxRunes, previewBudget int,
) (int, []RenamePreview) {
	hits := 0
	var previews []RenamePreview
	fields := []struct {
		name string
		ptr  *string
	}{
		{"title", &sh.Title},
		{"synopsis", &sh.Synopsis},
		{"pov", &sh.POV},
		{"goal", &sh.Goal},
		{"conflict", &sh.Conflict},
		{"turn", &sh.Turn},
		{"change", &sh.Change},
		{"causalLink", &sh.CausalLink},
	}
	for _, f := range fields {
		updated, occs := ReplacePlain(*f.ptr, matcher, 0, ctxRunes)
		if len(occs) == 0 {
			continue
		}
		*f.ptr = updated
		hits += len(occs)
		for _, occ := range occs {
			if previewBudget >= 0 && len(previews) >= previewBudget {
				break
			}
			previews = append(previews, RenamePreview{
				Scope:    ScopeSheets,
				Location: "sheet:" + sh.ID + ":" + f.name,
				Matched:  occ.Matched,
				Before:   occ.Before,
				After:    occ.After,
			})
		}
	}
	return hits, previews
}

func planManifestRenames(
	manifest *core.BookManifest,
	matchers []TextMatcher,
	rep *RenameReport,
	ctxRunes, maxPreviews int,
	dryRun bool,
) {
	applyMap := func(label string, m map[string]string) {
		keys := make([]string, 0, len(m))
		for k := range m {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		for _, k := range keys {
			val := m[k]
			for mIdx, matcher := range matchers {
				updated, occs := ReplacePlain(val, matcher, 0, ctxRunes)
				if len(occs) == 0 {
					continue
				}
				val = updated
				rep.ManifestChanged = true
				rep.PairResults[mIdx].ManifestHits += len(occs)
				for _, occ := range occs {
					if maxPreviews >= 0 && len(rep.Previews) >= maxPreviews {
						break
					}
					rep.Previews = append(rep.Previews, RenamePreview{
						Scope:    ScopeManifest,
						Location: label + ":" + k,
						Matched:  occ.Matched,
						Before:   occ.Before,
						After:    occ.After,
					})
				}
			}
			if !dryRun {
				m[k] = val
			}
		}
	}
	applyMap("chapterTitle", manifest.ChapterTitles)
	applyMap("chapterNote", manifest.ChapterNotes)
	applyMap("sectionNote", manifest.SectionNotes)
}

func commitRenames(
	proj *storage.Project,
	chPlans []*preparedChapter,
	g *bible.Graph,
	dirtyNotes []dirtyNotePlan,
	dirtySheets map[string][]core.SceneSheet,
	rep *RenameReport,
	opts RenameOptions,
) error {
	if rep.ChaptersChanged > 0 {
		snapName, err := commitChapterPlans(
			proj, chPlans, "pre-edit-rename", opts.Author, opts.IsAI, opts.NoSnapshot,
		)
		if err != nil {
			return err
		}
		rep.Snapshot = snapName
	}

	actor, mode := resolveAttributionActorMode(opts.IsAI)
	resolvedAuthor := attribution.ResolveAuthor(proj, opts.Author)
	for _, dn := range dirtyNotes {
		targetID := attribution.NoteTargetID(dn.note.ID)
		_, _ = attribution.StampTargetUntrackedAsHuman(proj, targetID, dn.beforeBody, resolvedAuthor)
		saved, err := bible.UpsertNote(proj, g, dn.note)
		if err != nil {
			return fmt.Errorf("edittools: save renamed note %s: %w", dn.note.ID, err)
		}
		_, _ = attribution.RecordDiff(
			proj, targetID, dn.beforeBody, attribution.NotePlainText(saved),
			resolvedAuthor, actor, mode,
		)
	}
	for chID, sheets := range dirtySheets {
		if err := proj.SaveSceneSheets(chID, sheets); err != nil {
			return fmt.Errorf("edittools: save renamed sheets %s: %w", chID, err)
		}
	}
	if rep.ManifestChanged {
		if err := proj.SaveManifest(); err != nil {
			return fmt.Errorf("edittools: save renamed manifest: %w", err)
		}
	}
	if rep.ChaptersChanged > 0 {
		_, _ = proj.RecalcWordCount()
	}
	return nil
}

// FormatRenameText formats a RenameReport as readable terminal text.
func FormatRenameText(rep RenameReport) string {
	var sb strings.Builder
	mode := modeApplied
	if rep.DryRun {
		mode = modeDryRun
	}
	fmt.Fprintf(
		&sb,
		"# Entity/Term Rename (%s): %d match(es) — chapters=%d notes=%d sheets=%d manifest=%t\n",
		mode,
		rep.TotalMatches,
		rep.ChaptersChanged,
		rep.NotesChanged,
		rep.SheetsChanged,
		rep.ManifestChanged,
	)
	if rep.Snapshot != "" {
		fmt.Fprintf(&sb, "Snapshot: %s\n", rep.Snapshot)
	}
	for _, pr := range rep.PairResults {
		fmt.Fprintf(&sb, "- %q -> %q: %d total (ch=%d notes=%d sheets=%d manifest=%d)\n",
			pr.From, pr.To, pr.TotalHits, pr.ChapterHits, pr.NoteHits, pr.SheetHits, pr.ManifestHits)
	}
	if len(rep.Previews) > 0 {
		sb.WriteString("\n## Previews\n")
		for _, pv := range rep.Previews {
			fmt.Fprintf(&sb, "- [%s %s]\n  - %s\n  + %s\n", pv.Scope, pv.Location, pv.Before, pv.After)
		}
	}
	return sb.String()
}
