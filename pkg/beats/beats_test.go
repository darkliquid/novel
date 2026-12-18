package beats

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/darkliquid/novel/pkg/core"
	"github.com/darkliquid/novel/pkg/linker"
	"github.com/darkliquid/novel/pkg/lint/forensic"
	"github.com/darkliquid/novel/pkg/nlp"
)

func makeTestMention(text, id string, typ core.NoteType, title, surface string) linker.Mention {
	idx := strings.Index(text, surface)
	if idx < 0 {
		panic("surface not found: " + surface)
	}
	return linker.Mention{
		EntityID:  id,
		NoteType:  typ,
		Title:     title,
		Surface:   surface,
		MatchKind: linker.MatchCanonical,
		StartByte: idx,
		EndByte:   idx + len(surface),
	}
}

func tagInput(text string, mentions []linker.Mention) ParagraphInput {
	tagger := nlp.NewTagger()
	seg := forensic.NewSegmenter(nil, nil)
	tagged := tagger.TagParagraph(text, seg)
	return BuildParagraphInput(tagged, mentions, nil)
}

func TestHeuristicSummarizerNarrativeProse(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s := NewHeuristicSummarizer(Config{})

	t.Run("compound SVO action beats and one-liner", func(t *testing.T) {
		t.Parallel()
		text := "He pulled heavy rigger gloves from his rucksack, wedged them on, " +
			"and climbed the two concrete steps to the front door."
		res, err := s.Summarize(ctx, tagInput(text, nil))
		if err != nil {
			t.Fatalf("Summarize: %v", err)
		}
		if res.Source != SourceHeuristic {
			t.Fatalf("Source = %q, want %q", res.Source, SourceHeuristic)
		}
		wantBeats := []string{
			"He pulled gloves from rucksack",
			"wedged them on",
			"climbed steps to door",
		}
		if len(res.Beats) != len(wantBeats) {
			t.Fatalf("Beats len = %d (%v), want %d (%v)", len(res.Beats), res.Beats, len(wantBeats), wantBeats)
		}
		for i, want := range wantBeats {
			if res.Beats[i] != want {
				t.Fatalf("Beats[%d] = %q, want %q", i, res.Beats[i], want)
			}
		}
		if res.OneLiner != "He pulled gloves from rucksack." {
			t.Fatalf("OneLiner = %q, want %q", res.OneLiner, "He pulled gloves from rucksack.")
		}
	})

	t.Run("strips epistemic hedging wrapper and drops pure filler tail", func(t *testing.T) {
		t.Parallel()
		text := "Perhaps it seemed that Kael hid the brass key in Old Quarter, or so he thought."
		mentions := []linker.Mention{
			makeTestMention(text, "kael", core.NoteTypeCharacter, "Kael", "Kael"),
			makeTestMention(text, "old-quarter", core.NoteTypeLocation, "Old Quarter", "Old Quarter"),
		}
		res, err := s.Summarize(ctx, tagInput(text, mentions))
		if err != nil {
			t.Fatalf("Summarize: %v", err)
		}
		if len(res.Beats) != 1 {
			t.Fatalf("expected filler clause pruned to 1 beat, got %v", res.Beats)
		}
		if !strings.Contains(res.Beats[0], "Kael") || !strings.Contains(res.Beats[0], "Old Quarter") {
			t.Fatalf("expected Kael and Old Quarter preserved in %q", res.Beats[0])
		}
		for _, bad := range []string{"Perhaps", "seemed", "brass", "thought"} {
			if strings.Contains(strings.ToLower(res.Beats[0]), strings.ToLower(bad)) {
				t.Fatalf("expected hedging/modifier %q stripped from %q", bad, res.Beats[0])
			}
		}
		if !strings.HasSuffix(res.OneLiner, ".") {
			t.Fatalf("OneLiner missing terminal period: %q", res.OneLiner)
		}
	})

	t.Run("long multi-clause paragraph prunes low-salience clauses and respects MaxBeats", func(t *testing.T) {
		t.Parallel()
		text := "Rain fell steadily over the rooftops. " +
			"The wind shifted slightly along the eaves. " +
			"Kael unlocked the Iron Gate and handed the Silver Key to Mara. " +
			"Shadows drifted across the empty lane. " +
			"The fog thickened near the wharf. " +
			"Mara raced toward Blackwood Station."
		mentions := []linker.Mention{
			makeTestMention(text, "kael", core.NoteTypeCharacter, "Kael", "Kael"),
			makeTestMention(text, "iron-gate", core.NoteTypeLocation, "Iron Gate", "Iron Gate"),
			makeTestMention(text, "silver-key", core.NoteTypeObject, "Silver Key", "Silver Key"),
			makeTestMention(text, "mara", core.NoteTypeCharacter, "Mara", "Mara"),
			makeTestMention(text, "blackwood", core.NoteTypeLocation, "Blackwood Station", "Blackwood Station"),
		}
		capped := NewHeuristicSummarizer(Config{MaxBeats: 3})
		res, err := capped.Summarize(ctx, tagInput(text, mentions))
		if err != nil {
			t.Fatalf("Summarize: %v", err)
		}
		if len(res.Beats) != 3 {
			t.Fatalf("expected MaxBeats=3, got %d (%v)", len(res.Beats), res.Beats)
		}
		joined := strings.Join(res.Beats, "\n")
		for _, ent := range []string{"Kael", "Iron Gate", "Silver Key", "Mara", "Blackwood Station"} {
			if !strings.Contains(joined, ent) {
				t.Fatalf("expected high-salience entity %q retained in beats:\n%s", ent, joined)
			}
		}
		if !strings.Contains(res.OneLiner, "Kael") && !strings.Contains(res.OneLiner, "Mara") {
			t.Fatalf("expected entity-rich clause selected for OneLiner, got %q", res.OneLiner)
		}
	})
}

func TestHeuristicSummarizerDialogueHeavy(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s := NewHeuristicSummarizer(Config{})

	t.Run("strips redundant generic pronoun-said tag and manner adverbs", func(t *testing.T) {
		t.Parallel()
		text := `"Run for the harbor!" he said breathlessly.`
		res, err := s.Summarize(ctx, tagInput(text, nil))
		if err != nil {
			t.Fatalf("Summarize: %v", err)
		}
		if len(res.Beats) != 1 || res.Beats[0] != `"Run for the harbor!"` {
			t.Fatalf("expected bare redundant 'he said' stripped, got %v", res.Beats)
		}
		if res.OneLiner != `"Run for the harbor!"` {
			t.Fatalf("OneLiner = %q, want %q", res.OneLiner, `"Run for the harbor!"`)
		}
	})

	t.Run("keeps named speaker and expressive verb while stripping adverb", func(t *testing.T) {
		t.Parallel()
		text := `"We're late, Kael," Mara snapped bitterly, clutching the Silver Key.`
		mentions := []linker.Mention{
			makeTestMention(text, "kael", core.NoteTypeCharacter, "Kael", "Kael"),
			makeTestMention(text, "mara", core.NoteTypeCharacter, "Mara", "Mara"),
			makeTestMention(text, "silver-key", core.NoteTypeObject, "Silver Key", "Silver Key"),
		}
		res, err := s.Summarize(ctx, tagInput(text, mentions))
		if err != nil {
			t.Fatalf("Summarize: %v", err)
		}
		if len(res.Beats) != 1 {
			t.Fatalf("expected 1 beat, got %v", res.Beats)
		}
		if !strings.Contains(res.Beats[0], `"We're late, Kael," — Mara snapped`) {
			t.Fatalf("unexpected dialogue beat: %q", res.Beats[0])
		}
		if strings.Contains(res.Beats[0], "bitterly") {
			t.Fatalf("expected manner adverb stripped from %q", res.Beats[0])
		}
		if strings.Contains(res.OneLiner, " — ") {
			t.Fatalf("expected OneLiner to replace bullet separator cleanly, got %q", res.OneLiner)
		}
		if !strings.HasSuffix(res.OneLiner, ".") {
			t.Fatalf("expected OneLiner ending with period, got %q", res.OneLiner)
		}
	})

	t.Run("multi-turn dialogue paragraph", func(t *testing.T) {
		t.Parallel()
		text := `"Stay behind me," Mara whispered softly. "The watchmen are already on the pier."`
		mentions := []linker.Mention{
			makeTestMention(text, "mara", core.NoteTypeCharacter, "Mara", "Mara"),
		}
		res, err := s.Summarize(ctx, tagInput(text, mentions))
		if err != nil {
			t.Fatalf("Summarize: %v", err)
		}
		if len(res.Beats) != 2 {
			t.Fatalf("expected 2 dialogue beats, got %v", res.Beats)
		}
		if strings.Contains(res.Beats[0], "softly") {
			t.Fatalf("expected adverb stripped from dialogue beat: %q", res.Beats[0])
		}
	})
}

func TestHeuristicSummarizerShortFragmentsAndEdgeCases(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s := NewHeuristicSummarizer(Config{})

	t.Run("single-word fragment", func(t *testing.T) {
		t.Parallel()
		res, err := s.Summarize(ctx, ParagraphInput{Text: "Nothing."})
		if err != nil {
			t.Fatalf("Summarize: %v", err)
		}
		if len(res.Beats) != 1 || res.Beats[0] != "Nothing" {
			t.Fatalf("Beats = %v, want [Nothing]", res.Beats)
		}
		if res.OneLiner != "Nothing." {
			t.Fatalf("OneLiner = %q, want %q", res.OneLiner, "Nothing.")
		}
	})

	t.Run("empty and whitespace paragraphs", func(t *testing.T) {
		t.Parallel()
		for _, blank := range []string{"", "   \t\n "} {
			res, err := s.Summarize(ctx, ParagraphInput{Text: blank})
			if err != nil {
				t.Fatalf("Summarize(%q): %v", blank, err)
			}
			if len(res.Beats) != 0 || res.OneLiner != "" || res.Source != SourceHeuristic {
				t.Fatalf("Summarize(%q) = %+v, want empty heuristic result", blank, res)
			}
		}
	})

	t.Run("punctuation-only paragraph", func(t *testing.T) {
		t.Parallel()
		res, err := s.Summarize(ctx, ParagraphInput{Text: "..."})
		if err != nil {
			t.Fatalf("Summarize: %v", err)
		}
		if len(res.Beats) != 0 || res.OneLiner != "" {
			t.Fatalf("expected empty beats for punctuation-only input, got %+v", res)
		}
	})

	t.Run("cancelled context returns error", func(t *testing.T) {
		t.Parallel()
		canceled, cancel := context.WithCancel(context.Background())
		cancel()
		_, err := s.Summarize(canceled, ParagraphInput{Text: "Kael opened the door."})
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("expected context.Canceled, got %v", err)
		}
	})
}

func TestPreTaggedTokensReusedWithoutRetagging(t *testing.T) {
	t.Parallel()
	// Supply custom synthetic POS tags directly: "Frob" is tagged VBD (finite verb)
	// and "blix" is tagged NNP. If the summarizer re-ran prose/v2, it would not preserve
	// these synthetic roles cleanly.
	text := "Zara frobbed quiet blix."
	in := ParagraphInput{
		Text: text,
		Tokens: []Token{
			{
				Text: "Zara", Lower: "zara", Tag: "NNP", StartByte: 0, EndByte: 4,
				Head:     1,
				Dep:      DepSubj,
				NERLabel: "PERSON",
			},
			{
				Text: "frobbed", Lower: "frobbed", Tag: "VBD", StartByte: 5, EndByte: 12,
				Head: -1,
				Dep:  DepRoot,
			},
			{
				Text: "quiet", Lower: "quiet", Tag: "JJ", StartByte: 13, EndByte: 18,
				Head: 3,
				Dep:  DepAdjMod,
			},
			{
				Text: "blix", Lower: "blix", Tag: "NN", StartByte: 19, EndByte: 23,
				Head:     1,
				Dep:      DepObj,
				NERLabel: "OBJECT",
			},
			{
				Text: ".", Lower: ".", Tag: ".", StartByte: 23, EndByte: 24,
				Head: 1,
				Dep:  DepPunct,
			},
		},
	}

	s := NewHeuristicSummarizer(Config{})
	res, err := s.Summarize(context.Background(), in)
	if err != nil {
		t.Fatalf("Summarize: %v", err)
	}
	// Verify internal prose/v2 tagger was never lazily instantiated.
	if s.tagger != nil {
		t.Fatal("expected HeuristicSummarizer not to instantiate internal nlp.Tagger for pre-tagged input")
	}
	if len(res.Beats) != 1 || res.Beats[0] != "Zara frobbed blix" {
		t.Fatalf("Beats = %v, want [Zara frobbed blix]", res.Beats)
	}
}

func TestAnnotateShallowDepsPopulatesRolesAndPreservesCallerDeps(t *testing.T) {
	t.Parallel()
	text := "Kael walked quietly toward the Iron Gate."
	in := tagInput(text, []linker.Mention{
		makeTestMention(text, "kael", core.NoteTypeCharacter, "Kael", "Kael"),
		makeTestMention(text, "iron-gate", core.NoteTypeLocation, "Iron Gate", "Iron Gate"),
	})

	var sawRoot, sawSubj, sawAdv, sawPrep bool
	for _, tok := range in.Tokens {
		switch tok.Dep {
		case DepRoot:
			sawRoot = true
		case DepSubj:
			sawSubj = true
		case DepAdvMod:
			sawAdv = true
		case DepPrep:
			sawPrep = true
		default:
		}
	}
	if !sawRoot || !sawSubj || !sawAdv || !sawPrep {
		t.Fatalf("missing expected shallow deps (root=%v subj=%v adv=%v prep=%v): %+v",
			sawRoot, sawSubj, sawAdv, sawPrep, in.Tokens)
	}

	// Custom caller Dep must not be overwritten.
	custom := ParagraphInput{
		Text: "Kael ran.",
		Tokens: []Token{
			{
				Text: "Kael", Lower: "kael", Tag: "NNP", StartByte: 0, EndByte: 4,
				Head: 1,
				Dep:  DepDiscourse,
			},
			{Text: "ran", Lower: "ran", Tag: "VBD", StartByte: 5, EndByte: 8, Head: -1},
		},
	}
	AnnotateShallowDeps(&custom)
	if custom.Tokens[0].Dep != DepDiscourse {
		t.Fatalf("AnnotateShallowDeps overwrote caller Dep: got %q, want %q", custom.Tokens[0].Dep, DepDiscourse)
	}
	if custom.Tokens[1].Dep != DepRoot {
		t.Fatalf("AnnotateShallowDeps failed to fill missing root Dep: got %q", custom.Tokens[1].Dep)
	}
}

func TestHeuristicSummarizerElaborationAndRichComplements(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s := NewHeuristicSummarizer(Config{})

	t.Run("coalesces anaphoric drizzle elaboration into single beat", func(t *testing.T) {
		t.Parallel()
		text := "The rain wasn’t heavy enough to justify a proper coat. " +
			"It was that fine, sideways West Silby drizzle that soaked through a hoodie in ten minutes " +
			"and tasted of the refinery across the water."

		// Without Story Bible mention: collapses cleanly to "rain wasn’t heavy, it was drizzle".
		plain, err := s.Summarize(ctx, tagInput(text, nil))
		if err != nil {
			t.Fatalf("Summarize plain: %v", err)
		}
		if len(plain.Beats) != 1 || plain.Beats[0] != "rain wasn’t heavy, it was drizzle" {
			t.Fatalf("plain Beats = %v, want [rain wasn’t heavy, it was drizzle]", plain.Beats)
		}

		// With Story Bible location mention: preserves West Silby entity + drizzle in 1 merged beat.
		mentions := []linker.Mention{
			makeTestMention(text, "west-silby", core.NoteTypeLocation, "West Silby", "West Silby"),
		}
		linked, err := s.Summarize(ctx, tagInput(text, mentions))
		if err != nil {
			t.Fatalf("Summarize linked: %v", err)
		}
		if len(linked.Beats) != 1 || linked.Beats[0] != "rain wasn’t heavy, it was West Silby drizzle" {
			t.Fatalf("linked Beats = %v, want [rain wasn’t heavy, it was West Silby drizzle]", linked.Beats)
		}
	})

	t.Run(
		"retains address prefix, relational with-complement, shape state, and appositive participle",
		func(t *testing.T) {
			t.Parallel()
			text := "Gavin stood on the cracked concrete path outside 14B Saltmarsh Terrace. " +
				"Beside the wheelie bin, Terry the landlord was losing a fight with a damp roll-up. " +
				"The house was a grey pebbledash box wedged between a tyre-fitting garage and a boarded-up corner shop. " +
				"Drawn net curtains masked every ground-floor window, yellowed with age and browning at the hems like old teeth."
			mentions := []linker.Mention{
				makeTestMention(text, "gavin", core.NoteTypeCharacter, "Gavin", "Gavin"),
				makeTestMention(
					text,
					"saltmarsh-terrace",
					core.NoteTypeLocation,
					"Saltmarsh Terrace",
					"Saltmarsh Terrace",
				),
				makeTestMention(text, "terry", core.NoteTypeCharacter, "Terry", "Terry"),
			}
			res, err := s.Summarize(ctx, tagInput(text, mentions))
			if err != nil {
				t.Fatalf("Summarize: %v", err)
			}
			want := []string{
				"Gavin stood on path outside 14B Saltmarsh Terrace",
				"Terry was losing a fight with a roll-up",
				"house was grey",
				"yellowed curtains masked ground-floor window",
			}
			if len(res.Beats) != len(want) {
				t.Fatalf("Beats len = %d (%v), want %d (%v)", len(res.Beats), res.Beats, len(want), want)
			}
			for i, w := range want {
				if res.Beats[i] != w {
					t.Fatalf("Beats[%d] = %q, want %q", i, res.Beats[i], w)
				}
			}
		},
	)

	t.Run("leading subordinate clause with possessive entity", func(t *testing.T) {
		t.Parallel()
		text := "Before it turned the corner, Gavin’s phone buzzed against his thigh."
		mentions := []linker.Mention{
			makeTestMention(text, "gavin", core.NoteTypeCharacter, "Gavin", "Gavin"),
		}
		res, err := s.Summarize(ctx, tagInput(text, mentions))
		if err != nil {
			t.Fatalf("Summarize: %v", err)
		}
		if res.OneLiner != "Gavin’s phone buzzed against thigh." {
			t.Fatalf(
				"OneLiner = %q, want %q (beats=%v)",
				res.OneLiner,
				"Gavin’s phone buzzed against thigh.",
				res.Beats,
			)
		}
	})

	t.Run("infinitive about-to complement drops parenthetical aside", func(t *testing.T) {
		t.Parallel()
		text := "He was about to earn eighty quid (plus whatever brass survived the clear-out)."
		res, err := s.Summarize(ctx, tagInput(text, nil))
		if err != nil {
			t.Fatalf("Summarize: %v", err)
		}
		if len(res.Beats) != 1 || res.Beats[0] != "He was about to earn eighty quid" {
			t.Fatalf("Beats = %v, want [He was about to earn eighty quid]", res.Beats)
		}
	})

	t.Run("comma-then coordinated VP and bare temporal NP ignored", func(t *testing.T) {
		t.Parallel()
		text := "He stared at the message a moment, then shoved the phone back into his jeans."
		res, err := s.Summarize(ctx, tagInput(text, nil))
		if err != nil {
			t.Fatalf("Summarize: %v", err)
		}
		want := []string{"He stared at message", "shoved phone into jeans"}
		if len(res.Beats) != len(want) || res.Beats[0] != want[0] || res.Beats[1] != want[1] {
			t.Fatalf("Beats = %v, want %v", res.Beats, want)
		}
	})
}

func TestHeuristicSummarizerSecondPassSyntaxRefinements(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s := NewHeuristicSummarizer(Config{})

	t.Run("leading VBG participial opener does not hijack main finite verb", func(t *testing.T) {
		t.Parallel()
		text := "Bracing against the frame, Gavin shoved the door inward and stepped into the dark."
		mentions := []linker.Mention{
			makeTestMention(text, "gavin", core.NoteTypeCharacter, "Gavin", "Gavin"),
		}
		res, err := s.Summarize(ctx, tagInput(text, mentions))
		if err != nil {
			t.Fatalf("Summarize: %v", err)
		}
		want := []string{"Gavin shoved door", "stepped into dark"}
		if len(res.Beats) != len(want) || res.Beats[0] != want[0] || res.Beats[1] != want[1] {
			t.Fatalf("Beats = %v, want %v", res.Beats, want)
		}
	})

	t.Run("mid-sentence comma-parenthetical hedge stripped cleanly", func(t *testing.T) {
		t.Parallel()
		text := "Old Arthur, it seemed, had been running an archive."
		mentions := []linker.Mention{
			makeTestMention(text, "arthur", core.NoteTypeCharacter, "Arthur", "Arthur"),
		}
		res, err := s.Summarize(ctx, tagInput(text, mentions))
		if err != nil {
			t.Fatalf("Summarize: %v", err)
		}
		want := []string{"Arthur been running archive"}
		if len(res.Beats) != len(want) || res.Beats[0] != want[0] {
			t.Fatalf("Beats = %v, want %v", res.Beats, want)
		}
	})

	t.Run("terminal-punctuated quote splits from following action sentence", func(t *testing.T) {
		t.Parallel()
		text := "“Three weeks.” Alice set one mug on the radiator shelf and leaned her hip against the doorframe."
		mentions := []linker.Mention{
			makeTestMention(text, "alice", core.NoteTypeCharacter, "Alice", "Alice"),
		}
		res, err := s.Summarize(ctx, tagInput(text, mentions))
		if err != nil {
			t.Fatalf("Summarize: %v", err)
		}
		want := []string{"“Three weeks.”", "Alice set mug on shelf", "leaned hip against doorframe"}
		if len(res.Beats) != len(want) {
			t.Fatalf("Beats len = %d (%v), want %d (%v)", len(res.Beats), res.Beats, len(want), want)
		}
		for i, w := range want {
			if res.Beats[i] != w {
				t.Fatalf("Beats[%d] = %q, want %q", i, res.Beats[i], w)
			}
		}
	})

	t.Run("partitive of-subject, with-modified subject, and for-complement", func(t *testing.T) {
		t.Parallel()
		text := "Three inches of freezing estuary seep sloshed over Gavin’s steel toe-caps. " +
			"Across the table, the bloke with the welding pack was already spoiling for a fight."
		mentions := []linker.Mention{
			makeTestMention(text, "flat-three", core.NoteTypeLocation, "Flat Three", "Three"),
			makeTestMention(text, "gavin", core.NoteTypeCharacter, "Gavin", "Gavin"),
		}
		res, err := s.Summarize(ctx, tagInput(text, mentions))
		if err != nil {
			t.Fatalf("Summarize: %v", err)
		}
		want := []string{
			"seep sloshed over Gavin’s toe-caps",
			"bloke was spoiling for a fight",
		}
		if len(res.Beats) != len(want) || res.Beats[0] != want[0] || res.Beats[1] != want[1] {
			t.Fatalf("Beats = %v, want %v", res.Beats, want)
		}
	})

	t.Run("leading measure adjunct with noisy number alias and pair-of boots", func(t *testing.T) {
		t.Parallel()
		text := "Three feet to his right, a pair of steel-toed work boots stopped on the lino."
		mentions := []linker.Mention{
			makeTestMention(text, "flat-three", core.NoteTypeLocation, "Flat Three", "Three"),
		}
		res, err := s.Summarize(ctx, tagInput(text, mentions))
		if err != nil {
			t.Fatalf("Summarize: %v", err)
		}
		want := []string{"boots stopped on lino"}
		if len(res.Beats) != len(want) || res.Beats[0] != want[0] {
			t.Fatalf("Beats = %v, want %v", res.Beats, want)
		}
	})

	t.Run("by-passive participle not promoted and weekday time tail ignored", func(t *testing.T) {
		t.Parallel()
		text1 := "A dull throb pulsed behind Gavin’s elbow, chased by the faint taste of copper."
		mentions1 := []linker.Mention{
			makeTestMention(text1, "gavin", core.NoteTypeCharacter, "Gavin", "Gavin"),
		}
		res1, err := s.Summarize(ctx, tagInput(text1, mentions1))
		if err != nil {
			t.Fatalf("Summarize text1: %v", err)
		}
		if len(res1.Beats) != 1 || res1.Beats[0] != "throb pulsed behind Gavin’s elbow" {
			t.Fatalf("text1 Beats = %v, want [throb pulsed behind Gavin’s elbow]", res1.Beats)
		}

		text2 := "Three loops of tape had come off the front railings Monday morning."
		mentions2 := []linker.Mention{
			makeTestMention(text2, "flat-three", core.NoteTypeLocation, "Flat Three", "Three"),
		}
		res2, err := s.Summarize(ctx, tagInput(text2, mentions2))
		if err != nil {
			t.Fatalf("Summarize text2: %v", err)
		}
		if len(res2.Beats) != 1 || res2.Beats[0] != "tape come off railings" {
			t.Fatalf("text2 Beats = %v, want [tape come off railings]", res2.Beats)
		}
	})

	t.Run("container of-subject, determiner-bounded noun, and governed entity rescue", func(t *testing.T) {
		t.Parallel()
		text1 := "Every stack of mouldering West Silby Echo newsprint was gone."
		mentions1 := []linker.Mention{
			makeTestMention(text1, "west-silby", core.NoteTypeLocation, "West Silby", "West Silby"),
		}
		res1, err := s.Summarize(ctx, tagInput(text1, mentions1))
		if err != nil {
			t.Fatalf("Summarize text1: %v", err)
		}
		if len(res1.Beats) != 1 || res1.Beats[0] != "stack of West Silby newsprint was gone" {
			t.Fatalf("text1 Beats = %v, want [stack of West Silby newsprint was gone]", res1.Beats)
		}

		text2 := "Gavin pinned the lid down with a Stanley knife outside the Civic Centre’s iron gates."
		mentions2 := []linker.Mention{
			makeTestMention(text2, "gavin", core.NoteTypeCharacter, "Gavin", "Gavin"),
			makeTestMention(text2, "stanley", core.NoteTypeObject, "Stanley", "Stanley"),
			makeTestMention(text2, "civic-centre", core.NoteTypeLocation, "Civic Centre", "Civic Centre"),
		}
		res2, err := s.Summarize(ctx, tagInput(text2, mentions2))
		if err != nil {
			t.Fatalf("Summarize text2: %v", err)
		}
		if len(res2.Beats) != 1 {
			t.Fatalf("text2 Beats len = %d (%v), want 1", len(res2.Beats), res2.Beats)
		}
		for _, wantPart := range []string{"Gavin pinned lid down", "with Stanley knife", "Civic Centre’s gates"} {
			if !strings.Contains(res2.Beats[0], wantPart) {
				t.Fatalf("text2 Beat = %q, missing %q", res2.Beats[0], wantPart)
			}
		}
	})
}

func TestHeuristicSummarizerCrossNovelPatterns(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s := NewHeuristicSummarizer(Config{})

	t.Run("inline scare quotes do not trigger fake dialogue speech tags", func(t *testing.T) {
		t.Parallel()
		text := `Whitehall had signed a contract for its "integrated welfare pods", while Barb was rationing slips.`
		mentions := []linker.Mention{
			makeTestMention(text, "barb", core.NoteTypeCharacter, "Barb", "Barb"),
		}
		res, err := s.Summarize(ctx, tagInput(text, mentions))
		if err != nil {
			t.Fatalf("Summarize: %v", err)
		}
		joined := strings.Join(res.Beats, " | ")
		if strings.Contains(joined, " — ") {
			t.Fatalf("scare quote triggered fake speech tag separator in %v", res.Beats)
		}
		if len(res.Beats) != 2 {
			t.Fatalf("expected 2 narrative beats, got %v", res.Beats)
		}
		if !strings.Contains(res.Beats[1], "Barb was rationing slips") {
			t.Fatalf("Beats[1] = %q, want Barb was rationing slips", res.Beats[1])
		}
	})

	t.Run("uncontracted negated auxiliaries preserved", func(t *testing.T) {
		t.Parallel()
		res1, err := s.Summarize(ctx, tagInput("The pain did not stop for three days.", nil))
		if err != nil {
			t.Fatalf("Summarize res1: %v", err)
		}
		if len(res1.Beats) != 1 || res1.Beats[0] != "pain did not stop" {
			t.Fatalf("res1 Beats = %v, want [pain did not stop]", res1.Beats)
		}

		res2, err := s.Summarize(ctx, tagInput("My guts did not wait twenty-six weeks.", nil))
		if err != nil {
			t.Fatalf("Summarize res2: %v", err)
		}
		if len(res2.Beats) != 1 || res2.Beats[0] != "guts did not wait twenty-six weeks" {
			t.Fatalf("res2 Beats = %v, want [guts did not wait twenty-six weeks]", res2.Beats)
		}
	})

	t.Run("leading infinitive purpose clause does not hijack finite root verb", func(t *testing.T) {
		t.Parallel()
		text := "To reach the cleaner's sluice room at the far end, " +
			"Barb had to push the wheeled mop bucket down the corridor."
		mentions := []linker.Mention{
			makeTestMention(text, "barb", core.NoteTypeCharacter, "Barb", "Barb"),
		}
		res, err := s.Summarize(ctx, tagInput(text, mentions))
		if err != nil {
			t.Fatalf("Summarize: %v", err)
		}
		if len(res.Beats) != 1 || res.Beats[0] != "Barb had to push bucket down corridor" {
			t.Fatalf("Beats = %v, want [Barb had to push bucket down corridor]", res.Beats)
		}
	})

	t.Run("contact relative clause in PP and among entity rescue", func(t *testing.T) {
		t.Parallel()
		text := "He’d got a specially modified computer from a contact he had among the Aetherics."
		mentions := []linker.Mention{
			makeTestMention(text, "aetherics", core.NoteTypeFaction, "Aetherics", "the Aetherics"),
		}
		res, err := s.Summarize(ctx, tagInput(text, mentions))
		if err != nil {
			t.Fatalf("Summarize: %v", err)
		}
		if len(res.Beats) != 1 || res.Beats[0] != "He’d got computer from contact among the Aetherics" {
			t.Fatalf("Beats = %v, want [He’d got computer from contact among the Aetherics]", res.Beats)
		}
	})

	t.Run("measure comparative, numeric reading, and twice adverb", func(t *testing.T) {
		t.Parallel()
		r1, err := s.Summarize(ctx, tagInput("I was ten pounds lighter.", nil))
		if err != nil {
			t.Fatalf("Summarize r1: %v", err)
		}
		if len(r1.Beats) != 1 || r1.Beats[0] != "I was ten pounds lighter" {
			t.Fatalf("r1 Beats = %v, want [I was ten pounds lighter]", r1.Beats)
		}

		r2, err := s.Summarize(ctx, tagInput("Her wall clock read 09:12.", nil))
		if err != nil {
			t.Fatalf("Summarize r2: %v", err)
		}
		if len(r2.Beats) != 1 || r2.Beats[0] != "clock read 09:12" {
			t.Fatalf("r2 Beats = %v, want [clock read 09:12]", r2.Beats)
		}

		r3, err := s.Summarize(ctx, tagInput("Gary struck the concrete lip twice.", nil))
		if err != nil {
			t.Fatalf("Summarize r3: %v", err)
		}
		if len(r3.Beats) != 1 || r3.Beats[0] != "Gary struck lip" {
			t.Fatalf("r3 Beats = %v, want [Gary struck lip]", r3.Beats)
		}
	})

	t.Run("descriptive mid-subject appositive, ditransitive object, and out-of PP", func(t *testing.T) {
		t.Parallel()
		text := "Keira Bell, twenty-seven with dark hair pinned back and blue nitrile gloves snapped snug around her wrists, " +
			"stepped out from the glass partition. She gave Shank a brisk nod. He nearly jumped out of his skin."
		mentions := []linker.Mention{
			makeTestMention(text, "keira", core.NoteTypeCharacter, "Keira Bell", "Keira Bell"),
			makeTestMention(text, "shank", core.NoteTypeCharacter, "Shank", "Shank"),
		}
		res, err := s.Summarize(ctx, tagInput(text, mentions))
		if err != nil {
			t.Fatalf("Summarize: %v", err)
		}
		want := []string{
			"Keira Bell stepped out from partition",
			"She gave Shank nod",
			"He jumped out of skin",
		}
		if len(res.Beats) != len(want) {
			t.Fatalf("Beats len = %d (%v), want %d (%v)", len(res.Beats), res.Beats, len(want), want)
		}
		for i, w := range want {
			if res.Beats[i] != w {
				t.Fatalf("Beats[%d] = %q, want %q", i, res.Beats[i], w)
			}
		}
	})
}

func TestHeuristicSummarizerConcurrentAccess(t *testing.T) {
	t.Parallel()
	s := NewHeuristicSummarizer(Config{})
	samples := []string{
		"Kael walked quietly down the narrow street toward the Iron Gate.",
		`"Stay close," Mara whispered softly.`,
		"Nothing.",
	}
	var wg sync.WaitGroup
	for g := range 6 {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for i := range 15 {
				txt := samples[(id+i)%len(samples)]
				res, err := s.Summarize(context.Background(), ParagraphInput{Text: txt})
				if err != nil || len(res.Beats) == 0 {
					t.Errorf("worker %d iter %d unexpected result: %+v err=%v", id, i, res, err)
				}
			}
		}(g)
	}
	wg.Wait()
}
