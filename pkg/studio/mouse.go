package studio

import (
	"fmt"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	lipgloss "charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

const (
	scrollbarGutter         = 2
	statsBodyHeaderLines    = 2
	panelPadTopRows         = 1
	bibleHeaderRowIdx       = 4
	outlineHeaderRowIdx     = 4
	searchHeaderRowIdx      = 4
	statsPacingRowsOffset   = 6
	statsTimelineRowsOffset = 6
	statsDeltaHeaderOffset  = 11
	corkboardCardHeight     = 3
	corkboardCardHeightSyn  = 4
	spineHeaderOffset       = 3
	corkboardMaxHintLen     = 11
)

type xHitSpan struct {
	start int
	end   int
}

func (s xHitSpan) contains(x int) bool {
	return x >= s.start && x < s.end
}

func buildScrollbarColumn(
	pal studioPalette,
	trackH, totalItems, winStart, winCount, cursor int,
) []string {
	if trackH <= 0 {
		return nil
	}
	thumbH := trackH
	thumbTop := 0
	if totalItems > 1 {
		if totalItems > winCount && winCount > 0 {
			thumbH = clampRange(trackH*winCount/totalItems, 1, max(1, trackH-1))
			maxStart := max(1, totalItems-winCount)
			thumbTop = clampRange(winStart*(trackH-thumbH)/maxStart, 0, trackH-thumbH)
		} else {
			thumbH = 1
			thumbTop = clampRange(cursor*(trackH-1)/max(1, totalItems-1), 0, trackH-1)
		}
	}
	out := make([]string, trackH)
	for i := range trackH {
		if i >= thumbTop && i < thumbTop+thumbH {
			out[i] = pal.cursorBar.Render("┃")
		} else {
			out[i] = pal.progEmpty.Render("│")
		}
	}
	return out
}

func attachListScrollbar(
	pal studioPalette,
	rows []string,
	innerW, totalItems, winStart, activeCursor, selectedRowIdx int,
) []string {
	if len(rows) == 0 {
		return nil
	}
	contentW := max(1, innerW-scrollbarGutter)
	barCol := buildScrollbarColumn(pal, len(rows), totalItems, winStart, len(rows), activeCursor)
	out := make([]string, len(rows))
	for i, row := range rows {
		trimmed := row
		if lipgloss.Width(trimmed) > contentW {
			trimmed = ansi.Truncate(trimmed, contentW, "…")
		}
		if i == selectedRowIdx {
			out[i] = paintSurfaceRow(trimmed, pal.colors.BgSelected, contentW) + " " + barCol[i]
			continue
		}
		pad := max(0, contentW-lipgloss.Width(trimmed))
		out[i] = trimmed + strings.Repeat(" ", pad) + " " + barCol[i]
	}
	return out
}

func attachViewportScrollbar(
	pal studioPalette,
	viewContent string,
	vpWidth, totalLines, yOffset, availLines, cursor, totalItems int,
) string {
	lines := strings.Split(viewContent, "\n")
	if len(lines) == 0 {
		return viewContent
	}
	totalCount := totalLines
	winStart := yOffset
	winCount := availLines
	active := yOffset
	if totalLines <= availLines && totalItems > 1 {
		totalCount = totalItems
		winStart = 0
		winCount = totalItems
		active = cursor
	}
	barCol := buildScrollbarColumn(pal, len(lines), totalCount, winStart, winCount, active)
	contentW := max(1, vpWidth-scrollbarGutter)
	out := make([]string, len(lines))
	for i, line := range lines {
		if lipgloss.Width(line) > contentW {
			line = ansi.Truncate(line, contentW, "…")
		}
		pad := max(0, contentW-lipgloss.Width(line))
		out[i] = line + strings.Repeat(" ", pad) + " " + barCol[i]
	}
	return strings.Join(out, "\n")
}

func topBarTitleLimit(width int) int {
	limit := titleMaxRunes
	if width > 0 && width < wideProgressThreshold {
		limit = max(titleMinRunes, titleMaxRunes-(wideProgressThreshold-width)/bibleColSplitDivisor)
	}
	if width > 0 && width <= defaultWidth {
		limit = min(limit, titleMinRunes)
	}
	return limit
}

func topBarInteractiveBounds(
	pal studioPalette,
	title string,
	snap *DataSnapshot,
	st ViewState,
	width int,
) ([]xHitSpan, xHitSpan, xHitSpan) {
	colLbl := pal.widthBadge.Render("col:" + FormatColumnWidthLabel(st.ColumnWidth, width))
	followLbl := pal.followOff.Render("follow:OFF")
	if st.Follow {
		followLbl = pal.followOn.Render("follow:ON")
	}
	rightParts := []string{colLbl, followLbl}
	if snap != nil && snap.OpenSyncConflicts > 0 {
		rightParts = append(rightParts, pal.conflictTag.Render(fmt.Sprintf("⚠ %d conflict", snap.OpenSyncConflicts)))
	}
	rightW := lipgloss.Width(strings.Join(rightParts, " "))
	rx := max(0, width-rightW)
	colW := lipgloss.Width(colLbl)
	followW := lipgloss.Width(followLbl)
	colSpan := xHitSpan{start: rx, end: rx + colW}
	followSpan := xHitSpan{start: rx + colW + 1, end: rx + colW + 1 + followW}

	tabs := topBarTabs(width)
	prefixW := lipgloss.Width(pal.brand.Render("✦ STUDIO")) + 1 +
		lipgloss.Width(pal.header.Render(truncateRunes(title, topBarTitleLimit(width)))) + 1
	maxLeft := max(0, width-rightW-1)
	x := prefixW
	tabSpans := make([]xHitSpan, len(tabs))
	for i, t := range tabs {
		rendered := pal.tabIdle.Render(t.label)
		if st.View == t.mode {
			rendered = pal.tabActive.Render(t.label)
		}
		w := lipgloss.Width(rendered)
		if x < maxLeft {
			tabSpans[i] = xHitSpan{start: x, end: min(x+w, maxLeft)}
		}
		x += w + 1
	}
	return tabSpans, colSpan, followSpan
}

func subBarLayerPillBounds(pal studioPalette, st ViewState) []xHitSpan {
	x := lipgloss.Width(pal.muted.Render("Layers:")) + 1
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
	spans := make([]xHitSpan, 0, len(layerDefs)+bibleColSplitDivisor)
	for _, ld := range layerDefs {
		pill := pal.layerOff.Render(" " + ld.key + " ")
		if HasLayer(st.Layers, ld.layer) {
			pill = pal.layerOn.Render("[" + ld.key + "]")
		}
		w := lipgloss.Width(pill)
		spans = append(spans, xHitSpan{start: x, end: x + w})
		x += w + 1
	}
	revPill := pal.layerOff.Render(" v:review ")
	if st.QuickReview && st.View == ViewManuscript {
		revPill = pal.reviewActive.Render("[v:REVIEW]")
	}
	rw := lipgloss.Width(revPill)
	spans = append(spans, xHitSpan{start: x, end: x + rw})
	x += rw + 1

	zenPill := pal.layerOff.Render(" z:zen ")
	if st.ZenMode {
		zenPill = pal.reviewActive.Render("[z:ZEN]")
	}
	zw := lipgloss.Width(zenPill)
	spans = append(spans, xHitSpan{start: x, end: x + zw})
	return spans
}

func (m *Model) handleMouseClick(msg tea.MouseClickMsg) (tea.Model, tea.Cmd) {
	m.confirmDiscard = false
	if m.state.PaletteOpen {
		m.clearCanvasSelection()
		return m.handlePaletteMouseClick(msg)
	}
	if m.state.AssetPreviewOpen {
		m.clearCanvasSelection()
		return m.handleLightboxMouseClick(msg)
	}
	if isManuscriptEditMode(m.state.EditMode) && !m.state.DraftPaused {
		m.clearCanvasSelection()
		if m.handleEditorMouseClick(msg) {
			return m, nil
		}
	}
	if msg.Button != tea.MouseLeft || m.hasActiveModalInput() {
		m.clearCanvasSelection()
		return m, nil
	}
	m.clearCanvasSelection()
	m.state.StatusBanner = ""
	pal, width, colWidth, innerHeight := measureInnerHeight(m.snap, m.state)

	if !m.state.ZenMode {
		if m.handleTopChromeClick(msg.X, msg.Y, pal, width) {
			m.state.LeaderPrefix = nil
			m.syncMode()
			m.keepManuscriptCursorVisible()
			m.broadcastFocus()
			return m, m.syncAssetPreviews()
		}
	}
	bodyY := 0
	if !m.state.ZenMode {
		bodyY = measureTopChromeLines(m.snap, width)
	}
	var cmd tea.Cmd
	if msg.Y >= bodyY && msg.Y < bodyY+innerHeight {
		handled, preserveScroll, bodyCmd := m.handleBodyClick(msg.X, msg.Y-bodyY, pal, width, colWidth, innerHeight)
		if handled {
			m.state.LeaderPrefix = nil
			m.syncMode()
			if !preserveScroll {
				m.keepManuscriptCursorVisible()
			}
			m.broadcastFocus()
			cmd = bodyCmd
		}
	}
	if rect, ok := m.resolveReadOnlyDragSurface(msg.X, msg.Y); ok {
		msgCopy := msg
		m.pendingCanvasClick = &msgCopy
		m.pendingCanvasRect = rect
	}
	return m, cmd
}

func (m *Model) handleLightboxMouseClick(msg tea.MouseClickMsg) (tea.Model, tea.Cmd) {
	if msg.Button != tea.MouseLeft {
		return m, nil
	}
	_, width, _, innerHeight := measureInnerHeight(m.snap, m.state)
	bodyTop := 0
	if !m.state.ZenMode {
		bodyTop = measureTopChromeLines(m.snap, width)
	}
	cardX, cardY, cardW, cardH := computeLightboxBounds(width, innerHeight)
	cardBottom := min(innerHeight, cardY+cardH)
	insideCard := msg.X >= cardX && msg.X < cardX+cardW &&
		msg.Y >= bodyTop+cardY && msg.Y < bodyTop+cardBottom
	if !insideCard {
		m.state.AssetPreviewOpen = false
		return m, m.syncAssetPreviews()
	}
	return m, nil
}

func (m *Model) handlePaletteMouseClick(msg tea.MouseClickMsg) (tea.Model, tea.Cmd) {
	if msg.Button != tea.MouseLeft {
		return m, nil
	}
	_, width, _, innerHeight := measureInnerHeight(m.snap, m.state)
	bodyY := 0
	if !m.state.ZenMode {
		bodyY = measureTopChromeLines(m.snap, width)
	}
	b := computePaletteBounds(m.state.PaletteEntries, m.state.PaletteIdx, width, innerHeight)
	relY := msg.Y - bodyY
	cardBottom := min(innerHeight, b.topPad+b.cardH)
	insideCard := msg.X >= b.leftPad && msg.X < b.leftPad+b.cardW && relY >= b.topPad && relY < cardBottom
	if !insideCard {
		return m, m.closeCommandPalette(true)
	}
	rowOffset := relY - b.firstRowY
	if len(m.state.PaletteEntries) > 0 && rowOffset >= 0 && rowOffset < b.visibleEnd-b.visibleStart {
		m.state.PaletteIdx = b.visibleStart + rowOffset
		return m, m.runSelectedPaletteEntry()
	}
	return m, nil
}

func (m *Model) hasActiveModalInput() bool {
	return (m.state.EditMode != EditNone && !m.state.DraftPaused) || m.state.PromptMode != PromptNone ||
		m.state.AssetPreviewOpen || m.bibleFilterInput.Focused() || m.searchInput.Focused() || m.jumpInput.Focused()
}

func (m *Model) moveEditorToRuneOffset(off int) {
	row, col := runeOffsetToRowCol(m.editor.Value(), off)
	moveTextareaCursor(&m.editor, row, col)
}

func (m *Model) handleEditorMouseClick(msg tea.MouseClickMsg) bool {
	m.editorMouseDragging = false
	bounds, ok := m.editorViewportBounds()
	if !ok || !bounds.contains(msg.X, msg.Y) {
		return false
	}
	vlines := buildEditorVisualLines(m.editor.Value(), m.editor.Width())
	off := visualPosToRuneOffset(vlines, m.editor.ScrollYOffset()+(msg.Y-bounds.y), msg.X-bounds.x)

	switch msg.Button {
	case tea.MouseMiddle:
		if !m.editorSel.hasRange() {
			m.moveEditorToRuneOffset(off)
		}
		text, err := m.activeClipboard().Read()
		if err != nil || text == "" {
			if !m.editorSel.hasRange() {
				m.editorUndo.inTypingRun = false
				m.editorUndo.syncBase(m.editor.Value(), off, m.editorSel)
				m.confirmEscSingle = false
			}
			m.state.StatusBanner = clipboardEmptyBanner
			m.updateEditorLivePreview()
			return true
		}
		m.state.StatusBanner = ""
		m.insertEditorPastedText(text)
		return true
	case tea.MouseLeft:
		m.moveEditorToRuneOffset(off)
		m.editorSel = editorSelection{active: false, anchor: off, head: off}
		m.editorMouseDragging = true
		m.editorUndo.inTypingRun = false
		m.editorUndo.syncBase(m.editor.Value(), off, m.editorSel)
		m.confirmEscSingle = false
		m.state.StatusBanner = ""
		m.updateEditorLivePreview()
		return true
	default:
		return false
	}
}

func (m *Model) handleEditorMouseMotion(msg tea.MouseMotionMsg) bool {
	if !m.editorMouseDragging {
		return false
	}
	if msg.Button != tea.MouseLeft {
		m.editorMouseDragging = false
		return false
	}
	bounds, ok := m.editorViewportBounds()
	if !ok {
		m.editorMouseDragging = false
		return false
	}
	vlines := buildEditorVisualLines(m.editor.Value(), m.editor.Width())
	switch {
	case msg.Y < bounds.y:
		edgeOff := visualPosToRuneOffset(vlines, m.editor.ScrollYOffset(), 0)
		m.moveEditorToRuneOffset(edgeOff)
		m.editor.CursorUp()
		ensureTextareaCursorVisible(&m.editor)
	case msg.Y >= bounds.y+bounds.h:
		bottomVisRow := m.editor.ScrollYOffset() + max(1, m.editor.Height()) - 1
		edgeOff := visualPosToRuneOffset(vlines, bottomVisRow, 0)
		m.moveEditorToRuneOffset(edgeOff)
		m.editor.CursorDown()
		ensureTextareaCursorVisible(&m.editor)
	}
	clampedX := clampRange(msg.X, bounds.x, bounds.x+bounds.w)
	clampedY := clampRange(msg.Y, bounds.y, bounds.y+bounds.h-1)
	off := visualPosToRuneOffset(vlines, m.editor.ScrollYOffset()+(clampedY-bounds.y), clampedX-bounds.x)

	m.moveEditorToRuneOffset(off)
	m.editorSel.head = off
	m.editorSel.active = m.editorSel.anchor != off
	m.updateEditorLivePreview()
	return true
}

func (m *Model) handleMouseMotion(msg tea.MouseMotionMsg) (tea.Model, tea.Cmd) {
	if m.handleEditorMouseMotion(msg) {
		return m, nil
	}
	m.handleCanvasMouseMotion(msg)
	return m, nil
}

func (m *Model) handleMouseRelease(_ tea.MouseReleaseMsg) (tea.Model, tea.Cmd) {
	m.editorMouseDragging = false
	if m.state.CanvasSel.dragging {
		m.state.CanvasSel.dragging = false
		m.pendingCanvasClick = nil
		text := extractCanvasSelectionText(
			m.pendingCanvasRect.plainLines,
			m.pendingCanvasRect.paraBreaks,
			m.state.CanvasSel,
		)
		if text == "" {
			m.state.CanvasSel = canvasDragState{}
			return m, nil
		}
		cmd := m.activeClipboard().Copy(text)
		m.state.StatusBanner = "Copied selection (" + formatTextMeasure(text) + ")"
		return m, cmd
	}
	m.pendingCanvasClick = nil
	return m, nil
}

func (m *Model) handleCanvasMouseMotion(msg tea.MouseMotionMsg) bool {
	if !m.state.CanvasSel.dragging && m.pendingCanvasClick == nil {
		return false
	}
	if msg.Button != tea.MouseLeft {
		m.clearCanvasSelection()
		return false
	}
	if !m.state.CanvasSel.dragging {
		if msg.X == m.pendingCanvasClick.X && msg.Y == m.pendingCanvasClick.Y {
			return false
		}
		m.exitVisualMode()
		rect := m.pendingCanvasRect
		startLine := clampRange(rect.scrollOff+(m.pendingCanvasClick.Y-rect.y), 0, max(0, rect.totalLines-1))
		startCol := clampRange(m.pendingCanvasClick.X-rect.x, 0, rect.w)
		m.state.CanvasSel = canvasDragState{
			surface:   rect.surface,
			active:    true,
			dragging:  true,
			startLine: startLine,
			startCol:  startCol,
		}
	}
	rect := m.pendingCanvasRect
	if msg.Y < rect.y {
		m.autoScrollCanvasSurface(-1)
	} else if msg.Y >= rect.y+rect.h {
		m.autoScrollCanvasSurface(1)
	}
	rect = m.pendingCanvasRect
	clampedY := clampRange(msg.Y, rect.y, rect.y+rect.h-1)
	clampedX := clampRange(msg.X, rect.x, rect.x+rect.w)
	m.state.CanvasSel.endLine = clampRange(rect.scrollOff+(clampedY-rect.y), 0, max(0, rect.totalLines-1))
	m.state.CanvasSel.endCol = clampedX - rect.x
	return true
}

func (m *Model) autoScrollCanvasSurface(delta int) {
	rect := &m.pendingCanvasRect
	maxOff := max(0, rect.totalLines-rect.h)
	nextOff := clampRange(rect.scrollOff+delta, 0, maxOff)
	if nextOff == rect.scrollOff {
		return
	}
	rect.scrollOff = nextOff
	switch rect.surface {
	case canvasSurfaceManuscript:
		m.state.ManualScroll = true
		m.state.ScrollOffset = nextOff
	case canvasSurfaceReference:
		m.state.RefManualScroll = true
		m.state.RefScrollOffset = nextOff
	case canvasSurfaceBible:
		m.state.BibleScrollOffset = nextOff
	case canvasSurfaceNone:
	}
}

func (m *Model) resolveReadOnlyDragSurface(x, y int) (canvasSurfaceRect, bool) {
	if m.snap == nil || m.state.PaletteOpen || m.state.AssetPreviewOpen || m.hasActiveModalInput() {
		return canvasSurfaceRect{}, false
	}
	pal, width, colWidth, innerHeight := measureInnerHeight(m.snap, m.state)
	bodyY := 0
	if !m.state.ZenMode {
		bodyY = measureTopChromeLines(m.snap, width)
	}
	switch m.state.View {
	case ViewManuscript:
		return m.resolveManuscriptSurfaceAt(pal, x, y, width, colWidth, innerHeight, bodyY)
	case ViewReference:
		rect, ok := m.resolveReferenceDragRect(pal, 0, width, innerHeight, bodyY)
		if ok && rect.contains(x, y) {
			return rect, true
		}
		return canvasSurfaceRect{}, false
	case ViewBible:
		rect, ok := resolveBibleDossierDragRect(pal, m.snap, m.state, width, colWidth, innerHeight, bodyY)
		if ok && rect.contains(x, y) {
			return rect, true
		}
		return canvasSurfaceRect{}, false
	case ViewOutline, ViewStats, ViewSearch:
		return canvasSurfaceRect{}, false
	default:
		return canvasSurfaceRect{}, false
	}
}

func (m *Model) resolveManuscriptSurfaceAt(
	pal studioPalette,
	x, y, width, colWidth, innerHeight, bodyY int,
) (canvasSurfaceRect, bool) {
	if !isSplitLayoutActive(m.state, width) {
		rect, ok := m.resolveSingleManuscriptDragRect(pal, width, colWidth, innerHeight, bodyY)
		if ok && rect.contains(x, y) {
			return rect, true
		}
		return canvasSurfaceRect{}, false
	}
	leftW, rightW, ok := SplitRewriteWidths(width)
	if !ok {
		return canvasSurfaceRect{}, false
	}
	var rect canvasSurfaceRect
	var resolved bool
	if x < leftW {
		rect, resolved = m.resolveReferenceDragRect(pal, 0, leftW, innerHeight, bodyY)
	} else {
		rect, resolved = m.resolveSplitRightManuscriptDragRect(pal, leftW, rightW, innerHeight, bodyY)
	}
	if resolved && rect.contains(x, y) {
		return rect, true
	}
	return canvasSurfaceRect{}, false
}

func (m *Model) resolveSingleManuscriptDragRect(
	pal studioPalette,
	width, colWidth, innerHeight, bodyY int,
) (canvasSurfaceRect, bool) {
	if isShowingManuscriptDraft(m.state) || len(m.snap.Scenes) == 0 {
		return canvasSurfaceRect{}, false
	}
	sIdx := clampIndex(m.state.SceneIdx, len(m.snap.Scenes))
	sv := m.snap.Scenes[sIdx]
	if len(sv.Scene.Paragraphs) == 0 {
		return canvasSurfaceRect{}, false
	}
	showSpine := m.state.SpineOpen && !m.state.ZenMode && width >= spineSplitMinWidth
	spineW := resolveSpineWidth(width)
	proseOriginX := 0
	proseTotalW := width
	if showSpine {
		proseOriginX = spineW + proseGutterWidth
		proseTotalW = max(minProseWidth, width-spineW-proseGutterWidth)
	}
	var headerLines, drawerLines int
	if !m.state.ZenMode {
		_, headerLines = renderManuscriptHeader(pal, sv, m.state, colWidth)
		drawerLines = countLines(renderManuscriptDrawers(pal, m.snap, m.state, sIdx, colWidth))
	}
	leftPad, rightMargin, sideAnnotations := manuscriptMarginLayout(proseTotalW, colWidth, m.state)
	vp, _, availLines, _ := buildManuscriptViewportWithLayout(
		pal, sv, m.state, colWidth, innerHeight, headerLines, drawerLines, rightMargin, sideAnnotations,
	)
	proseWidth := manuscriptProseWidth(colWidth, m.state.ZenMode, sideAnnotations)
	allLines, _, _, _ := buildManuscriptProseLines(
		pal, sv, m.state, proseWidth, colWidth, rightMargin, sideAnnotations,
	)
	plainLines, paraBreaks := buildCanvasPlainLines(allLines, proseGutterWidth, proseWidth)
	colLeft := centerBlockLeftPad(proseTotalW, colWidth)
	if sideAnnotations {
		colLeft = leftPad
	}
	return canvasSurfaceRect{
		surface:    canvasSurfaceManuscript,
		x:          proseOriginX + colLeft + proseGutterWidth,
		y:          bodyY + headerLines,
		w:          proseWidth,
		h:          availLines,
		scrollOff:  vp.YOffset(),
		totalLines: len(allLines),
		plainLines: plainLines,
		paraBreaks: paraBreaks,
	}, true
}

func (m *Model) resolveSplitRightManuscriptDragRect(
	pal studioPalette,
	leftW, rightW, innerHeight, bodyY int,
) (canvasSurfaceRect, bool) {
	if isShowingManuscriptDraft(m.state) || len(m.snap.Scenes) == 0 {
		return canvasSurfaceRect{}, false
	}
	sIdx := clampIndex(m.state.SceneIdx, len(m.snap.Scenes))
	sv := m.snap.Scenes[sIdx]
	if len(sv.Scene.Paragraphs) == 0 {
		return canvasSurfaceRect{}, false
	}
	rightBodyH := max(1, innerHeight-1)
	rightColW := resolveColumnWidth(rightW, m.state.ColumnWidth)
	lay := buildSplitManuscriptViewport(pal, m.snap, sv, m.state, sIdx, rightW, rightColW, rightBodyH)
	_, rightMargin, sideAnnotations := splitRightMarginLayout(rightW, rightColW, m.state)
	proseWidth := manuscriptProseWidth(rightColW, m.state.ZenMode, sideAnnotations)
	allLines, _, _, _ := buildManuscriptProseLines(
		pal, sv, m.state, proseWidth, rightColW, rightMargin, sideAnnotations,
	)
	plainLines, paraBreaks := buildCanvasPlainLines(allLines, proseGutterWidth, proseWidth)
	colLeft := centerBlockLeftPad(rightW, rightColW)
	if lay.sideAnnotations {
		colLeft = lay.leftPad
	}
	visH := min(lay.availLines, max(0, rightBodyH-lay.headerLines))
	return canvasSurfaceRect{
		surface:    canvasSurfaceManuscript,
		x:          leftW + splitGutterWidth + colLeft + proseGutterWidth,
		y:          bodyY + 1 + lay.headerLines,
		w:          proseWidth,
		h:          visH,
		scrollOff:  lay.vp.YOffset(),
		totalLines: len(allLines),
		plainLines: plainLines,
		paraBreaks: paraBreaks,
	}, true
}

func (m *Model) resolveReferenceDragRect(
	pal studioPalette,
	paneOriginX, paneW, innerHeight, bodyY int,
) (canvasSurfaceRect, bool) {
	if m.state.RefTab != RefTabProse {
		return canvasSurfaceRect{}, false
	}
	opts := refOptsFromState(m.snap, m.state, m.isRefPaneFocused())
	if !opts.Resolved.HasScene || len(opts.Resolved.Scene.Paragraphs) == 0 {
		return canvasSurfaceRect{}, false
	}
	if paneW <= 0 {
		paneW = defaultWidth
	}
	paneH := max(refPaneMinHeight, innerHeight)
	bodyH := max(1, paneH-refPaneHeaderLines)
	var diffRes DiffResult
	if opts.DiffEnabled && !opts.Filter.Active() {
		diffRes = DiffWords(sceneBaselinePlain(opts.Resolved.Scene), opts.LivePlain)
	}
	colW := min(paneW, resolveColumnWidth(paneW, opts.ColumnWidth))
	proseWidth := max(1, colW-proseGutterWidth-scrollbarGutter)
	bodyLines, _, _, _ := buildRefProseContent(pal, opts, diffRes, proseWidth)
	availLines := bodyH
	if !opts.ZenMode && len(bodyLines) > bodyH && bodyH > 1 {
		availLines = bodyH - 1
	}
	scrollOff := clampRange(opts.ScrollOffset, 0, max(0, len(bodyLines)-availLines))
	plainLines, paraBreaks := buildCanvasPlainLines(bodyLines, proseGutterWidth, proseWidth)
	colLeft := centerBlockLeftPad(paneW, colW)
	return canvasSurfaceRect{
		surface:    canvasSurfaceReference,
		x:          paneOriginX + colLeft + proseGutterWidth,
		y:          bodyY + refPaneHeaderLines,
		w:          proseWidth,
		h:          availLines,
		scrollOff:  scrollOff,
		totalLines: len(bodyLines),
		plainLines: plainLines,
		paraBreaks: paraBreaks,
	}, true
}

func (m *Model) handleTopChromeClick(x, y int, pal studioPalette, width int) bool {
	switch y {
	case 0:
		return m.handleTopBarRowClick(x, pal, width)
	case 1:
		return m.handleSubBarRowClick(x, pal)
	default:
		return false
	}
}

func (m *Model) handleTopBarRowClick(x int, pal studioPalette, width int) bool {
	title := "Untitled"
	if m.snap != nil && m.snap.Project != nil && m.snap.Project.Manifest.Title != "" {
		title = m.snap.Project.Manifest.Title
	}
	tabSpans, colSpan, followSpan := topBarInteractiveBounds(pal, title, m.snap, m.state, width)
	if colSpan.contains(x) {
		m.cycleColumnWidth()
		m.configureEditorSize(m.state.Width, m.state.Height, m.state.ColumnWidth)
		m.realignOrClampRefScroll()
		return true
	}
	if followSpan.contains(x) {
		m.state.Follow = !m.state.Follow
		return true
	}
	tabs := topBarTabs(width)
	for i, sp := range tabSpans {
		if sp.contains(x) {
			m.setView(tabs[i].mode)
			return true
		}
	}
	return false
}

func (m *Model) handleSubBarRowClick(x int, pal studioPalette) bool {
	spans := subBarLayerPillBounds(pal, m.state)
	layers := []DisplayLayer{LayerEntities, LayerAttribution, LayerComments, LayerTags, LayerLint}
	for i, layer := range layers {
		if spans[i].contains(x) {
			m.state.Layers = ToggleLayer(m.state.Layers, layer)
			if layer == LayerLint && HasLayer(m.state.Layers, LayerLint) {
				m.snap.EnsureLint(m.state.SceneIdx)
			}
			if layer == LayerEntities {
				m.refreshRefMentions()
			}
			return true
		}
	}
	if spans[len(layers)].contains(x) {
		m.toggleQuickReviewMode()
		return true
	}
	if spans[len(layers)+1].contains(x) {
		m.toggleZenMode()
		return true
	}
	return false
}

func (m *Model) toggleQuickReviewMode() {
	m.clearCanvasSelection()
	m.exitVisualMode()
	if m.state.View != ViewManuscript {
		m.state.View = ViewManuscript
		m.state.QuickReview = true
	} else {
		m.state.QuickReview = !m.state.QuickReview
	}
	if m.state.QuickReview {
		m.state.Layers = EnsureLayer(EnsureLayer(m.state.Layers, LayerTags), LayerComments)
		if isModalPreset(m.state) {
			m.state.StatusBanner = "quick review ON (s:SLOW  u:CONFUSING  y:CLUNKY  c:comment  " +
				"r:resolve  x:clear  n/p:tag nav  Esc/v:exit)"
		} else {
			m.state.StatusBanner = "quick review ON (s:SLOW  u:CONFUSING  y:CLUNKY  c:comment  R:resolve  X:clear)"
		}
	} else {
		m.state.StatusBanner = "quick review OFF"
	}
	m.syncMode()
}

func centeredSpanLeftPad(termWidth, spanW int) int {
	if termWidth <= spanW+1 {
		return 0
	}
	return max(0, (termWidth-spanW)/bibleColSplitDivisor)
}

func (m *Model) handleBodyClick(
	x, relY int,
	pal studioPalette,
	width, colWidth, innerHeight int,
) (bool, bool, tea.Cmd) {
	if m.snap == nil {
		return false, false, nil
	}
	switch m.state.View {
	case ViewStats:
		return m.handleStatsClick(x, relY, pal, width, colWidth), false, nil
	case ViewBible:
		handled, cmd := m.handleBibleClick(x, relY, pal, width, colWidth, innerHeight)
		return handled, false, cmd
	case ViewOutline:
		return m.handleOutlineClick(x, relY, width, colWidth, innerHeight), false, nil
	case ViewSearch:
		return m.handleSearchClick(x, relY, width, colWidth, innerHeight), false, nil
	case ViewManuscript:
		return m.handleManuscriptClick(x, relY, pal, width, colWidth, innerHeight)
	case ViewReference:
		return m.handleReferenceBodyClick(x, relY, pal, width, innerHeight, true), true, nil
	case ViewMatter:
		return m.handleMatterClick(x, relY, pal, width, colWidth, innerHeight), false, nil
	}
	return false, false, nil
}

func (m *Model) handleStatsClick(x, relY int, pal studioPalette, width, colWidth int) bool {
	m.snap.EnsureStats()
	spanW := wideSurfaceWidth(width, colWidth, m.state.CustomWidthSet)
	leftPad := centeredSpanLeftPad(width, spanW)
	if relY == 0 {
		tab0Lbl := " 1·Overview & Pacing "
		tab1Lbl := fmt.Sprintf(" 2·Trends & Snapshots (%d) ", len(m.snap.Snapshots))
		w0 := lipgloss.Width(pal.tabIdle.Render(tab0Lbl))
		w1 := lipgloss.Width(pal.tabIdle.Render(tab1Lbl))
		if x >= leftPad && x < leftPad+w0 {
			m.state.StatsTab = 0
			return true
		}
		if x >= leftPad+w0+1 && x < leftPad+w0+1+w1 {
			m.state.StatsTab = 1
			return true
		}
		if m.state.StatsTab == 0 && x >= leftPad+spanW-colMarginPad*corkboardCols {
			m.state.StatsExpandChaps = !m.state.StatsExpandChaps
			return true
		}
		return false
	}
	if m.state.StatsTab == 1 {
		return m.handleStatsTrendsClick(x, relY, width, spanW, leftPad)
	}
	if spanW < splitViewMinWidth {
		return false
	}
	qW := (spanW - proseGutterWidth) / bibleColSplitDivisor
	rightStart := leftPad + qW + proseGutterWidth
	if x < rightStart || x >= leftPad+spanW {
		return false
	}
	if relY == statsPacingRowsOffset-proseGutterWidth {
		m.state.StatsExpandChaps = !m.state.StatsExpandChaps
		return true
	}
	chaps := aggregateChapterStats(m.snap)
	if len(chaps) == 0 {
		return false
	}
	cursor := clampIndex(m.state.StatsChapIdx, len(chaps))
	start, end := 0, len(chaps)
	if !m.state.StatsExpandChaps && len(chaps) > pacingChapterLimit {
		start, end = windowRange(cursor, len(chaps), pacingChapterLimit)
	}
	idx := relY - statsPacingRowsOffset
	if idx < 0 || idx >= end-start {
		return false
	}
	clicked := start + idx
	if clicked == m.state.StatsChapIdx {
		m.activateStatsChapter()
		return true
	}
	m.state.StatsChapIdx = clicked
	return true
}

func (m *Model) handleStatsTrendsClick(x, relY, _, spanW, leftPad int) bool {
	if spanW < splitViewMinWidth {
		return false
	}
	leftW := resolveOutlineListWidth(spanW)
	rightStart := leftPad + leftW + proseGutterWidth
	if x >= leftPad && x < leftPad+leftW && len(m.snap.Snapshots) > 0 {
		cursor := clampIndex(m.state.StatsSnapIdx, len(m.snap.Snapshots))
		start, end := windowRange(cursor, len(m.snap.Snapshots), pacingChapterLimit)
		idx := relY - statsTimelineRowsOffset
		if idx >= 0 && idx < end-start {
			m.state.StatsSnapIdx = start + idx
			return true
		}
		return false
	}
	if x >= rightStart && x < leftPad+spanW && len(m.snap.Snapshots) > 0 {
		chrono := orderedChronoSnapshots(m.snap.Snapshots)
		sel := chrono[clampIndex(m.state.StatsSnapIdx, len(chrono))]
		rep := m.snap.EnsureSnapshotComparison(sel.Name)
		if rep == nil || len(rep.UnitDeltas) == 0 {
			return false
		}
		cursor := clampIndex(m.state.StatsChapIdx, len(rep.UnitDeltas))
		start, end := 0, len(rep.UnitDeltas)
		if !m.state.StatsExpandChaps && len(rep.UnitDeltas) > pacingChapterLimit {
			start, end = windowRange(cursor, len(rep.UnitDeltas), pacingChapterLimit)
		}
		idx := relY - statsDeltaHeaderOffset
		if idx >= 0 && idx < end-start {
			m.state.StatsChapIdx = start + idx
			return true
		}
	}
	return false
}

func (m *Model) selectBibleNote(noteIdx int) tea.Cmd {
	m.clearCanvasSelection()
	if noteIdx != m.state.NoteIdx {
		m.state.AssetIdx = 0
	}
	m.state.NoteIdx = noteIdx
	m.state.BibleLinkIdx = 0
	m.state.BibleScrollOffset = 0
	return m.syncAssetPreviews()
}

func (m *Model) handleBibleClick(x, relY int, pal studioPalette, width, colWidth, innerHeight int) (bool, tea.Cmd) {
	if len(m.snap.Notes) == 0 {
		return false, nil
	}
	spanW := wideSurfaceWidth(width, colWidth, m.state.CustomWidthSet)
	leftPad := centeredSpanLeftPad(width, spanW)
	filtered := m.snap.FilterNoteIndices(m.state.BibleFilter)
	if len(filtered) == 0 {
		return false, nil
	}
	if spanW >= splitViewMinWidth {
		listW := resolveBibleListWidth(spanW)
		if x >= leftPad && x < leftPad+listW {
			nIdx := clampIndex(m.state.NoteIdx, len(m.snap.Notes))
			filteredPos := max(0, slices.Index(filtered, nIdx))
			listRows := max(minListRows, innerHeight-corkboardCardMaxLines-proseGutterWidth-1)
			start, end := windowRange(filteredPos, len(filtered), listRows)
			idx := relY - bibleHeaderRowIdx
			if idx >= 0 && idx < end-start {
				return true, m.selectBibleNote(filtered[start+idx])
			}
			return false, nil
		}
		rightStart := leftPad + listW + proseGutterWidth
		if x >= rightStart && x < leftPad+spanW && relY >= panelPadTopRows {
			return m.handleBibleDetailClick(pal, relY-panelPadTopRows, filtered, width, colWidth, innerHeight)
		}
		return false, nil
	}
	if relY >= 1 && relY <= bibleListCompactRows {
		nIdx := clampIndex(m.state.NoteIdx, len(m.snap.Notes))
		filteredPos := max(0, slices.Index(filtered, nIdx))
		start, end := windowRange(filteredPos, len(filtered), min(bibleListCompactRows, maxListItems))
		idx := relY - 1
		if idx >= 0 && idx < end-start {
			return true, m.selectBibleNote(filtered[start+idx])
		}
	}
	return false, nil
}

func (m *Model) handleBibleDetailClick(
	pal studioPalette,
	cardRelY int,
	filtered []int,
	width, colWidth, innerHeight int,
) (bool, tea.Cmd) {
	activeNote, hasActive, vpColW, maxCardLines := resolveBibleViewportMetrics(
		pal, m.snap, m.state, filtered, width, colWidth, innerHeight,
	)
	if !hasActive {
		return false, nil
	}
	vp, _, availLines := buildBibleViewport(pal, m.snap, m.state, activeNote, vpColW, maxCardLines)
	if cardRelY < 0 || cardRelY >= availLines {
		return false, nil
	}
	lineIdx := vp.YOffset() + cardRelY
	contentW := max(minProseWidth-cardBorderPad-scrollbarGutter, vpColW-proseGutterWidth-cardBorderPad-scrollbarGutter)
	formLines := buildBibleFormLines(pal, m.snap, m.state, activeNote, contentW)

	if handled, cmd := m.handleBibleAssetRowClick(activeNote.ID, formLines, lineIdx); handled {
		return true, cmd
	}

	links := m.snap.LinkedEntitiesForNote(activeNote.ID)
	if len(links) == 0 {
		return false, nil
	}
	relHdrIdx := -1
	for i, l := range formLines {
		clean := ansi.Strip(l)
		if strings.HasPrefix(clean, "▸ Relationships:") || strings.HasPrefix(clean, "▾ Relationships:") {
			relHdrIdx = i
			break
		}
	}
	if relHdrIdx < 0 {
		return false, nil
	}
	if lineIdx == relHdrIdx {
		m.clearCanvasSelection()
		m.state.BibleLinksExpanded = !m.state.BibleLinksExpanded
		return true, nil
	}
	if m.state.BibleLinksExpanded {
		selLink := clampIndex(m.state.BibleLinkIdx, len(links))
		start, end := windowRange(selLink, len(links), min(bibleLinksWindowSize, len(links)))
		rowOffset := lineIdx - (relHdrIdx + 1)
		if rowOffset >= 0 && rowOffset < end-start {
			clicked := start + rowOffset
			if clicked == m.state.BibleLinkIdx {
				m.activateCurrentItem(false)
				return true, m.syncAssetPreviews()
			}
			m.state.BibleLinkIdx = clicked
			return true, nil
		}
	}
	return false, nil
}

func (m *Model) handleBibleAssetRowClick(noteID string, formLines []string, lineIdx int) (bool, tea.Cmd) {
	noteAssets := m.snap.AssetsForTarget(noteID)
	if len(noteAssets) == 0 {
		return false, nil
	}
	assetsHeader := fmt.Sprintf("Assets (%d)", len(noteAssets))
	assetsHdrIdx := -1
	for i, line := range slices.Backward(formLines) {
		if strings.TrimSpace(ansi.Strip(line)) == assetsHeader {
			assetsHdrIdx = i
			break
		}
	}
	if assetsHdrIdx < 0 {
		return false, nil
	}
	rowIdx := lineIdx - (assetsHdrIdx + 1)
	if rowIdx < 0 || rowIdx >= len(noteAssets) {
		return false, nil
	}
	if rowIdx == clampIndex(m.state.AssetIdx, len(noteAssets)) {
		return true, m.openAssetLightbox()
	}
	m.state.AssetIdx = rowIdx
	return true, m.syncAssetPreviews()
}

func (m *Model) handleOutlineClick(x, relY, width, colWidth, innerHeight int) bool {
	if len(m.snap.Scenes) == 0 {
		return false
	}
	spanW := wideSurfaceWidth(width, colWidth, m.state.CustomWidthSet)
	leftPad := centeredSpanLeftPad(width, spanW)
	if m.state.OutlineCorkboard && spanW >= corkboardMinWidth {
		return m.handleOutlineCorkboardClick(x, relY, spanW, leftPad)
	}
	if spanW >= splitViewMinWidth {
		return m.handleOutlineSplitClick(x, relY, spanW, leftPad, innerHeight)
	}
	listLimit := max(minListRows, min(maxListItems, innerHeight-outlineChromeLines))
	cursor := clampIndex(m.state.OutlineIdx, len(m.snap.Scenes))
	start, end := windowRange(cursor, len(m.snap.Scenes), listLimit)
	idx := relY - proseGutterWidth
	if idx >= 0 && idx < end-start {
		return m.selectOutlineScene(start + idx)
	}
	return false
}

func (m *Model) selectOutlineScene(idx int) bool {
	if idx != m.state.SceneIdx && m.hasDirtySceneRewrite() {
		m.state.StatusBanner = dirtyRewriteGuardBanner
		return false
	}
	sceneChanged := idx != m.state.SceneIdx
	if sceneChanged {
		m.clearCanvasSelection()
	}
	m.state.OutlineIdx = idx
	m.state.SceneIdx = idx
	m.state.ParaIdx = 0
	m.state.ScrollOffset = 0
	if sceneChanged {
		m.refreshRefPaneState(true)
	}
	return true
}

func (m *Model) handleOutlineSplitClick(x, relY, spanW, leftPad, innerHeight int) bool {
	listW := resolveOutlineListWidth(spanW)
	if x < leftPad || x >= leftPad+listW {
		return false
	}
	if relY == outlineHeaderRowIdx-proseGutterWidth && x < leftPad+proseGutterWidth+corkboardMaxHintLen {
		m.state.OutlineCorkboard = true
		return true
	}
	listLimit := max(minListRows, innerHeight-corkboardCardMaxLines-proseGutterWidth)
	cursor := clampIndex(m.state.OutlineIdx, len(m.snap.Scenes))
	start, end := windowRange(cursor, len(m.snap.Scenes), listLimit)
	idx := relY - outlineHeaderRowIdx
	if idx < 0 || idx >= end-start {
		return false
	}
	clicked := start + idx
	if clicked == m.state.OutlineIdx {
		m.activateCurrentItem(false)
		return true
	}
	return m.selectOutlineScene(clicked)
}

func (m *Model) handleOutlineCorkboardClick(x, relY, spanW, leftPad int) bool {
	if relY < corkboardCardMaxLines {
		return false
	}
	gapsTotal := proseGutterWidth * (corkboardCols - 1)
	colW := (spanW - gapsTotal) / corkboardCols
	actIdx := -1
	for a := range corkboardCols {
		colStart := leftPad + a*(colW+proseGutterWidth)
		if x >= colStart && x < colStart+colW {
			actIdx = a
			break
		}
	}
	if actIdx < 0 {
		return false
	}
	var sceneIndices []int
	for i, sv := range m.snap.Scenes {
		actBucket := 0
		switch sv.ActName {
		case actTwoLabel:
			actBucket = 1
		case actThreeLabel:
			actBucket = actTwoID
		}
		if actBucket == actIdx {
			sceneIndices = append(sceneIndices, i)
		}
	}
	if len(sceneIndices) == 0 {
		return false
	}
	cursor := clampIndex(m.state.OutlineIdx, len(m.snap.Scenes))
	posInBucket := max(0, slices.Index(sceneIndices, cursor))
	start, end := windowRange(posInBucket, len(sceneIndices), corkboardMaxPerAct)
	curY := corkboardCardMaxLines
	for _, scIdx := range sceneIndices[start:end] {
		cardH := corkboardCardHeight
		if strings.TrimSpace(m.snap.Scenes[scIdx].Sheet.Synopsis) != "" {
			cardH = corkboardCardHeightSyn
		}
		if relY >= curY && relY < curY+cardH-1 {
			return m.selectOutlineScene(scIdx)
		}
		curY += cardH
	}
	return false
}

func (m *Model) handleSearchClick(x, relY, width, colWidth, innerHeight int) bool {
	hits := m.snap.SearchLocal(m.state.SearchQuery)
	if len(hits) == 0 {
		return false
	}
	spanW := wideSurfaceWidth(width, colWidth, m.state.CustomWidthSet)
	if spanW < splitViewMinWidth {
		return false
	}
	leftPad := centeredSpanLeftPad(width, spanW)
	listW := resolveSearchListWidth(spanW)
	if x < leftPad || x >= leftPad+listW {
		return false
	}
	listLimit := max(minListRows, innerHeight-corkboardCardMaxLines-proseGutterWidth)
	cursor := clampIndex(m.state.SearchIdx, len(hits))
	start, end := windowRange(cursor, len(hits), listLimit)
	idx := relY - searchHeaderRowIdx
	if idx < 0 || idx >= end-start {
		return false
	}
	clicked := start + idx
	if clicked == m.state.SearchIdx {
		m.activateCurrentItem(false)
		return true
	}
	m.state.SearchIdx = clicked
	return true
}

func (m *Model) handleManuscriptClick(
	x, relY int,
	pal studioPalette,
	width, colWidth, innerHeight int,
) (bool, bool, tea.Cmd) {
	if isSplitLayoutActive(m.state, width) {
		return m.handleSplitManuscriptClick(x, relY, pal, width, innerHeight)
	}
	if len(m.snap.Scenes) == 0 {
		return false, false, nil
	}
	showSpine := m.state.SpineOpen && !m.state.ZenMode && width >= spineSplitMinWidth
	spineW := resolveSpineWidth(width)
	if showSpine && x < spineW {
		if relY == panelPadTopRows {
			m.state.SpineOpen = false
			return true, false, nil
		}
		return m.jumpSpineRowAt(relY), false, nil
	}
	if showSpine && x < spineW+proseGutterWidth {
		return false, false, nil
	}
	if isShowingManuscriptDraft(m.state) {
		return false, false, nil
	}
	sIdx := clampIndex(m.state.SceneIdx, len(m.snap.Scenes))
	sv := m.snap.Scenes[sIdx]
	if len(sv.Scene.Paragraphs) == 0 {
		return false, false, nil
	}
	proseTotalW := width
	if showSpine {
		proseTotalW = max(minProseWidth, width-spineW-proseGutterWidth)
	}
	var headerLines, drawerLines int
	if !m.state.ZenMode {
		_, headerLines = renderManuscriptHeader(pal, sv, m.state, colWidth)
		drawerLines = countLines(renderManuscriptDrawers(pal, m.snap, m.state, sIdx, colWidth))
	}
	_, epLines := renderSceneEpigraphSection(pal, sv, colWidth)
	headerLines += epLines
	vp, _, availLines, _, _, spans := buildManuscriptViewportWithSpans(
		pal, sv, m.state, proseTotalW, colWidth, innerHeight, headerLines, drawerLines,
	)
	proseRelY := relY - headerLines
	if proseRelY < 0 || proseRelY >= availLines {
		return false, false, nil
	}
	if pIdx, ok := findParaAtLine(spans, vp.YOffset()+proseRelY); ok {
		m.state.ParaIdx = pIdx
		m.state.ManualScroll = true
		m.state.ScrollOffset = vp.YOffset()
		m.alignRefScrollIfSynced()
		return true, true, nil
	}
	return false, false, nil
}

func (m *Model) handleSplitManuscriptClick(
	x, relY int,
	pal studioPalette,
	width, innerHeight int,
) (bool, bool, tea.Cmd) {
	if relY < 0 || relY >= innerHeight {
		return false, false, nil
	}
	leftW, rightW, ok := SplitRewriteWidths(width)
	if !ok {
		return false, false, nil
	}
	if x < leftW {
		wasFocused := m.state.FocusPane == PaneLeft
		if !wasFocused {
			m.exitVisualMode()
		}
		m.state.FocusPane = PaneLeft
		m.handleReferenceBodyClick(x, relY, pal, leftW, innerHeight, wasFocused)
		return true, true, nil
	}
	if x < leftW+splitGutterWidth {
		return false, false, nil
	}
	if m.state.FocusPane != PaneRight {
		m.exitVisualMode()
	}
	m.state.FocusPane = PaneRight
	if m.state.DraftPaused && isFullSceneEditMode(m.state.EditMode) {
		return true, false, m.resumeSceneRewrite()
	}
	m.handleSplitRightProseClick(relY, pal, rightW, innerHeight)
	return true, true, nil
}

func (m *Model) handleSplitRightProseClick(relY int, pal studioPalette, rightW, innerHeight int) {
	if isShowingManuscriptDraft(m.state) || relY < 1 || len(m.snap.Scenes) == 0 {
		return
	}
	sIdx := clampIndex(m.state.SceneIdx, len(m.snap.Scenes))
	sv := m.snap.Scenes[sIdx]
	if len(sv.Scene.Paragraphs) == 0 {
		return
	}
	rightColW := resolveColumnWidth(rightW, m.state.ColumnWidth)
	lay := buildSplitManuscriptViewport(
		pal, m.snap, sv, m.state, sIdx, rightW, rightColW, max(1, innerHeight-1),
	)
	proseRelY := (relY - 1) - lay.headerLines
	if proseRelY < 0 || proseRelY >= lay.availLines {
		return
	}
	if pIdx, ok := findParaAtLine(lay.spans, lay.vp.YOffset()+proseRelY); ok {
		m.state.ParaIdx = pIdx
		m.state.ManualScroll = true
		m.state.ScrollOffset = lay.vp.YOffset()
		m.alignRefScrollIfSynced()
	}
}

func (m *Model) handleReferenceBodyClick(
	x, relY int,
	pal studioPalette,
	paneW, innerHeight int,
	wasFocused bool,
) bool {
	if relY < 0 || relY >= innerHeight {
		return false
	}
	if relY == 0 {
		tabs := [refTabCount]RefTab{RefTabProse, RefTabFeedback, RefTabContext}
		spans := refTabHitSpans(pal, wasFocused, m.state.RefTab)
		for i, sp := range spans {
			if i < len(tabs) && sp.contains(x) {
				m.setRefTab(tabs[i])
				return true
			}
		}
		return false
	}
	if relY < refPaneHeaderLines {
		return false
	}
	if m.state.RefTab == RefTabProse {
		return m.handleReferenceProseClick(relY, pal, paneW, innerHeight)
	}
	if m.state.RefTab == RefTabFeedback {
		return m.handleReferenceFeedbackClick(relY, pal, paneW, innerHeight)
	}
	return false
}

func (m *Model) handleReferenceProseClick(relY int, pal studioPalette, paneW, innerHeight int) bool {
	if !m.state.RefResolved.HasScene || len(m.state.RefResolved.Scene.Paragraphs) == 0 {
		return false
	}
	totalLines, availLines, spans := measureReferencePane(
		pal, m.snap, refOptsFromState(m.snap, m.state, m.isRefPaneFocused()), paneW, innerHeight,
	)
	proseRelY := relY - refPaneHeaderLines
	if proseRelY < 0 || proseRelY >= availLines {
		return false
	}
	scrollOff := clampRange(m.state.RefScrollOffset, 0, max(0, totalLines-availLines))
	if pIdx, ok := findParaAtLine(spans, scrollOff+proseRelY); ok {
		m.state.RefParaIdx = pIdx
		m.state.RefManualScroll = true
		m.state.RefScrollOffset = scrollOff
		return true
	}
	return false
}

func (m *Model) handleReferenceFeedbackClick(relY int, pal studioPalette, paneW, innerHeight int) bool {
	if m.snap == nil || len(m.snap.Scenes) == 0 {
		return false
	}
	availLines := max(1, innerHeight-refPaneHeaderLines)
	contentW := max(1, paneW-scrollbarGutter)
	sv := m.snap.Scenes[clampIndex(m.state.SceneIdx, len(m.snap.Scenes))]
	starts, ends, totalLines := refFeedbackItemLineBounds(pal, sv, m.state.RefFeedbackIdx, contentW)
	if len(starts) == 0 {
		return false
	}
	scrollOff := clampRange(m.state.RefScrollOffset, 0, max(0, totalLines-availLines))
	lineIdx := scrollOff + (relY - refPaneHeaderLines)
	for i := range starts {
		if lineIdx >= starts[i] && lineIdx < ends[i] {
			m.state.RefFeedbackIdx = i
			return true
		}
	}
	return false
}

func (m *Model) jumpSpineRowAt(relY int) bool {
	sIdx := clampIndex(m.state.SceneIdx, len(m.snap.Scenes))
	curChap := m.snap.Scenes[sIdx].ChapterNum
	chapRows := collectDistinctChapterNums(m.snap.Scenes)
	start, end := windowRange(max(0, slices.Index(chapRows, curChap)), len(chapRows), maxListItems)
	rowY := spineHeaderOffset
	for _, cNum := range chapRows[start:end] {
		if cNum != curChap {
			if relY == rowY {
				if first := m.snap.FindChapterNumFirstScene(cNum); first >= 0 {
					m.jumpToSceneIndex(first, 0)
					return true
				}
			}
			rowY++
			continue
		}
		rowY++
		for i, sc := range m.snap.Scenes {
			if sc.ChapterNum != curChap {
				continue
			}
			if relY == rowY {
				m.jumpToSceneIndex(i, 0)
				return true
			}
			rowY++
		}
	}
	return false
}

func collectDistinctChapterNums(scenes []SceneViewData) []int {
	var out []int
	seen := make(map[int]bool)
	for _, item := range scenes {
		if !seen[item.ChapterNum] {
			seen[item.ChapterNum] = true
			out = append(out, item.ChapterNum)
		}
	}
	return out
}

func (m *Model) handleMouseWheelMsg(msg tea.MouseWheelMsg) (tea.Model, tea.Cmd) {
	if m.state.PaletteOpen {
		if len(m.state.PaletteEntries) > 0 {
			delta := 1
			if msg.Button == tea.MouseWheelUp {
				delta = -1
			}
			m.state.PaletteIdx = clampIndex(m.state.PaletteIdx+delta, len(m.state.PaletteEntries))
		}
		return m, nil
	}
	if m.state.AssetPreviewOpen {
		if msg.Button == tea.MouseWheelDown {
			return m, m.stepAsset(1)
		}
		if msg.Button == tea.MouseWheelUp {
			return m, m.stepAsset(-1)
		}
		return m, nil
	}
	if m.hasActiveModalInput() {
		return m, nil
	}
	delta := 1
	if msg.Button == tea.MouseWheelUp {
		delta = -1
	}
	var cmd tea.Cmd
	switch m.state.View {
	case ViewManuscript:
		m.handleManuscriptWheel(msg, delta)
	case ViewBible:
		cmd = m.handleBibleWheel(msg, delta)
	case ViewOutline:
		if m.snap != nil && len(m.snap.Scenes) > 0 {
			m.moveOutlineCursor(delta, scopePara)
		}
	case ViewStats:
		m.handleStatsWheel(msg.X, delta)
	case ViewSearch:
		if m.snap != nil {
			hits := m.snap.SearchLocal(m.state.SearchQuery)
			if len(hits) > 0 {
				m.state.SearchIdx = clampIndex(m.state.SearchIdx+delta, len(hits))
			}
		}
	case ViewReference:
		m.scrollRefPane(delta)
	case ViewMatter:
		m.handleMatterWheel(delta)
	}
	m.broadcastFocus()
	return m, cmd
}

func (m *Model) handleManuscriptWheel(msg tea.MouseWheelMsg, delta int) {
	if m.snap == nil || len(m.snap.Scenes) == 0 {
		return
	}
	width := max(defaultWidth, m.state.Width)
	if isSplitLayoutActive(m.state, width) {
		if leftW, _, ok := SplitRewriteWidths(width); ok && msg.X < leftW {
			m.scrollRefPane(delta)
			return
		}
	}
	if m.state.SpineOpen && !m.state.ZenMode && width >= spineSplitMinWidth && msg.X < resolveSpineWidth(width) {
		m.stepScene(delta)
		m.keepManuscriptCursorVisible()
		return
	}
	m.stepPara(delta)
	m.keepManuscriptCursorVisible()
}

func (m *Model) handleBibleWheel(msg tea.MouseWheelMsg, delta int) tea.Cmd {
	if m.snap == nil || len(m.snap.Notes) == 0 {
		return nil
	}
	pal, width, colWidth, innerHeight := measureInnerHeight(m.snap, m.state)
	spanW := wideSurfaceWidth(width, colWidth, m.state.CustomWidthSet)
	if spanW < splitViewMinWidth {
		m.moveBibleCursor(delta, scopePara)
		return m.syncAssetPreviews()
	}
	leftPad := centeredSpanLeftPad(width, spanW)
	listW := resolveBibleListWidth(spanW)
	if msg.X >= leftPad && msg.X < leftPad+listW {
		m.moveBibleCursor(delta, scopePara)
		return m.syncAssetPreviews()
	}
	topLines := 0
	if !m.state.ZenMode {
		topLines = measureTopChromeLines(m.snap, width)
	}
	m.handleBibleRightWheel(pal, msg.Y, topLines, width, colWidth, innerHeight, delta)
	return nil
}

func (m *Model) handleBibleRightWheel(
	pal studioPalette,
	mouseY, topLines, width, colWidth, innerHeight, delta int,
) {
	if m.state.BibleLinksExpanded {
		filtered := m.snap.FilterNoteIndices(m.state.BibleFilter)
		activeNote, hasActive, vpColW, maxCardLines := resolveBibleViewportMetrics(
			pal, m.snap, m.state, filtered, width, colWidth, innerHeight,
		)
		if hasActive {
			vp, _, _ := buildBibleViewport(pal, m.snap, m.state, activeNote, vpColW, maxCardLines)
			lineIdx := vp.YOffset() + (mouseY - topLines - panelPadTopRows)
			contentW := max(
				minProseWidth-cardBorderPad-scrollbarGutter,
				vpColW-proseGutterWidth-cardBorderPad-scrollbarGutter,
			)
			formLines := buildBibleFormLines(pal, m.snap, m.state, activeNote, contentW)
			if isOverBibleRelTree(formLines, lineIdx) {
				m.stepBibleLink(delta)
				return
			}
		}
	}
	m.scrollLine(delta)
}

func isOverBibleRelTree(formLines []string, lineIdx int) bool {
	for i, l := range formLines {
		clean := ansi.Strip(l)
		if strings.HasPrefix(clean, "▾ Relationships:") {
			return lineIdx >= i
		}
	}
	return false
}

func (m *Model) handleStatsWheel(x, delta int) {
	m.snap.EnsureStats()
	if m.state.StatsTab == 1 {
		width := max(defaultWidth, m.state.Width)
		colWidth := resolveColumnWidth(width, m.state.ColumnWidth)
		spanW := wideSurfaceWidth(width, colWidth, m.state.CustomWidthSet)
		leftPad := centeredSpanLeftPad(width, spanW)
		leftW := resolveOutlineListWidth(spanW)
		if spanW >= splitViewMinWidth && x >= leftPad+leftW+proseGutterWidth {
			chaps := aggregateChapterStats(m.snap)
			if len(chaps) > 0 {
				m.state.StatsChapIdx = clampIndex(m.state.StatsChapIdx+delta, len(chaps))
			}
			return
		}
		if len(m.snap.Snapshots) > 0 {
			m.state.StatsSnapIdx = clampIndex(m.state.StatsSnapIdx+delta, len(m.snap.Snapshots))
		}
		return
	}
	chaps := aggregateChapterStats(m.snap)
	if len(chaps) > 0 {
		m.state.StatsChapIdx = clampIndex(m.state.StatsChapIdx+delta, len(chaps))
	}
}
