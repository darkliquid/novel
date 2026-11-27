package rag_test

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/darkliquid/novel-mcp/pkg/bible"
	"github.com/darkliquid/novel-mcp/pkg/core"
	"github.com/darkliquid/novel-mcp/pkg/index"
	"github.com/darkliquid/novel-mcp/pkg/rag"
	"github.com/darkliquid/novel-mcp/pkg/storage"
)

func TestHybridSearchAndContextPacker(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "rag-test")
	proj, err := storage.InitProject(dir, "RAG Test", "Tester", core.ProseFormatNEOHTML)
	if err != nil {
		t.Fatal(err)
	}
	g, err := bible.LoadGraph(proj)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := bible.UpsertNote(proj, g, core.Note{
		ID:      "gavin",
		Type:    core.NoteTypeCharacter,
		Title:   "Gavin Mercer",
		Aliases: []string{"Gavin"},
		Body:    "Broke scavenger with an alchemical parasite.",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := bible.UpsertNote(proj, g, core.Note{
		ID:              "voice-profile",
		Type:            core.NoteTypeRule,
		Title:           "Voice Profile",
		InjectInContext: true,
		Body:            "Close 3rd limited, wry British pragmatism.",
	}); err != nil {
		t.Fatal(err)
	}

	chID := proj.Manifest.ChapterOrder[0]
	if _, err := proj.SaveChapter(chID, []core.Scene{
		{
			ID:          chID + "#s1",
			ChapterID:   chID,
			ChapterNum:  1,
			SceneInChap: 1,
			Paragraphs: []core.Paragraph{
				{
					Index:     0,
					HTML:      "<p>Gavin unbolted the rusted washing machine drum in the damp kitchen.</p>",
					PlainText: "Gavin unbolted the rusted washing machine drum in the damp kitchen.",
				},
			},
		},
		{
			ID:          chID + "#s2",
			ChapterID:   chID,
			ChapterNum:  1,
			SceneInChap: 2,
			Paragraphs: []core.Paragraph{
				{
					Index:     0,
					HTML:      "<p>Fog rolled across the harbour quay at low tide.</p>",
					PlainText: "Fog rolled across the harbour quay at low tide.",
				},
			},
		},
	}); err != nil {
		t.Fatal(err)
	}

	if err := proj.SaveSceneSheets(chID, []core.SceneSheet{{
		ID:          chID + "#s2",
		ChapterID:   chID,
		SceneInChap: 2,
		Title:       "Harbour Walk",
		Synopsis:    "Gavin walks to the harbour in the fog.",
		POV:         "gavin",
		Goal:        "Reach the barge before high tide.",
	}}); err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()
	db, err := index.Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	emb := rag.NewBuiltinEmbedder(384)
	indexed, err := rag.IndexProject(ctx, proj, db, emb)
	if err != nil {
		t.Fatalf("IndexProject failed: %v", err)
	}
	if indexed == 0 {
		t.Fatal("expected indexed files > 0")
	}

	hits, err := rag.HybridSearch(ctx, proj, db, emb, "washing machine kitchen", rag.SearchOptions{Limit: 5})
	if err != nil || len(hits) == 0 {
		t.Fatalf("HybridSearch failed: hits=%d err=%v", len(hits), err)
	}
	if hits[0].SceneNum != 1 {
		t.Fatalf("expected scene 1 top hit, got %+v", hits[0])
	}

	pkt, err := rag.BuildDraftingContext(ctx, proj, db, emb, "2", 50, 3)
	if err != nil {
		t.Fatalf("BuildDraftingContext failed: %v", err)
	}
	if pkt.PreviousTail == "" || len(pkt.ActiveNotes) < 2 {
		t.Fatalf("expected previous tail and >=2 active notes (Gavin + Voice Profile), got %+v", pkt)
	}
}
