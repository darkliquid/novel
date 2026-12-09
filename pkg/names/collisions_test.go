package names

import (
	"path/filepath"
	"slices"
	"testing"

	"github.com/darkliquid/novel/pkg/bible"
	"github.com/darkliquid/novel/pkg/core"
	"github.com/darkliquid/novel/pkg/storage"
)

func TestDetectCollisionsMercerAndFamilyException(t *testing.T) {
	t.Parallel()

	book1Dir := t.TempDir()
	book1, err := storage.InitProject(book1Dir, "Book One", "Author", core.ProseFormatNEOHTML)
	if err != nil {
		t.Fatalf("InitProject book1: %v", err)
	}
	g1, err := bible.LoadGraph(book1)
	if err != nil {
		t.Fatalf("LoadGraph book1: %v", err)
	}
	if _, err := bible.UpsertNote(book1, g1, core.Note{
		ID:    "david-mercer",
		Type:  core.NoteTypeCharacter,
		Title: "David Mercer",
	}); err != nil {
		t.Fatalf("UpsertNote david-mercer: %v", err)
	}
	if _, err := bible.UpsertNote(book1, g1, core.Note{
		ID:    "claire-mercer",
		Type:  core.NoteTypeCharacter,
		Title: "Claire Mercer",
	}); err != nil {
		t.Fatalf("UpsertNote claire-mercer: %v", err)
	}
	if _, err := bible.AddOrUpdateEdge(book1, g1, core.Edge{
		From:     "david-mercer",
		To:       "claire-mercer",
		Category: core.EdgeRelationship,
		Label:    "sibling",
	}); err != nil {
		t.Fatalf("AddOrUpdateEdge sibling: %v", err)
	}

	reg1, err := BuildRegistry([]*storage.Project{book1}, RegistryOptions{})
	if err != nil {
		t.Fatalf("BuildRegistry book1: %v", err)
	}
	if cols := DetectCollisions(reg1, CollisionOptions{Projects: []*storage.Project{book1}}); len(cols) != 0 {
		t.Fatalf("expected 0 collisions within Book 1 for siblings, got %+v", cols)
	}

	// Book 2 introduces "Mercer Avenue", creating a token collision on "mercer".
	book2Dir := t.TempDir()
	book2, err := storage.InitProject(book2Dir, "Book Two", "Author", core.ProseFormatNEOHTML)
	if err != nil {
		t.Fatalf("InitProject book2: %v", err)
	}
	g2, err := bible.LoadGraph(book2)
	if err != nil {
		t.Fatalf("LoadGraph book2: %v", err)
	}
	if _, err := bible.UpsertNote(book2, g2, core.Note{
		ID:    "mercer-avenue",
		Type:  core.NoteTypeLocation,
		Title: "Mercer Avenue",
	}); err != nil {
		t.Fatalf("UpsertNote mercer-avenue: %v", err)
	}

	projects := []*storage.Project{book1, book2}
	regAll, err := BuildRegistry(projects, RegistryOptions{})
	if err != nil {
		t.Fatalf("BuildRegistry all: %v", err)
	}

	cols := DetectCollisions(regAll, CollisionOptions{Projects: projects})
	if len(cols) != 1 {
		t.Fatalf("expected 1 collision across books, got %+v", cols)
	}
	got := cols[0]
	if got.Kind != CollisionToken || got.Severity != "warning" || got.Key != "mercer" {
		t.Fatalf("unexpected collision: %+v", got)
	}
	wantIDs := []string{"claire-mercer", "david-mercer", "mercer-avenue"}
	if !slices.Equal(got.EntityIDs, wantIDs) {
		t.Fatalf("collision EntityIDs = %v, want %v", got.EntityIDs, wantIDs)
	}

	// Adding an ExceptionEntry covering all three entities suppresses the collision.
	exc := ExceptionEntry{
		Token:     "mercer",
		EntityIDs: wantIDs,
		Reason:    "Mercer Avenue is named after the Mercer family",
	}
	suppressed := DetectCollisions(regAll, CollisionOptions{
		Projects:   projects,
		Exceptions: []ExceptionEntry{exc},
	})
	if len(suppressed) != 0 {
		t.Fatalf("expected 0 collisions after adding exception, got %+v", suppressed)
	}
}

func TestDetectCollisionsExactAndSharedEntity(t *testing.T) {
	t.Parallel()

	book1Dir := t.TempDir()
	book1, err := storage.InitProject(book1Dir, "Book One", "Author", core.ProseFormatNEOHTML)
	if err != nil {
		t.Fatalf("InitProject book1: %v", err)
	}
	g1, err := bible.LoadGraph(book1)
	if err != nil {
		t.Fatalf("LoadGraph book1: %v", err)
	}
	if _, err := bible.UpsertNote(book1, g1, core.Note{
		ID:    "elena-vance-1",
		Type:  core.NoteTypeCharacter,
		Title: "Elena Vance",
	}); err != nil {
		t.Fatalf("UpsertNote elena-vance-1: %v", err)
	}

	book2Dir := t.TempDir()
	book2, err := storage.InitProject(book2Dir, "Book Two", "Author", core.ProseFormatNEOHTML)
	if err != nil {
		t.Fatalf("InitProject book2: %v", err)
	}
	g2, err := bible.LoadGraph(book2)
	if err != nil {
		t.Fatalf("LoadGraph book2: %v", err)
	}
	if _, err := bible.UpsertNote(book2, g2, core.Note{
		ID:    "elena-vance-2",
		Type:  core.NoteTypeCharacter,
		Title: "Elena Vance",
	}); err != nil {
		t.Fatalf("UpsertNote elena-vance-2: %v", err)
	}

	projects := []*storage.Project{book1, book2}
	reg, err := BuildRegistry(projects, RegistryOptions{})
	if err != nil {
		t.Fatalf("BuildRegistry: %v", err)
	}

	cols := DetectCollisions(reg, CollisionOptions{Projects: projects})
	if len(cols) != 1 {
		t.Fatalf("expected 1 exact collision (no redundant token collisions), got %+v", cols)
	}
	if cols[0].Kind != CollisionExact || cols[0].Severity != "error" || cols[0].Key != "elena vance" {
		t.Fatalf("unexpected exact collision: %+v", cols[0])
	}

	// Same EntityID across two books should produce 0 collisions.
	sharedReg := &Registry{
		Entries: []NameEntry{
			{
				RawName:    "Elena Vance",
				Normalized: "elena vance",
				Tokens:     []string{"elena", "vance"},
				EntityID:   "elena-vance",
				BookID:     "book-1",
			},
			{
				RawName:    "Elena Vance",
				Normalized: "elena vance",
				Tokens:     []string{"elena", "vance"},
				EntityID:   "elena-vance",
				BookID:     "book-2",
			},
		},
	}
	if sharedCols := DetectCollisions(sharedReg, CollisionOptions{}); len(sharedCols) != 0 {
		t.Fatalf("expected 0 collisions for shared EntityID across books, got %+v", sharedCols)
	}
}

func TestSaveAndLoadExceptionFile(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	path := ExceptionsPath(root)
	wantPath := filepath.Join(root, "names", "exceptions.yaml")
	if path != wantPath {
		t.Fatalf("ExceptionsPath(%q) = %q, want %q", root, path, wantPath)
	}

	// Missing file returns empty ExceptionFile and nil error.
	empty, err := LoadExceptionFile(path)
	if err != nil {
		t.Fatalf("LoadExceptionFile missing: %v", err)
	}
	if len(empty.Exceptions) != 0 {
		t.Fatalf("expected empty exceptions for missing file, got %+v", empty.Exceptions)
	}

	want := ExceptionFile{
		Exceptions: []ExceptionEntry{
			{
				Token:     "mercer",
				EntityIDs: []string{"claire-mercer", "david-mercer", "mercer-avenue"},
				Reason:    "Intentional family landmark",
			},
			{
				Name:   "Ashwater",
				Reason: "Shared city and river name",
			},
		},
	}
	if err := SaveExceptionFile(path, want); err != nil {
		t.Fatalf("SaveExceptionFile: %v", err)
	}

	loaded, err := LoadExceptionFile(path)
	if err != nil {
		t.Fatalf("LoadExceptionFile: %v", err)
	}
	if len(loaded.Exceptions) != len(want.Exceptions) {
		t.Fatalf("loaded %d exceptions, want %d", len(loaded.Exceptions), len(want.Exceptions))
	}
	for i := range want.Exceptions {
		got := loaded.Exceptions[i]
		exp := want.Exceptions[i]
		if got.Token != exp.Token || got.Name != exp.Name || got.Reason != exp.Reason ||
			!slices.Equal(got.EntityIDs, exp.EntityIDs) {
			t.Fatalf("entry[%d] = %+v, want %+v", i, got, exp)
		}
		if got.SourcePath != path {
			t.Fatalf("entry[%d].SourcePath = %q, want %q", i, got.SourcePath, path)
		}
	}

	// Verify LoadLayeredExceptions across a present root and a missing root.
	layered, err := LoadLayeredExceptions([]string{t.TempDir(), root})
	if err != nil {
		t.Fatalf("LoadLayeredExceptions: %v", err)
	}
	if len(layered) != len(want.Exceptions) {
		t.Fatalf("LoadLayeredExceptions returned %d entries, want %d", len(layered), len(want.Exceptions))
	}
}

func TestScopedExceptionsEnforceSeriesBookAndMultiScopeBoundaries(t *testing.T) {
	t.Parallel()

	workspace := t.TempDir()
	settingDir := filepath.Join(workspace, "setting")
	seriesDir := filepath.Join(workspace, "series-ab")
	bookADir := filepath.Join(workspace, "book-a")
	bookBDir := filepath.Join(workspace, "book-b")
	bookCDir := filepath.Join(workspace, "book-c")
	bookDDir := filepath.Join(workspace, "book-d")

	// Minimal setting.json and series.json manifests for scope auto-detection.
	writeJSONFile(t, filepath.Join(settingDir, "setting.json"), `{"id":"setting-test","title":"Test Setting"}`)
	writeJSONFile(t, filepath.Join(seriesDir, "series.json"), `{"id":"series-ab","title":"Series AB"}`)

	bookA := initTestBook(t, bookADir, "Book A", seriesDir, settingDir)
	bookB := initTestBook(t, bookBDir, "Book B", seriesDir, settingDir)
	bookC := initTestBook(t, bookCDir, "Book C", "", settingDir)
	bookD := initTestBook(t, bookDDir, "Book D", "", settingDir)

	// 1. Series-scoped exception for "mags" in series-ab/names/exceptions.yaml.
	if err := SaveExceptionFile(ExceptionsPath(seriesDir), ExceptionFile{
		Exceptions: []ExceptionEntry{{
			Token:  "mags",
			Reason: "Series AB character & jetty",
		}},
	}); err != nil {
		t.Fatalf("SaveExceptionFile series: %v", err)
	}

	// 2. Book-scoped exception for "cho" in book-c/names/exceptions.yaml.
	if err := SaveExceptionFile(ExceptionsPath(bookCDir), ExceptionFile{
		Exceptions: []ExceptionEntry{{
			Token:  "cho",
			Reason: "Book C Cho family",
		}},
	}); err != nil {
		t.Fatalf("SaveExceptionFile book-c: %v", err)
	}

	// 3. Multi-scope cameo exception for "sandra" in setting/names/exceptions.yaml
	// allowing ONLY series-ab + book-c (not book-d).
	if err := SaveExceptionFile(ExceptionsPath(settingDir), ExceptionFile{
		Exceptions: []ExceptionEntry{{
			Token:  "sandra",
			Series: []string{"series-ab"},
			Books:  []string{bookC.Manifest.ID},
			Reason: "Intentional cameo between Series AB and Book C",
		}},
	}); err != nil {
		t.Fatalf("SaveExceptionFile setting: %v", err)
	}

	excs, err := LoadLayeredExceptions([]string{settingDir, seriesDir, bookADir, bookBDir, bookCDir, bookDDir})
	if err != nil {
		t.Fatalf("LoadLayeredExceptions: %v", err)
	}

	// Verify auto-detected SourceScope on loaded exceptions.
	scopeByToken := make(map[string]string, len(excs))
	for _, e := range excs {
		scopeByToken[e.Token] = e.SourceScope
	}
	if scopeByToken["mags"] != "series:series-ab" {
		t.Fatalf("mags SourceScope = %q, want %q", scopeByToken["mags"], "series:series-ab")
	}
	if scopeByToken["cho"] != "book:"+bookC.Manifest.ID {
		t.Fatalf("cho SourceScope = %q, want %q", scopeByToken["cho"], "book:"+bookC.Manifest.ID)
	}
	if scopeByToken["sandra"] != "setting:setting-test" {
		t.Fatalf("sandra SourceScope = %q, want %q", scopeByToken["sandra"], "setting:setting-test")
	}

	projects := []*storage.Project{bookA, bookB, bookC, bookD}

	// Case A: "mags" colliding only inside series-ab (series Bible + book-a + book-b) is EXEMPT.
	regSeriesOnly := &Registry{
		Entries: []NameEntry{
			{
				RawName:     "Mags Telford",
				Normalized:  "mags telford",
				Tokens:      []string{"mags", "telford"},
				EntityID:    "mags-telford",
				SourceScope: "series",
				SourceRoot:  seriesDir,
			},
			{
				RawName:     "Mags's Jetty",
				Normalized:  "mags jetty",
				Tokens:      []string{"mags", "jetty"},
				EntityID:    "berth-four",
				SourceScope: "series",
				SourceRoot:  seriesDir,
			},
			{
				RawName:     "Mags",
				Normalized:  "mags",
				Tokens:      []string{"mags"},
				FromProse:   true,
				BookID:      bookB.Manifest.ID,
				ChapterID:   "ch-1",
				SourceScope: "book",
				SourceRoot:  bookBDir,
			},
		},
	}
	if cols := DetectCollisions(regSeriesOnly, CollisionOptions{Projects: projects, Exceptions: excs}); len(cols) != 0 {
		t.Fatalf("expected 0 collisions for mags within series-ab, got %+v", cols)
	}

	// Case B: "mags" ALSO used in book-c (outside series-ab) MUST STILL FLAG!
	regSeriesLeak := &Registry{
		Entries: append(slices.Clone(regSeriesOnly.Entries), NameEntry{
			RawName:     "Mags Farrell",
			Normalized:  "mags farrell",
			Tokens:      []string{"mags", "farrell"},
			EntityID:    "mags-farrell",
			BookID:      bookC.Manifest.ID,
			SourceScope: "book",
			SourceRoot:  bookCDir,
		}),
	}
	if cols := DetectCollisions(regSeriesLeak, CollisionOptions{Projects: projects, Exceptions: excs}); len(cols) == 0 {
		t.Fatalf("expected mags collision to flag when book-c (outside series-ab) uses Mags, got 0")
	}

	// Case C: "cho" within book-c is EXEMPT, but "cho" in book-d MUST STILL FLAG!
	regBookOnly := &Registry{
		Entries: []NameEntry{
			{
				RawName:     "Gary Cho",
				Normalized:  "gary cho",
				Tokens:      []string{"gary", "cho"},
				EntityID:    "gary-cho",
				BookID:      bookC.Manifest.ID,
				SourceScope: "book",
				SourceRoot:  bookCDir,
			},
			{
				RawName:     "Alan Cho",
				Normalized:  "alan cho",
				Tokens:      []string{"alan", "cho"},
				EntityID:    "alan-cho",
				BookID:      bookC.Manifest.ID,
				SourceScope: "book",
				SourceRoot:  bookCDir,
			},
		},
	}
	if cols := DetectCollisions(regBookOnly, CollisionOptions{Projects: projects, Exceptions: excs}); len(cols) != 0 {
		t.Fatalf("expected 0 collisions for cho within book-c, got %+v", cols)
	}
	regBookLeak := &Registry{
		Entries: append(slices.Clone(regBookOnly.Entries), NameEntry{
			RawName:     "Dr Cho",
			Normalized:  "dr cho",
			Tokens:      []string{"cho"},
			EntityID:    "dr-cho",
			BookID:      bookD.Manifest.ID,
			SourceScope: "book",
			SourceRoot:  bookDDir,
		}),
	}
	if cols := DetectCollisions(regBookLeak, CollisionOptions{Projects: projects, Exceptions: excs}); len(cols) == 0 {
		t.Fatalf("expected cho collision to flag when book-d (outside book-c) uses Cho, got 0")
	}

	// Case D: "sandra" across series-ab + book-c is EXEMPT (cameo), but "sandra" in book-d MUST STILL FLAG!
	regCameoOK := &Registry{
		Entries: []NameEntry{
			{
				RawName:     "Sandra Mercer",
				Normalized:  "sandra mercer",
				Tokens:      []string{"sandra", "mercer"},
				EntityID:    "sandra-mercer",
				SourceScope: "series",
				SourceRoot:  seriesDir,
			},
			{
				RawName:     "Sandra",
				Normalized:  "sandra",
				Tokens:      []string{"sandra"},
				FromProse:   true,
				BookID:      bookC.Manifest.ID,
				ChapterID:   "ch-2",
				SourceScope: "book",
				SourceRoot:  bookCDir,
			},
		},
	}
	if cols := DetectCollisions(regCameoOK, CollisionOptions{Projects: projects, Exceptions: excs}); len(cols) != 0 {
		t.Fatalf("expected 0 collisions for sandra cameo between series-ab and book-c, got %+v", cols)
	}
	regCameoLeak := &Registry{
		Entries: append(slices.Clone(regCameoOK.Entries), NameEntry{
			RawName:     "Sandra HR",
			Normalized:  "sandra hr",
			Tokens:      []string{"sandra", "hr"},
			EntityID:    "sandra-hr",
			BookID:      bookD.Manifest.ID,
			SourceScope: "book",
			SourceRoot:  bookDDir,
		}),
	}
	if cols := DetectCollisions(regCameoLeak, CollisionOptions{Projects: projects, Exceptions: excs}); len(cols) == 0 {
		t.Fatalf("expected sandra collision to flag when book-d (outside allowed cameo scopes) uses Sandra, got 0")
	}
}

func writeJSONFile(t *testing.T, path, content string) {
	t.Helper()
	if err := storage.WriteFileAtomic(path, []byte(content), 0o640); err != nil {
		t.Fatalf("write %q: %v", path, err)
	}
}

func initTestBook(t *testing.T, dir, title, seriesDir, settingDir string) *storage.Project {
	t.Helper()
	proj, err := storage.InitProject(dir, title, "Author", core.ProseFormatNEOHTML)
	if err != nil {
		t.Fatalf("InitProject %q: %v", title, err)
	}
	if proj.Manifest.Novel == nil {
		proj.Manifest.Novel = &core.NovelMeta{}
	}
	if seriesDir != "" {
		proj.Manifest.Novel.SeriesRoot = seriesDir
	}
	if settingDir != "" {
		proj.Manifest.Novel.Settings = []string{settingDir}
	}
	if err := proj.SaveManifest(); err != nil {
		t.Fatalf("SaveManifest %q: %v", title, err)
	}
	return proj
}

func TestCheckAvailabilityAndCollisionFiltering(t *testing.T) {
	t.Parallel()

	reg := &Registry{
		Entries: []NameEntry{
			// Single-book prose repetition (should be dropped by CrossBook).
			{
				RawName:    "A19",
				Normalized: "a19",
				Tokens:     []string{"a19"},
				FromProse:  true,
				BookID:     "book-1",
				BookTitle:  "Book One",
				ChapterID:  "ch-1",
				Excerpt:    "Drove up the A19 toward York.",
			},
			{
				RawName:    "A19",
				Normalized: "a19",
				Tokens:     []string{"a19"},
				FromProse:  true,
				BookID:     "book-1",
				BookTitle:  "Book One",
				ChapterID:  "ch-2",
				Excerpt:    "Turned off the A19 at dawn.",
			},
			// Cross-book common noise (should be dropped by FilterCommon).
			{
				RawName:    "Monday",
				Normalized: "monday",
				Tokens:     []string{"monday"},
				FromProse:  true,
				BookID:     "book-1",
				BookTitle:  "Book One",
				ChapterID:  "ch-1",
				Excerpt:    "See you Monday morning.",
			},
			{
				RawName:    "Monday",
				Normalized: "monday",
				Tokens:     []string{"monday"},
				FromProse:  true,
				BookID:     "book-2",
				BookTitle:  "Book Two",
				ChapterID:  "ch-1",
				Excerpt:    "Called on Monday night.",
			},
			// Cross-book real character collision.
			{
				RawName:    "Daniel Briggs",
				Normalized: "daniel briggs",
				Tokens:     []string{"daniel", "briggs"},
				EntityID:   "char-briggs",
				NoteType:   core.NoteTypeCharacter,
				BookID:     "book-1",
				BookTitle:  "Book One",
			},
			{
				RawName:    "DC Briggs",
				Normalized: "dc briggs",
				Tokens:     []string{"briggs"},
				FromProse:  true,
				BookID:     "book-2",
				BookTitle:  "Book Two",
				ChapterID:  "ch-3",
				Excerpt:    "Wait for DC Briggs by the door.",
			},
		},
	}

	cols := DetectCollisions(reg, CollisionOptions{
		CrossBook:    true,
		FilterCommon: true,
		NoteType:     core.NoteTypeCharacter,
	})
	if len(cols) != 1 || cols[0].Key != "briggs" {
		t.Fatalf("expected only 'briggs' collision after filtering, got %+v", cols)
	}

	summary := SummarizeCollision(cols[0])
	if len(summary.BibleEntities) != 1 || len(summary.ProseByBook) != 1 || summary.ProseByBook[0].ChapterHits != 1 {
		t.Fatalf("unexpected CollisionSummary: %+v", summary)
	}

	avail := CheckAvailability(reg, []string{"Briggs", "Whitaker", "A19"})
	if len(avail) != 3 {
		t.Fatalf("CheckAvailability len = %d, want 3", len(avail))
	}
	if avail[0].Available || avail[0].BibleHits != 1 || avail[0].ProseHits != 1 {
		t.Fatalf("expected Briggs unavailable (1 bible, 1 prose), got %+v", avail[0])
	}
	if !avail[1].Available {
		t.Fatalf("expected Whitaker available, got %+v", avail[1])
	}
	if avail[2].Available || avail[2].ProseHits != 2 {
		t.Fatalf("expected A19 unavailable (2 prose), got %+v", avail[2])
	}
}
