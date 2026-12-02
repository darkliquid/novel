package forensic_test

import (
	"strings"
	"testing"

	"github.com/darkliquid/novel/pkg/bible"
	"github.com/darkliquid/novel/pkg/core"
	"github.com/darkliquid/novel/pkg/lint/forensic"
)

func loadENPack(t *testing.T) *forensic.CompiledPack {
	t.Helper()
	cp, err := forensic.LoadRulePack("", "en", "", "")
	if err != nil {
		t.Fatalf("LoadRulePack(en): %v", err)
	}
	return cp
}

func singleParaInput(text string, g *bible.Graph) forensic.ManuscriptInput {
	return forensic.ManuscriptInput{
		Title: "Synthetic",
		Graph: g,
		Chapters: []core.Chapter{{
			ID:    "ch-1",
			Title: "Chapter 1",
			Scenes: []core.Scene{{
				ID:         "ch-1#s1",
				GlobalNum:  1,
				PlainText:  text,
				Paragraphs: []core.Paragraph{{Index: 0, PlainText: text}},
			}},
		}},
	}
}

func TestAllQuantitativeRulesAndFalsePositiveGuards(t *testing.T) {
	t.Parallel()
	cp := loadENPack(t)

	graph := &bible.Graph{
		Notes: map[string]core.Note{
			"mara": {ID: "mara", Type: core.NoteTypeCharacter, Title: "Mara", Aliases: []string{"Mara Vance"}},
		},
	}

	cases := []struct {
		name         string
		ruleID       string
		text         string
		graph        *bible.Graph
		wantHits     int
		wantExtraCnt int
	}{
		{
			name:     "participial tails positive and non-participle exclusions",
			ruleID:   "participial_tails",
			text:     "He dropped the mug, spilling dark tea across the table. Later, during the meeting, nothing changed.",
			wantHits: 1,
		},
		{
			name:     "mid-quote choreography catches split action beat",
			ruleID:   "mid_quote_choreography",
			text:     `“Listen closely,” Mara said, tapping the rim of the cup, “because nobody else will tell you.”`,
			wantHits: 1,
		},
		{
			name:     "em-dashes counts both unicode and double hyphen",
			ruleID:   "em_dashes",
			text:     "She stopped—frozen in the hall--before turning back.",
			wantHits: 2,
		},
		{
			name:     "narrative colons excludes clock times, urls, and chat handles",
			ruleID:   "narrative_colons",
			text:     "Alice: meet me at 12:30 or check https://example.com right now.\nHe knew the truth: the lock was gone.",
			wantHits: 1,
		},
		{
			name:     "speech tag adverbs and bare tone adjectives",
			ruleID:   "speech_tag_adverbs",
			text:     `“Stay put,” he said quietly. “Now,” she replied low. “Fine,” Mara said early.`,
			wantHits: 2,
		},
		{
			name:     "expressive vocal tags only near dialogue",
			ruleID:   "expressive_vocal_tags",
			text:     `“Get out,” she snapped. “Never,” he spat.`,
			wantHits: 2,
		},
		{
			name:     "expressive vocal tags ignores inanimate narration without dialogue",
			ruleID:   "expressive_vocal_tags",
			text:     "The dry branch snapped in the wind while the radiator hissed in the corner.",
			wantHits: 0,
		},
		{
			name:     "negative parallelism patterns",
			ruleID:   "negative_parallelism",
			text:     "No warning, no mercy—just silence. Not a single light burned. It wasn't just anger, it was dread.",
			wantHits: 3,
		},
		{
			name:     "subordination crutches without/before/while",
			ruleID:   "subordination_crutches",
			text:     "She left without looking back before closing the latch while he watched the street. He struck without warning.",
			wantHits: 3,
		},
		{
			name:     "gritty monosyllables with noun and verb guards",
			ruleID:   "gritty_monosyllables",
			text:     "Sharp cold wind cut the thin curtains. He rented a flat and began to clean the sink.",
			wantHits: 3,
		},
		{
			name:     "crisp mechanical verbs with irregular clung and straight-prep",
			ruleID:   "crisp_mechanical_verbs",
			text:     "The latch clicked shut. Smoke clung to her sleeve as she walked straight into the alley.",
			wantHits: 3,
		},
		{
			name:     "somatic anatomy cluster stems plurals cleanly",
			ruleID:   "somatic_anatomy",
			text:     "Her jaw tightened, knuckles bruised, ribs aching beneath her sternum.",
			wantHits: 4,
		},
		{
			name:     "exact telemetry catches distances, times, micro-counts, and prices",
			ruleID:   "exact_telemetry",
			text:     "He stepped two paces back, waited twenty minutes, knocked twice, and paid £14.50.",
			wantHits: 4,
		},
		{
			name:     "passive sat props catches inanimate prop and suppresses character/pronoun",
			ruleID:   "passive_sat_props",
			text:     "The chipped mug sat on the counter. Mara sat on the bench. He sat beside the radiator.",
			graph:    graph,
			wantHits: 1,
		},
		{
			name:     "triadic concrete lists",
			ruleID:   "triadic_lists",
			text:     "The cellar smelled of wet wool, iron rust, and burnt sugar.",
			wantHits: 1,
		},
		{
			name:         "incidental colour fabric tags nameless extra context",
			ruleID:       "incidental_colour_fabric",
			text:         "A guard in an olive coat stood near a clerk wearing a faded mustard scarf.",
			graph:        graph,
			wantHits:     3,
			wantExtraCnt: 3,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			rep, err := forensic.AnalyzeManuscript(singleParaInput(tc.text, tc.graph), cp, forensic.Options{
				RuleFilter: []string{tc.ruleID},
			})
			if err != nil {
				t.Fatalf("AnalyzeManuscript: %v", err)
			}
			m := findMetric(t, rep, tc.ruleID)
			if m.Hits != tc.wantHits {
				t.Fatalf("rule %s: got %d hits, want %d (examples=%+v)", tc.ruleID, m.Hits, tc.wantHits, m.Examples)
			}
			if tc.wantExtraCnt > 0 && m.ExtraContextCnt != tc.wantExtraCnt {
				t.Fatalf("rule %s: got extraContextCnt=%d, want %d", tc.ruleID, m.ExtraContextCnt, tc.wantExtraCnt)
			}
		})
	}
}

func TestShortFragmentsAndChapterLengthCV(t *testing.T) {
	t.Parallel()
	cp := loadENPack(t)

	// Uniform 3 chapters (~100 words each) should fail chapter_length_cv (<10%).
	// Also test abbreviation guard ("Mr. Smith") and short fragments.
	uniformBody := strings.Repeat("Mr. Smith walked down the wide cobblestone avenue toward the harbor dock. ", 8) +
		"Cold wind. Empty pier. Gone."
	in := forensic.ManuscriptInput{
		Title: "Uniform Book",
		Chapters: []core.Chapter{
			{ID: "ch-1", Title: "Ch 1", Scenes: []core.Scene{{ID: "ch-1#s1", GlobalNum: 1, PlainText: uniformBody}}},
			{ID: "ch-2", Title: "Ch 2", Scenes: []core.Scene{{ID: "ch-2#s1", GlobalNum: 2, PlainText: uniformBody}}},
			{ID: "ch-3", Title: "Ch 3", Scenes: []core.Scene{{ID: "ch-3#s1", GlobalNum: 3, PlainText: uniformBody}}},
		},
	}

	rep, err := forensic.AnalyzeManuscript(in, cp, forensic.Options{IncludeDossiers: false})
	if err != nil {
		t.Fatalf("AnalyzeManuscript: %v", err)
	}
	cv := findMetric(t, rep, "chapter_length_cv")
	if cv.Status != forensic.VerdictFail || cv.Observed != 0 {
		t.Fatalf("expected identical chapter lengths to fail chapter_length_cv with 0%%, got %+v", cv)
	}

	frags := findMetric(t, rep, "short_fragments")
	// 3 fragments per chapter * 3 chapters = 9 hits out of 33 sentences (~27.27% > 18% ceiling).
	if frags.Hits != 9 || frags.Status != forensic.VerdictFail {
		t.Fatalf("expected 9 short fragments failing (>18%%), got hits=%d observed=%.2f status=%s",
			frags.Hits, frags.Observed, frags.Status)
	}
	if frags.HitsToCeiling <= 0 || frags.HitsToTarget < frags.HitsToCeiling {
		t.Fatalf("expected positive cut budgets, got ceiling=%d target=%d", frags.HitsToCeiling, frags.HitsToTarget)
	}
	if !rep.LowSampleWarning {
		t.Fatalf("expected LowSampleWarning on <1000-word manuscript")
	}
}

func TestEmptyManuscriptReturnsSkipped(t *testing.T) {
	t.Parallel()
	cp := loadENPack(t)
	rep, err := forensic.AnalyzeManuscript(forensic.ManuscriptInput{Title: "Blank"}, cp, forensic.Options{
		IncludeDossiers: true,
	})
	if err != nil {
		t.Fatalf("AnalyzeManuscript(empty): %v", err)
	}
	if rep.Verdict != forensic.VerdictSkipped {
		t.Fatalf("expected skipped verdict for 0-word manuscript, got %q", rep.Verdict)
	}
	txt := forensic.FormatText(rep)
	if !strings.Contains(txt, "Verdict: SKIPPED") {
		t.Fatalf("unexpected formatted text: %s", txt)
	}
}
