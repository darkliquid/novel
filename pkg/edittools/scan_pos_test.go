package edittools_test

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/darkliquid/novel/pkg/core"
	"github.com/darkliquid/novel/pkg/edittools"
	"github.com/darkliquid/novel/pkg/storage"
)

func initPOSFixtureProject(t *testing.T, chHTML string) *storage.Project {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "pos-scan-book")
	proj, err := storage.InitProject(dir, "POS Scan Book", "Alice", core.ProseFormatNEOHTML)
	if err != nil {
		t.Fatalf("InitProject: %v", err)
	}
	ch1ID := proj.Manifest.ChapterOrder[0]
	scenes, err := storage.ParseNEOHTML(ch1ID, 1, chHTML)
	if err != nil {
		t.Fatalf("ParseNEOHTML: %v", err)
	}
	if _, err := proj.SaveChapter(ch1ID, scenes); err != nil {
		t.Fatalf("SaveChapter: %v", err)
	}
	return proj
}

func TestScanPOSTagFiltering(t *testing.T) {
	t.Parallel()
	html := `<p>Mara wanted to run down the hill after the long run.</p>`
	proj := initPOSFixtureProject(t, html)

	allRep, err := edittools.Scan(proj, edittools.ScanOptions{
		Terms: []string{"run"},
	})
	if err != nil {
		t.Fatalf("Scan all: %v", err)
	}
	if allRep.TotalMatches != 2 {
		t.Fatalf("expected 2 unfiltered matches for 'run', got %d (%+v)", allRep.TotalMatches, allRep.Matches)
	}

	verbRep, err := edittools.Scan(proj, edittools.ScanOptions{
		Terms:  []string{"run"},
		POSTag: " vb ",
	})
	if err != nil {
		t.Fatalf("Scan VB: %v", err)
	}
	if verbRep.TotalMatches != 1 {
		t.Fatalf("expected 1 VB match for 'run', got %d (%+v)", verbRep.TotalMatches, verbRep.Matches)
	}
	if !strings.Contains(verbRep.Matches[0].Excerpt, "to run") {
		t.Fatalf("expected verb occurrence in excerpt, got %q", verbRep.Matches[0].Excerpt)
	}

	nounRep, err := edittools.Scan(proj, edittools.ScanOptions{
		Terms:  []string{"run"},
		POSTag: "NN",
	})
	if err != nil {
		t.Fatalf("Scan NN: %v", err)
	}
	if nounRep.TotalMatches != 1 {
		t.Fatalf("expected 1 NN match for 'run', got %d (%+v)", nounRep.TotalMatches, nounRep.Matches)
	}
	if !strings.Contains(nounRep.Matches[0].Excerpt, "long run") {
		t.Fatalf("expected noun occurrence in excerpt, got %q", nounRep.Matches[0].Excerpt)
	}
}

func TestScanPOSPresetsPassiveAndStativeExclusion(t *testing.T) {
	t.Parallel()
	html := `<p>The heavy gate was broken by the storm. The crates were quietly carried inside.</p>` +
		`<p>Mara was tired and exhausted, yet she was pleased with the shelter.</p>`
	proj := initPOSFixtureProject(t, html)

	rep, err := edittools.Scan(proj, edittools.ScanOptions{
		POSPresets: []string{"passive"},
	})
	if err != nil {
		t.Fatalf("Scan passive: %v", err)
	}
	if rep.TotalMatches != 2 {
		t.Fatalf("expected 2 passive matches, got %d (%+v)", rep.TotalMatches, rep.Matches)
	}
	if rep.RuleCounts["pos:passive"] != 2 {
		t.Fatalf("expected pos:passive count 2, got %+v", rep.RuleCounts)
	}
	if rep.Matches[0].Match != "was broken" {
		t.Fatalf("expected first passive match 'was broken', got %q", rep.Matches[0].Match)
	}
	if rep.Matches[1].Match != "were quietly carried" {
		t.Fatalf("expected second passive match 'were quietly carried', got %q", rep.Matches[1].Match)
	}
}

func TestScanPOSPresetsProgressive(t *testing.T) {
	t.Parallel()
	html := `<p>Callum was running toward the pier while the guards were slowly closing the gate.</p>` +
		`<p>The harbor is glowing in the dusk.</p>`
	proj := initPOSFixtureProject(t, html)

	rep, err := edittools.Scan(proj, edittools.ScanOptions{
		POSPresets: []string{"progressive"},
	})
	if err != nil {
		t.Fatalf("Scan progressive: %v", err)
	}
	if rep.TotalMatches != 2 {
		t.Fatalf("expected 2 progressive matches, got %d (%+v)", rep.TotalMatches, rep.Matches)
	}
	if rep.Matches[0].Match != "was running" {
		t.Fatalf("expected 'was running', got %q", rep.Matches[0].Match)
	}
	if rep.Matches[1].Match != "were slowly closing" {
		t.Fatalf("expected 'were slowly closing', got %q", rep.Matches[1].Match)
	}
}

func TestScanPOSPresetsVBGOpener(t *testing.T) {
	t.Parallel()
	html := `<p>Walking down the pier, Mara checked the locks. She paused, watching the fog. Turning sharply, she left.</p>` +
		`<p>"Wait," running toward the gate, he called.</p>`
	proj := initPOSFixtureProject(t, html)

	rep, err := edittools.Scan(proj, edittools.ScanOptions{
		POSPresets: []string{"vbg-opener"},
	})
	if err != nil {
		t.Fatalf("Scan vbg-opener: %v", err)
	}
	if rep.TotalMatches != 2 {
		t.Fatalf("expected 2 vbg-opener matches, got %d (%+v)", rep.TotalMatches, rep.Matches)
	}
	if rep.Matches[0].Match != "Walking" || rep.Matches[1].Match != "Turning" {
		t.Fatalf("unexpected vbg-opener matches: %+v", rep.Matches)
	}
}

func TestScanPOSPresetsAdverbTag(t *testing.T) {
	t.Parallel()
	html := `<p>"Keep moving," Mara whispered softly.</p>` +
		`<p>"Do not stop," Callum angrily shouted.</p>` +
		`<p>"No," she said back.</p>` +
		`<p>He whispered softly to himself in the empty corridor.</p>`
	proj := initPOSFixtureProject(t, html)

	rep, err := edittools.Scan(proj, edittools.ScanOptions{
		POSPresets: []string{"adverb-tag"},
	})
	if err != nil {
		t.Fatalf("Scan adverb-tag: %v", err)
	}
	if rep.TotalMatches != 2 {
		t.Fatalf("expected 2 adverb-tag matches, got %d (%+v)", rep.TotalMatches, rep.Matches)
	}
	if rep.Matches[0].Match != "whispered softly" {
		t.Fatalf("expected 'whispered softly', got %q", rep.Matches[0].Match)
	}
	if rep.Matches[1].Match != "angrily shouted" {
		t.Fatalf("expected 'angrily shouted', got %q", rep.Matches[1].Match)
	}
}

func TestScanInvalidPOSPresetReturnsError(t *testing.T) {
	t.Parallel()
	proj := initPOSFixtureProject(t, `<p>Simple sentence.</p>`)

	_, err := edittools.Scan(proj, edittools.ScanOptions{
		POSPresets: []string{"bogus-preset"},
	})
	if err == nil {
		t.Fatal("expected error for unknown POS preset, got nil")
	}
	for _, want := range []string{"passive", "vbg-opener", "adverb-tag", "progressive"} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("expected error %q to list valid preset %q", err.Error(), want)
		}
	}
}
