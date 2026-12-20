# novel

**A fast, single-binary, pure-Go (`CGO_ENABLED=0`) CLI toolkit and Model Context Protocol (MCP) server for writing, outlining, analysing, linting, visualizing, and managing novels and multi-book series.**

Built to work cleanly alongside local-first writing apps—and heavily inspired by both **[NEO Editor](https://github.com/hughhowey/neo)** (by Hugh Howey) and **[MondoWrite](https://mondowrite.app)** (by Sébastien Piconnier)—`novel` lets humans edit in their favorite UI while AI agents and terminal workflows collaborate safely on the exact same project directory.

![novel studio TUI Demo](docs/demo/studio-demo.gif)

*Interactive `novel studio` TUI (`novel demo --studio --out-dir docs/demo` · [MP4](docs/demo/studio-demo.mp4) · [Asciinema `.cast`](docs/demo/studio-demo.cast) · [Full Studio Guide](docs/STUDIO.md)) — showcasing centered manuscript reading & Spine (`T`), toggleable right-margin Display Layers (`e`/`a`/`c`/`t`/`l`), Quick Review tagging (`v` + `s`/`u`/`y`), Zen Mode (`z`), in-place prose editing (`E`), split Story Bible & `h-m-m` relationship tree (`x`), Outline Dramaturgy & Act Corkboard (`m`), Stats Telemetry & Snapshot Trends, Search preview, and derived theme presets.*

---

## Table of Contents

- [`novel studio` — Interactive Terminal UI](docs/STUDIO.md)
- [Inspirations & Ecosystem Compatibility](#inspirations--ecosystem-compatibility)
  - [Working Side-by-Side with NEO Editor](#working-side-by-side-with-neo-editor)
  - [Using & Migrating from MondoWrite](#using--migrating-from-mondowrite)
- [Installation & Optional Dependencies](#installation--optional-dependencies)
- [5-Minute Quickstart](#5-minute-quickstart)
- [MCP Integration Across Agent Harnesses](#mcp-integration-across-agent-harnesses)
  - [Write Policies (`ask` / `comment-only` / `autonomous`)](#write-policies-ask--comment-only--autonomous)
  - [Exporting Embedded Agent Skills (`SKILL.md`)](#exporting-embedded-agent-skills-skillmd)
  - [Harness Configurations (`agy`, Claude Code, Claude Desktop, Codex, Cursor/VS Code)](#harness-configurations)
- [Feature Guide](#feature-guide)
  - [1. Story Bible Graph & Archetypes](#1-story-bible-graph--archetypes)
  - [2. Non-Canonical Alias Linking & Hygiene Audits](#2-non-canonical-alias-linking--hygiene-audits)
  - [3. Multi-Book Series & Shared World Bible](#3-multi-book-series--shared-world-bible)
  - [4. Multi-Framework Outlining & Scene Sheets](#4-multi-framework-outlining--scene-sheets)
  - [5. Hybrid RAG Search & Drafting Context Packets](#5-hybrid-rag-search--drafting-context-packets)
  - [6. Multi-Granularity Readability, Stylometrics & Comparisons](#6-multi-granularity-readability-stylometrics--comparisons)
  - [7. Fiction Craft & De-AI Linting (Native + Vale)](#7-fiction-craft--de-ai-linting-native--vale)
  - [8. Hierarchical Comments & Todos (`add` / `resolve` / `apply`)](#8-hierarchical-comments--todos)
  - [9. Visual Assets & Reference-Aware Prompt Assembly](#9-visual-assets--reference-aware-prompt-assembly)
  - [10. Graph Visualizations (`DOT`, `Mermaid`, `setups`, `matrix`)](#10-graph-visualizations)
  - [11. Importing (`epub`, `markdown`, `mondowrite`, `note derive`) & Exporting](#11-importing--exporting)
  - [12. Multi-Agent Concurrency, Locks, Snapshots & Darlings](#12-multi-agent-concurrency-locks-snapshots--darlings)
  - [13. 2D Attribution (`Author × Human/AI`) & Multi-Author Sync](#13-2d-attribution-author--humanai--multi-author-sync)
  - [14. Shared Settings, Name Registry, Denylists & Compatibility Checking](#14-shared-settings-name-registry-denylists--compatibility-checking)
  - [15. Front & Back Matter, Paratext & Chapter Epigraphs](#15-front--back-matter-paratext--chapter-epigraphs)
  - [16. Blank-Slate Drafting, Inline Breaks & Studio Editing](#16-blank-slate-drafting-inline-breaks--studio-editing)
- [MCP Tool Reference (59 Tools)](#mcp-tool-reference-59-tools)
- [Development](#development)

---

## Inspirations & Ecosystem Compatibility

### Working Side-by-Side with NEO Editor

**[NEO](https://github.com/hughhowey/neo)** proved that novel projects should live in plain, local-first folders rather than opaque databases. By default (`--format neo-html`), `novel init` creates a **NEO-compatible** layout:

- `book.json` — manifest, chapter order/titles, goals, and word counts (with `novel` extensions tucked safely under `"novel"`).
- `chapters/ch-*.html` — HTML chapter files using NEO's `<p class="scene-break">***</p>` scene delimiter.
- `darlings.json` — automatic archive of cut/replaced passages so deleted prose is never lost.
- `stickies.json` — chapter-level sticky notes.
- `snapshots/` — timestamped NEO-compatible snapshots (`<ts>-<kind>-<ch>-<words>-<id>/snapshot.json`).

**How to use together:** Point `novel` or `novel mcp` directly at an existing NEO project folder (`~/Documents/NEO Library/book-...`). You can keep writing chapters interactively in NEO while agents read context, lint prose, maintain the Story Bible, and file margin comments—guarded by `flock`, cooperative leases, and optimistic hash checks (`expectedHash`).

*(Prefer pure Markdown chapters? Pass `--format markdown` to `novel init`.)*

### Using & Migrating from MondoWrite

**[MondoWrite](https://mondowrite.app)** inspired `novel`'s relational Story Bible model, dramaturgy scene sheets (goal, conflict, turn, change, polarity), multi-framework beat projections, setup-and-payoff wires, and dialogue-masked Vale prose workflows.

**How to migrate or interop:**

```bash
# Convert an existing MondoWrite project directory (cosmos.json, cartes/, manuscrit/, medias/)
novel import mondowrite ~/Dropbox/Projects/MyNovel ./my-novel-neo

# Also attach it directly to a shared-world series if desired
novel import mondowrite ~/Dropbox/Projects/Book2 ./my-series/book-2 --series ./my-series --book-number 2
```

Notes, aliases, relationships, setup/payoff wires, dramaturgy fields, `[[cosmos:...]]` links, and media files are converted cleanly into NEO HTML + sharded `notes/` & `links/edges.jsonl`. For live folders still open in MondoWrite, `novel`'s lock manager automatically checks for MondoWrite's `verrous/` lock files before mutating.

---

## Installation & Optional Dependencies

### Option 1: Prebuilt Static Binary (Recommended)

Download the latest archive for Linux, macOS, or Windows (`amd64` / `arm64`) from [GitHub Releases](https://github.com/darkliquid/novel/releases), extract `novel`, and place it on your `$PATH`.

### Option 2: Install via Go (`Go 1.27+`)

```bash
CGO_ENABLED=0 go install github.com/darkliquid/novel/cmd/novel@latest
```

*(Because SQLite FTS5 runs via embedded WASM using `ncruces/go-sqlite3`, no C compiler or `gcc` is required.)*

### Option 3: Build from Source with `mise`

```bash
git clone https://github.com/darkliquid/novel.git
cd novel
mise install
mise run build
# Produces ./novel
```

### Optional Companion Tools

| Tool | Purpose | Required? |
| :--- | :--- | :--- |
| **[Vale](https://vale.sh)** (`>= 3.x`) | Enables embedded `NovelCraft` & `AITells` prose rules alongside `novel`'s built-in linter | Optional (`novel lint --no-vale` works offline without it) |
| **[Graphviz](https://graphviz.org)** (`dot`) | Renders `novel viz graph` and `novel viz setups` `.dot` output into SVG/PNG | Optional (Mermaid `--format mermaid` also supported) |
| **[Ollama](https://ollama.com)** / OpenAI API | Upgrades semantic RAG search from the zero-dependency built-in 384-dim embedder to neural embeddings | Optional (`auto` uses built-in offline embeddings by default) |

To switch embeddings from built-in pure-Go to Ollama or OpenAI, set environment variables or edit `novel.embed` in `book.json`:

```bash
export NOVEL_EMBED_PROVIDER=ollama   # or openai | builtin | auto
export NOVEL_EMBED_URL=http://localhost:11434
export NOVEL_EMBED_MODEL=nomic-embed-text
# For OpenAI-compatible endpoints:
# export NOVEL_EMBED_API_KEY=...
```

---

## 5-Minute Quickstart

Start a project from scratch—or import an existing `.epub` or giant `.md` manuscript and auto-derive its Story Bible:

```bash
# 1. Export embedded agent skills into your project so any AI agent knows the workflow
novel skills export .agents/skills

# 2A. Initialize a brand-new NEO-compatible project:
novel init --title "Harbor Shadows" --author "Jane Writer" ./harbor-shadows
# (OR) 2B. Import an existing EPUB/Markdown manuscript & automatically extract characters/locations/links:
novel import epub ./draft.epub ./harbor-shadows --derive-bible

# 3. Inspect chapters, scenes, and word counts
novel overview -p ./harbor-shadows

# 4. Add a Story Bible character with non-canonical aliases
novel note upsert -p ./harbor-shadows \
  --id brandon-lee --type character --title "Brandon Lee" \
  --alias "Brandon,The Courier,Mr. Lee" \
  --body "Wiry former dockworker carrying a brass compass."

# 5. Draft or replace Scene 1 from Markdown (supports [[brandon-lee|he]] explicit links too)
cat <<'EOF' > scene1.md
[[brandon-lee|The Courier]] stepped onto North Pier. "Too late," Brandon whispered.
EOF
novel scene write -p ./harbor-shadows 1 --file scene1.md

# 6. Pull a compact drafting context packet before writing Scene 2
novel context -p ./harbor-shadows --scene 1 --tail-words 300 --rag-top-k 5 --json

# 7. Lint prose (native de-AI + embedded Vale rules, plus offline forensic audit gate)
novel lint -p ./harbor-shadows --scene 1
novel lint forensic -p ./harbor-shadows --fail-on fail

# 8. Export scene-by-scene telemetry to CSV for external charting, then snapshot
novel stats -p ./harbor-shadows --granularity scene --format csv --out scenes.csv
novel snapshot create -p ./harbor-shadows
```

---

## MCP Integration Across Agent Harnesses

`novel mcp` exposes a standard **stdio MCP server** rooted at `--project` (`-p`).

### Write Policies (`ask` / `comment-only` / `autonomous`)

Every mutating MCP tool enforces a 3-tier Write Policy:

| Policy | Read Tools | `add_comment` / `resolve_comment` | Prose / Bible / Outline / Snapshot Mutations |
| :--- | :---: | :---: | :---: |
| **`ask`** *(default)* | Allowed | Blocked | Blocked (safe read-only exploration mode) |
| **`comment-only`** | Allowed | Allowed | Blocked (ideal for beta-reader & developmental reviews) |
| **`autonomous`** | Allowed | Allowed | Allowed (with locks, pre-edit versions, darlings, and journal log) |

Configure the default policy in `book.json` (`novel.writePolicy`) or override it on launch with `--policy`:

```bash
novel mcp -p /path/to/my-novel --policy comment-only
```

### Exporting Embedded Agent Skills (`SKILL.md`)

`novel` bundles 14 domain-specific agent skills (`novel-writer`, `novel-architect`, `novel-drafter`, `novel-dev-editor`, `novel-line-editor`, `novel-prose-hygiene`, `novel-voice-study`, `novel-atelier`, `novel-critique`, `novel-critique-hooks`, `novel-critique-perspectives`, `novel-qa-continuity`, `novel-qa-experience`, `novel-qa-prose`) — including disclosed sibling `references/` files — so your coding/writing harness follows strict POV, prose hygiene, critique, QA, alias, dialogue-masking, and locking conventions out of the box:

```bash
novel skills list                                                                 # List all bundled skills
novel skills show novel-drafter                                                   # Print a SKILL.md to stdout
novel skills show prose-hygiene --ref references/forensic-audit-gate.md           # Print a disclosed reference file
novel skills export .agents/skills                                                # Export all SKILL.md + references/ folders
```

### Layered Project & User Configuration (`.novel.json`)

Instead of duplicating author identity, AI write policy, and sync flags across every MCP client config, `novel` automatically discovers layered JSON settings in precedence order:

1. **`<project>/.novel.json`** *(and nested parent workspace/series directories)* — working-copy / project-local settings (highest precedence; automatically excluded from Git commits by `novel sync --git`)
2. **Per-user config** — `~/.config/novel/config.json` (Linux / `$XDG_CONFIG_HOME`), `~/Library/Application Support/novel/config.json` or `~/.config/novel/config.json` (macOS), `%AppData%\novel\config.json` (Windows)
3. **System-wide config** — `/etc/novel/config.json` & `$XDG_CONFIG_DIRS` (Linux), `/Library/Application Support/novel/config.json` (macOS), `%ProgramData%\novel\config.json` (Windows; overridable via `NOVEL_SYSTEM_CONFIG`)

```bash
# Persist per-user global author identity once
novel config set --global --author "Alice" --email "alice@example.com" --policy comment-only

# Override settings for a specific working copy (saved to <project>/.novel.json)
novel config set -p /abs/path/to/my-novel --author "Alice" --policy autonomous --sync-transport git

# Inspect effective merged config and active source files
novel config -p /abs/path/to/my-novel
novel config path -p /abs/path/to/my-novel
```

*(Note: `novel sync clone` automatically writes your `--author` and hub settings to `<local-dir>/.novel.json`.)*

### Harness Configurations

**`-p` is optional whenever your harness launches `novel mcp` in your project directory (`pwd`):** `novel` defaults `-p` to `"."` and automatically walks upward to locate the enclosing `book.json` and `.novel.json` (plus your OS global config and optional `NOVEL_PROJECT` fallback).

That means for **`pwd`-aware harnesses** (**Antigravity**, **Claude Code**, **OpenAI Codex CLI**, **Cursor / VS Code / Windsurf**), a single global `["mcp"]` entry works across whichever novel folder you currently have open—no per-project paths, `--author`, or `--policy` flags needed in CLI args:

On startup, `novel mcp` also sends MCP protocol `instructions` (plus sync/conflict/series telemetry in `project_overview`) so compatible agents automatically know when to call `sync_project`, resolve `sync_conflict` comments, check `series_search`, and preserve offline human edits before writing.

#### Antigravity (`agy`)

Antigravity passes your active workspace folder as `pwd`, so add once to `~/.gemini/antigravity/mcp_config.json`:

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

*(Pass `"-p", "/abs/path/to/my-novel"` only if you want a fixed novel outside your active workspace.)* Export skills so Antigravity discovers them automatically:

```bash
novel skills export .agents/skills
```

#### Claude Code (`claude`)

Claude Code launches stdio servers with your workspace `pwd`. Register once globally (`--scope user`) or commit `.mcp.json` at the root of your novel project:

```bash
claude mcp add --scope user --transport stdio novel -- novel mcp
```

Or project-scoped `.mcp.json`:

```json
{
  "mcpServers": {
    "novel": {
      "type": "stdio",
      "command": "novel",
      "args": ["mcp"]
    }
  }
}
```

Optionally export skills for Claude Code:

```bash
novel skills export .claude/skills
```

#### Claude Desktop

Because standalone desktop GUIs typically do not launch from a terminal `pwd`, point `-p` (or `cwd` / `NOVEL_PROJECT`) to your working copy in `claude_desktop_config.json`:
- **macOS:** `~/Library/Application Support/Claude/claude_desktop_config.json`
- **Linux:** `~/.config/Claude/claude_desktop_config.json`
- **Windows:** `%APPDATA%\Claude\claude_desktop_config.json`

```json
{
  "mcpServers": {
    "novel": {
      "command": "/abs/path/to/novel",
      "args": ["mcp", "-p", "/abs/path/to/my-novel"]
    }
  }
}
```

#### OpenAI Codex CLI (`codex`)

Codex CLI passes your current working directory as `pwd`. Add once to `~/.codex/config.toml` (or per-project `.codex/config.toml`):

```toml
[mcp_servers.novel]
command = "novel"
args = ["mcp"]
```

Codex also picks up exported skills from `.agents/skills` (`novel skills export .agents/skills`).

#### Cursor / VS Code / Windsurf

Workspace editors pass your opened folder as `pwd`. Add to `.cursor/mcp.json` or `.vscode/mcp.json`:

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

---

## Feature Guide

### 1. Story Bible Graph & Archetypes

Every entity lives in its own YAML-frontmatter Markdown file (`notes/<type>/<id>.md`) and relationships live in `links/edges.jsonl`—preventing merge conflicts across concurrent edits.

Supported **note archetypes**: `character`, `location`, `faction`, `object`, `event`, `rule`, `secret`, `plot`, `theme`, `idea`, `question`.  
Supported **edge categories**: `relationship`, `membership`, `ownership`, `location`, `causal`, `setup_payoff`, `conflict`, `reference`.

```bash
novel note list --type character
novel note upsert --type location --title "North Pier" --alias "the pier,Dock 9" --body "Oil-slicked wooden pilings."
novel link brandon-lee north-pier --category location --label "often patrols"
```

### 2. Non-Canonical Alias Linking & Hygiene Audits

Characters don't need to be called by their canonical full name in every paragraph:
- **Zero-markup alias matching:** Declare `aliases` (e.g., `"Brandon"`, `"Courier"`) and `contextualAliases` (matched only when the character is active in the scene's cast/POV or explicitly mentioned nearby). An Aho-Corasick trie scans prose linearly.
- **Explicit links in Markdown:** Write `[[brandon-lee|the courier]]` or `[[brandon-lee]]`; on save into NEO HTML it becomes `<span data-entity="character:brandon-lee">the courier</span>`.
- **Hygiene audit:** `novel audit` detects unresolved `[[links]]`, leaked `secret` meta-cards, unlinked raw pipes, orphan cards with no edges, and recurring proper nouns that aren't in your Story Bible yet. Pass `novel audit --pos` to also catch sentence-initial uncarded proper nouns while suppressing shouted ALL-CAPS words.

### 3. Multi-Book Series & Shared World Bible

Link multiple novels to share one author, one World Bible (`notes/` and `links/edges.jsonl`), shared character/location reference `assets/`, cross-book RAG search, and series-wide statistics:

```bash
# 1. Create a shared-world series root
novel series init ./lantern-cycle --title "The Lantern Cycle" --author "Jane Writer"

# 2. Create new books inside the series (inherits author + shared World Bible)
novel series create-book -p ./lantern-cycle ./lantern-cycle/book-1 --title "Harbor Shadows" --number 1
novel series create-book -p ./lantern-cycle ./lantern-cycle/book-2 --title "Obsidian Tide" --number 2

# OR link an existing standalone novel and migrate its local Bible into the shared World Bible:
novel series add-book -p ./lantern-cycle ./existing-book-3 --number 3 --migrate-bible

# OR attach during init / import:
novel init --series ./lantern-cycle --book-number 4 --title "Ash Horizon" ./lantern-cycle/book-4

# 3. Inspect, search, and analyze across every book in the series
novel series overview -p ./lantern-cycle
novel series search -p ./lantern-cycle "brass compass" --limit 15
novel series stats -p ./lantern-cycle --format csv --out series-books.csv
```

*(Need a secret or plot note to stay private to one novel? Set `fields: { scope: "book" }` on that note.)*

### 4. Multi-Framework Outlining & Scene Sheets

Separate your linear chapters from structural pacing overlays (`outlines/<framework>.json`). Built-in frameworks:

`flat` · `three-act` · `save-the-cat` · `story-circle` · `snowflake` · `seven-point` · `heros-journey` · `five-act` · `six-stages` · `kishotenketsu` · `romance` · `mystery`

```bash
novel outline templates
novel outline init save-the-cat --premise "A disgraced courier recovers a stolen chronometer..."
novel outline audit save-the-cat
```

Agents can assign scenes to beats (`assign_outline_beat`) and track dramaturgy metadata per scene (`set_scene_sheet`: POV, goal, conflict, turn, change, `+`/`-`/`+/-`/`=` polarity, cast).

### 5. Hybrid RAG Search & Drafting Context Packets

- **`novel search "<query>"`**: Combines SQLite FTS5 BM25 lexical search + 384-dim cosine vector similarity + 1-hop Story Bible graph expansion merged with Reciprocal Rank Fusion (RRF). Rebuilds `.novel/index.db` incrementally via `xxhash64` content hashes.
- **`novel context --scene 2.1 --tail-words 300 --rag-top-k 5`**: Assembles a compact, token-budgeted drafting packet (target scene sheet, trailing prose from previous scene, active Bible notes, open editorial comments, and relevant RAG passages) so agents never bloat their context window reading the entire book.
- **`novel scene beats <scene-ref>`** *(MCP: `scene_beats`)*: Powered by `pkg/beats`, extracts offline paragraph beats (`beats`), one-sentence summaries (`--one-liner` / `oneLiner`), and provenance (`source: "heuristic" | "onnx-encoder"`) anchored to Story Bible entities alongside verbatim dialogue (with optional `--para <idx>` single-paragraph targeting and optional `--beats-model <model_int8.onnx>` / `novel config set --beats-model` INT8 encoder plug-in; see [`pkg/beats/README.md`](pkg/beats/README.md) for the ONNX tensor schema and INT8 quantization export steps).

### 6. Multi-Granularity Readability, Stylometrics & Comparisons

Measure readability (**Flesch Reading Ease**, **Flesch-Kincaid Grade**, **Gunning Fog**, **SMOG**, **Coleman-Liau**, **ARI**) and stylometrics (**sentence length distribution**, **burstiness**, **TTR**, **MATTR-100**, **contraction rate**, **em-dashes/semicolons per 1k words**, **dialogue share**, **narrative POV pronoun counts**, **quartile shares**, **polarity streaks**, **character presence**, and **voice-drift z-scores**) at any granularity:

```bash
# Default manuscript overview
novel stats

# Break down by novel, act, chapter, scene, or all
novel stats --pos                                     # Add pure-Go POS texture (ModRatio, Passive/1k, OpenerSyntax)
novel stats --granularity scene --framework three-act
novel stats --granularity act --format json

# Export directly to CSV, TSV, or NDJSON for spreadsheets, pandas, R, or Vega-Lite
novel stats --granularity scene --format csv --out scenes.csv
novel stats --granularity chapter --format tsv --out chapters.tsv

# Scene-to-scene (or chapter-to-chapter) sequential trajectory deltas (add --pos for POS deltas)
novel stats trajectory --granularity scene --format csv --out scene-deltas.csv

# Compare snapshots over time (earliest, latest, snapshot name, or working tree; add --pos for POS deltas)
novel stats compare --from earliest --to working --granularity chapter
```

### 7. Fiction Craft, De-AI Linting & Deterministic Forensic Audit Gate

`novel lint` masks out quoted dialogue by default (unless `--include-dialogue` is passed) so character speech patterns aren't falsely flagged for narrator issues:

- **Native diagnostics:** Filter verbs (`saw`, `felt`, `heard`, `realized`), `-ly` adverbs and dialogue tags, weak modifiers, repeated sentence openers, punctuation anomalies, stylometric fingerprints, and AI-tell clichés/buzzwords.
- **Opt-In Pure-Go POS Craft Checks (`novel lint --pos`):** Uses the shared `pkg/nlp` (`prose/v2`) tagger with dialogue masking to flag accidental **tense drift** (`VBD` vs `VBP`/`VBZ` against `Pitch.Tense` or dominant tense), **passive voice** (`be` + `VBN`), **progressive crutches** (`was`/`were` + `VBG`), **syntactic opener runs** (`>=3` consecutive `VBG` participial, `RB` adverb, or `IN` prepositional openers), true POS adverbs/1k, 3+ adjective stacks, and adverbial dialogue tags.
- **Embedded Vale (`NovelCraft` + `AITells`):** 12 YAML rule suites shipped directly inside the binary and extracted to `.novel/vale/` automatically when `vale` is installed.
- **Deterministic Forensic Audit Gate (`novel lint forensic`):** Runs entirely offline (zero AI, pure-Go Snowball stemming across ~20 languages + declarative YAML rule packs) to audit **17 manuscript-wide quantitative ceilings** (with cut budgets, ranked scene/paragraph hotspots, Story-Bible Gazetteer disambiguation, and `.novel/forensic.yaml` justified scene exemptions) plus **6 qualitative dossiers** (chapter opener/closer line-up, weather monoculture map, top-30 Bible-masked content 2/3-grams, motif recurrence tracker, POV head-hop heuristic, and chronological timeline/age ledger).

```bash
novel lint                          # Full manuscript, narrator prose only
novel lint --pos                    # Include pure-Go POS craft checks (tense drift, passive, VBG openers)
novel edit-tools scan --pos-preset passive   # Scan by POS preset (passive|progressive|vbg-opener|adverb-tag) or --pos <tag>
novel lint --scene 1 --json         # Single scene, structured JSON output
novel lint --include-dialogue       # Check inside dialogue too
novel lint forensic                 # Full deterministic forensic audit gate + 6 dossiers
novel lint forensic --fail-on fail  # CI / pre-publish gate (exits non-zero on fail)
novel lint forensic --dump-rules    # Export active YAML rule pack (to customize or translate)
novel lint forensic --rules fr.yaml # Run a custom or non-English YAML rule pack
```

### 8. Hierarchical Comments & Todos

Track beta-reader feedback, developmental issues, and line-edit suggestions at any scope (`book`, `act`, `chapter`, `scene`, `paragraph`, `sentence`, `span`, `note`) in `comments/comments.jsonl`:

```bash
novel comment add --scope paragraph --target ch-01#s1 --quote "walked slowly" \
  --kind line_edit --body "Use stronger verb" --replace "limped"
novel comment list --status open
novel comment apply <comment-id>    # Snapshots chapter, replaces quote, resolves comment
novel comment resolve <comment-id>
```

Edited chapters automatically re-anchor existing comments using prefix/quote/suffix matching and SimHash similarity.

### 9. Visual Assets & Reference-Aware Prompt Assembly

Keep character portraits, location plates, and scene illustrations visually consistent across generations without tying `novel` to any single image vendor:

```bash
# Link an existing portrait/concept image to a Story Bible character or location
novel asset link ./brandon-portrait.png --target brandon-lee --slot portrait --prompt "charcoal ink portrait"

# Assemble a complete prompt bundle (physical anchors, book tone/genre, and reference image paths)
novel asset prompt brandon-lee --slot scene_illustration --extra "standing under rain-slicked sodium lamps" --json
```

### 10. Graph Visualizations

Filterable graph visualizations exported to Graphviz DOT or Mermaid:

```bash
novel viz graph --format dot --types character,location --edges relationship,location > world.dot
novel viz graph --format mermaid --center brandon-lee --depth 2 --cluster-by type
novel viz setups     # Setup -> payoff arcs across scenes
novel viz matrix     # Markdown table of character presence across chapters
```

### 11. Importing & Exporting

Derive structured novels from unstructured prose—or export clean manuscripts cleanly:

```bash
# Import EPUB or giant Markdown (auto-splits chapters/scenes + derives Bible notes; add --ner for NER type classification)
novel import epub book.epub ./my-novel --derive-bible --ner --min-mentions 2 --link-prose
novel import markdown manuscript.md ./my-novel --derive-bible --ner

# Run Story Bible & link derivation anytime on an existing project (--ner maps PERSON/GPE/LOC/FAC/ORG)
novel note derive --ner --min-mentions 2 --link-prose

# Export manuscript, EPUB 3 (with paratext/epigraphs; --no-matter to omit), or Story Bible compendium
novel export epub ./book.epub --font garamond --drop-caps
novel export epub ./body-only.epub --no-matter
novel export markdown ./manuscript-export.md --no-matter
novel export bible ./bible-compendium.md
```

### 12. Multi-Agent Concurrency, Locks, Snapshots & Darlings

- **Atomic sharded writes:** Write-temp + `fsync` + rename across individual chapter/note files.
- **Advisory locks & leases:** OS `flock` + time-bounded cooperative resource leases (`novel lock acquire chapter:<id> --owner agent-1`) plus external `verrous/` detection.
- **3-way paragraph merge:** Concurrent writes passing `expectedHash` auto-merge disjoint paragraph edits instead of clobbering work, rejecting only true overlapping conflicts.
- **Snapshots & automatic darlings:** Every scene rewrite saves a pre-edit chapter snapshot in `.novel/versions/` and archives replaced prose into `darlings.json`; full project milestones are created with `novel snapshot create` and restored with `novel snapshot restore <name>`.

### 13. 2D Attribution (`Author × Human/AI`) & Multi-Author Sync

Track contributions across **Author Identity $\times$ Mode (`human`, `ai`, `human_edited_ai`)** without putting fragile tags inside your manuscript or Story Bible files:

- **Sharded Ledger (`attribution/<author>.<device-id>.jsonl`):** Agent writes via `novel mcp` (and `novel scene write --ai`) automatically stamp new/changed sentence & 4-word shingle fingerprints; partial human rewrites in external editors are detected as `human_edited_ai`.
- **Safe Multi-Author Sync (`novel sync`):** Co-authors work in separate local copies (`novel sync clone <hub-dir> <local-dir>`) and sync cleanly over either a **Shared Folder Hub** (Dropbox/iCloud/NAS) or a **Git Remote** (`--git`), with a **mandatory `pre-sync` snapshot** before every merge.

```bash
novel attribution                              # Author × human/ai word summary
novel attribution inspect 1                    # Sentence-by-sentence labels
novel attribution accept all --author Alice    # Mark reviewed AI prose as human-accepted
novel sync --hub ~/Dropbox/SharedHub --author Alice
novel sync --git --author Bob
```

See **[docs/MULTI_AUTHOR.md](docs/MULTI_AUTHOR.md)** for risks, folder layout, Folder-Hub vs. Git sync workflows, and the recorded split-pane multi-author demo video (`mise run demo`).

### 14. Shared Settings, Name Registry, Denylists & Compatibility Checking

Share one or more living worlds across unrelated standalones, spin-offs, and multi-book series—and catch naming collisions, denylisted names, canon drift, and geographical contradictions before they harden into continuity bugs:

- **Portable `setting.json` directories:** A setting is a self-contained folder containing `setting.json`, `notes/`, `links/edges.jsonl`, `names/denylist.yaml`, `names/exceptions.yaml`, and `assets/`. Books reference settings by relative/absolute path or optional global `@alias` shortcuts (`novel setting register`) stored in user config.
- **Overlapping settings & generalized `BibleRoots()`:** Any book can link multiple overlapping settings via `novel.settings` in `book.json` (for example, a shared city setting plus a broader historical/sci-fi universe). Story Bible resolution walks `BibleRoots()` in deterministic precedence order (`[Setting_1..N, SeriesRoot, BookRoot]`), and multi-book series automatically expose the deduplicated union of their books' settings via `Series.EffectiveSettings()`.
- **Deterministic compatibility checks:** `novel setting check` runs offline checks across a book or an entire setting:
  - **Geography & spatial integrity:** missing parent locations, containment cycles, contradictory compass/direction edges, spatial drift between book overlays and setting canon, and unattached orphan locations (with `settingScope: external` exempting off-setting places).
  - **Canon & cross-setting integrity:** `canonLock` overrides on protected setting fields, `entity_type_mismatch` across layers, and `cross_setting_conflict` when two linked settings define conflicting canon for the same entity.
  - **Name Registry & collisions:** indexes Bible titles, aliases, and optional prose proper nouns (`--scan-prose`) to flag exact normalized collisions and shared distinctive-token collisions (respecting intentional reuse rules in `names/exceptions.yaml`).
  - **Composable multi-scope denylists:** evaluates `global ∪ setting ∪ series ∪ book` YAML rules (`token`, `exact`, or `regex`, filterable by note type, book, series, or setting) with per-entity `allow` exemptions and optional replacement suggestions.
- **Hybrid Setting Audit Dossiers & snapshot-backed remediation:** `novel setting audit-dossier` builds a token-budgeted Markdown/JSON packet pairing canonical setting facts and spatial edges with ranked manuscript excerpts for deeper semantic review by an editor or AI agent. `novel setting fix` turns findings into reviewable YAML plans (`--out-plan`), files non-destructive `setting_drift` margin comments (`--suggest-comments`), or applies explicit renames and canon syncs (`--apply`) backed by automatic pre-edit snapshots and attribution tracking.

```bash
# 1. Initialize a portable shared setting (and register an optional global @alias)
novel setting init ./worlds/aethelgard --title "Aethelgard" --tag fantasy --alias aethelgard
novel setting register aethelgard ./worlds/aethelgard

# 2. Build a setting from existing books/series and export a YAML promotion plan
novel setting build ./worlds/aethelgard \
  --from ./lantern-cycle --from ./standalone-spinoff \
  --out-plan ./promote-plan.yaml

# 3. Link another book or series (runs preflight compatibility check) & promote shared notes
novel setting add @aethelgard ./book-3
novel setting promote @aethelgard --plan ./promote-plan.yaml --shared-only --dry-run
novel setting promote @aethelgard --plan ./promote-plan.yaml --keep-overlays

# 4. Run deterministic checks, generate a hybrid audit dossier, and remediate findings
novel setting check @aethelgard --scan-prose
novel setting audit-dossier -p ./book-3 --setting aethelgard --max-excerpts 25 --format md
novel setting fix -p ./book-3 --use-suggestions --out-plan ./fix-plan.yaml --dry-run
novel setting fix -p ./book-3 --suggest-comments
novel setting fix -p ./book-3 --plan ./fix-plan.yaml --apply --author "Jane Writer"

# 5. Inspect the Name Registry, collisions, layered denylists, and reuse exceptions
novel names list @aethelgard --type character --scan-prose
novel names lookup "Vance" @aethelgard
novel names collisions @aethelgard --scan-prose
novel names denylist add --scope setting --target @aethelgard \
  --pattern "Vance" --match token --type character \
  --reason "Overused surname in this world" --suggest "Alder" --suggest "Bram"
novel names denylist list -p ./book-3
novel names denylist check @aethelgard --scan-prose
novel names exceptions add --scope setting --target @aethelgard \
  --token "Blackwood" --entity blackwood-manor --entity lady-blackwood \
  --reason "Intentional family estate surname"
novel names exceptions list @aethelgard
```

### 15. Front & Back Matter, Paratext & Chapter Epigraphs

Keep front matter, back matter, and chapter-opening epigraphs cleanly separated from narrative prose so they never skew manuscript word counts, pacing stats, forensic lint ceilings, RAG search, or Story Bible audits—while rendering automatically in EPUB 3, omnibus, and Markdown exports:

- **15 built-in paratext kinds:** `copyright`, `dedication`, `epigraph`, `foreword`, `preface`, `introduction`, `authors_note`, `dramatis_personae`, `afterword`, `acknowledgments`, `appendix`, `glossary`, `about_author`, `also_by`, and `custom` (stored as `matter/<id>.html` or `.md` and indexed under `novel.frontMatter` / `novel.backMatter` in `book.json`).
- **EPUB 3 spine & landmarks:** Pre-TOC prelims (`copyright`, `dedication`, `epigraph`) appear before the table of contents, post-TOC front matter follows it, the first narrative chapter carries the `bodymatter` landmark, and back matter closes the book. Pass `--no-matter` to `novel export epub`, `novel export markdown`, or `novel series export epub` for body-only output.
- **Chapter epigraphs & Studio integration:** Attach opening quotes to individual chapters via `novel chapter epigraph`, `chapter_epigraph` (MCP), or **`Space n e`** / **`:epigraph`** in `novel studio`. Epigraphs render directly above Scene `X.1` in Manuscript view and EPUB chapter openers, while **`7:Matter`** (`Space v m` / `Space m`) provides dedicated browsing, editing, reordering, and deletion for all front/back matter sections.

```bash
# Manage front & back matter sections
novel matter list
novel matter add --kind dedication --body "For everyone who reads past midnight."
novel matter add --kind foreword --title "Foreword" --file ./foreword.md
novel matter move <id> --up
novel matter export --format md

# Set or clear a chapter-opening epigraph
novel chapter epigraph 1 --text "Time is a debt we pay in ash." --attribution "Old Guild proverb"
novel chapter epigraph 1 --clear
```

### 16. Blank-Slate Drafting, Inline Breaks & Studio Editing

Start a brand-new novel directly from an empty folder without juggling external tools:

- **In-place chapter & scene creation:** Create scenes and chapters from CLI (`novel chapter create --after|--before <ref>`, `novel scene create <ch>`), Studio (`Space n s`, `Space n c`, `Space n r` / `:rename`), or continuous single-pane drafting (**`A`**, **`Space b e`**, or **`:draft`**).
- **NEO & Markdown inline breaks:** Typing triple newlines (`\n\n\n`) or `***` splits scenes inline, and quadruple+ newlines (`\n\n\n\n+`) or `# Chapter Title` splits into new chapters on save (`Ctrl+S`), previewed live with ghost break dividers.
- **Selection, Clipboard & Disk-Backed Undo/Redo:** Use **`VISUAL`** mode (`V`) for paragraph-range selection (`y`/`Y` yank, `d`/`x` cut, `p`/`P` paste-replace), mouse drag-to-copy inside reading columns (excluding gutters and margins) with OS clipboard + OSC 52 support, and disk-backed **`u`** / **`Ctrl+R`** undo/redo across edits and inline saves. *(Note: **`Space b d`** cuts the active paragraph, while **`Space b e`** opens the continuous scene drafter.)*

---

## MCP Tool Reference (59 Tools)

| Tier | Tool Name | Description |
| :--- | :--- | :--- |
| **Read** | `project_overview` | Project metadata, active write policy, series link info, chapters/scenes, and counts |
| **Read** | `read_chapter` | Read full chapter HTML/Markdown, `contentHash` (ETag), and parsed scenes |
| **Read** | `read_scene` | Read one or more scenes (`"1"`, `"1-3, 5"`, `"2.1"`, ID, or title) |
| **Read** | `scene_beats` | Extract deterministic SVO + dialogue + Story Bible beats for a scene (zero-LLM summary) |
| **Read** | `list_notes` | List Story Bible notes (optional archetype filter) |
| **Read** | `read_note` | Read a note (by ID, title, or alias) and its connected edges |
| **Read** | `search_hybrid` | Hybrid FTS5 BM25 + vector similarity + 1-hop graph search |
| **Read** | `get_drafting_context` | Token-budgeted drafting packet (sheet, previous tail, active cards, comments, RAG hits) |
| **Read** | `get_stats` | Full-manuscript readability, stylometrics, quartiles, polarity streaks, character presence |
| **Read** | `get_granular_stats` | Readability & stylometrics at `novel`/`act`/`chapter`/`scene`/`all` (`json`/`csv`/`tsv`/`ndjson`) |
| **Read** | `compare_stats` | Sequential trajectory (`scene`/`chapter`/`act`) or snapshot-to-snapshot version diffs |
| **Read** | `lint_prose` | Native craft/AI-tell checks + embedded Vale (`NovelCraft` + `AITells`) with dialogue masking |
| **Read** | `forensic_lint` | Offline deterministic forensic audit gate (17 ceilings, cut budgets, hotspots, 6 dossiers, YAML rule packs) |
| **Read** | `audit_project` | Link hygiene, secret meta-card leaks, orphan cards, and uncarded recurring proper nouns |
| **Read** | `list_comments` | List editorial todos/comments filtered by scope, target, status, or kind |
| **Read** | `get_review_tags` | List quick-review paragraph tags (`SLOW`, `CONFUSING`, `CLUNKY`) across scenes or chapters |
| **Read** | `visualize_graph` | Generate filterable Graphviz DOT or Mermaid diagrams |
| **Read** | `assemble_asset_prompt` | Assemble physical anchors, tone constraints, and reference asset paths |
| **Read** | `list_snapshots` | List NEO-compatible project snapshots |
| **Read** | `series_overview` | Overview of all books, shared author, and shared World Bible counts in a series |
| **Read** | `series_search` | Cross-book + shared World Bible hybrid RAG search |
| **Read** | `series_stats` | Cross-book stats breakdown, book-to-book deltas, and multi-book character presence |
| **Read** | `get_attribution` | Inspect 2D (`Author × human/ai`) attribution overall or per scene/note |
| **Read** | `studio_status` | Inspect what scene, paragraph, Story Bible note, and display layers the user is viewing in `novel studio` |
| **Read** | `matter_list` | List front- and back-matter paratext sections (`foreword`, `dedication`, `copyright`, `epigraph`, `afterword`, etc.) |
| **Read** | `matter_read` | Read a front- or back-matter section by ID, 1-based index, kind, or title with metadata, plain text, and Markdown |
| **Read** | `setting_info` | Inspect linked shared settings or a specific setting path/`@alias` (members, tags, unresolved warnings) |
| **Read** | `setting_check` | Run deterministic compatibility, geography, name-collision, and denylist checks on a book or setting |
| **Read** | `setting_audit_dossier` | Build a token-budgeted prose-vs-setting dossier with canonical facts, spatial edges, and ranked excerpts |
| **Read** | `names_list` | List Name Registry entries (Bible titles, aliases, and optional prose proper nouns) for a book or setting |
| **Read** | `names_lookup` | Look up a name or distinctive token across the active book or a shared setting |
| **Read** | `names_collisions` | Detect exact normalized name collisions and shared distinctive-token collisions |
| **Read** | `denylist_check` | Evaluate layered name denylists (`global ∪ setting ∪ series ∪ book`) against a book or setting |
| **Studio** | `studio_focus` | Direct an open `novel studio` TUI pane to a scene, paragraph, Bible note, view mode, or display layer |
| **Annotate** | `add_comment` | Add non-destructive todo, question, continuity note, or suggested replacement |
| **Annotate** | `resolve_comment` | Update editorial comment status (`resolved`, `open`, `wontfix`, `in_progress`) |
| **Annotate** | `set_review_tag` | Assign or clear a quick-review paragraph tag (`SLOW`, `CONFUSING`, `CLUNKY`) on a manuscript paragraph |
| **Read / Mutate** | `chapter_epigraph` | Read, set, update, or clear a chapter's opening epigraph (read-only when no mutation arguments are supplied) |
| **Read / Mutate** | `setting_promote` | Promote shared Story Bible candidates or explicit note IDs into a setting (`dry_run: true` is read-only) |
| **Read / Annotate / Mutate** | `setting_fix` | Plan fixes (`mode=plan`), file `setting_drift` comments (`mode=comments`), or apply renames/canon syncs (`mode=apply`) |
| **Read / Mutate** | `denylist_manage` | List (`action=list`), add, or remove rules and allow exemptions in global, setting, series, or book denylists |
| **Mutate** | `setting_build` | Initialize or update a shared setting from one or more books/series and analyze promotion candidates |
| **Mutate** | `setting_add` | Link a book or series into a shared setting and run preflight compatibility checks |
| **Mutate** | `apply_comment_suggestion` | Version-snapshot chapter, apply `suggestedReplacement`, and resolve comment |
| **Mutate** | `write_scene` | Write or append scene prose (with pre-edit version, 3-way merge, darling archive) |
| **Mutate** | `replace_passage` | Replace an exact single- or multi-paragraph quote cleanly |
| **Mutate** | `set_scene_sheet` | Update scene dramaturgy metadata (POV, goal, conflict, turn, change, polarity, cast) |
| **Mutate** | `create_chapter` | Create a new chapter in `book.json` and initialize its prose file |
| **Mutate** | `matter_upsert` | Create or update a front- or back-matter section (metadata and/or Markdown prose) with AI attribution tracking |
| **Mutate** | `matter_delete` | Delete a front- or back-matter section from `book.json` and remove its prose file on disk |
| **Mutate** | `upsert_note` | Create or update a Story Bible card (writes to shared series World Bible when linked) |
| **Mutate** | `derive_bible` | Scan manuscript prose to derive Bible notes, aliases, co-occurrence edges, and links |
| **Mutate** | `link_entities` | Create or update a typed edge between Bible cards or scenes |
| **Mutate** | `assign_outline_beat` | Place a scene into a beat of any narrative outline framework |
| **Mutate** | `create_snapshot` | Create a NEO-compatible project snapshot |
| **Mutate** | `stamp_attribution` | Record all existing sentences across manuscript scenes and Story Bible notes as `ai` or `human` |
| **Mutate** | `sync_project` | Snapshot, stamp external human edits, and 3-way merge with hub or Git remote |
| **Lease** | `acquire_lock` | Acquire a cooperative time-bounded resource lease |
| **Lease** | `release_lock` | Release a cooperative resource lease |

---

## Development

```bash
mise install      # Install pinned go (1.27.5), golangci-lint (2.15.0), vale (3.24.0)
mise run fmt      # Format all Go sources
mise run lint     # Strict golangci-lint v2 check
mise run vuln     # Run govulncheck vulnerability scan
mise run test     # Run all unit and integration tests
mise run e2e         # Run the 7-act multi-author end-to-end suite
mise run fuzz        # Run fuzz smoke tests on parsers, linker, and comment re-anchoring
mise run studio-demo # Record the interactive studio TUI demo (.cast, .gif, .mp4, .tape) into docs/demo/
mise run demo        # Record the 2-pane multi-author tmux demo into docs/demo/
mise run build       # Build static pure-Go binary (./novel)
mise run ci       # Full local CI pipeline
```

See [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md) for the internal architecture and on-disk storage specification, and [docs/MULTI_AUTHOR.md](docs/MULTI_AUTHOR.md) for multi-author attribution and sync workflows.
