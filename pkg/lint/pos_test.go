package lint_test

import (
	"strings"
	"testing"

	"github.com/darkliquid/novel/pkg/lint"
	"github.com/darkliquid/novel/pkg/nlp"
)

func TestAnalyzePOSTenseDrift(t *testing.T) {
	t.Parallel()
	tagger := nlp.NewTagger()

	prose := "Elena stepped onto the wet pier and checked the iron latch. " +
		"She pulled her wool coat tighter against the wind. " +
		"Suddenly she grabs the rusted railing and stares into the fog."

	rep := lint.AnalyzePOS(prose, false, "", tagger)
	if rep.Tense.Dominant != "past" {
		t.Fatalf("expected dominant tense 'past', got %+v", rep.Tense)
	}
	if rep.Tense.PastCount < 3 || rep.Tense.PresentCount == 0 {
		t.Fatalf("expected past verbs and stray present verb, got %+v", rep.Tense)
	}
	if len(rep.Tense.DriftHits) == 0 {
		t.Fatalf("expected tense drift hits for stray present verbs, got %+v", rep.Tense)
	}
	foundPresent := false
	for _, h := range rep.Tense.DriftHits {
		if h.Kind != "tense_drift" {
			t.Fatalf("unexpected hit kind %q", h.Kind)
		}
		if strings.EqualFold(h.Match, "grabs") || strings.EqualFold(h.Match, "stares") {
			foundPresent = true
		}
	}
	if !foundPresent {
		t.Fatalf("expected drift hit for 'grabs' or 'stares', got %+v", rep.Tense.DriftHits)
	}

	// Explicit expectedTense: "present" should flag past verbs as drift even when past is dominant.
	repPresent := lint.AnalyzePOS(prose, false, "Present tense", tagger)
	if repPresent.Tense.Expected != "present" {
		t.Fatalf("expected normalized expected tense 'present', got %q", repPresent.Tense.Expected)
	}
	if len(repPresent.Tense.DriftHits) == 0 {
		t.Fatalf("expected drift hits for past verbs when expectedTense is present, got %+v", repPresent.Tense)
	}
	foundPast := false
	for _, h := range repPresent.Tense.DriftHits {
		if strings.EqualFold(h.Match, "stepped") || strings.EqualFold(h.Match, "pulled") {
			foundPast = true
		}
	}
	if !foundPast {
		t.Fatalf("expected drift hit for past verb ('stepped'/'pulled'), got %+v", repPresent.Tense.DriftHits)
	}
}

func TestAnalyzePOSPassiveVoiceVsStativeAndActive(t *testing.T) {
	t.Parallel()
	tagger := nlp.NewTagger()

	passiveProse := "The glass lantern was shattered by the gale. The iron gate was quickly locked."
	rep := lint.AnalyzePOS(passiveProse, false, "", tagger)
	if rep.PassiveVoicePer1K <= 0 || len(rep.PassiveExamples) < 2 {
		t.Fatalf("expected at least 2 passive hits, got rate=%.2f examples=%+v",
			rep.PassiveVoicePer1K, rep.PassiveExamples)
	}

	nonPassiveProse := "Marcus was tired after the march. Elena had broken the wax seal before noon."
	cleanRep := lint.AnalyzePOS(nonPassiveProse, false, "", tagger)
	if cleanRep.PassiveVoicePer1K != 0 || len(cleanRep.PassiveExamples) != 0 {
		t.Fatalf("expected 0 passive hits for stative/active prose, got rate=%.2f examples=%+v",
			cleanRep.PassiveVoicePer1K, cleanRep.PassiveExamples)
	}
}

func TestAnalyzePOSProgressiveCrutches(t *testing.T) {
	t.Parallel()
	tagger := nlp.NewTagger()

	prose := "He was walking along the gravel road while the hounds were quietly barking behind the fence."
	rep := lint.AnalyzePOS(prose, false, "", tagger)
	if rep.ProgressivePer1K <= 0 || len(rep.ProgressiveExamples) < 2 {
		t.Fatalf("expected 2 progressive crutches, got rate=%.2f examples=%+v",
			rep.ProgressivePer1K, rep.ProgressiveExamples)
	}
	if rep.ProgressiveExamples[0].Kind != "progressive_crutch" {
		t.Fatalf("unexpected kind %q", rep.ProgressiveExamples[0].Kind)
	}
}

func TestAnalyzePOSSyntacticOpenerRuns(t *testing.T) {
	t.Parallel()
	tagger := nlp.NewTagger()

	prose := "Running down the alley, she clutched the satchel. " +
		"Gasping for air, she rounded the corner. " +
		"Reaching the cellar door, she shoved it open."
	rep := lint.AnalyzePOS(prose, false, "", tagger)
	if len(rep.SyntacticOpenerRuns) != 1 {
		t.Fatalf("expected 1 syntactic opener run, got %+v", rep.SyntacticOpenerRuns)
	}
	run := rep.SyntacticOpenerRuns[0]
	if run.Pattern != "VBG" || run.RunLength != 3 || run.EndingSentence != 3 {
		t.Fatalf("expected VBG run of length 3 ending at sentence 3, got %+v", run)
	}
}

func TestAnalyzePOSAdverbsAdjectiveStacksAndDialogueTags(t *testing.T) {
	t.Parallel()
	tagger := nlp.NewTagger()

	prose := "She walked slowly past the big, heavy, ancient cellar.\n\n" +
		`"Get out," she shouted angrily.`

	rep := lint.AnalyzePOS(prose, false, "", tagger)
	if rep.NarrativeWords == 0 {
		t.Fatalf("expected non-zero narrative words")
	}
	if rep.AdverbsPer1K <= 0 {
		t.Fatalf("expected non-zero true adverbs per 1k, got %.2f", rep.AdverbsPer1K)
	}
	if rep.AdjectiveStacks != 1 || len(rep.AdjectiveStackHits) != 1 {
		t.Fatalf("expected 1 adjective stack, got count=%d hits=%+v",
			rep.AdjectiveStacks, rep.AdjectiveStackHits)
	}
	if rep.AdverbDialogueTags != 1 || len(rep.AdverbTagHits) != 1 {
		t.Fatalf("expected 1 adverbial dialogue tag, got count=%d hits=%+v",
			rep.AdverbDialogueTags, rep.AdverbTagHits)
	}
	if rep.AdverbTagHits[0].ParagraphIdx != 1 {
		t.Fatalf("expected adverb tag in paragraph 1, got %+v", rep.AdverbTagHits[0])
	}
}

func TestAnalyzePOSDialogueMasking(t *testing.T) {
	t.Parallel()
	tagger := nlp.NewTagger()

	prose := `"The bridge is collapsing and the vault was shattered," Mara said.`

	masked := lint.AnalyzePOS(prose, false, "", tagger)
	if masked.PassiveVoicePer1K != 0 || len(masked.PassiveExamples) != 0 {
		t.Fatalf("expected quoted passive voice to be masked, got %+v", masked.PassiveExamples)
	}
	if masked.Tense.PresentCount != 0 {
		t.Fatalf("expected quoted present verb to be masked, got %+v", masked.Tense)
	}

	unmasked := lint.AnalyzePOS(prose, true, "", tagger)
	if unmasked.PassiveVoicePer1K == 0 || len(unmasked.PassiveExamples) == 0 {
		t.Fatalf("expected passive voice detected when includeDialogue=true, got %+v", unmasked)
	}
	if unmasked.Tense.PresentCount == 0 {
		t.Fatalf("expected present verb detected when includeDialogue=true, got %+v", unmasked.Tense)
	}
}
