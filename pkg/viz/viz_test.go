package viz_test

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/darkliquid/novel-mcp/pkg/bible"
	"github.com/darkliquid/novel-mcp/pkg/core"
	"github.com/darkliquid/novel-mcp/pkg/storage"
	"github.com/darkliquid/novel-mcp/pkg/viz"
)

func TestDOTAndMermaidFilters(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "viz-test")
	proj, err := storage.InitProject(dir, "Viz Test", "Tester", core.ProseFormatNEOHTML)
	if err != nil {
		t.Fatal(err)
	}
	g, err := bible.LoadGraph(proj)
	if err != nil {
		t.Fatal(err)
	}
	gavin, _ := bible.UpsertNote(proj, g, core.Note{ID: "gavin", Type: core.NoteTypeCharacter, Title: "Gavin"})
	calder, _ := bible.UpsertNote(proj, g, core.Note{ID: "calder", Type: core.NoteTypeCharacter, Title: "Calder"})
	spit, _ := bible.UpsertNote(proj, g, core.Note{ID: "spit", Type: core.NoteTypeLocation, Title: "The Spit"})
	_, _ = bible.AddOrUpdateEdge(
		proj,
		g,
		core.Edge{From: gavin.ID, To: calder.ID, Category: core.EdgeConflict, Label: "enemies"},
	)
	_, _ = bible.AddOrUpdateEdge(
		proj,
		g,
		core.Edge{From: gavin.ID, To: spit.ID, Category: core.EdgeLocation, Label: "raids"},
	)

	dot, err := viz.GenerateDOT(g, viz.GraphOptions{
		NodeTypes: []core.NoteType{core.NoteTypeCharacter},
		ClusterBy: "type",
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(dot, `"gavin" -> "calder"`) || strings.Contains(dot, `"spit"`) {
		t.Fatalf("unexpected filtered DOT output:\n%s", dot)
	}

	mmd, err := viz.GenerateMermaid(g, viz.GraphOptions{CenterID: "gavin", Depth: 1})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(mmd, "flowchart LR") || !strings.Contains(mmd, "gavin -->") {
		t.Fatalf("unexpected Mermaid output:\n%s", mmd)
	}
}
