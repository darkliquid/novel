package studio

import (
	"context"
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

	"github.com/darkliquid/novel/pkg/core"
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
	Interactive  bool
	Width        int
	Height       int
}

type tickMsg time.Time

// Model implements the Bubble Tea v2 Elm-architecture state machine for one studio pane
// using official Bubbles v2 viewport, textinput, textarea, key, and help components.
type Model struct {
	projectRoot         string
	snap                *DataSnapshot
	state               ViewState
	viewport            viewport.Model
	searchInput         textinput.Model
	jumpInput           textinput.Model
	promptInput         textinput.Model
	bibleFilterInput    textinput.Model
	paletteInput        textinput.Model
	palettePrevMode     StudioMode
	editor              textarea.Model
	editorOriginal      string
	draftSceneID        string
	confirmEscSingle    bool
	preEditCache        map[string][]core.Scene
	snapCache           map[string][]core.Scene
	bibleForm           *bibleFormState
	sceneSheetForm      *sceneSheetFormState
	keys                studioKeyMap
	lastStateHash       string
	lastStateMtime      int64
	activeLeaseResource string
	activeLeaseToken    string
	sessionSnapTaken    bool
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
		state: ViewState{
			View:              view,
			Mode:              ModeNormal,
			KeymapPreset:      preset,
			ShowOnboardingTip: opts.Interactive && preset == KeymapPresetModal,
			ParaIdx:           opts.ParaIdx,
			Layers:            layers,
			Follow:            opts.Follow,
			ColumnWidth:       colW,
			CustomWidthSet:    customWidthSet,
			Theme:             themeCfg,
			KeyOverrides:      keyOverrides,
			Width:             w,
			Height:            h,
		},
	}
	if len(km.LegacyWarnings) > 0 && m.state.StatusBanner == "" {
		m.state.StatusBanner = legacyKeybindingsBanner
	}
	m.initEditorAndPrompt(w, h, colW)
	m.applyInitialFocus(snap, opts)
	m.keepManuscriptCursorVisible()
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
			m.lastStateHash = focusFingerprint(st)
			m.lastStateMtime = stateFileModTime(m.projectRoot)
		}
	}
}

// State returns a snapshot of the model's current ViewState for rendering or testing.
func (m *Model) State() ViewState {
	return m.state
}

// Init starts the periodic file/focus synchronization ticker.
func (m *Model) Init() tea.Cmd {
	return scheduleTick()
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
		m.state.Width = ev.Width
		m.state.Height = ev.Height
		m.searchInput.SetWidth(max(minSearchWidth, ev.Width-searchInputPad))
		m.jumpInput.SetWidth(max(minSearchWidth, ev.Width-jumpInputPad))
		m.promptInput.SetWidth(max(minSearchWidth, ev.Width-promptInputPad))
		m.bibleFilterInput.SetWidth(max(minSearchWidth, ev.Width-searchInputPad))
		m.paletteInput.SetWidth(paletteInputWidth(ev.Width))
		m.configureEditorSize(ev.Width, ev.Height, m.state.ColumnWidth)
		m.keepManuscriptCursorVisible()
		return m, nil
	case tickMsg:
		m.syncExternal()
		return m, scheduleTick()
	case tea.MouseClickMsg:
		return m.handleMouseClick(ev)
	case tea.MouseWheelMsg:
		return m.handleMouseWheelMsg(ev), nil
	case tea.KeyPressMsg:
		return m.handleKey(ev)
	default:
		if m.state.PaletteOpen {
			var cmd tea.Cmd
			m.paletteInput, cmd = m.paletteInput.Update(msg)
			m.state.PaletteView = m.paletteInput.View()
			return m, cmd
		}
		if m.state.EditMode == EditBibleNote || m.state.EditMode == EditSceneSheet {
			return m, m.updateActiveFormMsg(msg)
		}
	}
	return m, nil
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
	pal, width, colWidth, innerHeight, _, _ := computeInnerHeight(m.snap, m.state)

	sIdx := clampIndex(m.state.SceneIdx, len(m.snap.Scenes))
	sv := m.snap.Scenes[sIdx]
	var headerLines, drawerLines int
	if !m.state.ZenMode {
		_, headerLines = renderManuscriptHeader(pal, sv, m.state, colWidth)
		drawerLines = countLines(renderManuscriptDrawers(pal, m.snap, m.state, sIdx, colWidth))
	}
	vp, totalLines, availLines, _, _ := buildManuscriptViewport(
		pal, sv, m.state, width, colWidth, innerHeight, headerLines, drawerLines,
	)
	return vp, totalLines, availLines, true
}

func (m *Model) buildCurrentBibleViewport() (viewport.Model, int, int, bool) {
	if m.state.View != ViewBible || m.snap == nil || len(m.snap.Notes) == 0 || m.state.EditMode == EditBibleNote {
		return viewport.Model{}, 0, 0, false
	}
	pal, width, colWidth, innerHeight, _, _ := computeInnerHeight(m.snap, m.state)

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
	default:
		m.state.Mode = ModeNormal
	}
}

func (m *Model) openCommandPalette() tea.Cmd {
	m.palettePrevMode = effectiveStudioMode(m.state)
	if isManuscriptEditMode(m.state.EditMode) && m.editor.Focused() {
		m.editor.Blur()
		m.state.EditorView = m.editor.View()
	}
	m.state.LeaderPrefix = nil
	m.state.ShowOnboardingTip = false
	m.state.ShowFullHelp = false
	m.state.PaletteOpen = true
	m.state.PaletteIdx = 0
	m.state.Mode = ModeCommand
	m.paletteInput.SetValue("")
	cmd := m.paletteInput.Focus()
	m.refreshPaletteEntries()
	return cmd
}

func (m *Model) cancelActiveEdit() {
	m.editor.Blur()
	m.editor.Placeholder = ""
	m.releaseEditLease()
	m.bibleForm = nil
	m.sceneSheetForm = nil
	m.clearManuscriptEditorState()
}

func isSafeDuringEdit(actionID string, editMode EditKind) bool {
	if strings.HasPrefix(actionID, "theme:") {
		return true
	}
	switch resolveCanonicalActionID(actionID) {
	case actionToggleEntities, actionToggleAttr, actionToggleComments,
		actionToggleTags, actionToggleLint,
		actionCycleWidth, actionWidenCol, actionNarrowCol,
		actionToggleFollow, actionHelp:
		return true
	case actionToggleZen, actionToggleSpine:
		return isManuscriptEditMode(editMode)
	default:
		return false
	}
}

func (m *Model) closeCommandPalette(restoreFocus bool) tea.Cmd {
	m.paletteInput.Blur()
	m.paletteInput.SetValue("")
	m.state.PaletteOpen = false
	m.state.PaletteQuery = ""
	m.state.PaletteIdx = 0
	m.state.PaletteView = ""
	m.state.PaletteEntries = nil
	m.state.Mode = m.palettePrevMode
	m.syncMode()
	if restoreFocus && m.state.Mode == ModeInsert && m.state.EditMode != EditNone &&
		!m.state.DraftPaused && isManuscriptEditMode(m.state.EditMode) {
		cmd := m.editor.Focus()
		m.state.EditorView = m.editor.View()
		return cmd
	}
	return nil
}

func (m *Model) refreshPaletteEntries() {
	m.state.PaletteQuery = m.paletteInput.Value()
	m.state.PaletteView = m.paletteInput.View()
	m.state.PaletteEntries = FuzzyMatchPalette(BuildPaletteEntries(m.keys, nil), m.state.PaletteQuery)
	m.state.PaletteIdx = clampIndex(m.state.PaletteIdx, len(m.state.PaletteEntries))
}

func (m *Model) runSelectedPaletteEntry() tea.Cmd {
	if len(m.state.PaletteEntries) == 0 {
		return m.closeCommandPalette(true)
	}
	idx := clampIndex(m.state.PaletteIdx, len(m.state.PaletteEntries))
	entry := m.state.PaletteEntries[idx]
	if m.state.EditMode != EditNone && !m.state.DraftPaused && !isSafeDuringEdit(entry.ActionID, m.state.EditMode) {
		m.cancelActiveEdit()
	}
	m.closeCommandPalette(false)
	actionCmd := m.executeActionID(entry.ActionID)
	m.syncMode()
	if m.state.Mode == ModeInsert && !m.state.DraftPaused &&
		isManuscriptEditMode(m.state.EditMode) && !m.editor.Focused() {
		focusCmd := m.editor.Focus()
		m.state.EditorView = m.editor.View()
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
	case keyNameDown, "ctrl+j", "ctrl+n":
		if len(m.state.PaletteEntries) > 0 {
			m.state.PaletteIdx = clampIndex(m.state.PaletteIdx+1, len(m.state.PaletteEntries))
		}
		return m, nil
	case keyNameUp, "ctrl+k", keyNameCtrlP:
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
	if m.state.PaletteOpen {
		return m.handlePaletteKey(msg)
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
		normalizeKeyToken(msg.String()) == m.keys.LeaderKey &&
		m.keys.HasLeaderPrefix([]string{m.keys.LeaderKey})
}

func (m *Model) handleLeaderContinuationKey(msg tea.KeyPressMsg) tea.Cmd {
	tok := normalizeKeyToken(msg.String())
	if tok == keyNameEsc {
		m.state.LeaderPrefix = nil
		return nil
	}
	if tok == "" {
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
	if cmd, handled := m.handleOverlayOrActionKey(msg); handled {
		return cmd, true
	}
	m.state.StatusBanner = ""
	if m.handleNavOrToggleKey(msg) {
		m.keepManuscriptCursorVisible()
		m.broadcastFocus()
		return nil, true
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
	id := resolveCanonicalActionID(actionID)
	if m.executeViewAction(id) || m.executeLayerOrToggleAction(id) {
		return nil
	}
	if cmd, handled := m.executePromptOrEditAction(id); handled {
		return cmd
	}
	m.executeNavOrReviewAction(id)
	return nil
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
		m.state.SpineOpen = !m.state.SpineOpen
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
			m.state.BibleLinksExpanded = !m.state.BibleLinksExpanded
		}
	case actionToggleCorkboard:
		if m.state.View == ViewStats {
			m.toggleStatsTab(1)
		} else {
			m.state.OutlineCorkboard = !m.state.OutlineCorkboard
		}
	case actionReload:
		m.reloadSnapshot()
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
		m.releaseEditLease()
		return tea.Quit, true
	case actionCommandPalette:
		return m.openCommandPalette(), true
	case actionAddComment:
		return m.beginPrompt(PromptAddComment), true
	case actionNewScene:
		return m.beginPrompt(PromptNewScene), true
	case actionNewNote:
		return m.beginPrompt(PromptNewNote), true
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
	case actionCommand:
		return m.beginJumpPrompt(), true
	case actionSearch:
		return m.beginSearchPrompt(), true
	case actionFilterBible:
		return m.beginBibleFilterPrompt(), true
	default:
		return nil, false
	}
}

func (m *Model) executeNavOrReviewAction(id string) {
	switch id {
	case actionInspect:
		m.activateCurrentItem(true)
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
	m.state.View = v
	if v != ViewManuscript {
		m.state.QuickReview = false
	}
	if v == ViewStats && m.snap != nil {
		m.snap.EnsureStats()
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
	m.syncMode()
	m.keepManuscriptCursorVisible()
	m.broadcastFocus()
}

func (m *Model) toggleDisplayLayer(layer DisplayLayer) {
	m.state.Layers = ToggleLayer(m.state.Layers, layer)
	if layer == LayerLint && HasLayer(m.state.Layers, LayerLint) && m.snap != nil {
		m.snap.EnsureLint(m.state.SceneIdx)
	}
	m.keepManuscriptCursorVisible()
	m.broadcastFocus()
}

func (m *Model) applyWidthChange() {
	m.configureEditorSize(m.state.Width, m.state.Height, m.state.ColumnWidth)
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
		m.state.BibleLinksExpanded = !m.state.BibleLinksExpanded
		return nil, true
	case m.state.View == ViewStats && key.Matches(msg, m.keys.ToggleLinks):
		m.state.StatsExpandChaps = !m.state.StatsExpandChaps
		return nil, true
	case key.Matches(msg, m.keys.Search):
		return m.beginSearchPrompt(), true
	case key.Matches(msg, m.keys.Jump):
		return m.beginJumpPrompt(), true
	case key.Matches(msg, m.keys.Edit):
		return m.executeActionID(actionInsert), true
	case key.Matches(msg, m.keys.InsertBelow) && m.state.View == ViewManuscript:
		return m.beginManuscriptEdit(EditInsertBelow), true
	case key.Matches(msg, m.keys.InsertAbove) && m.state.View == ViewManuscript:
		return m.beginManuscriptEdit(EditInsertAbove), true
	case key.Matches(msg, m.keys.NewNote):
		return m.executeActionID(actionNewNote), true
	case key.Matches(msg, m.keys.NewItem):
		if m.keys.Preset == KeymapPresetClassic {
			return m.beginNewItemPrompt(), true
		}
		return m.executeActionID(actionNewScene), true
	case key.Matches(msg, m.keys.AddComment) && m.state.View == ViewManuscript:
		return m.executeActionID(actionAddComment), true
	case key.Matches(msg, m.keys.ResolveComment) && m.state.View == ViewManuscript:
		return m.executeActionID(actionResolveComment), true
	}
	return m.handleLayoutAndScrollKey(msg)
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
	m.jumpToSceneIndex(scIdx, pIdx)
	m.state.View = ViewManuscript
	sv := m.snap.Scenes[scIdx]
	m.state.StatusBanner = fmt.Sprintf("→ [%s] Sc %d.%d ¶%d", tag, sv.ChapterNum, sv.Scene.SceneInChap, pIdx+1)
	m.keepManuscriptCursorVisible()
	m.broadcastFocus()
}

func (m *Model) toggleZenMode() {
	m.state.ZenMode = !m.state.ZenMode
	if m.state.ZenMode {
		m.state.View = ViewManuscript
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
	switch {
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
	return nil, false
}

func (m *Model) beginNewItemPrompt() tea.Cmd {
	switch m.state.View {
	case ViewBible:
		return m.beginPrompt(PromptNewNote)
	case ViewManuscript, ViewOutline:
		return m.beginPrompt(PromptNewScene)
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
		m.activateCurrentItem(true)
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
		return m, nil
	case keyNameEnter:
		m.bibleFilterInput.Blur()
		m.syncBibleFilterState()
		m.snapToFirstFilteredNote()
		m.broadcastFocus()
		return m, nil
	default:
		var cmd tea.Cmd
		m.bibleFilterInput, cmd = m.bibleFilterInput.Update(msg)
		m.syncBibleFilterState()
		m.snapToFirstFilteredNote()
		return m, cmd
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
		m.state.NoteIdx = filtered[0]
		m.state.BibleLinkIdx = 0
		m.state.BibleScrollOffset = 0
	}
}

func (m *Model) toggleLayerKey(msg tea.KeyPressMsg) {
	switch {
	case key.Matches(msg, m.keys.ToggleEntity):
		m.state.Layers = ToggleLayer(m.state.Layers, LayerEntities)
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
		m.state.NoteIdx = filtered[edgeIndex(delta, len(filtered))]
		m.state.BibleLinkIdx = 0
		m.state.BibleScrollOffset = 0
		return
	}
	curPos := max(0, slices.Index(filtered, m.state.NoteIdx))
	nextPos := clampIndex(curPos+delta, len(filtered))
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
	if scope == scopeSceneEdge || scope == scopeNovelEdge {
		m.state.OutlineIdx = edgeIndex(delta, len(m.snap.Scenes))
	} else {
		m.state.OutlineIdx = clampIndex(m.state.OutlineIdx+delta, len(m.snap.Scenes))
	}
	m.state.SceneIdx = m.state.OutlineIdx
	m.state.ParaIdx = 0
	m.state.ScrollOffset = 0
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
	m.jumpToSceneIndex(0, 0)
	m.state.StatusBanner = "jumped to start of novel"
}

func (m *Model) jumpNovelEnd() {
	if len(m.snap.Scenes) == 0 {
		return
	}
	lastScene := len(m.snap.Scenes) - 1
	lastPara := max(0, len(m.snap.Scenes[lastScene].Scene.Paragraphs)-1)
	m.jumpToSceneIndex(lastScene, lastPara)
	m.state.StatusBanner = "jumped to end of novel"
}

func (m *Model) jumpToSceneIndex(sceneIdx, paraIdx int) {
	if len(m.snap.Scenes) == 0 {
		return
	}
	idx := clampIndex(sceneIdx, len(m.snap.Scenes))
	m.state.SceneIdx = idx
	m.state.OutlineIdx = idx
	paras := m.snap.Scenes[idx].Scene.Paragraphs
	if len(paras) > 0 {
		m.state.ParaIdx = clampIndex(paraIdx, len(paras))
	} else {
		m.state.ParaIdx = 0
	}
	m.state.ScrollOffset = 0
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
	if m.state.View != ViewManuscript && !m.state.ZenMode {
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
	case cmdNameComment:
		return actionAddComment, true
	case "resolve":
		return actionResolveComment, true
	case "new-scene":
		return actionNewScene, true
	case "new-note":
		return actionNewNote, true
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

func (m *Model) applyJumpQuery(raw string) (tea.Cmd, bool) {
	q := strings.ToLower(strings.TrimSpace(raw))
	if q == "" {
		return nil, false
	}
	if rest, hasColon := strings.CutPrefix(q, ":"); hasColon {
		trimmedRest := strings.TrimSpace(rest)
		if n, err := strconv.Atoi(trimmedRest); err != nil || n <= 0 {
			q = trimmedRest
		}
	}
	if q == "" {
		return nil, false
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
	if actionID, ok := colonCommandActionID(q); ok {
		return m.executeActionID(actionID), true
	}
	if m.snap == nil || len(m.snap.Scenes) == 0 {
		return nil, false
	}
	return nil, m.applySceneJumpQuery(q)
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
			m.jumpToSceneIndex(idx, 0)
			m.state.View = ViewManuscript
			m.state.StatusBanner = "jumped to " + q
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
		m.jumpToSceneIndex(idx, 0)
		m.state.View = ViewManuscript
		m.state.StatusBanner = "jumped to " + q
		return true
	}
	return false
}

func (m *Model) executeParaOrSceneJump(q string) bool {
	for _, prefix := range []string{"p", "¶", ":"} {
		if rest, ok := strings.CutPrefix(q, prefix); ok {
			if n, err := strconv.Atoi(strings.TrimSpace(rest)); err == nil && n > 0 {
				m.jumpToSceneIndex(m.state.SceneIdx, n-1)
				m.state.View = ViewManuscript
				m.state.StatusBanner = "jumped to ¶" + strconv.Itoa(n)
				return true
			}
		}
	}
	trimmed := strings.TrimPrefix(strings.TrimPrefix(q, "#"), "s")
	if idx := m.snap.FindSceneIndex(trimmed); idx >= 0 {
		m.jumpToSceneIndex(idx, 0)
		m.state.View = ViewManuscript
		m.state.StatusBanner = "jumped to " + q
		return true
	}
	if n, err := strconv.Atoi(trimmed); err == nil && n >= 1 && n <= len(m.snap.Scenes) {
		m.jumpToSceneIndex(n-1, 0)
		m.state.View = ViewManuscript
		m.state.StatusBanner = "jumped to scene " + strconv.Itoa(n)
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
}

func (m *Model) stepScene(delta int) {
	if len(m.snap.Scenes) == 0 {
		return
	}
	next := clampIndex(m.state.SceneIdx+delta, len(m.snap.Scenes))
	if next != m.state.SceneIdx {
		m.state.SceneIdx = next
		m.state.OutlineIdx = next
		m.state.ParaIdx = 0
		m.state.ScrollOffset = 0
	}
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
		m.stepScene(-1)
		prev := m.snap.Scenes[m.state.SceneIdx]
		m.state.ParaIdx = max(0, len(prev.Scene.Paragraphs)-1)
		m.state.ScrollOffset = 0
		return
	}
	if next >= len(sv.Scene.Paragraphs) && m.state.SceneIdx+1 < len(m.snap.Scenes) {
		m.stepScene(1)
		return
	}
	m.state.ParaIdx = clampIndex(next, len(sv.Scene.Paragraphs))
}

func (m *Model) keepManuscriptCursorVisible() {
	if m.state.View != ViewManuscript || m.snap == nil {
		return
	}
	m.state.ManualScroll = false
	m.state.ScrollOffset = ComputeManuscriptScrollOffset(m.snap, m.state)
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
		if len(m.snap.Scenes) > 0 {
			m.state.SceneIdx = clampIndex(m.state.OutlineIdx, len(m.snap.Scenes))
			m.state.ParaIdx = 0
			m.setView(ViewManuscript)
		}
	case ViewSearch:
		hits := m.snap.SearchLocal(m.state.SearchQuery)
		if len(hits) == 0 {
			return
		}
		h := hits[clampIndex(m.state.SearchIdx, len(hits))]
		if h.Kind == "scene" && h.SceneIdx >= 0 {
			m.state.SceneIdx = h.SceneIdx
			m.state.ParaIdx = h.ParaIdx
			m.setView(ViewManuscript)
		} else if h.Kind == searchKindNote && h.NoteIdx >= 0 {
			m.state.NoteIdx = h.NoteIdx
			m.setView(ViewBible)
		}
	case ViewBible:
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
			m.state.NoteHistory = append(m.state.NoteHistory, clampIndex(m.state.NoteIdx, len(m.snap.Notes)))
			m.state.NoteIdx = idx
			m.state.BibleLinkIdx = 0
			m.state.BibleScrollOffset = 0
			m.state.StatusBanner = "jumped to " + target.Title
		}
	case ViewStats:
		m.activateStatsChapter()
	case ViewReference:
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
	m.jumpToSceneIndex(ch.firstSceneIdx, 0)
	m.state.View = ViewManuscript
	m.state.StatusBanner = fmt.Sprintf("opened Ch %02d", ch.num)
}

func (m *Model) stepBibleLink(delta int) {
	if m.snap == nil || len(m.snap.Notes) == 0 {
		return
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
	order := []ViewMode{ViewManuscript, ViewBible, ViewOutline, ViewStats, ViewSearch}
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
	if applyView && st.View != "" {
		m.state.View = st.View
	}
	m.applySceneAndParaFocus(st)
	m.applyNoteAndOverlayFocus(st)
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
	if st.SearchQuery != "" {
		m.state.SearchQuery = st.SearchQuery
	}
	if st.Source != "" {
		m.state.LastSource = st.Source
	}
}

func (m *Model) broadcastFocus() {
	if m.projectRoot == "" || m.snap == nil {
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

func (m *Model) syncExternal() {
	if m.projectRoot == "" || m.snap == nil {
		return
	}
	if ComputeDiskStamp(m.projectRoot) != m.snap.DiskStamp {
		m.reloadSnapshot()
	}
	if !m.state.Follow {
		return
	}
	mtime := stateFileModTime(m.projectRoot)
	if mtime == 0 || mtime == m.lastStateMtime {
		return
	}
	m.lastStateMtime = mtime
	st, ok, err := LoadState(m.projectRoot)
	if err != nil || !ok {
		return
	}
	fp := focusFingerprint(st)
	if fp == m.lastStateHash {
		return
	}
	m.lastStateHash = fp
	// Only switch the pane's active view automatically if an explicit studio_focus command asked for it;
	// passive sibling pane updates preserve this pane's dedicated view role while syncing its cursor target.
	explicitViewChange := strings.HasPrefix(st.Source, "mcp:studio_focus") || strings.HasPrefix(st.Source, "cli:")
	m.ApplyFocus(st, explicitViewChange)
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
		m.snap = fresh
		m.state.SceneIdx = clampIndex(m.state.SceneIdx, len(fresh.Scenes))
		m.state.OutlineIdx = clampIndex(m.state.OutlineIdx, len(fresh.Scenes))
		m.state.NoteIdx = clampIndex(m.state.NoteIdx, len(fresh.Notes))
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
	b.WriteString(st.NoteID)
	b.WriteByte('|')
	b.WriteString(st.HoveredEntity)
	return b.String()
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
