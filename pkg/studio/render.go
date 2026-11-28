package studio

import (
	"fmt"
	"math"
	"slices"
	"strings"

	"charm.land/bubbles/v2/help"
	"charm.land/bubbles/v2/viewport"
	lipgloss "charm.land/lipgloss/v2"
	"charm.land/lipgloss/v2/table"

	"github.com/darkliquid/novel-mcp/pkg/attribution"
	"github.com/darkliquid/novel-mcp/pkg/core"
	"github.com/darkliquid/novel-mcp/pkg/linker"
)

const (
	defaultWidth          = 100
	defaultHeight         = 32
	minProseWidth         = 40
	maxProseWidth         = 82
	outerChromeLines      = 5
	minInnerHeight        = 6
	minProseViewportLines = 4
	minListRows           = 4
	outlineChromeLines    = 5
	searchChromeLines     = 2
	dividerPad            = 12
	titleMaxRunes         = 22
	prosePadWidth         = 6
	bibleListMaxItems     = 6
	bibleBodyPadWidth     = 4
	synopsisMaxRunes      = 36
	maxListItems          = 14
	pctFactor             = 100.0
	attrPreviewMaxChars   = 64
	noteSnippetMaxChars   = 110
	crutchPreviewLimit    = 3
	maxSearchResultShown  = 18
)

// ViewState captures the interactive viewport and overlay configuration of one studio pane.
type ViewState struct {
	View              ViewMode
	SceneIdx          int
	ParaIdx           int
	ScrollOffset      int
	NoteIdx           int
	OutlineIdx        int
	SearchIdx         int
	SearchQuery       string
	SearchInputActive bool
	SearchInputView   string
	ShowFullHelp      bool
	Layers            []DisplayLayer
	Follow            bool
	HighlightText     string
	LastSource        string
	StatusBanner      string
	Width             int
	Height            int
}

type studioPalette struct {
	header      lipgloss.Style
	tabActive   lipgloss.Style
	tabIdle     lipgloss.Style
	layerOn     lipgloss.Style
	layerOff    lipgloss.Style
	followOn    lipgloss.Style
	followOff   lipgloss.Style
	sectionHdr  lipgloss.Style
	cursorBar   lipgloss.Style
	prose       lipgloss.Style
	proseActive lipgloss.Style
	muted       lipgloss.Style
	entityChar  lipgloss.Style
	entityLoc   lipgloss.Style
	entityOther lipgloss.Style
	attrHuman   lipgloss.Style
	attrEdited  lipgloss.Style
	attrAI      lipgloss.Style
	conflict    lipgloss.Style
	comment     lipgloss.Style
	lintWarn    lipgloss.Style
	selectedRow lipgloss.Style
	help        help.Model
}

func newPalette(width int) studioPalette {
	h := help.New()
	h.Styles = help.DefaultDarkStyles()
	if width > 0 {
		h.SetWidth(width)
	}
	return studioPalette{
		header: lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#F4F4F5")).Padding(0, 1),
		tabActive: lipgloss.NewStyle().Bold(true).
			Foreground(lipgloss.Color("#111827")).Background(lipgloss.Color("#93C5FD")).Padding(0, 1),
		tabIdle: lipgloss.NewStyle().Foreground(lipgloss.Color("#9CA3AF")).Padding(0, 1),
		layerOn: lipgloss.NewStyle().Bold(true).
			Foreground(lipgloss.Color("#111827")).Background(lipgloss.Color("#86EFAC")).Padding(0, 1),
		layerOff:    lipgloss.NewStyle().Foreground(lipgloss.Color("#6B7280")).Padding(0, 1),
		followOn:    lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#34D399")),
		followOff:   lipgloss.NewStyle().Foreground(lipgloss.Color("#FBBF24")),
		sectionHdr:  lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#E5E7EB")),
		cursorBar:   lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#60A5FA")),
		prose:       lipgloss.NewStyle().Foreground(lipgloss.Color("#E5E7EB")),
		proseActive: lipgloss.NewStyle().Foreground(lipgloss.Color("#FFFFFF")),
		muted:       lipgloss.NewStyle().Foreground(lipgloss.Color("#9CA3AF")),
		entityChar:  lipgloss.NewStyle().Bold(true).Underline(true).Foreground(lipgloss.Color("#FCD34D")),
		entityLoc:   lipgloss.NewStyle().Bold(true).Underline(true).Foreground(lipgloss.Color("#67E8F9")),
		entityOther: lipgloss.NewStyle().Bold(true).Underline(true).Foreground(lipgloss.Color("#C4B5FD")),
		attrHuman:   lipgloss.NewStyle().Foreground(lipgloss.Color("#34D399")),
		attrEdited:  lipgloss.NewStyle().Foreground(lipgloss.Color("#FBBF24")),
		attrAI:      lipgloss.NewStyle().Foreground(lipgloss.Color("#F472B6")),
		conflict:    lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#FCA5A5")),
		comment:     lipgloss.NewStyle().Foreground(lipgloss.Color("#FDE68A")),
		lintWarn:    lipgloss.NewStyle().Foreground(lipgloss.Color("#FB923C")),
		selectedRow: lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#93C5FD")),
		help:        h,
	}
}

// RenderFrame renders the complete single-view studio screen for the given snapshot and state.
func RenderFrame(snap *DataSnapshot, st ViewState) string {
	width := st.Width
	if width <= 0 {
		width = defaultWidth
	}
	height := st.Height
	if height <= 0 {
		height = defaultHeight
	}
	pal := newPalette(width)
	innerHeight := max(minInnerHeight, height-outerChromeLines)

	title := "Untitled"
	if snap != nil && snap.Project != nil && snap.Project.Manifest.Title != "" {
		title = snap.Project.Manifest.Title
	}
	var out strings.Builder
	out.WriteString(renderTopBar(pal, title, snap, st))
	out.WriteByte('\n')
	out.WriteString(pal.muted.Render(strings.Repeat("─", min(width, maxProseWidth+dividerPad))))
	out.WriteByte('\n')

	switch st.View {
	case ViewManuscript:
		out.WriteString(renderManuscript(pal, snap, st, width, innerHeight))
	case ViewBible:
		out.WriteString(renderBible(pal, snap, st, width))
	case ViewOutline:
		out.WriteString(renderOutline(pal, snap, st, innerHeight))
	case ViewStats:
		out.WriteString(renderStats(pal, snap, width))
	case ViewSearch:
		out.WriteString(renderSearch(pal, snap, st, innerHeight))
	}

	out.WriteByte('\n')
	out.WriteString(pal.muted.Render(strings.Repeat("─", min(width, maxProseWidth+dividerPad))))
	out.WriteByte('\n')
	out.WriteString(renderFooterBar(pal, st))
	return out.String()
}

func renderTopBar(pal studioPalette, title string, snap *DataSnapshot, st ViewState) string {
	tabs := []struct {
		mode  ViewMode
		label string
	}{
		{ViewManuscript, "1:Manuscript"},
		{ViewBible, "2:Bible"},
		{ViewOutline, "3:Outline"},
		{ViewStats, "4:Stats"},
		{ViewSearch, "5:Search"},
	}
	var parts []string
	parts = append(parts, pal.header.Render("📖 "+truncateRunes(title, titleMaxRunes)))
	for _, t := range tabs {
		if st.View == t.mode {
			parts = append(parts, pal.tabActive.Render(t.label))
		} else {
			parts = append(parts, pal.tabIdle.Render(t.label))
		}
	}
	followStr := pal.followOff.Render("follow:OFF")
	if st.Follow {
		followStr = pal.followOn.Render("follow:ON")
	}
	parts = append(parts, " "+followStr)
	if snap != nil && snap.OpenSyncConflicts > 0 {
		parts = append(parts, pal.conflict.Render(fmt.Sprintf(" ⚠ %d conflict(s)", snap.OpenSyncConflicts)))
	}
	topLine := strings.Join(parts, " ")

	layerDefs := []struct {
		layer DisplayLayer
		key   string
	}{
		{LayerEntities, "e:entities"},
		{LayerAttribution, "a:attribution"},
		{LayerComments, "c:comments"},
		{LayerLint, "l:lint"},
	}
	var layerPills []string
	for _, ld := range layerDefs {
		if HasLayer(st.Layers, ld.layer) {
			layerPills = append(layerPills, pal.layerOn.Render("["+ld.key+"]"))
		} else {
			layerPills = append(layerPills, pal.layerOff.Render(" "+ld.key+" "))
		}
	}
	layerLine := pal.muted.Render("Layers:") + " " + strings.Join(layerPills, " ")
	if st.LastSource != "" {
		layerLine += "  " + pal.muted.Render("via "+st.LastSource)
	}
	return topLine + "\n" + layerLine
}

func renderFooterBar(pal studioPalette, st ViewState) string {
	if st.SearchInputActive {
		if st.SearchInputView != "" {
			return st.SearchInputView + "  " + pal.muted.Render("(Enter:apply  Esc:cancel)")
		}
		return pal.sectionHdr.Render("Search: "+st.SearchQuery+"█") +
			"  " + pal.muted.Render("(Enter:apply  Esc:cancel)")
	}
	pal.help.ShowAll = st.ShowFullHelp
	helpText := pal.help.View(defaultKeyMap())
	if st.StatusBanner != "" {
		return pal.followOn.Render(st.StatusBanner) + "  " + helpText
	}
	return helpText
}

func renderManuscript(pal studioPalette, snap *DataSnapshot, st ViewState, width, innerHeight int) string {
	if snap == nil || len(snap.Scenes) == 0 {
		return pal.muted.Render("No chapters or scenes found in this project.")
	}
	sIdx := clampIndex(st.SceneIdx, len(snap.Scenes))
	sv := snap.Scenes[sIdx]
	headerStr, headerLines := renderManuscriptHeader(pal, sv, st.Layers)
	drawer := renderManuscriptDrawers(pal, snap, st, sIdx)
	drawerLines := countLines(drawer)

	if len(sv.Scene.Paragraphs) == 0 {
		out := headerStr + pal.muted.Render("  (empty scene — ready for drafting)")
		if drawer != "" {
			out += "\n" + drawer
		}
		return out
	}

	vp, totalLines, availLines := buildManuscriptViewport(pal, sv, st, width, innerHeight, headerLines, drawerLines)
	var sb strings.Builder
	sb.WriteString(headerStr)
	sb.WriteString(vp.View())
	if totalLines > availLines {
		pCursor := clampIndex(st.ParaIdx, len(sv.Scene.Paragraphs))
		pct := math.Round(vp.ScrollPercent() * pctFactor)
		sb.WriteByte('\n')
		sb.WriteString(pal.muted.Render(fmt.Sprintf(
			"  ── ¶ %d/%d  •  lines %d-%d of %d (%.0f%%) ──",
			pCursor+1, len(sv.Scene.Paragraphs), vp.YOffset()+1, min(totalLines, vp.YOffset()+availLines),
			totalLines, pct,
		)))
	}
	if drawer != "" {
		sb.WriteByte('\n')
		sb.WriteString(drawer)
	}
	return sb.String()
}

func renderManuscriptHeader(pal studioPalette, sv SceneViewData, layers []DisplayLayer) (string, int) {
	var sb strings.Builder
	sceneTitle := sv.Scene.Title
	if sceneTitle == "" {
		sceneTitle = sv.Scene.ID
	}
	header := fmt.Sprintf(
		"Chapter %d: %s  •  Scene %d.%d (#%d %s)  •  %d words",
		sv.ChapterNum, sv.ChapterTitle, sv.ChapterNum, sv.Scene.SceneInChap, sv.Scene.GlobalNum,
		sceneTitle, sv.Scene.WordCount,
	)
	if sv.Sheet.POV != "" || sv.Sheet.Status != "" || sv.BeatID != "" {
		header += fmt.Sprintf("  [%s | %s | %s]",
			nonEmpty(sv.Sheet.POV, "-"),
			nonEmpty(string(sv.Sheet.Status), "draft"),
			nonEmpty(sv.BeatID, "unplaced"),
		)
	}
	sb.WriteString(pal.sectionHdr.Render(header))
	sb.WriteByte('\n')
	lines := 1
	if HasLayer(layers, LayerAttribution) {
		sb.WriteString(renderAttrSceneBanner(pal, sv.AttrSummary))
		sb.WriteByte('\n')
		lines++
	}
	return sb.String(), lines
}

func buildManuscriptViewport(
	pal studioPalette,
	sv SceneViewData,
	st ViewState,
	width, innerHeight, headerLines, drawerLines int,
) (viewport.Model, int, int) {
	proseWidth := clampRange(width-prosePadWidth, minProseWidth, maxProseWidth)
	allLines, activeStart, activeEnd := buildManuscriptProseLines(pal, sv, st, proseWidth)
	availLines := max(minProseViewportLines, innerHeight-headerLines-drawerLines)
	if len(allLines) > availLines {
		availLines = max(minProseViewportLines, innerHeight-headerLines-drawerLines-1)
	}

	vp := viewport.New(
		viewport.WithWidth(width),
		viewport.WithHeight(availLines),
	)
	vp.SoftWrap = false
	vp.FillHeight = false
	vp.SetContentLines(allLines)

	yOffset := st.ScrollOffset
	if activeEnd > yOffset+availLines {
		yOffset = activeEnd - availLines
	}
	if activeStart < yOffset {
		yOffset = activeStart
	}
	vp.SetYOffset(yOffset)
	return vp, len(allLines), availLines
}

func renderManuscriptDrawers(pal studioPalette, snap *DataSnapshot, st ViewState, sIdx int) string {
	sv := snap.Scenes[sIdx]
	var sb strings.Builder
	if HasLayer(st.Layers, LayerEntities) {
		pCursor := 0
		if len(sv.Scene.Paragraphs) > 0 {
			pCursor = clampIndex(st.ParaIdx, len(sv.Scene.Paragraphs))
		}
		sb.WriteString(renderEntityDrawer(pal, snap, sIdx, pCursor))
	}
	if HasLayer(st.Layers, LayerComments) {
		sb.WriteString(renderUnanchoredSceneComments(pal, sv))
	}
	if HasLayer(st.Layers, LayerLint) {
		snap.EnsureLint(sIdx)
		sb.WriteString(renderLintDrawer(pal, snap.Scenes[sIdx]))
	}
	return strings.TrimRight(sb.String(), "\n")
}

func buildManuscriptProseLines(
	pal studioPalette,
	sv SceneViewData,
	st ViewState,
	proseWidth int,
) ([]string, int, int) {
	pCursor := clampIndex(st.ParaIdx, len(sv.Scene.Paragraphs))
	var allLines []string
	activeStart, activeEnd := 0, 0
	for i, p := range sv.Scene.Paragraphs {
		block := strings.TrimRight(renderManuscriptPara(pal, sv, p, p.Index == pCursor, st, proseWidth), "\n")
		pLines := strings.Split(block, "\n")
		if p.Index == pCursor {
			activeStart = len(allLines)
			activeEnd = len(allLines) + len(pLines)
		}
		allLines = append(allLines, pLines...)
		if i < len(sv.Scene.Paragraphs)-1 {
			allLines = append(allLines, "")
		}
	}
	return allLines, activeStart, activeEnd
}

// ComputeManuscriptScrollOffset returns the viewport YOffset keeping the active paragraph visible.
func ComputeManuscriptScrollOffset(snap *DataSnapshot, st ViewState) int {
	if snap == nil || len(snap.Scenes) == 0 {
		return 0
	}
	width := st.Width
	if width <= 0 {
		width = defaultWidth
	}
	height := st.Height
	if height <= 0 {
		height = defaultHeight
	}
	innerHeight := max(minInnerHeight, height-outerChromeLines)
	sIdx := clampIndex(st.SceneIdx, len(snap.Scenes))
	sv := snap.Scenes[sIdx]
	if len(sv.Scene.Paragraphs) == 0 {
		return 0
	}
	pal := newPalette(width)
	_, headerLines := renderManuscriptHeader(pal, sv, st.Layers)
	drawerLines := countLines(renderManuscriptDrawers(pal, snap, st, sIdx))
	vp, _, _ := buildManuscriptViewport(pal, sv, st, width, innerHeight, headerLines, drawerLines)
	return vp.YOffset()
}

func countLines(s string) int {
	if s == "" {
		return 0
	}
	return strings.Count(s, "\n") + 1
}

func renderManuscriptPara(
	pal studioPalette,
	sv SceneViewData,
	p core.Paragraph,
	active bool,
	st ViewState,
	proseWidth int,
) string {
	renderedText := p.PlainText
	if HasLayer(st.Layers, LayerEntities) {
		renderedText = applyEntityHighlights(pal, renderedText, sv.MentionsByPara[p.Index])
	}
	if st.HighlightText != "" && strings.Contains(strings.ToLower(p.PlainText), strings.ToLower(st.HighlightText)) {
		renderedText = pal.selectedRow.Render("★ ") + renderedText
	}

	gutter := "  "
	proseStyle := pal.prose
	if active {
		gutter = pal.cursorBar.Render("▌ ")
		proseStyle = pal.proseActive
	}

	body := proseStyle.Width(proseWidth).Render(renderedText)
	var sb strings.Builder
	sb.WriteString(lipgloss.JoinHorizontal(lipgloss.Top, gutter, body))
	sb.WriteByte('\n')

	if HasLayer(st.Layers, LayerAttribution) {
		if badgeLine := renderParaAttributionLine(pal, p.PlainText, sv.AttrSentences); badgeLine != "" {
			sb.WriteString("  " + badgeLine + "\n")
		}
	}
	if HasLayer(st.Layers, LayerComments) {
		for _, c := range commentsForPara(sv.Comments, p.Index, p.PlainText) {
			sb.WriteString("  " + renderCommentLine(pal, c) + "\n")
		}
	}
	return sb.String()
}

func renderAttrSceneBanner(pal studioPalette, sum attribution.UnitSummary) string {
	if sum.TotalWords == 0 {
		return pal.muted.Render("Attribution: no classified words yet")
	}
	humanPct := float64(sum.HumanWords) * pctFactor / float64(sum.TotalWords)
	editedPct := float64(sum.HumanEditedAIWords) * pctFactor / float64(sum.TotalWords)
	aiPct := float64(sum.AIWords) * pctFactor / float64(sum.TotalWords)
	banner := fmt.Sprintf("Attribution: Human %.0f%% (%dw) | Edited-AI %.0f%% (%dw) | AI %.0f%% (%dw)",
		humanPct, sum.HumanWords, editedPct, sum.HumanEditedAIWords, aiPct, sum.AIWords)
	if len(sum.Contributors) > 0 {
		banner += "  •  Authors: " + strings.Join(sum.Contributors, ", ")
	}
	return pal.muted.Render(banner)
}

func renderParaAttributionLine(
	pal studioPalette,
	paraPlain string,
	sentences []attribution.SentenceResult,
) string {
	if len(sentences) == 0 || strings.TrimSpace(paraPlain) == "" {
		return ""
	}
	var badges []string
	seen := make(map[string]bool)
	for _, s := range sentences {
		if s.Text == "" || !strings.Contains(paraPlain, s.Text) {
			continue
		}
		key := fmt.Sprintf("%s:%s", s.Class, s.Author)
		if seen[key] {
			continue
		}
		seen[key] = true
		preview := truncateRunes(s.Text, attrPreviewMaxChars)
		switch s.Class {
		case attribution.ClassHuman:
			badges = append(badges, pal.attrHuman.Render(fmt.Sprintf("[H:%s] %q", s.Author, preview)))
		case attribution.ClassHumanEditedAI:
			badges = append(badges, pal.attrEdited.Render(fmt.Sprintf("[H+AI:%s] %q", s.Author, preview)))
		case attribution.ClassAI:
			badges = append(badges, pal.attrAI.Render(fmt.Sprintf("[AI:%s] %q", s.Author, preview)))
		}
	}
	return strings.Join(badges, "  ")
}

func applyEntityHighlights(pal studioPalette, plain string, mentions []linker.Mention) string {
	if len(mentions) == 0 {
		return plain
	}
	sorted := slices.Clone(mentions)
	slices.SortFunc(sorted, func(a, b linker.Mention) int {
		return a.StartByte - b.StartByte
	})
	var sb strings.Builder
	cursor := 0
	for _, m := range sorted {
		if m.StartByte < cursor || m.EndByte > len(plain) || m.StartByte >= m.EndByte {
			continue
		}
		sb.WriteString(plain[cursor:m.StartByte])
		surface := plain[m.StartByte:m.EndByte]
		switch m.NoteType {
		case core.NoteTypeCharacter:
			sb.WriteString(pal.entityChar.Render(surface))
		case core.NoteTypeLocation:
			sb.WriteString(pal.entityLoc.Render(surface))
		default:
			sb.WriteString(pal.entityOther.Render(surface))
		}
		cursor = m.EndByte
	}
	if cursor < len(plain) {
		sb.WriteString(plain[cursor:])
	}
	return sb.String()
}

func renderEntityDrawer(pal studioPalette, snap *DataSnapshot, sceneIdx, paraIdx int) string {
	entities := snap.EntitiesInParagraph(sceneIdx, paraIdx)
	if len(entities) == 0 {
		return ""
	}
	var sb strings.Builder
	sb.WriteString(pal.sectionHdr.Render("Entities in active paragraph (press 'g' or Enter to focus in Bible):"))
	sb.WriteByte('\n')
	for _, n := range entities {
		snippet := truncateRunes(strings.ReplaceAll(strings.TrimSpace(n.Body), "\n", " "), noteSnippetMaxChars)
		line := fmt.Sprintf("  • [%s] %s (%s)", n.Type, n.Title, n.ID)
		if snippet != "" {
			line += " — " + snippet
		}
		sb.WriteString(pal.muted.Render(line))
		sb.WriteByte('\n')
	}
	return sb.String()
}

func commentsForPara(items []core.Comment, paraIdx int, paraPlain string) []core.Comment {
	var out []core.Comment
	for _, c := range items {
		if c.Scope == core.ScopeParagraph && c.ParagraphIdx == paraIdx {
			out = append(out, c)
			continue
		}
		if c.Quote != "" && strings.Contains(paraPlain, c.Quote) {
			out = append(out, c)
		}
	}
	return out
}

func renderUnanchoredSceneComments(pal studioPalette, sv SceneViewData) string {
	var shown []core.Comment
	for _, c := range sv.Comments {
		matchedPara := false
		for _, p := range sv.Scene.Paragraphs {
			if (c.Scope == core.ScopeParagraph && c.ParagraphIdx == p.Index) ||
				(c.Quote != "" && strings.Contains(p.PlainText, c.Quote)) {
				matchedPara = true
				break
			}
		}
		if !matchedPara {
			shown = append(shown, c)
		}
	}
	if len(shown) == 0 {
		return ""
	}
	var sb strings.Builder
	sb.WriteString(pal.sectionHdr.Render("Scene Comments & Conflicts:"))
	sb.WriteByte('\n')
	for _, c := range shown {
		sb.WriteString("  " + renderCommentLine(pal, c) + "\n")
	}
	return sb.String()
}

func renderCommentLine(pal studioPalette, c core.Comment) string {
	label := fmt.Sprintf("[%s] %s: %s", strings.ToUpper(nonEmpty(c.Kind, "comment")), c.Author, c.Body)
	if c.Kind == kindSyncConflict {
		return pal.conflict.Render("⚠ " + label)
	}
	return pal.comment.Render("✎ " + label)
}

func renderLintDrawer(pal studioPalette, sv SceneViewData) string {
	if sv.LintReport == nil {
		return ""
	}
	rep := sv.LintReport
	var sb strings.Builder
	sb.WriteString(pal.lintWarn.Render(fmt.Sprintf(
		"Craft Lint (dialogue masked): %.1f filter/1k  |  %.1f -ly adverbs/1k  |  quotes=%s",
		rep.FilterWordsPer1K, rep.LyAdverbsPer1K, rep.QuoteStyle,
	)))
	sb.WriteByte('\n')
	for _, h := range rep.AIHits {
		sb.WriteString(pal.lintWarn.Render(fmt.Sprintf("  • AI pattern %s (%dx): %s",
			h.Pattern, h.Count, strings.Join(h.Examples, "; "))))
		sb.WriteByte('\n')
	}
	if len(rep.TopCrutchWords) > 0 {
		var crutches []string
		for _, cw := range rep.TopCrutchWords[:min(crutchPreviewLimit, len(rep.TopCrutchWords))] {
			crutches = append(crutches, fmt.Sprintf("%s(%d)", cw.Word, cw.Count))
		}
		sb.WriteString(pal.muted.Render("  • Top crutch words: " + strings.Join(crutches, ", ")))
		sb.WriteByte('\n')
	}
	return sb.String()
}

func renderBible(pal studioPalette, snap *DataSnapshot, st ViewState, width int) string {
	if snap == nil || len(snap.Notes) == 0 {
		return pal.muted.Render("No Story Bible notes found yet.")
	}
	nIdx := clampIndex(st.NoteIdx, len(snap.Notes))
	n := snap.Notes[nIdx]
	var sb strings.Builder
	sb.WriteString(pal.sectionHdr.Render(fmt.Sprintf("Story Bible (%d/%d notes)", nIdx+1, len(snap.Notes))))
	sb.WriteByte('\n')

	start, end := windowRange(nIdx, len(snap.Notes), min(bibleListMaxItems, maxListItems))
	for i := start; i < end; i++ {
		item := snap.Notes[i]
		line := fmt.Sprintf("  [%s] %s (%s)", item.Type, item.Title, item.ID)
		if i == nIdx {
			sb.WriteString(pal.selectedRow.Render("▶ " + strings.TrimSpace(line)))
		} else {
			sb.WriteString(pal.muted.Render(line))
		}
		sb.WriteByte('\n')
	}
	sb.WriteString(pal.muted.Render(strings.Repeat("·", min(width, maxProseWidth))))
	sb.WriteByte('\n')

	sb.WriteString(pal.sectionHdr.Render(fmt.Sprintf("%s  [%s]  id=%s", n.Title, n.Type, n.ID)))
	sb.WriteByte('\n')
	if len(n.Aliases) > 0 {
		sb.WriteString(pal.muted.Render("Aliases: " + strings.Join(n.Aliases, ", ")))
		sb.WriteByte('\n')
	}
	if len(n.Fields) > 0 {
		var kv []string
		for k, v := range n.Fields {
			kv = append(kv, k+"="+v)
		}
		slices.Sort(kv)
		sb.WriteString(pal.muted.Render("Fields: " + strings.Join(kv, " | ")))
		sb.WriteByte('\n')
	}
	bodyWidth := clampRange(width-bibleBodyPadWidth, minProseWidth, maxProseWidth)
	if body := strings.TrimSpace(n.Body); body != "" {
		sb.WriteString(pal.prose.MarginLeft(2).Width(bodyWidth).Render(body)) //nolint:mnd // 2-col indent
		sb.WriteByte('\n')
	}
	if edges := snap.NoteEdges[n.ID]; len(edges) > 0 {
		sb.WriteString(pal.sectionHdr.Render("Relationships:"))
		sb.WriteByte('\n')
		for _, e := range edges {
			sb.WriteString(pal.muted.Render(fmt.Sprintf("  • %s —[%s:%s]→ %s", e.From, e.Category, e.Label, e.To)))
			sb.WriteByte('\n')
		}
	}
	if backlinks := snap.NoteBacklinks[n.ID]; len(backlinks) > 0 {
		sb.WriteString(pal.sectionHdr.Render("Manuscript Mentions:"))
		sb.WriteByte('\n')
		sb.WriteString(pal.muted.Render("  " + strings.Join(backlinks, ", ")))
		sb.WriteByte('\n')
	}
	return strings.TrimRight(sb.String(), "\n")
}

func renderOutline(pal studioPalette, snap *DataSnapshot, st ViewState, innerHeight int) string {
	if snap == nil || len(snap.Scenes) == 0 {
		return pal.muted.Render("No scenes available to outline.")
	}
	var sb strings.Builder
	hdr := "Outline & Scene Sheets"
	if snap.Outline != nil {
		hdr = fmt.Sprintf("Outline: %s (%s)", snap.Outline.Name, snap.Outline.Framework)
	}
	sb.WriteString(pal.sectionHdr.Render(hdr))
	sb.WriteByte('\n')

	listLimit := max(minListRows, min(maxListItems, innerHeight-outlineChromeLines))
	cursor := clampIndex(st.OutlineIdx, len(snap.Scenes))
	start, end := windowRange(cursor, len(snap.Scenes), listLimit)
	for i := start; i < end; i++ {
		sv := snap.Scenes[i]
		label := fmt.Sprintf("Ch %d.%d (%s)  %dw  [%s]  beat=%s  syn=%s",
			sv.ChapterNum, sv.Scene.SceneInChap, nonEmpty(sv.Scene.Title, sv.Scene.ID),
			sv.Scene.WordCount, nonEmpty(string(sv.Sheet.Status), "draft"),
			nonEmpty(sv.BeatID, "-"), nonEmpty(truncateRunes(sv.Sheet.Synopsis, synopsisMaxRunes), "-"),
		)
		if len(sv.Comments) > 0 {
			label += fmt.Sprintf("  (%d notes)", len(sv.Comments))
		}
		if i == cursor {
			sb.WriteString(pal.selectedRow.Render("▶ " + label))
		} else {
			sb.WriteString(pal.prose.Render("  " + label))
		}
		sb.WriteByte('\n')
	}

	sel := snap.Scenes[cursor]
	sb.WriteByte('\n')
	sb.WriteString(pal.sectionHdr.Render("Selected Scene Sheet: " + sel.Scene.ID))
	sb.WriteByte('\n')
	sb.WriteString(pal.muted.Render(fmt.Sprintf(
		"  POV: %s | Polarity: %s | Goal: %s | Conflict: %s | Turn: %s",
		nonEmpty(sel.Sheet.POV, "-"), nonEmpty(string(sel.Sheet.Polarity), "-"),
		nonEmpty(sel.Sheet.Goal, "-"), nonEmpty(sel.Sheet.Conflict, "-"), nonEmpty(sel.Sheet.Turn, "-"),
	)))
	return sb.String()
}

func renderStats(pal studioPalette, snap *DataSnapshot, _ int) string {
	if snap == nil {
		return pal.muted.Render("No stats available.")
	}
	snap.EnsureStats()
	var sb strings.Builder
	sb.WriteString(pal.sectionHdr.Render("Manuscript Telemetry & Attribution"))
	sb.WriteByte('\n')

	if snap.Stats != nil {
		r := snap.Stats.Readability
		sm := snap.Stats.Stylometrics
		sb.WriteString(pal.prose.Render(fmt.Sprintf(
			"  Total Words: %d across %d chapters / %d scenes (~%.1f min read)",
			r.Words, snap.Stats.ChapterCount, snap.Stats.SceneCount, r.ReadingTimeMinutes,
		)))
		sb.WriteByte('\n')
		sb.WriteString(pal.muted.Render(fmt.Sprintf(
			"  Readability: FK Grade %.1f | Reading Ease %.1f | ARI %.1f | Coleman-Liau %.1f",
			r.FleschKincaidGrade, r.FleschReadingEase, r.ARI, r.ColemanLiau,
		)))
		sb.WriteByte('\n')
		sb.WriteString(pal.muted.Render(fmt.Sprintf(
			"  Style: Avg Sent %.1fw (SD %.1f, Burst %.2f) | Dialogue %.1f%% | MATTR-100 %.3f",
			sm.SentenceLength.Avg, sm.SentenceLength.StdDev, sm.SentenceLength.Burstiness,
			sm.DialogueRatioPct, sm.MATTR100,
		)))
		sb.WriteByte('\n')
	}

	if snap.Attribution != nil {
		ov := snap.Attribution.Overall
		sb.WriteByte('\n')
		sb.WriteString(pal.sectionHdr.Render("2D Attribution (Author × Mode):"))
		sb.WriteByte('\n')
		sb.WriteString(pal.prose.Render(fmt.Sprintf(
			"  Overall: Human=%dw | Edited-AI=%dw | AI=%dw (AI share: %.1f%%)",
			ov.HumanWords, ov.HumanEditedAIWords, ov.AIWords, ov.AISharePct,
		)))
		sb.WriteByte('\n')
		if len(ov.ByAuthor) > 0 {
			tbl := table.New().
				Border(lipgloss.RoundedBorder()).
				BorderStyle(pal.muted).
				Headers("Author", "Human", "Edited-AI", "AI", "Share").
				StyleFunc(func(row, _ int) lipgloss.Style {
					if row == table.HeaderRow {
						return pal.sectionHdr.Padding(0, 1)
					}
					return pal.muted.Padding(0, 1)
				})
			for _, am := range ov.ByAuthor {
				tbl.Row(
					am.Author,
					fmt.Sprintf("%dw", am.HumanWords),
					fmt.Sprintf("%dw", am.HumanEditedAIWords),
					fmt.Sprintf("%dw", am.AIWords),
					fmt.Sprintf("%.1f%%", am.SharePct),
				)
			}
			sb.WriteString(tbl.Render())
			sb.WriteByte('\n')
		}
	}

	effSync := snap.Project.EffectiveSyncConfig()
	if effSync.Transport != "" {
		sb.WriteByte('\n')
		sb.WriteString(pal.muted.Render(fmt.Sprintf(
			"  Sync: transport=%s conflicts=%d",
			effSync.Transport, snap.OpenSyncConflicts,
		)))
	}
	return strings.TrimRight(sb.String(), "\n")
}

func renderSearch(pal studioPalette, snap *DataSnapshot, st ViewState, innerHeight int) string {
	var sb strings.Builder
	hdr := fmt.Sprintf("Local Search (query: %q — press / to type, Enter to jump)", st.SearchQuery)
	sb.WriteString(pal.sectionHdr.Render(hdr))
	sb.WriteByte('\n')
	hits := snap.SearchLocal(st.SearchQuery)
	if len(hits) == 0 {
		sb.WriteString(pal.muted.Render("  No matching passages or Story Bible notes."))
		return sb.String()
	}
	listLimit := max(minListRows, min(maxSearchResultShown, innerHeight-searchChromeLines))
	cursor := clampIndex(st.SearchIdx, len(hits))
	start, end := windowRange(cursor, len(hits), listLimit)
	for i := start; i < end; i++ {
		h := hits[i]
		line := fmt.Sprintf("  %s — %s", h.Title, h.Snippet)
		if i == cursor {
			sb.WriteString(pal.selectedRow.Render("▶ " + strings.TrimSpace(line)))
		} else {
			sb.WriteString(pal.muted.Render(line))
		}
		sb.WriteByte('\n')
	}
	return strings.TrimRight(sb.String(), "\n")
}

func windowRange(cursor, total, limit int) (int, int) {
	if total <= limit {
		return 0, total
	}
	start := max(0, cursor-limit/2)
	if start+limit > total {
		start = total - limit
	}
	return start, min(total, start+limit)
}

func clampIndex(idx, n int) int {
	if n <= 0 || idx < 0 {
		return 0
	}
	if idx >= n {
		return n - 1
	}
	return idx
}

func clampRange(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func nonEmpty(v, fallback string) string {
	if strings.TrimSpace(v) == "" {
		return fallback
	}
	return v
}
