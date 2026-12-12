package nlp_test

import (
	"strings"
	"sync"
	"testing"

	"github.com/darkliquid/novel/pkg/lint/forensic"
	"github.com/darkliquid/novel/pkg/nlp"
)

func assertTokensAligned(t *testing.T, text string, tokens []nlp.Token) {
	t.Helper()
	prevEnd := 0
	for i, tok := range tokens {
		if tok.StartByte < 0 || tok.EndByte > len(text) || tok.StartByte >= tok.EndByte {
			t.Fatalf("token[%d] (%q) has invalid byte span [%d,%d) for len %d",
				i, tok.Text, tok.StartByte, tok.EndByte, len(text))
		}
		if !nlp.IsRuneBoundary(text, tok.StartByte) || !nlp.IsRuneBoundary(text, tok.EndByte) {
			t.Fatalf("token[%d] (%q) span [%d,%d) not on UTF-8 rune boundaries",
				i, tok.Text, tok.StartByte, tok.EndByte)
		}
		if tok.StartByte < prevEnd {
			t.Fatalf("token[%d] (%q) overlaps previous token: start=%d < prevEnd=%d",
				i, tok.Text, tok.StartByte, prevEnd)
		}
		if got := text[tok.StartByte:tok.EndByte]; got != tok.Text {
			t.Fatalf("token[%d] text=%q, text[%d:%d]=%q", i, tok.Text, tok.StartByte, tok.EndByte, got)
		}
		prevEnd = tok.EndByte
	}
}

func TestTaggerNilSafe(t *testing.T) {
	var nilTagger *nlp.Tagger
	text := `"Wait," Mara said softly.`

	tp := nilTagger.TagParagraph(text, nil)
	if tp.Text != text {
		t.Fatalf("TagParagraph Text = %q, want %q", tp.Text, text)
	}
	if len(tp.DialogueSpans) != 1 {
		t.Fatalf("DialogueSpans len = %d, want 1", len(tp.DialogueSpans))
	}
	if len(tp.Tokens) == 0 {
		t.Fatal("expected non-empty non-dialogue tokens from nil tagger")
	}
	assertTokensAligned(t, text, tp.Tokens)

	plain := nilTagger.TagPlain(text)
	if len(plain) == 0 {
		t.Fatal("expected non-empty plain tokens from nil tagger")
	}
	assertTokensAligned(t, text, plain)
}

func TestTaggerEmptyAndWhitespace(t *testing.T) {
	tagger := nlp.NewTagger()
	for _, input := range []string{"", "   \t\n  "} {
		tp := tagger.TagParagraph(input, nil)
		if tp.Text != input || len(tp.Tokens) != 0 || len(tp.DialogueSpans) != 0 {
			t.Fatalf("TagParagraph(%q) = %+v, want empty spans and tokens", input, tp)
		}
		if got := tagger.TagPlain(input); len(got) != 0 {
			t.Fatalf("TagPlain(%q) = %+v, want nil/empty", input, got)
		}
	}
}

func TestTagParagraphDialogueMaskingAndUTF8Offsets(t *testing.T) {
	tagger := nlp.NewTagger()
	seg := forensic.NewSegmenter(nil, nil)
	text := "“Don’t move,” Kael’s voice trembled — naïve &rsquo;til dawn."

	tp := tagger.TagParagraph(text, seg)
	if len(tp.DialogueSpans) != 1 {
		t.Fatalf("DialogueSpans = %+v, want 1 span", tp.DialogueSpans)
	}
	assertTokensAligned(t, text, tp.Tokens)

	d := tp.DialogueSpans[0]
	for _, tok := range tp.Tokens {
		if tok.StartByte < d.End && tok.EndByte > d.Start {
			t.Fatalf("token %+v overlaps dialogue span %+v", tok, d)
		}
		if strings.Contains(tok.Text, "Quote") {
			t.Fatalf("placeholder leaked into tokens: %+v", tok)
		}
	}

	var foundKael, foundTrembled bool
	for _, tok := range tp.Tokens {
		if tok.Lower == "kael" {
			foundKael = true
		}
		if tok.Lower == "trembled" && strings.HasPrefix(tok.Tag, "VB") {
			foundTrembled = true
		}
	}
	if !foundKael || !foundTrembled {
		t.Fatalf("expected Kael and verb trembled in tokens: %+v", tp.Tokens)
	}
}

func TestTagPlainIncludesDialogueAndContractions(t *testing.T) {
	tagger := nlp.NewTagger()
	text := "“She’s not afraid,” he whispered."

	tokens := tagger.TagPlain(text)
	assertTokensAligned(t, text, tokens)

	var foundContraction, foundNot, foundWhispered bool
	for _, tok := range tokens {
		if tok.Lower == "'s" && nlp.IsBeVerb(tok.Lower) {
			foundContraction = true
		}
		if tok.Lower == "not" && nlp.IsEssentialAdverb(tok.Lower) {
			foundNot = true
		}
		if tok.Lower == "whispered" && nlp.IsSpeechVerb(tok.Lower) {
			foundWhispered = true
		}
	}
	if !foundContraction || !foundNot || !foundWhispered {
		t.Fatalf("expected contraction 's, not, and whispered in plain tokens: %+v", tokens)
	}
}

func TestTaggerConcurrentUse(t *testing.T) {
	tagger := nlp.NewTagger()
	inputs := []string{
		`Kael walked quietly down the narrow street.`,
		`"We're late," Mara snapped bitterly.`,
		`The sky was unbearably dark above the harbor.`,
		`“He didn’t answer,” Elena murmured, turning away.`,
	}

	const goroutines = 8
	const iterations = 10

	var wg sync.WaitGroup
	wg.Add(goroutines)
	for g := range goroutines {
		go func(id int) {
			defer wg.Done()
			seg := forensic.NewSegmenter(nil, nil)
			for i := range iterations {
				text := inputs[(id+i)%len(inputs)]
				tp := tagger.TagParagraph(text, seg)
				if len(tp.Tokens) == 0 {
					t.Errorf("goroutine %d iter %d: got 0 tokens for %q", id, i, text)
				}
				for _, tok := range tp.Tokens {
					if tok.StartByte < 0 || tok.EndByte > len(text) || tok.StartByte >= tok.EndByte {
						t.Errorf("goroutine %d iter %d: invalid span %+v", id, i, tok)
					}
				}
				plain := tagger.TagPlain(text)
				if len(plain) == 0 {
					t.Errorf("goroutine %d iter %d: got 0 plain tokens for %q", id, i, text)
				}
			}
		}(g)
	}
	wg.Wait()
}

func TestLexicalHelpers(t *testing.T) {
	if !nlp.IsLinkingVerb("was") || !nlp.IsLinkingVerb("seemed") || nlp.IsLinkingVerb("walked") {
		t.Fatal("IsLinkingVerb mismatch")
	}
	if !nlp.IsBeVerb("was") || !nlp.IsBeVerb("'m") || !nlp.IsBeVerb("'re") || nlp.IsBeVerb("seemed") {
		t.Fatal("IsBeVerb mismatch")
	}
	if !nlp.IsEssentialAdverb("not") || !nlp.IsEssentialAdverb("n't") || !nlp.IsEssentialAdverb("away") ||
		nlp.IsEssentialAdverb("quietly") {
		t.Fatal("IsEssentialAdverb mismatch")
	}
	if !nlp.IsSpeechVerb("said") || !nlp.IsSpeechVerb("snapped") || !nlp.IsSpeechVerb("warned") ||
		nlp.IsSpeechVerb("walked") {
		t.Fatal("IsSpeechVerb mismatch")
	}
	if !nlp.IsPunctTag(".", ".") || !nlp.IsPunctTag("NN", "—") || !nlp.IsPunctTag(",", "") ||
		nlp.IsPunctTag("NN", "word") || nlp.IsPunctTag("NN", "") {
		t.Fatal("IsPunctTag mismatch")
	}

	s := "a—b"
	if !nlp.IsRuneBoundary(s, 0) || !nlp.IsRuneBoundary(s, 1) || nlp.IsRuneBoundary(s, 2) ||
		!nlp.IsRuneBoundary(s, 4) || !nlp.IsRuneBoundary(s, len(s)) ||
		nlp.IsRuneBoundary(s, -1) || nlp.IsRuneBoundary(s, len(s)+1) {
		t.Fatal("IsRuneBoundary mismatch")
	}
}

func TestIsPredicateAdjective(t *testing.T) {
	tokens := []nlp.Token{
		{Text: "The", Lower: "the", Tag: "DT"},
		{Text: "sky", Lower: "sky", Tag: "NN"},
		{Text: "was", Lower: "was", Tag: "VBD"},
		{Text: "not", Lower: "not", Tag: "RB"},
		{Text: "very", Lower: "very", Tag: "RB"},
		{Text: "dark", Lower: "dark", Tag: "JJ"},
		{Text: "The", Lower: "the", Tag: "DT"},
		{Text: "dark", Lower: "dark", Tag: "JJ"},
		{Text: "sky", Lower: "sky", Tag: "NN"},
	}

	if !nlp.IsPredicateAdjective(tokens, 5) {
		t.Fatal("expected 'dark' after 'was not very' to be a predicate adjective")
	}
	if nlp.IsPredicateAdjective(tokens, 7) {
		t.Fatal("expected attributive 'dark' after 'The' not to be a predicate adjective")
	}
	if nlp.IsPredicateAdjective(tokens, 0) || nlp.IsPredicateAdjective(tokens, len(tokens)) {
		t.Fatal("expected out-of-range / index-0 calls to return false")
	}
}

func TestExtractProperNounPhrases(t *testing.T) {
	tagger := nlp.NewTagger()

	if got := tagger.ExtractProperNounPhrases("   "); len(got) != 0 {
		t.Fatalf("expected empty phrases for whitespace, got %+v", got)
	}

	text := `"STOP! NO! WAIT!" Vesper shouted across West Silby while Mara watched.`
	got := tagger.ExtractProperNounPhrases(text)

	var foundVesper, foundWestSilby, foundMara bool
	for _, ph := range got {
		switch ph {
		case "Vesper":
			foundVesper = true
		case "West Silby":
			foundWestSilby = true
		case "Mara":
			foundMara = true
		case "STOP", "NO", "WAIT":
			t.Fatalf("expected ALL-CAPS shouted word %q to be suppressed, got %+v", ph, got)
		}
	}
	if !foundVesper || !foundWestSilby || !foundMara {
		t.Fatalf("expected Vesper, West Silby, and Mara in %+v", got)
	}

	var nilTagger *nlp.Tagger
	if nilGot := nilTagger.ExtractProperNounPhrases("Vesper walked home."); len(nilGot) == 0 {
		t.Fatal("expected nil receiver ExtractProperNounPhrases to work")
	}
}

func TestExtractEntitiesAndConcurrency(t *testing.T) {
	tagger := nlp.NewTagger()

	if got := tagger.ExtractEntities("   "); len(got) != 0 {
		t.Fatalf("expected empty entities for whitespace, got %+v", got)
	}

	sample := "John Smith met Mary Jones in London before joining the United Nations."
	ents := tagger.ExtractEntities(sample)
	if len(ents) == 0 {
		t.Fatalf("expected non-empty entities for %q", sample)
	}

	labels := make(map[string]string, len(ents))
	for _, e := range ents {
		labels[e.Text] = e.Label
	}
	if labels["London"] != "GPE" && labels["London"] != "LOC" {
		t.Fatalf("expected London to be tagged GPE/LOC, got %+v", ents)
	}
	if labels["John Smith"] != "PERSON" && labels["Mary Jones"] != "PERSON" {
		t.Fatalf("expected a PERSON entity in %+v", ents)
	}
	if labels["United Nations"] != "ORGANIZATION" && labels["United Nations"] != "ORG" {
		t.Fatalf("expected United Nations to be tagged ORGANIZATION/ORG, got %+v", ents)
	}

	var nilTagger *nlp.Tagger
	if nilEnts := nilTagger.ExtractEntities(sample); len(nilEnts) == 0 {
		t.Fatal("expected nil receiver ExtractEntities to return entities")
	}

	const goroutines = 6
	const iterations = 5
	var wg sync.WaitGroup
	wg.Add(goroutines)
	for range goroutines {
		go func() {
			defer wg.Done()
			for range iterations {
				got := tagger.ExtractEntities(sample)
				if len(got) == 0 {
					t.Errorf("concurrent ExtractEntities returned 0 entities")
				}
			}
		}()
	}
	wg.Wait()
}
