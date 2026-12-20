package studiocore

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/darkliquid/novel/pkg/assets"
	"github.com/darkliquid/novel/pkg/attribution"
	"github.com/darkliquid/novel/pkg/bible"
	"github.com/darkliquid/novel/pkg/comments"
	"github.com/darkliquid/novel/pkg/core"
	"github.com/darkliquid/novel/pkg/linker"
	"github.com/darkliquid/novel/pkg/lint"
	"github.com/darkliquid/novel/pkg/outline"
	"github.com/darkliquid/novel/pkg/snapshot"
	"github.com/darkliquid/novel/pkg/stats"
	"github.com/darkliquid/novel/pkg/storage"
)

// KindSyncConflict is the comment kind used for multi-author sync conflicts.
const KindSyncConflict = "sync_conflict"

const (
	kindSyncConflict = KindSyncConflict
	searchKindNote   = "note"
	maxSnippetRunes  = 96
	actTwoNum        = 2
	actCountDefault  = 3
	actSplitDivisor  = 4
	actTwoNumerator  = 3
)

// SceneViewData bundles clean prose, Story Bible mentions, 2D attribution, comments,
// and optional lint diagnostics for a single scene.
type SceneViewData struct {
	ChapterID        string
	ChapterNum       int
	ChapterTitle     string
	ChapterEpigraph  *core.ChapterEpigraph
	TotalChapters    int
	ScenesInChap     int
	ChapterWords     int
	ChapWordsBefore  int
	NovelWordsBefore int
	ActNum           int
	ActTotal         int
	ActName          string
	ActSceneIdx      int
	ActSceneTotal    int
	Scene            core.Scene
	Sheet            core.SceneSheet
	BeatID           string
	MentionsByPara   map[int][]linker.Mention
	AttrSummary      attribution.UnitSummary
	AttrSentences    []attribution.SentenceResult
	Comments         []core.Comment
	LintIssues       []core.Comment
	LintReport       *lint.NativeReport
}

// SearchItem represents a local manuscript or Story Bible hit in the Search view.
type SearchItem struct {
	Kind     string
	ID       string
	Title    string
	Snippet  string
	SceneIdx int
	ParaIdx  int
	NoteIdx  int
}

// DataSnapshot holds an immutable point-in-time read model of the project for rendering.
type DataSnapshot struct {
	Project             *storage.Project
	Scenes              []SceneViewData
	FrontMatter         []core.MatterSection
	BackMatter          []core.MatterSection
	Matter              []core.MatterSection
	MatterWords         int
	Graph               *bible.Graph
	Notes               []core.Note
	NoteBacklinks       map[string][]string
	NoteEdges           map[string][]core.Edge
	AssetsByTarget      map[string][]core.AssetMeta
	AssetPaths          map[string]string
	Outline             *outline.Outline
	Stats               *stats.ProjectStatsReport
	Attribution         *attribution.ProjectReport
	Snapshots           []snapshot.Info
	SnapshotComparisons map[string]*stats.SnapshotComparisonReport
	SnapshotsLoaded     bool
	ReviewTags          map[string]int
	TotalWords          int
	ChapterCount        int
	OpenSyncConflicts   int
	ModSignature        string
	DiskStamp           string
}

// BuildDataSnapshot loads manuscript scenes, Bible graph, comments, sentence attribution, and outline.
// Full-book stats and project attribution reports are computed lazily via EnsureStats.
func BuildDataSnapshot(proj *storage.Project, includeLint bool) (*DataSnapshot, error) {
	if proj == nil {
		return nil, errors.New("studio: nil project")
	}
	chapters, err := proj.LoadAllChapters()
	if err != nil {
		return nil, err
	}
	frontMatter, backMatter, _ := proj.LoadAllMatter()
	allMatter := make([]core.MatterSection, 0, len(frontMatter)+len(backMatter))
	allMatter = append(allMatter, frontMatter...)
	allMatter = append(allMatter, backMatter...)
	matterWords := 0
	for _, sec := range allMatter {
		matterWords += sec.WordCount
	}
	g, err := bible.LoadGraph(proj)
	if err != nil {
		g = &bible.Graph{Notes: map[string]core.Note{}}
	}
	allComments, _ := comments.LoadComments(proj)
	allLintComments := loadLintSidecarComments(proj.Root)
	allAssets, _ := assets.ListAssets(proj, "")
	attrIdx, _ := attribution.LoadIndex(proj)
	defAuthor := attribution.ResolveAuthor(proj, "")

	var gz *linker.Gazetteer
	if g != nil && len(g.Notes) > 0 {
		gz = linker.NewGazetteer(g)
	}

	notes := bible.ListNotes(g, "")
	assetsByTarget, assetPaths := indexProjectAssets(proj, notes, allAssets)
	outPtr, beatByScene := loadActiveOutline(proj)
	snap := &DataSnapshot{
		Project:        proj,
		FrontMatter:    frontMatter,
		BackMatter:     backMatter,
		Matter:         allMatter,
		MatterWords:    matterWords,
		Graph:          g,
		Notes:          notes,
		NoteBacklinks:  make(map[string][]string),
		NoteEdges:      indexNoteEdges(g),
		AssetsByTarget: assetsByTarget,
		AssetPaths:     assetPaths,
		ReviewTags:     make(map[string]int),
		Outline:        outPtr,
		ModSignature:   chaptersSignature(chapters, allMatter, allComments, g, allAssets),
		DiskStamp:      ComputeDiskStampForProject(proj),
	}

	for _, c := range allComments {
		if c.Status == core.CommentOpen {
			if c.Kind == kindSyncConflict {
				snap.OpenSyncConflicts++
			}
			if tag, ok := comments.CommentReviewTag(c); ok {
				snap.ReviewTags[string(tag)]++
			}
		}
	}

	populateScenes(snap, chapters, gz, attrIdx, defAuthor, allComments, allLintComments, beatByScene, includeLint)
	return snap, nil
}

// AssetsForTarget returns linked visual/media assets for a Story Bible note or scene target ID.
func (s *DataSnapshot) AssetsForTarget(targetID string) []core.AssetMeta {
	if s == nil || targetID == "" {
		return nil
	}
	return s.AssetsByTarget[targetID]
}

// AssetPath returns the resolved on-disk path for an asset ID, if present.
func (s *DataSnapshot) AssetPath(assetID string) (string, bool) {
	if s == nil || assetID == "" {
		return "", false
	}
	p, ok := s.AssetPaths[assetID]
	if !ok || p == "" {
		return "", false
	}
	return p, true
}

// EnsureStats computes project-wide readability, stylometrics, and 2D attribution lazily on demand.
func (s *DataSnapshot) EnsureStats() {
	if s == nil || s.Project == nil {
		return
	}
	if s.Stats == nil {
		if stRep, err := stats.ComputeProjectStats(s.Project); err == nil {
			s.Stats = &stRep
		}
	}
	if s.Attribution == nil {
		if aRep, err := attribution.AnalyzeProject(s.Project); err == nil {
			s.Attribution = &aRep
		}
	}
	if !s.SnapshotsLoaded {
		s.SnapshotsLoaded = true
		if list, err := snapshot.ListSnapshots(s.Project); err == nil {
			s.Snapshots = list
		}
	}
}

// EnsureSnapshotComparison lazily computes and caches a chapter-level diff between a snapshot and working state.
func (s *DataSnapshot) EnsureSnapshotComparison(fromRef string) *stats.SnapshotComparisonReport {
	if s == nil || s.Project == nil || strings.TrimSpace(fromRef) == "" {
		return nil
	}
	if s.SnapshotComparisons == nil {
		s.SnapshotComparisons = make(map[string]*stats.SnapshotComparisonReport)
	}
	if rep, ok := s.SnapshotComparisons[fromRef]; ok {
		return rep
	}
	rep, err := stats.CompareVersions(s.Project, fromRef, "working", stats.GranularityChapter)
	if err != nil {
		s.SnapshotComparisons[fromRef] = nil
		return nil
	}
	s.SnapshotComparisons[fromRef] = &rep
	return &rep
}

// ComputeDiskStamp builds a lightweight metadata fingerprint from file counts, sizes, and mtimes
// across project content directories so the TUI tick avoids reading files unless disk state changed.
func ComputeDiskStamp(projectRoot string) string {
	var sb strings.Builder
	if info, err := os.Stat(filepath.Join(projectRoot, "book.json")); err == nil {
		fmt.Fprintf(&sb, "b:%d:%d;", info.Size(), info.ModTime().UnixNano())
	}
	if info, err := os.Stat(filepath.Join(projectRoot, "darlings.json")); err == nil {
		fmt.Fprintf(&sb, "d:%d:%d;", info.Size(), info.ModTime().UnixNano())
	}
	if info, err := os.Stat(filepath.Join(projectRoot, lint.SidecarRelPath)); err == nil {
		fmt.Fprintf(&sb, "l:%d:%d;", info.Size(), info.ModTime().UnixNano())
	}
	dirs := []struct {
		rel     string
		descend bool
	}{
		{rel: "chapters", descend: false},
		{rel: "matter", descend: false},
		{rel: "notes", descend: true},
		{rel: "comments", descend: false},
		{rel: "attribution", descend: false},
		{rel: "scenes", descend: false},
		{rel: "outlines", descend: false},
		{rel: "assets", descend: false},
		{rel: "snapshots", descend: true},
		{rel: filepath.Join(".novel", "versions"), descend: true},
	}
	for _, sub := range dirs {
		var count int
		var maxMod int64
		var totalSize int64
		accumDirStamp(filepath.Join(projectRoot, sub.rel), &count, &maxMod, &totalSize, sub.descend)
		fmt.Fprintf(&sb, "%s=%d:%d:%d;", sub.rel, count, totalSize, maxMod)
	}
	return sb.String()
}

// ComputeDiskStampForProject computes ComputeDiskStamp for the book root plus shared series
// World Bible assets/ and notes/ directories when linked to a parent series.
func ComputeDiskStampForProject(proj *storage.Project) string {
	if proj == nil {
		return ""
	}
	base := ComputeDiskStamp(proj.Root)
	bibleRoot := proj.BibleRoot()
	if bibleRoot == "" || bibleRoot == proj.Root {
		return base
	}
	var sb strings.Builder
	sb.WriteString(base)
	for _, sub := range []struct {
		rel     string
		descend bool
	}{
		{rel: "assets", descend: false},
		{rel: "notes", descend: true},
	} {
		var count int
		var maxMod int64
		var totalSize int64
		accumDirStamp(filepath.Join(bibleRoot, sub.rel), &count, &maxMod, &totalSize, sub.descend)
		fmt.Fprintf(&sb, "series:%s=%d:%d:%d;", sub.rel, count, totalSize, maxMod)
	}
	return sb.String()
}

func accumDirStamp(dir string, count *int, maxMod, totalSize *int64, descend bool) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, ent := range entries {
		if ent.IsDir() {
			if descend {
				accumDirStamp(filepath.Join(dir, ent.Name()), count, maxMod, totalSize, false)
			}
			continue
		}
		info, iErr := ent.Info()
		if iErr != nil {
			continue
		}
		*count++
		*totalSize += info.Size()
		if m := info.ModTime().UnixNano(); m > *maxMod {
			*maxMod = m
		}
	}
}

func loadActiveOutline(proj *storage.Project) (*outline.Outline, map[string]string) {
	beatByScene := make(map[string]string)
	ids, err := outline.ListOutlines(proj)
	if err != nil || len(ids) == 0 {
		return nil, beatByScene
	}
	target := ids[0]
	if proj.Manifest.Novel != nil && proj.Manifest.Novel.ActiveOutline != "" &&
		slices.Contains(ids, proj.Manifest.Novel.ActiveOutline) {
		target = proj.Manifest.Novel.ActiveOutline
	}
	out, err := outline.LoadOutline(proj, target)
	if err != nil {
		return nil, beatByScene
	}
	for _, a := range out.Assignments {
		for _, sid := range a.SceneIDs {
			beatByScene[sid] = a.BeatID
		}
	}
	return &out, beatByScene
}

func indexProjectAssets(
	proj *storage.Project,
	notes []core.Note,
	allAssets []core.AssetMeta,
) (map[string][]core.AssetMeta, map[string]string) {
	byTarget := make(map[string][]core.AssetMeta)
	paths := make(map[string]string, len(allAssets))
	byID := make(map[string]core.AssetMeta, len(allAssets))
	seenByTarget := make(map[string]map[string]bool)

	addToTarget := func(targetID string, meta core.AssetMeta) {
		if targetID == "" {
			return
		}
		if seenByTarget[targetID] == nil {
			seenByTarget[targetID] = make(map[string]bool)
		}
		if seenByTarget[targetID][meta.ID] {
			return
		}
		seenByTarget[targetID][meta.ID] = true
		byTarget[targetID] = append(byTarget[targetID], meta)
	}

	for _, meta := range allAssets {
		byID[meta.ID] = meta
		if resolved, ok := assets.ResolveAssetPath(proj, meta); ok {
			paths[meta.ID] = resolved
		}
		addToTarget(meta.TargetID, meta)
	}
	for _, note := range notes {
		for _, assetID := range note.Assets {
			if meta, ok := byID[assetID]; ok {
				addToTarget(note.ID, meta)
			}
		}
	}
	return byTarget, paths
}

func indexNoteEdges(g *bible.Graph) map[string][]core.Edge {
	out := make(map[string][]core.Edge)
	if g == nil {
		return out
	}
	for _, e := range g.Edges {
		out[e.From] = append(out[e.From], e)
		if e.To != e.From {
			out[e.To] = append(out[e.To], e)
		}
	}
	return out
}

func populateScenes(
	snap *DataSnapshot,
	chapters []core.Chapter,
	gz *linker.Gazetteer,
	attrIdx *attribution.Index,
	defAuthor string,
	allComments []core.Comment,
	allLintComments []core.Comment,
	beatByScene map[string]string,
	includeLint bool,
) {
	backlinkSeen := make(map[string]map[string]bool)
	for _, ch := range chapters {
		sheets, _ := snap.Project.LoadSceneSheets(ch.ID)
		sheetMap := make(map[int]core.SceneSheet, len(sheets))
		for _, sh := range sheets {
			sheetMap[sh.SceneInChap] = sh
		}
		for _, sc := range ch.Scenes {
			sh := sheetMap[sc.SceneInChap]
			mentions := scanSceneMentions(gz, sc, sh, backlinkSeen, snap.NoteBacklinks)
			var attrSum attribution.UnitSummary
			var attrSents []attribution.SentenceResult
			if attrIdx != nil {
				attrSum, attrSents = attrIdx.AnalyzePlain(sc.ID, sc.Title, sc.PlainText, defAuthor)
			}
			scComments := filterSceneComments(allComments, ch.ID, sc)
			scLint := filterSceneComments(allLintComments, ch.ID, sc)
			var lintRep *lint.NativeReport
			if includeLint {
				rep := lint.AnalyzeNative(sc.PlainText, false)
				lintRep = &rep
			}
			var chEpigraph *core.ChapterEpigraph
			if ch.Epigraph != nil {
				epCopy := *ch.Epigraph
				chEpigraph = &epCopy
			}
			snap.Scenes = append(snap.Scenes, SceneViewData{
				ChapterID:       ch.ID,
				ChapterNum:      ch.Number,
				ChapterTitle:    ch.Title,
				ChapterEpigraph: chEpigraph,
				Scene:           sc,
				Sheet:           sh,
				BeatID:          beatByScene[sc.ID],
				MentionsByPara:  mentions,
				AttrSummary:     attrSum,
				AttrSentences:   attrSents,
				Comments:        scComments,
				LintIssues:      scLint,
				LintReport:      lintRep,
			})
		}
	}
	computeStructuralMetrics(snap, len(chapters))
}

func computeStructuralMetrics(snap *DataSnapshot, chapterCount int) {
	if snap == nil {
		return
	}
	totalChapters := max(chapterCount, countDistinctChapters(snap.Scenes))
	snap.ChapterCount = totalChapters

	chapScenes := make(map[int]int)
	chapWords := make(map[int]int)
	var totalWords int
	for _, sv := range snap.Scenes {
		chapScenes[sv.ChapterNum]++
		chapWords[sv.ChapterNum] += sv.Scene.WordCount
		totalWords += sv.Scene.WordCount
	}
	snap.TotalWords = totalWords

	totalScenes := len(snap.Scenes)
	actTotal := actCountDefault
	if totalScenes < actTotal {
		actTotal = max(1, totalScenes)
	}
	actCounts := make(map[int]int)
	for i := range snap.Scenes {
		actNum := sceneActNumber(i, totalScenes)
		snap.Scenes[i].ActNum = actNum
		snap.Scenes[i].ActTotal = actTotal
		snap.Scenes[i].ActName = actDisplayName(actNum)
		actCounts[actNum]++
	}

	chapWordsBefore := make(map[int]int)
	actSeen := make(map[int]int)
	var novelWordsBefore int
	for i := range snap.Scenes {
		sv := &snap.Scenes[i]
		sv.TotalChapters = totalChapters
		sv.ScenesInChap = chapScenes[sv.ChapterNum]
		sv.ChapterWords = chapWords[sv.ChapterNum]
		sv.ChapWordsBefore = chapWordsBefore[sv.ChapterNum]
		sv.NovelWordsBefore = novelWordsBefore
		chapWordsBefore[sv.ChapterNum] += sv.Scene.WordCount
		novelWordsBefore += sv.Scene.WordCount

		actSeen[sv.ActNum]++
		sv.ActSceneIdx = actSeen[sv.ActNum]
		sv.ActSceneTotal = actCounts[sv.ActNum]
	}
}

func countDistinctChapters(scenes []SceneViewData) int {
	seen := make(map[int]bool)
	for _, sv := range scenes {
		seen[sv.ChapterNum] = true
	}
	return len(seen)
}

func sceneActNumber(idx, total int) int {
	if total <= actCountDefault {
		return idx + 1
	}
	act1End := max(1, total/actSplitDivisor)
	act2End := max(act1End+1, (total*actTwoNumerator)/actSplitDivisor)
	if act2End >= total {
		act2End = total - 1
	}
	switch {
	case idx < act1End:
		return 1
	case idx < act2End:
		return actTwoNum
	default:
		return actCountDefault
	}
}

func actDisplayName(actNum int) string {
	switch actNum {
	case 1:
		return "Act I"
	case actTwoNum:
		return "Act II"
	case actCountDefault:
		return "Act III"
	default:
		return fmt.Sprintf("Act %d", actNum)
	}
}

func scanSceneMentions(
	gz *linker.Gazetteer,
	sc core.Scene,
	sh core.SceneSheet,
	seen map[string]map[string]bool,
	backlinks map[string][]string,
) map[int][]linker.Mention {
	mentions := make(map[int][]linker.Mention)
	if gz == nil {
		return mentions
	}
	label := fmt.Sprintf("Ch%d.%d (%s)", sc.ChapterNum, sc.SceneInChap, sc.ID)
	for _, p := range sc.Paragraphs {
		ms := gz.ScanParagraph(p, sh.CastIDs)
		if len(ms) > 0 {
			mentions[p.Index] = ms
		}
		for _, m := range ms {
			if seen[m.EntityID] == nil {
				seen[m.EntityID] = make(map[string]bool)
			}
			if !seen[m.EntityID][sc.ID] {
				seen[m.EntityID][sc.ID] = true
				backlinks[m.EntityID] = append(backlinks[m.EntityID], label)
			}
		}
	}
	return mentions
}

func filterSceneComments(all []core.Comment, chID string, sc core.Scene) []core.Comment {
	var out []core.Comment
	for _, c := range all {
		if c.Status != core.CommentOpen && c.Status != core.CommentInProgress {
			continue
		}
		matchScene := c.TargetID == sc.ID || (c.SceneNum > 0 && c.SceneNum == sc.GlobalNum)
		matchChapter := c.TargetID == chID && (c.Scope == core.ScopeChapter || c.Kind == kindSyncConflict)
		if matchScene || matchChapter {
			out = append(out, c)
		}
	}
	return out
}

func chaptersSignature(
	chapters []core.Chapter,
	matter []core.MatterSection,
	cmts []core.Comment,
	g *bible.Graph,
	allAssets []core.AssetMeta,
) string {
	var sb strings.Builder
	for _, ch := range chapters {
		sb.WriteString(ch.ID)
		sb.WriteByte(':')
		sb.WriteString(ch.ContentHash)
		if ch.Epigraph != nil {
			sb.WriteByte('|')
			sb.WriteString(ch.Epigraph.Text)
			sb.WriteByte('|')
			sb.WriteString(ch.Epigraph.Attribution)
		}
		sb.WriteByte(';')
	}
	fmt.Fprintf(&sb, "m=%d:", len(matter))
	for _, sec := range matter {
		fmt.Fprintf(
			&sb,
			"%s|%s|%s|%s|%s|%t|%s,",
			sec.ID, sec.Placement, sec.Kind, sec.Title, sec.Attribution, sec.IncludeInTOC, sec.ContentHash,
		)
	}
	sb.WriteByte(';')
	fmt.Fprintf(&sb, "c=%d;", len(cmts))
	if g != nil {
		fmt.Fprintf(&sb, "n=%d;e=%d;", len(g.Notes), len(g.Edges))
	}
	fmt.Fprintf(&sb, "a=%d:", len(allAssets))
	for _, a := range allAssets {
		sb.WriteString(a.ID)
		sb.WriteByte('|')
		sb.WriteString(a.TargetID)
		sb.WriteByte('|')
		sb.WriteString(a.FileName)
		sb.WriteByte(',')
	}
	return sb.String()
}

// EnsureLint populates LintReport for sceneIdx on demand when the Lint layer is enabled.
func (s *DataSnapshot) EnsureLint(sceneIdx int) {
	if s == nil || sceneIdx < 0 || sceneIdx >= len(s.Scenes) {
		return
	}
	if s.Scenes[sceneIdx].LintReport == nil {
		rep := lint.AnalyzeNative(s.Scenes[sceneIdx].Scene.PlainText, false)
		s.Scenes[sceneIdx].LintReport = &rep
	}
}

// FindSceneIndex locates a scene index matching ID, global number string, chapter.scene, or title.
func (s *DataSnapshot) FindSceneIndex(ref string) int {
	if s == nil {
		return -1
	}
	q := strings.TrimSpace(ref)
	if q == "" {
		return -1
	}
	for i, sv := range s.Scenes {
		dotRef := fmt.Sprintf("%d.%d", sv.ChapterNum, sv.Scene.SceneInChap)
		if sv.Scene.ID == q || strconv.Itoa(sv.Scene.GlobalNum) == q ||
			dotRef == q || (sv.Scene.Title != "" && strings.EqualFold(sv.Scene.Title, q)) {
			return i
		}
	}
	return -1
}

// FindChapterFirstScene locates the first scene index belonging to chapterID.
func (s *DataSnapshot) FindChapterFirstScene(chapterID string) int {
	if s == nil || strings.TrimSpace(chapterID) == "" {
		return -1
	}
	for i, sv := range s.Scenes {
		if sv.ChapterID == chapterID {
			return i
		}
	}
	return -1
}

// FindChapterNumFirstScene locates the first scene index for a 1-based chapter number.
func (s *DataSnapshot) FindChapterNumFirstScene(chapterNum int) int {
	if s == nil || chapterNum <= 0 {
		return -1
	}
	for i, sv := range s.Scenes {
		if sv.ChapterNum == chapterNum {
			return i
		}
	}
	return -1
}

// FindSceneByChapterAndScene locates a scene index matching chapterNum and sceneInChap.
func (s *DataSnapshot) FindSceneByChapterAndScene(chapterNum, sceneNum int) int {
	if s == nil || chapterNum <= 0 || sceneNum <= 0 {
		return -1
	}
	for i, sv := range s.Scenes {
		if sv.ChapterNum == chapterNum && sv.Scene.SceneInChap == sceneNum {
			return i
		}
	}
	return -1
}

// FindActFirstScene locates the first scene index belonging to actNum.
func (s *DataSnapshot) FindActFirstScene(actNum int) int {
	if s == nil || actNum <= 0 {
		return -1
	}
	for i, sv := range s.Scenes {
		if sv.ActNum == actNum {
			return i
		}
	}
	return -1
}

// FindMatterIndex locates a front- or back-matter section index matching id.
func (s *DataSnapshot) FindMatterIndex(id string) int {
	if s == nil || strings.TrimSpace(id) == "" {
		return -1
	}
	for i, sec := range s.Matter {
		if sec.ID == id {
			return i
		}
	}
	return -1
}

// FindNoteIndex resolves a Story Bible note index by ID, title, or alias.
func (s *DataSnapshot) FindNoteIndex(ref string) int {
	if s == nil || strings.TrimSpace(ref) == "" {
		return -1
	}
	if s.Graph != nil {
		if n, ok := bible.ResolveNote(s.Graph, ref); ok {
			for i := range s.Notes {
				if s.Notes[i].ID == n.ID {
					return i
				}
			}
		}
	}
	for i, n := range s.Notes {
		if n.ID == ref || strings.EqualFold(n.Title, ref) {
			return i
		}
	}
	return -1
}

// LinkedEntity describes a Story Bible neighbor connected via graph edges or shared scene co-mentions.
type LinkedEntity struct {
	NoteID    string
	Title     string
	Type      core.NoteType
	Direction string
	Category  core.EdgeCategory
	Label     string
}

// EntitiesInScene collects all distinct Story Bible entities detected within the indexed scene.
func (s *DataSnapshot) EntitiesInScene(sceneIdx int) []core.Note {
	if s == nil || sceneIdx < 0 || sceneIdx >= len(s.Scenes) || s.Graph == nil {
		return nil
	}
	sv := s.Scenes[sceneIdx]
	seen := make(map[string]bool)
	var out []core.Note
	for _, mentions := range sv.MentionsByPara {
		for _, m := range mentions {
			if seen[m.EntityID] {
				continue
			}
			if n, ok := s.Graph.Notes[m.EntityID]; ok {
				seen[m.EntityID] = true
				out = append(out, n)
			}
		}
	}
	return out
}

// EntitiesInParagraph returns unique Story Bible notes mentioned in a given scene & paragraph.
func (s *DataSnapshot) EntitiesInParagraph(sceneIdx, paraIdx int) []core.Note {
	if s == nil || sceneIdx < 0 || sceneIdx >= len(s.Scenes) || s.Graph == nil {
		return nil
	}
	mentions := s.Scenes[sceneIdx].MentionsByPara[paraIdx]
	if len(mentions) == 0 {
		return nil
	}
	seen := make(map[string]bool, len(mentions))
	var out []core.Note
	for _, m := range mentions {
		if seen[m.EntityID] {
			continue
		}
		if n, ok := s.Graph.Notes[m.EntityID]; ok {
			seen[m.EntityID] = true
			out = append(out, n)
		}
	}
	return out
}

// LinkedEntitiesForNote returns graph neighbors (explicit edges plus co-mentioned entities) for noteID.
func (s *DataSnapshot) LinkedEntitiesForNote(noteID string) []LinkedEntity {
	if s == nil || noteID == "" {
		return nil
	}
	var out []LinkedEntity
	seenNote := map[string]bool{noteID: true}
	for _, e := range s.NoteEdges[noteID] {
		neighborID := e.To
		dir := "→"
		if e.From != noteID {
			neighborID = e.From
			dir = "←"
		}
		if neighborID == "" || neighborID == noteID {
			continue
		}
		title, typ := s.resolveNeighborMeta(neighborID)
		seenNote[neighborID] = true
		out = append(out, LinkedEntity{
			NoteID:    neighborID,
			Title:     title,
			Type:      typ,
			Direction: dir,
			Category:  e.Category,
			Label:     nonEmptyEdgeLabel(e.Label, e.Category),
		})
	}
	return s.appendCoMentionedEntities(out, noteID, seenNote)
}

func (s *DataSnapshot) resolveNeighborMeta(id string) (string, core.NoteType) {
	if s.Graph != nil {
		if n, ok := s.Graph.Notes[id]; ok {
			return n.Title, n.Type
		}
	}
	return id, ""
}

func nonEmptyEdgeLabel(label string, cat core.EdgeCategory) string {
	if strings.TrimSpace(label) != "" {
		return label
	}
	return string(cat)
}

func (s *DataSnapshot) appendCoMentionedEntities(
	out []LinkedEntity,
	noteID string,
	seen map[string]bool,
) []LinkedEntity {
	const coMentionCategory = core.EdgeCategory("co-mention")
	for _, sv := range s.Scenes {
		idsInScene := sceneEntitySet(sv)
		if !idsInScene[noteID] {
			continue
		}
		sceneRef := fmt.Sprintf("Sc %d.%d", sv.ChapterNum, sv.Scene.SceneInChap)
		for otherID := range idsInScene {
			if seen[otherID] {
				continue
			}
			title, typ := s.resolveNeighborMeta(otherID)
			seen[otherID] = true
			out = append(out, LinkedEntity{
				NoteID:    otherID,
				Title:     title,
				Type:      typ,
				Direction: "↔",
				Category:  coMentionCategory,
				Label:     sceneRef,
			})
		}
	}
	return out
}

func sceneEntitySet(sv SceneViewData) map[string]bool {
	set := make(map[string]bool)
	for _, id := range sv.Sheet.CastIDs {
		if id != "" {
			set[id] = true
		}
	}
	if sv.Sheet.LocationID != "" {
		set[sv.Sheet.LocationID] = true
	}
	for _, ms := range sv.MentionsByPara {
		for _, m := range ms {
			if m.EntityID != "" {
				set[m.EntityID] = true
			}
		}
	}
	return set
}

// ArchetypeFieldSpec defines one structured form field in the Story Bible UI.
type ArchetypeFieldSpec struct {
	Key         string
	Label       string
	Hint        string
	Description string
	Placeholder string
}

// ArchetypeFormFields returns structured Story Bible form fields for the given entity archetype.
func ArchetypeFormFields(nt core.NoteType) []ArchetypeFieldSpec {
	switch nt {
	case core.NoteTypeCharacter:
		return characterArchetypeFields()
	case core.NoteTypeLocation:
		return locationArchetypeFields()
	case core.NoteTypeFaction:
		return factionArchetypeFields()
	case core.NoteTypeObject:
		return objectArchetypeFields()
	case core.NoteTypeEvent, core.NoteTypeRule, core.NoteTypeSecret,
		core.NoteTypePlot, core.NoteTypeTheme, core.NoteTypeIdea, core.NoteTypeQuestion:
		return defaultArchetypeFields()
	}
	return defaultArchetypeFields()
}

func characterArchetypeFields() []ArchetypeFieldSpec {
	return []ArchetypeFieldSpec{
		{
			Key:         "role",
			Label:       "Role",
			Hint:        "protagonist, foil…",
			Description: "Narrative function and cast tier in the story",
			Placeholder: "e.g. Protagonist, antagonist, mentor, foil, confidant",
		},
		{
			Key:         "occupation",
			Label:       "Occupation",
			Hint:        "trade, rank, post…",
			Description: "Vocation, social station, title, or day-to-day role",
			Placeholder: "e.g. Master Horologist, municipal inspector, apprentice",
		},
		{
			Key:         "appearance",
			Label:       "Appearance",
			Hint:        "build, attire, look…",
			Description: "Defining physical traits, silhouette, clothing, and visual tells",
			Placeholder: "e.g. Oil-stained apron, brass monocle, burn scar on wrist",
		},
		{
			Key:         "voice",
			Label:       "Voice",
			Hint:        "cadence, diction…",
			Description: "Speech rhythm, vocabulary, verbal tics, and dialogue register",
			Placeholder: "e.g. Clipped northern cadence, dry humor, clockwork metaphors",
		},
		{
			Key:         "goal",
			Label:       "Goal",
			Hint:        "core motivation…",
			Description: "Driving outer objective or inner need across the novel",
			Placeholder: "e.g. Restore the Ash Clock before the solstice tribunal",
		},
		{
			Key:         "secret",
			Label:       "Secret",
			Hint:        "hidden truth/flaw…",
			Description: "Concealed history, private agenda, or vulnerability",
			Placeholder: "e.g. Forged the guild's missing ledger to protect Julian",
		},
	}
}

func locationArchetypeFields() []ArchetypeFieldSpec {
	return []ArchetypeFieldSpec{
		{
			Key:         "region",
			Label:       "Region",
			Hint:        "district, realm…",
			Description: "Parent city, district, territory, or world zone",
			Placeholder: "e.g. Lower Foundry Ward, West Silby marshes, Outer Ring",
		},
		{
			Key:         "atmosphere",
			Label:       "Atmosphere",
			Hint:        "sights, sounds, mood…",
			Description: "Sensory palette—lighting, soundscape, smell, weather, and mood",
			Placeholder: "e.g. Coal smoke, hissing steam pipes, damp echoing flagstones",
		},
		{
			Key:         "features",
			Label:       "Features",
			Hint:        "landmarks, layout…",
			Description: "Key architectural details, props, and landmarks for staging scenes",
			Placeholder: "e.g. Rusted iron footbridge, platform 9 clocktower, sluice",
		},
		{
			Key:         "access",
			Label:       "Access",
			Hint:        "routes, locks, rules…",
			Description: "Who controls entry, arrival routes, and security constraints",
			Placeholder: "e.g. Guild brass keycard after curfew; flooded service tunnel",
		},
	}
}

func factionArchetypeFields() []ArchetypeFieldSpec {
	return []ArchetypeFieldSpec{
		{
			Key:         "agenda",
			Label:       "Agenda",
			Hint:        "public & true aims…",
			Description: "What the organization seeks to control, protect, or overturn",
			Placeholder: "e.g. Monopolize clockwork trade and suppress unlicensed mages",
		},
		{
			Key:         "leadership",
			Label:       "Leadership",
			Hint:        "ruling figures…",
			Description: "Key decision-makers, command hierarchy, and internal politics",
			Placeholder: "e.g. High Council of Seven led by Magistrate Thorne",
		},
		{
			Key:         "hq",
			Label:       "HQ",
			Hint:        "seat of power, base…",
			Description: "Primary headquarters, meeting grounds, or sphere of influence",
			Placeholder: "e.g. The Brass Rotunda above Blackwood Station",
		},
		{
			Key:         "methods",
			Label:       "Methods",
			Hint:        "tactics, resources…",
			Description: "How the faction operates—leverage, enforcement, or rituals",
			Placeholder: "e.g. Regulatory audits, debt ledgers, and night-watch inspectors",
		},
	}
}

func objectArchetypeFields() []ArchetypeFieldSpec {
	return []ArchetypeFieldSpec{
		{
			Key:         "appearance",
			Label:       "Appearance",
			Hint:        "material, markings…",
			Description: "Physical form, materials, inscriptions, and sensory weight",
			Placeholder: "e.g. Pocket-sized brass astrolabe with counter-rotating rings",
		},
		{
			Key:         "owner",
			Label:       "Owner",
			Hint:        "current holder…",
			Description: "Current possessor, custodian, or contested claimants",
			Placeholder: "e.g. Carried by Clara; formerly belonged to Master Julian",
		},
		{
			Key:         "function",
			Label:       "Function",
			Hint:        "use, power, limits…",
			Description: "What the item does, its utility, and its limits or costs",
			Placeholder: "e.g. Unlocks the vault escapement; loses 3 minutes per use",
		},
		{
			Key:         "origin",
			Label:       "Origin",
			Hint:        "maker, provenance…",
			Description: "Who crafted or discovered it and its history before chapter 1",
			Placeholder: "e.g. Salvaged from the 1884 clocktower fire",
		},
	}
}

func defaultArchetypeFields() []ArchetypeFieldSpec {
	return []ArchetypeFieldSpec{
		{
			Key:         "status",
			Label:       "Status",
			Hint:        "seeded, active, paid…",
			Description: "Current narrative thread state across the manuscript",
			Placeholder: "e.g. Planted in Act I, escalating in Ch 8, unresolved",
		},
		{
			Key:         "stakes",
			Label:       "Stakes",
			Hint:        "cost of failure…",
			Description: "What stands to be won or lost if this thread succeeds or fails",
			Placeholder: "e.g. Exposure of the guild conspiracy and loss of workshop",
		},
		{
			Key:         "setup",
			Label:       "Setup",
			Hint:        "planting scene/clue…",
			Description: "Where and how this thread, rule, or mystery is introduced",
			Placeholder: "e.g. Ch 1.1: The stopped pendulum at Blackwood Station",
		},
		{
			Key:         "payoff",
			Label:       "Payoff",
			Hint:        "climax/resolution…",
			Description: "Planned reveal, reversal, or resolution scene for this thread",
			Placeholder: "e.g. Ch 24.3: Clara reverses the mainspring during the flood",
		},
	}
}

// FilterNoteIndices returns indices into s.Notes matching filter across title, ID, type, or aliases.
func (s *DataSnapshot) FilterNoteIndices(filter string) []int {
	if s == nil || len(s.Notes) == 0 {
		return nil
	}
	q := strings.ToLower(strings.TrimSpace(filter))
	out := make([]int, 0, len(s.Notes))
	for i, n := range s.Notes {
		if q == "" || noteMatchesFilter(n, q) {
			out = append(out, i)
		}
	}
	return out
}

func noteMatchesFilter(n core.Note, q string) bool {
	if strings.Contains(strings.ToLower(n.Title), q) ||
		strings.Contains(strings.ToLower(n.ID), q) ||
		strings.Contains(strings.ToLower(string(n.Type)), q) {
		return true
	}
	for _, a := range n.Aliases {
		if strings.Contains(strings.ToLower(a), q) {
			return true
		}
	}
	for _, a := range n.ContextualAliases {
		if strings.Contains(strings.ToLower(a), q) {
			return true
		}
	}
	return false
}

// ParagraphReviewTags returns deduplicated, canonically ordered open quick-review tags for paraIdx in sv.
func ParagraphReviewTags(sv SceneViewData, paraIdx int) []core.ReviewTag {
	return comments.ParagraphReviewTags(sv.Comments, sv.Scene, paraIdx)
}

type taggedParaRef struct {
	sceneIdx int
	paraIdx  int
	tag      core.ReviewTag
}

func (s *DataSnapshot) collectTaggedParagraphs(filterTag core.ReviewTag) []taggedParaRef {
	var refs []taggedParaRef
	for sIdx, sv := range s.Scenes {
		for _, p := range sv.Scene.Paragraphs {
			for _, tag := range ParagraphReviewTags(sv, p.Index) {
				if filterTag == "" || tag == filterTag {
					refs = append(refs, taggedParaRef{sceneIdx: sIdx, paraIdx: p.Index, tag: tag})
					break
				}
			}
		}
	}
	return refs
}

// NextTaggedParagraph finds the next (dir >= 0) or previous (dir < 0) paragraph bearing an open review tag.
func (s *DataSnapshot) NextTaggedParagraph(
	curSceneIdx, curParaIdx, dir int,
	filterTag core.ReviewTag,
) (int, int, core.ReviewTag, bool) {
	if s == nil || len(s.Scenes) == 0 {
		return 0, 0, "", false
	}
	refs := s.collectTaggedParagraphs(filterTag)
	if len(refs) == 0 {
		return 0, 0, "", false
	}
	if dir >= 0 {
		for _, r := range refs {
			if r.sceneIdx > curSceneIdx || (r.sceneIdx == curSceneIdx && r.paraIdx > curParaIdx) {
				return r.sceneIdx, r.paraIdx, r.tag, true
			}
		}
		return refs[0].sceneIdx, refs[0].paraIdx, refs[0].tag, true
	}
	for _, r := range slices.Backward(refs) {
		if r.sceneIdx < curSceneIdx || (r.sceneIdx == curSceneIdx && r.paraIdx < curParaIdx) {
			return r.sceneIdx, r.paraIdx, r.tag, true
		}
	}
	last := refs[len(refs)-1]
	return last.sceneIdx, last.paraIdx, last.tag, true
}

// SearchLocal matches manuscript paragraphs (including review tags) and Story Bible notes against query.
func (s *DataSnapshot) SearchLocal(query string) []SearchItem {
	if s == nil {
		return nil
	}
	q := strings.ToLower(strings.TrimSpace(query))
	var hits []SearchItem
	for sIdx, sv := range s.Scenes {
		for _, p := range sv.Scene.Paragraphs {
			tags := ParagraphReviewTags(sv, p.Index)
			tagLabel := joinReviewTags(tags)
			hay := strings.ToLower(p.PlainText + " " + tagLabel)
			if tagLabel != "" {
				hay += " review"
			}
			if q == "" || strings.Contains(hay, q) {
				title := fmt.Sprintf(
					"Ch %d.%d (%s) ¶%d", sv.ChapterNum, sv.Scene.SceneInChap, sv.Scene.ID, p.Index,
				)
				if tagLabel != "" {
					title = "[" + tagLabel + "] " + title
				}
				hits = append(hits, SearchItem{
					Kind:     "scene",
					ID:       sv.Scene.ID,
					Title:    title,
					Snippet:  truncateRunes(p.PlainText, maxSnippetRunes),
					SceneIdx: sIdx,
					ParaIdx:  p.Index,
					NoteIdx:  -1,
				})
			}
		}
	}
	for nIdx, n := range s.Notes {
		hay := strings.ToLower(n.Title + " " + strings.Join(n.Aliases, " ") + " " + n.Body)
		if q == "" || strings.Contains(hay, q) {
			hits = append(hits, SearchItem{
				Kind:     searchKindNote,
				ID:       n.ID,
				Title:    fmt.Sprintf("[%s] %s", n.Type, n.Title),
				Snippet:  truncateRunes(strings.ReplaceAll(n.Body, "\n", " "), maxSnippetRunes),
				SceneIdx: -1,
				ParaIdx:  0,
				NoteIdx:  nIdx,
			})
		}
	}
	return hits
}

func joinReviewTags(tags []core.ReviewTag) string {
	if len(tags) == 0 {
		return ""
	}
	parts := make([]string, len(tags))
	for i, t := range tags {
		parts[i] = string(t)
	}
	return strings.Join(parts, " ")
}

// TruncateRunes truncates s to at most maxLen runes, appending an ellipsis when clipped.
func TruncateRunes(s string, maxLen int) string {
	return truncateRunes(s, maxLen)
}

func truncateRunes(s string, maxLen int) string {
	s = strings.TrimSpace(s)
	runes := []rune(s)
	if len(runes) <= maxLen {
		return s
	}
	if maxLen <= 1 {
		return string(runes[:maxLen])
	}
	return string(runes[:maxLen-1]) + "…"
}

// IsProjectRelevantPath reports whether an external filesystem path may contain project data.
func IsProjectRelevantPath(relPath string) bool {
	clean := filepath.ToSlash(relPath)
	return strings.HasPrefix(clean, "chapters/") ||
		strings.HasPrefix(clean, "matter/") ||
		strings.HasPrefix(clean, "notes/") ||
		strings.HasPrefix(clean, "comments/") ||
		strings.HasPrefix(clean, "attribution/") ||
		strings.HasPrefix(clean, "scenes/") ||
		strings.HasPrefix(clean, "outlines/") ||
		clean == "book.json" ||
		clean == lint.SidecarRelPath
}

func loadLintSidecarComments(projectRoot string) []core.Comment {
	sc, err := lint.LoadSidecar(projectRoot)
	if err != nil || sc == nil || len(sc.Issues) == 0 {
		return nil
	}
	out := make([]core.Comment, 0, len(sc.Issues))
	for _, iss := range sc.Issues {
		out = append(out, iss.ToComment())
	}
	return out
}
