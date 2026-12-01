# `novel studio` — Terminal-Centric Companion Viewer

![novel studio TUI Demo](demo/studio-demo.gif)

*Recorded via `mise run studio-demo` ([MP4](demo/studio-demo.mp4) · [Asciinema `.cast`](demo/studio-demo.cast)).*

`novel studio` is a lightweight, single-view Bubble Tea v2 terminal UI designed to run alongside your AI agent or editor inside a split-pane terminal multiplexer (`herdr`, `tmux`, or `zellij`).

Rather than turning `novel` into a monolithic multi-pane IDE, **`novel studio` embraces the Unix philosophy**:

- **Each `novel studio` process renders one focused view** (`manuscript`, `bible`, `outline`, `stats`, or `search`).
- **Your multiplexer owns the pane layout**—run a 2-pane setup (Agent + Manuscript) or a 3-pane Writer's Room (Agent + Manuscript + Bible).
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

# Override keymap preset for a session (modal default, or classic flat shortcuts)
novel studio manuscript --keymap classic

# Print a single non-interactive frame (useful for scripts or snapshots)
novel studio manuscript --once --layers entities,attribution,comments --column-width 120

# Inspect, export, or migrate keybindings
novel studio keys list
novel studio keys export --preset modal
novel studio keys migrate --dry-run
```

---

## Layout, Centering & Progress Strip

- **Full-Width UI Chrome & Centered Reading Column:** Top navigation tabs, layer pills, dividers, multi-level progress strip, and footer controls span the full terminal width. Your active reading viewport is **horizontally centered** on wide screens while keeping prose inside the column **left-aligned**.
- **Dynamic Surface Width Scaling (`--column-width` / `Space l w` / `Space l +` / `Space l -`):** Split views (**Bible**, **Outline**, **Stats**, **Search**) dynamically scale to fill the terminal width by default, while **Manuscript** keeps your reading column centered (`80` or `120`). Pressing **`Space l w`** (cycles `80 → 120 → full`) or **`Space l +`** / **`Space l -`** (10-column increments) resizes the active view dynamically.
- **Mouse Support & Scrollbars:** Left-click top tabs (`1:Manuscript`–`5:Search`), Stats sub-tabs, `col:` / `follow:` badges, layer toggles, list rows, Command Palette rows, and Story Bible relationship branches; scroll with the mouse wheel over Manuscript prose, Story Bible directories/dossiers/relationship trees, Outline lists, Stats lists, and Search results—each scrollable region displays a right-edge `┃`/`│` scrollbar indicator.
- **Borderless Surface Blocks & Configurable Derived Themes:** Panels and full-bleed toolbars use clean gutter separation and solid surface tones derived mathematically from a few seed colors (`midnight`, `catppuccin`, `nord`, `gruvbox`, `tokyo-night`, `rose-pine`, or custom hex overrides via `studio.theme` in `.novel.json` / `config.json`). Switch themes live via the Command Palette (`Ctrl+P` → type `theme`) or unified command bar (`:theme:nord`).
- **4-Level Progress Strip:** Always displays explicit completion across **`Scene`** (paragraph cursor), **`Chapter`** (words & scenes in chapter), **`Act`** (Act I / II / III progress), and **`Novel`** (global scene & cumulative word count).

---

## Strict Modal Interaction Model

`novel studio` uses a **strict modal** interaction model with a colored **Mode Pill** anchored at the left edge of the footer so you always know which input surface is active:

| Mode Pill | Purpose | How to Enter / Exit |
| :--- | :--- | :--- |
| **`NORMAL`** | Default browsing, reading, navigation, and `Space` Which-Key menus. Keeps single-key bindings small and predictable (~15 core keys, zero required `Alt+` chords). | Default on launch · `Esc` from any other mode |
| **`INSERT`** | In-place prose editor (`textarea`) or interactive Story Bible / Outline `huh` form. All printable keys go straight into your text buffer; `Ctrl+S` saves, `Esc` cancels. | `i` (edit active paragraph/form), `o` / `O` (insert ¶ below/above) · `Esc` or `Ctrl+S` exits |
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
| **`Space l z`** | `:zen` | `zen` | Manuscript View | **Zen Mode** — strips all bars, progress strips, cards, drawers, and overlay layers to show only centered manuscript prose (when paired with `REVIEW` mode, review tags and comments remain visible). |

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
| `Enter` | Inspect active paragraph's entity in Story Bible, follow selected graph link, or open selected chapter/hit |
| `i` | Enter **`INSERT`** mode: edit active paragraph in-place, or open interactive `huh` form for Bible entity / Outline Scene Sheet |
| `o`, `O` | Enter **`INSERT`** mode: insert a new paragraph **below** (`o`) or **above** (`O`) active paragraph |
| `v` | Toggle **`REVIEW`** mode (Quick Review) in Manuscript view |
| `/` | Search manuscript (or live-filter Story Bible entities when in Bible view) |
| `:` | Open unified **`COMMAND`** & Quick-Jump bar |
| `Space` | Open dynamic **Which-Key** leader menu (`Esc` cancels) |
| `Ctrl+P` | Open global fuzzy **Command Palette** (works from **any view and any mode**) |
| `?` | Toggle modal keybinding cheatsheet |
| `q` / `Ctrl+C` | Quit |

**View-Local `NORMAL` Keys:**
- **Story Bible:** `x` expands/collapses the Relationships graph tree, `]` / `[` selects next/prev linked entity, `Enter` follows the link, `Backspace` steps back in link history, `/` filters entities.
- **Outline:** `m` toggles between Split Dramaturgy and the 3-column Act Corkboard.
- **Stats:** `m` switches between `1·Overview & Pacing` and `2·Trends & Snapshots`; `x` expands/collapses all chapter bars; `Enter` opens the selected chapter in Manuscript view.

### 2. `Space` Which-Key Leader Tree

Pressing **`Space`** in `NORMAL` mode displays a live **Which-Key** footer bar generated directly from your active keymap (including any custom leader key or user overrides). Press `Esc` at any point to cancel:

| Sequence | Group / Action |
| :--- | :--- |
| `Space Space` | Open global **Command Palette** |
| **`Space v`** | **Views:** `m` Manuscript · `b` Story Bible · `o` Outline · `s` Stats · `f` Search |
| **`Space l`** | **Layers & Layout:** `e` Entities · `a` Attribution · `c` Comments · `t` Review Tags · `l` Craft Lint · `z` Zen Mode · `s` Chapter Spine Rail · `w` Cycle Width (`80→120→full`) · `+`/`=` Widen · `-` Narrow · `f` Toggle Follow |
| **`Space c`** | **Comments & Review:** `a` Add Comment · `r` Resolve Open Comment · `v` Toggle Quick Review · `n` Next Tagged ¶ · `p` Previous Tagged ¶ |
| **`Space n`** | **New:** `s` New Scene · `n` New Story Bible Note |
| **`Space b`** | **Buffer:** `r` Reload Project from Disk |

### 3. Global `Ctrl+P` Fuzzy Command Palette

Press **`Ctrl+P`** from **any view and any mode**—including `NORMAL`, `REVIEW`, and `INSERT`—or press **`Space Space`** in `NORMAL` mode (or run `:palette`):

- Fuzzy-searches every canonical studio action, category, keyword, colon command, and theme preset in pure Go.
- Displays each action's live resolved shortcut (automatically reflecting your custom `studio.keybindings` and leader key).
- Navigate with `↑` / `↓` (or `Ctrl+J`/`Ctrl+K`, `Ctrl+N`/`Ctrl+P`), click a row or press `Enter` to execute, or `Esc` to close.
- **Safe in `INSERT` mode:** Running non-destructive actions (toggling layers, column width, Zen/Spine, Follow, or switching themes) preserves your active editor buffer and restores focus immediately; running navigation or view switches closes the editor cleanly first.

### 4. Unified `:` Command & Quick-Jump Bar

Pressing **`:`** opens the unified `COMMAND` bar, supporting both structural jumps and named commands:

- **Navigation & Review Jumps:** `start`, `end`, `ch2` (or `c2`), `2.1` (chapter.scene), `#5` (or `5` / `s5`), `act2` (or `a2`), `p8` (or `¶8`, `:8`), `tag` / `next-tag` / `review` (next tagged ¶), `prev-tag`, `slow`, `confusing`, `clunky`.
- **Views & Layout Commands:** `:manuscript`, `:bible`, `:outline`, `:stats`, `:search`, `:corkboard`, `:entities`, `:attribution`, `:comments`, `:tags`, `:lint`, `:zen`, `:spine` (or `:toc`), `:width`, `:follow`.
- **Actions & Themes:** `:comment`, `:resolve`, `:new-scene`, `:new-note`, `:reload`, `:palette`, `:help`, `:theme:<preset>` (`midnight`, `catppuccin`, `nord`, `gruvbox`, `tokyo-night`, `rose-pine`), `:q` / `:quit`.

### 5. `INSERT` & `REVIEW` Mode Shortcuts

- **`INSERT` (Prose Editor & `huh` Forms):**
  - `Ctrl+S` *(or `Alt+Enter`)* — Save human-attributed edit/form (acquires cooperative lock lease, creates a session snapshot before first save, records 2D `Author × human` / `human_edited_ai` attribution).
  - `Esc` — Cancel edit and return to `NORMAL`.
  - `Ctrl+B` *(or `Alt+B`)* / `Ctrl+T` *(or `Alt+I`)* — Insert `**bold**` or `*italic*` Markdown formatting markers inside the prose editor.
  - `Tab` / `Shift+Tab`, `←` / `→` — Navigate `huh` form fields and `Select`/`Confirm` widgets.
  - `Ctrl+P` — Open the Command Palette without leaving `INSERT` for safe toggles.
- **`REVIEW` (Quick Review Mode):**
  - `s` (`SLOW`), `u` (`CONFUSING`), `y` (`CLUNKY`) — Toggle review tag on active paragraph.
  - `c` — Add anchored comment; `r` / `R` — Resolve open comment; `x` / `X` / `Bksp` — Clear review tags.
  - `n` / `.` — Next tagged paragraph; `p` / `,` — Previous tagged paragraph.
  - `j`/`k`, arrows, page/scene/chapter navigation, `:`, `Ctrl+P`, `?`, `q` remain active; `Esc` or `v` exits to `NORMAL`.

---

## Keybinding Configuration, Classic Preset & Migration

Every action keybinding, leader key, preset, column default, and theme seed color can be configured per-project (`.novel.json`) or globally (`~/.config/novel/config.json`) under `"studio"`:

```json
{
  "studio": {
    "keymapPreset": "modal",
    "columnWidth": "120",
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
- **Classic Preset (`"keymapPreset": "classic"` or `--keymap classic`):** Restores the legacy flat single-key shortcuts (`1`–`5`, `e`/`a`/`c`/`t`/`l`/`z`/`T`, `E`, `J`, `n`/`p`/`N`/`P`, `S`, `C`, `R`, `w`/`+`/`-`, `f`, `r`) without disabling `Ctrl+P` or `:`.
- **Retired-Key Onboarding Hints:** In `modal` mode, pressing an unbound legacy single key (such as `e`, `a`, `T`, `E`, `J`, `1`–`5`, or `z`) displays a non-intrusive status hint showing the action's current binding (including your custom remaps), `Ctrl+P`, and `:command`. Promoting a key suppresses its hint.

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

# Full (4-pane: Agent + Manuscript + Story Bible + Stats)
novel studio layout tmux --preset full --agent shell -o ./studio-full.sh
```

- **`tmux`:** Run `bash ./studio-tmux.sh [session-name]`. Uses `#{pane_id}` targeting so custom `base-index` settings work, launches your `--agent` (or `$NOVEL_AGENT`) in the left pane, and attaches or switches cleanly.
- **`herdr`:** Run `bash ./studio-herdr.sh` inside an active Herdr pane (`--new-tab` opens a new tab instead, `--new-workspace` opens a new workspace), or run it from outside Herdr to create the workspace, launch the panes, and attach the Herdr TUI.
- **`zellij`:** Start a fresh session with `zellij --new-session-with-layout ./studio-layout.kdl -s novel-studio`, or open a tab inside an existing session with `zellij action new-tab --layout ./studio-layout.kdl`.
