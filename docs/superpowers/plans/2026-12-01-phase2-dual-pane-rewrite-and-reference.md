# Phase 2: Dual-Pane Rewrite Mode & Standalone `novel studio reference` Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Prerequisite:** Phase 1 ([`2026-12-01-phase1-modal-studio-and-command-palette.md`](./2026-12-01-phase1-modal-studio-and-command-palette.md)) merged.

**Goal:** Ship PR 2 — add Dual-Pane Rewrite Mode inside `ViewManuscript` (with width-driven ultrawide right-pane outer margins) AND standalone multiplexer `novel studio reference` (`ViewReference`), backed by a shared Reference Pane (`1·Prose` with pure-Go word diff & New-Scene Bridge Context, `2·Feedback`, `3·Context` with Scene Sheet & `darlings.json`), Full-Scene & Clean-Sheet rewriting with `Esc` pause-without-discarding, and the `rewrite` multiplexer layout preset.

**Architecture:** Pure-Go (`CGO_ENABLED=0`) under `pkg/studio/`. All new rewrite actions register cleanly into Phase 1's `ActionSpec` registry (`Space r ...`, Command Palette `Ctrl+P`, and `:` commands) with zero `Alt+` chords. One shared `renderReferencePane` component + lazy baseline cache powers both in-view Split (`ViewManuscript`) and standalone `novel studio reference` synced over `.novel/studio-state.json` and `.novel/versions/`.

**Tech Stack:** Go 1.27 (`CGO_ENABLED=0`), `charm.land/bubbletea/v2`, `charm.land/lipgloss/v2`, `charm.land/bubbles/v2` (`viewport`, `textarea`), `github.com/spf13/cobra`, `mise run check`.

**Design Spec:** [`docs/superpowers/specs/2026-12-01-dual-pane-rewrite-and-modal-studio-design.md`](../specs/2026-12-01-dual-pane-rewrite-and-modal-studio-design.md) *(Sections 4–8)*

---

## Phase 2 File Map

| File | Action | Single Responsibility |
| :--- | :--- | :--- |
| `pkg/studio/state.go` | Modify | Add `ViewReference` (`reference`/`ref`/`compare`) to `ViewMode` & `ParseViewMode`. |
| `pkg/studio/state_test.go` | Create | Unit tests for `ParseViewMode("reference")`. |
| `pkg/studio/diff.go` | Create | Pure-Go bounded LCS word diff (`DiffWords`) and local-window Jaccard paragraph alignment (`AlignParagraph`). |
| `pkg/studio/diff_test.go` | Create | Unit tests for `DiffWords` and `AlignParagraph`. |
| `pkg/studio/rewrite.go` | Create | `BaselineRef`, lazy cached baseline resolution (`auto`, `pre-edit`, pinned snapshot), New-Scene Bridge Context (`BuildBridgeContext`), `LoadChapterDarlings`, `CycleBaselineRef`, and `renderReferencePane`. |
| `pkg/studio/rewrite_test.go` | Create | Unit tests for baseline resolution, bridge context, darlings loading, split/ultrawide rendering, and full-scene rewrite lifecycle. |
| `pkg/studio/keymap.go` | Modify | Register Phase 2 actions (`Space r s/w/c/d/y/b/k/1/2/3`, `Space v r`, `Space b w/x`, `focus_left`/`focus_right` `Ctrl+H`/`Ctrl+L`) in `CanonicalActions()`. |
| `pkg/studio/whichkey.go` | Modify | Add dynamic `Compare Snapshot: <name>` entries to `BuildPaletteEntries`. |
| `pkg/studio/editor.go` | Modify | Add `EditScene` & `EditSceneClean`, pause-without-discarding (`Esc` → `NORMAL` keeping buffer + lease), empty clean-sheet guard, `SaveChapterVersion`, and `archiveActiveParagraphDarling`. |
| `pkg/studio/render.go` | Modify | 50/50 split `ViewManuscript` (`>= 100c`, graceful `< 100c` fallback, width-driven ultrawide right-pane outer margin) and full-width `ViewReference`. |
| `pkg/studio/tui.go` | Modify | Wire `focus_left`/`focus_right`, `refViewport`, Left-pane local keys (`1`/`2`/`3`, `d`, `y`, `r`, `[`/`]`), `:` rewrite commands (`:split`, `:rewrite`, `:clean`, `:compare`, `:diff`, `:darling`, `:w`, `:q!`), dirty guards on scene switch/quit, and `ViewReference` Follow sync. |
| `pkg/studio/mouse.go` | Modify | Left/Right pane click focus, Reference tab clicks, and independent left/right wheel scrolling (pausing auto-sync on left wheel). |
| `pkg/studio/layouts.go` | Modify | Add `PresetRewrite = "rewrite"` (Agent + Reference + Manuscript) for `tmux`, `zellij`, and `herdr`. |
| `pkg/studio/layouts_test.go` | Create | Unit tests verifying `PresetRewrite` for `tmux`, `zellij`, and `herdr`. |
| `cmd/novel/commands/studio.go` | Modify | Accept `reference` view arg, add `--compare` and `--diff` flags, and expose `--preset rewrite`. |
| `docs/STUDIO.md` | Modify | Document Dual-Pane Rewrite, Bridge Context, Full-Scene/Clean-Sheet editing, `novel studio reference`, and `--preset rewrite`. |

---

### Task 1: `ViewReference` Mode & Pure-Go Word Diff / Semantic Paragraph Alignment

**Files:**
- Modify: `pkg/studio/state.go:18-76`
- Create: `pkg/studio/state_test.go`
- Create: `pkg/studio/diff.go`
- Create: `pkg/studio/diff_test.go`

- [ ] **Step 1: Write failing tests in `pkg/studio/state_test.go` and `pkg/studio/diff_test.go`**

Create `pkg/studio/state_test.go`:
```go
package studio

import "testing"

func TestParseViewModeReference(t *testing.T) {
	t.Parallel()
	for _, raw := range []string{"reference", "ref", "compare", "REFERENCE"} {
		got, err := ParseViewMode(raw)
		if err != nil {
			t.Fatalf("ParseViewMode(%q) err: %v", raw, err)
		}
		if got != ViewReference {
			t.Fatalf("ParseViewMode(%q) = %q, want %q", raw, got, ViewReference)
		}
	}
}
```

Create `pkg/studio/diff_test.go`:
```go
package studio

import "testing"

func TestDiffWordsBasicIdenticalAndEmpty(t *testing.T) {
	t.Parallel()
	base := "The old lantern flickered in the damp cellar."
	live := "The brass lantern flickered in the cold stone cellar."
	res := DiffWords(base, live)
	if res.BaselineWords != 8 || res.LiveWords != 9 || res.WordDelta != 1 {
		t.Fatalf("metrics = %+v, want 8->9 (+1)", res)
	}
	var removed []string
	for _, tok := range res.Tokens {
		if tok.IsWord && tok.Kind == DiffRemoved {
			removed = append(removed, tok.Text)
		}
	}
	if len(removed) != 2 || removed[0] != "old" || removed[1] != "damp" {
		t.Fatalf("removed = %v, want [old damp]", removed)
	}
	if same := DiffWords("Same line.", "Same line."); same.ChangedPct != 0 || same.WordDelta != 0 {
		t.Fatalf("identical = %+v, want 0%% changed", same)
	}
	if empty := DiffWords("Old line.", ""); empty.ChangedPct != 100 || empty.LiveWords != 0 {
		t.Fatalf("empty live = %+v, want 100%% changed", empty)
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
	if idx := AlignParagraph(base, "Carefully, she inspected the broken wax seal on the forged letter.", 1, 6); idx != 2 {
		t.Fatalf("semantic align = %d, want 2", idx)
	}
	if fb := AlignParagraph(base, "Neon static buzzed inside an empty elevator.", 3, 4); fb != 3 {
		t.Fatalf("fallback align = %d, want 3", fb)
	}
}
```

- [ ] **Step 2: Run tests to verify failure**

Run: `go test ./pkg/studio -run "TestParseViewModeReference|TestDiffWords|TestAlignParagraph" -v`
Expected: FAIL (`ViewReference`, `DiffWords`, `AlignParagraph` undefined).

- [ ] **Step 3: Implement `ViewReference` in `pkg/studio/state.go` and pure-Go `pkg/studio/diff.go`**

- Add `ViewReference ViewMode = "reference"` and `case string(ViewReference), "ref", "compare":` in `pkg/studio/state.go` (plus exhaustive switch stubs in `render.go`/`editor.go`/`tui.go`).
- Implement `pkg/studio/diff.go`:
  - `DiffKind` (`DiffKept`, `DiffRemoved`), `DiffToken`, `DiffResult`.
  - `DiffWords(baselinePlain, livePlain string) DiffResult` using prefix/suffix trimming + bounded LCS (`diffMaxLCSTokens = 600` with bag-of-words fallback for giant scenes), punctuation/whitespace preservation, word delta, and rounded `ChangedPct`.
  - `AlignParagraph(baselineParas []string, livePara string, liveIdx, liveTotal int) int` using normalized significant-word Jaccard similarity within `±4` of proportional index (`alignMinJaccard = 0.18`) with proportional fallback.

- [ ] **Step 4: Run tests to verify pass**

Run: `go test ./pkg/studio -run "TestParseViewModeReference|TestDiffWords|TestAlignParagraph" -v`
Expected: PASS

- [ ] **Step 5: Commit**

```bash
git add pkg/studio/state.go pkg/studio/state_test.go pkg/studio/diff.go pkg/studio/diff_test.go pkg/studio/render.go pkg/studio/editor.go pkg/studio/tui.go
git commit -m "feat(studio): add ViewReference mode, pure-Go word diff, and semantic paragraph alignment"
```

---

### Task 2: Baseline Resolver, Lazy Cache, New-Scene Bridge Context, Darlings Loader & Reference Pane Renderer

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

func TestParseBaselineRefAndAutoBridgeContext(t *testing.T) {
	t.Parallel()
	if got := ParseBaselineRef(""); got.Mode != BaselineAuto {
		t.Fatalf("empty ref = %+v, want auto", got)
	}
	if got := ParseBaselineRef("pre-edit"); got.Mode != BaselinePreEdit {
		t.Fatalf("pre-edit ref = %+v, want pre-edit", got)
	}

	root := t.TempDir()
	proj, err := storage.InitProject(root, "Rewrite Book", "Ada", core.FormatNEOHTML)
	if err != nil {
		t.Fatalf("InitProject: %v", err)
	}
	chID := proj.Manifest.ChapterOrder[0]
	if _, err := proj.SaveChapter(chID, []core.Scene{{
		ID: chID + ":s1", ChapterID: chID, SceneInChap: 1,
		HTML: "<p>Draft one opening.</p><p>Draft one closing.</p>",
	}}); err != nil {
		t.Fatalf("SaveChapter draft1: %v", err)
	}
	if _, err := snapshot.CreateSnapshot(proj, "draft1"); err != nil {
		t.Fatalf("CreateSnapshot: %v", err)
	}

	// Add brand-new bridging Scene 2 and Scene 3 in Draft 2.
	if _, err := proj.SaveChapter(chID, []core.Scene{
		{ID: chID + ":s1", ChapterID: chID, SceneInChap: 1, HTML: "<p>Draft two open.</p><p>Draft two tail beat.</p>"},
		{ID: chID + ":s2", ChapterID: chID, SceneInChap: 2, HTML: "<p>New bridge scene.</p>"},
		{ID: chID + ":s3", ChapterID: chID, SceneInChap: 3, HTML: "<p>Next scene opening beat.</p>"},
	}); err != nil {
		t.Fatalf("SaveChapter draft2: %v", err)
	}

	snap, err := BuildDataSnapshot(proj, false)
	if err != nil {
		t.Fatalf("BuildDataSnapshot: %v", err)
	}
	cache := make(map[string][]core.Scene)

	res1 := ResolveBaselineScene(proj, snap, ParseBaselineRef("auto"), 0, nil, cache)
	if res1.IsBridge || !strings.Contains(res1.Scene.PlainText, "Draft one opening.") {
		t.Fatalf("Scene 1 baseline = %+v, want Draft 1 prose", res1)
	}

	res2 := ResolveBaselineScene(proj, snap, ParseBaselineRef("auto"), 1, nil, cache)
	if !res2.IsBridge {
		t.Fatalf("Scene 2 expected IsBridge=true, got %+v", res2)
	}
	if len(res2.Bridge.PrevParas) == 0 || !strings.Contains(res2.Bridge.PrevParas[len(res2.Bridge.PrevParas)-1], "Draft two tail beat.") {
		t.Fatalf("Bridge.PrevParas = %v, want Scene 1 tail", res2.Bridge.PrevParas)
	}
	if len(res2.Bridge.NextParas) == 0 || !strings.Contains(res2.Bridge.NextParas[0], "Next scene opening beat.") {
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
	if err := snapshot.RecordDarling(proj, chID, "Ch 1", "<p>Cut gem.</p>", "Cut gem."); err != nil {
		t.Fatalf("RecordDarling: %v", err)
	}
	active, others := LoadChapterDarlings(proj, chID)
	if len(active) != 1 || active[0].Text != "Cut gem." || len(others) != 0 {
		t.Fatalf("darlings = active:%+v others:%+v", active, others)
	}
}
```

- [ ] **Step 2: Run tests to verify failure**

Run: `go test ./pkg/studio -run "TestParseBaselineRefAndAutoBridgeContext|TestLoadChapterDarlings" -v`
Expected: FAIL

- [ ] **Step 3: Implement `pkg/studio/rewrite.go`**

Implement:
- `RefTab` (`RefTabProse`, `RefTabFeedback`, `RefTabContext`), `PaneSide` (`PaneRight`, `PaneLeft`), `BaselineMode` (`BaselineAuto`, `BaselinePreEdit`, `BaselineSnapshot`), `BaselineRef`, `BridgeContext`, `ResolvedBaseline`.
- `ParseBaselineRef`, `FormatBaselineRef`, `CycleBaselineRef`.
- `ResolveBaselineScene(proj, snap, ref, sceneIdx, preEditCache, snapCache)`:
  - `auto` → newest snapshot in `snapshots/` (fallback `pre-edit` if none).
  - `pre-edit` → `preEditCache[chID]` → `snapshot.LatestChapterVersion(proj, chID)` (`.novel/versions/<chID>/`) → live chapter with `Unchanged: true`.
  - Pinned snapshot exact/prefix/kind match + graceful fallback to `auto` with `Warning` if missing.
  - Lazy parsed-chapter cache keyed by `(baselineKey, chapterID)`.
  - Missing scene/chapter triggers `IsBridge: true` + `BuildBridgeContext(snap, sceneIdx)` (up to 3 tail paragraphs of `snap.Scenes[sceneIdx-1]` + `─── [ NEW SCENE HERE · Ch A.B ] ───` + up to 3 head paragraphs of `snap.Scenes[sceneIdx+1]`, crossing chapter boundaries seamlessly).
- `LoadChapterDarlings(proj, chapterID)`.
- `renderReferencePane(pal, snap, st, res, livePlain, width, height, focused)`: renders 3-tab header (`1·Prose` · `2·Feedback` · `3·Context`), subheader (baseline pill, live word delta/change%, `[DIFF]`/`[SYNC]` badges), and scrollable viewport with right-edge scrollbar (`attachViewportScrollbar`).

- [ ] **Step 4: Run tests to verify pass**

Run: `go test ./pkg/studio -run "TestParseBaselineRefAndAutoBridgeContext|TestLoadChapterDarlings" -v`
Expected: PASS

- [ ] **Step 5: Commit**

```bash
git add pkg/studio/rewrite.go pkg/studio/rewrite_test.go
git commit -m "feat(studio): add baseline resolver, new-scene bridge context, darlings loader, and reference pane"
```

---

### Task 3: Split Layout (`>= 100c` + Ultrawide Outer Margin) & Standalone `ViewReference` Rendering

**Files:**
- Modify: `pkg/studio/render.go`
- Test: `pkg/studio/rewrite_test.go`

- [ ] **Step 1: Write failing frame-render tests in `pkg/studio/rewrite_test.go`**

Test 4 layouts via `RenderFrame`:
1. `80×28` with `SplitOpen: true` → graceful narrow fallback (`split paused: <100c`, single prose pane).
2. `130×36` with `SplitOpen: true` → 50/50 split showing Reference Pane tabs (`1·Prose`, `2·Feedback`, `3·Context`) alongside Manuscript prose.
3. `200×40` with `SplitOpen: true`, `ColumnWidth: 80`, and a paragraph comment/tag → verifies **right-pane outer margin annotations still render** on ultrawide terminals!
4. `100×32` with `View: ViewReference` → standalone full-width Reference Pane.

- [ ] **Step 2: Run test to verify failure**

Run: `go test ./pkg/studio -run TestRenderSplitNarrowStandardUltrawideAndStandalone -v`
Expected: FAIL

- [ ] **Step 3: Wire Split Layout, width-driven ultrawide right margin, and `ViewReference` in `pkg/studio/render.go`**

- Add `FocusPane PaneSide`, `SplitOpen bool`, `RefTab RefTab`, `RefBaseline BaselineRef`, `RefDiff bool`, `RefAutoSync bool`, `RefScrollOffset int`, `RefManualScroll bool`, `RefFeedbackIdx int`, `RefResolved ResolvedBaseline`, `DraftPaused bool`, `EditorDirty bool` to `ViewState`.
- Update `renderManuscript` to render 50/50 split when `st.SplitOpen && !st.ZenMode && width >= minSplitWidth`:
  - Left half: `renderReferencePane(...)`.
  - Right half: Manuscript reader (or active full-scene `textarea`) bounded by `rightW`, computing right-pane outer margin from `rightW` vs `rightColW` so ultrawide terminals automatically preserve right-margin annotations while standard splits stay uncluttered.
  - Auto-collapse Spine rail while Split is open; hide Split temporarily while Zen is ON.
- Route `case ViewReference:` in `RenderFrame` to full-width `renderReferencePane`.

- [ ] **Step 4: Run tests to verify pass**

Run: `go test ./pkg/studio -run TestRenderSplitNarrowStandardUltrawideAndStandalone -v`
Expected: PASS

- [ ] **Step 5: Commit**

```bash
git add pkg/studio/render.go pkg/studio/rewrite_test.go
git commit -m "feat(studio): render dual-pane split with ultrawide right margin and standalone ViewReference"
```

---

### Task 4: Full-Scene & Clean-Sheet Editing, Pause-Without-Discarding & Darlings Archival

**Files:**
- Modify: `pkg/studio/editor.go`
- Test: `pkg/studio/rewrite_test.go`

- [ ] **Step 1: Write failing tests in `pkg/studio/rewrite_test.go`**

Test `TestFullSceneRewriteCleanSheetPauseAndDarling`:
1. `archiveActiveParagraphDarling()` records active paragraph in `darlings.json`.
2. `beginSceneRewrite(true)` enters `EditSceneClean` + `ModeInsert` + auto-opens Split + acquires lease.
3. Saving an empty clean-sheet buffer is refused (`commitSceneRewrite() == false`).
4. Typing new prose, calling `pauseSceneRewrite()` drops to `ModeNormal` with `DraftPaused == true`, `EditorDirty == true`, keeping buffer & lease alive.
5. `resumeSceneRewrite()` returns to `ModeInsert` with exact buffer intact.
6. `commitSceneRewrite()` saves chapter, writes pre-edit version to `.novel/versions/<chID>/` via `snapshot.SaveChapterVersion`, stamps 2D `attribution.RecordDiff`, and releases lease.

- [ ] **Step 2: Run test to verify failure**

Run: `go test ./pkg/studio -run TestFullSceneRewriteCleanSheetPauseAndDarling -v`
Expected: FAIL

- [ ] **Step 3: Implement `EditScene`, `EditSceneClean`, pause/resume, save safety, and darling archival in `pkg/studio/editor.go`**

- Add `EditScene`, `EditSceneClean` to `EditKind`.
- Size `m.editor` to right half width when `SplitOpen && Width >= minSplitWidth`.
- Implement `beginSceneRewrite(clean bool)`, `pauseSceneRewrite()`, `resumeSceneRewrite()`, `commitSceneRewrite() bool`, `discardSceneRewrite()`, and `archiveActiveParagraphDarling()`.

- [ ] **Step 4: Run tests to verify pass**

Run: `go test ./pkg/studio -run TestFullSceneRewriteCleanSheetPauseAndDarling -v`
Expected: PASS

- [ ] **Step 5: Commit**

```bash
git add pkg/studio/editor.go pkg/studio/rewrite_test.go
git commit -m "feat(studio): add full-scene and clean-sheet rewrite modes with pause, version backup, and darlings"
```

---

### Task 5: Register Rewrite Actions, Pane Focus, Mouse, `:` Commands & `ViewReference` Follow Sync

**Files:**
- Modify: `pkg/studio/keymap.go`
- Modify: `pkg/studio/whichkey.go`
- Modify: `pkg/studio/tui.go`
- Modify: `pkg/studio/mouse.go`
- Modify: `pkg/studio/studio_test.go`

- [ ] **Step 1: Write failing integration tests in `pkg/studio/studio_test.go`**

Test:
1. `Space r s` toggles Split; `Ctrl+H` focuses Left Pane; `2` switches to `2·Feedback`; `r` resolves open scene comment; `1` switches to `1·Prose`; `d` toggles word diff; `Ctrl+L` focuses Right Pane.
2. `Ctrl+P` dynamically lists `Compare Snapshot: <name>` entries and executing one pins that snapshot + opens Split.
3. Dirty full-scene draft guards `]` scene navigation and `q` quit until `:w` save or `:q!` discard.
4. Standalone `ViewReference` (`novel studio reference`) tracks `.novel/studio-state.json` scene & paragraph changes via Follow sync and aligns `refViewport` (pausing auto-sync when left pane is manually scrolled).
5. Clicking left/right panes switches `FocusPane`; clicking Reference tab headers switches `RefTab`; wheel scrolling over left pane sets `RefManualScroll = true`.

- [ ] **Step 2: Run new tests to verify failure**

Run: `go test ./pkg/studio -run "TestDualPaneLeaderFocusAndFeedbackResolve|TestCommandPaletteDynamicSnapshotCompare|TestDirtyRewriteGuards|TestStandaloneReferenceFollowSyncAndMouse" -v`
Expected: FAIL

- [ ] **Step 3: Wire Phase 2 actions into `keymap.go`, `whichkey.go`, `tui.go`, and `mouse.go`**

- Register `Space r s|w|c|d|y|b|k|1|2|3`, `Space v r`, `Space b w|x`, `focus_left` (`ctrl+h`), `focus_right` (`ctrl+l`) in `CanonicalActions()` (with both modal defaults and classic-preset compatibility).
- Add dynamic `Compare Snapshot: <name>` entries in `BuildPaletteEntries`.
- Wire `:` commands (`:split`, `:nosplit`, `:rewrite`, `:clean`, `:compare <ref>`, `:diff`, `:darling`, `:w`, `:q!`) in `tui.go`.
- Wire `refViewport`, `preEditCache`, `snapCache`, `refreshReferencePane()`, Left-pane local keys (`1`/`2`/`3`, `d`, `y`, `r`, `[`/`]`), dirty scene-switch/quit guards, `ViewReference` Follow sync, and left/right mouse click + independent wheel routing.

- [ ] **Step 4: Run full `pkg/studio` test suite**

Run: `go test ./pkg/studio -v`
Expected: PASS

- [ ] **Step 5: Commit**

```bash
git add pkg/studio/keymap.go pkg/studio/whichkey.go pkg/studio/tui.go pkg/studio/mouse.go pkg/studio/studio_test.go
git commit -m "feat(studio): wire dual-pane actions, pane focus, snapshot palette entries, mouse, and reference follow sync"
```

---

### Task 6: CLI (`reference`, `--compare`, `--diff`), `rewrite` Multiplexer Layout, Docs & Phase 2 Verification Gate

**Files:**
- Modify: `pkg/studio/layouts.go`
- Create: `pkg/studio/layouts_test.go`
- Modify: `cmd/novel/commands/studio.go`
- Modify: `docs/STUDIO.md`

- [ ] **Step 1: Write failing layout tests in `pkg/studio/layouts_test.go`**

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
			t.Fatalf("GenerateLayoutWithAgent(%q, rewrite): %v", mux, err)
		}
		if !strings.Contains(out, "reference") || !strings.Contains(out, "manuscript") {
			t.Fatalf("%s rewrite layout missing reference/manuscript:\n%s", mux, out)
		}
	}
}
```

- [ ] **Step 2: Run test to verify failure**

Run: `go test ./pkg/studio -run TestGenerateRewriteLayoutAllMultiplexers -v`
Expected: FAIL (`PresetRewrite` undefined).

- [ ] **Step 3: Implement `PresetRewrite`, CLI flags, and `docs/STUDIO.md` updates**

- In `pkg/studio/layouts.go`: add `PresetRewrite = "rewrite"` (Agent + `novel studio reference --compare auto` + `novel studio manuscript`) across `tmux`, `zellij`, and `herdr`.
- In `cmd/novel/commands/studio.go`: update `Use` to include `reference`, add `--compare` and `--diff` flags, and update `--preset` help text to include `rewrite`.
- In `docs/STUDIO.md`: document Dual-Pane Rewrite, Bridge Context, Full-Scene & Clean-Sheet editing, `novel studio reference`, and `--preset rewrite`.

- [ ] **Step 4: Build binary, run `--once` renders at all sizes, and run `mise run check`**

Run:
```bash
go build -o /tmp/novel-p2 ./cmd/novel
/tmp/novel-p2 studio manuscript --compare auto --once --width 80 --height 28 -p ./test-novel
/tmp/novel-p2 studio manuscript --compare auto --diff --once --width 130 --height 36 -p ./test-novel
/tmp/novel-p2 studio manuscript --compare auto --once --width 200 --height 40 -p ./test-novel
/tmp/novel-p2 studio reference --compare auto --diff --once --width 100 --height 32 -p ./test-novel
rm -f /tmp/novel-p2
mise run check
```
Expected: Clean frames at every terminal width (including ultrawide right-pane outer margin at 200 cols) and full `mise run check` PASS.

- [ ] **Step 5: Commit**

```bash
git add pkg/studio/layouts.go pkg/studio/layouts_test.go cmd/novel/commands/studio.go docs/STUDIO.md
git commit -m "feat(cli,studio,docs): add studio reference view, --compare/--diff flags, rewrite layout, and docs"
```

---

**Phase 2 PR Checkpoint:** Dual-Pane Rewrite, standalone `novel studio reference`, word diff, Bridge Context, Full-Scene/Clean-Sheet editing, and `rewrite` multiplexer layouts are complete, verified under `mise run check`, and ready for standalone PR review.
