package commands

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/darkliquid/novel/pkg/bible"
	"github.com/darkliquid/novel/pkg/core"
	"github.com/darkliquid/novel/pkg/linker"
	"github.com/darkliquid/novel/pkg/storage"
)

func TestRunProjectCleanDryRunAndApply(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "dirty-novel")
	proj, err := storage.InitProject(dir, "Clean CLI Test", "Alice", core.ProseFormatNEOHTML)
	if err != nil {
		t.Fatal(err)
	}
	chID := proj.Manifest.ChapterOrder[0]
	chPath := proj.ChapterPath(chID)

	// Simulate an external editor writing raw invisible chars & narrow no-break spaces directly to disk.
	dirtyHTML := "<p>El\u0435na\u200B stepped\u202Fonto the self\u2011built pier — \u2764\uFE0F.</p>"
	if err := os.WriteFile(chPath, []byte(dirtyHTML), 0o600); err != nil {
		t.Fatal(err)
	}

	// Audit should surface the text_anomaly before cleaning.
	g, err := bible.LoadGraph(proj)
	if err != nil {
		t.Fatal(err)
	}
	chs, err := proj.LoadAllChapters()
	if err != nil {
		t.Fatal(err)
	}
	issues := linker.AuditManuscriptHygiene(g, chs, 3)
	foundAnomaly := false
	for _, iss := range issues {
		if iss.Kind == "text_anomaly" {
			foundAnomaly = true
			break
		}
	}
	if !foundAnomaly {
		t.Fatalf("expected AuditManuscriptHygiene to flag text_anomaly, got %+v", issues)
	}

	// Dry-run reports anomalies without changing the file.
	dryRep, err := runProjectClean(proj, true)
	if err != nil {
		t.Fatal(err)
	}
	if dryRep.ChaptersCleaned != 1 || dryRep.Anomalies.Total == 0 || dryRep.PreCleanSnap != "" {
		t.Fatalf("unexpected dry-run clean report: %+v", dryRep)
	}
	rawAfterDry, _ := os.ReadFile(chPath)
	if string(rawAfterDry) != dirtyHTML {
		t.Fatalf("dry-run should not modify file on disk")
	}

	// Apply mode creates a pre-clean snapshot and sanitizes the file on disk.
	applyRep, err := runProjectClean(proj, false)
	if err != nil {
		t.Fatal(err)
	}
	if applyRep.ChaptersCleaned != 1 || applyRep.PreCleanSnap == "" {
		t.Fatalf("unexpected apply clean report: %+v", applyRep)
	}
	rawAfterApply, err := os.ReadFile(chPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(rawAfterApply), "Elena stepped onto the self-built pier — \u2764\uFE0F.") {
		t.Fatalf("expected sanitized chapter on disk, got %q", string(rawAfterApply))
	}

	// Re-running clean should find 0 anomalies.
	recheckRep, err := runProjectClean(proj, true)
	if err != nil {
		t.Fatal(err)
	}
	if recheckRep.Anomalies.Total != 0 {
		t.Fatalf("expected 0 anomalies after clean, got %+v", recheckRep)
	}
}
