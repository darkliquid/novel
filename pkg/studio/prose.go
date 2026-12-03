package studio

import (
	"strings"

	lipgloss "charm.land/lipgloss/v2"

	"github.com/darkliquid/novel/pkg/bible"
	"github.com/darkliquid/novel/pkg/core"
	"github.com/darkliquid/novel/pkg/linker"
)

type paraLineSpan struct {
	ParaIdx   int
	StartLine int
	EndLine   int
}

type proseBuildOpts struct {
	Paragraphs []core.Paragraph
	ActiveIdx  int
	ProseWidth int
	// MentionsByPara maps 0-based paragraph slice indices to resolved entity mentions.
	MentionsByPara   map[int][]linker.Mention
	HighlightText    string
	DiffTokensByPara [][]DiffToken
	RemovedStyle     lipgloss.Style
}

type proseBlockOpts struct {
	Paragraph     core.Paragraph
	Active        bool
	ProseWidth    int
	Mentions      []linker.Mention
	HighlightText string
	UseDiff       bool
	DiffTokens    []DiffToken
	RemovedStyle  lipgloss.Style
}

func findParaAtLine(spans []paraLineSpan, lineIdx int) (int, bool) {
	if lineIdx < 0 {
		return 0, false
	}
	for _, sp := range spans {
		if lineIdx >= sp.StartLine && lineIdx < sp.EndLine {
			return sp.ParaIdx, true
		}
	}
	return 0, false
}

// resolveBaselineMentions lazily scans paragraphs for Story Bible mentions,
// keying results strictly by 0-based slice index.
func resolveBaselineMentions(
	g *bible.Graph,
	gz *linker.Gazetteer,
	paras []core.Paragraph,
) map[int][]linker.Mention {
	if len(paras) == 0 {
		return nil
	}
	if gz == nil {
		if g == nil || len(g.Notes) == 0 {
			return nil
		}
		gz = linker.NewGazetteer(g)
	}
	out := make(map[int][]linker.Mention)
	for i, p := range paras {
		ms := gz.ScanParagraph(p, nil)
		if len(ms) == 0 {
			continue
		}
		out[i] = ms
	}
	return out
}

func renderProseParagraphBlock(pal studioPalette, opts proseBlockOpts) []string {
	gutter := "  "
	proseStyle := pal.prose
	if opts.Active {
		gutter = pal.cursorBar.Render("▌ ")
		proseStyle = pal.proseActive
	}
	w := max(1, opts.ProseWidth)
	var body string
	if opts.UseDiff {
		wrapped := wrapStyledDiffTokens(opts.DiffTokens, proseStyle, opts.RemovedStyle, "", w)
		body = strings.Join(wrapped, "\n")
	} else {
		renderedText := renderStyledParagraphText(pal, proseStyle, opts.Paragraph, opts.Mentions)
		if opts.HighlightText != "" &&
			strings.Contains(strings.ToLower(opts.Paragraph.PlainText), strings.ToLower(opts.HighlightText)) {
			renderedText = pal.selectedRow.Render("★ ") + renderedText
		}
		body = proseStyle.Width(w).Render(renderedText)
	}
	joined := strings.TrimRight(lipgloss.JoinHorizontal(lipgloss.Top, gutter, body), "\n")
	return strings.Split(joined, "\n")
}

func buildProseParagraphLines(pal studioPalette, opts proseBuildOpts) ([]string, []paraLineSpan) {
	if len(opts.Paragraphs) == 0 {
		return nil, nil
	}
	var allLines []string
	spans := make([]paraLineSpan, 0, len(opts.Paragraphs))
	for i, p := range opts.Paragraphs {
		if i > 0 {
			allLines = append(allLines, "")
		}
		useDiff := opts.DiffTokensByPara != nil && i < len(opts.DiffTokensByPara)
		var diffTokens []DiffToken
		if useDiff {
			diffTokens = opts.DiffTokensByPara[i]
		}
		startLine := len(allLines)
		pLines := renderProseParagraphBlock(pal, proseBlockOpts{
			Paragraph:     p,
			Active:        opts.ActiveIdx >= 0 && i == opts.ActiveIdx,
			ProseWidth:    opts.ProseWidth,
			Mentions:      opts.MentionsByPara[i],
			HighlightText: opts.HighlightText,
			UseDiff:       useDiff,
			DiffTokens:    diffTokens,
			RemovedStyle:  opts.RemovedStyle,
		})
		allLines = append(allLines, pLines...)
		spans = append(spans, paraLineSpan{
			ParaIdx:   i,
			StartLine: startLine,
			EndLine:   len(allLines),
		})
	}
	return allLines, spans
}
