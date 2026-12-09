package setting_test

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/darkliquid/novel/pkg/bible"
	"github.com/darkliquid/novel/pkg/core"
	"github.com/darkliquid/novel/pkg/setting"
	"github.com/darkliquid/novel/pkg/snapshot"
	"github.com/darkliquid/novel/pkg/storage"
)

func TestBuildAnalysisAndSelectivePromoteMerge(t *testing.T) {
	t.Parallel()
	root := t.TempDir()

	book1, err := storage.InitProject(
		filepath.Join(root, "books", "alpha-harbor"),
		"Alpha Harbor",
		"Ada Author",
		core.ProseFormatNEOHTML,
	)
	if err != nil {
		t.Fatalf("InitProject book1 failed: %v", err)
	}
	book2, err := storage.InitProject(
		filepath.Join(root, "books", "beta-tide"),
		"Beta Tide",
		"Ada Author",
		core.ProseFormatNEOHTML,
	)
	if err != nil {
		t.Fatalf("InitProject book2 failed: %v", err)
	}

	g1, err := bible.LoadGraph(book1)
	if err != nil {
		t.Fatalf("LoadGraph book1 failed: %v", err)
	}
	if _, err := bible.UpsertNote(book1, g1, core.Note{
		ID:      "loc-old-docks",
		Type:    core.NoteTypeLocation,
		Title:   "The Docks",
		Aliases: []string{"Old Wharf"},
		Fields: map[string]string{
			"district": "Lower Harbor",
			"climate":  "foggy",
		},
		Body: "Salt-rotted timber piers where smugglers unload before dawn.",
	}); err != nil {
		t.Fatalf("UpsertNote book1 docks failed: %v", err)
	}
	if _, err := bible.UpsertNote(book1, g1, core.Note{
		ID:    "fac-iron-guild",
		Type:  core.NoteTypeFaction,
		Title: "Iron Guild",
		Body:  "Foundry syndicate controlling harbor chains.",
	}); err != nil {
		t.Fatalf("UpsertNote book1 iron guild failed: %v", err)
	}

	g2, err := bible.LoadGraph(book2)
	if err != nil {
		t.Fatalf("LoadGraph book2 failed: %v", err)
	}
	if _, err := bible.UpsertNote(book2, g2, core.Note{
		ID:      "loc-the-docks",
		Type:    core.NoteTypeLocation,
		Title:   "The Docks",
		Aliases: []string{"North Slip", "old wharf"},
		Fields: map[string]string{
			"climate":   "rainy",
			"patrolled": "nightly",
		},
		Body: "Secondary description of the harbor slips.",
	}); err != nil {
		t.Fatalf("UpsertNote book2 docks failed: %v", err)
	}
	if _, err := bible.UpsertNote(book2, g2, core.Note{
		ID:    "char-jane-doe",
		Type:  core.NoteTypeCharacter,
		Title: "Jane Doe",
		Body:  "Customs clerk tracking contraband manifests.",
	}); err != nil {
		t.Fatalf("UpsertNote book2 jane doe failed: %v", err)
	}
	if _, err := bible.AddOrUpdateEdge(book2, g2, core.Edge{
		ID:       "edge-jane-docks",
		From:     "char-jane-doe",
		To:       "loc-the-docks",
		Category: core.EdgeLocation,
		Label:    "works_at",
	}); err != nil {
		t.Fatalf("AddOrUpdateEdge book2 failed: %v", err)
	}

	ch2ID := book2.Manifest.ChapterOrder[0]
	if err := book2.SaveSceneSheets(ch2ID, []core.SceneSheet{{
		ID:          ch2ID + "#s1",
		ChapterID:   ch2ID,
		SceneInChap: 1,
		Title:       "Midnight Inspection",
		POV:         "char-jane-doe",
		LocationID:  "loc-the-docks",
		CastIDs:     []string{"char-jane-doe", "loc-the-docks"},
	}}); err != nil {
		t.Fatalf("SaveSceneSheets book2 failed: %v", err)
	}

	settingDir := filepath.Join(root, "settings", "shattered-harbor")
	s, report, err := setting.Build(settingDir, setting.BuildOptions{
		Title:       "Shattered Harbor",
		Description: "Shared maritime setting",
		Tags:        []string{"maritime"},
		From:        []string{book1.Root, book2.Root},
	})
	if err != nil {
		t.Fatalf("Build failed: %v", err)
	}

	if len(report.SharedCandidates) != 1 || len(report.WorldCandidates) != 1 || len(report.BookLocal) != 1 {
		t.Fatalf(
			"expected 1/1/1 buckets, got shared=%d world=%d bookLocal=%d",
			len(report.SharedCandidates),
			len(report.WorldCandidates),
			len(report.BookLocal),
		)
	}

	shared := report.SharedCandidates[0]
	if shared.CanonicalID != "loc-old-docks" || shared.Title != "The Docks" || shared.PrimaryBook != book1.Manifest.ID {
		t.Fatalf("unexpected shared candidate: %+v", shared)
	}
	if !slices.Equal(shared.MergeIDs, []string{"loc-the-docks"}) {
		t.Fatalf("expected MergeIDs [loc-the-docks], got %v", shared.MergeIDs)
	}
	if div := shared.FieldDivergences["climate"]; div[book1.Manifest.ID] != "foggy" ||
		div[book2.Manifest.ID] != "rainy" {
		t.Fatalf("expected climate field divergence, got %+v", shared.FieldDivergences)
	}
	if report.WorldCandidates[0].Title != "Iron Guild" {
		t.Fatalf("expected Iron Guild in WorldCandidates, got %+v", report.WorldCandidates[0])
	}
	if report.BookLocal[0].Title != "Jane Doe" {
		t.Fatalf("expected Jane Doe in BookLocal, got %+v", report.BookLocal[0])
	}

	// Verify SavePromotePlan / LoadPromotePlan roundtrip.
	planPath := filepath.Join(root, "promote-plan.yaml")
	if err := setting.SavePromotePlan(planPath, report.SharedCandidates); err != nil {
		t.Fatalf("SavePromotePlan failed: %v", err)
	}
	loadedPlan, err := setting.LoadPromotePlan(planPath)
	if err != nil {
		t.Fatalf("LoadPromotePlan failed: %v", err)
	}
	if len(loadedPlan) != 1 || loadedPlan[0].CanonicalID != "loc-old-docks" {
		t.Fatalf("unexpected loaded promote plan: %+v", loadedPlan)
	}

	// DryRun must compute results without touching disk.
	dryRes, err := s.Promote(setting.PromoteOptions{
		Candidates: loadedPlan,
		DryRun:     true,
	})
	if err != nil {
		t.Fatalf("Promote DryRun failed: %v", err)
	}
	if !dryRes.DryRun || dryRes.PromotedCount != 1 {
		t.Fatalf("unexpected DryRun result: %+v", dryRes)
	}
	if dryRes.MergedIDs["loc-the-docks"] != "loc-old-docks" {
		t.Fatalf("expected DryRun MergedIDs mapping, got %+v", dryRes.MergedIDs)
	}
	if len(dryRes.Snapshots) != 0 {
		t.Fatalf("expected no snapshots during DryRun, got %+v", dryRes.Snapshots)
	}
	promotedPath := filepath.Join(s.Root, "notes", "location", "loc-old-docks.md")
	if _, err := os.Stat(promotedPath); !os.IsNotExist(err) {
		t.Fatalf("expected promoted note NOT written during DryRun, stat err=%v", err)
	}
	book2DocksPath := filepath.Join(book2.Root, "notes", "location", "loc-the-docks.md")
	if _, err := os.Stat(book2DocksPath); err != nil {
		t.Fatalf("expected book2 local note untouched during DryRun: %v", err)
	}

	// Apply promotion.
	res, err := s.Promote(setting.PromoteOptions{
		Candidates: loadedPlan,
		DryRun:     false,
	})
	if err != nil {
		t.Fatalf("Promote apply failed: %v", err)
	}
	if res.DryRun || res.PromotedCount != 1 {
		t.Fatalf("unexpected Promote result: %+v", res)
	}
	if res.MergedIDs["loc-the-docks"] != "loc-old-docks" {
		t.Fatalf("expected MergedIDs[loc-the-docks]=loc-old-docks, got %+v", res.MergedIDs)
	}
	if res.Snapshots[book1.Manifest.ID] == "" || res.Snapshots[book2.Manifest.ID] == "" {
		t.Fatalf("expected snapshots for both books, got %+v", res.Snapshots)
	}

	// Verify snapshots exist on disk.
	snaps2, err := snapshot.ListSnapshots(book2)
	if err != nil || len(snaps2) == 0 || snaps2[0].Kind != "pre-setting-promote" {
		t.Fatalf("expected pre-setting-promote snapshot on book2, got %+v err=%v", snaps2, err)
	}

	// Verify promoted note content in setting.
	promotedRaw, err := os.ReadFile(promotedPath)
	if err != nil {
		t.Fatalf("expected promoted note at %s: %v", promotedPath, err)
	}
	promotedNote, err := storage.ParseNoteMarkdown("loc-old-docks", promotedRaw)
	if err != nil {
		t.Fatalf("ParseNoteMarkdown promoted note failed: %v", err)
	}
	if promotedNote.Title != "The Docks" || promotedNote.Fields["climate"] != "foggy" ||
		promotedNote.Fields["district"] != "Lower Harbor" || promotedNote.Fields["patrolled"] != "nightly" {
		t.Fatalf("unexpected merged promoted note fields: %+v", promotedNote)
	}
	if !slices.Contains(promotedNote.Aliases, "Old Wharf") || !slices.Contains(promotedNote.Aliases, "North Slip") {
		t.Fatalf("expected merged aliases, got %v", promotedNote.Aliases)
	}
	if promotedNote.Body != "Salt-rotted timber piers where smugglers unload before dawn." {
		t.Fatalf("expected primary book body preserved, got %q", promotedNote.Body)
	}

	// Verify redundant local note removed in book2.
	if _, err := os.Stat(book2DocksPath); !os.IsNotExist(err) {
		t.Fatalf("expected book2 redundant note %s removed, stat err=%v", book2DocksPath, err)
	}

	// Verify edge and scene sheet references rewritten in book2.
	reopenedBook2, err := storage.OpenProject(book2.Root)
	if err != nil {
		t.Fatalf("OpenProject book2 failed: %v", err)
	}
	g2After, err := bible.LoadGraph(reopenedBook2)
	if err != nil {
		t.Fatalf("LoadGraph book2 after promote failed: %v", err)
	}
	if len(g2After.Edges) != 1 || g2After.Edges[0].To != "loc-old-docks" {
		t.Fatalf("expected rewritten edge To=loc-old-docks, got %+v", g2After.Edges)
	}
	sheets2, err := reopenedBook2.LoadSceneSheets(ch2ID)
	if err != nil || len(sheets2) != 1 {
		t.Fatalf("LoadSceneSheets book2 after promote failed: %+v err=%v", sheets2, err)
	}
	if sheets2[0].LocationID != "loc-old-docks" || !slices.Contains(sheets2[0].CastIDs, "loc-old-docks") {
		t.Fatalf("expected rewritten scene sheet references, got %+v", sheets2[0])
	}
}

func TestExternalScopeBucketedAsBookLocalAndKeepOverlays(t *testing.T) {
	t.Parallel()
	root := t.TempDir()

	book, err := storage.InitProject(
		filepath.Join(root, "books", "solo-voyage"),
		"Solo Voyage",
		"Ada Author",
		core.ProseFormatNEOHTML,
	)
	if err != nil {
		t.Fatalf("InitProject failed: %v", err)
	}
	g, err := bible.LoadGraph(book)
	if err != nil {
		t.Fatalf("LoadGraph failed: %v", err)
	}
	externalNote := "---\nid: loc-distant-port\ntype: location\ntitle: Distant Port\nsettingScope: external\n---\n\nMentioned once in passing.\n"
	externalPath := filepath.Join(book.Root, "notes", "location", "loc-distant-port.md")
	if err := storage.WriteFileAtomic(externalPath, []byte(externalNote), 0o640); err != nil {
		t.Fatalf("write external location failed: %v", err)
	}
	if _, err := bible.UpsertNote(book, g, core.Note{
		ID:    "loc-lighthouse",
		Type:  core.NoteTypeLocation,
		Title: "Beacon Spire",
		Body:  "Tall stone lighthouse at the channel mouth.",
	}); err != nil {
		t.Fatalf("UpsertNote lighthouse failed: %v", err)
	}

	s, report, err := setting.Build(filepath.Join(root, "settings", "coast"), setting.BuildOptions{
		Title: "The Coast",
		From:  []string{book.Root},
	})
	if err != nil {
		t.Fatalf("Build failed: %v", err)
	}
	if len(report.WorldCandidates) != 1 || report.WorldCandidates[0].CanonicalID != "loc-lighthouse" {
		t.Fatalf("expected only loc-lighthouse in WorldCandidates, got %+v", report.WorldCandidates)
	}
	if len(report.BookLocal) != 1 || report.BookLocal[0].CanonicalID != "loc-distant-port" {
		t.Fatalf("expected external location in BookLocal, got %+v", report.BookLocal)
	}

	res, err := s.Promote(setting.PromoteOptions{
		Candidates:   report.WorldCandidates,
		KeepOverlays: true,
	})
	if err != nil {
		t.Fatalf("Promote KeepOverlays failed: %v", err)
	}
	if len(res.RemovedLocal) != 0 {
		t.Fatalf("expected no removed local notes when KeepOverlays=true, got %v", res.RemovedLocal)
	}
	localPath := filepath.Join(book.Root, "notes", "location", "loc-lighthouse.md")
	if _, err := os.Stat(localPath); err != nil {
		t.Fatalf("expected local overlay preserved at %s: %v", localPath, err)
	}
}

func TestPromoteDivergentTitleGuardDemoteAndSnapshotAll(t *testing.T) {
	t.Parallel()
	root := t.TempDir()

	book1, err := storage.InitProject(filepath.Join(root, "book-1"), "Book One", "Author", core.ProseFormatNEOHTML)
	if err != nil {
		t.Fatalf("InitProject book1: %v", err)
	}
	book2, err := storage.InitProject(filepath.Join(root, "book-2"), "Book Two", "Author", core.ProseFormatNEOHTML)
	if err != nil {
		t.Fatalf("InitProject book2: %v", err)
	}
	g1, _ := bible.LoadGraph(book1)
	g2, _ := bible.LoadGraph(book2)
	_, _ = bible.UpsertNote(book1, g1, core.Note{ID: "pete", Type: core.NoteTypeCharacter, Title: "Jace Doyle"})
	_, _ = bible.UpsertNote(book2, g2, core.Note{ID: "pete", Type: core.NoteTypeCharacter, Title: "Pete"})

	s, _, err := setting.Build(filepath.Join(root, "setting"), setting.BuildOptions{
		Title: "Shared Setting",
		From:  []string{book1.Root, book2.Root},
	})
	if err != nil {
		t.Fatalf("Build setting: %v", err)
	}

	divergentCand := setting.PromoteCandidate{
		CanonicalID: "pete",
		Type:        core.NoteTypeCharacter,
		Title:       "Jace Doyle",
		Sources: []setting.CandidateSource{
			{
				BookID:   book1.Manifest.ID,
				BookRoot: book1.Root,
				NoteID:   "pete",
				FilePath: filepath.Join(book1.Root, "notes", "character", "pete.md"),
			},
			{
				BookID:   book2.Manifest.ID,
				BookRoot: book2.Root,
				NoteID:   "pete",
				FilePath: filepath.Join(book2.Root, "notes", "character", "pete.md"),
			},
		},
	}

	// Divergent titles must fail without ForceMerge.
	if _, err := s.Promote(setting.PromoteOptions{Candidates: []setting.PromoteCandidate{divergentCand}}); err == nil {
		t.Fatalf("expected divergent-title error when ForceMerge=false, got nil")
	}

	// Promote single valid note, then Demote it back safely.
	singleCand := setting.PromoteCandidate{
		CanonicalID: "pete",
		Type:        core.NoteTypeCharacter,
		Title:       "Jace Doyle",
		Sources:     divergentCand.Sources[:1],
	}
	if _, err := s.Promote(setting.PromoteOptions{Candidates: []setting.PromoteCandidate{singleCand}}); err != nil {
		t.Fatalf("Promote singleCand: %v", err)
	}
	settingNotePath := filepath.Join(s.Root, "notes", "character", "pete.md")
	if _, err := os.Stat(settingNotePath); err != nil {
		t.Fatalf("expected promoted note at %s: %v", settingNotePath, err)
	}

	demRes, err := s.Demote(setting.DemoteOptions{
		NoteIDs:    []string{"pete"},
		TargetRoot: book1.Root,
	})
	if err != nil {
		t.Fatalf("Demote: %v", err)
	}
	if len(demRes.Demoted) != 1 || demRes.Demoted[0].RemovedOnly {
		t.Fatalf("expected 1 moved note from Demote, got %+v", demRes)
	}
	if _, err := os.Stat(settingNotePath); !os.IsNotExist(err) {
		t.Fatalf("expected setting note removed after Demote, stat err=%v", err)
	}
	if _, err := os.Stat(filepath.Join(book1.Root, "notes", "character", "pete.md")); err != nil {
		t.Fatalf("expected restored book1 note after Demote: %v", err)
	}

	// SnapshotAll creates snapshots for both member books.
	snaps, err := s.SnapshotAll("pre-test")
	if err != nil {
		t.Fatalf("SnapshotAll: %v", err)
	}
	if len(snaps) != 2 {
		t.Fatalf("expected 2 snapshots from SnapshotAll, got %+v", snaps)
	}
}
