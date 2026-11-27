package outline_test

import (
	"path/filepath"
	"testing"

	"github.com/darkliquid/novel-mcp/pkg/core"
	"github.com/darkliquid/novel-mcp/pkg/outline"
	"github.com/darkliquid/novel-mcp/pkg/storage"
)

func TestMultiFrameworkOutlineProjection(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "outline-test")
	proj, err := storage.InitProject(dir, "Outline Test", "Tester", core.ProseFormatNEOHTML)
	if err != nil {
		t.Fatal(err)
	}
	chID := proj.Manifest.ChapterOrder[0]
	if _, err := proj.SaveChapter(chID, []core.Scene{
		{
			ID:          chID + "#s1",
			ChapterID:   chID,
			ChapterNum:  1,
			SceneInChap: 1,
			Paragraphs:  []core.Paragraph{{Index: 0, HTML: "<p>Hook scene.</p>", PlainText: "Hook scene."}},
		},
		{
			ID:          chID + "#s2",
			ChapterID:   chID,
			ChapterNum:  1,
			SceneInChap: 2,
			Paragraphs:  []core.Paragraph{{Index: 0, HTML: "<p>Catalyst scene.</p>", PlainText: "Catalyst scene."}},
		},
	}); err != nil {
		t.Fatal(err)
	}

	if _, err := outline.InitOutline(proj, "save-the-cat", "A scavenger finds a parasite."); err != nil {
		t.Fatal(err)
	}
	if _, err := outline.AssignSceneToBeat(proj, "save-the-cat", chID+"#s1", "opening-image"); err != nil {
		t.Fatal(err)
	}
	if _, err := outline.AssignSceneToBeat(proj, "save-the-cat", chID+"#s2", "catalyst"); err != nil {
		t.Fatal(err)
	}

	// Overlay a second framework without affecting physical chapterOrder or Save the Cat.
	if _, err := outline.InitOutline(proj, "story-circle", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := outline.AssignSceneToBeat(proj, "story-circle", chID+"#s1", "you"); err != nil {
		t.Fatal(err)
	}

	list, err := outline.ListOutlines(proj)
	if err != nil || len(list) != 2 {
		t.Fatalf("expected 2 outlines, got %v err=%v", list, err)
	}

	rep, err := outline.Audit(proj, "save-the-cat")
	if err != nil {
		t.Fatal(err)
	}
	if rep.UnplacedCount != 0 || rep.TotalWords != 4 {
		t.Fatalf("unexpected audit report: %+v", rep)
	}
}
