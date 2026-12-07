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

	"github.com/darkliquid/novel/pkg/assets"
	"github.com/darkliquid/novel/pkg/attribution"
	"github.com/darkliquid/novel/pkg/bible"
	"github.com/darkliquid/novel/pkg/comments"
	"github.com/darkliquid/novel/pkg/core"
	"github.com/darkliquid/novel/pkg/lint"
	"github.com/darkliquid/novel/pkg/lock"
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

func sendLeader(m *studio.Model, keys ...rune) {
	m.Update(tea.KeyPressMsg{Code: tea.KeySpace})
	for _, r := range keys {
		m.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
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
	// Toggle Attribution layer via Space l a -> broadcasts HoveredEntity for active paragraph 0.
	sendLeader(m, 'l', 'a')
	st := m.State()
	if !studio.HasLayer(st.Layers, studio.LayerAttribution) {
		t.Fatalf("expected Space l a to toggle attribution layer on, got %v", st.Layers)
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

	// Toggle Follow off via Space l f.
	sendLeader(biblePane, 'l', 'f')
	if biblePane.State().Follow {
		t.Fatal("expected Follow=false after pressing Space l f")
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

	// Cycle column widths: 80 -> 120 -> full -> 80, plus +/- manual adjustment via Space l.
	sendLeader(m, 'l', 'w')
	if m.State().ColumnWidth != studio.ColWidth120 {
		t.Fatalf("expected ColWidth120 after Space l w, got %d", m.State().ColumnWidth)
	}
	sendLeader(m, 'l', 'w')
	if m.State().ColumnWidth != studio.ColWidthFull {
		t.Fatalf("expected ColWidthFull after second Space l w, got %d", m.State().ColumnWidth)
	}
	sendLeader(m, 'l', 'w')
	if m.State().ColumnWidth != studio.ColWidth80 {
		t.Fatalf("expected ColWidth80 after third Space l w, got %d", m.State().ColumnWidth)
	}
	sendLeader(m, 'l', '+')
	if m.State().ColumnWidth != 90 {
		t.Fatalf("expected ColWidth=90 after Space l +, got %d", m.State().ColumnWidth)
	}
	sendLeader(m, 'l', '-')
	if m.State().ColumnWidth != 80 {
		t.Fatalf("expected ColWidth=80 after Space l -, got %d", m.State().ColumnWidth)
	}

	// Chapter, Act, Novel Start/End, and Line scroll shortcuts.
	m.Update(tea.KeyPressMsg{Code: '}', Text: "}"})
	if m.State().SceneIdx != 2 {
		t.Fatalf("expected '}' to jump to chapter 2 first scene (idx 2), got %d", m.State().SceneIdx)
	}
	m.Update(tea.KeyPressMsg{Code: '{', Text: "{"})
	if m.State().SceneIdx != 0 {
		t.Fatalf("expected '{' to jump back to chapter 1 first scene (idx 0), got %d", m.State().SceneIdx)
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

	// Command / Quick-Jump (':') bar: jump to 2.2, then p3, then ch1, then start.
	sendJump := func(spec string) {
		m.Update(tea.KeyPressMsg{Code: ':', Text: ":"})
		if !m.State().JumpInputActive {
			t.Fatal("expected JumpInputActive after ':'")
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

	// Paragraph 1 in Scene 0 starts as AI-attributed; edit it via 'i' + formatting + Ctrl+S.
	m := studio.NewModel(snap, studio.Options{
		View:    studio.ViewManuscript,
		ParaIdx: 1,
		Width:   110,
		Height:  30,
	})
	m.Update(tea.KeyPressMsg{Code: 'i', Text: "i"})
	if m.State().EditMode != studio.EditParagraph {
		t.Fatalf("expected EditParagraph after pressing 'i', got %v", m.State().EditMode)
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
	// Add paragraph comment via Space c a.
	sendLeader(m, 'c', 'a')
	for _, r := range "todo:Tighten opening image" {
		m.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
	m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})

	// Move to paragraph 1 (has Bob's sync_conflict) and resolve it via Space c r.
	m.Update(tea.KeyPressMsg{Code: 'j', Text: "j"})
	sendLeader(m, 'c', 'r')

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

	// Switch to Bible view -> create new note via Space n n -> save body via Ctrl+S.
	sendLeader(m, 'v', 'b')
	sendLeader(m, 'n', 'n')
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

	// Switch to Outline view -> edit scene sheet via 'i' -> save.
	sendLeader(m, 'v', 'o')
	m.Update(tea.KeyPressMsg{Code: 'i', Text: "i"})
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

	// Press 'i' -> opens interactive huh form with entity fields & widgets.
	m.Update(tea.KeyPressMsg{Code: 'i', Text: "i"})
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

	// Switch to Outline view -> press 'i' -> edit POV field -> Ctrl+S.
	sendLeader(m, 'v', 'o')
	m.Update(tea.KeyPressMsg{Code: 'i', Text: "i"})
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
		tallModel.Update(tea.KeyPressMsg{Code: 'i', Text: "i"})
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
	// Enable attribution layer via Space l a alongside default comments + tags.
	sendLeader(m, 'l', 'a')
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

	// Toggle tags, comments, and attribution independently via Space l and confirm each turns off cleanly.
	sendLeader(m, 'l', 't')
	noTagsFrame := ansi.Strip(studio.RenderFrame(snap, m.State()))
	if strings.Contains(noTagsFrame, "SLOW") {
		t.Fatalf("expected Space l t to hide SLOW tag:\n%s", noTagsFrame)
	}
	sendLeader(m, 'l', 'c')
	noCommentsFrame := ansi.Strip(studio.RenderFrame(snap, m.State()))
	if strings.Contains(noCommentsFrame, "SYNC_CONFLICT") {
		t.Fatalf("expected Space l c to hide comments:\n%s", noCommentsFrame)
	}
	sendLeader(m, 'l', 'a')
	noAttrFrame := ansi.Strip(studio.RenderFrame(snap, m.State()))
	if strings.Contains(noAttrFrame, "[H:Clara]") || strings.Contains(noAttrFrame, "[AI:Clara]") {
		t.Fatalf("expected Space l a to hide attribution badges:\n%s", noAttrFrame)
	}

	// Re-enable all three and verify narrow terminal renders them inline below paragraphs.
	sendLeader(m, 'l', 't')
	sendLeader(m, 'l', 'c')
	sendLeader(m, 'l', 'a')
	narrowSt := m.State()
	narrowSt.Width = 84
	narrowFrame := ansi.Strip(studio.RenderFrame(snap, narrowSt))
	for _, want := range []string{"SLOW", "[H:Clara]", "[AI:Clara]", "SYNC_CONFLICT"} {
		if !strings.Contains(narrowFrame, want) {
			t.Fatalf("expected %q inline on narrow terminal:\n%s", want, narrowFrame)
		}
	}

	// Toggle Zen mode via Space l z: removes all chrome, dividers, progress bars, drawers, and layers.
	sendLeader(m, 'l', 'z')
	if !m.State().ZenMode {
		t.Fatal("expected ZenMode=true after pressing Space l z")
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

	// Toggle Zen mode off via Space l z (and verify Quick-Jump "zen" as well): chrome and layers return.
	sendLeader(m, 'l', 'z')
	if m.State().ZenMode {
		t.Fatal("expected ZenMode=false after second Space l z")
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

	// Zen mode preserves non-Manuscript views while stripping top/bottom chrome.
	outlineZen := studio.NewModel(snap, studio.Options{View: studio.ViewOutline, Width: 120, Height: 30})
	if !outlineZen.ExecuteJump("zen") || !outlineZen.State().ZenMode {
		t.Fatalf("expected ExecuteJump('zen') to enable ZenMode in Outline, got %v", outlineZen.State().ZenMode)
	}
	if outlineZen.State().View != studio.ViewOutline {
		t.Fatalf("expected ZenMode to preserve ViewOutline, got %s", outlineZen.State().View)
	}
	outlineZenOut := ansi.Strip(studio.RenderFrame(snap, outlineZen.State()))
	for _, forbid := range []string{"✦ STUDIO", "Layers:", "NORMAL"} {
		if strings.Contains(outlineZenOut, forbid) {
			t.Fatalf("expected ZenMode in Outline to strip chrome %q:\n%s", forbid, outlineZenOut)
		}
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

	// Toggling ':tags' inside Zen+QuickReview hides/shows the review tag layer, while comments remain visible.
	m.Update(tea.KeyPressMsg{Code: ':', Text: ":"})
	for _, r := range "tags" {
		m.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
	m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	zenTagsOff := ansi.Strip(studio.RenderFrame(zenSnap, m.State()))
	if strings.Contains(zenTagsOff, "SLOW") || strings.Contains(zenTagsOff, "CLUNKY") {
		t.Fatalf("expected ':tags' to hide tags in Zen+QuickReview:\n%s", zenTagsOff)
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

	// 1. Toggle collapsible Spine (Space l s) in Manuscript view.
	sendLeader(m, 'l', 's')
	if !m.State().SpineOpen {
		t.Fatal("expected SpineOpen=true after pressing Space l s")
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

	// 2. Contextual in-place prose editor ('i'): keeps neighboring paragraph and revision reference visible.
	m.Update(tea.KeyPressMsg{Code: 'i', Text: "i"})
	if m.State().EditMode != studio.EditParagraph {
		t.Fatalf("expected EditParagraph after 'i', got %v", m.State().EditMode)
	}
	edFrame := ansi.Strip(studio.RenderFrame(snap, m.State()))
	for _, want := range []string{"REVISION REFERENCE", "REVIEW TAGS", "SLOW", "quiet patience"} {
		if !strings.Contains(edFrame, want) {
			t.Fatalf("expected %q in contextual editor frame:\n%s", want, edFrame)
		}
	}
	m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})

	// 3. Bible 2-pane split + presence bar + h-m-m relationship tree.
	sendLeader(m, 'v', 'b')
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
	sendLeader(m, 'v', 'o')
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
	sendLeader(m, 'v', 'f')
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

		// Explicit Space l w and Space l - adjustments resize surface views smoothly.
		sendLeader(mWide, 'l', 'w')
		if mWide.State().ColumnWidth != studio.ColWidth120 {
			t.Fatalf("view %s expected ColumnWidth=120 after Space l w, got %d", view, mWide.State().ColumnWidth)
		}
		sendLeader(mWide, 'l', '-')
		if mWide.State().ColumnWidth != 110 {
			t.Fatalf("view %s expected ColumnWidth=110 after Space l -, got %d", view, mWide.State().ColumnWidth)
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

	// Return to Stats (Space v s) and switch to Tab 1 ('m') Trends & Snapshots.
	sendLeader(m, 'v', 's')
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
	if !m.State().ZenMode || m.State().View != studio.ViewStats {
		t.Fatalf("expected clicking 'z:zen' pill to enable ZenMode while preserving Stats view, got zen=%v view=%s",
			m.State().ZenMode, m.State().View)
	}
	// Zen mode omits top/bottom chrome in active view, and omits scrollbars in Manuscript.
	statsZenOut := ansi.Strip(studio.RenderFrame(snap, m.State()))
	for _, forbid := range []string{"✦ STUDIO", "Layers:", "NORMAL"} {
		if strings.Contains(statsZenOut, forbid) {
			t.Fatalf("expected no chrome %q in Stats Zen mode:\n%s", forbid, statsZenOut)
		}
	}
	m.ExecuteJump("manuscript")
	zenOut := ansi.Strip(studio.RenderFrame(snap, m.State()))
	if strings.Contains(zenOut, "┃") || strings.Contains(zenOut, "│") {
		t.Fatalf("expected no scrollbars in Manuscript Zen mode:\n%s", zenOut)
	}
}

func TestModalLeaderActionDispatch(t *testing.T) {
	t.Parallel()
	proj := setupStudioProject(t)
	snap, err := studio.BuildDataSnapshot(proj, false)
	if err != nil {
		t.Fatal(err)
	}

	m := studio.NewModel(snap, studio.Options{
		View:        studio.ViewManuscript,
		Interactive: true,
		Width:       120,
		Height:      28,
	})
	if m.State().Mode != studio.ModeNormal || !m.State().ShowOnboardingTip {
		t.Fatalf("expected ModeNormal with ShowOnboardingTip=true on interactive modal startup, got mode=%v tip=%v",
			m.State().Mode, m.State().ShowOnboardingTip)
	}

	// Space l e toggles Entities layer (starts enabled in DefaultLayers).
	if !studio.HasLayer(m.State().Layers, studio.LayerEntities) {
		t.Fatal("expected LayerEntities enabled initially")
	}
	sendLeader(m, 'l', 'e')
	if studio.HasLayer(m.State().Layers, studio.LayerEntities) {
		t.Fatalf("expected Space l e to toggle LayerEntities off, got %v", m.State().Layers)
	}
	if m.State().ShowOnboardingTip {
		t.Fatal("expected ShowOnboardingTip dismissed after leader sequence")
	}
	if len(m.State().LeaderPrefix) != 0 {
		t.Fatalf("expected LeaderPrefix cleared after action dispatch, got %v", m.State().LeaderPrefix)
	}

	// Space v b switches to Story Bible view.
	sendLeader(m, 'v', 'b')
	if m.State().View != studio.ViewBible {
		t.Fatalf("expected Space v b to switch to ViewBible, got %s", m.State().View)
	}

	// Space then Esc cancels leader cleanly without changing view or setting error banner.
	m.Update(tea.KeyPressMsg{Code: tea.KeySpace})
	if len(m.State().LeaderPrefix) != 1 || m.State().LeaderPrefix[0] != "space" {
		t.Fatalf("expected LeaderPrefix=[space], got %v", m.State().LeaderPrefix)
	}
	m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	if len(m.State().LeaderPrefix) != 0 || m.State().View != studio.ViewBible {
		t.Fatalf("expected Esc to cancel leader cleanly, got prefix=%v view=%s",
			m.State().LeaderPrefix, m.State().View)
	}

	// Unbound leader sequence clears prefix and sets status banner.
	sendLeader(m, 'l', 'q')
	if len(m.State().LeaderPrefix) != 0 || m.State().StatusBanner != "unbound sequence" {
		t.Fatalf("expected unbound sequence banner, got prefix=%v banner=%q",
			m.State().LeaderPrefix, m.State().StatusBanner)
	}
}

func TestCommandPaletteFromAllModesPreservesInsertBuffer(t *testing.T) {
	t.Parallel()
	proj := setupStudioProject(t)
	snap, err := studio.BuildDataSnapshot(proj, false)
	if err != nil {
		t.Fatal(err)
	}

	m := studio.NewModel(snap, studio.Options{
		View:   studio.ViewManuscript,
		Width:  120,
		Height: 28,
	})

	// 1. Ctrl+P from NORMAL opens palette, fuzzy query "nord" + Enter switches theme.
	m.Update(tea.KeyPressMsg{Code: 'p', Mod: tea.ModCtrl})
	if !m.State().PaletteOpen || m.State().Mode != studio.ModeCommand {
		t.Fatalf("expected PaletteOpen=true and ModeCommand after Ctrl+P, got open=%v mode=%v",
			m.State().PaletteOpen, m.State().Mode)
	}
	for _, r := range "nord" {
		m.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
	if len(m.State().PaletteEntries) == 0 || m.State().PaletteEntries[0].ActionID != "theme:nord" {
		t.Fatalf("expected fuzzy match 'nord' -> theme:nord first, got %+v", m.State().PaletteEntries)
	}
	m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if m.State().PaletteOpen || m.State().Mode != studio.ModeNormal {
		t.Fatalf("expected palette closed and ModeNormal after Enter, got open=%v mode=%v",
			m.State().PaletteOpen, m.State().Mode)
	}
	if got := studio.DeriveThemeColors(m.State().Theme).Preset; got != "nord" {
		t.Fatalf("expected theme switched to nord, got %q", got)
	}

	// 2. Ctrl+P from INSERT preserves unsaved typed prose across Esc and refocuses editor.
	m.Update(tea.KeyPressMsg{Code: 'i', Text: "i"})
	if m.State().Mode != studio.ModeInsert || m.State().EditMode != studio.EditParagraph {
		t.Fatalf("expected ModeInsert/EditParagraph after 'i', got mode=%v edit=%v",
			m.State().Mode, m.State().EditMode)
	}
	for _, r := range " UNSAVED_TOKEN" {
		m.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
	m.Update(tea.KeyPressMsg{Code: 'p', Mod: tea.ModCtrl})
	if !m.State().PaletteOpen || m.State().Mode != studio.ModeCommand {
		t.Fatalf("expected Ctrl+P to open palette from ModeInsert, got open=%v mode=%v",
			m.State().PaletteOpen, m.State().Mode)
	}
	m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	if m.State().PaletteOpen || m.State().Mode != studio.ModeInsert || m.State().EditMode != studio.EditParagraph {
		t.Fatalf("expected Esc to restore ModeInsert/EditParagraph, got open=%v mode=%v edit=%v",
			m.State().PaletteOpen, m.State().Mode, m.State().EditMode)
	}
	for _, r := range "_CONT" {
		m.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
	if !strings.Contains(ansi.Strip(m.State().EditorView), "UNSAVED_TOKEN_CONT") {
		t.Fatalf("expected unsaved insert buffer preserved and refocused after palette Esc, got:\n%s",
			ansi.Strip(m.State().EditorView))
	}
	// Dirty single-paragraph edit requires a second Esc to discard (first Esc warns).
	m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	if m.State().Mode != studio.ModeInsert || m.State().EditMode != studio.EditParagraph ||
		!strings.Contains(m.State().StatusBanner, "Unsaved changes") {
		t.Fatalf("expected first Esc on dirty EditParagraph to warn and stay in editor, got mode=%v edit=%v banner=%q",
			m.State().Mode, m.State().EditMode, m.State().StatusBanner)
	}
	m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	if m.State().Mode != studio.ModeNormal || m.State().EditMode != studio.EditNone {
		t.Fatalf("expected second Esc to exit editor back to ModeNormal, got mode=%v edit=%v",
			m.State().Mode, m.State().EditMode)
	}

	// 3. Ctrl+P from REVIEW restores ModeReview cleanly on Esc.
	m.Update(tea.KeyPressMsg{Code: 'v', Text: "v"})
	if m.State().Mode != studio.ModeReview || !m.State().QuickReview {
		t.Fatalf("expected ModeReview after 'v', got mode=%v quickReview=%v",
			m.State().Mode, m.State().QuickReview)
	}
	m.Update(tea.KeyPressMsg{Code: 'p', Mod: tea.ModCtrl})
	if !m.State().PaletteOpen || m.State().Mode != studio.ModeCommand {
		t.Fatalf("expected Ctrl+P to open palette from ModeReview, got open=%v mode=%v",
			m.State().PaletteOpen, m.State().Mode)
	}
	m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	if m.State().PaletteOpen || m.State().Mode != studio.ModeReview || !m.State().QuickReview {
		t.Fatalf("expected Esc to restore ModeReview, got open=%v mode=%v quickReview=%v",
			m.State().PaletteOpen, m.State().Mode, m.State().QuickReview)
	}
	m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	if m.State().Mode != studio.ModeNormal || m.State().QuickReview {
		t.Fatalf("expected Esc in ModeReview to exit back to ModeNormal, got mode=%v quickReview=%v",
			m.State().Mode, m.State().QuickReview)
	}

	// 4. Colon command bar supports :entities, :bible, :new-scene, :new-note, :palette.
	if !m.ExecuteJump(":entities") || studio.HasLayer(m.State().Layers, studio.LayerEntities) {
		t.Fatalf("expected :entities to toggle entities off, got layers=%v", m.State().Layers)
	}
	if !m.ExecuteJump(":bible") || m.State().View != studio.ViewBible {
		t.Fatalf("expected :bible to switch to ViewBible, got %s", m.State().View)
	}
	if !m.ExecuteJump(":new-scene") || m.State().PromptMode != studio.PromptNewScene {
		t.Fatalf("expected :new-scene from Bible to open PromptNewScene, got %v", m.State().PromptMode)
	}
	m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	if !m.ExecuteJump(":manuscript") || m.State().View != studio.ViewManuscript {
		t.Fatalf("expected :manuscript to switch to ViewManuscript, got %s", m.State().View)
	}
	if !m.ExecuteJump(":new-note") || m.State().PromptMode != studio.PromptNewNote {
		t.Fatalf("expected :new-note from Manuscript to open PromptNewNote, got %v", m.State().PromptMode)
	}
	m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	if !m.ExecuteJump(":palette") || !m.State().PaletteOpen {
		t.Fatalf("expected :palette to open Command Palette, got open=%v", m.State().PaletteOpen)
	}
}

func TestRetiredClassicKeyHintBanner(t *testing.T) {
	t.Parallel()
	proj := setupStudioProject(t)
	snap, err := studio.BuildDataSnapshot(proj, false)
	if err != nil {
		t.Fatal(err)
	}

	// Default modal NORMAL mode shows retired classic hint on 'e' without toggling entities.
	m := studio.NewModel(snap, studio.Options{
		View:   studio.ViewManuscript,
		Width:  120,
		Height: 28,
	})
	m.Update(tea.KeyPressMsg{Code: 'e', Text: "e"})
	if !studio.HasLayer(m.State().Layers, studio.LayerEntities) {
		t.Fatal("expected retired key 'e' NOT to toggle entities in modal mode")
	}
	if !strings.Contains(m.State().StatusBanner, "Space l e") ||
		!strings.Contains(m.State().StatusBanner, ":entities") {
		t.Fatalf("expected retired classic hint banner for 'e', got %q", m.State().StatusBanner)
	}

	// Explicitly binding toggle_entities -> ["e"] suppresses the retired hint and runs the action.
	mBound := studio.NewModel(snap, studio.Options{
		View:         studio.ViewManuscript,
		KeyOverrides: map[string][]string{"toggle_entities": {"e"}},
		Width:        120,
		Height:       28,
	})
	mBound.Update(tea.KeyPressMsg{Code: 'e', Text: "e"})
	if studio.HasLayer(mBound.State().Layers, studio.LayerEntities) {
		t.Fatal("expected rebound 'e' to toggle entities off")
	}
	if strings.Contains(mBound.State().StatusBanner, "moved to") {
		t.Fatalf("expected no retired hint banner when 'e' is rebound, got %q", mBound.State().StatusBanner)
	}
}

func TestClassicPresetRetainsFlatKeys(t *testing.T) {
	t.Parallel()
	proj := setupMultiChapterStudioProject(t)
	snap, err := studio.BuildDataSnapshot(proj, false)
	if err != nil {
		t.Fatal(err)
	}

	m := studio.NewModel(snap, studio.Options{
		View:         studio.ViewManuscript,
		KeymapPreset: studio.KeymapPresetClassic,
		Width:        120,
		Height:       28,
	})
	if m.State().KeymapPreset != studio.KeymapPresetClassic {
		t.Fatalf("expected KeymapPresetClassic, got %q", m.State().KeymapPreset)
	}

	// Flat 'e' toggles entities immediately in classic preset.
	m.Update(tea.KeyPressMsg{Code: 'e', Text: "e"})
	if studio.HasLayer(m.State().Layers, studio.LayerEntities) {
		t.Fatal("expected classic 'e' to toggle LayerEntities off")
	}

	// Space performs page-down (NOT leader prefix) in classic preset.
	m.Update(tea.KeyPressMsg{Code: tea.KeySpace})
	if len(m.State().LeaderPrefix) != 0 {
		t.Fatalf("expected classic Space not to start leader prefix, got %v", m.State().LeaderPrefix)
	}
	if m.State().ParaIdx == 0 {
		t.Fatal("expected classic Space to page down past paragraph 0")
	}

	// Number keys 1-5 switch views directly in classic preset.
	viewKeys := []struct {
		key  rune
		want studio.ViewMode
	}{
		{'2', studio.ViewBible},
		{'3', studio.ViewOutline},
		{'4', studio.ViewStats},
		{'5', studio.ViewSearch},
		{'1', studio.ViewManuscript},
	}
	for _, tc := range viewKeys {
		m.Update(tea.KeyPressMsg{Code: tc.key, Text: string(tc.key)})
		if m.State().View != tc.want {
			t.Fatalf("classic key %q -> view %s, want %s", tc.key, m.State().View, tc.want)
		}
	}

	// Classic 'E' enters edit mode.
	m.Update(tea.KeyPressMsg{Code: 'E', Text: "E"})
	if m.State().EditMode != studio.EditParagraph {
		t.Fatalf("expected classic 'E' to enter EditParagraph, got %v", m.State().EditMode)
	}
	m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})

	// Ctrl+P still opens Command Palette in classic preset!
	m.Update(tea.KeyPressMsg{Code: 'p', Mod: tea.ModCtrl})
	if !m.State().PaletteOpen {
		t.Fatal("expected Ctrl+P to open Command Palette in classic preset")
	}
}

func TestCommandPaletteMouseClickAndWheel(t *testing.T) {
	t.Parallel()
	proj := setupStudioProject(t)
	snap, err := studio.BuildDataSnapshot(proj, false)
	if err != nil {
		t.Fatal(err)
	}

	m := studio.NewModel(snap, studio.Options{
		View:   studio.ViewManuscript,
		Width:  120,
		Height: 28,
	})

	// Open palette via Ctrl+P and filter to themes so visible rows are predictable.
	m.Update(tea.KeyPressMsg{Code: 'p', Mod: tea.ModCtrl})
	for _, r := range "theme:" {
		m.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
	if len(m.State().PaletteEntries) < 2 {
		t.Fatalf("expected multiple theme entries in palette, got %+v", m.State().PaletteEntries)
	}

	// Mouse wheel down advances PaletteIdx; wheel up moves it back.
	m.Update(tea.MouseWheelMsg{X: 60, Y: 12, Button: tea.MouseWheelDown})
	if m.State().PaletteIdx != 1 {
		t.Fatalf("expected wheel down to set PaletteIdx=1, got %d", m.State().PaletteIdx)
	}
	m.Update(tea.MouseWheelMsg{X: 60, Y: 12, Button: tea.MouseWheelUp})
	if m.State().PaletteIdx != 0 {
		t.Fatalf("expected wheel up to set PaletteIdx=0, got %d", m.State().PaletteIdx)
	}

	// Render frame and locate the exact screen coordinates of the "Theme: Nord" row.
	frame := ansi.Strip(studio.RenderFrame(snap, m.State()))
	nordY, nordX := -1, -1
	for y, line := range strings.Split(frame, "\n") {
		if x, ok := findSubstringCol(line, "Theme: Nord"); ok {
			nordY = y
			nordX = x
			break
		}
	}
	if nordY < 0 {
		t.Fatalf("expected 'Theme: Nord' row in rendered Command Palette:\n%s", frame)
	}

	// Left-click directly on the "Theme: Nord" row -> executes theme:nord and closes palette!
	m.Update(tea.MouseClickMsg{X: nordX, Y: nordY, Button: tea.MouseLeft})
	if m.State().PaletteOpen {
		t.Fatal("expected clicking palette row to close palette")
	}
	if got := studio.DeriveThemeColors(m.State().Theme).Preset; got != "nord" {
		t.Fatalf("expected clicking Theme: Nord row to switch theme to nord, got %q", got)
	}

	// Open palette from Review mode, then click outside the palette card (0, 0) -> closes & restores ModeReview!
	m.Update(tea.KeyPressMsg{Code: 'v', Text: "v"})
	m.Update(tea.KeyPressMsg{Code: 'p', Mod: tea.ModCtrl})
	if !m.State().PaletteOpen || m.State().Mode != studio.ModeCommand {
		t.Fatalf("expected palette open from ModeReview, got open=%v mode=%v", m.State().PaletteOpen, m.State().Mode)
	}
	m.Update(tea.MouseClickMsg{X: 0, Y: 0, Button: tea.MouseLeft})
	if m.State().PaletteOpen || m.State().Mode != studio.ModeReview {
		t.Fatalf("expected clicking outside palette card to close and restore ModeReview, got open=%v mode=%v",
			m.State().PaletteOpen, m.State().Mode)
	}
}

func TestCommandPaletteEditLeaseSafetyAndModeSync(t *testing.T) {
	t.Parallel()
	proj := setupStudioProject(t)
	snap, err := studio.BuildDataSnapshot(proj, false)
	if err != nil {
		t.Fatal(err)
	}
	lockMgr := lock.NewManager(proj.Root)
	runPaletteQuery := func(m *studio.Model, query string) tea.Cmd {
		m.Update(tea.KeyPressMsg{Code: 'p', Mod: tea.ModCtrl})
		for _, r := range query {
			m.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
		}
		_, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
		return cmd
	}

	m := studio.NewModel(snap, studio.Options{
		View:   studio.ViewManuscript,
		Width:  120,
		Height: 28,
	})

	// 1. Space Space opens Command Palette, and typing a new query resets PaletteIdx > 0 back to 0.
	m.Update(tea.KeyPressMsg{Code: tea.KeySpace})
	m.Update(tea.KeyPressMsg{Code: tea.KeySpace})
	if !m.State().PaletteOpen {
		t.Fatal("expected Space Space to open Command Palette")
	}
	m.Update(tea.KeyPressMsg{Code: tea.KeyDown})
	m.Update(tea.KeyPressMsg{Code: tea.KeyDown})
	if m.State().PaletteIdx != 2 {
		t.Fatalf("expected PaletteIdx=2 after two Down presses, got %d", m.State().PaletteIdx)
	}
	m.Update(tea.KeyPressMsg{Code: 'z', Text: "z"})
	if m.State().PaletteIdx != 0 {
		t.Fatalf("expected typing query character to reset PaletteIdx to 0, got %d", m.State().PaletteIdx)
	}
	m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})

	// 2. From EditParagraph: safe action (theme:nord) keeps editor + unsaved text + lease intact.
	m.Update(tea.KeyPressMsg{Code: 'i', Text: "i"})
	for _, r := range " KEEP_TEXT" {
		m.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
	runPaletteQuery(m, "theme:nord")
	if m.State().EditMode != studio.EditParagraph || m.State().Mode != studio.ModeInsert {
		t.Fatalf("expected safe theme:nord to keep EditParagraph/ModeInsert, got edit=%v mode=%v",
			m.State().EditMode, m.State().Mode)
	}
	if !strings.Contains(ansi.Strip(m.State().EditorView), "KEEP_TEXT") {
		t.Fatalf("expected unsaved text preserved after theme:nord, got:\n%s", ansi.Strip(m.State().EditorView))
	}
	if leases, lErr := lockMgr.ListLeases(t.Context()); lErr != nil || len(leases) != 1 {
		t.Fatalf("expected active edit lease preserved during safe palette action, leases=%+v err=%v", leases, lErr)
	}

	// 3. From EditParagraph: unsafe action (view_bible) cancels editor, releases lease, and unlocks input.
	runPaletteQuery(m, "view_bible")
	if m.State().View != studio.ViewBible || m.State().EditMode != studio.EditNone ||
		m.State().Mode != studio.ModeNormal {
		t.Fatalf("expected view_bible from EditParagraph to exit edit cleanly, got view=%s edit=%v mode=%v",
			m.State().View, m.State().EditMode, m.State().Mode)
	}
	if leases, lErr := lockMgr.ListLeases(t.Context()); lErr != nil || len(leases) != 0 {
		t.Fatalf("expected edit lease released on view_bible, leases=%+v err=%v", leases, lErr)
	}
	startNote := m.State().NoteIdx
	m.Update(tea.KeyPressMsg{Code: 'j', Text: "j"})
	if m.State().NoteIdx == startNote {
		t.Fatal("expected normal navigation unlocked in Bible view after cancelling edit via palette")
	}

	// 4. From EditBibleNote (huh form): Ctrl+P + Esc preserves form; view_manuscript releases lease & clears form.
	m.Update(tea.KeyPressMsg{Code: 'i', Text: "i"})
	if m.State().EditMode != studio.EditBibleNote {
		t.Fatalf("expected EditBibleNote, got %v", m.State().EditMode)
	}
	m.Update(tea.KeyPressMsg{Code: 'p', Mod: tea.ModCtrl})
	m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	if m.State().EditMode != studio.EditBibleNote || m.State().Mode != studio.ModeInsert {
		t.Fatalf("expected Esc from palette to preserve EditBibleNote, got edit=%v mode=%v",
			m.State().EditMode, m.State().Mode)
	}
	runPaletteQuery(m, "view_manuscript")
	if m.State().View != studio.ViewManuscript || m.State().EditMode != studio.EditNone ||
		m.State().Mode != studio.ModeNormal {
		t.Fatalf("expected view_manuscript from EditBibleNote to clear form, got view=%s edit=%v mode=%v",
			m.State().View, m.State().EditMode, m.State().Mode)
	}
	if leases, lErr := lockMgr.ListLeases(t.Context()); lErr != nil || len(leases) != 0 {
		t.Fatalf("expected note lease released on view_manuscript, leases=%+v err=%v", leases, lErr)
	}

	// 5. From EditParagraph: Quit via Ctrl+P releases edit lease and returns tea.Quit.
	m.Update(tea.KeyPressMsg{Code: 'i', Text: "i"})
	quitCmd := runPaletteQuery(m, "quit")
	if quitCmd == nil {
		t.Fatal("expected tea.Quit command from palette quit")
	}
	if m.State().EditMode != studio.EditNone {
		t.Fatalf("expected EditNone on palette quit, got %v", m.State().EditMode)
	}
	if leases, lErr := lockMgr.ListLeases(t.Context()); lErr != nil || len(leases) != 0 {
		t.Fatalf("expected edit lease released on palette quit, leases=%+v err=%v", leases, lErr)
	}

	// 6. Clicking '2:Bible' tab while in ModeReview updates Mode to ModeNormal and clears any LeaderPrefix.
	m.Update(tea.KeyPressMsg{Code: 'v', Text: "v"})
	if m.State().Mode != studio.ModeReview {
		t.Fatalf("expected ModeReview after 'v', got %v", m.State().Mode)
	}
	row0 := ansi.Strip(strings.Split(studio.RenderFrame(snap, m.State()), "\n")[0])
	bibleTabX, ok := findSubstringCol(row0, "2:Bible")
	if !ok {
		t.Fatalf("missing 2:Bible tab in row0: %q", row0)
	}
	m.Update(tea.MouseClickMsg{X: bibleTabX + 1, Y: 0, Button: tea.MouseLeft})
	if m.State().View != studio.ViewBible || m.State().Mode != studio.ModeNormal || m.State().QuickReview {
		t.Fatalf("expected clicking 2:Bible from ModeReview to clear QuickReview and sync ModeNormal, "+
			"got view=%s mode=%v review=%v", m.State().View, m.State().Mode, m.State().QuickReview)
	}
}

func TestModalAndClassicUIHintsAcrossSurfaces(t *testing.T) {
	t.Parallel()
	proj := setupStudioProject(t)
	snap, err := studio.BuildDataSnapshot(proj, false)
	if err != nil {
		t.Fatal(err)
	}

	// 1. Wide Manuscript frame: modal shows Enter/i:Edit, K:Inspect, Tab:View & K or Space v e to inspect
	// (no E:Edit or 'i' to inspect).
	modalMS := ansi.Strip(studio.RenderFrame(snap, studio.ViewState{
		View:         studio.ViewManuscript,
		KeymapPreset: studio.KeymapPresetModal,
		SceneIdx:     0,
		ParaIdx:      0,
		Layers:       []studio.DisplayLayer{studio.LayerEntities},
		Width:        195,
		Height:       32,
	}))
	for _, want := range []string{
		"Enter/i:Edit", "K:Inspect", "Tab:View", "Space:Menus", "Ctrl+P:Palette", "K or Space v e to inspect",
	} {
		if !strings.Contains(modalMS, want) {
			t.Fatalf("expected modal manuscript frame to contain %q:\n%s", want, modalMS)
		}
	}
	for _, forbid := range []string{"E:Edit", "'i' to inspect", "press Enter to inspect"} {
		if strings.Contains(modalMS, forbid) {
			t.Fatalf("expected modal manuscript frame NOT to contain %q:\n%s", forbid, modalMS)
		}
	}

	// Classic Manuscript frame preserves classic hints.
	classicMS := ansi.Strip(studio.RenderFrame(snap, studio.ViewState{
		View:         studio.ViewManuscript,
		KeymapPreset: studio.KeymapPresetClassic,
		SceneIdx:     0,
		ParaIdx:      0,
		Layers:       []studio.DisplayLayer{studio.LayerEntities},
		Width:        170,
		Height:       32,
	}))
	for _, want := range []string{"E:Edit", "press Enter or 'i' to inspect"} {
		if !strings.Contains(classicMS, want) {
			t.Fatalf("expected classic manuscript frame to contain %q:\n%s", want, classicMS)
		}
	}

	// 2. QuickReview footer & Bible/Outline hints reflect preset accurately.
	modalRev := ansi.Strip(studio.RenderFrame(snap, studio.ViewState{
		View:         studio.ViewManuscript,
		KeymapPreset: studio.KeymapPresetModal,
		QuickReview:  true,
		Width:        160,
		Height:       30,
	}))
	for _, want := range []string{"r:resolve", "x:clear", "n/p:tag nav", "Esc/v:exit"} {
		if !strings.Contains(modalRev, want) {
			t.Fatalf("expected modal QuickReview footer to contain %q:\n%s", want, modalRev)
		}
	}
	classicRev := ansi.Strip(studio.RenderFrame(snap, studio.ViewState{
		View:         studio.ViewManuscript,
		KeymapPreset: studio.KeymapPresetClassic,
		QuickReview:  true,
		Width:        160,
		Height:       30,
	}))
	for _, want := range []string{"R:resolve", "X:clear", ",/.:tag nav", "v:exit"} {
		if !strings.Contains(classicRev, want) {
			t.Fatalf("expected classic QuickReview footer to contain %q:\n%s", want, classicRev)
		}
	}

	modalBible := ansi.Strip(studio.RenderFrame(snap, studio.ViewState{
		View:         studio.ViewBible,
		KeymapPreset: studio.KeymapPresetModal,
		Width:        140,
		Height:       30,
	}))
	for _, want := range []string{"/:filter • Space n n:new • i:edit", "Form Fields (press i to edit):"} {
		if !strings.Contains(modalBible, want) {
			t.Fatalf("expected modal Bible frame to contain %q:\n%s", want, modalBible)
		}
	}
	modalOutline := ansi.Strip(studio.RenderFrame(snap, studio.ViewState{
		View:         studio.ViewOutline,
		KeymapPreset: studio.KeymapPresetModal,
		Width:        140,
		Height:       30,
	}))
	if !strings.Contains(modalOutline, "i:edit sheet") || strings.Contains(modalOutline, "E:edit sheet") {
		t.Fatalf("expected modal Outline frame to show i:edit sheet, not E:edit sheet:\n%s", modalOutline)
	}
}

func TestQuickReviewClearedWhenLeavingManuscriptAndReenteredFromBible(t *testing.T) {
	t.Parallel()
	proj := setupStudioProject(t)
	snap, err := studio.BuildDataSnapshot(proj, false)
	if err != nil {
		t.Fatal(err)
	}
	m := studio.NewModel(snap, studio.Options{
		View:   studio.ViewManuscript,
		Width:  140,
		Height: 30,
	})

	// Enter Quick Review in Manuscript mode.
	m.Update(tea.KeyPressMsg{Code: 'v', Text: "v"})
	if !m.State().QuickReview || m.State().Mode != studio.ModeReview {
		t.Fatalf("expected QuickReview=true and ModeReview, got review=%v mode=%v",
			m.State().QuickReview, m.State().Mode)
	}
	if !strings.Contains(m.State().StatusBanner, "r:resolve") ||
		!strings.Contains(m.State().StatusBanner, "Esc/v:exit") {
		t.Fatalf("expected modal quick review status banner, got %q", m.State().StatusBanner)
	}

	// Switch to Bible via colon command (:bible): QuickReview must clear and Mode must be ModeNormal.
	if !m.ExecuteJump(":bible") {
		t.Fatal("expected :bible command to succeed")
	}
	if m.State().View != studio.ViewBible || m.State().QuickReview || m.State().Mode != studio.ModeNormal {
		t.Fatalf("expected :bible to clear QuickReview and set ModeNormal, got view=%s review=%v mode=%v",
			m.State().View, m.State().QuickReview, m.State().Mode)
	}
	bibleFrame := ansi.Strip(studio.RenderFrame(snap, m.State()))
	if strings.Contains(bibleFrame, "[v:REVIEW]") {
		t.Fatalf("expected [v:REVIEW] pill cleared in Bible view:\n%s", bibleFrame)
	}

	// Pressing 'v' from Bible returns to Manuscript and turns Quick Review ON cleanly.
	m.Update(tea.KeyPressMsg{Code: 'v', Text: "v"})
	if m.State().View != studio.ViewManuscript || !m.State().QuickReview || m.State().Mode != studio.ModeReview {
		t.Fatalf("expected 'v' from Bible to enter Manuscript QuickReview, got view=%s review=%v mode=%v",
			m.State().View, m.State().QuickReview, m.State().Mode)
	}
}

func TestDualPaneLeaderFocusAndFeedbackResolve(t *testing.T) {
	t.Parallel()
	proj := setupStudioProject(t)

	cmt, err := comments.AddComment(proj, core.Comment{
		Scope:        core.ScopeParagraph,
		TargetID:     "sc-1-1",
		SceneNum:     1,
		ParagraphIdx: 0,
		Kind:         "comment",
		Author:       "Editor",
		Body:         "Tighten the opening bell beat.",
	})
	if err != nil {
		t.Fatal(err)
	}

	snap, err := studio.BuildDataSnapshot(proj, false)
	if err != nil {
		t.Fatal(err)
	}
	m := studio.NewModel(snap, studio.Options{
		View:   studio.ViewManuscript,
		Width:  140,
		Height: 30,
	})

	// Space r s opens dual-pane Split view.
	m.Update(tea.KeyPressMsg{Code: tea.KeySpace, Text: " "})
	m.Update(tea.KeyPressMsg{Code: 'r', Text: "r"})
	m.Update(tea.KeyPressMsg{Code: 's', Text: "s"})
	if !m.State().SplitOpen || m.State().FocusPane != studio.PaneRight {
		t.Fatalf("expected Space r s to open Split on PaneRight, got split=%v focus=%v",
			m.State().SplitOpen, m.State().FocusPane)
	}

	// Ctrl+H focuses Left Reference Pane.
	m.Update(tea.KeyPressMsg{Code: 'h', Mod: tea.ModCtrl})
	if m.State().FocusPane != studio.PaneLeft {
		t.Fatalf("expected Ctrl+H to focus PaneLeft, got %v", m.State().FocusPane)
	}

	// '2' switches to 2·Feedback, and 'r' resolves the open scene comment on disk.
	m.Update(tea.KeyPressMsg{Code: '2', Text: "2"})
	if m.State().RefTab != studio.RefTabFeedback {
		t.Fatalf("expected '2' in left pane to switch to RefTabFeedback, got %v", m.State().RefTab)
	}
	m.Update(tea.KeyPressMsg{Code: 'r', Text: "r"})
	if m.State().StatusBanner != "resolved comment" {
		t.Fatalf("expected StatusBanner %q, got %q", "resolved comment", m.State().StatusBanner)
	}
	diskCmts, err := comments.LoadComments(proj)
	if err != nil {
		t.Fatal(err)
	}
	resolvedOnDisk := false
	for _, c := range diskCmts {
		if c.ID == cmt.ID && c.Status == core.CommentResolved {
			resolvedOnDisk = true
		}
	}
	if !resolvedOnDisk {
		t.Fatalf("expected comment %s to be resolved on disk, got %+v", cmt.ID, diskCmts)
	}

	// '1' switches back to 1·Prose, 'd' toggles diff, 'j' sets manual scroll, 'y' re-enables auto-sync.
	m.Update(tea.KeyPressMsg{Code: '1', Text: "1"})
	if m.State().RefTab != studio.RefTabProse {
		t.Fatalf("expected '1' to switch to RefTabProse, got %v", m.State().RefTab)
	}
	m.Update(tea.KeyPressMsg{Code: 'd', Text: "d"})
	if !m.State().RefDiff {
		t.Fatal("expected 'd' to toggle RefDiff ON")
	}
	m.Update(tea.KeyPressMsg{Code: 'j', Text: "j"})
	if !m.State().RefManualScroll {
		t.Fatal("expected 'j' in left pane to set RefManualScroll=true")
	}
	m.Update(tea.KeyPressMsg{Code: 'y', Text: "y"})
	if !m.State().RefAutoSync || m.State().RefManualScroll {
		t.Fatalf("expected 'y' to re-enable auto-sync and clear manual scroll, got sync=%v manual=%v",
			m.State().RefAutoSync, m.State().RefManualScroll)
	}

	// Ctrl+L returns focus to Right Pane.
	m.Update(tea.KeyPressMsg{Code: 'l', Mod: tea.ModCtrl})
	if m.State().FocusPane != studio.PaneRight {
		t.Fatalf("expected Ctrl+L to focus PaneRight, got %v", m.State().FocusPane)
	}

	// ComputeDiskStamp detects darlings.json, snapshots/, and .novel/versions/ changes.
	stamp0 := studio.ComputeDiskStamp(proj.Root)
	m.Update(tea.KeyPressMsg{Code: tea.KeySpace, Text: " "})
	m.Update(tea.KeyPressMsg{Code: 'r', Text: "r"})
	m.Update(tea.KeyPressMsg{Code: 'k', Text: "k"})
	stamp1 := studio.ComputeDiskStamp(proj.Root)
	if stamp1 == stamp0 {
		t.Fatal("expected ComputeDiskStamp to change after archiving darling to darlings.json")
	}
	if _, err := snapshot.SaveChapterVersion(proj, proj.Manifest.ChapterOrder[0], "pre"); err != nil {
		t.Fatal(err)
	}
	stamp2 := studio.ComputeDiskStamp(proj.Root)
	if stamp2 == stamp1 {
		t.Fatal("expected ComputeDiskStamp to change after saving .novel/versions/ chapter version")
	}
	if _, err := snapshot.CreateSnapshot(proj, "check"); err != nil {
		t.Fatal(err)
	}
	stamp3 := studio.ComputeDiskStamp(proj.Root)
	if stamp3 == stamp2 {
		t.Fatal("expected ComputeDiskStamp to change after creating a snapshot")
	}
}

func TestCommandPaletteDynamicSnapshotCompare(t *testing.T) {
	t.Parallel()
	proj := setupStudioProject(t)

	snapInfo, err := snapshot.CreateSnapshot(proj, "draft1")
	if err != nil {
		t.Fatal(err)
	}
	snap, err := studio.BuildDataSnapshot(proj, false)
	if err != nil {
		t.Fatal(err)
	}
	m := studio.NewModel(snap, studio.Options{
		View:   studio.ViewManuscript,
		Width:  140,
		Height: 30,
	})

	// Open Command Palette via Ctrl+P and verify dynamic snapshot compare entry appears.
	m.Update(tea.KeyPressMsg{Code: 'p', Mod: tea.ModCtrl})
	if !m.State().PaletteOpen {
		t.Fatal("expected Ctrl+P to open Command Palette")
	}
	wantTitlePrefix := "Compare Snapshot: " + snapInfo.Name
	foundIdx := -1
	for i, e := range m.State().PaletteEntries {
		if e.ActionID == "compare:"+snapInfo.Name && strings.HasPrefix(e.Title, wantTitlePrefix) {
			foundIdx = i
			break
		}
	}
	if foundIdx < 0 {
		t.Fatalf(
			"expected Command Palette to include %q, got %d entries",
			wantTitlePrefix,
			len(m.State().PaletteEntries),
		)
	}

	// Filter for the snapshot name and press Enter to pin it and open Split.
	for _, r := range snapInfo.Name {
		m.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
	m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	st := m.State()
	if st.PaletteOpen {
		t.Fatal("expected Enter to close Command Palette")
	}
	if !st.SplitOpen {
		t.Fatal("expected selecting Compare Snapshot entry to open Split")
	}
	if st.RefBaseline.Mode != studio.BaselineSnapshot || st.RefBaseline.SnapshotName != snapInfo.Name {
		t.Fatalf("expected pinned snapshot %q, got %+v", snapInfo.Name, st.RefBaseline)
	}
	if !st.RefResolved.HasScene {
		t.Fatalf("expected RefResolved.HasScene=true for snapshot %q", snapInfo.Name)
	}

	// Running toggle_ref_diff from Ctrl+P during active rewrite must not cancel EditScene.
	if !m.ExecuteJump(":rewrite") {
		t.Fatal("expected :rewrite to succeed")
	}
	if m.State().EditMode != studio.EditScene {
		t.Fatalf("expected EditScene, got %v", m.State().EditMode)
	}
	m.Update(tea.KeyPressMsg{Code: 'p', Mod: tea.ModCtrl})
	for _, r := range "toggle_ref_diff" {
		m.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
	m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if m.State().EditMode != studio.EditScene || !m.State().RefDiff {
		t.Fatalf(
			"expected Ctrl+P toggle_ref_diff during rewrite to keep EditScene and enable RefDiff, got edit=%v diff=%v",
			m.State().EditMode, m.State().RefDiff,
		)
	}
}

func TestDirtyRewriteNavigationQuitAndDiscardConfirmation(t *testing.T) {
	t.Parallel()
	proj := setupStudioProject(t)
	snap, err := studio.BuildDataSnapshot(proj, false)
	if err != nil {
		t.Fatal(err)
	}
	m := studio.NewModel(snap, studio.Options{
		View:   studio.ViewManuscript,
		Width:  140,
		Height: 30,
	})

	// Enter full-scene rewrite via Space r w, make buffer dirty, then pause with Esc.
	m.Update(tea.KeyPressMsg{Code: tea.KeySpace, Text: " "})
	m.Update(tea.KeyPressMsg{Code: 'r', Text: "r"})
	m.Update(tea.KeyPressMsg{Code: 'w', Text: "w"})
	if m.State().EditMode != studio.EditScene || m.State().Mode != studio.ModeInsert {
		t.Fatalf("expected EditScene in ModeInsert, got edit=%v mode=%v", m.State().EditMode, m.State().Mode)
	}
	for _, r := range " Revised line." {
		m.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
	m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	if !m.State().DraftPaused || !m.State().EditorDirty || m.State().Mode != studio.ModeNormal {
		t.Fatalf("expected paused dirty draft in ModeNormal, got paused=%v dirty=%v mode=%v",
			m.State().DraftPaused, m.State().EditorDirty, m.State().Mode)
	}

	// Scene switch via ']' is blocked with dirty warning banner.
	m.Update(tea.KeyPressMsg{Code: ']', Text: "]"})
	if m.State().SceneIdx != 0 || !strings.Contains(m.State().StatusBanner, "Unsaved rewrite") {
		t.Fatalf("expected ']' blocked while dirty, got scene=%d banner=%q",
			m.State().SceneIdx, m.State().StatusBanner)
	}

	// Jump ':1.2' is also blocked while dirty.
	m.ExecuteJump(":1.2")
	if m.State().SceneIdx != 0 || !strings.Contains(m.State().StatusBanner, "Unsaved rewrite") {
		t.Fatalf("expected :1.2 blocked while dirty, got scene=%d banner=%q",
			m.State().SceneIdx, m.State().StatusBanner)
	}

	// Pressing 'q' is blocked while dirty (no tea.Quit cmd).
	_, quitCmd := m.Update(tea.KeyPressMsg{Code: 'q', Text: "q"})
	if quitCmd != nil || !strings.Contains(m.State().StatusBanner, "Unsaved rewrite") {
		t.Fatalf("expected 'q' blocked while dirty, got cmd=%v banner=%q", quitCmd != nil, m.State().StatusBanner)
	}

	// ':q!' prompts for confirmation; pressing 'n' keeps the unsaved draft.
	m.ExecuteJump(":q!")
	if !strings.Contains(m.State().StatusBanner, "Press y to discard") {
		t.Fatalf("expected discard confirmation prompt, got %q", m.State().StatusBanner)
	}
	m.Update(tea.KeyPressMsg{Code: 'n', Text: "n"})
	if m.State().EditMode != studio.EditScene || !m.State().EditorDirty ||
		m.State().StatusBanner != "kept unsaved rewrite" {
		t.Fatalf("expected 'n' to keep draft, got edit=%v dirty=%v banner=%q",
			m.State().EditMode, m.State().EditorDirty, m.State().StatusBanner)
	}

	// ':q!' followed by 'y' discards draft and releases chapter lease.
	m.ExecuteJump(":q!")
	m.Update(tea.KeyPressMsg{Code: 'y', Text: "y"})
	if m.State().EditMode != studio.EditNone || m.State().DraftPaused || m.State().EditorDirty {
		t.Fatalf("expected ':q!' + 'y' to clear draft, got edit=%v paused=%v dirty=%v",
			m.State().EditMode, m.State().DraftPaused, m.State().EditorDirty)
	}
	leases, err := lock.NewManager(proj.Root).ListLeases(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(leases) != 0 {
		t.Fatalf("expected chapter lease released after discard, got %+v", leases)
	}

	// Start rewrite again, edit, pause, and save cleanly with ':w'.
	m.ExecuteJump(":rewrite")
	for _, r := range " Saved ending." {
		m.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
	m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	m.ExecuteJump(":w")
	if m.State().EditMode != studio.EditNone || m.State().EditorDirty {
		t.Fatalf("expected :w to commit rewrite cleanly, got edit=%v dirty=%v banner=%q",
			m.State().EditMode, m.State().EditorDirty, m.State().StatusBanner)
	}
	reloaded, err := storage.OpenProject(proj.Root)
	if err != nil {
		t.Fatal(err)
	}
	chaps, err := reloaded.LoadAllChapters()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(chaps[0].Scenes[0].PlainText, "Saved ending.") {
		t.Fatalf("expected saved rewrite on disk, got %q", chaps[0].Scenes[0].PlainText)
	}
	m.Update(tea.KeyPressMsg{Code: ']', Text: "]"})
	if m.State().SceneIdx != 1 {
		t.Fatalf("expected ']' to advance to scene 1 after :w save, got %d", m.State().SceneIdx)
	}
}

func TestStandaloneReferenceFollowSyncAndMouse(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "ref-sync-novel")
	proj, err := storage.InitProject(dir, "Ref Sync Book", "Clara", core.ProseFormatNEOHTML)
	if err != nil {
		t.Fatal(err)
	}
	chID := proj.Manifest.ChapterOrder[0]
	proj.Manifest.ChapterTitles[chID] = "Long Hallway"
	_ = proj.SaveManifest()

	paras := make([]core.Paragraph, 12)
	for i := range paras {
		txt := "Paragraph " + string(rune('A'+i)) +
			" describes the lantern light across the stone corridor in careful detail."
		paras[i] = core.Paragraph{
			Index:     i,
			HTML:      "<p>" + txt + "</p>",
			PlainText: txt,
		}
	}
	sc1 := core.Scene{
		ID:          "sc-1-1",
		ChapterID:   chID,
		ChapterNum:  1,
		SceneInChap: 1,
		GlobalNum:   1,
		Title:       "Corridor",
		Paragraphs:  paras,
	}
	sc2 := core.Scene{
		ID:          "sc-1-2",
		ChapterID:   chID,
		ChapterNum:  1,
		SceneInChap: 2,
		GlobalNum:   2,
		Title:       "Vault",
		Paragraphs: []core.Paragraph{{
			Index:     0,
			HTML:      "<p>The iron door swung open.</p>",
			PlainText: "The iron door swung open.",
		}},
	}
	if _, err := proj.SaveChapter(chID, []core.Scene{sc1, sc2}); err != nil {
		t.Fatal(err)
	}
	if _, err := snapshot.CreateSnapshot(proj, "base"); err != nil {
		t.Fatal(err)
	}
	if _, err := comments.AddComment(proj, core.Comment{
		Scope: core.ScopeParagraph, TargetID: "sc-1-1", SceneNum: 1, ParagraphIdx: 0,
		Kind: "comment", Author: "Human", Body: "First feedback item.",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := comments.AddComment(proj, core.Comment{
		Scope: core.ScopeParagraph, TargetID: "sc-1-1", SceneNum: 1, ParagraphIdx: 3,
		Kind: "comment", Author: "AI", Body: "Second feedback item.",
	}); err != nil {
		t.Fatal(err)
	}

	snap, err := studio.BuildDataSnapshot(proj, false)
	if err != nil {
		t.Fatal(err)
	}

	// 1. Standalone ViewReference follows studio-state.json without leaving ViewReference and aligns RefScrollOffset.
	refModel := studio.NewModel(snap, studio.Options{
		View:   studio.ViewReference,
		Follow: true,
		Width:  120,
		Height: 18,
	})
	refModel.ApplyFocus(studio.FocusState{
		View:         studio.ViewManuscript,
		SceneID:      "sc-1-1",
		ParagraphIdx: 9,
		Source:       "studio:manuscript",
	}, true)
	if refModel.State().View != studio.ViewReference {
		t.Fatalf("expected ViewReference to remain ViewReference on ApplyFocus, got %s", refModel.State().View)
	}
	if refModel.State().ParaIdx != 9 || refModel.State().RefScrollOffset <= 0 {
		t.Fatalf("expected ParaIdx=9 and aligned RefScrollOffset>0, got para=%d off=%d",
			refModel.State().ParaIdx, refModel.State().RefScrollOffset)
	}

	// 2. Mouse clicks on Reference tabs (2·Feedback, 3·Context, 1·Prose) and feedback item selection.
	findHeaderCoords := func(frame, token string) (int, int) {
		t.Helper()
		for y, line := range strings.Split(ansi.Strip(frame), "\n") {
			if before, _, ok := strings.Cut(line, token); ok {
				return lipgloss.Width(before) + 1, y
			}
		}
		t.Fatalf("token %q not found in rendered frame:\n%s", token, ansi.Strip(frame))
		return 0, 0
	}
	frame := studio.RenderFrame(snap, refModel.State())
	fbX, hdrY := findHeaderCoords(frame, "2·Feedback")
	refModel.Update(tea.MouseClickMsg{Button: tea.MouseLeft, X: fbX, Y: hdrY})
	if refModel.State().RefTab != studio.RefTabFeedback {
		t.Fatalf("expected click on 2·Feedback to switch tab, got %v", refModel.State().RefTab)
	}
	fbFrame := studio.RenderFrame(snap, refModel.State())
	item2X, item2Y := findHeaderCoords(fbFrame, "Second feedback item.")
	refModel.Update(tea.MouseClickMsg{Button: tea.MouseLeft, X: item2X, Y: item2Y})
	if refModel.State().RefFeedbackIdx != 1 {
		t.Fatalf("expected click on second feedback item to set RefFeedbackIdx=1, got %d",
			refModel.State().RefFeedbackIdx)
	}
	ctxX, _ := findHeaderCoords(fbFrame, "3·Context")
	refModel.Update(tea.MouseClickMsg{Button: tea.MouseLeft, X: ctxX, Y: hdrY})
	if refModel.State().RefTab != studio.RefTabContext {
		t.Fatalf("expected click on 3·Context to switch tab, got %v", refModel.State().RefTab)
	}
	proseX, _ := findHeaderCoords(fbFrame, "1·Prose")
	refModel.Update(tea.MouseClickMsg{Button: tea.MouseLeft, X: proseX, Y: hdrY})
	if refModel.State().RefTab != studio.RefTabProse {
		t.Fatalf("expected click on 1·Prose to switch tab, got %v", refModel.State().RefTab)
	}

	// 3. Split Manuscript mouse focus click, resume-on-right-click when paused, and independent wheel scrolling.
	splitModel := studio.NewModel(snap, studio.Options{
		View:    studio.ViewManuscript,
		Compare: "auto",
		Width:   140,
		Height:  18,
	})
	if !splitModel.State().SplitOpen || splitModel.State().FocusPane != studio.PaneRight {
		t.Fatalf("expected Compare='auto' to open Split on PaneRight, got split=%v focus=%v",
			splitModel.State().SplitOpen, splitModel.State().FocusPane)
	}
	splitFrame := studio.RenderFrame(snap, splitModel.State())
	_, splitHdrY := findHeaderCoords(splitFrame, "1·Prose")
	splitModel.Update(tea.MouseClickMsg{Button: tea.MouseLeft, X: 10, Y: splitHdrY + 3})
	if splitModel.State().FocusPane != studio.PaneLeft {
		t.Fatalf("expected left-half click to focus PaneLeft, got %v", splitModel.State().FocusPane)
	}

	// Start rewrite, pause with Esc, focus left, then click right half to resume INSERT.
	splitModel.ExecuteJump(":rewrite")
	splitModel.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	splitModel.Update(tea.KeyPressMsg{Code: 'h', Mod: tea.ModCtrl})
	if !splitModel.State().DraftPaused || splitModel.State().FocusPane != studio.PaneLeft {
		t.Fatalf("expected paused draft focused on PaneLeft, got paused=%v focus=%v",
			splitModel.State().DraftPaused, splitModel.State().FocusPane)
	}
	splitModel.Update(tea.MouseClickMsg{Button: tea.MouseLeft, X: 110, Y: splitHdrY + 3})
	if splitModel.State().FocusPane != studio.PaneRight ||
		splitModel.State().DraftPaused || splitModel.State().Mode != studio.ModeInsert {
		t.Fatalf("expected right-half click while paused to resume INSERT on PaneRight, got focus=%v paused=%v mode=%v",
			splitModel.State().FocusPane, splitModel.State().DraftPaused, splitModel.State().Mode)
	}
	// Cleanly exit unmodified rewrite.
	splitModel.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	splitModel.ExecuteJump(":q!")

	// Independent wheel scrolling: left half scrolls RefScrollOffset (manual), right half scrolls Manuscript ParaIdx.
	splitModel.Update(tea.MouseWheelMsg{Button: tea.MouseWheelDown, X: 10, Y: splitHdrY + 3})
	splitModel.Update(tea.MouseWheelMsg{Button: tea.MouseWheelDown, X: 10, Y: splitHdrY + 3})
	leftOff := splitModel.State().RefScrollOffset
	if !splitModel.State().RefManualScroll || leftOff == 0 || splitModel.State().ParaIdx != 0 {
		t.Fatalf(
			"expected left-half wheel to scroll RefScrollOffset manually without moving ParaIdx, "+
				"got manual=%v off=%d para=%d",
			splitModel.State().RefManualScroll, leftOff, splitModel.State().ParaIdx,
		)
	}
	splitModel.Update(tea.MouseWheelMsg{Button: tea.MouseWheelDown, X: 110, Y: splitHdrY + 3})
	if splitModel.State().ParaIdx != 1 || splitModel.State().RefScrollOffset != leftOff {
		t.Fatalf(
			"expected right-half wheel to advance ParaIdx independently without fighting left pane, "+
				"got para=%d off=%d (want %d)",
			splitModel.State().ParaIdx, splitModel.State().RefScrollOffset, leftOff,
		)
	}
}

func TestPhase2Task5ReviewRegressions(t *testing.T) {
	t.Parallel()

	t.Run("discard prompt cleared by mouse resume so typing y inserts prose", func(t *testing.T) {
		t.Parallel()
		proj := setupStudioProject(t)
		snap, err := studio.BuildDataSnapshot(proj, false)
		if err != nil {
			t.Fatal(err)
		}
		m := studio.NewModel(snap, studio.Options{
			View:    studio.ViewManuscript,
			Compare: "auto",
			Width:   140,
			Height:  24,
		})
		m.ExecuteJump(":rewrite")
		for _, r := range " draft" {
			m.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
		}
		m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
		m.ExecuteJump(":q!")
		if !strings.Contains(m.State().StatusBanner, "Press y to discard") {
			t.Fatalf("expected discard confirmation prompt, got %q", m.State().StatusBanner)
		}

		// Click right pane inside body to resume INSERT; confirmDiscard must be cleared.
		frame := ansi.Strip(studio.RenderFrame(snap, m.State()))
		hdrY := -1
		for y, line := range strings.Split(frame, "\n") {
			if strings.Contains(line, "1·Prose") {
				hdrY = y
				break
			}
		}
		if hdrY < 0 {
			t.Fatalf("expected split header row in frame:\n%s", frame)
		}
		m.Update(tea.MouseClickMsg{Button: tea.MouseLeft, X: 110, Y: hdrY + 3})
		if m.State().DraftPaused || m.State().Mode != studio.ModeInsert {
			t.Fatalf("expected right-pane click to resume INSERT, got paused=%v mode=%v",
				m.State().DraftPaused, m.State().Mode)
		}

		// Typing 'y' must insert 'y' into prose instead of discarding the rewrite!
		m.Update(tea.KeyPressMsg{Code: 'y', Text: "y"})
		if m.State().EditMode != studio.EditScene || !m.State().EditorDirty ||
			!strings.HasSuffix(strings.TrimSpace(m.State().EditorLivePlain), "drafty") {
			t.Fatalf(
				"expected typing 'y' after mouse resume to keep EditScene and append 'y', "+
					"got edit=%v dirty=%v plain=%q",
				m.State().EditMode, m.State().EditorDirty, m.State().EditorLivePlain,
			)
		}
	})

	t.Run("palette Quit during active dirty EditScene pauses and blocks quit preserving lease", func(t *testing.T) {
		t.Parallel()
		proj := setupStudioProject(t)
		snap, err := studio.BuildDataSnapshot(proj, false)
		if err != nil {
			t.Fatal(err)
		}
		m := studio.NewModel(snap, studio.Options{
			View:   studio.ViewManuscript,
			Width:  140,
			Height: 24,
		})
		m.ExecuteJump(":rewrite")
		for _, r := range " unsaved treasure" {
			m.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
		}
		if m.State().EditMode != studio.EditScene || !m.State().EditorDirty || m.State().DraftPaused {
			t.Fatalf("expected active dirty EditScene, got edit=%v dirty=%v paused=%v",
				m.State().EditMode, m.State().EditorDirty, m.State().DraftPaused)
		}

		// Open Command Palette and run Quit Studio.
		m.Update(tea.KeyPressMsg{Code: 'p', Mod: tea.ModCtrl})
		for _, r := range "Quit Studio" {
			m.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
		}
		_, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
		if cmd != nil {
			t.Fatal("expected palette Quit during active dirty EditScene to be blocked (cmd == nil)")
		}
		st := m.State()
		if st.EditMode != studio.EditScene || !st.DraftPaused || !st.EditorDirty {
			t.Fatalf("expected dirty rewrite paused and preserved, got edit=%v paused=%v dirty=%v",
				st.EditMode, st.DraftPaused, st.EditorDirty)
		}
		if !strings.Contains(st.EditorLivePlain, "unsaved treasure") {
			t.Fatalf("expected unsaved prose preserved, got %q", st.EditorLivePlain)
		}
		if !strings.Contains(st.StatusBanner, "Unsaved rewrite") {
			t.Fatalf("expected dirty rewrite guard banner, got %q", st.StatusBanner)
		}
		leases, err := lock.NewManager(proj.Root).ListLeases(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		if len(leases) != 1 {
			t.Fatalf("expected chapter edit lease preserved, got %+v", leases)
		}
	})

	t.Run("standalone ViewReference resolving comment never clobbers studio-state.json", func(t *testing.T) {
		t.Parallel()
		proj := setupStudioProject(t)
		if _, err := comments.AddComment(proj, core.Comment{
			Scope: core.ScopeParagraph, TargetID: "sc-1-1", SceneNum: 1, ParagraphIdx: 0,
			Kind: "comment", Author: "Editor", Body: "Trim opening.",
		}); err != nil {
			t.Fatal(err)
		}
		wantState := studio.FocusState{
			View:         studio.ViewManuscript,
			ChapterID:    proj.Manifest.ChapterOrder[0],
			SceneID:      "sc-1-1",
			SceneNum:     1,
			ParagraphIdx: 1,
			QuickReview:  true,
			Source:       "studio:manuscript",
		}
		if err := studio.SaveState(proj.Root, wantState); err != nil {
			t.Fatal(err)
		}

		snap, err := studio.BuildDataSnapshot(proj, false)
		if err != nil {
			t.Fatal(err)
		}
		m := studio.NewModel(snap, studio.Options{
			View:   studio.ViewReference,
			Follow: true,
			Width:  120,
			Height: 24,
		})
		m.Update(tea.KeyPressMsg{Code: '2', Text: "2"})
		m.Update(tea.KeyPressMsg{Code: 'r', Text: "r"})
		if m.State().StatusBanner != "resolved comment" {
			t.Fatalf("expected resolved comment banner, got %q", m.State().StatusBanner)
		}

		gotState, ok, err := studio.LoadState(proj.Root)
		if err != nil || !ok {
			t.Fatalf("expected studio-state.json to remain readable, ok=%v err=%v", ok, err)
		}
		if gotState.View != studio.ViewManuscript || !gotState.QuickReview ||
			gotState.Source != "studio:manuscript" || gotState.ParagraphIdx != 1 {
			t.Fatalf("expected standalone ViewReference not to clobber studio-state.json, got %+v", gotState)
		}
	})

	t.Run("WindowSizeMsg narrow shrink resets FocusPane and clamps oversized RefScrollOffset", func(t *testing.T) {
		t.Parallel()
		proj := setupStudioProject(t)
		chID := proj.Manifest.ChapterOrder[0]
		paras := make([]core.Paragraph, 12)
		for i := range paras {
			txt := "Line " + string(rune('A'+i)) + " of a long scene for scroll clamping verification."
			paras[i] = core.Paragraph{Index: i, HTML: "<p>" + txt + "</p>", PlainText: txt}
		}
		if _, err := proj.SaveChapter(chID, []core.Scene{{
			ID: "sc-1-1", ChapterID: chID, ChapterNum: 1, SceneInChap: 1, GlobalNum: 1,
			Title: "Long", Paragraphs: paras,
		}}); err != nil {
			t.Fatal(err)
		}
		snap, err := studio.BuildDataSnapshot(proj, false)
		if err != nil {
			t.Fatal(err)
		}
		m := studio.NewModel(snap, studio.Options{
			View:    studio.ViewManuscript,
			Compare: "pre-edit",
			Width:   140,
			Height:  16,
		})
		m.Update(tea.KeyPressMsg{Code: 'h', Mod: tea.ModCtrl})
		m.Update(tea.KeyPressMsg{Code: 'G', Text: "G"})
		if m.State().FocusPane != studio.PaneLeft || m.State().RefScrollOffset <= 0 {
			t.Fatalf("expected PaneLeft with scrolled RefScrollOffset>0, got focus=%v off=%d",
				m.State().FocusPane, m.State().RefScrollOffset)
		}

		// Shrink width below minSplitWidth and expand height so old RefScrollOffset overflows maxOffset.
		m.Update(tea.WindowSizeMsg{Width: 90, Height: 60})
		if m.State().FocusPane != studio.PaneRight {
			t.Fatalf("expected WindowSizeMsg < 100 to reset FocusPane to PaneRight, got %v", m.State().FocusPane)
		}
		if m.State().RefScrollOffset != 0 {
			t.Fatalf("expected oversized RefScrollOffset clamped to 0 at height 60, got %d",
				m.State().RefScrollOffset)
		}
	})

	t.Run("deleting sole initial snapshot invalidates snapCache and reload refreshes RefResolved", func(t *testing.T) {
		t.Parallel()
		proj := setupStudioProject(t)
		onlySnap, err := snapshot.CreateSnapshot(proj, "only")
		if err != nil {
			t.Fatal(err)
		}
		snap, err := studio.BuildDataSnapshot(proj, false)
		if err != nil {
			t.Fatal(err)
		}
		m := studio.NewModel(snap, studio.Options{
			View:    studio.ViewManuscript,
			Compare: onlySnap.Name,
			Width:   140,
			Height:  24,
		})
		if m.State().RefResolved.Mode != studio.BaselineSnapshot ||
			m.State().RefResolved.SnapshotName != onlySnap.Name {
			t.Fatalf("expected initial pinned snapshot %q, got %+v", onlySnap.Name, m.State().RefResolved)
		}

		// Delete the sole initial snapshot on disk and run a real tick sync.
		if err := os.RemoveAll(onlySnap.Path); err != nil {
			t.Fatal(err)
		}
		m.Update(m.Init()())
		if m.State().RefResolved.Mode == studio.BaselineSnapshot ||
			!strings.Contains(m.State().RefResolved.Warning, "not found") {
			t.Fatalf("expected sole snapshot deletion to invalidate snapCache and fall back, got %+v",
				m.State().RefResolved)
		}

		// Create a new snapshot and switch to auto; explicit :reload must refresh RefResolved.
		m.ExecuteJump(":compare auto")
		if m.State().RefResolved.Mode != studio.BaselinePreEdit {
			t.Fatalf("expected auto baseline with no snapshots to resolve pre-edit, got %+v",
				m.State().RefResolved)
		}
		freshSnap, err := snapshot.CreateSnapshot(proj, "fresh")
		if err != nil {
			t.Fatal(err)
		}
		m.ExecuteJump(":reload")
		if m.State().RefResolved.Mode != studio.BaselineSnapshot ||
			m.State().RefResolved.SnapshotName != freshSnap.Name {
			t.Fatalf("expected :reload to refresh RefResolved to %q, got %+v",
				freshSnap.Name, m.State().RefResolved)
		}
	})

	t.Run("footer click below body does not focus panes or resume paused draft", func(t *testing.T) {
		t.Parallel()
		proj := setupStudioProject(t)
		snap, err := studio.BuildDataSnapshot(proj, false)
		if err != nil {
			t.Fatal(err)
		}
		m := studio.NewModel(snap, studio.Options{
			View:    studio.ViewManuscript,
			Compare: "pre-edit",
			Width:   140,
			Height:  20,
		})
		m.ExecuteJump(":rewrite")
		m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
		m.Update(tea.KeyPressMsg{Code: 'h', Mod: tea.ModCtrl})
		if !m.State().DraftPaused || m.State().FocusPane != studio.PaneLeft {
			t.Fatalf("expected paused draft on PaneLeft, got paused=%v focus=%v",
				m.State().DraftPaused, m.State().FocusPane)
		}

		// Click bottom footer row (Y = Height - 1 = 19) on the right side.
		m.Update(tea.MouseClickMsg{Button: tea.MouseLeft, X: 110, Y: 19})
		if m.State().FocusPane != studio.PaneLeft || !m.State().DraftPaused || m.State().Mode != studio.ModeNormal {
			t.Fatalf("expected footer click not to change focus or resume draft, got focus=%v paused=%v mode=%v",
				m.State().FocusPane, m.State().DraftPaused, m.State().Mode)
		}
	})
}

func TestSnapshotLoadsAssetsAndDiskStampTracksAssetsDir(t *testing.T) {
	t.Parallel()
	proj := setupStudioProject(t)

	initialSnap, err := studio.BuildDataSnapshot(proj, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(initialSnap.Scenes) == 0 {
		t.Fatal("expected at least one scene")
	}
	sc1ID := initialSnap.Scenes[0].Scene.ID

	// Link a portrait to char-clara and a scene illustration to Scene 1.1.
	portraitSrc := filepath.Join(t.TempDir(), "clara.png")
	if err := os.WriteFile(portraitSrc, []byte("fakepng-clara"), 0o640); err != nil {
		t.Fatal(err)
	}
	portraitMeta, err := assets.LinkAsset(
		proj, portraitSrc, "char-clara", core.AssetSlotPortrait, "Clara portrait", "", nil, true,
	)
	if err != nil {
		t.Fatalf("LinkAsset portrait: %v", err)
	}

	sceneSrc := filepath.Join(t.TempDir(), "station.png")
	if err := os.WriteFile(sceneSrc, []byte("fakepng-station"), 0o640); err != nil {
		t.Fatal(err)
	}
	sceneMeta, err := assets.LinkAsset(
		proj, sceneSrc, sc1ID, core.AssetSlotSceneIllustration, "Station arrival", "", nil, true,
	)
	if err != nil {
		t.Fatalf("LinkAsset scene: %v", err)
	}

	// Link an extra asset whose TargetID is different, and attach its ID to char-clara's note.Assets
	// (plus duplicate portraitMeta.ID) to verify note.Assets inclusion without duplicates.
	extraSrc := filepath.Join(t.TempDir(), "emblem.png")
	if err := os.WriteFile(extraSrc, []byte("fakepng-emblem"), 0o640); err != nil {
		t.Fatal(err)
	}
	extraMeta, err := assets.LinkAsset(
		proj, extraSrc, "other-target", core.AssetSlotMoodboard, "Guild emblem", "", nil, true,
	)
	if err != nil {
		t.Fatalf("LinkAsset extra: %v", err)
	}
	g, err := bible.LoadGraph(proj)
	if err != nil {
		t.Fatal(err)
	}
	claraNote, ok := bible.ResolveNote(g, "char-clara")
	if !ok {
		t.Fatal("expected char-clara note")
	}
	claraNote.Assets = append(claraNote.Assets, portraitMeta.ID, extraMeta.ID)
	if _, err := bible.UpsertNote(proj, g, claraNote); err != nil {
		t.Fatal(err)
	}

	snap, err := studio.BuildDataSnapshot(proj, false)
	if err != nil {
		t.Fatal(err)
	}

	claraAssets := snap.AssetsForTarget("char-clara")
	if len(claraAssets) != 2 {
		t.Fatalf("expected 2 unique assets for char-clara, got %d: %+v", len(claraAssets), claraAssets)
	}
	if claraAssets[0].ID != portraitMeta.ID || claraAssets[1].ID != extraMeta.ID {
		t.Fatalf("unexpected char-clara assets: %+v", claraAssets)
	}

	sceneAssets := snap.AssetsForTarget(sc1ID)
	if len(sceneAssets) != 1 || sceneAssets[0].ID != sceneMeta.ID {
		t.Fatalf("expected scene illustration %q for %q, got %+v", sceneMeta.ID, sc1ID, sceneAssets)
	}

	if got := snap.AssetsForTarget("nonexistent"); len(got) != 0 {
		t.Fatalf("expected empty assets for nonexistent target, got %+v", got)
	}

	for _, meta := range []core.AssetMeta{portraitMeta, sceneMeta, extraMeta} {
		resolved, ok := snap.AssetPath(meta.ID)
		if !ok || resolved == "" {
			t.Fatalf("expected AssetPath(%q) to resolve, got (%q, %v)", meta.ID, resolved, ok)
		}
		if _, statErr := os.Stat(resolved); statErr != nil {
			t.Fatalf("expected resolved asset path %q to exist on disk: %v", resolved, statErr)
		}
	}

	stampBeforeRoot := studio.ComputeDiskStamp(proj.Root)
	stampBeforeProj := studio.ComputeDiskStampForProject(proj)
	sigBefore := snap.ModSignature

	anotherSrc := filepath.Join(t.TempDir(), "station-night.png")
	if err := os.WriteFile(anotherSrc, []byte("fakepng-station-night"), 0o640); err != nil {
		t.Fatal(err)
	}
	if _, err := assets.LinkAsset(
		proj, anotherSrc, sc1ID, core.AssetSlotSceneIllustration, "Station at night", "", nil, true,
	); err != nil {
		t.Fatalf("LinkAsset second scene illustration: %v", err)
	}

	stampAfterRoot := studio.ComputeDiskStamp(proj.Root)
	stampAfterProj := studio.ComputeDiskStampForProject(proj)
	if stampAfterRoot == stampBeforeRoot {
		t.Fatalf("expected ComputeDiskStamp(proj.Root) to change after linking asset")
	}
	if stampAfterProj == stampBeforeProj {
		t.Fatalf("expected ComputeDiskStampForProject(proj) to change after linking asset")
	}
	snapAfter, err := studio.BuildDataSnapshot(proj, false)
	if err != nil {
		t.Fatal(err)
	}
	if snapAfter.ModSignature == sigBefore {
		t.Fatalf("expected ModSignature to change after linking asset")
	}
}

func TestStudioLintSidecarLayerRendering(t *testing.T) {
	t.Parallel()
	proj := setupStudioProject(t)
	chs, err := proj.LoadAllChapters()
	if err != nil {
		t.Fatal(err)
	}
	sc := chs[0].Scenes[0]
	if err := lint.SaveSidecar(proj.Root, &lint.Sidecar{
		Issues: []lint.Issue{
			{
				ID:           "lnt-test01",
				TargetID:     sc.ID,
				SceneNum:     sc.GlobalNum,
				ParagraphIdx: 0,
				Source:       "vale",
				Check:        "Modelese.Delve",
				Severity:     "warning",
				Message:      "Avoid AI tell in opening beat.",
			},
		},
	}); err != nil {
		t.Fatalf("SaveSidecar: %v", err)
	}

	snap, err := studio.BuildDataSnapshot(proj, false)
	if err != nil {
		t.Fatal(err)
	}
	st := studio.ViewState{
		View:   studio.ViewManuscript,
		Layers: []studio.DisplayLayer{studio.LayerEntities, studio.LayerComments},
		Width:  140,
		Height: 40,
	}
	frameOff := ansi.Strip(studio.RenderFrame(snap, st))
	if strings.Contains(frameOff, "Modelese.Delve") {
		t.Fatalf("expected lint sidecar hidden when LayerLint is off:\n%s", frameOff)
	}

	st.Layers = append(st.Layers, studio.LayerLint)
	frameOn := ansi.Strip(studio.RenderFrame(snap, st))
	if !strings.Contains(frameOn, "Modelese.Delve") || !strings.Contains(frameOn, "Avoid AI tell") {
		t.Fatalf("expected lint sidecar rendered when LayerLint is on:\n%s", frameOn)
	}
}
