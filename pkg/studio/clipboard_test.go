package studio

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/darkliquid/novel/pkg/bible"
	"github.com/darkliquid/novel/pkg/core"
)

func TestHybridClipboardFallbackAndSanitize(t *testing.T) {
	t.Parallel()

	var osWritten string
	writeErr := errors.New("headless: no xclip")
	readErr := errors.New("headless: no xclip")
	osReadVal := ""

	cb := &hybridClipboard{
		writeOS: func(s string) error {
			osWritten = s
			return writeErr
		},
		readOS: func() (string, error) {
			if readErr != nil {
				return "", readErr
			}
			return osReadVal, nil
		},
	}

	// Empty register + failing OS read reports clipboard empty.
	if got, err := cb.Read(); err == nil || got != "" {
		t.Fatalf("Read() on empty failing clipboard = (%q, %v), want (\"\", error)", got, err)
	}

	// Copy normalizes CRLF and CR to LF, returns an OSC 52 cmd, and stores in register even if OS write fails.
	cmd := cb.Copy("line1\r\nline2\rline3")
	if cmd == nil {
		t.Fatalf("Copy() returned nil tea.Cmd, want non-nil OSC 52 cmd")
	}
	want := "line1\nline2\nline3"
	if osWritten != want {
		t.Fatalf("writeOS received %q, want %q", osWritten, want)
	}

	// Failing OS read falls back to internal register.
	got, err := cb.Read()
	if err != nil {
		t.Fatalf("Read() fallback error = %v, want nil", err)
	}
	if got != want {
		t.Fatalf("Read() fallback = %q, want %q", got, want)
	}

	// Empty OS read with nil error also falls back to non-empty register.
	readErr = nil
	osReadVal = ""
	got, err = cb.Read()
	if err != nil || got != want {
		t.Fatalf("Read() empty OS with register = (%q, %v), want (%q, nil)", got, err, want)
	}

	// Non-empty OS read wins and is sanitized.
	osReadVal = "from-os\r\nsecond\rthird"
	got, err = cb.Read()
	if err != nil || got != "from-os\nsecond\nthird" {
		t.Fatalf("Read() OS text = (%q, %v), want (%q, nil)", got, err, "from-os\nsecond\nthird")
	}

	// Empty OS read with empty register returns ("", "clipboard is empty").
	emptyCB := &hybridClipboard{
		readOS: func() (string, error) { return "", nil },
	}
	if gotEmpty, errEmpty := emptyCB.Read(); errEmpty == nil || errEmpty.Error() != "clipboard is empty" ||
		gotEmpty != "" {
		t.Fatalf(
			"Read() empty OS + empty register = (%q, %v), want (\"\", \"clipboard is empty\")",
			gotEmpty, errEmpty,
		)
	}

	// Verify memoryClipboard helper tracks copies, SetText, and readErr cleanly.
	mc := newMemoryClipboard()
	mc.SetText("alpha\r\nbeta")
	if gotMem, errMem := mc.Read(); errMem != nil || gotMem != "alpha\nbeta" {
		t.Fatalf("memoryClipboard.Read() after SetText = (%q, %v), want (%q, nil)", gotMem, errMem, "alpha\nbeta")
	}
	if memCmd := mc.Copy("gamma\rdelta"); memCmd == nil {
		t.Fatalf("memoryClipboard.Copy() returned nil cmd, want non-nil")
	}
	if mc.copyCalls != 1 || mc.lastCopied != "gamma\ndelta" {
		t.Fatalf(
			"memoryClipboard state = (calls=%d, last=%q), want (1, %q)",
			mc.copyCalls, mc.lastCopied, "gamma\ndelta",
		)
	}
	mc.readErr = errors.New("injected read failure")
	if _, errMem := mc.Read(); errMem == nil {
		t.Fatalf("memoryClipboard.Read() with readErr expected error, got nil")
	}
}

func TestPasteMsgRoutesToActiveInputsAndUncapsEditorLines(t *testing.T) {
	t.Parallel()

	proj := initRewriteTestProject(t)
	chID := proj.Manifest.ChapterOrder[0]
	sc := makeTestScene(chID, 1, 1, "Arrival", []string{
		"Clara watched the station clock.",
	})
	if _, err := proj.SaveChapter(chID, []core.Scene{sc}); err != nil {
		t.Fatal(err)
	}
	g, err := bible.LoadGraph(proj)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = bible.UpsertNote(proj, g, core.Note{
		ID:    "char-clara",
		Type:  core.NoteTypeCharacter,
		Title: "Clara",
		Body:  "Horologist.",
	})
	_, _ = bible.UpsertNote(proj, g, core.Note{
		ID:    "char-julian",
		Type:  core.NoteTypeCharacter,
		Title: "Julian",
		Body:  "Archivist.",
	})

	snap, err := BuildDataSnapshot(proj, false)
	if err != nil {
		t.Fatal(err)
	}
	m := NewModel(snap, Options{Width: 120, Height: 40})
	if m.activeClipboard() == nil {
		t.Fatalf("activeClipboard() returned nil before SetClipboard")
	}
	mc := newMemoryClipboard()
	m.SetClipboard(mc)
	if m.activeClipboard() != mc {
		t.Fatalf("activeClipboard() did not return injected memoryClipboard")
	}

	// 1. searchInput
	m.searchInput.Focus()
	m.syncSearchState()
	_, _ = m.Update(tea.PasteMsg{Content: "station"})
	if m.searchInput.Value() != "station" || m.State().SearchQuery != "station" {
		t.Fatalf("searchInput paste = (%q, state=%q), want %q", m.searchInput.Value(), m.State().SearchQuery, "station")
	}
	m.searchInput.Blur()
	m.syncSearchState()

	// 2. jumpInput
	m.jumpInput.Focus()
	m.syncJumpState()
	_, _ = m.Update(tea.PasteMsg{Content: "ch1"})
	if m.jumpInput.Value() != "ch1" {
		t.Fatalf("jumpInput paste = %q, want %q", m.jumpInput.Value(), "ch1")
	}
	m.jumpInput.Blur()
	m.syncJumpState()

	// 3. promptInput
	_ = m.beginPrompt(PromptAddComment)
	_, _ = m.Update(tea.PasteMsg{Content: "tighten opening"})
	if m.promptInput.Value() != "tighten opening" {
		t.Fatalf("promptInput paste = %q, want %q", m.promptInput.Value(), "tighten opening")
	}
	if !strings.Contains(ansi.Strip(m.State().PromptView), "tighten opening") {
		t.Fatalf("PromptView = %q, expected pasted text", ansi.Strip(m.State().PromptView))
	}
	_, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})

	// 4. bibleFilterInput
	m.state.View = ViewBible
	m.bibleFilterInput.Focus()
	m.syncBibleFilterState()
	_, _ = m.Update(tea.PasteMsg{Content: "Julian"})
	if m.bibleFilterInput.Value() != "Julian" || m.State().BibleFilter != "Julian" {
		t.Fatalf("bibleFilterInput paste = (%q, state=%q), want %q",
			m.bibleFilterInput.Value(), m.State().BibleFilter, "Julian")
	}
	_, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})

	// 5. paletteInput
	_ = m.openCommandPalette()
	_, _ = m.Update(tea.PasteMsg{Content: "zen"})
	if m.paletteInput.Value() != "zen" || m.State().PaletteQuery != "zen" {
		t.Fatalf("paletteInput paste = (%q, state=%q), want %q",
			m.paletteInput.Value(), m.State().PaletteQuery, "zen")
	}
	if len(m.State().PaletteEntries) == 0 {
		t.Fatalf("expected palette entries matching %q", "zen")
	}
	_ = m.closeCommandPalette(false)

	// 6. m.editor with 120-line paste verifying uncapped MaxHeight and CRLF normalization
	m.state.View = ViewManuscript
	_ = m.beginSceneRewrite(true)
	const lineCount = 120
	lines := make([]string, lineCount)
	for i := range lineCount {
		lines[i] = fmt.Sprintf("Line %03d of pasted manuscript prose.", i+1)
	}
	rawPaste := strings.Join(lines, "\r\n")
	_, _ = m.Update(tea.PasteMsg{Content: rawPaste})

	gotVal := m.editor.Value()
	if strings.Contains(gotVal, "\r") {
		t.Fatalf("editor value still contains CR after paste")
	}
	gotLines := strings.Split(gotVal, "\n")
	if len(gotLines) < lineCount {
		t.Fatalf("editor truncated pasted lines: got %d lines, want >= %d", len(gotLines), lineCount)
	}
	if gotLines[0] != lines[0] || gotLines[lineCount-1] != lines[lineCount-1] {
		t.Fatalf("editor pasted boundary lines mismatch: first=%q last=%q", gotLines[0], gotLines[lineCount-1])
	}
	if !m.State().EditorDirty {
		t.Fatalf("expected EditorDirty true after paste")
	}

	// Empty paste is a safe no-op.
	before := m.editor.Value()
	_, _ = m.Update(tea.PasteMsg{Content: ""})
	if m.editor.Value() != before {
		t.Fatalf("empty PasteMsg mutated editor value")
	}

	// Paused rewrite should not swallow paste intended for jumpInput.
	m.pauseSceneRewrite()
	m.jumpInput.SetValue("")
	m.jumpInput.Focus()
	m.syncJumpState()
	_, _ = m.Update(tea.PasteMsg{Content: ":w"})
	if m.jumpInput.Value() != ":w" {
		t.Fatalf("jumpInput while draft paused = %q, want %q", m.jumpInput.Value(), ":w")
	}
	if m.editor.Value() != before {
		t.Fatalf("paused editor was mutated by PasteMsg while jumpInput was focused")
	}
	m.jumpInput.Blur()
	m.syncJumpState()
	m.discardSceneRewrite()

	// 7. Bible form (huh) receives PasteMsg.
	m.state.View = ViewBible
	m.state.NoteIdx = 0
	_ = m.beginBibleNoteEdit()
	_, _ = m.Update(tea.PasteMsg{Content: " Sterling"})
	if m.bibleForm == nil || !strings.Contains(m.bibleForm.title, "Sterling") {
		t.Fatalf("bibleForm title after paste = %q, expected to contain %q", m.bibleForm.title, "Sterling")
	}
	m.cancelActiveEdit()
}
