package names

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/darkliquid/novel/pkg/storage"
)

const (
	exceptionsDirPerm  = 0o750
	exceptionsFilePerm = 0o640

	scopePrefixSetting = "setting:"
	scopePrefixSeries  = "series:"
	scopePrefixBook    = "book:"
	scopeSeries        = "series"
)

// ExceptionEntry records an intentional name or token reuse that suppresses
// collision diagnostics for the matching key, entities, and scopes.
type ExceptionEntry struct {
	Token       string   `yaml:"token,omitempty"     json:"token,omitempty"`
	Name        string   `yaml:"name,omitempty"      json:"name,omitempty"`
	EntityIDs   []string `yaml:"entityIds,omitempty" json:"entityIds,omitempty"`
	Books       []string `yaml:"books,omitempty"     json:"books,omitempty"`
	Series      []string `yaml:"series,omitempty"    json:"series,omitempty"`
	Settings    []string `yaml:"settings,omitempty"  json:"settings,omitempty"`
	Reason      string   `yaml:"reason,omitempty"    json:"reason,omitempty"`
	SourceScope string   `yaml:"-"                   json:"sourceScope,omitempty"`
	SourceRoot  string   `yaml:"-"                   json:"sourceRoot,omitempty"`
	SourcePath  string   `yaml:"-"                   json:"sourcePath,omitempty"`
}

// ExceptionFile is the on-disk YAML representation of names/exceptions.yaml.
type ExceptionFile struct {
	Exceptions []ExceptionEntry `yaml:"exceptions" json:"exceptions"`
}

// ExceptionsPath returns the standard exceptions file path under root.
func ExceptionsPath(root string) string {
	return filepath.Join(root, "names", "exceptions.yaml")
}

// LoadExceptionFile reads and parses an exceptions YAML file from path.
// If the file does not exist, it returns an empty ExceptionFile and nil error.
func LoadExceptionFile(path string) (ExceptionFile, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return ExceptionFile{}, nil
		}
		return ExceptionFile{}, fmt.Errorf("names: read exceptions %q: %w", path, err)
	}
	if len(strings.TrimSpace(string(raw))) == 0 {
		return ExceptionFile{}, nil
	}

	var parsed ExceptionFile
	if err := yaml.Unmarshal(raw, &parsed); err != nil {
		return ExceptionFile{}, fmt.Errorf("names: parse exceptions %q: %w", path, err)
	}
	srcScope, srcRoot := detectExceptionScope(path)
	for i := range parsed.Exceptions {
		parsed.Exceptions[i].SourcePath = path
		parsed.Exceptions[i].SourceScope = srcScope
		parsed.Exceptions[i].SourceRoot = srcRoot
	}
	return parsed, nil
}

// SaveExceptionFile writes f as YAML to path atomically, creating parent
// directories as needed.
func SaveExceptionFile(path string, f ExceptionFile) error {
	if err := os.MkdirAll(filepath.Dir(path), exceptionsDirPerm); err != nil {
		return fmt.Errorf("names: create exceptions directory for %q: %w", path, err)
	}
	data, err := yaml.Marshal(f)
	if err != nil {
		return fmt.Errorf("names: marshal exceptions %q: %w", path, err)
	}
	if err := storage.WriteFileAtomic(path, data, exceptionsFilePerm); err != nil {
		return fmt.Errorf("names: write exceptions %q: %w", path, err)
	}
	return nil
}

// LoadLayeredExceptions loads and concatenates exception entries from
// ExceptionsPath(root) for each root in roots.
func LoadLayeredExceptions(roots []string) ([]ExceptionEntry, error) {
	var all []ExceptionEntry
	for _, root := range roots {
		if strings.TrimSpace(root) == "" {
			continue
		}
		file, err := LoadExceptionFile(ExceptionsPath(root))
		if err != nil {
			return nil, err
		}
		all = append(all, file.Exceptions...)
	}
	return all, nil
}

// Covers reports whether e exempts a collision on key involving entityIDs
// without evaluating book/series/setting scope boundaries.
func (e ExceptionEntry) Covers(key string, entityIDs []string) bool {
	if !e.matchesKey(key) {
		return false
	}
	if len(e.EntityIDs) == 0 {
		return true
	}
	for _, id := range entityIDs {
		if id == "" {
			continue
		}
		if !slices.Contains(e.EntityIDs, id) {
			return false
		}
	}
	return true
}

// CoversEntries reports whether e exempts a collision on key involving entries,
// enforcing entityId, explicit Books/Series/Settings, and owning SourceScope
// boundaries so book- or series-scoped exceptions never suppress collisions
// introduced by other books outside that scope.
func (e ExceptionEntry) CoversEntries(key string, entries []NameEntry, lookup *scopeLookup) bool {
	if !e.matchesKey(key) || !e.coversEntityIDs(entries) {
		return false
	}
	if len(e.Books) > 0 || len(e.Series) > 0 || len(e.Settings) > 0 {
		return e.coversExplicitScopes(entries, lookup)
	}
	return e.coversOwningScope(entries, lookup)
}

func (e ExceptionEntry) coversEntityIDs(entries []NameEntry) bool {
	if len(e.EntityIDs) == 0 {
		return true
	}
	for _, entry := range entries {
		ek := entryEntityKey(entry)
		matched := slices.Contains(e.EntityIDs, ek) ||
			(entry.EntityID != "" && slices.Contains(e.EntityIDs, entry.EntityID))
		if !matched {
			return false
		}
	}
	return true
}

func (e ExceptionEntry) coversExplicitScopes(entries []NameEntry, lookup *scopeLookup) bool {
	for _, entry := range entries {
		if !e.entryInExplicitScopes(entry, lookup) {
			return false
		}
	}
	return true
}

func (e ExceptionEntry) coversOwningScope(entries []NameEntry, lookup *scopeLookup) bool {
	switch {
	case strings.HasPrefix(e.SourceScope, scopePrefixBook) || e.SourceScope == scopeBook:
		ownerBookID := strings.TrimPrefix(e.SourceScope, scopePrefixBook)
		for _, entry := range entries {
			if !entryBelongsToBook(entry, ownerBookID, e.SourceRoot) {
				return false
			}
		}
	case strings.HasPrefix(e.SourceScope, scopePrefixSeries) || e.SourceScope == scopeSeries:
		ownerSeriesID := strings.TrimPrefix(e.SourceScope, scopePrefixSeries)
		for _, entry := range entries {
			if !entryBelongsToSeries(entry, ownerSeriesID, e.SourceRoot, lookup) {
				return false
			}
		}
	}
	return true
}

func (e ExceptionEntry) matchesKey(key string) bool {
	normKey := NormalizeName(key)
	normToken := NormalizeName(e.Token)
	normName := NormalizeName(e.Name)

	hasKeyFilter := normToken != "" || normName != ""
	if !hasKeyFilter && len(e.EntityIDs) == 0 {
		return false
	}
	if hasKeyFilter && normToken != normKey && normName != normKey {
		return false
	}
	return true
}

func (e ExceptionEntry) entryInExplicitScopes(entry NameEntry, lookup *scopeLookup) bool {
	for _, b := range e.Books {
		if entryBelongsToBook(entry, b, "") {
			return true
		}
	}
	for _, s := range e.Series {
		if entryBelongsToSeries(entry, s, "", lookup) {
			return true
		}
	}
	for _, st := range e.Settings {
		if entryBelongsToSetting(entry, st, lookup) {
			return true
		}
	}
	return false
}

type manifestIDOnly struct {
	ID string `json:"id"`
}

func readManifestID(path string) (string, bool) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return "", false
	}
	var m manifestIDOnly
	if err := json.Unmarshal(raw, &m); err != nil {
		return "", true
	}
	return strings.TrimSpace(m.ID), true
}

func detectExceptionScope(path string) (string, string) {
	dir := filepath.Dir(path)
	root := dir
	if filepath.Base(dir) == "names" {
		root = filepath.Dir(dir)
	}
	root = filepath.Clean(root)
	if id, ok := readManifestID(filepath.Join(root, "setting.json")); ok {
		if id != "" {
			return scopePrefixSetting + id, root
		}
		return "setting", root
	}
	if id, ok := readManifestID(filepath.Join(root, "series.json")); ok {
		if id != "" {
			return scopePrefixSeries + id, root
		}
		return scopeSeries, root
	}
	if id, ok := readManifestID(filepath.Join(root, "book.json")); ok {
		if id != "" {
			return scopePrefixBook + id, root
		}
		return scopeBook, root
	}
	return "", root
}

type bookScopeMeta struct {
	bookID       string
	bookRoot     string
	seriesID     string
	seriesRoot   string
	settingIDs   []string
	settingRoots []string
}

type scopeLookup struct {
	byBookID     map[string]bookScopeMeta
	byBookRoot   map[string]bookScopeMeta
	seriesByRoot map[string]string
	settingByID  map[string]string
}

func buildScopeLookup(projects []*storage.Project) *scopeLookup {
	lk := &scopeLookup{
		byBookID:     make(map[string]bookScopeMeta, len(projects)),
		byBookRoot:   make(map[string]bookScopeMeta, len(projects)),
		seriesByRoot: make(map[string]string),
		settingByID:  make(map[string]string),
	}
	for _, proj := range projects {
		if proj == nil {
			continue
		}
		bookRoot := filepath.Clean(proj.Root)
		bookID := strings.TrimSpace(proj.Manifest.ID)
		if bookID == "" {
			bookID = filepath.Base(bookRoot)
		}

		meta := bookScopeMeta{
			bookID:   bookID,
			bookRoot: bookRoot,
		}
		if sr := proj.SeriesRoot(); sr != "" {
			cleanSR := filepath.Clean(sr)
			meta.seriesRoot = cleanSR
			if sid, ok := lk.seriesByRoot[cleanSR]; ok {
				meta.seriesID = sid
			} else if id, ok := readManifestID(filepath.Join(cleanSR, "series.json")); ok && id != "" {
				meta.seriesID = id
				lk.seriesByRoot[cleanSR] = id
			} else {
				fallback := filepath.Base(cleanSR)
				meta.seriesID = fallback
				lk.seriesByRoot[cleanSR] = fallback
			}
		}
		for _, stRoot := range proj.SettingRoots() {
			cleanSt := filepath.Clean(stRoot)
			meta.settingRoots = append(meta.settingRoots, cleanSt)
			if id, ok := readManifestID(filepath.Join(cleanSt, "setting.json")); ok && id != "" {
				meta.settingIDs = append(meta.settingIDs, id)
				lk.settingByID[strings.ToLower(id)] = cleanSt
			}
		}
		lk.byBookID[strings.ToLower(bookID)] = meta
		lk.byBookRoot[bookRoot] = meta
	}
	return lk
}

func entryBelongsToBook(entry NameEntry, bookID, bookRoot string) bool {
	if bookID != "" && entry.BookID != "" && strings.EqualFold(entry.BookID, bookID) {
		return true
	}
	if bookRoot != "" && entry.SourceRoot != "" && filepath.Clean(entry.SourceRoot) == filepath.Clean(bookRoot) {
		return true
	}
	return false
}

func entryBelongsToSeries(entry NameEntry, seriesID, seriesRoot string, lookup *scopeLookup) bool {
	cleanEntryRoot := ""
	if entry.SourceRoot != "" {
		cleanEntryRoot = filepath.Clean(entry.SourceRoot)
	}
	// Direct series Bible note match.
	if seriesRoot != "" && cleanEntryRoot != "" && cleanEntryRoot == filepath.Clean(seriesRoot) {
		return true
	}
	if seriesID != "" && lookup != nil && cleanEntryRoot != "" {
		if sid, ok := lookup.seriesByRoot[cleanEntryRoot]; ok && strings.EqualFold(sid, seriesID) {
			return true
		}
	}
	// Member book note or prose match.
	if lookup == nil {
		return false
	}
	meta, ok := lookup.bookMetaForEntry(entry, cleanEntryRoot)
	if !ok {
		return false
	}
	if seriesRoot != "" && meta.seriesRoot != "" && meta.seriesRoot == filepath.Clean(seriesRoot) {
		return true
	}
	return seriesID != "" && meta.seriesID != "" && strings.EqualFold(meta.seriesID, seriesID)
}

func (lk *scopeLookup) bookMetaForEntry(entry NameEntry, cleanEntryRoot string) (bookScopeMeta, bool) {
	if entry.BookID != "" {
		if meta, ok := lk.byBookID[strings.ToLower(entry.BookID)]; ok {
			return meta, true
		}
	}
	if cleanEntryRoot != "" {
		if meta, ok := lk.byBookRoot[cleanEntryRoot]; ok {
			return meta, true
		}
	}
	return bookScopeMeta{}, false
}

func entryBelongsToSetting(entry NameEntry, settingID string, lookup *scopeLookup) bool {
	if settingID == "" {
		return false
	}
	if sid, ok := strings.CutPrefix(entry.SourceScope, scopePrefixSetting); ok {
		if strings.EqualFold(sid, settingID) {
			return true
		}
	}
	if lookup == nil || entry.BookID == "" {
		return false
	}
	meta, ok := lookup.byBookID[strings.ToLower(entry.BookID)]
	if !ok {
		return false
	}
	for _, sid := range meta.settingIDs {
		if strings.EqualFold(sid, settingID) {
			return true
		}
	}
	return false
}
