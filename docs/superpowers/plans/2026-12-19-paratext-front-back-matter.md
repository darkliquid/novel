# Front & Back Matter / Paratext & Per-Chapter Epigraphs Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Add first-class book-level Front & Back Matter (`copyright`, `dedication`, `epigraph`, `foreword`, `preface`, `introduction`, `authors_note`, `dramatis_personae`, `afterword`, `acknowledgments`, `appendix`, `glossary`, `about_author`, `also_by`, `custom`) and optional per-chapter epigraphs — excluded by construction from narrative analytics/word-goals/lint/RAG, exported with publishing-grade EPUB 3 / Omnibus / Markdown formatting, and manageable in Studio (`7:Matter` + `:epigraph`), CLI, MCP, and snapshots.

**Architecture:** Store paratext prose under `<project>/matter/<id>.(html|md)` indexed in `book.json` under `novel.frontMatter`, `novel.backMatter`, and `novel.chapterEpigraphs` so `ChapterOrder` and `LoadAllChapters()` remain 100% pure narrative chapters across all 25+ existing consumers. Isolate new code in `pkg/storage/matter.go`, `pkg/interop/epub_matter.go`, `cmd/novel/commands/matter.go`, `pkg/mcp/matter.go`, and `pkg/studio/matter.go` with minimal surgical hooks in shared files.

**Tech Stack:** Go (`CGO_ENABLED=0`), `charm.land/bubbletea/v2`, `charm.land/bubbles/v2`, `charm.land/lipgloss/v2`, `charm.land/huh/v2`, `github.com/spf13/cobra`, `github.com/modelcontextprotocol/go-sdk/mcp`, `mise` (`golangci-lint`, `govulncheck`, `go test`, `racedetector`).

**Design Spec:** [`docs/superpowers/specs/2026-12-19-paratext-front-back-matter-design.md`](../specs/2026-12-19-paratext-front-back-matter-design.md)

---

## File Structure

| File | Responsibility |
| :--- | :--- |
| `pkg/core/types.go` | `MatterPlacement`, `MatterKind`, `MatterEntry`, `ChapterEpigraph`, `MatterSection`, helper predicates (`ValidMatterKind`, `DefaultMatterPlacement`, `DefaultMatterTitle`, `IsPreTOCMatter`, `EffectiveMatterIncludeInTOC`, `MatterEPUBType`), `NovelMeta` paratext fields, and `Chapter.Epigraph`. |
| `pkg/storage/matter.go` *(new)* | Full paratext CRUD (`MatterPath`, `ListMatter`, `LoadMatter`, `LoadAllMatter`, `ResolveMatter`, `CreateMatter`, `SaveMatter`, `UpdateMatterMeta`, `ReorderMatter`, `MoveMatter`, `DeleteMatter`, `SetChapterEpigraph`). |
| `pkg/storage/project.go` | Populate `Chapter.Epigraph` in `LoadChapter` when `Manifest.Novel.ChapterEpigraphs[chapterID]` is non-empty. |
| `pkg/storage/matter_test.go` *(new)* | Unit tests for CRUD, reordering, cross-placement move, `ResolveMatter`, `SetChapterEpigraph`, `ProseFormatNEOHTML` & `ProseFormatMarkdown`, and narrative exclusion (`RecalcWordCount`, `LoadAllChapters`). |
| `pkg/snapshot/snapshot.go` | Archive and restore `matter/` files and paratext manifest metadata (`FrontMatter`, `BackMatter`, `ChapterEpigraphs`, `MatterHashes`) while keeping NEO snapshot `ChapterCount` & `Total` strictly narrative. |
| `pkg/snapshot/snapshot_test.go` | Regression test verifying snapshot + restore round-trips front/back matter and chapter epigraphs without inflating snapshot narrative word totals. |
| `pkg/interop/epub_matter.go` *(new)* | EPUB 3 matter XHTML rendering (`copyright`, `dedication`, `epigraph`, headed front/back matter with optional byline), chapter epigraph block rendering, EPUB 3 `<nav epub:type="landmarks">` builder, CSS rules for matter & epigraphs, and Markdown matter/epigraph helpers. |
| `pkg/interop/epub_export.go` | Add `ExcludeMatter bool` to `EPUBExportOptions`; wire pre-TOC prelims, post-TOC front matter, chapter epigraphs, `bodymatter` landmark on `ch-001.xhtml`, and back matter into spine, manifest, nav, NCX, and guide. |
| `pkg/interop/epub_omnibus.go` | Add `ExcludeMatter bool` to `OmnibusExportOptions`; include per-book front matter, chapter epigraphs, back matter, and nested TOC entries. |
| `pkg/interop/export.go` | Add `MarkdownExportOptions{ExcludeMatter bool}` & `ExportMarkdownWithOptions`; include front/back matter and chapter epigraph blockquotes in `ExportMarkdown`. |
| `pkg/interop/epub_matter_test.go` *(new)* | Tests verifying EPUB 3 spine order, `epub:type`, landmarks/`<guide>` pointing to `ch-001.xhtml`, TOC filtering, no drop caps on matter, chapter epigraph HTML, Omnibus nested matter, Markdown export, and `ExcludeMatter: true`. |
| `cmd/novel/commands/matter.go` *(new)* | `novel matter list|create|read|write|reorder|delete` and `novel chapter epigraph <chapter>` commands writing via `cmd.OutOrStdout()`. |
| `cmd/novel/commands/init_overview.go` | Show separate `Paratext:` summary line in `novel overview` (and `frontMatter`/`backMatter` in `--json`) while keeping narrative `WordCount` untouched. |
| `cmd/novel/commands/asset_viz_interop_mcp.go` | Add `--no-matter` flag to `novel export epub`, `novel export markdown`, and (via `registerEPUBExportFlags`) `novel series export-omnibus`. |
| `cmd/novel/commands/matter_test.go` *(new)* | CLI tests (`package commands` reusing `runCLI`) for `matter` subcommands, `chapter epigraph`, `overview`, and `--no-matter` exports. |
| `pkg/mcp/matter.go` *(new)* | `registerMatterTools()` exposing `matter_list`, `matter_read`, `matter_upsert`, `matter_delete`, and `chapter_epigraph` with `WritePolicy`, lock verification, and 2D AI attribution. |
| `pkg/mcp/server.go` | Register `s.registerMatterTools()` in `NewServer`. |
| `pkg/mcp/matter_test.go` *(new)* | MCP tool tests covering read/write, `WritePolicy` enforcement (`comment-only` / `ask` / `autonomous`), lock checks, and AI attribution. |
| `pkg/studiocore/state.go` | Add `ViewMatter ViewMode = "matter"` (aliases `"paratext"`, `"frontmatter"`, `"backmatter"`) and `FocusState.MatterID`. |
| `pkg/studiocore/snapshot.go` | Add `SceneViewData.ChapterEpigraph`, `DataSnapshot` (`FrontMatter`, `BackMatter`, `Matter`, `MatterWords`), and `matter/` watching in `ComputeDiskStampForProject`. |
| `pkg/studio/matter.go` *(new)* | `7:Matter` view renderer (Blank-Slate Paratext Card, wide two-column index + reading view, narrow selector strip), `EditMatterProse`, `huh` forms (`EditMatterNew`, `EditMatterMeta`, `EditChapterEpigraph`), `J`/`K` reorder, two-step `x` delete, and chapter-opener epigraph renderer for `1:Manuscript` & Zen. |
| `pkg/studio/matter_test.go` *(new)* | Studio tests covering `ViewMatter` rendering (empty & populated, wide & narrow), `huh` creation/meta/epigraph forms, prose editing + attribution, `J`/`K` reorder, `x` delete confirm, `1:Manuscript` Scene `X.1` epigraph display, and narrative stat/count isolation. |
| `pkg/studio/{core_aliases,keymap,whichkey,editor,form,mouse,render,tui}.go` | Wire `ViewMatter` (`7:Matter`), `EditMatterProse`/`EditMatterNew`/`EditMatterMeta`/`EditChapterEpigraph`, canonical actions (`view_matter`, `new_matter`, `edit_matter_meta`, `delete_matter`, `chapter_epigraph`), `<leader> m` Which-Key group, and Scene `X.1` epigraph block. |
| `docs/STUDIO.md`, `docs/ARCHITECTURE.md` | Document `7:Matter`, `<leader> m` / `:matter` / `:epigraph`, `matter/` storage, CLI `novel matter`, `--no-matter`, and MCP tools. |

---

## Code Standards Reminder (`.golangci.yml`)

Every Go file must pass `golangci-lint run ./...`:
- `funlen`: max 120 lines / 65 statements per function.
- `gocognit`: max 25; `cyclop`: max 30; `golines`: max 120 chars.
- `mnd`: extract named constants instead of magic numbers (`>= 2`).
- `gochecknoglobals` / `gochecknoinits`: no mutable package globals or `init()` under `pkg/`.
- `nonamedreturns`: keep return values unnamed.
- `exhaustive`: handle enum switches exhaustively (`MatterPlacement`, `MatterKind`, `ViewMode`, `EditKind`, `PromptKind`).
- **Never stage `test-novel/`**: always stage explicit paths with `git add <files...>`.

---

### Task 1: Core Paratext Types, `pkg/storage/matter.go` CRUD, Chapter Epigraphs & Snapshot Support

**Files:**
- Modify: `pkg/core/types.go`
- Create: `pkg/storage/matter.go`
- Modify: `pkg/storage/project.go`
- Create: `pkg/storage/matter_test.go`
- Modify: `pkg/snapshot/snapshot.go`
- Modify: `pkg/snapshot/snapshot_test.go`

- [ ] **Step 1: Write failing unit tests for matter CRUD, chapter epigraphs, narrative exclusion, and snapshots**

Create `pkg/storage/matter_test.go`:

```go
package storage_test

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/darkliquid/novel/pkg/core"
	"github.com/darkliquid/novel/pkg/storage"
)

func TestMatterCRUDReorderEpigraphsAndNarrativeExclusion(t *testing.T) {
	t.Parallel()

	for _, format := range []core.ProseFormat{core.ProseFormatNEOHTML, core.ProseFormatMarkdown} {
		t.Run(string(format), func(t *testing.T) {
			t.Parallel()
			dir := filepath.Join(t.TempDir(), "paratext-book")
			proj, err := storage.InitProject(dir, "Saltmarsh", "Author", format)
			if err != nil {
				t.Fatalf("InitProject: %v", err)
			}
			ch1 := proj.Manifest.ChapterOrder[0]
			if _, err := proj.SaveChapter(ch1, []core.Scene{{
				ID: ch1 + "#s1",
				Paragraphs: []core.Paragraph{{
					HTML:      `<p>One two three four five.</p>`,
					PlainText: `One two three four five.`,
				}},
			}}); err != nil {
				t.Fatalf("SaveChapter: %v", err)
			}

			// 1. Create front prelim (dedication -> pre-TOC, default IncludeInTOC=false),
			//    front prose (foreword -> post-TOC, default IncludeInTOC=true),
			//    and back matter (acknowledgments -> back, IncludeInTOC=true).
			ded, err := proj.CreateMatter("", core.MatterEntry{
				Kind: core.MatterDedication,
			}, "For everyone who kept the lantern lit.", true)
			if err != nil {
				t.Fatalf("CreateMatter dedication: %v", err)
			}
			if ded.Placement != core.MatterFront || !ded.PreTOC || ded.IncludeInTOC || ded.Title != "Dedication" {
				t.Fatalf("unexpected dedication: %+v", ded)
			}

			fw, err := proj.CreateMatter("", core.MatterEntry{
				Kind:        core.MatterForeword,
				Title:       "Foreword to the First Edition",
				Attribution: "Jane Critic",
			}, "An *essential* tale.\n\nSecond paragraph.", true)
			if err != nil {
				t.Fatalf("CreateMatter foreword: %v", err)
			}
			if fw.Placement != core.MatterFront || fw.PreTOC || !fw.IncludeInTOC || len(fw.Paragraphs) != 2 {
				t.Fatalf("unexpected foreword: %+v", fw)
			}

			ack, err := proj.CreateMatter("", core.MatterEntry{
				Kind: core.MatterAcknowledgments,
			}, "Thanks to my editor.", true)
			if err != nil {
				t.Fatalf("CreateMatter acknowledgments: %v", err)
			}
			if ack.Placement != core.MatterBack || ack.PreTOC || !ack.IncludeInTOC {
				t.Fatalf("unexpected acknowledgments: %+v", ack)
			}

			// 2. Per-chapter epigraph persists on LoadChapter and clears on empty text.
			if err := proj.SetChapterEpigraph(ch1, core.ChapterEpigraph{
				Text:        "The sea remembers every debt.",
				Attribution: "Old Silby Proverb",
			}); err != nil {
				t.Fatalf("SetChapterEpigraph: %v", err)
			}

			// 3. Narrative exclusion: RecalcWordCount and LoadAllChapters count ONLY narrative words (5).
			nWords, err := proj.RecalcWordCount()
			if err != nil {
				t.Fatalf("RecalcWordCount: %v", err)
			}
			if nWords != 5 {
				t.Fatalf("RecalcWordCount = %d, want 5 (paratext must be excluded)", nWords)
			}
			chs, err := proj.LoadAllChapters()
			if err != nil || len(chs) != 1 {
				t.Fatalf("LoadAllChapters = %d err=%v, want 1 chapter", len(chs), err)
			}
			if chs[0].Epigraph == nil || chs[0].Epigraph.Text != "The sea remembers every debt." ||
				chs[0].Epigraph.Attribution != "Old Silby Proverb" {
				t.Fatalf("unexpected chapter epigraph: %+v", chs[0].Epigraph)
			}

			// 4. ResolveMatter, SaveMatter, ReorderMatter, MoveMatter, UpdateMatterMeta, DeleteMatter.
			resolved, err := proj.ResolveMatter("foreword")
			if err != nil || resolved.ID != fw.ID {
				t.Fatalf("ResolveMatter(foreword) = %+v err=%v", resolved, err)
			}
			if _, err := proj.SaveMatter(fw.ID, "Updated **foreword** prose.", true); err != nil {
				t.Fatalf("SaveMatter: %v", err)
			}
			if err := proj.ReorderMatter(core.MatterFront, []string{fw.ID, ded.ID}); err != nil {
				t.Fatalf("ReorderMatter: %v", err)
			}
			frontEntries := proj.ListMatter(core.MatterFront)
			if !slices.Equal([]string{frontEntries[0].ID, frontEntries[1].ID}, []string{fw.ID, ded.ID}) {
				t.Fatalf("reordered front = %+v", frontEntries)
			}
			if _, err := proj.MoveMatter(fw.ID, 1); err != nil {
				t.Fatalf("MoveMatter: %v", err)
			}
			incTOC := true
			moved, err := proj.UpdateMatterMeta(
				ded.ID, core.MatterFront, core.MatterDedication, "For Friends", "", &incTOC,
			)
			if err != nil || !moved.IncludeInTOC || moved.Title != "For Friends" {
				t.Fatalf("UpdateMatterMeta = %+v err=%v", moved, err)
			}

			reopened, err := storage.OpenProject(dir)
			if err != nil {
				t.Fatalf("OpenProject: %v", err)
			}
			front, back, err := reopened.LoadAllMatter()
			if err != nil || len(front) != 2 || len(back) != 1 {
				t.Fatalf("LoadAllMatter = (%d, %d) err=%v", len(front), len(back), err)
			}
			if !strings.Contains(front[1].PlainText, "Updated foreword prose.") {
				t.Fatalf("persisted foreword plain = %q", front[1].PlainText)
			}

			if err := reopened.DeleteMatter(ack.ID); err != nil {
				t.Fatalf("DeleteMatter: %v", err)
			}
			if _, backAfter, err := reopened.LoadAllMatter(); err != nil || len(backAfter) != 0 {
				t.Fatalf("expected 0 back matter after delete, got %d err=%v", len(backAfter), err)
			}
			if err := reopened.SetChapterEpigraph(ch1, core.ChapterEpigraph{}); err != nil {
				t.Fatalf("clear epigraph: %v", err)
			}
			chReloaded, _ := reopened.LoadChapter(ch1, 1)
			if chReloaded.Epigraph != nil {
				t.Fatalf("expected cleared epigraph, got %+v", chReloaded.Epigraph)
			}
		})
	}
}
```

And append `TestSnapshotPreservesMatterAndChapterEpigraphs` to `pkg/snapshot/snapshot_test.go`:

```go
func TestSnapshotPreservesMatterAndChapterEpigraphs(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "snap-matter")
	proj, err := storage.InitProject(dir, "Snap Book", "Author", core.ProseFormatNEOHTML)
	if err != nil {
		t.Fatalf("InitProject: %v", err)
	}
	ch1 := proj.Manifest.ChapterOrder[0]
	if _, err := proj.SaveChapter(ch1, []core.Scene{{
		ID:         ch1 + "#s1",
		Paragraphs: []core.Paragraph{{HTML: `<p>Alpha beta gamma.</p>`, PlainText: "Alpha beta gamma."}},
	}}); err != nil {
		t.Fatalf("SaveChapter: %v", err)
	}
	fw, err := proj.CreateMatter("", core.MatterEntry{Kind: core.MatterForeword}, "Original foreword words here.", true)
	if err != nil {
		t.Fatalf("CreateMatter: %v", err)
	}
	if err := proj.SetChapterEpigraph(ch1, core.ChapterEpigraph{Text: "First epigraph.", Attribution: "A"}); err != nil {
		t.Fatalf("SetChapterEpigraph: %v", err)
	}

	info, err := snapshot.CreateSnapshot(proj, "m")
	if err != nil {
		t.Fatalf("CreateSnapshot: %v", err)
	}
	if info.TotalWords != 3 || info.ChapterCount != 1 {
		t.Fatalf("snapshot totals must stay narrative-only: got words=%d ch=%d", info.TotalWords, info.ChapterCount)
	}

	// Mutate matter & epigraph, then restore snapshot.
	if _, err := proj.SaveMatter(fw.ID, "Changed foreword.", true); err != nil {
		t.Fatalf("SaveMatter: %v", err)
	}
	if err := proj.SetChapterEpigraph(ch1, core.ChapterEpigraph{Text: "Changed."}); err != nil {
		t.Fatalf("SetChapterEpigraph: %v", err)
	}
	if err := snapshot.RestoreSnapshot(proj, info.Name); err != nil {
		t.Fatalf("RestoreSnapshot: %v", err)
	}
	reopened, err := storage.OpenProject(dir)
	if err != nil {
		t.Fatalf("OpenProject: %v", err)
	}
	restoredFW, err := reopened.LoadMatter(fw.ID)
	if err != nil || !strings.Contains(restoredFW.PlainText, "Original foreword words here.") {
		t.Fatalf("restored foreword = %+v err=%v", restoredFW, err)
	}
	chRestored, _ := reopened.LoadChapter(ch1, 1)
	if chRestored.Epigraph == nil || chRestored.Epigraph.Text != "First epigraph." {
		t.Fatalf("restored epigraph = %+v", chRestored.Epigraph)
	}
}
```

- [ ] **Step 2: Run tests to verify red**

Run: `CGO_ENABLED=0 go test -v -run TestMatterCRUDReorderEpigraphsAndNarrativeExclusion ./pkg/storage`
Expected: FAIL (`undefined: core.MatterPlacement`, `undefined: core.MatterKind`, etc.).

- [ ] **Step 3: Implement core types (`pkg/core/types.go`), storage helpers (`pkg/storage/matter.go`, `pkg/storage/project.go`), and snapshot support (`pkg/snapshot/snapshot.go`)**

1. **`pkg/core/types.go`:**
   - Add `MatterPlacement` (`MatterFront`, `MatterBack`), `MatterKind` (all 15 kinds), `MatterEntry`, `ChapterEpigraph`, `MatterSection`.
   - Add pure helper functions (no mutable package globals — return fresh slices or use exhaustive `switch` statements!):
     - `AllMatterKinds() []MatterKind`
     - `ValidMatterKind(k MatterKind) bool`
     - `ValidMatterPlacement(p MatterPlacement) bool`
     - `DefaultMatterPlacement(k MatterKind) MatterPlacement`
     - `DefaultMatterTitle(k MatterKind) string`
     - `IsPreTOCMatter(p MatterPlacement, k MatterKind) bool`
     - `EffectiveMatterIncludeInTOC(p MatterPlacement, entry MatterEntry) bool`
     - `MatterEPUBType(p MatterPlacement, k MatterKind) string`
   - Add `FrontMatter []MatterEntry`, `BackMatter []MatterEntry`, `ChapterEpigraphs map[string]ChapterEpigraph` to `NovelMeta`.
   - Add `Epigraph *ChapterEpigraph` to `Chapter`.

2. **`pkg/storage/matter.go`:**
   - Implement `MatterPath(id string) string`, `ListMatter(placement core.MatterPlacement) []core.MatterEntry`, `LoadMatter(id string) (core.MatterSection, error)`, `LoadAllMatter() ([]core.MatterSection, []core.MatterSection, error)`, `ResolveMatter(ref string) (core.MatterSection, error)`, `CreateMatter(placement core.MatterPlacement, entry core.MatterEntry, rawContent string, isMarkdown bool) (core.MatterSection, error)`, `SaveMatter(id, rawContent string, isMarkdown bool) (core.MatterSection, error)`, `UpdateMatterMeta(id string, placement core.MatterPlacement, kind core.MatterKind, title, attribution string, includeInTOC *bool) (core.MatterSection, error)`, `ReorderMatter(placement core.MatterPlacement, orderedIDs []string) error`, `MoveMatter(id string, delta int) (int, error)`, `DeleteMatter(id string) error`, and `SetChapterEpigraph(chapterID string, ep core.ChapterEpigraph) error`.
   - Validate all IDs via `validateRelativeID` to prevent path traversal; write `matter/<id>.(html|md)` atomically before mutating `Manifest.Novel`; keep functions short and shallow.

3. **`pkg/storage/project.go`:**
   - In `LoadChapter`, if `p.Manifest.Novel != nil` and `ep, ok := p.Manifest.Novel.ChapterEpigraphs[chapterID]; ok && strings.TrimSpace(ep.Text) != ""`, copy `epCopy := ep` and set `Epigraph: &epCopy` on the returned `core.Chapter`.

4. **`pkg/snapshot/snapshot.go`:**
   - Extend `NEOSnapshotManifest` with `FrontMatter []core.MatterEntry`, `BackMatter []core.MatterEntry`, `ChapterEpigraphs map[string]core.ChapterEpigraph`, `MatterHashes map[string]string` (`omitempty`).
   - In `CreateSnapshot`: copy existing `matter/<id>.*` files to `<snapDir>/matter/<file>`, populate those manifest fields (leaving `ChapterCount` and `Total` strictly narrative!).
   - In `RestoreSnapshot`: if `m.FrontMatter != nil || m.BackMatter != nil || m.ChapterEpigraphs != nil`, restore `<snapDir>/matter/*` files to `<proj>/matter/` and restore `Novel.FrontMatter`, `Novel.BackMatter`, `Novel.ChapterEpigraphs` before `SaveManifest()`.

- [ ] **Step 4: Run tests and lint to verify Task 1 passes**

Run: `CGO_ENABLED=0 go test -count=1 ./pkg/core ./pkg/storage ./pkg/snapshot && golangci-lint run ./pkg/core/... ./pkg/storage/... ./pkg/snapshot/...`
Expected: PASS, 0 lint issues.

- [ ] **Step 5: Commit Task 1**

```bash
git add pkg/core/types.go pkg/storage/matter.go pkg/storage/project.go pkg/storage/matter_test.go pkg/snapshot/snapshot.go pkg/snapshot/snapshot_test.go
git commit -m "feat(storage): add front/back matter paratext, chapter epigraphs, and snapshot support"
```

---

### Task 2: Publishing-Grade EPUB 3, Omnibus EPUB & Markdown Export

**Files:**
- Create: `pkg/interop/epub_matter.go`
- Modify: `pkg/interop/epub_export.go`
- Modify: `pkg/interop/epub_omnibus.go`
- Modify: `pkg/interop/export.go`
- Create: `pkg/interop/epub_matter_test.go`

- [ ] **Step 1: Write failing tests for EPUB 3 spine/landmarks/CSS/epigraphs, Omnibus EPUB, Markdown export, and `ExcludeMatter`**

Create `pkg/interop/epub_matter_test.go`:

```go
package interop_test

import (
	"archive/zip"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/darkliquid/novel/pkg/core"
	"github.com/darkliquid/novel/pkg/interop"
	"github.com/darkliquid/novel/pkg/storage"
)

func readZipString(t *testing.T, zipPath, entryName string) string {
	t.Helper()
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		t.Fatalf("open zip %s: %v", zipPath, err)
	}
	defer func() { _ = zr.Close() }()
	for _, f := range zr.File {
		if f.Name == entryName {
			rc, err := f.Open()
			if err != nil {
				t.Fatalf("open entry %s: %v", entryName, err)
			}
			defer func() { _ = rc.Close() }()
			b, _ := io.ReadAll(rc)
			return string(b)
		}
	}
	t.Fatalf("entry %q not found in %s", entryName, zipPath)
	return ""
}

func TestEPUB3OmnibusAndMarkdownExportsWithParatext(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "paratext-epub")
	proj, err := storage.InitProject(dir, "Saltmarsh", "Clara", core.ProseFormatNEOHTML)
	if err != nil {
		t.Fatalf("InitProject: %v", err)
	}
	ch1 := proj.Manifest.ChapterOrder[0]
	if _, err := proj.SaveChapter(ch1, []core.Scene{{
		ID:         ch1 + "#s1",
		Paragraphs: []core.Paragraph{{HTML: `<p>Rain fell on the pier.</p>`, PlainText: "Rain fell on the pier."}},
	}}); err != nil {
		t.Fatalf("SaveChapter: %v", err)
	}
	if _, err := proj.CreateMatter("", core.MatterEntry{Kind: core.MatterCopyright}, "Copyright 2026 Clara.", true); err != nil {
		t.Fatalf("CreateMatter copyright: %v", err)
	}
	if _, err := proj.CreateMatter("", core.MatterEntry{Kind: core.MatterDedication}, "For the night watch.", true); err != nil {
		t.Fatalf("CreateMatter dedication: %v", err)
	}
	if _, err := proj.CreateMatter("", core.MatterEntry{
		Kind:        core.MatterEpigraph,
		Attribution: "Old Proverb",
	}, "Silence carries far over salt water.", true); err != nil {
		t.Fatalf("CreateMatter epigraph: %v", err)
	}
	if _, err := proj.CreateMatter("", core.MatterEntry{
		Kind:        core.MatterForeword,
		Attribution: "Guest Author",
	}, "A note before the story begins.", true); err != nil {
		t.Fatalf("CreateMatter foreword: %v", err)
	}
	if _, err := proj.CreateMatter("", core.MatterEntry{Kind: core.MatterAfterword}, "Looking back.", true); err != nil {
		t.Fatalf("CreateMatter afterword: %v", err)
	}
	if err := proj.SetChapterEpigraph(ch1, core.ChapterEpigraph{
		Text:        "Beware the tide.",
		Attribution: "Harbour Log",
	}); err != nil {
		t.Fatalf("SetChapterEpigraph: %v", err)
	}

	// 1. Single-book EPUB 3 export.
	epubPath := filepath.Join(t.TempDir(), "saltmarsh.epub")
	words, err := interop.ExportEPUB(proj, epubPath, interop.EPUBExportOptions{})
	if err != nil {
		t.Fatalf("ExportEPUB: %v", err)
	}
	if words != 5 {
		t.Fatalf("ExportEPUB narrative words = %d, want 5", words)
	}

	opf := readZipString(t, epubPath, "OEBPS/content.opf")
	// Spine order: titlepage -> fm001..fm003 (pre-TOC) -> nav -> fm004 (foreword) -> ch001 -> bm001 (afterword).
	idxTitle := strings.Index(opf, `idref="titlepage"`)
	idxPre := strings.Index(opf, `idref="fm001"`)
	idxNav := strings.Index(opf, `idref="nav"`)
	idxPost := strings.Index(opf, `idref="fm004"`)
	idxCh1 := strings.Index(opf, `idref="ch001"`)
	idxBack := strings.Index(opf, `idref="bm001"`)
	if !(idxTitle < idxPre && idxPre < idxNav && idxNav < idxPost && idxPost < idxCh1 && idxCh1 < idxBack) {
		t.Fatalf("unexpected OPF spine order:\n%s", opf)
	}
	if !strings.Contains(opf, `<reference type="text" title="Beginning" href="ch-001.xhtml"/>`) {
		t.Fatalf("guide text reference must point to ch-001.xhtml:\n%s", opf)
	}

	nav := readZipString(t, epubPath, "OEBPS/nav.xhtml")
	if strings.Contains(nav, "Copyright") || strings.Contains(nav, "Dedication") {
		t.Fatalf("pre-TOC prelims should not appear in TOC by default:\n%s", nav)
	}
	if !strings.Contains(nav, "Foreword") || !strings.Contains(nav, "Afterword") {
		t.Fatalf("post-TOC front & back matter missing from TOC:\n%s", nav)
	}
	if !strings.Contains(nav, `epub:type="landmarks"`) || !strings.Contains(nav, `epub:type="bodymatter" href="ch-001.xhtml"`) {
		t.Fatalf("landmarks missing bodymatter -> ch-001.xhtml:\n%s", nav)
	}

	fm1 := readZipString(t, epubPath, "OEBPS/fm-001.xhtml")
	if !strings.Contains(fm1, `epub:type="copyright-page"`) || strings.Contains(fm1, "<h1>") || strings.Contains(fm1, "dropcap") {
		t.Fatalf("unexpected copyright XHTML:\n%s", fm1)
	}
	fm4 := readZipString(t, epubPath, "OEBPS/fm-004.xhtml")
	if !strings.Contains(fm4, `epub:type="foreword"`) || !strings.Contains(fm4, "Guest Author") || strings.Contains(fm4, "dropcap") {
		t.Fatalf("unexpected foreword XHTML:\n%s", fm4)
	}
	ch1XHTML := readZipString(t, epubPath, "OEBPS/ch-001.xhtml")
	if !strings.Contains(ch1XHTML, `class="chapter-epigraph"`) ||
		!strings.Contains(ch1XHTML, "Beware the tide.") ||
		!strings.Contains(ch1XHTML, "Harbour Log") ||
		!strings.Contains(ch1XHTML, "dropcap") {
		t.Fatalf("unexpected chapter 1 XHTML:\n%s", ch1XHTML)
	}

	// 2. ExcludeMatter: true omits all matter and chapter epigraphs.
	noMatterEPUB := filepath.Join(t.TempDir(), "nomatter.epub")
	if _, err := interop.ExportEPUB(proj, noMatterEPUB, interop.EPUBExportOptions{ExcludeMatter: true}); err != nil {
		t.Fatalf("ExportEPUB ExcludeMatter: %v", err)
	}
	opfNo := readZipString(t, noMatterEPUB, "OEBPS/content.opf")
	if strings.Contains(opfNo, "fm001") || strings.Contains(opfNo, "bm001") {
		t.Fatalf("ExcludeMatter EPUB still contains matter:\n%s", opfNo)
	}
	ch1No := readZipString(t, noMatterEPUB, "OEBPS/ch-001.xhtml")
	if strings.Contains(ch1No, "chapter-epigraph") {
		t.Fatalf("ExcludeMatter EPUB still contains chapter epigraph:\n%s", ch1No)
	}

	// 3. Markdown export (with matter vs ExcludeMatter).
	mdPath := filepath.Join(t.TempDir(), "saltmarsh.md")
	if _, err := interop.ExportMarkdown(proj, mdPath); err != nil {
		t.Fatalf("ExportMarkdown: %v", err)
	}
	mdBytes, _ := os.ReadFile(mdPath)
	mdStr := string(mdBytes)
	if !strings.Contains(mdStr, "For the night watch.") || !strings.Contains(mdStr, "Beware the tide.") ||
		!strings.Contains(mdStr, "Looking back.") {
		t.Fatalf("ExportMarkdown missing paratext:\n%s", mdStr)
	}
	mdNoPath := filepath.Join(t.TempDir(), "saltmarsh-nomatter.md")
	if _, err := interop.ExportMarkdownWithOptions(proj, mdNoPath, interop.MarkdownExportOptions{ExcludeMatter: true}); err != nil {
		t.Fatalf("ExportMarkdownWithOptions: %v", err)
	}
	mdNoBytes, _ := os.ReadFile(mdNoPath)
	if strings.Contains(string(mdNoBytes), "For the night watch.") || strings.Contains(string(mdNoBytes), "Beware the tide.") {
		t.Fatalf("ExcludeMatter Markdown still contains paratext:\n%s", string(mdNoBytes))
	}

	// 4. Omnibus EPUB includes per-book matter & epigraphs unless ExcludeMatter is set.
	omniPath := filepath.Join(t.TempDir(), "omni.epub")
	if _, err := interop.ExportOmnibusEPUB([]*storage.Project{proj}, omniPath, interop.OmnibusExportOptions{}); err != nil {
		t.Fatalf("ExportOmnibusEPUB: %v", err)
	}
	omniOPF := readZipString(t, omniPath, "OEBPS/content.opf")
	if !strings.Contains(omniOPF, "b001-fm001") || !strings.Contains(omniOPF, "b001-bm001") {
		t.Fatalf("Omnibus EPUB missing per-book matter:\n%s", omniOPF)
	}
}
```

- [ ] **Step 2: Run test to verify red**

Run: `CGO_ENABLED=0 go test -v -run TestEPUB3OmnibusAndMarkdownExportsWithParatext ./pkg/interop`
Expected: FAIL (`unknown field ExcludeMatter`).

- [ ] **Step 3: Implement `pkg/interop/epub_matter.go` and wire `epub_export.go`, `epub_omnibus.go`, `export.go`**

1. **`pkg/interop/epub_matter.go`:**
   - Define `epubMatterBundle{preTOC, postTOC, back []epubChapterFile}` (reusing `epubChapterFile` with an added `includeInTOC bool` field!).
   - Implement `buildEPUBMatterFiles(proj *storage.Project, prefix, lang string, exclude bool) (epubMatterBundle, error)`:
     - When `exclude`, returns empty bundle.
     - Loads `front, back, err := proj.LoadAllMatter()`.
     - Renders each `core.MatterSection` via `renderEPUBMatterXHTML(sec, lang)`:
       - Uses `core.MatterEPUBType(sec.Placement, sec.Kind)`.
       - `copyright`: `<section epub:type="copyright-page" class="matter matter-copyright">`, no `<h1>`, flush paragraphs (`applyDropCap = false`).
       - `dedication`: `<section epub:type="dedication" class="matter matter-dedication">`, no `<h1>`, centered italic.
       - `epigraph`: `<section epub:type="epigraph" class="matter matter-epigraph"><div class="epigraph-block">...` + optional `<p class="epigraph-attr">` with em-dash if missing.
       - All other kinds: `<section epub:type="..." class="matter matter-<kind>">`, `<h1>Title</h1>`, optional `<p class="byline">Attribution</p>`, flush first paragraph (`applyDropCap = false`).
   - Implement `renderEPUBChapterEpigraph(ep *core.ChapterEpigraph) string` emitting `<div class="chapter-epigraph" epub:type="epigraph">...</div>` with XML-escaped lines and optional right-aligned `<p class="epigraph-attr">`.
   - Implement `epubMatterCSS() string` for `.matter-copyright`, `.matter-dedication`, `.matter-epigraph`, `.epigraph-block`, `.epigraph-attr`, `.byline`, `.chapter-epigraph`.
   - Implement `writeEPUBLandmarksNav(sb *strings.Builder, cfg epubResolvedConfig, firstChapterHref string)` emitting `<nav epub:type="landmarks" hidden="hidden">`.
   - Implement `writeMarkdownMatterSection(sb *strings.Builder, sec core.MatterSection)` and `writeMarkdownChapterEpigraph(sb *strings.Builder, ep *core.ChapterEpigraph)`.

2. **`pkg/interop/epub_export.go`:**
   - Add `ExcludeMatter bool` to `EPUBExportOptions` and `includeInTOC bool` to `epubChapterFile`.
   - In `ExportEPUB`: build `matterBundle`, pass `excludeMatter` into `buildEPUBChapterFiles` (so chapter 1 uses `epub:type="chapter bodymatter"` and renders chapter epigraph when `!excludeMatter`).
   - Append `epubMatterCSS()` to `renderEPUBCSS`.
   - Update `writeEPUBEntries`, `renderEPUBNavXHTML` (TOC lists `postTOC` + `preTOC` items with `includeInTOC == true` + chapters + `back` with `includeInTOC == true`, PLUS `<nav epub:type="landmarks" hidden="hidden">` with `bodymatter` -> `ch-001.xhtml`), `renderEPUBNCX`, `writeEPUBOPFManifest`, and `writeEPUBOPFSpineAndGuide` (spine: `cover` -> `titlepage` -> `preTOC` -> `nav` -> `postTOC` -> `chapters` -> `back`; `<guide>` `text` -> `ch-001.xhtml`).

3. **`pkg/interop/epub_omnibus.go`:**
   - Add `ExcludeMatter bool` to `OmnibusExportOptions`; add `frontFiles []epubChapterFile` and `backFiles []epubChapterFile` to `omnibusBookSection`.
   - In `buildOmnibusBookSections`: call `buildEPUBMatterFiles(proj, fmt.Sprintf("b%03d-", bIdx), meta.language, opts.ExcludeMatter)` and pass `!opts.ExcludeMatter` when rendering chapter XHTML.
   - Emit each book's `frontFiles`, `chapters`, and `backFiles` into zip entries, OPF manifest, OPF spine, and nested TOC / NCX (respecting `includeInTOC`).

4. **`pkg/interop/export.go`:**
   - Add `type MarkdownExportOptions struct { ExcludeMatter bool }` and `ExportMarkdownWithOptions(proj *storage.Project, outPath string, opts MarkdownExportOptions) (int, error)`.
   - Keep `ExportMarkdown(proj, outPath)` calling `ExportMarkdownWithOptions(proj, outPath, MarkdownExportOptions{})`.

- [ ] **Step 4: Run tests and lint to verify Task 2 passes**

Run: `CGO_ENABLED=0 go test -count=1 ./pkg/interop && golangci-lint run ./pkg/interop/...`
Expected: PASS, 0 lint issues.

- [ ] **Step 5: Commit Task 2**

```bash
git add pkg/interop/epub_matter.go pkg/interop/epub_export.go pkg/interop/epub_omnibus.go pkg/interop/export.go pkg/interop/epub_matter_test.go
git commit -m "feat(interop): export front/back matter and chapter epigraphs in EPUB 3, omnibus, and Markdown"
```

---

### Task 3: CLI Parity (`novel matter ...`, `novel chapter epigraph`, `novel overview` & `--no-matter`)

**Files:**
- Create: `cmd/novel/commands/matter.go`
- Modify: `cmd/novel/commands/init_overview.go`
- Modify: `cmd/novel/commands/asset_viz_interop_mcp.go`
- Create: `cmd/novel/commands/matter_test.go`

- [ ] **Step 1: Write failing CLI tests in `cmd/novel/commands/matter_test.go` (`package commands`)**

Create `cmd/novel/commands/matter_test.go`:

```go
package commands

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/darkliquid/novel/pkg/core"
	"github.com/darkliquid/novel/pkg/storage"
)

func resetMatterCLIFlags() {
	matterListPlacement = ""
	matterCreateKind = ""
	matterCreatePlacement = ""
	matterCreateTitle = ""
	matterCreateAttribution = ""
	matterCreateFile = ""
	matterCreateTOC = false
	matterCreateNoTOC = false
	matterWriteFile = ""
	matterWriteTitle = ""
	matterWriteAttribution = ""
	matterWriteTOC = false
	matterWriteNoTOC = false
	matterReorderPlacement = ""
	chapterEpigraphText = ""
	chapterEpigraphFile = ""
	chapterEpigraphAttr = ""
	chapterEpigraphClear = false
	exportMarkdownNoMatter = false
	exportEPUBFlags.noMatter = false
}

func runMatterCLI(t *testing.T, args ...string) (string, error) {
	t.Helper()
	resetMatterCLIFlags()
	t.Cleanup(resetMatterCLIFlags)
	return runCLI(t, args...)
}

func TestCLIMatterChapterEpigraphOverviewAndNoMatterExports(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "cli-matter")
	proj, err := storage.InitProject(dir, "Saltmarsh", "Clara", core.ProseFormatNEOHTML)
	if err != nil {
		t.Fatalf("InitProject: %v", err)
	}
	ch1 := proj.Manifest.ChapterOrder[0]
	if _, err := proj.SaveChapter(ch1, []core.Scene{{
		ID:         ch1 + "#s1",
		Paragraphs: []core.Paragraph{{HTML: `<p>Chapter one prose.</p>`, PlainText: "Chapter one prose."}},
	}}); err != nil {
		t.Fatalf("SaveChapter: %v", err)
	}

	srcFile := filepath.Join(t.TempDir(), "foreword.md")
	if err := os.WriteFile(srcFile, []byte("Welcome to Saltmarsh."), 0o600); err != nil {
		t.Fatalf("write srcFile: %v", err)
	}

	// 1. novel matter create --kind foreword --file ... --json
	out, err := runMatterCLI(
		t, "-p", dir, "--json", "matter", "create",
		"--kind", "foreword", "--attribution", "Guest", "--file", srcFile,
	)
	if err != nil {
		t.Fatalf("matter create: %v", err)
	}
	var created core.MatterSection
	if err := json.Unmarshal([]byte(out), &created); err != nil {
		t.Fatalf("unmarshal created matter %q: %v", out, err)
	}
	if created.Placement != core.MatterFront || created.Kind != core.MatterForeword || created.Attribution != "Guest" {
		t.Fatalf("unexpected created matter: %+v", created)
	}

	// 2. novel matter list & read
	listOut, err := runMatterCLI(t, "-p", dir, "matter", "list")
	if err != nil || !strings.Contains(listOut, "Foreword") {
		t.Fatalf("matter list = %q err=%v", listOut, err)
	}
	readOut, err := runMatterCLI(t, "-p", dir, "matter", "read", created.ID)
	if err != nil || !strings.Contains(readOut, "Welcome to Saltmarsh.") {
		t.Fatalf("matter read = %q err=%v", readOut, err)
	}

	// 3. novel chapter epigraph set, read, and clear
	if _, err := runMatterCLI(
		t, "-p", dir, "chapter", "epigraph", "1",
		"--text", "Beware the tide.", "--attribution", "Harbour Log",
	); err != nil {
		t.Fatalf("chapter epigraph set: %v", err)
	}
	epRead, err := runMatterCLI(t, "-p", dir, "chapter", "epigraph", "1")
	if err != nil || !strings.Contains(epRead, "Beware the tide.") {
		t.Fatalf("chapter epigraph read = %q err=%v", epRead, err)
	}

	// 4. novel overview prints Paratext summary separately from narrative words.
	ovOut, err := runMatterCLI(t, "-p", dir, "overview")
	if err != nil || !strings.Contains(ovOut, "Paratext:") || !strings.Contains(ovOut, "3 words") {
		t.Fatalf("overview output = %q err=%v", ovOut, err)
	}

	// 5. novel export markdown --no-matter excludes paratext.
	mdNo := filepath.Join(t.TempDir(), "out.md")
	if _, err := runMatterCLI(t, "-p", dir, "export", "markdown", "--no-matter", mdNo); err != nil {
		t.Fatalf("export markdown --no-matter: %v", err)
	}
	mdBytes, _ := os.ReadFile(mdNo)
	if strings.Contains(string(mdBytes), "Welcome to Saltmarsh.") || strings.Contains(string(mdBytes), "Beware the tide.") {
		t.Fatalf("--no-matter markdown still contained paratext:\n%s", string(mdBytes))
	}

	// 6. novel matter delete
	if _, err := runMatterCLI(t, "-p", dir, "matter", "delete", created.ID); err != nil {
		t.Fatalf("matter delete: %v", err)
	}
}
```

- [ ] **Step 2: Run test to verify red**

Run: `CGO_ENABLED=0 go test -v -run TestCLIMatterChapterEpigraphOverviewAndNoMatterExports ./cmd/novel/commands`
Expected: FAIL (`undefined: matterListPlacement`, etc.).

- [ ] **Step 3: Implement `cmd/novel/commands/matter.go` and update `init_overview.go` & `asset_viz_interop_mcp.go`**

1. **`cmd/novel/commands/matter.go`:**
   - Implement `matterCmd` with subcommands `list`, `create`, `read`, `write`, `reorder`, `delete` (all writing text/JSON to `cmd.OutOrStdout()` via `writeCLIOutput`).
   - Implement `chapterEpigraphCmd` registered on `chapterCmd`: read when no mutation flags passed, set via `--text` or `--file` (+ `--attribution`), clear via `--clear`; reject conflicting flags (`--clear` with `--text`/`--file`, or `--text` with `--file`).
2. **`cmd/novel/commands/init_overview.go`:**
   - Write to `cmd.OutOrStdout()` via `writeCLIOutput` (or keep text formatting on `cmd.OutOrStdout()` so `runCLI` captures `overview`).
   - Load `front, back, _ := proj.LoadAllMatter()` and count chapter epigraphs; when any paratext exists, print `Paratext: %d front, %d back (%d words) · %d chapter epigraph(s)` separately from narrative `WordCount`, and include `frontMatter` / `backMatter` in `--json`.
3. **`cmd/novel/commands/asset_viz_interop_mcp.go`:**
   - Add `noMatter bool` to `epubCLIFlags`, register `--no-matter` in `registerEPUBExportFlags` (wiring both `exportEPUBCmd` and `series export-omnibus` via `buildOmnibusOptsFromCLIFlags`), and add `--no-matter` (`exportMarkdownNoMatter`) to `exportMarkdownCmd` calling `interop.ExportMarkdownWithOptions`.

- [ ] **Step 4: Run tests and lint to verify Task 3 passes**

Run: `CGO_ENABLED=0 go test -count=1 ./cmd/novel/commands && golangci-lint run ./cmd/novel/...`
Expected: PASS, 0 lint issues.

- [ ] **Step 5: Commit Task 3**

```bash
git add cmd/novel/commands/matter.go cmd/novel/commands/init_overview.go cmd/novel/commands/asset_viz_interop_mcp.go cmd/novel/commands/matter_test.go
git commit -m "feat(cli): add novel matter, chapter epigraph, overview summary, and --no-matter export flags"
```

---

### Task 4: MCP Parity (`pkg/mcp/matter.go`)

**Files:**
- Create: `pkg/mcp/matter.go`
- Modify: `pkg/mcp/server.go`
- Create: `pkg/mcp/matter_test.go`

- [ ] **Step 1: Write failing MCP tests in `pkg/mcp/matter_test.go`**

Create `pkg/mcp/matter_test.go` testing `matter_list`, `matter_read`, `matter_upsert`, `matter_delete`, and `chapter_epigraph` through a real in-memory MCP server/client session (matching existing `pkg/mcp/tools_test.go` harness):
- `autonomous` policy: `matter_upsert` creates a foreword and records `attribution.ModeAI`; `matter_list` & `matter_read` return it; `chapter_epigraph` sets, reads, and clears a chapter epigraph; `matter_delete` removes it.
- `comment-only` policy: `matter_list`, `matter_read`, and read-only `chapter_epigraph` succeed, while `matter_upsert`, `matter_delete`, and mutating `chapter_epigraph` are rejected by `CheckPolicy(s.policy, TierProse)`.

- [ ] **Step 2: Run test to verify red**

Run: `CGO_ENABLED=0 go test -v -run TestMCPMatterAndChapterEpigraphTools ./pkg/mcp`
Expected: FAIL (`unknown tool` / missing handler).

- [ ] **Step 3: Implement `pkg/mcp/matter.go` and register `s.registerMatterTools()` in `pkg/mcp/server.go`**

- Register 5 tools in `registerMatterTools()`:
  1. `matter_list` (`placement?: string`): opens project, returns `{front, back, totalWords}`.
  2. `matter_read` (`ref: string`): resolves via `proj.ResolveMatter`, converts content to Markdown (`storage.NEOHTMLToMarkdown` when NEO HTML), returns section + markdown.
  3. `matter_upsert` (`id?`, `kind`, `placement?`, `title?`, `attribution?`, `include_in_toc?`, `markdown`, `author?`, `lease_owner?`): calls `s.authorize(TierProse)`, uses `s.withMutationLock(ctx, "matter:"+targetID, in.LeaseOwner, ...)`, creates or updates matter metadata + prose, records `attribution.RecordDiff(..., attribution.ModeAI)`.
  4. `matter_delete` (`ref`, `lease_owner?`): calls `s.authorize(TierProse)`, resolves & deletes under `"matter:"+sec.ID` mutation lock.
  5. `chapter_epigraph` (`chapter`, `text?`, `attribution?`, `clear?`, `lease_owner?`): when `!clear && text == "" && attribution == ""`, reads and returns the chapter's epigraph (no policy block); otherwise enforces `s.authorize(TierProse)` and `s.withMutationLock(ctx, chID, in.LeaseOwner, ...)` to set or clear via `proj.SetChapterEpigraph`.

- [ ] **Step 4: Run tests and lint to verify Task 4 passes**

Run: `CGO_ENABLED=0 go test -count=1 ./pkg/mcp && golangci-lint run ./pkg/mcp/...`
Expected: PASS, 0 lint issues.

- [ ] **Step 5: Commit Task 4**

```bash
git add pkg/mcp/matter.go pkg/mcp/server.go pkg/mcp/matter_test.go
git commit -m "feat(mcp): add matter_list/read/upsert/delete and chapter_epigraph tools"
```

---

### Task 5: Studio `7:Matter` Single-View Pane & Inline Chapter Epigraphs

**Files:**
- Modify: `pkg/studiocore/state.go`, `pkg/studiocore/snapshot.go`
- Create: `pkg/studio/matter.go`, `pkg/studio/matter_test.go`
- Modify: `pkg/studio/core_aliases.go`, `pkg/studio/keymap.go`, `pkg/studio/whichkey.go`, `pkg/studio/editor.go`, `pkg/studio/form.go`, `pkg/studio/mouse.go`, `pkg/studio/render.go`, `pkg/studio/tui.go`

- [ ] **Step 1: Write failing Studio tests in `pkg/studio/matter_test.go`**

Create `pkg/studio/matter_test.go` covering:
1. `TestStudioViewMatterRenderingAndNarrativeExclusion`:
   - `studiocore.ParseViewMode("matter")`, `"paratext"`, `"frontmatter"`, `"backmatter"` all return `ViewMatter`.
   - Empty project renders the Blank-Slate Paratext Card in `ViewMatter` at both `80x28` and `140x36`.
   - Project with `copyright` (pre-TOC), `foreword` (TOC), `afterword` (back) renders `FRONT MATTER` (`[pre-TOC]`, `[TOC]`) and `BACK MATTER` (`[TOC]`) in `140x36` two-column layout and compact selector strip in `80x28`, while `snap.TotalWords` and `snap.ChapterCount` remain strictly narrative!
2. `TestStudioMatterEditingReorderDeleteAndChapterEpigraph`:
   - `n` / `Space m n` / `:new-matter` opens `EditMatterNew` `huh` form -> saving creates section on disk and opens `EditMatterProse`; editing prose + `Ctrl+S` persists to `matter/<id>.html` and records 2D human attribution.
   - `e` / `Space m e` opens `EditMatterMeta` `huh` form -> saving updates title/attribution/TOC flag.
   - `J` / `K` reorders front matter entries on disk; two-step `x` -> `x` deletes active matter entry.
   - `Space n e` / `:epigraph` in `1:Manuscript` opens `EditChapterEpigraph` `huh` form -> saving persists `ChapterEpigraph`, and Scene `1.1` renders the epigraph text & attribution beneath the Chapter 1 header in both Normal and Zen views (and does NOT render it on Scene `1.2`!). Saving empty text clears it.
   - Dirty paused rewrite draft guard (`guardOrClearPausedDraftForForm`) blocks opening `EditMatterProse` / `EditMatterNew` / `EditMatterMeta` / `EditChapterEpigraph` without losing unsaved prose.

- [ ] **Step 2: Run test to verify red**

Run: `CGO_ENABLED=0 go test -v -run 'TestStudioViewMatter|TestStudioMatterEditing' ./pkg/studio`
Expected: FAIL (`undefined: ViewMatter`, `undefined: EditMatterProse`, etc.).

- [ ] **Step 3: Implement `pkg/studiocore` extensions and `pkg/studio/matter.go` + Studio wiring**

1. **`pkg/studiocore/state.go` & `pkg/studiocore/snapshot.go`:**
   - Add `ViewMatter ViewMode = "matter"` and `ParseViewMode` cases (`"matter"`, `"paratext"`, `"frontmatter"`, `"backmatter"`).
   - Add `MatterID string` to `FocusState`.
   - Add `ChapterEpigraph *core.ChapterEpigraph` to `SceneViewData`.
   - Add `FrontMatter []core.MatterSection`, `BackMatter []core.MatterSection`, `Matter []core.MatterSection`, `MatterWords int` to `DataSnapshot` (populated in `BuildDataSnapshot` without altering `Scenes`, `TotalWords`, `ChapterCount`, `Stats`, `Outline`, or `Search`).
   - Add `FindMatterIndex(id string) int` on `*DataSnapshot`.
   - Include `filepath.Join(root, "matter")` in `ComputeDiskStamp` / `ComputeDiskStampForProject`.
2. **`pkg/studio/core_aliases.go`, `keymap.go`, `whichkey.go`:**
   - Export `ViewMatter = studiocore.ViewMatter`.
   - Register canonical actions: `actionViewMatter` (`view_matter`, `catViews`, Modal `["<leader> v p", "<leader> m m"]`, Classic `["7", "f7"]`, `:matter`), `actionNewMatter` (`new_matter`, `catNew`, Modal `["<leader> m n"]`, `:new-matter`), `actionEditMatterMeta` (`edit_matter_meta`, `catEditing`, Modal `["<leader> m e"]`, `:matter-meta`), `actionDeleteMatter` (`delete_matter`, `catEditing`, Modal `["<leader> m x"]`, `:delete-matter`), and `actionChapterEpigraph` (`chapter_epigraph`, `catNew`, Modal `["<leader> n e"]`, `:epigraph`).
   - Add `<leader> m` (`Matter`) group to Which-Key tree.
3. **`pkg/studio/matter.go`:**
   - Implement `renderMatter(pal, snap, st, width, colWidth, innerHeight)`: Blank-Slate Paratext Card when empty; wide two-column (`width >= 100`) vs narrow (`width < 100`) layout when non-empty.
   - Implement `renderChapterEpigraphBlock(pal, ep, colWidth)` for Scene `X.1` in `renderManuscript` & `renderZenManuscript`.
   - Implement `beginMatterProseEdit()`, `saveMatterProseEdit()`, `beginMatterNewForm()`, `saveMatterNewForm()`, `beginMatterMetaForm()`, `saveMatterMetaForm()`, `beginChapterEpigraphForm()`, `saveChapterEpigraphForm()`, `moveActiveMatter(delta int)`, and `confirmOrDeleteActiveMatter()` — all respecting `guardOrClearPausedDraftForForm()`, edit leases (`"matter:"+id` or `chID`), `ensureSessionSnapshot`, and 2D human attribution.
4. **`pkg/studio/{editor,form,mouse,render,tui}.go`:**
   - Add `EditMatterProse`, `EditMatterNew`, `EditMatterMeta`, `EditChapterEpigraph` to `EditKind`, and `MatterIdx`, `MatterParaIdx` to `ViewState`.
   - Update ALL exhaustive switches on `ViewMode` (`editor.go`, `mouse.go`, `render.go`, `tui.go`) and `EditKind` (`editor.go`, `form.go`, `render.go`, `tui.go`).
   - Add `7:Matter` tab in top bar (`render.go`) and click handling (`mouse.go`), add `ViewMatter` to `Tab`/`Shift+Tab` cycle (`tui.go`), and wire `ViewMatter` local keys (`]`/`[`, `j`/`k`, `n`, `Enter`/`i`, `e`, `J`/`K`, `x`) plus global `:matter`, `:new-matter`, `:matter-meta`, `:delete-matter`, `:epigraph`.

- [ ] **Step 4: Run tests and lint to verify Task 5 passes**

Run: `CGO_ENABLED=0 go test -count=1 ./pkg/studiocore ./pkg/studio && golangci-lint run ./pkg/studiocore/... ./pkg/studio/...`
Expected: PASS, 0 lint issues.

- [ ] **Step 5: Commit Task 5**

```bash
git add pkg/studiocore/state.go pkg/studiocore/snapshot.go pkg/studio/matter.go pkg/studio/matter_test.go pkg/studio/core_aliases.go pkg/studio/keymap.go pkg/studio/whichkey.go pkg/studio/editor.go pkg/studio/form.go pkg/studio/mouse.go pkg/studio/render.go pkg/studio/tui.go
git commit -m "feat(studio): add 7:Matter single-view pane and inline per-chapter epigraphs"
```

---

### Task 6: Documentation & Full Verification

**Files:**
- Modify: `docs/STUDIO.md`
- Modify: `docs/ARCHITECTURE.md`

- [ ] **Step 1: Update `docs/STUDIO.md` and `docs/ARCHITECTURE.md`**

1. **`docs/STUDIO.md`:** Document `7:Matter` (`<leader> v p`, `<leader> m m`, `:matter`, Classic `7`/`F7`, `novel studio matter`), `<leader> m` Which-Key group (`m m`, `m n`, `m e`, `m x`), `Space n e` (`:epigraph`) chapter epigraph editing & Scene `X.1` display, and `7:Matter` local controls (`]`/`[`, `j`/`k`, `n`, `Enter`/`i`, `e`, `J`/`K`, `x`).
2. **`docs/ARCHITECTURE.md`:** Document `matter/<id>.(html|md)` + `book.json` (`novel.frontMatter`, `novel.backMatter`, `novel.chapterEpigraphs`), strict narrative exclusion from `LoadAllChapters()`, EPUB 3 landmarks/spine placement, CLI `novel matter` / `--no-matter`, and MCP `matter_*` / `chapter_epigraph` tools.

- [ ] **Step 2: Run full verification gates**

Run:
```bash
golangci-lint run --timeout=5m ./...
CGO_ENABLED=0 go test -count=1 ./...
CGO_ENABLED=0 racedetector test -short -count=1 ./...
mise run vuln
mise run build
./novel-tui -p test-novel manuscript --once --width 80 --height 28
./novel-tui -p test-novel manuscript --once --width 140 --height 36
./novel-tui -p test-novel matter --once --width 80 --height 28
./novel-tui -p test-novel matter --once --width 140 --height 36
```
Expected: 0 lint issues, all tests and race detector tests pass, 0 vulnerabilities, clean binaries, and all four `--once` renders succeed cleanly.

- [ ] **Step 3: Commit documentation**

```bash
git add docs/STUDIO.md docs/ARCHITECTURE.md
git commit -m "docs: document front/back matter paratext, chapter epigraphs, and 7:Matter view"
```
