package edittools_test

import (
	"strings"
	"testing"

	"github.com/darkliquid/novel/pkg/core"
	"github.com/darkliquid/novel/pkg/edittools"
	"github.com/darkliquid/novel/pkg/snapshot"
	"github.com/darkliquid/novel/pkg/storage"
)

func TestDewatermarkTextDeterministicAndDisruptive(t *testing.T) {
	t.Parallel()

	sample := "Callum walked slowly along the cold and dark road, because he wanted to reach the old house. " +
		"He thought she would not be there, and he was actually quite nervous. " +
		"However, the bright light in the small room showed that she had waited."

	opts := edittools.DewatermarkOptions{
		Seed:             42,
		NGramLen:         5,
		Intensity:        0.6,
		TargetCoverage:   0.85,
		PreserveDialogue: true,
	}

	out1, res1 := edittools.DewatermarkText(sample, opts)
	out2, res2 := edittools.DewatermarkText(sample, opts)
	if out1 != out2 {
		t.Fatalf("expected deterministic output for identical seed:\n1: %s\n2: %s", out1, out2)
	}
	if res1.WindowsTotal == 0 || res1.DisruptionRate < 0.70 {
		t.Fatalf("expected high n-gram disruption rate >= 0.70, got %+v", res1)
	}
	if res1 != res2 {
		t.Fatalf("expected identical stats for identical seed: %+v vs %+v", res1, res2)
	}
	if out1 == sample {
		t.Fatalf("expected text to be modified, got unchanged sample")
	}
}

func TestDewatermarkTextPreserveDialogue(t *testing.T) {
	t.Parallel()

	dialogue := `"Do not walk slowly into that dark house," she said.`
	input := "He was very afraid, because the wind was cold. " + dialogue + " He nodded quietly."

	out, _ := edittools.DewatermarkText(input, edittools.DewatermarkOptions{
		Seed:             7,
		NGramLen:         5,
		Intensity:        0.9,
		TargetCoverage:   0.95,
		PreserveDialogue: true,
	})
	if !strings.Contains(out, dialogue) {
		t.Fatalf("expected quoted dialogue to be preserved verbatim.\nwant substring: %s\ngot: %s", dialogue, out)
	}
}

func TestParseDewatermarkOps(t *testing.T) {
	t.Parallel()

	ops, err := edittools.ParseDewatermarkOps([]string{"restructure,substitute", "insert"})
	if err != nil {
		t.Fatalf("ParseDewatermarkOps valid: %v", err)
	}
	if len(ops) != 3 {
		t.Fatalf("expected 3 ops, got %v", ops)
	}
	if _, err := edittools.ParseDewatermarkOps([]string{"bogus"}); err == nil {
		t.Fatal("expected error for unknown dewatermark op")
	}
}

func TestDewatermarkProjectDryRunAndApplyPreservesHTML(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	proj, err := storage.InitProject(dir, "Watermark Test", "Alice", core.ProseFormatNEOHTML)
	if err != nil {
		t.Fatalf("InitProject: %v", err)
	}
	chID := proj.Manifest.ChapterOrder[0]
	rawHTML := `<p><span data-entity="character:callum">Callum</span> walked slowly down the cold and dark road, ` +
		`because he was very afraid. <em>He thought she would not wait.</em></p>` +
		`<p>Tasha said, "Do not worry about the old house."</p>`
	scenes, err := storage.ParseNEOHTML(chID, 1, rawHTML)
	if err != nil {
		t.Fatalf("ParseNEOHTML: %v", err)
	}
	if _, err := proj.SaveChapter(chID, scenes); err != nil {
		t.Fatalf("SaveChapter: %v", err)
	}

	dryRep, err := edittools.Dewatermark(proj, edittools.DewatermarkOptions{
		Seed:             99,
		NGramLen:         5,
		Intensity:        0.75,
		TargetCoverage:   0.85,
		PreserveDialogue: true,
		DryRun:           true,
	})
	if err != nil {
		t.Fatalf("Dewatermark dry-run: %v", err)
	}
	if !dryRep.DryRun || dryRep.ParagraphsChanged == 0 {
		t.Fatalf("unexpected dry-run report: %+v", dryRep)
	}
	reloadedDry, err := proj.LoadChapter(chID, 1)
	if err != nil {
		t.Fatalf("LoadChapter after dry-run: %v", err)
	}
	if reloadedDry.Scenes[0].Paragraphs[0].HTML != scenes[0].Paragraphs[0].HTML {
		t.Fatalf("dry-run modified chapter on disk")
	}

	applyRep, err := edittools.Dewatermark(proj, edittools.DewatermarkOptions{
		Seed:             99,
		NGramLen:         5,
		Intensity:        0.75,
		TargetCoverage:   0.85,
		PreserveDialogue: true,
	})
	if err != nil {
		t.Fatalf("Dewatermark apply: %v", err)
	}
	if applyRep.DryRun || applyRep.ChaptersChanged != 1 || applyRep.Snapshot == "" {
		t.Fatalf("unexpected apply report: %+v", applyRep)
	}
	if txt := edittools.FormatDewatermarkText(applyRep); !strings.Contains(txt, "N-gram disruption:") {
		t.Fatalf("unexpected formatted report:\n%s", txt)
	}

	reloaded, err := proj.LoadChapter(chID, 1)
	if err != nil {
		t.Fatalf("LoadChapter after apply: %v", err)
	}
	p0HTML := reloaded.Scenes[0].Paragraphs[0].HTML
	if !strings.Contains(p0HTML, `data-entity="character:callum"`) || !strings.Contains(p0HTML, "<em>") {
		t.Fatalf("expected inline HTML tags and entity attributes preserved, got: %s", p0HTML)
	}
	p1Plain := reloaded.Scenes[0].Paragraphs[1].PlainText
	if !strings.Contains(p1Plain, `"Do not worry about the old house."`) {
		t.Fatalf("expected dialogue preserved in second paragraph, got: %s", p1Plain)
	}

	snaps, err := snapshot.ListSnapshots(proj)
	if err != nil || len(snaps) == 0 {
		t.Fatalf("expected pre-edit-dewatermark snapshot, got snaps=%v err=%v", snaps, err)
	}
}
