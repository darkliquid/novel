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
# Single focused view (defaults to manuscript)
novel studio

# Launch a specific single view for a dedicated pane
novel studio manuscript
novel studio bible
novel studio outline
novel studio stats
novel studio search

# Print a single non-interactive frame (useful for scripts or snapshots)
novel studio manuscript --once --layers entities,attribution,comments --column-width 120
```

---

## Layout, Centering & Progress Strip

- **Full-Width UI Chrome & Centered Reading Column:** Top navigation tabs, layer pills, dividers, multi-level progress strip, and footer controls span the full terminal width. Your active reading viewport is **horizontally centered** on wide screens while keeping prose inside the column **left-aligned**.
- **Dynamic Surface Width Scaling (`--column-width` / `w` / `+` / `-`):** Split views (**Bible**, **Outline**, **Stats**, **Search**) dynamically scale to fill the terminal width by default, while **Manuscript** keeps your reading column centered (`80` or `120`). Pressing **`w`** (cycles `80 → 120 → full`) or **`+`** / **`-`** (10-column increments) resizes the active view dynamically.
- **Mouse Support & Scrollbars:** Left-click top tabs (`1:Manuscript`–`5:Search`), Stats sub-tabs, `col:` / `follow:` badges, layer toggles (`e`/`a`/`c`/`t`/`l`/`v:review`/`z:zen`), list rows, and Story Bible relationship branches; scroll with the mouse wheel over Manuscript prose, Story Bible directories/dossiers/relationship trees, Outline lists, Stats lists, and Search results—each scrollable region displays a right-edge `┃`/`│` scrollbar indicator.
- **Borderless Surface Blocks & Configurable Derived Themes:** Panels and full-bleed toolbars use clean gutter separation and solid surface tones derived mathematically from a few seed colors (`midnight`, `catppuccin`, `nord`, `gruvbox`, `tokyo-night`, `rose-pine`, or custom hex overrides via `studio.theme` in `.novel.json` / `config.json`). You can also switch themes live via Quick-Jump (`J` then `theme:nord`).
- **4-Level Progress Strip:** Always displays explicit completion across **`Scene`** (paragraph cursor), **`Chapter`** (words & scenes in chapter), **`Act`** (Act I / II / III progress), and **`Novel`** (global scene & cumulative word count).

---

## Clean Prose & Display Layers

In **Manuscript** view, `novel studio` renders stripped, wrapped plain prose (`PlainText`) with **zero raw HTML or Markdown link syntax**. Independent **Display Layers** can be toggled on top of clean prose (and on wide terminals, paragraph annotations for `attribution`, `comments`, and `tags` align cleanly in the right-hand outer margin alongside their paragraphs instead of interrupting reading flow underneath):

| Key | Layer Flag | Backing Engine | What It Shows |
| :---: | :--- | :--- | :--- |
| **`e`** | `entities` *(default ON)* | [`Gazetteer`](../pkg/linker/linker.go) + `EntityRefs` | Highlights Story Bible entity mentions by archetype color and previews cards in the active paragraph. |
| **`a`** | `attribution` | [`AnalyzePlain`](../pkg/attribution/analyze.go) | Shows per-scene percentages and 2D `(Author × Mode)` sentence badges (`[H:author]`, `[H+AI:author]`, `[AI:author]`) in the right margin (or inline when narrow). |
| **`c`** | `comments` *(default ON)* | [`comments`](../pkg/comments/comments.go) | Displays anchored todos, continuity notes, and `⚠ SYNC_CONFLICT` warnings alongside their paragraph in the right margin (or inline when narrow). |
| **`t`** | `tags` *(default ON)* | [`comments`](../pkg/comments/review.go) | Toggles paragraph review tags (`SLOW`, `CONFUSING`, `CLUNKY`) in the right margin (or inline when narrow). |
| **`l`** | `lint` *(default OFF)* | [`AnalyzeNative`](../pkg/lint/native.go) | On-demand fiction diagnostics (filter words/1k, `-ly` adverbs/1k, crutch words, AI-tell pattern hits). |
| **`v`** | `quick review` | [`comments`](../pkg/comments/review.go) | Enters Quick Review mode to tag paragraphs `SLOW`, `CONFUSING`, or `CLUNKY` and enter comments (`c`) with single-key shortcuts; comments stay visible in Review mode. |
| **`z`** | `zen` | Manuscript View | **Zen Mode** — strips all bars, progress strips, cards, drawers, and overlay layers to show only centered manuscript prose (when paired with Quick Review `v`, review tags and comments remain visible). |

---

## Keyboard Controls & Quick-Jump

| Keys | Action |
| :--- | :--- |
| `Ctrl+J` / `Alt+↓`, `Ctrl+K` / `Alt+↑` | Scroll viewport 1 **line** down / up |
| `j` / `↓`, `k` / `↑` | Move **paragraph** / item cursor down / up |
| `PgDn` / `Ctrl+D` / `Space`, `PgUp` / `Ctrl+U` / `b` | Jump 1 **page** down / up |
| `n` / `]` / `→`, `p` / `[` / `←` | Next / previous **scene** (in Bible view: select next/previous linked entity) |
| `N` / `}`, `P` / `{` | Next / previous **chapter** |
| `)` / `>`, `(` / `<` | Next / previous **act** (`Act I` / `II` / `III`) |
| `Home` / `0`, `End` / `$` | First / last paragraph of current scene |
| `g`, `G` | Jump directly to **start** (`Ch 1.1 ¶1`) / **end** of **novel** |
| `J` or `:` | Open **Quick-Jump** bar (`start`, `end`, `ch2`, `2.1`, `#5`, `act2`, `p8`, `tag`, `slow`, `confusing`, `clunky`, `zen`, `theme:nord`) |
| `v` | Toggle **Quick Review** mode in Manuscript reader view |
| `z` | Toggle **Zen Mode** (prose only, no chrome or layers) |
| `T` / `\` | Toggle collapsible **Manuscript Spine** & active entity rail |
| `m` / `[` / `]` *(in Stats)* | Switch Stats sub-tabs between **`1·Overview & Pacing`** and **`2·Trends & Snapshots`** |
| `j`/`k`, `x`, `Enter` *(in Stats)* | Scroll chapters (or select snapshots in Tab 2), expand all chapters (`x`), or open selected chapter (`Enter`) |
| `m` *(in Outline)* | Toggle between **Split Dramaturgy** list and 3-column **Act Corkboard** |
| `s`, `u`, `y`, `c`, `R`, `X` *(in Quick Review)* | Toggle paragraph tag (**`SLOW`** `s`, **`CONFUSING`** `u`, **`CLUNKY`** `y`), add **comment** (`c`), **resolve** (`R`), or clear tags (`X`/`Bksp`) |
| `.` / `'`, `,` / `;` | Jump to **next / previous** review-tagged paragraph across the manuscript |
| `w`, `+` / `=`, `-` | Cycle **column width** (`80 → 120 → full`) or widen/narrow by 10 cols |
| `e`, `a`, `c`, `t`, `l` | Toggle Entities, Attribution, Comments/Conflicts, Review Tags, or Lint layer |
| `f` | Toggle **Follow** mode (ON by default) |
| `Enter` or `i` | Inspect active paragraph's entity in Story Bible (or follow selected graph link / hit) |
| `x` | Expand or collapse the **Relationships** graph links panel in Story Bible view |
| `Backspace` or `B` | Jump back to the previous entity in Story Bible link history |
| `/` or `F` *(in Bible)* | Filter Story Bible entities live by name, alias, ID, or archetype (`Esc` clears filter) |
| `E` or `Ctrl+E` | **Edit** active paragraph in prose editor, or open interactive `huh` **form** for Bible entity / Outline Scene Sheet |
| `o`, `O` | Insert a new paragraph **below** (`o`) or **above** (`O`) active paragraph |
| `S` | Create a new **scene** (Manuscript/Outline) or **Story Bible note** (`type:Title`) |
| `C`, `R` | Add anchored **comment/todo** (`C`) or **resolve** open comment/conflict (`R`) |
| `Tab`/`Shift+Tab`, `←`/`→` *(in forms)* | Move between form fields (`Tab`/`Shift+Tab`) or change `Select`/`Confirm` widgets (`←`/`→`) |
| `Ctrl+S` / `Alt+Enter`, `Esc` | Save human-attributed edit/form (`Ctrl+S`) or cancel (`Esc`) |
| `Ctrl+B` / `Alt+B`, `Alt+I` / `Ctrl+T` | Insert `**bold**` or `*italic*` Markdown formatting markers inside the editor |
| `1`–`5` / `F1`–`F5` / `Tab` | Switch pane view (`Manuscript`, `Bible`, `Outline`, `Stats`, `Search`) |
| `/` | Enter Search query (`Enter` apply, `Esc` cancel) |
| `?` | Toggle expanded keybinding help |
| `r` | Force reload from disk |
| `q` / `Ctrl+C` | Quit |

### Custom Keybindings, Column Defaults & Theme (`.novel.json` / `config.json`)

Every action keybinding and theme seed color can be configured per-project (`.novel.json`) or globally (`~/.config/novel/config.json`) under `"studio"`:

```json
{
  "studio": {
    "columnWidth": "120",
    "theme": {
      "preset": "catppuccin",
      "accent": "#89B4FA"
    },
    "keybindings": {
      "edit": ["f9"],
      "insert_below": ["ctrl+o"],
      "add_comment": ["M"]
    }
  }
}
```

Supported `theme.preset` values are `"midnight"` (default), `"catppuccin"`, `"nord"`, `"gruvbox"`, `"tokyo-night"`, and `"rose-pine"`. Any of `background`, `foreground`, `accent`, `secondary`, `success`, `warning`, or `danger` can be overridden with hex colors (`#RRGGBB`), and all surface elevations and contrast badges are derived from those seeds.

Unset actions keep their default bindings shown above. Human edits made in `novel studio` automatically acquire a cooperative lock lease, create a session snapshot before the first save, and record 2D `Author × human` attribution (`human` for new sentences, `human_edited_ai` when revising AI prose).

---

## Follow-by-Default & MCP Integration

When **`[f]` Follow** is enabled (the default):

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
