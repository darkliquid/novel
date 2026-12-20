# Blank-Slate Drafting, Inline Scene/Chapter Breaks & In-Place Creation Design

**Date:** 2026-12-19  
**Status:** Approved Design  
**Scope:** Sub-project 2 of 3 — Structured draft break parser (NEO blank-line & Markdown breaks), persistent empty scenes and in-place storage/CLI creation, single-pane continuous drafting (`EditSceneDraft`), live break indicators, blank-slate drafting guide, and multi-scene/multi-chapter splice on save in `novel studio`.

---

## Writing Experience 3-Part Roadmap

Improving day-to-day writing ergonomics in `novel` is decomposed into three focused, independently shippable sub-projects:

1. **Sub-project 1 (PR #20):** Select, copy, paste (keyboard + mouse), and Undo/Redo in `novel studio`.
2. **Sub-project 2 (this spec):** Blank-slate drafting, continuous single-pane writing, NEO-style inline scene/chapter breaks (`\n\n\n` / `***` and `\n\n\n\n+` / `# Title`), and in-place `New Scene` / `New Chapter` / `:rename` actions.
3. **Sub-project 3 (follow-on):** First-class Front & Back Matter / Paratext (`foreword`, `epigraph`, `dedication`, `afterword`, etc.) across `book.json`/storage, Studio, narrative analytics/lint exclusion, and EPUB 3 / Markdown export.

> **Branch isolation note:** Sub-project 2 is branched off `main` independently of PR #20. New drafting and break-parsing logic is isolated in `pkg/storage/draft.go` and `pkg/studio/drafting.go` (backed by existing session + chapter version snapshots on `main`, plus setting `ed.MaxHeight = 0` in `initEditorAndPrompt`) to minimize merge friction with PR #20.

---

## 1. Overview, Root Causes & Goals

Starting a novel from scratch and creating new scenes or chapters in place currently fails for four concrete reasons in `pkg/storage` and `pkg/studio`:

1. **Inline scene and chapter breaks are silently discarded:** `ParseMarkdownParagraphs` (`pkg/storage/htmlcodec.go:322-343`) flattens multi-scene `***` parses back into a single paragraph slice, and Goldmark collapses NEO-style triple newlines (`\n\n\n` = scene break) and quadruple+ newlines (`\n\n\n\n+` = chapter break) into plain `\n\n` paragraph breaks.
2. **Empty scenes vanish on reload:** `ParseNEOHTML` (`pkg/storage/htmlcodec.go:65-88`) only appends a scene when `len(current.Paragraphs) > 0 || len(scenes) == 0`, silently dropping newly created empty trailing or middle scenes after `<p class="scene-break">***</p>`.
3. **`Space n s` (`New Scene`) is broken end-to-end:** `handlePromptKey` (`pkg/studio/editor.go:1126`) cancels whenever the prompt is empty (blocking untitled scenes), `submitNewScene` (`pkg/studio/editor.go:1340-1386`) never persists the typed title into `scenes/<ch-id>.json`, always appends to the end of the chapter instead of after the active scene, and loses focus when `ParseNEOHTML` drops the newly appended empty scene.
4. **Missing blank-slate and chapter workflows in Studio:** Studio has no `New Chapter` action (`Space n c` / `:new-chapter`), no chapter/scene rename (`Space n r` / `:rename`, `Space n t` / `:rename-scene`), no single-pane continuous full-scene drafting mode (`A` / `:draft` without Dual-Pane Reference Split), no live break preview while typing, and only a muted one-line empty-scene prompt.

### Goals
- Support **both** NEO-style blank-line breaks (`1` blank line `\n\n` = paragraph, `2` blank lines `\n\n\n` = scene break, `3+` blank lines `\n\n\n\n+` = chapter break) **and** explicit Markdown break markers (`***` / `* * *` / `---` / `___` = scene break; `# Title` = chapter break with title; optional `## Scene Title` right after a scene break) inside interactive drafting buffers without altering legacy `MarkdownToNEOHTML` or `interop.ImportMarkdownFile` semantics.
- Render subtle live break indicators (`── scene break ──` / `══ chapter break ══` ghost dividers on non-cursor blank break lines, plus a live header badge `[→ +N scene(s) · +M chapter(s)]`) in `INSERT` mode before saving.
- Preserve intentionally empty scenes across `neo-html` and `markdown` formats and add clean in-place storage/CLI primitives (`InsertSceneAfter`, `InsertChapterAfter`, `RenameChapter`, `RenameScene`, `novel chapter create --after|--before`, `novel scene create`).
- Keep `Enter`/`i` for focused paragraph editing and `o`/`O` for paragraph insertion (all honoring inline breaks on `Ctrl+S`), add single-pane continuous full-scene drafting (`A` / `<leader> b d` / `:draft` -> `EditSceneDraft`, also used automatically on 0-paragraph scenes), and display a welcoming Blank-Slate Drafting Card on empty projects/scenes.
- Upgrade `Space n s` (`:new-scene`) and add `Space n c` (`:new-chapter`) to insert immediately after the active scene/chapter, accept empty `Enter` for untitled scene / `"Chapter N"`, persist `SceneSheet` titles and shifted indices, and drop straight into `EditSceneDraft`; add `Space n r` (`:rename` / `:rename-chapter`) and `Space n t` (`:rename-scene`).

### Non-Goals
- Modifying `interop.ImportMarkdownFile` or `storage.MarkdownToNEOHTML` blank-line collapsing for external `.md` imports.
- Auto-committing files on the 3rd/4th `Enter` keystroke before `Ctrl+S` (breaks natural `Backspace` editing and multi-chapter pastes).
- Clipboard/selection/undo (PR #20) or Front/Back Matter paratext (Sub-project 3).

---

## 2. Architecture & Component Boundaries

All implementation remains pure-Go (`CGO_ENABLED=0`), uses Charm v2 (`bubbletea/v2`, `bubbles/v2`, `lipgloss/v2`), avoids mutable package globals or `init()` under `pkg/`, and adheres to `.golangci.yml` (`funlen <= 120 / 65`, `gocognit <= 25`, `golines <= 120`, `mnd`, unnamed returns, exhaustive enum switches).

### New Files
- **`pkg/storage/draft.go`** — `DraftScene`, `DraftChapter`, `DraftBreakKind`, `DraftBreakAnnotation`, `DraftBreakSummary`, `ParseDraftBlocks(raw string) ([]DraftChapter, error)`, and `InspectDraftBreaks(raw string) DraftBreakSummary`.
- **`pkg/storage/draft_test.go`** — Unit tests for `\n\n` / `\n\n\n` / `\n\n\n\n+`, `***`/`---`/`___`, `# Chapter Title` (leading rename vs mid-buffer split), `## Scene Title`, CRLF normalization, inline `*italic*`/`**bold**`/`[[entity|alias]]` preservation, and `InspectDraftBreaks` line numbers/counts.
- **`pkg/studio/drafting.go`** — `EditSceneDraft` start/pause/resume/commit flow, live break ghost-divider view post-processor & header summary formatter, blank-slate drafting card renderer, multi-scene/multi-chapter splice engine (`commitManuscriptDraft`), and in-place `submitNewScene`, `submitNewChapter`, `submitRenameChapter`, `submitRenameScene` handlers.
- **`pkg/studio/drafting_test.go`** — Unit and integration tests covering blank-slate card rendering, `A`/`:draft` single-pane continuous drafting (no Split open, dirty pause vs clean exit), live break ghost dividers + header badge, inline `\n\n\n` / `***` / `\n\n\n\n` / `# Title` splitting from both paragraph and full-scene editors (including moving trailing paragraphs and trailing chapter scenes), `Space n s` / `Space n c` (empty & titled), and `:rename` / `:rename-scene`.

### Updated Files
- **`pkg/storage/htmlcodec.go`** — Distinguish canonical NEO `<p class="scene-break">` elements (`isExplicitSceneBreakNode`) from loose `<hr>` / plain `***` in `ParseNEOHTML` so canonical breaks preserve empty scenes (`N` breaks -> `N + 1` scenes).
- **`pkg/storage/project.go`** — Pad `LoadChapter` scenes to cover persisted `SceneSheet.SceneInChap`; add `InsertChapterAfter`, `InsertSceneAfter`, `RenameChapter`, and `RenameScene`.
- **`pkg/storage/storage_test.go`** — Add tests for persistent empty scenes (leading, middle, trailing in both `neo-html` and `markdown`), `InsertChapterAfter`, `InsertSceneAfter` (including `SceneSheet` shifting), `RenameChapter`, and `RenameScene`.
- **`cmd/novel/commands/chapter_scene.go` & `cmd/novel/commands/cli_test.go`** — Add `--after` and `--before` flags to `novel chapter create` and add `novel scene create [--chapter <ch>] [--after <n>] [--title <t>]`.
- **`pkg/studio/keymap.go` & `pkg/studio/whichkey.go`** — Register `draft_scene`, `new_chapter`, `rename_chapter`, `rename_scene` in `CanonicalActions()`, `studioKeyMap`, `shortWhichKeyLabel`, and `isModalNonGlobalAction`.
- **`pkg/studio/editor.go`** — Add `EditSceneDraft` to `EditKind`, `PromptNewChapter`/`PromptRenameChapter`/`PromptRenameScene` to `PromptKind`, set `ed.MaxHeight = 0`, allow empty `Enter` for `PromptNewScene`/`PromptNewChapter` (and `PromptRenameScene`), route `commitActiveEdit` through `commitManuscriptDraft`, and wire `A`/empty-scene entry to `EditSceneDraft`.
- **`pkg/studio/render.go`** — Add `EditorBreakSummary string` to `ViewState`; render live break badge + updated hint in `renderEditorCard`; render `renderBlankSlateGuide` on empty scenes; update `EditSceneDraft` footer hint (`Esc:pause` when dirty / `Esc:cancel` when clean).
- **`pkg/studio/tui.go`** — Wire `DraftScene`, `NewChapter`, `RenameChapter`, `RenameScene` keys, `executePromptOrEditAction`, `colonCommandActionID`, and inline colon arguments (`:new-scene <title>`, `:new-chapter <title>`, `:rename <title>`, `:rename-chapter <title>`, `:rename-scene <title>`).
- **`docs/STUDIO.md`** — Document blank-slate drafting, `A` / `:draft` continuous drafting, inline NEO/Markdown scene & chapter breaks, live break indicators, `Space n s` / `Space n c` / `Space n r` / `Space n t`, and `:new-chapter`/`:rename`/`:rename-scene`.

---

## 3. Structured Draft Break Parser & Live Inspector (`pkg/storage/draft.go`)

### 3.1 Break Rules (`ParseDraftBlocks`)
Input text is normalized (`\r\n` and `\r` -> `\n`) and scanned line-by-line while tracking consecutive blank lines (`blankRun`) since the previous non-blank line:

| Pattern | Trigger | Resulting Structure |
| :--- | :--- | :--- |
| `1` blank line (`\n\n`) | `blankRun == 1` | Paragraph break within current `DraftScene` |
| `2` blank lines (`\n\n\n`) | `blankRun == 2` | **Scene break** within current `DraftChapter` |
| Standalone `***`, `* * *`, `---`, `___` | `isDraftSceneBreakLine(line)` | **Scene break** within current `DraftChapter` |
| `3+` blank lines (`\n\n\n\n+`) | `blankRun >= 3` | **Chapter break** (new `DraftChapter`, untitled unless next non-blank line is `# Title`) |
| `# Chapter Title` (single `# `, not `## `) | Line starts with `# ` | If no prose or prior breaks yet in `blocks[0]`: sets `blocks[0].Title` & `HasExplicitTitle = true` (renames active chapter). Otherwise starts a new `DraftChapter{Title, HasExplicitTitle: true}` |
| `## Scene Title` (two `## `, not `### `) | Immediately at start of a scene (before prose in that scene) | Sets `curScene.Title` (persisted to `SceneSheet.Title`) |

- Consecutive explicit break markers (e.g., `\n\n\n` immediately followed by `***`, or `\n\n\n\n` followed by `# Title`) coalesce into the stronger break (`chapter > scene`) rather than emitting duplicate empty splits.
- Trailing blank lines at EOF do **not** create spurious empty scenes or chapters unless the user explicitly wrote a trailing `***` or `# Title` break marker.
- Each scene's collected Markdown lines are converted with `MarkdownToNEOHTML` + `ParseNEOHTML` so `*italic*`, `**bold**`, and `[[entity|alias]]` / `[alias](@type:id)` links produce canonical `[]core.Paragraph` with full `EntityRefs`.

### 3.2 Live Inspector (`InspectDraftBreaks`)
- Runs a fast single-pass line scan (zero Goldmark/HTML parsing on every keystroke) returning:
  - `ExtraScenes int` (total additional scenes beyond the active scene)
  - `ExtraChapters int` (total additional chapters beyond the active chapter)
  - `LeadingChapterTitle string`
  - `Annotations []DraftBreakAnnotation` where each annotation records `{Line int, Kind DraftBreakKind, Title string}`:
    - For a `2`-blank-line scene break (`blankRun == 2` between content): annotates the 2nd blank line with `DraftBreakScene`.
    - For a `3+`-blank-line chapter break (`blankRun >= 3` between content): annotates the 3rd blank line with `DraftBreakChapter`.
    - For explicit `***`/`---`/`___` or `# Title` lines: counted in `ExtraScenes`/`ExtraChapters` (no ghost text needed since the marker itself is already visible in the buffer).

---

## 4. Persistent Empty Scenes & In-Place Storage / CLI Operations

### 4.1 Canonical `<p class="scene-break">` Persistence (`pkg/storage/htmlcodec.go`)
- Split `isSceneBreakNode(n)` into:
  - `isExplicitSceneBreakNode(n)`: `<p>` whose `class` attribute contains `"scene-break"` (the exact marker emitted by `RenderNEOHTML`).
  - `isLooseSceneBreakNode(n)`: `<hr>` or plain `<p>` whose text is `***` / `* * *` / `---` / `###`.
- In `ParseNEOHTML`:
  - Track `endedWithExplicitBreak bool`.
  - When `isExplicitSceneBreakNode(child)`: ALWAYS finalize `current` and append to `scenes`, start a fresh `newScene(...)`, and set `endedWithExplicitBreak = true`.
  - When `isLooseSceneBreakNode(child)` or plain text break: retain existing `if len(current.Paragraphs) > 0 || len(scenes) == 0` guard (`endedWithExplicitBreak = false`).
  - After the loop: append `current` if `len(current.Paragraphs) > 0 || len(scenes) == 0 || endedWithExplicitBreak`.
- Result: `RenderNEOHTML([sc1, sc2_empty])` -> `<p>...</p><p class="scene-break">***</p>` round-trips cleanly back to `2` scenes (and `[sc1_empty, sc2_empty]` -> `<p class="scene-break">***</p>` round-trips to `2` scenes), while external HTML/EPUB decorative `<hr>` elements still never generate phantom empty scenes.

### 4.2 `Project` In-Place Helpers (`pkg/storage/project.go`)
- **`LoadChapter`**: after loading `sheets`, if any sheet has `sh.SceneInChap > len(scenes)`, pad empty `core.Scene` entries up to `maxSceneInChap` (preserving empty scenes in `ProseFormatMarkdown` as well).
- **`InsertChapterAfter(afterChapterID, title string) (string, error)`**:
  - Sanitizes `title`; locates `afterChapterID` in `Manifest.ChapterOrder` (if empty, appends at end; if non-empty and missing, returns an error).
  - Inserts new chapter ID `"ch-" + shortID()` at `idx + 1`; if `title == ""`, defaults to `fmt.Sprintf("Chapter %d", idx+2)`.
  - Writes empty chapter file via `WriteFileAtomic` and persists `SaveManifest()`.
- **`InsertSceneAfter(chapterID string, afterSceneInChap int, title string) (core.Scene, error)`**:
  - Loads chapter and `SceneSheets`; clamps insertion index `insertIdx = clampRange(afterSceneInChap, 0, len(scenes))`.
  - Inserts empty `core.Scene` at `insertIdx`, renumbers all `scenes[i].SceneInChap = i + 1` and `ID = fmt.Sprintf("%s#s%d", chapterID, i+1)`.
  - Shifts existing `SceneSheet` entries with `SceneInChap > insertIdx` by `+1` (updating their `ID` to match `<chapterID>#s<newNum>`), and appends a `SceneSheet{ID, ChapterID, SceneInChap: insertIdx+1, Title: sanitizedTitle}` if `sanitizedTitle != ""` (or in `ProseFormatMarkdown` so empty scenes persist reliably).
  - Saves chapter (`SaveChapter`) and sheets (`SaveSceneSheets`).
- **`RenameChapter(chapterID, title string) error`**: verifies `chapterID` exists in `ChapterOrder`, sanitizes non-empty `title`, updates `Manifest.ChapterTitles[chapterID]`, saves manifest.
- **`RenameScene(chapterID string, sceneInChap int, title string) error`**: loads chapter & `SceneSheets`, verifies `1 <= sceneInChap <= len(scenes)`, updates or inserts `SceneSheet.Title` (allowing empty string to clear a scene title), saves sheets.

### 4.3 CLI Parity (`cmd/novel/commands/chapter_scene.go`)
- `novel chapter create [--title <t>] [--after <chapter> | --before <chapter>]`: rejects combining `--after` and `--before`; resolves target via `proj.ResolveChapter`; delegates to `InsertChapterAfter` or `CreateChapter`.
- `novel scene create [--chapter <chapter>] [--after <scene-in-chap>] [--title <t>]`: defaults `--chapter` to the last chapter and `--after` to `len(ch.Scenes)` (append); delegates to `proj.InsertSceneAfter`, outputting text or `--json`.

---

## 5. Studio Blank-Slate Guide, Continuous Drafting, Prompts & Multi-Break Splice

### 5.1 Canonical Actions & Keymap (`pkg/studio/keymap.go`, `whichkey.go`)

| Action ID | Category | Modal Default | Classic Default | `:Command` | Which-Key Label |
| :--- | :--- | :--- | :--- | :--- | :--- |
| `draft_scene` | `catEditing` | `["A", "<leader> b d"]` | `["A"]` | `:draft` | `Draft Scene` |
| `new_chapter` | `catNew` | `["<leader> n c"]` | `[]` | `:new-chapter` | `New Chapter` |
| `rename_chapter` | `catNew` | `["<leader> n r"]` | `[]` | `:rename` (alias `:rename-chapter`) | `Rename Ch` |
| `rename_scene` | `catNew` | `["<leader> n t"]` | `[]` | `:rename-scene` | `Rename Sc` |

- `new_scene` (`<leader> n s`, Classic `S`, `:new-scene`) stays canonical with its upgraded in-place behavior.
- Add `draft_scene` to `isModalNonGlobalAction` (or `modalNormalCoreKeys`? Keeping `A` in `isModalNonGlobalAction` avoids migration false positives if someone had custom `A`).

### 5.2 Single-Pane Continuous Drafting (`EditSceneDraft`) & Blank-Slate Guide
- Add `EditSceneDraft` to `EditKind`; add `isFullSceneEditMode(k)` returning `k == EditScene || k == EditSceneClean || k == EditSceneDraft` and `isManuscriptEditMode(k)` including `EditSceneDraft`.
- **Empty scene (`len(sv.Scene.Paragraphs) == 0`):**
  - Renders `renderBlankSlateGuide(pal, sv, st, colWidth)` — a clean centered card with:
    - Scene/chapter heading & word goal context
    - `Enter / i / A` -> Start writing continuously in place
    - Inline break reference: `Enter×2 (1 blank)` new ¶ · `Enter×3 (2 blanks)` or `***` new scene · `Enter×4 (3+ blanks)` or `# Title` new chapter
    - Structure controls: `Space n s` (`:new-scene`) · `Space n c` (`:new-chapter`) · `Space n r` (`:rename`)
  - Pressing `Enter`, `i`, `o`, `O`, or `A` on an empty scene opens `EditSceneDraft` in the centered single-pane editor (WITHOUT opening `SplitOpen`).
- **Non-empty scene:**
  - `Enter` / `i` opens `EditParagraph`, `o` / `O` opens `EditInsertBelow` / `EditInsertAbove` (all supporting inline breaks on save!).
  - `A` / `Space b d` / `:draft` opens `EditSceneDraft` loaded with `serializeSceneMarkdown(sv.Scene)`, cursor at end, **without** opening Dual-Pane Split.
  - Pressing `Esc` in `EditSceneDraft`:
    - If `m.editor.Value() == m.editorOriginal` (unmodified): closes immediately back to `NORMAL`, releasing the lease cleanly.
    - If modified (`m.state.EditorDirty`): pauses without discarding (`DraftPaused = true`, `[MODIFIED]` pill, resume with `Enter`/`i`/`A`, save with `Ctrl+S`/`:w`/`Space b w`, discard with `:q!`/`Space b x`).
- Set `ed.MaxHeight = 0` in `initEditorAndPrompt`.

### 5.3 Live Break Feedback in `INSERT` Mode
- On every `updateEditorLivePreview()`, call `summary := storage.InspectDraftBreaks(raw)`:
  - Format `m.state.EditorBreakSummary`: e.g. `"[→ +1 scene]"` or `"[→ +2 scenes · +1 chapter]"` (or `"[→ rename ch]"` when only a leading `# Title` is present), rendered next to the title in `renderEditorCard`.
  - Apply `renderEditorViewWithBreakGuides(pal, raw, m.editor.View(), m.editor.Width(), m.editor.Height(), m.editor.ScrollYOffset(), m.editor.Line(), summary.Annotations)`: replaces strictly empty non-cursor visual rows corresponding to blank-line break annotations with centered muted `── scene break ──` or `══ chapter break ══` ghost dividers (never altering `m.editor.Value()` and never hiding the cursor when the cursor is sitting on that line).

### 5.4 In-Place Prompts & Inline Colon Args
- Add `PromptNewChapter`, `PromptRenameChapter`, `PromptRenameScene` to `PromptKind`.
- `handlePromptKey`: allows `val == ""` for `PromptNewScene` (untitled scene), `PromptNewChapter` (auto `"Chapter N"`), and `PromptRenameScene` (clears custom scene title); keeps non-empty guard for `PromptAddComment`, `PromptNewNote`, `PromptLinkAsset`, `PromptRenameChapter`.
- `applyJumpQuery`: handles inline arguments:
  - `:new-scene [title]` -> creates immediately if title given, else opens `PromptNewScene`.
  - `:new-chapter [title]` -> creates immediately if title given, else opens `PromptNewChapter`.
  - `:rename [title]` / `:rename-chapter [title]` -> renames immediately if title given, else opens `PromptRenameChapter` pre-filled with current chapter title.
  - `:rename-scene [title]` -> renames immediately if title given, else opens `PromptRenameScene` pre-filled with current scene title.

### 5.5 Multi-Scene & Multi-Chapter Splice on `Ctrl+S` (`commitManuscriptDraft`)
When saving from any manuscript `EditKind` (`EditParagraph`, `EditInsertBelow`, `EditInsertAbove`, `EditSceneDraft`, `EditScene`, `EditSceneClean`):
1. Parse `blocks, err := storage.ParseDraftBlocks(m.editor.Value())`.
   - For `EditSceneClean` / `EditScene` / `EditSceneDraft`: reject completely empty buffers (no prose, no breaks, no leading title) with `emptyCleanSaveBanner` / `emptySceneProseBanner`.
   - For `EditParagraph` with empty buffer: preserve existing delete-paragraph splice behavior.
2. Acquire edit lease (already held on active chapter), take `ensureSessionSnapshot(proj)` + `snapshot.SaveChapterVersion(proj, ch.ID, ...)`.
3. **Chapter 0 (`blocks[0]`):**
   - If `blocks[0].HasExplicitTitle`, call `proj.RenameChapter(ch.ID, blocks[0].Title)`.
   - Split existing `ch.Scenes[scenePos]` paragraphs around the edit point into `(headParas, tailParas)` for paragraph edit modes (`EditParagraph`/`EditInsertBelow`/`EditInsertAbove`), or `(nil, nil)` for full-scene modes (`EditSceneDraft`/`EditScene`/`EditSceneClean`).
   - Build replacement scenes `repScenes` from `blocks[0].Scenes`:
     - Prepend `headParas` to `repScenes[0].Paragraphs`; append `tailParas` to `repScenes[len(repScenes)-1].Paragraphs`.
   - If `len(blocks) == 1`:
     - Splice `repScenes` in place of `ch.Scenes[scenePos]`; shift subsequent `SceneSheet`s in `ch.ID` by `len(repScenes) - 1`; write any explicit `DraftScene.Title` onto the corresponding `SceneSheet`s; save `ch.ID` & sheets; record 2D human attribution on every updated/created scene.
   - If `len(blocks) > 1` (chapter break(s) present):
     - Separate trailing existing scenes `trailingScenes := ch.Scenes[scenePos+1:]` (and their matching `SceneSheet`s!).
     - Current chapter `ch.ID` keeps `ch.Scenes[:scenePos]` + `repScenes` (renumbered + sheets saved).
     - For each extra chapter `b := blocks[1..len(blocks)-1]`:
       - Call `proj.InsertChapterAfter(prevChID, b.Title)` -> `newChID`.
       - Build `newScenes` from `b.Scenes`; on the final extra chapter, append `trailingScenes` (and migrate their `SceneSheet`s to `newChID` with updated `ChapterID`, `SceneInChap`, and `ID`!).
       - Save `newChID` and its `SceneSheet`s; record 2D human attribution on every new scene.
4. Recalculate word count (`proj.RecalcWordCount()`), reload snapshot (`m.forceReloadSnapshot()`), focus the **last newly written/created scene** (at its last paragraph if single scene, or first paragraph of last created scene if split), refresh Reference baseline if Split is open, broadcast focus, and show a clear summary banner (e.g. `"Saved Sc 2.1 (+1 scene, +1 chapter)"`).

---

## 6. Error Handling, Edge Cases & Testing Strategy

- **Empty project with 0 chapters (corrupt/trimmed `book.json`):** `Space n c` / `:new-chapter` still works when `len(m.snap.Scenes) == 0`, appending Chapter 1 and opening `EditSceneDraft` immediately.
- **Dirty paused draft guard:** Running `Space n s`, `Space n c`, `:rename`, or opening another editor while a dirty paused `EditSceneDraft` / `EditScene` / `EditSceneClean` exists displays `pausedDraftClobberGuardBanner` rather than silently discarding unsaved prose.
- **Zero-regression import compatibility:** Existing `TestInitOpenAndRoundTripNEOProject`, `FuzzHTMLCodec`, and `pkg/interop` Markdown/EPUB import tests remain 100% green.
- **Verification Gates:** `mise run check` (`golangci-lint`, `govulncheck`, `go test`, pure-Go `racedetector test -short ./...`), `mise run build`, and `--once` renders at `80x28` and `140x36`.
