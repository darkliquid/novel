package stats_test

import (
	"path/filepath"
	"testing"

	"github.com/darkliquid/novel-mcp/pkg/bible"
	"github.com/darkliquid/novel-mcp/pkg/core"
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
