---
name: novel-atelier
description: Manage manuscript imports (EPUB, Markdown, MondoWrite), Story Bible derivation, editorial comment triage, snapshots/backups, and visual prompt assembly.
---

# Novel Atelier — Housekeeping, Import & Visual Prompts

## 1. Import & Derive Existing Manuscripts
Bring existing drafts into NEO-compatible projects and automatically extract Story Bible entities and co-occurrence links:
- **EPUB:** `novel import epub draft.epub ./my-novel --derive-bible --ner` (`--ner` pre-classifies `PERSON`→`character`, `GPE`/`LOC`/`FAC`→`location`, `ORG`→`faction`)
- **Giant Markdown:** `novel import markdown manuscript.md ./my-novel --derive-bible --ner --link-prose`
- **MondoWrite:** `novel import mondowrite ./mondo-dir ./my-novel`
- **Re-derive / enrich an existing project:** `novel note derive --ner --min-mentions 2 --link-prose` or MCP `derive_bible`
- **Hygiene audit (with POS proper-noun detection):** `novel audit --pos` (catches sentence-initial uncarded proper nouns while suppressing shouted ALL-CAPS words)
- **Enroll imported manuscripts into a shared setting:** run `novel setting build <setting-dir> --from <book-or-series>` (MCP: `setting_build`) to create a setting with a non-destructive candidate & conflict report, or `novel setting add <setting-dir> <book-or-series>` (MCP: `setting_add`) to link into an existing setting with a preflight compatibility check.

## 2. Triage Comments & Version History
- List open todos/questions: `novel comment list --status open` / `list_comments`
- Resolve or apply fixes: `novel comment resolve <id>`, `novel comment apply <id>`
- Triage & remediate `setting_drift` findings: `novel setting fix --dry-run --out-plan fixplan.yaml` (preview renames/merges/canon syncs), `novel setting fix --suggest-comments` (file anchored `setting_drift` comments), or `novel setting fix --apply --plan fixplan.yaml` (snapshot-backed application via `edittools.Rename` + canon sync; MCP: `setting_fix` with `mode: "plan" | "comments" | "apply"`).
- Track draft evolution across time:
  - `novel snapshot create` / `create_snapshot`
  - `novel snapshot zip backup.zip`
  - `novel stats compare --from earliest --to latest --granularity chapter --format csv`

## 3. Reference-Consistent Visual Prompt Assembly
Assemble character/location physical anchors, project tone constraints, and reference asset paths so an external generator or agent maintains visual continuity:
- Link generated or reference images: `novel asset link image.png --target <id> --slot portrait --prompt "..."`
- Assemble prompt bundle: `novel asset prompt <target> --slot scene_illustration --json` or MCP `assemble_asset_prompt`.

## 4. Attribution & Multi-Author Sync
- Inspect 2D (`Author × human/ai`) attribution: `novel attribution`, `novel attribution inspect 1`, `get_attribution`
- Claim/accept AI scaffolding after human revision: `novel attribution accept <scene|chapter|note|all> --author <name>`
- Multi-author sync (always creates a `pre-sync` snapshot first, then stamps external edits + 3-way merges):
  - Shared hub: `novel sync clone <hub-dir> <local-dir>` and `novel sync --hub <hub-dir>`
  - Git remote: `novel sync --git` or MCP `sync_project`.

## 5. Batch Editing, Renaming, Directory Sync & Diagnostics (`novel edit-tools`)
Avoid writing one-off Python or shell scripts for bulk manuscript housekeeping—use `novel edit-tools` instead (HTML-safe, snapshot-backed, attribution-aware, `--dry-run` + `--json`):
- **Manuscript-wide entity/term rename (longest-first across chapters, notes, sheets, manifest):**
  - `novel edit-tools rename --pair "Elena Vance=Elena Cross" --pair "Vance=Cross" --dry-run`
  - Or load from YAML/JSON: `novel edit-tools rename --map renames.yaml --ai --author "<Name>"`
- **Export/sync per-chapter or per-scene Markdown directories:**
  - `novel edit-tools export-dir ./drafts` (or `--by-scene`)
  - `novel edit-tools sync-dir ./drafts --dry-run` -> `novel edit-tools sync-dir ./drafts --ai --author "<Name>"`
- **Transactional batch exact-literal replacements (with `expect_matches`/`max_matches` guards):**
  - `novel edit-tools replace --spec fixes.yaml --dry-run` -> `novel edit-tools replace --spec fixes.yaml --ai`
- **Batch scene-sheet updates (`scenes/*.json`):**
  - `novel edit-tools patch-sheets --spec sheets.yaml --dry-run` (supports `synopsis_append`, `add_cast`, `remove_cast`)
- **Exhaustive scan & compact triage:**
  - `novel edit-tools scan --scope all --term <banned-or-stale> --check-punctuation --word-counts --openings --fail-on-match` (also supports `--pos <tag>` and `--pos-preset <passive|progressive|vbg-opener|adverb-tag>`)
  - `novel edit-tools triage --view all` (or `--view forensic|audit|stats`, `--rule <id>`, `--section openings|weather|ngrams|motifs|head-hops|timeline`)
