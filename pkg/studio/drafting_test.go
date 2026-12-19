package studio

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"charm.land/bubbles/v2/textarea"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/darkliquid/novel/pkg/core"
	"github.com/darkliquid/novel/pkg/storage"
)

func initBlankDraftingModel(t *testing.T) (*storage.Project, *Model) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "blank-draft-novel")
	proj, err := storage.InitProject(dir, "Blank Novel", "Author", core.ProseFormatNEOHTML)
	if err != nil {
		t.Fatal(err)
	}
	snap, err := BuildDataSnapshot(proj, false)
	if err != nil {
		t.Fatal(err)
	}
	m := NewModel(snap, Options{
		View:   ViewManuscript,
		Width:  120,
		Height: 30,
	})
	return proj, m
}

func TestBlankSlateGuideContinuousDraftingAndLiveBreakIndicators(t *testing.T) {
	t.Parallel()

	t.Run("blank-slate guide on empty scene, zen mode, and empty project", func(t *testing.T) {
		t.Parallel()
		_, m := initBlankDraftingModel(t)

		frame := ansi.Strip(RenderFrame(m.snap, m.State()))
		for _, want := range []string{"Enter", "scene break", "chapter break", "Space n s", "Space n c", "Space n r"} {
			if !strings.Contains(frame, want) {
				t.Fatalf("empty scene frame missing %q:\n%s", want, frame)
			}
		}

		zenState := m.State()
		zenState.ZenMode = true
		zenFrame := ansi.Strip(RenderFrame(m.snap, zenState))
		for _, want := range []string{"Enter", "scene break", "chapter break", "Space n s", "Space n c", "Space n r"} {
			if !strings.Contains(zenFrame, want) {
				t.Fatalf("zen empty scene frame missing %q:\n%s", want, zenFrame)
			}
		}

		emptySnap := &DataSnapshot{Project: m.snap.Project}
		emptyProjFrame := ansi.Strip(RenderFrame(emptySnap, m.State()))
		for _, want := range []string{"Space n c", ":new-chapter"} {
			if !strings.Contains(emptyProjFrame, want) {
				t.Fatalf("empty project frame missing %q:\n%s", want, emptyProjFrame)
			}
		}
	})

	t.Run("A enters single-pane EditSceneDraft and clean Esc exits immediately", func(t *testing.T) {
		t.Parallel()
		_, m := initBlankDraftingModel(t)

		m.Update(tea.KeyPressMsg{Code: 'A', Text: "A"})
		st := m.State()
		if st.EditMode != EditSceneDraft || st.Mode != ModeInsert || st.SplitOpen {
			t.Fatalf("after A: EditMode=%v Mode=%v SplitOpen=%v, want EditSceneDraft/ModeInsert/false",
				st.EditMode, st.Mode, st.SplitOpen)
		}
		if st.DraftPaused || st.EditorDirty {
			t.Fatalf("after A: DraftPaused=%v EditorDirty=%v, want false/false", st.DraftPaused, st.EditorDirty)
		}
		cleanFooter := ansi.Strip(RenderFrame(m.snap, st))
		if !strings.Contains(cleanFooter, "Esc: Cancel") {
			t.Fatalf("expected clean EditSceneDraft footer to show 'Esc: Cancel':\n%s", cleanFooter)
		}

		m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
		st = m.State()
		if st.EditMode != EditNone || st.DraftPaused || st.Mode != ModeNormal {
			t.Fatalf("clean Esc in EditSceneDraft: EditMode=%v DraftPaused=%v Mode=%v, want EditNone/false/ModeNormal",
				st.EditMode, st.DraftPaused, st.Mode)
		}

		// :draft colon command and Space b d leader sequence also open single-pane EditSceneDraft.
		if !m.ExecuteJump(":draft") {
			t.Fatal("expected :draft colon command to succeed")
		}
		if m.State().EditMode != EditSceneDraft || m.State().SplitOpen {
			t.Fatalf("after :draft: EditMode=%v SplitOpen=%v, want EditSceneDraft/false",
				m.State().EditMode, m.State().SplitOpen)
		}
		m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})

		m.Update(tea.KeyPressMsg{Code: tea.KeySpace})
		m.Update(tea.KeyPressMsg{Code: 'b', Text: "b"})
		m.Update(tea.KeyPressMsg{Code: 'd', Text: "d"})
		if m.State().EditMode != EditSceneDraft || m.State().SplitOpen {
			t.Fatalf("after Space b d: EditMode=%v SplitOpen=%v, want EditSceneDraft/false",
				m.State().EditMode, m.State().SplitOpen)
		}
		m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	})

	t.Run("Enter on empty vs non-empty scene", func(t *testing.T) {
		t.Parallel()
		proj, m := initBlankDraftingModel(t)

		m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
		st := m.State()
		if st.EditMode != EditSceneDraft || st.Mode != ModeInsert || st.SplitOpen {
			t.Fatalf("Enter on empty scene: EditMode=%v Mode=%v SplitOpen=%v, want EditSceneDraft/ModeInsert/false",
				st.EditMode, st.Mode, st.SplitOpen)
		}
		m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})

		// 'o' and 'O' on empty scene also enter single-pane EditSceneDraft.
		for _, r := range []rune{'o', 'O'} {
			m.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
			if m.State().EditMode != EditSceneDraft || m.State().SplitOpen {
				t.Fatalf("%q on empty scene: EditMode=%v SplitOpen=%v, want EditSceneDraft/false",
					string(r), m.State().EditMode, m.State().SplitOpen)
			}
			m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
		}

		// Populate the scene with one paragraph and reload.
		chID := proj.Manifest.ChapterOrder[0]
		sc := makeTestScene(chID, 1, 1, "Opening", []string{"First real paragraph."})
		if _, err := proj.SaveChapter(chID, []core.Scene{sc}); err != nil {
			t.Fatal(err)
		}
		m.forceReloadSnapshot()

		m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
		st = m.State()
		if st.EditMode != EditParagraph || st.Mode != ModeInsert {
			t.Fatalf("Enter on non-empty scene: EditMode=%v Mode=%v, want EditParagraph/ModeInsert",
				st.EditMode, st.Mode)
		}
	})

	t.Run("live break summary and ghost dividers without overwriting cursor row", func(t *testing.T) {
		t.Parallel()
		_, m := initBlankDraftingModel(t)

		m.Update(tea.KeyPressMsg{Code: 'A', Text: "A"})
		m.editor.SetValue("Scene one.\n\n\nScene two.\n\n\n\nChapter two.")
		moveTextareaCursor(&m.editor, 7, 12)
		m.updateEditorLivePreview()

		st := m.State()
		if !strings.Contains(st.EditorBreakSummary, "+1 scene") ||
			!strings.Contains(st.EditorBreakSummary, "+1 chapter") {
			t.Fatalf("EditorBreakSummary = %q, want both '+1 scene' and '+1 chapter'", st.EditorBreakSummary)
		}

		frame := ansi.Strip(RenderFrame(m.snap, st))
		if !strings.Contains(frame, "── scene break ──") {
			t.Fatalf("rendered frame missing scene ghost divider:\n%s", frame)
		}
		if !strings.Contains(frame, "══ chapter break ══") {
			t.Fatalf("rendered frame missing chapter ghost divider:\n%s", frame)
		}
		if !strings.Contains(frame, "Esc: Pause") {
			t.Fatalf("expected dirty EditSceneDraft footer to show 'Esc: Pause':\n%s", frame)
		}

		// Resizing the terminal keeps live break ghost dividers intact.
		m.Update(tea.WindowSizeMsg{Width: 132, Height: 34})
		resizedFrame := ansi.Strip(RenderFrame(m.snap, m.State()))
		if !strings.Contains(resizedFrame, "── scene break ──") ||
			!strings.Contains(resizedFrame, "══ chapter break ══") {
			t.Fatalf("expected ghost dividers preserved after resize:\n%s", resizedFrame)
		}

		// Soft-wrapped paragraph above a scene break still places the ghost divider on the blank break row.
		longPara := strings.Repeat("word ", 24) + "end."
		m.editor.SetValue(longPara + "\n\n\nSecond scene after wrap.")
		moveTextareaCursor(&m.editor, 3, 5)
		m.updateEditorLivePreview()
		wrappedFrame := ansi.Strip(RenderFrame(m.snap, m.State()))
		if !strings.Contains(wrappedFrame, "── scene break ──") {
			t.Fatalf("expected ghost scene divider after soft-wrapped paragraph:\n%s", wrappedFrame)
		}

		// Cursor placed directly on the blank scene-break line (line 2): must NOT overwrite cursor row.
		m.editor.SetValue("Scene one.\n\n\nScene two.")
		moveTextareaCursor(&m.editor, 2, 0)
		m.updateEditorLivePreview()

		cursorFrame := ansi.Strip(RenderFrame(m.snap, m.State()))
		if strings.Contains(cursorFrame, "── scene break ──") {
			t.Fatalf("ghost divider must not overwrite the cursor row:\n%s", cursorFrame)
		}
	})

	t.Run("dirty Esc in EditSceneDraft pauses and A/Enter/i resumes", func(t *testing.T) {
		t.Parallel()
		_, m := initBlankDraftingModel(t)

		m.Update(tea.KeyPressMsg{Code: 'A', Text: "A"})
		m.editor.SetValue("Drafting unsaved prose.")
		m.updateEditorLivePreview()

		m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
		st := m.State()
		if !st.DraftPaused || !st.EditorDirty || st.Mode != ModeNormal || st.EditMode != EditSceneDraft {
			t.Fatalf(
				"dirty Esc: paused=%v dirty=%v mode=%v edit=%v, want true/true/ModeNormal/EditSceneDraft",
				st.DraftPaused, st.EditorDirty, st.Mode, st.EditMode,
			)
		}

		// Resume with 'A'.
		m.Update(tea.KeyPressMsg{Code: 'A', Text: "A"})
		st = m.State()
		if st.DraftPaused || st.Mode != ModeInsert || st.EditMode != EditSceneDraft || st.SplitOpen {
			t.Fatalf(
				"resume A: paused=%v mode=%v edit=%v split=%v, want false/ModeInsert/EditSceneDraft/false",
				st.DraftPaused, st.Mode, st.EditMode, st.SplitOpen,
			)
		}

		// Pause again and resume with Enter.
		m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
		m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
		st = m.State()
		if st.DraftPaused || st.Mode != ModeInsert || st.EditMode != EditSceneDraft {
			t.Fatalf("resume with Enter: DraftPaused=%v Mode=%v EditMode=%v, want false/ModeInsert/EditSceneDraft",
				st.DraftPaused, st.Mode, st.EditMode)
		}

		// Pause again and resume with 'i'.
		m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
		m.Update(tea.KeyPressMsg{Code: 'i', Text: "i"})
		st = m.State()
		if st.DraftPaused || st.Mode != ModeInsert || st.EditMode != EditSceneDraft {
			t.Fatalf("resume with i: DraftPaused=%v Mode=%v EditMode=%v, want false/ModeInsert/EditSceneDraft",
				st.DraftPaused, st.Mode, st.EditMode)
		}
	})

	t.Run("canonical actions and non-global collision guard", func(t *testing.T) {
		t.Parallel()
		specs := make(map[string]ActionSpec)
		for _, sp := range CanonicalActions() {
			specs[sp.ID] = sp
		}

		checks := []struct {
			id      string
			command string
			modal   []string
		}{
			{actionDraftScene, ":draft", []string{"A", "<leader> b d"}},
			{actionNewChapter, ":new-chapter", []string{"<leader> n c"}},
			{actionRenameChapter, ":rename", []string{"<leader> n r"}},
			{actionRenameScene, ":rename-scene", []string{"<leader> n t"}},
		}
		for _, tc := range checks {
			sp, ok := specs[tc.id]
			if !ok {
				t.Fatalf("missing canonical action %q", tc.id)
			}
			if sp.Command != tc.command {
				t.Fatalf("action %q Command = %q, want %q", tc.id, sp.Command, tc.command)
			}
			if !slices.Equal(sp.ModalDefault, tc.modal) {
				t.Fatalf("action %q ModalDefault = %v, want %v", tc.id, sp.ModalDefault, tc.modal)
			}
		}

		if !isModalNonGlobalAction(actionDraftScene) {
			t.Fatalf("expected isModalNonGlobalAction(%q) == true", actionDraftScene)
		}

		km := NewKeyMapWithPreset(KeymapPresetModal, nil)
		if act, ok := km.MatchLeaderSequence([]string{"space", "b", "d"}); !ok || act != actionDraftScene {
			t.Fatalf("space b d -> (%q, %v), want (%q, true)", act, ok, actionDraftScene)
		}
		if act, ok := km.MatchLeaderSequence([]string{"space", "n", "c"}); !ok || act != actionNewChapter {
			t.Fatalf("space n c -> (%q, %v), want (%q, true)", act, ok, actionNewChapter)
		}
		if act, ok := km.MatchLeaderSequence([]string{"space", "n", "r"}); !ok || act != actionRenameChapter {
			t.Fatalf("space n r -> (%q, %v), want (%q, true)", act, ok, actionRenameChapter)
		}
		if act, ok := km.MatchLeaderSequence([]string{"space", "n", "t"}); !ok || act != actionRenameScene {
			t.Fatalf("space n t -> (%q, %v), want (%q, true)", act, ok, actionRenameScene)
		}
	})
}

func TestTextareaVisualRowCountMatchesRealTextarea(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name  string
		line  string
		width int
	}{
		{"exact width word plus next", "abcdefghij next", 10},
		{"short word plus overflowing word", "ab cdefghijkl", 10},
		{"unbroken 20 chars", strings.Repeat("a", 20), 10},
		{"mixed CJK and ASCII", "你好世界abc", 10},
		{"exact width CJK", "你好世界好", 10},
		{"ASCII plus CJK near edge", "a你好世界", 10},
		{"empty line", "", 10},
		{"leading spaces and wrap", "   hello world here", 10},
	}

	pal := newPalette(80, core.StudioThemeConfig{})

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ed := textarea.New()
			ed.Prompt = ""
			ed.ShowLineNumbers = false
			ed.MaxHeight = 0
			ed.SetWidth(tc.width)
			ed.SetHeight(30)
			ed.SetValue(tc.line + "\nMARKER")

			viewLines := strings.Split(ansi.Strip(ed.View()), "\n")
			markerIdx := -1
			for i, vl := range viewLines {
				if strings.TrimSpace(vl) == "MARKER" {
					markerIdx = i
					break
				}
			}
			if markerIdx < 0 {
				t.Fatalf("MARKER not found in textarea.View(): %q", viewLines)
			}
			gotRows := textareaVisualRowCount(tc.line, tc.width)
			if gotRows != markerIdx {
				t.Fatalf("textareaVisualRowCount(%q, %d) = %d, real textarea put MARKER at row %d (view=%q)",
					tc.line, tc.width, gotRows, markerIdx, viewLines[:min(len(viewLines), markerIdx+2)])
			}

			// Verify break guides align exactly above Next scene. and Next ch. without clobbering prose.
			if tc.line == "" {
				return
			}
			raw := tc.line + "\n\n\nNext scene.\n\n\n\nNext ch."
			ed.SetValue(raw)
			moveTextareaCursor(&ed, 7, 4)
			summary := storage.InspectDraftBreaks(raw)
			rendered := ansi.Strip(renderEditorViewWithBreakGuides(
				pal, raw, ed.View(), ed.Width(), ed.ScrollYOffset(), ed.Line(), summary.Annotations,
			))
			rLines := strings.Split(rendered, "\n")

			sceneDivider := formatGhostBreakLabel(storage.DraftBreakAnnotation{Kind: storage.DraftBreakScene}, tc.width)
			chapDivider := formatGhostBreakLabel(
				storage.DraftBreakAnnotation{Kind: storage.DraftBreakChapter},
				tc.width,
			)
			if !strings.Contains(rendered, sceneDivider) {
				t.Fatalf("expected scene divider %q in rendered view:\n%s", sceneDivider, rendered)
			}
			if !strings.Contains(rendered, chapDivider) {
				t.Fatalf("expected chapter divider %q in rendered view:\n%s", chapDivider, rendered)
			}
			if !strings.Contains(rendered, "Next") {
				t.Fatalf("expected prose intact after ghost dividers:\n%s", rendered)
			}
			if gotRows+1 >= len(rLines) || strings.TrimSpace(rLines[gotRows+1]) != strings.TrimSpace(sceneDivider) {
				t.Fatalf("expected scene divider on visual row %d, got row=%q (all=%q)",
					gotRows+1, rLines[min(gotRows+1, len(rLines)-1)], rLines[:min(len(rLines), gotRows+4)])
			}
		})
	}
}

func TestScrolledBufferGhostBreakDividers(t *testing.T) {
	t.Parallel()
	_, m := initBlankDraftingModel(t)
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 22})
	m.Update(tea.KeyPressMsg{Code: 'A', Text: "A"})

	var filler []string
	for i := range 24 {
		filler = append(filler, "Filler prose line "+strings.Repeat("x", (i%5)+1)+".")
	}
	raw := strings.Join(filler, "\n") + "\n\n\nScrolled scene.\n\n\n\nScrolled chapter."
	m.editor.SetValue(raw)
	lastRow := strings.Count(raw, "\n")
	moveTextareaCursor(&m.editor, lastRow, 8)
	m.updateEditorLivePreview()

	if m.editor.ScrollYOffset() <= 0 {
		t.Fatalf("expected scrolled textarea (ScrollYOffset > 0), got %d", m.editor.ScrollYOffset())
	}
	frame := ansi.Strip(RenderFrame(m.snap, m.State()))
	for _, want := range []string{"── scene break ──", "══ chapter break ══", "Scrolled scene.", "Scrolled chapter."} {
		if !strings.Contains(frame, want) {
			t.Fatalf("scrolled frame missing %q (scrollY=%d):\n%s", want, m.editor.ScrollYOffset(), frame)
		}
	}
}

func TestGhostBreakLabelsHintsAndClassicBlankSlate(t *testing.T) {
	t.Parallel()

	titled := storage.DraftBreakAnnotation{Kind: storage.DraftBreakChapter, Title: "Dawn"}
	if got := formatGhostBreakLabel(titled, 40); got != "══ chapter break: Dawn ══" {
		t.Fatalf("titled chapter label = %q, want %q", got, "══ chapter break: Dawn ══")
	}
	if got := formatGhostBreakLabel(titled, 20); got != "══ chapter break ══" {
		t.Fatalf("fallback chapter label at width 20 = %q, want %q", got, "══ chapter break ══")
	}
	if got := formatGhostBreakLabel(titled, 8); ansi.StringWidth(got) > 8 || got == "" {
		t.Fatalf("narrow chapter label at width 8 = %q (w=%d), want non-empty <= 8", got, ansi.StringWidth(got))
	}

	_, m := initBlankDraftingModel(t)
	m.Update(tea.KeyPressMsg{Code: 'A', Text: "A"})

	// 80-col editor card hint must not clip break legend.
	st80 := m.State()
	st80.ColumnWidth = ColWidth80
	st80.Width = 100
	card80 := ansi.Strip(renderEditorCard(newPalette(100, st80.Theme), st80, ColWidth80, 14))
	for _, want := range []string{"1 blank: ¶", "2 blanks/***: scene", "3+ blanks/# Title: ch"} {
		if !strings.Contains(card80, want) {
			t.Fatalf("80-col editor card hint clipped %q:\n%s", want, card80)
		}
	}

	// 120-col editor card hint shows full markdown & break legend without clipping.
	st120 := m.State()
	st120.ColumnWidth = ColWidth120
	st120.Width = 130
	card120 := ansi.Strip(renderEditorCard(newPalette(130, st120.Theme), st120, ColWidth120, 14))
	for _, want := range []string{"**bold**", "1 blank: ¶", "2 blanks/***: scene", "3+ blanks/# Title: chapter"} {
		if !strings.Contains(card120, want) {
			t.Fatalf("120-col editor card hint clipped %q:\n%s", want, card120)
		}
	}

	// Classic preset blank-slate guide adapts key labels away from modal Space leader.
	classicState := m.State()
	classicState.EditMode = EditNone
	classicState.KeymapPreset = KeymapPresetClassic
	classicGuide := ansi.Strip(renderBlankSlateGuide(
		newPalette(100, classicState.Theme), m.snap.Scenes[0], classicState, ColWidth80,
	))
	for _, want := range []string{"E / o / A", ":new-scene", ":new-chapter", ":rename"} {
		if !strings.Contains(classicGuide, want) {
			t.Fatalf("classic blank-slate guide missing %q:\n%s", want, classicGuide)
		}
	}
	if strings.Contains(classicGuide, "Space n c") {
		t.Fatalf("classic blank-slate guide should not show modal Space leader:\n%s", classicGuide)
	}
}

func TestBeginSceneDraftGuardsAndSplitHandoff(t *testing.T) {
	t.Parallel()
	proj, m := initBlankDraftingModel(t)
	if _, err := proj.CreateChapter("Chapter Two", ""); err != nil {
		t.Fatal(err)
	}
	m.forceReloadSnapshot()
	if len(m.snap.Scenes) < 2 {
		t.Fatalf("expected >= 2 scenes, got %d", len(m.snap.Scenes))
	}

	// 1. Dirty paused EditSceneDraft on scene 0 blocks starting draft on scene 1.
	m.Update(tea.KeyPressMsg{Code: 'A', Text: "A"})
	m.editor.SetValue("Unsaved draft on scene 0.")
	m.updateEditorLivePreview()
	m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	origSceneID := m.draftSceneID

	m.state.SceneIdx = 1
	m.beginSceneDraft()
	st := m.State()
	if st.StatusBanner != pausedDraftClobberGuardBanner || !st.DraftPaused ||
		st.EditMode != EditSceneDraft || m.draftSceneID != origSceneID {
		t.Fatalf("cross-scene clobber guard failed: banner=%q paused=%v edit=%v draftID=%q want=%q",
			st.StatusBanner, st.DraftPaused, st.EditMode, m.draftSceneID, origSceneID)
	}

	// Discard paused draft and test split-open handoff from PaneLeft.
	m.discardSceneRewrite()
	m.state.SceneIdx = 0
	m.openSplitPane()
	m.state.FocusPane = PaneLeft
	m.state.RefResolved = ResolvedBaseline{}

	m.beginSceneDraft()
	st = m.State()
	if !st.SplitOpen || st.FocusPane != PaneRight || st.EditMode != EditSceneDraft || st.Mode != ModeInsert {
		t.Fatalf(
			"split-open beginSceneDraft: split=%v focus=%v edit=%v mode=%v",
			st.SplitOpen, st.FocusPane, st.EditMode, st.Mode,
		)
	}
	if st.RefResolved.Label == "" {
		t.Fatalf("expected split-open beginSceneDraft to refresh RefResolved baseline, got %+v", st.RefResolved)
	}
}
