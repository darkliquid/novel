package edittools

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/darkliquid/novel/pkg/core"
	"github.com/darkliquid/novel/pkg/storage"
)

// SceneSheetPatch describes partial updates to apply to one or more scene sheets.
type SceneSheetPatch struct {
	Scene          string   `json:"scene"                    yaml:"scene"`
	Title          *string  `json:"title,omitempty"          yaml:"title,omitempty"`
	Synopsis       *string  `json:"synopsis,omitempty"       yaml:"synopsis,omitempty"`
	SynopsisAppend string   `json:"synopsisAppend,omitempty" yaml:"synopsis_append,omitempty"`
	Status         *string  `json:"status,omitempty"         yaml:"status,omitempty"`
	POV            *string  `json:"pov,omitempty"            yaml:"pov,omitempty"`
	LocationID     *string  `json:"locationId,omitempty"     yaml:"location_id,omitempty"`
	Goal           *string  `json:"goal,omitempty"           yaml:"goal,omitempty"`
	Conflict       *string  `json:"conflict,omitempty"       yaml:"conflict,omitempty"`
	Turn           *string  `json:"turn,omitempty"           yaml:"turn,omitempty"`
	Change         *string  `json:"change,omitempty"         yaml:"change,omitempty"`
	Polarity       *string  `json:"polarity,omitempty"       yaml:"polarity,omitempty"`
	ElapsedTime    *string  `json:"elapsedTime,omitempty"    yaml:"elapsed_time,omitempty"`
	CausalLink     *string  `json:"causalLink,omitempty"     yaml:"causal_link,omitempty"`
	CastIDs        []string `json:"castIds,omitempty"        yaml:"cast_ids,omitempty"`
	ReplaceCast    bool     `json:"replaceCast,omitempty"    yaml:"replace_cast,omitempty"`
	AddCast        []string `json:"addCast,omitempty"        yaml:"add_cast,omitempty"`
	RemoveCast     []string `json:"removeCast,omitempty"     yaml:"remove_cast,omitempty"`
}

// PatchSheetsSpec wraps a batch of scene sheet patches loaded from YAML or JSON.
type PatchSheetsSpec struct {
	Patches []SceneSheetPatch `json:"patches" yaml:"patches"`
}

// PatchSheetsOptions configures batch scene-sheet patching.
type PatchSheetsOptions struct {
	Patches []SceneSheetPatch
	DryRun  bool
}

// SheetPatchResult records changes made to a single scene sheet.
type SheetPatchResult struct {
	SceneID       string   `json:"sceneId"`
	ChapterID     string   `json:"chapterId"`
	ChapterNum    int      `json:"chapterNum"`
	SceneInChap   int      `json:"sceneInChapter"`
	Created       bool     `json:"created,omitempty"`
	ChangedFields []string `json:"changedFields"`
}

// PatchSheetsReport summarizes a dry-run or applied batch scene-sheet patch.
type PatchSheetsReport struct {
	DryRun        bool               `json:"dryRun"`
	PatchesInput  int                `json:"patchesInput"`
	SheetsChanged int                `json:"sheetsChanged"`
	FilesChanged  int                `json:"filesChanged"`
	Results       []SheetPatchResult `json:"results"`
}

// LoadPatchSheetsSpec loads scene sheet patches from YAML or JSON supporting
// either {patches: [...]} or a bare array [...].
func LoadPatchSheetsSpec(path string) ([]SceneSheetPatch, error) {
	var wrapped PatchSheetsSpec
	if err := LoadSpecFile(path, &wrapped); err == nil && len(wrapped.Patches) > 0 {
		return wrapped.Patches, nil
	}
	var direct []SceneSheetPatch
	if err := LoadSpecFile(path, &direct); err != nil {
		return nil, err
	}
	if len(direct) == 0 {
		return nil, fmt.Errorf("edittools: spec %q contains no scene sheet patches", path)
	}
	return direct, nil
}

type sceneMetaEntry struct {
	ch core.Chapter
	sc core.Scene
}

// PatchSheets applies partial updates across one or more scenes/<chapterId>.json files.
func PatchSheets(proj *storage.Project, opts PatchSheetsOptions) (PatchSheetsReport, error) {
	if len(opts.Patches) == 0 {
		return PatchSheetsReport{}, errors.New("edittools: at least one scene sheet patch is required")
	}
	chapters, err := proj.LoadAllChapters()
	if err != nil {
		return PatchSheetsReport{}, fmt.Errorf("edittools: load chapters: %w", err)
	}
	sceneMeta := indexSceneMeta(chapters)
	sheetsByChapter := make(map[string][]core.SceneSheet)
	dirtyChapters := make(map[string]bool)

	rep := PatchSheetsReport{
		DryRun:       opts.DryRun,
		PatchesInput: len(opts.Patches),
	}

	for idx, patch := range opts.Patches {
		results, err := applyPatchSpecEntry(proj, chapters, sceneMeta, sheetsByChapter, dirtyChapters, idx, patch)
		if err != nil {
			return PatchSheetsReport{}, err
		}
		rep.Results = append(rep.Results, results...)
	}

	rep.SheetsChanged = len(rep.Results)
	rep.FilesChanged = len(dirtyChapters)
	if opts.DryRun || len(dirtyChapters) == 0 {
		return rep, nil
	}
	if err := writeDirtySheets(proj, sheetsByChapter, dirtyChapters); err != nil {
		return PatchSheetsReport{}, err
	}
	return rep, nil
}

func indexSceneMeta(chapters []core.Chapter) map[string]sceneMetaEntry {
	meta := make(map[string]sceneMetaEntry)
	for _, ch := range chapters {
		for _, sc := range ch.Scenes {
			meta[sc.ID] = sceneMetaEntry{ch: ch, sc: sc}
		}
	}
	return meta
}

func applyPatchSpecEntry(
	proj *storage.Project,
	chapters []core.Chapter,
	sceneMeta map[string]sceneMetaEntry,
	sheetsByChapter map[string][]core.SceneSheet,
	dirtyChapters map[string]bool,
	idx int,
	patch SceneSheetPatch,
) ([]SheetPatchResult, error) {
	if err := validateSheetPatch(idx, patch); err != nil {
		return nil, err
	}
	targetSet, err := ResolveSceneIDSet(chapters, []string{patch.Scene})
	if err != nil {
		return nil, fmt.Errorf("patch #%d: %w", idx+1, err)
	}
	var results []SheetPatchResult
	for _, scID := range orderedSceneIDs(chapters, targetSet) {
		meta := sceneMeta[scID]
		sheets, ok := sheetsByChapter[meta.ch.ID]
		if !ok {
			loaded, lErr := proj.LoadSceneSheets(meta.ch.ID)
			if lErr != nil {
				return nil, fmt.Errorf("edittools: load sheets for %s: %w", meta.ch.ID, lErr)
			}
			sheets = loaded
		}
		updatedSheets, res := applySingleSheetPatch(sheets, meta.ch, meta.sc, patch)
		sheetsByChapter[meta.ch.ID] = updatedSheets
		if len(res.ChangedFields) > 0 {
			dirtyChapters[meta.ch.ID] = true
			results = append(results, res)
		}
	}
	return results, nil
}

func writeDirtySheets(
	proj *storage.Project,
	sheetsByChapter map[string][]core.SceneSheet,
	dirtyChapters map[string]bool,
) error {
	dirtyIDs := make([]string, 0, len(dirtyChapters))
	for chID := range dirtyChapters {
		dirtyIDs = append(dirtyIDs, chID)
	}
	slices.Sort(dirtyIDs)
	for _, chID := range dirtyIDs {
		if err := proj.SaveSceneSheets(chID, sheetsByChapter[chID]); err != nil {
			return fmt.Errorf("edittools: save sheets %s: %w", chID, err)
		}
	}
	return nil
}

func validateSheetPatch(idx int, p SceneSheetPatch) error {
	if strings.TrimSpace(p.Scene) == "" {
		return fmt.Errorf("edittools: patch #%d missing required 'scene' selector", idx+1)
	}
	if p.Status != nil && *p.Status != "" {
		switch core.SceneStatus(*p.Status) {
		case core.StatusToWrite, core.StatusDraft, core.StatusToRevise, core.StatusRevised, core.StatusDone:
		default:
			return fmt.Errorf(
				"edittools: patch #%d invalid status %q (valid: to_write, draft, to_revise, revised, done)",
				idx+1, *p.Status,
			)
		}
	}
	if p.Polarity != nil && *p.Polarity != "" {
		switch core.Polarity(*p.Polarity) {
		case core.PolarityPositive, core.PolarityNegative, core.PolarityMixed, core.PolarityFlat:
		default:
			return fmt.Errorf(
				"edittools: patch #%d invalid polarity %q (valid: +, -, +/-, =)",
				idx+1, *p.Polarity,
			)
		}
	}
	return nil
}

func orderedSceneIDs(chapters []core.Chapter, set map[string]bool) []string {
	var out []string
	for _, ch := range chapters {
		for _, sc := range ch.Scenes {
			if set[sc.ID] {
				out = append(out, sc.ID)
			}
		}
	}
	return out
}

func applySingleSheetPatch(
	sheets []core.SceneSheet,
	ch core.Chapter,
	sc core.Scene,
	patch SceneSheetPatch,
) ([]core.SceneSheet, SheetPatchResult) {
	foundIdx := -1
	for i := range sheets {
		if sheets[i].SceneInChap == sc.SceneInChap {
			foundIdx = i
			break
		}
	}
	created := foundIdx < 0
	var sh core.SceneSheet
	if created {
		sh = core.SceneSheet{
			ID:          sc.ID,
			ChapterID:   ch.ID,
			SceneInChap: sc.SceneInChap,
			Title:       sc.Title,
		}
	} else {
		sh = sheets[foundIdx]
		sh.CastIDs = slices.Clone(sh.CastIDs)
	}

	changed := mergeSheetPatchFields(&sh, patch)
	if len(changed) == 0 {
		return sheets, SheetPatchResult{}
	}
	if created {
		sheets = append(sheets, sh)
	} else {
		sheets[foundIdx] = sh
	}
	return sheets, SheetPatchResult{
		SceneID:       sc.ID,
		ChapterID:     ch.ID,
		ChapterNum:    ch.Number,
		SceneInChap:   sc.SceneInChap,
		Created:       created,
		ChangedFields: changed,
	}
}

func mergeSheetPatchFields(sh *core.SceneSheet, p SceneSheetPatch) []string {
	var changed []string
	setStr := func(name string, dst *string, src *string) {
		if src != nil && *dst != *src {
			*dst = *src
			changed = append(changed, name)
		}
	}
	setStr("title", &sh.Title, p.Title)
	setStr("synopsis", &sh.Synopsis, p.Synopsis)
	if app := strings.TrimSpace(p.SynopsisAppend); app != "" {
		if !strings.Contains(sh.Synopsis, app) {
			if strings.TrimSpace(sh.Synopsis) == "" {
				sh.Synopsis = app
			} else {
				sh.Synopsis = strings.TrimRight(sh.Synopsis, " \t\n") + " " + app
			}
			changed = append(changed, "synopsis")
		}
	}
	if p.Status != nil && string(sh.Status) != *p.Status {
		sh.Status = core.SceneStatus(*p.Status)
		changed = append(changed, "status")
	}
	setStr("pov", &sh.POV, p.POV)
	setStr("locationId", &sh.LocationID, p.LocationID)
	setStr("goal", &sh.Goal, p.Goal)
	setStr("conflict", &sh.Conflict, p.Conflict)
	setStr("turn", &sh.Turn, p.Turn)
	setStr("change", &sh.Change, p.Change)
	if p.Polarity != nil && string(sh.Polarity) != *p.Polarity {
		sh.Polarity = core.Polarity(*p.Polarity)
		changed = append(changed, "polarity")
	}
	setStr("elapsedTime", &sh.ElapsedTime, p.ElapsedTime)
	setStr("causalLink", &sh.CausalLink, p.CausalLink)

	if applyCastChanges(&sh.CastIDs, p) {
		changed = append(changed, "castIds")
	}
	return changed
}

func applyCastChanges(dst *[]string, p SceneSheetPatch) bool {
	orig := slices.Clone(*dst)
	cur := slices.Clone(*dst)
	if p.ReplaceCast || len(p.CastIDs) > 0 {
		cur = dedupeStrings(p.CastIDs)
	}
	for _, id := range p.AddCast {
		id = strings.TrimSpace(id)
		if id != "" && !slices.Contains(cur, id) {
			cur = append(cur, id)
		}
	}
	if len(p.RemoveCast) > 0 {
		rem := make(map[string]bool, len(p.RemoveCast))
		for _, id := range p.RemoveCast {
			rem[strings.TrimSpace(id)] = true
		}
		kept := make([]string, 0, len(cur))
		for _, id := range cur {
			if !rem[id] {
				kept = append(kept, id)
			}
		}
		cur = kept
	}
	if slices.Equal(orig, cur) {
		return false
	}
	*dst = cur
	return true
}

func dedupeStrings(in []string) []string {
	var out []string
	for _, item := range in {
		trimmed := strings.TrimSpace(item)
		if trimmed != "" && !slices.Contains(out, trimmed) {
			out = append(out, trimmed)
		}
	}
	return out
}

// FormatPatchSheetsText formats a PatchSheetsReport for terminal output.
func FormatPatchSheetsText(rep PatchSheetsReport) string {
	var sb strings.Builder
	mode := modeApplied
	if rep.DryRun {
		mode = modeDryRun
	}
	fmt.Fprintf(&sb, "# Patch Scene Sheets (%s): %d sheet(s) across %d chapter file(s)\n",
		mode, rep.SheetsChanged, rep.FilesChanged)
	for _, r := range rep.Results {
		verb := "updated"
		if r.Created {
			verb = "created"
		}
		fmt.Fprintf(&sb, "- [%s] ch%d %s: %s\n", verb, r.ChapterNum, r.SceneID, strings.Join(r.ChangedFields, ", "))
	}
	return sb.String()
}
