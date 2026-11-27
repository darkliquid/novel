package stats_test

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/darkliquid/novel-mcp/pkg/bible"
	"github.com/darkliquid/novel-mcp/pkg/core"
	"github.com/darkliquid/novel-mcp/pkg/snapshot"
	"github.com/darkliquid/novel-mcp/pkg/stats"
	"github.com/darkliquid/novel-mcp/pkg/storage"
)

func TestReadabilityAndStylometrics(t *testing.T) {
	t.Parallel()
	prose := `"Wait here," Brandon said.

He gripped the crowbar. Rust flaked off the cold steel and hit the wet tarmac. Seconds passed. Rain drummed steadily against the corrugated roof while the harbour fog crept closer along the pier.`

	rd := stats.ComputeReadability(prose)
	if rd.Words != 37 || rd.Sentences < 4 || rd.FleschReadingEase == 0 {
		t.Fatalf("unexpected readability: %+v", rd)
	}

	st := stats.AnalyzeStylometrics(prose)
	if st.WordCount != 37 || st.SentenceLength.Burstiness == 0 || st.DialogueRatioPct == 0 {
		t.Fatalf("unexpected stylometrics: %+v", st)
	}
}

func TestProjectStatsAndPresence(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "stats-test")
	proj, err := storage.InitProject(dir, "Stats Test", "Tester", core.ProseFormatNEOHTML)
	if err != nil {
		t.Fatal(err)
	}
	g, err := bible.LoadGraph(proj)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := bible.UpsertNote(proj, g, core.Note{
		ID:      "gavin",
		Type:    core.NoteTypeCharacter,
		Title:   "Gavin Mercer",
		Aliases: []string{"Gavin"},
	}); err != nil {
		t.Fatal(err)
	}
	chID := proj.Manifest.ChapterOrder[0]
	if _, err := proj.SaveChapter(chID, []core.Scene{{
		ID:          chID + "#s1",
		ChapterID:   chID,
		ChapterNum:  1,
		SceneInChap: 1,
		Paragraphs: []core.Paragraph{
			{
				Index:     0,
				HTML:      "<p>Gavin opened the gate. Rain poured down.</p>",
				PlainText: "Gavin opened the gate. Rain poured down.",
			},
		},
	}}); err != nil {
		t.Fatal(err)
	}

	rep, err := stats.ComputeProjectStats(proj)
	if err != nil {
		t.Fatal(err)
	}
	if rep.Readability.Words != 7 || len(rep.CharacterPresence) != 1 || rep.CharacterPresence[0].EntityID != "gavin" {
		t.Fatalf("unexpected project stats: %+v", rep)
	}
}

func TestGranularTrajectoryVersionComparisonAndExports(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "granular-stats")
	proj, err := storage.InitProject(dir, "Granular Novel", "Tester", core.ProseFormatNEOHTML)
	if err != nil {
		t.Fatal(err)
	}

	ch1 := proj.Manifest.ChapterOrder[0]
	if _, err := proj.SaveChapter(ch1, []core.Scene{
		{
			ID: ch1 + "#s1", ChapterID: ch1, ChapterNum: 1, SceneInChap: 1,
			Paragraphs: []core.Paragraph{{
				Index:     0,
				HTML:      `<p>"Stop!" Mira yelled. Glass shattered across the floor.</p>`,
				PlainText: `"Stop!" Mira yelled. Glass shattered across the floor.`,
			}},
		},
		{
			ID: ch1 + "#s2", ChapterID: ch1, ChapterNum: 1, SceneInChap: 2,
			Paragraphs: []core.Paragraph{
				{
					Index:     0,
					HTML:      `<p>After midnight, the harbor settled into heavy stillness beneath low fog while distant bells rang across dark water.</p>`,
					PlainText: `After midnight, the harbor settled into heavy stillness beneath low fog while distant bells rang across dark water.`,
				},
			},
		},
	}); err != nil {
		t.Fatal(err)
	}

	ch2, err := proj.CreateChapter("Chapter 2", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := proj.SaveChapter(ch2, []core.Scene{
		{
			ID: ch2 + "#s1", ChapterID: ch2, ChapterNum: 2, SceneInChap: 1,
			Paragraphs: []core.Paragraph{{
				Index:     0,
				HTML:      `<p>"We leave at dawn," Brandon said quietly. Rain lashed the windowpanes.</p>`,
				PlainText: `"We leave at dawn," Brandon said quietly. Rain lashed the windowpanes.`,
			}},
		},
	}); err != nil {
		t.Fatal(err)
	}

	if _, err := snapshot.CreateSnapshot(proj, "m"); err != nil {
		t.Fatal(err)
	}

	gran, err := stats.ComputeGranularStats(proj, "three-act")
	if err != nil {
		t.Fatal(err)
	}
	if gran.Novel.WordCount == 0 || len(gran.Chapters) != 2 || len(gran.Scenes) != 3 || len(gran.Acts) == 0 {
		t.Fatalf("unexpected granular breakdown: novel=%+v ch=%d sc=%d acts=%d",
			gran.Novel.WordCount, len(gran.Chapters), len(gran.Scenes), len(gran.Acts))
	}

	traj := stats.ComputeSequentialTrajectory(gran.Scenes)
	if len(traj) != 2 {
		t.Fatalf("expected 2 trajectory deltas across 3 scenes, got %d", len(traj))
	}

	csvOut, err := stats.FormatUnits(gran.Scenes, "csv")
	if err != nil || !strings.Contains(csvOut, "granularity,index,id,title") {
		t.Fatalf("unexpected CSV units export: err=%v out=%q", err, csvOut)
	}
	tsvOut, err := stats.FormatDeltas(traj, "tsv")
	if err != nil || !strings.Contains(tsvOut, "from_id\tfrom_title\tto_id") {
		t.Fatalf("unexpected TSV deltas export: err=%v out=%q", err, tsvOut)
	}
	ndOut, err := stats.FormatUnits(gran.Chapters, "ndjson")
	if err != nil || len(strings.Split(strings.TrimSpace(ndOut), "\n")) != 2 {
		t.Fatalf("unexpected NDJSON export: err=%v out=%q", err, ndOut)
	}

	// Mutate ch2 and verify snapshot-to-working comparison detects positive word delta.
	if _, err := proj.SaveChapter(ch2, []core.Scene{
		{
			ID: ch2 + "#s1", ChapterID: ch2, ChapterNum: 2, SceneInChap: 1,
			Paragraphs: []core.Paragraph{
				{
					Index:     0,
					HTML:      `<p>"We leave at dawn," Brandon said quietly. Rain lashed the windowpanes all night long while lanterns swung.</p>`,
					PlainText: `"We leave at dawn," Brandon said quietly. Rain lashed the windowpanes all night long while lanterns swung.`,
				},
			},
		},
	}); err != nil {
		t.Fatal(err)
	}

	cmp, err := stats.CompareVersions(proj, "latest", "working", stats.GranularityChapter)
	if err != nil {
		t.Fatal(err)
	}
	if cmp.Overall.WordCountDelta <= 0 || len(cmp.UnitDeltas) != 2 || cmp.UnitDeltas[1].WordCountDelta <= 0 {
		t.Fatalf("expected positive version delta on ch2, got %+v", cmp)
	}
}
