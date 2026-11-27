package bible_test

import (
	"path/filepath"
	"testing"

	"github.com/darkliquid/novel-mcp/pkg/bible"
	"github.com/darkliquid/novel-mcp/pkg/core"
	"github.com/darkliquid/novel-mcp/pkg/storage"
)

func TestBibleGraphCRUDAndSubgraph(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "bible-test")
	proj, err := storage.InitProject(dir, "Bible Test", "Tester", core.ProseFormatNEOHTML)
	if err != nil {
		t.Fatal(err)
	}
	g, err := bible.LoadGraph(proj)
	if err != nil {
		t.Fatal(err)
	}

	brandon, err := bible.UpsertNote(proj, g, core.Note{
		Type:    core.NoteTypeCharacter,
		Title:   "Brandon Lee",
		Aliases: []string{"Brandon", "Lee"},
		Body:    "Courier.",
	})
	if err != nil {
		t.Fatal(err)
	}
	dock, err := bible.UpsertNote(proj, g, core.Note{
		Type:  core.NoteTypeLocation,
		Title: "West Pier",
		Body:  "Foggy pier.",
	})
	if err != nil {
		t.Fatal(err)
	}
	syndicate, err := bible.UpsertNote(proj, g, core.Note{
		Type:  core.NoteTypeFaction,
		Title: "Harbour Syndicate",
		Body:  "Smugglers.",
	})
	if err != nil {
		t.Fatal(err)
	}

	if _, err := bible.AddOrUpdateEdge(proj, g, core.Edge{
		From:     brandon.ID,
		To:       dock.ID,
		Category: core.EdgeLocation,
		Label:    "works at",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := bible.AddOrUpdateEdge(proj, g, core.Edge{
		From:     dock.ID,
		To:       syndicate.ID,
		Category: core.EdgeMembership,
		Label:    "controlled by",
	}); err != nil {
		t.Fatal(err)
	}

	reloaded, err := bible.LoadGraph(proj)
	if err != nil {
		t.Fatal(err)
	}
	if len(reloaded.Notes) != 3 || len(reloaded.Edges) != 2 {
		t.Fatalf("expected 3 notes and 2 edges, got %d notes and %d edges", len(reloaded.Notes), len(reloaded.Edges))
	}

	resolved, ok := bible.ResolveNote(reloaded, "Lee")
	if !ok || resolved.ID != brandon.ID {
		t.Fatalf("expected alias 'Lee' to resolve to Brandon Lee, got %+v ok=%v", resolved, ok)
	}

	hop1, err := bible.Subgraph(reloaded, bible.SubgraphFilter{CenterID: brandon.ID, Depth: 1})
	if err != nil {
		t.Fatal(err)
	}
	if len(hop1.Notes) != 2 {
		t.Fatalf("expected 2 nodes in 1-hop ego network, got %d", len(hop1.Notes))
	}
}
