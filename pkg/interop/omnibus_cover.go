package interop

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	_ "image/gif" // register GIF decoder for book cover composition
	"image/jpeg"
	_ "image/png" // register PNG decoder for book cover composition
	"math"
	"strings"

	xdraw "golang.org/x/image/draw"
	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
)

const (
	omnibusCoverWidth       = 1200
	omnibusCoverHeight      = 1800
	omnibusMaxCovers        = 9
	omnibusFrameMargin      = 42
	omnibusFrameThickness   = 2
	omnibusCardGap          = 28
	omnibusCardAspect       = 1.5 // 2:3 book cover height/width
	omnibusShadowOffset     = 10
	omnibusBorderPx         = 3
	omnibusBannerStartY     = 1290
	omnibusMosaicTopY       = 96
	omnibusMosaicBottomY    = 1245
	omnibusMosaicSidePad    = 84
	omnibusTextMaxWidth     = 1020
	omnibusTitleMaxLines    = 3
	omnibusJPEGQuality      = 90
	omnibusCoverDPI         = 72
	omnibusTwoColsThreshold = 2
	omnibusFourCap          = 4
	omnibusSixCap           = 6
	omnibusThreeGridCols    = 3
	omnibusTwoGridCols      = 2

	coverBgTopR, coverBgTopG, coverBgTopB    = 0x1B, 0x22, 0x32
	coverBgBotR, coverBgBotG, coverBgBotB    = 0x0F, 0x13, 0x1D
	coverGoldR, coverGoldG, coverGoldB       = 0xD8, 0xB8, 0x78
	coverFrameR, coverFrameG, coverFrameB    = 0xC8, 0xA9, 0x6A
	coverWhiteR, coverWhiteG, coverWhiteB    = 0xF3, 0xF5, 0xF8
	coverMutedR, coverMutedG, coverMutedB    = 0xC8, 0xD0, 0xDC
	coverBorderR, coverBorderG, coverBorderB = 0xDF, 0xD6, 0xC3
	coverShadowR, coverShadowG, coverShadowB = 0x07, 0x09, 0x0E
	coverShadowAlpha                         = 0xC8
	coverPlinthR, coverPlinthG, coverPlinthB = 0x0E, 0x12, 0x1B
	coverPlinthAlpha                         = 0xEC
	coverOpaqueAlpha                         = 0xFF
	coverMaxChannel                          = 255.0
	plinthSubY                               = 1358
	plinthSubSizePt                          = 32
	plinthSubStep                            = 66
	plinthTitleLargePt                       = 72
	plinthTitleMedPt                         = 58
	plinthTitleSmallPt                       = 46
	plinthTitleStepPad                       = 8
	plinthAuthorSizePt                       = 40
	plinthAuthorPad                          = 24
	plinthAuthorMinY                         = 1680
	typoRuleInsetX                           = 340
	typoTopRuleY                             = 480
	typoSubSizePt                            = 36
	typoSubY                                 = 580
	typoTitleLargePt                         = 96
	typoTitleMedPt                           = 78
	typoTitleSmallPt                         = 62
	typoTitleStepPad                         = 16
	typoTitleCenterY                         = 780
	typoBottomRuleY                          = 1220
	typoAuthorSizePt                         = 50
	typoAuthorY                              = 1340
)

type omnibusCoverSpec struct {
	title      string
	subtitle   string
	author     string
	bookCovers [][]byte
	fontData   []byte
}

type omnibusCoverPalette struct {
	gold   color.RGBA
	white  color.RGBA
	muted  color.RGBA
	frame  color.RGBA
	border color.RGBA
	shadow color.RGBA
	plinth color.RGBA
}

func defaultOmnibusCoverPalette() omnibusCoverPalette {
	return omnibusCoverPalette{
		gold:   color.RGBA{R: coverGoldR, G: coverGoldG, B: coverGoldB, A: coverOpaqueAlpha},
		white:  color.RGBA{R: coverWhiteR, G: coverWhiteG, B: coverWhiteB, A: coverOpaqueAlpha},
		muted:  color.RGBA{R: coverMutedR, G: coverMutedG, B: coverMutedB, A: coverOpaqueAlpha},
		frame:  color.RGBA{R: coverFrameR, G: coverFrameG, B: coverFrameB, A: coverOpaqueAlpha},
		border: color.RGBA{R: coverBorderR, G: coverBorderG, B: coverBorderB, A: coverOpaqueAlpha},
		shadow: color.RGBA{R: coverShadowR, G: coverShadowG, B: coverShadowB, A: coverShadowAlpha},
		plinth: color.RGBA{R: coverPlinthR, G: coverPlinthG, B: coverPlinthB, A: coverPlinthAlpha},
	}
}

func generateOmnibusCoverJPEG(spec omnibusCoverSpec) ([]byte, error) {
	canvas := image.NewRGBA(image.Rect(0, 0, omnibusCoverWidth, omnibusCoverHeight))
	pal := defaultOmnibusCoverPalette()
	paintOmnibusBackground(canvas, pal)

	decoded := decodeBookCoverImages(spec.bookCovers, omnibusMaxCovers)
	if len(decoded) > 0 {
		drawBookCoverMosaic(canvas, decoded, pal)
		drawOmnibusPlinth(canvas, pal)
		if err := drawOmnibusPlinthText(canvas, spec, pal); err != nil {
			return nil, err
		}
	} else if err := drawTypographicOmnibusText(canvas, spec, pal); err != nil {
		return nil, err
	}

	var out bytes.Buffer
	if err := jpeg.Encode(&out, canvas, &jpeg.Options{Quality: omnibusJPEGQuality}); err != nil {
		return nil, fmt.Errorf("interop: encode omnibus cover jpeg: %w", err)
	}
	return out.Bytes(), nil
}

func paintOmnibusBackground(dst *image.RGBA, pal omnibusCoverPalette) {
	// Subtle vertical slate-navy gradient for clean print/eInk contrast.
	for y := range omnibusCoverHeight {
		t := float64(y) / float64(omnibusCoverHeight-1)
		r := lerpUint8(coverBgTopR, coverBgBotR, t)
		g := lerpUint8(coverBgTopG, coverBgBotG, t)
		b := lerpUint8(coverBgTopB, coverBgBotB, t)
		rowColor := color.RGBA{R: r, G: g, B: b, A: coverOpaqueAlpha}
		draw.Draw(dst, image.Rect(0, y, omnibusCoverWidth, y+1), &image.Uniform{C: rowColor}, image.Point{}, draw.Src)
	}
	drawRectOutline(
		dst,
		image.Rect(
			omnibusFrameMargin,
			omnibusFrameMargin,
			omnibusCoverWidth-omnibusFrameMargin,
			omnibusCoverHeight-omnibusFrameMargin,
		),
		omnibusFrameThickness,
		pal.frame,
	)
}

func lerpUint8(a, b uint8, t float64) uint8 {
	v := float64(a) + (float64(b)-float64(a))*t
	return uint8(math.Round(max(0, min(coverMaxChannel, v))))
}

func drawRectOutline(dst *image.RGBA, rect image.Rectangle, thickness int, col color.Color) {
	u := &image.Uniform{C: col}
	draw.Draw(dst, image.Rect(rect.Min.X, rect.Min.Y, rect.Max.X, rect.Min.Y+thickness), u, image.Point{}, draw.Over)
	draw.Draw(dst, image.Rect(rect.Min.X, rect.Max.Y-thickness, rect.Max.X, rect.Max.Y), u, image.Point{}, draw.Over)
	draw.Draw(dst, image.Rect(rect.Min.X, rect.Min.Y, rect.Min.X+thickness, rect.Max.Y), u, image.Point{}, draw.Over)
	draw.Draw(dst, image.Rect(rect.Max.X-thickness, rect.Min.Y, rect.Max.X, rect.Max.Y), u, image.Point{}, draw.Over)
}

func decodeBookCoverImages(rawCovers [][]byte, limit int) []image.Image {
	var out []image.Image
	for _, raw := range rawCovers {
		if len(raw) == 0 {
			continue
		}
		img, _, err := image.Decode(bytes.NewReader(raw))
		if err != nil {
			continue
		}
		out = append(out, img)
		if len(out) >= limit {
			break
		}
	}
	return out
}

func drawBookCoverMosaic(dst *image.RGBA, covers []image.Image, pal omnibusCoverPalette) {
	area := image.Rect(
		omnibusMosaicSidePad,
		omnibusMosaicTopY,
		omnibusCoverWidth-omnibusMosaicSidePad,
		omnibusMosaicBottomY,
	)
	rects := computeMosaicSlots(area, len(covers))
	shadow := &image.Uniform{C: pal.shadow}

	for i, img := range covers {
		if i >= len(rects) {
			break
		}
		slot := rects[i]
		shadowRect := slot.Add(image.Pt(omnibusShadowOffset, omnibusShadowOffset))
		draw.Draw(dst, shadowRect, shadow, image.Point{}, draw.Over)
		drawAspectFill(dst, slot, img)
		drawRectOutline(dst, slot, omnibusBorderPx, pal.border)
	}
}

func computeMosaicSlots(area image.Rectangle, n int) []image.Rectangle {
	var rows [][]int
	switch {
	case n <= 1:
		rows = [][]int{{0}}
	case n == omnibusTwoColsThreshold:
		rows = [][]int{{0, 1}}
	case n == omnibusThreeGridCols:
		rows = [][]int{{0, 1}, {2}}
	case n <= omnibusFourCap:
		rows = [][]int{{0, 1}, {2, 3}}
	case n <= omnibusSixCap:
		rows = [][]int{{0, 1, 2}, {3, 4, 5}}
	default:
		rows = [][]int{{0, 1, 2}, {3, 4, 5}, {6, 7, 8}}
	}

	maxCols := 1
	for _, r := range rows {
		if len(r) > maxCols {
			maxCols = len(r)
		}
	}
	numRows := len(rows)
	availW := area.Dx() - (maxCols-1)*omnibusCardGap
	availH := area.Dy() - (numRows-1)*omnibusCardGap

	cardW := availW / maxCols
	cardH := int(math.Round(float64(cardW) * omnibusCardAspect))
	if cardH*numRows > availH {
		cardH = availH / numRows
		cardW = int(math.Round(float64(cardH) / omnibusCardAspect))
	}

	totalH := numRows*cardH + (numRows-1)*omnibusCardGap
	startY := area.Min.Y + (area.Dy()-totalH)/omnibusTwoGridCols

	slots := make([]image.Rectangle, 0, n)
	for rIdx, row := range rows {
		countInRow := 0
		for _, idx := range row {
			if idx < n {
				countInRow++
			}
		}
		if countInRow == 0 {
			continue
		}
		rowW := countInRow*cardW + (countInRow-1)*omnibusCardGap
		startX := area.Min.X + (area.Dx()-rowW)/omnibusTwoGridCols
		y0 := startY + rIdx*(cardH+omnibusCardGap)
		for cIdx := range countInRow {
			x0 := startX + cIdx*(cardW+omnibusCardGap)
			slots = append(slots, image.Rect(x0, y0, x0+cardW, y0+cardH))
		}
	}
	return slots
}

func drawAspectFill(dst *image.RGBA, dstRect image.Rectangle, src image.Image) {
	sb := src.Bounds()
	if sb.Dx() <= 0 || sb.Dy() <= 0 {
		return
	}
	dstRatio := float64(dstRect.Dx()) / float64(dstRect.Dy())
	srcRatio := float64(sb.Dx()) / float64(sb.Dy())

	crop := sb
	if srcRatio > dstRatio {
		targetW := int(math.Round(float64(sb.Dy()) * dstRatio))
		pad := (sb.Dx() - targetW) / omnibusTwoGridCols
		crop = image.Rect(sb.Min.X+pad, sb.Min.Y, sb.Min.X+pad+targetW, sb.Max.Y)
	} else if srcRatio < dstRatio {
		targetH := int(math.Round(float64(sb.Dx()) / dstRatio))
		pad := (sb.Dy() - targetH) / omnibusTwoGridCols
		crop = image.Rect(sb.Min.X, sb.Min.Y+pad, sb.Max.X, sb.Min.Y+pad+targetH)
	}
	xdraw.CatmullRom.Scale(dst, dstRect, src, crop, draw.Over, nil)
}

func drawOmnibusPlinth(dst *image.RGBA, pal omnibusCoverPalette) {
	band := image.Rect(
		omnibusFrameMargin+omnibusBorderPx,
		omnibusBannerStartY,
		omnibusCoverWidth-omnibusFrameMargin-omnibusBorderPx,
		omnibusCoverHeight-omnibusFrameMargin-omnibusBorderPx,
	)
	draw.Draw(dst, band, &image.Uniform{C: pal.plinth}, image.Point{}, draw.Over)
	accent := &image.Uniform{C: pal.frame}
	draw.Draw(
		dst,
		image.Rect(band.Min.X, band.Min.Y, band.Max.X, band.Min.Y+omnibusBorderPx),
		accent,
		image.Point{},
		draw.Src,
	)
}

func drawOmnibusPlinthText(dst *image.RGBA, spec omnibusCoverSpec, pal omnibusCoverPalette) error {
	boldFont, regFont, err := loadOmnibusCoverFonts(spec.fontData)
	if err != nil {
		return err
	}

	y := plinthSubY
	if sub := strings.TrimSpace(spec.subtitle); sub != "" {
		subFace, err := newCoverFace(regFont, plinthSubSizePt)
		if err != nil {
			return err
		}
		defer func() { _ = subFace.Close() }()
		drawCenteredCoverLine(dst, subFace, strings.ToUpper(sub), y, pal.gold)
		y += plinthSubStep
	}

	titleLines, titleFace, err := fitCoverTitleLines(
		boldFont,
		spec.title,
		omnibusTextMaxWidth,
		[]float64{plinthTitleLargePt, plinthTitleMedPt, plinthTitleSmallPt},
	)
	if err != nil {
		return err
	}
	defer func() { _ = titleFace.Close() }()
	lineStep := titleFace.Metrics().Height.Ceil() + plinthTitleStepPad
	for _, line := range titleLines {
		drawCenteredCoverLine(dst, titleFace, line, y, pal.white)
		y += lineStep
	}

	if author := strings.TrimSpace(spec.author); author != "" {
		authFace, err := newCoverFace(regFont, plinthAuthorSizePt)
		if err != nil {
			return err
		}
		defer func() { _ = authFace.Close() }()
		authY := max(y+plinthAuthorPad, plinthAuthorMinY)
		drawCenteredCoverLine(dst, authFace, author, authY, pal.muted)
	}
	return nil
}

func drawTypographicOmnibusText(dst *image.RGBA, spec omnibusCoverSpec, pal omnibusCoverPalette) error {
	boldFont, regFont, err := loadOmnibusCoverFonts(spec.fontData)
	if err != nil {
		return err
	}

	rule := &image.Uniform{C: pal.gold}
	draw.Draw(
		dst,
		image.Rect(typoRuleInsetX, typoTopRuleY, omnibusCoverWidth-typoRuleInsetX, typoTopRuleY+omnibusBorderPx),
		rule,
		image.Point{},
		draw.Src,
	)

	if sub := strings.TrimSpace(spec.subtitle); sub != "" {
		subFace, err := newCoverFace(regFont, typoSubSizePt)
		if err != nil {
			return err
		}
		defer func() { _ = subFace.Close() }()
		drawCenteredCoverLine(dst, subFace, strings.ToUpper(sub), typoSubY, pal.gold)
	}

	titleLines, titleFace, err := fitCoverTitleLines(
		boldFont,
		spec.title,
		omnibusTextMaxWidth,
		[]float64{typoTitleLargePt, typoTitleMedPt, typoTitleSmallPt},
	)
	if err != nil {
		return err
	}
	defer func() { _ = titleFace.Close() }()
	lineStep := titleFace.Metrics().Height.Ceil() + typoTitleStepPad
	y := typoTitleCenterY - (len(titleLines)-1)*lineStep/omnibusTwoGridCols
	for _, line := range titleLines {
		drawCenteredCoverLine(dst, titleFace, line, y, pal.white)
		y += lineStep
	}

	draw.Draw(
		dst,
		image.Rect(typoRuleInsetX, typoBottomRuleY, omnibusCoverWidth-typoRuleInsetX, typoBottomRuleY+omnibusBorderPx),
		rule,
		image.Point{},
		draw.Src,
	)

	if author := strings.TrimSpace(spec.author); author != "" {
		authFace, err := newCoverFace(regFont, typoAuthorSizePt)
		if err != nil {
			return err
		}
		defer func() { _ = authFace.Close() }()
		drawCenteredCoverLine(dst, authFace, author, typoAuthorY, pal.muted)
	}
	return nil
}

func loadOmnibusCoverFonts(customFontData []byte) (*opentype.Font, *opentype.Font, error) {
	var boldParsed, regParsed *opentype.Font
	var err error
	if len(customFontData) > 0 {
		if f, fErr := opentype.Parse(customFontData); fErr == nil {
			boldParsed = f
			regParsed = f
		}
	}
	if boldParsed == nil {
		boldParsed, err = opentype.Parse(gobold.TTF)
		if err != nil {
			return nil, nil, fmt.Errorf("interop: parse go bold font: %w", err)
		}
	}
	if regParsed == nil {
		regParsed, err = opentype.Parse(goregular.TTF)
		if err != nil {
			return nil, nil, fmt.Errorf("interop: parse go regular font: %w", err)
		}
	}
	return boldParsed, regParsed, nil
}

func newCoverFace(f *opentype.Font, sizePt float64) (font.Face, error) {
	return opentype.NewFace(f, &opentype.FaceOptions{
		Size:    sizePt,
		DPI:     omnibusCoverDPI,
		Hinting: font.HintingFull,
	})
}

func fitCoverTitleLines(
	f *opentype.Font,
	title string,
	maxWidth int,
	sizes []float64,
) ([]string, font.Face, error) {
	clean := strings.Join(strings.Fields(strings.TrimSpace(title)), " ")
	if clean == "" {
		clean = "Omnibus"
	}
	for i, sz := range sizes {
		face, err := newCoverFace(f, sz)
		if err != nil {
			return nil, nil, err
		}
		lines := wrapCoverText(face, clean, maxWidth)
		if len(lines) <= omnibusTitleMaxLines || i == len(sizes)-1 {
			if len(lines) > omnibusTitleMaxLines {
				lines = lines[:omnibusTitleMaxLines]
			}
			return lines, face, nil
		}
		_ = face.Close()
	}
	face, err := newCoverFace(f, sizes[len(sizes)-1])
	if err != nil {
		return nil, nil, err
	}
	return []string{clean}, face, nil
}

func wrapCoverText(face font.Face, text string, maxWidth int) []string {
	words := strings.Fields(text)
	if len(words) == 0 {
		return nil
	}
	var lines []string
	cur := words[0]
	for _, w := range words[1:] {
		cand := cur + " " + w
		if font.MeasureString(face, cand).Ceil() <= maxWidth {
			cur = cand
		} else {
			lines = append(lines, cur)
			cur = w
		}
	}
	lines = append(lines, cur)
	return lines
}

func drawCenteredCoverLine(dst *image.RGBA, face font.Face, text string, baselineY int, col color.Color) {
	w := font.MeasureString(face, text)
	x := fixed.I(omnibusCoverWidth/omnibusTwoGridCols) - w/omnibusTwoGridCols
	d := &font.Drawer{
		Dst:  dst,
		Src:  &image.Uniform{C: col},
		Face: face,
		Dot:  fixed.Point26_6{X: x, Y: fixed.I(baselineY)},
	}
	d.DrawString(text)
}
