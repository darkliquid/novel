package studio

import (
	"github.com/darkliquid/novel/pkg/core"
	"github.com/darkliquid/novel/pkg/lofi"
	"github.com/darkliquid/novel/pkg/storage"
	"github.com/darkliquid/novel/pkg/studiocore"
)

type (
	ViewMode           = studiocore.ViewMode
	DisplayLayer       = studiocore.DisplayLayer
	FocusState         = studiocore.FocusState
	SceneViewData      = studiocore.SceneViewData
	SearchItem         = studiocore.SearchItem
	DataSnapshot       = studiocore.DataSnapshot
	LinkedEntity       = studiocore.LinkedEntity
	ArchetypeFieldSpec = studiocore.ArchetypeFieldSpec
	DiffKind           = studiocore.DiffKind
	DiffToken          = studiocore.DiffToken
	DiffResult         = studiocore.DiffResult
	RefFilter          = lofi.Mode
)

// Re-exported view mode, display layer, and diff constants from pkg/studiocore.
const (
	ViewManuscript = studiocore.ViewManuscript
	ViewBible      = studiocore.ViewBible
	ViewOutline    = studiocore.ViewOutline
	ViewStats      = studiocore.ViewStats
	ViewSearch     = studiocore.ViewSearch
	ViewReference  = studiocore.ViewReference
	ViewMatter     = studiocore.ViewMatter

	LayerEntities    = studiocore.LayerEntities
	LayerAttribution = studiocore.LayerAttribution
	LayerComments    = studiocore.LayerComments
	LayerTags        = studiocore.LayerTags
	LayerLint        = studiocore.LayerLint

	DiffKept    = studiocore.DiffKept
	DiffRemoved = studiocore.DiffRemoved

	RefFilterFull   = lofi.ModeFull
	RefFilterBlur   = lofi.ModeBlur
	RefFilterMasked = lofi.ModeMasked
	RefFilterBeats  = lofi.ModeBeats

	kindSyncConflict = studiocore.KindSyncConflict
)

// ParseViewMode normalizes and validates a studio view name.
func ParseViewMode(s string) (ViewMode, error) { return studiocore.ParseViewMode(s) }

// DefaultLayers returns the non-intrusive default overlay set.
func DefaultLayers() []DisplayLayer { return studiocore.DefaultLayers() }

// ParseLayers parses a comma-separated list of display layer names.
func ParseLayers(spec string) ([]DisplayLayer, error) { return studiocore.ParseLayers(spec) }

// HasLayer reports whether target is active in layers.
func HasLayer(layers []DisplayLayer, target DisplayLayer) bool {
	return studiocore.HasLayer(layers, target)
}

// EnsureLayer returns layers with target included.
func EnsureLayer(layers []DisplayLayer, target DisplayLayer) []DisplayLayer {
	return studiocore.EnsureLayer(layers, target)
}

// ToggleLayer adds or removes target from layers.
func ToggleLayer(layers []DisplayLayer, target DisplayLayer) []DisplayLayer {
	return studiocore.ToggleLayer(layers, target)
}

// StateFilePath returns the path to .novel/studio-state.json.
func StateFilePath(projectRoot string) string { return studiocore.StateFilePath(projectRoot) }

// LoadState reads .novel/studio-state.json if present.
func LoadState(projectRoot string) (FocusState, bool, error) {
	return studiocore.LoadState(projectRoot)
}

// SaveState writes .novel/studio-state.json atomically.
func SaveState(projectRoot string, st FocusState) error {
	return studiocore.SaveState(projectRoot, st)
}

// UpdateState loads, mutates, and atomically writes .novel/studio-state.json.
func UpdateState(projectRoot string, fn func(*FocusState)) (FocusState, error) {
	return studiocore.UpdateState(projectRoot, fn)
}

// BuildDataSnapshot loads manuscript scenes, Bible graph, comments, attribution, and outline.
func BuildDataSnapshot(proj *storage.Project, includeLint bool) (*DataSnapshot, error) {
	return studiocore.BuildDataSnapshot(proj, includeLint)
}

// ComputeDiskStamp computes a fast change stamp for a project directory.
func ComputeDiskStamp(projectRoot string) string { return studiocore.ComputeDiskStamp(projectRoot) }

// ComputeDiskStampForProject computes a fast change stamp for a loaded project.
func ComputeDiskStampForProject(proj *storage.Project) string {
	return studiocore.ComputeDiskStampForProject(proj)
}

// ArchetypeFormFields returns the structured Story Bible form fields for nt.
func ArchetypeFormFields(nt core.NoteType) []ArchetypeFieldSpec {
	return studiocore.ArchetypeFormFields(nt)
}

// ParagraphReviewTags returns active review tags on a paragraph.
func ParagraphReviewTags(sv SceneViewData, paraIdx int) []core.ReviewTag {
	return studiocore.ParagraphReviewTags(sv, paraIdx)
}

// IsProjectRelevantPath reports whether relPath is a studio-relevant project file.
func IsProjectRelevantPath(relPath string) bool { return studiocore.IsProjectRelevantPath(relPath) }

// DiffWords computes a word-level diff between baseline and live prose.
func DiffWords(baselinePlain, livePlain string) DiffResult {
	return studiocore.DiffWords(baselinePlain, livePlain)
}

// AlignParagraph maps a live paragraph index to its closest baseline paragraph index.
func AlignParagraph(baselineParas []string, livePara string, liveIdx, liveTotal int) int {
	return studiocore.AlignParagraph(baselineParas, livePara, liveIdx, liveTotal)
}

// ParseRefFilter parses a lo-fi reference filter mode name.
func ParseRefFilter(s string) (RefFilter, error) { return lofi.ParseMode(s) }

// CycleRefFilter advances to the next lo-fi reference filter mode.
func CycleRefFilter(cur RefFilter) RefFilter { return lofi.CycleMode(cur) }

func truncateRunes(s string, maxLen int) string { return studiocore.TruncateRunes(s, maxLen) }
