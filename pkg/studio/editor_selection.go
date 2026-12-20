package studio

import (
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	lipgloss "charm.land/lipgloss/v2"
	rw "github.com/mattn/go-runewidth"
	"github.com/rivo/uniseg"

	"github.com/darkliquid/novel/pkg/storage"
)

const (
	editorUndoCap            = 128
	editorUndoCoalesceWindow = 800 * time.Millisecond
	wrapMarkerCopies         = 2
	editorCardTextTopOffset  = 4
	clipboardEmptyBanner     = "clipboard is empty"
)

type screenRect struct {
	x int
	y int
	w int
	h int
}

func (r screenRect) contains(x, y int) bool {
	return x >= r.x && x < r.x+r.w && y >= r.y && y < r.y+r.h
}

type editorSelection struct {
	active bool
	anchor int
	head   int
}

func (s editorSelection) hasRange() bool {
	return s.active && s.anchor != s.head
}

func (s editorSelection) bounds(totalRunes int) (int, int) {
	a := clampRange(s.anchor, 0, totalRunes)
	b := clampRange(s.head, 0, totalRunes)
	if a > b {
		a, b = b, a
	}
	return a, b
}

type editorUndoSnapshot struct {
	value  string
	cursor int
	sel    editorSelection
}

type editorUndoStack struct {
	undoBuf      []editorUndoSnapshot
	redoBuf      []editorUndoSnapshot
	lastTypingAt time.Time
	inTypingRun  bool
	currentBase  editorUndoSnapshot
	hasBase      bool
}

func (u *editorUndoStack) reset(val string, cursor int, sel editorSelection) {
	clear(u.undoBuf)
	clear(u.redoBuf)
	u.undoBuf = u.undoBuf[:0]
	u.redoBuf = u.redoBuf[:0]
	u.inTypingRun = false
	u.lastTypingAt = time.Time{}
	u.currentBase = editorUndoSnapshot{value: val, cursor: cursor, sel: sel}
	u.hasBase = true
}

func (u *editorUndoStack) pushBoundary(before editorUndoSnapshot) {
	u.inTypingRun = false
	u.lastTypingAt = time.Time{}
	if len(u.redoBuf) > 0 {
		clear(u.redoBuf)
		u.redoBuf = u.redoBuf[:0]
	}
	if len(u.undoBuf) > 0 && u.undoBuf[len(u.undoBuf)-1].value == before.value &&
		u.undoBuf[len(u.undoBuf)-1].cursor == before.cursor {
		return
	}
	u.undoBuf = append(u.undoBuf, before)
	if len(u.undoBuf) > editorUndoCap {
		copy(u.undoBuf, u.undoBuf[len(u.undoBuf)-editorUndoCap:])
		clear(u.undoBuf[editorUndoCap:])
		u.undoBuf = u.undoBuf[:editorUndoCap]
	}
}

func (u *editorUndoStack) recordTyping(afterVal string, afterCursor int, isBreak bool, now time.Time) {
	if len(u.redoBuf) > 0 {
		clear(u.redoBuf)
		u.redoBuf = u.redoBuf[:0]
	}
	if !u.hasBase {
		u.currentBase = editorUndoSnapshot{value: "", cursor: 0}
		u.hasBase = true
	}
	isDeletion := len(afterVal) < len(u.currentBase.value)
	timedOut := u.inTypingRun && !u.lastTypingAt.IsZero() && now.Sub(u.lastTypingAt) > editorUndoCoalesceWindow
	if !u.inTypingRun || isDeletion || timedOut {
		u.pushBoundary(u.currentBase)
	}
	u.inTypingRun = !isBreak && !isDeletion
	u.currentBase = editorUndoSnapshot{value: afterVal, cursor: afterCursor}
	u.lastTypingAt = now
}

func (u *editorUndoStack) syncBase(val string, cursor int, sel editorSelection) {
	u.currentBase = editorUndoSnapshot{value: val, cursor: cursor, sel: sel}
	u.hasBase = true
}

func (u *editorUndoStack) undo(curVal string, curCursor int, curSel editorSelection) (editorUndoSnapshot, bool) {
	if len(u.undoBuf) == 0 {
		return editorUndoSnapshot{}, false
	}
	u.inTypingRun = false
	lastIdx := len(u.undoBuf) - 1
	last := u.undoBuf[lastIdx]
	clear(u.undoBuf[lastIdx:])
	u.undoBuf = u.undoBuf[:lastIdx]
	u.redoBuf = append(u.redoBuf, editorUndoSnapshot{value: curVal, cursor: curCursor, sel: curSel})
	u.currentBase = last
	u.hasBase = true
	return last, true
}

func (u *editorUndoStack) redo(curVal string, curCursor int, curSel editorSelection) (editorUndoSnapshot, bool) {
	if len(u.redoBuf) == 0 {
		return editorUndoSnapshot{}, false
	}
	u.inTypingRun = false
	lastIdx := len(u.redoBuf) - 1
	next := u.redoBuf[lastIdx]
	clear(u.redoBuf[lastIdx:])
	u.redoBuf = u.redoBuf[:lastIdx]
	u.undoBuf = append(u.undoBuf, editorUndoSnapshot{value: curVal, cursor: curCursor, sel: curSel})
	u.currentBase = next
	u.hasBase = true
	return next, true
}

type editorVisualLine struct {
	logicalRow int
	startRune  int
	endRune    int
	runes      []rune
}

// buildEditorVisualLines mirrors bubbles/v2/textarea's wrap algorithm so visual-row highlighting
// and mouse click/drag hit-testing match rendered characters 1-for-1 across soft wraps and CJK/wide runes.
func buildEditorVisualLines(val string, width int) []editorVisualLine {
	w := max(1, width)
	logical := strings.Split(val, "\n")
	out := make([]editorVisualLine, 0, len(logical))
	baseOffset := 0
	for lIdx, lStr := range logical {
		lRunes := []rune(lStr)
		wrapped := wrapTextareaRunes(lRunes, w)
		consumed := 0
		for _, wr := range wrapped {
			// Strip the synthetic trailing space appended to the last wrapped row by textarea.wrap.
			rem := len(lRunes) - consumed
			actualLen := min(len(wr), rem)
			out = append(out, editorVisualLine{
				logicalRow: lIdx,
				startRune:  baseOffset + consumed,
				endRune:    baseOffset + consumed + actualLen,
				runes:      lRunes[consumed : consumed+actualLen],
			})
			consumed += actualLen
		}
		baseOffset += len(lRunes) + 1
	}
	return out
}

func wrapTextareaRunes(runes []rune, width int) [][]rune {
	lines := [][]rune{{}}
	var word []rune
	row := 0
	spaces := 0
	for _, r := range runes {
		if unicode.IsSpace(r) {
			spaces++
		} else {
			word = append(word, r)
		}
		if spaces > 0 {
			if uniseg.StringWidth(string(lines[row]))+uniseg.StringWidth(string(word))+spaces > width {
				row++
				lines = append(lines, []rune{})
			}
			lines[row] = append(lines[row], word...)
			lines[row] = append(lines[row], []rune(strings.Repeat(" ", spaces))...)
			spaces = 0
			word = nil
			continue
		}
		lastCharLen := rw.RuneWidth(word[len(word)-1])
		if uniseg.StringWidth(string(word))+lastCharLen > width {
			if len(lines[row]) > 0 {
				row++
				lines = append(lines, []rune{})
			}
			lines[row] = append(lines[row], word...)
			word = nil
		}
	}
	if uniseg.StringWidth(string(lines[row]))+uniseg.StringWidth(string(word))+spaces >= width {
		lines = append(lines, []rune{})
		row++
	}
	lines[row] = append(lines[row], word...)
	lines[row] = append(lines[row], []rune(strings.Repeat(" ", spaces+1))...)
	return lines
}

func visualPosToRuneOffset(vlines []editorVisualLine, visRow, visCol int) int {
	if len(vlines) == 0 {
		return 0
	}
	rIdx := clampRange(visRow, 0, len(vlines)-1)
	vl := vlines[rIdx]
	if visCol <= 0 {
		return vl.startRune
	}
	colAcc := 0
	for i, r := range vl.runes {
		w := max(1, rw.RuneWidth(r))
		if colAcc+w > visCol {
			return vl.startRune + i
		}
		colAcc += w
	}
	return vl.endRune
}

func renderEditorViewWithSelection(
	pal studioPalette,
	val string,
	sel editorSelection,
	scrollY, width, height int,
	cursorOffset int,
	focused bool,
	fallbackView string,
) string {
	if !sel.hasRange() {
		return fallbackView
	}
	runes := []rune(val)
	startOff, endOff := sel.bounds(len(runes))
	if startOff >= endOff {
		return fallbackView
	}
	vlines := buildEditorVisualLines(val, width)
	selStyle := lipgloss.NewStyle().
		Background(lipgloss.Color(pal.colors.BgSelected)).
		Foreground(lipgloss.Color(pal.colors.FgBright))
	curStyle := lipgloss.NewStyle().
		Background(lipgloss.Color(pal.colors.Accent)).
		Foreground(lipgloss.Color(pal.colors.BgCanvas))
	textStyle := lipgloss.NewStyle().Foreground(lipgloss.Color(pal.colors.FgPrimary))

	visHeight := max(1, height)
	visWidth := max(1, width)
	rows := make([]string, 0, visHeight)
	for i := range visHeight {
		vIdx := scrollY + i
		if vIdx < 0 || vIdx >= len(vlines) {
			rows = append(rows, strings.Repeat(" ", visWidth))
			continue
		}
		isLogicalEOL := vIdx+1 >= len(vlines) || vlines[vIdx+1].logicalRow != vlines[vIdx].logicalRow
		rows = append(rows, renderSelectedVisualLine(
			vlines[vIdx], isLogicalEOL, startOff, endOff, cursorOffset, focused, visWidth,
			textStyle, selStyle, curStyle,
		))
	}
	return strings.Join(rows, "\n")
}

func renderSelectedVisualLine(
	vl editorVisualLine,
	isLogicalEOL bool,
	startOff, endOff, cursorOffset int,
	focused bool,
	width int,
	textStyle, selStyle, curStyle lipgloss.Style,
) string {
	var sb strings.Builder
	usedW := 0
	for i, r := range vl.runes {
		off := vl.startRune + i
		ch := string(r)
		usedW += max(1, rw.RuneWidth(r))
		switch {
		case focused && off == cursorOffset:
			sb.WriteString(curStyle.Render(ch))
		case off >= startOff && off < endOff:
			sb.WriteString(selStyle.Render(ch))
		default:
			sb.WriteString(textStyle.Render(ch))
		}
	}
	eolOff := vl.endRune
	if isLogicalEOL && usedW < width {
		switch {
		case focused && cursorOffset == eolOff:
			sb.WriteString(curStyle.Render(" "))
			usedW++
		case eolOff >= startOff && eolOff < endOff:
			sb.WriteString(selStyle.Render(" "))
			usedW++
		}
	}
	if pad := width - usedW; pad > 0 {
		sb.WriteString(strings.Repeat(" ", pad))
	}
	return sb.String()
}

func (m *Model) currentEditorRuneOffset() int {
	return rowColToRuneOffset(m.editor.Value(), m.editor.Line(), m.editor.Column())
}

func (m *Model) setEditorValueAndCursor(val string, runeOffset int) {
	m.editor.SetValue(val)
	row, col := runeOffsetToRowCol(val, runeOffset)
	moveTextareaCursor(&m.editor, row, col)
}

func (m *Model) clearEditorSelection() {
	m.editorSel = editorSelection{}
}

func (m *Model) selectedEditorText() string {
	if !m.editorSel.hasRange() {
		return ""
	}
	runes := []rune(m.editor.Value())
	a, b := m.editorSel.bounds(len(runes))
	return string(runes[a:b])
}

func (m *Model) replaceEditorRange(startOff, endOff int, replacement string) {
	val := m.editor.Value()
	before := editorUndoSnapshot{value: val, cursor: m.currentEditorRuneOffset(), sel: m.editorSel}
	m.editorUndo.pushBoundary(before)

	runes := []rune(val)
	a := clampRange(startOff, 0, len(runes))
	b := clampRange(endOff, a, len(runes))
	repRunes := []rune(replacement)

	next := make([]rune, 0, len(runes)-(b-a)+len(repRunes))
	next = append(next, runes[:a]...)
	next = append(next, repRunes...)
	next = append(next, runes[b:]...)

	newVal := string(next)
	newCursor := a + len(repRunes)
	m.clearEditorSelection()
	m.setEditorValueAndCursor(newVal, newCursor)
	m.editorUndo.syncBase(newVal, newCursor, editorSelection{})
	m.confirmEscSingle = false
	m.updateEditorLivePreview()
}

func (m *Model) insertEditorPastedText(text string) {
	clean := sanitizeClipboardText(text)
	if clean == "" {
		return
	}
	if m.editorSel.hasRange() {
		runes := []rune(m.editor.Value())
		a, b := m.editorSel.bounds(len(runes))
		m.replaceEditorRange(a, b, clean)
		return
	}
	off := m.currentEditorRuneOffset()
	m.replaceEditorRange(off, off, clean)
}

func (m *Model) insertEditorMarker(marker string) {
	before := editorUndoSnapshot{
		value:  m.editor.Value(),
		cursor: m.currentEditorRuneOffset(),
		sel:    m.editorSel,
	}
	m.editorUndo.pushBoundary(before)
	m.editor.InsertString(marker)
	m.editorUndo.syncBase(m.editor.Value(), m.currentEditorRuneOffset(), m.editorSel)
	m.confirmEscSingle = false
	m.updateEditorLivePreview()
}

func (m *Model) wrapEditorSelection(marker string) bool {
	if !m.editorSel.hasRange() {
		return false
	}
	val := m.editor.Value()
	before := editorUndoSnapshot{value: val, cursor: m.currentEditorRuneOffset(), sel: m.editorSel}
	m.editorUndo.pushBoundary(before)

	runes := []rune(val)
	a, b := m.editorSel.bounds(len(runes))
	mRunes := []rune(marker)
	next := make([]rune, 0, len(runes)+len(mRunes)*wrapMarkerCopies)
	next = append(next, runes[:a]...)
	next = append(next, mRunes...)
	next = append(next, runes[a:b]...)
	next = append(next, mRunes...)
	next = append(next, runes[b:]...)

	newVal := string(next)
	innerStart := a + len(mRunes)
	innerEnd := b + len(mRunes)
	m.setEditorValueAndCursor(newVal, innerEnd)
	m.editorSel = editorSelection{active: true, anchor: innerStart, head: innerEnd}
	m.editorUndo.syncBase(newVal, innerEnd, m.editorSel)
	m.confirmEscSingle = false
	m.updateEditorLivePreview()
	return true
}

func (m *Model) handleEditorSelectionOrClipboardKey(msg tea.KeyPressMsg) (tea.Cmd, bool) {
	if cmd, handled := m.handleEditorClipboardUndoKey(msg); handled {
		m.confirmEscSingle = false
		return cmd, true
	}
	if handled := m.handleEditorShiftSelectKey(msg); handled {
		m.confirmEscSingle = false
		m.editorUndo.inTypingRun = false
		m.updateEditorLivePreview()
		return nil, true
	}
	return m.handleEditorActiveSelectionEditKey(msg)
}

func (m *Model) handleEditorClipboardUndoKey(msg tea.KeyPressMsg) (tea.Cmd, bool) {
	switch {
	case key.Matches(msg, m.keys.EditorSelectAll):
		val := m.editor.Value()
		total := utf8.RuneCountInString(val)
		row, col := runeOffsetToRowCol(val, total)
		moveTextareaCursor(&m.editor, row, col)
		m.editorSel = editorSelection{active: total > 0, anchor: 0, head: total}
		m.editorUndo.inTypingRun = false
		m.updateEditorLivePreview()
		return nil, true
	case key.Matches(msg, m.keys.EditorCopy):
		if !m.editorSel.hasRange() {
			return nil, true
		}
		sel := m.selectedEditorText()
		cmd := m.activeClipboard().Copy(sel)
		m.state.StatusBanner = formatCopiedBanner(sel)
		return cmd, true
	case key.Matches(msg, m.keys.EditorCut):
		if !m.editorSel.hasRange() {
			return nil, true
		}
		sel := m.selectedEditorText()
		cmd := m.activeClipboard().Copy(sel)
		runes := []rune(m.editor.Value())
		a, b := m.editorSel.bounds(len(runes))
		m.replaceEditorRange(a, b, "")
		m.state.StatusBanner = "Cut " + formatTextMeasure(sel)
		return cmd, true
	case key.Matches(msg, m.keys.EditorPaste):
		text, err := m.activeClipboard().Read()
		if err != nil || text == "" {
			m.state.StatusBanner = clipboardEmptyBanner
			return nil, true
		}
		m.insertEditorPastedText(text)
		return nil, true
	case key.Matches(msg, m.keys.EditorUndo):
		snap, ok := m.editorUndo.undo(m.editor.Value(), m.currentEditorRuneOffset(), m.editorSel)
		if !ok {
			m.state.StatusBanner = "nothing to undo"
			return nil, true
		}
		m.editorSel = snap.sel
		m.setEditorValueAndCursor(snap.value, snap.cursor)
		m.updateEditorLivePreview()
		return nil, true
	case key.Matches(msg, m.keys.EditorRedo):
		snap, ok := m.editorUndo.redo(m.editor.Value(), m.currentEditorRuneOffset(), m.editorSel)
		if !ok {
			m.state.StatusBanner = "nothing to redo"
			return nil, true
		}
		m.editorSel = snap.sel
		m.setEditorValueAndCursor(snap.value, snap.cursor)
		m.updateEditorLivePreview()
		return nil, true
	default:
		return nil, false
	}
}

func (m *Model) handleEditorShiftSelectKey(msg tea.KeyPressMsg) bool {
	val := m.editor.Value()
	total := utf8.RuneCountInString(val)
	cur := m.currentEditorRuneOffset()
	anchor := cur
	if m.editorSel.active {
		anchor = m.editorSel.anchor
	}
	target, matched := m.applyEditorShiftMotion(msg, val, cur, total)
	if !matched {
		return false
	}
	m.editorSel = editorSelection{active: anchor != target, anchor: anchor, head: target}
	return true
}

func (m *Model) applyEditorShiftMotion(msg tea.KeyPressMsg, val string, cur, total int) (int, bool) {
	switch {
	case key.Matches(msg, m.keys.EditorSelectLeft):
		target := max(0, cur-1)
		row, col := runeOffsetToRowCol(val, target)
		moveTextareaCursor(&m.editor, row, col)
		return target, true
	case key.Matches(msg, m.keys.EditorSelectRight):
		target := min(total, cur+1)
		row, col := runeOffsetToRowCol(val, target)
		moveTextareaCursor(&m.editor, row, col)
		return target, true
	case key.Matches(msg, m.keys.EditorSelectUp):
		m.editor.CursorUp()
		ensureTextareaCursorVisible(&m.editor)
		return m.currentEditorRuneOffset(), true
	case key.Matches(msg, m.keys.EditorSelectDown):
		m.editor.CursorDown()
		ensureTextareaCursorVisible(&m.editor)
		return m.currentEditorRuneOffset(), true
	case key.Matches(msg, m.keys.EditorSelectLineStart):
		m.editor.CursorStart()
		ensureTextareaCursorVisible(&m.editor)
		return m.currentEditorRuneOffset(), true
	case key.Matches(msg, m.keys.EditorSelectLineEnd):
		m.editor.CursorEnd()
		ensureTextareaCursorVisible(&m.editor)
		return m.currentEditorRuneOffset(), true
	case key.Matches(msg, m.keys.EditorSelectWordLeft):
		return m.stepEditorWordTarget(-1), true
	case key.Matches(msg, m.keys.EditorSelectWordRight):
		return m.stepEditorWordTarget(1), true
	case key.Matches(msg, m.keys.EditorSelectSentenceLeft):
		moveEditorSentence(&m.editor, -1)
		return m.currentEditorRuneOffset(), true
	case key.Matches(msg, m.keys.EditorSelectSentenceRight):
		moveEditorSentence(&m.editor, 1)
		return m.currentEditorRuneOffset(), true
	case key.Matches(msg, m.keys.EditorSelectParaUp):
		moveEditorParagraph(&m.editor, -1)
		return m.currentEditorRuneOffset(), true
	case key.Matches(msg, m.keys.EditorSelectParaDown):
		moveEditorParagraph(&m.editor, 1)
		return m.currentEditorRuneOffset(), true
	default:
		return 0, false
	}
}

func (m *Model) stepEditorWordTarget(dir int) int {
	if moveEditorWord(&m.editor, dir) {
		return m.currentEditorRuneOffset()
	}
	lines := strings.Split(m.editor.Value(), "\n")
	row := clampRange(m.editor.Line(), 0, len(lines)-1)
	lineRunes := []rune(lines[row])
	col := clampRange(m.editor.Column(), 0, len(lineRunes))

	if dir < 0 {
		for col > 0 && unicode.IsSpace(lineRunes[col-1]) {
			col--
		}
		for col > 0 && !unicode.IsSpace(lineRunes[col-1]) {
			col--
		}
	} else {
		for col < len(lineRunes) && unicode.IsSpace(lineRunes[col]) {
			col++
		}
		for col < len(lineRunes) && !unicode.IsSpace(lineRunes[col]) {
			col++
		}
	}
	moveTextareaCursor(&m.editor, row, col)
	return m.currentEditorRuneOffset()
}

func (m *Model) handleEditorActiveSelectionEditKey(msg tea.KeyPressMsg) (tea.Cmd, bool) {
	if !m.editorSel.hasRange() {
		return nil, false
	}
	runes := []rune(m.editor.Value())
	a, b := m.editorSel.bounds(len(runes))
	tok := normalizeKeyToken(msg.String())
	switch {
	case tok == keyNameBackspace || tok == keyNameDelete ||
		key.Matches(
			msg,
			m.editor.KeyMap.DeleteCharacterBackward,
			m.editor.KeyMap.DeleteCharacterForward,
			m.keys.EditorDeleteWordBack,
			m.keys.EditorDeleteWordFwd,
		):
		m.replaceEditorRange(a, b, "")
		return nil, true
	case tok == keyNameEnter:
		m.replaceEditorRange(a, b, "\n")
		return nil, true
	case tok == keyNameLeft:
		m.clearEditorSelection()
		row, col := runeOffsetToRowCol(m.editor.Value(), a)
		moveTextareaCursor(&m.editor, row, col)
		m.editorUndo.inTypingRun = false
		m.editorUndo.syncBase(m.editor.Value(), a, editorSelection{})
		m.confirmEscSingle = false
		m.updateEditorLivePreview()
		return nil, true
	case tok == keyNameRight:
		m.clearEditorSelection()
		row, col := runeOffsetToRowCol(m.editor.Value(), b)
		moveTextareaCursor(&m.editor, row, col)
		m.editorUndo.inTypingRun = false
		m.editorUndo.syncBase(m.editor.Value(), b, editorSelection{})
		m.confirmEscSingle = false
		m.updateEditorLivePreview()
		return nil, true
	case msg.Text != "" && (msg.Mod == 0 || msg.Mod == tea.ModShift):
		m.replaceEditorRange(a, b, msg.Text)
		return nil, true
	case msg.Code == tea.KeySpace && msg.Mod == 0:
		m.replaceEditorRange(a, b, " ")
		return nil, true
	default:
		// Any other unshifted navigation clears selection before textarea processes it.
		m.clearEditorSelection()
		return nil, false
	}
}

func formatCopiedBanner(text string) string {
	return "Copied " + formatTextMeasure(text)
}

func formatTextMeasure(text string) string {
	words := storage.CountWords(text)
	if words > 0 {
		return fmt.Sprintf("%d word(s)", words)
	}
	return fmt.Sprintf("%d char(s)", utf8.RuneCountInString(text))
}

func (m *Model) editorViewportBounds() (screenRect, bool) {
	if m.state.View != ViewManuscript || !isManuscriptEditMode(m.state.EditMode) ||
		m.state.DraftPaused || m.state.PaletteOpen || m.state.AssetPreviewOpen ||
		m.snap == nil || len(m.snap.Scenes) == 0 {
		return screenRect{}, false
	}
	pal, width, colWidth, innerHeight := measureInnerHeight(m.snap, m.state)
	sIdx := clampIndex(m.state.SceneIdx, len(m.snap.Scenes))
	sv := m.snap.Scenes[sIdx]

	bodyY := 0
	if !m.state.ZenMode {
		bodyY = measureTopChromeLines(m.snap, width)
	}
	if m.state.SplitOpen {
		if leftW, rightW, ok := SplitRewriteWidths(width); ok {
			return m.splitEditorViewportBounds(pal, sv, leftW, rightW, innerHeight, bodyY)
		}
	}
	if m.state.ZenMode {
		cardX := centerBlockLeftPad(width, colWidth)
		textY := editorCardTextTopOffset
		maxH := bodyY + innerHeight - textY
		if maxH <= 0 {
			return screenRect{}, false
		}
		textW := min(max(1, m.editor.Width()), max(1, colWidth-proseGutterWidth*bibleColSplitDivisor))
		return screenRect{
			x: cardX + proseGutterWidth,
			y: textY,
			w: textW,
			h: min(max(1, m.editor.Height()), maxH),
		}, true
	}
	return m.contextualEditorViewportBounds(pal, sv, width, colWidth, innerHeight, bodyY)
}

func (m *Model) splitEditorViewportBounds(
	pal studioPalette,
	sv SceneViewData,
	leftW, rightW, innerHeight, bodyY int,
) (screenRect, bool) {
	rightBodyH := max(1, innerHeight-1)
	rightColW := resolveColumnWidth(rightW, m.state.ColumnWidth)
	cardX := leftW + splitGutterWidth + centerBlockLeftPad(rightW, rightColW)
	cardY := bodyY + 1

	if !m.state.ZenMode {
		_, headerLines := renderManuscriptHeader(pal, sv, m.state, rightColW)
		cardY += headerLines
		pIdx := clampIndex(m.state.ParaIdx, len(sv.Scene.Paragraphs))
		showContext := m.state.EditMode == EditParagraph &&
			rightBodyH >= minEditorContextLines && len(sv.Scene.Paragraphs) > 0
		if showContext && pIdx > 0 {
			prevTxt := truncateRunes(sv.Scene.Paragraphs[pIdx-1].PlainText, rightColW*bibleColSplitDivisor)
			prevLine := pal.muted.Width(rightColW).Render(fmt.Sprintf("  %d  %s", pIdx, prevTxt))
			cardY += countLines(prevLine)
		}
	}
	textY := cardY + editorCardTextTopOffset
	maxH := bodyY + 1 + rightBodyH - textY
	if maxH <= 0 {
		return screenRect{}, false
	}
	textW := min(max(1, m.editor.Width()), max(1, rightColW-proseGutterWidth*bibleColSplitDivisor))
	return screenRect{
		x: cardX + proseGutterWidth,
		y: textY,
		w: textW,
		h: min(max(1, m.editor.Height()), maxH),
	}, true
}

func (m *Model) contextualEditorViewportBounds(
	pal studioPalette,
	sv SceneViewData,
	width, colWidth, innerHeight, bodyY int,
) (screenRect, bool) {
	_, headerLines := renderManuscriptHeader(pal, sv, m.state, colWidth)
	useRefPane := width >= wideEditorRefMinWidth
	editorColW := colWidth
	refW := resolveEditorRefWidth(width, colWidth)
	cardX := centerBlockLeftPad(width, editorColW)
	if useRefPane {
		editorColW = clampRange(width-refW-colMarginPad, minProseWidth, colWidth)
		cardX = centerBlockLeftPad(width, editorColW+proseGutterWidth+refW)
	}
	cardY := bodyY + headerLines
	pIdx := clampIndex(m.state.ParaIdx, len(sv.Scene.Paragraphs))
	if m.state.EditMode == EditParagraph &&
		innerHeight >= minEditorContextLines && len(sv.Scene.Paragraphs) > 0 && pIdx > 0 {
		prevTxt := truncateRunes(sv.Scene.Paragraphs[pIdx-1].PlainText, editorColW*bibleColSplitDivisor)
		prevLine := pal.muted.Width(editorColW).Render(fmt.Sprintf("  %d  %s", pIdx, prevTxt))
		cardY += countLines(prevLine)
	}
	textY := cardY + editorCardTextTopOffset
	maxH := bodyY + innerHeight - textY
	if maxH <= 0 {
		return screenRect{}, false
	}
	textW := min(max(1, m.editor.Width()), max(1, editorColW-proseGutterWidth*bibleColSplitDivisor))
	return screenRect{
		x: cardX + proseGutterWidth,
		y: textY,
		w: textW,
		h: min(max(1, m.editor.Height()), maxH),
	}, true
}
