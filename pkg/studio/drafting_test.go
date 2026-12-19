package studio

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"charm.land/bubbles/v2/textarea"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/darkliquid/novel/pkg/attribution"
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

func TestInlineSceneAndChapterSplittingOnSave(t *testing.T) {
	t.Parallel()
	proj, m := initBlankDraftingModel(t)

	// 1. Draft across chapter rename, scene break (with ## title), and chapter break (# title), then Ctrl+S.
	m.Update(tea.KeyPressMsg{Code: 'A', Text: "A"})
	m.editor.SetValue(
		"# Opening Gambit\n\nPara one.\n\n\n## The Pier\n\nPara two.\n\n\n\n# Chapter Two\n\nNext chapter prose.",
	)
	m.updateEditorLivePreview()
	m.Update(tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl})

	st := m.State()
	if st.Mode != ModeNormal || st.EditMode != EditNone {
		t.Fatalf("after Ctrl+S: Mode=%v EditMode=%v, want ModeNormal/EditNone (banner=%q)",
			st.Mode, st.EditMode, st.StatusBanner)
	}
	if !strings.Contains(st.StatusBanner, "+1 scene") || !strings.Contains(st.StatusBanner, "+1 chapter") {
		t.Fatalf("expected split summary banner with '+1 scene' and '+1 chapter', got %q", st.StatusBanner)
	}

	reopened, err := storage.OpenProject(proj.Root)
	if err != nil {
		t.Fatal(err)
	}
	chapters, err := reopened.LoadAllChapters()
	if err != nil {
		t.Fatal(err)
	}
	if len(chapters) != 2 {
		t.Fatalf("expected 2 chapters on disk, got %d", len(chapters))
	}
	if chapters[0].Title != "Opening Gambit" {
		t.Fatalf("Ch 1 title = %q, want %q", chapters[0].Title, "Opening Gambit")
	}
	if len(chapters[0].Scenes) != 2 {
		t.Fatalf("Ch 1 scene count = %d, want 2", len(chapters[0].Scenes))
	}
	if chapters[0].Scenes[0].PlainText != "Para one." {
		t.Fatalf("Ch 1.1 plain = %q, want %q", chapters[0].Scenes[0].PlainText, "Para one.")
	}
	if chapters[0].Scenes[1].Title != "The Pier" || chapters[0].Scenes[1].PlainText != "Para two." {
		t.Fatalf("Ch 1.2 = (title=%q plain=%q), want ('The Pier', 'Para two.')",
			chapters[0].Scenes[1].Title, chapters[0].Scenes[1].PlainText)
	}
	if chapters[1].Title != "Chapter Two" || len(chapters[1].Scenes) != 1 ||
		chapters[1].Scenes[0].PlainText != "Next chapter prose." {
		t.Fatalf("Ch 2 = (title=%q scenes=%d plain=%q), want ('Chapter Two', 1, 'Next chapter prose.')",
			chapters[1].Title, len(chapters[1].Scenes), chapters[1].Scenes[0].PlainText)
	}

	// Studio should focus the last created scene (Ch 2.1).
	focused := m.snap.Scenes[m.State().SceneIdx]
	if focused.ChapterNum != 2 || focused.Scene.SceneInChap != 1 {
		t.Fatalf("focused scene = %d.%d, want 2.1", focused.ChapterNum, focused.Scene.SceneInChap)
	}

	// Verify 2D human attribution recorded for newly created/split scenes.
	attrIdx, err := attribution.LoadIndex(reopened)
	if err != nil {
		t.Fatalf("attribution.LoadIndex: %v", err)
	}
	if len(attrIdx.BySentence) < 3 {
		t.Fatalf("expected >= 3 human attribution entries across split scenes, got %d", len(attrIdx.BySentence))
	}
	for _, entry := range attrIdx.BySentence {
		if entry.Mode != attribution.ModeHuman || entry.Actor != "studio" {
			t.Fatalf("expected ModeHuman/studio attribution entry, got %+v", entry)
		}
	}

	// 2. Mid-scene split from EditParagraph moves trailing paragraphs into the new scene and shifts sheets cleanly.
	if !m.ExecuteJump("1.1") {
		t.Fatal("failed to jump to 1.1")
	}
	m.Update(tea.KeyPressMsg{Code: 'o', Text: "o"})
	m.editor.SetValue("Trailing para in scene 1.")
	m.updateEditorLivePreview()
	m.Update(tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl})

	m.state.ParaIdx = 0
	m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if m.State().EditMode != EditParagraph {
		t.Fatalf("expected EditParagraph on Ch 1.1 ¶1, got %v", m.State().EditMode)
	}
	m.editor.SetValue("Para one part A.\n\n***\n\nPara one part B.")
	m.updateEditorLivePreview()
	m.Update(tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl})

	reopened, err = storage.OpenProject(proj.Root)
	if err != nil {
		t.Fatal(err)
	}
	chapters, err = reopened.LoadAllChapters()
	if err != nil {
		t.Fatal(err)
	}
	if len(chapters[0].Scenes) != 3 {
		t.Fatalf("Ch 1 scene count after mid-scene split = %d, want 3", len(chapters[0].Scenes))
	}
	if chapters[0].Scenes[0].PlainText != "Para one part A." {
		t.Fatalf("Ch 1.1 plain = %q, want %q", chapters[0].Scenes[0].PlainText, "Para one part A.")
	}
	if len(chapters[0].Scenes[1].Paragraphs) != 2 ||
		chapters[0].Scenes[1].Paragraphs[0].PlainText != "Para one part B." ||
		chapters[0].Scenes[1].Paragraphs[1].PlainText != "Trailing para in scene 1." {
		t.Fatalf("Ch 1.2 paragraphs = %+v, want ['Para one part B.', 'Trailing para in scene 1.']",
			chapters[0].Scenes[1].Paragraphs)
	}
	if chapters[0].Scenes[2].Title != "The Pier" || chapters[0].Scenes[2].PlainText != "Para two." {
		t.Fatalf("Ch 1.3 = (title=%q plain=%q), want ('The Pier', 'Para two.')",
			chapters[0].Scenes[2].Title, chapters[0].Scenes[2].PlainText)
	}

	// 3. Mid-chapter split with trailing scenes migrates trailing scenes and SceneSheet titles onto the new chapter.
	if !m.ExecuteJump("1.1") {
		t.Fatal("failed to jump to 1.1")
	}
	m.Update(tea.KeyPressMsg{Code: 'A', Text: "A"})
	m.editor.SetValue("Para one part A.\n\n\n\n# Mid Chapter\n\nMid prose.")
	m.updateEditorLivePreview()
	m.Update(tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl})

	reopened, err = storage.OpenProject(proj.Root)
	if err != nil {
		t.Fatal(err)
	}
	chapters, err = reopened.LoadAllChapters()
	if err != nil {
		t.Fatal(err)
	}
	if len(chapters) != 3 {
		t.Fatalf("chapter count after mid-chapter split = %d, want 3", len(chapters))
	}
	if len(chapters[0].Scenes) != 1 || chapters[0].Scenes[0].PlainText != "Para one part A." {
		t.Fatalf("Ch 1 after mid-chapter split = %+v, want 1 scene 'Para one part A.'", chapters[0].Scenes)
	}
	if chapters[1].Title != "Mid Chapter" || len(chapters[1].Scenes) != 3 {
		t.Fatalf("Ch 2 after mid-chapter split: title=%q scenes=%d, want ('Mid Chapter', 3)",
			chapters[1].Title, len(chapters[1].Scenes))
	}
	if chapters[1].Scenes[0].PlainText != "Mid prose." {
		t.Fatalf("Ch 2.1 plain = %q, want %q", chapters[1].Scenes[0].PlainText, "Mid prose.")
	}
	if chapters[1].Scenes[1].PlainText != "Para one part B.\n\nTrailing para in scene 1." {
		t.Fatalf("Ch 2.2 plain = %q, want migrated split scene", chapters[1].Scenes[1].PlainText)
	}
	if chapters[1].Scenes[2].Title != "The Pier" || chapters[1].Scenes[2].PlainText != "Para two." {
		t.Fatalf("Ch 2.3 = (title=%q plain=%q), want migrated ('The Pier', 'Para two.')",
			chapters[1].Scenes[2].Title, chapters[1].Scenes[2].PlainText)
	}
	focused = m.snap.Scenes[m.State().SceneIdx]
	if focused.ChapterNum != 2 || focused.Scene.SceneInChap != 1 {
		t.Fatalf("focused scene after mid-chapter split = %d.%d, want 2.1 (last newly written scene)",
			focused.ChapterNum, focused.Scene.SceneInChap)
	}

	// 4. EditParagraph with empty buffer deletes the active paragraph as before.
	if !m.ExecuteJump("2.2") {
		t.Fatal("failed to jump to 2.2")
	}
	m.state.ParaIdx = 0
	m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m.editor.SetValue("")
	m.updateEditorLivePreview()
	m.Update(tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl})
	reopened, err = storage.OpenProject(proj.Root)
	if err != nil {
		t.Fatal(err)
	}
	chapters, err = reopened.LoadAllChapters()
	if err != nil {
		t.Fatal(err)
	}
	if len(chapters[1].Scenes[1].Paragraphs) != 1 ||
		chapters[1].Scenes[1].Paragraphs[0].PlainText != "Trailing para in scene 1." {
		t.Fatalf("empty EditParagraph did not delete ¶1: got %+v", chapters[1].Scenes[1].Paragraphs)
	}

	// 5. Full-scene modes reject empty buffers with emptyCleanSaveBanner / emptySceneProseBanner.
	m.Update(tea.KeyPressMsg{Code: 'A', Text: "A"})
	m.editor.SetValue("   ")
	m.Update(tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl})
	if m.State().EditMode != EditSceneDraft || m.State().StatusBanner != emptySceneProseBanner {
		t.Fatalf("empty EditSceneDraft: edit=%v banner=%q, want EditSceneDraft/%q",
			m.State().EditMode, m.State().StatusBanner, emptySceneProseBanner)
	}
	m.discardSceneRewrite()

	m.beginSceneRewrite(false)
	m.editor.SetValue("")
	m.Update(tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl})
	if m.State().EditMode != EditScene || m.State().StatusBanner != emptySceneProseBanner {
		t.Fatalf("empty EditScene: edit=%v banner=%q, want EditScene/%q",
			m.State().EditMode, m.State().StatusBanner, emptySceneProseBanner)
	}
	m.discardSceneRewrite()

	m.beginSceneRewrite(true)
	m.editor.SetValue("")
	m.Update(tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl})
	if m.State().EditMode != EditSceneClean || m.State().StatusBanner != emptyCleanSaveBanner {
		t.Fatalf("empty EditSceneClean: edit=%v banner=%q, want EditSceneClean/%q",
			m.State().EditMode, m.State().StatusBanner, emptyCleanSaveBanner)
	}
	m.discardSceneRewrite()
}

func TestInPlaceNewSceneNewChapterAndRenamePrompts(t *testing.T) {
	t.Parallel()
	proj, m := initBlankDraftingModel(t)

	// 1. PromptNewScene + empty Enter creates persistent untitled scene 1.2 after 1.1, enters single-pane EditSceneDraft.
	m.beginPrompt(PromptNewScene)
	if m.State().PromptMode != PromptNewScene {
		t.Fatalf("PromptMode = %v, want PromptNewScene", m.State().PromptMode)
	}
	m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	st := m.State()
	if st.EditMode != EditSceneDraft || st.Mode != ModeInsert || st.SplitOpen || st.SceneIdx != 1 {
		t.Fatalf(
			"after empty PromptNewScene: edit=%v mode=%v split=%v sceneIdx=%d, want EditSceneDraft/ModeInsert/false/1",
			st.EditMode, st.Mode, st.SplitOpen, st.SceneIdx,
		)
	}
	// Clean Esc exits immediately.
	m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	if m.State().EditMode != EditNone || m.State().Mode != ModeNormal {
		t.Fatalf("clean Esc after PromptNewScene: edit=%v mode=%v", m.State().EditMode, m.State().Mode)
	}

	// 2. PromptNewChapter + empty Enter creates "Chapter 2" after Chapter 1, focuses 2.1, enters EditSceneDraft.
	m.beginPrompt(PromptNewChapter)
	if m.State().PromptMode != PromptNewChapter {
		t.Fatalf("PromptMode = %v, want PromptNewChapter", m.State().PromptMode)
	}
	m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	st = m.State()
	if st.EditMode != EditSceneDraft || st.Mode != ModeInsert || st.SplitOpen {
		t.Fatalf("after empty PromptNewChapter: edit=%v mode=%v split=%v", st.EditMode, st.Mode, st.SplitOpen)
	}
	focused := m.snap.Scenes[st.SceneIdx]
	if focused.ChapterNum != 2 || focused.Scene.SceneInChap != 1 || focused.ChapterTitle != "Chapter 2" {
		t.Fatalf("focused after PromptNewChapter = (%d.%d %q), want (2.1 'Chapter 2')",
			focused.ChapterNum, focused.Scene.SceneInChap, focused.ChapterTitle)
	}
	m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})

	// 3. Creating a chapter while on Chapter 1 (when Chapter 2 already exists) inserts BETWEEN Ch 1 and Ch 2.
	if !m.ExecuteJump("1.1") {
		t.Fatal("failed to jump to 1.1")
	}
	if !m.ExecuteJump(":new-chapter Interlude") {
		t.Fatal("expected :new-chapter Interlude to succeed")
	}
	if m.State().EditMode != EditSceneDraft || m.State().Mode != ModeInsert {
		t.Fatalf("after :new-chapter Interlude: edit=%v mode=%v", m.State().EditMode, m.State().Mode)
	}
	m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})

	reopened, err := storage.OpenProject(proj.Root)
	if err != nil {
		t.Fatal(err)
	}
	chapters, err := reopened.LoadAllChapters()
	if err != nil {
		t.Fatal(err)
	}
	if len(chapters) != 3 || chapters[1].Title != "Interlude" || chapters[2].Title != "Chapter 2" {
		t.Fatalf("expected Interlude inserted between Ch 1 and Ch 2, got titles [%q, %q, %q]",
			chapters[0].Title, chapters[1].Title, chapters[2].Title)
	}

	// 4. Inline colon commands: :rename, :rename-chapter, :rename-scene, :new-scene, :new-chapter.
	if !m.ExecuteJump(":rename Act Two") {
		t.Fatal("expected :rename Act Two to succeed")
	}
	if !m.ExecuteJump(":rename-chapter Act Two Revised") {
		t.Fatal("expected :rename-chapter Act Two Revised to succeed")
	}
	if !m.ExecuteJump(":rename-scene The Crossing") {
		t.Fatal("expected :rename-scene The Crossing to succeed")
	}
	reopened, err = storage.OpenProject(proj.Root)
	if err != nil {
		t.Fatal(err)
	}
	chapters, err = reopened.LoadAllChapters()
	if err != nil {
		t.Fatal(err)
	}
	if chapters[1].Title != "Act Two Revised" || chapters[1].Scenes[0].Title != "The Crossing" {
		t.Fatalf("after inline renames: ch=%q sc=%q, want ('Act Two Revised', 'The Crossing')",
			chapters[1].Title, chapters[1].Scenes[0].Title)
	}

	if !m.ExecuteJump(":new-scene Harbour Walk") {
		t.Fatal("expected :new-scene Harbour Walk to succeed")
	}
	if m.State().EditMode != EditSceneDraft || m.snap.Scenes[m.State().SceneIdx].Scene.Title != "Harbour Walk" {
		t.Fatalf("after :new-scene Harbour Walk: edit=%v title=%q",
			m.State().EditMode, m.snap.Scenes[m.State().SceneIdx].Scene.Title)
	}
	m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})

	if !m.ExecuteJump(":new-chapter Dawn") {
		t.Fatal("expected :new-chapter Dawn to succeed")
	}
	if m.State().EditMode != EditSceneDraft || m.snap.Scenes[m.State().SceneIdx].ChapterTitle != "Dawn" {
		t.Fatalf("after :new-chapter Dawn: edit=%v chTitle=%q",
			m.State().EditMode, m.snap.Scenes[m.State().SceneIdx].ChapterTitle)
	}
	m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})

	// 5. PromptRenameChapter pre-fills current chapter title and empty Enter cancels without error.
	m.beginPrompt(PromptRenameChapter)
	if m.promptInput.Value() != "Dawn" {
		t.Fatalf("PromptRenameChapter prefill = %q, want %q", m.promptInput.Value(), "Dawn")
	}
	m.promptInput.SetValue("")
	m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if m.snap.Scenes[m.State().SceneIdx].ChapterTitle != "Dawn" {
		t.Fatalf("empty PromptRenameChapter should cancel without changing title, got %q",
			m.snap.Scenes[m.State().SceneIdx].ChapterTitle)
	}

	// 6. PromptRenameScene pre-fills current scene title and empty Enter clears the scene title.
	if !m.ExecuteJump("2.1") {
		t.Fatal("failed to jump to 2.1")
	}
	m.beginPrompt(PromptRenameScene)
	if m.promptInput.Value() != "The Crossing" {
		t.Fatalf("PromptRenameScene prefill = %q, want %q", m.promptInput.Value(), "The Crossing")
	}
	m.promptInput.SetValue("")
	m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if m.snap.Scenes[m.State().SceneIdx].Scene.Title != "" {
		t.Fatalf("empty PromptRenameScene should clear scene title, got %q",
			m.snap.Scenes[m.State().SceneIdx].Scene.Title)
	}

	// 7. Dirty paused draft guard blocks new-scene / new-chapter / rename without discarding prose.
	m.Update(tea.KeyPressMsg{Code: 'A', Text: "A"})
	m.editor.SetValue("Unsaved prose in paused draft.")
	m.updateEditorLivePreview()
	m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	if !m.State().DraftPaused || !m.State().EditorDirty {
		t.Fatal("expected dirty paused EditSceneDraft")
	}

	m.beginPrompt(PromptNewScene)
	if m.State().PromptMode != PromptNone || m.State().StatusBanner != pausedDraftFormGuardBanner {
		t.Fatalf("dirty paused draft guard failed on beginPrompt(PromptNewScene): mode=%v banner=%q",
			m.State().PromptMode, m.State().StatusBanner)
	}
	m.submitNewScene("Blocked Scene")
	if m.State().StatusBanner != pausedDraftFormGuardBanner || m.editor.Value() != "Unsaved prose in paused draft." {
		t.Fatalf("dirty paused draft guard failed on submitNewScene: banner=%q val=%q",
			m.State().StatusBanner, m.editor.Value())
	}
	m.submitNewChapter("Blocked Chapter")
	if m.State().StatusBanner != pausedDraftFormGuardBanner || m.editor.Value() != "Unsaved prose in paused draft." {
		t.Fatalf("dirty paused draft guard failed on submitNewChapter: banner=%q val=%q",
			m.State().StatusBanner, m.editor.Value())
	}
	m.ExecuteJump(":rename Blocked Rename")
	if m.State().StatusBanner != pausedDraftFormGuardBanner || m.editor.Value() != "Unsaved prose in paused draft." {
		t.Fatalf("dirty paused draft guard failed on :rename: banner=%q val=%q",
			m.State().StatusBanner, m.editor.Value())
	}
	m.discardSceneRewrite()

	// Verify interactive jump-bar ':' submission of ':new-scene ...' returns focus cmd and enters EditSceneDraft.
	m.Update(tea.KeyPressMsg{Code: ':', Text: ":"})
	m.jumpInput.SetValue("new-scene Quay Lights")
	_, jumpCmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if jumpCmd == nil || m.State().EditMode != EditSceneDraft || m.State().Mode != ModeInsert ||
		m.snap.Scenes[m.State().SceneIdx].Scene.Title != "Quay Lights" {
		t.Fatalf("jump bar :new-scene failed: cmdNil=%v edit=%v mode=%v title=%q",
			jumpCmd == nil, m.State().EditMode, m.State().Mode, m.snap.Scenes[m.State().SceneIdx].Scene.Title)
	}
	m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})

	// 8. Space n c / :new-chapter works even on a 0-scene empty project.
	zeroProj, zeroModel := initBlankDraftingModel(t)
	zeroProj.Manifest.ChapterOrder = nil
	zeroProj.Manifest.ChapterTitles = map[string]string{}
	if err := zeroProj.SaveManifest(); err != nil {
		t.Fatal(err)
	}
	zeroModel.forceReloadSnapshot()
	if len(zeroModel.snap.Scenes) != 0 {
		t.Fatalf("expected 0 scenes on empty project, got %d", len(zeroModel.snap.Scenes))
	}
	zeroModel.Update(tea.KeyPressMsg{Code: tea.KeySpace})
	zeroModel.Update(tea.KeyPressMsg{Code: 'n', Text: "n"})
	zeroModel.Update(tea.KeyPressMsg{Code: 'c', Text: "c"})
	if zeroModel.State().PromptMode != PromptNewChapter {
		t.Fatalf("Space n c on 0-scene project: PromptMode=%v, want PromptNewChapter", zeroModel.State().PromptMode)
	}
	zeroModel.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if zeroModel.State().EditMode != EditSceneDraft || len(zeroModel.snap.Scenes) != 1 ||
		zeroModel.snap.Scenes[0].ChapterTitle != "Chapter 1" {
		t.Fatalf("0-scene project after Space n c + Enter: edit=%v scenes=%d",
			zeroModel.State().EditMode, len(zeroModel.snap.Scenes))
	}
}

func TestDraftingSplitsPreserveAttributionInsertModesAndOutlineTargeting(t *testing.T) {
	t.Parallel()

	t.Run("splitting AI prose across scene and chapter breaks preserves ModeAI", func(t *testing.T) {
		t.Parallel()
		proj, m := initBlankDraftingModel(t)
		chID := proj.Manifest.ChapterOrder[0]
		s1 := "Rain hammered the iron roof of the depot."
		s2 := "Clara counted every lantern along the pier."
		s3 := "A foghorn groaned across the dark harbor."
		sc := makeTestScene(chID, 1, 1, "", []string{s1, s2, s3})
		if _, err := proj.SaveChapter(chID, []core.Scene{sc}); err != nil {
			t.Fatal(err)
		}
		if _, err := attribution.RecordDiff(
			proj, sc.ID, "", sc.PlainText, "Author", "claude", attribution.ModeAI,
		); err != nil {
			t.Fatal(err)
		}
		m.forceReloadSnapshot()

		// Split existing AI prose across a scene break and chapter break, adding one new human sentence.
		humanSentence := "She tightened her coat against the gale."
		m.Update(tea.KeyPressMsg{Code: 'A', Text: "A"})
		m.editor.SetValue(
			s1 + "\n\n\n" + s2 + "\n\n" + humanSentence + "\n\n\n\n# Harbor Dawn\n\n" + s3,
		)
		m.updateEditorLivePreview()
		m.Update(tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl})

		reopened, err := storage.OpenProject(proj.Root)
		if err != nil {
			t.Fatal(err)
		}
		idx, err := attribution.LoadIndex(reopened)
		if err != nil {
			t.Fatal(err)
		}
		for _, aiSentence := range []string{s1, s2, s3} {
			ent, ok := idx.BySentence[attribution.SentenceDigest(aiSentence)]
			if !ok || ent.Mode != attribution.ModeAI {
				t.Fatalf("expected %q to preserve ModeAI across split, got (ok=%v, entry=%+v)",
					aiSentence, ok, ent)
			}
		}
		hEnt, ok := idx.BySentence[attribution.SentenceDigest(humanSentence)]
		if !ok || hEnt.Mode != attribution.ModeHuman {
			t.Fatalf("expected newly added %q to record ModeHuman, got (ok=%v, entry=%+v)",
				humanSentence, ok, hEnt)
		}
	})

	t.Run("EditInsertBelow and EditInsertAbove splits preserve head and tail paragraphs", func(t *testing.T) {
		t.Parallel()
		proj, m := initBlankDraftingModel(t)
		chID := proj.Manifest.ChapterOrder[0]
		sc := makeTestScene(chID, 1, 1, "", []string{"Head para.", "Tail para."})
		if _, err := proj.SaveChapter(chID, []core.Scene{sc}); err != nil {
			t.Fatal(err)
		}
		m.forceReloadSnapshot()

		// EditInsertBelow ('o') on ¶1 splits with head=[Head para.] and tail=[Tail para.].
		m.state.ParaIdx = 0
		m.Update(tea.KeyPressMsg{Code: 'o', Text: "o"})
		if m.State().EditMode != EditInsertBelow {
			t.Fatalf("expected EditInsertBelow, got %v", m.State().EditMode)
		}
		m.editor.SetValue("Below A.\n\n***\n\nBelow B.")
		m.updateEditorLivePreview()
		m.Update(tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl})

		reopened, err := storage.OpenProject(proj.Root)
		if err != nil {
			t.Fatal(err)
		}
		chapters, err := reopened.LoadAllChapters()
		if err != nil {
			t.Fatal(err)
		}
		if len(chapters[0].Scenes) != 2 {
			t.Fatalf("expected 2 scenes after EditInsertBelow split, got %d", len(chapters[0].Scenes))
		}
		if chapters[0].Scenes[0].PlainText != "Head para.\n\nBelow A." ||
			chapters[0].Scenes[1].PlainText != "Below B.\n\nTail para." {
			t.Fatalf("EditInsertBelow split = (%q | %q)",
				chapters[0].Scenes[0].PlainText, chapters[0].Scenes[1].PlainText)
		}

		// EditInsertAbove ('O') on scene 1.2 ¶2 splits with head=[Below B.] and tail=[Tail para.].
		m.state.ParaIdx = 1
		m.Update(tea.KeyPressMsg{Code: 'O', Text: "O"})
		if m.State().EditMode != EditInsertAbove {
			t.Fatalf("expected EditInsertAbove, got %v", m.State().EditMode)
		}
		m.editor.SetValue("Above A.\n\n***\n\nAbove B.")
		m.updateEditorLivePreview()
		m.Update(tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl})

		reopened, err = storage.OpenProject(proj.Root)
		if err != nil {
			t.Fatal(err)
		}
		chapters, err = reopened.LoadAllChapters()
		if err != nil {
			t.Fatal(err)
		}
		if len(chapters[0].Scenes) != 3 {
			t.Fatalf("expected 3 scenes after EditInsertAbove split, got %d", len(chapters[0].Scenes))
		}
		if chapters[0].Scenes[1].PlainText != "Below B.\n\nAbove A." ||
			chapters[0].Scenes[2].PlainText != "Above B.\n\nTail para." {
			t.Fatalf("EditInsertAbove split = (%q | %q)",
				chapters[0].Scenes[1].PlainText, chapters[0].Scenes[2].PlainText)
		}
	})

	t.Run("3-chapter split migrates sparse SceneSheet metadata onto final new chapter", func(t *testing.T) {
		t.Parallel()
		proj, m := initBlankDraftingModel(t)
		ch1 := proj.Manifest.ChapterOrder[0]
		if _, err := proj.SaveChapter(ch1, []core.Scene{
			makeTestScene(ch1, 1, 1, "", []string{"Scene 1 prose."}),
			makeTestScene(ch1, 1, 2, "", []string{"Scene 2 untitled trailing."}),
			makeTestScene(ch1, 1, 3, "Sparse Sheet Scene", []string{"Scene 3 trailing prose."}),
		}); err != nil {
			t.Fatal(err)
		}
		// Sparse SceneSheets: only Scene 3 has a sheet, with rich non-title metadata.
		if err := proj.SaveSceneSheets(ch1, []core.SceneSheet{
			{
				ID:          ch1 + "#s3",
				ChapterID:   ch1,
				SceneInChap: 3,
				Title:       "Sparse Sheet Scene",
				POV:         "Inspector Vance",
				Synopsis:    "Uncovers the brass ledger under the dock.",
			},
		}); err != nil {
			t.Fatal(err)
		}
		m.forceReloadSnapshot()

		m.Update(tea.KeyPressMsg{Code: 'A', Text: "A"})
		m.editor.SetValue(
			"Scene 1 revised.\n\n\n\n# Chapter Two\n\nCh 2 prose.\n\n\n\n# Chapter Three\n\nCh 3 prose.",
		)
		m.updateEditorLivePreview()
		m.Update(tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl})

		reopened, err := storage.OpenProject(proj.Root)
		if err != nil {
			t.Fatal(err)
		}
		chapters, err := reopened.LoadAllChapters()
		if err != nil {
			t.Fatal(err)
		}
		if len(chapters) != 3 {
			t.Fatalf("expected 3 chapters after 3-way split, got %d", len(chapters))
		}
		if len(chapters[0].Scenes) != 1 || len(chapters[1].Scenes) != 1 || len(chapters[2].Scenes) != 3 {
			t.Fatalf("unexpected scene counts across 3 chapters: [%d, %d, %d], want [1, 1, 3]",
				len(chapters[0].Scenes), len(chapters[1].Scenes), len(chapters[2].Scenes))
		}
		// Sparse sheet for original Scene 3 (relOffset=1) must land at Chapter 3, Scene 3 with POV & Synopsis intact.
		ch3Sheets, err := reopened.LoadSceneSheets(chapters[2].ID)
		if err != nil {
			t.Fatal(err)
		}
		if len(ch3Sheets) != 1 || ch3Sheets[0].SceneInChap != 3 ||
			ch3Sheets[0].Title != "Sparse Sheet Scene" ||
			ch3Sheets[0].POV != "Inspector Vance" ||
			ch3Sheets[0].Synopsis != "Uncovers the brass ledger under the dock." {
			t.Fatalf("migrated sparse SceneSheet mismatch: %+v", ch3Sheets)
		}
	})

	t.Run("ViewOutline commands target OutlineIdx when OutlineIdx != SceneIdx", func(t *testing.T) {
		t.Parallel()
		proj, m := initBlankDraftingModel(t)
		ch2, err := proj.CreateChapter("Second Chapter", "")
		if err != nil {
			t.Fatal(err)
		}
		if err := proj.RenameScene(ch2, 1, "Harbor Watch"); err != nil {
			t.Fatal(err)
		}
		m.forceReloadSnapshot()

		// Deliberately set ViewOutline with SceneIdx=0 and OutlineIdx=1 (Chapter 2, Scene 1).
		m.state.View = ViewOutline
		m.state.SceneIdx = 0
		m.state.OutlineIdx = 1

		// Prompt prefill must reflect OutlineIdx (Chapter 2), not SceneIdx (Chapter 1).
		m.beginPrompt(PromptRenameChapter)
		if m.promptInput.Value() != "Second Chapter" {
			t.Fatalf("ViewOutline PromptRenameChapter prefill = %q, want %q",
				m.promptInput.Value(), "Second Chapter")
		}
		m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})

		m.beginPrompt(PromptRenameScene)
		if m.promptInput.Value() != "Harbor Watch" {
			t.Fatalf("ViewOutline PromptRenameScene prefill = %q, want %q",
				m.promptInput.Value(), "Harbor Watch")
		}
		m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})

		// :rename and :rename-scene target OutlineIdx=1 and preserve both SceneIdx=0 and OutlineIdx=1.
		if !m.ExecuteJump(":rename Second Renamed") {
			t.Fatal("expected :rename in ViewOutline to succeed")
		}
		if m.State().SceneIdx != 0 || m.State().OutlineIdx != 1 {
			t.Fatalf("after ViewOutline :rename: SceneIdx=%d OutlineIdx=%d, want 0/1",
				m.State().SceneIdx, m.State().OutlineIdx)
		}
		if !m.ExecuteJump(":rename-scene Night Watch") {
			t.Fatal("expected :rename-scene in ViewOutline to succeed")
		}
		if m.State().SceneIdx != 0 || m.State().OutlineIdx != 1 {
			t.Fatalf("after ViewOutline :rename-scene: SceneIdx=%d OutlineIdx=%d, want 0/1",
				m.State().SceneIdx, m.State().OutlineIdx)
		}

		// :new-scene inserts into Chapter 2 (OutlineIdx=1), not Chapter 1 (SceneIdx=0).
		if !m.ExecuteJump(":new-scene After Night Watch") {
			t.Fatal("expected :new-scene in ViewOutline to succeed")
		}
		if m.snap.Scenes[m.State().SceneIdx].ChapterID != ch2 ||
			m.snap.Scenes[m.State().SceneIdx].Scene.Title != "After Night Watch" {
			t.Fatalf("ViewOutline :new-scene targeted wrong chapter: %+v", m.snap.Scenes[m.State().SceneIdx])
		}
		m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})

		// :new-chapter from ViewOutline with SceneIdx=0, OutlineIdx=2 (Ch 2.2) inserts AFTER Chapter 2 (as Ch 3).
		m.state.View = ViewOutline
		m.state.SceneIdx = 0
		m.state.OutlineIdx = 2
		if !m.ExecuteJump(":new-chapter Third Chapter") {
			t.Fatal("expected :new-chapter in ViewOutline to succeed")
		}
		m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})

		reopened, err := storage.OpenProject(proj.Root)
		if err != nil {
			t.Fatal(err)
		}
		chapters, err := reopened.LoadAllChapters()
		if err != nil {
			t.Fatal(err)
		}
		if len(chapters) != 3 || chapters[1].Title != "Second Renamed" ||
			chapters[1].Scenes[0].Title != "Night Watch" ||
			chapters[2].Title != "Third Chapter" {
			t.Fatalf("unexpected chapter structure after ViewOutline ops: [%q, %q (%q), %q]",
				chapters[0].Title, chapters[1].Title, chapters[1].Scenes[0].Title, chapters[2].Title)
		}
	})
}
