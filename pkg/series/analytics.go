package series

import (
	"context"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/darkliquid/novel-mcp/pkg/bible"
	"github.com/darkliquid/novel-mcp/pkg/core"
	"github.com/darkliquid/novel-mcp/pkg/index"
	"github.com/darkliquid/novel-mcp/pkg/rag"
	"github.com/darkliquid/novel-mcp/pkg/stats"
	"github.com/darkliquid/novel-mcp/pkg/storage"
)

const (
	defaultSeriesSearchLimit = 10
	pctScale                 = 100.0
)

// BookSummary summarizes one book inside a series overview.
type BookSummary struct {
	BookNumber int    `json:"bookNumber"`
	ID         string `json:"id"`
	Title      string `json:"title"`
	Path       string `json:"path"`
	Chapters   int    `json:"chapters"`
	Scenes     int    `json:"scenes"`
	Words      int    `json:"words"`
}

// Overview summarizes a multi-book series and its shared World Bible.
type Overview struct {
	ID              string        `json:"id"`
	Title           string        `json:"title"`
	Author          string        `json:"author"`
	Description     string        `json:"description,omitempty"`
	SharedBibleRoot string        `json:"sharedBibleRoot"`
	TotalWords      int           `json:"totalWords"`
	SharedNotes     int           `json:"sharedNotes"`
	SharedEdges     int           `json:"sharedEdges"`
	Books           []BookSummary `json:"books"`
}

// SearchHit wraps rag.SearchHit with the originating book's metadata.
type SearchHit struct {
	rag.SearchHit

	BookNumber int    `json:"bookNumber"`
	BookID     string `json:"bookId"`
	BookTitle  string `json:"bookTitle"`
}

// CrossBookCharacter summarizes a character's appearance across books in a series.
type CrossBookCharacter struct {
	EntityID       string         `json:"entityId"`
	Name           string         `json:"name"`
	BooksCount     int            `json:"booksCount"`
	TotalScenes    int            `json:"totalScenes"`
	TotalMentions  int            `json:"totalMentions"`
	MentionsByBook map[string]int `json:"mentionsByBook"`
}

// StatsReport aggregates per-book readability/stylometrics, book-to-book
// trajectory deltas, and cross-book character presence.
type StatsReport struct {
	SeriesTitle   string               `json:"seriesTitle"`
	Author        string               `json:"author"`
	TotalWords    int                  `json:"totalWords"`
	BookUnits     []stats.UnitStats    `json:"bookUnits"`
	BookDeltas    []stats.MetricDelta  `json:"bookDeltas,omitempty"`
	CharacterArcs []CrossBookCharacter `json:"characterArcs,omitempty"`
}

// Overview collects book counts and shared World Bible totals across the series.
func (s *Series) Overview() (Overview, error) {
	books, err := s.OpenBooks()
	if err != nil {
		return Overview{}, err
	}

	sharedNotes, sharedEdges := s.loadSharedBibleCounts(books)
	summaries := make([]BookSummary, 0, len(books))
	totalWords := 0

	for i, p := range books {
		chs, err := p.LoadAllChapters()
		if err != nil {
			return Overview{}, err
		}
		scCount, words := countChaptersWords(chs)
		totalWords += words
		rel, _ := s.relativePath(p.Root)
		summaries = append(summaries, BookSummary{
			BookNumber: bookNumberOrIndex(p, i+1),
			ID:         p.Manifest.ID,
			Title:      p.Manifest.Title,
			Path:       rel,
			Chapters:   len(chs),
			Scenes:     scCount,
			Words:      words,
		})
	}

	return Overview{
		ID:              s.Manifest.ID,
		Title:           s.Manifest.Title,
		Author:          s.Manifest.Author,
		Description:     s.Manifest.Description,
		SharedBibleRoot: s.Root,
		TotalWords:      totalWords,
		SharedNotes:     sharedNotes,
		SharedEdges:     sharedEdges,
		Books:           summaries,
	}, nil
}

// Search performs hybrid FTS5 + vector + graph search across every book in the
// series (or a matching book filter) and the shared World Bible.
func (s *Series) Search(ctx context.Context, query string, limit int, bookFilter string) ([]SearchHit, error) {
	if limit <= 0 {
		limit = defaultSeriesSearchLimit
	}
	books, err := s.OpenBooks()
	if err != nil {
		return nil, err
	}

	emb, err := rag.NewEmbedder(s.Manifest.Embed)
	if err != nil {
		return nil, err
	}

	seenNotes := make(map[string]bool)
	var allHits []SearchHit

	for idx, proj := range books {
		bookNum := bookNumberOrIndex(proj, idx+1)
		if bookFilter != "" && !matchesBookFilter(proj, bookNum, bookFilter) {
			continue
		}
		hits, sErr := searchOneBook(ctx, proj, emb, query, limit)
		if sErr != nil {
			return nil, sErr
		}
		for _, h := range hits {
			if h.SourceType == "note" {
				if seenNotes[h.SourceID] {
					continue
				}
				seenNotes[h.SourceID] = true
				allHits = append(allHits, SearchHit{
					SearchHit:  h,
					BookNumber: 0,
					BookID:     s.Manifest.ID,
					BookTitle:  s.Manifest.Title + " (World Bible)",
				})
				continue
			}
			allHits = append(allHits, SearchHit{
				SearchHit:  h,
				BookNumber: bookNum,
				BookID:     proj.Manifest.ID,
				BookTitle:  proj.Manifest.Title,
			})
		}
	}

	slices.SortFunc(allHits, func(a, b SearchHit) int {
		if b.Score > a.Score {
			return 1
		}
		if b.Score < a.Score {
			return -1
		}
		return 0
	})
	if len(allHits) > limit {
		allHits = allHits[:limit]
	}
	return allHits, nil
}

// ComputeStats calculates per-book stylometrics/readability, book-to-book deltas,
// and cross-book character presence across the series.
func (s *Series) ComputeStats() (StatsReport, error) {
	books, err := s.OpenBooks()
	if err != nil {
		return StatsReport{}, err
	}

	bookUnits := make([]stats.UnitStats, 0, len(books))
	charMap := make(map[string]*CrossBookCharacter)
	totalWords := 0

	for idx, proj := range books {
		bookNum := bookNumberOrIndex(proj, idx+1)
		granRep, gErr := stats.ComputeGranularStats(proj, "")
		if gErr != nil {
			return StatsReport{}, gErr
		}
		u := granRep.Novel
		u.Granularity = stats.Granularity("book")
		u.Index = bookNum
		u.ParentID = s.Manifest.ID
		bookUnits = append(bookUnits, u)
		totalWords += u.WordCount

		projRep, pErr := stats.ComputeProjectStats(proj)
		if pErr == nil {
			accumulateBookPresence(charMap, proj.Manifest.Title, projRep.CharacterPresence)
		}
	}

	if totalWords > 0 {
		for i := range bookUnits {
			bookUnits[i].WordSharePct = pctScale * float64(bookUnits[i].WordCount) / float64(totalWords)
		}
	}

	arcs := buildSortedCharacterArcs(charMap)
	return StatsReport{
		SeriesTitle:   s.Manifest.Title,
		Author:        s.Manifest.Author,
		TotalWords:    totalWords,
		BookUnits:     bookUnits,
		BookDeltas:    stats.ComputeSequentialTrajectory(bookUnits),
		CharacterArcs: arcs,
	}, nil
}

func (s *Series) loadSharedBibleCounts(books []*storage.Project) (int, int) {
	if len(books) > 0 {
		if g, err := bible.LoadGraph(books[0]); err == nil {
			return len(g.Notes), len(g.Edges)
		}
		return 0, 0
	}
	dummy := &storage.Project{Root: s.Root}
	if g, err := bible.LoadGraph(dummy); err == nil {
		return len(g.Notes), len(g.Edges)
	}
	return 0, 0
}

func (s *Series) relativePath(absBook string) (string, error) {
	rel, err := filepath.Rel(s.Root, absBook)
	if err != nil {
		return absBook, err
	}
	return filepath.ToSlash(rel), nil
}

func countChaptersWords(chs []core.Chapter) (int, int) {
	scenes := 0
	words := 0
	for _, ch := range chs {
		scenes += len(ch.Scenes)
		words += ch.WordCount
	}
	return scenes, words
}

func bookNumberOrIndex(proj *storage.Project, fallback int) int {
	if proj.Manifest.Novel != nil && proj.Manifest.Novel.BookNumber > 0 {
		return proj.Manifest.Novel.BookNumber
	}
	return fallback
}

func matchesBookFilter(proj *storage.Project, bookNum int, filter string) bool {
	f := strings.TrimSpace(filter)
	if strings.EqualFold(proj.Manifest.ID, f) || strings.EqualFold(proj.Manifest.Title, f) {
		return true
	}
	return strconv.Itoa(bookNum) == f
}

func searchOneBook(
	ctx context.Context,
	proj *storage.Project,
	emb rag.Embedder,
	query string,
	limit int,
) ([]rag.SearchHit, error) {
	db, err := index.Open(ctx, proj.Root)
	if err != nil {
		return nil, err
	}
	defer func() { _ = db.Close() }()
	if _, err := rag.IndexProject(ctx, proj, db, emb); err != nil {
		return nil, err
	}
	return rag.HybridSearch(ctx, proj, db, emb, query, rag.SearchOptions{Limit: limit})
}

func accumulateBookPresence(
	charMap map[string]*CrossBookCharacter,
	bookTitle string,
	presence []stats.CharacterPresence,
) {
	for _, cp := range presence {
		arc, exists := charMap[cp.EntityID]
		if !exists {
			arc = &CrossBookCharacter{
				EntityID:       cp.EntityID,
				Name:           cp.Name,
				MentionsByBook: make(map[string]int),
			}
			charMap[cp.EntityID] = arc
		}
		arc.BooksCount++
		arc.TotalScenes += cp.ScenesCount
		arc.TotalMentions += cp.Mentions
		arc.MentionsByBook[bookTitle] += cp.Mentions
	}
}

func buildSortedCharacterArcs(charMap map[string]*CrossBookCharacter) []CrossBookCharacter {
	arcs := make([]CrossBookCharacter, 0, len(charMap))
	for _, arc := range charMap {
		arcs = append(arcs, *arc)
	}
	slices.SortFunc(arcs, func(a, b CrossBookCharacter) int {
		if b.BooksCount != a.BooksCount {
			return b.BooksCount - a.BooksCount
		}
		return b.TotalMentions - a.TotalMentions
	})
	return arcs
}
