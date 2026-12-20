package mcp_test

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/darkliquid/novel/pkg/core"
	novel_mcp "github.com/darkliquid/novel/pkg/mcp"
	"github.com/darkliquid/novel/pkg/storage"
)

type expectedToolHints struct {
	readOnly    bool
	destructive bool
	idempotent  bool
	openWorld   bool
}

func TestMCPToolAnnotationsCompleteAndValid(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "annotations-novel")
	if _, err := storage.InitProject(dir, "Annotations Book", "Tester", core.ProseFormatNEOHTML); err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()
	srv, err := novel_mcp.NewServer(dir, "test", core.WritePolicyAutonomous)
	if err != nil {
		t.Fatal(err)
	}
	cs := connectInMemory(ctx, t, srv.MCPServer())
	defer cs.Close()

	listRes, err := cs.ListTools(ctx, nil)
	if err != nil {
		t.Fatalf("ListTools failed: %v", err)
	}

	ro := expectedToolHints{readOnly: true, destructive: false, idempotent: true, openWorld: false}
	expected := map[string]expectedToolHints{
		// Read-only tools (33).
		"project_overview":      ro,
		"read_chapter":          ro,
		"read_scene":            ro,
		"scene_beats":           ro,
		"list_notes":            ro,
		"read_note":             ro,
		"search_hybrid":         ro,
		"get_drafting_context":  ro,
		"get_stats":             ro,
		"get_granular_stats":    ro,
		"compare_stats":         ro,
		"lint_prose":            ro,
		"forensic_lint":         ro,
		"audit_project":         ro,
		"list_comments":         ro,
		"get_review_tags":       ro,
		"visualize_graph":       ro,
		"assemble_asset_prompt": ro,
		"list_snapshots":        ro,
		"series_overview":       ro,
		"series_search":         ro,
		"series_stats":          ro,
		"get_attribution":       ro,
		"studio_status":         ro,
		"setting_info":          ro,
		"setting_check":         ro,
		"setting_audit_dossier": ro,
		"names_list":            ro,
		"names_lookup":          ro,
		"names_collisions":      ro,
		"denylist_check":        ro,
		"matter_list":           ro,
		"matter_read":           ro,

		// Mutating / state-changing tools (26).
		"studio_focus":    {readOnly: false, destructive: false, idempotent: true, openWorld: false},
		"setting_build":   {readOnly: false, destructive: false, idempotent: true, openWorld: false},
		"setting_add":     {readOnly: false, destructive: false, idempotent: true, openWorld: false},
		"setting_promote": {readOnly: false, destructive: true, idempotent: false, openWorld: false},
		"setting_fix":     {readOnly: false, destructive: true, idempotent: false, openWorld: false},
		"denylist_manage": {readOnly: false, destructive: true, idempotent: false, openWorld: false},
		"add_comment":     {readOnly: false, destructive: false, idempotent: false, openWorld: false},
		"resolve_comment": {
			readOnly: false, destructive: false, idempotent: true, openWorld: false,
		},
		"apply_comment_suggestion": {
			readOnly: false, destructive: true, idempotent: false, openWorld: false,
		},
		"set_review_tag":      {readOnly: false, destructive: false, idempotent: true, openWorld: false},
		"write_scene":         {readOnly: false, destructive: true, idempotent: false, openWorld: false},
		"replace_passage":     {readOnly: false, destructive: true, idempotent: false, openWorld: false},
		"set_scene_sheet":     {readOnly: false, destructive: false, idempotent: true, openWorld: false},
		"create_chapter":      {readOnly: false, destructive: false, idempotent: false, openWorld: false},
		"upsert_note":         {readOnly: false, destructive: true, idempotent: true, openWorld: false},
		"derive_bible":        {readOnly: false, destructive: false, idempotent: true, openWorld: false},
		"link_entities":       {readOnly: false, destructive: false, idempotent: true, openWorld: false},
		"assign_outline_beat": {readOnly: false, destructive: false, idempotent: true, openWorld: false},
		"create_snapshot":     {readOnly: false, destructive: false, idempotent: false, openWorld: false},
		"stamp_attribution":   {readOnly: false, destructive: false, idempotent: true, openWorld: false},
		"sync_project":        {readOnly: false, destructive: true, idempotent: false, openWorld: true},
		"acquire_lock":        {readOnly: false, destructive: false, idempotent: false, openWorld: false},
		"release_lock":        {readOnly: false, destructive: false, idempotent: true, openWorld: false},
		"matter_upsert":       {readOnly: false, destructive: true, idempotent: true, openWorld: false},
		"matter_delete":       {readOnly: false, destructive: true, idempotent: false, openWorld: false},
		"chapter_epigraph":    {readOnly: false, destructive: true, idempotent: true, openWorld: false},
	}

	if len(listRes.Tools) != len(expected) {
		t.Fatalf("expected %d registered tools, got %d", len(expected), len(listRes.Tools))
	}

	seen := make(map[string]bool, len(listRes.Tools))
	for _, tool := range listRes.Tools {
		seen[tool.Name] = true
		want, ok := expected[tool.Name]
		if !ok {
			t.Errorf("unexpected tool %q missing from expected annotations table", tool.Name)
			continue
		}
		if tool.Annotations == nil {
			t.Errorf("tool %q has nil Annotations", tool.Name)
			continue
		}
		if tool.Annotations.DestructiveHint == nil {
			t.Errorf("tool %q missing DestructiveHint pointer", tool.Name)
			continue
		}
		if tool.Annotations.OpenWorldHint == nil {
			t.Errorf("tool %q missing OpenWorldHint pointer", tool.Name)
			continue
		}
		if tool.Annotations.ReadOnlyHint != want.readOnly ||
			*tool.Annotations.DestructiveHint != want.destructive ||
			tool.Annotations.IdempotentHint != want.idempotent ||
			*tool.Annotations.OpenWorldHint != want.openWorld {
			t.Errorf(
				"tool %q hints mismatch: got (ro=%v, dest=%v, idemp=%v, ow=%v), want %+v",
				tool.Name,
				tool.Annotations.ReadOnlyHint,
				*tool.Annotations.DestructiveHint,
				tool.Annotations.IdempotentHint,
				*tool.Annotations.OpenWorldHint,
				want,
			)
		}

		// Verify wire JSON explicitly includes all four hints as concrete booleans.
		raw, mErr := json.Marshal(tool.Annotations)
		if mErr != nil {
			t.Errorf("marshal annotations for %q: %v", tool.Name, mErr)
			continue
		}
		var wire map[string]any
		if uErr := json.Unmarshal(raw, &wire); uErr != nil {
			t.Errorf("unmarshal annotations for %q: %v", tool.Name, uErr)
			continue
		}
		for _, key := range []string{"readOnlyHint", "destructiveHint", "idempotentHint", "openWorldHint"} {
			v, exists := wire[key]
			if !exists {
				t.Errorf("tool %q wire JSON missing key %q: %s", tool.Name, key, string(raw))
				continue
			}
			if _, isBool := v.(bool); !isBool {
				t.Errorf("tool %q wire JSON key %q is non-bool %T: %s", tool.Name, key, v, string(raw))
			}
		}
	}

	for name := range expected {
		if !seen[name] {
			t.Errorf("expected tool %q was not returned by ListTools", name)
		}
	}
}

func TestMCPReadAndProseTools(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "prose-tools")
	if _, err := storage.InitProject(dir, "Prose Tools Book", "Alice", core.ProseFormatNEOHTML); err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()
	srv, err := novel_mcp.NewServer(dir, "test", core.WritePolicyAutonomous)
	if err != nil {
		t.Fatal(err)
	}
	cs := connectInMemory(ctx, t, srv.MCPServer())
	defer cs.Close()

	// Seed Scene 1 prose.
	callToolOK(ctx, t, cs, "write_scene", map[string]any{
		"scene":    "1",
		"markdown": "Elena crossed the iron bridge at dusk.\n\nCold fog clung to the lantern posts.",
	})

	// create_chapter + write_scene in Scene 2.
	ch2Txt := callToolOK(ctx, t, cs, "create_chapter", map[string]any{"title": "Chapter Two"})
	var ch2Out struct {
		ChapterID string `json:"chapterId"`
	}
	mustUnmarshal(t, ch2Txt, &ch2Out)
	if ch2Out.ChapterID == "" {
		t.Fatalf("expected non-empty chapterId from create_chapter: %s", ch2Txt)
	}
	callToolOK(ctx, t, cs, "write_scene", map[string]any{
		"scene":    "2",
		"markdown": "Marcus waited beside the harbor bell.",
	})

	// read_chapter returns ETag/contentHash and scenes.
	rcTxt := callToolOK(ctx, t, cs, "read_chapter", map[string]any{"chapter": "1"})
	var rcOut struct {
		Chapter core.Chapter `json:"chapter"`
	}
	mustUnmarshal(t, rcTxt, &rcOut)
	if rcOut.Chapter.ContentHash == "" || len(rcOut.Chapter.Scenes) == 0 {
		t.Fatalf("unexpected read_chapter output: %s", rcTxt)
	}

	// read_scene with range "1-2".
	rsTxt := callToolOK(ctx, t, cs, "read_scene", map[string]any{"scenes": "1-2"})
	var rsOut struct {
		Scenes []core.Scene `json:"scenes"`
	}
	mustUnmarshal(t, rsTxt, &rsOut)
	if len(rsOut.Scenes) != 2 {
		t.Fatalf("expected 2 scenes from read_scene range 1-2, got %d", len(rsOut.Scenes))
	}

	// set_scene_sheet populates dramaturgy metadata.
	sheetTxt := callToolOK(ctx, t, cs, "set_scene_sheet", map[string]any{
		"scene":    "1",
		"title":    "Bridge Crossing",
		"pov":      "Elena",
		"goal":     "Reach the north gate before curfew",
		"conflict": "Fog hides the watch patrols",
		"polarity": "+/-",
	})
	if !strings.Contains(sheetTxt, "Bridge Crossing") || !strings.Contains(sheetTxt, "Elena") {
		t.Fatalf("unexpected set_scene_sheet output: %s", sheetTxt)
	}

	// replace_passage using expectedHash from read_chapter.
	repTxt := callToolOK(ctx, t, cs, "replace_passage", map[string]any{
		"scene":        "1",
		"quote":        "iron bridge",
		"replacement":  "stone viaduct",
		"expectedHash": rcOut.Chapter.ContentHash,
	})
	var repOut struct {
		ContentHash string `json:"contentHash"`
	}
	mustUnmarshal(t, repTxt, &repOut)
	if repOut.ContentHash == "" || repOut.ContentHash == rcOut.Chapter.ContentHash {
		t.Fatalf("expected updated contentHash after replace_passage: %s", repTxt)
	}

	// get_drafting_context assembles sheet + previous tail for scene 2.
	ctxTxt := callToolOK(ctx, t, cs, "get_drafting_context", map[string]any{"scene": "2"})
	if !strings.Contains(ctxTxt, "stone viaduct") {
		t.Fatalf("expected previous scene tail in get_drafting_context: %s", ctxTxt)
	}

	// get_stats returns project metrics.
	statsTxt := callToolOK(ctx, t, cs, "get_stats", nil)
	if !strings.Contains(statsTxt, "wordCount") && !strings.Contains(statsTxt, "totalWords") {
		t.Fatalf("unexpected get_stats output: %s", statsTxt)
	}

	// audit_project returns hygiene report.
	auditTxt := callToolOK(ctx, t, cs, "audit_project", nil)
	if !strings.Contains(auditTxt, "issues") {
		t.Fatalf("unexpected audit_project output: %s", auditTxt)
	}

	// forensic_lint returns deterministic quantitative scorecard and dossiers.
	forensicTxt := callToolOK(ctx, t, cs, "forensic_lint", map[string]any{
		"lang": "en",
	})
	if !strings.Contains(forensicTxt, "participial_tails") || !strings.Contains(forensicTxt, "semanticChecklist") {
		t.Fatalf("unexpected forensic_lint output: %s", forensicTxt)
	}

	// create_snapshot + list_snapshots.
	callToolOK(ctx, t, cs, "create_snapshot", map[string]any{"kind": "m"})
	snapsTxt := callToolOK(ctx, t, cs, "list_snapshots", nil)
	var snapsOut struct {
		Snapshots []struct {
			Name string `json:"name"`
		} `json:"snapshots"`
	}
	mustUnmarshal(t, snapsTxt, &snapsOut)
	if len(snapsOut.Snapshots) == 0 {
		t.Fatalf("expected at least 1 snapshot in list_snapshots: %s", snapsTxt)
	}
}

func TestMCPBibleOutlineAndAssetTools(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "bible-tools")
	if _, err := storage.InitProject(dir, "Bible Tools Book", "Alice", core.ProseFormatNEOHTML); err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()
	srv, err := novel_mcp.NewServer(dir, "test", core.WritePolicyAutonomous)
	if err != nil {
		t.Fatal(err)
	}
	cs := connectInMemory(ctx, t, srv.MCPServer())
	defer cs.Close()

	// upsert_note for a character and a location.
	charTxt := callToolOK(ctx, t, cs, "upsert_note", map[string]any{
		"id":      "elena",
		"type":    "character",
		"title":   "Elena Vance",
		"aliases": []string{"Elena"},
		"fields": map[string]string{
			"appearance": "silver braid, weathered navy coat, brass compass",
		},
		"body": "Cartographer investigating the flooded harbor.",
	})
	if !strings.Contains(charTxt, "Elena Vance") {
		t.Fatalf("unexpected upsert_note output: %s", charTxt)
	}
	callToolOK(ctx, t, cs, "upsert_note", map[string]any{
		"id":    "north-pier",
		"type":  "location",
		"title": "North Pier",
		"body":  "Salt-crusted stone breakwater lined with sodium lamps.",
	})

	// list_notes filtered by type.
	notesTxt := callToolOK(ctx, t, cs, "list_notes", map[string]any{"type": "character"})
	var notesOut struct {
		Notes []core.Note `json:"notes"`
	}
	mustUnmarshal(t, notesTxt, &notesOut)
	if len(notesOut.Notes) != 1 || notesOut.Notes[0].ID != "elena" {
		t.Fatalf("expected 1 character note elena from list_notes, got %+v", notesOut.Notes)
	}

	// link_entities creates an edge between elena and north-pier.
	edgeTxt := callToolOK(ctx, t, cs, "link_entities", map[string]any{
		"from":     "elena",
		"to":       "north-pier",
		"category": "location",
		"label":    "frequents",
	})
	if !strings.Contains(edgeTxt, "frequents") {
		t.Fatalf("unexpected link_entities output: %s", edgeTxt)
	}

	// read_note returns the note and its connected edge.
	rnTxt := callToolOK(ctx, t, cs, "read_note", map[string]any{"note": "elena"})
	var rnOut struct {
		Note  core.Note   `json:"note"`
		Edges []core.Edge `json:"edges"`
	}
	mustUnmarshal(t, rnTxt, &rnOut)
	if rnOut.Note.ID != "elena" || len(rnOut.Edges) != 1 {
		t.Fatalf("expected elena note with 1 edge from read_note, got %+v", rnOut)
	}

	// visualize_graph in both dot and mermaid formats.
	dotTxt := callToolOK(ctx, t, cs, "visualize_graph", map[string]any{"format": "dot"})
	if !strings.Contains(dotTxt, "digraph") || !strings.Contains(dotTxt, "Elena Vance") {
		t.Fatalf("unexpected dot visualize_graph output: %s", dotTxt)
	}
	mmdTxt := callToolOK(ctx, t, cs, "visualize_graph", map[string]any{"format": "mermaid"})
	if !strings.Contains(mmdTxt, "flowchart") || !strings.Contains(mmdTxt, "Elena Vance") {
		t.Fatalf("unexpected mermaid visualize_graph output: %s", mmdTxt)
	}

	// assign_outline_beat places scene 1 into a three-act beat.
	rcTxt := callToolOK(ctx, t, cs, "read_chapter", map[string]any{"chapter": "1"})
	var rcOut struct {
		Chapter core.Chapter `json:"chapter"`
	}
	mustUnmarshal(t, rcTxt, &rcOut)
	sceneID := rcOut.Chapter.Scenes[0].ID

	beatTxt := callToolOK(ctx, t, cs, "assign_outline_beat", map[string]any{
		"framework": "three-act",
		"sceneId":   sceneID,
		"beatId":    "act1-setup",
	})
	if !strings.Contains(beatTxt, sceneID) || !strings.Contains(beatTxt, "act1-setup") {
		t.Fatalf("unexpected assign_outline_beat output: %s", beatTxt)
	}

	// assemble_asset_prompt generates prompt bundle for elena.
	promptTxt := callToolOK(ctx, t, cs, "assemble_asset_prompt", map[string]any{
		"target": "elena",
		"slot":   "portrait",
		"extra":  "chiaroscuro rain lighting",
	})
	if !strings.Contains(promptTxt, "Elena Vance") || !strings.Contains(promptTxt, "chiaroscuro") {
		t.Fatalf("unexpected assemble_asset_prompt output: %s", promptTxt)
	}
}

func TestMCPCommentResolutionAndSuggestionTools(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "comments-tools")
	if _, err := storage.InitProject(dir, "Comments Book", "Alice", core.ProseFormatNEOHTML); err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()
	srv, err := novel_mcp.NewServer(dir, "test", core.WritePolicyAutonomous)
	if err != nil {
		t.Fatal(err)
	}
	cs := connectInMemory(ctx, t, srv.MCPServer())
	defer cs.Close()

	writeTxt := callToolOK(ctx, t, cs, "write_scene", map[string]any{
		"scene":    "1",
		"markdown": "The old lantern flickered very dimly in the storm.",
	})
	var wOut struct {
		SceneID string `json:"sceneId"`
	}
	mustUnmarshal(t, writeTxt, &wOut)

	// add_comment with quote + suggestedReplacement.
	c1Txt := callToolOK(ctx, t, cs, "add_comment", map[string]any{
		"scope":                "scene",
		"targetId":             wOut.SceneID,
		"sceneNum":             1,
		"quote":                "very dimly",
		"kind":                 "line_edit",
		"body":                 "Cut adverb.",
		"suggestedReplacement": "faintly",
	})
	var c1 core.Comment
	mustUnmarshal(t, c1Txt, &c1)

	// add_comment for resolve_comment check.
	c2Txt := callToolOK(ctx, t, cs, "add_comment", map[string]any{
		"scope": "book",
		"kind":  "question",
		"body":  "Confirm harbor tide schedule.",
	})
	var c2 core.Comment
	mustUnmarshal(t, c2Txt, &c2)

	// list_comments returns open comments.
	lcTxt := callToolOK(ctx, t, cs, "list_comments", map[string]any{"status": "open"})
	var lcOut struct {
		Comments []core.Comment `json:"comments"`
	}
	mustUnmarshal(t, lcTxt, &lcOut)
	if len(lcOut.Comments) != 2 {
		t.Fatalf("expected 2 open comments from list_comments, got %d", len(lcOut.Comments))
	}

	// apply_comment_suggestion updates chapter prose and resolves c1.
	appTxt := callToolOK(ctx, t, cs, "apply_comment_suggestion", map[string]any{"commentId": c1.ID})
	var appOut core.Comment
	mustUnmarshal(t, appTxt, &appOut)
	if appOut.Status != core.CommentResolved {
		t.Fatalf("expected resolved status after apply_comment_suggestion, got %s", appOut.Status)
	}
	scTxt := callToolOK(ctx, t, cs, "read_scene", map[string]any{"scenes": "1"})
	if !strings.Contains(scTxt, "faintly") {
		t.Fatalf("expected replacement applied in scene prose: %s", scTxt)
	}

	// resolve_comment transitions c2 status.
	resTxt := callToolOK(ctx, t, cs, "resolve_comment", map[string]any{
		"commentId": c2.ID,
		"status":    "wontfix",
	})
	var resOut core.Comment
	mustUnmarshal(t, resTxt, &resOut)
	if resOut.Status != core.CommentWontFix {
		t.Fatalf("expected wontfix status from resolve_comment, got %s", resOut.Status)
	}
}

func TestMCPAttributionLocksAndSyncTools(t *testing.T) {
	t.Parallel()
	base := t.TempDir()
	dir := filepath.Join(base, "sync-novel")
	hubDir := filepath.Join(base, "sync-hub")
	if _, err := storage.InitProject(dir, "Sync Book", "Alice", core.ProseFormatNEOHTML); err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()
	srv, err := novel_mcp.NewServer(dir, "test", core.WritePolicyAutonomous)
	if err != nil {
		t.Fatal(err)
	}
	srv.SetAuthor("Alice")
	cs := connectInMemory(ctx, t, srv.MCPServer())
	defer cs.Close()

	callToolOK(ctx, t, cs, "write_scene", map[string]any{
		"scene":    "1",
		"markdown": "Waves hammered the timber seawall all night.",
	})

	// stamp_attribution stamps all sentences under human mode.
	stampTxt := callToolOK(ctx, t, cs, "stamp_attribution", map[string]any{
		"mode":   "human",
		"author": "Alice",
	})
	var stampOut struct {
		StampedSentences int    `json:"stampedSentences"`
		Mode             string `json:"mode"`
	}
	mustUnmarshal(t, stampTxt, &stampOut)
	if stampOut.StampedSentences == 0 || stampOut.Mode != "human" {
		t.Fatalf("unexpected stamp_attribution output: %s", stampTxt)
	}

	// acquire_lock acquires a lease and rejects a competing owner.
	acqTxt := callToolOK(ctx, t, cs, "acquire_lock", map[string]any{
		"resource":   "chapter:ch-1",
		"owner":      "agent-a",
		"ttlSeconds": 60,
	})
	var lease struct {
		Token string `json:"token"`
		Owner string `json:"owner"`
	}
	mustUnmarshal(t, acqTxt, &lease)
	if lease.Token == "" || lease.Owner != "agent-a" {
		t.Fatalf("unexpected acquire_lock output: %s", acqTxt)
	}
	conflictRes, conflictErr := cs.CallTool(ctx, &sdkmcp.CallToolParams{
		Name: "acquire_lock",
		Arguments: map[string]any{
			"resource": "chapter:ch-1",
			"owner":    "agent-b",
		},
	})
	if conflictErr == nil && (conflictRes == nil || !conflictRes.IsError) {
		t.Fatalf("expected competing acquire_lock to fail")
	}

	// release_lock frees the lease and is idempotent on repeat call.
	relTxt := callToolOK(ctx, t, cs, "release_lock", map[string]any{
		"resource": "chapter:ch-1",
		"token":    lease.Token,
	})
	if !strings.Contains(relTxt, `"released":true`) {
		t.Fatalf("unexpected release_lock output: %s", relTxt)
	}
	callToolOK(ctx, t, cs, "release_lock", map[string]any{
		"resource": "chapter:ch-1",
		"token":    lease.Token,
	})

	// sync_project succeeds against a shared-folder hub in autonomous mode.
	syncTxt := callToolOK(ctx, t, cs, "sync_project", map[string]any{
		"hubPath": hubDir,
		"author":  "Alice",
	})
	if !strings.Contains(syncTxt, `"transport":"hub"`) {
		t.Fatalf("unexpected sync_project output: %s", syncTxt)
	}

	// sync_project is blocked under comment-only write policy.
	srvBlocked, err := novel_mcp.NewServer(dir, "test", core.WritePolicyCommentOnly)
	if err != nil {
		t.Fatal(err)
	}
	csBlocked := connectInMemory(ctx, t, srvBlocked.MCPServer())
	defer csBlocked.Close()
	blockedRes, blockedErr := csBlocked.CallTool(ctx, &sdkmcp.CallToolParams{
		Name:      "sync_project",
		Arguments: map[string]any{"hubPath": hubDir},
	})
	if blockedErr == nil && (blockedRes == nil || !blockedRes.IsError) {
		t.Fatalf("expected sync_project to be blocked in comment-only mode")
	}
}

func callToolOK(
	ctx context.Context,
	t *testing.T,
	cs *sdkmcp.ClientSession,
	name string,
	args map[string]any,
) string {
	t.Helper()
	res, err := cs.CallTool(ctx, &sdkmcp.CallToolParams{
		Name:      name,
		Arguments: args,
	})
	if err != nil || res == nil || res.IsError || len(res.Content) == 0 {
		t.Fatalf("tool %s failed: err=%v res=%+v", name, err, res)
	}
	tc, ok := res.Content[0].(*sdkmcp.TextContent)
	if !ok {
		t.Fatalf("tool %s returned non-text content: %T", name, res.Content[0])
	}
	return tc.Text
}

func mustUnmarshal(t *testing.T, raw string, dst any) {
	t.Helper()
	if err := json.Unmarshal([]byte(raw), dst); err != nil {
		t.Fatalf("json.Unmarshal failed: %v\nraw: %s", err, raw)
	}
}

func TestMCPSceneBeats(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "beats-novel")
	if _, err := storage.InitProject(dir, "Beats Book", "Tester", core.ProseFormatNEOHTML); err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()
	srv, err := novel_mcp.NewServer(dir, "test", core.WritePolicyAutonomous)
	if err != nil {
		t.Fatal(err)
	}
	cs := connectInMemory(ctx, t, srv.MCPServer())
	defer cs.Close()

	callToolOK(ctx, t, cs, "upsert_note", map[string]any{
		"id":    "mara",
		"type":  "character",
		"title": "Mara Vance",
		"aliases": []string{
			"Mara",
		},
		"body": "Investigator at North Pier.",
	})
	callToolOK(ctx, t, cs, "write_scene", map[string]any{
		"scene": "1",
		"markdown": "Mara Vance stepped onto the wet pier and unlocked the rusted gate.\n\n" +
			"\"Stay behind me,\" Mara whispered.",
		"mode": "replace",
	})

	raw := callToolOK(ctx, t, cs, "scene_beats", map[string]any{"scene": "1"})
	var out struct {
		SceneID    string `json:"sceneId"`
		GlobalNum  int    `json:"globalNum"`
		ChapterID  string `json:"chapterId"`
		Paragraphs []struct {
			ParagraphIndex int      `json:"paragraphIndex"`
			Beats          []string `json:"beats"`
			OneLiner       string   `json:"oneLiner"`
			Source         string   `json:"source"`
			Entities       []string `json:"entities"`
		} `json:"paragraphs"`
	}
	mustUnmarshal(t, raw, &out)
	if out.GlobalNum != 1 || out.SceneID == "" || out.ChapterID == "" {
		t.Fatalf("unexpected scene_beats metadata: %+v", out)
	}
	if len(out.Paragraphs) != 2 {
		t.Fatalf("expected 2 beat paragraphs, got %d (%+v)", len(out.Paragraphs), out.Paragraphs)
	}
	if len(out.Paragraphs[0].Beats) == 0 || len(out.Paragraphs[1].Beats) == 0 {
		t.Fatalf("expected non-empty beats in both paragraphs: %+v", out.Paragraphs)
	}
	if out.Paragraphs[0].Source != "heuristic" || out.Paragraphs[0].OneLiner == "" {
		t.Fatalf("expected heuristic source and oneLiner: %+v", out.Paragraphs[0])
	}
	if len(out.Paragraphs[0].Entities) == 0 || out.Paragraphs[0].Entities[0] != "Mara Vance" {
		t.Fatalf("expected Mara Vance entity in paragraph 0, got %+v", out.Paragraphs[0].Entities)
	}

	// Single-paragraph MCP filter.
	rawOne := callToolOK(ctx, t, cs, "scene_beats", map[string]any{"scene": "1", "paragraphIndex": 1})
	var oneOut struct {
		Paragraphs []struct {
			ParagraphIndex int      `json:"paragraphIndex"`
			Beats          []string `json:"beats"`
			Source         string   `json:"source"`
		} `json:"paragraphs"`
	}
	mustUnmarshal(t, rawOne, &oneOut)
	if len(oneOut.Paragraphs) != 1 || oneOut.Paragraphs[0].ParagraphIndex != 1 {
		t.Fatalf("expected only paragraphIndex 1, got %+v", oneOut.Paragraphs)
	}
}
