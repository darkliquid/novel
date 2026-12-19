package studio

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/textarea"
	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"

	"github.com/darkliquid/novel/pkg/assets"
	"github.com/darkliquid/novel/pkg/attribution"
	"github.com/darkliquid/novel/pkg/bible"
	"github.com/darkliquid/novel/pkg/comments"
	"github.com/darkliquid/novel/pkg/core"
	"github.com/darkliquid/novel/pkg/lock"
	"github.com/darkliquid/novel/pkg/snapshot"
	"github.com/darkliquid/novel/pkg/storage"
)

// EditKind identifies which distraction-free textarea editor is currently open.
type EditKind int

const (
	EditNone EditKind = iota
	EditParagraph
	EditInsertBelow
	EditInsertAbove
	EditScene
	EditSceneClean
	EditBibleNote
	EditSceneSheet
)

// PromptKind identifies which single-line studio prompt bar is currently active.
type PromptKind int

const (
	PromptNone PromptKind = iota
	PromptAddComment
	PromptNewNote
	PromptNewScene
	PromptLinkAsset
)

const (
	editorLeaseTTL                = 5 * time.Minute
	editorLockTimeout             = 2 * time.Second
	editorMinHeight               = 6
	editorHeightReserve           = 14
	editorCardChrome              = 6
	promptInputPad                = 38
	cleanSheetHolder              = "Clean-sheet rewrite — Draft 1 is on the left. Esc to browse left pane, Ctrl+S to save."
	rewritePausedBanner           = "rewrite paused — i:resume  Space b w / :w:save  Space b x / :q!:discard"
	dirtySingleEscBanner          = "Unsaved changes — press Esc again to discard, Ctrl+S to save"
	emptyCleanSaveBanner          = "Clean-sheet buffer is empty — write prose first or :q! to cancel"
	emptySceneProseBanner         = "Scene buffer has no prose paragraphs — write prose first or :q! to cancel"
	pausedDraftFormGuardBanner    = "Unsaved rewrite — :w to save or :q! to discard before editing forms"
	pausedDraftClobberGuardBanner = "Unsaved rewrite — :w to save or :q! to discard first"
)

func isSceneRewriteMode(k EditKind) bool {
	return k == EditScene || k == EditSceneClean
}

func isManuscriptEditMode(k EditKind) bool {
	return k == EditParagraph || k == EditInsertBelow || k == EditInsertAbove || isSceneRewriteMode(k)
}

func (m *Model) initEditorAndPrompt(w, h, colW int) {
	ed := textarea.New()
	ed.Prompt = ""
	ed.ShowLineNumbers = false
	ed.MaxHeight = 0
	ed.KeyMap.WordBackward = m.keys.EditorWordLeft
	ed.KeyMap.WordForward = m.keys.EditorWordRight
	ed.KeyMap.DeleteWordBackward = m.keys.EditorDeleteWordBack
	ed.KeyMap.DeleteWordForward = m.keys.EditorDeleteWordFwd
	m.editor = ed
	m.configureEditorSize(w, h, colW)

	pi := textinput.New()
	pi.Prompt = "Input: "
	pi.SetWidth(max(minSearchWidth, w-promptInputPad))
	m.promptInput = pi
}

func (m *Model) configureEditorSize(w, h, colW int) {
	availW := w
	if isSplitLayoutActive(m.state, w) {
		if _, rightW, ok := SplitRewriteWidths(w); ok {
			availW = rightW
		}
	}
	cw := resolveColumnWidth(availW, colW)
	innerW := max(minProseWidth-editorCardChrome, cw-editorCardChrome)
	edH := max(editorMinHeight, h-editorHeightReserve)
	m.editor.SetWidth(innerW)
	m.editor.SetHeight(edH)
	if isManuscriptEditMode(m.state.EditMode) || (m.state.DraftPaused && m.state.EditorView != "") {
		m.state.EditorView = m.renderActiveEditorView()
	}

	fw, fh := formDimensionsForState(m.snap, m.state)
	if m.bibleForm != nil && m.bibleForm.form != nil {
		m.bibleForm.form.WithWidth(fw).WithHeight(fh)
		if m.state.EditMode == EditBibleNote {
			m.state.EditorView = m.bibleForm.form.View()
		}
	}
	if m.sceneSheetForm != nil && m.sceneSheetForm.form != nil {
		m.sceneSheetForm.form.WithWidth(fw).WithHeight(fh)
		if m.state.EditMode == EditSceneSheet {
			m.state.EditorView = m.sceneSheetForm.form.View()
		}
	}
}

func (m *Model) acquireEditLease(resource string) bool {
	if m.projectRoot == "" || m.snap == nil || m.snap.Project == nil {
		return true
	}
	prevRes, prevTok := m.activeLeaseResource, m.activeLeaseToken
	mgr := lock.NewManager(m.projectRoot)
	if _, err := mgr.CheckExternalLocks(); err != nil {
		m.state.StatusBanner = err.Error()
		return false
	}
	owner := "studio:" + attribution.ResolveAuthor(m.snap.Project, "")
	ctx, cancel := context.WithTimeout(context.Background(), editorLockTimeout)
	defer cancel()
	lease, err := mgr.AcquireLease(ctx, resource, owner, editorLeaseTTL)
	if err != nil {
		m.state.StatusBanner = err.Error()
		return false
	}
	m.activeLeaseResource = resource
	m.activeLeaseToken = lease.Token
	if prevRes != "" && prevRes != resource {
		_ = mgr.ReleaseLease(ctx, prevRes, prevTok)
	}
	return true
}

func (m *Model) releaseEditLease() {
	if m.projectRoot == "" || m.activeLeaseResource == "" {
		return
	}
	mgr := lock.NewManager(m.projectRoot)
	ctx, cancel := context.WithTimeout(context.Background(), editorLockTimeout)
	defer cancel()
	_ = mgr.ReleaseLease(ctx, m.activeLeaseResource, m.activeLeaseToken)
	m.activeLeaseResource = ""
	m.activeLeaseToken = ""
}

func (m *Model) ensureSessionSnapshot(proj *storage.Project) {
	if m.sessionSnapTaken || proj == nil {
		return
	}
	if _, err := snapshot.CreateSnapshot(proj, "studio"); err == nil {
		m.sessionSnapTaken = true
	}
}

func (m *Model) beginEditAction(kind EditKind) tea.Cmd {
	switch m.state.View {
	case ViewManuscript:
		return m.beginManuscriptEdit(kind)
	case ViewBible:
		return m.beginBibleNoteEdit()
	case ViewOutline:
		return m.beginSceneSheetEdit()
	case ViewStats, ViewSearch, ViewReference:
		return nil
	}
	return nil
}

func (m *Model) beginManuscriptEdit(kind EditKind) tea.Cmd {
	if m.snap == nil || len(m.snap.Scenes) == 0 {
		return nil
	}
	if m.state.DraftPaused && isSceneRewriteMode(m.state.EditMode) {
		if kind == EditParagraph {
			return m.resumeSceneRewrite()
		}
		if m.state.EditorDirty {
			m.state.StatusBanner = pausedDraftClobberGuardBanner
			return nil
		}
		m.discardSceneRewrite()
	}
	sIdx := clampIndex(m.state.SceneIdx, len(m.snap.Scenes))
	sv := m.snap.Scenes[sIdx]
	if !m.acquireEditLease(sv.ChapterID) {
		return nil
	}
	m.capturePreEditChapter(sv.ChapterID)
	m.configureEditorSize(m.state.Width, m.state.Height, m.state.ColumnWidth)

	effectiveKind := kind
	initial := ""
	title := fmt.Sprintf("New paragraph in Scene %d.%d", sv.ChapterNum, sv.Scene.SceneInChap)
	if len(sv.Scene.Paragraphs) == 0 && kind == EditParagraph {
		effectiveKind = EditInsertBelow
	}
	if effectiveKind == EditParagraph && len(sv.Scene.Paragraphs) > 0 {
		pIdx := clampIndex(m.state.ParaIdx, len(sv.Scene.Paragraphs))
		p := sv.Scene.Paragraphs[pIdx]
		initial = storage.HTMLParaToMarkdown(p.HTML)
		if initial == "" {
			initial = p.PlainText
		}
		title = fmt.Sprintf("Editing ¶ %d/%d in Scene %d.%d",
			pIdx+1, len(sv.Scene.Paragraphs), sv.ChapterNum, sv.Scene.SceneInChap)
	}
	m.editor.Placeholder = ""
	m.editorOriginal = initial
	m.draftSceneID = sv.Scene.ID
	m.confirmEscSingle = false
	m.clearCanvasSelection()
	m.exitVisualMode()
	m.clearEditorSelection()
	m.editorMouseDragging = false
	m.editor.SetValue(initial)
	m.editor.MoveToEnd()
	m.editorUndo.reset(initial, m.currentEditorRuneOffset(), editorSelection{})
	cmd := m.editor.Focus()
	m.state.EditMode = effectiveKind
	m.state.DraftPaused = false
	m.state.EditorDirty = false
	m.state.StatusBanner = ""
	m.state.EditorTitle = title
	m.state.EditorView = m.renderActiveEditorView()
	m.state.HasEditorLivePlain = true
	m.state.EditorLivePlain = m.livePlainForEditorValue(initial)
	return cmd
}

func (m *Model) beginSceneRewrite(clean bool) tea.Cmd {
	if m.snap == nil || len(m.snap.Scenes) == 0 {
		return nil
	}
	sIdx := clampIndex(m.state.SceneIdx, len(m.snap.Scenes))
	sv := m.snap.Scenes[sIdx]
	if m.state.DraftPaused && isSceneRewriteMode(m.state.EditMode) {
		if m.draftSceneID == sv.Scene.ID {
			if !clean || m.state.EditorDirty {
				return m.resumeSceneRewrite()
			}
		} else if m.state.EditorDirty {
			m.state.StatusBanner = pausedDraftClobberGuardBanner
			return nil
		}
	}
	if !m.acquireEditLease(sv.ChapterID) {
		return nil
	}
	m.capturePreEditChapter(sv.ChapterID)
	m.state.View = ViewManuscript
	if m.state.Width >= minSplitWidth {
		m.state.SplitOpen = true
		m.state.SpineOpen = false
		m.state.RefAutoSync = true
	}
	m.configureEditorSize(m.state.Width, m.state.Height, m.state.ColumnWidth)

	editKind := EditScene
	initial := ""
	title := fmt.Sprintf("Rewriting Scene %d.%d (%d ¶)", sv.ChapterNum, sv.Scene.SceneInChap, len(sv.Scene.Paragraphs))
	if clean {
		editKind = EditSceneClean
		m.editor.Placeholder = cleanSheetHolder
		title = fmt.Sprintf("Clean-Sheet Rewrite: Scene %d.%d", sv.ChapterNum, sv.Scene.SceneInChap)
	} else {
		m.editor.Placeholder = ""
		initial = serializeSceneMarkdown(sv.Scene)
	}

	m.editorOriginal = initial
	m.draftSceneID = sv.Scene.ID
	m.confirmEscSingle = false
	m.clearCanvasSelection()
	m.exitVisualMode()
	m.clearEditorSelection()
	m.editorMouseDragging = false
	m.editor.SetValue(initial)
	if clean {
		m.editor.MoveToBegin()
	} else {
		m.editor.MoveToEnd()
	}
	m.editorUndo.reset(initial, m.currentEditorRuneOffset(), editorSelection{})
	cmd := m.editor.Focus()
	m.state.EditMode = editKind
	m.state.DraftPaused = false
	m.state.EditorDirty = false
	m.state.FocusPane = PaneRight
	m.state.Mode = ModeInsert
	m.state.EditorTitle = title
	m.state.EditorView = m.renderActiveEditorView()
	m.state.HasEditorLivePlain = true
	m.state.EditorLivePlain = editorPlainPreview(initial)
	m.state.StatusBanner = ""
	m.refreshRefBaseline()
	m.alignRefScrollIfSynced()
	return cmd
}

func (m *Model) pauseSceneRewrite() {
	if !isSceneRewriteMode(m.state.EditMode) {
		return
	}
	m.editorMouseDragging = false
	m.editor.Blur()
	m.state.DraftPaused = true
	m.state.Mode = ModeNormal
	m.state.EditorView = m.renderActiveEditorView()
	m.state.HasEditorLivePlain = true
	m.state.EditorLivePlain = editorPlainPreview(m.editor.Value())
	m.state.StatusBanner = rewritePausedBanner
}

func (m *Model) resumeSceneRewrite() tea.Cmd {
	if !isSceneRewriteMode(m.state.EditMode) {
		return nil
	}
	m.state.View = ViewManuscript
	if m.snap != nil && m.draftSceneID != "" {
		if idx := m.snap.FindSceneIndex(m.draftSceneID); idx >= 0 {
			m.state.SceneIdx = idx
			m.state.OutlineIdx = idx
		}
	}
	m.configureEditorSize(m.state.Width, m.state.Height, m.state.ColumnWidth)
	m.clearCanvasSelection()
	cmd := m.editor.Focus()
	m.confirmDiscard = false
	m.state.DraftPaused = false
	m.state.FocusPane = PaneRight
	m.state.Mode = ModeInsert
	m.state.EditorView = m.renderActiveEditorView()
	m.state.StatusBanner = ""
	m.refreshRefBaseline()
	m.alignRefScrollIfSynced()
	return cmd
}

func (m *Model) discardSceneRewrite() {
	m.editor.Blur()
	m.editor.Placeholder = ""
	m.releaseEditLease()
	m.clearManuscriptEditorState()
	m.state.Mode = ModeNormal
	m.state.StatusBanner = "rewrite discarded"
	if m.state.SplitOpen {
		m.refreshRefBaseline()
	}
}

func (m *Model) commitSceneRewrite() bool {
	rawVal := m.editor.Value()
	if m.state.EditMode == EditSceneClean && strings.TrimSpace(rawVal) == "" {
		m.state.StatusBanner = emptyCleanSaveBanner
		return false
	}
	parsedParas, err := storage.ParseMarkdownParagraphs(rawVal)
	if err != nil {
		m.state.StatusBanner = "parse failed: " + err.Error()
		return false
	}
	if len(parsedParas) == 0 {
		m.state.StatusBanner = emptySceneProseBanner
		return false
	}
	if m.snap == nil || len(m.snap.Scenes) == 0 || m.projectRoot == "" {
		return false
	}
	sIdx := clampIndex(m.state.SceneIdx, len(m.snap.Scenes))
	if m.draftSceneID != "" {
		if idx := m.snap.FindSceneIndex(m.draftSceneID); idx >= 0 {
			sIdx = idx
		}
	}
	sv := m.snap.Scenes[sIdx]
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
	m.ensureSessionSnapshot(proj)
	_, _ = snapshot.SaveChapterVersion(proj, sv.ChapterID, "studio-rewrite")

	beforeScenes := cloneScenesDeep(scenes)
	beforeHash := ch.ContentHash
	beforeParaIdx := m.state.ParaIdx
	beforePlain := ch.Scenes[scenePos].PlainText
	ch.Scenes[scenePos].Paragraphs = parsedParas
	ch.Scenes[scenePos].PlainText = joinParagraphsPlain(parsedParas)
	ch.Scenes[scenePos].HTML = joinParagraphsHTML(parsedParas)
	ch.Scenes[scenePos].WordCount = storage.CountWords(ch.Scenes[scenePos].PlainText)
	scenes[scenePos] = ch.Scenes[scenePos]

	afterHash, err := proj.SaveChapter(ch.ID, scenes)
	if err != nil {
		m.state.StatusBanner = "save failed: " + err.Error()
		return false
	}
	_, _ = proj.RecalcWordCount()

	author := attribution.ResolveAuthor(proj, "")
	_, _ = attribution.RecordDiff(
		proj,
		ch.Scenes[scenePos].ID,
		beforePlain,
		ch.Scenes[scenePos].PlainText,
		author,
		"studio",
		attribution.ModeHuman,
	)

	afterParaIdx := 0
	if len(parsedParas) > 0 {
		afterParaIdx = clampIndex(beforeParaIdx, len(parsedParas))
	}
	m.manuscriptUndo.push(manuscriptUndoEntry{
		chapterID:     ch.ID,
		sceneID:       ch.Scenes[scenePos].ID,
		sceneInChap:   sv.Scene.SceneInChap,
		beforeScenes:  beforeScenes,
		afterScenes:   cloneScenesDeep(scenes),
		beforeHash:    beforeHash,
		afterHash:     afterHash,
		beforeParaIdx: beforeParaIdx,
		afterParaIdx:  afterParaIdx,
		label:         "rewrite",
	})

	m.editor.Blur()
	m.editor.Placeholder = ""
	m.releaseEditLease()
	m.clearManuscriptEditorState()
	m.state.Mode = ModeNormal
	m.clearSnapCacheForChapter(ch.ID)
	m.forceReloadSnapshot()
	m.state.SceneIdx = clampIndex(sIdx, len(m.snap.Scenes))
	m.state.OutlineIdx = m.state.SceneIdx
	m.clampActiveParaIdx()
	m.refreshRefBaseline()
	m.state.StatusBanner = fmt.Sprintf("saved scene rewrite (Sc %d.%d)", sv.ChapterNum, sv.Scene.SceneInChap)
	m.keepManuscriptCursorVisible()
	m.broadcastFocus()
	return true
}

func (m *Model) clearManuscriptEditorState() {
	m.editorOriginal = ""
	m.draftSceneID = ""
	m.confirmEscSingle = false
	m.confirmDiscard = false
	m.clearEditorSelection()
	m.editorMouseDragging = false
	m.editorUndo.reset("", 0, editorSelection{})
	m.state.EditMode = EditNone
	m.state.DraftPaused = false
	m.state.EditorDirty = false
	m.state.HasEditorLivePlain = false
	m.state.EditorLivePlain = ""
	m.state.EditorView = ""
}

func (m *Model) clampActiveParaIdx() {
	if m.snap == nil || len(m.snap.Scenes) == 0 {
		m.state.ParaIdx = 0
		return
	}
	paras := m.snap.Scenes[clampIndex(m.state.SceneIdx, len(m.snap.Scenes))].Scene.Paragraphs
	if len(paras) == 0 {
		m.state.ParaIdx = 0
		return
	}
	m.state.ParaIdx = clampIndex(m.state.ParaIdx, len(paras))
}

func (m *Model) capturePreEditChapter(chapterID string) {
	if chapterID == "" || m.snap == nil {
		return
	}
	if m.preEditCache == nil {
		m.preEditCache = make(map[string][]core.Scene)
	}
	if _, exists := m.preEditCache[chapterID]; exists {
		return
	}
	var scenes []core.Scene
	for _, sv := range m.snap.Scenes {
		if sv.ChapterID != chapterID {
			continue
		}
		sc := sv.Scene
		sc.Paragraphs = slices.Clone(sv.Scene.Paragraphs)
		for i := range sc.Paragraphs {
			sc.Paragraphs[i].EntityRefs = slices.Clone(sc.Paragraphs[i].EntityRefs)
		}
		scenes = append(scenes, sc)
	}
	if len(scenes) > 0 {
		m.preEditCache[chapterID] = scenes
	}
}

func (m *Model) clearSnapCacheForChapter(chapterID string) {
	if chapterID == "" {
		return
	}
	clear(m.baselineMentionsCache)
	if m.snapCache == nil {
		return
	}
	suffix := ":" + chapterID
	for k := range m.snapCache {
		if strings.HasSuffix(k, suffix) {
			delete(m.snapCache, k)
		}
	}
}

func (m *Model) refreshRefBaseline() {
	if m.snap == nil || len(m.snap.Scenes) == 0 {
		m.state.RefResolved = ResolvedBaseline{}
		m.state.RefMentionsByPara = nil
		m.state.RefMentionsLoaded = false
		m.state.RefFiltered = nil
		return
	}
	if m.snapCache == nil {
		m.snapCache = make(map[string][]core.Scene)
	}
	m.state.RefResolved = ResolveBaselineScene(
		m.snap.Project,
		m.snap,
		m.state.RefBaseline,
		m.state.SceneIdx,
		m.preEditCache,
		m.snapCache,
	)
	m.refreshRefMentions()
	m.refreshRefFiltered()
}

func serializeSceneMarkdown(sc core.Scene) string {
	parts := make([]string, 0, len(sc.Paragraphs))
	for _, p := range sc.Paragraphs {
		md := storage.HTMLParaToMarkdown(p.HTML)
		if md == "" {
			md = p.PlainText
		}
		if strings.TrimSpace(md) != "" {
			parts = append(parts, md)
		}
	}
	return strings.Join(parts, "\n\n")
}

func editorPlainPreview(md string) string {
	if strings.TrimSpace(md) == "" {
		return ""
	}
	paras, err := storage.ParseMarkdownParagraphs(md)
	if err != nil {
		return strings.TrimSpace(md)
	}
	return joinParagraphsPlain(paras)
}

func (m *Model) livePlainForEditorValue(raw string) string {
	preview := editorPlainPreview(raw)
	if isSceneRewriteMode(m.state.EditMode) || m.snap == nil || len(m.snap.Scenes) == 0 {
		return preview
	}
	sv := m.snap.Scenes[clampIndex(m.state.SceneIdx, len(m.snap.Scenes))]
	var replacement []core.Paragraph
	if preview != "" {
		replacement = []core.Paragraph{{PlainText: preview}}
	}
	spliced, _ := applyParagraphSplice(sv.Scene.Paragraphs, m.state.ParaIdx, m.state.EditMode, replacement)
	return joinParagraphsPlain(spliced)
}

func (m *Model) renderActiveEditorView() string {
	pal := newPalette(m.state.Width, m.state.Theme)
	return renderEditorViewWithSelection(
		pal,
		m.editor.Value(),
		m.editorSel,
		m.editor.ScrollYOffset(),
		m.editor.Width(),
		m.editor.Height(),
		m.currentEditorRuneOffset(),
		m.editor.Focused(),
		m.editor.View(),
	)
}

func (m *Model) updateEditorLivePreview() {
	raw := m.editor.Value()
	m.state.EditorDirty = raw != m.editorOriginal
	m.state.HasEditorLivePlain = true
	m.state.EditorLivePlain = m.livePlainForEditorValue(raw)
	m.state.EditorView = m.renderActiveEditorView()
	if isSceneRewriteMode(m.state.EditMode) && !m.state.DraftPaused &&
		m.state.SplitOpen && m.state.RefAutoSync && !m.state.RefManualScroll {
		m.alignRefScrollIfSynced()
	}
}

func (m *Model) archiveActiveParagraphDarling() {
	if m.snap == nil || len(m.snap.Scenes) == 0 || m.projectRoot == "" {
		return
	}
	sIdx := clampIndex(m.state.SceneIdx, len(m.snap.Scenes))
	sv := m.snap.Scenes[sIdx]
	if len(sv.Scene.Paragraphs) == 0 {
		m.state.StatusBanner = "no paragraph to archive"
		return
	}
	pIdx := clampIndex(m.state.ParaIdx, len(sv.Scene.Paragraphs))
	p := sv.Scene.Paragraphs[pIdx]
	proj, err := storage.OpenProject(m.projectRoot)
	if err != nil {
		m.state.StatusBanner = "open failed: " + err.Error()
		return
	}
	if err := snapshot.RecordDarling(proj, sv.ChapterID, sv.ChapterTitle, p.HTML, p.PlainText); err != nil {
		m.state.StatusBanner = "archive darling failed: " + err.Error()
		return
	}
	m.state.RefActiveDarlings, m.state.RefOtherDarlings = LoadChapterDarlings(proj, sv.ChapterID)
	m.state.RefDarlingsLoaded = true
	m.state.StatusBanner = fmt.Sprintf("Archived ¶%d to darlings.json", pIdx+1)
}

func (m *Model) guardOrClearPausedDraftForForm() bool {
	if !m.state.DraftPaused || !isSceneRewriteMode(m.state.EditMode) {
		return true
	}
	if m.state.EditorDirty {
		m.state.StatusBanner = pausedDraftFormGuardBanner
		return false
	}
	m.discardSceneRewrite()
	return true
}

func (m *Model) beginBibleNoteEdit() tea.Cmd {
	return m.beginBibleNoteEditWithFocus(false)
}

func (m *Model) beginBibleNoteEditWithFocus(focusBody bool) tea.Cmd {
	if m.snap == nil || len(m.snap.Notes) == 0 {
		return nil
	}
	if !m.guardOrClearPausedDraftForForm() {
		return nil
	}
	nIdx := clampIndex(m.state.NoteIdx, len(m.snap.Notes))
	n := m.snap.Notes[nIdx]
	if !m.acquireEditLease("note:" + n.ID) {
		return nil
	}
	editSt := m.state
	editSt.EditMode = EditBibleNote
	editSt.DraftPaused = false
	w, h := formDimensionsForState(m.snap, editSt)
	m.bibleForm = newBibleFormState(n, w, h, focusBody)
	m.sceneSheetForm = nil
	m.clearCanvasSelection()
	m.state.EditMode = EditBibleNote
	m.state.DraftPaused = false
	m.state.EditorTitle = fmt.Sprintf("Editing Note Form: %s (%s)", n.Title, n.ID)
	m.state.EditorView = m.bibleForm.form.View()
	return nil
}

func (m *Model) beginSceneSheetEdit() tea.Cmd {
	if m.snap == nil || len(m.snap.Scenes) == 0 {
		return nil
	}
	if !m.guardOrClearPausedDraftForForm() {
		return nil
	}
	sIdx := clampIndex(m.state.OutlineIdx, len(m.snap.Scenes))
	sv := m.snap.Scenes[sIdx]
	if !m.acquireEditLease(sv.ChapterID) {
		return nil
	}
	editSt := m.state
	editSt.EditMode = EditSceneSheet
	editSt.DraftPaused = false
	w, h := formDimensionsForState(m.snap, editSt)
	m.sceneSheetForm = newSceneSheetFormState(sv, w, h)
	m.bibleForm = nil
	m.clearCanvasSelection()
	m.state.EditMode = EditSceneSheet
	m.state.DraftPaused = false
	m.state.EditorTitle = fmt.Sprintf("Editing Scene Sheet Form: %s", sv.Scene.ID)
	m.state.EditorView = m.sceneSheetForm.form.View()
	return nil
}

func (m *Model) handleEditorKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	m.editorMouseDragging = false
	if m.state.EditMode == EditBibleNote || m.state.EditMode == EditSceneSheet {
		return m.handleFormEditorKey(msg)
	}
	switch {
	case key.Matches(msg, m.keys.EditorSave):
		if isSceneRewriteMode(m.state.EditMode) {
			m.commitSceneRewrite()
			return m, nil
		}
		m.commitActiveEdit()
		m.editor.Blur()
		m.editor.Placeholder = ""
		m.releaseEditLease()
		m.clearManuscriptEditorState()
		if m.state.SplitOpen {
			m.refreshRefBaseline()
		}
		m.keepManuscriptCursorVisible()
		m.broadcastFocus()
		return m, nil
	case key.Matches(msg, m.keys.EditorCancel):
		if isSceneRewriteMode(m.state.EditMode) {
			m.pauseSceneRewrite()
			return m, nil
		}
		if m.editor.Value() != m.editorOriginal && !m.confirmEscSingle {
			m.confirmEscSingle = true
			m.state.StatusBanner = dirtySingleEscBanner
			return m, nil
		}
		m.editor.Blur()
		m.editor.Placeholder = ""
		m.releaseEditLease()
		m.clearManuscriptEditorState()
		m.state.StatusBanner = "edit canceled"
		return m, nil
	case key.Matches(msg, m.keys.EditorBold):
		if !m.wrapEditorSelection("**") {
			m.insertEditorMarker("**")
		}
		return m, nil
	case key.Matches(msg, m.keys.EditorItalic):
		if !m.wrapEditorSelection("*") {
			m.insertEditorMarker("*")
		}
		return m, nil
	default:
		if cmd, handled := m.handleEditorSelectionOrClipboardKey(msg); handled {
			return m, cmd
		}
		if cmd, handled := m.handleEditorMotionKey(msg); handled {
			m.clearEditorSelection()
			m.editorUndo.inTypingRun = false
			m.editorUndo.syncBase(m.editor.Value(), m.currentEditorRuneOffset(), editorSelection{})
			m.confirmEscSingle = false
			m.updateEditorLivePreview()
			return m, cmd
		}
		beforeVal := m.editor.Value()
		var cmd tea.Cmd
		m.editor, cmd = m.editor.Update(msg)
		afterVal := m.editor.Value()
		if afterVal != beforeVal {
			tok := normalizeKeyToken(msg.String())
			isBreak := msg.Text == " " || msg.Code == tea.KeySpace ||
				tok == keyNameEnter || len(afterVal) < len(beforeVal)
			m.editorUndo.recordTyping(afterVal, m.currentEditorRuneOffset(), isBreak, time.Now())
		} else {
			m.editorUndo.inTypingRun = false
			m.editorUndo.syncBase(afterVal, m.currentEditorRuneOffset(), m.editorSel)
		}
		m.confirmEscSingle = false
		m.updateEditorLivePreview()
		return m, cmd
	}
}

func (m *Model) handleEditorMotionKey(msg tea.KeyPressMsg) (tea.Cmd, bool) {
	moved := false
	switch {
	case key.Matches(msg, m.keys.EditorSentenceLeft):
		moveEditorSentence(&m.editor, -1)
		moved = true
	case key.Matches(msg, m.keys.EditorSentenceRight):
		moveEditorSentence(&m.editor, 1)
		moved = true
	case key.Matches(msg, m.keys.EditorParaUp):
		moveEditorParagraph(&m.editor, -1)
		moved = true
	case key.Matches(msg, m.keys.EditorParaDown):
		moveEditorParagraph(&m.editor, 1)
		moved = true
	case key.Matches(msg, m.keys.EditorWordLeft):
		moved = moveEditorWord(&m.editor, -1)
	case key.Matches(msg, m.keys.EditorWordRight):
		moved = moveEditorWord(&m.editor, 1)
	}
	if !moved {
		return nil, false
	}
	if m.editor.Focused() {
		return m.editor.Focus(), true
	}
	return nil, true
}

func (m *Model) commitActiveEdit() {
	switch m.state.EditMode {
	case EditParagraph, EditInsertBelow, EditInsertAbove:
		m.saveManuscriptEdit()
	case EditScene, EditSceneClean:
		m.commitSceneRewrite()
	case EditBibleNote:
		m.saveBibleNoteEdit()
	case EditSceneSheet:
		m.saveSceneSheetEdit()
	case EditNone:
	}
}

func (m *Model) saveManuscriptEdit() {
	if m.snap == nil || len(m.snap.Scenes) == 0 || m.projectRoot == "" {
		return
	}
	sIdx := clampIndex(m.state.SceneIdx, len(m.snap.Scenes))
	sv := m.snap.Scenes[sIdx]
	proj, err := storage.OpenProject(m.projectRoot)
	if err != nil {
		m.state.StatusBanner = "open failed: " + err.Error()
		return
	}
	m.ensureSessionSnapshot(proj)

	parsedParas, err := storage.ParseMarkdownParagraphs(m.editor.Value())
	if err != nil {
		m.state.StatusBanner = "parse failed: " + err.Error()
		return
	}
	ch, scenes, scenePos, ok := loadChapterAndScenePos(proj, sv.ChapterID, sv.Scene.SceneInChap)
	if !ok {
		m.state.StatusBanner = "scene not found on disk"
		return
	}
	beforeScenes := cloneScenesDeep(scenes)
	beforeHash := ch.ContentHash
	beforeParaIdx := m.state.ParaIdx
	beforePlain := ch.Scenes[scenePos].PlainText
	updatedParas, nextParaIdx := applyParagraphSplice(
		ch.Scenes[scenePos].Paragraphs, m.state.ParaIdx, m.state.EditMode, parsedParas,
	)
	ch.Scenes[scenePos].Paragraphs = updatedParas
	ch.Scenes[scenePos].PlainText = joinParagraphsPlain(updatedParas)
	ch.Scenes[scenePos].HTML = joinParagraphsHTML(updatedParas)
	ch.Scenes[scenePos].WordCount = storage.CountWords(ch.Scenes[scenePos].PlainText)
	scenes[scenePos] = ch.Scenes[scenePos]

	afterHash, err := proj.SaveChapter(ch.ID, scenes)
	if err != nil {
		m.state.StatusBanner = "save failed: " + err.Error()
		return
	}
	_, _ = proj.RecalcWordCount()

	author := attribution.ResolveAuthor(proj, "")
	_, _ = attribution.RecordDiff(
		proj, sv.Scene.ID, beforePlain, ch.Scenes[scenePos].PlainText, author, "studio", attribution.ModeHuman,
	)
	m.manuscriptUndo.push(manuscriptUndoEntry{
		chapterID:     ch.ID,
		sceneID:       ch.Scenes[scenePos].ID,
		sceneInChap:   sv.Scene.SceneInChap,
		beforeScenes:  beforeScenes,
		afterScenes:   cloneScenesDeep(scenes),
		beforeHash:    beforeHash,
		afterHash:     afterHash,
		beforeParaIdx: beforeParaIdx,
		afterParaIdx:  nextParaIdx,
		label:         "edit",
	})
	m.forceReloadSnapshot()
	m.state.SceneIdx = clampIndex(sIdx, len(m.snap.Scenes))
	m.state.OutlineIdx = m.state.SceneIdx
	m.state.ParaIdx = nextParaIdx
	m.state.StatusBanner = fmt.Sprintf("saved human edit (Sc %d.%d)", sv.ChapterNum, sv.Scene.SceneInChap)
}

func loadChapterAndScenePos(proj *storage.Project, chID string, scInChap int) (core.Chapter, []core.Scene, int, bool) {
	chapters, err := proj.LoadAllChapters()
	if err != nil {
		return core.Chapter{}, nil, -1, false
	}
	for _, ch := range chapters {
		if ch.ID != chID {
			continue
		}
		for idx, sc := range ch.Scenes {
			if sc.SceneInChap == scInChap {
				return ch, slices.Clone(ch.Scenes), idx, true
			}
		}
	}
	return core.Chapter{}, nil, -1, false
}

func applyParagraphSplice(
	existing []core.Paragraph,
	curParaIdx int,
	kind EditKind,
	replacement []core.Paragraph,
) ([]core.Paragraph, int) {
	var out []core.Paragraph
	var nextFocus int
	switch kind {
	case EditParagraph:
		if len(existing) == 0 {
			out = slices.Clone(replacement)
		} else {
			pIdx := clampIndex(curParaIdx, len(existing))
			out = append(out, existing[:pIdx]...)
			out = append(out, replacement...)
			out = append(out, existing[pIdx+1:]...)
			nextFocus = pIdx
		}
	case EditInsertBelow:
		if len(existing) == 0 {
			out = slices.Clone(replacement)
		} else {
			pIdx := clampIndex(curParaIdx, len(existing))
			out = append(out, existing[:pIdx+1]...)
			out = append(out, replacement...)
			out = append(out, existing[pIdx+1:]...)
			nextFocus = pIdx + 1
		}
	case EditInsertAbove:
		pIdx := 0
		if len(existing) > 0 {
			pIdx = clampIndex(curParaIdx, len(existing))
		}
		out = append(out, existing[:pIdx]...)
		out = append(out, replacement...)
		out = append(out, existing[pIdx:]...)
		nextFocus = pIdx
	case EditNone, EditScene, EditSceneClean, EditBibleNote, EditSceneSheet:
		out = slices.Clone(existing)
		nextFocus = curParaIdx
	}
	for i := range out {
		out[i].Index = i
	}
	if len(out) == 0 {
		return out, 0
	}
	return out, clampIndex(nextFocus, len(out))
}

func joinParagraphsPlain(paras []core.Paragraph) string {
	parts := make([]string, 0, len(paras))
	for _, p := range paras {
		if strings.TrimSpace(p.PlainText) != "" {
			parts = append(parts, p.PlainText)
		}
	}
	return strings.Join(parts, "\n\n")
}

func joinParagraphsHTML(paras []core.Paragraph) string {
	var sb strings.Builder
	for _, p := range paras {
		sb.WriteString(p.HTML)
	}
	return sb.String()
}

func (m *Model) saveBibleNoteEdit() {
	if m.snap == nil || len(m.snap.Notes) == 0 || m.projectRoot == "" || m.bibleForm == nil {
		return
	}
	nIdx := clampIndex(m.state.NoteIdx, len(m.snap.Notes))
	orig := m.snap.Notes[nIdx]
	proj, err := storage.OpenProject(m.projectRoot)
	if err != nil {
		m.state.StatusBanner = "open failed: " + err.Error()
		return
	}
	m.ensureSessionSnapshot(proj)
	g, err := bible.LoadGraph(proj)
	if err != nil {
		m.state.StatusBanner = "graph load failed: " + err.Error()
		return
	}
	updated := m.bibleForm.toNote()
	saved, err := bible.UpsertNote(proj, g, updated)
	if err != nil {
		m.state.StatusBanner = "save note failed: " + err.Error()
		return
	}
	author := attribution.ResolveAuthor(proj, "")
	_, _ = attribution.RecordDiff(proj, saved.ID, orig.Body, saved.Body, author, "studio", attribution.ModeHuman)
	m.forceReloadSnapshot()
	if idx := m.snap.FindNoteIndex(saved.ID); idx >= 0 {
		m.state.NoteIdx = idx
	}
	m.state.BibleLinkIdx = 0
	m.state.StatusBanner = "saved note: " + saved.Title
}

func copyNonFormMetaFields(src map[string]string) map[string]string {
	out := make(map[string]string)
	for _, metaKey := range []string{"source", "first_scene", "mentions"} {
		if v := strings.TrimSpace(src[metaKey]); v != "" {
			out[metaKey] = v
		}
	}
	return out
}

func splitCommaTrimmed(s string) []string {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	var out []string
	for part := range strings.SplitSeq(s, ",") {
		if t := strings.TrimSpace(part); t != "" {
			out = append(out, t)
		}
	}
	return out
}

func (m *Model) saveSceneSheetEdit() {
	if m.snap == nil || len(m.snap.Scenes) == 0 || m.projectRoot == "" || m.sceneSheetForm == nil {
		return
	}
	sIdx := clampIndex(m.state.OutlineIdx, len(m.snap.Scenes))
	sv := m.snap.Scenes[sIdx]
	proj, err := storage.OpenProject(m.projectRoot)
	if err != nil {
		m.state.StatusBanner = "open failed: " + err.Error()
		return
	}
	sheets, _ := proj.LoadSceneSheets(sv.ChapterID)
	updated := m.sceneSheetForm.toSheet()
	replaced := false
	for i := range sheets {
		if sheets[i].SceneInChap == sv.Scene.SceneInChap {
			sheets[i] = updated
			replaced = true
			break
		}
	}
	if !replaced {
		sheets = append(sheets, updated)
	}
	if err := proj.SaveSceneSheets(sv.ChapterID, sheets); err != nil {
		m.state.StatusBanner = "save sheet failed: " + err.Error()
		return
	}
	m.forceReloadSnapshot()
	m.state.StatusBanner = "saved sheet: " + sv.Scene.ID
}

func (m *Model) beginPrompt(kind PromptKind) tea.Cmd {
	m.promptInput.SetValue("")
	switch kind {
	case PromptAddComment:
		if m.snap == nil || len(m.snap.Scenes) == 0 {
			return nil
		}
		m.promptInput.Prompt = "Comment: "
		m.promptInput.Placeholder = "note on ¶ (prefix todo: or conflict: optional)"
	case PromptNewNote:
		m.promptInput.Prompt = "New Note: "
		m.promptInput.Placeholder = "type:Title (e.g. character:Inspector Vance)"
	case PromptNewScene:
		m.promptInput.Prompt = "New Scene: "
		m.promptInput.Placeholder = "Scene title"
	case PromptLinkAsset:
		m.promptInput.Prompt = "Link Asset: "
		m.promptInput.Placeholder = "/path/to/file.png [portrait|location_plate|scene_illustration|moodboard|cover]"
	case PromptNone:
		return nil
	}
	cmd := m.promptInput.Focus()
	m.state.PromptMode = kind
	m.state.PromptView = m.promptInput.View()
	return cmd
}

func (m *Model) handlePromptKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case keyNameEsc:
		m.promptInput.Blur()
		m.state.PromptMode = PromptNone
		m.state.PromptView = ""
		return m, nil
	case keyNameEnter:
		val := strings.TrimSpace(m.promptInput.Value())
		kind := m.state.PromptMode
		m.promptInput.Blur()
		m.state.PromptMode = PromptNone
		m.state.PromptView = ""
		if val == "" {
			return m, nil
		}
		switch kind {
		case PromptAddComment:
			m.submitComment(val)
		case PromptNewNote:
			if editCmd := m.submitNewNote(val); editCmd != nil {
				m.keepManuscriptCursorVisible()
				m.broadcastFocus()
				return m, editCmd
			}
		case PromptNewScene:
			if editCmd := m.submitNewScene(val); editCmd != nil {
				m.keepManuscriptCursorVisible()
				m.broadcastFocus()
				return m, editCmd
			}
		case PromptLinkAsset:
			m.submitLinkAssetPrompt(val)
		case PromptNone:
		}
		m.keepManuscriptCursorVisible()
		m.broadcastFocus()
		return m, nil
	default:
		var cmd tea.Cmd
		m.promptInput, cmd = m.promptInput.Update(msg)
		m.state.PromptView = m.promptInput.View()
		return m, cmd
	}
}

func (m *Model) submitComment(raw string) {
	if m.snap == nil || len(m.snap.Scenes) == 0 || m.projectRoot == "" {
		return
	}
	proj, err := storage.OpenProject(m.projectRoot)
	if err != nil {
		return
	}
	sIdx := clampIndex(m.state.SceneIdx, len(m.snap.Scenes))
	sv := m.snap.Scenes[sIdx]
	kind := "comment"
	body := raw
	for _, candidate := range []string{"todo:", "conflict:", "note:", "comment:"} {
		if rest, ok := strings.CutPrefix(strings.ToLower(raw), candidate); ok {
			_ = rest
			kind = strings.TrimSuffix(candidate, ":")
			if kind == "conflict" {
				kind = kindSyncConflict
			}
			body = strings.TrimSpace(raw[len(candidate):])
			break
		}
	}
	if body == "" {
		return
	}
	cmt := core.Comment{
		Scope:        core.ScopeScene,
		TargetID:     sv.Scene.ID,
		SceneNum:     sv.Scene.GlobalNum,
		Kind:         kind,
		Author:       attribution.ResolveAuthor(proj, ""),
		Body:         body,
		ParagraphIdx: 0,
	}
	if len(sv.Scene.Paragraphs) > 0 {
		pIdx := clampIndex(m.state.ParaIdx, len(sv.Scene.Paragraphs))
		cmt.Scope = core.ScopeParagraph
		cmt.ParagraphIdx = pIdx
		cmt.Quote = sv.Scene.Paragraphs[pIdx].PlainText
	}
	saved, cErr := comments.AddComment(proj, cmt)
	if cErr != nil {
		m.state.StatusBanner = "comment failed: " + cErr.Error()
		return
	}
	if !HasLayer(m.state.Layers, LayerComments) {
		m.state.Layers = ToggleLayer(m.state.Layers, LayerComments)
	}
	m.forceReloadSnapshot()
	m.state.StatusBanner = "added " + saved.Kind + " " + saved.ID
}

func (m *Model) resolveActiveComment() {
	if m.snap == nil || len(m.snap.Scenes) == 0 || m.projectRoot == "" {
		return
	}
	sIdx := clampIndex(m.state.SceneIdx, len(m.snap.Scenes))
	sv := m.snap.Scenes[sIdx]
	if len(sv.Comments) == 0 {
		m.state.StatusBanner = "no open comments in scene"
		return
	}
	target := sv.Comments[0]
	if len(sv.Scene.Paragraphs) > 0 {
		pIdx := clampIndex(m.state.ParaIdx, len(sv.Scene.Paragraphs))
		p := sv.Scene.Paragraphs[pIdx]
		if paraCmts := commentsForPara(sv.Comments, p.Index, p.PlainText); len(paraCmts) > 0 {
			target = paraCmts[0]
		}
	}
	proj, err := storage.OpenProject(m.projectRoot)
	if err != nil {
		return
	}
	if _, err := comments.ResolveComment(proj, target.ID, core.CommentResolved); err != nil {
		m.state.StatusBanner = "resolve failed: " + err.Error()
		return
	}
	m.forceReloadSnapshot()
	m.state.StatusBanner = "resolved " + target.ID
}

func (m *Model) toggleParagraphReviewTag(tag core.ReviewTag) {
	if m.snap == nil || len(m.snap.Scenes) == 0 || m.projectRoot == "" {
		return
	}
	sIdx := clampIndex(m.state.SceneIdx, len(m.snap.Scenes))
	sv := m.snap.Scenes[sIdx]
	if len(sv.Scene.Paragraphs) == 0 {
		m.state.StatusBanner = "no paragraph to tag"
		return
	}
	pIdx := clampIndex(m.state.ParaIdx, len(sv.Scene.Paragraphs))
	proj, err := storage.OpenProject(m.projectRoot)
	if err != nil {
		m.state.StatusBanner = "open failed: " + err.Error()
		return
	}
	author := attribution.ResolveAuthor(proj, "")
	_, active, err := comments.ToggleReviewTag(proj, sv.Scene.ID, pIdx, tag, author)
	if err != nil {
		m.state.StatusBanner = "tag failed: " + err.Error()
		return
	}
	m.forceReloadSnapshot()
	if active {
		m.state.StatusBanner = fmt.Sprintf("tagged ¶%d [%s]", pIdx+1, tag)
	} else {
		m.state.StatusBanner = fmt.Sprintf("cleared [%s] on ¶%d", tag, pIdx+1)
	}
}

func (m *Model) clearParagraphReviewTags() {
	if m.snap == nil || len(m.snap.Scenes) == 0 || m.projectRoot == "" {
		return
	}
	sIdx := clampIndex(m.state.SceneIdx, len(m.snap.Scenes))
	sv := m.snap.Scenes[sIdx]
	if len(sv.Scene.Paragraphs) == 0 {
		return
	}
	pIdx := clampIndex(m.state.ParaIdx, len(sv.Scene.Paragraphs))
	proj, err := storage.OpenProject(m.projectRoot)
	if err != nil {
		m.state.StatusBanner = "open failed: " + err.Error()
		return
	}
	cleared, err := comments.ClearParagraphReviewTags(proj, sv.Scene.ID, pIdx, "")
	if err != nil {
		m.state.StatusBanner = "clear tag failed: " + err.Error()
		return
	}
	m.forceReloadSnapshot()
	if cleared > 0 {
		m.state.StatusBanner = fmt.Sprintf("cleared %d tag(s) on ¶%d", cleared, pIdx+1)
	} else {
		m.state.StatusBanner = fmt.Sprintf("no review tags on ¶%d", pIdx+1)
	}
}

func (m *Model) submitNewNote(spec string) tea.Cmd {
	if m.projectRoot == "" {
		return nil
	}
	noteType := core.NoteTypeCharacter
	title := strings.TrimSpace(spec)
	if rawType, rawTitle, ok := strings.Cut(spec, ":"); ok {
		cand := core.NoteType(strings.ToLower(strings.TrimSpace(rawType)))
		if core.ValidNoteType(cand) && strings.TrimSpace(rawTitle) != "" {
			noteType = cand
			title = strings.TrimSpace(rawTitle)
		}
	}
	proj, err := storage.OpenProject(m.projectRoot)
	if err != nil {
		return nil
	}
	g, err := bible.LoadGraph(proj)
	if err != nil {
		g = &bible.Graph{Notes: map[string]core.Note{}}
	}
	created, err := bible.UpsertNote(proj, g, core.Note{
		Type:  noteType,
		Title: title,
		Body:  "",
	})
	if err != nil {
		m.state.StatusBanner = "create note failed: " + err.Error()
		return nil
	}
	m.forceReloadSnapshot()
	m.setView(ViewBible)
	if idx := m.snap.FindNoteIndex(created.ID); idx >= 0 {
		m.state.NoteIdx = idx
	}
	m.state.BibleLinkIdx = 0
	m.state.StatusBanner = "created note: " + created.Title
	return m.beginBibleNoteEditWithFocus(true)
}

func (m *Model) submitNewScene(title string) tea.Cmd {
	if m.snap == nil || len(m.snap.Scenes) == 0 || m.projectRoot == "" {
		return nil
	}
	proj, err := storage.OpenProject(m.projectRoot)
	if err != nil {
		return nil
	}
	sIdx := clampIndex(m.state.SceneIdx, len(m.snap.Scenes))
	sv := m.snap.Scenes[sIdx]
	chapters, err := proj.LoadAllChapters()
	if err != nil {
		return nil
	}
	var targetCh *core.Chapter
	for i := range chapters {
		if chapters[i].ID == sv.ChapterID {
			targetCh = &chapters[i]
			break
		}
	}
	if targetCh == nil {
		return nil
	}
	newNum := len(targetCh.Scenes) + 1
	newID := fmt.Sprintf("%s#s%d", targetCh.ID, newNum)
	targetCh.Scenes = append(targetCh.Scenes, core.Scene{
		ID:          newID,
		ChapterID:   targetCh.ID,
		ChapterNum:  targetCh.Number,
		SceneInChap: newNum,
		GlobalNum:   len(m.snap.Scenes) + 1,
		Title:       strings.TrimSpace(title),
	})
	if _, err := proj.SaveChapter(targetCh.ID, targetCh.Scenes); err != nil {
		m.state.StatusBanner = "new scene failed: " + err.Error()
		return nil
	}
	m.forceReloadSnapshot()
	if idx := m.snap.FindSceneIndex(newID); idx >= 0 {
		m.state.SceneIdx = idx
		m.state.OutlineIdx = idx
		m.state.ParaIdx = 0
	}
	m.state.View = ViewManuscript
	m.state.StatusBanner = "created scene " + newID
	return m.beginManuscriptEdit(EditInsertBelow)
}

func parseAssetSlot(raw string) (core.AssetSlot, bool) {
	switch core.AssetSlot(strings.ToLower(strings.TrimSpace(raw))) {
	case core.AssetSlotPortrait:
		return core.AssetSlotPortrait, true
	case core.AssetSlotTurnaround:
		return core.AssetSlotTurnaround, true
	case core.AssetSlotLocationPlate:
		return core.AssetSlotLocationPlate, true
	case core.AssetSlotSceneIllustration:
		return core.AssetSlotSceneIllustration, true
	case core.AssetSlotMoodboard:
		return core.AssetSlotMoodboard, true
	case core.AssetSlotCover:
		return core.AssetSlotCover, true
	default:
		return "", false
	}
}

func expandLeadingHome(path string) string {
	if path == "~" {
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			return home
		}
		return path
	}
	if rest, ok := strings.CutPrefix(path, "~/"); ok {
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			return filepath.Join(home, rest)
		}
	}
	if rest, ok := strings.CutPrefix(path, `~\`); ok {
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			return filepath.Join(home, rest)
		}
	}
	return path
}

func splitQuotedLinkAssetInput(
	trimmed string,
	quote byte,
	defaultSlot core.AssetSlot,
) (string, core.AssetSlot, error) {
	afterOpen := trimmed[1:]
	endIdx := strings.IndexByte(afterOpen, quote)
	if endIdx < 0 {
		return strings.TrimSpace(afterOpen), defaultSlot, nil
	}
	pathPart := afterOpen[:endIdx]
	rest := strings.TrimSpace(afterOpen[endIdx+1:])
	if rest == "" {
		return pathPart, defaultSlot, nil
	}
	parsedSlot, ok := parseAssetSlot(rest)
	if !ok {
		return "", "", fmt.Errorf(
			"invalid asset slot %q (expected portrait, turnaround, location_plate, scene_illustration, moodboard, or cover)",
			rest,
		)
	}
	return pathPart, parsedSlot, nil
}

func parseLinkAssetInput(raw string, defaultSlot core.AssetSlot) (string, core.AssetSlot, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", defaultSlot, nil
	}
	if quote := trimmed[0]; quote == '\'' || quote == '"' {
		pathPart, slot, err := splitQuotedLinkAssetInput(trimmed, quote, defaultSlot)
		if err != nil {
			return "", "", err
		}
		return expandLeadingHome(pathPart), slot, nil
	}
	pathPart := trimmed
	slot := defaultSlot
	if lastSpace := strings.LastIndexAny(trimmed, " \t"); lastSpace > 0 {
		candSlot := strings.TrimSpace(trimmed[lastSpace+1:])
		if parsedSlot, ok := parseAssetSlot(candSlot); ok {
			slot = parsedSlot
			pathPart = strings.TrimSpace(trimmed[:lastSpace])
		}
	}
	return expandLeadingHome(pathPart), slot, nil
}

func defaultAssetSlotForNoteType(nt core.NoteType) core.AssetSlot {
	switch nt {
	case core.NoteTypeCharacter:
		return core.AssetSlotPortrait
	case core.NoteTypeLocation:
		return core.AssetSlotLocationPlate
	case core.NoteTypeFaction, core.NoteTypeObject, core.NoteTypeEvent, core.NoteTypeRule,
		core.NoteTypeSecret, core.NoteTypePlot, core.NoteTypeTheme, core.NoteTypeIdea, core.NoteTypeQuestion:
		return core.AssetSlotMoodboard
	default:
		return core.AssetSlotMoodboard
	}
}

func (m *Model) inferLinkAssetTarget() (string, core.AssetSlot, string, bool) {
	if m.snap == nil {
		return "", "", "", false
	}
	if m.state.View == ViewBible {
		if len(m.snap.Notes) == 0 {
			return "", "", "", false
		}
		nIdx := clampIndex(m.state.NoteIdx, len(m.snap.Notes))
		note := m.snap.Notes[nIdx]
		label := note.Title
		if strings.TrimSpace(label) == "" {
			label = note.ID
		}
		return note.ID, defaultAssetSlotForNoteType(note.Type), label, true
	}
	if len(m.snap.Scenes) > 0 {
		sIdx := clampIndex(m.state.SceneIdx, len(m.snap.Scenes))
		if m.state.View == ViewOutline {
			sIdx = clampIndex(m.state.OutlineIdx, len(m.snap.Scenes))
		}
		sv := m.snap.Scenes[sIdx]
		label := sv.Scene.Title
		if strings.TrimSpace(label) == "" {
			label = sv.Scene.ID
		}
		return sv.Scene.ID, core.AssetSlotSceneIllustration, label, true
	}
	return "", "", "", false
}

func (m *Model) submitLinkAssetPrompt(val string) {
	if m.snap == nil || m.projectRoot == "" {
		return
	}
	targetID, defaultSlot, label, ok := m.inferLinkAssetTarget()
	if !ok {
		m.state.StatusBanner = "no active note or scene to link asset to"
		return
	}
	srcPath, slot, err := parseLinkAssetInput(val, defaultSlot)
	if err != nil {
		m.state.StatusBanner = "link asset failed: " + err.Error()
		return
	}
	if srcPath == "" {
		m.state.StatusBanner = "link asset failed: empty path"
		return
	}
	info, err := os.Stat(srcPath)
	if err != nil {
		m.state.StatusBanner = "link asset failed: " + err.Error()
		return
	}
	if !info.Mode().IsRegular() {
		m.state.StatusBanner = fmt.Sprintf("link asset failed: %q is not a regular file", srcPath)
		return
	}
	proj, err := storage.OpenProject(m.projectRoot)
	if err != nil {
		m.state.StatusBanner = "open failed: " + err.Error()
		return
	}
	meta, err := assets.LinkAsset(proj, srcPath, targetID, slot, "", "", nil, true)
	if err != nil {
		m.state.StatusBanner = "link asset failed: " + err.Error()
		return
	}
	m.forceReloadSnapshot()
	for i, a := range m.snap.AssetsForTarget(targetID) {
		if a.ID == meta.ID {
			m.state.AssetIdx = i
			break
		}
	}
	m.state.StatusBanner = fmt.Sprintf("Linked %s (%s) to %s", meta.FileName, slot, label)
}

func (m *Model) forceReloadSnapshot() {
	if m.projectRoot == "" {
		return
	}
	proj, err := storage.OpenProject(m.projectRoot)
	if err != nil {
		return
	}
	fresh, err := BuildDataSnapshot(proj, HasLayer(m.state.Layers, LayerLint))
	if err != nil {
		return
	}
	m.snap = fresh
	m.invalidateBaselineMentions(true)
	m.state.SceneIdx = clampIndex(m.state.SceneIdx, len(fresh.Scenes))
	m.state.OutlineIdx = clampIndex(m.state.OutlineIdx, len(fresh.Scenes))
	m.state.NoteIdx = clampIndex(m.state.NoteIdx, len(fresh.Notes))
	if m.state.View == ViewReference || m.state.SplitOpen {
		m.refreshRefMentions()
		m.refreshRefFiltered()
	}
}
