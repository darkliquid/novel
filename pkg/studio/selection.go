package studio

import (
	"fmt"
	"slices"
	"strings"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	lipgloss "charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/rivo/uniseg"

	"github.com/darkliquid/novel/pkg/attribution"
	"github.com/darkliquid/novel/pkg/core"
	"github.com/darkliquid/novel/pkg/snapshot"
	"github.com/darkliquid/novel/pkg/storage"
)

const (
	manuscriptUndoCap    = 32
	refReadOnlyCutBanner = "Reference baseline is read-only — press y to copy"
	nothingToUndoBanner  = "nothing to undo"
	nothingToRedoBanner  = "nothing to redo"
	noParaToCutBanner    = "no paragraph to cut"
)

type manuscriptUndoEntry struct {
	chapterID     string
	sceneID       string
	sceneInChap   int
	beforeScenes  []core.Scene
	afterScenes   []core.Scene
	beforeHash    string
	afterHash     string
	beforeParaIdx int
	afterParaIdx  int
	label         string
}

type manuscriptUndoStack struct {
	undo []manuscriptUndoEntry
	redo []manuscriptUndoEntry
}

func (s *manuscriptUndoStack) push(e manuscriptUndoEntry) {
	if len(s.redo) > 0 {
		clear(s.redo)
		s.redo = s.redo[:0]
	}
	s.undo = append(s.undo, e)
	if len(s.undo) > manuscriptUndoCap {
		excess := len(s.undo) - manuscriptUndoCap
		copy(s.undo, s.undo[excess:])
		clear(s.undo[manuscriptUndoCap:])
		s.undo = s.undo[:manuscriptUndoCap]
	}
}

func (s *manuscriptUndoStack) pruneChapter(chapterID, currentHash string) {
	if chapterID == "" {
		return
	}
	s.undo = pruneUndoSlice(s.undo, chapterID, currentHash, true)
	s.redo = pruneUndoSlice(s.redo, chapterID, currentHash, false)
}

func pruneUndoSlice(
	entries []manuscriptUndoEntry,
	chapterID, currentHash string,
	isUndo bool,
) []manuscriptUndoEntry {
	if len(entries) == 0 {
		return entries
	}
	keep := make([]bool, len(entries))
	expected := currentHash
	for i := len(entries) - 1; i >= 0; i-- {
		e := entries[i]
		if e.chapterID != chapterID {
			keep[i] = true
			continue
		}
		if expected == "" {
			continue
		}
		if isUndo {
			if e.afterHash == expected {
				keep[i] = true
				expected = e.beforeHash
			} else {
				expected = ""
			}
			continue
		}
		if e.beforeHash == expected {
			keep[i] = true
			expected = e.afterHash
		} else {
			expected = ""
		}
	}
	w := 0
	for i, e := range entries {
		if keep[i] {
			entries[w] = e
			w++
		}
	}
	if w < len(entries) {
		clear(entries[w:])
		return entries[:w]
	}
	return entries
}

func cloneScenesDeep(in []core.Scene) []core.Scene {
	if len(in) == 0 {
		return nil
	}
	out := make([]core.Scene, len(in))
	for i, sc := range in {
		cloned := sc
		if len(sc.Paragraphs) > 0 {
			cloned.Paragraphs = slices.Clone(sc.Paragraphs)
			for j := range cloned.Paragraphs {
				cloned.Paragraphs[j].EntityRefs = slices.Clone(cloned.Paragraphs[j].EntityRefs)
			}
		}
		out[i] = cloned
	}
	return out
}

func serializeParagraphsMarkdown(paras []core.Paragraph) string {
	parts := make([]string, 0, len(paras))
	for _, p := range paras {
		md := storage.HTMLParaToMarkdown(p.HTML)
		if strings.TrimSpace(md) == "" {
			md = p.PlainText
		}
		if strings.TrimSpace(md) != "" {
			parts = append(parts, md)
		}
	}
	return strings.Join(parts, "\n\n")
}

func visualSelectionRange(st ViewState, isRef bool, totalParas int) (int, int, bool) {
	if !st.VisualActive || totalParas <= 0 {
		return 0, 0, false
	}
	cursor := st.ParaIdx
	if isRef {
		cursor = st.RefParaIdx
	}
	a := clampIndex(st.VisualAnchorPara, totalParas)
	b := clampIndex(cursor, totalParas)
	if a > b {
		a, b = b, a
	}
	return a, b, true
}

func (m *Model) exitVisualMode() {
	if !m.state.VisualActive && m.state.VisualAnchorPara == 0 {
		return
	}
	m.state.VisualActive = false
	m.state.VisualAnchorPara = 0
	m.syncMode()
}

func (m *Model) enterOrToggleVisualMode() {
	m.clearCanvasSelection()
	if m.state.VisualActive {
		m.exitVisualMode()
		m.state.StatusBanner = ""
		return
	}
	if m.isRefPaneFocused() {
		if m.state.RefTab != RefTabProse || !m.state.RefResolved.HasScene ||
			len(m.state.RefResolved.Scene.Paragraphs) == 0 {
			return
		}
		pIdx := clampIndex(m.state.RefParaIdx, len(m.state.RefResolved.Scene.Paragraphs))
		m.state.RefParaIdx = pIdx
		m.state.VisualAnchorPara = pIdx
		m.state.VisualActive = true
		m.state.StatusBanner = ""
		m.syncMode()
		return
	}
	if m.state.View != ViewManuscript || m.state.EditMode != EditNone ||
		m.snap == nil || len(m.snap.Scenes) == 0 {
		return
	}
	sv := m.snap.Scenes[clampIndex(m.state.SceneIdx, len(m.snap.Scenes))]
	if len(sv.Scene.Paragraphs) == 0 {
		return
	}
	pIdx := clampIndex(m.state.ParaIdx, len(sv.Scene.Paragraphs))
	m.state.QuickReview = false
	m.state.ParaIdx = pIdx
	m.state.VisualAnchorPara = pIdx
	m.state.VisualActive = true
	m.state.StatusBanner = ""
	m.syncMode()
}

func (m *Model) handleVisualModeKey(msg tea.KeyPressMsg) tea.Cmd {
	tok := normalizeKeyToken(msg.String())
	switch {
	case tok == keyNameEsc || key.Matches(msg, m.keys.EnterVisual):
		m.exitVisualMode()
		m.state.StatusBanner = ""
		return nil
	case key.Matches(msg, m.keys.YankPara) || tok == "y":
		return m.yankActiveSelection()
	case key.Matches(msg, m.keys.YankScene) || tok == "Y":
		return m.yankActiveSceneOrNote()
	case key.Matches(msg, m.keys.CutPara) || tok == "d" || tok == "x":
		return m.cutActiveSelection()
	case key.Matches(msg, m.keys.PasteBelow) || tok == "p":
		return m.pasteIntoManuscript(false)
	case key.Matches(msg, m.keys.PasteAbove) || tok == "P":
		return m.pasteIntoManuscript(true)
	case key.Matches(msg, m.keys.Help):
		return m.executeActionID(actionHelp)
	}
	if m.isRefPaneFocused() {
		m.handleVisualRefMotion(tok)
		return nil
	}
	return m.handleVisualManuscriptMotion(msg)
}

func (m *Model) handleVisualRefMotion(tok string) {
	switch tok {
	case keyNameCtrlJ, keyNameAltDown:
		m.scrollRefPane(1)
		return
	case keyNameCtrlK, keyNameAltUp:
		m.scrollRefPane(-1)
		return
	}
	delta, edge, ok := parseRefScrollMotion(tok)
	if !ok {
		return
	}
	m.state.StatusBanner = ""
	if m.state.RefTab == RefTabProse && m.state.RefResolved.HasScene &&
		len(m.state.RefResolved.Scene.Paragraphs) > 0 {
		m.moveRefProsePara(delta, edge)
	}
}

func (m *Model) handleVisualManuscriptMotion(msg tea.KeyPressMsg) tea.Cmd {
	if key.Matches(msg, m.keys.LineDown, m.keys.LineUp) {
		return m.handleLineScrollKey(msg)
	}
	if !m.isMovementKey(msg) {
		return nil
	}
	m.state.StatusBanner = ""
	delta, scope := m.parseMovementKey(msg)
	switch scope {
	case scopePara, scopePage:
		m.stepVisualManuscriptPara(delta)
	case scopeSceneEdge:
		m.jumpParaEdge(delta)
	case scopeScene, scopeChapter, scopeAct, scopeNovelEdge:
		m.exitVisualMode()
		m.moveManuscriptCursor(delta, scope)
	}
	m.keepManuscriptCursorVisible()
	m.broadcastFocus()
	return nil
}

func (m *Model) stepVisualManuscriptPara(delta int) {
	if m.snap == nil || len(m.snap.Scenes) == 0 {
		return
	}
	sv := m.snap.Scenes[clampIndex(m.state.SceneIdx, len(m.snap.Scenes))]
	if len(sv.Scene.Paragraphs) == 0 {
		return
	}
	m.state.ParaIdx = clampIndex(m.state.ParaIdx+delta, len(sv.Scene.Paragraphs))
	m.alignRefScrollIfSynced()
}

func (m *Model) yankActiveSelection() tea.Cmd {
	if m.isRefPaneFocused() {
		return m.yankRefSelection()
	}
	if m.state.View == ViewBible {
		return m.yankActiveBibleNote(false)
	}
	if m.state.View != ViewManuscript || m.snap == nil || len(m.snap.Scenes) == 0 {
		m.exitVisualMode()
		return nil
	}
	sv := m.snap.Scenes[clampIndex(m.state.SceneIdx, len(m.snap.Scenes))]
	paras := sv.Scene.Paragraphs
	if len(paras) == 0 {
		m.exitVisualMode()
		return nil
	}
	start, end := m.resolveParaRange(false, len(paras))
	text := serializeParagraphsMarkdown(paras[start : end+1])
	m.exitVisualMode()
	if text == "" {
		return nil
	}
	cmd := m.activeClipboard().Copy(text)
	m.state.StatusBanner = fmt.Sprintf("Copied %d paragraph(s) (%s)", end-start+1, formatTextMeasure(text))
	return cmd
}

func (m *Model) yankRefSelection() tea.Cmd {
	if m.state.RefTab != RefTabProse || !m.state.RefResolved.HasScene ||
		len(m.state.RefResolved.Scene.Paragraphs) == 0 {
		m.exitVisualMode()
		return nil
	}
	paras := m.state.RefResolved.Scene.Paragraphs
	start, end := m.resolveParaRange(true, len(paras))
	text := serializeParagraphsMarkdown(paras[start : end+1])
	m.exitVisualMode()
	if text == "" {
		return nil
	}
	cmd := m.activeClipboard().Copy(text)
	m.state.StatusBanner = fmt.Sprintf("Copied %d paragraph(s) (%s)", end-start+1, formatTextMeasure(text))
	return cmd
}

func (m *Model) yankActiveSceneOrNote() tea.Cmd {
	if m.isRefPaneFocused() {
		m.exitVisualMode()
		if !m.state.RefResolved.HasScene || len(m.state.RefResolved.Scene.Paragraphs) == 0 {
			return nil
		}
		text := serializeParagraphsMarkdown(m.state.RefResolved.Scene.Paragraphs)
		if text == "" {
			return nil
		}
		cmd := m.activeClipboard().Copy(text)
		m.state.StatusBanner = fmt.Sprintf("Copied baseline scene (%s)", formatTextMeasure(text))
		return cmd
	}
	if m.state.View == ViewBible {
		return m.yankActiveBibleNote(true)
	}
	m.exitVisualMode()
	if m.state.View != ViewManuscript || m.snap == nil || len(m.snap.Scenes) == 0 {
		return nil
	}
	sv := m.snap.Scenes[clampIndex(m.state.SceneIdx, len(m.snap.Scenes))]
	text := serializeParagraphsMarkdown(sv.Scene.Paragraphs)
	if text == "" {
		return nil
	}
	cmd := m.activeClipboard().Copy(text)
	m.state.StatusBanner = fmt.Sprintf("Copied scene (%s)", formatTextMeasure(text))
	return cmd
}

func (m *Model) yankActiveBibleNote(full bool) tea.Cmd {
	if m.snap == nil || len(m.snap.Notes) == 0 {
		return nil
	}
	note := m.snap.Notes[clampIndex(m.state.NoteIdx, len(m.snap.Notes))]
	body := strings.TrimSpace(note.Body)
	var text string
	if full {
		header := fmt.Sprintf("# %s (%s)", nonEmpty(note.Title, note.ID), note.Type)
		if body != "" {
			text = header + "\n\n" + body
		} else {
			text = header
		}
	} else {
		text = body
	}
	if text == "" {
		m.state.StatusBanner = "note body is empty"
		return nil
	}
	cmd := m.activeClipboard().Copy(text)
	m.state.StatusBanner = formatCopiedBanner(text)
	return cmd
}

func (m *Model) resolveParaRange(isRef bool, totalParas int) (int, int) {
	if start, end, ok := visualSelectionRange(m.state, isRef, totalParas); ok {
		return start, end
	}
	cursor := m.state.ParaIdx
	if isRef {
		cursor = m.state.RefParaIdx
	}
	pIdx := clampIndex(cursor, totalParas)
	return pIdx, pIdx
}

func (m *Model) guardOrClearPausedDraftForMutation() bool {
	if m.hasDirtySceneRewrite() {
		m.state.StatusBanner = dirtyRewriteGuardBanner
		return false
	}
	if m.state.DraftPaused && isSceneRewriteMode(m.state.EditMode) {
		m.discardSceneRewrite()
		return true
	}
	return m.state.EditMode == EditNone
}

func (m *Model) cutActiveSelection() tea.Cmd {
	if m.isRefPaneFocused() {
		m.exitVisualMode()
		m.state.StatusBanner = refReadOnlyCutBanner
		return nil
	}
	if m.state.View != ViewManuscript {
		m.exitVisualMode()
		return nil
	}
	if !m.guardOrClearPausedDraftForMutation() {
		m.exitVisualMode()
		return nil
	}
	if m.snap == nil || len(m.snap.Scenes) == 0 || m.projectRoot == "" {
		m.exitVisualMode()
		return nil
	}
	sIdx := clampIndex(m.state.SceneIdx, len(m.snap.Scenes))
	paras := m.snap.Scenes[sIdx].Scene.Paragraphs
	if len(paras) == 0 {
		m.exitVisualMode()
		m.state.StatusBanner = noParaToCutBanner
		return nil
	}
	start, end := m.resolveParaRange(false, len(paras))
	cutCount := end - start + 1
	cutText := serializeParagraphsMarkdown(paras[start : end+1])

	remaining := make([]core.Paragraph, 0, len(paras)-cutCount)
	remaining = append(remaining, paras[:start]...)
	remaining = append(remaining, paras[end+1:]...)
	for i := range remaining {
		remaining[i].Index = i
	}
	nextParaIdx := 0
	if len(remaining) > 0 {
		nextParaIdx = clampIndex(start, len(remaining))
	}
	m.exitVisualMode()
	if !m.applySceneParagraphMutation(sIdx, remaining, nextParaIdx, "cut") {
		return nil
	}
	cmd := m.activeClipboard().Copy(cutText)
	m.state.StatusBanner = fmt.Sprintf("Cut %d paragraph(s) (u to undo)", cutCount)
	return cmd
}

func (m *Model) pasteIntoManuscript(above bool) tea.Cmd {
	if m.isRefPaneFocused() {
		m.exitVisualMode()
		m.state.StatusBanner = refReadOnlyCutBanner
		return nil
	}
	if m.state.View != ViewManuscript {
		m.exitVisualMode()
		return nil
	}
	if !m.guardOrClearPausedDraftForMutation() {
		m.exitVisualMode()
		return nil
	}
	text, err := m.activeClipboard().Read()
	if err != nil || strings.TrimSpace(text) == "" {
		m.exitVisualMode()
		m.state.StatusBanner = clipboardEmptyBanner
		return nil
	}
	return m.pasteTextIntoManuscript(text, above)
}

func (m *Model) pasteTextIntoManuscript(text string, above bool) tea.Cmd {
	if m.isRefPaneFocused() {
		m.exitVisualMode()
		m.state.StatusBanner = refReadOnlyCutBanner
		return nil
	}
	if m.state.View != ViewManuscript {
		m.exitVisualMode()
		return nil
	}
	if !m.guardOrClearPausedDraftForMutation() {
		m.exitVisualMode()
		return nil
	}
	if m.snap == nil || len(m.snap.Scenes) == 0 || m.projectRoot == "" {
		m.exitVisualMode()
		return nil
	}
	parsed, err := storage.ParseMarkdownParagraphs(sanitizeClipboardText(text))
	if err != nil {
		m.exitVisualMode()
		m.state.StatusBanner = "parse failed: " + err.Error()
		return nil
	}
	if len(parsed) == 0 {
		m.exitVisualMode()
		m.state.StatusBanner = clipboardEmptyBanner
		return nil
	}
	sIdx := clampIndex(m.state.SceneIdx, len(m.snap.Scenes))
	existing := m.snap.Scenes[sIdx].Scene.Paragraphs
	updated, nextParaIdx := splicePastedParagraphs(existing, m.state, parsed, above)
	m.exitVisualMode()
	if !m.applySceneParagraphMutation(sIdx, updated, nextParaIdx, "paste") {
		return nil
	}
	m.state.StatusBanner = fmt.Sprintf("Pasted %d paragraph(s) (u to undo)", len(parsed))
	return nil
}

func splicePastedParagraphs(
	existing []core.Paragraph,
	st ViewState,
	parsed []core.Paragraph,
	above bool,
) ([]core.Paragraph, int) {
	var out []core.Paragraph
	var nextFocus int
	switch {
	case len(existing) == 0:
		out = slices.Clone(parsed)
		nextFocus = 0
	default:
		if start, end, ok := visualSelectionRange(st, false, len(existing)); ok {
			out = make([]core.Paragraph, 0, len(existing)-(end-start+1)+len(parsed))
			out = append(out, existing[:start]...)
			out = append(out, parsed...)
			out = append(out, existing[end+1:]...)
			nextFocus = start
		} else if above {
			pIdx := clampIndex(st.ParaIdx, len(existing))
			out = make([]core.Paragraph, 0, len(existing)+len(parsed))
			out = append(out, existing[:pIdx]...)
			out = append(out, parsed...)
			out = append(out, existing[pIdx:]...)
			nextFocus = pIdx
		} else {
			pIdx := clampIndex(st.ParaIdx, len(existing))
			out = make([]core.Paragraph, 0, len(existing)+len(parsed))
			out = append(out, existing[:pIdx+1]...)
			out = append(out, parsed...)
			out = append(out, existing[pIdx+1:]...)
			nextFocus = pIdx + 1
		}
	}
	for i := range out {
		out[i].Index = i
	}
	if len(out) == 0 {
		return out, 0
	}
	return out, clampIndex(nextFocus, len(out))
}

func (m *Model) applySceneParagraphMutation(
	sceneIdx int,
	updatedParas []core.Paragraph,
	nextParaIdx int,
	label string,
) bool {
	if m.snap == nil || len(m.snap.Scenes) == 0 || m.projectRoot == "" {
		return false
	}
	sIdx := clampIndex(sceneIdx, len(m.snap.Scenes))
	sv := m.snap.Scenes[sIdx]
	if !m.acquireEditLease(sv.ChapterID) {
		return false
	}
	defer m.releaseEditLease()

	m.capturePreEditChapter(sv.ChapterID)
	proj, err := storage.OpenProject(m.projectRoot)
	if err != nil {
		m.state.StatusBanner = "open failed: " + err.Error()
		return false
	}
	ch, scenes, scenePos, ok := loadChapterAndScenePos(proj, sv.ChapterID, sv.Scene.SceneInChap)
	if !ok {
		m.state.StatusBanner = "scene not found on disk"
		return false
	}
	beforeScenes := cloneScenesDeep(scenes)
	beforeHash := ch.ContentHash
	beforeParaIdx := m.state.ParaIdx
	beforePlain := scenes[scenePos].PlainText

	m.ensureSessionSnapshot(proj)
	_, _ = snapshot.SaveChapterVersion(proj, sv.ChapterID, "studio-"+label)

	reindexed := slices.Clone(updatedParas)
	for i := range reindexed {
		reindexed[i].Index = i
	}
	scenes[scenePos].Paragraphs = reindexed
	scenes[scenePos].PlainText = joinParagraphsPlain(reindexed)
	scenes[scenePos].HTML = joinParagraphsHTML(reindexed)
	scenes[scenePos].WordCount = storage.CountWords(scenes[scenePos].PlainText)

	afterHash, err := proj.SaveChapter(ch.ID, scenes)
	if err != nil {
		m.state.StatusBanner = "save failed: " + err.Error()
		return false
	}
	_, _ = proj.RecalcWordCount()

	author := attribution.ResolveAuthor(proj, "")
	_, _ = attribution.RecordDiff(
		proj,
		scenes[scenePos].ID,
		beforePlain,
		scenes[scenePos].PlainText,
		author,
		"studio",
		attribution.ModeHuman,
	)

	clampedNext := 0
	if len(reindexed) > 0 {
		clampedNext = clampIndex(nextParaIdx, len(reindexed))
	}
	m.manuscriptUndo.push(manuscriptUndoEntry{
		chapterID:     ch.ID,
		sceneID:       scenes[scenePos].ID,
		sceneInChap:   sv.Scene.SceneInChap,
		beforeScenes:  beforeScenes,
		afterScenes:   cloneScenesDeep(scenes),
		beforeHash:    beforeHash,
		afterHash:     afterHash,
		beforeParaIdx: beforeParaIdx,
		afterParaIdx:  clampedNext,
		label:         label,
	})

	m.clearSnapCacheForChapter(ch.ID)
	m.clearCanvasSelection()
	m.forceReloadSnapshot()
	m.state.SceneIdx = clampIndex(sIdx, len(m.snap.Scenes))
	m.state.OutlineIdx = m.state.SceneIdx
	m.state.ParaIdx = clampedNext
	m.clampActiveParaIdx()
	m.refreshRefBaseline()
	m.realignOrClampRefScroll()
	m.keepManuscriptCursorVisible()
	m.broadcastFocus()
	return true
}

func (m *Model) undoManuscriptEdit() {
	m.applyManuscriptUndoRedo(true)
}

func (m *Model) redoManuscriptEdit() {
	m.applyManuscriptUndoRedo(false)
}

type undoRedoAttempt int

const (
	undoRedoEmpty undoRedoAttempt = iota
	undoRedoPruned
	undoRedoCommitted
	undoRedoAborted
)

func (m *Model) applyManuscriptUndoRedo(isUndo bool) {
	if !m.guardOrClearPausedDraftForMutation() {
		return
	}
	if m.snap == nil || m.projectRoot == "" {
		return
	}
	m.exitVisualMode()

	for {
		switch m.tryCommitTopUndoRedo(isUndo) {
		case undoRedoPruned:
			continue
		case undoRedoEmpty:
			if isUndo {
				m.state.StatusBanner = nothingToUndoBanner
			} else {
				m.state.StatusBanner = nothingToRedoBanner
			}
			return
		case undoRedoCommitted, undoRedoAborted:
			return
		}
	}
}

func (m *Model) tryCommitTopUndoRedo(isUndo bool) undoRedoAttempt {
	stack := m.manuscriptUndo.redo
	if isUndo {
		stack = m.manuscriptUndo.undo
	}
	if len(stack) == 0 {
		return undoRedoEmpty
	}
	entry := stack[len(stack)-1]
	if !m.acquireEditLease(entry.chapterID) {
		return undoRedoAborted
	}
	defer m.releaseEditLease()

	proj, err := storage.OpenProject(m.projectRoot)
	if err != nil {
		m.state.StatusBanner = "open failed: " + err.Error()
		return undoRedoAborted
	}
	curChapter, found := findChapterByID(proj, entry.chapterID)
	expected := entry.beforeHash
	if isUndo {
		expected = entry.afterHash
	}
	if !found || curChapter.ContentHash != expected {
		diskHash := ""
		if found {
			diskHash = curChapter.ContentHash
		}
		m.manuscriptUndo.pruneChapter(entry.chapterID, diskHash)
		return undoRedoPruned
	}
	return m.commitUndoRedoEntry(entry, proj, curChapter, isUndo)
}

func (m *Model) commitUndoRedoEntry(
	entry manuscriptUndoEntry,
	proj *storage.Project,
	curChapter core.Chapter,
	isUndo bool,
) undoRedoAttempt {
	targetScenes := cloneScenesDeep(entry.afterScenes)
	targetParaIdx := entry.afterParaIdx
	snapLabel := "studio-redo"
	if isUndo {
		targetScenes = cloneScenesDeep(entry.beforeScenes)
		targetParaIdx = entry.beforeParaIdx
		snapLabel = "studio-undo"
	}

	beforePlain := scenePlainByNum(curChapter.Scenes, entry.sceneInChap)
	afterPlain := scenePlainByNum(targetScenes, entry.sceneInChap)

	m.ensureSessionSnapshot(proj)
	_, _ = snapshot.SaveChapterVersion(proj, entry.chapterID, snapLabel)

	writtenHash, err := proj.SaveChapter(entry.chapterID, targetScenes)
	if err != nil {
		m.state.StatusBanner = "save failed: " + err.Error()
		return undoRedoAborted
	}
	_, _ = proj.RecalcWordCount()

	author := attribution.ResolveAuthor(proj, "")
	_, _ = attribution.RecordDiff(
		proj,
		entry.sceneID,
		beforePlain,
		afterPlain,
		author,
		"studio",
		attribution.ModeHuman,
	)

	if isUndo {
		entry.beforeHash = writtenHash
		m.transferUndoRedoEntry(entry, true)
	} else {
		entry.afterHash = writtenHash
		m.transferUndoRedoEntry(entry, false)
	}

	m.clearSnapCacheForChapter(entry.chapterID)
	m.clearCanvasSelection()
	m.forceReloadSnapshot()
	if idx := m.snap.FindSceneIndex(entry.sceneID); idx >= 0 {
		m.state.SceneIdx = idx
		m.state.OutlineIdx = idx
	}
	m.state.ParaIdx = targetParaIdx
	m.clampActiveParaIdx()
	m.refreshRefBaseline()
	m.realignOrClampRefScroll()
	m.keepManuscriptCursorVisible()
	m.broadcastFocus()
	if isUndo {
		m.state.StatusBanner = fmt.Sprintf("Undid %s (Ctrl+R to redo)", nonEmpty(entry.label, "edit"))
	} else {
		m.state.StatusBanner = fmt.Sprintf("Redid %s (u to undo)", nonEmpty(entry.label, "edit"))
	}
	return undoRedoCommitted
}

func (m *Model) transferUndoRedoEntry(entry manuscriptUndoEntry, isUndo bool) {
	if isUndo {
		last := len(m.manuscriptUndo.undo) - 1
		if last >= 0 {
			m.manuscriptUndo.undo[last] = manuscriptUndoEntry{}
			m.manuscriptUndo.undo = m.manuscriptUndo.undo[:last]
		}
		m.manuscriptUndo.redo = append(m.manuscriptUndo.redo, entry)
		return
	}
	last := len(m.manuscriptUndo.redo) - 1
	if last >= 0 {
		m.manuscriptUndo.redo[last] = manuscriptUndoEntry{}
		m.manuscriptUndo.redo = m.manuscriptUndo.redo[:last]
	}
	m.manuscriptUndo.undo = append(m.manuscriptUndo.undo, entry)
}

func (m *Model) pruneStaleManuscriptUndo(chapterID string) {
	if len(m.manuscriptUndo.undo) == 0 && len(m.manuscriptUndo.redo) == 0 {
		return
	}
	if m.projectRoot == "" {
		return
	}
	proj, err := storage.OpenProject(m.projectRoot)
	if err != nil {
		return
	}
	chapters, err := proj.LoadAllChapters()
	if err != nil {
		return
	}
	hashes := make(map[string]string, len(chapters))
	for _, ch := range chapters {
		hashes[ch.ID] = ch.ContentHash
	}
	if chapterID != "" {
		m.manuscriptUndo.pruneChapter(chapterID, hashes[chapterID])
		return
	}
	seen := make(map[string]bool)
	for _, e := range m.manuscriptUndo.undo {
		seen[e.chapterID] = true
	}
	for _, e := range m.manuscriptUndo.redo {
		seen[e.chapterID] = true
	}
	for cid := range seen {
		m.manuscriptUndo.pruneChapter(cid, hashes[cid])
	}
}

func findChapterByID(proj *storage.Project, chID string) (core.Chapter, bool) {
	chapters, err := proj.LoadAllChapters()
	if err != nil {
		return core.Chapter{}, false
	}
	for _, ch := range chapters {
		if ch.ID == chID {
			return ch, true
		}
	}
	return core.Chapter{}, false
}

func scenePlainByNum(scenes []core.Scene, sceneInChap int) string {
	for _, sc := range scenes {
		if sc.SceneInChap == sceneInChap {
			return sc.PlainText
		}
	}
	return ""
}

type canvasSurface int

const (
	canvasSurfaceNone canvasSurface = iota
	canvasSurfaceManuscript
	canvasSurfaceReference
	canvasSurfaceBible
)

type canvasDragState struct {
	surface   canvasSurface
	active    bool
	dragging  bool
	startLine int
	startCol  int
	endLine   int
	endCol    int
}

func (s canvasDragState) normalized() (int, int, int, int) {
	sl, sc, el, ec := s.startLine, s.startCol, s.endLine, s.endCol
	if sl > el || (sl == el && sc > ec) {
		return el, ec, sl, sc
	}
	return sl, sc, el, ec
}

type canvasSurfaceRect struct {
	surface    canvasSurface
	x          int
	y          int
	w          int
	h          int
	scrollOff  int
	totalLines int
	plainLines []string
	paraBreaks map[int]bool
}

func (r canvasSurfaceRect) contains(x, y int) bool {
	return r.w > 0 && r.h > 0 && x >= r.x && x < r.x+r.w && y >= r.y && y < r.y+r.h
}

func (m *Model) clearCanvasSelection() {
	m.pendingCanvasClick = nil
	m.pendingCanvasRect = canvasSurfaceRect{}
	m.state.CanvasSel = canvasDragState{}
}

// sliceLineByVisualCols extracts the substring of a plain (ANSI-free) line whose
// grapheme clusters overlap visual cell columns [fromCol, toCol). A negative toCol
// slices through the end of the line.
func sliceLineByVisualCols(line string, fromCol, toCol int) string {
	if line == "" {
		return ""
	}
	if fromCol < 0 {
		fromCol = 0
	}
	if toCol >= 0 && fromCol >= toCol {
		return ""
	}
	var sb strings.Builder
	col := 0
	gr := uniseg.NewGraphemes(line)
	for gr.Next() {
		cluster := gr.Str()
		w := ansi.StringWidth(cluster)
		if w == 0 {
			if col >= fromCol && (toCol < 0 || col < toCol) {
				sb.WriteString(cluster)
			}
			continue
		}
		if toCol >= 0 && col >= toCol {
			break
		}
		if col+w > fromCol {
			sb.WriteString(cluster)
		}
		col += w
	}
	return sb.String()
}

func buildCanvasPlainLines(lines []string, gutterCols, proseW int) ([]string, map[int]bool) {
	if len(lines) == 0 {
		return nil, nil
	}
	plain := make([]string, len(lines))
	var breaks map[int]bool
	endCol := gutterCols + proseW
	for i, raw := range lines {
		stripped := ansi.Strip(raw)
		sliced := strings.TrimRight(sliceLineByVisualCols(stripped, gutterCols, endCol), " ")
		plain[i] = sliced
		if strings.TrimSpace(sliced) == "" {
			if breaks == nil {
				breaks = make(map[int]bool)
			}
			breaks[i] = true
		}
	}
	return plain, breaks
}

func extractCanvasSelectionText(plainLines []string, paraBreaks map[int]bool, sel canvasDragState) string {
	if !sel.active || len(plainLines) == 0 {
		return ""
	}
	sl, sc, el, ec := sel.normalized()
	if sl >= len(plainLines) || el < 0 {
		return ""
	}
	if sl < 0 {
		sl = 0
		sc = 0
	}
	if el >= len(plainLines) {
		el = len(plainLines) - 1
		ec = -1
	}
	if sl == el && ec >= 0 && sc >= ec {
		return ""
	}

	var paragraphs []string
	var curPara []string
	flushPara := func() {
		if len(curPara) == 0 {
			return
		}
		paragraphs = append(paragraphs, strings.Join(curPara, " "))
		curPara = curPara[:0]
	}

	for l := sl; l <= el; l++ {
		if paraBreaks[l] {
			flushPara()
			continue
		}
		seg := sliceCanvasLineSegment(plainLines[l], l, sl, sc, el, ec)
		if len(curPara) > 0 {
			seg = strings.TrimLeft(seg, " ")
		}
		if seg != "" {
			curPara = append(curPara, seg)
		}
	}
	flushPara()
	return strings.Join(paragraphs, "\n\n")
}

func sliceCanvasLineSegment(line string, lineIdx, sl, sc, el, ec int) string {
	switch {
	case sl == el:
		return sliceLineByVisualCols(line, sc, ec)
	case lineIdx == sl:
		return sliceLineByVisualCols(line, sc, -1)
	case lineIdx == el:
		return sliceLineByVisualCols(line, 0, ec)
	default:
		return line
	}
}

func canvasLineColBounds(docLine, sl, sc, el, ec, proseW int) (int, int) {
	var from, to int
	switch {
	case sl == el:
		from, to = sc, ec
	case docLine == sl:
		from, to = sc, proseW
	case docLine == el:
		from, to = 0, ec
	default:
		from, to = 0, proseW
	}
	from = clampRange(from, 0, proseW)
	to = clampRange(to, from, proseW)
	return from, to
}

func highlightLineVisualSpan(line string, absFrom, absTo int, selStyle lipgloss.Style) (string, bool) {
	lineW := ansi.StringWidth(line)
	if lineW == 0 || absFrom >= lineW || absFrom >= absTo {
		return line, false
	}
	start := max(0, absFrom)
	end := min(absTo, lineW)
	if start >= end {
		return line, false
	}
	prefix := ""
	if start > 0 {
		prefix = ansi.Cut(line, 0, start)
	}
	midPlain := ansi.Strip(ansi.Cut(line, start, end))
	if midPlain == "" {
		return line, false
	}
	suffix := ""
	if end < lineW {
		suffix = ansi.Cut(line, end, lineW)
	}
	if prefix != "" {
		return prefix + ansiReset + selStyle.Render(midPlain) + suffix, true
	}
	return selStyle.Render(midPlain) + suffix, true
}

func highlightCanvasSelectionLines(
	pal studioPalette,
	lines []string,
	scrollY, gutterCols, proseW int,
	sel canvasDragState,
	target canvasSurface,
) []string {
	if !sel.active || sel.surface != target || len(lines) == 0 || proseW <= 0 {
		return lines
	}
	sl, sc, el, ec := sel.normalized()
	if sl == el && sc == ec {
		return lines
	}
	selStyle := lipgloss.NewStyle().
		Background(lipgloss.Color(pal.colors.BgSelected)).
		Foreground(lipgloss.Color(pal.colors.FgBright))

	var out []string
	for i, line := range lines {
		docLine := scrollY + i
		if docLine < sl || docLine > el {
			continue
		}
		from, to := canvasLineColBounds(docLine, sl, sc, el, ec, proseW)
		if from >= to {
			continue
		}
		highlighted, changed := highlightLineVisualSpan(line, gutterCols+from, gutterCols+to, selStyle)
		if !changed {
			continue
		}
		if out == nil {
			out = slices.Clone(lines)
		}
		out[i] = highlighted
	}
	if out == nil {
		return lines
	}
	return out
}
