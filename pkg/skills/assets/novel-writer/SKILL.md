---
name: novel-writer
description: Router and operating protocol for AI agents driving a novel project via the `novel` CLI or `novel mcp` server. Covers write policies (`ask`, `comment-only`, `autonomous`), cooperative locks, ETag concurrency, multi-author sync, 2D attribution, shared series & setting Bibles, name governance, and workflow selection.
---

# Novel Writer — Agent Operating Protocol

Use this skill whenever working inside a `novel` / external-editor-compatible novel repository.

## 1. Check Project State, Sync & Policy First
- **CLI:** `novel overview --json` and `novel lock status`
- **MCP:** `project_overview` (inspect `writePolicy`, `activeAuthor`, `sync`, `openSyncConflicts`, `series`, `sharedBibleRoot`, and `workflowHints`)

Enforce `writePolicy` before mutating anything:
- `ask`: Read-only by default. Use `list_*` / `search_hybrid` / `get_drafting_context` / `scene_beats` / `get_stats` / `lint_prose` and propose changes rather than mutating prose.
- `comment-only`: Non-destructive annotations allowed (`add_comment`, `resolve_comment`); never rewrite prose directly.
- `autonomous`: Full prose, Bible, outline, sync, and snapshot mutations allowed under cooperative locks and ETag (`expectedHash`) checks.

## 2. Multi-Author Sync & 2D Attribution Protocol
- **Check `sync` first:** When `sync` (`hub` or `git`) is configured in `project_overview`, call `sync_project` (or `novel sync`) at session start to pull co-author changes and stamp offline external-editor prose, and again after finishing edits.
- **Resolve sync conflicts safely:** If `openSyncConflicts > 0` (or `sync_project` reports collisions), inspect `list_comments(kind="sync_conflict", status="open")`, read the dual-kept paragraphs via `read_scene`, unify them with `write_scene` / `replace_passage`, and call `resolve_comment`. Never delete unresolved dual-kept prose blindly.
- **Identity (`--author`):** Make sure `novel mcp --author "<Your Name>"` (or `NOVEL_AUTHOR`) matches the co-author you assist so AI mutations credit `<Your Name>:ai` accurately. Untracked pre-existing prose in mutated scenes/notes is automatically preserved as `human`; never call `novel attribution accept` without explicit human review.
- **Inspect provenance:** Call `get_attribution` (`novel attribution` / `novel attribution inspect 1`) to distinguish `human`, `ai`, and `human_edited_ai` contributions across authors.

## 3. Multi-Book Series, Shared Settings & Name Governance Protocol
- **Layered Bible resolution (`BibleRoots()`):** A book loads Story Bible notes, aliases, edges, and assets in precedence order `[Setting_1..N, SeriesRoot, BookRoot]`. Later roots overlay earlier ones seamlessly, while compatibility checks evaluate the union of global rules + all linked settings + series + book rules.
- **Shared settings & `@alias` shortcuts:** Books link one or more unordered settings via `novel.settings` in `book.json` (relative/absolute paths or `@alias` entries registered in global config via `novel setting register`). Series derive their settings automatically as the deduplicated union of their member books' settings (`Series.EffectiveSettings()`).
- **Series shared World Bible:** When `sharedBibleRoot` is present in `project_overview`, `upsert_note`, `derive_bible`, and `link_entities` write to the **series-wide shared World Bible** across all linked books. Consult `series_overview`, `series_search`, and `series_stats` before altering established characters, locations, or continuity rules. For plot spoilers, secrets, or book-private notes, pass `fields: {"scope": "book"}` on `upsert_note`.
- **Proactive name & setting hygiene:** Before coining new proper nouns (characters, locations, factions, objects, or incidental streets/shops), check `novel names available <name...> --target <setting> --scan-prose` (or `names_lookup` / `denylist_check`). Whenever a book belongs to one or more settings, run `novel names collisions <setting> --scan-prose --cross-series --filter-common --summary` and `setting_check` (`novel setting check`) during continuity/QA passes. Keep book/series-only exceptions in `<book>/names/exceptions.yaml` or `<series>/names/exceptions.yaml`, and bound cross-book cameos in `<setting>/names/exceptions.yaml` via `--book`/`--series`/`--entity`.

## 4. Concurrency & Safety Rules
1. Always acquire a lease before sustained multi-step edits if another human or agent is active:
   - CLI: `novel lock acquire chapter:<id> --owner <agent>`
   - MCP: `acquire_lock` / pass `leaseOwner` to `write_scene` and `replace_passage`.
2. Pass `expectedHash` from `read_chapter` when calling `write_scene` or `replace_passage` so optimistic 3-way paragraph merge catches concurrent edits cleanly.
3. Rely on automatic pre-edit chapter versions (`.novel/versions/`), mandatory `pre-sync` snapshots (`snapshots/`), and cut-prose darling preservation (`darlings.json`), and take named milestones with `novel snapshot create` / `create_snapshot`.
4. **Use built-in `novel edit-tools` instead of ad-hoc Python/shell scripts:** For bulk operations and compact diagnostics, use `novel edit-tools` (`triage`, `scan`, `rename`, `replace`, `export-dir`, `sync-dir`, `patch-sheets`). Every mutating `edit-tools` command is HTML-safe (preserves `<span data-entity="...">` and formatting tags), supports `--dry-run` + `--json`, creates a single pre-edit snapshot, and records attribution diffs automatically.

## 5. Workflow Routing
- **Outlining & Story Bible design:** load `novel-architect`.
- **Drafting or expanding scenes:** load `novel-drafter` (and `novel-prose-hygiene` for positive drafting defaults); use `novel edit-tools export-dir` / `sync-dir` for multi-chapter Markdown batches.
- **Structural, pacing, or continuity audits:** load `novel-dev-editor` and use `novel edit-tools triage --view all` / `scan` / `patch-sheets`, `novel scene beats <ref>` (MCP `scene_beats`), `novel stats --pos`, and `novel audit --pos`.
- **Prose polish, dialogue tightening, & de-AI forensic checks:** load `novel-line-editor` and run `novel lint --pos`, `novel edit-tools scan --pos` / `--pos-preset`, `novel edit-tools triage --view forensic` / `novel lint forensic` / `forensic_lint` (see `novel-prose-hygiene` `references/forensic-audit-gate.md`).
- **Standalone prose hygiene & anti-tell reference:** load `novel-prose-hygiene`.
- **Style profiling & voice capture:** load `novel-voice-study`.
- **Multi-mode critique passes (developmental, reader, cold-read, adversarial, personas, comprehensive, or parallel swarm):** load `novel-critique` (and `references/critique-modes.md`).
- **Chapter/scene opening hooks, closing kickers, & transitions:** load `novel-critique-hooks`.
- **External-perspective critiques (cultural consultant & domain expert):** load `novel-critique-perspectives`.
- **Deep semantic continuity, knowledge-state, forgotten-elements, cognitive-load, & reader-promise QA:** load `novel-qa-continuity` (and `references/structural-audits.md`).
- **Sequential reader-experience read-through, immersion breaks, & reader-trust QA:** load `novel-qa-experience`.
- **Qualitative line-editing, style-drift/pastiche checks, & tiered AI-writing QA:** load `novel-qa-prose` (and `references/ai-writing-patterns.md` / `references/good-prose.md`).
- **Shared Settings & Name Governance:** use `novel setting` (`init`, `build`, `info`, `list`, `register`, `add`, `remove`, `promote`, `demote`, `snapshot`, `check`, `audit-dossier`, `fix`), `novel names` (`list`, `lookup`, `available`, `collisions`, `denylist`, `exceptions`), and `novel note alias` (`add`, `remove`) — or MCP tools `setting_info`, `setting_build`, `setting_add`, `setting_promote`, `setting_check`, `setting_audit_dossier`, `setting_fix`, `names_list`, `names_lookup`, `names_collisions`, `denylist_manage`, and `denylist_check` (see `novel-architect`, `novel-qa-continuity`, and `novel-atelier`).
- **Importing EPUB/Markdown/MondoWrite (`--ner` Bible derivation), manuscript-wide renames, batch replacements, snapshots, multi-author sync, comments triage, & visual prompts:** load `novel-atelier`.
