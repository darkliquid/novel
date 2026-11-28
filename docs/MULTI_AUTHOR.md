# Multi-Author Collaboration, Attribution & Sync

`novel-mcp` tracks contributions along **two dimensions — Author Identity $\times$ Mode (`human`, `ai`, `human_edited_ai`)**—and pairs it with a conflict-safe synchronization workflow (`novel sync`) so multiple writers and AI agents can work together without losing prose or muddling attribution.

---

## Why Co-Authors Need Separate Working Copies

**Do not have two authors open and edit files directly inside the same shared Dropbox / iCloud / Syncthing folder at the same time.**

1. **Passive cloud sync destroys identity:** When a chapter file changes via Dropbox while `novel` is not running, no local tool can reliably tell whether a change was typed locally in NEO Editor by Alice or synced over the network from Bob—leading to mis-attribution.
2. **Simultaneous external edits cause file clobbering & `"conflicted copy"` files:** Editing `book.json` or `chapters/ch-01.html` in two copies of NEO Editor inside one live synced folder races on writes and creates duplicate conflict files.

Instead, every author keeps a **separate local working copy** (for example `~/Novels/alice-my-book` and `~/Novels/bob-my-book`) and periodically runs `novel sync` against either a **Shared Folder Hub** (Dropbox/iCloud/NAS) or a **Git Remote**.

---

## How 2D Sharded Attribution Works

Rather than embedding fragile `<span data-ia="...">` tags into your HTML/Markdown files (which external editors can silently strip and long word-chains bloat), `novel` stores clean prose on disk and records **normalized sentence & 4-word shingle fingerprints** in sharded append-only JSONL files:

```text
my-novel/
├── chapters/ch-*.html                  # Clean prose — zero inline attribution tags
└── attribution/
    ├── alice.9f2c1a.jsonl              # Written ONLY by Alice's machine (device 9f2c1a)
    ├── alice.4b8e0d.jsonl              # Written ONLY by Alice's laptop  (device 4b8e0d)
    └── bob.7c3a91.jsonl                # Written ONLY by Bob's workstation (device 7c3a91)
```

- **Device Isolation (`XDG` state/config):** Each machine generates a persistent 6-character device ID stored outside the book folder (`$XDG_CONFIG_HOME/novel-mcp/device-id`). Two machines never append to the same `.jsonl` file, eliminating ledger sync conflicts.
- **Agent writes default to `ai`:** Any prose or Story Bible note written via `novel-mcp` (`write_scene`, `replace_passage`, `apply_comment_suggestion`, `upsert_note`, `derive_bible`) or `novel scene write --ai` automatically stamps new/changed sentences under `<author>:ai`.
- **External human writes stamp cleanly at sync time:** When `novel sync` runs, untracked sentences added since the last sync baseline are stamped under `<author>:human`.
- **Mixed / Human-Edited AI tracking:** If a human author edits an AI-generated sentence in NEO Editor or Vim, `novel attribution` matches its 4-word shingles (at $\ge 25\%$ overlap) against the AI shard and classifies it as **`human_edited_ai`**, preserving both who generated the original AI scaffold (`bob:ai`) and who revised it (`alice:human`).
- **Signing off / accepting AI prose:** Running `novel attribution accept <scene|chapter|note|all> --author Alice` records `human_accepted` entries once you have reviewed or rewritten an AI-assisted section.

---

## Workflow A: Syncing via a Shared Folder Hub (Dropbox / iCloud / NAS)

Use this when co-authors share a synced folder (`~/Dropbox/NovelHub/my-book`) and want zero Git setup.

### 1. Initial Setup
Author A puts the canonical project in the shared folder, and **each author creates their own local working copy outside Dropbox**:

```bash
# Author A creates the shared hub once, then clones a separate working copy:
novel init --title "Shared Sky" --author "Alice" ~/Dropbox/NovelHub/shared-sky
novel sync clone ~/Dropbox/NovelHub/shared-sky ~/Novels/shared-sky-alice --author Alice

# Author B clones their own working copy on their machine:
novel sync clone ~/Dropbox/NovelHub/shared-sky ~/Novels/shared-sky-bob --author Bob
```

### 2. Daily Writing & Syncing
Each author edits their own local copy freely in NEO Editor, Obsidian, VS Code, or via `novel mcp --author <name>`, then syncs when ready:

```bash
novel sync -p ~/Novels/shared-sky-alice --author Alice
```

### What `novel sync` Does Every Run
1. **Mandatory Pre-Sync Snapshot:** Creates `snapshots/<ts>-pre-sync-.../` locally *before* touching any file. If a merge ever goes unexpectedly, you can immediately roll back via `novel snapshot restore <snapshot-name>`.
2. **Stamps External Human Edits:** Diffs against `.novel/sync-base/` and records new non-AI sentences into `attribution/<author>.<device>.jsonl` as `<author>:human`.
3. **Acquires Hub Lock & Runs Domain-Aware 3-Way Merge:**
   - **Chapters (`chapters/ch-*`):** Merged paragraph-by-paragraph against `.novel/sync-base/`. Disjoint edits by Alice and Bob in the same chapter merge automatically.
   - **Overlapping Same-Paragraph Edits:** If both authors modified the exact same paragraph differently, **neither version is overwritten or corrupted with `<<<<<<<` markers**—`novel sync` preserves both paragraphs sequentially and files an open `sync_conflict` comment in `comments/comments.jsonl`.
   - **`book.json`:** Merges chapter lists and recalculates word counts without failing on volatile local cursor (`lastPosition`) fields.
   - **`attribution/*.jsonl`, `notes/`, `links/edges.jsonl`, `comments/comments.jsonl`:** Merged CRDT-style by set union / latest timestamp.
4. **Publishes & Updates Baseline:** Atomically writes the synchronized state to the hub and updates `.novel/sync-base/`.

---

## Workflow B: Syncing via Git Remote

For technical co-authors using GitHub/GitLab/SSH remotes:

- Raw `git pull` / `git merge` frequently hits spurious conflicts on volatile `book.json` metadata (`modified`, `wordCount`, `lastPosition`) and single-line HTML `<p>` chapters.
- Passing **`--git`** runs `novel sync`'s exact same **pre-sync snapshot $\rightarrow$ `<author>:human` attribution stamp $\rightarrow$ domain-aware 3-way merge** on top of `git fetch`, `git merge-base`, and `git push`:

```bash
# In your cloned Git repository:
novel sync -p . --git --author Alice
```

Local rebuildable caches (`.novel/sync-base`, `.novel/index.db`, `.novel/locks`) are automatically excluded when `novel sync --git` stages and commits your work.

---

## Inspecting Attribution & Rolling Back

```bash
# Project & chapter attribution summary (plus CSV export via `novel stats`)
novel attribution
novel attribution --granularity scene
novel stats --granularity scene --format csv --out scene-attribution.csv

# Inspect every sentence in Scene 1
novel attribution inspect 1
novel scene read 1 --attribution

# Stamp any new local external-editor prose as human without syncing
novel attribution stamp --author Alice

# Roll back if a sync produced an unexpected merge
novel snapshot list
novel snapshot restore <pre-sync-snapshot-name>
```
