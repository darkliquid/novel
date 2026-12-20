package studio

import (
	"fmt"
	"math"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"charm.land/bubbles/v2/help"
	"charm.land/bubbles/v2/viewport"
	lipgloss "charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	xhtml "golang.org/x/net/html"

	"github.com/darkliquid/novel/pkg/attribution"
	"github.com/darkliquid/novel/pkg/core"
	"github.com/darkliquid/novel/pkg/linker"
	"github.com/darkliquid/novel/pkg/lofi"
)

const (
	// ColWidth80 sets the centered reading column to classic 80-character width.
	ColWidth80 = 80
	// ColWidth120 sets the centered reading column to wide 120-character width.
	ColWidth120 = 120
	// ColWidthFull stretches the reading column across the available terminal width.
	ColWidthFull = -1
	// ColWidthStep defines the increment used by +/- manual column width adjustments.
	ColWidthStep = 10

	colWidthMinCustom       = 40
	colWidthMaxCustom       = 500
	defaultWidth            = 100
	defaultHeight           = 32
	minProseWidth           = 40
	colMarginPad            = 4
	cardBorderPad           = 4
	proseGutterWidth        = 2
	wideProgressThreshold   = 116
	wideTableMinWidth       = 96
	outerBottomLines        = 1
	minInnerHeight          = 6
	minProseViewportLines   = 4
	minListRows             = 4
	outlineChromeLines      = 6
	searchChromeLines       = 3
	titleMaxRunes           = 22
	titleMinRunes           = 8
	bibleListCompactRows    = 4
	bibleLinksWindowSize    = 8
	bibleMentionsPreviewMax = 5
	cardBorderLines         = 2
	formCardChromeLines     = 3
	minSideTagMargin        = 14
	sideAttrQuotePad        = 3
	minSideAttrPreview      = 6
	bibleColSplitDivisor    = 2
	bibleFormLabelWidth     = 11
	bibleFormBoxMinInner    = 12
	bibleFormBoxChrome      = 4
	minBibleViewportLines   = 6
	synopsisMaxRunes        = 28
	maxListItems            = 14
	pctFactor               = 100.0
	attrPreviewMaxChars     = 56
	noteSnippetMaxChars     = 96
	crutchPreviewLimit      = 3
	maxSearchResultShown    = 18
	progressBarCells        = 8
	progressHalfDivisor     = 2
	wordsThousandFloat      = 1000.0
	wordsThousandInt        = 1000

	cheatsheetTwoColMinWidth   = 76
	cheatsheetColGapWidth      = 3
	cheatsheetModeLabelWidth   = 8
	cheatsheetModeColWidth     = 48
	cheatsheetMinModeColWidth  = 36
	cheatsheetMinRightColWidth = 26
	cheatsheetSubKeysMinWidth  = 54
	cheatsheetMaxSubKeys       = 9
	cheatsheetLeaderRowCap     = 5
	onboardingTipPartsCap      = 6
	topBarCompactMinWidth      = 136
	modifiedPillText           = "[MODIFIED]"

	inlineThumbMaxCols      = 28
	inlineThumbMaxRows      = 10
	lightboxMarginW         = 8
	lightboxMinCardW        = 48
	lightboxMaxCardW        = 100
	lightboxMarginH         = 4
	lightboxMinCardH        = 16
	lightboxMinOuterPad     = 2
	lightboxBorderChrome    = 2
	lightboxInnerPadX       = 2
	lightboxFixedChromeRows = 4
	lightboxChromeRows      = 9
	lightboxMinPreviewRows  = 4
	lightboxPromptMaxRunes  = 96
	lightboxNotesMaxRunes   = 80
	bytesPerKiB             = 1024
	bytesPerMiB             = 1024 * 1024
)

type topBarTab struct {
	mode  ViewMode
	label string
}

func topBarTabs(width int) []topBarTab {
	if width > 0 && width < topBarCompactMinWidth {
		return []topBarTab{
			{ViewManuscript, "1:Ms"},
			{ViewBible, "2:Bible"},
			{ViewOutline, "3:Out"},
			{ViewStats, "4:Stats"},
			{ViewSearch, "5:Find"},
			{ViewReference, "6:Ref"},
			{ViewMatter, "7:Mat"},
		}
	}
	return []topBarTab{
		{ViewManuscript, "1:Manuscript"},
		{ViewBible, "2:Bible"},
		{ViewOutline, "3:Outline"},
		{ViewStats, "4:Stats"},
		{ViewSearch, "5:Search"},
		{ViewReference, "6:Ref"},
		{ViewMatter, "7:Matter"},
	}
}

// ViewState captures the interactive viewport and overlay configuration of one studio pane.
type ViewState struct {
	View                 ViewMode
	Mode                 StudioMode
	KeymapPreset         string
	LeaderPrefix         []string
	PaletteOpen          bool
	PaletteQuery         string
	PaletteIdx           int
	PaletteView          string
	PaletteEntries       []PaletteEntry
	ShowOnboardingTip    bool
	SceneIdx             int
	ParaIdx              int
	ScrollOffset         int
	ManualScroll         bool
	FocusPane            PaneSide
	SplitOpen            bool
	RefTab               RefTab
	RefBaseline          BaselineRef
	RefFilter            RefFilter
	RefFiltered          []lofi.Result
	RefDiff              bool
	RefAutoSync          bool
	RefScrollOffset      int
	RefManualScroll      bool
	RefFeedbackIdx       int
	RefParaIdx           int
	RefResolved          ResolvedBaseline
	RefMentionsByPara    map[int][]linker.Mention
	RefMentionsLoaded    bool
	RefActiveDarlings    []core.Darling
	RefOtherDarlings     []core.Darling
	RefDarlingsLoaded    bool
	DraftPaused          bool
	EditorDirty          bool
	EditorLivePlain      string
	HasEditorLivePlain   bool
	NoteIdx              int
	BibleLinkIdx         int
	AssetIdx             int
	ImagePreviewMode     ImagePreviewMode
	AssetPreviewOpen     bool
	AssetPreviewTargetID string
	AssetPreviewTitle    string
	InlineThumbView      string
	InlineAssetDims      map[string]string
	LightboxPreviewView  string
	LightboxDims         string
	LightboxFileSize     int64
	BibleScrollOffset    int
	BibleLinksExpanded   bool
	BibleFilter          string
	BibleFilterActive    bool
	BibleFilterView      string
	NoteHistory          []int
	OutlineIdx           int
	MatterIdx            int
	MatterParaIdx        int
	SearchIdx            int
	SearchQuery          string
	SearchInputActive    bool
	SearchInputView      string
	JumpInputActive      bool
	JumpInputView        string
	EditMode             EditKind
	EditorTitle          string
	EditorBreakSummary   string
	EditorView           string
	PromptMode           PromptKind
	PromptView           string
	ShowFullHelp         bool
	Layers               []DisplayLayer
	QuickReview          bool
	VisualActive         bool
	VisualAnchorPara     int
	CanvasSel            canvasDragState
	ZenMode              bool
	SpineOpen            bool
	OutlineCorkboard     bool
	StatsTab             int
	StatsChapIdx         int
	StatsExpandChaps     bool
	StatsSnapIdx         int
	Follow               bool
	ColumnWidth          int
	CustomWidthSet       bool
	Theme                core.StudioThemeConfig
	KeyOverrides         map[string][]string
	HighlightText        string
	LastSource           string
	StatusBanner         string
	Width                int
	Height               int
}

// ParseColumnWidth parses a CLI or user column-width spec ("80", "120", "full", or integer).
func ParseColumnWidth(spec string) (int, error) {
	q := strings.ToLower(strings.TrimSpace(spec))
	switch q {
	case "", "80", "80c":
		return ColWidth80, nil
	case "120", "120c":
		return ColWidth120, nil
	case "full", "max", "wide", "100%":
		return ColWidthFull, nil
	}
	trimmed := strings.TrimSuffix(q, "c")
	n, err := strconv.Atoi(trimmed)
	if err != nil {
		return 0, fmt.Errorf("invalid column width %q: expected 80, 120, full, or an integer", spec)
	}
	if n < colWidthMinCustom || n > colWidthMaxCustom {
		return 0, fmt.Errorf("column width %d out of range [%d, %d]", n, colWidthMinCustom, colWidthMaxCustom)
	}
	return n, nil
}

// FormatColumnWidthLabel returns a compact status pill label for the active column mode.
func FormatColumnWidthLabel(colWidth, termWidth int) string {
	switch {
	case colWidth == ColWidthFull:
		return fmt.Sprintf("FULL(%dc)", resolveColumnWidth(termWidth, colWidth))
	case colWidth <= 0 || colWidth == ColWidth80:
		return "80c"
	case colWidth == ColWidth120:
		return "120c"
	default:
		return fmt.Sprintf("%dc", colWidth)
	}
}

func resolveColumnWidth(termWidth, colWidth int) int {
	if termWidth <= 0 {
		termWidth = defaultWidth
	}
	maxFit := max(minProseWidth, termWidth-colMarginPad)
	if colWidth == ColWidthFull {
		return maxFit
	}
	if colWidth <= 0 {
		colWidth = ColWidth80
	}
	return clampRange(colWidth, minProseWidth, maxFit)
}

type studioPalette struct {
	colors       ThemeColors
	brand        lipgloss.Style
	header       lipgloss.Style
	tabActive    lipgloss.Style
	tabIdle      lipgloss.Style
	layerOn      lipgloss.Style
	layerOff     lipgloss.Style
	reviewActive lipgloss.Style
	tagSlow      lipgloss.Style
	tagConfusing lipgloss.Style
	tagClunky    lipgloss.Style
	followOn     lipgloss.Style
	followOff    lipgloss.Style
	widthBadge   lipgloss.Style
	conflictTag  lipgloss.Style
	sectionHdr   lipgloss.Style
	cursorBar    lipgloss.Style
	prose        lipgloss.Style
	proseActive  lipgloss.Style
	muted        lipgloss.Style
	entityChar   lipgloss.Style
	entityLoc    lipgloss.Style
	entityOther  lipgloss.Style
	attrHuman    lipgloss.Style
	attrEdited   lipgloss.Style
	attrAI       lipgloss.Style
	conflict     lipgloss.Style
	comment      lipgloss.Style
	lintWarn     lipgloss.Style
	selectedRow  lipgloss.Style
	progLabel    lipgloss.Style
	progFill     lipgloss.Style
	progChap     lipgloss.Style
	progAct      lipgloss.Style
	progNovel    lipgloss.Style
	progEmpty    lipgloss.Style
	help         help.Model
}

func newPalette(width int, themeCfg core.StudioThemeConfig) studioPalette {
	c := DeriveThemeColors(themeCfg)
	h := help.New()
	h.Styles = help.DefaultDarkStyles()
	h.Styles.ShortKey = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color(c.Accent))
	h.Styles.ShortDesc = lipgloss.NewStyle().Foreground(lipgloss.Color(c.FgMuted))
	h.Styles.ShortSeparator = lipgloss.NewStyle().Foreground(lipgloss.Color(c.FgDim))
	h.Styles.FullKey = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color(c.Accent))
	h.Styles.FullDesc = lipgloss.NewStyle().Foreground(lipgloss.Color(c.FgMuted))
	h.Styles.FullSeparator = lipgloss.NewStyle().Foreground(lipgloss.Color(c.FgDim))
	if width > 0 {
		h.SetWidth(width)
	}
	return studioPalette{
		colors: c,
		brand: lipgloss.NewStyle().Bold(true).
			Foreground(lipgloss.Color(c.AccentFg)).Background(lipgloss.Color(c.Accent)).Padding(0, 1),
		header: lipgloss.NewStyle().Bold(true).
			Foreground(lipgloss.Color(c.FgBright)).Padding(0, 1),
		tabActive: lipgloss.NewStyle().Bold(true).
			Foreground(lipgloss.Color(c.TabActiveFg)).Background(lipgloss.Color(c.TabActive)).Padding(0, 1),
		tabIdle: lipgloss.NewStyle().Foreground(lipgloss.Color(c.FgMuted)).Padding(0, 1),
		layerOn: lipgloss.NewStyle().Bold(true).
			Foreground(lipgloss.Color(c.AccentSoftF)).Background(lipgloss.Color(c.AccentSoft)).Padding(0, 1),
		layerOff: lipgloss.NewStyle().Foreground(lipgloss.Color(c.FgMuted)).Padding(0, 1),
		reviewActive: lipgloss.NewStyle().Bold(true).
			Foreground(lipgloss.Color(c.ReviewFg)).Background(lipgloss.Color(c.ReviewBg)).Padding(0, 1),
		tagSlow: lipgloss.NewStyle().Bold(true).
			Foreground(lipgloss.Color(c.TagSlowFg)).Background(lipgloss.Color(c.TagSlowBg)).Padding(0, 1),
		tagConfusing: lipgloss.NewStyle().Bold(true).
			Foreground(lipgloss.Color(c.TagConfFg)).Background(lipgloss.Color(c.TagConfBg)).Padding(0, 1),
		tagClunky: lipgloss.NewStyle().Bold(true).
			Foreground(lipgloss.Color(c.TagClunkFg)).Background(lipgloss.Color(c.TagClunkBg)).Padding(0, 1),
		followOn:  lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color(c.Success)),
		followOff: lipgloss.NewStyle().Foreground(lipgloss.Color(c.Warning)),
		widthBadge: lipgloss.NewStyle().Bold(true).
			Foreground(lipgloss.Color(c.WidthBadgeF)).Background(lipgloss.Color(c.WidthBadgeB)).Padding(0, 1),
		conflictTag: lipgloss.NewStyle().Bold(true).
			Foreground(lipgloss.Color(c.ConflictFg)).Background(lipgloss.Color(c.ConflictBg)).Padding(0, 1),
		sectionHdr:  lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color(c.FgHeading)),
		cursorBar:   lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color(c.Accent)),
		prose:       lipgloss.NewStyle().Foreground(lipgloss.Color(c.FgPrimary)),
		proseActive: lipgloss.NewStyle().Foreground(lipgloss.Color(c.FgBright)),
		muted:       lipgloss.NewStyle().Foreground(lipgloss.Color(c.FgMuted)),
		entityChar:  lipgloss.NewStyle().Bold(true).Underline(true).Foreground(lipgloss.Color(c.CharFg)),
		entityLoc:   lipgloss.NewStyle().Bold(true).Underline(true).Foreground(lipgloss.Color(c.LocFg)),
		entityOther: lipgloss.NewStyle().Bold(true).Underline(true).Foreground(lipgloss.Color(c.OtherFg)),
		attrHuman:   lipgloss.NewStyle().Foreground(lipgloss.Color(c.AttrHumFg)),
		attrEdited:  lipgloss.NewStyle().Foreground(lipgloss.Color(c.AttrEditFg)),
		attrAI:      lipgloss.NewStyle().Foreground(lipgloss.Color(c.AttrAIFg)),
		conflict:    lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color(c.Danger)),
		comment:     lipgloss.NewStyle().Foreground(lipgloss.Color(c.CommentFg)),
		lintWarn:    lipgloss.NewStyle().Foreground(lipgloss.Color(c.LintWarnFg)),
		selectedRow: lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color(c.TabActive)),
		progLabel:   lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color(c.FgPrimary)),
		progFill:    lipgloss.NewStyle().Foreground(lipgloss.Color(c.Accent)),
		progChap:    lipgloss.NewStyle().Foreground(lipgloss.Color(c.ProgChap)),
		progAct:     lipgloss.NewStyle().Foreground(lipgloss.Color(c.ProgAct)),
		progNovel:   lipgloss.NewStyle().Foreground(lipgloss.Color(c.ProgNovel)),
		progEmpty:   lipgloss.NewStyle().Foreground(lipgloss.Color(c.ProgEmpty)),
		help:        h,
	}
}

func hasActiveModalFooter(st ViewState) bool {
	return (st.EditMode != EditNone && !st.DraftPaused) || st.PromptMode != PromptNone ||
		st.JumpInputActive || st.SearchInputActive || st.BibleFilterActive ||
		len(st.LeaderPrefix) > 0 || st.PaletteOpen || st.AssetPreviewOpen || st.ShowFullHelp
}

func effectiveStudioMode(st ViewState) StudioMode {
	switch {
	case st.PaletteOpen:
		return ModeCommand
	case st.EditMode != EditNone && !st.DraftPaused:
		return ModeInsert
	case st.PromptMode != PromptNone ||
		st.JumpInputActive || st.SearchInputActive || st.BibleFilterActive:
		return ModeCommand
	case st.QuickReview && st.View == ViewManuscript:
		return ModeReview
	case st.VisualActive && (st.View == ViewManuscript || st.View == ViewReference):
		return ModeVisual
	case st.Mode != ModeNormal:
		return st.Mode
	default:
		return ModeNormal
	}
}

func effectiveKeymapPreset(st ViewState) string {
	preset, err := ParseKeymapPreset(st.KeymapPreset)
	if err != nil {
		return KeymapPresetModal
	}
	return preset
}

func renderModePill(pal studioPalette, mode StudioMode) string {
	label := mode.Label()
	switch mode {
	case ModeInsert:
		return pal.tabActive.Render(label)
	case ModeReview:
		return pal.reviewActive.Render(label)
	case ModeCommand:
		return pal.widthBadge.Render(label)
	case ModeVisual:
		return pal.layerOn.Render(label)
	case ModeNormal:
		return pal.brand.Render(label)
	default:
		return pal.brand.Render(label)
	}
}

const (
	topBarLineCount        = 2
	canvasDividerLineCount = 1
	wideProgressLines      = 1
	narrowProgressLines    = 2
	footerSingleLineCount  = 1
	footerWithTipLineCount = 2
)

func measureTopChromeLines(snap *DataSnapshot, width int) int {
	lines := topBarLineCount + canvasDividerLineCount
	if snap != nil && len(snap.Scenes) > 0 {
		if width >= wideProgressThreshold {
			lines += wideProgressLines
		} else {
			lines += narrowProgressLines
		}
	}
	return lines
}

func measureFooterLines(pal studioPalette, snap *DataSnapshot, st ViewState, width int) int {
	if !isInteractivePromptFooter(st) && (len(st.LeaderPrefix) > 0 || st.ShowFullHelp) {
		return countLines(renderFooterBar(pal, snap, st, width))
	}
	if shouldShowOnboardingTip(st) {
		return footerWithTipLineCount
	}
	return footerSingleLineCount
}

func measureInnerHeight(snap *DataSnapshot, st ViewState) (studioPalette, int, int, int) {
	width := st.Width
	if width <= 0 {
		width = defaultWidth
	}
	height := st.Height
	if height <= 0 {
		height = defaultHeight
	}
	pal := newPalette(width, st.Theme)
	colWidth := resolveColumnWidth(width, st.ColumnWidth)

	if st.ZenMode {
		chromeLines := 0
		if hasActiveModalFooter(st) {
			chromeLines = measureFooterLines(pal, snap, st, width)
		}
		return pal, width, colWidth, max(minInnerHeight, height-chromeLines)
	}

	chromeLines := measureTopChromeLines(snap, width) + outerBottomLines + measureFooterLines(pal, snap, st, width)
	innerMin := minInnerHeight
	if st.PaletteOpen || st.AssetPreviewOpen {
		innerMin = 1
	}
	return pal, width, colWidth, max(innerMin, height-chromeLines)
}

func computeInnerHeight(snap *DataSnapshot, st ViewState) (studioPalette, int, int, int, string, string) {
	width := st.Width
	if width <= 0 {
		width = defaultWidth
	}
	height := st.Height
	if height <= 0 {
		height = defaultHeight
	}
	pal := newPalette(width, st.Theme)
	colWidth := resolveColumnWidth(width, st.ColumnWidth)

	if st.ZenMode {
		var footer string
		chromeLines := 0
		if hasActiveModalFooter(st) {
			footer = renderFooterBar(pal, snap, st, width)
			chromeLines = countLines(footer)
		}
		innerHeight := max(minInnerHeight, height-chromeLines)
		return pal, width, colWidth, innerHeight, "", footer
	}

	title := "Untitled"
	if snap != nil && snap.Project != nil && snap.Project.Manifest.Title != "" {
		title = snap.Project.Manifest.Title
	}
	topChrome := buildTopChrome(pal, title, snap, st, width)
	footer := renderFooterBar(pal, snap, st, width)
	chromeLines := countLines(topChrome) + outerBottomLines + countLines(footer)
	innerMin := minInnerHeight
	if st.PaletteOpen || st.AssetPreviewOpen {
		innerMin = 1
	}
	innerHeight := max(innerMin, height-chromeLines)
	return pal, width, colWidth, innerHeight, topChrome, footer
}

// RenderFrame renders the complete single-view studio screen for the given snapshot and state.
func RenderFrame(snap *DataSnapshot, st ViewState) string {
	pal, width, colWidth, innerHeight, topChrome, footer := computeInnerHeight(snap, st)

	var body string
	switch {
	case st.PaletteOpen:
		paletteInputView := nonEmpty(st.PaletteView, pal.sectionHdr.Render("Palette: "+st.PaletteQuery+"█"))
		body = renderCommandPalette(pal, st.PaletteEntries, st.PaletteIdx, paletteInputView, width, innerHeight)
	case st.AssetPreviewOpen:
		body = renderAssetLightbox(pal, snap, st, width, innerHeight)
	default:
		body = renderViewBody(pal, snap, st, width, colWidth, innerHeight)
	}
	if st.ZenMode {
		if footer == "" {
			return body
		}
		return body + "\n" + footer
	}

	var out strings.Builder
	out.WriteString(topChrome)
	out.WriteByte('\n')
	out.WriteString(body)
	out.WriteByte('\n')
	out.WriteString(renderCanvasDivider(pal, width))
	out.WriteByte('\n')
	out.WriteString(footer)
	return out.String()
}

func renderViewBody(
	pal studioPalette,
	snap *DataSnapshot,
	st ViewState,
	width, colWidth, innerHeight int,
) string {
	if st.EditMode == EditChapterEpigraph {
		return centerColumnBlock(renderEditorCard(pal, st, colWidth, innerHeight), colWidth, width)
	}
	switch st.View {
	case ViewManuscript:
		return renderManuscript(pal, snap, st, width, colWidth, innerHeight)
	case ViewBible:
		return renderBibleView(pal, snap, st, width, colWidth, innerHeight)
	case ViewOutline:
		return renderOutlineView(pal, snap, st, width, colWidth, innerHeight)
	case ViewStats:
		return renderStatsDashboard(pal, snap, st, width, colWidth, innerHeight)
	case ViewSearch:
		return renderSearchSplit(pal, snap, st, width, colWidth, innerHeight)
	case ViewReference:
		refPane, _, _, _ := renderReferencePane(
			pal, snap, refOptsFromState(snap, st, true), width, innerHeight,
		)
		return refPane
	case ViewMatter:
		return renderMatter(pal, snap, st, width, colWidth, innerHeight)
	default:
		return ""
	}
}

func refOptsFromState(snap *DataSnapshot, st ViewState, focused bool) RefPaneRenderOpts {
	resolved := st.RefResolved
	if !resolved.HasScene && !resolved.IsBridge && resolved.Label == "" && snap != nil {
		resolved = ResolveBaselineScene(snap.Project, snap, st.RefBaseline, st.SceneIdx, nil, nil)
	}
	activeDarlings := st.RefActiveDarlings
	otherDarlings := st.RefOtherDarlings
	if !st.RefDarlingsLoaded && st.RefTab == RefTabContext &&
		len(activeDarlings) == 0 && len(otherDarlings) == 0 &&
		snap != nil && snap.Project != nil {
		if sv, ok := activeSceneFromSnapshot(snap, st.SceneIdx); ok {
			activeDarlings, otherDarlings = LoadChapterDarlings(snap.Project, sv.ChapterID)
		}
	}
	var mentionsByPara map[int][]linker.Mention
	needMentions := st.RefTab == RefTabProse && resolved.HasScene &&
		(st.RefFilter.Active() || (!st.RefDiff && HasLayer(st.Layers, LayerEntities)))
	if needMentions {
		if st.RefMentionsLoaded {
			mentionsByPara = st.RefMentionsByPara
		} else if snap != nil {
			mentionsByPara = resolveBaselineMentions(snap.Graph, nil, resolved.Scene.Paragraphs)
		}
	}
	var selRange [2]int
	hasSelRange := false
	if focused && st.RefTab == RefTabProse && resolved.HasScene {
		if s, e, ok := visualSelectionRange(st, true, len(resolved.Scene.Paragraphs)); ok {
			selRange = [2]int{s, e}
			hasSelRange = true
		}
	}
	return RefPaneRenderOpts{
		Tab:              st.RefTab,
		Resolved:         resolved,
		LivePlain:        activeLivePlain(snap, st),
		ZenMode:          st.ZenMode,
		DiffEnabled:      st.RefDiff,
		AutoSync:         st.RefAutoSync,
		ScrollOffset:     st.RefScrollOffset,
		FeedbackIdx:      st.RefFeedbackIdx,
		ParaIdx:          st.RefParaIdx,
		ColumnWidth:      st.ColumnWidth,
		Layers:           st.Layers,
		MentionsByPara:   mentionsByPara,
		Filter:           st.RefFilter,
		Filtered:         st.RefFiltered,
		Focused:          focused,
		SceneIdx:         st.SceneIdx,
		ActiveDarlings:   activeDarlings,
		OtherDarlings:    otherDarlings,
		HasSelectedRange: hasSelRange,
		SelectedRange:    selRange,
		CanvasSel:        st.CanvasSel,
	}
}

func activeLivePlain(snap *DataSnapshot, st ViewState) string {
	if isManuscriptEditMode(st.EditMode) || st.DraftPaused {
		if st.HasEditorLivePlain || st.EditorLivePlain != "" {
			return st.EditorLivePlain
		}
	}
	if sv, ok := activeSceneFromSnapshot(snap, st.SceneIdx); ok {
		return sceneBaselinePlain(sv.Scene)
	}
	return ""
}

func isShowingManuscriptDraft(st ViewState) bool {
	return isManuscriptEditMode(st.EditMode) || (st.DraftPaused && st.EditorView != "")
}

func isSplitLayoutActive(st ViewState, width int) bool {
	if width <= 0 {
		width = st.Width
		if width <= 0 {
			width = defaultWidth
		}
	}
	return st.SplitOpen && width >= minSplitWidth
}

func renderCanvasDivider(_ studioPalette, width int) string {
	return strings.Repeat(" ", max(1, width))
}

func buildTopChrome(pal studioPalette, title string, snap *DataSnapshot, st ViewState, width int) string {
	var sb strings.Builder
	sb.WriteString(renderTopBar(pal, title, snap, st, width))
	if snap != nil && len(snap.Scenes) > 0 {
		sb.WriteByte('\n')
		sb.WriteString(paintSurfaceBox(renderProgressStrip(pal, snap, st, width), pal.colors.BgSubBar, width, 0, 0, 0))
	}
	sb.WriteByte('\n')
	sb.WriteString(renderCanvasDivider(pal, width))
	return sb.String()
}

func fullWidthRow(left, right string, width int) string {
	if width <= 0 {
		if right == "" {
			return left
		}
		return left + " " + right
	}
	if strings.Contains(left, "\n") && right == "" {
		return left
	}
	if right == "" {
		if lipgloss.Width(left) > width {
			return ansi.Truncate(left, width, "…")
		}
		return lipgloss.PlaceHorizontal(width, lipgloss.Left, left)
	}
	rw := lipgloss.Width(right)
	if rw >= width {
		return ansi.Truncate(right, width, "…")
	}
	maxLeft := max(1, width-rw-1)
	if lipgloss.Width(left) > maxLeft {
		left = ansi.Truncate(left, maxLeft, "…")
	}
	lw := lipgloss.Width(left)
	return left + strings.Repeat(" ", max(1, width-lw-rw)) + right
}

func centerColumnBlock(block string, colWidth, termWidth int) string {
	if strings.TrimSpace(block) == "" {
		return ""
	}
	if termWidth <= colWidth+1 {
		return block
	}
	aligned := lipgloss.PlaceHorizontal(colWidth, lipgloss.Left, block)
	return lipgloss.PlaceHorizontal(termWidth, lipgloss.Center, aligned)
}

func centerBlockLeftPad(termWidth, colWidth int) int {
	if termWidth <= colWidth+1 {
		return 0
	}
	sample := lipgloss.PlaceHorizontal(termWidth, lipgloss.Center, strings.Repeat("x", max(1, colWidth)))
	if idx := strings.IndexByte(sample, 'x'); idx >= 0 {
		return idx
	}
	return centeredSpanLeftPad(termWidth, colWidth)
}

func renderTopBar(pal studioPalette, title string, snap *DataSnapshot, st ViewState, width int) string {
	tabs := topBarTabs(width)
	titleLimit := topBarTitleLimit(width)
	var leftParts []string
	leftParts = append(leftParts, pal.brand.Render("✦ STUDIO"), pal.header.Render(truncateRunes(title, titleLimit)))
	for _, t := range tabs {
		if st.View == t.mode {
			leftParts = append(leftParts, pal.tabActive.Render(t.label))
		} else {
			leftParts = append(leftParts, pal.tabIdle.Render(t.label))
		}
	}

	followStr := pal.followOff.Render("follow:OFF")
	if st.Follow {
		followStr = pal.followOn.Render("follow:ON")
	}
	rightParts := []string{
		pal.widthBadge.Render("col:" + FormatColumnWidthLabel(st.ColumnWidth, width)),
		followStr,
	}
	if snap != nil && snap.OpenSyncConflicts > 0 {
		rightParts = append(rightParts, pal.conflictTag.Render(fmt.Sprintf("⚠ %d conflict", snap.OpenSyncConflicts)))
	}
	topLine := paintSurfaceRow(
		fullWidthRow(strings.Join(leftParts, " "), strings.Join(rightParts, " "), width),
		pal.colors.BgBar,
		width,
	)

	layerLine := renderSubBar(pal, st, width)
	return topLine + "\n" + layerLine
}

func renderSubBar(pal studioPalette, st ViewState, width int) string {
	layerDefs := []struct {
		layer DisplayLayer
		key   string
	}{
		{LayerEntities, "e:entities"},
		{LayerAttribution, "a:attribution"},
		{LayerComments, "c:comments"},
		{LayerTags, "t:tags"},
		{LayerLint, "l:lint"},
	}
	var layerPills []string
	for _, ld := range layerDefs {
		if HasLayer(st.Layers, ld.layer) {
			layerPills = append(layerPills, pal.layerOn.Render("["+ld.key+"]"))
		} else {
			layerPills = append(layerPills, pal.layerOff.Render(" "+ld.key+" "))
		}
	}
	if st.QuickReview && st.View == ViewManuscript {
		layerPills = append(layerPills, pal.reviewActive.Render("[v:REVIEW]"))
	} else {
		layerPills = append(layerPills, pal.layerOff.Render(" v:review "))
	}
	if st.ZenMode {
		layerPills = append(layerPills, pal.reviewActive.Render("[z:ZEN]"))
	} else {
		layerPills = append(layerPills, pal.layerOff.Render(" z:zen "))
	}
	layerLeft := pal.muted.Render("Layers:") + " " + strings.Join(layerPills, " ")
	if st.LastSource != "" {
		layerLeft += "  " + pal.muted.Render("via "+st.LastSource)
	}

	rightSub := ""
	if st.View == ViewManuscript && st.SplitOpen {
		if width >= minSplitWidth {
			rightSub = pal.layerOn.Render("[split]")
		} else {
			rightSub = pal.tagSlow.Render("[split paused: <100c]")
		}
	}
	reserveW := proseGutterWidth
	if rightSub != "" {
		reserveW += lipgloss.Width(rightSub) + proseGutterWidth
	}
	if availHint := width - lipgloss.Width(layerLeft) - reserveW; availHint > titleMaxRunes {
		hint := pal.muted.Render(ansi.Truncate(subBarNavHint(st), availHint, "…"))
		if rightSub != "" {
			rightSub = hint + "  " + rightSub
		} else {
			rightSub = hint
		}
	}
	return paintSurfaceRow(fullWidthRow(layerLeft, rightSub, width), pal.colors.BgSubBar, width)
}

func isModalPreset(st ViewState) bool {
	return effectiveKeymapPreset(st) == KeymapPresetModal
}

func subBarNavHint(st ViewState) string {
	if isModalPreset(st) {
		if st.View == ViewManuscript && isSplitLayoutActive(st, st.Width) {
			return "j/k:¶  [/]:Sc  {/}:Ch  Enter/i:Edit  K:Inspect  Tab:Pane  Space:Menus  Ctrl+P:Palette"
		}
		return "j/k:¶  [/]:Sc  {/}:Ch  Enter/i:Edit  K:Inspect  Tab:View  Space:Menus  Ctrl+P:Palette"
	}
	return "j/k:¶  n/p:Sc  N/P:Ch  E:Edit  o:New¶  C:Comment  R:Resolve  J:Jump  w:Width"
}

func quickReviewFooterHint(st ViewState) string {
	if isModalPreset(st) {
		return "s:SLOW (skim) • u:CONFUSING (action) • y:CLUNKY (voice) • " +
			"c:comment • r:resolve • x:clear • n/p:tag nav • Esc/v:exit"
	}
	return "s:SLOW (skim) • u:CONFUSING (action) • y:CLUNKY (voice) • " +
		"c:comment • R:resolve • X:clear • ,/.:tag nav • v:exit"
}

func emptyScenePrompt(st ViewState) string {
	if isModalPreset(st) {
		return "  (empty scene — press Enter, 'i', or 'o' to start drafting)"
	}
	return "  (empty scene — press 'E' or 'o' to start drafting)"
}

func emptyBiblePrompt(st ViewState) string {
	if isModalPreset(st) {
		return "No Story Bible notes found yet (press 'Space n n' to create one)."
	}
	return "No Story Bible notes found yet (press 'S' to create one)."
}

func noBibleMatchPrompt(st ViewState) string {
	if isModalPreset(st) {
		return "No Bible entities match this filter (press '/' to change)."
	}
	return "No Bible entities match this filter (press '/' or 'F' to change)."
}

func renderProgressStrip(pal studioPalette, snap *DataSnapshot, st ViewState, width int) string {
	sIdx := clampIndex(st.SceneIdx, len(snap.Scenes))
	sv := snap.Scenes[sIdx]
	cells := formatAllProgressCells(pal, snap, sv, st, sIdx)
	if width >= wideProgressThreshold {
		row := strings.Join(cells, "   ")
		return fullWidthRow(row, "", width)
	}
	row1 := fullWidthRow(cells[0], cells[1], width)
	row2 := fullWidthRow(cells[2], cells[3], width)
	return row1 + "\n" + row2
}

func formatAllProgressCells(
	pal studioPalette,
	snap *DataSnapshot,
	sv SceneViewData,
	st ViewState,
	sIdx int,
) []string {
	totalParas := len(sv.Scene.Paragraphs)
	pPos := 0
	if totalParas > 0 {
		pPos = clampIndex(st.ParaIdx, totalParas) + 1
	}
	sceneRatio := safeRatio(pPos, max(1, totalParas))
	sceneBar := fmt.Sprintf("%s %s %s %3.0f%%",
		pal.progLabel.Render(fmt.Sprintf("Sc %d.%d", sv.ChapterNum, sv.Scene.SceneInChap)),
		pal.muted.Render(fmt.Sprintf("¶%d/%d", pPos, totalParas)),
		renderMiniBar(pal.progFill, pal.progEmpty, sceneRatio),
		sceneRatio*pctFactor,
	)

	chapScenePos := max(1, sv.Scene.SceneInChap)
	chapSceneTotal := max(chapScenePos, sv.ScenesInChap)
	chapWordsDone := sv.ChapWordsBefore + int(math.Round(float64(sv.Scene.WordCount)*sceneRatio))
	chapRatio := safeRatio(chapScenePos, chapSceneTotal)
	if sv.ChapterWords > 0 {
		chapRatio = safeRatio(chapWordsDone, sv.ChapterWords)
	}
	chapBar := fmt.Sprintf("%s %s %s %3.0f%%",
		pal.progLabel.Render(fmt.Sprintf("Ch %d/%d", sv.ChapterNum, max(1, sv.TotalChapters))),
		pal.muted.Render(fmt.Sprintf("Sc%d/%d", chapScenePos, chapSceneTotal)),
		renderMiniBar(pal.progChap, pal.progEmpty, chapRatio),
		chapRatio*pctFactor,
	)

	actRatio := safeRatio(sv.ActSceneIdx, max(1, sv.ActSceneTotal))
	actBar := fmt.Sprintf("%s %s %s %3.0f%%",
		pal.progLabel.Render(sv.ActName),
		pal.muted.Render(fmt.Sprintf("Sc%d/%d", sv.ActSceneIdx, max(1, sv.ActSceneTotal))),
		renderMiniBar(pal.progAct, pal.progEmpty, actRatio),
		actRatio*pctFactor,
	)

	novelWordsDone := sv.NovelWordsBefore + int(math.Round(float64(sv.Scene.WordCount)*sceneRatio))
	novelRatio := safeRatio(sIdx+1, len(snap.Scenes))
	if snap.TotalWords > 0 {
		novelRatio = safeRatio(novelWordsDone, snap.TotalWords)
	}
	novelWordsLabel := fmt.Sprintf("%s/%sw", formatCompactWords(novelWordsDone), formatCompactWords(snap.TotalWords))
	novelBar := fmt.Sprintf("%s %s %s %3.0f%%",
		pal.progLabel.Render("Novel"),
		pal.muted.Render(fmt.Sprintf("#%d/%d·%s", sIdx+1, len(snap.Scenes), novelWordsLabel)),
		renderMiniBar(pal.progNovel, pal.progEmpty, novelRatio),
		novelRatio*pctFactor,
	)
	return []string{sceneBar, chapBar, actBar, novelBar}
}

func renderMiniBar(fillStyle, emptyStyle lipgloss.Style, ratio float64) string {
	clamped := math.Max(0, math.Min(1, ratio))
	filled := int(math.Round(clamped * progressBarCells))
	return fillStyle.Render(strings.Repeat("█", filled)) +
		emptyStyle.Render(strings.Repeat("░", progressBarCells-filled))
}

func safeRatio(num, den int) float64 {
	if den <= 0 {
		return 0
	}
	r := float64(num) / float64(den)
	if r < 0 {
		return 0
	}
	if r > 1 {
		return 1
	}
	return r
}

func formatCompactWords(words int) string {
	if words >= wordsThousandInt {
		return fmt.Sprintf("%.1fk", float64(words)/wordsThousandFloat)
	}
	return strconv.Itoa(words)
}

func shouldShowOnboardingTip(st ViewState) bool {
	return st.ShowOnboardingTip && effectiveKeymapPreset(st) == KeymapPresetModal &&
		!st.ShowFullHelp && !st.PaletteOpen && !st.AssetPreviewOpen && len(st.LeaderPrefix) == 0 &&
		st.EditMode == EditNone && st.PromptMode == PromptNone && !st.QuickReview && !st.VisualActive &&
		!st.JumpInputActive && !st.SearchInputActive && !st.BibleFilterActive
}

func isInteractivePromptFooter(st ViewState) bool {
	return (st.EditMode != EditNone && !st.DraftPaused) || st.PaletteOpen || st.AssetPreviewOpen ||
		st.PromptMode != PromptNone || st.BibleFilterActive || st.JumpInputActive || st.SearchInputActive
}

func renderFooterBar(pal studioPalette, snap *DataSnapshot, st ViewState, width int) string {
	var km studioKeyMap
	if !isInteractivePromptFooter(st) {
		km = NewKeyMapWithPreset(effectiveKeymapPreset(st), st.KeyOverrides)
	}
	mainRow := paintSurfaceRow(renderFooterContent(pal, snap, st, km, width), pal.colors.BgBar, width)

	switch {
	case len(st.LeaderPrefix) > 0 && !isInteractivePromptFooter(st):
		wk := renderWhichKeyBar(pal, km, st.LeaderPrefix, width)
		return wk + "\n" + mainRow
	case st.ShowFullHelp && !isInteractivePromptFooter(st):
		if km.Preset == KeymapPresetModal {
			return renderModalCheatsheet(pal, km, width) + "\n" + mainRow
		}
		return renderClassicFullHelp(pal, km, width) + "\n" + mainRow
	case shouldShowOnboardingTip(st):
		return renderOnboardingTipBar(pal, km, width) + "\n" + mainRow
	default:
		return mainRow
	}
}

func renderFooterContent(
	pal studioPalette,
	snap *DataSnapshot,
	st ViewState,
	km studioKeyMap,
	width int,
) string {
	modePill := renderModePill(pal, effectiveStudioMode(st))
	if st.PaletteOpen {
		left := modePill + " " + pal.muted.Render("↑/↓ or Ctrl+J/K: select  •  Enter: run  •  Esc: close")
		right := ""
		if st.StatusBanner != "" {
			right = pal.followOn.Render("● " + st.StatusBanner)
		}
		return fullWidthRow(left, right, width)
	}
	if st.AssetPreviewOpen {
		left := modePill + " " + pal.muted.Render("←/→: Cycle  •  o/Enter: Open Externally  •  Esc/q: Close")
		right := ""
		if st.StatusBanner != "" {
			right = pal.followOn.Render("● " + st.StatusBanner)
		}
		return fullWidthRow(left, right, width)
	}
	if st.EditMode != EditNone && !st.DraftPaused {
		return renderInsertFooterRow(pal, st, modePill, width)
	}
	if st.DraftPaused && st.EditorDirty {
		modePill = modePill + " " + pal.tagSlow.Render(modifiedPillText)
	}
	if row, ok := renderFooterInputPrompt(pal, st, modePill, width); ok {
		return row
	}
	right := renderFooterRight(pal, snap, st)
	if st.VisualActive && (st.View == ViewManuscript || st.View == ViewReference) && !st.ShowFullHelp {
		return renderVisualFooterRow(pal, st, modePill, right, width)
	}
	if st.QuickReview && st.View == ViewManuscript && !st.ShowFullHelp {
		left := modePill + " " + pal.sectionHdr.Render("QUICK REVIEW") + " " +
			pal.muted.Render(quickReviewFooterHint(st))
		return fullWidthRow(left, right, width)
	}
	pal.help.ShowAll = false
	pillW := lipgloss.Width(modePill) + 1
	rightW := 0
	if right != "" {
		rightW = lipgloss.Width(right) + proseGutterWidth
	}
	avail := max(minProseWidth/bibleColSplitDivisor, width-pillW-rightW)
	pal.help.SetWidth(avail)
	helpText := pal.help.View(km)
	return fullWidthRow(modePill+" "+helpText, right, width)
}

func renderInsertFooterRow(pal studioPalette, st ViewState, modePill string, width int) string {
	left := modePill + " " + pal.sectionHdr.Render("EDIT MODE: "+nonEmpty(st.EditorTitle, "Draft"))
	hintText := "Shift+arrows:sel  Ctrl+C/X/V:clip  Ctrl+Z/Y:undo  Ctrl+S:save  Esc:cancel"
	if isSceneRewriteMode(st.EditMode) || (st.EditMode == EditSceneDraft && st.EditorDirty) {
		hintText = "Shift+arrows:sel  Ctrl+C/X/V:clip  Ctrl+Z/Y:undo  Ctrl+S:save  Esc:pause"
	} else if isFormEditMode(st.EditMode) {
		hintText = "Tab/Shift+Tab: Next/Prev Field  •  ←/→: Select/Toggle  •  Ctrl+S: Save Form  •  Esc: Cancel"
	}
	if st.StatusBanner != "" {
		right := pal.followOn.Render("● " + st.StatusBanner)
		return fullWidthRow(left+"  "+pal.muted.Render(hintText), right, width)
	}
	return fullWidthRow(left, pal.muted.Render(hintText), width)
}

func renderVisualFooterRow(pal studioPalette, st ViewState, modePill, right string, width int) string {
	isRefVisual := st.View == ViewReference ||
		(st.View == ViewManuscript && isSplitLayoutActive(st, width) && st.FocusPane == PaneLeft)
	hint := "j/k:extend  y:copy  Y:scene  d/x:cut  p/P:replace  Esc/V:exit"
	if isRefVisual {
		hint = "j/k:extend  y:copy  Y:scene  Esc/V:exit"
	}
	left := modePill + " " + pal.muted.Render(hint)
	return fullWidthRow(left, right, width)
}

func renderFooterInputPrompt(
	pal studioPalette,
	st ViewState,
	modePill string,
	width int,
) (string, bool) {
	switch {
	case st.PromptMode != PromptNone:
		left := modePill + " " + nonEmpty(st.PromptView, pal.sectionHdr.Render("Input: █"))
		return fullWidthRow(left, pal.muted.Render("(Enter:submit  Esc:cancel)"), width), true
	case st.BibleFilterActive:
		prompt := nonEmpty(st.BibleFilterView, pal.sectionHdr.Render("Filter Bible: "+st.BibleFilter+"█"))
		return fullWidthRow(modePill+" "+prompt, pal.muted.Render("(Enter:apply  Esc:clear/done)"), width), true
	case st.JumpInputActive:
		prompt := nonEmpty(st.JumpInputView, pal.sectionHdr.Render("Jump to: █"))
		return fullWidthRow(
			modePill+" "+prompt,
			pal.muted.Render("(Examples: start | end | ch2 | 2.1 | #5 | act2 | p10)"),
			width,
		), true
	case st.SearchInputActive:
		prompt := nonEmpty(st.SearchInputView, pal.sectionHdr.Render("Search: "+st.SearchQuery+"█"))
		return fullWidthRow(modePill+" "+prompt, pal.muted.Render("(Enter:apply  Esc:cancel)"), width), true
	default:
		return "", false
	}
}

func renderFooterRight(pal studioPalette, snap *DataSnapshot, st ViewState) string {
	if st.StatusBanner != "" {
		return pal.followOn.Render("● " + st.StatusBanner)
	}
	if snap != nil && len(snap.Scenes) > 0 && st.View == ViewManuscript {
		sv := snap.Scenes[clampIndex(st.SceneIdx, len(snap.Scenes))]
		if len(sv.Scene.Paragraphs) > 0 {
			pPos := clampIndex(st.ParaIdx, len(sv.Scene.Paragraphs)) + 1
			return pal.muted.Render(fmt.Sprintf("¶ %d/%d", pPos, len(sv.Scene.Paragraphs)))
		}
	}
	return ""
}

func modalEditShortcut(km studioKeyMap) string {
	insertKey := km.DisplayShortcut(actionInsert)
	openKey := km.DisplayShortcut(actionOpenSelection)
	switch {
	case openKey != "" && insertKey != "" && openKey != insertKey:
		return openKey + "/" + insertKey
	case insertKey != "":
		return insertKey
	case openKey != "":
		return openKey
	default:
		return "i"
	}
}

func modalInspectHint(km studioKeyMap) string {
	bindings := km.BindingsFor(actionInspect)
	if len(bindings) == 0 {
		return ":inspect"
	}
	first := formatSequenceDisplay(strings.Fields(bindings[0]))
	if len(bindings) == 1 {
		return first
	}
	second := formatSequenceDisplay(strings.Fields(bindings[1]))
	if second == "" || second == first {
		return first
	}
	return first + " or " + second
}

func modalTabSwitchLabel(km studioKeyMap, kvSep, itemSep string) string {
	paneKey := km.DisplayShortcut(actionTogglePaneFocus)
	viewKey := km.DisplayShortcut(actionNextView)
	switch {
	case paneKey != "" && viewKey == "":
		return paneKey + kvSep + "pane"
	case paneKey != "" && paneKey == viewKey:
		return paneKey + kvSep + "pane/view"
	case paneKey != "" && viewKey != "":
		return paneKey + kvSep + "pane" + itemSep + viewKey + kvSep + "view"
	case viewKey != "":
		return viewKey + kvSep + "view"
	default:
		return ""
	}
}

func renderOnboardingTipBar(pal studioPalette, km studioKeyMap, width int) string {
	paletteKey := nonEmpty(km.DisplayShortcut(actionCommandPalette), defaultPaletteKeyLabel)
	editKey := modalEditShortcut(km)
	inspectKey := km.DisplayShortcut(actionInspect)
	helpKey := nonEmpty(km.DisplayShortcut(actionHelp), "?")
	parts := make([]string, 0, onboardingTipPartsCap)
	if leaderKey := formatKeyToken(km.LeaderKey); leaderKey != "" {
		parts = append(parts, leaderKey+" = menus")
	}
	parts = append(parts, paletteKey+" = command palette", editKey+" = edit")
	if inspectKey != "" {
		parts = append(parts, inspectKey+" = inspect")
	}
	if tabPart := modalTabSwitchLabel(km, " = ", " • "); tabPart != "" {
		parts = append(parts, tabPart)
	}
	parts = append(parts, helpKey+" = help")
	tip := "Tip: " + strings.Join(parts, " • ")
	return paintSurfaceRow(" "+pal.muted.Render(tip), pal.colors.BgSubBar, width)
}

func renderClassicFullHelp(pal studioPalette, km studioKeyMap, width int) string {
	pal.help.ShowAll = true
	if width > 0 {
		pal.help.SetWidth(max(1, width-proseGutterWidth))
	}
	return paintSurfaceBox(pal.help.View(km), pal.colors.BgSubBar, width, 0, 0, 1)
}

func renderModalCheatsheet(pal studioPalette, km studioKeyMap, width int) string {
	if width <= 0 {
		width = defaultWidth
	}
	innerW := max(1, width-proseGutterWidth)
	leaderTok := nonEmpty(km.LeaderKey, defaultLeaderKey)
	leaderLabel := formatKeyToken(leaderTok)
	helpKey := nonEmpty(km.DisplayShortcut(actionHelp), "?")
	paletteKey := nonEmpty(km.DisplayShortcut(actionCommandPalette), defaultPaletteKeyLabel)
	editKey := modalEditShortcut(km)
	cmdKey := nonEmpty(km.DisplayShortcut(actionCommand), ":")

	header := fullWidthRow(
		pal.sectionHdr.Render("MODAL CHEATSHEET"),
		pal.muted.Render(helpKey+" close  •  "+paletteKey+" palette"),
		innerW,
	)
	modeLines := buildModalCheatsheetModes(pal, km)

	var bodyLines []string
	if innerW >= cheatsheetTwoColMinWidth {
		avail := innerW - cheatsheetColGapWidth
		leftW := min(cheatsheetModeColWidth, max(cheatsheetMinModeColWidth, avail-cheatsheetMinRightColWidth))
		rightW := max(1, avail-leftW)
		leaderLines := buildModalCheatsheetLeaderGroups(pal, km, leaderTok, leaderLabel, rightW)
		bodyLines = joinCheatsheetColumns(modeLines, leaderLines, leftW, rightW)
	} else {
		leaderLines := buildModalCheatsheetLeaderGroups(pal, km, leaderTok, leaderLabel, innerW)
		bodyLines = make([]string, 0, len(modeLines)+len(leaderLines))
		bodyLines = append(bodyLines, modeLines...)
		bodyLines = append(bodyLines, leaderLines...)
	}

	movedLines := buildModalCheatsheetMovedLines(pal, leaderLabel, editKey, cmdKey, innerW)

	lines := make([]string, 0, len(bodyLines)+len(movedLines)+1)
	lines = append(lines, header)
	lines = append(lines, bodyLines...)
	lines = append(lines, movedLines...)
	return paintSurfaceBox(strings.Join(lines, "\n"), pal.colors.BgSubBar, width, 0, 0, 1)
}

func buildModalCheatsheetMovedLines(
	pal studioPalette,
	leaderLabel, insertKey, cmdKey string,
	innerW int,
) []string {
	prefix := pal.sectionHdr.Render("Moved from Classic:")
	part1 := fmt.Sprintf("e/a/c/t/l → %s l ...  •  1-5 → %s v ...", leaderLabel, leaderLabel)
	part2 := fmt.Sprintf("E → %s  •  J → %s  •  S → %s n s", insertKey, cmdKey, leaderLabel)
	single := prefix + " " + pal.muted.Render(part1+"  •  "+part2)
	if lipgloss.Width(single) <= innerW {
		return []string{single}
	}
	return []string{
		prefix + " " + pal.muted.Render(part1),
		strings.Repeat(" ", proseGutterWidth) + pal.muted.Render(part2),
	}
}

func buildModalCheatsheetModes(pal studioPalette, km studioKeyMap) []string {
	editKey := modalEditShortcut(km)
	normalParts := []string{"j/k", "]/["}
	if inspectKey := km.DisplayShortcut(actionInspect); inspectKey != "" {
		normalParts = append(normalParts, inspectKey+" inspect")
	}
	if tabDesc := modalTabSwitchLabel(km, " ", " · "); tabDesc != "" {
		normalParts = append(normalParts, tabDesc)
	}
	reviewKey := nonEmpty(km.DisplayShortcut(actionEnterReview), "v")
	cmdKey := nonEmpty(km.DisplayShortcut(actionCommand), ":")
	searchKey := nonEmpty(km.DisplayShortcut(actionSearch), "/")
	paletteKey := nonEmpty(km.DisplayShortcut(actionCommandPalette), defaultPaletteKeyLabel)
	return []string{
		pal.sectionHdr.Render("Modes"),
		formatCheatsheetModeLine(pal, ModeNormal, strings.Join(normalParts, " · ")),
		formatCheatsheetModeLine(pal, ModeInsert, editKey+" edit · o/O ¶ · Ctrl+S · Esc"),
		formatCheatsheetModeLine(pal, ModeVisual, "V range · y copy · d/x cut · p/P paste · Esc"),
		formatCheatsheetModeLine(pal, ModeReview, reviewKey+" mode · s/u/y tag · x clear"),
		formatCheatsheetModeLine(pal, ModeCommand, cmdKey+" cmd/jump · "+searchKey+" search · "+paletteKey+" palette"),
	}
}

func formatCheatsheetModeLine(pal studioPalette, mode StudioMode, desc string) string {
	label := fmt.Sprintf("%-*s", cheatsheetModeLabelWidth, mode.Label())
	return pal.cursorBar.Render(label) + " " + pal.muted.Render(desc)
}

func buildModalCheatsheetLeaderGroups(
	pal studioPalette,
	km studioKeyMap,
	leaderTok, leaderLabel string,
	colW int,
) []string {
	hdr := pal.sectionHdr.Render(leaderLabel + " Leader Groups")
	hints := km.LeaderHintsForPrefix([]string{leaderTok})
	if len(hints) == 0 {
		return []string{hdr, pal.muted.Render("No leader sequences configured")}
	}
	includeSubKeys := colW >= cheatsheetSubKeysMinWidth
	items := make([]string, 0, len(hints))
	for _, h := range hints {
		items = append(items, formatCheatsheetLeaderHint(pal, km, leaderTok, h, includeSubKeys))
	}
	packed := packCheatsheetItems(items, colW, cheatsheetLeaderRowCap)
	out := make([]string, 0, len(packed)+1)
	out = append(out, hdr)
	out = append(out, packed...)
	return out
}

func formatCheatsheetLeaderHint(
	pal studioPalette,
	km studioKeyMap,
	leaderTok string,
	h LeaderHint,
	includeSubKeys bool,
) string {
	keyLabel := pal.cursorBar.Render(formatKeyToken(h.Key))
	if !h.IsGroup {
		return keyLabel + " " + pal.prose.Render(h.Label)
	}
	base := keyLabel + " " + pal.sectionHdr.Render("+"+h.Label)
	if !includeSubKeys {
		return base
	}
	subHints := km.LeaderHintsForPrefix([]string{leaderTok, h.Key})
	if len(subHints) == 0 {
		return base
	}
	subKeys := make([]string, 0, min(len(subHints), cheatsheetMaxSubKeys))
	for i, sub := range subHints {
		if i >= cheatsheetMaxSubKeys {
			break
		}
		subKeys = append(subKeys, formatKeyToken(sub.Key))
	}
	return base + " " + pal.muted.Render("("+strings.Join(subKeys, "/")+")")
}

func packCheatsheetItems(items []string, colW, maxRows int) []string {
	gap := whichKeyItemGap
	gapW := lipgloss.Width(gap)
	rows := make([]string, 0, maxRows)
	cur := ""
	curW := 0
	for _, item := range items {
		itemW := lipgloss.Width(item)
		if cur != "" && curW+gapW+itemW > colW && len(rows)+1 < maxRows {
			rows = append(rows, cur)
			cur = item
			curW = itemW
			continue
		}
		if cur == "" {
			cur = item
			curW = itemW
		} else {
			cur += gap + item
			curW += gapW + itemW
		}
	}
	if cur != "" {
		rows = append(rows, cur)
	}
	return rows
}

func joinCheatsheetColumns(leftLines, rightLines []string, leftW, rightW int) []string {
	n := max(len(leftLines), len(rightLines))
	gap := strings.Repeat(" ", cheatsheetColGapWidth)
	rows := make([]string, 0, n)
	for i := range n {
		left := ""
		if i < len(leftLines) {
			left = ansi.Truncate(leftLines[i], leftW, "…")
		}
		leftPadded := lipgloss.PlaceHorizontal(leftW, lipgloss.Left, left)
		right := ""
		if i < len(rightLines) {
			right = ansi.Truncate(rightLines[i], rightW, "…")
		}
		rows = append(rows, leftPadded+gap+right)
	}
	return rows
}

func renderEditorCard(pal studioPalette, st ViewState, colWidth, innerHeight int) string {
	title := pal.cursorBar.Render("✎ " + nonEmpty(st.EditorTitle, "Distraction-Free Editor"))
	if st.DraftPaused && st.EditorDirty {
		title += " " + pal.tagSlow.Render(modifiedPillText)
	}
	if st.EditorBreakSummary != "" {
		title += " " + pal.layerOn.Render(st.EditorBreakSummary)
	}
	var content string
	if isFormEditMode(st.EditMode) {
		content = title + "\n" + st.EditorView
	} else {
		hintText := "Markdown · 1 blank: ¶ · 2 blanks/***: scene · 3+ blanks/# Title: ch"
		if colWidth >= ColWidth120 {
			hintText = "Markdown (**bold**, *italic*, [[id]]) · 1 blank: ¶ · " +
				"2 blanks/***: scene · 3+ blanks/# Title: chapter"
		}
		hint := pal.muted.Render(hintText)
		content = title + "\n" + hint + "\n\n" + st.EditorView
	}
	return paintSurfaceBox(content, pal.colors.BgCard, colWidth, max(1, innerHeight), 1, proseGutterWidth)
}

func renderManuscript(
	pal studioPalette,
	snap *DataSnapshot,
	st ViewState,
	width, colWidth, innerHeight int,
) string {
	if snap == nil || len(snap.Scenes) == 0 {
		return centerColumnBlock(renderEmptyProjectBlankSlateGuide(pal, colWidth), colWidth, width)
	}
	sIdx := clampIndex(st.SceneIdx, len(snap.Scenes))
	sv := snap.Scenes[sIdx]
	if st.SplitOpen {
		if leftW, rightW, ok := SplitRewriteWidths(width); ok {
			return renderSplitManuscript(pal, snap, sv, st, sIdx, leftW, rightW, innerHeight)
		}
	}
	if st.ZenMode {
		return renderZenManuscript(pal, sv, st, width, colWidth, innerHeight)
	}
	headerStr, headerLines := renderManuscriptHeader(pal, sv, st, colWidth)
	if isShowingManuscriptDraft(st) {
		return renderContextualManuscriptEditor(pal, snap, sv, st, width, colWidth, innerHeight)
	}
	epBlock, epLines := renderSceneEpigraphSection(pal, sv, colWidth)
	drawer := renderManuscriptDrawers(pal, snap, st, sIdx, colWidth)
	drawerLines := countLines(drawer)

	if len(sv.Scene.Paragraphs) == 0 {
		var sb strings.Builder
		sb.WriteString(headerStr)
		if epBlock != "" {
			sb.WriteString(epBlock)
			sb.WriteString("\n\n")
		}
		sb.WriteString(renderBlankSlateGuide(pal, sv, st, colWidth))
		if drawer != "" {
			sb.WriteByte('\n')
			sb.WriteString(drawer)
		}
		return centerColumnBlock(sb.String(), colWidth, width)
	}

	proseTotalW := width
	spineW := resolveSpineWidth(width)
	showSpine := st.SpineOpen && width >= spineSplitMinWidth
	if showSpine {
		proseTotalW = max(minProseWidth, width-spineW-proseGutterWidth)
	}
	vp, totalLines, availLines, leftPad, sideAnnotations := buildManuscriptViewport(
		pal, sv, st, proseTotalW, colWidth, innerHeight, headerLines+epLines, drawerLines,
	)
	vpView := vp.View()
	if !st.ZenMode {
		pCursor := clampIndex(st.ParaIdx, len(sv.Scene.Paragraphs))
		vpView = attachViewportScrollbar(
			pal, vpView, vp.Width()+scrollbarGutter, totalLines, vp.YOffset(), availLines,
			pCursor, len(sv.Scene.Paragraphs),
		)
	}
	var sb strings.Builder
	sb.WriteString(centerColumnBlock(strings.TrimRight(headerStr, "\n"), colWidth, proseTotalW))
	sb.WriteByte('\n')
	if epBlock != "" {
		sb.WriteString(centerColumnBlock(epBlock, colWidth, proseTotalW))
		sb.WriteString("\n\n")
	}
	if sideAnnotations {
		sb.WriteString(indentBlock(vpView, leftPad))
	} else {
		sb.WriteString(centerColumnBlock(vpView, colWidth, proseTotalW))
	}
	if totalLines > availLines {
		pCursor := clampIndex(st.ParaIdx, len(sv.Scene.Paragraphs))
		pct := math.Round(vp.ScrollPercent() * pctFactor)
		scrollLine := pal.muted.Render(fmt.Sprintf(
			"── ¶ %d/%d  •  lines %d-%d of %d (%.0f%%) ──",
			pCursor+1, len(sv.Scene.Paragraphs), vp.YOffset()+1, min(totalLines, vp.YOffset()+availLines),
			totalLines, pct,
		))
		sb.WriteByte('\n')
		sb.WriteString(centerColumnBlock(scrollLine, colWidth, proseTotalW))
	}
	if drawer != "" {
		sb.WriteByte('\n')
		sb.WriteString(centerColumnBlock(drawer, colWidth, proseTotalW))
	}
	mainCol := sb.String()
	if !showSpine {
		return mainCol
	}
	spineH := max(innerHeight, countLines(mainCol))
	spine := renderManuscriptSpine(pal, snap, st, sIdx, spineW, spineH)
	return joinHorizontalPanels(pal, spine, mainCol)
}

func renderSplitManuscript(
	pal studioPalette,
	snap *DataSnapshot,
	sv SceneViewData,
	st ViewState,
	sIdx, leftW, rightW, innerHeight int,
) string {
	leftPane, _, _, _ := renderReferencePane(
		pal, snap, refOptsFromState(snap, st, st.FocusPane == PaneLeft), leftW, innerHeight,
	)
	rightPane := renderSplitRightPane(pal, snap, sv, st, sIdx, rightW, innerHeight)
	gutter := renderSplitGutter(pal, innerHeight)
	return lipgloss.JoinHorizontal(lipgloss.Top, leftPane, gutter, rightPane)
}

func renderSplitGutter(pal studioPalette, height int) string {
	if height <= 0 {
		return ""
	}
	row := paintSurfaceRow("", pal.colors.BgCanvas, splitGutterWidth)
	rows := make([]string, height)
	for i := range rows {
		rows[i] = row
	}
	return strings.Join(rows, "\n")
}

func renderSplitRightHeader(pal studioPalette, sv SceneViewData, st ViewState, width int) string {
	pill := pal.layerOff.Render("○ LIVE")
	if st.FocusPane == PaneRight {
		pill = pal.brand.Render("◉ LIVE")
	}
	leftParts := []string{pill}
	if st.EditorDirty {
		leftParts = append(leftParts, pal.tagSlow.Render(modifiedPillText))
	}
	left := strings.Join(leftParts, " ")
	sceneLbl := fmt.Sprintf("Ch %d.%d", sv.ChapterNum, sv.Scene.SceneInChap)
	if title := strings.TrimSpace(sv.Scene.Title); title != "" {
		sceneLbl += " · " + title
	}
	right := ""
	if availRight := width - lipgloss.Width(left) - 1; availRight > 0 {
		right = pal.muted.Render(ansi.Truncate(sceneLbl, availRight, "…"))
	}
	row := fullWidthRow(left, right, width)
	return paintSurfaceRow(row, pal.colors.BgBar, width)
}

func renderSplitRightPane(
	pal studioPalette,
	snap *DataSnapshot,
	sv SceneViewData,
	st ViewState,
	sIdx, rightW, innerHeight int,
) string {
	headerRow := renderSplitRightHeader(pal, sv, st, rightW)
	rightBodyH := max(1, innerHeight-1)
	rightColW := resolveColumnWidth(rightW, st.ColumnWidth)

	var bodyContent string
	if isShowingManuscriptDraft(st) {
		bodyContent = renderSplitRightEditor(pal, sv, st, rightW, rightColW, rightBodyH)
	} else {
		bodyContent = renderSplitRightProse(pal, snap, sv, st, sIdx, rightW, rightColW, rightBodyH)
	}
	return headerRow + "\n" + normalizeBlockGeometry(bodyContent, rightW, rightBodyH)
}

func renderSplitRightEditor(
	pal studioPalette,
	sv SceneViewData,
	st ViewState,
	rightW, rightColW, rightBodyH int,
) string {
	if st.ZenMode {
		return centerColumnBlock(renderEditorCard(pal, st, rightColW, rightBodyH), rightColW, rightW)
	}
	headerStr, headerLines := renderManuscriptHeader(pal, sv, st, rightColW)
	availH := max(1, rightBodyH-headerLines)

	var parts []string
	parts = append(parts, centerColumnBlock(strings.TrimRight(headerStr, "\n"), rightColW, rightW))

	pIdx := clampIndex(st.ParaIdx, len(sv.Scene.Paragraphs))
	showContext := st.EditMode == EditParagraph && rightBodyH >= minEditorContextLines && len(sv.Scene.Paragraphs) > 0
	var prevLine, nextLine string
	if showContext && pIdx > 0 {
		prevTxt := truncateRunes(sv.Scene.Paragraphs[pIdx-1].PlainText, rightColW*bibleColSplitDivisor)
		prevLine = pal.muted.Width(rightColW).Render(fmt.Sprintf("  %d  %s", pIdx, prevTxt))
	}
	if showContext && pIdx+1 < len(sv.Scene.Paragraphs) {
		nextTxt := truncateRunes(sv.Scene.Paragraphs[pIdx+1].PlainText, rightColW*bibleColSplitDivisor)
		nextLine = pal.muted.Width(rightColW).Render(fmt.Sprintf("  %d  %s", pIdx+actTwoID, nextTxt))
	}

	edH := max(1, availH-countLines(prevLine)-countLines(nextLine))
	if prevLine != "" {
		parts = append(parts, centerColumnBlock(prevLine, rightColW, rightW))
	}
	parts = append(parts, centerColumnBlock(renderEditorCard(pal, st, rightColW, edH), rightColW, rightW))
	if nextLine != "" {
		parts = append(parts, centerColumnBlock(nextLine, rightColW, rightW))
	}
	return strings.Join(parts, "\n")
}

type splitRightLayout struct {
	headerStr       string
	epBlock         string
	headerLines     int
	drawer          string
	vp              viewport.Model
	totalLines      int
	availLines      int
	leftPad         int
	sideAnnotations bool
	spans           []paraLineSpan
}

func buildSplitManuscriptViewport(
	pal studioPalette,
	snap *DataSnapshot,
	sv SceneViewData,
	st ViewState,
	sIdx, rightW, rightColW, rightBodyH int,
) splitRightLayout {
	var headerStr, drawer string
	var headerLines, drawerLines int
	if !st.ZenMode {
		headerStr, headerLines = renderManuscriptHeader(pal, sv, st, rightColW)
		drawer = renderManuscriptDrawers(pal, snap, st, sIdx, rightColW)
		drawerLines = countLines(drawer)
	}
	epBlock, epLines := renderSceneEpigraphSection(pal, sv, rightColW)
	headerLines += epLines
	// Reserve +1 line for the scroll indicator row when prose overflows.
	if drawerLines > 0 && headerLines+minProseViewportLines+1+drawerLines > rightBodyH {
		drawer = ""
		drawerLines = 0
	}
	leftPad, rightMargin, sideAnnotations := splitRightMarginLayout(rightW, rightColW, st)
	vp, totalLines, availLines, spans := buildManuscriptViewportWithLayout(
		pal, sv, st, rightColW, rightBodyH, headerLines, drawerLines, rightMargin, sideAnnotations,
	)
	return splitRightLayout{
		headerStr:       headerStr,
		epBlock:         epBlock,
		headerLines:     headerLines,
		drawer:          drawer,
		vp:              vp,
		totalLines:      totalLines,
		availLines:      availLines,
		leftPad:         leftPad,
		sideAnnotations: sideAnnotations,
		spans:           spans,
	}
}

func renderSplitRightProse(
	pal studioPalette,
	snap *DataSnapshot,
	sv SceneViewData,
	st ViewState,
	sIdx, rightW, rightColW, rightBodyH int,
) string {
	if len(sv.Scene.Paragraphs) == 0 {
		var headerStr, drawer string
		var headerLines int
		if !st.ZenMode {
			headerStr, headerLines = renderManuscriptHeader(pal, sv, st, rightColW)
			drawer = renderManuscriptDrawers(pal, snap, st, sIdx, rightColW)
			if countLines(drawer) > 0 && headerLines+minProseViewportLines+1+countLines(drawer) > rightBodyH {
				drawer = ""
			}
		}
		var sb strings.Builder
		sb.WriteString(headerStr)
		sb.WriteString(pal.muted.Width(rightColW).Render(emptyScenePrompt(st)))
		if drawer != "" {
			sb.WriteByte('\n')
			sb.WriteString(drawer)
		}
		return centerColumnBlock(sb.String(), rightColW, rightW)
	}

	lay := buildSplitManuscriptViewport(pal, snap, sv, st, sIdx, rightW, rightColW, rightBodyH)
	pCursor := clampIndex(st.ParaIdx, len(sv.Scene.Paragraphs))
	vpView := lay.vp.View()
	if !st.ZenMode {
		vpView = attachViewportScrollbar(
			pal, vpView, lay.vp.Width()+scrollbarGutter, lay.totalLines, lay.vp.YOffset(), lay.availLines,
			pCursor, len(sv.Scene.Paragraphs),
		)
	}

	alignCol := func(block string) string {
		if lay.sideAnnotations {
			return indentBlock(block, lay.leftPad)
		}
		return centerColumnBlock(block, rightColW, rightW)
	}

	var sb strings.Builder
	if lay.headerStr != "" {
		sb.WriteString(alignCol(strings.TrimRight(lay.headerStr, "\n")))
		sb.WriteByte('\n')
	}
	if lay.epBlock != "" {
		sb.WriteString(alignCol(lay.epBlock))
		sb.WriteString("\n\n")
	}
	if lay.sideAnnotations {
		sb.WriteString(indentBlock(vpView, lay.leftPad))
	} else {
		sb.WriteString(centerColumnBlock(vpView, rightColW, rightW))
	}
	if !st.ZenMode && lay.totalLines > lay.availLines {
		pct := math.Round(lay.vp.ScrollPercent() * pctFactor)
		scrollLine := pal.muted.Render(fmt.Sprintf(
			"── ¶ %d/%d  •  lines %d-%d of %d (%.0f%%) ──",
			pCursor+1, len(sv.Scene.Paragraphs), lay.vp.YOffset()+1,
			min(lay.totalLines, lay.vp.YOffset()+lay.availLines),
			lay.totalLines, pct,
		))
		sb.WriteByte('\n')
		sb.WriteString(alignCol(scrollLine))
	}
	if lay.drawer != "" {
		sb.WriteByte('\n')
		sb.WriteString(alignCol(lay.drawer))
	}
	return sb.String()
}

func splitRightMarginLayout(rightW, colWidth int, st ViewState) (int, int, bool) {
	if rightW <= colWidth+1 {
		return 0, 0, false
	}
	slack := rightW - colWidth
	showSide := showTagsInState(st) || showCommentsInState(st) ||
		(!st.ZenMode && HasLayer(st.Layers, LayerAttribution))
	minNeeded := minSideTagMargin + proseGutterWidth + scrollbarGutter
	if !showSide || slack < minNeeded {
		return 0, 0, false
	}
	leftPad := slack / bibleColSplitDivisor
	rightMargin := slack - leftPad
	if rightMargin < minNeeded {
		rightMargin = minNeeded
		leftPad = slack - rightMargin
	}
	return leftPad, rightMargin, true
}

func normalizeBlockGeometry(block string, width, height int) string {
	if width <= 0 {
		width = 1
	}
	if height <= 0 {
		height = 1
	}
	var rawLines []string
	if block != "" {
		rawLines = strings.Split(block, "\n")
	}
	out := make([]string, height)
	blank := strings.Repeat(" ", width)
	for i := range height {
		if i >= len(rawLines) {
			out[i] = blank
			continue
		}
		line := rawLines[i]
		if lipgloss.Width(line) > width {
			line = ansi.Truncate(line, width, "…")
		}
		if pad := width - lipgloss.Width(line); pad > 0 {
			line += strings.Repeat(" ", pad)
		}
		out[i] = line
	}
	return strings.Join(out, "\n")
}

func renderZenManuscript(
	pal studioPalette,
	sv SceneViewData,
	st ViewState,
	width, colWidth, innerHeight int,
) string {
	if isShowingManuscriptDraft(st) {
		return centerColumnBlock(renderEditorCard(pal, st, colWidth, innerHeight), colWidth, width)
	}
	epBlock, epLines := renderSceneEpigraphSection(pal, sv, colWidth)
	if len(sv.Scene.Paragraphs) == 0 {
		var sb strings.Builder
		if epBlock != "" {
			sb.WriteString(epBlock)
			sb.WriteString("\n\n")
		}
		sb.WriteString(renderBlankSlateGuide(pal, sv, st, colWidth))
		return centerColumnBlock(sb.String(), colWidth, width)
	}
	vp, _, _, leftPad, sideAnnotations := buildManuscriptViewport(pal, sv, st, width, colWidth, innerHeight, epLines, 0)
	var body string
	if sideAnnotations {
		body = indentBlock(vp.View(), leftPad)
	} else {
		body = centerColumnBlock(vp.View(), colWidth, width)
	}
	if epBlock == "" {
		return body
	}
	return centerColumnBlock(epBlock, colWidth, width) + "\n\n" + body
}

func indentBlock(block string, spaces int) string {
	if spaces <= 0 || block == "" {
		return block
	}
	pad := strings.Repeat(" ", spaces)
	lines := strings.Split(block, "\n")
	for i, line := range lines {
		lines[i] = pad + line
	}
	return strings.Join(lines, "\n")
}

func renderManuscriptHeader(
	pal studioPalette,
	sv SceneViewData,
	st ViewState,
	colWidth int,
) (string, int) {
	sceneTitle := sv.Scene.Title
	if sceneTitle == "" {
		sceneTitle = sv.Scene.ID
	}
	line1 := pal.sectionHdr.Render(fmt.Sprintf(
		"Chapter %d: %s  •  Scene %d.%d (#%d %s)  •  %dw",
		sv.ChapterNum, sv.ChapterTitle, sv.ChapterNum, sv.Scene.SceneInChap, sv.Scene.GlobalNum,
		sceneTitle, sv.Scene.WordCount,
	))
	if st.DraftPaused && st.EditorDirty && !isSplitLayoutActive(st, st.Width) {
		line1 += " " + pal.tagSlow.Render(modifiedPillText)
	}
	var lines []string
	lines = append(lines, line1)
	if sv.Sheet.POV != "" || sv.Sheet.Status != "" || sv.BeatID != "" {
		lines = append(lines, pal.muted.Render(fmt.Sprintf(
			"POV: %s  |  Status: %s  |  Beat: %s  |  %s",
			nonEmpty(sv.Sheet.POV, "-"),
			nonEmpty(string(sv.Sheet.Status), "draft"),
			nonEmpty(sv.BeatID, "unplaced"),
			sv.ActName,
		)))
	}
	if HasLayer(st.Layers, LayerAttribution) {
		lines = append(lines, renderAttrSceneBanner(pal, sv.AttrSummary))
	}
	if HasLayer(st.Layers, LayerTags) || st.QuickReview {
		if reviewBanner := renderSceneReviewBanner(pal, sv, st); reviewBanner != "" {
			lines = append(lines, reviewBanner)
		}
	}
	card := paintSurfaceBox(strings.Join(lines, "\n"), pal.colors.BgCard, colWidth, 0, 1, proseGutterWidth)
	return card + "\n", countLines(card)
}

func renderSceneReviewBanner(pal studioPalette, sv SceneViewData, st ViewState) string {
	counts := sceneReviewTagCounts(sv)
	total := counts[core.ReviewTagSlow] + counts[core.ReviewTagConfusing] + counts[core.ReviewTagClunky]
	if !st.QuickReview && total == 0 {
		return ""
	}
	var parts []string
	for _, tag := range []core.ReviewTag{core.ReviewTagSlow, core.ReviewTagConfusing, core.ReviewTagClunky} {
		if n := counts[tag]; n > 0 {
			parts = append(parts, fmt.Sprintf("%d %s", n, tag))
		}
	}
	summary := "none yet"
	if len(parts) > 0 {
		summary = strings.Join(parts, " • ")
	}
	prefix := "Review Tags: "
	if st.QuickReview {
		prefix = "Quick Review [ON]: "
	}
	navHint := "  (v:toggle • ,/.:jump)"
	if isModalPreset(st) {
		if st.QuickReview {
			navHint = "  (v:toggle • n/p:jump)"
		} else {
			navHint = "  (v:toggle • Space c n/p:jump)"
		}
	}
	return pal.muted.Render(prefix + summary + navHint)
}

func sceneReviewTagCounts(sv SceneViewData) map[core.ReviewTag]int {
	out := make(map[core.ReviewTag]int)
	for _, p := range sv.Scene.Paragraphs {
		for _, tag := range ParagraphReviewTags(sv, p.Index) {
			out[tag]++
		}
	}
	return out
}

func showTagsInState(st ViewState) bool {
	hasTagLayer := HasLayer(st.Layers, LayerTags) || (len(st.Layers) == 0 && st.QuickReview)
	if st.ZenMode {
		return st.QuickReview && hasTagLayer
	}
	return hasTagLayer
}

func showCommentsInState(st ViewState) bool {
	if st.QuickReview {
		return true
	}
	if st.ZenMode {
		return false
	}
	return HasLayer(st.Layers, LayerComments)
}

func manuscriptMarginLayout(width, colWidth int, st ViewState) (int, int, bool) {
	if width <= colWidth+1 {
		return 0, 0, false
	}
	leftPad := (width - colWidth) / bibleColSplitDivisor
	rightMargin := max(0, width-leftPad-colWidth)
	showSide := showTagsInState(st) || showCommentsInState(st) ||
		(!st.ZenMode && HasLayer(st.Layers, LayerAttribution))
	return leftPad, rightMargin, showSide && rightMargin >= minSideTagMargin
}

func buildManuscriptViewport(
	pal studioPalette,
	sv SceneViewData,
	st ViewState,
	width, colWidth, innerHeight, headerLines, drawerLines int,
) (viewport.Model, int, int, int, bool) {
	vp, totalLines, availLines, leftPad, sideAnnotations, _ := buildManuscriptViewportWithSpans(
		pal, sv, st, width, colWidth, innerHeight, headerLines, drawerLines,
	)
	return vp, totalLines, availLines, leftPad, sideAnnotations
}

func buildManuscriptViewportWithSpans(
	pal studioPalette,
	sv SceneViewData,
	st ViewState,
	width, colWidth, innerHeight, headerLines, drawerLines int,
) (viewport.Model, int, int, int, bool, []paraLineSpan) {
	leftPad, rightMargin, sideAnnotations := manuscriptMarginLayout(width, colWidth, st)
	vp, totalLines, availLines, spans := buildManuscriptViewportWithLayout(
		pal, sv, st, colWidth, innerHeight, headerLines, drawerLines, rightMargin, sideAnnotations,
	)
	return vp, totalLines, availLines, leftPad, sideAnnotations, spans
}

func manuscriptProseWidth(colWidth int, zenMode, sideAnnotations bool) int {
	proseWidth := max(minProseWidth-proseGutterWidth, colWidth-proseGutterWidth)
	if !zenMode && !sideAnnotations {
		proseWidth = max(minProseWidth-proseGutterWidth-scrollbarGutter, proseWidth-scrollbarGutter)
	}
	return proseWidth
}

func buildManuscriptViewportWithLayout(
	pal studioPalette,
	sv SceneViewData,
	st ViewState,
	colWidth, innerHeight, headerLines, drawerLines, rightMargin int,
	sideAnnotations bool,
) (viewport.Model, int, int, []paraLineSpan) {
	proseWidth := manuscriptProseWidth(colWidth, st.ZenMode, sideAnnotations)
	allLines, activeStart, activeEnd, spans := buildManuscriptProseLines(
		pal, sv, st, proseWidth, colWidth, rightMargin, sideAnnotations,
	)
	availLines := max(minProseViewportLines, innerHeight-headerLines-drawerLines)
	if !st.ZenMode && len(allLines) > availLines {
		availLines = max(minProseViewportLines, innerHeight-headerLines-drawerLines-1)
	}

	vpWidth := colWidth
	if sideAnnotations {
		vpWidth = colWidth + rightMargin
	}
	if !st.ZenMode {
		vpWidth = max(1, vpWidth-scrollbarGutter)
	}
	vp := viewport.New(
		viewport.WithWidth(vpWidth),
		viewport.WithHeight(availLines),
	)
	vp.SoftWrap = false
	vp.FillHeight = false
	allLines = highlightCanvasSelectionLines(
		pal, allLines, 0, proseGutterWidth, proseWidth, st.CanvasSel, canvasSurfaceManuscript,
	)
	vp.SetContentLines(allLines)

	yOffset := clampRange(st.ScrollOffset, 0, max(0, len(allLines)-availLines))
	if !st.ManualScroll {
		yOffset = centeredManuscriptOffset(activeStart, activeEnd, availLines, len(allLines))
	}
	vp.SetYOffset(yOffset)
	return vp, len(allLines), availLines, spans
}

func centeredManuscriptOffset(activeStart, activeEnd, availLines, totalLines int) int {
	if totalLines <= availLines || availLines <= 0 {
		return 0
	}
	maxOffset := totalLines - availLines
	if activeEnd-activeStart >= availLines {
		return clampRange(activeStart, 0, maxOffset)
	}
	activeMid := activeStart + (activeEnd-activeStart)/bibleColSplitDivisor
	ideal := activeMid - availLines/bibleColSplitDivisor
	return clampRange(ideal, 0, maxOffset)
}

func renderManuscriptDrawers(pal studioPalette, snap *DataSnapshot, st ViewState, sIdx, colWidth int) string {
	sv := snap.Scenes[sIdx]
	var sections []string
	if HasLayer(st.Layers, LayerEntities) {
		pCursor := 0
		if len(sv.Scene.Paragraphs) > 0 {
			pCursor = clampIndex(st.ParaIdx, len(sv.Scene.Paragraphs))
		}
		if ent := strings.TrimRight(renderEntityDrawer(pal, snap, st, sIdx, pCursor, colWidth), "\n"); ent != "" {
			sections = append(sections, ent)
		}
	}
	if HasLayer(st.Layers, LayerComments) {
		if cmt := strings.TrimRight(renderUnanchoredSceneComments(pal, sv, colWidth), "\n"); cmt != "" {
			sections = append(sections, cmt)
		}
	}
	if HasLayer(st.Layers, LayerLint) {
		snap.EnsureLint(sIdx)
		if lnt := strings.TrimRight(renderLintDrawer(pal, snap.Scenes[sIdx], colWidth), "\n"); lnt != "" {
			sections = append(sections, lnt)
		}
	}
	return strings.Join(sections, "\n")
}

func buildManuscriptProseLines(
	pal studioPalette,
	sv SceneViewData,
	st ViewState,
	proseWidth, colWidth, rightMargin int,
	sideAnnotations bool,
) ([]string, int, int, []paraLineSpan) {
	if len(sv.Scene.Paragraphs) == 0 {
		return nil, 0, 0, nil
	}
	pCursor := clampIndex(st.ParaIdx, len(sv.Scene.Paragraphs))
	selStart, selEnd, hasSel := visualSelectionRange(st, false, len(sv.Scene.Paragraphs))
	if hasSel && isSplitLayoutActive(st, st.Width) && st.FocusPane == PaneLeft {
		hasSel = false
	}
	var allLines []string
	spans := make([]paraLineSpan, 0, len(sv.Scene.Paragraphs))
	activeStart, activeEnd := 0, 0
	for i, p := range sv.Scene.Paragraphs {
		active := i == pCursor
		selected := hasSel && i >= selStart && i <= selEnd
		block := strings.TrimRight(
			renderManuscriptPara(pal, sv, p, active, selected, st, proseWidth, sideAnnotations), "\n",
		)
		pLines := strings.Split(block, "\n")
		if sideAnnotations {
			pLines = attachSideMarginAnnotations(pal, sv, p, st, pLines, colWidth, rightMargin)
		}
		startLine := len(allLines)
		endLine := startLine + len(pLines)
		spans = append(spans, paraLineSpan{
			ParaIdx:   i,
			StartLine: startLine,
			EndLine:   endLine,
		})
		if active {
			activeStart = startLine
			activeEnd = endLine
		}
		allLines = append(allLines, pLines...)
		if i < len(sv.Scene.Paragraphs)-1 {
			allLines = append(allLines, "")
		}
	}
	return allLines, activeStart, activeEnd, spans
}

func attachSideMarginAnnotations(
	pal studioPalette,
	sv SceneViewData,
	p core.Paragraph,
	st ViewState,
	pLines []string,
	colWidth, rightMargin int,
) []string {
	marginAvail := rightMargin - proseGutterWidth
	if !st.ZenMode {
		marginAvail -= scrollbarGutter
	}
	if marginAvail <= 0 || len(pLines) == 0 {
		return pLines
	}
	sideLines := collectSideMarginLines(pal, sv, p, st, marginAvail)
	if len(sideLines) == 0 {
		return pLines
	}
	for len(pLines) < len(sideLines) {
		pLines = append(pLines, "")
	}
	for i, sLine := range sideLines {
		pLines[i] = padRightCols(pLines[i], colWidth) + "  " + sLine
	}
	return pLines
}

func collectSideMarginLines(
	pal studioPalette,
	sv SceneViewData,
	p core.Paragraph,
	st ViewState,
	marginAvail int,
) []string {
	var sideLines []string
	if showTagsInState(st) {
		sideLines = append(sideLines, renderSideTagLines(pal, sv, p.Index, marginAvail)...)
	}
	if !st.ZenMode && HasLayer(st.Layers, LayerAttribution) {
		sideLines = append(sideLines, renderSideAttributionLines(pal, p.PlainText, sv.AttrSentences, marginAvail)...)
	}
	if showCommentsInState(st) {
		sideLines = append(sideLines, renderSideCommentLines(pal, sv.Comments, p.Index, p.PlainText, marginAvail)...)
	}
	if !st.ZenMode && HasLayer(st.Layers, LayerLint) {
		sideLines = append(sideLines, renderSideCommentLines(pal, sv.LintIssues, p.Index, p.PlainText, marginAvail)...)
	}
	return sideLines
}

func renderSideTagLines(pal studioPalette, sv SceneViewData, paraIdx, marginAvail int) []string {
	tags := ParagraphReviewTags(sv, paraIdx)
	if len(tags) == 0 {
		return nil
	}
	pills := make([]string, len(tags))
	for i, t := range tags {
		pills[i] = renderReviewTagPill(pal, t)
	}
	joined := strings.Join(pills, " ")
	if lipgloss.Width(joined) <= marginAvail {
		return []string{joined}
	}
	out := make([]string, len(pills))
	for i, pill := range pills {
		out[i] = ansi.Truncate(pill, marginAvail, "")
	}
	return out
}

func padRightCols(line string, width int) string {
	w := lipgloss.Width(line)
	if w >= width {
		return line
	}
	return line + strings.Repeat(" ", width-w)
}

func renderReviewTagPill(pal studioPalette, tag core.ReviewTag) string {
	switch tag {
	case core.ReviewTagSlow:
		return pal.tagSlow.Render(string(tag))
	case core.ReviewTagConfusing:
		return pal.tagConfusing.Render(string(tag))
	case core.ReviewTagClunky:
		return pal.tagClunky.Render(string(tag))
	default:
		return pal.comment.Render("[" + string(tag) + "]")
	}
}

// ComputeManuscriptScrollOffset returns the viewport YOffset keeping the active paragraph vertically centered.
func ComputeManuscriptScrollOffset(snap *DataSnapshot, st ViewState) int {
	if snap == nil || len(snap.Scenes) == 0 {
		return 0
	}
	pal, width, colWidth, innerHeight := measureInnerHeight(snap, st)

	sIdx := clampIndex(st.SceneIdx, len(snap.Scenes))
	sv := snap.Scenes[sIdx]
	if len(sv.Scene.Paragraphs) == 0 {
		return 0
	}
	st.ManualScroll = false
	if st.SplitOpen {
		if _, rightW, ok := SplitRewriteWidths(width); ok {
			rightColW := resolveColumnWidth(rightW, st.ColumnWidth)
			rightBodyH := max(1, innerHeight-1)
			lay := buildSplitManuscriptViewport(pal, snap, sv, st, sIdx, rightW, rightColW, rightBodyH)
			return lay.vp.YOffset()
		}
	}
	var headerLines, drawerLines int
	if !st.ZenMode {
		_, headerLines = renderManuscriptHeader(pal, sv, st, colWidth)
		drawerLines = countLines(renderManuscriptDrawers(pal, snap, st, sIdx, colWidth))
	}
	_, epLines := renderSceneEpigraphSection(pal, sv, colWidth)
	headerLines += epLines
	vp, _, _, _, _ := buildManuscriptViewport(
		pal, sv, st, width, colWidth, innerHeight, headerLines, drawerLines,
	)
	return vp.YOffset()
}

func countLines(s string) int {
	if s == "" {
		return 0
	}
	return strings.Count(s, "\n") + 1
}

func renderManuscriptPara(
	pal studioPalette,
	sv SceneViewData,
	p core.Paragraph,
	active bool,
	selected bool,
	st ViewState,
	proseWidth int,
	sideAnnotations bool,
) string {
	var mentions []linker.Mention
	if !st.ZenMode && HasLayer(st.Layers, LayerEntities) {
		mentions = sv.MentionsByPara[p.Index]
	}
	highlight := ""
	if !st.ZenMode {
		highlight = st.HighlightText
	}
	pLines := renderProseParagraphBlock(pal, proseBlockOpts{
		Paragraph:     p,
		Active:        active,
		Selected:      selected,
		ProseWidth:    proseWidth,
		Mentions:      mentions,
		HighlightText: highlight,
	})
	var sb strings.Builder
	sb.WriteString(strings.Join(pLines, "\n"))
	sb.WriteByte('\n')

	if sideAnnotations {
		return sb.String()
	}
	if showTagsInState(st) {
		if tags := ParagraphReviewTags(sv, p.Index); len(tags) > 0 {
			pills := make([]string, len(tags))
			for i, t := range tags {
				pills[i] = renderReviewTagPill(pal, t)
			}
			sb.WriteString("  " + strings.Join(pills, " ") + "\n")
		}
	}
	if showCommentsInState(st) {
		for _, c := range commentsForPara(sv.Comments, p.Index, p.PlainText) {
			sb.WriteString("  " + renderCommentLine(pal, c) + "\n")
		}
	}
	if st.ZenMode {
		return sb.String()
	}
	if HasLayer(st.Layers, LayerAttribution) {
		if badgeLine := renderParaAttributionLine(pal, p.PlainText, sv.AttrSentences); badgeLine != "" {
			sb.WriteString("  " + badgeLine + "\n")
		}
	}
	if HasLayer(st.Layers, LayerLint) {
		for _, c := range commentsForPara(sv.LintIssues, p.Index, p.PlainText) {
			sb.WriteString("  " + renderCommentLine(pal, c) + "\n")
		}
	}
	return sb.String()
}

func renderAttrSceneBanner(pal studioPalette, sum attribution.UnitSummary) string {
	if sum.TotalWords == 0 {
		return pal.muted.Render("Attribution: no classified words yet")
	}
	humanPct := float64(sum.HumanWords) * pctFactor / float64(sum.TotalWords)
	editedPct := float64(sum.HumanEditedAIWords) * pctFactor / float64(sum.TotalWords)
	aiPct := float64(sum.AIWords) * pctFactor / float64(sum.TotalWords)
	banner := fmt.Sprintf("Attribution: Human %.0f%% (%dw) | Edited-AI %.0f%% (%dw) | AI %.0f%% (%dw)",
		humanPct, sum.HumanWords, editedPct, sum.HumanEditedAIWords, aiPct, sum.AIWords)
	if len(sum.Contributors) > 0 {
		banner += "  •  Authors: " + strings.Join(sum.Contributors, ", ")
	}
	return pal.muted.Render(banner)
}

func uniqueParaSentences(
	paraPlain string,
	sentences []attribution.SentenceResult,
) []attribution.SentenceResult {
	if len(sentences) == 0 || strings.TrimSpace(paraPlain) == "" {
		return nil
	}
	var out []attribution.SentenceResult
	seen := make(map[string]bool)
	for _, s := range sentences {
		if s.Text == "" || !strings.Contains(paraPlain, s.Text) {
			continue
		}
		key := fmt.Sprintf("%s:%s", s.Class, s.Author)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, s)
	}
	return out
}

func renderAttrBadgeSpec(pal studioPalette, s attribution.SentenceResult) (string, lipgloss.Style, bool) {
	switch s.Class {
	case attribution.ClassHuman:
		return fmt.Sprintf("[H:%s]", s.Author), pal.attrHuman, true
	case attribution.ClassHumanEditedAI:
		return fmt.Sprintf("[H+AI:%s]", s.Author), pal.attrEdited, true
	case attribution.ClassAI:
		return fmt.Sprintf("[AI:%s]", s.Author), pal.attrAI, true
	default:
		return "", lipgloss.Style{}, false
	}
}

func renderParaAttributionLine(
	pal studioPalette,
	paraPlain string,
	sentences []attribution.SentenceResult,
) string {
	var badges []string
	for _, s := range uniqueParaSentences(paraPlain, sentences) {
		prefix, style, ok := renderAttrBadgeSpec(pal, s)
		if !ok {
			continue
		}
		preview := truncateRunes(s.Text, attrPreviewMaxChars)
		badges = append(badges, style.Render(fmt.Sprintf("%s %q", prefix, preview)))
	}
	return strings.Join(badges, "  ")
}

func renderSideAttributionLines(
	pal studioPalette,
	paraPlain string,
	sentences []attribution.SentenceResult,
	marginAvail int,
) []string {
	var out []string
	for _, s := range uniqueParaSentences(paraPlain, sentences) {
		prefix, style, ok := renderAttrBadgeSpec(pal, s)
		if !ok {
			continue
		}
		availPreview := marginAvail - lipgloss.Width(prefix) - sideAttrQuotePad
		if availPreview >= minSideAttrPreview {
			out = append(out, style.Render(fmt.Sprintf("%s %q", prefix, truncateRunes(s.Text, availPreview))))
			continue
		}
		out = append(out, style.Render(truncateRunes(prefix, marginAvail)))
	}
	return out
}

func applyEntityHighlights(pal studioPalette, plain string, mentions []linker.Mention) string {
	if len(mentions) == 0 {
		return plain
	}
	sorted := slices.Clone(mentions)
	slices.SortFunc(sorted, func(a, b linker.Mention) int {
		return a.StartByte - b.StartByte
	})
	var sb strings.Builder
	cursor := 0
	for _, m := range sorted {
		if m.StartByte < cursor || m.EndByte > len(plain) || m.StartByte >= m.EndByte {
			continue
		}
		sb.WriteString(plain[cursor:m.StartByte])
		surface := plain[m.StartByte:m.EndByte]
		sb.WriteString(styleMentionSurface(pal, surface, m.NoteType, false, false))
		cursor = m.EndByte
	}
	if cursor < len(plain) {
		sb.WriteString(plain[cursor:])
	}
	return sb.String()
}

type inlineStyleSpan struct {
	text   string
	bold   bool
	italic bool
}

func renderStyledParagraphText(
	pal studioPalette,
	baseStyle lipgloss.Style,
	p core.Paragraph,
	mentions []linker.Mention,
) string {
	if !strings.ContainsAny(p.HTML, "<>") {
		return applyEntityHighlights(pal, p.PlainText, mentions)
	}
	spans, combinedLen := collectInlineSpans(p.HTML)
	if combinedLen != len(p.PlainText) || len(spans) == 0 {
		return applyEntityHighlights(pal, p.PlainText, mentions)
	}
	sorted := slices.Clone(mentions)
	slices.SortFunc(sorted, func(a, b linker.Mention) int {
		return a.StartByte - b.StartByte
	})

	var sb strings.Builder
	offset := 0
	for _, sp := range spans {
		segEnd := offset + len(sp.text)
		writeStyledSpanSegment(&sb, pal, baseStyle, sp, offset, segEnd, sorted)
		offset = segEnd
	}
	return sb.String()
}

func collectInlineSpans(rawHTML string) ([]inlineStyleSpan, int) {
	root, err := xhtml.Parse(strings.NewReader("<div>" + rawHTML + "</div>"))
	if err != nil {
		return nil, 0
	}
	var rawSpans []inlineStyleSpan
	var walk func(n *xhtml.Node, bold, italic bool)
	walk = func(n *xhtml.Node, bold, italic bool) {
		if n.Type == xhtml.TextNode {
			if n.Data != "" {
				rawSpans = append(rawSpans, inlineStyleSpan{text: n.Data, bold: bold, italic: italic})
			}
			return
		}
		b, it := bold, italic
		if n.Type == xhtml.ElementNode {
			switch n.Data {
			case "br":
				rawSpans = append(rawSpans, inlineStyleSpan{text: "\n", bold: bold, italic: italic})
				return
			case "strong", "b":
				b = true
			case "em", "i":
				it = true
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c, b, it)
		}
	}
	walk(root, false, false)

	var totalLen int
	for _, sp := range rawSpans {
		totalLen += len(sp.text)
	}
	return rawSpans, totalLen
}

func writeStyledSpanSegment(
	sb *strings.Builder,
	pal studioPalette,
	baseStyle lipgloss.Style,
	sp inlineStyleSpan,
	segStart, segEnd int,
	mentions []linker.Mention,
) {
	cursor := segStart
	for _, m := range mentions {
		if m.EndByte <= cursor || m.StartByte >= segEnd {
			continue
		}
		ovStart := max(cursor, m.StartByte)
		ovEnd := min(segEnd, m.EndByte)
		if ovStart > cursor {
			plainPart := sp.text[cursor-segStart : ovStart-segStart]
			sb.WriteString(applyInlineStyle(baseStyle, plainPart, sp.bold, sp.italic))
		}
		if ovEnd > ovStart {
			entPart := sp.text[ovStart-segStart : ovEnd-segStart]
			sb.WriteString(styleMentionSurface(pal, entPart, m.NoteType, sp.bold, sp.italic))
			cursor = ovEnd
		}
	}
	if cursor < segEnd {
		tail := sp.text[cursor-segStart:]
		sb.WriteString(applyInlineStyle(baseStyle, tail, sp.bold, sp.italic))
	}
}

func applyInlineStyle(base lipgloss.Style, text string, bold, italic bool) string {
	if !bold && !italic {
		return text
	}
	st := base
	if bold {
		st = st.Bold(true)
	}
	if italic {
		st = st.Italic(true)
	}
	return st.Render(text)
}

func styleMentionSurface(pal studioPalette, surface string, nt core.NoteType, bold, italic bool) string {
	var st lipgloss.Style
	switch nt {
	case core.NoteTypeCharacter:
		st = pal.entityChar
	case core.NoteTypeLocation:
		st = pal.entityLoc
	default:
		st = pal.entityOther
	}
	if bold {
		st = st.Bold(true)
	}
	if italic {
		st = st.Italic(true)
	}
	return st.Render(surface)
}

func renderEntityDrawer(pal studioPalette, snap *DataSnapshot, st ViewState, sceneIdx, paraIdx, colWidth int) string {
	entities := snap.EntitiesInParagraph(sceneIdx, paraIdx)
	if len(entities) == 0 {
		return ""
	}
	hdr := "Entities in active paragraph (press Enter or 'i' to inspect):"
	if isModalPreset(st) {
		km := NewKeyMapWithPreset(effectiveKeymapPreset(st), st.KeyOverrides)
		hdr = "Entities in active paragraph (press " + modalInspectHint(km) + " to inspect):"
	}
	var lines []string
	lines = append(lines, pal.sectionHdr.Render(hdr))
	for _, n := range entities {
		snippet := truncateRunes(strings.ReplaceAll(strings.TrimSpace(n.Body), "\n", " "), noteSnippetMaxChars)
		line := fmt.Sprintf("• [%s] %s (%s)", n.Type, n.Title, n.ID)
		if snippet != "" {
			line += " — " + snippet
		}
		lines = append(lines, pal.muted.Render(line))
	}
	return paintSurfaceBox(strings.Join(lines, "\n"), pal.colors.BgPanel, colWidth, 0, 1, proseGutterWidth)
}

func commentsForPara(items []core.Comment, paraIdx int, paraPlain string) []core.Comment {
	var out []core.Comment
	for _, c := range items {
		if c.Kind == core.KindReviewTag {
			continue
		}
		if c.Scope == core.ScopeParagraph && c.ParagraphIdx == paraIdx {
			out = append(out, c)
			continue
		}
		if c.Quote != "" && strings.Contains(paraPlain, c.Quote) {
			out = append(out, c)
		}
	}
	return out
}

func renderUnanchoredSceneComments(pal studioPalette, sv SceneViewData, colWidth int) string {
	var shown []core.Comment
	for _, c := range sv.Comments {
		if c.Kind == core.KindReviewTag {
			continue
		}
		matchedPara := false
		for _, p := range sv.Scene.Paragraphs {
			if (c.Scope == core.ScopeParagraph && c.ParagraphIdx == p.Index) ||
				(c.Quote != "" && strings.Contains(p.PlainText, c.Quote)) {
				matchedPara = true
				break
			}
		}
		if !matchedPara {
			shown = append(shown, c)
		}
	}
	if len(shown) == 0 {
		return ""
	}
	var lines []string
	lines = append(lines, pal.sectionHdr.Render("Scene Comments & Conflicts:"))
	for _, c := range shown {
		lines = append(lines, renderCommentLine(pal, c))
	}
	return paintSurfaceBox(strings.Join(lines, "\n"), pal.colors.BgPanel, colWidth, 0, 1, proseGutterWidth)
}

func commentLineTextAndStyle(pal studioPalette, c core.Comment) (string, lipgloss.Style) {
	label := fmt.Sprintf("[%s] %s: %s", strings.ToUpper(nonEmpty(c.Kind, "comment")), c.Author, c.Body)
	if c.Kind == kindSyncConflict {
		return "⚠ " + label, pal.conflict
	}
	if c.Kind == "lint" {
		return "⚑ " + label, pal.lintWarn
	}
	return "✎ " + label, pal.comment
}

func renderCommentLine(pal studioPalette, c core.Comment) string {
	text, style := commentLineTextAndStyle(pal, c)
	return style.Render(text)
}

func renderSideCommentLines(
	pal studioPalette,
	allComments []core.Comment,
	paraIdx int,
	paraPlain string,
	marginAvail int,
) []string {
	var out []string
	for _, c := range commentsForPara(allComments, paraIdx, paraPlain) {
		text, style := commentLineTextAndStyle(pal, c)
		if lipgloss.Width(text) <= marginAvail {
			out = append(out, style.Render(text))
			continue
		}
		wrapped := style.Width(marginAvail).Render(text)
		out = append(out, strings.Split(strings.TrimRight(wrapped, "\n"), "\n")...)
	}
	return out
}

func renderLintDrawer(pal studioPalette, sv SceneViewData, colWidth int) string {
	if sv.LintReport == nil {
		return ""
	}
	rep := sv.LintReport
	var lines []string
	lines = append(lines, pal.lintWarn.Render(fmt.Sprintf(
		"Craft Lint (dialogue masked): %.1f filter/1k  |  %.1f -ly adverbs/1k  |  quotes=%s  |  saved issues=%d",
		rep.FilterWordsPer1K, rep.LyAdverbsPer1K, rep.QuoteStyle, len(sv.LintIssues),
	)))
	for _, h := range rep.AIHits {
		lines = append(lines, pal.lintWarn.Render(fmt.Sprintf("• AI pattern %s (%dx): %s",
			h.Pattern, h.Count, strings.Join(h.Examples, "; "))))
	}
	if len(rep.TopCrutchWords) > 0 {
		var crutches []string
		for _, cw := range rep.TopCrutchWords[:min(crutchPreviewLimit, len(rep.TopCrutchWords))] {
			crutches = append(crutches, fmt.Sprintf("%s(%d)", cw.Word, cw.Count))
		}
		lines = append(lines, pal.muted.Render("• Top crutch words: "+strings.Join(crutches, ", ")))
	}
	return paintSurfaceBox(strings.Join(lines, "\n"), pal.colors.BgPanel, colWidth, 0, 1, proseGutterWidth)
}

func renderBible(pal studioPalette, snap *DataSnapshot, st ViewState, colWidth, innerHeight int) string {
	if st.EditMode == EditBibleNote {
		return renderEditorCard(pal, st, colWidth, innerHeight)
	}
	if snap == nil || len(snap.Notes) == 0 {
		return pal.muted.Render(emptyBiblePrompt(st))
	}
	filtered := snap.FilterNoteIndices(st.BibleFilter)
	selectorBlock, activeNote, hasActive := renderBibleSelector(pal, snap, st, filtered)
	if !hasActive {
		msg := pal.muted.Render("  " + noBibleMatchPrompt(st))
		return selectorBlock + "\n" + msg
	}

	selLines := countLines(selectorBlock)
	maxCardLines := max(minBibleViewportLines, innerHeight-selLines-cardBorderLines)
	vp, totalLines, availLines := buildBibleViewport(pal, snap, st, activeNote, colWidth, maxCardLines)
	vpRendered := attachViewportScrollbar(
		pal, vp.View(), vp.Width()+scrollbarGutter, totalLines, vp.YOffset(), availLines, 0, 1,
	)

	var sb strings.Builder
	sb.WriteString(selectorBlock)
	sb.WriteByte('\n')
	sb.WriteString(paintSurfaceBox(vpRendered, pal.colors.BgDetail, colWidth, 0, 1, proseGutterWidth))
	if totalLines > maxCardLines {
		pct := math.Round(vp.ScrollPercent() * pctFactor)
		sb.WriteByte('\n')
		sb.WriteString(pal.muted.Render(fmt.Sprintf(
			"── lines %d-%d of %d (%.0f%%)  •  C-j/C-k or PgUp/PgDn to scroll ──",
			vp.YOffset()+1, min(totalLines, vp.YOffset()+availLines), totalLines, pct,
		)))
	}
	return sb.String()
}

func renderBibleSelector(
	pal studioPalette,
	snap *DataSnapshot,
	st ViewState,
	filtered []int,
) (string, core.Note, bool) {
	nIdx := clampIndex(st.NoteIdx, len(snap.Notes))
	filterBadge := ""
	if strings.TrimSpace(st.BibleFilter) != "" {
		filterBadge = pal.selectedRow.Render(fmt.Sprintf("  filter=%q", st.BibleFilter))
	}
	bibleHints := "  •  [/ or F] filter  [S] new  [E] edit"
	if isModalPreset(st) {
		bibleHints = "  •  [/] filter  [Space n n] new  [i] edit"
	}
	hdr := pal.sectionHdr.Render(fmt.Sprintf("Story Bible (%d matched / %d total)", len(filtered), len(snap.Notes))) +
		filterBadge + pal.muted.Render(bibleHints)

	var sb strings.Builder
	sb.WriteString(hdr)
	if len(filtered) == 0 {
		return sb.String(), core.Note{}, false
	}
	filteredPos := slices.Index(filtered, nIdx)
	if filteredPos < 0 {
		filteredPos = 0
		nIdx = filtered[0]
	}
	start, end := windowRange(filteredPos, len(filtered), min(bibleListCompactRows, maxListItems))
	rows := make([]string, 0, end-start)
	selRowIdx := -1
	for i := start; i < end; i++ {
		notePos := filtered[i]
		item := snap.Notes[notePos]
		line := fmt.Sprintf("  [%s] %s (%s)", item.Type, item.Title, item.ID)
		if notePos == nIdx {
			selRowIdx = len(rows)
			rows = append(rows, pal.selectedRow.Render("▶ "+strings.TrimSpace(line)))
		} else {
			rows = append(rows, pal.muted.Render(line))
		}
	}
	for _, r := range attachListScrollbar(pal, rows, minProseWidth*bibleColSplitDivisor-colMarginPad,
		len(filtered), start, filteredPos, selRowIdx) {
		sb.WriteByte('\n')
		sb.WriteString(r)
	}
	return sb.String(), snap.Notes[nIdx], true
}

// buildBibleViewport builds a vertical-scrolling viewport around an entity's structured form and links.
func buildBibleViewport(
	pal studioPalette,
	snap *DataSnapshot,
	st ViewState,
	n core.Note,
	colWidth, maxCardLines int,
) (viewport.Model, int, int) {
	innerWidth := max(minProseWidth-proseGutterWidth, colWidth-proseGutterWidth)
	contentWidth := max(minProseWidth-cardBorderPad-scrollbarGutter, innerWidth-cardBorderPad-scrollbarGutter)
	lines := buildBibleFormLines(pal, snap, st, n, contentWidth)
	lines = highlightCanvasSelectionLines(
		pal, lines, 0, 0, contentWidth, st.CanvasSel, canvasSurfaceBible,
	)
	availLines := maxCardLines
	if len(lines) > maxCardLines {
		availLines = max(minBibleViewportLines, maxCardLines-1)
	}
	vp := viewport.New(
		viewport.WithWidth(contentWidth),
		viewport.WithHeight(availLines),
	)
	vp.SoftWrap = false
	vp.FillHeight = true
	vp.SetContentLines(lines)
	vp.SetYOffset(st.BibleScrollOffset)
	return vp, len(lines), availLines
}

func buildBibleFormLines(
	pal studioPalette,
	snap *DataSnapshot,
	st ViewState,
	n core.Note,
	contentWidth int,
) []string {
	var cardLines []string
	injectControl := pal.muted.Render("[○ No]")
	if n.InjectInContext {
		injectControl = pal.followOn.Render("[● Yes]")
	}
	typeControl := pal.selectedRow.Render("▾ [" + string(n.Type) + "]")
	meta := fmt.Sprintf("  id=%s", n.ID)
	if fs := strings.TrimSpace(n.Fields["first_scene"]); fs != "" {
		meta += fmt.Sprintf("  •  Sc %s", fs)
	}
	if mc := strings.TrimSpace(n.Fields["mentions"]); mc != "" {
		meta += fmt.Sprintf("  •  %sx", mc)
	}
	cardLines = append(cardLines, pal.sectionHdr.Render(n.Title)+"  "+typeControl+
		pal.muted.Render("  Inject: ")+injectControl+pal.muted.Render(meta))
	if presence := renderEntityPresenceBar(pal, snap, n.ID); presence != "" {
		cardLines = append(cardLines, presence)
	}

	aliasVal := "—"
	if len(n.Aliases) > 0 {
		aliasVal = strings.Join(n.Aliases, ", ")
	}
	ctxVal := "—"
	if len(n.ContextualAliases) > 0 {
		ctxVal = strings.Join(n.ContextualAliases, ", ")
	}
	cardLines = append(cardLines,
		pal.cursorBar.Render("Aliases: ")+renderFormSlot(pal, aliasVal, "nicknames, alt names…", 0)+
			pal.muted.Render("   Ctx: ")+renderFormSlot(pal, ctxVal, "scene-only titles…", 0),
	)

	formHdr := "Form Fields (press E to edit):"
	emptyNotes := "  (no notes yet — press E to draft)"
	if isModalPreset(st) {
		formHdr = "Form Fields (press i to edit):"
		emptyNotes = "  (no notes yet — press i to draft)"
	}
	cardLines = append(cardLines, "", pal.sectionHdr.Render(formHdr))
	cardLines = append(cardLines, formatBibleArchetypeFormRows(pal, n, contentWidth)...)

	cardLines = append(cardLines, "", pal.sectionHdr.Render("Notes:"))
	if body := strings.TrimSpace(n.Body); body != "" {
		renderedBody := pal.prose.Width(contentWidth).Render(body)
		cardLines = append(cardLines, strings.Split(renderedBody, "\n")...)
	} else {
		cardLines = append(cardLines, pal.muted.Render(emptyNotes))
	}

	cardLines = append(cardLines, buildBibleAssetsSection(pal, snap, st, n, contentWidth)...)
	cardLines = append(cardLines, buildBibleLinksSection(pal, snap, st, n, contentWidth)...)
	return cardLines
}

func buildBibleAssetsSection(
	pal studioPalette,
	snap *DataSnapshot,
	st ViewState,
	n core.Note,
	contentWidth int,
) []string {
	noteAssets := snap.AssetsForTarget(n.ID)
	if len(noteAssets) == 0 {
		return nil
	}
	sel := clampIndex(st.AssetIdx, len(noteAssets))
	lines := []string{
		"",
		pal.sectionHdr.Render(fmt.Sprintf("Assets (%d)", len(noteAssets))),
	}
	for i, meta := range noteAssets {
		marker := "  "
		if i == sel {
			marker = "▶ "
		}
		slot := "[" + nonEmpty(string(meta.Slot), "asset") + "]"
		name := nonEmpty(meta.FileName, meta.ID)
		suffix := ""
		if _, ok := snap.AssetPath(meta.ID); !ok {
			suffix = " (missing on disk)"
		} else if dims := st.InlineAssetDims[meta.ID]; dims != "" {
			suffix = " · " + dims
		}
		row := truncateRunes(marker+slot+" "+name+suffix, max(1, contentWidth))
		if i == sel {
			lines = append(lines, pal.selectedRow.Render(row))
		} else {
			lines = append(lines, pal.prose.Render(row))
		}
	}
	if st.InlineThumbView != "" {
		lines = append(lines, "")
		for thumbLine := range strings.SplitSeq(st.InlineThumbView, "\n") {
			lines = append(lines, "  "+thumbLine)
		}
	}
	return lines
}

func computeLightboxBounds(width, innerHeight int) (int, int, int, int) {
	w := max(1, width)
	h := max(1, innerHeight)
	maxCardW := min(max(1, w-lightboxMinOuterPad), lightboxMaxCardW)
	cardW := min(max(w-lightboxMarginW, lightboxMinCardW), maxCardW)
	cardW = min(cardW, w)

	maxCardH := max(1, h-lightboxMinOuterPad)
	cardH := min(max(h-lightboxMarginH, lightboxMinCardH), maxCardH)
	cardH = min(cardH, h)

	x := max(0, (w-cardW)/bibleColSplitDivisor)
	y := max(0, (h-cardH)/bibleColSplitDivisor)
	return x, y, cardW, cardH
}

func lightboxPreviewAreaSize(width, innerHeight int) (int, int) {
	_, _, cardW, cardH := computeLightboxBounds(width, innerHeight)
	innerW := max(1, cardW-lightboxBorderChrome-lightboxInnerPadX)
	innerH := max(1, cardH-lightboxBorderChrome)
	cols := max(1, innerW)
	rows := max(lightboxMinPreviewRows, innerH-lightboxChromeRows)
	rows = min(rows, max(1, innerH-lightboxFixedChromeRows))
	return cols, rows
}

func lightboxModePill(mode ImagePreviewMode) string {
	switch mode {
	case ImageModeKitty:
		return "[kitty]"
	case ImageModeHalfBlock:
		return "[halfblock]"
	case ImageModeAuto:
		return "[auto]"
	case ImageModeOff:
		return "[meta]"
	default:
		return "[meta]"
	}
}

func formatAssetFileSize(size int64) string {
	if size <= 0 {
		return ""
	}
	switch {
	case size >= bytesPerMiB:
		return fmt.Sprintf("%.1f MiB", float64(size)/float64(bytesPerMiB))
	case size >= bytesPerKiB:
		return fmt.Sprintf("%.1f KiB", float64(size)/float64(bytesPerKiB))
	default:
		return fmt.Sprintf("%d B", size)
	}
}

func renderAssetLightbox(
	pal studioPalette,
	snap *DataSnapshot,
	st ViewState,
	width, innerHeight int,
) string {
	x, y, cardW, cardH := computeLightboxBounds(width, innerHeight)
	innerW := max(1, cardW-lightboxBorderChrome-lightboxInnerPadX)
	innerH := max(1, cardH-lightboxBorderChrome)

	items := snap.AssetsForTarget(st.AssetPreviewTargetID)
	total := len(items)
	idx := clampIndex(st.AssetIdx, total)

	var (
		meta     core.AssetMeta
		hasAsset bool
		absPath  string
		onDisk   bool
	)
	if total > 0 {
		meta = items[idx]
		hasAsset = true
		absPath, onDisk = snap.AssetPath(meta.ID)
	}

	leftHdr := "✦ ASSET PREVIEW"
	if title := strings.TrimSpace(st.AssetPreviewTitle); title != "" {
		leftHdr += " · " + title
	}
	counter := "[0/0]"
	if total > 0 {
		counter = fmt.Sprintf("[%d/%d]", idx+1, total)
	}
	rightHdr := counter + " " + lightboxModePill(st.ImagePreviewMode)
	header := fullWidthRow(
		pal.sectionHdr.Render(truncateRunes(leftHdr, max(1, innerW-lipgloss.Width(rightHdr)-1))),
		pal.muted.Render(rightHdr),
		innerW,
	)
	divider := pal.muted.Render(strings.Repeat("─", innerW))
	footer := pal.muted.Render(truncateRunes("←/→: Cycle • o/Enter: Open Externally • Esc/q: Close", innerW))

	metaLines := buildLightboxMetaLines(pal, meta, hasAsset, absPath, onDisk, st, innerW)
	fixedChrome := lightboxFixedChromeRows + len(metaLines) // header + top divider + bottom divider + footer + meta
	availPreviewH := max(1, innerH-fixedChrome)
	previewLines := buildLightboxPreviewLines(pal, meta, hasAsset, onDisk, st, innerW, availPreviewH)

	lines := make([]string, 0, innerH)
	lines = append(lines, header, divider)
	lines = append(lines, previewLines...)
	lines = append(lines, divider)
	lines = append(lines, metaLines...)
	lines = append(lines, footer)
	if len(lines) > innerH {
		lines = lines[:innerH]
	}

	box := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(lipgloss.Color(pal.colors.Accent)).
		Background(lipgloss.Color(pal.colors.BgCard)).
		Padding(0, 1).
		Width(cardW).
		Height(cardH).
		Render(strings.Join(lines, "\n"))
	return centerPaletteCard(pal, box, width, innerHeight, x, y)
}

func buildLightboxPreviewLines(
	pal studioPalette,
	meta core.AssetMeta,
	hasAsset, onDisk bool,
	st ViewState,
	innerW, availH int,
) []string {
	var rawLines []string
	if st.LightboxPreviewView != "" {
		for ln := range strings.SplitSeq(st.LightboxPreviewView, "\n") {
			pad := max(0, (innerW-ansi.StringWidth(ln))/bibleColSplitDivisor)
			rawLines = append(rawLines, strings.Repeat(" ", pad)+ln)
		}
	} else {
		rawLines = buildLightboxFallbackLines(pal, meta, hasAsset, onDisk, st.ImagePreviewMode, innerW)
	}
	if len(rawLines) > availH {
		rawLines = rawLines[:availH]
	}
	for len(rawLines) < availH {
		rawLines = append(rawLines, "")
	}
	return rawLines
}

func buildLightboxFallbackLines(
	pal studioPalette,
	meta core.AssetMeta,
	hasAsset, onDisk bool,
	mode ImagePreviewMode,
	innerW int,
) []string {
	if !hasAsset {
		return []string{lipgloss.PlaceHorizontal(innerW, lipgloss.Center, pal.muted.Render("No linked asset"))}
	}
	name := nonEmpty(meta.FileName, meta.ID)
	ext := strings.ToUpper(strings.TrimPrefix(filepath.Ext(name), "."))
	if ext == "" {
		ext = "FILE"
	}
	status := fmt.Sprintf("[%s] %s", ext, name)
	hint := "Press o or Enter to open externally"
	switch {
	case !onDisk:
		status = fmt.Sprintf("[%s] %s (missing on disk)", ext, name)
		hint = "File not found at resolved asset path"
	case mode == ImageModeOff:
		status = fmt.Sprintf("[%s] %s (metadata-only preview)", ext, name)
	}
	return []string{
		"",
		lipgloss.PlaceHorizontal(innerW, lipgloss.Center, pal.sectionHdr.Render(truncateRunes(status, innerW))),
		lipgloss.PlaceHorizontal(innerW, lipgloss.Center, pal.muted.Render(truncateRunes(hint, innerW))),
	}
}

func buildLightboxMetaLines(
	pal studioPalette,
	meta core.AssetMeta,
	hasAsset bool,
	absPath string,
	onDisk bool,
	st ViewState,
	innerW int,
) []string {
	if !hasAsset {
		return []string{pal.muted.Render("No asset metadata available.")}
	}
	slot := "[" + nonEmpty(string(meta.Slot), "asset") + "]"
	parts := []string{slot, nonEmpty(meta.FileName, meta.ID)}
	if st.LightboxDims != "" {
		parts = append(parts, st.LightboxDims)
	}
	if sz := formatAssetFileSize(st.LightboxFileSize); sz != "" {
		parts = append(parts, sz)
	}
	lines := []string{pal.prose.Render(truncateRunes(strings.Join(parts, "  •  "), innerW))}
	if prompt := strings.TrimSpace(meta.Prompt); prompt != "" {
		lines = append(lines, pal.muted.Render(
			truncateRunes("Prompt: "+truncateRunes(prompt, lightboxPromptMaxRunes), innerW),
		))
	}
	if notes := strings.TrimSpace(meta.Notes); notes != "" {
		lines = append(lines, pal.muted.Render(
			truncateRunes("Notes:  "+truncateRunes(notes, lightboxNotesMaxRunes), innerW),
		))
	}
	pathLabel := "(missing on disk)"
	if onDisk {
		pathLabel = absPath
	}
	lines = append(lines, pal.muted.Render(truncateRunes("Path:   "+pathLabel, innerW)))
	return lines
}

func renderFormSlot(pal studioPalette, val, placeholder string, boxInnerWidth int) string {
	trimmed := strings.TrimSpace(val)
	if trimmed == "" || trimmed == "—" {
		hint := nonEmpty(placeholder, "—")
		if boxInnerWidth > 0 && lipgloss.Width(hint) > boxInnerWidth {
			hint = truncateRunes(hint, boxInnerWidth)
		}
		if boxInnerWidth > lipgloss.Width(hint) {
			hint += strings.Repeat(" ", boxInnerWidth-lipgloss.Width(hint))
		}
		return lipgloss.NewStyle().
			Foreground(lipgloss.Color(pal.colors.FgMuted)).
			Background(lipgloss.Color(pal.colors.BgSlot)).
			Render(" " + hint + " ")
	}
	if boxInnerWidth > 0 && lipgloss.Width(trimmed) > boxInnerWidth {
		trimmed = truncateRunes(trimmed, boxInnerWidth)
	}
	if boxInnerWidth > lipgloss.Width(trimmed) {
		trimmed += strings.Repeat(" ", boxInnerWidth-lipgloss.Width(trimmed))
	}
	return lipgloss.NewStyle().
		Foreground(lipgloss.Color(pal.colors.FgPrimary)).
		Background(lipgloss.Color(pal.colors.BgSlot)).
		Render(" " + trimmed + " ")
}

func formatBibleFormLabel(pal studioPalette, label string) string {
	raw := label + ":"
	if len(raw) < bibleFormLabelWidth {
		raw += strings.Repeat(" ", bibleFormLabelWidth-len(raw))
	}
	return pal.cursorBar.Render(raw)
}

func formatBibleArchetypeFormRows(pal studioPalette, n core.Note, contentWidth int) []string {
	specs := ArchetypeFormFields(n.Type)
	known := make(map[string]bool, len(specs)+bibleMentionsPreviewMax)
	var extraKeys []string
	for k := range n.Fields {
		if k == "source" || k == "first_scene" || k == "mentions" {
			continue
		}
		extraKeys = append(extraKeys, k)
	}
	slices.Sort(extraKeys)

	cellBudget := max(
		minProseWidth/bibleColSplitDivisor,
		(contentWidth-proseGutterWidth-proseGutterWidth)/bibleColSplitDivisor,
	)
	boxInnerW := max(bibleFormBoxMinInner, cellBudget-bibleFormLabelWidth-bibleFormBoxChrome-1)
	var cells []string
	for _, sp := range specs {
		known[sp.Key] = true
		val := strings.TrimSpace(n.Fields[sp.Key])
		innerW := boxInnerW
		if lipgloss.Width(val) > boxInnerW {
			innerW = 0
		}
		cells = append(cells, formatBibleFormLabel(pal, sp.Label)+" "+renderFormSlot(pal, val, sp.Hint, innerW))
	}
	for _, k := range extraKeys {
		if known[k] {
			continue
		}
		val := strings.TrimSpace(n.Fields[k])
		innerW := boxInnerW
		if lipgloss.Width(val) > boxInnerW {
			innerW = 0
		}
		cells = append(cells, formatBibleFormLabel(pal, k)+" "+renderFormSlot(pal, val, "custom value…", innerW))
	}

	var rows []string
	for i := 0; i < len(cells); i++ {
		if i+1 < len(cells) && lipgloss.Width(cells[i]) <= cellBudget && lipgloss.Width(cells[i+1]) <= cellBudget {
			gap := max(proseGutterWidth, cellBudget-lipgloss.Width(cells[i])+proseGutterWidth)
			rows = append(rows, "  "+cells[i]+strings.Repeat(" ", gap)+cells[i+1])
			i++
			continue
		}
		rows = append(rows, "  "+cells[i])
	}
	return rows
}

func buildBibleLinksSection(
	pal studioPalette,
	snap *DataSnapshot,
	st ViewState,
	n core.Note,
	contentWidth int,
) []string {
	lines := buildBibleRelLines(pal, snap, st, n, contentWidth)
	if backlinks := snap.NoteBacklinks[n.ID]; len(backlinks) > 0 {
		shown := backlinks
		suffix := ""
		if len(backlinks) > bibleMentionsPreviewMax {
			shown = backlinks[:bibleMentionsPreviewMax]
			suffix = fmt.Sprintf(" (+%d more)", len(backlinks)-bibleMentionsPreviewMax)
		}
		lines = append(lines, "", pal.sectionHdr.Render(
			fmt.Sprintf("Manuscript Mentions: (%d scenes)", len(backlinks)),
		))
		lines = append(lines, pal.muted.Render("  "+strings.Join(shown, ", ")+suffix))
	}
	return lines
}

func buildBibleRelLines(pal studioPalette, snap *DataSnapshot, st ViewState, n core.Note, contentWidth int) []string {
	return buildBibleRelTreeLines(pal, snap, st, n, contentWidth)
}

func windowRange(cursor, total, limit int) (int, int) {
	if total <= limit {
		return 0, total
	}
	start := max(0, cursor-limit/2)
	if start+limit > total {
		start = total - limit
	}
	return start, min(total, start+limit)
}

func clampIndex(idx, n int) int {
	if n <= 0 || idx < 0 {
		return 0
	}
	if idx >= n {
		return n - 1
	}
	return idx
}

func clampRange(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func nonEmpty(v, fallback string) string {
	if strings.TrimSpace(v) == "" {
		return fallback
	}
	return v
}
