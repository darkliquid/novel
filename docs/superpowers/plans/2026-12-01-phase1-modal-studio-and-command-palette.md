# Phase 1: Strict Modal `novel studio`, Which-Key, Command Palette & Keymap Migration Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Ship PR 1 — overhaul `novel studio` into a strict modal TUI (`NORMAL` / `INSERT` / `REVIEW` / `COMMAND`) with a unified Action Registry, self-discoverable `Space` Which-Key leader bar, global `Ctrl+P` fuzzy Command Palette, full config-driven `<leader>` keybindings, `"classic"` opt-in preset, retired-key onboarding hints, and `novel studio keys list|export|migrate` CLI tooling.

**Architecture:** Pure-Go (`CGO_ENABLED=0`) under `pkg/studio/` using Bubble Tea v2, Lip Gloss v2, and Bubbles v2 (`textinput`, `key`, `help`). One `ActionSpec` registry drives Which-Key hints, the fuzzy Command Palette, `:` commands, and `studio.keybindings` config overrides so shortcuts never drift. Phase 2 (Dual-Pane Rewrite & `novel studio reference`) plugs directly into this registry in a separate PR.

**Tech Stack:** Go 1.27 (`CGO_ENABLED=0`), `charm.land/bubbletea/v2`, `charm.land/lipgloss/v2`, `charm.land/bubbles/v2`, `github.com/spf13/cobra`, `mise run check`.

**Design Spec:** [`docs/superpowers/specs/2026-12-01-dual-pane-rewrite-and-modal-studio-design.md`](../specs/2026-12-01-dual-pane-rewrite-and-modal-studio-design.md) *(Section 3 + Section 7 `keys` CLI)*  
**Next Phase:** [`2026-12-01-phase2-dual-pane-rewrite-and-reference.md`](./2026-12-01-phase2-dual-pane-rewrite-and-reference.md)

---

## Phase 1 File Map

| File | Action | Single Responsibility |
| :--- | :--- | :--- |
| `pkg/core/types.go` | Modify | Add `KeymapPreset string` (`"modal"` default, `"classic"` opt-in) to `StudioConfig`. |
| `pkg/storage/config.go` | Modify | Merge `KeymapPreset` and preserve explicit empty-slice (`[]`) unbinds in `MergeStudioConfig`. |
| `pkg/storage/config_test.go` | Modify | Unit test `KeymapPreset` overlay and explicit `[]` unbind preservation. |
| `pkg/studio/whichkey.go` | Create | `StudioMode`, `LeaderPhase`, unified `ActionSpec` registry, fuzzy Command Palette (`BuildPaletteEntries`, `FuzzyMatchPalette`), Which-Key bar & Palette overlay renderers, `MigrateStudioKeybindings`, and `MigrateConfigFile`. |
| `pkg/studio/whichkey_test.go` | Create | Unit tests for modal transitions, `<leader>` expansion, promotion/unbinding, `"classic"` preset, legacy aliasing, retired-key hints, fuzzy palette, and config migration with `.bak` backup. |
| `pkg/studio/keymap.go` | Modify | Rebuild around `KeymapPreset` (`modal`/`classic`), `<leader>` expansion, action-ID alias table, dynamic Which-Key trie, `RetiredClassicHint`, and `DefaultKeybindingsForPreset`. |
| `pkg/studio/render.go` | Modify | Add colored Mode Pill (`NORMAL`/`INSERT`/`REVIEW`/`COMMAND`), live Which-Key bottom bar, centered Command Palette card, upgraded `?` cheatsheet with *"Moved from Classic"*, and dismissible first-run tip (suppressed in `--once`). |
| `pkg/studio/tui.go` | Modify | Strict modal `handleKey`, global `Ctrl+P` Command Palette from any mode/view (restoring prior mode & preserving editor buffer), `Space` leader routing, retired-key status hints, and `Options.KeymapPreset`. |
| `pkg/studio/mouse.go` | Modify | Mouse click & wheel support inside the Command Palette overlay. |
| `pkg/studio/studio_test.go` | Modify | Update studio interaction tests for strict modal defaults + add Command Palette, Which-Key, retired-key hint, and `"classic"` preset tests. |
| `cmd/novel/commands/studio.go` | Modify | Add `--keymap <modal|classic>` flag and `novel studio keys [list\|export\|migrate]` subcommands. |
| `docs/STUDIO.md` | Modify | Document strict modal controls, Which-Key, Command Palette, `<leader>` config, `"classic"` preset, and `novel studio keys`. |

---

### Task 1: Config Schema (`KeymapPreset` & Explicit Empty-Slice Unbind)

**Files:**
- Modify: `pkg/core/types.go:216-222`
- Modify: `pkg/storage/config.go:389-413`
- Modify: `pkg/storage/config_test.go`

- [ ] **Step 1: Write failing test in `pkg/storage/config_test.go`**

```go
func TestMergeStudioConfigPresetAndEmptyUnbind(t *testing.T) {
	t.Parallel()
	base := core.StudioConfig{
		KeymapPreset: "modal",
		Keybindings: map[string][]string{
			"toggle_entities": {"<leader> l e"},
			"quit":            {"q"},
		},
	}
	high := core.StudioConfig{
		KeymapPreset: "classic",
		Keybindings: map[string][]string{
			"toggle_entities": {}, // explicit unbind must override base
		},
	}
	got := MergeStudioConfig(high, base)
	if got.KeymapPreset != "classic" {
		t.Fatalf("KeymapPreset = %q, want classic", got.KeymapPreset)
	}
	unbind, exists := got.Keybindings["toggle_entities"]
	if !exists || len(unbind) != 0 {
		t.Fatalf("toggle_entities = %#v (exists=%v), want explicit empty slice", unbind, exists)
	}
	if len(got.Keybindings["quit"]) != 1 || got.Keybindings["quit"][0] != "q" {
		t.Fatalf("quit = %#v, want [q]", got.Keybindings["quit"])
	}
}
```

- [ ] **Step 2: Run test to verify failure**

Run: `go test ./pkg/storage -run TestMergeStudioConfigPresetAndEmptyUnbind -v`
Expected: FAIL (`KeymapPreset` field undefined on `core.StudioConfig`).

- [ ] **Step 3: Implement `KeymapPreset` and empty-slice unbind preservation**

In `pkg/core/types.go`:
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

- [ ] **Step 4: Run tests to verify pass**

Run: `go test ./pkg/core ./pkg/storage -v`
Expected: PASS

- [ ] **Step 5: Commit**

```bash
git add pkg/core/types.go pkg/storage/config.go pkg/storage/config_test.go
git commit -m "feat(config): add StudioConfig.KeymapPreset and preserve explicit empty-slice key unbinds"
```

---

### Task 2: Unified Action Registry, `<leader>` Keymap, Fuzzy Palette Scorer & Migration Engine

**Files:**
- Create: `pkg/studio/whichkey.go`
- Create: `pkg/studio/whichkey_test.go`
- Modify: `pkg/studio/keymap.go`

- [ ] **Step 1: Write failing unit tests in `pkg/studio/whichkey_test.go`**

```go
package studio

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestModalKeymapLeaderExpansionPromotionAndUnbind(t *testing.T) {
	t.Parallel()
	km := NewKeyMapWithPreset(KeymapPresetModal, map[string][]string{
		"leader":          {","},
		"toggle_entities": {"E"},
		"toggle_lint":     {},
	})
	if km.LeaderKey != "," {
		t.Fatalf("LeaderKey = %q, want ,", km.LeaderKey)
	}
	if !km.MatchesDirect("toggle_entities", "E") {
		t.Fatalf("expected E to directly match toggle_entities")
	}
	if action, ok := km.MatchLeaderSequence([]string{",", "l", "z"}); !ok || action != "toggle_zen" {
		t.Fatalf("sequence , l z -> (%q, %v), want (toggle_zen, true)", action, ok)
	}
	if len(km.BindingsFor("toggle_lint")) != 0 {
		t.Fatalf("toggle_lint bindings = %v, want empty", km.BindingsFor("toggle_lint"))
	}
}

func TestLegacyAliasClassicPresetAndRetiredHints(t *testing.T) {
	t.Parallel()
	km := NewKeyMapWithPreset(KeymapPresetModal, map[string][]string{
		"edit": {"f9"},
	})
	if !km.MatchesDirect("insert", "f9") {
		t.Fatalf("legacy alias 'edit' did not resolve to 'insert'")
	}
	hint, ok := km.RetiredClassicHint("e")
	if !ok || !strings.Contains(hint, "l e") {
		t.Fatalf("RetiredClassicHint('e') = (%q, %v), want pointer to leader l e", hint, ok)
	}

	// Explicitly binding "e" suppresses the retired hint.
	kmBound := NewKeyMapWithPreset(KeymapPresetModal, map[string][]string{
		"toggle_entities": {"e"},
	})
	if _, ok := kmBound.RetiredClassicHint("e"); ok {
		t.Fatalf("expected retired hint for 'e' to be suppressed when bound")
	}

	// Classic preset keeps flat single-key toggles active.
	kmClassic := NewKeyMapWithPreset(KeymapPresetClassic, nil)
	if !kmClassic.MatchesDirect("toggle_entities", "e") || !kmClassic.MatchesDirect("insert", "E") {
		t.Fatalf("classic preset missing expected flat bindings")
	}
}

func TestFuzzyCommandPaletteScoringAndDynamicThemes(t *testing.T) {
	t.Parallel()
	km := NewKeyMapWithPreset(KeymapPresetModal, nil)
	entries := BuildPaletteEntries(km, nil)

	mZen := FuzzyMatchPalette(entries, "zen")
	if len(mZen) == 0 || mZen[0].ActionID != "toggle_zen" {
		t.Fatalf("FuzzyMatchPalette('zen') = %+v, want toggle_zen first", mZen)
	}
	mTheme := FuzzyMatchPalette(entries, "nord")
	if len(mTheme) == 0 || mTheme[0].ActionID != "theme:nord" {
		t.Fatalf("FuzzyMatchPalette('nord') = %+v, want theme:nord first", mTheme)
	}
}

func TestMigrateConfigFileBackupAndCollisionReport(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, ".novel.json")
	raw := `{"studio":{"keybindings":{"edit":["f9"],"jump":["ctrl+g"],"toggle_zen":["i"]}}}`
	if err := os.WriteFile(cfgPath, []byte(raw), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}

	// Dry-run does not modify disk or create .bak.
	dryRep, err := MigrateConfigFile(cfgPath, KeymapPresetModal, true)
	if err != nil {
		t.Fatalf("dry-run MigrateConfigFile: %v", err)
	}
	if len(dryRep.Renamed) != 2 {
		t.Fatalf("dry-run Renamed = %+v, want 2", dryRep.Renamed)
	}
	if len(dryRep.Collisions) == 0 {
		t.Fatalf("expected collision warning for toggle_zen binding 'i'")
	}
	if _, err := os.Stat(cfgPath + ".bak"); err == nil {
		t.Fatalf("dry-run should not write .bak file")
	}

	// Real write creates .bak and writes canonical IDs.
	rep, err := MigrateConfigFile(cfgPath, KeymapPresetModal, false)
	if err != nil {
		t.Fatalf("MigrateConfigFile: %v", err)
	}
	if rep.BackupPath != cfgPath+".bak" {
		t.Fatalf("BackupPath = %q, want %q", rep.BackupPath, cfgPath+".bak")
	}
	if _, err := os.Stat(rep.BackupPath); err != nil {
		t.Fatalf("missing backup file: %v", err)
	}
	updated, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatalf("read updated config: %v", err)
	}
	text := string(updated)
	if !strings.Contains(text, `"insert"`) || !strings.Contains(text, `"command"`) {
		t.Fatalf("migrated config missing canonical IDs:\n%s", text)
	}
}
```

- [ ] **Step 2: Run tests to verify failure**

Run: `go test ./pkg/studio -run "TestModalKeymapLeaderExpansionPromotionAndUnbind|TestLegacyAliasClassicPresetAndRetiredHints|TestFuzzyCommandPaletteScoringAndDynamicThemes|TestMigrateConfigFileBackupAndCollisionReport" -v`
Expected: FAIL (`NewKeyMapWithPreset`, `BuildPaletteEntries`, `FuzzyMatchPalette`, `MigrateConfigFile` undefined).

- [ ] **Step 3: Implement `pkg/studio/keymap.go` and `pkg/studio/whichkey.go`**

In `pkg/studio/keymap.go`:
- Constants `KeymapPresetModal = "modal"`, `KeymapPresetClassic = "classic"`, `leaderPlaceholder = "<leader>"`.
- `ActionSpec` slice returned by `CanonicalActions()` covering all Phase 1 actions across groups:
  - `Views` (`<leader> v m|b|o|s|f`)
  - `Layers` (`<leader> l e|a|c|t|l|z|s|w|+|-|f`)
  - `Comments` (`<leader> c a|r|v|n|p`)
  - `New` (`<leader> n s|n`)
  - `Buffer` (`<leader> b r`)
  - `Palette` (`command_palette`: `["ctrl+p", "<leader> <leader>"]`)
  - `NORMAL` core (`down`, `up`, `page_down`, `page_up`, `scene_start`, `scene_end`, `novel_start`, `novel_end`, `next_scene`, `prev_scene`, `next_chapter`, `prev_chapter`, `next_act`, `prev_act`, `insert`, `insert_below`, `insert_above`, `enter_review`, `inspect`, `command`, `search`, `leader`, `help`, `quit`)
  - `REVIEW` tags (`tag_slow`, `tag_confusing`, `tag_clunky`, `clear_tag`)
  - `INSERT` controls (`editor_save`, `editor_cancel`, `editor_bold`, `editor_italic`)
  - View-local (`toggle_links`, `toggle_corkboard`, `filter_bible`, `back_note`)
- `LegacyActionAliases()` mapping `"edit" -> "insert"`, `"jump" -> "command"`, `"toggle_review" -> "enter_review"`, etc.
- `ParseKeymapPreset(raw string) (string, error)` accepting `""`/`"modal"` and `"classic"`.
- `DefaultKeybindings()` and `DefaultKeybindingsForPreset(preset string)`.
- `NewKeyMap(overrides map[string][]string)` and `NewKeyMapWithPreset(preset string, overrides map[string][]string)`:
  - Resolves `"leader"` (default `"space"`), expands `<leader>` in all sequences, preserves explicit empty-slice unbinds (`[]string{}`), records `HasLegacyAliases` / `Collisions`, populates `LeaderTrie`, `DirectByAction`, `DisplayShortcut(actionID)`, `MatchesDirect(actionID, keyStr)`, `MatchLeaderSequence(seq)`, `LeaderHintsForPrefix(prefix)`, and `RetiredClassicHint(keyStr)`.

In `pkg/studio/whichkey.go`:
- `StudioMode` (`ModeNormal`, `ModeInsert`, `ModeReview`, `ModeCommand`) with `Label() string`.
- `PaletteEntry{ActionID, Category, Title, Keywords, Shortcut}` and `BuildPaletteEntries(km studioKeyMap, extraDynamic []PaletteEntry) []PaletteEntry` (includes static registry actions + theme presets `midnight`/`catppuccin`/`nord`/`gruvbox`/`tokyo-night`/`rose-pine`).
- `FuzzyMatchPalette(entries []PaletteEntry, query string) []PaletteEntry`: pure-Go subsequence match with word-boundary and contiguous bonuses.
- `renderWhichKeyBar(pal studioPalette, km studioKeyMap, prefix []string, width int) string` and `renderCommandPalette(pal studioPalette, entries []PaletteEntry, selectedIdx int, inputView string, width, height int) string`.
- `MigrationReport`, `MigrateStudioKeybindings(cfg core.StudioConfig, targetPreset string) (core.StudioConfig, MigrationReport)`, and `MigrateConfigFile(path, targetPreset string, dryRun bool) (MigrationReport, error)`.

- [ ] **Step 4: Run tests to verify pass**

Run: `go test ./pkg/studio -run "TestModalKeymapLeaderExpansionPromotionAndUnbind|TestLegacyAliasClassicPresetAndRetiredHints|TestFuzzyCommandPaletteScoringAndDynamicThemes|TestMigrateConfigFileBackupAndCollisionReport" -v`
Expected: PASS

- [ ] **Step 5: Commit**

```bash
git add pkg/studio/keymap.go pkg/studio/whichkey.go pkg/studio/whichkey_test.go
git commit -m "feat(studio): add unified action registry, modal keymap, fuzzy command palette, and config migrator"
```

---

### Task 3: Mode Pill, Which-Key Bar, Command Palette Overlay & Upgraded `?` Cheatsheet

**Files:**
- Modify: `pkg/studio/render.go`
- Test: `pkg/studio/whichkey_test.go`

- [ ] **Step 1: Write failing render tests in `pkg/studio/whichkey_test.go`**

```go
func TestRenderModePillWhichKeyAndCommandPalette(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	proj, err := storage.InitProject(root, "Modal Book", "Ada", core.FormatNEOHTML)
	if err != nil {
		t.Fatalf("InitProject: %v", err)
	}
	snap, err := BuildDataSnapshot(proj, false)
	if err != nil {
		t.Fatalf("BuildDataSnapshot: %v", err)
	}

	// Normal mode shows NORMAL pill.
	frameNormal := RenderFrame(snap, ViewState{View: ViewManuscript, Mode: ModeNormal, Width: 110, Height: 32})
	if !strings.Contains(frameNormal, "NORMAL") {
		t.Fatalf("expected NORMAL mode pill in footer")
	}

	// Active leader prefix shows Which-Key group bar.
	frameWK := RenderFrame(snap, ViewState{
		View:         ViewManuscript,
		Mode:         ModeNormal,
		LeaderPrefix: []string{"space"},
		Width:        110,
		Height:       32,
	})
	if !strings.Contains(frameWK, "Layers") || !strings.Contains(frameWK, "Views") {
		t.Fatalf("expected Which-Key group hints when LeaderPrefix=[space]")
	}

	// Command Palette open renders centered palette card.
	km := NewKeyMapWithPreset(KeymapPresetModal, nil)
	entries := BuildPaletteEntries(km, nil)
	framePal := RenderFrame(snap, ViewState{
		View:           ViewManuscript,
		Mode:           ModeCommand,
		PaletteOpen:    true,
		PaletteEntries: entries,
		PaletteView:    "Palette: zen",
		Width:          110,
		Height:         32,
	})
	if !strings.Contains(framePal, "Command Palette") || !strings.Contains(framePal, "Palette: zen") {
		t.Fatalf("expected Command Palette overlay in frame")
	}
}
```

- [ ] **Step 2: Run test to verify failure**

Run: `go test ./pkg/studio -run TestRenderModePillWhichKeyAndCommandPalette -v`
Expected: FAIL (`Mode`, `LeaderPrefix`, `PaletteOpen` missing on `ViewState`).

- [ ] **Step 3: Wire Mode Pill, Which-Key bar, Command Palette overlay, onboarding tip, and upgraded `?` help in `pkg/studio/render.go`**

- Extend `ViewState` with `Mode StudioMode`, `KeymapPreset string`, `LeaderPrefix []string`, `PaletteOpen bool`, `PaletteQuery string`, `PaletteIdx int`, `PaletteView string`, `PaletteEntries []PaletteEntry`, `ShowOnboardingTip bool`.
- Update `renderFooterBar` to render:
  - Colored Mode Pill (`NORMAL`, `INSERT`, `REVIEW`, `COMMAND`) on the left.
  - When `len(st.LeaderPrefix) > 0`, stack `renderWhichKeyBar(pal, km, st.LeaderPrefix, width)` above the footer bar.
  - When `st.ShowOnboardingTip` is true and `!st.ShowFullHelp`, show one-line dismissible hint (`Space = menus · Ctrl+P = palette · i = edit · ? = cheatsheet`).
- Update `RenderFrame`: when `st.PaletteOpen`, render `renderCommandPalette(...)` cleanly in place of/over the body so it works identically from Manuscript, Bible, Outline, Stats, and Search.
- Update `renderFullHelp`: group shortcuts by Mode (`NORMAL`, `INSERT`, `REVIEW`, `COMMAND`) + `Space` Leader groups + compact *"Moved from Classic"* quick-reference table.

- [ ] **Step 4: Run tests to verify pass**

Run: `go test ./pkg/studio -run TestRenderModePillWhichKeyAndCommandPalette -v`
Expected: PASS

- [ ] **Step 5: Commit**

```bash
git add pkg/studio/render.go pkg/studio/whichkey_test.go
git commit -m "feat(studio): render mode pill, which-key bar, command palette overlay, and modal cheatsheet"
```

---

### Task 4: Strict Modal Key Routing, Global `Ctrl+P` Command Palette & Mouse Integration

**Files:**
- Modify: `pkg/studio/tui.go`
- Modify: `pkg/studio/mouse.go`
- Modify: `pkg/studio/studio_test.go`

- [ ] **Step 1: Write failing interaction tests in `pkg/studio/studio_test.go`**

Add tests for:
1. Pressing `Space` → `l` → `e` toggles entities layer and clears `LeaderPrefix`.
2. Pressing `Ctrl+P` from `ModeNormal`, `ModeInsert` (while editing a paragraph without losing typed text!), and `ModeReview` opens the Command Palette, filters with typing, executes on `Enter`, and restores exact prior mode on `Esc`.
3. Pressing unbound retired classic key `e` in `ModeNormal` sets `StatusBanner` to a friendly hint pointing to `Space l e` and `Ctrl+P`.
4. Passing `Options{KeymapPreset: KeymapPresetClassic}` preserves classic single-key `e` / `1`–`5` / `E` behavior while still allowing `Ctrl+P`.
5. Clicking a row in the Command Palette executes that action.

- [ ] **Step 2: Run new tests to verify failure**

Run: `go test ./pkg/studio -run "TestModalLeaderActionDispatch|TestCommandPaletteFromAllModesPreservesInsertBuffer|TestRetiredClassicKeyHintBanner|TestClassicPresetRetainsFlatKeys" -v`
Expected: FAIL

- [ ] **Step 3: Wire strict modal state machine, Command Palette, and mouse palette clicks in `pkg/studio/tui.go` and `pkg/studio/mouse.go`**

- Add `KeymapPreset string` and `Interactive bool` to `Options` (read fallback from `snap.Project.Config.Studio.KeymapPreset`, defaulting to `KeymapPresetModal`; set `ShowOnboardingTip = opts.Interactive && preset == KeymapPresetModal`).
- Add `paletteInput textinput.Model` and `palettePrevMode StudioMode` to `Model`.
- Implement `executeActionID(actionID string) tea.Cmd` dispatching every canonical `ActionSpec.ID` + dynamic `theme:<name>` so Which-Key, Command Palette, `:` commands, and direct bindings all call the exact same handler!
- In `Model.handleKey`:
  1. Handle Command Palette open (`Esc` restores `palettePrevMode` and refocuses `m.editor` if returning to `ModeInsert`; `Enter` executes selected entry; `↑`/`↓`/`Ctrl+J`/`Ctrl+K`/`Ctrl+N`/`Ctrl+P` move selection; typing filters `PaletteEntries`).
  2. Intercept global `command_palette` (`Ctrl+P`) from ANY mode (`ModeNormal`, `ModeInsert`, `ModeReview`) — record `palettePrevMode`, dismiss `ShowOnboardingTip`, open palette without clearing `m.editor`.
  3. Route `ModeInsert`, `ModeCommand`, active `LeaderPrefix`, `ModeReview`, and `ModeNormal` cleanly; in `ModeNormal` check `km.RetiredClassicHint(msg.String())` if no action matched.
  4. Dismiss `ShowOnboardingTip` automatically on first `Space`, `Ctrl+P`, or `?`.
- In `pkg/studio/mouse.go`: handle left-click and wheel scroll when `m.state.PaletteOpen` is true.
- Update existing `pkg/studio/studio_test.go` tests to use strict modal keys (or `KeymapPresetClassic` where explicitly testing classic mode).

- [ ] **Step 4: Run full `pkg/studio` test suite**

Run: `go test ./pkg/studio -v`
Expected: PASS

- [ ] **Step 5: Commit**

```bash
git add pkg/studio/tui.go pkg/studio/mouse.go pkg/studio/studio_test.go
git commit -m "feat(studio): wire strict modal routing, global Ctrl+P command palette, and retired-key hints"
```

---

### Task 5: `--keymap` Flag, `novel studio keys` CLI, Docs & Phase 1 Verification Gate

**Files:**
- Modify: `cmd/novel/commands/studio.go`
- Modify: `docs/STUDIO.md`

- [ ] **Step 1: Add `--keymap` flag and `novel studio keys [list|export|migrate]` subcommands in `cmd/novel/commands/studio.go`**

- Add `--keymap` (`modal|classic`) flag on `studioCmd`, passing `KeymapPreset: studioKeymap` and `Interactive: !studioOnce` into `studio.Options`.
- Add `studioKeysCmd` (`Use: "keys"`) with three subcommands:
  - `list`: loads effective `StudioConfig`, builds resolved `studioKeyMap`, prints formatted table (`ACTION`, `BINDINGS`, `SOURCE`, `COMMAND`, `DESCRIPTION`).
  - `export` (`--preset modal|classic`): prints formatted JSON `{"studio":{"keymapPreset":"...","keybindings":{...}}}`.
  - `migrate` (`--project`, `--global`, `--dry-run`, `--preset modal|classic`): locates target config via `storage.ProjectConfigPath` or `storage.UserConfigPath()`, runs `studio.MigrateConfigFile`, and reports renamed aliases, collisions, and `.bak` path.

- [ ] **Step 2: Update `docs/STUDIO.md` for Phase 1**

Document strict modal modes (`NORMAL`/`INSERT`/`REVIEW`/`COMMAND`), `Space` Which-Key tree, global `Ctrl+P` Command Palette, full `studio.keybindings` `<leader>` config, `"keymapPreset": "classic"`, and `novel studio keys list|export|migrate`.

- [ ] **Step 3: Build binary, smoke-test CLI & `--once` frames, and run `mise run check`**

Run:
```bash
go build -o /tmp/novel-p1 ./cmd/novel
/tmp/novel-p1 studio keys list
/tmp/novel-p1 studio keys export --preset modal
/tmp/novel-p1 studio manuscript --once --width 120 --height 36 -p ./test-novel
/tmp/novel-p1 studio manuscript --keymap classic --once --width 120 --height 36 -p ./test-novel
rm -f /tmp/novel-p1
mise run check
```
Expected: Clean output on all commands, and `mise run check` (`golangci-lint`, `govulncheck`, unit tests, `CGO_ENABLED=0` `racedetector test ./...`) PASSES completely.

- [ ] **Step 4: Commit**

```bash
git add cmd/novel/commands/studio.go docs/STUDIO.md
git commit -m "feat(cli,docs): add --keymap flag, novel studio keys CLI, and modal studio documentation"
```

---

**Phase 1 PR Checkpoint:** All modal, Which-Key, Command Palette, `<leader>` config, `"classic"` preset, and `novel studio keys` migration work is complete, green under `mise run check`, and ready for standalone PR review before starting Phase 2.
