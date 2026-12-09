package studiocore_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/darkliquid/novel/pkg/studiocore"
)

func reconstructTokens(tokens []studiocore.DiffToken) string {
	var sb strings.Builder
	for _, tok := range tokens {
		sb.WriteString(tok.Text)
	}
	return sb.String()
}

func TestDiffWordsBasicIdenticalAndEmpty(t *testing.T) {
	t.Parallel()

	t.Run("basic word survival and verbatim reconstruction", func(t *testing.T) {
		t.Parallel()
		baseline := "The quick, brown fox—jumped over the lazy dog."
		live := "The fox—jumped over the sleeping dog."
		res := studiocore.DiffWords(baseline, live)

		if got := reconstructTokens(res.Tokens); got != baseline {
			t.Fatalf("reconstructed baseline = %q, want %q", got, baseline)
		}
		if res.BaselineWords != 9 {
			t.Fatalf("BaselineWords = %d, want 9", res.BaselineWords)
		}
		if res.LiveWords != 7 {
			t.Fatalf("LiveWords = %d, want 7", res.LiveWords)
		}
		if res.WordDelta != -2 {
			t.Fatalf("WordDelta = %d, want -2", res.WordDelta)
		}
		// 6 words kept ("The", "fox", "jumped", "over", "the", "dog") out of max(9,7)=9 -> 3/9 = 33%.
		if res.ChangedPct != 33 {
			t.Fatalf("ChangedPct = %d, want 33", res.ChangedPct)
		}

		// Verify removed words ("quick", "brown", "lazy") and interior separator between "quick" and "brown".
		removedWords := make(map[string]bool)
		var sepBetweenQuickBrown *studiocore.DiffToken
		var sepBeforeQuick *studiocore.DiffToken
		for i := range res.Tokens {
			tok := &res.Tokens[i]
			if tok.IsWord && tok.Kind == studiocore.DiffRemoved {
				removedWords[tok.Text] = true
			}
			if !tok.IsWord && tok.Text == ", " {
				sepBetweenQuickBrown = tok
			}
			if !tok.IsWord && i == 1 {
				sepBeforeQuick = tok
			}
		}
		for _, want := range []string{"quick", "brown", "lazy"} {
			if !removedWords[want] {
				t.Fatalf("expected word %q to be marked DiffRemoved; got removed=%v", want, removedWords)
			}
		}
		if len(removedWords) != 3 {
			t.Fatalf("removedWords = %v, want exactly 3 removed words", removedWords)
		}
		if sepBetweenQuickBrown == nil || sepBetweenQuickBrown.Kind != studiocore.DiffRemoved {
			t.Fatalf("expected separator ', ' between removed words to be DiffRemoved, got %+v", sepBetweenQuickBrown)
		}
		if sepBeforeQuick == nil || sepBeforeQuick.Kind != studiocore.DiffKept {
			t.Fatalf("expected separator between kept and removed word to be DiffKept, got %+v", sepBeforeQuick)
		}
	})

	t.Run("identical strings yield zero percent changed", func(t *testing.T) {
		t.Parallel()
		prose := "Clockwork gears ticked softly in the dark cellar."
		res := studiocore.DiffWords(prose, prose)
		if got := reconstructTokens(res.Tokens); got != prose {
			t.Fatalf("reconstructed = %q, want %q", got, prose)
		}
		if res.ChangedPct != 0 || res.WordDelta != 0 || res.BaselineWords != 8 || res.LiveWords != 8 {
			t.Fatalf("unexpected identical result: %+v", res)
		}
		for _, tok := range res.Tokens {
			if tok.Kind != studiocore.DiffKept {
				t.Fatalf("expected all tokens DiffKept for identical prose, got %+v", tok)
			}
		}
	})

	t.Run("empty live yields 100 percent changed", func(t *testing.T) {
		t.Parallel()
		baseline := "Every word vanished."
		res := studiocore.DiffWords(baseline, "")
		if got := reconstructTokens(res.Tokens); got != baseline {
			t.Fatalf("reconstructed = %q, want %q", got, baseline)
		}
		if res.BaselineWords != 3 || res.LiveWords != 0 || res.WordDelta != -3 || res.ChangedPct != 100 {
			t.Fatalf("unexpected empty-live result: %+v", res)
		}
		for _, tok := range res.Tokens {
			if tok.IsWord && tok.Kind != studiocore.DiffRemoved {
				t.Fatalf("expected word %q to be DiffRemoved", tok.Text)
			}
		}
	})

	t.Run("empty both yields zero percent changed", func(t *testing.T) {
		t.Parallel()
		res := studiocore.DiffWords("", "")
		if len(res.Tokens) != 0 || res.BaselineWords != 0 || res.LiveWords != 0 ||
			res.WordDelta != 0 || res.ChangedPct != 0 {
			t.Fatalf("unexpected empty-both result: %+v", res)
		}
	})

	t.Run("unicode and smart apostrophe normalization", func(t *testing.T) {
		t.Parallel()
		baseline := "Don\u2019t touch the café\u2019s well-lit naïve lantern."
		live := "don't touch the CAFÉ's well-lit Naïve lantern."
		res := studiocore.DiffWords(baseline, live)
		if got := reconstructTokens(res.Tokens); got != baseline {
			t.Fatalf("reconstructed = %q, want %q", got, baseline)
		}
		if res.ChangedPct != 0 || res.WordDelta != 0 {
			t.Fatalf("expected normalized match with 0%% change, got %+v", res)
		}
	})

	t.Run("large scene over 600 differing words uses bounded fallback", func(t *testing.T) {
		t.Parallel()
		const totalWords = 700
		baseWords := make([]string, totalWords)
		liveWords := make([]string, totalWords)
		for i := range totalWords {
			baseWords[i] = fmt.Sprintf("alpha%03d", i)
			if i%2 == 0 {
				liveWords[i] = fmt.Sprintf("alpha%03d", i)
			} else {
				liveWords[i] = fmt.Sprintf("beta%03d", i)
			}
		}
		// Ensure first and last words differ so prefix/suffix stripping leaves >600 mid words.
		liveWords[0] = "startdiff"
		liveWords[totalWords-1] = "enddiff"

		baseline := strings.Join(baseWords, " ")
		live := strings.Join(liveWords, " ")
		res := studiocore.DiffWords(baseline, live)
		if got := reconstructTokens(res.Tokens); got != baseline {
			t.Fatalf("large fallback failed verbatim reconstruction")
		}
		if res.BaselineWords != totalWords || res.LiveWords != totalWords || res.WordDelta != 0 {
			t.Fatalf("unexpected large counts: %+v", res)
		}
		// Roughly half kept (349/700 kept -> 50% changed).
		if res.ChangedPct < 45 || res.ChangedPct > 55 {
			t.Fatalf("expected ~50%% changed on half-replaced large scene, got %d%%", res.ChangedPct)
		}
	})

	t.Run("duplicate words preserve exact LCS survival count", func(t *testing.T) {
		t.Parallel()
		baseline := "alpha beta alpha gamma delta"
		live := "alpha alpha beta delta"
		res := studiocore.DiffWords(baseline, live)
		if got := reconstructTokens(res.Tokens); got != baseline {
			t.Fatalf("reconstructed = %q, want %q", got, baseline)
		}
		kept := 0
		for _, tok := range res.Tokens {
			if tok.IsWord && tok.Kind == studiocore.DiffKept {
				kept++
			}
		}
		// Exact LCS of [alpha beta alpha gamma delta] and [alpha alpha beta delta] has length 3.
		if kept != 3 {
			t.Fatalf("kept words = %d, want 3 (tokens=%+v)", kept, res.Tokens)
		}
	})

	t.Run("repeated word dense pairs fall back safely", func(t *testing.T) {
		t.Parallel()
		const repeats = 200
		base := "start " + strings.Repeat("echo ", repeats) + "end"
		live := "begin " + strings.Repeat("echo ", repeats) + "finish"
		res := studiocore.DiffWords(base, live)
		if got := reconstructTokens(res.Tokens); got != base {
			t.Fatalf("dense pair fallback failed verbatim reconstruction")
		}
		if res.BaselineWords != repeats+2 || res.LiveWords != repeats+2 {
			t.Fatalf("unexpected counts: %+v", res)
		}
		if res.ChangedPct > 5 {
			t.Fatalf("expected low ChangedPct for mostly identical repeated words, got %d%%", res.ChangedPct)
		}
	})
}

func TestAlignParagraphSemanticAndFallback(t *testing.T) {
	t.Parallel()

	baseline := []string{
		"Morning fog drifted across the harbor piers while fishermen coiled wet rope.",
		"Elena checked the brass astrolabe tucked inside her heavy wool coat pocket.",
		"The lighthouse bell tolled three times, echoing off the black basalt cliffs.",
		"In the market square, merchants unpacked crates of salt, amber, and dried figs.",
		"Captain Vance unfolded the stained sea chart across the tavern oak table.",
		"Rain hammered the leaded windows as thunder rolled over the outer shoals.",
	}

	t.Run("moved or split paragraph matches semantically inside window", func(t *testing.T) {
		t.Parallel()
		// Paragraph originally at index 4, now appearing at live index 2 (offset by 2 within +-4 window).
		livePara := "Captain Vance spread the stained sea chart over the battered oak tavern table."
		got := studiocore.AlignParagraph(baseline, livePara, 2, 6)
		if got != 4 {
			t.Fatalf("AlignParagraph semantic match = %d, want 4", got)
		}
	})

	t.Run("completely rewritten zero-overlap falls back to proportional index", func(t *testing.T) {
		t.Parallel()
		livePara := "Quantum satellites orbited Jupiter silently beneath cobalt nebulae."
		// liveIdx=3 of liveTotal=6 -> proportional index 3 in len=6 baseline.
		got := studiocore.AlignParagraph(baseline, livePara, 3, 6)
		if got != 3 {
			t.Fatalf("AlignParagraph zero-overlap fallback = %d, want 3", got)
		}
		// Proportional scaling when lengths differ: liveIdx=2 of liveTotal=3 -> last index 5.
		gotScaled := studiocore.AlignParagraph(baseline, livePara, 2, 3)
		if gotScaled != 5 {
			t.Fatalf("AlignParagraph scaled fallback = %d, want 5", gotScaled)
		}
	})

	t.Run("empty baseline returns zero", func(t *testing.T) {
		t.Parallel()
		got := studiocore.AlignParagraph(nil, "Any live paragraph text.", 3, 5)
		if got != 0 {
			t.Fatalf("AlignParagraph(nil, ...) = %d, want 0", got)
		}
		gotEmpty := studiocore.AlignParagraph([]string{}, "Any live paragraph text.", 0, 1)
		if gotEmpty != 0 {
			t.Fatalf("AlignParagraph([], ...) = %d, want 0", gotEmpty)
		}
	})

	t.Run("single paragraph edge cases", func(t *testing.T) {
		t.Parallel()
		single := []string{"Only baseline paragraph in this short scene."}
		if got := studiocore.AlignParagraph(single, "Unrelated rewrite.", 0, 1); got != 0 {
			t.Fatalf("AlignParagraph single (0/1) = %d, want 0", got)
		}
		if got := studiocore.AlignParagraph(single, "Unrelated rewrite.", 5, 10); got != 0 {
			t.Fatalf("AlignParagraph single (5/10) = %d, want 0", got)
		}
		if got := studiocore.AlignParagraph(baseline, "", 0, 1); got != 0 {
			t.Fatalf("AlignParagraph single live (0/1) = %d, want 0", got)
		}
	})
}
