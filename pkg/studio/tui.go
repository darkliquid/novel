package studio

import (
	"context"
	"os"
	"slices"
	"strings"
	"time"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/textinput"
	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"

	"github.com/darkliquid/novel-mcp/pkg/storage"
)

const (
	pollInterval   = 500 * time.Millisecond
	pageJumpCount  = 5
	searchInputPad = 32
	minSearchWidth = 20
)

// Options configures how novel studio initializes and synchronizes focus.
type Options struct {
	View    ViewMode
	Scene   string
	Note    string
	ParaIdx int
	Layers  []DisplayLayer
	Follow  bool
	Width   int
	Height  int
}

type tickMsg time.Time

// Model implements the Bubble Tea v2 Elm-architecture state machine for one studio pane
// using official Bubbles v2 viewport, textinput, key, and help components.
type Model struct {
	projectRoot    string
	snap           *DataSnapshot
	state          ViewState
	viewport       viewport.Model
	searchInput    textinput.Model
	keys           studioKeyMap
	lastStateHash  string
	lastStateMtime int64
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
	ti := textinput.New()
	ti.Prompt = "Search: "
	ti.Placeholder = "title, name, or phrase"
	ti.SetWidth(max(minSearchWidth, w-searchInputPad))

	vpHeight := max(minProseViewportLines, h-outerChromeLines)
	m := &Model{
		projectRoot: snap.Project.Root,
		snap:        snap,
		viewport:    viewport.New(viewport.WithWidth(w), viewport.WithHeight(vpHeight)),
		searchInput: ti,
		keys:        defaultKeyMap(),
		state: ViewState{
			View:    view,
			ParaIdx: opts.ParaIdx,
			Layers:  layers,
			Follow:  opts.Follow,
			Width:   w,
			Height:  h,
		},
	}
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
		m.keepManuscriptCursorVisible()
		return m, nil
	case tickMsg:
		m.syncExternal()
		return m, scheduleTick()
	case tea.MouseWheelMsg:
		return m.handleMouseWheel(ev), nil
	case tea.KeyPressMsg:
		return m.handleKey(ev)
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

func (m *Model) handleMouseWheel(msg tea.MouseWheelMsg) *Model {
	if m.state.View != ViewManuscript || m.snap == nil || len(m.snap.Scenes) == 0 {
		return m
	}
	sIdx := clampIndex(m.state.SceneIdx, len(m.snap.Scenes))
	sv := m.snap.Scenes[sIdx]
	pal := newPalette(m.state.Width)
	_, headerLines := renderManuscriptHeader(pal, sv, m.state.Layers)
	drawerLines := countLines(renderManuscriptDrawers(pal, m.snap, m.state, sIdx))
	innerHeight := max(minInnerHeight, m.state.Height-outerChromeLines)
	m.viewport, _, _ = buildManuscriptViewport(pal, sv, m.state, m.state.Width, innerHeight, headerLines, drawerLines)
	m.viewport, _ = m.viewport.Update(msg)
	m.state.ScrollOffset = m.viewport.YOffset()
	return m
}

func (m *Model) handleKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	if m.searchInput.Focused() {
		return m.handleSearchKey(msg)
	}
	switch {
	case key.Matches(msg, m.keys.Quit):
		return m, tea.Quit
	case key.Matches(msg, m.keys.Help):
		m.state.ShowFullHelp = !m.state.ShowFullHelp
		return m, nil
	case key.Matches(msg, m.keys.ToggleFollow):
		m.state.Follow = !m.state.Follow
		m.state.StatusBanner = ""
		return m, nil
	case key.Matches(msg, m.keys.Reload):
		m.reloadSnapshot()
		m.state.StatusBanner = "reloaded"
		return m, nil
	case key.Matches(msg, m.keys.Search):
		m.state.View = ViewSearch
		m.searchInput.SetValue(m.state.SearchQuery)
		cmd := m.searchInput.Focus()
		m.syncSearchState()
		return m, cmd
	case key.Matches(msg, m.keys.Inspect):
		m.activateCurrentItem(msg.String() == "g")
	default:
		if !m.handleNavOrToggleKey(msg) {
			return m, nil
		}
	}
	m.keepManuscriptCursorVisible()
	m.broadcastFocus()
	return m, nil
}

func (m *Model) handleNavOrToggleKey(msg tea.KeyPressMsg) bool {
	switch {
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
	case key.Matches(msg, m.keys.ToggleEntity, m.keys.ToggleAttr, m.keys.ToggleComment, m.keys.ToggleLint):
		m.toggleLayerKey(msg)
	case key.Matches(msg, m.keys.Down, m.keys.Up, m.keys.PageDown, m.keys.PageUp,
		m.keys.Top, m.keys.Bottom, m.keys.NextScene, m.keys.PrevScene):
		m.moveCursorKey(msg)
	default:
		return false
	}
	return true
}

func (m *Model) handleSearchKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc":
		m.searchInput.Blur()
		m.syncSearchState()
		return m, nil
	case "enter":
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

func (m *Model) toggleLayerKey(msg tea.KeyPressMsg) {
	switch {
	case key.Matches(msg, m.keys.ToggleEntity):
		m.state.Layers = ToggleLayer(m.state.Layers, LayerEntities)
	case key.Matches(msg, m.keys.ToggleAttr):
		m.state.Layers = ToggleLayer(m.state.Layers, LayerAttribution)
	case key.Matches(msg, m.keys.ToggleComment):
		m.state.Layers = ToggleLayer(m.state.Layers, LayerComments)
	case key.Matches(msg, m.keys.ToggleLint):
		m.state.Layers = ToggleLayer(m.state.Layers, LayerLint)
		if HasLayer(m.state.Layers, LayerLint) {
			m.snap.EnsureLint(m.state.SceneIdx)
		}
	}
}

func (m *Model) moveCursorKey(msg tea.KeyPressMsg) {
	delta, sceneStep, jumpEdge := m.parseMovementKey(msg)

	switch m.state.View {
	case ViewManuscript:
		if sceneStep {
			m.stepScene(delta)
			return
		}
		if jumpEdge != 0 {
			m.jumpParaEdge(jumpEdge)
			return
		}
		m.stepPara(delta)
	case ViewBible:
		if len(m.snap.Notes) > 0 {
			if jumpEdge != 0 {
				m.state.NoteIdx = edgeIndex(jumpEdge, len(m.snap.Notes))
				return
			}
			m.state.NoteIdx = clampIndex(m.state.NoteIdx+delta, len(m.snap.Notes))
		}
	case ViewOutline:
		if len(m.snap.Scenes) > 0 {
			if jumpEdge != 0 {
				m.state.OutlineIdx = edgeIndex(jumpEdge, len(m.snap.Scenes))
			} else {
				m.state.OutlineIdx = clampIndex(m.state.OutlineIdx+delta, len(m.snap.Scenes))
			}
			m.state.SceneIdx = m.state.OutlineIdx
			m.state.ParaIdx = 0
			m.state.ScrollOffset = 0
		}
	case ViewSearch:
		hits := m.snap.SearchLocal(m.state.SearchQuery)
		if len(hits) > 0 {
			m.state.SearchIdx = clampIndex(m.state.SearchIdx+delta, len(hits))
		}
	case ViewStats:
	}
}

func (m *Model) parseMovementKey(msg tea.KeyPressMsg) (int, bool, int) {
	switch {
	case key.Matches(msg, m.keys.Up):
		return -1, false, 0
	case key.Matches(msg, m.keys.PageDown):
		return pageJumpCount, false, 0
	case key.Matches(msg, m.keys.PageUp):
		return -pageJumpCount, false, 0
	case key.Matches(msg, m.keys.Top):
		return 0, false, -1
	case key.Matches(msg, m.keys.Bottom):
		return 0, false, 1
	case key.Matches(msg, m.keys.PrevScene):
		return -1, true, 0
	case key.Matches(msg, m.keys.NextScene):
		return 1, true, 0
	default:
		return 1, false, 0
	}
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
		} else if h.Kind == "note" && h.NoteIdx >= 0 {
			m.state.NoteIdx = h.NoteIdx
			m.state.View = ViewBible
		}
	case ViewBible, ViewStats:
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
