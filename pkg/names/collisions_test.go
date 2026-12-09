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
