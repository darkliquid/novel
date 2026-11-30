package comments_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/darkliquid/novel/pkg/comments"
	"github.com/darkliquid/novel/pkg/core"
	"github.com/darkliquid/novel/pkg/storage"
)

func setupReaderSyncProject(t *testing.T) *storage.Project {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "novel")
	proj, err := storage.InitProject(dir, "Clockwork Harbor", "Clara Vance", core.ProseFormatNEOHTML)
	if err != nil {
		t.Fatal(err)
	}
	ch1ID := proj.Manifest.ChapterOrder[0]
	if _, err := proj.SaveChapter(ch1ID, []core.Scene{
		{
			ID: ch1ID + "#s1",
			Paragraphs: []core.Paragraph{
				{
					HTML:      `<p>Clara waited beside the iron pier as the fog rolled across the water.</p>`,
					PlainText: `Clara waited beside the iron pier as the fog rolled across the water.`,
				},
				{
					HTML:      `<p>"We leave at dusk," Marcus said, adjusting his brass compass.</p>`,
					PlainText: `"We leave at dusk," Marcus said, adjusting his brass compass.`,
				},
			},
		},
	}); err != nil {
		t.Fatal(err)
	}
	ch2ID, err := proj.CreateChapter("Two: The Signal Bell", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := proj.SaveChapter(ch2ID, []core.Scene{
		{
			ID: ch2ID + "#s1",
			Paragraphs: []core.Paragraph{
				{
					HTML:      `<p>The harbor bell tolled three times before the gate unlocked.</p>`,
					PlainText: `The harbor bell tolled three times before the gate unlocked.`,
				},
			},
		},
	}); err != nil {
		t.Fatal(err)
	}
	reloaded, err := storage.OpenProject(dir)
	if err != nil {
		t.Fatal(err)
	}
	return reloaded
}

func TestSyncKOReaderLuaSidecarAndIdempotency(t *testing.T) {
	t.Parallel()
	proj := setupReaderSyncProject(t)

	sdrDir := filepath.Join(t.TempDir(), "Clockwork Harbor.sdr")
	if err := os.MkdirAll(sdrDir, 0o750); err != nil {
		t.Fatal(err)
	}
	luaMeta := `-- we can read Lua syntax here!
return {
    ["annotations"] = {
        [1] = {
            ["chapter"] = "Chapter 1",
            ["color"] = "orange",
            ["datetime"] = "2026-11-30 10:00:00",
            ["drawer"] = "lighten",
            ["note"] = "drags right before the fog",
            ["pageno"] = 1,
            ["pos0"] = "/body/DocFragment[1]/body/p[1]/text().0",
            ["text"] = "beside the iron pier as the fog rolled",
        },
        [2] = {
            ["chapter"] = "Chapter 1",
            ["color"] = "yellow",
            ["datetime"] = "2026-11-30 10:02:00",
            ["drawer"] = "lighten",
            ["note"] = "clunky: doesn't sound like Marcus",
            ["pageno"] = 2,
            ["pos0"] = "/body/DocFragment[1]/body/p[2]/text().0",
            ["text"] = "adjusting his brass compass",
        },
        [3] = {
            ["chapter"] = "Two: The Signal Bell",
            ["color"] = "yellow",
            ["datetime"] = "2026-11-30 10:05:00",
            ["drawer"] = "strikethrough",
            ["note"] = "cut 'three times'",
            ["pageno"] = 4,
            ["pos0"] = "/body/DocFragment[2]/body/p[1]/text().0",
            ["text"] = "tolled three times before the gate unlocked",
        },
        [4] = {
            ["chapter"] = "Two: The Signal Bell",
            ["datetime"] = "2026-11-30 10:06:00",
            ["pageno"] = 5,
            -- bare page bookmark with no text or note should be ignored
        },
    },
}
`
	metaPath := filepath.Join(sdrDir, "metadata.epub.lua")
	if err := os.WriteFile(metaPath, []byte(luaMeta), 0o600); err != nil {
		t.Fatal(err)
	}

	// Pass the .sdr directory directly to test auto-discovery.
	res, err := comments.SyncReaderAnnotations(proj, sdrDir, comments.ReaderSyncOptions{})
	if err != nil {
		t.Fatalf("SyncReaderAnnotations failed: %v", err)
	}
	if res.Total != 3 || res.Created != 3 || res.Unmatched != 0 {
		t.Fatalf("unexpected sync summary: %+v", res)
	}

	tags, counts, err := comments.ListReviewTags(proj, "", "", "", false)
	if err != nil {
		t.Fatal(err)
	}
	if len(tags) != 2 || counts["SLOW"] != 1 || counts["CLUNKY"] != 1 {
		t.Fatalf("expected 1 SLOW and 1 CLUNKY review tag, got tags=%+v counts=%+v", tags, counts)
	}

	allCmts, err := comments.LoadComments(proj)
	if err != nil {
		t.Fatal(err)
	}
	// Annotation 1 -> SLOW tag + note comment; Annotation 2 -> CLUNKY tag + note comment; Annotation 3 -> line_edit comment.
	if len(allCmts) != 5 {
		t.Fatalf("expected 5 stored comments (2 tags + 3 margin comments), got %d: %+v", len(allCmts), allCmts)
	}
	foundLineEdit := false
	for _, c := range allCmts {
		if c.Kind == "line_edit" && strings.Contains(c.Body, "cut 'three times'") {
			foundLineEdit = true
		}
	}
	if !foundLineEdit {
		t.Fatalf("expected strikethrough drawer to map to line_edit comment: %+v", allCmts)
	}

	// Re-running without edits should skip everything idempotently.
	res2, err := comments.SyncReaderAnnotations(proj, metaPath, comments.ReaderSyncOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if res2.Created != 0 || res2.Updated != 0 || res2.Skipped != 3 {
		t.Fatalf("expected idempotent skip on second sync, got %+v", res2)
	}

	// Edit note #3 in Lua, resolve one comment locally, and verify update vs skip-resolved.
	for _, c := range allCmts {
		if c.Kind == "line_edit" {
			// Update note #3 in Lua and test updating an open comment.
			updatedLua := strings.Replace(luaMeta, "cut 'three times'", "cut 'three times' for punch", 1)
			if err := os.WriteFile(metaPath, []byte(updatedLua), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		if c.Kind == core.KindReviewTag && c.Tag == core.ReviewTagSlow {
			if _, err := comments.ResolveComment(proj, c.ID, core.CommentResolved); err != nil {
				t.Fatal(err)
			}
		}
	}
	res3, err := comments.SyncReaderAnnotations(proj, metaPath, comments.ReaderSyncOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if res3.Updated != 1 || res3.Skipped != 2 {
		t.Fatalf("expected 1 updated and 2 skipped (1 resolved + 1 unchanged), got %+v", res3)
	}
}

func TestSyncKOReaderJSONCustomConfigAndSmartQuotes(t *testing.T) {
	t.Parallel()
	proj := setupReaderSyncProject(t)

	// Custom project config: map purple -> CONFUSING, prefix "check:" -> continuity, ignore bare highlights.
	if _, err := storage.UpdateConfigFile(storage.ProjectConfigPath(proj.Root), func(cfg *core.LocalConfig) {
		cfg.ReviewSync = core.ReviewSyncConfig{
			Author:      "eInk Reader",
			HighlightAs: "ignore",
			ColorMap: map[string]core.ReaderRule{
				"purple": {Tag: core.ReviewTagConfusing},
			},
			PrefixMap: map[string]core.ReaderRule{
				"check:": {Kind: "continuity"},
			},
		}
	}); err != nil {
		t.Fatal(err)
	}
	proj, err := storage.OpenProject(proj.Root)
	if err != nil {
		t.Fatal(err)
	}

	jsonPath := filepath.Join(t.TempDir(), "koreader-export.json")
	payload := `{
  "documents": [
    {
      "title": "Other Book",
      "entries": [
        { "chapter": "Intro", "text": "Should be ignored because book title differs", "note": "ignore me", "time": 1700000000 }
      ]
    },
    {
      "title": "Clockwork Harbor",
      "entries": [
        {
          "chapter": "Chapter 1",
          "text": "\u201cWe leave at dusk,\u201d Marcus said",
          "note": "check: didn't Marcus lose his compass earlier?",
          "color": "yellow",
          "time": 1710000001
        },
        {
          "chapter": "Two: The Signal Bell",
          "text": "harbor bell tolled three times",
          "note": "",
          "color": "purple",
          "time": 1710000002
        },
        {
          "chapter": "Two: The Signal Bell",
          "text": "before the gate unlocked",
          "note": "",
          "color": "yellow",
          "time": 1710000003
        },
        {
          "chapter": "Unknown Chapter",
          "text": "Nonexistent passage from another draft",
          "note": "fix this",
          "color": "yellow",
          "time": 1710000004
        }
      ]
    }
  ]
}`
	if err := os.WriteFile(jsonPath, []byte(payload), 0o600); err != nil {
		t.Fatal(err)
	}

	res, err := comments.SyncReaderAnnotations(proj, jsonPath, comments.ReaderSyncOptions{})
	if err != nil {
		t.Fatalf("SyncReaderAnnotations JSON failed: %v", err)
	}
	if res.Total != 4 || res.Created != 2 || res.Skipped != 1 || res.Unmatched != 1 {
		t.Fatalf("unexpected JSON sync summary: %+v", res)
	}

	allCmts, err := comments.LoadComments(proj)
	if err != nil {
		t.Fatal(err)
	}
	if len(allCmts) != 2 {
		t.Fatalf("expected 2 created comments, got %d: %+v", len(allCmts), allCmts)
	}
	if allCmts[0].Author != "eInk Reader" || allCmts[0].Kind != "continuity" {
		t.Fatalf("expected custom author and continuity kind on first comment: %+v", allCmts[0])
	}
	if allCmts[1].Tag != core.ReviewTagConfusing {
		t.Fatalf("expected custom purple->CONFUSING rule on second comment: %+v", allCmts[1])
	}
}
