package e2e

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/darkliquid/novel-mcp/pkg/attribution"
	"github.com/darkliquid/novel-mcp/pkg/core"
	"github.com/darkliquid/novel-mcp/pkg/snapshot"
	"github.com/darkliquid/novel-mcp/pkg/storage"
)

const (
	actOne         = 1
	actTwo         = 2
	actThree       = 3
	actFour        = 4
	actFive        = 5
	actSix         = 6
	actSeven       = 7
	expectedNotes  = 3
	maxWalkParents = 6
	flagAuthor     = "--author"
)

// Options configures a multi-author end-to-end scenario run.
type Options struct {
	WorkRoot   string
	NovelBin   string
	RecordDir  string
	FastRecord bool
}

// Artifacts holds file paths generated when RecordDir is set.
type Artifacts struct {
	CastPath string `json:"castPath,omitempty"`
	GIFPath  string `json:"gifPath,omitempty"`
	MP4Path  string `json:"mp4Path,omitempty"`
	TapePath string `json:"tapePath,omitempty"`
}

// ActReport captures summary verification state for one scenario act.
type ActReport struct {
	Act         int      `json:"act"`
	Name        string   `json:"name"`
	Highlights  []string `json:"highlights,omitempty"`
	Conflicts   int      `json:"conflicts,omitempty"`
	TotalWords  int      `json:"totalWords,omitempty"`
	NoteWords   int      `json:"noteWords,omitempty"`
	AIWords     int      `json:"aiWords,omitempty"`
	HumanWords  int      `json:"humanWords,omitempty"`
	EditedAIW   int      `json:"editedAiWords,omitempty"`
	SnapshotRef string   `json:"snapshotRef,omitempty"`
}

// ScenarioReport summarizes the completed 7-act E2E run and optional demo files.
type ScenarioReport struct {
	WorkRoot  string      `json:"workRoot"`
	Acts      []ActReport `json:"acts"`
	Artifacts *Artifacts  `json:"artifacts,omitempty"`
}

// RunMultiAuthorScenario executes and asserts all 7 acts of the multi-author
// workflow, optionally recording a split-pane tmux/ffmpeg demo into opts.RecordDir.
func RunMultiAuthorScenario(ctx context.Context, opts Options) (*ScenarioReport, error) {
	workRoot := opts.WorkRoot
	if workRoot == "" {
		tmp, err := os.MkdirTemp("", "novel-e2e-*")
		if err != nil {
			return nil, fmt.Errorf("e2e: create temp work root: %w", err)
		}
		workRoot = tmp
	} else if err := os.MkdirAll(workRoot, dirPerm); err != nil {
		return nil, fmt.Errorf("e2e: mkdir work root: %w", err)
	}

	binPath, err := ensureNovelBinary(ctx, opts.NovelBin, workRoot)
	if err != nil {
		return nil, err
	}
	opts.NovelBin = binPath

	dr, err := newDemoRunner(ctx, opts, workRoot)
	if err != nil {
		return nil, err
	}
	report := &ScenarioReport{WorkRoot: workRoot}

	if err := runAllActs(ctx, dr, report); err != nil {
		if opts.RecordDir != "" {
			_, _ = dr.runTmux(ctx, "kill-server")
		}
		return report, err
	}

	arts, hasArts, err := dr.finish(ctx)
	if err != nil {
		return report, err
	}
	if hasArts {
		report.Artifacts = &arts
	}
	return report, nil
}

func runAllActs(ctx context.Context, dr *demoRunner, report *ScenarioReport) error {
	steps := []func(context.Context, *demoRunner) (ActReport, error){
		runAct1Clone,
		runAct2Agents,
		runAct3FirstSync,
		runAct4ExternalEdits,
		runAct5SecondSync,
		runAct6Conflict,
		runAct7Rollback,
	}
	for _, fn := range steps {
		act, err := fn(ctx, dr)
		if err != nil {
			return err
		}
		report.Acts = append(report.Acts, act)
	}
	if len(report.Acts) != actSeven {
		return fmt.Errorf("expected %d acts, ran %d", actSeven, len(report.Acts))
	}
	return nil
}

func runAct1Clone(ctx context.Context, dr *demoRunner) (ActReport, error) {
	dr.setBanner(ctx, "ACT I / VII — Shared Hub & Local Working Copies",
		"Initialize hub project and clone separate working dirs for Alice & Bob")

	if _, err := dr.execDirect(
		ctx, actorAlice, dr.workRoot,
		"init", dr.hubDir, "--title", "The Glass Meridian", flagAuthor, "Alice",
	); err != nil {
		return ActReport{}, err
	}
	hubProj, err := storage.OpenProject(dr.hubDir)
	if err != nil {
		return ActReport{}, err
	}
	dr.chID = hubProj.Manifest.ChapterOrder[0]
	dr.sceneID = dr.chID + "#s1"

	if err := dr.runVisualPair(
		ctx,
		dr.workRoot, []string{"sync", "clone", flagAuthor, "Alice", dr.hubDir, dr.aliceDir},
		dr.workRoot, []string{"sync", "clone", flagAuthor, "Bob", dr.hubDir, dr.bobDir},
	); err != nil {
		return ActReport{}, err
	}
	if err := dr.cdPane(ctx, actorAlice, dr.aliceDir); err != nil {
		return ActReport{}, err
	}
	if err := dr.cdPane(ctx, actorBob, dr.bobDir); err != nil {
		return ActReport{}, err
	}

	for _, dir := range []string{dr.aliceDir, dr.bobDir} {
		proj, err := storage.OpenProject(dir)
		if err != nil {
			return ActReport{}, err
		}
		if proj.Manifest.Novel == nil || proj.Manifest.Novel.Sync.HubPath == "" {
			return ActReport{}, fmt.Errorf("working copy %s missing sync hub path", dir)
		}
		resolvedHub := proj.Manifest.Novel.Sync.HubPath
		if !filepath.IsAbs(resolvedHub) {
			resolvedHub = filepath.Join(dir, resolvedHub)
		}
		if filepath.Clean(resolvedHub) != filepath.Clean(dr.hubDir) {
			return ActReport{}, fmt.Errorf("working copy %s linked to %s, want %s", dir, resolvedHub, dr.hubDir)
		}
		if _, err := os.Stat(filepath.Join(dir, ".novel", "sync-base", "book.json")); err != nil {
			return ActReport{}, fmt.Errorf("missing sync-base in %s: %w", dir, err)
		}
	}

	return ActReport{
		Act:        actOne,
		Name:       "Shared Hub & Working Copy Clones",
		Highlights: []string{"Initialized The Glass Meridian in dropbox-hub", "Cloned alice-work & bob-work"},
	}, nil
}

func runAct2Agents(ctx context.Context, dr *demoRunner) (ActReport, error) {
	dr.setBanner(ctx, "ACT II / VII — Parallel Agent Work (AI Attribution)",
		"Alice drafts outline & Scene 1 with agent (--ai); Bob creates characters & MCP Bible graph")

	aliceSceneMD := filepath.Join(dr.draftsDir, "alice-ch1-s1.md")
	prose := "Above the shattered glass dome of Aethelgard Observatory, the brass astrolabe hummed with a cold " +
		"violet resonance that made Kaelen Vance steady his breath. The instruments had been silent " +
		"for thirty winters.\n\nBelow the balcony, fog rolled across the iron bridges of the upper citadel " +
		"while the chronicle bells chimed midnight."
	if err := os.WriteFile(aliceSceneMD, []byte(prose+"\n"), filePerm); err != nil {
		return ActReport{}, err
	}

	if err := dr.runVisualPair(
		ctx,
		dr.aliceDir, []string{
			"outline", "init", "three-act",
			"--premise", "An astronomer discovers the meridian chronograph is running backward.",
		},
		dr.bobDir, []string{
			"note", "upsert", "--id", "char-kaelen", "--type", "character", "--title", "Kaelen Vance",
			"--alias", "Kaelen", "--ai", flagAuthor, "Bob",
			"--body", "Senior horologist at Aethelgard Observatory. Guarded and haunted by the thirty-year silence.",
		},
	); err != nil {
		return ActReport{}, err
	}

	if err := dr.runVisualOnly(
		ctx, actorAlice, dr.aliceDir,
		"note", "upsert", "--id", "note-outline-ch1", "--type", "plot", "--title", "Chapter 1 Beat Sheet",
		"--ai", flagAuthor, "Alice",
		"--body", "Scene 1: Kaelen detects the violet resonance. Scene 2: Sera unlocks the pendulum vault.",
	); err != nil {
		return ActReport{}, err
	}

	// Bob also exercises the real MCP stdio server to add location + edge.
	if err := callBobMCPObservatory(ctx, dr.novelBin, dr.bobDir, dr.xdgDir(actorBob)); err != nil {
		return ActReport{}, err
	}

	if err := dr.runVisualPair(
		ctx,
		dr.aliceDir, []string{
			"scene", "write", "1", "--file", "../drafts/alice-ch1-s1.md", "--ai", flagAuthor, "Alice",
		},
		dr.bobDir, []string{"note", "list"},
	); err != nil {
		return ActReport{}, err
	}

	repA, err := readAttributionJSON(ctx, dr, actorAlice, dr.aliceDir, false)
	if err != nil {
		return ActReport{}, err
	}
	if repA.Overall.AIWords == 0 || repA.Overall.HumanWords != 0 || repA.NotesOverall.AIWords == 0 {
		return ActReport{}, fmt.Errorf("expected 100%% AI attribution in Act II for Alice, got %+v", repA)
	}
	repB, err := readAttributionJSON(ctx, dr, actorBob, dr.bobDir, false)
	if err != nil {
		return ActReport{}, err
	}
	if repB.NotesOverall.AIWords == 0 || !slices.Contains(repB.NotesOverall.Contributors, "Bob:ai") {
		return ActReport{}, fmt.Errorf("expected Bob:ai Bible notes in Act II, got %+v", repB.NotesOverall)
	}

	return ActReport{
		Act:        actTwo,
		Name:       "Parallel Agent Outlining & Character Design",
		TotalWords: repA.Overall.TotalWords,
		NoteWords:  repA.NotesOverall.TotalWords + repB.NotesOverall.TotalWords,
		AIWords:    repA.Overall.AIWords,
		Highlights: []string{"Alice agent wrote Ch1 beat sheet & Scene 1", "Bob agent created notes & links via MCP"},
	}, nil
}

func runAct3FirstSync(ctx context.Context, dr *demoRunner) (ActReport, error) {
	dr.setBanner(ctx, "ACT III / VII — First Sync & Cross-Author Attribution Check",
		"Push Alice & Bob work to hub -> inspect attribution, notes, and stats on both machines")

	if err := dr.runVisualOnly(ctx, actorAlice, dr.aliceDir, "sync", flagAuthor, "Alice"); err != nil {
		return ActReport{}, err
	}
	if err := dr.runVisualOnly(ctx, actorBob, dr.bobDir, "sync", flagAuthor, "Bob"); err != nil {
		return ActReport{}, err
	}
	if err := dr.runVisualOnly(ctx, actorAlice, dr.aliceDir, "sync", flagAuthor, "Alice"); err != nil {
		return ActReport{}, err
	}

	repA, err := readAttributionJSON(ctx, dr, actorAlice, dr.aliceDir, true)
	if err != nil {
		return ActReport{}, err
	}
	repB, err := readAttributionJSON(ctx, dr, actorBob, dr.bobDir, true)
	if err != nil {
		return ActReport{}, err
	}
	if repA.Overall.TotalWords != repB.Overall.TotalWords ||
		repA.NotesOverall.TotalWords != repB.NotesOverall.TotalWords ||
		!slices.Contains(repA.NotesOverall.Contributors, "Alice:ai") ||
		!slices.Contains(repA.NotesOverall.Contributors, "Bob:ai") {
		return ActReport{}, fmt.Errorf("act III attribution mismatch A=%+v B=%+v", repA, repB)
	}
	if len(repA.Notes) != expectedNotes || len(repB.Notes) != expectedNotes {
		return ActReport{}, fmt.Errorf("expected %d synced notes on both sides, got %d / %d",
			expectedNotes, len(repA.Notes), len(repB.Notes))
	}

	if err := dr.runPanePair(
		ctx,
		dr.aliceDir, []string{"stats"},
		dr.bobDir, []string{"stats"},
	); err != nil {
		return ActReport{}, err
	}

	return ActReport{
		Act:        actThree,
		Name:       "First Sync & 100% AI Convergence",
		TotalWords: repA.Overall.TotalWords,
		NoteWords:  repA.NotesOverall.TotalWords,
		AIWords:    repA.Overall.AIWords,
		Highlights: []string{"Converged 3 Story Bible notes + Scene 1", "Both sides verify Alice:ai + Bob:ai"},
	}, nil
}

func runAct4ExternalEdits(ctx context.Context, dr *demoRunner) (ActReport, error) {
	dr.setBanner(ctx, "ACT IV / VII — External Editor Intermission",
		"Both authors draft in external editors offline — no novel/MCP process running")

	dr.showIntermission("Authors edit chapters & notes externally in separate working copies", []string{
		"Alice opens chapters/ch-001.html",
		"Alice rewrites AI sentence #1 -> human_edited_ai",
		"Alice adds pure human sentence in Paragraph 0",
		"Bob opens chapters/ch-001.html & char-kaelen.md",
		"Bob appends human text to Paragraph 1 & adds Paragraph 2",
		"Bob adds detail to Kaelen Vance character note",
	})

	oldPara0 := "Above the shattered glass dome of Aethelgard Observatory, the brass astrolabe hummed with a cold " +
		"violet resonance that made Kaelen Vance steady his breath. The instruments had been silent for thirty winters."
	newPara0 := "Above the shattered glass dome of Aethelgard Observatory, the brass astrolabe hummed with a cold " +
		"violet resonance that made Kaelen steady his trembling hands. The instruments had been silent " +
		"for thirty winters. He opened his leather field journal and sketched the fracture lines " +
		"radiating from the meridian ring."
	chHTMLRel := filepath.Join("chapters", dr.chID+".html")
	if err := editRelativeFile(dr.aliceDir, chHTMLRel, func(s string) (string, error) {
		if !strings.Contains(s, oldPara0) {
			return "", fmt.Errorf("expected baseline Paragraph 0 in alice-work/%s", chHTMLRel)
		}
		return strings.Replace(s, oldPara0, newPara0, 1), nil
	}); err != nil {
		return ActReport{}, err
	}

	oldPara1 := "Below the balcony, fog rolled across the iron bridges of the upper citadel " +
		"while the chronicle bells chimed midnight.</p>"
	newPara1And2 := "Below the balcony, fog rolled across the iron bridges of the upper citadel " +
		"while the chronicle bells chimed midnight. Lanterns flickered along the parapet as the night " +
		"watch changed.</p>\n<p>Down in the subterranean pendulum vault, Chief Archivist Sera Lin " +
		"unlocked the copper chronograph and saw the gears turning backward.</p>"
	if err := editRelativeFile(dr.bobDir, chHTMLRel, func(s string) (string, error) {
		if !strings.Contains(s, oldPara1) {
			return "", fmt.Errorf("expected baseline Paragraph 1 in bob-work/%s", chHTMLRel)
		}
		return strings.Replace(s, oldPara1, newPara1And2, 1), nil
	}); err != nil {
		return ActReport{}, err
	}

	kaelenRel := filepath.Join("notes", "character", "char-kaelen.md")
	if err := editRelativeFile(dr.bobDir, kaelenRel, func(s string) (string, error) {
		return strings.TrimRight(s, "\n") +
			"\nHe carries the bronze key to the subterranean pendulum vault.\n", nil
	}); err != nil {
		return ActReport{}, err
	}

	return ActReport{
		Act:        actFour,
		Name:       "External Off-Terminal Editing",
		Highlights: []string{"Edited ch-001.html in both copies offline", "Edited char-kaelen.md externally"},
	}, nil
}

func editRelativeFile(baseDir, relPath string, transform func(string) (string, error)) error {
	root, err := os.OpenRoot(baseDir)
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()

	f, err := root.Open(relPath)
	if err != nil {
		return err
	}
	raw, rErr := io.ReadAll(f)
	_ = f.Close()
	if rErr != nil {
		return rErr
	}
	updated, tErr := transform(string(raw))
	if tErr != nil {
		return tErr
	}
	w, wErr := root.OpenFile(relPath, os.O_WRONLY|os.O_TRUNC, filePerm)
	if wErr != nil {
		return wErr
	}
	_, writeErr := w.WriteString(updated)
	closeErr := w.Close()
	if writeErr != nil {
		return writeErr
	}
	return closeErr
}

func runAct5SecondSync(ctx context.Context, dr *demoRunner) (ActReport, error) {
	dr.setBanner(ctx, "ACT V / VII — Second Sync & 2D (Author x Mode) Attribution",
		"Sync auto-snapshots, stamps external edits as human, and 3-way merges disjoint paragraphs")

	if err := dr.runVisualOnly(ctx, actorAlice, dr.aliceDir, "sync", flagAuthor, "Alice"); err != nil {
		return ActReport{}, err
	}
	if err := dr.runVisualOnly(ctx, actorBob, dr.bobDir, "sync", flagAuthor, "Bob"); err != nil {
		return ActReport{}, err
	}
	if err := dr.runVisualOnly(ctx, actorAlice, dr.aliceDir, "sync", flagAuthor, "Alice"); err != nil {
		return ActReport{}, err
	}

	repA, err := readAttributionJSON(ctx, dr, actorAlice, dr.aliceDir, true)
	if err != nil {
		return ActReport{}, err
	}
	repB, err := readAttributionJSON(ctx, dr, actorBob, dr.bobDir, true)
	if err != nil {
		return ActReport{}, err
	}

	if repA.Overall.HumanWords == 0 || repA.Overall.AIWords == 0 || repA.Overall.HumanEditedAIWords == 0 {
		return ActReport{}, fmt.Errorf("expected human, ai, and human_edited_ai words after Act V: %+v", repA.Overall)
	}
	if repA.Overall.TotalWords != repB.Overall.TotalWords ||
		!repA.Overall.MultiAuthor ||
		!slices.Contains(repA.Overall.Contributors, "Alice:human") ||
		!slices.Contains(repA.Overall.Contributors, "Bob:human") ||
		repA.NotesOverall.HumanWords == 0 {
		return ActReport{}, fmt.Errorf("act V multi-author attribution check failed A=%+v B=%+v", repA, repB)
	}

	if err := dr.runPanePair(
		ctx,
		dr.aliceDir, []string{"attribution", "inspect", "1"},
		dr.bobDir, []string{"stats"},
	); err != nil {
		return ActReport{}, err
	}

	return ActReport{
		Act:        actFive,
		Name:       "Disjoint Merge & 2D Attribution Matrix",
		TotalWords: repA.Overall.TotalWords,
		NoteWords:  repA.NotesOverall.TotalWords,
		AIWords:    repA.Overall.AIWords,
		HumanWords: repA.Overall.HumanWords,
		EditedAIW:  repA.Overall.HumanEditedAIWords,
		Highlights: []string{"0 merge conflicts", "Full human / ai / human_edited_ai breakdown across Alice & Bob"},
	}, nil
}

func runAct6Conflict(ctx context.Context, dr *demoRunner) (ActReport, error) {
	dr.setBanner(ctx, "ACT VI / VII — Same-Paragraph Conflict & Resolution",
		"Concurrent edits to Paragraph 1 trigger dual-keep merge + anchored sync_conflict comment")

	aliceLine := "Below the balcony, an electromagnetic squall extinguished every arc lamp across the citadel bridges."
	bobLine := "Below the balcony, thick river fog swallowed the iron bridges while the midnight bells echoed twice."
	if err := overwriteParaOne(dr.aliceDir, dr.chID, aliceLine); err != nil {
		return ActReport{}, err
	}
	if err := overwriteParaOne(dr.bobDir, dr.chID, bobLine); err != nil {
		return ActReport{}, err
	}

	if err := dr.runVisualOnly(ctx, actorAlice, dr.aliceDir, "sync", flagAuthor, "Alice"); err != nil {
		return ActReport{}, err
	}
	if err := dr.runVisualOnly(ctx, actorBob, dr.bobDir, "sync", flagAuthor, "Bob"); err != nil {
		return ActReport{}, err
	}

	cmtRaw, err := dr.runVisualReadJSON(
		ctx, actorBob, dr.bobDir, "comment", "list", "--kind", "sync_conflict",
	)
	if err != nil {
		return ActReport{}, err
	}
	var cmts []core.Comment
	if uErr := json.Unmarshal([]byte(cmtRaw), &cmts); uErr != nil {
		return ActReport{}, fmt.Errorf("decode sync_conflict comments: %w (raw=%s)", uErr, cmtRaw)
	}
	if len(cmts) == 0 {
		return ActReport{}, fmt.Errorf("expected sync_conflict comment, raw=%s", cmtRaw)
	}

	if err := dr.runVisualRead(ctx, actorBob, dr.bobDir, "scene", "read", "1"); err != nil {
		return ActReport{}, err
	}

	resolvedMD := filepath.Join(dr.draftsDir, "bob-resolved-s1.md")
	reloadedB, err := storage.OpenProject(dr.bobDir)
	if err != nil {
		return ActReport{}, err
	}
	chBNow, err := reloadedB.LoadChapter(dr.chID, 1)
	if err != nil {
		return ActReport{}, err
	}
	p0 := chBNow.Scenes[0].Paragraphs[0].PlainText
	p2 := chBNow.Scenes[0].Paragraphs[len(chBNow.Scenes[0].Paragraphs)-1].PlainText
	p1Unified := "Below the balcony, thick river fog swallowed the iron bridges " +
		"as an electromagnetic squall extinguished the arc lamps."
	if wErr := os.WriteFile(resolvedMD, []byte(p0+"\n\n"+p1Unified+"\n\n"+p2+"\n"), filePerm); wErr != nil {
		return ActReport{}, wErr
	}

	if err := dr.runVisualOnly(
		ctx, actorBob, dr.bobDir,
		"scene", "write", "1", "--file", "../drafts/bob-resolved-s1.md", flagAuthor, "Bob",
	); err != nil {
		return ActReport{}, err
	}
	if err := dr.runVisualOnly(ctx, actorBob, dr.bobDir, "comment", "resolve", cmts[0].ID); err != nil {
		return ActReport{}, err
	}
	if err := dr.runVisualOnly(ctx, actorBob, dr.bobDir, "sync", flagAuthor, "Bob"); err != nil {
		return ActReport{}, err
	}
	if err := dr.runVisualOnly(ctx, actorAlice, dr.aliceDir, "sync", flagAuthor, "Alice"); err != nil {
		return ActReport{}, err
	}

	return ActReport{
		Act:        actSix,
		Name:       "Same-Paragraph Conflict & Resolution",
		Conflicts:  len(cmts),
		Highlights: []string{"Preserved both versions non-destructively", "Filed and resolved sync_conflict comment"},
	}, nil
}

func overwriteParaOne(projDir, chID, text string) error {
	proj, err := storage.OpenProject(projDir)
	if err != nil {
		return err
	}
	ch, err := proj.LoadChapter(chID, 1)
	if err != nil {
		return err
	}
	ch.Scenes[0].Paragraphs[1].PlainText = text
	ch.Scenes[0].Paragraphs[1].HTML = "<p>" + text + "</p>"
	_, err = proj.SaveChapter(chID, ch.Scenes)
	return err
}

func runAct7Rollback(ctx context.Context, dr *demoRunner) (ActReport, error) {
	dr.setBanner(ctx, "ACT VII / VII — Mandatory Pre-Sync Snapshot Rollback",
		"Simulate accidental chapter corruption -> inspect pre-sync snapshots -> restore cleanly")

	projA, err := storage.OpenProject(dr.aliceDir)
	if err != nil {
		return ActReport{}, err
	}
	cleanChA, err := projA.LoadChapter(dr.chID, 1)
	if err != nil {
		return ActReport{}, err
	}

	corruptMD := filepath.Join(dr.draftsDir, "bob-corrupted.md")
	if wErr := os.WriteFile(corruptMD, []byte("CORRUPTED DRAFT — ACCIDENTAL OVERWRITE.\n"), filePerm); wErr != nil {
		return ActReport{}, wErr
	}
	if err := dr.runVisualOnly(
		ctx, actorBob, dr.bobDir,
		"scene", "write", "1", "--file", "../drafts/bob-corrupted.md", flagAuthor, "Bob",
	); err != nil {
		return ActReport{}, err
	}

	snapRaw, err := dr.runVisualReadJSON(ctx, actorBob, dr.bobDir, "snapshot", "list")
	if err != nil {
		return ActReport{}, err
	}
	var snaps []snapshot.Info
	if uErr := json.Unmarshal([]byte(snapRaw), &snaps); uErr != nil {
		return ActReport{}, uErr
	}
	preSyncName := ""
	for _, s := range snaps {
		if strings.Contains(s.Name, "-pre-sync-") {
			preSyncName = s.Name
			break
		}
	}
	if preSyncName == "" {
		return ActReport{}, fmt.Errorf("expected pre-sync snapshot in Bob history, got %+v", snaps)
	}

	if err := dr.runVisualRead(
		ctx, actorBob, dr.bobDir,
		"stats", "compare", "--from", preSyncName, "--to", "working",
	); err != nil {
		return ActReport{}, err
	}
	if err := dr.runVisualOnly(ctx, actorBob, dr.bobDir, "snapshot", "restore", preSyncName); err != nil {
		return ActReport{}, err
	}

	restoredB, err := storage.OpenProject(dr.bobDir)
	if err != nil {
		return ActReport{}, err
	}
	restoredChB, err := restoredB.LoadChapter(dr.chID, 1)
	if err != nil {
		return ActReport{}, err
	}
	if restoredChB.WordCount != cleanChA.WordCount ||
		!strings.Contains(restoredChB.Scenes[0].PlainText, "electromagnetic squall") {
		return ActReport{}, fmt.Errorf("snapshot restore mismatch: A=%d words B=%d words",
			cleanChA.WordCount, restoredChB.WordCount)
	}

	if err := dr.runVisualRead(ctx, actorAlice, dr.aliceDir, "overview"); err != nil {
		return ActReport{}, err
	}
	if err := dr.runVisualRead(ctx, actorBob, dr.bobDir, "attribution"); err != nil {
		return ActReport{}, err
	}

	return ActReport{
		Act:         actSeven,
		Name:        "Mandatory Pre-Sync Snapshot Rollback",
		TotalWords:  restoredChB.WordCount,
		SnapshotRef: preSyncName,
		Highlights:  []string{"Restored intact manuscript from " + preSyncName, "RESTORED CLEANLY"},
	}, nil
}

func readAttributionJSON(
	ctx context.Context,
	dr *demoRunner,
	actor paneActor,
	workDir string,
	visual bool,
) (attribution.ProjectReport, error) {
	var raw string
	var err error
	if visual {
		raw, err = dr.runVisualReadJSON(ctx, actor, workDir, "attribution")
	} else {
		raw, err = dr.execDirect(ctx, actor, workDir, "--json", "attribution")
	}
	if err != nil {
		return attribution.ProjectReport{}, err
	}
	var rep attribution.ProjectReport
	if uErr := json.Unmarshal([]byte(raw), &rep); uErr != nil {
		return attribution.ProjectReport{}, fmt.Errorf("decode attribution json: %w", uErr)
	}
	return rep, nil
}

func callBobMCPObservatory(ctx context.Context, novelBin, bobDir, xdgBob string) error {
	cmd := exec.CommandContext(ctx, novelBin, "-p", bobDir, "mcp", flagAuthor, "Bob", "--policy", "autonomous")
	cmd.Env = append(os.Environ(), "XDG_CONFIG_HOME="+xdgBob)
	client := sdkmcp.NewClient(&sdkmcp.Implementation{Name: "e2e-agent-bob", Version: "1.0.0"}, nil)
	session, err := client.Connect(ctx, &sdkmcp.CommandTransport{Command: cmd}, nil)
	if err != nil {
		return fmt.Errorf("connect Bob MCP stdio server: %w", err)
	}
	defer func() { _ = session.Close() }()

	if _, cErr := session.CallTool(ctx, &sdkmcp.CallToolParams{
		Name: "upsert_note",
		Arguments: map[string]any{
			"id":    "loc-observatory",
			"type":  "location",
			"title": "Aethelgard Observatory",
			"body":  "High-altitude brass and glass observatory perched above the iron bridges of the citadel.",
		},
	}); cErr != nil {
		return fmt.Errorf("mcp upsert_note loc-observatory: %w", cErr)
	}
	if _, lErr := session.CallTool(ctx, &sdkmcp.CallToolParams{
		Name: "link_entities",
		Arguments: map[string]any{
			"from":     "char-kaelen",
			"to":       "loc-observatory",
			"category": "location",
			"label":    "stationed_at",
		},
	}); lErr != nil {
		return fmt.Errorf("mcp link_entities: %w", lErr)
	}
	resAttr, aErr := session.CallTool(ctx, &sdkmcp.CallToolParams{
		Name: "get_attribution",
	})
	if aErr != nil {
		return fmt.Errorf("mcp get_attribution: %w", aErr)
	}
	if resAttr.IsError {
		return fmt.Errorf("mcp get_attribution tool error: %+v", resAttr)
	}
	return nil
}

func ensureNovelBinary(ctx context.Context, override, workRoot string) (string, error) {
	if strings.TrimSpace(override) != "" {
		return override, nil
	}
	repoRoot, err := findModuleRoot()
	if err != nil {
		return "", err
	}
	outBin := filepath.Join(workRoot, "bin", "novel-built")
	if mErr := os.MkdirAll(filepath.Dir(outBin), dirPerm); mErr != nil {
		return "", mErr
	}
	cmd := exec.CommandContext(ctx, "go", "build", "-trimpath", "-o", outBin, "./cmd/novel")
	cmd.Dir = repoRoot
	if out, bErr := cmd.CombinedOutput(); bErr != nil {
		return "", fmt.Errorf("build novel binary: %w\n%s", bErr, strings.TrimSpace(string(out)))
	}
	return outBin, nil
}

func findModuleRoot() (string, error) {
	dir, err := os.Getwd()
	if err != nil {
		return "", err
	}
	for range maxWalkParents {
		if _, sErr := os.Stat(filepath.Join(dir, "go.mod")); sErr == nil {
			return dir, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	return "", errors.New("could not locate go.mod walking up from working directory")
}
