package e2e

import (
	"bytes"
	"compress/zlib"
	"context"
	"encoding/base64"
	"fmt"
	"image"
	"image/color"
	"io"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

const (
	cellW    = 9
	cellH    = 18
	termCols = 156
	termRows = 38
	padX     = 12
	padY     = 12
	imgW     = termCols*cellW + 2*padX
	imgH     = termRows*cellH + 2*padY

	asciiStart = 32
	asciiEnd   = 126
	glyphCount = asciiEnd - asciiStart + 1
	glyphBytes = cellW * cellH
	videoFPS   = 5
	roundHalf  = 0.5

	rgbaStride     = 4
	alphaOpaque    = 255
	maxChannel     = 255
	ansiStdColors  = 8
	ansiBrightBase = 90
	ansiBrightEnd  = 97
	ansiDarkBase   = 30
	ansiDarkEnd    = 37
	ansiBgBase     = 40
	ansiBgEnd      = 47
	ansiBgBriBase  = 100
	ansiBgBriEnd   = 107
	ansiBoldCode   = 1
	ansiResetCode  = 0
	ansiFgDefault  = 39
	ansiBgDefault  = 49
	sgrExtColor    = 38
	sgrExtBg       = 48
	sgr256Mode     = 5
	sgrRGBMode     = 2
	rgbCubeMin     = 16
	rgbCubeMax     = 231
	rgbGrayMin     = 232
	rgbGrayScale   = 10
	rgbGrayOffset  = 8
	cubeBase       = 6
	cubeStep       = 40
	cubeBaseOffset = 55
	halfDiv        = 2
	thirdDiv       = 3

	defFGR = 192
	defFGG = 202
	defFGB = 245
	defBGR = 15
	defBGG = 17
	defBGB = 26

	arrowBarH     = 5
	ellipsisFootY = 4
	ellipsisMidX  = 4
	ellipsisEndX  = 7
	glyphStroke2  = 2
	glyphStroke3  = 3
	checkSteps    = 4
	crossSteps    = 7
	crossStartY   = 5
	crossEndX     = 7
	checkBaseY    = 10
	sparkLevels   = 8
	shadeStepX    = 3
	shadeStepY    = 3
	thumbWidthPx  = 3
	cursorBarW    = 3
	starArm       = 3
	pilcrowBarW   = 4
	pilcrowLoopH  = 6
)

type termCell struct {
	ch   rune
	fg   color.RGBA
	bg   color.RGBA
	bold bool
}

type termRenderer struct {
	atlas     []byte
	defaultFG color.RGBA
	defaultBG color.RGBA
}

func newTermRenderer() (*termRenderer, error) {
	rawB64 := fontAtlasB64()
	comp, err := base64.StdEncoding.DecodeString(rawB64)
	if err != nil {
		return nil, fmt.Errorf("decode font atlas: %w", err)
	}
	zr, err := zlib.NewReader(bytes.NewReader(comp))
	if err != nil {
		return nil, fmt.Errorf("open zlib atlas: %w", err)
	}
	defer func() { _ = zr.Close() }()
	raw, err := io.ReadAll(zr)
	if err != nil {
		return nil, fmt.Errorf("read zlib atlas: %w", err)
	}
	if len(raw) < glyphCount*glyphBytes {
		return nil, fmt.Errorf("short font atlas: got %d want %d", len(raw), glyphCount*glyphBytes)
	}
	return &termRenderer{
		atlas:     raw,
		defaultFG: color.RGBA{R: defFGR, G: defFGG, B: defFGB, A: alphaOpaque},
		defaultBG: color.RGBA{R: defBGR, G: defBGG, B: defBGB, A: alphaOpaque},
	}, nil
}

func (tr *termRenderer) renderLinesRGBA(lines []string) []byte {
	img := image.NewRGBA(image.Rect(0, 0, imgW, imgH))
	fillRect(img, 0, 0, imgW, imgH, tr.defaultBG)

	for row := 0; row < termRows && row < len(lines); row++ {
		cells := tr.parseANSILine(lines[row], termCols)
		py := padY + row*cellH
		for col, c := range cells {
			px := padX + col*cellW
			if c.bg != tr.defaultBG {
				fillRect(img, px, py, cellW, cellH, c.bg)
			}
			tr.drawRune(img, px, py, c)
		}
	}
	return img.Pix
}

func (tr *termRenderer) drawRune(img *image.RGBA, px, py int, c termCell) {
	if c.ch == 0 || c.ch == ' ' || c.ch == '\u00a0' {
		return
	}
	if drawSpecialGlyph(img, px, py, c.ch, c.fg) {
		return
	}
	r := normalizeGlyphRune(c.ch)
	offset := int(r-asciiStart) * glyphBytes
	for gy := range cellH {
		for gx := range cellW {
			alpha := tr.atlas[offset+gy*cellW+gx]
			if alpha == 0 {
				continue
			}
			blendPixel(img, px+gx, py+gy, c.fg, alpha)
		}
	}
}

func normalizeGlyphRune(r rune) rune {
	switch r {
	case '‘', '’':
		return '\''
	case '“', '”':
		return '"'
	default:
		if r < asciiStart || r > asciiEnd {
			return '?'
		}
		return r
	}
}

func drawSpecialGlyph(img *image.RGBA, px, py int, ch rune, fg color.RGBA) bool {
	if drawBoxGlyph(img, px, py, ch, fg) {
		return true
	}
	if drawBlockGlyph(img, px, py, ch, fg) {
		return true
	}
	return drawSymbolGlyph(img, px, py, ch, fg)
}

func drawBlockGlyph(img *image.RGBA, px, py int, ch rune, fg color.RGBA) bool {
	switch ch {
	case '█':
		fillRect(img, px, py, cellW, cellH, fg)
		return true
	case '▌':
		fillRect(img, px, py, cursorBarW, cellH, fg)
		return true
	case '░':
		for gy := 1; gy < cellH; gy += shadeStepY {
			for gx := (gy / shadeStepY) % glyphStroke2; gx < cellW; gx += shadeStepX {
				fillRect(img, px+gx, py+gy, 1, 1, fg)
			}
		}
		return true
	case '▁', '▂', '▃', '▄', '▅', '▆', '▇':
		lvl := int(ch-'▁') + 1
		h := max(glyphStroke2, cellH*lvl/sparkLevels)
		fillRect(img, px, py+cellH-h, cellW-1, h, fg)
		return true
	default:
		return false
	}
}

func drawBoxGlyph(img *image.RGBA, px, py int, ch rune, fg color.RGBA) bool {
	midX := px + cellW/halfDiv
	midY := py + cellH/halfDiv
	switch ch {
	case '─', '━', '—', '–':
		fillRect(img, px, midY, cellW, 1, fg)
		return true
	case '│':
		fillRect(img, midX, py, 1, cellH, fg)
		return true
	case '┃':
		fillRect(img, midX-1, py, thumbWidthPx, cellH, fg)
		return true
	case '┌', '┏', '╭':
		fillRect(img, midX, midY, cellW-cellW/halfDiv, 1, fg)
		fillRect(img, midX, midY, 1, cellH-cellH/halfDiv, fg)
		return true
	case '┐', '┓', '╮':
		fillRect(img, px, midY, cellW/halfDiv+1, 1, fg)
		fillRect(img, midX, midY, 1, cellH-cellH/halfDiv, fg)
		return true
	case '└', '┗', '╰':
		fillRect(img, midX, midY, cellW-cellW/halfDiv, 1, fg)
		fillRect(img, midX, py, 1, cellH/halfDiv+1, fg)
		return true
	case '┘', '┛', '╯':
		fillRect(img, px, midY, cellW/halfDiv+1, 1, fg)
		fillRect(img, midX, py, 1, cellH/halfDiv+1, fg)
		return true
	case '┬', '┳':
		fillRect(img, px, midY, cellW, 1, fg)
		fillRect(img, midX, midY, 1, cellH-cellH/halfDiv, fg)
		return true
	case '┴', '┻':
		fillRect(img, px, midY, cellW, 1, fg)
		fillRect(img, midX, py, 1, cellH/halfDiv+1, fg)
		return true
	case '├', '┣':
		fillRect(img, midX, py, 1, cellH, fg)
		fillRect(img, midX, midY, cellW-cellW/halfDiv, 1, fg)
		return true
	case '┤', '┫':
		fillRect(img, midX, py, 1, cellH, fg)
		fillRect(img, px, midY, cellW/halfDiv+1, 1, fg)
		return true
	case '┼', '╋':
		fillRect(img, px, midY, cellW, 1, fg)
		fillRect(img, midX, py, 1, cellH, fg)
		return true
	default:
		return false
	}
}

func drawSymbolGlyph(img *image.RGBA, px, py int, ch rune, fg color.RGBA) bool {
	midX := px + cellW/halfDiv
	midY := py + cellH/halfDiv
	if drawUIIconGlyph(img, px, py, midX, midY, ch, fg) {
		return true
	}
	switch ch {
	case '✓':
		drawCheckmark(img, px, py, fg)
		return true
	case '×':
		drawCross(img, px, py, fg)
		return true
	case '•', '·':
		fillRect(img, midX-1, midY-1, thirdDiv, thirdDiv, fg)
		return true
	case '→':
		fillRect(img, px+1, midY, cellW-thirdDiv, 1, fg)
		fillRect(img, px+cellW-thirdDiv, midY-glyphStroke2, 1, arrowBarH, fg)
		return true
	case '←':
		fillRect(img, px+glyphStroke2, midY, cellW-thirdDiv, 1, fg)
		fillRect(img, px+glyphStroke2, midY-glyphStroke2, 1, arrowBarH, fg)
		return true
	case '↔':
		fillRect(img, px+1, midY, cellW-glyphStroke2, 1, fg)
		fillRect(img, px+1, midY-1, glyphStroke2, thirdDiv, fg)
		fillRect(img, px+cellW-thirdDiv, midY-1, glyphStroke2, thirdDiv, fg)
		return true
	case '↵':
		fillRect(img, px+checkSteps, py+checkBaseY-checkSteps, 1, arrowBarH, fg)
		fillRect(img, px+glyphStroke2, py+checkBaseY, arrowBarH, 1, fg)
		fillRect(img, px+glyphStroke2, py+checkBaseY-1, glyphStroke2, thirdDiv, fg)
		return true
	case '…':
		dotY := py + cellH - ellipsisFootY
		fillRect(img, px+1, dotY, 1, glyphStroke2, fg)
		fillRect(img, px+ellipsisMidX, dotY, 1, glyphStroke2, fg)
		fillRect(img, px+ellipsisEndX, dotY, 1, glyphStroke2, fg)
		return true
	default:
		return false
	}
}

func drawUIIconGlyph(img *image.RGBA, px, py, midX, midY int, ch rune, fg color.RGBA) bool {
	switch ch {
	case '▸', '▶':
		for i := range starArm {
			fillRect(img, px+glyphStroke2+i, midY-(starArm-1-i), 1, (starArm-i)*halfDiv-1, fg)
		}
		return true
	case '▾':
		for i := range starArm {
			fillRect(img, px+glyphStroke2+i, midY-1+i, cellW-checkSteps-i*halfDiv, 1, fg)
		}
		return true
	case '●':
		fillRect(img, midX-glyphStroke2, midY-glyphStroke2, arrowBarH, arrowBarH, fg)
		return true
	case '○':
		fillRect(img, midX-glyphStroke2, midY-glyphStroke2, arrowBarH, 1, fg)
		fillRect(img, midX-glyphStroke2, midY+glyphStroke2, arrowBarH, 1, fg)
		fillRect(img, midX-glyphStroke2, midY-glyphStroke2, 1, arrowBarH, fg)
		fillRect(img, midX+glyphStroke2, midY-glyphStroke2, 1, arrowBarH, fg)
		return true
	case '✦', '★':
		fillRect(img, midX, midY-starArm, 1, crossSteps, fg)
		fillRect(img, midX-starArm, midY, crossSteps, 1, fg)
		fillRect(img, midX-1, midY-1, thirdDiv, thirdDiv, fg)
		return true
	case '¶':
		fillRect(img, px+thirdDiv, py+thirdDiv, pilcrowBarW, pilcrowLoopH, fg)
		fillRect(img, midX+1, py+thirdDiv, 1, cellH-crossSteps, fg)
		fillRect(img, midX+thirdDiv, py+thirdDiv, 1, cellH-crossSteps, fg)
		return true
	case '✎':
		drawCheckmark(img, px, py, fg)
		return true
	case '⚠':
		for i := range checkSteps {
			fillRect(img, midX-i, py+checkBaseY-checkSteps+i, i*halfDiv+1, 1, fg)
		}
		return true
	default:
		return false
	}
}

func drawCheckmark(img *image.RGBA, px, py int, fg color.RGBA) {
	for i := range checkSteps {
		fillRect(img, px+1+i, py+checkBaseY+i, glyphStroke2, glyphStroke2, fg)
		tailX := px + checkSteps + i
		tailY := py + checkBaseY - i*glyphStroke2
		fillRect(img, tailX, tailY, glyphStroke2, glyphStroke3, fg)
	}
}

func drawCross(img *image.RGBA, px, py int, fg color.RGBA) {
	for i := range crossSteps {
		fillRect(img, px+1+i, py+crossStartY+i, glyphStroke2, glyphStroke2, fg)
		fillRect(img, px+crossEndX-i, py+crossStartY+i, glyphStroke2, glyphStroke2, fg)
	}
}

func (tr *termRenderer) parseANSILine(line string, cols int) []termCell {
	cells := make([]termCell, cols)
	for i := range cells {
		cells[i] = termCell{ch: ' ', fg: tr.defaultFG, bg: tr.defaultBG}
	}
	fg := tr.defaultFG
	bg := tr.defaultBG
	bold := false

	col := 0
	for i := 0; i < len(line) && col < cols; {
		if line[i] == '\x1b' && i+1 < len(line) && line[i+1] == '[' {
			end := i + halfDiv
			for end < len(line) && (line[end] < '@' || line[end] > '~') {
				end++
			}
			if end < len(line) {
				if line[end] == 'm' {
					fg, bg, bold = applySGR(line[i+halfDiv:end], fg, bg, bold, tr.defaultFG, tr.defaultBG)
				}
				i = end + 1
				continue
			}
		}
		r, size := decodeUTF8Rune(line[i:])
		if r != '\r' && r != '\n' {
			cells[col] = termCell{ch: r, fg: fg, bg: bg, bold: bold}
			col++
		}
		i += size
	}
	return cells
}

func decodeUTF8Rune(s string) (rune, int) {
	for _, r := range s {
		return r, len(string(r))
	}
	return ' ', 1
}

func applySGR(seq string, fg, bg color.RGBA, bold bool, defFG, defBG color.RGBA) (color.RGBA, color.RGBA, bool) {
	if seq == "" {
		return defFG, defBG, false
	}
	parts := strings.Split(seq, ";")
	for i := 0; i < len(parts); i++ {
		code, err := strconv.Atoi(parts[i])
		if err != nil {
			continue
		}
		switch {
		case code == ansiResetCode:
			fg, bg, bold = defFG, defBG, false
		case code == ansiBoldCode:
			bold = true
		case code >= ansiDarkBase && code <= ansiDarkEnd:
			fg = ansiPaletteColor(code-ansiDarkBase, false)
		case code >= ansiBrightBase && code <= ansiBrightEnd:
			fg = ansiPaletteColor(code-ansiBrightBase, true)
		case code == ansiFgDefault:
			fg = defFG
		case code >= ansiBgBase && code <= ansiBgEnd:
			bg = ansiPaletteColor(code-ansiBgBase, false)
		case code >= ansiBgBriBase && code <= ansiBgBriEnd:
			bg = ansiPaletteColor(code-ansiBgBriBase, true)
		case code == ansiBgDefault:
			bg = defBG
		case (code == sgrExtColor || code == sgrExtBg) && i+1 < len(parts):
			parsed, consumed, ok := parseExtSGR(parts[i+1:])
			i += consumed
			if ok {
				if code == sgrExtColor {
					fg = parsed
				} else {
					bg = parsed
				}
			}
		}
	}
	return fg, bg, bold
}

func parseExtSGR(rest []string) (color.RGBA, int, bool) {
	mode, err := strconv.Atoi(rest[0])
	if err != nil {
		return color.RGBA{}, 0, false
	}
	if mode == sgr256Mode && len(rest) >= halfDiv {
		idx, iErr := strconv.Atoi(rest[1])
		if iErr != nil {
			return color.RGBA{}, 1, false
		}
		return color256(idx), halfDiv, true
	}
	if mode == sgrRGBMode && len(rest) >= rgbaStride {
		r, _ := strconv.Atoi(rest[1])
		g, _ := strconv.Atoi(rest[halfDiv])
		b, _ := strconv.Atoi(rest[thirdDiv])
		return color.RGBA{R: clampByte(r), G: clampByte(g), B: clampByte(b), A: alphaOpaque}, rgbaStride, true
	}
	return color.RGBA{}, 1, false
}

func color256(idx int) color.RGBA {
	if idx < ansiStdColors*halfDiv {
		return ansiPaletteColor(idx%ansiStdColors, idx >= ansiStdColors)
	}
	if idx <= rgbCubeMax {
		n := idx - rgbCubeMin
		r := (n / (cubeBase * cubeBase)) % cubeBase
		g := (n / cubeBase) % cubeBase
		b := n % cubeBase
		conv := func(v int) uint8 {
			if v == 0 {
				return 0
			}
			return clampByte(v*cubeStep + cubeBaseOffset)
		}
		return color.RGBA{R: conv(r), G: conv(g), B: conv(b), A: alphaOpaque}
	}
	if idx >= rgbGrayMin && idx <= maxChannel {
		v := clampByte((idx-rgbGrayMin)*rgbGrayScale + rgbGrayOffset)
		return color.RGBA{R: v, G: v, B: v, A: alphaOpaque}
	}
	return color.RGBA{R: maxChannel, G: maxChannel, B: maxChannel, A: alphaOpaque}
}

func ansiPaletteColor(idx int, bright bool) color.RGBA {
	normalHex := [ansiStdColors]uint32{
		0x1a1b26, 0xf7768e, 0x9ece6a, 0xe0af68, 0x7aa2f7, 0xbb9af7, 0x7dcfff, 0xa9b1d6,
	}
	brightHex := [ansiStdColors]uint32{
		0x414868, 0xff899d, 0xb9f27c, 0xffc777, 0x89b4fa, 0xcba6f7, 0x89ddff, 0xd5deff,
	}
	hexVal := normalHex[idx%ansiStdColors]
	if bright {
		hexVal = brightHex[idx%ansiStdColors]
	}
	return rgbHex(hexVal)
}

func rgbHex(v uint32) color.RGBA {
	const (
		shiftR = 16
		shiftG = 8
		mask   = 0xff
	)
	return color.RGBA{
		R: uint8((v >> shiftR) & mask),
		G: uint8((v >> shiftG) & mask),
		B: uint8(v & mask),
		A: alphaOpaque,
	}
}

func clampByte(v int) uint8 {
	if v < 0 {
		return 0
	}
	if v > maxChannel {
		return maxChannel
	}
	return uint8(v)
}

func fillRect(img *image.RGBA, x, y, w, h int, c color.RGBA) {
	for yy := y; yy < y+h && yy < imgH; yy++ {
		if yy < 0 {
			continue
		}
		for xx := x; xx < x+w && xx < imgW; xx++ {
			if xx < 0 {
				continue
			}
			off := img.PixOffset(xx, yy)
			img.Pix[off] = c.R
			img.Pix[off+1] = c.G
			img.Pix[off+halfDiv] = c.B
			img.Pix[off+thirdDiv] = c.A
		}
	}
}

func blendPixel(img *image.RGBA, x, y int, fg color.RGBA, alpha uint8) {
	if x < 0 || y < 0 || x >= imgW || y >= imgH {
		return
	}
	off := img.PixOffset(x, y)
	a := int(alpha)
	inv := maxChannel - a
	img.Pix[off] = clampByte((int(fg.R)*a + int(img.Pix[off])*inv) / maxChannel)
	img.Pix[off+1] = clampByte((int(fg.G)*a + int(img.Pix[off+1])*inv) / maxChannel)
	img.Pix[off+halfDiv] = clampByte((int(fg.B)*a + int(img.Pix[off+halfDiv])*inv) / maxChannel)
	img.Pix[off+thirdDiv] = alphaOpaque
}

type recordedFrame struct {
	lines    []string
	duration float64
}

func encodeMP4AndGIF(ctx context.Context, frames []recordedFrame, outDir string) (string, string, error) {
	return encodeNamedMP4AndGIF(ctx, frames, outDir, "multi-author-demo")
}

func encodeNamedMP4AndGIF(
	ctx context.Context,
	frames []recordedFrame,
	outDir, baseName string,
) (string, string, error) {
	tr, err := newTermRenderer()
	if err != nil {
		return "", "", err
	}
	mp4Path := filepath.Join(outDir, baseName+".mp4")
	gifPath := filepath.Join(outDir, baseName+".gif")

	var rawVideo bytes.Buffer
	for _, fr := range frames {
		rgba := tr.renderLinesRGBA(fr.lines)
		count := max(int(fr.duration*videoFPS+roundHalf), 1)
		for range count {
			rawVideo.Write(rgba)
		}
	}

	mp4Args := []string{
		"-y",
		"-f", "rawvideo",
		"-pix_fmt", "rgba",
		"-s", fmt.Sprintf("%dx%d", imgW, imgH),
		"-r", strconv.Itoa(videoFPS),
		"-i", "pipe:0",
		"-c:v", "libx264",
		"-pix_fmt", "yuv420p",
		"-movflags", "+faststart",
		mp4Path,
	}
	cmdMP4 := exec.CommandContext(ctx, "ffmpeg", mp4Args...)
	cmdMP4.Stdin = bytes.NewReader(rawVideo.Bytes())
	if out, mErr := cmdMP4.CombinedOutput(); mErr != nil {
		return "", "", fmt.Errorf("ffmpeg mp4: %w: %s", mErr, strings.TrimSpace(string(out)))
	}

	gifArgs := []string{
		"-y",
		"-i", mp4Path,
		"-vf", "fps=5,scale=1200:-1:flags=lanczos,split[s0][s1];[s0]palettegen=stats_mode=diff[p];[s1][p]paletteuse",
		gifPath,
	}
	cmdGIF := exec.CommandContext(ctx, "ffmpeg", gifArgs...)
	if out, gErr := cmdGIF.CombinedOutput(); gErr != nil {
		return "", "", fmt.Errorf("ffmpeg gif: %w: %s", gErr, strings.TrimSpace(string(out)))
	}
	return mp4Path, gifPath, nil
}

func fontAtlasB64() string {
	return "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" +
		"rS2ywX8Dm04alw=="
}
