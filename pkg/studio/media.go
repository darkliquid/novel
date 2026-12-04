package studio

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	_ "image/gif"  // Register GIF decoder for image.Decode.
	_ "image/jpeg" // Register JPEG decoder for image.Decode.
	_ "image/png"  // Register PNG decoder for image.Decode.
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/ansi/kitty"
	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp" // Register WebP decoder for image.Decode.
)

const (
	mediaCacheMaxEntries  = 16
	kittyCellPxW          = 16
	kittyCellPxH          = 32
	kittyMaxPx            = 960
	kittyMaxDiacritics    = 297
	kittyQuietSuppressAll = 2
	kittyID24BitMask      = 0x00ffffff
	cellAspectRatio       = 2.0
	halfBlockRowsPerCell  = 2
	rgbShiftRed           = 16
	rgbShiftGreen         = 8
	rgbMask               = 0xff
	alphaMax              = 255
	halfBlockBgR          = 24
	halfBlockBgG          = 24
	halfBlockBgB          = 28

	ansiESC        = "\x1b"
	ansiESCDoubled = "\x1b\x1b"
	ansiST         = "\x1b\\"
	kittyAPCPrefix = "\x1b_G"
	tmuxDCSPrefix  = "\x1bPtmux;"
	upperHalfBlock = "\u2580"
)

// ImagePreviewMode controls how raster image assets are rendered in the studio TUI.
type ImagePreviewMode int

const (
	// ImageModeOff disables inline image rendering.
	ImageModeOff ImagePreviewMode = iota
	// ImageModeHalfBlock renders images using 24-bit RGB Unicode upper-half blocks.
	ImageModeHalfBlock
	// ImageModeKitty renders images using the Kitty graphics protocol with Unicode placeholders.
	ImageModeKitty
	// ImageModeAuto selects Kitty on capable terminals and falls back to half-block rendering.
	ImageModeAuto
)

// Label returns the canonical CLI/status label for the preview mode.
func (m ImagePreviewMode) Label() string {
	switch m {
	case ImageModeOff:
		return "off"
	case ImageModeHalfBlock:
		return "halfblock"
	case ImageModeKitty:
		return "kitty"
	case ImageModeAuto:
		return "auto"
	default:
		return "off"
	}
}

// ParseImagePreviewMode parses a user-supplied image preview mode string.
func ParseImagePreviewMode(raw string) (ImagePreviewMode, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "auto":
		return ImageModeAuto, nil
	case "kitty":
		return ImageModeKitty, nil
	case "halfblock":
		return ImageModeHalfBlock, nil
	case "off":
		return ImageModeOff, nil
	default:
		return ImageModeOff, fmt.Errorf("invalid image preview mode %q (expected auto, kitty, halfblock, or off)", raw)
	}
}

// DetectImagePreviewMode resolves the effective image preview mode from user spec and terminal environment.
func DetectImagePreviewMode(spec string, interactive bool, getenv func(string) string) ImagePreviewMode {
	if !interactive {
		return ImageModeOff
	}

	mode, err := ParseImagePreviewMode(spec)
	if err != nil {
		return ImageModeHalfBlock
	}

	switch mode {
	case ImageModeOff, ImageModeHalfBlock, ImageModeKitty:
		return mode
	case ImageModeAuto:
		if supportsKittyGraphics(getenv) {
			return ImageModeKitty
		}
		return ImageModeHalfBlock
	default:
		return ImageModeOff
	}
}

func supportsKittyGraphics(getenv func(string) string) bool {
	if getenv == nil {
		return false
	}
	if strings.TrimSpace(getenv("KITTY_WINDOW_ID")) != "" {
		return true
	}
	if strings.TrimSpace(getenv("KONSOLE_VERSION")) != "" {
		return true
	}
	term := strings.ToLower(strings.TrimSpace(getenv("TERM")))
	if term == "xterm-kitty" || strings.Contains(term, "kitty") {
		return true
	}
	termProgram := strings.ToLower(strings.TrimSpace(getenv("TERM_PROGRAM")))
	switch termProgram {
	case "ghostty", "wezterm":
		return true
	default:
		return false
	}
}

func isPreviewableImage(path string) bool {
	switch strings.ToLower(filepath.Ext(strings.TrimSpace(path))) {
	case ".png", ".jpg", ".jpeg", ".gif", ".webp":
		return true
	default:
		return false
	}
}

func readImageDimensions(absPath string) (int, int, bool) {
	cleanPath := filepath.Clean(absPath)
	f, err := os.Open(cleanPath)
	if err != nil {
		return 0, 0, false
	}
	defer func() {
		_ = f.Close()
	}()

	cfg, _, err := image.DecodeConfig(f)
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 {
		return 0, 0, false
	}
	return cfg.Width, cfg.Height, true
}

func decodeImageFile(absPath string) (image.Image, error) {
	cleanPath := filepath.Clean(absPath)
	f, err := os.Open(cleanPath)
	if err != nil {
		return nil, err
	}
	defer func() {
		_ = f.Close()
	}()

	img, _, err := image.Decode(f)
	if err != nil {
		return nil, err
	}
	return img, nil
}

func formatImageDims(w, h int) string {
	if w <= 0 || h <= 0 {
		return ""
	}
	return fmt.Sprintf("%d×%d", w, h)
}

func fitImageCells(imgW, imgH, maxCols, maxRows int) (int, int) {
	boundCols := max(1, maxCols)
	boundRows := max(1, maxRows)
	if imgW <= 0 || imgH <= 0 {
		return 1, 1
	}

	targetRatio := (float64(imgW) / float64(imgH)) * cellAspectRatio
	cols := boundCols
	rows := int(math.Round(float64(cols) / targetRatio))
	if rows > boundRows {
		rows = boundRows
		cols = int(math.Round(float64(rows) * targetRatio))
	}

	cols = min(boundCols, max(1, cols))
	rows = min(boundRows, max(1, rows))
	return cols, rows
}

func scaleImageOverDarkBg(img image.Image, dstW, dstH int) *image.RGBA {
	w := max(1, dstW)
	h := max(1, dstH)
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	bg := color.RGBA{R: halfBlockBgR, G: halfBlockBgG, B: halfBlockBgB, A: alphaMax}
	draw.Draw(dst, dst.Bounds(), &image.Uniform{C: bg}, image.Point{}, draw.Src)
	draw.BiLinear.Scale(dst, dst.Bounds(), img, img.Bounds(), draw.Over, nil)
	return dst
}

func renderHalfBlock(img image.Image, cols, rows int) string {
	c := max(1, cols)
	r := max(1, rows)
	scaled := scaleImageOverDarkBg(img, c, r*halfBlockRowsPerCell)

	var b strings.Builder
	for row := range r {
		topY := row * halfBlockRowsPerCell
		botY := topY + 1
		for col := range c {
			top := scaled.RGBAAt(col, topY)
			bot := scaled.RGBAAt(col, botY)
			fmt.Fprintf(&b, "\x1b[38;2;%d;%d;%d;48;2;%d;%d;%dm%s",
				top.R, top.G, top.B, bot.R, bot.G, bot.B, upperHalfBlock)
		}
		b.WriteString(ansiReset)
		if row < r-1 {
			b.WriteByte('\n')
		}
	}
	return b.String()
}

func scaleForKitty(img image.Image, cols, rows int) image.Image {
	bounds := img.Bounds()
	srcW := bounds.Dx()
	srcH := bounds.Dy()
	if srcW <= 0 || srcH <= 0 {
		return img
	}

	maxW := min(max(1, cols)*kittyCellPxW, kittyMaxPx)
	maxH := min(max(1, rows)*kittyCellPxH, kittyMaxPx)
	if srcW <= maxW && srcH <= maxH {
		return img
	}

	scale := min(float64(maxW)/float64(srcW), float64(maxH)/float64(srcH))
	dstW := max(1, int(math.Round(float64(srcW)*scale)))
	dstH := max(1, int(math.Round(float64(srcH)*scale)))
	return scaleImageOverDarkBg(img, dstW, dstH)
}

func encodeKittyTransmit(img image.Image, kittyID uint32, cols, rows int, inTmux bool) (string, error) {
	c := min(max(1, cols), kittyMaxDiacritics)
	r := min(max(1, rows), kittyMaxDiacritics)
	scaled := scaleForKitty(img, c, r)
	opts := &kitty.Options{
		Action:           kitty.TransmitAndPut,
		Format:           kitty.PNG,
		Transmission:     kitty.Direct,
		ID:               int(kittyID & kittyID24BitMask),
		Columns:          c,
		Rows:             r,
		VirtualPlacement: true,
		Quiet:            kittyQuietSuppressAll,
		Chunk:            true,
	}
	if inTmux {
		opts.ChunkFormatter = wrapTmuxDCS
	}

	var buf bytes.Buffer
	if err := kitty.EncodeGraphics(&buf, scaled, opts); err != nil {
		return "", err
	}
	return buf.String(), nil
}

func wrapTmuxDCS(seq string) string {
	if seq == "" {
		return ""
	}
	if !strings.Contains(seq, kittyAPCPrefix) {
		return tmuxDCSPrefix + strings.ReplaceAll(seq, ansiESC, ansiESCDoubled) + ansiST
	}

	var b strings.Builder
	remaining := seq
	for len(remaining) > 0 {
		endIdx := strings.Index(remaining, ansiST)
		if endIdx < 0 {
			b.WriteString(tmuxDCSPrefix)
			b.WriteString(strings.ReplaceAll(remaining, ansiESC, ansiESCDoubled))
			b.WriteString(ansiST)
			break
		}
		chunk := remaining[:endIdx+len(ansiST)]
		b.WriteString(tmuxDCSPrefix)
		b.WriteString(strings.ReplaceAll(chunk, ansiESC, ansiESCDoubled))
		b.WriteString(ansiST)
		remaining = remaining[endIdx+len(ansiST):]
	}
	return b.String()
}

func renderKittyPlaceholderGrid(kittyID uint32, cols, rows int) string {
	c := min(max(1, cols), kittyMaxDiacritics)
	r := min(max(1, rows), kittyMaxDiacritics)
	red := (kittyID >> rgbShiftRed) & rgbMask
	green := (kittyID >> rgbShiftGreen) & rgbMask
	blue := kittyID & rgbMask
	fg := fmt.Sprintf("\x1b[38;2;%d;%d;%dm", red, green, blue)

	var b strings.Builder
	for row := range r {
		b.WriteString(fg)
		rowDia := kitty.Diacritic(row)
		for col := range c {
			b.WriteRune(kitty.Placeholder)
			b.WriteRune(rowDia)
			b.WriteRune(kitty.Diacritic(col))
		}
		b.WriteString(ansiReset)
		if row < r-1 {
			b.WriteByte('\n')
		}
	}
	return b.String()
}

func encodeKittyDeleteID(kittyID uint32, inTmux bool) string {
	seq := ansi.KittyGraphics(
		nil,
		"a=d",
		"d=I",
		fmt.Sprintf("i=%d", kittyID&kittyID24BitMask),
		fmt.Sprintf("q=%d", kittyQuietSuppressAll),
	)
	if inTmux {
		return wrapTmuxDCS(seq)
	}
	return seq
}

func encodeKittyDeleteAll(inTmux bool) string {
	seq := ansi.KittyGraphics(
		nil,
		"a=d",
		"d=A",
		fmt.Sprintf("q=%d", kittyQuietSuppressAll),
	)
	if inTmux {
		return wrapTmuxDCS(seq)
	}
	return seq
}

type mediaCacheKey struct {
	assetID   string
	absPath   string
	mtimeNano int64
	size      int64
	cols      int
	rows      int
	mode      ImagePreviewMode
}

type mediaCacheEntry struct {
	preview string
	dims    string
	kittyID uint32
}

type mediaCache struct {
	entries          map[mediaCacheKey]*mediaCacheEntry
	lru              []mediaCacheKey
	nextKittyID      uint32
	inTmux           bool
	transmittedKitty bool
}

func newMediaCache(inTmux bool) *mediaCache {
	return &mediaCache{
		entries: make(map[mediaCacheKey]*mediaCacheEntry, mediaCacheMaxEntries),
		lru:     make([]mediaCacheKey, 0, mediaCacheMaxEntries),
		inTmux:  inTmux,
	}
}

func (c *mediaCache) allocKittyID() uint32 {
	c.nextKittyID = (c.nextKittyID + 1) & kittyID24BitMask
	if c.nextKittyID == 0 {
		c.nextKittyID = 1
	}
	return c.nextKittyID
}

func (c *mediaCache) touchLRU(key mediaCacheKey) {
	if idx := slices.Index(c.lru, key); idx >= 0 {
		c.lru = slices.Delete(c.lru, idx, idx+1)
	}
	c.lru = append(c.lru, key)
}

func (c *mediaCache) evictStaleForFile(absPath string, mtimeNano, size int64) string {
	var deletes strings.Builder
	kept := make([]mediaCacheKey, 0, len(c.lru))
	for _, k := range c.lru {
		if k.absPath == absPath && (k.mtimeNano != mtimeNano || k.size != size) {
			if entry, ok := c.entries[k]; ok {
				if entry.kittyID > 0 {
					deletes.WriteString(encodeKittyDeleteID(entry.kittyID, c.inTmux))
				}
				delete(c.entries, k)
			}
			continue
		}
		kept = append(kept, k)
	}
	c.lru = kept
	return deletes.String()
}

func (c *mediaCache) evictIfFull() string {
	var deletes strings.Builder
	for len(c.lru) >= mediaCacheMaxEntries {
		oldest := c.lru[0]
		c.lru = c.lru[1:]
		if entry, ok := c.entries[oldest]; ok {
			if entry.kittyID > 0 {
				deletes.WriteString(encodeKittyDeleteID(entry.kittyID, c.inTmux))
			}
			delete(c.entries, oldest)
		}
	}
	return deletes.String()
}

func (c *mediaCache) Render(
	assetID, absPath string,
	cols, rows int,
	mode ImagePreviewMode,
) (string, string, tea.Cmd, bool) {
	if c == nil || !isPreviewableImage(absPath) {
		return "", "", nil, false
	}

	info, err := os.Stat(absPath)
	if err != nil || info.IsDir() {
		return "", "", nil, false
	}

	if mode == ImageModeOff {
		if w, h, ok := readImageDimensions(absPath); ok {
			return "", formatImageDims(w, h), nil, false
		}
		return "", "", nil, false
	}

	key := mediaCacheKey{
		assetID:   assetID,
		absPath:   absPath,
		mtimeNano: info.ModTime().UnixNano(),
		size:      info.Size(),
		cols:      cols,
		rows:      rows,
		mode:      mode,
	}
	if entry, ok := c.entries[key]; ok {
		c.touchLRU(key)
		return entry.preview, entry.dims, nil, true
	}

	img, err := decodeImageFile(absPath)
	if err != nil {
		return "", "", nil, false
	}

	bounds := img.Bounds()
	dims := formatImageDims(bounds.Dx(), bounds.Dy())
	fitCols, fitRows := fitImageCells(bounds.Dx(), bounds.Dy(), cols, rows)

	var (
		preview string
		kittyID uint32
		rawSeq  strings.Builder
	)

	rawSeq.WriteString(c.evictStaleForFile(absPath, key.mtimeNano, key.size))

	switch mode {
	case ImageModeKitty:
		fitCols = min(fitCols, kittyMaxDiacritics)
		fitRows = min(fitRows, kittyMaxDiacritics)
		kittyID = c.allocKittyID()
		txSeq, txErr := encodeKittyTransmit(img, kittyID, fitCols, fitRows, c.inTmux)
		if txErr != nil {
			return "", dims, nil, false
		}
		rawSeq.WriteString(c.evictIfFull())
		rawSeq.WriteString(txSeq)
		preview = renderKittyPlaceholderGrid(kittyID, fitCols, fitRows)
		c.transmittedKitty = true
	case ImageModeHalfBlock, ImageModeAuto:
		rawSeq.WriteString(c.evictIfFull())
		preview = renderHalfBlock(img, fitCols, fitRows)
	case ImageModeOff:
		return "", dims, nil, false
	}

	c.entries[key] = &mediaCacheEntry{
		preview: preview,
		dims:    dims,
		kittyID: kittyID,
	}
	c.touchLRU(key)

	var rawCmd tea.Cmd
	if rawSeq.Len() > 0 {
		rawCmd = tea.Raw(rawSeq.String())
	}
	return preview, dims, rawCmd, true
}

func (c *mediaCache) DeleteAllCmd() tea.Cmd {
	if c == nil || !c.transmittedKitty {
		return nil
	}
	c.transmittedKitty = false
	for k, entry := range c.entries {
		if entry.kittyID > 0 {
			delete(c.entries, k)
		}
	}
	c.lru = slices.DeleteFunc(c.lru, func(k mediaCacheKey) bool {
		_, ok := c.entries[k]
		return !ok
	})
	return tea.Raw(encodeKittyDeleteAll(c.inTmux))
}

type assetOpenResultMsg struct {
	FileName string
	Err      error
}

func buildExternalOpenCmd(goos, absPath string) (string, []string) {
	switch goos {
	case "darwin":
		return "open", []string{absPath}
	case "windows":
		return "cmd", []string{"/c", "start", "", absPath}
	default:
		return "xdg-open", []string{absPath}
	}
}

func openExternalFileCmd(absPath string) tea.Cmd {
	return func() tea.Msg {
		trimmed := strings.TrimSpace(absPath)
		if trimmed == "" {
			return assetOpenResultMsg{Err: errors.New("asset path is empty")}
		}
		resolvedPath, err := filepath.Abs(trimmed)
		if err != nil {
			return assetOpenResultMsg{FileName: filepath.Base(trimmed), Err: err}
		}
		fileName := filepath.Base(resolvedPath)
		info, err := os.Stat(resolvedPath)
		if err != nil {
			return assetOpenResultMsg{FileName: fileName, Err: err}
		}
		if !info.Mode().IsRegular() {
			return assetOpenResultMsg{
				FileName: fileName,
				Err:      errors.New("asset path is not a regular file"),
			}
		}

		name, args := buildExternalOpenCmd(runtime.GOOS, resolvedPath)
		cmd := exec.CommandContext(context.Background(), name, args...)
		cmd.Stdin = nil
		cmd.Stdout = nil
		cmd.Stderr = nil
		if startErr := cmd.Start(); startErr != nil {
			return assetOpenResultMsg{FileName: fileName, Err: startErr}
		}
		go func() {
			_ = cmd.Wait()
		}()
		return assetOpenResultMsg{FileName: fileName}
	}
}
