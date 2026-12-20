package studio

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode"

	lipgloss "charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/darkliquid/novel/pkg/core"
	"github.com/darkliquid/novel/pkg/snapshot"
	"github.com/darkliquid/novel/pkg/storage"
)

const (
	// ModeNormal is the default browsing, navigation, and leader-menu studio mode.
	ModeNormal StudioMode = iota
	// ModeInsert is active when editing prose or forms.
	ModeInsert
	// ModeReview enables fast single-key paragraph tagging in manuscript view.
	ModeReview
	// ModeCommand is active when using the colon prompt, command palette, or search input.
	ModeCommand
	// ModeVisual is active when selecting one or more paragraphs for copy or cut.
	ModeVisual

	fuzzyScoreBaseMatch   = 10
	fuzzyScoreConsecutive = 15
	fuzzyScoreWordStart   = 20
	fuzzyScoreTitleBonus  = 25
	fuzzyScoreExactWord   = 40
	fuzzyScoreGapPenalty  = 1

	whichKeyItemGap        = "   "
	whichKeyMaxRows        = 3
	minPaletteCardWidth    = 44
	maxPaletteCardWidth    = 88
	paletteHorizMargin     = 6
	paletteHeaderRows      = 3
	paletteInteriorChrome  = 5
	paletteBoxVertPad      = 2
	paletteChromeRows      = paletteInteriorChrome + paletteBoxVertPad
	maxPaletteVisibleRows  = 14
	paletteCatColWidth     = 11
	paletteCatBracketWidth = 2
	paletteMinTitleWidth   = 10
	paletteRowGapWidth     = 2
	configMigrateFilePerm  = 0o600
	themeTitleWordCapSplit = "-"

	fixedComparePaletteEntries = 2
	actionPrefixCompare        = "compare:"
)

// StudioMode identifies the active modal input state of novel studio.
type StudioMode int //nolint:revive // matches Phase 1 design spec public API name

// Label returns the uppercase mode pill label for the studio status bar.
func (m StudioMode) Label() string {
	switch m {
	case ModeNormal:
		return "NORMAL"
	case ModeInsert:
		return "INSERT"
	case ModeReview:
		return "REVIEW"
	case ModeCommand:
		return "COMMAND"
	case ModeVisual:
		return "VISUAL"
	default:
		return "NORMAL"
	}
}

// LeaderHint describes one next-key option in the dynamic Which-Key bar.
type LeaderHint struct {
	Key     string
	Label   string
	IsGroup bool
}

// PaletteEntry represents one fuzzy-searchable entry in the studio Command Palette.
type PaletteEntry struct {
	ActionID string
	Category string
	Title    string
	Keywords string
	Shortcut string
}

// MigrationRename records one legacy keybinding action ID rewritten to its canonical ID.
type MigrationRename struct {
	From string `json:"from"`
	To   string `json:"to"`
}

// MigrationCollision records a custom direct key that collides with a modal NORMAL core key.
type MigrationCollision struct {
	ActionID      string `json:"actionId"`
	Key           string `json:"key"`
	ConflictsWith string `json:"conflictsWith"`
}

// MigrationReport summarizes keybinding renames, modal collisions, and backup paths.
type MigrationReport struct {
	ConfigPath string               `json:"configPath"`
	BackupPath string               `json:"backupPath,omitempty"`
	Preset     string               `json:"preset"`
	Renamed    []MigrationRename    `json:"renamed,omitempty"`
	Collisions []MigrationCollision `json:"collisions,omitempty"`
	Changed    bool                 `json:"changed"`
}

type scoredPaletteEntry struct {
	entry   PaletteEntry
	score   int
	origIdx int
}

// BuildPaletteEntries builds the Command Palette catalog from CanonicalActions(),
// built-in theme presets, and optional dynamic entries (such as snapshots).
func BuildPaletteEntries(km studioKeyMap, extraDynamic []PaletteEntry) []PaletteEntry {
	actions := CanonicalActions()
	presets := ValidThemePresets()
	out := make([]PaletteEntry, 0, len(actions)+len(presets)+len(extraDynamic))

	for _, sp := range actions {
		if isPaletteSkippedAction(sp.ID) {
			continue
		}
		shortcut := km.DisplayShortcut(sp.ID)
		if shortcut == "" {
			shortcut = sp.Command
		}
		out = append(out, PaletteEntry{
			ActionID: sp.ID,
			Category: sp.Category,
			Title:    sp.Title,
			Keywords: buildActionKeywords(sp),
			Shortcut: shortcut,
		})
	}

	for _, preset := range presets {
		out = append(out, PaletteEntry{
			ActionID: "theme:" + preset,
			Category: "Theme",
			Title:    "Theme: " + formatThemePresetTitle(preset),
			Keywords: preset + " theme color palette appearance",
			Shortcut: ":theme:" + preset,
		})
	}

	out = append(out, extraDynamic...)
	return out
}

// BuildSnapshotPaletteEntries builds dynamic Command Palette compare entries for auto,
// pre-edit, and every available project snapshot.
func BuildSnapshotPaletteEntries(snaps []snapshot.Info) []PaletteEntry {
	out := make([]PaletteEntry, 0, len(snaps)+fixedComparePaletteEntries)
	out = append(out,
		PaletteEntry{
			ActionID: actionPrefixCompare + baselineAutoText,
			Category: catCompare,
			Title:    "Compare: Auto (Latest Snapshot)",
			Keywords: "compare baseline snapshot latest auto reference diff",
			Shortcut: ":compare " + baselineAutoText,
		},
		PaletteEntry{
			ActionID: actionPrefixCompare + baselinePreEditText,
			Category: catCompare,
			Title:    "Compare: Pre-Edit Baseline",
			Keywords: "compare baseline pre-edit original reference diff",
			Shortcut: ":compare " + baselinePreEditText,
		},
	)
	for _, info := range snaps {
		if strings.TrimSpace(info.Name) == "" {
			continue
		}
		out = append(out, PaletteEntry{
			ActionID: actionPrefixCompare + info.Name,
			Category: catCompare,
			Title:    formatSnapshotPaletteTitle(info),
			Keywords: strings.TrimSpace(fmt.Sprintf("compare snapshot baseline reference %s %s", info.Name, info.Kind)),
			Shortcut: ":compare " + info.Name,
		})
	}
	return out
}

func formatSnapshotPaletteTitle(info snapshot.Info) string {
	title := "Compare Snapshot: " + info.Name
	kind := strings.TrimSpace(info.Kind)
	switch {
	case kind != "" && info.TotalWords > 0:
		return fmt.Sprintf("%s (%s, %dw)", title, kind, info.TotalWords)
	case kind != "":
		return fmt.Sprintf("%s (%s)", title, kind)
	case info.TotalWords > 0:
		return fmt.Sprintf("%s (%dw)", title, info.TotalWords)
	default:
		return title
	}
}

func isPaletteSkippedAction(actionID string) bool {
	return actionID == actionLeader || actionID == actionCommandPalette || strings.HasPrefix(actionID, "editor_")
}

func buildActionKeywords(sp ActionSpec) string {
	parts := make([]string, 0, len(sp.Keywords)+minSequenceTokens)
	parts = append(parts, sp.Keywords...)
	if sp.ID != "" {
		parts = append(parts, sp.ID)
	}
	if sp.Command != "" {
		parts = append(parts, sp.Command)
	}
	return strings.Join(parts, " ")
}

func formatThemePresetTitle(preset string) string {
	parts := strings.Split(preset, themeTitleWordCapSplit)
	for i, p := range parts {
		if p == "" {
			continue
		}
		runes := []rune(p)
		runes[0] = unicode.ToUpper(runes[0])
		parts[i] = string(runes)
	}
	return strings.Join(parts, " ")
}

// FuzzyMatchPalette filters and ranks Command Palette entries with a pure-Go subsequence
// scorer favoring word-boundary, exact-word, title, and contiguous matches.
func FuzzyMatchPalette(entries []PaletteEntry, query string) []PaletteEntry {
	trimmed := strings.ToLower(strings.TrimSpace(query))
	if trimmed == "" {
		return slices.Clone(entries)
	}
	tokens := strings.Fields(trimmed)
	scored := make([]scoredPaletteEntry, 0, len(entries))
	for i, entry := range entries {
		score, ok := scorePaletteEntry(entry, tokens)
		if !ok {
			continue
		}
		scored = append(scored, scoredPaletteEntry{entry: entry, score: score, origIdx: i})
	}
	slices.SortFunc(scored, func(a, b scoredPaletteEntry) int {
		if c := cmp.Compare(b.score, a.score); c != 0 {
			return c
		}
		return cmp.Compare(a.origIdx, b.origIdx)
	})
	out := make([]PaletteEntry, len(scored))
	for i, item := range scored {
		out[i] = item.entry
	}
	return out
}

func scorePaletteEntry(entry PaletteEntry, tokens []string) (int, bool) {
	haystack := strings.ToLower(
		entry.Category + " " + entry.Title + " " + entry.Keywords + " " + entry.ActionID + " " + entry.Shortcut,
	)
	titleLower := strings.ToLower(entry.Title)
	actionLower := strings.ToLower(entry.ActionID)
	haystackRunes := []rune(haystack)
	titleRunes := []rune(titleLower)
	total := 0

	for _, tok := range tokens {
		tokRunes := []rune(tok)
		hScore, ok := fuzzySubsequenceScore(haystackRunes, tokRunes)
		if !ok {
			return 0, false
		}
		total += hScore
		if tScore, tOK := fuzzySubsequenceScore(titleRunes, tokRunes); tOK {
			total += tScore + fuzzyScoreTitleBonus
		}
		if hasExactWordToken(titleLower, tok) || hasExactWordToken(actionLower, tok) {
			total += fuzzyScoreExactWord
		}
	}
	return total, true
}

func hasExactWordToken(text, tok string) bool {
	for word := range strings.FieldsFuncSeq(text, isWordSeparatorRune) {
		if word == tok {
			return true
		}
	}
	return false
}

func isWordSeparatorRune(r rune) bool {
	return r == ' ' || r == ':' || r == '_' || r == '-' || r == '/' || r == '.'
}

func fuzzySubsequenceScore(text, query []rune) (int, bool) {
	if len(query) == 0 {
		return 0, true
	}
	if len(query) > len(text) {
		return 0, false
	}
	best := 0
	matched := false
	for start := range text {
		if text[start] != query[0] {
			continue
		}
		score, ok := scoreSubsequenceFrom(text, query, start)
		if !ok {
			break
		}
		if !matched || score > best {
			best = score
			matched = true
		}
	}
	return best, matched
}

func scoreSubsequenceFrom(text, query []rune, start int) (int, bool) {
	score := fuzzyScoreBaseMatch
	if start == 0 || isWordSeparatorRune(text[start-1]) {
		score += fuzzyScoreWordStart
	}
	prev := start
	qi := 1
	for ti := start + 1; ti < len(text) && qi < len(query); ti++ {
		if text[ti] != query[qi] {
			continue
		}
		score += fuzzyScoreBaseMatch
		if ti == prev+1 {
			score += fuzzyScoreConsecutive
		} else {
			score -= (ti - prev - 1) * fuzzyScoreGapPenalty
		}
		if isWordSeparatorRune(text[ti-1]) {
			score += fuzzyScoreWordStart
		}
		prev = ti
		qi++
	}
	if qi != len(query) {
		return 0, false
	}
	return score, true
}

func renderWhichKeyBar(pal studioPalette, km studioKeyMap, prefix []string, width int) string {
	if width <= 0 {
		width = defaultWidth
	}
	hints := km.LeaderHintsForPrefix(prefix)
	crumb := pal.tabActive.Render(formatSequenceDisplay(prefix))
	cancel := pal.muted.Render("Esc cancel")
	if len(hints) == 0 {
		row := fullWidthRow(crumb+" "+pal.muted.Render("no bindings"), cancel, width)
		return paintSurfaceRow(row, pal.colors.BgSubBar, width)
	}

	items := make([]string, 0, len(hints))
	for _, h := range hints {
		items = append(items, renderWhichKeyItem(pal, h))
	}
	rows := packWhichKeyRows(crumb, cancel, items, width)
	painted := make([]string, len(rows))
	for i, r := range rows {
		painted[i] = paintSurfaceRow(r, pal.colors.BgSubBar, width)
	}
	return strings.Join(painted, "\n")
}

func renderWhichKeyItem(pal studioPalette, h LeaderHint) string {
	keyLabel := pal.cursorBar.Render(formatKeyToken(h.Key))
	if h.IsGroup {
		return keyLabel + " " + pal.sectionHdr.Render("+"+h.Label)
	}
	return keyLabel + " " + pal.prose.Render(h.Label)
}

func packWhichKeyRows(crumb, cancel string, items []string, width int) []string {
	crumbW := lipgloss.Width(crumb)
	cancelW := lipgloss.Width(cancel)
	gapW := lipgloss.Width(whichKeyItemGap)
	indent := strings.Repeat(" ", min(crumbW+1, max(1, width/bibleColSplitDivisor)))

	rows := make([]string, 0, whichKeyMaxRows)
	cur := crumb
	curW := crumbW
	rowLimit := max(1, width-cancelW-proseGutterWidth)

	for _, item := range items {
		itemW := lipgloss.Width(item)
		sep := "  "
		sepW := proseGutterWidth
		if cur != crumb && cur != indent {
			sep = whichKeyItemGap
			sepW = gapW
		}
		if cur != crumb && cur != indent && curW+sepW+itemW > rowLimit && len(rows)+1 < whichKeyMaxRows {
			rows = append(rows, cur)
			cur = indent + item
			curW = lipgloss.Width(cur)
			rowLimit = max(1, width-proseGutterWidth)
			continue
		}
		cur += sep + item
		curW += sepW + itemW
	}
	rows = append(rows, cur)
	rows[0] = fullWidthRow(rows[0], cancel, width)
	return rows
}

type paletteBounds struct {
	leftPad      int
	cardW        int
	topPad       int
	cardH        int
	padY         int
	firstRowY    int
	visibleStart int
	visibleEnd   int
}

func computePaletteBounds(entries []PaletteEntry, selectedIdx, width, height int) paletteBounds {
	if width <= 0 {
		width = defaultWidth
	}
	if height <= 0 {
		height = defaultHeight
	}
	cardW := min(max(minPaletteCardWidth, width-paletteHorizMargin), min(maxPaletteCardWidth, width))
	leftPad := max(0, (width-cardW)/bibleColSplitDivisor)
	padY := 1
	chrome := paletteChromeRows
	if height < paletteChromeRows+1 {
		padY = 0
		chrome = paletteInteriorChrome
	}
	maxRows := min(maxPaletteVisibleRows, max(1, height-chrome))

	visibleStart, visibleEnd := 0, 0
	bodyRows := 1
	if len(entries) > 0 {
		sel := clampIndex(selectedIdx, len(entries))
		if sel >= maxRows {
			visibleStart = sel - maxRows + 1
		}
		visibleEnd = min(len(entries), visibleStart+maxRows)
		bodyRows = visibleEnd - visibleStart
	}

	cardH := bodyRows + chrome
	topPad := max(0, (height-cardH)/bibleColSplitDivisor)
	firstRowY := topPad + padY + paletteHeaderRows
	return paletteBounds{
		leftPad:      leftPad,
		cardW:        cardW,
		topPad:       topPad,
		cardH:        cardH,
		padY:         padY,
		firstRowY:    firstRowY,
		visibleStart: visibleStart,
		visibleEnd:   visibleEnd,
	}
}

func paletteLayoutBounds(entries []PaletteEntry, selectedIdx, width, height int) (int, int, int, int, int, int) {
	b := computePaletteBounds(entries, selectedIdx, width, height)
	return b.leftPad, b.cardW, b.topPad, b.firstRowY, b.visibleStart, b.visibleEnd
}

func renderCommandPalette(
	pal studioPalette,
	entries []PaletteEntry,
	selectedIdx int,
	inputView string,
	width, height int,
) string {
	if width <= 0 {
		width = defaultWidth
	}
	if height <= 0 {
		height = defaultHeight
	}
	b := computePaletteBounds(entries, selectedIdx, width, height)
	innerW := max(1, b.cardW-proseGutterWidth*bibleColSplitDivisor)

	header := fullWidthRow(
		pal.sectionHdr.Render("Command Palette"),
		pal.muted.Render(fmt.Sprintf("%d actions  •  Esc close", len(entries))),
		innerW,
	)
	inputLine := nonEmpty(inputView, pal.sectionHdr.Render("Palette: █"))
	divider := pal.muted.Render(strings.Repeat("─", innerW))
	bodyLines := buildPaletteListLines(pal, entries, selectedIdx, innerW, b.visibleStart, b.visibleEnd)
	footer := pal.muted.Render("↑/↓ move  •  Enter run  •  Esc close")

	lines := make([]string, 0, len(bodyLines)+paletteInteriorChrome)
	lines = append(lines, header, inputLine, divider)
	lines = append(lines, bodyLines...)
	lines = append(lines, divider, footer)

	card := paintSurfaceBox(strings.Join(lines, "\n"), pal.colors.BgCard, b.cardW, b.cardH, b.padY, proseGutterWidth)
	return centerPaletteCard(pal, card, width, height, b.leftPad, b.topPad)
}

func buildPaletteListLines(
	pal studioPalette,
	entries []PaletteEntry,
	selectedIdx, innerW, visibleStart, visibleEnd int,
) []string {
	if len(entries) == 0 || visibleStart >= visibleEnd {
		return []string{pal.muted.Render("  No matching commands")}
	}
	sel := clampIndex(selectedIdx, len(entries))
	lines := make([]string, 0, visibleEnd-visibleStart)
	for i := visibleStart; i < visibleEnd; i++ {
		lines = append(lines, formatPaletteRow(pal, entries[i], i == sel, innerW))
	}
	return lines
}

func formatPaletteRow(pal studioPalette, e PaletteEntry, selected bool, innerW int) string {
	marker := "  "
	if selected {
		marker = "▶ "
	}
	catWidth := paletteCatColWidth - paletteCatBracketWidth
	catRaw := fmt.Sprintf("[%-*s]", catWidth, truncateRunes(e.Category, catWidth))
	shortcutStyled := ""
	shortcutW := 0
	if e.Shortcut != "" {
		shortcutStyled = pal.cursorBar.Render(e.Shortcut)
		shortcutW = lipgloss.Width(shortcutStyled)
	}
	prefixW := lipgloss.Width(marker) + lipgloss.Width(catRaw) + 1
	titleAvail := max(paletteMinTitleWidth, innerW-prefixW-shortcutW-paletteRowGapWidth)
	titleText := truncateRunes(e.Title, titleAvail)

	left := pal.muted.Render(marker+catRaw) + " " + pal.prose.Render(titleText)
	if selected {
		left = pal.selectedRow.Render(marker + catRaw + " " + titleText)
	}
	row := fullWidthRow(left, shortcutStyled, innerW)
	if selected {
		return paintSurfaceRow(row, pal.colors.BgSelected, innerW)
	}
	return ansi.Truncate(row, innerW, "…")
}

func centerPaletteCard(pal studioPalette, card string, width, height, leftPad, topPad int) string {
	cardLines := strings.Split(card, "\n")
	rows := make([]string, 0, height)
	blank := paintSurfaceRow("", pal.colors.BgCanvas, width)
	padPrefix := strings.Repeat(" ", max(0, leftPad))

	for range topPad {
		if len(rows) >= height {
			break
		}
		rows = append(rows, blank)
	}
	for _, line := range cardLines {
		if len(rows) >= height {
			break
		}
		rows = append(rows, paintSurfaceRow(padPrefix+line, pal.colors.BgCanvas, width))
	}
	for len(rows) < height {
		rows = append(rows, blank)
	}
	return strings.Join(rows, "\n")
}

// MigrateStudioKeybindings rewrites legacy keybinding action IDs to canonical IDs,
// applies targetPreset, and reports any direct custom keys colliding with modal NORMAL core keys.
func MigrateStudioKeybindings(cfg core.StudioConfig, targetPreset string) (core.StudioConfig, MigrationReport) {
	preset := resolveMigrationPreset(cfg.KeymapPreset, targetPreset)
	out := cfg
	rep := MigrationReport{Preset: preset}

	if strings.TrimSpace(out.KeymapPreset) != preset {
		out.KeymapPreset = preset
		rep.Changed = true
	}
	if len(cfg.Keybindings) == 0 {
		return out, rep
	}

	migrated, renamed := rewriteLegacyKeybindings(cfg.Keybindings)
	out.Keybindings = migrated
	rep.Renamed = renamed
	if len(renamed) > 0 {
		rep.Changed = true
	}
	if preset == KeymapPresetModal {
		rep.Collisions = detectModalCoreCollisions(migrated)
	}
	return out, rep
}

func resolveMigrationPreset(existing, target string) string {
	if strings.TrimSpace(target) != "" {
		if norm, err := ParseKeymapPreset(target); err == nil {
			return norm
		}
	}
	if strings.TrimSpace(existing) != "" {
		if norm, err := ParseKeymapPreset(existing); err == nil {
			return norm
		}
	}
	return KeymapPresetModal
}

func rewriteLegacyKeybindings(src map[string][]string) (map[string][]string, []MigrationRename) {
	aliases := LegacyActionAliases()
	canonicalExplicit := make(map[string]bool, len(src))
	keys := make([]string, 0, len(src))
	for k := range src {
		trimmed := strings.TrimSpace(k)
		if trimmed == "" {
			continue
		}
		keys = append(keys, k)
		if _, isLegacy := aliases[trimmed]; !isLegacy {
			canonicalExplicit[trimmed] = true
		}
	}
	slices.Sort(keys)

	dst := make(map[string][]string, len(keys))
	var renamed []MigrationRename
	for _, rawKey := range keys {
		trimmed := strings.TrimSpace(rawKey)
		cloned := nonNilSliceClone(src[rawKey])
		if canonical, isLegacy := aliases[trimmed]; isLegacy {
			renamed = append(renamed, MigrationRename{From: trimmed, To: canonical})
			if !canonicalExplicit[canonical] {
				dst[canonical] = cloned
			}
			continue
		}
		dst[trimmed] = cloned
	}
	return dst, renamed
}

func detectModalCoreCollisions(bindings map[string][]string) []MigrationCollision {
	leaderKey := resolveLeaderKey(KeymapPresetModal, bindings)
	coreKeys := modalNormalCoreKeys(leaderKey)
	actions := make([]string, 0, len(bindings))
	for id := range bindings {
		actions = append(actions, id)
	}
	slices.Sort(actions)

	seen := make(map[string]bool)
	var collisions []MigrationCollision
	for _, actionID := range actions {
		if isModalNonGlobalAction(actionID) {
			continue
		}
		for _, raw := range bindings[actionID] {
			tokens := tokenizeBinding(raw, leaderKey)
			if len(tokens) != 1 {
				continue
			}
			keyTok := tokens[0]
			coreAction, exists := coreKeys[keyTok]
			if !exists || coreAction == actionID {
				continue
			}
			dedupeKey := actionID + "\x00" + keyTok
			if seen[dedupeKey] {
				continue
			}
			seen[dedupeKey] = true
			collisions = append(collisions, MigrationCollision{
				ActionID:      actionID,
				Key:           keyTok,
				ConflictsWith: coreAction,
			})
		}
	}
	return collisions
}

func isModalNonGlobalAction(actionID string) bool {
	if strings.HasPrefix(actionID, "tag_") || strings.HasPrefix(actionID, "editor_") {
		return true
	}
	switch actionID {
	case "filter_bible", "toggle_links", "toggle_corkboard", "back_note",
		"next_link", "prev_link", "clear_tag", actionTogglePaneFocus, actionDraftScene,
		actionYankPara, actionCutPara, actionPasteBelow, actionPasteAbove:
		return true
	default:
		return false
	}
}

func modalNormalCoreKeys(leaderKey string) map[string]string {
	coreKeys := map[string]string{
		"i":      actionInsert,
		"v":      actionEnterReview,
		"o":      "insert_below",
		"O":      "insert_above",
		":":      actionCommand,
		"/":      actionSearch,
		"?":      actionHelp,
		"q":      actionQuit,
		"j":      keyNameDown,
		"k":      keyNameUp,
		"g":      "novel_start",
		"G":      "novel_end",
		"0":      "scene_start",
		"$":      "scene_end",
		"ctrl+p": actionCommandPalette,
		"ctrl+h": actionFocusLeft,
		"ctrl+l": actionFocusRight,
	}
	if leaderKey != "" {
		coreKeys[leaderKey] = actionLeader
	}
	return coreKeys
}

// MigrateConfigFile reads a novel JSON config file, migrates studio.keybindings and preset,
// preserves all unknown/sibling JSON keys, and when !dryRun && rep.Changed atomically writes
// a .bak backup and updated config.
func MigrateConfigFile(path, targetPreset string, dryRun bool) (MigrationReport, error) {
	cleanPath := filepath.Clean(strings.TrimSpace(path))
	if cleanPath == "" || cleanPath == "." {
		return MigrationReport{}, errors.New("studio: config path cannot be empty")
	}
	if strings.TrimSpace(targetPreset) != "" {
		if _, err := ParseKeymapPreset(targetPreset); err != nil {
			return MigrationReport{}, err
		}
	}

	raw, err := os.ReadFile(cleanPath)
	if err != nil {
		return MigrationReport{}, fmt.Errorf("studio: read config %q: %w", cleanPath, err)
	}
	rootMap, studioMap, studioCfg, err := parseMigrationConfigMaps(cleanPath, raw)
	if err != nil {
		return MigrationReport{}, err
	}

	updatedStudio, rep := MigrateStudioKeybindings(studioCfg, targetPreset)
	rep.ConfigPath = cleanPath
	if dryRun || !rep.Changed {
		return rep, nil
	}

	backupPath := cleanPath + ".bak"
	if err := storage.WriteFileAtomic(backupPath, raw, configMigrateFilePerm); err != nil {
		return MigrationReport{}, fmt.Errorf("studio: write backup %q: %w", backupPath, err)
	}
	encoded, err := encodeMigratedConfigMaps(cleanPath, rootMap, studioMap, updatedStudio)
	if err != nil {
		return MigrationReport{}, err
	}
	if err := storage.WriteFileAtomic(cleanPath, encoded, configMigrateFilePerm); err != nil {
		return MigrationReport{}, fmt.Errorf("studio: write migrated config %q: %w", cleanPath, err)
	}
	rep.BackupPath = backupPath
	return rep, nil
}

func parseMigrationConfigMaps(
	path string,
	raw []byte,
) (map[string]json.RawMessage, map[string]json.RawMessage, core.StudioConfig, error) {
	rootMap := make(map[string]json.RawMessage)
	studioMap := make(map[string]json.RawMessage)
	var studioCfg core.StudioConfig

	if len(strings.TrimSpace(string(raw))) == 0 {
		return rootMap, studioMap, studioCfg, nil
	}
	if err := json.Unmarshal(raw, &rootMap); err != nil {
		return nil, nil, core.StudioConfig{}, fmt.Errorf("studio: parse config %q: %w", path, err)
	}
	if rawStudio, ok := rootMap["studio"]; ok && len(strings.TrimSpace(string(rawStudio))) > 0 &&
		strings.TrimSpace(string(rawStudio)) != "null" {
		if err := json.Unmarshal(rawStudio, &studioCfg); err != nil {
			return nil, nil, core.StudioConfig{}, fmt.Errorf("studio: parse studio config %q: %w", path, err)
		}
		if err := json.Unmarshal(rawStudio, &studioMap); err != nil {
			return nil, nil, core.StudioConfig{}, fmt.Errorf("studio: parse studio map %q: %w", path, err)
		}
	}
	return rootMap, studioMap, studioCfg, nil
}

func encodeMigratedConfigMaps(
	path string,
	rootMap, studioMap map[string]json.RawMessage,
	updated core.StudioConfig,
) ([]byte, error) {
	if updated.KeymapPreset != "" {
		rawPreset, err := json.Marshal(updated.KeymapPreset)
		if err != nil {
			return nil, fmt.Errorf("studio: encode keymapPreset %q: %w", path, err)
		}
		studioMap["keymapPreset"] = rawPreset
	}
	if updated.Keybindings != nil {
		rawKeys, err := json.Marshal(updated.Keybindings)
		if err != nil {
			return nil, fmt.Errorf("studio: encode keybindings %q: %w", path, err)
		}
		studioMap["keybindings"] = rawKeys
	}
	rawStudio, err := json.Marshal(studioMap)
	if err != nil {
		return nil, fmt.Errorf("studio: encode studio config %q: %w", path, err)
	}
	rootMap["studio"] = rawStudio
	encoded, err := json.MarshalIndent(rootMap, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("studio: encode config %q: %w", path, err)
	}
	return append(encoded, '\n'), nil
}
