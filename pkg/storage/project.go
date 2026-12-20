package storage

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/darkliquid/novel/pkg/core"
)

const (
	dirPerm            = 0o750
	filePerm           = 0o640
	defaultWordGoal    = 80000
	defaultChapterGoal = 3500
	defaultSceneGoal   = 1200
	defaultEmbedDim    = 384
	bibleBaseRootSlots = 2 // series root + book root
	extHTML            = ".html"
	extMD              = ".md"
)

// Project manages on-disk files for a novel project in NEO-compatible or
// Markdown format.
type Project struct {
	Root          string
	Manifest      core.BookManifest
	Config        core.LocalConfig
	ConfigSources []string
}

// InitProject creates a new novel project directory on disk (defaulting to
// NEO-compatible format).
func InitProject(dir, title, author string, format core.ProseFormat) (*Project, error) {
	if format == "" {
		format = core.ProseFormatNEOHTML
	}
	if title == "" {
		title = filepath.Base(dir)
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	bookID := "book-" + Slugify(title) + "-" + shortID()
	firstChID := "ch-" + shortID()

	manifest := core.BookManifest{
		ID:            bookID,
		Title:         title,
		Subtitle:      "",
		Series:        "",
		Author:        author,
		WordGoal:      defaultWordGoal,
		Created:       now,
		Modified:      now,
		ChapterOrder:  []string{firstChID},
		TabNames:      map[string]string{"notes": "Notes", "outline": "Outline"},
		ChapterTitles: map[string]string{firstChID: "Chapter 1"},
		WordCount:     0,
		ChapterNotes:  map[string]string{firstChID: ""},
		DailyCounts:   map[string]core.DailyCount{},
		SectionNotes:  map[string]string{},
		LastPosition: core.LastPosition{
			ChapterID: firstChID,
			At:        time.Now().UnixMilli(),
			Tab:       "manuscript",
		},
		RemovedChapters: []string{},
		UUID:            uuid.NewString(),
		Print: core.PrintConfig{
			Trim:    "6x9",
			Paper:   "cream",
			Fiction: true,
		},
		Novel: &core.NovelMeta{
			ProseFormat:   format,
			WritePolicy:   core.WritePolicyAsk,
			ActiveOutline: "three-act",
			Goals: core.GoalsConfig{
				Total:   defaultWordGoal,
				Chapter: defaultChapterGoal,
				Scene:   defaultSceneGoal,
			},
			Embed: core.EmbedConfig{
				Provider: "auto",
				Dim:      defaultEmbedDim,
			},
		},
	}

	subdirs := []string{
		"chapters",
		"scenes",
		"notes",
		"links",
		"outlines",
		"comments",
		"assets",
		"snapshots",
		"attribution",
		"Backups",
		".novel",
		".novel/locks",
		".novel/versions",
		".novel/sync-base",
	}
	for _, sub := range subdirs {
		if err := os.MkdirAll(filepath.Join(dir, sub), dirPerm); err != nil {
			return nil, fmt.Errorf("storage: create dir %q: %w", sub, err)
		}
	}

	p := &Project{Root: dir, Manifest: manifest}
	if err := p.SaveManifest(); err != nil {
		return nil, err
	}

	// Initialize empty NEO auxiliary files if absent.
	for _, pair := range []struct {
		name string
		data string
	}{
		{"darlings.json", "[]\n"},
		{"stickies.json", "[]\n"},
		{"notes.html", ""},
		{"outline.html", ""},
		{"links/edges.jsonl", ""},
		{"comments/comments.jsonl", ""},
	} {
		target := filepath.Join(dir, pair.name)
		if _, err := os.Stat(target); errors.Is(err, os.ErrNotExist) {
			if err := WriteFileAtomic(target, []byte(pair.data), filePerm); err != nil {
				return nil, err
			}
		}
	}

	// Write empty initial chapter file.
	chPath := p.ChapterPath(firstChID)
	if err := WriteFileAtomic(chPath, []byte(""), filePerm); err != nil {
		return nil, err
	}
	_ = p.loadLayeredConfig()

	return p, nil
}

// OpenProject opens an existing novel project directory containing book.json.
func OpenProject(dir string) (*Project, error) {
	absDir, err := filepath.Abs(dir)
	if err != nil {
		return nil, fmt.Errorf("storage: abs path: %w", err)
	}
	manifestPath := filepath.Join(absDir, "book.json")
	data, err := os.ReadFile(manifestPath)
	if err != nil {
		return nil, fmt.Errorf("storage: read book.json: %w", err)
	}
	var manifest core.BookManifest
	if err := json.Unmarshal(data, &manifest); err != nil {
		return nil, fmt.Errorf("storage: parse book.json: %w", err)
	}
	if manifest.ChapterTitles == nil {
		manifest.ChapterTitles = map[string]string{}
	}
	if manifest.ChapterNotes == nil {
		manifest.ChapterNotes = map[string]string{}
	}
	if manifest.DailyCounts == nil {
		manifest.DailyCounts = map[string]core.DailyCount{}
	}
	if manifest.SectionNotes == nil {
		manifest.SectionNotes = map[string]string{}
	}
	if manifest.Novel == nil {
		manifest.Novel = &core.NovelMeta{
			ProseFormat: core.ProseFormatNEOHTML,
			WritePolicy: core.WritePolicyAsk,
		}
	}
	if manifest.Novel.ProseFormat == "" {
		manifest.Novel.ProseFormat = core.ProseFormatNEOHTML
	}
	p := &Project{Root: absDir, Manifest: manifest}
	p.inheritSeriesMetadata()
	if err := p.loadLayeredConfig(); err != nil {
		return nil, err
	}
	return p, nil
}

func (p *Project) loadLayeredConfig() error {
	cfg, sources, err := LoadLayeredConfig(p.Root, p.SeriesRoot())
	if err != nil {
		return err
	}
	p.Config = cfg
	p.ConfigSources = sources
	return nil
}

// SeriesRoot returns the cleaned absolute path to the linked series directory,
// or "" if this novel is standalone.
func (p *Project) SeriesRoot() string {
	if p == nil || p.Manifest.Novel == nil {
		return ""
	}
	sr := strings.TrimSpace(p.Manifest.Novel.SeriesRoot)
	if sr == "" {
		return ""
	}
	if !filepath.IsAbs(sr) {
		sr = filepath.Join(p.Root, sr)
	}
	return filepath.Clean(sr)
}

// HasSharedBible reports whether this project shares a World Bible with a parent series.
func (p *Project) HasSharedBible() bool {
	sr := p.SeriesRoot()
	return sr != "" && sr != p.Root
}

// BibleRoot returns the primary directory holding Story Bible notes, edges, and
// shared entity assets (the series root when linked, otherwise the book root).
func (p *Project) BibleRoot() string {
	if p.HasSharedBible() {
		return p.SeriesRoot()
	}
	return p.Root
}

// ResolveSettingRoots resolves p.Manifest.Novel.Settings entries into deduplicated
// absolute paths (supporting relative paths, absolute paths, and @alias lookups in
// p.Config.Settings), skipping p.Root and returning non-fatal warnings for unresolved aliases.
func (p *Project) ResolveSettingRoots() ([]string, []string) {
	if p == nil || p.Manifest.Novel == nil || len(p.Manifest.Novel.Settings) == 0 {
		return nil, nil
	}
	cleanRoot := filepath.Clean(p.Root)
	roots := make([]string, 0, len(p.Manifest.Novel.Settings))
	seen := make(map[string]bool, len(p.Manifest.Novel.Settings))
	var warnings []string

	for _, raw := range p.Manifest.Novel.Settings {
		entry := strings.TrimSpace(raw)
		if entry == "" {
			continue
		}
		resolved, warn := p.resolveSettingEntry(entry)
		if warn != "" {
			warnings = append(warnings, warn)
			continue
		}
		if resolved == "" || resolved == cleanRoot || seen[resolved] {
			continue
		}
		seen[resolved] = true
		roots = append(roots, resolved)
	}
	return roots, warnings
}

func (p *Project) resolveSettingEntry(entry string) (string, string) {
	target := entry
	if rawAlias, ok := strings.CutPrefix(entry, "@"); ok {
		alias := strings.TrimSpace(rawAlias)
		mapped, found := p.Config.Settings[alias]
		mapped = strings.TrimSpace(mapped)
		if !found || mapped == "" {
			return "", fmt.Sprintf("unresolved setting alias %q", entry)
		}
		target = mapped
	}
	if !filepath.IsAbs(target) {
		target = filepath.Join(p.Root, target)
	}
	return filepath.Clean(target), ""
}

// SettingRoots returns the deduplicated paths to all resolved shared settings linked
// to this project.
func (p *Project) SettingRoots() []string {
	roots, _ := p.ResolveSettingRoots()
	return roots
}

// BibleRoots returns all Bible directories in precedence order: linked shared settings
// first, then shared series World Bible (when linked), followed by book-local overlay.
func (p *Project) BibleRoots() []string {
	if p == nil {
		return nil
	}
	settings := p.SettingRoots()
	roots := make([]string, 0, len(settings)+bibleBaseRootSlots)
	seen := make(map[string]bool, len(settings)+bibleBaseRootSlots)
	add := func(dir string) {
		if dir == "" {
			return
		}
		clean := filepath.Clean(dir)
		if seen[clean] {
			return
		}
		seen[clean] = true
		roots = append(roots, clean)
	}
	for _, sr := range settings {
		add(sr)
	}
	if p.HasSharedBible() {
		add(p.SeriesRoot())
	}
	add(p.Root)
	return roots
}

func (p *Project) inheritSeriesMetadata() {
	sr := p.SeriesRoot()
	if sr == "" {
		return
	}
	raw, err := os.ReadFile(filepath.Join(sr, "series.json"))
	if err != nil {
		return
	}
	var sm core.SeriesManifest
	if err := json.Unmarshal(raw, &sm); err != nil {
		return
	}
	if p.Manifest.Author == "" && sm.Author != "" {
		p.Manifest.Author = sm.Author
	}
	if p.Manifest.Series == "" && sm.Title != "" {
		p.Manifest.Series = sm.Title
	}
}

// ProseFormat returns the configured prose format (defaulting to neo-html).
func (p *Project) ProseFormat() core.ProseFormat {
	if p != nil && p.Config.ProseFormat != "" {
		return p.Config.ProseFormat
	}
	if p != nil && p.Manifest.Novel != nil && p.Manifest.Novel.ProseFormat != "" {
		return p.Manifest.Novel.ProseFormat
	}
	return core.ProseFormatNEOHTML
}

// EffectiveSyncConfig merges layered .novel.json / global sync config over book.json defaults.
func (p *Project) EffectiveSyncConfig() core.SyncConfig {
	var base core.SyncConfig
	if p == nil {
		return base
	}
	if p.Manifest.Novel != nil {
		base = p.Manifest.Novel.Sync
	}
	return MergeSyncConfig(p.Config.Sync, base)
}

// EffectiveEmbedConfig merges layered .novel.json / global embed config over book.json defaults.
func (p *Project) EffectiveEmbedConfig() core.EmbedConfig {
	var base core.EmbedConfig
	if p == nil {
		return base
	}
	if p.Manifest.Novel != nil {
		base = p.Manifest.Novel.Embed
	}
	return MergeEmbedConfig(p.Config.Embed, base)
}

// EffectiveBeatsConfig merges layered .novel.json / global beats config over book.json defaults.
func (p *Project) EffectiveBeatsConfig() core.BeatsConfig {
	var base core.BeatsConfig
	if p == nil {
		return base
	}
	if p.Manifest.Novel != nil {
		base = p.Manifest.Novel.Beats
	}
	return MergeBeatsConfig(p.Config.Beats, base)
}

// EffectiveReviewSyncConfig merges layered .novel.json / global reviewSync config over book.json defaults.
func (p *Project) EffectiveReviewSyncConfig() core.ReviewSyncConfig {
	var base core.ReviewSyncConfig
	if p == nil {
		return base
	}
	if p.Manifest.Novel != nil {
		base = p.Manifest.Novel.ReviewSync
	}
	return MergeReviewSyncConfig(p.Config.ReviewSync, base)
}

// EffectiveEPUBConfig merges layered .novel.json / global epub config over book.json defaults.
func (p *Project) EffectiveEPUBConfig() core.EPUBConfig {
	var base core.EPUBConfig
	if p == nil {
		return base
	}
	if p.Manifest.Novel != nil {
		base = p.Manifest.Novel.EPUB
	}
	return MergeEPUBConfig(p.Config.EPUB, base)
}

// SaveManifest atomically writes book.json (preserving a .bak copy like NEO).
func (p *Project) SaveManifest() error {
	p.sanitizeManifestText()
	p.Manifest.Modified = time.Now().UTC().Format(time.RFC3339Nano)
	manifestPath := filepath.Join(p.Root, "book.json")
	if existing, err := os.ReadFile(manifestPath); err == nil {
		_ = WriteFileAtomic(manifestPath+".bak", existing, filePerm)
	}
	data, err := json.MarshalIndent(p.Manifest, "", "  ")
	if err != nil {
		return fmt.Errorf("storage: marshal book.json: %w", err)
	}
	data = append(data, '\n')
	return WriteFileAtomic(manifestPath, data, filePerm)
}

func (p *Project) sanitizeManifestText() {
	p.Manifest.Title, _ = SanitizeText(p.Manifest.Title)
	p.Manifest.Subtitle, _ = SanitizeText(p.Manifest.Subtitle)
	p.Manifest.Series, _ = SanitizeText(p.Manifest.Series)
	p.Manifest.Author, _ = SanitizeText(p.Manifest.Author)
	for k, v := range p.Manifest.ChapterTitles {
		p.Manifest.ChapterTitles[k], _ = SanitizeText(v)
	}
	for k, v := range p.Manifest.ChapterNotes {
		p.Manifest.ChapterNotes[k], _ = SanitizeText(v)
	}
	for k, v := range p.Manifest.SectionNotes {
		p.Manifest.SectionNotes[k], _ = SanitizeText(v)
	}
	if p.Manifest.Novel != nil {
		for i := range p.Manifest.Novel.FrontMatter {
			p.Manifest.Novel.FrontMatter[i].Title, _ = SanitizeText(p.Manifest.Novel.FrontMatter[i].Title)
			p.Manifest.Novel.FrontMatter[i].Attribution, _ = SanitizeText(p.Manifest.Novel.FrontMatter[i].Attribution)
		}
		for i := range p.Manifest.Novel.BackMatter {
			p.Manifest.Novel.BackMatter[i].Title, _ = SanitizeText(p.Manifest.Novel.BackMatter[i].Title)
			p.Manifest.Novel.BackMatter[i].Attribution, _ = SanitizeText(p.Manifest.Novel.BackMatter[i].Attribution)
		}
		for k, ep := range p.Manifest.Novel.ChapterEpigraphs {
			ep.Text, _ = SanitizeText(ep.Text)
			ep.Attribution, _ = SanitizeText(ep.Attribution)
			p.Manifest.Novel.ChapterEpigraphs[k] = ep
		}
	}
}

// ChapterPath resolves the file path for a chapter ID, checking both .html and .md.
func (p *Project) ChapterPath(chapterID string) string {
	ext := extHTML
	if p.ProseFormat() == core.ProseFormatMarkdown {
		ext = extMD
	}
	primary := filepath.Join(p.Root, "chapters", chapterID+ext)
	if _, err := os.Stat(primary); err == nil {
		return primary
	}
	altExt := extMD
	if ext == extMD {
		altExt = extHTML
	}
	alt := filepath.Join(p.Root, "chapters", chapterID+altExt)
	if _, err := os.Stat(alt); err == nil {
		return alt
	}
	return primary
}

// LoadChapter reads and parses a chapter by ID and 1-based number.
func (p *Project) LoadChapter(chapterID string, number int) (core.Chapter, error) {
	chPath := p.ChapterPath(chapterID)
	rawBytes, err := os.ReadFile(chPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			rawBytes = nil
		} else {
			return core.Chapter{}, fmt.Errorf("storage: read chapter %q: %w", chapterID, err)
		}
	}
	format := p.ProseFormat()
	if strings.HasSuffix(chPath, extMD) {
		format = core.ProseFormatMarkdown
	} else if strings.HasSuffix(chPath, extHTML) {
		format = core.ProseFormatNEOHTML
	}

	raw := string(rawBytes)
	scenes, err := ParseChapterContent(chapterID, number, raw, format)
	if err != nil {
		return core.Chapter{}, err
	}

	// Merge any scene sheet titles and pad empty scenes tracked by scene sheets.
	sheets, _ := p.LoadSceneSheets(chapterID)
	sheetMap := make(map[int]core.SceneSheet, len(sheets))
	maxSheetScene := 0
	for _, sh := range sheets {
		sheetMap[sh.SceneInChap] = sh
		if sh.SceneInChap > maxSheetScene {
			maxSheetScene = sh.SceneInChap
		}
	}
	for len(scenes) < maxSheetScene {
		scenes = append(scenes, newScene(chapterID, number, len(scenes)+1))
	}

	totalWords := 0
	for i := range scenes {
		if sh, ok := sheetMap[scenes[i].SceneInChap]; ok && sh.Title != "" {
			scenes[i].Title = sh.Title
		}
		totalWords += scenes[i].WordCount
	}

	title := p.Manifest.ChapterTitles[chapterID]
	if title == "" {
		title = fmt.Sprintf("Chapter %d", number)
	}

	var epigraph *core.ChapterEpigraph
	if p.Manifest.Novel != nil {
		if ep, ok := p.Manifest.Novel.ChapterEpigraphs[chapterID]; ok && strings.TrimSpace(ep.Text) != "" {
			epCopy := ep
			epigraph = &epCopy
		}
	}

	return core.Chapter{
		ID:          chapterID,
		Number:      number,
		Title:       title,
		Notes:       p.Manifest.ChapterNotes[chapterID],
		Epigraph:    epigraph,
		RawContent:  raw,
		ContentHash: ContentHash(rawBytes),
		WordCount:   totalWords,
		Scenes:      scenes,
	}, nil
}

// LoadAllChapters loads all chapters in book.json ChapterOrder and assigns
// 1-based global scene numbers.
func (p *Project) LoadAllChapters() ([]core.Chapter, error) {
	chapters := make([]core.Chapter, 0, len(p.Manifest.ChapterOrder))
	globalScene := 0
	for idx, chID := range p.Manifest.ChapterOrder {
		ch, err := p.LoadChapter(chID, idx+1)
		if err != nil {
			return nil, err
		}
		for sIdx := range ch.Scenes {
			globalScene++
			ch.Scenes[sIdx].GlobalNum = globalScene
		}
		chapters = append(chapters, ch)
	}
	return chapters, nil
}

// SaveChapter writes chapter scenes in the configured prose format and updates
// manifest word counts.
func (p *Project) SaveChapter(chapterID string, scenes []core.Scene) (string, error) {
	var content string
	if p.ProseFormat() == core.ProseFormatMarkdown {
		htmlStr := RenderNEOHTML(scenes)
		md, err := NEOHTMLToMarkdown(htmlStr)
		if err != nil {
			return "", err
		}
		content = md
		if content != "" && !strings.HasSuffix(content, "\n") {
			content += "\n"
		}
	} else {
		content = RenderNEOHTML(scenes)
	}

	chPath := p.ChapterPath(chapterID)
	data := []byte(content)
	if err := WriteFileAtomic(chPath, data, filePerm); err != nil {
		return "", err
	}
	return ContentHash(data), nil
}

// RecalcWordCount recalculates total book word count across all chapters and
// updates DailyCounts and book.json.
func (p *Project) RecalcWordCount() (int, error) {
	chapters, err := p.LoadAllChapters()
	if err != nil {
		return 0, err
	}
	total := 0
	for _, ch := range chapters {
		total += ch.WordCount
	}
	p.Manifest.WordCount = total
	today := time.Now().UTC().Format("2006-01-02")
	dc, ok := p.Manifest.DailyCounts[today]
	if !ok {
		dc = core.DailyCount{Start: total, End: total}
	} else {
		dc.End = total
	}
	p.Manifest.DailyCounts[today] = dc
	if err := p.SaveManifest(); err != nil {
		return 0, err
	}
	return total, nil
}

// ResolveChapter resolves a chapter by 1-based number string, chapter ID, or
// case-insensitive title.
func (p *Project) ResolveChapter(ref string) (string, int, error) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return "", 0, errors.New("storage: empty chapter reference")
	}
	if num, err := strconv.Atoi(ref); err == nil {
		if num < 1 || num > len(p.Manifest.ChapterOrder) {
			return "", 0, fmt.Errorf("storage: chapter #%d out of range (1..%d)", num, len(p.Manifest.ChapterOrder))
		}
		return p.Manifest.ChapterOrder[num-1], num, nil
	}
	for idx, id := range p.Manifest.ChapterOrder {
		if id == ref || strings.EqualFold(p.Manifest.ChapterTitles[id], ref) {
			return id, idx + 1, nil
		}
	}
	return "", 0, fmt.Errorf("storage: chapter %q not found", ref)
}

// ResolveScene resolves a scene by global 1-based number ("14"), chapter.scene
// ("3.2"), scene ID ("ch-xxx#s2"), or title.
func (p *Project) ResolveScene(ref string) (core.Chapter, core.Scene, error) {
	ref = strings.TrimSpace(ref)
	chapters, err := p.LoadAllChapters()
	if err != nil {
		return core.Chapter{}, core.Scene{}, err
	}
	if gNum, err := strconv.Atoi(ref); err == nil {
		if ch, sc, ok := findSceneByGlobalNum(chapters, gNum); ok {
			return ch, sc, nil
		}
		return core.Chapter{}, core.Scene{}, fmt.Errorf("storage: scene #%d not found", gNum)
	}
	if ch, sc, ok := findSceneByDotRef(chapters, ref); ok {
		return ch, sc, nil
	}
	if ch, sc, ok := findSceneByIDOrTitle(chapters, ref); ok {
		return ch, sc, nil
	}
	return core.Chapter{}, core.Scene{}, fmt.Errorf("storage: scene %q not found", ref)
}

func findSceneByGlobalNum(chapters []core.Chapter, gNum int) (core.Chapter, core.Scene, bool) {
	for _, ch := range chapters {
		for _, sc := range ch.Scenes {
			if sc.GlobalNum == gNum {
				return ch, sc, true
			}
		}
	}
	return core.Chapter{}, core.Scene{}, false
}

func findSceneByDotRef(chapters []core.Chapter, ref string) (core.Chapter, core.Scene, bool) {
	chStr, scStr, ok := strings.Cut(ref, ".")
	if !ok {
		return core.Chapter{}, core.Scene{}, false
	}
	chNum, err1 := strconv.Atoi(chStr)
	scNum, err2 := strconv.Atoi(scStr)
	if err1 != nil || err2 != nil || chNum < 1 || chNum > len(chapters) {
		return core.Chapter{}, core.Scene{}, false
	}
	ch := chapters[chNum-1]
	for _, sc := range ch.Scenes {
		if sc.SceneInChap == scNum {
			return ch, sc, true
		}
	}
	return core.Chapter{}, core.Scene{}, false
}

func findSceneByIDOrTitle(chapters []core.Chapter, ref string) (core.Chapter, core.Scene, bool) {
	for _, ch := range chapters {
		for _, sc := range ch.Scenes {
			if sc.ID == ref || (sc.Title != "" && strings.EqualFold(sc.Title, ref)) {
				return ch, sc, true
			}
		}
	}
	return core.Chapter{}, core.Scene{}, false
}

// LoadSceneSheets reads scenes/<chapter-id>.json if present.
func (p *Project) LoadSceneSheets(chapterID string) ([]core.SceneSheet, error) {
	path := filepath.Join(p.Root, "scenes", chapterID+".json")
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, fmt.Errorf("storage: read scene sheets %q: %w", chapterID, err)
	}
	var sheets []core.SceneSheet
	if err := json.Unmarshal(data, &sheets); err != nil {
		return nil, fmt.Errorf("storage: parse scene sheets %q: %w", chapterID, err)
	}
	return sheets, nil
}

// SaveSceneSheets atomically writes sanitized scenes/<chapter-id>.json.
func (p *Project) SaveSceneSheets(chapterID string, sheets []core.SceneSheet) error {
	cleaned := make([]core.SceneSheet, len(sheets))
	for i, sh := range sheets {
		sh.Title, _ = SanitizeText(sh.Title)
		sh.Synopsis, _ = SanitizeText(sh.Synopsis)
		sh.POV, _ = SanitizeText(sh.POV)
		sh.Goal, _ = SanitizeText(sh.Goal)
		sh.Conflict, _ = SanitizeText(sh.Conflict)
		sh.Turn, _ = SanitizeText(sh.Turn)
		sh.Change, _ = SanitizeText(sh.Change)
		sh.CausalLink, _ = SanitizeText(sh.CausalLink)
		cleaned[i] = sh
	}
	slices.SortFunc(cleaned, func(a, b core.SceneSheet) int {
		return a.SceneInChap - b.SceneInChap
	})
	path := filepath.Join(p.Root, "scenes", chapterID+".json")
	data, err := json.MarshalIndent(cleaned, "", "  ")
	if err != nil {
		return fmt.Errorf("storage: marshal scene sheets: %w", err)
	}
	data = append(data, '\n')
	return WriteFileAtomic(path, data, filePerm)
}

// CreateChapter appends or inserts a new chapter and creates its file.
func (p *Project) CreateChapter(title string, beforeChapterID string) (string, error) {
	insertIdx := len(p.Manifest.ChapterOrder)
	if beforeChapterID != "" {
		idx := slices.Index(p.Manifest.ChapterOrder, beforeChapterID)
		if idx < 0 {
			return "", fmt.Errorf("storage: target chapter %q not found", beforeChapterID)
		}
		insertIdx = idx
	}
	return p.insertChapterAt(insertIdx, title)
}

// InsertChapterAfter creates a new empty chapter immediately after afterChapterID
// (or appends at the end when afterChapterID is empty).
func (p *Project) InsertChapterAfter(afterChapterID, title string) (string, error) {
	insertIdx := len(p.Manifest.ChapterOrder)
	if afterChapterID != "" {
		idx := slices.Index(p.Manifest.ChapterOrder, afterChapterID)
		if idx < 0 {
			return "", fmt.Errorf("storage: target chapter %q not found", afterChapterID)
		}
		insertIdx = idx + 1
	}
	return p.insertChapterAt(insertIdx, title)
}

func (p *Project) insertChapterAt(insertIdx int, title string) (string, error) {
	title, _ = SanitizeText(title)
	title = strings.TrimSpace(title)
	id := "ch-" + shortID()

	if err := WriteFileAtomic(p.ChapterPath(id), []byte(""), filePerm); err != nil {
		return "", err
	}

	p.Manifest.ChapterOrder = slices.Insert(p.Manifest.ChapterOrder, insertIdx, id)
	if title == "" {
		title = fmt.Sprintf("Chapter %d", insertIdx+1)
	}
	if p.Manifest.ChapterTitles == nil {
		p.Manifest.ChapterTitles = map[string]string{}
	}
	if p.Manifest.ChapterNotes == nil {
		p.Manifest.ChapterNotes = map[string]string{}
	}
	p.Manifest.ChapterTitles[id] = title
	p.Manifest.ChapterNotes[id] = ""
	if err := p.SaveManifest(); err != nil {
		return "", err
	}
	return id, nil
}

// InsertSceneAfter inserts a new empty scene into chapterID after afterSceneInChap
// (clamped to 0..len(scenes)), renumbers subsequent scenes and scene sheets, and
// persists both chapter content and scene sheets.
func (p *Project) InsertSceneAfter(chapterID string, afterSceneInChap int, title string) (core.Scene, error) {
	chIdx := slices.Index(p.Manifest.ChapterOrder, chapterID)
	if chIdx < 0 {
		return core.Scene{}, fmt.Errorf("storage: chapter %q not found", chapterID)
	}
	ch, err := p.LoadChapter(chapterID, chIdx+1)
	if err != nil {
		return core.Scene{}, err
	}
	sheets, err := p.LoadSceneSheets(chapterID)
	if err != nil {
		return core.Scene{}, err
	}
	title, _ = SanitizeText(title)
	title = strings.TrimSpace(title)

	insertIdx := max(0, min(afterSceneInChap, len(ch.Scenes)))
	inserted := core.Scene{
		ChapterID:  chapterID,
		ChapterNum: ch.Number,
		Title:      title,
	}
	scenes := slices.Insert(ch.Scenes, insertIdx, inserted)
	for i := range scenes {
		scenes[i].SceneInChap = i + 1
		scenes[i].ID = sceneID(chapterID, i+1)
	}
	if _, err := p.SaveChapter(chapterID, scenes); err != nil {
		return core.Scene{}, err
	}

	for i := range sheets {
		if sheets[i].SceneInChap > insertIdx {
			sheets[i].SceneInChap++
			sheets[i].ID = sceneID(chapterID, sheets[i].SceneInChap)
		}
	}
	if title != "" || p.ProseFormat() == core.ProseFormatMarkdown {
		sheets = append(sheets, core.SceneSheet{
			ID:          sceneID(chapterID, insertIdx+1),
			ChapterID:   chapterID,
			SceneInChap: insertIdx + 1,
			Title:       title,
		})
	}
	if len(sheets) > 0 {
		if err := p.SaveSceneSheets(chapterID, sheets); err != nil {
			return core.Scene{}, err
		}
	}
	return scenes[insertIdx], nil
}

// RenameChapter updates the display title of an existing chapter and saves book.json.
func (p *Project) RenameChapter(chapterID, title string) error {
	if !slices.Contains(p.Manifest.ChapterOrder, chapterID) {
		return fmt.Errorf("storage: chapter %q not found", chapterID)
	}
	title, _ = SanitizeText(title)
	title = strings.TrimSpace(title)
	if title == "" {
		return errors.New("storage: chapter title cannot be empty")
	}
	if p.Manifest.ChapterTitles == nil {
		p.Manifest.ChapterTitles = map[string]string{}
	}
	p.Manifest.ChapterTitles[chapterID] = title
	return p.SaveManifest()
}

// RenameScene updates or clears the display title of a scene in its scene sheet.
func (p *Project) RenameScene(chapterID string, sceneInChap int, title string) error {
	chIdx := slices.Index(p.Manifest.ChapterOrder, chapterID)
	if chIdx < 0 {
		return fmt.Errorf("storage: chapter %q not found", chapterID)
	}
	ch, err := p.LoadChapter(chapterID, chIdx+1)
	if err != nil {
		return err
	}
	if sceneInChap < 1 || sceneInChap > len(ch.Scenes) {
		return fmt.Errorf("storage: scene #%d out of range (1..%d)", sceneInChap, len(ch.Scenes))
	}
	title, _ = SanitizeText(title)
	title = strings.TrimSpace(title)

	sheets, err := p.LoadSceneSheets(chapterID)
	if err != nil {
		return err
	}
	updated := false
	for i := range sheets {
		if sheets[i].SceneInChap == sceneInChap {
			sheets[i].Title = title
			updated = true
			break
		}
	}
	if !updated {
		if title == "" {
			return nil
		}
		sheets = append(sheets, core.SceneSheet{
			ID:          sceneID(chapterID, sceneInChap),
			ChapterID:   chapterID,
			SceneInChap: sceneInChap,
			Title:       title,
		})
	}
	return p.SaveSceneSheets(chapterID, sheets)
}

// Slugify converts a title into a lowercase hyphenated identifier.
func Slugify(s string) string {
	var sb strings.Builder
	prevDash := false
	for _, r := range strings.ToLower(strings.TrimSpace(s)) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			sb.WriteRune(r)
			prevDash = false
		} else if !prevDash && sb.Len() > 0 {
			sb.WriteByte('-')
			prevDash = true
		}
	}
	return strings.Trim(sb.String(), "-")
}

func shortID() string {
	return strings.ReplaceAll(uuid.NewString(), "-", "")[:8]
}
