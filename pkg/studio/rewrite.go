package studio

import (
	"cmp"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode"

	"charm.land/bubbles/v2/viewport"
	lipgloss "charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/darkliquid/novel/pkg/comments"
	"github.com/darkliquid/novel/pkg/core"
	"github.com/darkliquid/novel/pkg/linker"
	"github.com/darkliquid/novel/pkg/lofi"
	"github.com/darkliquid/novel/pkg/snapshot"
	"github.com/darkliquid/novel/pkg/storage"
)

const (
	minSplitWidth      = 100
	splitGutterWidth   = 2
	bridgeContextParas = 3

	refPaneHeaderLines     = 2
	refPaneMinHeight       = 3
	refTabCount            = 3
	refDatePrefixLen       = 8
	refDarlingDateMaxRunes = 16
	refQuoteIndentWidth    = 2
	refQuoteMaxRunes       = 120
	refAssetPromptMaxRunes = 64
	refSheetLabelWidth     = 10
	refMinPrefixReserve    = 4
	baselineAutoText       = "auto"
	baselinePreEditText    = "pre-edit"
	baselineUnchangedLbl   = "pre-edit (unchanged)"
)

// PaneSide selects which side of the split layout holds the reference pane.
type PaneSide int

const (
	PaneRight PaneSide = iota
	PaneLeft
)

// RefTab selects the active sub-tab rendered inside the reference pane.
type RefTab int

const (
	RefTabProse RefTab = iota
	RefTabFeedback
	RefTabContext
)

// Label returns the clickable tab label shown in the reference pane header.
func (t RefTab) Label() string {
	switch t {
	case RefTabProse:
		return "1·Prose"
	case RefTabFeedback:
		return "2·Feedback"
	case RefTabContext:
		return "3·Context"
	default:
		return "1·Prose"
	}
}

// BaselineMode determines how the reference pane picks a baseline scene for comparison.
type BaselineMode int

const (
	BaselineAuto BaselineMode = iota
	BaselinePreEdit
	BaselineSnapshot
)

// BaselineRef specifies a user- or CLI-selected baseline target.
type BaselineRef struct {
	Mode         BaselineMode
	SnapshotName string
}

// BridgeContext carries surrounding live manuscript context when a scene has no baseline counterpart.
type BridgeContext struct {
	PrevLabel    string
	PrevParas    []string
	CurrentLabel string
	NextLabel    string
	NextParas    []string
}

// ResolvedBaseline holds the resolved baseline scene (or bridge context) for the active manuscript scene.
type ResolvedBaseline struct {
	Mode         BaselineMode
	Label        string
	SnapshotName string
	Scene        core.Scene
	HasScene     bool
	Unchanged    bool
	IsBridge     bool
	Bridge       BridgeContext
	Warning      string
}

// RefPaneRenderOpts configures a single render pass of the shared reference pane.
type RefPaneRenderOpts struct {
	Tab              RefTab
	Resolved         ResolvedBaseline
	LivePlain        string
	DiffEnabled      bool
	AutoSync         bool
	ScrollOffset     int
	FeedbackIdx      int
	ParaIdx          int
	ColumnWidth      int
	Layers           []DisplayLayer
	MentionsByPara   map[int][]linker.Mention
	Focused          bool
	SceneIdx         int
	ActiveDarlings   []core.Darling
	OtherDarlings    []core.Darling
	ZenMode          bool
	Filter           lofi.Mode
	Filtered         []lofi.Result
	HasSelectedRange bool
	SelectedRange    [2]int
	CanvasSel        canvasDragState
}

// SplitRewriteWidths computes left and right pane widths for dual-pane rewrite mode.
// Returns (0, 0, false) when totalWidth is narrower than minSplitWidth.
func SplitRewriteWidths(totalWidth int) (int, int, bool) {
	if totalWidth < minSplitWidth {
		return 0, 0, false
	}
	avail := totalWidth - splitGutterWidth
	leftW := avail / bibleColSplitDivisor
	rightW := avail - leftW
	return leftW, rightW, true
}

// ParseBaselineRef parses a CLI or state baseline selector ("auto", "latest", "pre-edit", or snapshot query).
func ParseBaselineRef(raw string) BaselineRef {
	trimmed := strings.TrimSpace(raw)
	switch strings.ToLower(trimmed) {
	case "", baselineAutoText, "latest":
		return BaselineRef{Mode: BaselineAuto}
	case baselinePreEditText, "preedit", "pre":
		return BaselineRef{Mode: BaselinePreEdit}
	default:
		return BaselineRef{Mode: BaselineSnapshot, SnapshotName: trimmed}
	}
}

// FormatBaselineRef serializes a BaselineRef back into its canonical string representation.
func FormatBaselineRef(ref BaselineRef) string {
	switch ref.Mode {
	case BaselineAuto:
		return baselineAutoText
	case BaselinePreEdit:
		return baselinePreEditText
	case BaselineSnapshot:
		if name := strings.TrimSpace(ref.SnapshotName); name != "" {
			return name
		}
		return baselineAutoText
	default:
		return baselineAutoText
	}
}

// CycleBaselineRef steps forward or backward across [snapshots (newest first)..., pre-edit] with wrap-around.
func CycleBaselineRef(proj *storage.Project, current BaselineRef, dir int) BaselineRef {
	snaps := listProjectSnapshots(proj, nil)
	if len(snaps) == 0 {
		return BaselineRef{Mode: BaselinePreEdit}
	}

	ring := make([]BaselineRef, 0, len(snaps)+1)
	for _, s := range snaps {
		ring = append(ring, BaselineRef{Mode: BaselineSnapshot, SnapshotName: s.Name})
	}
	ring = append(ring, BaselineRef{Mode: BaselinePreEdit})

	curIdx := 0
	switch current.Mode {
	case BaselineAuto:
		curIdx = 0
	case BaselinePreEdit:
		curIdx = len(snaps)
	case BaselineSnapshot:
		if _, idx, ok := matchSnapshotInfo(snaps, current.SnapshotName); ok {
			curIdx = idx
		}
	default:
		curIdx = 0
	}

	n := len(ring)
	nextIdx := ((curIdx+dir)%n + n) % n
	return ring[nextIdx]
}

// ResolveBaselineScene resolves the baseline scene (or new-scene bridge context) for snap.Scenes[sceneIdx].
func ResolveBaselineScene(
	proj *storage.Project,
	snap *DataSnapshot,
	ref BaselineRef,
	sceneIdx int,
	preEditCache map[string][]core.Scene,
	snapCache map[string][]core.Scene,
) ResolvedBaseline {
	if snap == nil || len(snap.Scenes) == 0 {
		return ResolvedBaseline{
			Mode:  ref.Mode,
			Label: FormatBaselineRef(ref),
		}
	}
	if proj == nil {
		proj = snap.Project
	}

	clampedIdx := clampIndex(sceneIdx, len(snap.Scenes))
	sv := snap.Scenes[clampedIdx]
	snaps := listProjectSnapshots(proj, snap)

	switch ref.Mode {
	case BaselineAuto:
		return resolveAutoBaseline(proj, snap, sv, clampedIdx, snaps, preEditCache, snapCache)
	case BaselinePreEdit:
		return resolvePreEditBaseline(proj, snap, sv, clampedIdx, preEditCache)
	case BaselineSnapshot:
		info, _, ok := matchSnapshotInfo(snaps, ref.SnapshotName)
		if !ok {
			fallback := resolveAutoBaseline(proj, snap, sv, clampedIdx, snaps, preEditCache, snapCache)
			fallback.Warning = fmt.Sprintf(
				"snapshot %q not found — fell back to %s",
				ref.SnapshotName,
				fallback.Label,
			)
			return fallback
		}
		return resolveSnapshotBaseline(snap, sv, clampedIdx, info, snapCache)
	default:
		return resolveAutoBaseline(proj, snap, sv, clampedIdx, snaps, preEditCache, snapCache)
	}
}

// BuildBridgeContext extracts surrounding live manuscript paragraphs for a newly-added scene.
func BuildBridgeContext(snap *DataSnapshot, sceneIdx int) BridgeContext {
	if snap == nil || len(snap.Scenes) == 0 {
		return BridgeContext{}
	}
	idx := clampIndex(sceneIdx, len(snap.Scenes))
	cur := snap.Scenes[idx]
	ctx := BridgeContext{
		CurrentLabel: formatSceneShortLabel(cur),
	}
	if idx > 0 {
		prev := snap.Scenes[idx-1]
		ctx.PrevLabel = formatSceneShortLabel(prev)
		ctx.PrevParas = tailParagraphTexts(prev.Scene.Paragraphs, bridgeContextParas)
	}
	if idx+1 < len(snap.Scenes) {
		next := snap.Scenes[idx+1]
		ctx.NextLabel = formatSceneShortLabel(next)
		ctx.NextParas = headParagraphTexts(next.Scene.Paragraphs, bridgeContextParas)
	}
	return ctx
}

// LoadChapterDarlings loads darlings.json and partitions entries into active-chapter and other-chapter
// slices ordered newest-first.
func LoadChapterDarlings(proj *storage.Project, chapterID string) ([]core.Darling, []core.Darling) {
	if proj == nil || strings.TrimSpace(proj.Root) == "" {
		return nil, nil
	}
	data, err := os.ReadFile(filepath.Join(proj.Root, "darlings.json"))
	if err != nil || len(strings.TrimSpace(string(data))) == 0 {
		return nil, nil
	}
	var all []core.Darling
	if err := json.Unmarshal(data, &all); err != nil {
		return nil, nil
	}
	var active, others []core.Darling
	for _, d := range slices.Backward(all) {
		if d.ChapterID == chapterID {
			active = append(active, d)
		} else {
			others = append(others, d)
		}
	}
	return active, others
}

// OpenSceneFeedback returns open comments and review tags for a scene, ordered with chapter/book-level
// items first and paragraph-anchored items sorted by ParagraphIdx thereafter.
func OpenSceneFeedback(sv SceneViewData) []core.Comment {
	var open []core.Comment
	for _, c := range sv.Comments {
		if c.Status == core.CommentOpen {
			open = append(open, c)
		}
	}
	slices.SortStableFunc(open, func(a, b core.Comment) int {
		aTop := isChapterLevelComment(a)
		bTop := isChapterLevelComment(b)
		if aTop != bTop {
			if aTop {
				return -1
			}
			return 1
		}
		if !aTop {
			if c := cmp.Compare(a.ParagraphIdx, b.ParagraphIdx); c != 0 {
				return c
			}
			return cmp.Compare(a.SentenceIdx, b.SentenceIdx)
		}
		return 0
	})
	return open
}

func refTabHitSpans(pal studioPalette, focused bool, activeTab RefTab) []xHitSpan {
	_, spans := buildRefHeaderParts(pal, focused, activeTab)
	return spans
}

func renderReferencePane(
	pal studioPalette,
	snap *DataSnapshot,
	opts RefPaneRenderOpts,
	width, height int,
) (string, int, int, []paraLineSpan) {
	if width <= 0 {
		width = defaultWidth
	}
	if height < refPaneMinHeight {
		height = refPaneMinHeight
	}
	bodyH := max(1, height-refPaneHeaderLines)

	var diffRes DiffResult
	if opts.Resolved.HasScene {
		diffRes = DiffWords(sceneBaselinePlain(opts.Resolved.Scene), opts.LivePlain)
	}

	hdrContent, _ := buildRefHeaderParts(pal, opts.Focused, opts.Tab)
	headerRow := paintSurfaceRow(hdrContent, pal.colors.BgBar, width)
	subRow := renderRefSubheader(pal, opts, diffRes, width)

	var (
		renderedBody string
		totalLines   int
		availLines   int
		spans        []paraLineSpan
	)
	switch opts.Tab {
	case RefTabProse:
		renderedBody, totalLines, availLines, spans = renderRefProseBody(pal, opts, diffRes, width, bodyH)
	case RefTabFeedback, RefTabContext:
		renderedBody, totalLines, availLines = renderRefPanelBody(pal, snap, opts, width, bodyH)
	default:
		renderedBody, totalLines, availLines, spans = renderRefProseBody(pal, opts, diffRes, width, bodyH)
	}

	return headerRow + "\n" + subRow + "\n" + renderedBody, totalLines, availLines, spans
}

func measureReferencePane(
	pal studioPalette,
	snap *DataSnapshot,
	opts RefPaneRenderOpts,
	width, height int,
) (int, int, []paraLineSpan) {
	if width <= 0 {
		width = defaultWidth
	}
	if height < refPaneMinHeight {
		height = refPaneMinHeight
	}
	bodyH := max(1, height-refPaneHeaderLines)

	switch opts.Tab {
	case RefTabFeedback:
		contentW := max(1, width-scrollbarGutter)
		sv, hasScene := activeSceneFromSnapshot(snap, opts.SceneIdx)
		bodyLines, _, _ := renderRefFeedbackLines(pal, sv, hasScene, opts.FeedbackIdx, contentW)
		return len(bodyLines), bodyH, nil
	case RefTabContext:
		contentW := max(1, width-scrollbarGutter)
		sv, hasScene := activeSceneFromSnapshot(snap, opts.SceneIdx)
		var sceneAssets []core.AssetMeta
		if hasScene {
			sceneAssets = snap.AssetsForTarget(sv.Scene.ID)
		}
		bodyLines := renderRefContextLines(
			pal, sv, hasScene, opts.ActiveDarlings, opts.OtherDarlings, sceneAssets, contentW,
		)
		return len(bodyLines), bodyH, nil
	case RefTabProse:
	default:
	}

	var diffRes DiffResult
	if opts.Resolved.HasScene && opts.DiffEnabled && !opts.Filter.Active() {
		diffRes = DiffWords(sceneBaselinePlain(opts.Resolved.Scene), opts.LivePlain)
	}
	colW := min(width, resolveColumnWidth(width, opts.ColumnWidth))
	proseWidth := max(1, colW-proseGutterWidth-scrollbarGutter)
	bodyLines, spans, _, _ := buildRefProseContent(pal, opts, diffRes, proseWidth)
	hasParas := opts.Resolved.HasScene && len(opts.Resolved.Scene.Paragraphs) > 0
	availLines := bodyH
	if !opts.ZenMode && len(bodyLines) > bodyH && bodyH > 1 && hasParas {
		availLines = bodyH - 1
	}
	return len(bodyLines), availLines, spans
}

func renderRefProseBody(
	pal studioPalette,
	opts RefPaneRenderOpts,
	diffRes DiffResult,
	width, bodyH int,
) (string, int, int, []paraLineSpan) {
	colW := min(width, resolveColumnWidth(width, opts.ColumnWidth))
	proseWidth := max(1, colW-proseGutterWidth-scrollbarGutter)
	bodyLines, spans, activePara, scrollItems := buildRefProseContent(pal, opts, diffRes, proseWidth)

	hasParas := opts.Resolved.HasScene && len(opts.Resolved.Scene.Paragraphs) > 0
	if hasParas {
		bodyLines = highlightCanvasSelectionLines(
			pal, bodyLines, 0, proseGutterWidth, proseWidth, opts.CanvasSel, canvasSurfaceReference,
		)
	}
	availLines := bodyH
	showScrollFooter := false
	if !opts.ZenMode && len(bodyLines) > bodyH && bodyH > 1 && hasParas {
		availLines = bodyH - 1
		showScrollFooter = true
	}

	vpWidth := max(1, colW-scrollbarGutter)
	vp := viewport.New(
		viewport.WithWidth(vpWidth),
		viewport.WithHeight(availLines),
	)
	vp.SoftWrap = false
	vp.FillHeight = true
	vp.SetContentLines(bodyLines)
	vp.SetYOffset(clampRange(opts.ScrollOffset, 0, max(0, len(bodyLines)-availLines)))

	vpView := vp.View()
	if !opts.ZenMode {
		vpView = attachViewportScrollbar(
			pal, vpView, colW, len(bodyLines), vp.YOffset(), availLines, activePara, scrollItems,
		)
	}
	proseBody := centerColumnBlock(vpView, colW, width)
	if showScrollFooter {
		pct := math.Round(vp.ScrollPercent() * pctFactor)
		scrollLine := pal.muted.Render(fmt.Sprintf(
			"── ¶ %d/%d  •  lines %d-%d of %d (%.0f%%) ──",
			activePara+1, len(opts.Resolved.Scene.Paragraphs),
			vp.YOffset()+1, min(len(bodyLines), vp.YOffset()+availLines),
			len(bodyLines), pct,
		))
		proseBody += "\n" + centerColumnBlock(scrollLine, colW, width)
	}
	return normalizeBlockGeometry(proseBody, width, bodyH), len(bodyLines), availLines, spans
}

func buildRefProseContent(
	pal studioPalette,
	opts RefPaneRenderOpts,
	diffRes DiffResult,
	proseWidth int,
) ([]string, []paraLineSpan, int, int) {
	if opts.Resolved.IsBridge {
		return renderBridgeLines(pal, opts.Resolved.Bridge, proseWidth), nil, 0, 1
	}
	if !opts.Resolved.HasScene {
		return []string{pal.muted.Render("No baseline scene available.")}, nil, 0, 1
	}
	paras := opts.Resolved.Scene.Paragraphs
	if len(paras) == 0 {
		return []string{pal.muted.Render("(empty baseline scene)")}, nil, 0, 1
	}

	activePara := clampIndex(opts.ParaIdx, len(paras))
	buildOpts := proseBuildOpts{
		Paragraphs:       paras,
		ActiveIdx:        activePara,
		ProseWidth:       proseWidth,
		HasSelectedRange: opts.HasSelectedRange,
		SelectedRange:    opts.SelectedRange,
	}
	switch {
	case opts.Filter.Active():
		applyRefFilterBuildOpts(opts, paras, &buildOpts)
	case opts.DiffEnabled:
		buildOpts.DiffTokensByPara = partitionDiffTokensByParagraph(opts.Resolved.Scene, diffRes, opts.LivePlain)
		buildOpts.RemovedStyle = lipgloss.NewStyle().
			Foreground(lipgloss.Color(pal.colors.Danger)).
			Strikethrough(true)
	case HasLayer(opts.Layers, LayerEntities):
		buildOpts.MentionsByPara = opts.MentionsByPara
	}
	lines, spans := buildProseParagraphLines(pal, buildOpts)
	return lines, spans, activePara, len(paras)
}

func applyRefFilterBuildOpts(opts RefPaneRenderOpts, paras []core.Paragraph, buildOpts *proseBuildOpts) {
	filtered := opts.Filtered
	if len(filtered) != len(paras) {
		filtered = lofi.TransformScene(paras, opts.MentionsByPara, nil, opts.Filter)
	}
	filteredParas := make([]core.Paragraph, len(paras))
	maskSpansByPara := make(map[int][]lofi.ByteSpan, len(paras))
	var filteredMentionsByPara map[int][]linker.Mention
	showEntities := HasLayer(opts.Layers, LayerEntities)
	if showEntities {
		filteredMentionsByPara = make(map[int][]linker.Mention, len(paras))
	}
	for i, p := range paras {
		res := filtered[i]
		filteredParas[i] = core.Paragraph{
			Index:     p.Index,
			PlainText: res.Text,
		}
		if len(res.MaskSpans) > 0 {
			maskSpansByPara[i] = res.MaskSpans
		}
		if showEntities && len(res.Mentions) > 0 {
			filteredMentionsByPara[i] = res.Mentions
		}
	}
	buildOpts.Paragraphs = filteredParas
	buildOpts.MaskSpansByPara = maskSpansByPara
	buildOpts.MentionsByPara = filteredMentionsByPara
}

func renderRefPanelBody(
	pal studioPalette,
	snap *DataSnapshot,
	opts RefPaneRenderOpts,
	width, bodyH int,
) (string, int, int) {
	contentW := max(1, width-scrollbarGutter)
	sv, hasScene := activeSceneFromSnapshot(snap, opts.SceneIdx)
	var (
		bodyLines    []string
		scrollCursor int
		scrollItems  = 1
	)
	switch opts.Tab {
	case RefTabFeedback:
		bodyLines, scrollCursor, scrollItems = renderRefFeedbackLines(
			pal, sv, hasScene, opts.FeedbackIdx, contentW,
		)
	case RefTabContext:
		var sceneAssets []core.AssetMeta
		if hasScene {
			sceneAssets = snap.AssetsForTarget(sv.Scene.ID)
		}
		bodyLines = renderRefContextLines(
			pal, sv, hasScene, opts.ActiveDarlings, opts.OtherDarlings, sceneAssets, contentW,
		)
	case RefTabProse:
	default:
	}

	vp := viewport.New(
		viewport.WithWidth(contentW),
		viewport.WithHeight(bodyH),
	)
	vp.SoftWrap = false
	vp.FillHeight = true
	vp.SetContentLines(bodyLines)
	vp.SetYOffset(clampRange(opts.ScrollOffset, 0, max(0, len(bodyLines)-bodyH)))

	bodyWithBar := attachViewportScrollbar(
		pal, vp.View(), width, len(bodyLines), vp.YOffset(), bodyH, scrollCursor, scrollItems,
	)
	return paintBlockSurface(bodyWithBar, pal.colors.BgPanel, width), len(bodyLines), bodyH
}

func resolveAutoBaseline(
	proj *storage.Project,
	snap *DataSnapshot,
	sv SceneViewData,
	sceneIdx int,
	snaps []snapshot.Info,
	preEditCache map[string][]core.Scene,
	snapCache map[string][]core.Scene,
) ResolvedBaseline {
	if len(snaps) > 0 {
		return resolveSnapshotBaseline(snap, sv, sceneIdx, snaps[0], snapCache)
	}
	return resolvePreEditBaseline(proj, snap, sv, sceneIdx, preEditCache)
}

func resolvePreEditBaseline(
	proj *storage.Project,
	snap *DataSnapshot,
	sv SceneViewData,
	sceneIdx int,
	preEditCache map[string][]core.Scene,
) ResolvedBaseline {
	if preEditCache != nil {
		if scenes, ok := preEditCache[sv.ChapterID]; ok {
			return resolvedFromChapterScenes(
				BaselinePreEdit, baselinePreEditText, "", snap, sv, sceneIdx, scenes,
			)
		}
	}
	if proj != nil {
		if raw, err := snapshot.LatestChapterVersion(proj, sv.ChapterID); err == nil &&
			strings.TrimSpace(raw) != "" {
			if scenes, parseErr := storage.ParseChapterContent(
				sv.ChapterID, sv.ChapterNum, raw, proj.ProseFormat(),
			); parseErr == nil {
				return resolvedFromChapterScenes(
					BaselinePreEdit, baselinePreEditText, "", snap, sv, sceneIdx, scenes,
				)
			}
		}
	}
	return ResolvedBaseline{
		Mode:      BaselinePreEdit,
		Label:     baselineUnchangedLbl,
		Scene:     sv.Scene,
		HasScene:  true,
		Unchanged: true,
	}
}

func resolveSnapshotBaseline(
	snap *DataSnapshot,
	sv SceneViewData,
	sceneIdx int,
	info snapshot.Info,
	snapCache map[string][]core.Scene,
) ResolvedBaseline {
	cacheKey := info.Name + ":" + sv.ChapterID
	var scenes []core.Scene
	if snapCache != nil {
		if cached, ok := snapCache[cacheKey]; ok {
			scenes = cached
		} else {
			scenes = loadSnapshotChapterScenes(info.Path, sv.ChapterID, sv.ChapterNum)
			snapCache[cacheKey] = scenes
		}
	} else {
		scenes = loadSnapshotChapterScenes(info.Path, sv.ChapterID, sv.ChapterNum)
	}
	return resolvedFromChapterScenes(
		BaselineSnapshot, formatSnapshotLabel(info), info.Name, snap, sv, sceneIdx, scenes,
	)
}

func resolvedFromChapterScenes(
	mode BaselineMode,
	label, snapshotName string,
	snap *DataSnapshot,
	sv SceneViewData,
	sceneIdx int,
	scenes []core.Scene,
) ResolvedBaseline {
	if matched, ok := findSceneInChap(scenes, sv.Scene.SceneInChap); ok {
		return ResolvedBaseline{
			Mode:         mode,
			Label:        label,
			SnapshotName: snapshotName,
			Scene:        matched,
			HasScene:     true,
			Unchanged:    matched.PlainText == sv.Scene.PlainText,
		}
	}
	return ResolvedBaseline{
		Mode:         mode,
		Label:        label,
		SnapshotName: snapshotName,
		HasScene:     false,
		IsBridge:     true,
		Bridge:       BuildBridgeContext(snap, sceneIdx),
	}
}

func loadSnapshotChapterScenes(snapPath, chapterID string, chapterNum int) []core.Scene {
	candidates := []struct {
		ext    string
		format core.ProseFormat
	}{
		{ext: ".html", format: core.ProseFormatNEOHTML},
		{ext: ".md", format: core.ProseFormatMarkdown},
	}
	for _, cand := range candidates {
		data, err := os.ReadFile(filepath.Join(snapPath, chapterID+cand.ext))
		if err != nil {
			continue
		}
		scenes, parseErr := storage.ParseChapterContent(chapterID, chapterNum, string(data), cand.format)
		if parseErr != nil {
			return nil
		}
		return scenes
	}
	return nil
}

func findSceneInChap(scenes []core.Scene, sceneInChap int) (core.Scene, bool) {
	for _, sc := range scenes {
		if sc.SceneInChap == sceneInChap {
			return sc, true
		}
	}
	return core.Scene{}, false
}

func listProjectSnapshots(proj *storage.Project, snap *DataSnapshot) []snapshot.Info {
	if snap != nil && snap.SnapshotsLoaded {
		return snap.Snapshots
	}
	if proj == nil {
		return nil
	}
	list, err := snapshot.ListSnapshots(proj)
	if err != nil {
		return nil
	}
	return list
}

func matchSnapshotInfo(snaps []snapshot.Info, query string) (snapshot.Info, int, bool) {
	q := strings.TrimSpace(query)
	if q == "" || len(snaps) == 0 {
		return snapshot.Info{}, -1, false
	}
	for i, info := range snaps {
		if info.Name == q {
			return info, i, true
		}
	}
	for i, info := range snaps {
		if strings.EqualFold(info.Name, q) {
			return info, i, true
		}
	}
	qLower := strings.ToLower(q)
	if info, idx, ok := uniqueSnapshotMatch(snaps, func(s snapshot.Info) bool {
		return strings.HasPrefix(strings.ToLower(s.Name), qLower)
	}); ok {
		return info, idx, true
	}
	if info, idx, ok := uniqueSnapshotMatch(snaps, func(s snapshot.Info) bool {
		return strings.EqualFold(s.Kind, q)
	}); ok {
		return info, idx, true
	}
	return uniqueSnapshotMatch(snaps, func(s snapshot.Info) bool {
		return strings.Contains(strings.ToLower(s.Name), qLower)
	})
}

func uniqueSnapshotMatch(snaps []snapshot.Info, pred func(snapshot.Info) bool) (snapshot.Info, int, bool) {
	matchIdx := -1
	for i, info := range snaps {
		if !pred(info) {
			continue
		}
		if matchIdx >= 0 {
			return snapshot.Info{}, -1, false
		}
		matchIdx = i
	}
	if matchIdx < 0 {
		return snapshot.Info{}, -1, false
	}
	return snaps[matchIdx], matchIdx, true
}

func formatSnapshotLabel(info snapshot.Info) string {
	short := info.Name
	if idx := strings.IndexByte(info.Name, 'T'); idx == refDatePrefixLen && isAllDigits(info.Name[:idx]) {
		short = info.Name[:idx]
	} else if idx := strings.IndexByte(info.Name, '-'); idx > 0 {
		short = info.Name[:idx]
	}
	if kind := strings.TrimSpace(info.Kind); kind != "" {
		return fmt.Sprintf("snap: %s (%s)", short, kind)
	}
	return "snap: " + short
}

func isAllDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func formatSceneShortLabel(sv SceneViewData) string {
	return fmt.Sprintf("Ch %d.%d", sv.ChapterNum, sv.Scene.SceneInChap)
}

func tailParagraphTexts(paras []core.Paragraph, limit int) []string {
	if len(paras) == 0 || limit <= 0 {
		return nil
	}
	start := max(0, len(paras)-limit)
	out := make([]string, 0, len(paras)-start)
	for _, p := range paras[start:] {
		out = append(out, p.PlainText)
	}
	return out
}

func headParagraphTexts(paras []core.Paragraph, limit int) []string {
	if len(paras) == 0 || limit <= 0 {
		return nil
	}
	end := min(len(paras), limit)
	out := make([]string, 0, end)
	for _, p := range paras[:end] {
		out = append(out, p.PlainText)
	}
	return out
}

func isChapterLevelComment(c core.Comment) bool {
	return c.Scope == core.ScopeChapter || c.Scope == core.ScopeBook
}

func isAIComment(c core.Comment) bool {
	if strings.EqualFold(c.Kind, "ai_review") {
		return true
	}
	author := strings.ToLower(strings.TrimSpace(c.Author))
	return author == "ai" ||
		strings.HasPrefix(author, "ai:") ||
		strings.HasPrefix(author, "ai-") ||
		strings.HasPrefix(author, "agent") ||
		strings.Contains(author, "claude") ||
		strings.Contains(author, "gemini") ||
		strings.Contains(author, "gpt")
}

func activeSceneFromSnapshot(snap *DataSnapshot, sceneIdx int) (SceneViewData, bool) {
	if snap == nil || len(snap.Scenes) == 0 {
		return SceneViewData{}, false
	}
	return snap.Scenes[clampIndex(sceneIdx, len(snap.Scenes))], true
}

func sceneBaselinePlain(sc core.Scene) string {
	if sc.PlainText != "" {
		return sc.PlainText
	}
	if len(sc.Paragraphs) == 0 {
		return ""
	}
	parts := make([]string, len(sc.Paragraphs))
	for i, p := range sc.Paragraphs {
		parts[i] = p.PlainText
	}
	return strings.Join(parts, "\n\n")
}

func buildRefHeaderParts(pal studioPalette, focused bool, activeTab RefTab) (string, []xHitSpan) {
	pill := pal.layerOff.Render("○ REF")
	if focused {
		pill = pal.brand.Render("◉ REF")
	}

	tabs := [refTabCount]RefTab{RefTabProse, RefTabFeedback, RefTabContext}
	sep := pal.muted.Render("·")
	sepW := lipgloss.Width(sep)

	var sb strings.Builder
	sb.WriteString(pill)
	sb.WriteByte(' ')
	x := lipgloss.Width(pill) + 1

	spans := make([]xHitSpan, refTabCount)
	for i, tab := range tabs {
		if i > 0 {
			sb.WriteString(sep)
			x += sepW
		}
		style := pal.tabIdle
		if tab == activeTab {
			if focused {
				style = pal.tabActive
			} else {
				style = pal.layerOn
			}
		}
		rendered := style.Render(tab.Label())
		w := lipgloss.Width(rendered)
		spans[i] = xHitSpan{start: x, end: x + w}
		sb.WriteString(rendered)
		x += w
	}
	return sb.String(), spans
}

func renderRefSubheader(pal studioPalette, opts RefPaneRenderOpts, diffRes DiffResult, width int) string {
	leftParts := []string{
		pal.widthBadge.Render(nonEmpty(opts.Resolved.Label, baselinePreEditText)),
	}
	if opts.Resolved.HasScene {
		leftParts = append(leftParts, pal.muted.Render(fmt.Sprintf(
			"%dw → %dw (%+dw) · %d%%",
			diffRes.BaselineWords, diffRes.LiveWords, diffRes.WordDelta, diffRes.ChangedPct,
		)))
	}
	if warn := strings.TrimSpace(opts.Resolved.Warning); warn != "" {
		leftParts = append(leftParts, pal.lintWarn.Render("⚠ "+warn))
	}

	var rightParts []string
	if opts.Filter.Active() {
		rightParts = append(rightParts, pal.layerOn.Render("["+opts.Filter.Label()+"]"))
	}
	if opts.DiffEnabled {
		diffStyle := pal.layerOn
		if opts.Filter.Active() {
			diffStyle = pal.layerOff
		}
		rightParts = append(rightParts, diffStyle.Render("[DIFF]"))
	}
	if opts.AutoSync {
		rightParts = append(rightParts, pal.followOn.Render("[SYNC]"))
	}

	row := fullWidthRow(strings.Join(leftParts, " "), strings.Join(rightParts, " "), width)
	return paintSurfaceRow(row, pal.colors.BgSubBar, width)
}

func paintBlockSurface(block, bgHex string, width int) string {
	lines := strings.Split(block, "\n")
	for i, line := range lines {
		lines[i] = paintSurfaceRow(line, bgHex, width)
	}
	return strings.Join(lines, "\n")
}

func renderBridgeLines(pal studioPalette, bridge BridgeContext, contentW int) []string {
	if len(bridge.PrevParas) == 0 && len(bridge.NextParas) == 0 {
		return []string{pal.muted.Render("New scene (no surrounding scenes yet)")}
	}
	var lines []string
	if len(bridge.PrevParas) > 0 {
		lines = append(lines, pal.sectionHdr.Render("← End of "+nonEmpty(bridge.PrevLabel, "Previous")))
		for _, text := range bridge.PrevParas {
			lines = append(lines, wrapPlainTextLines(text, pal.muted, "", contentW)...)
			lines = append(lines, "")
		}
	}

	banner := fmt.Sprintf("─── [ NEW SCENE HERE · %s ] ───", nonEmpty(bridge.CurrentLabel, "New Scene"))
	if lipgloss.Width(banner) > contentW {
		banner = ansi.Truncate(banner, contentW, "…")
	}
	lines = append(lines, lipgloss.PlaceHorizontal(contentW, lipgloss.Center, pal.cursorBar.Render(banner)))

	if len(bridge.NextParas) > 0 {
		lines = append(lines, "", pal.sectionHdr.Render("→ Start of "+nonEmpty(bridge.NextLabel, "Next")))
		for i, text := range bridge.NextParas {
			if i > 0 {
				lines = append(lines, "")
			}
			lines = append(lines, wrapPlainTextLines(text, pal.muted, "", contentW)...)
		}
	}
	return lines
}

func partitionDiffTokensByParagraph(sc core.Scene, diffRes DiffResult, livePlain string) [][]DiffToken {
	parts := [][]DiffToken{{}}
	for _, tok := range diffRes.Tokens {
		if !tok.IsWord && strings.Contains(tok.Text, "\n\n") {
			segs := strings.Split(tok.Text, "\n\n")
			for i, seg := range segs {
				if i > 0 {
					parts = append(parts, nil)
				}
				if seg != "" {
					parts[len(parts)-1] = append(parts[len(parts)-1], DiffToken{
						Text:   seg,
						IsWord: false,
						Kind:   tok.Kind,
					})
				}
			}
			continue
		}
		parts[len(parts)-1] = append(parts[len(parts)-1], tok)
	}
	if len(parts) == len(sc.Paragraphs) {
		return parts
	}
	fallback := make([][]DiffToken, len(sc.Paragraphs))
	for i, p := range sc.Paragraphs {
		fallback[i] = DiffWords(p.PlainText, livePlain).Tokens
	}
	return fallback
}

type styledAtom struct {
	text    string
	kind    DiffKind
	isSpace bool
}

func splitTokensToAtoms(tokens []DiffToken) []styledAtom {
	var atoms []styledAtom
	for _, tok := range tokens {
		if tok.Text == "" {
			continue
		}
		runes := []rune(tok.Text)
		pos := 0
		for pos < len(runes) {
			sp := unicode.IsSpace(runes[pos])
			start := pos
			for pos < len(runes) && unicode.IsSpace(runes[pos]) == sp {
				pos++
			}
			chunk := string(runes[start:pos])
			if sp {
				chunk = " "
			}
			atoms = append(atoms, styledAtom{
				text:    chunk,
				kind:    tok.Kind,
				isSpace: sp,
			})
		}
	}
	return atoms
}

func wrapPlainTextLines(text string, style lipgloss.Style, prefix string, width int) []string {
	tokens := []DiffToken{{Text: text, IsWord: true, Kind: DiffKept}}
	return wrapStyledDiffTokens(tokens, style, style, prefix, width)
}

type diffLineWrapper struct {
	keptStyle    lipgloss.Style
	removedStyle lipgloss.Style
	contPrefix   string
	prefixW      int
	width        int
	out          []string
	lineBuf      strings.Builder
	curW         int
	hasContent   bool
	pendingSpace *styledAtom
}

func (w *diffLineWrapper) styleAtom(kind DiffKind, text string) string {
	if kind == DiffRemoved {
		return w.removedStyle.Render(text)
	}
	return w.keptStyle.Render(text)
}

func (w *diffLineWrapper) flush() {
	w.out = append(w.out, w.lineBuf.String())
	w.lineBuf.Reset()
	w.lineBuf.WriteString(w.contPrefix)
	w.curW = w.prefixW
	w.hasContent = false
	w.pendingSpace = nil
}

func (w *diffLineWrapper) appendCluster(cluster []styledAtom, clusterW int) {
	spW := 0
	if w.hasContent && w.pendingSpace != nil {
		spW = lipgloss.Width(w.pendingSpace.text)
	}
	if w.hasContent && w.curW+spW+clusterW > w.width {
		w.flush()
		spW = 0
	}
	if w.hasContent && w.pendingSpace != nil {
		w.lineBuf.WriteString(w.styleAtom(w.pendingSpace.kind, w.pendingSpace.text))
		w.curW += spW
		w.pendingSpace = nil
	}
	if w.curW+clusterW <= w.width {
		for _, atom := range cluster {
			w.lineBuf.WriteString(w.styleAtom(atom.kind, atom.text))
		}
		w.curW += clusterW
		w.hasContent = true
		return
	}
	w.appendOversizedCluster(cluster)
}

func (w *diffLineWrapper) appendOversizedCluster(cluster []styledAtom) {
	for _, atom := range cluster {
		var seg strings.Builder
		for _, r := range atom.text {
			rs := string(r)
			rw := lipgloss.Width(rs)
			if w.hasContent && w.curW+rw > w.width {
				if seg.Len() > 0 {
					w.lineBuf.WriteString(w.styleAtom(atom.kind, seg.String()))
					seg.Reset()
				}
				w.flush()
			}
			seg.WriteRune(r)
			w.curW += rw
			w.hasContent = true
		}
		if seg.Len() > 0 {
			w.lineBuf.WriteString(w.styleAtom(atom.kind, seg.String()))
		}
	}
}

func wrapStyledDiffTokens(
	tokens []DiffToken,
	keptStyle, removedStyle lipgloss.Style,
	firstPrefix string,
	width int,
) []string {
	if width <= 0 {
		width = 1
	}
	prefixW := lipgloss.Width(firstPrefix)
	if prefixW+refMinPrefixReserve > width {
		firstPrefix = ""
		prefixW = 0
	}

	atoms := splitTokensToAtoms(tokens)
	if len(atoms) == 0 {
		return []string{firstPrefix}
	}

	w := diffLineWrapper{
		keptStyle:    keptStyle,
		removedStyle: removedStyle,
		contPrefix:   strings.Repeat(" ", prefixW),
		prefixW:      prefixW,
		width:        width,
		curW:         prefixW,
	}
	w.lineBuf.WriteString(firstPrefix)

	for i := 0; i < len(atoms); {
		if atoms[i].isSpace {
			sp := atoms[i]
			w.pendingSpace = &sp
			i++
			continue
		}
		start := i
		clusterW := 0
		for i < len(atoms) && !atoms[i].isSpace {
			clusterW += lipgloss.Width(atoms[i].text)
			i++
		}
		w.appendCluster(atoms[start:i], clusterW)
	}
	if w.hasContent || len(w.out) == 0 {
		w.out = append(w.out, w.lineBuf.String())
	}
	return w.out
}

func renderRefFeedbackLines(
	pal studioPalette,
	sv SceneViewData,
	hasScene bool,
	feedbackIdx, contentW int,
) ([]string, int, int) {
	if !hasScene {
		return []string{pal.muted.Render("No active scene.")}, 0, 1
	}
	items := OpenSceneFeedback(sv)
	if len(items) == 0 {
		return []string{pal.muted.Render("No open comments or review tags for this scene.")}, 0, 1
	}

	selIdx := clampIndex(feedbackIdx, len(items))
	var lines []string
	for i, c := range items {
		if i > 0 {
			lines = append(lines, "")
		}
		lines = append(lines, renderFeedbackItemLines(pal, c, i == selIdx, contentW)...)
	}
	return lines, selIdx, len(items)
}

func renderFeedbackItemLines(pal studioPalette, c core.Comment, selected bool, contentW int) []string {
	var badges []string
	if isAIComment(c) {
		badges = append(badges, pal.attrAI.Render("[ai]"))
	} else {
		badges = append(badges, pal.attrHuman.Render("[human]"))
	}
	if tag, ok := comments.CommentReviewTag(c); ok {
		badges = append(badges, renderFeedbackTagBadge(pal, tag))
	}
	if c.Kind == kindSyncConflict {
		badges = append(badges, pal.conflictTag.Render("[CONFLICT]"))
	}

	loc := fmt.Sprintf("¶%d", c.ParagraphIdx+1)
	if isChapterLevelComment(c) {
		loc = "Ch"
	}
	authorSuffix := ""
	if auth := strings.TrimSpace(c.Author); auth != "" &&
		!strings.EqualFold(auth, "human") && !strings.EqualFold(auth, "ai") {
		authorSuffix = " " + pal.muted.Render(auth)
	}

	marker := "  "
	if selected {
		marker = pal.cursorBar.Render("▶ ")
	}
	headerLine := marker + strings.Join(badges, " ") + " " + pal.muted.Render(loc) + authorSuffix
	if lipgloss.Width(headerLine) > contentW {
		headerLine = ansi.Truncate(headerLine, contentW, "…")
	}
	if selected {
		headerLine = paintSurfaceRow(headerLine, pal.colors.BgSelected, contentW)
	}

	lines := []string{headerLine}
	indent := strings.Repeat(" ", refQuoteIndentWidth)
	if quote := strings.TrimSpace(c.Quote); quote != "" {
		qText := "“" + truncateRunes(quote, refQuoteMaxRunes) + "”"
		lines = append(lines, wrapPlainTextLines(qText, pal.muted, indent, contentW)...)
	}
	if body := strings.TrimSpace(c.Body); body != "" {
		bodyStyle := pal.prose
		if selected {
			bodyStyle = pal.proseActive
		}
		lines = append(lines, wrapPlainTextLines(body, bodyStyle, indent, contentW)...)
	}
	if repl := strings.TrimSpace(c.SuggestedReplace); repl != "" {
		lines = append(lines, wrapPlainTextLines("→ "+repl, pal.followOn, indent, contentW)...)
	}
	return lines
}

func renderFeedbackTagBadge(pal studioPalette, tag core.ReviewTag) string {
	lbl := "[" + string(tag) + "]"
	switch tag {
	case core.ReviewTagSlow:
		return pal.tagSlow.Render(lbl)
	case core.ReviewTagConfusing:
		return pal.tagConfusing.Render(lbl)
	case core.ReviewTagClunky:
		return pal.tagClunky.Render(lbl)
	default:
		return pal.comment.Render(lbl)
	}
}

func renderRefContextLines(
	pal studioPalette,
	sv SceneViewData,
	hasScene bool,
	activeDarlings, otherDarlings []core.Darling,
	sceneAssets []core.AssetMeta,
	contentW int,
) []string {
	var lines []string
	if hasScene {
		sceneLbl := fmt.Sprintf("DRAMATURGY · %s", formatSceneShortLabel(sv))
		if title := strings.TrimSpace(sv.Scene.Title); title != "" {
			sceneLbl += " · " + title
		}
		lines = append(lines, pal.sectionHdr.Render(truncateRunes(sceneLbl, contentW)))
		fields := []struct {
			label string
			val   string
		}{
			{"POV", nonEmpty(sv.Sheet.POV, "—")},
			{"Polarity", nonEmpty(string(sv.Sheet.Polarity), "—")},
			{"Goal", nonEmpty(sv.Sheet.Goal, "—")},
			{"Conflict", nonEmpty(sv.Sheet.Conflict, "—")},
			{"Turn", nonEmpty(sv.Sheet.Turn, "—")},
			{"Change", nonEmpty(sv.Sheet.Change, "—")},
			{"Summary", nonEmpty(sv.Sheet.Synopsis, "—")},
		}
		for _, f := range fields {
			lbl := fmt.Sprintf("%-*s", refSheetLabelWidth, f.label+":")
			prefix := pal.cursorBar.Render(lbl)
			lines = append(lines, wrapPlainTextLines(f.val, pal.prose, prefix, contentW)...)
		}
		lines = append(lines, renderRefSceneAssetsLines(pal, sceneAssets, contentW)...)
	} else {
		lines = append(lines, pal.muted.Render("No active scene."))
	}

	lines = append(lines, "")
	activeHeading := fmt.Sprintf("DARLINGS · THIS CHAPTER (%d)", len(activeDarlings))
	if len(activeDarlings) == 0 {
		lines = append(lines, pal.sectionHdr.Render(activeHeading), pal.muted.Render("  (none stashed)"))
	} else {
		lines = append(lines, renderDarlingGroupLines(pal, activeHeading, activeDarlings, pal.prose, contentW)...)
	}

	if len(otherDarlings) > 0 {
		lines = append(lines, "")
		otherHeading := fmt.Sprintf("DARLINGS · OTHER CHAPTERS (%d)", len(otherDarlings))
		lines = append(lines, renderDarlingGroupLines(pal, otherHeading, otherDarlings, pal.muted, contentW)...)
	}
	return lines
}

func renderRefSceneAssetsLines(pal studioPalette, sceneAssets []core.AssetMeta, contentW int) []string {
	if len(sceneAssets) == 0 {
		return nil
	}
	heading := fmt.Sprintf("ASSETS · THIS SCENE (%d)", len(sceneAssets))
	lines := []string{
		"",
		pal.sectionHdr.Render(truncateRunes(heading, contentW)),
	}
	for _, a := range sceneAssets {
		slot := "[" + nonEmpty(string(a.Slot), "asset") + "]"
		name := nonEmpty(a.FileName, a.ID)
		row := "• " + slot + " " + name
		if prompt := strings.TrimSpace(a.Prompt); prompt != "" {
			row += " — " + truncateRunes(prompt, refAssetPromptMaxRunes)
		}
		lines = append(lines, pal.prose.Render(truncateRunes(row, contentW)))
	}
	return lines
}

func renderDarlingGroupLines(
	pal studioPalette,
	heading string,
	darlings []core.Darling,
	proseStyle lipgloss.Style,
	contentW int,
) []string {
	lines := []string{pal.sectionHdr.Render(truncateRunes(heading, contentW))}
	for i, d := range darlings {
		if i > 0 {
			lines = append(lines, "")
		}
		chapLabel := nonEmpty(d.ChapterLabel, nonEmpty(d.ChapterID, "chapter"))
		meta := "[" + chapLabel + "]"
		if ts := formatDarlingTimestamp(d.Date); ts != "" {
			meta += " " + ts
		}
		hdr := pal.cursorBar.Render("• ") + pal.muted.Render(meta)
		lines = append(lines, ansi.Truncate(hdr, contentW, "…"))
		text := strings.TrimSpace(d.Text)
		if text == "" {
			text = "(empty passage)"
		}
		indent := strings.Repeat(" ", refQuoteIndentWidth)
		lines = append(lines, wrapPlainTextLines(text, proseStyle, indent, contentW)...)
	}
	return lines
}

func formatDarlingTimestamp(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339} {
		if ts, err := time.Parse(layout, trimmed); err == nil {
			return ts.UTC().Format("2006-01-02 15:04")
		}
	}
	return truncateRunes(trimmed, refDarlingDateMaxRunes)
}
