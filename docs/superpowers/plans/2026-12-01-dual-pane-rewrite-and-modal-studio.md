# Dual-Pane Rewrite Mode & Strict Modal `novel studio` Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Build Dual-Pane Rewrite Mode (both in-view split in `ViewManuscript` and standalone multiplexer `novel studio reference`), full-scene & clean-sheet rewriting with live word-diffing and bridge context, and a strict modal interaction overhaul (`NORMAL`/`INSERT`/`REVIEW`/`COMMAND` + `Space` Which-Key + global `Ctrl+P` fuzzy Command Palette + full config-driven keybinds + `novel studio keys` migration tooling).

**Architecture:** All new capabilities are pure-Go (`CGO_ENABLED=0`) under `pkg/studio/` using Bubble Tea v2, Lip Gloss v2, and Bubbles v2 (`viewport`, `textarea`, `textinput`, `key`). A single `ActionSpec` registry drives Which-Key, the fuzzy Command Palette, `:` commands, and config keybinding overrides (`<leader>` expansion + `"classic"` preset + legacy aliasing). A single reusable Reference Pane component (`renderReferencePane` + `RefPaneState`) powers both the left half of split `ViewManuscript` and standalone `novel studio reference` synced via `.novel/studio-state.json`.

**Tech Stack:** Go 1.27 (`CGO_ENABLED=0`), `charm.land/bubbletea/v2`, `charm.land/lipgloss/v2`, `charm.land/bubbles/v2`, `github.com/spf13/cobra`, `mise run check` (`golangci-lint`, `govulncheck`, `go test`, `racedetector test ./...`).

**Design Spec:** [`docs/superpowers/specs/2026-12-01-dual-pane-rewrite-and-modal-studio-design.md`](../specs/2026-12-01-dual-pane-rewrite-and-modal-studio-design.md)

---

## File Structure & Responsibilities

| File | Action | Single Responsibility |
| :--- | :--- | :--- |
| `pkg/core/types.go` | Modify | Add `KeymapPreset string` to `StudioConfig`. |
| `pkg/storage/config.go` | Modify | Merge `KeymapPreset` and preserve explicit empty-slice (`[]`) unbinds in `MergeStudioConfig`. |
| `pkg/studio/state.go` | Modify | Add `ViewReference` (`reference`/`ref`/`compare`) to `ViewMode` & `ParseViewMode`. |
| `pkg/studio/diff.go` | Create | Pure-Go bounded LCS word diff (`DiffWords`) and local-window Jaccard paragraph alignment (`AlignParagraph`). |
| `pkg/studio/diff_test.go` | Create | Unit tests for `DiffWords` and `AlignParagraph`. |
| `pkg/studio/rewrite.go` | Create | `BaselineRef`, lazy cached baseline resolution (`auto`, `pre-edit`, pinned snapshot), New-Scene Bridge Context, `LoadChapterDarlings`, and `renderReferencePane`. |
| `pkg/studio/rewrite_test.go` | Create | Unit tests for baseline resolution, bridge context, darlings loading, and Reference Pane rendering. |
| `pkg/studio/whichkey.go` | Create | `StudioMode`, unified `ActionSpec` registry, `<leader>` expansion, Which-Key trie & bar renderer, fuzzy Command Palette (`Ctrl+P`), `:` command parser, legacy aliasing, retired-key hints, and `MigrateConfigFile`. |
| `pkg/studio/whichkey_test.go` | Create | Unit tests for modal transitions, Which-Key, Command Palette, `<leader>` expansion, `"classic"` preset, retired-key hints, and config migration. |
| `pkg/studio/keymap.go` | Modify | Rebuild around `KeymapPreset` (`modal`/`classic`), `<leader>` expansion, action-ID alias resolution, and `DefaultKeybindingsForPreset`. |
| `pkg/studio/editor.go` | Modify | Add `EditScene` & `EditSceneClean`, pause-without-discarding (`Esc` → `NORMAL`), dirty guards, empty clean-sheet guard, `SaveChapterVersion`, and `archiveActiveParagraphDarling`. |
| `pkg/studio/render.go` | Modify | Split 50/50 `ViewManuscript` with width-driven ultrawide outer margin, `ViewReference` rendering, Mode Pill, Which-Key bar, Command Palette overlay, upgraded `?` cheatsheet, and one-time tip. |
| `pkg/studio/tui.go` | Modify | Strict modal `handleKey`, global `Ctrl+P`, Left/Right pane focus (`Ctrl+H`/`Ctrl+L`), `refViewport` sync, `ViewReference` Follow tracking, and `Options` (`Compare`, `Diff`, `KeymapPreset`). |
| `pkg/studio/mouse.go` | Modify | Left/Right pane click focus, Reference tab clicks, Command Palette clicks/wheel, and independent left/right wheel scrolling. |
| `pkg/studio/layouts.go` | Modify | Add `PresetRewrite = "rewrite"` (Agent + Reference + Manuscript) for `tmux`, `zellij`, and `herdr`. |
| `cmd/novel/commands/studio.go` | Modify | Add `reference` view, `--compare`, `--diff`, `--keymap`, `--preset rewrite`, and `novel studio keys [list\|export\|migrate]`. |
| `pkg/studio/studio_test.go` | Modify | Update tests for strict modal defaults + add dual-pane, full-scene rewrite, Command Palette, and `ViewReference` Follow tests. |
| `docs/STUDIO.md` | Modify | Document modal scheme, Which-Key, Command Palette, `novel studio keys`, Dual-Pane Rewrite, and `novel studio reference`. |

---

### Task 1: Config Schema (`KeymapPreset`, Empty Unbind) & `ViewReference`

**Files:**
- Modify: `pkg/core/types.go:216-222`
- Modify: `pkg/storage/config.go:389-413`
- Modify: `pkg/studio/state.go:18-76`
- Test: `pkg/storage/config_test.go`, `pkg/studio/state_test.go`

- [ ] **Step 1: Write failing tests for `KeymapPreset` merge, empty-slice unbind, and `ParseViewMode("reference")`**

Create `pkg/studio/state_test.go`:
```go
package studio

import "testing"

func TestParseViewModeReference(t *testing.T) {
	t.Parallel()
	for _, raw := range []string{"reference", "ref", "compare", "REFERENCE"} {
		got, err := ParseViewMode(raw)
		if err != nil {
			t.Fatalf("ParseViewMode(%q) unexpected error: %v", raw, err)
		}
		if got != ViewReference {
			t.Fatalf("ParseViewMode(%q) = %q, want %q", raw, got, ViewReference)
		}
	}
}
```

Add to `pkg/storage/config_test.go` (append at end of file):
```go
func TestMergeStudioConfigPresetAndEmptyUnbind(t *testing.T) {
	t.Parallel()
	base := core.StudioConfig{
		KeymapPreset: "modal",
		Keybindings: map[string][]string{
			"toggle_split": {"<leader> r s"},
			"quit":         {"q"},
		},
	}
	high := core.StudioConfig{
		KeymapPreset: "classic",
		Keybindings: map[string][]string{
			"toggle_split": {}, // explicit unbind must override base
		},
	}
	got := MergeStudioConfig(high, base)
	if got.KeymapPreset != "classic" {
		t.Fatalf("KeymapPreset = %q, want classic", got.KeymapPreset)
	}
	unbind, exists := got.Keybindings["toggle_split"]
	if !exists || len(unbind) != 0 {
		t.Fatalf("toggle_split = %#v (exists=%v), want explicit empty slice", unbind, exists)
	}
	if len(got.Keybindings["quit"]) != 1 || got.Keybindings["quit"][0] != "q" {
		t.Fatalf("quit = %#v, want [q]", got.Keybindings["quit"])
	}
}
```

- [ ] **Step 2: Run tests to verify they fail**

Run: `go test ./pkg/studio -run TestParseViewModeReference -v && go test ./pkg/storage -run TestMergeStudioConfigPresetAndEmptyUnbind -v`
Expected: FAIL (`ViewReference` undefined, `KeymapPreset` field undefined).

- [ ] **Step 3: Implement `KeymapPreset`, explicit empty-slice unbind merge, and `ViewReference`**

In `pkg/core/types.go`, update `StudioConfig`:
```go
// StudioConfig stores terminal UI defaults and customizable action-to-key bindings.
type StudioConfig struct {
	ColumnWidth  string              `json:"columnWidth,omitempty"`
	KeymapPreset string              `json:"keymapPreset,omitempty"`
	Keybindings  map[string][]string `json:"keybindings,omitempty"`
	Theme        StudioThemeConfig   `json:"theme,omitzero"`
}
```

In `pkg/storage/config.go`, update `MergeStudioConfig`:
```go
// MergeStudioConfig overlays high-precedence StudioConfig fields and keybindings onto base defaults.
func MergeStudioConfig(high, base core.StudioConfig) core.StudioConfig {
	out := base
	if v := strings.TrimSpace(high.ColumnWidth); v != "" {
		out.ColumnWidth = v
	}
	if v := strings.TrimSpace(high.KeymapPreset); v != "" {
		out.KeymapPreset = v
	}
	out.Theme = mergeStudioThemeConfig(high.Theme, base.Theme)
	if len(base.Keybindings) > 0 || len(high.Keybindings) > 0 {
		merged := make(map[string][]string, len(base.Keybindings)+len(high.Keybindings))
		for k, keys := range base.Keybindings {
			if keys == nil {
				merged[k] = []string{}
			} else {
				merged[k] = slices.Clone(keys)
			}
		}
		for k, keys := range high.Keybindings {
			name := strings.TrimSpace(k)
			if name == "" {
				continue
			}
			if keys == nil {
				merged[name] = []string{}
			} else {
				merged[name] = slices.Clone(keys)
			}
		}
		if len(merged) > 0 {
			out.Keybindings = merged
		}
	}
	return out
}
```

In `pkg/studio/state.go`, add `ViewReference`:
```go
const (
	ViewManuscript ViewMode = "manuscript"
	ViewBible      ViewMode = "bible"
	ViewOutline    ViewMode = "outline"
	ViewStats      ViewMode = "stats"
	ViewSearch     ViewMode = "search"
	ViewReference  ViewMode = "reference"
)
```
And in `ParseViewMode`:
```go
	case string(ViewReference), "ref", "compare":
		return ViewReference, nil
	default:
		return "", fmt.Errorf(
			"studio: unknown view %q (want manuscript|bible|outline|stats|search|reference)",
			s,
		)
```
Update any exhaustive `switch` on `ViewMode` in `pkg/studio/` (`render.go`, `editor.go`, `tui.go`) to include `case ViewReference:` so compilation succeeds immediately.

- [ ] **Step 4: Run tests to verify pass**

Run: `go test ./pkg/core ./pkg/storage ./pkg/studio -run "TestParseViewModeReference|TestMergeStudioConfigPresetAndEmptyUnbind" -v`
Expected: PASS

- [ ] **Step 5: Commit**

```bash
git add pkg/core/types.go pkg/storage/config.go pkg/storage/config_test.go pkg/studio/state.go pkg/studio/state_test.go pkg/studio/render.go pkg/studio/editor.go pkg/studio/tui.go
git commit -m "feat(studio): add ViewReference mode and KeymapPreset config schema"
```

---

### Task 2: Pure-Go Word Diff & Semantic Paragraph Alignment

**Files:**
- Create: `pkg/studio/diff.go`
- Create: `pkg/studio/diff_test.go`

- [ ] **Step 1: Write failing tests in `pkg/studio/diff_test.go`**

```go
package studio

import "testing"

func TestDiffWordsBasicAndMetrics(t *testing.T) {
	t.Parallel()
	base := "The old lantern flickered in the damp cellar."
	live := "The brass lantern flickered in the cold stone cellar."

	res := DiffWords(base, live)
	if res.BaselineWords != 8 {
		t.Fatalf("BaselineWords = %d, want 8", res.BaselineWords)
	}
	if res.LiveWords != 9 {
		t.Fatalf("LiveWords = %d, want 9", res.LiveWords)
	}
	if res.WordDelta != 1 {
		t.Fatalf("WordDelta = %d, want 1", res.WordDelta)
	}
	if res.ChangedPct <= 0 || res.ChangedPct >= 100 {
		t.Fatalf("ChangedPct = %d, want between 1 and 99", res.ChangedPct)
	}

	var keptWords, removedWords []string
	for _, tok := range res.Tokens {
		if !tok.IsWord {
			continue
		}
		if tok.Kind == DiffKept {
			keptWords = append(keptWords, tok.Text)
		} else {
			removedWords = append(removedWords, tok.Text)
		}
	}
	if len(removedWords) != 2 || removedWords[0] != "old" || removedWords[1] != "damp" {
		t.Fatalf("removedWords = %v, want [old damp]", removedWords)
	}
	if len(keptWords) != 6 {
		t.Fatalf("keptWords = %v (len %d), want 6 kept words", keptWords, len(keptWords))
	}
}

func TestDiffWordsIdenticalAndEmpty(t *testing.T) {
	t.Parallel()
	same := DiffWords("Hello world.", "Hello world.")
	if same.ChangedPct != 0 || same.WordDelta != 0 {
		t.Fatalf("identical diff = %+v, want 0%% changed and 0 delta", same)
	}
	empty := DiffWords("Old text here.", "")
	if empty.ChangedPct != 100 || empty.LiveWords != 0 || empty.BaselineWords != 3 {
		t.Fatalf("empty live diff = %+v, want 100%% changed", empty)
	}
}

func TestAlignParagraphSemanticAndFallback(t *testing.T) {
	t.Parallel()
	base := []string{
		"Mara opened the rusted iron gate at dusk.",
		"Rain hammered the cobblestones across the courtyard.",
		"She checked the wax seal on the forged letter.",
		"Footsteps echoed from the bell tower above.",
	}

	// Live paragraph 2 moved/split from baseline paragraph 2 ("forged letter"):
	idx := AlignParagraph(base, "Carefully, she inspected the broken wax seal on the forged letter.", 1, 6)
	if idx != 2 {
		t.Fatalf("AlignParagraph semantic = %d, want 2", idx)
	}

	// Completely rewritten paragraph with zero overlap falls back proportionally:
	fb := AlignParagraph(base, "Neon static buzzed inside an empty elevator.", 3, 4)
	if fb != 3 {
		t.Fatalf("AlignParagraph fallback = %d, want 3", fb)
	}
}
```

- [ ] **Step 2: Run tests to verify they fail**

Run: `go test ./pkg/studio -run "TestDiffWords|TestAlignParagraph" -v`
Expected: FAIL (`DiffWords` and `AlignParagraph` undefined).

- [ ] **Step 3: Implement `pkg/studio/diff.go`**

```go
package studio

import (
	"math"
	"strings"
	"unicode"
)

// DiffKind classifies whether a baseline token survived into the live draft.
type DiffKind int

const (
	DiffKept DiffKind = iota
	DiffRemoved
)

const (
	diffMaxLCSTokens    = 600
	alignWindowRadius   = 4
	alignMinJaccard     = 0.18
	alignMinWordRunes   = 3
	diffPctScale        = 100.0
	diffFullChangedPct  = 100
)

// DiffToken is a single word or non-word separator run from the baseline prose.
type DiffToken struct {
	Text   string
	IsWord bool
	Kind   DiffKind
}

// DiffResult captures word-level baseline survival tokens and rewrite metrics.
type DiffResult struct {
	Tokens        []DiffToken
	BaselineWords int
	LiveWords     int
	WordDelta     int
	ChangedPct    int
}

// DiffWords compares baselinePlain against livePlain using a pure-Go LCS word diff.
// Returned Tokens reconstruct baselinePlain with each word marked DiffKept or DiffRemoved.
func DiffWords(baselinePlain, livePlain string) DiffResult {
	baseTokens := tokenizeProse(baselinePlain)
	liveTokens := tokenizeProse(livePlain)

	baseWordIdx, baseNorm := extractNormalizedWords(baseTokens)
	_, liveNorm := extractNormalizedWords(liveTokens)

	keptFlags := computeKeptWordFlags(baseNorm, liveNorm)
	keptCount := 0
	for i, tokIdx := range baseWordIdx {
		if keptFlags[i] {
			baseTokens[tokIdx].Kind = DiffKept
			keptCount++
		} else {
			baseTokens[tokIdx].Kind = DiffRemoved
		}
	}
	markSeparatorDiffKinds(baseTokens)

	baseW := len(baseNorm)
	liveW := len(liveNorm)
	changedPct := computeChangedPercent(baseW, liveW, keptCount)
	return DiffResult{
		Tokens:        baseTokens,
		BaselineWords: baseW,
		LiveWords:     liveW,
		WordDelta:     liveW - baseW,
		ChangedPct:    changedPct,
	}
}

func tokenizeProse(s string) []DiffToken {
	if s == "" {
		return nil
	}
	var out []DiffToken
	runes := []rune(s)
	start := 0
	inWord := isWordRune(runes[0])
	for i := 1; i < len(runes); i++ {
		w := isWordRune(runes[i])
		if w != inWord {
			out = append(out, DiffToken{Text: string(runes[start:i]), IsWord: inWord, Kind: DiffKept})
			start = i
			inWord = w
		}
	}
	out = append(out, DiffToken{Text: string(runes[start:]), IsWord: inWord, Kind: DiffKept})
	return out
}

func isWordRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r) || r == '\'' || r == '’' || r == '-'
}

func extractNormalizedWords(tokens []DiffToken) ([]int, []string) {
	var indices []int
	var words []string
	for i, tok := range tokens {
		if !tok.IsWord {
			continue
		}
		norm := normalizeDiffWord(tok.Text)
		if norm == "" {
			continue
		}
		indices = append(indices, i)
		words = append(words, norm)
	}
	return indices, words
}

func normalizeDiffWord(raw string) string {
	trimmed := strings.Trim(raw, "'’-")
	return strings.ToLower(strings.ReplaceAll(trimmed, "’", "'"))
}

func computeKeptWordFlags(base, live []string) []bool {
	kept := make([]bool, len(base))
	if len(base) == 0 || len(live) == 0 {
		return kept
	}
	// Strip common prefix and suffix to keep DP matrix tiny on large scenes.
	prefix := 0
	for prefix < len(base) && prefix < len(live) && base[prefix] == live[prefix] {
		kept[prefix] = true
		prefix++
	}
	suffix := 0
	for suffix < len(base)-prefix && suffix < len(live)-prefix &&
		base[len(base)-1-suffix] == live[len(live)-1-suffix] {
		kept[len(base)-1-suffix] = true
		suffix++
	}
	bMid := base[prefix : len(base)-suffix]
	lMid := live[prefix : len(live)-suffix]
	if len(bMid) == 0 || len(lMid) == 0 {
		return kept
	}
	if len(bMid) <= diffMaxLCSTokens && len(lMid) <= diffMaxLCSTokens {
		midKept := lcsKeptFlags(bMid, lMid)
		for i, ok := range midKept {
			if ok {
				kept[prefix+i] = true
			}
		}
		return kept
	}
	// Bounded bag-of-words fallback for huge scenes (>600 differing words).
	counts := make(map[string]int, len(lMid))
	for _, w := range lMid {
		counts[w]++
	}
	for i, w := range bMid {
		if counts[w] > 0 {
			counts[w]--
			kept[prefix+i] = true
		}
	}
	return kept
}

func lcsKeptFlags(a, b []string) []bool {
	n, m := len(a), len(b)
	cols := m + 1
	dp := make([]int, (n+1)*cols)
	for i := n - 1; i >= 0; i-- {
		for j := m - 1; j >= 0; j-- {
			if a[i] == b[j] {
				dp[i*cols+j] = dp[(i+1)*cols+j+1] + 1
			} else {
				dp[i*cols+j] = max(dp[(i+1)*cols+j], dp[i*cols+j+1])
			}
		}
	}
	kept := make([]bool, n)
	i, j := 0, 0
	for i < n && j < m {
		switch {
		case a[i] == b[j]:
			kept[i] = true
			i++
			j++
		case dp[(i+1)*cols+j] >= dp[i*cols+j+1]:
			i++
		default:
			j++
		}
	}
	return kept
}

func markSeparatorDiffKinds(tokens []DiffToken) {
	for i := range tokens {
		if tokens[i].IsWord {
			continue
		}
		prevRemoved := i > 0 && tokens[i-1].IsWord && tokens[i-1].Kind == DiffRemoved
		nextRemoved := i+1 < len(tokens) && tokens[i+1].IsWord && tokens[i+1].Kind == DiffRemoved
		if prevRemoved && nextRemoved {
			tokens[i].Kind = DiffRemoved
		} else {
			tokens[i].Kind = DiffKept
		}
	}
}

func computeChangedPercent(baseW, liveW, kept int) int {
	denom := max(baseW, liveW)
	if denom == 0 {
		return 0
	}
	changed := denom - kept
	if changed <= 0 {
		return 0
	}
	pct := int(math.Round(float64(changed) * diffPctScale / float64(denom)))
	return clampRange(pct, 0, diffFullChangedPct)
}

// AlignParagraph maps a live paragraph cursor onto the best-matching baseline paragraph index
// using local-window Jaccard word overlap with proportional-position fallback.
func AlignParagraph(baselineParas []string, livePara string, liveIdx, liveTotal int) int {
	if len(baselineParas) == 0 {
		return 0
	}
	prop := 0
	if liveTotal > 1 {
		prop = clampRange(liveIdx*(len(baselineParas)-1)/(liveTotal-1), 0, len(baselineParas)-1)
	}
	liveSet := significantWordSet(livePara)
	if len(liveSet) == 0 {
		return prop
	}
	lo := max(0, prop-alignWindowRadius)
	hi := min(len(baselineParas)-1, prop+alignWindowRadius)

	bestIdx := prop
	bestScore := 0.0
	for i := lo; i <= hi; i++ {
		score := jaccardScore(liveSet, significantWordSet(baselineParas[i]))
		if score > bestScore {
			bestScore = score
			bestIdx = i
		}
	}
	if bestScore >= alignMinJaccard {
		return bestIdx
	}
	return prop
}

func significantWordSet(s string) map[string]struct{} {
	tokens := tokenizeProse(s)
	out := make(map[string]struct{})
	for _, tok := range tokens {
		if !tok.IsWord {
			continue
		}
		w := normalizeDiffWord(tok.Text)
		if len([]rune(w)) < alignMinWordRunes {
			continue
		}
		out[w] = struct{}{}
	}
	return out
}

func jaccardScore(a, b map[string]struct{}) float64 {
	if len(a) == 0 || len(b) == 0 {
		return 0
	}
	inter := 0
	for k := range a {
		if _, ok := b[k]; ok {
			inter++
		}
	}
	union := len(a) + len(b) - inter
	if union == 0 {
		return 0
	}
	return float64(inter) / float64(union)
}
```

- [ ] **Step 4: Run tests to verify pass**

Run: `go test ./pkg/studio -run "TestDiffWords|TestAlignParagraph" -v`
Expected: PASS

- [ ] **Step 5: Commit**

```bash
git add pkg/studio/diff.go pkg/studio/diff_test.go
git commit -m "feat(studio): add pure-Go word diff and semantic paragraph alignment"
```

---

### Task 3: Reference Baseline Resolver, Bridge Context, Darlings Loader & Renderer

**Files:**
- Create: `pkg/studio/rewrite.go`
- Create: `pkg/studio/rewrite_test.go`

- [ ] **Step 1: Write failing tests in `pkg/studio/rewrite_test.go`**

```go
package studio

import (
	"strings"
	"testing"

	"github.com/darkliquid/novel/pkg/core"
	"github.com/darkliquid/novel/pkg/snapshot"
	"github.com/darkliquid/novel/pkg/storage"
)

func TestParseBaselineRef(t *testing.T) {
	t.Parallel()
	if got := ParseBaselineRef(""); got.Mode != BaselineAuto {
		t.Fatalf("empty ref = %+v, want auto", got)
	}
	if got := ParseBaselineRef("pre-edit"); got.Mode != BaselinePreEdit {
		t.Fatalf("pre-edit ref = %+v, want pre-edit", got)
	}
	if got := ParseBaselineRef("20261201-draft1"); got.Mode != BaselineSnapshot || got.SnapshotName != "20261201-draft1" {
		t.Fatalf("snapshot ref = %+v, want snapshot 20261201-draft1", got)
	}
}

func TestResolveBaselineAutoAndBridgeContext(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	proj, err := storage.InitProject(root, "Rewrite Book", "Ada", core.FormatNEOHTML)
	if err != nil {
		t.Fatalf("InitProject: %v", err)
	}
	chID := proj.Manifest.ChapterOrder[0]
	ch1Scenes := []core.Scene{
		{
			ID: chID + ":s1", ChapterID: chID, SceneInChap: 1,
			HTML: "<p>Draft one opening line.</p><p>Draft one ending line.</p>",
		},
	}
	if _, err := proj.SaveChapter(chID, ch1Scenes); err != nil {
		t.Fatalf("SaveChapter draft1: %v", err)
	}
	if _, err := snapshot.CreateSnapshot(proj, "draft1"); err != nil {
		t.Fatalf("CreateSnapshot: %v", err)
	}

	// Add a brand-new Scene 2 and Scene 3 in Draft 2 (Scene 2 doesn't exist in snapshot).
	draft2Scenes := []core.Scene{
		{
			ID: chID + ":s1", ChapterID: chID, SceneInChap: 1,
			HTML: "<p>Draft two opening line.</p><p>Draft two tail paragraph.</p>",
		},
		{
			ID: chID + ":s2", ChapterID: chID, SceneInChap: 2,
			HTML: "<p>Brand new bridging scene.</p>",
		},
		{
			ID: chID + ":s3", ChapterID: chID, SceneInChap: 3,
			HTML: "<p>Following scene first beat.</p>",
		},
	}
	if _, err := proj.SaveChapter(chID, draft2Scenes); err != nil {
		t.Fatalf("SaveChapter draft2: %v", err)
	}

	snap, err := BuildDataSnapshot(proj, false)
	if err != nil {
		t.Fatalf("BuildDataSnapshot: %v", err)
	}
	cache := make(map[string][]core.Scene)

	// Scene 1 resolves to Draft 1 snapshot.
	res1 := ResolveBaselineScene(proj, snap, ParseBaselineRef("auto"), 0, nil, cache)
	if res1.IsBridge || !strings.Contains(res1.Scene.PlainText, "Draft one opening line.") {
		t.Fatalf("Scene 1 baseline = %+v, want Draft 1 prose", res1)
	}

	// Scene 2 did not exist in Draft 1 -> renders Bridge Context from live Scene 1 tail + Scene 3 head.
	res2 := ResolveBaselineScene(proj, snap, ParseBaselineRef("auto"), 1, nil, cache)
	if !res2.IsBridge {
		t.Fatalf("Scene 2 baseline expected IsBridge=true, got %+v", res2)
	}
	if len(res2.Bridge.PrevParas) == 0 || !strings.Contains(res2.Bridge.PrevParas[len(res2.Bridge.PrevParas)-1], "Draft two tail paragraph.") {
		t.Fatalf("Bridge.PrevParas = %v, want Scene 1 tail", res2.Bridge.PrevParas)
	}
	if len(res2.Bridge.NextParas) == 0 || !strings.Contains(res2.Bridge.NextParas[0], "Following scene first beat.") {
		t.Fatalf("Bridge.NextParas = %v, want Scene 3 head", res2.Bridge.NextParas)
	}
}

func TestLoadChapterDarlings(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	proj, err := storage.InitProject(root, "Darlings Book", "Ada", core.FormatNEOHTML)
	if err != nil {
		t.Fatalf("InitProject: %v", err)
	}
	chID := proj.Manifest.ChapterOrder[0]
	if err := snapshot.RecordDarling(proj, chID, "Ch 1", "<p>Cut gem one.</p>", "Cut gem one."); err != nil {
		t.Fatalf("RecordDarling 1: %v", err)
	}
	if err := snapshot.RecordDarling(proj, "ch-other", "Ch 2", "<p>Other gem.</p>", "Other gem."); err != nil {
		t.Fatalf("RecordDarling 2: %v", err)
	}
	active, others := LoadChapterDarlings(proj, chID)
	if len(active) != 1 || active[0].Text != "Cut gem one." {
		t.Fatalf("active darlings = %+v, want 1 item", active)
	}
	if len(others) != 1 || others[0].Text != "Other gem." {
		t.Fatalf("other darlings = %+v, want 1 item", others)
	}
}
```

- [ ] **Step 2: Run tests to verify they fail**

Run: `go test ./pkg/studio -run "TestParseBaselineRef|TestResolveBaselineAutoAndBridgeContext|TestLoadChapterDarlings" -v`
Expected: FAIL (`ParseBaselineRef`, `ResolveBaselineScene`, `LoadChapterDarlings` undefined).

- [ ] **Step 3: Implement `pkg/studio/rewrite.go`**

Create `pkg/studio/rewrite.go` with:
- Types: `RefTab` (`RefTabProse`, `RefTabFeedback`, `RefTabContext`), `BaselineMode` (`BaselineAuto`, `BaselinePreEdit`, `BaselineSnapshot`), `BaselineRef`, `BridgeContext`, `ResolvedBaseline`.
- Constants: `minSplitWidth = 100`, `splitGutterWidth = 2`, `bridgeContextParas = 3`.
- `ParseBaselineRef(raw string) BaselineRef` and `FormatBaselineRef(ref BaselineRef) string`.
- `ResolveBaselineScene(proj *storage.Project, snap *DataSnapshot, ref BaselineRef, sceneIdx int, preEditCache map[string][]core.Scene, snapCache map[string][]core.Scene) ResolvedBaseline`:
  - `auto` calls `snapshot.ListSnapshots(proj)` (cached on `snap.Snapshots` when loaded) and selects `snap.Snapshots[0]`; falls back to `pre-edit` if none exist.
  - `snapshot` matches exact name, prefix, or kind against `snapshot.ListSnapshots(proj)`; falls back to `auto` with `Warning` if missing.
  - `pre-edit` checks `preEditCache[chID]`, then `snapshot.LatestChapterVersion(proj, chID)`, then current live chapter with `Unchanged: true`.
  - Reads snapshot chapter file `<snapDir>/<chID>.html` (or `.md`) via `storage.ParseChapterContent` and caches in `snapCache[cacheKey]`.
  - When chapter or `SceneInChap` is absent from baseline, populates `IsBridge: true` and `Bridge: BuildBridgeContext(snap, sceneIdx)`.
- `BuildBridgeContext(snap *DataSnapshot, sceneIdx int) BridgeContext`:
  - Takes up to `bridgeContextParas` (3) tail paragraphs from `snap.Scenes[sceneIdx-1]` (if `sceneIdx > 0`), and up to 3 head paragraphs from `snap.Scenes[sceneIdx+1]` (if `sceneIdx+1 < len(snap.Scenes)`), along with `PrevLabel`, `CurrentLabel`, and `NextLabel`.
- `LoadChapterDarlings(proj *storage.Project, chapterID string) ([]core.Darling, []core.Darling)`:
  - Reads `darlings.json` safely, partitions into matching `chapterID` (reverse chronological) and other chapters.
- `CycleBaselineRef(proj *storage.Project, current BaselineRef, dir int) BaselineRef`:
  - Cycles through `[latest snapshot, older snapshots..., pre-edit]` cleanly.
- `renderReferencePane(pal studioPalette, snap *DataSnapshot, st ViewState, res ResolvedBaseline, livePlain string, width, height int, focused bool) (string, int, int)`:
  - Renders the 3-tab Reference header (`1·Prose` · `2·Feedback` · `3·Context`), subheader with baseline pill + live word delta/change% + `[DIFF]`/`[SYNC]` badges, and body viewport with right-edge scrollbar (`attachViewportScrollbar`).
  - `1·Prose`: renders Bridge Context banner (`─── [ NEW SCENE HERE · Ch A.B ] ───`) when `res.IsBridge`, or baseline paragraphs (`¶1`, `¶2`, …) with optional inline `DiffWords` removed-word styling (`danger` + strikethrough).
  - `2·Feedback`: renders open comments/review tags for the current scene (chapter-level first, then ordered by `ParagraphIdx`) with `[human]`/`[ai]`/`[SLOW]`/`[CONFUSING]`/`[CLUNKY]` badges and `st.RefFeedbackIdx` highlight.
  - `3·Context`: renders active scene's `Sheet` (POV, Goal, Conflict, Turn, Change, Polarity, Summary) + chapter darlings from `LoadChapterDarlings`.

- [ ] **Step 4: Run tests to verify pass**

Run: `go test ./pkg/studio -run "TestParseBaselineRef|TestResolveBaselineAutoAndBridgeContext|TestLoadChapterDarlings" -v`
Expected: PASS

- [ ] **Step 5: Commit**

```bash
git add pkg/studio/rewrite.go pkg/studio/rewrite_test.go
git commit -m "feat(studio): add baseline resolver, bridge context, darlings loader, and reference pane renderer"
```

---

### Task 4: Unified Action Registry, Config-Driven Modal Keymap, Fuzzy Command Palette & Migration Engine

**Files:**
- Create: `pkg/studio/whichkey.go`
- Create: `pkg/studio/whichkey_test.go`
- Modify: `pkg/studio/keymap.go`

- [ ] **Step 1: Write failing tests in `pkg/studio/whichkey_test.go`**

```go
package studio

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/darkliquid/novel/pkg/core"
)

func TestModalKeymapLeaderExpansionAndPromotion(t *testing.T) {
	t.Parallel()
	// Remapping leader to "," rebinds the whole tree; promoting toggle_split to "D" works directly.
	km := NewKeyMapWithPreset(KeymapPresetModal, map[string][]string{
		"leader":       {","},
		"toggle_split": {"D"},
		"toggle_lint":  {}, // explicitly unbound
	})
	if km.LeaderKey != "," {
		t.Fatalf("LeaderKey = %q, want ,", km.LeaderKey)
	}
	if !km.MatchesDirect("toggle_split", "D") {
		t.Fatalf("expected D to directly match toggle_split")
	}
	if action, ok := km.MatchLeaderSequence([]string{",", "r", "w"}); !ok || action != "rewrite_scene" {
		t.Fatalf("sequence , r w -> (%q, %v), want (rewrite_scene, true)", action, ok)
	}
	if len(km.BindingsFor("toggle_lint")) != 0 {
		t.Fatalf("toggle_lint bindings = %v, want empty (unbound)", km.BindingsFor("toggle_lint"))
	}
}

func TestLegacyAliasAndRetiredKeyHint(t *testing.T) {
	t.Parallel()
	km := NewKeyMapWithPreset(KeymapPresetModal, map[string][]string{
		"edit": {"f9"}, // legacy action ID aliases to "insert"
	})
	if !km.MatchesDirect("insert", "f9") {
		t.Fatalf("legacy alias 'edit' did not map to 'insert'")
	}
	hint, ok := km.RetiredClassicHint("e")
	if !ok || !strings.Contains(hint, "l e") {
		t.Fatalf("RetiredClassicHint('e') = (%q, %v), want pointer to leader l e", hint, ok)
	}
	// When user explicitly binds "e" to an action, retired hint must be suppressed.
	kmCustom := NewKeyMapWithPreset(KeymapPresetModal, map[string][]string{
		"toggle_entities": {"e"},
	})
	if _, ok := kmCustom.RetiredClassicHint("e"); ok {
		t.Fatalf("expected RetiredClassicHint('e') to be suppressed when 'e' is bound")
	}
}

func TestFuzzyCommandPaletteMatching(t *testing.T) {
	t.Parallel()
	km := NewKeyMapWithPreset(KeymapPresetModal, nil)
	entries := BuildPaletteEntries(km, []string{"20261201-draft1"})
	matches := FuzzyMatchPalette(entries, "split")
	if len(matches) == 0 || matches[0].ActionID != "toggle_split" {
		t.Fatalf("FuzzyMatchPalette('split') = %+v, want toggle_split first", matches)
	}
	snapMatches := FuzzyMatchPalette(entries, "draft1")
	if len(snapMatches) == 0 || !strings.HasPrefix(snapMatches[0].ActionID, "compare:") {
		t.Fatalf("FuzzyMatchPalette('draft1') = %+v, want dynamic compare snapshot match", snapMatches)
	}
}

func TestMigrateConfigFileCreatesBackupAndRemapsAliases(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, ".novel.json")
	raw := `{"studio":{"keybindings":{"edit":["f9"],"jump":["ctrl+g"]}}}`
	if err := os.WriteFile(cfgPath, []byte(raw), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}

	rep, err := MigrateConfigFile(cfgPath, KeymapPresetModal, false)
	if err != nil {
		t.Fatalf("MigrateConfigFile: %v", err)
	}
	if len(rep.Renamed) != 2 {
		t.Fatalf("Renamed = %+v, want 2 remapped legacy IDs", rep.Renamed)
	}
	if _, err := os.Stat(cfgPath + ".bak"); err != nil {
		t.Fatalf("expected .bak backup file: %v", err)
	}
	migrated, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatalf("read migrated: %v", err)
	}
	if !strings.Contains(string(migrated), `"insert"`) || !strings.Contains(string(migrated), `"command"`) {
		t.Fatalf("migrated config missing canonical IDs:\n%s", string(migrated))
	}
	_ = core.StudioConfig{}
}
```

- [ ] **Step 2: Run tests to verify they fail**

Run: `go test ./pkg/studio -run "TestModalKeymapLeaderExpansionAndPromotion|TestLegacyAliasAndRetiredKeyHint|TestFuzzyCommandPaletteMatching|TestMigrateConfigFileCreatesBackupAndRemapsAliases" -v`
Expected: FAIL (`NewKeyMapWithPreset`, `BuildPaletteEntries`, `FuzzyMatchPalette`, `MigrateConfigFile` undefined).

- [ ] **Step 3: Implement `pkg/studio/whichkey.go` and update `pkg/studio/keymap.go`**

In `pkg/studio/keymap.go`:
- Define `KeymapPresetModal = "modal"` and `KeymapPresetClassic = "classic"`.
- Define `ActionSpec`:
  ```go
  type ActionSpec struct {
      ID           string
      Category     string
      Title        string
      Keywords     []string
      Command      string // e.g. ":split", ":rewrite"
      ModalDefault []string
      ClassicDef   []string
  }
  ```
- Define `LegacyActionAliases()` mapping `"edit" -> "insert"`, `"jump" -> "command"`, `"toggle_review" -> "enter_review"`, etc.
- Implement `DefaultKeybindings()` (returns `"modal"` defaults), `DefaultKeybindingsForPreset(preset string)`, `NewKeyMap(overrides map[string][]string)` (defaults to `"modal"`), and `NewKeyMapWithPreset(preset string, overrides map[string][]string)`.
- Expand `<leader>` tokens in every binding against the resolved `"leader"` binding (default `"space"`). Split bindings into single-key direct bindings vs. multi-token leader sequences, and build the dynamic Which-Key trie (`LeaderGroups`, `MatchLeaderSequence`, `LeaderHintsForPrefix`).
- Implement `RetiredClassicHint(keyStr string) (string, bool)` that looks up retired classic single keys (`e`, `a`, `c`, `t`, `l`, `w`, `f`, `T`, `E`, `J`, `1`–`5`, `z`) and returns a friendly pointer using the *actual* currently resolved shortcut (e.g., `Entities moved to Space l e (or Ctrl+P · :entities)`), returning `("", false)` if the user bound `keyStr` directly.

In `pkg/studio/whichkey.go`:
- Define `StudioMode` (`ModeNormal`, `ModeInsert`, `ModeReview`, `ModeCommand`) and `LeaderPhase` (`LeaderNone`, `LeaderRoot`, `LeaderGroup`).
- Define `PaletteEntry` and `BuildPaletteEntries(km studioKeyMap, snapshotNames []string) []PaletteEntry`:
  - Adds all `ActionSpec` entries with their live formatted shortcut string (`km.DisplayShortcut(id)`).
  - Adds dynamic theme entries (`theme:midnight`, `theme:catppuccin`, `theme:nord`, `theme:gruvbox`, `theme:tokyo-night`, `theme:rose-pine`).
  - Adds dynamic snapshot comparison entries (`compare:auto`, `compare:pre-edit`, plus `compare:<snapName>`).
- Implement pure-Go `FuzzyMatchPalette(entries []PaletteEntry, query string) []PaletteEntry` (subsequence scoring with word-boundary and contiguous bonuses).
- Implement `renderWhichKeyBar(pal studioPalette, km studioKeyMap, prefix []string, width int) string` and `renderCommandPalette(pal studioPalette, entries []PaletteEntry, selectedIdx int, inputView string, width, height int) string`.
- Implement `MigrationReport`, `MigrateStudioKeybindings(cfg core.StudioConfig, targetPreset string) (core.StudioConfig, MigrationReport)`, and `MigrateConfigFile(path, targetPreset string, dryRun bool) (MigrationReport, error)` using `storage.WriteFileAtomic` for both `<path>.bak` and `<path>`.

- [ ] **Step 4: Run tests to verify pass**

Run: `go test ./pkg/studio -run "TestModalKeymapLeaderExpansionAndPromotion|TestLegacyAliasAndRetiredKeyHint|TestFuzzyCommandPaletteMatching|TestMigrateConfigFileCreatesBackupAndRemapsAliases" -v`
Expected: PASS

- [ ] **Step 5: Commit**

```bash
git add pkg/studio/keymap.go pkg/studio/whichkey.go pkg/studio/whichkey_test.go
git commit -m "feat(studio): add unified action registry, modal keymap, fuzzy command palette, and config migrator"
```

---

### Task 5: Split Layout, Ultrawide Right Margin, Mode Pill, Which-Key & Command Palette Rendering

**Files:**
- Modify: `pkg/studio/render.go`
- Modify: `pkg/studio/rewrite.go`
- Test: `pkg/studio/rewrite_test.go`

- [ ] **Step 1: Write failing frame-render tests in `pkg/studio/rewrite_test.go`**

```go
func TestRenderSplitNarrowStandardAndUltrawide(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	proj, err := storage.InitProject(root, "Wide Book", "Ada", core.FormatNEOHTML)
	if err != nil {
		t.Fatalf("InitProject: %v", err)
	}
	chID := proj.Manifest.ChapterOrder[0]
	if _, err := proj.SaveChapter(chID, []core.Scene{{
		ID: chID + ":s1", ChapterID: chID, SceneInChap: 1,
		HTML: "<p>A vivid opening sentence in the dark alley.</p>",
	}}); err != nil {
		t.Fatalf("SaveChapter: %v", err)
	}
	if _, err := snapshot.CreateSnapshot(proj, "draft1"); err != nil {
		t.Fatalf("CreateSnapshot: %v", err)
	}
	snap, err := BuildDataSnapshot(proj, false)
	if err != nil {
		t.Fatalf("BuildDataSnapshot: %v", err)
	}

	// Narrow (<100): graceful fallback pill, single pane.
	stNarrow := ViewState{View: ViewManuscript, SplitOpen: true, Width: 80, Height: 28, Mode: ModeNormal}
	frameNarrow := RenderFrame(snap, stNarrow)
	if !strings.Contains(frameNarrow, "NORMAL") {
		t.Fatalf("expected NORMAL mode pill in narrow frame")
	}

	// Standard split (130): shows Reference pane tabs + Manuscript side-by-side.
	stStd := ViewState{View: ViewManuscript, SplitOpen: true, Width: 130, Height: 36, Mode: ModeNormal}
	frameStd := RenderFrame(snap, stStd)
	if !strings.Contains(frameStd, "1·Prose") || !strings.Contains(frameStd, "2·Feedback") {
		t.Fatalf("expected Reference Pane tabs in 130-col split frame")
	}

	// Standalone ViewReference (100): renders full-width Reference pane.
	stRef := ViewState{View: ViewReference, Width: 100, Height: 32, Mode: ModeNormal}
	frameRef := RenderFrame(snap, stRef)
	if !strings.Contains(frameRef, "1·Prose") || !strings.Contains(frameRef, "3·Context") {
		t.Fatalf("expected standalone ViewReference tabs")
	}
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `go test ./pkg/studio -run TestRenderSplitNarrowStandardAndUltrawide -v`
Expected: FAIL (`SplitOpen`, `Mode` fields missing on `ViewState` and split/reference rendering not wired).

- [ ] **Step 3: Extend `ViewState` and wire split, ultrawide right margin, `ViewReference`, Mode Pill, Which-Key bar, and Command Palette in `pkg/studio/render.go`**

Update `ViewState` in `pkg/studio/render.go`:
- Add `Mode StudioMode`, `KeymapPreset string`, `FocusPane PaneSide` (`PaneRight`, `PaneLeft`), `SplitOpen bool`, `RefTab RefTab`, `RefBaseline BaselineRef`, `RefDiff bool`, `RefAutoSync bool`, `RefScrollOffset int`, `RefManualScroll bool`, `RefFeedbackIdx int`, `RefResolved ResolvedBaseline`, `DraftPaused bool`, `EditorDirty bool`, `LeaderPrefix []string`, `PaletteOpen bool`, `PaletteQuery string`, `PaletteIdx int`, `PaletteView string`, `PaletteEntries []PaletteEntry`, `ShowOnboardingTip bool`.
- In `renderManuscript`:
  - When `st.SplitOpen && !st.ZenMode && width >= minSplitWidth`:
    - Compute `leftW := (width - splitGutterWidth) / 2` and `rightW := width - splitGutterWidth - leftW`.
    - Render left pane via `renderReferencePane(pal, snap, st, st.RefResolved, activeLivePlain(snap, st), leftW, innerHeight, st.FocusPane == PaneLeft)`.
    - Render right pane bounded by `rightW` using width-driven outer margin calculation (`rightColW := min(colWidth, rightW)` — if `rightW - rightColW >= minSideTagMargin + proseGutterWidth` or `rightW >= colWidth + minSideTagMargin + proseGutterWidth` on ultrawide screens, keep right-pane outer margin annotations enabled!).
    - Join left + gutter + right with `lipgloss.JoinHorizontal(lipgloss.Top, leftPane, gutter, rightPane)`.
  - When `st.SplitOpen && width < minSplitWidth`: render normal single pane with compact `[split paused: <100c]` pill.
- In `RenderFrame`:
  - Route `case ViewReference:` to `renderReferencePane(pal, snap, st, st.RefResolved, activeLivePlain(snap, st), width, innerHeight, true)`.
  - If `st.PaletteOpen`, overlay the centered Command Palette card cleanly over the rendered body.
  - In `renderFooterBar`: prepend the colored `Mode` pill (`NORMAL` / `INSERT` / `REVIEW` / `COMMAND`), render the live Which-Key bar above the footer when `len(st.LeaderPrefix) > 0`, and render the dismissible onboarding tip when `st.ShowOnboardingTip` is true (never in `--once`).
  - Update `renderFullHelp` to group keys cleanly by Mode + `Space` Leader tree + compact *"Moved from Classic"* quick-reference.

- [ ] **Step 4: Run tests to verify pass**

Run: `go test ./pkg/studio -run TestRenderSplitNarrowStandardAndUltrawide -v`
Expected: PASS

- [ ] **Step 5: Commit**

```bash
git add pkg/studio/render.go pkg/studio/rewrite.go pkg/studio/rewrite_test.go
git commit -m "feat(studio): render dual-pane split, ultrawide margin, mode pill, which-key, and command palette"
```

---

### Task 6: Full-Scene & Clean-Sheet Editing, Pause-Without-Discarding & Darlings Archival

**Files:**
- Modify: `pkg/studio/editor.go`
- Test: `pkg/studio/rewrite_test.go`

- [ ] **Step 1: Write failing tests for full-scene rewrite, clean-sheet empty guard, `Esc` pause/resume, `SaveChapterVersion`, and darlings archival**

Add to `pkg/studio/rewrite_test.go`:
```go
func TestFullSceneRewriteSavePauseAndDarling(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	proj, err := storage.InitProject(root, "Scene Rewrite", "Ada", core.FormatNEOHTML)
	if err != nil {
		t.Fatalf("InitProject: %v", err)
	}
	chID := proj.Manifest.ChapterOrder[0]
	if _, err := proj.SaveChapter(chID, []core.Scene{{
		ID: chID + ":s1", ChapterID: chID, SceneInChap: 1,
		HTML: "<p>First old paragraph.</p><p>Second old paragraph.</p>",
	}}); err != nil {
		t.Fatalf("SaveChapter: %v", err)
	}
	snap, err := BuildDataSnapshot(proj, false)
	if err != nil {
		t.Fatalf("BuildDataSnapshot: %v", err)
	}
	m := NewModel(snap, Options{View: ViewManuscript, Width: 130, Height: 36})

	// Stash active paragraph to darlings.json.
	m.archiveActiveParagraphDarling()
	activeDarlings, _ := LoadChapterDarlings(proj, chID)
	if len(activeDarlings) != 1 || activeDarlings[0].Text != "First old paragraph." {
		t.Fatalf("darlings after archive = %+v", activeDarlings)
	}

	// Start clean-sheet rewrite -> empty save must be blocked.
	m.beginSceneRewrite(true)
	if m.state.EditMode != EditSceneClean || !m.state.SplitOpen || m.state.Mode != ModeInsert {
		t.Fatalf("clean-sheet state = edit:%v split:%v mode:%v", m.state.EditMode, m.state.SplitOpen, m.state.Mode)
	}
	if m.commitSceneRewrite() {
		t.Fatalf("expected empty clean-sheet save to be refused")
	}

	// Type new prose, pause with Esc (ModeNormal, buffer stays open & dirty), then save.
	m.editor.SetValue("Brand new opening paragraph.\n\nSharp second paragraph.")
	m.state.EditorDirty = true
	m.pauseSceneRewrite()
	if m.state.Mode != ModeNormal || !m.state.DraftPaused || m.state.EditMode != EditSceneClean {
		t.Fatalf("paused state = mode:%v paused:%v edit:%v", m.state.Mode, m.state.DraftPaused, m.state.EditMode)
	}
	if !m.commitSceneRewrite() {
		t.Fatalf("expected non-empty rewrite save to succeed: %s", m.state.StatusBanner)
	}

	// Pre-edit chapter version must exist on disk for standalone reference panes.
	ver, err := snapshot.LatestChapterVersion(proj, chID)
	if err != nil || !strings.Contains(ver, "First old paragraph.") {
		t.Fatalf("LatestChapterVersion = %q (err=%v), want pre-edit prose", ver, err)
	}
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `go test ./pkg/studio -run TestFullSceneRewriteSavePauseAndDarling -v`
Expected: FAIL (`EditSceneClean`, `beginSceneRewrite`, `pauseSceneRewrite`, `commitSceneRewrite`, `archiveActiveParagraphDarling` undefined).

- [ ] **Step 3: Implement full-scene & clean-sheet editor lifecycle in `pkg/studio/editor.go`**

- Add `EditScene` and `EditSceneClean` to `EditKind`, and update `isManuscriptEditMode` plus helper `isSceneRewriteMode(k EditKind) bool`.
- Update `configureEditorSize` so when `m.state.SplitOpen && m.state.Width >= minSplitWidth`, the `textarea` width matches the right split pane cleanly.
- Implement `beginSceneRewrite(clean bool) tea.Cmd`:
  - Acquires chapter lease (`acquireEditLease(sv.ChapterID)`).
  - Captures `m.preEditCache[sv.ChapterID]` if not already captured for this session.
  - Opens Split automatically when `m.state.Width >= minSplitWidth`.
  - Sets `m.editor` value to full scene Markdown (paragraphs joined by `"\n\n"`) or `""` when `clean == true`.
  - Sets `m.editorOriginal`, `m.state.EditMode`, `m.state.Mode = ModeInsert`, `m.state.FocusPane = PaneRight`, `m.state.DraftPaused = false`, `m.state.EditorDirty = false`.
- Implement `pauseSceneRewrite()` (blurs `textarea`, sets `m.state.DraftPaused = true`, `m.state.Mode = ModeNormal`, keeps lease & buffer alive) and `resumeSceneRewrite() tea.Cmd` (focuses `textarea`, sets `m.state.DraftPaused = false`, `m.state.Mode = ModeInsert`, `m.state.FocusPane = PaneRight`).
- Implement `commitSceneRewrite() bool`:
  - Refuses empty `EditSceneClean` with status banner.
  - Calls `m.ensureSessionSnapshot(proj)` and `snapshot.SaveChapterVersion(proj, ch.ID, "studio-rewrite")`.
  - Parses paragraphs via `storage.ParseMarkdownParagraphs(m.editor.Value())`, updates `ch.Scenes[scenePos]`, calls `proj.SaveChapter`, `proj.RecalcWordCount`, and `attribution.RecordDiff(..., beforePlain, afterPlain, core.ModeHuman)`.
  - Releases lease, clears edit state (`EditNone`, `ModeNormal`, `DraftPaused = false`, `EditorDirty = false`), reloads snapshot, refreshes baseline diff, broadcasts `.novel/studio-state.json`.
- Implement `discardSceneRewrite()` (blurs editor, releases lease, resets edit state).
- Implement `archiveActiveParagraphDarling()` calling `snapshot.RecordDarling` and reloading snapshot/darlings.

- [ ] **Step 4: Run tests to verify pass**

Run: `go test ./pkg/studio -run TestFullSceneRewriteSavePauseAndDarling -v`
Expected: PASS

- [ ] **Step 5: Commit**

```bash
git add pkg/studio/editor.go pkg/studio/rewrite_test.go
git commit -m "feat(studio): add full-scene and clean-sheet rewrite modes with pause, version backup, and darlings"
```

---

### Task 7: Strict Modal Input Routing, Global `Ctrl+P`, Pane Focus, Mouse & Follow Sync

**Files:**
- Modify: `pkg/studio/tui.go`
- Modify: `pkg/studio/mouse.go`
- Modify: `pkg/studio/studio_test.go`

- [ ] **Step 1: Write failing integration tests in `pkg/studio/studio_test.go`**

Add tests verifying:
1. Global `Ctrl+P` opens Command Palette from `ModeNormal`, `ModeInsert` (while preserving unsaved `textarea` prose!), and `ModeReview`, and `Esc` restores the exact prior mode.
2. `Space r s` toggles Split; `Ctrl+H` focuses Left Reference Pane; `2` switches to `2·Feedback`; `d` toggles diff; `Ctrl+L` returns focus to Right pane.
3. Dirty full-scene draft blocks scene switch (`]`) and quit (`q`) until saved (`:w`) or discarded (`:q!`).
4. Standalone `ViewReference` follows `.novel/studio-state.json` scene & paragraph changes automatically and aligns `refViewport`.
5. `Options{KeymapPreset: KeymapPresetClassic}` preserves classic flat shortcuts (`e`, `1`–`5`, `E`).

- [ ] **Step 2: Run new tests to verify they fail**

Run: `go test ./pkg/studio -run "TestCommandPaletteFromAnyMode|TestModalLeaderSplitAndPaneFocus|TestStandaloneReferenceFollowSync|TestClassicPresetCompatibility" -v`
Expected: FAIL

- [ ] **Step 3: Wire strict modal routing, Command Palette, Left/Right focus, mouse routing, and `ViewReference` Follow sync**

- Extend `Options` in `pkg/studio/tui.go` with `Compare string`, `Diff bool`, `KeymapPreset string`, `Interactive bool`.
- Add `refViewport viewport.Model`, `paletteInput textinput.Model`, `palettePrevMode StudioMode`, `preEditCache map[string][]core.Scene`, `snapCache map[string][]core.Scene`, `confirmDiscard bool`, `confirmEscSingle bool` to `Model`.
- In `Model.handleKey`:
  1. **Command Palette active:** handle `Esc` (restore `palettePrevMode`), `Enter` (execute selected action/theme/snapshot), `↓`/`↑`/`Ctrl+J`/`Ctrl+K`/`Ctrl+N`/`Ctrl+P`, and forward typing to `paletteInput`.
  2. **Global `command_palette` match (`Ctrl+P`):** works from `ModeNormal`, `ModeInsert`, and `ModeReview` — saves `palettePrevMode`, populates `BuildPaletteEntries`, focuses `paletteInput`, opens palette without losing editor text!
  3. **Discard confirmation active:** `y` calls `discardSceneRewrite()`, any other key cancels confirmation.
  4. **`ModeInsert` active (`EditMode != EditNone && !DraftPaused`):** routes to `handleEditorKey` (where `Esc` pauses `EditScene`/`EditSceneClean` to `ModeNormal`, or cancels/confirms single-paragraph/form edits; `Ctrl+S` saves).
  5. **`ModeCommand` active (`PromptMode`, `jumpInput`, `searchInput`, `bibleFilterInput`):** routes to prompt/command bar (`:` executes `:split`, `:nosplit`, `:rewrite`, `:clean`, `:compare <ref>`, `:diff`, `:darling`, `:w`, `:q!`, plus all existing Quick-Jump targets).
  6. **Active `LeaderPrefix`:** resolves next key in Which-Key trie (`Space Space` → Command Palette, `Space r w` → `beginSceneRewrite(false)`, etc.); `Esc` or unmatched key clears `LeaderPrefix`.
  7. **`ModeReview`:** handles `s`/`u`/`y`/`c`/`r`/`x`/`n`/`p`/`j`/`k`/`Esc`.
  8. **`ModeNormal`:** handles tiny universal core (`j`/`k`, `Ctrl+D`/`Ctrl+U`, `0`/`$`, `g`/`G`, `]`/`[`, `}`/`{`, `)`/`(`, `Ctrl+H`/`Ctrl+L`, `i`, `o`/`O`, `v`, `Enter`, `:`, `/`, `Space`, `?`, `q`), Left-pane local keys (`1`/`2`/`3`, `d`, `y`, `r`) when `FocusPane == PaneLeft || View == ViewReference`, Bible/Outline/Stats local keys (`x`, `m`, `Backspace`), and finally `km.RetiredClassicHint(msg.String())` for friendly status-bar guidance.
- In `pkg/studio/mouse.go`:
  - Clicking left/right half of split Manuscript switches `FocusPane`; clicking Reference header tabs (`1·Prose` / `2·Feedback` / `3·Context`) switches `RefTab`; wheel over left half scrolls `refViewport` and sets `RefManualScroll = true`; clicking/wheeling over Command Palette selects/executes rows.
- In `Model.ApplyFocus` / `syncExternal`:
  - Keep `ViewReference` tracking `FocusState.SceneID` / `ParagraphIdx` from `.novel/studio-state.json` and calling `refreshReferencePane()`.
- Update existing `pkg/studio/studio_test.go` key sequences to match the new strict modal defaults (or test both modal and `"classic"` preset explicitly).

- [ ] **Step 4: Run full `pkg/studio` test suite**

Run: `go test ./pkg/studio -v`
Expected: PASS (all old + new tests green)

- [ ] **Step 5: Commit**

```bash
git add pkg/studio/tui.go pkg/studio/mouse.go pkg/studio/studio_test.go
git commit -m "feat(studio): wire strict modal routing, global command palette, pane focus, mouse, and reference follow sync"
```

---

### Task 8: CLI Flags, `novel studio keys` Subcommands & `rewrite` Multiplexer Layout

**Files:**
- Modify: `cmd/novel/commands/studio.go`
- Modify: `pkg/studio/layouts.go`
- Modify: `pkg/studio/studio_test.go` (or create `pkg/studio/layouts_test.go`)

- [ ] **Step 1: Write failing tests for `PresetRewrite` layouts (tmux, zellij, herdr)**

Create `pkg/studio/layouts_test.go`:
```go
package studio

import (
	"strings"
	"testing"
)

func TestGenerateRewriteLayoutAllMultiplexers(t *testing.T) {
	t.Parallel()
	for _, mux := range []string{"tmux", "zellij", "herdr"} {
		out, err := GenerateLayoutWithAgent(mux, PresetRewrite, "/tmp/demo-novel", "claude")
		if err != nil {
			t.Fatalf("GenerateLayoutWithAgent(%q, rewrite) err: %v", mux, err)
		}
		if !strings.Contains(out, "reference") || !strings.Contains(out, "manuscript") {
			t.Fatalf("%s rewrite layout missing reference/manuscript panes:\n%s", mux, out)
		}
	}
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `go test ./pkg/studio -run TestGenerateRewriteLayoutAllMultiplexers -v`
Expected: FAIL (`PresetRewrite` undefined).

- [ ] **Step 3: Implement `PresetRewrite` in `pkg/studio/layouts.go` and CLI flags + `novel studio keys` in `cmd/novel/commands/studio.go`**

In `pkg/studio/layouts.go`:
- Add `PresetRewrite = "rewrite"` constant and accept it in `GenerateLayoutWithAgent`.
- In `renderTmuxLayout`, `renderZellijLayout`, and `renderHerdrLayout`: when `preset == PresetRewrite`, arrange 3 vertical panes: **Agent** (left, ~32%), **`novel studio reference --compare auto`** (middle, ~34%), and **`novel studio manuscript`** (right, ~34%).

In `cmd/novel/commands/studio.go`:
- Update `studioCmd.Use` to `studio [manuscript|bible|outline|stats|search|reference]`.
- Add flags:
  - `--compare` (`studioCompare`, default `""`) — sets `opts.Compare` (and enables Split on `manuscript`).
  - `--diff` (`studioDiff`, default `false`) — sets `opts.Diff`.
  - `--keymap` (`studioKeymap`, default `""`) — overrides `opts.KeymapPreset` (`modal|classic`).
- Add `studioKeysCmd` (`novel studio keys`) with 3 subcommands:
  - `novel studio keys list` — loads merged config, builds resolved keymap, prints formatted table of action ID, active bindings, override marker, and Command Palette label.
  - `novel studio keys export [--preset modal|classic]` — prints clean JSON `{"studio":{"keymapPreset":"...","keybindings":{...}}}`.
  - `novel studio keys migrate [--project | --global] [--dry-run] [--preset modal|classic]` — resolves target config path (`storage.ProjectConfigPath` or `storage.UserConfigPath()`), runs `studio.MigrateConfigFile`, prints renamed IDs, collisions, and backup path.

- [ ] **Step 4: Run tests to verify pass**

Run: `go test ./pkg/studio ./cmd/novel/... -v`
Expected: PASS

- [ ] **Step 5: Commit**

```bash
git add pkg/studio/layouts.go pkg/studio/layouts_test.go cmd/novel/commands/studio.go
git commit -m "feat(cli,studio): add studio reference view, --compare/--diff/--keymap flags, studio keys CLI, and rewrite layout"
```

---

### Task 9: Documentation, `--once` Visual Checks & Full Verification Gate

**Files:**
- Modify: `docs/STUDIO.md`

- [ ] **Step 1: Update `docs/STUDIO.md`**

Document:
- Strict modal model (`NORMAL` / `INSERT` / `REVIEW` / `COMMAND`), `Space` Which-Key leader groups, global `Ctrl+P` fuzzy Command Palette, and unified `:` commands.
- Dual-Pane Rewrite Mode (`Space r s`, `Space r w` full-scene rewrite, `Space r c` clean-sheet rewrite, pause-without-discarding via `Esc`, word diff, semantic paragraph alignment, new-scene bridge context, curated `darlings.json`, ultrawide outer margin).
- Standalone multiplexer `novel studio reference` view and `--preset rewrite` layout for `herdr`, `tmux`, and `zellij`.
- Full `studio.keybindings` configurability (`<leader>` expansion, promotion/unbinding), `"keymapPreset": "classic"`, and `novel studio keys list|export|migrate`.

- [ ] **Step 2: Build binary and run `--once` visual verification across terminal sizes**

Run:
```bash
go build -o /tmp/novel-check ./cmd/novel
/tmp/novel-check studio manuscript --compare auto --once --width 80 --height 28 -p ./test-novel
/tmp/novel-check studio manuscript --compare auto --diff --once --width 130 --height 36 -p ./test-novel
/tmp/novel-check studio manuscript --compare auto --once --width 200 --height 40 -p ./test-novel
/tmp/novel-check studio reference --compare auto --diff --once --width 100 --height 32 -p ./test-novel
rm -f /tmp/novel-check
```
Expected: Clean frames at every width (graceful narrow fallback at 80 cols, balanced 50/50 split at 130 cols, ultrawide right-pane outer margin at 200 cols, standalone Reference pane at 100 cols).

- [ ] **Step 3: Run full project check gate (`mise run check`)**

Run: `mise run check`
Expected: `golangci-lint`, `govulncheck`, unit tests, and pure-Go `CGO_ENABLED=0` `racedetector test ./...` all PASS with zero warnings or failures.

- [ ] **Step 4: Commit documentation**

```bash
git add docs/STUDIO.md
git commit -m "docs(studio): document dual-pane rewrite mode, strict modal controls, command palette, and key migration"
```
