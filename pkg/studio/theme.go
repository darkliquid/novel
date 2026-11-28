package studio

import (
	"fmt"
	"strconv"
	"strings"

	lipgloss "charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/darkliquid/novel/pkg/core"
)

const (
	themeHexLen        = 6
	themeHexBase       = 16
	themeHexMask       = 0xFF
	themeShiftRed      = 16
	themeShiftGreen    = 8
	themeMaxChannel    = 255
	themeLumaDivisor   = 1000
	themeLumaRedWeight = 299
	themeLumaGrnWeight = 587
	themeLumaBluWeight = 114
	themeLumaThreshold = 140
	themeLightTextHex  = "#F8FAFC"
	themeDarkTextHex   = "#0B101B"

	mixBarStep        = 0.04
	mixSubBarStep     = 0.02
	mixPanelStep      = 0.045
	mixDetailStep     = 0.065
	mixCardStep       = 0.09
	mixSlotStep       = 0.12
	mixSelectFgStep   = 0.08
	mixSelectAccStep  = 0.14
	mixBrightStep     = 0.45
	mixMutedStep      = 0.56
	mixDimStep        = 0.36
	mixFaintStep      = 0.18
	mixHeadingTint    = 0.85
	mixActiveTabTint  = 0.25
	mixTagSoftTint    = 0.35
	mixProgEmptyStep  = 0.22
	mixProgChapStep   = 0.20
	mixProgActStep    = 0.30
	mixWarnShift      = 0.28
	ansiReset         = "\x1b[0m"
	ansiShortReset    = "\x1b[m"
	ansiDefaultBg     = "\x1b[49m"
	ansiFgBrightReset = "\x1b[39m"
	roundHalf         = 0.5
)

// ThemeColors stores the full palette of surface elevations, text hierarchy, and semantic
// accents derived mathematically from a few seed colors or a named preset.
type ThemeColors struct {
	Preset      string
	BgCanvas    string
	BgBar       string
	BgSubBar    string
	BgPanel     string
	BgDetail    string
	BgCard      string
	BgSlot      string
	BgSelected  string
	FgPrimary   string
	FgBright    string
	FgHeading   string
	FgMuted     string
	FgDim       string
	FgFaint     string
	Accent      string
	AccentFg    string
	AccentSoft  string
	AccentSoftF string
	Secondary   string
	SecondaryFg string
	Success     string
	SuccessFg   string
	Warning     string
	WarningFg   string
	Danger      string
	DangerFg    string
	TabActive   string
	TabActiveFg string
	ReviewBg    string
	ReviewFg    string
	TagSlowBg   string
	TagSlowFg   string
	TagConfBg   string
	TagConfFg   string
	TagClunkBg  string
	TagClunkFg  string
	WidthBadgeB string
	WidthBadgeF string
	ConflictBg  string
	ConflictFg  string
	CharFg      string
	LocFg       string
	OtherFg     string
	AttrHumFg   string
	AttrEditFg  string
	AttrAIFg    string
	CommentFg   string
	LintWarnFg  string
	ProgChap    string
	ProgAct     string
	ProgNovel   string
	ProgEmpty   string
}

type rgbColor struct {
	r uint8
	g uint8
	b uint8
}

// ValidThemePresets returns the supported built-in studio theme preset names.
func ValidThemePresets() []string {
	return []string{"midnight", "catppuccin", "nord", "gruvbox", "tokyo-night", "rose-pine"}
}

func presetSeedConfig(preset string) core.StudioThemeConfig {
	switch strings.ToLower(strings.TrimSpace(preset)) {
	case "catppuccin", "catppuccin-mocha", "mocha":
		return core.StudioThemeConfig{
			Preset:     "catppuccin",
			Background: "#1E1E2E",
			Foreground: "#CDD6F4",
			Accent:     "#89B4FA",
			Secondary:  "#CBA6F7",
			Success:    "#A6E3A1",
			Warning:    "#F9E2AF",
			Danger:     "#F38BA8",
		}
	case "nord":
		return core.StudioThemeConfig{
			Preset:     "nord",
			Background: "#2E3440",
			Foreground: "#ECEFF4",
			Accent:     "#88C0D0",
			Secondary:  "#B48EAD",
			Success:    "#A3BE8C",
			Warning:    "#EBCB8B",
			Danger:     "#BF616A",
		}
	case "gruvbox", "gruvbox-dark":
		return core.StudioThemeConfig{
			Preset:     "gruvbox",
			Background: "#1D2021",
			Foreground: "#EBDBB2",
			Accent:     "#83A598",
			Secondary:  "#D3869B",
			Success:    "#B8BB26",
			Warning:    "#FABD2F",
			Danger:     "#FB4934",
		}
	case "tokyo-night", "tokyonight":
		return core.StudioThemeConfig{
			Preset:     "tokyo-night",
			Background: "#1A1B26",
			Foreground: "#C0CAF5",
			Accent:     "#7AA2F7",
			Secondary:  "#BB9AF7",
			Success:    "#9ECE6A",
			Warning:    "#E0AF68",
			Danger:     "#F7768E",
		}
	case "rose-pine", "rosepine":
		return core.StudioThemeConfig{
			Preset:     "rose-pine",
			Background: "#191724",
			Foreground: "#E0DEF4",
			Accent:     "#9CCFD8",
			Secondary:  "#C4A7E7",
			Success:    "#31748F",
			Warning:    "#F6C177",
			Danger:     "#EB6F92",
		}
	default:
		return core.StudioThemeConfig{
			Preset:     "midnight",
			Background: "#0B101B",
			Foreground: "#E2E8F0",
			Accent:     "#38BDF8",
			Secondary:  "#C084FC",
			Success:    "#34D399",
			Warning:    "#FBBF24",
			Danger:     "#FB7185",
		}
	}
}

// ResolveThemeSeeds merges a named preset with explicit non-empty hex seed overrides.
func ResolveThemeSeeds(cfg core.StudioThemeConfig) core.StudioThemeConfig {
	out := presetSeedConfig(cfg.Preset)
	if v, ok := normalizeHexColor(cfg.Background); ok {
		out.Background = v
	}
	if v, ok := normalizeHexColor(cfg.Foreground); ok {
		out.Foreground = v
	}
	if v, ok := normalizeHexColor(cfg.Accent); ok {
		out.Accent = v
	}
	if v, ok := normalizeHexColor(cfg.Secondary); ok {
		out.Secondary = v
	}
	if v, ok := normalizeHexColor(cfg.Success); ok {
		out.Success = v
	}
	if v, ok := normalizeHexColor(cfg.Warning); ok {
		out.Warning = v
	}
	if v, ok := normalizeHexColor(cfg.Danger); ok {
		out.Danger = v
	}
	return out
}

// DeriveThemeColors generates the complete studio palette from seed colors.
func DeriveThemeColors(cfg core.StudioThemeConfig) ThemeColors {
	seed := ResolveThemeSeeds(cfg)
	bg := seed.Background
	fg := seed.Foreground
	acc := seed.Accent
	sec := seed.Secondary
	okCol := seed.Success
	warn := seed.Warning
	errCol := seed.Danger

	tabAct := blendHex(acc, fg, mixActiveTabTint)
	selBase := blendHex(bg, fg, mixSelectFgStep)
	bgSelected := blendHex(selBase, acc, mixSelectAccStep)
	accentSoft := blendHex(okCol, fg, mixProgChapStep)
	revBg := blendHex(acc, okCol, mixTagSoftTint)
	widthBadgeB := blendHex(bg, acc, mixWarnShift)

	return ThemeColors{
		Preset:      seed.Preset,
		BgCanvas:    bg,
		BgBar:       blendHex(bg, fg, mixBarStep),
		BgSubBar:    blendHex(bg, fg, mixSubBarStep),
		BgPanel:     blendHex(bg, fg, mixPanelStep),
		BgDetail:    blendHex(bg, fg, mixDetailStep),
		BgCard:      blendHex(bg, fg, mixCardStep),
		BgSlot:      blendHex(bg, fg, mixSlotStep),
		BgSelected:  bgSelected,
		FgPrimary:   fg,
		FgBright:    blendHex(fg, themeLightTextHex, mixBrightStep),
		FgHeading:   blendHex(fg, acc, 1.0-mixHeadingTint),
		FgMuted:     blendHex(bg, fg, mixMutedStep),
		FgDim:       blendHex(bg, fg, mixDimStep),
		FgFaint:     blendHex(bg, fg, mixFaintStep),
		Accent:      acc,
		AccentFg:    contrastingFgHex(acc),
		AccentSoft:  accentSoft,
		AccentSoftF: contrastingFgHex(accentSoft),
		Secondary:   sec,
		SecondaryFg: contrastingFgHex(sec),
		Success:     okCol,
		SuccessFg:   contrastingFgHex(okCol),
		Warning:     warn,
		WarningFg:   contrastingFgHex(warn),
		Danger:      errCol,
		DangerFg:    contrastingFgHex(errCol),
		TabActive:   tabAct,
		TabActiveFg: contrastingFgHex(tabAct),
		ReviewBg:    revBg,
		ReviewFg:    contrastingFgHex(revBg),
		TagSlowBg:   warn,
		TagSlowFg:   contrastingFgHex(warn),
		TagConfBg:   errCol,
		TagConfFg:   contrastingFgHex(errCol),
		TagClunkBg:  sec,
		TagClunkFg:  contrastingFgHex(sec),
		WidthBadgeB: widthBadgeB,
		WidthBadgeF: contrastingFgHex(widthBadgeB),
		ConflictBg:  blendHex(errCol, fg, mixTagSoftTint),
		ConflictFg:  contrastingFgHex(blendHex(errCol, fg, mixTagSoftTint)),
		CharFg:      blendHex(warn, fg, mixTagSoftTint),
		LocFg:       acc,
		OtherFg:     sec,
		AttrHumFg:   okCol,
		AttrEditFg:  warn,
		AttrAIFg:    blendHex(sec, errCol, mixBrightStep),
		CommentFg:   blendHex(warn, fg, mixBrightStep),
		LintWarnFg:  blendHex(warn, errCol, mixBrightStep),
		ProgChap:    okCol,
		ProgAct:     sec,
		ProgNovel:   warn,
		ProgEmpty:   blendHex(bg, fg, mixProgEmptyStep),
	}
}

func normalizeHexColor(raw string) (string, bool) {
	c, ok := parseHexRGB(raw)
	if !ok {
		return "", false
	}
	return fmt.Sprintf("#%02X%02X%02X", c.r, c.g, c.b), true
}

func parseHexRGB(raw string) (rgbColor, bool) {
	clean := strings.TrimPrefix(strings.TrimSpace(raw), "#")
	if len(clean) != themeHexLen {
		return rgbColor{}, false
	}
	val, err := strconv.ParseUint(clean, themeHexBase, 32)
	if err != nil {
		return rgbColor{}, false
	}
	return rgbColor{
		r: uint8((val >> themeShiftRed) & themeHexMask),
		g: uint8((val >> themeShiftGreen) & themeHexMask),
		b: uint8(val & themeHexMask),
	}, true
}

func blendHex(aHex, bHex string, t float64) string {
	a, okA := parseHexRGB(aHex)
	b, okB := parseHexRGB(bHex)
	if !okA || !okB {
		return aHex
	}
	if t < 0 {
		t = 0
	} else if t > 1 {
		t = 1
	}
	mix := func(x, y uint8) uint8 {
		v := float64(x)*(1.0-t) + float64(y)*t
		if v < 0 {
			return 0
		}
		if v > themeMaxChannel {
			return themeMaxChannel
		}
		return uint8(v + roundHalf)
	}
	return fmt.Sprintf("#%02X%02X%02X", mix(a.r, b.r), mix(a.g, b.g), mix(a.b, b.b))
}

func contrastingFgHex(bgHex string) string {
	c, ok := parseHexRGB(bgHex)
	if !ok {
		return themeLightTextHex
	}
	luma := (int(c.r)*themeLumaRedWeight + int(c.g)*themeLumaGrnWeight + int(c.b)*themeLumaBluWeight) /
		themeLumaDivisor
	if luma >= themeLumaThreshold {
		return themeDarkTextHex
	}
	return themeLightTextHex
}

func bgSGRSeq(hex string) string {
	c, ok := parseHexRGB(hex)
	if !ok {
		return ""
	}
	return fmt.Sprintf("\x1b[48;2;%d;%d;%dm", c.r, c.g, c.b)
}

func paintSurfaceRow(line, bgHex string, width int) string {
	bgSGR := bgSGRSeq(bgHex)
	if bgSGR == "" {
		if width > 0 {
			return lipgloss.PlaceHorizontal(width, lipgloss.Left, line)
		}
		return line
	}
	if width > 0 && lipgloss.Width(line) > width {
		line = ansi.Truncate(line, width, "…")
	}
	pad := 0
	if width > 0 {
		pad = max(0, width-lipgloss.Width(line))
	}
	patched := patchInternalBgResets(line, bgSGR)
	return bgSGR + patched + strings.Repeat(" ", pad) + ansiReset
}

func patchInternalBgResets(line, bgSGR string) string {
	if !strings.Contains(line, "\x1b[") {
		return line
	}
	out := strings.ReplaceAll(line, ansiReset, ansiReset+bgSGR)
	out = strings.ReplaceAll(out, ansiShortReset, ansiShortReset+bgSGR)
	out = strings.ReplaceAll(out, ansiDefaultBg, bgSGR)
	out = strings.ReplaceAll(out, ansiFgBrightReset, ansiFgBrightReset+bgSGR)
	return out
}

func paintSurfaceBox(content, bgHex string, width, height, padY, padX int) string {
	if width <= 0 {
		width = defaultWidth
	}
	innerW := max(1, width-padX*bibleColSplitDivisor)
	rawLines := strings.Split(content, "\n")
	if content == "" {
		rawLines = []string{""}
	}

	totalRows := max(height, len(rawLines)+padY*bibleColSplitDivisor)
	rows := make([]string, 0, totalRows)
	blankRow := paintSurfaceRow("", bgHex, width)
	for range padY {
		rows = append(rows, blankRow)
	}
	prefix := strings.Repeat(" ", max(0, padX))
	for _, raw := range rawLines {
		if lipgloss.Width(raw) > innerW {
			raw = ansi.Truncate(raw, innerW, "…")
		}
		rows = append(rows, paintSurfaceRow(prefix+raw, bgHex, width))
	}
	for range padY {
		rows = append(rows, blankRow)
	}
	for len(rows) < totalRows {
		rows = append(rows, blankRow)
	}
	return strings.Join(rows, "\n")
}
