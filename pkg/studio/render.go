package studio

import (
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"

	"charm.land/bubbles/v2/help"
	"charm.land/bubbles/v2/viewport"
	lipgloss "charm.land/lipgloss/v2"
	"charm.land/lipgloss/v2/table"
	xhtml "golang.org/x/net/html"

	"github.com/darkliquid/novel-mcp/pkg/attribution"
	"github.com/darkliquid/novel-mcp/pkg/core"
	"github.com/darkliquid/novel-mcp/pkg/linker"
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

	colWidthMinCustom     = 40
	colWidthMaxCustom     = 500
	defaultWidth          = 100
	defaultHeight         = 32
	minProseWidth         = 40
	colMarginPad          = 4
	cardBorderPad         = 4
	proseGutterWidth      = 2
	wideProgressThreshold = 116
	wideTableMinWidth     = 96
	outerBottomLines      = 2
	minInnerHeight        = 6
	minProseViewportLines = 4
	minListRows           = 4
	outlineChromeLines    = 6
	searchChromeLines     = 3
	titleMaxRunes         = 22
	bibleListMaxItems     = 6
	synopsisMaxRunes      = 28
	maxListItems          = 14
	pctFactor             = 100.0
	attrPreviewMaxChars   = 56
	noteSnippetMaxChars   = 96
	crutchPreviewLimit    = 3
	maxSearchResultShown  = 18
	progressBarCells      = 8
	progressHalfDivisor   = 2
	wordsThousandFloat    = 1000.0
	wordsThousandInt      = 1000
)

// ViewState captures the interactive viewport and overlay configuration of one studio pane.
type ViewState struct {
	View              ViewMode
	SceneIdx          int
	ParaIdx           int
	ScrollOffset      int
	NoteIdx           int
	BibleLinkIdx      int
	NoteHistory       []int
	OutlineIdx        int
	SearchIdx         int
	SearchQuery       string
	SearchInputActive bool
	SearchInputView   string
	JumpInputActive   bool
	JumpInputView     string
	EditMode          EditKind
	EditorTitle       string
	EditorView        string
	PromptMode        PromptKind
	PromptView        string
	ShowFullHelp      bool
	Layers            []DisplayLayer
	Follow            bool
	ColumnWidth       int
	KeyOverrides      map[string][]string
	HighlightText     string
	LastSource        string
	StatusBanner      string
	Width             int
	Height            int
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
	brand       lipgloss.Style
	header      lipgloss.Style
	tabActive   lipgloss.Style
	tabIdle     lipgloss.Style
	layerOn     lipgloss.Style
	layerOff    lipgloss.Style
	followOn    lipgloss.Style
	followOff   lipgloss.Style
	widthBadge  lipgloss.Style
	conflictTag lipgloss.Style
	divider     lipgloss.Style
	card        lipgloss.Style
	sceneCard   lipgloss.Style
	drawerCard  lipgloss.Style
	sectionHdr  lipgloss.Style
	cursorBar   lipgloss.Style
	prose       lipgloss.Style
	proseActive lipgloss.Style
	muted       lipgloss.Style
	entityChar  lipgloss.Style
	entityLoc   lipgloss.Style
	entityOther lipgloss.Style
	attrHuman   lipgloss.Style
	attrEdited  lipgloss.Style
	attrAI      lipgloss.Style
	conflict    lipgloss.Style
	comment     lipgloss.Style
	lintWarn    lipgloss.Style
	selectedRow lipgloss.Style
	progLabel   lipgloss.Style
	progFill    lipgloss.Style
	progChap    lipgloss.Style
	progAct     lipgloss.Style
	progNovel   lipgloss.Style
	progEmpty   lipgloss.Style
	help        help.Model
}

func newPalette(width int) studioPalette {
	h := help.New()
	h.Styles = help.DefaultDarkStyles()
	if width > 0 {
		h.SetWidth(width)
	}
	return studioPalette{
		brand: lipgloss.NewStyle().Bold(true).
			Foreground(lipgloss.Color("#0F172A")).Background(lipgloss.Color("#38BDF8")).Padding(0, 1),
		header: lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#F8FAFC")).Padding(0, 1),
		tabActive: lipgloss.NewStyle().Bold(true).
			Foreground(lipgloss.Color("#0F172A")).Background(lipgloss.Color("#93C5FD")).Padding(0, 1),
		tabIdle: lipgloss.NewStyle().Foreground(lipgloss.Color("#94A3B8")).Padding(0, 1),
		layerOn: lipgloss.NewStyle().Bold(true).
			Foreground(lipgloss.Color("#064E3B")).Background(lipgloss.Color("#6EE7B7")).Padding(0, 1),
		layerOff:  lipgloss.NewStyle().Foreground(lipgloss.Color("#64748B")).Padding(0, 1),
		followOn:  lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#34D399")),
		followOff: lipgloss.NewStyle().Foreground(lipgloss.Color("#FBBF24")),
		widthBadge: lipgloss.NewStyle().Bold(true).
			Foreground(lipgloss.Color("#E0F2FE")).Background(lipgloss.Color("#1E3A8A")).Padding(0, 1),
		conflictTag: lipgloss.NewStyle().Bold(true).
			Foreground(lipgloss.Color("#450A0A")).Background(lipgloss.Color("#FCA5A5")).Padding(0, 1),
		divider: lipgloss.NewStyle().Foreground(lipgloss.Color("#334155")),
		card: lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(lipgloss.Color("#334155")).
			Padding(0, 1),
		sceneCard: lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(lipgloss.Color("#38BDF8")).
			Padding(0, 1),
		drawerCard: lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(lipgloss.Color("#475569")).
			Padding(0, 1),
		sectionHdr:  lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#E2E8F0")),
		cursorBar:   lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#38BDF8")),
		prose:       lipgloss.NewStyle().Foreground(lipgloss.Color("#E2E8F0")),
		proseActive: lipgloss.NewStyle().Foreground(lipgloss.Color("#FFFFFF")),
		muted:       lipgloss.NewStyle().Foreground(lipgloss.Color("#94A3B8")),
		entityChar:  lipgloss.NewStyle().Bold(true).Underline(true).Foreground(lipgloss.Color("#FCD34D")),
		entityLoc:   lipgloss.NewStyle().Bold(true).Underline(true).Foreground(lipgloss.Color("#67E8F9")),
		entityOther: lipgloss.NewStyle().Bold(true).Underline(true).Foreground(lipgloss.Color("#C4B5FD")),
		attrHuman:   lipgloss.NewStyle().Foreground(lipgloss.Color("#34D399")),
		attrEdited:  lipgloss.NewStyle().Foreground(lipgloss.Color("#FBBF24")),
		attrAI:      lipgloss.NewStyle().Foreground(lipgloss.Color("#F472B6")),
		conflict:    lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#FCA5A5")),
		comment:     lipgloss.NewStyle().Foreground(lipgloss.Color("#FDE68A")),
		lintWarn:    lipgloss.NewStyle().Foreground(lipgloss.Color("#FB923C")),
		selectedRow: lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#93C5FD")),
		progLabel:   lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#CBD5E1")),
		progFill:    lipgloss.NewStyle().Foreground(lipgloss.Color("#38BDF8")),
		progChap:    lipgloss.NewStyle().Foreground(lipgloss.Color("#34D399")),
		progAct:     lipgloss.NewStyle().Foreground(lipgloss.Color("#A78BFA")),
		progNovel:   lipgloss.NewStyle().Foreground(lipgloss.Color("#FBBF24")),
		progEmpty:   lipgloss.NewStyle().Foreground(lipgloss.Color("#334155")),
		help:        h,
	}
}

// RenderFrame renders the complete single-view studio screen for the given snapshot and state.
func RenderFrame(snap *DataSnapshot, st ViewState) string {
	width := st.Width
	if width <= 0 {
		width = defaultWidth
	}
	height := st.Height
	if height <= 0 {
		height = defaultHeight
	}
	pal := newPalette(width)
	colWidth := resolveColumnWidth(width, st.ColumnWidth)

	title := "Untitled"
	if snap != nil && snap.Project != nil && snap.Project.Manifest.Title != "" {
		title = snap.Project.Manifest.Title
	}
	topChrome := buildTopChrome(pal, title, snap, st, width)
	footer := renderFooterBar(pal, snap, st, width)
	chromeLines := countLines(topChrome) + outerBottomLines + countLines(footer)
	innerHeight := max(minInnerHeight, height-chromeLines)

	var body string
	switch st.View {
	case ViewManuscript:
		body = renderManuscript(pal, snap, st, width, colWidth, innerHeight)
	case ViewBible:
		body = centerColumnBlock(renderBible(pal, snap, st, colWidth), colWidth, width)
	case ViewOutline:
		outWidth := wideCenterWidth(width, colWidth)
		body = centerColumnBlock(renderOutline(pal, snap, st, outWidth, innerHeight), outWidth, width)
	case ViewStats:
		statWidth := wideCenterWidth(width, colWidth)
		body = centerColumnBlock(renderStats(pal, snap, statWidth), statWidth, width)
	case ViewSearch:
		body = centerColumnBlock(renderSearch(pal, snap, st, colWidth, innerHeight), colWidth, width)
	}

	var out strings.Builder
	out.WriteString(topChrome)
	out.WriteByte('\n')
	out.WriteString(body)
	out.WriteByte('\n')
	out.WriteString(pal.divider.Render(strings.Repeat("─", width)))
	out.WriteByte('\n')
	out.WriteString(footer)
	return out.String()
}

func wideCenterWidth(termWidth, colWidth int) int {
	if colWidth >= wideTableMinWidth {
		return colWidth
	}
	return clampRange(termWidth-colMarginPad, colWidth, max(colWidth, wideTableMinWidth))
}

func buildTopChrome(pal studioPalette, title string, snap *DataSnapshot, st ViewState, width int) string {
	var sb strings.Builder
	sb.WriteString(renderTopBar(pal, title, snap, st, width))
	if snap != nil && len(snap.Scenes) > 0 {
		sb.WriteByte('\n')
		sb.WriteString(pal.divider.Render(strings.Repeat("─", width)))
		sb.WriteByte('\n')
		sb.WriteString(renderProgressStrip(pal, snap, st, width))
	}
	sb.WriteByte('\n')
	sb.WriteString(pal.divider.Render(strings.Repeat("─", width)))
	return sb.String()
}

func fullWidthRow(left, right string, width int) string {
	if right == "" {
		return lipgloss.PlaceHorizontal(width, lipgloss.Left, left)
	}
	lw := lipgloss.Width(left)
	rw := lipgloss.Width(right)
	if lw+rw+1 < width {
		return left + strings.Repeat(" ", width-lw-rw) + right
	}
	return left + " " + right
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

func renderTopBar(pal studioPalette, title string, snap *DataSnapshot, st ViewState, width int) string {
	tabs := []struct {
		mode  ViewMode
		label string
	}{
		{ViewManuscript, "1:Manuscript"},
		{ViewBible, "2:Bible"},
		{ViewOutline, "3:Outline"},
		{ViewStats, "4:Stats"},
		{ViewSearch, "5:Search"},
	}
	var leftParts []string
	leftParts = append(leftParts, pal.brand.Render("✦ STUDIO"), pal.header.Render(truncateRunes(title, titleMaxRunes)))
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
	topLine := fullWidthRow(strings.Join(leftParts, " "), strings.Join(rightParts, " "), width)

	layerDefs := []struct {
		layer DisplayLayer
		key   string
	}{
		{LayerEntities, "e:entities"},
		{LayerAttribution, "a:attribution"},
		{LayerComments, "c:comments"},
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
	layerLeft := pal.muted.Render("Layers:") + " " + strings.Join(layerPills, " ")
	if st.LastSource != "" {
		layerLeft += "  " + pal.muted.Render("via "+st.LastSource)
	}
	navHint := pal.muted.Render("j/k:¶  n/p:Sc  N/P:Ch  E:Edit  o:New¶  C:Comment  R:Resolve  J:Jump  w:Width")
	layerLine := fullWidthRow(layerLeft, navHint, width)
	return topLine + "\n" + layerLine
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

func renderFooterBar(pal studioPalette, snap *DataSnapshot, st ViewState, width int) string {
	if st.EditMode != EditNone {
		left := pal.sectionHdr.Render("EDIT MODE: " + nonEmpty(st.EditorTitle, "Draft"))
		right := pal.muted.Render(
			"Ctrl+S/Alt+Enter: Save  •  Esc: Cancel  •  Ctrl+B: **bold**  •  Alt+I/Ctrl+T: *italic*",
		)
		return fullWidthRow(left, right, width)
	}
	if st.PromptMode != PromptNone {
		left := nonEmpty(st.PromptView, pal.sectionHdr.Render("Input: █"))
		return fullWidthRow(left, pal.muted.Render("(Enter:submit  Esc:cancel)"), width)
	}
	if st.JumpInputActive {
		prompt := st.JumpInputView
		if prompt == "" {
			prompt = pal.sectionHdr.Render("Jump to: █")
		}
		return fullWidthRow(prompt, pal.muted.Render("(Examples: start | end | ch2 | 2.1 | #5 | act2 | p10)"), width)
	}
	if st.SearchInputActive {
		if st.SearchInputView != "" {
			return fullWidthRow(st.SearchInputView, pal.muted.Render("(Enter:apply  Esc:cancel)"), width)
		}
		return fullWidthRow(
			pal.sectionHdr.Render("Search: "+st.SearchQuery+"█"),
			pal.muted.Render("(Enter:apply  Esc:cancel)"),
			width,
		)
	}
	pal.help.ShowAll = st.ShowFullHelp
	helpText := pal.help.View(NewKeyMap(st.KeyOverrides))
	right := ""
	if st.StatusBanner != "" {
		right = pal.followOn.Render("● " + st.StatusBanner)
	} else if snap != nil && len(snap.Scenes) > 0 && st.View == ViewManuscript {
		sv := snap.Scenes[clampIndex(st.SceneIdx, len(snap.Scenes))]
		if len(sv.Scene.Paragraphs) > 0 {
			pPos := clampIndex(st.ParaIdx, len(sv.Scene.Paragraphs)) + 1
			right = pal.muted.Render(fmt.Sprintf("¶ %d/%d", pPos, len(sv.Scene.Paragraphs)))
		}
	}
	return fullWidthRow(helpText, right, width)
}

func renderEditorCard(pal studioPalette, st ViewState, colWidth int) string {
	innerWidth := max(minProseWidth-proseGutterWidth, colWidth-proseGutterWidth)
	title := pal.cursorBar.Render("✎ " + nonEmpty(st.EditorTitle, "Distraction-Free Editor"))
	hint := pal.muted.Render("Markdown supported: **bold**, *italic*, [[entity|alias]]  •  Blank line splits ¶")
	content := title + "\n" + hint + "\n\n" + st.EditorView
	return pal.sceneCard.Width(innerWidth).Render(content)
}

func renderManuscript(
	pal studioPalette,
	snap *DataSnapshot,
	st ViewState,
	width, colWidth, innerHeight int,
) string {
	if snap == nil || len(snap.Scenes) == 0 {
		return centerColumnBlock(pal.muted.Render("No chapters or scenes found in this project."), colWidth, width)
	}
	sIdx := clampIndex(st.SceneIdx, len(snap.Scenes))
	sv := snap.Scenes[sIdx]
	headerStr, headerLines := renderManuscriptHeader(pal, sv, st.Layers, colWidth)
	if isManuscriptEditMode(st.EditMode) {
		var sb strings.Builder
		sb.WriteString(centerColumnBlock(strings.TrimRight(headerStr, "\n"), colWidth, width))
		sb.WriteByte('\n')
		sb.WriteString(centerColumnBlock(renderEditorCard(pal, st, colWidth), colWidth, width))
		return sb.String()
	}
	drawer := renderManuscriptDrawers(pal, snap, st, sIdx, colWidth)
	drawerLines := countLines(drawer)

	if len(sv.Scene.Paragraphs) == 0 {
		var sb strings.Builder
		sb.WriteString(headerStr)
		sb.WriteString(pal.muted.Render("  (empty scene — press 'E' or 'o' to start drafting)"))
		if drawer != "" {
			sb.WriteByte('\n')
			sb.WriteString(drawer)
		}
		return centerColumnBlock(sb.String(), colWidth, width)
	}

	vp, totalLines, availLines := buildManuscriptViewport(pal, sv, st, colWidth, innerHeight, headerLines, drawerLines)
	var sb strings.Builder
	sb.WriteString(centerColumnBlock(strings.TrimRight(headerStr, "\n"), colWidth, width))
	sb.WriteByte('\n')
	sb.WriteString(centerColumnBlock(vp.View(), colWidth, width))
	if totalLines > availLines {
		pCursor := clampIndex(st.ParaIdx, len(sv.Scene.Paragraphs))
		pct := math.Round(vp.ScrollPercent() * pctFactor)
		scrollLine := pal.muted.Render(fmt.Sprintf(
			"── ¶ %d/%d  •  lines %d-%d of %d (%.0f%%) ──",
			pCursor+1, len(sv.Scene.Paragraphs), vp.YOffset()+1, min(totalLines, vp.YOffset()+availLines),
			totalLines, pct,
		))
		sb.WriteByte('\n')
		sb.WriteString(centerColumnBlock(scrollLine, colWidth, width))
	}
	if drawer != "" {
		sb.WriteByte('\n')
		sb.WriteString(centerColumnBlock(drawer, colWidth, width))
	}
	return sb.String()
}

func renderManuscriptHeader(
	pal studioPalette,
	sv SceneViewData,
	layers []DisplayLayer,
	colWidth int,
) (string, int) {
	sceneTitle := sv.Scene.Title
	if sceneTitle == "" {
		sceneTitle = sv.Scene.ID
	}
	innerWidth := max(minProseWidth-proseGutterWidth, colWidth-proseGutterWidth)
	line1 := pal.sectionHdr.Render(fmt.Sprintf(
		"Chapter %d: %s  •  Scene %d.%d (#%d %s)  •  %dw",
		sv.ChapterNum, sv.ChapterTitle, sv.ChapterNum, sv.Scene.SceneInChap, sv.Scene.GlobalNum,
		sceneTitle, sv.Scene.WordCount,
	))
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
	if HasLayer(layers, LayerAttribution) {
		lines = append(lines, renderAttrSceneBanner(pal, sv.AttrSummary))
	}
	card := pal.sceneCard.Width(innerWidth).Render(strings.Join(lines, "\n"))
	return card + "\n", countLines(card)
}

func buildManuscriptViewport(
	pal studioPalette,
	sv SceneViewData,
	st ViewState,
	colWidth, innerHeight, headerLines, drawerLines int,
) (viewport.Model, int, int) {
	proseWidth := max(minProseWidth-proseGutterWidth, colWidth-proseGutterWidth)
	allLines, activeStart, activeEnd := buildManuscriptProseLines(pal, sv, st, proseWidth)
	availLines := max(minProseViewportLines, innerHeight-headerLines-drawerLines)
	if len(allLines) > availLines {
		availLines = max(minProseViewportLines, innerHeight-headerLines-drawerLines-1)
	}

	vp := viewport.New(
		viewport.WithWidth(colWidth),
		viewport.WithHeight(availLines),
	)
	vp.SoftWrap = false
	vp.FillHeight = false
	vp.SetContentLines(allLines)

	yOffset := st.ScrollOffset
	if activeEnd > yOffset+availLines {
		yOffset = activeEnd - availLines
	}
	if activeStart < yOffset {
		yOffset = activeStart
	}
	vp.SetYOffset(yOffset)
	return vp, len(allLines), availLines
}

func renderManuscriptDrawers(pal studioPalette, snap *DataSnapshot, st ViewState, sIdx, colWidth int) string {
	sv := snap.Scenes[sIdx]
	var sections []string
	if HasLayer(st.Layers, LayerEntities) {
		pCursor := 0
		if len(sv.Scene.Paragraphs) > 0 {
			pCursor = clampIndex(st.ParaIdx, len(sv.Scene.Paragraphs))
		}
		if ent := strings.TrimRight(renderEntityDrawer(pal, snap, sIdx, pCursor, colWidth), "\n"); ent != "" {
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
	proseWidth int,
) ([]string, int, int) {
	pCursor := clampIndex(st.ParaIdx, len(sv.Scene.Paragraphs))
	var allLines []string
	activeStart, activeEnd := 0, 0
	for i, p := range sv.Scene.Paragraphs {
		block := strings.TrimRight(renderManuscriptPara(pal, sv, p, p.Index == pCursor, st, proseWidth), "\n")
		pLines := strings.Split(block, "\n")
		if p.Index == pCursor {
			activeStart = len(allLines)
			activeEnd = len(allLines) + len(pLines)
		}
		allLines = append(allLines, pLines...)
		if i < len(sv.Scene.Paragraphs)-1 {
			allLines = append(allLines, "")
		}
	}
	return allLines, activeStart, activeEnd
}

// ComputeManuscriptScrollOffset returns the viewport YOffset keeping the active paragraph visible.
func ComputeManuscriptScrollOffset(snap *DataSnapshot, st ViewState) int {
	if snap == nil || len(snap.Scenes) == 0 {
		return 0
	}
	width := st.Width
	if width <= 0 {
		width = defaultWidth
	}
	height := st.Height
	if height <= 0 {
		height = defaultHeight
	}
	pal := newPalette(width)
	colWidth := resolveColumnWidth(width, st.ColumnWidth)
	topChrome := buildTopChrome(pal, "Untitled", snap, st, width)
	footer := renderFooterBar(pal, snap, st, width)
	chromeLines := countLines(topChrome) + outerBottomLines + countLines(footer)
	innerHeight := max(minInnerHeight, height-chromeLines)

	sIdx := clampIndex(st.SceneIdx, len(snap.Scenes))
	sv := snap.Scenes[sIdx]
	if len(sv.Scene.Paragraphs) == 0 {
		return 0
	}
	_, headerLines := renderManuscriptHeader(pal, sv, st.Layers, colWidth)
	drawerLines := countLines(renderManuscriptDrawers(pal, snap, st, sIdx, colWidth))
	vp, _, _ := buildManuscriptViewport(pal, sv, st, colWidth, innerHeight, headerLines, drawerLines)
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
	st ViewState,
	proseWidth int,
) string {
	var mentions []linker.Mention
	if HasLayer(st.Layers, LayerEntities) {
		mentions = sv.MentionsByPara[p.Index]
	}
	gutter := "  "
	proseStyle := pal.prose
	if active {
		gutter = pal.cursorBar.Render("▌ ")
		proseStyle = pal.proseActive
	}
	renderedText := renderStyledParagraphText(pal, proseStyle, p, mentions)
	if st.HighlightText != "" && strings.Contains(strings.ToLower(p.PlainText), strings.ToLower(st.HighlightText)) {
		renderedText = pal.selectedRow.Render("★ ") + renderedText
	}

	body := proseStyle.Width(proseWidth).Render(renderedText)
	var sb strings.Builder
	sb.WriteString(lipgloss.JoinHorizontal(lipgloss.Top, gutter, body))
	sb.WriteByte('\n')

	if HasLayer(st.Layers, LayerAttribution) {
		if badgeLine := renderParaAttributionLine(pal, p.PlainText, sv.AttrSentences); badgeLine != "" {
			sb.WriteString("  " + badgeLine + "\n")
		}
	}
	if HasLayer(st.Layers, LayerComments) {
		for _, c := range commentsForPara(sv.Comments, p.Index, p.PlainText) {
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

func renderParaAttributionLine(
	pal studioPalette,
	paraPlain string,
	sentences []attribution.SentenceResult,
) string {
	if len(sentences) == 0 || strings.TrimSpace(paraPlain) == "" {
		return ""
	}
	var badges []string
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
		preview := truncateRunes(s.Text, attrPreviewMaxChars)
		switch s.Class {
		case attribution.ClassHuman:
			badges = append(badges, pal.attrHuman.Render(fmt.Sprintf("[H:%s] %q", s.Author, preview)))
		case attribution.ClassHumanEditedAI:
			badges = append(badges, pal.attrEdited.Render(fmt.Sprintf("[H+AI:%s] %q", s.Author, preview)))
		case attribution.ClassAI:
			badges = append(badges, pal.attrAI.Render(fmt.Sprintf("[AI:%s] %q", s.Author, preview)))
		}
	}
	return strings.Join(badges, "  ")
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

func renderEntityDrawer(pal studioPalette, snap *DataSnapshot, sceneIdx, paraIdx, colWidth int) string {
	entities := snap.EntitiesInParagraph(sceneIdx, paraIdx)
	if len(entities) == 0 {
		return ""
	}
	var lines []string
	lines = append(lines, pal.sectionHdr.Render("Entities in active paragraph (press Enter or 'i' to inspect):"))
	for _, n := range entities {
		snippet := truncateRunes(strings.ReplaceAll(strings.TrimSpace(n.Body), "\n", " "), noteSnippetMaxChars)
		line := fmt.Sprintf("• [%s] %s (%s)", n.Type, n.Title, n.ID)
		if snippet != "" {
			line += " — " + snippet
		}
		lines = append(lines, pal.muted.Render(line))
	}
	innerWidth := max(minProseWidth-proseGutterWidth, colWidth-proseGutterWidth)
	return pal.drawerCard.Width(innerWidth).Render(strings.Join(lines, "\n"))
}

func commentsForPara(items []core.Comment, paraIdx int, paraPlain string) []core.Comment {
	var out []core.Comment
	for _, c := range items {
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
	innerWidth := max(minProseWidth-proseGutterWidth, colWidth-proseGutterWidth)
	return pal.drawerCard.Width(innerWidth).Render(strings.Join(lines, "\n"))
}

func renderCommentLine(pal studioPalette, c core.Comment) string {
	label := fmt.Sprintf("[%s] %s: %s", strings.ToUpper(nonEmpty(c.Kind, "comment")), c.Author, c.Body)
	if c.Kind == kindSyncConflict {
		return pal.conflict.Render("⚠ " + label)
	}
	return pal.comment.Render("✎ " + label)
}

func renderLintDrawer(pal studioPalette, sv SceneViewData, colWidth int) string {
	if sv.LintReport == nil {
		return ""
	}
	rep := sv.LintReport
	var lines []string
	lines = append(lines, pal.lintWarn.Render(fmt.Sprintf(
		"Craft Lint (dialogue masked): %.1f filter/1k  |  %.1f -ly adverbs/1k  |  quotes=%s",
		rep.FilterWordsPer1K, rep.LyAdverbsPer1K, rep.QuoteStyle,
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
	innerWidth := max(minProseWidth-proseGutterWidth, colWidth-proseGutterWidth)
	return pal.drawerCard.Width(innerWidth).Render(strings.Join(lines, "\n"))
}

func renderBible(pal studioPalette, snap *DataSnapshot, st ViewState, colWidth int) string {
	if snap == nil || len(snap.Notes) == 0 {
		if st.EditMode == EditBibleNote {
			return renderEditorCard(pal, st, colWidth)
		}
		return pal.muted.Render("No Story Bible notes found yet (press 'S' to create one).")
	}
	nIdx := clampIndex(st.NoteIdx, len(snap.Notes))
	n := snap.Notes[nIdx]
	var sb strings.Builder
	sb.WriteString(pal.sectionHdr.Render(fmt.Sprintf("Story Bible (%d/%d notes)", nIdx+1, len(snap.Notes))))
	sb.WriteByte('\n')

	start, end := windowRange(nIdx, len(snap.Notes), min(bibleListMaxItems, maxListItems))
	for i := start; i < end; i++ {
		item := snap.Notes[i]
		line := fmt.Sprintf("  [%s] %s (%s)", item.Type, item.Title, item.ID)
		if i == nIdx {
			sb.WriteString(pal.selectedRow.Render("▶ " + strings.TrimSpace(line)))
		} else {
			sb.WriteString(pal.muted.Render(line))
		}
		sb.WriteByte('\n')
	}

	if st.EditMode == EditBibleNote {
		sb.WriteString(renderEditorCard(pal, st, colWidth))
		return sb.String()
	}

	innerWidth := max(minProseWidth-proseGutterWidth, colWidth-proseGutterWidth)
	var cardLines []string
	cardLines = append(cardLines, pal.sectionHdr.Render(fmt.Sprintf("%s  [%s]  id=%s", n.Title, n.Type, n.ID)))
	if len(n.Aliases) > 0 {
		cardLines = append(cardLines, pal.muted.Render("Aliases: "+strings.Join(n.Aliases, ", ")))
	}
	if len(n.Fields) > 0 {
		var kv []string
		for k, v := range n.Fields {
			kv = append(kv, k+"="+v)
		}
		slices.Sort(kv)
		cardLines = append(cardLines, pal.muted.Render("Fields: "+strings.Join(kv, " | ")))
	}
	if body := strings.TrimSpace(n.Body); body != "" {
		cardLines = append(cardLines, "", pal.prose.Width(innerWidth).Render(body))
	}
	if links := snap.LinkedEntitiesForNote(n.ID); len(links) > 0 {
		cardLines = append(cardLines, "", pal.sectionHdr.Render(
			"Relationships: ([/] select • ↵/i jump • Bksp/B back)",
		))
		selLink := clampIndex(st.BibleLinkIdx, len(links))
		for i, ln := range links {
			label := fmt.Sprintf("[%s] %s %s (%s: %s)", ln.Type, ln.Direction, ln.Title, ln.Category, ln.Label)
			if i == selLink {
				cardLines = append(cardLines, pal.selectedRow.Render("  ▶ "+label))
			} else {
				cardLines = append(cardLines, pal.muted.Render("    "+label))
			}
		}
	}
	if backlinks := snap.NoteBacklinks[n.ID]; len(backlinks) > 0 {
		cardLines = append(cardLines, "", pal.sectionHdr.Render("Manuscript Mentions:"))
		cardLines = append(cardLines, pal.muted.Render("  "+strings.Join(backlinks, ", ")))
	}
	sb.WriteString(pal.card.Width(innerWidth).Render(strings.Join(cardLines, "\n")))
	return sb.String()
}

func renderOutline(pal studioPalette, snap *DataSnapshot, st ViewState, colWidth, innerHeight int) string {
	if snap == nil || len(snap.Scenes) == 0 {
		return pal.muted.Render("No scenes available to outline.")
	}
	var sb strings.Builder
	hdr := "Outline & Scene Sheets"
	if snap.Outline != nil {
		hdr = fmt.Sprintf("Outline: %s (%s)", snap.Outline.Name, snap.Outline.Framework)
	}
	sb.WriteString(pal.sectionHdr.Render(hdr))
	sb.WriteByte('\n')

	listLimit := max(minListRows, min(maxListItems, innerHeight-outlineChromeLines))
	cursor := clampIndex(st.OutlineIdx, len(snap.Scenes))
	start, end := windowRange(cursor, len(snap.Scenes), listLimit)
	for i := start; i < end; i++ {
		sv := snap.Scenes[i]
		label := fmt.Sprintf("Ch %d.%d (%s)  %dw  [%s]  %s  beat=%s  syn=%s",
			sv.ChapterNum, sv.Scene.SceneInChap, nonEmpty(sv.Scene.Title, sv.Scene.ID),
			sv.Scene.WordCount, nonEmpty(string(sv.Sheet.Status), "draft"), sv.ActName,
			nonEmpty(sv.BeatID, "-"), nonEmpty(truncateRunes(sv.Sheet.Synopsis, synopsisMaxRunes), "-"),
		)
		if len(sv.Comments) > 0 {
			label += fmt.Sprintf("  (%d notes)", len(sv.Comments))
		}
		if i == cursor {
			sb.WriteString(pal.selectedRow.Render("▶ " + label))
		} else {
			sb.WriteString(pal.prose.Render("  " + label))
		}
		sb.WriteByte('\n')
	}

	if st.EditMode == EditSceneSheet {
		sb.WriteString(renderEditorCard(pal, st, colWidth))
		return sb.String()
	}

	sel := snap.Scenes[cursor]
	innerWidth := max(minProseWidth-proseGutterWidth, colWidth-proseGutterWidth)
	sheetCard := pal.card.Width(innerWidth).Render(
		pal.sectionHdr.Render("Selected Scene Sheet: "+sel.Scene.ID) + "\n" +
			pal.muted.Render(fmt.Sprintf(
				"POV: %s | Polarity: %s | Goal: %s | Conflict: %s | Turn: %s",
				nonEmpty(sel.Sheet.POV, "-"), nonEmpty(string(sel.Sheet.Polarity), "-"),
				nonEmpty(sel.Sheet.Goal, "-"), nonEmpty(sel.Sheet.Conflict, "-"), nonEmpty(sel.Sheet.Turn, "-"),
			)),
	)
	sb.WriteString(sheetCard)
	return sb.String()
}

func renderStats(pal studioPalette, snap *DataSnapshot, colWidth int) string {
	if snap == nil {
		return pal.muted.Render("No stats available.")
	}
	snap.EnsureStats()
	innerWidth := max(minProseWidth-proseGutterWidth, colWidth-proseGutterWidth)
	var sb strings.Builder
	sb.WriteString(pal.sectionHdr.Render("Manuscript Telemetry & Attribution"))
	sb.WriteByte('\n')

	if snap.Stats != nil {
		r := snap.Stats.Readability
		sm := snap.Stats.Stylometrics
		telemetryCard := pal.card.Width(innerWidth).Render(strings.Join([]string{
			pal.prose.Render(fmt.Sprintf(
				"Total Words: %d across %d chapters / %d scenes (~%.1f min read)",
				r.Words, snap.Stats.ChapterCount, snap.Stats.SceneCount, r.ReadingTimeMinutes,
			)),
			pal.muted.Render(fmt.Sprintf(
				"Readability: FK Grade %.1f | Reading Ease %.1f | ARI %.1f | Coleman-Liau %.1f",
				r.FleschKincaidGrade, r.FleschReadingEase, r.ARI, r.ColemanLiau,
			)),
			pal.muted.Render(fmt.Sprintf(
				"Style: Avg Sent %.1fw (SD %.1f, Burst %.2f) | Dialogue %.1f%% | MATTR-100 %.3f",
				sm.SentenceLength.Avg, sm.SentenceLength.StdDev, sm.SentenceLength.Burstiness,
				sm.DialogueRatioPct, sm.MATTR100,
			)),
		}, "\n"))
		sb.WriteString(telemetryCard)
		sb.WriteByte('\n')
	}

	if snap.Attribution != nil {
		ov := snap.Attribution.Overall
		sb.WriteString(pal.sectionHdr.Render("2D Attribution (Author × Mode):"))
		sb.WriteByte('\n')
		sb.WriteString(pal.prose.Render(fmt.Sprintf(
			"  Overall: Human=%dw | Edited-AI=%dw | AI=%dw (AI share: %.1f%%)",
			ov.HumanWords, ov.HumanEditedAIWords, ov.AIWords, ov.AISharePct,
		)))
		sb.WriteByte('\n')
		if len(ov.ByAuthor) > 0 {
			tbl := table.New().
				Border(lipgloss.RoundedBorder()).
				BorderStyle(pal.muted).
				Headers("Author", "Human", "Edited-AI", "AI", "Share").
				StyleFunc(func(row, _ int) lipgloss.Style {
					if row == table.HeaderRow {
						return pal.sectionHdr.Padding(0, 1)
					}
					return pal.muted.Padding(0, 1)
				})
			for _, am := range ov.ByAuthor {
				tbl.Row(
					am.Author,
					fmt.Sprintf("%dw", am.HumanWords),
					fmt.Sprintf("%dw", am.HumanEditedAIWords),
					fmt.Sprintf("%dw", am.AIWords),
					fmt.Sprintf("%.1f%%", am.SharePct),
				)
			}
			sb.WriteString(tbl.Render())
			sb.WriteByte('\n')
		}
	}

	effSync := snap.Project.EffectiveSyncConfig()
	if effSync.Transport != "" {
		sb.WriteString(pal.muted.Render(fmt.Sprintf(
			"  Sync: transport=%s conflicts=%d",
			effSync.Transport, snap.OpenSyncConflicts,
		)))
	}
	return strings.TrimRight(sb.String(), "\n")
}

func renderSearch(pal studioPalette, snap *DataSnapshot, st ViewState, colWidth, innerHeight int) string {
	var sb strings.Builder
	hdr := fmt.Sprintf("Local Search (query: %q — press / to type, Enter to jump)", st.SearchQuery)
	sb.WriteString(pal.sectionHdr.Render(hdr))
	sb.WriteByte('\n')
	hits := snap.SearchLocal(st.SearchQuery)
	if len(hits) == 0 {
		sb.WriteString(pal.muted.Render("  No matching passages or Story Bible notes."))
		return sb.String()
	}
	listLimit := max(minListRows, min(maxSearchResultShown, innerHeight-searchChromeLines))
	cursor := clampIndex(st.SearchIdx, len(hits))
	start, end := windowRange(cursor, len(hits), listLimit)
	var rows []string
	for i := start; i < end; i++ {
		h := hits[i]
		line := fmt.Sprintf("  %s — %s", h.Title, h.Snippet)
		if i == cursor {
			rows = append(rows, pal.selectedRow.Render("▶ "+strings.TrimSpace(line)))
		} else {
			rows = append(rows, pal.muted.Render(line))
		}
	}
	innerWidth := max(minProseWidth-proseGutterWidth, colWidth-proseGutterWidth)
	sb.WriteString(pal.card.Width(innerWidth).Render(strings.Join(rows, "\n")))
	return sb.String()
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
