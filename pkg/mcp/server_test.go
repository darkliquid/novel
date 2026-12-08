package mcp_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/darkliquid/novel/pkg/core"
	novel_mcp "github.com/darkliquid/novel/pkg/mcp"
	"github.com/darkliquid/novel/pkg/series"
	"github.com/darkliquid/novel/pkg/storage"
	"github.com/darkliquid/novel/pkg/studiocore"
)

func TestMCPWritePoliciesAndMutations(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "mcp-novel")
	if _, err := storage.InitProject(dir, "MCP Test", "Tester", core.ProseFormatNEOHTML); err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()

	// 1. Test comment-only policy: allows add_comment, blocks write_scene.
	srvCommentOnly, err := novel_mcp.NewServer(dir, "test", core.WritePolicyCommentOnly)
	if err != nil {
		t.Fatal(err)
	}
	cs1 := connectInMemory(ctx, t, srvCommentOnly.MCPServer())
	defer cs1.Close()

	resCmt, err := cs1.CallTool(ctx, &sdkmcp.CallToolParams{
		Name: "add_comment",
		Arguments: map[string]any{
			"scope": "book",
			"kind":  "todo",
			"body":  "Tighten Act 1 pacing.",
		},
	})
	if err != nil || resCmt.IsError {
		t.Fatalf("expected add_comment allowed in comment-only mode: err=%v res=%+v", err, resCmt)
	}

	resWriteBlocked, err := cs1.CallTool(ctx, &sdkmcp.CallToolParams{
		Name: "write_scene",
		Arguments: map[string]any{
			"scene":    "1",
			"markdown": "Should be blocked.",
		},
	})
	if err == nil && (resWriteBlocked == nil || !resWriteBlocked.IsError) {
		t.Fatalf("expected write_scene blocked in comment-only mode")
	}

	// 2. Test autonomous policy: write_scene, search_hybrid, and project_overview.
	srvAuto, err := novel_mcp.NewServer(dir, "test", core.WritePolicyAutonomous)
	if err != nil {
		t.Fatal(err)
	}
	srvAuto.SetAuthor("Alice")
	cs2 := connectInMemory(ctx, t, srvAuto.MCPServer())
	defer cs2.Close()

	resWrite, err := cs2.CallTool(ctx, &sdkmcp.CallToolParams{
		Name: "write_scene",
		Arguments: map[string]any{
			"scene":    "1",
			"markdown": "Brandon stepped onto the wet pier under orange sodium lamps.\n\nA gull shrieked overhead.",
			"mode":     "replace",
		},
	})
	if err != nil || resWrite.IsError {
		t.Fatalf("write_scene failed: err=%v res=%+v", err, resWrite)
	}

	resSearch, err := cs2.CallTool(ctx, &sdkmcp.CallToolParams{
		Name:      "search_hybrid",
		Arguments: map[string]any{"query": "sodium lamps"},
	})
	if err != nil || resSearch.IsError {
		t.Fatalf("search_hybrid failed: err=%v res=%+v", err, resSearch)
	}
	txt := resSearch.Content[0].(*sdkmcp.TextContent).Text
	if !strings.Contains(txt, "wet pier") {
		t.Fatalf("expected search hit in output: %s", txt)
	}

	resOver, err := cs2.CallTool(ctx, &sdkmcp.CallToolParams{Name: "project_overview"})
	if err != nil || resOver.IsError {
		t.Fatalf("project_overview failed: %v", err)
	}
	var ov struct {
		TotalWords   int    `json:"totalWords"`
		ActiveAuthor string `json:"activeAuthor"`
	}
	_ = json.Unmarshal([]byte(resOver.Content[0].(*sdkmcp.TextContent).Text), &ov)
	if ov.TotalWords == 0 || ov.ActiveAuthor != "Alice" {
		t.Fatalf("expected non-zero totalWords and activeAuthor=Alice in overview, got %+v", ov)
	}
	if initRes := cs2.InitializeResult(); initRes == nil || !strings.Contains(initRes.Instructions, "sync_project") {
		t.Fatalf("expected handshake instructions covering sync_project, got %+v", initRes)
	}

	// 3. Test derive_bible, get_granular_stats (CSV), and compare_stats (trajectory & snapshot diff).
	resWrite2, err := cs2.CallTool(ctx, &sdkmcp.CallToolParams{
		Name: "write_scene",
		Arguments: map[string]any{
			"scene":    "1",
			"markdown": "Brandon stepped onto North Pier under sodium lamps. \"Hold still,\" Brandon whispered to Mira.",
			"mode":     "append",
		},
	})
	if err != nil || resWrite2.IsError {
		t.Fatalf("append write_scene failed: err=%v res=%+v", err, resWrite2)
	}

	resDerive, err := cs2.CallTool(ctx, &sdkmcp.CallToolParams{
		Name:      "derive_bible",
		Arguments: map[string]any{"minMentions": 2, "populateSheets": true},
	})
	if err != nil || resDerive.IsError {
		t.Fatalf("derive_bible failed: err=%v res=%+v", err, resDerive)
	}
	if !strings.Contains(resDerive.Content[0].(*sdkmcp.TextContent).Text, "Brandon") {
		t.Fatalf("expected Brandon in derived Bible output: %s", resDerive.Content[0].(*sdkmcp.TextContent).Text)
	}

	resGran, err := cs2.CallTool(ctx, &sdkmcp.CallToolParams{
		Name:      "get_granular_stats",
		Arguments: map[string]any{"granularity": "chapter", "format": "csv"},
	})
	if err != nil || resGran.IsError {
		t.Fatalf("get_granular_stats failed: err=%v res=%+v", err, resGran)
	}
	if !strings.Contains(resGran.Content[0].(*sdkmcp.TextContent).Text, "word_count") {
		t.Fatalf("expected CSV header in get_granular_stats output")
	}

	resSnap, err := cs2.CallTool(ctx, &sdkmcp.CallToolParams{
		Name:      "create_snapshot",
		Arguments: map[string]any{"kind": "m"},
	})
	if err != nil || resSnap.IsError {
		t.Fatalf("create_snapshot failed: err=%v res=%+v", err, resSnap)
	}

	resCmp, err := cs2.CallTool(ctx, &sdkmcp.CallToolParams{
		Name:      "compare_stats",
		Arguments: map[string]any{"mode": "version", "fromRef": "latest", "toRef": "working", "granularity": "chapter"},
	})
	if err != nil || resCmp.IsError {
		t.Fatalf("compare_stats failed: err=%v res=%+v", err, resCmp)
	}

	resAttr, err := cs2.CallTool(ctx, &sdkmcp.CallToolParams{
		Name: "get_attribution",
	})
	if err != nil || resAttr.IsError {
		t.Fatalf("get_attribution failed: err=%v res=%+v", err, resAttr)
	}
	attrTxt := resAttr.Content[0].(*sdkmcp.TextContent).Text
	if !strings.Contains(attrTxt, "Alice:ai") {
		t.Fatalf("expected Alice:ai attribution after MCP writes: %s", attrTxt)
	}
}

func TestMCPSeriesSharedBibleAndCrossBookTools(t *testing.T) {
	t.Parallel()
	seriesDir := filepath.Join(t.TempDir(), "test-series")
	sr, err := series.InitSeries(seriesDir, "Lantern Cycle", "M. Author", "")
	if err != nil {
		t.Fatal(err)
	}
	b1, err := sr.CreateBook("book-1", "First Lantern", 1, core.ProseFormatNEOHTML)
	if err != nil {
		t.Fatal(err)
	}
	b2, err := sr.CreateBook("book-2", "Second Lantern", 2, core.ProseFormatNEOHTML)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := b1.SaveChapter(b1.Manifest.ChapterOrder[0], []core.Scene{
		{
			ID:          b1.Manifest.ChapterOrder[0] + "#s1",
			ChapterID:   b1.Manifest.ChapterOrder[0],
			ChapterNum:  1,
			SceneInChap: 1,
			Paragraphs: []core.Paragraph{
				{
					Index:     0,
					HTML:      "<p>Brass lanterns swayed along North Pier.</p>",
					PlainText: "Brass lanterns swayed along North Pier.",
				},
			},
		},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := b2.SaveChapter(b2.Manifest.ChapterOrder[0], []core.Scene{
		{
			ID:          b2.Manifest.ChapterOrder[0] + "#s1",
			ChapterID:   b2.Manifest.ChapterOrder[0],
			ChapterNum:  1,
			SceneInChap: 1,
			Paragraphs: []core.Paragraph{
				{
					Index:     0,
					HTML:      "<p>Cobalt lightning struck the glass observatory.</p>",
					PlainText: "Cobalt lightning struck the glass observatory.",
				},
			},
		},
	}); err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()
	srv, err := novel_mcp.NewServer(b1.Root, "test", core.WritePolicyAutonomous)
	if err != nil {
		t.Fatal(err)
	}
	cs := connectInMemory(ctx, t, srv.MCPServer())
	defer cs.Close()

	resOv, err := cs.CallTool(ctx, &sdkmcp.CallToolParams{Name: "series_overview"})
	if err != nil || resOv.IsError || !strings.Contains(resOv.Content[0].(*sdkmcp.TextContent).Text, "Second Lantern") {
		t.Fatalf("series_overview failed: err=%v res=%+v", err, resOv)
	}

	resSearch, err := cs.CallTool(ctx, &sdkmcp.CallToolParams{
		Name:      "series_search",
		Arguments: map[string]any{"query": "glass observatory"},
	})
	if err != nil || resSearch.IsError ||
		!strings.Contains(resSearch.Content[0].(*sdkmcp.TextContent).Text, "Second Lantern") {
		t.Fatalf("series_search failed: err=%v res=%+v", err, resSearch)
	}

	resStats, err := cs.CallTool(ctx, &sdkmcp.CallToolParams{
		Name:      "series_stats",
		Arguments: map[string]any{"format": "csv"},
	})
	if err != nil || resStats.IsError ||
		!strings.Contains(resStats.Content[0].(*sdkmcp.TextContent).Text, "First Lantern") {
		t.Fatalf("series_stats failed: err=%v res=%+v", err, resStats)
	}
}

func TestMCPPreMutationHumanAttributionGuardAndSyncHints(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "guarded-novel")
	proj, err := storage.InitProject(dir, "Guarded Book", "Alice", core.ProseFormatNEOHTML)
	if err != nil {
		t.Fatal(err)
	}
	if proj.Manifest.Novel == nil {
		proj.Manifest.Novel = &core.NovelMeta{}
	}
	proj.Manifest.Novel.Sync = core.SyncConfig{Transport: "git", Remote: "origin", Branch: "main"}
	if err := proj.SaveManifest(); err != nil {
		t.Fatal(err)
	}

	// Simulate human writing Scene 1 directly on disk externally before launching MCP.
	chID := proj.Manifest.ChapterOrder[0]
	if _, err := proj.SaveChapter(chID, []core.Scene{{
		ID: chID + "#s1", ChapterID: chID, ChapterNum: 1, SceneInChap: 1,
		Paragraphs: []core.Paragraph{{
			Index: 0, HTML: "<p>Alice typed this opening line manually offline.</p>",
			PlainText: "Alice typed this opening line manually offline.",
		}},
	}}); err != nil {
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

	resOv, err := cs.CallTool(ctx, &sdkmcp.CallToolParams{Name: "project_overview"})
	if err != nil || resOv.IsError {
		t.Fatalf("project_overview failed: err=%v res=%+v", err, resOv)
	}
	ovText := resOv.Content[0].(*sdkmcp.TextContent).Text
	if !strings.Contains(ovText, "sync_project") || !strings.Contains(ovText, `"activeAuthor":"Alice"`) {
		t.Fatalf("expected sync workflow hint and activeAuthor in overview: %s", ovText)
	}

	// Agent appends an AI paragraph; pre-existing offline human line must retain ModeHuman!
	resWrite, err := cs.CallTool(ctx, &sdkmcp.CallToolParams{
		Name: "write_scene",
		Arguments: map[string]any{
			"scene":    "1",
			"markdown": "The agent generated this continuation sentence.",
			"mode":     "append",
		},
	})
	if err != nil || resWrite.IsError {
		t.Fatalf("append write_scene failed: err=%v res=%+v", err, resWrite)
	}

	resAttr, err := cs.CallTool(ctx, &sdkmcp.CallToolParams{Name: "get_attribution"})
	if err != nil || resAttr.IsError {
		t.Fatalf("get_attribution failed: err=%v res=%+v", err, resAttr)
	}
	var attrRep struct {
		Report struct {
			Overall struct {
				HumanWords int `json:"humanWords"`
				AIWords    int `json:"aiWords"`
			} `json:"overall"`
		} `json:"report"`
	}
	_ = json.Unmarshal([]byte(resAttr.Content[0].(*sdkmcp.TextContent).Text), &attrRep)
	if attrRep.Report.Overall.HumanWords == 0 || attrRep.Report.Overall.AIWords == 0 {
		t.Fatalf("expected both human (pre-stamped) and ai words, got %s",
			resAttr.Content[0].(*sdkmcp.TextContent).Text)
	}
	shards, err := filepath.Glob(filepath.Join(dir, "attribution", "alice.*.jsonl"))
	if err != nil || len(shards) == 0 {
		t.Fatalf("expected alice attribution shard, got %v (err=%v)", shards, err)
	}
	rawShard, err := os.ReadFile(shards[0])
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(rawShard), `"mode":"human"`) || !strings.Contains(string(rawShard), `"mode":"ai"`) {
		t.Fatalf("expected both human and ai entries stamped in shard:\n%s", string(rawShard))
	}
}

func TestMCPLayeredConfigDiscoveryWithoutCLIArgs(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "layered-mcp-novel")
	if _, err := storage.InitProject(dir, "Config Book", "Primary Author", core.ProseFormatNEOHTML); err != nil {
		t.Fatal(err)
	}
	if _, err := storage.UpdateConfigFile(storage.ProjectConfigPath(dir), func(cfg *core.LocalConfig) {
		cfg.Author = "CoAuthor Clara"
		cfg.WritePolicy = core.WritePolicyAutonomous
		cfg.Sync = core.SyncConfig{
			Transport: "git",
			Remote:    "origin",
			Branch:    "main",
		}
	}); err != nil {
		t.Fatal(err)
	}

	// Pass empty policyOverride and never call SetAuthor; NewServer must discover .novel.json automatically.
	ctx := context.Background()
	srv, err := novel_mcp.NewServer(dir, "test", "")
	if err != nil {
		t.Fatal(err)
	}
	cs := connectInMemory(ctx, t, srv.MCPServer())
	defer cs.Close()

	initRes := cs.InitializeResult()
	if initRes == nil ||
		!strings.Contains(initRes.Instructions, "CoAuthor Clara") ||
		!strings.Contains(initRes.Instructions, "autonomous") ||
		!strings.Contains(initRes.Instructions, "Multi-author sync is configured") {
		t.Fatalf("expected discovered config reflected in MCP Instructions, got %+v", initRes)
	}

	resOv, err := cs.CallTool(ctx, &sdkmcp.CallToolParams{Name: "project_overview"})
	if err != nil || resOv.IsError {
		t.Fatalf("project_overview failed: err=%v res=%+v", err, resOv)
	}
	var ov struct {
		ActiveAuthor  string           `json:"activeAuthor"`
		WritePolicy   string           `json:"writePolicy"`
		Sync          *core.SyncConfig `json:"sync"`
		ConfigSources []string         `json:"configSources"`
	}
	_ = json.Unmarshal([]byte(resOv.Content[0].(*sdkmcp.TextContent).Text), &ov)
	if ov.ActiveAuthor != "CoAuthor Clara" || ov.WritePolicy != "autonomous" ||
		ov.Sync == nil || ov.Sync.Transport != "git" || len(ov.ConfigSources) == 0 {
		t.Fatalf("expected layered .novel.json defaults in overview, got %+v", ov)
	}
}

func TestMCPPWDAndNestedSubdirDiscovery(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "pwd-novel")
	if _, err := storage.InitProject(dir, "PWD Novel", "Primary", core.ProseFormatNEOHTML); err != nil {
		t.Fatal(err)
	}
	if _, err := storage.UpdateConfigFile(storage.ProjectConfigPath(dir), func(cfg *core.LocalConfig) {
		cfg.Author = "PWD Author"
		cfg.WritePolicy = core.WritePolicyCommentOnly
	}); err != nil {
		t.Fatal(err)
	}

	// Simulate an MCP harness launching `novel mcp` with cwd inside chapters/ and no -p flag.
	ctx := context.Background()
	srv, err := novel_mcp.NewServer(filepath.Join(dir, "chapters"), "test", "")
	if err != nil {
		t.Fatal(err)
	}
	cs := connectInMemory(ctx, t, srv.MCPServer())
	defer cs.Close()

	resOv, err := cs.CallTool(ctx, &sdkmcp.CallToolParams{Name: "project_overview"})
	if err != nil || resOv.IsError {
		t.Fatalf("project_overview failed: err=%v res=%+v", err, resOv)
	}
	var ov struct {
		Title        string `json:"title"`
		ActiveAuthor string `json:"activeAuthor"`
		WritePolicy  string `json:"writePolicy"`
	}
	_ = json.Unmarshal([]byte(resOv.Content[0].(*sdkmcp.TextContent).Text), &ov)
	if ov.Title != "PWD Novel" || ov.ActiveAuthor != "PWD Author" || ov.WritePolicy != "comment-only" {
		t.Fatalf("expected pwd/ancestor discovery to resolve PWD Novel & .novel.json, got %+v", ov)
	}
}

func TestMCPStudioFocusAndAutoTracking(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "studio-mcp")
	if _, err := storage.InitProject(dir, "Studio Book", "Clara", core.ProseFormatNEOHTML); err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()
	srv, err := novel_mcp.NewServer(dir, "test", core.WritePolicyAutonomous)
	if err != nil {
		t.Fatal(err)
	}
	cs := connectInMemory(ctx, t, srv.MCPServer())
	defer cs.Close()

	// Write scene -> auto-updates .novel/studio-state.json.
	resWrite, err := cs.CallTool(ctx, &sdkmcp.CallToolParams{
		Name: "write_scene",
		Arguments: map[string]any{
			"scene":    "1",
			"markdown": "Elena crossed the quiet courtyard at dusk.",
		},
	})
	if err != nil || resWrite.IsError {
		t.Fatalf("write_scene failed: err=%v res=%+v", err, resWrite)
	}

	// Lint prose -> sets Lint layer automatically.
	resLint, err := cs.CallTool(ctx, &sdkmcp.CallToolParams{
		Name: "lint_prose",
		Arguments: map[string]any{
			"scene": "1",
		},
	})
	if err != nil || resLint.IsError {
		t.Fatalf("lint_prose failed: err=%v res=%+v", err, resLint)
	}

	st, ok, err := studiocore.LoadState(dir)
	if err != nil || !ok {
		t.Fatalf("expected studio state file written: ok=%v err=%v", ok, err)
	}
	if st.Source != "mcp:lint_prose" || st.SceneNum != 1 || !studiocore.HasLayer(st.Layers, studiocore.LayerLint) {
		t.Fatalf("expected lint_prose auto focus state, got %+v", st)
	}

	// Explicit studio_focus + studio_status + project_overview.studioFocus.
	resFocus, err := cs.CallTool(ctx, &sdkmcp.CallToolParams{
		Name: "studio_focus",
		Arguments: map[string]any{
			"view":           "manuscript",
			"scene":          "1",
			"paragraphIndex": 0,
			"layers":         []string{"entities", "attribution"},
			"highlightText":  "quiet courtyard",
		},
	})
	if err != nil || resFocus.IsError {
		t.Fatalf("studio_focus failed: err=%v res=%+v", err, resFocus)
	}

	resStatus, err := cs.CallTool(ctx, &sdkmcp.CallToolParams{Name: "studio_status"})
	if err != nil || resStatus.IsError {
		t.Fatalf("studio_status failed: err=%v res=%+v", err, resStatus)
	}
	var stOut struct {
		Active        bool                   `json:"active"`
		Focus         *studiocore.FocusState `json:"focus"`
		ParagraphText string                 `json:"paragraphText"`
	}
	_ = json.Unmarshal([]byte(resStatus.Content[0].(*sdkmcp.TextContent).Text), &stOut)
	if !stOut.Active || stOut.Focus == nil || stOut.Focus.HighlightText != "quiet courtyard" ||
		!strings.Contains(stOut.ParagraphText, "Elena crossed the quiet courtyard") {
		t.Fatalf("unexpected studio_status output: %+v", stOut)
	}

	resOv, err := cs.CallTool(ctx, &sdkmcp.CallToolParams{Name: "project_overview"})
	if err != nil || resOv.IsError {
		t.Fatalf("project_overview failed: err=%v res=%+v", err, resOv)
	}
	var ov struct {
		StudioFocus *studiocore.FocusState `json:"studioFocus"`
	}
	_ = json.Unmarshal([]byte(resOv.Content[0].(*sdkmcp.TextContent).Text), &ov)
	if ov.StudioFocus == nil || ov.StudioFocus.HighlightText != "quiet courtyard" {
		t.Fatalf("expected project_overview to expose studioFocus, got %+v", ov)
	}
}

func TestMCPReviewTagsSetGetAndStudioStatus(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "review-tags")
	if _, err := storage.InitProject(dir, "Review Book", "Clara", core.ProseFormatNEOHTML); err != nil {
		t.Fatal(err)
	}
	srv, err := novel_mcp.NewServer(dir, "test", core.WritePolicyAutonomous)
	if err != nil {
		t.Fatalf("NewServer failed: %v", err)
	}
	ctx := context.Background()
	cs := connectInMemory(ctx, t, srv.MCPServer())
	defer func() { _ = cs.Close() }()

	if _, wErr := cs.CallTool(ctx, &sdkmcp.CallToolParams{
		Name: "write_scene",
		Arguments: map[string]any{
			"scene": "1",
			"markdown": strings.Join([]string{
				"Slow exposition paragraph where readers might skim.",
				"",
				"Three people stood near the door and someone fell leftwise.",
				"",
				"\"Greetings, fellow human acquaintance,\" Elena articulated stiffly.",
			}, "\n"),
		},
	}); wErr != nil {
		t.Fatalf("write_scene failed: %v", wErr)
	}

	tagsToSet := []struct {
		para int
		tag  string
		note string
	}{
		{0, "SLOW", "Starts skimming"},
		{1, "CONFUSING", "Blocking unclear"},
		{2, "CLUNKY", "Stiff dialogue"},
	}
	for _, tc := range tagsToSet {
		res, sErr := cs.CallTool(ctx, &sdkmcp.CallToolParams{
			Name: "set_review_tag",
			Arguments: map[string]any{
				"scene":          "1",
				"paragraphIndex": tc.para,
				"tag":            tc.tag,
				"note":           tc.note,
			},
		})
		if sErr != nil || res.IsError {
			t.Fatalf("set_review_tag %v failed: err=%v res=%+v", tc, sErr, res)
		}
	}

	resGet, err := cs.CallTool(ctx, &sdkmcp.CallToolParams{
		Name:      "get_review_tags",
		Arguments: map[string]any{"scene": "1"},
	})
	if err != nil || resGet.IsError {
		t.Fatalf("get_review_tags failed: err=%v res=%+v", err, resGet)
	}
	var got struct {
		Total  int            `json:"total"`
		Counts map[string]int `json:"counts"`
		Items  []struct {
			Tag          core.ReviewTag `json:"tag"`
			ParagraphIdx int            `json:"paragraphIndex"`
		} `json:"items"`
	}
	_ = json.Unmarshal([]byte(resGet.Content[0].(*sdkmcp.TextContent).Text), &got)
	if got.Total != 3 || got.Counts["SLOW"] != 1 || got.Counts["CONFUSING"] != 1 || got.Counts["CLUNKY"] != 1 {
		t.Fatalf("unexpected get_review_tags result: %+v", got)
	}

	// studio_status should expose active paragraph's review tags (para 2 was focused last -> CLUNKY).
	resStatus, err := cs.CallTool(ctx, &sdkmcp.CallToolParams{Name: "studio_status"})
	if err != nil || resStatus.IsError {
		t.Fatalf("studio_status failed: %v", err)
	}
	var stOut struct {
		ParagraphTags []core.ReviewTag `json:"paragraphTags"`
	}
	_ = json.Unmarshal([]byte(resStatus.Content[0].(*sdkmcp.TextContent).Text), &stOut)
	if len(stOut.ParagraphTags) != 1 || stOut.ParagraphTags[0] != core.ReviewTagClunky {
		t.Fatalf("expected studio_status paragraphTags=[CLUNKY], got %+v", stOut.ParagraphTags)
	}

	// Clear para 1 CONFUSING tag -> remaining count drops to 2.
	resClr, err := cs.CallTool(ctx, &sdkmcp.CallToolParams{
		Name: "set_review_tag",
		Arguments: map[string]any{
			"scene":          "1",
			"paragraphIndex": 1,
			"tag":            "CONFUSING",
			"clear":          true,
		},
	})
	if err != nil || resClr.IsError {
		t.Fatalf("clear review tag failed: err=%v res=%+v", err, resClr)
	}
	resFiltered, err := cs.CallTool(ctx, &sdkmcp.CallToolParams{
		Name:      "get_review_tags",
		Arguments: map[string]any{"tag": "CONFUSING"},
	})
	if err != nil || resFiltered.IsError {
		t.Fatalf("filtered get_review_tags failed: %v", err)
	}
	var filtered struct {
		Total int `json:"total"`
	}
	_ = json.Unmarshal([]byte(resFiltered.Content[0].(*sdkmcp.TextContent).Text), &filtered)
	if filtered.Total != 0 {
		t.Fatalf("expected 0 CONFUSING tags after clear, got %d", filtered.Total)
	}
}

func connectInMemory(ctx context.Context, t *testing.T, srv *sdkmcp.Server) *sdkmcp.ClientSession {
	t.Helper()
	t1, t2 := sdkmcp.NewInMemoryTransports()
	if _, err := srv.Connect(ctx, t1, nil); err != nil {
		t.Fatalf("server connect failed: %v", err)
	}
	client := sdkmcp.NewClient(&sdkmcp.Implementation{Name: "test-client", Version: "v0.0.1"}, nil)
	cs, err := client.Connect(ctx, t2, nil)
	if err != nil {
		t.Fatalf("client connect failed: %v", err)
	}
	return cs
}
