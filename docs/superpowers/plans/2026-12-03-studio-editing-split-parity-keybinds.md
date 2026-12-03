# `novel studio` Editing Ergonomics, Split-Pane Prose Parity & Default Keybinds Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Add fast word/sentence/paragraph cursor navigation in the `novel studio` prose editor, unify Reference `1·Prose` and Manuscript rendering for pixel-for-pixel visual parity (including the `"▌ "` active-paragraph highlight and paragraph stepping), update modal keybind defaults (`Enter` to edit, `K`/`Space v e` to inspect, `Tab`/`Shift+Tab` for split-pane/view switching), and support left-click paragraph selection without scroll jump.

**Architecture:** Extract a pure-Go `pkg/studio/editor_motion.go` helper that drives `bubbles/v2/textarea` via its public cursor APIs (`Line`, `Column`, `CursorUp`, `CursorDown`, `SetCursorColumn`) for cross-line word, abbreviation-aware sentence, and paragraph jumps. Extract a shared `pkg/studio/prose.go` paragraph renderer returning rendered lines plus `[]paraLineSpan` so Manuscript (single & split right) and Reference `1·Prose` (split left & standalone `ViewReference`) share one rendering pipeline, centered scrolling, and mouse hit-testing. Extend `CanonicalActions()` in `pkg/studio/keymap.go` and modal routing in `pkg/studio/tui.go` while keeping `--keymap classic` untouched.

**Tech Stack:** Go (`CGO_ENABLED=0`), `charm.land/bubbletea/v2`, `charm.land/bubbles/v2` (`textarea`, `viewport`, `key`), `charm.land/lipgloss/v2`, `github.com/charmbracelet/x/ansi`, `mise` (`golangci-lint`, `racedetector`, `go test`).

**Design Spec:** [`docs/superpowers/specs/2026-12-03-studio-editing-split-parity-keybinds-design.md`](../specs/2026-12-03-studio-editing-split-parity-keybinds-design.md)

---

## File Structure

| File | Responsibility |
| :--- | :--- |
| `pkg/studio/keymap.go` | Register `open_selection`, `toggle_pane_focus`, and `editor_*` motion/delete actions; update `inspect`, `next_view`, `prev_view`, and `editor_bold` modal defaults; bind fields on `studioKeyMap`. |
| `pkg/studio/whichkey.go` | Mark `toggle_pane_focus` as non-global in `isModalNonGlobalAction` so `novel studio keys migrate` emits no false collisions. |
| `pkg/studio/editor_motion.go` *(new)* | Pure-Go cursor motion over `textarea.Model`: cross-line word jump, abbreviation-aware sentence jump, blank-line paragraph jump, viewport-safe target positioning, and `activeEditorParagraph`. |
| `pkg/studio/editor_motion_test.go` *(new)* | Unit tests covering word/sentence/paragraph jumps, punctuation/abbreviation/quote edge cases, `Ctrl+Backspace`/`Ctrl+Delete`, custom overrides, and live Split Auto-Sync while editing. |
| `pkg/studio/editor.go` | Sync `m.editor.KeyMap` from `studioKeyMap`; route editor motion bindings in `handleEditorKey`; trigger live Reference Auto-Sync from `activeEditorParagraph` in `updateEditorLivePreview`. |
| `pkg/studio/prose.go` *(new)* | Shared `paraLineSpan`, `proseBuildOpts`, `buildProseParagraphLines`, `renderProseParagraphBlock`, diff-token paragraph wrapping with `"  "`/`"▌ "` gutter, and lazy baseline Gazetteer mention extraction. |
| `pkg/studio/prose_test.go` *(new)* | Unit tests locking shared paragraph rendering parity, inline HTML/entity styles, `[DIFF]` + `"▌ "` active highlight, and `[]paraLineSpan` geometry. |
| `pkg/studio/render.go` | Add `RefParaIdx` to `ViewState`; delegate `buildManuscriptProseLines` / `renderManuscriptPara` to `pkg/studio/prose.go`; return `[]paraLineSpan` for Manuscript hit-testing; update modal UI hints and edit-mode footer hint. |
| `pkg/studio/rewrite.go` | Extend `RefPaneRenderOpts` (`ParaIdx`, `ColumnWidth`, `Layers`, `MentionsByPara`); replace `renderRefProseLines` with `pkg/studio/prose.go`; render `1·Prose` on canvas centered to `colW` with overflow footer; return `[]paraLineSpan`. |
| `pkg/studio/tui.go` | Route `open_selection` (`Enter`), `inspect` (`K`/`Space v e`/`:inspect`), `toggle_pane_focus` (`Tab`/`Shift+Tab` in Split), and `next_view`/`prev_view`; upgrade `alignRefScrollIfSynced` to set `RefParaIdx` + `centeredManuscriptOffset`; upgrade Left Reference `1·Prose` paragraph stepping (`j`/`k`/`PgDn`/`PgUp`/`0`/`$`/`g`/`G`/`Ctrl+J`/`Ctrl+K`); cache baseline Gazetteer & mentions. |
| `pkg/studio/mouse.go` | Add left-click paragraph selection in Manuscript (single & split) and Reference `1·Prose` using `[]paraLineSpan`, preserving scroll offset without jerking the viewport. |
| `pkg/studio/whichkey_test.go`, `pkg/studio/rewrite_test.go`, `pkg/studio/studio_test.go` | Update assertions affected by intentional UX changes (`¶1` removal in Reference `1·Prose`, modal `Enter` vs `K` inspect) and add thorough regression tests for all new behaviors. |
| `docs/STUDIO.md` | Document updated modal defaults, fast editor motions, Reference `1·Prose` parity & paragraph navigation, and click-to-select-paragraph. |

---

## Code Standards Reminder (`.golangci.yml`)

Every file under `pkg/studio/` must pass `golangci-lint run ./...`:
- `funlen`: max 120 lines / 65 statements per function.
- `gocognit`: max 25; `cyclop`: max 30; `golines`: max 120 chars.
- `mnd`: extract named constants instead of magic numbers (`>= 2`).
- `gochecknoglobals` / `gochecknoinits`: no mutable package globals or `init()` functions.
- `nonamedreturns`: keep return values unnamed.
- `exhaustive`: handle enum switches exhaustively (or include `default`).

---

### Task 1: Canonical Action Registry & Keymap Updates

**Files:**
- Modify: `pkg/studio/keymap.go:37-259`, `pkg/studio/keymap.go:412-500`, `pkg/studio/keymap.go:562-615`, `pkg/studio/keymap.go:719-740`, `pkg/studio/keymap.go:1001-1073`
- Modify: `pkg/studio/whichkey.go:706-718`
- Test: `pkg/studio/whichkey_test.go`

- [ ] **Step 1: Write failing tests for the updated modal/classic defaults and collision checks**

Append a new test to `pkg/studio/whichkey_test.go`:

```go
func TestUpdatedModalDefaultsAndEditorMotionActions(t *testing.T) {
	t.Parallel()

	modal := NewKeyMapWithPreset(KeymapPresetModal, nil)
	if !modal.MatchesDirect(actionOpenSelection, "enter") {
		t.Fatalf("expected modal open_selection bound to enter, got %v", modal.BindingsFor(actionOpenSelection))
	}
	if !modal.MatchesDirect(actionInsert, "i") {
		t.Fatalf("expected modal insert bound to i, got %v", modal.BindingsFor(actionInsert))
	}
	if !modal.MatchesDirect(actionInspect, "K") {
		t.Fatalf("expected modal inspect bound to K, got %v", modal.BindingsFor(actionInspect))
	}
	if got, ok := modal.MatchLeaderSequence([]string{"space", "v", "e"}); !ok || got != actionInspect {
		t.Fatalf("expected Space v e -> inspect, got (%q, %v)", got, ok)
	}
	if !modal.MatchesDirect(actionTogglePaneFocus, "tab") || !modal.MatchesDirect(actionTogglePaneFocus, "shift+tab") {
		t.Fatalf("expected modal toggle_pane_focus bound to tab/shift+tab, got %v", modal.BindingsFor(actionTogglePaneFocus))
	}
	if !modal.MatchesDirect(actionNextView, "tab") || !modal.MatchesDirect(actionPrevView, "shift+tab") {
		t.Fatalf("expected modal next_view/prev_view bound to tab/shift+tab, got %v / %v",
			modal.BindingsFor(actionNextView), modal.BindingsFor(actionPrevView))
	}
	if modal.MatchesDirect(actionEditorBold, "alt+b") || !modal.MatchesDirect(actionEditorBold, "ctrl+b") {
		t.Fatalf("expected editor_bold bound only to ctrl+b (freeing alt+b), got %v", modal.BindingsFor(actionEditorBold))
	}
	for _, tc := range []struct {
		action string
		key    string
	}{
		{actionEditorWordLeft, "alt+left"},
		{actionEditorWordLeft, "alt+b"},
		{actionEditorWordRight, "alt+right"},
		{actionEditorWordRight, "alt+f"},
		{actionEditorSentenceLeft, "ctrl+left"},
		{actionEditorSentenceRight, "ctrl+right"},
		{actionEditorParaUp, "ctrl+up"},
		{actionEditorParaDown, "ctrl+down"},
		{actionEditorDeleteWordBack, "ctrl+backspace"},
		{actionEditorDeleteWordBack, "alt+backspace"},
		{actionEditorDeleteWordFwd, "ctrl+delete"},
		{actionEditorDeleteWordFwd, "alt+delete"},
	} {
		if !modal.MatchesDirect(tc.action, tc.key) {
			t.Fatalf("expected %s bound to %q, got %v", tc.action, tc.key, modal.BindingsFor(tc.action))
		}
	}

	// Classic preset remains untouched: Enter -> open_selection, i -> inspect, E -> insert.
	classic := NewKeyMapWithPreset(KeymapPresetClassic, nil)
	if !classic.MatchesDirect(actionOpenSelection, "enter") ||
		!classic.MatchesDirect(actionInspect, "i") ||
		!classic.MatchesDirect(actionInsert, "E") {
		t.Fatalf("classic defaults broken: open=%v inspect=%v insert=%v",
			classic.BindingsFor(actionOpenSelection), classic.BindingsFor(actionInspect), classic.BindingsFor(actionInsert))
	}

	// Editor motion actions are excluded from Command Palette and migration collisions.
	for _, entry := range BuildPaletteEntries(modal, nil) {
		if strings.HasPrefix(entry.ActionID, "editor_") {
			t.Fatalf("unexpected editor action %q in Command Palette", entry.ActionID)
		}
	}
	_, rep := MigrateStudioKeybindings(core.StudioConfig{
		Keybindings: map[string][]string{
			actionTogglePaneFocus:    {"tab"},
			actionEditorSentenceLeft: {"ctrl+left"},
		},
	}, KeymapPresetModal)
	if len(rep.Collisions) != 0 {
		t.Fatalf("expected zero false collisions for toggle_pane_focus/editor_*, got %+v", rep.Collisions)
	}
}
```

- [ ] **Step 2: Run the test to verify it fails**

Run: `go test -v -run TestUpdatedModalDefaultsAndEditorMotionActions ./pkg/studio`
Expected: FAIL (compile error: undefined `actionOpenSelection`, `actionTogglePaneFocus`, `actionEditorBold`, `actionEditorWordLeft`, etc.).

- [ ] **Step 3: Implement the new action constants, specs, `studioKeyMap` bindings, and collision guard**

In `pkg/studio/keymap.go`:
1. Add action ID constants next to existing action constants:
```go
	actionOpenSelection        = "open_selection"
	actionTogglePaneFocus      = "toggle_pane_focus"
	actionEditorBold           = "editor_bold"
	actionEditorItalic         = "editor_italic"
	actionEditorWordLeft       = "editor_word_left"
	actionEditorWordRight      = "editor_word_right"
	actionEditorSentenceLeft   = "editor_sentence_left"
	actionEditorSentenceRight  = "editor_sentence_right"
	actionEditorParaUp         = "editor_para_up"
	actionEditorParaDown       = "editor_para_down"
	actionEditorDeleteWordBack = "editor_delete_word_back"
	actionEditorDeleteWordFwd  = "editor_delete_word_fwd"
```
2. Add fields to `studioKeyMap`:
```go
	OpenSelection        key.Binding
	TogglePaneFocus      key.Binding
	EditorWordLeft       key.Binding
	EditorWordRight      key.Binding
	EditorSentenceLeft   key.Binding
	EditorSentenceRight  key.Binding
	EditorParaUp         key.Binding
	EditorParaDown       key.Binding
	EditorDeleteWordBack key.Binding
	EditorDeleteWordFwd  key.Binding
```
3. In `editingAndViewActions()`:
   - Add `actionOpenSelection` before `actionInspect`:
   ```go
		{
			ID: actionOpenSelection, Category: catNavigation, Title: "Edit Paragraph / Open Selection",
			Keywords:     actionKeywords("enter edit open follow activate"),
			ModalDefault: []string{keyNameEnter}, ClassicDef: []string{keyNameEnter},
		},
   ```
   - Update `actionInspect`:
   ```go
		{
			ID: actionInspect, Category: catNavigation, Title: "Inspect Entity in Paragraph",
			Keywords: actionKeywords("open entity bible hover inspect"), Command: ":inspect",
			ModalDefault: []string{"K", "<leader> v e"}, ClassicDef: []string{"i"},
		},
   ```
   - Update `actionNextView` and `actionPrevView` modal defaults:
   ```go
		{
			ID: actionNextView, Category: catViews, Title: "Next View",
			Keywords:     actionKeywords("tab cycle"),
			ModalDefault: []string{keyNameTab}, ClassicDef: []string{keyNameTab},
		},
		{
			ID: actionPrevView, Category: catViews, Title: "Previous View",
			Keywords:     actionKeywords("tab cycle"),
			ModalDefault: []string{keyNameShiftTab}, ClassicDef: []string{keyNameShiftTab},
		},
   ```
4. In `rewriteActions()`, add `actionTogglePaneFocus`:
```go
		{
			ID: actionTogglePaneFocus, Category: catRewrite, Title: "Flip Split Pane Focus",
			Keywords:     actionKeywords("pane split focus toggle switch tab"),
			ModalDefault: []string{keyNameTab, keyNameShiftTab}, ClassicDef: []string{},
		},
```
5. In `reviewAndViewLocalActions()`, update `editor_bold` to `["ctrl+b"]` and append the 8 new `catEditor` actions:
```go
		{
			ID: actionEditorBold, Category: catEditor, Title: "Format Bold",
			Keywords:     actionKeywords("markdown strong"),
			ModalDefault: []string{"ctrl+b"}, ClassicDef: []string{"ctrl+b"},
		},
		{
			ID: actionEditorItalic, Category: catEditor, Title: "Format Italic",
			Keywords:     actionKeywords("markdown emphasis"),
			ModalDefault: []string{"alt+i", "ctrl+t"}, ClassicDef: []string{"alt+i", "ctrl+t"},
		},
		{
			ID: actionEditorWordLeft, Category: catEditor, Title: "Editor Word Left",
			Keywords:     actionKeywords("cursor move word back previous"),
			ModalDefault: []string{"alt+left", "alt+b"}, ClassicDef: []string{"alt+left", "alt+b"},
		},
		{
			ID: actionEditorWordRight, Category: catEditor, Title: "Editor Word Right",
			Keywords:     actionKeywords("cursor move word forward next"),
			ModalDefault: []string{"alt+right", "alt+f"}, ClassicDef: []string{"alt+right", "alt+f"},
		},
		{
			ID: actionEditorSentenceLeft, Category: catEditor, Title: "Editor Sentence Left",
			Keywords:     actionKeywords("cursor move sentence back previous"),
			ModalDefault: []string{"ctrl+left"}, ClassicDef: []string{"ctrl+left"},
		},
		{
			ID: actionEditorSentenceRight, Category: catEditor, Title: "Editor Sentence Right",
			Keywords:     actionKeywords("cursor move sentence forward next"),
			ModalDefault: []string{"ctrl+right"}, ClassicDef: []string{"ctrl+right"},
		},
		{
			ID: actionEditorParaUp, Category: catEditor, Title: "Editor Paragraph Up",
			Keywords:     actionKeywords("cursor move paragraph up previous"),
			ModalDefault: []string{"ctrl+up"}, ClassicDef: []string{"ctrl+up"},
		},
		{
			ID: actionEditorParaDown, Category: catEditor, Title: "Editor Paragraph Down",
			Keywords:     actionKeywords("cursor move paragraph down next"),
			ModalDefault: []string{"ctrl+down"}, ClassicDef: []string{"ctrl+down"},
		},
		{
			ID: actionEditorDeleteWordBack, Category: catEditor, Title: "Editor Delete Word Backward",
			Keywords:     actionKeywords("delete word back backspace"),
			ModalDefault: []string{"alt+backspace", "ctrl+backspace", "ctrl+w"},
			ClassicDef:   []string{"alt+backspace", "ctrl+backspace", "ctrl+w"},
		},
		{
			ID: actionEditorDeleteWordFwd, Category: catEditor, Title: "Editor Delete Word Forward",
			Keywords:     actionKeywords("delete word forward"),
			ModalDefault: []string{"alt+delete", "ctrl+delete", "alt+d"},
			ClassicDef:   []string{"alt+delete", "ctrl+delete", "alt+d"},
		},
```
6. In `keyFieldTargets(k *studioKeyMap)`, register `OpenSelection`, `TogglePaneFocus`, update `Inspect` help label (`"K"`, `"i"`, `"inspect"`), update `Edit` help label (`"↵/i"`, `"E/C-e"`, `"edit"`), and register all 8 new `Editor*` bindings.
7. In `pkg/studio/whichkey.go`, add `actionTogglePaneFocus` to `isModalNonGlobalAction(actionID)`.
8. Check `keyNameTab` / `keyNameShiftTab` — both are already declared in `pkg/studio/form.go` in package `studio`.

- [ ] **Step 4: Run tests to verify they pass**

Run: `go test -v -run "TestUpdatedModalDefaultsAndEditorMotionActions|TestKeyMap|TestMigrate|TestLeader" ./pkg/studio`
Expected: PASS (all keymap/whichkey tests green).

- [ ] **Step 5: Commit**

```bash
git add pkg/studio/keymap.go pkg/studio/whichkey.go pkg/studio/whichkey_test.go
git commit -m "feat(studio): add editor motion, open_selection, inspect, and tab focus actions to keymap"
```

---

### Task 2: Fast Editor Cursor Motion & Live Rewrite Paragraph Sync

**Files:**
- Create: `pkg/studio/editor_motion.go`
- Create: `pkg/studio/editor_motion_test.go`
- Modify: `pkg/studio/editor.go:72-84`, `pkg/studio/editor.go:545-552`, `pkg/studio/editor.go:645-700`
- Modify: `pkg/studio/render.go:877-887`

- [ ] **Step 1: Write failing tests in `pkg/studio/editor_motion_test.go`**

Create `pkg/studio/editor_motion_test.go`:

```go
package studio

import (
	"strings"
	"testing"

	"charm.land/bubbles/v2/textarea"
	tea "charm.land/bubbletea/v2"

	"github.com/darkliquid/novel/pkg/core"
	"github.com/darkliquid/novel/pkg/snapshot"
)

func newTestMotionEditor(val string) textarea.Model {
	ed := textarea.New()
	ed.Prompt = ""
	ed.ShowLineNumbers = false
	ed.SetWidth(60)
	ed.SetHeight(12)
	ed.SetValue(val)
	ed.Focus()
	return ed
}

func TestFindSentenceStartsHandlesFictionEdgeCases(t *testing.T) {
	t.Parallel()
	text := "Dr. Vance checked the 3.14 gauge. \"Wait... did Mr. Hale leave?\" She paused!\n\nNext paragraph begins."
	starts := findSentenceStarts(text)
	runes := []rune(text)

	got := make([]string, len(starts))
	for i, pos := range starts {
		end := len(runes)
		if i+1 < len(starts) {
			end = starts[i+1]
		}
		got[i] = strings.TrimSpace(string(runes[pos:end]))
	}
	want := []string{
		"Dr. Vance checked the 3.14 gauge.",
		"\"Wait... did Mr. Hale leave?\"",
		"She paused!",
		"Next paragraph begins.",
	}
	if len(got) != len(want) {
		t.Fatalf("sentence count = %d (%q), want %d (%q)", len(got), got, len(want), want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("sentence[%d] = %q, want %q", i, got[i], want[i])
		}
	}
}

func TestMoveEditorSentenceForwardAndBackward(t *testing.T) {
	t.Parallel()
	val := "First sentence here. Second sentence next!\n\nThird paragraph sentence."
	ed := newTestMotionEditor(val)
	ed.MoveToBegin()

	// Forward through sentences.
	moveEditorSentence(&ed, 1)
	if ed.Line() != 0 || ed.Column() != len([]rune("First sentence here. ")) {
		t.Fatalf("after 1st Ctrl+Right: got (%d,%d), want (0,%d)",
			ed.Line(), ed.Column(), len([]rune("First sentence here. ")))
	}
	moveEditorSentence(&ed, 1)
	if ed.Line() != 2 || ed.Column() != 0 {
		t.Fatalf("after 2nd Ctrl+Right: got (%d,%d), want (2,0)", ed.Line(), ed.Column())
	}
	moveEditorSentence(&ed, 1)
	if ed.Line() != 2 || ed.Column() != len([]rune("Third paragraph sentence.")) {
		t.Fatalf("after 3rd Ctrl+Right (to EOF): got (%d,%d)", ed.Line(), ed.Column())
	}

	// Backward from EOF lands at start of current sentence first, then previous sentences.
	moveEditorSentence(&ed, -1)
	if ed.Line() != 2 || ed.Column() != 0 {
		t.Fatalf("after 1st Ctrl+Left: got (%d,%d), want (2,0)", ed.Line(), ed.Column())
	}
	moveEditorSentence(&ed, -1)
	if ed.Line() != 0 || ed.Column() != len([]rune("First sentence here. ")) {
		t.Fatalf("after 2nd Ctrl+Left: got (%d,%d), want (0,%d)",
			ed.Line(), ed.Column(), len([]rune("First sentence here. ")))
	}
	moveEditorSentence(&ed, -1)
	if ed.Line() != 0 || ed.Column() != 0 {
		t.Fatalf("after 3rd Ctrl+Left: got (%d,%d), want (0,0)", ed.Line(), ed.Column())
	}
}

func TestMoveEditorParagraphUpAndDown(t *testing.T) {
	t.Parallel()
	val := "Para one text.\n\nPara two text.\n\nPara three text."
	ed := newTestMotionEditor(val)
	ed.MoveToBegin()

	moveEditorParagraph(&ed, 1)
	if ed.Line() != 2 || ed.Column() != 0 {
		t.Fatalf("1st Ctrl+Down: got (%d,%d), want (2,0)", ed.Line(), ed.Column())
	}
	moveEditorParagraph(&ed, 1)
	if ed.Line() != 4 || ed.Column() != 0 {
		t.Fatalf("2nd Ctrl+Down: got (%d,%d), want (4,0)", ed.Line(), ed.Column())
	}
	moveEditorParagraph(&ed, 1)
	if ed.Line() != 4 || ed.Column() != len([]rune("Para three text.")) {
		t.Fatalf("3rd Ctrl+Down (to end): got (%d,%d)", ed.Line(), ed.Column())
	}

	// Mid-paragraph Ctrl+Up jumps to start of current paragraph, then previous.
	moveEditorParagraph(&ed, -1)
	if ed.Line() != 4 || ed.Column() != 0 {
		t.Fatalf("1st Ctrl+Up: got (%d,%d), want (4,0)", ed.Line(), ed.Column())
	}
	moveEditorParagraph(&ed, -1)
	if ed.Line() != 2 || ed.Column() != 0 {
		t.Fatalf("2nd Ctrl+Up: got (%d,%d), want (2,0)", ed.Line(), ed.Column())
	}
	moveEditorParagraph(&ed, -1)
	if ed.Line() != 0 || ed.Column() != 0 {
		t.Fatalf("3rd Ctrl+Up: got (%d,%d), want (0,0)", ed.Line(), ed.Column())
	}
}

func TestMoveEditorWordCrossesLineBoundariesAndFreesAltB(t *testing.T) {
	t.Parallel()
	proj := initRewriteTestProject(t)
	ch1 := proj.Manifest.ChapterOrder[0]
	if _, err := proj.SaveChapter(ch1, []core.Scene{
		makeTestScene(ch1, 1, 1, "Motion", []string{"alpha beta", "gamma delta"}),
	}); err != nil {
		t.Fatal(err)
	}
	snap, err := BuildDataSnapshot(proj, false)
	if err != nil {
		t.Fatal(err)
	}
	m := NewModel(snap, Options{View: ViewManuscript, Width: 120, Height: 32})
	m.beginSceneRewrite(false)

	// Start at end of "gamma delta" (line 2), press Alt+b -> must move word left, NOT insert "**".
	m.Update(tea.KeyPressMsg{Code: 'b', Mod: tea.ModAlt})
	if strings.Contains(m.editor.Value(), "**") {
		t.Fatalf("expected Alt+b to move word left rather than insert bold markers, got %q", m.editor.Value())
	}
	if m.editor.Line() != 2 || m.editor.Column() != len([]rune("gamma ")) {
		t.Fatalf("after Alt+b: got (%d,%d), want (2,%d)", m.editor.Line(), m.editor.Column(), len([]rune("gamma ")))
	}

	// Move to start of line 2 and press Alt+Left -> crosses blank line to end/word of line 0.
	m.editor.SetCursorColumn(0)
	m.Update(tea.KeyPressMsg{Code: tea.KeyLeft, Mod: tea.ModAlt})
	if m.editor.Line() != 0 {
		t.Fatalf("expected Alt+Left at col 0 to cross onto previous non-empty line 0, got (%d,%d)",
			m.editor.Line(), m.editor.Column())
	}

	// Move to end of line 0 and press Alt+Right -> crosses onto line 2.
	m.editor.CursorEnd()
	m.Update(tea.KeyPressMsg{Code: tea.KeyRight, Mod: tea.ModAlt})
	if m.editor.Line() != 2 {
		t.Fatalf("expected Alt+Right at EOL to cross onto line 2, got (%d,%d)", m.editor.Line(), m.editor.Column())
	}

	// Ctrl+B still inserts bold markers.
	m.Update(tea.KeyPressMsg{Code: 'b', Mod: tea.ModCtrl})
	if !strings.Contains(m.editor.Value(), "**") {
		t.Fatalf("expected Ctrl+B to insert bold markers, got %q", m.editor.Value())
	}

	// Ctrl+Backspace deletes word backward.
	m.editor.SetValue("one two three")
	m.editor.MoveToEnd()
	m.Update(tea.KeyPressMsg{Code: tea.KeyBackspace, Mod: tea.ModCtrl})
	if got := m.editor.Value(); got != "one two " {
		t.Fatalf("after Ctrl+Backspace: got %q, want %q", got, "one two ")
	}
}

func TestActiveEditorParagraphIndex(t *testing.T) {
	t.Parallel()
	val := "First para line one.\nFirst para line two.\n\nSecond para here.\n\nThird para."
	idx, text, total := activeEditorParagraph(val, 3)
	if idx != 1 || total != 3 || text != "Second para here." {
		t.Fatalf("activeEditorParagraph(line=3) = (%d, %q, %d), want (1, %q, 3)",
			idx, text, total, "Second para here.")
	}
}

func TestLiveEditorParagraphMotionUpdatesRefSync(t *testing.T) {
	t.Parallel()
	proj := initRewriteTestProject(t)
	ch1 := proj.Manifest.ChapterOrder[0]
	paras := []string{
		"Harbor fog drifted past the customs pier.",
		"The iron lantern swung above the drydock.",
		"Clara checked the brass chronometer on the desk.",
	}
	if _, err := proj.SaveChapter(ch1, []core.Scene{
		makeTestScene(ch1, 1, 1, "Pier", paras),
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := snapshot.CreateSnapshot(proj, "draft1"); err != nil {
		t.Fatal(err)
	}
	snap, err := BuildDataSnapshot(proj, false)
	if err != nil {
		t.Fatal(err)
	}
	m := NewModel(snap, Options{View: ViewManuscript, Width: 130, Height: 36, Compare: "auto"})
	m.beginSceneRewrite(false)
	m.editor.MoveToBegin()
	m.updateEditorLivePreview()
	if m.State().RefParaIdx != 0 {
		t.Fatalf("expected RefParaIdx=0 at start of scene rewrite, got %d", m.State().RefParaIdx)
	}

	// Ctrl+Down twice moves cursor to paragraph 2 -> Reference Auto-Sync tracks paragraph 2.
	m.Update(tea.KeyPressMsg{Code: tea.KeyDown, Mod: tea.ModCtrl})
	m.Update(tea.KeyPressMsg{Code: tea.KeyDown, Mod: tea.ModCtrl})
	if m.State().RefParaIdx != 2 {
		t.Fatalf("expected RefParaIdx=2 after moving to para 2 in EditScene, got %d", m.State().RefParaIdx)
	}
}
```

- [ ] **Step 2: Run the tests to verify they fail**

Run: `go test -v -run "TestFindSentenceStarts|TestMoveEditor|TestActiveEditorParagraph|TestLiveEditorParagraph" ./pkg/studio`
Expected: FAIL (compile error: undefined `findSentenceStarts`, `moveEditorSentence`, `moveEditorParagraph`, `activeEditorParagraph`, `RefParaIdx`).

- [ ] **Step 3: Create `pkg/studio/editor_motion.go` and wire `pkg/studio/editor.go` + `ViewState.RefParaIdx`**

1. Add `RefParaIdx int` to `ViewState` in `pkg/studio/render.go` right after `RefFeedbackIdx int`.
2. Create `pkg/studio/editor_motion.go`:

```go
package studio

import (
	"slices"
	"strings"
	"unicode"

	"charm.land/bubbles/v2/textarea"
)

const (
	editorMoveMaxRowStepsFactor = 8
	editorMoveMinSteps          = 64
	singleInitialMaxRunes       = 1
)

type editorPos struct {
	row int
	col int
}

type editorParagraphSpan struct {
	startRow int
	endRow   int // inclusive
	text     string
}

func isCommonAbbreviation(word string) bool {
	trimmed := strings.ToLower(strings.TrimLeft(word, "\"'“‘([*_"))
	if trimmed == "" {
		return false
	}
	abbrevs := []string{
		"mr.", "mrs.", "ms.", "dr.", "st.", "prof.", "sgt.", "lt.", "capt.",
		"det.", "insp.", "jr.", "sr.", "vs.", "etc.", "a.m.", "p.m.", "u.s.", "u.k.",
	}
	if slices.Contains(abbrevs, trimmed) {
		return true
	}
	// Single-letter initials such as "J." or "A."
	if strings.HasSuffix(trimmed, ".") {
		stem := strings.TrimSuffix(trimmed, ".")
		runes := []rune(stem)
		if len(runes) == singleInitialMaxRunes && unicode.IsLetter(runes[0]) {
			return true
		}
	}
	return false
}

func isSentenceClosingRune(r rune) bool {
	switch r {
	case '"', '\'', '”', '’', ')', ']', '*', '_':
		return true
	default:
		return false
	}
}

func isSentenceTerminalRune(r rune) bool {
	return r == '.' || r == '!' || r == '?' || r == '…'
}

func findSentenceStarts(text string) []int {
	runes := []rune(text)
	n := len(runes)
	if n == 0 {
		return []int{0}
	}

	starts := make([]int, 0, n/16+1)
	first := skipHorizontalAndAllSpace(runes, 0)
	if first < n {
		starts = append(starts, first)
	} else {
		return []int{0}
	}

	i := first
	for i < n {
		if nextIdx, blank := consumeBlankLineBreak(runes, i); blank {
			if nextStart := skipHorizontalAndAllSpace(runes, nextIdx); nextStart < n {
				starts = appendUniqueStart(starts, nextStart)
				i = nextStart
				continue
			}
			break
		}
		if !isSentenceTerminalRune(runes[i]) {
			i++
			continue
		}
		if runes[i] == '.' && isDecimalDot(runes, i) {
			i++
			continue
		}
		endPunct := consumeTerminalRun(runes, i)
		isEllipsis := endPunct-i > 1 && runes[i] == '.' && runes[endPunct-1] == '.'
		if !isEllipsis && runes[i] == '.' && isPrecededByAbbreviation(runes, i) {
			i = endPunct
			continue
		}
		afterClose := endPunct
		for afterClose < n && isSentenceClosingRune(runes[afterClose]) {
			afterClose++
		}
		if afterClose >= n {
			break
		}
		if !unicode.IsSpace(runes[afterClose]) {
			i = afterClose
			continue
		}
		// Inside dialogue ellipsis ("Wait... did...") only end sentence if followed by closing quote or capital.
		if isEllipsis && afterClose == endPunct {
			nextNonSpace := skipHorizontalAndAllSpace(runes, afterClose)
			if nextNonSpace < n && unicode.IsLower(runes[nextNonSpace]) {
				i = nextNonSpace
				continue
			}
		}
		nextStart := skipHorizontalAndAllSpace(runes, afterClose)
		if nextStart < n {
			starts = appendUniqueStart(starts, nextStart)
			i = nextStart
			continue
		}
		break
	}
	return starts
}

func appendUniqueStart(starts []int, pos int) []int {
	if len(starts) == 0 || starts[len(starts)-1] != pos {
		return append(starts, pos)
	}
	return starts
}

func skipHorizontalAndAllSpace(runes []rune, pos int) int {
	for pos < len(runes) && unicode.IsSpace(runes[pos]) {
		pos++
	}
	return pos
}

func consumeBlankLineBreak(runes []rune, pos int) (int, bool) {
	if pos >= len(runes) || runes[pos] != '\n' {
		return pos, false
	}
	j := pos + 1
	for j < len(runes) && (runes[j] == ' ' || runes[j] == '\t' || runes[j] == '\r') {
		j++
	}
	if j < len(runes) && runes[j] == '\n' {
		return j + 1, true
	}
	return pos, false
}

func isDecimalDot(runes []rune, dotIdx int) bool {
	return dotIdx > 0 && dotIdx+1 < len(runes) &&
		unicode.IsDigit(runes[dotIdx-1]) && unicode.IsDigit(runes[dotIdx+1])
}

func consumeTerminalRun(runes []rune, pos int) int {
	for pos < len(runes) && isSentenceTerminalRune(runes[pos]) {
		pos++
	}
	return pos
}

func isPrecededByAbbreviation(runes []rune, dotIdx int) bool {
	start := dotIdx
	for start > 0 && !unicode.IsSpace(runes[start-1]) {
		start--
	}
	token := string(runes[start : dotIdx+1])
	return isCommonAbbreviation(token)
}

func buildRunePosMap(val string) ([]rune, []editorPos) {
	runes := []rune(val)
	positions := make([]editorPos, len(runes)+1)
	row, col := 0, 0
	for i, r := range runes {
		positions[i] = editorPos{row: row, col: col}
		if r == '\n' {
			row++
			col = 0
		} else {
			col++
		}
	}
	positions[len(runes)] = editorPos{row: row, col: col}
	return runes, positions
}

func cursorToRuneOffset(val string, curRow, curCol int) int {
	lines := strings.Split(val, "\n")
	if len(lines) == 0 {
		return 0
	}
	row := clampIndex(curRow, len(lines))
	offset := 0
	for i := range row {
		offset += len([]rune(lines[i])) + 1 // +1 for '\n'
	}
	lineLen := len([]rune(lines[row]))
	offset += clampRange(curCol, 0, lineLen)
	return offset
}

func moveTextareaCursor(ed *textarea.Model, targetRow, targetCol int) {
	lines := strings.Split(ed.Value(), "\n")
	if len(lines) == 0 {
		ed.MoveToBegin()
		return
	}
	row := clampIndex(targetRow, len(lines))
	col := clampRange(targetCol, 0, len([]rune(lines[row])))

	maxSteps := max(editorMoveMinSteps, len(lines)*editorMoveMaxRowStepsFactor)
	steps := 0
	for ed.Line() < row && steps < maxSteps {
		ed.CursorDown()
		steps++
	}
	for ed.Line() > row && steps < maxSteps {
		ed.CursorUp()
		steps++
	}
	ed.SetCursorColumn(col)
}

func moveEditorSentence(ed *textarea.Model, dir int) {
	val := ed.Value()
	runes, positions := buildRunePosMap(val)
	if len(runes) == 0 {
		return
	}
	starts := findSentenceStarts(val)
	curOff := cursorToRuneOffset(val, ed.Line(), ed.Column())

	targetOff := curOff
	if dir > 0 {
		targetOff = len(runes)
		for _, s := range starts {
			if s > curOff {
				targetOff = s
				break
			}
		}
	} else {
		targetOff = 0
		for i := len(starts) - 1; i >= 0; i-- {
			if starts[i] < curOff {
				targetOff = starts[i]
				break
			}
		}
	}
	pos := positions[clampRange(targetOff, 0, len(positions)-1)]
	moveTextareaCursor(ed, pos.row, pos.col)
}

func collectEditorParagraphs(val string) []editorParagraphSpan {
	lines := strings.Split(val, "\n")
	var spans []editorParagraphSpan
	inPara := false
	start := 0
	var buf []string
	for i, line := range lines {
		if strings.TrimSpace(line) == "" {
			if inPara {
				spans = append(spans, editorParagraphSpan{
					startRow: start,
					endRow:   i - 1,
					text:     strings.Join(buf, " "),
				})
				inPara = false
				buf = buf[:0]
			}
			continue
		}
		if !inPara {
			inPara = true
			start = i
		}
		buf = append(buf, strings.TrimSpace(line))
	}
	if inPara {
		spans = append(spans, editorParagraphSpan{
			startRow: start,
			endRow:   len(lines) - 1,
			text:     strings.Join(buf, " "),
		})
	}
	return spans
}

func firstNonSpaceCol(line string) int {
	for i, r := range []rune(line) {
		if !unicode.IsSpace(r) {
			return i
		}
	}
	return 0
}

func moveEditorParagraph(ed *textarea.Model, dir int) {
	val := ed.Value()
	lines := strings.Split(val, "\n")
	spans := collectEditorParagraphs(val)
	if len(spans) == 0 {
		return
	}
	curRow := ed.Line()
	curCol := ed.Column()

	if dir > 0 {
		for _, sp := range spans {
			if sp.startRow > curRow {
				moveTextareaCursor(ed, sp.startRow, firstNonSpaceCol(lines[sp.startRow]))
				return
			}
		}
		last := spans[len(spans)-1]
		moveTextareaCursor(ed, last.endRow, len([]rune(lines[last.endRow])))
		return
	}

	for i := len(spans) - 1; i >= 0; i-- {
		sp := spans[i]
		startCol := firstNonSpaceCol(lines[sp.startRow])
		if curRow > sp.startRow || (curRow == sp.startRow && curCol > startCol) {
			moveTextareaCursor(ed, sp.startRow, startCol)
			return
		}
	}
	moveTextareaCursor(ed, 0, 0)
}

func isWordRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r) || r == '\'' || r == '’' || r == '_'
}

func moveEditorWord(ed *textarea.Model, dir int) bool {
	lines := strings.Split(ed.Value(), "\n")
	if len(lines) == 0 {
		return false
	}
	row := clampIndex(ed.Line(), len(lines))
	col := ed.Column()
	lineRunes := []rune(lines[row])

	if dir < 0 && col <= 0 && row > 0 {
		targetRow := row - 1
		for targetRow > 0 && strings.TrimSpace(lines[targetRow]) == "" {
			targetRow--
		}
		prevRunes := []rune(lines[targetRow])
		pos := len(prevRunes)
		for pos > 0 && !isWordRune(prevRunes[pos-1]) {
			pos--
		}
		for pos > 0 && isWordRune(prevRunes[pos-1]) {
			pos--
		}
		moveTextareaCursor(ed, targetRow, pos)
		return true
	}
	if dir > 0 && col >= len(lineRunes) && row+1 < len(lines) {
		targetRow := row + 1
		for targetRow+1 < len(lines) && strings.TrimSpace(lines[targetRow]) == "" {
			targetRow++
		}
		nextRunes := []rune(lines[targetRow])
		pos := 0
		for pos < len(nextRunes) && unicode.IsSpace(nextRunes[pos]) {
			pos++
		}
		moveTextareaCursor(ed, targetRow, pos)
		return true
	}
	return false
}

func activeEditorParagraph(val string, cursorLine int) (int, string, int) {
	spans := collectEditorParagraphs(val)
	if len(spans) == 0 {
		return 0, "", 0
	}
	for i, sp := range spans {
		if cursorLine <= sp.endRow {
			return i, sp.text, len(spans)
		}
	}
	last := len(spans) - 1
	return last, spans[last].text, len(spans)
}
```

3. Wire `pkg/studio/editor.go`:
   - In `initEditorAndPrompt(w, h, colW int)`, sync `ed.KeyMap` from `m.keys`:
   ```go
	ed.KeyMap.WordBackward = m.keys.EditorWordLeft
	ed.KeyMap.WordForward = m.keys.EditorWordRight
	ed.KeyMap.DeleteWordBackward = m.keys.EditorDeleteWordBack
	ed.KeyMap.DeleteWordForward = m.keys.EditorDeleteWordFwd
   ```
   - In `handleEditorKey(msg tea.KeyPressMsg)`, handle the motion actions BEFORE `default`:
   ```go
	case key.Matches(msg, m.keys.EditorSentenceLeft):
		moveEditorSentence(&m.editor, -1)
		m.confirmEscSingle = false
		m.updateEditorLivePreview()
		return m, nil
	case key.Matches(msg, m.keys.EditorSentenceRight):
		moveEditorSentence(&m.editor, 1)
		m.confirmEscSingle = false
		m.updateEditorLivePreview()
		return m, nil
	case key.Matches(msg, m.keys.EditorParaUp):
		moveEditorParagraph(&m.editor, -1)
		m.confirmEscSingle = false
		m.updateEditorLivePreview()
		return m, nil
	case key.Matches(msg, m.keys.EditorParaDown):
		moveEditorParagraph(&m.editor, 1)
		m.confirmEscSingle = false
		m.updateEditorLivePreview()
		return m, nil
	case key.Matches(msg, m.keys.EditorWordLeft):
		if moveEditorWord(&m.editor, -1) {
			m.confirmEscSingle = false
			m.updateEditorLivePreview()
			return m, nil
		}
	case key.Matches(msg, m.keys.EditorWordRight):
		if moveEditorWord(&m.editor, 1) {
			m.confirmEscSingle = false
			m.updateEditorLivePreview()
			return m, nil
		}
   ```
   *(Note: when `moveEditorWord` returns `false` because cursor is mid-line, fall through to `m.editor.Update(msg)` by putting the word check in a small helper or calling `m.editor.Update(msg)` directly inside the case so Go's non-fallthrough `switch` handles intra-line word jumps via `m.editor.Update(msg)`!)*
   - In `updateEditorLivePreview()`, sync Reference Auto-Sync when in scene rewrite mode:
   ```go
	if isSceneRewriteMode(m.state.EditMode) && m.state.SplitOpen && m.state.RefAutoSync && !m.state.RefManualScroll {
		m.alignRefScrollIfSynced()
	}
   ```
   - In `alignRefScrollIfSynced()` (`pkg/studio/tui.go`), when `isSceneRewriteMode(m.state.EditMode) && !m.state.DraftPaused`, derive `(liveIdx, liveText, liveTotal)` from `activeEditorParagraph(m.editor.Value(), m.editor.Line())`, set `m.state.RefParaIdx = clampIndex(targetIdx, len(baseParas))`, and compute `RefScrollOffset`.
   - In `pkg/studio/render.go` (`renderFooterContent`), update the prose editor right-hand hint to:
     - Single-paragraph edit: `"Alt+←/→: Word  •  Ctrl+←/→: Sent  •  Ctrl+↑/↓: ¶  •  Ctrl+S: Save  •  Esc: Cancel"`
     - Scene rewrite: `"Alt+←/→: Word  •  Ctrl+←/→: Sent  •  Ctrl+↑/↓: ¶  •  Ctrl+S: Save  •  Esc: Pause"`

- [ ] **Step 4: Run tests to verify they pass**

Run: `go test -v -run "TestFindSentenceStarts|TestMoveEditor|TestActiveEditorParagraph|TestLiveEditorParagraph|TestStudioProseEditing" ./pkg/studio`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add pkg/studio/editor_motion.go pkg/studio/editor_motion_test.go pkg/studio/editor.go pkg/studio/render.go pkg/studio/tui.go
git commit -m "feat(studio): add word/sentence/paragraph editor motions and live rewrite ref sync"
```

---

### Task 3: Shared Prose Paragraph Rendering Engine (`pkg/studio/prose.go`)

**Files:**
- Create: `pkg/studio/prose.go`
- Modify: `pkg/studio/render.go:1671-1965`
- Test: `pkg/studio/studio_test.go`

- [ ] **Step 1: Write a unit test locking shared `buildProseParagraphLines` span geometry and styling**

Add a test in `pkg/studio/rewrite_test.go` (or a new `pkg/studio/prose_test.go`) testing `buildProseParagraphLines`:

```go
package studio

import (
	"strings"
	"testing"

	lipgloss "charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/darkliquid/novel/pkg/bible"
	"github.com/darkliquid/novel/pkg/core"
)

func TestBuildProseParagraphLinesParityAndSpans(t *testing.T) {
	t.Parallel()
	pal := newPalette(100, core.StudioThemeConfig{})
	paras := []core.Paragraph{
		{Index: 0, HTML: "<p>Clara checked the <em>brass</em> dial.</p>", PlainText: "Clara checked the brass dial."},
		{Index: 1, HTML: "<p>The <strong>fog</strong> settled quickly over the pier.</p>", PlainText: "The fog settled quickly over the pier."},
	}
	g := &bible.Graph{Notes: map[string]core.Note{
		"char-clara": {ID: "char-clara", Type: core.NoteTypeCharacter, Title: "Clara"},
	}}
	mentions := resolveBaselineMentions(g, nil, paras)

	lines, spans := buildProseParagraphLines(pal, proseBuildOpts{
		Paragraphs:     paras,
		ActiveIdx:      1,
		ProseWidth:     44,
		MentionsByPara: mentions,
	})
	if len(spans) != 2 {
		t.Fatalf("len(spans) = %d, want 2", len(spans))
	}
	if spans[0].ParaIdx != 0 || spans[0].StartLine != 0 || spans[0].EndLine <= spans[0].StartLine {
		t.Fatalf("unexpected span[0]: %+v", spans[0])
	}
	if spans[1].ParaIdx != 1 || spans[1].StartLine != spans[0].EndLine+1 || spans[1].EndLine != len(lines) {
		t.Fatalf("unexpected span[1]: %+v (total lines=%d)", spans[1], len(lines))
	}
	if !strings.Contains(ansi.Strip(lines[spans[1].StartLine]), "▌ ") {
		t.Fatalf("expected active paragraph 1 to have ▌ bar, got %q", ansi.Strip(lines[spans[1].StartLine]))
	}
	if strings.Contains(ansi.Strip(lines[spans[0].StartLine]), "▌ ") {
		t.Fatalf("expected inactive paragraph 0 to omit ▌ bar, got %q", ansi.Strip(lines[spans[0].StartLine]))
	}
	// Inline italic SGR (3) and bold SGR (1) preserved.
	if !strings.Contains(lines[spans[0].StartLine], ";3m") && !strings.Contains(lines[spans[0].StartLine], "\x1b[3;") {
		t.Fatalf("expected italic ANSI SGR in paragraph 0: %q", lines[spans[0].StartLine])
	}

	// Diff mode preserves ▌ bar on active paragraph and strikethrough on removed tokens.
	removedStyle := lipgloss.NewStyle().Foreground(lipgloss.Color(pal.colors.Danger)).Strikethrough(true)
	diffTokens := [][]DiffToken{
		{{Text: "Clara checked the brass dial.", IsWord: true, Kind: DiffKept}},
		{
			{Text: "The ", IsWord: false, Kind: DiffKept},
			{Text: "fog", IsWord: true, Kind: DiffRemoved},
			{Text: " settled.", IsWord: true, Kind: DiffKept},
		},
	}
	diffLines, diffSpans := buildProseParagraphLines(pal, proseBuildOpts{
		Paragraphs:       paras,
		ActiveIdx:        1,
		ProseWidth:       44,
		DiffTokensByPara: diffTokens,
		RemovedStyle:     removedStyle,
	})
	if len(diffSpans) != 2 {
		t.Fatalf("diff len(spans) = %d, want 2", len(diffSpans))
	}
	activeDiffLine := diffLines[diffSpans[1].StartLine]
	if !strings.Contains(ansi.Strip(activeDiffLine), "▌ ") {
		t.Fatalf("expected diff mode active paragraph to keep ▌ bar, got %q", ansi.Strip(activeDiffLine))
	}
	if !strings.Contains(activeDiffLine, ";9m") && !strings.Contains(activeDiffLine, "\x1b[9;") &&
		!strings.Contains(activeDiffLine, ";9;") {
		t.Fatalf("expected strikethrough SGR on removed token in diff mode: %q", activeDiffLine)
	}
}
```

- [ ] **Step 2: Run the test to verify it fails**

Run: `go test -v -run TestBuildProseParagraphLinesParityAndSpans ./pkg/studio`
Expected: FAIL (compile error: undefined `buildProseParagraphLines`, `proseBuildOpts`, `resolveBaselineMentions`).

- [ ] **Step 3: Create `pkg/studio/prose.go` and refactor Manuscript prose builder in `pkg/studio/render.go`**

1. Create `pkg/studio/prose.go`:

```go
package studio

import (
	"strings"

	lipgloss "charm.land/lipgloss/v2"

	"github.com/darkliquid/novel/pkg/bible"
	"github.com/darkliquid/novel/pkg/core"
	"github.com/darkliquid/novel/pkg/linker"
)

// paraLineSpan maps a scene paragraph index to its rendered [StartLine, EndLine) range inside a viewport.
type paraLineSpan struct {
	ParaIdx   int
	StartLine int
	EndLine   int
}

type proseBuildOpts struct {
	Paragraphs       []core.Paragraph
	ActiveIdx        int // < 0 disables active-paragraph highlight
	ProseWidth       int
	MentionsByPara   map[int][]linker.Mention
	HighlightText    string
	DiffTokensByPara [][]DiffToken
	RemovedStyle     lipgloss.Style
}

func resolveBaselineMentions(
	g *bible.Graph,
	gz *linker.Gazetteer,
	paras []core.Paragraph,
) map[int][]linker.Mention {
	if len(paras) == 0 {
		return nil
	}
	if gz == nil {
		if g == nil || len(g.Notes) == 0 {
			return nil
		}
		gz = linker.NewGazetteer(g)
	}
	out := make(map[int][]linker.Mention, len(paras))
	for i, p := range paras {
		if ms := gz.ScanParagraph(p.PlainText, nil); len(ms) > 0 {
			out[i] = ms
			if p.Index != i {
				out[p.Index] = ms
			}
		}
	}
	return out
}

func renderProseParagraphBlock(
	pal studioPalette,
	p core.Paragraph,
	active bool,
	proseWidth int,
	mentions []linker.Mention,
	highlightText string,
	diffTokens []DiffToken,
	removedStyle lipgloss.Style,
) []string {
	gutter := "  "
	proseStyle := pal.prose
	if active {
		gutter = pal.cursorBar.Render("▌ ")
		proseStyle = pal.proseActive
	}
	if len(diffTokens) > 0 {
		wrapped := wrapStyledDiffTokens(diffTokens, proseStyle, removedStyle, "", max(1, proseWidth))
		body := strings.Join(wrapped, "\n")
		block := strings.TrimRight(lipgloss.JoinHorizontal(lipgloss.Top, gutter, body), "\n")
		return strings.Split(block, "\n")
	}
	renderedText := renderStyledParagraphText(pal, proseStyle, p, mentions)
	if highlightText != "" &&
		strings.Contains(strings.ToLower(p.PlainText), strings.ToLower(highlightText)) {
		renderedText = pal.selectedRow.Render("★ ") + renderedText
	}
	body := proseStyle.Width(max(1, proseWidth)).Render(renderedText)
	block := strings.TrimRight(lipgloss.JoinHorizontal(lipgloss.Top, gutter, body), "\n")
	return strings.Split(block, "\n")
}

func buildProseParagraphLines(pal studioPalette, opts proseBuildOpts) ([]string, []paraLineSpan) {
	if len(opts.Paragraphs) == 0 {
		return nil, nil
	}
	var allLines []string
	spans := make([]paraLineSpan, 0, len(opts.Paragraphs))
	for i, p := range opts.Paragraphs {
		var mentions []linker.Mention
		if opts.MentionsByPara != nil {
			if ms, ok := opts.MentionsByPara[i]; ok {
				mentions = ms
			} else {
				mentions = opts.MentionsByPara[p.Index]
			}
		}
		var diffToks []DiffToken
		if i < len(opts.DiffTokensByPara) {
			diffToks = opts.DiffTokensByPara[i]
		}
		start := len(allLines)
		pLines := renderProseParagraphBlock(
			pal, p, i == opts.ActiveIdx, opts.ProseWidth,
			mentions, opts.HighlightText, diffToks, opts.RemovedStyle,
		)
		allLines = append(allLines, pLines...)
		spans = append(spans, paraLineSpan{
			ParaIdx:   i,
			StartLine: start,
			EndLine:   len(allLines),
		})
		if i < len(opts.Paragraphs)-1 {
			allLines = append(allLines, "")
		}
	}
	return allLines, spans
}
```

2. Update `pkg/studio/render.go`:
   - In `renderManuscriptPara`, delegate the prose block lines to `renderProseParagraphBlock(pal, p, active, proseWidth, mentions, highlight, nil, lipgloss.Style{})`, then append inline tags/comments/attribution when `!sideAnnotations`.
   - Update `buildManuscriptProseLines` to also return `[]paraLineSpan` (recording exact `StartLine` and `EndLine` for every paragraph including any inline/side annotations), and update `buildManuscriptViewportWithLayout` / `buildManuscriptViewport` / `splitRightLayout` to carry `spans []paraLineSpan` for Task 5 mouse hit-testing.

- [ ] **Step 4: Run tests to verify `prose_test.go` and all existing Manuscript tests pass**

Run: `go test -v -run "TestBuildProseParagraphLinesParityAndSpans|TestWideTerminal|TestStudio" ./pkg/studio`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add pkg/studio/prose.go pkg/studio/prose_test.go pkg/studio/render.go
git commit -m "refactor(studio): extract shared prose paragraph renderer with line spans"
```

---

### Task 4: Reference `1·Prose` Visual Parity & Left-Pane Paragraph Navigation

**Files:**
- Modify: `pkg/studio/rewrite.go:111-125`, `pkg/studio/rewrite.go:327-392`, `pkg/studio/rewrite.go:752-796`
- Modify: `pkg/studio/render.go:489-517`
- Modify: `pkg/studio/tui.go:61-90`, `pkg/studio/tui.go:2347-2563`
- Test: `pkg/studio/rewrite_test.go`, `pkg/studio/studio_test.go`

- [ ] **Step 1: Write failing tests for Reference `1·Prose` parity, centered scroll, and Left-pane paragraph controls**

Add a new test to `pkg/studio/rewrite_test.go` and update the two `¶1` assertions in `rewrite_test.go` (`:509` and `:885`):

```go
func TestReferenceProseVisualParityAndParagraphStepping(t *testing.T) {
	t.Parallel()
	proj := initRewriteTestProject(t)
	ch1 := proj.Manifest.ChapterOrder[0]
	paras := []string{
		"Clara inspected the *brass* clockwork at dawn.",
		"Fog curled around the iron railings.",
		"The harbor bell tolled twice.",
		"A courier hurried across the wet cobblestones.",
		"She locked the workshop door behind her.",
		"Cold salt air stung her cheeks.",
		"Footsteps echoed from the eastern alley.",
		"Julian waited beneath the gas lamp.",
	}
	baseParas := make([]core.Paragraph, len(paras))
	for i, txt := range paras {
		htmlTxt := "<p>" + strings.ReplaceAll(strings.ReplaceAll(txt, "*brass*", "<em>brass</em>"), "\n", "") + "</p>"
		plainTxt := strings.ReplaceAll(txt, "*", "")
		baseParas[i] = core.Paragraph{Index: i, HTML: htmlTxt, PlainText: plainTxt}
	}
	sc := core.Scene{
		ID: ch1 + "#s1", ChapterID: ch1, ChapterNum: 1, SceneInChap: 1, GlobalNum: 1,
		Title: "Dawn", Paragraphs: baseParas,
		PlainText: joinParagraphsPlain(baseParas),
		HTML:      joinParagraphsHTML(baseParas),
	}
	if _, err := proj.SaveChapter(ch1, []core.Scene{sc}); err != nil {
		t.Fatal(err)
	}
	g, _ := bible.LoadGraph(proj)
	if _, err := bible.UpsertNote(proj, g, core.Note{
		Type: core.NoteTypeCharacter, Title: "Clara", Body: "Clockmaker.",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := snapshot.CreateSnapshot(proj, "draft1"); err != nil {
		t.Fatal(err)
	}

	snap, err := BuildDataSnapshot(proj, false)
	if err != nil {
		t.Fatal(err)
	}
	m := NewModel(snap, Options{
		View:    ViewManuscript,
		Width:   130,
		Height:  24,
		Compare: "auto",
		Layers:  DefaultLayers(),
	})

	// 1. Rendered 1·Prose omits inline "¶1 " prefix and renders "▌ " on active RefParaIdx.
	frame := RenderFrame(snap, m.State())
	leftW, _, ok := SplitRewriteWidths(130)
	if !ok {
		t.Fatal("expected split layout active at width 130")
	}
	plain := ansi.Strip(frame)
	var leftLines []string
	for line := range strings.SplitSeq(plain, "\n") {
		runes := []rune(line)
		if len(runes) >= leftW {
			leftLines = append(leftLines, string(runes[:leftW]))
		}
	}
	leftPlain := strings.Join(leftLines, "\n")
	if strings.Contains(leftPlain, "¶1 ") {
		t.Fatalf("expected Reference 1·Prose to omit legacy inline ¶1 prefix:\n%s", leftPlain)
	}
	if !strings.Contains(leftPlain, "▌ Clara inspected") {
		t.Fatalf("expected active paragraph 0 to display ▌ highlight in Reference 1·Prose:\n%s", leftPlain)
	}

	// 2. Focus Left pane -> j/k step RefParaIdx, $/G jumps to end, 0/g jumps to start, Ctrl+J fine-scrolls.
	m.Update(tea.KeyPressMsg{Code: 'h', Mod: tea.ModCtrl})
	if m.State().FocusPane != PaneLeft {
		t.Fatalf("expected PaneLeft focused")
	}
	m.Update(tea.KeyPressMsg{Code: 'j', Text: "j"})
	if m.State().RefParaIdx != 1 || !m.State().RefManualScroll {
		t.Fatalf("after j in Left pane: RefParaIdx=%d RefManualScroll=%v, want (1, true)",
			m.State().RefParaIdx, m.State().RefManualScroll)
	}
	m.Update(tea.KeyPressMsg{Code: 'G', Text: "G"})
	if m.State().RefParaIdx != len(paras)-1 {
		t.Fatalf("after G in Left pane: RefParaIdx=%d, want %d", m.State().RefParaIdx, len(paras)-1)
	}
	m.Update(tea.KeyPressMsg{Code: '0', Text: "0"})
	if m.State().RefParaIdx != 0 {
		t.Fatalf("after 0 in Left pane: RefParaIdx=%d, want 0", m.State().RefParaIdx)
	}
	offBefore := m.State().RefScrollOffset
	m.Update(tea.KeyPressMsg{Code: 'j', Mod: tea.ModCtrl})
	if m.State().RefParaIdx != 0 || m.State().RefScrollOffset <= offBefore {
		t.Fatalf("expected Ctrl+J to line-scroll without moving RefParaIdx, got para=%d off=%d (was %d)",
			m.State().RefParaIdx, m.State().RefScrollOffset, offBefore)
	}

	// 3. Pressing 'y' re-engages Auto-Sync and aligns RefParaIdx to right-pane ParaIdx.
	m.Update(tea.KeyPressMsg{Code: 'l', Mod: tea.ModCtrl})
	for range 4 {
		m.Update(tea.KeyPressMsg{Code: 'j', Text: "j"})
	}
	m.Update(tea.KeyPressMsg{Code: 'h', Mod: tea.ModCtrl})
	m.Update(tea.KeyPressMsg{Code: 'y', Text: "y"})
	if m.State().RefManualScroll || m.State().RefParaIdx != 4 {
		t.Fatalf("expected y to re-sync RefParaIdx=4, got para=%d manual=%v",
			m.State().RefParaIdx, m.State().RefManualScroll)
	}
}
```

- [ ] **Step 2: Run the test to verify it fails**

Run: `go test -v -run TestReferenceProseVisualParityAndParagraphStepping ./pkg/studio`
Expected: FAIL (`¶1 ` still present, `▌ Clara inspected` missing, `j` scrolls lines instead of incrementing `RefParaIdx`).

- [ ] **Step 3: Implement Reference `1·Prose` parity in `rewrite.go`, `render.go`, and `tui.go`**

1. In `pkg/studio/rewrite.go`:
   - Add `ParaIdx int`, `ColumnWidth int`, `Layers []DisplayLayer`, `MentionsByPara map[int][]linker.Mention` to `RefPaneRenderOpts`.
   - Change `renderReferencePane` signature to return `(string, int, int, []paraLineSpan)` (4th return is `[]paraLineSpan`).
   - For `RefTabProse`:
     - Compute `colW := resolveColumnWidth(width, opts.ColumnWidth)` and `proseWidth := max(minProseWidth-proseGutterWidth-scrollbarGutter, colW-proseGutterWidth-scrollbarGutter)`.
     - Call `renderRefProseLines(pal, opts, diffRes, proseWidth)` which delegates to `buildProseParagraphLines` (passing `ActiveIdx: clampIndex(opts.ParaIdx, len(paras))`, `MentionsByPara: opts.MentionsByPara`, and `DiffTokensByPara` + `RemovedStyle` when `opts.DiffEnabled`).
     - Compute `maxAvail := max(1, height-refPaneHeaderLines)`. When `len(bodyLines) > maxAvail && maxAvail > 1`, reserve 1 line for the overflow scroll footer (`availLines = maxAvail - 1`).
     - Create `viewport.New(viewport.WithWidth(colW), viewport.WithHeight(availLines))`, set `SoftWrap = false`, `FillHeight = true`, `SetContentLines(bodyLines)`, `SetYOffset(clampRange(opts.ScrollOffset, 0, max(0, len(bodyLines)-availLines)))`.
     - Attach right-edge scrollbar (`attachViewportScrollbar(pal, vp.View(), colW, len(bodyLines), vp.YOffset(), availLines, activePara, len(paras))`), center horizontally with `centerColumnBlock(..., colW, width)`, append centered `── ¶ X/Y  •  lines A-B of C (N%) ──` when overflowing, and normalize to exact `(width, height-refPaneHeaderLines)` via `normalizeBlockGeometry` on the canvas surface (NO `paintBlockSurface(..., pal.colors.BgPanel, width)`!).
   - For `RefTabFeedback` and `RefTabContext`: keep existing `BgPanel` painting unchanged.
2. In `pkg/studio/render.go`:
   - In `refOptsFromState`, populate `ParaIdx: st.RefParaIdx`, `ColumnWidth: st.ColumnWidth`, `Layers: st.Layers`, and `MentionsByPara` (when `HasLayer(st.Layers, LayerEntities) && resolved.HasScene`, resolve mentions via `resolveBaselineMentions(snap.Graph, nil, resolved.Scene.Paragraphs)` — and in `Model` methods pass a cached mention map so interactive ticks don't re-scan!).
3. In `pkg/studio/tui.go`:
   - Add `baselineGazetteer *linker.Gazetteer` and `baselineMentionsCache map[string]map[int][]linker.Mention` to `Model` (cleared alongside `snapCache` on disk reloads).
   - Add helper `m.refOpts(focused bool) RefPaneRenderOpts` that attaches cached baseline mentions when `HasLayer(m.state.Layers, LayerEntities)`.
   - Update `alignRefScrollIfSynced()`:
     - Determine `(liveIdx, liveText, liveTotal)` from `activeEditorParagraph(m.editor.Value(), m.editor.Line())` when `isSceneRewriteMode(m.state.EditMode) && !m.state.DraftPaused`, otherwise from `sv.Scene.Paragraphs[m.state.ParaIdx]`.
     - Set `m.state.RefParaIdx = clampIndex(AlignParagraph(baseTexts, liveText, liveIdx, liveTotal), len(baseParas))`.
     - Call `renderReferencePane` and set `m.state.RefScrollOffset = centeredManuscriptOffset(span.StartLine, span.EndLine, availLines, totalLines)`.
   - Add `m.centerRefParaInView()` helper to vertically center `m.state.RefParaIdx` via `centeredManuscriptOffset`.
   - Update `handleRefPaneLocalKey` / `handleRefPaneScrollKey`:
     - In `RefTabProse` when `m.state.RefResolved.HasScene && len(m.state.RefResolved.Scene.Paragraphs) > 0`:
       - `j`/`down`: `stepRefPara(1)`
       - `k`/`up`: `stepRefPara(-1)`
       - `ctrl+d`/`pgdown`: `stepRefPara(pageJumpCount)`
       - `ctrl+u`/`pgup`: `stepRefPara(-pageJumpCount)`
       - `0`/`home`/`g`: set `RefParaIdx = 0`, `RefManualScroll = true`, `centerRefParaInView()`
       - `$`/`end`/`G`: set `RefParaIdx = last`, `RefManualScroll = true`, `centerRefParaInView()`
       - `ctrl+j`/`alt+down`: `scrollRefPane(1)` (fine 1-line scroll without moving `RefParaIdx`)
       - `ctrl+k`/`alt+up`: `scrollRefPane(-1)`
     - In Bridge Context (`!HasScene`), fall back to line scrolling cleanly.
4. Update the two legacy `"¶1"` assertions in `pkg/studio/rewrite_test.go` (`:509`, `:885`) and `assertPaneGeometry` (`gotAvail` allows `wantH - refPaneHeaderLines` or `wantH - refPaneHeaderLines - 1` when overflowing).

- [ ] **Step 4: Run tests to verify all Reference & Studio tests pass**

Run: `go test -v -run "TestReference|TestSplit|TestDualPane|TestSceneRewrite" ./pkg/studio`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add pkg/studio/rewrite.go pkg/studio/render.go pkg/studio/tui.go pkg/studio/rewrite_test.go
git commit -m "feat(studio): match Reference prose rendering and paragraph stepping to Manuscript view"
```

---

### Task 5: Modal `Enter`-to-Edit, `K`/`Space v e` Inspect, `Tab` Switching & Click-to-Select Paragraph

**Files:**
- Modify: `pkg/studio/tui.go:680-797`, `pkg/studio/tui.go:912-944`, `pkg/studio/tui.go:1071-1231`, `pkg/studio/tui.go:1676-1731`, `pkg/studio/tui.go:1989-2015`, `pkg/studio/tui.go:2487-2520`
- Modify: `pkg/studio/mouse.go:219-253`, `pkg/studio/mouse.go:731-816`
- Modify: `pkg/studio/render.go:694-716`, `pkg/studio/render.go:953-1053`, `pkg/studio/render.go:2217-2237`
- Test: `pkg/studio/whichkey_test.go`, `pkg/studio/rewrite_test.go`

- [ ] **Step 1: Write failing tests for `Enter`, `K`/`Space v e`/`:inspect`, `Tab`/`Shift+Tab`, and mouse paragraph clicks**

Add `TestModalEnterEditsKInspectsAndTabSwitchesPaneOrView` to `pkg/studio/whichkey_test.go` (`package studio`) and `TestMouseLeftClickSelectsParagraphWithoutScrollJump` to `pkg/studio/rewrite_test.go` (`package studio`):

```go
func TestModalEnterEditsKInspectsAndTabSwitchesPaneOrView(t *testing.T) {
	t.Parallel()
	proj := initRewriteTestProject(t)
	ch1 := proj.Manifest.ChapterOrder[0]
	if _, err := proj.SaveChapter(ch1, []core.Scene{
		makeTestScene(ch1, 1, 1, "Arrival", []string{
			"Clara stood beneath the brass clock.",
			"Rain tapped the slate roof.",
		}),
	}); err != nil {
		t.Fatal(err)
	}
	g, _ := bible.LoadGraph(proj)
	if _, err := bible.UpsertNote(proj, g, core.Note{
		Type: core.NoteTypeCharacter, Title: "Clara", Body: "Clockmaker.",
	}); err != nil {
		t.Fatal(err)
	}
	snap, err := BuildDataSnapshot(proj, false)
	if err != nil {
		t.Fatal(err)
	}

	m := NewModel(snap, Options{View: ViewManuscript, Width: 130, Height: 36})

	// 1. Enter in modal Manuscript enters EditParagraph (ModeInsert).
	m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if m.State().EditMode != EditParagraph || m.State().Mode != ModeInsert {
		t.Fatalf("expected Enter in modal Manuscript to enter EditParagraph, got edit=%v mode=%v",
			m.State().EditMode, m.State().Mode)
	}
	m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})

	// 2. K inspects Clara in Story Bible; on para 1 (no entity) shows status banner.
	m.Update(tea.KeyPressMsg{Code: 'K', Text: "K"})
	if m.State().View != ViewBible || snap.Notes[m.State().NoteIdx].Title != "Clara" {
		t.Fatalf("expected K to inspect Clara in Bible, got view=%s note=%d", m.State().View, m.State().NoteIdx)
	}
	m.switchView(ViewManuscript)
	m.Update(tea.KeyPressMsg{Code: 'j', Text: "j"})
	m.Update(tea.KeyPressMsg{Code: 'K', Text: "K"})
	if m.State().View != ViewManuscript || !strings.Contains(m.State().StatusBanner, "no entities") {
		t.Fatalf("expected K on entity-less para to stay in Manuscript with banner, got view=%s banner=%q",
			m.State().View, m.State().StatusBanner)
	}

	// 3. Space v e and :inspect work identically.
	m.Update(tea.KeyPressMsg{Code: 'k', Text: "k"})
	m.Update(tea.KeyPressMsg{Code: tea.KeySpace, Text: " "})
	m.Update(tea.KeyPressMsg{Code: 'v', Text: "v"})
	m.Update(tea.KeyPressMsg{Code: 'e', Text: "e"})
	if m.State().View != ViewBible {
		t.Fatalf("expected Space v e to open Bible entity, got view=%s", m.State().View)
	}
	m.switchView(ViewManuscript)
	if !m.ExecuteJump(":inspect") || m.State().View != ViewBible {
		t.Fatalf("expected :inspect to open Bible entity, got view=%s", m.State().View)
	}

	// 4. Tab cycles views when Split is closed.
	m.switchView(ViewManuscript)
	m.Update(tea.KeyPressMsg{Code: tea.KeyTab})
	if m.State().View != ViewBible {
		t.Fatalf("expected Tab outside split to cycle to ViewBible, got %s", m.State().View)
	}
	m.Update(tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift})
	if m.State().View != ViewManuscript {
		t.Fatalf("expected Shift+Tab outside split to cycle back to ViewManuscript, got %s", m.State().View)
	}

	// 5. Tab flips FocusPane when Split is open; Enter in Left Reference pane does NOT start editing.
	m.openSplitPane()
	if m.State().FocusPane != PaneRight {
		t.Fatalf("expected PaneRight initially in split")
	}
	m.Update(tea.KeyPressMsg{Code: tea.KeyTab})
	if m.State().View != ViewManuscript || m.State().FocusPane != PaneLeft {
		t.Fatalf("expected Tab in split to flip to PaneLeft, got view=%s focus=%v",
			m.State().View, m.State().FocusPane)
	}
	m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if m.State().EditMode != EditNone {
		t.Fatalf("expected Enter in Left Reference pane to be a no-op, got edit=%v", m.State().EditMode)
	}
	m.Update(tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift})
	if m.State().FocusPane != PaneRight {
		t.Fatalf("expected Shift+Tab in split to flip back to PaneRight, got focus=%v", m.State().FocusPane)
	}
}

func TestMouseLeftClickSelectsParagraphWithoutScrollJump(t *testing.T) {
	t.Parallel()
	proj := initRewriteTestProject(t)
	ch1 := proj.Manifest.ChapterOrder[0]
	paras := make([]string, 18)
	for i := range paras {
		paras[i] = fmt.Sprintf("Paragraph number %d with distinct prose.", i+1)
	}
	if _, err := proj.SaveChapter(ch1, []core.Scene{
		makeTestScene(ch1, 1, 1, "Long Scene", paras),
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := snapshot.CreateSnapshot(proj, "draft1"); err != nil {
		t.Fatal(err)
	}
	snap, err := BuildDataSnapshot(proj, false)
	if err != nil {
		t.Fatal(err)
	}

	// Single-pane Manuscript click selects target paragraph without altering ScrollOffset.
	m := NewModel(snap, Options{View: ViewManuscript, Width: 120, Height: 30})
	m.scrollLine(4)
	savedOff := m.State().ScrollOffset
	pal, width, colWidth, innerHeight, topChrome, _ := computeInnerHeight(snap, m.State())
	_, headerLines := renderManuscriptHeader(pal, snap.Scenes[0], m.State(), colWidth)
	bodyY := countLines(topChrome)
	// Click on the 3rd visible prose row inside the viewport (bodyY + headerLines + 2).
	clickY := bodyY + headerLines + 2
	m.Update(tea.MouseClickMsg{X: width / 2, Y: clickY, Button: tea.MouseLeft})
	if m.State().ParaIdx == 0 {
		t.Fatalf("expected left-click on scrolled prose row to change ParaIdx from 0")
	}
	if m.State().ScrollOffset != savedOff {
		t.Fatalf("expected left-click on visible paragraph not to jump scroll offset (got %d, want %d)",
			m.State().ScrollOffset, savedOff)
	}

	// Split Reference 1·Prose click focuses PaneLeft and selects clicked baseline paragraph without scroll jump.
	m.openSplitPane()
	m.scrollRefPane(2)
	refOff := m.State().RefScrollOffset
	_, _, _, _, topChromeSplit, _ := computeInnerHeight(snap, m.State())
	refBodyY := countLines(topChromeSplit)
	m.Update(tea.MouseClickMsg{X: 10, Y: refBodyY + refPaneHeaderLines + 2, Button: tea.MouseLeft})
	if m.State().FocusPane != PaneLeft || m.State().RefParaIdx == 0 {
		t.Fatalf("expected click in Reference 1·Prose to focus PaneLeft and select para > 0, got focus=%v refPara=%d",
			m.State().FocusPane, m.State().RefParaIdx)
	}
	if m.State().RefScrollOffset != refOff {
		t.Fatalf("expected click in Reference 1·Prose not to jump RefScrollOffset (got %d, want %d)",
			m.State().RefScrollOffset, refOff)
	}
}
```

- [ ] **Step 2: Run the tests to verify they fail**

Run: `go test -v -run "TestModalEnterEditsKInspectsAndTabSwitchesPaneOrView|TestMouseLeftClickSelectsParagraphWithoutScrollJump" ./pkg/studio`
Expected: FAIL.

- [ ] **Step 3: Wire `Enter`, `K`/`Space v e`/`:inspect`, `Tab`/`Shift+Tab`, UI hints, and mouse paragraph clicks**

1. In `pkg/studio/tui.go`:
   - In `handleRefPaneLocalKey`: swallow `key.Matches(msg, m.keys.OpenSelection)` on `RefTabProse` (return `true` as a safe no-op so pressing `Enter` in Left Reference pane never edits the right pane) AND allow `TogglePaneFocus` (`Tab`/`Shift+Tab`) to pass through to `handleNormalKey` (i.e. do not consume `tab` in `handleRefPaneLocalKey`).
   - In `handleOverlayOrActionKey`:
     - Handle `key.Matches(msg, m.keys.TogglePaneFocus)` when `m.state.View == ViewManuscript && isSplitLayoutActive(m.state, m.state.Width)` -> `m.executeActionID(actionTogglePaneFocus)`.
     - Handle `key.Matches(msg, m.keys.OpenSelection)` -> `m.executeActionID(actionOpenSelection)`.
   - In `executeRewriteAction`:
     - Add `case actionTogglePaneFocus`:
       ```go
       if isSplitLayoutActive(m.state, m.state.Width) {
           if m.state.FocusPane == PaneLeft {
               m.state.FocusPane = PaneRight
           } else {
               m.state.FocusPane = PaneLeft
           }
       }
       ```
   - In `executePromptOrEditAction`:
     - Add `case actionOpenSelection`:
       - If `m.state.View == ViewManuscript && effectiveKeymapPreset(m.state) == KeymapPresetModal`:
         - If `m.isRefPaneFocused()`: return `nil, true` (safe no-op).
         - Otherwise return `m.beginManuscriptEdit(EditParagraph), true`.
       - Otherwise call `m.activateCurrentItem(true)`, `m.keepManuscriptCursorVisible()`, `m.broadcastFocus()`, return `nil, true`.
   - In `executeNavOrReviewAction`:
     - `case actionInspect`: call `m.inspectActiveParagraphEntity()`, which inspects `m.snap.EntitiesInParagraph(m.state.SceneIdx, m.state.ParaIdx)` (switching to `ViewBible` on the first entity) and sets `m.state.StatusBanner = "no entities in active paragraph"` if none exist.
   - In `colonCommandActionID`: add `case "inspect": return actionInspect, true`.
   - In `handleNavOrToggleKey`: `key.Matches(msg, m.keys.Inspect)` calls `m.inspectActiveParagraphEntity()`.
2. In `pkg/studio/mouse.go`:
   - Change `handleBodyClick` return signature to `(handled bool, preserveScroll bool, cmd tea.Cmd)` (or have `handleMouseClick` check `!m.state.ManualScroll` before calling `m.keepManuscriptCursorVisible()`, which is even cleaner: if `handleBodyClick` set `m.state.ManualScroll = true` on a direct prose click, `handleMouseClick` leaves `ScrollOffset` untouched!).
   - In `handleManuscriptClick`:
     - When `!isSplitLayoutActive` and not clicking inside open Spine rail and `!isShowingManuscriptDraft(m.state)`:
       - Compute the Manuscript header height and viewport `(vp, _, availLines, spans)` via `buildManuscriptViewportWithSpans(...)`.
       - Check `proseRelY := relY - headerLines`; if `proseRelY >= 0 && proseRelY < availLines`, look up `lineIdx := vp.YOffset() + proseRelY` in `spans`.
       - If matched, set `m.state.ParaIdx = span.ParaIdx`, `m.state.ManualScroll = true`, `m.state.ScrollOffset = vp.YOffset()`, and return `true, nil`.
   - In `handleSplitManuscriptClick`:
     - When clicking right pane (`x >= leftW + splitGutterWidth`) and `!isShowingManuscriptDraft(m.state)`:
       - Set `m.state.FocusPane = PaneRight`.
       - Build split right layout (`buildSplitManuscriptViewport`), compute `proseRelY := (relY - 1) - headerLines` (subtracting 1 for `◉ LIVE` bar), look up `lineIdx := lay.vp.YOffset() + proseRelY` in `lay.spans`.
       - If matched, set `m.state.ParaIdx = span.ParaIdx`, `m.state.ManualScroll = true`, `m.state.ScrollOffset = lay.vp.YOffset()`, call `m.alignRefScrollIfSynced()`.
   - In `handleReferenceBodyClick`:
     - When `m.state.RefTab == RefTabProse && relY >= refPaneHeaderLines && m.state.RefResolved.HasScene`:
       - Call `renderReferencePane` to obtain `(availLines, spans)` and map `lineIdx := clampRange(m.state.RefScrollOffset, 0, max(0, totalLines-availLines)) + (relY - refPaneHeaderLines)` onto `spans`.
       - If matched, set `m.state.RefParaIdx = span.ParaIdx` and `m.state.RefManualScroll = true` without modifying `RefScrollOffset`.
3. In `pkg/studio/render.go`:
   - Update `renderEntityDrawer` to show `"Entities in active paragraph (press " + km.DisplayShortcut(actionInspect) + " or Space v e to inspect):"` in modal mode.
   - Update `subBarNavHint` to `"j/k:¶  [/]:Sc  {/}:Ch  Enter/i:Edit  K:Inspect  Tab:View  Space:Menus  Ctrl+P:Palette"` (switching `Tab:View` to `Tab:Pane` when `isSplitLayoutActive(st, st.Width)`).
   - Update `emptyScenePrompt` to `"  (empty scene — press Enter, 'i', or 'o' to start drafting)"` in modal mode.
   - Update `renderOnboardingTipBar` and `renderModalCheatsheet` to show `Enter/i` for edit, `K` for inspect, and `Tab` for pane/view.

- [ ] **Step 4: Run the full `pkg/studio` test suite**

Run: `go test -v ./pkg/studio`
Expected: PASS (all existing and new studio tests green).

- [ ] **Step 5: Commit**

```bash
git add pkg/studio/tui.go pkg/studio/mouse.go pkg/studio/render.go pkg/studio/whichkey_test.go pkg/studio/rewrite_test.go
git commit -m "feat(studio): enter to edit, K/Space v e inspect, tab pane/view switch, and click-to-select paragraph"
```

---

### Task 6: Documentation, Visual `--once` Verification & Full Project Gate

**Files:**
- Modify: `docs/STUDIO.md`

- [ ] **Step 1: Update `docs/STUDIO.md`**

Update the relevant tables and sections in `docs/STUDIO.md`:
- `NORMAL` keymap table:
  - `Enter` / `i`: Edit active paragraph (or resume paused rewrite) in Manuscript; in Bible/Outline/Search/Stats, `Enter` follows link / opens scene / opens hit / opens chapter while `i` opens edit forms.
  - `K` (and `Space v e` / `:inspect`): Inspect active paragraph's entity in Story Bible.
  - `Tab` / `Shift+Tab`: Flip Left/Right focus when Dual-Pane Split is active; cycle views when Split is closed.
- `Space v` Which-Key row: add `e` Inspect Entity in Paragraph.
- `INSERT` shortcuts section: document `Alt+←/→` (`Alt+b`/`Alt+f`) word jump, `Ctrl+←/→` sentence jump, `Ctrl+↑/↓` paragraph jump, `Alt+Backspace`/`Ctrl+Backspace`/`Ctrl+W` and `Alt+Delete`/`Ctrl+Delete`/`Alt+d` word delete, and note `Ctrl+B` bold / `Ctrl+T` or `Alt+I` italic.
- Reference Pane section: document visual parity with Manuscript (`▌ ` active-paragraph bar, inline bold/italic & entity highlights, centered scroll, `j`/`k`/`↑`/`↓` paragraph stepping, `0`/`$`/`g`/`G` paragraph edges, `Ctrl+J`/`Ctrl+K` line scroll, and left-click paragraph selection).

- [ ] **Step 2: Run visual `--once` verification across terminal sizes**

Build and inspect rendered frames at standard and wide sizes (using `test-novel` or a temporary project):

```bash
mise run build
./novel -p ./test-novel studio manuscript --once --width 120 --height 36
./novel -p ./test-novel studio manuscript --compare auto --once --width 130 --height 36
./novel -p ./test-novel studio manuscript --compare auto --diff --once --width 200 --height 40
./novel -p ./test-novel studio reference --compare auto --once --width 100 --height 32
```

Verify visually:
- Left Reference `1·Prose` has no `¶N ` prefixes, displays `"▌ "` on the active/aligned paragraph, uses the clean canvas surface matching the right Manuscript pane, and preserves `"▌ "` with strikethrough when `--diff` is active.
- Footer & top sub-bar hints show `Enter/i:Edit`, `K:Inspect`, `Tab:Pane`/`Tab:View`.

- [ ] **Step 3: Run full project quality gate (`mise run check`)**

Run: `mise run check`
Expected: PASS — `golangci-lint`, `govulncheck`, `go test ./...`, and pure-Go `racedetector test -short ./...` (`CGO_ENABLED=0`) all exit 0 with zero warnings.

- [ ] **Step 4: Commit documentation**

```bash
git add docs/STUDIO.md
git commit -m "docs(studio): document editor motions, reference prose parity, and updated modal defaults"
```
