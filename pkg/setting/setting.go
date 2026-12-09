package setting

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/darkliquid/novel/pkg/bible"
	"github.com/darkliquid/novel/pkg/core"
	"github.com/darkliquid/novel/pkg/series"
	"github.com/darkliquid/novel/pkg/storage"
)

const (
	settingDirPerm      = 0o750
	settingFilePerm     = 0o640
	shortIDChars        = 6
	settingManifestFile = "setting.json"
)

// Setting manages a shared setting workspace anchored by setting.json.
type Setting struct {
	Root     string
	Manifest core.SettingManifest
}

// Init creates a new shared setting workspace containing setting.json,
// notes/, links/edges.jsonl, names/, assets/, and .novel/locks/.
func Init(dir, title, description string, tags []string) (*Setting, error) {
	absDir, err := filepath.Abs(dir)
	if err != nil {
		return nil, fmt.Errorf("setting: abs path: %w", err)
	}
	if strings.TrimSpace(title) == "" {
		title = filepath.Base(absDir)
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	idSuffix := strings.ReplaceAll(uuid.NewString(), "-", "")[:shortIDChars]

	manifest := core.SettingManifest{
		ID:          "setting-" + storage.Slugify(title) + "-" + idSuffix,
		Title:       title,
		Description: description,
		Tags:        slices.Clone(tags),
		Created:     now,
		Modified:    now,
		Books:       []core.SettingBookEntry{},
		WritePolicy: core.WritePolicyAsk,
	}

	for _, sub := range []string{"notes", "links", "names", "assets", ".novel", ".novel/locks"} {
		if err := os.MkdirAll(filepath.Join(absDir, sub), settingDirPerm); err != nil {
			return nil, fmt.Errorf("setting: mkdir %q: %w", sub, err)
		}
	}
	edgesPath := filepath.Join(absDir, "links", "edges.jsonl")
	if _, err := os.Stat(edgesPath); errors.Is(err, os.ErrNotExist) {
		if err := storage.WriteFileAtomic(edgesPath, nil, settingFilePerm); err != nil {
			return nil, err
		}
	}

	s := &Setting{Root: absDir, Manifest: manifest}
	if err := s.SaveManifest(); err != nil {
		return nil, err
	}
	return s, nil
}

// Open opens a shared setting workspace from a directory path or @alias.
func Open(dir string) (*Setting, error) {
	absDir, err := resolveSettingDir(dir)
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(filepath.Join(absDir, settingManifestFile))
	if err != nil {
		return nil, fmt.Errorf("setting: read %s: %w", settingManifestFile, err)
	}
	var manifest core.SettingManifest
	if err := json.Unmarshal(data, &manifest); err != nil {
		return nil, fmt.Errorf("setting: parse %s: %w", settingManifestFile, err)
	}
	if manifest.Books == nil {
		manifest.Books = []core.SettingBookEntry{}
	}
	return &Setting{Root: absDir, Manifest: manifest}, nil
}

func resolveSettingDir(dir string) (string, error) {
	trimmed := strings.TrimSpace(dir)
	if rawAlias, ok := strings.CutPrefix(trimmed, "@"); ok {
		alias := strings.TrimSpace(rawAlias)
		if alias == "" {
			return "", errors.New("setting: setting alias cannot be empty")
		}
		cfg, _, err := storage.LoadConfigFile(storage.UserConfigPath())
		if err != nil {
			return "", fmt.Errorf("setting: load user config: %w", err)
		}
		mapped := strings.TrimSpace(cfg.Settings[alias])
		if mapped == "" {
			return "", fmt.Errorf("setting: unresolved setting alias %q", trimmed)
		}
		trimmed = mapped
	}
	absDir, err := filepath.Abs(trimmed)
	if err != nil {
		return "", fmt.Errorf("setting: abs path: %w", err)
	}
	return filepath.Clean(absDir), nil
}

// SaveManifest updates Modified and atomically writes setting.json.
func (s *Setting) SaveManifest() error {
	s.Manifest.Modified = time.Now().UTC().Format(time.RFC3339Nano)
	data, err := json.MarshalIndent(s.Manifest, "", "  ")
	if err != nil {
		return fmt.Errorf("setting: marshal %s: %w", settingManifestFile, err)
	}
	data = append(data, '\n')
	return storage.WriteFileAtomic(filepath.Join(s.Root, settingManifestFile), data, settingFilePerm)
}

// ResolvePath resolves p as a cleaned absolute path or a path relative to s.Root.
func (s *Setting) ResolvePath(p string) string {
	if filepath.IsAbs(p) {
		return filepath.Clean(p)
	}
	return filepath.Clean(filepath.Join(s.Root, p))
}

// AddBook links a book directory into this setting and records the setting in book.json.
func (s *Setting) AddBook(bookDir string) error {
	absBook := s.ResolvePath(bookDir)
	proj, err := storage.OpenProject(absBook)
	if err != nil {
		return err
	}
	if proj.Manifest.Novel == nil {
		proj.Manifest.Novel = &core.NovelMeta{}
	}
	cleanSetting := filepath.Clean(s.Root)
	if !slices.Contains(proj.SettingRoots(), cleanSetting) {
		proj.Manifest.Novel.Settings = append(
			proj.Manifest.Novel.Settings,
			portableRelPath(proj.Root, cleanSetting),
		)
		if err := proj.SaveManifest(); err != nil {
			return err
		}
	}

	s.upsertBookEntry(core.SettingBookEntry{
		ID:    proj.Manifest.ID,
		Title: proj.Manifest.Title,
		Path:  portableRelPath(cleanSetting, proj.Root),
	})
	return s.SaveManifest()
}

// AddSeries links a series and all of its member books into this setting.
func (s *Setting) AddSeries(seriesDir string) error {
	absSeries := s.ResolvePath(seriesDir)
	ser, err := series.OpenSeries(absSeries)
	if err != nil {
		return err
	}
	for _, book := range ser.Manifest.Books {
		if err := s.AddBook(ser.ResolveBookPath(book.Path)); err != nil {
			return err
		}
	}
	s.upsertSeriesEntry(core.SettingSeriesEntry{
		ID:    ser.Manifest.ID,
		Title: ser.Manifest.Title,
		Path:  portableRelPath(filepath.Clean(s.Root), ser.Root),
	})
	return s.SaveManifest()
}

// AddPath auto-detects whether bookOrSeriesDir is a series or a book, links it
// into this setting, and returns the list of added book roots.
func (s *Setting) AddPath(bookOrSeriesDir string) ([]string, error) {
	absDir := s.ResolvePath(bookOrSeriesDir)
	if _, err := os.Stat(filepath.Join(absDir, "series.json")); err == nil {
		ser, err := series.OpenSeries(absDir)
		if err != nil {
			return nil, err
		}
		if err := s.AddSeries(absDir); err != nil {
			return nil, err
		}
		seen := make(map[string]bool, len(ser.Manifest.Books))
		roots := make([]string, 0, len(ser.Manifest.Books))
		for _, book := range ser.Manifest.Books {
			bookRoot := ser.ResolveBookPath(book.Path)
			if seen[bookRoot] {
				continue
			}
			seen[bookRoot] = true
			roots = append(roots, bookRoot)
		}
		return roots, nil
	}
	if _, err := os.Stat(filepath.Join(absDir, "book.json")); err == nil {
		if err := s.AddBook(absDir); err != nil {
			return nil, err
		}
		return []string{absDir}, nil
	}
	return nil, fmt.Errorf("setting: %q contains neither series.json nor book.json", absDir)
}

// RemoveBook detaches a book from this setting, optionally copying referenced
// setting notes into the book's local notes/ directory before detaching.
func (s *Setting) RemoveBook(bookDir string, copyReferenced bool) error {
	absBook := s.ResolvePath(bookDir)
	proj, err := storage.OpenProject(absBook)
	if err != nil {
		return err
	}
	if copyReferenced {
		if err := s.copyReferencedNotesToBook(proj); err != nil {
			return err
		}
	}

	cleanSetting := filepath.Clean(s.Root)
	if proj.Manifest.Novel != nil && len(proj.Manifest.Novel.Settings) > 0 {
		kept := make([]string, 0, len(proj.Manifest.Novel.Settings))
		for _, raw := range proj.Manifest.Novel.Settings {
			if resolveProjectSettingEntry(proj, raw) == cleanSetting {
				continue
			}
			kept = append(kept, raw)
		}
		if len(kept) != len(proj.Manifest.Novel.Settings) {
			proj.Manifest.Novel.Settings = kept
			if err := proj.SaveManifest(); err != nil {
				return err
			}
		}
	}

	cleanBook := filepath.Clean(proj.Root)
	keptBooks := make([]core.SettingBookEntry, 0, len(s.Manifest.Books))
	for _, entry := range s.Manifest.Books {
		if entry.ID == proj.Manifest.ID || s.ResolvePath(entry.Path) == cleanBook {
			continue
		}
		keptBooks = append(keptBooks, entry)
	}
	s.Manifest.Books = keptBooks
	return s.SaveManifest()
}

// RemoveSeries detaches all member books of a series from this setting and
// removes the series entry from setting.json.
func (s *Setting) RemoveSeries(seriesDir string, copyReferenced bool) error {
	absSeries := s.ResolvePath(seriesDir)
	ser, err := series.OpenSeries(absSeries)
	if err != nil {
		return err
	}
	for _, book := range ser.Manifest.Books {
		if err := s.RemoveBook(ser.ResolveBookPath(book.Path), copyReferenced); err != nil {
			return err
		}
	}

	cleanSeries := filepath.Clean(ser.Root)
	keptSeries := make([]core.SettingSeriesEntry, 0, len(s.Manifest.Series))
	for _, entry := range s.Manifest.Series {
		if entry.ID == ser.Manifest.ID || s.ResolvePath(entry.Path) == cleanSeries {
			continue
		}
		keptSeries = append(keptSeries, entry)
	}
	s.Manifest.Series = keptSeries
	return s.SaveManifest()
}

// OpenMemberBooks opens all books registered in setting.json, deduplicated by
// cleaned resolved path.
func (s *Setting) OpenMemberBooks() ([]*storage.Project, error) {
	seen := make(map[string]bool, len(s.Manifest.Books))
	books := make([]*storage.Project, 0, len(s.Manifest.Books))
	for _, entry := range s.Manifest.Books {
		bookPath := s.ResolvePath(entry.Path)
		if seen[bookPath] {
			continue
		}
		seen[bookPath] = true
		proj, err := storage.OpenProject(bookPath)
		if err != nil {
			return nil, fmt.Errorf("setting: open book %q: %w", entry.Title, err)
		}
		books = append(books, proj)
	}
	return books, nil
}

func (s *Setting) copyReferencedNotesToBook(proj *storage.Project) error {
	layers, err := bible.LoadGraphLayers(proj)
	if err != nil {
		return err
	}
	cleanSetting := filepath.Clean(s.Root)
	cleanBook := filepath.Clean(proj.Root)

	var settingNotes map[string]core.Note
	var bookLocalNotes map[string]core.Note
	referenced := make(map[string]bool)

	for _, layer := range layers {
		cleanLayerRoot := filepath.Clean(layer.Root)
		switch cleanLayerRoot {
		case cleanSetting:
			settingNotes = layer.Notes
		case cleanBook:
			bookLocalNotes = layer.Notes
		}
		if cleanLayerRoot != cleanSetting {
			for _, edge := range layer.Edges {
				addRef(referenced, edge.From)
				addRef(referenced, edge.To)
			}
		}
	}
	if len(settingNotes) == 0 {
		return nil
	}

	if err := collectBookSceneRefs(proj, referenced); err != nil {
		return err
	}

	for id, note := range settingNotes {
		if !referenced[id] {
			continue
		}
		if _, exists := bookLocalNotes[id]; exists {
			continue
		}
		if note.Type == "" {
			note.Type = core.NoteTypeIdea
		}
		raw, err := storage.RenderNoteMarkdown(note)
		if err != nil {
			return err
		}
		target := filepath.Join(proj.Root, "notes", string(note.Type), note.ID+".md")
		if err := storage.WriteFileAtomic(target, raw, settingFilePerm); err != nil {
			return err
		}
	}
	return nil
}

func collectBookSceneRefs(proj *storage.Project, refs map[string]bool) error {
	for _, chID := range proj.Manifest.ChapterOrder {
		sheets, err := proj.LoadSceneSheets(chID)
		if err != nil {
			return err
		}
		for _, sh := range sheets {
			addRef(refs, sh.LocationID)
			addRef(refs, sh.POV)
			for _, castID := range sh.CastIDs {
				addRef(refs, castID)
			}
		}
	}
	chapters, err := proj.LoadAllChapters()
	if err != nil {
		return err
	}
	for _, ch := range chapters {
		for _, sc := range ch.Scenes {
			for _, para := range sc.Paragraphs {
				for _, entityRef := range para.EntityRefs {
					addRef(refs, entityRef.EntityID)
				}
			}
		}
	}
	return nil
}

func addRef(refs map[string]bool, id string) {
	trimmed := strings.TrimSpace(id)
	if trimmed != "" {
		refs[trimmed] = true
	}
}

func resolveProjectSettingEntry(proj *storage.Project, raw string) string {
	target := strings.TrimSpace(raw)
	if target == "" {
		return ""
	}
	if rawAlias, ok := strings.CutPrefix(target, "@"); ok {
		alias := strings.TrimSpace(rawAlias)
		mapped := strings.TrimSpace(proj.Config.Settings[alias])
		if mapped == "" {
			return ""
		}
		target = mapped
	}
	if !filepath.IsAbs(target) {
		target = filepath.Join(proj.Root, target)
	}
	return filepath.Clean(target)
}

func portableRelPath(base, target string) string {
	rel, err := filepath.Rel(base, target)
	if err != nil {
		return filepath.Clean(target)
	}
	return filepath.ToSlash(rel)
}

func (s *Setting) upsertBookEntry(entry core.SettingBookEntry) {
	entryPath := s.ResolvePath(entry.Path)
	for i := range s.Manifest.Books {
		if s.Manifest.Books[i].ID == entry.ID || s.ResolvePath(s.Manifest.Books[i].Path) == entryPath {
			s.Manifest.Books[i] = entry
			sortSettingBooks(s.Manifest.Books)
			return
		}
	}
	s.Manifest.Books = append(s.Manifest.Books, entry)
	sortSettingBooks(s.Manifest.Books)
}

func sortSettingBooks(books []core.SettingBookEntry) {
	slices.SortFunc(books, func(a, b core.SettingBookEntry) int {
		if c := strings.Compare(a.Title, b.Title); c != 0 {
			return c
		}
		return strings.Compare(a.ID, b.ID)
	})
}

func (s *Setting) upsertSeriesEntry(entry core.SettingSeriesEntry) {
	entryPath := s.ResolvePath(entry.Path)
	for i := range s.Manifest.Series {
		if s.Manifest.Series[i].ID == entry.ID || s.ResolvePath(s.Manifest.Series[i].Path) == entryPath {
			s.Manifest.Series[i] = entry
			sortSettingSeries(s.Manifest.Series)
			return
		}
	}
	s.Manifest.Series = append(s.Manifest.Series, entry)
	sortSettingSeries(s.Manifest.Series)
}

func sortSettingSeries(items []core.SettingSeriesEntry) {
	slices.SortFunc(items, func(a, b core.SettingSeriesEntry) int {
		if c := strings.Compare(a.Title, b.Title); c != 0 {
			return c
		}
		return strings.Compare(a.ID, b.ID)
	})
}
