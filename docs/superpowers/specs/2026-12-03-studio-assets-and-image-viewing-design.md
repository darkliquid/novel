# `novel studio` Assets & Native Image Viewing Design

**Date:** 2026-12-03  
**Status:** Draft for Review  
**Scope:** Sub-project 2 — Surfacing linked Story Bible and scene assets in `novel studio`, native terminal image previews (Kitty Graphics Protocol Unicode Placeholders with automatic truecolor half-block fallback), a centered Asset Preview Lightbox overlay, cross-platform OS external opening (`xdg-open`/`open`/`start`), and a lightweight `Space n a` / `:link-asset` prompt.

---

## 1. Overview & Goals

`novel` already ships a complete local asset management layer (`pkg/assets`, `core.AssetMeta`, `assets/<id>.json` sidecars, `Note.Assets`, cover & scene illustration slots, CLI `novel asset link` / `novel asset prompt`, and MCP `link_asset` / `assemble_prompt`). However, `novel studio` never loads or renders those assets, forcing writers to drop out of the TUI to inspect character portraits, location plates, moodboards, or scene illustrations.

### Goals
- Surface linked assets inline inside existing Studio views without adding a separate gallery tab:
  - **Story Bible (`ViewBible`):** Inline `Assets (N)` section in the entity dossier with selectable asset rows and a compact thumbnail preview.
  - **Reference `3·Context` & Outline Scene Inspector (`ViewOutline`):** Inline `ASSETS (N)` block for scene illustrations targeting the active scene.
- Render native pixel-sharp image previews on Kitty-graphics-capable terminals (Kitty, Ghostty, WezTerm, Konsole) using **Kitty Graphics Protocol Unicode Placeholders (`U=1` + `U+10EEEE`)**, with automatic **24-bit truecolor Unicode half-block (`▀`)** fallback on other interactive terminals, and clean metadata-only output in `--once` / `"off"` mode.
- Provide a centered **Asset Preview Lightbox** overlay (`Space a p` / `:asset` / view-local `p` / clicking selected asset) with large preview, metadata, `←`/`→` cycling, `o`/`Enter` external OS launch, and `Esc`/`q`/outside-click dismissal.
- Support cross-platform non-blocking external opening (`xdg-open` on Linux, `open` on macOS, `cmd /c start ""` on Windows) for **any** file type (images, PDFs, SVG, audio, reference documents).
- Add a lightweight **`Space n a` / `:link-asset`** prompt to attach local files directly to the active Story Bible note or scene (with `~/` expansion and drag-and-drop quote stripping).
- Stay 100% pure-Go (`CGO_ENABLED=0`) with **zero new third-party dependencies** (reusing `github.com/charmbracelet/x/ansi/kitty`, `golang.org/x/image/webp`, `golang.org/x/image/draw`, and stdlib `image/png`, `image/jpeg`, `image/gif`).

### Non-Goals
- Dedicated `7:Assets` full-project gallery tab (assets stay inline where writers need them).
- Image editing, cropping, or in-app AI image generation (generation remains external per `AGENTS.md`).
- Sixel or iTerm2 proprietary escape sequences in this pass (Kitty Unicode Placeholders + universal truecolor half-block fallback cover all modern terminals cleanly without cell-buffer corruption).

---

## 2. Architecture & Component Boundaries

### New Files
- **`pkg/studio/media.go`** — Pure-Go image preview engine & OS opener:
  - `ImagePreviewMode` (`ImageModeAuto`, `ImageModeKitty`, `ImageModeHalfBlock`, `ImageModeOff`), `ParseImagePreviewMode`, `DetectImagePreviewMode`.
  - Pure-Go image decoding (PNG, JPEG, GIF, WebP) + aspect-ratio-preserving resize (`golang.org/x/image/draw.BiLinear`, accounting for `2:1` terminal cell aspect ratio).
  - Kitty Graphics Protocol (`U=1` Virtual Placement via `kitty.EncodeGraphics` + tmux DCS passthrough when `$TMUX != ""` + `U+10EEEE` Unicode Placeholder grid with `kitty.Diacritic` row/col markers + `kitty.DeleteAll` cleanup on exit/eviction).
  - Truecolor half-block (`▀`) ANSI renderer for non-Kitty interactive terminals.
  - Bounded LRU `mediaCache` (cap `16` entries, keyed by `(assetID, cols, rows, mode, fileMtime)`) so 500ms ticks and scrolling never re-decode images.
  - Cross-platform non-blocking OS opener (`buildExternalOpenCmd`, `openExternalFileCmd`) returning `assetOpenResultMsg`.
- **`pkg/studio/media_test.go`** — Unit tests for capability detection, mode parsing, PNG/JPEG/GIF/WebP half-block rendering, Kitty placeholder encoding + diacritics + tmux passthrough + cleanup, bounded cache eviction/mtime invalidation, non-image detection, and OS opener command construction.

### Updated Files
- **`pkg/assets/assets.go`** & **`pkg/assets/assets_test.go`** — Add `ResolveAssetPath(proj *storage.Project, meta core.AssetMeta) (string, bool)` checking `proj.BibleRoots()` (book root + shared Series World Bible root) and existing absolute paths for uncopied links.
- **`pkg/core/types.go`** — Add `ImagePreview string` (`json:"imagePreview,omitempty"`) to `StudioConfig`.
- **`pkg/studio/snapshot.go`** — Include `assets/` in `ComputeDiskStamp` (book root + linked shared Bible root when distinct); load `AssetsByTarget map[string][]core.AssetMeta` and `AssetPaths map[string]string` in `BuildDataSnapshot` (metadata sidecars only — zero pixel decoding).
- **`pkg/studio/render.go`** — Add `AssetIdx int`, `AssetPreviewOpen bool`, `ImagePreviewMode ImagePreviewMode`, and `InlineThumbView string` / `LightboxPreviewView string` to `ViewState`; render inline `Assets (N)` section + compact thumbnail in `buildBibleFormLines`; render centered Asset Preview Lightbox overlay in `RenderFrame`.
- **`pkg/studio/rewrite.go`** & **`pkg/studio/surfaces.go`** — Render `ASSETS (N)` scene illustration block in Reference `3·Context` and Outline scene inspector.
- **`pkg/studio/keymap.go`** & **`pkg/studio/whichkey.go`** — Register `preview_asset`, `open_asset`, `next_asset`, `prev_asset`, and `link_asset` in `CanonicalActions()`; add `catAssets = "Assets"` and `a` group fallback in `inferLeaderGroupLabel`.
- **`pkg/studio/editor.go`** — Add `PromptLinkAsset` to `PromptKind` with `~/` expansion, drag-and-drop quote stripping, automatic target/slot inference, validation, and `assets.LinkAsset(..., copyFile=true)`.
- **`pkg/studio/tui.go`** — Hold `mediaCache` on `Model`, emit `tea.Raw` Kitty transmit commands lazily when an image preview is rendered or resized, emit `kitty.DeleteAll` on quit, handle `assetOpenResultMsg`, route Lightbox modal keys (`←`/`→`/`h`/`l`/`[`/`]`/`o`/`Enter`/`Esc`/`q`), view-local `p` preview, and `:asset` / `:open-asset` / `:link-asset` commands.
- **`pkg/studio/mouse.go`** — Handle clicking outside the Lightbox card to close it, and clicking asset rows in Story Bible to select (or open Lightbox on second click).
- **`cmd/novel/commands/studio.go`** — Add `--image-preview <auto|kitty|halfblock|off>` flag to `novel studio` and pass through `Options.ImagePreview`.
- **`docs/STUDIO.md`** — Document inline assets, Asset Preview Lightbox, Kitty/half-block preview modes (`studio.imagePreview`), external OS opening, and `Space n a` / `:link-asset`.

---

## 3. Data Layer & Pure-Go Media Pipeline

### 3.1 Asset Path Resolution & Snapshot Metadata
- **`assets.ResolveAssetPath(proj *storage.Project, meta core.AssetMeta) (string, bool)`:**
  1. If `meta.FileName == ""` return `("", false)`.
  2. If `filepath.IsAbs(meta.FileName)`: stat it; if regular file exists return `(meta.FileName, true)`.
  3. For each `root` in `proj.BibleRoots()` (book root first, then shared Series World Bible root if linked): check `cand := filepath.Join(root, "assets", meta.FileName)`; if regular file exists return `(cand, true)`.
  4. Otherwise return `("", false)`.
- **`DataSnapshot` fields:**
  - `AssetsByTarget map[string][]core.AssetMeta` — grouped by `meta.TargetID`, preserving chronological order from `assets.ListAssets(proj, "")`. Also attaches any `AssetMeta` referenced by `note.Assets` whose `TargetID` matches or is referenced by ID so manually linked IDs always appear.
  - `AssetPaths map[string]string` — maps `meta.ID` to its resolved absolute path (empty if missing on disk).
- **`ComputeDiskStamp`:** Add `{rel: "assets", descend: false}` to the book root stamp directories (and check shared Bible root `assets/` when `proj.BibleRoot() != proj.Root` via `ComputeDiskStampForProject` or appending shared root stamp).

### 3.2 Image Capability Detection & Configuration
- `core.StudioConfig.ImagePreview` (and CLI `--image-preview`) accepts `""` / `"auto"` (default), `"kitty"`, `"halfblock"`, or `"off"`.
- `DetectImagePreviewMode(spec string, interactive bool, lookupEnv func(string) string) ImagePreviewMode`:
  - If `!interactive` (`--once` mode): always returns `ImageModeOff` (never emits raw Kitty escape sequences or ANSI pixel blocks into non-interactive snapshots).
  - `"off"` → `ImageModeOff`; `"kitty"` → `ImageModeKitty`; `"halfblock"` → `ImageModeHalfBlock`.
  - `"auto"`:
    - Returns `ImageModeKitty` when any of: `KITTY_WINDOW_ID != ""`, `TERM == "xterm-kitty"`, `TERM_PROGRAM` (case-insensitive) in `{"ghostty", "wezterm", "kitty"}`, or `KONSOLE_VERSION != ""`.
    - Otherwise returns `ImageModeHalfBlock`.

### 3.3 Rendering Engines & Bounded Cache (`pkg/studio/media.go`)
- **Previewable image check (`isPreviewableImage(meta core.AssetMeta, absPath string) bool`):**
  - True when `meta.MimeType` is `image/png`, `image/jpeg`, `image/gif`, or `image/webp`, OR file extension is `.png`, `.jpg`, `.jpeg`, `.gif`, or `.webp`.
  - Non-image assets (PDF, SVG, MP3/WAV, Markdown, etc.) skip image decoding completely and render a clean metadata card (`[PDF]`, file size, path, `[o] Open Externally`).
- **Aspect-ratio cell fitting (`fitImageCells(imgW, imgH, maxCols, maxRows int) (cols, rows int)`):**
  - Terminal cells are approximately `1:2` (width:height). Compute target `(cols, rows)` inside `[1..maxCols] × [1..maxRows]` preserving `imgW / (imgH * 0.5)` so portraits and landscape plates never stretch or squash.
- **Half-block renderer (`renderHalfBlock(img image.Image, cols, rows int) string`):**
  - Resizes `img` to `(cols, rows*2)` via `golang.org/x/image/draw.BiLinear.Scale`.
  - For each terminal row `y` (`0..rows-1`), pairs pixel rows `2*y` (top, foreground) and `2*y+1` (bottom, background) into a styled `▀` (`\u2580`) cell using 24-bit RGB hex colors (`lipgloss.Color` / direct SGR `\x1b[38;2;r;g;b;48;2;r;g;bm▀`) with reset at end of line.
- **Kitty Unicode Placeholder renderer (`encodeKittyImage` + `renderKittyPlaceholderGrid`):**
  - Resizes `img` to pixel dimensions appropriate for `(cols, rows)` (e.g., `cols*16 × rows*32`, capped at `960×960` to keep base64 payload small and fast) and encodes PNG bytes in memory.
  - Encodes transmit sequence via `kitty.EncodeGraphics(&buf, resized, &kitty.Options{Action: kitty.TransmitDisplay, VirtualPlacement: true, ID: int(imgID), Columns: cols, Rows: rows, Format: kitty.PNG, Chunk: true, Quiet: 2})`.
  - When `TMUX != ""`, wraps each APC chunk (`\x1b_G...\x1b\\`) in tmux DCS passthrough (`\x1bPtmux;` with doubled `\x1b` and terminating `\x1b\\`).
  - Placeholder grid: sets foreground color to the 24-bit RGB encoding of `imgID` (`r=(id>>16)&0xff, g=(id>>8)&0xff, b=id&0xff`) and emits `kitty.Placeholder` (`\U0010EEEE`) + `kitty.Diacritic(row)` + `kitty.Diacritic(col)` for each `(row, col)` cell.
  - **Lifecycle & cleanup:** `mediaCache` tracks transmitted `imgID`s (capped at `16` entries with LRU eviction). Evicting a Kitty entry or quitting Studio emits `kitty.EncodeGraphics(..., &kitty.Options{Action: kitty.Delete, Delete: kitty.DeleteID, ID: int(id), Quiet: 2})` (or `kitty.DeleteAll` on quit) via `tea.Raw` so terminal memory never leaks.

---

## 4. Inline Asset Surfaces, Lightbox Overlay & OS Opener

### 4.1 Inline Asset Surfaces
- **Story Bible (`ViewBible` — `buildBibleFormLines`):**
  - When `assets := snap.AssetsForTarget(n.ID)` is non-empty, renders an `Assets (N)` section between `Notes` and `Relationships`:
    - Header: `Assets (N)  (p:preview · Space a o:open · Space n a:link)` (omitted cleanly when `len(assets) == 0` so empty notes stay uncluttered; Bible selector header adds `[Space n a] link` hint).
    - Selectable rows: `▶ [portrait] ast-1a2b3c4d.png · 1024×1024` (or `(missing on disk)` in `Danger` style if unresolved).
    - Compact inline thumbnail (`maxCols = min(28, contentWidth/2)`, `maxRows = 10`) rendered for the currently selected image asset when `ImagePreviewMode != ImageModeOff` and the file is a previewable image.
- **Reference `3·Context` (`renderRefContextLines`):**
  - Below Dramaturgy and Darlings, when the active scene has linked assets (`snap.AssetsForTarget(sv.Scene.ID)`), renders `ASSETS · THIS SCENE (N)` listing each illustration's slot, filename, and prompt preview (`p` opens Lightbox).
- **Outline Scene Inspector (`ViewOutline`):**
  - In the scene detail panel (split and stacked layouts), when the active scene has linked assets, displays a compact `Assets (N)` list (`[scene_illustration] filename`) with `p` to open Lightbox.

### 4.2 Centered Asset Preview Lightbox Overlay
- State on `ViewState`: `AssetPreviewOpen bool`, `AssetPreviewTargetID string`, `AssetPreviewTitle string`, `AssetIdx int`, `LightboxPreviewView string`, `LightboxDims string`, `LightboxFileSize int64`.
- Rendered in `RenderFrame` via the same overlay slot as Command Palette (taking precedence over normal body while preserving underlying view/cursor/paused draft):
  - Card width: `min(max(52, width-6), 110)`; card height: `min(max(14, innerHeight-2), innerHeight)`.
  - **Header row:** `✦ ASSET PREVIEW  [1/N]  <slot> · <target title>` on left; mode pill `[kitty]` / `[halfblock]` / `[meta]` on right.
  - **Preview area:** Centered image preview sized to `(cardInnerW, max(4, cardInnerH-8))` (or a clean centered non-image file card showing MIME/extension badge, size, and path).
  - **Metadata block:** Filename + pixel dimensions + human-readable file size; `Prompt:` (if non-empty, wrapped/truncated to 2 lines); `Notes:` (if non-empty); `Path:`.
  - **Footer hint:** `←/→: Cycle  •  o/Enter: Open Externally  •  Esc/q: Close`.
- **Keyboard inside Lightbox (`handleLightboxKey`):**
  - `Esc`, `q`: close Lightbox cleanly, restoring prior view/focus.
  - `←`/`h`/`[`: previous asset (wraps around); `→`/`l`/`]`: next asset (wraps around).
  - `o`, `Enter`: open active asset externally via `openExternalFileCmd`.
- **Mouse:**
  - Clicking outside the Lightbox card closes it (matching `handlePaletteMouseClick`).
  - In `ViewBible` detail panel, clicking an asset row selects that asset; clicking the already-selected asset row opens the Lightbox.

### 4.3 Non-Blocking Cross-Platform OS Opener
- `buildExternalOpenCmd(goos, absPath string) (string, []string)`:
  - `"darwin"` → `"open", []string{absPath}`
  - `"windows"` → `"cmd", []string{"/c", "start", "", absPath}`
  - default (Linux/BSD) → `"xdg-open", []string{absPath}`
- `openExternalFileCmd(absPath string) tea.Cmd`:
  - Validates `os.Stat(absPath)` (rejects missing files and directories cleanly).
  - Starts subprocess with `Stdin = nil`, `Stdout = nil`, `Stderr = nil` (or `/dev/null`) so external GUI programs never write to the Bubble Tea TTY, reaps process in a goroutine to avoid zombies, and returns `assetOpenResultMsg{FileName: filepath.Base(absPath), Err: err}`.
  - `Model.Update` handles `assetOpenResultMsg`, setting `StatusBanner` to `"opened " + msg.FileName` or `"open failed: " + msg.Err.Error()`.

---

## 5. Keybindings & `Space n a` Link-Asset Flow

### 5.1 Canonical Actions (`pkg/studio/keymap.go`)
Add `catAssets = "Assets"` and 5 canonical actions:

| Action ID | Category | Modal Default | Classic Default | Command | Behavior |
| :--- | :--- | :--- | :--- | :--- | :--- |
| `preview_asset` | `Assets` | `["<leader> a p"]` | `[]` | `:asset` | Open Asset Preview Lightbox for active note/scene (also view-local `p` in `ViewBible`, `ViewOutline`, and Reference `3·Context` when target has assets). |
| `open_asset` | `Assets` | `["<leader> a o"]` | `[]` | `:open-asset` | Open selected asset externally via OS handler. |
| `next_asset` | `Assets` | `["<leader> a n"]` | `[]` | — | Select next asset on active note/scene. |
| `prev_asset` | `Assets` | `["<leader> a b"]` | `[]` | — | Select previous asset on active note/scene. |
| `link_asset` | `New` | `["<leader> n a"]` | `[]` | `:link-asset` | Open `PromptLinkAsset` bar to attach a local file to active note or scene. |

- Add `case "a": return catAssets` to `inferLeaderGroupLabel` in `pkg/studio/keymap.go`.
- View-local `p` in `ViewBible`, `ViewOutline`, and Reference `3·Context` opens the Lightbox only when the active note/scene has `>= 1` asset (otherwise shows `"no assets linked — press Space n a to link"` in `StatusBanner`, never conflicting with `REVIEW` mode's `p` or Classic `p` previous-scene because `p` is checked only in modal mode!).

### 5.2 `Space n a` / `:link-asset` Prompt (`PromptLinkAsset`)
- Adds `PromptLinkAsset` to `PromptKind` in `pkg/studio/editor.go`.
- Prompt label: `"Link Asset: "`, placeholder: `"/path/to/file.png [portrait|location_plate|scene_illustration|moodboard|cover]"`.
- Input parser (`parseLinkAssetInput(raw string, defaultSlot core.AssetSlot) (path string, slot core.AssetSlot)`):
  - Trims whitespace; if input starts with `"` or `'`, parses the quoted path up to the matching closing quote, then checks any trailing token as an optional valid `core.AssetSlot`.
  - Otherwise, if the final space-separated token is a recognized `core.AssetSlot` (`portrait`, `turnaround`, `location_plate`, `scene_illustration`, `moodboard`, `cover`), splits it off as `slot` and treats the preceding text as `path` (preserving spaces inside unquoted paths!).
  - Expands leading `~/` via `os.UserHomeDir()`.
- Target & default slot resolution:
  - In `ViewBible` (with active note): `targetID = note.ID`; default slot = `AssetSlotLocationPlate` if `note.Type == NoteTypeLocation`, else `AssetSlotPortrait`.
  - In `ViewManuscript`, `ViewOutline`, `ViewReference` (with active scene): `targetID = sv.Scene.ID`; default slot = `AssetSlotSceneIllustration`.
  - If explicit slot is `"cover"`, sets `targetID = ""` (attaching to book cover via `assets.LinkAsset`).
- Validates `info, err := os.Stat(path)` (`err == nil && !info.IsDir()`), calls `assets.LinkAsset(proj, path, targetID, slot, "", "", nil, true)`, calls `m.forceReloadSnapshot()`, selects the newly linked asset (`AssetIdx`), and sets `StatusBanner = fmt.Sprintf("linked %s (%s)", meta.FileName, meta.Slot)`.

---

## 6. Verification & Testing Plan

1. **Asset Path Resolution (`pkg/assets/assets_test.go`):**
   - `ResolveAssetPath` resolves copied assets in book root `assets/`, assets in a linked shared Series World Bible `assets/`, uncopied absolute paths, and returns `("", false)` for missing files.
2. **Media Engine & OS Opener (`pkg/studio/media_test.go`):**
   - `ParseImagePreviewMode` and `DetectImagePreviewMode` across `--once`, `"off"`, `"kitty"`, `"halfblock"`, and `"auto"` env combinations (`KITTY_WINDOW_ID`, `TERM=xterm-kitty`, `TERM_PROGRAM=ghostty/WezTerm`, `KONSOLE_VERSION`, plain xterm).
   - `fitImageCells` aspect-ratio preservation for portrait, landscape, square, and narrow bounds.
   - `renderHalfBlock` on programmatically generated PNG, JPEG, GIF, and WebP images (exact row/col dimensions, `▀` cells, 24-bit RGB SGR).
   - Kitty Unicode Placeholder encoding: verifies `kitty.EncodeGraphics` APC chunks (`a=T`, `U=1`, `f=100`, `q=2`), tmux DCS passthrough wrapping when `TMUX != ""`, `U+10EEEE` + `kitty.Diacritic` grid dimensions, bounded `mediaCache` hit/LRU eviction/mtime invalidation, and `kitty.DeleteAll` on quit.
   - `isPreviewableImage` false for `.pdf`, `.svg`, `.mp3` (renders non-image metadata card).
   - `buildExternalOpenCmd` returns exact argv for `linux`, `darwin`, `windows`, and `openExternalFileCmd` rejects missing files & directories cleanly.
3. **Studio Integration, Lightbox, Link Prompt & Mouse (`pkg/studio/whichkey_test.go`, `pkg/studio/studio_test.go`):**
   - Story Bible inline `Assets (N)` section + thumbnail (halfblock in interactive mode, metadata-only in `--once`), Reference `3·Context` & Outline `ASSETS` blocks.
   - Lightbox open (`Space a p`, `:asset`, view-local `p`), `←`/`→` cycling, `Esc`/`q`/outside-click closing, mouse click on Bible asset rows.
   - `Space n a` / `:link-asset` with quoted path, `~/` expansion, default slot inference (character → `portrait`, location → `location_plate`, scene → `scene_illustration`), explicit slot override, missing-file error banner, and disk hot-reload via `ComputeDiskStamp`.
4. **Full Gate:**
   - `mise run check` (`golangci-lint`, `govulncheck`, `go test ./...`, `racedetector test -short ./...` with `CGO_ENABLED=0`), `mise run build`, and `--once` visual checks on Story Bible & Reference `3·Context`.
