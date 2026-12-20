package studio

import (
	"context"
	"crypto/sha256"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/textarea"
	"charm.land/bubbles/v2/textinput"
	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"

	"github.com/darkliquid/novel/pkg/beats"
	"github.com/darkliquid/novel/pkg/comments"
	"github.com/darkliquid/novel/pkg/core"
	"github.com/darkliquid/novel/pkg/linker"
	"github.com/darkliquid/novel/pkg/lofi"
	"github.com/darkliquid/novel/pkg/snapshot"
	"github.com/darkliquid/novel/pkg/storage"
)

const (
	pollInterval            = 500 * time.Millisecond
	pageJumpCount           = 5
	searchInputPad          = 32
	jumpInputPad            = 44
	paletteInputPad         = 18
	minSearchWidth          = 20
	dotSpecParts            = 2
	legacyKeybindingsBanner = "Legacy keybindings detected — run 'novel studio keys migrate' or press ?"
	unboundSequenceBanner   = "unbound sequence"
	dirtyRewriteGuardBanner = "Unsaved rewrite — :w to save or :q! to discard"
	discardConfirmBanner    = "Press y to discard unsaved rewrite, any other key to keep"
	noEntitiesInParaBanner  = "no entities in active paragraph"
)

// Options configures how novel studio initializes and synchronizes focus.
type Options struct {
	View         ViewMode
	Scene        string
	Note         string
	ParaIdx      int
	Layers       []DisplayLayer
	Follow       bool
	ColumnWidth  int
	Theme        core.StudioThemeConfig
	KeymapPreset string
	KeyOverrides map[string][]string
	ImagePreview string
	Compare      string
	Diff         bool
	Filter       RefFilter
	BeatsModel   string
	Interactive  bool
	Width        int
	Height       int
}

type tickMsg time.Time

// Model implements the Bubble Tea v2 Elm-architecture state machine for one studio pane
// using official Bubbles v2 viewport, textinput, textarea, key, and help components.
type Model struct {
	projectRoot              string
	snap                     *DataSnapshot
	state                    ViewState
	viewport                 viewport.Model
	searchInput              textinput.Model
	jumpInput                textinput.Model
	promptInput              textinput.Model
	bibleFilterInput         textinput.Model
	paletteInput             textinput.Model
	palettePrevMode          StudioMode
	paletteDynamic           []PaletteEntry
	editor                   textarea.Model
	editorOriginal           string
	editorSel                editorSelection
	editorUndo               editorUndoStack
	editorMouseDragging      bool
	pendingCanvasClick       *tea.MouseClickMsg
	pendingCanvasRect        canvasSurfaceRect
	draftSceneID             string
	editingMatterID          string
	editingMatterBeforePlain string
	confirmEscSingle         bool
	confirmDiscard           bool
	preEditCache             map[string][]core.Scene
	snapCache                map[string][]core.Scene
	baselineGazetteer        *linker.Gazetteer
	baselineMentionsCache    map[string]map[int][]linker.Mention
	lofiCache                *lofi.Cache
	lastSnapNames            []string
	bibleForm                *bibleFormState
	sceneSheetForm           *sceneSheetFormState
	matterNewForm            *matterNewFormState
	matterMetaForm           *matterMetaFormState
	chapterEpigraphForm      *chapterEpigraphFormState
	confirmDeleteMatterID    string
	keys                     studioKeyMap
	lastStateHash            string
	lastStateMtime           int64
	activeLeaseResource      string
	activeLeaseToken         string
	sessionSnapTaken         bool
	media                    *mediaCache
	clipboard                ClipboardProvider
	manuscriptUndo           manuscriptUndoStack
}

func resolveModelPreset(snap *DataSnapshot, opts Options) string {
	raw := strings.TrimSpace(opts.KeymapPreset)
	if raw == "" && snap != nil && snap.Project != nil {
		raw = strings.TrimSpace(snap.Project.Config.Studio.KeymapPreset)
	}
	preset, err := ParseKeymapPreset(raw)
	if err != nil {
		return KeymapPresetModal
	}
	return preset
}

func resolveModelColumnWidth(snap *DataSnapshot, opts Options) (int, bool) {
	colW := opts.ColumnWidth
	customWidthSet := opts.ColumnWidth != 0 && opts.ColumnWidth != ColWidth80
	if colW == 0 && snap != nil && snap.Project != nil && snap.Project.Config.Studio.ColumnWidth != "" {
		if parsed, err := ParseColumnWidth(snap.Project.Config.Studio.ColumnWidth); err == nil {
			colW = parsed
		}
	}
	if colW == 0 {
		colW = ColWidth80
	}
	return colW, customWidthSet
}

func resolveModelImagePreviewMode(snap *DataSnapshot, opts Options) ImagePreviewMode {
	spec := strings.TrimSpace(opts.ImagePreview)
	if spec == "" && snap != nil && snap.Project != nil {
		spec = strings.TrimSpace(snap.Project.Config.Studio.ImagePreview)
	}
	return DetectImagePreviewMode(spec, opts.Interactive, os.Getenv)
}

func resolveModelBeatsSummarizer(snap *DataSnapshot, opts Options) beats.Summarizer {
	var baseCfg core.BeatsConfig
	if snap != nil && snap.Project != nil {
		baseCfg = snap.Project.EffectiveBeatsConfig()
	}
	return beats.NewSummarizer(beats.ConfigFromCore(baseCfg, opts.BeatsModel, ""))
}

func resolveInitialRefFilter(snap *DataSnapshot, opts Options) RefFilter {
	if strings.TrimSpace(string(opts.Filter)) != "" {
		if parsed, err := ParseRefFilter(string(opts.Filter)); err == nil {
			return parsed
		}
		return RefFilterFull
	}
	if snap != nil && snap.Project != nil {
		if st, ok, err := LoadState(snap.Project.Root); err == nil && ok && st.RefFilter != "" {
			if parsed, pErr := ParseRefFilter(string(st.RefFilter)); pErr == nil {
				return parsed
			}
		}
	}
	return RefFilterFull
}

func paletteInputWidth(termWidth int) int {
	return max(minSearchWidth, min(maxPaletteCardWidth, termWidth)-paletteInputPad)
}

func initStudioTextInputs(w int) (textinput.Model, textinput.Model, textinput.Model, textinput.Model) {
	ti := textinput.New()
	ti.Prompt = "Search: "
	ti.Placeholder = "title, name, or phrase"
	ti.SetWidth(max(minSearchWidth, w-searchInputPad))

	ji := textinput.New()
	ji.Prompt = ":"
	ji.Placeholder = "start, end, ch2, 2.1, #5, p8, entities, theme:nord"
	ji.SetWidth(max(minSearchWidth, w-jumpInputPad))

	bf := textinput.New()
	bf.Prompt = "Filter Bible: "
	bf.Placeholder = "name, alias, or type (char/location/faction/object)"
	bf.SetWidth(max(minSearchWidth, w-searchInputPad))

	pi := textinput.New()
	pi.Prompt = "Palette: "
	pi.Placeholder = "type to filter actions or themes..."
	pi.SetWidth(paletteInputWidth(w))

	return ti, ji, bf, pi
}

// NewModel builds an initialized Model for the given project snapshot and options.
func NewModel(snap *DataSnapshot, opts Options) *Model {
	view := opts.View
	if view == "" {
		view = ViewManuscript
	}
	layers := opts.Layers
	if layers == nil {
		layers = DefaultLayers()
	}
	w := opts.Width
	if w <= 0 {
		w = defaultWidth
	}
	h := opts.Height
	if h <= 0 {
		h = defaultHeight
	}
	keyOverrides := opts.KeyOverrides
	if keyOverrides == nil && snap != nil && snap.Project != nil {
		keyOverrides = snap.Project.Config.Studio.Keybindings
	}
	preset := resolveModelPreset(snap, opts)
	km := NewKeyMapWithPreset(preset, keyOverrides)
	colW, customWidthSet := resolveModelColumnWidth(snap, opts)
	themeCfg := opts.Theme
	if themeCfg == (core.StudioThemeConfig{}) && snap != nil && snap.Project != nil {
		themeCfg = snap.Project.Config.Studio.Theme
	}
	ti, ji, bf, pi := initStudioTextInputs(w)
	vpHeight := max(minProseViewportLines, h-outerBottomLines-minListRows)
	m := &Model{
		projectRoot:      snap.Project.Root,
		snap:             snap,
		viewport:         viewport.New(viewport.WithWidth(resolveColumnWidth(w, colW)), viewport.WithHeight(vpHeight)),
		searchInput:      ti,
		jumpInput:        ji,
		bibleFilterInput: bf,
		paletteInput:     pi,
		keys:             km,
		lofiCache:        lofi.NewCacheWithSummarizer(resolveModelBeatsSummarizer(snap, opts)),
		media:            newMediaCache(os.Getenv("TMUX") != ""),
		clipboard:        newHybridClipboard(),
		state: ViewState{
			View:              view,
			Mode:              ModeNormal,
			KeymapPreset:      preset,
			ShowOnboardingTip: opts.Interactive && preset == KeymapPresetModal,
			ParaIdx:           opts.ParaIdx,
			RefFilter:         resolveInitialRefFilter(snap, opts),
			RefAutoSync:       true,
			RefDiff:           opts.Diff,
			Layers:            layers,
			Follow:            opts.Follow,
			ColumnWidth:       colW,
			CustomWidthSet:    customWidthSet,
			Theme:             themeCfg,
			KeyOverrides:      keyOverrides,
			ImagePreviewMode:  resolveModelImagePreviewMode(snap, opts),
			Width:             w,
			Height:            h,
		},
	}
	if strings.TrimSpace(opts.Compare) != "" {
		m.state.RefBaseline = ParseBaselineRef(opts.Compare)
		if view == ViewManuscript {
			m.state.SplitOpen = true
			m.state.SpineOpen = false
		}
	}
	if len(km.LegacyWarnings) > 0 && m.state.StatusBanner == "" {
		m.state.StatusBanner = legacyKeybindingsBanner
	}
	m.initEditorAndPrompt(w, h, colW)
	m.applyInitialFocus(snap, opts)
	m.lastSnapNames = snapshotNamesList(m.currentSnapshots())
	m.refreshRefPaneState(true)
	m.keepManuscriptCursorVisible()
	if m.state.ImagePreviewMode != ImageModeKitty {
		_ = m.syncAssetPreviews()
	}
	return m
}

func (m *Model) applyInitialFocus(snap *DataSnapshot, opts Options) {
	if opts.Scene != "" {
		if idx := snap.FindSceneIndex(opts.Scene); idx >= 0 {
			m.state.SceneIdx = idx
			m.state.OutlineIdx = idx
		}
	}
	if opts.Note != "" {
		if idx := snap.FindNoteIndex(opts.Note); idx >= 0 {
			m.state.NoteIdx = idx
		}
	}
	if opts.Follow && opts.Scene == "" && opts.Note == "" {
		if st, ok, err := LoadState(m.projectRoot); err == nil && ok {
			m.ApplyFocus(st, false)
			if strings.TrimSpace(string(opts.Filter)) != "" {
				m.state.RefFilter = resolveInitialRefFilter(snap, opts)
			}
			m.lastStateHash = focusFingerprint(st)
			m.lastStateMtime = stateFileModTime(m.projectRoot)
		}
	}
}

// State returns a snapshot of the model's current ViewState for rendering or testing.
func (m *Model) State() ViewState {
	return m.state
}

// SetClipboard overrides the model's clipboard provider (used for isolated testing).
func (m *Model) SetClipboard(p ClipboardProvider) {
	if p == nil {
		m.clipboard = newHybridClipboard()
		return
	}
	m.clipboard = p
}

func (m *Model) activeClipboard() ClipboardProvider {
	if m.clipboard == nil {
		m.clipboard = newHybridClipboard()
	}
	return m.clipboard
}

// Init starts the periodic file/focus synchronization ticker.
func (m *Model) Init() tea.Cmd {
	return batchNonNilCmds(scheduleTick(), m.syncAssetPreviews())
}

func scheduleTick() tea.Cmd {
	return tea.Tick(pollInterval, func(t time.Time) tea.Msg {
		return tickMsg(t)
	})
}

// Update handles Bubble Tea v2 messages (keyboard, mouse wheel, window resize, and periodic sync).
func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch ev := msg.(type) {
	case tea.WindowSizeMsg:
		m.clearCanvasSelection()
		m.state.Width = ev.Width
		m.state.Height = ev.Height
		if m.state.SplitOpen && ev.Width < minSplitWidth {
			m.state.FocusPane = PaneRight
		}
		m.searchInput.SetWidth(max(minSearchWidth, ev.Width-searchInputPad))
		m.jumpInput.SetWidth(max(minSearchWidth, ev.Width-jumpInputPad))
		m.promptInput.SetWidth(max(minSearchWidth, ev.Width-promptInputPad))
		m.bibleFilterInput.SetWidth(max(minSearchWidth, ev.Width-searchInputPad))
		m.paletteInput.SetWidth(paletteInputWidth(ev.Width))
		m.configureEditorSize(ev.Width, ev.Height, m.state.ColumnWidth)
		m.realignOrClampRefScroll()
		m.keepManuscriptCursorVisible()
		return m, m.syncAssetPreviews()
	case assetOpenResultMsg:
		if ev.Err != nil {
			m.state.StatusBanner = fmt.Sprintf(
				"open asset failed (%s): %v", nonEmpty(ev.FileName, "asset"), ev.Err,
			)
		} else {
			m.state.StatusBanner = fmt.Sprintf("Opened %s externally", nonEmpty(ev.FileName, "asset"))
		}
		return m, nil
	case tickMsg:
		if m.syncExternal() {
			return m, batchNonNilCmds(scheduleTick(), m.syncAssetPreviews())
		}
		return m, scheduleTick()
	case tea.MouseClickMsg:
		return m.handleMouseClick(ev)
	case tea.MouseMotionMsg:
		return m.handleMouseMotion(ev)
	case tea.MouseReleaseMsg:
		return m.handleMouseRelease(ev)
	case tea.MouseWheelMsg:
		return m.handleMouseWheelMsg(ev)
	case tea.PasteMsg:
		return m.handlePasteMsg(ev)
	case tea.KeyPressMsg:
		return m.handleKey(ev)
	default:
		return m, m.forwardAuxMsgToFocusedInput(msg)
	}
}

func (m *Model) handlePasteMsg(ev tea.PasteMsg) (tea.Model, tea.Cmd) {
	clean := sanitizeClipboardText(ev.Content)
	if clean == "" {
		return m, nil
	}
	paste := tea.PasteMsg{Content: clean}
	switch {
	case m.state.PaletteOpen:
		prevQuery := m.paletteInput.Value()
		var cmd tea.Cmd
		m.paletteInput, cmd = m.paletteInput.Update(paste)
		if m.paletteInput.Value() != prevQuery {
			m.state.PaletteIdx = 0
		}
		m.refreshPaletteEntries()
		return m, cmd
	case m.state.EditMode == EditBibleNote || m.state.EditMode == EditSceneSheet:
		return m, m.updateActiveFormMsg(paste)
	case isManuscriptEditMode(m.state.EditMode) && !m.state.DraftPaused:
		m.insertEditorPastedText(clean)
		return m, nil
	case m.state.PromptMode != PromptNone:
		var cmd tea.Cmd
		m.promptInput, cmd = m.promptInput.Update(paste)
		m.state.PromptView = m.promptInput.View()
		return m, cmd
	case m.bibleFilterInput.Focused():
		var cmd tea.Cmd
		m.bibleFilterInput, cmd = m.bibleFilterInput.Update(paste)
		m.syncBibleFilterState()
		m.snapToFirstFilteredNote()
		return m, batchNonNilCmds(cmd, m.syncAssetPreviews())
	case m.searchInput.Focused():
		var cmd tea.Cmd
		m.searchInput, cmd = m.searchInput.Update(paste)
		m.state.SearchIdx = 0
		m.syncSearchState()
		return m, cmd
	case m.jumpInput.Focused():
		var cmd tea.Cmd
		m.jumpInput, cmd = m.jumpInput.Update(paste)
		m.syncJumpState()
		return m, cmd
	default:
		if m.state.View == ViewManuscript && !m.isRefPaneFocused() &&
			!m.state.AssetPreviewOpen && !m.confirmDiscard &&
			!m.isReviewMode() && !m.state.ShowFullHelp &&
			len(m.state.LeaderPrefix) == 0 && m.state.EditMode == EditNone {
			return m, m.pasteTextIntoManuscript(clean, false)
		}
		return m, nil
	}
}

func (m *Model) forwardAuxMsgToFocusedInput(msg tea.Msg) tea.Cmd {
	switch {
	case m.state.PaletteOpen:
		prevQuery := m.paletteInput.Value()
		var cmd tea.Cmd
		m.paletteInput, cmd = m.paletteInput.Update(msg)
		if m.paletteInput.Value() != prevQuery {
			m.state.PaletteIdx = 0
			m.refreshPaletteEntries()
		} else {
			m.state.PaletteView = m.paletteInput.View()
		}
		return cmd
	case isFormEditMode(m.state.EditMode):
		return m.updateActiveFormMsg(msg)
	case isTextareaEditMode(m.state.EditMode) && !m.state.DraftPaused && m.editor.Focused():
		prev := m.editor.Value()
		var cmd tea.Cmd
		m.editor, cmd = m.editor.Update(msg)
		if m.editor.Value() != prev {
			m.updateEditorLivePreview()
		} else {
			m.state.EditorView = m.renderLiveEditorView()
		}
		return cmd
	case m.state.PromptMode != PromptNone && m.promptInput.Focused():
		var cmd tea.Cmd
		m.promptInput, cmd = m.promptInput.Update(msg)
		m.state.PromptView = m.promptInput.View()
		return cmd
	case m.bibleFilterInput.Focused():
		prevFilter := m.bibleFilterInput.Value()
		var cmd tea.Cmd
		m.bibleFilterInput, cmd = m.bibleFilterInput.Update(msg)
		m.syncBibleFilterState()
		if m.bibleFilterInput.Value() != prevFilter {
			m.snapToFirstFilteredNote()
			return batchNonNilCmds(cmd, m.syncAssetPreviews())
		}
		return cmd
	case m.searchInput.Focused():
		var cmd tea.Cmd
		m.searchInput, cmd = m.searchInput.Update(msg)
		m.syncSearchState()
		return cmd
	case m.jumpInput.Focused():
		var cmd tea.Cmd
		m.jumpInput, cmd = m.jumpInput.Update(msg)
		m.syncJumpState()
		return cmd
	default:
		return nil
	}
}

// View returns the Bubble Tea v2 View rendered from the current DataSnapshot and ViewState.
func (m *Model) View() tea.View {
	v := tea.NewView(RenderFrame(m.snap, m.state))
	v.AltScreen = true
	v.MouseMode = tea.MouseModeCellMotion
	return v
}

func (m *Model) buildCurrentManuscriptViewport() (viewport.Model, int, int, bool) {
	if m.state.View != ViewManuscript || m.snap == nil || len(m.snap.Scenes) == 0 {
		return viewport.Model{}, 0, 0, false
	}
	pal, width, colWidth, innerHeight := measureInnerHeight(m.snap, m.state)

	sIdx := clampIndex(m.state.SceneIdx, len(m.snap.Scenes))
	sv := m.snap.Scenes[sIdx]
	if isSplitLayoutActive(m.state, width) {
		if _, rightW, ok := SplitRewriteWidths(width); ok {
			rightColW := resolveColumnWidth(rightW, m.state.ColumnWidth)
			rightBodyH := max(1, innerHeight-1)
			lay := buildSplitManuscriptViewport(pal, m.snap, sv, m.state, sIdx, rightW, rightColW, rightBodyH)
			return lay.vp, lay.totalLines, lay.availLines, true
		}
	}
	var headerLines, drawerLines int
	if !m.state.ZenMode {
		_, headerLines = renderManuscriptHeader(pal, sv, m.state, colWidth)
		drawerLines = countLines(renderManuscriptDrawers(pal, m.snap, m.state, sIdx, colWidth))
	}
	_, epLines := renderSceneEpigraphSection(pal, sv, colWidth)
	headerLines += epLines
	vp, totalLines, availLines, _, _ := buildManuscriptViewport(
		pal, sv, m.state, width, colWidth, innerHeight, headerLines, drawerLines,
	)
	return vp, totalLines, availLines, true
}

func (m *Model) buildCurrentBibleViewport() (viewport.Model, int, int, bool) {
	if m.state.View != ViewBible || m.snap == nil || len(m.snap.Notes) == 0 || m.state.EditMode == EditBibleNote {
		return viewport.Model{}, 0, 0, false
	}
	pal, width, colWidth, innerHeight := measureInnerHeight(m.snap, m.state)

	filtered := m.snap.FilterNoteIndices(m.state.BibleFilter)
	activeNote, hasActive, vpColW, maxCardLines := resolveBibleViewportMetrics(
		pal, m.snap, m.state, filtered, width, colWidth, innerHeight,
	)
	if !hasActive {
		return viewport.Model{}, 0, 0, false
	}
	vp, totalLines, availLines := buildBibleViewport(pal, m.snap, m.state, activeNote, vpColW, maxCardLines)
	return vp, totalLines, availLines, true
}

func (m *Model) isReviewMode() bool {
	return m.state.QuickReview && m.state.View == ViewManuscript
}

func (m *Model) isVisualMode() bool {
	return m.state.VisualActive && (m.state.View == ViewManuscript || m.state.View == ViewReference)
}

func (m *Model) hasActiveSingleLineInput() bool {
	return m.state.PromptMode != PromptNone ||
		m.bibleFilterInput.Focused() ||
		m.searchInput.Focused() ||
		m.jumpInput.Focused()
}

func (m *Model) syncMode() {
	switch {
	case m.state.PaletteOpen:
		m.state.Mode = ModeCommand
	case m.state.EditMode != EditNone && !m.state.DraftPaused:
		m.state.Mode = ModeInsert
	case m.hasActiveSingleLineInput():
		m.state.Mode = ModeCommand
	case m.isReviewMode():
		m.state.Mode = ModeReview
	case m.isVisualMode():
		m.state.Mode = ModeVisual
	default:
		m.state.Mode = ModeNormal
	}
}

func (m *Model) openCommandPalette() tea.Cmd {
	m.editorMouseDragging = false
	m.clearCanvasSelection()
	m.palettePrevMode = effectiveStudioMode(m.state)
	if isTextareaEditMode(m.state.EditMode) && m.editor.Focused() {
		m.editor.Blur()
		m.state.EditorView = m.renderLiveEditorView()
	}
	m.state.LeaderPrefix = nil
	m.state.ShowOnboardingTip = false
	m.state.ShowFullHelp = false
	m.state.PaletteOpen = true
	m.state.PaletteIdx = 0
	m.state.Mode = ModeCommand
	m.paletteDynamic = BuildSnapshotPaletteEntries(m.currentSnapshots())
	m.paletteInput.SetValue("")
	cmd := m.paletteInput.Focus()
	m.refreshPaletteEntries()
	return cmd
}

func (m *Model) currentSnapshots() []snapshot.Info {
	if m.snap == nil {
		return nil
	}
	return listProjectSnapshots(m.snap.Project, m.snap)
}

func (m *Model) cancelActiveEdit() {
	m.editor.Blur()
	m.editor.Placeholder = ""
	m.releaseEditLease()
	m.clearAllForms()
	m.clearManuscriptEditorState()
}

func isSafeDuringEdit(actionID string, editMode EditKind) bool {
	if strings.HasPrefix(actionID, "theme:") || strings.HasPrefix(actionID, actionPrefixCompare) {
		return true
	}
	switch resolveCanonicalActionID(actionID) {
	case actionToggleEntities, actionToggleAttr, actionToggleComments,
		actionToggleTags, actionToggleLint,
		actionCycleWidth, actionWidenCol, actionNarrowCol,
		actionToggleFollow, actionHelp,
		actionToggleRefDiff, actionToggleRefSync, actionCycleRefBaseline, actionCycleRefFilter,
		actionRefTabProse, actionRefTabFeedback, actionRefTabContext:
		return true
	case actionToggleZen, actionToggleSpine:
		return isManuscriptEditMode(editMode)
	case actionSaveDraft, actionDiscardDraft:
		return isFullSceneEditMode(editMode)
	default:
		return false
	}
}

func (m *Model) closeCommandPalette(restoreFocus bool) tea.Cmd {
	m.paletteInput.Blur()
	m.paletteInput.SetValue("")
	m.paletteDynamic = nil
	m.state.PaletteOpen = false
	m.state.PaletteQuery = ""
	m.state.PaletteIdx = 0
	m.state.PaletteView = ""
	m.state.PaletteEntries = nil
	m.state.Mode = m.palettePrevMode
	m.syncMode()
	if restoreFocus && m.state.Mode == ModeInsert && m.state.EditMode != EditNone &&
		!m.state.DraftPaused && isTextareaEditMode(m.state.EditMode) {
		cmd := m.editor.Focus()
		m.state.EditorView = m.renderLiveEditorView()
		return cmd
	}
	return nil
}

func (m *Model) refreshPaletteEntries() {
	m.state.PaletteQuery = m.paletteInput.Value()
	m.state.PaletteView = m.paletteInput.View()
	if m.paletteDynamic == nil {
		m.paletteDynamic = BuildSnapshotPaletteEntries(m.currentSnapshots())
	}
	entries := BuildPaletteEntries(m.keys, m.paletteDynamic)
	m.state.PaletteEntries = FuzzyMatchPalette(entries, m.state.PaletteQuery)
	m.state.PaletteIdx = clampIndex(m.state.PaletteIdx, len(m.state.PaletteEntries))
}

func (m *Model) runSelectedPaletteEntry() tea.Cmd {
	if len(m.state.PaletteEntries) == 0 {
		return m.closeCommandPalette(true)
	}
	idx := clampIndex(m.state.PaletteIdx, len(m.state.PaletteEntries))
	entry := m.state.PaletteEntries[idx]
	if m.state.EditMode != EditNone && !m.state.DraftPaused && !isSafeDuringEdit(entry.ActionID, m.state.EditMode) {
		if isFullSceneEditMode(m.state.EditMode) {
			m.pauseSceneRewrite()
		} else {
			m.cancelActiveEdit()
		}
	}
	m.closeCommandPalette(false)
	actionCmd := m.executeActionID(entry.ActionID)
	m.syncMode()
	if m.state.Mode == ModeInsert && !m.state.DraftPaused &&
		isTextareaEditMode(m.state.EditMode) && !m.editor.Focused() {
		focusCmd := m.editor.Focus()
		m.state.EditorView = m.renderLiveEditorView()
		return tea.Batch(actionCmd, focusCmd)
	}
	return actionCmd
}

func (m *Model) handlePaletteKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch normalizeKeyToken(msg.String()) {
	case keyNameEsc:
		return m, m.closeCommandPalette(true)
	case keyNameEnter:
		return m, m.runSelectedPaletteEntry()
	case keyNameDown, keyNameCtrlJ, "ctrl+n":
		if len(m.state.PaletteEntries) > 0 {
			m.state.PaletteIdx = clampIndex(m.state.PaletteIdx+1, len(m.state.PaletteEntries))
		}
		return m, nil
	case keyNameUp, keyNameCtrlK, keyNameCtrlP:
		if len(m.state.PaletteEntries) > 0 {
			m.state.PaletteIdx = clampIndex(m.state.PaletteIdx-1, len(m.state.PaletteEntries))
		}
		return m, nil
	default:
		prevQuery := m.paletteInput.Value()
		var cmd tea.Cmd
		m.paletteInput, cmd = m.paletteInput.Update(msg)
		if m.paletteInput.Value() != prevQuery {
			m.state.PaletteIdx = 0
		}
		m.refreshPaletteEntries()
		return m, cmd
	}
}

func (m *Model) handleKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	if m.confirmDiscard {
		m.confirmDiscard = false
		if msg.String() == "y" || msg.String() == "Y" {
			m.discardSceneRewrite()
			m.refreshRefPaneState(false)
		} else {
			m.state.StatusBanner = "kept unsaved rewrite"
		}
		m.syncMode()
		return m, nil
	}
	if m.state.PaletteOpen {
		return m.handlePaletteKey(msg)
	}
	if m.state.AssetPreviewOpen {
		return m.handleLightboxKey(msg)
	}
	if !m.hasActiveSingleLineInput() && m.keys.MatchesDirect(actionCommandPalette, msg.String()) {
		return m, m.openCommandPalette()
	}
	if m.state.EditMode != EditNone && !m.state.DraftPaused {
		mdl, cmd := m.handleEditorKey(msg)
		m.syncMode()
		return mdl, cmd
	}
	if mdl, cmd, handled := m.handleSingleLineInputKey(msg); handled {
		m.syncMode()
		return mdl, cmd
	}
	if len(m.state.LeaderPrefix) > 0 {
		cmd := m.handleLeaderContinuationKey(msg)
		m.syncMode()
		return m, cmd
	}
	if m.shouldStartLeader(msg) {
		m.state.LeaderPrefix = []string{m.keys.LeaderKey}
		m.state.ShowOnboardingTip = false
		m.state.StatusBanner = ""
		return m, nil
	}
	if m.isReviewMode() {
		cmd := m.handleReviewModeKey(msg)
		m.syncMode()
		return m, cmd
	}
	if m.isVisualMode() {
		cmd := m.handleVisualModeKey(msg)
		m.syncMode()
		return m, cmd
	}
	cmd, handled := m.handleNormalKey(msg)
	if !handled {
		if hint, ok := m.keys.RetiredClassicHint(msg.String()); ok {
			m.state.StatusBanner = hint
		}
	}
	m.syncMode()
	return m, cmd
}

func (m *Model) handleSingleLineInputKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd, bool) {
	switch {
	case m.state.PromptMode != PromptNone:
		mdl, cmd := m.handlePromptKey(msg)
		if m.state.PromptMode == PromptNone {
			cmd = batchNonNilCmds(cmd, m.syncAssetPreviews())
		}
		return mdl, cmd, true
	case m.bibleFilterInput.Focused():
		mdl, cmd := m.handleBibleFilterKey(msg)
		return mdl, cmd, true
	case m.searchInput.Focused():
		mdl, cmd := m.handleSearchKey(msg)
		return mdl, cmd, true
	case m.jumpInput.Focused():
		mdl, cmd := m.handleJumpKey(msg)
		return mdl, cmd, true
	default:
		return m, nil, false
	}
}

func (m *Model) shouldStartLeader(msg tea.KeyPressMsg) bool {
	return m.keys.LeaderKey != "" &&
		!m.isReviewMode() &&
		!m.isVisualMode() &&
		normalizeKeyToken(msg.String()) == m.keys.LeaderKey &&
		m.keys.HasLeaderPrefix([]string{m.keys.LeaderKey})
}

func (m *Model) handleLeaderContinuationKey(msg tea.KeyPressMsg) tea.Cmd {
	tok := normalizeKeyToken(msg.String())
	if tok == keyNameEsc {
		m.confirmDeleteMatterID = ""
		m.state.LeaderPrefix = nil
		return nil
	}
	if tok == "" {
		m.confirmDeleteMatterID = ""
		m.state.LeaderPrefix = nil
		m.state.StatusBanner = unboundSequenceBanner
		return nil
	}
	nextSeq := append(slices.Clone(m.state.LeaderPrefix), tok)
	if actionID, ok := m.keys.MatchLeaderSequence(nextSeq); ok {
		m.state.LeaderPrefix = nil
		m.state.ShowOnboardingTip = false
		m.state.StatusBanner = ""
		return m.executeActionID(actionID)
	}
	if m.keys.HasLeaderPrefix(nextSeq) {
		m.state.LeaderPrefix = nextSeq
		return nil
	}
	m.confirmDeleteMatterID = ""
	m.state.LeaderPrefix = nil
	m.state.StatusBanner = unboundSequenceBanner
	return nil
}

func (m *Model) handleReviewModeKey(msg tea.KeyPressMsg) tea.Cmd {
	keyStr := normalizeKeyToken(msg.String())
	if cmd, handled := m.handleReviewTagOrCommentKey(keyStr); handled {
		return cmd
	}
	switch {
	case key.Matches(msg, m.keys.Quit):
		return m.executeActionID(actionQuit)
	case key.Matches(msg, m.keys.Help):
		return m.executeActionID(actionHelp)
	case key.Matches(msg, m.keys.Jump):
		return m.executeActionID(actionCommand)
	case key.Matches(msg, m.keys.LineDown, m.keys.LineUp):
		return m.handleLineScrollKey(msg)
	case m.isMovementKey(msg):
		m.state.StatusBanner = ""
		m.moveCursorKey(msg)
		m.keepManuscriptCursorVisible()
		m.broadcastFocus()
	}
	return nil
}

func (m *Model) handleReviewTagOrCommentKey(keyStr string) (tea.Cmd, bool) {
	switch {
	case keyStr == keyNameEsc || m.keys.MatchesDirect(actionEnterReview, keyStr):
		m.clearCanvasSelection()
		m.state.QuickReview = false
		m.state.Mode = ModeNormal
		m.state.StatusBanner = "quick review OFF"
		m.broadcastFocus()
		return nil, true
	case m.keys.MatchesDirect(actionTagSlow, keyStr):
		m.toggleParagraphReviewTag(core.ReviewTagSlow)
	case m.keys.MatchesDirect(actionTagConfusing, keyStr):
		m.toggleParagraphReviewTag(core.ReviewTagConfusing)
	case m.keys.MatchesDirect(actionTagClunky, keyStr):
		m.toggleParagraphReviewTag(core.ReviewTagClunky)
	case keyStr == "c" || m.keys.MatchesDirect(actionAddComment, keyStr):
		return m.beginPrompt(PromptAddComment), true
	case keyStr == "r" || keyStr == "R" || m.keys.MatchesDirect(actionResolveComment, keyStr):
		m.resolveActiveComment()
	case keyStr == "x" || keyStr == "X" || keyStr == keyNameBackspace || m.keys.MatchesDirect(actionClearTag, keyStr):
		m.clearParagraphReviewTags()
	case keyStr == "n" || keyStr == "." || m.keys.MatchesDirect(actionNextTag, keyStr):
		m.stepTaggedParagraph(1, "")
		return nil, true
	case keyStr == "p" || keyStr == "," || m.keys.MatchesDirect(actionPrevTag, keyStr):
		m.stepTaggedParagraph(-1, "")
		return nil, true
	default:
		return nil, false
	}
	m.keepManuscriptCursorVisible()
	m.broadcastFocus()
	return nil, true
}

func (m *Model) handleNormalKey(msg tea.KeyPressMsg) (tea.Cmd, bool) {
	if normalizeKeyToken(msg.String()) == keyNameEsc &&
		(m.state.CanvasSel.active || m.pendingCanvasClick != nil) {
		m.clearCanvasSelection()
		return nil, true
	}
	if m.state.View == ViewMatter && m.handleMatterLocalKey(msg) {
		m.broadcastFocus()
		return nil, true
	}
	if m.keys.Preset == KeymapPresetModal && normalizeKeyToken(msg.String()) == "p" && m.canPreviewAssetWithP() {
		return m.openAssetLightbox(), true
	}
	if m.isRefPaneFocused() && m.handleRefPaneLocalKey(msg) {
		return m.syncAssetPreviews(), true
	}
	if cmd, handled := m.handleOverlayOrActionKey(msg); handled {
		return cmd, true
	}
	m.state.StatusBanner = ""
	m.confirmDeleteMatterID = ""
	if m.handleNavOrToggleKey(msg) {
		m.keepManuscriptCursorVisible()
		m.broadcastFocus()
		return m.syncAssetPreviews(), true
	}
	return nil, false
}

func (m *Model) executeActionID(actionID string) tea.Cmd {
	if preset, ok := strings.CutPrefix(actionID, "theme:"); ok {
		preset = strings.TrimSpace(preset)
		if preset != "" {
			m.state.Theme = core.StudioThemeConfig{Preset: preset}
			m.state.StatusBanner = "theme:" + DeriveThemeColors(m.state.Theme).Preset
		}
		return nil
	}
	if ref, ok := strings.CutPrefix(actionID, actionPrefixCompare); ok {
		m.executeCompareRef(ref)
		m.keepManuscriptCursorVisible()
		m.broadcastFocus()
		return nil
	}
	id := resolveCanonicalActionID(actionID)
	if id != actionDeleteMatter {
		m.confirmDeleteMatterID = ""
	}
	if m.executeViewAction(id) || m.executeLayerOrToggleAction(id) || m.executeMatterAction(id) {
		return m.syncAssetPreviews()
	}
	if cmd, handled := m.executeRewriteAction(id); handled {
		return batchNonNilCmds(cmd, m.syncAssetPreviews())
	}
	if cmd, handled := m.executePromptOrEditAction(id); handled {
		return cmd
	}
	m.executeNavOrReviewAction(id)
	return m.syncAssetPreviews()
}

func (m *Model) executeViewAction(id string) bool {
	switch id {
	case actionViewManuscript:
		m.switchView(ViewManuscript)
	case actionViewBible:
		m.switchView(ViewBible)
	case actionViewOutline:
		m.switchView(ViewOutline)
	case actionViewStats:
		m.switchView(ViewStats)
	case actionViewSearch:
		m.switchView(ViewSearch)
	case actionViewReference:
		m.switchView(ViewReference)
	case actionViewMatter:
		m.switchView(ViewMatter)
	case actionNextView:
		m.cycleView(1)
		m.afterViewChange()
	case actionPrevView:
		m.cycleView(-1)
		m.afterViewChange()
	default:
		return false
	}
	return true
}

func (m *Model) executeRewriteAction(id string) (tea.Cmd, bool) {
	switch id {
	case actionFocusLeft:
		if isSplitLayoutActive(m.state, m.state.Width) {
			if m.state.FocusPane != PaneLeft {
				m.exitVisualMode()
			}
			m.state.FocusPane = PaneLeft
		}
	case actionFocusRight:
		if isSplitLayoutActive(m.state, m.state.Width) {
			if m.state.FocusPane != PaneRight {
				m.exitVisualMode()
			}
			m.state.FocusPane = PaneRight
		}
	case actionTogglePaneFocus:
		if m.state.View == ViewManuscript && isSplitLayoutActive(m.state, m.state.Width) {
			m.exitVisualMode()
			if m.state.FocusPane == PaneLeft {
				m.state.FocusPane = PaneRight
			} else {
				m.state.FocusPane = PaneLeft
			}
		}
	case actionToggleSplit:
		m.toggleSplitPane()
	case actionRewriteScene:
		cmd := m.beginSceneRewrite(false)
		if isSceneRewriteMode(m.state.EditMode) {
			m.refreshRefPaneState(true)
		}
		return cmd, true
	case actionRewriteSceneClean:
		cmd := m.beginSceneRewrite(true)
		if isSceneRewriteMode(m.state.EditMode) {
			m.refreshRefPaneState(true)
		}
		return cmd, true
	case actionToggleRefDiff:
		m.toggleRefDiff()
	case actionToggleRefSync:
		m.toggleRefAutoSync()
	case actionCycleRefBaseline:
		m.cycleRefBaseline(1)
	case actionCycleRefFilter:
		m.cycleRefFilter()
	case actionArchiveDarling:
		m.archiveActiveParagraphDarling()
	case actionRefTabProse:
		m.setRefTab(RefTabProse)
	case actionRefTabFeedback:
		m.setRefTab(RefTabFeedback)
	case actionRefTabContext:
		m.setRefTab(RefTabContext)
	case actionSaveDraft:
		m.saveActiveRewriteDraft()
	case actionDiscardDraft:
		m.requestDiscardRewriteDraft()
	default:
		return nil, false
	}
	return nil, true
}

func (m *Model) executeLayerOrToggleAction(id string) bool {
	switch id {
	case actionToggleEntities:
		m.toggleDisplayLayer(LayerEntities)
	case actionToggleAttr:
		m.toggleDisplayLayer(LayerAttribution)
	case actionToggleComments:
		m.toggleDisplayLayer(LayerComments)
	case actionToggleTags:
		m.toggleDisplayLayer(LayerTags)
	case actionToggleLint:
		m.toggleDisplayLayer(LayerLint)
	case actionToggleZen:
		m.toggleZenMode()
	case actionToggleSpine:
		m.clearCanvasSelection()
		m.exitVisualMode()
		m.state.SpineOpen = !m.state.SpineOpen
		if m.state.SpineOpen && m.state.SplitOpen {
			m.state.SplitOpen = false
			m.state.FocusPane = PaneRight
			m.configureEditorSize(m.state.Width, m.state.Height, m.state.ColumnWidth)
		}
		m.state.View = ViewManuscript
		m.keepManuscriptCursorVisible()
		m.broadcastFocus()
	case actionCycleWidth:
		m.cycleColumnWidth()
		m.applyWidthChange()
	case actionWidenCol:
		m.adjustColumnWidth(ColWidthStep)
		m.applyWidthChange()
	case actionNarrowCol:
		m.adjustColumnWidth(-ColWidthStep)
		m.applyWidthChange()
	case actionToggleFollow:
		m.state.Follow = !m.state.Follow
		m.state.StatusBanner = ""
	case actionToggleLinks:
		if m.state.View == ViewStats {
			m.state.StatsExpandChaps = !m.state.StatsExpandChaps
		} else {
			m.clearCanvasSelection()
			m.state.BibleLinksExpanded = !m.state.BibleLinksExpanded
		}
	case actionToggleCorkboard:
		if m.state.View == ViewStats {
			m.toggleStatsTab(1)
		} else {
			m.state.OutlineCorkboard = !m.state.OutlineCorkboard
		}
	case actionReload:
		m.reloadAndRefreshRef(true)
		m.state.StatusBanner = "reloaded"
	case actionHelp:
		m.state.ShowOnboardingTip = false
		m.state.ShowFullHelp = !m.state.ShowFullHelp
	case actionEnterReview:
		m.toggleQuickReviewMode()
		m.broadcastFocus()
	case actionResolveComment:
		m.resolveActiveComment()
		m.keepManuscriptCursorVisible()
		m.broadcastFocus()
	case actionNextTag:
		m.stepTaggedParagraph(1, "")
	case actionPrevTag:
		m.stepTaggedParagraph(-1, "")
	case actionBackNote:
		m.popNoteHistory()
	default:
		return false
	}
	return true
}

func (m *Model) executePromptOrEditAction(id string) (tea.Cmd, bool) {
	switch id {
	case actionQuit:
		if m.hasDirtySceneRewrite() {
			m.state.StatusBanner = dirtyRewriteGuardBanner
			return nil, true
		}
		m.releaseEditLease()
		if delCmd := m.media.DeleteAllCmd(); delCmd != nil {
			return tea.Sequence(delCmd, tea.Quit), true
		}
		return tea.Quit, true
	case actionPreviewAsset:
		return m.openAssetLightbox(), true
	case actionOpenAsset:
		return m.openActiveAssetExternally(), true
	case actionNextAsset:
		return m.stepAsset(1), true
	case actionPrevAsset:
		return m.stepAsset(-1), true
	case actionCommandPalette:
		return m.openCommandPalette(), true
	case actionAddComment:
		return m.beginPrompt(PromptAddComment), true
	case actionNewScene:
		return m.beginPrompt(PromptNewScene), true
	case actionNewChapter:
		return m.beginPrompt(PromptNewChapter), true
	case actionRenameChapter:
		return m.beginPrompt(PromptRenameChapter), true
	case actionRenameScene:
		return m.beginPrompt(PromptRenameScene), true
	case actionNewNote:
		return m.beginPrompt(PromptNewNote), true
	case actionLinkAsset:
		return m.beginPrompt(PromptLinkAsset), true
	case actionInsert:
		return m.beginEditAction(EditParagraph), true
	case actionInsertBelow:
		if m.state.View != ViewManuscript {
			m.state.View = ViewManuscript
		}
		return m.beginManuscriptEdit(EditInsertBelow), true
	case actionInsertAbove:
		if m.state.View != ViewManuscript {
			m.state.View = ViewManuscript
		}
		return m.beginManuscriptEdit(EditInsertAbove), true
	case actionDraftScene:
		return m.beginSceneDraft(), true
	case actionCommand:
		return m.beginJumpPrompt(), true
	case actionSearch:
		return m.beginSearchPrompt(), true
	case actionFilterBible:
		return m.beginBibleFilterPrompt(), true
	case actionOpenSelection:
		return m.executeOpenSelectionAction(), true
	default:
		return m.executeClipboardOrUndoAction(id)
	}
}

func (m *Model) executeOpenSelectionAction() tea.Cmd {
	if m.state.View == ViewManuscript && effectiveKeymapPreset(m.state) == KeymapPresetModal {
		if m.isRefPaneFocused() {
			return nil
		}
		return m.beginManuscriptEdit(EditParagraph)
	}
	if m.state.View == ViewMatter {
		return m.beginMatterProseEdit()
	}
	m.state.StatusBanner = ""
	m.activateCurrentItem(true)
	m.keepManuscriptCursorVisible()
	m.broadcastFocus()
	return nil
}

func (m *Model) executeClipboardOrUndoAction(id string) (tea.Cmd, bool) {
	switch id {
	case actionEnterVisual:
		m.enterOrToggleVisualMode()
		return nil, true
	case actionYankPara:
		return m.yankActiveSelection(), true
	case actionYankScene:
		return m.yankActiveSceneOrNote(), true
	case actionCutPara:
		return m.cutActiveSelection(), true
	case actionPasteBelow:
		return m.pasteIntoManuscript(false), true
	case actionPasteAbove:
		return m.pasteIntoManuscript(true), true
	case actionUndoEdit:
		m.undoManuscriptEdit()
		return nil, true
	case actionRedoEdit:
		m.redoManuscriptEdit()
		return nil, true
	default:
		return nil, false
	}
}

func (m *Model) executeNavOrReviewAction(id string) {
	switch id {
	case actionInspect:
		m.executeInspectAction()
	case actionNextLink:
		m.stepBibleLink(1)
	case actionPrevLink:
		m.stepBibleLink(-1)
	case actionTagSlow:
		m.toggleParagraphReviewTag(core.ReviewTagSlow)
	case actionTagConfusing:
		m.toggleParagraphReviewTag(core.ReviewTagConfusing)
	case actionTagClunky:
		m.toggleParagraphReviewTag(core.ReviewTagClunky)
	case actionClearTag:
		m.clearParagraphReviewTags()
	case actionLineDown:
		m.scrollLine(1)
		return
	case actionLineUp:
		m.scrollLine(-1)
		return
	default:
		if delta, scope, ok := movementForActionID(id); ok {
			m.moveCursor(delta, scope)
		} else {
			return
		}
	}
	m.keepManuscriptCursorVisible()
	m.broadcastFocus()
}

func movementForActionID(id string) (int, moveScope, bool) {
	switch id {
	case keyNameDown:
		return 1, scopePara, true
	case keyNameUp:
		return -1, scopePara, true
	case actionPageDown:
		return pageJumpCount, scopePage, true
	case actionPageUp:
		return -pageJumpCount, scopePage, true
	case actionSceneStart:
		return -1, scopeSceneEdge, true
	case actionSceneEnd:
		return 1, scopeSceneEdge, true
	case actionNovelStart:
		return -1, scopeNovelEdge, true
	case actionNovelEnd:
		return 1, scopeNovelEdge, true
	case actionNextScene:
		return 1, scopeScene, true
	case actionPrevScene:
		return -1, scopeScene, true
	case actionNextChapter:
		return 1, scopeChapter, true
	case actionPrevChapter:
		return -1, scopeChapter, true
	case actionNextAct:
		return 1, scopeAct, true
	case actionPrevAct:
		return -1, scopeAct, true
	default:
		return 0, scopePara, false
	}
}

func (m *Model) setView(v ViewMode) {
	m.clearCanvasSelection()
	m.exitVisualMode()
	m.state.View = v
	if v != ViewManuscript {
		m.state.QuickReview = false
	}
	if v == ViewStats && m.snap != nil {
		m.snap.EnsureStats()
	}
	if v == ViewReference {
		m.refreshRefPaneState(true)
	}
	if v == ViewManuscript && m.state.SplitOpen &&
		(!m.state.RefMentionsLoaded || (m.state.RefFilter.Active() && len(m.state.RefFiltered) == 0)) {
		m.refreshRefMentions()
		m.refreshRefFiltered()
	}
	m.syncMode()
}

func (m *Model) switchView(v ViewMode) {
	m.setView(v)
	m.afterViewChange()
}

func (m *Model) afterViewChange() {
	if m.state.View != ViewManuscript {
		m.state.QuickReview = false
	}
	if m.state.View == ViewStats && m.snap != nil {
		m.snap.EnsureStats()
	}
	if m.state.View == ViewReference {
		m.refreshRefPaneState(false)
	}
	m.syncMode()
	m.keepManuscriptCursorVisible()
	m.broadcastFocus()
}

func (m *Model) toggleDisplayLayer(layer DisplayLayer) {
	m.clearCanvasSelection()
	m.state.Layers = ToggleLayer(m.state.Layers, layer)
	if layer == LayerLint && HasLayer(m.state.Layers, LayerLint) && m.snap != nil {
		m.snap.EnsureLint(m.state.SceneIdx)
	}
	if layer == LayerEntities {
		m.refreshRefMentions()
		m.refreshRefFiltered()
	}
	m.keepManuscriptCursorVisible()
	m.broadcastFocus()
}

func (m *Model) applyWidthChange() {
	m.clearCanvasSelection()
	m.configureEditorSize(m.state.Width, m.state.Height, m.state.ColumnWidth)
	m.realignOrClampRefScroll()
	m.keepManuscriptCursorVisible()
	m.broadcastFocus()
}

func (m *Model) beginJumpPrompt() tea.Cmd {
	m.jumpInput.SetValue("")
	cmd := m.jumpInput.Focus()
	m.syncJumpState()
	return cmd
}

func (m *Model) beginSearchPrompt() tea.Cmd {
	m.setView(ViewSearch)
	m.searchInput.SetValue(m.state.SearchQuery)
	cmd := m.searchInput.Focus()
	m.syncSearchState()
	return cmd
}

func (m *Model) beginBibleFilterPrompt() tea.Cmd {
	m.setView(ViewBible)
	m.bibleFilterInput.SetValue(m.state.BibleFilter)
	cmd := m.bibleFilterInput.Focus()
	m.syncBibleFilterState()
	return cmd
}

func (m *Model) handleLineScrollKey(msg tea.KeyPressMsg) tea.Cmd {
	m.state.StatusBanner = ""
	delta := 1
	if key.Matches(msg, m.keys.LineUp) {
		delta = -1
	}
	m.scrollLine(delta)
	return nil
}

func (m *Model) isMovementKey(msg tea.KeyPressMsg) bool {
	return key.Matches(msg,
		m.keys.Down, m.keys.Up, m.keys.PageDown, m.keys.PageUp,
		m.keys.SceneStart, m.keys.SceneEnd, m.keys.NovelStart, m.keys.NovelEnd,
		m.keys.NextScene, m.keys.PrevScene, m.keys.NextChapter, m.keys.PrevChapter,
		m.keys.NextAct, m.keys.PrevAct,
	)
}

func (m *Model) handleOverlayOrActionKey(msg tea.KeyPressMsg) (tea.Cmd, bool) {
	switch {
	case key.Matches(msg, m.keys.Quit):
		return m.executeActionID(actionQuit), true
	case key.Matches(msg, m.keys.Help):
		return m.executeActionID(actionHelp), true
	case key.Matches(msg, m.keys.ToggleFollow):
		return m.executeActionID(actionToggleFollow), true
	case key.Matches(msg, m.keys.ToggleReview):
		return m.executeActionID(actionEnterReview), true
	case m.state.View == ViewManuscript && key.Matches(msg, m.keys.NextTag):
		return m.executeActionID(actionNextTag), true
	case m.state.View == ViewManuscript && key.Matches(msg, m.keys.PrevTag):
		return m.executeActionID(actionPrevTag), true
	case key.Matches(msg, m.keys.Reload):
		return m.executeActionID(actionReload), true
	case m.state.View == ViewBible && key.Matches(msg, m.keys.FilterBible, m.keys.Search):
		return m.beginBibleFilterPrompt(), true
	case m.state.View == ViewBible && key.Matches(msg, m.keys.ToggleLinks):
		m.clearCanvasSelection()
		m.state.BibleLinksExpanded = !m.state.BibleLinksExpanded
		return nil, true
	case m.state.View == ViewStats && key.Matches(msg, m.keys.ToggleLinks):
		m.state.StatsExpandChaps = !m.state.StatsExpandChaps
		return nil, true
	case key.Matches(msg, m.keys.Search):
		return m.beginSearchPrompt(), true
	case key.Matches(msg, m.keys.Jump):
		return m.beginJumpPrompt(), true
	}
	if cmd, handled := m.handleEditAndCreationKey(msg); handled {
		return cmd, true
	}
	return m.handleLayoutAndScrollKey(msg)
}

func (m *Model) handleEditAndCreationKey(msg tea.KeyPressMsg) (tea.Cmd, bool) {
	switch {
	case key.Matches(msg, m.keys.Edit):
		return m.executeActionID(actionInsert), true
	case key.Matches(msg, m.keys.InsertBelow) && m.state.View == ViewManuscript:
		return m.beginManuscriptEdit(EditInsertBelow), true
	case key.Matches(msg, m.keys.InsertAbove) && m.state.View == ViewManuscript:
		return m.beginManuscriptEdit(EditInsertAbove), true
	case key.Matches(msg, m.keys.DraftScene) && m.state.View == ViewManuscript:
		return m.executeActionID(actionDraftScene), true
	case key.Matches(msg, m.keys.NewNote):
		return m.executeActionID(actionNewNote), true
	case key.Matches(msg, m.keys.NewItem):
		if m.keys.Preset == KeymapPresetClassic {
			return m.beginNewItemPrompt(), true
		}
		return m.executeActionID(actionNewScene), true
	case key.Matches(msg, m.keys.NewChapter):
		return m.executeActionID(actionNewChapter), true
	case key.Matches(msg, m.keys.RenameChapter):
		return m.executeActionID(actionRenameChapter), true
	case key.Matches(msg, m.keys.RenameScene):
		return m.executeActionID(actionRenameScene), true
	case key.Matches(msg, m.keys.AddComment) && m.state.View == ViewManuscript:
		return m.executeActionID(actionAddComment), true
	case key.Matches(msg, m.keys.ResolveComment) && m.state.View == ViewManuscript:
		return m.executeActionID(actionResolveComment), true
	}
	return nil, false
}

func (m *Model) handleClipboardAndUndoKey(msg tea.KeyPressMsg) (tea.Cmd, bool) {
	inLiveManuscript := m.state.View == ViewManuscript && !m.isRefPaneFocused()
	switch {
	case key.Matches(msg, m.keys.EnterVisual):
		return m.executeActionID(actionEnterVisual), true
	case key.Matches(msg, m.keys.YankPara) && (inLiveManuscript || m.state.View == ViewBible):
		return m.executeActionID(actionYankPara), true
	case key.Matches(msg, m.keys.YankScene) &&
		(m.state.View == ViewManuscript || m.state.View == ViewReference || m.state.View == ViewBible):
		return m.executeActionID(actionYankScene), true
	case key.Matches(msg, m.keys.CutPara) && inLiveManuscript:
		return m.executeActionID(actionCutPara), true
	case key.Matches(msg, m.keys.PasteBelow) && inLiveManuscript:
		return m.executeActionID(actionPasteBelow), true
	case key.Matches(msg, m.keys.PasteAbove) && inLiveManuscript:
		return m.executeActionID(actionPasteAbove), true
	case key.Matches(msg, m.keys.UndoEdit) && inLiveManuscript:
		return m.executeActionID(actionUndoEdit), true
	case key.Matches(msg, m.keys.RedoEdit) && inLiveManuscript:
		return m.executeActionID(actionRedoEdit), true
	default:
		return nil, false
	}
}

func (m *Model) executeMatterAction(id string) bool {
	switch id {
	case actionNewMatter:
		m.beginMatterNewForm()
	case actionEditMatterMeta:
		m.beginMatterMetaForm()
	case actionDeleteMatter:
		m.confirmOrDeleteActiveMatter()
	case actionChapterEpigraph:
		m.beginChapterEpigraphForm()
	default:
		return false
	}
	return true
}

func (m *Model) handleMatterActionKey(msg tea.KeyPressMsg) (tea.Cmd, bool) {
	switch {
	case key.Matches(msg, m.keys.NewMatter):
		return m.executeActionID(actionNewMatter), true
	case key.Matches(msg, m.keys.EditMatterMeta):
		return m.executeActionID(actionEditMatterMeta), true
	case key.Matches(msg, m.keys.DeleteMatter):
		return m.executeActionID(actionDeleteMatter), true
	case key.Matches(msg, m.keys.ChapterEpigraph):
		return m.executeActionID(actionChapterEpigraph), true
	default:
		return nil, false
	}
}

func (m *Model) stepTaggedParagraph(dir int, filterTag core.ReviewTag) {
	scIdx, pIdx, tag, ok := m.snap.NextTaggedParagraph(m.state.SceneIdx, m.state.ParaIdx, dir, filterTag)
	if !ok {
		if filterTag != "" {
			m.state.StatusBanner = fmt.Sprintf("no paragraphs tagged [%s]", filterTag)
		} else {
			m.state.StatusBanner = "no review tags found"
		}
		return
	}
	if !m.jumpToSceneIndex(scIdx, pIdx) {
		return
	}
	m.state.View = ViewManuscript
	sv := m.snap.Scenes[scIdx]
	m.state.StatusBanner = fmt.Sprintf("→ [%s] Sc %d.%d ¶%d", tag, sv.ChapterNum, sv.Scene.SceneInChap, pIdx+1)
	m.keepManuscriptCursorVisible()
	m.broadcastFocus()
}

func (m *Model) toggleZenMode() {
	m.clearCanvasSelection()
	m.state.ZenMode = !m.state.ZenMode
	if m.state.ZenMode {
		zenKey := nonEmpty(m.keys.DisplayShortcut(actionToggleZen), ":zen")
		m.state.StatusBanner = fmt.Sprintf("zen mode ON (press %s to restore chrome)", zenKey)
	} else {
		m.state.StatusBanner = "zen mode OFF"
	}
	if m.state.EditMode != EditNone {
		m.configureEditorSize(m.state.Width, m.state.Height, m.state.ColumnWidth)
	}
	m.keepManuscriptCursorVisible()
	m.broadcastFocus()
}

func (m *Model) handleLayoutAndScrollKey(msg tea.KeyPressMsg) (tea.Cmd, bool) {
	if cmd, handled := m.handleClipboardAndUndoKey(msg); handled {
		return cmd, true
	}
	switch {
	case m.state.View == ViewManuscript && isSplitLayoutActive(m.state, m.state.Width) &&
		key.Matches(msg, m.keys.TogglePaneFocus):
		return m.executeActionID(actionTogglePaneFocus), true
	case key.Matches(msg, m.keys.OpenSelection):
		return m.executeActionID(actionOpenSelection), true
	case key.Matches(msg, m.keys.FocusLeft):
		return m.executeActionID(actionFocusLeft), true
	case key.Matches(msg, m.keys.FocusRight):
		return m.executeActionID(actionFocusRight), true
	case key.Matches(msg, m.keys.ToggleZen):
		return m.executeActionID(actionToggleZen), true
	case key.Matches(msg, m.keys.ToggleSpine) && m.state.View == ViewManuscript:
		return m.executeActionID(actionToggleSpine), true
	case key.Matches(msg, m.keys.ToggleCorkboard) && m.state.View == ViewOutline:
		m.state.OutlineCorkboard = !m.state.OutlineCorkboard
		return nil, true
	case key.Matches(msg, m.keys.ToggleCorkboard) && m.state.View == ViewStats:
		m.toggleStatsTab(1)
		return nil, true
	case key.Matches(msg, m.keys.CycleWidth):
		return m.executeActionID(actionCycleWidth), true
	case key.Matches(msg, m.keys.WidenCol):
		return m.executeActionID(actionWidenCol), true
	case key.Matches(msg, m.keys.NarrowCol):
		return m.executeActionID(actionNarrowCol), true
	case key.Matches(msg, m.keys.LineDown, m.keys.LineUp):
		return m.handleLineScrollKey(msg), true
	}
	return m.handleMatterActionKey(msg)
}

func (m *Model) beginNewItemPrompt() tea.Cmd {
	switch m.state.View {
	case ViewBible:
		return m.beginPrompt(PromptNewNote)
	case ViewManuscript, ViewOutline:
		return m.beginPrompt(PromptNewScene)
	case ViewMatter:
		m.beginMatterNewForm()
		return nil
	case ViewStats, ViewSearch, ViewReference:
		return nil
	}
	return nil
}

func (m *Model) handleNavOrToggleKey(msg tea.KeyPressMsg) bool {
	switch {
	case m.state.View == ViewBible && key.Matches(msg, m.keys.NextLink):
		m.stepBibleLink(1)
	case m.state.View == ViewBible && key.Matches(msg, m.keys.PrevLink):
		m.stepBibleLink(-1)
	case m.state.View == ViewBible && key.Matches(msg, m.keys.BackNote):
		m.popNoteHistory()
	case key.Matches(msg, m.keys.Inspect):
		m.executeInspectAction()
	case key.Matches(msg, m.keys.NextView):
		m.cycleView(1)
	case key.Matches(msg, m.keys.PrevView):
		m.cycleView(-1)
	case key.Matches(msg, m.keys.View1):
		m.setView(ViewManuscript)
	case key.Matches(msg, m.keys.View2):
		m.setView(ViewBible)
	case key.Matches(msg, m.keys.View3):
		m.setView(ViewOutline)
	case key.Matches(msg, m.keys.View4):
		m.setView(ViewStats)
	case key.Matches(msg, m.keys.View5):
		m.setView(ViewSearch)
	case key.Matches(msg, m.keys.View6):
		m.setView(ViewReference)
	case key.Matches(msg, m.keys.View7):
		m.setView(ViewMatter)
	case key.Matches(msg, m.keys.ToggleEntity, m.keys.ToggleAttr, m.keys.ToggleComment, m.keys.ToggleTags, m.keys.ToggleLint):
		m.toggleLayerKey(msg)
	case m.isMovementKey(msg):
		m.moveCursorKey(msg)
	default:
		return false
	}
	return true
}

func (m *Model) handleSearchKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case keyNameEsc:
		m.searchInput.Blur()
		m.syncSearchState()
		return m, nil
	case keyNameEnter:
		m.searchInput.Blur()
		m.state.SearchIdx = 0
		m.syncSearchState()
		m.broadcastFocus()
		return m, nil
	default:
		var cmd tea.Cmd
		m.searchInput, cmd = m.searchInput.Update(msg)
		m.state.SearchIdx = 0
		m.syncSearchState()
		return m, cmd
	}
}

func (m *Model) syncSearchState() {
	m.state.SearchInputActive = m.searchInput.Focused()
	m.state.SearchQuery = m.searchInput.Value()
	m.state.SearchInputView = m.searchInput.View()
}

func (m *Model) handleJumpKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case keyNameEsc:
		m.jumpInput.Blur()
		m.syncJumpState()
		return m, nil
	case keyNameEnter:
		target := m.jumpInput.Value()
		m.jumpInput.Blur()
		m.syncJumpState()
		m.syncMode()
		cmd, ok := m.applyJumpQuery(target)
		if ok {
			m.keepManuscriptCursorVisible()
			m.broadcastFocus()
		}
		return m, cmd
	default:
		var cmd tea.Cmd
		m.jumpInput, cmd = m.jumpInput.Update(msg)
		m.syncJumpState()
		return m, cmd
	}
}

func (m *Model) syncJumpState() {
	m.state.JumpInputActive = m.jumpInput.Focused()
	m.state.JumpInputView = m.jumpInput.View()
}

func (m *Model) handleBibleFilterKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case keyNameEsc:
		m.bibleFilterInput.Blur()
		m.bibleFilterInput.SetValue("")
		m.state.BibleFilter = ""
		m.state.BibleScrollOffset = 0
		m.state.BibleLinkIdx = 0
		m.syncBibleFilterState()
		return m, m.syncAssetPreviews()
	case keyNameEnter:
		m.bibleFilterInput.Blur()
		m.syncBibleFilterState()
		m.snapToFirstFilteredNote()
		m.broadcastFocus()
		return m, m.syncAssetPreviews()
	default:
		var cmd tea.Cmd
		m.bibleFilterInput, cmd = m.bibleFilterInput.Update(msg)
		m.syncBibleFilterState()
		m.snapToFirstFilteredNote()
		return m, batchNonNilCmds(cmd, m.syncAssetPreviews())
	}
}

func (m *Model) syncBibleFilterState() {
	m.state.BibleFilterActive = m.bibleFilterInput.Focused()
	m.state.BibleFilter = m.bibleFilterInput.Value()
	m.state.BibleFilterView = m.bibleFilterInput.View()
}

func (m *Model) snapToFirstFilteredNote() {
	filtered := m.snap.FilterNoteIndices(m.state.BibleFilter)
	if len(filtered) > 0 && !slices.Contains(filtered, m.state.NoteIdx) {
		m.clearCanvasSelection()
		m.state.NoteIdx = filtered[0]
		m.state.BibleLinkIdx = 0
		m.state.BibleScrollOffset = 0
	}
}

func (m *Model) toggleLayerKey(msg tea.KeyPressMsg) {
	m.clearCanvasSelection()
	switch {
	case key.Matches(msg, m.keys.ToggleEntity):
		m.state.Layers = ToggleLayer(m.state.Layers, LayerEntities)
		m.refreshRefMentions()
		m.refreshRefFiltered()
	case key.Matches(msg, m.keys.ToggleAttr):
		m.state.Layers = ToggleLayer(m.state.Layers, LayerAttribution)
	case key.Matches(msg, m.keys.ToggleComment):
		m.state.Layers = ToggleLayer(m.state.Layers, LayerComments)
	case key.Matches(msg, m.keys.ToggleTags):
		m.state.Layers = ToggleLayer(m.state.Layers, LayerTags)
	case key.Matches(msg, m.keys.ToggleLint):
		m.state.Layers = ToggleLayer(m.state.Layers, LayerLint)
		if HasLayer(m.state.Layers, LayerLint) {
			m.snap.EnsureLint(m.state.SceneIdx)
		}
	}
}

type moveScope int

const (
	scopePara moveScope = iota
	scopePage
	scopeScene
	scopeChapter
	scopeAct
	scopeSceneEdge
	scopeNovelEdge
)

func (m *Model) moveCursorKey(msg tea.KeyPressMsg) {
	delta, scope := m.parseMovementKey(msg)
	m.moveCursor(delta, scope)
}

func (m *Model) moveCursor(delta int, scope moveScope) {
	switch m.state.View {
	case ViewManuscript:
		m.moveManuscriptCursor(delta, scope)
	case ViewBible:
		m.moveBibleCursor(delta, scope)
	case ViewOutline:
		if len(m.snap.Scenes) > 0 {
			m.moveOutlineCursor(delta, scope)
		}
	case ViewSearch:
		hits := m.snap.SearchLocal(m.state.SearchQuery)
		if len(hits) > 0 {
			m.state.SearchIdx = clampIndex(m.state.SearchIdx+delta, len(hits))
		}
	case ViewStats:
		m.moveStatsCursor(delta, scope)
	case ViewReference:
	case ViewMatter:
		m.moveMatterCursor(delta, scope)
	}
}

func (m *Model) toggleStatsTab(delta int) {
	const numStatsTabs = 2
	m.state.StatsTab = (m.state.StatsTab + delta + numStatsTabs) % numStatsTabs
	m.snap.EnsureStats()
}

func (m *Model) moveStatsCursor(delta int, scope moveScope) {
	if scope == scopeScene {
		m.toggleStatsTab(delta)
		return
	}
	m.snap.EnsureStats()
	if m.state.StatsTab == 1 {
		n := len(m.snap.Snapshots)
		if n == 0 {
			return
		}
		if scope == scopeSceneEdge || scope == scopeNovelEdge {
			m.state.StatsSnapIdx = edgeIndex(delta, n)
			return
		}
		m.state.StatsSnapIdx = clampIndex(m.state.StatsSnapIdx+delta, n)
		return
	}
	chaps := aggregateChapterStats(m.snap)
	if len(chaps) == 0 {
		return
	}
	if scope == scopeSceneEdge || scope == scopeNovelEdge {
		m.state.StatsChapIdx = edgeIndex(delta, len(chaps))
		return
	}
	m.state.StatsChapIdx = clampIndex(m.state.StatsChapIdx+delta, len(chaps))
}

func (m *Model) moveBibleCursor(delta int, scope moveScope) {
	if len(m.snap.Notes) == 0 {
		return
	}
	if scope == scopePage {
		m.scrollLine(delta)
		return
	}
	filtered := m.snap.FilterNoteIndices(m.state.BibleFilter)
	if len(filtered) == 0 {
		return
	}
	if scope == scopeSceneEdge || scope == scopeNovelEdge {
		m.clearCanvasSelection()
		m.state.NoteIdx = filtered[edgeIndex(delta, len(filtered))]
		m.state.BibleLinkIdx = 0
		m.state.BibleScrollOffset = 0
		return
	}
	curPos := max(0, slices.Index(filtered, m.state.NoteIdx))
	nextPos := clampIndex(curPos+delta, len(filtered))
	if filtered[nextPos] != m.state.NoteIdx {
		m.clearCanvasSelection()
	}
	m.state.NoteIdx = filtered[nextPos]
	m.state.BibleLinkIdx = 0
	m.state.BibleScrollOffset = 0
}

func (m *Model) moveManuscriptCursor(delta int, scope moveScope) {
	switch scope {
	case scopeScene:
		m.stepScene(delta)
	case scopeChapter:
		m.stepChapter(delta)
	case scopeAct:
		m.stepAct(delta)
	case scopeSceneEdge:
		m.jumpParaEdge(delta)
	case scopeNovelEdge:
		if delta < 0 {
			m.jumpNovelStart()
			return
		}
		m.jumpNovelEnd()
	case scopePara, scopePage:
		m.stepPara(delta)
	}
}

func (m *Model) moveOutlineCursor(delta int, scope moveScope) {
	var next int
	if scope == scopeSceneEdge || scope == scopeNovelEdge {
		next = edgeIndex(delta, len(m.snap.Scenes))
	} else {
		next = clampIndex(m.state.OutlineIdx+delta, len(m.snap.Scenes))
	}
	if next != m.state.SceneIdx && m.hasDirtySceneRewrite() {
		m.state.StatusBanner = dirtyRewriteGuardBanner
		return
	}
	sceneChanged := next != m.state.SceneIdx
	if sceneChanged {
		m.clearCanvasSelection()
	}
	m.state.OutlineIdx = next
	m.state.SceneIdx = next
	m.state.ParaIdx = 0
	m.state.ScrollOffset = 0
	if sceneChanged {
		m.refreshRefPaneState(true)
	}
}

func (m *Model) parseMovementKey(msg tea.KeyPressMsg) (int, moveScope) {
	switch {
	case key.Matches(msg, m.keys.Up):
		return -1, scopePara
	case key.Matches(msg, m.keys.PageDown):
		return pageJumpCount, scopePage
	case key.Matches(msg, m.keys.PageUp):
		return -pageJumpCount, scopePage
	case key.Matches(msg, m.keys.SceneStart):
		return -1, scopeSceneEdge
	case key.Matches(msg, m.keys.SceneEnd):
		return 1, scopeSceneEdge
	case key.Matches(msg, m.keys.NovelStart):
		return -1, scopeNovelEdge
	case key.Matches(msg, m.keys.NovelEnd):
		return 1, scopeNovelEdge
	case key.Matches(msg, m.keys.PrevScene):
		return -1, scopeScene
	case key.Matches(msg, m.keys.NextScene):
		return 1, scopeScene
	case key.Matches(msg, m.keys.PrevChapter):
		return -1, scopeChapter
	case key.Matches(msg, m.keys.NextChapter):
		return 1, scopeChapter
	case key.Matches(msg, m.keys.PrevAct):
		return -1, scopeAct
	case key.Matches(msg, m.keys.NextAct):
		return 1, scopeAct
	default:
		return 1, scopePara
	}
}

func (m *Model) scrollLine(delta int) {
	if m.state.View == ViewBible {
		vp, totalLines, availLines, ok := m.buildCurrentBibleViewport()
		if !ok {
			return
		}
		maxOffset := max(0, totalLines-availLines)
		m.state.BibleScrollOffset = clampRange(vp.YOffset()+delta, 0, maxOffset)
		return
	}
	vp, totalLines, availLines, ok := m.buildCurrentManuscriptViewport()
	if !ok {
		return
	}
	maxOffset := max(0, totalLines-availLines)
	m.state.ManualScroll = true
	m.state.ScrollOffset = clampRange(vp.YOffset()+delta, 0, maxOffset)
	m.viewport = vp
	m.viewport.SetYOffset(m.state.ScrollOffset)
}

func (m *Model) stepChapter(delta int) {
	if len(m.snap.Scenes) == 0 {
		return
	}
	m.exitVisualMode()
	cur := clampIndex(m.state.SceneIdx, len(m.snap.Scenes))
	curChap := m.snap.Scenes[cur].ChapterNum
	if delta > 0 {
		for i := cur + 1; i < len(m.snap.Scenes); i++ {
			if m.snap.Scenes[i].ChapterNum != curChap {
				m.jumpToSceneIndex(i, 0)
				return
			}
		}
		return
	}
	for i := cur - 1; i >= 0; i-- {
		if m.snap.Scenes[i].ChapterNum != curChap {
			if first := m.snap.FindChapterNumFirstScene(m.snap.Scenes[i].ChapterNum); first >= 0 {
				m.jumpToSceneIndex(first, 0)
			}
			return
		}
	}
	if first := m.snap.FindChapterNumFirstScene(curChap); first >= 0 {
		m.jumpToSceneIndex(first, 0)
	}
}

func (m *Model) stepAct(delta int) {
	if len(m.snap.Scenes) == 0 {
		return
	}
	m.exitVisualMode()
	cur := clampIndex(m.state.SceneIdx, len(m.snap.Scenes))
	curAct := m.snap.Scenes[cur].ActNum
	if delta > 0 {
		for i := cur + 1; i < len(m.snap.Scenes); i++ {
			if m.snap.Scenes[i].ActNum != curAct {
				m.jumpToSceneIndex(i, 0)
				return
			}
		}
		return
	}
	for i := cur - 1; i >= 0; i-- {
		if m.snap.Scenes[i].ActNum != curAct {
			if first := m.snap.FindActFirstScene(m.snap.Scenes[i].ActNum); first >= 0 {
				m.jumpToSceneIndex(first, 0)
			}
			return
		}
	}
	if first := m.snap.FindActFirstScene(curAct); first >= 0 {
		m.jumpToSceneIndex(first, 0)
	}
}

func (m *Model) jumpNovelStart() {
	if len(m.snap.Scenes) == 0 {
		return
	}
	if !m.jumpToSceneIndex(0, 0) {
		return
	}
	m.state.StatusBanner = "jumped to start of novel"
}

func (m *Model) jumpNovelEnd() {
	if len(m.snap.Scenes) == 0 {
		return
	}
	lastScene := len(m.snap.Scenes) - 1
	lastPara := max(0, len(m.snap.Scenes[lastScene].Scene.Paragraphs)-1)
	if !m.jumpToSceneIndex(lastScene, lastPara) {
		return
	}
	m.state.StatusBanner = "jumped to end of novel"
}

func (m *Model) jumpToSceneIndex(sceneIdx, paraIdx int) bool {
	if len(m.snap.Scenes) == 0 {
		return false
	}
	idx := clampIndex(sceneIdx, len(m.snap.Scenes))
	if idx != m.state.SceneIdx && m.hasDirtySceneRewrite() {
		m.state.StatusBanner = dirtyRewriteGuardBanner
		return false
	}
	m.clearCanvasSelection()
	m.exitVisualMode()
	sceneChanged := idx != m.state.SceneIdx
	m.state.SceneIdx = idx
	m.state.OutlineIdx = idx
	paras := m.snap.Scenes[idx].Scene.Paragraphs
	if len(paras) > 0 {
		m.state.ParaIdx = clampIndex(paraIdx, len(paras))
	} else {
		m.state.ParaIdx = 0
	}
	m.state.ScrollOffset = 0
	if sceneChanged {
		m.refreshRefPaneState(true)
	} else {
		m.alignRefScrollIfSynced()
	}
	return true
}

func (m *Model) cycleColumnWidth() {
	m.state.CustomWidthSet = true
	switch m.state.ColumnWidth {
	case 0, ColWidth80:
		m.state.ColumnWidth = ColWidth120
	case ColWidth120:
		m.state.ColumnWidth = ColWidthFull
	default:
		m.state.ColumnWidth = ColWidth80
	}
	m.state.StatusBanner = "col:" + FormatColumnWidthLabel(m.state.ColumnWidth, m.state.Width)
}

func (m *Model) adjustColumnWidth(delta int) {
	m.state.CustomWidthSet = true
	base := resolveColumnWidth(m.state.Width, m.state.ColumnWidth)
	if m.state.View != ViewManuscript {
		base = wideSurfaceWidth(m.state.Width, m.state.ColumnWidth, m.state.CustomWidthSet)
	}
	m.state.ColumnWidth = clampRange(base+delta, colWidthMinCustom, colWidthMaxCustom)
	m.state.StatusBanner = "col:" + FormatColumnWidthLabel(m.state.ColumnWidth, m.state.Width)
}

// ExecuteJump parses a quick-jump or colon command specification and executes it.
func (m *Model) ExecuteJump(raw string) bool {
	_, ok := m.applyJumpQuery(raw)
	m.syncMode()
	return ok
}

func colonCommandActionID(q string) (string, bool) {
	if id, ok := colonRewriteActionID(q); ok {
		return id, true
	}
	if id, ok := colonStructureActionID(q); ok {
		return id, true
	}
	if id, ok := colonViewAndMatterActionID(q); ok {
		return id, true
	}
	switch q {
	case "entities":
		return actionToggleEntities, true
	case "attribution":
		return actionToggleAttr, true
	case "comments":
		return actionToggleComments, true
	case "tags":
		return actionToggleTags, true
	case "lint":
		return actionToggleLint, true
	case "zen":
		return actionToggleZen, true
	case "spine", "toc":
		return actionToggleSpine, true
	case "width":
		return actionCycleWidth, true
	case "follow":
		return actionToggleFollow, true
	case "inspect":
		return actionInspect, true
	case cmdNameComment:
		return actionAddComment, true
	case "resolve":
		return actionResolveComment, true
	case "reload":
		return actionReload, true
	case "palette":
		return actionCommandPalette, true
	case "help":
		return actionHelp, true
	case "q", "quit":
		return actionQuit, true
	default:
		return "", false
	}
}

func colonStructureActionID(q string) (string, bool) {
	switch q {
	case "draft":
		return actionDraftScene, true
	case "new-scene":
		return actionNewScene, true
	case "new-chapter":
		return actionNewChapter, true
	case "rename", "rename-chapter":
		return actionRenameChapter, true
	case "rename-scene":
		return actionRenameScene, true
	case "new-note":
		return actionNewNote, true
	case "link-asset":
		return actionLinkAsset, true
	case "asset":
		return actionPreviewAsset, true
	case "open-asset":
		return actionOpenAsset, true
	default:
		return "", false
	}
}

func colonViewAndMatterActionID(q string) (string, bool) {
	switch q {
	case "manuscript":
		return actionViewManuscript, true
	case "bible":
		return actionViewBible, true
	case "outline":
		return actionViewOutline, true
	case "stats":
		return actionViewStats, true
	case "search":
		return actionViewSearch, true
	case "reference", "ref":
		return actionViewReference, true
	case "matter", "paratext":
		return actionViewMatter, true
	case "new-matter":
		return actionNewMatter, true
	case "matter-meta":
		return actionEditMatterMeta, true
	case "delete-matter":
		return actionDeleteMatter, true
	case "epigraph":
		return actionChapterEpigraph, true
	default:
		return "", false
	}
}

func colonRewriteActionID(q string) (string, bool) {
	switch q {
	case "split":
		return actionToggleSplit, true
	case "rewrite":
		return actionRewriteScene, true
	case "clean":
		return actionRewriteSceneClean, true
	case "diff":
		return actionToggleRefDiff, true
	case "sync":
		return actionToggleRefSync, true
	case "baseline":
		return actionCycleRefBaseline, true
	case "filter":
		return actionCycleRefFilter, true
	case "darling":
		return actionArchiveDarling, true
	case "w":
		return actionSaveDraft, true
	case "q!":
		return actionDiscardDraft, true
	default:
		return colonBufferActionID(q)
	}
}

func colonBufferActionID(q string) (string, bool) {
	switch q {
	case "visual":
		return actionEnterVisual, true
	case "yank":
		return actionYankPara, true
	case "yank-scene":
		return actionYankScene, true
	case "cut":
		return actionCutPara, true
	case "paste":
		return actionPasteBelow, true
	case "paste-above":
		return actionPasteAbove, true
	case "undo":
		return actionUndoEdit, true
	case "redo":
		return actionRedoEdit, true
	default:
		return "", false
	}
}

func (m *Model) applyJumpQuery(raw string) (tea.Cmd, bool) {
	rawTrim := strings.TrimSpace(raw)
	if rawTrim == "" {
		return nil, false
	}
	if rest, hasColon := strings.CutPrefix(rawTrim, ":"); hasColon {
		trimmedRest := strings.TrimSpace(rest)
		if n, err := strconv.Atoi(trimmedRest); err != nil || n <= 0 {
			rawTrim = trimmedRest
		}
	}
	q := strings.ToLower(rawTrim)
	if q == "" {
		return nil, false
	}
	if q == "nosplit" {
		m.closeSplitPane()
		return nil, true
	}
	if q == "compare" {
		m.executeCompareRef(baselineAutoText)
		return nil, true
	}
	if strings.HasPrefix(q, "compare ") {
		m.executeCompareRef(strings.TrimSpace(rawTrim[len("compare"):]))
		return nil, true
	}
	if strings.HasPrefix(q, "filter ") {
		m.setRefFilterFromQuery(strings.TrimSpace(rawTrim[len("filter"):]))
		return nil, true
	}
	if rest, ok := strings.CutPrefix(q, "theme:"); ok {
		preset := strings.TrimSpace(rest)
		if preset == "" {
			return nil, false
		}
		m.state.Theme = core.StudioThemeConfig{Preset: preset}
		m.state.StatusBanner = "theme:" + DeriveThemeColors(m.state.Theme).Preset
		return nil, true
	}
	if cmd, handled := m.applyInlineStructureColonCommand(rawTrim, q); handled {
		return cmd, true
	}
	if actionID, ok := colonCommandActionID(q); ok {
		return m.executeActionID(actionID), true
	}
	if m.snap == nil || len(m.snap.Scenes) == 0 {
		return nil, false
	}
	return nil, m.applySceneJumpQuery(q)
}

func (m *Model) applyInlineStructureColonCommand(rawTrim, q string) (tea.Cmd, bool) {
	switch {
	case strings.HasPrefix(q, "new-scene "):
		return m.submitNewScene(strings.TrimSpace(rawTrim[len("new-scene"):])), true
	case strings.HasPrefix(q, "new-chapter "):
		return m.submitNewChapter(strings.TrimSpace(rawTrim[len("new-chapter"):])), true
	case strings.HasPrefix(q, "rename-chapter "):
		m.submitRenameChapter(strings.TrimSpace(rawTrim[len("rename-chapter"):]))
		return nil, true
	case strings.HasPrefix(q, "rename-scene "):
		m.submitRenameScene(strings.TrimSpace(rawTrim[len("rename-scene"):]))
		return nil, true
	case strings.HasPrefix(q, "rename "):
		m.submitRenameChapter(strings.TrimSpace(rawTrim[len("rename"):]))
		return nil, true
	default:
		return nil, false
	}
}

func (m *Model) applySceneJumpQuery(q string) bool {
	switch q {
	case "start", "top", "begin", "0":
		m.jumpNovelStart()
		m.state.View = ViewManuscript
		return true
	case "end", "bottom", "last":
		m.jumpNovelEnd()
		m.state.View = ViewManuscript
		return true
	case "tag", "next-tag", "review":
		m.stepTaggedParagraph(1, "")
		return true
	case "prev-tag":
		m.stepTaggedParagraph(-1, "")
		return true
	case "slow":
		m.stepTaggedParagraph(1, core.ReviewTagSlow)
		return true
	case "confusing":
		m.stepTaggedParagraph(1, core.ReviewTagConfusing)
		return true
	case "clunky":
		m.stepTaggedParagraph(1, core.ReviewTagClunky)
		return true
	case "corkboard":
		m.state.OutlineCorkboard = !m.state.OutlineCorkboard
		m.setView(ViewOutline)
		return true
	}
	if strings.Contains(q, ".") && m.jumpChapterSceneDot(q) {
		return true
	}
	if m.jumpByPrefix(q, []string{"ch", "c"}, m.snap.FindChapterNumFirstScene) {
		return true
	}
	if m.jumpByPrefix(q, []string{"act", "a"}, m.snap.FindActFirstScene) {
		return true
	}
	return m.executeParaOrSceneJump(q)
}

func (m *Model) jumpByPrefix(q string, prefixes []string, finder func(int) int) bool {
	for _, prefix := range prefixes {
		rest, ok := strings.CutPrefix(q, prefix)
		if !ok {
			continue
		}
		n, err := strconv.Atoi(strings.TrimSpace(rest))
		if err != nil {
			continue
		}
		if idx := finder(n); idx >= 0 {
			if m.jumpToSceneIndex(idx, 0) {
				m.state.View = ViewManuscript
				m.state.StatusBanner = "jumped to " + q
			}
			return true
		}
	}
	return false
}

func (m *Model) jumpChapterSceneDot(q string) bool {
	parts := strings.SplitN(q, ".", dotSpecParts)
	cNum, cErr := strconv.Atoi(strings.TrimSpace(parts[0]))
	sNum, sErr := strconv.Atoi(strings.TrimSpace(parts[1]))
	if cErr != nil || sErr != nil {
		return false
	}
	if idx := m.snap.FindSceneByChapterAndScene(cNum, sNum); idx >= 0 {
		if m.jumpToSceneIndex(idx, 0) {
			m.state.View = ViewManuscript
			m.state.StatusBanner = "jumped to " + q
		}
		return true
	}
	return false
}

func (m *Model) executeParaOrSceneJump(q string) bool {
	for _, prefix := range []string{"p", "¶", ":"} {
		if rest, ok := strings.CutPrefix(q, prefix); ok {
			if n, err := strconv.Atoi(strings.TrimSpace(rest)); err == nil && n > 0 {
				if m.jumpToSceneIndex(m.state.SceneIdx, n-1) {
					m.state.View = ViewManuscript
					m.state.StatusBanner = "jumped to ¶" + strconv.Itoa(n)
				}
				return true
			}
		}
	}
	trimmed := strings.TrimPrefix(strings.TrimPrefix(q, "#"), "s")
	if idx := m.snap.FindSceneIndex(trimmed); idx >= 0 {
		if m.jumpToSceneIndex(idx, 0) {
			m.state.View = ViewManuscript
			m.state.StatusBanner = "jumped to " + q
		}
		return true
	}
	if n, err := strconv.Atoi(trimmed); err == nil && n >= 1 && n <= len(m.snap.Scenes) {
		if m.jumpToSceneIndex(n-1, 0) {
			m.state.View = ViewManuscript
			m.state.StatusBanner = "jumped to scene " + strconv.Itoa(n)
		}
		return true
	}
	m.state.StatusBanner = "unknown target: " + q
	return false
}

func edgeIndex(jumpEdge, n int) int {
	if jumpEdge < 0 || n <= 0 {
		return 0
	}
	return n - 1
}

func (m *Model) jumpParaEdge(jumpEdge int) {
	if len(m.snap.Scenes) == 0 {
		return
	}
	sv := m.snap.Scenes[clampIndex(m.state.SceneIdx, len(m.snap.Scenes))]
	m.state.ParaIdx = edgeIndex(jumpEdge, len(sv.Scene.Paragraphs))
	m.alignRefScrollIfSynced()
}

func (m *Model) stepScene(delta int) {
	if len(m.snap.Scenes) == 0 {
		return
	}
	next := clampIndex(m.state.SceneIdx+delta, len(m.snap.Scenes))
	if next == m.state.SceneIdx {
		return
	}
	if m.hasDirtySceneRewrite() {
		m.state.StatusBanner = dirtyRewriteGuardBanner
		return
	}
	m.clearCanvasSelection()
	m.exitVisualMode()
	m.state.SceneIdx = next
	m.state.OutlineIdx = next
	m.state.ParaIdx = 0
	m.state.ScrollOffset = 0
	m.refreshRefPaneState(true)
}

func (m *Model) stepPara(delta int) {
	if len(m.snap.Scenes) == 0 {
		return
	}
	sv := m.snap.Scenes[clampIndex(m.state.SceneIdx, len(m.snap.Scenes))]
	if len(sv.Scene.Paragraphs) == 0 {
		return
	}
	next := m.state.ParaIdx + delta
	if next < 0 && m.state.SceneIdx > 0 {
		if m.hasDirtySceneRewrite() {
			m.state.StatusBanner = dirtyRewriteGuardBanner
			return
		}
		m.stepScene(-1)
		prev := m.snap.Scenes[m.state.SceneIdx]
		m.state.ParaIdx = max(0, len(prev.Scene.Paragraphs)-1)
		m.state.ScrollOffset = 0
		m.alignRefScrollIfSynced()
		return
	}
	if next >= len(sv.Scene.Paragraphs) && m.state.SceneIdx+1 < len(m.snap.Scenes) {
		if m.hasDirtySceneRewrite() {
			m.state.StatusBanner = dirtyRewriteGuardBanner
			return
		}
		m.stepScene(1)
		return
	}
	m.state.ParaIdx = clampIndex(next, len(sv.Scene.Paragraphs))
	m.alignRefScrollIfSynced()
}

func (m *Model) keepManuscriptCursorVisible() {
	if m.state.View != ViewManuscript || m.snap == nil {
		return
	}
	m.state.ManualScroll = false
	m.state.ScrollOffset = ComputeManuscriptScrollOffset(m.snap, m.state)
}

func (m *Model) executeInspectAction() {
	if effectiveKeymapPreset(m.state) == KeymapPresetClassic &&
		m.state.View != ViewManuscript && m.state.View != ViewReference {
		m.activateCurrentItem(true)
		return
	}
	m.inspectActiveParagraphEntity()
}

func (m *Model) inspectActiveParagraphEntity() {
	if m.snap == nil || len(m.snap.Scenes) == 0 {
		m.state.StatusBanner = noEntitiesInParaBanner
		return
	}
	sIdx := clampIndex(m.state.SceneIdx, len(m.snap.Scenes))
	paras := m.snap.Scenes[sIdx].Scene.Paragraphs
	if len(paras) == 0 {
		m.state.StatusBanner = noEntitiesInParaBanner
		return
	}
	pIdx := paras[clampIndex(m.state.ParaIdx, len(paras))].Index
	for _, ent := range m.snap.EntitiesInParagraph(sIdx, pIdx) {
		if idx := m.snap.FindNoteIndex(ent.ID); idx >= 0 {
			m.state.NoteIdx = idx
			m.state.BibleLinkIdx = 0
			m.state.BibleScrollOffset = 0
			m.setView(ViewBible)
			return
		}
	}
	m.state.StatusBanner = noEntitiesInParaBanner
}

func (m *Model) activateCurrentItem(switchToBible bool) {
	switch m.state.View {
	case ViewManuscript:
		ents := m.snap.EntitiesInParagraph(m.state.SceneIdx, m.state.ParaIdx)
		if len(ents) == 0 {
			return
		}
		if idx := m.snap.FindNoteIndex(ents[0].ID); idx >= 0 {
			m.state.NoteIdx = idx
			if switchToBible {
				m.setView(ViewBible)
			}
		}
	case ViewOutline:
		if len(m.snap.Scenes) > 0 && m.jumpToSceneIndex(m.state.OutlineIdx, 0) {
			m.setView(ViewManuscript)
		}
	case ViewSearch:
		m.activateSearchHit()
	case ViewBible:
		m.activateBibleLink()
	case ViewStats:
		m.activateStatsChapter()
	case ViewReference, ViewMatter:
	}
}

func (m *Model) activateSearchHit() {
	hits := m.snap.SearchLocal(m.state.SearchQuery)
	if len(hits) == 0 {
		return
	}
	h := hits[clampIndex(m.state.SearchIdx, len(hits))]
	if h.Kind == "scene" && h.SceneIdx >= 0 {
		if m.jumpToSceneIndex(h.SceneIdx, h.ParaIdx) {
			m.setView(ViewManuscript)
		}
		return
	}
	if h.Kind == searchKindNote && h.NoteIdx >= 0 {
		m.state.NoteIdx = h.NoteIdx
		m.setView(ViewBible)
	}
}

func (m *Model) activateBibleLink() {
	if len(m.snap.Notes) == 0 {
		return
	}
	cur := m.snap.Notes[clampIndex(m.state.NoteIdx, len(m.snap.Notes))]
	links := m.snap.LinkedEntitiesForNote(cur.ID)
	if len(links) == 0 {
		return
	}
	target := links[clampIndex(m.state.BibleLinkIdx, len(links))]
	if idx := m.snap.FindNoteIndex(target.NoteID); idx >= 0 {
		m.clearCanvasSelection()
		m.state.NoteHistory = append(m.state.NoteHistory, clampIndex(m.state.NoteIdx, len(m.snap.Notes)))
		m.state.NoteIdx = idx
		m.state.BibleLinkIdx = 0
		m.state.BibleScrollOffset = 0
		m.state.StatusBanner = "jumped to " + target.Title
	}
}

func (m *Model) activateStatsChapter() {
	if m.state.StatsTab != 0 {
		return
	}
	chaps := aggregateChapterStats(m.snap)
	if len(chaps) == 0 {
		return
	}
	ch := chaps[clampIndex(m.state.StatsChapIdx, len(chaps))]
	if !m.jumpToSceneIndex(ch.firstSceneIdx, 0) {
		return
	}
	m.state.View = ViewManuscript
	m.state.StatusBanner = fmt.Sprintf("opened Ch %02d", ch.num)
}

func (m *Model) stepBibleLink(delta int) {
	if m.snap == nil || len(m.snap.Notes) == 0 {
		return
	}
	if !m.state.BibleLinksExpanded {
		m.clearCanvasSelection()
	}
	m.state.BibleLinksExpanded = true
	cur := m.snap.Notes[clampIndex(m.state.NoteIdx, len(m.snap.Notes))]
	links := m.snap.LinkedEntitiesForNote(cur.ID)
	if len(links) == 0 {
		return
	}
	m.state.BibleLinkIdx = clampIndex(m.state.BibleLinkIdx+delta, len(links))
}

func (m *Model) popNoteHistory() {
	if len(m.state.NoteHistory) == 0 {
		return
	}
	m.clearCanvasSelection()
	last := m.state.NoteHistory[len(m.state.NoteHistory)-1]
	m.state.NoteHistory = m.state.NoteHistory[:len(m.state.NoteHistory)-1]
	m.state.NoteIdx = clampIndex(last, len(m.snap.Notes))
	m.state.BibleLinkIdx = 0
	m.state.BibleScrollOffset = 0
	if len(m.snap.Notes) > 0 {
		m.state.StatusBanner = "back to " + m.snap.Notes[m.state.NoteIdx].Title
	}
}

func (m *Model) cycleView(delta int) {
	order := []ViewMode{ViewManuscript, ViewBible, ViewOutline, ViewStats, ViewSearch, ViewReference, ViewMatter}
	idx := 0
	for i, v := range order {
		if v == m.state.View {
			idx = i
			break
		}
	}
	next := (idx + delta + len(order)) % len(order)
	m.setView(order[next])
}

// ApplyFocus applies an external FocusState (from MCP or a sibling studio pane) to this pane.
func (m *Model) ApplyFocus(st FocusState, applyView bool) {
	m.clearCanvasSelection()
	prevSceneIdx := m.state.SceneIdx
	if applyView && st.View != "" && m.state.View != ViewReference {
		m.state.View = st.View
	}
	m.applySceneAndParaFocus(st)
	m.applyNoteAndOverlayFocus(st)
	sceneChanged := m.state.SceneIdx != prevSceneIdx
	if m.state.View == ViewReference || m.state.SplitOpen {
		m.refreshRefPaneState(sceneChanged)
	}
	m.keepManuscriptCursorVisible()
	m.syncMode()
}

func (m *Model) applySceneAndParaFocus(st FocusState) {
	switch {
	case st.SceneID != "":
		if idx := m.snap.FindSceneIndex(st.SceneID); idx >= 0 {
			m.state.SceneIdx = idx
			m.state.OutlineIdx = idx
		}
	case st.SceneNum > 0:
		for i, sv := range m.snap.Scenes {
			if sv.Scene.GlobalNum == st.SceneNum {
				m.state.SceneIdx = i
				m.state.OutlineIdx = i
				break
			}
		}
	case st.ChapterID != "":
		if idx := m.snap.FindChapterFirstScene(st.ChapterID); idx >= 0 {
			m.state.SceneIdx = idx
			m.state.OutlineIdx = idx
		}
	}
	if st.ParagraphIdx < 0 || len(m.snap.Scenes) == 0 {
		return
	}
	sv := m.snap.Scenes[clampIndex(m.state.SceneIdx, len(m.snap.Scenes))]
	if len(sv.Scene.Paragraphs) > 0 {
		m.state.ParaIdx = clampIndex(st.ParagraphIdx, len(sv.Scene.Paragraphs))
		return
	}
	m.state.ParaIdx = 0
}

func (m *Model) applyNoteAndOverlayFocus(st FocusState) {
	noteTarget := st.NoteID
	if m.state.View == ViewBible && st.HoveredEntity != "" && strings.HasPrefix(st.Source, "studio:") {
		noteTarget = st.HoveredEntity
	}
	if noteTarget != "" {
		if idx := m.snap.FindNoteIndex(noteTarget); idx >= 0 {
			m.state.NoteIdx = idx
		}
	}
	if st.MatterID != "" {
		if idx := m.snap.FindMatterIndex(st.MatterID); idx >= 0 && idx != m.state.MatterIdx {
			m.state.MatterIdx = idx
			m.state.MatterParaIdx = 0
		}
	}
	if len(st.Layers) > 0 {
		m.state.Layers = slices.Clone(st.Layers)
		if HasLayer(m.state.Layers, LayerLint) {
			m.snap.EnsureLint(m.state.SceneIdx)
		}
	}
	m.state.ZenMode = st.ZenMode
	if m.state.View == ViewManuscript {
		m.state.QuickReview = st.QuickReview
	} else {
		m.state.QuickReview = false
	}
	m.state.HighlightText = st.HighlightText
	if st.RefFilter != "" {
		if parsed, err := ParseRefFilter(string(st.RefFilter)); err == nil {
			m.state.RefFilter = parsed
		}
	}
	if st.SearchQuery != "" {
		m.state.SearchQuery = st.SearchQuery
	}
	if st.Source != "" {
		m.state.LastSource = st.Source
	}
}

func (m *Model) broadcastFocus() {
	if m.projectRoot == "" || m.snap == nil || m.state.View == ViewReference {
		return
	}
	st, err := UpdateState(m.projectRoot, func(f *FocusState) {
		f.Source = "studio:" + string(m.state.View)
		if len(m.snap.Scenes) > 0 {
			sv := m.snap.Scenes[clampIndex(m.state.SceneIdx, len(m.snap.Scenes))]
			f.ChapterID = sv.ChapterID
			f.SceneID = sv.Scene.ID
			f.SceneNum = sv.Scene.GlobalNum
			f.ParagraphIdx = m.state.ParaIdx
			if ents := m.snap.EntitiesInParagraph(m.state.SceneIdx, m.state.ParaIdx); len(ents) > 0 {
				f.HoveredEntity = ents[0].ID
			} else {
				f.HoveredEntity = ""
			}
		}
		if len(m.snap.Notes) > 0 {
			f.NoteID = m.snap.Notes[clampIndex(m.state.NoteIdx, len(m.snap.Notes))].ID
		}
		if len(m.snap.Matter) > 0 {
			f.MatterID = m.snap.Matter[clampIndex(m.state.MatterIdx, len(m.snap.Matter))].ID
		} else {
			f.MatterID = ""
		}
		f.Layers = slices.Clone(m.state.Layers)
		f.QuickReview = m.state.QuickReview
		f.ZenMode = m.state.ZenMode
		f.SearchQuery = m.state.SearchQuery
	})
	if err == nil {
		m.lastStateHash = focusFingerprint(st)
		m.lastStateMtime = stateFileModTime(m.projectRoot)
	}
}

func (m *Model) syncExternal() bool {
	if m.projectRoot == "" || m.snap == nil {
		return false
	}
	changed := false
	var diskStamp string
	if m.snap.Project != nil {
		diskStamp = ComputeDiskStampForProject(m.snap.Project)
	} else {
		diskStamp = ComputeDiskStamp(m.projectRoot)
	}
	if diskStamp != m.snap.DiskStamp {
		m.reloadAndRefreshRef(false)
		m.pruneStaleManuscriptUndo("")
		changed = true
	}
	if !m.state.Follow {
		return changed
	}
	mtime := stateFileModTime(m.projectRoot)
	if mtime == 0 || mtime == m.lastStateMtime {
		return changed
	}
	m.lastStateMtime = mtime
	st, ok, err := LoadState(m.projectRoot)
	if err != nil || !ok {
		return changed
	}
	fp := focusFingerprint(st)
	if fp == m.lastStateHash {
		return changed
	}
	m.lastStateHash = fp
	// Only switch the pane's active view automatically if an explicit studio_focus command asked for it;
	// passive sibling pane updates preserve this pane's dedicated view role while syncing its cursor target.
	explicitViewChange := strings.HasPrefix(st.Source, "mcp:studio_focus") || strings.HasPrefix(st.Source, "cli:")
	m.ApplyFocus(st, explicitViewChange)
	return true
}

func (m *Model) reloadAndRefreshRef(force bool) {
	if force {
		m.forceReloadSnapshot()
	} else {
		m.reloadSnapshot()
	}
	if force || m.state.View == ViewReference || m.state.SplitOpen || len(m.snapCache) > 0 {
		newNames := snapshotNamesList(m.currentSnapshots())
		if force || !slices.Equal(m.lastSnapNames, newNames) {
			clear(m.snapCache)
			m.invalidateBaselineMentions(false)
			m.lastSnapNames = newNames
		}
		m.refreshRefPaneState(false)
	}
}

func stateFileModTime(projectRoot string) int64 {
	info, err := os.Stat(StateFilePath(projectRoot))
	if err != nil {
		return 0
	}
	return info.ModTime().UnixNano()
}

func (m *Model) reloadSnapshot() {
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
	if fresh.ModSignature != m.snap.ModSignature {
		m.clearCanvasSelection()
		prevMatterID := m.activeMatterID()
		m.snap = fresh
		m.invalidateBaselineMentions(true)
		m.state.SceneIdx = clampIndex(m.state.SceneIdx, len(fresh.Scenes))
		m.state.OutlineIdx = clampIndex(m.state.OutlineIdx, len(fresh.Scenes))
		m.state.NoteIdx = clampIndex(m.state.NoteIdx, len(fresh.Notes))
		m.restoreMatterSelection(prevMatterID)
		return
	}
	if fresh.DiskStamp != m.snap.DiskStamp {
		m.snap.DiskStamp = fresh.DiskStamp
		m.snap.SnapshotsLoaded = false
		m.snap.Snapshots = nil
		m.snap.SnapshotComparisons = nil
	}
}

func focusFingerprint(st FocusState) string {
	var b strings.Builder
	b.WriteString(st.UpdatedAt)
	b.WriteByte('|')
	b.WriteString(string(st.View))
	b.WriteByte('|')
	b.WriteString(st.SceneID)
	b.WriteByte('|')
	b.WriteString(strconv.Itoa(st.ParagraphIdx))
	b.WriteByte('|')
	b.WriteString(st.NoteID)
	b.WriteByte('|')
	b.WriteString(st.MatterID)
	b.WriteByte('|')
	b.WriteString(st.HoveredEntity)
	b.WriteByte('|')
	b.WriteString(string(st.RefFilter))
	return b.String()
}

func snapshotNamesList(snaps []snapshot.Info) []string {
	out := make([]string, len(snaps))
	for i, s := range snaps {
		out[i] = s.Name
	}
	return out
}

func (m *Model) hasDirtySceneRewrite() bool {
	return isFullSceneEditMode(m.state.EditMode) && m.state.EditorDirty
}

func (m *Model) isRefPaneFocused() bool {
	return m.state.View == ViewReference ||
		(m.state.View == ViewManuscript && isSplitLayoutActive(m.state, m.state.Width) && m.state.FocusPane == PaneLeft)
}

func (m *Model) refPaneGeometry() (studioPalette, int, int) {
	pal, width, _, innerHeight := measureInnerHeight(m.snap, m.state)
	if m.state.View == ViewReference {
		return pal, width, innerHeight
	}
	if isSplitLayoutActive(m.state, width) {
		if leftW, _, ok := SplitRewriteWidths(width); ok {
			return pal, leftW, innerHeight
		}
	}
	return pal, width, innerHeight
}

func baselineMentionsCacheKey(res ResolvedBaseline) string {
	sum := sha256.Sum256([]byte(sceneBaselinePlain(res.Scene)))
	return fmt.Sprintf(
		"%d|%s|%s|%d|%x",
		res.Mode, res.SnapshotName, res.Scene.ChapterID, res.Scene.SceneInChap, sum,
	)
}

func (m *Model) invalidateBaselineMentions(resetGazetteer bool) {
	if resetGazetteer {
		m.baselineGazetteer = nil
	}
	clear(m.baselineMentionsCache)
	m.state.RefMentionsByPara = nil
	m.state.RefMentionsLoaded = false
	m.state.RefFiltered = nil
	m.lofiCache.Clear()
}

func (m *Model) refreshRefMentions() {
	needMentions := (m.state.View == ViewReference || m.state.SplitOpen) &&
		m.state.RefTab == RefTabProse && m.state.RefResolved.HasScene &&
		(m.state.RefFilter.Active() || (!m.state.RefDiff && HasLayer(m.state.Layers, LayerEntities)))
	if !needMentions {
		m.state.RefMentionsByPara = nil
		m.state.RefMentionsLoaded = false
		return
	}
	if m.snap == nil || m.snap.Graph == nil || len(m.snap.Graph.Notes) == 0 {
		m.state.RefMentionsByPara = nil
		m.state.RefMentionsLoaded = true
		return
	}
	cacheKey := baselineMentionsCacheKey(m.state.RefResolved)
	if m.baselineMentionsCache == nil {
		m.baselineMentionsCache = make(map[string]map[int][]linker.Mention)
	}
	if cached, ok := m.baselineMentionsCache[cacheKey]; ok {
		m.state.RefMentionsByPara = cached
		m.state.RefMentionsLoaded = true
		return
	}
	if m.baselineGazetteer == nil {
		m.baselineGazetteer = linker.NewGazetteer(m.snap.Graph)
	}
	mentions := resolveBaselineMentions(m.snap.Graph, m.baselineGazetteer, m.state.RefResolved.Scene.Paragraphs)
	m.baselineMentionsCache[cacheKey] = mentions
	m.state.RefMentionsByPara = mentions
	m.state.RefMentionsLoaded = true
}

func (m *Model) refreshRefFiltered() {
	if (m.state.View != ViewReference && !m.state.SplitOpen) ||
		m.state.RefTab != RefTabProse || !m.state.RefFilter.Active() ||
		!m.state.RefResolved.HasScene {
		m.state.RefFiltered = nil
		return
	}
	if m.lofiCache == nil {
		m.lofiCache = lofi.NewCache()
	}
	m.state.RefFiltered = m.lofiCache.TransformScene(
		m.state.RefResolved.Scene.Paragraphs,
		m.state.RefMentionsByPara,
		m.state.RefFilter,
	)
}

func (m *Model) refreshRefPaneState(resetManual bool) {
	if m.state.View != ViewReference && !m.state.SplitOpen {
		return
	}
	m.refreshRefBaseline()
	m.refreshRefFiltered()
	if m.snap != nil && len(m.snap.Scenes) > 0 && m.snap.Project != nil {
		sv := m.snap.Scenes[clampIndex(m.state.SceneIdx, len(m.snap.Scenes))]
		m.state.RefActiveDarlings, m.state.RefOtherDarlings = LoadChapterDarlings(m.snap.Project, sv.ChapterID)
		m.state.RefDarlingsLoaded = true
		items := OpenSceneFeedback(sv)
		if resetManual || len(items) == 0 {
			m.state.RefFeedbackIdx = 0
		} else {
			m.state.RefFeedbackIdx = clampIndex(m.state.RefFeedbackIdx, len(items))
		}
	} else {
		m.state.RefActiveDarlings = nil
		m.state.RefOtherDarlings = nil
		m.state.RefDarlingsLoaded = true
		m.state.RefFeedbackIdx = 0
	}
	switch {
	case resetManual:
		m.state.RefParaIdx = 0
		m.state.RefManualScroll = false
		m.state.RefScrollOffset = 0
	case m.state.RefResolved.HasScene:
		m.state.RefParaIdx = clampIndex(m.state.RefParaIdx, len(m.state.RefResolved.Scene.Paragraphs))
	default:
		m.state.RefParaIdx = 0
	}
	m.realignOrClampRefScroll()
}

func (m *Model) alignRefScrollIfSynced() {
	if !m.state.RefAutoSync || m.state.RefManualScroll || m.state.RefTab != RefTabProse ||
		!m.state.RefResolved.HasScene || m.snap == nil || len(m.snap.Scenes) == 0 {
		return
	}
	if m.state.View != ViewReference && !m.state.SplitOpen {
		return
	}
	sv := m.snap.Scenes[clampIndex(m.state.SceneIdx, len(m.snap.Scenes))]
	baseParas := m.state.RefResolved.Scene.Paragraphs
	baseTexts := make([]string, len(baseParas))
	for i, p := range baseParas {
		baseTexts[i] = p.PlainText
	}
	liveIdx := m.state.ParaIdx
	liveText := ""
	liveTotal := len(sv.Scene.Paragraphs)
	if isFullSceneEditMode(m.state.EditMode) && !m.state.DraftPaused {
		liveIdx, liveText, liveTotal = activeEditorParagraph(m.editor.Value(), m.editor.Line())
	} else if len(sv.Scene.Paragraphs) > 0 {
		liveText = sv.Scene.Paragraphs[clampIndex(m.state.ParaIdx, len(sv.Scene.Paragraphs))].PlainText
	}
	targetIdx := AlignParagraph(baseTexts, liveText, liveIdx, liveTotal)
	m.state.RefParaIdx = clampIndex(targetIdx, len(baseParas))
	m.centerRefParaInView()
}

func (m *Model) centerRefParaInView() {
	if m.state.RefTab != RefTabProse || !m.state.RefResolved.HasScene {
		return
	}
	baseParas := m.state.RefResolved.Scene.Paragraphs
	if len(baseParas) == 0 {
		m.state.RefParaIdx = 0
		m.state.RefScrollOffset = 0
		return
	}
	m.state.RefParaIdx = clampIndex(m.state.RefParaIdx, len(baseParas))
	pal, refW, refH := m.refPaneGeometry()
	totalLines, availLines, spans := measureReferencePane(
		pal, m.snap, refOptsFromState(m.snap, m.state, m.isRefPaneFocused()), refW, refH,
	)
	if m.state.RefParaIdx >= 0 && m.state.RefParaIdx < len(spans) {
		sp := spans[m.state.RefParaIdx]
		m.state.RefScrollOffset = centeredManuscriptOffset(sp.StartLine, sp.EndLine, availLines, totalLines)
		return
	}
	m.state.RefScrollOffset = 0
}

func (m *Model) stepRefPara(delta int) {
	if !m.state.RefResolved.HasScene || len(m.state.RefResolved.Scene.Paragraphs) == 0 {
		return
	}
	m.state.RefParaIdx = clampIndex(m.state.RefParaIdx+delta, len(m.state.RefResolved.Scene.Paragraphs))
	m.state.RefManualScroll = true
	m.centerRefParaInView()
}

func (m *Model) scrollRefPane(delta int) {
	pal, refW, refH := m.refPaneGeometry()
	totalLines, availLines, _ := measureReferencePane(
		pal, m.snap, refOptsFromState(m.snap, m.state, m.isRefPaneFocused()), refW, refH,
	)
	maxOffset := max(0, totalLines-availLines)
	cur := clampRange(m.state.RefScrollOffset, 0, maxOffset)
	m.state.RefScrollOffset = clampRange(cur+delta, 0, maxOffset)
	m.state.RefManualScroll = true
}

func (m *Model) clampRefScrollOffset() {
	pal, refW, refH := m.refPaneGeometry()
	totalLines, availLines, _ := measureReferencePane(
		pal, m.snap, refOptsFromState(m.snap, m.state, m.isRefPaneFocused()), refW, refH,
	)
	maxOffset := max(0, totalLines-availLines)
	m.state.RefScrollOffset = clampRange(m.state.RefScrollOffset, 0, maxOffset)
}

func (m *Model) realignOrClampRefScroll() {
	if m.state.View != ViewReference && !m.state.SplitOpen {
		return
	}
	switch m.state.RefTab {
	case RefTabProse:
		if m.state.RefAutoSync && !m.state.RefManualScroll {
			m.alignRefScrollIfSynced()
			return
		}
		m.clampRefScrollOffset()
	case RefTabFeedback:
		m.scrollRefFeedbackIntoView()
	case RefTabContext:
		m.clampRefScrollOffset()
	}
}

func refFeedbackItemLineBounds(pal studioPalette, sv SceneViewData, selIdx, contentW int) ([]int, []int, int) {
	items := OpenSceneFeedback(sv)
	if len(items) == 0 {
		return nil, nil, 0
	}
	clampedSel := clampIndex(selIdx, len(items))
	starts := make([]int, len(items))
	ends := make([]int, len(items))
	cur := 0
	for i, c := range items {
		if i > 0 {
			cur++
		}
		starts[i] = cur
		cur += len(renderFeedbackItemLines(pal, c, i == clampedSel, contentW))
		ends[i] = cur
	}
	return starts, ends, cur
}

func (m *Model) scrollRefFeedbackIntoView() {
	if m.snap == nil || len(m.snap.Scenes) == 0 {
		return
	}
	pal, refW, refH := m.refPaneGeometry()
	availLines := max(1, refH-refPaneHeaderLines)
	contentW := max(1, refW-scrollbarGutter)
	sv := m.snap.Scenes[clampIndex(m.state.SceneIdx, len(m.snap.Scenes))]
	starts, ends, totalLines := refFeedbackItemLineBounds(pal, sv, m.state.RefFeedbackIdx, contentW)
	if len(starts) == 0 {
		m.state.RefScrollOffset = 0
		return
	}
	sel := clampIndex(m.state.RefFeedbackIdx, len(starts))
	maxOffset := max(0, totalLines-availLines)
	off := clampRange(m.state.RefScrollOffset, 0, maxOffset)
	if starts[sel] < off {
		off = starts[sel]
	} else if ends[sel] > off+availLines {
		off = ends[sel] - availLines
	}
	m.state.RefScrollOffset = clampRange(off, 0, maxOffset)
}

func (m *Model) handleRefPaneLocalKey(msg tea.KeyPressMsg) bool {
	if key.Matches(msg, m.keys.OpenSelection) {
		return true
	}
	keyStr := normalizeKeyToken(msg.String())
	switch keyStr {
	case "1":
		m.setRefTab(RefTabProse)
		return true
	case "2":
		m.setRefTab(RefTabFeedback)
		return true
	case "3":
		m.setRefTab(RefTabContext)
		return true
	case "d":
		m.toggleRefDiff()
		return true
	case "y":
		m.toggleRefAutoSync()
		return true
	case "[":
		m.cycleRefBaseline(-1)
		return true
	case "]":
		m.cycleRefBaseline(1)
		return true
	case "r":
		if m.state.RefTab == RefTabFeedback {
			m.resolveSelectedRefFeedback()
			return true
		}
		return false
	default:
		return m.handleRefPaneScrollKey(keyStr)
	}
}

func (m *Model) handleRefPaneScrollKey(keyStr string) bool {
	switch keyStr {
	case keyNameCtrlJ, keyNameAltDown:
		m.state.StatusBanner = ""
		m.scrollRefPane(1)
		return true
	case keyNameCtrlK, keyNameAltUp:
		m.state.StatusBanner = ""
		m.scrollRefPane(-1)
		return true
	}

	delta, edge, ok := parseRefScrollMotion(keyStr)
	if !ok {
		return false
	}
	m.state.StatusBanner = ""
	if m.state.RefTab == RefTabFeedback {
		m.moveRefFeedbackSelection(delta, edge)
		return true
	}
	if m.state.RefTab == RefTabProse && m.state.RefResolved.HasScene && len(m.state.RefResolved.Scene.Paragraphs) > 0 {
		m.moveRefProsePara(delta, edge)
		return true
	}
	m.scrollRefLines(delta, edge)
	return true
}

func parseRefScrollMotion(keyStr string) (int, int, bool) {
	switch keyStr {
	case "j", keyNameDown:
		return 1, 0, true
	case "k", keyNameUp:
		return -1, 0, true
	case "ctrl+d", keyNamePgDown:
		return pageJumpCount, 0, true
	case "ctrl+u", keyNamePgUp:
		return -pageJumpCount, 0, true
	case "0", keyNameHome, "g":
		return 0, -1, true
	case "$", keyNameEnd, "G":
		return 0, 1, true
	default:
		return 0, 0, false
	}
}

func (m *Model) moveRefProsePara(delta, edge int) {
	paras := m.state.RefResolved.Scene.Paragraphs
	switch {
	case edge < 0:
		m.state.RefParaIdx = 0
		m.state.RefManualScroll = true
		m.centerRefParaInView()
	case edge > 0:
		m.state.RefParaIdx = len(paras) - 1
		m.state.RefManualScroll = true
		m.centerRefParaInView()
	default:
		m.stepRefPara(delta)
	}
}

func (m *Model) scrollRefLines(delta, edge int) {
	if edge < 0 {
		m.state.RefScrollOffset = 0
		m.state.RefManualScroll = true
		return
	}
	if edge > 0 {
		pal, refW, refH := m.refPaneGeometry()
		_, totalLines, availLines, _ := renderReferencePane(
			pal, m.snap, refOptsFromState(m.snap, m.state, m.isRefPaneFocused()), refW, refH,
		)
		m.state.RefScrollOffset = max(0, totalLines-availLines)
		m.state.RefManualScroll = true
		return
	}
	m.scrollRefPane(delta)
}

func (m *Model) moveRefFeedbackSelection(delta, edge int) {
	if m.snap == nil || len(m.snap.Scenes) == 0 {
		return
	}
	sv := m.snap.Scenes[clampIndex(m.state.SceneIdx, len(m.snap.Scenes))]
	items := OpenSceneFeedback(sv)
	if len(items) == 0 {
		m.state.RefFeedbackIdx = 0
		return
	}
	switch {
	case edge < 0:
		m.state.RefFeedbackIdx = 0
	case edge > 0:
		m.state.RefFeedbackIdx = len(items) - 1
	default:
		m.state.RefFeedbackIdx = clampIndex(m.state.RefFeedbackIdx+delta, len(items))
	}
	m.scrollRefFeedbackIntoView()
}

func (m *Model) resolveSelectedRefFeedback() {
	if m.snap == nil || len(m.snap.Scenes) == 0 || m.projectRoot == "" {
		return
	}
	sIdx := clampIndex(m.state.SceneIdx, len(m.snap.Scenes))
	sv := m.snap.Scenes[sIdx]
	items := OpenSceneFeedback(sv)
	if len(items) == 0 {
		m.state.StatusBanner = "no open comments in scene"
		return
	}
	selIdx := clampIndex(m.state.RefFeedbackIdx, len(items))
	target := items[selIdx]
	proj, err := storage.OpenProject(m.projectRoot)
	if err != nil {
		m.state.StatusBanner = "open failed: " + err.Error()
		return
	}
	if _, err := comments.ResolveComment(proj, target.ID, core.CommentResolved); err != nil {
		m.state.StatusBanner = "resolve failed: " + err.Error()
		return
	}
	m.forceReloadSnapshot()
	if len(m.snap.Scenes) > 0 {
		updatedSV := m.snap.Scenes[clampIndex(m.state.SceneIdx, len(m.snap.Scenes))]
		updatedItems := OpenSceneFeedback(updatedSV)
		if len(updatedItems) == 0 {
			m.state.RefFeedbackIdx = 0
		} else {
			m.state.RefFeedbackIdx = clampIndex(selIdx, len(updatedItems))
		}
	} else {
		m.state.RefFeedbackIdx = 0
	}
	m.scrollRefFeedbackIntoView()
	m.broadcastFocus()
	m.state.StatusBanner = "resolved comment"
}

func (m *Model) toggleSplitPane() {
	if m.state.SplitOpen {
		m.closeSplitPane()
		return
	}
	m.openSplitPane()
}

func (m *Model) openSplitPane() {
	m.clearCanvasSelection()
	m.exitVisualMode()
	m.state.View = ViewManuscript
	if m.state.Width < minSplitWidth {
		m.state.StatusBanner = fmt.Sprintf("split requires terminal width >= %d", minSplitWidth)
		return
	}
	m.state.SplitOpen = true
	m.state.SpineOpen = false
	m.state.FocusPane = PaneRight
	m.configureEditorSize(m.state.Width, m.state.Height, m.state.ColumnWidth)
	m.refreshRefPaneState(true)
	m.keepManuscriptCursorVisible()
	m.state.StatusBanner = "split view ON"
}

func (m *Model) closeSplitPane() {
	m.clearCanvasSelection()
	m.exitVisualMode()
	m.state.SplitOpen = false
	m.state.FocusPane = PaneRight
	m.configureEditorSize(m.state.Width, m.state.Height, m.state.ColumnWidth)
	m.keepManuscriptCursorVisible()
	m.state.StatusBanner = "split view OFF"
}

func (m *Model) toggleRefDiff() {
	m.clearCanvasSelection()
	m.state.RefDiff = !m.state.RefDiff
	m.refreshRefMentions()
	m.refreshRefFiltered()
	m.realignOrClampRefScroll()
	if m.state.RefDiff {
		m.state.StatusBanner = "reference word diff ON"
		return
	}
	m.state.StatusBanner = "reference word diff OFF"
}

func (m *Model) cycleRefFilter() {
	m.setRefFilter(CycleRefFilter(m.state.RefFilter))
}

func (m *Model) setRefFilterFromQuery(raw string) {
	mode, err := ParseRefFilter(raw)
	if err != nil {
		m.state.StatusBanner = err.Error()
		return
	}
	m.setRefFilter(mode)
}

func (m *Model) setRefFilter(mode RefFilter) {
	m.clearCanvasSelection()
	if mode == "" {
		mode = RefFilterFull
	}
	m.state.RefFilter = mode
	m.refreshRefMentions()
	m.refreshRefFiltered()
	m.realignOrClampRefScroll()
	m.state.StatusBanner = "reference filter: " + string(mode)
	if m.projectRoot != "" {
		st, err := UpdateState(m.projectRoot, func(f *FocusState) {
			f.RefFilter = mode
		})
		if err == nil {
			m.lastStateHash = focusFingerprint(st)
			m.lastStateMtime = stateFileModTime(m.projectRoot)
		}
	}
}

func (m *Model) toggleRefAutoSync() {
	if m.state.RefAutoSync && m.state.RefManualScroll {
		m.state.RefManualScroll = false
		m.alignRefScrollIfSynced()
		m.state.StatusBanner = "reference auto-sync ON"
		return
	}
	m.state.RefAutoSync = !m.state.RefAutoSync
	if m.state.RefAutoSync {
		m.state.RefManualScroll = false
		m.alignRefScrollIfSynced()
		m.state.StatusBanner = "reference auto-sync ON"
		return
	}
	m.state.StatusBanner = "reference auto-sync OFF"
}

func (m *Model) cycleRefBaseline(dir int) {
	m.clearCanvasSelection()
	m.exitVisualMode()
	var proj *storage.Project
	if m.snap != nil {
		proj = m.snap.Project
	}
	m.state.RefBaseline = CycleBaselineRef(proj, m.state.RefBaseline, dir)
	m.refreshRefPaneState(true)
	if !m.state.SplitOpen && m.state.View != ViewReference {
		m.refreshRefBaseline()
	}
	m.state.StatusBanner = "baseline: " + nonEmpty(m.state.RefResolved.Label, FormatBaselineRef(m.state.RefBaseline))
}

func (m *Model) setRefTab(tab RefTab) {
	m.clearCanvasSelection()
	if tab != RefTabProse {
		m.exitVisualMode()
	}
	m.state.RefTab = tab
	m.state.RefScrollOffset = 0
	m.state.StatusBanner = ""
	if tab == RefTabProse {
		m.state.RefManualScroll = false
	}
	m.refreshRefPaneState(false)
	if tab == RefTabProse && !m.state.RefAutoSync {
		m.centerRefParaInView()
	}
	if tab == RefTabFeedback {
		m.scrollRefFeedbackIntoView()
	}
}

func (m *Model) executeCompareRef(rawRef string) {
	m.clearCanvasSelection()
	m.exitVisualMode()
	m.state.RefBaseline = ParseBaselineRef(rawRef)
	if m.state.View == ViewManuscript && !m.state.SplitOpen && m.state.Width >= minSplitWidth {
		m.state.SplitOpen = true
		m.state.SpineOpen = false
		m.state.FocusPane = PaneRight
		m.configureEditorSize(m.state.Width, m.state.Height, m.state.ColumnWidth)
	}
	m.refreshRefPaneState(true)
	if !m.state.SplitOpen && m.state.View != ViewReference {
		m.refreshRefBaseline()
	}
	if warn := strings.TrimSpace(m.state.RefResolved.Warning); warn != "" {
		m.state.StatusBanner = warn
		return
	}
	m.state.StatusBanner = "compare: " + nonEmpty(m.state.RefResolved.Label, FormatBaselineRef(m.state.RefBaseline))
}

func (m *Model) saveActiveRewriteDraft() {
	if isManuscriptEditMode(m.state.EditMode) {
		if m.commitManuscriptDraft() {
			m.refreshRefPaneState(false)
		}
		return
	}
	if m.state.EditMode != EditNone {
		m.commitActiveEdit()
		return
	}
	m.state.StatusBanner = "no active rewrite draft"
}

func (m *Model) requestDiscardRewriteDraft() {
	if !isFullSceneEditMode(m.state.EditMode) {
		m.state.StatusBanner = "no active rewrite draft"
		return
	}
	if m.state.EditorDirty {
		if !m.state.DraftPaused {
			m.pauseSceneRewrite()
		}
		m.confirmDiscard = true
		m.state.StatusBanner = discardConfirmBanner
		return
	}
	m.discardSceneRewrite()
	m.refreshRefPaneState(false)
}

func batchNonNilCmds(cmds ...tea.Cmd) tea.Cmd {
	var nonNil []tea.Cmd
	for _, c := range cmds {
		if c != nil {
			nonNil = append(nonNil, c)
		}
	}
	switch len(nonNil) {
	case 0:
		return nil
	case 1:
		return nonNil[0]
	default:
		return tea.Batch(nonNil...)
	}
}

func (m *Model) canPreviewAssetWithP() bool {
	return m.state.View == ViewBible ||
		m.state.View == ViewOutline ||
		(m.isRefPaneFocused() && m.state.RefTab == RefTabContext)
}

func (m *Model) activeAssetTarget() (string, string, []core.AssetMeta) {
	if m.snap == nil {
		return "", "", nil
	}
	if m.state.View == ViewBible {
		if len(m.snap.Notes) == 0 {
			return "", "", nil
		}
		note := m.snap.Notes[clampIndex(m.state.NoteIdx, len(m.snap.Notes))]
		return note.ID, nonEmpty(note.Title, note.ID), m.snap.AssetsForTarget(note.ID)
	}
	if len(m.snap.Scenes) == 0 {
		return "", "", nil
	}
	sIdx := clampIndex(m.state.SceneIdx, len(m.snap.Scenes))
	if m.state.View == ViewOutline {
		sIdx = clampIndex(m.state.OutlineIdx, len(m.snap.Scenes))
	}
	sv := m.snap.Scenes[sIdx]
	return sv.Scene.ID, nonEmpty(sv.Scene.Title, sv.Scene.ID), m.snap.AssetsForTarget(sv.Scene.ID)
}

func (m *Model) currentAssetItems() []core.AssetMeta {
	if m.snap == nil {
		return nil
	}
	if m.state.AssetPreviewOpen && m.state.AssetPreviewTargetID != "" {
		return m.snap.AssetsForTarget(m.state.AssetPreviewTargetID)
	}
	_, _, items := m.activeAssetTarget()
	return items
}

func (m *Model) openAssetLightbox() tea.Cmd {
	m.clearCanvasSelection()
	targetID, title, items := m.activeAssetTarget()
	if len(items) == 0 {
		m.state.StatusBanner = "No linked assets for active item"
		return nil
	}
	m.state.AssetPreviewOpen = true
	m.state.AssetPreviewTargetID = targetID
	m.state.AssetPreviewTitle = title
	m.state.AssetIdx = clampIndex(m.state.AssetIdx, len(items))
	m.state.StatusBanner = ""
	return m.syncAssetPreviews()
}

func (m *Model) stepAsset(delta int) tea.Cmd {
	items := m.currentAssetItems()
	if len(items) == 0 {
		return nil
	}
	n := len(items)
	m.state.AssetIdx = ((m.state.AssetIdx+delta)%n + n) % n
	return m.syncAssetPreviews()
}

func (m *Model) openActiveAssetExternally() tea.Cmd {
	items := m.currentAssetItems()
	if len(items) == 0 {
		m.state.StatusBanner = "No linked assets for active item"
		return nil
	}
	meta := items[clampIndex(m.state.AssetIdx, len(items))]
	absPath, ok := m.snap.AssetPath(meta.ID)
	if !ok {
		m.state.StatusBanner = fmt.Sprintf("Asset missing on disk: %s", nonEmpty(meta.FileName, meta.ID))
		return nil
	}
	return openExternalFileCmd(absPath)
}

func (m *Model) handleLightboxKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch normalizeKeyToken(msg.String()) {
	case keyNameEsc, "q":
		m.state.AssetPreviewOpen = false
		return m, m.syncAssetPreviews()
	case keyNameLeft, "h", "[":
		return m, m.stepAsset(-1)
	case keyNameRight, "l", "]":
		return m, m.stepAsset(1)
	case "o", keyNameEnter:
		return m, m.openActiveAssetExternally()
	default:
		return m, nil
	}
}

func (m *Model) syncAssetPreviews() tea.Cmd {
	if m.state.AssetPreviewOpen {
		m.state.InlineThumbView = ""
		m.state.InlineAssetDims = nil
		return m.syncLightboxPreview()
	}
	inlineCmd := m.syncInlineBibleThumb()
	lightboxCmd := m.syncLightboxPreview()
	return batchNonNilCmds(inlineCmd, lightboxCmd)
}

func (m *Model) syncInlineBibleThumb() tea.Cmd {
	m.state.InlineThumbView = ""
	m.state.InlineAssetDims = nil
	if m.snap == nil || m.state.View != ViewBible || len(m.snap.Notes) == 0 {
		return nil
	}
	note := m.snap.Notes[clampIndex(m.state.NoteIdx, len(m.snap.Notes))]
	items := m.snap.AssetsForTarget(note.ID)
	if len(items) == 0 {
		return nil
	}
	dimsMap := make(map[string]string, len(items))
	for _, item := range items {
		if p, ok := m.snap.AssetPath(item.ID); ok {
			if w, h, hasDims := readImageDimensions(p); hasDims {
				dimsMap[item.ID] = formatImageDims(w, h)
			}
		}
	}
	m.state.InlineAssetDims = dimsMap
	m.state.AssetIdx = clampIndex(m.state.AssetIdx, len(items))
	if m.state.ImagePreviewMode == ImageModeOff {
		return nil
	}
	meta := items[m.state.AssetIdx]
	absPath, ok := m.snap.AssetPath(meta.ID)
	if !ok || !isPreviewableImage(absPath) {
		return nil
	}
	preview, _, cmd, rendered := m.media.Render(
		meta.ID, absPath, inlineThumbMaxCols, inlineThumbMaxRows, m.state.ImagePreviewMode,
	)
	if rendered {
		m.state.InlineThumbView = preview
	}
	return cmd
}

func (m *Model) syncLightboxPreview() tea.Cmd {
	m.state.LightboxPreviewView = ""
	m.state.LightboxDims = ""
	m.state.LightboxFileSize = 0
	if m.snap == nil || !m.state.AssetPreviewOpen {
		return nil
	}
	items := m.snap.AssetsForTarget(m.state.AssetPreviewTargetID)
	if len(items) == 0 {
		m.state.AssetPreviewOpen = false
		return nil
	}
	m.state.AssetIdx = clampIndex(m.state.AssetIdx, len(items))
	meta := items[m.state.AssetIdx]
	absPath, ok := m.snap.AssetPath(meta.ID)
	if !ok {
		return nil
	}
	if info, err := os.Stat(absPath); err == nil && !info.IsDir() {
		m.state.LightboxFileSize = info.Size()
	}
	if w, h, hasDims := readImageDimensions(absPath); hasDims {
		m.state.LightboxDims = formatImageDims(w, h)
	}
	if m.state.ImagePreviewMode == ImageModeOff || !isPreviewableImage(absPath) {
		return nil
	}
	_, width, _, innerHeight := measureInnerHeight(m.snap, m.state)
	cols, rows := lightboxPreviewAreaSize(width, innerHeight)
	preview, dims, cmd, rendered := m.media.Render(
		meta.ID, absPath, cols, rows, m.state.ImagePreviewMode,
	)
	if dims != "" {
		m.state.LightboxDims = dims
	}
	if rendered {
		m.state.LightboxPreviewView = preview
	}
	return cmd
}

// Run launches the interactive Bubble Tea v2 TUI loop for a project.
func Run(ctx context.Context, proj *storage.Project, opts Options) error {
	snap, err := BuildDataSnapshot(proj, HasLayer(opts.Layers, LayerLint))
	if err != nil {
		return err
	}
	opts.Interactive = true
	model := NewModel(snap, opts)
	p := tea.NewProgram(
		model,
		tea.WithContext(ctx),
		tea.WithInput(os.Stdin),
		tea.WithOutput(os.Stdout),
	)
	_, err = p.Run()
	return err
}
