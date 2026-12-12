# Rewrite Mode Lo-Fi Reference Filters

**Date:** 2026-12-12
**Status:** Draft (pending review)

## 1. Goal & Motivation

In dual-pane rewrite mode (and standalone `reference` panes), seeing the full original prose in the reference pane makes it easy to slip into line-editing the previous wording instead of genuinely rewriting from scratch.

This feature adds an optional, non-destructive **lo-fi prose filter** to the reference pane (`RefTabProse`). The filter degrades narrative phrasing while preserving structural anchors that `novel` already understands deterministically—**quoted dialogue** (`pkg/lint/forensic`) and **Story Bible entities** (`pkg/linker` + `pkg/bible`)—with **zero new external dependencies** and full `CGO_ENABLED=0` compatibility.

The transformation engine lives in a dedicated `pkg/lofi` package so future POS-driven filters (e.g. `prose/v2` `masked` / `beats`) can plug into the same API, cache, and UI without refactoring callers.

---

## 2. Filter Modes (`pkg/lofi`)

Four modes forming a progressive degradation ladder:

1. **`Full` (`""` / `"full"`) — default**
   - Unchanged baseline prose with normal `[DIFF]` and `LayerEntities` behavior.
2. **`Blur` (`"blur"`) — cadence & shape**
   - Preserves quoted dialogue spans, Story Bible entity spans, whitespace, and punctuation (`. , ; : ! ? — - ( ) …`).
   - Replaces each unprotected narrative word token with proportional middle-dots (`·`, matching rune count) rendered in the muted style.
   - Keeps paragraph length and sentence rhythm visible while breaking lexical phrasing memory.
3. **`Skeleton` (`"skeleton"`) — compact beats**
   - Preserves quoted dialogue spans, Story Bible entity spans, and sentence-terminal punctuation (`. ! ? …`).
   - Collapses any contiguous run of unprotected narrative words (between anchors or sentence boundaries) into a single muted `[~]` marker.
   - Example:
     - *Input:* `Kael hurried down the slick cobblestones toward the Iron Gate, his breath fogging. "We're late," Mara snapped, clutching the Silver Key.`
     - *Output:* `Kael [~] Iron Gate [~]. "We're late," Mara [~] Silver Key.`
   - A narrative-only paragraph with no entities collapses to sentence-delimited `[~].` markers (or a single `[~]` if no terminal punctuation is present).
4. **`Dialogue` (`"dialogue"`) — script view**
   - *Paragraphs with dialogue:* Emits the quoted dialogue spans verbatim. If Bible entities appear in the surrounding narration of that paragraph, prefixes a muted, deduplicated entity cue in order of appearance, e.g. `[Mara · Silver Key] "We're late."` (deterministic; avoids guessing who is speaking when multiple characters appear).
   - *Narrative-only paragraphs (no dialogue):* Collapses the paragraph into a muted deduplicated entity cue `[Kael · Iron Gate]`, or `[~]` if no Bible entities appear.

---

## 3. Package Architecture (`pkg/lofi`)

### 3.1 Public API

```go
package lofi

type Mode string

const (
    ModeFull     Mode = "full"
    ModeBlur     Mode = "blur"
    ModeSkeleton Mode = "skeleton"
    ModeDialogue Mode = "dialogue"
)

type ByteSpan struct {
    Start int
    End   int
}

type Result struct {
    Text      string           // Transformed paragraph plain text
    Mentions  []linker.Mention // Bible mentions remapped to Text byte offsets
    MaskSpans []ByteSpan       // Byte ranges in Text to render muted ([~], ····, [Entity · Cue])
}

func ParseMode(raw string) (Mode, error)
func CycleMode(cur Mode) Mode
func (m Mode) Label() string   // "", "BLUR", "SKELETON", "DIALOGUE"
func (m Mode) Active() bool    // m != "" && m != ModeFull

func TransformParagraph(p core.Paragraph, mentions []linker.Mention, seg *forensic.Segmenter, mode Mode) Result
func TransformScene(paras []core.Paragraph, mentionsByPara map[int][]linker.Mention, seg *forensic.Segmenter, mode Mode) []Result
```

### 3.2 Anchor Protection & Offset Remapping

For each paragraph when `mode.Active()` is true:

1. **Dialogue isolation:** Call `seg.FindDialogueSpans(p.PlainText)` using `forensic.NewSegmenter(nil, nil)` (defaults to curly `“...”` and straight `"..."`, including unclosed multi-paragraph speech).
2. **Entity anchoring:** Gather non-overlapping `linker.Mention` spans from `mentions` (already produced by `linker.Gazetteer` from `bible.Graph`, covering canonical titles, `Aliases`, `ContextualAliases`, and explicit `<span data-entity="...">` refs).
   - If a Bible entity lies *inside* a dialogue span, the dialogue span remains the outer verbatim region, and the inner mention's byte offset is still remapped into `Result.Mentions` so entity colorization works inside dialogue as well.
   - Multi-word Bible entities (e.g., *"West Silby"*, *"Iron Gate"*) are treated as atomic protected spans so individual words inside names are never blurred or collapsed.
3. **Single-pass emission:** Walk `p.PlainText` by protected/unprotected segments, writing into a `strings.Builder` while recording exact output byte offsets for `Result.Mentions` and `Result.MaskSpans`.

### 3.3 Caching

`pkg/lofi` provides a small pure-Go scene transform cache (`Cache`) keyed by `xxhash.Sum64String` over `(mode, scenePlainText, mentionSignature)` using the existing `github.com/cespare/xxhash/v2` dependency. `studio.Model` owns one `Cache` instance so re-rendering on cursor movement or typing is O(1).

### 3.4 Dependency Boundaries

- `pkg/lofi` imports only `pkg/core`, `pkg/linker`, `pkg/lint/forensic`, `github.com/cespare/xxhash/v2`, and the Go standard library.
- `pkg/studiocore` imports `pkg/lofi` for `FocusState.RefFilter`.
- `pkg/studio` imports `pkg/lofi` (and re-exports `RefFilter` / `ParseRefFilter` / `CycleRefFilter` in `core_aliases.go` if convenient for `cmd/novel-tui`).
- Zero circular dependencies, zero CGO, zero new third-party modules.

---

## 4. Studio Rendering & Interactions (`pkg/studio`)

### 4.1 Paragraph Rendering (`pkg/studio/prose.go`, `pkg/studio/rewrite.go`)

- Extend `RefPaneRenderOpts` with `Filter lofi.Mode` and `Filtered []lofi.Result` (populated from `Model`'s `lofi.Cache` when `Filter.Active()`).
- Extend `proseBlockOpts` with `MaskSpans []lofi.ByteSpan` so `renderStyledParagraphText` styles:
  - `MaskSpans` with `pal.muted`
  - `Mentions` with existing entity archetype colors (when `LayerEntities` is active)
  - Remaining dialogue/punctuation with `proseStyle` (`pal.prose` / `pal.proseActive`)
- Because each `lofi.Result` corresponds 1:1 to a baseline `core.Paragraph` at the same 0-based `ParaIdx`, `paraLineSpan` tracking, active-paragraph gutter (`▌`), and `[SYNC]` auto-scroll continue working unchanged across all four modes.

### 4.2 Interaction with `[DIFF]`

- When `Filter.Active()` is true:
  - Word-count and delta telemetry (`340w → 312w (-28w) · 18%`) remain visible in the reference subheader (always computed against the real baseline scene).
  - Inline word-diff strikethrough in the reference body is suspended because degraded spans do not map 1:1 to live draft words.
  - The subheader renders the active filter badge (`[BLUR]`, `[SKELETON]`, or `[DIALOGUE]`) in `pal.layerOn` next to `[SYNC]`, and dims `[DIFF]` (`pal.layerOff`) if diff is enabled so the user knows it will resume automatically upon returning to `Full`.

### 4.3 State Persistence & Stickiness (`pkg/studiocore/state.go`)

- Add `RefFilter lofi.Mode \`json:"refFilter,omitempty"\`` to `studiocore.FocusState`.
- **Manual / sticky behavior:**
  - Fresh projects default to `Full`.
  - Entering `:rewrite` or `:clean` never silently changes the active filter.
  - Cycling or setting the filter updates `.novel/studio-state.json` via `UpdateState`, keeping dual-pane sessions and standalone `novel studio reference --follow` panes synchronized.
  - Passing `--filter <mode>` on the CLI sets the initial filter for that launch without overwriting `.novel/studio-state.json` until the user explicitly changes the filter in-session.

### 4.4 Keybindings, Commands & CLI

- **Modal keymap (`pkg/studio/keymap.go`):**
  - Action `actionCycleRefFilter` (`"cycle_ref_filter"`), category `catRewrite`, title `"Cycle Reference Prose Filter"`, default `<leader> r f`, command `:filter`.
- **Colon commands (`pkg/studio/tui.go`):**
  - `:filter` — cycles `Full` → `Blur` → `Skeleton` → `Dialogue` → `Full`.
  - `:filter full|blur|skeleton|dialogue` — jumps directly to the named mode (with status banner feedback).
- **CLI flag (`cmd/novel-tui/commands/studio.go`):**
  - `--filter` (`full|blur|skeleton|dialogue`, forwarded automatically by `novel studio`).

---

## 5. Error Handling & Edge Cases

- Empty paragraphs, whitespace-only paragraphs, and bridge-context panes (`IsBridge == true`) pass through safely without panics.
- Unclosed dialogue quotes (multi-paragraph speech) are handled by `forensic.Segmenter.FindDialogueSpans`, which extends the span to paragraph end.
- Overlapping or out-of-order `linker.Mention` spans are sorted and clamped safely to `len(p.PlainText)`.
- Unknown `--filter` or `:filter <arg>` values return a clear error/status banner listing valid modes (`full|blur|skeleton|dialogue`).
- Invalid `refFilter` strings found in an older/hand-edited `.novel/studio-state.json` fall back safely to `lofi.ModeFull`.

---

## 6. Verification Plan

1. **Unit tests (`pkg/lofi/lofi_test.go`):**
   - All 4 modes on mixed narrative + dialogue + multi-word Bible entities.
   - Straight quotes, curly quotes, unclosed multi-paragraph quotes, and entities inside dialogue.
   - Narrative-only paragraphs with and without Bible entities.
   - Exact byte-offset verification for remapped `Mentions` and `MaskSpans`.
   - `ParseMode`, `CycleMode`, and `Cache` hit/invalidation behavior.
2. **Studio & state tests (`pkg/studiocore/state_test.go`, `pkg/studio/rewrite_test.go`, `pkg/studio/studio_test.go`):**
   - `FocusState` JSON round-trip for `refFilter`.
   - Reference pane rendering for `Blur`, `Skeleton`, and `Dialogue` (badge presence, muted spans, `[DIFF]` suspension, `[SYNC]` `paraLineSpan` preservation).
   - `<leader> r f` and `:filter [mode]` command dispatch and persistence.
3. **Full repo checks:**
   - `mise run check` (`golangci-lint`, `govulncheck`, unit tests, pure-Go `racedetector test ./...` with `CGO_ENABLED=0`).
   - Visual verification via `novel studio reference --filter skeleton --once` and `--filter blur --once` at standard (`120×36`) and wide (`180×44`) terminal sizes.
