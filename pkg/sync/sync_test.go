package sync_test

import (
	"context"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/darkliquid/novel-mcp/pkg/attribution"
	"github.com/darkliquid/novel-mcp/pkg/bible"
	"github.com/darkliquid/novel-mcp/pkg/core"
	"github.com/darkliquid/novel-mcp/pkg/snapshot"
	"github.com/darkliquid/novel-mcp/pkg/storage"
	novelsync "github.com/darkliquid/novel-mcp/pkg/sync"
)

func TestMultiAuthorHubSyncAndAttribution(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	hubDir := filepath.Join(root, "dropbox-hub")
	aliceDir := filepath.Join(root, "alice-work")
	bobDir := filepath.Join(root, "bob-work")

	hubProj, err := storage.InitProject(hubDir, "Shared Sky", "Alice", core.ProseFormatNEOHTML)
	if err != nil {
		t.Fatal(err)
	}
	chID := hubProj.Manifest.ChapterOrder[0]
	if _, err := hubProj.SaveChapter(chID, []core.Scene{{
		ID: chID + "#s1", ChapterID: chID, ChapterNum: 1, SceneInChap: 1,
		Paragraphs: []core.Paragraph{
			{Index: 0, HTML: "<p>Original opening line.</p>", PlainText: "Original opening line."},
			{Index: 1, HTML: "<p>Original second line.</p>", PlainText: "Original second line."},
		},
	}}); err != nil {
		t.Fatal(err)
	}

	aliceProj, err := novelsync.CloneHub(hubDir, aliceDir, "Alice")
	if err != nil {
		t.Fatal(err)
	}
	bobProj, err := novelsync.CloneHub(hubDir, bobDir, "Bob")
	if err != nil {
		t.Fatal(err)
	}

	// Alice edits paragraph 0 externally (simulating NEO Editor) + writes an AI paragraph via agent.
	aliceAI := "Mechanical gulls circled overhead above rusted cranes."
	if _, err := aliceProj.SaveChapter(chID, []core.Scene{{
		ID: chID + "#s1", ChapterID: chID, ChapterNum: 1, SceneInChap: 1,
		Paragraphs: []core.Paragraph{
			{Index: 0, HTML: "<p>Alice revised the opening storm.</p>", PlainText: "Alice revised the opening storm."},
			{Index: 1, HTML: "<p>Original second line.</p>", PlainText: "Original second line."},
			{Index: 2, HTML: "<p>" + aliceAI + "</p>", PlainText: aliceAI},
		},
	}}); err != nil {
		t.Fatal(err)
	}
	if _, err := attribution.RecordDiff(
		aliceProj,
		chID+"#s1",
		"",
		aliceAI,
		"Alice",
		"mcp-agent",
		attribution.ModeAI,
	); err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()
	resAlice, err := novelsync.Sync(ctx, aliceProj, novelsync.Options{Author: "Alice"})
	if err != nil {
		t.Fatalf("alice sync failed: %v", err)
	}
	if !strings.Contains(resAlice.PreSyncSnapshot, "-pre-sync-") || resAlice.HumanSentencesStamped == 0 {
		t.Fatalf("expected pre-sync snapshot and stamped human sentence for Alice: %+v", resAlice)
	}

	// Bob concurrently edited paragraph 1 externally and added a Bible note before syncing.
	if _, err := bobProj.SaveChapter(chID, []core.Scene{{
		ID: chID + "#s1", ChapterID: chID, ChapterNum: 1, SceneInChap: 1,
		Paragraphs: []core.Paragraph{
			{Index: 0, HTML: "<p>Original opening line.</p>", PlainText: "Original opening line."},
			{
				Index:     1,
				HTML:      "<p>Bob expanded the pier tension cleanly.</p>",
				PlainText: "Bob expanded the pier tension cleanly.",
			},
		},
	}}); err != nil {
		t.Fatal(err)
	}
	bobGraph, _ := bible.LoadGraph(bobProj)
	if _, err := bible.UpsertNote(bobProj, bobGraph, core.Note{
		ID: "north-pier", Type: core.NoteTypeLocation, Title: "North Pier", Body: "Weathered iron pilings.",
	}); err != nil {
		t.Fatal(err)
	}

	resBob, err := novelsync.Sync(ctx, bobProj, novelsync.Options{Author: "Bob"})
	if err != nil {
		t.Fatalf("bob sync failed: %v", err)
	}
	if len(resBob.Conflicts) != 0 || resBob.ChaptersMerged == 0 {
		t.Fatalf("expected clean disjoint paragraph merge for Bob: %+v", resBob)
	}

	// Alice pulls Bob's merged changes.
	if _, err := novelsync.Sync(ctx, aliceProj, novelsync.Options{Author: "Alice"}); err != nil {
		t.Fatalf("alice second sync failed: %v", err)
	}

	mergedCh, err := aliceProj.LoadChapter(chID, 1)
	if err != nil {
		t.Fatal(err)
	}
	joined := mergedCh.Scenes[0].PlainText
	if !strings.Contains(joined, "Alice revised") ||
		!strings.Contains(joined, "Bob expanded") ||
		!strings.Contains(joined, "Mechanical gulls") {
		t.Fatalf("expected both Alice's and Bob's paragraphs after merge:\n%s", joined)
	}

	rep, err := attribution.AnalyzeProject(aliceProj)
	if err != nil {
		t.Fatal(err)
	}
	if !rep.Overall.MultiAuthor ||
		!slices.Contains(rep.Overall.Contributors, "Alice:human") ||
		!slices.Contains(rep.Overall.Contributors, "Alice:ai") ||
		!slices.Contains(rep.Overall.Contributors, "Bob:human") {
		t.Fatalf("expected 2D multi-author attribution tuples, got %+v", rep.Overall)
	}

	snaps, _ := snapshot.ListSnapshots(aliceProj)
	if len(snaps) < 2 {
		t.Fatalf("expected pre-sync snapshots saved on Alice working copy, got %d", len(snaps))
	}
}

func TestGitSyncDivergedBranches(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available")
	}
	t.Parallel()
	root := t.TempDir()
	remoteDir := filepath.Join(root, "remote.git")
	aliceDir := filepath.Join(root, "alice-git")
	bobDir := filepath.Join(root, "bob-git")

	runGitTest(t, root, "init", "--bare", remoteDir)
	runGitTest(t, root, "clone", remoteDir, aliceDir)
	configureGitUser(t, aliceDir, "Alice")

	projA, err := storage.InitProject(aliceDir, "Git Novel", "Alice", core.ProseFormatNEOHTML)
	if err != nil {
		t.Fatal(err)
	}
	chID := projA.Manifest.ChapterOrder[0]
	if _, err := projA.SaveChapter(chID, []core.Scene{{
		ID: chID + "#s1", ChapterID: chID, ChapterNum: 1, SceneInChap: 1,
		Paragraphs: []core.Paragraph{
			{Index: 0, HTML: "<p>Baseline first line.</p>", PlainText: "Baseline first line."},
			{Index: 1, HTML: "<p>Baseline second line.</p>", PlainText: "Baseline second line."},
		},
	}}); err != nil {
		t.Fatal(err)
	}
	_, _ = projA.RecalcWordCount()

	ctx := context.Background()
	if _, err := novelsync.Sync(ctx, projA, novelsync.Options{Author: "Alice", UseGit: true}); err != nil {
		t.Fatalf("initial git sync failed: %v", err)
	}

	runGitTest(t, root, "clone", remoteDir, bobDir)
	configureGitUser(t, bobDir, "Bob")
	projB, err := storage.OpenProject(bobDir)
	if err != nil {
		t.Fatal(err)
	}

	// Concurrent divergent edits in paragraph 0 vs paragraph 1.
	if _, err := projA.SaveChapter(chID, []core.Scene{{
		ID: chID + "#s1", ChapterID: chID, ChapterNum: 1, SceneInChap: 1,
		Paragraphs: []core.Paragraph{
			{Index: 0, HTML: "<p>Alice rewrote line one.</p>", PlainText: "Alice rewrote line one."},
			{Index: 1, HTML: "<p>Baseline second line.</p>", PlainText: "Baseline second line."},
		},
	}}); err != nil {
		t.Fatal(err)
	}
	if _, err := novelsync.Sync(ctx, projA, novelsync.Options{Author: "Alice", UseGit: true}); err != nil {
		t.Fatalf("alice push sync failed: %v", err)
	}

	if _, err := projB.SaveChapter(chID, []core.Scene{{
		ID: chID + "#s1", ChapterID: chID, ChapterNum: 1, SceneInChap: 1,
		Paragraphs: []core.Paragraph{
			{Index: 0, HTML: "<p>Baseline first line.</p>", PlainText: "Baseline first line."},
			{Index: 1, HTML: "<p>Bob rewrote line two.</p>", PlainText: "Bob rewrote line two."},
		},
	}}); err != nil {
		t.Fatal(err)
	}
	resB, err := novelsync.Sync(ctx, projB, novelsync.Options{Author: "Bob", UseGit: true})
	if err != nil {
		t.Fatalf("bob diverged git sync failed: %v", err)
	}
	if resB.Transport != "git" || resB.ChaptersMerged == 0 {
		t.Fatalf("expected git domain merge result, got %+v", resB)
	}

	mergedB, err := projB.LoadChapter(chID, 1)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(mergedB.Scenes[0].PlainText, "Alice rewrote") ||
		!strings.Contains(mergedB.Scenes[0].PlainText, "Bob rewrote") {
		t.Fatalf("expected cleanly merged git prose:\n%s", mergedB.Scenes[0].PlainText)
	}
}

func configureGitUser(t *testing.T, dir, name string) {
	t.Helper()
	runGitTest(t, dir, "config", "user.name", name)
	runGitTest(t, dir, "config", "user.email", strings.ToLower(name)+"@example.com")
}

func runGitTest(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.CommandContext(context.Background(), "git", args...)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v failed: %v\n%s", args, err, string(out))
	}
}
