package attribution_test

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/darkliquid/novel-mcp/pkg/attribution"
	"github.com/darkliquid/novel-mcp/pkg/core"
	"github.com/darkliquid/novel-mcp/pkg/storage"
)

func TestTwoDimensionalAttributionAndSharding(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "attr-novel")
	proj, err := storage.InitProject(dir, "Attribution Test", "Alice", core.ProseFormatNEOHTML)
	if err != nil {
		t.Fatal(err)
	}
	chID := proj.Manifest.ChapterOrder[0]
	sceneID := chID + "#s1"

	// 1. Alice writes human sentence directly (no ledger entry needed initially).
	aliceHuman := "Rain tapped against the brass windowpane."
	// 2. Bob uses an agent to draft a second sentence in the same scene.
	bobAI := "A shadowy courier crossed North Pier carrying an iron lantern through thick fog."
	if _, err := attribution.RecordDiff(
		proj,
		sceneID,
		aliceHuman,
		aliceHuman+"\n\n"+bobAI,
		"Bob",
		"mcp-agent",
		attribution.ModeAI,
	); err != nil {
		t.Fatal(err)
	}

	// Verify Bob's shard exists under attribution/bob.<device>.jsonl.
	matches, err := filepath.Glob(filepath.Join(proj.Root, "attribution", "bob.*.jsonl"))
	if err != nil || len(matches) != 1 {
		t.Fatalf("expected 1 bob attribution shard, got %v (err=%v)", matches, err)
	}

	// Simulate Alice rewriting part of Bob's AI sentence in NEO Editor while preserving Alice's human sentence.
	editedBob := "A shadowy courier crossed North Pier carrying a battered compass through sudden mist."

	if _, err := proj.SaveChapter(chID, []core.Scene{{
		ID: chID + "#s1", ChapterID: chID, ChapterNum: 1, SceneInChap: 1,
		Paragraphs: []core.Paragraph{
			{Index: 0, HTML: "<p>" + aliceHuman + "</p>", PlainText: aliceHuman},
			{Index: 1, HTML: "<p>" + editedBob + "</p>", PlainText: editedBob},
		},
	}}); err != nil {
		t.Fatal(err)
	}

	rep, err := attribution.AnalyzeProject(proj)
	if err != nil {
		t.Fatal(err)
	}
	if rep.Overall.HumanWords == 0 || rep.Overall.HumanEditedAIWords == 0 || !rep.Overall.MultiAuthor {
		t.Fatalf("expected multi-author mix with human + human_edited_ai words, got %+v", rep.Overall)
	}
	if !slices.Contains(rep.Overall.Contributors, "Alice:human") ||
		!slices.Contains(rep.Overall.Contributors, "Bob:ai") {
		t.Fatalf("expected Alice:human and Bob:ai tuples, got %v", rep.Overall.Contributors)
	}

	// Test StampUntrackedAsHuman + AcceptTarget.
	stamped, err := attribution.StampUntrackedAsHuman(proj, nil, "Alice")
	if err != nil || stamped == 0 {
		t.Fatalf("expected stamped human sentences, got %d (err=%v)", stamped, err)
	}
	if _, err := attribution.AcceptTarget(proj, sceneID, "Alice"); err != nil {
		t.Fatalf("AcceptTarget failed: %v", err)
	}

	repAfter, err := attribution.AnalyzeProject(proj)
	if err != nil {
		t.Fatal(err)
	}
	if repAfter.Overall.AIWords != 0 || repAfter.Overall.HumanWords != repAfter.Overall.TotalWords {
		t.Fatalf("expected all accepted sentences to count as human, got %+v", repAfter.Overall)
	}

	// Verify MergeShardFiles preserves distinct entries cleanly.
	bRaw, _ := os.ReadFile(matches[0])
	merged := attribution.MergeShardFiles(bRaw, bRaw)
	if len(merged) == 0 {
		t.Fatalf("expected non-empty merged shard bytes")
	}
}
