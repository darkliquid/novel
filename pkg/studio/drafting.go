package studio

import (
	"fmt"
	"slices"
	"strings"
	"unicode"

	tea "charm.land/bubbletea/v2"
	lipgloss "charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/darkliquid/novel/pkg/attribution"
	"github.com/darkliquid/novel/pkg/core"
	"github.com/darkliquid/novel/pkg/snapshot"
	"github.com/darkliquid/novel/pkg/storage"
)

const (
	draftScenePlaceholder = "Start writing… (1 blank = ¶ · 2 blanks or *** = scene break · " +
		"3+ blanks or # Title = chapter break)"
	ghostSceneBreakLabel      = "── scene break ──"
	ghostChapterBreakLabel    = "══ chapter break ══"
	ghostChapterBreakPrefix   = "══ chapter break: "
	ghostChapterBreakSuffix   = " ══"
	draftBreakSummaryPartsCap = 3
)

func (m *Model) beginSceneDraft() tea.Cmd {
	if m.snap == nil || len(m.snap.Scenes) == 0 {
		return nil
	}
	sIdx := clampIndex(m.state.SceneIdx, len(m.snap.Scenes))
	sv := m.snap.Scenes[sIdx]
	if m.state.DraftPaused && isFullSceneEditMode(m.state.EditMode) {
		if m.draftSceneID == sv.Scene.ID {
			return m.resumeSceneRewrite()
		}
		if m.state.EditorDirty {
			m.state.StatusBanner = pausedDraftClobberGuardBanner
			return nil
		}
	}
	if !m.acquireEditLease(sv.ChapterID) {
		return nil
	}
	m.capturePreEditChapter(sv.ChapterID)
	m.state.View = ViewManuscript
	m.configureEditorSize(m.state.Width, m.state.Height, m.state.ColumnWidth)

	initial := serializeSceneMarkdown(sv.Scene)
	title := fmt.Sprintf("Drafting Scene %d.%d", sv.ChapterNum, sv.Scene.SceneInChap)
	if scTitle := strings.TrimSpace(sv.Scene.Title); scTitle != "" {
		title += " · " + scTitle
	}
	if strings.TrimSpace(initial) == "" {
		m.editor.Placeholder = draftScenePlaceholder
	} else {
		m.editor.Placeholder = ""
	}

	m.editorOriginal = initial
	m.draftSceneID = sv.Scene.ID
	m.confirmEscSingle = false
	m.editor.SetValue(initial)
	m.editor.MoveToEnd()
	cmd := m.editor.Focus()
	m.state.EditMode = EditSceneDraft
	m.state.DraftPaused = false
	m.state.EditorDirty = false
	m.state.Mode = ModeInsert
	m.state.EditorTitle = title
	m.state.StatusBanner = ""
	if m.state.SplitOpen {
		m.state.FocusPane = PaneRight
		m.refreshRefBaseline()
	}
	m.updateEditorLivePreview()
	return cmd
}

func (m *Model) renderLiveEditorView() string {
	raw := m.editor.Value()
	summary := storage.InspectDraftBreaks(raw)
	return m.renderLiveEditorViewWithSummary(raw, summary)
}

func (m *Model) renderLiveEditorViewWithSummary(raw string, summary storage.DraftBreakSummary) string {
	baseView := m.renderActiveEditorView()
	if len(summary.Annotations) == 0 {
		return baseView
	}
	pal := newPalette(m.state.Width, m.state.Theme)
	return renderEditorViewWithBreakGuides(
		pal,
		raw,
		baseView,
		m.editor.Width(),
		m.editor.ScrollYOffset(),
		m.editor.Line(),
		summary.Annotations,
	)
}

func formatDraftBreakSummary(s storage.DraftBreakSummary) string {
	parts := make([]string, 0, draftBreakSummaryPartsCap)
	if s.LeadingChapterTitle != "" {
		parts = append(parts, "rename ch")
	}
	if s.ExtraScenes > 0 {
		parts = append(parts, pluralizeDraftUnit(s.ExtraScenes, "scene"))
	}
	if s.ExtraChapters > 0 {
		parts = append(parts, pluralizeDraftUnit(s.ExtraChapters, "chapter"))
	}
	if len(parts) == 0 {
		return ""
	}
	return "[→ " + strings.Join(parts, " · ") + "]"
}

func pluralizeDraftUnit(n int, singular string) string {
	if n == 1 {
		return fmt.Sprintf("+%d %s", n, singular)
	}
	return fmt.Sprintf("+%d %ss", n, singular)
}

func renderEditorViewWithBreakGuides(
	pal studioPalette,
	raw, baseView string,
	width, scrollY, cursorLogicalRow int,
	annots []storage.DraftBreakAnnotation,
) string {
	if len(annots) == 0 || width <= 0 || baseView == "" {
		return baseView
	}
	logicalStartVisRow := computeLogicalStartVisRows(raw, width)
	viewLines := strings.Split(baseView, "\n")
	changed := false
	for _, a := range annots {
		if a.Line == cursorLogicalRow || a.Line < 0 || a.Line >= len(logicalStartVisRow) {
			continue
		}
		visRow := logicalStartVisRow[a.Line] - scrollY
		if visRow < 0 || visRow >= len(viewLines) {
			continue
		}
		if strings.TrimSpace(ansi.Strip(viewLines[visRow])) != "" {
			continue
		}
		label := formatGhostBreakLabel(a, width)
		if label == "" {
			continue
		}
		viewLines[visRow] = lipgloss.PlaceHorizontal(width, lipgloss.Center, pal.muted.Render(label))
		changed = true
	}
	if !changed {
		return baseView
	}
	return strings.Join(viewLines, "\n")
}

func computeLogicalStartVisRows(raw string, width int) []int {
	norm := strings.ReplaceAll(strings.ReplaceAll(raw, "\r\n", "\n"), "\r", "\n")
	lines := strings.Split(norm, "\n")
	starts := make([]int, len(lines))
	visRow := 0
	for i, line := range lines {
		starts[i] = visRow
		visRow += textareaVisualRowCount(line, width)
	}
	return starts
}

func textareaVisualRowCount(line string, width int) int {
	if width <= 0 || line == "" {
		return 1
	}
	rows := 1
	curW := 0
	var word []rune
	for _, r := range line {
		if unicode.IsSpace(r) {
			wordW := ansi.StringWidth(string(word))
			if curW+wordW+1 > width {
				rows++
				curW = wordW + 1
			} else {
				curW += wordW + 1
			}
			word = word[:0]
			continue
		}
		word = append(word, r)
		wordW := ansi.StringWidth(string(word))
		lastW := ansi.StringWidth(string(r))
		if wordW+lastW > width {
			if curW > 0 {
				rows++
			}
			curW = wordW
			word = word[:0]
		}
	}
	if curW+ansi.StringWidth(string(word)) >= width {
		rows++
	}
	return rows
}

func formatGhostBreakLabel(a storage.DraftBreakAnnotation, width int) string {
	var label string
	switch a.Kind {
	case storage.DraftBreakScene:
		label = ghostSceneBreakLabel
	case storage.DraftBreakChapter:
		label = ghostChapterBreakLabel
		if title := strings.TrimSpace(a.Title); title != "" {
			cand := ghostChapterBreakPrefix + title + ghostChapterBreakSuffix
			if ansi.StringWidth(cand) <= width {
				label = cand
			}
		}
	case storage.DraftBreakNone:
		return ""
	}
	if ansi.StringWidth(label) > width {
		return ansi.Truncate(label, width, "")
	}
	return label
}

func renderBlankSlateGuide(pal studioPalette, sv SceneViewData, st ViewState, colWidth int) string {
	innerW := max(1, colWidth-proseGutterWidth*bibleColSplitDivisor)
	heading := fmt.Sprintf("Blank Scene %d.%d — Ready to Draft", sv.ChapterNum, sv.Scene.SceneInChap)
	if title := strings.TrimSpace(sv.Scene.Title); title != "" {
		heading = fmt.Sprintf("Blank Scene %d.%d (%s) — Ready to Draft", sv.ChapterNum, sv.Scene.SceneInChap, title)
	}
	divider := pal.muted.Render(strings.Repeat("─", innerW))
	startHint := strings.TrimSpace(emptyScenePrompt(st))
	startKeys := "Enter / i / A"
	structLine1 := "  " + pal.cursorBar.Render("Space n s") + " " + pal.muted.Render("(:new-scene)") + "    " +
		pal.cursorBar.Render("Space n c") + " " + pal.muted.Render("(:new-chapter)")
	structLine2 := "  " + pal.cursorBar.Render("Space n r") + " " + pal.muted.Render("(:rename)") + "       " +
		pal.cursorBar.Render("Space n t") + " " + pal.muted.Render("(:rename-scene)")
	if !isModalPreset(st) {
		startKeys = "E / o / A"
		structLine1 = "  " + pal.cursorBar.Render("S") + " " + pal.muted.Render("(:new-scene)") + "            " +
			pal.cursorBar.Render(":new-chapter")
		structLine2 = "  " + pal.cursorBar.Render(":rename") + "                  " +
			pal.cursorBar.Render(":rename-scene")
	}
	lines := []string{
		pal.sectionHdr.Render(heading),
		pal.muted.Render(startHint),
		divider,
		pal.sectionHdr.Render("Start writing"),
		"  " + pal.cursorBar.Render(startKeys) + "   " +
			pal.prose.Render("Continuous drafting in place (Ctrl+S saves)"),
		"",
		pal.sectionHdr.Render("Inline breaks while drafting"),
		"  " + pal.cursorBar.Render("Enter×2 (1 blank line)") + "           " +
			pal.prose.Render("New paragraph"),
		"  " + pal.cursorBar.Render("Enter×3 (2 blank lines) or ***") + "   " +
			pal.prose.Render("New scene break"),
		"  " + pal.cursorBar.Render("Enter×4 (3+ blank lines) or # H1") + " " +
			pal.prose.Render("New chapter break (## Title = scene)"),
		"",
		pal.sectionHdr.Render("Structure shortcuts"),
		structLine1,
		structLine2,
	}
	return paintSurfaceBox(strings.Join(lines, "\n"), pal.colors.BgCard, colWidth, 0, 1, proseGutterWidth)
}

func renderEmptyProjectBlankSlateGuide(pal studioPalette, colWidth int) string {
	innerW := max(1, colWidth-proseGutterWidth*bibleColSplitDivisor)
	divider := pal.muted.Render(strings.Repeat("─", innerW))
	lines := []string{
		pal.sectionHdr.Render("Fresh Manuscript — Ready to Begin"),
		pal.muted.Render("No chapters or scenes exist in this project yet."),
		divider,
		"  " + pal.cursorBar.Render("Space n c") + " " + pal.muted.Render("or") + " " +
			pal.cursorBar.Render(":new-chapter") + "   " + pal.prose.Render("Create your first chapter"),
		"  " + pal.cursorBar.Render("Space n n") + " " + pal.muted.Render("or") + " " +
			pal.cursorBar.Render(":new-note") + "      " + pal.prose.Render("Add a Story Bible note"),
		"  " + pal.cursorBar.Render("Ctrl+P") + "                        " +
			pal.prose.Render("Open Command Palette"),
	}
	return paintSurfaceBox(strings.Join(lines, "\n"), pal.colors.BgCard, colWidth, 0, 1, proseGutterWidth)
}

func (m *Model) activeStructureSceneIdx() int {
	if m.snap == nil || len(m.snap.Scenes) == 0 {
		return 0
	}
	if m.state.View == ViewOutline {
		return clampIndex(m.state.OutlineIdx, len(m.snap.Scenes))
	}
	return clampIndex(m.state.SceneIdx, len(m.snap.Scenes))
}

func (m *Model) submitNewScene(title string) tea.Cmd {
	if !m.guardOrClearPausedDraftForForm() {
		return nil
	}
	if m.snap == nil || len(m.snap.Scenes) == 0 || m.projectRoot == "" {
		return nil
	}
	sIdx := m.activeStructureSceneIdx()
	sv := m.snap.Scenes[sIdx]
	if !m.acquireEditLease(sv.ChapterID) {
		return nil
	}
	proj, err := storage.OpenProject(m.projectRoot)
	if err != nil {
		m.releaseEditLease()
		m.state.StatusBanner = "open failed: " + err.Error()
		return nil
	}
	m.ensureSessionSnapshot(proj)
	inserted, err := proj.InsertSceneAfter(sv.ChapterID, sv.Scene.SceneInChap, title)
	if err != nil {
		m.releaseEditLease()
		m.state.StatusBanner = "new scene failed: " + err.Error()
		return nil
	}
	m.clearSnapCacheForChapter(sv.ChapterID)
	m.forceReloadSnapshot()
	if idx := m.snap.FindSceneIndex(inserted.ID); idx >= 0 {
		m.state.SceneIdx = idx
		m.state.OutlineIdx = idx
		m.state.ParaIdx = 0
	}
	m.state.View = ViewManuscript
	cmd := m.beginSceneDraft()
	if m.state.EditMode == EditSceneDraft {
		m.state.StatusBanner = "created scene " + inserted.ID
	}
	return cmd
}

func (m *Model) submitNewChapter(title string) tea.Cmd {
	if !m.guardOrClearPausedDraftForForm() {
		return nil
	}
	if m.projectRoot == "" {
		return nil
	}
	proj, err := storage.OpenProject(m.projectRoot)
	if err != nil {
		m.state.StatusBanner = "open failed: " + err.Error()
		return nil
	}
	m.ensureSessionSnapshot(proj)
	afterChID := ""
	if m.snap != nil && len(m.snap.Scenes) > 0 {
		sIdx := m.activeStructureSceneIdx()
		afterChID = m.snap.Scenes[sIdx].ChapterID
	}
	newChID, err := proj.InsertChapterAfter(afterChID, title)
	if err != nil {
		m.state.StatusBanner = "new chapter failed: " + err.Error()
		return nil
	}
	clear(m.snapCache)
	clear(m.baselineMentionsCache)
	m.forceReloadSnapshot()
	firstSceneID := fmt.Sprintf("%s#s1", newChID)
	if idx := m.snap.FindSceneIndex(firstSceneID); idx >= 0 {
		m.state.SceneIdx = idx
		m.state.OutlineIdx = idx
		m.state.ParaIdx = 0
	}
	m.state.View = ViewManuscript
	cmd := m.beginSceneDraft()
	if m.state.EditMode == EditSceneDraft {
		m.state.StatusBanner = "created chapter " + proj.Manifest.ChapterTitles[newChID]
	}
	return cmd
}

func (m *Model) submitRenameChapter(title string) {
	if !m.guardOrClearPausedDraftForForm() {
		return
	}
	if m.snap == nil || len(m.snap.Scenes) == 0 || m.projectRoot == "" {
		return
	}
	trimmed := strings.TrimSpace(title)
	if trimmed == "" {
		return
	}
	prevSceneIdx := m.state.SceneIdx
	prevOutlineIdx := m.state.OutlineIdx
	pIdx := m.state.ParaIdx
	sv := m.snap.Scenes[m.activeStructureSceneIdx()]
	proj, err := storage.OpenProject(m.projectRoot)
	if err != nil {
		m.state.StatusBanner = "open failed: " + err.Error()
		return
	}
	m.ensureSessionSnapshot(proj)
	if err := proj.RenameChapter(sv.ChapterID, trimmed); err != nil {
		m.state.StatusBanner = "rename chapter failed: " + err.Error()
		return
	}
	m.forceReloadSnapshot()
	m.state.SceneIdx = clampIndex(prevSceneIdx, len(m.snap.Scenes))
	m.state.OutlineIdx = clampIndex(prevOutlineIdx, len(m.snap.Scenes))
	m.state.ParaIdx = pIdx
	m.clampActiveParaIdx()
	m.state.StatusBanner = "renamed chapter: " + trimmed
}

func (m *Model) submitRenameScene(title string) {
	if !m.guardOrClearPausedDraftForForm() {
		return
	}
	if m.snap == nil || len(m.snap.Scenes) == 0 || m.projectRoot == "" {
		return
	}
	trimmed := strings.TrimSpace(title)
	prevSceneIdx := m.state.SceneIdx
	prevOutlineIdx := m.state.OutlineIdx
	pIdx := m.state.ParaIdx
	sv := m.snap.Scenes[m.activeStructureSceneIdx()]
	proj, err := storage.OpenProject(m.projectRoot)
	if err != nil {
		m.state.StatusBanner = "open failed: " + err.Error()
		return
	}
	m.ensureSessionSnapshot(proj)
	if err := proj.RenameScene(sv.ChapterID, sv.Scene.SceneInChap, trimmed); err != nil {
		m.state.StatusBanner = "rename scene failed: " + err.Error()
		return
	}
	m.forceReloadSnapshot()
	m.state.SceneIdx = clampIndex(prevSceneIdx, len(m.snap.Scenes))
	m.state.OutlineIdx = clampIndex(prevOutlineIdx, len(m.snap.Scenes))
	m.state.ParaIdx = pIdx
	m.clampActiveParaIdx()
	if trimmed == "" {
		m.state.StatusBanner = "cleared scene title"
		return
	}
	m.state.StatusBanner = "renamed scene: " + trimmed
}

type trailingSceneSheet struct {
	sheet     core.SceneSheet
	relOffset int
}

type draftSaveResult struct {
	targetSceneID  string
	extraScenes    int
	extraChapters  int
	renamedChapter bool
}

func (m *Model) commitManuscriptDraft() bool {
	editMode := m.state.EditMode
	rawVal := m.editor.Value()
	blocks, ok := m.parseAndValidateDraftBuffer(editMode, rawVal)
	if !ok {
		return false
	}
	if m.snap == nil || len(m.snap.Scenes) == 0 || m.projectRoot == "" {
		return false
	}
	sIdx := m.resolveDraftSceneIdx()
	sv := m.snap.Scenes[sIdx]
	proj, err := storage.OpenProject(m.projectRoot)
	if err != nil {
		m.state.StatusBanner = "open failed: " + err.Error()
		return false
	}
	ch, origScenes, scenePos, found := loadChapterAndScenePos(proj, sv.ChapterID, sv.Scene.SceneInChap)
	if !found {
		m.state.StatusBanner = "scene not found on disk"
		return false
	}
	m.ensureSessionSnapshot(proj)
	verReason := "studio-draft"
	if isSceneRewriteMode(editMode) {
		verReason = "studio-rewrite"
	}
	_, _ = snapshot.SaveChapterVersion(proj, ch.ID, verReason)

	origParaCount := len(ch.Scenes[scenePos].Paragraphs)
	origParaIdx := m.state.ParaIdx
	headParas, tailParas := splitSurroundingParagraphs(ch.Scenes[scenePos].Paragraphs, origParaIdx, editMode)
	extraScenes, extraChapters := countDraftSplits(blocks)

	targetSceneID, ok := m.persistDraftBlocks(proj, ch, origScenes, scenePos, blocks, headParas, tailParas)
	if !ok {
		return false
	}
	if blocks[0].HasExplicitTitle {
		if err := proj.RenameChapter(ch.ID, blocks[0].Title); err != nil {
			m.state.StatusBanner = "rename chapter failed: " + err.Error()
			return false
		}
	}
	_, _ = proj.RecalcWordCount()

	m.finishManuscriptDraftSave(editMode, origParaCount, origParaIdx, ch.ID, draftSaveResult{
		targetSceneID:  targetSceneID,
		extraScenes:    extraScenes,
		extraChapters:  extraChapters,
		renamedChapter: blocks[0].HasExplicitTitle,
	})
	return true
}

func (m *Model) parseAndValidateDraftBuffer(editMode EditKind, rawVal string) ([]storage.DraftChapter, bool) {
	if editMode == EditSceneClean && strings.TrimSpace(rawVal) == "" {
		m.state.StatusBanner = emptyCleanSaveBanner
		return nil, false
	}
	blocks, err := storage.ParseDraftBlocks(rawVal)
	if err != nil {
		m.state.StatusBanner = "parse failed: " + err.Error()
		return nil, false
	}
	if isFullSceneEditMode(editMode) {
		if isEmptyFullSceneDraft(blocks) {
			m.state.StatusBanner = emptySceneProseBanner
			return nil, false
		}
		return blocks, true
	}
	if len(blocks) == 0 {
		blocks = []storage.DraftChapter{{Scenes: []storage.DraftScene{{}}}}
	}
	return blocks, true
}

func isEmptyFullSceneDraft(blocks []storage.DraftChapter) bool {
	if len(blocks) == 0 {
		return true
	}
	return len(blocks) == 1 && !blocks[0].HasExplicitTitle &&
		len(blocks[0].Scenes) == 1 && blocks[0].Scenes[0].Title == "" &&
		len(blocks[0].Scenes[0].Paragraphs) == 0
}

func (m *Model) resolveDraftSceneIdx() int {
	sIdx := clampIndex(m.state.SceneIdx, len(m.snap.Scenes))
	if m.draftSceneID != "" {
		if idx := m.snap.FindSceneIndex(m.draftSceneID); idx >= 0 {
			sIdx = idx
		}
	}
	return sIdx
}

func splitSurroundingParagraphs(
	orig []core.Paragraph,
	curParaIdx int,
	editMode EditKind,
) ([]core.Paragraph, []core.Paragraph) {
	if isFullSceneEditMode(editMode) || len(orig) == 0 {
		return nil, nil
	}
	pIdx := clampIndex(curParaIdx, len(orig))
	switch editMode {
	case EditParagraph:
		return slices.Clone(orig[:pIdx]), slices.Clone(orig[pIdx+1:])
	case EditInsertBelow:
		return slices.Clone(orig[:pIdx+1]), slices.Clone(orig[pIdx+1:])
	case EditInsertAbove:
		return slices.Clone(orig[:pIdx]), slices.Clone(orig[pIdx:])
	case EditNone, EditScene, EditSceneClean, EditSceneDraft, EditBibleNote, EditSceneSheet,
		EditMatterProse, EditMatterNew, EditMatterMeta, EditChapterEpigraph:
		return nil, nil
	}
	return nil, nil
}

func countDraftSplits(blocks []storage.DraftChapter) (int, int) {
	extraChapters := max(0, len(blocks)-1)
	totalScenes := 0
	for _, b := range blocks {
		totalScenes += len(b.Scenes)
	}
	extraScenes := max(0, totalScenes-1-extraChapters)
	return extraScenes, extraChapters
}

func (m *Model) persistDraftBlocks(
	proj *storage.Project,
	ch core.Chapter,
	origScenes []core.Scene,
	scenePos int,
	blocks []storage.DraftChapter,
	headParas, tailParas []core.Paragraph,
) (string, bool) {
	author := attribution.ResolveAuthor(proj, "")
	if len(blocks) == 1 {
		return m.persistSingleChapterDraft(proj, ch, origScenes, scenePos, blocks[0], headParas, tailParas, author)
	}
	return m.persistMultiChapterDraft(proj, ch, origScenes, scenePos, blocks, headParas, tailParas, author)
}

func (m *Model) persistSingleChapterDraft(
	proj *storage.Project,
	ch core.Chapter,
	origScenes []core.Scene,
	scenePos int,
	block storage.DraftChapter,
	headParas, tailParas []core.Paragraph,
	author string,
) (string, bool) {
	beforePlain := origScenes[scenePos].PlainText
	beforeScenes := cloneScenesDeep(origScenes)
	beforeHash := ch.ContentHash
	beforeParaIdx := m.state.ParaIdx
	repScenes := buildDraftChapterScenes(
		ch.ID, ch.Number, block.Scenes, headParas, tailParas, origScenes[scenePos].Title,
	)

	updatedScenes := make([]core.Scene, 0, len(origScenes)-1+len(repScenes))
	updatedScenes = append(updatedScenes, origScenes[:scenePos]...)
	updatedScenes = append(updatedScenes, repScenes...)
	updatedScenes = append(updatedScenes, origScenes[scenePos+1:]...)
	renumberChapterScenes(ch.ID, ch.Number, updatedScenes)

	afterHash, err := proj.SaveChapter(ch.ID, updatedScenes)
	if err != nil {
		m.state.StatusBanner = "save failed: " + err.Error()
		return "", false
	}
	if err := updateSingleChapterSheets(proj, ch.ID, scenePos, block.Scenes); err != nil {
		m.state.StatusBanner = "save scene sheets failed: " + err.Error()
		return "", false
	}
	writtenSlice := updatedScenes[scenePos : scenePos+len(repScenes)]
	recordDraftSceneAttributions(proj, author, beforePlain, writtenSlice)
	lastWritten := writtenSlice[len(writtenSlice)-1]
	afterParaIdx := 0
	if len(lastWritten.Paragraphs) > 0 {
		afterParaIdx = clampIndex(beforeParaIdx, len(lastWritten.Paragraphs))
	}
	label := "edit"
	if isFullSceneEditMode(m.state.EditMode) {
		label = "rewrite"
	}
	m.manuscriptUndo.push(manuscriptUndoEntry{
		chapterID:     ch.ID,
		sceneID:       lastWritten.ID,
		sceneInChap:   lastWritten.SceneInChap,
		beforeScenes:  beforeScenes,
		afterScenes:   cloneScenesDeep(updatedScenes),
		beforeHash:    beforeHash,
		afterHash:     afterHash,
		beforeParaIdx: beforeParaIdx,
		afterParaIdx:  afterParaIdx,
		label:         label,
	})
	return lastWritten.ID, true
}

func (m *Model) persistMultiChapterDraft(
	proj *storage.Project,
	ch core.Chapter,
	origScenes []core.Scene,
	scenePos int,
	blocks []storage.DraftChapter,
	headParas, tailParas []core.Paragraph,
	author string,
) (string, bool) {
	beforePlain := origScenes[scenePos].PlainText
	trailingScenes := slices.Clone(origScenes[scenePos+1:])
	origSheets, err := proj.LoadSceneSheets(ch.ID)
	if err != nil {
		m.state.StatusBanner = "load scene sheets failed: " + err.Error()
		return "", false
	}
	keptSheets, trailingSheets := partitionChapterSheets(origSheets, scenePos+1)

	repScenes := buildDraftChapterScenes(
		ch.ID, ch.Number, blocks[0].Scenes, headParas, nil, origScenes[scenePos].Title,
	)
	ch0Scenes := make([]core.Scene, 0, scenePos+len(repScenes))
	ch0Scenes = append(ch0Scenes, origScenes[:scenePos]...)
	ch0Scenes = append(ch0Scenes, repScenes...)
	renumberChapterScenes(ch.ID, ch.Number, ch0Scenes)

	// Persist newly created chapter blocks (including migrated trailing scenes/sheets)
	// BEFORE truncating ch.ID so a write failure never leaves ch.ID truncated on disk.
	prevChID := ch.ID
	focusSceneID := ch0Scenes[len(ch0Scenes)-1].ID
	for bIdx := 1; bIdx < len(blocks); bIdx++ {
		isLast := bIdx == len(blocks)-1
		var blockTailParas []core.Paragraph
		var blockTrailingScenes []core.Scene
		var blockTrailingSheets []trailingSceneSheet
		if isLast {
			blockTailParas = tailParas
			blockTrailingScenes = trailingScenes
			blockTrailingSheets = trailingSheets
		}
		newChID, lastWrittenID, ok := m.appendDraftChapterBlock(
			proj,
			prevChID,
			blocks[bIdx],
			blockTailParas,
			blockTrailingScenes,
			blockTrailingSheets,
			beforePlain,
			author,
		)
		if !ok {
			return "", false
		}
		prevChID = newChID
		focusSceneID = lastWrittenID
	}

	if _, err := proj.SaveChapter(ch.ID, ch0Scenes); err != nil {
		m.state.StatusBanner = "save failed: " + err.Error()
		return "", false
	}
	keptSheets, titlesApplied := applyDraftSceneTitlesToSheets(keptSheets, ch.ID, scenePos+1, blocks[0].Scenes)
	if len(origSheets) > 0 || titlesApplied {
		if err := proj.SaveSceneSheets(ch.ID, keptSheets); err != nil {
			m.state.StatusBanner = "save scene sheets failed: " + err.Error()
			return "", false
		}
	}
	recordDraftSceneAttributions(proj, author, beforePlain, ch0Scenes[scenePos:scenePos+len(repScenes)])
	return focusSceneID, true
}

func (m *Model) appendDraftChapterBlock(
	proj *storage.Project,
	afterChID string,
	block storage.DraftChapter,
	tailParas []core.Paragraph,
	trailingScenes []core.Scene,
	trailingSheets []trailingSceneSheet,
	beforePlain string,
	author string,
) (string, string, bool) {
	newChID, err := proj.InsertChapterAfter(afterChID, block.Title)
	if err != nil {
		m.state.StatusBanner = "new chapter failed: " + err.Error()
		return "", "", false
	}
	newChNum := slices.Index(proj.Manifest.ChapterOrder, newChID) + 1
	writtenScenes := buildDraftChapterScenes(newChID, newChNum, block.Scenes, nil, tailParas, "")
	writtenCount := len(writtenScenes)

	allScenes := make([]core.Scene, 0, writtenCount+len(trailingScenes))
	allScenes = append(allScenes, writtenScenes...)
	allScenes = append(allScenes, trailingScenes...)
	renumberChapterScenes(newChID, newChNum, allScenes)

	if _, err := proj.SaveChapter(newChID, allScenes); err != nil {
		m.state.StatusBanner = "save failed: " + err.Error()
		return "", "", false
	}

	newSheets, _ := applyDraftSceneTitlesToSheets(nil, newChID, 1, block.Scenes)
	for _, ts := range trailingSheets {
		migrated := ts.sheet
		migrated.ChapterID = newChID
		migrated.SceneInChap = writtenCount + 1 + ts.relOffset
		migrated.ID = fmt.Sprintf("%s#s%d", newChID, migrated.SceneInChap)
		newSheets = append(newSheets, migrated)
	}
	if len(newSheets) > 0 {
		if err := proj.SaveSceneSheets(newChID, newSheets); err != nil {
			m.state.StatusBanner = "save scene sheets failed: " + err.Error()
			return "", "", false
		}
	}

	recordDraftSceneAttributions(proj, author, beforePlain, allScenes[:writtenCount])
	focusSceneID := fmt.Sprintf("%s#s%d", newChID, max(1, writtenCount))
	return newChID, focusSceneID, true
}

func buildDraftChapterScenes(
	chID string,
	chNum int,
	draftScenes []storage.DraftScene,
	headParas, tailParas []core.Paragraph,
	fallbackFirstTitle string,
) []core.Scene {
	if len(draftScenes) == 0 {
		draftScenes = []storage.DraftScene{{}}
	}
	out := make([]core.Scene, 0, len(draftScenes))
	for i, ds := range draftScenes {
		var paras []core.Paragraph
		if i == 0 && len(headParas) > 0 {
			paras = append(paras, headParas...)
		}
		paras = append(paras, ds.Paragraphs...)
		if i == len(draftScenes)-1 && len(tailParas) > 0 {
			paras = append(paras, tailParas...)
		}
		title := ds.Title
		if i == 0 && title == "" {
			title = fallbackFirstTitle
		}
		out = append(out, buildSceneFromParagraphs(chID, chNum, i+1, title, paras))
	}
	return out
}

func buildSceneFromParagraphs(
	chID string,
	chNum, scInChap int,
	title string,
	paras []core.Paragraph,
) core.Scene {
	cloned := slices.Clone(paras)
	for i := range cloned {
		cloned[i].Index = i
	}
	plain := joinParagraphsPlain(cloned)
	return core.Scene{
		ID:          fmt.Sprintf("%s#s%d", chID, scInChap),
		ChapterID:   chID,
		ChapterNum:  chNum,
		SceneInChap: scInChap,
		Title:       title,
		Paragraphs:  cloned,
		PlainText:   plain,
		HTML:        joinParagraphsHTML(cloned),
		WordCount:   storage.CountWords(plain),
	}
}

func renumberChapterScenes(chID string, chNum int, scenes []core.Scene) {
	for i := range scenes {
		scenes[i].ChapterID = chID
		scenes[i].ChapterNum = chNum
		scenes[i].SceneInChap = i + 1
		scenes[i].ID = fmt.Sprintf("%s#s%d", chID, i+1)
	}
}

func updateSingleChapterSheets(
	proj *storage.Project,
	chID string,
	scenePos int,
	draftScenes []storage.DraftScene,
) error {
	sheets, err := proj.LoadSceneSheets(chID)
	if err != nil {
		return err
	}
	delta := len(draftScenes) - 1
	changed := false
	if delta > 0 {
		for i := range sheets {
			if sheets[i].SceneInChap > scenePos+1 {
				sheets[i].SceneInChap += delta
				sheets[i].ID = fmt.Sprintf("%s#s%d", chID, sheets[i].SceneInChap)
				changed = true
			}
		}
	}
	sheets, titlesChanged := applyDraftSceneTitlesToSheets(sheets, chID, scenePos+1, draftScenes)
	if !changed && !titlesChanged {
		return nil
	}
	return proj.SaveSceneSheets(chID, sheets)
}

func partitionChapterSheets(sheets []core.SceneSheet, splitSceneNum int) ([]core.SceneSheet, []trailingSceneSheet) {
	var kept []core.SceneSheet
	var trailing []trailingSceneSheet
	for _, sh := range sheets {
		if sh.SceneInChap <= splitSceneNum {
			kept = append(kept, sh)
			continue
		}
		trailing = append(trailing, trailingSceneSheet{
			sheet:     sh,
			relOffset: sh.SceneInChap - (splitSceneNum + 1),
		})
	}
	return kept, trailing
}

func applyDraftSceneTitlesToSheets(
	sheets []core.SceneSheet,
	chID string,
	startSceneNum int,
	draftScenes []storage.DraftScene,
) ([]core.SceneSheet, bool) {
	changed := false
	for i, ds := range draftScenes {
		title := strings.TrimSpace(ds.Title)
		if title == "" {
			continue
		}
		scNum := startSceneNum + i
		updated := false
		for j := range sheets {
			if sheets[j].SceneInChap == scNum {
				sheets[j].Title = title
				sheets[j].ID = fmt.Sprintf("%s#s%d", chID, scNum)
				updated = true
				break
			}
		}
		if !updated {
			sheets = append(sheets, core.SceneSheet{
				ID:          fmt.Sprintf("%s#s%d", chID, scNum),
				ChapterID:   chID,
				SceneInChap: scNum,
				Title:       title,
			})
		}
		changed = true
	}
	return sheets, changed
}

func recordDraftSceneAttributions(proj *storage.Project, author, beforePlain string, written []core.Scene) {
	for _, sc := range written {
		_, _ = attribution.RecordDiff(proj, sc.ID, beforePlain, sc.PlainText, author, "studio", attribution.ModeHuman)
	}
}

func (m *Model) finishManuscriptDraftSave(
	editMode EditKind,
	origParaCount, origParaIdx int,
	origChapterID string,
	res draftSaveResult,
) {
	m.editor.Blur()
	m.editor.Placeholder = ""
	m.releaseEditLease()
	m.clearManuscriptEditorState()
	m.state.Mode = ModeNormal
	if res.extraChapters > 0 {
		clear(m.snapCache)
		clear(m.baselineMentionsCache)
	} else {
		m.clearSnapCacheForChapter(origChapterID)
	}
	m.forceReloadSnapshot()

	if idx := m.snap.FindSceneIndex(res.targetSceneID); idx >= 0 {
		m.state.SceneIdx = idx
		m.state.OutlineIdx = idx
	}
	hasSplit := res.extraScenes > 0 || res.extraChapters > 0
	if hasSplit {
		m.state.ParaIdx = 0
	} else {
		m.state.ParaIdx = computePostSaveParaIdx(editMode, origParaCount, origParaIdx, m.activeSceneParaCount())
	}
	m.clampActiveParaIdx()
	m.refreshRefBaseline()
	if len(m.snap.Scenes) > 0 {
		sv := m.snap.Scenes[clampIndex(m.state.SceneIdx, len(m.snap.Scenes))]
		m.state.StatusBanner = formatDraftSaveBanner(editMode, sv, m.state.ParaIdx, res)
	}
	m.keepManuscriptCursorVisible()
	m.broadcastFocus()
}

func (m *Model) activeSceneParaCount() int {
	if m.snap == nil || len(m.snap.Scenes) == 0 {
		return 0
	}
	return len(m.snap.Scenes[clampIndex(m.state.SceneIdx, len(m.snap.Scenes))].Scene.Paragraphs)
}

func computePostSaveParaIdx(editMode EditKind, origParaCount, origParaIdx, newParaCount int) int {
	if newParaCount <= 0 {
		return 0
	}
	switch editMode {
	case EditInsertBelow:
		if origParaCount == 0 {
			return 0
		}
		return clampIndex(origParaIdx+1, newParaCount)
	case EditParagraph, EditInsertAbove, EditScene, EditSceneClean, EditSceneDraft:
		return clampIndex(origParaIdx, newParaCount)
	case EditNone, EditBibleNote, EditSceneSheet,
		EditMatterProse, EditMatterNew, EditMatterMeta, EditChapterEpigraph:
		return clampIndex(origParaIdx, newParaCount)
	}
	return 0
}

func formatDraftSaveBanner(editMode EditKind, sv SceneViewData, paraIdx int, res draftSaveResult) string {
	var extras []string
	if res.extraScenes > 0 {
		extras = append(extras, pluralizeDraftUnit(res.extraScenes, "scene"))
	}
	if res.extraChapters > 0 {
		extras = append(extras, pluralizeDraftUnit(res.extraChapters, "chapter"))
	}
	if len(extras) > 0 {
		return fmt.Sprintf("Saved Sc %d.%d (%s)", sv.ChapterNum, sv.Scene.SceneInChap, strings.Join(extras, ", "))
	}
	if !isFullSceneEditMode(editMode) && len(sv.Scene.Paragraphs) > 0 {
		return fmt.Sprintf("Saved ¶%d (Sc %d.%d)", paraIdx+1, sv.ChapterNum, sv.Scene.SceneInChap)
	}
	if res.renamedChapter {
		return fmt.Sprintf("Saved Sc %d.%d (renamed ch)", sv.ChapterNum, sv.Scene.SceneInChap)
	}
	return fmt.Sprintf("Saved Sc %d.%d", sv.ChapterNum, sv.Scene.SceneInChap)
}
