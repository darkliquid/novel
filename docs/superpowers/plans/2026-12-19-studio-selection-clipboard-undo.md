# `novel studio` Selection, Copy/Paste, Mouse Drag & Undo/Redo Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Add complete keyboard and mouse text selection, copy/cut/paste, and Undo/Redo across `INSERT`, `NORMAL`, and `VISUAL` modes in `novel studio`, including fixing dropped bracketed paste (`tea.PasteMsg`), removing `textarea`'s 99-line cap, and enabling column-aware read-only mouse drag-to-copy.

**Architecture:** Introduce three focused, pure-Go (`CGO_ENABLED=0`) files in `pkg/studio`: (1) `clipboard.go` providing a test-injectable `ClipboardProvider` bridging an in-memory register, `github.com/atotto/clipboard`, and OSC 52 (`tea.SetClipboard`); (2) `editor_selection.go` layering rune-offset character selection, `Shift+motion`/`Ctrl+A/C/X/V`, a `textarea`-compatible soft-wrap visual coordinate mapper for `BgSelected` highlighting and mouse click/drag, and a word-coalesced 128-state `editorUndoStack` atop `bubbles/v2/textarea`; and (3) `selection.go` adding `ModeVisual` (`V`) paragraph selection, `NORMAL` clean-Markdown copy/cut/paste (`y`/`Y`/`d`/`x`/`p`/`P`), a disk-backed 32-entry `manuscriptUndoStack` (`u`/`Ctrl+R`) with external-edit hash protection, and column-aware read-only mouse drag selection across Manuscript, Reference `1·Prose`, and Story Bible dossiers.

**Tech Stack:** Go (`CGO_ENABLED=0`), `charm.land/bubbletea/v2`, `charm.land/bubbles/v2` (`textarea`, `textinput`, `viewport`, `key`), `charm.land/lipgloss/v2`, `github.com/atotto/clipboard`, `github.com/charmbracelet/x/ansi`, `github.com/mattn/go-runewidth`, `github.com/rivo/uniseg`, `mise` (`golangci-lint`, `govulncheck`, `go test`, `racedetector`).

**Design Spec:** [`docs/superpowers/specs/2026-12-19-studio-selection-clipboard-undo-design.md`](../specs/2026-12-19-studio-selection-clipboard-undo-design.md)

---

## File Structure

| File | Responsibility |
| :--- | :--- |
| `pkg/studio/clipboard.go` *(new)* | `ClipboardProvider` interface, `hybridClipboard` (register + `atotto/clipboard` + OSC 52 `tea.SetClipboard`), `memoryClipboard` for deterministic tests, and `sanitizeClipboardText`. |
| `pkg/studio/clipboard_test.go` *(new)* | Unit tests for `hybridClipboard`/`memoryClipboard`, `Model.SetClipboard`, `tea.PasteMsg` routing across all active input widgets, and >100-line editor paste uncap. |
| `pkg/studio/whichkey.go` | Add `ModeVisual` to `StudioMode` (`Label() -> "VISUAL"`); mark `cut_paragraph`, `paste_below`, `paste_above`, and `yank_paragraph` in `isModalNonGlobalAction` so migration reports zero false collisions. |
| `pkg/studio/keymap.go` | Register `editor_*` selection/clipboard/undo actions (`catEditor`) and `enter_visual`, `yank_paragraph`, `yank_scene`, `cut_paragraph`, `paste_below`, `paste_above`, `undo_edit`, `redo_edit` in `CanonicalActions()` and `studioKeyMap`. |
| `pkg/studio/editor_selection.go` *(new)* | `editorSelection`, `editorUndoStack` (128 entries, 800ms word-coalescing), `Shift+motion` / `Ctrl+A/C/X/V` / `Ctrl+Z/Y` handlers, format-wrap over selection, `buildEditorVisualLines` soft-wrap mapper, `renderEditorViewWithSelection`, and `editorViewportBounds` mouse hit-testing. |
| `pkg/studio/editor_selection_test.go` *(new)* | Unit tests for keyboard selection, wrap coordinate mapping (soft wraps + wide Unicode runes), `BgSelected` view highlighting, mouse click/drag/middle-click across single-pane/Split/Zen layouts, and word-coalesced undo/redo. |
| `pkg/studio/selection.go` *(new)* | `VISUAL` (`V`) paragraph-range operations, `NORMAL` Markdown copy/cut/paste (`y`/`Y`/`d`/`x`/`p`/`P`), `manuscriptUndoStack` (32 entries with chapter lock, attribution, and external-hash pruning), and `canvasDragSelection` column-aware read-only mouse drag selection & extraction. |
| `pkg/studio/selection_test.go` *(new)* | Unit tests for `VISUAL` mode, `NORMAL` copy/cut/paste Markdown round-tripping, 0-paragraph scene safety, disk undo/redo + external edit pruning, and column-aware drag-to-copy excluding gutters/margins/scrollbars/neighbor panes. |
| `pkg/studio/prose.go` | Support `SelectedRange` (`VISUAL` paragraph highlight) and `DragSelection` (read-only character drag highlight) in `proseBuildOpts` and `renderProseParagraphBlock`. |
| `pkg/studio/render.go` | Add `VisualActive`, `VisualAnchorPara`, `CanvasSel` to `ViewState`; update exhaustive `StudioMode` switches (`effectiveStudioMode`, `renderModePill`, `renderModalCheatsheet`); expose split-editor and prose-column bounds helpers. |
| `pkg/studio/surfaces.go` | Expose contextual-editor textarea bounds helper and Story Bible right-dossier drag column bounds + highlight hook. |
| `pkg/studio/rewrite.go` | Pass `SelectedRange` and `CanvasSel` into `RefPaneRenderOpts` for `RefTabProse` so `VISUAL` mode and drag-select highlight inside Reference `1·Prose`. |
| `pkg/studio/editor.go` | Set `ed.MaxHeight = 0`; reset editor selection/undo on edit start/close; delegate `handleEditorKey` through selection/clipboard/undo; render highlighted `EditorView`; push `manuscriptUndoEntry` on `saveManuscriptEdit` and `commitSceneRewrite`. |
| `pkg/studio/mouse.go` | Route `tea.MouseClickMsg`, `tea.MouseMotionMsg`, and `tea.MouseReleaseMsg` for `INSERT` editor click/drag/middle-click and `NORMAL` column-aware drag-to-copy while preserving non-drag click navigation. |
| `pkg/studio/tui.go` | Initialize `clipboard` provider (`SetClipboard`); route `tea.PasteMsg`, `tea.MouseMotionMsg`, `tea.MouseReleaseMsg`, and async widget messages in `Model.Update`; preserve `ModeVisual` in `syncMode()`; dispatch `VISUAL`, clipboard, and undo/redo actions; prune stale undo entries in `syncExternal()`. |
| `pkg/studio/whichkey_test.go` | Add tests locking `ModeVisual.Label()`, new canonical keybindings, Classic-preset preservation, and zero migration collisions. |
| `docs/STUDIO.md` | Document `VISUAL` mode pill, `INSERT` & `NORMAL` selection/clipboard/undo controls, mouse click/drag selection, and colon commands. |

---

## Code Standards Reminder (`.golangci.yml`)

Every file under `pkg/studio/` must pass `golangci-lint run ./...`:
- `funlen`: max 120 lines / 65 statements per function.
- `gocognit`: max 25; `cyclop`: max 30; `golines`: max 120 chars.
- `mnd`: extract named constants instead of magic numbers (`>= 2`).
- `gochecknoglobals` / `gochecknoinits`: no mutable package globals or `init()` functions.
- `nonamedreturns`: keep return values unnamed.
- `exhaustive`: handle enum switches exhaustively (`StudioMode`, `ViewMode`, `EditKind`, `PromptKind`).
- **Never stage `test-novel/`**: always stage explicit paths with `git add <files...>`.

---

### Task 1: Pure-Go Clipboard Bridge, Uncapped Editor Height & Input Paste Routing

**Files:**
- Create: `pkg/studio/clipboard.go`
- Create: `pkg/studio/clipboard_test.go`
- Modify: `pkg/studio/editor.go:76-88`
- Modify: `pkg/studio/tui.go:70-106`, `pkg/studio/tui.go:220-265`, `pkg/studio/tui.go:340-366`

- [ ] **Step 1: Write failing tests for clipboard fallback, `tea.PasteMsg` routing across all inputs, and >100-line editor paste**

Create `pkg/studio/clipboard_test.go`:

```go
package studio

import (
	"errors"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

func TestHybridClipboardFallbackAndSanitize(t *testing.T) {
	t.Parallel()

	var written string
	cb := &hybridClipboard{
		writeOS: func(s string) error {
			written = s
			return nil
		},
		readOS: func() (string, error) {
			return "", errors.New("no display")
		},
	}

	cmd := cb.Copy("line one\r\nline two")
	if cmd == nil {
		t.Fatal("expected OSC 52 SetClipboard tea.Cmd from Copy")
	}
	if written != "line one\nline two" {
		t.Fatalf("writeOS got %q, want normalized LF text", written)
	}
	got, err := cb.Read()
	if err != nil {
		t.Fatalf("expected register fallback without error, got %v", err)
	}
	if got != "line one\nline two" {
		t.Fatalf("Read() fallback = %q, want %q", got, "line one\nline two")
	}
}

func TestPasteMsgRoutesToActiveInputsAndUncapsEditorLines(t *testing.T) {
	t.Parallel()

	snap := makeMinimalRenderSnapshot()
	m := NewModel(snap, Options{View: ViewManuscript, Width: 120, Height: 30})
	m.SetClipboard(newMemoryClipboard())

	// 1. Search input receives tea.PasteMsg.
	m.beginSearchPrompt()
	_, _ = m.Update(tea.PasteMsg{Content: "lantern"})
	if got := m.searchInput.Value(); got != "lantern" {
		t.Fatalf("searchInput after PasteMsg = %q, want %q", got, "lantern")
	}
	_, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})

	// 2. Command/jump input receives tea.PasteMsg.
	m.beginJumpPrompt()
	_, _ = m.Update(tea.PasteMsg{Content: "ch1"})
	if got := m.jumpInput.Value(); got != "ch1" {
		t.Fatalf("jumpInput after PasteMsg = %q, want %q", got, "ch1")
	}
	_, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})

	// 3. Single-line prompt input receives tea.PasteMsg.
	m.beginPrompt(PromptAddComment)
	_, _ = m.Update(tea.PasteMsg{Content: "tighten pacing"})
	if got := m.promptInput.Value(); got != "tighten pacing" {
		t.Fatalf("promptInput after PasteMsg = %q, want %q", got, "tighten pacing")
	}
	_, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})

	// 4. Bible filter input receives tea.PasteMsg.
	m.beginBibleFilterPrompt()
	_, _ = m.Update(tea.PasteMsg{Content: "elena"})
	if got := m.bibleFilterInput.Value(); got != "elena" {
		t.Fatalf("bibleFilterInput after PasteMsg = %q, want %q", got, "elena")
	}
	_, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})

	// 5. Manuscript INSERT editor receives >100-line PasteMsg without truncation (MaxHeight == 0).
	m.setView(ViewManuscript)
	m.beginManuscriptEdit(EditInsertBelow)
	lines := make([]string, 120)
	for i := range lines {
		lines[i] = "Line"
	}
	bigPaste := strings.Join(lines, "\n")
	_, _ = m.Update(tea.PasteMsg{Content: bigPaste})
	if gotLines := len(strings.Split(m.editor.Value(), "\n")); gotLines < 120 {
		t.Fatalf("editor truncated paste to %d lines, want >= 120", gotLines)
	}
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `go test -v -run 'TestHybridClipboardFallbackAndSanitize|TestPasteMsgRoutesToActiveInputsAndUncapsEditorLines' ./pkg/studio`
Expected: FAIL (`undefined: hybridClipboard`, `undefined: newMemoryClipboard`, `m.SetClipboard undefined`).

- [ ] **Step 3: Implement `pkg/studio/clipboard.go`, uncap `m.editor.MaxHeight`, and route `tea.PasteMsg` in `pkg/studio/tui.go`**

Create `pkg/studio/clipboard.go`:

```go
package studio

import (
	"errors"
	"strings"
	"sync"

	tea "charm.land/bubbletea/v2"
	"github.com/atotto/clipboard"
)

// ClipboardProvider abstracts clipboard read/write for studio panes so tests can run
// without touching the host OS clipboard while interactive runs use OS + OSC 52 + register.
type ClipboardProvider interface {
	Copy(text string) tea.Cmd
	Read() (string, error)
}

type hybridClipboard struct {
	mu       sync.Mutex
	register string
	writeOS  func(string) error
	readOS   func() (string, error)
}

func newHybridClipboard() *hybridClipboard {
	return &hybridClipboard{
		writeOS: clipboard.WriteAll,
		readOS:  clipboard.ReadAll,
	}
}

func (c *hybridClipboard) Copy(text string) tea.Cmd {
	clean := sanitizeClipboardText(text)
	c.mu.Lock()
	c.register = clean
	writeFn := c.writeOS
	c.mu.Unlock()
	if writeFn != nil {
		_ = writeFn(clean)
	}
	return tea.SetClipboard(clean)
}

func (c *hybridClipboard) Read() (string, error) {
	c.mu.Lock()
	readFn := c.readOS
	reg := c.register
	c.mu.Unlock()
	if readFn != nil {
		if text, err := readFn(); err == nil {
			clean := sanitizeClipboardText(text)
			if clean != "" || reg == "" {
				return clean, nil
			}
		}
	}
	if reg != "" {
		return reg, nil
	}
	return "", errors.New("clipboard is empty")
}

// memoryClipboard is a thread-safe in-memory ClipboardProvider for deterministic tests.
type memoryClipboard struct {
	mu         sync.Mutex
	text       string
	copyCalls  int
	lastCopied string
	readErr    error
}

func newMemoryClipboard() *memoryClipboard {
	return &memoryClipboard{}
}

func (c *memoryClipboard) Copy(text string) tea.Cmd {
	clean := sanitizeClipboardText(text)
	c.mu.Lock()
	c.text = clean
	c.lastCopied = clean
	c.copyCalls++
	c.mu.Unlock()
	return tea.SetClipboard(clean)
}

func (c *memoryClipboard) Read() (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.readErr != nil {
		return "", c.readErr
	}
	return c.text, nil
}

func (c *memoryClipboard) SetText(text string) {
	c.mu.Lock()
	c.text = sanitizeClipboardText(text)
	c.mu.Unlock()
}

func sanitizeClipboardText(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	return strings.ReplaceAll(s, "\r", "\n")
}
```

In `pkg/studio/editor.go` (`initEditorAndPrompt`), add `ed.MaxHeight = 0` right after `ed.ShowLineNumbers = false`:

```go
	ed := textarea.New()
	ed.Prompt = ""
	ed.ShowLineNumbers = false
	ed.MaxHeight = 0
```

In `pkg/studio/tui.go`:
1. Add `clipboard ClipboardProvider` field to `Model` struct, initialize `clipboard: newHybridClipboard()` in `NewModel`, and add:

```go
// SetClipboard overrides the model's clipboard provider (used by tests to avoid host OS clipboard mutation).
func (m *Model) SetClipboard(p ClipboardProvider) {
	if p == nil {
		m.clipboard = newHybridClipboard()
		return
	}
	m.clipboard = p
}

func (m *Model) activeClipboard() ClipboardProvider {
	if m.clipboard == nil {
		m.clipboard = newHybridClipboard()
	}
	return m.clipboard
}
```

2. In `Model.Update`, add `case tea.PasteMsg:` and update `default:` to delegate to `handlePasteMsg` and `forwardAuxMsgToFocusedInput`:

```go
	case tea.PasteMsg:
		return m.handlePasteMsg(ev)
	default:
		return m.forwardAuxMsgToFocusedInput(msg)
```

Add the two concise helper methods in `pkg/studio/tui.go`:

```go
func (m *Model) handlePasteMsg(msg tea.PasteMsg) (tea.Model, tea.Cmd) {
	clean := sanitizeClipboardText(msg.Content)
	if clean == "" {
		return m, nil
	}
	switch {
	case m.state.PaletteOpen:
		var cmd tea.Cmd
		m.paletteInput, cmd = m.paletteInput.Update(tea.PasteMsg{Content: clean})
		m.refreshPaletteEntries()
		return m, cmd
	case m.state.EditMode == EditBibleNote || m.state.EditMode == EditSceneSheet:
		return m, m.updateActiveFormMsg(tea.PasteMsg{Content: clean})
	case isManuscriptEditMode(m.state.EditMode) && !m.state.DraftPaused:
		m.insertEditorPastedText(clean)
		return m, nil
	case m.state.PromptMode != PromptNone:
		var cmd tea.Cmd
		m.promptInput, cmd = m.promptInput.Update(tea.PasteMsg{Content: clean})
		m.state.PromptView = m.promptInput.View()
		return m, cmd
	case m.bibleFilterInput.Focused():
		var cmd tea.Cmd
		m.bibleFilterInput, cmd = m.bibleFilterInput.Update(tea.PasteMsg{Content: clean})
		m.syncBibleFilterState()
		m.snapToFirstFilteredNote()
		return m, batchNonNilCmds(cmd, m.syncAssetPreviews())
	case m.searchInput.Focused():
		var cmd tea.Cmd
		m.searchInput, cmd = m.searchInput.Update(tea.PasteMsg{Content: clean})
		m.syncSearchState()
		return m, cmd
	case m.jumpInput.Focused():
		var cmd tea.Cmd
		m.jumpInput, cmd = m.jumpInput.Update(tea.PasteMsg{Content: clean})
		m.syncJumpState()
		return m, cmd
	default:
		return m, nil
	}
}

func (m *Model) forwardAuxMsgToFocusedInput(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch {
	case m.state.PaletteOpen:
		var cmd tea.Cmd
		m.paletteInput, cmd = m.paletteInput.Update(msg)
		m.state.PaletteView = m.paletteInput.View()
		return m, cmd
	case m.state.EditMode == EditBibleNote || m.state.EditMode == EditSceneSheet:
		return m, m.updateActiveFormMsg(msg)
	case isManuscriptEditMode(m.state.EditMode) && !m.state.DraftPaused && m.editor.Focused():
		var cmd tea.Cmd
		m.editor, cmd = m.editor.Update(msg)
		m.updateEditorLivePreview()
		return m, cmd
	case m.state.PromptMode != PromptNone:
		var cmd tea.Cmd
		m.promptInput, cmd = m.promptInput.Update(msg)
		m.state.PromptView = m.promptInput.View()
		return m, cmd
	case m.bibleFilterInput.Focused():
		var cmd tea.Cmd
		m.bibleFilterInput, cmd = m.bibleFilterInput.Update(msg)
		m.syncBibleFilterState()
		return m, cmd
	case m.searchInput.Focused():
		var cmd tea.Cmd
		m.searchInput, cmd = m.searchInput.Update(msg)
		m.syncSearchState()
		return m, cmd
	case m.jumpInput.Focused():
		var cmd tea.Cmd
		m.jumpInput, cmd = m.jumpInput.Update(msg)
		m.syncJumpState()
		return m, cmd
	default:
		return m, nil
	}
}
```

And add the initial `insertEditorPastedText` helper in `pkg/studio/editor.go` (Task 3 upgrades it to replace active selection and push an undo snapshot):

```go
func (m *Model) insertEditorPastedText(text string) {
	m.editor.InsertString(text)
	m.confirmEscSingle = false
	m.updateEditorLivePreview()
}
```

- [ ] **Step 4: Run tests and lint to verify Task 1 passes**

Run: `go test -v -run 'TestHybridClipboardFallbackAndSanitize|TestPasteMsgRoutesToActiveInputsAndUncapsEditorLines' ./pkg/studio && golangci-lint run ./pkg/studio/...`
Expected: PASS, 0 lint issues.

- [ ] **Step 5: Commit Task 1**

```bash
git add pkg/studio/clipboard.go pkg/studio/clipboard_test.go pkg/studio/editor.go pkg/studio/tui.go
git commit -m "feat(studio): add clipboard bridge, route PasteMsg to all inputs, and uncap editor height"
```

---

### Task 2: `ModeVisual`, Canonical Selection/Clipboard/Undo Actions & Keymap Rules

**Files:**
- Modify: `pkg/studio/whichkey.go:22-77`, `pkg/studio/whichkey.go:706-718`
- Modify: `pkg/studio/keymap.go:37-270`, `pkg/studio/keymap.go:460-530`, `pkg/studio/keymap.go:735-895`, `pkg/studio/keymap.go:1120-1240`
- Modify: `pkg/studio/render.go:140-220`, `pkg/studio/render.go:380-430`, `pkg/studio/render.go:1220-1245`
- Modify: `pkg/studio/tui.go:425-445`
- Test: `pkg/studio/whichkey_test.go`

- [ ] **Step 1: Write failing tests for `ModeVisual`, new canonical actions, Classic preservation, and zero false migration collisions**

Append to `pkg/studio/whichkey_test.go`:

```go
func TestVisualModeAndClipboardUndoKeymapDefaults(t *testing.T) {
	t.Parallel()

	if ModeVisual.Label() != "VISUAL" {
		t.Fatalf("ModeVisual.Label() = %q, want VISUAL", ModeVisual.Label())
	}

	modal := NewKeyMapWithPreset(KeymapPresetModal, nil)
	for _, tc := range []struct {
		action string
		key    string
	}{
		{actionEnterVisual, "V"},
		{actionYankPara, "y"},
		{actionYankScene, "Y"},
		{actionCutPara, "d"},
		{actionCutPara, "x"},
		{actionPasteBelow, "p"},
		{actionPasteAbove, "P"},
		{actionUndoEdit, "u"},
		{actionRedoEdit, "ctrl+r"},
		{actionEditorSelectLeft, "shift+left"},
		{actionEditorSelectRight, "shift+right"},
		{actionEditorSelectUp, "shift+up"},
		{actionEditorSelectDown, "shift+down"},
		{actionEditorSelectWordLeft, "alt+shift+left"},
		{actionEditorSelectWordRight, "alt+shift+right"},
		{actionEditorSelectSentenceLeft, "ctrl+shift+left"},
		{actionEditorSelectSentenceRight, "ctrl+shift+right"},
		{actionEditorSelectParaUp, "ctrl+shift+up"},
		{actionEditorSelectParaDown, "ctrl+shift+down"},
		{actionEditorSelectLineStart, "shift+home"},
		{actionEditorSelectLineEnd, "shift+end"},
		{actionEditorSelectAll, "ctrl+a"},
		{actionEditorCopy, "ctrl+c"},
		{actionEditorCut, "ctrl+x"},
		{actionEditorPaste, "ctrl+v"},
		{actionEditorUndo, "ctrl+z"},
		{actionEditorRedo, "ctrl+y"},
		{actionEditorRedo, "ctrl+shift+z"},
	} {
		if !modal.MatchesDirect(tc.action, tc.key) {
			t.Fatalf("modal %s missing direct binding %q (got %v)", tc.action, tc.key, modal.BindingsFor(tc.action))
		}
	}

	// Classic preset must keep p/P for prev_scene/prev_chapter without hijacking them for paste.
	classic := NewKeyMapWithPreset(KeymapPresetClassic, nil)
	if !classic.MatchesDirect("prev_scene", "p") || !classic.MatchesDirect("prev_chapter", "P") {
		t.Fatalf("classic p/P navigation broken: prev_scene=%v prev_chapter=%v",
			classic.BindingsFor("prev_scene"), classic.BindingsFor("prev_chapter"))
	}
	if classic.MatchesDirect(actionPasteBelow, "p") || classic.MatchesDirect(actionPasteAbove, "P") {
		t.Fatalf("classic preset must not bind p/P directly to paste: below=%v above=%v",
			classic.BindingsFor(actionPasteBelow), classic.BindingsFor(actionPasteAbove))
	}

	// Default modal bindings must produce zero migration collisions.
	_, rep := MigrateStudioKeybindings(core.StudioConfig{KeymapPreset: KeymapPresetModal}, KeymapPresetModal)
	if len(rep.Collisions) != 0 {
		t.Fatalf("unexpected modal collisions: %+v", rep.Collisions)
	}

	// VISUAL pill renders when VisualActive is set.
	snap := makeMinimalRenderSnapshot()
	frame := ansi.Strip(RenderFrame(snap, ViewState{
		View:         ViewManuscript,
		KeymapPreset: KeymapPresetModal,
		VisualActive: true,
		Width:        110,
		Height:       28,
	}))
	if !strings.Contains(frame, "VISUAL") {
		t.Fatalf("expected VISUAL mode pill in frame:\n%s", frame)
	}
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `go test -v -run TestVisualModeAndClipboardUndoKeymapDefaults ./pkg/studio`
Expected: FAIL (`undefined: ModeVisual`, `undefined: actionEnterVisual`, `VisualActive unknown field`).

- [ ] **Step 3: Implement `ModeVisual`, canonical action constants/specs/bindings, `ViewState.VisualActive`, and exhaustive switches**

1. In `pkg/studio/whichkey.go`:
   - Add `ModeVisual` to the `StudioMode` iota block and `case ModeVisual: return "VISUAL"` to `StudioMode.Label()`.
   - Add `actionYankPara`, `actionCutPara`, `actionPasteBelow`, `actionPasteAbove` to the `switch actionID` in `isModalNonGlobalAction`.

2. In `pkg/studio/keymap.go`:
   - Add action ID constants:

```go
	actionEnterVisual               = "enter_visual"
	actionYankPara                  = "yank_paragraph"
	actionYankScene                 = "yank_scene"
	actionCutPara                   = "cut_paragraph"
	actionPasteBelow                = "paste_below"
	actionPasteAbove                = "paste_above"
	actionUndoEdit                  = "undo_edit"
	actionRedoEdit                  = "redo_edit"
	actionEditorSelectLeft          = "editor_select_left"
	actionEditorSelectRight         = "editor_select_right"
	actionEditorSelectUp            = "editor_select_up"
	actionEditorSelectDown          = "editor_select_down"
	actionEditorSelectWordLeft      = "editor_select_word_left"
	actionEditorSelectWordRight     = "editor_select_word_right"
	actionEditorSelectSentenceLeft  = "editor_select_sentence_left"
	actionEditorSelectSentenceRight = "editor_select_sentence_right"
	actionEditorSelectParaUp        = "editor_select_para_up"
	actionEditorSelectParaDown      = "editor_select_para_down"
	actionEditorSelectLineStart     = "editor_select_line_start"
	actionEditorSelectLineEnd       = "editor_select_line_end"
	actionEditorSelectAll           = "editor_select_all"
	actionEditorCopy                = "editor_copy"
	actionEditorCut                 = "editor_cut"
	actionEditorPaste               = "editor_paste"
	actionEditorUndo                = "editor_undo"
	actionEditorRedo                = "editor_redo"
```

   - Add matching `key.Binding` fields on `studioKeyMap` (`EnterVisual`, `YankPara`, `YankScene`, `CutPara`, `PasteBelow`, `PasteAbove`, `UndoEdit`, `RedoEdit`, and `EditorSelectLeft`..`EditorRedo`), append a new `clipboardAndUndoActions()` helper to `CanonicalActions()` and `editorSelectionActions()` to `CanonicalActions()`, and wire each field in `keyFieldTargets`:

```go
func clipboardAndUndoActions() []ActionSpec {
	return []ActionSpec{
		{
			ID: actionEnterVisual, Category: catEditing, Title: "Visual Paragraph Selection",
			Keywords: actionKeywords("visual select range paragraphs highlight"), Command: ":visual",
			ModalDefault: []string{"V"}, ClassicDef: []string{"V"},
		},
		{
			ID: actionYankPara, Category: catBuffer, Title: "Copy Active Paragraph",
			Keywords: actionKeywords("copy yank clipboard paragraph markdown"), Command: ":yank",
			ModalDefault: []string{"y", "<leader> b y"}, ClassicDef: []string{"<leader> b y"},
		},
		{
			ID: actionYankScene, Category: catBuffer, Title: "Copy Entire Scene / Note",
			Keywords: actionKeywords("copy yank clipboard scene note full"), Command: ":yank-scene",
			ModalDefault: []string{"Y", "<leader> b Y"}, ClassicDef: []string{"<leader> b Y"},
		},
		{
			ID: actionCutPara, Category: catBuffer, Title: "Cut Paragraph(s)",
			Keywords: actionKeywords("cut delete remove clipboard paragraph"), Command: ":cut",
			ModalDefault: []string{"d", "x", "<leader> b d"}, ClassicDef: []string{"<leader> b d"},
		},
		{
			ID: actionPasteBelow, Category: catBuffer, Title: "Paste Paragraph(s) Below",
			Keywords: actionKeywords("paste insert clipboard below after"), Command: ":paste",
			ModalDefault: []string{"p", "<leader> b p"}, ClassicDef: []string{"<leader> b p"},
		},
		{
			ID: actionPasteAbove, Category: catBuffer, Title: "Paste Paragraph(s) Above",
			Keywords: actionKeywords("paste insert clipboard above before"), Command: ":paste-above",
			ModalDefault: []string{"P", "<leader> b P"}, ClassicDef: []string{"<leader> b P"},
		},
		{
			ID: actionUndoEdit, Category: catBuffer, Title: "Undo Manuscript Edit",
			Keywords: actionKeywords("undo revert restore previous"), Command: ":undo",
			ModalDefault: []string{"u", "<leader> b u"}, ClassicDef: []string{"u"},
		},
		{
			ID: actionRedoEdit, Category: catBuffer, Title: "Redo Manuscript Edit",
			Keywords: actionKeywords("redo reapply restore"), Command: ":redo",
			ModalDefault: []string{"ctrl+r", "<leader> b R"}, ClassicDef: []string{"ctrl+r"},
		},
	}
}

func editorSelectionActions() []ActionSpec {
	return []ActionSpec{
		{
			ID: actionEditorSelectLeft, Category: catEditor, Title: "Select Character Left",
			Keywords:     actionKeywords("select highlight char left"),
			ModalDefault: []string{"shift+left"}, ClassicDef: []string{"shift+left"},
		},
		{
			ID: actionEditorSelectRight, Category: catEditor, Title: "Select Character Right",
			Keywords:     actionKeywords("select highlight char right"),
			ModalDefault: []string{"shift+right"}, ClassicDef: []string{"shift+right"},
		},
		{
			ID: actionEditorSelectUp, Category: catEditor, Title: "Select Line Up",
			Keywords:     actionKeywords("select highlight line up"),
			ModalDefault: []string{"shift+up"}, ClassicDef: []string{"shift+up"},
		},
		{
			ID: actionEditorSelectDown, Category: catEditor, Title: "Select Line Down",
			Keywords:     actionKeywords("select highlight line down"),
			ModalDefault: []string{"shift+down"}, ClassicDef: []string{"shift+down"},
		},
		{
			ID: actionEditorSelectWordLeft, Category: catEditor, Title: "Select Word Left",
			Keywords:     actionKeywords("select highlight word left"),
			ModalDefault: []string{"alt+shift+left"}, ClassicDef: []string{"alt+shift+left"},
		},
		{
			ID: actionEditorSelectWordRight, Category: catEditor, Title: "Select Word Right",
			Keywords:     actionKeywords("select highlight word right"),
			ModalDefault: []string{"alt+shift+right"}, ClassicDef: []string{"alt+shift+right"},
		},
		{
			ID: actionEditorSelectSentenceLeft, Category: catEditor, Title: "Select Sentence Left",
			Keywords:     actionKeywords("select highlight sentence left"),
			ModalDefault: []string{"ctrl+shift+left"}, ClassicDef: []string{"ctrl+shift+left"},
		},
		{
			ID: actionEditorSelectSentenceRight, Category: catEditor, Title: "Select Sentence Right",
			Keywords:     actionKeywords("select highlight sentence right"),
			ModalDefault: []string{"ctrl+shift+right"}, ClassicDef: []string{"ctrl+shift+right"},
		},
		{
			ID: actionEditorSelectParaUp, Category: catEditor, Title: "Select Paragraph Up",
			Keywords:     actionKeywords("select highlight paragraph up"),
			ModalDefault: []string{"ctrl+shift+up"}, ClassicDef: []string{"ctrl+shift+up"},
		},
		{
			ID: actionEditorSelectParaDown, Category: catEditor, Title: "Select Paragraph Down",
			Keywords:     actionKeywords("select highlight paragraph down"),
			ModalDefault: []string{"ctrl+shift+down"}, ClassicDef: []string{"ctrl+shift+down"},
		},
		{
			ID: actionEditorSelectLineStart, Category: catEditor, Title: "Select to Line Start",
			Keywords:     actionKeywords("select highlight home start"),
			ModalDefault: []string{"shift+home"}, ClassicDef: []string{"shift+home"},
		},
		{
			ID: actionEditorSelectLineEnd, Category: catEditor, Title: "Select to Line End",
			Keywords:     actionKeywords("select highlight end"),
			ModalDefault: []string{"shift+end"}, ClassicDef: []string{"shift+end"},
		},
		{
			ID: actionEditorSelectAll, Category: catEditor, Title: "Select All Text",
			Keywords:     actionKeywords("select all buffer"),
			ModalDefault: []string{"ctrl+a"}, ClassicDef: []string{"ctrl+a"},
		},
		{
			ID: actionEditorCopy, Category: catEditor, Title: "Copy Selected Text",
			Keywords:     actionKeywords("copy clipboard selection"),
			ModalDefault: []string{"ctrl+c"}, ClassicDef: []string{"ctrl+c"},
		},
		{
			ID: actionEditorCut, Category: catEditor, Title: "Cut Selected Text",
			Keywords:     actionKeywords("cut clipboard selection"),
			ModalDefault: []string{"ctrl+x"}, ClassicDef: []string{"ctrl+x"},
		},
		{
			ID: actionEditorPaste, Category: catEditor, Title: "Paste from Clipboard",
			Keywords:     actionKeywords("paste clipboard"),
			ModalDefault: []string{"ctrl+v"}, ClassicDef: []string{"ctrl+v"},
		},
		{
			ID: actionEditorUndo, Category: catEditor, Title: "Undo Editor Change",
			Keywords:     actionKeywords("undo revert"),
			ModalDefault: []string{"ctrl+z"}, ClassicDef: []string{"ctrl+z"},
		},
		{
			ID: actionEditorRedo, Category: catEditor, Title: "Redo Editor Change",
			Keywords:     actionKeywords("redo reapply"),
			ModalDefault: []string{"ctrl+y", "ctrl+shift+z"}, ClassicDef: []string{"ctrl+y", "ctrl+shift+z"},
		},
	}
}
```

3. In `pkg/studio/render.go`:
   - Add `VisualActive bool` and `VisualAnchorPara int` to `ViewState`.
   - In `effectiveStudioMode(st ViewState)`: add `case st.VisualActive: return ModeVisual` right after `case st.QuickReview && st.View == ViewManuscript:`.
   - In `renderModePill(pal, mode)`: add `case ModeVisual: return pal.selectedRow.Render(label)`.
   - In `renderModalCheatsheet`: add `formatCheatsheetModeLine(pal, ModeVisual, "V range · y copy · d/x cut · p/P paste · Esc")`.
4. In `pkg/studio/tui.go`:
   - Add `func (m *Model) isVisualMode() bool { return m.state.VisualActive && (m.state.View == ViewManuscript || m.state.View == ViewReference) }`.
   - In `Model.syncMode()`: add `case m.isVisualMode(): m.state.Mode = ModeVisual` right after `case m.isReviewMode():`.

- [ ] **Step 4: Run tests and lint to verify Task 2 passes**

Run: `go test -v -run TestVisualModeAndClipboardUndoKeymapDefaults ./pkg/studio && go test ./pkg/studio && golangci-lint run ./pkg/studio/...`
Expected: PASS, 0 lint issues.

- [ ] **Step 5: Commit Task 2**

```bash
git add pkg/studio/whichkey.go pkg/studio/keymap.go pkg/studio/render.go pkg/studio/tui.go pkg/studio/whichkey_test.go
git commit -m "feat(studio): add ModeVisual and canonical selection, clipboard, and undo keybindings"
```

---

### Task 3: `INSERT` Editor Selection, Soft-Wrap Coordinate Mapper, Highlight & Word-Coalesced Undo/Redo

**Files:**
- Create: `pkg/studio/editor_selection.go`
- Create: `pkg/studio/editor_selection_test.go`
- Modify: `pkg/studio/editor.go:175-355`, `pkg/studio/editor.go:695-765`
- Modify: `pkg/studio/tui.go:70-106` (add `editorSel`, `editorUndo`, `editorMouseDragging` fields on `Model`)

- [ ] **Step 1: Write failing tests for `INSERT` keyboard selection, clipboard ops, format wrapping, soft-wrap coordinate mapping, highlighting, and word-coalesced undo/redo**

Create `pkg/studio/editor_selection_test.go`:

```go
package studio

import (
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
)

func TestEditorKeyboardSelectionCopyCutPasteAndFormatWrap(t *testing.T) {
	t.Parallel()

	snap := makeMinimalRenderSnapshot()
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

	// Ctrl+C copies selection without quitting.
	_, cmd := m.Update(tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl})
	if cmd == nil {
		t.Fatal("expected OSC 52 SetClipboard cmd on Ctrl+C with selection")
	}
	if cb.lastCopied != "brave" {
		t.Fatalf("clipboard = %q, want %q", cb.lastCopied, "brave")
	}

	// Ctrl+B wraps selection in **brave**.
	_, _ = m.Update(tea.KeyPressMsg{Code: 'b', Mod: tea.ModCtrl})
	if got := m.editor.Value(); got != "Hello **brave** world" {
		t.Fatalf("after Ctrl+B wrap: value = %q, want %q", got, "Hello **brave** world")
	}

	// Ctrl+Z undoes bold wrap cleanly.
	_, _ = m.Update(tea.KeyPressMsg{Code: 'z', Mod: tea.ModCtrl})
	if got := m.editor.Value(); got != "Hello brave world" {
		t.Fatalf("after Ctrl+Z undo: value = %q, want %q", got, "Hello brave world")
	}

	// Ctrl+A selects all, Ctrl+X cuts all to clipboard, Ctrl+V pastes back.
	_, _ = m.Update(tea.KeyPressMsg{Code: 'a', Mod: tea.ModCtrl})
	if got := m.selectedEditorText(); got != "Hello brave world" {
		t.Fatalf("after Ctrl+A: selected = %q", got)
	}
	_, _ = m.Update(tea.KeyPressMsg{Code: 'x', Mod: tea.ModCtrl})
	if m.editor.Value() != "" {
		t.Fatalf("after Ctrl+X: value = %q, want empty", m.editor.Value())
	}
	if cb.lastCopied != "Hello brave world" {
		t.Fatalf("after Ctrl+X: clipboard = %q", cb.lastCopied)
	}
	_, _ = m.Update(tea.KeyPressMsg{Code: 'v', Mod: tea.ModCtrl})
	if got := m.editor.Value(); got != "Hello brave world" {
		t.Fatalf("after Ctrl+V: value = %q, want restored text", got)
	}

	// Ctrl+C with NO selection in INSERT is a safe no-op (must NOT quit).
	m.clearEditorSelection()
	_, quitCmd := m.Update(tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl})
	if quitCmd != nil {
		if msg := quitCmd(); msg == tea.Quit() {
			t.Fatal("Ctrl+C with no selection in INSERT must not quit")
		}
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

	// Word-coalesced undo groups rapid non-whitespace typing into one undo step, splitting on space.
	var stack editorUndoStack
	t0 := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	stack.reset("", 0, editorSelection{})
	stack.recordTyping("h", 1, false, t0)
	stack.recordTyping("he", 2, false, t0.Add(100*time.Millisecond))
	stack.recordTyping("hey", 3, false, t0.Add(200*time.Millisecond))
	stack.recordTyping("hey ", 4, true, t0.Add(250*time.Millisecond))
	stack.recordTyping("you", 7, false, t0.Add(300*time.Millisecond))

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
}
```

- [ ] **Step 2: Run tests to verify they fail**

Run: `go test -v -run 'TestEditorKeyboardSelectionCopyCutPasteAndFormatWrap|TestEditorSoftWrapCoordinateMappingAndUndoCoalescing' ./pkg/studio`
Expected: FAIL (`undefined: buildEditorVisualLines`, `undefined: editorUndoStack`, etc.).

- [ ] **Step 3: Implement `pkg/studio/editor_selection.go` and wire it into `pkg/studio/editor.go` and `pkg/studio/tui.go`**

Create `pkg/studio/editor_selection.go` with concise, lint-clean functions (`<= 120 lines`, no magic numbers):

```go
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
	editorUndoCap        = 128
	editorUndoCoalesceMs = 800 * time.Millisecond
)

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
	u.redoBuf = u.redoBuf[:0]
	if len(u.undoBuf) > 0 && u.undoBuf[len(u.undoBuf)-1].value == before.value &&
		u.undoBuf[len(u.undoBuf)-1].cursor == before.cursor {
		return
	}
	u.undoBuf = append(u.undoBuf, before)
	if len(u.undoBuf) > editorUndoCap {
		u.undoBuf = u.undoBuf[len(u.undoBuf)-editorUndoCap:]
	}
}

func (u *editorUndoStack) recordTyping(afterVal string, afterCursor int, isBreak bool, now time.Time) {
	u.redoBuf = u.redoBuf[:0]
	if !u.hasBase {
		u.currentBase = editorUndoSnapshot{value: "", cursor: 0}
		u.hasBase = true
	}
	if !u.inTypingRun || isBreak || now.Sub(u.lastTypingAt) > editorUndoCoalesceMs {
		u.pushBoundary(u.currentBase)
		u.inTypingRun = !isBreak
	}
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
	last := u.undoBuf[len(u.undoBuf)-1]
	u.undoBuf = u.undoBuf[:len(u.undoBuf)-1]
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
	next := u.redoBuf[len(u.redoBuf)-1]
	u.redoBuf = u.redoBuf[:len(u.redoBuf)-1]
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

	rows := make([]string, 0, max(1, height))
	for i := range max(1, height) {
		vIdx := scrollY + i
		if vIdx < 0 || vIdx >= len(vlines) {
			rows = append(rows, strings.Repeat(" ", max(1, width)))
			continue
		}
		rows = append(rows, renderSelectedVisualLine(
			vlines[vIdx], startOff, endOff, cursorOffset, focused, width, textStyle, selStyle, curStyle,
		))
	}
	return strings.Join(rows, "\n")
}

func renderSelectedVisualLine(
	vl editorVisualLine,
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
	if focused && cursorOffset == eolOff && usedW < width {
		sb.WriteString(curStyle.Render(" "))
		usedW++
	} else if eolOff >= startOff && eolOff < endOff && usedW < width {
		sb.WriteString(selStyle.Render(" "))
		usedW++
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
	next := make([]rune, 0, len(runes)+len(mRunes)*bibleColSplitDivisor)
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
		return cmd, true
	}
	if handled := m.handleEditorShiftSelectKey(msg); handled {
		m.confirmEscSingle = false
		m.updateEditorLivePreview()
		return nil, true
	}
	return m.handleEditorActiveSelectionEditKey(msg)
}

func (m *Model) handleEditorClipboardUndoKey(msg tea.KeyPressMsg) (tea.Cmd, bool) {
	switch {
	case key.Matches(msg, m.keys.EditorSelectAll):
		total := utf8.RuneCountInString(m.editor.Value())
		m.setEditorValueAndCursor(m.editor.Value(), total)
		m.editorSel = editorSelection{active: total > 0, anchor: 0, head: total}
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
			m.state.StatusBanner = "clipboard is empty"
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
	var target int
	switch {
	case key.Matches(msg, m.keys.EditorSelectLeft):
		target = max(0, cur-1)
	case key.Matches(msg, m.keys.EditorSelectRight):
		target = min(total, cur+1)
	case key.Matches(msg, m.keys.EditorSelectUp):
		m.editor.CursorUp()
		target = m.currentEditorRuneOffset()
	case key.Matches(msg, m.keys.EditorSelectDown):
		m.editor.CursorDown()
		target = m.currentEditorRuneOffset()
	case key.Matches(msg, m.keys.EditorSelectLineStart):
		m.editor.CursorStart()
		target = m.currentEditorRuneOffset()
	case key.Matches(msg, m.keys.EditorSelectLineEnd):
		m.editor.CursorEnd()
		target = m.currentEditorRuneOffset()
	case key.Matches(msg, m.keys.EditorSelectWordLeft):
		target = m.stepEditorWordTarget(-1)
	case key.Matches(msg, m.keys.EditorSelectWordRight):
		target = m.stepEditorWordTarget(1)
	case key.Matches(msg, m.keys.EditorSelectSentenceLeft):
		moveEditorSentence(&m.editor, -1)
		target = m.currentEditorRuneOffset()
	case key.Matches(msg, m.keys.EditorSelectSentenceRight):
		moveEditorSentence(&m.editor, 1)
		target = m.currentEditorRuneOffset()
	case key.Matches(msg, m.keys.EditorSelectParaUp):
		moveEditorParagraph(&m.editor, -1)
		target = m.currentEditorRuneOffset()
	case key.Matches(msg, m.keys.EditorSelectParaDown):
		moveEditorParagraph(&m.editor, 1)
		target = m.currentEditorRuneOffset()
	default:
		return false
	}
	row, col := runeOffsetToRowCol(val, target)
	moveTextareaCursor(&m.editor, row, col)
	m.editorSel = editorSelection{active: anchor != target, anchor: anchor, head: target}
	return true
}

func (m *Model) stepEditorWordTarget(dir int) int {
	if !moveEditorWord(&m.editor, dir) {
		k := tea.KeyPressMsg{Code: tea.KeyLeft, Mod: tea.ModAlt}
		if dir > 0 {
			k = tea.KeyPressMsg{Code: tea.KeyRight, Mod: tea.ModAlt}
		}
		m.editor, _ = m.editor.Update(k)
	}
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
		key.Matches(msg, m.keys.EditorDeleteWordBack, m.keys.EditorDeleteWordFwd):
		m.replaceEditorRange(a, b, "")
		return nil, true
	case tok == keyNameEnter:
		m.replaceEditorRange(a, b, "\n")
		return nil, true
	case tok == keyNameLeft:
		m.clearEditorSelection()
		row, col := runeOffsetToRowCol(m.editor.Value(), a)
		moveTextareaCursor(&m.editor, row, col)
		m.updateEditorLivePreview()
		return nil, true
	case tok == keyNameRight:
		m.clearEditorSelection()
		row, col := runeOffsetToRowCol(m.editor.Value(), b)
		moveTextareaCursor(&m.editor, row, col)
		m.updateEditorLivePreview()
		return nil, true
	case msg.Text != "" && msg.Mod == 0:
		m.replaceEditorRange(a, b, msg.Text)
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
```

Wire into `pkg/studio/tui.go` (`Model` struct): add `editorSel editorSelection`, `editorUndo editorUndoStack`, `editorMouseDragging bool`.

Wire into `pkg/studio/editor.go`:
1. In `beginManuscriptEdit` and `beginSceneRewrite`, reset `m.clearEditorSelection()`, `m.editorMouseDragging = false`, and `m.editorUndo.reset(initial, m.currentEditorRuneOffset(), editorSelection{})`.
2. In `clearManuscriptEditorState`, call `m.clearEditorSelection()`, `m.editorMouseDragging = false`, `m.editorUndo.reset("", 0, editorSelection{})`.
3. In `handleEditorKey`:
   - Route `EditorBold` -> `if !m.wrapEditorSelection("**") { m.editorUndo.pushBoundary(...); m.editor.InsertString("**") }`.
   - Route `EditorItalic` -> `if !m.wrapEditorSelection("*") { m.editorUndo.pushBoundary(...); m.editor.InsertString("*") }`.
   - Before `handleEditorMotionKey`, call `if cmd, handled := m.handleEditorSelectionOrClipboardKey(msg); handled { return m, cmd }`.
   - When delegating to `m.editor.Update(msg)`, capture `beforeVal := m.editor.Value()`, `beforeCur := m.currentEditorRuneOffset()`, and after `m.editor.Update(msg)` if `m.editor.Value() != beforeVal`, call `m.editorUndo.recordTyping(m.editor.Value(), m.currentEditorRuneOffset(), isBreak, time.Now())` (where `isBreak := msg.Text == " " || normalizeKeyToken(msg.String()) == keyNameEnter || len(m.editor.Value()) < len(beforeVal)`).
4. In `updateEditorLivePreview`, render `m.state.EditorView` using `renderEditorViewWithSelection(DerivePalette(m.state.Theme), raw, m.editorSel, m.editor.ScrollYOffset(), m.editor.Width(), m.editor.Height(), m.currentEditorRuneOffset(), m.editor.Focused(), m.editor.View())`.

- [ ] **Step 4: Run tests and lint to verify Task 3 passes**

Run: `go test -v -run 'TestEditorKeyboardSelection|TestEditorSoftWrapCoordinate' ./pkg/studio && go test ./pkg/studio && golangci-lint run ./pkg/studio/...`
Expected: PASS, 0 lint issues.

- [ ] **Step 5: Commit Task 3**

```bash
git add pkg/studio/editor_selection.go pkg/studio/editor_selection_test.go pkg/studio/editor.go pkg/studio/tui.go
git commit -m "feat(studio): add INSERT selection, soft-wrap highlighter, clipboard ops, and editor undo/redo"
```

---

### Task 4: `INSERT` Editor Mouse Click-to-Cursor, Drag Selection & Middle-Click Paste

**Files:**
- Modify: `pkg/studio/editor_selection.go` (add `editorRect` & `editorViewportBounds` for single-pane, Split, and Zen layouts)
- Modify: `pkg/studio/mouse.go` (add `handleEditorMouseClick`, `handleEditorMouseMotion`, `handleEditorMouseRelease`)
- Modify: `pkg/studio/tui.go:340-355` (handle `tea.MouseMotionMsg` and `tea.MouseReleaseMsg`)
- Test: `pkg/studio/editor_selection_test.go`

- [ ] **Step 1: Write failing tests for mouse click-to-cursor, drag-to-select, and middle-click paste in single-pane and Split `INSERT` layouts**

Append to `pkg/studio/editor_selection_test.go`:

```go
func TestEditorMouseClickDragAndMiddleClickPaste(t *testing.T) {
	t.Parallel()

	snap := makeMinimalRenderSnapshot()
	m := NewModel(snap, Options{View: ViewManuscript, Width: 120, Height: 30})
	cb := newMemoryClipboard()
	cb.SetText("INSERTED ")
	m.SetClipboard(cb)

	m.beginManuscriptEdit(EditInsertBelow)
	m.editor.SetValue("Alpha beta gamma")
	moveTextareaCursor(&m.editor, 0, 0)
	m.updateEditorLivePreview()

	bounds, ok := m.editorViewportBounds()
	if !ok {
		t.Fatal("expected valid editorViewportBounds in INSERT mode")
	}

	// 1. Left-click at col 6 ("beta") places cursor at offset 6.
	_, _ = m.Update(tea.MouseClickMsg{Button: tea.MouseLeft, X: bounds.x + 6, Y: bounds.y})
	if got := m.currentEditorRuneOffset(); got != 6 {
		t.Fatalf("after left-click at +6: offset = %d, want 6", got)
	}

	// 2. Drag to col 10 selects "beta".
	_, _ = m.Update(tea.MouseMotionMsg{Button: tea.MouseLeft, X: bounds.x + 10, Y: bounds.y})
	_, _ = m.Update(tea.MouseReleaseMsg{Button: tea.MouseLeft, X: bounds.x + 10, Y: bounds.y})
	if got := m.selectedEditorText(); got != "beta" {
		t.Fatalf("after mouse drag 6..10: selected = %q, want %q", got, "beta")
	}

	// 3. Middle-click pastes over active selection.
	_, _ = m.Update(tea.MouseClickMsg{Button: tea.MouseMiddle, X: bounds.x + 6, Y: bounds.y})
	if got := m.editor.Value(); got != "Alpha INSERTED  gamma" {
		t.Fatalf("after middle-click paste: value = %q, want %q", got, "Alpha INSERTED  gamma")
	}
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `go test -v -run TestEditorMouseClickDragAndMiddleClickPaste ./pkg/studio`
Expected: FAIL (`m.editorViewportBounds undefined`).

- [ ] **Step 3: Implement `editorViewportBounds` and `INSERT` mouse click/motion/release handlers**

Add to `pkg/studio/editor_selection.go`:

```go
const editorCardTextTopOffset = 4 // 1 top pad + title + hint + blank line in renderEditorCard

type screenRect struct {
	x int
	y int
	w int
	h int
}

func (r screenRect) contains(x, y int) bool {
	return x >= r.x && x < r.x+r.w && y >= r.y && y < r.y+r.h
}

func (m *Model) editorViewportBounds() (screenRect, bool) {
	if !isManuscriptEditMode(m.state.EditMode) || m.state.DraftPaused || m.snap == nil || len(m.snap.Scenes) == 0 {
		return screenRect{}, false
	}
	pal, width, colWidth, innerHeight := measureInnerHeight(m.snap, m.state)
	bodyY := 0
	if !m.state.ZenMode {
		bodyY = measureTopChromeLines(m.snap, width)
	}
	sIdx := clampIndex(m.state.SceneIdx, len(m.snap.Scenes))
	sv := m.snap.Scenes[sIdx]

	if isSplitLayoutActive(m.state, width) {
		return m.splitEditorViewportBounds(pal, sv, width, innerHeight, bodyY)
	}
	if m.state.ZenMode {
		cardX := centeredSpanLeftPad(width, colWidth)
		return screenRect{
			x: cardX + proseGutterWidth,
			y: bodyY + editorCardTextTopOffset,
			w: m.editor.Width(),
			h: m.editor.Height(),
		}, true
	}
	return m.contextualEditorViewportBounds(pal, sv, width, colWidth, innerHeight, bodyY), true
}

func (m *Model) contextualEditorViewportBounds(
	pal studioPalette,
	sv SceneViewData,
	width, colWidth, innerHeight, bodyY int,
) screenRect {
	_, headerLines := renderManuscriptHeader(pal, sv, m.state, colWidth)
	editorColW := colWidth
	blockW := colWidth
	if width >= wideEditorRefMinWidth {
		refW := resolveEditorRefWidth(width, colWidth)
		editorColW = clampRange(width-refW-colMarginPad, minProseWidth, colWidth)
		blockW = editorColW + proseGutterWidth + refW
	}
	cardX := centeredSpanLeftPad(width, blockW)
	prevLines := 0
	pIdx := clampIndex(m.state.ParaIdx, len(sv.Scene.Paragraphs))
	if m.state.EditMode == EditParagraph && innerHeight >= minEditorContextLines && len(sv.Scene.Paragraphs) > 0 && pIdx > 0 {
		prevTxt := truncateRunes(sv.Scene.Paragraphs[pIdx-1].PlainText, editorColW*bibleColSplitDivisor)
		prevLines = countLines(pal.muted.Width(editorColW).Render(fmt.Sprintf("  %d  %s", pIdx, prevTxt)))
	}
	return screenRect{
		x: cardX + proseGutterWidth,
		y: bodyY + headerLines + prevLines + editorCardTextTopOffset,
		w: m.editor.Width(),
		h: m.editor.Height(),
	}
}

func (m *Model) splitEditorViewportBounds(
	pal studioPalette,
	sv SceneViewData,
	width, innerHeight, bodyY int,
) (screenRect, bool) {
	leftW, rightW, ok := SplitRewriteWidths(width)
	if !ok {
		return screenRect{}, false
	}
	rightStart := leftW + splitGutterWidth
	rightColW := resolveColumnWidth(rightW, m.state.ColumnWidth)
	cardX := rightStart + centeredSpanLeftPad(rightW, rightColW)
	topRows := 1 // split right pane header row
	if !m.state.ZenMode {
		_, headerLines := renderManuscriptHeader(pal, sv, m.state, rightColW)
		topRows += headerLines
		rightBodyH := max(1, innerHeight-1)
		pIdx := clampIndex(m.state.ParaIdx, len(sv.Scene.Paragraphs))
		if m.state.EditMode == EditParagraph && rightBodyH >= minEditorContextLines && len(sv.Scene.Paragraphs) > 0 && pIdx > 0 {
			prevTxt := truncateRunes(sv.Scene.Paragraphs[pIdx-1].PlainText, rightColW*bibleColSplitDivisor)
			topRows += countLines(pal.muted.Width(rightColW).Render(fmt.Sprintf("  %d  %s", pIdx, prevTxt)))
		}
	}
	return screenRect{
		x: cardX + proseGutterWidth,
		y: bodyY + topRows + editorCardTextTopOffset,
		w: m.editor.Width(),
		h: m.editor.Height(),
	}, true
}
```

In `pkg/studio/mouse.go`, handle `INSERT` editor clicks, drags, and releases before `hasActiveModalInput()` returns early:

```go
func (m *Model) handleEditorMouseClick(msg tea.MouseClickMsg) (bool, tea.Cmd) {
	bounds, ok := m.editorViewportBounds()
	if !ok || !bounds.contains(msg.X, msg.Y) {
		return false, nil
	}
	vlines := buildEditorVisualLines(m.editor.Value(), m.editor.Width())
	off := visualPosToRuneOffset(vlines, m.editor.ScrollYOffset()+(msg.Y-bounds.y), msg.X-bounds.x)
	if msg.Button == tea.MouseMiddle {
		if !m.editorSel.hasRange() {
			row, col := runeOffsetToRowCol(m.editor.Value(), off)
			moveTextareaCursor(&m.editor, row, col)
		}
		text, err := m.activeClipboard().Read()
		if err != nil || text == "" {
			m.state.StatusBanner = "clipboard is empty"
			return true, nil
		}
		m.insertEditorPastedText(text)
		return true, nil
	}
	if msg.Button != tea.MouseLeft {
		return false, nil
	}
	row, col := runeOffsetToRowCol(m.editor.Value(), off)
	moveTextareaCursor(&m.editor, row, col)
	m.editorSel = editorSelection{active: false, anchor: off, head: off}
	m.editorMouseDragging = true
	m.updateEditorLivePreview()
	return true, nil
}

func (m *Model) handleEditorMouseMotion(msg tea.MouseMotionMsg) bool {
	if !m.editorMouseDragging {
		return false
	}
	bounds, ok := m.editorViewportBounds()
	if !ok {
		m.editorMouseDragging = false
		return false
	}
	clampedX := clampRange(msg.X, bounds.x, bounds.x+bounds.w)
	clampedY := clampRange(msg.Y, bounds.y, bounds.y+bounds.h-1)
	if msg.Y < bounds.y {
		m.editor.CursorUp()
	} else if msg.Y >= bounds.y+bounds.h {
		m.editor.CursorDown()
	}
	vlines := buildEditorVisualLines(m.editor.Value(), m.editor.Width())
	off := visualPosToRuneOffset(vlines, m.editor.ScrollYOffset()+(clampedY-bounds.y), clampedX-bounds.x)
	row, col := runeOffsetToRowCol(m.editor.Value(), off)
	moveTextareaCursor(&m.editor, row, col)
	m.editorSel.head = off
	m.editorSel.active = m.editorSel.anchor != off
	m.updateEditorLivePreview()
	return true
}
```

Wire into `pkg/studio/tui.go` `Model.Update`:

```go
	case tea.MouseMotionMsg:
		return m.handleMouseMotion(ev)
	case tea.MouseReleaseMsg:
		return m.handleMouseRelease(ev)
```

And in `pkg/studio/mouse.go`:
- At the top of `handleMouseClick`, if `isManuscriptEditMode(m.state.EditMode) && !m.state.DraftPaused`, check `handleEditorMouseClick(msg)` first.
- Implement `handleMouseMotion(msg tea.MouseMotionMsg)` calling `handleEditorMouseMotion(msg)` (and in Task 6 also read-only canvas drag).
- Implement `handleMouseRelease(msg tea.MouseReleaseMsg)` clearing `m.editorMouseDragging = false` (and in Task 6 completing read-only drag copy).

- [ ] **Step 4: Run tests and lint to verify Task 4 passes**

Run: `go test -v -run TestEditorMouseClickDragAndMiddleClickPaste ./pkg/studio && go test ./pkg/studio && golangci-lint run ./pkg/studio/...`
Expected: PASS, 0 lint issues.

- [ ] **Step 5: Commit Task 4**

```bash
git add pkg/studio/editor_selection.go pkg/studio/editor_selection_test.go pkg/studio/mouse.go pkg/studio/tui.go
git commit -m "feat(studio): add INSERT editor mouse click-to-cursor, drag selection, and middle-click paste"
```

---

### Task 5: `VISUAL` (`V`) Paragraph Mode, `NORMAL` Copy/Cut/Paste & Manuscript Undo/Redo (`u`/`Ctrl+R`)

**Files:**
- Create: `pkg/studio/selection.go`
- Create: `pkg/studio/selection_test.go`
- Modify: `pkg/studio/prose.go` (`SelectedRange` highlight in `proseBuildOpts` / `renderProseParagraphBlock`)
- Modify: `pkg/studio/render.go` (pass `SelectedRange` for Manuscript when `st.VisualActive`)
- Modify: `pkg/studio/rewrite.go` (pass `SelectedRange` for Reference `1·Prose` when `st.VisualActive` & left focused)
- Modify: `pkg/studio/editor.go` (record `manuscriptUndoEntry` in `saveManuscriptEdit` and `commitSceneRewrite`)
- Modify: `pkg/studio/tui.go` (dispatch `VISUAL` mode, `y`/`Y`/`d`/`x`/`p`/`P`/`u`/`Ctrl+R`, `NORMAL` `tea.PasteMsg`, and external-reload undo pruning in `syncExternal()`)

- [ ] **Step 1: Write failing tests for `VISUAL` range copy/cut/paste, `NORMAL` Markdown round-trip, 0-paragraph cut/paste safety, Reference `1·Prose` read-only guard, and disk undo/redo + external edit pruning**

Create `pkg/studio/selection_test.go`:

```go
package studio

import (
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/darkliquid/novel/pkg/core"
	"github.com/darkliquid/novel/pkg/storage"
)

func setupStudioSelectionProject(t *testing.T) (*storage.Project, *Model, *memoryClipboard) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "book")
	proj, err := storage.InitProject(dir, "Selection Book", "Author", core.ProseFormatNEOHTML)
	if err != nil {
		t.Fatalf("InitProject: %v", err)
	}
	chID := proj.Manifest.ChapterOrder[0]
	html, err := storage.MarkdownToNEOHTML("First *italic* para.\n\nSecond **bold** para.\n\nThird para.")
	if err != nil {
		t.Fatalf("MarkdownToNEOHTML: %v", err)
	}
	scenes, err := storage.ParseNEOHTML(chID, 1, html)
	if err != nil {
		t.Fatalf("ParseNEOHTML: %v", err)
	}
	if _, err := proj.SaveChapter(chID, scenes); err != nil {
		t.Fatalf("SaveChapter: %v", err)
	}
	_, _ = proj.RecalcWordCount()

	snap, err := BuildDataSnapshot(proj, false)
	if err != nil {
		t.Fatalf("BuildDataSnapshot: %v", err)
	}
	m := NewModel(snap, Options{View: ViewManuscript, Width: 120, Height: 30})
	cb := newMemoryClipboard()
	m.SetClipboard(cb)
	return proj, m, cb
}

func TestNormalAndVisualCopyCutPasteAndDiskUndoRedo(t *testing.T) {
	t.Parallel()

	proj, m, cb := setupStudioSelectionProject(t)

	// 1. 'y' copies active paragraph as clean Markdown (*italic*, zero HTML).
	_, _ = m.Update(tea.KeyPressMsg{Code: 'y', Text: "y"})
	if cb.lastCopied != "First *italic* para." {
		t.Fatalf("yank para = %q, want %q", cb.lastCopied, "First *italic* para.")
	}

	// 2. 'V' + 'j' selects paragraphs 0..1, 'd' cuts both to clipboard and updates disk.
	_, _ = m.Update(tea.KeyPressMsg{Code: 'V', Text: "V"})
	if m.State().Mode != ModeVisual || !m.State().VisualActive {
		t.Fatalf("expected ModeVisual after V, got mode=%v active=%v", m.State().Mode, m.State().VisualActive)
	}
	_, _ = m.Update(tea.KeyPressMsg{Code: 'j', Text: "j"})
	_, _ = m.Update(tea.KeyPressMsg{Code: 'd', Text: "d"})
	if m.State().VisualActive || m.State().Mode != ModeNormal {
		t.Fatalf("expected ModeNormal after visual cut, got mode=%v", m.State().Mode)
	}
	if cb.lastCopied != "First *italic* para.\n\nSecond **bold** para." {
		t.Fatalf("visual cut clipboard = %q", cb.lastCopied)
	}
	if got := len(m.snap.Scenes[0].Scene.Paragraphs); got != 1 {
		t.Fatalf("after visual cut: paragraph count = %d, want 1", got)
	}

	// 3. 'p' pastes both cut paragraphs below the remaining paragraph preserving formatting.
	_, _ = m.Update(tea.KeyPressMsg{Code: 'p', Text: "p"})
	paras := m.snap.Scenes[0].Scene.Paragraphs
	if len(paras) != 3 {
		t.Fatalf("after paste below: paragraph count = %d, want 3", len(paras))
	}
	if !strings.Contains(paras[1].HTML, "<em>italic</em>") || !strings.Contains(paras[2].HTML, "<strong>bold</strong>") {
		t.Fatalf("pasted paragraphs lost formatting: %+v", paras)
	}

	// 4. 'u' undoes paste, second 'u' undoes cut (restoring original order), Ctrl+R redoes cut.
	_, _ = m.Update(tea.KeyPressMsg{Code: 'u', Text: "u"})
	if got := len(m.snap.Scenes[0].Scene.Paragraphs); got != 1 {
		t.Fatalf("after 1st undo: paragraph count = %d, want 1", got)
	}
	_, _ = m.Update(tea.KeyPressMsg{Code: 'u', Text: "u"})
	if got := len(m.snap.Scenes[0].Scene.Paragraphs); got != 3 || m.snap.Scenes[0].Scene.Paragraphs[0].PlainText != "First italic para." {
		t.Fatalf("after 2nd undo: paras = %+v", m.snap.Scenes[0].Scene.Paragraphs)
	}
	_, _ = m.Update(tea.KeyPressMsg{Code: 'r', Mod: tea.ModCtrl})
	if got := len(m.snap.Scenes[0].Scene.Paragraphs); got != 1 {
		t.Fatalf("after Ctrl+R redo: paragraph count = %d, want 1", got)
	}

	// 5. Cut the last remaining paragraph -> valid 0-paragraph scene; 'u' restores it.
	_, _ = m.Update(tea.KeyPressMsg{Code: 'd', Text: "d"})
	if got := len(m.snap.Scenes[0].Scene.Paragraphs); got != 0 {
		t.Fatalf("after cutting final para: count = %d, want 0", got)
	}
	_, _ = m.Update(tea.KeyPressMsg{Code: 'u', Text: "u"})
	if got := len(m.snap.Scenes[0].Scene.Paragraphs); got != 1 {
		t.Fatalf("after undoing final para cut: count = %d, want 1", got)
	}

	// 6. External disk edit prunes stale undo entries so 'u' cannot clobber external writes.
	chID := proj.Manifest.ChapterOrder[0]
	extScenes, _ := storage.ParseNEOHTML(chID, 1, "<p>External agent prose.</p>")
	_, _ = proj.SaveChapter(chID, extScenes)
	m.pruneStaleManuscriptUndo(chID)
	_, _ = m.Update(tea.KeyPressMsg{Code: 'u', Text: "u"})
	if !strings.Contains(m.State().StatusBanner, "nothing to undo") {
		t.Fatalf("expected pruned undo after external edit, banner=%q", m.State().StatusBanner)
	}
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `go test -v -run TestNormalAndVisualCopyCutPasteAndDiskUndoRedo ./pkg/studio`
Expected: FAIL (`m.pruneStaleManuscriptUndo undefined`).

- [ ] **Step 3: Implement `pkg/studio/selection.go`, update `prose.go` / `render.go` / `rewrite.go` / `editor.go` / `tui.go`**

Create `pkg/studio/selection.go`:

```go
package studio

import (
	"fmt"
	"slices"
	"strings"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"

	"github.com/darkliquid/novel/pkg/attribution"
	"github.com/darkliquid/novel/pkg/core"
	"github.com/darkliquid/novel/pkg/snapshot"
	"github.com/darkliquid/novel/pkg/storage"
)

const (
	manuscriptUndoCap       = 32
	refReadOnlyCutBanner    = "Reference baseline is read-only — press y to copy"
	clipboardEmptyBanner    = "clipboard is empty"
	nothingToUndoBanner     = "nothing to undo"
	nothingToRedoBanner     = "nothing to redo"
)

type manuscriptUndoEntry struct {
	chapterID     string
	sceneID       string
	sceneInChap   int
	beforeScenes  []core.Scene
	afterScenes   []core.Scene
	afterHash     string
	beforeParaIdx int
	afterParaIdx  int
	label         string
}

type manuscriptUndoStack struct {
	undo []manuscriptUndoEntry
	redo []manuscriptUndoEntry
}

func (s *manuscriptUndoStack) push(e manuscriptUndoEntry) {
	s.redo = s.redo[:0]
	s.undo = append(s.undo, e)
	if len(s.undo) > manuscriptUndoCap {
		s.undo = s.undo[len(s.undo)-manuscriptUndoCap:]
	}
}

func (s *manuscriptUndoStack) pruneChapter(chapterID, currentHash string) {
	keep := func(list []manuscriptUndoEntry) []manuscriptUndoEntry {
		out := list[:0]
		for _, e := range list {
			if e.chapterID == chapterID && (currentHash == "" || e.afterHash != currentHash) {
				continue
			}
			out = append(out, e)
		}
		return out
	}
	s.undo = keep(s.undo)
	s.redo = keep(s.redo)
}

func cloneScenesDeep(in []core.Scene) []core.Scene {
	out := slices.Clone(in)
	for i := range out {
		out[i].Paragraphs = slices.Clone(in[i].Paragraphs)
		for j := range out[i].Paragraphs {
			out[i].Paragraphs[j].EntityRefs = slices.Clone(in[i].Paragraphs[j].EntityRefs)
		}
	}
	return out
}

func serializeParagraphsMarkdown(paras []core.Paragraph) string {
	parts := make([]string, 0, len(paras))
	for _, p := range paras {
		md := storage.HTMLParaToMarkdown(p.HTML)
		if strings.TrimSpace(md) == "" {
			md = p.PlainText
		}
		if strings.TrimSpace(md) != "" {
			parts = append(parts, md)
		}
	}
	return strings.Join(parts, "\n\n")
}

func visualSelectionRange(st ViewState, isRef bool, totalParas int) (int, int, bool) {
	if !st.VisualActive || totalParas == 0 {
		return 0, 0, false
	}
	cur := clampIndex(st.ParaIdx, totalParas)
	if isRef {
		cur = clampIndex(st.RefParaIdx, totalParas)
	}
	anchor := clampIndex(st.VisualAnchorPara, totalParas)
	if anchor > cur {
		anchor, cur = cur, anchor
	}
	return anchor, cur, true
}

func (m *Model) exitVisualMode() {
	m.state.VisualActive = false
	m.state.VisualAnchorPara = 0
	m.syncMode()
}

func (m *Model) enterOrToggleVisualMode() {
	if m.state.VisualActive {
		m.exitVisualMode()
		return
	}
	if m.isRefPaneFocused() {
		if m.state.RefTab != RefTabProse || !m.state.RefResolved.HasScene || len(m.state.RefResolved.Scene.Paragraphs) == 0 {
			return
		}
		m.state.VisualActive = true
		m.state.VisualAnchorPara = clampIndex(m.state.RefParaIdx, len(m.state.RefResolved.Scene.Paragraphs))
		m.syncMode()
		return
	}
	if m.state.View != ViewManuscript || m.snap == nil || len(m.snap.Scenes) == 0 {
		return
	}
	sv := m.snap.Scenes[clampIndex(m.state.SceneIdx, len(m.snap.Scenes))]
	if len(sv.Scene.Paragraphs) == 0 {
		return
	}
	m.state.VisualActive = true
	m.state.VisualAnchorPara = clampIndex(m.state.ParaIdx, len(sv.Scene.Paragraphs))
	m.syncMode()
}

func (m *Model) handleVisualModeKey(msg tea.KeyPressMsg) tea.Cmd {
	tok := normalizeKeyToken(msg.String())
	switch {
	case tok == keyNameEsc || key.Matches(msg, m.keys.EnterVisual):
		m.exitVisualMode()
		return nil
	case key.Matches(msg, m.keys.YankPara) || tok == "y":
		return m.yankActiveSelection()
	case key.Matches(msg, m.keys.CutPara) || tok == "d" || tok == "x":
		return m.cutActiveSelection()
	case key.Matches(msg, m.keys.PasteBelow) || tok == "p":
		return m.pasteIntoManuscript(false)
	case key.Matches(msg, m.keys.PasteAbove) || tok == "P":
		return m.pasteIntoManuscript(true)
	case m.isRefPaneFocused() && m.handleRefPaneLocalKey(msg):
		return nil
	case m.isMovementKey(msg):
		m.moveCursorKey(msg)
		m.keepManuscriptCursorVisible()
		m.broadcastFocus()
		return nil
	default:
		return nil
	}
}

func (m *Model) yankActiveSelection() tea.Cmd {
	if m.state.View == ViewBible {
		return m.yankActiveBibleNote(false)
	}
	if m.isRefPaneFocused() {
		if !m.state.RefResolved.HasScene || len(m.state.RefResolved.Scene.Paragraphs) == 0 {
			return nil
		}
		paras := m.state.RefResolved.Scene.Paragraphs
		start, end, ok := visualSelectionRange(m.state, true, len(paras))
		if !ok {
			idx := clampIndex(m.state.RefParaIdx, len(paras))
			start, end = idx, idx
		}
		text := serializeParagraphsMarkdown(paras[start : end+1])
		m.exitVisualMode()
		cmd := m.activeClipboard().Copy(text)
		m.state.StatusBanner = fmt.Sprintf("Copied %d paragraph(s) (%s)", end-start+1, formatTextMeasure(text))
		return cmd
	}
	if m.state.View != ViewManuscript || m.snap == nil || len(m.snap.Scenes) == 0 {
		return nil
	}
	sv := m.snap.Scenes[clampIndex(m.state.SceneIdx, len(m.snap.Scenes))]
	paras := sv.Scene.Paragraphs
	if len(paras) == 0 {
		return nil
	}
	start, end, ok := visualSelectionRange(m.state, false, len(paras))
	if !ok {
		idx := clampIndex(m.state.ParaIdx, len(paras))
		start, end = idx, idx
	}
	text := serializeParagraphsMarkdown(paras[start : end+1])
	m.exitVisualMode()
	cmd := m.activeClipboard().Copy(text)
	m.state.StatusBanner = fmt.Sprintf("Copied %d paragraph(s) (%s)", end-start+1, formatTextMeasure(text))
	return cmd
}

func (m *Model) yankActiveSceneOrNote() tea.Cmd {
	if m.state.View == ViewBible {
		return m.yankActiveBibleNote(true)
	}
	if m.snap == nil || len(m.snap.Scenes) == 0 {
		return nil
	}
	var paras []core.Paragraph
	if m.isRefPaneFocused() && m.state.RefResolved.HasScene {
		paras = m.state.RefResolved.Scene.Paragraphs
	} else {
		paras = m.snap.Scenes[clampIndex(m.state.SceneIdx, len(m.snap.Scenes))].Scene.Paragraphs
	}
	if len(paras) == 0 {
		return nil
	}
	text := serializeParagraphsMarkdown(paras)
	m.exitVisualMode()
	cmd := m.activeClipboard().Copy(text)
	m.state.StatusBanner = fmt.Sprintf("Copied scene (%s)", formatTextMeasure(text))
	return cmd
}

func (m *Model) yankActiveBibleNote(includeHeader bool) tea.Cmd {
	if m.snap == nil || len(m.snap.Notes) == 0 {
		return nil
	}
	note := m.snap.Notes[clampIndex(m.state.NoteIdx, len(m.snap.Notes))]
	text := strings.TrimSpace(note.Body)
	if includeHeader {
		var sb strings.Builder
		fmt.Fprintf(&sb, "# %s (%s)\n\n", note.Title, note.Type)
		if text != "" {
			sb.WriteString(text)
		}
		text = strings.TrimSpace(sb.String())
	}
	if text == "" {
		return nil
	}
	cmd := m.activeClipboard().Copy(text)
	m.state.StatusBanner = "Copied note: " + note.Title
	return cmd
}

func (m *Model) cutActiveSelection() tea.Cmd {
	if m.isRefPaneFocused() {
		m.state.StatusBanner = refReadOnlyCutBanner
		return nil
	}
	if m.state.View != ViewManuscript || m.snap == nil || len(m.snap.Scenes) == 0 || m.projectRoot == "" {
		return nil
	}
	if m.hasDirtySceneRewrite() {
		m.state.StatusBanner = dirtyRewriteGuardBanner
		return nil
	}
	sIdx := clampIndex(m.state.SceneIdx, len(m.snap.Scenes))
	sv := m.snap.Scenes[sIdx]
	if len(sv.Scene.Paragraphs) == 0 {
		return nil
	}
	start, end, ok := visualSelectionRange(m.state, false, len(sv.Scene.Paragraphs))
	if !ok {
		idx := clampIndex(m.state.ParaIdx, len(sv.Scene.Paragraphs))
		start, end = idx, idx
	}
	cutText := serializeParagraphsMarkdown(sv.Scene.Paragraphs[start : end+1])
	cmd := m.activeClipboard().Copy(cutText)

	nextParas := make([]core.Paragraph, 0, len(sv.Scene.Paragraphs)-(end-start+1))
	nextParas = append(nextParas, sv.Scene.Paragraphs[:start]...)
	nextParas = append(nextParas, sv.Scene.Paragraphs[end+1:]...)
	nextFocus := 0
	if len(nextParas) > 0 {
		nextFocus = clampIndex(start, len(nextParas))
	}
	m.exitVisualMode()
	if m.applySceneParagraphMutation(sIdx, nextParas, nextFocus, "cut") {
		m.state.StatusBanner = fmt.Sprintf("Cut %d paragraph(s) (u to undo)", end-start+1)
	}
	return cmd
}

func (m *Model) pasteIntoManuscript(above bool) tea.Cmd {
	text, err := m.activeClipboard().Read()
	if err != nil || strings.TrimSpace(text) == "" {
		m.state.StatusBanner = clipboardEmptyBanner
		return nil
	}
	return m.pasteTextIntoManuscript(text, above)
}

func (m *Model) pasteTextIntoManuscript(text string, above bool) tea.Cmd {
	if m.isRefPaneFocused() || m.state.View != ViewManuscript || m.snap == nil || len(m.snap.Scenes) == 0 || m.projectRoot == "" {
		return nil
	}
	if m.hasDirtySceneRewrite() {
		m.state.StatusBanner = dirtyRewriteGuardBanner
		return nil
	}
	parsed, err := storage.ParseMarkdownParagraphs(sanitizeClipboardText(text))
	if err != nil || len(parsed) == 0 {
		m.state.StatusBanner = clipboardEmptyBanner
		return nil
	}
	sIdx := clampIndex(m.state.SceneIdx, len(m.snap.Scenes))
	sv := m.snap.Scenes[sIdx]
	existing := sv.Scene.Paragraphs

	var updated []core.Paragraph
	var nextFocus int
	if start, end, ok := visualSelectionRange(m.state, false, len(existing)); ok {
		updated = append(updated, existing[:start]...)
		updated = append(updated, parsed...)
		updated = append(updated, existing[end+1:]...)
		nextFocus = start
		m.exitVisualMode()
	} else if len(existing) == 0 {
		updated = slices.Clone(parsed)
		nextFocus = 0
	} else {
		cur := clampIndex(m.state.ParaIdx, len(existing))
		insertAt := cur + 1
		if above {
			insertAt = cur
		}
		updated = append(updated, existing[:insertAt]...)
		updated = append(updated, parsed...)
		updated = append(updated, existing[insertAt:]...)
		nextFocus = insertAt
	}
	if m.applySceneParagraphMutation(sIdx, updated, nextFocus, "paste") {
		m.state.StatusBanner = fmt.Sprintf("Pasted %d paragraph(s) (u to undo)", len(parsed))
	}
	return nil
}

func (m *Model) applySceneParagraphMutation(
	sIdx int,
	updatedParas []core.Paragraph,
	nextParaIdx int,
	label string,
) bool {
	sv := m.snap.Scenes[sIdx]
	if !m.acquireEditLease(sv.ChapterID) {
		return false
	}
	defer m.releaseEditLease()

	proj, err := storage.OpenProject(m.projectRoot)
	if err != nil {
		m.state.StatusBanner = "open failed: " + err.Error()
		return false
	}
	ch, scenes, scenePos, ok := loadChapterAndScenePos(proj, sv.ChapterID, sv.Scene.SceneInChap)
	if !ok {
		m.state.StatusBanner = "scene not found on disk"
		return false
	}
	beforeScenes := cloneScenesDeep(scenes)
	beforeParaIdx := m.state.ParaIdx
	beforePlain := ch.Scenes[scenePos].PlainText

	m.ensureSessionSnapshot(proj)
	_, _ = snapshot.SaveChapterVersion(proj, sv.ChapterID, "studio-"+label)

	for i := range updatedParas {
		updatedParas[i].Index = i
	}
	scenes[scenePos].Paragraphs = updatedParas
	scenes[scenePos].PlainText = joinParagraphsPlain(updatedParas)
	scenes[scenePos].HTML = joinParagraphsHTML(updatedParas)
	scenes[scenePos].WordCount = storage.CountWords(scenes[scenePos].PlainText)

	afterHash, err := proj.SaveChapter(ch.ID, scenes)
	if err != nil {
		m.state.StatusBanner = "save failed: " + err.Error()
		return false
	}
	_, _ = proj.RecalcWordCount()

	author := attribution.ResolveAuthor(proj, "")
	_, _ = attribution.RecordDiff(
		proj, sv.Scene.ID, beforePlain, scenes[scenePos].PlainText, author, "studio", attribution.ModeHuman,
	)

	m.manuscriptUndo.push(manuscriptUndoEntry{
		chapterID:     ch.ID,
		sceneID:       sv.Scene.ID,
		sceneInChap:   sv.Scene.SceneInChap,
		beforeScenes:  beforeScenes,
		afterScenes:   cloneScenesDeep(scenes),
		afterHash:     afterHash,
		beforeParaIdx: beforeParaIdx,
		afterParaIdx:  nextParaIdx,
		label:         label,
	})
	m.clearSnapCacheForChapter(ch.ID)
	m.forceReloadSnapshot()
	m.state.SceneIdx = clampIndex(sIdx, len(m.snap.Scenes))
	m.state.OutlineIdx = m.state.SceneIdx
	m.state.ParaIdx = nextParaIdx
	m.clampActiveParaIdx()
	m.refreshRefBaseline()
	m.keepManuscriptCursorVisible()
	m.broadcastFocus()
	return true
}

func (m *Model) undoManuscriptEdit() {
	m.applyManuscriptUndoRedo(true)
}

func (m *Model) redoManuscriptEdit() {
	m.applyManuscriptUndoRedo(false)
}

func (m *Model) applyManuscriptUndoRedo(isUndo bool) {
	if m.projectRoot == "" || m.snap == nil {
		return
	}
	if m.hasDirtySceneRewrite() {
		m.state.StatusBanner = dirtyRewriteGuardBanner
		return
	}
	var entry manuscriptUndoEntry
	if isUndo {
		if len(m.manuscriptUndo.undo) == 0 {
			m.state.StatusBanner = nothingToUndoBanner
			return
		}
		entry = m.manuscriptUndo.undo[len(m.manuscriptUndo.undo)-1]
	} else {
		if len(m.manuscriptUndo.redo) == 0 {
			m.state.StatusBanner = nothingToRedoBanner
			return
		}
		entry = m.manuscriptUndo.redo[len(m.manuscriptUndo.redo)-1]
	}
	if !m.acquireEditLease(entry.chapterID) {
		return
	}
	defer m.releaseEditLease()

	proj, err := storage.OpenProject(m.projectRoot)
	if err != nil {
		m.state.StatusBanner = "open failed: " + err.Error()
		return
	}
	targetScenes := entry.afterScenes
	targetPara := entry.afterParaIdx
	if isUndo {
		targetScenes = entry.beforeScenes
		targetPara = entry.beforeParaIdx
	}
	_, curScenes, scenePos, ok := loadChapterAndScenePos(proj, entry.chapterID, entry.sceneInChap)
	beforePlain := ""
	if ok && scenePos < len(curScenes) {
		beforePlain = curScenes[scenePos].PlainText
	}
	newHash, err := proj.SaveChapter(entry.chapterID, targetScenes)
	if err != nil {
		m.state.StatusBanner = "restore failed: " + err.Error()
		return
	}
	_, _ = proj.RecalcWordCount()

	afterPlain := ""
	if scenePos >= 0 && scenePos < len(targetScenes) {
		afterPlain = targetScenes[scenePos].PlainText
	}
	author := attribution.ResolveAuthor(proj, "")
	_, _ = attribution.RecordDiff(proj, entry.sceneID, beforePlain, afterPlain, author, "studio", attribution.ModeHuman)

	entry.afterHash = newHash
	if isUndo {
		m.manuscriptUndo.undo = m.manuscriptUndo.undo[:len(m.manuscriptUndo.undo)-1]
		m.manuscriptUndo.redo = append(m.manuscriptUndo.redo, entry)
		m.state.StatusBanner = "Undid " + entry.label
	} else {
		m.manuscriptUndo.redo = m.manuscriptUndo.redo[:len(m.manuscriptUndo.redo)-1]
		m.manuscriptUndo.undo = append(m.manuscriptUndo.undo, entry)
		m.state.StatusBanner = "Redid " + entry.label
	}
	m.clearSnapCacheForChapter(entry.chapterID)
	m.forceReloadSnapshot()
	if idx := m.snap.FindSceneIndex(entry.sceneID); idx >= 0 {
		m.state.SceneIdx = idx
		m.state.OutlineIdx = idx
	}
	m.state.ParaIdx = targetPara
	m.clampActiveParaIdx()
	m.refreshRefBaseline()
	m.keepManuscriptCursorVisible()
	m.broadcastFocus()
}

func (m *Model) pruneStaleManuscriptUndo(chapterID string) {
	if m.projectRoot == "" {
		return
	}
	proj, err := storage.OpenProject(m.projectRoot)
	if err != nil {
		return
	}
	chapters, err := proj.LoadAllChapters()
	if err != nil {
		return
	}
	for _, ch := range chapters {
		if chapterID == "" || ch.ID == chapterID {
			m.manuscriptUndo.pruneChapter(ch.ID, ch.ContentHash)
		}
	}
}
```

Wire the remaining hooks:
1. **`pkg/studio/prose.go`:** Add `Selected bool` to `proseBlockOpts` and `SelectedRange [2]int` + `HasSelectedRange bool` to `proseBuildOpts`; when `opts.Selected` is true in `renderProseParagraphBlock`, paint each rendered paragraph line with `paintSurfaceRow(line, pal.colors.BgSelected, opts.ProseWidth+proseGutterWidth)` and show `"▌ "` gutter.
2. **`pkg/studio/render.go` & `pkg/studio/rewrite.go`:** Pass `Selected: inRange` in `renderManuscriptPara` when `visualSelectionRange(st, false, len(sv.Scene.Paragraphs))` is active, and pass `HasSelectedRange` + `SelectedRange` into `buildProseParagraphLines` for Reference `1·Prose` when `st.VisualActive && opts.Focused`.
3. **`pkg/studio/editor.go`:** In `saveManuscriptEdit` and `commitSceneRewrite`, capture `beforeScenes := cloneScenesDeep(scenes)` before mutating and push a `manuscriptUndoEntry` with the returned `afterHash` from `proj.SaveChapter`.
4. **`pkg/studio/tui.go`:**
   - Add `manuscriptUndo manuscriptUndoStack` field to `Model`.
   - In `handleKey`: check `if m.isVisualMode() { cmd := m.handleVisualModeKey(msg); m.syncMode(); return m, cmd }` right next to `m.isReviewMode()`.
   - In `handleOverlayOrActionKey`: route `EnterVisual`, `YankPara`, `YankScene`, `CutPara` (when `m.state.View == ViewManuscript`), `PasteBelow`/`PasteAbove` (when `m.state.View == ViewManuscript`), `UndoEdit`, and `RedoEdit`.
   - In `executePromptOrEditAction`: add cases for `actionEnterVisual`, `actionYankPara`, `actionYankScene`, `actionCutPara`, `actionPasteBelow`, `actionPasteAbove`, `actionUndoEdit`, `actionRedoEdit`.
   - In `handlePasteMsg` `default:`: if `m.state.View == ViewManuscript && !m.isRefPaneFocused() && !m.state.AssetPreviewOpen`, call `m.pasteTextIntoManuscript(clean, false)`.
   - In `syncExternal()` when `diskStamp != m.snap.DiskStamp`: call `m.pruneStaleManuscriptUndo("")`.
   - In `setView`, `jumpToSceneIndex`, `stepScene`, `stepChapter`, `stepAct`: call `m.exitVisualMode()` so changing scenes/views cleanly clears `VISUAL` mode.

- [ ] **Step 4: Run tests and lint to verify Task 5 passes**

Run: `go test -v -run TestNormalAndVisualCopyCutPasteAndDiskUndoRedo ./pkg/studio && go test ./pkg/studio && golangci-lint run ./pkg/studio/...`
Expected: PASS, 0 lint issues.

- [ ] **Step 5: Commit Task 5**

```bash
git add pkg/studio/selection.go pkg/studio/selection_test.go pkg/studio/prose.go pkg/studio/render.go pkg/studio/rewrite.go pkg/studio/editor.go pkg/studio/tui.go
git commit -m "feat(studio): add VISUAL paragraph mode, NORMAL copy/cut/paste, and disk undo/redo"
```

---

### Task 6: Column-Aware Read-Only Mouse Drag Selection & Auto-Copy

**Files:**
- Modify: `pkg/studio/selection.go` (add `canvasSurface`, `canvasDragState`, `extractCanvasSelection`, `highlightCanvasSelectionLines`)
- Modify: `pkg/studio/mouse.go` (arm pending drag on `MouseLeft`, update live drag on `MouseMotionMsg`, auto-copy on `MouseReleaseMsg` or fall through to existing single-click when no drag occurred)
- Modify: `pkg/studio/render.go` (add `CanvasSel canvasDragState` on `ViewState`, apply drag highlight inside Manuscript prose viewport, expose `manuscriptProseColumnRect`)
- Modify: `pkg/studio/rewrite.go` (apply drag highlight inside Reference `1·Prose` viewport, expose `referenceProseColumnRect`)
- Modify: `pkg/studio/surfaces.go` (apply drag highlight inside Story Bible dossier viewport, expose `bibleDossierColumnRect`)
- Test: `pkg/studio/selection_test.go`

- [ ] **Step 1: Write failing tests for column-aware mouse drag excluding gutters, right margins, scrollbars, and neighbor split panes, plus single-click preservation**

Append to `pkg/studio/selection_test.go`:

```go
func TestReadOnlyCanvasMouseDragAutoCopiesCleanProseAndPreservesClick(t *testing.T) {
	t.Parallel()

	_, m, cb := setupStudioSelectionProject(t)
	m.state.Layers = []DisplayLayer{LayerEntities, LayerComments, LayerTags}

	rect, ok := m.resolveReadOnlyDragSurface(50, 6)
	if !ok || rect.surface != canvasSurfaceManuscript {
		t.Fatalf("expected manuscript drag surface, got (%+v, %v)", rect, ok)
	}

	// 1. Single click without drag selects paragraph without copying to clipboard.
	_, _ = m.Update(tea.MouseClickMsg{Button: tea.MouseLeft, X: rect.x, Y: rect.y})
	_, _ = m.Update(tea.MouseReleaseMsg{Button: tea.MouseLeft, X: rect.x, Y: rect.y})
	if cb.copyCalls != 0 {
		t.Fatalf("non-drag single click must not copy, copyCalls=%d", cb.copyCalls)
	}

	// 2. Dragging across "First italic" inside prose column auto-copies clean text (no "▌ " gutter or scrollbar).
	_, _ = m.Update(tea.MouseClickMsg{Button: tea.MouseLeft, X: rect.x, Y: rect.y})
	_, _ = m.Update(tea.MouseMotionMsg{Button: tea.MouseLeft, X: rect.x + 12, Y: rect.y})
	_, cmd := m.Update(tea.MouseReleaseMsg{Button: tea.MouseLeft, X: rect.x + 12, Y: rect.y})
	if cmd == nil || cb.copyCalls != 1 {
		t.Fatalf("expected drag release to auto-copy once, copyCalls=%d", cb.copyCalls)
	}
	if strings.Contains(cb.lastCopied, "▌") || strings.Contains(cb.lastCopied, "┃") || strings.Contains(cb.lastCopied, "│") {
		t.Fatalf("copied prose leaked TUI chrome: %q", cb.lastCopied)
	}
	if !strings.HasPrefix(cb.lastCopied, "First italic") {
		t.Fatalf("copied selection = %q, want prefix %q", cb.lastCopied, "First italic")
	}

	// 3. Pressing Esc clears the canvas selection highlight cleanly.
	_, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	if m.State().CanvasSel.active {
		t.Fatal("expected Esc to clear active canvas selection highlight")
	}
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `go test -v -run TestReadOnlyCanvasMouseDragAutoCopiesCleanProseAndPreservesClick ./pkg/studio`
Expected: FAIL (`m.resolveReadOnlyDragSurface undefined`, `CanvasSel unknown field`).

- [ ] **Step 3: Implement `canvasDragState`, column bounding-box resolvers, live cell highlighter, and drag-vs-click mouse state machine**

Add to `pkg/studio/selection.go`:

```go
type canvasSurface int

const (
	canvasSurfaceNone canvasSurface = iota
	canvasSurfaceManuscript
	canvasSurfaceReference
	canvasSurfaceBible
)

type canvasDragState struct {
	surface   canvasSurface
	active    bool
	dragging  bool
	startLine int
	startCol  int
	endLine   int
	endCol    int
}

func (c canvasDragState) normalized() (int, int, int, int) {
	sl, sc, el, ec := c.startLine, c.startCol, c.endLine, c.endCol
	if sl > el || (sl == el && sc > ec) {
		sl, sc, el, ec = el, ec, sl, sc
	}
	return sl, sc, el, ec
}

type canvasSurfaceRect struct {
	surface    canvasSurface
	x          int
	y          int
	w          int
	h          int
	scrollOff  int
	plainLines []string
	paraBreaks map[int]bool
}

func extractCanvasSelectionText(plainLines []string, paraBreaks map[int]bool, sel canvasDragState) string {
	if !sel.active || len(plainLines) == 0 {
		return ""
	}
	sl, sc, el, ec := sel.normalized()
	sl = clampRange(sl, 0, len(plainLines)-1)
	el = clampRange(el, sl, len(plainLines)-1)

	var paragraphs []string
	var curLineParts []string
	flushPara := func() {
		if len(curLineParts) > 0 {
			paragraphs = append(paragraphs, strings.Join(curLineParts, " "))
			curLineParts = curLineParts[:0]
		}
	}
	for l := sl; l <= el; l++ {
		if paraBreaks[l] && strings.TrimSpace(plainLines[l]) == "" {
			flushPara()
			continue
		}
		runes := []rune(plainLines[l])
		from := 0
		to := len(runes)
		if l == sl {
			from = clampRange(sc, 0, len(runes))
		}
		if l == el {
			to = clampRange(ec, from, len(runes))
		}
		seg := strings.TrimSpace(string(runes[from:to]))
		if seg != "" {
			curLineParts = append(curLineParts, seg)
		}
	}
	flushPara()
	return strings.Join(paragraphs, "\n\n")
}

func highlightCanvasSelectionLines(
	pal studioPalette,
	lines []string,
	scrollY int,
	gutterCols int,
	proseW int,
	sel canvasDragState,
	target canvasSurface,
) []string {
	if !sel.active || sel.surface != target || len(lines) == 0 {
		return lines
	}
	sl, sc, el, ec := sel.normalized()
	selStyle := lipgloss.NewStyle().
		Background(lipgloss.Color(pal.colors.BgSelected)).
		Foreground(lipgloss.Color(pal.colors.FgBright))

	out := slices.Clone(lines)
	for i := range out {
		docLine := scrollY + i
		if docLine < sl || docLine > el {
			continue
		}
		clean := []rune(ansi.Strip(out[i]))
		if len(clean) <= gutterCols {
			continue
		}
		bodyEnd := min(len(clean), gutterCols+proseW)
		body := clean[gutterCols:bodyEnd]
		from := 0
		to := len(body)
		if docLine == sl {
			from = clampRange(sc, 0, len(body))
		}
		if docLine == el {
			to = clampRange(ec, from, len(body))
		}
		if from >= to {
			continue
		}
		prefix := string(clean[:gutterCols])
		before := string(body[:from])
		mid := selStyle.Render(string(body[from:to]))
		after := string(body[to:])
		tail := ""
		if bodyEnd < len(clean) {
			tail = string(clean[bodyEnd:])
		}
		out[i] = prefix + before + mid + after + tail
	}
	return out
}
```

Add `resolveReadOnlyDragSurface(x, y int) (canvasSurfaceRect, bool)` in `pkg/studio/mouse.go` computing the exact prose-column rect (`x` after leftPad + `proseGutterWidth`, `w` = `proseWidth`, excluding right-margin annotations and `scrollbarGutter`) for:
1. Manuscript (single-pane, Zen, and Split Right Pane) using `buildManuscriptViewportWithSpans` / `buildSplitManuscriptViewport`.
2. Reference `1·Prose` (Split Left Pane or standalone `ViewReference`) using `measureReferencePane`.
3. Story Bible right-hand dossier viewport using `resolveBibleViewportMetrics` + `buildBibleViewport`.

Update `pkg/studio/mouse.go` (`handleMouseClick`, `handleMouseMotion`, `handleMouseRelease`):
- Add `pendingCanvasClick *tea.MouseClickMsg` and `pendingCanvasRect canvasSurfaceRect` on `Model`.
- On `MouseLeft` click inside a read-only surface (outside top chrome, overlays, and `INSERT` mode): clear previous `m.state.CanvasSel`, arm `pendingCanvasClick`, record `startLine = rect.scrollOff + (msg.Y - rect.y)` and `startCol = clampRange(msg.X - rect.x, 0, rect.w)`, and wait for motion or release.
- On `MouseMotionMsg`: if `pendingCanvasClick != nil` and `(msg.X != pending.X || msg.Y != pending.Y)`, promote to active `m.state.CanvasSel` (`dragging: true`, `active: true`), auto-scroll 1 line if pointer leaves top/bottom edge, and update `endLine`/`endCol`.
- On `MouseReleaseMsg`: if `m.state.CanvasSel.dragging`, finalize `dragging = false`, extract clean text via `extractCanvasSelectionText`, copy via `m.activeClipboard().Copy(text)`, and set `StatusBanner = "Copied selection (" + formatTextMeasure(text) + ")"`; otherwise if `pendingCanvasClick != nil`, clear `pendingCanvasClick` and run existing single-click logic unchanged!
- In `pkg/studio/tui.go`: clear `m.state.CanvasSel = canvasDragState{}` on `Esc`, scene/view switch, or starting an edit.
- In `pkg/studio/render.go`, `pkg/studio/rewrite.go`, and `pkg/studio/surfaces.go`: apply `highlightCanvasSelectionLines` to the rendered viewport lines of Manuscript, Reference `1·Prose`, and Story Bible dossier when `st.CanvasSel.active`.

- [ ] **Step 4: Run tests and lint to verify Task 6 passes**

Run: `go test -v -run TestReadOnlyCanvasMouseDragAutoCopiesCleanProseAndPreservesClick ./pkg/studio && go test ./pkg/studio && golangci-lint run ./pkg/studio/...`
Expected: PASS, 0 lint issues.

- [ ] **Step 5: Commit Task 6**

```bash
git add pkg/studio/selection.go pkg/studio/selection_test.go pkg/studio/mouse.go pkg/studio/render.go pkg/studio/rewrite.go pkg/studio/surfaces.go pkg/studio/tui.go
git commit -m "feat(studio): add column-aware read-only mouse drag selection and auto-copy"
```

---

### Task 7: Documentation & Full Verification

**Files:**
- Modify: `docs/STUDIO.md`

- [ ] **Step 1: Update `docs/STUDIO.md`**

Update the following sections in `docs/STUDIO.md`:
1. **Mouse Support & Scrollbars:** Document left-click cursor placement, left-drag selection, and middle-click paste in `INSERT`, plus column-aware read-only mouse drag-to-copy (excluding gutters, margins, scrollbars, and neighbor panes) in `NORMAL`.
2. **Strict Modal Interaction Model table:** Add the **`VISUAL`** mode pill row (`V` to enter paragraph-range selection in Manuscript / Reference `1·Prose`; `y` copy, `d`/`x` cut, `p`/`P` paste-replace, `Esc`/`V` exit).
3. **`NORMAL` & `INSERT` Keyboard Controls:** Document `V`, `y`, `Y`, `d`/`x`, `p`/`P`, `u`, `Ctrl+R`, plus `INSERT` `Shift+motions`, `Ctrl+A`, `Ctrl+C`, `Ctrl+X`, `Ctrl+V`, `Ctrl+Z`, `Ctrl+Y`/`Ctrl+Shift+Z`, and `Ctrl+B`/`Ctrl+T` selection wrapping.
4. **Unified `:` Command Bar & `Space b` Buffer menu:** Add `:visual`, `:yank`, `:yank-scene`, `:cut`, `:paste`, `:paste-above`, `:undo`, `:redo`, and `Space b y`/`Y`/`d`/`p`/`P`/`u`/`R`.

- [ ] **Step 2: Run full project checks, build, and `--once` TUI smoke renders**

Run:
```bash
mise run check
mise run build
./novel-tui -p test-novel manuscript --once --width 80 --height 28
./novel-tui -p test-novel manuscript --once --width 140 --height 36
```
Expected:
- `mise run check` passes lint (`golangci-lint`), `govulncheck`, unit tests, and pure-Go `racedetector test -short ./...` with `CGO_ENABLED=0`.
- `mise run build` builds both `./novel` and `./novel-tui` cleanly.
- Both `--once` frames render cleanly with balanced layout and mode pill without panics or broken borders.

- [ ] **Step 3: Commit documentation**

```bash
git add docs/STUDIO.md
git commit -m "docs(studio): document selection, copy/paste, mouse drag, and undo/redo"
```
