package mcp_test

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/darkliquid/novel/pkg/attribution"
	"github.com/darkliquid/novel/pkg/core"
	"github.com/darkliquid/novel/pkg/lock"
	novel_mcp "github.com/darkliquid/novel/pkg/mcp"
	"github.com/darkliquid/novel/pkg/storage"
)

func callToolErr(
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
	if err != nil {
		return err.Error()
	}
	if res == nil || !res.IsError {
		t.Fatalf("expected tool %s to fail, got res=%+v", name, res)
	}
	if len(res.Content) > 0 {
		if tc, ok := res.Content[0].(*sdkmcp.TextContent); ok {
			return tc.Text
		}
	}
	return "tool error"
}

func TestMCPMatterAutonomousCRUDAndAttribution(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "matter-auto")
	if _, err := storage.InitProject(dir, "Matter Novel", "Alice", core.ProseFormatNEOHTML); err != nil {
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

	// 1. Create foreword via matter_upsert.
	createTxt := callToolOK(ctx, t, cs, "matter_upsert", map[string]any{
		"kind":        "foreword",
		"title":       "Foreword to the Reader",
		"attribution": "Dr. Vance",
		"markdown":    "This manuscript began as a maritime ledger.\n\nEvery lantern hides a debt.",
	})
	var createOut struct {
		Section  core.MatterSection `json:"section"`
		Markdown string             `json:"markdown"`
		Created  bool               `json:"created"`
	}
	mustUnmarshal(t, createTxt, &createOut)
	if !createOut.Created {
		t.Fatalf("expected created=true, got %+v", createOut)
	}
	forewordID := createOut.Section.ID
	if forewordID == "" || createOut.Section.Placement != core.MatterFront ||
		createOut.Section.Kind != core.MatterForeword ||
		createOut.Section.Title != "Foreword to the Reader" ||
		createOut.Section.Attribution != "Dr. Vance" ||
		createOut.Section.WordCount == 0 {
		t.Fatalf("unexpected created foreword section: %+v", createOut.Section)
	}
	if !strings.Contains(createOut.Markdown, "maritime ledger") {
		t.Fatalf("expected markdown in matter_upsert output, got %q", createOut.Markdown)
	}

	// Verify ModeAI attribution recorded under "matter:<id>".
	proj, err := storage.OpenProject(dir)
	if err != nil {
		t.Fatal(err)
	}
	attrIdx, err := attribution.LoadIndex(proj)
	if err != nil {
		t.Fatal(err)
	}
	matterTarget := "matter:" + forewordID
	aiCount := 0
	for _, entry := range attrIdx.BySentence {
		if entry.TargetID == matterTarget && entry.Mode == attribution.ModeAI && entry.Author == "Alice" {
			aiCount++
		}
	}
	if aiCount == 0 {
		t.Fatalf("expected ModeAI attribution entries for %q, got index %+v", matterTarget, attrIdx.BySentence)
	}

	// Create back-matter afterword to test list filtering.
	backTxt := callToolOK(ctx, t, cs, "matter_upsert", map[string]any{
		"kind":     "afterword",
		"markdown": "The tides returned before dawn.",
	})
	var backOut struct {
		Section core.MatterSection `json:"section"`
		Created bool               `json:"created"`
	}
	mustUnmarshal(t, backTxt, &backOut)
	if !backOut.Created || backOut.Section.Placement != core.MatterBack {
		t.Fatalf("unexpected back matter creation: %+v", backOut)
	}

	// 2. matter_list (all, front, back, invalid).
	listAllTxt := callToolOK(ctx, t, cs, "matter_list", nil)
	var listOut struct {
		Front      []core.MatterSection `json:"front"`
		Back       []core.MatterSection `json:"back"`
		TotalWords int                  `json:"totalWords"`
	}
	mustUnmarshal(t, listAllTxt, &listOut)
	wantTotal := createOut.Section.WordCount + backOut.Section.WordCount
	if len(listOut.Front) != 1 || len(listOut.Back) != 1 || listOut.TotalWords != wantTotal {
		t.Fatalf("unexpected matter_list(all): %+v (want totalWords=%d)", listOut, wantTotal)
	}

	listFrontTxt := callToolOK(ctx, t, cs, "matter_list", map[string]any{"placement": "front"})
	if !strings.Contains(listFrontTxt, `"back":[]`) {
		t.Fatalf("expected non-null empty back slice in matter_list(front): %s", listFrontTxt)
	}
	var frontOnly struct {
		Front      []core.MatterSection `json:"front"`
		Back       []core.MatterSection `json:"back"`
		TotalWords int                  `json:"totalWords"`
	}
	mustUnmarshal(t, listFrontTxt, &frontOnly)
	if len(frontOnly.Front) != 1 || len(frontOnly.Back) != 0 || frontOnly.TotalWords != createOut.Section.WordCount {
		t.Fatalf("unexpected matter_list(front): %+v", frontOnly)
	}

	listBackTxt := callToolOK(ctx, t, cs, "matter_list", map[string]any{"placement": "back"})
	if !strings.Contains(listBackTxt, `"front":[]`) {
		t.Fatalf("expected non-null empty front slice in matter_list(back): %s", listBackTxt)
	}
	var backOnly struct {
		Front      []core.MatterSection `json:"front"`
		Back       []core.MatterSection `json:"back"`
		TotalWords int                  `json:"totalWords"`
	}
	mustUnmarshal(t, listBackTxt, &backOnly)
	if len(backOnly.Front) != 0 || len(backOnly.Back) != 1 || backOnly.TotalWords != backOut.Section.WordCount {
		t.Fatalf("unexpected matter_list(back): %+v", backOnly)
	}

	_ = callToolErr(ctx, t, cs, "matter_list", map[string]any{"placement": "middle"})

	// 3. matter_read by ID and by kind.
	for _, ref := range []string{forewordID, "foreword"} {
		readTxt := callToolOK(ctx, t, cs, "matter_read", map[string]any{"ref": ref})
		var readOut struct {
			Section  core.MatterSection `json:"section"`
			Markdown string             `json:"markdown"`
		}
		mustUnmarshal(t, readTxt, &readOut)
		if readOut.Section.ID != forewordID ||
			!strings.Contains(readOut.Section.PlainText, "Every lantern hides a debt.") ||
			!strings.Contains(readOut.Markdown, "maritime ledger") {
			t.Fatalf("unexpected matter_read(%q): %+v", ref, readOut)
		}
	}

	// 4. matter_upsert update by ID: prose-only update preserves title & attribution.
	updProseTxt := callToolOK(ctx, t, cs, "matter_upsert", map[string]any{
		"id":       forewordID,
		"markdown": "This manuscript began as a maritime ledger.\n\nOnly the bells remember the storm.",
	})
	var updProseOut struct {
		Section  core.MatterSection `json:"section"`
		Markdown string             `json:"markdown"`
		Created  bool               `json:"created"`
	}
	mustUnmarshal(t, updProseTxt, &updProseOut)
	if updProseOut.Created {
		t.Fatalf("expected created=false on update")
	}
	if updProseOut.Section.Title != "Foreword to the Reader" || updProseOut.Section.Attribution != "Dr. Vance" {
		t.Fatalf("partial prose update wiped metadata: %+v", updProseOut.Section)
	}
	if !strings.Contains(updProseOut.Section.PlainText, "Only the bells remember the storm.") {
		t.Fatalf("expected updated prose, got %q", updProseOut.Section.PlainText)
	}

	// Metadata-only update preserves prose and unspecified metadata.
	updMetaTxt := callToolOK(ctx, t, cs, "matter_upsert", map[string]any{
		"id":             forewordID,
		"attribution":    "Prof. Vance",
		"include_in_toc": false,
	})
	var updMetaOut struct {
		Section core.MatterSection `json:"section"`
		Created bool               `json:"created"`
	}
	mustUnmarshal(t, updMetaTxt, &updMetaOut)
	if updMetaOut.Created ||
		updMetaOut.Section.Title != "Foreword to the Reader" ||
		updMetaOut.Section.Attribution != "Prof. Vance" ||
		updMetaOut.Section.IncludeInTOC ||
		!strings.Contains(updMetaOut.Section.PlainText, "Only the bells remember the storm.") {
		t.Fatalf("partial metadata update mismatch: %+v", updMetaOut.Section)
	}

	// 5. chapter_epigraph: set, attribution-only update, read, reject invalid combo, clear.
	epSetTxt := callToolOK(ctx, t, cs, "chapter_epigraph", map[string]any{
		"chapter":     "1",
		"text":        "All harbors keep their ghosts.",
		"attribution": "Old Mariner",
	})
	var epOut struct {
		ChapterID    string                `json:"chapterId"`
		ChapterNum   int                   `json:"chapterNum"`
		ChapterTitle string                `json:"chapterTitle"`
		Epigraph     *core.ChapterEpigraph `json:"epigraph"`
	}
	mustUnmarshal(t, epSetTxt, &epOut)
	if epOut.ChapterID == "" || epOut.ChapterNum != 1 || epOut.Epigraph == nil ||
		epOut.Epigraph.Text != "All harbors keep their ghosts." ||
		epOut.Epigraph.Attribution != "Old Mariner" {
		t.Fatalf("unexpected chapter_epigraph set output: %+v", epOut)
	}

	// Update attribution only preserves text.
	epAttrTxt := callToolOK(ctx, t, cs, "chapter_epigraph", map[string]any{
		"chapter":     "1",
		"attribution": "Captain Hale",
	})
	mustUnmarshal(t, epAttrTxt, &epOut)
	if epOut.Epigraph == nil || epOut.Epigraph.Text != "All harbors keep their ghosts." ||
		epOut.Epigraph.Attribution != "Captain Hale" {
		t.Fatalf("expected attribution-only update to preserve text, got %+v", epOut)
	}

	// Read-only chapter_epigraph.
	epReadTxt := callToolOK(ctx, t, cs, "chapter_epigraph", map[string]any{"chapter": "1"})
	mustUnmarshal(t, epReadTxt, &epOut)
	if epOut.Epigraph == nil || epOut.Epigraph.Attribution != "Captain Hale" {
		t.Fatalf("unexpected chapter_epigraph read output: %+v", epOut)
	}

	// Reject clear combined with text or attribution.
	_ = callToolErr(ctx, t, cs, "chapter_epigraph", map[string]any{
		"chapter": "1",
		"clear":   true,
		"text":    "Conflict",
	})

	// Clear epigraph.
	epClearTxt := callToolOK(ctx, t, cs, "chapter_epigraph", map[string]any{
		"chapter": "1",
		"clear":   true,
	})
	mustUnmarshal(t, epClearTxt, &epOut)
	if epOut.Epigraph != nil {
		t.Fatalf("expected nil epigraph after clear, got %+v", epOut.Epigraph)
	}

	// Attribution-only update on chapter with no epigraph errors cleanly.
	_ = callToolErr(ctx, t, cs, "chapter_epigraph", map[string]any{
		"chapter":     "1",
		"attribution": "Nobody",
	})

	// 6. matter_delete by ID and by ref.
	delTxt := callToolOK(ctx, t, cs, "matter_delete", map[string]any{"ref": forewordID})
	var delOut struct {
		Deleted bool   `json:"deleted"`
		ID      string `json:"id"`
		Title   string `json:"title"`
	}
	mustUnmarshal(t, delTxt, &delOut)
	if !delOut.Deleted || delOut.ID != forewordID || delOut.Title != "Foreword to the Reader" {
		t.Fatalf("unexpected matter_delete output: %+v", delOut)
	}
	if _, statErr := os.Stat(filepath.Join(dir, "matter", forewordID+".html")); !os.IsNotExist(statErr) {
		t.Fatalf("expected foreword file to be removed, stat err=%v", statErr)
	}

	callToolOK(ctx, t, cs, "matter_delete", map[string]any{"ref": "afterword"})
	finalListTxt := callToolOK(ctx, t, cs, "matter_list", nil)
	mustUnmarshal(t, finalListTxt, &listOut)
	if len(listOut.Front) != 0 || len(listOut.Back) != 0 || listOut.TotalWords != 0 {
		t.Fatalf("expected empty matter list after deletions, got %+v", listOut)
	}
}

func TestMCPMatterMarkdownFormatProject(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "matter-md")
	if _, err := storage.InitProject(dir, "Markdown Matter", "Alice", core.ProseFormatMarkdown); err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()
	srv, err := novel_mcp.NewServer(dir, "test", core.WritePolicyAutonomous)
	if err != nil {
		t.Fatal(err)
	}
	cs := connectInMemory(ctx, t, srv.MCPServer())
	defer cs.Close()

	upTxt := callToolOK(ctx, t, cs, "matter_upsert", map[string]any{
		"kind":     "dedication",
		"markdown": "For *every* lighthouse keeper.",
	})
	var upOut struct {
		Section  core.MatterSection `json:"section"`
		Markdown string             `json:"markdown"`
	}
	mustUnmarshal(t, upTxt, &upOut)
	if upOut.Markdown != "For *every* lighthouse keeper." {
		t.Fatalf("expected trimmed markdown, got %q", upOut.Markdown)
	}

	readTxt := callToolOK(ctx, t, cs, "matter_read", map[string]any{"ref": "dedication"})
	var readOut struct {
		Markdown string `json:"markdown"`
	}
	mustUnmarshal(t, readTxt, &readOut)
	if readOut.Markdown != "For *every* lighthouse keeper." {
		t.Fatalf("expected trimmed markdown from matter_read, got %q", readOut.Markdown)
	}
}

func TestMCPMatterCommentOnlyPolicy(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "matter-comment-only")
	proj, err := storage.InitProject(dir, "Policy Book", "Alice", core.ProseFormatNEOHTML)
	if err != nil {
		t.Fatal(err)
	}
	sec, err := proj.CreateMatter(
		core.MatterFront,
		core.MatterEntry{Kind: core.MatterPreface, Title: "Preface"},
		"Opening remarks.",
		true,
	)
	if err != nil {
		t.Fatal(err)
	}
	chID, _, err := proj.ResolveChapter("1")
	if err != nil {
		t.Fatal(err)
	}
	if err := proj.SetChapterEpigraph(chID, core.ChapterEpigraph{
		Text:        "A stitch in time.",
		Attribution: "Proverb",
	}); err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()
	srv, err := novel_mcp.NewServer(dir, "test", core.WritePolicyCommentOnly)
	if err != nil {
		t.Fatal(err)
	}
	cs := connectInMemory(ctx, t, srv.MCPServer())
	defer cs.Close()

	// Read operations must succeed under comment-only.
	callToolOK(ctx, t, cs, "matter_list", nil)
	callToolOK(ctx, t, cs, "matter_read", map[string]any{"ref": sec.ID})
	epTxt := callToolOK(ctx, t, cs, "chapter_epigraph", map[string]any{"chapter": "1"})
	if !strings.Contains(epTxt, "A stitch in time.") {
		t.Fatalf("expected chapter epigraph in comment-only read, got %s", epTxt)
	}

	// Mutating operations must be rejected by write policy.
	for _, tc := range []struct {
		name string
		args map[string]any
	}{
		{
			name: "matter_upsert",
			args: map[string]any{"kind": "foreword", "markdown": "Blocked."},
		},
		{
			name: "matter_upsert",
			args: map[string]any{"id": sec.ID, "markdown": "Blocked update."},
		},
		{
			name: "matter_delete",
			args: map[string]any{"ref": sec.ID},
		},
		{
			name: "chapter_epigraph",
			args: map[string]any{"chapter": "1", "text": "Blocked quote."},
		},
		{
			name: "chapter_epigraph",
			args: map[string]any{"chapter": "1", "clear": true},
		},
	} {
		errMsg := callToolErr(ctx, t, cs, tc.name, tc.args)
		if !strings.Contains(errMsg, "write policy") && !strings.Contains(errMsg, "comment-only") {
			t.Fatalf("expected write policy error for %s(%v), got: %s", tc.name, tc.args, errMsg)
		}
	}
}

func TestMCPMatterLeaseEnforcement(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "matter-leases")
	proj, err := storage.InitProject(dir, "Lease Book", "Alice", core.ProseFormatNEOHTML)
	if err != nil {
		t.Fatal(err)
	}
	sec, err := proj.CreateMatter(
		core.MatterFront,
		core.MatterEntry{Kind: core.MatterForeword, Title: "Foreword"},
		"Locked foreword.",
		true,
	)
	if err != nil {
		t.Fatal(err)
	}
	chID, _, err := proj.ResolveChapter("1")
	if err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()
	lm := lock.NewManager(dir)
	if _, err := lm.AcquireLease(ctx, "matter:"+sec.ID, "other-agent", time.Minute); err != nil {
		t.Fatal(err)
	}
	if _, err := lm.AcquireLease(ctx, chID, "other-agent", time.Minute); err != nil {
		t.Fatal(err)
	}

	srv, err := novel_mcp.NewServer(dir, "test", core.WritePolicyAutonomous)
	if err != nil {
		t.Fatal(err)
	}
	cs := connectInMemory(ctx, t, srv.MCPServer())
	defer cs.Close()

	// Reads succeed even while leased.
	callToolOK(ctx, t, cs, "matter_read", map[string]any{"ref": sec.ID})
	callToolOK(ctx, t, cs, "chapter_epigraph", map[string]any{"chapter": "1"})

	// Mutations without matching lease_owner fail with lease error.
	for _, tc := range []struct {
		name string
		args map[string]any
	}{
		{
			name: "matter_upsert",
			args: map[string]any{"id": sec.ID, "markdown": "Unauthorized edit."},
		},
		{
			name: "matter_delete",
			args: map[string]any{"ref": sec.ID},
		},
		{
			name: "chapter_epigraph",
			args: map[string]any{"chapter": "1", "text": "Unauthorized epigraph."},
		},
	} {
		errMsg := callToolErr(ctx, t, cs, tc.name, tc.args)
		if !strings.Contains(errMsg, "leased") && !strings.Contains(errMsg, "held by") {
			t.Fatalf("expected lease error for %s, got: %s", tc.name, errMsg)
		}
	}

	// Passing the matching lease_owner succeeds.
	callToolOK(ctx, t, cs, "matter_upsert", map[string]any{
		"id":          sec.ID,
		"markdown":    "Authorized edit.",
		"lease_owner": "other-agent",
	})
	callToolOK(ctx, t, cs, "chapter_epigraph", map[string]any{
		"chapter":     "1",
		"text":        "Authorized epigraph.",
		"lease_owner": "other-agent",
	})
	callToolOK(ctx, t, cs, "matter_delete", map[string]any{
		"ref":         sec.ID,
		"lease_owner": "other-agent",
	})
}

func TestMCPMatterConcurrentManifestMutations(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "matter-concurrent")
	proj, err := storage.InitProject(dir, "Concurrent Book", "Alice", core.ProseFormatNEOHTML)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := proj.CreateChapter("Chapter Two", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := proj.CreateChapter("Chapter Three", ""); err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()
	srv, err := novel_mcp.NewServer(dir, "test", core.WritePolicyAutonomous)
	if err != nil {
		t.Fatal(err)
	}
	cs := connectInMemory(ctx, t, srv.MCPServer())
	defer cs.Close()

	const numChapters = 3
	const numMatter = 4
	errCh := make(chan error, numChapters+numMatter)
	var wg sync.WaitGroup

	for i := 1; i <= numChapters; i++ {
		wg.Add(1)
		go func(chNum int) {
			defer wg.Done()
			res, callErr := cs.CallTool(ctx, &sdkmcp.CallToolParams{
				Name: "chapter_epigraph",
				Arguments: map[string]any{
					"chapter":     strconv.Itoa(chNum),
					"text":        fmt.Sprintf("Epigraph for chapter %d.", chNum),
					"attribution": fmt.Sprintf("Source %d", chNum),
				},
			})
			if callErr != nil || res == nil || res.IsError {
				errCh <- fmt.Errorf("chapter_epigraph %d failed: err=%w res=%+v", chNum, callErr, res)
			}
		}(i)
	}

	for i := 1; i <= numMatter; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			res, callErr := cs.CallTool(ctx, &sdkmcp.CallToolParams{
				Name: "matter_upsert",
				Arguments: map[string]any{
					"id":       fmt.Sprintf("conc-%d", idx),
					"kind":     "custom",
					"title":    fmt.Sprintf("Concurrent Section %d", idx),
					"markdown": fmt.Sprintf("Body prose for concurrent section %d.", idx),
				},
			})
			if callErr != nil || res == nil || res.IsError {
				errCh <- fmt.Errorf("matter_upsert conc-%d failed: err=%w res=%+v", idx, callErr, res)
			}
		}(i)
	}

	wg.Wait()
	close(errCh)
	for e := range errCh {
		t.Error(e)
	}
	if t.Failed() {
		return
	}

	reloaded, err := storage.OpenProject(dir)
	if err != nil {
		t.Fatal(err)
	}
	front, back, err := reloaded.LoadAllMatter()
	if err != nil {
		t.Fatal(err)
	}
	if len(front) != numMatter || len(back) != 0 {
		t.Fatalf("expected %d front matter sections with zero lost updates, got front=%d back=%d",
			numMatter, len(front), len(back))
	}
	seenMatter := make(map[string]bool, len(front))
	for _, sec := range front {
		seenMatter[sec.ID] = true
	}
	for i := 1; i <= numMatter; i++ {
		id := fmt.Sprintf("conc-%d", i)
		if !seenMatter[id] {
			t.Errorf("lost matter section %q from book.json", id)
		}
	}

	chapters, err := reloaded.LoadAllChapters()
	if err != nil {
		t.Fatal(err)
	}
	if len(chapters) != numChapters {
		t.Fatalf("expected %d chapters, got %d", numChapters, len(chapters))
	}
	for i, ch := range chapters {
		wantText := fmt.Sprintf("Epigraph for chapter %d.", i+1)
		if ch.Epigraph == nil || ch.Epigraph.Text != wantText {
			t.Errorf("chapter %d lost epigraph: got %+v, want %q", i+1, ch.Epigraph, wantText)
		}
	}
}

func TestMCPMatterHumanAttributionPreservedAndEdgeCases(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "matter-edges")
	proj, err := storage.InitProject(dir, "Edge Cases Book", "Alice", core.ProseFormatNEOHTML)
	if err != nil {
		t.Fatal(err)
	}
	humanSentence := "Written by hand before the agent arrived."
	aiSentence := "Added by the AI assistant."
	seeded, err := proj.CreateMatter(
		core.MatterFront,
		core.MatterEntry{Kind: core.MatterAuthorsNote, Title: "Author's Note"},
		humanSentence,
		true,
	)
	if err != nil {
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

	// AI matter_upsert appends a sentence: pre-existing human sentence must be stamped ModeHuman,
	// and new sentence must be recorded as ModeAI.
	callToolOK(ctx, t, cs, "matter_upsert", map[string]any{
		"id":       seeded.ID,
		"markdown": humanSentence + "\n\n" + aiSentence,
	})
	reopened, err := storage.OpenProject(dir)
	if err != nil {
		t.Fatal(err)
	}
	idx, err := attribution.LoadIndex(reopened)
	if err != nil {
		t.Fatal(err)
	}
	humanEntry, okHuman := idx.BySentence[attribution.SentenceDigest(humanSentence)]
	if !okHuman || humanEntry.Mode != attribution.ModeHuman || humanEntry.TargetID != "matter:"+seeded.ID {
		t.Fatalf("expected pre-existing sentence stamped ModeHuman, got ok=%v entry=%+v", okHuman, humanEntry)
	}
	aiEntry, okAI := idx.BySentence[attribution.SentenceDigest(aiSentence)]
	if !okAI || aiEntry.Mode != attribution.ModeAI || aiEntry.TargetID != "matter:"+seeded.ID {
		t.Fatalf("expected appended sentence stamped ModeAI, got ok=%v entry=%+v", okAI, aiEntry)
	}

	// No-op matter_upsert (ID only) must not append a journal entry.
	journalPath := filepath.Join(dir, ".novel", "journal.jsonl")
	beforeJournal, err := os.ReadFile(journalPath)
	if err != nil {
		t.Fatal(err)
	}
	callToolOK(ctx, t, cs, "matter_upsert", map[string]any{"id": seeded.ID})
	afterJournal, err := os.ReadFile(journalPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(beforeJournal) != string(afterJournal) {
		t.Fatalf("expected no-op matter_upsert to skip journal append:\nbefore=%s\nafter=%s",
			beforeJournal, afterJournal)
	}

	// Explicit custom ID and placement move (front -> back).
	customTxt := callToolOK(ctx, t, cs, "matter_upsert", map[string]any{
		"id":        "custom-note",
		"kind":      "custom",
		"placement": "front",
		"title":     "Movable Note",
		"markdown":  "Starts in the front.",
	})
	var customOut struct {
		Section core.MatterSection `json:"section"`
		Created bool               `json:"created"`
	}
	mustUnmarshal(t, customTxt, &customOut)
	if !customOut.Created || customOut.Section.ID != "custom-note" ||
		customOut.Section.Placement != core.MatterFront {
		t.Fatalf("unexpected custom matter creation: %+v", customOut)
	}

	movedTxt := callToolOK(ctx, t, cs, "matter_upsert", map[string]any{
		"id":        "custom-note",
		"placement": "back",
	})
	mustUnmarshal(t, movedTxt, &customOut)
	if customOut.Created || customOut.Section.Placement != core.MatterBack ||
		customOut.Section.Title != "Movable Note" ||
		!strings.Contains(customOut.Section.PlainText, "Starts in the front.") {
		t.Fatalf("unexpected placement move result: %+v", customOut)
	}
	backListTxt := callToolOK(ctx, t, cs, "matter_list", map[string]any{"placement": "back"})
	if !strings.Contains(backListTxt, `"custom-note"`) {
		t.Fatalf("expected custom-note in back matter list: %s", backListTxt)
	}

	// Invalid kind rejected.
	_ = callToolErr(ctx, t, cs, "matter_upsert", map[string]any{
		"kind": "not_a_real_kind",
	})

	// Whitespace-only chapter epigraph text rejected.
	_ = callToolErr(ctx, t, cs, "chapter_epigraph", map[string]any{
		"chapter": "1",
		"text":    "   \t\n  ",
	})
}

func TestMCPMatterAskPolicy(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "matter-ask")
	proj, err := storage.InitProject(dir, "Ask Policy Book", "Alice", core.ProseFormatNEOHTML)
	if err != nil {
		t.Fatal(err)
	}
	sec, err := proj.CreateMatter(
		core.MatterFront,
		core.MatterEntry{Kind: core.MatterDedication},
		"For readers everywhere.",
		true,
	)
	if err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()
	srv, err := novel_mcp.NewServer(dir, "test", core.WritePolicyAsk)
	if err != nil {
		t.Fatal(err)
	}
	cs := connectInMemory(ctx, t, srv.MCPServer())
	defer cs.Close()

	// Reads succeed under ask policy.
	callToolOK(ctx, t, cs, "matter_list", nil)
	callToolOK(ctx, t, cs, "matter_read", map[string]any{"ref": sec.ID})
	callToolOK(ctx, t, cs, "chapter_epigraph", map[string]any{"chapter": "1"})

	// Mutations are blocked under ask policy.
	for _, tc := range []struct {
		name string
		args map[string]any
	}{
		{
			name: "matter_upsert",
			args: map[string]any{"kind": "foreword", "markdown": "Blocked in ask mode."},
		},
		{
			name: "matter_delete",
			args: map[string]any{"ref": sec.ID},
		},
		{
			name: "chapter_epigraph",
			args: map[string]any{"chapter": "1", "text": "Blocked epigraph."},
		},
	} {
		errMsg := callToolErr(ctx, t, cs, tc.name, tc.args)
		if !strings.Contains(errMsg, "write policy") && !strings.Contains(errMsg, "policy=ask") {
			t.Fatalf("expected ask write policy error for %s, got: %s", tc.name, errMsg)
		}
	}
}
