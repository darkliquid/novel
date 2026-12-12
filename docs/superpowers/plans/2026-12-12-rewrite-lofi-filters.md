# Rewrite Mode Lo-Fi Reference Filters Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Add deterministic, zero-dependency lo-fi reference prose filters (`Full`, `Blur`, `Skeleton`, `Dialogue`) to dual-pane rewrite mode and standalone `reference` panes, powered by a dedicated `pkg/lofi` package.

**Architecture:** `pkg/lofi` isolates quoted dialogue (`pkg/lint/forensic.Segmenter`) and Story Bible entity mentions (`pkg/linker.Mention`), transforms unprotected narrative gaps according to `lofi.Mode`, remaps output byte offsets for mentions and muted mask spans, and caches scene transforms via `xxhash/v2`. `pkg/studiocore` persists `RefFilter` in `.novel/studio-state.json`, while `pkg/studio` and `cmd/novel-tui` wire rendering, `[DIFF]` suspension, `[SYNC]` preservation, `<leader> r f`, `:filter [mode]`, and `--filter`.

**Tech Stack:** Go 1.27 (`CGO_ENABLED=0`), `pkg/lint/forensic`, `pkg/linker`, `github.com/cespare/xxhash/v2`, Charm v2 (`bubbletea/v2`, `lipgloss/v2`, `bubbles/v2`), `mise run check` (`golangci-lint`, `govulncheck`, `racedetector`).

---

## File Map

| File | Responsibility |
|---|---|
| `pkg/lofi/doc.go` | Package doc comment for `pkg/lofi` |
| `pkg/lofi/lofi.go` | `Mode`, `ParseMode`, `CycleMode`, `Result`, `ByteSpan`, `TransformParagraph`, `TransformScene`, `Cache` |
| `pkg/lofi/lofi_test.go` | Unit tests for all 4 modes, quote/entity edge cases, offset remapping, and caching |
| `pkg/studiocore/state.go` | Add `RefFilter lofi.Mode` to `FocusState` |
| `pkg/studiocore/state_test.go` | Verify `RefFilter` JSON round-trip and persistence |
| `pkg/studio/core_aliases.go` | Re-export `RefFilter` (`lofi.Mode`), mode constants, `ParseRefFilter`, `CycleRefFilter` |
| `pkg/studio/prose.go` | Render `MaskSpans` in `pal.muted` alongside entity highlights in `renderProseParagraphBlock` |
| `pkg/studio/rewrite.go` | Extend `RefPaneRenderOpts` with `Filter` & `Filtered`, suspend inline diff when filtered, render `[BLUR]`/`[SKELETON]`/`[DIALOGUE]` subheader badge |
| `pkg/studio/render.go` | Pass `Filter` and `Filtered` in `refOptsFromState`, always load mentions when `Filter.Active()` |
| `pkg/studio/keymap.go` | Add `actionCycleRefFilter` (`<leader> r f`, `:filter`) in `rewriteActions()` |
| `pkg/studio/tui.go` | Add `Options.Filter`, `ViewState.RefFilter`, `Model.lofiCache`, `cycleRefFilter`/`setRefFilter`, `:filter [mode]`, `FocusState` sync/persistence |
| `cmd/novel-tui/commands/studio.go` | Add `--filter` flag (`full\|blur\|skeleton\|dialogue`) |
| `pkg/studio/rewrite_test.go` | Render tests, `[DIFF]` suspension, `[SYNC]` `paraLineSpan`, `<leader> r f` & `:filter` dispatch, persistence |
| `docs/STUDIO.md` | Document `<leader> r f`, `:filter`, and `--filter` |

---

### Task 1: Create `pkg/lofi` Transformation Engine and Cache

**Files:**
- Create: `pkg/lofi/doc.go`
- Create: `pkg/lofi/lofi.go`
- Create: `pkg/lofi/lofi_test.go`

- [ ] **Step 1: Write `pkg/lofi/doc.go` and failing tests in `pkg/lofi/lofi_test.go`**

```go
// pkg/lofi/doc.go
// Package lofi provides deterministic, pure-Go prose degradation filters for
// reference panes during manuscript rewrites.
package lofi
```

```go
// pkg/lofi/lofi_test.go
package lofi

import (
	"strings"
	"testing"

	"github.com/darkliquid/novel/pkg/core"
	"github.com/darkliquid/novel/pkg/linker"
	"github.com/darkliquid/novel/pkg/lint/forensic"
)

func TestParseAndCycleMode(t *testing.T) {
	t.Parallel()

	cases := []struct {
		in      string
		want    Mode
		wantErr bool
	}{
		{"", ModeFull, false},
		{"full", ModeFull, false},
		{"OFF", ModeFull, false},
		{"blur", ModeBlur, false},
		{"Skeleton", ModeSkeleton, false},
		{"dialogue", ModeDialogue, false},
		{"script", ModeDialogue, false},
		{"bogus", "", true},
	}
	for _, tc := range cases {
		got, err := ParseMode(tc.in)
		if (err != nil) != tc.wantErr {
			t.Fatalf("ParseMode(%q) err=%v wantErr=%v", tc.in, err, tc.wantErr)
		}
		if !tc.wantErr && got != tc.want {
			t.Fatalf("ParseMode(%q)=%q want %q", tc.in, got, tc.want)
		}
	}

	m := ModeFull
	wantCycle := []Mode{ModeBlur, ModeSkeleton, ModeDialogue, ModeFull}
	for _, want := range wantCycle {
		m = CycleMode(m)
		if m != want {
			t.Fatalf("CycleMode got %q want %q", m, want)
		}
	}
}

func makeMention(text, surface string, nt core.NoteType) linker.Mention {
	idx := strings.Index(text, surface)
	if idx < 0 {
		panic("surface not found: " + surface)
	}
	return linker.Mention{
		EntityID:  strings.ToLower(strings.ReplaceAll(surface, " ", "-")),
		NoteType:  nt,
		Title:     surface,
		Surface:   surface,
		StartByte: idx,
		EndByte:   idx + len(surface),
	}
}

func TestTransformParagraphModes(t *testing.T) {
	t.Parallel()

	seg := forensic.NewSegmenter(nil, nil)
	plain := `Kael hurried toward the Iron Gate. "We're late, Kael," Mara snapped, clutching the Silver Key.`
	p := core.Paragraph{Index: 0, PlainText: plain}
	mentions := []linker.Mention{
		makeMention(plain, "Kael", core.NoteTypeCharacter),
		makeMention(plain, "Iron Gate", core.NoteTypeLocation),
		makeMention(plain, "Mara", core.NoteTypeCharacter),
		makeMention(plain, "Silver Key", core.NoteTypeObject),
	}
	// Also add the second Kael inside dialogue.
	secondKael := strings.LastIndex(plain, "Kael")
	mentions = append(mentions, linker.Mention{
		EntityID:  "kael",
		NoteType:  core.NoteTypeCharacter,
		Title:     "Kael",
		Surface:   "Kael",
		StartByte: secondKael,
		EndByte:   secondKael + len("Kael"),
	})

	// Full mode: unchanged.
	full := TransformParagraph(p, mentions, seg, ModeFull)
	if full.Text != plain || len(full.MaskSpans) != 0 || len(full.Mentions) != len(mentions) {
		t.Fatalf("ModeFull mismatch: %+v", full)
	}

	// Blur mode: dialogue + Bible entities + punctuation preserved; narrative words become middle dots.
	blur := TransformParagraph(p, mentions, seg, ModeBlur)
	wantBlur := `Kael ······· ······ ··· Iron Gate. "We're late, Kael," Mara ·······, ········· ··· Silver Key.`
	if blur.Text != wantBlur {
		t.Fatalf("ModeBlur:\ngot:  %q\nwant: %q", blur.Text, wantBlur)
	}
	verifyMentionOffsets(t, blur)
	verifyMaskSpans(t, blur)

	// Skeleton mode: collapses narrative runs into [~] while keeping sentence terminals, entities, and dialogue.
	skel := TransformParagraph(p, mentions, seg, ModeSkeleton)
	wantSkel := `Kael [~] Iron Gate. "We're late, Kael," Mara [~] Silver Key.`
	if skel.Text != wantSkel {
		t.Fatalf("ModeSkeleton:\ngot:  %q\nwant: %q", skel.Text, wantSkel)
	}
	verifyMentionOffsets(t, skel)
	verifyMaskSpans(t, skel)

	// Dialogue mode: leading muted entity cue for narrative mentions + raw dialogue.
	dial := TransformParagraph(p, mentions, seg, ModeDialogue)
	wantDial := `[Kael · Iron Gate · Mara · Silver Key] "We're late, Kael,"`
	if dial.Text != wantDial {
		t.Fatalf("ModeDialogue:\ngot:  %q\nwant: %q", dial.Text, wantDial)
	}
	verifyMentionOffsets(t, dial)
	verifyMaskSpans(t, dial)
}

func TestTransformParagraphNarrativeOnlyAndUnclosedQuotes(t *testing.T) {
	t.Parallel()

	seg := forensic.NewSegmenter(nil, nil)

	// Narrative-only with no entities.
	p1 := core.Paragraph{PlainText: "Rain hammered the slate roof. Wind howled."}
	skel1 := TransformParagraph(p1, nil, seg, ModeSkeleton)
	if skel1.Text != "[~]. [~]." {
		t.Fatalf("ModeSkeleton narrative-only got %q want %q", skel1.Text, "[~]. [~].")
	}
	dial1 := TransformParagraph(p1, nil, seg, ModeDialogue)
	if dial1.Text != "[~]" {
		t.Fatalf("ModeDialogue narrative-only got %q want %q", dial1.Text, "[~]")
	}

	// Narrative-only with entities.
	plain2 := "Kael crossed the Iron Gate toward Kael's camp."
	p2 := core.Paragraph{PlainText: plain2}
	m2 := []linker.Mention{
		makeMention(plain2, "Kael", core.NoteTypeCharacter),
		makeMention(plain2, "Iron Gate", core.NoteTypeLocation),
	}
	dial2 := TransformParagraph(p2, m2, seg, ModeDialogue)
	if dial2.Text != "[Kael · Iron Gate]" {
		t.Fatalf("ModeDialogue narrative-only entities got %q want %q", dial2.Text, "[Kael · Iron Gate]")
	}

	// Unclosed curly quote (multi-paragraph speech).
	p3 := core.Paragraph{PlainText: "Mara stepped forward. “Listen carefully, because I will not repeat this."}
	m3 := []linker.Mention{makeMention(p3.PlainText, "Mara", core.NoteTypeCharacter)}
	skel3 := TransformParagraph(p3, m3, seg, ModeSkeleton)
	want3 := "Mara [~]. “Listen carefully, because I will not repeat this."
	if skel3.Text != want3 {
		t.Fatalf("unclosed quote skeleton got %q want %q", skel3.Text, want3)
	}
}

func TestCacheHitAndInvalidation(t *testing.T) {
	t.Parallel()

	cache := NewCache()
	paras := []core.Paragraph{{PlainText: `Kael walked away. "Stop!"`}}
	mentions := map[int][]linker.Mention{
		0: {makeMention(paras[0].PlainText, "Kael", core.NoteTypeCharacter)},
	}

	res1 := cache.TransformScene(paras, mentions, ModeSkeleton)
	res2 := cache.TransformScene(paras, mentions, ModeSkeleton)
	if len(res1) != 1 || res1[0].Text != res2[0].Text {
		t.Fatalf("cache mismatch: %+v vs %+v", res1, res2)
	}
	if cache.Len() != 1 {
		t.Fatalf("expected 1 cache entry, got %d", cache.Len())
	}

	resBlur := cache.TransformScene(paras, mentions, ModeBlur)
	if resBlur[0].Text == res1[0].Text || cache.Len() != 2 {
		t.Fatalf("expected distinct blur result and 2 cache entries, got %+v len=%d", resBlur, cache.Len())
	}
}

func verifyMentionOffsets(t *testing.T, res Result) {
	t.Helper()
	for _, m := range res.Mentions {
		if m.StartByte < 0 || m.EndByte > len(res.Text) || m.StartByte >= m.EndByte {
			t.Fatalf("invalid mention bounds %+v for %q", m, res.Text)
		}
		if got := res.Text[m.StartByte:m.EndByte]; got != m.Surface {
			t.Fatalf("mention surface mismatch: Text[%d:%d]=%q want %q", m.StartByte, m.EndByte, got, m.Surface)
		}
	}
}

func verifyMaskSpans(t *testing.T, res Result) {
	t.Helper()
	for _, sp := range res.MaskSpans {
		if sp.Start < 0 || sp.End > len(res.Text) || sp.Start >= sp.End {
			t.Fatalf("invalid mask span %+v for %q", sp, res.Text)
		}
	}
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `go test ./pkg/lofi/...`
Expected: FAIL with undefined `Mode`, `ParseMode`, `CycleMode`, `TransformParagraph`, `NewCache`.

- [ ] **Step 3: Implement `pkg/lofi/lofi.go`**

Implement `pkg/lofi/lofi.go` cleanly adhering to `.golangci.yml` (`funlen <= 120`, `gocognit <= 25`, `golines <= 120`, no magic numbers, unnamed returns, exhaustive switches):
- `Mode` (`ModeFull`, `ModeBlur`, `ModeSkeleton`, `ModeDialogue`), `ParseMode`, `CycleMode`, `Label()`, `Active()`.
- `ByteSpan`, `Result`.
- Anchor builder (`collectAnchors`) that merges `seg.FindDialogueSpans` and sorted non-overlapping `linker.Mention` spans, preserving inner mentions inside dialogue spans so their byte offsets are remapped verbatim.
- Mode transformers:
  - `transformBlur`: replaces each contiguous word run (`unicode.IsLetter(r) || unicode.IsDigit(r)` plus internal `'`/`’`) outside anchors with `strings.Repeat("·", runeCount)` and records each blurred run in `MaskSpans`.
  - `transformSkeleton`: scans unprotected narrative gaps; emits `[~]` (recorded in `MaskSpans`) whenever one or more word tokens are skipped before an anchor or sentence-terminal punctuation (`.`, `!`, `?`, `…`), collapsing consecutive `[~]` runs and normalizing single spaces.
  - `transformDialogue`: collects unique narrative Bible entity titles/surfaces in order of appearance; emits `[Ent1 · Ent2]` (recorded in `MaskSpans`) followed by space-separated dialogue spans (with inner mentions remapped), or `[~]` when neither dialogue nor entities exist.
- `Cache` with `NewCache()`, `TransformScene(...)`, `Clear()`, `Len()`, keyed by `xxhash.Sum64String` over mode + paragraph texts + mention spans (with a sensible max entry cap e.g. `maxCacheEntries = 64` that clears when exceeded so memory stays bounded).

- [ ] **Step 4: Run tests to verify they pass**

Run: `go test -v ./pkg/lofi/...`
Expected: PASS for all tests.

- [ ] **Step 5: Commit**

```bash
git add pkg/lofi/doc.go pkg/lofi/lofi.go pkg/lofi/lofi_test.go
git commit -m "feat(lofi): add zero-dep prose degradation filters and scene cache"
```

---

### Task 2: Persist `RefFilter` in `pkg/studiocore` and Re-export in `pkg/studio`

**Files:**
- Modify: `pkg/studiocore/state.go:43-58`
- Modify: `pkg/studiocore/state_test.go`
- Modify: `pkg/studio/core_aliases.go:1-60`

- [ ] **Step 1: Write failing persistence test in `pkg/studiocore/state_test.go`**

Add a test `TestFocusStateRefFilterRoundTrip` that saves a `FocusState{View: ViewReference, RefFilter: lofi.ModeSkeleton}`, reloads it with `LoadState`, and asserts `loaded.RefFilter == lofi.ModeSkeleton`.

- [ ] **Step 2: Run test to verify it fails**

Run: `go test ./pkg/studiocore -run TestFocusStateRefFilterRoundTrip`
Expected: FAIL (`FocusState` has no field `RefFilter`).

- [ ] **Step 3: Add `RefFilter` to `FocusState` and aliases in `pkg/studio/core_aliases.go`**

In `pkg/studiocore/state.go`:
```go
	"github.com/darkliquid/novel/pkg/lofi"
```
and inside `FocusState`:
```go
	RefFilter     lofi.Mode      `json:"refFilter,omitempty"`
```

In `pkg/studio/core_aliases.go`, re-export:
```go
type RefFilter = lofi.Mode

const (
	RefFilterFull     = lofi.ModeFull
	RefFilterBlur     = lofi.ModeBlur
	RefFilterSkeleton = lofi.ModeSkeleton
	RefFilterDialogue = lofi.ModeDialogue
)

func ParseRefFilter(s string) (RefFilter, error) { return lofi.ParseMode(s) }
func CycleRefFilter(cur RefFilter) RefFilter     { return lofi.CycleMode(cur) }
```

- [ ] **Step 4: Run tests to verify they pass**

Run: `go test ./pkg/studiocore/... ./pkg/studio -run TestFocusState`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add pkg/studiocore/state.go pkg/studiocore/state_test.go pkg/studio/core_aliases.go
git commit -m "feat(studiocore): persist reference pane lo-fi filter in focus state"
```

---

### Task 3: Render Lo-Fi Filtered Prose & Subheader Badge in `pkg/studio`

**Files:**
- Modify: `pkg/studio/prose.go:19-138`
- Modify: `pkg/studio/rewrite.go:114-133, 474-507, 879-904`
- Modify: `pkg/studio/rewrite_test.go`

- [ ] **Step 1: Write failing render tests in `pkg/studio/rewrite_test.go`**

Add `TestRenderReferencePaneLoFiFilters` verifying:
1. `RefFilterBlur` renders `[BLUR]` badge, preserves dialogue and Bible entity names, and masks narrative words with `·`.
2. `RefFilterSkeleton` renders `[SKELETON]` badge and `[~]` markers while preserving `len(spans) == len(paras)` for `[SYNC]` auto-scroll.
3. `RefFilterDialogue` renders `[DIALOGUE]` badge, dialogue lines, and muted entity cues.
4. When `DiffEnabled: true` and `Filter: RefFilterSkeleton`, inline diff strikethrough is suspended in the body while word-count/delta telemetry remains in the subheader.

- [ ] **Step 2: Run test to verify it fails**

Run: `go test ./pkg/studio -run TestRenderReferencePaneLoFiFilters`
Expected: FAIL (`RefPaneRenderOpts` has no field `Filter` / `Filtered`).

- [ ] **Step 3: Implement filtered paragraph rendering in `pkg/studio/prose.go` and `pkg/studio/rewrite.go`**

In `pkg/studio/prose.go`:
- Add `MaskSpansByPara map[int][]lofi.ByteSpan` to `proseBuildOpts` and `MaskSpans []lofi.ByteSpan` to `proseBlockOpts`.
- Add helper `renderFilteredParagraphText(pal studioPalette, plain string, mentions []linker.Mention, masks []lofi.ByteSpan) string` that renders `masks` in `pal.muted`, `mentions` (when non-empty) via `styleMentionSurface`, and remaining text verbatim—called in `renderProseParagraphBlock` when `len(opts.MaskSpans) > 0`.

In `pkg/studio/rewrite.go`:
- Add `Filter lofi.Mode` and `Filtered []lofi.Result` to `RefPaneRenderOpts`.
- In `buildRefProseContent`:
  - Determine `filterActive := opts.Filter.Active()`.
  - When `filterActive`, obtain `filtered := opts.Filtered` (falling back to `lofi.TransformScene(paras, opts.MentionsByPara, nil, opts.Filter)` if caller passed `Filter` without precomputed `Filtered`).
  - Build synthetic `[]core.Paragraph` with `PlainText: res.Text` (empty `HTML`), populate `buildOpts.MaskSpansByPara`, and if `HasLayer(opts.Layers, LayerEntities)` populate `buildOpts.MentionsByPara` from `res.Mentions`.
  - Only enable `buildOpts.DiffTokensByPara` when `opts.DiffEnabled && !filterActive`.
- In `renderRefSubheader`:
  - If `opts.Filter.Active()`, append `pal.layerOn.Render("[" + opts.Filter.Label() + "]")` to `rightParts`.
  - If `opts.DiffEnabled`: render `[DIFF]` with `pal.layerOff` when `opts.Filter.Active()`, else `pal.layerOn`.

- [ ] **Step 4: Run tests to verify they pass**

Run: `go test ./pkg/studio -run TestRenderReferencePane`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add pkg/studio/prose.go pkg/studio/rewrite.go pkg/studio/rewrite_test.go
git commit -m "feat(studio): render lo-fi filtered reference prose and subheader badge"
```

---

### Task 4: Wire Keybinding, `:filter`, `--filter`, Cache, and `FocusState` Sync

**Files:**
- Modify: `pkg/studio/keymap.go`
- Modify: `pkg/studio/render.go:579-619`
- Modify: `pkg/studio/tui.go`
- Modify: `cmd/novel-tui/commands/studio.go`
- Modify: `pkg/studio/rewrite_test.go`

- [ ] **Step 1: Write failing interactive & state tests in `pkg/studio/rewrite_test.go`**

Add `TestStudioRefFilterKeybindCommandAndPersistence` verifying:
1. `<leader> r f` cycles `RefFilter` `Full` → `Blur` → `Skeleton` → `Dialogue` → `Full` and persists `refFilter` to `.novel/studio-state.json`.
2. `:filter skeleton` sets `RefFilterSkeleton`; `:filter invalid` sets an error status banner without changing the current filter.
3. Entering `:clean` does **not** alter the current `RefFilter` (sticky/manual).
4. `ApplyFocus(FocusState{RefFilter: RefFilterDialogue}, false)` updates a standalone `ViewReference` model's filter.
5. `Options{Filter: RefFilterBlur}` sets initial filter without overwriting `.novel/studio-state.json` on startup.

- [ ] **Step 2: Run test to verify it fails**

Run: `go test ./pkg/studio -run TestStudioRefFilterKeybindCommandAndPersistence`
Expected: FAIL (`Options` has no field `Filter`, `actionCycleRefFilter` undefined).

- [ ] **Step 3: Wire keymap, TUI model, render opts, and CLI flag**

1. `pkg/studio/keymap.go`:
   - Add `actionCycleRefFilter = "cycle_ref_filter"`.
   - In `rewriteActions()`, add:
     ```go
     {
         ID: actionCycleRefFilter, Category: catRewrite, Title: "Cycle Reference Prose Filter",
         Keywords: actionKeywords("filter lofi blur skeleton dialogue mask degrade rewrite"),
         Command: ":filter", ModalDefault: []string{"<leader> r f"}, ClassicDef: []string{},
     },
     ```
2. `pkg/studio/tui.go`:
   - Add `Filter RefFilter` to `Options`, `RefFilter RefFilter` and `RefFiltered []lofi.Result` to `ViewState`, and `lofiCache *lofi.Cache` to `Model`.
   - In `NewModel`: initialize `lofiCache: lofi.NewCache()`. Load persisted `RefFilter` from `.novel/studio-state.json` if `opts.Filter == ""` (ignoring invalid values -> `RefFilterFull`); if `opts.Filter != ""`, use `opts.Filter` without writing state on startup.
   - Add `actionCycleRefFilter` to `isRewriteAction` and `executeRewriteAction` -> `m.cycleRefFilter()`.
   - In `colonRewriteActionID`: map `"filter"` -> `actionCycleRefFilter`.
   - In `applyJumpQuery`: handle `:filter <arg>` (calls `m.setRefFilterFromQuery(arg)`).
   - Implement `cycleRefFilter()` and `setRefFilter(mode RefFilter, persist bool)` which update `m.state.RefFilter`, refresh reference mentions + `m.refreshRefFiltered()`, set a clear status banner, and persist `st.RefFilter` via `UpdateState` when `persist` is true.
   - In `refreshRefMentions()`: keep scanning mentions whenever `HasLayer(m.state.Layers, LayerEntities) || m.state.RefFilter.Active()` (and don't skip on `m.state.RefDiff` when `m.state.RefFilter.Active()`).
   - Add `refreshRefFiltered()` called from `refreshRefPaneState` and `setRefFilter`, populating `m.state.RefFiltered` via `m.lofiCache.TransformScene(...)` when `m.state.RefFilter.Active()`.
   - In `applyNoteAndOverlayFocus`: if `st.RefFilter != ""` and valid via `ParseRefFilter`, update `m.state.RefFilter`; include `st.RefFilter` in `focusFingerprint`.
3. `pkg/studio/render.go`:
   - In `refOptsFromState`: load mentions whenever `HasLayer(st.Layers, LayerEntities) || st.RefFilter.Active()`, and populate `Filter: st.RefFilter` and `Filtered: st.RefFiltered`.
4. `cmd/novel-tui/commands/studio.go`:
   - Add `studioFilter string` flag `--filter` (`full|blur|skeleton|dialogue`), validate via `studio.ParseRefFilter`, and pass `Filter: refFilter` into `studio.Options`.

- [ ] **Step 4: Run tests to verify they pass**

Run: `go test ./pkg/studio/... ./cmd/novel-tui/...`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add pkg/studio/keymap.go pkg/studio/render.go pkg/studio/tui.go pkg/studio/rewrite_test.go cmd/novel-tui/commands/studio.go
git commit -m "feat(studio): wire lo-fi reference filter keybinding, commands, CLI flag, and state sync"
```

---

### Task 5: Docs Update & Full Verification (`mise run check` + `--once` TUI Render)

**Files:**
- Modify: `docs/STUDIO.md`

- [ ] **Step 1: Document lo-fi reference filters in `docs/STUDIO.md`**

Add `<leader> r f`, `:filter [full|blur|skeleton|dialogue]`, and `--filter` to the Rewrite Mode / Reference Pane keybinding and CLI reference tables in `docs/STUDIO.md`.

- [ ] **Step 2: Run full project checks**

Run: `mise run check`
Expected: PASS (`golangci-lint`, `govulncheck`, unit tests, and pure-Go `racedetector test ./...` with `CGO_ENABLED=0` all green).

- [ ] **Step 3: Verify `--once` TUI renders at standard and wide sizes**

Run:
```bash
go run ./cmd/novel-tui reference --filter skeleton --once --width 120 --height 36 -p test-novel
go run ./cmd/novel-tui reference --filter blur --once --width 180 --height 44 -p test-novel
```
Expected: Clean bordered renders showing `[SKELETON]` / `[BLUR]` badges, preserved dialogue & Bible entity names, and muted placeholders without overflow or clipping.

- [ ] **Step 4: Commit docs**

```bash
git add docs/STUDIO.md
git commit -m "docs(studio): document lo-fi reference prose filters"
```
