# `novel studio` Editing Ergonomics, Split-Pane Prose Parity & Default Keybinds Design

**Date:** 2026-12-03  
**Status:** Draft for Review  
**Scope:** Sub-project 1 — Fast cursor motion in the prose editor, visual & behavioral parity between Reference `1·Prose` and Manuscript view, default modal keybind ergonomics (`Enter` to edit, `K`/`Space v e` to inspect, `Tab`/`Shift+Tab` pane/view switching), and left-click paragraph selection.

---

## 1. Overview & Goals

After shipping the strict modal keymap and Dual-Pane Rewrite mode in `novel studio`, day-to-day drafting and rewriting highlighted four concrete UX friction points:

1. **Slow cursor movement during editing:** Moving through a paragraph or full scene in `INSERT` mode relies on character-by-character arrows (`←`/`→`); `editor_bold` currently intercepts `alt+b` before `bubbles/v2/textarea` sees it, and there are no sentence or paragraph jumps or `Ctrl+Backspace`/`Ctrl+Delete` word deletions.
2. **Visual mismatch in Dual-Pane Split (`1·Prose` vs Manuscript):** The Reference `1·Prose` pane renders inline `¶N ` prefixes on a `BgPanel` wash using stripped plain text with no active/aligned paragraph bar, making side-by-side comparison against Manuscript's clean canvas, `"▌ "` active-paragraph highlight, inline bold/italic, entity highlights, and centered scroll harder to scan.
3. **Unnatural `Enter` & unused `Tab` defaults in modal mode:** Pressing `Enter` on a selected paragraph in Manuscript currently tries to jump to a Story Bible entity (doing nothing if none are mentioned) rather than editing the paragraph, while `Tab`/`Shift+Tab` are unbound even when flipping between Split panes or cycling views.
4. **No direct click-to-select on paragraphs:** Left-clicking a paragraph in Manuscript or Reference `1·Prose` does not move the `"▌ "` cursor to that paragraph.

### Goals
- Add fast, configurable cursor navigation in the prose editor: **word** (`Alt+←/→`, `Alt+b/f`), **sentence** (`Ctrl+←/→`), **paragraph** (`Ctrl+↑/↓`), and **word delete** (`Alt+Backspace`/`Ctrl+Backspace`/`Ctrl+W`, `Alt+Delete`/`Ctrl+Delete`/`Alt+d`), plus live active-paragraph tracking during full-scene rewrites.
- Unify prose rendering between Manuscript and Reference `1·Prose` via a single shared renderer (`pkg/studio/prose.go`) so both panes share identical canvas surface, column centering, `"  "`/`"▌ "` active-paragraph highlight, `FgBright`/`FgPrimary` contrast, inline HTML bold/italic, `LayerEntities` highlights, centered vertical scrolling, and paragraph-level navigation (`j`/`k` in Left pane).
- Improve modal defaults: `Enter` edits the active paragraph (or resumes a paused rewrite) in Manuscript while staying open/follow in Bible/Outline/Search/Stats; move entity inspection to `K` / `Space v e` / `:inspect`; bind `Tab` to flip Split pane focus when Split is open and `Tab`/`Shift+Tab` to cycle views when Split is closed.
- Support left-click paragraph selection in both Manuscript (single and split) and Reference `1·Prose` without jerking the viewport scroll.

### Non-Goals
- Story Bible / scene asset previews and OS `xdg-open` launchers (separate follow-on spec — Sub-project 2).
- Replacing `bubbles/v2/textarea` with a custom text buffer (respects `AGENTS.md` buy-over-build rule).
- Changing `--keymap classic` defaults (Classic preset retains its legacy `Enter`/`i` inspect and `E` edit bindings untouched).

---

## 2. Architecture & Component Boundaries

All code remains pure-Go (`CGO_ENABLED=0`), uses official Charm v2 widgets (`bubbletea/v2`, `lipgloss/v2`, `bubbles/v2`), avoids mutable package globals, and adheres to `.golangci.yml` complexity and line-length limits.

### New Files (`pkg/studio/`)
- **`pkg/studio/editor_motion.go`** — Pure-Go cursor navigation helpers driving `bubbles/v2/textarea` via its public API (`Value`, `Line`, `Column`, `CursorUp`, `CursorDown`, `SetCursorColumn`): cross-line word jumps, abbreviation-aware fiction sentence boundary scanning, blank-line paragraph jumps, viewport-safe target positioning, and live `activeEditorParagraph(value, cursorLine)` calculation for Split Auto-Sync.
- **`pkg/studio/prose.go`** — Shared prose paragraph renderer (`paraLineSpan`, `proseRenderOpts`, `renderProseParagraphBlock`, `buildProseLines`, `resolveBaselineMentions`) used by both Manuscript (single-pane & split right) and Reference `1·Prose` (split left & standalone `ViewReference`), returning rendered lines plus exact `(StartLine, EndLine)` spans per paragraph for centered scroll and mouse hit-testing.
- **`pkg/studio/editor_motion_test.go`** — Unit tests for word/sentence/paragraph motions, fiction punctuation/abbreviation/quote edge cases, cross-line stepping, `Ctrl+Backspace`/`Ctrl+Delete`, and `activeEditorParagraph`.

### Updated Files
- **`pkg/studio/editor.go`** — Sync `m.editor.KeyMap` from `studioKeyMap` on init; route `editor_word_left/right`, `editor_sentence_left/right`, `editor_para_up/down`, and word-delete bindings in `handleEditorKey`; update Reference Auto-Sync from `activeEditorParagraph` during `EditScene`/`EditSceneClean`.
- **`pkg/studio/render.go`** — Add `RefParaIdx int` to `ViewState`; delegate `buildManuscriptProseLines` and `renderManuscriptPara` paragraph formatting to `pkg/studio/prose.go`; expose `paraLineSpan` layout helper for Manuscript click hit-testing; update modal hints (`renderEntityDrawer`, `subBarNavHint`, `emptyScenePrompt`, `renderOnboardingTipBar`, `renderModalCheatsheet`, edit-mode footer hint).
- **`pkg/studio/rewrite.go`** — Replace `renderRefProseLines` plain-text/inline-`¶N ` formatting with `pkg/studio/prose.go`; drop `BgPanel` wash on `RefTabProse` (keeping `BgPanel` on `RefTabFeedback` and `RefTabContext`); center `1·Prose` column horizontally with `resolveColumnWidth(paneW, st.ColumnWidth)`; render `"  "`/`"▌ "` active-paragraph highlight and `FgBright`/`FgPrimary` parity (including when `DiffEnabled == true`); vertically center `RefParaIdx` via `centeredManuscriptOffset`; return `[]paraLineSpan` alongside total/avail lines.
- **`pkg/studio/keymap.go`** — Add `open_selection`, `toggle_pane_focus`, and configurable `editor_*` motion/delete actions to `CanonicalActions()`; update `inspect` modal defaults to `["K", "<leader> v e"]` (`Command: ":inspect"`); set `next_view` / `prev_view` modal defaults to `["tab"]` / `["shift+tab"]`; remove `"alt+b"` from `editor_bold` default (keeping `["ctrl+b"]`); bind corresponding `key.Binding` fields on `studioKeyMap`.
- **`pkg/studio/whichkey.go`** — Add `toggle_pane_focus` to `isModalNonGlobalAction` so `novel studio keys migrate` does not flag false collisions against `next_view`; ensure `editor_*` remains excluded from Command Palette and collision checks.
- **`pkg/studio/tui.go`** — Route `open_selection` (`Enter`), `inspect` (`K` / `Space v e` / `:inspect`), `toggle_pane_focus` (`Tab` in Split), and `next_view`/`prev_view` (`Tab`/`Shift+Tab` outside Split); update `alignRefScrollIfSynced` to set `RefParaIdx` and use `centeredManuscriptOffset`; upgrade Left Reference `1·Prose` keyboard navigation (`j`/`k`/`↑`/`↓` step `RefParaIdx`, `Ctrl+D`/`PgDn` and `Ctrl+U`/`PgUp` step by `pageJumpCount`, `0`/`Home`/`g` and `$`/`End`/`G` jump to first/last paragraph, `Ctrl+J`/`Ctrl+K` line-scroll); cache a `linker.Gazetteer` for lazy baseline entity highlights.
- **`pkg/studio/mouse.go`** — Add left-click paragraph selection for Manuscript (single-pane & split right) and Reference `1·Prose` (split left & standalone `ViewReference`) using `[]paraLineSpan` without altering scroll offset when clicking a visible paragraph.
- **`docs/STUDIO.md`** — Document the updated `Enter`/`K`/`Tab` modal defaults, editor motion shortcuts, and Reference `1·Prose` visual parity & paragraph navigation.

---

## 3. Fast Editor Navigation (`pkg/studio/editor_motion.go`)

### 3.1 Configurable Editor Keybindings
All editor navigation and word-deletion actions are declared in `CanonicalActions()` under `Category: catEditor` (so they appear in `novel studio keys list`/`export`, are fully overridable in `studio.keybindings`, are omitted from the Command Palette via the `editor_` prefix rule, and never trigger `NORMAL`-mode collision warnings):

| Action ID | Modal & Classic Default | Behavior |
| :--- | :--- | :--- |
| `editor_bold` | `["ctrl+b"]` | Insert `**` (`alt+b` freed for word-left) |
| `editor_italic` | `["ctrl+t", "alt+i"]` | Insert `*` |
| `editor_word_left` | `["alt+left", "alt+b"]` | Jump backward 1 word (crosses line breaks) |
| `editor_word_right` | `["alt+right", "alt+f"]` | Jump forward 1 word (crosses line breaks) |
| `editor_sentence_left` | `["ctrl+left"]` | Jump to start of current / previous sentence |
| `editor_sentence_right` | `["ctrl+right"]` | Jump to start of next sentence |
| `editor_para_up` | `["ctrl+up"]` | Jump to start of previous paragraph |
| `editor_para_down` | `["ctrl+down"]` | Jump to start of next paragraph |
| `editor_delete_word_back` | `["alt+backspace", "ctrl+backspace", "ctrl+w"]` | Delete word backward (`textarea.KeyMap.DeleteWordBackward`) |
| `editor_delete_word_fwd` | `["alt+delete", "ctrl+delete", "alt+d"]` | Delete word forward (`textarea.KeyMap.DeleteWordForward`) |

On model init (`initEditorAndPrompt`), sync `m.editor.KeyMap.WordBackward`, `WordForward`, `DeleteWordBackward`, and `DeleteWordForward` directly from `m.keys`.

### 3.2 Cursor Motion Algorithms
Buffer text is read from `m.editor.Value()` split into logical lines `lines := strings.Split(val, "\n")` with rune slices `[][]rune`, indexed by `(row = m.editor.Line(), col = m.editor.Column())`.

- **Target Positioning (`moveTextareaCursor(ed *textarea.Model, targetRow, targetCol int)`):**
  - Clamp `targetRow` to `[0, len(lines)-1]` and `targetCol` to `[0, len(lines[targetRow])]`.
  - Step `ed.CursorDown()` while `ed.Line() < targetRow` and `ed.CursorUp()` while `ed.Line() > targetRow` (bounded by a loop guard based on visual height so soft-wrapped lines never loop indefinitely).
  - Call `ed.SetCursorColumn(targetCol)`. When moving horizontally within a soft-wrapped logical line, trigger a view-reposition check (if the cursor's new visual row leaves the visible viewport, step/restore cleanly so the cursor never scrolls out of sight).
- **Cross-Line Word Jump (`moveEditorWord`):**
  - If moving backward while `col == 0 && row > 0`: step to `(row-1, len(lines[row-1]))` and let word-left run (or land at the start of the last word on the previous non-empty line).
  - If moving forward while `col >= len(lines[row]) && row+1 < len(lines)`: step to `(row+1, 0)` and advance to the start of the next word.
  - Otherwise delegate directly to `textarea`'s built-in `WordBackward` / `WordForward` key handling.
- **Abbreviation-Aware Sentence Jump (`findSentenceBoundaries`):**
  - Flatten the buffer into a rune slice with a `(row, col)` mapping per rune index.
  - A sentence boundary ends after a terminal punctuation run (`.`, `!`, `?`, `…`) optionally followed by closing quotes/brackets/Markdown wrappers (`"`, `”`, `'`, `’`, `)`, `]`, `*`, `_`) followed by whitespace or line break or EOF — **excluding**:
    - Common fiction/English abbreviations (`Mr.`, `Mrs.`, `Ms.`, `Dr.`, `St.`, `Prof.`, `Sgt.`, `Lt.`, `Capt.`, `Det.`, `Insp.`, `Jr.`, `Sr.`, `vs.`, `etc.`, `a.m.`, `p.m.`, `U.S.`, `U.K.`, single-letter initials like `J.`).
    - Numeric decimals (`3.14`, `£12.50`).
  - Blank lines (`\n\n`) always terminate the current sentence and begin a new sentence at the first non-whitespace rune of the next paragraph.
  - **Forward (`Ctrl+→`):** Jump to the first non-whitespace rune of the next sentence after the current cursor offset (or end of buffer if none).
  - **Backward (`Ctrl+←`):** If the cursor is strictly past the start of the current sentence, jump to the start of the current sentence; if already at or before the current sentence's first non-whitespace rune, jump to the start of the previous sentence (or `(0, 0)`).
- **Paragraph Jump (`moveEditorParagraph`):**
  - A paragraph block is a maximal contiguous sequence of non-blank logical lines separated by one or more blank lines (`strings.TrimSpace(line) == ""`).
  - **Up (`Ctrl+↑`):** If cursor is past the first non-whitespace rune of the current paragraph, jump to the start of the current paragraph; otherwise jump to the start of the previous paragraph (or `(0, 0)`).
  - **Down (`Ctrl+↓`):** Jump to the start of the next paragraph (or end of the final paragraph if already in the last paragraph).
- **Live Split Auto-Sync while Editing (`activeEditorParagraph`):**
  - During `EditScene` and `EditSceneClean`, compute the 0-based paragraph index and plain text of the blank-line-separated paragraph containing `m.editor.Line()`.
  - Whenever that active paragraph index changes in `updateEditorLivePreview()` (including after `Ctrl+↑/↓`, `Ctrl+←/→`, arrow keys, or Enter), if Split is open and `RefAutoSync && !RefManualScroll`, run `AlignParagraph` against the baseline scene to update `RefParaIdx` and centered scroll live.
- **`huh` Forms (`EditBibleNote` / `EditSceneSheet`):**
  - Once `alt+b` is freed from `editor_bold`, `Alt+←/→`, `Alt+b/f`, and `Alt+Backspace`/`Ctrl+W` work out-of-the-box inside `huh` text fields. Custom sentence/paragraph motions apply to the manuscript `textarea` editor.

---

## 4. Split-Pane & Reference Prose Visual Parity (`pkg/studio/prose.go`)

### 4.1 Shared Paragraph Renderer (`pkg/studio/prose.go`)
Both Manuscript and Reference `1·Prose` render paragraphs through a single shared pipeline:

```go
type paraLineSpan struct {
    ParaIdx   int
    StartLine int // inclusive line index in viewport content
    EndLine   int // exclusive line index in viewport content
}

type proseBuildOpts struct {
    Paragraphs       []core.Paragraph
    ActiveIdx        int
    ProseWidth       int
    MentionsByPara   map[int][]linker.Mention
    HighlightText    string
    DiffTokensByPara [][]DiffToken // non-nil only when Reference [DIFF] is ON
    RemovedStyle     lipgloss.Style
}
```

- **Paragraph gutter & active highlight:** Every paragraph is prefixed with `"  "` when inactive (`pal.prose`, `FgPrimary`) and `pal.cursorBar.Render("▌ ")` when active (`pal.proseActive`, `FgBright`), joined horizontally with the wrapped paragraph body via `lipgloss.JoinHorizontal(lipgloss.Top, gutter, body)`. Paragraphs are separated by one blank line.
- **Inline styling & entities (non-diff):** Uses `renderStyledParagraphText(pal, proseStyle, p, mentions)` so `<strong>`/`<b>`, `<em>`/`<i>`, and Story Bible entity highlights render identically in both panes.
- **Baseline entity highlights (lazy):** When `HasLayer(st.Layers, LayerEntities)` is enabled and `snap.Graph != nil`, compute mentions per baseline paragraph using a lazily-cached `linker.Gazetteer` (cached per `(baselineKey, chapterID, sceneInChap)` alongside the baseline cache — zero overhead when Split/Reference is closed or on idle ticks).
- **Word diff layering (`DiffTokensByPara != nil`):** Wraps each paragraph's `DiffToken` slice to `proseWidth` using `proseStyle` (`pal.proseActive` for the active paragraph, `pal.prose` for inactive) for `DiffKept` tokens and `removedStyle` (`Danger` + `Strikethrough`) for `DiffRemoved` tokens, then joins the wrapped block with the exact same `"  "` / `"▌ "` gutter. No inline `¶N ` prefix is injected.
- **Surface, column centering, scrollbar & scroll footer:**
  - Extend `RefPaneRenderOpts` with `ParaIdx int`, `ColumnWidth int`, `Layers []DisplayLayer`, and `MentionsByPara map[int][]linker.Mention`.
  - In `renderReferencePane`:
    - `RefTabProse` renders directly on the canvas surface (dropping `paintBlockSurface(..., pal.colors.BgPanel, width)`), centers the prose block horizontally to `colW := resolveColumnWidth(width, opts.ColumnWidth)`, attaches the matching `┃`/`│` right-edge scrollbar, and displays the `── ¶ X/Y  •  lines A-B of C (N%) ──` indicator below the viewport whenever `totalLines > availLines`.
    - `RefTabFeedback` and `RefTabContext` keep `BgPanel` surface painting unchanged.
  - Bridge Context (`opts.Resolved.IsBridge`) renders centered within `colW` on the canvas surface with no active-paragraph cursor bar.

### 4.2 `RefParaIdx` State, Centered Alignment & Left-Pane Controls
Add `RefParaIdx int` to `ViewState`:

- **Auto-Sync (`RefAutoSync && !RefManualScroll`):**
  - `alignRefScrollIfSynced()` computes `targetIdx := AlignParagraph(baseTexts, liveParaText, liveParaIdx, liveTotal)`, stores `m.state.RefParaIdx = clampIndex(targetIdx, len(baseParas))`, looks up `spans[RefParaIdx]`, and sets `m.state.RefScrollOffset = centeredManuscriptOffset(span.StartLine, span.EndLine, availLines, totalLines)`.
  - Works identically in Dual-Pane Split (reading or live editing) and standalone `novel studio reference` via `.novel/studio-state.json` Follow sync.
- **Left-Pane Focused Navigation (`PaneLeft` in Split or standalone `ViewReference`, on `RefTabProse`):**
  - `j` / `↓` and `k` / `↑`: step `RefParaIdx` by `+1` / `-1`, set `RefManualScroll = true`, and vertically center `RefParaIdx` using `centeredManuscriptOffset`.
  - `Ctrl+D` / `PgDn` and `Ctrl+U` / `PgUp`: step `RefParaIdx` by `±pageJumpCount` (`5`) and vertically center.
  - `0` / `Home` / `g` and `$` / `End` / `G`: jump `RefParaIdx` to `0` or `len(baseParas)-1` and vertically center.
  - `Ctrl+J` / `Ctrl+K` (and mouse wheel over the Left pane): fine-scroll `RefScrollOffset` by `±1` line (`RefManualScroll = true`) without moving `RefParaIdx`.
  - Pressing `y` (or changing scenes): clears `RefManualScroll`, re-engages Auto-Sync, and immediately re-aligns `RefParaIdx` and scroll offset.
  - Bridge Context fallback: when `!RefResolved.HasScene` (e.g., Bridge Context), `j`/`k`/`PgDn`/`PgUp`/`g`/`G` gracefully fall back to line scrolling.

### 4.3 Exact Left-Click Paragraph Selection
- **Manuscript (single-pane & split right):** In `handleManuscriptClick` / `handleSplitManuscriptClick`, when clicking inside the prose viewport area (outside the Spine rail and not inside an open draft editor):
  - Compute `relProseY = relY - headerHeight` (accounting for the 1-row `◉ LIVE` bar in Split mode).
  - Resolve `lineIdx = vp.YOffset() + relProseY` against the viewport's `[]paraLineSpan`.
  - If a span matches, set `m.state.ParaIdx = span.ParaIdx`, preserve the current `ScrollOffset` (`m.state.ManualScroll = true`, skipping the unconditional `keepManuscriptCursorVisible()` re-centering in `handleMouseClick` so clicking a visible paragraph never jumps the viewport under the mouse cursor), sync `alignRefScrollIfSynced()`, and broadcast focus.
- **Reference `1·Prose` (split left & standalone `ViewReference`):** In `handleReferenceBodyClick`, when `RefTab == RefTabProse` and `relY >= refPaneHeaderLines`:
  - Resolve `lineIdx = refScrollOff + (relY - refPaneHeaderLines)` against Reference `1·Prose`'s `[]paraLineSpan`.
  - If a span matches, set `m.state.RefParaIdx = span.ParaIdx` and `m.state.RefManualScroll = true` while keeping `m.state.RefScrollOffset` unchanged.

---

## 5. Default Keybinds, Action Registry & UI Hints

### 5.1 Canonical Modal Defaults (`pkg/studio/keymap.go`)
Update `CanonicalActions()` while keeping `--keymap classic` 100% backwards compatible:

| Action ID | Category | Modal Default | Classic Default | Command | Behavior |
| :--- | :--- | :--- | :--- | :--- | :--- |
| `open_selection` *(new)* | `Navigation` | `["enter"]` | `["enter"]` | — | **Modal Manuscript (Right pane):** edit active ¶ / resume paused rewrite. **Bible / Outline / Search / Stats (and Classic Manuscript):** open/follow selection. **Left Reference pane:** no-op in `1·Prose`. |
| `insert` | `Editing` | `["i"]` | `["E", "ctrl+e"]` | — | Edit active ¶ / resume paused rewrite / open Bible Note or Outline Scene Sheet form. |
| `inspect` | `Navigation` | `["K", "<leader> v e"]` | `["i"]` | `:inspect` | Inspect active scene paragraph's first entity in Story Bible (works from Manuscript or Reference; shows `"no entities in active paragraph"` when none). |
| `toggle_pane_focus` *(new)* | `Rewrite` | `["tab", "shift+tab"]` | `[]` | — | When Split is active in Manuscript, flips `FocusPane` (`PaneLeft` ↔ `PaneRight`). Checked before `next_view`/`prev_view`. |
| `next_view` | `Views` | `["tab"]` | `["tab"]` | — | Cycles to next view when Split is not active. |
| `prev_view` | `Views` | `["shift+tab"]` | `["shift+tab"]` | — | Cycles to previous view when Split is not active. |

Notes on compatibility & safety:
- **`isModalNonGlobalAction`:** Add `"toggle_pane_focus"` alongside `editor_*` and view-local actions so `novel studio keys migrate` does not emit false collision warnings between `toggle_pane_focus` and `next_view`/`prev_view`.
- **Unbinding `toggle_pane_focus`:** Setting `"toggle_pane_focus": []` in `studio.keybindings` lets `Tab` / `Shift+Tab` cycle views even while Split is open.
- **Inside `huh` forms:** `handleEditorKey` runs before `handleNormalKey`, so `Tab` / `Shift+Tab` continues moving between form fields.
- **Custom overrides:** Users who rebind `open_selection`, `insert`, `inspect`, `toggle_pane_focus`, `next_view`, or any `editor_*` action in `.novel.json` or `~/.config/novel/config.json` automatically override the defaults, and Which-Key / Command Palette / `?` cheatsheet reflect their bindings live.

### 5.2 UI Hints & Documentation Updates
- `renderEntityDrawer`: `"Entities in active paragraph (press K or Space v e to inspect):"` in modal mode (reflecting custom `inspect` binding via `km.DisplayShortcut(actionInspect)`).
- `subBarNavHint`: Show `Enter/i:Edit` and `Tab:View` (or `Tab:Pane` when Split is active).
- `emptyScenePrompt`: `"  (empty scene — press Enter, 'i', or 'o' to start drafting)"` in modal mode.
- `renderOnboardingTipBar` & `renderModalCheatsheet`: Reflect `Enter/i = edit`, `K = inspect`, `Tab = pane/view`.
- `renderFooterContent` (`INSERT` prose editor): Show `Alt+←/→: Word  •  Ctrl+←/→: Sent  •  Ctrl+↑/↓: ¶  •  Ctrl+S: Save  •  Esc: Cancel/Pause` (truncating cleanly on narrow terminals).
- Update `docs/STUDIO.md` to document all updated defaults, editor motions, Reference `1·Prose` visual parity, paragraph stepping, and click-to-select-paragraph.

---

## 6. Verification & Testing Plan

1. **Editor Motion Unit Tests (`pkg/studio/editor_motion_test.go`):**
   - `Alt+←/→` and `Alt+b/f` word jumps (confirming `alt+b` no longer inserts `**`, while `ctrl+b` still inserts `**`), including crossing line boundaries.
   - `Ctrl+←/→` sentence jumps across abbreviations (`Mr.`, `Dr.`, `U.S.`), dialogue quotes (`."`, `?”`), ellipses (`...`), decimals (`3.14`), Markdown emphasis (`*italic.*`), blank-line paragraph breaks, mid-sentence vs at-sentence-start behavior, and buffer edges.
   - `Ctrl+↑/↓` paragraph jumps across multi-paragraph full-scene buffers and single-paragraph buffers.
   - `Ctrl+Backspace` / `Ctrl+Delete` word deletion.
   - `activeEditorParagraph` index tracking updating Reference Auto-Sync (`RefParaIdx`) live during `EditScene` / `EditSceneClean`.
   - Custom `studio.keybindings` overrides for `editor_sentence_left`, `editor_word_left`, etc.
2. **Prose Parity & Mouse Tests (`pkg/studio/rewrite_test.go`, `pkg/studio/studio_test.go`):**
   - Reference `1·Prose` renders without inline `¶N ` prefixes, renders `"▌ "` on `RefParaIdx`, preserves inline bold/italic and `LayerEntities` highlights, centers horizontally and vertically via `centeredManuscriptOffset`, and omits the `BgPanel` wash (while `2·Feedback` and `3·Context` retain `BgPanel`).
   - Reference `1·Prose` with `[DIFF]` ON preserves `"▌ "` active-paragraph highlight alongside strikethrough `DiffRemoved` tokens.
   - Left-pane focused controls (`j`/`k`/`↑`/`↓`, `Ctrl+D`/`Ctrl+U`, `0`/`$`/`g`/`G`, `Ctrl+J`/`Ctrl+K`, `y` re-sync, Bridge Context fallback).
   - Left-click paragraph selection in Manuscript (single & split) and Reference `1·Prose` moves `ParaIdx`/`RefParaIdx` accurately without jumping scroll offset.
3. **Keybind & Migration Tests (`pkg/studio/whichkey_test.go`):**
   - `Enter` edits active paragraph (and resumes paused rewrite / starts empty scene) in modal Manuscript, follows links in Bible, opens scene in Outline, jumps to hit in Search, opens chapter in Stats, and is a safe no-op in Left Reference `1·Prose`.
   - `K`, `Space v e`, and `:inspect` inspect active paragraph's entity in Story Bible (and show a status banner when none exist).
   - `Tab` / `Shift+Tab` flips `FocusPane` when Split is open and cycles views when Split is closed; `Tab` inside `huh` forms still navigates fields.
   - Classic preset (`--keymap classic`) preserves legacy `Enter`/`i` inspect and `E` edit behavior.
   - `ResolveKeybindingList`, `DefaultKeybindings`, and `MigrateStudioKeybindings` include new actions with zero false collision warnings.
4. **Non-Interactive `--once` Visual Checks:**
   - `novel studio manuscript --once --width 120 --height 36`
   - `novel studio manuscript --compare auto --once --width 130 --height 36`
   - `novel studio manuscript --compare auto --diff --once --width 200 --height 40`
   - `novel studio reference --compare auto --once --width 100 --height 32`
5. **Full Project Gate:**
   - `mise run check` (`golangci-lint`, `govulncheck`, unit tests, pure-Go `racedetector test ./...` with `CGO_ENABLED=0`) and `go build ./cmd/novel`.
