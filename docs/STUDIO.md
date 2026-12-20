# `novel studio` — Terminal-Centric Companion Viewer

![novel studio TUI Demo](demo/studio-demo.gif)

*Recorded via `mise run studio-demo` ([MP4](demo/studio-demo.mp4) · [Asciinema `.cast`](demo/studio-demo.cast)).*

`novel studio` is a lightweight, single-view Bubble Tea v2 terminal UI designed to run alongside your AI agent or editor inside a split-pane terminal multiplexer (`herdr`, `tmux`, or `zellij`).

Rather than turning `novel` into a monolithic multi-pane IDE, **`novel studio` embraces the Unix philosophy**:

- **Each `novel studio` process renders one focused view** (`manuscript`, `bible`, `outline`, `stats`, `search`, `reference`, or `matter`).
- **Your multiplexer owns the pane layout**—run a 2-pane Companion (Agent + Manuscript), a 3-pane Writer's Room (Agent + Manuscript + Bible), or a 3-column Rewrite workspace (Agent + Reference + Manuscript).
- **Zero-daemon coordination via `.novel/studio-state.json`**: MCP tool calls and studio panes read/write `.novel/studio-state.json` atomically so views stay in sync automatically without background sockets or tight coupling to your agent harness.

---

## Quick Start

```bash
# Single focused view (defaults to manuscript, modal keymap)
novel studio

# Launch a specific single view for a dedicated pane
novel studio manuscript
novel studio bible
novel studio outline
novel studio stats
novel studio search
novel studio reference
novel studio matter

# Dual-Pane Rewrite (manuscript + inline reference) or standalone Reference Pane
novel studio manuscript --compare auto --diff
novel studio reference --compare pre-edit --diff
novel studio reference --compare <snapshot>

# Override keymap preset or native image preview mode for a session
novel studio manuscript --keymap classic
novel studio bible --image-preview auto   # auto (default) | kitty | halfblock | off

# Print a single non-interactive frame (useful for scripts or snapshots)
novel studio manuscript --once --layers entities,attribution,comments --column-width 120
novel studio reference --compare auto --diff --once --width 100 --height 32

# Inspect, export, or migrate keybindings
novel studio keys list
novel studio keys export --preset modal
novel studio keys migrate --dry-run
```

---

## Layout, Centering & Progress Strip

- **Full-Width UI Chrome & Centered Reading Column:** Top navigation tabs, layer pills, dividers, multi-level progress strip, and footer controls span the full terminal width. Your active reading viewport is **horizontally centered** on wide screens while keeping prose inside the column **left-aligned**.
- **Dynamic Surface Width Scaling (`--column-width` / `Space l w` / `Space l +` / `Space l -`):** Split views (**Bible**, **Outline**, **Stats**, **Search**, **Matter**) dynamically scale to fill the terminal width by default, while **Manuscript** keeps your reading column centered (`80` or `120`). Pressing **`Space l w`** (cycles `80 → 120 → full`) or **`Space l +`** / **`Space l -`** (10-column increments) resizes the active view dynamically.
- **Mouse Support & Scrollbars:** Left-click top tabs (`1:Manuscript`–`7:Matter`), Stats sub-tabs, Reference sub-tabs (`1·Prose`, `2·Feedback`, `3·Context`), split panes (to switch Left/Right focus), any paragraph in Manuscript or Reference `1·Prose` (to move the `▌ ` cursor directly to it without jumping scroll), `col:` / `follow:` badges, layer toggles, list rows (including wide-mode `7:Matter` index rows), Command Palette rows, Story Bible relationship branches, and Story Bible asset rows (click once to select and preview its inline thumbnail, click again to open the Lightbox; click outside the Lightbox to close). In **`INSERT`** mode, left-click places the cursor inside wrapped prose, left-drag selects text (with top/bottom edge auto-scroll), and middle-click pastes from the clipboard (replacing any active selection). In read-only **Manuscript**, **Reference `1·Prose`**, and **Story Bible** dossiers, column-aware left-drag selects and highlights only the prose reading column—excluding `"▌ "` gutters, right-margin annotations, scrollbars, and adjacent split panes—with edge auto-scroll, and auto-copies clean prose to the OS clipboard + OSC 52 on release without breaking single-click navigation (`Esc` clears the selection highlight). Scroll with the mouse wheel over Manuscript prose, Reference panes, `7:Matter` sections, Story Bible directories/dossiers/relationship trees, Outline lists, Stats lists, Search results, and the Asset Lightbox—scrollable Manuscript, Reference, Story Bible, Outline, Stats, Search, and Lightbox regions display a right-edge `┃`/`│` scrollbar indicator.
- **Borderless Surface Blocks & Configurable Derived Themes:** Panels and full-bleed toolbars use clean gutter separation and solid surface tones derived mathematically from a few seed colors (`midnight`, `catppuccin`, `nord`, `gruvbox`, `tokyo-night`, `rose-pine`, or custom hex overrides via `studio.theme` in `.novel.json` / `config.json`). Switch themes live via the Command Palette (`Ctrl+P` → type `theme`) or unified command bar (`:theme:nord`).
- **4-Level Progress Strip:** Always displays explicit completion across **`Scene`** (paragraph cursor), **`Chapter`** (words & scenes in chapter), **`Act`** (Act I / II / III progress), and **`Novel`** (global scene & cumulative word count).

---

## Strict Modal Interaction Model

`novel studio` uses a **strict modal** interaction model with a colored **Mode Pill** anchored at the left edge of the footer so you always know which input surface is active:

| Mode Pill | Purpose | How to Enter / Exit |
| :--- | :--- | :--- |
| **`NORMAL`** | Default browsing, reading, navigation, and `Space` Which-Key menus. Keeps single-key bindings small and predictable (~15 core keys, zero required `Alt+` chords). | Default on launch · `Esc` from any other mode |
| **`INSERT`** | In-place prose editor (`textarea`), single-pane continuous scene drafter, full-scene / clean-sheet rewrite editor, Matter prose editor, or interactive Story Bible / Outline / Matter / Epigraph `huh` form. All printable keys go straight into your text buffer; `Ctrl+S` saves (honoring inline scene/chapter breaks), `Esc` cancels (or pauses without discarding on dirty full-scene drafts/rewrites). | `Enter` / `i` (edit active paragraph, matter section, or resume paused draft/rewrite; `i` for Story Bible / Outline forms), `o` / `O` (insert ¶ below/above), `A` / `Space b e` (continuous scene drafting), `Space r w` / `Space r c` (scene rewrite), `Space m n` / `Space m e` / `Space n e` · `Esc` or `Ctrl+S` exits |
| **`VISUAL`** | Paragraph-range selection in Manuscript or Reference `1·Prose`. Extend the highlighted range with `j`/`k`/motions or paragraph clicks; press `y` to copy clean Markdown (`Y` for the full scene), `d`/`x` to cut in Manuscript, or `p`/`P` to paste-replace in Manuscript. | `V` (or `:visual`) in Manuscript or Reference `1·Prose` · `Esc` or `V` exits (also exits after `y`, `d`/`x`, or `p`/`P`) |
| **`REVIEW`** | Fast pacing & revision pass in Manuscript view with single-key paragraph tagging (`s` `SLOW`, `u` `CONFUSING`, `y` `CLUNKY`, `c` comment, `r` resolve, `x`/`Bksp` clear, `n`/`p` jump tags). Comments remain visible. | `v` (or `Space c v`) in Manuscript · `Esc` or `v` exits |
| **`COMMAND`** | Active while typing in the unified `:` command/jump bar, `Ctrl+P` / `Space Space` Command Palette, `/` search or Bible filter input, or inline comment/creation prompts. | `:`, `Ctrl+P`, `Space Space`, `/`, or prompt actions · `Enter` submits, `Esc` cancels |

---

## Clean Prose & Display Layers

In **Manuscript** view, `novel studio` renders stripped, wrapped plain prose (`PlainText`) with **zero raw HTML or Markdown link syntax**. Independent **Display Layers** toggle cleanly on top of prose via **`Space l <key>`**, `:command`, or `Ctrl+P` (on wide terminals, `attribution`, `comments`, and `tags` align in the right-hand outer margin alongside their paragraphs instead of interrupting reading flow):

| Modal Key | `:Command` | Layer Flag | Backing Engine | What It Shows |
| :---: | :--- | :--- | :--- | :--- |
| **`Space l e`** | `:entities` | `entities` *(default ON)* | [`Gazetteer`](../pkg/linker/linker.go) + `EntityRefs` | Highlights Story Bible entity mentions by archetype color and previews cards in the active paragraph. |
| **`Space l a`** | `:attribution` | `attribution` | [`AnalyzePlain`](../pkg/attribution/analyze.go) | Shows per-scene percentages and 2D `(Author × Mode)` sentence badges (`[H:author]`, `[H+AI:author]`, `[AI:author]`) in the right margin (or inline when narrow). |
| **`Space l c`** | `:comments` | `comments` *(default ON)* | [`comments`](../pkg/comments/comments.go) | Displays anchored todos, continuity notes, and `⚠ SYNC_CONFLICT` warnings alongside their paragraph in the right margin (or inline when narrow). |
| **`Space l t`** | `:tags` | `tags` *(default ON)* | [`comments`](../pkg/comments/review.go) | Toggles paragraph review tags (`SLOW`, `CONFUSING`, `CLUNKY`) in the right margin (or inline when narrow). |
| **`Space l l`** | `:lint` | `lint` *(default OFF)* | [`AnalyzeNative`](../pkg/lint/native.go) | On-demand fiction diagnostics (filter words/1k, `-ly` adverbs/1k, crutch words, AI-tell pattern hits). |
| **`v`** / **`Space c v`** | — *(use `v`, `Space c v`, or `Ctrl+P`)* | `quick review` | [`comments`](../pkg/comments/review.go) | Enters **`REVIEW`** mode for single-key paragraph tagging (`s`/`u`/`y`) and comments (`c`). |
| **`Space l z`** | `:zen` | `zen` | Active View | **Zen Mode** — strips top/bottom bars, progress strips, scene cards, drawers, scrollbars, and overlay layers from the active view while preserving Split mode (when paired with `REVIEW` mode, review tags and comments remain visible). |

---

## Keyboard Controls

### 1. Universal `NORMAL` Keymap (~15 Core Keys, Zero `Alt+` Chords)

Every `NORMAL` binding works reliably across Linux, macOS, and Windows terminals and multiplexers without requiring `Alt+` chords:

| Keys | Action |
| :--- | :--- |
| `j` / `↓`, `k` / `↑` | Move **paragraph** / list item cursor down / up |
| `Ctrl+J`, `Ctrl+K` *(or `Alt+↓`/`Alt+↑`)* | Scroll viewport 1 **line** down / up |
| `PgDn` / `Ctrl+D`, `PgUp` / `Ctrl+U` | Jump 1 **page** down / up |
| `Home` / `0`, `End` / `$` | First / last paragraph of current scene |
| `g`, `G` | Jump directly to **start** (`Ch 1.1 ¶1`) / **end** of **novel** |
| `]` / `→`, `[` / `←` | Next / previous **scene** (in Story Bible: next / previous linked entity) |
| `}`, `{` | Next / previous **chapter** |
| `)` / `>`, `(` / `<` | Next / previous **act** (`Act I` / `II` / `III`) |
| `Ctrl+H`, `Ctrl+L` | Focus **Left** (Reference) / **Right** (Manuscript) pane in Dual-Pane Split mode |
| `Tab`, `Shift+Tab` | Flip **Left/Right** pane focus when Dual-Pane Split is active; cycle views forward / backward when Split is closed |
| `Enter` | Edit active paragraph (or resume paused draft/rewrite) in Manuscript; on a blank (0-paragraph) scene, enters single-pane continuous drafting directly; follow selected graph link in Story Bible; open selected scene/chapter/hit in Outline, Stats, and Search (safe no-op in Left Reference pane) |
| `i` | Enter **`INSERT`** mode: alias for `Enter` in Manuscript (edit active paragraph, resume paused draft/rewrite, or start continuous drafting on a blank scene), or open interactive `huh` form for Story Bible note / Outline Scene Sheet |
| `K` | Inspect active paragraph's entity in Story Bible (also `Space v e` / `:inspect`) |
| `o`, `O` | Enter **`INSERT`** mode: insert a new paragraph **below** (`o`) or **above** (`O`) active paragraph (on a blank scene, enters single-pane continuous drafting directly) |
| `A` | Enter **`INSERT`** mode: single-pane **continuous full-scene drafting** (also `Space b e` / `:draft`) without opening Dual-Pane Reference Split; also resumes a paused scene draft |
| `V` | Enter **`VISUAL`** paragraph-range selection in Manuscript or Reference `1·Prose` (also `:visual`) |
| `y`, `Y` | Copy active paragraph (`y`) or full scene / Story Bible note (`Y`) as clean Markdown (in Story Bible, `y` copies the active note body) |
| `d` / `x` | Cut active paragraph in Manuscript (saves to clipboard + disk-backed undo history) |
| `p`, `P` | Paste clipboard Markdown paragraphs **below** (`p`) or **above** (`P`) active paragraph in Manuscript (terminal bracketed paste also pastes below in Manuscript `NORMAL` mode) |
| `u`, `Ctrl+R` | Disk-backed **Undo** (`u`) / **Redo** (`Ctrl+R`) of manuscript edits, cuts, pastes, and scene rewrites (records human attribution and prunes stale entries automatically if external edits change the chapter's hash on disk) |
| `v` | Toggle **`REVIEW`** mode (Quick Review) in Manuscript view |
| `/` | Search manuscript (or live-filter Story Bible entities when in Bible view) |
| `:` | Open unified **`COMMAND`** & Quick-Jump bar |
| `Space` | Open dynamic **Which-Key** leader menu (`Esc` cancels) |
| `Ctrl+P` | Open global fuzzy **Command Palette** (works from **any view and any mode**) |
| `?` | Toggle modal keybinding cheatsheet |
| `q` / `Ctrl+C` | Quit |

**Clipboard & Preset Notes:**
- **Universal Clipboard Transport:** All copy/cut operations write to the OS clipboard, emit an **OSC 52** sequence (`tea.SetClipboard`), and update an in-memory register fallback, while paste reads the OS clipboard and falls back to the in-memory register—so copy/paste works seamlessly both locally and over SSH, `tmux`, `herdr`, and `zellij`.
- **Left Reference Pane & Classic Preset:** In the Left Reference Pane (or standalone `reference` view) in `NORMAL` mode, `y` and `d` retain **Auto-Sync** (`[SYNC]`) and **Word Diff** (`[DIFF]`); use `V` + `y` or `:yank` (or `Y` / `:yank-scene`) to copy baseline prose. In the **Classic preset** (`--keymap classic`), `p` / `P` retain previous scene / previous chapter navigation and `Space` remains page down with no default leader, so clipboard actions are available via `Ctrl+P`, `:yank`/`:yank-scene`/`:cut`/`:paste`/`:paste-above`, `VISUAL` mode (`V` + `y`/`Y`/`d`/`x`/`p`/`P`), or `<leader> b y`/`Y`/`d`/`p`/`P` if you configure a custom `"leader"` key, while `V`, `u`, and `Ctrl+R` remain direct keys.

**View-Local `NORMAL` Keys:**
- **Reference Pane (Left pane focused in split mode, or standalone `reference` view):** `1`/`2`/`3` switches Reference sub-tabs (`1·Prose`, `2·Feedback`, `3·Context`), `d` toggles word-level diff, `y` toggles semantic paragraph auto-sync, `[` / `]` cycles baseline snapshots and `pre-edit`, `j`/`k`/`↑`/`↓` steps paragraphs in `1·Prose` (moving `▌ `), selects items in `2·Feedback`, or scrolls lines in `3·Context` / Bridge Context, `Ctrl+D`/`PgDn` and `Ctrl+U`/`PgUp` page paragraphs/items, `0`/`Home`/`g` and `$`/`End`/`G` jump to first/last paragraph (or top/bottom), `Ctrl+J`/`Ctrl+K` *(or `Alt+↓`/`Alt+↑`)* fine-scrolls lines without moving `▌ `, `r` resolves the selected open comment in `2·Feedback`, and `p` (modal mode) opens the Asset Lightbox from `3·Context`.
- **Story Bible:** `x` expands/collapses the Relationships graph tree, `]` / `[` selects next/prev linked entity, `Enter` follows the link, `Backspace` steps back in link history, `/` filters entities, and `p` (modal mode) opens the Asset Lightbox for the selected asset.
- **Outline:** `m` toggles between Split Dramaturgy and the 3-column Act Corkboard; `p` (modal mode) opens the Asset Lightbox for the selected scene.
- **Stats:** `m` switches between `1·Overview & Pacing` and `2·Trends & Snapshots`; `x` expands/collapses all chapter bars; `Enter` opens the selected chapter in Manuscript view.
- **Front & Back Matter (`7:Matter`):** `]` / `[` (or `→` / `←`) switches sections, `j` / `k` scrolls paragraphs, `n` creates a new section, `Enter` / `i` edits Markdown prose, `e` edits metadata, `J` / `K` reorders down / up, and `x` deletes (with two-step confirmation).

### 2. `Space` Which-Key Leader Tree

Pressing **`Space`** in `NORMAL` mode displays a live **Which-Key** footer bar generated directly from your active keymap (including any custom leader key or user overrides). Press `Esc` at any point to cancel:

| Sequence | Group / Action |
| :--- | :--- |
| `Space Space` | Open global **Command Palette** |
| **`Space v`** | **Views:** `m` Manuscript · `b` Story Bible · `o` Outline · `s` Stats · `f` Search · `r` Reference · `p` Front & Back Matter (`:matter`) · `e` Inspect Entity in Paragraph |
| **`Space l`** | **Layers & Layout:** `e` Entities · `a` Attribution · `c` Comments · `t` Review Tags · `l` Craft Lint · `z` Zen Mode · `s` Chapter Spine Rail · `w` Cycle Width (`80→120→full`) · `+`/`=` Widen · `-` Narrow · `f` Toggle Follow |
| **`Space m`** | **Matter:** `m` Open `7:Matter` (`:matter`) · `n` New Front/Back Matter (`:new-matter`) · `e` Edit Matter Metadata (`:matter-meta`) · `x` Delete Matter Section (`:delete-matter`) |
| **`Space r`** | **Rewrite & Reference:** `s` Toggle Split · `w` Full-Scene Rewrite · `c` Clean-Sheet Rewrite · `d` Toggle Word Diff · `y` Toggle Auto-Sync · `b` Cycle Baseline · `k` Stash ¶ to Darlings · `1` Prose Tab · `2` Feedback Tab · `3` Context Tab |
| **`Space a`** | **Assets:** `p` Preview Lightbox (`:asset`) · `o` Open Externally (`:open-asset`) · `n` Next Asset · `b` Previous Asset |
| **`Space c`** | **Comments & Review:** `a` Add Comment · `r` Resolve Open Comment · `v` Toggle Quick Review · `n` Next Tagged ¶ · `p` Previous Tagged ¶ |
| **`Space n`** | **New & Structure:** `s` New Scene (`:new-scene [title]`, inserts immediately **after** active scene—`Enter` on empty prompt for untitled—and starts continuous drafting) · `c` New Chapter (`:new-chapter [title]`, inserts immediately **after** active chapter—`Enter` on empty prompt for `"Chapter N"`, also works on empty 0-chapter projects—and starts continuous drafting) · `r` Rename Chapter (`:rename [title]` / `:rename-chapter [title]`, pre-filled prompt) · `t` Rename Scene (`:rename-scene [title]`, pre-filled prompt; empty clears title) · `e` Edit Chapter Epigraph (`:epigraph`) · `n` New Story Bible Note · `a` Link Local Asset (`:link-asset`) |
| **`Space b`** | **Buffer:** `e` Continuous Scene Drafting (`:draft`) · `r` Reload Project from Disk · `w` Save Active Draft/Rewrite · `x` Discard Unsaved Draft/Rewrite · `y` Yank ¶ · `Y` Yank Scene · `d` Cut ¶ · `p` Paste Below · `P` Paste Above · `u` Undo · `R` Redo |

### 3. Global `Ctrl+P` Fuzzy Command Palette

Press **`Ctrl+P`** from **any view and any mode**—including `NORMAL`, `REVIEW`, and `INSERT`—or press **`Space Space`** in `NORMAL` mode (or run `:palette`):

- Fuzzy-searches every canonical studio action, category, keyword, colon command, theme preset, and dynamic snapshot comparison target in pure Go.
- **Dynamic Snapshot Comparisons:** Automatically populates `Compare: Auto (Latest Snapshot)`, `Compare: Pre-Edit Baseline`, and a **`Compare Snapshot: <name>`** entry (with snapshot kind and word count) for every project snapshot so you can pin any baseline on the fly.
- Displays each action's live resolved shortcut (automatically reflecting your custom `studio.keybindings` and leader key).
- Navigate with `↑` / `↓` (or `Ctrl+J`/`Ctrl+K`, `Ctrl+N`/`Ctrl+P`), click a row or press `Enter` to execute, or `Esc` to close.
- **Safe in `INSERT` mode:** Running non-destructive actions (toggling layers, column width, Zen/Spine, Follow, or switching themes) preserves your active editor buffer and restores focus immediately; running navigation or view switches closes the editor cleanly first.

### 4. Unified `:` Command & Quick-Jump Bar

Pressing **`:`** opens the unified `COMMAND` bar, supporting both structural jumps and named commands:

- **Navigation & Review Jumps:** `start`, `end`, `ch2` (or `c2`), `2.1` (chapter.scene), `#5` (or `5` / `s5`), `act2` (or `a2`), `p8` (or `¶8`, `:8`), `tag` / `next-tag` / `review` (next tagged ¶), `prev-tag`, `slow`, `confusing`, `clunky`.
- **Views & Layout Commands:** `:manuscript`, `:bible`, `:outline`, `:stats`, `:search`, `:reference` (or `:ref`), `:matter` (or `:paratext`), `:corkboard`, `:entities`, `:attribution`, `:comments`, `:tags`, `:lint`, `:zen`, `:spine` (or `:toc`), `:width`, `:follow`.
- **Rewrite & Reference Commands:** `:split`, `:nosplit`, `:rewrite`, `:clean`, `:diff`, `:sync`, `:baseline`, `:compare <auto|pre-edit|latest|<snapshot>>`, `:filter [full|blur|masked|beats]`, `:darling`, `:w` (save active draft), `:q!` (discard unsaved rewrite draft).
- **Drafting & Structure Commands:** `:draft`, `:new-scene [title]`, `:new-chapter [title]`, `:rename [title]`, `:rename-chapter [title]`, `:rename-scene [title]` *(passing an inline title argument executes directly without opening a second prompt)*.
- **Matter & Epigraph Commands:** `:matter` (alias `:paratext`), `:new-matter`, `:matter-meta`, `:delete-matter`, `:epigraph`.
- **Selection, Clipboard & Undo Commands:** `:visual`, `:yank`, `:yank-scene`, `:cut`, `:paste`, `:paste-above`, `:undo`, `:redo`.
- **Actions & Themes:** `:inspect`, `:comment`, `:resolve`, `:new-note`, `:link-asset`, `:asset`, `:open-asset`, `:reload`, `:palette`, `:help`, `:theme:<preset>` (`midnight`, `catppuccin`, `nord`, `gruvbox`, `tokyo-night`, `rose-pine`), `:q` / `:quit`.

### 5. `INSERT`, `VISUAL` & `REVIEW` Mode Shortcuts

- **`INSERT` (Prose Editor, Scene Rewrite & `huh` Forms):**
  - `Ctrl+S` *(or `Alt+Enter`)* — Save human-attributed edit/draft/rewrite/form (acquires cooperative lock lease, creates a session snapshot before first save, honors inline scene/chapter breaks in prose editors, and records 2D `Author × human` / `human_edited_ai` attribution).
  - `Esc` — Cancel single-paragraph/form edit and return to `NORMAL`; in **Continuous Scene Drafting** (`A` / `Space b e`), an unmodified `Esc` exits immediately to `NORMAL` and releases the lease, while a dirty `Esc` pauses without discarding and shows `[MODIFIED]`; during a **Full-Scene** or **Clean-Sheet Rewrite**, pauses without discarding and shows `[MODIFIED]` (press `Enter`, `i`, `A`, or `Space r w` to resume, `:w` / `Space b w` to save, or `:q!` / `Space b x` to discard).
  - `Alt+←` / `Alt+→` *(or `Alt+b` / `Alt+f`)* — Jump backward / forward by **word** (crosses line breaks; also works in `huh` forms).
  - `Ctrl+←` / `Ctrl+→` — Jump backward / forward by **sentence** (abbreviation- and dialogue-aware).
  - `Ctrl+↑` / `Ctrl+↓` — Jump backward / forward by **paragraph**.
  - `Alt+Backspace` / `Ctrl+Backspace` / `Ctrl+W` and `Alt+Delete` / `Ctrl+Delete` / `Alt+d` — Delete word backward / forward.
  - `Shift+←` / `Shift+→` / `Shift+↑` / `Shift+↓` — Extend character / line selection.
  - `Alt+Shift+←` / `Alt+Shift+→` — Extend selection by **word**.
  - `Ctrl+Shift+←` / `Ctrl+Shift+→` — Extend selection by **sentence**.
  - `Ctrl+Shift+↑` / `Ctrl+Shift+↓` — Extend selection by **paragraph**.
  - `Shift+Home` / `Shift+End` — Extend selection to start / end of line; `Ctrl+A` selects the entire editor buffer.
  - `Ctrl+C` — Copy active selection to OS clipboard + OSC 52 + in-memory register (safe no-op when nothing is selected—never quits Studio mid-draft).
  - `Ctrl+X` — Cut active selection to OS clipboard + OSC 52 + in-memory register.
  - `Ctrl+V` / terminal bracketed paste / **middle-click** — Paste from clipboard (replaces active selection when present; falls back to in-memory register over SSH/`tmux`/`herdr`/`zellij`).
  - `Ctrl+B` / `Ctrl+T` *(or `Alt+I`)* — Wrap an active selection in `**bold**` or `*italic*` Markdown markers (or insert `**` / `*` at the cursor when nothing is selected; `Alt+b` is freed for word-left).
  - `Ctrl+Z` — Word-coalesced in-editor **Undo**; `Ctrl+Y` *(or `Ctrl+Shift+Z`)* — In-editor **Redo**.
  - Mouse in prose editor: **left-click** places the cursor inside wrapped lines, **left-drag** selects with top/bottom edge auto-scroll, and **middle-click** pastes.
  - All editor motion, selection, clipboard, and undo shortcuts are configurable via `studio.keybindings` (`editor_word_left`, `editor_word_right`, `editor_sentence_left`, `editor_sentence_right`, `editor_para_up`, `editor_para_down`, `editor_delete_word_back`, `editor_delete_word_fwd`, `editor_select_left`, `editor_select_right`, `editor_select_up`, `editor_select_down`, `editor_select_word_left`, `editor_select_word_right`, `editor_select_sentence_left`, `editor_select_sentence_right`, `editor_select_para_up`, `editor_select_para_down`, `editor_select_line_start`, `editor_select_line_end`, `editor_select_all`, `editor_copy`, `editor_cut`, `editor_paste`, `editor_undo`, `editor_redo`).
  - `Tab` / `Shift+Tab`, `←` / `→` — Navigate `huh` form fields and `Select`/`Confirm` widgets.
  - `Ctrl+P` — Open the Command Palette without leaving `INSERT` for safe toggles.
- **`VISUAL` (Paragraph-Range Selection):**
  - Enter with `V` (or `:visual`) in Manuscript or Reference `1·Prose`.
  - Extend the selection range with `j`/`k`/`↑`/`↓`, `Ctrl+D`/`PgDn`, `Ctrl+U`/`PgUp`, `0`/`Home`, `$`/`End`, or by left-clicking another paragraph (`Ctrl+J`/`Ctrl+K` or `Alt+↓`/`Alt+↑` fine-scrolls lines without moving the selection).
  - `y` — Copy selected paragraphs as clean Markdown to OS clipboard + OSC 52 + in-memory register (exits `VISUAL`); `Y` — Copy entire scene (or baseline scene in Reference Pane).
  - `d` / `x` — Cut selected paragraphs in Manuscript (copies to clipboard and pushes disk-backed undo history; read-only in Reference Pane).
  - `p` / `P` — Paste-replace the selected paragraph range in Manuscript with clipboard Markdown paragraphs (read-only in Reference Pane).
  - `Esc` or `V` — Exit back to `NORMAL` without modifying text.
- **`REVIEW` (Quick Review Mode):**
  - `s` (`SLOW`), `u` (`CONFUSING`), `y` (`CLUNKY`) — Toggle review tag on active paragraph.
  - `c` — Add anchored comment; `r` / `R` — Resolve open comment; `x` / `X` / `Bksp` — Clear review tags.
  - `n` / `.` — Next tagged paragraph; `p` / `,` — Previous tagged paragraph.
  - `j`/`k`, arrows, page/scene/chapter navigation, `:`, `Ctrl+P`, `?`, `q` remain active; `Esc` or `v` exits to `NORMAL`.

---

## Blank-Slate Drafting & Inline Scene/Chapter Breaks

`novel studio` supports uninterrupted, distraction-free first-drafting from an empty project or blank scene—letting you write continuously across paragraphs, scenes, and chapters without leaving the editor.

### 1. Blank-Slate Drafting Card

- **Empty Scene (0 Paragraphs):** In both normal and Zen Manuscript modes, an empty scene displays a **Blank-Slate Drafting Card** with quick-start keys, inline break syntax, and structure shortcuts. Pressing **`Enter`**, **`i`**, **`o`**, **`O`**, or **`A`** on any blank scene drops directly into single-pane continuous drafting.
- **Empty Project (0 Chapters / 0 Scenes):** A freshly initialized project displays a starter card pointing to **`Space n c`** / **`:new-chapter`** (create your first chapter and start drafting immediately), **`Space n n`** / **`:new-note`** (add a Story Bible note), and **`Ctrl+P`** (Command Palette).

### 2. Single-Pane Continuous Drafting (`A` / `Space b e` / `:draft`)

- Press **`A`**, **`Space b e`**, or run **`:draft`** to edit the entire active scene in place inside your single-pane reading column—unlike **`Space r w`** (Full-Scene Rewrite), continuous drafting does **not** open Dual-Pane Reference Split.
- **Clean vs. Dirty `Esc`:** Pressing `Esc` before making edits exits straight back to `NORMAL` mode and releases the cooperative edit lease. Pressing `Esc` after modifying the buffer pauses the draft without discarding it and shows **`[MODIFIED]`**; press **`Enter`**, **`i`**, or **`A`** to resume, **`:w`** / **`Space b w`** to save, or **`:q!`** / **`Space b x`** to discard (with confirmation).

### 3. Inline Scene & Chapter Breaks

When you press **`Ctrl+S`** in **any** manuscript prose editor—paragraph edits (`Enter` / `i` / `o` / `O`) as well as full-scene editors (`A` / `Space b e`, `Space r w`, `Space r c`)—`novel studio` parses inline structural breaks and updates chapters, scenes, and `SceneSheet`s automatically:

| Input Pattern | Effect on Save (`Ctrl+S`) |
| :--- | :--- |
| **`Enter×2`** *(1 blank line, `\n\n`)* | **New paragraph (`¶`).** |
| **`Enter×3`** *(2 blank lines, `\n\n\n`)* or standalone **`***`** / **`* * *`** / **`---`** / **`___`** | **Scene break:** creates a new scene within the active chapter. An optional **`## Scene Title`** line immediately after a break sets `SceneSheet.Title`. |
| **`Enter×4+`** *(3+ blank lines, `\n\n\n\n+`)* or **`# Chapter Title`** | **Chapter break:** a leading `# Title` at the very start of a buffer renames the active chapter; a mid-buffer `# Title` or 3+ blank lines inserts a new chapter immediately after the active chapter, migrating any trailing paragraphs, subsequent scenes, and their `SceneSheet`s while preserving prior attribution. |

### 4. Live Break Indicators

While typing in a drafting or rewrite editor, `novel studio` runs a lightweight live break scan without compiling HTML:

- **Ghost Dividers:** Non-cursor blank break rows display subtle muted guides—`── scene break ──`, `══ chapter break ══`, or `══ chapter break: <Title> ══`—that stay out of your cursor line and never alter the saved text.
- **Header Summary Badge:** Whenever the buffer contains pending structural changes, the editor card header displays a live summary badge such as **`[→ +1 scene]`**, **`[→ +2 scenes · +1 chapter]`**, or **`[→ rename ch · +1 scene]`**.

### 5. In-Place Structure Shortcuts & CLI Parity

Create and rename chapters or scenes directly from Studio—or script the exact same operations from the CLI:

- **Studio Prompts & Inline Commands:** Use **`Space n s`** (`:new-scene [title]`), **`Space n c`** (`:new-chapter [title]`), **`Space n r`** (`:rename [title]` / `:rename-chapter [title]`), and **`Space n t`** (`:rename-scene [title]`). Passing an inline title to the colon command executes immediately without opening a second prompt; submitting an empty prompt creates an untitled scene (`:new-scene`), `"Chapter N"` (`:new-chapter`), or clears the scene title (`:rename-scene`).
- **CLI Parity:**

```bash
# Create a chapter (optionally titled and positioned relative to an existing chapter)
novel chapter create [--title <t>] [--after <ch> | --before <ch>]

# Create a scene (defaults to appending to the last chapter; --after 0 inserts at chapter start)
novel scene create [--chapter <ch>] [--after <n>] [--title <t>]
```

---

## Dual-Pane Rewrite Mode & Standalone Reference Pane

When revising a chapter, `novel studio` lets you compare a baseline draft side-by-side against your live manuscript—either inside a single wide terminal (**Dual-Pane Rewrite Mode**) or as a dedicated multiplexer pane (**`novel studio reference`**).

### 1. Opening Split View & Rewriting Scenes

- **Toggle Dual-Pane Split (`Space r s` / `:split`, `:nosplit` to close, or `--compare <ref>` on launch):** Opens the Reference Pane on the left and your live Manuscript on the right (requires terminal width `>= 100` columns; automatically closes the Chapter Spine Rail while open).
- **Full-Scene Rewrite (`Space r w` / `:rewrite`):** Opens Dual-Pane Split (when wide enough) and loads the entire active scene's Markdown into the right-pane editor while pinning the baseline in the left Reference Pane.
- **Clean-Sheet Rewrite (`Space r c` / `:clean`):** Opens a blank right-pane editor next to the Reference Pane so you can redraft the scene fresh without editing inline over old phrasing (saving an empty clean-sheet buffer is blocked to prevent accidental scene wipes).
- **Pause-Without-Discarding (`Esc` + `[MODIFIED]`):** Pressing `Esc` during a Full-Scene or Clean-Sheet Rewrite blurs the editor back to `NORMAL` mode **without discarding your unsaved draft**, showing a **`[MODIFIED]`** indicator in the live pane header. While paused, you can focus the Reference Pane (`Tab` / `Ctrl+H`), inspect feedback, check the Story Bible, or run commands; press `Enter`, `i`, or `Space r w` to resume right where you left off.
- **Save & Safe Discard (`Space b w` / `:w`, `Space b x` / `:q!`):** Save a paused or active rewrite draft with `Space b w` / `:w` (or `Ctrl+S` in `INSERT`). Discard an unsaved draft with `Space b x` / `:q!`—if the buffer is dirty, Studio prompts for explicit confirmation (`y` to discard, any other key to keep).

### 2. Reference Pane Capabilities & Layout

- **Three Sub-Tabs (`1·Prose`, `2·Feedback`, `3·Context`):** Switch via `Space r 1`/`2`/`3`, clicking the tab header, or pressing `1`/`2`/`3` when the Reference Pane is focused:
  - **`1·Prose`:** Renders the resolved baseline scene with identical Manuscript typography on the clean canvas surface—centered reading column, `▌ ` active-paragraph bar, `FgBright` highlight contrast, inline bold/italic, `entities` highlights, vertically centered scroll, overflow scroll footer, word-count delta, and optional inline word-level `[DIFF]` strikethrough preserving `▌ `.
  - **`2·Feedback`:** Lists open comments and review feedback for the current scene; navigate with `j`/`k` and resolve directly with `r`.
  - **`3·Context`:** Displays the scene's dramaturgy sheet, **`ASSETS · THIS SCENE (N)`** linked to the scene, and **Curated Darlings** archived for the chapter (and other chapters).
- **Word-Level Diff (`Space r d` / `:diff` / `--diff`):** Toggles inline word-level diffing (`[DIFF]`) between the baseline scene and your live prose (including live unsaved rewrite text) while preserving the `▌ ` active-paragraph marker.
- **Lo-Fi Reference Prose Filters (`Space r f` / `:filter [full|blur|masked|beats]` / `--filter <full|blur|masked|beats>`):** Uses pure-Go `prose/v2` POS tagging in `1·Prose` to degrade reference prose while preserving Story Bible entities and quoted dialogue so you can rewrite from scratch without clinging to old phrasing: `Full` (off), `Blur` (`[BLUR]` — replaces descriptive modifiers with proportional muted `·` glyphs to preserve sentence cadence), `Masked` (`[MASKED]` — collapses descriptive modifier runs into compact muted `[~]` placeholders), and `Beats` (`[BEATS]` — powered by `pkg/beats` to score and compress salient SVO action beats, predicate states, Story Bible anchors, and verbatim dialogue into a muted-bullet list, with optional `--beats-model <path>` / `beats.modelPath` INT8 ONNX encoder plug-in and automatic heuristic fallback). Persists in `.novel/studio-state.json` and syncs across Follow-mode `reference` panes; inline `[DIFF]` strikethrough pauses while a filter is active (word-count deltas remain visible) and resumes on `Full`.
- **Semantic Paragraph Alignment (`Space r y` / `:sync`):** Keeps the Reference Pane's `▌ ` active-paragraph highlight and vertically centered scroll aligned live with your active paragraph (`[SYNC]`) both while browsing and while editing in **Full-Scene** (`Space r w`) or **Clean-Sheet** (`Space r c`) rewrites. Manual scrolling or paragraph stepping pauses alignment until you toggle sync or change scenes.
- **Baseline Pinning (`Space r b` / `:baseline` / `:compare <ref>` / `--compare <ref>`):** Cycle through project snapshots (newest first) and `pre-edit` with `Space r b` (or `[` / `]` in the Reference Pane), pin a specific target with `:compare auto|pre-edit|latest|<snapshot>`, or search `Compare Snapshot: <name>` in the `Ctrl+P` Command Palette.
- **Curated Darlings Archival (`Space r k` / `:darling`):** Stashes the active paragraph into `darlings.json` with chapter metadata so cut passages remain browsable under `3·Context`.
- **New-Scene Bridge Context:** When you are working on a newly created scene that does not exist in the selected baseline snapshot, `1·Prose` automatically displays **Bridge Context**—the final paragraphs of the previous scene and opening paragraphs of the next scene—to keep voice and continuity anchored.
- **Width-Driven Ultrawide Right-Pane Outer Margins:** On ultrawide terminals where the right pane is wider than your configured reading column (`--column-width`), the live prose column centers inside the right pane and renders active `attribution`, `comments`, and `tags` in its outer right margin instead of inline.

### 3. Left / Right Pane Focus & Local Reference Shortcuts

- **Switch Focus:** Press **`Tab`** / **`Shift+Tab`** (flips Left/Right panes in split mode), **`Ctrl+H`** (Left Reference Pane), **`Ctrl+L`** (Right Manuscript Pane), or **left-click** either pane (clicking any paragraph in `1·Prose` also moves `▌ ` directly to that paragraph without jumping scroll).
- **Reference Pane Local Keys** (active when the Left Reference Pane is focused in split mode, or in standalone `novel studio reference`):

| Key | Action |
| :--- | :--- |
| `1`, `2`, `3` | Switch sub-tabs (`1·Prose`, `2·Feedback`, `3·Context`) |
| `d` | Toggle inline word-level diff (`[DIFF]`) |
| `y` | Toggle semantic paragraph auto-sync (`[SYNC]`) |
| `V`, `Y` | Enter **`VISUAL`** paragraph selection in `1·Prose` (`V`, then `y` to copy baseline prose; `:yank` copies active ¶) or copy the entire baseline scene (`Y` / `:yank-scene`) |
| `[`, `]` | Cycle baseline backward / forward across snapshots and `pre-edit` |
| `j` / `↓`, `k` / `↑` | Step active paragraph (`▌ `) in `1·Prose`, move selection in `2·Feedback`, or scroll lines in `3·Context` / Bridge Context |
| `Ctrl+D`/`PgDn`, `Ctrl+U`/`PgUp` | Page paragraphs in `1·Prose` (or page items/lines in `2·Feedback` / `3·Context`) |
| `0`/`Home`/`g`, `$`/`End`/`G` | Jump to first / last paragraph in `1·Prose` (or top / bottom in `2·Feedback` / `3·Context`) |
| `Ctrl+J`/`Alt+↓`, `Ctrl+K`/`Alt+↑` | Fine-scroll 1 line down / up without moving the `▌ ` cursor |
| `Enter` | Safe no-op in Left Reference pane (avoids unintended manuscript edits while reading baseline) |
| `r` | Resolve selected open comment (in `2·Feedback`) |
| `p` | Open Asset Lightbox for the active scene's linked assets (modal mode, in `3·Context`) |

### 4. Standalone Multiplexer Reference Pane

Run the Reference Pane as its own independent Unix pane alongside `novel studio manuscript` and your AI agent (synchronized automatically via Follow mode and `.novel/studio-state.json`):

```bash
novel studio reference --compare auto --diff
novel studio reference --compare pre-edit
novel studio reference --compare <snapshot>
novel studio reference --filter masked
novel studio reference --filter beats
novel studio reference --filter beats --beats-model /path/to/model_int8.onnx
```

You can also switch any running `novel studio` window to the standalone Reference view via `Space v r`, `:reference` (`:ref`), clicking `6:Ref`, or `novel studio focus --view reference`.

---

## Front & Back Matter (7:Matter) & Chapter Epigraphs

`7:Matter` gives paratext—copyright pages, dedications, epigraphs, forewords, prefaces, introductions, author's notes, dramatis personae, afterwords, acknowledgments, appendices, glossaries, author bios, backlists, and custom sections—its own dedicated view completely outside **`1:Manuscript`**. Because paratext never enters `ChapterOrder`, your narrative word goals, `4:Stats`, craft/forensic lint, and `3:Outline` stay strictly pure fiction.

### Opening & Navigating `7:Matter`

- **Open the View:** Switch via **`Space v p`**, **`Space m m`**, **`:matter`** (alias **`:paratext`**), clicking **`7:Matter`** in the top bar, Classic **`7`** / **`F7`**, or launch a dedicated pane with **`novel studio matter`**.
- **Adaptive Layout:** On wide terminals (`>= 100` cols), `7:Matter` renders a left **Front Matter / Back Matter** index panel (with `[pre-TOC]` / `[TOC]` / `[no-TOC]` badges and word counts) beside a centered reading panel; narrow terminals collapse the index into a compact top selector strip.
- **Local Controls (`7:Matter`):**

| Key | Action |
| :--- | :--- |
| `]` / `→`, `[` / `←` *(or click index row)* | Switch next / previous matter section (`g`/`G` jumps to first / last section) |
| `j` / `↓`, `k` / `↑` *(or mouse wheel)* | Scroll paragraphs inside the active section (`0`/`Home`, `$`/`End` for edges) |
| `n` *(or `Space m n` / `:new-matter`)* | Open the new-matter `huh` form (kind, placement, title, attribution) → submits straight into the Markdown prose editor |
| `Enter` / `i` | Open the Markdown prose editor (`Ctrl+S` saves with cooperative lock lease, session snapshot, and 2D `human` attribution on `matter:<id>`) |
| `e` *(or `Space m e` / `:matter-meta`)* | Open the metadata `huh` form (placement, kind, title, attribution, TOC inclusion override) |
| `J`, `K` | Reorder the active section **down** (`J`) or **up** (`K`) within its front/back placement group |
| `x` *(or `Space m x` / `:delete-matter`)* | Two-step delete confirmation (prompts `"Press x again to delete …"`; any other key cancels) |

### Per-Chapter Epigraphs

- **Inline Rendering:** When a chapter defines an epigraph, `1:Manuscript` renders it italicized (with right-aligned `— Attribution` when set) directly beneath the **`Chapter X`** header on **`Scene X.1`**—in both normal and **Zen** modes (including Dual-Pane Split).
- **Editing & Clearing (`Space n e` / `:epigraph`):** Opens a `huh` form for the active chapter's epigraph text and optional attribution (works from Manuscript or Outline). Submitting empty text clears the chapter's epigraph.

---

## Linked Assets & Native Image Previews

`novel studio` surfaces visual references, character portraits, location plates, scene illustrations, and companion files directly inside your reading and planning views—with zero CGO or external image-rendering binaries.

### 1. Where Linked Assets Appear

- **Story Bible (`bible`):** Displays an **`Assets (N)`** section on the active entity dossier alongside a compact inline thumbnail for the selected raster asset. Left-click an asset row to select it and update its inline thumbnail; click the selected asset row again to open the full Lightbox.
- **Reference Pane (`3·Context`):** Displays **`ASSETS · THIS SCENE (N)`** for the active scene alongside its dramaturgy sheet and Curated Darlings.
- **Outline (`outline`):** Displays **`ASSETS (N)`** inside the selected scene's dramaturgy dossier.

### 2. Asset Lightbox & Controls

Open the centered **Asset Lightbox** from any view with linked assets via **`Space a p`** / **`:asset`**, by pressing **`p`** in modal **Story Bible**, **Outline**, or **Reference `3·Context`**, or by clicking an already-selected Story Bible asset row:

| Input | Action |
| :--- | :--- |
| `←` / `→`, `h` / `l`, `[` / `]`, or **mouse wheel** | Cycle previous / next linked asset |
| `o` / `Enter` | Open the active asset externally in your OS default viewer |
| `Esc` / `q` or **click outside** the Lightbox | Close the Lightbox |

Without opening the Lightbox, you can also cycle assets with **`Space a n`** (Next Asset) and **`Space a b`** (Previous Asset), or launch the active asset directly via **`Space a o`** / **`:open-asset`**.

### 3. Pure-Go Native Image Rendering & `--image-preview`

Control how raster images render with the CLI flag `--image-preview <auto|kitty|halfblock|off>` or `studio.imagePreview` in `.novel.json` / `config.json` (`"auto"` by default):

- **`auto` (default) / `kitty`:** Uses the **Kitty Graphics Protocol with Unicode Placeholders (`U=1` + `U+10EEEE`)** on Kitty, Ghostty, WezTerm, and Konsole—automatically wrapping APC sequences in `tmux` DCS passthrough when running inside `tmux`, and sending a `d=A` delete-all cleanup sequence on exit.
- **`halfblock` (automatic fallback):** On other interactive terminals, renders 24-bit truecolor Unicode upper-half blocks (`▀`) with no external dependencies.
- **`off` / `--once`:** Renders metadata-only asset entries with no terminal image escape sequences (also applied automatically during non-interactive `--once` frame renders).

### 4. Supported Formats & External OS Opening

- **Inline & Lightbox Previews:** Decodes **PNG, JPEG, GIF, and WebP** natively in pure Go (`CGO_ENABLED=0`).
- **Open Externally (`Space a o` / `:open-asset`, or `o`/`Enter` in Lightbox):** Launches any linked file—including high-res images, PDFs, SVGs, audio, or reference documents—via a non-blocking cross-platform OS opener (`xdg-open` on Linux, `open` on macOS, `cmd /c start ""` on Windows).

### 5. Linking Local Assets (`Space n a` / `:link-asset`)

Press **`Space n a`** (or run **`:link-asset`**) to open the lightweight drag-and-drop asset prompt:

- **Path & Slot Parsing:** Accepts dragged-and-dropped or pasted paths, strips surrounding single/double quotes, expands leading `~/`, and supports an optional trailing slot (`portrait`, `turnaround`, `location_plate`, `scene_illustration`, `moodboard`, or `cover`).
- **Automatic Target & Slot Inference:** Links to the active Story Bible note when in `bible` (defaulting to `portrait` for characters, `location_plate` for locations, and `moodboard` for other note types) or to the active scene when in `manuscript`, `outline`, or `reference` (defaulting to `scene_illustration`).
- **Managed Copy:** Copies the file into your project's `assets/` directory, records its metadata, and refreshes the active view immediately.

---

## Keybinding Configuration, Classic Preset & Migration

Every action keybinding, leader key, preset, column default, image preview mode, and theme seed color can be configured per-project (`.novel.json`) or globally (`~/.config/novel/config.json`) under `"studio"`:

```json
{
  "studio": {
    "keymapPreset": "modal",
    "columnWidth": "120",
    "imagePreview": "auto",
    "theme": {
      "preset": "catppuccin",
      "accent": "#89B4FA"
    },
    "keybindings": {
      "leader": [","],
      "toggle_zen": ["Z"],
      "toggle_lint": [],
      "add_comment": ["<leader> c a", "M"]
    }
  }
}
```

### Keybinding Rules
- **`<leader>` Expansion:** Any binding containing `<leader>` expands to your configured `"leader"` key (`"space"` by default). Remapping `"leader": [","]` automatically rewrites every `<leader> ...` sequence and updates the Which-Key bar and Command Palette live.
- **Single-Key Promotion:** Assign a single key to any leader action (e.g., `"toggle_zen": ["Z"]`) to promote it directly into `NORMAL` mode.
- **Explicit Unbinds:** Assign an empty array `[]` (e.g., `"toggle_lint": []`) to disable a binding completely (it remains accessible via `Ctrl+P` and `:lint`).
- **Classic Preset (`"keymapPreset": "classic"` or `--keymap classic`):** Restores the legacy flat single-key shortcuts (`1`–`7`, `e`/`a`/`c`/`t`/`l`/`z`/`T`, `E`, `J`, `n`/`p`/`N`/`P`, `S`, `C`, `R`, `w`/`+`/`-`, `f`, `r`) without disabling `Ctrl+P` or `:`.
- **Retired-Key Onboarding Hints:** In `modal` mode, pressing an unbound legacy single key (such as `e`, `a`, `T`, `E`, `J`, `1`–`7`, or `z`) displays a non-intrusive status hint showing the action's current binding (including your custom remaps), `Ctrl+P`, and `:command`. Promoting a key suppresses its hint.

### `novel studio keys` CLI

Manage, inspect, and migrate keybindings from the command line (works both inside and outside a project directory):

```bash
# Inspect all resolved keybindings, showing source (default | override | unbound)
novel studio keys list
novel studio keys list --preset classic
novel studio keys list --json

# Export a complete, ready-to-paste JSON block for .novel.json or config.json
novel studio keys export --preset modal
novel studio keys export --preset classic

# Migrate legacy keybinding IDs (edit->insert, jump->command, toggle_review->enter_review, new_item->new_scene)
novel studio keys migrate --dry-run                      # preview without writing
novel -p ./my-book studio keys migrate --local           # migrate <project>/.novel.json (creates .bak)
novel studio keys migrate --global                       # migrate ~/.config/novel/config.json (creates .bak)
novel studio keys migrate --file ./custom.json           # migrate an explicit config file
novel studio keys migrate --preset classic --json        # set preset and emit structured JSON report
```

Pass the global `-p <dir>` / `--project <dir>` flag as usual to target a project directory from outside it. `novel studio keys migrate` preserves all sibling/unknown config fields, writes a `.bak` backup before modifying the file, renames legacy action IDs to canonical IDs, and warns about any direct custom keys that collide with modal `NORMAL` core keys.

### Themes

Supported `theme.preset` values are `"midnight"` (default), `"catppuccin"`, `"nord"`, `"gruvbox"`, `"tokyo-night"`, and `"rose-pine"`. Any of `background`, `foreground`, `accent`, `secondary`, `success`, `warning`, or `danger` can be overridden with hex colors (`#RRGGBB`), and all surface elevations and contrast badges are derived from those seeds.

---

## Follow-by-Default & MCP Integration

When **Follow** mode (`Space l f` / `:follow`) is enabled (the default):

1. **MCP → Studio (automatic tracking):** Whenever your agent calls `read_chapter`, `read_scene`, `write_scene`, `replace_passage`, `read_note`, `upsert_note`, `get_drafting_context`, `get_attribution`, `lint_prose`, `add_comment`, or `apply_comment_suggestion`, `novel` updates `.novel/studio-state.json`. Open `novel studio` panes automatically track to the touched scene/note and enable the matching layer (`attribution`, `lint`, or `comments`).
2. **Explicit steering (`studio_focus`):** The agent can also call `studio_focus` (available even in `read_only` write policy) or you can run `novel studio focus --scene 2.1 --layers entities,attribution --highlight "..."` to point an open pane at an exact passage.
3. **Viewport awareness (`studio_status` / `project_overview`):** As you move your cursor in `novel studio`, it updates `.novel/studio-state.json`. Tell your agent *"Check continuity on the paragraph I'm looking at"*—the agent reads `studio_status` (or `project_overview.studioFocus`) to get the exact scene, paragraph text, and hovered entity without copy-pasting IDs.
4. **Sibling pane sync:** If you run `novel studio manuscript` in Pane 2 and `novel studio bible` in Pane 3, moving your cursor onto a paragraph mentioning a character automatically updates the Bible pane to that character's Story Bible card.

Note: `.novel/` is already excluded from `.gitignore` and excluded from `novel sync` Git commits, so local viewport focus never pollutes co-author history.

---

## Turnkey Multiplexer Layouts (`herdr`, `tmux`, `zellij`)

Generate ready-to-run layout scripts and KDL configs—complete with your Agent pane—using `novel studio layout`:

```bash
# Companion (2-pane: Agent + Manuscript)
novel studio layout tmux --preset companion --agent claude -o ./studio-tmux.sh

# Writer's Room (3-pane: Agent + Manuscript + Story Bible)
novel studio layout herdr --preset writers-room --agent codex -o ./studio-herdr.sh
novel studio layout zellij --preset writers-room --agent claude -o ./studio-layout.kdl

# Rewrite (3-column: Agent + Reference [--compare auto] + Manuscript)
novel studio layout herdr --preset rewrite --agent claude -o ./studio-rewrite-herdr.sh
novel studio layout tmux --preset rewrite --agent claude -o ./studio-rewrite-tmux.sh
novel studio layout zellij --preset rewrite --agent claude -o ./studio-rewrite.kdl

# Full (4-pane: Agent + Manuscript + Story Bible + Stats)
novel studio layout tmux --preset full --agent shell -o ./studio-full.sh
```

- **`tmux`:** Run `bash ./studio-tmux.sh [session-name]`. Uses `#{pane_id}` targeting so custom `base-index` settings work, launches your `--agent` (or `$NOVEL_AGENT`) in the left pane, and attaches or switches cleanly.
- **`herdr`:** Run `bash ./studio-herdr.sh` inside an active Herdr pane (`--new-tab` opens a new tab instead, `--new-workspace` opens a new workspace), or run it from outside Herdr to create the workspace, launch the panes, and attach the Herdr TUI.
- **`zellij`:** Start a fresh session with `zellij --new-session-with-layout ./studio-layout.kdl -s novel-studio`, or open a tab inside an existing session with `zellij action new-tab --layout ./studio-layout.kdl`.
