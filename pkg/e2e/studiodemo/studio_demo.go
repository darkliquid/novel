// Package studiodemo runs and records the interactive novel-tui studio showcase.
package studiodemo

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/darkliquid/novel/pkg/attribution"
	"github.com/darkliquid/novel/pkg/bible"
	"github.com/darkliquid/novel/pkg/comments"
	"github.com/darkliquid/novel/pkg/core"
	"github.com/darkliquid/novel/pkg/e2e"
	"github.com/darkliquid/novel/pkg/outline"
	"github.com/darkliquid/novel/pkg/snapshot"
	"github.com/darkliquid/novel/pkg/storage"
	"github.com/darkliquid/novel/pkg/studio"
)

const (
	dirPerm                = 0o750
	filePerm               = 0o640
	asciicastVersion       = 2
	studioDemoChapters     = 12
	studioDemoHeight       = e2e.TermRows - 2
	studioCaptionPause     = 1.6
	studioStepPause        = 0.85
	studioFastPause        = 0.15
	studioScrollSteps      = 6
	studioChapterIndexMid  = 5
	studioSearchTargetWord = "clock"
	studioClaraNoteID      = "char-clara"
	studioWheelTreeX       = 100
	studioWheelTreeY       = 28
)

// Report summarizes the recorded interactive TUI showcase.
type Report struct {
	WorkRoot   string         `json:"workRoot"`
	FrameCount int            `json:"frameCount"`
	Steps      []string       `json:"steps"`
	Artifacts  *e2e.Artifacts `json:"artifacts,omitempty"`
}

// RunStudioDemoScenario seeds a sample multi-chapter project with snapshots, attribution,
// Story Bible graph links, comments, and outline sheets, then drives studio.Model across all
// major views and modes and optionally records .cast/.tape/.mp4/.gif into opts.RecordDir.
func RunStudioDemoScenario(ctx context.Context, opts e2e.Options) (*Report, error) {
	workRoot := opts.WorkRoot
	if workRoot == "" {
		tmp, err := os.MkdirTemp("", "novel-studio-demo-*")
		if err != nil {
			return nil, fmt.Errorf("e2e: create studio demo temp root: %w", err)
		}
		workRoot = tmp
	} else if err := os.MkdirAll(workRoot, dirPerm); err != nil {
		return nil, fmt.Errorf("e2e: mkdir studio demo root: %w", err)
	}

	proj, err := seedStudioDemoProject(filepath.Join(workRoot, "the-ash-clock"))
	if err != nil {
		return nil, err
	}
	snap, err := studio.BuildDataSnapshot(proj, true)
	if err != nil {
		return nil, fmt.Errorf("e2e: build studio snapshot: %w", err)
	}
	m := studio.NewModel(snap, studio.Options{
		View:        studio.ViewManuscript,
		Layers:      studio.DefaultLayers(),
		ColumnWidth: studio.ColWidth80,
		Width:       e2e.TermCols,
		Height:      studioDemoHeight,
	})

	rec := &studioDemoRecorder{
		model: m,
		snap:  snap,
		proj:  proj,
		fast:  opts.FastRecord,
	}
	rec.captureTitleCard("novel studio — Interactive Terminal UI",
		"Borderless Surface Blocks • Centered Prose • Right-Margin Layers • Bible Graph • Corkboard • Stats & Trends")

	rec.runManuscriptAndLayersDemo()
	rec.runQuickReviewZenAndEditorDemo()
	rec.runBibleAndOutlineDemo()
	rec.runStatsSearchAndThemesDemo()

	report := &Report{
		WorkRoot:   workRoot,
		FrameCount: len(rec.frames),
		Steps:      rec.steps,
	}
	if opts.RecordDir != "" {
		if mErr := os.MkdirAll(opts.RecordDir, dirPerm); mErr != nil {
			return report, mErr
		}
		arts, wErr := rec.writeArtifacts(ctx, opts.RecordDir)
		if wErr != nil {
			return report, wErr
		}
		report.Artifacts = &arts
	}
	return report, nil
}

type studioDemoRecorder struct {
	model  *studio.Model
	snap   *studio.DataSnapshot
	proj   *storage.Project
	fast   bool
	frames []e2e.RecordedFrame
	steps  []string
}

func (r *studioDemoRecorder) hold(sec float64) float64 {
	if r.fast {
		return studioFastPause
	}
	return sec
}

func (r *studioDemoRecorder) recordFrame(title, subtitle string, dur float64) {
	hdr := "\x1b[48;2;19;27;43m\x1b[1;36m  ✦ STUDIO DEMO: \x1b[1;37m" + title + "\x1b[0m"
	sub := "\x1b[48;2;15;23;42m\x1b[38;5;110m  " + subtitle + "\x1b[0m"
	body := studio.RenderFrame(r.snap, r.model.State())
	lines := make([]string, 0, e2e.TermRows)
	lines = append(lines, e2e.PadClipANSI(hdr, e2e.TermCols), e2e.PadClipANSI(sub, e2e.TermCols))
	for line := range strings.SplitSeq(body, "\n") {
		if len(lines) >= e2e.TermRows {
			break
		}
		lines = append(lines, line)
	}
	for len(lines) < e2e.TermRows {
		lines = append(lines, strings.Repeat(" ", e2e.TermCols))
	}
	r.frames = append(r.frames, e2e.RecordedFrame{Lines: lines, Duration: r.hold(dur)})
}

func (r *studioDemoRecorder) captureTitleCard(title, subtitle string) {
	r.steps = append(r.steps, title)
	r.recordFrame(title, subtitle, studioCaptionPause)
}

func (r *studioDemoRecorder) pressKeys(codes ...rune) {
	for _, ch := range codes {
		r.model.Update(tea.KeyPressMsg{Code: ch, Text: string(ch)})
	}
}

func (r *studioDemoRecorder) pressLeader(codes ...rune) {
	r.model.Update(tea.KeyPressMsg{Code: tea.KeySpace})
	r.pressKeys(codes...)
}

func (r *studioDemoRecorder) pressCtrlP() {
	r.model.Update(tea.KeyPressMsg{Code: 'p', Mod: tea.ModCtrl})
}

func (r *studioDemoRecorder) pressColonCommand(cmd string) {
	r.pressKeys(':')
	for _, ch := range cmd {
		r.model.Update(tea.KeyPressMsg{Code: ch, Text: string(ch)})
	}
	r.model.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
}

func (r *studioDemoRecorder) reloadSnap() {
	if reopened, err := storage.OpenProject(r.proj.Root); err == nil {
		if fresh, sErr := studio.BuildDataSnapshot(reopened, true); sErr == nil {
			r.snap = fresh
		}
	}
}

func (r *studioDemoRecorder) runManuscriptAndLayersDemo() {
	r.steps = append(r.steps, "Manuscript Centered Scroll & Spine")
	for range studioScrollSteps {
		r.pressKeys('j')
		r.recordFrame(
			"Manuscript Reader · Centered Typewriter Scroll",
			"j / k or mouse wheel keeps active paragraph centered with scrollbar & 4-level progress strip",
			studioFastPause,
		)
	}
	r.model.Update(tea.KeyPressMsg{Code: tea.KeySpace})
	r.recordFrame(
		"Which-Key Leader Menu [Space]",
		"Press Space in NORMAL mode for Views (v), Layers (l), Comments (c), New (n), Buffer (b)",
		studioStepPause,
	)
	r.pressKeys('l', 's')
	r.recordFrame(
		"Manuscript Spine [Space l s]",
		"Collapsible chapter/scene tree & active paragraph entity rail",
		studioCaptionPause,
	)

	r.steps = append(r.steps, "Display Layers")
	r.pressLeader('l', 's')
	r.pressKeys('g', 'j', 'j')
	r.recordFrame(
		"Clean Prose + Default Layers [Space l]",
		"Gazetteer entity highlights + open editorial comments & tags aligned in right margin",
		studioCaptionPause,
	)
	r.pressLeader('l', 'a')
	r.recordFrame(
		"Attribution Layer [Space l a]",
		"Shows 2D (Author x Human/AI) badges alongside each paragraph in outer margin",
		studioCaptionPause,
	)
	r.pressLeader('l', 'l')
	r.recordFrame(
		"Craft Lint Layer [Space l l]",
		"On-demand dialogue-masked diagnostics drawer: filter words/1k, -ly adverbs, crutch words",
		studioCaptionPause,
	)
	r.pressLeader('l', 'l')
	r.pressLeader('l', 'a')
}

func (r *studioDemoRecorder) runQuickReviewZenAndEditorDemo() {
	r.steps = append(r.steps, "Quick Review Mode")
	r.pressKeys('v')
	r.recordFrame(
		"Quick Review Mode [v]",
		"REVIEW mode: s=SLOW (skim), u=CONFUSING (action), y=CLUNKY (voice), n/p=jump tags, Esc=exit",
		studioStepPause,
	)
	r.pressKeys('s', 'j', 'u')
	r.reloadSnap()
	r.recordFrame(
		"Single-Key Paragraph Tags [s / u / y]",
		"Tagged ¶2 SLOW and ¶3 CONFUSING — rendered live as pills in the right margin",
		studioCaptionPause,
	)

	r.steps = append(r.steps, "Zen Mode")
	r.pressColonCommand("zen")
	r.recordFrame(
		"Zen + Quick Review [:zen + v]",
		"Strips all top/bottom chrome, cards, and progress bars while keeping review tag pills",
		studioCaptionPause,
	)
	r.pressKeys('v')
	r.recordFrame(
		"Pure Zen Mode [Space l z]",
		"Distraction-free centered prose only — press Space l z or :zen anytime to restore UI chrome",
		studioCaptionPause,
	)
	r.pressLeader('l', 'z')

	r.steps = append(r.steps, "In-Place Prose Editor & Command Palette")
	r.pressKeys('i')
	r.recordFrame(
		"Contextual In-Place Prose Editor [i]",
		"INSERT mode: edit active paragraph in place alongside neighboring paragraphs and Revision Reference",
		studioCaptionPause,
	)
	r.pressCtrlP()
	for _, ch := range "theme" {
		r.model.Update(tea.KeyPressMsg{Code: ch, Text: string(ch)})
	}
	r.recordFrame(
		"Global Command Palette [Ctrl+P]",
		"Fuzzy-find any action, view, layer, or theme from any mode (Ctrl+P or Space Space)",
		studioStepPause,
	)
	r.model.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	r.model.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
}

func (r *studioDemoRecorder) runBibleAndOutlineDemo() {
	r.steps = append(r.steps, "Story Bible Split & Graph Tree")
	r.pressLeader('v', 'b')
	r.recordFrame(
		"Story Bible Split View [Space v b]",
		"Scrollable entity directory + Presence sparkline + Archetype form slots",
		studioCaptionPause,
	)
	r.pressKeys('x')
	r.recordFrame(
		"Story Bible Graph Tree [x / ]]",
		"Expanded h-m-m relationship tree with aligned branches and scrollable link list",
		studioCaptionPause,
	)
	r.model.Update(tea.MouseWheelMsg{X: studioWheelTreeX, Y: studioWheelTreeY, Button: tea.MouseWheelDown})
	r.recordFrame(
		"Mouse Wheel Scroll on Relationship Tree",
		"Scrollable graph tree and clickable rows — press Enter to follow links or Bksp to go back",
		studioStepPause,
	)

	r.steps = append(r.steps, "Outline Split & Corkboard")
	r.pressLeader('v', 'o')
	r.recordFrame(
		"Outline Split Dramaturgy [Space v o]",
		"Scene index paired with Beat, POV, Polarity, Goal, Conflict, Turn, and Change dossier",
		studioCaptionPause,
	)
	r.pressKeys('m')
	r.recordFrame(
		"3-Column Act Corkboard [m]",
		"Visual Act I / II / III scene cards with synopsis & beat placement",
		studioCaptionPause,
	)
}

func (r *studioDemoRecorder) runStatsSearchAndThemesDemo() {
	r.steps = append(r.steps, "Stats Overview & Snapshot Trends")
	r.pressLeader('v', 's')
	r.recordFrame(
		"Stats Dashboard · Overview & Pacing [Space v s]",
		"Readability & voice telemetry, scrollable chapter pacing chart (1-10 of 12), and 2D attribution",
		studioCaptionPause,
	)
	r.pressKeys('x')
	r.recordFrame(
		"Expanded All-Chapter Pacing [x]",
		"Inspect every chapter bar at once, scroll with j/k/wheel, or press Enter to jump to chapter",
		studioStepPause,
	)
	r.pressKeys('m')
	r.recordFrame(
		"Stats Sub-Tab 2 · Trends & Snapshots [m]",
		"Historical snapshot word-growth sparkline + per-chapter word & readability deltas vs working state",
		studioCaptionPause,
	)

	r.steps = append(r.steps, "Search & Derived Themes")
	r.pressLeader('v', 'f')
	r.pressKeys('/')
	for _, ch := range studioSearchTargetWord {
		r.model.Update(tea.KeyPressMsg{Code: ch, Text: string(ch)})
	}
	r.model.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	r.recordFrame(
		"Local Search Split Preview [Space v f]",
		"Live query filtering with surrounding paragraph context & Enter-to-jump",
		studioCaptionPause,
	)

	r.pressLeader('v', 'm')
	for _, preset := range []string{"catppuccin", "nord", "gruvbox", "midnight"} {
		r.pressColonCommand("theme:" + preset)
		r.recordFrame(
			"Derived Theme Engine [:theme:"+preset+"]",
			"All surface elevations & contrast badges mathematically derived from seed colors",
			studioStepPause,
		)
	}
}

func (r *studioDemoRecorder) writeArtifacts(ctx context.Context, outDir string) (e2e.Artifacts, error) {
	castPath := filepath.Join(outDir, "studio-demo.cast")
	var buf strings.Builder
	header, _ := json.Marshal(map[string]any{
		"version": asciicastVersion,
		"width":   e2e.TermCols,
		"height":  e2e.TermRows,
		"title":   "novel studio Interactive TUI Demo",
		"env":     map[string]string{"SHELL": "/bin/bash", "TERM": "xterm-256color"},
	})
	buf.Write(header)
	buf.WriteByte('\n')
	t := 0.0
	for _, fr := range r.frames {
		payload := "\x1b[H\x1b[2J" + strings.Join(fr.Lines, "\r\n")
		ev, _ := json.Marshal([]any{t, "o", payload})
		buf.Write(ev)
		buf.WriteByte('\n')
		t += fr.Duration
	}
	if err := os.WriteFile(castPath, []byte(buf.String()), filePerm); err != nil {
		return e2e.Artifacts{}, err
	}

	tapePath := filepath.Join(outDir, "studio-demo.tape")
	tape := `# VHS reference tape matching pkg/e2e/studiodemo RunStudioDemoScenario
Output studio-demo.gif
Output studio-demo.mp4
Set FontSize 14
Set Width 1428
Set Height 708
Set TypingSpeed 25ms

Type "novel studio"
Enter
Sleep 2s
`
	if err := os.WriteFile(tapePath, []byte(tape), filePerm); err != nil {
		return e2e.Artifacts{}, err
	}
	mp4Path, gifPath, err := e2e.EncodeNamedMP4AndGIF(ctx, r.frames, outDir, "studio-demo")
	if err != nil {
		return e2e.Artifacts{}, err
	}
	return e2e.Artifacts{
		CastPath: castPath,
		GIFPath:  gifPath,
		MP4Path:  mp4Path,
		TapePath: tapePath,
	}, nil
}

func seedStudioDemoProject(dir string) (*storage.Project, error) {
	proj, err := storage.InitProject(dir, "The Ash Clock", "Clara Vance", core.ProseFormatNEOHTML)
	if err != nil {
		return nil, err
	}
	if err := seedDemoChaptersAndSnapshots(proj); err != nil {
		return nil, err
	}
	if err := seedDemoBibleOutlineAndComments(proj); err != nil {
		return nil, err
	}
	return storage.OpenProject(dir)
}

func seedDemoChaptersAndSnapshots(proj *storage.Project) error {
	demoParas := []string{
		"Clara Vance stepped onto Blackwood Station just as the brass bell tolled above the frost-rimmed iron arch.",
		"Steam hissed across the platform tiles while Julian Mercer checked the pendulum chronometer in silence.",
		"\"The meridian clock just dropped twelve seconds,\" Julian murmured, holding his lantern near the copper dials.",
		"Beyond the glass vault, gears began turning backward inside the bell tower of the Clockmakers' Guild.",
		"Clara knew immediately that someone had altered the primary mainspring before dawn.",
		"Every chronometer along the embankment quivered, needles trembling toward winter solstice.",
		"It was not just cold; it felt rather like an ancient mechanism waking beneath the cobbles.",
		"Julian tapped the cracked astrolabe lens. \"If the tower locks before midnight, the whole ward freezes in time.\"",
		"Clara tucked the brass schematic beneath her coat and crossed toward the foundry stairwell.",
		"Down below, coal smoke curled through bronze grating where apprentice smiths tended the furnace.",
		"\"Hold the sluice gate!\" Mara shouted over the roar of steam.",
		"With one sharp wrench on the governor valve, Clara steadied the trembling astrolabe needle.",
	}
	ch1ID := proj.Manifest.ChapterOrder[0]
	proj.Manifest.ChapterTitles[ch1ID] = "Clockwork Dawn"
	_ = proj.SaveManifest()

	for cNum := 1; cNum <= studioDemoChapters; cNum++ {
		var chID string
		if cNum == 1 {
			chID = ch1ID
		} else {
			created, err := proj.CreateChapter(fmt.Sprintf("Mechanism %02d", cNum), "")
			if err != nil {
				return err
			}
			chID = created
		}
		sc := buildDemoScene(chID, cNum, demoParas)
		if _, err := proj.SaveChapter(chID, []core.Scene{sc}); err != nil {
			return err
		}
	}
	return createProgressiveDemoSnapshots(proj, ch1ID, demoParas)
}

func buildDemoScene(chID string, chNum int, demoParas []string) core.Scene {
	paras := make([]core.Paragraph, len(demoParas))
	for i, txt := range demoParas {
		paras[i] = core.Paragraph{
			Index:     i,
			HTML:      "<p>" + txt + "</p>",
			PlainText: txt,
		}
	}
	return core.Scene{
		ID:          chID + "#s1",
		ChapterID:   chID,
		ChapterNum:  chNum,
		SceneInChap: 1,
		Title:       fmt.Sprintf("Ch%d Opening", chNum),
		Paragraphs:  paras,
	}
}

func createProgressiveDemoSnapshots(proj *storage.Project, ch1ID string, baseParas []string) error {
	if _, err := snapshot.CreateSnapshot(proj, "m"); err != nil {
		return err
	}
	ch1, err := proj.LoadChapter(ch1ID, 1)
	if err != nil {
		return err
	}
	extra1 := "Lantern embers drifted past the iron catwalk while Clara memorized every tooth of the escapement gear."
	ch1.Scenes[0].Paragraphs = append(ch1.Scenes[0].Paragraphs, core.Paragraph{
		Index: len(baseParas), HTML: "<p>" + extra1 + "</p>", PlainText: extra1,
	})
	if _, err := proj.SaveChapter(ch1ID, ch1.Scenes); err != nil {
		return err
	}
	if _, err := snapshot.CreateSnapshot(proj, "m"); err != nil {
		return err
	}
	extra2 := "Julian locked the vault bolt behind them, listening as the bronze mainspring settled into its true cadence."
	ch1.Scenes[0].Paragraphs = append(ch1.Scenes[0].Paragraphs, core.Paragraph{
		Index: len(baseParas) + 1, HTML: "<p>" + extra2 + "</p>", PlainText: extra2,
	})
	_, err = proj.SaveChapter(ch1ID, ch1.Scenes)
	return err
}

func seedDemoBibleOutlineAndComments(proj *storage.Project) error {
	if err := seedDemoBibleGraph(proj); err != nil {
		return err
	}
	ch1ID := proj.Manifest.ChapterOrder[0]
	ch2ID := proj.Manifest.ChapterOrder[1]
	_ = proj.SaveSceneSheets(ch1ID, []core.SceneSheet{{
		ID: ch1ID + "#s1", ChapterID: ch1ID, SceneInChap: 1, Title: "Arrival at Blackwood",
		Synopsis: "Clara detects the twelve-second meridian slip.", Status: core.StatusDraft,
		POV: "Clara", Polarity: core.PolarityNegative, Goal: "Inspect the meridian clock",
		Conflict: "Clockmakers' Guild lockdown", Turn: "Mainspring runs backward", Change: "Descends into foundry",
	}})
	_ = proj.SaveSceneSheets(ch2ID, []core.SceneSheet{{
		ID: ch2ID + "#s1", ChapterID: ch2ID, SceneInChap: 1, Title: "Foundry Governor",
		Synopsis: "Mara and Clara stabilize the pressure valve.", Status: core.StatusRevised,
		POV: "Clara", Polarity: core.PolarityPositive, Goal: "Stabilize steam pressure",
		Conflict: "Frozen governor wheel", Turn: "Mainspring locks cleanly", Change: "Discovers tampering marks",
	}})
	if _, err := outline.InitOutline(proj, "three-act",
		"An horologist races to halt an inverted meridian clockwork tower."); err != nil {
		return err
	}
	_, _ = outline.AssignSceneToBeat(proj, "", ch1ID+"#s1", "inciting")
	_, _ = outline.AssignSceneToBeat(proj, "", proj.Manifest.ChapterOrder[studioChapterIndexMid]+"#s1", "midpoint")
	_, _ = outline.AssignSceneToBeat(proj, "", proj.Manifest.ChapterOrder[studioDemoChapters-1]+"#s1", "climax")

	ch1, err := proj.LoadChapter(ch1ID, 1)
	if err != nil {
		return err
	}
	_, _ = comments.AddComment(proj, core.Comment{
		Scope: core.ScopeParagraph, TargetID: ch1ID + "#s1", ParagraphIdx: 1,
		Kind: "line_edit", Author: "Clara", Body: "Sharpen tactile cold around the chronometer.",
	})
	if len(ch1.Scenes) > 0 && len(ch1.Scenes[0].Paragraphs) > 2 {
		_, _ = attribution.RecordDiff(proj, ch1ID+"#s1", "", ch1.Scenes[0].Paragraphs[0].PlainText,
			"Clara", "studio", attribution.ModeHuman)
		_, _ = attribution.RecordDiff(proj, ch1ID+"#s1", ch1.Scenes[0].Paragraphs[0].PlainText,
			ch1.Scenes[0].Paragraphs[0].PlainText+"\n"+ch1.Scenes[0].Paragraphs[1].PlainText,
			"Julian", "agent", attribution.ModeAI)
		_, _ = attribution.RecordDiff(proj, ch1ID+"#s1",
			ch1.Scenes[0].Paragraphs[0].PlainText+"\n"+ch1.Scenes[0].Paragraphs[1].PlainText,
			ch1.Scenes[0].PlainText,
			"Clara", "studio", attribution.ModeHuman)
	}
	return nil
}

func seedDemoBibleGraph(proj *storage.Project) error {
	g, err := bible.LoadGraph(proj)
	if err != nil {
		return err
	}
	notes := []core.Note{
		{
			ID: studioClaraNoteID, Type: core.NoteTypeCharacter, Title: "Clara Vance",
			Aliases: []string{"Watchmaker"}, InjectInContext: true,
			Body: "Senior horologist investigating why Blackwood Station's meridian chronograph reversed at dawn.",
			Fields: map[string]string{
				"role":       "Protagonist",
				"occupation": "Master Horologist",
				"goal":       "Restore the meridian escapement before solstice lock",
				"secret":     "Forged the 1901 calibration key",
			},
		},
		{
			ID: "char-julian", Type: core.NoteTypeCharacter, Title: "Julian Mercer",
			Aliases: []string{"Julian"}, Body: "Archivist of pendulum logs.",
			Fields: map[string]string{"role": "Ally", "occupation": "Station Archivist"},
		},
		{
			ID: "char-mara", Type: core.NoteTypeCharacter, Title: "Mara",
			Body:   "Chief foundry engineer keeping the sub-station turbines running.",
			Fields: map[string]string{"role": "Engineer", "occupation": "Foundry Lead"},
		},
		{
			ID: "loc-blackwood", Type: core.NoteTypeLocation, Title: "Blackwood Station",
			Aliases: []string{"the vault"}, Body: "Glass-vaulted iron rail terminal housing the meridian tower.",
			Fields: map[string]string{"region": "Lower Embankment", "atmosphere": "Coal smoke & bronze resonance"},
		},
		{
			ID: "fac-guild", Type: core.NoteTypeFaction, Title: "Clockmakers' Guild",
			Body: "Guarded custodians of the sovereign meridian chronometers.",
		},
		{
			ID: "obj-astrolabe", Type: core.NoteTypeObject, Title: "astrolabe",
			Body: "Cracked brass navigation sight attuned to meridian drift.",
		},
	}
	for _, n := range notes {
		if _, uErr := bible.UpsertNote(proj, g, n); uErr != nil {
			return uErr
		}
	}
	edges := []core.Edge{
		{From: studioClaraNoteID, To: "char-julian", Category: "relationship", Label: "trusted archivist partner"},
		{From: studioClaraNoteID, To: "loc-blackwood", Category: "location", Label: "stationed at meridian tower"},
		{From: studioClaraNoteID, To: "fac-guild", Category: "affiliation", Label: "senior horologist"},
		{From: studioClaraNoteID, To: "obj-astrolabe", Category: "possession", Label: "carries cracked sight"},
		{From: studioClaraNoteID, To: "char-mara", Category: "relationship", Label: "foundry confidante"},
	}
	for _, e := range edges {
		_, _ = bible.AddOrUpdateEdge(proj, g, e)
	}
	return nil
}
