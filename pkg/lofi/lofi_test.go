package lofi

import (
	"strings"
	"sync"
	"testing"
	"unicode/utf8"

	"github.com/darkliquid/novel/pkg/core"
	"github.com/darkliquid/novel/pkg/linker"
	"github.com/darkliquid/novel/pkg/lint/forensic"
)

func sampleParagraphAndMentions() (core.Paragraph, []linker.Mention) {
	text := `Kael hurried toward the Iron Gate. "We're late, Kael," Mara snapped, clutching the Silver Key.`
	p := core.Paragraph{Index: 0, PlainText: text}

	makeMention := func(id string, typ core.NoteType, title, surface string, nth int) linker.Mention {
		offset := 0
		for range nth {
			idx := strings.Index(text[offset:], surface)
			if idx < 0 {
				panic("surface not found: " + surface)
			}
			offset += idx + len(surface)
		}
		idx := strings.Index(text[offset:], surface)
		if idx < 0 {
			panic("surface not found: " + surface)
		}
		start := offset + idx
		return linker.Mention{
			EntityID:  id,
			NoteType:  typ,
			Title:     title,
			Surface:   surface,
			MatchKind: linker.MatchCanonical,
			ParaIdx:   0,
			StartByte: start,
			EndByte:   start + len(surface),
		}
	}

	mentions := []linker.Mention{
		makeMention("kael", core.NoteTypeCharacter, "Kael", "Kael", 0),
		makeMention("iron-gate", core.NoteTypeLocation, "Iron Gate", "Iron Gate", 0),
		makeMention("kael", core.NoteTypeCharacter, "Kael", "Kael", 1),
		makeMention("mara", core.NoteTypeCharacter, "Mara", "Mara", 0),
		makeMention("silver-key", core.NoteTypeObject, "Silver Key", "Silver Key", 0),
	}
	return p, mentions
}

func assertMentionsMatchText(t *testing.T, res Result) {
	t.Helper()
	for i, m := range res.Mentions {
		if m.StartByte < 0 || m.EndByte > len(res.Text) || m.StartByte >= m.EndByte {
			t.Fatalf("mention[%d] (%s) has out-of-range span [%d,%d) for text len %d: %q",
				i, m.Surface, m.StartByte, m.EndByte, len(res.Text), res.Text)
		}
		got := res.Text[m.StartByte:m.EndByte]
		if got != m.Surface {
			t.Fatalf("mention[%d] span [%d,%d) = %q, want %q in %q",
				i, m.StartByte, m.EndByte, got, m.Surface, res.Text)
		}
	}
}

func assertMaskSpansValid(t *testing.T, res Result, wantParts []string) {
	t.Helper()
	if len(res.MaskSpans) != len(wantParts) {
		gotParts := make([]string, 0, len(res.MaskSpans))
		for _, sp := range res.MaskSpans {
			gotParts = append(gotParts, res.Text[sp.Start:sp.End])
		}
		t.Fatalf("MaskSpans count = %d (%q), want %d (%q) in %q",
			len(res.MaskSpans), gotParts, len(wantParts), wantParts, res.Text)
	}
	for i, sp := range res.MaskSpans {
		if sp.Start < 0 || sp.End > len(res.Text) || sp.Start >= sp.End {
			t.Fatalf("MaskSpans[%d] out-of-range [%d,%d) for len %d", i, sp.Start, sp.End, len(res.Text))
		}
		if i > 0 && sp.Start < res.MaskSpans[i-1].End {
			t.Fatalf("MaskSpans[%d] overlaps previous: %+v vs %+v", i, res.MaskSpans[i-1], sp)
		}
		got := res.Text[sp.Start:sp.End]
		if got != wantParts[i] {
			t.Fatalf("MaskSpans[%d] = %q, want %q", i, got, wantParts[i])
		}
	}
}

func TestParseMode(t *testing.T) {
	cases := []struct {
		raw     string
		want    Mode
		wantErr bool
	}{
		{raw: "", want: ModeFull},
		{raw: "   ", want: ModeFull},
		{raw: "full", want: ModeFull},
		{raw: "FULL", want: ModeFull},
		{raw: "off", want: ModeFull},
		{raw: "none", want: ModeFull},
		{raw: "blur", want: ModeBlur},
		{raw: "  Blur ", want: ModeBlur},
		{raw: "skeleton", want: ModeSkeleton},
		{raw: "dialogue", want: ModeDialogue},
		{raw: "script", want: ModeDialogue},
		{raw: "bogus", wantErr: true},
	}

	for _, tc := range cases {
		got, err := ParseMode(tc.raw)
		if tc.wantErr {
			if err == nil {
				t.Fatalf("ParseMode(%q) expected error, got %q", tc.raw, got)
			}
			for _, token := range []string{"full", "blur", "skeleton", "dialogue"} {
				if !strings.Contains(err.Error(), token) {
					t.Fatalf("ParseMode(%q) error %q missing %q", tc.raw, err.Error(), token)
				}
			}
			continue
		}
		if err != nil {
			t.Fatalf("ParseMode(%q) unexpected error: %v", tc.raw, err)
		}
		if got != tc.want {
			t.Fatalf("ParseMode(%q) = %q, want %q", tc.raw, got, tc.want)
		}
	}
}

func TestCycleModeAndHelpers(t *testing.T) {
	if got := CycleMode(""); got != ModeBlur {
		t.Fatalf("CycleMode(\"\") = %q, want %q", got, ModeBlur)
	}
	if got := CycleMode(ModeFull); got != ModeBlur {
		t.Fatalf("CycleMode(full) = %q, want %q", got, ModeBlur)
	}
	if got := CycleMode(ModeBlur); got != ModeSkeleton {
		t.Fatalf("CycleMode(blur) = %q, want %q", got, ModeSkeleton)
	}
	if got := CycleMode(ModeSkeleton); got != ModeDialogue {
		t.Fatalf("CycleMode(skeleton) = %q, want %q", got, ModeDialogue)
	}
	if got := CycleMode(ModeDialogue); got != ModeFull {
		t.Fatalf("CycleMode(dialogue) = %q, want %q", got, ModeFull)
	}

	labelCases := []struct {
		mode   Mode
		label  string
		active bool
	}{
		{mode: "", label: "", active: false},
		{mode: ModeFull, label: "", active: false},
		{mode: ModeBlur, label: "BLUR", active: true},
		{mode: ModeSkeleton, label: "SKELETON", active: true},
		{mode: ModeDialogue, label: "DIALOGUE", active: true},
	}
	for _, tc := range labelCases {
		if got := tc.mode.Label(); got != tc.label {
			t.Fatalf("(%q).Label() = %q, want %q", tc.mode, got, tc.label)
		}
		if got := tc.mode.Active(); got != tc.active {
			t.Fatalf("(%q).Active() = %v, want %v", tc.mode, got, tc.active)
		}
	}
}

func TestTransformFullAndEmpty(t *testing.T) {
	p, mentions := sampleParagraphAndMentions()
	res := TransformParagraph(p, mentions, nil, ModeFull)
	if res.Text != p.PlainText {
		t.Fatalf("ModeFull text = %q, want %q", res.Text, p.PlainText)
	}
	if len(res.MaskSpans) != 0 {
		t.Fatalf("ModeFull MaskSpans = %v, want empty", res.MaskSpans)
	}
	if len(res.Mentions) != len(mentions) {
		t.Fatalf("ModeFull Mentions len = %d, want %d", len(res.Mentions), len(mentions))
	}
	assertMentionsMatchText(t, res)

	// Mutating returned mentions must not mutate input slice.
	res.Mentions[0].Surface = "mutated"
	if mentions[0].Surface == "mutated" {
		t.Fatal("ModeFull did not clone mentions slice")
	}

	// Empty and whitespace-only paragraphs return empty Result across all modes.
	for _, blank := range []string{"", "   \t\n  "} {
		for _, mode := range []Mode{"", ModeFull, ModeBlur, ModeSkeleton, ModeDialogue} {
			got := TransformParagraph(core.Paragraph{PlainText: blank}, mentions, nil, mode)
			if got.Text != "" || len(got.Mentions) != 0 || len(got.MaskSpans) != 0 {
				t.Fatalf("blank paragraph %q mode %q = %+v, want empty Result", blank, mode, got)
			}
		}
	}
}

func TestTransformBlur(t *testing.T) {
	p, mentions := sampleParagraphAndMentions()
	res := TransformParagraph(p, mentions, nil, ModeBlur)

	want := `Kael ······· ······ ··· Iron Gate. "We're late, Kael," Mara ·······, ········· ··· Silver Key.`
	if res.Text != want {
		t.Fatalf("ModeBlur:\n got: %q\nwant: %q", res.Text, want)
	}
	if len(res.Mentions) != 5 {
		t.Fatalf("ModeBlur mentions len = %d, want 5", len(res.Mentions))
	}
	assertMentionsMatchText(t, res)
	assertMaskSpansValid(t, res, []string{
		"·······",   // hurried
		"······",    // toward
		"···",       // the
		"·······",   // snapped
		"·········", // clutching
		"···",       // the
	})
}

func TestTransformBlurApostrophesAndDigits(t *testing.T) {
	p := core.Paragraph{PlainText: "She didn't count 42 steps—couldn’t stop."}
	res := TransformParagraph(p, nil, nil, ModeBlur)
	want := "··· ······ ····· ·· ·····—········ ····."
	if res.Text != want {
		t.Fatalf("ModeBlur apostrophes/digits:\n got: %q\nwant: %q", res.Text, want)
	}
	assertMaskSpansValid(t, res, []string{
		"···",      // She
		"······",   // didn't
		"·····",    // count
		"··",       // 42
		"·····",    // steps
		"········", // couldn’t
		"····",     // stop
	})
}

func TestTransformSkeleton(t *testing.T) {
	p, mentions := sampleParagraphAndMentions()
	res := TransformParagraph(p, mentions, nil, ModeSkeleton)

	want := `Kael [~] Iron Gate. "We're late, Kael," Mara [~] Silver Key.`
	if res.Text != want {
		t.Fatalf("ModeSkeleton:\n got: %q\nwant: %q", res.Text, want)
	}
	if len(res.Mentions) != 5 {
		t.Fatalf("ModeSkeleton mentions len = %d, want 5", len(res.Mentions))
	}
	assertMentionsMatchText(t, res)
	assertMaskSpansValid(t, res, []string{"[~]", "[~]"})
}

func TestTransformSkeletonNarrativeOnly(t *testing.T) {
	p := core.Paragraph{PlainText: "Rain hammered the slate roof. Wind howled."}
	res := TransformParagraph(p, nil, nil, ModeSkeleton)

	want := "[~]. [~]."
	if res.Text != want {
		t.Fatalf("ModeSkeleton narrative-only:\n got: %q\nwant: %q", res.Text, want)
	}
	assertMaskSpansValid(t, res, []string{"[~]", "[~]"})
}

func TestTransformSkeletonUnclosedCurlyQuote(t *testing.T) {
	text := "Mara stepped forward. “Listen carefully, because I will not repeat this."
	p := core.Paragraph{PlainText: text}
	mentions := []linker.Mention{
		{
			EntityID:  "mara",
			NoteType:  core.NoteTypeCharacter,
			Title:     "Mara",
			Surface:   "Mara",
			StartByte: 0,
			EndByte:   4,
		},
	}
	res := TransformParagraph(p, mentions, forensic.NewSegmenter(nil, nil), ModeSkeleton)

	want := "Mara [~]. “Listen carefully, because I will not repeat this."
	if res.Text != want {
		t.Fatalf("ModeSkeleton unclosed quote:\n got: %q\nwant: %q", res.Text, want)
	}
	assertMentionsMatchText(t, res)
	assertMaskSpansValid(t, res, []string{"[~]"})
}

func TestTransformDialogue(t *testing.T) {
	p, mentions := sampleParagraphAndMentions()
	res := TransformParagraph(p, mentions, nil, ModeDialogue)

	want := `[Kael · Iron Gate · Mara · Silver Key] "We're late, Kael,"`
	if res.Text != want {
		t.Fatalf("ModeDialogue:\n got: %q\nwant: %q", res.Text, want)
	}
	// Only the inner dialogue mention ("Kael") should be in Result.Mentions.
	if len(res.Mentions) != 1 {
		t.Fatalf("ModeDialogue mentions len = %d, want 1 (%+v)", len(res.Mentions), res.Mentions)
	}
	assertMentionsMatchText(t, res)
	assertMaskSpansValid(t, res, []string{"[Kael · Iron Gate · Mara · Silver Key]"})
}

func TestTransformDialogueEdgeCases(t *testing.T) {
	t.Run("dialogue only no narrative entities", func(t *testing.T) {
		p := core.Paragraph{PlainText: `"Run!" she whispered. "Now!"`}
		res := TransformParagraph(p, nil, nil, ModeDialogue)
		want := `"Run!" "Now!"`
		if res.Text != want {
			t.Fatalf("got %q, want %q", res.Text, want)
		}
		if len(res.MaskSpans) != 0 {
			t.Fatalf("MaskSpans = %v, want empty", res.MaskSpans)
		}
	})

	t.Run("narrative with entities no dialogue deduplicates", func(t *testing.T) {
		text := "Kael stared at Mara, and Kael nodded."
		p := core.Paragraph{PlainText: text}
		mentions := []linker.Mention{
			{EntityID: "kael", Title: "Kael", Surface: "Kael", StartByte: 0, EndByte: 4},
			{EntityID: "mara", Title: "Mara", Surface: "Mara", StartByte: 15, EndByte: 19},
			{EntityID: "kael", Title: "Kael", Surface: "Kael", StartByte: 25, EndByte: 29},
		}
		res := TransformParagraph(p, mentions, nil, ModeDialogue)
		want := "[Kael · Mara]"
		if res.Text != want {
			t.Fatalf("got %q, want %q", res.Text, want)
		}
		assertMaskSpansValid(t, res, []string{"[Kael · Mara]"})
	})

	t.Run("narrative only no entities no dialogue", func(t *testing.T) {
		p := core.Paragraph{PlainText: "Rain hammered the slate roof."}
		res := TransformParagraph(p, nil, nil, ModeDialogue)
		want := "[~]"
		if res.Text != want {
			t.Fatalf("got %q, want %q", res.Text, want)
		}
		assertMaskSpansValid(t, res, []string{"[~]"})
	})
}

func TestOverlappingAndInvalidMentions(t *testing.T) {
	text := `Iron Gate stood before "Iron Gate" in the mist.`
	p := core.Paragraph{PlainText: text}
	mentions := []linker.Mention{
		// Invalid / empty spans.
		{EntityID: "bad1", Surface: "", StartByte: 5, EndByte: 5},
		{EntityID: "bad2", Surface: "", StartByte: 10, EndByte: 3},
		// Shorter overlapping mention at byte 0 vs longer "Iron Gate".
		{EntityID: "iron", Surface: "Iron", StartByte: 0, EndByte: 4},
		{EntityID: "iron-gate", Surface: "Iron Gate", StartByte: 0, EndByte: 9},
		// Mention inside dialogue.
		{EntityID: "iron-gate", Surface: "Iron Gate", StartByte: 24, EndByte: 33},
	}

	res := TransformParagraph(p, mentions, nil, ModeSkeleton)
	want := `Iron Gate [~] "Iron Gate" [~].`
	if res.Text != want {
		t.Fatalf("got %q, want %q", res.Text, want)
	}
	if len(res.Mentions) != 2 {
		t.Fatalf("mentions len = %d, want 2 (%+v)", len(res.Mentions), res.Mentions)
	}
	assertMentionsMatchText(t, res)
}

func TestTransformSceneAndCache(t *testing.T) {
	p0, m0 := sampleParagraphAndMentions()
	p1 := core.Paragraph{Index: 1, PlainText: "Rain hammered the slate roof. Wind howled."}
	paras := []core.Paragraph{p0, p1}
	mentionsByPara := map[int][]linker.Mention{0: m0}

	direct := TransformScene(paras, mentionsByPara, nil, ModeSkeleton)
	if len(direct) != 2 {
		t.Fatalf("TransformScene len = %d, want 2", len(direct))
	}
	if direct[0].Text != `Kael [~] Iron Gate. "We're late, Kael," Mara [~] Silver Key.` {
		t.Fatalf("direct[0] = %q", direct[0].Text)
	}
	if direct[1].Text != "[~]. [~]." {
		t.Fatalf("direct[1] = %q", direct[1].Text)
	}

	cache := NewCache()
	if cache.Len() != 0 {
		t.Fatalf("new cache Len = %d, want 0", cache.Len())
	}

	r1 := cache.TransformScene(paras, mentionsByPara, ModeSkeleton)
	if cache.Len() != 1 {
		t.Fatalf("cache Len after 1st insert = %d, want 1", cache.Len())
	}
	r2 := cache.TransformScene(paras, mentionsByPara, ModeSkeleton)
	if cache.Len() != 1 {
		t.Fatalf("cache Len after cache hit = %d, want 1", cache.Len())
	}
	if len(r2) != len(r1) || r2[0].Text != r1[0].Text || r2[1].Text != r1[1].Text {
		t.Fatalf("cache hit mismatch: %+v vs %+v", r2, r1)
	}

	// Different mode creates a distinct cache entry.
	_ = cache.TransformScene(paras, mentionsByPara, ModeBlur)
	if cache.Len() != 2 {
		t.Fatalf("cache Len after 2nd mode = %d, want 2", cache.Len())
	}

	// Changing paragraph text invalidates cache key.
	parasEdited := []core.Paragraph{p0, {Index: 1, PlainText: "Snow drifted silently."}}
	r3 := cache.TransformScene(parasEdited, mentionsByPara, ModeSkeleton)
	if cache.Len() != 3 {
		t.Fatalf("cache Len after text change = %d, want 3", cache.Len())
	}
	if r3[1].Text != "[~]." {
		t.Fatalf("r3[1] = %q, want %q", r3[1].Text, "[~].")
	}

	// Clear resets cache.
	cache.Clear()
	if cache.Len() != 0 {
		t.Fatalf("cache Len after Clear = %d, want 0", cache.Len())
	}

	// Bounded capacity check: inserting more than maxCacheEntries keeps Len bounded.
	for i := range maxCacheEntries + 5 {
		p := []core.Paragraph{{Index: 0, PlainText: strings.Repeat("word ", i+1)}}
		_ = cache.TransformScene(p, nil, ModeBlur)
	}
	if cache.Len() > maxCacheEntries {
		t.Fatalf("cache Len = %d, exceeds maxCacheEntries %d", cache.Len(), maxCacheEntries)
	}
}

func TestCacheMutationIsolation(t *testing.T) {
	p0, m0 := sampleParagraphAndMentions()
	m0[0].Ambiguous = true
	m0[0].Candidates = []string{"kael", "kael-elder"}
	paras := []core.Paragraph{p0}
	mentionsByPara := map[int][]linker.Mention{0: m0}

	cache := NewCache()
	first := cache.TransformScene(paras, mentionsByPara, ModeBlur)
	first[0].Mentions[0].Surface = "CORRUPTED"
	first[0].Mentions[0].Candidates[0] = "CORRUPTED"
	first[0].MaskSpans[0].Start = 999

	second := cache.TransformScene(paras, mentionsByPara, ModeBlur)
	if second[0].Mentions[0].Surface != "Kael" {
		t.Fatalf("cached Mention.Surface mutated to %q", second[0].Mentions[0].Surface)
	}
	if second[0].Mentions[0].Candidates[0] != "kael" {
		t.Fatalf("cached Mention.Candidates mutated to %q", second[0].Mentions[0].Candidates[0])
	}
	if second[0].MaskSpans[0].Start == 999 {
		t.Fatalf("cached MaskSpans mutated: %+v", second[0].MaskSpans[0])
	}

	// Mutating the cache-hit return must also not affect subsequent hits.
	second[0].Mentions[0].Candidates[1] = "CORRUPTED_2"
	third := cache.TransformScene(paras, mentionsByPara, ModeBlur)
	if third[0].Mentions[0].Candidates[1] != "kael-elder" {
		t.Fatalf("cache hit Candidates mutated to %q", third[0].Mentions[0].Candidates[1])
	}
}

func TestNilCacheSafety(t *testing.T) {
	var cache *Cache
	if cache.Len() != 0 {
		t.Fatalf("nil cache Len = %d, want 0", cache.Len())
	}
	cache.Clear() // Must not panic.

	p0, m0 := sampleParagraphAndMentions()
	res := cache.TransformScene([]core.Paragraph{p0}, map[int][]linker.Mention{0: m0}, ModeSkeleton)
	if len(res) != 1 || res[0].Text != `Kael [~] Iron Gate. "We're late, Kael," Mara [~] Silver Key.` {
		t.Fatalf("nil cache TransformScene = %+v", res)
	}
}

func TestMidRuneAndOutOfBoundsMentions(t *testing.T) {
	// "café" has UTF-8 bytes: 'c'(0), 'a'(1), 'f'(2), 0xc3(3), 0xa9(4).
	text := "Élan visited the café."
	p := core.Paragraph{PlainText: text}
	elanEnd := len("Élan") // 5 bytes ('É' is 2 bytes)
	cafeStart := strings.Index(text, "café")
	mentions := []linker.Mention{
		// Mid-rune start inside 'É' (byte 1).
		{EntityID: "bad-start", Surface: "bad", StartByte: 1, EndByte: elanEnd},
		// Mid-rune end inside 'é' (cafeStart + 4 is second byte of 'é').
		{EntityID: "bad-end", Surface: "bad", StartByte: cafeStart, EndByte: cafeStart + 4},
		// Negative start and past-end bounds clamped cleanly to valid rune boundaries.
		{EntityID: "elan", Title: "Élan", Surface: "Élan", StartByte: -10, EndByte: elanEnd},
		// Completely past end.
		{EntityID: "past", Surface: "past", StartByte: len(text) + 5, EndByte: len(text) + 10},
	}

	res := TransformParagraph(p, mentions, nil, ModeBlur)
	if !utf8.ValidString(res.Text) {
		t.Fatalf("result is not valid UTF-8: %q", res.Text)
	}
	// "Élan" is protected; "visited" (7), "the" (3), "café" (4 runes) are blurred.
	want := "Élan ······· ··· ····."
	if res.Text != want {
		t.Fatalf("ModeBlur UTF-8:\n got: %q\nwant: %q", res.Text, want)
	}
	if len(res.Mentions) != 1 || res.Mentions[0].EntityID != "elan" {
		t.Fatalf("Mentions = %+v, want only elan", res.Mentions)
	}
	assertMentionsMatchText(t, res)
	assertMaskSpansValid(t, res, []string{"·······", "···", "····"})
}

func TestCacheConcurrentAccess(t *testing.T) {
	p0, m0 := sampleParagraphAndMentions()
	paras := []core.Paragraph{p0}
	mentionsByPara := map[int][]linker.Mention{0: m0}
	modes := []Mode{ModeFull, ModeBlur, ModeSkeleton, ModeDialogue}

	cache := NewCache()
	var wg sync.WaitGroup
	for g := range 8 {
		wg.Add(1)
		go func(worker int) {
			defer wg.Done()
			for i := range 25 {
				mode := modes[(worker+i)%len(modes)]
				res := cache.TransformScene(paras, mentionsByPara, mode)
				if len(res) != 1 || res[0].Text == "" {
					t.Errorf("unexpected empty result for mode %q", mode)
				}
				if i%10 == 0 {
					_ = cache.Len()
				}
			}
		}(g)
	}
	wg.Wait()
}
