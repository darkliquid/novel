package studio

import (
	"strings"
	"testing"

	lipgloss "charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/darkliquid/novel/pkg/bible"
	"github.com/darkliquid/novel/pkg/core"
	"github.com/darkliquid/novel/pkg/linker"
)

func assertWrappedParaGutterAndWidth(
	t *testing.T,
	label string,
	paraLines []string,
	active bool,
	proseWidth int,
	wantMultiLine bool,
) {
	t.Helper()
	if len(paraLines) == 0 {
		t.Fatalf("%s: expected at least 1 line", label)
	}
	if wantMultiLine && len(paraLines) < 2 {
		t.Fatalf("%s: expected wrapped multi-line output, got %d line(s)", label, len(paraLines))
	}
	maxW := max(1, proseWidth) + proseGutterWidth
	for i, line := range paraLines {
		plain := ansi.Strip(line)
		if active && i == 0 {
			if !strings.HasPrefix(plain, "▌ ") {
				t.Fatalf("%s line 0: expected active gutter %q, got %q", label, "▌ ", plain)
			}
		} else {
			if !strings.HasPrefix(plain, "  ") {
				t.Fatalf("%s line %d: expected two-space gutter, got %q", label, i, plain)
			}
			if strings.Contains(plain, "▌ ") {
				t.Fatalf("%s line %d: unexpected cursor bar on non-lead/inactive line: %q", label, i, plain)
			}
		}
		if w := lipgloss.Width(line); w > maxW {
			t.Fatalf("%s line %d: visual width %d exceeds max %d (%q)", label, i, w, maxW, plain)
		}
	}
}

func TestBuildProseParagraphLinesParityAndSpans(t *testing.T) {
	t.Parallel()

	pal := newPalette(100, core.StudioThemeConfig{})
	g := &bible.Graph{
		Notes: map[string]core.Note{
			"char-clara": {
				ID:    "char-clara",
				Type:  core.NoteTypeCharacter,
				Title: "Clara",
			},
		},
	}
	paras := []core.Paragraph{
		{
			Index:     0,
			HTML:      "<p>Clara checked the <em>brass</em> dial while the station master waited on the iron steps.</p>",
			PlainText: "Clara checked the brass dial while the station master waited on the iron steps.",
		},
		{
			Index:     1,
			HTML:      "<p>Thick <strong>fog</strong> drifted over the platform and dimmed every lantern along the track.</p>",
			PlainText: "Thick fog drifted over the platform and dimmed every lantern along the track.",
		},
	}

	mentions := resolveBaselineMentions(g, nil, paras)
	if len(mentions[0]) == 0 {
		t.Fatalf("expected resolveBaselineMentions to detect Clara in paragraph 0, got %+v", mentions)
	}
	preBuiltMentions := resolveBaselineMentions(g, linker.NewGazetteer(g), paras)
	if len(preBuiltMentions[0]) != len(mentions[0]) {
		t.Fatalf("pre-built gazetteer mention count = %d, want %d", len(preBuiltMentions[0]), len(mentions[0]))
	}
	if emptyMentions := resolveBaselineMentions(nil, nil, paras); len(emptyMentions) != 0 {
		t.Fatalf("expected nil/empty mentions for nil graph, got %+v", emptyMentions)
	}
	if emptyParasMentions := resolveBaselineMentions(g, nil, nil); len(emptyParasMentions) != 0 {
		t.Fatalf("expected nil/empty mentions for empty paras, got %+v", emptyParasMentions)
	}
	// Verify resolveBaselineMentions keys strictly by 0-based slice index regardless of Paragraph.Index.
	omittedIdxParas := []core.Paragraph{
		{PlainText: "No entities appear in the opening line."},
		{PlainText: "Clara appears only in the second paragraph."},
	}
	omittedMentions := resolveBaselineMentions(g, nil, omittedIdxParas)
	if len(omittedMentions[0]) != 0 || len(omittedMentions[1]) == 0 {
		t.Fatalf("expected mentions only at slice index 1 for omitted Index, got %+v", omittedMentions)
	}
	offsetParas := []core.Paragraph{
		{Index: 4, PlainText: "Clara crossed the footbridge."},
	}
	offsetMentions := resolveBaselineMentions(g, nil, offsetParas)
	if len(offsetMentions) != 1 || len(offsetMentions[0]) == 0 || len(offsetMentions[4]) != 0 {
		t.Fatalf("expected mentions keyed strictly by 0-based slice index 0, got %+v", offsetMentions)
	}

	const proseW = 44
	lines, spans := buildProseParagraphLines(pal, proseBuildOpts{
		Paragraphs:     paras,
		ActiveIdx:      1,
		ProseWidth:     proseW,
		MentionsByPara: mentions,
	})

	if len(spans) != 2 {
		t.Fatalf("len(spans) = %d, want 2", len(spans))
	}
	if spans[0].ParaIdx != 0 || spans[0].StartLine != 0 || spans[0].EndLine <= spans[0].StartLine {
		t.Fatalf("unexpected span[0]: %+v", spans[0])
	}
	if spans[1].ParaIdx != 1 || spans[1].StartLine != spans[0].EndLine+1 || spans[1].EndLine != len(lines) {
		t.Fatalf("unexpected span[1]: %+v (span[0]=%+v totalLines=%d)", spans[1], spans[0], len(lines))
	}
	if lines[spans[0].EndLine] != "" {
		t.Fatalf("expected blank separator line at index %d, got %q", spans[0].EndLine, lines[spans[0].EndLine])
	}

	para0Lines := lines[spans[0].StartLine:spans[0].EndLine]
	para1Lines := lines[spans[1].StartLine:spans[1].EndLine]
	assertWrappedParaGutterAndWidth(t, "normal para 0", para0Lines, false, proseW, true)
	assertWrappedParaGutterAndWidth(t, "normal para 1", para1Lines, true, proseW, true)

	para0Block := strings.Join(para0Lines, "\n")
	para1Block := strings.Join(para1Lines, "\n")

	// Verify exact inline italic, bold, and entity styled fragments (no false positives from cursor bar).
	wantBrass := pal.prose.Italic(true).Render("brass")
	if !strings.Contains(para0Block, wantBrass) {
		t.Fatalf("expected exact italic fragment %q in paragraph 0, got: %q", wantBrass, para0Block)
	}
	wantFog := pal.proseActive.Bold(true).Render("fog")
	if !strings.Contains(para1Block, wantFog) {
		t.Fatalf("expected exact bold fragment %q in paragraph 1, got: %q", wantFog, para1Block)
	}
	wantClara := pal.entityChar.Render("Clara")
	if !strings.Contains(para0Block, wantClara) {
		t.Fatalf("expected entityChar styling for Clara (%q) in paragraph 0, got: %q", wantClara, para0Block)
	}

	// Verify byte-for-byte parity between buildProseParagraphLines and buildManuscriptProseLines.
	paritySV := SceneViewData{
		Scene:          core.Scene{Paragraphs: paras},
		MentionsByPara: mentions,
	}
	paritySt := ViewState{
		View:    ViewManuscript,
		ParaIdx: 1,
		Layers:  []DisplayLayer{LayerEntities},
	}
	msLines, msStart, msEnd, msSpans := buildManuscriptProseLines(pal, paritySV, paritySt, proseW, proseW+2, 0, false)
	if strings.Join(lines, "\n") != strings.Join(msLines, "\n") {
		t.Fatalf("buildProseParagraphLines diverged from buildManuscriptProseLines:\nprose:\n%q\nmanuscript:\n%q",
			strings.Join(lines, "\n"), strings.Join(msLines, "\n"))
	}
	if len(msSpans) != len(spans) || msStart != spans[1].StartLine || msEnd != spans[1].EndLine {
		t.Fatalf("parity spans mismatch: ms=(%d,%d,%+v) prose=%+v", msStart, msEnd, msSpans, spans)
	}

	// Verify diff token rendering preserves active/inactive gutter, kept styles, and exact removed styling.
	removedStyle := lipgloss.NewStyle().
		Foreground(lipgloss.Color(pal.colors.Danger)).
		Strikethrough(true)
	diffTokensByPara := [][]DiffToken{
		DiffWords(paras[0].PlainText, "Clara checked the silver dial.").Tokens,
		DiffWords(paras[1].PlainText, "Thin mist drifted over the platform.").Tokens,
	}
	diffLines, diffSpans := buildProseParagraphLines(pal, proseBuildOpts{
		Paragraphs:       paras,
		ActiveIdx:        1,
		ProseWidth:       proseW,
		DiffTokensByPara: diffTokensByPara,
		RemovedStyle:     removedStyle,
	})
	if len(diffSpans) != 2 {
		t.Fatalf("diff len(spans) = %d, want 2", len(diffSpans))
	}
	diffPara0Lines := diffLines[diffSpans[0].StartLine:diffSpans[0].EndLine]
	diffPara1Lines := diffLines[diffSpans[1].StartLine:diffSpans[1].EndLine]
	assertWrappedParaGutterAndWidth(t, "diff para 0", diffPara0Lines, false, proseW, true)
	assertWrappedParaGutterAndWidth(t, "diff para 1", diffPara1Lines, true, proseW, true)

	diffPara0 := strings.Join(diffPara0Lines, "\n")
	diffPara1 := strings.Join(diffPara1Lines, "\n")
	wantRemovedFog := removedStyle.Render("fog")
	if !strings.Contains(diffPara1, wantRemovedFog) {
		t.Fatalf("expected exact removed fragment %q in diff paragraph 1, got: %q", wantRemovedFog, diffPara1)
	}
	wantRemovedBrass := removedStyle.Render("brass")
	if !strings.Contains(diffPara0, wantRemovedBrass) {
		t.Fatalf("expected exact removed fragment %q in diff paragraph 0, got: %q", wantRemovedBrass, diffPara0)
	}
	wantInactiveKept := pal.prose.Render("Clara")
	if !strings.Contains(diffPara0, wantInactiveKept) {
		t.Fatalf("expected inactive kept token style %q in diff paragraph 0, got: %q", wantInactiveKept, diffPara0)
	}
	if strings.Contains(diffPara0, pal.proseActive.Render("Clara")) {
		t.Fatalf("inactive diff paragraph 0 must not use proseActive style on kept tokens: %q", diffPara0)
	}
	wantActiveKept := pal.proseActive.Render("drifted")
	if !strings.Contains(diffPara1, wantActiveKept) {
		t.Fatalf("expected active kept token style %q in diff paragraph 1, got: %q", wantActiveKept, diffPara1)
	}
	if strings.Contains(diffPara1, pal.prose.Render("drifted")) {
		t.Fatalf("active diff paragraph 1 must not use inactive prose style on kept tokens: %q", diffPara1)
	}

	// Verify ActiveIdx < 0 disables cursor bar on all paragraphs and HighlightText adds "★ " on match.
	hlLines, hlSpans := buildProseParagraphLines(pal, proseBuildOpts{
		Paragraphs:    paras,
		ActiveIdx:     -1,
		ProseWidth:    proseW,
		HighlightText: "LANTERN",
	})
	if len(hlSpans) != 2 {
		t.Fatalf("highlight len(spans) = %d, want 2", len(hlSpans))
	}
	hlPara0Plain := ansi.Strip(strings.Join(hlLines[hlSpans[0].StartLine:hlSpans[0].EndLine], "\n"))
	hlPara1Plain := ansi.Strip(strings.Join(hlLines[hlSpans[1].StartLine:hlSpans[1].EndLine], "\n"))
	if strings.Contains(hlPara0Plain, "▌ ") || strings.Contains(hlPara1Plain, "▌ ") {
		t.Fatalf("ActiveIdx < 0 must omit cursor bar on all paragraphs:\n%s\n---\n%s", hlPara0Plain, hlPara1Plain)
	}
	if strings.Contains(hlPara0Plain, "★ ") {
		t.Fatalf("non-matching paragraph 0 should not receive highlight star, got:\n%s", hlPara0Plain)
	}
	if !strings.Contains(hlPara1Plain, "★ ") {
		t.Fatalf("matching paragraph 1 should receive highlight star, got:\n%s", hlPara1Plain)
	}

	// Empty Paragraphs slice returns (nil, nil).
	emptyLines, emptySpans := buildProseParagraphLines(pal, proseBuildOpts{
		Paragraphs: nil,
		ActiveIdx:  0,
		ProseWidth: proseW,
	})
	if emptyLines != nil || emptySpans != nil {
		t.Fatalf("empty Paragraphs = (%v, %v), want (nil, nil)", emptyLines, emptySpans)
	}
}

func TestBuildProseParagraphLinesEdgeCases(t *testing.T) {
	t.Parallel()

	pal := newPalette(100, core.StudioThemeConfig{})
	removedStyle := lipgloss.NewStyle().
		Foreground(lipgloss.Color(pal.colors.Danger)).
		Strikethrough(true)
	g := &bible.Graph{
		Notes: map[string]core.Note{
			"char-clara": {
				ID:    "char-clara",
				Type:  core.NoteTypeCharacter,
				Title: "Clara",
			},
		},
	}

	t.Run("empty paragraph in normal mode", func(t *testing.T) {
		t.Parallel()
		emptyPara := []core.Paragraph{{Index: 0, HTML: "<p></p>", PlainText: ""}}
		lines, spans := buildProseParagraphLines(pal, proseBuildOpts{
			Paragraphs: emptyPara,
			ActiveIdx:  0,
			ProseWidth: 40,
		})
		if len(spans) != 1 || spans[0].StartLine != 0 || spans[0].EndLine != 1 || len(lines) != 1 {
			t.Fatalf("empty paragraph lines=%q spans=%+v, want 1 line and span [0,1)", lines, spans)
		}
		assertWrappedParaGutterAndWidth(t, "empty active para", lines, true, 40, false)
	})

	t.Run("empty DiffTokensByPara entry stays in diff mode without leaking non-diff highlights", func(t *testing.T) {
		t.Parallel()
		paras := []core.Paragraph{
			{
				Index:     0,
				HTML:      "<p>Clara checked the <em>brass</em> dial.</p>",
				PlainText: "Clara checked the brass dial.",
			},
		}
		mentions := resolveBaselineMentions(g, nil, paras)
		lines, spans := buildProseParagraphLines(pal, proseBuildOpts{
			Paragraphs:       paras,
			ActiveIdx:        0,
			ProseWidth:       40,
			MentionsByPara:   mentions,
			HighlightText:    "Clara",
			DiffTokensByPara: [][]DiffToken{nil},
			RemovedStyle:     removedStyle,
		})
		if len(spans) != 1 || spans[0].StartLine != 0 || spans[0].EndLine != 1 || len(lines) != 1 {
			t.Fatalf("empty diff tokens lines=%q spans=%+v, want 1 line and span [0,1)", lines, spans)
		}
		assertWrappedParaGutterAndWidth(t, "empty diff para", lines, true, 40, false)
		joined := strings.Join(lines, "\n")
		if strings.Contains(joined, pal.entityChar.Render("Clara")) ||
			strings.Contains(joined, pal.proseActive.Italic(true).Render("brass")) ||
			strings.Contains(ansi.Strip(joined), "Clara") ||
			strings.Contains(ansi.Strip(joined), "★ ") {
			t.Fatalf("empty diff entry leaked non-diff content/styling: %q", joined)
		}
	})

	t.Run("unchanged diff paragraph renders only kept styling", func(t *testing.T) {
		t.Parallel()
		text := "Clara waited beside the northern archway until the signal lamp turned amber."
		paras := []core.Paragraph{{Index: 0, HTML: "<p>" + text + "</p>", PlainText: text}}
		unchangedTokens := DiffWords(text, text).Tokens
		lines, spans := buildProseParagraphLines(pal, proseBuildOpts{
			Paragraphs:       paras,
			ActiveIdx:        0,
			ProseWidth:       36,
			DiffTokensByPara: [][]DiffToken{unchangedTokens},
			RemovedStyle:     removedStyle,
		})
		if len(spans) != 1 || spans[0].EndLine != len(lines) {
			t.Fatalf("unchanged diff spans=%+v totalLines=%d", spans, len(lines))
		}
		assertWrappedParaGutterAndWidth(t, "unchanged diff para", lines, true, 36, true)
		joined := strings.Join(lines, "\n")
		if !strings.Contains(joined, pal.proseActive.Render("Clara")) {
			t.Fatalf("expected active kept style for Clara, got: %q", joined)
		}
		for _, word := range []string{"Clara", "waited", "northern", "archway", "amber."} {
			if strings.Contains(joined, removedStyle.Render(word)) {
				t.Fatalf("unchanged diff paragraph must not apply removedStyle to %q: %q", word, joined)
			}
			if !strings.Contains(ansi.Strip(joined), word) {
				t.Fatalf("unchanged diff paragraph lost word %q:\n%s", word, ansi.Strip(joined))
			}
		}
	})

	t.Run("ProseWidth <= 0 clamps safely in normal and diff modes", func(t *testing.T) {
		t.Parallel()
		paras := []core.Paragraph{{Index: 0, HTML: "<p>Fog.</p>", PlainText: "Fog."}}
		for _, badWidth := range []int{0, -10} {
			normalLines, normalSpans := buildProseParagraphLines(pal, proseBuildOpts{
				Paragraphs: paras,
				ActiveIdx:  0,
				ProseWidth: badWidth,
			})
			if len(normalSpans) != 1 || len(normalLines) == 0 || normalSpans[0].EndLine != len(normalLines) {
				t.Fatalf("normal ProseWidth=%d returned lines=%d spans=%+v", badWidth, len(normalLines), normalSpans)
			}
			assertWrappedParaGutterAndWidth(t, "clamped normal", normalLines, true, 1, false)

			diffLines, diffSpans := buildProseParagraphLines(pal, proseBuildOpts{
				Paragraphs:       paras,
				ActiveIdx:        0,
				ProseWidth:       badWidth,
				DiffTokensByPara: [][]DiffToken{DiffWords("Fog.", "Mist.").Tokens},
				RemovedStyle:     removedStyle,
			})
			if len(diffSpans) != 1 || len(diffLines) == 0 || diffSpans[0].EndLine != len(diffLines) {
				t.Fatalf("diff ProseWidth=%d returned lines=%d spans=%+v", badWidth, len(diffLines), diffSpans)
			}
			assertWrappedParaGutterAndWidth(t, "clamped diff", diffLines, true, 1, false)
		}
	})
}

func TestBuildManuscriptProseLinesReturnsExactSpans(t *testing.T) {
	t.Parallel()

	pal := newPalette(120, core.StudioThemeConfig{})
	sv := SceneViewData{
		ChapterID:    "ch-1",
		ChapterNum:   1,
		ChapterTitle: "Clockwork Dawn",
		Scene: core.Scene{
			ID:          "sc-1-1",
			ChapterID:   "ch-1",
			ChapterNum:  1,
			SceneInChap: 1,
			GlobalNum:   1,
			Title:       "Arrival",
			Paragraphs: []core.Paragraph{
				{
					Index:     0,
					HTML:      "<p>Clara stepped onto the <em>iron</em> platform while mist rolled across the wet cobblestones and hid the depot archway.</p>",
					PlainText: "Clara stepped onto the iron platform while mist rolled across the wet cobblestones and hid the depot archway.",
				},
				{
					Index:     1,
					HTML:      "<p>A brief bell rang.</p>",
					PlainText: "A brief bell rang.",
				},
				{
					Index:     2,
					HTML:      "<p>Julian closed the <strong>brass</strong> ledger and watched the final carriage disappear into the tunnel.</p>",
					PlainText: "Julian closed the brass ledger and watched the final carriage disappear into the tunnel.",
				},
			},
		},
		Comments: []core.Comment{
			{
				ID:           "tag-0",
				Scope:        core.ScopeParagraph,
				ParagraphIdx: 0,
				Kind:         core.KindReviewTag,
				Tag:          core.ReviewTagSlow,
				Status:       core.CommentOpen,
			},
			{
				ID:           "cmt-1a",
				Scope:        core.ScopeParagraph,
				ParagraphIdx: 1,
				Kind:         "note",
				Author:       "Editor",
				Body:         "Check the timing of the bell against chapter two.",
				Status:       core.CommentOpen,
			},
			{
				ID:           "cmt-1b",
				Scope:        core.ScopeParagraph,
				ParagraphIdx: 1,
				Kind:         "note",
				Author:       "Author",
				Body:         "Expand the sensory beat before Julian speaks.",
				Status:       core.CommentOpen,
			},
		},
	}

	st := ViewState{
		View:        ViewManuscript,
		ParaIdx:     1,
		Layers:      []DisplayLayer{LayerEntities, LayerTags, LayerComments},
		ColumnWidth: ColWidth80,
		Width:       120,
		Height:      30,
	}

	// Case 1: Inline annotations (sideAnnotations == false) with narrow proseWidth to force wrapping.
	inlineLines, activeStart, activeEnd, inlineSpans := buildManuscriptProseLines(
		pal, sv, st, 42, 46, 0, false,
	)
	if len(inlineSpans) != len(sv.Scene.Paragraphs) {
		t.Fatalf("inline len(spans) = %d, want %d", len(inlineSpans), len(sv.Scene.Paragraphs))
	}
	if inlineSpans[0].EndLine-inlineSpans[0].StartLine < 3 {
		t.Fatalf("expected paragraph 0 inline span to cover wrapped prose + inline tag, got %+v", inlineSpans[0])
	}
	if inlineSpans[1].EndLine-inlineSpans[1].StartLine < 3 {
		t.Fatalf("expected paragraph 1 inline span to cover prose + 2 inline comments, got %+v", inlineSpans[1])
	}
	if activeStart != inlineSpans[1].StartLine || activeEnd != inlineSpans[1].EndLine {
		t.Fatalf("inline active range (%d,%d) != spans[1] (%d,%d)",
			activeStart, activeEnd, inlineSpans[1].StartLine, inlineSpans[1].EndLine)
	}
	verifySpanInvariantsAndLookup(t, inlineLines, inlineSpans)

	// Case 2: Side-margin annotations (sideAnnotations == true) where paragraph 1 has more side lines than prose lines.
	sideLines, sideActiveStart, sideActiveEnd, sideSpans := buildManuscriptProseLines(
		pal, sv, st, 50, 52, 28, true,
	)
	if len(sideSpans) != len(sv.Scene.Paragraphs) {
		t.Fatalf("side len(spans) = %d, want %d", len(sideSpans), len(sv.Scene.Paragraphs))
	}
	if sideSpans[1].EndLine-sideSpans[1].StartLine < 2 {
		t.Fatalf("expected paragraph 1 side span to expand for multi-line side comments, got %+v", sideSpans[1])
	}
	if sideActiveStart != sideSpans[1].StartLine || sideActiveEnd != sideSpans[1].EndLine {
		t.Fatalf("side active range (%d,%d) != spans[1] (%d,%d)",
			sideActiveStart, sideActiveEnd, sideSpans[1].StartLine, sideSpans[1].EndLine)
	}
	verifySpanInvariantsAndLookup(t, sideLines, sideSpans)

	// Case 3: Viewport builders propagate exact spans and headerLines for single-pane and split-right layouts.
	_, vpTotal, _, _, _, vpSpans := buildManuscriptViewportWithSpans(pal, sv, st, 120, 60, 24, 3, 0)
	if len(vpSpans) != len(sv.Scene.Paragraphs) || vpSpans[len(vpSpans)-1].EndLine != vpTotal {
		t.Fatalf("buildManuscriptViewportWithSpans returned spans=%+v total=%d", vpSpans, vpTotal)
	}
	snap := &DataSnapshot{Scenes: []SceneViewData{sv}}
	splitLay := buildSplitManuscriptViewport(pal, snap, sv, st, 0, 70, 66, 24)
	if len(splitLay.spans) != len(sv.Scene.Paragraphs) ||
		splitLay.spans[len(splitLay.spans)-1].EndLine != splitLay.totalLines {
		t.Fatalf("buildSplitManuscriptViewport returned spans=%+v total=%d", splitLay.spans, splitLay.totalLines)
	}
	wantHeaderLines := countLines(strings.TrimRight(splitLay.headerStr, "\n"))
	if splitLay.headerLines <= 0 || splitLay.headerLines != wantHeaderLines {
		t.Fatalf("splitRightLayout.headerLines = %d, want %d", splitLay.headerLines, wantHeaderLines)
	}

	// Case 4: Empty scene returns nil lines and nil spans.
	emptyLines, emptyStart, emptyEnd, emptySpans := buildManuscriptProseLines(
		pal, SceneViewData{}, st, 42, 46, 0, false,
	)
	if emptyLines != nil || emptyStart != 0 || emptyEnd != 0 || emptySpans != nil {
		t.Fatalf("empty scene = (%v, %d, %d, %v), want (nil, 0, 0, nil)",
			emptyLines, emptyStart, emptyEnd, emptySpans)
	}
}

func verifySpanInvariantsAndLookup(t *testing.T, lines []string, spans []paraLineSpan) {
	t.Helper()
	if len(spans) == 0 {
		t.Fatal("expected non-empty spans")
	}
	for i, sp := range spans {
		if sp.ParaIdx != i {
			t.Fatalf("spans[%d].ParaIdx = %d, want %d", i, sp.ParaIdx, i)
		}
		if sp.EndLine <= sp.StartLine {
			t.Fatalf("spans[%d] has empty range: %+v", i, sp)
		}
		for lineIdx := sp.StartLine; lineIdx < sp.EndLine; lineIdx++ {
			gotIdx, ok := findParaAtLine(spans, lineIdx)
			if !ok || gotIdx != sp.ParaIdx {
				t.Fatalf("findParaAtLine(line=%d) = (%d, %v), want (%d, true)", lineIdx, gotIdx, ok, sp.ParaIdx)
			}
		}
		if i+1 < len(spans) {
			if spans[i+1].StartLine != sp.EndLine+1 {
				t.Fatalf("spans[%d].StartLine = %d, want %d", i+1, spans[i+1].StartLine, sp.EndLine+1)
			}
			if gotIdx, ok := findParaAtLine(spans, sp.EndLine); ok || gotIdx != 0 {
				t.Fatalf("blank separator line %d: findParaAtLine = (%d, %v), want (0, false)",
					sp.EndLine, gotIdx, ok)
			}
		}
	}
	if spans[len(spans)-1].EndLine != len(lines) {
		t.Fatalf("last span EndLine = %d, want len(lines) = %d", spans[len(spans)-1].EndLine, len(lines))
	}
	for _, outOfRange := range []int{-1, len(lines), len(lines) + 5} {
		if gotIdx, ok := findParaAtLine(spans, outOfRange); ok || gotIdx != 0 {
			t.Fatalf("out-of-range line %d: findParaAtLine = (%d, %v), want (0, false)",
				outOfRange, gotIdx, ok)
		}
	}
	if gotIdx, ok := findParaAtLine(nil, 0); ok || gotIdx != 0 {
		t.Fatalf("nil spans: findParaAtLine = (%d, %v), want (0, false)", gotIdx, ok)
	}
}

func TestManuscriptViewportScrollbarNoSpuriousEllipsis(t *testing.T) {
	t.Parallel()

	liveParas := make([]core.Paragraph, 12)
	baseParas := make([]core.Paragraph, 12)
	for i := range liveParas {
		liveText := "Clara checked the brass pressure gauge while cold mist drifted across " +
			"the iron platform and dimmed the signal lamps."
		baseText := "Clara checked the silver pressure gauge while fog drifted across " +
			"the iron platform and hid the signal lamps."
		liveParas[i] = core.Paragraph{
			Index:     i,
			HTML:      "<p>" + liveText + "</p>",
			PlainText: liveText,
		}
		baseParas[i] = core.Paragraph{
			Index:     i,
			HTML:      "<p>" + baseText + "</p>",
			PlainText: baseText,
		}
	}

	sv := SceneViewData{
		ChapterID:    "ch-1",
		ChapterNum:   1,
		ChapterTitle: "Clockwork Dawn",
		Scene: core.Scene{
			ID:          "sc-1-1",
			ChapterID:   "ch-1",
			ChapterNum:  1,
			SceneInChap: 1,
			GlobalNum:   1,
			Title:       "Arrival",
			Paragraphs:  liveParas,
		},
		Comments: []core.Comment{
			{
				ID:           "tag-0",
				Scope:        core.ScopeParagraph,
				ParagraphIdx: 0,
				Kind:         core.KindReviewTag,
				Tag:          core.ReviewTagSlow,
				Status:       core.CommentOpen,
			},
			{
				ID:           "cmt-1",
				Scope:        core.ScopeParagraph,
				ParagraphIdx: 1,
				Kind:         "note",
				Author:       "Editor",
				Body:         "Tighten the sensory detail in the opening beat.",
				Status:       core.CommentOpen,
			},
		},
	}
	snap := &DataSnapshot{
		Scenes: []SceneViewData{sv},
	}
	resolved := ResolvedBaseline{
		Mode:     BaselineSnapshot,
		Label:    "snap: draft-1",
		HasScene: true,
		Scene: core.Scene{
			ID:          "sc-1-1",
			ChapterID:   "ch-1",
			ChapterNum:  1,
			SceneInChap: 1,
			Paragraphs:  baseParas,
		},
	}

	cases := []struct {
		name            string
		state           ViewState
		wantSideMargins bool
	}{
		{
			name: "single-pane manuscript 120x36 without side margins",
			state: ViewState{
				View:        ViewManuscript,
				ParaIdx:     1,
				Layers:      []DisplayLayer{LayerEntities},
				ColumnWidth: ColWidth80,
				Width:       120,
				Height:      36,
			},
		},
		{
			name: "single-pane manuscript 120x36 with side annotations",
			state: ViewState{
				View:        ViewManuscript,
				ParaIdx:     1,
				Layers:      []DisplayLayer{LayerEntities, LayerTags, LayerComments},
				ColumnWidth: ColWidth80,
				Width:       120,
				Height:      36,
			},
			wantSideMargins: true,
		},
		{
			name: "split manuscript 130x36",
			state: ViewState{
				View:        ViewManuscript,
				SplitOpen:   true,
				FocusPane:   PaneRight,
				ParaIdx:     1,
				RefTab:      RefTabProse,
				RefParaIdx:  1,
				RefResolved: resolved,
				Layers:      []DisplayLayer{LayerEntities, LayerTags, LayerComments},
				ColumnWidth: ColWidth80,
				Width:       130,
				Height:      36,
			},
		},
		{
			name: "ultrawide split manuscript 200x40 with side annotations and diff",
			state: ViewState{
				View:        ViewManuscript,
				SplitOpen:   true,
				FocusPane:   PaneRight,
				ParaIdx:     1,
				RefTab:      RefTabProse,
				RefDiff:     true,
				RefParaIdx:  1,
				RefResolved: resolved,
				Layers:      []DisplayLayer{LayerEntities, LayerTags, LayerComments},
				ColumnWidth: ColWidth80,
				Width:       200,
				Height:      40,
			},
			wantSideMargins: true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if tc.wantSideMargins {
				assertSideAnnotationsActive(t, tc.state)
			}

			frame := RenderFrame(snap, tc.state)
			plain := ansi.Strip(frame)
			assertCleanScrollbarLines(t, plain, tc.state.SplitOpen, tc.state.Width)
		})
	}
}

func assertSideAnnotationsActive(t *testing.T, st ViewState) {
	t.Helper()
	if st.SplitOpen {
		_, rightW, ok := SplitRewriteWidths(st.Width)
		if !ok {
			t.Fatalf("expected split active at width %d", st.Width)
		}
		rightColW := resolveColumnWidth(rightW, st.ColumnWidth)
		if _, _, side := splitRightMarginLayout(rightW, rightColW, st); !side {
			t.Fatalf("expected sideAnnotations=true for split rightW=%d rightColW=%d", rightW, rightColW)
		}
		return
	}
	colW := resolveColumnWidth(st.Width, st.ColumnWidth)
	if _, _, side := manuscriptMarginLayout(st.Width, colW, st); !side {
		t.Fatalf("expected sideAnnotations=true for width=%d colW=%d", st.Width, colW)
	}
}

func assertCleanScrollbarLines(t *testing.T, plain string, splitOpen bool, width int) {
	t.Helper()
	leftBar, rightBar := false, false
	leftW, _, _ := SplitRewriteWidths(width)
	for i, line := range strings.Split(plain, "\n") {
		if strings.Contains(line, "… │") || strings.Contains(line, "… ┃") {
			t.Fatalf("line %d has spurious ellipsis before scrollbar:\n%s", i+1, line)
		}
		if !splitOpen {
			if strings.Contains(line, " │") || strings.Contains(line, " ┃") {
				rightBar = true
			}
			continue
		}
		runes := []rune(line)
		if len(runes) < leftW+splitGutterWidth {
			continue
		}
		leftPart := string(runes[:leftW])
		rightPart := string(runes[leftW+splitGutterWidth:])
		if strings.Contains(leftPart, " │") || strings.Contains(leftPart, " ┃") {
			leftBar = true
		}
		if strings.Contains(rightPart, " │") || strings.Contains(rightPart, " ┃") {
			rightBar = true
		}
	}
	if splitOpen && (!leftBar || !rightBar) {
		t.Fatalf("expected scrollbars in both panes (left=%v right=%v):\n%s", leftBar, rightBar, plain)
	}
	if !splitOpen && !rightBar {
		t.Fatalf("expected rendered frame to contain viewport scrollbar glyphs:\n%s", plain)
	}
}
