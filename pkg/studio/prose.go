package studio

import (
	"slices"
	"strings"

	lipgloss "charm.land/lipgloss/v2"

	"github.com/darkliquid/novel/pkg/bible"
	"github.com/darkliquid/novel/pkg/core"
	"github.com/darkliquid/novel/pkg/linker"
	"github.com/darkliquid/novel/pkg/lofi"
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
	MaskSpansByPara  map[int][]lofi.ByteSpan
	HighlightText    string
	DiffTokensByPara [][]DiffToken
	RemovedStyle     lipgloss.Style
	SelectedRange    [2]int
	HasSelectedRange bool
}

type proseBlockOpts struct {
	Paragraph     core.Paragraph
	Active        bool
	Selected      bool
	ProseWidth    int
	Mentions      []linker.Mention
	MaskSpans     []lofi.ByteSpan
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
	if opts.Active || opts.Selected {
		gutter = pal.cursorBar.Render("▌ ")
		proseStyle = pal.proseActive
	}
	w := max(1, opts.ProseWidth)
	var body string
	if opts.UseDiff {
		wrapped := wrapStyledDiffTokens(opts.DiffTokens, proseStyle, opts.RemovedStyle, "", w)
		body = strings.Join(wrapped, "\n")
	} else {
		var renderedText string
		if len(opts.MaskSpans) > 0 {
			renderedText = renderFilteredParagraphText(pal, opts.Paragraph.PlainText, opts.Mentions, opts.MaskSpans)
		} else {
			renderedText = renderStyledParagraphText(pal, proseStyle, opts.Paragraph, opts.Mentions)
		}
		if opts.HighlightText != "" &&
			strings.Contains(strings.ToLower(opts.Paragraph.PlainText), strings.ToLower(opts.HighlightText)) {
			renderedText = pal.selectedRow.Render("★ ") + renderedText
		}
		body = proseStyle.Width(w).Render(renderedText)
	}
	joined := strings.TrimRight(lipgloss.JoinHorizontal(lipgloss.Top, gutter, body), "\n")
	lines := strings.Split(joined, "\n")
	if opts.Selected {
		rowW := w + proseGutterWidth
		for i, line := range lines {
			lines[i] = paintSurfaceRow(line, pal.colors.BgSelected, rowW)
		}
	}
	return lines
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
		selected := opts.HasSelectedRange && i >= opts.SelectedRange[0] && i <= opts.SelectedRange[1]
		startLine := len(allLines)
		pLines := renderProseParagraphBlock(pal, proseBlockOpts{
			Paragraph:     p,
			Active:        opts.ActiveIdx >= 0 && i == opts.ActiveIdx,
			Selected:      selected,
			ProseWidth:    opts.ProseWidth,
			Mentions:      opts.MentionsByPara[i],
			MaskSpans:     opts.MaskSpansByPara[i],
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

type filteredSpan struct {
	start    int
	end      int
	isMask   bool
	noteType core.NoteType
}

func renderFilteredParagraphText(
	pal studioPalette,
	plain string,
	mentions []linker.Mention,
	maskSpans []lofi.ByteSpan,
) string {
	n := len(plain)
	if n == 0 {
		return ""
	}
	spans := collectFilteredSpans(n, mentions, maskSpans)
	if len(spans) == 0 {
		return plain
	}
	var sb strings.Builder
	cursor := 0
	for _, sp := range spans {
		if sp.start < cursor || sp.end > n || sp.start >= sp.end {
			continue
		}
		if sp.start > cursor {
			sb.WriteString(plain[cursor:sp.start])
		}
		seg := plain[sp.start:sp.end]
		if sp.isMask {
			sb.WriteString(pal.muted.Render(seg))
		} else {
			sb.WriteString(styleMentionSurface(pal, seg, sp.noteType, false, false))
		}
		cursor = sp.end
	}
	if cursor < n {
		sb.WriteString(plain[cursor:])
	}
	return sb.String()
}

func collectFilteredSpans(
	textLen int,
	mentions []linker.Mention,
	maskSpans []lofi.ByteSpan,
) []filteredSpan {
	spans := make([]filteredSpan, 0, len(mentions)+len(maskSpans))
	mentionRanges := make([]lofi.ByteSpan, 0, len(mentions))
	for _, m := range mentions {
		start := max(0, m.StartByte)
		end := min(textLen, m.EndByte)
		if start >= end {
			continue
		}
		spans = append(spans, filteredSpan{start: start, end: end, noteType: m.NoteType})
		mentionRanges = append(mentionRanges, lofi.ByteSpan{Start: start, End: end})
	}
	for _, ms := range maskSpans {
		start := max(0, ms.Start)
		end := min(textLen, ms.End)
		if start >= end || overlapsByteSpans(start, end, mentionRanges) {
			continue
		}
		spans = append(spans, filteredSpan{start: start, end: end, isMask: true})
	}
	slices.SortFunc(spans, func(a, b filteredSpan) int {
		if a.start != b.start {
			return a.start - b.start
		}
		if a.isMask != b.isMask {
			if !a.isMask {
				return -1
			}
			return 1
		}
		return a.end - b.end
	})
	return spans
}

func overlapsByteSpans(start, end int, ranges []lofi.ByteSpan) bool {
	for _, r := range ranges {
		if start < r.End && end > r.Start {
			return true
		}
	}
	return false
}
