package studio

import (
	"errors"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/darkliquid/novel/pkg/core"
)

func TestEditorKeyboardSelectionCopyCutPasteAndFormatWrap(t *testing.T) {
	t.Parallel()

	proj := initRewriteTestProject(t)
	chID := proj.Manifest.ChapterOrder[0]
	sc := makeTestScene(chID, 1, 1, "Clockwork Dawn", []string{
		"Clara watched the station clock.",
	})
	if _, err := proj.SaveChapter(chID, []core.Scene{sc}); err != nil {
		t.Fatal(err)
	}
	snap, err := BuildDataSnapshot(proj, false)
	if err != nil {
		t.Fatal(err)
	}
	m := NewModel(snap, Options{View: ViewManuscript, Width: 120, Height: 30})
	cb := newMemoryClipboard()
	m.SetClipboard(cb)

	m.beginManuscriptEdit(EditInsertBelow)
	m.editor.SetValue("Hello brave world")
	moveTextareaCursor(&m.editor, 0, 6)
	m.editorUndo.reset(m.editor.Value(), 6, editorSelection{})
	m.updateEditorLivePreview()

	// Select "brave" with Shift+Right x5.
	for range 5 {
		_, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyRight, Mod: tea.ModShift})
	}
	if got := m.selectedEditorText(); got != "brave" {
		t.Fatalf("selected text = %q, want %q", got, "brave")
	}

	// Shift+Left shrinks selection by 1, Shift+Right restores it.
	_, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyLeft, Mod: tea.ModShift})
	if got := m.selectedEditorText(); got != "brav" {
		t.Fatalf("after Shift+Left: selected = %q, want %q", got, "brav")
	}
	_, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyRight, Mod: tea.ModShift})
	if got := m.selectedEditorText(); got != "brave" {
		t.Fatalf("after Shift+Right: selected = %q, want %q", got, "brave")
	}

	// Ctrl+C copies selection without quitting and sets status banner.
	_, cmd := m.Update(tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl})
	if cmd == nil {
		t.Fatal("expected OSC 52 SetClipboard cmd on Ctrl+C with selection")
	}
	if cb.lastCopied != "brave" {
		t.Fatalf("clipboard = %q, want %q", cb.lastCopied, "brave")
	}
	if !strings.HasPrefix(m.State().StatusBanner, "Copied ") {
		t.Fatalf("StatusBanner = %q, want prefix %q", m.State().StatusBanner, "Copied ")
	}
	insertFrame := ansi.Strip(RenderFrame(m.snap, m.State()))
	if !strings.Contains(insertFrame, "Copied 1 word(s)") {
		t.Fatalf("expected INSERT RenderFrame footer to display StatusBanner %q:\n%s",
			"Copied 1 word(s)", insertFrame)
	}

	// Ctrl+B wraps selection in **brave** and keeps inner text selected.
	_, _ = m.Update(tea.KeyPressMsg{Code: 'b', Mod: tea.ModCtrl})
	if got := m.editor.Value(); got != "Hello **brave** world" {
		t.Fatalf("after Ctrl+B wrap: value = %q, want %q", got, "Hello **brave** world")
	}
	if got := m.selectedEditorText(); got != "brave" {
		t.Fatalf("after Ctrl+B wrap: inner selection = %q, want %q", got, "brave")
	}

	// Ctrl+T wraps the still-selected inner text in *brave* -> ***brave***.
	_, _ = m.Update(tea.KeyPressMsg{Code: 't', Mod: tea.ModCtrl})
	if got := m.editor.Value(); got != "Hello ***brave*** world" {
		t.Fatalf("after Ctrl+T wrap: value = %q, want %q", got, "Hello ***brave*** world")
	}

	// Ctrl+Z undoes italic wrap, then Ctrl+Z undoes bold wrap cleanly.
	_, _ = m.Update(tea.KeyPressMsg{Code: 'z', Mod: tea.ModCtrl})
	if got := m.editor.Value(); got != "Hello **brave** world" {
		t.Fatalf("after 1st Ctrl+Z undo: value = %q, want %q", got, "Hello **brave** world")
	}
	_, _ = m.Update(tea.KeyPressMsg{Code: 'z', Mod: tea.ModCtrl})
	if got := m.editor.Value(); got != "Hello brave world" {
		t.Fatalf("after 2nd Ctrl+Z undo: value = %q, want %q", got, "Hello brave world")
	}

	// Ctrl+Z on empty undo stack reports "nothing to undo".
	_, _ = m.Update(tea.KeyPressMsg{Code: 'z', Mod: tea.ModCtrl})
	if got := m.State().StatusBanner; got != "nothing to undo" {
		t.Fatalf("empty undo banner = %q, want %q", got, "nothing to undo")
	}

	// Ctrl+Y redoes bold wrap, Ctrl+Shift+Z redoes italic wrap, then empty redo reports "nothing to redo".
	_, _ = m.Update(tea.KeyPressMsg{Code: 'y', Mod: tea.ModCtrl})
	if got := m.editor.Value(); got != "Hello **brave** world" {
		t.Fatalf("after Ctrl+Y redo: value = %q, want %q", got, "Hello **brave** world")
	}
	_, _ = m.Update(tea.KeyPressMsg{Code: 'z', Mod: tea.ModCtrl | tea.ModShift})
	if got := m.editor.Value(); got != "Hello ***brave*** world" {
		t.Fatalf("after Ctrl+Shift+Z redo: value = %q, want %q", got, "Hello ***brave*** world")
	}
	_, _ = m.Update(tea.KeyPressMsg{Code: 'y', Mod: tea.ModCtrl})
	if got := m.State().StatusBanner; got != "nothing to redo" {
		t.Fatalf("empty redo banner = %q, want %q", got, "nothing to redo")
	}

	// Undo back to clean "Hello brave world".
	_, _ = m.Update(tea.KeyPressMsg{Code: 'z', Mod: tea.ModCtrl})
	_, _ = m.Update(tea.KeyPressMsg{Code: 'z', Mod: tea.ModCtrl})
	if got := m.editor.Value(); got != "Hello brave world" {
		t.Fatalf("restored value = %q, want %q", got, "Hello brave world")
	}

	// Ctrl+A selects all and moves cursor to end, Ctrl+X cuts all, Ctrl+V pastes back, Ctrl+Z undoes paste.
	_, _ = m.Update(tea.KeyPressMsg{Code: 'a', Mod: tea.ModCtrl})
	if got := m.selectedEditorText(); got != "Hello brave world" {
		t.Fatalf("after Ctrl+A: selected = %q, want %q", got, "Hello brave world")
	}
	if got := m.currentEditorRuneOffset(); got != len([]rune("Hello brave world")) {
		t.Fatalf("after Ctrl+A: cursor offset = %d, want %d", got, len([]rune("Hello brave world")))
	}
	_, _ = m.Update(tea.KeyPressMsg{Code: 'x', Mod: tea.ModCtrl})
	if m.editor.Value() != "" {
		t.Fatalf("after Ctrl+X: value = %q, want empty", m.editor.Value())
	}
	if cb.lastCopied != "Hello brave world" {
		t.Fatalf("after Ctrl+X: clipboard = %q, want %q", cb.lastCopied, "Hello brave world")
	}
	if !strings.HasPrefix(m.State().StatusBanner, "Cut ") {
		t.Fatalf("after Ctrl+X: StatusBanner = %q, want prefix %q", m.State().StatusBanner, "Cut ")
	}
	_, _ = m.Update(tea.KeyPressMsg{Code: 'v', Mod: tea.ModCtrl})
	if got := m.editor.Value(); got != "Hello brave world" {
		t.Fatalf("after Ctrl+V: value = %q, want restored text", got)
	}
	_, _ = m.Update(tea.KeyPressMsg{Code: 'z', Mod: tea.ModCtrl})
	if got := m.editor.Value(); got != "" {
		t.Fatalf("after Ctrl+Z following paste: value = %q, want empty", got)
	}
	_, _ = m.Update(tea.KeyPressMsg{Code: 'y', Mod: tea.ModCtrl})
	if got := m.editor.Value(); got != "Hello brave world" {
		t.Fatalf("after Ctrl+Y redo paste: value = %q, want %q", got, "Hello brave world")
	}

	// Ctrl+C and Ctrl+X with NO selection in INSERT are safe no-ops (must NOT quit).
	m.clearEditorSelection()
	prevCalls := cb.copyCalls
	_, quitCmd := m.Update(tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl})
	if quitCmd != nil {
		if msg := quitCmd(); msg == tea.Quit() {
			t.Fatal("Ctrl+C with no selection in INSERT must not quit")
		}
	}
	if cb.copyCalls != prevCalls {
		t.Fatalf("Ctrl+C with no selection should not write clipboard")
	}
	_, _ = m.Update(tea.KeyPressMsg{Code: 'x', Mod: tea.ModCtrl})
	if m.editor.Value() != "Hello brave world" {
		t.Fatalf("Ctrl+X with no selection modified buffer: %q", m.editor.Value())
	}

	// Ctrl+V with empty/error clipboard shows "clipboard is empty".
	cb.readErr = errors.New("empty")
	_, _ = m.Update(tea.KeyPressMsg{Code: 'v', Mod: tea.ModCtrl})
	if got := m.State().StatusBanner; got != "clipboard is empty" {
		t.Fatalf("Ctrl+V empty clipboard banner = %q, want %q", got, "clipboard is empty")
	}
	cb.readErr = nil

	// Unshifted Left collapses selection to start; unshifted Right collapses selection to end.
	moveTextareaCursor(&m.editor, 0, 6)
	m.editorSel = editorSelection{active: true, anchor: 6, head: 11}
	_, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyLeft})
	if m.editorSel.hasRange() || m.currentEditorRuneOffset() != 6 {
		t.Fatalf("Left collapse = (hasRange=%v, off=%d), want (false, 6)",
			m.editorSel.hasRange(), m.currentEditorRuneOffset())
	}
	if m.editorUndo.currentBase.cursor != 6 || m.editorUndo.currentBase.sel.hasRange() {
		t.Fatalf("Left collapse did not sync undo base: %+v", m.editorUndo.currentBase)
	}
	m.editorSel = editorSelection{active: true, anchor: 6, head: 11}
	_, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyRight})
	if m.editorSel.hasRange() || m.currentEditorRuneOffset() != 11 {
		t.Fatalf("Right collapse = (hasRange=%v, off=%d), want (false, 11)",
			m.editorSel.hasRange(), m.currentEditorRuneOffset())
	}
	if m.editorUndo.currentBase.cursor != 11 || m.editorUndo.currentBase.sel.hasRange() {
		t.Fatalf("Right collapse did not sync undo base: %+v", m.editorUndo.currentBase)
	}

	// Typing uppercase (ModShift), shifted punctuation (ModShift), lowercase, Backspace, and Enter over selection.
	m.editorSel = editorSelection{active: true, anchor: 6, head: 11} // "brave"
	_, _ = m.Update(tea.KeyPressMsg{Code: 'B', Text: "B", Mod: tea.ModShift})
	if got := m.editor.Value(); got != "Hello B world" {
		t.Fatalf("after uppercase over selection: value = %q, want %q", got, "Hello B world")
	}
	m.editorSel = editorSelection{active: true, anchor: 6, head: 7} // "B"
	_, _ = m.Update(tea.KeyPressMsg{Code: '!', Text: "!", Mod: tea.ModShift})
	if got := m.editor.Value(); got != "Hello ! world" {
		t.Fatalf("after shifted punctuation over selection: value = %q, want %q", got, "Hello ! world")
	}
	m.editorSel = editorSelection{active: true, anchor: 6, head: 7} // "!"
	_, _ = m.Update(tea.KeyPressMsg{Code: 'x', Text: "x"})
	if got := m.editor.Value(); got != "Hello x world" {
		t.Fatalf("after lowercase over selection: value = %q, want %q", got, "Hello x world")
	}
	m.editorSel = editorSelection{active: true, anchor: 6, head: 8} // "x "
	_, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyBackspace})
	if got := m.editor.Value(); got != "Hello world" {
		t.Fatalf("after Backspace over selection: value = %q, want %q", got, "Hello world")
	}
	m.editorSel = editorSelection{active: true, anchor: 5, head: 6} // " "
	_, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if got := m.editor.Value(); got != "Hello\nworld" {
		t.Fatalf("after Enter over selection: value = %q, want %q", got, "Hello\nworld")
	}

	// Multi-granularity Shift selection: Word, Sentence, Paragraph, Home/End, Up/Down.
	multi := "First sentence. Second sentence.\n\nSecond paragraph."
	m.editor.SetValue(multi)
	moveTextareaCursor(&m.editor, 0, 0)
	m.clearEditorSelection()

	// Alt+Shift+Right selects first word "First".
	_, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyRight, Mod: tea.ModAlt | tea.ModShift})
	if got := m.selectedEditorText(); got != "First" {
		t.Fatalf("after Alt+Shift+Right: selected = %q, want %q", got, "First")
	}

	// Ctrl+Shift+Right extends to start of second sentence ("First sentence. ").
	_, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyRight, Mod: tea.ModCtrl | tea.ModShift})
	if got := m.selectedEditorText(); got != "First sentence. " {
		t.Fatalf("after Ctrl+Shift+Right: selected = %q, want %q", got, "First sentence. ")
	}

	// Ctrl+Shift+Down extends to start of second paragraph.
	_, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyDown, Mod: tea.ModCtrl | tea.ModShift})
	if got := m.selectedEditorText(); got != "First sentence. Second sentence.\n\n" {
		t.Fatalf("after Ctrl+Shift+Down: selected = %q, want %q", got, "First sentence. Second sentence.\n\n")
	}

	// Shift+End extends to end of line ("Second paragraph.").
	_, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnd, Mod: tea.ModShift})
	if got := m.selectedEditorText(); got != multi {
		t.Fatalf("after Shift+End: selected = %q, want full buffer %q", got, multi)
	}

	// Shift+Home from end of line 2 selects line 2.
	m.clearEditorSelection()
	moveTextareaCursor(&m.editor, 2, len("Second paragraph."))
	_, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyHome, Mod: tea.ModShift})
	if got := m.selectedEditorText(); got != "Second paragraph." {
		t.Fatalf("after Shift+Home: selected = %q, want %q", got, "Second paragraph.")
	}

	// Shift+Up extends upward across lines; Shift+Down shrinks back down.
	_, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyUp, Mod: tea.ModShift})
	if !strings.Contains(m.selectedEditorText(), "\nSecond paragraph.") {
		t.Fatalf("after Shift+Up: selected = %q, expected newline + second paragraph", m.selectedEditorText())
	}
	_, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyDown, Mod: tea.ModShift})
	if got := m.selectedEditorText(); got != "Second paragraph." {
		t.Fatalf("after Shift+Down: selected = %q, want %q", got, "Second paragraph.")
	}

	// Alt+Shift+Left, Ctrl+Shift+Left, Ctrl+Shift+Up exercise backward word/sentence/paragraph selection.
	m.clearEditorSelection()
	moveTextareaCursor(&m.editor, 2, len("Second paragraph."))
	_, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyLeft, Mod: tea.ModAlt | tea.ModShift})
	if got := m.selectedEditorText(); got != "paragraph." {
		t.Fatalf("after Alt+Shift+Left: selected = %q, want %q", got, "paragraph.")
	}
	_, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyLeft, Mod: tea.ModCtrl | tea.ModShift})
	if got := m.selectedEditorText(); got != "Second paragraph." {
		t.Fatalf("after Ctrl+Shift+Left: selected = %q, want %q", got, "Second paragraph.")
	}
	_, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyUp, Mod: tea.ModCtrl | tea.ModShift})
	if got := m.selectedEditorText(); got != multi {
		t.Fatalf("after Ctrl+Shift+Up: selected = %q, want %q", got, multi)
	}

	// Delete over active selection clears it; Ctrl+B/Ctrl+T without selection inserts markers and is undoable.
	_, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyDelete})
	if m.editor.Value() != "" {
		t.Fatalf("after Delete over full selection: value = %q, want empty", m.editor.Value())
	}
	_, _ = m.Update(tea.KeyPressMsg{Code: 'b', Mod: tea.ModCtrl})
	if got := m.editor.Value(); got != "**" {
		t.Fatalf("after Ctrl+B with no selection: value = %q, want %q", got, "**")
	}
	_, _ = m.Update(tea.KeyPressMsg{Code: 'z', Mod: tea.ModCtrl})
	if got := m.editor.Value(); got != "" {
		t.Fatalf("after Ctrl+Z undoing marker insert: value = %q, want empty", got)
	}

	// Interactive typing coalesces words and splits undo on space.
	for _, r := range "hey" {
		_, _ = m.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
	_, _ = m.Update(tea.KeyPressMsg{Code: tea.KeySpace, Text: " "})
	for _, r := range "you" {
		_, _ = m.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
	if got := m.editor.Value(); got != "hey you" {
		t.Fatalf("after interactive typing: value = %q, want %q", got, "hey you")
	}
	_, _ = m.Update(tea.KeyPressMsg{Code: 'z', Mod: tea.ModCtrl})
	if got := m.editor.Value(); got != "hey " {
		t.Fatalf("after interactive Ctrl+Z #1: value = %q, want %q", got, "hey ")
	}
	_, _ = m.Update(tea.KeyPressMsg{Code: 'z', Mod: tea.ModCtrl})
	if got := m.editor.Value(); got != "" {
		t.Fatalf("after interactive Ctrl+Z #2: value = %q, want empty", got)
	}
}

func TestEditorSoftWrapCoordinateMappingAndUndoCoalescing(t *testing.T) {
	t.Parallel()

	text := "Alpha beta gamma delta epsilon"
	vlines := buildEditorVisualLines(text, 12)
	if len(vlines) < 3 {
		t.Fatalf("expected >= 3 wrapped visual rows for width 12, got %d", len(vlines))
	}
	// Mapping visual row 1, col 0 back to rune offset must land on the exact start of row 1.
	off := visualPosToRuneOffset(vlines, 1, 0)
	if off != vlines[1].startRune {
		t.Fatalf("visualPosToRuneOffset(1, 0) = %d, want %d", off, vlines[1].startRune)
	}

	// Wide Unicode/CJK runes wrap cleanly and map both cell halves to the rune index.
	cjk := "日本語テスト"
	cjkLines := buildEditorVisualLines(cjk, 6)
	if len(cjkLines) < 2 {
		t.Fatalf("expected >= 2 wrapped visual rows for CJK width 6, got %d", len(cjkLines))
	}
	if got := visualPosToRuneOffset(cjkLines, 0, 0); got != 0 {
		t.Fatalf("CJK (0,0) = %d, want 0", got)
	}
	if got := visualPosToRuneOffset(cjkLines, 0, 1); got != 0 {
		t.Fatalf("CJK (0,1) second cell of first rune = %d, want 0", got)
	}
	if got := visualPosToRuneOffset(cjkLines, 0, 2); got != 1 {
		t.Fatalf("CJK (0,2) = %d, want 1", got)
	}
	if got := visualPosToRuneOffset(cjkLines, 1, 0); got != cjkLines[1].startRune {
		t.Fatalf("CJK (1,0) = %d, want %d", got, cjkLines[1].startRune)
	}

	// renderEditorViewWithSelection falls back when no range is active, and highlights when active.
	pal := newPalette(80, core.StudioThemeConfig{})
	fallback := "FALLBACK_VIEW"
	gotFallback := renderEditorViewWithSelection(pal, text, editorSelection{}, 0, 12, 4, 0, true, fallback)
	if gotFallback != fallback {
		t.Fatalf("no-selection render = %q, want fallback %q", gotFallback, fallback)
	}
	rendered := renderEditorViewWithSelection(
		pal,
		text,
		editorSelection{active: true, anchor: 0, head: 10},
		0,
		12,
		4,
		10,
		true,
		fallback,
	)
	if rendered == fallback {
		t.Fatal("active selection render unexpectedly returned fallbackView")
	}
	stripped := ansi.Strip(rendered)
	if !strings.Contains(stripped, "Alpha") || !strings.Contains(stripped, "beta") {
		t.Fatalf("rendered selection view missing text: %q", stripped)
	}
	if !strings.Contains(rendered, "\x1b[") {
		t.Fatalf("rendered selection view missing ANSI highlight sequences: %q", rendered)
	}
	if lines := strings.Split(rendered, "\n"); len(lines) != 4 {
		t.Fatalf("rendered selection height = %d lines, want 4", len(lines))
	}

	// Word-coalesced undo groups rapid non-whitespace typing into one undo step, splitting on space.
	var stack editorUndoStack
	t0 := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	stack.reset("", 0, editorSelection{})
	stack.recordTyping("h", 1, false, t0)
	stack.recordTyping("he", 2, false, t0.Add(100*time.Millisecond))
	stack.recordTyping("hey", 3, false, t0.Add(200*time.Millisecond))
	stack.recordTyping("hey ", 4, true, t0.Add(250*time.Millisecond))
	stack.recordTyping("hey you", 7, false, t0.Add(300*time.Millisecond))

	snap1, ok := stack.undo("hey you", 7, editorSelection{})
	if !ok || snap1.value != "hey " {
		t.Fatalf("first undo = (%q, %v), want %q", snap1.value, ok, "hey ")
	}
	snap2, ok := stack.undo(snap1.value, snap1.cursor, snap1.sel)
	if !ok || snap2.value != "" {
		t.Fatalf("second undo = (%q, %v), want empty", snap2.value, ok)
	}
	redoSnap, ok := stack.redo(snap2.value, snap2.cursor, snap2.sel)
	if !ok || !strings.HasPrefix(redoSnap.value, "hey") {
		t.Fatalf("redo = (%q, %v), want prefix hey", redoSnap.value, ok)
	}

	// New edit after undo clears redo stack.
	stack.recordTyping("hey there", 9, false, t0.Add(2*time.Second))
	if _, redoOK := stack.redo("hey there", 9, editorSelection{}); redoOK {
		t.Fatal("expected redo stack cleared after new edit")
	}

	// Bounded cap keeps at most editorUndoCap entries; reset records initial selection snapshot.
	initSel := editorSelection{active: true, anchor: 0, head: 2}
	stack.reset("ab", 2, initSel)
	if stack.currentBase.sel != initSel {
		t.Fatalf("reset currentBase.sel = %+v, want %+v", stack.currentBase.sel, initSel)
	}
	for i := range editorUndoCap + 20 {
		stack.pushBoundary(editorUndoSnapshot{value: strings.Repeat("a", i), cursor: i})
	}
	if len(stack.undoBuf) != editorUndoCap {
		t.Fatalf("undoBuf len = %d, want capped at %d", len(stack.undoBuf), editorUndoCap)
	}
}

func assertBoundsMatchRenderFrame(t *testing.T, m *Model, label, wantPrefix string) screenRect {
	t.Helper()
	bounds, ok := m.editorViewportBounds()
	if !ok {
		t.Fatalf("%s: editorViewportBounds() returned ok=false", label)
	}
	_, width, _, innerHeight := measureInnerHeight(m.snap, m.state)
	bodyY := 0
	if !m.state.ZenMode {
		bodyY = measureTopChromeLines(m.snap, width)
	}
	if bounds.y+bounds.h > bodyY+innerHeight {
		t.Fatalf("%s: bounds bottom %d exceeds body bottom %d", label, bounds.y+bounds.h, bodyY+innerHeight)
	}
	frame := ansi.Strip(RenderFrame(m.snap, m.State()))
	lines := strings.Split(frame, "\n")
	if bounds.y < 0 || bounds.y >= len(lines) {
		t.Fatalf("%s: bounds.y=%d out of range [0,%d)", label, bounds.y, len(lines))
	}
	rowRunes := []rune(lines[bounds.y])
	if bounds.x < 0 || bounds.x >= len(rowRunes) {
		t.Fatalf("%s: bounds.x=%d out of range for line len=%d (%q)",
			label, bounds.x, len(rowRunes), lines[bounds.y])
	}
	gotSlice := string(rowRunes[bounds.x:])
	if !strings.HasPrefix(gotSlice, wantPrefix) {
		t.Fatalf("%s: RenderFrame line %d col %d = %q, want prefix %q (full line: %q)",
			label, bounds.y, bounds.x, gotSlice, wantPrefix, lines[bounds.y])
	}
	return bounds
}

func TestEditorMouseClickDragAndMiddleClickPaste(t *testing.T) {
	t.Parallel()

	proj := initRewriteTestProject(t)
	chID := proj.Manifest.ChapterOrder[0]
	sc := makeTestScene(chID, 1, 1, "Clockwork Dawn", []string{
		"First paragraph context line.",
		"alpha beta gamma",
		"Third paragraph context line.",
	})
	if _, err := proj.SaveChapter(chID, []core.Scene{sc}); err != nil {
		t.Fatal(err)
	}
	snap, err := BuildDataSnapshot(proj, false)
	if err != nil {
		t.Fatal(err)
	}

	// 1. Single-pane contextual editor (wide layout with reference panel, EditInsertBelow).
	m := NewModel(snap, Options{View: ViewManuscript, Width: 120, Height: 30})
	cb := newMemoryClipboard()
	m.SetClipboard(cb)

	if _, ok := m.editorViewportBounds(); ok {
		t.Fatal("expected editorViewportBounds()=false outside edit mode")
	}

	m.beginManuscriptEdit(EditInsertBelow)
	m.editor.SetValue("alpha beta gamma")
	moveTextareaCursor(&m.editor, 0, 0)
	m.editorUndo.reset(m.editor.Value(), 0, editorSelection{})
	m.updateEditorLivePreview()

	bounds := assertBoundsMatchRenderFrame(t, m, "contextual wide", "alpha beta gamma")

	// Left-click at column offset 6 ('b' in "beta") moves cursor there and begins drag.
	_, _ = m.Update(tea.MouseClickMsg{X: bounds.x + 6, Y: bounds.y, Button: tea.MouseLeft})
	if got := m.currentEditorRuneOffset(); got != 6 {
		t.Fatalf("after left-click: cursor offset = %d, want 6", got)
	}
	if !m.editorMouseDragging {
		t.Fatal("expected editorMouseDragging=true after left-click")
	}
	if m.editorSel.hasRange() {
		t.Fatal("expected empty selection immediately after click")
	}

	// Drag to column offset 10 selects "beta".
	_, _ = m.Update(tea.MouseMotionMsg{X: bounds.x + 10, Y: bounds.y, Button: tea.MouseLeft})
	if got := m.selectedEditorText(); got != "beta" {
		t.Fatalf("after forward drag: selected = %q, want %q", got, "beta")
	}

	// Release ends drag while preserving selection; subsequent motion must not alter selection.
	_, _ = m.Update(tea.MouseReleaseMsg{X: bounds.x + 10, Y: bounds.y, Button: tea.MouseLeft})
	if m.editorMouseDragging {
		t.Fatal("expected editorMouseDragging=false after release")
	}
	if got := m.selectedEditorText(); got != "beta" {
		t.Fatalf("after release: selected = %q, want %q", got, "beta")
	}
	_, _ = m.Update(tea.MouseMotionMsg{X: bounds.x + 2, Y: bounds.y})
	if got := m.selectedEditorText(); got != "beta" {
		t.Fatalf("motion after release altered selection: got %q, want %q", got, "beta")
	}

	// Middle-click pastes over active selection.
	cb.text = "DELTA"
	_, _ = m.Update(tea.MouseClickMsg{X: bounds.x + 8, Y: bounds.y, Button: tea.MouseMiddle})
	if got := m.editor.Value(); got != "alpha DELTA gamma" {
		t.Fatalf("after middle-click paste over selection: value = %q, want %q", got, "alpha DELTA gamma")
	}
	if m.editorSel.hasRange() {
		t.Fatal("expected selection cleared after middle-click paste")
	}

	// Reverse drag: click at offset 11 (after "DELTA"), drag left to offset 6 -> selects "DELTA".
	_, _ = m.Update(tea.MouseClickMsg{X: bounds.x + 11, Y: bounds.y, Button: tea.MouseLeft})
	_, _ = m.Update(tea.MouseMotionMsg{X: bounds.x + 6, Y: bounds.y, Button: tea.MouseLeft})
	_, _ = m.Update(tea.MouseReleaseMsg{X: bounds.x + 6, Y: bounds.y, Button: tea.MouseLeft})
	if got := m.selectedEditorText(); got != "DELTA" {
		t.Fatalf("after reverse drag: selected = %q, want %q", got, "DELTA")
	}

	// Clear selection, middle-click at offset 0 pastes at clicked location.
	m.clearEditorSelection()
	cb.text = ">>"
	_, _ = m.Update(tea.MouseClickMsg{X: bounds.x, Y: bounds.y, Button: tea.MouseMiddle})
	if got := m.editor.Value(); got != ">>alpha DELTA gamma" {
		t.Fatalf("after middle-click paste without selection: value = %q, want %q", got, ">>alpha DELTA gamma")
	}

	// Middle-click with empty clipboard sets StatusBanner to "clipboard is empty" and syncs undo base.
	cb.text = ""
	m.confirmEscSingle = true
	m.editorUndo.inTypingRun = true
	_, _ = m.Update(tea.MouseClickMsg{X: bounds.x + 2, Y: bounds.y, Button: tea.MouseMiddle})
	if got := m.State().StatusBanner; got != "clipboard is empty" {
		t.Fatalf("empty middle-click StatusBanner = %q, want %q", got, "clipboard is empty")
	}
	if got := m.editor.Value(); got != ">>alpha DELTA gamma" {
		t.Fatalf("empty middle-click modified buffer: %q", got)
	}
	if m.confirmEscSingle || m.editorUndo.inTypingRun || m.editorUndo.currentBase.cursor != 2 {
		t.Fatalf("empty middle-click did not sync undo/esc state: esc=%v typing=%v baseCursor=%d",
			m.confirmEscSingle, m.editorUndo.inTypingRun, m.editorUndo.currentBase.cursor)
	}

	// Clicking outside editor bounds clears stale drag state without moving cursor.
	prevOff := m.currentEditorRuneOffset()
	m.editorMouseDragging = true
	_, _ = m.Update(tea.MouseClickMsg{X: 0, Y: 0, Button: tea.MouseLeft})
	if m.editorMouseDragging || m.currentEditorRuneOffset() != prevOff {
		t.Fatalf("out-of-bounds click changed state: dragging=%v off=%d want=%d",
			m.editorMouseDragging, m.currentEditorRuneOffset(), prevOff)
	}

	// Keypress in INSERT mode also clears stale editorMouseDragging.
	m.editorMouseDragging = true
	_, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyRight})
	if m.editorMouseDragging {
		t.Fatal("expected handleEditorKey to clear stale editorMouseDragging")
	}

	// Non-left MouseMotionMsg clears stale editorMouseDragging without selecting.
	_, _ = m.Update(tea.MouseClickMsg{X: bounds.x + 2, Y: bounds.y, Button: tea.MouseLeft})
	_, _ = m.Update(tea.MouseMotionMsg{X: bounds.x + 8, Y: bounds.y, Button: tea.MouseNone})
	if m.editorMouseDragging || m.editorSel.hasRange() {
		t.Fatalf("non-left motion should cancel drag: dragging=%v hasRange=%v",
			m.editorMouseDragging, m.editorSel.hasRange())
	}

	// Opening Command Palette (Ctrl+P) while dragging clears drag state and blocks motion behind overlay.
	_, _ = m.Update(tea.MouseClickMsg{X: bounds.x + 2, Y: bounds.y, Button: tea.MouseLeft})
	if !m.editorMouseDragging {
		t.Fatal("expected active drag before Ctrl+P")
	}
	_, _ = m.Update(tea.KeyPressMsg{Code: 'p', Mod: tea.ModCtrl})
	if !m.state.PaletteOpen || m.editorMouseDragging {
		t.Fatalf("after Ctrl+P: PaletteOpen=%v dragging=%v, want (true, false)",
			m.state.PaletteOpen, m.editorMouseDragging)
	}
	if _, ok := m.editorViewportBounds(); ok {
		t.Fatal("expected editorViewportBounds()=false while PaletteOpen=true")
	}
	palBeforeOff := m.currentEditorRuneOffset()
	_, _ = m.Update(tea.MouseMotionMsg{X: bounds.x + 10, Y: bounds.y, Button: tea.MouseLeft})
	if m.editorSel.hasRange() || m.currentEditorRuneOffset() != palBeforeOff {
		t.Fatalf("motion behind open palette mutated editor: hasRange=%v off=%d want=%d",
			m.editorSel.hasRange(), m.currentEditorRuneOffset(), palBeforeOff)
	}
	_, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	if m.state.PaletteOpen {
		t.Fatal("expected Esc to close palette")
	}

	// Edge auto-scroll during drag over taller multi-line content (including clipped card bounds.h < editor.Height()).
	var manyLines []string
	for i := range 40 {
		manyLines = append(manyLines, strings.Repeat("a", 5)+strings.Repeat("b", 5)+string(rune('0'+i%10)))
	}
	m.editor.SetValue(strings.Join(manyLines, "\n"))
	moveTextareaCursor(&m.editor, 0, 0)
	m.clearEditorSelection()
	m.updateEditorLivePreview()
	_, _ = m.Update(tea.MouseClickMsg{X: bounds.x + 2, Y: bounds.y, Button: tea.MouseLeft})
	_, _ = m.Update(tea.MouseMotionMsg{X: bounds.x + 4, Y: bounds.y + bounds.h + 2, Button: tea.MouseLeft})
	scroll1 := m.editor.ScrollYOffset()
	selLen1 := len(m.selectedEditorText())
	if scroll1 <= 0 || selLen1 == 0 {
		t.Fatalf("expected downward edge drag to scroll and select: scrollY=%d selLen=%d", scroll1, selLen1)
	}
	_, _ = m.Update(tea.MouseMotionMsg{X: bounds.x + 4, Y: bounds.y + bounds.h + 2, Button: tea.MouseLeft})
	scroll2 := m.editor.ScrollYOffset()
	selLen2 := len(m.selectedEditorText())
	if scroll2 <= scroll1 || selLen2 <= selLen1 {
		t.Fatalf("expected repeated downward edge drag to scroll further: scroll %d->%d selLen %d->%d",
			scroll1, scroll2, selLen1, selLen2)
	}
	_, _ = m.Update(tea.MouseMotionMsg{X: bounds.x + 1, Y: bounds.y - 2, Button: tea.MouseLeft})
	if got := m.editor.ScrollYOffset(); got >= scroll2 {
		t.Fatalf("expected upward edge drag above bounds.y to decrease ScrollYOffset: got %d, was %d", got, scroll2)
	}
	_, _ = m.Update(tea.MouseReleaseMsg{X: bounds.x + 1, Y: bounds.y - 2, Button: tea.MouseLeft})

	// 2. Single-pane contextual editor with EditParagraph and previous-paragraph context block (pIdx == 1).
	mPara := NewModel(snap, Options{View: ViewManuscript, ParaIdx: 1, Width: 120, Height: 34})
	mPara.SetClipboard(newMemoryClipboard())
	mPara.beginManuscriptEdit(EditParagraph)
	mPara.updateEditorLivePreview()
	assertBoundsMatchRenderFrame(t, mPara, "contextual EditParagraph with prev context", "alpha beta gamma")

	// Also narrow contextual editor (no reference pane, width < wideEditorRefMinWidth).
	mNarrow := NewModel(snap, Options{View: ViewManuscript, ParaIdx: 1, Width: 96, Height: 34})
	mNarrow.SetClipboard(newMemoryClipboard())
	mNarrow.beginManuscriptEdit(EditParagraph)
	mNarrow.updateEditorLivePreview()
	assertBoundsMatchRenderFrame(t, mNarrow, "contextual narrow EditParagraph", "alpha beta gamma")

	// 3. Dual-Pane Split layout (EditScene with Width: 140).
	mSplit := NewModel(snap, Options{View: ViewManuscript, Width: 140, Height: 30})
	mSplit.SetClipboard(newMemoryClipboard())
	mSplit.beginSceneRewrite(false)
	mSplit.editor.SetValue("Split prose line one\nSplit prose line two")
	moveTextareaCursor(&mSplit.editor, 0, 0)
	mSplit.editorUndo.reset(mSplit.editor.Value(), 0, editorSelection{})
	mSplit.updateEditorLivePreview()
	splitBounds := assertBoundsMatchRenderFrame(t, mSplit, "dual-pane split EditScene", "Split prose line one")

	_, _ = mSplit.Update(tea.MouseClickMsg{X: splitBounds.x + 6, Y: splitBounds.y, Button: tea.MouseLeft})
	if got := mSplit.currentEditorRuneOffset(); got != 6 {
		t.Fatalf("split click cursor offset = %d, want 6", got)
	}
	_, _ = mSplit.Update(tea.MouseMotionMsg{X: splitBounds.x + 11, Y: splitBounds.y, Button: tea.MouseLeft})
	_, _ = mSplit.Update(tea.MouseReleaseMsg{X: splitBounds.x + 11, Y: splitBounds.y, Button: tea.MouseLeft})
	if got := mSplit.selectedEditorText(); got != "prose" {
		t.Fatalf("split drag selected = %q, want %q", got, "prose")
	}

	// Dual-pane split with ZenMode enabled.
	mSplit.state.ZenMode = true
	mSplit.updateEditorLivePreview()
	assertBoundsMatchRenderFrame(t, mSplit, "dual-pane split Zen", "Split prose line one")

	// pauseSceneRewrite clears stale editorMouseDragging and disables editorViewportBounds().
	mSplit.editorMouseDragging = true
	mSplit.pauseSceneRewrite()
	if mSplit.editorMouseDragging {
		t.Fatal("expected pauseSceneRewrite to clear editorMouseDragging")
	}
	if _, ok := mSplit.editorViewportBounds(); ok {
		t.Fatal("expected editorViewportBounds()=false when DraftPaused=true")
	}
	mSplit.resumeSceneRewrite()

	// Dual-pane split with EditParagraph and previous-paragraph context block.
	mSplitPara := NewModel(snap, Options{View: ViewManuscript, ParaIdx: 1, Width: 140, Height: 34})
	mSplitPara.SetClipboard(newMemoryClipboard())
	mSplitPara.state.SplitOpen = true
	mSplitPara.configureEditorSize(140, 34, mSplitPara.state.ColumnWidth)
	mSplitPara.beginManuscriptEdit(EditParagraph)
	mSplitPara.updateEditorLivePreview()
	assertBoundsMatchRenderFrame(t, mSplitPara, "dual-pane split EditParagraph", "alpha beta gamma")

	// 4. Zen editor layout (ZenMode: true, single-pane).
	mZen := NewModel(snap, Options{View: ViewManuscript, Width: 120, Height: 30})
	mZen.SetClipboard(newMemoryClipboard())
	mZen.state.ZenMode = true
	mZen.beginManuscriptEdit(EditInsertBelow)
	mZen.editor.SetValue("Zen focus draft")
	moveTextareaCursor(&mZen.editor, 0, 0)
	mZen.editorUndo.reset(mZen.editor.Value(), 0, editorSelection{})
	mZen.updateEditorLivePreview()
	zenBounds := assertBoundsMatchRenderFrame(t, mZen, "zen single-pane", "Zen focus draft")

	_, _ = mZen.Update(tea.MouseClickMsg{X: zenBounds.x + 4, Y: zenBounds.y, Button: tea.MouseLeft})
	_, _ = mZen.Update(tea.MouseMotionMsg{X: zenBounds.x + 9, Y: zenBounds.y, Button: tea.MouseLeft})
	_, _ = mZen.Update(tea.MouseReleaseMsg{X: zenBounds.x + 9, Y: zenBounds.y, Button: tea.MouseLeft})
	if got := mZen.selectedEditorText(); got != "focus" {
		t.Fatalf("zen drag selected = %q, want %q", got, "focus")
	}

	// 5. Odd terminal widths (119 contextual/zen, 97 narrow contextual, 141 dual-pane split) match RenderFrame 1-for-1.
	mOddWide := NewModel(snap, Options{View: ViewManuscript, ParaIdx: 1, Width: 119, Height: 34})
	mOddWide.SetClipboard(newMemoryClipboard())
	mOddWide.beginManuscriptEdit(EditParagraph)
	mOddWide.updateEditorLivePreview()
	assertBoundsMatchRenderFrame(t, mOddWide, "contextual wide odd 119", "alpha beta gamma")

	mOddZen := NewModel(snap, Options{View: ViewManuscript, Width: 119, Height: 30})
	mOddZen.SetClipboard(newMemoryClipboard())
	mOddZen.state.ZenMode = true
	mOddZen.beginManuscriptEdit(EditInsertBelow)
	mOddZen.editor.SetValue("Odd zen draft")
	moveTextareaCursor(&mOddZen.editor, 0, 0)
	mOddZen.editorUndo.reset(mOddZen.editor.Value(), 0, editorSelection{})
	mOddZen.updateEditorLivePreview()
	assertBoundsMatchRenderFrame(t, mOddZen, "zen odd 119", "Odd zen draft")

	mOddNarrow := NewModel(snap, Options{View: ViewManuscript, ParaIdx: 1, Width: 97, Height: 34})
	mOddNarrow.SetClipboard(newMemoryClipboard())
	mOddNarrow.beginManuscriptEdit(EditParagraph)
	mOddNarrow.updateEditorLivePreview()
	assertBoundsMatchRenderFrame(t, mOddNarrow, "contextual narrow odd 97", "alpha beta gamma")

	mOddSplit := NewModel(snap, Options{View: ViewManuscript, Width: 141, Height: 30})
	mOddSplit.SetClipboard(newMemoryClipboard())
	mOddSplit.beginSceneRewrite(false)
	mOddSplit.editor.SetValue("Odd split prose line")
	moveTextareaCursor(&mOddSplit.editor, 0, 0)
	mOddSplit.editorUndo.reset(mOddSplit.editor.Value(), 0, editorSelection{})
	mOddSplit.updateEditorLivePreview()
	assertBoundsMatchRenderFrame(t, mOddSplit, "dual-pane split odd 141", "Odd split prose line")
}
