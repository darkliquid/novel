package forensic_test

import (
	"strings"
	"testing"

	"github.com/darkliquid/novel/pkg/bible"
	"github.com/darkliquid/novel/pkg/core"
	"github.com/darkliquid/novel/pkg/lint/forensic"
)

func TestDossiersOpeningsWeatherNGramsMotifsPOVTimelineAndHygiene(t *testing.T) {
	t.Parallel()
	cp := loadENPack(t)

	graph := &bible.Graph{
		Notes: map[string]core.Note{
			"mara":    {ID: "mara", Type: core.NoteTypeCharacter, Title: "Mara"},
			"jonah":   {ID: "jonah", Type: core.NoteTypeCharacter, Title: "Jonah"},
			"compass": {ID: "compass", Type: core.NoteTypeObject, Title: "Brass Compass"},
		},
	}

	chapters := []core.Chapter{
		{
			ID:    "ch-1",
			Title: "One",
			Scenes: []core.Scene{{
				ID:        "ch-1#s1",
				GlobalNum: 1,
				Paragraphs: []core.Paragraph{
					{
						Index:     0,
						PlainText: "Rain hammered the skylight on Monday while Mara checked the Brass Compass and the parchment ledger.",
					},
					{
						Index:     1,
						PlainText: "Mara stared at the wall for a beat. Jonah wondered if the ferry would depart three days later.",
					},
					{Index: 2, PlainText: "Her phone buzzed on the table and lit up with an unknown number."},
				},
			}},
		},
		{
			ID:    "ch-2",
			Title: "Two",
			Scenes: []core.Scene{{
				ID:        "ch-2#s1",
				GlobalNum: 2,
				Paragraphs: []core.Paragraph{
					{
						Index:     0,
						PlainText: "Fog hung over the harbour when Mara opened the Brass Compass beside the parchment ledger.",
					},
					{
						Index:     1,
						PlainText: "Mara stared at the harbour wall for a beat. Bright dry sun warmed the clear stone courtyard, though one puddle lingered.",
					},
					{Index: 2, PlainText: "Her phone pinged again as she reached the stairwell."},
				},
			}},
		},
		{
			ID:    "ch-3",
			Title: "Three",
			Scenes: []core.Scene{{
				ID:        "ch-3#s1",
				GlobalNum: 3,
				Paragraphs: []core.Paragraph{
					{
						Index:     0,
						PlainText: "“Close the door,” Mara said, setting down the Brass Compass and the parchment ledger.",
					},
					{
						Index:     1,
						PlainText: "Mara stared at the ledger for a beat. She had turned thirty-four in March 2019, six weeks ago.",
					},
					{Index: 2, PlainText: "She pulled up her hood and walked off into the dark."},
				},
			}},
		},
		{
			ID:    "ch-4",
			Title: "Four",
			Scenes: []core.Scene{{
				ID:        "ch-4#s1",
				GlobalNum: 4,
				Paragraphs: []core.Paragraph{
					{
						Index:     0,
						PlainText: "She opened the kettle while the Brass Compass rested next to the parchment ledger.",
					},
					{
						Index:     1,
						PlainText: "Mara stared at the parchment ledger for a beat under bright cloudless dry air.",
					},
					{Index: 2, PlainText: "He closed the shutters and switched off the kettle."},
				},
			}},
		},
	}

	sheets := map[string][]core.SceneSheet{
		"ch-1": {{ChapterID: "ch-1", SceneInChap: 1, POV: "Mara", CastIDs: []string{"mara", "jonah"}}},
	}

	rep, err := forensic.AnalyzeManuscript(forensic.ManuscriptInput{
		Title:       "Harbor Audit",
		Chapters:    chapters,
		SceneSheets: sheets,
		Graph:       graph,
	}, cp, forensic.Options{IncludeDossiers: true})
	if err != nil {
		t.Fatalf("AnalyzeManuscript: %v", err)
	}
	if rep.Dossiers == nil {
		t.Fatal("expected dossiers to be populated")
	}

	// 1. Openings/Closings: 2 of 4 chapters open with weather/atmosphere (50% > 25%), plus adjacent phone_ping closer repeat.
	oc := rep.Dossiers.OpeningsClosings
	if oc.WeatherOpeningCount != 2 || !oc.WeatherExceedsLimit {
		t.Fatalf("expected 2/4 weather openings exceeding 25%% limit, got %+v", oc)
	}
	if len(oc.AdjacentRepeats) < 2 {
		t.Fatalf("expected adjacent repeats (weather opening ch1->ch2 and phone_ping closing ch1->ch2), got %+v",
			oc.AdjacentRepeats)
	}

	// 2. Weather: ch-2 is predominantly dry (bright/dry/sun/clear = 4) with 1 wet leak ('puddle').
	if rep.Dossiers.Weather.TotalWetLeakCandidate == 0 {
		t.Fatalf("expected at least 1 dry-chapter wet leak candidate in ch-2, got %+v", rep.Dossiers.Weather)
	}

	// 3. N-grams & echo watchlist: 'stared at' and 'for a beat' hit 4 times; Bible names ('mara') excluded from bigrams.
	foundStared := false
	for _, h := range rep.Dossiers.NGrams.EchoWatchlistHits {
		if h.Phrase == "stared at" && h.Count == 4 && h.ChapterCount == 4 {
			foundStared = true
		}
	}
	if !foundStared {
		t.Fatalf(
			"expected echo watchlist hit 'stared at' x4 across 4 ch, got %+v",
			rep.Dossiers.NGrams.EchoWatchlistHits,
		)
	}
	for _, bg := range rep.Dossiers.NGrams.TopBigrams {
		if strings.Contains(bg.Phrase, "mara") {
			t.Fatalf("expected Bible entity 'mara' to be masked out of n-grams, got %+v", bg)
		}
	}

	// 4. Motifs: Brass Compass tracked as Bible motif across 4 chapters; 'parchment'/'ledger' tracked in auto-lemmas.
	if len(rep.Dossiers.Motifs.BibleMotifs) != 1 || rep.Dossiers.Motifs.BibleMotifs[0].TotalCount != 4 {
		t.Fatalf("expected Brass Compass bible motif x4, got %+v", rep.Dossiers.Motifs.BibleMotifs)
	}
	foundLedger := false
	for _, m := range rep.Dossiers.Motifs.AutoLemmas {
		if m.Label == "ledger" && m.ChapterCount == 4 {
			foundLedger = true
		}
	}
	if !foundLedger {
		t.Fatalf("expected recurring auto-lemma 'ledger' across 4 chapters, got %+v", rep.Dossiers.Motifs.AutoLemmas)
	}

	// 5. POV head-hop: ch-1 POV is Mara, so "Jonah wondered" must be flagged!
	if len(rep.Dossiers.POVHeadHops) != 1 || rep.Dossiers.POVHeadHops[0].OtherCharacter != "Jonah" {
		t.Fatalf("expected 1 POV head-hop for Jonah, got %+v", rep.Dossiers.POVHeadHops)
	}

	// 6. Timeline mentions: date ('Monday', '2019'), elapsed ('three days later', 'six weeks ago'), age ('turned thirty-four').
	if rep.Dossiers.Timeline.TotalExtracted < 4 {
		t.Fatalf("expected >=4 timeline mentions, got %+v", rep.Dossiers.Timeline)
	}
	kinds := map[string]bool{}
	for _, m := range rep.Dossiers.Timeline.Mentions {
		kinds[m.Kind] = true
	}
	if !kinds["date"] || !kinds["elapsed"] || !kinds["age"] {
		t.Fatalf("expected date, elapsed, and age timeline mentions, got kinds=%v (%+v)",
			kinds, rep.Dossiers.Timeline.Mentions)
	}

	// FormatText produces a coherent human-readable report.
	rendered := forensic.FormatText(rep)
	if !strings.Contains(rendered, "## Quantitative Ceilings") ||
		!strings.Contains(rendered, "## Qualitative Dossiers") {
		t.Fatalf("unexpected FormatText output:\n%s", rendered)
	}
}
