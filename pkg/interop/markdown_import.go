package interop

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/darkliquid/novel/pkg/core"
	"github.com/darkliquid/novel/pkg/storage"
)

// ImportOptions configures Markdown and EPUB project imports.
type ImportOptions struct {
	Title          string
	Author         string
	DeriveBible    bool
	MinMentions    int
	AutoLinkProse  bool
	PopulateSheets bool
	UseNER         bool
}

type parsedChapterSection struct {
	title    string
	markdown string
}

// ImportMarkdownFile imports a single monolithic Markdown manuscript, splits it
// into ordered chapters (# or ## headings) and scenes (horizontal breaks), creates
// a NEO-compatible project at dstDir, and optionally derives the Story Bible graph.
func ImportMarkdownFile(srcPath, dstDir string, opts ImportOptions) (*storage.Project, ImportResult, error) {
	rawBytes, err := os.ReadFile(srcPath)
	if err != nil {
		return nil, ImportResult{}, fmt.Errorf("interop: read markdown %q: %w", srcPath, err)
	}
	text := strings.ReplaceAll(string(rawBytes), "\r\n", "\n")
	metaTitle, metaAuthor, body := stripMarkdownFrontmatter(text)

	title, chapters := splitMarkdownIntoChapters(body)
	if opts.Title != "" {
		title = opts.Title
	} else if title == "" && metaTitle != "" {
		title = metaTitle
	}
	if title == "" {
		base := filepath.Base(srcPath)
		title = strings.TrimSuffix(base, filepath.Ext(base))
	}
	author := opts.Author
	if author == "" {
		author = metaAuthor
	}

	return populateImportedMarkdownChapters(dstDir, title, author, chapters, opts)
}

func populateImportedMarkdownChapters(
	dstDir, title, author string,
	sections []parsedChapterSection,
	opts ImportOptions,
) (*storage.Project, ImportResult, error) {
	proj, err := storage.InitProject(dstDir, title, author, core.ProseFormatNEOHTML)
	if err != nil {
		return nil, ImportResult{}, err
	}
	clearDefaultChapter(proj)

	totalScenes := 0
	for chIdx, sec := range sections {
		chID := fmt.Sprintf("ch-%02d", chIdx+1)
		chTitle := strings.TrimSpace(sec.title)
		if chTitle == "" {
			chTitle = fmt.Sprintf("Chapter %d", chIdx+1)
		}
		proj.Manifest.ChapterOrder = append(proj.Manifest.ChapterOrder, chID)
		proj.Manifest.ChapterTitles[chID] = chTitle
		proj.Manifest.ChapterNotes[chID] = ""

		sceneChunks := splitMarkdownSceneChunks(sec.markdown)
		chScenes := make([]core.Scene, 0, len(sceneChunks))
		for sIdx, chunk := range sceneChunks {
			totalScenes++
			sc, sErr := markdownChunkToScene(chID, chIdx+1, sIdx+1, totalScenes, chunk)
			if sErr != nil {
				return nil, ImportResult{}, sErr
			}
			chScenes = append(chScenes, sc)
		}
		if _, err := proj.SaveChapter(chID, chScenes); err != nil {
			return nil, ImportResult{}, err
		}
	}

	if err := proj.SaveManifest(); err != nil {
		return nil, ImportResult{}, err
	}
	if _, err := proj.RecalcWordCount(); err != nil {
		return nil, ImportResult{}, err
	}

	res := ImportResult{
		Chapters: len(sections),
		Scenes:   totalScenes,
	}
	if opts.DeriveBible {
		dRes, dErr := DeriveBibleAndLinks(proj, DeriveOptions{
			MinMentions:    opts.MinMentions,
			AutoLinkProse:  opts.AutoLinkProse,
			PopulateSheets: opts.PopulateSheets,
			UseNER:         opts.UseNER,
		})
		if dErr != nil {
			return nil, ImportResult{}, dErr
		}
		res.Notes = dRes.NotesCreated
		res.Edges = dRes.EdgesCreated
	}
	return proj, res, nil
}

func markdownChunkToScene(chID string, chNum, sceneInChap, globalNum int, chunk string) (core.Scene, error) {
	htmlStr, err := storage.MarkdownToNEOHTML(chunk)
	if err != nil {
		return core.Scene{}, err
	}
	parsed, err := storage.ParseNEOHTML(chID, chNum, htmlStr)
	if err != nil {
		return core.Scene{}, err
	}
	sc := core.Scene{
		ID:          fmt.Sprintf("%s#s%d", chID, sceneInChap),
		ChapterID:   chID,
		ChapterNum:  chNum,
		SceneInChap: sceneInChap,
		GlobalNum:   globalNum,
	}
	if len(parsed) > 0 {
		sc.Paragraphs = parsed[0].Paragraphs
		sc.WordCount = parsed[0].WordCount
		sc.PlainText = parsed[0].PlainText
		sc.HTML = parsed[0].HTML
	}
	return sc, nil
}

func stripMarkdownFrontmatter(text string) (string, string, string) {
	if !strings.HasPrefix(text, "---\n") {
		return "", "", text
	}
	rest := text[len("---\n"):]
	fm, body, ok := strings.Cut(rest, "\n---\n")
	if !ok {
		return "", "", text
	}
	var title, author string
	for line := range strings.SplitSeq(fm, "\n") {
		k, v, found := strings.Cut(line, ":")
		if !found {
			continue
		}
		val := strings.Trim(strings.TrimSpace(v), `"'`)
		switch strings.ToLower(strings.TrimSpace(k)) {
		case "title":
			title = val
		case "author":
			author = val
		}
	}
	return title, author, body
}

func splitMarkdownIntoChapters(body string) (string, []parsedChapterSection) {
	lines := strings.Split(body, "\n")
	h1Count, h2Count := countHeadingLevels(lines)
	splitPrefix := "## "
	if h1Count > 1 || h2Count == 0 {
		splitPrefix = "# "
	}

	var bookTitle string
	var sections []parsedChapterSection
	var curTitle string
	var curBuf []string

	flush := func() {
		joined := strings.TrimSpace(strings.Join(curBuf, "\n"))
		if curTitle != "" || joined != "" {
			sections = append(sections, parsedChapterSection{title: curTitle, markdown: joined})
		}
		curBuf = nil
	}

	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if splitPrefix == "## " && strings.HasPrefix(trimmed, "# ") && !strings.HasPrefix(trimmed, "## ") {
			if bookTitle == "" {
				bookTitle = strings.TrimSpace(strings.TrimPrefix(trimmed, "# "))
			}
			continue
		}
		if strings.HasPrefix(trimmed, splitPrefix) {
			flush()
			curTitle = strings.TrimSpace(strings.TrimPrefix(trimmed, splitPrefix))
			continue
		}
		curBuf = append(curBuf, line)
	}
	flush()

	if len(sections) == 0 {
		sections = []parsedChapterSection{{title: "Chapter 1", markdown: strings.TrimSpace(body)}}
	}
	return bookTitle, sections
}

func countHeadingLevels(lines []string) (int, int) {
	h1, h2 := 0, 0
	for _, line := range lines {
		t := strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(t, "## "):
			h2++
		case strings.HasPrefix(t, "# "):
			h1++
		}
	}
	return h1, h2
}

func splitMarkdownSceneChunks(md string) []string {
	var chunks []string
	var cur []string
	for line := range strings.SplitSeq(md, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "***" || trimmed == "* * *" || trimmed == "---" || trimmed == "___" {
			if joined := strings.TrimSpace(strings.Join(cur, "\n")); joined != "" {
				chunks = append(chunks, joined)
			}
			cur = nil
			continue
		}
		cur = append(cur, line)
	}
	if joined := strings.TrimSpace(strings.Join(cur, "\n")); joined != "" {
		chunks = append(chunks, joined)
	}
	if len(chunks) == 0 {
		return []string{""}
	}
	return chunks
}
