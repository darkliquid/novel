# Multi-Author Collaboration, Attribution & Sync

`novel-mcp` tracks contributions along **two dimensions — Author Identity $\times$ Mode (`human`, `ai`, `human_edited_ai`)**—and pairs it with a conflict-safe synchronization workflow (`novel sync`) so multiple writers and AI agents can work together without losing prose or muddling attribution.

---

## Live Split-Pane Multi-Author Demo & E2E Harness

![Multi-Author Split-Pane Demo](demo/multi-author-demo.gif)

This 7-act scenario doubles as both our visual product walkthrough and our automated end-to-end test suite (`pkg/e2e`):

1. **Act I — Shared Hub & Working Copy Clones:** Initialize *The Glass Meridian* in a shared folder and clone separate working copies (`alice-work` and `bob-work`).
2. **Act II — Parallel Agent Work (`ai`):** Alice outlines and drafts Scene 1 (`--ai --author Alice`), while Bob builds characters & links Story Bible entities over `novel mcp --author Bob`.
3. **Act III — First Sync & Attribution Convergence:** Both authors sync (`pre-sync` snapshot + hub merge) and confirm matching word counts and 100% `ai` attribution split across `Alice:ai` and `Bob:ai`.
4. **Act IV — Off-Terminal External Editor Intermission:** Both authors close their terminals and revise prose and Story Bible notes directly on disk in their external editors (`human` edits + `human_edited_ai` revisions).
5. **Act V — Second Sync & 2D `(Author × Mode)` Matrix:** `novel sync` auto-stamps untracked local sentences, 3-way merges disjoint paragraph and note edits, and reports `human`, `ai`, and `human_edited_ai` across both authors.
6. **Act VI — Same-Paragraph Conflict & Resolution:** Concurrent edits to Paragraph 2 preserve both versions non-destructively, file an anchored `sync_conflict` comment, and converge cleanly after resolution.
7. **Act VII — Mandatory `pre-sync` Snapshot Rollback:** Recover an accidental scene overwrite using `novel stats compare` and `novel snapshot restore` against the automatic `pre-sync` snapshot.

**Recorded artifacts & reproduction commands:**
- Animated GIF: [demo/multi-author-demo.gif](demo/multi-author-demo.gif)
- High-resolution MP4 video: [demo/multi-author-demo.mp4](demo/multi-author-demo.mp4)
- Asciinema v2 cast (`asciinema play docs/demo/multi-author-demo.cast`): [demo/multi-author-demo.cast](demo/multi-author-demo.cast)
- VHS reference tape: [demo/multi-author-demo.tape](demo/multi-author-demo.tape)

```bash
mise run e2e                      # Run the 7-act multi-author assertions headlessly in CI/local dev
mise run demo                     # Record fresh split-pane tmux/ffmpeg artifacts into docs/demo/
novel demo --verify-only          # Execute the 7-act scenario directly via the CLI binary
```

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

---

## Configuring MCP Harnesses for Co-Authors

The cleanest setup is to store your contributor identity, write policy, and sync preferences in **`<working-copy>/.novel.json`** (which also inherits nested parent workspace/series `.novel.json` files) or your OS global config (`~/.config/novel/config.json` on Linux, `~/Library/Application Support/novel/config.json` on macOS, `%AppData%\novel\config.json` on Windows, with `%ProgramData%\novel\config.json` / `/etc/novel/config.json` as system fallbacks):

```bash
# Set your default contributor name globally once
novel config set --global --author "Alice" --policy autonomous

# Or configure per-working-copy overrides in .novel.json (automatically created by `novel sync clone`)
novel config set -p /path/to/alice-working-copy --author "Alice" --sync-transport git --policy autonomous
novel config show -p /path/to/alice-working-copy
```

When your MCP harness runs from inside your local working copy (`pwd`-aware tools like Antigravity, Claude Code, Codex CLI, or Cursor/VS Code), you can omit `-p` completely—`novel mcp` automatically discovers the enclosing `book.json` and `.novel.json` (falling back to `NOVEL_PROJECT` if set):

```json
{
  "mcpServers": {
    "novel": {
      "command": "novel",
      "args": ["mcp"]
    }
  }
}
```

*(For desktop apps without a workspace `pwd`, pass `"-p", "/path/to/alice-working-copy"` or `"cwd": "/path/to/alice-working-copy"`—never point at the shared hub folder.)*

*(CLI `--author` / `--policy` flags and `NOVEL_AUTHOR` / `NOVEL_WRITE_POLICY` env vars still take highest precedence if you need a one-off override. In Git mode, `novel sync --git` automatically excludes local `.novel.json` from shared commits so co-authors' local settings never collide.)*

- **Protocol-level agent guidance:** `novel mcp` automatically sends initialization `instructions` and returns `activeAuthor`, `sync`, `openSyncConflicts`, and `workflowHints` in `project_overview` so agents know to run `sync_project` before/after work sessions and resolve `sync_conflict` comments.
- **Pre-mutation offline protection:** Before `write_scene`, `replace_passage`, `apply_comment_suggestion`, or `upsert_note` modifies a scene/note, `novel mcp` automatically stamps any untracked offline edits in that target as `<activeAuthor>:human` so human prose isn't shadowed by an agent edit.
- **Export skills for full guidance:** Run `novel skills export .agents/skills` (or `.claude/skills`) so agents also follow all sync, series World Bible, alias, and de-AI craft rules.
