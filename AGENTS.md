# Agent Guide for `novel`

Operational conventions and design boundaries for developing `novel`. Follow the project's **buy-over-build**, **pure-Go**, and **Unix single-view** principles across all packages.

## Core Architecture & Stack

- **Pure-Go, zero CGO (`CGO_ENABLED=0`):** Keep every runtime path free of C dependencies so cross-platform binaries compile statically (`ncruces/go-sqlite3` WASM for SQLite/RAG, pure-Go parsing/math, HTTP API support as a secondary option for remote embeddings). Place a `const` or `type` declaration before any `//go:embed` variable so `racedetector` AST instrumentation preserves `//go:embed` directives.
- **Use latest Charm v2 libraries (`pkg/studio`):** Build interactive terminal UIs on `charm.land/bubbletea/v2`, `charm.land/lipgloss/v2`, and `charm.land/bubbles/v2`. Adopt official widgets and layout helpers (`viewport`, `textinput`, `help`, `key`, `table`, `RoundedBorder`, `PlaceHorizontal`) instead of writing custom scrolling, wrapping, input, or alignment engines.
- **Keep generation external:** `novel` provides fast local storage, entity linking, deterministic craft/readability analytics, and structured context/prompt assembly (`pkg/assets`, `pkg/mcp`); leave creative prose and image/asset generation to the connected agent harness.
- **Pin tools and tasks in `mise.toml`:** Use `mise` (`go`, `golangci-lint`, `vale`, `racedetector`) and `mise run check` / `mise run ci` rather than ad-hoc Makefiles or unpinned global tools.

## Studio TUI & Multiplexers (`pkg/studio`)

- **Unix single-view pane model:** Each `novel studio` process renders one focused view (`manuscript`, `bible`, `outline`, `stats`, `search`) and coordinates via `.novel/studio-state.json` when Follow mode (`f`) is enabled. Multiplexers own pane splits and the agent pane—never embed PTY/tmux/agent management inside the TUI.
- **Wide-screen reading layout & controls:**
  - Span top bars, dividers, the 4-level progress strip (`Scene`, `Chapter`, `Act`, `Novel`), and footer chrome across the full terminal width.
  - Center the reading column (`80`, `120`, `full`, or manual custom width) horizontally while keeping internal text left-aligned.
  - Expose multi-granularity navigation (line, paragraph, page, scene, chapter, act, scene edges, novel start/end `g`/`G`, and Quick-Jump `J`/`:`).
- **Keep hot paths lazy:** Gate 500 ms tick reloads on `ComputeDiskStamp` and `.novel/studio-state.json` mtime; compute full-project stats (`EnsureStats`) and craft lint (`EnsureLint`) lazily on demand.
- **Self-contained layout generators (`pkg/studio/layouts.go`):** Embed the active binary path via `ResolveNovelBinaryPath()` instead of assuming `novel` is on `$PATH`. Verify exact CLI flags and JSON schemas against installed `herdr`, `tmux`, and `zellij` releases before editing layout templates.

## Storage, Attribution & Multi-Author Sync

- **NEO-compatible clean prose (`neo_html` default):** Chapters live in `chapters/<id>.html` ordered by `book.json`. Strip HTML/Markdown tags completely when rendering reader views; support `aliases` and `gazetteer` matching so prose never requires explicit wiki/link syntax.
- **2D sharded attribution (`Author × Mode`):** Default MCP mutations to `ai` and local human/studio edits to `human` / `human_edited_ai`. Write attribution entries per author/host in `attribution/` so synced folders never clobber sibling ledgers.
- **Snapshot before every sync:** Always create a pre-sync snapshot before applying external shared-folder or Git sync changes, and record overlapping edits as `sync_conflict` comments.
- **Cross-platform discovery & config:** Discover projects automatically via `-p`, `$NOVEL_PROJECT`, `pwd`/ancestor directories (`book.json` / `.novel.json`), and OS-appropriate user/system config dirs (`pkg/storage/config.go` via `os.UserConfigDir` rather than Unix-only `/etc` assumptions).

## Code Standards & Verification

- **Match `.golangci.yml` on the first pass:** Write short, shallow functions (`funlen <= 120 lines / 65 statements`, `gocognit <= 25`, `golines <= 120`), extract named constants instead of magic numbers (`mnd`), avoid mutable package globals/inits under `pkg/`, keep return values unnamed, and handle switches exhaustively.
- **Test before reporting done:** Run `mise run check` (lint + `govulncheck` + unit tests + pure-Go `racedetector test ./...` with `CGO_ENABLED=0`) and verify the build after edits; for TUI changes, also verify a `--once` render at wide and standard terminal sizes.
- **Stage cleanly:** Leave untracked user scratch scripts or local sample novels untouched when committing.

## Reference Pointers

- **Studio UI, display layers, keybindings, and multiplexer layouts:** [`docs/STUDIO.md`](docs/STUDIO.md)
- **Multi-author sync workflows, attribution model, and series support:** [`docs/MULTI_AUTHOR.md`](docs/MULTI_AUTHOR.md)
- **System design and package layout:** [`docs/ARCHITECTURE.md`](docs/ARCHITECTURE.md)
- **Authoritative linter rules & pinned tasks:** [`.golangci.yml`](.golangci.yml), [`mise.toml`](mise.toml)
