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

For targeted lore lookup, run `novel search "<query>"` / `search_hybrid`. In linked multi-book series, also run `series_search` for cross-book continuity; in linked settings, honor Setting canon cards (`canonLock`, geography, world rules) surfaced in drafting context; in multi-author projects (`sync` configured), run `sync_project` before drafting and resolve any open `sync_conflict` comments first.

## 2. Write With Prose Hygiene & Link Discipline
Follow the positive drafting defaults in `novel-prose-hygiene` (Part I only — keep post-draft audit lists out of drafting context):
- **Rotate openings & closings:** vary chapter starts across mid-dialogue, physical work, blunt POV thought, concrete object, and atmosphere (≤25% weather/glare); end at least a third of chapters on quiet human images instead of phone pings or walking-off beats.
- **Natural dialogue:** run 3–6 clean lines with plain `said` or zero tags; reserve physical blocking for shifts in power or subtext, and let spoken lines carry tone without manner adverbs or clause-by-clause briefings.
- **Clean sentence craft:** prefer finite clauses over trailing participials, direct assertion over symmetrical negation, workhorse full stops/commas over habitual em-dashes and colons, and one telling concrete detail per beat.
- **Motif & POV discipline:** introduce personal motifs and kit specs once cleanly and trust reader memory thereafter; filter all lore strictly through the active POV; stop on the final image when a scene proves its theme.
- **Entity linking & incidental names:** before inventing incidental street, shop, tavern, or minor-character names in prose, check `names_lookup` (`novel names lookup "<name>"`) and `denylist_check` (`novel names denylist check`) so background names do not collide with existing cross-book entities or violate active denylists. Refer to characters naturally using names, nicknames, titles, or contextual aliases declared on their Bible cards (`Gazetteer` resolves them automatically). Use `[[entity-id|surface text]]` in Markdown when disambiguation is needed; `novel` converts this cleanly into `<span data-entity="type:id">surface text</span>` in NEO HTML. Never leak `secret` or future plot meta-cards into scene narration (`novel audit` flags leaks).

## 3. Persist Safely & Sync Canon
- Capture `contentHash` from `read_chapter` and pass it as `expectedHash`:
  - **MCP:** `write_scene` (mode `replace` or `append`) or `replace_passage`
  - **CLI (single scene):** `novel scene write <ref> --file <markdown-file> --ai --author "<Name>"`
  - **CLI (multi-chapter Markdown batch):** export chapters for parallel editing with `novel edit-tools export-dir ./drafts`, then sync modified files back in one snapshot-backed pass with `novel edit-tools sync-dir ./drafts --dry-run` followed by `novel edit-tools sync-dir ./drafts --ai --author "<Name>"` (replaces manual `scene write` loops).
- Update new discoveries back into the Bible (`upsert_note`, `link_entities`, `set_scene_sheet`, or `novel edit-tools patch-sheets` for batch `scenes/*.json` updates). In linked series, `upsert_note` writes to the shared World Bible unless `fields: {"scope": "book"}` is set.
- If canon facts changed earlier chapters, file follow-ups with `add_comment` rather than rewriting unguarded text.
- If `sync` is active, call `sync_project` after finishing your scene/Bible updates so co-authors stay in sync cleanly.
