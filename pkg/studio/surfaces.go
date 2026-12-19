package studio

import (
	"fmt"
	"math"
	"slices"
	"strings"

	lipgloss "charm.land/lipgloss/v2"

	"github.com/darkliquid/novel/pkg/core"
	"github.com/darkliquid/novel/pkg/snapshot"
	"github.com/darkliquid/novel/pkg/stats"
)

const (
	spineSplitMinWidth    = 108
	spineWidthPct         = 22
	spineMinWidth         = 24
	spineMaxWidth         = 38
	splitViewMinWidth     = 90
	pctHundred            = 100
	bibleListPct          = 28
	bibleListMinWidth     = 26
	bibleListMaxWidth     = 46
	outlineListPct        = 40
	outlineListMinWidth   = 32
	outlineListMaxWidth   = 66
	outlineTitleReserve   = 26
	outlineTitleMin       = 10
	outlineTitleMax       = 40
	searchListPct         = 35
	searchListMinWidth    = 30
	searchListMaxWidth    = 56
	wideEditorRefMinWidth = 112
	editorRefPct          = 75
	editorRefMinWidth     = 28
	editorRefMaxWidth     = 48
	minEditorContextLines = 18
	corkboardMinWidth     = 96
	corkboardCols         = 3
	corkboardCardMaxLines = 3
	corkboardMaxPerAct    = 5
	sparklineWidth        = 16
	minQuadBarWidth       = 8
	maxQuadBarWidth       = 48
	pacingChapterLimit    = 10
	avgWordsPerMinRead    = 250.0
	targetWordsPerChap    = 4000
	readingEaseDivisor    = 100.0
	readingEaseBaseWidth  = 16
	readingBarPad         = 26
	povColTruncWidth      = 7
	pacingBarPad          = 24
	attrAuthorColWidth    = 13
	actTwoID              = 2
	actTwoLabel           = "Act II"
	actThreeLabel         = "Act III"
	searchKindNote        = "note"
	statsMinRowHeight     = 8
	statsTimestampRunes   = 16
	statsDeltaChapPad     = 38
	statsSnapBarMin       = 6
	statsSnapBarMax       = 24
	statsSnapLineReserve  = 42
	sparkStepsCount       = 8
	floatEps              = 0.005
	precOne               = 1
	precTwo               = 2
	precThree             = 3
	treeTrunkOffset       = 3
)

type statsChapAgg struct {
	num           int
	title         string
	firstSceneIdx int
	words         int
	tags          int
}

func wideSurfaceWidth(termWidth, colWidth int, customSet bool) int {
	if termWidth <= 0 {
		termWidth = defaultWidth
	}
	avail := max(minProseWidth, termWidth-colMarginPad)
	if colWidth == ColWidthFull {
		return avail
	}
	if customSet && colWidth > 0 {
		return clampRange(colWidth, minProseWidth, avail)
	}
	return avail
}

func resolveSpineWidth(termWidth int) int {
	return clampRange(termWidth*spineWidthPct/pctHundred, spineMinWidth, spineMaxWidth)
}

func resolveEditorRefWidth(termWidth, colWidth int) int {
	spare := max(0, termWidth-colWidth-colMarginPad)
	return clampRange(spare*editorRefPct/pctHundred, editorRefMinWidth, editorRefMaxWidth)
}

func resolveBibleListWidth(spanW int) int {
	return clampRange(spanW*bibleListPct/pctHundred, bibleListMinWidth, bibleListMaxWidth)
}

func resolveOutlineListWidth(spanW int) int {
	return clampRange(spanW*outlineListPct/pctHundred, outlineListMinWidth, outlineListMaxWidth)
}

func resolveSearchListWidth(spanW int) int {
	return clampRange(spanW*searchListPct/pctHundred, searchListMinWidth, searchListMaxWidth)
}

func renderCanvasGap(_ studioPalette, height, gapWidth int) string {
	if height <= 0 {
		return ""
	}
	row := strings.Repeat(" ", gapWidth)
	rows := make([]string, height)
	for i := range rows {
		rows[i] = row
	}
	return strings.Join(rows, "\n")
}

func joinHorizontalPanels(pal studioPalette, panels ...string) string {
	if len(panels) == 0 {
		return ""
	}
	if len(panels) == 1 {
		return panels[0]
	}
	maxH := 1
	for _, p := range panels {
		if h := countLines(p); h > maxH {
			maxH = h
		}
	}
	gap := renderCanvasGap(pal, maxH, proseGutterWidth)
	args := make([]string, 0, len(panels)*bibleColSplitDivisor-1)
	for i, p := range panels {
		if i > 0 {
			args = append(args, gap)
		}
		args = append(args, p)
	}
	return lipgloss.JoinHorizontal(lipgloss.Top, args...)
}

func surfacePanelBox(bgHex string, width, padX, padY, height int, content string) string {
	return paintSurfaceBox(content, bgHex, width, height, padY, padX)
}

func renderManuscriptSpine(
	pal studioPalette,
	snap *DataSnapshot,
	st ViewState,
	sIdx, spineW, targetH int,
) string {
	sv := snap.Scenes[sIdx]
	innerW := spineW - colMarginPad
	hideHint := "  [T:hide]"
	if isModalPreset(st) {
		hideHint = "  [Space l s:hide]"
	}
	lines := []string{
		pal.cursorBar.Render("SPINE") + pal.muted.Render(hideHint),
		"",
	}
	curChap := sv.ChapterNum
	seenChap := make(map[int]bool)
	var chapRows []int
	for _, item := range snap.Scenes {
		if !seenChap[item.ChapterNum] {
			seenChap[item.ChapterNum] = true
			chapRows = append(chapRows, item.ChapterNum)
		}
	}
	start, end := windowRange(max(0, slices.Index(chapRows, curChap)), len(chapRows), maxListItems)
	var listRows []string
	selIdx := -1
	contentW := innerW - scrollbarGutter
	for _, cNum := range chapRows[start:end] {
		if cNum != curChap {
			listRows = append(listRows, pal.muted.Render(truncateRunes(fmt.Sprintf("▸ Ch %d", cNum), contentW)))
			continue
		}
		listRows = append(
			listRows,
			pal.sectionHdr.Render(truncateRunes(fmt.Sprintf("▾ Ch %d: %s", cNum, sv.ChapterTitle), contentW)),
		)
		for i, sc := range snap.Scenes {
			if sc.ChapterNum != curChap {
				continue
			}
			lbl := truncateRunes(
				fmt.Sprintf("%d.%d %s", sc.ChapterNum, sc.Scene.SceneInChap, nonEmpty(sc.Scene.Title, sc.Scene.ID)),
				contentW-proseGutterWidth,
			)
			if i == sIdx {
				selIdx = len(listRows)
				listRows = append(listRows, pal.selectedRow.Render("▌ "+lbl))
			} else {
				listRows = append(listRows, pal.muted.Render("  "+lbl))
			}
		}
	}
	curChapPos := max(0, slices.Index(chapRows, curChap))
	lines = append(lines, attachListScrollbar(pal, listRows, innerW, max(len(chapRows), len(listRows)),
		start, curChapPos, selIdx)...)

	ents := snap.EntitiesInParagraph(sIdx, st.ParaIdx)
	if len(ents) > 0 {
		lines = append(lines, "", pal.cursorBar.Render("ACTIVE ENTITIES"))
		for _, e := range ents[:min(bibleMentionsPreviewMax, len(ents))] {
			lines = append(lines, pal.muted.Render(truncateRunes("• "+e.Title, innerW)))
		}
	}
	return surfacePanelBox(pal.colors.BgPanel, spineW, proseGutterWidth, 1, targetH, strings.Join(lines, "\n"))
}

func renderContextualManuscriptEditor(
	pal studioPalette,
	snap *DataSnapshot,
	sv SceneViewData,
	st ViewState,
	width, colWidth, innerHeight int,
) string {
	headerStr, headerLines := renderManuscriptHeader(pal, sv, st, colWidth)
	bodyH := max(minInnerHeight, innerHeight-headerLines-1)

	useRefPane := width >= wideEditorRefMinWidth
	editorColW := colWidth
	refW := resolveEditorRefWidth(width, colWidth)
	if useRefPane {
		editorColW = clampRange(width-refW-colMarginPad, minProseWidth, colWidth)
	}

	var contextParts []string
	pIdx := clampIndex(st.ParaIdx, len(sv.Scene.Paragraphs))
	if st.EditMode == EditParagraph && innerHeight >= minEditorContextLines && len(sv.Scene.Paragraphs) > 0 {
		if pIdx > 0 {
			prevTxt := truncateRunes(sv.Scene.Paragraphs[pIdx-1].PlainText, editorColW*bibleColSplitDivisor)
			contextParts = append(
				contextParts,
				pal.muted.Width(editorColW).Render(fmt.Sprintf("  %d  %s", pIdx, prevTxt)),
			)
		}
	}

	edH := max(minInnerHeight, bodyH-len(contextParts)*bibleColSplitDivisor)
	if st.EditMode == EditParagraph && innerHeight >= minEditorContextLines && pIdx+1 < len(sv.Scene.Paragraphs) {
		edH = max(minInnerHeight, edH-bibleColSplitDivisor-1)
	}
	edCard := renderEditorCard(pal, st, editorColW, edH)

	var leftLines []string
	if len(contextParts) > 0 {
		leftLines = append(leftLines, contextParts...)
	}
	leftLines = append(leftLines, edCard)
	if st.EditMode == EditParagraph && innerHeight >= minEditorContextLines && pIdx+1 < len(sv.Scene.Paragraphs) {
		nextTxt := truncateRunes(sv.Scene.Paragraphs[pIdx+1].PlainText, editorColW*bibleColSplitDivisor)
		leftLines = append(
			leftLines,
			pal.muted.Width(editorColW).Render(fmt.Sprintf("  %d  %s", pIdx+actTwoID, nextTxt)),
		)
	}
	leftBlock := strings.Join(leftLines, "\n")

	var mainContent string
	if useRefPane {
		refPanel := renderEditorReferencePanel(pal, snap, sv, st, refW, max(countLines(leftBlock), bodyH))
		mainContent = centerColumnBlock(
			joinHorizontalPanels(pal, leftBlock, refPanel),
			editorColW+proseGutterWidth+refW,
			width,
		)
	} else {
		mainContent = centerColumnBlock(leftBlock, editorColW, width)
	}

	return centerColumnBlock(strings.TrimRight(headerStr, "\n"), colWidth, width) + "\n" + mainContent
}

func renderEditorReferencePanel(
	pal studioPalette,
	snap *DataSnapshot,
	sv SceneViewData,
	st ViewState,
	refW, targetH int,
) string {
	pIdx := clampIndex(st.ParaIdx, len(sv.Scene.Paragraphs))
	innerW := refW - colMarginPad
	lines := []string{
		pal.sectionHdr.Render("REVISION REFERENCE"),
		"",
		pal.cursorBar.Render("▌ REVIEW TAGS"),
	}
	tags := ParagraphReviewTags(sv, pIdx)
	if len(tags) == 0 {
		lines = append(lines, pal.muted.Render("  none on paragraph"))
	} else {
		for _, t := range tags {
			lines = append(lines, "  "+renderReviewTagPill(pal, t))
		}
	}

	var plain string
	if pIdx < len(sv.Scene.Paragraphs) {
		plain = sv.Scene.Paragraphs[pIdx].PlainText
	}
	lines = append(lines, "", pal.cursorBar.Render("▌ COMMENTS"))
	cmts := commentsForPara(sv.Comments, pIdx, plain)
	if len(cmts) == 0 {
		lines = append(lines, pal.muted.Render("  none on paragraph"))
	} else {
		for _, c := range cmts[:min(corkboardCardMaxLines, len(cmts))] {
			txt, style := commentLineTextAndStyle(pal, c)
			lines = append(lines, style.Width(innerW).Render(txt))
		}
	}

	lines = append(lines, "", pal.cursorBar.Render("▌ SCENE SHEET"))
	lines = append(lines,
		pal.muted.Render(truncateRunes("  POV:  "+nonEmpty(sv.Sheet.POV, "-"), innerW)),
		pal.muted.Render(truncateRunes("  Goal: "+nonEmpty(sv.Sheet.Goal, "-"), innerW)),
		pal.muted.Render(truncateRunes("  Turn: "+nonEmpty(sv.Sheet.Turn, "-"), innerW)),
	)

	ents := snap.EntitiesInParagraph(clampIndex(st.SceneIdx, len(snap.Scenes)), pIdx)
	if len(ents) > 0 {
		lines = append(lines, "", pal.cursorBar.Render("▌ ENTITIES DETECTED"))
		for _, e := range ents[:min(corkboardCardMaxLines, len(ents))] {
			lines = append(lines, pal.muted.Render(truncateRunes("  • "+e.Title, innerW)))
		}
	}
	return surfacePanelBox(pal.colors.BgPanel, refW, proseGutterWidth, 1, targetH, strings.Join(lines, "\n"))
}

func resolveBibleViewportMetrics(
	pal studioPalette,
	snap *DataSnapshot,
	st ViewState,
	filtered []int,
	width, colWidth, innerHeight int,
) (core.Note, bool, int, int) {
	if snap == nil || len(snap.Notes) == 0 {
		return core.Note{}, false, colWidth, innerHeight
	}
	spanW := wideSurfaceWidth(width, colWidth, st.CustomWidthSet)
	if spanW >= splitViewMinWidth {
		if len(filtered) == 0 {
			return core.Note{}, false, colWidth, innerHeight
		}
		nIdx := clampIndex(st.NoteIdx, len(snap.Notes))
		if !slices.Contains(filtered, nIdx) {
			nIdx = filtered[0]
		}
		listW := resolveBibleListWidth(spanW)
		detailW := max(minProseWidth, spanW-listW-proseGutterWidth)
		maxCardLines := max(minBibleViewportLines, innerHeight-cardBorderLines)
		return snap.Notes[nIdx], true, detailW + proseGutterWidth, maxCardLines
	}
	selectorBlock, activeNote, hasActive := renderBibleSelector(pal, snap, st, filtered)
	if !hasActive {
		return core.Note{}, false, spanW, innerHeight
	}
	maxCardLines := max(minBibleViewportLines, innerHeight-countLines(selectorBlock)-cardBorderLines)
	return activeNote, true, spanW, maxCardLines
}

func resolveBibleDossierDragRect(
	pal studioPalette,
	snap *DataSnapshot,
	st ViewState,
	width, colWidth, innerHeight, bodyY int,
) (canvasSurfaceRect, bool) {
	if snap == nil || len(snap.Notes) == 0 || st.EditMode == EditBibleNote {
		return canvasSurfaceRect{}, false
	}
	filtered := snap.FilterNoteIndices(st.BibleFilter)
	if len(filtered) == 0 {
		return canvasSurfaceRect{}, false
	}
	activeNote, hasActive, vpColW, maxCardLines := resolveBibleViewportMetrics(
		pal, snap, st, filtered, width, colWidth, innerHeight,
	)
	if !hasActive {
		return canvasSurfaceRect{}, false
	}
	spanW := wideSurfaceWidth(width, colWidth, st.CustomWidthSet)
	outerLeftPad := centerBlockLeftPad(width, spanW)
	var rectX, rectY int
	if spanW >= splitViewMinWidth {
		listW := resolveBibleListWidth(spanW)
		rectX = outerLeftPad + listW + proseGutterWidth + proseGutterWidth
		rectY = bodyY + panelPadTopRows
	} else {
		selectorBlock, _, _ := renderBibleSelector(pal, snap, st, filtered)
		rectX = outerLeftPad + proseGutterWidth
		rectY = bodyY + countLines(selectorBlock) + panelPadTopRows
	}
	vp, totalLines, availLines := buildBibleViewport(pal, snap, st, activeNote, vpColW, maxCardLines)
	contentW := vp.Width()
	formLines := buildBibleFormLines(pal, snap, st, activeNote, contentW)
	plainLines, paraBreaks := buildCanvasPlainLines(formLines, 0, contentW)
	return canvasSurfaceRect{
		surface:    canvasSurfaceBible,
		x:          rectX,
		y:          rectY,
		w:          contentW,
		h:          availLines,
		scrollOff:  vp.YOffset(),
		totalLines: totalLines,
		plainLines: plainLines,
		paraBreaks: paraBreaks,
	}, true
}

func renderBibleView(
	pal studioPalette,
	snap *DataSnapshot,
	st ViewState,
	width, colWidth, innerHeight int,
) string {
	spanW := wideSurfaceWidth(width, colWidth, st.CustomWidthSet)
	if st.EditMode == EditBibleNote {
		return centerColumnBlock(renderEditorCard(pal, st, spanW, innerHeight), spanW, width)
	}
	if spanW < splitViewMinWidth {
		return centerColumnBlock(renderBible(pal, snap, st, spanW, innerHeight), spanW, width)
	}
	if snap == nil || len(snap.Notes) == 0 {
		return centerColumnBlock(
			pal.muted.Render(emptyBiblePrompt(st)),
			spanW,
			width,
		)
	}
	filtered := snap.FilterNoteIndices(st.BibleFilter)
	listW := resolveBibleListWidth(spanW)
	detailW := max(minProseWidth, spanW-listW-proseGutterWidth)

	left := renderBibleDirectoryPanel(pal, snap, st, filtered, listW, innerHeight)
	activeNote, hasActive, vpColW, maxCardLines := resolveBibleViewportMetrics(
		pal, snap, st, filtered, width, colWidth, innerHeight,
	)
	var right string
	if !hasActive {
		right = surfacePanelBox(
			pal.colors.BgDetail, detailW, proseGutterWidth, 1, innerHeight,
			pal.muted.Render(noBibleMatchPrompt(st)),
		)
	} else {
		vp, totalLines, availLines := buildBibleViewport(pal, snap, st, activeNote, vpColW, maxCardLines)
		var content strings.Builder
		content.WriteString(attachViewportScrollbar(
			pal, vp.View(), vp.Width()+scrollbarGutter, totalLines, vp.YOffset(), availLines, 0, 1,
		))
		if totalLines > maxCardLines {
			pct := math.Round(vp.ScrollPercent() * pctFactor)
			content.WriteByte('\n')
			content.WriteString(pal.muted.Render(fmt.Sprintf(
				"lines %d-%d of %d (%.0f%%)  •  C-j/C-k or PgUp/PgDn to scroll",
				vp.YOffset()+1, min(totalLines, vp.YOffset()+availLines), totalLines, pct,
			)))
		}
		right = surfacePanelBox(pal.colors.BgDetail, detailW, proseGutterWidth, 1, innerHeight, content.String())
	}
	return centerColumnBlock(joinHorizontalPanels(pal, left, right), spanW, width)
}

func renderBibleDirectoryPanel(
	pal studioPalette,
	snap *DataSnapshot,
	st ViewState,
	filtered []int,
	panelW, targetH int,
) string {
	innerW := panelW - colMarginPad
	hdr := fmt.Sprintf("STORY BIBLE (%d/%d)", len(filtered), len(snap.Notes))
	lines := []string{pal.cursorBar.Render(hdr)}
	if q := strings.TrimSpace(st.BibleFilter); q != "" {
		lines = append(lines, pal.selectedRow.Render(truncateRunes("filter: "+q, innerW)))
	} else {
		dirHint := "/ F:filter • S:new • E:edit"
		if isModalPreset(st) {
			dirHint = "/:filter • Space n n:new • i:edit"
		}
		lines = append(lines, pal.muted.Render(truncateRunes(dirHint, innerW)))
	}
	lines = append(lines, "")

	if len(filtered) == 0 {
		lines = append(lines, pal.muted.Render("(no matches)"))
		return surfacePanelBox(pal.colors.BgPanel, panelW, proseGutterWidth, 1, targetH, strings.Join(lines, "\n"))
	}
	nIdx := clampIndex(st.NoteIdx, len(snap.Notes))
	filteredPos := slices.Index(filtered, nIdx)
	if filteredPos < 0 {
		filteredPos = 0
		nIdx = filtered[0]
	}
	listRows := max(minListRows, targetH-len(lines)-proseGutterWidth-1)
	start, end := windowRange(filteredPos, len(filtered), listRows)
	rows := make([]string, 0, end-start)
	selRowIdx := -1
	contentW := innerW - scrollbarGutter
	for i := start; i < end; i++ {
		pos := filtered[i]
		item := snap.Notes[pos]
		dot := " "
		if item.InjectInContext {
			dot = "●"
		}
		mentions := strings.TrimSpace(item.Fields["mentions"])
		suffix := string(item.Type)
		if mentions != "" {
			suffix = mentions + "x"
		}
		rowText := truncateRunes(fmt.Sprintf("%s %s (%s)", dot, item.Title, suffix), contentW-proseGutterWidth)
		if pos == nIdx {
			selRowIdx = len(rows)
			rows = append(rows, pal.selectedRow.Render("▌ "+rowText))
		} else {
			rows = append(rows, pal.muted.Render("  "+rowText))
		}
	}
	lines = append(lines, attachListScrollbar(pal, rows, innerW, len(filtered), start, filteredPos, selRowIdx)...)
	return surfacePanelBox(pal.colors.BgPanel, panelW, proseGutterWidth, 1, targetH, strings.Join(lines, "\n"))
}

func renderEntityPresenceBar(pal studioPalette, snap *DataSnapshot, noteID string) string {
	if snap == nil || len(snap.Scenes) == 0 {
		return ""
	}
	backlinks := snap.NoteBacklinks[noteID]
	if len(backlinks) == 0 {
		return ""
	}
	present := make([]bool, sparklineWidth)
	total := len(snap.Scenes)
	for sIdx := range snap.Scenes {
		for _, e := range snap.EntitiesInScene(sIdx) {
			if e.ID == noteID {
				bucket := clampIndex(sIdx*sparklineWidth/max(1, total), sparklineWidth)
				present[bucket] = true
				break
			}
		}
	}
	var bar strings.Builder
	for _, hit := range present {
		if hit {
			bar.WriteString(pal.progFill.Render("█"))
		} else {
			bar.WriteString(pal.progEmpty.Render("░"))
		}
	}
	return pal.muted.Render("Presence: Ch 1 ") + bar.String() +
		pal.muted.Render(fmt.Sprintf(" Ch %d (%d/%d scenes)", max(1, snap.ChapterCount), len(backlinks), total))
}

func buildBibleRelTreeLines(pal studioPalette, snap *DataSnapshot, st ViewState, n core.Note, width int) []string {
	links := snap.LinkedEntitiesForNote(n.ID)
	if len(links) == 0 {
		return []string{"", pal.muted.Render("Relationships: none linked")}
	}
	selLink := clampIndex(st.BibleLinkIdx, len(links))
	if !st.BibleLinksExpanded {
		cur := links[selLink]
		hdr := fmt.Sprintf("▸ Relationships: %d (%s) — x expand • [ ] step", len(links), summarizeLinkCounts(links))
		jumpHint := "↵/i jump"
		if isModalPreset(st) {
			jumpHint = "↵ jump"
		}
		treePreview := fmt.Sprintf("  %s ──▶ ▶ [%s] %s %s (%s: %s)  •  %s",
			n.Title, cur.Type, cur.Direction, cur.Title, cur.Category, cur.Label, jumpHint)
		return []string{"", pal.sectionHdr.Render(hdr), pal.selectedRow.Render(treePreview)}
	}
	backHint := "B back"
	if isModalPreset(st) {
		backHint = "Bksp back"
	}
	lines := []string{
		"",
		pal.sectionHdr.Render(fmt.Sprintf(
			"▾ Relationships: %d (%d/%d) — x collapse • [ ] step • ↵ jump • %s",
			len(links), selLink+1, len(links), backHint,
		)),
	}
	start, end := windowRange(selLink, len(links), min(bibleLinksWindowSize, len(links)))
	prefixPad := strings.Repeat(" ", lipgloss.Width(n.Title)+treeTrunkOffset)
	rows := make([]string, 0, end-start)
	selRowIdx := -1
	for i := start; i < end; i++ {
		ln := links[i]
		var branch string
		switch {
		case end-start == 1:
			branch = n.Title + " ─────"
		case i == start:
			branch = n.Title + " ──┬──"
		case i == end-1:
			branch = prefixPad + "╰──"
		default:
			branch = prefixPad + "├──"
		}
		cursorMark := "  "
		if i == selLink {
			cursorMark = "▶ "
		}
		row := fmt.Sprintf(
			"  %s %s[%s] %s %s (%s: %s)",
			branch, cursorMark, ln.Type, ln.Direction, ln.Title, ln.Category, ln.Label,
		)
		if i == selLink {
			selRowIdx = len(rows)
			rows = append(rows, pal.selectedRow.Render(row))
		} else {
			rows = append(rows, pal.muted.Render(row))
		}
	}
	lines = append(lines, attachListScrollbar(pal, rows, width, len(links), start, selLink, selRowIdx)...)
	return lines
}

func summarizeLinkCounts(links []LinkedEntity) string {
	counts := make(map[string]int)
	for _, ln := range links {
		k := string(ln.Type)
		if k == "" {
			k = "entity"
		}
		counts[k]++
	}
	keys := make([]string, 0, len(counts))
	for k := range counts {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, fmt.Sprintf("%d %s", counts[k], k))
	}
	return strings.Join(parts, ", ")
}

func renderOutlineView(pal studioPalette, snap *DataSnapshot, st ViewState, width, colWidth, innerHeight int) string {
	spanW := wideSurfaceWidth(width, colWidth, st.CustomWidthSet)
	if snap == nil || len(snap.Scenes) == 0 {
		return centerColumnBlock(pal.muted.Render("No scenes available to outline."), spanW, width)
	}
	if st.EditMode == EditSceneSheet {
		return centerColumnBlock(renderEditorCard(pal, st, spanW, innerHeight), spanW, width)
	}
	if st.OutlineCorkboard {
		return centerColumnBlock(renderOutlineCorkboard(pal, snap, st, spanW, innerHeight), spanW, width)
	}
	if spanW >= splitViewMinWidth {
		return centerColumnBlock(renderOutlineSplit(pal, snap, st, spanW, innerHeight), spanW, width)
	}
	return centerColumnBlock(renderOutlineStacked(pal, snap, st, spanW, innerHeight), spanW, width)
}

func renderOutlineSplit(pal studioPalette, snap *DataSnapshot, st ViewState, totalW, innerHeight int) string {
	listW := resolveOutlineListWidth(totalW)
	detailW := max(minProseWidth, totalW-listW-proseGutterWidth)
	innerListW := listW - colMarginPad
	titleColW := clampRange(innerListW-outlineTitleReserve, outlineTitleMin, outlineTitleMax)

	hdr := "Outline & Scene Sheets"
	if snap.Outline != nil {
		hdr = fmt.Sprintf("Outline: %s (%s)", snap.Outline.Name, snap.Outline.Framework)
	}
	outlineHint := "m:corkboard • E:edit sheet • ↵:read"
	if isModalPreset(st) {
		outlineHint = "m:corkboard • i:edit sheet • ↵:read"
	}
	leftLines := []string{
		pal.sectionHdr.Render(truncateRunes(hdr, innerListW)),
		pal.muted.Render(outlineHint),
		"",
	}
	listLimit := max(minListRows, innerHeight-len(leftLines)-proseGutterWidth)
	cursor := clampIndex(st.OutlineIdx, len(snap.Scenes))
	start, end := windowRange(cursor, len(snap.Scenes), listLimit)
	rows := make([]string, 0, end-start)
	selRowIdx := -1
	contentW := innerListW - scrollbarGutter
	for i := start; i < end; i++ {
		sv := snap.Scenes[i]
		pol := nonEmpty(string(sv.Sheet.Polarity), "-")
		titleMaxW := max(outlineTitleMin, titleColW-scrollbarGutter)
		titleCell := truncateRunes(nonEmpty(sv.Scene.Title, sv.Scene.ID), titleMaxW)
		if pad := titleMaxW - lipgloss.Width(titleCell); pad > 0 {
			titleCell += strings.Repeat(" ", pad)
		}
		lbl := truncateRunes(fmt.Sprintf(
			"%d.%d %s %-7s %4dw %s",
			sv.ChapterNum,
			sv.Scene.SceneInChap,
			titleCell,
			truncateRunes(nonEmpty(sv.Sheet.POV, "-"), povColTruncWidth),
			sv.Scene.WordCount,
			pol,
		), contentW-proseGutterWidth)
		if i == cursor {
			selRowIdx = len(rows)
			rows = append(rows, pal.selectedRow.Render("▌ "+lbl))
		} else {
			rows = append(rows, pal.prose.Render("  "+lbl))
		}
	}
	leftLines = append(
		leftLines,
		attachListScrollbar(pal, rows, innerListW, len(snap.Scenes), start, cursor, selRowIdx)...,
	)

	sel := snap.Scenes[cursor]
	leftPanel := surfacePanelBox(
		pal.colors.BgPanel, listW, proseGutterWidth, 1, innerHeight, strings.Join(leftLines, "\n"),
	)
	rightPanel := renderSceneSheetDossierPanel(pal, sel, snap.AssetsForTarget(sel.Scene.ID), detailW, innerHeight)
	return joinHorizontalPanels(pal, leftPanel, rightPanel)
}

func renderSceneSheetDossierPanel(
	pal studioPalette,
	sv SceneViewData,
	sceneAssets []core.AssetMeta,
	width, targetH int,
) string {
	innerW := width - colMarginPad
	counts := sceneReviewTagCounts(sv)
	lines := []string{
		pal.sectionHdr.Render(truncateRunes("Selected Scene Sheet: "+sv.Scene.ID, innerW)),
		pal.muted.Render(truncateRunes(fmt.Sprintf(
			"Ch %d.%d (%s)  •  %dw  •  [%s]",
			sv.ChapterNum,
			sv.Scene.SceneInChap,
			sv.ActName,
			sv.Scene.WordCount,
			nonEmpty(string(sv.Sheet.Status), "draft"),
		), innerW)),
		"",
		pal.cursorBar.Render("DRAMATURGY"),
		pal.prose.Render(truncateRunes("  Title:    "+nonEmpty(sv.Scene.Title, sv.Scene.ID), innerW)),
		pal.prose.Render(truncateRunes("  Beat:     beat="+nonEmpty(sv.BeatID, "unplaced"), innerW)),
		pal.prose.Render(truncateRunes(fmt.Sprintf("  POV:      %s   |   Polarity: %s",
			nonEmpty(sv.Sheet.POV, "-"), nonEmpty(string(sv.Sheet.Polarity), "-")), innerW)),
		pal.muted.Render(truncateRunes("  Goal:     "+nonEmpty(sv.Sheet.Goal, "-"), innerW)),
		pal.muted.Render(truncateRunes("  Conflict: "+nonEmpty(sv.Sheet.Conflict, "-"), innerW)),
		pal.muted.Render(truncateRunes("  Turn:     "+nonEmpty(sv.Sheet.Turn, "-"), innerW)),
		pal.muted.Render(truncateRunes("  Change:   "+nonEmpty(sv.Sheet.Change, "-"), innerW)),
		"",
		pal.cursorBar.Render("REVIEW & NOTES"),
		pal.muted.Render(fmt.Sprintf(
			"  Tags:     SLOW=%d  CONFUSING=%d  CLUNKY=%d",
			counts[core.ReviewTagSlow],
			counts[core.ReviewTagConfusing],
			counts[core.ReviewTagClunky],
		)),
		pal.muted.Render(fmt.Sprintf("  Comments: %d", len(sv.Comments))),
	}
	if syn := strings.TrimSpace(sv.Sheet.Synopsis); syn != "" {
		lines = append(lines, "", pal.cursorBar.Render("SYNOPSIS"), pal.muted.Width(innerW).Render(syn))
	}
	if len(sceneAssets) > 0 {
		lines = append(lines, "", pal.cursorBar.Render(fmt.Sprintf("ASSETS (%d)", len(sceneAssets))))
		for _, a := range sceneAssets {
			slot := "[" + nonEmpty(string(a.Slot), "asset") + "]"
			name := nonEmpty(a.FileName, a.ID)
			lines = append(lines, pal.prose.Render(truncateRunes("  • "+slot+" "+name, innerW)))
		}
	}
	return surfacePanelBox(pal.colors.BgDetail, width, proseGutterWidth, 1, targetH, strings.Join(lines, "\n"))
}

func renderOutlineCorkboard(pal studioPalette, snap *DataSnapshot, st ViewState, totalW, innerHeight int) string {
	if totalW < corkboardMinWidth {
		return renderOutlineSplit(pal, snap, st, totalW, innerHeight)
	}
	gapsTotal := proseGutterWidth * (corkboardCols - 1)
	colW := (totalW - gapsTotal) / corkboardCols
	cursor := clampIndex(st.OutlineIdx, len(snap.Scenes))
	buckets := [][]int{{}, {}, {}}
	for i, sv := range snap.Scenes {
		switch sv.ActName {
		case actTwoLabel:
			buckets[1] = append(buckets[1], i)
		case actThreeLabel:
			buckets[actTwoID] = append(buckets[actTwoID], i)
		default:
			buckets[0] = append(buckets[0], i)
		}
	}
	actTitles := []string{"ACT I · SETUP", "ACT II · ESCALATION", "ACT III · CLIMAX"}
	cols := make([]string, corkboardCols)
	for aIdx, sceneIndices := range buckets {
		cols[aIdx] = renderCorkboardActColumn(pal, snap, cursor, actTitles[aIdx], sceneIndices, colW, innerHeight)
	}
	return joinHorizontalPanels(pal, cols...)
}

func renderCorkboardActColumn(
	pal studioPalette,
	snap *DataSnapshot,
	cursor int,
	title string,
	sceneIndices []int,
	colW, targetH int,
) string {
	innerW := colW - colMarginPad
	lines := []string{
		pal.cursorBar.Render(fmt.Sprintf("%s (%d sc)", title, len(sceneIndices))),
		"",
	}
	posInBucket := max(0, slices.Index(sceneIndices, cursor))
	start, end := windowRange(posInBucket, len(sceneIndices), corkboardMaxPerAct)
	cardW := max(minProseWidth/bibleColSplitDivisor, innerW-scrollbarGutter)
	var cardLinesOut []string
	for _, scIdx := range sceneIndices[start:end] {
		sv := snap.Scenes[scIdx]
		cardBg := pal.colors.BgCard
		hdrPrefix := ""
		if scIdx == cursor {
			cardBg = pal.colors.BgSelected
			hdrPrefix = "▌ "
		}
		cardLines := []string{
			pal.sectionHdr.Render(truncateRunes(
				fmt.Sprintf("%s%d.%d %s · %dw", hdrPrefix, sv.ChapterNum, sv.Scene.SceneInChap,
					nonEmpty(sv.Scene.Title, sv.Scene.ID), sv.Scene.WordCount),
				cardW-proseGutterWidth,
			)),
			pal.muted.Render(truncateRunes(
				fmt.Sprintf("POV: %s | Pol: %s | beat=%s",
					nonEmpty(sv.Sheet.POV, "-"), nonEmpty(string(sv.Sheet.Polarity), "-"), nonEmpty(sv.BeatID, "-")),
				cardW-proseGutterWidth,
			)),
		}
		if syn := strings.TrimSpace(sv.Sheet.Synopsis); syn != "" {
			cardLines = append(
				cardLines,
				pal.muted.Render(truncateRunes(syn, cardW-proseGutterWidth)),
			)
		}
		box := surfacePanelBox(cardBg, cardW, 1, 0, 0, strings.Join(cardLines, "\n"))
		cardLinesOut = append(cardLinesOut, strings.Split(box, "\n")...)
		cardLinesOut = append(cardLinesOut, "")
	}
	if len(cardLinesOut) > 0 {
		lines = append(
			lines,
			attachListScrollbar(pal, cardLinesOut, innerW, len(sceneIndices), start, posInBucket, -1)...,
		)
	}
	if len(sceneIndices) == 0 {
		lines = append(lines, pal.muted.Render("(no scenes in act)"))
	}
	return surfacePanelBox(pal.colors.BgPanel, colW, proseGutterWidth, 1, targetH, strings.Join(lines, "\n"))
}

func renderOutlineStacked(pal studioPalette, snap *DataSnapshot, st ViewState, colWidth, innerHeight int) string {
	hdr := "Outline & Scene Sheets"
	if snap.Outline != nil {
		hdr = fmt.Sprintf("Outline: %s (%s)", snap.Outline.Name, snap.Outline.Framework)
	}
	innerW := colWidth - colMarginPad
	lines := []string{pal.sectionHdr.Render(truncateRunes(hdr, innerW))}
	listLimit := max(minListRows, min(maxListItems, innerHeight-outlineChromeLines))
	cursor := clampIndex(st.OutlineIdx, len(snap.Scenes))
	start, end := windowRange(cursor, len(snap.Scenes), listLimit)
	rows := make([]string, 0, end-start)
	selRowIdx := -1
	contentW := innerW - scrollbarGutter
	for i := start; i < end; i++ {
		sv := snap.Scenes[i]
		label := truncateRunes(fmt.Sprintf("Ch %d.%d (%s)  %dw  [%s]  %s  beat=%s  syn=%s",
			sv.ChapterNum, sv.Scene.SceneInChap, nonEmpty(sv.Scene.Title, sv.Scene.ID),
			sv.Scene.WordCount, nonEmpty(string(sv.Sheet.Status), "draft"), sv.ActName,
			nonEmpty(sv.BeatID, "-"), nonEmpty(truncateRunes(sv.Sheet.Synopsis, synopsisMaxRunes), "-"),
		), contentW-proseGutterWidth)
		if i == cursor {
			selRowIdx = len(rows)
			rows = append(rows, pal.selectedRow.Render("▌ "+label))
		} else {
			rows = append(rows, pal.prose.Render("  "+label))
		}
	}
	lines = append(lines, attachListScrollbar(pal, rows, innerW, len(snap.Scenes), start, cursor, selRowIdx)...)
	sel := snap.Scenes[cursor]
	lines = append(lines, "", renderSceneSheetDossierPanel(pal, sel, snap.AssetsForTarget(sel.Scene.ID), innerW, 0))
	return surfacePanelBox(pal.colors.BgPanel, colWidth, proseGutterWidth, 1, 0, strings.Join(lines, "\n"))
}

func renderStatsDashboard(
	pal studioPalette,
	snap *DataSnapshot,
	st ViewState,
	width, colWidth, innerHeight int,
) string {
	spanW := wideSurfaceWidth(width, colWidth, st.CustomWidthSet)
	if snap == nil {
		return centerColumnBlock(pal.muted.Render("No stats available."), spanW, width)
	}
	snap.EnsureStats()
	subTab := renderStatsSubTabBar(pal, snap, st, spanW)
	var body string
	if st.StatsTab == 1 {
		body = renderStatsTrendsView(pal, snap, st, spanW, max(statsMinRowHeight, innerHeight-proseGutterWidth))
	} else {
		body = renderStatsOverview(pal, snap, st, spanW)
	}
	return centerColumnBlock(subTab+"\n"+renderCanvasDivider(pal, spanW)+"\n"+body, spanW, width)
}

func renderStatsSubTabBar(pal studioPalette, snap *DataSnapshot, st ViewState, spanW int) string {
	snapCount := len(snap.Snapshots)
	tab0Lbl := " 1·Overview & Pacing "
	tab1Lbl := fmt.Sprintf(" 2·Trends & Snapshots (%d) ", snapCount)
	var leftTabs []string
	if st.StatsTab == 0 {
		leftTabs = append(leftTabs, pal.tabActive.Render(tab0Lbl), pal.tabIdle.Render(tab1Lbl))
	} else {
		leftTabs = append(leftTabs, pal.tabIdle.Render(tab0Lbl), pal.tabActive.Render(tab1Lbl))
	}
	left := strings.Join(leftTabs, " ")
	hint := "m or [/]:switch tab • j/k:scroll • x:expand chaps • ↵:open ch"
	if st.StatsTab == 1 {
		hint = "m or [/]:switch tab • j/k:select snapshot • g/G:earliest/latest"
	}
	avail := max(0, spanW-lipgloss.Width(left)-proseGutterWidth)
	right := ""
	if avail > titleMinRunes {
		right = pal.muted.Render(truncateRunes(hint, avail))
	}
	return paintSurfaceRow(fullWidthRow(left, right, spanW), pal.colors.BgSubBar, spanW)
}

func renderStatsOverview(pal studioPalette, snap *DataSnapshot, st ViewState, spanW int) string {
	if spanW < splitViewMinWidth {
		return renderStatsStacked(pal, snap, st, spanW)
	}
	qW := (spanW - proseGutterWidth) / bibleColSplitDivisor
	rightQW := spanW - qW - proseGutterWidth
	innerL := qW - colMarginPad
	innerR := rightQW - colMarginPad

	q1Lines := statsTelemetryLines(pal, snap, innerL)
	q2Lines := statsPacingLines(pal, snap, st, innerR)
	topH := max(statsMinRowHeight, max(len(q1Lines), len(q2Lines))+proseGutterWidth)
	topRow := joinHorizontalPanels(
		pal,
		surfacePanelBox(pal.colors.BgPanel, qW, proseGutterWidth, 1, topH, strings.Join(q1Lines, "\n")),
		surfacePanelBox(pal.colors.BgPanel, rightQW, proseGutterWidth, 1, topH, strings.Join(q2Lines, "\n")),
	)

	q3Lines := statsAttributionLines(pal, snap, innerL)
	q4Lines := statsHealthLines(pal, snap, innerR)
	botH := max(statsMinRowHeight, max(len(q3Lines), len(q4Lines))+proseGutterWidth)
	botRow := joinHorizontalPanels(
		pal,
		surfacePanelBox(pal.colors.BgPanel, qW, proseGutterWidth, 1, botH, strings.Join(q3Lines, "\n")),
		surfacePanelBox(pal.colors.BgPanel, rightQW, proseGutterWidth, 1, botH, strings.Join(q4Lines, "\n")),
	)

	return topRow + "\n" + renderCanvasDivider(pal, spanW) + "\n" + botRow
}

func statsTelemetryLines(pal studioPalette, snap *DataSnapshot, innerW int) []string {
	lines := []string{pal.cursorBar.Render("READABILITY & VOICE TELEMETRY"), ""}
	if snap.Stats == nil {
		return append(lines, pal.muted.Render("No stats computed."))
	}
	r := snap.Stats.Readability
	sm := snap.Stats.Stylometrics
	easeRatio := safeRatio(int(math.Round(r.FleschReadingEase)), int(readingEaseDivisor))
	dialRatio := safeRatio(int(math.Round(sm.DialogueRatioPct)), int(readingEaseDivisor))
	barW := clampRange(innerW-readingBarPad, minQuadBarWidth, maxQuadBarWidth)
	lines = append(
		lines,
		pal.prose.Render(
			truncateRunes(
				fmt.Sprintf("Total Words: %d (%d ch / %d sc)", r.Words, snap.Stats.ChapterCount, snap.Stats.SceneCount),
				innerW,
			),
		),
		pal.muted.Render(truncateRunes(
			fmt.Sprintf("Reading Time:   ~%.1f min (%.0fw/m)", r.ReadingTimeMinutes, avgWordsPerMinRead), innerW)),
		pal.muted.Render(truncateRunes(
			fmt.Sprintf("Flesch-Kincaid: Grade %.1f | ARI %.1f | CL %.1f", r.FleschKincaidGrade, r.ARI, r.ColemanLiau),
			innerW,
		)),
		pal.muted.Render(fmt.Sprintf("Reading Ease:   %.1f  ", r.FleschReadingEase))+
			renderWideBar(pal.progChap, pal.progEmpty, easeRatio, barW),
		pal.muted.Render(fmt.Sprintf("Dialogue Ratio: %.1f%% ", sm.DialogueRatioPct))+
			renderWideBar(pal.progNovel, pal.progEmpty, dialRatio, barW),
		pal.muted.Render(truncateRunes(fmt.Sprintf("Sentence Len:   %.1fw (SD %.1f | Burst %.2f | MATTR %.3f)",
			sm.SentenceLength.Avg, sm.SentenceLength.StdDev, sm.SentenceLength.Burstiness, sm.MATTR100), innerW)),
	)
	return lines
}

func aggregateChapterStats(snap *DataSnapshot) []statsChapAgg {
	if snap == nil {
		return nil
	}
	var chaps []statsChapAgg
	byNum := make(map[int]int)
	for sIdx, sv := range snap.Scenes {
		idx, ok := byNum[sv.ChapterNum]
		if !ok {
			idx = len(chaps)
			byNum[sv.ChapterNum] = idx
			chaps = append(chaps, statsChapAgg{
				num:           sv.ChapterNum,
				title:         sv.ChapterTitle,
				firstSceneIdx: sIdx,
			})
		}
		chaps[idx].words += sv.Scene.WordCount
		c := sceneReviewTagCounts(sv)
		chaps[idx].tags += c[core.ReviewTagSlow] + c[core.ReviewTagConfusing] + c[core.ReviewTagClunky]
	}
	return chaps
}

func statsPacingLines(pal studioPalette, snap *DataSnapshot, st ViewState, innerW int) []string {
	chaps := aggregateChapterStats(snap)
	lines := []string{pal.cursorBar.Render("CHAPTER PACING & REVIEW HOTSPOTS")}
	if len(chaps) == 0 {
		return append(lines, "", pal.muted.Render("(no chapters yet)"))
	}
	cursor := clampIndex(st.StatsChapIdx, len(chaps))
	start, end := 0, len(chaps)
	var sub string
	if st.StatsExpandChaps || len(chaps) <= pacingChapterLimit {
		sub = fmt.Sprintf("All %d chapters • j/k:select • ↵:open ch • x:compact", len(chaps))
	} else {
		start, end = windowRange(cursor, len(chaps), pacingChapterLimit)
		sub = fmt.Sprintf("Chapters %d-%d of %d • j/k:scroll • x:expand all • ↵:open", start+1, end, len(chaps))
	}
	lines = append(lines, pal.muted.Render(truncateRunes(sub, innerW)), "")

	maxW := targetWordsPerChap
	for _, ch := range chaps {
		if ch.words > maxW {
			maxW = ch.words
		}
	}
	barW := clampRange(innerW-pacingBarPad-scrollbarGutter, minQuadBarWidth, maxQuadBarWidth)
	rows := make([]string, 0, end-start)
	selRowIdx := -1
	for i := start; i < end; i++ {
		ch := chaps[i]
		bar := renderWideBar(pal.progFill, pal.progEmpty, safeRatio(ch.words, maxW), barW)
		tagStr := ""
		if ch.tags > 0 {
			tagStr = fmt.Sprintf("  %dt", ch.tags)
		}
		prefix := fmt.Sprintf("Ch %02d  %5dw  ", ch.num, ch.words)
		if i == cursor {
			selRowIdx = len(rows)
			rows = append(rows, pal.selectedRow.Render("▌ "+prefix)+bar+pal.muted.Render(tagStr))
		} else {
			rows = append(rows, pal.muted.Render("  "+prefix)+bar+pal.muted.Render(tagStr))
		}
	}
	lines = append(lines, attachListScrollbar(pal, rows, innerW, len(chaps), start, cursor, selRowIdx)...)
	return lines
}

func renderWideBar(fillStyle, emptyStyle lipgloss.Style, ratio float64, width int) string {
	clamped := math.Max(0, math.Min(1, ratio))
	filled := int(math.Round(clamped * float64(width)))
	return fillStyle.Render(strings.Repeat("█", filled)) +
		emptyStyle.Render(strings.Repeat("░", max(0, width-filled)))
}

func statsAttributionLines(pal studioPalette, snap *DataSnapshot, innerW int) []string {
	lines := []string{pal.cursorBar.Render("2D Attribution (Author × Mode)"), ""}
	if snap.Attribution == nil {
		return append(lines, pal.muted.Render("No attribution ledger data yet."))
	}
	ov := snap.Attribution.Overall
	lines = append(lines,
		pal.prose.Render(truncateRunes(fmt.Sprintf("H:%dw | H+AI:%dw | AI:%dw (AI %.1f%%)",
			ov.HumanWords, ov.HumanEditedAIWords, ov.AIWords, ov.AISharePct), innerW)),
		"",
	)
	if len(ov.ByAuthor) > 0 {
		lines = append(lines, pal.sectionHdr.Render(truncateRunes(
			fmt.Sprintf("%-13s %5s %5s %5s %5s", "Author", "Human", "Ed-AI", "AI", "Share"), innerW)))
		for _, am := range ov.ByAuthor {
			row := fmt.Sprintf("%-13s %4dw %4dw %4dw %4.0f%%",
				truncateRunes(am.Author, attrAuthorColWidth),
				am.HumanWords, am.HumanEditedAIWords, am.AIWords, am.SharePct)
			lines = append(lines, pal.muted.Render(truncateRunes(row, innerW)))
		}
	}
	return lines
}

func statsHealthLines(pal studioPalette, snap *DataSnapshot, innerW int) []string {
	slow := snap.ReviewTags[string(core.ReviewTagSlow)]
	conf := snap.ReviewTags[string(core.ReviewTagConfusing)]
	clunk := snap.ReviewTags[string(core.ReviewTagClunky)]
	placed := 0
	openCmts := 0
	for _, sv := range snap.Scenes {
		if sv.BeatID != "" {
			placed++
		}
		for _, c := range sv.Comments {
			if c.Status == core.CommentOpen && c.Kind != core.KindReviewTag {
				openCmts++
			}
		}
	}
	lines := []string{
		pal.cursorBar.Render("REVIEW, CONTINUITY & WORLD HEALTH"),
		"",
		pal.muted.Render(truncateRunes(fmt.Sprintf("Review Tags:      %d open (%d SLOW · %d CONFUSING · %d CLUNKY)",
			slow+conf+clunk, slow, conf, clunk), innerW)),
		pal.muted.Render(truncateRunes(fmt.Sprintf("Open Comments:    %d across manuscript", openCmts), innerW)),
		pal.muted.Render(truncateRunes(fmt.Sprintf("Sync Conflicts:   %d unresolved", snap.OpenSyncConflicts), innerW)),
		pal.muted.Render(truncateRunes(fmt.Sprintf("Story Bible:      %d entity notes", len(snap.Notes)), innerW)),
		pal.muted.Render(truncateRunes(fmt.Sprintf("Outline Coverage: %d/%d scenes assigned", placed, len(snap.Scenes)),
			innerW)),
	}
	if eff := snap.Project.EffectiveSyncConfig(); eff.Transport != "" {
		lines = append(lines, pal.muted.Render(truncateRunes("Sync Transport:   "+eff.Transport, innerW)))
	}
	return lines
}

func renderStatsStacked(pal studioPalette, snap *DataSnapshot, st ViewState, spanW int) string {
	innerW := spanW - colMarginPad
	panels := []string{
		surfacePanelBox(pal.colors.BgPanel, spanW, proseGutterWidth, 1, 0,
			strings.Join(statsTelemetryLines(pal, snap, innerW), "\n")),
		surfacePanelBox(pal.colors.BgPanel, spanW, proseGutterWidth, 1, 0,
			strings.Join(statsPacingLines(pal, snap, st, innerW), "\n")),
		surfacePanelBox(pal.colors.BgPanel, spanW, proseGutterWidth, 1, 0,
			strings.Join(statsAttributionLines(pal, snap, innerW), "\n")),
		surfacePanelBox(pal.colors.BgPanel, spanW, proseGutterWidth, 1, 0,
			strings.Join(statsHealthLines(pal, snap, innerW), "\n")),
	}
	return strings.Join(panels, "\n"+renderCanvasDivider(pal, spanW)+"\n")
}

func orderedChronoSnapshots(snaps []snapshot.Info) []snapshot.Info {
	if len(snaps) == 0 {
		return nil
	}
	out := slices.Clone(snaps)
	slices.Reverse(out)
	return out
}

func renderStatsTrendsView(
	pal studioPalette,
	snap *DataSnapshot,
	st ViewState,
	spanW, innerHeight int,
) string {
	chronoSnaps := orderedChronoSnapshots(snap.Snapshots)
	if spanW < splitViewMinWidth {
		innerW := spanW - colMarginPad
		top := surfacePanelBox(pal.colors.BgPanel, spanW, proseGutterWidth, 1, 0,
			strings.Join(statsSnapshotTimelineLines(pal, snap, chronoSnaps, st, innerW), "\n"))
		bot := surfacePanelBox(pal.colors.BgDetail, spanW, proseGutterWidth, 1, 0,
			strings.Join(statsSnapshotDeltaLines(pal, snap, chronoSnaps, st, innerW), "\n"))
		return top + "\n" + renderCanvasDivider(pal, spanW) + "\n" + bot
	}

	leftW := resolveOutlineListWidth(spanW)
	rightW := max(minProseWidth, spanW-leftW-proseGutterWidth)
	leftLines := statsSnapshotTimelineLines(pal, snap, chronoSnaps, st, leftW-colMarginPad)
	rightLines := statsSnapshotDeltaLines(pal, snap, chronoSnaps, st, rightW-colMarginPad)
	targetH := max(innerHeight, max(len(leftLines), len(rightLines))+proseGutterWidth)
	left := surfacePanelBox(pal.colors.BgPanel, leftW, proseGutterWidth, 1, targetH, strings.Join(leftLines, "\n"))
	right := surfacePanelBox(pal.colors.BgDetail, rightW, proseGutterWidth, 1, targetH, strings.Join(rightLines, "\n"))
	return joinHorizontalPanels(pal, left, right)
}

func statsSnapshotTimelineLines(
	pal studioPalette,
	snap *DataSnapshot,
	chronoSnaps []snapshot.Info,
	st ViewState,
	innerW int,
) []string {
	lines := []string{pal.cursorBar.Render(fmt.Sprintf("SNAPSHOT TIMELINE & WORD TRAJECTORY (%d)", len(chronoSnaps)))}
	if len(chronoSnaps) == 0 {
		lines = append(lines,
			"",
			pal.prose.Render(fmt.Sprintf("Current Baseline: %d words (%d ch / %d sc)",
				snap.TotalWords, snap.ChapterCount, len(snap.Scenes))),
			"",
			pal.muted.Render("No saved snapshots yet."),
			pal.muted.Render("Run MCP `create_snapshot` or sync to record milestones and view historical trends."),
		)
		return lines
	}

	totals := make([]int, 0, len(chronoSnaps)+1)
	maxWords := max(targetWordsPerChap, snap.TotalWords)
	for _, info := range chronoSnaps {
		totals = append(totals, info.TotalWords)
		if info.TotalWords > maxWords {
			maxWords = info.TotalWords
		}
	}
	totals = append(totals, snap.TotalWords)
	spark := renderWordSparkline(pal, totals, min(len(totals), max(minQuadBarWidth, innerW-readingBarPad)))
	lines = append(lines, pal.muted.Render("Growth: ")+spark+
		pal.muted.Render(fmt.Sprintf(" (%dw → %dw)", chronoSnaps[0].TotalWords, snap.TotalWords)), "")

	cursor := clampIndex(st.StatsSnapIdx, len(chronoSnaps))
	barW := clampRange(innerW-statsSnapLineReserve-scrollbarGutter, statsSnapBarMin, statsSnapBarMax)
	start, end := windowRange(cursor, len(chronoSnaps), pacingChapterLimit)
	rows := make([]string, 0, end-start)
	selRowIdx := -1
	for i := start; i < end; i++ {
		info := chronoSnaps[i]
		tsLabel := truncateRunes(nonEmpty(info.At, info.Name), statsTimestampRunes)
		diffStr := "base"
		if i > 0 {
			diffStr = formatIntDelta(info.TotalWords - chronoSnaps[i-1].TotalWords)
		}
		bar := renderWideBar(pal.progFill, pal.progEmpty, safeRatio(info.TotalWords, maxWords), barW)
		rowMeta := fmt.Sprintf("%s [%s] %5dw (%6s) ", tsLabel, nonEmpty(info.Kind, "m"), info.TotalWords, diffStr)
		if i == cursor {
			selRowIdx = len(rows)
			rows = append(rows, pal.selectedRow.Render("▌ "+rowMeta)+bar)
		} else {
			rows = append(rows, pal.muted.Render("  "+rowMeta)+bar)
		}
	}
	lines = append(lines, attachListScrollbar(pal, rows, innerW, len(chronoSnaps), start, cursor, selRowIdx)...)
	workDelta := snap.TotalWords - chronoSnaps[len(chronoSnaps)-1].TotalWords
	workBar := renderWideBar(pal.progChap, pal.progEmpty, safeRatio(snap.TotalWords, maxWords), barW)
	lines = append(lines, "",
		pal.sectionHdr.Render(fmt.Sprintf("▶ WORKING NOW      %5dw (%6s) ",
			snap.TotalWords, formatIntDelta(workDelta)))+workBar)
	return lines
}

func statsSnapshotDeltaLines(
	pal studioPalette,
	snap *DataSnapshot,
	chronoSnaps []snapshot.Info,
	st ViewState,
	innerW int,
) []string {
	lines := []string{pal.cursorBar.Render("CHANGES VS CURRENT WORKING STATE")}
	if len(chronoSnaps) == 0 {
		return append(lines, "", pal.muted.Render("Select a snapshot once recorded to inspect word & style deltas."))
	}
	cursor := clampIndex(st.StatsSnapIdx, len(chronoSnaps))
	sel := chronoSnaps[cursor]
	lines = append(lines,
		pal.sectionHdr.Render(truncateRunes(fmt.Sprintf("Comparing: %s → working", sel.Name), innerW)),
		pal.muted.Render(fmt.Sprintf("Recorded: %s  •  %d chapters  •  %dw",
			nonEmpty(sel.At, "-"), sel.ChapterCount, sel.TotalWords)),
		"",
	)
	rep := snap.EnsureSnapshotComparison(sel.Name)
	if rep == nil {
		return append(lines, pal.muted.Render("(snapshot comparison unavailable)"))
	}
	ov := rep.Overall
	lines = append(lines,
		pal.cursorBar.Render("OVERALL DELTAS"),
		pal.prose.Render(fmt.Sprintf("  Words:         %d → %d  (%s)",
			ov.FromWords, ov.ToWords, colorDelta(pal, formatIntDelta(ov.WordCountDelta), float64(ov.WordCountDelta)))),
		pal.muted.Render(fmt.Sprintf("  Readability:   FK Grade %s  |  Reading Ease %s",
			colorDelta(pal, formatFloatDelta(ov.FKGradeDelta, precTwo), ov.FKGradeDelta),
			colorDelta(pal, formatFloatDelta(ov.FleschEaseDelta, precOne), ov.FleschEaseDelta))),
		pal.muted.Render(fmt.Sprintf("  Voice & Flow:  Dialogue %s  |  Sent Len %s",
			colorDelta(pal, formatFloatDelta(ov.DialogueDeltaPct, precOne)+"%", ov.DialogueDeltaPct),
			colorDelta(pal, formatFloatDelta(ov.AvgSentLenDelta, precOne)+"w", ov.AvgSentLenDelta))),
		pal.muted.Render(fmt.Sprintf("  Variation:     Burstiness %s  |  MATTR %s",
			colorDelta(pal, formatFloatDelta(ov.BurstinessDelta, precThree), ov.BurstinessDelta),
			colorDelta(pal, formatFloatDelta(ov.MATTRDelta, precThree), ov.MATTRDelta))),
		"",
		pal.cursorBar.Render(fmt.Sprintf("CHAPTER CHANGES (%d chapters)", len(rep.UnitDeltas))),
	)
	lines = append(lines, renderStatsDeltaUnitRows(pal, st, rep.UnitDeltas, innerW)...)
	return lines
}

func renderStatsDeltaUnitRows(
	pal studioPalette,
	st ViewState,
	units []stats.MetricDelta,
	innerW int,
) []string {
	if len(units) == 0 {
		return nil
	}
	maxAbsDelta := targetWordsPerChap / bibleColSplitDivisor
	for _, u := range units {
		if absD := int(math.Abs(float64(u.WordCountDelta))); absD > maxAbsDelta {
			maxAbsDelta = absD
		}
	}
	chapCursor := clampIndex(st.StatsChapIdx, len(units))
	start, end := 0, len(units)
	if !st.StatsExpandChaps && len(units) > pacingChapterLimit {
		start, end = windowRange(chapCursor, len(units), pacingChapterLimit)
	}
	barW := clampRange(innerW-statsDeltaChapPad-scrollbarGutter, minQuadBarWidth, maxQuadBarWidth/bibleColSplitDivisor)
	rows := make([]string, 0, end-start)
	selRowIdx := -1
	for i := start; i < end; i++ {
		u := units[i]
		title := truncateRunes(nonEmpty(u.ToTitle, nonEmpty(u.ToID, u.FromID)), povColTruncWidth*bibleColSplitDivisor)
		if pad := povColTruncWidth*bibleColSplitDivisor - lipgloss.Width(title); pad > 0 {
			title += strings.Repeat(" ", pad)
		}
		barStyle := pal.progChap
		if u.WordCountDelta < 0 {
			barStyle = pal.conflict
		}
		absDelta := int(math.Abs(float64(u.WordCountDelta)))
		bar := renderWideBar(barStyle, pal.progEmpty, safeRatio(absDelta, maxAbsDelta), barW)
		prefix := "  "
		if i == chapCursor {
			selRowIdx = len(rows)
			prefix = "▌ "
		}
		row := fmt.Sprintf("%s%s %5dw %s %s  FK %s",
			prefix,
			title,
			u.ToWords,
			colorDelta(pal, fmt.Sprintf("%7s", formatIntDelta(u.WordCountDelta)), float64(u.WordCountDelta)),
			bar,
			colorDelta(pal, formatFloatDelta(u.FKGradeDelta, precOne), u.FKGradeDelta),
		)
		rows = append(rows, row)
	}
	return attachListScrollbar(pal, rows, innerW, len(units), start, chapCursor, selRowIdx)
}

func renderWordSparkline(pal studioPalette, values []int, width int) string {
	if len(values) == 0 {
		return ""
	}
	bars := []rune{'▁', '▂', '▃', '▄', '▅', '▆', '▇', '█'}
	minV, maxV := values[0], values[0]
	for _, v := range values[1:] {
		if v < minV {
			minV = v
		}
		if v > maxV {
			maxV = v
		}
	}
	span := max(1, maxV-minV)
	n := max(1, width)
	sampled := values
	if len(values) > n {
		sampled = values[len(values)-n:]
	}
	var sb strings.Builder
	for _, v := range sampled {
		idx := clampIndex((v-minV)*(sparkStepsCount-1)/span, sparkStepsCount)
		sb.WriteRune(bars[idx])
	}
	return pal.progFill.Render(sb.String())
}

func formatIntDelta(v int) string {
	if v > 0 {
		return fmt.Sprintf("+%dw", v)
	}
	return fmt.Sprintf("%dw", v)
}

func formatFloatDelta(v float64, prec int) string {
	format := fmt.Sprintf("%%+.%df", prec)
	return fmt.Sprintf(format, v)
}

func colorDelta(pal studioPalette, text string, v float64) string {
	switch {
	case v > floatEps:
		return pal.followOn.Render(text)
	case v < -floatEps:
		return pal.conflict.Render(text)
	default:
		return pal.muted.Render(text)
	}
}

func renderSearchSplit(
	pal studioPalette,
	snap *DataSnapshot,
	st ViewState,
	width, colWidth, innerHeight int,
) string {
	spanW := wideSurfaceWidth(width, colWidth, st.CustomWidthSet)
	hits := snap.SearchLocal(st.SearchQuery)
	if spanW < splitViewMinWidth {
		return centerColumnBlock(renderSearchStacked(pal, hits, st, spanW, innerHeight), spanW, width)
	}
	listW := resolveSearchListWidth(spanW)
	detailW := max(minProseWidth, spanW-listW-proseGutterWidth)
	innerListW := listW - colMarginPad

	leftLines := []string{
		pal.sectionHdr.Render(fmt.Sprintf("Local Search (%d matches)", len(hits))),
		pal.muted.Render(truncateRunes(fmt.Sprintf("query: %q  •  / edit  ↵ jump", st.SearchQuery), innerListW)),
		"",
	}
	if len(hits) == 0 {
		leftLines = append(leftLines, pal.muted.Render("No matching passages or Story Bible notes."))
		left := surfacePanelBox(
			pal.colors.BgPanel, listW, proseGutterWidth, 1, innerHeight, strings.Join(leftLines, "\n"),
		)
		right := surfacePanelBox(
			pal.colors.BgDetail,
			detailW,
			proseGutterWidth,
			1,
			innerHeight,
			pal.muted.Render("No preview selected."),
		)
		return centerColumnBlock(joinHorizontalPanels(pal, left, right), spanW, width)
	}
	listLimit := max(minListRows, innerHeight-len(leftLines)-proseGutterWidth)
	cursor := clampIndex(st.SearchIdx, len(hits))
	start, end := windowRange(cursor, len(hits), listLimit)
	rows := make([]string, 0, end-start)
	selRowIdx := -1
	contentW := innerListW - scrollbarGutter
	for i := start; i < end; i++ {
		h := hits[i]
		row := truncateRunes(fmt.Sprintf("%s — %s", h.Title, h.Snippet), contentW-proseGutterWidth)
		if i == cursor {
			selRowIdx = len(rows)
			rows = append(rows, pal.selectedRow.Render("▌ "+row))
		} else {
			rows = append(rows, pal.muted.Render("  "+row))
		}
	}
	leftLines = append(leftLines, attachListScrollbar(pal, rows, innerListW, len(hits), start, cursor, selRowIdx)...)
	left := surfacePanelBox(pal.colors.BgPanel, listW, proseGutterWidth, 1, innerHeight, strings.Join(leftLines, "\n"))
	right := renderSearchPreviewPanel(pal, snap, hits[cursor], detailW, innerHeight)
	return centerColumnBlock(joinHorizontalPanels(pal, left, right), spanW, width)
}

func renderSearchPreviewPanel(
	pal studioPalette,
	snap *DataSnapshot,
	hit SearchItem,
	detailW, targetH int,
) string {
	innerW := detailW - colMarginPad
	if hit.Kind == searchKindNote && hit.NoteIdx >= 0 && hit.NoteIdx < len(snap.Notes) {
		n := snap.Notes[hit.NoteIdx]
		lines := []string{
			pal.sectionHdr.Render(truncateRunes(fmt.Sprintf("BIBLE PREVIEW · %s (%s)", n.Title, n.Type), innerW)),
			pal.muted.Render("id=" + n.ID),
			"",
		}
		if body := strings.TrimSpace(n.Body); body != "" {
			lines = append(lines, pal.prose.Width(innerW).Render(body))
		} else {
			lines = append(lines, pal.muted.Render("(no notes yet)"))
		}
		if backlinks := snap.NoteBacklinks[n.ID]; len(backlinks) > 0 {
			lines = append(
				lines,
				"",
				pal.cursorBar.Render(fmt.Sprintf("MENTIONS (%d scenes)", len(backlinks))),
				pal.muted.Width(innerW).
					Render(strings.Join(backlinks[:min(bibleMentionsPreviewMax, len(backlinks))], ", ")),
			)
		}
		return surfacePanelBox(pal.colors.BgDetail, detailW, proseGutterWidth, 1, targetH, strings.Join(lines, "\n"))
	}
	if hit.SceneIdx >= 0 && hit.SceneIdx < len(snap.Scenes) {
		sv := snap.Scenes[hit.SceneIdx]
		pIdx := clampIndex(hit.ParaIdx, len(sv.Scene.Paragraphs))
		lines := []string{
			pal.sectionHdr.Render(fmt.Sprintf("PASSAGE PREVIEW · Ch %d.%d ¶%d/%d",
				sv.ChapterNum, sv.Scene.SceneInChap, pIdx+1, max(1, len(sv.Scene.Paragraphs)))),
			pal.muted.Render(fmt.Sprintf("POV: %s  •  ↵ to open in Manuscript", nonEmpty(sv.Sheet.POV, "-"))),
			"",
		}
		if pIdx > 0 {
			lines = append(
				lines,
				pal.muted.Width(innerW).Render(fmt.Sprintf("  %d  %s", pIdx, sv.Scene.Paragraphs[pIdx-1].PlainText)),
				"",
			)
		}
		if pIdx < len(sv.Scene.Paragraphs) {
			lines = append(
				lines,
				pal.proseActive.Width(innerW).
					Render(fmt.Sprintf("▌ %d  %s", pIdx+1, sv.Scene.Paragraphs[pIdx].PlainText)),
			)
		}
		if pIdx+1 < len(sv.Scene.Paragraphs) {
			lines = append(
				lines,
				"",
				pal.muted.Width(innerW).
					Render(fmt.Sprintf("  %d  %s", pIdx+actTwoID, sv.Scene.Paragraphs[pIdx+1].PlainText)),
			)
		}
		return surfacePanelBox(pal.colors.BgDetail, detailW, proseGutterWidth, 1, targetH, strings.Join(lines, "\n"))
	}
	return surfacePanelBox(
		pal.colors.BgDetail,
		detailW,
		proseGutterWidth,
		1,
		targetH,
		pal.muted.Render(hit.Title+"\n\n"+hit.Snippet),
	)
}

func renderSearchStacked(
	pal studioPalette,
	hits []SearchItem,
	st ViewState,
	colWidth, innerHeight int,
) string {
	hdr := fmt.Sprintf("Local Search (query: %q — press / to type, Enter to jump)", st.SearchQuery)
	lines := []string{pal.sectionHdr.Render(truncateRunes(hdr, colWidth-colMarginPad))}
	if len(hits) == 0 {
		lines = append(lines, pal.muted.Render("  No matching passages or Story Bible notes."))
		return strings.Join(lines, "\n")
	}
	listLimit := max(minListRows, min(maxSearchResultShown, innerHeight-searchChromeLines))
	cursor := clampIndex(st.SearchIdx, len(hits))
	start, end := windowRange(cursor, len(hits), listLimit)
	innerW := colWidth - colMarginPad
	var rows []string
	selRowIdx := -1
	contentW := innerW - scrollbarGutter
	for i := start; i < end; i++ {
		h := hits[i]
		line := truncateRunes(fmt.Sprintf("%s — %s", h.Title, h.Snippet), contentW-proseGutterWidth)
		if i == cursor {
			selRowIdx = len(rows)
			rows = append(rows, pal.selectedRow.Render("▌ "+line))
		} else {
			rows = append(rows, pal.muted.Render("  "+line))
		}
	}
	scrolledRows := attachListScrollbar(pal, rows, innerW, len(hits), start, cursor, selRowIdx)
	lines = append(
		lines,
		surfacePanelBox(pal.colors.BgDetail, colWidth, proseGutterWidth, 1, 0, strings.Join(scrolledRows, "\n")),
	)
	return strings.Join(lines, "\n")
}
