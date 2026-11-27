---
name: novel-atelier
description: Manage manuscript imports (EPUB, Markdown, MondoWrite), Story Bible derivation, editorial comment triage, snapshots/backups, and visual prompt assembly.
---

# Novel Atelier — Housekeeping, Import & Visual Prompts

## 1. Import & Derive Existing Manuscripts
Bring existing drafts into NEO-compatible projects and automatically extract Story Bible entities and co-occurrence links:
- **EPUB:** `novel import epub draft.epub ./my-novel --derive-bible`
- **Giant Markdown:** `novel import markdown manuscript.md ./my-novel --derive-bible --link-prose`
- **MondoWrite:** `novel import mondowrite ./mondo-dir ./my-novel`
- **Re-derive / enrich an existing project:** `novel note derive --min-mentions 2 --link-prose` or MCP `derive_bible`

## 2. Triage Comments & Version History
- List open todos/questions: `novel comment list --status open` / `list_comments`
- Resolve or apply fixes: `novel comment resolve <id>`, `novel comment apply <id>`
- Track draft evolution across time:
  - `novel snapshot create` / `create_snapshot`
  - `novel snapshot zip backup.zip`
  - `novel stats compare --from earliest --to latest --granularity chapter --format csv`

## 3. Reference-Consistent Visual Prompt Assembly
Assemble character/location physical anchors, project tone constraints, and reference asset paths so an external generator or agent maintains visual continuity:
- Link generated or reference images: `novel asset link image.png --target <id> --slot portrait --prompt "..."`
- Assemble prompt bundle: `novel asset prompt <target> --slot scene_illustration --json` or MCP `assemble_asset_prompt`.
