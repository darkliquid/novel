package rag

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/darkliquid/novel-mcp/pkg/bible"
	"github.com/darkliquid/novel-mcp/pkg/comments"
	"github.com/darkliquid/novel-mcp/pkg/core"
	"github.com/darkliquid/novel-mcp/pkg/index"
	"github.com/darkliquid/novel-mcp/pkg/linker"
	"github.com/darkliquid/novel-mcp/pkg/storage"
)

const (
	rrfK              = 60.0
	searchFanout      = 3
	minVecSim         = 0.05
	defaultLimit      = 10
	defaultTailW      = 300
	defaultRAGTopK    = 5
	prevSheetsLookbck = 2
)

// SearchOptions configures hybrid BM25 + vector + graph search.
type SearchOptions struct {
	Limit      int
	SourceType string // "" | "prose" | "note"
}

// SearchHit represents one ranked search result.
type SearchHit struct {
	ChunkID    string   `json:"chunkId"`
	SourceType string   `json:"sourceType"`
	SourceID   string   `json:"sourceId"`
	ChapterID  string   `json:"chapterId,omitempty"`
	SceneNum   int      `json:"sceneNum,omitempty"`
	ParaIdx    int      `json:"paragraphIndex"`
	Title      string   `json:"title"`
	Snippet    string   `json:"snippet"`
	Score      float64  `json:"score"`
	MatchedBy  []string `json:"matchedBy"`
}

// DraftingContext packs compact, token-budgeted context for writing or editing a scene.
type DraftingContext struct {
	Scene          core.Scene        `json:"scene"`
	ChapterTitle   string            `json:"chapterTitle"`
	Sheet          *core.SceneSheet  `json:"sheet,omitempty"`
	PreviousTail   string            `json:"previousSceneTail,omitempty"`
	PreviousSheets []core.SceneSheet `json:"previousSheets,omitempty"`
	ActiveNotes    []core.Note       `json:"activeNotes,omitempty"`
	SetupWires     []core.Edge       `json:"setupWires,omitempty"`
	OpenComments   []core.Comment    `json:"openComments,omitempty"`
	RAGPassages    []SearchHit       `json:"ragPassages,omitempty"`
}

// IndexProject incrementally indexes changed chapters and Bible notes into db.
func IndexProject(ctx context.Context, proj *storage.Project, db *index.DB, embedder Embedder) (int, error) {
	g, err := bible.LoadGraph(proj)
	if err != nil {
		return 0, err
	}
	chapters, err := proj.LoadAllChapters()
	if err != nil {
		return 0, err
	}
	existingHashes, err := db.GetFileHashes(ctx)
	if err != nil {
		return 0, err
	}

	gz := linker.NewGazetteer(g)
	now := time.Now().Unix()
	indexedCount := 0

	for _, ch := range chapters {
		ok, iErr := indexChapter(ctx, proj, db, embedder, gz, ch, existingHashes, now)
		if iErr != nil {
			return indexedCount, iErr
		}
		if ok {
			indexedCount++
		}
	}
	for _, n := range bible.ListNotes(g, "") {
		ok, iErr := indexNote(ctx, db, embedder, n, existingHashes, now)
		if iErr != nil {
			return indexedCount, iErr
		}
		if ok {
			indexedCount++
		}
	}
	return indexedCount, nil
}

func indexChapter(
	ctx context.Context,
	proj *storage.Project,
	db *index.DB,
	embedder Embedder,
	gz *linker.Gazetteer,
	ch core.Chapter,
	existingHashes map[string]string,
	now int64,
) (bool, error) {
	relPath := "chapters/" + ch.ID
	hashKey := ch.ContentHash + "|" + embedder.ModelName()
	if existingHashes[relPath] == hashKey {
		return false, nil
	}

	castByScene := buildCastByScene(proj, ch.ID)
	var rows []index.ChunkRow
	var mentions []index.MentionRow
	var texts []string

	for _, sc := range ch.Scenes {
		activeCast := castByScene[sc.SceneInChap]
		for _, p := range sc.Paragraphs {
			if strings.TrimSpace(p.PlainText) == "" {
				continue
			}
			cid := fmt.Sprintf("%s#p%d", sc.ID, p.Index)
			rows = append(rows, index.ChunkRow{
				ID:         cid,
				SourceType: "prose",
				SourceID:   ch.ID,
				ChapterID:  ch.ID,
				SceneNum:   sc.GlobalNum,
				ParaIdx:    p.Index,
				Title:      ch.Title,
				PlainText:  p.PlainText,
				WordCount:  storage.CountWords(p.PlainText),
				Model:      embedder.ModelName(),
			})
			texts = append(texts, p.PlainText)
			for _, m := range gz.ScanParagraph(p, activeCast) {
				mentions = append(mentions, index.MentionRow{
					ChunkID:   cid,
					EntityID:  m.EntityID,
					Surface:   m.Surface,
					MatchKind: string(m.MatchKind),
					ParaIdx:   p.Index,
				})
			}
		}
	}

	if err := attachEmbeddings(ctx, embedder, rows, texts); err != nil {
		return false, err
	}
	if err := db.ReplaceSourceChunks(ctx, relPath, hashKey, ch.ID, now, rows, mentions); err != nil {
		return false, err
	}
	return true, nil
}

func indexNote(
	ctx context.Context,
	db *index.DB,
	embedder Embedder,
	n core.Note,
	existingHashes map[string]string,
	now int64,
) (bool, error) {
	relPath := "notes/" + string(n.Type) + "/" + n.ID
	hashKey := n.ContentHash + "|" + embedder.ModelName()
	if existingHashes[relPath] == hashKey {
		return false, nil
	}
	fullText := strings.TrimSpace(n.Title + "\n" + n.Body)
	var rows []index.ChunkRow
	if fullText != "" {
		embs, err := embedder.EmbedBatch(ctx, []string{fullText})
		if err != nil {
			return false, err
		}
		rows = append(rows, index.ChunkRow{
			ID:         "note:" + n.ID,
			SourceType: "note",
			SourceID:   n.ID,
			Title:      n.Title,
			PlainText:  fullText,
			WordCount:  storage.CountWords(fullText),
			Embedding:  embs[0],
			Model:      embedder.ModelName(),
		})
	}
	if err := db.ReplaceSourceChunks(ctx, relPath, hashKey, n.ID, now, rows, nil); err != nil {
		return false, err
	}
	return true, nil
}

func buildCastByScene(proj *storage.Project, chapterID string) map[int][]string {
	sheets, _ := proj.LoadSceneSheets(chapterID)
	castByScene := make(map[int][]string, len(sheets))
	for _, sh := range sheets {
		cast := slices.Clone(sh.CastIDs)
		if sh.POV != "" {
			cast = append(cast, sh.POV)
		}
		castByScene[sh.SceneInChap] = cast
	}
	return castByScene
}

func attachEmbeddings(ctx context.Context, embedder Embedder, rows []index.ChunkRow, texts []string) error {
	if len(texts) == 0 {
		return nil
	}
	embs, err := embedder.EmbedBatch(ctx, texts)
	if err != nil {
		return err
	}
	for i := range rows {
		if i < len(embs) {
			rows[i].Embedding = embs[i]
		}
	}
	return nil
}

type rrfAccumulator struct {
	results    map[string]*rrfEntry
	sourceType string
}

type rrfEntry struct {
	chunk     index.ChunkRow
	score     float64
	matchedBy []string
}

func (a *rrfAccumulator) add(c index.ChunkRow, rankIdx int, source string, boost float64) {
	if a.sourceType != "" && c.SourceType != a.sourceType {
		return
	}
	entry, ok := a.results[c.ID]
	if !ok {
		entry = &rrfEntry{chunk: c}
		a.results[c.ID] = entry
	}
	entry.score += boost / (rrfK + float64(rankIdx+1))
	if !slices.Contains(entry.matchedBy, source) {
		entry.matchedBy = append(entry.matchedBy, source)
	}
}

// HybridSearch combines FTS5 BM25, cosine vector similarity, and 1-hop entity
// graph expansion using Reciprocal Rank Fusion (RRF).
func HybridSearch(
	ctx context.Context,
	proj *storage.Project,
	db *index.DB,
	embedder Embedder,
	query string,
	opts SearchOptions,
) ([]SearchHit, error) {
	if opts.Limit <= 0 {
		opts.Limit = defaultLimit
	}
	query = strings.TrimSpace(query)
	if query == "" {
		return nil, nil
	}

	acc := &rrfAccumulator{
		results:    make(map[string]*rrfEntry),
		sourceType: opts.SourceType,
	}
	fanout := opts.Limit * searchFanout

	if ftsQuery := buildFTSQuery(query); ftsQuery != "" {
		if ftsHits, err := db.SearchFTS(ctx, ftsQuery, fanout); err == nil {
			for i, h := range ftsHits {
				acc.add(h.Chunk, i, "fts5", 1.0)
			}
		}
	}

	addVectorRanks(ctx, db, embedder, query, opts.SourceType, fanout, acc)
	addGraphRanks(ctx, proj, db, query, fanout, acc)

	hits := make([]SearchHit, 0, len(acc.results))
	for _, entry := range acc.results {
		hits = append(hits, SearchHit{
			ChunkID:    entry.chunk.ID,
			SourceType: entry.chunk.SourceType,
			SourceID:   entry.chunk.SourceID,
			ChapterID:  entry.chunk.ChapterID,
			SceneNum:   entry.chunk.SceneNum,
			ParaIdx:    entry.chunk.ParaIdx,
			Title:      entry.chunk.Title,
			Snippet:    entry.chunk.PlainText,
			Score:      entry.score,
			MatchedBy:  entry.matchedBy,
		})
	}
	slices.SortFunc(hits, func(a, b SearchHit) int {
		if b.Score > a.Score {
			return 1
		}
		if b.Score < a.Score {
			return -1
		}
		return strings.Compare(a.ChunkID, b.ChunkID)
	})
	if len(hits) > opts.Limit {
		hits = hits[:opts.Limit]
	}
	return hits, nil
}

func addVectorRanks(
	ctx context.Context,
	db *index.DB,
	embedder Embedder,
	query, sourceType string,
	fanout int,
	acc *rrfAccumulator,
) {
	qVecs, err := embedder.EmbedBatch(ctx, []string{query})
	if err != nil || len(qVecs) != 1 || len(qVecs[0]) == 0 {
		return
	}
	allChunks, err := db.LoadAllEmbeddings(ctx, embedder.ModelName())
	if err != nil {
		return
	}
	type scored struct {
		c   index.ChunkRow
		sim float64
	}
	var vecList []scored
	for _, c := range allChunks {
		if sourceType != "" && c.SourceType != sourceType {
			continue
		}
		if sim := CosineSimilarity(qVecs[0], c.Embedding); sim > minVecSim {
			vecList = append(vecList, scored{c: c, sim: sim})
		}
	}
	slices.SortFunc(vecList, func(a, b scored) int {
		if b.sim > a.sim {
			return 1
		}
		if b.sim < a.sim {
			return -1
		}
		return 0
	})
	for i, v := range vecList {
		if i >= fanout {
			break
		}
		acc.add(v.c, i, "vector", 1.0)
	}
}

func addGraphRanks(
	ctx context.Context,
	proj *storage.Project,
	db *index.DB,
	query string,
	fanout int,
	acc *rrfAccumulator,
) {
	g, err := bible.LoadGraph(proj)
	if err != nil {
		return
	}
	gz := linker.NewGazetteer(g)
	mentions := gz.ScanParagraph(core.Paragraph{PlainText: query}, nil)
	entitySet := make(map[string]bool)
	for _, m := range mentions {
		entitySet[m.EntityID] = true
		for _, e := range g.Edges {
			if e.From == m.EntityID {
				entitySet[e.To] = true
			} else if e.To == m.EntityID {
				entitySet[e.From] = true
			}
		}
	}
	if len(entitySet) == 0 {
		return
	}
	ids := make([]string, 0, len(entitySet))
	for id := range entitySet {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	gChunks, err := db.ChunksByEntity(ctx, ids, fanout)
	if err != nil {
		return
	}
	for i, c := range gChunks {
		acc.add(c, i, "graph", 0.85) //nolint:mnd // graph expansion RRF weight
	}
}

// BuildDraftingContext assembles a single token-budgeted drafting packet for
// sceneRef (global number, chapter.scene, ID, or title).
func BuildDraftingContext(
	ctx context.Context,
	proj *storage.Project,
	db *index.DB,
	embedder Embedder,
	sceneRef string,
	tailWords int,
	ragTopK int,
) (DraftingContext, error) {
	if tailWords <= 0 {
		tailWords = defaultTailW
	}
	if ragTopK <= 0 {
		ragTopK = defaultRAGTopK
	}
	ch, sc, err := proj.ResolveScene(sceneRef)
	if err != nil {
		return DraftingContext{}, err
	}

	out := DraftingContext{Scene: sc, ChapterTitle: ch.Title}
	populatePriorSceneContext(proj, sc.GlobalNum, tailWords, &out)
	populateBibleContext(proj, sc, &out)
	populateOpenComments(proj, ch.ID, sc, &out)
	populateRAGPassages(ctx, proj, db, embedder, sc, ragTopK, &out)
	return out, nil
}

func populatePriorSceneContext(proj *storage.Project, targetGlobal, tailWords int, out *DraftingContext) {
	allChapters, err := proj.LoadAllChapters()
	if err != nil {
		return
	}
	type flatScene struct {
		sc    core.Scene
		sheet *core.SceneSheet
	}
	var flat []flatScene
	targetIdx := -1
	for _, c := range allChapters {
		sheets, _ := proj.LoadSceneSheets(c.ID)
		sheetMap := make(map[int]core.SceneSheet, len(sheets))
		for _, sh := range sheets {
			sheetMap[sh.SceneInChap] = sh
		}
		for _, s := range c.Scenes {
			var shPtr *core.SceneSheet
			if sh, ok := sheetMap[s.SceneInChap]; ok {
				cp := sh
				shPtr = &cp
			}
			if s.GlobalNum == targetGlobal {
				targetIdx = len(flat)
				out.Sheet = shPtr
			}
			flat = append(flat, flatScene{sc: s, sheet: shPtr})
		}
	}
	if targetIdx <= 0 {
		return
	}
	out.PreviousTail = trailingWords(flat[targetIdx-1].sc.PlainText, tailWords)
	for idx := max(0, targetIdx-prevSheetsLookbck); idx < targetIdx; idx++ {
		if flat[idx].sheet != nil {
			out.PreviousSheets = append(out.PreviousSheets, *flat[idx].sheet)
		}
	}
}

func populateBibleContext(proj *storage.Project, sc core.Scene, out *DraftingContext) {
	g, err := bible.LoadGraph(proj)
	if err != nil {
		return
	}
	activeIDs := map[string]bool{}
	if out.Sheet != nil {
		markSheetEntities(g, out.Sheet, activeIDs)
	}
	gz := linker.NewGazetteer(g)
	blob := sc.PlainText
	if out.Sheet != nil {
		blob += "\n" + out.Sheet.Synopsis + "\n" + out.Sheet.Goal + "\n" + out.Sheet.Conflict
	}
	for _, m := range gz.ScanParagraph(core.Paragraph{PlainText: blob}, nil) {
		activeIDs[m.EntityID] = true
	}
	for _, n := range bible.ListNotes(g, "") {
		if activeIDs[n.ID] || n.InjectInContext ||
			(n.Type == core.NoteTypeRule && strings.EqualFold(n.Title, "Voice Profile")) {
			out.ActiveNotes = append(out.ActiveNotes, n)
		}
	}
	for _, e := range g.Edges {
		if e.Category == core.EdgeSetupPayoff && (e.From == sc.ID || e.To == sc.ID || e.SetupSceneID == sc.ID) {
			out.SetupWires = append(out.SetupWires, e)
		}
	}
}

func markSheetEntities(g *bible.Graph, sh *core.SceneSheet, activeIDs map[string]bool) {
	for _, ref := range append([]string{sh.POV, sh.LocationID}, sh.CastIDs...) {
		if ref == "" {
			continue
		}
		if n, ok := bible.ResolveNote(g, ref); ok {
			activeIDs[n.ID] = true
		}
	}
}

func populateOpenComments(proj *storage.Project, chID string, sc core.Scene, out *DraftingContext) {
	allComments, err := comments.LoadComments(proj)
	if err != nil {
		return
	}
	for _, c := range allComments {
		if c.Status == core.CommentOpen && (c.TargetID == chID || c.TargetID == sc.ID || c.SceneNum == sc.GlobalNum) {
			out.OpenComments = append(out.OpenComments, c)
		}
	}
}

func populateRAGPassages(
	ctx context.Context,
	proj *storage.Project,
	db *index.DB,
	embedder Embedder,
	sc core.Scene,
	ragTopK int,
	out *DraftingContext,
) {
	if db == nil || embedder == nil {
		return
	}
	ragQuery := sc.Title + " " + sc.PlainText
	if out.Sheet != nil {
		ragQuery = out.Sheet.Synopsis + " " + out.Sheet.Goal + " " + out.Sheet.Conflict
	}
	if strings.TrimSpace(ragQuery) == "" {
		return
	}
	hits, _ := HybridSearch(ctx, proj, db, embedder, ragQuery, SearchOptions{Limit: ragTopK})
	out.RAGPassages = hits
}

func buildFTSQuery(q string) string {
	tokens := strings.FieldsFunc(q, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
	if len(tokens) == 0 {
		return ""
	}
	quoted := make([]string, len(tokens))
	for i, tok := range tokens {
		quoted[i] = `"` + tok + `"`
	}
	return strings.Join(quoted, " OR ")
}

func trailingWords(text string, maxWords int) string {
	words := strings.Fields(text)
	if len(words) <= maxWords {
		return strings.Join(words, " ")
	}
	return strings.Join(words[len(words)-maxWords:], " ")
}
