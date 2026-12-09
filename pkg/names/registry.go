package names

import (
	"cmp"
	"path/filepath"
	"slices"
	"strings"

	"github.com/darkliquid/novel/pkg/bible"
	"github.com/darkliquid/novel/pkg/core"
	"github.com/darkliquid/novel/pkg/storage"
)

// NameEntry represents a single canonical name, alias, or prose proper-noun
// reference indexed in a cross-book name registry.
type NameEntry struct {
	RawName      string        `json:"rawName"`
	Normalized   string        `json:"normalized"`
	Tokens       []string      `json:"tokens,omitempty"`
	EntityID     string        `json:"entityId,omitempty"`
	NoteType     core.NoteType `json:"noteType,omitempty"`
	IsAlias      bool          `json:"isAlias,omitempty"`
	SourceScope  string        `json:"sourceScope,omitempty"`
	SourceRoot   string        `json:"sourceRoot,omitempty"`
	BookID       string        `json:"bookId,omitempty"`
	BookTitle    string        `json:"bookTitle,omitempty"`
	FilePath     string        `json:"filePath,omitempty"`
	FromProse    bool          `json:"fromProse,omitempty"`
	ChapterID    string        `json:"chapterId,omitempty"`
	SceneNum     int           `json:"sceneNum,omitempty"`
	ParagraphIdx int           `json:"paragraphIdx,omitempty"`
	Excerpt      string        `json:"excerpt,omitempty"`
}

// RegistryOptions controls optional behavior when building a Registry.
type RegistryOptions struct {
	ScanProse bool
}

// Registry holds indexed entity names, aliases, and optional prose proper nouns
// across one or more novel projects.
type Registry struct {
	Entries []NameEntry `json:"entries"`
	Books   []string    `json:"books,omitempty"`
}

type bibleDedupKey struct {
	sourceRoot string
	entityID   string
	normalized string
}

// BuildRegistry collects Story Bible titles, aliases, contextual aliases, and
// (when opts.ScanProse is true) prose proper nouns across projects.
func BuildRegistry(projects []*storage.Project, opts RegistryOptions) (*Registry, error) {
	reg := &Registry{}
	seenBible := make(map[bibleDedupKey]bool)
	seenBooks := make(map[string]bool)

	for _, proj := range projects {
		if proj == nil {
			continue
		}
		bookID := proj.Manifest.ID
		if bookID == "" {
			bookID = filepath.Base(proj.Root)
		}
		if !seenBooks[bookID] {
			seenBooks[bookID] = true
			reg.Books = append(reg.Books, bookID)
		}

		layers, err := bible.LoadGraphLayers(proj)
		if err != nil {
			return nil, err
		}

		knownNormalized := make(map[string]bool)
		bibleEntries := collectBibleEntries(proj, layers, seenBible, knownNormalized)
		reg.Entries = append(reg.Entries, bibleEntries...)

		if opts.ScanProse {
			proseEntries, err := scanProjectProse(proj, knownNormalized)
			if err != nil {
				return nil, err
			}
			reg.Entries = append(reg.Entries, proseEntries...)
		}
	}

	slices.SortFunc(reg.Entries, compareNameEntries)
	return reg, nil
}

func collectBibleEntries(
	proj *storage.Project,
	layers []bible.GraphLayer,
	seenBible map[bibleDedupKey]bool,
	knownNormalized map[string]bool,
) []NameEntry {
	var out []NameEntry
	for _, layer := range layers {
		bookID := ""
		bookTitle := ""
		if layer.Scope == scopeBook {
			bookID = proj.Manifest.ID
			bookTitle = proj.Manifest.Title
		}
		for _, note := range layer.Notes {
			out = appendNoteName(out, note, note.Title, false, bookID, bookTitle, seenBible, knownNormalized)
			for _, alias := range note.Aliases {
				out = appendNoteName(out, note, alias, true, bookID, bookTitle, seenBible, knownNormalized)
			}
			for _, alias := range note.ContextualAliases {
				out = appendNoteName(out, note, alias, true, bookID, bookTitle, seenBible, knownNormalized)
			}
		}
	}
	return out
}

func appendNoteName(
	dst []NameEntry,
	note core.Note,
	raw string,
	isAlias bool,
	bookID, bookTitle string,
	seenBible map[bibleDedupKey]bool,
	knownNormalized map[string]bool,
) []NameEntry {
	trimmed := strings.TrimSpace(raw)
	norm := NormalizeName(trimmed)
	if norm == "" {
		return dst
	}
	knownNormalized[norm] = true

	key := bibleDedupKey{
		sourceRoot: filepath.Clean(note.SourceRoot),
		entityID:   note.ID,
		normalized: norm,
	}
	if seenBible[key] {
		return dst
	}
	seenBible[key] = true

	return append(dst, NameEntry{
		RawName:     trimmed,
		Normalized:  norm,
		Tokens:      ExtractDistinctiveTokens(trimmed),
		EntityID:    note.ID,
		NoteType:    note.Type,
		IsAlias:     isAlias,
		SourceScope: note.SourceScope,
		SourceRoot:  note.SourceRoot,
		BookID:      bookID,
		BookTitle:   bookTitle,
		FilePath:    note.FilePath,
	})
}

func compareNameEntries(a, b NameEntry) int {
	return cmp.Or(
		cmp.Compare(a.Normalized, b.Normalized),
		cmp.Compare(a.EntityID, b.EntityID),
		cmp.Compare(a.BookID, b.BookID),
		cmp.Compare(a.ChapterID, b.ChapterID),
	)
}

// Lookup returns all registry entries matching query by exact normalized name,
// normalized substring containment, or shared distinctive token.
func (r *Registry) Lookup(query string) []NameEntry {
	if r == nil {
		return nil
	}
	normQuery := NormalizeName(query)
	if normQuery == "" {
		return nil
	}
	queryTokens := ExtractDistinctiveTokens(query)

	var matches []NameEntry
	for _, entry := range r.Entries {
		if entryMatchesQuery(entry, normQuery, queryTokens) {
			matches = append(matches, entry)
		}
	}
	return matches
}

func entryMatchesQuery(entry NameEntry, normQuery string, queryTokens []string) bool {
	if entry.Normalized == normQuery || strings.Contains(entry.Normalized, normQuery) {
		return true
	}
	for _, qt := range queryTokens {
		if slices.Contains(entry.Tokens, qt) {
			return true
		}
	}
	return false
}

// Filter returns entries matching the given noteType (when non-empty) and
// bookID (when non-empty).
func (r *Registry) Filter(noteType core.NoteType, bookID string) []NameEntry {
	if r == nil {
		return nil
	}
	var out []NameEntry
	for _, entry := range r.Entries {
		if noteType != "" && entry.NoteType != noteType {
			continue
		}
		if bookID != "" && entry.BookID != bookID {
			continue
		}
		out = append(out, entry)
	}
	return out
}
