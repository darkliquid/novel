package setting_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/darkliquid/novel/pkg/comments"
	"github.com/darkliquid/novel/pkg/core"
	"github.com/darkliquid/novel/pkg/names"
	"github.com/darkliquid/novel/pkg/setting"
	"github.com/darkliquid/novel/pkg/snapshot"
	"github.com/darkliquid/novel/pkg/storage"
)

func TestDossierAndPlanApplyFixesWithSnapshot(t *testing.T) {
	t.Parallel()
	root := t.TempDir()

	s, err := setting.Init(filepath.Join(root, "settings", "harbor-world"), "Harbor World", "", nil)
	if err != nil {
		t.Fatalf("Init setting: %v", err)
	}

	writeSettingNote(t, s.Root, core.Note{
		ID:      "loc-clocktower",
		Type:    core.NoteTypeLocation,
		Title:   "Old Clocktower",
		Aliases: []string{"the Clocktower"},
		Fields: map[string]string{
			"region": "North Ward",
		},
		Body: "An ancient granite spire overlooking the harbor docks.",
	})
	writeSettingNote(t, s.Root, core.Note{
		ID:    "loc-harbor",
		Type:  core.NoteTypeLocation,
		Title: "Outer Harbor",
	})

	edgeBytes, err := json.Marshal(core.Edge{
		ID:       "edge-clocktower-harbor",
		From:     "loc-clocktower",
		To:       "loc-harbor",
		Category: core.EdgeLocation,
		Label:    "north_of",
	})
	if err != nil {
		t.Fatalf("json.Marshal edge: %v", err)
	}
	edgeBytes = append(edgeBytes, '\n')
	if err := storage.WriteFileAtomic(filepath.Join(s.Root, "links", "edges.jsonl"), edgeBytes, 0o640); err != nil {
		t.Fatalf("WriteFileAtomic edges.jsonl: %v", err)
	}

	if err := names.SaveDenylistFile(names.DenylistPath(s.Root), names.DenylistFile{
		Rules: []names.DenylistRule{
			{
				ID:      "ban-mercer",
				Pattern: "Mercer",
				Match:   names.MatchToken,
				Reason:  "overused surname",
				Suggest: []string{"Harrow", "Vane"},
			},
		},
	}); err != nil {
		t.Fatalf("SaveDenylistFile: %v", err)
	}

	book, err := storage.InitProject(
		filepath.Join(root, "books", "harbor-noir"),
		"Harbor Noir",
		"Ada",
		core.ProseFormatNEOHTML,
	)
	if err != nil {
		t.Fatalf("InitProject: %v", err)
	}
	if err := s.AddBook(book.Root); err != nil {
		t.Fatalf("s.AddBook: %v", err)
	}

	// Reload book so Manifest.Novel.Settings is populated.
	book, err = storage.OpenProject(book.Root)
	if err != nil {
		t.Fatalf("OpenProject: %v", err)
	}

	writeBookNote(t, book, core.Note{
		ID:    "char-david-mercer",
		Type:  core.NoteTypeCharacter,
		Title: "David Mercer",
		Body:  "David Mercer is a dockside investigator.",
	})

	chID, err := book.CreateChapter("Fog Over the Docks", "")
	if err != nil {
		t.Fatalf("CreateChapter: %v", err)
	}
	scenes := []core.Scene{
		{
			ID:          chID + "#s1",
			ChapterID:   chID,
			ChapterNum:  1,
			SceneInChap: 1,
			GlobalNum:   1,
			Paragraphs: []core.Paragraph{
				{
					Index:     0,
					HTML:      "<p>She remembered the Old Clocktower fondly.</p>",
					PlainText: "She remembered the Old Clocktower fondly.",
				},
				{
					Index:     1,
					HTML:      "<p>David Mercer walked three miles north to the Old Clocktower in the harbor district.</p>",
					PlainText: "David Mercer walked three miles north to the Old Clocktower in the harbor district.",
				},
			},
		},
	}
	if _, err := book.SaveChapter(chID, scenes); err != nil {
		t.Fatalf("SaveChapter: %v", err)
	}

	// 1. Test BuildAuditDossier.
	dossier, err := setting.BuildAuditDossier(book, setting.DossierOptions{})
	if err != nil {
		t.Fatalf("BuildAuditDossier: %v", err)
	}
	if len(dossier.EntityExcerpts) == 0 {
		t.Fatalf("expected entity excerpts in dossier, got none")
	}

	var clocktower *setting.EntityExcerpt
	for i := range dossier.EntityExcerpts {
		if dossier.EntityExcerpts[i].EntityID == "loc-clocktower" {
			clocktower = &dossier.EntityExcerpts[i]
			break
		}
	}
	if clocktower == nil {
		t.Fatalf("expected loc-clocktower in dossier, got %+v", dossier.EntityExcerpts)
	}
	if len(clocktower.Excerpts) != 2 {
		t.Fatalf("expected 2 excerpts for Old Clocktower, got %d", len(clocktower.Excerpts))
	}
	if !clocktower.Excerpts[0].SpatialCue {
		t.Errorf("expected first ranked excerpt to have SpatialCue=true, got %+v", clocktower.Excerpts[0])
	}
	if clocktower.Excerpts[1].SpatialCue {
		t.Errorf("expected second excerpt to have SpatialCue=false, got %+v", clocktower.Excerpts[1])
	}
	if len(clocktower.SpatialEdges) != 1 || clocktower.SpatialEdges[0].Label != "north_of" {
		t.Errorf("expected north_of spatial edge attached, got %+v", clocktower.SpatialEdges)
	}
	if !strings.Contains(dossier.Markdown, "Old Clocktower") || !strings.Contains(dossier.Markdown, "[spatial cue]") {
		t.Errorf("unexpected dossier markdown:\n%s", dossier.Markdown)
	}

	// 2. Test CheckBook -> PlanFixes with UseSuggestions: true + YAML round-trip.
	report, err := setting.CheckBook(book, setting.CheckOptions{})
	if err != nil {
		t.Fatalf("CheckBook: %v", err)
	}
	plan := setting.PlanFixes(report, setting.PlanOptions{UseSuggestions: true})
	if len(plan.Renames) != 1 {
		t.Fatalf("expected 1 rename fix, got %+v", plan.Renames)
	}
	if plan.Renames[0].From != "David Mercer" || plan.Renames[0].To != "David Harrow" {
		t.Errorf("expected David Mercer -> David Harrow, got %q -> %q", plan.Renames[0].From, plan.Renames[0].To)
	}

	planPath := filepath.Join(root, "fix-plan.yaml")
	if err := setting.SaveFixPlan(planPath, plan); err != nil {
		t.Fatalf("SaveFixPlan: %v", err)
	}
	loadedPlan, err := setting.LoadFixPlan(planPath)
	if err != nil {
		t.Fatalf("LoadFixPlan: %v", err)
	}
	if len(loadedPlan.Renames) != 1 || loadedPlan.Renames[0].To != "David Harrow" {
		t.Fatalf("loaded plan mismatch: %+v", loadedPlan)
	}

	// 3. Test WriteFixComments.
	commentCount, err := setting.WriteFixComments(book, report, "auditor")
	if err != nil {
		t.Fatalf("WriteFixComments: %v", err)
	}
	if commentCount == 0 {
		t.Fatalf("expected > 0 comments written")
	}
	loadedComments, err := comments.LoadComments(book)
	if err != nil {
		t.Fatalf("LoadComments: %v", err)
	}
	driftComments := comments.FilterComments(loadedComments, "", "", "", "setting_drift")
	if len(driftComments) != commentCount {
		t.Fatalf("expected %d setting_drift comments, got %d", commentCount, len(driftComments))
	}

	// 4. Test ApplyFixes (renames chapter + note, creates pre-setting-fix snapshot).
	applyRes, err := setting.ApplyFixes(loadedPlan, setting.ApplyOptions{
		Author: "tester",
		IsAI:   false,
	})
	if err != nil {
		t.Fatalf("ApplyFixes: %v", err)
	}
	if applyRes.AppliedRenames != 1 {
		t.Errorf("expected AppliedRenames=1, got %d", applyRes.AppliedRenames)
	}
	if applyRes.TotalReplacements < 2 {
		t.Errorf("expected at least 2 replacements across chapter and note, got %d", applyRes.TotalReplacements)
	}
	if len(applyRes.Snapshots) != 1 {
		t.Errorf("expected 1 snapshot recorded, got %+v", applyRes.Snapshots)
	}

	snaps, err := snapshot.ListSnapshots(book)
	if err != nil {
		t.Fatalf("ListSnapshots: %v", err)
	}
	foundPreFixSnap := false
	for _, snap := range snaps {
		if snap.Kind == "pre-setting-fix" {
			foundPreFixSnap = true
			break
		}
	}
	if !foundPreFixSnap {
		t.Errorf("expected pre-setting-fix snapshot in %+v", snaps)
	}

	updatedCh, err := book.LoadChapter(chID, 1)
	if err != nil {
		t.Fatalf("LoadChapter after fix: %v", err)
	}
	if strings.Contains(updatedCh.RawContent, "David Mercer") ||
		!strings.Contains(updatedCh.RawContent, "David Harrow") {
		t.Errorf("expected chapter renamed to David Harrow, got:\n%s", updatedCh.RawContent)
	}

	noteRaw, err := os.ReadFile(filepath.Join(book.Root, "notes", "character", "char-david-mercer.md"))
	if err != nil {
		t.Fatalf("read renamed note: %v", err)
	}
	if strings.Contains(string(noteRaw), "David Mercer") || !strings.Contains(string(noteRaw), "David Harrow") {
		t.Errorf("expected note renamed to David Harrow, got:\n%s", string(noteRaw))
	}
}

func TestApplyFixesCanonSyncAndValidation(t *testing.T) {
	t.Parallel()
	root := t.TempDir()

	s, err := setting.Init(filepath.Join(root, "settings", "shattered-sea"), "The Shattered Sea", "", nil)
	if err != nil {
		t.Fatalf("Init setting: %v", err)
	}

	writeSettingNote(t, s.Root, core.Note{
		ID:        "loc-highport",
		Type:      core.NoteTypeLocation,
		Title:     "Highport",
		CanonLock: []string{"region"},
		Fields: map[string]string{
			"region": "Northern Reach",
		},
	})

	book, err := storage.InitProject(
		filepath.Join(root, "books", "salt-and-iron"),
		"Salt and Iron",
		"Ada",
		core.ProseFormatNEOHTML,
	)
	if err != nil {
		t.Fatalf("InitProject: %v", err)
	}
	if err := s.AddBook(book.Root); err != nil {
		t.Fatalf("s.AddBook: %v", err)
	}

	book, err = storage.OpenProject(book.Root)
	if err != nil {
		t.Fatalf("OpenProject: %v", err)
	}

	writeBookNote(t, book, core.Note{
		ID:    "loc-highport",
		Type:  core.NoteTypeLocation,
		Title: "Highport",
		Fields: map[string]string{
			"region": "Southern Bay",
		},
	})

	// Reject a plan with empty To.
	invalidPlan := &setting.FixPlan{
		Renames: []setting.RenameFix{
			{
				BookRoot: book.Root,
				From:     "David Mercer",
				To:       "",
			},
		},
	}
	if _, err := setting.ApplyFixes(invalidPlan, setting.ApplyOptions{Author: "tester"}); err == nil {
		t.Fatalf("expected ApplyFixes to reject rename with empty To")
	}

	// Plan and apply canon sync fix restoring locked region field.
	report, err := setting.CheckBook(book, setting.CheckOptions{})
	if err != nil {
		t.Fatalf("CheckBook: %v", err)
	}
	plan := setting.PlanFixes(report, setting.PlanOptions{})
	if len(plan.CanonSyncs) != 1 {
		t.Fatalf("expected 1 canon sync fix, got %+v", plan.CanonSyncs)
	}
	cs := plan.CanonSyncs[0]
	if cs.EntityID != "loc-highport" || cs.Field != "region" ||
		cs.SettingValue != "Northern Reach" || cs.BookValue != "Southern Bay" ||
		cs.Direction != setting.DirectionToBook {
		t.Fatalf("unexpected canon sync fix: %+v", cs)
	}

	res, err := setting.ApplyFixes(plan, setting.ApplyOptions{Author: "tester"})
	if err != nil {
		t.Fatalf("ApplyFixes canon sync: %v", err)
	}
	if res.AppliedCanonSyncs != 1 {
		t.Errorf("expected AppliedCanonSyncs=1, got %d", res.AppliedCanonSyncs)
	}
	if len(res.Snapshots) != 1 {
		t.Errorf("expected 1 snapshot created, got %+v", res.Snapshots)
	}

	rawNote, err := os.ReadFile(filepath.Join(book.Root, "notes", "location", "loc-highport.md"))
	if err != nil {
		t.Fatalf("read synced note: %v", err)
	}
	parsed, err := storage.ParseNoteMarkdown("loc-highport", rawNote)
	if err != nil {
		t.Fatalf("ParseNoteMarkdown: %v", err)
	}
	if parsed.Fields["region"] != "Northern Reach" {
		t.Errorf("expected region restored to Northern Reach, got %q", parsed.Fields["region"])
	}

	// Re-check should now have zero canon lock violations.
	recheck, err := setting.CheckBook(book, setting.CheckOptions{})
	if err != nil {
		t.Fatalf("CheckBook recheck: %v", err)
	}
	if violations := findFindingsByCode(recheck.Findings, setting.CodeCanonLockViolation); len(violations) != 0 {
		t.Errorf("expected 0 canon lock violations after sync, got %+v", violations)
	}
}
