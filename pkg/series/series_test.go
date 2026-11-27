package series_test

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/darkliquid/novel-mcp/pkg/assets"
	"github.com/darkliquid/novel-mcp/pkg/bible"
	"github.com/darkliquid/novel-mcp/pkg/core"
	"github.com/darkliquid/novel-mcp/pkg/linker"
	"github.com/darkliquid/novel-mcp/pkg/series"
	"github.com/darkliquid/novel-mcp/pkg/storage"
)

func TestSeriesSharedWorldBibleCrossBookSearchAndStats(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	seriesDir := filepath.Join(root, "void-quartet")

	sr, err := series.InitSeries(seriesDir, "The Void Quartet", "Jane Series", "Space noir trilogy")
	if err != nil {
		t.Fatalf("InitSeries failed: %v", err)
	}

	b1, err := sr.CreateBook(filepath.Join(seriesDir, "book-1"), "Harbor Shadows", 1, core.ProseFormatNEOHTML)
	if err != nil {
		t.Fatalf("CreateBook 1 failed: %v", err)
	}
	b2, err := sr.CreateBook(filepath.Join(seriesDir, "book-2"), "Obsidian Tide", 2, core.ProseFormatNEOHTML)
	if err != nil {
		t.Fatalf("CreateBook 2 failed: %v", err)
	}
	if b1.Manifest.Author != "Jane Series" || b2.Manifest.Series != "The Void Quartet" {
		t.Fatalf("expected inherited author/series, got b1=%+v b2=%+v", b1.Manifest, b2.Manifest)
	}

	// Upsert character & asset in Book 1 -> immediately visible from Book 2!
	g1, err := bible.LoadGraph(b1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := bible.UpsertNote(b1, g1, core.Note{
		ID:      "mira-thorne",
		Type:    core.NoteTypeCharacter,
		Title:   "Mira Thorne",
		Aliases: []string{"Mira", "Captain Thorne"},
		Fields:  map[string]string{"appearance": "Silver scar on left temple"},
	}); err != nil {
		t.Fatal(err)
	}

	if _, err := assets.LinkAsset(
		b1,
		"",
		"mira-thorne",
		core.AssetSlotPortrait,
		"noir ink portrait",
		"",
		nil,
		false,
	); err != nil {
		t.Fatal(err)
	}

	g2, err := bible.LoadGraph(b2)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := bible.ResolveNote(g2, "Mira"); !ok {
		t.Fatalf("expected shared World Bible character Mira visible from Book 2")
	}
	pb, err := assets.AssemblePrompt(b2, "mira-thorne", core.AssetSlotPortrait, "")
	if err != nil || len(pb.ReferenceAssets) != 1 {
		t.Fatalf(
			"expected shared portrait asset visible from Book 2 prompt assembly: err=%v refs=%d",
			err,
			len(pb.ReferenceAssets),
		)
	}

	// Write prose in Book 1 and Book 2.
	if _, err := b1.SaveChapter(b1.Manifest.ChapterOrder[0], []core.Scene{{
		ID: b1.Manifest.ChapterOrder[0] + "#s1", ChapterID: b1.Manifest.ChapterOrder[0], ChapterNum: 1, SceneInChap: 1,
		Paragraphs: []core.Paragraph{{
			Index: 0, HTML: "<p>Mira stepped onto North Pier beneath orange lanterns.</p>",
			PlainText: "Mira stepped onto North Pier beneath orange lanterns.",
		}},
	}}); err != nil {
		t.Fatal(err)
	}
	if _, err := b2.SaveChapter(b2.Manifest.ChapterOrder[0], []core.Scene{{
		ID: b2.Manifest.ChapterOrder[0] + "#s1", ChapterID: b2.Manifest.ChapterOrder[0], ChapterNum: 1, SceneInChap: 1,
		Paragraphs: []core.Paragraph{{
			Index: 0, HTML: "<p>Captain Thorne watched starships burn above the orbital ring.</p>",
			PlainText: "Captain Thorne watched starships burn above the orbital ring.",
		}},
	}}); err != nil {
		t.Fatal(err)
	}

	// Verify Book 2 Gazetteer links "Captain Thorne" automatically from shared Bible.
	b2Loaded, err := b2.LoadAllChapters()
	if err != nil {
		t.Fatal(err)
	}
	gz2 := linker.NewGazetteer(g2)
	mentions := gz2.ScanParagraph(b2Loaded[0].Scenes[0].Paragraphs[0], nil)
	if len(mentions) != 1 || mentions[0].EntityID != "mira-thorne" {
		t.Fatalf("expected shared alias match in Book 2 prose, got %+v", mentions)
	}

	// Create standalone Book 3 with its own local location note, then attach+migrate.
	b3Dir := filepath.Join(seriesDir, "book-3")
	b3Standalone, err := storage.InitProject(b3Dir, "Starfall", "", core.ProseFormatNEOHTML)
	if err != nil {
		t.Fatal(err)
	}
	g3Local, _ := bible.LoadGraph(b3Standalone)
	if _, err := bible.UpsertNote(b3Standalone, g3Local, core.Note{
		ID:    "north-pier",
		Type:  core.NoteTypeLocation,
		Title: "North Pier",
	}); err != nil {
		t.Fatal(err)
	}

	srReopened, err := series.OpenSeries(b1.Root)
	if err != nil {
		t.Fatalf("OpenSeries from book1 failed: %v", err)
	}
	b3Linked, movedNotes, _, err := srReopened.AttachBook(b3Dir, 3, true)
	if err != nil {
		t.Fatalf("AttachBook failed: %v", err)
	}
	if movedNotes != 1 || b3Linked.Manifest.Author != "Jane Series" {
		t.Fatalf(
			"expected 1 migrated note and inherited author, got moved=%d author=%q",
			movedNotes,
			b3Linked.Manifest.Author,
		)
	}

	// Re-open series and check Overview, Search, and ComputeStats across all books.
	ov, err := srReopened.Overview()
	if err != nil || len(ov.Books) != 3 || ov.SharedNotes != 2 {
		t.Fatalf("unexpected series overview: err=%v ov=%+v", err, ov)
	}

	hits, err := srReopened.Search(context.Background(), "orbital ring", 5, "")
	if err != nil || len(hits) == 0 || !strings.Contains(hits[0].Snippet, "orbital ring") {
		t.Fatalf("unexpected cross-book search results: err=%v hits=%+v", err, hits)
	}

	st, err := srReopened.ComputeStats()
	if err != nil || len(st.BookUnits) != 3 || len(st.BookDeltas) != 2 || len(st.CharacterArcs) == 0 {
		t.Fatalf("unexpected series stats: err=%v stats=%+v", err, st)
	}
	if st.CharacterArcs[0].EntityID != "mira-thorne" || st.CharacterArcs[0].BooksCount != 2 {
		t.Fatalf("expected Mira Thorne across 2 books, got %+v", st.CharacterArcs[0])
	}
}
