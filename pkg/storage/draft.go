package storage

import (
	"strings"

	"github.com/darkliquid/novel/pkg/core"
)

const (
	draftSceneBlankLines   = 2 // \n\n\n (2 consecutive blank lines).
	draftChapterBlankLines = 3 // \n\n\n\n (3+ consecutive blank lines).
)

// DraftBreakKind classifies an inline break inside an interactive drafting buffer.
type DraftBreakKind int

const (
	DraftBreakNone DraftBreakKind = iota
	DraftBreakScene
	DraftBreakChapter
)

// DraftBreakAnnotation records a logical line index where a blank-line scene or chapter
// break occurs so interactive editors can render a subtle ghost divider on that blank row.
type DraftBreakAnnotation struct {
	Line  int
	Kind  DraftBreakKind
	Title string
}

// DraftBreakSummary summarizes structural splits detected in a live drafting buffer.
type DraftBreakSummary struct {
	ExtraScenes         int
	ExtraChapters       int
	LeadingChapterTitle string
	Annotations         []DraftBreakAnnotation
}

// DraftScene holds one parsed scene block from an interactive drafting buffer.
type DraftScene struct {
	Title      string
	Paragraphs []core.Paragraph
}

// DraftChapter holds one parsed chapter block and its ordered scenes.
type DraftChapter struct {
	Title            string
	HasExplicitTitle bool
	Scenes           []DraftScene
}

type rawDraftScene struct {
	title string
	lines []string
}

type rawDraftChapter struct {
	title            string
	hasExplicitTitle bool
	scenes           []rawDraftScene
}

type draftScanState struct {
	chapters     []rawDraftChapter
	annotations  []DraftBreakAnnotation
	hasContent   bool
	pendingBreak DraftBreakKind
	blankStart   int
	blankRun     int
}

// ParseDraftBlocks parses an interactive drafting buffer supporting both NEO blank-line
// breaks (\n\n = paragraph, \n\n\n = scene break, \n\n\n\n+ = chapter break) and explicit
// Markdown markers (*** / --- / ___ = scene break, # Title = chapter break, ## Title = scene title).
func ParseDraftBlocks(raw string) ([]DraftChapter, error) {
	st := scanDraftStructure(raw)
	if !st.hasContent {
		return nil, nil
	}

	out := make([]DraftChapter, 0, len(st.chapters))
	for _, rc := range st.chapters {
		dc := DraftChapter{
			Title:            rc.title,
			HasExplicitTitle: rc.hasExplicitTitle,
			Scenes:           make([]DraftScene, 0, len(rc.scenes)),
		}
		for _, rs := range rc.scenes {
			md := strings.TrimSpace(strings.Join(rs.lines, "\n"))
			var paras []core.Paragraph
			if md != "" {
				var err error
				paras, err = ParseMarkdownParagraphs(md)
				if err != nil {
					return nil, err
				}
			}
			dc.Scenes = append(dc.Scenes, DraftScene{
				Title:      rs.title,
				Paragraphs: paras,
			})
		}
		out = append(out, dc)
	}
	return out, nil
}

// InspectDraftBreaks performs a fast single-pass scan of a live drafting buffer
// (without HTML/Markdown compilation) to compute live break counts and ghost-divider rows.
func InspectDraftBreaks(raw string) DraftBreakSummary {
	st := scanDraftStructure(raw)
	summary := DraftBreakSummary{
		Annotations: st.annotations,
	}
	if len(st.chapters) > 0 && st.chapters[0].hasExplicitTitle {
		summary.LeadingChapterTitle = st.chapters[0].title
	}
	if len(st.chapters) > 1 {
		summary.ExtraChapters = len(st.chapters) - 1
	}
	totalScenes := 0
	for _, rc := range st.chapters {
		totalScenes += len(rc.scenes)
	}
	if totalScenes > 1 {
		summary.ExtraScenes = max(0, totalScenes-1-summary.ExtraChapters)
	}
	return summary
}

func scanDraftStructure(raw string) draftScanState {
	norm := strings.ReplaceAll(strings.ReplaceAll(raw, "\r\n", "\n"), "\r", "\n")
	lines := strings.Split(norm, "\n")

	st := draftScanState{
		chapters: []rawDraftChapter{{scenes: []rawDraftScene{{}}}},
	}
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			if st.blankRun == 0 {
				st.blankStart = i
			}
			st.blankRun++
			continue
		}
		st.consumeNonBlankLine(line, trimmed)
	}
	if st.pendingBreak != DraftBreakNone && st.hasContent {
		st.applyPendingExplicitBreak()
	}
	return st
}

func (st *draftScanState) consumeNonBlankLine(line, trimmed string) {
	blankBreak := blankRunToBreakKind(st.blankRun)
	blankAnnotLine := blankBreakAnnotationLine(st.blankStart, st.blankRun, blankBreak)
	prevBlankRun := st.blankRun
	st.blankRun = 0

	if title, ok := parseChapterHeading(trimmed); ok {
		st.handleChapterHeading(title, blankBreak, blankAnnotLine)
		return
	}
	if isDraftSceneBreakMarker(trimmed) {
		if st.hasContent {
			st.pendingBreak = max(st.pendingBreak, max(blankBreak, DraftBreakScene))
		}
		return
	}

	effectiveBreak := max(st.pendingBreak, blankBreak)
	fromBlankOnly := st.pendingBreak == DraftBreakNone && blankBreak != DraftBreakNone
	st.pendingBreak = DraftBreakNone

	if st.hasContent && effectiveBreak != DraftBreakNone {
		if fromBlankOnly {
			st.annotations = append(st.annotations, DraftBreakAnnotation{
				Line: blankAnnotLine,
				Kind: effectiveBreak,
			})
		}
		st.openNextUnit(effectiveBreak, "", false)
	} else if st.hasContent && prevBlankRun == 1 && !st.currentSceneHasNoLines() {
		st.appendLineToCurrentScene("")
	}

	if scTitle, ok := parseSceneHeading(trimmed); ok && st.currentSceneCanTakeTitle() {
		st.currentScene().title = scTitle
		st.hasContent = true
		return
	}
	st.appendLineToCurrentScene(line)
	st.hasContent = true
}

func (st *draftScanState) handleChapterHeading(title string, blankBreak DraftBreakKind, blankAnnotLine int) {
	if !st.hasContent {
		curCh := st.currentChapter()
		curCh.title = title
		curCh.hasExplicitTitle = true
		st.hasContent = true
		st.pendingBreak = DraftBreakNone
		return
	}
	if st.pendingBreak == DraftBreakNone && blankBreak == DraftBreakChapter {
		st.annotations = append(st.annotations, DraftBreakAnnotation{
			Line:  blankAnnotLine,
			Kind:  DraftBreakChapter,
			Title: title,
		})
	}
	st.pendingBreak = DraftBreakNone
	st.openNextUnit(DraftBreakChapter, title, true)
	st.hasContent = true
}

func (st *draftScanState) applyPendingExplicitBreak() {
	switch st.pendingBreak {
	case DraftBreakChapter:
		st.openNextUnit(DraftBreakChapter, "", false)
	case DraftBreakScene:
		st.openNextUnit(DraftBreakScene, "", false)
	case DraftBreakNone:
		// No pending explicit break.
	}
	st.pendingBreak = DraftBreakNone
}

func (st *draftScanState) openNextUnit(kind DraftBreakKind, title string, explicitTitle bool) {
	switch kind {
	case DraftBreakChapter:
		st.chapters = append(st.chapters, rawDraftChapter{
			title:            title,
			hasExplicitTitle: explicitTitle,
			scenes:           []rawDraftScene{{}},
		})
	case DraftBreakScene:
		curCh := st.currentChapter()
		curCh.scenes = append(curCh.scenes, rawDraftScene{})
	case DraftBreakNone:
		// No structural split.
	}
}

func (st *draftScanState) currentChapter() *rawDraftChapter {
	return &st.chapters[len(st.chapters)-1]
}

func (st *draftScanState) currentScene() *rawDraftScene {
	curCh := st.currentChapter()
	return &curCh.scenes[len(curCh.scenes)-1]
}

func (st *draftScanState) currentSceneHasNoLines() bool {
	return len(st.currentScene().lines) == 0
}

func (st *draftScanState) currentSceneCanTakeTitle() bool {
	curSc := st.currentScene()
	return len(curSc.lines) == 0 && curSc.title == ""
}

func (st *draftScanState) appendLineToCurrentScene(line string) {
	curSc := st.currentScene()
	curSc.lines = append(curSc.lines, line)
}

func blankRunToBreakKind(blankRun int) DraftBreakKind {
	switch {
	case blankRun >= draftChapterBlankLines:
		return DraftBreakChapter
	case blankRun == draftSceneBlankLines:
		return DraftBreakScene
	default:
		return DraftBreakNone
	}
}

func blankBreakAnnotationLine(blankStart, blankRun int, kind DraftBreakKind) int {
	switch kind {
	case DraftBreakChapter:
		return blankStart + draftChapterBlankLines - 1
	case DraftBreakScene:
		return blankStart + draftSceneBlankLines - 1
	case DraftBreakNone:
		return blankStart + blankRun - 1
	}
	return blankStart + blankRun - 1
}

func parseChapterHeading(trimmed string) (string, bool) {
	rest, ok := strings.CutPrefix(trimmed, "# ")
	if !ok {
		return "", false
	}
	title := strings.TrimSpace(rest)
	if title == "" {
		return "", false
	}
	return title, true
}

func parseSceneHeading(trimmed string) (string, bool) {
	rest, ok := strings.CutPrefix(trimmed, "## ")
	if !ok {
		return "", false
	}
	title := strings.TrimSpace(rest)
	if title == "" {
		return "", false
	}
	return title, true
}

func isDraftSceneBreakMarker(trimmed string) bool {
	return trimmed == "***" || trimmed == "* * *" || trimmed == "---" || trimmed == "___"
}
