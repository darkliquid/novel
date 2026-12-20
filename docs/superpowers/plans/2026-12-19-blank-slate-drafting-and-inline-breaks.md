# Blank-Slate Drafting, Inline Scene/Chapter Breaks & In-Place Creation Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Make starting a novel from scratch and creating/splitting scenes and chapters in place effortless across `pkg/storage`, `cmd/novel`, and `novel studio` by supporting both NEO blank-line breaks (`\n\n\n` scene, `\n\n\n\n+` chapter) and Markdown markers (`***`, `# Title`, `## Scene Title`), persistent empty scenes, single-pane continuous drafting (`A` / `:draft`), live break indicators, a blank-slate drafting card, and in-place `New Scene` / `New Chapter` / `:rename` controls.

**Architecture:** Add a pure-Go (`CGO_ENABLED=0`) `pkg/storage/draft.go` break parser (`ParseDraftBlocks`) and fast line scanner (`InspectDraftBreaks`) without altering legacy `MarkdownToNEOHTML` or `interop.ImportMarkdownFile`. Fix `ParseNEOHTML` so canonical `<p class="scene-break">` elements preserve intentionally empty scenes, and add `InsertChapterAfter`, `InsertSceneAfter`, `RenameChapter`, and `RenameScene` on `storage.Project` with CLI parity in `cmd/novel/commands/chapter_scene.go`. Isolate Studio's single-pane `EditSceneDraft` flow, blank-slate card, live ghost break dividers, prompts, and multi-scene/multi-chapter splice engine in `pkg/studio/drafting.go`.

**Tech Stack:** Go (`CGO_ENABLED=0`), `charm.land/bubbletea/v2`, `charm.land/bubbles/v2` (`textarea`, `textinput`, `key`), `charm.land/lipgloss/v2`, `github.com/charmbracelet/x/ansi`, `github.com/spf13/cobra`, `mise` (`golangci-lint`, `govulncheck`, `go test`, `racedetector`).

**Design Spec:** [`docs/superpowers/specs/2026-12-19-blank-slate-drafting-and-inline-breaks-design.md`](../specs/2026-12-19-blank-slate-drafting-and-inline-breaks-design.md)

---

## File Structure

| File | Responsibility |
| :--- | :--- |
| `pkg/storage/htmlcodec.go` | Distinguish canonical `<p class="scene-break">` (`isExplicitSceneBreakNode`) from loose `<hr>`/`***` in `ParseNEOHTML` so empty scenes round-trip losslessly without regressing external HTML/EPUB imports. |
| `pkg/storage/project.go` | Pad `LoadChapter` scenes to cover persisted `SceneSheet.SceneInChap`; add `InsertChapterAfter`, `InsertSceneAfter`, `RenameChapter`, and `RenameScene`. |
| `pkg/storage/storage_test.go` | Unit tests for persistent empty scenes (`neo-html` & `markdown`), `InsertChapterAfter`, `InsertSceneAfter` (with `SceneSheet` shifting), `RenameChapter`, and `RenameScene`. |
| `pkg/storage/draft.go` *(new)* | `DraftScene`, `DraftChapter`, `DraftBreakKind`, `DraftBreakAnnotation`, `DraftBreakSummary`, `ParseDraftBlocks`, and `InspectDraftBreaks`. |
| `pkg/storage/draft_test.go` *(new)* | Unit tests covering `\n\n` / `\n\n\n` / `\n\n\n\n+`, `***`/`---`/`___`, `# Chapter Title` (leading rename vs split), `## Scene Title`, CRLF, inline Markdown/entity links, trailing blank lines, and `InspectDraftBreaks`. |
| `cmd/novel/commands/chapter_scene.go` | Add `--after` / `--before` flags to `novel chapter create`; add `novel scene create [--chapter <ch>] [--after <n>] [--title <t>]`. |
| `cmd/novel/commands/chapter_scene_test.go` *(new)* | CLI tests (`package commands`) for `chapter create --after/--before` and `scene create` (text + `--json`). |
| `pkg/studio/keymap.go` | Register `draft_scene`, `new_chapter`, `rename_chapter`, `rename_scene` in `CanonicalActions()`, `studioKeyMap`, `keyFieldTargets`, and `shortWhichKeyLabel`. |
| `pkg/studio/whichkey.go` | Add `actionDraftScene` to `isModalNonGlobalAction` so migration reports zero false collisions. |
| `pkg/studio/drafting.go` *(new)* | `beginSceneDraft`, `renderBlankSlateGuide`, `formatDraftBreakSummary`, `renderEditorViewWithBreakGuides`, `commitManuscriptDraft` (multi-scene/multi-chapter splice with trailing-paragraph/scene migration and human attribution), and in-place `submitNewScene`, `submitNewChapter`, `submitRenameChapter`, `submitRenameScene`. |
| `pkg/studio/drafting_test.go` *(new)* | Studio tests covering blank-slate card, `A`/`:draft` single-pane continuous drafting (no Split open, clean vs dirty `Esc`), live break ghost dividers + header badge, inline scene/chapter splits from both paragraph and full-scene editors, `Space n s` / `Space n c` (empty & titled), and `:rename` / `:rename-scene`. |
| `pkg/studio/editor.go` | Add `EditSceneDraft` to `EditKind`, `PromptNewChapter`/`PromptRenameChapter`/`PromptRenameScene` to `PromptKind`, set `ed.MaxHeight = 0`, allow empty `Enter` on `PromptNewScene`/`PromptNewChapter`/`PromptRenameScene`, route `commitActiveEdit` through `commitManuscriptDraft`, and wire empty-scene entry to `EditSceneDraft`. |
| `pkg/studio/render.go` | Add `EditorBreakSummary string` to `ViewState`; render live break badge + updated hint in `renderEditorCard`; render `renderBlankSlateGuide` on 0-paragraph scenes; update `EditSceneDraft` footer hint. |
| `pkg/studio/tui.go` | Wire `DraftScene`, `NewChapter`, `RenameChapter`, `RenameScene` keys, `executePromptOrEditAction`, `colonCommandActionID`, and inline colon args (`:new-scene <t>`, `:new-chapter <t>`, `:rename <t>`, `:rename-chapter <t>`, `:rename-scene <t>`). |
| `docs/STUDIO.md` | Document blank-slate drafting, `A`/`:draft`, inline NEO/Markdown scene & chapter breaks, live break indicators, `Space n s/c/r/t`, and `:new-chapter`/`:rename`/`:rename-scene`. |

---

## Code Standards Reminder (`.golangci.yml`)

Every Go file must pass `golangci-lint run ./...`:
- `funlen`: max 120 lines / 65 statements per function.
- `gocognit`: max 25; `cyclop`: max 30; `golines`: max 120 chars.
- `mnd`: extract named constants instead of magic numbers (`>= 2`).
- `gochecknoglobals` / `gochecknoinits`: no mutable package globals or `init()` under `pkg/`.
- `nonamedreturns`: keep return values unnamed.
- `exhaustive`: handle enum switches exhaustively (`EditKind`, `PromptKind`, `ViewMode`, `DraftBreakKind`).
- **Never stage `test-novel/`**: always stage explicit paths with `git add <files...>`.

---

### Task 1: Persistent Empty Scenes & In-Place Chapter/Scene Storage Helpers

**Files:**
- Modify: `pkg/storage/htmlcodec.go:42-95`, `pkg/storage/htmlcodec.go:410-435`
- Modify: `pkg/storage/project.go:470-530`, `pkg/storage/project.go:725-767`
- Test: `pkg/storage/storage_test.go`

- [ ] **Step 1: Write failing tests for persistent empty scenes and in-place chapter/scene storage helpers**

Append to `pkg/storage/storage_test.go`:

```go
func TestPersistentEmptyScenesAndInPlaceChapterSceneOps(t *testing.T) {
	t.Parallel()

	// 1. Canonical <p class="scene-break">***</p> preserves empty leading, middle, and trailing scenes.
	raw := `<p>Scene one.</p><p class="scene-break">***</p><p class="scene-break">***</p><p>Scene three.</p><p class="scene-break">***</p>`
	scenes, err := storage.ParseNEOHTML("ch-1", 1, raw)
	if err != nil {
		t.Fatalf("ParseNEOHTML: %v", err)
	}
	if len(scenes) != 4 {
		t.Fatalf("expected 4 scenes (including empty middle and trailing), got %d", len(scenes))
	}
	if len(scenes[1].Paragraphs) != 0 || len(scenes[3].Paragraphs) != 0 {
		t.Fatalf("expected scenes[1] and scenes[3] to be empty: %+v", scenes)
	}
	// Loose trailing <hr> still does not spawn a phantom empty scene.
	loose, err := storage.ParseNEOHTML("ch-1", 1, `<p>Only scene.</p><hr/>`)
	if err != nil {
		t.Fatalf("ParseNEOHTML loose: %v", err)
	}
	if len(loose) != 1 {
		t.Fatalf("expected loose trailing <hr> to stay 1 scene, got %d", len(loose))
	}

	// 2. InsertSceneAfter inserts in place, persists empty scene + title, and shifts subsequent SceneSheets.
	dir := filepath.Join(t.TempDir(), "book")
	proj, err := storage.InitProject(dir, "In Place", "Author", core.ProseFormatNEOHTML)
	if err != nil {
		t.Fatalf("InitProject: %v", err)
	}
	ch1 := proj.Manifest.ChapterOrder[0]
	html, _ := storage.MarkdownToNEOHTML("Opening.\n\n***\n\nClosing.")
	initScenes, _ := storage.ParseNEOHTML(ch1, 1, html)
	if _, err := proj.SaveChapter(ch1, initScenes); err != nil {
		t.Fatalf("SaveChapter: %v", err)
	}
	if err := proj.SaveSceneSheets(ch1, []core.SceneSheet{
		{ID: ch1 + "#s1", ChapterID: ch1, SceneInChap: 1, Title: "Open"},
		{ID: ch1 + "#s2", ChapterID: ch1, SceneInChap: 2, Title: "Close"},
	}); err != nil {
		t.Fatalf("SaveSceneSheets: %v", err)
	}

	inserted, err := proj.InsertSceneAfter(ch1, 1, "Bridge")
	if err != nil {
		t.Fatalf("InsertSceneAfter: %v", err)
	}
	if inserted.SceneInChap != 2 || inserted.ID != ch1+"#s2" || inserted.Title != "Bridge" {
		t.Fatalf("unexpected inserted scene: %+v", inserted)
	}
	reloadedCh, err := proj.LoadChapter(ch1, 1)
	if err != nil {
		t.Fatalf("LoadChapter: %v", err)
	}
	if len(reloadedCh.Scenes) != 3 {
		t.Fatalf("expected 3 scenes after InsertSceneAfter, got %d", len(reloadedCh.Scenes))
	}
	if reloadedCh.Scenes[0].Title != "Open" || reloadedCh.Scenes[1].Title != "Bridge" || reloadedCh.Scenes[2].Title != "Close" {
		t.Fatalf("scene titles/shifts wrong: %q, %q, %q",
			reloadedCh.Scenes[0].Title, reloadedCh.Scenes[1].Title, reloadedCh.Scenes[2].Title)
	}

	// 3. InsertChapterAfter inserts right after ch1 (before ch3), RenameChapter & RenameScene persist.
	ch3, err := proj.CreateChapter("Chapter 3", "")
	if err != nil {
		t.Fatalf("CreateChapter: %v", err)
	}
	ch2, err := proj.InsertChapterAfter(ch1, "")
	if err != nil {
		t.Fatalf("InsertChapterAfter: %v", err)
	}
	if !slices.Equal(proj.Manifest.ChapterOrder, []string{ch1, ch2, ch3}) {
		t.Fatalf("ChapterOrder = %v, want [%s %s %s]", proj.Manifest.ChapterOrder, ch1, ch2, ch3)
	}
	if proj.Manifest.ChapterTitles[ch2] != "Chapter 2" {
		t.Fatalf("default title = %q, want %q", proj.Manifest.ChapterTitles[ch2], "Chapter 2")
	}
	if err := proj.RenameChapter(ch2, "The Storm"); err != nil {
		t.Fatalf("RenameChapter: %v", err)
	}
	if err := proj.RenameScene(ch1, 2, "The Harbour Bridge"); err != nil {
		t.Fatalf("RenameScene: %v", err)
	}
	reopened, err := storage.OpenProject(dir)
	if err != nil {
		t.Fatalf("OpenProject: %v", err)
	}
	if reopened.Manifest.ChapterTitles[ch2] != "The Storm" {
		t.Fatalf("persisted chapter title = %q", reopened.Manifest.ChapterTitles[ch2])
	}
	reCh1, _ := reopened.LoadChapter(ch1, 1)
	if reCh1.Scenes[1].Title != "The Harbour Bridge" {
		t.Fatalf("persisted scene title = %q", reCh1.Scenes[1].Title)
	}
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `CGO_ENABLED=0 go test -v -run TestPersistentEmptyScenesAndInPlaceChapterSceneOps ./pkg/storage`
Expected: FAIL (`proj.InsertSceneAfter undefined`, `proj.InsertChapterAfter undefined`, etc.).

- [ ] **Step 3: Update `pkg/storage/htmlcodec.go` and `pkg/storage/project.go`**

In `pkg/storage/htmlcodec.go`:
1. Split break detection into `sceneBreakKind` (`breakNone`, `breakLoose`, `breakExplicit`) where `isExplicitSceneBreakNode` returns `true` for `<p>` whose `class` contains `"scene-break"`, and `isLooseSceneBreakNode` handles `<hr>` and plain `<p>***</p>`.
2. In `ParseNEOHTML`:

```go
	var scenes []core.Scene
	current := newScene(chapterID, chapterNum, 1)
	endedWithExplicitBreak := false

	for child := container.FirstChild; child != nil; child = child.NextSibling {
		bKind, p, ok, err := parseChildNode(child, len(current.Paragraphs))
		if err != nil {
			return nil, err
		}
		if bKind == breakExplicit {
			finalizeScene(&current)
			scenes = append(scenes, current)
			current = newScene(chapterID, chapterNum, len(scenes)+1)
			endedWithExplicitBreak = true
			continue
		}
		if bKind == breakLoose {
			if len(current.Paragraphs) > 0 || len(scenes) == 0 {
				finalizeScene(&current)
				scenes = append(scenes, current)
				current = newScene(chapterID, chapterNum, len(scenes)+1)
			}
			endedWithExplicitBreak = false
			continue
		}
		if ok {
			current.Paragraphs = append(current.Paragraphs, p)
			endedWithExplicitBreak = false
		}
	}

	if len(current.Paragraphs) > 0 || len(scenes) == 0 || endedWithExplicitBreak {
		finalizeScene(&current)
		scenes = append(scenes, current)
	}
```

In `pkg/storage/project.go`:
1. In `LoadChapter`, after loading `sheets`, pad `scenes` up to `maxSheetScene`:

```go
	maxSheetScene := 0
	for _, sh := range sheets {
		sheetMap[sh.SceneInChap] = sh
		if sh.SceneInChap > maxSheetScene {
			maxSheetScene = sh.SceneInChap
		}
	}
	for len(scenes) < maxSheetScene {
		n := len(scenes) + 1
		scenes = append(scenes, newScene(chapterID, number, n))
	}
```

2. Add `InsertChapterAfter`, `InsertSceneAfter`, `RenameChapter`, and `RenameScene`:

```go
// InsertChapterAfter inserts a new empty chapter immediately after afterChapterID
// (or appends at the end when afterChapterID is empty).
func (p *Project) InsertChapterAfter(afterChapterID, title string) (string, error) {
	title, _ = SanitizeText(title)
	title = strings.TrimSpace(title)
	id := "ch-" + shortID()

	insertIdx := len(p.Manifest.ChapterOrder)
	if afterChapterID != "" {
		idx := slices.Index(p.Manifest.ChapterOrder, afterChapterID)
		if idx < 0 {
			return "", fmt.Errorf("storage: target chapter %q not found", afterChapterID)
		}
		insertIdx = idx + 1
	}
	p.Manifest.ChapterOrder = slices.Insert(p.Manifest.ChapterOrder, insertIdx, id)
	if title == "" {
		title = fmt.Sprintf("Chapter %d", insertIdx+1)
	}
	p.Manifest.ChapterTitles[id] = title
	p.Manifest.ChapterNotes[id] = ""
	if err := WriteFileAtomic(p.ChapterPath(id), []byte(""), filePerm); err != nil {
		return "", err
	}
	if err := p.SaveManifest(); err != nil {
		return "", err
	}
	return id, nil
}

// InsertSceneAfter inserts an empty scene immediately after afterSceneInChap (1-based; 0 inserts first),
// shifting subsequent SceneSheet indices and persisting optional scene title metadata.
func (p *Project) InsertSceneAfter(chapterID string, afterSceneInChap int, title string) (core.Scene, error) {
	chIdx := slices.Index(p.Manifest.ChapterOrder, chapterID)
	if chIdx < 0 {
		return core.Scene{}, fmt.Errorf("storage: chapter %q not found", chapterID)
	}
	ch, err := p.LoadChapter(chapterID, chIdx+1)
	if err != nil {
		return core.Scene{}, err
	}
	title, _ = SanitizeText(title)
	title = strings.TrimSpace(title)

	insertIdx := max(0, min(afterSceneInChap, len(ch.Scenes)))
	inserted := core.Scene{
		ChapterID:  chapterID,
		ChapterNum: ch.Number,
		Title:      title,
	}
	scenes := slices.Insert(ch.Scenes, insertIdx, inserted)
	for i := range scenes {
		scenes[i].SceneInChap = i + 1
		scenes[i].ID = fmt.Sprintf("%s#s%d", chapterID, i+1)
	}
	if _, err := p.SaveChapter(chapterID, scenes); err != nil {
		return core.Scene{}, err
	}

	sheets, err := p.LoadSceneSheets(chapterID)
	if err != nil {
		return core.Scene{}, err
	}
	for i := range sheets {
		if sheets[i].SceneInChap > insertIdx {
			sheets[i].SceneInChap++
			sheets[i].ID = fmt.Sprintf("%s#s%d", chapterID, sheets[i].SceneInChap)
		}
	}
	newNum := insertIdx + 1
	if title != "" || p.ProseFormat() == core.ProseFormatMarkdown {
		sheets = append(sheets, core.SceneSheet{
			ID:          fmt.Sprintf("%s#s%d", chapterID, newNum),
			ChapterID:   chapterID,
			SceneInChap: newNum,
			Title:       title,
		})
	}
	if len(sheets) > 0 {
		if err := p.SaveSceneSheets(chapterID, sheets); err != nil {
			return core.Scene{}, err
		}
	}
	return scenes[insertIdx], nil
}

// RenameChapter updates the display title for chapterID in book.json.
func (p *Project) RenameChapter(chapterID, title string) error {
	if !slices.Contains(p.Manifest.ChapterOrder, chapterID) {
		return fmt.Errorf("storage: chapter %q not found", chapterID)
	}
	title, _ = SanitizeText(title)
	title = strings.TrimSpace(title)
	if title == "" {
		return errors.New("storage: chapter title cannot be empty")
	}
	p.Manifest.ChapterTitles[chapterID] = title
	return p.SaveManifest()
}

// RenameScene updates (or clears when empty) the SceneSheet title for sceneInChap (1-based).
func (p *Project) RenameScene(chapterID string, sceneInChap int, title string) error {
	chIdx := slices.Index(p.Manifest.ChapterOrder, chapterID)
	if chIdx < 0 {
		return fmt.Errorf("storage: chapter %q not found", chapterID)
	}
	ch, err := p.LoadChapter(chapterID, chIdx+1)
	if err != nil {
		return err
	}
	if sceneInChap < 1 || sceneInChap > len(ch.Scenes) {
		return fmt.Errorf("storage: scene %d out of range (1..%d)", sceneInChap, len(ch.Scenes))
	}
	title, _ = SanitizeText(title)
	title = strings.TrimSpace(title)

	sheets, err := p.LoadSceneSheets(chapterID)
	if err != nil {
		return err
	}
	found := false
	for i := range sheets {
		if sheets[i].SceneInChap == sceneInChap {
			sheets[i].Title = title
			found = true
			break
		}
	}
	if !found {
		sheets = append(sheets, core.SceneSheet{
			ID:          fmt.Sprintf("%s#s%d", chapterID, sceneInChap),
			ChapterID:   chapterID,
			SceneInChap: sceneInChap,
			Title:       title,
		})
	}
	return p.SaveSceneSheets(chapterID, sheets)
}
```

- [ ] **Step 4: Run tests and lint to verify Task 1 passes**

Run: `CGO_ENABLED=0 go test -v -run TestPersistentEmptyScenesAndInPlaceChapterSceneOps ./pkg/storage && CGO_ENABLED=0 go test ./pkg/storage ./pkg/interop && golangci-lint run ./pkg/storage/...`
Expected: PASS, 0 lint issues.

- [ ] **Step 5: Commit Task 1**

```bash
git add pkg/storage/htmlcodec.go pkg/storage/project.go pkg/storage/storage_test.go
git commit -m "feat(storage): preserve canonical empty scenes and add in-place chapter/scene helpers"
```

---

### Task 2: Structured Draft Break Parser & Live Break Inspector (`pkg/storage/draft.go`)

**Files:**
- Create: `pkg/storage/draft.go`
- Create: `pkg/storage/draft_test.go`

- [ ] **Step 1: Write failing tests for NEO blank-line breaks, Markdown breaks, `# Chapter Title`, `## Scene Title`, and `InspectDraftBreaks`**

Create `pkg/storage/draft_test.go`:

```go
package storage_test

import (
	"strings"
	"testing"

	"github.com/darkliquid/novel/pkg/storage"
)

func TestParseDraftBlocksNEONewlinesAndMarkdownMarkers(t *testing.T) {
	t.Parallel()

	raw := strings.Join([]string{
		"# Storm Over Silby",
		"",
		"## Opening Pier",
		"",
		"First *rain* paragraph.",
		"",
		"Second **wind** paragraph.",
		"",
		"",
		"Scene two after triple newline (2 blank lines).",
		"",
		"***",
		"",
		"## Warehouse",
		"",
		"Scene three after explicit marker.",
		"",
		"",
		"",
		"Untitled chapter two after quadruple newline (3 blank lines).",
		"",
		"# Chapter Three: Dawn",
		"",
		"Final chapter prose with [[char:gavin|Gavin]].",
		"",
		"",
		"",
	}, "\n")

	chapters, err := storage.ParseDraftBlocks(raw)
	if err != nil {
		t.Fatalf("ParseDraftBlocks: %v", err)
	}
	if len(chapters) != 3 {
		t.Fatalf("expected 3 chapters, got %d: %+v", len(chapters), chapters)
	}

	// Chapter 1: leading # renamed chapter 1 (not an extra empty chapter), 3 scenes.
	ch1 := chapters[0]
	if !ch1.HasExplicitTitle || ch1.Title != "Storm Over Silby" {
		t.Fatalf("ch1 title = (%q, %v), want Storm Over Silby", ch1.Title, ch1.HasExplicitTitle)
	}
	if len(ch1.Scenes) != 3 {
		t.Fatalf("ch1 scenes = %d, want 3", len(ch1.Scenes))
	}
	if ch1.Scenes[0].Title != "Opening Pier" || len(ch1.Scenes[0].Paragraphs) != 2 {
		t.Fatalf("ch1 scene 0 unexpected: %+v", ch1.Scenes[0])
	}
	if !strings.Contains(ch1.Scenes[0].Paragraphs[0].HTML, "<em>rain</em>") {
		t.Fatalf("expected inline italic preserved: %q", ch1.Scenes[0].Paragraphs[0].HTML)
	}
	if ch1.Scenes[2].Title != "Warehouse" {
		t.Fatalf("ch1 scene 2 title = %q, want Warehouse", ch1.Scenes[2].Title)
	}

	// Chapter 2: untitled from 3 blank lines.
	if chapters[1].HasExplicitTitle || chapters[1].Title != "" || len(chapters[1].Scenes) != 1 {
		t.Fatalf("ch2 unexpected: %+v", chapters[1])
	}

	// Chapter 3: explicit # title + entity link, trailing blank lines did NOT add a 4th chapter.
	ch3 := chapters[2]
	if !ch3.HasExplicitTitle || ch3.Title != "Chapter Three: Dawn" || len(ch3.Scenes) != 1 {
		t.Fatalf("ch3 unexpected: %+v", ch3)
	}
	if len(ch3.Scenes[0].Paragraphs) != 1 || len(ch3.Scenes[0].Paragraphs[0].EntityRefs) != 1 {
		t.Fatalf("expected entity ref in ch3: %+v", ch3.Scenes[0].Paragraphs)
	}

	// Live inspector matches exact counts and annotates blank-line break rows.
	summary := storage.InspectDraftBreaks(raw)
	if summary.ExtraScenes != 2 || summary.ExtraChapters != 2 {
		t.Fatalf("InspectDraftBreaks counts = (%d scenes, %d chapters), want (2, 2)",
			summary.ExtraScenes, summary.ExtraChapters)
	}
	if summary.LeadingChapterTitle != "Storm Over Silby" {
		t.Fatalf("LeadingChapterTitle = %q", summary.LeadingChapterTitle)
	}
	if len(summary.Annotations) != 2 {
		t.Fatalf("expected 2 blank-line ghost annotations (1 scene, 1 chapter), got %+v", summary.Annotations)
	}
	if summary.Annotations[0].Kind != storage.DraftBreakScene || summary.Annotations[1].Kind != storage.DraftBreakChapter {
		t.Fatalf("unexpected annotation kinds: %+v", summary.Annotations)
	}
}

func TestParseDraftBlocksCoalescesAdjacentBlankLinesAndMarkers(t *testing.T) {
	t.Parallel()

	// 3 blank lines followed immediately by # Title must produce 1 chapter break (with title), not 2.
	raw := "Ch 1 prose.\n\n\n\n# Next Chapter\n\nCh 2 prose."
	chapters, err := storage.ParseDraftBlocks(raw)
	if err != nil {
		t.Fatalf("ParseDraftBlocks: %v", err)
	}
	if len(chapters) != 2 || chapters[1].Title != "Next Chapter" {
		t.Fatalf("expected 2 chapters with title 'Next Chapter', got %+v", chapters)
	}

	// 2 blank lines followed by *** must coalesce into 1 scene break, not 2.
	raw2 := "Scene 1.\n\n\n***\n\nScene 2."
	ch2, err := storage.ParseDraftBlocks(raw2)
	if err != nil {
		t.Fatalf("ParseDraftBlocks: %v", err)
	}
	if len(ch2) != 1 || len(ch2[0].Scenes) != 2 {
		t.Fatalf("expected 1 chapter, 2 scenes, got %+v", ch2)
	}
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `CGO_ENABLED=0 go test -v -run 'TestParseDraftBlocks' ./pkg/storage`
Expected: FAIL (`undefined: storage.ParseDraftBlocks`, `undefined: storage.InspectDraftBreaks`).

- [ ] **Step 3: Implement `pkg/storage/draft.go`**

Create `pkg/storage/draft.go`:

```go
package storage

import (
	"strings"

	"github.com/darkliquid/novel/pkg/core"
)

const (
	draftSceneBlankLines   = 2 // \n\n\n (2 consecutive blank lines)
	draftChapterBlankLines = 3 // \n\n\n\n (3+ consecutive blank lines)
)

// DraftBreakKind classifies an inline break inside an interactive drafting buffer.
type DraftBreakKind int

const (
	DraftBreakNone DraftBreakKind = iota
	DraftBreakScene
	DraftBreakChapter
)

// DraftBreakAnnotation records a logical line index where a blank-line scene or chapter
// break occurs so interactive editors can render a subtle ghost divider on that blank row.
type DraftBreakAnnotation struct {
	Line  int
	Kind  DraftBreakKind
	Title string
}

// DraftBreakSummary summarizes structural splits detected in a live drafting buffer.
type DraftBreakSummary struct {
	ExtraScenes         int
	ExtraChapters       int
	LeadingChapterTitle string
	Annotations         []DraftBreakAnnotation
}

// DraftScene holds one parsed scene block from an interactive drafting buffer.
type DraftScene struct {
	Title      string
	Paragraphs []core.Paragraph
}

// DraftChapter holds one parsed chapter block and its ordered scenes.
type DraftChapter struct {
	Title            string
	HasExplicitTitle bool
	Scenes           []DraftScene
}

type rawDraftScene struct {
	title string
	lines []string
}

type rawDraftChapter struct {
	title            string
	hasExplicitTitle bool
	scenes           []rawDraftScene
}

type draftScanState struct {
	chapters     []rawDraftChapter
	annotations  []DraftBreakAnnotation
	hasAnyProse  bool
	pendingBreak DraftBreakKind
	blankStart   int
	blankRun     int
}

// ParseDraftBlocks parses an interactive drafting buffer supporting both NEO blank-line
// breaks (\n\n = paragraph, \n\n\n = scene break, \n\n\n\n+ = chapter break) and explicit
// Markdown markers (*** / --- / ___ = scene break, # Title = chapter break, ## Title = scene title).
func ParseDraftBlocks(raw string) ([]DraftChapter, error) {
	st := scanDraftStructure(raw)
	if !st.hasAnyProse && len(st.chapters) == 1 && !st.chapters[0].hasExplicitTitle &&
		len(st.chapters[0].scenes) == 1 && st.chapters[0].scenes[0].title == "" {
		return nil, nil
	}

	out := make([]DraftChapter, 0, len(st.chapters))
	for _, rc := range st.chapters {
		dc := DraftChapter{
			Title:            rc.title,
			HasExplicitTitle: rc.hasExplicitTitle,
			Scenes:           make([]DraftScene, 0, len(rc.scenes)),
		}
		for _, rs := range rc.scenes {
			md := strings.TrimSpace(strings.Join(rs.lines, "\n"))
			var paras []core.Paragraph
			if md != "" {
				var err error
				paras, err = ParseMarkdownParagraphs(md)
				if err != nil {
					return nil, err
				}
			}
			dc.Scenes = append(dc.Scenes, DraftScene{
				Title:      rs.title,
				Paragraphs: paras,
			})
		}
		if len(dc.Scenes) == 0 {
			dc.Scenes = []DraftScene{{}}
		}
		out = append(out, dc)
	}
	return out, nil
}

// InspectDraftBreaks performs a fast single-pass scan of a live drafting buffer
// (without HTML/Markdown compilation) to compute live break counts and ghost-divider rows.
func InspectDraftBreaks(raw string) DraftBreakSummary {
	st := scanDraftStructure(raw)
	summary := DraftBreakSummary{
		Annotations: st.annotations,
	}
	if len(st.chapters) > 0 && st.chapters[0].hasExplicitTitle {
		summary.LeadingChapterTitle = st.chapters[0].title
	}
	if len(st.chapters) > 1 {
		summary.ExtraChapters = len(st.chapters) - 1
	}
	totalScenes := 0
	for _, rc := range st.chapters {
		totalScenes += len(rc.scenes)
	}
	if totalScenes > 1 {
		summary.ExtraScenes = max(0, totalScenes-1-summary.ExtraChapters)
	}
	return summary
}

func scanDraftStructure(raw string) draftScanState {
	norm := strings.ReplaceAll(strings.ReplaceAll(raw, "\r\n", "\n"), "\r", "\n")
	lines := strings.Split(norm, "\n")

	st := draftScanState{
		chapters: []rawDraftChapter{{scenes: []rawDraftScene{{}}}},
	}
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			if st.blankRun == 0 {
				st.blankStart = i
			}
			st.blankRun++
			continue
		}
		st.consumeNonBlankLine(line, trimmed)
	}
	if st.pendingBreak != DraftBreakNone && st.hasAnyProse {
		st.applyPendingExplicitBreak()
	}
	return st
}

func (st *draftScanState) consumeNonBlankLine(line, trimmed string) {
	blankBreak := blankRunToBreakKind(st.blankRun)
	blankAnnotLine := st.blankStart + st.blankRun - 1
	if blankBreak == DraftBreakChapter && st.blankRun >= draftChapterBlankLines {
		blankAnnotLine = st.blankStart + draftChapterBlankLines - 1
	}
	prevBlankRun := st.blankRun
	st.blankRun = 0

	if title, ok := parseChapterHeading(trimmed); ok {
		st.handleChapterHeading(title, blankBreak, blankAnnotLine)
		return
	}
	if isDraftSceneBreakMarker(trimmed) {
		if st.hasAnyProse && st.pendingBreak < DraftBreakScene {
			st.pendingBreak = DraftBreakScene
		}
		return
	}

	effectiveBreak := max(st.pendingBreak, blankBreak)
	fromBlankOnly := st.pendingBreak == DraftBreakNone && blankBreak != DraftBreakNone
	st.pendingBreak = DraftBreakNone

	if st.hasAnyProse && effectiveBreak != DraftBreakNone {
		if fromBlankOnly {
			st.annotations = append(st.annotations, DraftBreakAnnotation{
				Line: blankAnnotLine,
				Kind: effectiveBreak,
			})
		}
		st.openNextUnit(effectiveBreak, "", false)
	} else if st.hasAnyProse && prevBlankRun == 1 {
		st.appendLineToCurrentScene("")
	}

	if scTitle, ok := parseSceneHeading(trimmed); ok && st.currentSceneHasNoLines() {
		curCh := &st.chapters[len(st.chapters)-1]
		curCh.scenes[len(curCh.scenes)-1].title = scTitle
		return
	}
	st.appendLineToCurrentScene(line)
	st.hasAnyProse = true
}

func (st *draftScanState) handleChapterHeading(title string, blankBreak DraftBreakKind, blankAnnotLine int) {
	curCh := &st.chapters[len(st.chapters)-1]
	if !st.hasAnyProse && len(st.chapters) == 1 && !curCh.hasExplicitTitle && len(curCh.scenes) == 1 {
		curCh.title = title
		curCh.hasExplicitTitle = true
		st.pendingBreak = DraftBreakNone
		return
	}
	if st.pendingBreak == DraftBreakNone && blankBreak == DraftBreakChapter {
		st.annotations = append(st.annotations, DraftBreakAnnotation{
			Line:  blankAnnotLine,
			Kind:  DraftBreakChapter,
			Title: title,
		})
	}
	st.pendingBreak = DraftBreakNone
	st.openNextUnit(DraftBreakChapter, title, true)
	st.hasAnyProse = true
}

func (st *draftScanState) applyPendingExplicitBreak() {
	if st.pendingBreak == DraftBreakChapter {
		st.openNextUnit(DraftBreakChapter, "", false)
	} else if st.pendingBreak == DraftBreakScene {
		st.openNextUnit(DraftBreakScene, "", false)
	}
	st.pendingBreak = DraftBreakNone
}

func (st *draftScanState) openNextUnit(kind DraftBreakKind, title string, explicitTitle bool) {
	if kind == DraftBreakChapter {
		st.chapters = append(st.chapters, rawDraftChapter{
			title:            title,
			hasExplicitTitle: explicitTitle,
			scenes:           []rawDraftScene{{}},
		})
		return
	}
	curCh := &st.chapters[len(st.chapters)-1]
	curCh.scenes = append(curCh.scenes, rawDraftScene{})
}

func (st *draftScanState) currentSceneHasNoLines() bool {
	curCh := &st.chapters[len(st.chapters)-1]
	curSc := &curCh.scenes[len(curCh.scenes)-1]
	return len(curSc.lines) == 0
}

func (st *draftScanState) appendLineToCurrentScene(line string) {
	curCh := &st.chapters[len(st.chapters)-1]
	curSc := &curCh.scenes[len(curCh.scenes)-1]
	curSc.lines = append(curSc.lines, line)
}

func blankRunToBreakKind(blankRun int) DraftBreakKind {
	switch {
	case blankRun >= draftChapterBlankLines:
		return DraftBreakChapter
	case blankRun == draftSceneBlankLines:
		return DraftBreakScene
	default:
		return DraftBreakNone
	}
}

func parseChapterHeading(trimmed string) (string, bool) {
	if !strings.HasPrefix(trimmed, "# ") {
		return "", false
	}
	title := strings.TrimSpace(strings.TrimPrefix(trimmed, "# "))
	if title == "" {
		return "", false
	}
	return title, true
}

func parseSceneHeading(trimmed string) (string, bool) {
	if !strings.HasPrefix(trimmed, "## ") {
		return "", false
	}
	title := strings.TrimSpace(strings.TrimPrefix(trimmed, "## "))
	if title == "" {
		return "", false
	}
	return title, true
}

func isDraftSceneBreakMarker(trimmed string) bool {
	return trimmed == "***" || trimmed == "* * *" || trimmed == "---" || trimmed == "___"
}
```

- [ ] **Step 4: Run tests and lint to verify Task 2 passes**

Run: `CGO_ENABLED=0 go test -v -run TestParseDraftBlocks ./pkg/storage && golangci-lint run ./pkg/storage/...`
Expected: PASS, 0 lint issues.

- [ ] **Step 5: Commit Task 2**

```bash
git add pkg/storage/draft.go pkg/storage/draft_test.go
git commit -m "feat(storage): add NEO/Markdown draft break parser and live break inspector"
```

---

### Task 3: CLI Parity for In-Place Chapter & Scene Creation

**Files:**
- Modify: `cmd/novel/commands/chapter_scene.go`
- Create: `cmd/novel/commands/chapter_scene_test.go`

- [ ] **Step 1: Write failing CLI tests for `novel chapter create --after/--before` and `novel scene create`**

Create `cmd/novel/commands/chapter_scene_test.go`:

```go
package commands

import (
	"encoding/json"
	"path/filepath"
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

func TestCLIChapterCreateAfterAndSceneCreateInPlace(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "cli-inplace")
	proj, err := storage.InitProject(dir, "InPlace CLI", "Author", core.ProseFormatNEOHTML)
	if err != nil {
		t.Fatalf("InitProject: %v", err)
	}
	ch1 := proj.Manifest.ChapterOrder[0]
	ch3, err := proj.CreateChapter("Chapter 3", "")
	if err != nil {
		t.Fatalf("CreateChapter: %v", err)
	}

	// 1. novel chapter create --after 1 --title "Chapter 2"
	resetChapterSceneFlags()
	out, err := runCLI(t, "-p", dir, "chapter", "create", "--after", "1", "--title", "Chapter 2")
	if err != nil {
		t.Fatalf("chapter create --after: %v", err)
	}
	if !strings.Contains(out, "Chapter 2") {
		t.Fatalf("unexpected chapter create output: %q", out)
	}
	reopened, err := storage.OpenProject(dir)
	if err != nil {
		t.Fatalf("OpenProject: %v", err)
	}
	if len(reopened.Manifest.ChapterOrder) != 3 ||
		reopened.Manifest.ChapterOrder[0] != ch1 ||
		reopened.Manifest.ChapterOrder[2] != ch3 {
		t.Fatalf("ChapterOrder after --after 1 = %v", reopened.Manifest.ChapterOrder)
	}

	// 2. novel scene create --chapter 1 --after 1 --title "Dockside" --json
	resetChapterSceneFlags()
	scOut, err := runCLI(t, "-p", dir, "--json", "scene", "create", "--chapter", "1", "--after", "1", "--title", "Dockside")
	if err != nil {
		t.Fatalf("scene create: %v", err)
	}
	var payload map[string]any
	if err := json.Unmarshal([]byte(scOut), &payload); err != nil {
		t.Fatalf("unmarshal scene create json %q: %v", scOut, err)
	}
	if payload["title"] != "Dockside" {
		t.Fatalf("unexpected scene create json: %+v", payload)
	}
	reCh1, err := reopened.LoadChapter(ch1, 1)
	if err != nil {
		t.Fatalf("LoadChapter: %v", err)
	}
	if len(reCh1.Scenes) != 2 || reCh1.Scenes[1].Title != "Dockside" {
		t.Fatalf("expected 2 scenes with #2 titled Dockside, got %+v", reCh1.Scenes)
	}
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `CGO_ENABLED=0 go test -v -run TestCLIChapterCreateAfterAndSceneCreateInPlace ./cmd/novel/commands`
Expected: FAIL (`undefined: chapterCreateAfter`, `undefined: sceneCreateChapter`).

- [ ] **Step 3: Implement `--after`/`--before` on `chapterCreateCmd` and add `sceneCreateCmd` in `cmd/novel/commands/chapter_scene.go`**

Add flags & commands in `cmd/novel/commands/chapter_scene.go` (writing to `cmd.OutOrStdout()` for both text and `--json` output so Cobra tests capture output cleanly):
- `chapterCreateAfter string`, `chapterCreateBefore string`:
  - Reject combining both (`errors.New("chapter create: cannot combine --after and --before")`).
  - If `chapterCreateAfter != ""`: resolve via `proj.ResolveChapter(chapterCreateAfter)`, call `proj.InsertChapterAfter(afterID, chapterCreateTitle)`.
  - Else if `chapterCreateBefore != ""`: resolve via `proj.ResolveChapter(chapterCreateBefore)`, call `proj.CreateChapter(chapterCreateTitle, beforeID)`.
  - Else call `proj.CreateChapter(chapterCreateTitle, "")`.
- Add `sceneCreateCmd` (`Use: "create"`, flags `sceneCreateChapter` `--chapter`, `sceneCreateAfter` `--after` [default `-1` meaning append], `sceneCreateTitle` `--title`):
  - Resolve target chapter (defaulting to last chapter in `proj.Manifest.ChapterOrder`).
  - Compute `afterIdx`: if `sceneCreateAfter >= 0`, use `sceneCreateAfter`; else load chapter and use `len(ch.Scenes)`.
  - Call `sc, err := proj.InsertSceneAfter(chID, afterIdx, sceneCreateTitle)`.
  - Print JSON (`id`, `chapterId`, `sceneInChap`, `title`) to `cmd.OutOrStdout()` or `fmt.Fprintf(cmd.OutOrStdout(), "Created scene %s (%s)\n", sc.ID, sc.Title)`.
  - Register `sceneCreateCmd` on `sceneCmd`.

- [ ] **Step 4: Run tests and lint to verify Task 3 passes**

Run: `CGO_ENABLED=0 go test -v -run TestCLIChapterCreateAfterAndSceneCreateInPlace ./cmd/novel/commands && CGO_ENABLED=0 go test ./cmd/novel/commands && golangci-lint run ./cmd/novel/...`
Expected: PASS, 0 lint issues.

- [ ] **Step 5: Commit Task 3**

```bash
git add cmd/novel/commands/chapter_scene.go cmd/novel/commands/chapter_scene_test.go
git commit -m "feat(cli): add --after/--before to chapter create and add scene create"
```

---

### Task 4: Canonical Actions, Blank-Slate Guide, Single-Pane `EditSceneDraft` & Live Break Indicators

**Files:**
- Create: `pkg/studio/drafting.go`
- Create: `pkg/studio/drafting_test.go`
- Modify: `pkg/studio/keymap.go`
- Modify: `pkg/studio/whichkey.go`
- Modify: `pkg/studio/editor.go`
- Modify: `pkg/studio/render.go`
- Modify: `pkg/studio/tui.go`

- [ ] **Step 1: Write failing tests for new canonical actions, blank-slate card, single-pane `EditSceneDraft` (`A`/`:draft`), and live break ghost dividers + header badge**

Create `pkg/studio/drafting_test.go`:

```go
package studio

import (
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/darkliquid/novel/pkg/core"
	"github.com/darkliquid/novel/pkg/storage"
)

func initBlankDraftingModel(t *testing.T) (*storage.Project, *Model) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "blank-book")
	proj, err := storage.InitProject(dir, "Fresh Draft", "Author", core.ProseFormatNEOHTML)
	if err != nil {
		t.Fatalf("InitProject: %v", err)
	}
	snap, err := BuildDataSnapshot(proj, false)
	if err != nil {
		t.Fatalf("BuildDataSnapshot: %v", err)
	}
	m := NewModel(snap, Options{View: ViewManuscript, Width: 120, Height: 30})
	return proj, m
}

func TestBlankSlateGuideContinuousDraftingAndLiveBreakIndicators(t *testing.T) {
	t.Parallel()

	_, m := initBlankDraftingModel(t)

	// 1. Empty scene renders the Blank-Slate Drafting Card with inline break & creation hints.
	blankFrame := ansi.Strip(RenderFrame(m.snap, m.State()))
	for _, want := range []string{"Enter", "scene break", "chapter break", "Space n s", "Space n c"} {
		if !strings.Contains(blankFrame, want) {
			t.Fatalf("blank-slate frame missing %q:\n%s", want, blankFrame)
		}
	}

	// 2. Pressing 'A' opens single-pane EditSceneDraft (NOT SplitOpen).
	_, _ = m.Update(tea.KeyPressMsg{Code: 'A', Text: "A"})
	if m.State().EditMode != EditSceneDraft || m.State().Mode != ModeInsert {
		t.Fatalf("expected EditSceneDraft/ModeInsert after A, got edit=%v mode=%v",
			m.State().EditMode, m.State().Mode)
	}
	if m.State().SplitOpen {
		t.Fatal("EditSceneDraft must stay single-pane without opening SplitOpen")
	}

	// 3. Clean Esc in EditSceneDraft exits immediately to NORMAL (does not pause).
	_, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	if m.State().EditMode != EditNone || m.State().DraftPaused || m.State().Mode != ModeNormal {
		t.Fatalf("clean Esc in EditSceneDraft should exit cleanly: edit=%v paused=%v mode=%v",
			m.State().EditMode, m.State().DraftPaused, m.State().Mode)
	}

	// 4. Typing a triple-newline scene break & quadruple-newline chapter break updates EditorBreakSummary & ghost dividers.
	_, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if m.State().EditMode != EditSceneDraft {
		t.Fatalf("Enter on empty scene should enter EditSceneDraft, got %v", m.State().EditMode)
	}
	m.editor.SetValue("Scene one.\n\n\nScene two.\n\n\n\nChapter two.")
	moveTextareaCursor(&m.editor, 7, 12)
	m.updateEditorLivePreview()

	if !strings.Contains(m.State().EditorBreakSummary, "+1 scene") ||
		!strings.Contains(m.State().EditorBreakSummary, "+1 chapter") {
		t.Fatalf("unexpected EditorBreakSummary: %q", m.State().EditorBreakSummary)
	}
	editFrame := ansi.Strip(RenderFrame(m.snap, m.State()))
	if !strings.Contains(editFrame, "scene break") || !strings.Contains(editFrame, "chapter break") {
		t.Fatalf("expected live ghost dividers in editor frame:\n%s", editFrame)
	}

	// 5. Dirty Esc in EditSceneDraft pauses without discarding; 'A' resumes it.
	_, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	if !m.State().DraftPaused || !m.State().EditorDirty || m.State().Mode != ModeNormal {
		t.Fatalf("dirty Esc in EditSceneDraft should pause: paused=%v dirty=%v mode=%v",
			m.State().DraftPaused, m.State().EditorDirty, m.State().Mode)
	}
	_, _ = m.Update(tea.KeyPressMsg{Code: 'A', Text: "A"})
	if m.State().DraftPaused || m.State().EditMode != EditSceneDraft || m.State().Mode != ModeInsert {
		t.Fatalf("A on paused EditSceneDraft should resume: paused=%v edit=%v mode=%v",
			m.State().DraftPaused, m.State().EditMode, m.State().Mode)
	}
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `CGO_ENABLED=0 go test -v -run TestBlankSlateGuideContinuousDraftingAndLiveBreakIndicators ./pkg/studio`
Expected: FAIL (`undefined: EditSceneDraft`, `EditorBreakSummary unknown field`).

- [ ] **Step 3: Implement canonical actions, `EditSceneDraft`, blank-slate card, and live break indicators**

1. **`pkg/studio/keymap.go` & `pkg/studio/whichkey.go`:**
   - Add action constants: `actionDraftScene = "draft_scene"`, `actionNewChapter = "new_chapter"`, `actionRenameChapter = "rename_chapter"`, `actionRenameScene = "rename_scene"`.
   - Add `key.Binding` fields on `studioKeyMap`: `DraftScene`, `NewChapter`, `RenameChapter`, `RenameScene`.
   - Register in `CanonicalActions()` (`commentNewBufferActions` / `editingAndViewActions`):
     - `draft_scene` (`catEditing`, `:draft`, Modal `["A", "<leader> b d"]`, Classic `["A"]`)
     - `new_chapter` (`catNew`, `:new-chapter`, Modal `["<leader> n c"]`, Classic `[]`)
     - `rename_chapter` (`catNew`, `:rename`, Modal `["<leader> n r"]`, Classic `[]`)
     - `rename_scene` (`catNew`, `:rename-scene`, Modal `["<leader> n t"]`, Classic `[]`)
   - Wire in `keyFieldTargets` and `shortWhichKeyLabel` (`"Draft Scene"`, `"New Chapter"`, `"Rename Ch"`, `"Rename Sc"`).
   - Add `actionDraftScene` to `isModalNonGlobalAction` in `pkg/studio/whichkey.go`.

2. **`pkg/studio/editor.go`:**
   - Add `EditSceneDraft` to `EditKind`; add `isFullSceneEditMode(k EditKind) bool { return isSceneRewriteMode(k) || k == EditSceneDraft }`; include `EditSceneDraft` in `isManuscriptEditMode`.
   - Set `ed.MaxHeight = 0` in `initEditorAndPrompt`.
   - In `beginManuscriptEdit`: if `len(sv.Scene.Paragraphs) == 0`, delegate directly to `m.beginSceneDraft()` so pressing `Enter`/`i`/`o`/`O` on an empty scene opens clean continuous drafting!
   - In `handleEditorKey` `EditorCancel`: when `m.state.EditMode == EditSceneDraft`, if `m.editor.Value() == m.editorOriginal` cancel immediately back to `NORMAL` (blur, release lease, clear state); else call `m.pauseSceneRewrite()` (pausing cleanly with `[MODIFIED]`).
   - Update `isSceneRewriteMode` call sites where paused-draft resume/save/discard applies to use `isFullSceneEditMode` (so `EditSceneDraft` shares `:w`, `:q!`, `Enter`/`i`/`A` resume, and `[MODIFIED]` indicator!).

3. **`pkg/studio/drafting.go`:**
   - Implement `beginSceneDraft() tea.Cmd` (acquires chapter lease, captures `preEditCache`, stays single-pane without touching `SplitOpen`, loads `serializeSceneMarkdown(sv.Scene)`, moves cursor to end, sets `EditMode = EditSceneDraft`, `Mode = ModeInsert`, updates live break indicators).
   - Implement `formatDraftBreakSummary(s storage.DraftBreakSummary) string` (returns e.g. `"[→ +1 scene · +1 chapter]"` or `"[→ rename ch]"` or `""`).
   - Implement `renderEditorViewWithBreakGuides(pal studioPalette, raw, baseView string, width, height, scrollY, cursorLogicalRow int, annots []storage.DraftBreakAnnotation) string`: maps logical line indices to visual row indices using the editor's wrapped line counts, and on any strictly blank non-cursor visible row matching an annotation renders a centered muted `── scene break ──` or `══ chapter break ══` ghost divider!
   - Implement `renderBlankSlateGuide(pal studioPalette, sv SceneViewData, st ViewState, colWidth int) string`: clean centered panel showing quick-start keys, inline break rules (`1 blank = ¶`, `2 blanks / *** = scene break`, `3+ blanks / # Title = chapter break`), and structure shortcuts (`Space n s`, `Space n c`, `Space n r`).

4. **`pkg/studio/render.go` & `pkg/studio/tui.go`:**
   - Add `EditorBreakSummary string` to `ViewState`.
   - In `renderEditorCard`: append `st.EditorBreakSummary` badge next to title when non-empty, and update the Markdown hint line to mention `1 blank: ¶  •  2 blanks/***: scene  •  3+ blanks/# Title: chapter`.
   - In `renderManuscript` & `renderZenManuscript`: render `renderBlankSlateGuide(pal, sv, st, colWidth)` when `len(sv.Scene.Paragraphs) == 0`.
   - Wire `m.keys.DraftScene` (`A`), `actionDraftScene`, and `:draft` in `pkg/studio/tui.go`.

- [ ] **Step 4: Run tests and lint to verify Task 4 passes**

Run: `CGO_ENABLED=0 go test -v -run TestBlankSlateGuideContinuousDraftingAndLiveBreakIndicators ./pkg/studio && CGO_ENABLED=0 go test ./pkg/studio && golangci-lint run ./pkg/studio/...`
Expected: PASS, 0 lint issues.

- [ ] **Step 5: Commit Task 4**

```bash
git add pkg/studio/drafting.go pkg/studio/drafting_test.go pkg/studio/keymap.go pkg/studio/whichkey.go pkg/studio/editor.go pkg/studio/render.go pkg/studio/tui.go
git commit -m "feat(studio): add blank-slate guide, single-pane EditSceneDraft, and live break indicators"
```

---

### Task 5: In-Place `New Scene`, `New Chapter`, `:rename` Prompts & Multi-Scene/Chapter Splice on `Ctrl+S`

**Files:**
- Modify: `pkg/studio/drafting.go`
- Modify: `pkg/studio/editor.go`
- Modify: `pkg/studio/tui.go`
- Modify: `pkg/studio/drafting_test.go`

- [ ] **Step 1: Write failing tests for in-place `Space n s`/`Space n c` (empty & titled), `:rename`/`:rename-scene`, and multi-scene/multi-chapter splice on `Ctrl+S`**

Append to `pkg/studio/drafting_test.go`:

```go
func TestInlineSceneAndChapterSplittingOnSave(t *testing.T) {
	t.Parallel()

	proj, m := initBlankDraftingModel(t)

	// 1. Draft 2 scenes + 1 new chapter from a blank project and save with Ctrl+S.
	_, _ = m.Update(tea.KeyPressMsg{Code: 'A', Text: "A"})
	m.editor.SetValue("# Opening Gambit\n\nPara one.\n\n\n## The Pier\n\nPara two.\n\n\n\n# Chapter Two\n\nNext chapter prose.")
	m.updateEditorLivePreview()
	_, _ = m.Update(tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl})

	if m.State().EditMode != EditNone || m.State().Mode != ModeNormal {
		t.Fatalf("expected NORMAL after Ctrl+S, got edit=%v mode=%v", m.State().EditMode, m.State().Mode)
	}
	reopened, err := storage.OpenProject(proj.Root)
	if err != nil {
		t.Fatalf("OpenProject: %v", err)
	}
	chs, err := reopened.LoadAllChapters()
	if err != nil {
		t.Fatalf("LoadAllChapters: %v", err)
	}
	if len(chs) != 2 {
		t.Fatalf("expected 2 chapters after inline split, got %d", len(chs))
	}
	if chs[0].Title != "Opening Gambit" || len(chs[0].Scenes) != 2 || chs[0].Scenes[1].Title != "The Pier" {
		t.Fatalf("ch0 unexpected: title=%q scenes=%+v", chs[0].Title, chs[0].Scenes)
	}
	if chs[1].Title != "Chapter Two" || len(chs[1].Scenes) != 1 || chs[1].Scenes[0].PlainText != "Next chapter prose." {
		t.Fatalf("ch1 unexpected: title=%q scenes=%+v", chs[1].Title, chs[1].Scenes)
	}
	// Studio focuses the last created scene (Ch 2.1).
	if m.snap.Scenes[m.State().SceneIdx].ChapterNum != 2 {
		t.Fatalf("expected focus on Ch 2 after split, got Ch %d", m.snap.Scenes[m.State().SceneIdx].ChapterNum)
	}

	// 2. Mid-scene split from EditParagraph moves trailing paragraphs into the new scene.
	m.jumpToSceneIndex(0, 0)
	// Add a second paragraph in Ch 1.1 first.
	_, _ = m.Update(tea.KeyPressMsg{Code: 'o', Text: "o"})
	m.editor.SetValue("Trailing para in scene 1.")
	_, _ = m.Update(tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl})
	// Now edit ¶1 and insert a scene break inside it.
	m.state.ParaIdx = 0
	_, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m.editor.SetValue("Para one part A.\n\n***\n\nPara one part B.")
	_, _ = m.Update(tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl})

	reCh0, _ := reopened.LoadChapter(chs[0].ID, 1)
	if len(reCh0.Scenes) != 3 {
		t.Fatalf("expected 3 scenes in ch0 after mid-scene split, got %d", len(reCh0.Scenes))
	}
	if !strings.Contains(reCh0.Scenes[1].PlainText, "Trailing para in scene 1.") {
		t.Fatalf("trailing para should move into new split scene, got: %q", reCh0.Scenes[1].PlainText)
	}
}

func TestInPlaceNewSceneNewChapterAndRenamePrompts(t *testing.T) {
	t.Parallel()

	proj, m := initBlankDraftingModel(t)

	// 1. Space n s + empty Enter creates persistent untitled scene 1.2 and enters EditSceneDraft.
	m.beginPrompt(PromptNewScene)
	_, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if m.State().EditMode != EditSceneDraft {
		t.Fatalf("expected EditSceneDraft after empty New Scene prompt, got %v", m.State().EditMode)
	}
	if len(m.snap.Scenes) != 2 || m.State().SceneIdx != 1 {
		t.Fatalf("expected 2 scenes focused on index 1, got len=%d idx=%d", len(m.snap.Scenes), m.State().SceneIdx)
	}
	_, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})

	// 2. Space n c + empty Enter creates Chapter 2 right after Chapter 1 and enters EditSceneDraft.
	m.beginPrompt(PromptNewChapter)
	_, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if m.State().EditMode != EditSceneDraft || m.snap.Scenes[m.State().SceneIdx].ChapterNum != 2 {
		t.Fatalf("expected EditSceneDraft on Ch 2, got edit=%v ch=%d",
			m.State().EditMode, m.snap.Scenes[m.State().SceneIdx].ChapterNum)
	}
	_, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})

	// 3. Inline colon :rename and :rename-scene update chapter and scene titles on disk.
	if !m.ExecuteJump(":rename Act Two") {
		t.Fatal("expected :rename Act Two to succeed")
	}
	if !m.ExecuteJump(":rename-scene The Crossing") {
		t.Fatal("expected :rename-scene The Crossing to succeed")
	}
	reopened, _ := storage.OpenProject(proj.Root)
	chs, _ := reopened.LoadAllChapters()
	if chs[1].Title != "Act Two" || chs[1].Scenes[0].Title != "The Crossing" {
		t.Fatalf("renamed titles not persisted: ch=%q sc=%q", chs[1].Title, chs[1].Scenes[0].Title)
	}
}
```

- [ ] **Step 2: Run tests to verify they fail**

Run: `CGO_ENABLED=0 go test -v -run 'TestInlineSceneAndChapterSplittingOnSave|TestInPlaceNewSceneNewChapterAndRenamePrompts' ./pkg/studio`
Expected: FAIL (`PromptNewChapter undefined`, inline splits flattened).

- [ ] **Step 3: Implement in-place prompts, inline colon args, and `commitManuscriptDraft` multi-scene/chapter splice**

1. **`pkg/studio/editor.go`:**
   - Add `PromptNewChapter`, `PromptRenameChapter`, `PromptRenameScene` to `PromptKind`.
   - In `beginPrompt`: configure prompts & placeholders (pre-filling active chapter title for `PromptRenameChapter` and active scene title for `PromptRenameScene`).
   - In `handlePromptKey`: allow empty `val == ""` for `PromptNewScene`, `PromptNewChapter`, and `PromptRenameScene`, dispatching to `m.submitNewScene(val)`, `m.submitNewChapter(val)`, `m.submitRenameChapter(val)`, `m.submitRenameScene(val)`.
   - Route `commitActiveEdit` (`EditParagraph`, `EditInsertBelow`, `EditInsertAbove`, `EditSceneDraft`, `EditScene`, `EditSceneClean`) through `m.commitManuscriptDraft()`.

2. **`pkg/studio/drafting.go`:**
   - Implement `submitNewScene(title string) tea.Cmd`: guards `guardOrClearPausedDraftForForm()`, opens project, calls `proj.InsertSceneAfter(sv.ChapterID, sv.Scene.SceneInChap, title)`, forces snapshot reload, focuses `inserted.ID`, sets `ViewManuscript`, sets `"created scene ..."`, and returns `m.beginSceneDraft()`.
   - Implement `submitNewChapter(title string) tea.Cmd`: guards `guardOrClearPausedDraftForForm()`, opens project, determines `afterChID` (active chapter or `""` if 0 scenes), calls `proj.InsertChapterAfter(afterChID, title)`, forces snapshot reload, focuses `newChID + "#s1"`, sets `ViewManuscript`, sets `"created chapter ..."`, and returns `m.beginSceneDraft()`.
   - Implement `submitRenameChapter(title string)` and `submitRenameScene(title string)` delegating to `proj.RenameChapter` / `proj.RenameScene`, reloading snapshot, preserving cursor, and setting confirmation `StatusBanner`.
   - Implement `commitManuscriptDraft() bool`:
     - Parses `blocks, err := storage.ParseDraftBlocks(m.editor.Value())`.
     - Handles empty buffer rules: full-scene modes (`EditSceneClean`, `EditScene`, `EditSceneDraft`) reject empty buffers (`emptyCleanSaveBanner` / `emptySceneProseBanner`); `EditParagraph` with empty buffer deletes active paragraph via existing splice.
     - Single-chapter vs multi-chapter splice:
       - Renames active chapter if `blocks[0].HasExplicitTitle`.
       - Computes `(headParas, tailParas)` from `ch.Scenes[scenePos].Paragraphs` for paragraph edit modes (`EditParagraph`/`EditInsertBelow`/`EditInsertAbove`), or `(nil, nil)` for full-scene modes.
       - Prepends `headParas` to `repScenes[0]` and appends `tailParas` to `repScenes[len(repScenes)-1]`.
       - When `len(blocks) == 1`: splices `repScenes` in place of `ch.Scenes[scenePos]`, shifts `SceneSheet`s > `scenePos+1` by `len(repScenes)-1`, applies any `DraftScene.Title`, saves chapter & sheets, records 2D human attribution on every updated/inserted scene.
       - When `len(blocks) > 1`: extracts `trailingScenes := slices.Clone(ch.Scenes[scenePos+1:])` and their `SceneSheet`s; saves `ch.ID` with `ch.Scenes[:scenePos]` + `repScenes` and its retained/updated sheets; loops `blocks[1..]` calling `proj.InsertChapterAfter(prevChID, b.Title)`, appending `trailingScenes` (and migrating their `SceneSheet`s) onto the final extra chapter, saving each new chapter & sheets and recording 2D human attribution on every created scene.
     - Calls `proj.RecalcWordCount()`, cleans up editor state & lease, reloads snapshot, focuses the last written/created scene, refreshes Ref baseline, keeps cursor visible, broadcasts focus, and sets summary `StatusBanner` (`"Saved Sc X.Y (+N scene(s), +M chapter(s))"`).

3. **`pkg/studio/tui.go`:**
   - Add `new_chapter`, `rename_chapter`, `rename_scene` cases to `executePromptOrEditAction`, `handleOverlayOrActionKey`, and `colonCommandActionID` (`"draft"`, `"new-chapter"`, `"rename"`, `"rename-chapter"`, `"rename-scene"`).
   - In `applyJumpQuery`: handle prefix forms `"new-scene "`, `"new-chapter "`, `"rename "`, `"rename-chapter "`, `"rename-scene "` to execute directly with the inline title argument without opening a redundant prompt.

- [ ] **Step 4: Run tests and lint to verify Task 5 passes**

Run: `CGO_ENABLED=0 go test -v -run 'TestInlineSceneAndChapterSplittingOnSave|TestInPlaceNewSceneNewChapterAndRenamePrompts' ./pkg/studio && CGO_ENABLED=0 go test ./pkg/studio && golangci-lint run ./pkg/studio/...`
Expected: PASS, 0 lint issues.

- [ ] **Step 5: Commit Task 5**

```bash
git add pkg/studio/drafting.go pkg/studio/drafting_test.go pkg/studio/editor.go pkg/studio/tui.go
git commit -m "feat(studio): add in-place new scene/chapter/rename and multi-break splice on save"
```

---

### Task 6: Documentation & Full Verification

**Files:**
- Modify: `docs/STUDIO.md`

- [ ] **Step 1: Update `docs/STUDIO.md`**

Update the following sections in `docs/STUDIO.md`:
1. **`NORMAL` Keymap & `Space n` / `Space b` Which-Key Menus:** Document `A` (`Space b d` / `:draft` — single-pane continuous full-scene drafting), `Space n s` (`:new-scene [title]` — inserts scene after current, empty Enter for untitled), `Space n c` (`:new-chapter [title]` — inserts chapter after current, empty Enter for `"Chapter N"`), `Space n r` (`:rename` / `:rename-chapter`), and `Space n t` (`:rename-scene`).
2. **`INSERT` Mode & Inline Scene/Chapter Breaks:** Document blank-slate drafting card, NEO blank-line breaks (`Enter×2` / 1 blank = ¶, `Enter×3` / 2 blanks = scene break, `Enter×4` / 3+ blanks = chapter break), Markdown markers (`***`/`---`/`___` = scene break, `# Title` = chapter break or leading chapter rename, `## Scene Title` = scene title), live ghost break dividers + header badge, and `EditSceneDraft` pause-on-dirty-`Esc` / instant-exit-on-clean-`Esc`.
3. **Unified `:` Command Bar:** Add `:draft`, `:new-chapter [title]`, `:rename [title]`, `:rename-chapter [title]`, `:rename-scene [title]`, and inline `:new-scene [title]`.

- [ ] **Step 2: Run full project checks, build, and `--once` TUI smoke renders**

Run:
```bash
golangci-lint run --timeout=5m ./...
CGO_ENABLED=0 go test -count=1 ./...
CGO_ENABLED=0 racedetector test -short -count=1 ./...
mise run vuln
mise run build
./novel-tui -p test-novel manuscript --once --width 80 --height 28
./novel-tui -p test-novel manuscript --once --width 140 --height 36
```
Expected: 0 lint issues, all tests and race detector tests pass, 0 vulnerabilities, clean binaries built, and both `--once` frames render cleanly.

- [ ] **Step 3: Commit documentation**

```bash
git add docs/STUDIO.md
git commit -m "docs(studio): document blank-slate drafting, inline breaks, and in-place creation"
```
