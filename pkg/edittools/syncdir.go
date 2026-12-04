package edittools

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/darkliquid/novel/pkg/attribution"
	"github.com/darkliquid/novel/pkg/core"
	"github.com/darkliquid/novel/pkg/snapshot"
	"github.com/darkliquid/novel/pkg/storage"
)

const (
	defaultExportChapterPattern = "ch%02d.md"
	defaultExportScenePattern   = "sc%03d.md"
	defaultSyncGlob             = "*.md"
	chapterPrefixMatchGroups    = 2
)

var chapterNumPrefixRe = regexp.MustCompile(`(?i)^(?:ch(?:apter)?[-_\s]*)?0*(\d+)(?:[-_\s.]|$)`)

// ExportDirOptions configures per-chapter or per-scene Markdown export.
type ExportDirOptions struct {
	OutDir    string
	Chapters  []string
	ByScene   bool
	Pattern   string
	Overwrite bool
	DryRun    bool
}

// ExportedFile describes one Markdown file exported by ExportDir.
type ExportedFile struct {
	Path       string `json:"path"`
	TargetID   string `json:"targetId"`
	ChapterNum int    `json:"chapterNum"`
	SceneNum   int    `json:"sceneNum,omitempty"`
	Words      int    `json:"words"`
}

// ExportDirReport summarizes a directory export operation.
type ExportDirReport struct {
	DryRun     bool           `json:"dryRun"`
	OutDir     string         `json:"outDir"`
	ByScene    bool           `json:"byScene"`
	FilesCount int            `json:"filesCount"`
	TotalWords int            `json:"totalWords"`
	Files      []ExportedFile `json:"files"`
}

// SyncDirOptions configures batch syncing of a directory of Markdown files into a project.
type SyncDirOptions struct {
	SrcDir      string
	Glob        string
	Chapters    []string
	OnlyChanged bool
	DryRun      bool
	Author      string
	IsAI        bool
	NoSnapshot  bool
}

// SyncedFile summarizes one matched Markdown file during SyncDir.
type SyncedFile struct {
	File        string `json:"file"`
	TargetID    string `json:"targetId"`
	ChapterNum  int    `json:"chapterNum"`
	SceneNum    int    `json:"sceneNum,omitempty"`
	Status      string `json:"status"` // updated | unchanged | would_update
	WordsBefore int    `json:"wordsBefore"`
	WordsAfter  int    `json:"wordsAfter"`
	WordsDelta  int    `json:"wordsDelta"`
}

// SyncDirReport summarizes a directory sync operation.
type SyncDirReport struct {
	DryRun           bool         `json:"dryRun"`
	SrcDir           string       `json:"srcDir"`
	Snapshot         string       `json:"snapshot,omitempty"`
	Matched          int          `json:"matched"`
	Updated          int          `json:"updated"`
	Unchanged        int          `json:"unchanged"`
	Skipped          []string     `json:"skipped,omitempty"`
	TotalWordsBefore int          `json:"totalWordsBefore"`
	TotalWordsAfter  int          `json:"totalWordsAfter"`
	Files            []SyncedFile `json:"files"`
}

type pendingExportWrite struct {
	entry ExportedFile
	body  string
}

// ExportDir writes each chapter (or each scene when ByScene is true) to its own
// Markdown file in OutDir while preserving *** scene breaks and [[entity|alias]] links.
func ExportDir(proj *storage.Project, opts ExportDirOptions) (ExportDirReport, error) {
	if strings.TrimSpace(opts.OutDir) == "" {
		return ExportDirReport{}, errors.New("edittools: export output directory is required")
	}
	allChapters, err := proj.LoadAllChapters()
	if err != nil {
		return ExportDirReport{}, fmt.Errorf("edittools: load chapters: %w", err)
	}
	chapters, err := FilterChapters(proj, allChapters, opts.Chapters)
	if err != nil {
		return ExportDirReport{}, err
	}

	pattern := resolveExportPattern(opts.Pattern, opts.ByScene)
	pending, err := buildPendingExports(chapters, opts.OutDir, pattern, opts.ByScene)
	if err != nil {
		return ExportDirReport{}, err
	}
	if !opts.DryRun {
		if err := writePendingExports(opts.OutDir, pending, opts.Overwrite); err != nil {
			return ExportDirReport{}, err
		}
	}

	rep := ExportDirReport{
		DryRun:     opts.DryRun,
		OutDir:     opts.OutDir,
		ByScene:    opts.ByScene,
		FilesCount: len(pending),
		Files:      make([]ExportedFile, 0, len(pending)),
	}
	for _, p := range pending {
		rep.Files = append(rep.Files, p.entry)
		rep.TotalWords += p.entry.Words
	}
	return rep, nil
}

func resolveExportPattern(pattern string, byScene bool) string {
	trimmed := strings.TrimSpace(pattern)
	if trimmed != "" {
		return trimmed
	}
	if byScene {
		return defaultExportScenePattern
	}
	return defaultExportChapterPattern
}

func buildPendingExports(
	chapters []core.Chapter,
	outDir, pattern string,
	byScene bool,
) ([]pendingExportWrite, error) {
	var pending []pendingExportWrite
	seenPaths := make(map[string]bool)
	for _, ch := range chapters {
		items, err := buildChapterExportItems(ch, outDir, pattern, byScene)
		if err != nil {
			return nil, err
		}
		for _, item := range items {
			if seenPaths[item.entry.Path] {
				return nil, fmt.Errorf("edittools: duplicate export path %q", item.entry.Path)
			}
			seenPaths[item.entry.Path] = true
			pending = append(pending, item)
		}
	}
	return pending, nil
}

func buildChapterExportItems(
	ch core.Chapter,
	outDir, pattern string,
	byScene bool,
) ([]pendingExportWrite, error) {
	if !byScene {
		md, err := storage.NEOHTMLToMarkdown(storage.RenderNEOHTML(ch.Scenes))
		if err != nil {
			return nil, fmt.Errorf("edittools: convert chapter %s to markdown: %w", ch.ID, err)
		}
		name := formatExportFileName(pattern, ch.Number, ch.ID)
		return []pendingExportWrite{{
			entry: ExportedFile{
				Path:       filepath.Join(outDir, name),
				TargetID:   ch.ID,
				ChapterNum: ch.Number,
				Words:      ch.WordCount,
			},
			body: ensureTrailingNewline(md),
		}}, nil
	}

	items := make([]pendingExportWrite, 0, len(ch.Scenes))
	for _, sc := range ch.Scenes {
		md, err := storage.NEOHTMLToMarkdown(storage.RenderNEOHTML([]core.Scene{sc}))
		if err != nil {
			return nil, fmt.Errorf("edittools: convert scene %s to markdown: %w", sc.ID, err)
		}
		name := formatExportFileName(pattern, sc.GlobalNum, sc.ID)
		items = append(items, pendingExportWrite{
			entry: ExportedFile{
				Path:       filepath.Join(outDir, name),
				TargetID:   sc.ID,
				ChapterNum: ch.Number,
				SceneNum:   sc.GlobalNum,
				Words:      sc.WordCount,
			},
			body: ensureTrailingNewline(md),
		})
	}
	return items, nil
}

func writePendingExports(outDir string, pending []pendingExportWrite, overwrite bool) error {
	if !overwrite {
		for _, p := range pending {
			if _, statErr := os.Stat(p.entry.Path); statErr == nil {
				return fmt.Errorf(
					"edittools: destination file %q already exists (use --overwrite to replace)",
					p.entry.Path,
				)
			}
		}
	}
	if err := os.MkdirAll(outDir, dirPerm); err != nil {
		return fmt.Errorf("edittools: create export dir %q: %w", outDir, err)
	}
	for _, p := range pending {
		if err := storage.WriteFileAtomic(p.entry.Path, []byte(p.body), filePerm); err != nil {
			return err
		}
	}
	return nil
}

func formatExportFileName(pattern string, num int, id string) string {
	if strings.Contains(pattern, "%s") {
		return fmt.Sprintf(pattern, id)
	}
	if strings.Contains(pattern, "%") {
		return fmt.Sprintf(pattern, num)
	}
	return fmt.Sprintf("%s-%02d.md", strings.TrimSuffix(pattern, ".md"), num)
}

func ensureTrailingNewline(s string) string {
	if s == "" || strings.HasSuffix(s, "\n") {
		return s
	}
	return s + "\n"
}

type syncTarget struct {
	filePath   string
	relName    string
	chapter    core.Chapter
	sceneIdx   int // -1 means whole chapter; >=0 means single scene in chapter
	newScenes  []core.Scene
	wordsAfter int
	changed    bool
}

// SyncDir imports Markdown files from SrcDir into matching chapters or scenes
// in a single snapshot-backed batch, skipping unchanged files when OnlyChanged is set.
func SyncDir(proj *storage.Project, opts SyncDirOptions) (SyncDirReport, error) {
	if strings.TrimSpace(opts.SrcDir) == "" {
		return SyncDirReport{}, errors.New("edittools: source directory is required")
	}
	glob := strings.TrimSpace(opts.Glob)
	if glob == "" {
		glob = defaultSyncGlob
	}
	entries, err := os.ReadDir(opts.SrcDir)
	if err != nil {
		return SyncDirReport{}, fmt.Errorf("edittools: read dir %q: %w", opts.SrcDir, err)
	}

	allChapters, err := proj.LoadAllChapters()
	if err != nil {
		return SyncDirReport{}, fmt.Errorf("edittools: load chapters: %w", err)
	}
	allowedChapters, err := resolveRuleChapterSet(proj, allChapters, opts.Chapters)
	if err != nil {
		return SyncDirReport{}, err
	}

	rep := SyncDirReport{
		DryRun: opts.DryRun,
		SrcDir: opts.SrcDir,
	}
	for _, ch := range allChapters {
		rep.TotalWordsBefore += ch.WordCount
	}

	targets, skipped, err := matchSyncFiles(opts.SrcDir, glob, entries, allChapters, allowedChapters)
	if err != nil {
		return SyncDirReport{}, err
	}
	rep.Skipped = skipped
	rep.Matched = len(targets)

	wordsDelta := 0
	dirtyCount := 0
	for i := range targets {
		t := &targets[i]
		beforeWords, status := evaluateSyncTarget(t, opts.OnlyChanged, opts.DryRun)
		if t.changed || !opts.OnlyChanged {
			dirtyCount++
			wordsDelta += t.wordsAfter - beforeWords
		}
		targetID := t.chapter.ID
		sceneNum := 0
		if t.sceneIdx >= 0 {
			targetID = t.chapter.Scenes[t.sceneIdx].ID
			sceneNum = t.chapter.Scenes[t.sceneIdx].GlobalNum
		}
		rep.Files = append(rep.Files, SyncedFile{
			File:        t.relName,
			TargetID:    targetID,
			ChapterNum:  t.chapter.Number,
			SceneNum:    sceneNum,
			Status:      status,
			WordsBefore: beforeWords,
			WordsAfter:  t.wordsAfter,
			WordsDelta:  t.wordsAfter - beforeWords,
		})
		if status == "unchanged" {
			rep.Unchanged++
		} else {
			rep.Updated++
		}
	}
	rep.TotalWordsAfter = rep.TotalWordsBefore + wordsDelta

	if opts.DryRun || dirtyCount == 0 {
		return rep, nil
	}

	snapName, err := commitSyncTargets(proj, targets, opts)
	if err != nil {
		return SyncDirReport{}, err
	}
	rep.Snapshot = snapName
	if total, rErr := proj.RecalcWordCount(); rErr == nil {
		rep.TotalWordsAfter = total
	}
	return rep, nil
}

func matchSyncFiles(
	srcDir, glob string,
	entries []os.DirEntry,
	chapters []core.Chapter,
	allowedChapters map[string]bool,
) ([]syncTarget, []string, error) {
	chByID := make(map[string]core.Chapter, len(chapters))
	sceneByID := make(map[string]struct {
		ch  core.Chapter
		idx int
	})
	for _, ch := range chapters {
		chByID[ch.ID] = ch
		for i, sc := range ch.Scenes {
			sceneByID[sc.ID] = struct {
				ch  core.Chapter
				idx int
			}{ch: ch, idx: i}
		}
	}

	var names []string
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		ok, err := filepath.Match(glob, e.Name())
		if err != nil {
			return nil, nil, fmt.Errorf("edittools: invalid glob %q: %w", glob, err)
		}
		if ok {
			names = append(names, e.Name())
		}
	}
	slices.Sort(names)

	var targets []syncTarget
	var skipped []string
	seenTarget := make(map[string]string)

	for _, name := range names {
		stem := strings.TrimSuffix(name, filepath.Ext(name))
		ch, sceneIdx, matched := resolveFileTarget(stem, chapters, chByID, sceneByID)
		if !matched {
			skipped = append(skipped, name)
			continue
		}
		if len(allowedChapters) > 0 && !allowedChapters[ch.ID] {
			continue
		}
		key := ch.ID
		if sceneIdx >= 0 {
			key = ch.Scenes[sceneIdx].ID
		}
		if prev, exists := seenTarget[key]; exists {
			return nil, nil, fmt.Errorf("edittools: files %q and %q both map to %s", prev, name, key)
		}
		seenTarget[key] = name
		fullPath := filepath.Join(srcDir, name)
		parsedScenes, words, err := parseMarkdownFileScenes(fullPath, ch.ID, ch.Number)
		if err != nil {
			return nil, nil, err
		}
		targets = append(targets, syncTarget{
			filePath:   fullPath,
			relName:    name,
			chapter:    ch,
			sceneIdx:   sceneIdx,
			newScenes:  parsedScenes,
			wordsAfter: words,
		})
	}
	return targets, skipped, nil
}

func resolveFileTarget(
	stem string,
	chapters []core.Chapter,
	chByID map[string]core.Chapter,
	sceneByID map[string]struct {
		ch  core.Chapter
		idx int
	},
) (core.Chapter, int, bool) {
	if scRef, ok := sceneByID[stem]; ok {
		return scRef.ch, scRef.idx, true
	}
	if ch, ok := chByID[stem]; ok {
		return ch, -1, true
	}
	if m := chapterNumPrefixRe.FindStringSubmatch(stem); len(m) == chapterPrefixMatchGroups {
		if num, err := strconv.Atoi(m[1]); err == nil && num >= 1 && num <= len(chapters) {
			return chapters[num-1], -1, true
		}
	}
	return core.Chapter{}, -1, false
}

func parseMarkdownFileScenes(path, chapterID string, chapterNum int) ([]core.Scene, int, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, 0, fmt.Errorf("edittools: read %q: %w", path, err)
	}
	htmlStr, err := storage.MarkdownToNEOHTML(string(raw))
	if err != nil {
		return nil, 0, fmt.Errorf("edittools: parse markdown %q: %w", path, err)
	}
	scenes, err := storage.ParseNEOHTML(chapterID, chapterNum, htmlStr)
	if err != nil {
		return nil, 0, fmt.Errorf("edittools: parse scenes %q: %w", path, err)
	}
	words := 0
	for _, sc := range scenes {
		words += sc.WordCount
	}
	return scenes, words, nil
}

func evaluateSyncTarget(t *syncTarget, onlyChanged, dryRun bool) (int, string) {
	var beforeHTML, afterHTML string
	beforeWords := t.chapter.WordCount
	if t.sceneIdx >= 0 {
		sc := t.chapter.Scenes[t.sceneIdx]
		beforeWords = sc.WordCount
		beforeHTML = storage.RenderNEOHTML([]core.Scene{sc})
		var mergedParas []core.Paragraph
		for _, ps := range t.newScenes {
			mergedParas = append(mergedParas, ps.Paragraphs...)
		}
		afterHTML = storage.RenderNEOHTML([]core.Scene{{
			ID:         sc.ID,
			Paragraphs: mergedParas,
		}})
	} else {
		beforeHTML = storage.RenderNEOHTML(t.chapter.Scenes)
		afterHTML = storage.RenderNEOHTML(t.newScenes)
	}
	t.changed = beforeHTML != afterHTML
	if !t.changed && onlyChanged {
		return beforeWords, "unchanged"
	}
	if dryRun {
		return beforeWords, "would_update"
	}
	return beforeWords, "updated"
}

func commitSyncTargets(proj *storage.Project, targets []syncTarget, opts SyncDirOptions) (string, error) {
	var snapName string
	if !opts.NoSnapshot {
		snap, err := snapshot.CreateSnapshot(proj, "pre-edit-sync")
		if err != nil {
			return "", fmt.Errorf("edittools: create pre-edit-sync snapshot: %w", err)
		}
		snapName = snap.Name
	}
	actor, mode := resolveAttributionActorMode(opts.IsAI)
	resolvedAuthor := attribution.ResolveAuthor(proj, opts.Author)

	for _, t := range targets {
		if !t.changed && opts.OnlyChanged {
			continue
		}
		if _, err := snapshot.SaveChapterVersion(proj, t.chapter.ID, "edit-sync"); err != nil {
			return snapName, fmt.Errorf("edittools: save version %s: %w", t.chapter.ID, err)
		}
		if err := writeOneSyncTarget(proj, t, resolvedAuthor, actor, mode); err != nil {
			return snapName, err
		}
	}
	return snapName, nil
}

func writeOneSyncTarget(
	proj *storage.Project,
	t syncTarget,
	resolvedAuthor, actor string,
	mode attribution.Mode,
) error {
	ch, err := proj.LoadChapter(t.chapter.ID, t.chapter.Number)
	if err != nil {
		return err
	}
	beforeByScene := make(map[string]string, len(ch.Scenes))
	for _, sc := range ch.Scenes {
		beforeByScene[sc.ID] = sc.PlainText
		_, _ = attribution.StampTargetUntrackedAsHuman(proj, sc.ID, sc.PlainText, resolvedAuthor)
	}

	scenesToSave := t.newScenes
	if t.sceneIdx >= 0 && t.sceneIdx < len(ch.Scenes) {
		var mergedParas []core.Paragraph
		for _, ps := range t.newScenes {
			mergedParas = append(mergedParas, ps.Paragraphs...)
		}
		ch.Scenes[t.sceneIdx].Paragraphs = mergedParas
		scenesToSave = ch.Scenes
	}

	if _, err := proj.SaveChapter(ch.ID, scenesToSave); err != nil {
		return fmt.Errorf("edittools: save chapter %s: %w", ch.ID, err)
	}
	if reloaded, rErr := proj.LoadChapter(ch.ID, ch.Number); rErr == nil {
		for _, sc := range reloaded.Scenes {
			_, _ = attribution.RecordDiff(
				proj, sc.ID, beforeByScene[sc.ID], sc.PlainText,
				resolvedAuthor, actor, mode,
			)
		}
	}
	return nil
}

// FormatExportDirText renders an ExportDirReport for terminal output.
func FormatExportDirText(rep ExportDirReport) string {
	var sb strings.Builder
	mode := "exported"
	if rep.DryRun {
		mode = modeDryRun
	}
	unit := "chapter(s)"
	if rep.ByScene {
		unit = "scene(s)"
	}
	fmt.Fprintf(&sb, "# Export Dir (%s): %d %s (%d words) -> %s\n",
		mode, rep.FilesCount, unit, rep.TotalWords, rep.OutDir)
	for _, f := range rep.Files {
		fmt.Fprintf(&sb, "- %s (%s, %d words)\n", filepath.Base(f.Path), f.TargetID, f.Words)
	}
	return sb.String()
}

// FormatSyncDirText renders a SyncDirReport for terminal output.
func FormatSyncDirText(rep SyncDirReport) string {
	var sb strings.Builder
	mode := "synced"
	if rep.DryRun {
		mode = modeDryRun
	}
	fmt.Fprintf(
		&sb,
		"# Sync Dir (%s): matched=%d updated=%d unchanged=%d skipped=%d | words %d -> %d (%+d)\n",
		mode,
		rep.Matched,
		rep.Updated,
		rep.Unchanged,
		len(rep.Skipped),
		rep.TotalWordsBefore,
		rep.TotalWordsAfter,
		rep.TotalWordsAfter-rep.TotalWordsBefore,
	)
	if rep.Snapshot != "" {
		fmt.Fprintf(&sb, "Snapshot: %s\n", rep.Snapshot)
	}
	for _, f := range rep.Files {
		fmt.Fprintf(&sb, "- [%s] %s -> ch%d (%s): %d -> %d (%+d)\n",
			f.Status, f.File, f.ChapterNum, f.TargetID, f.WordsBefore, f.WordsAfter, f.WordsDelta)
	}
	if len(rep.Skipped) > 0 {
		fmt.Fprintf(&sb, "Skipped unmatched files: %s\n", strings.Join(rep.Skipped, ", "))
	}
	return sb.String()
}
