package lofi

import (
	"context"
	"slices"
	"strings"

	"github.com/darkliquid/novel/pkg/beats"
	"github.com/darkliquid/novel/pkg/linker"
	"github.com/darkliquid/novel/pkg/nlp"
)

const beatBullet = "• "

func transformBeats(
	tagged nlp.TaggedParagraph,
	mentions []linker.Mention,
	summarizer beats.Summarizer,
) Result {
	in := beats.BuildParagraphInput(tagged, mentions, nil)
	if summarizer == nil {
		summarizer = beats.NewHeuristicSummarizer(beats.Config{})
	}
	if detailed, ok := summarizer.(beats.DetailedSummarizer); ok {
		res, err := detailed.SummarizeDetailed(context.Background(), in)
		if err == nil {
			return formatDetailedBeats(res)
		}
	}
	res, err := summarizer.Summarize(context.Background(), in)
	if err != nil {
		return formatFallbackBeats()
	}
	return formatPlainBeats(res.Beats, mentions)
}

func formatDetailedBeats(res beats.DetailedResult) Result {
	if len(res.Rendered) == 0 {
		return formatFallbackBeats()
	}

	var buf strings.Builder
	var outMentions []linker.Mention
	maskSpans := make([]ByteSpan, 0, len(res.Rendered))

	for i, line := range res.Rendered {
		if i > 0 {
			buf.WriteByte('\n')
		}
		bStart := buf.Len()
		buf.WriteString(beatBullet)
		maskSpans = append(maskSpans, ByteSpan{Start: bStart, End: buf.Len()})

		for j, piece := range line.Pieces {
			if j > 0 && !piece.NoLeadingSpace && !isAttachedBeatSuffix(piece.Text) {
				buf.WriteByte(' ')
			}
			pStart := buf.Len()
			buf.WriteString(piece.Text)
			pEnd := buf.Len()

			if piece.IsSeparator {
				maskSpans = append(maskSpans, ByteSpan{Start: pStart, End: pEnd})
			}
			if piece.Mention != nil {
				m := *piece.Mention
				m.StartByte = pStart
				m.EndByte = pEnd
				m.Candidates = slices.Clone(m.Candidates)
				outMentions = append(outMentions, m)
			}
			for _, im := range piece.InnerMentions {
				offset := pStart - piece.OrigStart
				m := im
				m.StartByte = im.StartByte + offset
				m.EndByte = im.EndByte + offset
				m.Candidates = slices.Clone(m.Candidates)
				outMentions = append(outMentions, m)
			}
		}
	}

	return Result{
		Text:      buf.String(),
		Mentions:  outMentions,
		MaskSpans: maskSpans,
	}
}

func formatPlainBeats(lines []string, mentions []linker.Mention) Result {
	if len(lines) == 0 {
		return formatFallbackBeats()
	}

	var buf strings.Builder
	var outMentions []linker.Mention
	maskSpans := make([]ByteSpan, 0, len(lines))

	for i, raw := range lines {
		clean := strings.TrimSpace(raw)
		if clean == "" {
			continue
		}
		if buf.Len() > 0 {
			buf.WriteByte('\n')
		}
		bStart := buf.Len()
		buf.WriteString(beatBullet)
		maskSpans = append(maskSpans, ByteSpan{Start: bStart, End: buf.Len()})

		lineStart := buf.Len()
		buf.WriteString(clean)
		if sepIdx := strings.Index(clean, " — "); sepIdx >= 0 {
			maskSpans = append(maskSpans, ByteSpan{
				Start: lineStart + sepIdx,
				End:   lineStart + sepIdx + len(" — "),
			})
		}
		outMentions = appendMatchedLineMentions(outMentions, clean, lineStart, mentions)
		_ = i
	}
	if buf.Len() == 0 {
		return formatFallbackBeats()
	}
	return Result{
		Text:      buf.String(),
		Mentions:  outMentions,
		MaskSpans: maskSpans,
	}
}

func appendMatchedLineMentions(
	out []linker.Mention,
	line string,
	lineStart int,
	mentions []linker.Mention,
) []linker.Mention {
	if len(mentions) == 0 {
		return out
	}
	cursor := 0
	for _, m := range mentions {
		if m.Surface == "" {
			continue
		}
		idx := strings.Index(line[cursor:], m.Surface)
		if idx < 0 {
			continue
		}
		abs := lineStart + cursor + idx
		remapped := m
		remapped.StartByte = abs
		remapped.EndByte = abs + len(m.Surface)
		remapped.Candidates = slices.Clone(m.Candidates)
		out = append(out, remapped)
		cursor += idx + len(m.Surface)
	}
	return out
}

func formatFallbackBeats() Result {
	fallback := beatBullet + collapsedMarker
	return Result{
		Text: fallback,
		MaskSpans: []ByteSpan{
			{Start: 0, End: len(beatBullet)},
			{Start: len(beatBullet), End: len(fallback)},
		},
	}
}

func isAttachedBeatSuffix(s string) bool {
	if s == "" {
		return false
	}
	lower := strings.ToLower(s)
	if lower == "n't" || lower == "n’t" {
		return true
	}
	return strings.HasPrefix(s, "'") || strings.HasPrefix(s, "’")
}
