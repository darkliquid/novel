package studio_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	lipgloss "charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/darkliquid/novel/pkg/attribution"
	"github.com/darkliquid/novel/pkg/bible"
	"github.com/darkliquid/novel/pkg/comments"
	"github.com/darkliquid/novel/pkg/core"
	"github.com/darkliquid/novel/pkg/outline"
	"github.com/darkliquid/novel/pkg/snapshot"
	"github.com/darkliquid/novel/pkg/storage"
	"github.com/darkliquid/novel/pkg/studio"
)

func setupStudioProject(t *testing.T) *storage.Project {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "studio-novel")
	proj, err := storage.InitProject(dir, "The Ash Clock", "Clara", core.ProseFormatNEOHTML)
	if err != nil {
		t.Fatal(err)
	}
	chID := proj.Manifest.ChapterOrder[0]
	proj.Manifest.ChapterTitles[chID] = "Clockwork Dawn"
	_ = proj.SaveManifest()

	p1 := core.Paragraph{
		Index:     0,
		HTML:      `<p>Clara walked into Blackwood Station as the brass bell tolled.</p>`,
		PlainText: "Clara walked into Blackwood Station as the brass bell tolled.",
	}
	p2 := core.Paragraph{
		Index:     1,
		HTML:      `<p>It was not just cold, it was a testament to winter's quiet patience.</p>`,
		PlainText: "It was not just cold, it was a testament to winter's quiet patience.",
	}
	sc1 := core.Scene{
		ID:          "sc-1-1",
		ChapterID:   chID,
		ChapterNum:  1,
		SceneInChap: 1,
		GlobalNum:   1,
		Title:       "Arrival",
		Paragraphs:  []core.Paragraph{p1, p2},
	}
	sc2 := core.Scene{
		ID:          "sc-1-2",
		ChapterID:   chID,
		ChapterNum:  1,
		SceneInChap: 2,
		GlobalNum:   2,
		Title:       "Aftermath",
		Paragraphs: []core.Paragraph{{
			Index:     0,
			HTML:      `<p>Julian checked the platform ledger.</p>`,
			PlainText: "Julian checked the platform ledger.",
		}},
	}
	if _, err := proj.SaveChapter(chID, []core.Scene{sc1, sc2}); err != nil {
		t.Fatal(err)
	}

	_ = proj.SaveSceneSheets(chID, []core.SceneSheet{
		{
			ID:          "sc-1-1",
			ChapterID:   chID,
			SceneInChap: 1,
			Title:       "Arrival",
			Synopsis:    "Clara arrives at the station.",
			Status:      core.StatusDraft,
			POV:         "Clara",
			Polarity:    core.PolarityNegative,
			Goal:        "Find Julian",
		},
	})

	g, err := bible.LoadGraph(proj)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = bible.UpsertNote(proj, g, core.Note{
		ID:      "char-clara",
		Type:    core.NoteTypeCharacter,
		Title:   "Clara",
		Aliases: []string{"Watchmaker"},
		Body:    "Protagonist horologist.",
	})
	_, _ = bible.UpsertNote(proj, g, core.Note{
		ID:    "char-julian",
		Type:  core.NoteTypeCharacter,
		Title: "Julian",
		Body:  "Station archivist.",
	})
	_, _ = bible.UpsertNote(proj, g, core.Note{
		ID:    "loc-blackwood",
		Type:  core.NoteTypeLocation,
		Title: "Blackwood Station",
		Body:  "Foggy rail terminus.",
	})
	_, _ = bible.AddOrUpdateEdge(proj, g, core.Edge{
		From:     "char-clara",
		To:       "char-julian",
		Category: core.EdgeRelationship,
		Label:    "allies",
	})

	sc1ID := chID + "#s1"
	_, _ = attribution.RecordDiff(proj, sc1ID, "", p1.PlainText, "Clara", "human", attribution.ModeHuman)
	_, _ = attribution.RecordDiff(
		proj, sc1ID, p1.PlainText, p1.PlainText+" "+p2.PlainText, "Clara", "mcp-agent", attribution.ModeAI,
	)

	_, _ = comments.AddComment(proj, core.Comment{
		Scope:        core.ScopeParagraph,
		TargetID:     sc1ID,
		SceneNum:     1,
		ParagraphIdx: 1,
		Kind:         "sync_conflict",
		Author:       "Bob",
		Body:         "Co-author version differs here.",
	})

	outInit, _ := outline.InitOutline(proj, "three-act", "Find the brass key.")
	if len(outInit.Assignments) > 0 {
		_, _ = outline.AssignSceneToBeat(proj, "three-act", sc1ID, outInit.Assignments[0].BeatID)
	}

	reopened, err := storage.OpenProject(dir)
	if err != nil {
		t.Fatal(err)
	}
	return reopened
}

func TestFocusStateRoundTripAndLayers(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()

	if _, ok, err := studio.LoadState(dir); err != nil || ok {
		t.Fatalf("expected absent state initially, got ok=%v err=%v", ok, err)
	}

	st, err := studio.UpdateState(dir, func(f *studio.FocusState) {
		f.View = studio.ViewManuscript
		f.SceneID = "sc-1-1"
		f.ParagraphIdx = 2
		f.Layers = studio.ToggleLayer(studio.DefaultLayers(), studio.LayerAttribution)
		f.Source = "test"
	})
	if err != nil {
		t.Fatal(err)
	}
	if !studio.HasLayer(st.Layers, studio.LayerEntities) || !studio.HasLayer(st.Layers, studio.LayerAttribution) {
		t.Fatalf("expected entities and attribution layers, got %v", st.Layers)
	}

	loaded, ok, err := studio.LoadState(dir)
	if err != nil || !ok {
		t.Fatalf("LoadState failed: ok=%v err=%v", ok, err)
	}
	if loaded.SceneID != "sc-1-1" || loaded.ParagraphIdx != 2 || loaded.Source != "test" {
		t.Fatalf("unexpected loaded state: %+v", loaded)
	}
	if _, statErr := os.Stat(studio.StateFilePath(dir)); statErr != nil {
		t.Fatalf("expected state file on disk: %v", statErr)
	}
}

func TestRenderViewsAndDisplayLayersCleanProse(t *testing.T) {
	t.Parallel()
	proj := setupStudioProject(t)

	snap, err := studio.BuildDataSnapshot(proj, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(snap.Scenes) != 2 || snap.OpenSyncConflicts != 1 {
		t.Fatalf("unexpected snapshot counts: scenes=%d conflicts=%d", len(snap.Scenes), snap.OpenSyncConflicts)
	}

	// Manuscript with all 4 display layers enabled renders clean prose (no raw HTML) + overlays.
	layers, err := studio.ParseLayers("all")
	if err != nil {
		t.Fatal(err)
	}
	msFrame := studio.RenderFrame(snap, studio.ViewState{
		View:     studio.ViewManuscript,
		SceneIdx: 0,
		ParaIdx:  1,
		Layers:   layers,
		Follow:   true,
		Width:    100,
		Height:   32,
	})
	for _, unexpected := range []string{"<p>", "</p>", "<span"} {
		if strings.Contains(msFrame, unexpected) {
			t.Fatalf("expected clean prose without HTML tag %q in frame:\n%s", unexpected, msFrame)
		}
	}
	for _, want := range []string{
		"Clockwork Dawn",
		"SYNC_CONFLICT",
		"Craft Lint",
		"Attribution:",
	} {
		if !strings.Contains(msFrame, want) {
			t.Fatalf("expected %q in manuscript frame:\n%s", want, msFrame)
		}
	}

	// Entities in paragraph 0 should detect Clara and Blackwood Station.
	ents := snap.EntitiesInParagraph(0, 0)
	if len(ents) < 2 {
		t.Fatalf("expected at least 2 entities in para 0, got %+v", ents)
	}

	// Bible view should render note card + relationships + manuscript backlinks.
	bibleFrame := studio.RenderFrame(snap, studio.ViewState{
		View:    studio.ViewBible,
		NoteIdx: snap.FindNoteIndex("char-clara"),
		Layers:  studio.DefaultLayers(),
		Width:   100,
		Height:  32,
	})
	wantBacklink := "Ch1.1 (" + snap.Scenes[0].Scene.ID + ")"
	for _, want := range []string{"Clara", "Relationships:", "Manuscript Mentions:", wantBacklink} {
		if !strings.Contains(bibleFrame, want) {
			t.Fatalf("expected %q in bible frame:\n%s", want, bibleFrame)
		}
	}

	// Outline, Stats, and Search views.
	outlineFrame := studio.RenderFrame(snap, studio.ViewState{View: studio.ViewOutline, Width: 100})
	if !strings.Contains(outlineFrame, "beat="+snap.Scenes[0].BeatID) || snap.Scenes[0].BeatID == "" {
		t.Fatalf("expected beat assignment in outline frame (beatID=%q):\n%s", snap.Scenes[0].BeatID, outlineFrame)
	}
	statsFrame := studio.RenderFrame(snap, studio.ViewState{View: studio.ViewStats, Width: 100})
	if !strings.Contains(statsFrame, "2D Attribution") || !strings.Contains(statsFrame, "Clara") {
		t.Fatalf("expected attribution table in stats frame:\n%s", statsFrame)
	}
	searchFrame := studio.RenderFrame(snap, studio.ViewState{
		View:        studio.ViewSearch,
		SearchQuery: "Blackwood",
		Width:       100,
	})
	if !strings.Contains(searchFrame, "Blackwood Station") {
		t.Fatalf("expected search hit in search frame:\n%s", searchFrame)
	}
}

func TestModelKeyNavigationAndSiblingPaneFollow(t *testing.T) {
	t.Parallel()
	proj := setupStudioProject(t)
	snap, err := studio.BuildDataSnapshot(proj, false)
	if err != nil {
		t.Fatal(err)
	}

	// Pane 1: Manuscript view moves cursor to paragraph 0 (mentions Clara) and broadcasts focus.
	m := studio.NewModel(snap, studio.Options{
		View:   studio.ViewManuscript,
		Follow: true,
		Layers: studio.DefaultLayers(),
	})
	// Toggle Attribution layer via 'a' -> broadcasts HoveredEntity for active paragraph 0.
	m.Update(tea.KeyPressMsg{Code: 'a', Text: "a"})
	st := m.State()
	if !studio.HasLayer(st.Layers, studio.LayerAttribution) {
		t.Fatalf("expected 'a' key to toggle attribution layer on, got %v", st.Layers)
	}

	// Verify focus file records HoveredEntity so a sibling Bible pane can auto-track.
	focus, ok, err := studio.LoadState(proj.Root)
	if err != nil || !ok {
		t.Fatalf("expected focus state file written: ok=%v err=%v", ok, err)
	}
	if focus.HoveredEntity == "" {
		t.Fatalf("expected HoveredEntity populated from paragraph 0 entities, got %+v", focus)
	}

	// Pane 2: Dedicated Bible pane in follow mode tracks the sibling pane's HoveredEntity.
	biblePane := studio.NewModel(snap, studio.Options{
		View:   studio.ViewBible,
		Note:   "char-julian",
		Follow: true,
	})
	biblePane.ApplyFocus(focus, false)
	focusedNote := snap.Notes[biblePane.State().NoteIdx]
	if focusedNote.ID != focus.HoveredEntity {
		t.Fatalf("expected Bible pane to follow HoveredEntity %q, got %q", focus.HoveredEntity, focusedNote.ID)
	}

	// Toggle Follow off via 'f'.
	biblePane.Update(tea.KeyPressMsg{Code: 'f', Text: "f"})
	if biblePane.State().Follow {
		t.Fatal("expected Follow=false after pressing 'f'")
	}
}

func TestGenerateLayoutsAllMuxesAndPresets(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	for _, mux := range []string{"tmux", "zellij", "herdr"} {
		for _, preset := range []string{studio.PresetCompanion, studio.PresetWritersRoom, studio.PresetFull} {
			out, err := studio.GenerateLayoutWithAgent(mux, preset, dir, "codex --no-alt-screen")
			if err != nil {
				t.Fatalf("GenerateLayout(%q, %q) failed: %v", mux, preset, err)
			}
			if !strings.Contains(out, "studio") || !strings.Contains(out, "manuscript") {
				t.Fatalf("expected novel studio invocation in %s/%s output:\n%s", mux, preset, out)
			}
			switch mux {
			case "herdr":
				for _, want := range []string{
					"NOVEL_BIN=",
					`\"$NOVEL_BIN\" studio manuscript`,
					"herdr workspace create",
					"herdr pane split",
					"herdr pane run",
					"herdr pane rename",
					"exec herdr",
				} {
					if !strings.Contains(out, want) {
						t.Fatalf("expected %q in herdr layout:\n%s", want, out)
					}
				}
				if strings.Contains(out, "herdr split ") {
					t.Fatalf("unexpected deprecated 'herdr split' syntax:\n%s", out)
				}
			case "tmux":
				for _, want := range []string{
					"NOVEL_BIN=",
					`\"$NOVEL_BIN\" studio manuscript`,
					"-P -F '#{pane_id}'",
					"-l 58%",
					"send-keys -t \"$AGENT_PANE\"",
					"attach-session",
				} {
					if !strings.Contains(out, want) {
						t.Fatalf("expected %q in tmux layout:\n%s", want, out)
					}
				}
			case "zellij":
				novelBin := studio.ResolveNovelBinaryPath()
				for _, want := range []string{
					"cwd ",
					"plugin location=\"tab-bar\"",
					"command=\"codex\"",
					"\"--no-alt-screen\"",
					"command=\"" + novelBin + "\"",
				} {
					if !strings.Contains(out, want) {
						t.Fatalf("expected %q in zellij layout:\n%s", want, out)
					}
				}
			}
		}
	}
}

func TestHerdrLayoutOutsideHerdrCreatesWorkspaceRunsAgentAndAttaches(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	binDir := filepath.Join(dir, "bin")
	if err := os.MkdirAll(binDir, 0o750); err != nil {
		t.Fatal(err)
	}
	logFile := filepath.Join(dir, "herdr.log")
	mockHerdr := `#!/usr/bin/env bash
printf '%s\n' "${*:-<attach>}" >> ` + logFile + `
case "$1 ${2:-}" in
  "workspace create")
    echo '{"result":{"workspace":"w1","tab":"w1:t1","root_pane":{"pane_id":"w1:p1"}}}'
    ;;
  "pane split")
    echo '{"result":{"pane":{"pane_id":"w1:p2"}}}'
    ;;
  "agent get")
    exit 1
    ;;
esac
`
	if err := os.WriteFile(filepath.Join(binDir, "herdr"), []byte(mockHerdr), 0o750); err != nil {
		t.Fatal(err)
	}

	script, err := studio.GenerateLayoutWithAgent("herdr", studio.PresetWritersRoom, dir, "claude")
	if err != nil {
		t.Fatal(err)
	}
	scriptPath := filepath.Join(dir, "studio-herdr.sh")
	if err := os.WriteFile(scriptPath, []byte(script), 0o750); err != nil {
		t.Fatal(err)
	}

	cmd := exec.Command("bash", scriptPath)
	cmd.Env = append(os.Environ(), "PATH="+binDir+":"+os.Getenv("PATH"), "HERDR_ENV=")
	out, runErr := cmd.CombinedOutput()
	if runErr != nil {
		t.Fatalf("expected studio-herdr.sh to succeed outside Herdr, got err=%v out=%s", runErr, string(out))
	}
	loggedBytes, err := os.ReadFile(logFile)
	if err != nil {
		t.Fatal(err)
	}
	logged := string(loggedBytes)
	for _, want := range []string{
		"workspace create --cwd " + dir + " --label Novel Studio --focus",
		"pane run w1:p1 claude",
		"<attach>",
	} {
		if !strings.Contains(logged, want) {
			t.Fatalf("expected %q in herdr invocation log:\n%s", want, logged)
		}
	}
}

func TestManuscriptViewportScrollFollowsCursor(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "scroll-novel")
	proj, err := storage.InitProject(dir, "Long Scene Book", "Clara", core.ProseFormatNEOHTML)
	if err != nil {
		t.Fatal(err)
	}
	chID := proj.Manifest.ChapterOrder[0]
	var paras []core.Paragraph
	for i := range 25 {
		text := strings.Repeat("word ", 6) + string(rune('A'+i)) + " unique_marker_" + string(rune('a'+i))
		paras = append(paras, core.Paragraph{
			Index:     i,
			HTML:      "<p>" + text + "</p>",
			PlainText: text,
		})
	}
	if _, err := proj.SaveChapter(chID, []core.Scene{{
		ID:          chID + "#s1",
		ChapterID:   chID,
		ChapterNum:  1,
		SceneInChap: 1,
		GlobalNum:   1,
		Title:       "Long Chapter",
		Paragraphs:  paras,
	}}); err != nil {
		t.Fatal(err)
	}
	reopened, err := storage.OpenProject(dir)
	if err != nil {
		t.Fatal(err)
	}
	snap, err := studio.BuildDataSnapshot(reopened, false)
	if err != nil {
		t.Fatal(err)
	}
	if snap.DiskStamp == "" {
		t.Fatal("expected non-empty DiskStamp on snapshot")
	}

	m := studio.NewModel(snap, studio.Options{
		View:   studio.ViewManuscript,
		Width:  90,
		Height: 16,
	})
	topFrame := studio.RenderFrame(snap, m.State())
	if !strings.Contains(topFrame, "unique_marker_a") {
		t.Fatalf("expected first paragraph visible at top:\n%s", topFrame)
	}
	if strings.Contains(topFrame, "unique_marker_w") {
		t.Fatalf("did not expect paragraph 22 visible before scrolling down:\n%s", topFrame)
	}

	// Move cursor down 12 paragraphs to middle of scene -> active paragraph stays vertically centered
	// with both earlier and later paragraphs visible around it!
	for range 12 {
		m.Update(tea.KeyPressMsg{Code: 'j', Text: "j"})
	}
	midSt := m.State()
	if midSt.ParaIdx != 12 || midSt.ScrollOffset == 0 {
		t.Fatalf("expected ParaIdx=12 and positive ScrollOffset in middle of scene, got ParaIdx=%d ScrollOffset=%d",
			midSt.ParaIdx, midSt.ScrollOffset)
	}
	midFrame := ansi.Strip(studio.RenderFrame(snap, midSt))
	if !strings.Contains(midFrame, "unique_marker_l") || !strings.Contains(midFrame, "unique_marker_m") ||
		!strings.Contains(midFrame, "unique_marker_n") {
		t.Fatalf("expected preceding (l), active (m), and following (n) paragraphs around vertical center:\n%s",
			midFrame)
	}
	var cursorY, firstY, lastY int
	midLines := strings.Split(midFrame, "\n")
	for i, line := range midLines {
		if strings.Contains(line, "unique_marker_l") {
			firstY = i
		}
		if strings.Contains(line, "unique_marker_m") {
			cursorY = i
		}
		if strings.Contains(line, "unique_marker_n") {
			lastY = i
		}
	}
	if firstY >= cursorY || cursorY >= lastY {
		t.Fatalf("expected centered cursor between surrounding paragraphs (first=%d cursor=%d last=%d):\n%s",
			firstY, cursorY, lastY, midFrame)
	}

	// Move cursor down 10 more paragraphs to 22 -> viewport reaches near bottom edge!
	for range 10 {
		m.Update(tea.KeyPressMsg{Code: 'j', Text: "j"})
	}
	st := m.State()
	if st.ParaIdx != 22 || st.ScrollOffset == 0 {
		t.Fatalf("expected ParaIdx=22 and positive ScrollOffset, got ParaIdx=%d ScrollOffset=%d",
			st.ParaIdx, st.ScrollOffset)
	}
	scrolledFrame := studio.RenderFrame(snap, st)
	if !strings.Contains(scrolledFrame, "unique_marker_w") {
		t.Fatalf("expected active paragraph 22 visible after scrolling down:\n%s", scrolledFrame)
	}
	if !strings.Contains(scrolledFrame, "¶ 23/25") {
		t.Fatalf("expected scroll progress indicator for active paragraph:\n%s", scrolledFrame)
	}

	// Move back to top via Home key -> paragraph 0 visible again and ScrollOffset resets.
	m.Update(tea.KeyPressMsg{Code: tea.KeyHome})
	homeSt := m.State()
	if homeSt.ParaIdx != 0 || homeSt.ScrollOffset != 0 {
		t.Fatalf("expected Home key to reset ParaIdx and ScrollOffset to 0, got %+v", homeSt)
	}
}

func TestSearchInputAndHelpBubbles(t *testing.T) {
	t.Parallel()
	proj := setupStudioProject(t)
	snap, err := studio.BuildDataSnapshot(proj, false)
	if err != nil {
		t.Fatal(err)
	}

	m := studio.NewModel(snap, studio.Options{
		View:   studio.ViewManuscript,
		Width:  96,
		Height: 24,
	})

	// Activate Search textinput with '/', type "Black", press Enter.
	m.Update(tea.KeyPressMsg{Code: '/', Text: "/"})
	if !m.State().SearchInputActive {
		t.Fatal("expected SearchInputActive after pressing '/'")
	}
	for _, r := range "Black" {
		m.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
	if m.State().SearchQuery != "Black" {
		t.Fatalf("expected SearchQuery=%q via textinput widget, got %q", "Black", m.State().SearchQuery)
	}
	m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if m.State().SearchInputActive {
		t.Fatal("expected Enter to blur SearchInputActive")
	}

	// Toggle expanded Bubbles help view with '?'.
	m.Update(tea.KeyPressMsg{Code: '?', Text: "?"})
	if !m.State().ShowFullHelp {
		t.Fatal("expected ShowFullHelp=true after '?'")
	}
	frame := studio.RenderFrame(snap, m.State())
	if !strings.Contains(frame, "Blackwood Station") {
		t.Fatalf("expected search results in rendered frame:\n%s", frame)
	}
}

func setupMultiChapterStudioProject(t *testing.T) *storage.Project {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "multi-chap-novel")
	proj, err := storage.InitProject(dir, "Chronicles of Copper", "Clara", core.ProseFormatNEOHTML)
	if err != nil {
		t.Fatal(err)
	}
	ch1ID := proj.Manifest.ChapterOrder[0]
	proj.Manifest.ChapterTitles[ch1ID] = "First Chapter"
	ch2ID, err := proj.CreateChapter("Second Chapter", "")
	if err != nil {
		t.Fatal(err)
	}
	_ = proj.SaveManifest()

	mkParas := func(tag string, count int) []core.Paragraph {
		out := make([]core.Paragraph, 0, count)
		for i := range count {
			txt := tag + "_para_" + string(rune('a'+i)) + " " + strings.Repeat("clockwork gears turning ", 4)
			out = append(out, core.Paragraph{
				Index:     i,
				HTML:      "<p>" + txt + "</p>",
				PlainText: txt,
			})
		}
		return out
	}

	if _, err := proj.SaveChapter(ch1ID, []core.Scene{
		{
			ID: ch1ID + "#s1", ChapterID: ch1ID, ChapterNum: 1, SceneInChap: 1,
			GlobalNum: 1, Title: "Ch1 Sc1", Paragraphs: mkParas("c1s1", 6),
		},
		{
			ID: ch1ID + "#s2", ChapterID: ch1ID, ChapterNum: 1, SceneInChap: 2,
			GlobalNum: 2, Title: "Ch1 Sc2", Paragraphs: mkParas("c1s2", 4),
		},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := proj.SaveChapter(ch2ID, []core.Scene{
		{
			ID: ch2ID + "#s1", ChapterID: ch2ID, ChapterNum: 2, SceneInChap: 1,
			GlobalNum: 3, Title: "Ch2 Sc1", Paragraphs: mkParas("c2s1", 5),
		},
		{
			ID: ch2ID + "#s2", ChapterID: ch2ID, ChapterNum: 2, SceneInChap: 2,
			GlobalNum: 4, Title: "Ch2 Sc2", Paragraphs: mkParas("c2s2", 5),
		},
	}); err != nil {
		t.Fatal(err)
	}

	reopened, err := storage.OpenProject(dir)
	if err != nil {
		t.Fatal(err)
	}
	return reopened
}

func TestWideTerminalCenteringColumnWidthsMultiProgressAndNavigation(t *testing.T) {
	t.Parallel()
	if w, err := studio.ParseColumnWidth("80"); err != nil || w != studio.ColWidth80 {
		t.Fatalf("ParseColumnWidth(80) got %d, %v", w, err)
	}
	if w, err := studio.ParseColumnWidth("120"); err != nil || w != studio.ColWidth120 {
		t.Fatalf("ParseColumnWidth(120) got %d, %v", w, err)
	}
	if w, err := studio.ParseColumnWidth("full"); err != nil || w != studio.ColWidthFull {
		t.Fatalf("ParseColumnWidth(full) got %d, %v", w, err)
	}
	if w, err := studio.ParseColumnWidth("96"); err != nil || w != 96 {
		t.Fatalf("ParseColumnWidth(96) got %d, %v", w, err)
	}
	if _, err := studio.ParseColumnWidth("bogus"); err == nil {
		t.Fatal("expected ParseColumnWidth error for invalid input")
	}

	proj := setupMultiChapterStudioProject(t)
	snap, err := studio.BuildDataSnapshot(proj, false)
	if err != nil {
		t.Fatal(err)
	}

	m := studio.NewModel(snap, studio.Options{
		View:        studio.ViewManuscript,
		Width:       160,
		Height:      24,
		ColumnWidth: studio.ColWidth80,
	})

	// Wide terminal: dividers span full 160 chars while centered prose has left padding (~40 cols).
	frame := studio.RenderFrame(snap, m.State())
	for _, want := range []string{"Sc 1.1", "Ch 1/2", "Act I", "Novel", "col:80c"} {
		if !strings.Contains(frame, want) {
			t.Fatalf("expected %q in wide frame:\n%s", want, frame)
		}
	}
	lines := strings.Split(frame, "\n")
	if lipgloss.Width(lines[2]) != 160 {
		t.Fatalf("expected full-width 160-col divider, got width %d line=%q", lipgloss.Width(lines[2]), lines[2])
	}
	var proseLine string
	for _, ln := range lines {
		plain := ansi.Strip(ln)
		if strings.Contains(plain, "c1s1_para_a") {
			proseLine = plain
			break
		}
	}
	if proseLine == "" {
		t.Fatalf("expected c1s1_para_a in wide frame:\n%s", frame)
	}
	leadSpaces := len(proseLine) - len(strings.TrimLeft(proseLine, " "))
	if leadSpaces < 30 {
		t.Fatalf("expected centered 80-col prose inside 160-col terminal (leadSpaces=%d): %q", leadSpaces, proseLine)
	}

	// Cycle column widths: 80 -> 120 -> full -> 80, plus +/- manual adjustment.
	m.Update(tea.KeyPressMsg{Code: 'w', Text: "w"})
	if m.State().ColumnWidth != studio.ColWidth120 {
		t.Fatalf("expected ColWidth120 after 'w', got %d", m.State().ColumnWidth)
	}
	m.Update(tea.KeyPressMsg{Code: 'w', Text: "w"})
	if m.State().ColumnWidth != studio.ColWidthFull {
		t.Fatalf("expected ColWidthFull after second 'w', got %d", m.State().ColumnWidth)
	}
	m.Update(tea.KeyPressMsg{Code: 'w', Text: "w"})
	if m.State().ColumnWidth != studio.ColWidth80 {
		t.Fatalf("expected ColWidth80 after third 'w', got %d", m.State().ColumnWidth)
	}
	m.Update(tea.KeyPressMsg{Code: '+', Text: "+"})
	if m.State().ColumnWidth != 90 {
		t.Fatalf("expected ColWidth=90 after '+', got %d", m.State().ColumnWidth)
	}
	m.Update(tea.KeyPressMsg{Code: '-', Text: "-"})
	if m.State().ColumnWidth != 80 {
		t.Fatalf("expected ColWidth=80 after '-', got %d", m.State().ColumnWidth)
	}

	// Chapter, Act, Novel Start/End, and Line scroll shortcuts.
	m.Update(tea.KeyPressMsg{Code: 'N', Text: "N"})
	if m.State().SceneIdx != 2 {
		t.Fatalf("expected 'N' to jump to chapter 2 first scene (idx 2), got %d", m.State().SceneIdx)
	}
	m.Update(tea.KeyPressMsg{Code: 'P', Text: "P"})
	if m.State().SceneIdx != 0 {
		t.Fatalf("expected 'P' to jump back to chapter 1 first scene (idx 0), got %d", m.State().SceneIdx)
	}
	m.Update(tea.KeyPressMsg{Code: ')', Text: ")"})
	if m.State().SceneIdx != 1 {
		t.Fatalf("expected ')' to jump to Act II (scene idx 1), got %d", m.State().SceneIdx)
	}
	m.Update(tea.KeyPressMsg{Code: ')', Text: ")"})
	if m.State().SceneIdx != 3 {
		t.Fatalf("expected second ')' to jump to Act III (scene idx 3), got %d", m.State().SceneIdx)
	}
	m.Update(tea.KeyPressMsg{Code: '(', Text: "("})
	if m.State().SceneIdx != 1 {
		t.Fatalf("expected '(' to return to Act II (scene idx 1), got %d", m.State().SceneIdx)
	}
	m.Update(tea.KeyPressMsg{Code: 'G', Text: "G"})
	if m.State().SceneIdx != 3 || m.State().ParaIdx != 4 {
		t.Fatalf("expected 'G' to jump to end of novel (3, 4), got (%d, %d)", m.State().SceneIdx, m.State().ParaIdx)
	}
	m.Update(tea.KeyPressMsg{Code: 'g', Text: "g"})
	if m.State().SceneIdx != 0 || m.State().ParaIdx != 0 {
		t.Fatalf("expected 'g' to jump back to start of novel (0, 0), got (%d, %d)",
			m.State().SceneIdx, m.State().ParaIdx)
	}
	m.Update(tea.KeyPressMsg{Code: 'j', Mod: tea.ModCtrl})
	if m.State().ScrollOffset != 1 {
		t.Fatalf("expected Ctrl+J to scroll viewport down 1 line, got ScrollOffset=%d", m.State().ScrollOffset)
	}

	// Quick-Jump ('J') bar: jump to 2.2, then p3, then ch1, then start.
	sendJump := func(spec string) {
		m.Update(tea.KeyPressMsg{Code: 'J', Text: "J"})
		if !m.State().JumpInputActive {
			t.Fatal("expected JumpInputActive after 'J'")
		}
		for _, r := range spec {
			m.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
		}
		m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	}
	sendJump("2.2")
	if m.State().SceneIdx != 3 || m.State().ParaIdx != 0 {
		t.Fatalf("expected Quick-Jump '2.2' to land at scene 3 para 0, got (%d, %d)",
			m.State().SceneIdx, m.State().ParaIdx)
	}
	sendJump("p3")
	if m.State().SceneIdx != 3 || m.State().ParaIdx != 2 {
		t.Fatalf("expected Quick-Jump 'p3' to land at scene 3 para 2, got (%d, %d)",
			m.State().SceneIdx, m.State().ParaIdx)
	}
	sendJump("start")
	if m.State().SceneIdx != 0 || m.State().ParaIdx != 0 {
		t.Fatalf("expected Quick-Jump 'start' to land at (0, 0), got (%d, %d)",
			m.State().SceneIdx, m.State().ParaIdx)
	}
}

func TestCustomKeybindingsFromConfig(t *testing.T) {
	t.Parallel()
	proj := setupStudioProject(t)
	err := storage.SaveConfigFile(storage.ProjectConfigPath(proj.Root), core.LocalConfig{
		Studio: core.StudioConfig{
			ColumnWidth: "120",
			Keybindings: map[string][]string{
				"edit":        {"f9"},
				"add_comment": {"M"},
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	reopened, err := storage.OpenProject(proj.Root)
	if err != nil {
		t.Fatal(err)
	}
	snap, err := studio.BuildDataSnapshot(reopened, false)
	if err != nil {
		t.Fatal(err)
	}

	m := studio.NewModel(snap, studio.Options{View: studio.ViewManuscript, Width: 140, Height: 30})
	if m.State().ColumnWidth != studio.ColWidth120 {
		t.Fatalf("expected config ColumnWidth=120, got %d", m.State().ColumnWidth)
	}
	// Old default 'E' should no longer enter edit mode once overridden in config.
	m.Update(tea.KeyPressMsg{Code: 'E', Text: "E"})
	if m.State().EditMode != studio.EditNone {
		t.Fatalf("expected overridden 'E' not to trigger edit mode, got %v", m.State().EditMode)
	}
	// Custom F9 key enters edit mode, Esc exits cleanly.
	m.Update(tea.KeyPressMsg{Code: tea.KeyF9})
	if m.State().EditMode != studio.EditParagraph {
		t.Fatalf("expected custom F9 to enter EditParagraph, got %v", m.State().EditMode)
	}
	m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	if m.State().EditMode != studio.EditNone {
		t.Fatalf("expected Esc to exit edit mode, got %v", m.State().EditMode)
	}
	// Non-overridden defaults like 'j' continue to work.
	m.Update(tea.KeyPressMsg{Code: 'j', Text: "j"})
	if m.State().ParaIdx != 1 {
		t.Fatalf("expected default 'j' to move ParaIdx to 1, got %d", m.State().ParaIdx)
	}
}

func TestBibleLinkedEntitiesGraphNavigation(t *testing.T) {
	t.Parallel()
	proj := setupStudioProject(t)
	snap, err := studio.BuildDataSnapshot(proj, false)
	if err != nil {
		t.Fatal(err)
	}
	links := snap.LinkedEntitiesForNote("char-clara")
	if len(links) < 2 {
		t.Fatalf("expected at least 2 linked entities (Julian + Blackwood Station) for Clara, got %+v", links)
	}

	m := studio.NewModel(snap, studio.Options{
		View: studio.ViewBible,
		Note: "char-clara",
	})
	claraIdx := m.State().NoteIdx
	// Press Enter -> jump to first linked entity (Julian).
	m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if snap.Notes[m.State().NoteIdx].ID != "char-julian" {
		t.Fatalf("expected jump to char-julian, got %s", snap.Notes[m.State().NoteIdx].ID)
	}
	// Press Backspace -> return to Clara.
	m.Update(tea.KeyPressMsg{Code: tea.KeyBackspace})
	if m.State().NoteIdx != claraIdx {
		t.Fatalf("expected Backspace to return to Clara idx %d, got %d", claraIdx, m.State().NoteIdx)
	}
	// Press ']' to select second linked entity (Blackwood Station), Enter to jump there.
	m.Update(tea.KeyPressMsg{Code: ']', Text: "]"})
	m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if snap.Notes[m.State().NoteIdx].ID != "loc-blackwood" {
		t.Fatalf("expected jump to loc-blackwood, got %s", snap.Notes[m.State().NoteIdx].ID)
	}
}

func TestStudioProseEditingFormattingAndHumanAttribution(t *testing.T) {
	t.Parallel()
	proj := setupStudioProject(t)
	snap, err := studio.BuildDataSnapshot(proj, false)
	if err != nil {
		t.Fatal(err)
	}

	// Paragraph 1 in Scene 0 starts as AI-attributed; edit it via 'E' + formatting + Ctrl+S.
	m := studio.NewModel(snap, studio.Options{
		View:    studio.ViewManuscript,
		ParaIdx: 1,
		Width:   110,
		Height:  30,
	})
	m.Update(tea.KeyPressMsg{Code: 'E', Text: "E"})
	if m.State().EditMode != studio.EditParagraph {
		t.Fatalf("expected EditParagraph after pressing 'E', got %v", m.State().EditMode)
	}
	// Revise the existing AI sentence in-place (replace trailing period so shingle match triggers human_edited_ai).
	m.Update(tea.KeyPressMsg{Code: tea.KeyBackspace})
	m.Update(tea.KeyPressMsg{Code: ' ', Text: " "})
	m.Update(tea.KeyPressMsg{Code: 'b', Mod: tea.ModCtrl})
	for _, r := range "Human" {
		m.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
	m.Update(tea.KeyPressMsg{Code: 'b', Mod: tea.ModCtrl})
	m.Update(tea.KeyPressMsg{Code: ' ', Text: " "})
	m.Update(tea.KeyPressMsg{Code: 'i', Mod: tea.ModAlt})
	for _, r := range "revision." {
		m.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
	m.Update(tea.KeyPressMsg{Code: 'i', Mod: tea.ModAlt})
	m.Update(tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl})
	if m.State().EditMode != studio.EditNone {
		t.Fatalf("expected EditMode reset after Ctrl+S save, got %v", m.State().EditMode)
	}

	// Insert a brand-new paragraph below via 'o' and save -> classified as pure human prose.
	m.Update(tea.KeyPressMsg{Code: 'o', Text: "o"})
	if m.State().EditMode != studio.EditInsertBelow {
		t.Fatalf("expected EditInsertBelow after 'o', got %v", m.State().EditMode)
	}
	for _, r := range "Brass chimes echoed across the tracks." {
		m.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
	m.Update(tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl})

	reopened, err := storage.OpenProject(proj.Root)
	if err != nil {
		t.Fatal(err)
	}
	chapters, err := reopened.LoadAllChapters()
	if err != nil {
		t.Fatal(err)
	}
	sc0 := chapters[0].Scenes[0]
	if len(sc0.Paragraphs) != 3 {
		t.Fatalf("expected 3 paragraphs after insert, got %d", len(sc0.Paragraphs))
	}
	if !strings.Contains(sc0.Paragraphs[1].HTML, "<strong>Human</strong>") ||
		!strings.Contains(sc0.Paragraphs[1].HTML, "<em>revision.</em>") {
		t.Fatalf("expected bold/italic HTML tags persisted in para 1, got %q", sc0.Paragraphs[1].HTML)
	}
	frame := studio.RenderFrame(snap, m.State())
	if strings.Contains(frame, "<strong>") || strings.Contains(frame, "<em>") {
		t.Fatalf("expected reader view to strip HTML tags even on styled prose:\n%s", frame)
	}

	rep, err := attribution.AnalyzeProject(reopened)
	if err != nil {
		t.Fatal(err)
	}
	if rep.Overall.HumanEditedAIWords == 0 || rep.Overall.HumanWords == 0 {
		t.Fatalf("expected human and human_edited_ai attribution from studio edits, got %+v", rep.Overall)
	}
	snaps, err := snapshot.ListSnapshots(reopened)
	if err != nil || len(snaps) == 0 {
		t.Fatalf("expected studio safety snapshot created on first save, got %+v err=%v", snaps, err)
	}
}

func TestStudioCommentsAndBibleOutlineEditing(t *testing.T) {
	t.Parallel()
	proj := setupStudioProject(t)
	snap, err := studio.BuildDataSnapshot(proj, false)
	if err != nil {
		t.Fatal(err)
	}

	m := studio.NewModel(snap, studio.Options{
		View:    studio.ViewManuscript,
		ParaIdx: 0,
		Width:   110,
		Height:  30,
	})
	// Add paragraph comment via 'C'.
	m.Update(tea.KeyPressMsg{Code: 'C', Text: "C"})
	for _, r := range "todo:Tighten opening image" {
		m.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
	m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})

	// Move to paragraph 1 (has Bob's sync_conflict) and resolve it via 'R'.
	m.Update(tea.KeyPressMsg{Code: 'j', Text: "j"})
	m.Update(tea.KeyPressMsg{Code: 'R', Text: "R"})

	reopened, err := storage.OpenProject(proj.Root)
	if err != nil {
		t.Fatal(err)
	}
	allCmts, err := comments.LoadComments(reopened)
	if err != nil {
		t.Fatal(err)
	}
	openTodos := comments.FilterComments(allCmts, "", "", core.CommentOpen, "todo")
	if len(openTodos) != 1 || openTodos[0].Body != "Tighten opening image" {
		t.Fatalf("expected added open todo comment, got %+v", allCmts)
	}
	openConflicts := comments.FilterComments(allCmts, "", "", core.CommentOpen, "sync_conflict")
	if len(openConflicts) != 0 {
		t.Fatalf("expected sync_conflict to be resolved, got %+v", openConflicts)
	}

	// Switch to Bible view -> create new note via 'S' -> save body via Ctrl+S.
	m.Update(tea.KeyPressMsg{Code: '2', Text: "2"})
	m.Update(tea.KeyPressMsg{Code: 'S', Text: "S"})
	for _, r := range "location:Clocktower Vault" {
		m.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
	m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if m.State().EditMode != studio.EditBibleNote {
		t.Fatalf("expected EditBibleNote opened for newly created note, got %v", m.State().EditMode)
	}
	for _, r := range "Secret brass vault below platform 9." {
		m.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
	m.Update(tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl})

	g, err := bible.LoadGraph(reopened)
	if err != nil {
		t.Fatal(err)
	}
	if n, ok := bible.ResolveNote(g, "Clocktower Vault"); !ok || !strings.Contains(n.Body, "brass vault") {
		t.Fatalf("expected created/edited note in Bible graph, ok=%v note=%+v", ok, n)
	}

	// Switch to Outline view -> edit scene sheet via 'E' -> save.
	m.Update(tea.KeyPressMsg{Code: '3', Text: "3"})
	m.Update(tea.KeyPressMsg{Code: 'E', Text: "E"})
	if m.State().EditMode != studio.EditSceneSheet {
		t.Fatalf("expected EditSceneSheet in Outline view, got %v", m.State().EditMode)
	}
	m.Update(tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl})
	if m.State().EditMode != studio.EditNone {
		t.Fatalf("expected EditNone after saving scene sheet, got %v", m.State().EditMode)
	}
}

func TestBibleFormScrollFilterAndCollapsibleLinks(t *testing.T) {
	t.Parallel()
	proj := setupStudioProject(t)
	g, err := bible.LoadGraph(proj)
	if err != nil {
		t.Fatal(err)
	}
	longLines := make([]string, 0, 20)
	for i := range 20 {
		longLines = append(longLines, "Biographical dossier line "+string(rune('A'+i))+" on Clara's guild work.")
	}
	_, err = bible.UpsertNote(proj, g, core.Note{
		ID:      "char-clara",
		Type:    core.NoteTypeCharacter,
		Title:   "Clara",
		Aliases: []string{"Watchmaker"},
		Fields:  map[string]string{"role": "Protagonist", "occupation": "Master Horologist"},
		Body:    strings.Join(longLines, "\n"),
	})
	if err != nil {
		t.Fatal(err)
	}
	reopened, err := storage.OpenProject(proj.Root)
	if err != nil {
		t.Fatal(err)
	}
	snap, err := studio.BuildDataSnapshot(reopened, false)
	if err != nil {
		t.Fatal(err)
	}

	m := studio.NewModel(snap, studio.Options{
		View:   studio.ViewBible,
		Note:   "char-clara",
		Width:  100,
		Height: 24,
	})

	// Collapsed by default + form fields shown + scroll constrained to Height=24.
	collapsedFrame := studio.RenderFrame(snap, m.State())
	if !strings.Contains(collapsedFrame, "Role:") || !strings.Contains(collapsedFrame, "Protagonist") ||
		!strings.Contains(collapsedFrame, "Form Fields") {
		t.Fatalf("expected archetype form fields in Bible frame:\n%s", collapsedFrame)
	}
	// Expand links with 'x'.
	m.Update(tea.KeyPressMsg{Code: 'x', Text: "x"})
	if !m.State().BibleLinksExpanded {
		t.Fatal("expected BibleLinksExpanded=true after pressing 'x'")
	}
	// Scroll Bible form down with Ctrl+J and PgDn.
	m.Update(tea.KeyPressMsg{Code: 'j', Mod: tea.ModCtrl})
	if m.State().BibleScrollOffset != 1 {
		t.Fatalf("expected BibleScrollOffset=1 after Ctrl+J, got %d", m.State().BibleScrollOffset)
	}
	m.Update(tea.KeyPressMsg{Code: tea.KeyPgDown})
	if m.State().BibleScrollOffset <= 1 {
		t.Fatalf("expected PgDn to scroll Bible form further down, got %d", m.State().BibleScrollOffset)
	}
	for range 4 {
		m.Update(tea.KeyPressMsg{Code: tea.KeyPgDown})
	}
	scrolledFrame := studio.RenderFrame(snap, m.State())
	if !strings.Contains(scrolledFrame, "▾ Relationships:") {
		t.Fatalf("expected expanded relationships visible after scrolling down:\n%s", scrolledFrame)
	}

	// Filter Bible notes in-place via '/' -> "Blackwood" -> narrows selection to loc-blackwood.
	m.Update(tea.KeyPressMsg{Code: '/', Text: "/"})
	if !m.State().BibleFilterActive {
		t.Fatal("expected BibleFilterActive after pressing '/' in Bible view")
	}
	for _, r := range "Blackwood" {
		m.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
	m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if snap.Notes[m.State().NoteIdx].ID != "loc-blackwood" {
		t.Fatalf("expected filtered selection to snap to loc-blackwood, got %s", snap.Notes[m.State().NoteIdx].ID)
	}
	// Clear filter with '/' then Esc.
	m.Update(tea.KeyPressMsg{Code: '/', Text: "/"})
	m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	if m.State().BibleFilter != "" {
		t.Fatalf("expected Esc on filter bar to clear BibleFilter, got %q", m.State().BibleFilter)
	}
}

func TestBibleAndSceneSheetHuhFormEditing(t *testing.T) {
	t.Parallel()
	proj := setupStudioProject(t)
	reopened, err := storage.OpenProject(proj.Root)
	if err != nil {
		t.Fatal(err)
	}
	snap, err := studio.BuildDataSnapshot(reopened, false)
	if err != nil {
		t.Fatal(err)
	}

	m := studio.NewModel(snap, studio.Options{
		View:   studio.ViewBible,
		Note:   "char-clara",
		Width:  110,
		Height: 28,
	})

	// Press 'E' -> opens interactive huh form with entity fields & widgets.
	m.Update(tea.KeyPressMsg{Code: 'E', Text: "E"})
	if m.State().EditMode != studio.EditBibleNote {
		t.Fatalf("expected EditBibleNote, got %v", m.State().EditMode)
	}
	edView := m.State().EditorView
	for _, want := range []string{
		"Title:", "Canonical display name", "Type:", "Entity archetype", "Aliases:", "Context Aliases:",
	} {
		if !strings.Contains(edView, want) {
			t.Fatalf("expected huh form widget/description %q in EditorView:\n%s", want, edView)
		}
	}

	// Tab to Inject Confirm (title -> type -> aliases -> context_aliases -> inject = 4 Tabs) and toggle Yes.
	for range 4 {
		m.Update(tea.KeyPressMsg{Code: tea.KeyTab})
	}
	if !strings.Contains(m.State().EditorView, "Inject in AI Context:") ||
		!strings.Contains(m.State().EditorView, "Always include this entity") {
		t.Fatalf("expected Inject field description after scrolling via Tab:\n%s", m.State().EditorView)
	}
	m.Update(tea.KeyPressMsg{Code: tea.KeyRight})

	// Step inject -> role -> occupation -> appearance (3 Tabs).
	for range 3 {
		m.Update(tea.KeyPressMsg{Code: tea.KeyTab})
	}
	if !strings.Contains(m.State().EditorView, "Defining physical traits") {
		t.Fatalf("expected Appearance field description in EditorView:\n%s", m.State().EditorView)
	}
	for _, r := range "Brass monocle" {
		m.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
	m.Update(tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl})
	if m.State().EditMode != studio.EditNone {
		t.Fatalf("expected EditNone after saving huh form, got %v", m.State().EditMode)
	}

	reloaded, err := storage.OpenProject(proj.Root)
	if err != nil {
		t.Fatal(err)
	}
	g, err := bible.LoadGraph(reloaded)
	if err != nil {
		t.Fatal(err)
	}
	clara, ok := bible.ResolveNote(g, "char-clara")
	if !ok {
		t.Fatal("expected char-clara in reloaded graph")
	}
	if !clara.InjectInContext || clara.Fields["appearance"] != "Brass monocle" {
		t.Fatalf(
			"expected huh form changes persisted on disk, got inject=%v fields=%+v",
			clara.InjectInContext, clara.Fields,
		)
	}

	// Switch to Outline view -> press 'E' -> edit POV field -> Ctrl+S.
	m.Update(tea.KeyPressMsg{Code: '3', Text: "3"})
	m.Update(tea.KeyPressMsg{Code: 'E', Text: "E"})
	if m.State().EditMode != studio.EditSceneSheet {
		t.Fatalf("expected EditSceneSheet in Outline view, got %v", m.State().EditMode)
	}
	if !strings.Contains(m.State().EditorView, "Scene Title:") || !strings.Contains(m.State().EditorView, "Status:") {
		t.Fatalf("expected scene sheet huh form fields, got:\n%s", m.State().EditorView)
	}
	// Step title -> status -> pov (2 Tabs), enter "Clara", save with Ctrl+S.
	for range 2 {
		m.Update(tea.KeyPressMsg{Code: tea.KeyTab})
	}
	for _, r := range "Clara" {
		m.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
	m.Update(tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl})
	sheets, err := reloaded.LoadSceneSheets(snap.Scenes[0].ChapterID)
	if err != nil || len(sheets) == 0 {
		t.Fatalf("expected saved scene sheets, got %+v err=%v", sheets, err)
	}
	if !strings.Contains(sheets[0].POV, "Clara") {
		t.Fatalf("expected updated POV from huh form, got %q", sheets[0].POV)
	}

	// Verify Bible read mode and EditBibleNote form mode fill full terminal height with a single-line footer.
	for _, height := range []int{24, 42} {
		readSt := m.State()
		readSt.View = studio.ViewBible
		readSt.EditMode = studio.EditNone
		readSt.Width = 120
		readSt.Height = height
		readFrame := studio.RenderFrame(snap, readSt)
		if got := strings.Count(readFrame, "\n") + 1; got != height {
			t.Fatalf("expected read Bible frame at height=%d to fill full height, got %d lines", height, got)
		}
		if !strings.Contains(readFrame, "cadence, diction") {
			t.Fatalf("expected helpful placeholder hints inside empty read Bible form slots:\n%s", readFrame)
		}

		tallModel := studio.NewModel(snap, studio.Options{
			View:   studio.ViewBible,
			Note:   "char-clara",
			Width:  120,
			Height: height,
		})
		tallModel.Update(tea.KeyPressMsg{Code: 'E', Text: "E"})
		formFrame := studio.RenderFrame(snap, tallModel.State())
		lines := strings.Split(formFrame, "\n")
		if len(lines) != height {
			t.Fatalf("expected EditBibleNote frame at height=%d to fill full height, got %d lines", height, len(lines))
		}
		if !strings.Contains(lines[len(lines)-1], "Ctrl+S: Save Form") {
			t.Fatalf("expected single-line footer at bottom line, got %q", lines[len(lines)-1])
		}
	}
}

func TestQuickReviewModeTaggingNavigationAndSideMargin(t *testing.T) {
	t.Parallel()
	proj := setupStudioProject(t)
	snap, err := studio.BuildDataSnapshot(proj, false)
	if err != nil {
		t.Fatal(err)
	}

	m := studio.NewModel(snap, studio.Options{
		View:        studio.ViewManuscript,
		ColumnWidth: studio.ColWidth80,
		Width:       132,
		Height:      28,
	})

	// Enter Quick Review mode via 'v', tag para 0 SLOW ('s'), move to para 1, tag CONFUSING ('u') + CLUNKY ('y').
	m.Update(tea.KeyPressMsg{Code: 'v', Text: "v"})
	if !m.State().QuickReview {
		t.Fatal("expected QuickReview=true after pressing 'v'")
	}
	m.Update(tea.KeyPressMsg{Code: 's', Text: "s"})
	m.Update(tea.KeyPressMsg{Code: 'j', Text: "j"})
	m.Update(tea.KeyPressMsg{Code: 'u', Text: "u"})
	m.Update(tea.KeyPressMsg{Code: 'y', Text: "y"})

	// Wide terminal (Width=132, ColWidth=80): tags appear in right side margin aligned with tagged paragraph lines.
	wideFrame := studio.RenderFrame(nil, m.State())
	_ = wideFrame
	reloaded, err := storage.OpenProject(proj.Root)
	if err != nil {
		t.Fatal(err)
	}
	freshSnap, err := studio.BuildDataSnapshot(reloaded, false)
	if err != nil {
		t.Fatal(err)
	}
	if freshSnap.ReviewTags["SLOW"] != 1 || freshSnap.ReviewTags["CONFUSING"] != 1 ||
		freshSnap.ReviewTags["CLUNKY"] != 1 {
		t.Fatalf("expected 1 each of SLOW/CONFUSING/CLUNKY, got %+v", freshSnap.ReviewTags)
	}

	st := m.State()
	st.Width = 132
	st.Height = 28
	st.ColumnWidth = studio.ColWidth80
	wideRendered := studio.RenderFrame(freshSnap, st)
	if !strings.Contains(wideRendered, "QUICK REVIEW") {
		t.Fatalf("expected QUICK REVIEW bar in wide frame:\n%s", wideRendered)
	}
	foundSideAligned := false
	for line := range strings.SplitSeq(wideRendered, "\n") {
		if strings.Contains(line, "bell tolled") && strings.Contains(line, "SLOW") {
			foundSideAligned = true
			break
		}
	}
	if !foundSideAligned {
		t.Fatalf("expected SLOW tag aligned horizontally in right margin alongside paragraph 0:\n%s", wideRendered)
	}

	// Narrow terminal (Width=84, ColWidth=80): no room in outer margin, renders inline beneath paragraph.
	narrowSt := st
	narrowSt.Width = 84
	narrowRendered := studio.RenderFrame(freshSnap, narrowSt)
	if !strings.Contains(narrowRendered, "SLOW") || !strings.Contains(narrowRendered, "CONFUSING") {
		t.Fatalf("expected review tags rendered inline on narrow terminal:\n%s", narrowRendered)
	}

	// Navigation via ',' / '.' and Quick-Jump between tagged paragraphs.
	if m.State().ParaIdx != 1 {
		t.Fatalf("expected cursor on para 1 before PrevTag, got %d", m.State().ParaIdx)
	}
	m.Update(tea.KeyPressMsg{Code: ',', Text: ","})
	if m.State().ParaIdx != 0 {
		t.Fatalf("expected ',' PrevTag to jump to tagged para 0, got %d", m.State().ParaIdx)
	}
	m.Update(tea.KeyPressMsg{Code: '.', Text: "."})
	if m.State().ParaIdx != 1 {
		t.Fatalf("expected '.' NextTag to jump to tagged para 1, got %d", m.State().ParaIdx)
	}

	// Move back to para 0 via Quick-Jump 'slow', and para 1 via 'confusing', then clear tags via 'X'.
	if !m.ExecuteJump("slow") || m.State().ParaIdx != 0 {
		t.Fatalf("expected ExecuteJump('slow') to land on para 0, got para=%d", m.State().ParaIdx)
	}
	if !m.ExecuteJump("confusing") || m.State().ParaIdx != 1 {
		t.Fatalf("expected ExecuteJump('confusing') to land on para 1, got para=%d", m.State().ParaIdx)
	}
	m.Update(tea.KeyPressMsg{Code: 'X', Text: "X"})

	items, _, err := comments.ListReviewTags(reloaded, "", "", "", false)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || items[0].Tag != core.ReviewTagSlow {
		t.Fatalf("expected only SLOW tag left after clearing para 1, got %+v", items)
	}
}

func TestSideMarginLayersAndZenMode(t *testing.T) {
	t.Parallel()
	proj := setupStudioProject(t)
	if _, err := comments.SetReviewTag(
		proj, proj.Manifest.ChapterOrder[0]+"#s1", 0, core.ReviewTagSlow, "Clara", "Pacing check",
	); err != nil {
		t.Fatal(err)
	}
	reloaded, err := storage.OpenProject(proj.Root)
	if err != nil {
		t.Fatal(err)
	}
	snap, err := studio.BuildDataSnapshot(reloaded, false)
	if err != nil {
		t.Fatal(err)
	}

	m := studio.NewModel(snap, studio.Options{
		View:        studio.ViewManuscript,
		ColumnWidth: studio.ColWidth80,
		Width:       148,
		Height:      28,
	})
	// Enable attribution layer via 'a' alongside default comments ('c') + tags ('t').
	m.Update(tea.KeyPressMsg{Code: 'a', Text: "a"})
	st := m.State()
	if !studio.HasLayer(st.Layers, studio.LayerAttribution) ||
		!studio.HasLayer(st.Layers, studio.LayerComments) ||
		!studio.HasLayer(st.Layers, studio.LayerTags) {
		t.Fatalf("expected tags, comments, attribution layers enabled, got %v", st.Layers)
	}

	wideFrame := studio.RenderFrame(snap, st)
	hasPara0SideTag := false
	hasPara0SideAttr := false
	hasPara1SideConflict := false
	hasPara1SideAttr := false
	for rawLine := range strings.SplitSeq(wideFrame, "\n") {
		line := ansi.Strip(rawLine)
		if strings.Contains(line, "brass bell tolled") && strings.Contains(line, "SLOW") {
			hasPara0SideTag = true
		}
		if strings.Contains(line, "[H:Clara]") && !strings.Contains(line, "Chapter 1") {
			hasPara0SideAttr = true
		}
		if strings.Contains(line, "testament to winter") && strings.Contains(line, "[AI:Clara]") {
			hasPara1SideAttr = true
		}
		if strings.Contains(line, "SYNC_CONFLICT") {
			hasPara1SideConflict = true
		}
	}
	if !hasPara0SideTag || !hasPara0SideAttr || !hasPara1SideAttr || !hasPara1SideConflict {
		t.Fatalf(
			"expected tags, attribution, and comments in side margin (tag=%v attr0=%v attr1=%v conflict1=%v):\n%s",
			hasPara0SideTag, hasPara0SideAttr, hasPara1SideAttr, hasPara1SideConflict, wideFrame,
		)
	}

	// Toggle 't', 'c', 'a' independently and confirm each layer turns off cleanly.
	m.Update(tea.KeyPressMsg{Code: 't', Text: "t"})
	noTagsFrame := ansi.Strip(studio.RenderFrame(snap, m.State()))
	if strings.Contains(noTagsFrame, "SLOW") {
		t.Fatalf("expected 't' to hide SLOW tag:\n%s", noTagsFrame)
	}
	m.Update(tea.KeyPressMsg{Code: 'c', Text: "c"})
	noCommentsFrame := ansi.Strip(studio.RenderFrame(snap, m.State()))
	if strings.Contains(noCommentsFrame, "SYNC_CONFLICT") {
		t.Fatalf("expected 'c' to hide comments:\n%s", noCommentsFrame)
	}
	m.Update(tea.KeyPressMsg{Code: 'a', Text: "a"})
	noAttrFrame := ansi.Strip(studio.RenderFrame(snap, m.State()))
	if strings.Contains(noAttrFrame, "[H:Clara]") || strings.Contains(noAttrFrame, "[AI:Clara]") {
		t.Fatalf("expected 'a' to hide attribution badges:\n%s", noAttrFrame)
	}

	// Re-enable all three and verify narrow terminal renders them inline below paragraphs.
	m.Update(tea.KeyPressMsg{Code: 't', Text: "t"})
	m.Update(tea.KeyPressMsg{Code: 'c', Text: "c"})
	m.Update(tea.KeyPressMsg{Code: 'a', Text: "a"})
	narrowSt := m.State()
	narrowSt.Width = 84
	narrowFrame := ansi.Strip(studio.RenderFrame(snap, narrowSt))
	for _, want := range []string{"SLOW", "[H:Clara]", "[AI:Clara]", "SYNC_CONFLICT"} {
		if !strings.Contains(narrowFrame, want) {
			t.Fatalf("expected %q inline on narrow terminal:\n%s", want, narrowFrame)
		}
	}

	// Toggle Zen mode via 'z': removes all chrome, dividers, progress bars, drawers, and layers.
	m.Update(tea.KeyPressMsg{Code: 'z', Text: "z"})
	if !m.State().ZenMode {
		t.Fatal("expected ZenMode=true after pressing 'z'")
	}
	zenFrame := ansi.Strip(studio.RenderFrame(snap, m.State()))
	if !strings.Contains(zenFrame, "Clara walked into Blackwood Station") ||
		!strings.Contains(zenFrame, "testament to winter") {
		t.Fatalf("expected manuscript prose visible in zen mode:\n%s", zenFrame)
	}
	for _, forbidden := range []string{
		"✦ STUDIO", "Layers:", "Sc 1.1", "Chapter 1", "────",
		"SLOW", "[H:Clara]", "[AI:Clara]", "SYNC_CONFLICT", "Entities in active paragraph",
	} {
		if strings.Contains(zenFrame, forbidden) {
			t.Fatalf("expected %q stripped in zen mode:\n%s", forbidden, zenFrame)
		}
	}

	// Toggle Zen mode off via 'z' (and verify Quick-Jump "zen" as well): chrome and layers return.
	m.Update(tea.KeyPressMsg{Code: 'z', Text: "z"})
	if m.State().ZenMode {
		t.Fatal("expected ZenMode=false after second 'z'")
	}
	restoredFrame := ansi.Strip(studio.RenderFrame(snap, m.State()))
	for _, want := range []string{"✦ STUDIO", "Layers:", "Chapter 1", "SYNC_CONFLICT", "Entities in active paragraph"} {
		if !strings.Contains(restoredFrame, want) {
			t.Fatalf("expected %q restored after exiting zen mode:\n%s", want, restoredFrame)
		}
	}
	if !m.ExecuteJump("zen") || !m.State().ZenMode {
		t.Fatalf("expected ExecuteJump('zen') to toggle ZenMode ON, got %v", m.State().ZenMode)
	}

	// Zen mode + Quick Review ('v'): tags and comments display in side margin (or inline on narrow terminals) while chrome/other layers stay hidden.
	m.Update(tea.KeyPressMsg{Code: 'v', Text: "v"})
	if !m.State().QuickReview {
		t.Fatal("expected QuickReview=true inside Zen mode after pressing 'v'")
	}
	m.Update(tea.KeyPressMsg{Code: 'y', Text: "y"})
	// Pressing 'c' in Quick Review mode opens the comment prompt and adds an anchored comment.
	m.Update(tea.KeyPressMsg{Code: 'c', Text: "c"})
	if m.State().PromptMode != studio.PromptAddComment {
		t.Fatalf("expected PromptAddComment on 'c' in QuickReview, got %v", m.State().PromptMode)
	}
	for _, r := range "Check rhythm here" {
		m.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
	m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})

	reloadedZen, err := storage.OpenProject(proj.Root)
	if err != nil {
		t.Fatal(err)
	}
	zenSnap, err := studio.BuildDataSnapshot(reloadedZen, false)
	if err != nil {
		t.Fatal(err)
	}
	zenReviewWide := ansi.Strip(studio.RenderFrame(zenSnap, m.State()))
	hasSideZenTags := false
	hasSideZenComment := false
	for rawLine := range strings.SplitSeq(zenReviewWide, "\n") {
		line := ansi.Strip(rawLine)
		if strings.Contains(line, "brass bell tolled") &&
			strings.Contains(line, "SLOW") &&
			strings.Contains(line, "CLUNKY") {
			hasSideZenTags = true
		}
		if strings.Contains(line, "Check rhythm") {
			hasSideZenComment = true
		}
	}
	if !hasSideZenTags || !hasSideZenComment {
		t.Fatalf(
			"expected SLOW, CLUNKY, and comment in side margin during Zen+QuickReview (tags=%v comment=%v):\n%s",
			hasSideZenTags, hasSideZenComment, zenReviewWide,
		)
	}
	if !strings.Contains(zenReviewWide, "SYNC_CONFLICT") {
		t.Fatalf("expected comments always visible in Zen+QuickReview mode:\n%s", zenReviewWide)
	}
	for _, forbidden := range []string{
		"✦ STUDIO", "Layers:", "Chapter 1", "────", "QUICK REVIEW",
		"[H:Clara]", "[AI:Clara]", "Entities in active paragraph",
	} {
		if strings.Contains(zenReviewWide, forbidden) {
			t.Fatalf("expected %q stripped in Zen+QuickReview mode:\n%s", forbidden, zenReviewWide)
		}
	}

	// Narrow terminal in Zen+QuickReview mode falls back to inline review tags and comments.
	narrowZenSt := m.State()
	narrowZenSt.Width = 84
	narrowZenReview := ansi.Strip(studio.RenderFrame(zenSnap, narrowZenSt))
	if !strings.Contains(narrowZenReview, "SLOW") ||
		!strings.Contains(narrowZenReview, "CLUNKY") ||
		!strings.Contains(narrowZenReview, "Check rhythm here") {
		t.Fatalf("expected inline review tags and comments on narrow terminal in Zen+QuickReview:\n%s", narrowZenReview)
	}

	// Toggling 't' inside Zen+QuickReview hides/shows the review tag layer, while comments remain visible.
	m.Update(tea.KeyPressMsg{Code: 't', Text: "t"})
	zenTagsOff := ansi.Strip(studio.RenderFrame(zenSnap, m.State()))
	if strings.Contains(zenTagsOff, "SLOW") || strings.Contains(zenTagsOff, "CLUNKY") {
		t.Fatalf("expected 't' to hide tags in Zen+QuickReview:\n%s", zenTagsOff)
	}
	if !strings.Contains(zenTagsOff, "Check rhythm") {
		t.Fatalf("expected comments to stay visible in QuickReview even when tags toggled off:\n%s", zenTagsOff)
	}
}

func TestSurfaceBlockedUISpineCorkboardContextualEditorAndSplitViews(t *testing.T) {
	t.Parallel()
	proj := setupStudioProject(t)
	if _, err := comments.SetReviewTag(
		proj, proj.Manifest.ChapterOrder[0]+"#s1", 0, core.ReviewTagSlow, "Clara", "Pacing check",
	); err != nil {
		t.Fatal(err)
	}
	reloaded, err := storage.OpenProject(proj.Root)
	if err != nil {
		t.Fatal(err)
	}
	snap, err := studio.BuildDataSnapshot(reloaded, false)
	if err != nil {
		t.Fatal(err)
	}

	m := studio.NewModel(snap, studio.Options{
		View:        studio.ViewManuscript,
		ColumnWidth: studio.ColWidth80,
		Width:       132,
		Height:      28,
	})

	// 1. Toggle collapsible Spine ('T') in Manuscript view.
	m.Update(tea.KeyPressMsg{Code: 'T', Text: "T"})
	if !m.State().SpineOpen {
		t.Fatal("expected SpineOpen=true after pressing 'T'")
	}
	spineFrame := ansi.Strip(studio.RenderFrame(snap, m.State()))
	for _, want := range []string{"SPINE", "Clockwork Dawn", "ACTIVE ENTITIES", "Clara"} {
		if !strings.Contains(spineFrame, want) {
			t.Fatalf("expected %q in Manuscript Spine frame:\n%s", want, spineFrame)
		}
	}
	if strings.Contains(spineFrame, "╭") {
		t.Fatalf("expected borderless surface blocks without wireframe box borders:\n%s", spineFrame)
	}

	// 2. Contextual in-place prose editor ('E'): keeps neighboring paragraph and revision reference visible.
	m.Update(tea.KeyPressMsg{Code: 'E', Text: "E"})
	if m.State().EditMode != studio.EditParagraph {
		t.Fatalf("expected EditParagraph after 'E', got %v", m.State().EditMode)
	}
	edFrame := ansi.Strip(studio.RenderFrame(snap, m.State()))
	for _, want := range []string{"REVISION REFERENCE", "REVIEW TAGS", "SLOW", "quiet patience"} {
		if !strings.Contains(edFrame, want) {
			t.Fatalf("expected %q in contextual editor frame:\n%s", want, edFrame)
		}
	}
	m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})

	// 3. Bible 2-pane split + presence bar + h-m-m relationship tree.
	m.Update(tea.KeyPressMsg{Code: '2', Text: "2"})
	m.Update(tea.KeyPressMsg{Code: 'x', Text: "x"})
	bibleFrame := ansi.Strip(studio.RenderFrame(snap, m.State()))
	for _, want := range []string{"STORY BIBLE", "Presence:", "──┬──"} {
		if !strings.Contains(bibleFrame, want) {
			t.Fatalf("expected %q in split Bible frame:\n%s", want, bibleFrame)
		}
	}
	var rootCol, branchCol int
	for line := range strings.SplitSeq(bibleFrame, "\n") {
		if pre, _, ok := strings.Cut(line, "┬"); ok {
			rootCol = lipgloss.Width(pre)
		}
		if pre, _, ok := strings.Cut(line, "╰"); ok {
			branchCol = lipgloss.Width(pre)
		}
	}
	if rootCol == 0 || rootCol != branchCol {
		t.Fatalf("expected Bible graph tree root ┬ (%d) and branch ╰ (%d) columns to align:\n%s",
			rootCol, branchCol, bibleFrame)
	}

	// 4. Outline Split Dramaturgy Dossier & Corkboard ('m').
	m.Update(tea.KeyPressMsg{Code: '3', Text: "3"})
	outlineSplit := ansi.Strip(studio.RenderFrame(snap, m.State()))
	for _, want := range []string{"DRAMATURGY", "Selected Scene Sheet:"} {
		if !strings.Contains(outlineSplit, want) {
			t.Fatalf("expected %q in split Outline frame:\n%s", want, outlineSplit)
		}
	}
	m.Update(tea.KeyPressMsg{Code: 'm', Text: "m"})
	if !m.State().OutlineCorkboard {
		t.Fatal("expected OutlineCorkboard=true after pressing 'm'")
	}
	corkFrame := ansi.Strip(studio.RenderFrame(snap, m.State()))
	for _, want := range []string{"ACT I · SETUP", "ACT II · ESCALATION", "ACT III · CLIMAX"} {
		if !strings.Contains(corkFrame, want) {
			t.Fatalf("expected %q in Corkboard frame:\n%s", want, corkFrame)
		}
	}

	// 5. Search Split Preview shows surrounding paragraph context.
	m.Update(tea.KeyPressMsg{Code: '5', Text: "5"})
	searchFrame := ansi.Strip(studio.RenderFrame(snap, m.State()))
	if !strings.Contains(searchFrame, "PASSAGE PREVIEW") || !strings.Contains(searchFrame, "brass bell tolled") {
		t.Fatalf("expected split passage preview in Search frame:\n%s", searchFrame)
	}
}

func TestDerivedThemeEngineContinuousBackgroundsAndConfig(t *testing.T) {
	t.Parallel()
	proj := setupStudioProject(t)

	// Persist custom theme in .novel.json and verify reload picks it up.
	cfgPath := filepath.Join(proj.Root, ".novel.json")
	cfgJSON := `{"studio":{"columnWidth":"100","theme":{"preset":"nord","accent":"#FF6600"}}}`
	if err := os.WriteFile(cfgPath, []byte(cfgJSON), 0o600); err != nil {
		t.Fatal(err)
	}
	reloaded, err := storage.OpenProject(proj.Root)
	if err != nil {
		t.Fatal(err)
	}
	snap, err := studio.BuildDataSnapshot(reloaded, false)
	if err != nil {
		t.Fatal(err)
	}

	colors := studio.DeriveThemeColors(reloaded.Config.Studio.Theme)
	if colors.Preset != "nord" || colors.Accent != "#FF6600" {
		t.Fatalf("expected derived nord preset with #FF6600 accent override, got %+v", colors)
	}
	for _, preset := range studio.ValidThemePresets() {
		pc := studio.DeriveThemeColors(core.StudioThemeConfig{Preset: preset})
		if pc.BgPanel == "" || pc.BgDetail == "" || pc.BgSelected == "" {
			t.Fatalf("expected derived surface colors for preset %q, got %+v", preset, pc)
		}
	}

	m := studio.NewModel(snap, studio.Options{
		View:   studio.ViewBible,
		Width:  124,
		Height: 28,
	})
	frame := studio.RenderFrame(snap, m.State())
	lines := strings.Split(frame, "\n")
	// Top bar (line 0) and footer (last line) must maintain continuous BgBar SGR across internal resets.
	if !strings.Contains(lines[0], "\x1b[48;2;") {
		t.Fatalf("expected truecolor surface background SGR on top bar: %q", lines[0])
	}
	if !strings.Contains(lines[len(lines)-1], "\x1b[48;2;") {
		t.Fatalf("expected truecolor surface background SGR on footer bar: %q", lines[len(lines)-1])
	}
	// Quick-jump theme switching works live.
	if !m.ExecuteJump("theme:catppuccin") {
		t.Fatal("expected ExecuteJump('theme:catppuccin') to succeed")
	}
	if got := studio.DeriveThemeColors(m.State().Theme).Preset; got != "catppuccin" {
		t.Fatalf("expected live theme preset switched to catppuccin, got %q", got)
	}
}

func TestDynamicWidthScalingAcrossAllViews(t *testing.T) {
	t.Parallel()
	proj := setupStudioProject(t)
	snap, err := studio.BuildDataSnapshot(proj, false)
	if err != nil {
		t.Fatal(err)
	}

	for _, view := range []studio.ViewMode{studio.ViewBible, studio.ViewOutline, studio.ViewStats, studio.ViewSearch} {
		mNarrow := studio.NewModel(snap, studio.Options{View: view, Width: 100, Height: 28})
		narrowOut := ansi.Strip(studio.RenderFrame(snap, mNarrow.State()))

		mWide := studio.NewModel(snap, studio.Options{View: view, Width: 172, Height: 28})
		wideOut := ansi.Strip(studio.RenderFrame(snap, mWide.State()))

		maxNarrow, maxWide := 0, 0
		for l := range strings.SplitSeq(narrowOut, "\n") {
			maxNarrow = max(maxNarrow, lipgloss.Width(l))
		}
		for l := range strings.SplitSeq(wideOut, "\n") {
			maxWide = max(maxWide, lipgloss.Width(l))
		}
		if maxNarrow > 100 {
			t.Fatalf("view %s exceeded narrow width 100: got %d", view, maxNarrow)
		}
		if maxWide < 160 || maxWide > 172 {
			t.Fatalf("expected view %s at Width=172 to scale past old 136 cap (160..172), got %d", view, maxWide)
		}

		// Explicit 'w' and '+' / '-' adjustments resize surface views smoothly.
		mWide.Update(tea.KeyPressMsg{Code: 'w', Text: "w"})
		if mWide.State().ColumnWidth != studio.ColWidth120 {
			t.Fatalf("view %s expected ColumnWidth=120 after 'w', got %d", view, mWide.State().ColumnWidth)
		}
		mWide.Update(tea.KeyPressMsg{Code: '-', Text: "-"})
		if mWide.State().ColumnWidth != 110 {
			t.Fatalf("view %s expected ColumnWidth=110 after '-', got %d", view, mWide.State().ColumnWidth)
		}
	}
}

func TestStatsChapterPacingScrollExpandAndTrendsTab(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "stats-novel")
	proj, err := storage.InitProject(dir, "Chronicle of Ash", "Clara", core.ProseFormatNEOHTML)
	if err != nil {
		t.Fatal(err)
	}
	// Populate 14 chapters so chapter pacing exceeds the compact 10-chapter window.
	const chapCount = 14
	for i := 1; i <= chapCount; i++ {
		var chID string
		if i == 1 {
			chID = proj.Manifest.ChapterOrder[0]
			proj.Manifest.ChapterTitles[chID] = "Opening"
			if err := proj.SaveManifest(); err != nil {
				t.Fatal(err)
			}
		} else {
			chID, err = proj.CreateChapter("Chapter "+string(rune('A'+i-1)), "")
			if err != nil {
				t.Fatal(err)
			}
		}
		sc := core.Scene{
			ID:          chID + "#s1",
			ChapterID:   chID,
			ChapterNum:  i,
			SceneInChap: 1,
			Title:       "Scene " + chID,
			Paragraphs: []core.Paragraph{{
				Index:     0,
				HTML:      `<p>Clara stepped into the foundry. "Hold the gate," Mara called.</p>`,
				PlainText: `Clara stepped into the foundry. "Hold the gate," Mara called.`,
			}},
		}
		if _, err := proj.SaveChapter(chID, []core.Scene{sc}); err != nil {
			t.Fatal(err)
		}
	}

	// Create Snapshot 1 (baseline), edit Ch 1 (+13w), create Snapshot 2, edit Ch 1 again (+9w) for working diff.
	if _, err := snapshot.CreateSnapshot(proj, "m"); err != nil {
		t.Fatal(err)
	}
	ch1ID := proj.Manifest.ChapterOrder[0]
	ch1, err := proj.LoadChapter(ch1ID, 1)
	if err != nil {
		t.Fatal(err)
	}
	ch1.Scenes[0].Paragraphs = append(ch1.Scenes[0].Paragraphs, core.Paragraph{
		Index:     1,
		HTML:      `<p>Lantern light spilled across the iron floor and warmed the cold stone steps.</p>`,
		PlainText: "Lantern light spilled across the iron floor and warmed the cold stone steps.",
	})
	if _, err := proj.SaveChapter(ch1ID, ch1.Scenes); err != nil {
		t.Fatal(err)
	}
	if _, err := snapshot.CreateSnapshot(proj, "m"); err != nil {
		t.Fatal(err)
	}
	ch1.Scenes[0].Paragraphs = append(ch1.Scenes[0].Paragraphs, core.Paragraph{
		Index:     2,
		HTML:      `<p>Beyond the archway, gears thundered inside the sleeping tower.</p>`,
		PlainText: "Beyond the archway, gears thundered inside the sleeping tower.",
	})
	if _, err := proj.SaveChapter(ch1ID, ch1.Scenes); err != nil {
		t.Fatal(err)
	}

	reloaded, err := storage.OpenProject(proj.Root)
	if err != nil {
		t.Fatal(err)
	}
	snap, err := studio.BuildDataSnapshot(reloaded, false)
	if err != nil {
		t.Fatal(err)
	}

	m := studio.NewModel(snap, studio.Options{
		View:   studio.ViewStats,
		Width:  144,
		Height: 36,
	})

	// Tab 0 initial compact view shows Chapters 1-10 of 14.
	tab0 := ansi.Strip(studio.RenderFrame(snap, m.State()))
	for _, want := range []string{"1·Overview & Pacing", "2·Trends & Snapshots (2)", "Chapters 1-10 of 14"} {
		if !strings.Contains(tab0, want) {
			t.Fatalf("expected %q in Stats Tab 0:\n%s", want, tab0)
		}
	}

	// Scroll to the end ('G'): Ch 14 becomes visible & selected; press 'x' to expand all 14 chapters.
	m.Update(tea.KeyPressMsg{Code: 'G', Text: "G"})
	scrolled := ansi.Strip(studio.RenderFrame(snap, m.State()))
	if !strings.Contains(scrolled, "Ch 14") {
		t.Fatalf("expected Ch 14 visible after scrolling with 'G':\n%s", scrolled)
	}
	m.Update(tea.KeyPressMsg{Code: 'x', Text: "x"})
	expanded := ansi.Strip(studio.RenderFrame(snap, m.State()))
	for _, want := range []string{"All 14 chapters", "Ch 01", "Ch 14"} {
		if !strings.Contains(expanded, want) {
			t.Fatalf("expected %q in expanded chapter pacing:\n%s", want, expanded)
		}
	}

	// Pressing Enter on selected Ch 14 opens it in Manuscript view.
	m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if m.State().View != studio.ViewManuscript {
		t.Fatalf("expected Enter in Stats Tab 0 to switch to ViewManuscript, got %s", m.State().View)
	}
	if gotCh := snap.Scenes[m.State().SceneIdx].ChapterNum; gotCh != chapCount {
		t.Fatalf("expected Enter to jump to Chapter %d, landed on Chapter %d", chapCount, gotCh)
	}

	// Return to Stats ('4') and switch to Tab 1 ('m') Trends & Snapshots.
	m.Update(tea.KeyPressMsg{Code: '4', Text: "4"})
	m.Update(tea.KeyPressMsg{Code: 'm', Text: "m"})
	if m.State().StatsTab != 1 {
		t.Fatalf("expected StatsTab=1 after 'm', got %d", m.State().StatsTab)
	}
	tab1 := ansi.Strip(studio.RenderFrame(snap, m.State()))
	for _, want := range []string{
		"SNAPSHOT TIMELINE & WORD TRAJECTORY (2)",
		"WORKING NOW",
		"CHANGES VS CURRENT WORKING STATE",
		"OVERALL DELTAS",
		"CHAPTER CHANGES (14 chapters)",
		"+22w",
	} {
		if !strings.Contains(tab1, want) {
			t.Fatalf("expected %q in Stats Trends & Snapshots tab:\n%s", want, tab1)
		}
	}

	// Select second snapshot with 'j' and confirm delta updates.
	m.Update(tea.KeyPressMsg{Code: 'j', Text: "j"})
	if m.State().StatsSnapIdx != 1 {
		t.Fatalf("expected StatsSnapIdx=1 after 'j', got %d", m.State().StatsSnapIdx)
	}
	tab1Next := ansi.Strip(studio.RenderFrame(snap, m.State()))
	if !strings.Contains(tab1Next, "+9w") {
		t.Fatalf("expected updated delta +9w when comparing second snapshot -> working:\n%s", tab1Next)
	}
}

func findSubstringCol(line, sub string) (int, bool) {
	pre, _, ok := strings.Cut(line, sub)
	if !ok {
		return 0, false
	}
	return lipgloss.Width(pre) + 1, true
}

func TestMouseClickTabsTogglesAndWheelScrollingWithScrollbars(t *testing.T) {
	t.Parallel()
	proj := setupStudioProject(t)
	reloaded, err := storage.OpenProject(proj.Root)
	if err != nil {
		t.Fatal(err)
	}
	snap, err := studio.BuildDataSnapshot(reloaded, false)
	if err != nil {
		t.Fatal(err)
	}

	m := studio.NewModel(snap, studio.Options{
		View:   studio.ViewManuscript,
		Width:  132,
		Height: 28,
	})

	// 1. Visual scrollbars appear on Manuscript (non-Zen), Bible, Outline, Stats, and Search views, and disappear in Zen mode.
	msFrame := ansi.Strip(studio.RenderFrame(snap, m.State()))
	if !strings.Contains(msFrame, "┃") && !strings.Contains(msFrame, "│") {
		t.Fatalf("expected vertical scrollbar glyph in Manuscript viewport:\n%s", msFrame)
	}

	// 2. Click top bar tabs: find exact X column of "2:Bible" and "4:Stats" on Row 0.
	row0 := ansi.Strip(strings.Split(msFrame, "\n")[0])
	bibleTabX, ok := findSubstringCol(row0, "2:Bible")
	if !ok {
		t.Fatalf("missing 2:Bible tab in row0: %q", row0)
	}
	m.Update(tea.MouseClickMsg{X: bibleTabX + 1, Y: 0, Button: tea.MouseLeft})
	if m.State().View != studio.ViewBible {
		t.Fatalf("expected clicking '2:Bible' tab at x=%d to switch to ViewBible, got %s", bibleTabX, m.State().View)
	}

	bibleFrame := ansi.Strip(studio.RenderFrame(snap, m.State()))
	if !strings.Contains(bibleFrame, "┃") {
		t.Fatalf("expected scrollbar thumb in Bible directory/dossier:\n%s", bibleFrame)
	}

	// Expand Bible relationships ('x'), verify scrollbar & click/wheel inside relationship graph tree.
	m.Update(tea.KeyPressMsg{Code: 'x', Text: "x"})
	bibleExpanded := ansi.Strip(studio.RenderFrame(snap, m.State()))
	relY := -1
	for i, line := range strings.Split(bibleExpanded, "\n") {
		if strings.Contains(line, "▾ Relationships:") {
			relY = i
			break
		}
	}
	if relY < 0 {
		t.Fatalf("expected expanded Relationships tree in Bible view:\n%s", bibleExpanded)
	}

	// Wheel down over the Bible directory (left side, x=10) moves NoteIdx to second entity.
	startNote := m.State().NoteIdx
	m.Update(tea.MouseWheelMsg{X: 10, Y: 8, Button: tea.MouseWheelDown})
	if m.State().NoteIdx == startNote {
		t.Fatalf("expected wheel down over Bible directory to advance NoteIdx from %d", startNote)
	}
	// Reset NoteIdx to char-clara and wheel down over expanded Relationships tree (right panel, x=55).
	m.Update(tea.MouseWheelMsg{X: 10, Y: 8, Button: tea.MouseWheelUp})
	startLink := m.State().BibleLinkIdx
	m.Update(tea.MouseWheelMsg{X: 55, Y: relY + 1, Button: tea.MouseWheelDown})
	if m.State().BibleLinkIdx == startLink {
		t.Fatalf("expected wheel down over Bible graph tree to advance BibleLinkIdx from %d", startLink)
	}

	// 3. Click '4:Stats' tab on row 0, then click '2·Trends & Snapshots' sub-tab on stats sub-bar.
	statsTabX, ok := findSubstringCol(row0, "4:Stats")
	if !ok {
		t.Fatalf("missing 4:Stats tab in row0: %q", row0)
	}
	m.Update(tea.MouseClickMsg{X: statsTabX + 1, Y: 0, Button: tea.MouseLeft})
	if m.State().View != studio.ViewStats {
		t.Fatalf("expected clicking '4:Stats' tab to switch to ViewStats, got %s", m.State().View)
	}
	statsFrame := ansi.Strip(studio.RenderFrame(snap, m.State()))
	subTabY, subTabX := -1, -1
	for i, line := range strings.Split(statsFrame, "\n") {
		if col, found := findSubstringCol(line, "2·Trends & Snapshots"); found {
			subTabY = i
			subTabX = col + 1
			break
		}
	}
	if subTabY < 0 {
		t.Fatalf("expected Stats sub-tab bar:\n%s", statsFrame)
	}
	m.Update(tea.MouseClickMsg{X: subTabX, Y: subTabY, Button: tea.MouseLeft})
	if m.State().StatsTab != 1 {
		t.Fatalf("expected clicking Stats sub-tab 2 to set StatsTab=1, got %d", m.State().StatsTab)
	}

	// 4. Click 'col:' width badge and 'follow:' badge on row 0, and 'z:zen' pill on row 1.
	colX, ok := findSubstringCol(row0, "col:")
	if !ok {
		t.Fatalf("missing col badge in row0: %q", row0)
	}
	m.Update(tea.MouseClickMsg{X: colX, Y: 0, Button: tea.MouseLeft})
	if m.State().ColumnWidth != studio.ColWidth120 {
		t.Fatalf("expected clicking 'col:' badge to cycle width to 120, got %d", m.State().ColumnWidth)
	}

	followX, ok := findSubstringCol(row0, "follow:")
	if !ok {
		t.Fatalf("missing follow badge in row0: %q", row0)
	}
	m.Update(tea.MouseClickMsg{X: followX, Y: 0, Button: tea.MouseLeft})
	if !m.State().Follow {
		t.Fatal("expected clicking 'follow:OFF' to enable Follow=true")
	}

	row1 := ansi.Strip(strings.Split(msFrame, "\n")[1])
	attrX, ok := findSubstringCol(row1, "a:attribution")
	if !ok {
		t.Fatalf("missing a:attribution pill in row1: %q", row1)
	}
	m.Update(tea.MouseClickMsg{X: attrX, Y: 1, Button: tea.MouseLeft})
	if !studio.HasLayer(m.State().Layers, studio.LayerAttribution) {
		t.Fatal("expected clicking 'a:attribution' pill on row 1 to enable Attribution layer")
	}

	zenX, ok := findSubstringCol(row1, "z:zen")
	if !ok {
		t.Fatalf("missing z:zen pill in row1: %q", row1)
	}
	m.Update(tea.MouseClickMsg{X: zenX, Y: 1, Button: tea.MouseLeft})
	if !m.State().ZenMode || m.State().View != studio.ViewManuscript {
		t.Fatalf("expected clicking 'z:zen' pill to enable ZenMode in Manuscript, got zen=%v view=%s",
			m.State().ZenMode, m.State().View)
	}
	// Zen mode omits scrollbars so prose stays distraction-free.
	zenOut := ansi.Strip(studio.RenderFrame(snap, m.State()))
	if strings.Contains(zenOut, "┃") || strings.Contains(zenOut, "│") {
		t.Fatalf("expected no scrollbars in Zen mode:\n%s", zenOut)
	}
}
