package commands

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/darkliquid/novel/pkg/core"
	"github.com/darkliquid/novel/pkg/edittools"
	"github.com/darkliquid/novel/pkg/storage"
)

func setupEditToolsCLIProject(t *testing.T) *storage.Project {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "cli-edit-tools")
	proj, err := storage.InitProject(dir, "CLI Edit Book", "Author", core.ProseFormatNEOHTML)
	if err != nil {
		t.Fatal(err)
	}
	ch1 := proj.Manifest.ChapterOrder[0]
	ch2, err := proj.CreateChapter("Second Chapter", "")
	if err != nil {
		t.Fatal(err)
	}
	s1, err := storage.ParseNEOHTML(ch1, 1, `<p>Callum stood on the pier,waiting for Tasha.</p>`)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := proj.SaveChapter(ch1, s1); err != nil {
		t.Fatal(err)
	}
	s2, err := storage.ParseNEOHTML(ch2, 2, `<p>Tasha waved back at Callum from the ferry.</p>`)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := proj.SaveChapter(ch2, s2); err != nil {
		t.Fatal(err)
	}
	_, _ = proj.RecalcWordCount()
	return proj
}

func TestEditToolsCLIScanRenameReplaceSyncAndTriage(t *testing.T) {
	origProj := flagProject
	origJSON := flagJSON
	t.Cleanup(func() {
		flagProject = origProj
		flagJSON = origJSON
	})

	proj := setupEditToolsCLIProject(t)
	flagProject = proj.Root

	// 1. scan --term Callum --check-punctuation --fail-on-match should fail with non-nil error.
	flagJSON = true
	var scanBuf bytes.Buffer
	scanErr := runEditScan(&scanBuf, scanCLIFlags{
		terms:            []string{"Callum"},
		checkPunctuation: true,
		wordCounts:       true,
		failOnMatch:      true,
	})
	if scanErr == nil || !strings.Contains(scanErr.Error(), "scan found") {
		t.Fatalf("expected fail-on-match error, got %v", scanErr)
	}
	var scanRep edittools.ScanReport
	if err := json.Unmarshal(scanBuf.Bytes(), &scanRep); err != nil {
		t.Fatalf("unmarshal scan JSON: %v\n%s", err, scanBuf.String())
	}
	if scanRep.TotalMatches != 2 || scanRep.PunctuationCount != 1 {
		t.Fatalf("unexpected scan counts: %+v", scanRep)
	}

	// 2. rename --pair Callum=Colin --pair Tasha=Katy.
	var renameBuf bytes.Buffer
	if err := runEditRename(&renameBuf, renameCLIFlags{
		pairs: []string{"Callum=Colin", "Tasha=Katy"},
	}); err != nil {
		t.Fatalf("runEditRename: %v", err)
	}
	var renameRep edittools.RenameReport
	if err := json.Unmarshal(renameBuf.Bytes(), &renameRep); err != nil {
		t.Fatalf("unmarshal rename JSON: %v", err)
	}
	if renameRep.TotalMatches != 4 || renameRep.ChaptersChanged != 2 {
		t.Fatalf("unexpected rename report: %+v", renameRep)
	}

	// 3. replace exact punctuation defect.
	var replaceBuf bytes.Buffer
	if err := runEditReplace(&replaceBuf, replaceCLIFlags{
		rules:         []string{"pier,waiting=pier, waiting"},
		expectMatches: 1,
	}); err != nil {
		t.Fatalf("runEditReplace: %v", err)
	}

	// 4. export-dir -> edit -> sync-dir round-trip.
	exportDir := filepath.Join(t.TempDir(), "exported")
	var expBuf bytes.Buffer
	if err := runEditExportDir(&expBuf, exportDir, exportDirCLIFlags{}); err != nil {
		t.Fatalf("runEditExportDir: %v", err)
	}
	ch2File := filepath.Join(exportDir, "ch02.md")
	if err := os.WriteFile(ch2File, []byte("Katy stepped off the ferry to meet Colin.\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var syncBuf bytes.Buffer
	if err := runEditSyncDir(&syncBuf, exportDir, syncDirCLIFlags{onlyChanged: true}); err != nil {
		t.Fatalf("runEditSyncDir: %v", err)
	}
	var syncRep edittools.SyncDirReport
	if err := json.Unmarshal(syncBuf.Bytes(), &syncRep); err != nil {
		t.Fatalf("unmarshal sync JSON: %v", err)
	}
	if syncRep.Updated != 1 || syncRep.Unchanged != 1 {
		t.Fatalf("unexpected sync report: %+v", syncRep)
	}

	// 5. patch-sheets via CLI flags.
	var sheetBuf bytes.Buffer
	if err := runEditPatchSheets(nil, &sheetBuf, patchSheetsCLIFlags{
		scene:   "1",
		pov:     "Colin",
		addCast: []string{"colin", "katy"},
	}); err != nil {
		t.Fatalf("runEditPatchSheets: %v", err)
	}

	// 6. dewatermark --dry-run JSON output.
	flagJSON = true
	var dwBuf bytes.Buffer
	if err := runEditDewatermark(&dwBuf, dewatermarkCLIFlags{
		seed:             12,
		ngramLen:         5,
		intensity:        0.5,
		targetCoverage:   0.85,
		preserveDialogue: true,
		dryRun:           true,
	}); err != nil {
		t.Fatalf("runEditDewatermark: %v", err)
	}
	var dwRep edittools.DewatermarkReport
	if err := json.Unmarshal(dwBuf.Bytes(), &dwRep); err != nil {
		t.Fatalf("unmarshal dewatermark JSON: %v", err)
	}
	if !dwRep.DryRun || dwRep.NGramLen != 5 {
		t.Fatalf("unexpected dewatermark report: %+v", dwRep)
	}

	// 7. triage --view all text output.
	flagJSON = false
	var triageBuf bytes.Buffer
	if err := runEditTriage(&triageBuf, triageCLIFlags{
		view:   "all",
		failOn: "none",
	}); err != nil {
		t.Fatalf("runEditTriage: %v", err)
	}
	if !strings.Contains(triageBuf.String(), "## Forensic:") ||
		!strings.Contains(triageBuf.String(), "## Audit:") ||
		!strings.Contains(triageBuf.String(), "## Stats (chapter):") {
		t.Fatalf("unexpected triage text output:\n%s", triageBuf.String())
	}
}

func TestEditToolsCLIPOSAndSceneBeats(t *testing.T) {
	origProj := flagProject
	origJSON := flagJSON
	t.Cleanup(func() {
		flagProject = origProj
		flagJSON = origJSON
	})

	proj := setupEditToolsCLIProject(t)
	ch1 := proj.Manifest.ChapterOrder[0]
	scenes, err := storage.ParseNEOHTML(
		ch1,
		1,
		`<p>The lock was broken before Callum arrived. Walking down the pier, Tasha paused.</p>`+
			`<p>"Stay back," Callum whispered softly.</p>`,
	)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := proj.SaveChapter(ch1, scenes); err != nil {
		t.Fatal(err)
	}
	flagProject = proj.Root

	// POS preset scan via CLI.
	flagJSON = true
	var posBuf bytes.Buffer
	if err := runEditScan(&posBuf, scanCLIFlags{
		posPresets: []string{"passive", "vbg-opener", "adverb-tag"},
	}); err != nil {
		t.Fatalf("runEditScan pos-preset: %v", err)
	}
	var posRep edittools.ScanReport
	if err := json.Unmarshal(posBuf.Bytes(), &posRep); err != nil {
		t.Fatalf("unmarshal pos scan JSON: %v\n%s", err, posBuf.String())
	}
	if posRep.RuleCounts["pos:passive"] != 1 ||
		posRep.RuleCounts["pos:vbg-opener"] != 1 ||
		posRep.RuleCounts["pos:adverb-tag"] != 1 {
		t.Fatalf("unexpected pos rule counts: %+v", posRep.RuleCounts)
	}

	// scene beats JSON output.
	var beatsJSONBuf bytes.Buffer
	if err := runSceneBeats(&beatsJSONBuf, "1"); err != nil {
		t.Fatalf("runSceneBeats JSON: %v", err)
	}
	var beatsOut sceneBeatsOutput
	if err := json.Unmarshal(beatsJSONBuf.Bytes(), &beatsOut); err != nil {
		t.Fatalf("unmarshal scene beats JSON: %v\n%s", err, beatsJSONBuf.String())
	}
	if beatsOut.GlobalNum != 1 || len(beatsOut.Paragraphs) != 2 {
		t.Fatalf("unexpected scene beats output: %+v", beatsOut)
	}
	if beatsOut.Paragraphs[0].Source != "heuristic" || beatsOut.Paragraphs[0].OneLiner == "" {
		t.Fatalf("expected heuristic source and oneLiner in JSON: %+v", beatsOut.Paragraphs[0])
	}

	// Single-paragraph filter + missing ONNX model graceful fallback.
	var paraJSONBuf bytes.Buffer
	if err := runSceneBeatsWithFlags(context.Background(), &paraJSONBuf, "1", sceneBeatsCLIFlags{
		paraIdx:    1,
		beatsModel: filepath.Join(t.TempDir(), "missing.onnx"),
	}); err != nil {
		t.Fatalf("runSceneBeatsWithFlags para=1 fallback: %v", err)
	}
	var paraOut sceneBeatsOutput
	if err := json.Unmarshal(paraJSONBuf.Bytes(), &paraOut); err != nil {
		t.Fatalf("unmarshal para beats JSON: %v\n%s", err, paraJSONBuf.String())
	}
	if len(paraOut.Paragraphs) != 1 || paraOut.Paragraphs[0].ParagraphIndex != 1 ||
		paraOut.Paragraphs[0].Source != "heuristic" {
		t.Fatalf("unexpected single-paragraph beats fallback output: %+v", paraOut)
	}

	// scene beats plain text output with --one-liner.
	flagJSON = false
	var beatsTextBuf bytes.Buffer
	if err := runSceneBeatsWithFlags(context.Background(), &beatsTextBuf, "1", sceneBeatsCLIFlags{
		paraIdx:  -1,
		oneLiner: true,
	}); err != nil {
		t.Fatalf("runSceneBeats text: %v", err)
	}
	if !strings.Contains(beatsTextBuf.String(), "# Beats — Scene #1") ||
		!strings.Contains(beatsTextBuf.String(), "Summary: ") ||
		!strings.Contains(beatsTextBuf.String(), "• ") {
		t.Fatalf("unexpected scene beats text output:\n%s", beatsTextBuf.String())
	}
}
