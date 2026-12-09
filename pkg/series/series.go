package series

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

	"github.com/darkliquid/novel/pkg/assets"
	"github.com/darkliquid/novel/pkg/bible"
	"github.com/darkliquid/novel/pkg/core"
	"github.com/darkliquid/novel/pkg/storage"
)

const (
	seriesDirPerm  = 0o750
	seriesFilePerm = 0o640
	shortIDChars   = 6
	defaultDim     = 384
)

// Series manages a shared-world multi-novel workspace anchored by series.json.
type Series struct {
	Root     string
	Manifest core.SeriesManifest
}

// InitSeries creates a new shared-world series directory containing series.json,
// shared notes/, links/edges.jsonl, assets/, and .novel/locks/.
func InitSeries(dir, title, author, description string) (*Series, error) {
	absDir, err := filepath.Abs(dir)
	if err != nil {
		return nil, fmt.Errorf("series: abs path: %w", err)
	}
	if strings.TrimSpace(title) == "" {
		title = filepath.Base(absDir)
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	idSuffix := strings.ReplaceAll(uuid.NewString(), "-", "")[:shortIDChars]

	manifest := core.SeriesManifest{
		ID:          "series-" + storage.Slugify(title) + "-" + idSuffix,
		Title:       title,
		Author:      author,
		Description: description,
		Created:     now,
		Modified:    now,
		Books:       []core.SeriesBookEntry{},
		WritePolicy: core.WritePolicyAsk,
		Embed: core.EmbedConfig{
			Provider: "auto",
			Dim:      defaultDim,
		},
	}

	for _, sub := range []string{"notes", "links", "assets", ".novel", ".novel/locks"} {
		if err := os.MkdirAll(filepath.Join(absDir, sub), seriesDirPerm); err != nil {
			return nil, fmt.Errorf("series: mkdir %q: %w", sub, err)
		}
	}
	edgesPath := filepath.Join(absDir, "links", "edges.jsonl")
	if _, err := os.Stat(edgesPath); errors.Is(err, os.ErrNotExist) {
		if err := storage.WriteFileAtomic(edgesPath, nil, seriesFilePerm); err != nil {
			return nil, err
		}
	}

	s := &Series{Root: absDir, Manifest: manifest}
	if err := s.SaveManifest(); err != nil {
		return nil, err
	}
	return s, nil
}

// OpenSeries opens series.json from dir, or if dir is a linked novel directory
// containing book.json, resolves and opens its parent series.
func OpenSeries(dirOrBookDir string) (*Series, error) {
	absDir, err := filepath.Abs(dirOrBookDir)
	if err != nil {
		return nil, fmt.Errorf("series: abs path: %w", err)
	}
	seriesPath := filepath.Join(absDir, "series.json")
	if _, statErr := os.Stat(seriesPath); errors.Is(statErr, os.ErrNotExist) {
		proj, pErr := storage.OpenProject(absDir)
		if pErr == nil && proj.HasSharedBible() {
			absDir = proj.SeriesRoot()
			seriesPath = filepath.Join(absDir, "series.json")
		}
	}

	data, err := os.ReadFile(seriesPath)
	if err != nil {
		return nil, fmt.Errorf("series: read series.json: %w", err)
	}
	var manifest core.SeriesManifest
	if err := json.Unmarshal(data, &manifest); err != nil {
		return nil, fmt.Errorf("series: parse series.json: %w", err)
	}
	return &Series{Root: absDir, Manifest: manifest}, nil
}

// SaveManifest atomically writes series.json.
func (s *Series) SaveManifest() error {
	s.Manifest.Modified = time.Now().UTC().Format(time.RFC3339Nano)
	data, err := json.MarshalIndent(s.Manifest, "", "  ")
	if err != nil {
		return fmt.Errorf("series: marshal series.json: %w", err)
	}
	data = append(data, '\n')
	return storage.WriteFileAtomic(filepath.Join(s.Root, "series.json"), data, seriesFilePerm)
}

// ResolveBookPath resolves a series book path (relative to s.Root or absolute).
func (s *Series) ResolveBookPath(bookDir string) string {
	if filepath.IsAbs(bookDir) {
		return filepath.Clean(bookDir)
	}
	return filepath.Clean(filepath.Join(s.Root, bookDir))
}

// CreateBook initializes a new novel project linked into the series, inheriting
// the series author, series title, shared World Bible, and any shared settings
// common to all existing books in the series.
func (s *Series) CreateBook(
	bookDir, title string,
	bookNum int,
	format core.ProseFormat,
) (*storage.Project, error) {
	inherited := s.commonSettings()
	absBook := s.ResolveBookPath(bookDir)
	if strings.TrimSpace(title) == "" {
		title = filepath.Base(absBook)
	}
	if _, err := storage.InitProject(absBook, title, s.Manifest.Author, format); err != nil {
		return nil, err
	}
	proj, _, _, err := s.AttachBook(absBook, bookNum, false)
	if err != nil {
		return nil, err
	}
	if len(inherited) > 0 {
		if proj.Manifest.Novel == nil {
			proj.Manifest.Novel = &core.NovelMeta{}
		}
		settings := make([]string, 0, len(inherited))
		for _, settingRoot := range inherited {
			rel, relErr := filepath.Rel(absBook, settingRoot)
			if relErr != nil {
				settings = append(settings, settingRoot)
			} else {
				settings = append(settings, filepath.ToSlash(rel))
			}
		}
		proj.Manifest.Novel.Settings = settings
		if saveErr := proj.SaveManifest(); saveErr != nil {
			return nil, saveErr
		}
	}
	return proj, nil
}

// AttachBook links an existing novel directory into the series, optionally migrating
// its local Story Bible notes, edges, and entity assets into the shared World Bible.
func (s *Series) AttachBook(
	bookDir string,
	bookNum int,
	migrateBible bool,
) (*storage.Project, int, int, error) {
	absBook := s.ResolveBookPath(bookDir)
	proj, err := storage.OpenProject(absBook)
	if err != nil {
		return nil, 0, 0, err
	}

	var localGraph *bible.Graph
	var localAssets []core.AssetMeta
	if migrateBible {
		localGraph, _ = bible.LoadGraph(proj)
		localAssets, _ = assets.ListAssets(proj, "")
	}

	if bookNum <= 0 {
		bookNum = s.nextBookNumber()
	}
	relToSeries, err := filepath.Rel(absBook, s.Root)
	if err != nil {
		relToSeries = s.Root
	}
	relToBook, err := filepath.Rel(s.Root, absBook)
	if err != nil {
		relToBook = absBook
	}

	proj.Manifest.Series = s.Manifest.Title
	if s.Manifest.Author != "" {
		proj.Manifest.Author = s.Manifest.Author
	}
	if proj.Manifest.Novel == nil {
		proj.Manifest.Novel = &core.NovelMeta{}
	}
	proj.Manifest.Novel.SeriesRoot = filepath.ToSlash(relToSeries)
	proj.Manifest.Novel.BookNumber = bookNum
	if err := proj.SaveManifest(); err != nil {
		return nil, 0, 0, err
	}

	s.upsertBookEntry(core.SeriesBookEntry{
		ID:         proj.Manifest.ID,
		BookNumber: bookNum,
		Title:      proj.Manifest.Title,
		Path:       filepath.ToSlash(relToBook),
	})
	if err := s.SaveManifest(); err != nil {
		return nil, 0, 0, err
	}

	reopened, err := storage.OpenProject(absBook)
	if err != nil {
		return nil, 0, 0, err
	}
	if !migrateBible || localGraph == nil {
		return reopened, 0, 0, nil
	}
	notesMoved, edgesMoved, err := migrateLocalBibleToSeries(reopened, absBook, localGraph, localAssets)
	if err != nil {
		return nil, 0, 0, err
	}
	return reopened, notesMoved, edgesMoved, nil
}

// OpenBooks opens all novels registered in the series sorted by BookNumber.
func (s *Series) OpenBooks() ([]*storage.Project, error) {
	entries := slices.Clone(s.Manifest.Books)
	slices.SortFunc(entries, func(a, b core.SeriesBookEntry) int {
		if a.BookNumber != b.BookNumber {
			return a.BookNumber - b.BookNumber
		}
		return strings.Compare(a.Title, b.Title)
	})
	out := make([]*storage.Project, 0, len(entries))
	for _, ent := range entries {
		p, err := storage.OpenProject(s.ResolveBookPath(ent.Path))
		if err != nil {
			return nil, fmt.Errorf("series: open book %q: %w", ent.Title, err)
		}
		out = append(out, p)
	}
	return out, nil
}

// EffectiveSettings returns the deduplicated union of resolved shared setting
// roots across all member books in the series.
func (s *Series) EffectiveSettings() ([]string, error) {
	books, err := s.OpenBooks()
	if err != nil {
		return nil, err
	}
	seen := make(map[string]bool)
	var out []string
	for _, b := range books {
		for _, root := range b.SettingRoots() {
			clean := filepath.Clean(root)
			if seen[clean] {
				continue
			}
			seen[clean] = true
			out = append(out, clean)
		}
	}
	return out, nil
}

func (s *Series) commonSettings() []string {
	books, err := s.OpenBooks()
	if err != nil || len(books) == 0 {
		return nil
	}
	common := books[0].SettingRoots()
	if len(common) == 0 {
		return nil
	}
	for _, b := range books[1:] {
		bSet := make(map[string]bool)
		for _, root := range b.SettingRoots() {
			bSet[filepath.Clean(root)] = true
		}
		filtered := make([]string, 0, len(common))
		for _, root := range common {
			clean := filepath.Clean(root)
			if bSet[clean] {
				filtered = append(filtered, clean)
			}
		}
		common = filtered
		if len(common) == 0 {
			return nil
		}
	}
	return common
}

func (s *Series) nextBookNumber() int {
	maxNum := 0
	for _, b := range s.Manifest.Books {
		if b.BookNumber > maxNum {
			maxNum = b.BookNumber
		}
	}
	return maxNum + 1
}

func (s *Series) upsertBookEntry(entry core.SeriesBookEntry) {
	for i := range s.Manifest.Books {
		if s.Manifest.Books[i].ID == entry.ID || s.Manifest.Books[i].Path == entry.Path {
			s.Manifest.Books[i] = entry
			sortSeriesBooks(s.Manifest.Books)
			return
		}
	}
	s.Manifest.Books = append(s.Manifest.Books, entry)
	sortSeriesBooks(s.Manifest.Books)
}

func sortSeriesBooks(books []core.SeriesBookEntry) {
	slices.SortFunc(books, func(a, b core.SeriesBookEntry) int {
		if a.BookNumber != b.BookNumber {
			return a.BookNumber - b.BookNumber
		}
		return strings.Compare(a.Title, b.Title)
	})
}

func migrateLocalBibleToSeries(
	reopened *storage.Project,
	bookDir string,
	localGraph *bible.Graph,
	localAssets []core.AssetMeta,
) (int, int, error) {
	sharedGraph, err := bible.LoadGraph(reopened)
	if err != nil {
		return 0, 0, err
	}

	notesMoved := 0
	for _, n := range bible.ListNotes(localGraph, "") {
		if strings.EqualFold(n.Fields["scope"], "book") {
			continue
		}
		origPath := n.FilePath
		if _, err := bible.UpsertNote(reopened, sharedGraph, n); err != nil {
			return notesMoved, 0, err
		}
		notesMoved++
		if origPath != "" && strings.HasPrefix(origPath, bookDir+string(filepath.Separator)) {
			_ = os.Remove(origPath)
		}
	}

	edgesMoved := 0
	for _, e := range localGraph.Edges {
		if _, err := bible.AddOrUpdateEdge(reopened, sharedGraph, e); err != nil {
			return notesMoved, edgesMoved, err
		}
		edgesMoved++
	}
	if len(localGraph.Edges) > 0 {
		_ = os.Remove(filepath.Join(bookDir, "links", "edges.jsonl"))
	}

	migrateLocalAssets(reopened, bookDir, localAssets)
	return notesMoved, edgesMoved, nil
}

func migrateLocalAssets(reopened *storage.Project, bookDir string, localAssets []core.AssetMeta) {
	if !reopened.HasSharedBible() {
		return
	}
	for _, a := range localAssets {
		if a.Slot == core.AssetSlotCover || a.Slot == core.AssetSlotSceneIllustration {
			continue
		}
		metaSrc := filepath.Join(bookDir, "assets", a.ID+".json")
		if raw, err := os.ReadFile(metaSrc); err == nil {
			_ = storage.WriteFileAtomic(
				filepath.Join(reopened.BibleRoot(), "assets", a.ID+".json"),
				raw,
				seriesFilePerm,
			)
			_ = os.Remove(metaSrc)
		}
		mediaSrc := filepath.Join(bookDir, "assets", a.FileName)
		if data, err := os.ReadFile(mediaSrc); err == nil {
			_ = storage.WriteFileAtomic(filepath.Join(reopened.BibleRoot(), "assets", a.FileName), data, seriesFilePerm)
			_ = os.Remove(mediaSrc)
		}
	}
}
