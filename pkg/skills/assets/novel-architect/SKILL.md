---
name: novel-architect
description: Plan novels from premise to beat-mapped scene skeleton and relational Story Bible graphs using the `novel` CLI and MCP server.
---

# Novel Architect — Outlining & Story Bible Graph

## 1. Build or Import the Story Bible
- List existing templates and cards:
  - CLI: `novel note list --json`, `novel outline templates`
  - MCP: `list_notes`, `read_note`
- Create/update typed cards (`character`, `location`, `faction`, `object`, `event`, `rule`, `secret`, `plot`, `theme`, `idea`, `question`):
  - CLI: `novel note upsert --type character --title "Brandon Lee" --alias "Brandon,The Courier" --body "..."`
  - MCP: `upsert_note`
  - Always capture **non-canonical aliases** (`aliases` and `contextualAliases`) and physical visual anchors (`appearance`, `age`, `role`, `sensory_cues` in `fields`) so downstream linkers and visual prompt assembly work automatically.
- Wire causal and relational edges (`relationship`, `membership`, `ownership`, `location`, `causal`, `setup_payoff`, `conflict`):
  - CLI: `novel link <from> <to> --category setup_payoff --label "Chekhov's compass"`
  - MCP: `link_entities`

## 2. Multi-Framework Outline Projection
Select any framework (`flat`, `three-act`, `save-the-cat`, `story-circle`, `snowflake`, `seven-point`, `heros-journey`, `five-act`, `six-stages`, `kishotenketsu`, `romance`, `mystery`):
- CLI: `novel outline init save-the-cat`, `novel outline assign save-the-cat <scene-id> <beat-id>`, `novel outline audit save-the-cat`
- MCP: `assign_outline_beat`

## 3. Dramaturgy Scene Sheets
Populate POV, location, cast, goal, conflict, turn, change, and polarity (`+`, `-`, `+/−`, `−/+`, `=`):
- CLI: `novel stats --granularity scene --format csv` to verify balance.
- MCP: `set_scene_sheet`.

## 4. Visual Verification
- Render Graphviz or Mermaid maps before drafting:
  - CLI: `novel viz graph --format dot`, `novel viz setups`, `novel viz matrix`
  - MCP: `visualize_graph`

## 5. Multi-Book Series & Shared World Bible
Link multiple novels to one author and one shared World Bible (`notes/`, `links/edges.jsonl`, entity `assets/`):
- **CLI:**
  - `novel series init ./my-series --title "The Quartet" --author "Author Name"`
  - `novel series create-book -p ./my-series ./my-series/book-1 --title "Book One" --number 1`
  - `novel series add-book -p ./my-series ./existing-book --number 2 --migrate-bible`
  - `novel series overview`, `novel series search "<query>"`, `novel series stats --format csv`
- **MCP:** `series_overview`, `series_search`, `series_stats`.
- Book-local secrets/plot cards can remain isolated inside a book by setting `fields.scope = "book"`.
