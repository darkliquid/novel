# novel-mcp

`novel` is a pure-Go (`CGO_ENABLED=0`) CLI toolkit and MCP server for writing, outlining, analysing, linting, visualizing, and managing novels.

## Features

- **NEO-compatible & Markdown storage** (`book.json`, `chapters/ch-*.html`, `darlings.json`, `stickies.json`, `snapshots/`)
- **Sharded Story Bible graph** (`character`, `location`, `faction`, `object`, `event`, `rule`, `secret`, `plot`, `theme`, `idea`, `question`) with typed edges
- **Non-canonical alias linking** (`[[id|alias]]`, `<span data-entity="...">`, plus zero-markup Aho-Corasick alias resolution)
- **Fast hybrid RAG search** (SQLite WASM FTS5 BM25 + 384-dim vector similarity + 1-hop graph RRF, plus Ollama/OpenAI HTTP embedders) and token-budgeted drafting context packets
- **Multi-framework outlining** (`flat`, `three-act`, `save-the-cat`, `story-circle`, `snowflake`, `seven-point`, `heros-journey`, `five-act`, `six-stages`, `kishotenketsu`, `romance`, `mystery`)
- **Readability, stylometrics & Vale integration** (embedded `NovelCraft` & `AITells` styles with dialogue/link masking)
- **Multi-granularity todos & comments** (`book`, `act`, `chapter`, `scene`, `paragraph`, `sentence`, `span`, `note`) with fuzzy re-anchoring
- **Asset linking & reference-chained prompt assembly**
- **Concurrency & safety**: `flock` + resource leases, ETag checks, paragraph-level 3-way merge, automatic snapshots, and 3-mode MCP write policy (`ask`, `comment-only`, `autonomous`)
- **Graphviz DOT & Mermaid visualizations** and **MondoWrite importer**

## Quick Start

```bash
mise run build
./novel init --title "My Novel" --author "Author Name" ./my-novel
./novel overview -p ./my-novel
./novel mcp -p ./my-novel --policy autonomous
```
