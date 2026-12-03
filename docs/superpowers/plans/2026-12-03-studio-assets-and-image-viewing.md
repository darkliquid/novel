# `novel studio` Assets & Native Image Viewing Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Surface linked Story Bible and scene assets inline inside `novel studio`, render native terminal image previews via Kitty Graphics Protocol Unicode Placeholders (`U=1` + `U+10EEEE`) with automatic 24-bit truecolor half-block (`▀`) fallback, provide a centered Asset Preview Lightbox overlay with cross-platform external OS opening (`xdg-open`/`open`/`start`), and add a lightweight `Space n a` / `:link-asset` attachment prompt.

**Architecture:** Extend `pkg/assets` with `ResolveAssetPath` (book root + shared Series World Bible root + uncopied absolute path) and load asset sidecars into `DataSnapshot` without decoding image pixels on startup or 500ms ticks. Build a pure-Go `pkg/studio/media.go` preview engine (PNG/JPEG/GIF/WebP decoding, `2:1` cell aspect fitting, Kitty `U=1` Virtual Placement + `U+10EEEE` placeholder grid + tmux DCS passthrough + `DeleteAll` cleanup, truecolor `▀` half-blocks, bounded 16-entry LRU `mediaCache`, and detached OS opener). Surface assets inline in `ViewBible`, Reference `3·Context`, and `ViewOutline`, plus a centered Lightbox overlay mirroring the Command Palette pattern.

**Tech Stack:** Go (`CGO_ENABLED=0`), `charm.land/bubbletea/v2` (`tea.Raw`), `charm.land/bubbles/v2`, `charm.land/lipgloss/v2`, `github.com/charmbracelet/x/ansi/kitty`, `golang.org/x/image/webp`, `golang.org/x/image/draw`, stdlib `image/png`, `image/jpeg`, `image/gif` (zero new dependencies).

**Design Spec:** [`docs/superpowers/specs/2026-12-03-studio-assets-and-image-viewing-design.md`](../specs/2026-12-03-studio-assets-and-image-viewing-design.md)

---

## File Structure

| File | Responsibility |
| :--- | :--- |
| `pkg/assets/assets.go` | Add `ResolveAssetPath(proj, meta) (string, bool)` checking uncopied absolute paths and `proj.BibleRoots()` `assets/` dirs. |
| `pkg/assets/assets_test.go` | Unit tests for `ResolveAssetPath` across book root, shared series Bible root, absolute path, and missing file. |
| `pkg/core/types.go` | Add `ImagePreview string` (`json:"imagePreview,omitempty"`) to `StudioConfig`. |
| `pkg/studio/snapshot.go` | Add `assets/` to `ComputeDiskStamp` / `ComputeDiskStampForProject`; load `AssetsByTarget` & `AssetPaths` in `BuildDataSnapshot`; add `AssetsForTarget` & `AssetPath` helpers. |
| `pkg/studio/media.go` *(new)* | Pure-Go image preview engine (`ImagePreviewMode`, `ParseImagePreviewMode`, `DetectImagePreviewMode`, `isPreviewableImage`, `fitImageCells`, `renderHalfBlock`, `encodeKittyTransmit`, `renderKittyPlaceholderGrid`, `encodeKittyDeleteID`, `encodeKittyDeleteAll`, bounded `mediaCache`, and cross-platform `buildExternalOpenCmd`/`openExternalFileCmd`). |
| `pkg/studio/media_test.go` *(new)* | Unit tests for capability detection, mode parsing, aspect fitting, PNG/JPEG/GIF/WebP half-block rendering, Kitty placeholder encoding + tmux DCS passthrough + cache eviction/mtime invalidation + delete cleanup, non-image detection, and OS opener argv. |
| `pkg/studio/keymap.go` | Register `catAssets`, `preview_asset`, `open_asset`, `next_asset`, `prev_asset`, `link_asset`, and `a` leader group fallback. |
| `pkg/studio/editor.go` | Add `PromptLinkAsset`, `parseLinkAssetInput` (quotes + `~/` + trailing slot), target/slot inference, `os.Stat` validation, and `assets.LinkAsset(..., copyFile=true)`. |
| `pkg/studio/render.go` | Add Lightbox/asset fields to `ViewState`; render `Assets (N)` + inline thumbnail in `buildBibleFormLines`; render centered `renderAssetLightbox` overlay in `RenderFrame`. |
| `pkg/studio/rewrite.go` | Render `ASSETS · THIS SCENE (N)` section in Reference `3·Context`. |
| `pkg/studio/surfaces.go` | Render `ASSETS (N)` section in Outline `renderSceneSheetDossierPanel`. |
| `pkg/studio/tui.go` | Wire `mediaCache`, `Options.ImagePreview`, lazy preview/Kitty `tea.Raw` transmission, `kitty.DeleteAll` on quit, `assetOpenResultMsg`, Lightbox modal keys, view-local `p`, `:asset`/`:open-asset`/`:link-asset`, and `AssetIdx` clamping. |
| `pkg/studio/mouse.go` | Handle Lightbox outside-click dismiss + wheel cycling, and Story Bible asset row click-to-select / second-click-to-preview. |
| `cmd/novel/commands/studio.go` | Add `--image-preview` flag and pass through `Options.ImagePreview`. |
| `docs/STUDIO.md` | Document inline assets, Lightbox overlay, Kitty/halfblock `studio.imagePreview`, OS opening, and `Space n a` / `:link-asset`. |

---

## Code Standards Reminder (`.golangci.yml`)

- `funlen`: max 120 lines / 65 statements; `gocognit`: max 25; `cyclop`: max 30; `golines`: max 120 chars.
- `mnd`: extract named constants instead of magic numbers (`>= 2`).
- `gochecknoglobals` / `gochecknoinits`: no mutable package globals or `init()` functions under `pkg/`.
- `nonamedreturns`: keep return values unnamed; `exhaustive`: exhaustive switches; `gosec`: safe path handling & subprocess args.

---

### Task 1: Asset Path Resolution, Config Field & Snapshot Loading

**Files:**
- Modify: `pkg/assets/assets.go`
- Modify: `pkg/assets/assets_test.go`
- Modify: `pkg/core/types.go` (`StudioConfig`)
- Modify: `pkg/studio/snapshot.go`
- Test: `pkg/studio/studio_test.go`

- [ ] **Step 1: Write failing tests for `assets.ResolveAssetPath` and `DataSnapshot` asset loading**

Add `TestResolveAssetPathAcrossBookSeriesAndAbsolute` to `pkg/assets/assets_test.go`:
- Verifies `ResolveAssetPath` finds a copied file in `<bookRoot>/assets/<fileName>`.
- Verifies `ResolveAssetPath` finds a file in a linked shared Series World Bible root (`<seriesRoot>/assets/<fileName>`).
- Verifies `ResolveAssetPath` finds an uncopied existing absolute path (`copyFile=false`).
- Verifies `ResolveAssetPath` returns `("", false)` for missing files, empty `FileName`, and directories.

Add `TestSnapshotLoadsAssetsAndDiskStampTracksAssetsDir` to `pkg/studio/studio_test.go`:
- Links a portrait asset to a Story Bible note and a scene illustration to a scene.
- Calls `BuildDataSnapshot` and verifies `snap.AssetsForTarget(noteID)` and `snap.AssetsForTarget(sceneID)` return the expected `core.AssetMeta` entries and `snap.AssetPath(meta.ID)` resolves to the file on disk.
- Links a second asset and verifies `ComputeDiskStamp(proj.Root)` changes.

- [ ] **Step 2: Run tests to verify they fail**

Run: `go test -v -run "TestResolveAssetPathAcrossBookSeriesAndAbsolute" ./pkg/assets && go test -v -run "TestSnapshotLoadsAssetsAndDiskStampTracksAssetsDir" ./pkg/studio`
Expected: FAIL (`undefined: ResolveAssetPath`, `AssetsForTarget`).

- [ ] **Step 3: Implement `ResolveAssetPath`, `StudioConfig.ImagePreview`, and `DataSnapshot` asset loading**

1. In `pkg/assets/assets.go`:
```go
// ResolveAssetPath locates the on-disk media file for meta across the book root,
// linked shared Series World Bible roots, or an existing absolute path.
func ResolveAssetPath(proj *storage.Project, meta core.AssetMeta) (string, bool) {
	name := strings.TrimSpace(meta.FileName)
	if name == "" {
		return "", false
	}
	if filepath.IsAbs(name) {
		if isRegularFile(name) {
			return filepath.Clean(name), true
		}
		return "", false
	}
	if proj == nil {
		return "", false
	}
	for _, root := range proj.BibleRoots() {
		cand := filepath.Join(root, "assets", name)
		if isRegularFile(cand) {
			return cand, true
		}
	}
	return "", false
}

func isRegularFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}
```
2. In `pkg/core/types.go`, add `ImagePreview string` (`json:"imagePreview,omitempty"`) to `StudioConfig`.
3. In `pkg/studio/snapshot.go`:
   - Add `AssetsByTarget map[string][]core.AssetMeta` and `AssetPaths map[string]string` to `DataSnapshot`.
   - Add `AssetsForTarget(targetID string) []core.AssetMeta` and `AssetPath(assetID string) (string, bool)` on `*DataSnapshot`.
   - In `BuildDataSnapshot`, call `assets.ListAssets(proj, "")`, populate `AssetsByTarget` (indexing by `meta.TargetID`, plus resolving any extra `note.Assets` IDs without duplicates) and `AssetPaths` via `assets.ResolveAssetPath(proj, meta)`.
   - Add `{rel: "assets", descend: false}` to `ComputeDiskStamp(projectRoot)` and add `ComputeDiskStampForProject(proj *storage.Project) string` that also appends shared Bible root `assets/` when `proj != nil && proj.BibleRoot() != proj.Root` (call `ComputeDiskStampForProject(proj)` in `BuildDataSnapshot` and `Model.syncExternal()`).

- [ ] **Step 4: Run tests and lint**

Run: `go test -v ./pkg/assets ./pkg/studio && golangci-lint run ./pkg/assets ./pkg/core ./pkg/studio`
Expected: PASS, `0 issues.`.

- [ ] **Step 5: Commit**

```bash
git add pkg/assets/assets.go pkg/assets/assets_test.go pkg/core/types.go pkg/studio/snapshot.go pkg/studio/studio_test.go
git commit -m "feat(assets,studio): resolve asset paths across book/series roots and load asset metadata into DataSnapshot"
```

---

### Task 2: Pure-Go Media Preview Engine & Cross-Platform OS Opener

**Files:**
- Create: `pkg/studio/media.go`
- Create: `pkg/studio/media_test.go` (`package studio`)

- [ ] **Step 1: Write failing tests in `pkg/studio/media_test.go`**

Create `pkg/studio/media_test.go` covering:
1. `TestParseAndDetectImagePreviewMode`:
   - `ParseImagePreviewMode` validates `""`/`"auto"`, `"kitty"`, `"halfblock"`, `"off"`, and rejects invalid specs.
   - `DetectImagePreviewMode` always returns `ImageModeOff` when `interactive == false` (`--once`).
   - `"auto"` returns `ImageModeKitty` for `KITTY_WINDOW_ID`, `TERM=xterm-kitty`, `TERM_PROGRAM=ghostty`, `TERM_PROGRAM=WezTerm`, `KONSOLE_VERSION`, and returns `ImageModeHalfBlock` for plain `xterm-256color`.
2. `TestFitImageCellsPreservesAspectRatio`:
   - Portrait (`400×800`), landscape (`1200×400`), square (`512×512`), and zero/tiny bounds stay within `[1..maxCols] × [1..maxRows]` with `2:1` cell aspect correction.
3. `TestRenderHalfBlockDecodesPNGJPEGGIFWebP`:
   - Generates real in-memory PNG, JPEG, GIF images (and minimal lossless WebP bytes or checks `golang.org/x/image/webp` decoder registration), writes to `t.TempDir()`, renders via `renderHalfBlock`, verifies exact line count (`rows`), visual width (`cols`), presence of `▀` (`\u2580`) and 24-bit RGB SGR (`38;2;` / `48;2;`).
4. `TestKittyPlaceholderEncodingTmuxPassthroughAndCache`:
   - Verifies `encodeKittyTransmit` emits `kitty.EncodeGraphics` APC chunks (`\x1b_G`, `U=1`, `a=T`, `f=100`, `q=2`, `i=<id>`).
   - Verifies `wrapTmuxDCS` wraps each APC sequence in `\x1bPtmux;...\x1b\\` with doubled ESC bytes.
   - Verifies `renderKittyPlaceholderGrid(id, cols, rows)` emits `rows` lines each containing `cols` `U+10EEEE` (`kitty.Placeholder`) runes with row/col `kitty.Diacritic` runes and 24-bit RGB ID foreground.
   - Verifies `mediaCache`: cache hit returns no duplicate transmit `tea.Cmd`, file mtime change invalidates and re-transmits, exceeding max capacity (`16`) evicts LRU entry and emits a Kitty delete sequence (`d=i`), and `deleteAllCmd()` emits `d=a`.
5. `TestIsPreviewableImageAndExternalOpenCmd`:
   - `isPreviewableImage` returns `true` for `.png`/`.jpg`/`.jpeg`/`.gif`/`.webp` and `false` for `.pdf`/`.svg`/`.mp3`.
   - `buildExternalOpenCmd` returns `("xdg-open", [path])` on `"linux"`, `("open", [path])` on `"darwin"`, and `("cmd", ["/c", "start", "", path])` on `"windows"`.
   - `openExternalFileCmd` returns an error `assetOpenResultMsg` for missing files and directories without spawning any subprocess.

- [ ] **Step 2: Run tests to verify they fail**

Run: `go test -v -run "TestParseAndDetectImagePreviewMode|TestFitImageCells|TestRenderHalfBlock|TestKittyPlaceholder|TestIsPreviewableImage" ./pkg/studio`
Expected: FAIL (compile error: undefined symbols).

- [ ] **Step 3: Create `pkg/studio/media.go`**

Implement pure-Go `pkg/studio/media.go` using:
- Standard `image`, `image/gif`, `image/jpeg`, `image/png` + `_ "golang.org/x/image/webp"` + `"golang.org/x/image/draw"` + `"github.com/charmbracelet/x/ansi/kitty"`.
- Named constants (`mediaCacheMaxEntries = 16`, `kittyCellPxW = 16`, `kittyCellPxH = 32`, `kittyMaxPx = 960`, `cellAspectRatio = 2.0`, `rgbShiftRed = 16`, `rgbShiftGreen = 8`, `rgbMask = 0xff`).
- `ImagePreviewMode` (`ImageModeOff`, `ImageModeHalfBlock`, `ImageModeKitty`, `ImageModeAuto`) with `Label() string` (`"off"`, `"halfblock"`, `"kitty"`, `"auto"`).
- `ParseImagePreviewMode`, `DetectImagePreviewMode`, `isPreviewableImage`, `readImageDimensions`, `fitImageCells`, `renderHalfBlock`, `encodeKittyTransmit`, `wrapTmuxDCS`, `renderKittyPlaceholderGrid`, `encodeKittyDeleteID`, `encodeKittyDeleteAll`.
- `mediaCache` struct (`entries map[mediaCacheKey]*mediaCacheEntry`, `lru []mediaCacheKey`, `nextKittyID uint32`, `inTmux bool`) with `Render(assetID, absPath string, cols, rows int, mode ImagePreviewMode) (preview string, dims string, rawCmd tea.Cmd, ok bool)` and `DeleteAllCmd() tea.Cmd`.
- `assetOpenResultMsg struct { FileName string; Err error }`, `buildExternalOpenCmd(goos, absPath string) (string, []string)`, `openExternalFileCmd(absPath string) tea.Cmd` (detaching stdin/stdout/stderr and reaping in a goroutine).

- [ ] **Step 4: Run tests and lint**

Run: `go test -v -run "TestParseAndDetectImagePreviewMode|TestFitImageCells|TestRenderHalfBlock|TestKittyPlaceholder|TestIsPreviewableImage" ./pkg/studio && golangci-lint run ./pkg/studio`
Expected: PASS, `0 issues.`.

- [ ] **Step 5: Commit**

```bash
git add pkg/studio/media.go pkg/studio/media_test.go
git commit -m "feat(studio): add pure-Go Kitty placeholder/half-block media renderer, LRU cache, and OS opener"
```

---

### Task 3: Canonical Asset Actions, CLI `--image-preview` Flag & `Space n a` Link-Asset Prompt

**Files:**
- Modify: `pkg/studio/keymap.go`
- Modify: `pkg/studio/editor.go`
- Modify: `pkg/studio/tui.go` (`Options.ImagePreview`, `Model.imagePreviewSpec`, `resolveModelImagePreview`)
- Modify: `cmd/novel/commands/studio.go`
- Test: `pkg/studio/whichkey_test.go`, `cmd/novel/commands/studio_keys_test.go`

- [ ] **Step 1: Write failing tests for asset actions, `parseLinkAssetInput`, `PromptLinkAsset`, and `--image-preview`**

Add `TestAssetActionsAndLinkAssetPrompt` to `pkg/studio/whichkey_test.go`:
- Verifies `preview_asset` (`<leader> a p`, `:asset`), `open_asset` (`<leader> a o`, `:open-asset`), `next_asset` (`<leader> a n`), `prev_asset` (`<leader> a b`), `link_asset` (`<leader> n a`, `:link-asset`), and Which-Key `Space a` group label `"Assets"`.
- Verifies `parseLinkAssetInput`:
  - Plain path `"img/clara.png"` → `("img/clara.png", defaultSlot)`.
  - Path with trailing slot `"img/clara.png moodboard"` → `("img/clara.png", core.AssetSlotMoodboard)`.
  - Quoted path with spaces `"'/tmp/my art/clara.png' turnaround"` → `("/tmp/my art/clara.png", core.AssetSlotTurnaround)`.
  - Leading `~/` expands via `os.UserHomeDir()`.
- Verifies end-to-end `PromptLinkAsset`:
  - In `ViewBible` on a character note, submits `<tempPNG>` → copies into `assets/`, attaches to `note.Assets`, sets `StatusBanner` containing `"linked"`, reloads `snap.AssetsForTarget(note.ID)`.
  - In `ViewBible` on a location note, defaults slot to `location_plate`.
  - In `ViewManuscript`, defaults target to active `sv.Scene.ID` and slot to `scene_illustration`.
  - Missing file path sets error `StatusBanner` without crashing.

- [ ] **Step 2: Run tests to verify they fail**

Run: `go test -v -run TestAssetActionsAndLinkAssetPrompt ./pkg/studio`
Expected: FAIL.

- [ ] **Step 3: Implement keymap actions, `PromptLinkAsset`, and `--image-preview` flag**

1. In `pkg/studio/keymap.go`:
   - Add `catAssets = "Assets"`, `actionPreviewAsset = "preview_asset"`, `actionOpenAsset = "open_asset"`, `actionNextAsset = "next_asset"`, `actionPrevAsset = "prev_asset"`, `actionLinkAsset = "link_asset"`.
   - Add `assetActions()` to `CanonicalActions()` and add `actionLinkAsset` under `commentNewBufferActions()` (`Category: catNew`, `ModalDefault: []string{"<leader> n a"}`, `Command: ":link-asset"`).
   - Add `case "a": return catAssets` in `inferLeaderGroupLabel`.
2. In `pkg/studio/editor.go`:
   - Add `PromptLinkAsset` to `PromptKind`.
   - In `beginPrompt`: configure `PromptLinkAsset` (`Prompt: "Link Asset: "`, `Placeholder: "/path/to/file.png [portrait|location_plate|scene_illustration|moodboard|cover]"`).
   - Implement `parseLinkAssetInput(raw string, defaultSlot core.AssetSlot) (string, core.AssetSlot)` and `submitLinkAssetPrompt(val string)` (validates `os.Stat` is a regular file, infers `targetID` and default slot from active view/note/scene, calls `assets.LinkAsset(proj, srcPath, targetID, slot, "", "", nil, true)`, calls `m.forceReloadSnapshot()`, selects the newly linked asset via `m.state.AssetIdx`, and sets `StatusBanner`).
3. In `pkg/studio/tui.go`:
   - Add `ImagePreview string` to `Options` and resolve `ImagePreviewMode` in `NewModel` via `DetectImagePreviewMode(spec, opts.Interactive, os.Getenv)` (storing `m.state.ImagePreviewMode`).
   - Wire `actionLinkAsset` in `executePromptOrEditAction` and `case "link-asset": return actionLinkAsset, true` in `colonCommandActionID`.
4. In `cmd/novel/commands/studio.go`:
   - Add `studioImagePreview string` flag `--image-preview` (`"Image preview mode: auto, kitty, halfblock, or off"`), validate via `studio.ParseImagePreviewMode` when non-empty, and pass `ImagePreview: studioImagePreview` into `studio.Options`.

- [ ] **Step 4: Run tests and lint**

Run: `go test -v ./pkg/studio ./cmd/... && golangci-lint run ./pkg/studio ./cmd/...`
Expected: PASS, `0 issues.`.

- [ ] **Step 5: Commit**

```bash
git add pkg/studio/keymap.go pkg/studio/editor.go pkg/studio/tui.go cmd/novel/commands/studio.go pkg/studio/whichkey_test.go
git commit -m "feat(studio,cli): add asset keymap actions, --image-preview flag, and Space n a link-asset prompt"
```

---

### Task 4: Inline Asset Surfaces (`ViewBible`, Reference `3·Context`, `ViewOutline`) & Centered Lightbox Overlay

**Files:**
- Modify: `pkg/studio/render.go`
- Modify: `pkg/studio/rewrite.go`
- Modify: `pkg/studio/surfaces.go`
- Modify: `pkg/studio/tui.go`
- Test: `pkg/studio/studio_test.go`, `pkg/studio/rewrite_test.go`

- [ ] **Step 1: Write failing tests for inline asset sections and Lightbox lifecycle**

Add `TestInlineAssetsAndLightboxPreviewLifecycle` to `pkg/studio/studio_test.go` (or `pkg/studio/rewrite_test.go` for internal state checks):
- Links 2 real PNG assets to Clara (Story Bible note) and 1 PNG asset to Scene 1.1.
- Verifies:
  1. `ViewBible` renders `Assets (2)`, slot badges (`[portrait]`), filenames, and inline `▀` half-block thumbnail in interactive `ImageModeHalfBlock` mode (and metadata-only with NO `▀` pixels in `--once` / `ImageModeOff` mode).
  2. Reference `3·Context` renders `ASSETS · THIS SCENE (1)` with the scene illustration filename.
  3. `ViewOutline` scene detail card renders `ASSETS (1)` with the scene illustration.
  4. Pressing `p` (or `Space a p` / `:asset`) in `ViewBible` opens `AssetPreviewOpen == true` showing `✦ ASSET PREVIEW`, `[1/2]`, image preview, filename, dimensions, prompt, and `←/→: Cycle • o/Enter: Open Externally • Esc/q: Close`.
  5. Pressing `→` cycles to `[2/2]`; pressing `←` cycles back to `[1/2]`; pressing `Esc` closes the Lightbox cleanly preserving `ViewBible` and `NoteIdx`.
  6. Quitting in `ImageModeKitty` after transmitting an image emits a `tea.Raw` command containing `d=a` (`kitty.DeleteAll`).

- [ ] **Step 2: Run tests to verify they fail**

Run: `go test -v -run TestInlineAssetsAndLightboxPreviewLifecycle ./pkg/studio`
Expected: FAIL.

- [ ] **Step 3: Implement inline asset surfaces, Lightbox renderer, and `Model` media lifecycle**

1. `pkg/studio/render.go`:
   - Add `AssetIdx int`, `AssetPreviewOpen bool`, `AssetPreviewTargetID string`, `AssetPreviewTitle string`, `ImagePreviewMode ImagePreviewMode`, `InlineThumbView string`, `LightboxPreviewView string`, `LightboxDims string`, `LightboxFileSize int64` to `ViewState`.
   - In `RenderFrame`: check `if st.AssetPreviewOpen` (just like `st.PaletteOpen`) to render `renderAssetLightbox(pal, snap, st, width, innerHeight)`.
   - In `buildBibleFormLines`: add `buildBibleAssetsSection(pal, snap, st, n, contentWidth)` between `Notes` and `Relationships` (omitted when `len(noteAssets) == 0`; shows `Assets (N)`, selectable `▶ [slot] fileName · dims`, `(missing on disk)` if unresolved, and `st.InlineThumbView` when non-empty).
   - Implement `renderAssetLightbox(pal, snap, st, width, innerHeight)` with centered card geometry (`computeLightboxBounds`), header + mode pill (`[kitty]`/`[halfblock]`/`[meta]`), preview box (image preview OR non-image file card), metadata strip (filename, dims, size, prompt, notes, path), and footer controls.
2. `pkg/studio/rewrite.go`:
   - In `renderRefContextLines`, when `hasScene` and `sceneAssets := snap.AssetsForTarget(sv.Scene.ID)` is non-empty, render `ASSETS · THIS SCENE (N)` listing each asset (`• [slot] fileName`, prompt snippet).
3. `pkg/studio/surfaces.go`:
   - Pass `snap.AssetsForTarget(sel.Scene.ID)` into `renderSceneSheetDossierPanel` (both split and stacked Outline) and render `ASSETS (N)` when non-empty.
4. `pkg/studio/tui.go`:
   - Add `media *mediaCache` on `Model` (initialized in `NewModel`).
   - Add `activeAssetTarget() (targetID, title string, items []core.AssetMeta)` resolving active Bible note in `ViewBible` or active scene in `ViewManuscript`/`ViewOutline`/`ViewReference`.
   - Add `syncAssetPreviews() tea.Cmd`:
     - Computes `InlineThumbView` when in `ViewBible` (clamping `AssetIdx`, max `28×10` cells) and `LightboxPreviewView` + `LightboxDims` + `LightboxFileSize` when `AssetPreviewOpen` (sizing to `computeLightboxBounds`), returning any `tea.Raw` Kitty transmit `tea.Cmd`.
   - Handle `assetOpenResultMsg` in `Model.Update` (sets `StatusBanner`).
   - Handle `m.state.AssetPreviewOpen` in `handleKey` via `handleLightboxKey` (`esc`/`q` close, `left`/`h`/`[` prev, `right`/`l`/`]` next, `o`/`enter` `openExternalFileCmd`).
   - Handle `actionPreviewAsset`, `actionOpenAsset`, `actionNextAsset`, `actionPrevAsset` in `executeActionID`, plus `:asset` and `:open-asset` in `colonCommandActionID`, and view-local `p` in modal `ViewBible`, `ViewOutline`, and Reference `3·Context`.
   - On `actionQuit`: if `delCmd := m.media.DeleteAllCmd(); delCmd != nil`, return `tea.Sequence(delCmd, tea.Quit)`.
   - On `WindowSizeMsg`, note change, scene change, or `forceReloadSnapshot`: call `syncAssetPreviews()` cleanly.

- [ ] **Step 4: Run tests and lint**

Run: `go test -v ./pkg/studio && golangci-lint run ./pkg/studio`
Expected: PASS, `0 issues.`.

- [ ] **Step 5: Commit**

```bash
git add pkg/studio/render.go pkg/studio/rewrite.go pkg/studio/surfaces.go pkg/studio/tui.go pkg/studio/rewrite_test.go pkg/studio/studio_test.go
git commit -m "feat(studio): render inline assets in Bible/Outline/Context and centered Lightbox overlay"
```

---

### Task 5: Mouse Interaction (Lightbox + Bible Asset Rows) & End-to-End Integration Tests

**Files:**
- Modify: `pkg/studio/mouse.go`
- Test: `pkg/studio/rewrite_test.go`

- [ ] **Step 1: Write failing tests for Lightbox outside-click, Lightbox wheel cycling, and Bible asset row clicks**

Add `TestAssetMouseClicksAndLightboxDismiss` to `pkg/studio/rewrite_test.go`:
- Opens `ViewBible` with 2 linked assets on Clara.
- Clicks asset row 1 in Bible detail panel → selects `AssetIdx == 1` (without opening Lightbox yet).
- Clicks asset row 1 a second time → opens `AssetPreviewOpen == true`.
- Mouse wheel down inside Lightbox cycles to next asset (`AssetIdx == 0`).
- Left-clicking outside the Lightbox card closes `AssetPreviewOpen == false`.

- [ ] **Step 2: Run tests to verify they fail**

Run: `go test -v -run TestAssetMouseClicksAndLightboxDismiss ./pkg/studio`
Expected: FAIL.

- [ ] **Step 3: Implement mouse handlers in `pkg/studio/mouse.go`**

1. In `handleMouseClick`:
   - Right after `if m.state.PaletteOpen`, add `if m.state.AssetPreviewOpen { return m.handleLightboxMouseClick(msg) }`:
     - Uses `computeLightboxBounds(width, innerHeight)` to check whether `(msg.X, msg.Y - bodyY)` is outside the card; if outside, closes Lightbox (`m.state.AssetPreviewOpen = false`, returns `m, m.syncAssetPreviews()`).
2. In `handleMouseWheelMsg`:
   - Right after `if m.state.PaletteOpen`, add `if m.state.AssetPreviewOpen` to step `AssetIdx` forward/backward and refresh Lightbox preview!
3. In `handleBibleDetailClick`:
   - Scan `formLines` for the `Assets (` header line (mirroring the existing `Relationships:` scan).
   - If `lineIdx` matches an asset row `i` (`0..len(noteAssets)-1`):
     - If `i == clampIndex(m.state.AssetIdx, len(noteAssets))`: open Lightbox (`m.openAssetLightbox()`).
     - Else: set `m.state.AssetIdx = i` and refresh inline thumbnail (`m.syncAssetPreviews()`).

- [ ] **Step 4: Run tests and lint**

Run: `go test -v ./pkg/studio && golangci-lint run ./pkg/studio`
Expected: PASS, `0 issues.`.

- [ ] **Step 5: Commit**

```bash
git add pkg/studio/mouse.go pkg/studio/rewrite_test.go
git commit -m "feat(studio): add mouse selection for Bible asset rows and Lightbox outside-click/wheel support"
```

---

### Task 6: Documentation (`docs/STUDIO.md`), `--once` Visual Checks & Full Verification Gate

**Files:**
- Modify: `docs/STUDIO.md`

- [ ] **Step 1: Update `docs/STUDIO.md`**
  - Document `--image-preview <auto|kitty|halfblock|off>` CLI flag and `studio.imagePreview` config option.
  - Document `Space a` (`p` Preview Lightbox · `o` Open Externally · `n`/`b` Next/Prev Asset), `Space n a` (Link Local Asset), `:asset` / `:open-asset` / `:link-asset`, and view-local `p` in Story Bible, Outline, and Reference `3·Context`.
  - Add a concise **Linked Assets & Native Image Previews** subsection covering Kitty Graphics Protocol Unicode Placeholders, automatic truecolor half-block fallback, metadata-only `--once` mode, non-blocking OS opener (`xdg-open`/`open`/`start`), Lightbox controls, and `Space n a` drag-and-drop linking.

- [ ] **Step 2: Run `--once` visual verification**
  - Build static binary (`mise run build`).
  - Verify `--once` rendering of Story Bible and Reference `3·Context` with linked assets (clean metadata-only output, zero raw escape leaks, zero line overflow).

- [ ] **Step 3: Run full project quality gate**
  - `mise run lint` (`0 issues.`)
  - `mise run vuln` (`No vulnerabilities found.`)
  - `CGO_ENABLED=0 go test -count=1 ./...` (all packages pass)
  - `CGO_ENABLED=0 racedetector test -short -count=1 ./pkg/assets/... ./pkg/studio/... ./cmd/...` (pass)
  - `mise run build` (exit 0)

- [ ] **Step 4: Commit documentation**

```bash
git add docs/STUDIO.md
git commit -m "docs(studio): document inline assets, Kitty/half-block previews, lightbox, and link-asset prompt"
```
