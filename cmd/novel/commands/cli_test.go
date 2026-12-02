package commands_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/darkliquid/novel/pkg/comments"
	"github.com/darkliquid/novel/pkg/core"
	"github.com/darkliquid/novel/pkg/interop"
	"github.com/darkliquid/novel/pkg/lint/forensic"
	"github.com/darkliquid/novel/pkg/skills"
	"github.com/darkliquid/novel/pkg/stats"
	"github.com/darkliquid/novel/pkg/storage"
)

func TestCLIProjectFixtureCreation(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "cli-novel")
	proj, err := storage.InitProject(dir, "CLI Smoke", "Author", core.ProseFormatNEOHTML)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(proj.Root, "book.json")); err != nil {
		t.Fatalf("expected book.json: %v", err)
	}

	allSkills, err := skills.List()
	if err != nil || len(allSkills) == 0 {
		t.Fatalf("expected embedded skills list, got len=%d err=%v", len(allSkills), err)
	}
	rep, err := stats.ComputeGranularStats(proj, "three-act")
	if err != nil || rep.Framework != "three-act" {
		t.Fatalf("expected granular stats on empty fixture: %+v err=%v", rep, err)
	}
}

func TestExportEPUBAndSiblingSDRSync(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	proj, err := storage.InitProject(filepath.Join(dir, "book"), "Harbor Lights", "Clara", core.ProseFormatNEOHTML)
	if err != nil {
		t.Fatal(err)
	}
	chID := proj.Manifest.ChapterOrder[0]
	if _, err := proj.SaveChapter(chID, []core.Scene{{
		ID: chID + "#s1",
		Paragraphs: []core.Paragraph{{
			HTML:      `<p>Rain hissed on the lantern glass.</p>`,
			PlainText: `Rain hissed on the lantern glass.`,
		}},
	}}); err != nil {
		t.Fatal(err)
	}
	epubPath := filepath.Join(dir, "harbor.epub")
	if _, err := interop.ExportEPUB(proj, epubPath, interop.EPUBExportOptions{}); err != nil {
		t.Fatal(err)
	}
	sdrDir := filepath.Join(dir, "harbor.sdr")
	if err := os.MkdirAll(sdrDir, 0o750); err != nil {
		t.Fatal(err)
	}
	luaData := `return { ["annotations"] = { [1] = { ["color"] = "blue", ["text"] = "lantern glass", ["note"] = "what kind of lantern?", ["datetime"] = "2026-11-30 12:00:00" } } }`
	if err := os.WriteFile(filepath.Join(sdrDir, "metadata.epub.lua"), []byte(luaData), 0o600); err != nil {
		t.Fatal(err)
	}

	// Pointing directly at harbor.epub discovers harbor.sdr/metadata.epub.lua.
	res, err := comments.SyncReaderAnnotations(proj, epubPath, comments.ReaderSyncOptions{})
	if err != nil {
		t.Fatalf("SyncReaderAnnotations from epub path failed: %v", err)
	}
	if res.Created != 1 || res.Unmatched != 0 {
		t.Fatalf("unexpected sync result: %+v", res)
	}
}

func TestForensicLintProjectAndFailOnGate(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "forensic-cli")
	proj, err := storage.InitProject(dir, "Forensic Smoke", "Author", core.ProseFormatNEOHTML)
	if err != nil {
		t.Fatal(err)
	}
	chID := proj.Manifest.ChapterOrder[0]
	if _, err := proj.SaveChapter(chID, []core.Scene{{
		ID: chID + "#s1",
		Paragraphs: []core.Paragraph{
			{
				HTML:      `<p>No warning, no mercy—just silence. Not a single lamp burned—only shadows remained—still and sharp.</p>`,
				PlainText: `No warning, no mercy—just silence. Not a single lamp burned—only shadows remained—still and sharp.`,
			},
		},
	}}); err != nil {
		t.Fatal(err)
	}

	rep, err := forensic.AnalyzeProject(proj, forensic.Options{IncludeDossiers: true})
	if err != nil {
		t.Fatalf("AnalyzeProject: %v", err)
	}
	if rep.Verdict != forensic.VerdictFail {
		t.Fatalf("expected failing verdict on high-tell sample, got %q", rep.Verdict)
	}
	if !forensic.ShouldFailExit(rep.Verdict, forensic.FailOnFail) {
		t.Fatal("expected ShouldFailExit(fail, fail) to be true")
	}
	if forensic.ShouldFailExit(rep.Verdict, forensic.FailOnNone) {
		t.Fatal("expected ShouldFailExit(fail, none) to be false")
	}
	out := forensic.FormatText(rep)
	if !strings.Contains(out, "negative_parallelism") || !strings.Contains(out, "Verdict: FAIL") {
		t.Fatalf("unexpected FormatText output:\n%s", out)
	}
}
