---
name: novel-writer
description: Router and operating protocol for AI agents driving a novel project via the `novel` CLI or `novel-mcp` MCP server. Covers write policies (`ask`, `comment-only`, `autonomous`), cooperative locks, ETag concurrency, and workflow selection.
---

# Novel Writer — Agent Operating Protocol

Use this skill whenever working inside a `novel-mcp` / NEO-compatible novel repository.

## 1. Check Project State & Policy First
- **CLI:** `novel overview --json` and `novel lock status`
- **MCP:** `project_overview`

Inspect `writePolicy` before mutating anything:
- `ask`: Read-only by default. Use `list_*` / `search_hybrid` / `get_drafting_context` / `get_stats` / `lint_prose` and propose changes rather than mutating prose.
- `comment-only`: Non-destructive annotations allowed (`add_comment`, `resolve_comment`); never rewrite prose directly.
- `autonomous`: Full prose, Bible, outline, and snapshot mutations allowed under cooperative locks and ETag (`expectedHash`) checks.

## 2. Concurrency & Safety Rules
1. Always acquire a lease before sustained multi-step edits if another human or agent is active:
   - CLI: `novel lock acquire chapter:<id> --owner <agent>`
   - MCP: `acquire_lock` / pass `leaseOwner` to `write_scene` and `replace_passage`.
2. Pass `expectedHash` from `read_chapter` when calling `write_scene` or `replace_passage` so optimistic 3-way paragraph merge catches concurrent edits cleanly.
3. Rely on automatic pre-edit chapter versions (`.novel/versions/`) and cut-prose darling preservation (`darlings.json`), and take named milestones with `novel snapshot create` / `create_snapshot`.

## 3. Workflow Routing
- **Outlining & Story Bible design:** load `novel-architect`.
- **Drafting or expanding scenes:** load `novel-drafter`.
- **Structural, pacing, or continuity audits:** load `novel-dev-editor`.
- **Prose polish, dialogue tightening, & Vale de-AI checks:** load `novel-line-editor`.
- **Style profiling & voice capture:** load `novel-voice-study`.
- **Importing EPUB/Markdown/MondoWrite, snapshots, comments triage, & visual prompts:** load `novel-atelier`.
