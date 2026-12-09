package setting_test

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/darkliquid/novel/pkg/bible"
	"github.com/darkliquid/novel/pkg/core"
	"github.com/darkliquid/novel/pkg/series"
	"github.com/darkliquid/novel/pkg/setting"
	"github.com/darkliquid/novel/pkg/storage"
)

func TestSettingInitAddBookAddSeriesAndOverlap(t *testing.T) {
	t.Parallel()
	root := t.TempDir()

	s1, err := setting.Init(
		filepath.Join(root, "settings", "shattered-sea"),
		"The Shattered Sea",
		"Archipelago of floating citadels",
		[]string{"fantasy", "maritime"},
	)
	if err != nil {
		t.Fatalf("Init s1 failed: %v", err)
	}
	s2, err := setting.Init(
		filepath.Join(root, "settings", "clockwork-empire"),
		"Clockwork Empire",
		"Steam and brass mainland",
		[]string{"steampunk"},
	)
	if err != nil {
		t.Fatalf("Init s2 failed: %v", err)
	}

	standalone, err := storage.InitProject(
		filepath.Join(root, "books", "brass-horizon"),
		"Brass Horizon",
		"Ada Author",
		core.ProseFormatNEOHTML,
	)
	if err != nil {
		t.Fatalf("InitProject standalone failed: %v", err)
	}

	ser, err := series.InitSeries(
		filepath.Join(root, "series", "tide-chronicles"),
		"Tide Chronicles",
		"Ada Author",
		"Two-book sea saga",
	)
	if err != nil {
		t.Fatalf("InitSeries failed: %v", err)
	}
	if _, err := ser.CreateBook(
		filepath.Join(ser.Root, "book-1"),
		"Salt and Iron",
		1,
		core.ProseFormatNEOHTML,
	); err != nil {
		t.Fatalf("CreateBook 1 failed: %v", err)
	}
	if _, err := ser.CreateBook(
		filepath.Join(ser.Root, "book-2"),
		"Storm Ledger",
		2,
		core.ProseFormatNEOHTML,
	); err != nil {
		t.Fatalf("CreateBook 2 failed: %v", err)
	}

	if err := s1.AddBook(standalone.Root); err != nil {
		t.Fatalf("s1.AddBook failed: %v", err)
	}
	if err := s1.AddSeries(ser.Root); err != nil {
		t.Fatalf("s1.AddSeries failed: %v", err)
	}
	if err := s2.AddBook(standalone.Root); err != nil {
		t.Fatalf("s2.AddBook failed: %v", err)
	}

	reopenedS1, err := setting.Open(s1.Root)
	if err != nil {
		t.Fatalf("Open s1 failed: %v", err)
	}
	members, err := reopenedS1.OpenMemberBooks()
	if err != nil {
		t.Fatalf("s1.OpenMemberBooks failed: %v", err)
	}
	if len(members) != 3 {
		t.Fatalf("expected 3 member books in s1, got %d", len(members))
	}

	reopenedStandalone, err := storage.OpenProject(standalone.Root)
	if err != nil {
		t.Fatalf("OpenProject standalone failed: %v", err)
	}
	wantRoots := []string{s1.Root, s2.Root}
	if got := reopenedStandalone.SettingRoots(); !slices.Equal(got, wantRoots) {
		t.Fatalf("expected standalone SettingRoots %v, got %v", wantRoots, got)
	}

	if err := s2.RemoveBook(standalone.Root, false); err != nil {
		t.Fatalf("s2.RemoveBook failed: %v", err)
	}

	afterRemoveBook, err := storage.OpenProject(standalone.Root)
	if err != nil {
		t.Fatalf("OpenProject standalone after remove failed: %v", err)
	}
	if got := afterRemoveBook.SettingRoots(); !slices.Equal(got, []string{s1.Root}) {
		t.Fatalf("expected standalone SettingRoots [%s], got %v", s1.Root, got)
	}

	reopenedS2, err := setting.Open(s2.Root)
	if err != nil {
		t.Fatalf("Open s2 after remove failed: %v", err)
	}
	if len(reopenedS2.Manifest.Books) != 0 {
		t.Fatalf("expected 0 books remaining in s2, got %+v", reopenedS2.Manifest.Books)
	}
}

func TestSettingRemoveBookCopyReferenced(t *testing.T) {
	t.Parallel()
	root := t.TempDir()

	s, err := setting.Init(
		filepath.Join(root, "settings", "shattered-sea"),
		"The Shattered Sea",
		"Shared archipelago",
		nil,
	)
	if err != nil {
		t.Fatalf("Init setting failed: %v", err)
	}

	// Write a referenced location note and an unreferenced location note into the setting.
	refNote := core.Note{
		ID:    "iron-citadel",
		Type:  core.NoteTypeLocation,
		Title: "Iron Citadel",
		Body:  "Built atop a basalt sea stack.",
	}
	refRaw, err := storage.RenderNoteMarkdown(refNote)
	if err != nil {
		t.Fatalf("RenderNoteMarkdown refNote failed: %v", err)
	}
	if err := storage.WriteFileAtomic(
		filepath.Join(s.Root, "notes", "location", "iron-citadel.md"),
		refRaw,
		0o640,
	); err != nil {
		t.Fatalf("write refNote failed: %v", err)
	}

	unrefNote := core.Note{
		ID:    "distant-atoll",
		Type:  core.NoteTypeLocation,
		Title: "Distant Atoll",
		Body:  "Never visited in this novel.",
	}
	unrefRaw, err := storage.RenderNoteMarkdown(unrefNote)
	if err != nil {
		t.Fatalf("RenderNoteMarkdown unrefNote failed: %v", err)
	}
	if err := storage.WriteFileAtomic(
		filepath.Join(s.Root, "notes", "location", "distant-atoll.md"),
		unrefRaw,
		0o640,
	); err != nil {
		t.Fatalf("write unrefNote failed: %v", err)
	}

	book, err := storage.InitProject(
		filepath.Join(root, "books", "citadel-heist"),
		"Citadel Heist",
		"Ada Author",
		core.ProseFormatNEOHTML,
	)
	if err != nil {
		t.Fatalf("InitProject failed: %v", err)
	}
	if err := s.AddBook(book.Root); err != nil {
		t.Fatalf("AddBook failed: %v", err)
	}

	// Reference iron-citadel from a scene sheet in the book.
	chID := book.Manifest.ChapterOrder[0]
	if err := book.SaveSceneSheets(chID, []core.SceneSheet{{
		ID:          chID + "#s1",
		ChapterID:   chID,
		SceneInChap: 1,
		Title:       "Arrival",
		LocationID:  "iron-citadel",
	}}); err != nil {
		t.Fatalf("SaveSceneSheets failed: %v", err)
	}

	if err := s.RemoveBook(book.Root, true); err != nil {
		t.Fatalf("RemoveBook(copyReferenced=true) failed: %v", err)
	}

	copiedPath := filepath.Join(book.Root, "notes", "location", "iron-citadel.md")
	if _, err := os.Stat(copiedPath); err != nil {
		t.Fatalf("expected referenced note copied to %s: %v", copiedPath, err)
	}
	unreferencedPath := filepath.Join(book.Root, "notes", "location", "distant-atoll.md")
	if _, err := os.Stat(unreferencedPath); !os.IsNotExist(err) {
		t.Fatalf("expected unreferenced note NOT to be copied, got stat err=%v", err)
	}

	reopened, err := storage.OpenProject(book.Root)
	if err != nil {
		t.Fatalf("OpenProject after detach failed: %v", err)
	}
	if len(reopened.SettingRoots()) != 0 {
		t.Fatalf("expected book detached from setting, got %v", reopened.SettingRoots())
	}
	g, err := bible.LoadGraph(reopened)
	if err != nil {
		t.Fatalf("LoadGraph after detach failed: %v", err)
	}
	note, ok := g.Notes["iron-citadel"]
	if !ok {
		t.Fatalf("expected copied iron-citadel note in book-local graph")
	}
	if note.Title != "Iron Citadel" || note.SourceScope != "book" {
		t.Fatalf("unexpected copied note metadata: %+v", note)
	}
}

func TestSettingOpenAliasAddPathAndRemoveSeries(t *testing.T) {
	root := t.TempDir()
	t.Setenv("NOVEL_USER_CONFIG", filepath.Join(root, "config.json"))

	s, err := setting.Init(
		filepath.Join(root, "settings", "shattered-sea"),
		"The Shattered Sea",
		"Shared archipelago",
		nil,
	)
	if err != nil {
		t.Fatalf("Init setting failed: %v", err)
	}
	if err := storage.RegisterSettingAlias("sea", s.Root); err != nil {
		t.Fatalf("RegisterSettingAlias failed: %v", err)
	}

	openedByAlias, err := setting.Open("@sea")
	if err != nil {
		t.Fatalf("Open(@sea) failed: %v", err)
	}
	if openedByAlias.Root != s.Root || openedByAlias.Manifest.ID != s.Manifest.ID {
		t.Fatalf("Open(@sea) mismatch: got %+v, want root=%s id=%s", openedByAlias, s.Root, s.Manifest.ID)
	}

	ser, err := series.InitSeries(
		filepath.Join(root, "series", "tide-chronicles"),
		"Tide Chronicles",
		"Ada Author",
		"Saga",
	)
	if err != nil {
		t.Fatalf("InitSeries failed: %v", err)
	}
	b1, err := ser.CreateBook(filepath.Join(ser.Root, "book-1"), "Salt and Iron", 1, core.ProseFormatNEOHTML)
	if err != nil {
		t.Fatalf("CreateBook 1 failed: %v", err)
	}

	added, err := openedByAlias.AddPath(ser.Root)
	if err != nil {
		t.Fatalf("AddPath(series) failed: %v", err)
	}
	if !slices.Equal(added, []string{b1.Root}) {
		t.Fatalf("expected AddPath to return [%s], got %v", b1.Root, added)
	}

	if err := openedByAlias.RemoveSeries(ser.Root, false); err != nil {
		t.Fatalf("RemoveSeries failed: %v", err)
	}
	if len(openedByAlias.Manifest.Series) != 0 || len(openedByAlias.Manifest.Books) != 0 {
		t.Fatalf("expected empty series and books after RemoveSeries, got series=%+v books=%+v",
			openedByAlias.Manifest.Series, openedByAlias.Manifest.Books)
	}
}
