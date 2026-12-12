# `prose/v2` NLP Expansion Roadmap (Multi-PR Plan)

> **Status:** Planned — execute in separate PRs after PR #12 (`feat/rewrite-lofi-filters`) lands in `main`.

**Goal:** Leverage the already-bundled pure-Go `github.com/jdkato/prose/v2` POS/NER engine across linting, stylometrics, Story Bible hygiene, and edit tools—keeping `CGO_ENABLED=0`, zero new dependencies, and lazy execution off hot UI paths.

**Architectural Principle:** Extract a single shared, thread-safe `pkg/nlp` wrapper (lazy `*prose.Model`, dialogue-masked byte-offset alignment, and `xxhash/v2` caching) in PR 1 so `pkg/lofi`, `pkg/lint`, `pkg/stats`, `pkg/linker`, and `pkg/edittools` share one model instance and consistent tokenization without duplicating offset math or bloating memory.

---

## PR 1: Shared `pkg/nlp` Tagger + POS Craft & Forensic Linting

**Scope:** Foundation extraction + highest-value writing craft diagnostics.

### Files
- **Create:** `pkg/nlp/doc.go`, `pkg/nlp/tagger.go`, `pkg/nlp/tagger_test.go`
- **Modify:** `pkg/lofi/lofi.go`, `pkg/lofi/beats.go` (consume `pkg/nlp` instead of owning a separate `*prose.Model` & offset mapper)
- **Modify:** `pkg/lint/native.go`, `pkg/lint/lint_test.go`, `pkg/lint/forensic/metrics.go`, `pkg/lint/forensic/rulepack.go`, `cmd/novel/commands/search_context_stats_lint.go`

### Deliverables
1. **`pkg/nlp` Shared Engine:**
   - `Tagger` struct (mutex-guarded, lazy-loaded tagging-only `*prose.Model`, nil-safe, pure Go, no package globals).
   - `TagNarrative(text string, seg *forensic.Segmenter) TaggedParagraph` returning `DialogueSpans`, POS-tagged non-dialogue `Tokens` with exact `[StartByte, EndByte)` offsets in `text`, and participial-adjective normalization (`DT`/`PRP$`/`JJ*` + `VBG`/`VBN` + `NN*`).
   - Refactor `pkg/lofi` to delegate POS tagging and offset mapping to `pkg/nlp.Tagger` (all existing `pkg/lofi` tests stay green).
2. **POS Craft & AI-Tell Checks (`pkg/lint`):**
   - **Tense-drift detection:** Classify finite narrative verbs outside dialogue as past (`VBD`) vs present (`VBP`/`VBZ`); compare against `book.json` `PitchInfo.Tense` (or chapter majority tense) to flag outlier sentences.
   - **Passive voice & progressive crutches:** Detect `be` + `RB*?` + `VBN` (excluding predicate-adjective participles) and `was/were` + `VBG`, reporting rates per 1k words and hotspot excerpts.
   - **Syntactic opener runs:** Detect `>=3` consecutive sentences starting with the same POS pattern—specifically participial `VBG` openers (*"Turning..."*, *"Grabbing..."*, *"Stepping..."*), adverb `RB` openers, or prepositional `IN` openers.
   - **True adverb & modifier-stacking metrics:** Add POS-accurate `AdverbsPer1K` (`RB*` excluding negation/particles), `AdjectiveStacks` (`>=3` consecutive `JJ*`), and `AdverbDialogueTags` (speech verb + `RB` adjacent to dialogue) alongside existing `-ly` metrics.
3. **CLI & Opt-in Surface:**
   - Add `--pos` flag to `novel lint` (enabled by default in `novel lint forensic`, lazy under Studio `EnsureLint`).

### Verification
- Unit tests in `pkg/nlp/tagger_test.go` and `pkg/lint/lint_test.go` (including `racedetector` concurrency tests).
- `mise run lint && mise run test && mise run race`.

---

## PR 2: POS Stylometrics & Voice Texture (`pkg/stats`)

**Scope:** Upgrade quantitative voice fingerprinting for `novel stats`, snapshot comparisons, and `novel-voice-study`.

### Files
- **Create:** `pkg/stats/pos.go`, `pkg/stats/pos_test.go`
- **Modify:** `pkg/stats/stylometrics.go`, `pkg/stats/compare.go`, `pkg/series/analytics.go`, `cmd/novel/commands/search_context_stats_lint.go`

### Deliverables
1. **`POSProfile` on `StylometricsReport` (omitempty):**
   - `NounPct`, `VerbPct`, `AdjPct`, `AdvPct`, `PronounPct` (computed on non-dialogue narrative prose).
   - `ModifierRatio`: `(JJ* + RB*) / (NN* + VB*)` — clean quantitative index of prose density (sparse vs. lush).
   - `OpenerSyntaxPct`: distribution of sentence-opening POS categories (`PRP`/`NN*`, `DT`, `VBG`, `RB`, `IN`, dialogue).
   - `PassivePer1K` and `BeVerbPct`.
2. **Comparison & Voice Drift:**
   - Surface `POSProfile` deltas in `CompareSnapshots` (`pkg/stats/compare.go`) and per-chapter / per-author comparisons so writers can spot voice drift between human and AI-drafted scenes or across revision passes.
3. **Opt-in Performance Guard:**
   - Computed when `--pos` is passed to `novel stats` (or in `novel-voice-study` workflows), keeping default fast `novel stats` and Studio `EnsureStats` instant unless requested.

### Verification
- Golden stylometric tests comparing sparse vs. modifier-heavy passages and verifying `omitempty` JSON backward compatibility.
- `mise run lint && mise run test && mise run race`.

---

## PR 3: Story Bible Hygiene & Manuscript Import Upgrade (`pkg/linker`, `pkg/interop`)

**Scope:** Replace brittle capitalization regexes with `NNP`/`NNPS` POS tagging and optional NER for cleaner Bible auditing and import derivation.

### Files
- **Modify:** `pkg/linker/linker.go`, `pkg/linker/linker_test.go`
- **Modify:** `pkg/interop/derive.go`, `pkg/interop/interop_test.go`
- **Modify:** `cmd/novel/commands/bible_outline.go`, `cmd/novel/commands/asset_viz_interop_mcp.go`

### Deliverables
1. **Upgrade `uncarded_noun` Audit (`pkg/linker`):**
   - Replace/augment `midCapPhraseRe` in `AuditManuscriptHygiene` with `pkg/nlp` `NNP`/`NNPS` chunking so **sentence-initial uncarded proper nouns** are caught and false positives on shouted ALL-CAPS or dialogue openers are eliminated.
   - Keep `commonStopCaps` filtering for days/months/honorifics and respect existing `Gazetteer` canonical titles, aliases, and contextual aliases.
2. **NER-Assisted Story Bible Derivation (`pkg/interop/derive.go`):**
   - Add an opt-in `--ner` mode on `novel bible derive` using `prose.WithExtraction(true)` (`PERSON`, `GPE`, `LOC`, `ORG`) to pre-classify candidate notes into `character` vs. `location` vs. `faction` archetypes when bootstrapping a Story Bible from an imported EPUB/Markdown manuscript.

### Verification
- Unit tests verifying sentence-initial proper noun detection, ALL-CAPS non-name suppression, and NER archetype pre-classification.
- `mise run lint && mise run test && mise run race`.

---

## PR 4: POS-Scoped Edit Tools & CLI/MCP Beat Extraction (`pkg/edittools`, `pkg/lofi`, `pkg/mcp`)

**Scope:** Expose POS filtering in manuscript search/edit workflows and make `pkg/lofi`'s SVO beat extractor available outside Studio.

### Files
- **Modify:** `pkg/edittools/scan.go`, `pkg/edittools/edittools_test.go`
- **Modify:** `cmd/novel/commands/edit_tools.go`, `cmd/novel/commands/chapter_scene.go`
- **Modify:** `pkg/mcp/server.go`, `pkg/mcp/tools_test.go`

### Deliverables
1. **POS-Filtered `novel edit-tools scan`:**
   - Add `--pos <tag-prefix>` (e.g. `--pos VB` to find `"light"` only when used as a verb vs. `--pos NN` as a noun).
   - Add craft-pattern scan presets (`--pattern passive`, `--pattern vbg-opener`, `--pattern adverb-tag`) that return exact chapter/scene/paragraph locations compatible with existing `edit-tools` JSON/text output.
2. **Zero-LLM Scene Beat Extraction (CLI & MCP):**
   - Add `novel scene beats <selector>` (and `scene_beats` MCP tool) backed by `pkg/lofi.ModeBeats` + `linker.Gazetteer`, emitting a deterministic SVO + dialogue + Bible-entity beat outline for any scene or chapter.
   - Support an optional `--seed-synopsis` workflow (or `edit-tools patch-sheets` helper) to draft scene summaries on imported manuscripts without spending LLM tokens.

### Verification
- CLI and MCP tests covering `--pos` filtering, craft presets, and `scene beats` output stability.
- `mise run lint && mise run test && mise run race`.

---

## Recommended Execution Order

1. **Land PR #12** (`feat/rewrite-lofi-filters`) into `main`.
2. **PR 1** (`pkg/nlp` + `pkg/lint` POS checks) — establishes the shared `pkg/nlp` package so PRs 2–4 stay small and independent.
3. **PR 2** (`pkg/stats` POS stylometrics), **PR 3** (`pkg/linker` + `pkg/interop`), and **PR 4** (`pkg/edittools` + `scene beats`) can then be built in any order (or in parallel on separate branches).
