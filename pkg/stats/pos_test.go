package stats_test

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/darkliquid/novel/pkg/core"
	"github.com/darkliquid/novel/pkg/nlp"
	"github.com/darkliquid/novel/pkg/snapshot"
	"github.com/darkliquid/novel/pkg/stats"
	"github.com/darkliquid/novel/pkg/storage"
)

func TestAnalyzePOSProfileEmpty(t *testing.T) {
	t.Parallel()
	if got := stats.AnalyzePOSProfile("   \n\t  ", nil); got != nil {
		t.Fatalf("expected nil POSProfile for blank prose, got %+v", got)
	}
}

func TestAnalyzePOSProfileSparseVsLushModifierRatio(t *testing.T) {
	t.Parallel()
	tagger := nlp.NewTagger()

	sparse := `Gavin opened the gate. He crossed the yard. Rain hit the roof. Dogs barked in the alley. He grabbed the wrench and shut the door.`
	lush := `The exhausted, silver-haired detective slowly opened the rusted iron gate. He cautiously crossed the muddy, overgrown courtyard. Freezing autumn rain drummed relentlessly against the sagging corrugated roof while distant feral dogs barked furiously in the narrow, shadowed alley.`

	sparseProf := stats.AnalyzePOSProfile(sparse, tagger)
	lushProf := stats.AnalyzePOSProfile(lush, tagger)

	if sparseProf == nil || lushProf == nil {
		t.Fatalf("expected non-nil profiles: sparse=%v lush=%v", sparseProf, lushProf)
	}
	if sparseProf.NarrativeWords == 0 || lushProf.NarrativeWords == 0 {
		t.Fatalf("expected non-zero narrative words: sparse=%+v lush=%+v", sparseProf, lushProf)
	}
	if lushProf.ModifierRatio <= sparseProf.ModifierRatio {
		t.Fatalf("expected lush ModifierRatio (%.3f) > sparse ModifierRatio (%.3f)",
			lushProf.ModifierRatio, sparseProf.ModifierRatio)
	}
	if lushProf.AdjPct+lushProf.AdvPct <= sparseProf.AdjPct+sparseProf.AdvPct {
		t.Fatalf("expected lush adj+adv pct (%.1f) > sparse (%.1f)",
			lushProf.AdjPct+lushProf.AdvPct, sparseProf.AdjPct+sparseProf.AdvPct)
	}
	if sparseProf.NounPct <= 0 || sparseProf.VerbPct <= 0 {
		t.Fatalf("expected positive noun and verb percentages, got %+v", sparseProf)
	}
}

func TestAnalyzePOSProfilePassiveAndBeVerb(t *testing.T) {
	t.Parallel()
	tagger := nlp.NewTagger()

	passiveText := `The door was broken by the storm. The crate was carefully lifted onto the barge. The letters were burned before dawn. She was tired and he was seated near the fire.`
	activeText := `The storm broke the door. Workers lifted the crate onto the barge. Mara burned the letters before dawn. She rested near the fire.`

	passiveProf := stats.AnalyzePOSProfile(passiveText, tagger)
	activeProf := stats.AnalyzePOSProfile(activeText, tagger)

	if passiveProf == nil || activeProf == nil {
		t.Fatalf("expected non-nil profiles")
	}
	if passiveProf.PassivePer1K <= activeProf.PassivePer1K {
		t.Fatalf("expected passiveText PassivePer1K (%.2f) > activeText PassivePer1K (%.2f)",
			passiveProf.PassivePer1K, activeProf.PassivePer1K)
	}
	if passiveProf.BeVerbPct <= 0 {
		t.Fatalf("expected positive BeVerbPct on passiveText, got %+v", passiveProf)
	}
	if activeProf.BeVerbPct >= passiveProf.BeVerbPct {
		t.Fatalf("expected passiveText BeVerbPct (%.1f) > activeText BeVerbPct (%.1f)",
			passiveProf.BeVerbPct, activeProf.BeVerbPct)
	}

	// Pure stative participles must not be counted as passive voice.
	stativeOnly := `She was tired. He was exhausted. They were seated. The hall was crowded. Everyone was pleased.`
	stativeProf := stats.AnalyzePOSProfile(stativeOnly, tagger)
	if stativeProf == nil {
		t.Fatal("expected non-nil stative profile")
	}
	if stativeProf.PassivePer1K != 0 {
		t.Fatalf("expected 0 PassivePer1K for stative participles, got %.2f", stativeProf.PassivePer1K)
	}
	if stativeProf.BeVerbPct <= 0 {
		t.Fatalf("expected positive BeVerbPct for stative sentences, got %.1f", stativeProf.BeVerbPct)
	}
}

func TestAnalyzePOSProfileOpenerSyntax(t *testing.T) {
	t.Parallel()
	tagger := nlp.NewTagger()

	prose := `"Wait here," Brandon said. He gripped the crowbar. The wind howled. Running down the pier, Mira shouted. Quietly she stepped inside. Under the bridge, lanterns glowed. Steel rang against stone.`
	prof := stats.AnalyzePOSProfile(prose, tagger)
	if prof == nil {
		t.Fatal("expected non-nil profile")
	}
	if len(prof.OpenerSyntaxPct) == 0 {
		t.Fatalf("expected non-empty OpenerSyntaxPct, got %+v", prof)
	}
	for _, want := range []string{"dialogue", "pronoun", "determiner", "participle"} {
		if prof.OpenerSyntaxPct[want] <= 0 {
			t.Errorf("expected opener category %q > 0, got map %+v", want, prof.OpenerSyntaxPct)
		}
	}
	// Quoted dialogue words ("Wait here,") should not be counted in NarrativeWords.
	if prof.NarrativeWords >= 32 {
		t.Errorf("expected quoted words excluded from NarrativeWords, got %d", prof.NarrativeWords)
	}
}

func TestPOSJSONOmitEmptyBackwardCompatibility(t *testing.T) {
	t.Parallel()

	styl := stats.AnalyzeStylometrics("Gavin opened the gate. Rain poured down.")
	if styl.POS != nil {
		t.Fatalf("expected nil POS on default AnalyzeStylometrics, got %+v", styl.POS)
	}
	rawStyl, err := json.Marshal(styl)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(rawStyl), `"pos"`) {
		t.Fatalf("expected \"pos\" omitted when nil, got %s", string(rawStyl))
	}

	delta := stats.MetricDelta{FromID: "s1", ToID: "s2"}
	rawDelta, err := json.Marshal(delta)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(rawDelta), "modifierRatioDelta") ||
		strings.Contains(string(rawDelta), "passivePer1kDelta") {
		t.Fatalf("expected POS delta fields omitted when zero, got %s", string(rawDelta))
	}
}

func TestProjectGranularAndCompareWithPOS(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "pos-stats-proj")
	proj, err := storage.InitProject(dir, "POS Novel", "Tester", core.ProseFormatNEOHTML)
	if err != nil {
		t.Fatal(err)
	}

	ch1 := proj.Manifest.ChapterOrder[0]
	if _, err := proj.SaveChapter(ch1, []core.Scene{
		{
			ID: ch1 + "#s1", ChapterID: ch1, ChapterNum: 1, SceneInChap: 1,
			Paragraphs: []core.Paragraph{{
				Index:     0,
				HTML:      `<p>Gavin opened the gate. He crossed the yard. Rain hit the roof.</p>`,
				PlainText: `Gavin opened the gate. He crossed the yard. Rain hit the roof.`,
			}},
		},
		{
			ID: ch1 + "#s2", ChapterID: ch1, ChapterNum: 1, SceneInChap: 2,
			Paragraphs: []core.Paragraph{{
				Index: 0,
				HTML: `<p>The heavy rusted gate was slowly opened by the weary guard ` +
					`while cold silver rain fell steadily.</p>`,
				PlainText: `The heavy rusted gate was slowly opened by the weary guard ` +
					`while cold silver rain fell steadily.`,
			}},
		},
	}); err != nil {
		t.Fatal(err)
	}

	if _, err := snapshot.CreateSnapshot(proj, "base"); err != nil {
		t.Fatal(err)
	}

	tagger := nlp.NewTagger()

	// Default ComputeProjectStats must leave POS nil.
	baseProjRep, err := stats.ComputeProjectStats(proj)
	if err != nil {
		t.Fatal(err)
	}
	if baseProjRep.Stylometrics.POS != nil {
		t.Fatalf("expected nil POS on default ComputeProjectStats")
	}

	// ComputeProjectStatsWithPOS populates POS.
	posProjRep, err := stats.ComputeProjectStatsWithPOS(proj, tagger)
	if err != nil {
		t.Fatal(err)
	}
	if posProjRep == nil || posProjRep.Stylometrics.POS == nil {
		t.Fatalf("expected non-nil POS from ComputeProjectStatsWithPOS, got %+v", posProjRep)
	}
	if posProjRep.Stylometrics.POS.NarrativeWords == 0 {
		t.Fatalf("expected non-zero narrative words in project POS profile")
	}

	// Default ComputeGranularStats leaves POS nil everywhere.
	baseGran, err := stats.ComputeGranularStats(proj, "three-act")
	if err != nil {
		t.Fatal(err)
	}
	if baseGran.Novel.Stylometrics.POS != nil || baseGran.Scenes[0].Stylometrics.POS != nil {
		t.Fatalf("expected nil POS on default ComputeGranularStats")
	}

	// ComputeGranularStatsWithPOS populates Novel, Chapters, Scenes, and non-empty Acts.
	posGran, err := stats.ComputeGranularStatsWithPOS(proj, "three-act", tagger)
	if err != nil {
		t.Fatal(err)
	}
	if posGran.Novel.Stylometrics.POS == nil || len(posGran.Chapters) != 1 ||
		posGran.Chapters[0].Stylometrics.POS == nil {
		t.Fatalf("expected POS on novel and chapter units: %+v", posGran)
	}
	if len(posGran.Scenes) != 2 || posGran.Scenes[0].Stylometrics.POS == nil ||
		posGran.Scenes[1].Stylometrics.POS == nil {
		t.Fatalf("expected POS on all scenes: %+v", posGran.Scenes)
	}

	// Trajectory across scenes should capture positive ModifierRatioDelta and PassivePer1KDelta.
	traj := stats.ComputeSequentialTrajectory(posGran.Scenes)
	if len(traj) != 1 {
		t.Fatalf("expected 1 trajectory delta, got %d", len(traj))
	}
	if traj[0].ModifierRatioDelta <= 0 {
		t.Fatalf("expected positive ModifierRatioDelta from sparse s1 to lush s2, got %.3f", traj[0].ModifierRatioDelta)
	}
	if traj[0].PassivePer1KDelta <= 0 {
		t.Fatalf(
			"expected positive PassivePer1KDelta from active s1 to passive s2, got %.2f",
			traj[0].PassivePer1KDelta,
		)
	}

	// Mutate ch1 to lush passive prose and verify CompareVersionsWithPOS detects deltas.
	if _, err := proj.SaveChapter(ch1, []core.Scene{
		{
			ID: ch1 + "#s1", ChapterID: ch1, ChapterNum: 1, SceneInChap: 1,
			Paragraphs: []core.Paragraph{{
				Index: 0,
				HTML: `<p>The heavy rusted iron gate was slowly opened by the weary, silent guard. ` +
					`The dark wooden crate was carefully lifted onto the wet barge.</p>`,
				PlainText: `The heavy rusted iron gate was slowly opened by the weary, silent guard. ` +
					`The dark wooden crate was carefully lifted onto the wet barge.`,
			}},
		},
		{
			ID: ch1 + "#s2", ChapterID: ch1, ChapterNum: 1, SceneInChap: 2,
			Paragraphs: []core.Paragraph{{
				Index: 0,
				HTML: `<p>The heavy rusted gate was slowly opened by the weary guard ` +
					`while cold silver rain fell steadily.</p>`,
				PlainText: `The heavy rusted gate was slowly opened by the weary guard ` +
					`while cold silver rain fell steadily.`,
			}},
		},
	}); err != nil {
		t.Fatal(err)
	}

	// Default CompareVersions must leave POS deltas zero.
	baseCmp, err := stats.CompareVersions(proj, "latest", "working", stats.GranularityChapter)
	if err != nil {
		t.Fatal(err)
	}
	if baseCmp.Overall.ModifierRatioDelta != 0 || baseCmp.Overall.PassivePer1KDelta != 0 {
		t.Fatalf("expected zero POS deltas on default CompareVersions, got %+v", baseCmp.Overall)
	}

	// CompareVersionsWithPOS must report positive ModifierRatioDelta and PassivePer1KDelta.
	posCmp, err := stats.CompareVersionsWithPOS(proj, "latest", "working", stats.GranularityChapter, tagger)
	if err != nil {
		t.Fatal(err)
	}
	if posCmp.Overall.ModifierRatioDelta <= 0 || posCmp.Overall.PassivePer1KDelta <= 0 {
		t.Fatalf("expected positive POS deltas in CompareVersionsWithPOS, got %+v", posCmp.Overall)
	}
	if len(posCmp.UnitDeltas) != 1 || posCmp.UnitDeltas[0].PassivePer1KDelta <= 0 {
		t.Fatalf("expected positive chapter PassivePer1KDelta, got %+v", posCmp.UnitDeltas)
	}
}
