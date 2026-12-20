package snapshot_test

import (
	"archive/zip"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/darkliquid/novel/pkg/core"
	"github.com/darkliquid/novel/pkg/snapshot"
	"github.com/darkliquid/novel/pkg/storage"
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

func TestSnapshotPreservesMatterAndChapterEpigraphs(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "snap-paratext")
	proj, err := storage.InitProject(dir, "Paratext Snap", "Tester", core.ProseFormatNEOHTML)
	if err != nil {
		t.Fatalf("InitProject failed: %v", err)
	}

	chID := proj.Manifest.ChapterOrder[0]
	if _, err := proj.SaveChapter(chID, []core.Scene{{
		ID:          chID + "#s1",
		ChapterID:   chID,
		ChapterNum:  1,
		SceneInChap: 1,
		Paragraphs: []core.Paragraph{{
			Index:     0,
			HTML:      "<p>Alpha beta gamma.</p>",
			PlainText: "Alpha beta gamma.",
		}},
	}}); err != nil {
		t.Fatalf("SaveChapter failed: %v", err)
	}

	fwd, err := proj.CreateMatter(core.MatterFront, core.MatterEntry{
		Kind:        core.MatterForeword,
		Title:       "Original Foreword",
		Attribution: "Dr. Smith",
	}, "Original foreword prose with many extra words.", true)
	if err != nil {
		t.Fatalf("CreateMatter foreword failed: %v", err)
	}

	if err := proj.SetChapterEpigraph(chID, core.ChapterEpigraph{
		Text:        "Original epigraph quote.",
		Attribution: "Ancient Source",
	}); err != nil {
		t.Fatalf("SetChapterEpigraph failed: %v", err)
	}

	info, err := snapshot.CreateSnapshot(proj, "m")
	if err != nil {
		t.Fatalf("CreateSnapshot failed: %v", err)
	}
	if info.TotalWords != 3 {
		t.Fatalf("snapshot TotalWords = %d, want 3 (paratext excluded)", info.TotalWords)
	}
	if info.ChapterCount != 1 {
		t.Fatalf("snapshot ChapterCount = %d, want 1", info.ChapterCount)
	}

	// Mutate foreword prose, add an extra back-matter entry, and mutate chapter epigraph.
	if _, err := proj.SaveMatter(fwd.ID, "Mutated foreword prose.", true); err != nil {
		t.Fatalf("SaveMatter mutation failed: %v", err)
	}
	extraAck, err := proj.CreateMatter(core.MatterBack, core.MatterEntry{
		Kind: core.MatterAcknowledgments,
	}, "Post-snapshot acknowledgments.", true)
	if err != nil {
		t.Fatalf("CreateMatter extra ack failed: %v", err)
	}
	extraAckPath := proj.MatterPath(extraAck.ID)
	if err := proj.SetChapterEpigraph(chID, core.ChapterEpigraph{
		Text:        "Mutated epigraph quote.",
		Attribution: "Changed Source",
	}); err != nil {
		t.Fatalf("SetChapterEpigraph mutation failed: %v", err)
	}

	// Restore snapshot and verify original paratext is restored and extra post-snapshot entry is removed.
	if err := snapshot.RestoreSnapshot(proj, info.Name); err != nil {
		t.Fatalf("RestoreSnapshot failed: %v", err)
	}

	restoredFwd, err := proj.LoadMatter(fwd.ID)
	if err != nil {
		t.Fatalf("LoadMatter restored foreword failed: %v", err)
	}
	if !strings.Contains(restoredFwd.PlainText, "Original foreword prose") {
		t.Fatalf("restored foreword text = %q, want original prose", restoredFwd.PlainText)
	}
	if len(proj.ListMatter(core.MatterBack)) != 0 {
		t.Fatalf("expected 0 back-matter entries after restore, got %+v", proj.ListMatter(core.MatterBack))
	}
	if _, err := os.Stat(extraAckPath); !os.IsNotExist(err) {
		t.Fatalf("expected post-snapshot matter file %q to be removed, stat err=%v", extraAckPath, err)
	}

	restoredCh, err := proj.LoadChapter(chID, 1)
	if err != nil {
		t.Fatalf("LoadChapter failed: %v", err)
	}
	if restoredCh.Epigraph == nil ||
		restoredCh.Epigraph.Text != "Original epigraph quote." ||
		restoredCh.Epigraph.Attribution != "Ancient Source" {
		t.Fatalf("restored chapter epigraph mismatch: %+v", restoredCh.Epigraph)
	}

	// Verify restoring a legacy snapshot (without paratext fields) still works cleanly.
	legacyName := "20250101T000000Z-m-1-2-leg1"
	legacyDir := filepath.Join(dir, "snapshots", legacyName)
	if err := os.MkdirAll(legacyDir, 0o750); err != nil {
		t.Fatalf("mkdir legacy snapshot failed: %v", err)
	}
	if err := os.WriteFile(filepath.Join(legacyDir, chID+".html"), []byte("<p>Legacy words.</p>"), 0o640); err != nil {
		t.Fatalf("write legacy chapter failed: %v", err)
	}
	legacyManifest := map[string]any{
		"v":             1,
		"at":            "2025-01-01T00:00:00Z",
		"kind":          "m",
		"title":         "Paratext Snap",
		"chapterOrder":  []string{chID},
		"chapterTitles": map[string]string{chID: "Chapter 1"},
		"chapterKinds":  map[string]string{},
		"hashes":        map[string]string{},
		"words":         map[string]int{chID: 2},
		"changed":       []string{chID},
		"total":         2,
	}
	rawLegacy, err := json.Marshal(legacyManifest)
	if err != nil {
		t.Fatalf("marshal legacy manifest failed: %v", err)
	}
	if err := os.WriteFile(filepath.Join(legacyDir, "snapshot.json"), rawLegacy, 0o640); err != nil {
		t.Fatalf("write legacy snapshot.json failed: %v", err)
	}

	if err := snapshot.RestoreSnapshot(proj, legacyName); err != nil {
		t.Fatalf("RestoreSnapshot(legacy) failed: %v", err)
	}
	legacyCh, err := proj.LoadChapter(chID, 1)
	if err != nil {
		t.Fatalf("LoadChapter after legacy restore failed: %v", err)
	}
	if legacyCh.RawContent != "<p>Legacy words.</p>" {
		t.Fatalf("expected legacy chapter content, got %q", legacyCh.RawContent)
	}
	// Existing paratext remains untouched by legacy snapshot without paratext tracking.
	if _, err := proj.LoadMatter(fwd.ID); err != nil {
		t.Fatalf("expected existing foreword to remain intact after legacy restore: %v", err)
	}
}

func TestSnapshotZeroParatextMarkdownAndUpfrontValidation(t *testing.T) {
	t.Parallel()

	t.Run("zero-paratext-restore-clears-added-matter-and-epigraphs", func(t *testing.T) {
		t.Parallel()
		dir := filepath.Join(t.TempDir(), "snap-zero-paratext")
		proj, err := storage.InitProject(dir, "Zero Paratext", "Tester", core.ProseFormatNEOHTML)
		if err != nil {
			t.Fatalf("InitProject failed: %v", err)
		}
		chID := proj.Manifest.ChapterOrder[0]
		if _, err := proj.SaveChapter(chID, []core.Scene{{
			ID:          chID + "#s1",
			ChapterID:   chID,
			ChapterNum:  1,
			SceneInChap: 1,
			Paragraphs: []core.Paragraph{{
				Index:     0,
				HTML:      "<p>Clean chapter start.</p>",
				PlainText: "Clean chapter start.",
			}},
		}}); err != nil {
			t.Fatalf("SaveChapter failed: %v", err)
		}

		// Snapshot with zero front/back matter and zero epigraphs (HasParatext: true).
		emptySnap, err := snapshot.CreateSnapshot(proj, "m")
		if err != nil {
			t.Fatalf("CreateSnapshot failed: %v", err)
		}

		// Add matter files and an epigraph after the snapshot.
		ded, err := proj.CreateMatter(core.MatterFront, core.MatterEntry{
			Kind: core.MatterDedication,
		}, "Added later.", true)
		if err != nil {
			t.Fatalf("CreateMatter dedication failed: %v", err)
		}
		ack, err := proj.CreateMatter(core.MatterBack, core.MatterEntry{
			Kind: core.MatterAcknowledgments,
		}, "Added later in back.", true)
		if err != nil {
			t.Fatalf("CreateMatter ack failed: %v", err)
		}
		dedPath := proj.MatterPath(ded.ID)
		ackPath := proj.MatterPath(ack.ID)
		if err := proj.SetChapterEpigraph(chID, core.ChapterEpigraph{
			Text:        "Added later epigraph.",
			Attribution: "Later Source",
		}); err != nil {
			t.Fatalf("SetChapterEpigraph failed: %v", err)
		}

		// Restore zero-paratext snapshot and confirm everything added later is cleared.
		if err := snapshot.RestoreSnapshot(proj, emptySnap.Name); err != nil {
			t.Fatalf("RestoreSnapshot failed: %v", err)
		}
		if len(proj.ListMatter("")) != 0 {
			t.Fatalf("expected 0 matter entries after zero-paratext restore, got %+v", proj.ListMatter(""))
		}
		for _, p := range []string{dedPath, ackPath} {
			if _, err := os.Stat(p); !os.IsNotExist(err) {
				t.Fatalf("expected added matter file %q to be deleted, stat err=%v", p, err)
			}
		}
		ch, err := proj.LoadChapter(chID, 1)
		if err != nil {
			t.Fatalf("LoadChapter failed: %v", err)
		}
		if ch.Epigraph != nil {
			t.Fatalf("expected nil chapter epigraph after zero-paratext restore, got %+v", ch.Epigraph)
		}
	})

	t.Run("markdown-matter-snapshot-round-trip", func(t *testing.T) {
		t.Parallel()
		dir := filepath.Join(t.TempDir(), "snap-md-paratext")
		proj, err := storage.InitProject(dir, "MD Snap", "Tester", core.ProseFormatMarkdown)
		if err != nil {
			t.Fatalf("InitProject failed: %v", err)
		}
		chID := proj.Manifest.ChapterOrder[0]
		if _, err := proj.SaveChapter(chID, []core.Scene{{
			ID:          chID + "#s1",
			ChapterID:   chID,
			ChapterNum:  1,
			SceneInChap: 1,
			Paragraphs: []core.Paragraph{{
				Index:     0,
				HTML:      "<p>One two.</p>",
				PlainText: "One two.",
			}},
		}}); err != nil {
			t.Fatalf("SaveChapter failed: %v", err)
		}

		preface, err := proj.CreateMatter(core.MatterFront, core.MatterEntry{
			Kind: core.MatterPreface,
		}, "Markdown *preface* content.", true)
		if err != nil {
			t.Fatalf("CreateMatter preface failed: %v", err)
		}
		if !strings.HasSuffix(proj.MatterPath(preface.ID), ".md") {
			t.Fatalf("expected .md matter file, got %q", proj.MatterPath(preface.ID))
		}
		if err := proj.SetChapterEpigraph(chID, core.ChapterEpigraph{
			Text: "Markdown epigraph.",
		}); err != nil {
			t.Fatalf("SetChapterEpigraph failed: %v", err)
		}

		info, err := snapshot.CreateSnapshot(proj, "m")
		if err != nil {
			t.Fatalf("CreateSnapshot failed: %v", err)
		}
		if info.TotalWords != 2 {
			t.Fatalf("TotalWords = %d, want 2", info.TotalWords)
		}

		if _, err := proj.SaveMatter(preface.ID, "Changed markdown preface.", true); err != nil {
			t.Fatalf("SaveMatter mutation failed: %v", err)
		}
		extra, err := proj.CreateMatter(core.MatterBack, core.MatterEntry{
			Kind: core.MatterAfterword,
		}, "Extra back md.", true)
		if err != nil {
			t.Fatalf("CreateMatter extra failed: %v", err)
		}
		extraPath := proj.MatterPath(extra.ID)
		if err := proj.SetChapterEpigraph(chID, core.ChapterEpigraph{}); err != nil {
			t.Fatalf("clearing epigraph failed: %v", err)
		}

		if err := snapshot.RestoreSnapshot(proj, info.Name); err != nil {
			t.Fatalf("RestoreSnapshot failed: %v", err)
		}
		restored, err := proj.LoadMatter(preface.ID)
		if err != nil {
			t.Fatalf("LoadMatter preface failed: %v", err)
		}
		if !strings.Contains(restored.RawContent, "Markdown *preface* content.") {
			t.Fatalf("restored markdown preface = %q, want original markdown", restored.RawContent)
		}
		if _, err := os.Stat(extraPath); !os.IsNotExist(err) {
			t.Fatalf("expected extra markdown matter file %q to be deleted, stat err=%v", extraPath, err)
		}
		ch, err := proj.LoadChapter(chID, 1)
		if err != nil {
			t.Fatalf("LoadChapter failed: %v", err)
		}
		if ch.Epigraph == nil || ch.Epigraph.Text != "Markdown epigraph." {
			t.Fatalf("restored epigraph mismatch: %+v", ch.Epigraph)
		}
	})

	t.Run("upfront-validation-aborts-before-chapter-write", func(t *testing.T) {
		t.Parallel()
		dir := filepath.Join(t.TempDir(), "snap-invalid-matter")
		proj, err := storage.InitProject(dir, "Safe Snap", "Tester", core.ProseFormatNEOHTML)
		if err != nil {
			t.Fatalf("InitProject failed: %v", err)
		}
		chID := proj.Manifest.ChapterOrder[0]
		if _, err := proj.SaveChapter(chID, []core.Scene{{
			ID:          chID + "#s1",
			ChapterID:   chID,
			ChapterNum:  1,
			SceneInChap: 1,
			Paragraphs: []core.Paragraph{{
				Index:     0,
				HTML:      "<p>Untouched chapter.</p>",
				PlainText: "Untouched chapter.",
			}},
		}}); err != nil {
			t.Fatalf("SaveChapter failed: %v", err)
		}

		badName := "20260101T000000Z-m-1-2-bad1"
		badDir := filepath.Join(dir, "snapshots", badName)
		if err := os.MkdirAll(badDir, 0o750); err != nil {
			t.Fatalf("mkdir bad snapshot failed: %v", err)
		}
		badChPath := filepath.Join(badDir, chID+".html")
		if err := os.WriteFile(badChPath, []byte("<p>Should not write.</p>"), 0o640); err != nil {
			t.Fatalf("write bad snapshot chapter failed: %v", err)
		}
		badManifest := snapshot.NEOSnapshotManifest{
			Version:      1,
			At:           "2026-01-01T00:00:00Z",
			Kind:         "m",
			Title:        "Safe Snap",
			ChapterOrder: []string{chID},
			Total:        3,
			HasParatext:  true,
			FrontMatter: []core.MatterEntry{{
				ID:   "../escape",
				Kind: core.MatterCustom,
			}},
		}
		rawBad, err := json.Marshal(badManifest)
		if err != nil {
			t.Fatalf("marshal bad manifest failed: %v", err)
		}
		if err := os.WriteFile(filepath.Join(badDir, "snapshot.json"), rawBad, 0o640); err != nil {
			t.Fatalf("write bad snapshot.json failed: %v", err)
		}

		if err := snapshot.RestoreSnapshot(proj, badName); err == nil {
			t.Fatalf("expected RestoreSnapshot to fail on traversal matter ID")
		}
		ch, err := proj.LoadChapter(chID, 1)
		if err != nil {
			t.Fatalf("LoadChapter after failed restore failed: %v", err)
		}
		if ch.RawContent != "<p>Untouched chapter.</p>" {
			t.Fatalf("chapter was overwritten despite invalid matter ID: %q", ch.RawContent)
		}
	})
}
