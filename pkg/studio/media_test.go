package studio

import (
	"encoding/base64"
	"fmt"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/ansi/kitty"
)

func TestParseAndDetectImagePreviewMode(t *testing.T) {
	t.Parallel()

	parseCases := []struct {
		raw     string
		want    ImagePreviewMode
		wantErr bool
	}{
		{raw: "", want: ImageModeAuto},
		{raw: "auto", want: ImageModeAuto},
		{raw: "  AUTO  ", want: ImageModeAuto},
		{raw: "kitty", want: ImageModeKitty},
		{raw: "KITTY", want: ImageModeKitty},
		{raw: "halfblock", want: ImageModeHalfBlock},
		{raw: " HalfBlock ", want: ImageModeHalfBlock},
		{raw: "off", want: ImageModeOff},
		{raw: "OFF", want: ImageModeOff},
		{raw: "sixel", wantErr: true},
		{raw: "unknown", wantErr: true},
	}

	for _, tc := range parseCases {
		got, err := ParseImagePreviewMode(tc.raw)
		if tc.wantErr {
			if err == nil {
				t.Errorf("ParseImagePreviewMode(%q) expected error, got %v", tc.raw, got)
			}
			continue
		}
		if err != nil {
			t.Errorf("ParseImagePreviewMode(%q) unexpected error: %v", tc.raw, err)
		}
		if got != tc.want {
			t.Errorf("ParseImagePreviewMode(%q) = %v, want %v", tc.raw, got, tc.want)
		}
	}

	labelCases := map[ImagePreviewMode]string{
		ImageModeOff:       "off",
		ImageModeHalfBlock: "halfblock",
		ImageModeKitty:     "kitty",
		ImageModeAuto:      "auto",
	}
	for mode, want := range labelCases {
		if got := mode.Label(); got != want {
			t.Errorf("mode %v Label() = %q, want %q", mode, got, want)
		}
	}

	envMap := func(m map[string]string) func(string) string {
		return func(key string) string {
			return m[key]
		}
	}

	// Non-interactive (--once) must always return ImageModeOff.
	for _, spec := range []string{"", "auto", "kitty", "halfblock", "off"} {
		got := DetectImagePreviewMode(spec, false, envMap(map[string]string{
			"KITTY_WINDOW_ID": "1",
			"TERM":            "xterm-kitty",
		}))
		if got != ImageModeOff {
			t.Errorf("DetectImagePreviewMode(%q, interactive=false) = %v, want ImageModeOff", spec, got)
		}
	}

	detectCases := []struct {
		name string
		spec string
		env  map[string]string
		want ImagePreviewMode
	}{
		{
			name: "explicit kitty overrides plain term",
			spec: "kitty",
			env:  map[string]string{"TERM": "xterm-256color"},
			want: ImageModeKitty,
		},
		{
			name: "explicit halfblock overrides kitty term",
			spec: "halfblock",
			env:  map[string]string{"KITTY_WINDOW_ID": "1"},
			want: ImageModeHalfBlock,
		},
		{
			name: "explicit off overrides kitty term",
			spec: "off",
			env:  map[string]string{"KITTY_WINDOW_ID": "1"},
			want: ImageModeOff,
		},
		{
			name: "auto detects KITTY_WINDOW_ID",
			spec: "auto",
			env:  map[string]string{"KITTY_WINDOW_ID": "42"},
			want: ImageModeKitty,
		},
		{
			name: "auto detects TERM xterm-kitty",
			spec: "",
			env:  map[string]string{"TERM": "xterm-kitty"},
			want: ImageModeKitty,
		},
		{
			name: "auto detects TERM_PROGRAM ghostty",
			spec: "auto",
			env:  map[string]string{"TERM_PROGRAM": "ghostty"},
			want: ImageModeKitty,
		},
		{
			name: "auto detects TERM_PROGRAM WezTerm",
			spec: "auto",
			env:  map[string]string{"TERM_PROGRAM": "WezTerm"},
			want: ImageModeKitty,
		},
		{
			name: "auto detects KONSOLE_VERSION",
			spec: "auto",
			env:  map[string]string{"KONSOLE_VERSION": "240200"},
			want: ImageModeKitty,
		},
		{
			name: "auto falls back to halfblock on plain xterm-256color",
			spec: "auto",
			env:  map[string]string{"TERM": "xterm-256color"},
			want: ImageModeHalfBlock,
		},
	}

	for _, tc := range detectCases {
		got := DetectImagePreviewMode(tc.spec, true, envMap(tc.env))
		if got != tc.want {
			t.Errorf("%s: DetectImagePreviewMode(%q) = %v, want %v", tc.name, tc.spec, got, tc.want)
		}
	}
}

func TestFitImageCellsPreservesAspectRatio(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name    string
		imgW    int
		imgH    int
		maxCols int
		maxRows int
		wantC   int
		wantR   int
	}{
		{
			name:    "portrait 400x800 in 40x20",
			imgW:    400,
			imgH:    800,
			maxCols: 40,
			maxRows: 20,
			wantC:   20,
			wantR:   20,
		},
		{
			name:    "landscape 1200x400 in 60x20",
			imgW:    1200,
			imgH:    400,
			maxCols: 60,
			maxRows: 20,
			wantC:   60,
			wantR:   10,
		},
		{
			name:    "square 512x512 in 40x20",
			imgW:    512,
			imgH:    512,
			maxCols: 40,
			maxRows: 20,
			wantC:   40,
			wantR:   20,
		},
		{
			name:    "square 512x512 height-constrained in 60x15",
			imgW:    512,
			imgH:    512,
			maxCols: 60,
			maxRows: 15,
			wantC:   30,
			wantR:   15,
		},
		{
			name:    "tiny bounds 1x1",
			imgW:    1200,
			imgH:    400,
			maxCols: 1,
			maxRows: 1,
			wantC:   1,
			wantR:   1,
		},
		{
			name:    "zero image dimensions",
			imgW:    0,
			imgH:    0,
			maxCols: 20,
			maxRows: 10,
			wantC:   1,
			wantR:   1,
		},
		{
			name:    "zero max bounds clamped to 1x1",
			imgW:    100,
			imgH:    100,
			maxCols: 0,
			maxRows: 0,
			wantC:   1,
			wantR:   1,
		},
	}

	for _, tc := range cases {
		cols, rows := fitImageCells(tc.imgW, tc.imgH, tc.maxCols, tc.maxRows)
		if cols != tc.wantC || rows != tc.wantR {
			t.Errorf("%s: fitImageCells(%d,%d,%d,%d) = (%d,%d), want (%d,%d)",
				tc.name, tc.imgW, tc.imgH, tc.maxCols, tc.maxRows, cols, rows, tc.wantC, tc.wantR)
		}
		boundC := max(1, tc.maxCols)
		boundR := max(1, tc.maxRows)
		if cols < 1 || cols > boundC || rows < 1 || rows > boundR {
			t.Errorf("%s: (%d,%d) out of bounds [1..%d]x[1..%d]", tc.name, cols, rows, boundC, boundR)
		}
	}
}

func makeTestRGBA(w, h int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.SetRGBA(x, y, color.RGBA{
				R: uint8((x * 255) / max(1, w)),
				G: uint8((y * 255) / max(1, h)),
				B: 180,
				A: 255,
			})
		}
	}
	return img
}

func TestRenderHalfBlockDecodesPNGJPEGGIFWebP(t *testing.T) {
	t.Parallel()

	tmp := t.TempDir()
	src := makeTestRGBA(16, 16)

	// Write PNG.
	pngPath := filepath.Join(tmp, "sample.png")
	fPNG, err := os.Create(pngPath)
	if err != nil {
		t.Fatalf("create png: %v", err)
	}
	if err := png.Encode(fPNG, src); err != nil {
		t.Fatalf("encode png: %v", err)
	}
	fPNG.Close()

	// Write JPEG.
	jpgPath := filepath.Join(tmp, "sample.jpg")
	fJPG, err := os.Create(jpgPath)
	if err != nil {
		t.Fatalf("create jpg: %v", err)
	}
	if err := jpeg.Encode(fJPG, src, &jpeg.Options{Quality: 85}); err != nil {
		t.Fatalf("encode jpg: %v", err)
	}
	fJPG.Close()

	// Write GIF.
	gifPath := filepath.Join(tmp, "sample.gif")
	fGIF, err := os.Create(gifPath)
	if err != nil {
		t.Fatalf("create gif: %v", err)
	}
	if err := gif.Encode(fGIF, src, nil); err != nil {
		t.Fatalf("encode gif: %v", err)
	}
	fGIF.Close()

	// Write minimal valid 1x1 lossless WebP.
	webpBytes, err := base64.StdEncoding.DecodeString("UklGRh4AAABXRUJQVlA4TBEAAAAvAAAAAAfQ//73v/+BiOh/AAA=")
	if err != nil {
		t.Fatalf("decode webp fixture: %v", err)
	}
	webpPath := filepath.Join(tmp, "sample.webp")
	if err := os.WriteFile(webpPath, webpBytes, 0o600); err != nil {
		t.Fatalf("write webp: %v", err)
	}

	const cols, rows = 8, 4
	for _, path := range []string{pngPath, jpgPath, gifPath, webpPath} {
		f, err := os.Open(path)
		if err != nil {
			t.Fatalf("open %s: %v", path, err)
		}
		img, format, err := image.Decode(f)
		f.Close()
		if err != nil {
			t.Fatalf("image.Decode(%s): %v", path, err)
		}
		if format == "" {
			t.Fatalf("image.Decode(%s) returned empty format", path)
		}

		out := renderHalfBlock(img, cols, rows)
		lines := strings.Split(out, "\n")
		if len(lines) != rows {
			t.Errorf("%s: got %d lines, want %d", filepath.Base(path), len(lines), rows)
		}
		for i, line := range lines {
			if w := ansi.StringWidth(line); w != cols {
				t.Errorf("%s line %d: visual width = %d, want %d", filepath.Base(path), i, w, cols)
			}
			if !strings.ContainsRune(line, '\u2580') {
				t.Errorf("%s line %d: missing upper half block rune", filepath.Base(path), i)
			}
			if !strings.Contains(line, "38;2;") || !strings.Contains(line, "48;2;") {
				t.Errorf("%s line %d: missing 24-bit RGB SGR codes", filepath.Base(path), i)
			}
		}
	}
}

func rawMsgString(t *testing.T, cmd tea.Cmd) string {
	t.Helper()
	if cmd == nil {
		return ""
	}
	msg := cmd()
	raw, ok := msg.(tea.RawMsg)
	if !ok {
		t.Fatalf("expected tea.RawMsg, got %T", msg)
	}
	return fmt.Sprint(raw.Msg)
}

func TestKittyPlaceholderEncodingTmuxPassthroughAndCache(t *testing.T) {
	t.Parallel()

	img := makeTestRGBA(64, 64)

	// 1. Verify encodeKittyTransmit emits Kitty APC chunks with expected flags.
	seq, err := encodeKittyTransmit(img, 7, 8, 4, false)
	if err != nil {
		t.Fatalf("encodeKittyTransmit: %v", err)
	}
	for _, want := range []string{"\x1b_G", "U=1", "a=T", "f=100", "q=2", "i=7"} {
		if !strings.Contains(seq, want) {
			t.Errorf("encodeKittyTransmit missing %q in %q", want, seq)
		}
	}

	// 2. Verify wrapTmuxDCS wraps each APC sequence with doubled ESC bytes.
	multiAPC := "\x1b_Ga=T,m=1;AAAA\x1b\\\x1b_Gm=0;BBBB\x1b\\"
	wrapped := wrapTmuxDCS(multiAPC)
	if got := strings.Count(wrapped, "\x1bPtmux;"); got != 2 {
		t.Errorf("wrapTmuxDCS expected 2 tmux DCS wrappers, got %d in %q", got, wrapped)
	}
	if !strings.Contains(wrapped, "\x1b\x1b_Ga=T,m=1;AAAA\x1b\x1b\\") {
		t.Errorf("wrapTmuxDCS did not double ESC in first APC: %q", wrapped)
	}
	if !strings.Contains(wrapped, "\x1b\x1b_Gm=0;BBBB\x1b\x1b\\") {
		t.Errorf("wrapTmuxDCS did not double ESC in second APC: %q", wrapped)
	}

	// 3. Verify renderKittyPlaceholderGrid encodes 24-bit ID foreground + Placeholder + Diacritics.
	const kittyID uint32 = 0x123456
	grid := renderKittyPlaceholderGrid(kittyID, 3, 2)
	gridLines := strings.Split(grid, "\n")
	if len(gridLines) != 2 {
		t.Fatalf("placeholder grid lines = %d, want 2", len(gridLines))
	}
	wantFG := fmt.Sprintf("\x1b[38;2;%d;%d;%dm", (kittyID>>16)&0xff, (kittyID>>8)&0xff, kittyID&0xff)
	for rowIdx, line := range gridLines {
		if !strings.Contains(line, wantFG) {
			t.Errorf("grid row %d missing 24-bit ID fg %q", rowIdx, wantFG)
		}
		if gotCount := strings.Count(line, string(kitty.Placeholder)); gotCount != 3 {
			t.Errorf("grid row %d placeholder count = %d, want 3", rowIdx, gotCount)
		}
		for colIdx := range 3 {
			cell := string([]rune{kitty.Placeholder, kitty.Diacritic(rowIdx), kitty.Diacritic(colIdx)})
			if !strings.Contains(line, cell) {
				t.Errorf("grid row %d col %d missing placeholder+diacritic cell", rowIdx, colIdx)
			}
		}
	}

	// Verify placeholder grid clamps dimensions to kittyMaxDiacritics (297).
	clampedGrid := renderKittyPlaceholderGrid(kittyID, 310, 2)
	clampedLines := strings.Split(clampedGrid, "\n")
	if len(clampedLines) != 2 {
		t.Fatalf("clamped grid lines = %d, want 2", len(clampedLines))
	}
	if got := strings.Count(clampedLines[0], string(kitty.Placeholder)); got != kittyMaxDiacritics {
		t.Errorf("clamped grid cols = %d, want %d", got, kittyMaxDiacritics)
	}

	// Verify nil mediaCache is safe.
	var nilCache *mediaCache
	if _, _, cmd, ok := nilCache.Render("a", "x.png", 10, 5, ImageModeKitty); ok || cmd != nil {
		t.Errorf("nil mediaCache.Render expected (ok=false, cmd=nil)")
	}
	if cmd := nilCache.DeleteAllCmd(); cmd != nil {
		t.Errorf("nil mediaCache.DeleteAllCmd expected nil")
	}

	// 4. Verify mediaCache lifecycle: miss -> transmit, hit -> nil cmd, mtime change -> delete stale (d=I) + re-transmit,
	// LRU eviction -> delete (d=I), DeleteAllCmd -> d=A then nil.
	tmp := t.TempDir()
	writePNG := func(name string, w, h int) string {
		p := filepath.Join(tmp, name)
		f, err := os.Create(p)
		if err != nil {
			t.Fatalf("create %s: %v", name, err)
		}
		if err := png.Encode(f, makeTestRGBA(w, h)); err != nil {
			t.Fatalf("encode %s: %v", name, err)
		}
		f.Close()
		return p
	}

	cache := newMediaCache(false)
	if cmd := cache.DeleteAllCmd(); cmd != nil {
		t.Errorf("DeleteAllCmd before any transmit should be nil, got non-nil")
	}

	p0 := writePNG("img0.png", 64, 64)
	preview1, dims1, cmd1, ok1 := cache.Render("a0", p0, 12, 6, ImageModeKitty)
	if !ok1 || preview1 == "" {
		t.Fatalf("first Kitty Render failed: ok=%v preview=%q", ok1, preview1)
	}
	if dims1 != "64×64" {
		t.Errorf("dims = %q, want %q", dims1, "64×64")
	}
	raw1 := rawMsgString(t, cmd1)
	if !strings.Contains(raw1, "\x1b_G") {
		t.Errorf("first Kitty Render rawCmd missing \\x1b_G: %q", raw1)
	}

	// Cache hit should return same preview and nil rawCmd.
	preview2, dims2, cmd2, ok2 := cache.Render("a0", p0, 12, 6, ImageModeKitty)
	if !ok2 || preview2 != preview1 || dims2 != dims1 {
		t.Fatalf("cache hit mismatch: ok=%v dims=%q", ok2, dims2)
	}
	if cmd2 != nil {
		t.Errorf("cache hit expected nil rawCmd, got non-nil")
	}

	// Updating mtime invalidates cache, deletes stale Kitty ID (d=I), and re-transmits.
	future := time.Now().Add(5 * time.Second)
	if err := os.Chtimes(p0, future, future); err != nil {
		t.Fatalf("chtimes: %v", err)
	}
	_, _, cmd3, ok3 := cache.Render("a0", p0, 12, 6, ImageModeKitty)
	if !ok3 {
		t.Fatalf("re-render after mtime change failed")
	}
	if cmd3 == nil {
		t.Fatalf("re-render after mtime change expected non-nil rawCmd")
	}
	raw3 := rawMsgString(t, cmd3)
	if !strings.Contains(raw3, "d=I") {
		t.Errorf("re-render after mtime change expected stale Kitty delete (d=I), got %q", raw3)
	}

	// Fill past capacity (16) to trigger LRU eviction with d=I delete sequence.
	var sawEvictDelete bool
	for i := 1; i <= mediaCacheMaxEntries+2; i++ {
		p := writePNG(fmt.Sprintf("img%d.png", i), 32, 32)
		_, _, cmd, ok := cache.Render(fmt.Sprintf("a%d", i), p, 10, 5, ImageModeKitty)
		if !ok {
			t.Fatalf("render img%d failed", i)
		}
		raw := rawMsgString(t, cmd)
		if strings.Contains(raw, "d=I") {
			sawEvictDelete = true
		}
	}
	if !sawEvictDelete {
		t.Errorf("expected LRU eviction to emit Kitty delete sequence (d=I)")
	}

	// DeleteAllCmd emits d=A once, then returns nil on subsequent call.
	delCmd := cache.DeleteAllCmd()
	if delCmd == nil {
		t.Fatalf("DeleteAllCmd expected non-nil after Kitty transmits")
	}
	delRaw := rawMsgString(t, delCmd)
	if !strings.Contains(delRaw, "d=A") {
		t.Errorf("DeleteAllCmd expected d=A sequence, got %q", delRaw)
	}
	if cmdAgain := cache.DeleteAllCmd(); cmdAgain != nil {
		t.Errorf("DeleteAllCmd second call expected nil, got non-nil")
	}
}

func TestIsPreviewableImageAndExternalOpenCmd(t *testing.T) {
	t.Parallel()

	previewable := []string{"cover.png", "HERO.JPG", "portrait.jpeg", "anim.GIF", "scene.WebP"}
	for _, p := range previewable {
		if !isPreviewableImage(p) {
			t.Errorf("isPreviewableImage(%q) = false, want true", p)
		}
	}

	notPreviewable := []string{"notes.pdf", "diagram.svg", "theme.mp3", "readme.txt", "noext"}
	for _, p := range notPreviewable {
		if isPreviewableImage(p) {
			t.Errorf("isPreviewableImage(%q) = true, want false", p)
		}
	}

	cmdCases := []struct {
		goos     string
		wantName string
		wantArgs []string
	}{
		{goos: "linux", wantName: "xdg-open", wantArgs: []string{"/tmp/cover.png"}},
		{goos: "darwin", wantName: "open", wantArgs: []string{"/tmp/cover.png"}},
		{goos: "windows", wantName: "cmd", wantArgs: []string{"/c", "start", "", "/tmp/cover.png"}},
	}
	for _, tc := range cmdCases {
		name, args := buildExternalOpenCmd(tc.goos, "/tmp/cover.png")
		if name != tc.wantName || strings.Join(args, "|") != strings.Join(tc.wantArgs, "|") {
			t.Errorf("buildExternalOpenCmd(%q) = (%q, %v), want (%q, %v)",
				tc.goos, name, args, tc.wantName, tc.wantArgs)
		}
	}

	// Empty/whitespace path returns assetOpenResultMsg with non-nil error.
	emptyCmd := openExternalFileCmd("   ")
	if emptyCmd == nil {
		t.Fatalf("openExternalFileCmd(empty) returned nil cmd")
	}
	emptyRaw := emptyCmd()
	emptyMsg, ok := emptyRaw.(assetOpenResultMsg)
	if !ok {
		t.Fatalf("expected assetOpenResultMsg, got %T", emptyRaw)
	}
	if emptyMsg.Err == nil {
		t.Errorf("expected non-nil Err for empty path")
	}

	// Missing file returns assetOpenResultMsg with non-nil error.
	missingPath := filepath.Join(t.TempDir(), "does-not-exist.png")
	missingCmd := openExternalFileCmd(missingPath)
	if missingCmd == nil {
		t.Fatalf("openExternalFileCmd(missing) returned nil cmd")
	}
	missingRaw := missingCmd()
	missingMsg, ok := missingRaw.(assetOpenResultMsg)
	if !ok {
		t.Fatalf("expected assetOpenResultMsg, got %T", missingRaw)
	}
	if missingMsg.Err == nil {
		t.Errorf("expected non-nil Err for missing file")
	}

	// Directory returns assetOpenResultMsg with non-nil error.
	dirPath := t.TempDir()
	dirCmd := openExternalFileCmd(dirPath)
	if dirCmd == nil {
		t.Fatalf("openExternalFileCmd(dir) returned nil cmd")
	}
	dirRaw := dirCmd()
	dirMsg, ok := dirRaw.(assetOpenResultMsg)
	if !ok {
		t.Fatalf("expected assetOpenResultMsg, got %T", dirRaw)
	}
	if dirMsg.Err == nil {
		t.Errorf("expected non-nil Err for directory")
	}
}
