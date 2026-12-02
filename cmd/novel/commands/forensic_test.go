package commands

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/darkliquid/novel/pkg/core"
	"github.com/darkliquid/novel/pkg/lint/forensic"
	"github.com/darkliquid/novel/pkg/storage"
)

func resetForensicCLIFlags(t *testing.T) {
	t.Helper()
	origProject := flagProject
	origJSON := flagJSON
	origLang := forensicLang
	origRules := forensicRulesPath
	origFailOn := forensicFailOn
	origFilter := forensicRuleFilter
	origNoDossiers := forensicNoDossiers
	origMaxHotspots := forensicMaxHotspots
	origDump := forensicDumpRules

	t.Cleanup(func() {
		flagProject = origProject
		flagJSON = origJSON
		forensicLang = origLang
		forensicRulesPath = origRules
		forensicFailOn = origFailOn
		forensicRuleFilter = origFilter
		forensicNoDossiers = origNoDossiers
		forensicMaxHotspots = origMaxHotspots
		forensicDumpRules = origDump
	})

	flagJSON = false
	forensicLang = ""
	forensicRulesPath = ""
	forensicFailOn = "none"
	forensicRuleFilter = nil
	forensicNoDossiers = false
	forensicMaxHotspots = defaultForensicHotspots
	forensicDumpRules = false
}

func TestLintForensicCLIDumpJSONRuleFilterAndFailOn(t *testing.T) {
	resetForensicCLIFlags(t)

	// 1. --dump-rules works even outside any novel project.
	flagProject = t.TempDir()
	forensicDumpRules = true
	var dumpBuf bytes.Buffer
	if err := runLintForensic(&dumpBuf); err != nil {
		t.Fatalf("runLintForensic(--dump-rules): %v", err)
	}
	if !strings.Contains(dumpBuf.String(), "participial_tails") ||
		!strings.Contains(dumpBuf.String(), "stemmer: english") {
		t.Fatalf("unexpected dumped rules:\n%s", dumpBuf.String())
	}

	// 2. JSON + --no-dossiers + --rule filter + --fail-on fail against a failing project.
	dir := filepath.Join(t.TempDir(), "forensic-cli-gate")
	proj, err := storage.InitProject(dir, "Gate Book", "Author", core.ProseFormatNEOHTML)
	if err != nil {
		t.Fatal(err)
	}
	chID := proj.Manifest.ChapterOrder[0]
	if _, err := proj.SaveChapter(chID, []core.Scene{{
		ID: chID + "#s1",
		Paragraphs: []core.Paragraph{{
			HTML:      `<p>No warning, no mercy—just silence. Not a single lamp burned.</p>`,
			PlainText: `No warning, no mercy—just silence. Not a single lamp burned.`,
		}},
	}}); err != nil {
		t.Fatal(err)
	}

	forensicDumpRules = false
	flagProject = proj.Root
	flagJSON = true
	forensicNoDossiers = true
	forensicRuleFilter = []string{"negative_parallelism"}
	forensicFailOn = "fail"

	var jsonBuf bytes.Buffer
	runErr := runLintForensic(&jsonBuf)
	if runErr == nil || !strings.Contains(runErr.Error(), "forensic gate fail") {
		t.Fatalf("expected forensic gate fail error, got %v", runErr)
	}

	var parsed forensic.Report
	if uErr := json.Unmarshal(jsonBuf.Bytes(), &parsed); uErr != nil {
		t.Fatalf("invalid JSON output: %v\n%s", uErr, jsonBuf.String())
	}
	if len(parsed.Metrics) != 1 || parsed.Metrics[0].ID != "negative_parallelism" || parsed.Dossiers != nil {
		t.Fatalf("unexpected filtered JSON report: metrics=%d dossiers=%v", len(parsed.Metrics), parsed.Dossiers)
	}
}
