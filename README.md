# novel-mcp

`novel` is a pure-Go (`CGO_ENABLED=0`) CLI toolkit and MCP server for writing, outlining, analysing, linting, visualizing, and managing novels.

## Features

- **NEO-compatible & Markdown storage** (`book.json`, `chapters/ch-*.html`, `darlings.json`, `stickies.json`, `snapshots/`)
- **Sharded Story Bible graph** (`character`, `location`, `faction`, `object`, `event`, `rule`, `secret`, `plot`, `theme`, `idea`, `question`) with typed edges
- **Non-canonical alias linking** (`[[id|alias]]`, `<span data-entity="...">`, plus zero-markup Aho-Corasick alias resolution)
- **Fast hybrid RAG search** (SQLite WASM FTS5 BM25 + 384-dim vector similarity + 1-hop graph RRF, plus Ollama/OpenAI HTTP embedders) and token-budgeted drafting context packets
- **Multi-framework outlining** (`flat`, `three-act`, `save-the-cat`, `story-circle`, `snowflake`, `seven-point`, `heros-journey`, `five-act`, `six-stages`, `kishotenketsu`, `romance`, `mystery`)
- **Readability, stylometrics & Vale integration** (embedded `NovelCraft` & `AITells` styles with dialogue/link masking), **multi-granularity breakdowns** (`novel`, `act`, `chapter`, `scene`), **scene-to-scene / snapshot-to-snapshot comparisons**, and **`csv`/`tsv`/`ndjson`/`json` exports**
- **Multi-granularity todos & comments** (`book`, `act`, `chapter`, `scene`, `paragraph`, `sentence`, `span`, `note`) with fuzzy re-anchoring
- **Asset linking & reference-chained prompt assembly**
- **Concurrency & safety**: `flock` + resource leases, ETag checks, paragraph-level 3-way merge, automatic snapshots, and 3-mode MCP write policy (`ask`, `comment-only`, `autonomous`)
- **Graphviz DOT & Mermaid visualizations** and **importers** (EPUB, giant Markdown, and MondoWrite) with automatic **Story Bible entity, alias, and edge derivation**
- **Multi-book series & shared World Bible** (`novel series init|create-book|add-book|overview|search|stats`): link novels to share one author, World Bible graph, entity portraits/location plates, cross-book RAG search, and series-level analytics
- **Embedded Agent Skills** (`novel skills list|show|export`) for onboarding coding/writing agents directly

## Quick Start

```bash
mise run build
./novel skills export .agents/skills
./novel init --title "My Novel" --author "Author Name" ./my-novel
./novel import epub ./draft.epub ./imported-novel --derive-bible
./novel stats -p ./imported-novel --granularity scene --format csv --out scenes.csv
./novel stats compare -p ./imported-novel --from earliest --to working --granularity chapter
./novel overview -p ./my-novel
./novel mcp -p ./my-novel --policy autonomous
```
