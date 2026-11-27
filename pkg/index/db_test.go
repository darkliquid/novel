package index_test

import (
	"context"
	"testing"

	"github.com/darkliquid/novel-mcp/pkg/index"
)

func TestSQLiteIndexAndFTS(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	ctx := context.Background()

	db, err := index.Open(ctx, dir)
	if err != nil {
		t.Fatalf("Open index db failed: %v", err)
	}
	defer db.Close()

	chunks := []index.ChunkRow{{
		ID:         "ch-1#s1#p0",
		SourceType: "prose",
		SourceID:   "ch-1",
		ChapterID:  "ch-1",
		SceneNum:   1,
		ParaIdx:    0,
		Title:      "Chapter 1",
		PlainText:  "Brandon carried the brass pressure cooker through the coastal mist.",
		WordCount:  10,
		Embedding:  []float32{0.6, 0.8},
		Model:      "test-v1",
	}}
	mentions := []index.MentionRow{{
		ChunkID:   "ch-1#s1#p0",
		EntityID:  "brandon-lee",
		Surface:   "Brandon",
		MatchKind: "alias",
		ParaIdx:   0,
	}}

	if err := db.ReplaceSourceChunks(ctx, "chapters/ch-1.html", "h1", "ch-1", 100, chunks, mentions); err != nil {
		t.Fatalf("ReplaceSourceChunks failed: %v", err)
	}

	ftsRes, err := db.SearchFTS(ctx, "coastal", 10)
	if err != nil || len(ftsRes) != 1 {
		t.Fatalf("SearchFTS expected 1 result, got %d err=%v", len(ftsRes), err)
	}
	emRes, err := db.ChunksByEntity(ctx, []string{"brandon-lee"}, 10)
	if err != nil || len(emRes) != 1 {
		t.Fatalf("ChunksByEntity expected 1 result, got %d err=%v", len(emRes), err)
	}
	embs, err := db.LoadAllEmbeddings(ctx, "test-v1")
	if err != nil || len(embs) != 1 || len(embs[0].Embedding) != 2 {
		t.Fatalf("LoadAllEmbeddings failed: %+v err=%v", embs, err)
	}
}
