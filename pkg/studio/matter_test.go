package studio

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	lipgloss "charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/darkliquid/novel/pkg/attribution"
	"github.com/darkliquid/novel/pkg/core"
	"github.com/darkliquid/novel/pkg/storage"
	"github.com/darkliquid/novel/pkg/studiocore"
)

func setupMatterTestProject(t *testing.T, withTwoScenes bool) *storage.Project {
	t.Helper()
	dir := t.TempDir()
	proj, err := storage.InitProject(dir, "Salt & Brass", "Ada", core.ProseFormatNEOHTML)
	if err != nil {
		t.Fatalf("InitProject: %v", err)
	}
	chID := proj.Manifest.ChapterOrder[0]
	proj.Manifest.ChapterTitles[chID] = "Opening"
	if err := proj.SaveManifest(); err != nil {
		t.Fatalf("SaveManifest: %v", err)
	}
	scenes := []core.Scene{
		{
			ID:          chID + "#s1",
			ChapterID:   chID,
			ChapterNum:  1,
			SceneInChap: 1,
			GlobalNum:   1,
			Title:       "Harbour",
			Paragraphs: []core.Paragraph{
				{
					Index:     0,
					HTML:      "<p>One two three four five.</p>",
					PlainText: "One two three four five.",
				},
			},
			WordCount: 5,
			HTML:      "<p>One two three four five.</p>",
			PlainText: "One two three four five.",
		},
	}
	if withTwoScenes {
		scenes = append(scenes, core.Scene{
			ID:          chID + "#s2",
			ChapterID:   chID,
			ChapterNum:  1,
			SceneInChap: 2,
			GlobalNum:   2,
			Title:       "Pier",
			Paragraphs: []core.Paragraph{
				{
					Index:     0,
					HTML:      "<p>Second scene prose on the pier.</p>",
					PlainText: "Second scene prose on the pier.",
				},
			},
			WordCount: 6,
			HTML:      "<p>Second scene prose on the pier.</p>",
			PlainText: "Second scene prose on the pier.",
		})
	}
	if _, err := proj.SaveChapter(chID, scenes); err != nil {
		t.Fatalf("SaveChapter: %v", err)
	}
	if _, err := proj.RecalcWordCount(); err != nil {
		t.Fatalf("RecalcWordCount: %v", err)
	}
	return proj
}

func sendMatterLeader(m *Model, keys ...rune) {
	m.Update(tea.KeyPressMsg{Code: tea.KeySpace})
	for _, r := range keys {
		m.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
}

func sendMatterColon(m *Model, cmd string) {
	m.Update(tea.KeyPressMsg{Code: ':', Text: ":"})
	for _, r := range cmd {
		m.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
	m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
}

func TestStudioViewMatterRenderingAndNarrativeExclusion(t *testing.T) {
	t.Parallel()

	t.Run("ParseViewMode accepts matter aliases", func(t *testing.T) {
		t.Parallel()
		for _, raw := range []string{"matter", "paratext", "frontmatter", "backmatter", "  Matter "} {
			got, err := studiocore.ParseViewMode(raw)
			if err != nil {
				t.Fatalf("ParseViewMode(%q) error = %v", raw, err)
			}
			if got != ViewMatter {
				t.Fatalf("ParseViewMode(%q) = %q, want %q", raw, got, ViewMatter)
			}
		}
	})

	t.Run("blank-slate paratext card renders at 80x28 and 140x36", func(t *testing.T) {
		t.Parallel()
		proj := setupMatterTestProject(t, false)
		snap, err := BuildDataSnapshot(proj, false)
		if err != nil {
			t.Fatalf("BuildDataSnapshot: %v", err)
		}
		for _, dims := range [][2]int{{80, 28}, {140, 36}} {
			frame := ansi.Strip(RenderFrame(snap, ViewState{
				View:         ViewMatter,
				KeymapPreset: KeymapPresetModal,
				Layers:       DefaultLayers(),
				Width:        dims[0],
				Height:       dims[1],
			}))
			for _, want := range []string{"Front & Back Matter", "Foreword", "Epigraph", ":new-matter", ":epigraph"} {
				if !strings.Contains(frame, want) {
					t.Fatalf("%dx%d blank-slate ViewMatter missing %q:\n%s", dims[0], dims[1], want, frame)
				}
			}
			assertFrameBounds(t, frame, dims[0], dims[1])
		}
	})

	t.Run("narrative exclusion, wide/narrow rendering, and navigation into ViewMatter", func(t *testing.T) {
		t.Parallel()
		proj := setupMatterTestProject(t, false)
		if _, err := proj.CreateMatter(core.MatterFront, core.MatterEntry{
			ID:    "m-copy",
			Kind:  core.MatterCopyright,
			Title: "Copyright",
		}, "Copyright 2026 Ada.", true); err != nil {
			t.Fatalf("CreateMatter copyright: %v", err)
		}
		if _, err := proj.CreateMatter(core.MatterFront, core.MatterEntry{
			ID:          "m-fore",
			Kind:        core.MatterForeword,
			Title:       "Foreword",
			Attribution: "Guest",
		}, "An introductory essay about clocks and tides.", true); err != nil {
			t.Fatalf("CreateMatter foreword: %v", err)
		}
		if _, err := proj.CreateMatter(core.MatterBack, core.MatterEntry{
			ID:    "m-after",
			Kind:  core.MatterAfterword,
			Title: "Afterword",
		}, "Closing reflections on the draft.", true); err != nil {
			t.Fatalf("CreateMatter afterword: %v", err)
		}

		snap, err := BuildDataSnapshot(proj, false)
		if err != nil {
			t.Fatalf("BuildDataSnapshot: %v", err)
		}
		if snap.TotalWords != 5 {
			t.Fatalf("snap.TotalWords = %d, want 5 (narrative only)", snap.TotalWords)
		}
		if snap.ChapterCount != 1 {
			t.Fatalf("snap.ChapterCount = %d, want 1", snap.ChapterCount)
		}
		if len(snap.Scenes) != 1 {
			t.Fatalf("len(snap.Scenes) = %d, want 1", len(snap.Scenes))
		}
		if snap.MatterWords <= 0 {
			t.Fatalf("snap.MatterWords = %d, want > 0", snap.MatterWords)
		}
		if len(snap.FrontMatter) != 2 || len(snap.BackMatter) != 1 || len(snap.Matter) != 3 {
			t.Fatalf(
				"matter counts front=%d back=%d total=%d, want 2/1/3",
				len(snap.FrontMatter), len(snap.BackMatter), len(snap.Matter),
			)
		}

		// Wide 140x36 two-column layout focusing Foreword (index 1).
		wideFrame := ansi.Strip(RenderFrame(snap, ViewState{
			View:         ViewMatter,
			MatterIdx:    1,
			KeymapPreset: KeymapPresetModal,
			Layers:       DefaultLayers(),
			Width:        140,
			Height:       36,
		}))
		for _, want := range []string{
			"7:Matter", "FRONT MATTER", "[pre-TOC]", "[TOC]", "BACK MATTER", "Foreword", "Guest",
		} {
			if !strings.Contains(wideFrame, want) {
				t.Fatalf("140x36 ViewMatter missing %q:\n%s", want, wideFrame)
			}
		}
		assertFrameBounds(t, wideFrame, 140, 36)

		// Narrow 80x28 compact selector strip + prose without overflow.
		narrowFrame := ansi.Strip(RenderFrame(snap, ViewState{
			View:         ViewMatter,
			MatterIdx:    1,
			KeymapPreset: KeymapPresetModal,
			Layers:       DefaultLayers(),
			Width:        80,
			Height:       28,
		}))
		for _, want := range []string{"Foreword", "[TOC]", "introductory essay"} {
			if !strings.Contains(narrowFrame, want) {
				t.Fatalf("80x28 ViewMatter missing %q:\n%s", want, narrowFrame)
			}
		}
		assertFrameBounds(t, narrowFrame, 80, 28)

		verifyViewMatterNavigation(t, snap)
	})
}

func verifyViewMatterNavigation(t *testing.T, snap *DataSnapshot) {
	t.Helper()
	m := NewModel(snap, Options{
		View:   ViewManuscript,
		Width:  140,
		Height: 36,
	})

	// Tab cycles through all views including ViewMatter.
	reachedMatter := false
	for range 10 {
		m.Update(tea.KeyPressMsg{Code: tea.KeyTab})
		if m.State().View == ViewMatter {
			reachedMatter = true
			break
		}
	}
	if !reachedMatter {
		t.Fatalf("Tab cycling never reached ViewMatter (ended at %s)", m.State().View)
	}

	// Clicking 7:Matter in top bar switches from Manuscript to ViewMatter.
	m.switchView(ViewManuscript)
	row0 := ansi.Strip(strings.SplitN(RenderFrame(snap, m.State()), "\n", 2)[0])
	beforeMat, _, foundMat := strings.Cut(row0, "7:Matter")
	if !foundMat {
		t.Fatalf("140-col top bar missing 7:Matter: %q", row0)
	}
	matX := lipgloss.Width(beforeMat) + 1
	m.Update(tea.MouseClickMsg{X: matX, Y: 0, Button: tea.MouseLeft})
	if m.State().View != ViewMatter {
		t.Fatalf("clicking 7:Matter at x=%d gave view %s, want %s", matX, m.State().View, ViewMatter)
	}

	// Space v p, Space m m, :matter switch to ViewMatter.
	m.switchView(ViewManuscript)
	sendMatterLeader(m, 'v', 'p')
	if m.State().View != ViewMatter {
		t.Fatalf("Space v p gave view %s, want %s", m.State().View, ViewMatter)
	}

	m.switchView(ViewBible)
	sendMatterLeader(m, 'm', 'm')
	if m.State().View != ViewMatter {
		t.Fatalf("Space m m gave view %s, want %s", m.State().View, ViewMatter)
	}

	m.switchView(ViewOutline)
	sendMatterColon(m, "matter")
	if m.State().View != ViewMatter {
		t.Fatalf(":matter gave view %s, want %s", m.State().View, ViewMatter)
	}

	// Classic preset '7' switches to ViewMatter.
	mc := NewModel(snap, Options{
		View:         ViewManuscript,
		KeymapPreset: KeymapPresetClassic,
		Width:        140,
		Height:       36,
	})
	mc.Update(tea.KeyPressMsg{Code: '7', Text: "7"})
	if mc.State().View != ViewMatter {
		t.Fatalf("Classic '7' gave view %s, want %s", mc.State().View, ViewMatter)
	}
}

func TestStudioMatterEditingReorderDeleteAndChapterEpigraph(t *testing.T) {
	t.Parallel()

	t.Run("create via form, edit prose, update metadata, reorder, and two-step delete", func(t *testing.T) {
		t.Parallel()
		proj := setupMatterTestProject(t, false)
		snap, err := BuildDataSnapshot(proj, false)
		if err != nil {
			t.Fatalf("BuildDataSnapshot: %v", err)
		}
		m := NewModel(snap, Options{
			View:   ViewMatter,
			Width:  140,
			Height: 36,
		})

		// 'n' opens EditMatterNew form -> Ctrl+S creates section and opens EditMatterProse (ModeInsert).
		m.Update(tea.KeyPressMsg{Code: 'n', Text: "n"})
		if m.State().EditMode != EditMatterNew {
			t.Fatalf("expected EditMatterNew after 'n', got %v", m.State().EditMode)
		}
		m.Update(tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl})
		if m.State().EditMode != EditMatterProse || m.State().Mode != ModeInsert {
			t.Fatalf(
				"expected EditMatterProse + ModeInsert after submitting EditMatterNew, got edit=%v mode=%v",
				m.State().EditMode, m.State().Mode,
			)
		}
		typeEditorText(m, "First matter paragraph written by human.")
		m.Update(tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl})
		if m.State().EditMode != EditNone {
			t.Fatalf("expected EditNone after saving matter prose, got %v", m.State().EditMode)
		}
		if len(m.snap.Matter) != 1 {
			t.Fatalf("expected 1 matter section after create, got %d", len(m.snap.Matter))
		}
		firstID := m.snap.Matter[0].ID
		matterFile := filepath.Join(proj.Root, "matter", firstID+".html")
		rawBytes, err := os.ReadFile(matterFile)
		if err != nil || !strings.Contains(string(rawBytes), "First matter paragraph") {
			t.Fatalf("expected matter file %q persisted, err=%v raw=%q", matterFile, err, string(rawBytes))
		}
		reopened, err := storage.OpenProject(proj.Root)
		if err != nil {
			t.Fatalf("OpenProject: %v", err)
		}
		attrIdx, err := attribution.LoadIndex(reopened)
		if err != nil {
			t.Fatalf("LoadIndex: %v", err)
		}
		sum, _ := attrIdx.AnalyzePlain("matter:"+firstID, m.snap.Matter[0].Title, m.snap.Matter[0].PlainText, "Ada")
		if sum.HumanWords == 0 {
			t.Fatalf("expected ModeHuman attribution recorded under matter:%s, got %+v", firstID, sum)
		}

		// Enter / 'i' in ViewMatter opens EditMatterProse and updates disk on Ctrl+S.
		m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
		if m.State().EditMode != EditMatterProse {
			t.Fatalf("expected EditMatterProse after Enter, got %v", m.State().EditMode)
		}
		typeEditorText(m, " Appended edit.")
		m.Update(tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl})
		if !strings.Contains(m.snap.Matter[0].PlainText, "Appended edit.") {
			t.Fatalf("expected updated prose after Enter edit, got %q", m.snap.Matter[0].PlainText)
		}

		// 'e' opens EditMatterMeta -> updating Title/Attribution/IncludeInTOC + Ctrl+S persists to book.json.
		m.Update(tea.KeyPressMsg{Code: 'e', Text: "e"})
		if m.State().EditMode != EditMatterMeta || m.matterMetaForm == nil {
			t.Fatalf("expected EditMatterMeta after 'e', got %v", m.State().EditMode)
		}
		m.matterMetaForm.title = "Custom Notice"
		m.matterMetaForm.attribution = "Editorial Desk"
		m.matterMetaForm.includeInTOC = "yes"
		m.Update(tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl})
		reopened, err = storage.OpenProject(proj.Root)
		if err != nil {
			t.Fatalf("OpenProject after meta: %v", err)
		}
		loaded, err := reopened.LoadMatter(firstID)
		if err != nil {
			t.Fatalf("LoadMatter: %v", err)
		}
		if loaded.Title != "Custom Notice" || loaded.Attribution != "Editorial Desk" || !loaded.IncludeInTOC {
			t.Fatalf("updated matter meta mismatch: %+v", loaded)
		}

		// Create second front-matter section via Space m n, cancel prose edit, then test Shift+J / Shift+K reorder.
		sendMatterLeader(m, 'm', 'n')
		if m.State().EditMode != EditMatterNew {
			t.Fatalf("expected EditMatterNew via Space m n, got %v", m.State().EditMode)
		}
		m.matterNewForm.kind = string(core.MatterForeword)
		m.matterNewForm.title = "Second Front"
		m.Update(tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl})
		m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
		if len(m.snap.FrontMatter) != 2 {
			t.Fatalf("expected 2 front matter sections, got %d", len(m.snap.FrontMatter))
		}
		secondID := m.snap.FrontMatter[1].ID

		// Focus index 0 (firstID), press J (Shift+J) to move down, then K (Shift+K) to move back up.
		m.state.MatterIdx = 0
		m.Update(tea.KeyPressMsg{Code: 'J', Text: "J"})
		if m.snap.FrontMatter[0].ID != secondID || m.snap.FrontMatter[1].ID != firstID {
			t.Fatalf(
				"expected J to move %s down: got [%s, %s]",
				firstID,
				m.snap.FrontMatter[0].ID,
				m.snap.FrontMatter[1].ID,
			)
		}
		m.Update(tea.KeyPressMsg{Code: 'K', Text: "K"})
		if m.snap.FrontMatter[0].ID != firstID || m.snap.FrontMatter[1].ID != secondID {
			t.Fatalf(
				"expected K to move %s up: got [%s, %s]",
				firstID,
				m.snap.FrontMatter[0].ID,
				m.snap.FrontMatter[1].ID,
			)
		}

		// Two-step x -> x delete confirmation.
		m.Update(tea.KeyPressMsg{Code: 'x', Text: "x"})
		if !strings.Contains(m.State().StatusBanner, "Press x again to delete") {
			t.Fatalf("first x banner = %q, want confirmation prompt", m.State().StatusBanner)
		}
		if len(m.snap.Matter) != 2 {
			t.Fatalf("first x should not delete yet, got %d sections", len(m.snap.Matter))
		}
		m.Update(tea.KeyPressMsg{Code: 'x', Text: "x"})
		if len(m.snap.Matter) != 1 || m.snap.Matter[0].ID != secondID {
			t.Fatalf("second x should delete %s, got %+v", firstID, m.snap.Matter)
		}
	})

	t.Run("chapter epigraph form, Scene 1.1 normal+Zen rendering, Scene 1.2 exclusion, and clear", func(t *testing.T) {
		t.Parallel()
		proj := setupMatterTestProject(t, true)
		snap, err := BuildDataSnapshot(proj, false)
		if err != nil {
			t.Fatalf("BuildDataSnapshot: %v", err)
		}
		m := NewModel(snap, Options{
			View:   ViewManuscript,
			Width:  120,
			Height: 32,
		})

		// Space n e opens EditChapterEpigraph form.
		sendMatterLeader(m, 'n', 'e')
		if m.State().EditMode != EditChapterEpigraph || m.chapterEpigraphForm == nil {
			t.Fatalf("expected EditChapterEpigraph via Space n e, got %v", m.State().EditMode)
		}
		m.chapterEpigraphForm.text = "Beware the tide."
		m.chapterEpigraphForm.attribution = "Harbour Log"
		m.Update(tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl})
		if m.State().EditMode != EditNone {
			t.Fatalf("expected EditNone after saving epigraph, got %v", m.State().EditMode)
		}

		// Scene 1.1 renders epigraph in normal view AND Zen view.
		normalFrame := ansi.Strip(RenderFrame(m.snap, m.State()))
		for _, want := range []string{"Beware the tide.", "Harbour Log"} {
			if !strings.Contains(normalFrame, want) {
				t.Fatalf("normal Scene 1.1 frame missing %q:\n%s", want, normalFrame)
			}
		}
		zenSt := m.State()
		zenSt.ZenMode = true
		zenFrame := ansi.Strip(RenderFrame(m.snap, zenSt))
		for _, want := range []string{"Beware the tide.", "Harbour Log"} {
			if !strings.Contains(zenFrame, want) {
				t.Fatalf("Zen Scene 1.1 frame missing %q:\n%s", want, zenFrame)
			}
		}

		// Scene 1.2 does NOT render the chapter epigraph.
		m.Update(tea.KeyPressMsg{Code: ']', Text: "]"})
		if m.State().SceneIdx != 1 {
			t.Fatalf("expected SceneIdx=1 (Scene 1.2), got %d", m.State().SceneIdx)
		}
		sc2Frame := ansi.Strip(RenderFrame(m.snap, m.State()))
		if strings.Contains(sc2Frame, "Beware the tide.") || strings.Contains(sc2Frame, "Harbour Log") {
			t.Fatalf("Scene 1.2 should NOT render chapter epigraph:\n%s", sc2Frame)
		}

		// Re-open via :epigraph in Outline view -> pre-fills existing text & attribution; empty text clears it.
		m.switchView(ViewOutline)
		sendMatterColon(m, "epigraph")
		if m.State().EditMode != EditChapterEpigraph || m.chapterEpigraphForm == nil {
			t.Fatalf("expected EditChapterEpigraph via :epigraph in Outline view, got %v", m.State().EditMode)
		}
		if m.chapterEpigraphForm.text != "Beware the tide." || m.chapterEpigraphForm.attribution != "Harbour Log" {
			t.Fatalf(
				"expected prefilled epigraph, got text=%q attr=%q",
				m.chapterEpigraphForm.text, m.chapterEpigraphForm.attribution,
			)
		}
		m.chapterEpigraphForm.text = ""
		m.chapterEpigraphForm.attribution = ""
		m.Update(tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl})

		reopened, err := storage.OpenProject(proj.Root)
		if err != nil {
			t.Fatalf("OpenProject: %v", err)
		}
		if reopened.Manifest.Novel != nil && len(reopened.Manifest.Novel.ChapterEpigraphs) > 0 {
			t.Fatalf("expected cleared epigraphs, got %+v", reopened.Manifest.Novel.ChapterEpigraphs)
		}
	})

	t.Run("dirty paused rewrite draft blocks matter and epigraph forms without losing prose", func(t *testing.T) {
		t.Parallel()
		proj := setupMatterTestProject(t, false)
		if _, err := proj.CreateMatter(core.MatterFront, core.MatterEntry{
			ID:    "m-fore",
			Kind:  core.MatterForeword,
			Title: "Foreword",
		}, "Existing foreword.", true); err != nil {
			t.Fatalf("CreateMatter: %v", err)
		}
		snap, err := BuildDataSnapshot(proj, false)
		if err != nil {
			t.Fatalf("BuildDataSnapshot: %v", err)
		}
		m := NewModel(snap, Options{
			View:   ViewManuscript,
			Width:  140,
			Height: 36,
		})

		// Start scene rewrite, type dirty text, pause with Esc.
		sendMatterColon(m, "rewrite")
		if m.State().EditMode != EditScene {
			t.Fatalf("expected EditScene, got %v", m.State().EditMode)
		}
		typeEditorText(m, " UNSAVED REWRITE PROSE")
		m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
		if !m.State().DraftPaused || !m.State().EditorDirty {
			t.Fatalf(
				"expected dirty paused draft, got paused=%v dirty=%v",
				m.State().DraftPaused,
				m.State().EditorDirty,
			)
		}

		for _, cmd := range []string{"new-matter", "matter-meta", "epigraph"} {
			sendMatterColon(m, cmd)
			if m.State().StatusBanner != pausedDraftFormGuardBanner {
				t.Fatalf(":%s banner = %q, want %q", cmd, m.State().StatusBanner, pausedDraftFormGuardBanner)
			}
			if m.State().EditMode != EditScene || !m.State().DraftPaused {
				t.Fatalf(
					":%s clobbered paused EditScene: edit=%v paused=%v",
					cmd,
					m.State().EditMode,
					m.State().DraftPaused,
				)
			}
			if !strings.Contains(m.editor.Value(), "UNSAVED REWRITE PROSE") {
				t.Fatalf(":%s lost unsaved rewrite prose: %q", cmd, m.editor.Value())
			}
		}

		// Also guard EditMatterProse via Enter in ViewMatter.
		m.switchView(ViewMatter)
		m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
		if m.State().StatusBanner != pausedDraftFormGuardBanner {
			t.Fatalf("Enter in ViewMatter banner = %q, want %q", m.State().StatusBanner, pausedDraftFormGuardBanner)
		}
		if m.State().EditMode != EditScene || !strings.Contains(m.editor.Value(), "UNSAVED REWRITE PROSE") {
			t.Fatalf("Enter in ViewMatter clobbered paused draft: edit=%v val=%q", m.State().EditMode, m.editor.Value())
		}
	})
}

func TestStudioMatterReviewRegressions(t *testing.T) {
	t.Parallel()

	t.Run("EditMatterProse saves to captured ID even after external reorder", func(t *testing.T) {
		t.Parallel()
		proj := setupMatterTestProject(t, false)
		if _, err := proj.CreateMatter(core.MatterFront, core.MatterEntry{
			ID: "m-one", Kind: core.MatterCopyright, Title: "First Section",
		}, "Original first prose.", true); err != nil {
			t.Fatalf("CreateMatter m-one: %v", err)
		}
		if _, err := proj.CreateMatter(core.MatterFront, core.MatterEntry{
			ID: "m-two", Kind: core.MatterForeword, Title: "Second Section",
		}, "Original second prose.", true); err != nil {
			t.Fatalf("CreateMatter m-two: %v", err)
		}
		snap, err := BuildDataSnapshot(proj, false)
		if err != nil {
			t.Fatalf("BuildDataSnapshot: %v", err)
		}
		m := NewModel(snap, Options{View: ViewMatter, Width: 140, Height: 36})

		// Open EditMatterProse on m-one (index 0).
		m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
		if m.State().EditMode != EditMatterProse || m.editingMatterID != "m-one" {
			t.Fatalf("expected editingMatterID=m-one, got edit=%v id=%q", m.State().EditMode, m.editingMatterID)
		}

		// Simulate an external reorder moving m-two ahead of m-one and reloading snapshot.
		extProj, err := storage.OpenProject(proj.Root)
		if err != nil {
			t.Fatalf("OpenProject external: %v", err)
		}
		if err := extProj.ReorderMatter(core.MatterFront, []string{"m-two", "m-one"}); err != nil {
			t.Fatalf("ReorderMatter: %v", err)
		}
		m.forceReloadSnapshot()
		// Even if MatterIdx drifted to 0 (m-two), save must target m-one!
		m.state.MatterIdx = 0

		typeEditorText(m, " Updated first.")
		m.Update(tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl})

		reopened, err := storage.OpenProject(proj.Root)
		if err != nil {
			t.Fatalf("OpenProject after save: %v", err)
		}
		secOne, err := reopened.LoadMatter("m-one")
		if err != nil {
			t.Fatalf("LoadMatter m-one: %v", err)
		}
		secTwo, err := reopened.LoadMatter("m-two")
		if err != nil {
			t.Fatalf("LoadMatter m-two: %v", err)
		}
		if !strings.Contains(secOne.PlainText, "Updated first.") {
			t.Fatalf("expected m-one updated, got %q", secOne.PlainText)
		}
		if secTwo.PlainText != "Original second prose." {
			t.Fatalf("m-two was clobbered: got %q", secTwo.PlainText)
		}
		if m.snap.Matter[m.State().MatterIdx].ID != "m-one" {
			t.Fatalf("expected refocus on m-one after save, got %q", m.snap.Matter[m.State().MatterIdx].ID)
		}
	})

	t.Run("EditMatterProse dirty Esc warns once then discards and releases lease", func(t *testing.T) {
		t.Parallel()
		proj := setupMatterTestProject(t, false)
		if _, err := proj.CreateMatter(core.MatterFront, core.MatterEntry{
			ID: "m-fore", Kind: core.MatterForeword, Title: "Foreword",
		}, "Initial text.", true); err != nil {
			t.Fatalf("CreateMatter: %v", err)
		}
		snap, err := BuildDataSnapshot(proj, false)
		if err != nil {
			t.Fatalf("BuildDataSnapshot: %v", err)
		}
		m := NewModel(snap, Options{View: ViewMatter, Width: 140, Height: 36})

		m.Update(tea.KeyPressMsg{Code: 'i', Text: "i"})
		if m.activeLeaseResource != "matter:m-fore" {
			t.Fatalf("expected lease on matter:m-fore, got %q", m.activeLeaseResource)
		}
		typeEditorText(m, " Dirty unsaved.")

		// First Esc warns without discarding.
		m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
		if m.State().EditMode != EditMatterProse || m.State().StatusBanner != dirtySingleEscBanner {
			t.Fatalf("first Esc: edit=%v banner=%q", m.State().EditMode, m.State().StatusBanner)
		}

		// Second Esc discards and releases lease without modifying disk.
		m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
		if m.State().EditMode != EditNone || m.activeLeaseResource != "" || m.editingMatterID != "" {
			t.Fatalf(
				"second Esc did not cleanly reset: edit=%v lease=%q id=%q",
				m.State().EditMode, m.activeLeaseResource, m.editingMatterID,
			)
		}
		reopened, err := storage.OpenProject(proj.Root)
		if err != nil {
			t.Fatalf("OpenProject: %v", err)
		}
		loaded, err := reopened.LoadMatter("m-fore")
		if err != nil {
			t.Fatalf("LoadMatter: %v", err)
		}
		if loaded.PlainText != "Initial text." {
			t.Fatalf("discarded edit modified disk: %q", loaded.PlainText)
		}
	})

	t.Run("EditChapterEpigraph renders cleanly from ViewOutline at 140x36", func(t *testing.T) {
		t.Parallel()
		proj := setupMatterTestProject(t, false)
		snap, err := BuildDataSnapshot(proj, false)
		if err != nil {
			t.Fatalf("BuildDataSnapshot: %v", err)
		}
		m := NewModel(snap, Options{View: ViewOutline, Width: 140, Height: 36})
		sendMatterColon(m, "epigraph")
		if m.State().EditMode != EditChapterEpigraph {
			t.Fatalf("expected EditChapterEpigraph, got %v", m.State().EditMode)
		}
		frame := ansi.Strip(RenderFrame(m.snap, m.State()))
		if !strings.Contains(frame, "Epigraph Text") {
			t.Fatalf("expected Epigraph Text form field in 140x36 ViewOutline frame:\n%s", frame)
		}
		assertFrameBounds(t, frame, 140, 36)
	})

	t.Run("Command Palette Ctrl+P blurs and Esc refocuses EditMatterProse", func(t *testing.T) {
		t.Parallel()
		proj := setupMatterTestProject(t, false)
		if _, err := proj.CreateMatter(core.MatterFront, core.MatterEntry{
			ID: "m-fore", Kind: core.MatterForeword, Title: "Foreword",
		}, "Body.", true); err != nil {
			t.Fatalf("CreateMatter: %v", err)
		}
		snap, err := BuildDataSnapshot(proj, false)
		if err != nil {
			t.Fatalf("BuildDataSnapshot: %v", err)
		}
		m := NewModel(snap, Options{View: ViewMatter, Width: 140, Height: 36})
		m.Update(tea.KeyPressMsg{Code: 'i', Text: "i"})
		if !m.editor.Focused() {
			t.Fatalf("expected editor focused in EditMatterProse")
		}
		m.Update(tea.KeyPressMsg{Code: 'p', Mod: tea.ModCtrl})
		if !m.State().PaletteOpen || m.editor.Focused() {
			t.Fatalf(
				"expected palette open & editor blurred, open=%v focused=%v",
				m.State().PaletteOpen,
				m.editor.Focused(),
			)
		}
		m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
		if m.State().PaletteOpen || !m.editor.Focused() || m.State().EditMode != EditMatterProse {
			t.Fatalf(
				"expected editor refocused after Esc: open=%v focused=%v edit=%v",
				m.State().PaletteOpen, m.editor.Focused(), m.State().EditMode,
			)
		}
	})

	t.Run(
		"mouse clicks, wheel scrolling, multi-para scroll, windowing, Follow sync, and front-back move",
		func(t *testing.T) {
			t.Parallel()
			verifyMatterMouseWindowFollowAndMove(t)
		},
	)
}

func verifyMatterMouseWindowFollowAndMove(t *testing.T) {
	t.Helper()
	proj := setupMatterTestProject(t, false)
	for i := 1; i <= 6; i++ {
		body := fmt.Sprintf("First para of front %d.\n\nSecond para of front %d.\n\nThird para of front %d.", i, i, i)
		if _, err := proj.CreateMatter(core.MatterFront, core.MatterEntry{
			ID: fmt.Sprintf("m-f%d", i), Kind: core.MatterForeword, Title: fmt.Sprintf("Front %d", i),
		}, body, true); err != nil {
			t.Fatalf("CreateMatter front %d: %v", i, err)
		}
	}
	if _, err := proj.CreateMatter(core.MatterBack, core.MatterEntry{
		ID: "m-b1", Kind: core.MatterAfterword, Title: "Back One",
	}, "Back prose paragraph.", true); err != nil {
		t.Fatalf("CreateMatter back: %v", err)
	}
	snap, err := BuildDataSnapshot(proj, false)
	if err != nil {
		t.Fatalf("BuildDataSnapshot: %v", err)
	}

	// 1. Multi-paragraph scrolling (j/k) and wheel scrolling on active matter section.
	m := NewModel(snap, Options{View: ViewMatter, Width: 140, Height: 36})
	m.Update(tea.KeyPressMsg{Code: 'j', Text: "j"})
	if m.State().MatterParaIdx != 1 {
		t.Fatalf("after j: MatterParaIdx = %d, want 1", m.State().MatterParaIdx)
	}
	m.Update(tea.MouseWheelMsg{Button: tea.MouseWheelDown, X: 80, Y: 10})
	if m.State().MatterParaIdx != 2 {
		t.Fatalf("after wheel down: MatterParaIdx = %d, want 2", m.State().MatterParaIdx)
	}
	m.Update(tea.KeyPressMsg{Code: 'k', Text: "k"})
	if m.State().MatterParaIdx != 1 {
		t.Fatalf("after k: MatterParaIdx = %d, want 1", m.State().MatterParaIdx)
	}

	// 2. Same-MatterID Follow broadcast preserves MatterParaIdx; different MatterID resets it.
	m.ApplyFocus(FocusState{View: ViewMatter, MatterID: "m-f1"}, false)
	if m.State().MatterIdx != 0 || m.State().MatterParaIdx != 1 {
		t.Fatalf(
			"same-ID ApplyFocus clobbered MatterParaIdx: idx=%d para=%d",
			m.State().MatterIdx,
			m.State().MatterParaIdx,
		)
	}
	m.ApplyFocus(FocusState{View: ViewMatter, MatterID: "m-b1"}, false)
	if m.State().MatterIdx != 6 || m.State().MatterParaIdx != 0 {
		t.Fatalf("different-ID ApplyFocus: idx=%d para=%d, want 6/0", m.State().MatterIdx, m.State().MatterParaIdx)
	}

	// 3. Mouse clicks: header & footer non-hits, clicking Front 2 selects index 1, clicking Back One selects index 6.
	pal, width, colWidth, innerHeight := measureInnerHeight(m.snap, m.State())
	bodyTop := measureTopChromeLines(m.snap, width)
	spanW := wideSurfaceWidth(width, colWidth, m.State().CustomWidthSet)
	leftX := centeredSpanLeftPad(width, spanW) + 4

	// Header row (relY == 1) is FRONT MATTER header -> non-hit.
	m.Update(tea.MouseClickMsg{X: leftX, Y: bodyTop + 1, Button: tea.MouseLeft})
	if m.State().MatterIdx != 6 {
		t.Fatalf("clicking FRONT MATTER header changed MatterIdx to %d", m.State().MatterIdx)
	}
	// Footer hint row (near bottom of left panel) -> non-hit.
	m.Update(tea.MouseClickMsg{X: leftX, Y: bodyTop + innerHeight - 2, Button: tea.MouseLeft})
	if m.State().MatterIdx != 6 {
		t.Fatalf("clicking index footer changed MatterIdx to %d", m.State().MatterIdx)
	}
	// Front 2 is rows[2] -> relY = panelPadTopRows + 2.
	m.Update(tea.MouseClickMsg{X: leftX, Y: bodyTop + panelPadTopRows + 2, Button: tea.MouseLeft})
	if m.State().MatterIdx != 1 {
		t.Fatalf("clicking Front 2 gave MatterIdx=%d, want 1", m.State().MatterIdx)
	}
	// Back One is rows[9] (hdr + 6 fronts + blank + back hdr = 9) -> relY = panelPadTopRows + 9.
	m.Update(tea.MouseClickMsg{X: leftX, Y: bodyTop + panelPadTopRows + 9, Button: tea.MouseLeft})
	if m.State().MatterIdx != 6 {
		t.Fatalf("clicking Back One gave MatterIdx=%d, want 6", m.State().MatterIdx)
	}
	_ = pal

	// 4. Short terminal (140x16) windows index panel around active Back One without overflow.
	shortFrame := ansi.Strip(RenderFrame(m.snap, ViewState{
		View:         ViewMatter,
		MatterIdx:    6,
		KeymapPreset: KeymapPresetModal,
		Layers:       DefaultLayers(),
		Width:        140,
		Height:       16,
	}))
	if !strings.Contains(shortFrame, "Back One") {
		t.Fatalf("140x16 windowed index panel missing active Back One:\n%s", shortFrame)
	}
	assertFrameBounds(t, shortFrame, 140, 16)

	// 5. EditMatterMeta moves Front 1 from front to back matter.
	m.state.MatterIdx = 0
	m.Update(tea.KeyPressMsg{Code: 'e', Text: "e"})
	if m.State().EditMode != EditMatterMeta || m.matterMetaForm == nil {
		t.Fatalf("expected EditMatterMeta, got %v", m.State().EditMode)
	}
	m.matterMetaForm.placement = string(core.MatterBack)
	m.Update(tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl})
	if len(m.snap.FrontMatter) != 5 || len(m.snap.BackMatter) != 2 {
		t.Fatalf(
			"expected 5 front / 2 back after move, got %d / %d",
			len(m.snap.FrontMatter), len(m.snap.BackMatter),
		)
	}
	if m.snap.Matter[m.State().MatterIdx].ID != "m-f1" {
		t.Fatalf("expected focus preserved on moved m-f1, got %q", m.snap.Matter[m.State().MatterIdx].ID)
	}
}
