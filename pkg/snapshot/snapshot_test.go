package snapshot_test

import (
	"archive/zip"
	"path/filepath"
	"testing"

	"github.com/darkliquid/novel-mcp/pkg/core"
	"github.com/darkliquid/novel-mcp/pkg/snapshot"
	"github.com/darkliquid/novel-mcp/pkg/storage"
)

func TestSnapshotVersionDarlingAndZipBackup(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "snap-novel")
	proj, err := storage.InitProject(dir, "Snap Test", "Tester", core.ProseFormatNEOHTML)
	if err != nil {
		t.Fatal(err)
	}
	chID := proj.Manifest.ChapterOrder[0]
	if _, err := proj.SaveChapter(chID, []core.Scene{{
		ID:          chID + "#s1",
		ChapterID:   chID,
		ChapterNum:  1,
		SceneInChap: 1,
		Paragraphs:  []core.Paragraph{{Index: 0, HTML: "<p>Original line.</p>", PlainText: "Original line."}},
	}}); err != nil {
		t.Fatal(err)
	}

	info, err := snapshot.CreateSnapshot(proj, "m")
	if err != nil {
		t.Fatalf("CreateSnapshot failed: %v", err)
	}
	if info.TotalWords != 2 {
		t.Fatalf("expected 2 words, got %d", info.TotalWords)
	}

	verPath, err := snapshot.SaveChapterVersion(proj, chID, "before edit")
	if err != nil || verPath == "" {
		t.Fatalf("SaveChapterVersion failed: %v", err)
	}
	latest, err := snapshot.LatestChapterVersion(proj, chID)
	if err != nil || latest != "<p>Original line.</p>" {
		t.Fatalf("LatestChapterVersion mismatch: %q, err=%v", latest, err)
	}

	// Overwrite chapter then restore from snapshot.
	if _, err := proj.SaveChapter(chID, []core.Scene{{
		ID:          chID + "#s1",
		ChapterID:   chID,
		ChapterNum:  1,
		SceneInChap: 1,
		Paragraphs:  []core.Paragraph{{Index: 0, HTML: "<p>Changed line.</p>", PlainText: "Changed line."}},
	}}); err != nil {
		t.Fatal(err)
	}
	if err := snapshot.RestoreSnapshot(proj, info.Name); err != nil {
		t.Fatalf("RestoreSnapshot failed: %v", err)
	}
	ch, err := proj.LoadChapter(chID, 1)
	if err != nil || ch.RawContent != "<p>Original line.</p>" {
		t.Fatalf("restored chapter mismatch: %q, err=%v", ch.RawContent, err)
	}

	if err := snapshot.RecordDarling(proj, chID, "Chapter 1", "<p>Cut gem.</p>", "Cut gem."); err != nil {
		t.Fatalf("RecordDarling failed: %v", err)
	}

	zipPath := filepath.Join(dir, "Backups", "backup.zip")
	count, err := snapshot.ExportBackupZip(proj, zipPath)
	if err != nil || count == 0 {
		t.Fatalf("ExportBackupZip failed: count=%d err=%v", count, err)
	}
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		t.Fatal(err)
	}
	defer zr.Close()
	if len(zr.File) != count {
		t.Fatalf("zip file count %d != %d", len(zr.File), count)
	}
}
