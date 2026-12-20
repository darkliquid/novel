# `novel` Architecture (CLI & MCP Server)

`novel` is a fast, library-first, pure-Go (`CGO_ENABLED=0`) CLI toolkit and Model Context Protocol (MCP) server for planning, outlining, drafting, analysing, linting, visualizing, and editing novels and multi-book series.

## Relationship to NEO Editor & MondoWrite

`novel` directly bridges two local-first novel authoring tools:

- **[NEO Editor](https://github.com/hughhowey/neo)** (by Hugh Howey) — `novel` uses NEO's local directory format (`book.json`, `chapters/ch-*.html` split on `<p class="scene-break">***</p>`, `darlings.json`, `stickies.json`, and `snapshots/`) as the default manuscript format so humans can write in NEO while CLI tools and MCP agents operate safely on the same folder.
- **[MondoWrite](https://mondowrite.app)** (by Sébastien Piconnier) — `novel` draws its relational Story Bible note archetypes, dramaturgy scene sheets, multi-framework outlines, setup/payoff wires, dialogue-masked Vale prose styles, and `verrous/` lock awareness from MondoWrite workflows, and includes a lossless `novel import mondowrite` converter.

## Design Goals

1. **Zero-CGO Cross-Platform Binary:** Single static Go binary (`CGO_ENABLED=0`) using `ncruces/go-sqlite3` (WASM via `wazero`) for embedded SQLite + FTS5 without native C toolchains.
2. **NEO-Compatible Filesystem Source of Truth:** Projects default to NEO Editor's `book.json` + `chapters/ch-*.html` + `snapshots/` + `darlings.json` + `stickies.json`, while adding sharded, cloud-sync-friendly directories (`matter/`, `notes/`, `links/`, `scenes/`, `outlines/`, `comments/`, `assets/`) so concurrent agents never race on a monolithic manifest.
3. **Multi-Agent + Human Concurrency Safety:**
   - Sharded files per entity/chapter with atomic write-temp-fsync-rename.
   - Cross-process `flock` locks + resource lease tokens in `.novel/locks/` (locking against `seriesRoot/.novel/locks/` for shared Bible/edge mutations in a series).
   - External lock detection (`verrous/` for MondoWrite).
   - Optimistic `expected_hash` (`xxhash64`) checks with automatic **paragraph-level 3-way merge** on disjoint concurrent edits and structured conflict rejection on overlapping edits.
   - Automatic pre-edit scene snapshots (`.novel/versions/`) and NEO-compatible `darlings.json` capture.
   - 3-mode Write Policy gate (`ask`, `comment-only`, `autonomous`) enforced inside the MCP server and logged to `.novel/journal.jsonl`.
4. **Non-Canonical Entity Linking:**
   - Supports explicit links (`[[id|alias]]`, `[alias](@type:id)`, `<span data-entity="type:id">alias</span>`) **and** zero-markup prose matching via an Aho-Corasick alias gazetteer + POV/scene-cast disambiguator.
5. **Fast Hybrid Search & RAG:**
   - Incremental content-hashed indexing into `.novel/index.db` (SQLite FTS5 BM25 + 384-dim L2-normalized vector embeddings + 1-hop Story Bible graph expansion merged via Reciprocal Rank Fusion).
   - Out-of-the-box pure-Go `BuiltinEmbedder` (384-dim subword + stemmed n-gram random projection) plus first-class `HTTPEmbedder` (Ollama `/api/embed` and OpenAI-compatible `/v1/embeddings`).
6. **Multi-Framework Outlines:**
   - Separates physical manuscript spine (`book.json`) from structural outline projections (`outlines/*.json`): `flat`, `three-act`, `save-the-cat`, `story-circle`, `snowflake`, `seven-point`, `heros-journey`, `five-act`, `six-stages`, `kishotenketsu`, `romance`, `mystery`.
7. **Deterministic Prose Telemetry, Shared Pure-Go NLP, Lo-Fi Rewrite Filters, Forensic Audit Gate & Vale Linting:**
   - Native Go readability (Flesch, FK Grade, Gunning Fog, SMOG, Coleman-Liau, ARI), stylometrics (burstiness, MATTR-100, dialogue ratio, POV pronouns, pacing quartiles, polarity streaks), multi-granularity breakdowns (`novel`, `act`, `chapter`, `scene` with voice-drift z-scores), scene-to-scene trajectory and snapshot-to-snapshot diffs, exportable `CSV`/`TSV`/`NDJSON`/`JSON` tables, AI-tell rules, embedded `NovelCraft` & `AITells` Vale styles with dialogue masking, plus `pkg/lint/forensic` — a declarative multi-language YAML rule-pack engine (`blevesearch/snowballstem`) auditing 17 manuscript-wide quantitative ceilings and 6 Story-Bible-aware qualitative dossiers offline (`novel lint forensic` / MCP `forensic_lint`).
   - Shared pure-Go `pkg/nlp` (`github.com/jdkato/prose/v2` lazy-loaded, thread-safe POS tagger + optional NER `ExtractEntities` / `ExtractProperNounPhrases` with dialogue-masked UTF-8 byte-offset alignment) powering `novel lint --pos` craft/AI-tell checks (tense drift, passive voice, progressive crutches, `VBG`/`RB`/`IN` syntactic opener runs, true adverbs/1k, 3+ adjective stacks, adverbial dialogue tags), `novel stats --pos` / `stats trajectory --pos` / `stats compare --pos` (`POSProfile` texture metrics + `ModifierRatioDelta` / `PassivePer1KDelta`), `novel audit --pos` (sentence-initial uncarded proper nouns, suppressing shouted ALL-CAPS), NER Story Bible pre-classification (`novel note derive --ner`, `novel import md|epub --ner`), `novel edit-tools scan --pos` / `--pos-preset` (`passive`, `progressive`, `vbg-opener`, `adverb-tag`), `pkg/beats` (offline paragraph beat & one-liner summarizer reusing `pkg/nlp` POS tags and `pkg/linker` Bible mentions with shallow dependency scoring plus an optional zero-CGO `purego`-loaded INT8 ONNX encoder backend; see [`pkg/beats/README.md`](../pkg/beats/README.md)), and `pkg/lofi` reference-pane rewrite filters (`Full` → `Blur` → `Masked` → `Beats`) plus zero-LLM scene beats (`novel scene beats` / MCP `scene_beats`).
8. **Hierarchical Editorial Comments, Importers & Agent Skills:**
   - Comments/todos anchored at `book`, `act`, `chapter`, `scene`, `paragraph`, `sentence`, `span`, or `note` granularity with fuzzy prefix/quote/suffix + SimHash re-anchoring across edits.
   - Pure-Go importers for EPUB (`META-INF/container.xml` + OPF spine XHTML), giant Markdown manuscripts, and MondoWrite projects with automatic Story Bible entity, alias, co-occurrence edge, and prose-link derivation (`novel import`, `novel note derive`, MCP `derive_bible`).
   - Embedded agent skill workflows (`novel-writer`, `novel-architect`, `novel-drafter`, `novel-dev-editor`, `novel-line-editor`, `novel-prose-hygiene` with disclosed `references/forensic-audit-gate.md`, `novel-voice-study`, `novel-atelier`, `novel-critique` with `references/critique-modes.md`, `novel-critique-hooks`, `novel-critique-perspectives`, `novel-qa-continuity` with `references/structural-audits.md`, `novel-qa-experience`, and `novel-qa-prose` with `references/ai-writing-patterns.md` & `references/good-prose.md`) exported cleanly via `novel skills list|show|export`.
9. **Multi-Book Series & Shared World Bible:**
   - A series root (`series.json`) can hold shared `notes/`, `links/edges.jsonl`, and entity `assets/` alongside a shared author and series metadata. Individual books point to `novel.seriesRoot` in `book.json`, automatically resolving World Bible queries, Gazetteer linking, prompt assets, and Bible mutation locks across the series while supporting cross-book search (`series_search`) and per-book trajectory analytics (`series_stats`).
10. **Sharded 2D Attribution (`Author × Mode`) & Multi-Author Sync:**
   - Normalized sentence & 4-word shingle hashes recorded out-of-band in per-`(author, device)` shards (`attribution/<author>.<device>.jsonl`), keeping chapters free of inline tags while tracking `human`, `ai`, and `human_edited_ai` prose across MCP, CLI, and external editors.
   - Multi-author collaboration workflows (`novel sync` via Folder-Hub or Git remote) always create a `pre-sync` snapshot first, stamp untracked human edits, and perform domain-aware 3-way merges. See [MULTI_AUTHOR.md](MULTI_AUTHOR.md).
11. **Shared Settings, Name Registry & Multi-Scope Denylists (`pkg/setting`, `pkg/names`):**
   - An unordered **Setting** directory (`setting.json`, `notes/`, `links/edges.jsonl`, `names/denylist.yaml`, `names/exceptions.yaml`, `assets/`, `.novel/locks/`) groups arbitrary standalone books and series into one or more shared fictional universes without imposing reading order.
   - Books link settings via `novel.settings` (relative/absolute paths or `@alias` shortcuts from global config), resolving `Project.BibleRoots()` in precedence order `[Setting_1..N, SeriesRoot, BookRoot]`. Series derive their settings automatically via `Series.EffectiveSettings()` as the deduplicated union of member books' settings.
   - `pkg/names` builds cross-book Name Registries (Bible titles/aliases + optional `--scan-prose` proper-noun extraction), detects exact and distinctive-token/surname collisions (respecting family edges and `names/exceptions.yaml`), and evaluates composable `global ∪ setting_1..N ∪ series ∪ book` denylists (`names/denylist.yaml`).
   - `pkg/setting` provides non-destructive candidate analysis (`setting build`), snapshot-backed promotion/merging (`setting promote`), deterministic compatibility checking (`setting check` for geography, `canonLock`, `settingScope: external`, cross-setting conflicts, collisions, and denylists), token-budgeted prose-vs-setting **Audit Dossiers** (`setting audit-dossier`), and write-policy-gated remediation (`setting fix`).
12. **Front & Back Matter (Paratext) & Per-Chapter Epigraphs:**
   - Paratext sections live in `matter/<id>.(html|md)` (matching the project's `proseFormat`) and are indexed in `book.json` under `novel.frontMatter`, `novel.backMatter`, and `novel.chapterEpigraphs` (supporting standard publishing kinds: `copyright`, `dedication`, `epigraph`, `foreword`, `preface`, `introduction`, `authors_note`, `dramatis_personae`, `afterword`, `acknowledgments`, `appendix`, `glossary`, `about_author`, `also_by`, and `custom`).
   - **Strict Narrative Exclusion:** Paratext never enters `ChapterOrder` or `LoadAllChapters()`, keeping narrative `WordCount`, `stats`, `lint`, `forensic`, `outline`, and `rag` strictly pure fiction.
   - **Snapshots (`pkg/snapshot`):** Snapshots archive `matter/` files alongside `frontMatter`, `backMatter`, `chapterEpigraphs`, `matterHashes`, and `hasParatext` in `snapshot.json` (restoring or clearing paratext cleanly while preserving backwards compatibility with legacy snapshots and keeping snapshot `TotalWords` strictly narrative).
   - **Publishing-Grade Exports (`pkg/interop`):** EPUB 3 export orders the spine `cover → title → pre-TOC prelims (copyright, dedication, epigraph) → nav TOC → post-TOC front matter → chapters (with .chapter-epigraph) → back matter`, emits semantic `epub:type` attributes and `<nav epub:type="landmarks">` (pointing `bodymatter` to Chapter 1), and carries paratext through Omnibus EPUB and Markdown exports; `--no-matter` omits front/back matter and chapter epigraphs across all export paths.
   - **CLI & MCP Surfaces:** Managed via CLI (`novel matter list|create|read|write|reorder|delete`, `novel chapter epigraph <chapter>`) and MCP tools (`matter_list`, `matter_read`, `matter_upsert`, `matter_delete`, `chapter_epigraph`) with manifest locking, cooperative lease checks, journal entries, and 2D attribution on `matter:<id>`.

## On-Disk Layout

### Single-Book Project

```text
my-novel/
├── book.json                  # NEO-compatible manifest + novel metadata/policy/embed/paratext (frontMatter, backMatter, chapterEpigraphs)
├── chapters/
│   └── ch-<id>.html           # NEO HTML (<p>, <p class="scene-break">***</p>, <span data-entity="...">)
├── matter/
│   └── <id>.(html|md)         # Front/back paratext prose (excluded from ChapterOrder, WordCount, stats, lint, outline, rag)
├── scenes/
│   └── <chapter-id>.json      # Per-scene dramaturgy sheets (POV, goal, conflict, turn, change, polarity)
├── notes/
│   ├── character/<id>.md      # YAML frontmatter (id, aliases, archetype fields, assets) + Markdown
│   ├── location/<id>.md
│   ├── faction/<id>.md
│   ├── object/<id>.md
│   ├── event/<id>.md
│   ├── rule/<id>.md
│   ├── secret/<id>.md
│   ├── plot/<id>.md
│   ├── theme/<id>.md
│   ├── idea/<id>.md
│   └── question/<id>.md
├── links/
│   └── edges.jsonl            # Typed graph edges (relationship, setup_payoff, causal, etc.)
├── outlines/
│   └── <framework>.json       # Switchable outline projections & causal connectors
├── comments/
│   └── comments.jsonl         # Multi-scope todos, margin comments, beta-reader feedback
├── assets/
│   └── <id>.<ext> + <id>.json # Linked media & prompt/reference metadata
├── snapshots/                 # NEO-compatible snapshots (<ts>-<kind>-<ch>-<words>-<id>/)
├── attribution/               # Per-(author, device) JSONL sentence/shingle ledgers
├── darlings.json              # NEO-compatible cut passages
├── stickies.json              # NEO-compatible chapter sticky notes
└── .novel/                    # Local rebuildable state (index.db, locks/, versions/, journal.jsonl, vale/)
```

### Multi-Book Series with Shared World Bible

```text
my-series/
├── series.json                # Series title, shared author, ordered books[], embed & policy defaults
├── notes/                     # Shared World Bible (characters, locations, factions, objects, rules, etc.)
├── links/edges.jsonl          # Cross-series entity relationships & setup/payoff edges
├── assets/                    # Shared character portraits & location plates
├── .novel/locks/              # Shared Bible/edge flock & cooperative leases
├── book-1/                    # Standard novel project (book.json sets novel.seriesRoot: "..")
│   ├── book.json
│   ├── chapters/
│   ├── notes/                 # Optional book-local notes (e.g. scope: "book")
│   └── ...
└── book-2/
    ├── book.json              # Inherits series author, sees all shared notes/assets from book-1
    └── ...
```
