package bible_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/darkliquid/novel/pkg/bible"
	"github.com/darkliquid/novel/pkg/core"
	"github.com/darkliquid/novel/pkg/storage"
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

func TestLoadGraphLayersTracksSourceScope(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	settingDir := filepath.Join(root, "vermilion")
	if err := os.MkdirAll(filepath.Join(settingDir, "notes", "location"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(settingDir, "notes", "character"), 0o750); err != nil {
		t.Fatal(err)
	}
	manifestJSON := `{"id":"setting-vermilion","title":"Vermilion Sea","books":[]}` + "\n"
	if err := os.WriteFile(filepath.Join(settingDir, "setting.json"), []byte(manifestJSON), 0o640); err != nil {
		t.Fatal(err)
	}

	seaRaw, err := storage.RenderNoteMarkdown(core.Note{
		ID:    "vermilion-sea",
		Type:  core.NoteTypeLocation,
		Title: "Vermilion Sea",
		Body:  "Crimson tides under twin moons.",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(
		filepath.Join(settingDir, "notes", "location", "vermilion-sea.md"),
		seaRaw,
		0o640,
	); err != nil {
		t.Fatal(err)
	}

	veyraSettingRaw, err := storage.RenderNoteMarkdown(core.Note{
		ID:    "captain-veyra",
		Type:  core.NoteTypeCharacter,
		Title: "Captain Veyra",
		Body:  "Setting canonical captain.",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(
		filepath.Join(settingDir, "notes", "character", "captain-veyra.md"),
		veyraSettingRaw,
		0o640,
	); err != nil {
		t.Fatal(err)
	}

	bookDir := filepath.Join(root, "book-1")
	proj, err := storage.InitProject(bookDir, "Crimson Wake", "Tester", core.ProseFormatNEOHTML)
	if err != nil {
		t.Fatal(err)
	}
	proj.Manifest.Novel.Settings = []string{settingDir}
	if err := proj.SaveManifest(); err != nil {
		t.Fatal(err)
	}

	g, err := bible.LoadGraph(proj)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := bible.UpsertNote(proj, g, core.Note{
		ID:    "captain-veyra",
		Type:  core.NoteTypeCharacter,
		Title: "Captain Veyra",
		Body:  "Book-local weathered captain.",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := bible.UpsertNote(proj, g, core.Note{
		ID:    "harbor-gate",
		Type:  core.NoteTypeLocation,
		Title: "Harbor Gate",
		Body:  "Book-only iron sluice.",
	}); err != nil {
		t.Fatal(err)
	}

	layers, err := bible.LoadGraphLayers(proj)
	if err != nil {
		t.Fatalf("LoadGraphLayers failed: %v", err)
	}
	if len(layers) != 2 {
		t.Fatalf("expected 2 layers (setting + book), got %d", len(layers))
	}

	settingLayer := layers[0]
	bookLayer := layers[1]
	if settingLayer.Scope != "setting:setting-vermilion" || settingLayer.Root != filepath.Clean(settingDir) {
		t.Fatalf("unexpected setting layer: scope=%q root=%q", settingLayer.Scope, settingLayer.Root)
	}
	if bookLayer.Scope != "book" || bookLayer.Root != filepath.Clean(proj.Root) {
		t.Fatalf("unexpected book layer: scope=%q root=%q", bookLayer.Scope, bookLayer.Root)
	}

	seaNote, ok := settingLayer.Notes["vermilion-sea"]
	if !ok || seaNote.SourceScope != "setting:setting-vermilion" || seaNote.SourceRoot != filepath.Clean(settingDir) {
		t.Fatalf("unexpected setting note provenance: ok=%v note=%+v", ok, seaNote)
	}
	if veyraSetting := settingLayer.Notes["captain-veyra"]; !strings.Contains(
		veyraSetting.Body,
		"Setting canonical",
	) || veyraSetting.SourceScope != "setting:setting-vermilion" {
		t.Fatalf("expected setting layer to preserve uncollapsed setting note, got %+v", veyraSetting)
	}
	if veyraBook := bookLayer.Notes["captain-veyra"]; !strings.Contains(
		veyraBook.Body,
		"Book-local",
	) || veyraBook.SourceScope != "book" {
		t.Fatalf("expected book layer to contain book override, got %+v", veyraBook)
	}

	merged, err := bible.LoadGraph(proj)
	if err != nil {
		t.Fatalf("LoadGraph failed: %v", err)
	}
	if len(merged.Notes) != 3 {
		t.Fatalf("expected 3 merged notes, got %d", len(merged.Notes))
	}
	if merged.Notes["vermilion-sea"].SourceScope != "setting:setting-vermilion" {
		t.Fatalf("expected merged setting note scope, got %q", merged.Notes["vermilion-sea"].SourceScope)
	}
	if merged.Notes["captain-veyra"].SourceScope != "book" ||
		!strings.Contains(merged.Notes["captain-veyra"].Body, "Book-local") {
		t.Fatalf("expected book layer to override setting note in LoadGraph, got %+v", merged.Notes["captain-veyra"])
	}
	if merged.Notes["harbor-gate"].SourceScope != "book" {
		t.Fatalf("expected merged book-only note scope, got %q", merged.Notes["harbor-gate"].SourceScope)
	}
}
