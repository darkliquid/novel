# `novel studio` — Terminal-Centric Companion Viewer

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
novel studio manuscript --once --layers entities,attribution,comments
```

---

## Clean Prose & Display Layers

In **Manuscript** view, `novel studio` renders stripped, wrapped plain prose (`PlainText`) with **zero raw HTML or Markdown link syntax**. Four independent **Display Layers** can be toggled on top of clean prose:

| Key | Layer Flag | Backing Engine | What It Shows |
| :---: | :--- | :--- | :--- |
| **`e`** | `entities` *(default ON)* | [`Gazetteer`](../pkg/linker/linker.go) + `EntityRefs` | Highlights Story Bible entity mentions by archetype color and previews cards in the active paragraph. |
| **`a`** | `attribution` | [`AnalyzePlain`](../pkg/attribution/analyze.go) | Shows per-scene percentages and 2D `(Author × Mode)` sentence badges (`[H:author]`, `[H+AI:author]`, `[AI:author]`). |
| **`c`** | `comments` *(default ON)* | [`comments`](../pkg/comments/comments.go) | Displays anchored todos, continuity notes, and `⚠ SYNC_CONFLICT` warnings inline beneath their paragraph. |
| **`l`** | `lint` *(default OFF)* | [`AnalyzeNative`](../pkg/lint/native.go) | On-demand fiction diagnostics (filter words/1k, `-ly` adverbs/1k, crutch words, AI-tell pattern hits). |

---

## Keyboard Controls

| Keys | Action |
| :--- | :--- |
| `j` / `↓`, `k` / `↑` | Move paragraph / item cursor |
| `PgDn` / `Ctrl+D`, `PgUp` / `Ctrl+U` | Page down / up (`Home`, `End` / `G` jump to start/end) |
| `n` / `]` / `→`, `p` / `[` / `←` | Next / previous scene (in Manuscript view) |
| `e`, `a`, `c`, `l` | Toggle Entities, Attribution, Comments/Conflicts, or Lint layer |
| `f` | Toggle **Follow** mode (ON by default) |
| `g` or `Enter` | Inspect active paragraph's entity in Story Bible (or jump to Outline/Search hit) |
| `1`–`5` / `F1`–`F5` / `Tab` | Switch pane view (`Manuscript`, `Bible`, `Outline`, `Stats`, `Search`) |
| `/` | Enter Search query (`Enter` apply, `Esc` cancel) |
| `r` | Force reload from disk |
| `q` / `Ctrl+C` | Quit |

---

## Follow-by-Default & MCP Integration

When **`[f]` Follow** is enabled (the default):

1. **MCP → Studio (automatic tracking):** Whenever your agent calls `read_chapter`, `read_scene`, `write_scene`, `replace_passage`, `read_note`, `upsert_note`, `get_drafting_context`, `get_attribution`, `lint_prose`, `add_comment`, or `apply_comment_suggestion`, `novel-mcp` updates `.novel/studio-state.json`. Open `novel studio` panes automatically track to the touched scene/note and enable the matching layer (`attribution`, `lint`, or `comments`).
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
