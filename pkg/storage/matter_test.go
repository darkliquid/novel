package storage_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/darkliquid/novel/pkg/core"
	"github.com/darkliquid/novel/pkg/storage"
)

func TestMatterCRUDReorderEpigraphsAndNarrativeExclusion(t *testing.T) {
	t.Parallel()

	formats := []struct {
		name   string
		format core.ProseFormat
	}{
		{name: "neo-html", format: core.ProseFormatNEOHTML},
		{name: "markdown", format: core.ProseFormatMarkdown},
	}

	for _, tc := range formats {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dir := filepath.Join(t.TempDir(), "paratext-"+tc.name)
			proj, err := storage.InitProject(dir, "Paratext Novel", "A. Author", tc.format)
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
					HTML:      "<p>One two three four five.</p>",
					PlainText: "One two three four five.",
				}},
			}}); err != nil {
				t.Fatalf("SaveChapter failed: %v", err)
			}

			// 1. CreateMatter: dedication (inferred front, PreTOC, excluded from TOC, default title).
			ded, err := proj.CreateMatter("", core.MatterEntry{
				Kind: core.MatterDedication,
			}, "For everyone who kept reading.", true)
			if err != nil {
				t.Fatalf("CreateMatter dedication failed: %v", err)
			}
			if ded.Placement != core.MatterFront {
				t.Fatalf("dedication placement = %q, want %q", ded.Placement, core.MatterFront)
			}
			if !ded.PreTOC {
				t.Fatalf("expected dedication PreTOC == true")
			}
			if ded.IncludeInTOC {
				t.Fatalf("expected dedication IncludeInTOC == false")
			}
			if ded.Title != "Dedication" {
				t.Fatalf("dedication title = %q, want %q", ded.Title, "Dedication")
			}

			// 2. CreateMatter: foreword with explicit title, attribution, multi-paragraph Markdown.
			fwd, err := proj.CreateMatter("", core.MatterEntry{
				Kind:        core.MatterForeword,
				Title:       "Foreword to the First Edition",
				Attribution: "Jane Critic",
			}, "First foreword paragraph.\n\nSecond foreword paragraph with *italics*.", true)
			if err != nil {
				t.Fatalf("CreateMatter foreword failed: %v", err)
			}
			if fwd.Placement != core.MatterFront {
				t.Fatalf("foreword placement = %q, want %q", fwd.Placement, core.MatterFront)
			}
			if fwd.PreTOC {
				t.Fatalf("expected foreword PreTOC == false")
			}
			if !fwd.IncludeInTOC {
				t.Fatalf("expected foreword IncludeInTOC == true")
			}
			if fwd.Title != "Foreword to the First Edition" || fwd.Attribution != "Jane Critic" {
				t.Fatalf("unexpected foreword metadata: title=%q attr=%q", fwd.Title, fwd.Attribution)
			}
			if len(fwd.Paragraphs) != 2 {
				t.Fatalf("expected 2 foreword paragraphs, got %d (%+v)", len(fwd.Paragraphs), fwd.Paragraphs)
			}
			if fwd.Paragraphs[0].Index != 0 || fwd.Paragraphs[1].Index != 1 {
				t.Fatalf("unexpected paragraph indices: %+v", fwd.Paragraphs)
			}

			// 3. CreateMatter: acknowledgments (inferred back, not PreTOC, included in TOC, default title).
			ack, err := proj.CreateMatter("", core.MatterEntry{
				Kind: core.MatterAcknowledgments,
			}, "Thanks to all early readers.", true)
			if err != nil {
				t.Fatalf("CreateMatter acknowledgments failed: %v", err)
			}
			if ack.Placement != core.MatterBack {
				t.Fatalf("acknowledgments placement = %q, want %q", ack.Placement, core.MatterBack)
			}
			if ack.PreTOC {
				t.Fatalf("expected acknowledgments PreTOC == false")
			}
			if !ack.IncludeInTOC {
				t.Fatalf("expected acknowledgments IncludeInTOC == true")
			}
			if ack.Title != "Acknowledgments" {
				t.Fatalf("acknowledgments title = %q, want %q", ack.Title, "Acknowledgments")
			}

			// 4. SetChapterEpigraph: persist, load, reject unknown, clear cleanly.
			if err := proj.SetChapterEpigraph("ch-does-not-exist", core.ChapterEpigraph{
				Text: "Should fail.",
			}); err == nil {
				t.Fatalf("expected error setting epigraph on unknown chapter")
			}
			if err := proj.SetChapterEpigraph(chID, core.ChapterEpigraph{
				Text:        "Beware the quiet tide.",
				Attribution: "Old Sailor's Proverb",
			}); err != nil {
				t.Fatalf("SetChapterEpigraph failed: %v", err)
			}

			reopened, err := storage.OpenProject(dir)
			if err != nil {
				t.Fatalf("OpenProject failed: %v", err)
			}
			loadedCh, err := reopened.LoadChapter(chID, 1)
			if err != nil {
				t.Fatalf("LoadChapter failed: %v", err)
			}
			if loadedCh.Epigraph == nil ||
				loadedCh.Epigraph.Text != "Beware the quiet tide." ||
				loadedCh.Epigraph.Attribution != "Old Sailor's Proverb" {
				t.Fatalf("unexpected chapter epigraph: %+v", loadedCh.Epigraph)
			}

			allChs, err := reopened.LoadAllChapters()
			if err != nil {
				t.Fatalf("LoadAllChapters failed: %v", err)
			}
			if len(allChs) != 1 {
				t.Fatalf("expected 1 narrative chapter, got %d", len(allChs))
			}
			if allChs[0].Epigraph == nil || allChs[0].Epigraph.Text != "Beware the quiet tide." {
				t.Fatalf("expected epigraph on LoadAllChapters result, got %+v", allChs[0].Epigraph)
			}

			// 5. Strict narrative exclusion: RecalcWordCount only counts the 5 chapter words.
			totalWords, err := proj.RecalcWordCount()
			if err != nil {
				t.Fatalf("RecalcWordCount failed: %v", err)
			}
			if totalWords != 5 {
				t.Fatalf("RecalcWordCount() = %d, want 5 (narrative only)", totalWords)
			}

			// Clear chapter epigraph with whitespace-only text.
			if err := proj.SetChapterEpigraph(chID, core.ChapterEpigraph{
				Text:        "   \t\n ",
				Attribution: "Ignored",
			}); err != nil {
				t.Fatalf("clearing SetChapterEpigraph failed: %v", err)
			}
			clearedCh, err := proj.LoadChapter(chID, 1)
			if err != nil {
				t.Fatalf("LoadChapter after clear failed: %v", err)
			}
			if clearedCh.Epigraph != nil {
				t.Fatalf("expected nil epigraph after clear, got %+v", clearedCh.Epigraph)
			}

			// 6. LoadAllMatter & ListMatter.
			frontAll, backAll, err := proj.LoadAllMatter()
			if err != nil {
				t.Fatalf("LoadAllMatter failed: %v", err)
			}
			if len(frontAll) != 2 || len(backAll) != 1 {
				t.Fatalf("LoadAllMatter counts = (%d, %d), want (2, 1)", len(frontAll), len(backAll))
			}
			if len(proj.ListMatter("")) != 3 {
				t.Fatalf("ListMatter('') len = %d, want 3", len(proj.ListMatter("")))
			}

			// 7. ResolveMatter: exact ID, 1-based combined index, unique kind, case-insensitive title.
			byID, err := proj.ResolveMatter(fwd.ID)
			if err != nil || byID.ID != fwd.ID {
				t.Fatalf("ResolveMatter by ID = (%q, %v), want %q", byID.ID, err, fwd.ID)
			}
			byIndex, err := proj.ResolveMatter("3")
			if err != nil || byIndex.ID != ack.ID {
				t.Fatalf("ResolveMatter by index 3 = (%q, %v), want %q", byIndex.ID, err, ack.ID)
			}
			byKind, err := proj.ResolveMatter("foreword")
			if err != nil || byKind.ID != fwd.ID {
				t.Fatalf("ResolveMatter by kind = (%q, %v), want %q", byKind.ID, err, fwd.ID)
			}
			byTitle, err := proj.ResolveMatter("FOREWORD TO THE FIRST EDITION")
			if err != nil || byTitle.ID != fwd.ID {
				t.Fatalf("ResolveMatter by title = (%q, %v), want %q", byTitle.ID, err, fwd.ID)
			}

			// 8. SaveMatter.
			updatedFwd, err := proj.SaveMatter(fwd.ID, "Updated foreword body.\n\nWith two paragraphs.", true)
			if err != nil {
				t.Fatalf("SaveMatter failed: %v", err)
			}
			if !strings.Contains(updatedFwd.PlainText, "Updated foreword body.") || len(updatedFwd.Paragraphs) != 2 {
				t.Fatalf("unexpected SaveMatter result: %+v", updatedFwd)
			}

			// 9. ReorderMatter & MoveMatter (with clamping).
			if err := proj.ReorderMatter(core.MatterFront, []string{fwd.ID, ded.ID}); err != nil {
				t.Fatalf("ReorderMatter failed: %v", err)
			}
			frontList := proj.ListMatter(core.MatterFront)
			if frontList[0].ID != fwd.ID || frontList[1].ID != ded.ID {
				t.Fatalf("unexpected order after ReorderMatter: %+v", frontList)
			}
			if err := proj.ReorderMatter(core.MatterFront, []string{fwd.ID}); err == nil {
				t.Fatalf("expected ReorderMatter error for incomplete ID list")
			}

			newIdx, err := proj.MoveMatter(fwd.ID, -1)
			if err != nil || newIdx != 0 {
				t.Fatalf("MoveMatter clamped at top = (%d, %v), want (0, nil)", newIdx, err)
			}
			newIdx, err = proj.MoveMatter(fwd.ID, 5)
			if err != nil || newIdx != 1 {
				t.Fatalf("MoveMatter clamped at bottom = (%d, %v), want (1, nil)", newIdx, err)
			}
			frontList = proj.ListMatter(core.MatterFront)
			if frontList[0].ID != ded.ID || frontList[1].ID != fwd.ID {
				t.Fatalf("unexpected order after MoveMatter: %+v", frontList)
			}

			// 10. UpdateMatterMeta: override IncludeInTOC and move front -> back and back -> front.
			incTrue := true
			updDed, err := proj.UpdateMatterMeta(
				ded.ID,
				core.MatterBack,
				core.MatterDedication,
				"Special Dedication",
				"The Author",
				&incTrue,
			)
			if err != nil {
				t.Fatalf("UpdateMatterMeta front->back failed: %v", err)
			}
			if updDed.Placement != core.MatterBack || !updDed.IncludeInTOC || updDed.PreTOC {
				t.Fatalf("unexpected updated dedication: %+v", updDed)
			}
			if updDed.Title != "Special Dedication" || updDed.Attribution != "The Author" {
				t.Fatalf("unexpected updated dedication title/attr: %+v", updDed)
			}
			if len(proj.ListMatter(core.MatterFront)) != 1 || len(proj.ListMatter(core.MatterBack)) != 2 {
				t.Fatalf(
					"expected (1, 2) matter counts after front->back move, got (%d, %d)",
					len(proj.ListMatter(core.MatterFront)),
					len(proj.ListMatter(core.MatterBack)),
				)
			}

			// Move back -> front.
			updDedFront, err := proj.UpdateMatterMeta(
				ded.ID,
				core.MatterFront,
				core.MatterDedication,
				"",
				"",
				nil,
			)
			if err != nil {
				t.Fatalf("UpdateMatterMeta back->front failed: %v", err)
			}
			if updDedFront.Placement != core.MatterFront || !updDedFront.PreTOC || updDedFront.IncludeInTOC {
				t.Fatalf("expected dedication back in front with PreTOC=true IncludeInTOC=false: %+v", updDedFront)
			}
			if updDedFront.Title != "Dedication" {
				t.Fatalf("expected default title 'Dedication' when cleared, got %q", updDedFront.Title)
			}

			// 11. DeleteMatter removes manifest entry and file on disk.
			ackPath := proj.MatterPath(ack.ID)
			if _, err := os.Stat(ackPath); err != nil {
				t.Fatalf("expected matter file %q to exist before delete: %v", ackPath, err)
			}
			if err := proj.DeleteMatter(ack.ID); err != nil {
				t.Fatalf("DeleteMatter failed: %v", err)
			}
			if _, err := os.Stat(ackPath); !os.IsNotExist(err) {
				t.Fatalf("expected matter file %q to be deleted, stat err=%v", ackPath, err)
			}
			if _, err := proj.LoadMatter(ack.ID); err == nil {
				t.Fatalf("expected LoadMatter to fail for deleted ID %q", ack.ID)
			}

			// 12. Error cases: path traversal, invalid kind, invalid placement, missing ID.
			for _, badID := range []string{"../escape", "sub/dir", `sub\dir`, "..", ".", "bad..id"} {
				if proj.MatterPath(badID) != "" {
					t.Fatalf("expected empty MatterPath for %q, got %q", badID, proj.MatterPath(badID))
				}
				if _, err := proj.CreateMatter(core.MatterFront, core.MatterEntry{
					ID:   badID,
					Kind: core.MatterCustom,
				}, "bad", true); err == nil {
					t.Fatalf("expected CreateMatter to reject traversal ID %q", badID)
				}
				if _, err := proj.LoadMatter(badID); err == nil {
					t.Fatalf("expected LoadMatter to reject traversal ID %q", badID)
				}
				if err := proj.DeleteMatter(badID); err == nil {
					t.Fatalf("expected DeleteMatter to reject traversal ID %q", badID)
				}
			}
			if _, err := proj.CreateMatter(core.MatterFront, core.MatterEntry{
				Kind: core.MatterKind("nonexistent_kind"),
			}, "nope", true); err == nil {
				t.Fatalf("expected CreateMatter to reject invalid kind")
			}
			if _, err := proj.CreateMatter(core.MatterPlacement("middle"), core.MatterEntry{
				Kind: core.MatterCustom,
			}, "nope", true); err == nil {
				t.Fatalf("expected CreateMatter to reject invalid placement")
			}
			if _, err := proj.LoadMatter("m-missing"); err == nil {
				t.Fatalf("expected LoadMatter error for missing ID")
			}
			if _, err := proj.SaveMatter("m-missing", "body", true); err == nil {
				t.Fatalf("expected SaveMatter error for missing ID")
			}
			if _, err := proj.MoveMatter("m-missing", 1); err == nil {
				t.Fatalf("expected MoveMatter error for missing ID")
			}
			if err := proj.DeleteMatter("m-missing"); err == nil {
				t.Fatalf("expected DeleteMatter error for missing ID")
			}
		})
	}
}

func TestCoreMatterHelpers(t *testing.T) {
	t.Parallel()

	kinds := core.AllMatterKinds()
	if len(kinds) != 15 {
		t.Fatalf("AllMatterKinds() len = %d, want 15", len(kinds))
	}
	for _, k := range kinds {
		if !core.ValidMatterKind(k) {
			t.Fatalf("ValidMatterKind(%q) = false, want true", k)
		}
		if core.DefaultMatterTitle(k) == "" {
			t.Fatalf("DefaultMatterTitle(%q) is empty", k)
		}
		p := core.DefaultMatterPlacement(k)
		if !core.ValidMatterPlacement(p) {
			t.Fatalf("DefaultMatterPlacement(%q) = %q invalid", k, p)
		}
		if core.MatterEPUBType(p, k) == "" {
			t.Fatalf("MatterEPUBType(%q, %q) is empty", p, k)
		}
	}
	if core.ValidMatterKind(core.MatterKind("unknown")) {
		t.Fatalf("expected invalid kind to return false")
	}
	if core.ValidMatterPlacement(core.MatterPlacement("side")) {
		t.Fatalf("expected invalid placement to return false")
	}

	if !core.IsPreTOCMatter(core.MatterFront, core.MatterCopyright) ||
		!core.IsPreTOCMatter(core.MatterFront, core.MatterDedication) ||
		!core.IsPreTOCMatter(core.MatterFront, core.MatterEpigraph) {
		t.Fatalf("expected copyright/dedication/epigraph in front to be PreTOC")
	}
	if core.IsPreTOCMatter(core.MatterBack, core.MatterDedication) ||
		core.IsPreTOCMatter(core.MatterFront, core.MatterForeword) {
		t.Fatalf("unexpected PreTOC=true")
	}

	if got := core.MatterEPUBType(core.MatterFront, core.MatterCopyright); got != "copyright-page" {
		t.Fatalf("copyright epub:type = %q, want copyright-page", got)
	}
	if core.MatterEPUBType(core.MatterFront, core.MatterAuthorsNote) != "frontmatter" {
		t.Fatalf("front authors_note epub:type != frontmatter")
	}
	if core.MatterEPUBType(core.MatterBack, core.MatterAuthorsNote) != "backmatter" {
		t.Fatalf("back authors_note epub:type != backmatter")
	}
	if core.MatterEPUBType(core.MatterBack, core.MatterAboutAuthor) != "backmatter" {
		t.Fatalf("back about_author epub:type != backmatter")
	}
	if core.MatterEPUBType(core.MatterFront, core.MatterCustom) != "frontmatter" {
		t.Fatalf("front custom epub:type != frontmatter")
	}

	// Verify EffectiveMatterIncludeInTOC explicit true and false overrides.
	boolTrue := true
	boolFalse := false
	if core.EffectiveMatterIncludeInTOC(core.MatterFront, core.MatterEntry{
		Kind:         core.MatterForeword,
		IncludeInTOC: &boolFalse,
	}) {
		t.Fatalf("expected explicit IncludeInTOC=false override on foreword to return false")
	}
	if !core.EffectiveMatterIncludeInTOC(core.MatterFront, core.MatterEntry{
		Kind:         core.MatterDedication,
		IncludeInTOC: &boolTrue,
	}) {
		t.Fatalf("expected explicit IncludeInTOC=true override on dedication to return true")
	}
}

func TestMatterHTMLInputEdgeCasesAndDiskReload(t *testing.T) {
	t.Parallel()

	formats := []struct {
		name      string
		format    core.ProseFormat
		wantExt   string
		orphanExt string
	}{
		{name: "neo-html", format: core.ProseFormatNEOHTML, wantExt: ".html", orphanExt: ".md"},
		{name: "markdown", format: core.ProseFormatMarkdown, wantExt: ".md", orphanExt: ".html"},
	}

	for _, tc := range formats {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dir := filepath.Join(t.TempDir(), "edge-"+tc.name)
			proj, err := storage.InitProject(dir, "Edge Novel", "Author", tc.format)
			if err != nil {
				t.Fatalf("InitProject failed: %v", err)
			}

			// Plant an orphan alternate-extension file on disk to verify CreateMatter uses
			// the configured ProseFormat extension rather than the orphan file.
			orphanID := "m-custom-html"
			orphanPath := filepath.Join(dir, "matter", orphanID+tc.orphanExt)
			if err := os.MkdirAll(filepath.Dir(orphanPath), 0o750); err != nil {
				t.Fatalf("mkdir matter failed: %v", err)
			}
			if err := os.WriteFile(orphanPath, []byte("orphan content"), 0o640); err != nil {
				t.Fatalf("write orphan file failed: %v", err)
			}

			// 1. CreateMatter with isMarkdown == false (HTML input), anomalous whitespace in title,
			//    and explicit IncludeInTOC = false override.
			boolFalse := false
			boolTrue := true
			htmlSec, err := proj.CreateMatter(core.MatterFront, core.MatterEntry{
				ID:           orphanID,
				Kind:         core.MatterForeword,
				Title:        "\u00A0 HTML\u200B Foreword \u202F",
				Attribution:  "\u200B Editor \u00A0",
				IncludeInTOC: &boolFalse,
			}, "<p>Clean <em>HTML</em>\u200B prose.</p><p>Second HTML paragraph.</p>", false)
			if err != nil {
				t.Fatalf("CreateMatter(isMarkdown=false) failed: %v", err)
			}
			if !strings.HasSuffix(proj.MatterPath(orphanID), tc.wantExt) {
				t.Fatalf("MatterPath(%q) = %q, want suffix %q", orphanID, proj.MatterPath(orphanID), tc.wantExt)
			}
			if htmlSec.Title != "HTML Foreword" || htmlSec.Attribution != "Editor" {
				t.Fatalf(
					"expected sanitized+trimmed metadata, got title=%q attr=%q",
					htmlSec.Title,
					htmlSec.Attribution,
				)
			}
			if htmlSec.IncludeInTOC {
				t.Fatalf("expected IncludeInTOC == false override")
			}
			if len(htmlSec.Paragraphs) != 2 || strings.Contains(htmlSec.PlainText, "\u200B") {
				t.Fatalf("unexpected HTML-parsed paragraphs: %+v", htmlSec.Paragraphs)
			}
			if tc.format == core.ProseFormatMarkdown && !strings.Contains(htmlSec.RawContent, "*HTML*") {
				t.Fatalf("expected HTML->Markdown conversion in raw file, got %q", htmlSec.RawContent)
			}

			// SaveMatter with isMarkdown == false.
			savedSec, err := proj.SaveMatter(orphanID, "<p>Updated <strong>HTML</strong>\u200B body.</p>", false)
			if err != nil {
				t.Fatalf("SaveMatter(isMarkdown=false) failed: %v", err)
			}
			if strings.Contains(savedSec.PlainText, "\u200B") ||
				!strings.Contains(savedSec.PlainText, "Updated HTML body.") {
				t.Fatalf("unexpected SaveMatter(isMarkdown=false) result: %+v", savedSec)
			}

			// 2. Duplicate custom ID rejection.
			if _, err := proj.CreateMatter(core.MatterBack, core.MatterEntry{
				ID:   orphanID,
				Kind: core.MatterAppendix,
			}, "dup", true); err == nil {
				t.Fatalf("expected CreateMatter to reject duplicate ID %q", orphanID)
			}

			// 3. Create two appendices (same kind) + a nil IncludeInTOC entry + a true IncludeInTOC entry.
			app1, err := proj.CreateMatter(core.MatterBack, core.MatterEntry{
				ID:           "m-app-1",
				Kind:         core.MatterAppendix,
				Title:        "Shared Title",
				IncludeInTOC: &boolTrue,
			}, "Appendix one.", true)
			if err != nil {
				t.Fatalf("CreateMatter app1 failed: %v", err)
			}
			app2, err := proj.CreateMatter(core.MatterBack, core.MatterEntry{
				ID:    "m-app-2",
				Kind:  core.MatterAppendix,
				Title: "Shared Title",
			}, "Appendix two.", true)
			if err != nil {
				t.Fatalf("CreateMatter app2 failed: %v", err)
			}

			// 4. ResolveMatter edge cases: ambiguous kind, ambiguous title, empty, out-of-range, unknown.
			if _, err := proj.ResolveMatter("appendix"); err == nil || !strings.Contains(err.Error(), "ambiguous") {
				t.Fatalf("expected ambiguous kind error, got %v", err)
			}
			if _, err := proj.ResolveMatter("shared title"); err == nil || !strings.Contains(err.Error(), "ambiguous") {
				t.Fatalf("expected ambiguous title error, got %v", err)
			}
			for _, badRef := range []string{"", "   ", "0", "99", "does-not-exist"} {
				if _, err := proj.ResolveMatter(badRef); err == nil {
					t.Fatalf("expected ResolveMatter(%q) to fail", badRef)
				}
			}

			// 5. ReorderMatter duplicate ID, unknown ID, and invalid placement errors.
			if err := proj.ReorderMatter(core.MatterBack, []string{app1.ID, app1.ID}); err == nil {
				t.Fatalf("expected ReorderMatter to reject duplicate IDs")
			}
			if err := proj.ReorderMatter(core.MatterBack, []string{app1.ID, "m-unknown"}); err == nil {
				t.Fatalf("expected ReorderMatter to reject unknown ID")
			}
			if err := proj.ReorderMatter(core.MatterPlacement("middle"), []string{}); err == nil {
				t.Fatalf("expected ReorderMatter to reject invalid placement")
			}

			// 6. Full OpenProject disk reload verification of FrontMatter/BackMatter & IncludeInTOC (*bool true/false/nil).
			reloaded, err := storage.OpenProject(dir)
			if err != nil {
				t.Fatalf("OpenProject failed: %v", err)
			}
			frontEntries := reloaded.ListMatter(core.MatterFront)
			backEntries := reloaded.ListMatter(core.MatterBack)
			if len(frontEntries) != 1 || len(backEntries) != 2 {
				t.Fatalf("reloaded matter counts = (%d, %d), want (1, 2)", len(frontEntries), len(backEntries))
			}
			if frontEntries[0].IncludeInTOC == nil || *frontEntries[0].IncludeInTOC {
				t.Fatalf(
					"expected front entry IncludeInTOC == *false after reload, got %v",
					frontEntries[0].IncludeInTOC,
				)
			}
			if backEntries[0].IncludeInTOC == nil || !*backEntries[0].IncludeInTOC {
				t.Fatalf("expected back[0] IncludeInTOC == *true after reload, got %v", backEntries[0].IncludeInTOC)
			}
			if backEntries[1].IncludeInTOC != nil {
				t.Fatalf("expected back[1] IncludeInTOC == nil after reload, got %v", *backEntries[1].IncludeInTOC)
			}

			reloadedFront, err := reloaded.LoadMatter(orphanID)
			if err != nil || reloadedFront.IncludeInTOC {
				t.Fatalf(
					"reloaded LoadMatter(%q) IncludeInTOC = %v, err = %v",
					orphanID,
					reloadedFront.IncludeInTOC,
					err,
				)
			}
			reloadedApp2, err := reloaded.LoadMatter(app2.ID)
			if err != nil || !reloadedApp2.IncludeInTOC {
				t.Fatalf("reloaded LoadMatter(%q) IncludeInTOC = %v, err = %v", app2.ID, reloadedApp2.IncludeInTOC, err)
			}
		})
	}
}
