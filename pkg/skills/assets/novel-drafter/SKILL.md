---
name: novel-drafter
description: Draft or expand scenes using token-budgeted drafting context, non-canonical entity linking, ETag merges, and Bible sync.
---

# Novel Drafter — Context-Aware Scene Drafting

## 1. Gather Compact Drafting Context
Never read the entire novel blindly into context when drafting a single scene. Pull a budgeted packet instead:
- **CLI:** `novel context --scene <ref> --tail-words 300 --rag-top-k 5 --json`
- **MCP:** `get_drafting_context`

This returns:
- The target `SceneSheet` (POV, goal, conflict, turn, cast, polarity)
- Trailing words from the prior scene + previous 2 scene sheets
- Active Bible cards and 1-hop relationships for entities in the scene
- Open editorial comments anchored to the scene
- Hybrid FTS5 + vector RAG hits for continuity

For targeted lore lookup, run `novel search "<query>"` / `search_hybrid`. In linked multi-book series, also run `series_search` for cross-book continuity; in multi-author projects (`sync` configured), run `sync_project` before drafting and resolve any open `sync_conflict` comments first.

## 2. Write With Alias & Explicit Link Discipline
- Refer to characters naturally in prose using names, nicknames, titles, or contextual aliases declared on their Bible cards; the `Gazetteer` resolves them automatically.
- When disambiguation is needed (or introducing a new explicit link), use `[[entity-id|surface text]]` in Markdown; `novel` converts this cleanly into `<span data-entity="type:id">surface text</span>` in NEO HTML.
- Respect POV limits and never leak `secret` or future plot meta-cards into scene narration (`novel audit` flags leaks).

## 3. Persist Safely & Sync Canon
- Capture `contentHash` from `read_chapter` and pass it as `expectedHash`:
  - **MCP:** `write_scene` (mode `replace` or `append`) or `replace_passage`
  - **CLI:** `novel scene write <ref> <markdown-file>`
- Update new discoveries back into the Bible (`upsert_note`, `link_entities`, `set_scene_sheet`). In linked series, `upsert_note` writes to the shared World Bible unless `fields: {"scope": "book"}` is set.
- If canon facts changed earlier chapters, file follow-ups with `add_comment` rather than rewriting unguarded text.
- If `sync` is active, call `sync_project` after finishing your scene/Bible updates so co-authors stay in sync cleanly.
