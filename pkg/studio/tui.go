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
	pollInterval   = 500 * time.Millisecond
	pageJumpCount  = 5
	searchInputPad = 32
	jumpInputPad   = 44
	minSearchWidth = 20
	dotSpecParts   = 2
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
	KeyOverrides map[string][]string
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
	editor              textarea.Model
	bibleForm           *bibleFormState
	sceneSheetForm      *sceneSheetFormState
	keys                studioKeyMap
	lastStateHash       string
	lastStateMtime      int64
	activeLeaseResource string
	activeLeaseToken    string
	sessionSnapTaken    bool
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
	themeCfg := opts.Theme
	if themeCfg == (core.StudioThemeConfig{}) && snap != nil && snap.Project != nil {
		themeCfg = snap.Project.Config.Studio.Theme
	}
	ti := textinput.New()
	ti.Prompt = "Search: "
	ti.Placeholder = "title, name, or phrase"
	ti.SetWidth(max(minSearchWidth, w-searchInputPad))

	ji := textinput.New()
	ji.Prompt = "Jump: "
	ji.Placeholder = "start, end, ch2, 2.1, #5, act2, p8, theme:nord"
	ji.SetWidth(max(minSearchWidth, w-jumpInputPad))

	bf := textinput.New()
	bf.Prompt = "Filter Bible: "
	bf.Placeholder = "name, alias, or type (char/location/faction/object)"
	bf.SetWidth(max(minSearchWidth, w-searchInputPad))

	vpHeight := max(minProseViewportLines, h-outerBottomLines-minListRows)
	m := &Model{
		projectRoot:      snap.Project.Root,
		snap:             snap,
		viewport:         viewport.New(viewport.WithWidth(resolveColumnWidth(w, colW)), viewport.WithHeight(vpHeight)),
		searchInput:      ti,
		jumpInput:        ji,
		bibleFilterInput: bf,
		keys:             NewKeyMap(keyOverrides),
		state: ViewState{
			View:           view,
			ParaIdx:        opts.ParaIdx,
			Layers:         layers,
			Follow:         opts.Follow,
			ColumnWidth:    colW,
			CustomWidthSet: customWidthSet,
			Theme:          themeCfg,
			KeyOverrides:   keyOverrides,
			Width:          w,
			Height:         h,
		},
	}
	m.initEditorAndPrompt(w, h, colW)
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
	m.keepManuscriptCursorVisible()
	return m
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
		m.configureEditorSize(ev.Width, ev.Height, m.state.ColumnWidth)
		m.keepManuscriptCursorVisible()
		return m, nil
	case tickMsg:
		m.syncExternal()
		return m, scheduleTick()
	case tea.MouseWheelMsg:
		return m.handleMouseWheel(ev), nil
	case tea.KeyPressMsg:
		return m.handleKey(ev)
	default:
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

func (m *Model) handleMouseWheel(msg tea.MouseWheelMsg) *Model {
	if m.state.View == ViewBible {
		vp, _, _, ok := m.buildCurrentBibleViewport()
		if ok {
			m.viewport, _ = vp.Update(msg)
			m.state.BibleScrollOffset = m.viewport.YOffset()
		}
		return m
	}
	vp, _, _, ok := m.buildCurrentManuscriptViewport()
	if !ok {
		return m
	}
	m.viewport, _ = vp.Update(msg)
	m.state.ScrollOffset = m.viewport.YOffset()
	return m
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

func (m *Model) handleKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	if m.state.EditMode != EditNone {
		return m.handleEditorKey(msg)
	}
	if m.state.PromptMode != PromptNone {
		return m.handlePromptKey(msg)
	}
	if m.bibleFilterInput.Focused() {
		return m.handleBibleFilterKey(msg)
	}
	if m.searchInput.Focused() {
		return m.handleSearchKey(msg)
	}
	if m.jumpInput.Focused() {
		return m.handleJumpKey(msg)
	}
	if cmd, handled := m.handleOverlayOrActionKey(msg); handled {
		return m, cmd
	}
	m.state.StatusBanner = ""
	if m.handleNavOrToggleKey(msg) {
		m.keepManuscriptCursorVisible()
		m.broadcastFocus()
	}
	return m, nil
}

func (m *Model) handleOverlayOrActionKey(msg tea.KeyPressMsg) (tea.Cmd, bool) {
	switch {
	case key.Matches(msg, m.keys.Quit):
		return tea.Quit, true
	case key.Matches(msg, m.keys.Help):
		m.state.ShowFullHelp = !m.state.ShowFullHelp
		return nil, true
	case key.Matches(msg, m.keys.ToggleFollow):
		m.state.Follow = !m.state.Follow
		m.state.StatusBanner = ""
		return nil, true
	case m.state.View == ViewManuscript && key.Matches(msg, m.keys.ToggleReview):
		m.state.QuickReview = !m.state.QuickReview
		if m.state.QuickReview {
			m.state.Layers = EnsureLayer(m.state.Layers, LayerTags)
			m.state.StatusBanner = "quick review ON (s:SLOW  u:CONFUSING  y:CLUNKY  X:clear)"
		} else {
			m.state.StatusBanner = "quick review OFF"
		}
		m.broadcastFocus()
		return nil, true
	case m.handleQuickReviewKey(msg):
		return nil, true
	case key.Matches(msg, m.keys.Reload):
		m.reloadSnapshot()
		m.state.StatusBanner = "reloaded"
		return nil, true
	case m.state.View == ViewBible && key.Matches(msg, m.keys.FilterBible, m.keys.Search):
		m.bibleFilterInput.SetValue(m.state.BibleFilter)
		cmd := m.bibleFilterInput.Focus()
		m.syncBibleFilterState()
		return cmd, true
	case m.state.View == ViewBible && key.Matches(msg, m.keys.ToggleLinks):
		m.state.BibleLinksExpanded = !m.state.BibleLinksExpanded
		return nil, true
	case m.state.View == ViewStats && key.Matches(msg, m.keys.ToggleLinks):
		m.state.StatsExpandChaps = !m.state.StatsExpandChaps
		return nil, true
	case key.Matches(msg, m.keys.Search):
		m.state.View = ViewSearch
		m.searchInput.SetValue(m.state.SearchQuery)
		cmd := m.searchInput.Focus()
		m.syncSearchState()
		return cmd, true
	case key.Matches(msg, m.keys.Jump):
		m.jumpInput.SetValue("")
		cmd := m.jumpInput.Focus()
		m.syncJumpState()
		return cmd, true
	case key.Matches(msg, m.keys.Edit):
		return m.beginEditAction(EditParagraph), true
	case key.Matches(msg, m.keys.InsertBelow) && m.state.View == ViewManuscript:
		return m.beginManuscriptEdit(EditInsertBelow), true
	case key.Matches(msg, m.keys.InsertAbove) && m.state.View == ViewManuscript:
		return m.beginManuscriptEdit(EditInsertAbove), true
	case key.Matches(msg, m.keys.NewItem):
		return m.beginNewItemPrompt(), true
	case key.Matches(msg, m.keys.AddComment) && m.state.View == ViewManuscript:
		return m.beginPrompt(PromptAddComment), true
	case key.Matches(msg, m.keys.ResolveComment) && m.state.View == ViewManuscript:
		m.resolveActiveComment()
		m.keepManuscriptCursorVisible()
		m.broadcastFocus()
		return nil, true
	}
	return m.handleLayoutAndScrollKey(msg)
}

func (m *Model) handleQuickReviewKey(msg tea.KeyPressMsg) bool {
	if m.state.View != ViewManuscript {
		return false
	}
	switch {
	case key.Matches(msg, m.keys.NextTag):
		m.stepTaggedParagraph(1, "")
		return true
	case key.Matches(msg, m.keys.PrevTag):
		m.stepTaggedParagraph(-1, "")
		return true
	case !m.state.QuickReview:
		return false
	case key.Matches(msg, m.keys.TagSlow):
		m.toggleParagraphReviewTag(core.ReviewTagSlow)
	case key.Matches(msg, m.keys.TagConfusing):
		m.toggleParagraphReviewTag(core.ReviewTagConfusing)
	case key.Matches(msg, m.keys.TagClunky):
		m.toggleParagraphReviewTag(core.ReviewTagClunky)
	case key.Matches(msg, m.keys.ClearTag) || msg.String() == "backspace":
		m.clearParagraphReviewTags()
	default:
		return false
	}
	m.keepManuscriptCursorVisible()
	m.broadcastFocus()
	return true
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
		m.state.StatusBanner = "zen mode ON (press z to restore chrome)"
	} else {
		m.state.StatusBanner = "zen mode OFF"
	}
	m.keepManuscriptCursorVisible()
	m.broadcastFocus()
}

func (m *Model) handleLayoutAndScrollKey(msg tea.KeyPressMsg) (tea.Cmd, bool) {
	switch {
	case key.Matches(msg, m.keys.ToggleZen):
		m.toggleZenMode()
		return nil, true
	case key.Matches(msg, m.keys.ToggleSpine) && m.state.View == ViewManuscript:
		m.state.SpineOpen = !m.state.SpineOpen
		m.keepManuscriptCursorVisible()
		return nil, true
	case key.Matches(msg, m.keys.ToggleCorkboard) && m.state.View == ViewOutline:
		m.state.OutlineCorkboard = !m.state.OutlineCorkboard
		return nil, true
	case key.Matches(msg, m.keys.ToggleCorkboard) && m.state.View == ViewStats:
		m.toggleStatsTab(1)
		return nil, true
	case key.Matches(msg, m.keys.CycleWidth):
		m.cycleColumnWidth()
		m.configureEditorSize(m.state.Width, m.state.Height, m.state.ColumnWidth)
		m.keepManuscriptCursorVisible()
		m.broadcastFocus()
		return nil, true
	case key.Matches(msg, m.keys.WidenCol):
		m.adjustColumnWidth(ColWidthStep)
		m.configureEditorSize(m.state.Width, m.state.Height, m.state.ColumnWidth)
		m.keepManuscriptCursorVisible()
		m.broadcastFocus()
		return nil, true
	case key.Matches(msg, m.keys.NarrowCol):
		m.adjustColumnWidth(-ColWidthStep)
		m.configureEditorSize(m.state.Width, m.state.Height, m.state.ColumnWidth)
		m.keepManuscriptCursorVisible()
		m.broadcastFocus()
		return nil, true
	case key.Matches(msg, m.keys.LineDown, m.keys.LineUp):
		m.state.StatusBanner = ""
		delta := 1
		if key.Matches(msg, m.keys.LineUp) {
			delta = -1
		}
		m.scrollLine(delta)
		return nil, true
	}
	return nil, false
}

func (m *Model) beginNewItemPrompt() tea.Cmd {
	switch m.state.View {
	case ViewBible:
		return m.beginPrompt(PromptNewNote)
	case ViewManuscript, ViewOutline:
		return m.beginPrompt(PromptNewScene)
	case ViewStats, ViewSearch:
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
		m.state.View = ViewManuscript
	case key.Matches(msg, m.keys.View2):
		m.state.View = ViewBible
	case key.Matches(msg, m.keys.View3):
		m.state.View = ViewOutline
	case key.Matches(msg, m.keys.View4):
		m.state.View = ViewStats
	case key.Matches(msg, m.keys.View5):
		m.state.View = ViewSearch
	case key.Matches(msg, m.keys.ToggleEntity, m.keys.ToggleAttr, m.keys.ToggleComment, m.keys.ToggleTags, m.keys.ToggleLint):
		m.toggleLayerKey(msg)
	case key.Matches(msg, m.keys.Down, m.keys.Up, m.keys.PageDown, m.keys.PageUp,
		m.keys.SceneStart, m.keys.SceneEnd, m.keys.NovelStart, m.keys.NovelEnd,
		m.keys.NextScene, m.keys.PrevScene, m.keys.NextChapter, m.keys.PrevChapter,
		m.keys.NextAct, m.keys.PrevAct):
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
		if m.ExecuteJump(target) {
			m.keepManuscriptCursorVisible()
			m.broadcastFocus()
		}
		return m, nil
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

// ExecuteJump parses a quick-jump specification (start, end, chN, actN, C.S, #N, pN) and navigates there.
func (m *Model) ExecuteJump(raw string) bool {
	q := strings.ToLower(strings.TrimSpace(raw))
	if q == "" {
		return false
	}
	if rest, ok := strings.CutPrefix(q, "theme:"); ok {
		preset := strings.TrimSpace(rest)
		if preset == "" {
			return false
		}
		m.state.Theme = core.StudioThemeConfig{Preset: preset}
		m.state.StatusBanner = "theme:" + DeriveThemeColors(m.state.Theme).Preset
		return true
	}
	if m.snap == nil || len(m.snap.Scenes) == 0 {
		return false
	}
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
	case "zen":
		m.toggleZenMode()
		return true
	case "spine", "toc":
		m.state.SpineOpen = !m.state.SpineOpen
		m.state.View = ViewManuscript
		return true
	case "corkboard":
		m.state.OutlineCorkboard = !m.state.OutlineCorkboard
		m.state.View = ViewOutline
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
				m.state.View = ViewBible
			}
		}
	case ViewOutline:
		if len(m.snap.Scenes) > 0 {
			m.state.SceneIdx = clampIndex(m.state.OutlineIdx, len(m.snap.Scenes))
			m.state.ParaIdx = 0
			m.state.View = ViewManuscript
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
			m.state.View = ViewManuscript
		} else if h.Kind == searchKindNote && h.NoteIdx >= 0 {
			m.state.NoteIdx = h.NoteIdx
			m.state.View = ViewBible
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
	m.state.View = order[next]
}

// ApplyFocus applies an external FocusState (from MCP or a sibling studio pane) to this pane.
func (m *Model) ApplyFocus(st FocusState, applyView bool) {
	if applyView && st.View != "" {
		m.state.View = st.View
	}
	m.applySceneAndParaFocus(st)
	m.applyNoteAndOverlayFocus(st)
	m.keepManuscriptCursorVisible()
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
	m.state.QuickReview = st.QuickReview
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
