package storage_test

import (
	"strings"
	"testing"

	"github.com/darkliquid/novel/pkg/storage"
)

func TestParseDraftBlocksNEONewlinesAndMarkdownMarkers(t *testing.T) {
	t.Parallel()

	raw := strings.Join([]string{
		"# Storm Over Silby",         // 0
		"",                           // 1
		"## Opening Pier",            // 2
		"",                           // 3
		"First *rain* paragraph.",    // 4
		"",                           // 5
		"Second **wind** paragraph.", // 6
		"",                           // 7
		"",                           // 8 (scene break annotation)
		"Scene two after triple newline (2 blank lines).", // 9
		"",                                   // 10
		"***",                                // 11
		"",                                   // 12
		"## Warehouse",                       // 13
		"",                                   // 14
		"Scene three after explicit marker.", // 15
		"",                                   // 16
		"",                                   // 17
		"",                                   // 18 (chapter break annotation)
		"Untitled chapter two after quadruple newline (3 blank lines).", // 19
		"",                      // 20
		"# Chapter Three: Dawn", // 21
		"",                      // 22
		"Final chapter prose with [[char:gavin|Gavin]] and [the harbour](@location:harbour).", // 23
		"", // 24
		"", // 25
		"", // 26
	}, "\n")

	chapters, err := storage.ParseDraftBlocks(raw)
	if err != nil {
		t.Fatalf("ParseDraftBlocks: %v", err)
	}
	if len(chapters) != 3 {
		t.Fatalf("expected 3 chapters, got %d: %+v", len(chapters), chapters)
	}

	// Chapter 1: leading # renamed chapter 1 (not an extra empty chapter), 3 scenes.
	ch1 := chapters[0]
	if !ch1.HasExplicitTitle || ch1.Title != "Storm Over Silby" {
		t.Fatalf("ch1 title = (%q, %v), want Storm Over Silby", ch1.Title, ch1.HasExplicitTitle)
	}
	if len(ch1.Scenes) != 3 {
		t.Fatalf("ch1 scenes = %d, want 3", len(ch1.Scenes))
	}
	if ch1.Scenes[0].Title != "Opening Pier" || len(ch1.Scenes[0].Paragraphs) != 2 {
		t.Fatalf("ch1 scene 0 unexpected: %+v", ch1.Scenes[0])
	}
	if !strings.Contains(ch1.Scenes[0].Paragraphs[0].HTML, "<em>rain</em>") {
		t.Fatalf("expected inline italic preserved: %q", ch1.Scenes[0].Paragraphs[0].HTML)
	}
	if !strings.Contains(ch1.Scenes[0].Paragraphs[1].HTML, "<strong>wind</strong>") {
		t.Fatalf("expected inline bold preserved: %q", ch1.Scenes[0].Paragraphs[1].HTML)
	}
	if ch1.Scenes[1].Title != "" || len(ch1.Scenes[1].Paragraphs) != 1 {
		t.Fatalf("ch1 scene 1 unexpected: %+v", ch1.Scenes[1])
	}
	if ch1.Scenes[2].Title != "Warehouse" || len(ch1.Scenes[2].Paragraphs) != 1 {
		t.Fatalf("ch1 scene 2 unexpected: %+v", ch1.Scenes[2])
	}

	// Chapter 2: untitled from 3 blank lines.
	if chapters[1].HasExplicitTitle || chapters[1].Title != "" || len(chapters[1].Scenes) != 1 {
		t.Fatalf("ch2 unexpected: %+v", chapters[1])
	}

	// Chapter 3: explicit # title + entity links, trailing blank lines did NOT add a 4th chapter.
	ch3 := chapters[2]
	if !ch3.HasExplicitTitle || ch3.Title != "Chapter Three: Dawn" || len(ch3.Scenes) != 1 {
		t.Fatalf("ch3 unexpected: %+v", ch3)
	}
	if len(ch3.Scenes[0].Paragraphs) != 1 || len(ch3.Scenes[0].Paragraphs[0].EntityRefs) != 2 {
		t.Fatalf("expected 2 entity refs in ch3: %+v", ch3.Scenes[0].Paragraphs)
	}
	refs := ch3.Scenes[0].Paragraphs[0].EntityRefs
	if refs[0].EntityID != "char:gavin" || refs[0].Surface != "Gavin" {
		t.Fatalf("unexpected first entity ref: %+v", refs[0])
	}
	if refs[1].EntityID != "location:harbour" || refs[1].Surface != "the harbour" {
		t.Fatalf("unexpected second entity ref: %+v", refs[1])
	}

	// Live inspector matches exact counts and annotates blank-line break rows.
	summary := storage.InspectDraftBreaks(raw)
	if summary.ExtraScenes != 2 || summary.ExtraChapters != 2 {
		t.Fatalf(
			"InspectDraftBreaks counts = (%d scenes, %d chapters), want (2, 2)",
			summary.ExtraScenes,
			summary.ExtraChapters,
		)
	}
	if summary.LeadingChapterTitle != "Storm Over Silby" {
		t.Fatalf("LeadingChapterTitle = %q, want Storm Over Silby", summary.LeadingChapterTitle)
	}
	if len(summary.Annotations) != 2 {
		t.Fatalf("expected 2 blank-line ghost annotations (1 scene, 1 chapter), got %+v", summary.Annotations)
	}
	if summary.Annotations[0].Line != 8 || summary.Annotations[0].Kind != storage.DraftBreakScene {
		t.Fatalf("annotation[0] = %+v, want line 8 DraftBreakScene", summary.Annotations[0])
	}
	if summary.Annotations[1].Line != 18 || summary.Annotations[1].Kind != storage.DraftBreakChapter {
		t.Fatalf("annotation[1] = %+v, want line 18 DraftBreakChapter", summary.Annotations[1])
	}
}

func TestParseDraftBlocksCoalescesAdjacentBlankLinesAndMarkers(t *testing.T) {
	t.Parallel()

	// 3 blank lines followed immediately by # Title must produce 1 chapter break (with title), not 2.
	raw := "Ch 1 prose.\n\n\n\n# Next Chapter\n\nCh 2 prose."
	chapters, err := storage.ParseDraftBlocks(raw)
	if err != nil {
		t.Fatalf("ParseDraftBlocks: %v", err)
	}
	if len(chapters) != 2 || !chapters[1].HasExplicitTitle || chapters[1].Title != "Next Chapter" {
		t.Fatalf("expected 2 chapters with title 'Next Chapter', got %+v", chapters)
	}
	summary := storage.InspectDraftBreaks(raw)
	if summary.ExtraChapters != 1 || summary.ExtraScenes != 0 {
		t.Fatalf("unexpected summary for blank+# coalescing: %+v", summary)
	}
	if len(summary.Annotations) != 1 ||
		summary.Annotations[0].Line != 3 ||
		summary.Annotations[0].Kind != storage.DraftBreakChapter ||
		summary.Annotations[0].Title != "Next Chapter" {
		t.Fatalf("unexpected annotations for blank+# coalescing: %+v", summary.Annotations)
	}

	// 2 blank lines followed by *** must coalesce into 1 scene break, not 2.
	raw2 := "Scene 1.\n\n\n***\n\nScene 2."
	ch2, err := storage.ParseDraftBlocks(raw2)
	if err != nil {
		t.Fatalf("ParseDraftBlocks: %v", err)
	}
	if len(ch2) != 1 || len(ch2[0].Scenes) != 2 {
		t.Fatalf("expected 1 chapter, 2 scenes, got %+v", ch2)
	}
	summary2 := storage.InspectDraftBreaks(raw2)
	if summary2.ExtraScenes != 1 || summary2.ExtraChapters != 0 || len(summary2.Annotations) != 0 {
		t.Fatalf("unexpected summary2 for blank+*** coalescing: %+v", summary2)
	}

	// *** followed by # Next Chapter must coalesce into 1 chapter break (no extra empty scene in Ch 1).
	raw3 := "Ch 1 prose.\n\n***\n\n# Next Chapter\n\nCh 2 prose."
	ch3, err := storage.ParseDraftBlocks(raw3)
	if err != nil {
		t.Fatalf("ParseDraftBlocks: %v", err)
	}
	if len(ch3) != 2 || len(ch3[0].Scenes) != 1 || ch3[1].Title != "Next Chapter" || len(ch3[1].Scenes) != 1 {
		t.Fatalf("expected 2 chapters with 1 scene each, got %+v", ch3)
	}
	summary3 := storage.InspectDraftBreaks(raw3)
	if summary3.ExtraChapters != 1 || summary3.ExtraScenes != 0 || len(summary3.Annotations) != 0 {
		t.Fatalf("unexpected summary3 for ***+# coalescing: %+v", summary3)
	}

	// 3 blank lines followed by *** must coalesce into the stronger chapter break.
	raw4 := "Ch 1 prose.\n\n\n\n***\n\nCh 2 prose."
	ch4, err := storage.ParseDraftBlocks(raw4)
	if err != nil {
		t.Fatalf("ParseDraftBlocks: %v", err)
	}
	if len(ch4) != 2 || len(ch4[0].Scenes) != 1 || len(ch4[1].Scenes) != 1 {
		t.Fatalf("expected 2 chapters coalesced from 3 blanks + ***, got %+v", ch4)
	}
	summary4 := storage.InspectDraftBreaks(raw4)
	if summary4.ExtraChapters != 1 || summary4.ExtraScenes != 0 || len(summary4.Annotations) != 0 {
		t.Fatalf("unexpected summary4 for 3 blanks + *** coalescing: %+v", summary4)
	}

	// *** followed by 3 blank lines must coalesce into 1 chapter break.
	raw5 := "Ch 1 prose.\n\n***\n\n\n\nCh 2 prose."
	ch5, err := storage.ParseDraftBlocks(raw5)
	if err != nil {
		t.Fatalf("ParseDraftBlocks: %v", err)
	}
	if len(ch5) != 2 || len(ch5[0].Scenes) != 1 || len(ch5[1].Scenes) != 1 {
		t.Fatalf("expected 2 chapters coalesced from *** + 3 blanks, got %+v", ch5)
	}
	summary5 := storage.InspectDraftBreaks(raw5)
	if summary5.ExtraChapters != 1 || summary5.ExtraScenes != 0 || len(summary5.Annotations) != 0 {
		t.Fatalf("unexpected summary5 for *** + 3 blanks coalescing: %+v", summary5)
	}

	// Adjacent *** markers must coalesce into 1 scene break, not 2.
	raw6 := "Scene 1.\n\n***\n\n***\n\nScene 2."
	ch6, err := storage.ParseDraftBlocks(raw6)
	if err != nil {
		t.Fatalf("ParseDraftBlocks: %v", err)
	}
	if len(ch6) != 1 || len(ch6[0].Scenes) != 2 {
		t.Fatalf("expected 1 chapter, 2 scenes from *** + ***, got %+v", ch6)
	}
	summary6 := storage.InspectDraftBreaks(raw6)
	if summary6.ExtraScenes != 1 || summary6.ExtraChapters != 0 || len(summary6.Annotations) != 0 {
		t.Fatalf("unexpected summary6 for *** + *** coalescing: %+v", summary6)
	}
}

func TestParseDraftBlocksCRLFAndCRNormalization(t *testing.T) {
	t.Parallel()

	crlf := "Scene 1.\r\n\r\n\r\nScene 2.\r\n\r\n\r\n\r\nChapter 2."
	cr := "Scene 1.\r\r\rScene 2.\r\r\r\rChapter 2."

	for _, tc := range []struct {
		name string
		raw  string
	}{
		{name: "CRLF", raw: crlf},
		{name: "CR", raw: cr},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			chapters, err := storage.ParseDraftBlocks(tc.raw)
			if err != nil {
				t.Fatalf("ParseDraftBlocks: %v", err)
			}
			if len(chapters) != 2 || len(chapters[0].Scenes) != 2 || len(chapters[1].Scenes) != 1 {
				t.Fatalf("unexpected structure: %+v", chapters)
			}
			summary := storage.InspectDraftBreaks(tc.raw)
			if summary.ExtraScenes != 1 || summary.ExtraChapters != 1 || len(summary.Annotations) != 2 {
				t.Fatalf("unexpected summary: %+v", summary)
			}
			if summary.Annotations[0].Line != 2 || summary.Annotations[0].Kind != storage.DraftBreakScene {
				t.Fatalf("unexpected annotation 0: %+v", summary.Annotations[0])
			}
			if summary.Annotations[1].Line != 6 || summary.Annotations[1].Kind != storage.DraftBreakChapter {
				t.Fatalf("unexpected annotation 1: %+v", summary.Annotations[1])
			}
		})
	}
}

func TestParseDraftBlocksEmptyAndWhitespaceOnly(t *testing.T) {
	t.Parallel()

	for _, raw := range []string{"", "   ", "\n\n\n\n", " \t \r\n \n "} {
		chapters, err := storage.ParseDraftBlocks(raw)
		if err != nil {
			t.Fatalf("ParseDraftBlocks(%q): %v", raw, err)
		}
		if chapters != nil {
			t.Fatalf("ParseDraftBlocks(%q) = %+v, want nil", raw, chapters)
		}
		summary := storage.InspectDraftBreaks(raw)
		if summary.ExtraScenes != 0 ||
			summary.ExtraChapters != 0 ||
			summary.LeadingChapterTitle != "" ||
			len(summary.Annotations) != 0 {
			t.Fatalf("InspectDraftBreaks(%q) = %+v, want zero summary", raw, summary)
		}
	}
}

func TestParseDraftBlocksHeadingOnlyBuffers(t *testing.T) {
	t.Parallel()

	t.Run("ChapterTitleOnly", func(t *testing.T) {
		t.Parallel()

		chapters, err := storage.ParseDraftBlocks("# Leading Title")
		if err != nil {
			t.Fatalf("ParseDraftBlocks: %v", err)
		}
		if len(chapters) != 1 || !chapters[0].HasExplicitTitle || chapters[0].Title != "Leading Title" {
			t.Fatalf("unexpected chapters: %+v", chapters)
		}
		if len(chapters[0].Scenes) != 1 || len(chapters[0].Scenes[0].Paragraphs) != 0 {
			t.Fatalf("unexpected scenes: %+v", chapters[0].Scenes)
		}
		summary := storage.InspectDraftBreaks("# Leading Title")
		if summary.LeadingChapterTitle != "Leading Title" ||
			summary.ExtraChapters != 0 ||
			summary.ExtraScenes != 0 {
			t.Fatalf("unexpected summary: %+v", summary)
		}
	})

	t.Run("SceneTitleOnly", func(t *testing.T) {
		t.Parallel()

		chapters, err := storage.ParseDraftBlocks("## Scene Title")
		if err != nil {
			t.Fatalf("ParseDraftBlocks: %v", err)
		}
		if len(chapters) != 1 || chapters[0].HasExplicitTitle || chapters[0].Title != "" {
			t.Fatalf("unexpected chapters: %+v", chapters)
		}
		if len(chapters[0].Scenes) != 1 ||
			chapters[0].Scenes[0].Title != "Scene Title" ||
			len(chapters[0].Scenes[0].Paragraphs) != 0 {
			t.Fatalf("unexpected scenes: %+v", chapters[0].Scenes)
		}
		summary := storage.InspectDraftBreaks("## Scene Title")
		if summary.LeadingChapterTitle != "" ||
			summary.ExtraChapters != 0 ||
			summary.ExtraScenes != 0 ||
			len(summary.Annotations) != 0 {
			t.Fatalf("unexpected summary: %+v", summary)
		}
	})
}

func TestParseDraftBlocksSubheadingsAndDuplicateSceneHeadingStayProse(t *testing.T) {
	t.Parallel()

	raw := strings.Join([]string{
		"## First Scene",
		"## Not A Second Title",
		"",
		"### Subheading",
		"",
		"Body paragraph.",
	}, "\n")

	chapters, err := storage.ParseDraftBlocks(raw)
	if err != nil {
		t.Fatalf("ParseDraftBlocks: %v", err)
	}
	if len(chapters) != 1 || len(chapters[0].Scenes) != 1 {
		t.Fatalf("expected 1 chapter and 1 scene, got %+v", chapters)
	}
	sc := chapters[0].Scenes[0]
	if sc.Title != "First Scene" {
		t.Fatalf("scene title = %q, want First Scene", sc.Title)
	}
	if len(sc.Paragraphs) != 3 {
		t.Fatalf("expected 3 paragraphs (second ##, ###, body), got %d: %+v", len(sc.Paragraphs), sc.Paragraphs)
	}
	if !strings.Contains(sc.Paragraphs[1].HTML, "<h3>Subheading</h3>") {
		t.Fatalf("expected ### Subheading to remain prose h3, got %q", sc.Paragraphs[1].HTML)
	}
}

func TestParseDraftBlocksAllSceneBreakMarkers(t *testing.T) {
	t.Parallel()

	raw := strings.Join([]string{
		"Scene one.",
		"***",
		"Scene two.",
		"  * * *  ",
		"Scene three.",
		"---",
		"Scene four.",
		"___",
		"Scene five.",
	}, "\n")

	chapters, err := storage.ParseDraftBlocks(raw)
	if err != nil {
		t.Fatalf("ParseDraftBlocks: %v", err)
	}
	if len(chapters) != 1 || len(chapters[0].Scenes) != 5 {
		t.Fatalf("expected 1 chapter with 5 scenes, got %+v", chapters)
	}
	summary := storage.InspectDraftBreaks(raw)
	if summary.ExtraScenes != 4 || summary.ExtraChapters != 0 || len(summary.Annotations) != 0 {
		t.Fatalf("unexpected summary: %+v", summary)
	}
}

func TestParseDraftBlocksManyBlankLinesSingleChapterBreak(t *testing.T) {
	t.Parallel()

	raw := "Chapter 1.\n\n\n\n\n\nChapter 2."
	chapters, err := storage.ParseDraftBlocks(raw)
	if err != nil {
		t.Fatalf("ParseDraftBlocks: %v", err)
	}
	if len(chapters) != 2 || len(chapters[0].Scenes) != 1 || len(chapters[1].Scenes) != 1 {
		t.Fatalf("expected 2 chapters with 1 scene each, got %+v", chapters)
	}
	summary := storage.InspectDraftBreaks(raw)
	if summary.ExtraChapters != 1 || summary.ExtraScenes != 0 {
		t.Fatalf("unexpected summary: %+v", summary)
	}
	if len(summary.Annotations) != 1 ||
		summary.Annotations[0].Line != 3 ||
		summary.Annotations[0].Kind != storage.DraftBreakChapter {
		t.Fatalf("expected single chapter annotation on line 3, got %+v", summary.Annotations)
	}
}

func TestParseDraftBlocksTrailingExplicitMarkers(t *testing.T) {
	t.Parallel()

	t.Run("TrailingSceneBreak", func(t *testing.T) {
		t.Parallel()

		raw := "Scene one.\n\n***\n\n"
		chapters, err := storage.ParseDraftBlocks(raw)
		if err != nil {
			t.Fatalf("ParseDraftBlocks: %v", err)
		}
		if len(chapters) != 1 || len(chapters[0].Scenes) != 2 {
			t.Fatalf("expected 1 chapter with 2 scenes, got %+v", chapters)
		}
		if len(chapters[0].Scenes[1].Paragraphs) != 0 {
			t.Fatalf("expected empty trailing scene, got %+v", chapters[0].Scenes[1])
		}
		summary := storage.InspectDraftBreaks(raw)
		if summary.ExtraScenes != 1 || summary.ExtraChapters != 0 {
			t.Fatalf("unexpected summary: %+v", summary)
		}
	})

	t.Run("TrailingChapterHeading", func(t *testing.T) {
		t.Parallel()

		raw := "Chapter one.\n\n# Chapter Two\n\n"
		chapters, err := storage.ParseDraftBlocks(raw)
		if err != nil {
			t.Fatalf("ParseDraftBlocks: %v", err)
		}
		if len(chapters) != 2 || !chapters[1].HasExplicitTitle || chapters[1].Title != "Chapter Two" {
			t.Fatalf("expected trailing chapter 'Chapter Two', got %+v", chapters)
		}
		if len(chapters[1].Scenes) != 1 || len(chapters[1].Scenes[0].Paragraphs) != 0 {
			t.Fatalf("expected empty scene in trailing chapter, got %+v", chapters[1].Scenes)
		}
		summary := storage.InspectDraftBreaks(raw)
		if summary.ExtraChapters != 1 || summary.ExtraScenes != 0 {
			t.Fatalf("unexpected summary: %+v", summary)
		}
	})
}

func TestParseDraftBlocksHeadingBreakTransitions(t *testing.T) {
	t.Parallel()

	t.Run("SceneTitleThenBlankSceneBreakThenSceneTitle", func(t *testing.T) {
		t.Parallel()

		raw := "## Scene 1\n\n\n## Scene 2"
		chapters, err := storage.ParseDraftBlocks(raw)
		if err != nil {
			t.Fatalf("ParseDraftBlocks: %v", err)
		}
		if len(chapters) != 1 || len(chapters[0].Scenes) != 2 {
			t.Fatalf("expected 1 chapter with 2 scenes, got %+v", chapters)
		}
		if chapters[0].Scenes[0].Title != "Scene 1" || chapters[0].Scenes[1].Title != "Scene 2" {
			t.Fatalf("unexpected scene titles: %+v", chapters[0].Scenes)
		}
		summary := storage.InspectDraftBreaks(raw)
		if summary.ExtraScenes != 1 || summary.ExtraChapters != 0 || len(summary.Annotations) != 1 ||
			summary.Annotations[0].Line != 2 || summary.Annotations[0].Kind != storage.DraftBreakScene {
			t.Fatalf("unexpected summary: %+v", summary)
		}
	})

	t.Run("SceneTitleThenMarkerThenSceneTitle", func(t *testing.T) {
		t.Parallel()

		raw := "## Scene 1\n\n***\n\n## Scene 2"
		chapters, err := storage.ParseDraftBlocks(raw)
		if err != nil {
			t.Fatalf("ParseDraftBlocks: %v", err)
		}
		if len(chapters) != 1 || len(chapters[0].Scenes) != 2 {
			t.Fatalf("expected 1 chapter with 2 scenes, got %+v", chapters)
		}
		if chapters[0].Scenes[0].Title != "Scene 1" || chapters[0].Scenes[1].Title != "Scene 2" {
			t.Fatalf("unexpected scene titles: %+v", chapters[0].Scenes)
		}
		summary := storage.InspectDraftBreaks(raw)
		if summary.ExtraScenes != 1 || summary.ExtraChapters != 0 || len(summary.Annotations) != 0 {
			t.Fatalf("unexpected summary: %+v", summary)
		}
	})

	t.Run("SceneTitleThenChapterHeading", func(t *testing.T) {
		t.Parallel()

		raw := "## Scene 1\n\n# Chapter 2"
		chapters, err := storage.ParseDraftBlocks(raw)
		if err != nil {
			t.Fatalf("ParseDraftBlocks: %v", err)
		}
		if len(chapters) != 2 || chapters[0].HasExplicitTitle || chapters[0].Scenes[0].Title != "Scene 1" {
			t.Fatalf("unexpected ch1: %+v", chapters)
		}
		if !chapters[1].HasExplicitTitle || chapters[1].Title != "Chapter 2" {
			t.Fatalf("unexpected ch2: %+v", chapters[1])
		}
		summary := storage.InspectDraftBreaks(raw)
		if summary.ExtraChapters != 1 || summary.ExtraScenes != 0 || summary.LeadingChapterTitle != "" {
			t.Fatalf("unexpected summary: %+v", summary)
		}
	})

	t.Run("SceneTitleThenBlankChapterBreak", func(t *testing.T) {
		t.Parallel()

		raw := "## Scene 1\n\n\n\nChapter 2 prose."
		chapters, err := storage.ParseDraftBlocks(raw)
		if err != nil {
			t.Fatalf("ParseDraftBlocks: %v", err)
		}
		if len(chapters) != 2 || chapters[0].Scenes[0].Title != "Scene 1" ||
			len(chapters[1].Scenes[0].Paragraphs) != 1 {
			t.Fatalf("unexpected chapters: %+v", chapters)
		}
		summary := storage.InspectDraftBreaks(raw)
		if summary.ExtraChapters != 1 || summary.ExtraScenes != 0 || len(summary.Annotations) != 1 ||
			summary.Annotations[0].Line != 3 || summary.Annotations[0].Kind != storage.DraftBreakChapter {
			t.Fatalf("unexpected summary: %+v", summary)
		}
	})

	t.Run("ChapterTitleThenMarkerThenScene2", func(t *testing.T) {
		t.Parallel()

		raw := "# Chapter 1\n\n***\n\nScene 2."
		chapters, err := storage.ParseDraftBlocks(raw)
		if err != nil {
			t.Fatalf("ParseDraftBlocks: %v", err)
		}
		if len(chapters) != 1 || chapters[0].Title != "Chapter 1" || len(chapters[0].Scenes) != 2 {
			t.Fatalf("unexpected chapters: %+v", chapters)
		}
		if len(chapters[0].Scenes[0].Paragraphs) != 0 || len(chapters[0].Scenes[1].Paragraphs) != 1 {
			t.Fatalf("unexpected scenes: %+v", chapters[0].Scenes)
		}
		summary := storage.InspectDraftBreaks(raw)
		if summary.LeadingChapterTitle != "Chapter 1" || summary.ExtraScenes != 1 || summary.ExtraChapters != 0 {
			t.Fatalf("unexpected summary: %+v", summary)
		}
	})

	t.Run("ChapterTitleThenBlankChapterBreak", func(t *testing.T) {
		t.Parallel()

		raw := "# Chapter 1\n\n\n\nChapter 2 prose."
		chapters, err := storage.ParseDraftBlocks(raw)
		if err != nil {
			t.Fatalf("ParseDraftBlocks: %v", err)
		}
		if len(chapters) != 2 || chapters[0].Title != "Chapter 1" || chapters[1].HasExplicitTitle {
			t.Fatalf("unexpected chapters: %+v", chapters)
		}
		if len(chapters[1].Scenes[0].Paragraphs) != 1 {
			t.Fatalf("expected prose in ch2, got %+v", chapters[1])
		}
		summary := storage.InspectDraftBreaks(raw)
		if summary.LeadingChapterTitle != "Chapter 1" || summary.ExtraChapters != 1 || summary.ExtraScenes != 0 ||
			len(summary.Annotations) != 1 || summary.Annotations[0].Line != 3 ||
			summary.Annotations[0].Kind != storage.DraftBreakChapter {
			t.Fatalf("unexpected summary: %+v", summary)
		}
	})

	t.Run("ChapterTitleThenBlankSceneBreak", func(t *testing.T) {
		t.Parallel()

		raw := "# Chapter 1\n\n\nScene 2."
		chapters, err := storage.ParseDraftBlocks(raw)
		if err != nil {
			t.Fatalf("ParseDraftBlocks: %v", err)
		}
		if len(chapters) != 1 || chapters[0].Title != "Chapter 1" || len(chapters[0].Scenes) != 2 {
			t.Fatalf("unexpected chapters: %+v", chapters)
		}
		summary := storage.InspectDraftBreaks(raw)
		if summary.LeadingChapterTitle != "Chapter 1" || summary.ExtraScenes != 1 || summary.ExtraChapters != 0 ||
			len(summary.Annotations) != 1 || summary.Annotations[0].Line != 2 ||
			summary.Annotations[0].Kind != storage.DraftBreakScene {
			t.Fatalf("unexpected summary: %+v", summary)
		}
	})

	t.Run("ChapterTitleThenChapterTitle", func(t *testing.T) {
		t.Parallel()

		raw := "# Chapter 1\n\n# Chapter 2"
		chapters, err := storage.ParseDraftBlocks(raw)
		if err != nil {
			t.Fatalf("ParseDraftBlocks: %v", err)
		}
		if len(chapters) != 2 || chapters[0].Title != "Chapter 1" || chapters[1].Title != "Chapter 2" {
			t.Fatalf("unexpected chapters: %+v", chapters)
		}
		summary := storage.InspectDraftBreaks(raw)
		if summary.LeadingChapterTitle != "Chapter 1" || summary.ExtraChapters != 1 || summary.ExtraScenes != 0 {
			t.Fatalf("unexpected summary: %+v", summary)
		}
	})
}

func TestParseDraftBlocksLeadingBlankLinesBeforeTitle(t *testing.T) {
	t.Parallel()

	raw := "\n\n\n\n# Leading Title\n\nProse."
	chapters, err := storage.ParseDraftBlocks(raw)
	if err != nil {
		t.Fatalf("ParseDraftBlocks: %v", err)
	}
	if len(chapters) != 1 || !chapters[0].HasExplicitTitle || chapters[0].Title != "Leading Title" {
		t.Fatalf("expected single renamed chapter, got %+v", chapters)
	}
	if len(chapters[0].Scenes) != 1 || len(chapters[0].Scenes[0].Paragraphs) != 1 {
		t.Fatalf("unexpected scenes: %+v", chapters[0].Scenes)
	}
	summary := storage.InspectDraftBreaks(raw)
	if summary.LeadingChapterTitle != "Leading Title" ||
		summary.ExtraChapters != 0 ||
		summary.ExtraScenes != 0 ||
		len(summary.Annotations) != 0 {
		t.Fatalf("unexpected summary: %+v", summary)
	}
}

func TestParseDraftBlocksMultiSceneAcrossChaptersExtraScenesCount(t *testing.T) {
	t.Parallel()

	raw := strings.Join([]string{
		"Ch1 Sc1.",
		"***",
		"Ch1 Sc2.",
		"# Chapter Two",
		"Ch2 Sc1.",
		"***",
		"Ch2 Sc2.",
		"***",
		"Ch2 Sc3.",
		"# Chapter Three",
		"Ch3 Sc1.",
		"***",
		"Ch3 Sc2.",
	}, "\n")

	chapters, err := storage.ParseDraftBlocks(raw)
	if err != nil {
		t.Fatalf("ParseDraftBlocks: %v", err)
	}
	if len(chapters) != 3 ||
		len(chapters[0].Scenes) != 2 ||
		len(chapters[1].Scenes) != 3 ||
		len(chapters[2].Scenes) != 2 {
		t.Fatalf("unexpected chapter/scene counts: %+v", chapters)
	}
	summary := storage.InspectDraftBreaks(raw)
	if summary.ExtraChapters != 2 || summary.ExtraScenes != 4 {
		t.Fatalf("InspectDraftBreaks = (%d scenes, %d chapters), want (4, 2)",
			summary.ExtraScenes, summary.ExtraChapters)
	}
}

func TestParseDraftBlocksBareAndNoSpaceHashesStayProse(t *testing.T) {
	t.Parallel()

	raw := strings.Join([]string{
		"#",
		"",
		"##",
		"",
		"#NoSpace",
	}, "\n")

	chapters, err := storage.ParseDraftBlocks(raw)
	if err != nil {
		t.Fatalf("ParseDraftBlocks: %v", err)
	}
	if len(chapters) != 1 || chapters[0].HasExplicitTitle || chapters[0].Title != "" {
		t.Fatalf("expected single untitled chapter, got %+v", chapters)
	}
	if len(chapters[0].Scenes) != 1 || chapters[0].Scenes[0].Title != "" {
		t.Fatalf("expected single untitled scene, got %+v", chapters[0].Scenes)
	}
	if len(chapters[0].Scenes[0].Paragraphs) != 1 ||
		chapters[0].Scenes[0].Paragraphs[0].PlainText != "#NoSpace" {
		// Note: bare "#" and "##" become empty <h1>/<h2> in Goldmark and are skipped by ParseNEOHTML,
		// while "#NoSpace" stays a literal prose paragraph; crucially none triggered chapter/scene breaks.
		t.Fatalf("unexpected paragraphs: %+v", chapters[0].Scenes[0].Paragraphs)
	}
	summary := storage.InspectDraftBreaks(raw)
	if summary.LeadingChapterTitle != "" || summary.ExtraChapters != 0 || summary.ExtraScenes != 0 {
		t.Fatalf("unexpected summary: %+v", summary)
	}
}
