package edittools_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/darkliquid/novel/pkg/attribution"
	"github.com/darkliquid/novel/pkg/bible"
	"github.com/darkliquid/novel/pkg/core"
	"github.com/darkliquid/novel/pkg/edittools"
	"github.com/darkliquid/novel/pkg/snapshot"
	"github.com/darkliquid/novel/pkg/storage"
)

func initFixtureProject(t *testing.T) *storage.Project {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "edittools-book")
	proj, err := storage.InitProject(dir, "Grey Town", "Alice", core.ProseFormatNEOHTML)
	if err != nil {
		t.Fatalf("InitProject: %v", err)
	}
	ch1ID := proj.Manifest.ChapterOrder[0]
	proj.Manifest.ChapterTitles[ch1ID] = "Callum Reid on the Platform"
	proj.Manifest.ChapterNotes[ch1ID] = "Introduces Callum Reid and Tasha."
	proj.Manifest.WordGoal = 1000
	if err := proj.SaveManifest(); err != nil {
		t.Fatalf("SaveManifest: %v", err)
	}

	ch2ID, err := proj.CreateChapter("Tasha at the Bus Depot", "")
	if err != nil {
		t.Fatalf("CreateChapter: %v", err)
	}

	ch1HTML := `<p><span data-entity="character:callum-reid">Callum Reid</span> watched ` +
		`<em>Callum</em>'s brother cross the road. Tasha called out, "Wait for Kieran!"</p>` +
		`<p>He moved without turning,checking the lock twice. ` +
		`The rusted sign read "Open."</p>`
	ch1Scenes, err := storage.ParseNEOHTML(ch1ID, 1, ch1HTML)
	if err != nil {
		t.Fatalf("ParseNEOHTML ch1: %v", err)
	}
	if _, err := proj.SaveChapter(ch1ID, ch1Scenes); err != nil {
		t.Fatalf("SaveChapter ch1: %v", err)
	}

	ch2HTML := `<p>Rain drummed on the bus depot roof as Tasha waited for Callum Reid.</p>` +
		`<p class="scene-break">***</p>` +
		`<p>Kieran opened the shutter and spoke to CALLUM across the yard.</p>`
	ch2Scenes, err := storage.ParseNEOHTML(ch2ID, 2, ch2HTML)
	if err != nil {
		t.Fatalf("ParseNEOHTML ch2: %v", err)
	}
	if _, err := proj.SaveChapter(ch2ID, ch2Scenes); err != nil {
		t.Fatalf("SaveChapter ch2: %v", err)
	}

	g, err := bible.LoadGraph(proj)
	if err != nil {
		t.Fatalf("LoadGraph: %v", err)
	}
	if _, err := bible.UpsertNote(proj, g, core.Note{
		ID:      "callum-reid",
		Type:    core.NoteTypeCharacter,
		Title:   "Callum Reid",
		Aliases: []string{"Callum", "Reid"},
		Fields:  map[string]string{"role": "Friend of Tasha and Kieran"},
		Body:    "Callum Reid lives near the depot with his sister Tasha.",
	}); err != nil {
		t.Fatalf("UpsertNote: %v", err)
	}

	if err := proj.SaveSceneSheets(ch1ID, []core.SceneSheet{{
		ID:          ch1ID + "#s1",
		ChapterID:   ch1ID,
		SceneInChap: 1,
		Title:       "Callum arrives",
		Synopsis:    "Callum Reid meets Tasha before Kieran shows up.",
		POV:         "Callum Reid",
		CastIDs:     []string{"callum-reid", "tasha"},
	}}); err != nil {
		t.Fatalf("SaveSceneSheets: %v", err)
	}

	if _, err := proj.RecalcWordCount(); err != nil {
		t.Fatalf("RecalcWordCount: %v", err)
	}
	return proj
}

func TestReplaceHTMLPreservesTagsAndCrossTagMatches(t *testing.T) {
	t.Parallel()

	m, err := edittools.NewTextMatcher(edittools.MatchConfig{
		From:         "Callum Reid",
		To:           "Colin Mathers",
		WordBoundary: true,
	})
	if err != nil {
		t.Fatal(err)
	}

	// Tag attribute data-entity must remain untouched while cross-element text updates cleanly.
	raw := `<p>He saw <span data-entity="character:callum-reid"><em>Callum</em> Reid</span> leave.</p>`
	updated, occs, err := edittools.ReplaceHTML(raw, m, 0, 40)
	if err != nil {
		t.Fatalf("ReplaceHTML: %v", err)
	}
	if len(occs) != 1 {
		t.Fatalf("expected 1 match, got %d", len(occs))
	}
	if !strings.Contains(updated, `data-entity="character:callum-reid"`) {
		t.Fatalf("expected data-entity attribute preserved, got %q", updated)
	}
	if !strings.Contains(updated, "Colin Mathers") || strings.Contains(updated, "Callum") {
		t.Fatalf("expected visible text updated to Colin Mathers, got %q", updated)
	}
}

func TestRenameLongestFirstAllScopesDryRunAndApply(t *testing.T) {
	t.Parallel()
	proj := initFixtureProject(t)

	mapPath := filepath.Join(t.TempDir(), "renames.yaml")
	mapYAML := "Callum: Colin\nCallum Reid: Colin Mathers\nReid: Mathers\nTasha: Katy\nKieran: Tanner\n"
	if err := os.WriteFile(mapPath, []byte(mapYAML), 0o600); err != nil {
		t.Fatal(err)
	}
	pairs, err := edittools.LoadRenamePairs(mapPath)
	if err != nil {
		t.Fatalf("LoadRenamePairs: %v", err)
	}

	// Dry-run must report hits without mutating files or creating snapshots.
	dryRep, err := edittools.Rename(proj, edittools.RenameOptions{
		Pairs:        pairs,
		WordBoundary: true,
		IgnoreCase:   true,
		PreserveCase: true,
		DryRun:       true,
	})
	if err != nil {
		t.Fatalf("Rename dry-run: %v", err)
	}
	if dryRep.TotalMatches == 0 || dryRep.ChaptersChanged != 2 || dryRep.NotesChanged != 1 ||
		dryRep.SheetsChanged != 1 || !dryRep.ManifestChanged || dryRep.Snapshot != "" {
		t.Fatalf("unexpected dry-run rename report: %+v", dryRep)
	}

	// Verify disk unchanged after dry-run.
	ch1Before, err := proj.LoadChapter(proj.Manifest.ChapterOrder[0], 1)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(ch1Before.RawContent, "Callum Reid") {
		t.Fatalf("dry-run modified chapter on disk: %q", ch1Before.RawContent)
	}

	// Apply mode updates chapters (preserving data-entity), notes, sheets, manifest, snapshot, and attribution.
	applyRep, err := edittools.Rename(proj, edittools.RenameOptions{
		Pairs:        pairs,
		WordBoundary: true,
		IgnoreCase:   true,
		PreserveCase: true,
		DryRun:       false,
		Author:       "Alice",
		IsAI:         true,
	})
	if err != nil {
		t.Fatalf("Rename apply: %v", err)
	}
	if applyRep.Snapshot == "" || applyRep.ChaptersChanged != 2 {
		t.Fatalf("unexpected apply rename report: %+v", applyRep)
	}

	ch1After, err := proj.LoadChapter(proj.Manifest.ChapterOrder[0], 1)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(ch1After.RawContent, `data-entity="character:callum-reid"`) {
		t.Fatalf("expected data-entity attribute preserved, got %q", ch1After.RawContent)
	}
	if !strings.Contains(ch1After.Scenes[0].PlainText, "Colin Mathers watched Colin's brother") {
		t.Fatalf("expected longest-first rename in ch1, got %q", ch1After.Scenes[0].PlainText)
	}
	if !strings.Contains(ch1After.Scenes[0].PlainText, "Katy") ||
		!strings.Contains(ch1After.Scenes[0].PlainText, "Tanner") {
		t.Fatalf("expected Katy and Tanner in ch1, got %q", ch1After.Scenes[0].PlainText)
	}

	ch2After, err := proj.LoadChapter(proj.Manifest.ChapterOrder[1], 2)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(ch2After.Scenes[1].PlainText, "COLIN") {
		t.Fatalf("expected case-preserved COLIN in ch2 scene 2, got %q", ch2After.Scenes[1].PlainText)
	}

	// Check Bible note, sheet, and manifest were renamed too.
	g, err := bible.LoadGraph(proj)
	if err != nil {
		t.Fatal(err)
	}
	note, ok := g.Notes["callum-reid"]
	if !ok || note.Title != "Colin Mathers" || !strings.Contains(note.Body, "Katy") {
		t.Fatalf("expected renamed note preserving ID, got %+v", note)
	}
	sheets, err := proj.LoadSceneSheets(proj.Manifest.ChapterOrder[0])
	if err != nil {
		t.Fatal(err)
	}
	if sheets[0].POV != "Colin Mathers" || !strings.Contains(sheets[0].Synopsis, "Tanner") {
		t.Fatalf("expected renamed scene sheet, got %+v", sheets[0])
	}
	if proj.Manifest.ChapterTitles[proj.Manifest.ChapterOrder[0]] != "Colin Mathers on the Platform" {
		t.Fatalf("expected renamed chapter title, got %q", proj.Manifest.ChapterTitles[proj.Manifest.ChapterOrder[0]])
	}

	snaps, err := snapshot.ListSnapshots(proj)
	if err != nil || len(snaps) == 0 {
		t.Fatalf("expected pre-edit-rename snapshot, got snaps=%+v err=%v", snaps, err)
	}
	attrIdx, err := attribution.LoadIndex(proj)
	if err != nil || len(attrIdx.AIEntries) == 0 {
		t.Fatalf("expected attribution entries recorded, got len=%d err=%v", len(attrIdx.AIEntries), err)
	}
}

func TestReplaceTransactionalGuardsAndSpec(t *testing.T) {
	t.Parallel()
	proj := initFixtureProject(t)

	// ExpectMatches mismatch must abort without writing anything.
	_, err := edittools.Replace(proj, edittools.ReplaceOptions{
		Rules: []edittools.ReplaceRule{{
			From:          "without turning,checking",
			To:            "without turning, checking",
			ExpectMatches: 2, // actually matches 1
		}},
	})
	if err == nil || !strings.Contains(err.Error(), "expected exactly 2") {
		t.Fatalf("expected ExpectMatches guard failure, got %v", err)
	}

	// Load YAML spec and apply cleanly.
	specPath := filepath.Join(t.TempDir(), "fixes.yaml")
	specContent := `rules:
  - from: "without turning,checking"
    to: "keeping his eyes on the latch, checking"
    expect_matches: 1
  - from: "The rusted"
    to: "The faded"
    expect_matches: 1
`
	if err := os.WriteFile(specPath, []byte(specContent), 0o600); err != nil {
		t.Fatal(err)
	}
	rules, err := edittools.LoadReplaceSpec(specPath)
	if err != nil {
		t.Fatalf("LoadReplaceSpec: %v", err)
	}
	rep, err := edittools.Replace(proj, edittools.ReplaceOptions{
		Rules:  rules,
		Author: "Alice",
		IsAI:   true,
	})
	if err != nil {
		t.Fatalf("Replace apply: %v", err)
	}
	if rep.TotalMatches != 2 || rep.ChaptersChanged != 1 || rep.Snapshot == "" {
		t.Fatalf("unexpected replace report: %+v", rep)
	}
	ch1, err := proj.LoadChapter(proj.Manifest.ChapterOrder[0], 1)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(ch1.Scenes[0].PlainText, "keeping his eyes on the latch, checking") ||
		!strings.Contains(ch1.Scenes[0].PlainText, "The faded sign") {
		t.Fatalf("unexpected updated ch1 prose: %q", ch1.Scenes[0].PlainText)
	}
}

func TestExportDirAndSyncDirRoundTrip(t *testing.T) {
	t.Parallel()
	proj := initFixtureProject(t)
	exportDir := filepath.Join(t.TempDir(), "drafts")

	expRep, err := edittools.ExportDir(proj, edittools.ExportDirOptions{
		OutDir: exportDir,
	})
	if err != nil {
		t.Fatalf("ExportDir: %v", err)
	}
	if expRep.FilesCount != 2 {
		t.Fatalf("expected 2 exported chapter files, got %d", expRep.FilesCount)
	}

	// Overwrite guard must refuse re-export without Overwrite: true.
	if _, err := edittools.ExportDir(proj, edittools.ExportDirOptions{OutDir: exportDir}); err == nil {
		t.Fatal("expected overwrite guard error")
	}

	// Sync without modifications should mark both chapters unchanged.
	unchangedRep, err := edittools.SyncDir(proj, edittools.SyncDirOptions{
		SrcDir:      exportDir,
		OnlyChanged: true,
	})
	if err != nil {
		t.Fatalf("SyncDir unchanged: %v", err)
	}
	if unchangedRep.Unchanged != 2 || unchangedRep.Updated != 0 || unchangedRep.Snapshot != "" {
		t.Fatalf("expected 2 unchanged, got %+v", unchangedRep)
	}

	// Edit ch02.md and add an unrelated notes.md file; sync should update only ch02 and report skipped notes.md.
	ch2Path := filepath.Join(exportDir, "ch02.md")
	newCh2 := "Dry wind rattled the depot gate as Katy waited.\n\n***\n\nTanner lifted the shutter.\n"
	if err := os.WriteFile(ch2Path, []byte(newCh2), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(exportDir, "scratch-notes.md"), []byte("ignore me"), 0o600); err != nil {
		t.Fatal(err)
	}

	syncRep, err := edittools.SyncDir(proj, edittools.SyncDirOptions{
		SrcDir:      exportDir,
		OnlyChanged: true,
		Author:      "Alice",
		IsAI:        true,
	})
	if err != nil {
		t.Fatalf("SyncDir updated: %v", err)
	}
	if syncRep.Updated != 1 || syncRep.Unchanged != 1 || len(syncRep.Skipped) != 1 || syncRep.Snapshot == "" {
		t.Fatalf("unexpected sync report: %+v", syncRep)
	}

	ch2Reloaded, err := proj.LoadChapter(proj.Manifest.ChapterOrder[1], 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(ch2Reloaded.Scenes) != 2 || !strings.Contains(ch2Reloaded.Scenes[0].PlainText, "Dry wind rattled") {
		t.Fatalf("expected 2 scenes synced in ch2, got %+v", ch2Reloaded.Scenes)
	}

	// Collision check: two files mapping to chapter 1 must error.
	if err := os.WriteFile(filepath.Join(exportDir, "chapter-01.md"), []byte("dup"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := edittools.SyncDir(proj, edittools.SyncDirOptions{SrcDir: exportDir}); err == nil ||
		!strings.Contains(err.Error(), "both map to") {
		t.Fatalf("expected duplicate mapping error, got %v", err)
	}
}

func TestPatchSheetsFlagsAndSpec(t *testing.T) {
	t.Parallel()
	proj := initFixtureProject(t)

	specPath := filepath.Join(t.TempDir(), "sheets.yaml")
	specYAML := `- scene: "1"
  synopsis_append: "Ends with the shutter jamming."
  add_cast: ["kieran", "tasha"]
  remove_cast: ["tasha"]
  status: "revised"
- scene: "2.1-2"
  pov: "Katy"
  polarity: "-"
`
	if err := os.WriteFile(specPath, []byte(specYAML), 0o600); err != nil {
		t.Fatal(err)
	}
	patches, err := edittools.LoadPatchSheetsSpec(specPath)
	if err != nil {
		t.Fatalf("LoadPatchSheetsSpec: %v", err)
	}
	// Replace "2.1-2" with valid range "2-3" (scenes 2 and 3 in ch2).
	patches[1].Scene = "2-3"

	rep, err := edittools.PatchSheets(proj, edittools.PatchSheetsOptions{
		Patches: patches,
	})
	if err != nil {
		t.Fatalf("PatchSheets: %v", err)
	}
	if rep.SheetsChanged != 3 || rep.FilesChanged != 2 {
		t.Fatalf("unexpected patch-sheets report: %+v", rep)
	}

	ch1Sheets, err := proj.LoadSceneSheets(proj.Manifest.ChapterOrder[0])
	if err != nil {
		t.Fatal(err)
	}
	if ch1Sheets[0].Status != core.StatusRevised ||
		!strings.Contains(ch1Sheets[0].Synopsis, "Ends with the shutter jamming.") ||
		strings.Join(ch1Sheets[0].CastIDs, ",") != "callum-reid,kieran" {
		t.Fatalf("unexpected ch1 sheet: %+v", ch1Sheets[0])
	}

	ch2Sheets, err := proj.LoadSceneSheets(proj.Manifest.ChapterOrder[1])
	if err != nil {
		t.Fatal(err)
	}
	if len(ch2Sheets) != 2 || ch2Sheets[0].POV != "Katy" || ch2Sheets[1].Polarity != core.PolarityNegative {
		t.Fatalf("unexpected ch2 sheets: %+v", ch2Sheets)
	}
}

func TestScanTermsPunctuationWordCountsAndOpenings(t *testing.T) {
	t.Parallel()
	proj := initFixtureProject(t)

	// Simulate an external editor leaving double spaces, stray markdown, space before punct, and unmatched quote.
	ch1ID := proj.Manifest.ChapterOrder[0]
	rawDirty := `<p><span data-entity="character:callum-reid">Callum Reid</span> watched ` +
		`Tasha cross the road. "Wait for Kieran !"</p>` +
		`<p>He moved without turning,checking the lock twice.  ` +
		`The **stray** sign read "Open.</p>`
	if err := os.WriteFile(proj.ChapterPath(ch1ID), []byte(rawDirty), 0o600); err != nil {
		t.Fatal(err)
	}

	rep, err := edittools.Scan(proj, edittools.ScanOptions{
		Scopes:            []edittools.Scope{edittools.ScopeChapters, edittools.ScopeNotes},
		Terms:             []string{"Tasha", "Kieran"},
		Patterns:          []string{`bus depot`},
		IgnoreCase:        true,
		CheckPunctuation:  true,
		IncludeWordCounts: true,
		IncludeOpenings:   true,
	})
	if err != nil {
		t.Fatalf("Scan: %v", err)
	}
	if rep.TotalMatches < 5 {
		t.Fatalf(
			"expected >=5 term/pattern matches across chapters & notes, got %d (%+v)",
			rep.TotalMatches,
			rep.RuleCounts,
		)
	}
	// Expect missing_space (",checking"), double_space ("  "), space_before_punct (" !"), stray_markdown ("**stray**"), unmatched_quote (`"`).
	if rep.PunctuationCount < 5 {
		t.Fatalf("expected >=5 punctuation issues, got %d: %+v", rep.PunctuationCount, rep.PunctuationIssues)
	}
	if rep.WordCounts == nil || rep.WordCounts.ChapterCount != 2 || rep.WordCounts.TotalWords == 0 {
		t.Fatalf("unexpected word counts summary: %+v", rep.WordCounts)
	}
	if len(rep.Openings) != 2 || rep.Openings[0].Opening == "" || rep.Openings[1].Closing == "" {
		t.Fatalf("unexpected openings: %+v", rep.Openings)
	}
	if txt := edittools.FormatScanText(rep); !strings.Contains(txt, "## Word Counts") ||
		!strings.Contains(txt, "## Chapter Openings & Closings") {
		t.Fatalf("unexpected formatted scan output:\n%s", txt)
	}
}

func TestTriageViewsForensicAuditStatsAndAll(t *testing.T) {
	t.Parallel()
	proj := initFixtureProject(t)

	rep, err := edittools.Triage(proj, edittools.TriageOptions{
		View:             edittools.ViewAll,
		Section:          "openings",
		StatsGranularity: "chapter",
	})
	if err != nil {
		t.Fatalf("Triage(all): %v", err)
	}
	if rep.Forensic == nil || rep.Audit == nil || rep.Stats == nil {
		t.Fatalf("expected all three triage views populated: %+v", rep)
	}
	if rep.Forensic.Dossiers == nil || len(rep.Forensic.Dossiers.OpeningsClosings.Chapters) != 2 {
		t.Fatalf("expected openings dossier populated, got %+v", rep.Forensic.Dossiers)
	}
	if len(rep.Stats.Rows) != 2 {
		t.Fatalf("expected 2 chapter stats rows, got %d", len(rep.Stats.Rows))
	}
	txt := edittools.FormatTriageText(rep)
	for _, want := range []string{"## Forensic:", "### Dossier: openings", "## Audit:", "## Stats (chapter):"} {
		if !strings.Contains(txt, want) {
			t.Fatalf("expected %q in triage text:\n%s", want, txt)
		}
	}
}

func TestMultiParagraphDialogueQuotesAndRegexWarning(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "dialogue-book")
	proj, err := storage.InitProject(dir, "Dialogue Test", "Alice", core.ProseFormatNEOHTML)
	if err != nil {
		t.Fatal(err)
	}
	ch1ID := proj.Manifest.ChapterOrder[0]
	html := `<p>“First paragraph of a long speech without closing quote.</p>` +
		`<p>“Second paragraph closes the speech properly.”</p>`
	scenes, err := storage.ParseNEOHTML(ch1ID, 1, html)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := proj.SaveChapter(ch1ID, scenes); err != nil {
		t.Fatal(err)
	}

	scanRep, err := edittools.Scan(proj, edittools.ScanOptions{CheckPunctuation: true})
	if err != nil {
		t.Fatalf("Scan: %v", err)
	}
	if scanRep.PunctuationCount != 0 {
		t.Fatalf("expected 0 punctuation issues on multi-paragraph dialogue, got %+v", scanRep.PunctuationIssues)
	}

	// Regex replace dry-run emits safety warning; maxMatches guard aborts cleanly.
	rep, err := edittools.Replace(proj, edittools.ReplaceOptions{
		Rules: []edittools.ReplaceRule{{
			From:  `paragraph\s+of`,
			To:    "section of",
			Regex: true,
		}},
		DryRun: true,
	})
	if err != nil {
		t.Fatalf("Replace regex dry-run: %v", err)
	}
	if len(rep.Warnings) == 0 || rep.TotalMatches != 1 {
		t.Fatalf("expected regex warning and 1 match, got %+v", rep)
	}
	if _, err := edittools.Replace(proj, edittools.ReplaceOptions{
		Rules: []edittools.ReplaceRule{{
			From:       "paragraph",
			To:         "section",
			MaxMatches: 1, // matches 2
		}},
	}); err == nil || !strings.Contains(err.Error(), "exceeding maxMatches=1") {
		t.Fatalf("expected maxMatches guard error, got %v", err)
	}
}
