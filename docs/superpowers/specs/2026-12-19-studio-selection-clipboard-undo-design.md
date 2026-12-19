# `novel studio` Selection, Copy/Paste, Mouse Drag & Undo/Redo Design

**Date:** 2026-12-19  
**Status:** Approved Design  
**Scope:** Sub-project 1 of 3 — Clipboard bridge, `INSERT` character selection & mouse click/drag, `VISUAL` (`V`) & `NORMAL` paragraph copy/cut/paste, column-aware read-only mouse drag-to-copy, and `INSERT` + `NORMAL` Undo/Redo in `novel studio`.

---

## Writing Experience 3-Part Roadmap

Improving day-to-day writing ergonomics in `novel` is decomposed into three focused, independently shippable sub-projects:

1. **Sub-project 1 (this spec):** Select, copy, paste (keyboard + mouse), and Undo/Redo in `novel studio`.
2. **Sub-project 2 (follow-on):** Blank-slate drafting, continuous prose editing flow, NEO-style inline scene/chapter breaks (`\n\n\n` / `***` and `\n\n\n\n` / `# Heading`), and in-place `New Chapter` / `New Scene` actions.
3. **Sub-project 3 (follow-on):** First-class Front & Back Matter / Paratext (`foreword`, `epigraph`, `dedication`, `afterword`, etc.) across `book.json`/storage, Studio, narrative analytics/lint exclusion, and EPUB 3 / Markdown export.

---

## 1. Overview, Root Causes & Goals

Interactive drafting and revision in `novel studio` currently suffers from five concrete clipboard and selection gaps:

1. **Broken paste across editor and prompts:** In `Model.Update` (`pkg/studio/tui.go:351-363`), non-`KeyPressMsg` events—including terminal bracketed paste (`tea.PasteMsg`) and internal `textarea.Paste()`/`textinput.Paste()` messages—fall into `default:` and are only forwarded to `paletteInput` and `huh` forms, silently dropping paste inside `m.editor`, `m.promptInput`, `m.searchInput`, `m.jumpInput`, and `m.bibleFilterInput`.
2. **Silent 99-line editor truncation:** `initEditorAndPrompt` (`pkg/studio/editor.go:76`) inherits `bubbles/v2/textarea`'s default `MaxHeight = 99` logical lines, silently blocking large pastes and long scene rewrites (>49 blank-line-separated paragraphs).
3. **No `INSERT`-mode text selection, mouse cursor placement, or editor undo/redo:** `bubbles/v2/textarea` has no built-in `Shift+motion` selection, `Ctrl+A` select all (`Ctrl+A` currently moves to line start), `Ctrl+C`/`Ctrl+X` copy/cut, click-to-place cursor / drag-to-select, or `Ctrl+Z`/`Ctrl+Y` undo/redo.
4. **Mouse capture blocks clean terminal selection:** `Model.View` enables `tea.MouseModeCellMotion` (`pkg/studio/tui.go:368`) for clicks and wheel scrolling, so plain mouse dragging does nothing; bypassing with terminal `Shift+drag` copies `"▌ "` gutters, right-margin comments/tags, `┃`/`│` scrollbars, and adjacent split panes.
5. **No `NORMAL` / `VISUAL` paragraph clipboard or undo operations:** Reading/reorganizing prose in `NORMAL` mode offers no paragraph-range selection (`V`), yank (`y`/`Y`), cut (`d`/`x`), paste (`p`/`P`), or reversible manuscript undo/redo (`u`/`Ctrl+R`).

### Goals
- Fix paste everywhere (`tea.PasteMsg` bracketed paste, `Ctrl+V`, and middle-click in `INSERT`; `p`/`P` and bracketed paste in `NORMAL` Manuscript) and remove the 99-line `textarea` cap (`MaxHeight = 0`).
- Provide a pure-Go (`CGO_ENABLED=0`), test-injectable clipboard bridge syncing to an in-memory Studio register, the OS clipboard (`github.com/atotto/clipboard`), and OSC 52 (`tea.SetClipboard`) for SSH/`tmux`/`herdr`/`zellij`.
- Add standard modern selection, clipboard, mouse click/drag, and word-coalesced Undo/Redo (`Ctrl+Z` / `Ctrl+Y` / `Ctrl+Shift+Z`) inside the `INSERT` prose editor while keeping `bubbles/v2/textarea` as the backing widget.
- Add `VISUAL` paragraph-range mode (`V` -> `ModeVisual`, keeping `v` as Quick Review), direct `NORMAL` copy/cut/paste (`y`/`Y`/`d`/`x`/`p`/`P`), clean Markdown serialization (`*italic*`/`**bold**`, zero raw HTML), and disk-backed `NORMAL` Undo/Redo (`u`/`Ctrl+R`) with chapter locking, hash conflict protection, and 2D human attribution.
- Add column-aware in-app mouse drag selection across read-only prose surfaces (Manuscript, Reference `1·Prose`, Story Bible dossier) that highlights strictly inside the active text column and auto-copies clean text on release without breaking single-click navigation.

### Non-Goals
- Replacing `bubbles/v2/textarea` with a bespoke text-buffer/wrapping widget (`AGENTS.md` buy-over-build rule).
- Breaking `--keymap classic` defaults (Classic retains `p`/`P` for `prev_scene`/`prev_chapter`, `E` for edit, and `v` for review; clipboard actions remain available via `<leader>` / `Ctrl+P` / `:commands`).
- Blank-slate drafting / inline scene-chapter breaks (Sub-project 2) or Front/Back Matter paratext (Sub-project 3).

---

## 2. Architecture & Component Boundaries

All implementation remains pure-Go (`CGO_ENABLED=0`), builds on Charm v2 (`bubbletea/v2`, `bubbles/v2`, `lipgloss/v2`), avoids mutable package globals or `init()` under `pkg/`, and adheres to `.golangci.yml` complexity and line-length limits (`funlen <= 120 / 65`, `gocognit <= 25`, `golines <= 120`, `mnd`, unnamed returns, exhaustive enum switches).

### New Files (`pkg/studio/`)
- **`pkg/studio/clipboard.go`** — `ClipboardProvider` interface (`Copy(text string) tea.Cmd`, `Read() (string, error)`), `hybridClipboard` (in-memory register + best-effort `atotto/clipboard` + `tea.SetClipboard` OSC 52), and `memoryClipboard` for deterministic, host-clipboard-safe unit and race tests.
- **`pkg/studio/clipboard_test.go`** — Unit tests for clipboard fallback semantics, `Model.SetClipboard`, `tea.PasteMsg` routing across every input surface, and >100-line paste uncap.
- **`pkg/studio/editor_selection.go`** — `editorSelection` (`Active`, `Anchor`, `Head` rune offsets), `Shift+motion` and `Ctrl+A/C/X/V` selection handlers, typing/deletion/format-wrapping over selection, pure-Go soft-wrap visual coordinate mapper matching `bubbles/v2/textarea`'s `wrap` (`uniseg.StringWidth` + `mattn/go-runewidth`) + `ScrollYOffset()` for `BgSelected` cell highlighting and mouse `(X, Y) <-> runeOffset` hit-testing, and 128-state word-coalesced `editorUndoStack`.
- **`pkg/studio/editor_selection_test.go`** — Unit tests for keyboard selection, wrap coordinate mapping (including soft-wrapped lines and wide Unicode runes), `BgSelected` rendering, mouse click/drag/middle-click across single-pane/Split/Zen layouts, and word-coalesced undo/redo.
- **`pkg/studio/selection.go`** — `VISUAL` paragraph mode (`ModeVisual`), `NORMAL` yank/cut/paste (`y`/`Y`/`d`/`x`/`p`/`P`), clean Markdown paragraph serialization/parsing, 32-entry `manuscriptUndoStack` (`u`/`Ctrl+R`) with external-modification hash guard, and column-aware read-only mouse drag selection (`canvasDragSelection`) across Manuscript, Reference `1·Prose`, and Story Bible dossier.
- **`pkg/studio/selection_test.go`** — Unit tests for `VISUAL` range selection, `NORMAL` copy/cut/paste round-tripping `*italic*`/`**bold**`, 0-paragraph scene cut/paste safety, disk undo/redo + external edit pruning, and column-aware mouse drag excluding gutters, right margins, scrollbars, and neighbor panes.

### Updated Files
- **`pkg/studio/keymap.go`** — Register `editor_*` selection/clipboard/undo actions (`catEditor`) and `NORMAL`/`VISUAL` actions (`enter_visual`, `yank_paragraph`, `yank_scene`, `cut_paragraph`, `paste_below`, `paste_above`, `undo_edit`, `redo_edit`) in `CanonicalActions()` and `studioKeyMap`.
- **`pkg/studio/whichkey.go`** — Add `ModeVisual` to `StudioMode` (`Label() -> "VISUAL"`); mark Manuscript-scoped direct keys (`cut_paragraph`, `paste_below`, `paste_above`, `yank_paragraph`) in `isModalNonGlobalAction` so `novel studio keys migrate` emits zero false collisions with view-local keys (`x` in Bible/Stats, `d`/`y` in Reference, `p` asset Lightbox).
- **`pkg/studio/prose.go`** — Extend `proseBuildOpts` with `SelectedRange [2]int` / `HasSelectedRange bool` and `DragHighlight` spans so `VISUAL` paragraph ranges and read-only mouse drags highlight cleanly inside the prose column.
- **`pkg/studio/render.go`** — Add `VisualActive`, `VisualAnchorPara`, and `CanvasSelection` fields to `ViewState`; update exhaustive `StudioMode` switches (`effectiveStudioMode`, `renderModePill`, `renderModalCheatsheet`); expose exact prose-column and split-editor bounding-box helpers for mouse hit-testing; update edit-mode and visual-mode footer hints.
- **`pkg/studio/surfaces.go`** — Expose inner textarea bounding-box helper for `renderContextualManuscriptEditor` and dossier viewport text-column bounds + drag highlight hook for Story Bible right pane.
- **`pkg/studio/rewrite.go`** — Pass `SelectedRange` and drag-selection highlight options into `RefPaneRenderOpts` for `RefTabProse` so `VISUAL` mode (`V`) and read-only mouse drag highlight cleanly in Reference `1·Prose`.
- **`pkg/studio/editor.go`** — Uncap `m.editor.MaxHeight = 0`; reset editor selection and undo stack on edit start/close; wire `handleEditorKey` through selection/clipboard/undo handlers; render highlighted `EditorView`; push `manuscriptUndoEntry` on `saveManuscriptEdit` and `commitSceneRewrite`.
- **`pkg/studio/mouse.go`** — Handle `tea.MouseClickMsg`, `tea.MouseMotionMsg`, and `tea.MouseReleaseMsg` for `INSERT` editor click-to-cursor, drag-to-select, middle-click paste, and `NORMAL` column-aware read-only drag-to-copy (preserving single-click navigation when pointer does not drag).
- **`pkg/studio/tui.go`** — Initialize `clipboard` provider (`Model.SetClipboard`); route `tea.PasteMsg`, `tea.MouseMotionMsg`, `tea.MouseReleaseMsg`, and async widget messages in `Model.Update`; preserve `ModeVisual` in `syncMode()`; dispatch `VISUAL`, clipboard, undo/redo actions and `:visual`/`:yank`/`:yank-scene`/`:cut`/`:paste`/`:paste-above`/`:undo`/`:redo` commands; prune stale `manuscriptUndoStack` entries on external disk reload in `syncExternal()`.
- **`docs/STUDIO.md`** — Document `VISUAL` mode pill, `INSERT` and `NORMAL` selection/clipboard/undo shortcuts, mouse click/drag behavior, and new colon commands.

---

## 3. Clipboard Bridge & Input Message Routing

### 3.1 `ClipboardProvider` (`pkg/studio/clipboard.go`)
```go
type ClipboardProvider interface {
	Copy(text string) tea.Cmd
	Read() (string, error)
}
```
- **`hybridClipboard` (default runtime provider):**
  - Stores `register string` inside the struct (no package globals).
  - `Copy(text string) tea.Cmd`: stores `register = text`, performs best-effort `clipboard.WriteAll(text)` (`github.com/atotto/clipboard`, zero-CGO), and returns `tea.SetClipboard(text)` (OSC 52) so copies succeed both locally and over SSH/multiplexers.
  - `Read() (string, error)`: attempts `clipboard.ReadAll()`; if `err == nil` and non-empty (or if register is empty), returns OS clipboard text; on OS clipboard error (headless Linux without `wl-paste`/`xclip`/`xsel`), falls back seamlessly to `register`.
- **`memoryClipboard` (test provider):** Pure in-memory `Copy`/`Read` with call counters (`CopyCalls`, `LastCopied`) injected via `Model.SetClipboard(p ClipboardProvider)` so `go test` and `racedetector` never read or mutate the developer's host OS clipboard.

### 3.2 `Model.Update` Paste & Async Message Routing (`pkg/studio/tui.go`)
- Add explicit `case tea.PasteMsg:` in `Model.Update`:
  1. `m.state.PaletteOpen` -> update `m.paletteInput` and call `m.refreshPaletteEntries()`.
  2. `m.state.EditMode == EditBibleNote || m.state.EditMode == EditSceneSheet` -> forward to `m.updateActiveFormMsg(ev)`.
  3. `isManuscriptEditMode(m.state.EditMode) && !m.state.DraftPaused` -> call `m.editorPasteText(ev.Content)` (sanitizing `\r\n` -> `\n`, pushing undo snapshot, replacing active selection or inserting at cursor).
  4. `m.state.PromptMode != PromptNone` -> update `m.promptInput` and `m.state.PromptView`.
  5. `m.bibleFilterInput.Focused()` -> update `m.bibleFilterInput`, `m.syncBibleFilterState()`, `m.snapToFirstFilteredNote()`.
  6. `m.searchInput.Focused()` -> update `m.searchInput` and `m.syncSearchState()`.
  7. `m.jumpInput.Focused()` -> update `m.jumpInput` and `m.syncJumpState()`.
  8. `m.state.View == ViewManuscript && !m.isRefPaneFocused() && !m.state.AssetPreviewOpen` -> paste `ev.Content` as Markdown paragraphs below active paragraph (or replacing `VISUAL` range if `m.isVisualMode()`).
- In `Model.Update`'s `default:` branch, forward unhandled non-key messages (such as `cursor.BlinkMsg` or widget-internal paste messages) to whichever input widget is currently focused (`paletteInput`, active `huh` form, focused `m.editor`, `promptInput`, `bibleFilterInput`, `searchInput`, `jumpInput`).
- Set `ed.MaxHeight = 0` in `initEditorAndPrompt` (`pkg/studio/editor.go`).

---

## 4. `INSERT`-Mode Selection, Mouse Click/Drag & Editor Undo/Redo

### 4.1 Selection Model & Configurable `editor_*` Actions
- `editorSelection{Active bool, Anchor int, Head int}` tracks 0-based rune offsets into `m.editor.Value()`.
  - `HasRange()` reports `Active && Anchor != Head`.
  - `Bounds(totalRunes)` returns clamped `[start, end)` with `start <= end`.
- All editor selection, clipboard, and undo bindings are registered in `CanonicalActions()` under `Category: catEditor` (so they appear in `novel studio keys list|export`, are overridable via `studio.keybindings`, are omitted from the Command Palette via the `editor_` prefix rule, and never trigger `NORMAL` collision warnings):

| Action ID | Default Bindings (Modal & Classic) | Behavior |
| :--- | :--- | :--- |
| `editor_select_left` | `["shift+left"]` | Extend selection 1 char left (crosses line breaks) |
| `editor_select_right` | `["shift+right"]` | Extend selection 1 char right (crosses line breaks) |
| `editor_select_up` | `["shift+up"]` | Extend selection 1 visual/logical line up |
| `editor_select_down` | `["shift+down"]` | Extend selection 1 visual/logical line down |
| `editor_select_word_left` | `["alt+shift+left"]` | Extend selection 1 word left |
| `editor_select_word_right` | `["alt+shift+right"]` | Extend selection 1 word right |
| `editor_select_sentence_left` | `["ctrl+shift+left"]` | Extend selection to start of current/previous sentence |
| `editor_select_sentence_right` | `["ctrl+shift+right"]` | Extend selection to start of next sentence |
| `editor_select_para_up` | `["ctrl+shift+up"]` | Extend selection to start of current/previous paragraph |
| `editor_select_para_down` | `["ctrl+shift+down"]` | Extend selection to start of next paragraph |
| `editor_select_line_start` | `["shift+home"]` | Extend selection to start of logical line |
| `editor_select_line_end` | `["shift+end"]` | Extend selection to end of logical line |
| `editor_select_all` | `["ctrl+a"]` | Select entire editor buffer (overrides `textarea` `ctrl+a` `LineStart`) |
| `editor_copy` | `["ctrl+c"]` | Copy active selection to clipboard; safe no-op when no selection (never quits mid-draft) |
| `editor_cut` | `["ctrl+x"]` | Copy active selection, push undo snapshot, delete range |
| `editor_paste` | `["ctrl+v"]` | Read clipboard, push undo snapshot, replace selection or insert at cursor |
| `editor_undo` | `["ctrl+z"]` | Restore previous buffer/cursor/selection snapshot |
| `editor_redo` | `["ctrl+y", "ctrl+shift+z"]` | Re-apply undone buffer/cursor/selection snapshot |

### 4.2 Editing Semantics Over Active Selection
- **Printable rune input / `Enter`:** Push undo snapshot, replace `[start, end)` with the typed text (or `"\n"`), clear selection, place cursor immediately after inserted text.
- **`Backspace` / `Delete` / word-delete:** Push undo snapshot, delete `[start, end)`, clear selection, place cursor at `start`.
- **`Ctrl+B` (`editor_bold`) / `Ctrl+T` (`editor_italic`):** When a selection is active, push undo snapshot, wrap `[start, end)` in `**...**` or `*...*`, and keep the wrapped inner text selected; when no selection is active, retain existing `**` / `*` insertion.
- **Unshifted navigation (`←`/`→`/`↑`/`↓`/`Home`/`End`/word/sentence/para jumps):** Collapse selection before/instead of moving (`←` jumps to `start` and clears; `→` jumps to `end` and clears; all other unshifted motions clear selection and move normally).

### 4.3 Soft-Wrap Coordinate Mapper, Highlighting & Mouse Interaction
- A pure-Go helper `buildEditorVisualLines(val string, width int) []editorVisualLine` mirrors `bubbles/v2/textarea`'s exact word-wrap rules (`uniseg.StringWidth` + `mattn/go-runewidth`), storing each visual row's `logicalRow`, `startRuneOffset`, `endRuneOffset`, and rune slices.
- **Selection Highlight (`renderEditorViewWithSelection`):** When `m.editorSel.HasRange()`, slices visible rows starting at `m.editor.ScrollYOffset()` and repaints cells whose rune offset lies in `[start, end)` with `pal.colors.BgSelected` background and `pal.colors.FgBright` foreground while preserving the cursor cell.
- **Inner Textarea Screen Bounding Box (`editorViewportBounds`):** Computes `(x0, y0, width, height)` for:
  1. Single-pane contextual editor (`renderContextualManuscriptEditor` in `pkg/studio/surfaces.go`: accounts for top chrome, manuscript header, optional previous-¶ context block, right-side reference panel centering when `width >= wideEditorRefMinWidth`, plus `renderEditorCard`'s `4` header rows and `proseGutterWidth = 2` left pad).
  2. Dual-Pane Split right-pane editor (`renderSplitRightEditor` in `pkg/studio/render.go`: accounts for `leftW + splitGutterWidth`, split header row, optional non-Zen header & prev-¶ context, plus `renderEditorCard` padding).
  3. Zen editor (`renderZenManuscript`: centered `colWidth`, `bodyY = 0`, plus `renderEditorCard` padding).
- **Mouse in `INSERT`:**
  - `MouseLeft` click inside bounds maps `(msg.X - x0, m.editor.ScrollYOffset() + (msg.Y - y0))` -> `runeOffset`, sets cursor there, clears selection, sets `Anchor = Head = offset`, and arms `editorMouseDragging = true`.
  - `MouseMotionMsg` while `editorMouseDragging` clamps `(X, Y)` to bounds (scrolling 1 visual row when dragging above `y0` or below `y0+height-1`), updates `Head = offset`, moves cursor, sets `Active = Anchor != Head`, and refreshes `EditorView`.
  - `MouseReleaseMsg` ends `editorMouseDragging` while preserving `[Anchor, Head)` selected.
  - `MouseMiddle` click inside bounds places cursor at click position (if no selection is active) and pastes from `ClipboardProvider.Read()`.

### 4.4 Word-Coalesced Editor Undo/Redo (`editorUndoStack`)
- Bounded 128-entry ring stack of `editorSnapshot{Value string, Cursor int, Sel editorSelection, Kind undoEditKind, At time.Time}`.
- Contiguous single-rune non-whitespace typing within `800ms` (with cursor advancing by +1) coalesces into the current typing run; whitespace/newline insertion, deletes, cuts, pastes, formatting wraps, or cursor jumps start a fresh undo boundary.
- `Ctrl+Z` pushes current state onto the redo stack and restores the top undo snapshot; `Ctrl+Y` / `Ctrl+Shift+Z` restores from the redo stack; any new edit clears the redo stack.
- Reset cleanly whenever an editor session begins, saves, or discards.

---

## 5. `NORMAL` / `VISUAL` Paragraph Ops, Manuscript Undo/Redo & Read-Only Mouse Drag

### 5.1 `ModeVisual` (`StudioMode`) & Exhaustive Switches
- Add `ModeVisual` to `StudioMode` in `pkg/studio/whichkey.go` (`Label() -> "VISUAL"`).
- Exhaustively handle `ModeVisual` in:
  - `StudioMode.Label()` (`pkg/studio/whichkey.go`)
  - `effectiveStudioMode(st)` (`pkg/studio/render.go`: `case st.VisualActive: return ModeVisual` before `ModeNormal`)
  - `renderModePill(pal, mode)` (`pkg/studio/render.go`: distinct badge styling using `pal.selectedRow` / secondary accent)
  - `renderModalCheatsheet` (`pkg/studio/render.go`: add `VISUAL` line)
  - `Model.syncMode()` (`pkg/studio/tui.go`: `case m.isVisualMode(): m.state.Mode = ModeVisual`)

### 5.2 Canonical `NORMAL` & `VISUAL` Actions

| Action ID | Modal Default | Classic Default | `:Command` | Behavior |
| :--- | :--- | :--- | :--- | :--- |
| `enter_visual` | `["V"]` | `["V"]` | `:visual` | Toggle paragraph-wise `VISUAL` mode in Manuscript & Reference `1·Prose` |
| `yank_paragraph` | `["y", "<leader> b y"]` | `["<leader> b y"]` | `:yank` | Copy active ¶ (or `VISUAL` range) as clean Markdown; in Bible copy note body |
| `yank_scene` | `["Y", "<leader> b Y"]` | `["<leader> b Y"]` | `:yank-scene` | Copy full active scene as clean Markdown; in Bible copy full note |
| `cut_paragraph` | `["d", "x", "<leader> b d"]` | `["<leader> b d"]` | `:cut` | Manuscript only: copy active ¶ (or `VISUAL` range) and remove from scene |
| `paste_below` | `["p", "<leader> b p"]` | `["<leader> b p"]` | `:paste` | Manuscript only: parse clipboard Markdown and insert below active ¶ (or replace `VISUAL` range) |
| `paste_above` | `["P", "<leader> b P"]` | `["<leader> b P"]` | `:paste-above` | Manuscript only: parse clipboard Markdown and insert above active ¶ (or replace `VISUAL` range) |
| `undo_edit` | `["u", "<leader> b u"]` | `["u"]` | `:undo` | Undo last manuscript mutation on disk |
| `redo_edit` | `["ctrl+r", "<leader> b R"]` | `["ctrl+r"]` | `:redo` | Redo undone manuscript mutation on disk |

- **Collision & View-Local Precedence:**
  - Lowercase `v` stays Quick Review (`ModeReview`).
  - In `VISUAL` mode (`m.isVisualMode()`), `y` always yanks selected paragraphs (including in Reference `1·Prose`), `d`/`x` cuts in Manuscript (shows read-only notice in Reference), `p`/`P` replaces selected paragraphs in Manuscript, `Esc`/`V` exits to `NORMAL`, and movement keys (`j`/`k`, arrows, `PgUp`/`PgDn`/`Ctrl+U`/`Ctrl+D`, `0`/`Home`, `$`/`End`, paragraph click) extend the selection range.
  - Outside `VISUAL` mode: `canPreviewAssetWithP()` keeps `p` for Asset Lightbox in Bible, Outline, and Reference `3·Context`; `handleRefPaneLocalKey` keeps `y` (`toggle_ref_sync`) and `d` (`toggle_ref_diff`) in Left Reference Pane (`:yank` / `Space b y` still copy baseline ¶); `ToggleLinks` keeps `x` in Story Bible and Stats.
  - `isModalNonGlobalAction` in `pkg/studio/whichkey.go` includes `cut_paragraph`, `paste_below`, `paste_above`, and `yank_paragraph` so `novel studio keys migrate` emits zero false collisions.

### 5.3 Clean Markdown Serialization & Disk-Backed Manuscript Undo/Redo (`manuscriptUndoStack`)
- Paragraph serialization uses `storage.HTMLParaToMarkdown(p.HTML)` (falling back to `p.PlainText`), joined with `"\n\n"` — preserving `*italic*`, `**bold**`, and inline links with zero raw HTML tags.
- Pasting parses clipboard text via `storage.ParseMarkdownParagraphs(text)` (normalizing `\r\n` -> `\n`) and splices paragraphs into the active scene. Pasting into an empty (0-paragraph) scene inserts starting at index `0`.
- Cutting all paragraphs in a scene writes a valid 0-paragraph `core.Scene` (so Studio shows `emptyScenePrompt` cleanly and `u` restores every paragraph).
- `manuscriptUndoStack` holds up to `32` entries (`chapterID`, `sceneID`, `sceneInChap`, `beforeScenes`, `afterScenes`, `beforeHash`, `afterHash`, `beforeParaIdx`, `afterParaIdx`, `label`):
  - Recorded on `saveManuscriptEdit`, `commitSceneRewrite`, `cutParagraphs`, and `pasteParagraphs`.
  - Every `cut`, `paste`, `undo`, and `redo` acquires the chapter lock lease (`acquireEditLease`), ensures a session snapshot (`ensureSessionSnapshot`), saves a chapter version (`snapshot.SaveChapterVersion`), writes via `proj.SaveChapter`, updates word count (`proj.RecalcWordCount`), and records 2D human attribution (`attribution.RecordDiff(..., attribution.ModeHuman)`).
  - **External Edit Guard:** When `syncExternal()` reloads a project modified on disk externally, any `manuscriptUndoStack` / redo entry whose chapter's current on-disk `ContentHash` no longer matches the entry's expected hash is pruned so `u` never silently overwrites external or MCP agent edits.

### 5.4 Column-Aware Read-Only Mouse Drag Selection (`canvasDragSelection`)
- Supported on three read-only prose surfaces:
  1. **Manuscript prose** (single-pane, Zen, and Dual-Pane Split Right Pane).
  2. **Reference `1·Prose`** (Dual-Pane Split Left Pane and standalone `ViewReference`).
  3. **Story Bible right-hand dossier viewport**.
- On `MouseLeft` press inside a surface's inner prose column `[colLeft .. colLeft+proseW)` (excluding `"▌ "`/`"  "` 2-cell gutter, outer right-margin annotations, `┃`/`│` scrollbars, and adjacent split panes):
  - Arms pending drag at `(surface, colX, docLineIdx)` without interfering with normal single-click handling.
- On `MouseMotionMsg` when pointer moves to a different `(colX, docLineIdx)`:
  - Activates `CanvasSelection` clamped strictly inside `[0 .. proseW)`, auto-scrolling the viewport 1 line when dragging at top/bottom edge, and highlights the selected cells live with `BgSelected` + `FgBright`.
- On `MouseReleaseMsg`:
  - If the pointer did **not** drag, executes the existing single-click behavior unchanged.
  - If a drag occurred, extracts the clean plain text strictly from the dragged cells inside the prose column (joining soft-wrapped visual lines of the same paragraph with spaces and separate paragraphs with `"\n\n"`), copies via `ClipboardProvider.Copy`, sets `StatusBanner = "Copied selection (N words)"`, and keeps the highlight visible until `Esc` or the next click/key action.

---

## 6. Error Handling, Edge Cases & Testing Strategy

- **Empty clipboard / empty selection:** `p`/`P` or `Ctrl+V` with empty clipboard displays `"clipboard is empty"` without mutating disk or pushing an undo entry; `Ctrl+C`/`Ctrl+X` with no selection in `INSERT` is a safe no-op.
- **Headless / SSH environments:** `hybridClipboard` treats `atotto/clipboard` errors as non-fatal, relying on the in-memory register + OSC 52 `tea.SetClipboard`.
- **Dirty paused rewrite guard:** Cutting/pasting/undoing in Manuscript `NORMAL` mode while a dirty paused scene rewrite exists displays `dirtyRewriteGuardBanner` rather than clobbering the unsaved rewrite buffer.
- **View / scene navigation clears transient selections:** Switching scenes, chapters, or views exits `ModeVisual` and clears `CanvasSelection`.
- **Testing & Quality Gates:**
  - Every test injects `newMemoryClipboard()` via `Model.SetClipboard` so tests are 100% deterministic, parallel-safe, and never touch the host clipboard.
  - Full verification via `mise run check` (`golangci-lint`, `govulncheck`, `go test`, pure-Go `racedetector test -short ./...` with `CGO_ENABLED=0`), `mise run build`, and `./novel-tui manuscript --once` renders at standard (`80x28`) and wide (`140x36`) dimensions.
