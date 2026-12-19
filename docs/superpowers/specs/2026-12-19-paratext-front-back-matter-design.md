# Front & Back Matter / Paratext & Per-Chapter Epigraphs Design

**Date:** 2026-12-19  
**Status:** Approved Design  
**Scope:** Sub-project 3 of 3 — First-class book-level Front & Back Matter (`copyright`, `dedication`, `epigraph`, `foreword`, `preface`, `introduction`, `authors_note`, `dramatis_personae`, `afterword`, `acknowledgments`, `appendix`, `glossary`, `about_author`, `also_by`, `custom`) plus optional per-chapter epigraphs across `pkg/core`, `pkg/storage`, `pkg/snapshot`, `pkg/interop` (EPUB 3, Omnibus EPUB, Markdown), `cmd/novel`, `pkg/mcp`, and `novel studio` (`7:Matter` view + inline chapter epigraphs).

---

## Writing Experience 3-Part Roadmap

1. **Sub-project 1 (PR #20):** Select, copy, paste (keyboard + mouse), and Undo/Redo in `novel studio`.
2. **Sub-project 2 (PR #21):** Blank-slate drafting, continuous single-pane writing, NEO/Markdown inline scene/chapter breaks, and in-place `New Scene` / `New Chapter` / `:rename`.
3. **Sub-project 3 (this spec):** First-class Front & Back Matter / Paratext and per-chapter epigraphs — excluded from narrative manuscript analytics/lint/word goals, included with publishing-grade formatting in EPUB 3, Omnibus EPUB, and Markdown exports, and editable in Studio (`7:Matter` & `:epigraph`), CLI, and MCP.

> **Branch isolation note:** Sub-project 3 is branched directly off `main` independently of PR #20 and PR #21. New logic is isolated in dedicated files (`pkg/storage/matter.go`, `pkg/interop/epub_matter.go`, `cmd/novel/commands/matter.go`, `pkg/mcp/matter.go`, `pkg/studio/matter.go`) with minimal surgical hooks in shared files to minimize merge friction.

---

## 1. Problem, Goals & Non-Goals

Currently, `novel` has only one linear document list — `BookManifest.ChapterOrder` (`chapters/<id>.html` or `.md`). Every entry in `ChapterOrder` is returned by `Project.LoadAllChapters()` and treated as narrative fiction across 25+ subsystems:

- Word goals (`Manifest.WordCount`, `Manifest.WordGoal`, Studio progress bars) count non-story text.
- Pacing, readability, stylometrics (`pkg/stats`), craft/forensic lint (`pkg/lint`, `pkg/lint/forensic`), outlines/beats (`pkg/outline`, `pkg/beats`), RAG narrative indexing (`pkg/rag`), and name/setting checks (`pkg/names`, `pkg/setting`) scan forewords, dedications, and copyright pages as if they were story scenes.
- `ExportEPUB` (`pkg/interop/epub_export.go`) renders every chapter with `epub:type="chapter"`, uppercase `<h1>` headings, drop caps, TOC entries, and `<guide type="text">` pointing to the first entry instead of Chapter 1.

### Goals
- Provide **strict narrative exclusion by construction**: `ChapterOrder` and `LoadAllChapters()` remain 100% pure narrative manuscript chapters. Word counts, goals, stats, craft/forensic lint, outlines, beats, RAG, and edit tools automatically ignore paratext with zero filter hacks, while `novel overview` and Studio `7:Matter` report paratext counts separately.
- Support rich book-level **Front & Back Matter** sections (`copyright`, `dedication`, `epigraph`, `foreword`, `preface`, `introduction`, `authors_note`, `dramatis_personae`, `afterword`, `acknowledgments`, `appendix`, `glossary`, `about_author`, `also_by`, `custom`) **plus optional per-chapter epigraphs** (`text` + `attribution`).
- Produce **publishing-grade EPUB 3, Omnibus EPUB, and Markdown exports** with proper spine ordering (pre-TOC prelims vs post-TOC front matter vs chapters vs back matter), semantic `epub:type` + `<nav epub:type="landmarks">` (`bodymatter` pointing strictly to Chapter 1), distinct prelim typography (no drop caps on matter), per-chapter epigraph blocks under `<h1>`, and a `--no-matter` opt-out flag.
- Provide a dedicated **`7:Matter` single-view pane** in `novel studio` (`ViewMatter` / `novel studio matter`) so `1:Manuscript` stays pure narrative, plus subtle chapter-opener epigraph rendering and `:epigraph` (`Space n e`) editing in `1:Manuscript` / `3:Outline`.
- Provide full **CLI (`novel matter ...`, `novel chapter epigraph ...`)**, **MCP (`matter_*`, `chapter_epigraph`)**, and **Snapshot (`pkg/snapshot`)** parity.

### Non-Goals
- Mixing paratext into `ChapterOrder` or changing NEO Editor's top-level `book.json` schema for chapters.
- Changing external EPUB import (`ImportEPUB`) heuristics to auto-classify arbitrary third-party EPUB prelims into `matter/` (import behavior remains unchanged).
- Print PDF/Typst typesetting layout engines (EPUB 3, Omnibus EPUB, and Markdown exports are in scope).

---

## 2. Data Model, Storage & Snapshots

### 2.1 Core Types (`pkg/core/types.go`)

```go
// MatterPlacement places a paratext section before or after narrative chapters.
type MatterPlacement string

const (
	MatterFront MatterPlacement = "front"
	MatterBack  MatterPlacement = "back"
)

// MatterKind identifies the publishing role of a front- or back-matter section.
type MatterKind string

const (
	MatterCopyright        MatterKind = "copyright"
	MatterDedication       MatterKind = "dedication"
	MatterEpigraph         MatterKind = "epigraph"
	MatterForeword         MatterKind = "foreword"
	MatterPreface          MatterKind = "preface"
	MatterIntroduction     MatterKind = "introduction"
	MatterAuthorsNote      MatterKind = "authors_note"
	MatterDramatisPersonae MatterKind = "dramatis_personae"
	MatterAfterword        MatterKind = "afterword"
	MatterAcknowledgments  MatterKind = "acknowledgments"
	MatterAppendix         MatterKind = "appendix"
	MatterGlossary         MatterKind = "glossary"
	MatterAboutAuthor      MatterKind = "about_author"
	MatterAlsoBy           MatterKind = "also_by"
	MatterCustom           MatterKind = "custom"
)

// MatterEntry indexes one front- or back-matter section in book.json under novel.
type MatterEntry struct {
	ID           string     `json:"id"`
	Kind         MatterKind `json:"kind"`
	Title        string     `json:"title,omitempty"`
	Attribution  string     `json:"attribution,omitempty"` // Epigraph source or guest foreword byline
	IncludeInTOC *bool      `json:"includeInToc,omitempty"`
}

// ChapterEpigraph stores an optional epigraph displayed beneath a chapter heading.
type ChapterEpigraph struct {
	Text        string `json:"text"`
	Attribution string `json:"attribution,omitempty"`
}

// MatterSection represents a loaded front- or back-matter file with parsed paragraphs.
type MatterSection struct {
	ID           string          `json:"id"`
	Placement    MatterPlacement `json:"placement"`
	Kind         MatterKind      `json:"kind"`
	Title        string          `json:"title"`
	Attribution  string          `json:"attribution,omitempty"`
	IncludeInTOC bool            `json:"includeInToc"`
	PreTOC       bool            `json:"preToc"`
	RawContent   string          `json:"rawContent"`
	ContentHash  string          `json:"contentHash"`
	WordCount    int             `json:"wordCount"`
	Paragraphs   []Paragraph     `json:"paragraphs"`
	HTML         string          `json:"html"`
	PlainText    string          `json:"plainText"`
}
```

Extensions to existing structs in `pkg/core/types.go`:
- `NovelMeta`:
  - `FrontMatter []MatterEntry` (`json:"frontMatter,omitempty"`)
  - `BackMatter []MatterEntry` (`json:"backMatter,omitempty"`)
  - `ChapterEpigraphs map[string]ChapterEpigraph` (`json:"chapterEpigraphs,omitempty"`)
- `Chapter`:
  - `Epigraph *ChapterEpigraph` (`json:"epigraph,omitempty"`) — populated during `Project.LoadChapter` when `p.Manifest.Novel != nil` and `ChapterEpigraphs[chapterID]` has non-empty `Text`.

### 2.2 Matter Kind Defaults Table

| `MatterKind` | Default Placement | Spine Slot | Default Display Title | Default `IncludeInTOC` | Renders `<h1>` | EPUB 3 `epub:type` |
| :--- | :--- | :--- | :--- | :---: | :---: | :--- |
| `copyright` | `front` | Pre-TOC | `Copyright` | `false` | No | `copyright-page` |
| `dedication` | `front` | Pre-TOC | `Dedication` | `false` | No | `dedication` |
| `epigraph` | `front` | Pre-TOC | `Epigraph` | `false` | No | `epigraph` |
| `foreword` | `front` | Post-TOC | `Foreword` | `true` | Yes | `foreword` |
| `preface` | `front` | Post-TOC | `Preface` | `true` | Yes | `preface` |
| `introduction` | `front` | Post-TOC | `Introduction` | `true` | Yes | `introduction` |
| `authors_note` | `front` | Post-TOC | `Author's Note` | `true` | Yes | `frontmatter` |
| `dramatis_personae` | `front` | Post-TOC | `Dramatis Personae` | `true` | Yes | `frontmatter` |
| `afterword` | `back` | Back | `Afterword` | `true` | Yes | `afterword` |
| `acknowledgments` | `back` | Back | `Acknowledgments` | `true` | Yes | `acknowledgments` |
| `appendix` | `back` | Back | `Appendix` | `true` | Yes | `appendix` |
| `glossary` | `back` | Back | `Glossary` | `true` | Yes | `glossary` |
| `about_author` | `back` | Back | `About the Author` | `true` | Yes | `backmatter` |
| `also_by` | `back` | Back | `Also by the Author` | `true` | Yes | `backmatter` |
| `custom` | `front` (unless specified) | Post-TOC / Back | `Section` | `true` | Yes | `frontmatter` / `backmatter` |

- `PreTOC` is true if and only if `placement == MatterFront` and `kind` is one of `copyright`, `dedication`, `epigraph`.
- `EffectiveIncludeInTOC(entry)`: returns `*entry.IncludeInTOC` when non-nil, else `!IsPreTOCKind(placement, entry.Kind)`.
- Note: a user can explicitly place any kind in `front` or `back` (e.g., `authors_note` in `back` renders with `epub:type="backmatter"` in the back-matter spine slot).

### 2.3 Storage & CRUD (`pkg/storage/matter.go`, `pkg/storage/project.go`)
- Files live in `<project>/matter/<id>.html` (or `<project>/matter/<id>.md` when `ProseFormat == ProseFormatMarkdown`), created lazily on first `CreateMatter` via `os.MkdirAll(filepath.Join(p.Root, "matter"), dirPerm)`. Legacy projects with no `matter/` directory return empty slices with zero errors.
- IDs use deterministic readable slugs or unique prefix IDs: `"m-" + shortID()` (guaranteed unique across `FrontMatter` and `BackMatter`, validated with `validateRelativeID` to prevent path traversal).
- Content uses the exact same sanitized prose codec as chapters (`ParseChapterContent` -> flattened paragraphs across scenes, `RenderNEOHTML` / `NEOHTMLToMarkdown` on save, `SanitizeText` on titles/attributions/epigraphs).
- `Project` methods in `pkg/storage/matter.go`:
  - `MatterPath(id string) string`: checks `.html` / `.md` cleanly (matching `ChapterPath`).
  - `ListMatter(placement core.MatterPlacement) []core.MatterEntry`: returns entries for `front`, `back`, or all when `placement == ""`.
  - `LoadMatter(id string) (core.MatterSection, error)` & `LoadAllMatter() (front, back []core.MatterSection, err error)`.
  - `ResolveMatter(ref string) (core.MatterSection, error)`: resolves by exact ID, 1-based combined index, kind name (when unique), or case-insensitive title match.
  - `CreateMatter(placement core.MatterPlacement, entry core.MatterEntry, rawContent string, isMarkdown bool) (core.MatterSection, error)`: validates `Kind` (`core.ValidMatterKind`), infers default `placement` when empty, sanitizes metadata, writes `matter/<id>.(html|md)` atomically before mutating `Manifest.Novel`, calls `SaveManifest()`.
  - `SaveMatter(id, rawContent string, isMarkdown bool) (core.MatterSection, error)`: converts Markdown to NEO HTML (or saves sanitized Markdown in Markdown projects), writes atomically, returns reloaded `MatterSection`.
  - `UpdateMatterMeta(id string, placement core.MatterPlacement, kind core.MatterKind, title, attribution string, includeInTOC *bool) (core.MatterSection, error)`: supports moving an entry between `front` and `back` as well as editing metadata.
  - `ReorderMatter(placement core.MatterPlacement, orderedIDs []string) error` & `MoveMatter(id string, delta int) (int, error)` (swaps adjacent entries up/down within `front` or `back`).
  - `DeleteMatter(id string) error`: removes entry from `FrontMatter`/`BackMatter`, persists `SaveManifest()`, removes `matter/<id>.*` (ignoring `os.ErrNotExist`).
  - `SetChapterEpigraph(chapterID string, ep core.ChapterEpigraph) error`: validates `chapterID` exists in `ChapterOrder`, sanitizes `Text` and `Attribution`, deletes key when `strings.TrimSpace(Text) == ""`, persists `SaveManifest()`.
- `Project.RecalcWordCount()` and `Project.LoadAllChapters()` remain **strictly narrative** (never count `matter/` or `ChapterEpigraphs`).

### 2.4 Snapshots (`pkg/snapshot/snapshot.go`)
- Add optional omitempty fields to `NEOSnapshotManifest`:
  - `FrontMatter []core.MatterEntry` (`json:"frontMatter,omitempty"`)
  - `BackMatter []core.MatterEntry` (`json:"backMatter,omitempty"`)
  - `ChapterEpigraphs map[string]core.ChapterEpigraph` (`json:"chapterEpigraphs,omitempty"`)
  - `MatterHashes map[string]string` (`json:"matterHashes,omitempty"`)
- `CreateSnapshot`: copies any existing `matter/<id>.*` files into `<snapDir>/matter/<file>`, records `FrontMatter`, `BackMatter`, `ChapterEpigraphs`, and `MatterHashes`, while keeping `ChapterCount` and `Total` strictly narrative manuscript counts.
- `RestoreSnapshot`: restores `FrontMatter`, `BackMatter`, `ChapterEpigraphs`, and `<snapDir>/matter/*` files when present (backward compatible with older snapshots that lack those fields).

---

## 3. EPUB 3, Omnibus EPUB & Markdown Exports

### 3.1 Single-Book EPUB 3 (`pkg/interop/epub_matter.go`, `pkg/interop/epub_export.go`)
- Add `ExcludeMatter bool` to `EPUBExportOptions` (default `false` — includes matter & chapter epigraphs).
- **Spine Order:**
  1. `cover.xhtml` (`linear="no"`, when cover present)
  2. `title.xhtml` (when `includeTitlePage`)
  3. **Pre-TOC Prelims** (`fm-001.xhtml`, ...): `front` entries with `PreTOC == true` (`copyright`, `dedication`, `epigraph`) in `FrontMatter` order.
  4. `nav.xhtml` (when `includeTOCPage`)
  5. **Post-TOC Front Matter** (`fm-00N.xhtml`, ...): remaining `front` entries (`foreword`, `preface`, `introduction`, `authors_note`, `dramatis_personae`, `custom`) in `FrontMatter` order.
  6. **Narrative Chapters** (`ch-001.xhtml`..`ch-NNN.xhtml`) — `ch-001.xhtml` opens with `<section epub:type="chapter bodymatter">` (subsequent chapters `<section epub:type="chapter">`).
  7. **Back Matter** (`bm-001.xhtml`, ...): `back` entries in `BackMatter` order.
- **Navigation (`nav.xhtml`, `toc.ncx`, `content.opf`):**
  - `nav.xhtml` `<nav epub:type="toc" id="toc">` and `toc.ncx` list only entries where `IncludeInTOC == true` (so pre-TOC `copyright`/`dedication`/`epigraph` stay clean and out of TOC by default, while `foreword`/`afterword`/`acknowledgments` appear in reading order around Chapters `1..N`).
  - `nav.xhtml` includes `<nav epub:type="landmarks" hidden="hidden">` with links to Cover (if present), Title Page (if present), Table of Contents (`nav.xhtml#toc`), and **Start of Content** (`epub:type="bodymatter"` -> `ch-001.xhtml`).
  - `content.opf` `<guide><reference type="text" title="Beginning" href="ch-001.xhtml"/></guide>` continues pointing strictly to `ch-001.xhtml`.
- **XHTML & CSS Rules (`style.css`):**
  - All front/back matter omits drop caps (`applyDropCap = false`) so drop caps stay distinctive to narrative chapters.
  - `copyright`: `<section epub:type="copyright-page" class="matter matter-copyright">` — `0.85em`, flush-left (`text-indent: 0`), `margin-top: 2em`, paragraph gap `0.6em`, no `<h1>`.
  - `dedication`: `<section epub:type="dedication" class="matter matter-dedication">` — centered italic (`margin-top: 25%`, `text-align: center`, `font-style: italic`), no `<h1>`.
  - `epigraph` (book-level): `<section epub:type="epigraph" class="matter matter-epigraph">` — inset `<div class="epigraph-block">` (`margin: 20% 10% 0`, italic paragraphs) + optional `<p class="epigraph-attr">` right-aligned when `Attribution != ""`, no `<h1>`.
  - Post-TOC front matter & back matter: `<section epub:type="<kind>" class="matter matter-<kind>">` with `<h1>Title</h1>`, optional `<p class="byline">Attribution</p>` when `Attribution != ""`, and flush first paragraph (`p.first`).
  - **Per-Chapter Epigraphs:** When `!opts.ExcludeMatter && ch.Epigraph != nil && strings.TrimSpace(ch.Epigraph.Text) != ""`, render immediately below `<h1>Chapter Title</h1>`:
    ```xml
    <div class="chapter-epigraph" epub:type="epigraph">
      <p class="epigraph-text">...</p>
      <p class="epigraph-attr">— Attribution</p>
    </div>
    ```
    followed by Scene 1's opening paragraph (which keeps its normal `first` + optional `dropcap` treatment). Multi-line epigraph text preserves line breaks via `<br/>` (or separate `<p class="epigraph-text">` on blank lines) with full XML escaping.
- Returned `totalWords` from `ExportEPUB` remains the narrative chapter word count (consistent with `Manifest.WordCount`).

### 3.2 Omnibus EPUB & Markdown Export (`pkg/interop/epub_omnibus.go`, `pkg/interop/export.go`)
- **`ExportOmnibusEPUB`:** Add `ExcludeMatter bool` to `OmnibusExportOptions`. When false, each `omnibusBookSection` loads that book's front matter (`bN-fm-001.xhtml`), narrative chapters (with chapter epigraphs), and back matter (`bN-bm-001.xhtml`), emitting them inside that book's spine span after the book opener page and nesting `IncludeInTOC == true` entries inside that book's TOC `<ol>`.
- **`ExportMarkdown` & `ExportMarkdownWithOptions`:** Keep `ExportMarkdown(proj, outPath)` backward-compatible (now including front matter before Chapter 1, chapter epigraphs as Markdown blockquotes `> *...*\n> — ...` under `## Chapter`, and back matter after the final chapter), and add `ExportMarkdownWithOptions(proj, outPath, MarkdownExportOptions{ExcludeMatter bool})` for `--no-matter`.

---

## 4. Studio `7:Matter` View & Chapter Epigraph UX

### 4.1 `pkg/studiocore` Additions
- Add `ViewMatter ViewMode = "matter"` in `pkg/studiocore/state.go`; extend `ParseViewMode` with `"matter"`, `"paratext"`, `"frontmatter"`, `"backmatter"`.
- Add `MatterID string` (`json:"matterId,omitempty"`) to `FocusState`.
- Add `FrontMatter []core.MatterSection`, `BackMatter []core.MatterSection`, `Matter []core.MatterSection` (ordered front followed by back for linear indexing), and `MatterWords int` to `DataSnapshot` in `pkg/studiocore/snapshot.go`.
- Include `<project>/matter/` files in `ComputeDiskStampForProject` so external CLI/MCP edits auto-reload in Studio on the 500ms tick.
- Keep `DataSnapshot.Scenes`, `TotalWords`, `ChapterCount`, `Stats`, `Outline`, and `Search` (narrative scenes) strictly narrative!

### 4.2 Studio `7:Matter` Pane (`pkg/studio/matter.go` + minimal hooks)
- **Navigation & Registration:**
  - `7:Matter` tab in top bar (`render.go`), clickable via mouse (`mouse.go`), reachable via `<leader> v p` / `<leader> m m` (Modal), `7` / `F7` (Classic), `:matter`, `Tab`/`Shift+Tab` cycle, or standalone `novel studio matter` (`--once` supported at wide and narrow widths).
  - Canonical actions in `pkg/studio/keymap.go` & `whichkey.go`:
    - `view_matter` (`catViews`, Modal `["<leader> v p", "<leader> m m"]`, Classic `["7", "f7"]`, `:matter`, `"Matter"`)
    - `new_matter` (`catNew`, Modal `["<leader> m n"]`, Classic `[]`, `:new-matter`, `"New Matter"`)
    - `edit_matter_meta` (`catEditing`, Modal `["<leader> m e"]`, Classic `[]`, `:matter-meta`, `"Matter Meta"`)
    - `delete_matter` (`catEditing`, Modal `["<leader> m x"]`, Classic `[]`, `:delete-matter`, `"Del Matter"`)
    - `chapter_epigraph` (`catNew`, Modal `["<leader> n e"]`, Classic `[]`, `:epigraph`, `"Epigraph"`)
  - Add `<leader> m` (`Matter`) group to Which-Key tree (keeping `n`, `e`, `J`/`K`, `x` as local shortcuts inside `ViewMatter` so Classic `n` / Bible `x` never collide).
- **View Layout (`renderMatter` in `pkg/studio/matter.go`):**
  - When `len(snap.Matter) == 0`: renders a centered **Blank-Slate Paratext Card** listing supported kinds (Copyright, Dedication, Epigraph, Foreword, Preface, Author's Note, Afterword, Acknowledgments, About the Author) and controls (`n` / `Space m n` / `:new-matter` to create, `Space n e` / `:epigraph` for per-chapter epigraphs).
  - When non-empty:
    - Wide terminals (`width >= 100`): two-column layout — left index card grouped into **FRONT MATTER** (`[pre-TOC]` / `[TOC]` + words) and **BACK MATTER** (`[TOC]` + words) with active highlight, plus right centered prose reading column showing title, placement/kind badge, optional attribution/byline, word count, and rendered paragraphs with active paragraph marker.
    - Narrow terminals (`width < 100`): compact top selector strip (`Front 1/2: Foreword • 320w`) above the full-width reading column.
- **Controls in `7:Matter`:**
  - `]` / `[` (or `Ctrl+N`/`Ctrl+P`): next / previous matter section; `j` / `k`: scroll/step paragraphs within the active matter section.
  - `n` / `Space m n` / `:new-matter`: opens a `huh` creation form (`EditMatterNew`) with `Kind` select picker (preset kinds), `Placement` select (`Auto (from kind)` / `Front Matter` / `Back Matter`), `Title` input (optional — defaults to kind title), `Attribution / Byline` input (optional). Submitting creates the section on disk and opens `EditMatterProse` immediately!
  - `Enter` / `i`: opens the distraction-free Markdown textarea (`EditMatterProse`) loaded with `NEOHTMLToMarkdown(sec.RawContent)`, acquiring edit lease `"matter:" + sec.ID`, saving via `proj.SaveMatter`, recording 2D human attribution under `"matter:" + sec.ID`, and releasing lease on save/cancel.
  - `e` / `Space m e`: opens a `huh` metadata form (`EditMatterMeta`) to edit `Placement`, `Kind`, `Title`, `Attribution`, and `Include in TOC` (`Auto` / `Yes` / `No`).
  - `J` / `K` (`Shift+J` / `Shift+K`): moves the active matter section down / up within its `Front` or `Back` group via `proj.MoveMatter`.
  - `x` / `Space m x`: two-step confirmation banner (`Press x again to delete "<title>"`) -> `proj.DeleteMatter`.

### 4.3 Per-Chapter Epigraphs in `1:Manuscript` & `3:Outline`
- In `renderManuscript` and `renderZenManuscript`: when viewing Scene `X.1` (`sv.Scene.SceneInChap == 1`) and `sv.ChapterEpigraph != nil && sv.ChapterEpigraph.Text != ""`, render a subtle inset muted italic epigraph block (`"text"` + right-aligned `— attribution`) immediately beneath the Chapter `X` header.
- `Space n e` (`:epigraph`) works from `1:Manuscript` or `3:Outline` (using active chapter): opens a compact `huh` form (`EditChapterEpigraph`) pre-filled with the active chapter's `Text` (multiline `huh.Text`) and `Attribution` (`huh.Input`). Saving non-empty text persists via `proj.SetChapterEpigraph`; saving empty text clears the chapter's epigraph cleanly.

---

## 5. CLI & MCP Parity

### 5.1 CLI (`cmd/novel/commands/matter.go`, `init_overview.go`, `asset_viz_interop_mcp.go`)
- `novel matter`:
  - `novel matter list [--placement front|back] [--json]`
  - `novel matter create --kind <kind> [--placement front|back] [--title <t>] [--attribution <a>] [--toc | --no-toc] [--file <path>] [--json]`
  - `novel matter read <ref> [--json]`
  - `novel matter write <ref> --file <path> [--title <t>] [--attribution <a>] [--toc | --no-toc] [--json]`
  - `novel matter reorder --placement front|back <id1> <id2> ...`
  - `novel matter delete <ref>`
- `novel chapter epigraph <chapter> [--text <t> | --file <path>] [--attribution <a>] [--clear] [--json]`:
  - With no write flags (`--text`, `--file`, `--clear`), reads and displays the chapter's current epigraph (or `"No epigraph set"`).
  - Rejects combining `--clear` with `--text`/`--file`, or combining `--text` with `--file`.
- `novel overview`: prints a separate `Paratext: N front, M back (Kw) · E chapter epigraph(s)` line when any paratext exists, leaving narrative `Words` / `WordGoal` untouched.
- Export opt-out flag `--no-matter` on `novel export epub`, `novel export markdown`, and `novel series export-omnibus`.
- `novel studio matter` works out of the box via `studiocore.ParseViewMode`.

### 5.2 MCP (`pkg/mcp/matter.go`, `pkg/mcp/server.go`)
Register 5 tools in `s.registerMatterTools()`:
1. `matter_list` (`placement?: "front"|"back"`) — read-only list of front/back matter metadata + word counts.
2. `matter_read` (`ref: string`) — read-only full `MatterSection` (plain text, Markdown, metadata).
3. `matter_upsert` (`id?`, `kind`, `placement?`, `title?`, `attribution?`, `include_in_toc?`, `markdown`, `author?`) — enforces `WritePolicy` (`ask` / `comment-only` / `autonomous`) and external edit lease on `"matter:<id>"`, creates or updates matter prose & metadata, records 2D AI attribution (`attribution.ModeAI`).
4. `matter_delete` (`ref: string`) — enforces `WritePolicy` & locks, deletes matter section.
5. `chapter_epigraph` (`chapter: string`, `text?: string`, `attribution?: string`, `clear?: bool`) — read when no mutation args provided; enforces `WritePolicy` & chapter lease when setting/clearing.

---

## 6. Error Handling, Edge Cases & Verification Gates

- **Backward compatibility:** Projects without `novel.frontMatter`, `novel.backMatter`, `novel.chapterEpigraphs`, or a `matter/` directory behave 100% identically to `main`.
- **Empty narrative chapters + matter on export:** `ExportEPUB` still requires at least 1 narrative chapter (so `ch-001.xhtml` exists for `bodymatter` landmark).
- **Sanitization & XML safety:** All matter HTML/Markdown passes through `storage.SanitizeHTML`/`SanitizeText`; all EPUB titles, attributions, and epigraphs pass through `escapeXMLText` / `stdhtml.EscapeString`; IDs are validated against path traversal.
- **Dirty paused draft guard in Studio:** Switching to `EditMatterProse` / `EditMatterNew` / `EditMatterMeta` / `EditChapterEpigraph` checks `guardOrClearPausedDraftForForm()` so an unsaved manuscript rewrite is never silently lost.
- **Code quality & verification gates:**
  - Strict `.golangci.yml` compliance (`funlen <= 120/65`, `gocognit <= 25`, `golines <= 120`, `mnd`, unnamed returns, exhaustive enum switches, zero mutable globals/`init()` under `pkg/`).
  - `golangci-lint run --timeout=5m ./...` -> `0 issues.`
  - `CGO_ENABLED=0 go test -count=1 ./...` -> all packages PASS.
  - `CGO_ENABLED=0 racedetector test -short -count=1 ./...` -> all packages PASS, 0 races.
  - `mise run vuln` -> `No vulnerabilities found.`
  - `mise run build` -> clean `novel` and `novel-tui`.
  - `./novel-tui -p test-novel manuscript --once --width 80 --height 28`, `--width 140 --height 36`, and `./novel-tui -p test-novel matter --once --width 80 --height 28`, `--width 140 --height 36`.
