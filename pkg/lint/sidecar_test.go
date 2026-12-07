package lint_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/darkliquid/novel/pkg/core"
	"github.com/darkliquid/novel/pkg/lint"
)

func TestSidecarAnchorMergeAndPersistence(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()

	sc1 := core.Scene{
		ID:        "ch-01:s1",
		ChapterID: "ch-01",
		GlobalNum: 1,
		Paragraphs: []core.Paragraph{
			{Index: 0, PlainText: "The rain fell softly on the slate roof."},
			{Index: 1, PlainText: "It was not just cold, but a testament to winter's tapestry."},
		},
		PlainText: "The rain fell softly on the slate roof.\n\nIt was not just cold, but a testament to winter's tapestry.",
	}
	sc2 := core.Scene{
		ID:        "ch-01:s2",
		ChapterID: "ch-01",
		GlobalNum: 2,
		Paragraphs: []core.Paragraph{
			{Index: 0, PlainText: "Elena checked the brass compass."},
		},
		PlainText: "Elena checked the brass compass.",
	}

	valeRep := lint.ValeReport{
		Available: true,
		Findings: []lint.ValeFinding{
			{
				Check:    "Modelese.Delve",
				Severity: "warning",
				Line:     3,
				Span:     []int{30, 39},
				Match:    "testament",
				Message:  "Avoid AI tell 'testament'.",
			},
		},
	}

	n, err := lint.UpdateSidecarForScenes(dir, []core.Scene{sc1, sc2}, valeRep, false)
	if err != nil {
		t.Fatalf("UpdateSidecarForScenes: %v", err)
	}
	if n < 2 {
		t.Fatalf("expected at least 2 anchored issues, got %d", n)
	}

	if _, statErr := os.Stat(filepath.Join(dir, lint.SidecarRelPath)); statErr != nil {
		t.Fatalf("expected %s on disk: %v", lint.SidecarRelPath, statErr)
	}

	loaded, err := lint.LoadSidecar(dir)
	if err != nil {
		t.Fatalf("LoadSidecar: %v", err)
	}
	var foundVale, foundNative bool
	for _, iss := range loaded.Issues {
		if iss.Source == "vale" && iss.Check == "Modelese.Delve" {
			foundVale = true
			if iss.ParagraphIdx != 1 || iss.TargetID != sc1.ID || iss.Quote != "testament" {
				t.Fatalf("unexpected vale anchor: %+v", iss)
			}
			cmt := iss.ToComment()
			if cmt.Kind != "lint" || cmt.ParagraphIdx != 1 || cmt.Author != "Modelese.Delve" {
				t.Fatalf("unexpected ToComment(): %+v", cmt)
			}
		}
		if iss.Source == "native" && iss.ParagraphIdx == 1 {
			foundNative = true
		}
	}
	if !foundVale || !foundNative {
		t.Fatalf("expected both vale (%v) and native (%v) issues in %+v", foundVale, foundNative, loaded.Issues)
	}

	// Updating only sc2 should preserve sc1 issues.
	sc2Updated := sc2
	sc2Updated.Paragraphs[0].PlainText = "She couldn't help but delve into the ledger."
	sc2Updated.PlainText = sc2Updated.Paragraphs[0].PlainText
	if _, err := lint.UpdateSidecarForScenes(dir, []core.Scene{sc2Updated}, lint.ValeReport{}, false); err != nil {
		t.Fatalf("UpdateSidecarForScenes(sc2): %v", err)
	}
	reloaded, err := lint.LoadSidecar(dir)
	if err != nil {
		t.Fatalf("LoadSidecar after sc2 update: %v", err)
	}
	var hasSc1, hasSc2 bool
	for _, iss := range reloaded.Issues {
		if iss.TargetID == sc1.ID {
			hasSc1 = true
		}
		if iss.TargetID == sc2.ID {
			hasSc2 = true
		}
	}
	if !hasSc1 || !hasSc2 {
		t.Fatalf("expected both sc1 (%v) and sc2 (%v) issues after scoped merge", hasSc1, hasSc2)
	}
}
