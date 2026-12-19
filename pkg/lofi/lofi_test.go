package lofi

import (
	"context"
	"strings"
	"sync"
	"testing"
	"unicode/utf8"

	"github.com/darkliquid/novel/pkg/beats"
	"github.com/darkliquid/novel/pkg/core"
	"github.com/darkliquid/novel/pkg/linker"
	"github.com/darkliquid/novel/pkg/lint/forensic"
)

func makeMention(text, id string, typ core.NoteType, title, surface string, nth int) linker.Mention {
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

func sampleParagraphAndMentions() (core.Paragraph, []linker.Mention) {
	text := `Kael walked quietly down the narrow, rain-darkened cobblestones of Old Quarter toward the Iron Gate. ` +
		`"We're late, Kael," Mara snapped bitterly, clutching the Silver Key.`
	p := core.Paragraph{Index: 0, PlainText: text}
	mentions := []linker.Mention{
		makeMention(text, "kael", core.NoteTypeCharacter, "Kael", "Kael", 0),
		makeMention(text, "old-quarter", core.NoteTypeLocation, "Old Quarter", "Old Quarter", 0),
		makeMention(text, "iron-gate", core.NoteTypeLocation, "Iron Gate", "Iron Gate", 0),
		makeMention(text, "kael", core.NoteTypeCharacter, "Kael", "Kael", 1),
		makeMention(text, "mara", core.NoteTypeCharacter, "Mara", "Mara", 0),
		makeMention(text, "silver-key", core.NoteTypeObject, "Silver Key", "Silver Key", 0),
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
		{raw: "masked", want: ModeMasked},
		{raw: "compact", want: ModeMasked},
		{raw: "  COMPACT ", want: ModeMasked},
		{raw: "beats", want: ModeBeats},
		{raw: "beat", want: ModeBeats},
		{raw: "  SVO ", want: ModeBeats},
		{raw: "skeleton", wantErr: true},
		{raw: "dialogue", wantErr: true},
		{raw: "bogus", wantErr: true},
	}

	for _, tc := range cases {
		got, err := ParseMode(tc.raw)
		if tc.wantErr {
			if err == nil {
				t.Fatalf("ParseMode(%q) expected error, got %q", tc.raw, got)
			}
			for _, token := range []string{"full", "blur", "masked", "beats"} {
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
	if got := CycleMode(ModeBlur); got != ModeMasked {
		t.Fatalf("CycleMode(blur) = %q, want %q", got, ModeMasked)
	}
	if got := CycleMode(ModeMasked); got != ModeBeats {
		t.Fatalf("CycleMode(masked) = %q, want %q", got, ModeBeats)
	}
	if got := CycleMode(ModeBeats); got != ModeFull {
		t.Fatalf("CycleMode(beats) = %q, want %q", got, ModeFull)
	}

	labelCases := []struct {
		mode   Mode
		label  string
		active bool
	}{
		{mode: "", label: "", active: false},
		{mode: ModeFull, label: "", active: false},
		{mode: ModeBlur, label: "BLUR", active: true},
		{mode: ModeMasked, label: "MASKED", active: true},
		{mode: ModeBeats, label: "BEATS", active: true},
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
		for _, mode := range []Mode{"", ModeFull, ModeBlur, ModeMasked, ModeBeats} {
			got := TransformParagraph(core.Paragraph{PlainText: blank}, mentions, nil, mode)
			if got.Text != "" || len(got.Mentions) != 0 || len(got.MaskSpans) != 0 {
				t.Fatalf("blank paragraph %q mode %q = %+v, want empty Result", blank, mode, got)
			}
		}
	}
}

func TestTransformBlurAndMaskedModifiers(t *testing.T) {
	p, mentions := sampleParagraphAndMentions()

	blur := TransformParagraph(p, mentions, nil, ModeBlur)
	wantBlur := `Kael walked ······· down the ······, ····-········ cobblestones of Old Quarter toward the Iron Gate. ` +
		`"We're late, Kael," Mara snapped ········, clutching the Silver Key.`
	if blur.Text != wantBlur {
		t.Fatalf("ModeBlur:\n got: %q\nwant: %q", blur.Text, wantBlur)
	}
	if len(blur.Mentions) != len(mentions) {
		t.Fatalf("ModeBlur mentions len = %d, want %d", len(blur.Mentions), len(mentions))
	}
	assertMentionsMatchText(t, blur)
	assertMaskSpansValid(t, blur, []string{
		"·······",       // quietly
		"······",        // narrow
		"····-········", // rain-darkened
		"········",      // bitterly
	})

	masked := TransformParagraph(p, mentions, nil, ModeMasked)
	wantMasked := `Kael walked [~] down the [~] cobblestones of Old Quarter toward the Iron Gate. ` +
		`"We're late, Kael," Mara snapped [~], clutching the Silver Key.`
	if masked.Text != wantMasked {
		t.Fatalf("ModeMasked:\n got: %q\nwant: %q", masked.Text, wantMasked)
	}
	if len(masked.Mentions) != len(mentions) {
		t.Fatalf("ModeMasked mentions len = %d, want %d", len(masked.Mentions), len(mentions))
	}
	assertMentionsMatchText(t, masked)
	assertMaskSpansValid(t, masked, []string{"[~]", "[~]", "[~]"})
}

func TestPredicateAdjectivesPreserved(t *testing.T) {
	cases := []struct {
		name       string
		input      string
		wantBlur   string
		wantMasked string
	}{
		{
			name:       "simple predicate adjective",
			input:      "The door was locked.",
			wantBlur:   "The door was locked.",
			wantMasked: "The door was locked.",
		},
		{
			name:       "intensifier dropped before predicate adjective",
			input:      "The room was terribly cold.",
			wantBlur:   "The room was ········ cold.",
			wantMasked: "The room was [~] cold.",
		},
		{
			name:       "negated predicate adjective",
			input:      "It was not easy.",
			wantBlur:   "It was not easy.",
			wantMasked: "It was not easy.",
		},
		{
			name:       "contracted negation before predicate adjective",
			input:      "It wasn't easy.",
			wantBlur:   "It wasn't easy.",
			wantMasked: "It wasn't easy.",
		},
		{
			name:       "linking verb seemed with predicate adjective",
			input:      "The corridor seemed empty.",
			wantBlur:   "The corridor seemed empty.",
			wantMasked: "The corridor seemed empty.",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := core.Paragraph{PlainText: tc.input}
			blur := TransformParagraph(p, nil, nil, ModeBlur)
			if blur.Text != tc.wantBlur {
				t.Fatalf("ModeBlur(%q) = %q, want %q", tc.input, blur.Text, tc.wantBlur)
			}
			masked := TransformParagraph(p, nil, nil, ModeMasked)
			if masked.Text != tc.wantMasked {
				t.Fatalf("ModeMasked(%q) = %q, want %q", tc.input, masked.Text, tc.wantMasked)
			}
		})
	}
}

func TestNegationAndDirectionalParticlesPreserved(t *testing.T) {
	cases := []struct {
		name  string
		input string
		want  string
	}{
		{
			name:  "negation adverbs",
			input: "She did not turn back and never looked away.",
			want:  "She did not turn back and never looked away.",
		},
		{
			name:  "contraction with curly apostrophe",
			input: "She didn’t step out.",
			want:  "She didn’t step out.",
		},
		{
			name:  "directional particles kept while manner adverb dropped",
			input: "He climbed up and ran heavily down the stairs.",
			want:  "He climbed up and ran [~] down the stairs.",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			res := TransformParagraph(core.Paragraph{PlainText: tc.input}, nil, nil, ModeMasked)
			if res.Text != tc.want {
				t.Fatalf("ModeMasked(%q) = %q, want %q", tc.input, res.Text, tc.want)
			}
		})
	}
}

func TestDialoguePreservedVerbatim(t *testing.T) {
	t.Run("straight quotes with adjectives inside dialogue", func(t *testing.T) {
		text := `She whispered softly, "The bitter, freezing wind will kill Kael."`
		mentions := []linker.Mention{
			makeMention(text, "kael", core.NoteTypeCharacter, "Kael", "Kael", 0),
		}
		res := TransformParagraph(core.Paragraph{PlainText: text}, mentions, nil, ModeMasked)
		want := `She whispered [~], "The bitter, freezing wind will kill Kael."`
		if res.Text != want {
			t.Fatalf("got %q, want %q", res.Text, want)
		}
		assertMentionsMatchText(t, res)
		assertMaskSpansValid(t, res, []string{"[~]"})
	})

	t.Run("curly quotes", func(t *testing.T) {
		text := "He muttered quietly, “That old, rusted lock won’t hold Mara.”"
		mentions := []linker.Mention{
			makeMention(text, "mara", core.NoteTypeCharacter, "Mara", "Mara", 0),
		}
		res := TransformParagraph(core.Paragraph{PlainText: text}, mentions, nil, ModeBlur)
		want := "He muttered ·······, “That old, rusted lock won’t hold Mara.”"
		if res.Text != want {
			t.Fatalf("got %q, want %q", res.Text, want)
		}
		assertMentionsMatchText(t, res)
		assertMaskSpansValid(t, res, []string{"·······"})
	})

	t.Run("unclosed multi-paragraph curly quote", func(t *testing.T) {
		text := "Mara stepped quickly forward. “Listen carefully to the bitter truth, Kael."
		mentions := []linker.Mention{
			makeMention(text, "mara", core.NoteTypeCharacter, "Mara", "Mara", 0),
			makeMention(text, "kael", core.NoteTypeCharacter, "Kael", "Kael", 0),
		}
		res := TransformParagraph(
			core.Paragraph{PlainText: text},
			mentions,
			forensic.NewSegmenter(nil, nil),
			ModeMasked,
		)
		want := "Mara stepped [~] forward. “Listen carefully to the bitter truth, Kael."
		if res.Text != want {
			t.Fatalf("got %q, want %q", res.Text, want)
		}
		assertMentionsMatchText(t, res)
		assertMaskSpansValid(t, res, []string{"[~]"})
	})
}

func TestMultiWordBibleEntitiesProtected(t *testing.T) {
	text := "They crossed the bitter West Silby bridge into the quiet Old Quarter near the Iron Gate."
	mentions := []linker.Mention{
		makeMention(text, "west-silby", core.NoteTypeLocation, "West Silby", "West Silby", 0),
		makeMention(text, "old-quarter", core.NoteTypeLocation, "Old Quarter", "Old Quarter", 0),
		makeMention(text, "iron-gate", core.NoteTypeLocation, "Iron Gate", "Iron Gate", 0),
	}

	blur := TransformParagraph(core.Paragraph{PlainText: text}, mentions, nil, ModeBlur)
	wantBlur := "They crossed the ······ West Silby bridge into the ····· Old Quarter near the Iron Gate."
	if blur.Text != wantBlur {
		t.Fatalf("ModeBlur:\n got: %q\nwant: %q", blur.Text, wantBlur)
	}
	assertMentionsMatchText(t, blur)
	assertMaskSpansValid(t, blur, []string{"······", "·····"})

	masked := TransformParagraph(core.Paragraph{PlainText: text}, mentions, nil, ModeMasked)
	wantMasked := "They crossed the [~] West Silby bridge into the [~] Old Quarter near the Iron Gate."
	if masked.Text != wantMasked {
		t.Fatalf("ModeMasked:\n got: %q\nwant: %q", masked.Text, wantMasked)
	}
	assertMentionsMatchText(t, masked)
	assertMaskSpansValid(t, masked, []string{"[~]", "[~]"})
}

func TestConsecutiveModifiersAndSeparators(t *testing.T) {
	text := "Rain fell very heavily on the narrow, rain-darkened cobblestones. Slowly, he turned."
	p := core.Paragraph{PlainText: text}

	blur := TransformParagraph(p, nil, nil, ModeBlur)
	wantBlur := "Rain fell ···· ······· on the ······, ····-········ cobblestones. ······, he turned."
	if blur.Text != wantBlur {
		t.Fatalf("ModeBlur:\n got: %q\nwant: %q", blur.Text, wantBlur)
	}
	assertMaskSpansValid(t, blur, []string{
		"····",          // very
		"·······",       // heavily
		"······",        // narrow
		"····-········", // rain-darkened
		"······",        // Slowly
	})

	masked := TransformParagraph(p, nil, nil, ModeMasked)
	wantMasked := "Rain fell [~] on the [~] cobblestones. [~], he turned."
	if masked.Text != wantMasked {
		t.Fatalf("ModeMasked:\n got: %q\nwant: %q", masked.Text, wantMasked)
	}
	assertMaskSpansValid(t, masked, []string{"[~]", "[~]", "[~]"})
}

func TestOverlappingAndInvalidMentions(t *testing.T) {
	text := `Old Iron Gate stood quietly before "Old Iron Gate" in the bitter mist.`
	p := core.Paragraph{PlainText: text}
	mentions := []linker.Mention{
		{EntityID: "bad1", Surface: "", StartByte: 5, EndByte: 5},
		{EntityID: "bad2", Surface: "", StartByte: 10, EndByte: 3},
		{EntityID: "old", Surface: "Old", StartByte: 0, EndByte: 3},
		{EntityID: "old-iron-gate", Surface: "Old Iron Gate", StartByte: 0, EndByte: 13},
		makeMention(text, "old-iron-gate", core.NoteTypeLocation, "Old Iron Gate", "Old Iron Gate", 1),
	}

	res := TransformParagraph(p, mentions, nil, ModeMasked)
	want := `Old Iron Gate stood [~] before "Old Iron Gate" in the [~] mist.`
	if res.Text != want {
		t.Fatalf("got %q, want %q", res.Text, want)
	}
	if len(res.Mentions) != 2 {
		t.Fatalf("mentions len = %d, want 2 (%+v)", len(res.Mentions), res.Mentions)
	}
	assertMentionsMatchText(t, res)
	assertMaskSpansValid(t, res, []string{"[~]", "[~]"})
}

func TestMidRuneAndOutOfBoundsMentions(t *testing.T) {
	text := "Élan entered the quiet café."
	p := core.Paragraph{PlainText: text}
	elanEnd := len("Élan")
	cafeStart := strings.Index(text, "café")
	mentions := []linker.Mention{
		// Mid-rune start inside 'É' (byte 1).
		{EntityID: "bad-start", Surface: "bad", StartByte: 1, EndByte: elanEnd},
		// Mid-rune end inside 'é' (cafeStart + 4 is second byte of 'é').
		{EntityID: "bad-end", Surface: "bad", StartByte: cafeStart, EndByte: cafeStart + 4},
		// Negative start clamped cleanly to valid rune boundary 0.
		{EntityID: "elan", Title: "Élan", Surface: "Élan", StartByte: -10, EndByte: elanEnd},
		// Completely past end.
		{EntityID: "past", Surface: "past", StartByte: len(text) + 5, EndByte: len(text) + 10},
	}

	res := TransformParagraph(p, mentions, nil, ModeBlur)
	if !utf8.ValidString(res.Text) {
		t.Fatalf("result is not valid UTF-8: %q", res.Text)
	}
	want := "Élan entered the ····· café."
	if res.Text != want {
		t.Fatalf("ModeBlur UTF-8:\n got: %q\nwant: %q", res.Text, want)
	}
	if len(res.Mentions) != 1 || res.Mentions[0].EntityID != "elan" {
		t.Fatalf("Mentions = %+v, want only elan", res.Mentions)
	}
	assertMentionsMatchText(t, res)
	assertMaskSpansValid(t, res, []string{"·····"})
}

func TestTransformSceneAndCache(t *testing.T) {
	p0, m0 := sampleParagraphAndMentions()
	p1 := core.Paragraph{Index: 1, PlainText: "Cold rain hammered the roof heavily."}
	paras := []core.Paragraph{p0, p1}
	mentionsByPara := map[int][]linker.Mention{0: m0}

	direct := TransformScene(paras, mentionsByPara, nil, ModeMasked)
	if len(direct) != 2 {
		t.Fatalf("TransformScene len = %d, want 2", len(direct))
	}
	if direct[1].Text != "[~] rain hammered the roof [~]." {
		t.Fatalf("direct[1] = %q", direct[1].Text)
	}

	cache := NewCache()
	if cache.Len() != 0 {
		t.Fatalf("new cache Len = %d, want 0", cache.Len())
	}

	r1 := cache.TransformScene(paras, mentionsByPara, ModeMasked)
	if cache.Len() != 1 {
		t.Fatalf("cache Len after 1st insert = %d, want 1", cache.Len())
	}
	r2 := cache.TransformScene(paras, mentionsByPara, ModeMasked)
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
	r3 := cache.TransformScene(parasEdited, mentionsByPara, ModeMasked)
	if cache.Len() != 3 {
		t.Fatalf("cache Len after text change = %d, want 3", cache.Len())
	}
	if r3[1].Text != "Snow drifted [~]." {
		t.Fatalf("r3[1] = %q, want %q", r3[1].Text, "Snow drifted [~].")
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
	res := cache.TransformScene([]core.Paragraph{p0}, map[int][]linker.Mention{0: m0}, ModeMasked)
	want := `Kael walked [~] down the [~] cobblestones of Old Quarter toward the Iron Gate. ` +
		`"We're late, Kael," Mara snapped [~], clutching the Silver Key.`
	if len(res) != 1 || res[0].Text != want {
		t.Fatalf("nil cache TransformScene = %+v", res)
	}
}

func TestCacheConcurrentAccess(t *testing.T) {
	p0, m0 := sampleParagraphAndMentions()
	paras := []core.Paragraph{p0}
	mentionsByPara := map[int][]linker.Mention{0: m0}
	modes := []Mode{ModeFull, ModeBlur, ModeMasked, ModeBeats}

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

func TestTransformParagraphConcurrentAccess(t *testing.T) {
	p0, m0 := sampleParagraphAndMentions()
	modes := []Mode{ModeBlur, ModeMasked, ModeBeats}

	var wg sync.WaitGroup
	for g := range 4 {
		wg.Add(1)
		go func(worker int) {
			defer wg.Done()
			for i := range 5 {
				mode := modes[(worker+i)%len(modes)]
				res := TransformParagraph(p0, m0, nil, mode)
				if res.Text == "" {
					t.Errorf("unexpected empty result for mode %q", mode)
				}
			}
		}(g)
	}
	wg.Wait()
}

func TestTransformBeats(t *testing.T) {
	t.Run("compound action sentence splits into multi-bullet SVO beats", func(t *testing.T) {
		text := "He pulled heavy rigger gloves from his rucksack, wedged them on, " +
			"and climbed the two concrete steps to the front door."
		res := TransformParagraph(core.Paragraph{PlainText: text}, nil, nil, ModeBeats)
		want := "• He pulled gloves from rucksack\n• wedged them on\n• climbed steps to door"
		if res.Text != want {
			t.Fatalf("ModeBeats compound:\n got: %q\nwant: %q", res.Text, want)
		}
		assertMaskSpansValid(t, res, []string{"• ", "• ", "• "})
	})

	t.Run("dialogue with speech tag emits verbatim quote and muted tag separator", func(t *testing.T) {
		text := "“Christ, Terry,” he muttered."
		res := TransformParagraph(core.Paragraph{PlainText: text}, nil, nil, ModeBeats)
		want := "• “Christ, Terry,” — he muttered"
		if res.Text != want {
			t.Fatalf("ModeBeats dialogue:\n got: %q\nwant: %q", res.Text, want)
		}
		assertMaskSpansValid(t, res, []string{"• ", " — "})
	})

	t.Run("multi-word Bible entity protection and trailing entity rescue", func(t *testing.T) {
		text := "They crossed the bitter West Silby bridge into the quiet Old Quarter near the Iron Gate."
		mentions := []linker.Mention{
			makeMention(text, "west-silby", core.NoteTypeLocation, "West Silby", "West Silby", 0),
			makeMention(text, "old-quarter", core.NoteTypeLocation, "Old Quarter", "Old Quarter", 0),
			makeMention(text, "iron-gate", core.NoteTypeLocation, "Iron Gate", "Iron Gate", 0),
		}
		res := TransformParagraph(core.Paragraph{PlainText: text}, mentions, nil, ModeBeats)
		for _, want := range []string{"West Silby", "Old Quarter", "Iron Gate"} {
			if !strings.Contains(res.Text, want) {
				t.Fatalf("ModeBeats lost Bible entity %q in %q", want, res.Text)
			}
		}
		if len(res.Mentions) != len(mentions) {
			t.Fatalf("ModeBeats Mentions len = %d, want %d (%+v)", len(res.Mentions), len(mentions), res.Mentions)
		}
		assertMentionsMatchText(t, res)
		assertMaskSpansValid(t, res, []string{"• "})
	})

	t.Run("participial-adjective guard prevents peeling uPVC misread as verb", func(t *testing.T) {
		text := "He stared at the peeling uPVC."
		res := TransformParagraph(core.Paragraph{PlainText: text}, nil, nil, ModeBeats)
		want := "• He stared at uPVC"
		if res.Text != want {
			t.Fatalf("ModeBeats participial guard:\n got: %q\nwant: %q", res.Text, want)
		}
		assertMaskSpansValid(t, res, []string{"• "})
	})

	t.Run("predicate state preserved after linking verb", func(t *testing.T) {
		text := "The door was locked."
		res := TransformParagraph(core.Paragraph{PlainText: text}, nil, nil, ModeBeats)
		want := "• door was locked"
		if res.Text != want {
			t.Fatalf("ModeBeats predicate state:\n got: %q\nwant: %q", res.Text, want)
		}
		assertMaskSpansValid(t, res, []string{"• "})
	})

	t.Run("non-verb conjunction does not split noun or adjective phrases", func(t *testing.T) {
		text := "The hallway smelled of salt air and neglect."
		res := TransformParagraph(core.Paragraph{PlainText: text}, nil, nil, ModeBeats)
		if strings.Contains(res.Text, "\n") {
			t.Fatalf("ModeBeats unexpectedly split non-verb conjunction: %q", res.Text)
		}
		assertMaskSpansValid(t, res, []string{"• "})
	})

	t.Run("verbless fragment and punctuation-only fallback", func(t *testing.T) {
		frag := TransformParagraph(core.Paragraph{PlainText: "Nothing."}, nil, nil, ModeBeats)
		if frag.Text != "• Nothing" {
			t.Fatalf("ModeBeats fragment = %q, want %q", frag.Text, "• Nothing")
		}
		assertMaskSpansValid(t, frag, []string{"• "})

		punct := TransformParagraph(core.Paragraph{PlainText: "..."}, nil, nil, ModeBeats)
		if punct.Text != "• [~]" {
			t.Fatalf("ModeBeats punct fallback = %q, want %q", punct.Text, "• [~]")
		}
		assertMaskSpansValid(t, punct, []string{"• ", "[~]"})
	})

	t.Run("sample paragraph with narrative, dialogue, and inner mentions", func(t *testing.T) {
		p, mentions := sampleParagraphAndMentions()
		res := TransformParagraph(p, mentions, nil, ModeBeats)
		if !strings.Contains(res.Text, `"We're late, Kael," — Mara snapped`) {
			t.Fatalf("ModeBeats sample missing dialogue + tag in %q", res.Text)
		}
		if len(res.Mentions) != len(mentions) {
			t.Fatalf("ModeBeats sample mentions len = %d, want %d in %q", len(res.Mentions), len(mentions), res.Text)
		}
		assertMentionsMatchText(t, res)
		assertMaskSpansValid(t, res, []string{"• ", "• ", " — "})
	})
}

type stubBeatsSummarizer struct {
	lines []string
}

func (s stubBeatsSummarizer) Summarize(_ context.Context, _ beats.ParagraphInput) (beats.SummaryResult, error) {
	return beats.SummaryResult{
		Beats:    s.lines,
		OneLiner: strings.Join(s.lines, " "),
		Source:   beats.SourceONNXEncoder,
	}, nil
}

func TestCacheWithCustomBeatsSummarizer(t *testing.T) {
	t.Parallel()
	p0, m0 := sampleParagraphAndMentions()
	paras := []core.Paragraph{p0}
	mentionsByPara := map[int][]linker.Mention{0: m0}

	cache := NewCacheWithSummarizer(stubBeatsSummarizer{
		lines: []string{`Kael reached Iron Gate`, `"We're late, Kael," — Mara snapped`},
	})
	res := cache.TransformScene(paras, mentionsByPara, ModeBeats)
	if len(res) != 1 {
		t.Fatalf("len(res) = %d, want 1", len(res))
	}
	want := "• Kael reached Iron Gate\n• \"We're late, Kael,\" — Mara snapped"
	if res[0].Text != want {
		t.Fatalf("custom summarizer Text = %q, want %q", res[0].Text, want)
	}
	assertMaskSpansValid(t, res[0], []string{"• ", "• ", " — "})
	assertMentionsMatchText(t, res[0])

	// Switching summarizer via SetSummarizer invalidates cache.
	cache.SetSummarizer(beats.NewHeuristicSummarizer(beats.Config{}))
	if cache.Len() != 0 {
		t.Fatalf("expected cache cleared after SetSummarizer, got Len=%d", cache.Len())
	}
	res2 := cache.TransformScene(paras, mentionsByPara, ModeBeats)
	if len(res2) != 1 || res2[0].Text == want {
		t.Fatalf("expected heuristic beats after SetSummarizer, got %q", res2[0].Text)
	}
}
