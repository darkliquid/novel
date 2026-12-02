package forensic_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/darkliquid/novel/pkg/core"
	"github.com/darkliquid/novel/pkg/lint/forensic"
	"github.com/darkliquid/novel/pkg/storage"
)

func TestBuiltinEnglishPackLoadsAndDumps(t *testing.T) {
	t.Parallel()

	langs := forensic.BuiltinLanguages()
	if len(langs) == 0 || langs[0] != "en" {
		t.Fatalf("expected built-in language 'en', got %v", langs)
	}

	cp, err := forensic.LoadRulePack("", "en", "", "")
	if err != nil {
		t.Fatalf("LoadRulePack(en): %v", err)
	}
	if cp.Pack.Language != "en" || cp.Normalizer.Name() != "english" {
		t.Fatalf("unexpected pack metadata: lang=%q stemmer=%q", cp.Pack.Language, cp.Normalizer.Name())
	}
	if len(cp.Rules) != 17 {
		t.Fatalf("expected 17 built-in forensic rules, got %d", len(cp.Rules))
	}
	if cp.Normalizer.Stem("clung") != cp.Normalizer.Stem("cling") {
		t.Fatalf("expected irregular lemma clung->cling, got %q vs %q",
			cp.Normalizer.Stem("clung"), cp.Normalizer.Stem("cling"))
	}
	if cp.Normalizer.Stem("spat") != cp.Normalizer.Stem("spit") {
		t.Fatalf("expected irregular lemma spat->spit, got %q vs %q",
			cp.Normalizer.Stem("spat"), cp.Normalizer.Stem("spit"))
	}

	raw, err := forensic.DumpPackYAML(cp.Pack)
	if err != nil {
		t.Fatalf("DumpPackYAML: %v", err)
	}
	if !strings.Contains(string(raw), "participial_tails") || !strings.Contains(string(raw), "chapter_length_cv") {
		t.Fatalf("dumped YAML missing expected rule IDs")
	}
}

func TestCustomFrenchLanguagePack(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	frPath := filepath.Join(dir, "fr.yaml")
	frYAML := `version: 1
language: fr
stemmer: french
quote_pairs:
  - ["«", "»"]
  - ["“", "”"]
abbreviations:
  - "M."
  - "Mme."
stopwords:
  - le
  - la
  - les
  - de
  - du
  - un
  - une
  - et
  - en
  - il
  - elle
personal_pronouns:
  - il
  - elle
  - ils
  - elles
irregular_lemmas:
  dit: dire
rules:
  - id: fr_vocal_tags
    name: "Verbes de parole expressifs"
    category: dialogue
    scope: dialogue_adjacent
    kind: lexicon
    dialogue_window_tokens: 10
    terms:
      - grommeler
      - cracher
      - siffler
    unit: per_10k
    direction: max
    ceiling: 15.0
    target: 10.0
    weight: 1
    why: "Trop de verbes expressifs fatiguent le rythme des dialogues."
    guidance: "Privilégier 'dit' ou des échanges sans incise."
  - id: fr_short_frags
    name: "Phrases très courtes"
    category: structure
    scope: narrative
    kind: metric
    metric: short_fragments
    max_words: 4
    unit: pct
    direction: range
    target_min: 10.0
    target_max: 16.0
    ceiling: 20.0
    why: "Trop de fragments hachent la narration."
    guidance: "Relier les fragments hors scènes d'action."
dossiers:
  weather:
    wet_terms: [pluie, bruine, humide]
    dry_terms: [soleil, sec, clair]
  openers:
    weather_atmosphere_terms: [pluie, vent, brouillard]
`
	if err := os.WriteFile(frPath, []byte(frYAML), 0o600); err != nil {
		t.Fatal(err)
	}

	cp, err := forensic.LoadRulePack("", "", "", frPath)
	if err != nil {
		t.Fatalf("LoadRulePack(fr.yaml): %v", err)
	}
	if cp.Pack.Language != "fr" || cp.Normalizer.Name() != "french" {
		t.Fatalf("expected fr/french, got %q/%q", cp.Pack.Language, cp.Normalizer.Name())
	}

	// Guillemet dialogue masks 'grommelait' inside speech, matches 'grommela' adjacent to speech,
	// and ignores 'sifflait' in pure narration with no dialogue. Also checks M. abbreviation guard.
	in := forensic.ManuscriptInput{
		Title:    "Roman Test",
		Language: "fr",
		Chapters: []core.Chapter{{
			ID:    "ch-1",
			Title: "Chapitre 1",
			Scenes: []core.Scene{{
				ID:        "ch-1#s1",
				GlobalNum: 1,
				Paragraphs: []core.Paragraph{
					{Index: 0, PlainText: "« Je grommelais tout seul », grommela M. Dupont près du feu."},
					{Index: 1, PlainText: "Le vent sifflait dans la ruelle déserte sous la pluie froide."},
				},
			}},
		}},
	}

	rep, err := forensic.AnalyzeManuscript(in, cp, forensic.Options{IncludeDossiers: true})
	if err != nil {
		t.Fatalf("AnalyzeManuscript(fr): %v", err)
	}
	m := findMetric(t, rep, "fr_vocal_tags")
	if m.Hits != 1 {
		t.Fatalf("expected exactly 1 dialogue-adjacent French vocal tag hit, got %d (%+v)", m.Hits, m.Examples)
	}
	frag := findMetric(t, rep, "fr_short_frags")
	if frag.Hits != 0 {
		t.Fatalf("expected M. abbreviation not to trigger short fragment, got %d hits (%+v)", frag.Hits, frag.Examples)
	}
	if rep.Dossiers == nil || rep.Dossiers.Weather.Chapters[0].WetCount != 1 {
		t.Fatalf("expected 1 French wet weather hit, got %+v", rep.Dossiers)
	}
}

func TestProjectOverrideAndSceneExemptions(t *testing.T) {
	t.Parallel()

	dir := filepath.Join(t.TempDir(), "override-book")
	proj, err := storage.InitProject(dir, "Override Novel", "Author", core.ProseFormatNEOHTML)
	if err != nil {
		t.Fatal(err)
	}
	overrideDir := filepath.Join(proj.Root, ".novel")
	if mkErr := os.MkdirAll(overrideDir, 0o750); mkErr != nil {
		t.Fatal(mkErr)
	}
	overrideYAML := `extends: en
overrides:
  em_dashes:
    ceiling: 500
    target: 400
extra_motifs:
  - "brass compass"
exempt_scenes:
  - scene: "1"
    rules: ["exact_telemetry"]
    reason: "Forensic crime scene measurements"
`
	if wErr := os.WriteFile(filepath.Join(overrideDir, "forensic.yaml"), []byte(overrideYAML), 0o600); wErr != nil {
		t.Fatal(wErr)
	}

	chID := proj.Manifest.ChapterOrder[0]
	if _, err := proj.SaveChapter(chID, []core.Scene{{
		ID: chID + "#s1",
		Paragraphs: []core.Paragraph{
			{
				HTML:      `<p>He measured two paces—then three feet—and pocketed the brass compass for £12.50.</p>`,
				PlainText: `He measured two paces—then three feet—and pocketed the brass compass for £12.50.`,
			},
		},
	}}); err != nil {
		t.Fatal(err)
	}

	rep, err := forensic.AnalyzeProject(proj, forensic.Options{IncludeDossiers: true})
	if err != nil {
		t.Fatalf("AnalyzeProject: %v", err)
	}

	em := findMetric(t, rep, "em_dashes")
	if em.Ceiling != 500 || em.Target != 400 {
		t.Fatalf("expected overridden em_dashes bounds 500/400, got %.1f/%.1f", em.Ceiling, em.Target)
	}

	tel := findMetric(t, rep, "exact_telemetry")
	if tel.Hits != 0 || tel.ExemptedHits < 3 {
		t.Fatalf("expected exact_telemetry hits to be exempted (hits=0, exempted>=3), got hits=%d exempted=%d",
			tel.Hits, tel.ExemptedHits)
	}
	if len(rep.ExemptedHits) != 1 || rep.ExemptedHits[0].Reason != "Forensic crime scene measurements" {
		t.Fatalf("expected exempted scene record with reason, got %+v", rep.ExemptedHits)
	}
	if rep.Dossiers == nil || len(rep.Dossiers.Motifs.CustomMotifs) != 1 ||
		rep.Dossiers.Motifs.CustomMotifs[0].Label != "brass compass" {
		t.Fatalf("expected custom motif 'brass compass', got %+v", rep.Dossiers.Motifs)
	}
}

func TestRulePackValidationErrors(t *testing.T) {
	t.Parallel()

	t.Run("unknown stemmer", func(t *testing.T) {
		t.Parallel()
		_, err := forensic.CompilePack(forensic.RulePack{
			Language: "xx",
			Stemmer:  "klingon",
			Rules: []forensic.RuleDef{{
				ID:        "r1",
				Scope:     forensic.ScopeNarrative,
				Kind:      forensic.KindRegex,
				Patterns:  []string{"foo"},
				Unit:      forensic.UnitPer10K,
				Direction: forensic.DirectionMax,
				Ceiling:   10,
				Target:    5,
			}},
		}, "test.yaml")
		if err == nil || !strings.Contains(err.Error(), "unknown stemmer") {
			t.Fatalf("expected unknown stemmer error, got %v", err)
		}
	})

	t.Run("invalid regex", func(t *testing.T) {
		t.Parallel()
		_, err := forensic.CompilePack(forensic.RulePack{
			Language: "en",
			Stemmer:  "english",
			Rules: []forensic.RuleDef{{
				ID:        "bad_rx",
				Scope:     forensic.ScopeNarrative,
				Kind:      forensic.KindRegex,
				Patterns:  []string{"[unclosed"},
				Unit:      forensic.UnitPer10K,
				Direction: forensic.DirectionMax,
				Ceiling:   10,
				Target:    5,
			}},
		}, "bad.yaml")
		if err == nil || !strings.Contains(err.Error(), "bad_rx") {
			t.Fatalf("expected rule id bad_rx in regex compile error, got %v", err)
		}
	})

	t.Run("unknown rule filter", func(t *testing.T) {
		t.Parallel()
		cp, err := forensic.LoadRulePack("", "en", "", "")
		if err != nil {
			t.Fatal(err)
		}
		_, err = forensic.AnalyzeManuscript(forensic.ManuscriptInput{Title: "T"}, cp, forensic.Options{
			RuleFilter: []string{"does_not_exist"},
		})
		if err == nil || !strings.Contains(err.Error(), "unknown rule id") {
			t.Fatalf("expected unknown rule id error, got %v", err)
		}
	})
}

func findMetric(t *testing.T, rep forensic.Report, id string) forensic.MetricResult {
	t.Helper()
	for _, m := range rep.Metrics {
		if m.ID == id {
			return m
		}
	}
	t.Fatalf("metric %q not found in report", id)
	return forensic.MetricResult{}
}
