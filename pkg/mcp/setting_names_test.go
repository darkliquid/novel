package mcp_test

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/darkliquid/novel/pkg/comments"
	"github.com/darkliquid/novel/pkg/core"
	novel_mcp "github.com/darkliquid/novel/pkg/mcp"
	"github.com/darkliquid/novel/pkg/names"
	"github.com/darkliquid/novel/pkg/setting"
	"github.com/darkliquid/novel/pkg/storage"
)

func setupSettingMCPFixture(t *testing.T) (string, string) {
	t.Helper()
	base := t.TempDir()
	settingDir := filepath.Join(base, "world-setting")
	book1Dir := filepath.Join(base, "book-one")
	book2Dir := filepath.Join(base, "book-two")

	st, err := setting.Init(settingDir, "Sunken Coast", "Foggy coastal archipelago", []string{"noir", "coastal"})
	if err != nil {
		t.Fatalf("setting.Init: %v", err)
	}
	writeNoteFile(t, settingDir, core.Note{
		ID:      "loc-ironharbor",
		Type:    core.NoteTypeLocation,
		Title:   "Ironharbor",
		Aliases: []string{"The Iron Port"},
		Fields:  map[string]string{"region": "North Reach"},
		Body:    "Ironharbor lies three miles north of the fog line.",
	})
	if err := names.SaveDenylistFile(names.DenylistPath(settingDir), names.DenylistFile{
		Rules: []names.DenylistRule{
			{
				ID:      "no-kael",
				Pattern: "Kael",
				Match:   names.MatchToken,
				Reason:  "Overused fantasy name",
				Suggest: []string{"Corin"},
			},
		},
	}); err != nil {
		t.Fatalf("SaveDenylistFile: %v", err)
	}

	b1, err := storage.InitProject(book1Dir, "Fog Over Ironharbor", "Alice", core.ProseFormatNEOHTML)
	if err != nil {
		t.Fatalf("InitProject book1: %v", err)
	}
	b2, err := storage.InitProject(book2Dir, "Tide of Ash", "Alice", core.ProseFormatNEOHTML)
	if err != nil {
		t.Fatalf("InitProject book2: %v", err)
	}

	writeNoteFile(t, book1Dir, core.Note{
		ID:    "char-kael-vance",
		Type:  core.NoteTypeCharacter,
		Title: "Kael Vance",
		Body:  "Harbor watch captain.",
	})
	writeNoteFile(t, book1Dir, core.Note{
		ID:    "char-mira-vance",
		Type:  core.NoteTypeCharacter,
		Title: "Mira Vance",
		Body:  "Unrelated smuggler sharing the surname Vance.",
	})
	writeNoteFile(t, book2Dir, core.Note{
		ID:    "char-tomas-reed",
		Type:  core.NoteTypeCharacter,
		Title: "Tomas Reed",
		Body:  "Lighthouse keeper.",
	})

	chID := b1.Manifest.ChapterOrder[0]
	if _, err := b1.SaveChapter(chID, []core.Scene{
		{
			ID:          chID + "-s1",
			ChapterID:   chID,
			ChapterNum:  1,
			SceneInChap: 1,
			GlobalNum:   1,
			Paragraphs: []core.Paragraph{
				{
					Index:     0,
					HTML:      "<p>Kael Vance walked three miles north along the quay of Ironharbor.</p>",
					PlainText: "Kael Vance walked three miles north along the quay of Ironharbor.",
				},
			},
		},
	}); err != nil {
		t.Fatalf("SaveChapter book1: %v", err)
	}
	_ = b2

	if err := st.AddBook(book1Dir); err != nil {
		t.Fatalf("AddBook book1: %v", err)
	}
	if err := st.AddBook(book2Dir); err != nil {
		t.Fatalf("AddBook book2: %v", err)
	}
	return settingDir, book1Dir
}

func writeNoteFile(t *testing.T, root string, note core.Note) {
	t.Helper()
	raw, err := storage.RenderNoteMarkdown(note)
	if err != nil {
		t.Fatalf("RenderNoteMarkdown(%s): %v", note.ID, err)
	}
	target := filepath.Join(root, "notes", string(note.Type), note.ID+".md")
	if err := storage.WriteFileAtomic(target, raw, 0o640); err != nil {
		t.Fatalf("WriteFileAtomic(%s): %v", target, err)
	}
}

func TestMCPSettingAndNameReadTools(t *testing.T) {
	t.Parallel()
	settingDir, book1Dir := setupSettingMCPFixture(t)

	ctx := context.Background()
	srv, err := novel_mcp.NewServer(book1Dir, "test", core.WritePolicyAsk)
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	cs := connectInMemory(ctx, t, srv.MCPServer())
	defer cs.Close()

	// 1. setting_info (linked settings on active book)
	infoTxt := callToolOK(ctx, t, cs, "setting_info", map[string]any{})
	var infoOut struct {
		Settings []struct {
			ID    string   `json:"id"`
			Title string   `json:"title"`
			Tags  []string `json:"tags"`
			Books []struct {
				Title string `json:"title"`
			} `json:"books"`
		} `json:"settings"`
		Warnings []string `json:"warnings"`
	}
	mustUnmarshal(t, infoTxt, &infoOut)
	if len(infoOut.Settings) != 1 || infoOut.Settings[0].Title != "Sunken Coast" {
		t.Fatalf("unexpected setting_info output: %s", infoTxt)
	}
	if len(infoOut.Settings[0].Books) != 2 {
		t.Fatalf("expected 2 member books in setting_info, got %d", len(infoOut.Settings[0].Books))
	}

	// 2. setting_check (active book + setting_path)
	checkTxt := callToolOK(ctx, t, cs, "setting_check", map[string]any{"scan_prose": true})
	var checkReport setting.CheckReport
	mustUnmarshal(t, checkTxt, &checkReport)
	if checkReport.Summary.Total == 0 {
		t.Fatalf("expected setting_check findings (denylist + collision), got 0: %s", checkTxt)
	}
	settingCheckTxt := callToolOK(ctx, t, cs, "setting_check", map[string]any{"setting_path": settingDir})
	var settingReport setting.CheckReport
	mustUnmarshal(t, settingCheckTxt, &settingReport)
	if len(settingReport.Books) != 2 {
		t.Fatalf("expected 2 books in setting-level check, got %v", settingReport.Books)
	}

	// 3. setting_audit_dossier
	dossierTxt := callToolOK(ctx, t, cs, "setting_audit_dossier", map[string]any{"max_excerpts": 10})
	var dossier setting.AuditDossier
	mustUnmarshal(t, dossierTxt, &dossier)
	if len(dossier.EntityExcerpts) == 0 || !strings.Contains(dossier.Markdown, "Ironharbor") {
		t.Fatalf("expected Ironharbor excerpt in audit dossier: %s", dossierTxt)
	}

	// 4. names_list (filtered by character)
	listTxt := callToolOK(ctx, t, cs, "names_list", map[string]any{
		"setting_path": settingDir,
		"note_type":    "character",
	})
	var listOut struct {
		Entries []names.NameEntry `json:"entries"`
	}
	mustUnmarshal(t, listTxt, &listOut)
	if len(listOut.Entries) < 3 {
		t.Fatalf("expected >= 3 character entries across setting, got %d: %s", len(listOut.Entries), listTxt)
	}

	// 5. names_lookup
	lookupTxt := callToolOK(ctx, t, cs, "names_lookup", map[string]any{
		"query":        "Vance",
		"setting_path": settingDir,
	})
	var lookupOut struct {
		Matches []names.NameEntry `json:"matches"`
	}
	mustUnmarshal(t, lookupTxt, &lookupOut)
	if len(lookupOut.Matches) != 2 {
		t.Fatalf("expected 2 matches for Vance, got %d: %s", len(lookupOut.Matches), lookupTxt)
	}

	// 6. names_collisions
	colTxt := callToolOK(ctx, t, cs, "names_collisions", map[string]any{})
	var colOut struct {
		Collisions []names.Collision `json:"collisions"`
	}
	mustUnmarshal(t, colTxt, &colOut)
	if len(colOut.Collisions) == 0 {
		t.Fatalf("expected surname collision on Vance, got none: %s", colTxt)
	}

	// 7. denylist_check
	dlTxt := callToolOK(ctx, t, cs, "denylist_check", map[string]any{})
	var dlOut struct {
		Hits []names.DenylistHit `json:"hits"`
	}
	mustUnmarshal(t, dlTxt, &dlOut)
	if len(dlOut.Hits) == 0 || dlOut.Hits[0].Rule.ID != "no-kael" {
		t.Fatalf("expected no-kael denylist hit, got %s", dlTxt)
	}
}

func TestMCPSettingFixAndDenylistWritePolicies(t *testing.T) {
	t.Parallel()
	_, book1Dir := setupSettingMCPFixture(t)
	ctx := context.Background()

	// 1. comment-only policy:
	//    - setting_fix mode=plan allowed
	//    - setting_fix mode=comments allowed (files setting_drift comments)
	//    - setting_fix mode=apply blocked
	//    - denylist_manage action=list allowed; action=add/remove blocked
	srvCommentOnly, err := novel_mcp.NewServer(book1Dir, "test", core.WritePolicyCommentOnly)
	if err != nil {
		t.Fatalf("NewServer comment-only: %v", err)
	}
	srvCommentOnly.SetAuthor("Reviewer")
	csCO := connectInMemory(ctx, t, srvCommentOnly.MCPServer())
	defer csCO.Close()

	planTxt := callToolOK(ctx, t, csCO, "setting_fix", map[string]any{
		"mode":            "plan",
		"use_suggestions": true,
	})
	if !strings.Contains(planTxt, "Corin Vance") {
		t.Fatalf("expected suggested replacement 'Corin Vance' in plan: %s", planTxt)
	}

	cmtTxt := callToolOK(ctx, t, csCO, "setting_fix", map[string]any{
		"mode": "comments",
	})
	var cmtOut struct {
		CommentsWritten int `json:"commentsWritten"`
	}
	mustUnmarshal(t, cmtTxt, &cmtOut)
	if cmtOut.CommentsWritten == 0 {
		t.Fatalf("expected setting_drift comments written in comment-only mode: %s", cmtTxt)
	}
	projCheck, err := storage.OpenProject(book1Dir)
	if err != nil {
		t.Fatalf("OpenProject: %v", err)
	}
	allCmts, err := comments.LoadComments(projCheck)
	if err != nil {
		t.Fatalf("LoadComments: %v", err)
	}
	foundDrift := false
	for _, c := range allCmts {
		if c.Kind == "setting_drift" && c.Author == "Reviewer" {
			foundDrift = true
			break
		}
	}
	if !foundDrift {
		t.Fatalf("expected setting_drift comment authored by Reviewer, got %+v", allCmts)
	}

	// setting_fix apply must be blocked in comment-only mode.
	resApplyBlocked, err := csCO.CallTool(ctx, &sdkmcp.CallToolParams{
		Name: "setting_fix",
		Arguments: map[string]any{
			"mode": "apply",
			"renames": []map[string]any{
				{"from": "Kael Vance", "to": "Corin Vance", "entityId": "char-kael-vance"},
			},
		},
	})
	if err == nil && (resApplyBlocked == nil || !resApplyBlocked.IsError) {
		t.Fatalf("expected setting_fix apply to be blocked in comment-only mode")
	}

	// denylist_manage list allowed, add blocked in comment-only mode.
	callToolOK(ctx, t, csCO, "denylist_manage", map[string]any{"action": "list"})
	resAddBlocked, err := csCO.CallTool(ctx, &sdkmcp.CallToolParams{
		Name: "denylist_manage",
		Arguments: map[string]any{
			"action":  "add",
			"scope":   "book",
			"pattern": "Aldric",
			"rule_id": "no-aldric",
		},
	})
	if err == nil && (resAddBlocked == nil || !resAddBlocked.IsError) {
		t.Fatalf("expected denylist_manage add to be blocked in comment-only mode")
	}

	// 2. autonomous policy:
	//    - setting_fix mode=apply succeeds
	//    - denylist_manage add & remove succeed
	srvAuto, err := novel_mcp.NewServer(book1Dir, "test", core.WritePolicyAutonomous)
	if err != nil {
		t.Fatalf("NewServer autonomous: %v", err)
	}
	srvAuto.SetAuthor("Alice")
	csAuto := connectInMemory(ctx, t, srvAuto.MCPServer())
	defer csAuto.Close()

	applyTxt := callToolOK(ctx, t, csAuto, "setting_fix", map[string]any{
		"mode": "apply",
		"renames": []map[string]any{
			{"from": "Kael Vance", "to": "Corin Vance", "entityId": "char-kael-vance"},
		},
	})
	var applyOut struct {
		ApplyResult *setting.ApplyResult `json:"applyResult"`
	}
	mustUnmarshal(t, applyTxt, &applyOut)
	if applyOut.ApplyResult == nil ||
		applyOut.ApplyResult.AppliedRenames != 1 ||
		applyOut.ApplyResult.TotalReplacements == 0 {
		t.Fatalf("unexpected setting_fix apply result: %s", applyTxt)
	}

	addTxt := callToolOK(ctx, t, csAuto, "denylist_manage", map[string]any{
		"action":  "add",
		"scope":   "book",
		"rule_id": "no-aldric",
		"pattern": "Aldric",
		"match":   "token",
		"reason":  "Avoid trope",
		"suggest": []string{"Bram"},
	})
	if !strings.Contains(addTxt, "no-aldric") {
		t.Fatalf("expected no-aldric in denylist_manage add output: %s", addTxt)
	}

	rmTxt := callToolOK(ctx, t, csAuto, "denylist_manage", map[string]any{
		"action":  "remove",
		"scope":   "book",
		"rule_id": "no-aldric",
	})
	var rmOut struct {
		Removed int `json:"removed"`
	}
	mustUnmarshal(t, rmTxt, &rmOut)
	if rmOut.Removed != 1 {
		t.Fatalf("expected 1 removed rule, got %d: %s", rmOut.Removed, rmTxt)
	}
}

func TestMCPSettingBuildAddAndPromote(t *testing.T) {
	t.Parallel()
	base := t.TempDir()
	book1Dir := filepath.Join(base, "b1")
	book2Dir := filepath.Join(base, "b2")
	newSettingDir := filepath.Join(base, "built-setting")

	if _, err := storage.InitProject(book1Dir, "Book One", "Alice", core.ProseFormatNEOHTML); err != nil {
		t.Fatal(err)
	}
	if _, err := storage.InitProject(book2Dir, "Book Two", "Alice", core.ProseFormatNEOHTML); err != nil {
		t.Fatal(err)
	}
	writeNoteFile(t, book1Dir, core.Note{
		ID:    "loc-citadel",
		Type:  core.NoteTypeLocation,
		Title: "Glass Citadel",
		Body:  "Seat of the council.",
	})
	writeNoteFile(t, book2Dir, core.Note{
		ID:    "loc-citadel",
		Type:  core.NoteTypeLocation,
		Title: "Glass Citadel",
		Body:  "Seat of the council.",
	})

	ctx := context.Background()
	srv, err := novel_mcp.NewServer(book1Dir, "test", core.WritePolicyAutonomous)
	if err != nil {
		t.Fatal(err)
	}
	cs := connectInMemory(ctx, t, srv.MCPServer())
	defer cs.Close()

	buildTxt := callToolOK(ctx, t, cs, "setting_build", map[string]any{
		"setting_path": newSettingDir,
		"title":        "Glass Empire",
		"description":  "Shared world",
		"tags":         []string{"fantasy"},
		"from_paths":   []string{book1Dir},
	})
	var buildReport setting.BuildReport
	mustUnmarshal(t, buildTxt, &buildReport)
	if len(buildReport.MemberBooks) != 1 {
		t.Fatalf("expected 1 member book after setting_build, got %v", buildReport.MemberBooks)
	}

	addTxt := callToolOK(ctx, t, cs, "setting_add", map[string]any{
		"setting_path": newSettingDir,
		"target_path":  book2Dir,
	})
	var addOut struct {
		AddedBooks  []string             `json:"addedBooks"`
		CheckReport *setting.CheckReport `json:"checkReport"`
	}
	mustUnmarshal(t, addTxt, &addOut)
	if len(addOut.AddedBooks) != 1 || addOut.CheckReport == nil {
		t.Fatalf("unexpected setting_add output: %s", addTxt)
	}

	dryTxt := callToolOK(ctx, t, cs, "setting_promote", map[string]any{
		"setting_path": newSettingDir,
		"shared_only":  true,
		"dry_run":      true,
	})
	var dryRes setting.PromoteResult
	mustUnmarshal(t, dryTxt, &dryRes)
	if !dryRes.DryRun || dryRes.PromotedCount != 1 {
		t.Fatalf("expected dry_run promotedCount=1, got %+v", dryRes)
	}

	promTxt := callToolOK(ctx, t, cs, "setting_promote", map[string]any{
		"setting_path":  newSettingDir,
		"shared_only":   true,
		"keep_overlays": true,
	})
	var promRes setting.PromoteResult
	mustUnmarshal(t, promTxt, &promRes)
	if promRes.DryRun || promRes.PromotedCount != 1 {
		t.Fatalf("expected real promotedCount=1, got %+v", promRes)
	}
}
