# Dual-Pane Rewrite Mode & Strict Modal `novel studio` Design

**Date:** 2026-12-01  
**Status:** Draft for Review  
**Scope:** Sub-project 1 of the Draft 1 → Draft 2 Rewrite & Reviewer Feedback roadmap (Feedback Inbox & Offline Beta-Reader Packet are separate follow-on specs).

---

## 1. Overview & Goals

Rewriting a first draft into a second draft inside `novel studio` currently hits two friction points:

1. **Single-pane, paragraph-only editing:** Editing opens one paragraph at a time (`E`), replacing it in place with no side-by-side view of Draft 1 (or the pre-edit scene) and no way to continuously rewrite a full scene or do a clean-sheet rewrite.
2. **Keybinding exhaustion:** `pkg/studio/keymap.go` already binds ~56 flat keys whose meanings vary by view, leaving no clean room for Dual-Pane Rewrite, Reference controls, or future Feedback Triage without piling on fragile `Alt+` chords.

This design solves both together by:
- Introducing a **shared Reference Pane component** that runs either as the **left half of `ViewManuscript`** (in-view Dual-Pane Split) or as a **standalone multiplexer pane** (`novel studio reference`) synced via `.novel/studio-state.json`.
- Adding **Full-Scene (`EditScene`) and Clean-Sheet (`EditSceneClean`) rewrite modes** with live word-diffing, semantic paragraph alignment, new-scene bridge context, curated `darlings.json` archival, and safe pre-edit versioning.
- Overhauling `novel studio` into a **strict modal editor** (`NORMAL` / `INSERT` / `REVIEW` / `COMMAND`) with explicit **Left/Right pane focus**, a self-discoverable **`Space` Which-Key leader bar**, and a **fuzzy-searchable Command Palette (`Ctrl+P` from any view/mode, or `Space Space` in `NORMAL`)**, retiring cluttered top-level toggles and eliminating all `Alt+` chords.

### Non-Goals
- Native desktop GUI (`novel-gui`) — deferred until rewrite and review workflows are battle-tested in `novel studio`.
- Book-wide Feedback Inbox / multi-reviewer consensus triage view — Sub-project 2.
- Offline HTML beta-reader packet & DOCX Track Changes importer — Sub-project 3.
- Audiobook / TTS annotations — deprioritized.

---

## 2. Architecture & Component Boundaries

All new code remains pure-Go (`CGO_ENABLED=0`), uses official Charm v2 widgets (`bubbletea/v2`, `lipgloss/v2`, `bubbles/v2`), avoids mutable package globals, and adheres to `.golangci.yml` limits.

### New Files (`pkg/studio/`)
- **`pkg/studio/whichkey.go`** — Strict modal state (`StudioMode`), unified **Action Registry** (shared by Which-Key, Command Palette, and `:` commands), `Space` leader prefix state machine, live bottom Which-Key hint renderer, fuzzy **Command Palette** (`Ctrl+P` / `Space Space`), and `:` command parser/dispatcher.
- **`pkg/studio/diff.go`** — Pure-Go LCS word-token diff (`DiffWords`), change/word-delta calculation, and local-window Jaccard paragraph alignment (`AlignParagraph`).
- **`pkg/studio/rewrite.go`** — Reusable Reference Pane (`RefPaneState`, `BaselineRef`, lazy cached baseline chapter loader, new-scene bridge context builder, `renderReferencePane`, chapter darlings loader, and rewrite helper methods).

### Updated Files
- **`pkg/studio/state.go`** — Add `ViewReference ViewMode = "reference"` (aliases `"ref"`, `"compare"`) to `ParseViewMode`.
- **`pkg/studio/keymap.go`** — Strict modal `NORMAL` core bindings (~15 universal keys) + `Space` leader bindings, with `studio.keybindings` config override support for both single keys and space-separated leader paths (e.g. `"space r s"`).
- **`pkg/studio/editor.go`** — Add `EditScene` and `EditSceneClean`, pause-without-discarding (`Esc` → `NORMAL` with persistent draft buffer), empty clean-sheet guard, `SaveChapterVersion` on save, and `darlings.json` archival.
- **`pkg/studio/render.go`, `pkg/studio/tui.go`, `pkg/studio/mouse.go`, `pkg/studio/snapshot.go`** — Embed `renderReferencePane` in Split `ViewManuscript` and full-width `ViewReference`, width-driven right-pane outer margin, independent `refViewport`, Follow sync for `ViewReference`, mode pill + Which-Key bar rendering, and mouse click/wheel routing across both panes.
- **`pkg/studio/layouts.go`** — Add `PresetRewrite = "rewrite"` (3-pane: Agent + Reference + Manuscript) for `herdr`, `tmux`, and `zellij`.
- **`pkg/core/types.go`** — Add optional `KeymapPreset string` (`"modal"` default, `"classic"` opt-in) to `StudioConfig`.
- **`cmd/novel/commands/studio.go`** — Accept `reference` view argument, add `--compare <auto|pre-edit|snapshot>`, `--diff`, and `--keymap <modal|classic>` flags, expose `--preset rewrite`, and add `novel studio keys [list|export|migrate]` subcommands.
- **`docs/STUDIO.md`** — Document the strict modal interaction model, Which-Key menus, Dual-Pane Rewrite, and `novel studio reference`.

---

## 3. Strict Modal Interaction Model

### 3.1 Four Explicit Modes
The left edge of the bottom status bar always displays a theme-colored mode pill:

| Mode | Purpose | Entry | Exit |
| :--- | :--- | :--- | :--- |
| **`NORMAL`** | Default browsing, navigation, pane focus, leader menus, and inspection | Default / `Esc` | `i`, `o`, `O`, `v`, `:`, `/`, `Space` |
| **`INSERT`** | Typing in a prose editor (paragraph, full-scene, clean-sheet) or editing a `huh` form | `i`, `o`, `O`, `Space r w`, `Space r c` | `Esc` → `NORMAL`; `Ctrl+S` saves |
| **`REVIEW`** | Fast single-key paragraph tagging (`s` SLOW, `u` CONFUSING, `y` CLUNKY, `c` comment, `r` resolve, `x` clear, `n`/`p` next/prev tag, `j`/`k` move) | `v` / `Space c v` | `Esc` / `v` → `NORMAL` |
| **`COMMAND`** | Unified command/jump prompt (`:`), fuzzy **Command Palette** (`Ctrl+P` / `Space Space`), and search input (`/`) | `:`, `Ctrl+P`, `Space Space`, or `/` | `Enter` runs / `Esc` restores prior mode |

#### Pause-Without-Discarding (`INSERT` → `NORMAL` During Rewrites)
- In **Full-Scene (`EditScene`)** and **Clean-Sheet (`EditSceneClean`)** modes, pressing `Esc` drops from `INSERT` to `NORMAL` **without closing or discarding the open draft buffer**.
- The right pane remains in draft view with a `[MODIFIED]` badge in its header while the cooperative chapter lease stays held.
- While paused in `NORMAL`, the user can switch focus to the left Reference Pane (`Ctrl+H` or click), scroll Draft 1, inspect `2·Feedback`, resolve a comment, or switch to Story Bible and come back — then press `i` to resume typing at the exact cursor position.
- Saving (`Ctrl+S` in `INSERT`, or `Space b w` / `:w` in `NORMAL`) commits the scene, releases the lease, and returns to clean Manuscript reader view.
- Discarding (`Space b x` / `:q!`) prompts for confirmation when modified (`Press y to discard unsaved rewrite, any other key to keep`).
- Attempting to switch scenes (`]`/`[`, `}`/`{`, `:ch2`) or quit (`q`) while a full-scene draft has unsaved modifications displays an inline guard banner (`Unsaved rewrite — :w to save or :q! to discard`) instead of silently dropping text.
- For quick single-paragraph edits (`i` on a paragraph when not in full-scene rewrite, `o`, `O`) and `huh` forms, `Ctrl+S` saves & closes immediately; `Esc` cancels immediately if unmodified or requires a second `Esc` if modified.

### 3.2 Tiny Universal `NORMAL` Keymap
Consistent across every view, with **zero `Alt+` chords**:

| Keys | Action |
| :--- | :--- |
| `j` / `k` (`↓` / `↑`) | Next / previous paragraph, list item, feedback item, or viewport line (in Reference Prose) |
| `Ctrl+D` / `Ctrl+U` (`PgDn` / `PgUp`) | Page down / up in focused pane |
| `0` / `$` (`Home` / `End`) | Start / end of active scene |
| `g` / `G` | Start / end of novel (or top / bottom of focused pane/list) |
| `]` / `[` | Next / previous scene *(when Reference Pane is focused: cycle baseline snapshot; in Bible: next/prev linked entity)* |
| `}` / `{` | Next / previous chapter |
| `)` / `(` | Next / previous act |
| `Ctrl+H` / `Ctrl+L` | Focus Left / Right pane in Split view *(also works by clicking either pane)* |
| `i` | Enter `INSERT` (resume active rewrite draft, edit active paragraph, or open Bible/Outline form) |
| `o` / `O` | Insert new paragraph below / above (enters `INSERT`) |
| `v` | Enter `REVIEW` mode |
| `Enter` | Inspect hovered entity / follow link / open selected chapter or hit |
| `:` / `/` | Enter `COMMAND` prompt / Search input |
| `Ctrl+P` | Open fuzzy **Command Palette** *(works from ANY view and ANY mode, including `INSERT` and `REVIEW`)* |
| `Space` | Open **Which-Key** leader menu (`Space Space` also opens Command Palette) |
| `?` | Toggle full keybinding help overlay |
| `q` | Quit (guarded if unsaved rewrite buffer exists) |

**Context-local keys when Left Reference Pane (or `ViewReference`) is focused in `NORMAL`:**
- `1` / `2` / `3`: Switch Reference tab (`Prose` / `Feedback` / `Context`)
- `d`: Toggle word-level diff on `1·Prose`
- `y`: Toggle paragraph auto-sync
- `r`: Resolve selected open comment in `2·Feedback`
- `[` / `]`: Cycle baseline snapshot (`latest` → older snapshots → `pre-edit`)

**Context-local keys in Bible / Outline / Stats (retained for ergonomic browsing):**
- `x`: Expand/collapse Bible links panel or Stats chapters
- `m`: Toggle Outline Corkboard or Stats sub-tab (`Overview` ↔ `Trends & Snapshots`)
- `Backspace`: Bible link history back

### 3.3 `Space` Which-Key Leader Bar
Pressing `Space` in `NORMAL` enters a lightweight leader state (`LeaderRoot` → `LeaderGroup`) and renders a compact multi-column **Which-Key hint bar** anchored above the footer. Pressing `Esc` or an unbound key cancels cleanly.

| Prefix | Group | Sub-keys & Actions |
| :--- | :--- | :--- |
| `Space Space` | **Palette** | Open fuzzy Command Palette |
| `Space r` | **Rewrite** | `s` toggle split · `w` full-scene rewrite · `c` clean-sheet rewrite · `d` toggle diff · `y` toggle auto-sync · `b` cycle baseline · `k` stash active ¶ to `darlings.json` · `1`/`2`/`3` ref tabs |
| `Space v` | **Views** | `m` Manuscript · `b` Story Bible · `o` Outline · `s` Stats · `f` Search · `r` Reference |
| `Space l` | **Layers** | `e` entities · `a` attribution · `c` comments · `t` tags · `l` lint · `z` zen · `s` spine rail · `w` cycle width · `+`/`-` widen/narrow · `f` follow |
| `Space c` | **Comments** | `a` add comment · `r` resolve open comment · `v` review mode · `n`/`p` next/prev tagged ¶ |
| `Space n` | **New** | `s` new scene · `n` new Story Bible note |
| `Space b` | **Buffer** | `w` save draft · `x` discard draft · `r` reload from disk |

### 3.4 Fuzzy Command Palette & Unified Action Registry (`Ctrl+P` / `Space Space`)
Every studio action is declared once in a single **Action Registry** (`ActionSpec{ID, Category, Title, Keywords, Shortcut, Command, Available, Run}`), ensuring zero drift between Which-Key hints, the Command Palette, and `:` commands:
- **Global access from ANY view and ANY mode:** Pressing `Ctrl+P` (in `NORMAL`, `INSERT`, or `REVIEW`) — or `Space Space` in `NORMAL` — opens a centered, surface-styled **Command Palette** card without losing editor state or unsaved prose.
- **Fuzzy matching & ranking:** Pure-Go fuzzy subsequence scorer over `Category + Title + Keywords` (preferring word-boundary & contiguous matches). Displays each matching action with its category pill, title, and right-aligned shortcut hint (reflecting any user `studio.keybindings` overrides).
- **Dynamic entries:** In addition to static studio actions, the palette dynamically includes theme presets (`Theme: Catppuccin`, `Theme: Nord`, …) and available snapshots (`Compare Snapshot: <name>`) so you can fuzzy-find a snapshot or theme without typing syntax.
- **Navigation & dismissal:** Live `textinput.Model` query, `↓`/`↑` (or `Ctrl+J`/`Ctrl+K`, `Ctrl+N`/`Ctrl+P`) to move selection, `Enter` to execute (restoring prior mode unless the action itself changes mode, e.g. entering `INSERT` or `REVIEW`), `Esc` to dismiss cleanly back to your exact prior mode/cursor. Mouse click executes a row; mouse wheel scrolls the list.

### 3.5 Unified `:` Command Bar
Extends the existing Quick-Jump parser (`start`, `end`, `ch2`, `2.1`, `#5`, `act2`, `p8`, `slow`, `confusing`, `clunky`, `zen`, `theme:<name>`) with explicit rewrite & buffer commands backed by the same Action Registry:
- `:split` / `:nosplit` — Enable/disable Dual-Pane Split
- `:rewrite` — Start Full-Scene Rewrite (`EditScene`)
- `:clean` — Start Clean-Sheet Rewrite (`EditSceneClean`)
- `:compare <auto|pre-edit|latest|snapshot-prefix>` — Pin Reference baseline (and open Split in Manuscript view)
- `:diff` — Toggle word-level diff
- `:darling` — Archive active paragraph to `darlings.json`
- `:w` — Save active rewrite draft
- `:q!` — Discard active rewrite draft

### 3.6 Full Configurability (`studio.keybindings`)
Every single binding in the strict modal system — `NORMAL` motions, pane focus, mode entry, `REVIEW` tags, `INSERT` save/format, `command_palette`, the `leader` key itself, and every action in the Action Registry — is editable and assignable via `studio.keybindings` in `.novel.json` (project) or `~/.config/novel/config.json` (global), with the sane default set above applied automatically whenever no config entry exists:
- **Unified format:** Each action ID maps to a list of key or sequence strings (e.g., `"toggle_split": ["<leader> r s"]`, `"command_palette": ["ctrl+p", "<leader> <leader>"]`, `"leader": ["space"]`).
- **`<leader>` expansion:** Sequences written with `<leader>` resolve automatically against the configured `leader` key — so setting `"leader": [","]` rebinds the entire Which-Key tree to `,` in one line.
- **Free promotion & demotion:** Any leader action can be assigned a direct top-level key (e.g., `"toggle_split": ["D"]`), and any direct key can be moved into a leader sequence (or disabled with `[]`).
- **Dynamic UI sync:** Both the **Which-Key leader tree** and the **Command Palette** shortcut column are built dynamically from the resolved keymap at startup, so on-screen hints always match the user's config. `DefaultKeybindings()` exports the full canonical action-ID map with defaults.

### 3.7 Config Migration, Classic Preset & Onboarding
Because switching from flat shortcuts to the strict modal scheme is a breaking interaction change for existing users, `novel` ships built-in porting and learning aids:
- **Opt-In Classic Preset (`studio.keymapPreset` / `--keymap`):** Defaults to `"modal"`, but users can set `"keymapPreset": "classic"` in `.novel.json` or `~/.config/novel/config.json` (or pass `--keymap classic`) to retain the classic flat defaults (`e/a/c/t/l/E/J/1-5/...`) while still getting Dual-Pane Rewrite, the fuzzy Command Palette (`Ctrl+P`), and `:` commands.
- **Automatic Action-ID Aliasing:** Existing `studio.keybindings` overrides continue to work without silent breakage — legacy action IDs (such as `"edit"` → `"insert"`, `"jump"` → `"command"`) resolve via an explicit alias table, and any conflict against new modal bindings displays a non-blocking startup notice pointing to `novel studio keys migrate`.
- **Built-In CLI Migration & Inspection (`novel studio keys`):**
  - `novel studio keys list` — Lists every canonical action ID, its active resolved binding (marking overrides vs. defaults), and its Command Palette label.
  - `novel studio keys export [--preset modal|classic]` — Emits a ready-to-edit JSON `studio.keybindings` template.
  - `novel studio keys migrate [--project | --global] [--dry-run] [--preset modal|classic]` — Reads the target config, writes a `.bak` backup atomically, rewrites legacy action IDs to canonical IDs, reports any key collisions with the new modal core, and optionally pins `keymapPreset`.
- **Gentle Retired-Key Hints (In-App Muscle-Memory Retraining):** In `"modal"` `NORMAL` mode, pressing an unbound key that belonged to the classic scheme (e.g., `e`, `a`, `c`, `t`, `l`, `w`, `f`, `E`, `J`, `T`, `1`–`5` outside Reference Pane) does not fail silently — it displays a concise status-bar pointer to the new location (e.g., `Entities moved to Space l e (or Ctrl+P · :entities)`). If the user explicitly rebound that key in config, their binding runs normally with no hint.
- **Upgraded `?` Cheatsheet & One-Time Tip:** The `?` overlay groups bindings by mode (`NORMAL` / `INSERT` / `REVIEW` / `COMMAND`) and `Space` leader groups with a compact *"Moved from Classic"* quick-reference footer. Interactive startup shows a subtle dismissible tip (`Space = menus · Ctrl+P = palette · i = edit · ? = help`) until the user invokes one of them (never rendered in `--once` mode).

### 3.8 Mouse Support
All mouse actions remain first-class:
- Clicking inside the Left or Right pane switches pane focus immediately (and clicking the right editor pane while a draft is open resumes `INSERT`).
- Clicking the Reference Pane's `1·Prose` / `2·Feedback` / `3·Context` header tabs switches tabs directly.
- Clicking any row in the Command Palette executes that action; wheel scrolling scrolls the palette list.
- Mouse wheel scrolls whichever pane the cursor is over independently (scrolling over the left pane pauses auto-sync for that scene without touching right-pane scroll).

---

## 4. Reference Pane & Dual-Pane Layout

### 4.1 Single Reusable Component (`RefPaneState` + `renderReferencePane`)
The same component renders in two modes:
1. **In-View Split (`ViewManuscript` with `SplitOpen == true`):** Occupies the left half of the body; live Manuscript reader or full-scene `textarea` occupies the right half.
2. **Standalone Multiplexer Mode (`novel studio reference` / `ViewReference`):** Renders full-width in its own process. With Follow mode (`f`, default ON), it watches `.novel/studio-state.json` on the 500ms tick loop and tracks the active scene and paragraph cursor of any sibling `novel studio manuscript` pane (or MCP mutations), recomputing its diff against the updated on-disk scene automatically.

### 4.2 Three Reference Pane Tabs
1. **`1·Prose`:**
   - Subheader shows baseline pill (`snap: <ts> (<kind>)` or `pre-edit`), live word delta (`1,240w → 1,085w (-155w)`), and change ratio (`64% changed`), plus `[DIFF]` and `[SYNC]` badges when active.
   - Displays clean stripped prose (with paragraph index markers `¶1`, `¶2`, …) and optional inline word-diff highlights.
2. **`2·Feedback`:**
   - Lists all **open** comments and review tags anchored to the current scene (plus chapter-level notes pinned at top), grouped by paragraph order.
   - Displays concise author/kind badges (`[human]`, `[ai]`, `[SLOW]`, `[CONFUSING]`, `[CLUNKY]`, `[CONFLICT]`), quoted anchor snippet, body, and `SuggestedReplace` if present.
   - Selectable cursor (`j`/`k` when Left Pane focused) + `r` to resolve the selected comment directly via `comments.ResolveComment` without leaving Split mode.
3. **`3·Context`:**
   - Top section: Active scene's **Dramaturgy Sheet** (`POV`, `Goal`, `Conflict`, `Turn`, `Change`, `Polarity`, `Summary`).
   - Bottom section: Chapter **Darlings** loaded lazily from `darlings.json` (filtered to the active chapter first, with other chapters expandable/listed below), showing timestamp and clean text so cut gems can be consulted while rewriting.

### 4.3 Responsive Layout & Ultrawide Right-Margin Rule
- **Minimum Split Width (`minSplitWidth = 100` cols):**
  - If `Width < 100`, toggling Split is declined gracefully with a status banner: `terminal too narrow for split (<100 cols) — widen or run 'novel studio reference' in another pane`.
  - If an already-open Split window is resized below `100` cols, the view temporarily renders single-pane with a compact `[split paused: <100c]` pill and restores Split automatically when widened.
- **50/50 Split Geometry (`Width >= 100`):**
  - Left and right panes split available width evenly separated by a 2-column surface gutter, each with its own right-edge scrollbar (`┃`/`│`).
  - Active pane header renders in the theme's accent surface; inactive pane header renders in the muted surface.
- **Width-Driven Right-Pane Outer Margin:**
  - In Split reader mode, the right pane computes its own prose column width and checks whether `rightPaneWidth` has enough room beyond the prose column for the outer margin (`>= minProseWidth + minSideTagMargin + proseGutterWidth`, respecting user column width).
  - On standard widths (`100–160` cols), the right pane uses its full width for clean prose (since feedback lives in `2·Feedback`).
  - On **ultrawide terminals** (e.g., `>= 180` cols where the right pane is `>= 90` cols and has margin slack), the outer right-hand margin annotations (`comments`, `tags`, `attribution`) render automatically alongside paragraphs just like single-pane wide mode.
- **Spine & Zen Interaction:** Opening Split auto-collapses the Spine rail (`Space l s`); enabling Zen (`Space l z`) temporarily hides Split chrome/pane and restores it when leaving Zen.

---

## 5. Baseline Resolution, Bridge Context, Diffing & Paragraph Sync

### 5.1 Baseline Sources (`BaselineRef`)
- **`auto` (default):** Resolves to the newest snapshot returned by `snapshot.ListSnapshots(proj)`. If no snapshots exist, automatically resolves to `pre-edit`.
- **`pre-edit`:**
  - Inside an interactive editing session, captures the chapter's original scenes in memory before the first edit **and** writes a chapter version via `snapshot.SaveChapterVersion(proj, ch.ID, "studio-rewrite")` on save.
  - When resolving `pre-edit` from disk (including in a standalone `novel studio reference --compare pre-edit` process), loads the latest saved file from `.novel/versions/<chapterID>/` via `snapshot.LatestChapterVersion` (falling back to the current chapter with a `pre-edit (unchanged)` badge if no prior version exists yet).
- **Pinned Snapshot (`--compare <name>`, `:compare <name>`, or `[`/`]` cycling):** Matches exact snapshot directory name or unambiguous prefix/kind, staying pinned across chapter/scene navigation and disk reloads for the whole session. If a pinned snapshot is later deleted on disk, falls back gracefully to `auto` with a status warning.

### 5.2 Lazy Baseline Cache & Scene Matching
- Baseline chapter HTML/Markdown is parsed **only when Split or `ViewReference` is active**, cached in `Model` keyed by `(baselineKey, chapterID)` and invalidated only when `baselineKey` changes (or `.novel/versions/<chapterID>/` mtime changes for `pre-edit`). Zero overhead on normal single-pane viewing or 500ms tick polling.
- Chapters match by NEO's stable `ChapterID`; scenes match by 1-based `SceneInChap`.

### 5.3 New-Scene Bridge Context
When the active scene does **not** exist in the resolved baseline (e.g., a newly inserted bridging scene in Draft 2, or a brand-new chapter):
- Instead of showing an empty error panel, `1·Prose` renders **Bridge Context** pulled from the **live manuscript's** neighboring scenes:
  - **Preceding scene tail:** Last 3 paragraphs of the immediately preceding scene (across chapter boundary if at Scene 1 of Chapter N > 1), headed with `← End of Ch X.Y`.
  - **Centered divider banner:** `─── [ NEW SCENE HERE · Ch A.B ] ───`.
  - **Following scene head:** First 3 paragraphs of the immediately following scene (across chapter boundary if at the last scene of a chapter), headed with `→ Start of Ch Z.W`.
- If the book currently has only this single scene (no preceding or following scene), displays a clean `New scene (no surrounding scenes yet)` note.

### 5.4 Pure-Go Word-Level Diff (`pkg/studio/diff.go`)
- `DiffWords(baselinePlain, livePlain string) DiffResult`:
  - Tokenizes prose into word/whitespace/punctuation runs preserving exact original spacing.
  - Runs a bounded pure-Go Myers/LCS diff per aligned paragraph pair (or scene-level fallback for small scenes) so even 5,000-word scenes compute in a few milliseconds without external packages.
  - Returns styled baseline spans (`DiffKept`, `DiffRemoved`) plus metrics (`BaselineWords`, `LiveWords`, `WordDelta`, `ChangedPct`).
- **Live buffer diffing:** When `EditScene` or `EditSceneClean` is open on the right and diff is ON, `DiffWords` compares the baseline against the **live `textarea` buffer** (debounced/recomputed cleanly on edits), so the writer can immediately see which Draft 1 beats/lines are still unaddressed vs. already rewritten.

### 5.5 Semantic Paragraph Alignment & Non-Fighting Scroll
- `AlignParagraph(baselineParas []string, livePara string, liveIdx, liveTotal int) int`:
  - Normalizes tokens (lowercased alphanumeric words, ignoring short stopwords) and computes Jaccard similarity against baseline paragraphs within a local window around the proportional index (`±4` paragraphs).
  - If the best Jaccard score exceeds `0.18`, returns that baseline paragraph index; otherwise falls back to proportional index mapping (`liveIdx * len(baselineParas) / max(1, liveTotal)`).
- **Non-fighting scroll:** Auto-sync (`RefAutoSync`, default ON) updates `refViewport` offset whenever the right paragraph cursor (or Follow `FocusState.ParagraphIdx`) moves. The moment the user manually scrolls the left pane (`j`/`k`/`Ctrl+D`/`Ctrl+U`/mouse wheel), `refManualScroll` flips true for the current scene so auto-sync never snaps back. Changing scenes or toggling `y` / `Space r y` re-engages auto-sync.

---

## 6. Full-Scene & Clean-Sheet Editing, Save Safety & Darlings

### 6.1 Full-Scene Editor Lifecycle (`pkg/studio/editor.go`)
- **`EditScene` (`Space r w` / `:rewrite`):**
  - Acquires cooperative chapter lease (`acquireEditLease(sv.ChapterID)`).
  - Auto-opens Split if `Width >= 100` and not already open.
  - Serializes every paragraph of the active scene via `storage.HTMLParaToMarkdown` joined by `\n\n` into `m.editor` (`textarea.Model`), records `editorOriginal` (for dirty checks), focuses right pane, and enters `ModeInsert`.
- **`EditSceneClean` (`Space r c` / `:clean`):**
  - Same lease + auto-split setup, but initializes `m.editor` to `""` (empty) with a subtle placeholder (`Clean-sheet rewrite — Draft 1 is on the left. Esc to browse left pane, Ctrl+S to save.`) while preserving the scene's pre-edit text in `preEditCache` so the left pane always has the original scene visible even if no snapshot exists.

### 6.2 Save Pipeline & Guards
On `Ctrl+S` (in `INSERT`) or `Space b w` / `:w` (in `NORMAL`):
1. **Empty Clean-Sheet Guard:** If `EditMode == EditSceneClean` and `strings.TrimSpace(m.editor.Value()) == ""`, refuse to save and show `"Clean-sheet buffer is empty — write prose first or :q! to cancel"`.
2. **Pre-Edit Safety Backups:**
   - Call `ensureSessionSnapshot(proj)` (creates one NEO snapshot per studio session if not already taken).
   - Call `snapshot.SaveChapterVersion(proj, ch.ID, "studio-rewrite")` before writing the modified chapter so `.novel/versions/<chID>/` reflects the exact pre-edit chapter for standalone `novel studio reference --compare pre-edit` panes.
3. **Parse & Atomic Write:**
   - Parse the full scene via `storage.ParseMarkdownParagraphs(m.editor.Value())` (which also applies UTF-8 sanitization on save).
   - Replace `ch.Scenes[scenePos].Paragraphs`, recompute `PlainText`, `HTML`, and `WordCount`, call `proj.SaveChapter(ch.ID, scenes)`, and call `proj.RecalcWordCount()`.
4. **2D Attribution:**
   - Call `attribution.RecordDiff(proj, author, ch.ID, sceneID, beforePlain, afterPlain, core.ModeHuman)` so unchanged sentences retain prior attribution, edited AI sentences become `human_edited_ai`, and new sentences stamp as `human`.
5. **Cleanup & Broadcast:**
   - Clear `EditMode`, release cooperative lease, rebuild `DataSnapshot`, re-anchor cursor safely, and broadcast updated `.novel/studio-state.json` so sibling panes (`novel studio reference`, `novel studio bible`, MCP `studio_status`) refresh immediately.

### 6.3 Curated Darlings Archival (`Space r k` / `:darling`)
- In `NORMAL` Manuscript mode, archives the active paragraph via `snapshot.RecordDarling(proj, sv.ChapterID, sv.ChapterTitle, p.HTML, p.PlainText)` without deleting it destructively (so you can stash a favorite line before rewriting or cutting it), immediately refreshes the `3·Context` darlings list, and shows `"Archived ¶N to darlings.json"`.

---

## 7. CLI & Multiplexer Integration

### `cmd/novel/commands/studio.go`
- Positional view argument now accepts: `manuscript | bible | outline | stats | search | reference` (aliases `ref`, `compare`).
- New flags on `novel studio`:
  - `--compare <auto|pre-edit|latest|snapshot>` — Sets baseline ref; on `manuscript` also starts with Dual-Pane Split enabled.
  - `--diff` — Starts with Reference Pane word-level diff enabled.
  - `--keymap <modal|classic>` — Overrides `studio.keymapPreset` for this invocation.
- New subcommand group `novel studio keys`:
  - `novel studio keys list` — Print active resolved keymap and overrides.
  - `novel studio keys export [--preset modal|classic]` — Print starter `studio.keybindings` JSON.
  - `novel studio keys migrate [--project | --global] [--dry-run] [--preset modal|classic]` — Port legacy configs cleanly with `.bak` backup and collision report.

### `pkg/studio/layouts.go`
- New preset **`rewrite`** (`novel studio layout <herdr|tmux|zellij> --preset rewrite`):
  - **Pane 1 (Left):** Agent pane (`--agent claude|codex|shell|...`)
  - **Pane 2 (Middle):** `novel studio reference --compare auto` (Follow ON)
  - **Pane 3 (Right):** `novel studio manuscript` (Follow ON)
- Uses `ResolveNovelBinaryPath()` and verified CLI schemas for `herdr`, `tmux`, and `zellij`.

---

## 8. Verification & Testing Plan

1. **Unit Tests (`pkg/studio/`):**
   - `diff_test.go`: `DiffWords` exact keep/remove tokens, punctuation/spacing preservation, word delta & change percentage, empty baseline/live edge cases; `AlignParagraph` exact match, split-paragraph match, rewritten proportional fallback.
   - `rewrite_test.go`: `BaselineRef` resolution (`auto` → latest snapshot, `auto` → `pre-edit` fallback when no snapshots, pinned snapshot prefix matching, missing snapshot fallback); New-Scene Bridge Context (mid-chapter, chapter-start cross-chapter tail, chapter-end cross-chapter head, single-scene book); lazy cache hit/invalidation; `darlings.json` archival and loading.
   - `whichkey_test.go`: Strict modal transitions (`NORMAL` ↔ `INSERT` ↔ `REVIEW` ↔ `COMMAND`), `Space` leader tree navigation & cancellation, fuzzy **Command Palette** (`Ctrl+P` from `NORMAL`/`INSERT`/`REVIEW`, fuzzy scoring & dynamic snapshot/theme entries, `Esc` restoring prior mode & unsaved buffer), `:` command parsing, custom `studio.keybindings` overrides (`<leader>` remapping, promoting a leader action to a direct key, disabling with `[]`, dynamic Which-Key & Palette hint sync), `"classic"` preset & legacy action-ID aliasing, retired-key status hints (suppressed when rebound), `novel studio keys migrate` dry-run/write/`.bak` backup/collision reporting, pause-without-discarding (`Esc` → `NORMAL` → `Ctrl+H` → `Ctrl+L` → `i`), dirty-buffer guards on scene switch/quit/empty clean-sheet.
   - `studio_test.go`: Full-scene & clean-sheet save pipeline (lease acquisition, `SaveChapterVersion`, `SaveChapter`, `attribution.RecordDiff`, `ViewReference` Follow sync on `.novel/studio-state.json` updates, mouse focus & tab clicks).
   - `layouts_test.go`: Verify `PresetRewrite` output for `tmux`, `zellij`, and `herdr`.
2. **Non-Interactive `--once` Visual Verification:**
   - `novel studio manuscript --compare auto --once --width 80 --height 28` (narrow graceful fallback)
   - `novel studio manuscript --compare auto --diff --once --width 130 --height 36` (standard 50/50 split)
   - `novel studio manuscript --compare auto --once --width 200 --height 40` (ultrawide split with right-pane outer margin visible)
   - `novel studio reference --compare auto --diff --once --width 100 --height 32` (standalone multiplexer pane)
3. **Full Project Gate:**
   - `mise run check` (`golangci-lint`, `govulncheck`, unit tests, pure-Go `racedetector test ./...` with `CGO_ENABLED=0`) and `go build ./cmd/novel`.
