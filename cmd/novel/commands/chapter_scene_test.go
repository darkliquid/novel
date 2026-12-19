package commands

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/darkliquid/novel/pkg/core"
	"github.com/darkliquid/novel/pkg/storage"
)

func resetChapterSceneFlags() {
	chapterCreateTitle = ""
	chapterCreateAfter = ""
	chapterCreateBefore = ""
	sceneCreateChapter = ""
	sceneCreateAfter = -1
	sceneCreateTitle = ""
}

func runChapterSceneCLI(t *testing.T, args ...string) (string, error) {
	t.Helper()
	resetChapterSceneFlags()
	t.Cleanup(resetChapterSceneFlags)
	return runCLI(t, args...)
}

func TestCLIChapterCreateAfterAndSceneCreateInPlace(t *testing.T) {
	dir := t.TempDir()
	proj, err := storage.InitProject(dir, "Test Book", "Author", core.ProseFormatNEOHTML)
	if err != nil {
		t.Fatalf("InitProject: %v", err)
	}
	ch1 := proj.Manifest.ChapterOrder[0]
	ch3, err := proj.CreateChapter("Chapter 3", "")
	if err != nil {
		t.Fatalf("CreateChapter: %v", err)
	}

	// 1. chapter create --after 1 --title "Chapter 2" (text output + order [ch1, ch2, ch3]).
	out, err := runChapterSceneCLI(t, "-p", dir, "chapter", "create", "--after", "1", "--title", "Chapter 2")
	if err != nil {
		t.Fatalf("chapter create --after 1 failed: %v\n%s", err, out)
	}
	reopened, err := storage.OpenProject(dir)
	if err != nil {
		t.Fatalf("OpenProject after --after: %v", err)
	}
	if len(reopened.Manifest.ChapterOrder) != 3 {
		t.Fatalf("expected 3 chapters, got %v", reopened.Manifest.ChapterOrder)
	}
	ch2 := reopened.Manifest.ChapterOrder[1]
	wantOrder := []string{ch1, ch2, ch3}
	if !slices.Equal(reopened.Manifest.ChapterOrder, wantOrder) {
		t.Fatalf("ChapterOrder = %v, want %v", reopened.Manifest.ChapterOrder, wantOrder)
	}
	if !strings.Contains(out, ch2) || !strings.Contains(out, "Chapter 2") {
		t.Fatalf("expected text output to contain %q and %q, got:\n%s", ch2, "Chapter 2", out)
	}

	// 2. chapter create --before 3 --title "Interlude" --json (inserts right before ch3).
	beforeOut, err := runChapterSceneCLI(
		t, "-p", dir, "--json", "chapter", "create", "--before", "3", "--title", "Interlude",
	)
	if err != nil {
		t.Fatalf("chapter create --before 3 failed: %v\n%s", err, beforeOut)
	}
	var beforeResp struct {
		ID    string `json:"id"`
		Title string `json:"title"`
	}
	if err := json.Unmarshal([]byte(beforeOut), &beforeResp); err != nil {
		t.Fatalf("unmarshal chapter create --before JSON: %v\n%s", err, beforeOut)
	}
	if beforeResp.ID == "" || beforeResp.Title != "Interlude" {
		t.Fatalf("unexpected chapter create --before response: %+v", beforeResp)
	}
	reopened, err = storage.OpenProject(dir)
	if err != nil {
		t.Fatalf("OpenProject after --before: %v", err)
	}
	wantOrderAfterBefore := []string{ch1, ch2, beforeResp.ID, ch3}
	if !slices.Equal(reopened.Manifest.ChapterOrder, wantOrderAfterBefore) {
		t.Fatalf("ChapterOrder = %v, want %v", reopened.Manifest.ChapterOrder, wantOrderAfterBefore)
	}

	// 3. chapter create --after 1 --before 3 rejects combining both flags.
	if _, err := runChapterSceneCLI(t, "-p", dir, "chapter", "create", "--after", "1", "--before", "3"); err == nil {
		t.Fatal("expected error when combining --after and --before, got nil")
	}

	// 4. scene create --chapter 1 --after 1 --title "Dockside" --json.
	sceneJSONOut, err := runChapterSceneCLI(
		t, "-p", dir, "--json", "scene", "create", "--chapter", "1", "--after", "1", "--title", "Dockside",
	)
	if err != nil {
		t.Fatalf("scene create --chapter 1 --after 1 failed: %v\n%s", err, sceneJSONOut)
	}
	var scResp struct {
		ID          string `json:"id"`
		ChapterID   string `json:"chapterId"`
		SceneInChap int    `json:"sceneInChap"`
		Title       string `json:"title"`
	}
	if err := json.Unmarshal([]byte(sceneJSONOut), &scResp); err != nil {
		t.Fatalf("unmarshal scene create JSON: %v\n%s", err, sceneJSONOut)
	}
	if scResp.ChapterID != ch1 || scResp.SceneInChap != 2 || scResp.Title != "Dockside" || scResp.ID == "" {
		t.Fatalf("unexpected scene create JSON response: %+v", scResp)
	}
	reopened, err = storage.OpenProject(dir)
	if err != nil {
		t.Fatalf("OpenProject after scene create --after 1: %v", err)
	}
	reCh1, err := reopened.LoadChapter(ch1, 1)
	if err != nil {
		t.Fatalf("LoadChapter(ch1): %v", err)
	}
	if len(reCh1.Scenes) != 2 || reCh1.Scenes[1].Title != "Dockside" {
		t.Fatalf("expected 2 scenes in ch1 with #2 titled Dockside, got %+v", reCh1.Scenes)
	}

	// 5. scene create --chapter 1 --title "Closing" (omitting --after appends at end of chapter).
	closingOut, err := runChapterSceneCLI(
		t, "-p", dir, "scene", "create", "--chapter", "1", "--title", "Closing",
	)
	if err != nil {
		t.Fatalf("scene create --chapter 1 --title Closing failed: %v\n%s", err, closingOut)
	}
	reopened, err = storage.OpenProject(dir)
	if err != nil {
		t.Fatalf("OpenProject after scene create Closing: %v", err)
	}
	reCh1, err = reopened.LoadChapter(ch1, 1)
	if err != nil {
		t.Fatalf("LoadChapter(ch1) after Closing: %v", err)
	}
	if len(reCh1.Scenes) != 3 || reCh1.Scenes[2].Title != "Closing" {
		t.Fatalf("expected 3 scenes in ch1 with #3 titled Closing, got %+v", reCh1.Scenes)
	}
	if !strings.Contains(closingOut, reCh1.Scenes[2].ID) || !strings.Contains(closingOut, "Closing") {
		t.Fatalf("expected text output to contain %q and %q, got:\n%s", reCh1.Scenes[2].ID, "Closing", closingOut)
	}

	// 6. scene create with no flags defaults --chapter to last chapter in ChapterOrder and appends at end.
	defaultOut, err := runChapterSceneCLI(t, "-p", dir, "scene", "create")
	if err != nil {
		t.Fatalf("scene create with no flags failed: %v\n%s", err, defaultOut)
	}
	reopened, err = storage.OpenProject(dir)
	if err != nil {
		t.Fatalf("OpenProject after default scene create: %v", err)
	}
	lastNum := len(reopened.Manifest.ChapterOrder)
	lastID := reopened.Manifest.ChapterOrder[lastNum-1]
	if lastID != ch3 {
		t.Fatalf("expected last chapter to be %q, got %q", ch3, lastID)
	}
	reLast, err := reopened.LoadChapter(lastID, lastNum)
	if err != nil {
		t.Fatalf("LoadChapter(last): %v", err)
	}
	if len(reLast.Scenes) != 2 {
		t.Fatalf("expected 2 scenes in last chapter %q, got %d", lastID, len(reLast.Scenes))
	}
	if !strings.Contains(defaultOut, reLast.Scenes[1].ID) {
		t.Fatalf("expected text output to contain %q, got:\n%s", reLast.Scenes[1].ID, defaultOut)
	}
	if strings.Contains(defaultOut, "()") {
		t.Fatalf("expected untitled scene output not to contain empty parens, got:\n%s", defaultOut)
	}
}

func TestCLISceneCreateNoChaptersReturnsError(t *testing.T) {
	dir := t.TempDir()
	proj, err := storage.InitProject(dir, "Empty Book", "Author", core.ProseFormatNEOHTML)
	if err != nil {
		t.Fatalf("InitProject: %v", err)
	}
	proj.Manifest.ChapterOrder = nil
	if err := proj.SaveManifest(); err != nil {
		t.Fatalf("SaveManifest: %v", err)
	}

	if _, err := runChapterSceneCLI(t, "-p", dir, "scene", "create"); err == nil {
		t.Fatal("expected error when creating a scene in a project with no chapters, got nil")
	}
}
