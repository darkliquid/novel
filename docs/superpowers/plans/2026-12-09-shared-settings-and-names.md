# Shared Settings, Name Registry, Denylists & Compatibility Checking Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Implement unordered, overlapping shared Settings (`pkg/setting`), a cross-book Name Registry with collision detection and composable multi-scope denylists (`pkg/names`), non-destructive setting construction and selective promotion, deterministic + hybrid-dossier compatibility checking, snapshot-backed remediation, CLI/MCP surfaces, and updated embedded agent skills.

**Architecture:** `pkg/names` provides pure-Go name tokenization, Bible + optional prose proper-noun indexing, surname/token collision detection with family/exception suppression, and composable YAML denylists across `global ∪ setting_1..N ∪ series ∪ book` scopes. `pkg/setting` manages portable `setting.json` directories referenced by `book.json` (`novel.settings`, supporting paths and `@alias` shortcuts from global config; series derive their effective settings from member books), generalizes `Project.BibleRoots()` to `[Setting_1..N, SeriesRoot, BookRoot]`, runs deterministic geography/canon/collision/denylist checks plus Setting Audit Dossiers, and delegates renames to `pkg/edittools.Rename` with automatic snapshots and 2D attribution.

**Tech Stack:** Go 1.24+ (`CGO_ENABLED=0`), `gopkg.in/yaml.v3`, `github.com/spf13/cobra`, `github.com/modelcontextprotocol/go-sdk/mcp`, `github.com/google/uuid`, `mise run check` (`golangci-lint`, `govulncheck`, `go test`, pure-Go `racedetector`).

**Design Spec:** `docs/superpowers/specs/2026-12-09-shared-settings-and-names-design.md`

---

## File Map

### Modified Files
- `pkg/core/types.go` — Add `SettingManifest`, `SettingBookEntry`, `SettingSeriesEntry`, `NovelMeta.Settings`, `LocalConfig.Settings`, `Note.SettingScope`, `Note.CanonLock`, `Note.SourceRoot`, `Note.SourceScope`.
- `pkg/storage/config.go` — Merge `Settings map[string]string` across layered configs; add `RegisterSettingAlias`, `UnregisterSettingAlias`, and `GlobalDenylistPath()`.
- `pkg/storage/project.go` — Add `Project.SettingRoots()`, `Project.ResolveSettingRoots()`, and update `Project.BibleRoots()` to prepend resolved settings before `SeriesRoot` and `BookRoot`.
- `pkg/bible/graph.go` — Populate `Note.SourceRoot`/`Note.SourceScope`, add `GraphLayer` and `LoadGraphLayers(proj)`.
- `pkg/series/series.go` — Add `Series.EffectiveSettings()` and inherit common member settings in `Series.CreateBook`.
- `pkg/mcp/server.go` — Call `s.registerSettingAndNameTools()` in `NewServer`.
- `pkg/skills/assets/*/SKILL.md` — Update embedded agent skills per Spec Section 7.3 (after ensuring `main` includes `feat/critique-qa-skills`).

### Created Files
- `pkg/names/doc.go` — Package doc.
- `pkg/names/tokens.go` — Name normalization, title/suffix stripping, distinctive-token extraction.
- `pkg/names/prose.go` — Deterministic prose proper-noun scanner (skipping sentence-initial stopwords & linked Bible entities).
- `pkg/names/registry.go` — `NameEntry`, `Registry`, `BuildRegistry`, `Lookup`, `Filter`.
- `pkg/names/exceptions.go` — `ExceptionEntry`, `ExceptionFile`, load/save/match helpers for `names/exceptions.yaml`.
- `pkg/names/collisions.go` — Exact & distinctive-token collision detector honoring shared `EntityID`s, family edges, and exceptions.
- `pkg/names/denylist.go` — Multi-scope composable `DenylistRule`, `AllowEntry`, `DenylistFile`, `LoadLayeredDenylist`, `EvaluateDenylist`.
- `pkg/names/registry_test.go`, `pkg/names/collisions_test.go`, `pkg/names/denylist_test.go` — Unit tests for `pkg/names`.
- `pkg/setting/doc.go` — Package doc.
- `pkg/setting/setting.go` — `Setting` struct, `Init`, `Open`, `SaveManifest`, `AddBook`, `AddSeries`, `RemoveBook`, `RemoveSeries`, `OpenMemberBooks`.
- `pkg/setting/build.go` — Non-destructive `Build` and `AnalyzeCandidates` (`shared_candidates`, `world_candidates`, `book_local`, `conflicts`).
- `pkg/setting/promote.go` — Selective `Promote` and multi-book entity deduplication/ID rewriting with snapshots & locks.
- `pkg/setting/geo.go` — Structured spatial graph & geography consistency validator (`geo_parent_conflict`, `geo_cycle`, `geo_direction_conflict`, `geo_attribute_drift`, `geo_orphan_location`).
- `pkg/setting/audit.go` — `CheckSetting` and `CheckBook` aggregating denylist, name collisions, geo, `canonLock`, `entity_type_mismatch`, and `cross_setting_conflict`.
- `pkg/setting/dossier.go` — `BuildAuditDossier` for hybrid prose-vs-setting semantic review.
- `pkg/setting/fix.go` — `PlanFixes`, `WriteFixComments`, and `ApplyFixes` delegating renames to `pkg/edittools.Rename`.
- `pkg/setting/setting_test.go`, `pkg/setting/build_promote_test.go`, `pkg/setting/audit_test.go`, `pkg/setting/fix_test.go` — Unit tests for `pkg/setting`.
- `cmd/novel/commands/setting.go` — `novel setting` Cobra command tree.
- `cmd/novel/commands/names.go` — `novel names` Cobra command tree.
- `cmd/novel/commands/setting_names_test.go` — CLI tests for `setting` and `names`.
- `pkg/mcp/setting_names.go` & `pkg/mcp/setting_names_test.go` — MCP tool handlers and tests.

---

### Task 1: Core Types, Multi-Setting `BibleRoots()`, & `@alias` Resolution

**Files:**
- Modify: `pkg/core/types.go`
- Modify: `pkg/storage/config.go`
- Modify: `pkg/storage/project.go`
- Test: `pkg/storage/storage_test.go`

- [ ] **Step 1: Write failing tests for `@alias` config merging and multi-setting `BibleRoots()`**

Add to `pkg/storage/storage_test.go`:

```go
func TestProjectSettingRootsAndBibleRoots(t *testing.T) {
	t.Parallel()
	tmp := t.TempDir()
	settingA := filepath.Join(tmp, "setting-a")
	settingB := filepath.Join(tmp, "setting-b")
	seriesDir := filepath.Join(tmp, "trilogy")
	bookDir := filepath.Join(seriesDir, "book-1")
	for _, d := range []string{settingA, settingB, seriesDir} {
		if err := os.MkdirAll(d, 0o750); err != nil {
			t.Fatalf("mkdir %s: %v", d, err)
		}
	}

	proj, err := InitProject(bookDir, "Book One", "Author", core.ProseFormatNEOHTML)
	if err != nil {
		t.Fatalf("InitProject: %v", err)
	}
	proj.Manifest.Novel.SeriesRoot = ".."
	proj.Manifest.Novel.Settings = []string{"../../setting-a", "@beta", "@missing"}
	if err := proj.SaveManifest(); err != nil {
		t.Fatalf("SaveManifest: %v", err)
	}

	// Register @beta in project-local .novel.json so test stays isolated from user home.
	cfgPath := ProjectConfigPath(bookDir)
	if err := SaveConfigFile(cfgPath, core.LocalConfig{
		Settings: map[string]string{"beta": settingB},
	}); err != nil {
		t.Fatalf("SaveConfigFile: %v", err)
	}

	reopened, err := OpenProject(bookDir)
	if err != nil {
		t.Fatalf("OpenProject: %v", err)
	}

	resolved, warnings := reopened.ResolveSettingRoots()
	if len(warnings) != 1 {
		t.Fatalf("expected 1 warning for @missing, got %v", warnings)
	}
	wantSettings := []string{settingA, settingB}
	if !slices.Equal(resolved, wantSettings) {
		t.Fatalf("SettingRoots = %v, want %v", resolved, wantSettings)
	}

	wantBible := []string{settingA, settingB, seriesDir, bookDir}
	if got := reopened.BibleRoots(); !slices.Equal(got, wantBible) {
		t.Fatalf("BibleRoots = %v, want %v", got, wantBible)
	}
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `CGO_ENABLED=0 go test ./pkg/storage -run TestProjectSettingRootsAndBibleRoots -v`
Expected: FAIL with compile errors (`NovelMeta.Settings`, `LocalConfig.Settings`, `ResolveSettingRoots` undefined).

- [ ] **Step 3: Add Setting & Note fields to `pkg/core/types.go`**

In `pkg/core/types.go`:
1. Add `Settings map[string]string` (`json:"settings,omitempty"`) to `LocalConfig`.
2. Add `Settings []string` (`json:"settings,omitempty"`) to `NovelMeta`.
3. Add `SettingBookEntry`, `SettingSeriesEntry`, and `SettingManifest` right after `SeriesManifest`:

```go
// SettingBookEntry records a standalone or series book participating in a setting.
type SettingBookEntry struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Path  string `json:"path"`
}

// SettingSeriesEntry records a series whose books participate in a setting.
type SettingSeriesEntry struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Path  string `json:"path"`
}

// SettingManifest represents setting.json at the root of a shared fictional setting.
type SettingManifest struct {
	ID          string               `json:"id"`
	Title       string               `json:"title"`
	Description string               `json:"description,omitempty"`
	Tags        []string             `json:"tags,omitempty"`
	Created     string               `json:"created"`
	Modified    string               `json:"modified"`
	Books       []SettingBookEntry   `json:"books"`
	Series      []SettingSeriesEntry `json:"series,omitempty"`
	WritePolicy WritePolicy          `json:"writePolicy,omitempty"`
}
```

4. Add optional setting metadata fields to `Note`:

```go
	SettingScope      string            `yaml:"settingScope,omitempty"      json:"settingScope,omitempty"`
	CanonLock         []string          `yaml:"canonLock,omitempty"         json:"canonLock,omitempty"`
	SourceRoot        string            `yaml:"-"                           json:"sourceRoot,omitempty"`
	SourceScope       string            `yaml:"-"                           json:"sourceScope,omitempty"`
```

- [ ] **Step 4: Merge `LocalConfig.Settings` and add alias & denylist path helpers in `pkg/storage/config.go`**

In `mergeLocalConfig(dst *core.LocalConfig, src core.LocalConfig)` inside `pkg/storage/config.go`, add:

```go
	if len(src.Settings) > 0 {
		if dst.Settings == nil {
			dst.Settings = make(map[string]string, len(src.Settings))
		}
		for k, v := range src.Settings {
			if strings.TrimSpace(k) != "" && strings.TrimSpace(v) != "" {
				dst.Settings[strings.TrimSpace(k)] = strings.TrimSpace(v)
			}
		}
	}
```

And add exported helpers:

```go
// GlobalDenylistPath returns the user-level global denylist YAML path.
func GlobalDenylistPath() string {
	cfgPath := UserConfigPath()
	if cfgPath == "" {
		return ""
	}
	return filepath.Join(filepath.Dir(cfgPath), "denylist.yaml")
}

// RegisterSettingAlias registers a named setting shortcut in the user global config.
func RegisterSettingAlias(alias, settingDir string) error {
	cleanAlias := strings.TrimPrefix(strings.TrimSpace(alias), "@")
	if cleanAlias == "" {
		return errors.New("storage: setting alias must not be empty")
	}
	absDir, err := filepath.Abs(settingDir)
	if err != nil {
		return fmt.Errorf("storage: abs setting dir: %w", err)
	}
	cfgPath := UserConfigPath()
	if cfgPath == "" {
		return errors.New("storage: unable to resolve user config path")
	}
	cfg, _ := LoadConfigFile(cfgPath)
	if cfg.Settings == nil {
		cfg.Settings = make(map[string]string)
	}
	cfg.Settings[cleanAlias] = absDir
	return SaveConfigFile(cfgPath, cfg)
}

// UnregisterSettingAlias removes a named setting shortcut from the user global config.
func UnregisterSettingAlias(alias string) error {
	cleanAlias := strings.TrimPrefix(strings.TrimSpace(alias), "@")
	cfgPath := UserConfigPath()
	if cfgPath == "" {
		return errors.New("storage: unable to resolve user config path")
	}
	cfg, err := LoadConfigFile(cfgPath)
	if err != nil {
		return err
	}
	delete(cfg.Settings, cleanAlias)
	return SaveConfigFile(cfgPath, cfg)
}
```

- [ ] **Step 5: Implement `ResolveSettingRoots`, `SettingRoots`, and updated `BibleRoots` in `pkg/storage/project.go`**

In `pkg/storage/project.go`:

```go
// ResolveSettingRoots resolves novel.settings entries (relative/absolute paths or @aliases)
// into deduplicated absolute paths, returning non-fatal warnings for unresolved aliases.
func (p *Project) ResolveSettingRoots() ([]string, []string) {
	if p == nil || p.Manifest.Novel == nil || len(p.Manifest.Novel.Settings) == 0 {
		return nil, nil
	}
	var roots []string
	var warnings []string
	seen := make(map[string]bool)
	for _, raw := range p.Manifest.Novel.Settings {
		ref := strings.TrimSpace(raw)
		if ref == "" {
			continue
		}
		var resolved string
		if strings.HasPrefix(ref, "@") {
			alias := strings.TrimPrefix(ref, "@")
			target := strings.TrimSpace(p.Config.Settings[alias])
			if target == "" {
				warnings = append(warnings, fmt.Sprintf("unresolved setting alias %q", ref))
				continue
			}
			resolved = filepath.Clean(target)
		} else if filepath.IsAbs(ref) {
			resolved = filepath.Clean(ref)
		} else {
			resolved = filepath.Clean(filepath.Join(p.Root, ref))
		}
		if resolved == p.Root || seen[resolved] {
			continue
		}
		seen[resolved] = true
		roots = append(roots, resolved)
	}
	return roots, warnings
}

// SettingRoots returns resolved absolute paths to all settings linked by this project.
func (p *Project) SettingRoots() []string {
	roots, _ := p.ResolveSettingRoots()
	return roots
}

// BibleRoots returns all Bible directories in precedence order:
// settings (in declared order), then shared series World Bible (if linked), then book-local overlay.
func (p *Project) BibleRoots() []string {
	settingRoots := p.SettingRoots()
	out := make([]string, 0, len(settingRoots)+2)
	seen := make(map[string]bool, len(settingRoots)+2)
	add := func(root string) {
		if root == "" || seen[root] {
			return
		}
		seen[root] = true
		out = append(out, root)
	}
	for _, sr := range settingRoots {
		add(sr)
	}
	if p.HasSharedBible() {
		add(p.SeriesRoot())
	}
	add(p.Root)
	return out
}
```

- [ ] **Step 6: Run tests and verify pass**

Run: `CGO_ENABLED=0 go test ./pkg/core ./pkg/storage -v`
Expected: PASS

- [ ] **Step 7: Commit**

```bash
git add pkg/core/types.go pkg/storage/config.go pkg/storage/project.go pkg/storage/storage_test.go
git commit -m "feat(storage): add SettingManifest types, @alias config shortcuts, and multi-setting BibleRoots"
```

---

### Task 2: Layered Story Bible Graph (`LoadGraphLayers`) & Series `EffectiveSettings()`

**Files:**
- Modify: `pkg/bible/graph.go`
- Test: `pkg/bible/graph_test.go`
- Modify: `pkg/series/series.go`
- Test: `pkg/series/series_test.go`

- [ ] **Step 1: Write failing tests for `LoadGraphLayers` and `Series.EffectiveSettings`**

Add to `pkg/bible/graph_test.go`:

```go
func TestLoadGraphLayersTracksSourceScope(t *testing.T) {
	t.Parallel()
	tmp := t.TempDir()
	settingDir := filepath.Join(tmp, "setting-a")
	bookDir := filepath.Join(tmp, "book-1")

	if err := os.MkdirAll(filepath.Join(settingDir, "notes", "location"), 0o750); err != nil {
		t.Fatal(err)
	}
	settingJSON := `{"id":"setting-vermilion","title":"Vermilion","created":"2026-01-01T00:00:00Z","modified":"2026-01-01T00:00:00Z","books":[]}`
	if err := os.WriteFile(filepath.Join(settingDir, "setting.json"), []byte(settingJSON), 0o640); err != nil {
		t.Fatal(err)
	}
	locNote := "---\nid: loc-docks\ntype: location\ntitle: The Docks\ncanonLock:\n  - region\nfields:\n  region: Harbor\n---\nOld docks.\n"
	if err := os.WriteFile(filepath.Join(settingDir, "notes", "location", "loc-docks.md"), []byte(locNote), 0o640); err != nil {
		t.Fatal(err)
	}

	proj, err := storage.InitProject(bookDir, "Book One", "Author", core.ProseFormatNEOHTML)
	if err != nil {
		t.Fatal(err)
	}
	proj.Manifest.Novel.Settings = []string{"../setting-a"}
	if err := proj.SaveManifest(); err != nil {
		t.Fatal(err)
	}
	reopened, err := storage.OpenProject(bookDir)
	if err != nil {
		t.Fatal(err)
	}

	layers, err := LoadGraphLayers(reopened)
	if err != nil {
		t.Fatalf("LoadGraphLayers: %v", err)
	}
	if len(layers) != 2 {
		t.Fatalf("expected 2 layers (setting + book), got %d", len(layers))
	}
	if layers[0].Scope != "setting:setting-vermilion" {
		t.Fatalf("layers[0].Scope = %q, want setting:setting-vermilion", layers[0].Scope)
	}
	n, ok := layers[0].Notes["loc-docks"]
	if !ok || n.SourceScope != "setting:setting-vermilion" {
		t.Fatalf("expected loc-docks with setting SourceScope, got %+v", n)
	}
}
```

Add to `pkg/series/series_test.go`:

```go
func TestSeriesEffectiveSettingsDerivedFromBooks(t *testing.T) {
	t.Parallel()
	tmp := t.TempDir()
	settingA := filepath.Join(tmp, "setting-a")
	settingB := filepath.Join(tmp, "setting-b")
	for _, d := range []string{settingA, settingB} {
		if err := os.MkdirAll(d, 0o750); err != nil {
			t.Fatal(err)
		}
	}
	s, err := InitSeries(filepath.Join(tmp, "trilogy"), "Trilogy", "Author", "")
	if err != nil {
		t.Fatal(err)
	}
	b1, err := s.CreateBook("book-1", "Book 1", 1, core.ProseFormatNEOHTML)
	if err != nil {
		t.Fatal(err)
	}
	b1.Manifest.Novel.Settings = []string{settingA}
	if err := b1.SaveManifest(); err != nil {
		t.Fatal(err)
	}
	b2, err := s.CreateBook("book-2", "Book 2", 2, core.ProseFormatNEOHTML)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(b2.SettingRoots(), []string{settingA}) {
		t.Fatalf("CreateBook should inherit common settings, got %v", b2.SettingRoots())
	}
	b2.Manifest.Novel.Settings = []string{settingA, settingB}
	if err := b2.SaveManifest(); err != nil {
		t.Fatal(err)
	}

	effective, err := s.EffectiveSettings()
	if err != nil {
		t.Fatalf("EffectiveSettings: %v", err)
	}
	want := []string{settingA, settingB}
	if !slices.Equal(effective, want) {
		t.Fatalf("EffectiveSettings = %v, want %v", effective, want)
	}
}
```

- [ ] **Step 2: Run tests to verify they fail**

Run: `CGO_ENABLED=0 go test ./pkg/bible ./pkg/series -run "TestLoadGraphLayersTracksSourceScope|TestSeriesEffectiveSettingsDerivedFromBooks" -v`
Expected: FAIL (`LoadGraphLayers` and `EffectiveSettings` undefined).

- [ ] **Step 3: Implement `GraphLayer`, `LoadGraphLayers`, and `SourceScope` tagging in `pkg/bible/graph.go`**

In `pkg/bible/graph.go`:

```go
// GraphLayer holds notes and edges loaded from a single Bible root (setting, series, or book).
type GraphLayer struct {
	Root  string               `json:"root"`
	Scope string               `json:"scope"` // "setting:<id>" | "series" | "book"
	Notes map[string]core.Note `json:"notes"`
	Edges []core.Edge          `json:"edges"`
}

// LoadGraphLayers loads each Bible root into its own GraphLayer without collapsing overrides.
func LoadGraphLayers(proj *storage.Project) ([]GraphLayer, error) {
	roots := proj.BibleRoots()
	layers := make([]GraphLayer, 0, len(roots))
	for _, root := range roots {
		scope := classifyBibleRoot(proj, root)
		loadedNotes, err := loadNotesDir(filepath.Join(root, "notes"))
		if err != nil {
			return nil, err
		}
		for id, note := range loadedNotes {
			note.SourceRoot = root
			note.SourceScope = scope
			loadedNotes[id] = note
		}
		loadedEdges, err := loadEdgesFile(filepath.Join(root, "links", "edges.jsonl"))
		if err != nil {
			return nil, err
		}
		layers = append(layers, GraphLayer{
			Root:  root,
			Scope: scope,
			Notes: loadedNotes,
			Edges: loadedEdges,
		})
	}
	return layers, nil
}

func classifyBibleRoot(proj *storage.Project, root string) string {
	if root == proj.Root {
		return "book"
	}
	if proj.HasSharedBible() && root == proj.SeriesRoot() {
		return "series"
	}
	raw, err := os.ReadFile(filepath.Join(root, "setting.json"))
	if err == nil {
		var sm core.SettingManifest
		if json.Unmarshal(raw, &sm) == nil && strings.TrimSpace(sm.ID) != "" {
			return "setting:" + sm.ID
		}
	}
	return "setting:" + filepath.Base(root)
}
```

Refactor `LoadGraph(proj *storage.Project)` to call `LoadGraphLayers(proj)` and merge each layer's `Notes` and `Edges` in order (eliminating duplicate loading logic).

- [ ] **Step 4: Implement `Series.EffectiveSettings()` and common-setting inheritance in `pkg/series/series.go`**

Add to `pkg/series/series.go`:

```go
// EffectiveSettings derives the deduplicated union of resolved setting roots across
// all books registered in the series.
func (s *Series) EffectiveSettings() ([]string, error) {
	books, err := s.OpenBooks()
	if err != nil {
		return nil, err
	}
	var out []string
	seen := make(map[string]bool)
	for _, b := range books {
		for _, sr := range b.SettingRoots() {
			if !seen[sr] {
				seen[sr] = true
				out = append(out, sr)
			}
		}
	}
	return out, nil
}

func (s *Series) commonSettings() []string {
	books, err := s.OpenBooks()
	if err != nil || len(books) == 0 {
		return nil
	}
	counts := make(map[string]int)
	var order []string
	for _, b := range books {
		for _, sr := range b.SettingRoots() {
			if counts[sr] == 0 {
				order = append(order, sr)
			}
			counts[sr]++
		}
	}
	var common []string
	for _, sr := range order {
		if counts[sr] == len(books) {
			common = append(common, sr)
		}
	}
	return common
}
```

In `Series.CreateBook`, capture `inherited := s.commonSettings()` before creating the new book, and after `s.AttachBook`, if `len(inherited) > 0`, set `proj.Manifest.Novel.Settings` to relative paths (falling back to absolute) for each inherited setting root and call `proj.SaveManifest()`.

- [ ] **Step 5: Run tests to verify pass**

Run: `CGO_ENABLED=0 go test ./pkg/bible ./pkg/series -v`
Expected: PASS

- [ ] **Step 6: Commit**

```bash
git add pkg/bible/graph.go pkg/bible/graph_test.go pkg/series/series.go pkg/series/series_test.go
git commit -m "feat(bible,series): add layered graph inspection and derived series EffectiveSettings"
```

---

### Task 3: `pkg/names` — Tokenization, Name Registry & Prose Proper-Noun Scanner

**Files:**
- Create: `pkg/names/doc.go`
- Create: `pkg/names/tokens.go`
- Create: `pkg/names/prose.go`
- Create: `pkg/names/registry.go`
- Test: `pkg/names/registry_test.go`

- [ ] **Step 1: Write failing tests for tokenization, registry building, and prose proper-noun scanning**

Create `pkg/names/registry_test.go`:

```go
package names

import (
	"path/filepath"
	"slices"
	"testing"

	"github.com/darkliquid/novel/pkg/bible"
	"github.com/darkliquid/novel/pkg/core"
	"github.com/darkliquid/novel/pkg/storage"
)

func TestExtractDistinctiveTokensMercerVariants(t *testing.T) {
	t.Parallel()
	cases := []struct {
		input string
		want  []string
	}{
		{"Inspector David Mercer", []string{"david", "mercer"}},
		{"Mercer Avenue", []string{"mercer"}},
		{"Mercer's Diner", []string{"mercer"}},
		{"The Old Harbor Tavern", []string{"old"}},
	}
	for _, tc := range cases {
		got := ExtractDistinctiveTokens(tc.input)
		if !slices.Equal(got, tc.want) {
			t.Errorf("ExtractDistinctiveTokens(%q) = %v, want %v", tc.input, got, tc.want)
		}
	}
}

func TestBuildRegistryAndLookupWithProseScan(t *testing.T) {
	t.Parallel()
	tmp := t.TempDir()
	proj, err := storage.InitProject(filepath.Join(tmp, "book-1"), "Book One", "Author", core.ProseFormatNEOHTML)
	if err != nil {
		t.Fatal(err)
	}
	if err := bible.UpsertNote(proj, core.Note{
		ID:      "char-david-mercer",
		Type:    core.NoteTypeCharacter,
		Title:   "David Mercer",
		Aliases: []string{"Inspector Mercer"},
	}); err != nil {
		t.Fatal(err)
	}
	chID := proj.Manifest.ChapterOrder[0]
	if err := proj.WriteChapter(chID, "<p>David Mercer walked past Redwick Pharmacy on his way home.</p>"); err != nil {
		t.Fatal(err)
	}

	reg, err := BuildRegistry([]*storage.Project{proj}, RegistryOptions{ScanProse: true})
	if err != nil {
		t.Fatalf("BuildRegistry: %v", err)
	}
	hits := reg.Lookup("Mercer")
	if len(hits) < 2 {
		t.Fatalf("expected title + alias hits for Mercer, got %+v", hits)
	}
	proseHits := reg.Lookup("Redwick")
	if len(proseHits) == 0 || !proseHits[0].FromProse {
		t.Fatalf("expected prose proper-noun hit for Redwick Pharmacy, got %+v", proseHits)
	}
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `CGO_ENABLED=0 go test ./pkg/names -v`
Expected: FAIL (package/symbols do not exist yet).

- [ ] **Step 3: Implement `pkg/names/doc.go` and `pkg/names/tokens.go`**

Create `pkg/names/doc.go`:

```go
// Package names implements the cross-book Name Registry, distinctive-token collision
// detection, intentional-reuse exceptions, and multi-scope composable denylists.
package names
```

Create `pkg/names/tokens.go` with pure-Go normalization (`NormalizeName`), possessive `'s` stripping, honorific/generic-suffix stopword tables (using helper functions rather than mutable package globals to satisfy `gochecknoglobals`), and `ExtractDistinctiveTokens(raw string) []string` (minimum distinctive token length `minDistinctiveTokenLen = 3`).

```go
package names

import (
	"slices"
	"strings"
	"unicode"
)

const minDistinctiveTokenLen = 3

// NormalizeName lowercases, strips possessives ('s / ’s), collapses whitespace,
// and strips non-alphanumeric punctuation except spaces and hyphens.
func NormalizeName(raw string) string {
	s := strings.TrimSpace(raw)
	s = strings.ReplaceAll(s, "\u2019", "'")
	s = strings.ToLower(s)
	var b strings.Builder
	b.Grow(len(s))
	lastSpace := true
	for _, r := range s {
		switch {
		case unicode.IsLetter(r) || unicode.IsDigit(r) || r == '\'' || r == '-':
			b.WriteRune(r)
			lastSpace = false
		default:
			if !lastSpace {
				b.WriteByte(' ')
				lastSpace = true
			}
		}
	}
	fields := strings.Fields(b.String())
	for i, f := range fields {
		f = strings.TrimSuffix(f, "'s")
		f = strings.Trim(f, "'-")
		fields[i] = f
	}
	return strings.TrimSpace(strings.Join(fields, " "))
}

// ExtractDistinctiveTokens returns deduplicated distinctive tokens (surnames, stems)
// after removing titles/honorifics, articles, and generic place/business suffixes.
func ExtractDistinctiveTokens(raw string) []string {
	norm := NormalizeName(raw)
	if norm == "" {
		return nil
	}
	var out []string
	for _, tok := range strings.Fields(norm) {
		if len(tok) < minDistinctiveTokenLen || isGenericNameToken(tok) {
			continue
		}
		if !slices.Contains(out, tok) {
			out = append(out, tok)
		}
	}
	return out
}

func isGenericNameToken(tok string) bool {
	switch tok {
	case "the", "and", "for", "from", "with", "into", "onto", "over", "under", "near",
		"mr", "mrs", "ms", "miss", "dr", "prof", "professor", "sir", "madam", "lady", "lord",
		"captain", "capt", "inspector", "detective", "sergeant", "sgt", "lieutenant", "major",
		"general", "colonel", "mayor", "governor", "king", "queen", "prince", "princess",
		"saint", "father", "mother", "brother", "sister", "uncle", "aunt",
		"street", "road", "avenue", "ave", "lane", "way", "drive", "boulevard", "blvd",
		"court", "place", "square", "plaza", "circle", "alley", "terrace", "parkway",
		"district", "ward", "quarter", "sector", "zone", "city", "town", "village", "county",
		"harbor", "harbour", "port", "station", "bridge", "tower", "gate", "hall", "house",
		"manor", "castle", "palace", "fort", "keep", "hill", "mount", "mountain", "valley",
		"river", "lake", "bay", "island", "isle", "forest", "woods", "park", "garden",
		"cafe", "café", "diner", "bar", "pub", "tavern", "inn", "hotel", "motel", "lodge",
		"shop", "store", "market", "bakery", "pharmacy", "bank", "clinic", "hospital",
		"corp", "corporation", "inc", "ltd", "llc", "company", "group", "guild", "order",
		"syndicate", "club", "society", "church", "temple", "abbey", "chapel", "school",
		"college", "university", "academy", "institute", "office", "agency", "bureau",
		"north", "south", "east", "west", "central", "upper", "lower", "new", "great", "little":
		return true
	default:
		return false
	}
}
```

- [ ] **Step 4: Implement `pkg/names/prose.go` and `pkg/names/registry.go`**

Create `pkg/names/prose.go` scanning `proj.LoadChapters()` paragraphs, stripping punctuation, collecting capitalized multi-word or mid-sentence single-word proper nouns (excluding sentence-initial common English words and any surface already present in the project's Bible names/aliases).

Create `pkg/names/registry.go` defining:
- `NameEntry` (`RawName`, `Normalized`, `Tokens`, `EntityID`, `NoteType`, `SourceScope`, `SourceRoot`, `BookID`, `BookTitle`, `FilePath`, `FromProse`, `ChapterID`, `SceneNum`, `ParagraphIdx`, `Excerpt`)
- `RegistryOptions` (`ScanProse bool`, `ExtraBibleRoots []string`)
- `Registry` (`Entries []NameEntry`, `Books []string`)
- `BuildRegistry(projects []*storage.Project, opts RegistryOptions) (*Registry, error)`
- `(r *Registry) Lookup(query string) []NameEntry` (matches normalized exact or distinctive token)
- `(r *Registry) Filter(noteType core.NoteType, bookID string) []NameEntry`

- [ ] **Step 5: Run tests to verify pass**

Run: `CGO_ENABLED=0 go test ./pkg/names -v`
Expected: PASS

- [ ] **Step 6: Commit**

```bash
git add pkg/names/doc.go pkg/names/tokens.go pkg/names/prose.go pkg/names/registry.go pkg/names/registry_test.go
git commit -m "feat(names): add Name Registry, distinctive-token extraction, and prose proper-noun scanner"
```

---

### Task 4: `pkg/names` — Collision Detection & Intentional Reuse Exceptions

**Files:**
- Create: `pkg/names/exceptions.go`
- Create: `pkg/names/collisions.go`
- Test: `pkg/names/collisions_test.go`

- [ ] **Step 1: Write failing tests for exact collisions, surname/token collisions, shared-ID exclusion, family-edge suppression, and `exceptions.yaml`**

Create `pkg/names/collisions_test.go`:

```go
package names

import (
	"path/filepath"
	"testing"

	"github.com/darkliquid/novel/pkg/bible"
	"github.com/darkliquid/novel/pkg/core"
	"github.com/darkliquid/novel/pkg/storage"
)

func TestDetectCollisionsMercerAndFamilyException(t *testing.T) {
	t.Parallel()
	tmp := t.TempDir()
	b1, err := storage.InitProject(filepath.Join(tmp, "book-1"), "Book One", "Author", core.ProseFormatNEOHTML)
	if err != nil {
		t.Fatal(err)
	}
	b2, err := storage.InitProject(filepath.Join(tmp, "book-2"), "Book Two", "Author", core.ProseFormatNEOHTML)
	if err != nil {
		t.Fatal(err)
	}

	// Book 1 has two Mercer siblings (linked by family edge -> no collision between them).
	_ = bible.UpsertNote(b1, core.Note{ID: "char-david-mercer", Type: core.NoteTypeCharacter, Title: "David Mercer"})
	_ = bible.UpsertNote(b1, core.Note{ID: "char-claire-mercer", Type: core.NoteTypeCharacter, Title: "Claire Mercer"})
	_ = bible.UpsertEdge(b1, core.Edge{
		ID: "edge-sib", From: "char-david-mercer", To: "char-claire-mercer",
		Category: core.EdgeRelationship, Label: "sibling",
	})

	// Book 2 has unrelated Mercer Avenue -> token collision!
	_ = bible.UpsertNote(b2, core.Note{ID: "loc-mercer-ave", Type: core.NoteTypeLocation, Title: "Mercer Avenue"})

	reg, err := BuildRegistry([]*storage.Project{b1, b2}, RegistryOptions{})
	if err != nil {
		t.Fatal(err)
	}
	collisions := DetectCollisions(reg, CollisionOptions{
		Projects: []*storage.Project{b1, b2},
	})
	if len(collisions) != 1 {
		t.Fatalf("expected 1 token collision (Mercer Avenue vs Mercer family), got %d: %+v", len(collisions), collisions)
	}
	if collisions[0].Kind != CollisionToken || collisions[0].Key != "mercer" {
		t.Fatalf("unexpected collision: %+v", collisions[0])
	}

	// Adding an explicit exception suppresses the collision.
	exc := []ExceptionEntry{{
		Token:     "mercer",
		EntityIDs: []string{"char-david-mercer", "char-claire-mercer", "loc-mercer-ave"},
		Reason:    "Avenue named after Mercer family",
	}}
	afterExc := DetectCollisions(reg, CollisionOptions{
		Projects:   []*storage.Project{b1, b2},
		Exceptions: exc,
	})
	if len(afterExc) != 0 {
		t.Fatalf("expected 0 collisions after exception, got %+v", afterExc)
	}
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `CGO_ENABLED=0 go test ./pkg/names -run TestDetectCollisionsMercerAndFamilyException -v`
Expected: FAIL (`DetectCollisions`, `ExceptionEntry`, `CollisionToken` undefined).

- [ ] **Step 3: Implement `pkg/names/exceptions.go` and `pkg/names/collisions.go`**

Create `pkg/names/exceptions.go`:
- `ExceptionEntry` (`Token`, `Name`, `EntityIDs []string`, `Reason`, `SourcePath`)
- `ExceptionFile` (`Exceptions []ExceptionEntry`)
- `LoadExceptionFile(path string) (ExceptionFile, error)` (returns empty struct if file does not exist)
- `SaveExceptionFile(path string, f ExceptionFile) error` (creates parent `names/` dir and uses `storage.WriteFileAtomic`)
- `LoadLayeredExceptions(roots []string) ([]ExceptionEntry, error)`

Create `pkg/names/collisions.go`:
- `CollisionKind` (`CollisionExact = "exact"`, `CollisionToken = "token"`)
- `Collision` (`Kind`, `Severity`, `Key`, `Entries []NameEntry`, `EntityIDs []string`, `Books []string`)
- `CollisionOptions` (`Projects []*storage.Project`, `Exceptions []ExceptionEntry`, `FamilyPairs map[[2]string]bool`)
- `DetectCollisions(reg *Registry, opts CollisionOptions) []Collision`:
  1. Collects kinship/named-after pairs from all `opts.Projects`' Bible graphs (`EdgeRelationship` with label containing `family`, `sibling`, `parent`, `child`, `spouse`, `married`, `relative`, `named_after`).
  2. Groups entries by `Normalized` -> flags `CollisionExact` whenever ≥ 2 distinct `EntityID`s (or prose-vs-entity) appear and are not exempted.
  3. Groups entries by distinctive token -> flags `CollisionToken` whenever ≥ 2 distinct `EntityID`s appear that are not all covered by exact collision, kinship pairs, or `opts.Exceptions`.
  4. Sorts results deterministically (`exact` before `token`, then alphabetically by `Key`).

- [ ] **Step 4: Run tests to verify pass**

Run: `CGO_ENABLED=0 go test ./pkg/names -v`
Expected: PASS

- [ ] **Step 5: Commit**

```bash
git add pkg/names/exceptions.go pkg/names/collisions.go pkg/names/collisions_test.go
git commit -m "feat(names): add exact and distinctive-token collision detection with family and exception suppression"
```

---

### Task 5: `pkg/names` — Multi-Scope Composable Denylists

**Files:**
- Create: `pkg/names/denylist.go`
- Test: `pkg/names/denylist_test.go`

- [ ] **Step 1: Write failing tests for composable denylists (`global ∪ setting ∪ series ∪ book`, `types`, `books`, `series`, `settings`, `allow` overrides)**

Create `pkg/names/denylist_test.go`:

```go
package names

import (
	"path/filepath"
	"testing"

	"github.com/darkliquid/novel/pkg/core"
)

func TestDenylistMultiScopeAndTypeFiltering(t *testing.T) {
	t.Parallel()
	tmp := t.TempDir()
	globalPath := filepath.Join(tmp, "global-denylist.yaml")
	settingPath := filepath.Join(tmp, "setting", "names", "denylist.yaml")
	bookPath := filepath.Join(tmp, "book", "names", "denylist.yaml")

	if err := SaveDenylistFile(globalPath, DenylistFile{
		Rules: []DenylistRule{
			{ID: "deny-mercer", Pattern: "Mercer", Match: MatchToken, Reason: "Overused", Suggest: []string{"Harrow"}},
			{ID: "deny-vance-char", Pattern: "Vance", Match: MatchToken, Types: []core.NoteType{core.NoteTypeCharacter}, Reason: "Avoid for characters"},
		},
	}); err != nil {
		t.Fatal(err)
	}
	if err := SaveDenylistFile(settingPath, DenylistFile{
		Rules: []DenylistRule{
			{ID: "deny-regex", Pattern: "^kael", Match: MatchRegex, Reason: "Too fantasy-trope"},
		},
	}); err != nil {
		t.Fatal(err)
	}
	if err := SaveDenylistFile(bookPath, DenylistFile{
		Allow: []AllowEntry{
			{RuleID: "deny-mercer", EntityIDs: []string{"loc-mercer-memorial"}, Reason: "Canonical landmark"},
		},
	}); err != nil {
		t.Fatal(err)
	}

	layered, err := LoadLayeredDenylist([]DenylistSource{
		{Scope: "global", Path: globalPath},
		{Scope: "setting:vermilion", Path: settingPath},
		{Scope: "book:book-1", Path: bookPath},
	})
	if err != nil {
		t.Fatalf("LoadLayeredDenylist: %v", err)
	}

	entries := []NameEntry{
		{RawName: "David Mercer", Normalized: "david mercer", Tokens: []string{"david", "mercer"}, EntityID: "char-1", NoteType: core.NoteTypeCharacter, BookID: "book-1"},
		{RawName: "Mercer Memorial", Normalized: "mercer memorial", Tokens: []string{"mercer", "memorial"}, EntityID: "loc-mercer-memorial", NoteType: core.NoteTypeLocation, BookID: "book-1"},
		{RawName: "Vance Street", Normalized: "vance street", Tokens: []string{"vance"}, EntityID: "loc-vance", NoteType: core.NoteTypeLocation, BookID: "book-1"},
		{RawName: "Elena Vance", Normalized: "elena vance", Tokens: []string{"elena", "vance"}, EntityID: "char-2", NoteType: core.NoteTypeCharacter, BookID: "book-1"},
		{RawName: "Kaelen Thorne", Normalized: "kaelen thorne", Tokens: []string{"kaelen", "thorne"}, EntityID: "char-3", NoteType: core.NoteTypeCharacter, BookID: "book-1"},
	}

	hits, err := EvaluateDenylist(layered, entries, EvalContext{BookID: "book-1", SettingIDs: []string{"vermilion"}})
	if err != nil {
		t.Fatalf("EvaluateDenylist: %v", err)
	}
	if len(hits) != 3 {
		t.Fatalf("expected 3 violations (David Mercer, Elena Vance, Kaelen Thorne), got %d: %+v", len(hits), hits)
	}
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `CGO_ENABLED=0 go test ./pkg/names -run TestDenylistMultiScopeAndTypeFiltering -v`
Expected: FAIL (`DenylistFile`, `LoadLayeredDenylist`, `EvaluateDenylist` undefined).

- [ ] **Step 3: Implement `pkg/names/denylist.go`**

Implement:
- `MatchMode` (`MatchToken = "token"`, `MatchExact = "exact"`, `MatchRegex = "regex"`)
- `DenylistRule`, `AllowEntry`, `DenylistFile`, `DenylistSource`, `LayeredDenylist`, `EvalContext`, `DenylistHit`
- `LoadDenylistFile(path string) (DenylistFile, error)`
- `SaveDenylistFile(path string, f DenylistFile) error`
- `LoadLayeredDenylist(sources []DenylistSource) (*LayeredDenylist, error)`
- `SourcesForProject(proj *storage.Project) []DenylistSource` (assembles `global` + each `proj.SettingRoots()` + `SeriesRoot` + `BookRoot`)
- `EvaluateDenylist(dl *LayeredDenylist, entries []NameEntry, ctx EvalContext) ([]DenylistHit, error)` (checks `types`, `books`, `series`, `settings` predicates, runs `token` / `exact` / `regex` match, skips entries matched by `allow`).

- [ ] **Step 4: Run tests to verify pass**

Run: `CGO_ENABLED=0 go test ./pkg/names -v`
Expected: PASS

- [ ] **Step 5: Commit**

```bash
git add pkg/names/denylist.go pkg/names/denylist_test.go
git commit -m "feat(names): add multi-scope composable denylist engine with allow overrides"
```

---

### Task 6: `pkg/setting` — Setting Lifecycle, `AddBook`, `AddSeries`, & `Remove`

**Files:**
- Create: `pkg/setting/doc.go`
- Create: `pkg/setting/setting.go`
- Test: `pkg/setting/setting_test.go`

- [ ] **Step 1: Write failing tests for `Init`, `Open`, `AddBook`, `AddSeries`, `RemoveBook`, and overlapping multi-setting membership**

Create `pkg/setting/setting_test.go`:

```go
package setting

import (
	"path/filepath"
	"slices"
	"testing"

	"github.com/darkliquid/novel/pkg/core"
	"github.com/darkliquid/novel/pkg/series"
	"github.com/darkliquid/novel/pkg/storage"
)

func TestSettingInitAddBookAddSeriesAndOverlap(t *testing.T) {
	t.Parallel()
	tmp := t.TempDir()
	s1, err := Init(filepath.Join(tmp, "vermilion"), "Vermilion City", "Coastal noir city", []string{"noir"})
	if err != nil {
		t.Fatalf("Init s1: %v", err)
	}
	s2, err := Init(filepath.Join(tmp, "near-future"), "Near Future Tech", "Shared tech canon", nil)
	if err != nil {
		t.Fatalf("Init s2: %v", err)
	}

	standalone, err := storage.InitProject(filepath.Join(tmp, "standalone"), "Standalone", "Author", core.ProseFormatNEOHTML)
	if err != nil {
		t.Fatal(err)
	}
	trilogy, err := series.InitSeries(filepath.Join(tmp, "trilogy"), "Trilogy", "Author", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := trilogy.CreateBook("b1", "Book 1", 1, core.ProseFormatNEOHTML); err != nil {
		t.Fatal(err)
	}
	if _, err := trilogy.CreateBook("b2", "Book 2", 2, core.ProseFormatNEOHTML); err != nil {
		t.Fatal(err)
	}

	if err := s1.AddBook(standalone.Root); err != nil {
		t.Fatalf("AddBook: %v", err)
	}
	if err := s1.AddSeries(trilogy.Root); err != nil {
		t.Fatalf("AddSeries: %v", err)
	}
	if err := s2.AddBook(standalone.Root); err != nil {
		t.Fatalf("AddBook overlap: %v", err)
	}

	books, err := s1.OpenMemberBooks()
	if err != nil {
		t.Fatalf("OpenMemberBooks: %v", err)
	}
	if len(books) != 3 {
		t.Fatalf("expected 3 member books in s1, got %d", len(books))
	}

	reopenedStandalone, err := storage.OpenProject(standalone.Root)
	if err != nil {
		t.Fatal(err)
	}
	wantRoots := []string{s1.Root, s2.Root}
	if !slices.Equal(reopenedStandalone.SettingRoots(), wantRoots) {
		t.Fatalf("standalone SettingRoots = %v, want %v", reopenedStandalone.SettingRoots(), wantRoots)
	}

	if err := s2.RemoveBook(standalone.Root, false); err != nil {
		t.Fatalf("RemoveBook: %v", err)
	}
	reopenedAfter, _ := storage.OpenProject(standalone.Root)
	if !slices.Equal(reopenedAfter.SettingRoots(), []string{s1.Root}) {
		t.Fatalf("after remove, SettingRoots = %v, want [%s]", reopenedAfter.SettingRoots(), s1.Root)
	}
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `CGO_ENABLED=0 go test ./pkg/setting -v`
Expected: FAIL (package does not exist).

- [ ] **Step 3: Implement `pkg/setting/doc.go` and `pkg/setting/setting.go`**

Create `pkg/setting/doc.go` and `pkg/setting/setting.go` implementing:
- `Setting` (`Root string`, `Manifest core.SettingManifest`)
- `Init(dir, title, description string, tags []string) (*Setting, error)` (creates `notes/`, `links/edges.jsonl`, `names/`, `assets/`, `.novel/locks/`, `setting.json`)
- `Open(dir string) (*Setting, error)` (opens `setting.json`)
- `(s *Setting) SaveManifest() error`
- `(s *Setting) ResolvePath(p string) string`
- `(s *Setting) AddBook(bookDir string) error` (updates `book.json` `novel.settings` with relative path if not already present, upserts `SettingBookEntry` in `setting.json`)
- `(s *Setting) AddSeries(seriesDir string) error` (opens series, calls `AddBook` for every book in the series, upserts `SettingSeriesEntry` in `setting.json`)
- `(s *Setting) AddPath(bookOrSeriesDir string) ([]string, error)` (auto-detects `series.json` vs `book.json`)
- `(s *Setting) RemoveBook(bookDir string, copyReferenced bool) error` (removes setting ref from `book.json` and `setting.json`; when `copyReferenced` is true, copies setting notes referenced in edges/scenes into book-local `notes/`)
- `(s *Setting) RemoveSeries(seriesDir string, copyReferenced bool) error`
- `(s *Setting) OpenMemberBooks() ([]*storage.Project, error)`

- [ ] **Step 4: Run tests to verify pass**

Run: `CGO_ENABLED=0 go test ./pkg/setting -v`
Expected: PASS

- [ ] **Step 5: Commit**

```bash
git add pkg/setting/doc.go pkg/setting/setting.go pkg/setting/setting_test.go
git commit -m "feat(setting): implement Setting lifecycle, member book/series attachment, and overlapping links"
```

---

### Task 7: `pkg/setting` — Non-Destructive `BuildAnalysis` & Selective `Promote`/Merge

**Files:**
- Create: `pkg/setting/build.go`
- Create: `pkg/setting/promote.go`
- Test: `pkg/setting/build_promote_test.go`

- [ ] **Step 1: Write failing tests for `Build` candidate bucketing and `Promote` merging duplicate IDs with snapshot creation**

Create `pkg/setting/build_promote_test.go`:

```go
package setting

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/darkliquid/novel/pkg/bible"
	"github.com/darkliquid/novel/pkg/core"
	"github.com/darkliquid/novel/pkg/storage"
)

func TestBuildAnalysisAndSelectivePromoteMerge(t *testing.T) {
	t.Parallel()
	tmp := t.TempDir()
	b1, _ := storage.InitProject(filepath.Join(tmp, "book-1"), "Book One", "Author", core.ProseFormatNEOHTML)
	b2, _ := storage.InitProject(filepath.Join(tmp, "book-2"), "Book Two", "Author", core.ProseFormatNEOHTML)

	// Shared location under two different local IDs in Book 1 and Book 2.
	_ = bible.UpsertNote(b1, core.Note{ID: "loc-old-docks", Type: core.NoteTypeLocation, Title: "The Docks", Fields: map[string]string{"region": "Harbor"}})
	_ = bible.UpsertNote(b2, core.Note{ID: "loc-the-docks", Type: core.NoteTypeLocation, Title: "The Docks", Aliases: []string{"Harbor Docks"}})
	// World-level single-book candidate.
	_ = bible.UpsertNote(b1, core.Note{ID: "fac-iron-guild", Type: core.NoteTypeFaction, Title: "Iron Guild"})
	// Book-local character.
	_ = bible.UpsertNote(b1, core.Note{ID: "char-jane", Type: core.NoteTypeCharacter, Title: "Jane Doe"})

	settingDir := filepath.Join(tmp, "vermilion")
	s, report, err := Build(settingDir, BuildOptions{
		Title: "Vermilion",
		From:  []string{b1.Root, b2.Root},
	})
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	if len(report.SharedCandidates) != 1 {
		t.Fatalf("expected 1 shared candidate (The Docks), got %+v", report.SharedCandidates)
	}
	if len(report.WorldCandidates) != 1 {
		t.Fatalf("expected 1 world candidate (Iron Guild), got %+v", report.WorldCandidates)
	}
	if len(report.BookLocal) != 1 {
		t.Fatalf("expected 1 book-local note (Jane Doe), got %+v", report.BookLocal)
	}

	// Promote shared candidates only.
	res, err := s.Promote(PromoteOptions{
		Candidates: report.SharedCandidates,
		DryRun:     false,
	})
	if err != nil {
		t.Fatalf("Promote: %v", err)
	}
	if res.PromotedCount != 1 {
		t.Fatalf("expected 1 promoted note, got %+v", res)
	}
	// Verify setting now has the unified note and duplicate local file in book-2 was cleaned up.
	if _, err := os.Stat(filepath.Join(s.Root, "notes", "location", "loc-old-docks.md")); err != nil {
		t.Fatalf("expected promoted setting note: %v", err)
	}
	if _, err := os.Stat(filepath.Join(b2.Root, "notes", "location", "loc-the-docks.md")); !os.IsNotExist(err) {
		t.Fatalf("expected duplicate local note in book-2 to be removed")
	}
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `CGO_ENABLED=0 go test ./pkg/setting -run TestBuildAnalysisAndSelectivePromoteMerge -v`
Expected: FAIL (`Build`, `Promote` undefined).

- [ ] **Step 3: Implement `pkg/setting/build.go` and `pkg/setting/promote.go`**

In `pkg/setting/build.go`:
- `BuildOptions` (`Title`, `Description`, `Tags`, `From []string`)
- `PromoteCandidate` (`CanonicalID`, `Type`, `Title`, `Aliases`, `PrimaryBook`, `Sources []CandidateSource`, `FieldDivergences map[string]map[string]string`, `MergeIDs []string`)
- `BuildReport` (`SettingID`, `SettingRoot`, `MemberBooks`, `SharedCandidates`, `WorldCandidates`, `BookLocal`, `Collisions`, `DenylistHits`)
- `Build(dir string, opts BuildOptions) (*Setting, *BuildReport, error)`:
  - Opens or initializes `Setting` at `dir`.
  - Calls `s.AddPath` for each `--from` path.
  - Calls `s.AnalyzeCandidates()`.
- `SavePromotePlan(path string, candidates []PromoteCandidate) error` and `LoadPromotePlan(path string) ([]PromoteCandidate, error)`.

In `pkg/setting/promote.go`:
- `PromoteOptions` (`Candidates []PromoteCandidate`, `KeepOverlays bool`, `DryRun bool`)
- `PromoteResult` (`DryRun`, `PromotedCount`, `MergedIDs map[string]string`, `Snapshots map[string]string`, `RemovedLocal []string`)
- `(s *Setting) Promote(opts PromoteOptions) (*PromoteResult, error)`:
  - When not `DryRun`, acquires lock via `lock.AcquireFileLock`, creates `pre-setting-promote` snapshots on affected books via `snapshot.Create`, writes unified Markdown note to `<setting>/notes/<type>/<canonicalID>.md` via `storage.FormatNoteMarkdown` + `storage.WriteFileAtomic`, merges aliases and non-conflicting fields, rewrites remapped IDs in member books' `links/edges.jsonl` and `scenes/*.json`, and removes redundant local note files unless `KeepOverlays` is true.

- [ ] **Step 4: Run tests to verify pass**

Run: `CGO_ENABLED=0 go test ./pkg/setting -v`
Expected: PASS

- [ ] **Step 5: Commit**

```bash
git add pkg/setting/build.go pkg/setting/promote.go pkg/setting/build_promote_test.go
git commit -m "feat(setting): add non-destructive Build candidate analysis and selective Promote/merge"
```

---

### Task 8: `pkg/setting` — Deterministic Compatibility Linter & Geography Checker

**Files:**
- Create: `pkg/setting/geo.go`
- Create: `pkg/setting/audit.go`
- Test: `pkg/setting/audit_test.go`

- [ ] **Step 1: Write failing tests covering geography conflicts, cycles, off-setting `external` exemption, `canonLock` violation, `entity_type_mismatch`, and `cross_setting_conflict`**

Create `pkg/setting/audit_test.go`:

```go
package setting

import (
	"path/filepath"
	"slices"
	"testing"

	"github.com/darkliquid/novel/pkg/bible"
	"github.com/darkliquid/novel/pkg/core"
	"github.com/darkliquid/novel/pkg/storage"
)

func TestCheckSettingGeoCanonLockExternalAndCrossSetting(t *testing.T) {
	t.Parallel()
	tmp := t.TempDir()
	s1, _ := Init(filepath.Join(tmp, "setting-1"), "Vermilion", "", nil)
	s2, _ := Init(filepath.Join(tmp, "setting-2"), "Coastal League", "", nil)
	b1, _ := storage.InitProject(filepath.Join(tmp, "book-1"), "Book One", "Author", core.ProseFormatNEOHTML)
	b2, _ := storage.InitProject(filepath.Join(tmp, "book-2"), "Book Two", "Author", core.ProseFormatNEOHTML)

	// Setting 1 defines Harbor Station with locked region "North Ward".
	writeSettingNote(t, s1.Root, core.Note{
		ID:        "loc-harbor-station",
		Type:      core.NoteTypeLocation,
		Title:     "Harbor Station",
		CanonLock: []string{"region"},
		Fields:    map[string]string{"region": "North Ward", "parent_location": "loc-north-ward"},
	})
	// Setting 2 defines Harbor Station with conflicting region -> cross_setting_conflict.
	writeSettingNote(t, s2.Root, core.Note{
		ID:     "loc-harbor-station",
		Type:   core.NoteTypeLocation,
		Title:  "Harbor Station",
		Fields: map[string]string{"region": "South Docks"},
	})

	_ = s1.AddBook(b1.Root)
	_ = s2.AddBook(b1.Root)
	_ = s1.AddBook(b2.Root)

	// Book 1 overrides locked region -> canon_lock_violation; adds external off-setting Paris -> NOT flagged as orphan.
	_ = bible.UpsertNote(b1, core.Note{
		ID:     "loc-harbor-station",
		Type:   core.NoteTypeLocation,
		Title:  "Harbor Station",
		Fields: map[string]string{"region": "East Pier"},
	})
	_ = bible.UpsertNote(b1, core.Note{
		ID:           "loc-paris",
		Type:         core.NoteTypeLocation,
		Title:        "Paris",
		SettingScope: "external",
	})
	// Book 2 creates directional contradiction: A north_of B AND B north_of A.
	_ = bible.UpsertEdge(b2, core.Edge{ID: "e1", From: "loc-a", To: "loc-b", Category: core.EdgeLocation, Label: "north_of"})
	_ = bible.UpsertEdge(b2, core.Edge{ID: "e2", From: "loc-b", To: "loc-a", Category: core.EdgeLocation, Label: "north_of"})

	reopenedB1, _ := storage.OpenProject(b1.Root)
	bookReport, err := CheckBook(reopenedB1, CheckOptions{})
	if err != nil {
		t.Fatalf("CheckBook: %v", err)
	}
	codes := findingCodes(bookReport.Findings)
	if !slices.Contains(codes, CodeCanonLockViolation) {
		t.Errorf("expected %s in %v", CodeCanonLockViolation, codes)
	}
	if !slices.Contains(codes, CodeCrossSettingConflict) {
		t.Errorf("expected %s in %v", CodeCrossSettingConflict, codes)
	}
	if slices.Contains(codes, CodeGeoOrphanLocation) {
		t.Errorf("external location loc-paris should not trigger %s", CodeGeoOrphanLocation)
	}

	settingReport, err := s1.Check(CheckOptions{})
	if err != nil {
		t.Fatalf("s1.Check: %v", err)
	}
	sCodes := findingCodes(settingReport.Findings)
	if !slices.Contains(sCodes, CodeGeoDirectionConflict) {
		t.Errorf("expected %s in %v", CodeGeoDirectionConflict, sCodes)
	}
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `CGO_ENABLED=0 go test ./pkg/setting -run TestCheckSettingGeoCanonLockExternalAndCrossSetting -v`
Expected: FAIL (`CheckBook`, `Check`, `CodeCanonLockViolation` undefined).

- [ ] **Step 3: Implement `pkg/setting/geo.go` and `pkg/setting/audit.go`**

In `pkg/setting/geo.go`:
- Check `geo_parent_conflict` (multiple distinct parents via `fields.parent_location` or `EdgeLocation` with label `located_in`)
- Check `geo_cycle` (DFS cycle detection on `located_in` / `parent_location` directed graph)
- Check `geo_direction_conflict` (opposite/contradictory cardinal edges `north_of`↔`south_of`, `east_of`↔`west_of`, `northeast_of`↔`southwest_of`, `northwest_of`↔`southeast_of` between the same pair)
- Check `geo_attribute_drift` (`region` or `coordinates` overridden away from Setting canon in a book-local overlay)
- Check `geo_orphan_location` (book-local `location` without `settingScope == "external"` that has no `parent_location`, no `region`, and no `EdgeLocation` edge)

In `pkg/setting/audit.go`:
- Define exported `FindingCode` constants matching Spec Section 5.2 (`denylist_violation`, `name_collision_exact`, `name_collision_token`, `geo_parent_conflict`, `geo_cycle`, `geo_direction_conflict`, `geo_attribute_drift`, `geo_orphan_location`, `canon_lock_violation`, `entity_type_mismatch`, `cross_setting_conflict`, `setting_unresolved`).
- `CheckOptions` (`ScanProse bool`)
- `Finding` (`Code`, `Severity`, `SettingID`, `BookID`, `EntityID`, `Location`, `Message`, `Evidence`, `SuggestedAction`)
- `CheckReport` (`Target`, `Settings`, `Books`, `Findings`, `Summary` with counts by severity)
- `CheckBook(proj *storage.Project, opts CheckOptions) (*CheckReport, error)`
- `(s *Setting) Check(opts CheckOptions) (*CheckReport, error)`

- [ ] **Step 4: Run tests to verify pass**

Run: `CGO_ENABLED=0 go test ./pkg/setting -v`
Expected: PASS

- [ ] **Step 5: Commit**

```bash
git add pkg/setting/geo.go pkg/setting/audit.go pkg/setting/audit_test.go
git commit -m "feat(setting): add deterministic compatibility linter and geography/canon-lock checker"
```

---

### Task 9: `pkg/setting` — Hybrid Setting Audit Dossier & Snapshot-Backed Remediation (`PlanFixes`, `ApplyFixes`)

**Files:**
- Create: `pkg/setting/dossier.go`
- Create: `pkg/setting/fix.go`
- Test: `pkg/setting/fix_test.go`

- [ ] **Step 1: Write failing tests for `BuildAuditDossier`, `PlanFixes`, `WriteFixComments`, and `ApplyFixes` (renaming a denylisted name across chapters/notes with automatic snapshot)**

Create `pkg/setting/fix_test.go`:

```go
package setting

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/darkliquid/novel/pkg/bible"
	"github.com/darkliquid/novel/pkg/comments"
	"github.com/darkliquid/novel/pkg/core"
	"github.com/darkliquid/novel/pkg/names"
	"github.com/darkliquid/novel/pkg/snapshot"
	"github.com/darkliquid/novel/pkg/storage"
)

func TestDossierAndPlanApplyFixesWithSnapshot(t *testing.T) {
	t.Parallel()
	tmp := t.TempDir()
	s, _ := Init(filepath.Join(tmp, "vermilion"), "Vermilion", "", nil)
	writeSettingNote(t, s.Root, core.Note{
		ID:     "loc-clocktower",
		Type:   core.NoteTypeLocation,
		Title:  "Old Clocktower",
		Fields: map[string]string{"region": "Highgate"},
		Body:   "Located at the northern crest of Highgate.",
	})
	_ = names.SaveDenylistFile(filepath.Join(s.Root, "names", "denylist.yaml"), names.DenylistFile{
		Rules: []names.DenylistRule{
			{ID: "deny-mercer", Pattern: "Mercer", Match: names.MatchToken, Reason: "Retired", Suggest: []string{"Harrow"}},
		},
	})

	b1, _ := storage.InitProject(filepath.Join(tmp, "book-1"), "Book One", "Author", core.ProseFormatNEOHTML)
	_ = s.AddBook(b1.Root)
	_ = bible.UpsertNote(b1, core.Note{ID: "char-mercer", Type: core.NoteTypeCharacter, Title: "David Mercer"})
	chID := b1.Manifest.ChapterOrder[0]
	_ = b1.WriteChapter(chID, "<p>David Mercer walked ten minutes east from the Old Clocktower.</p>")

	reopened, _ := storage.OpenProject(b1.Root)
	dossier, err := BuildAuditDossier(reopened, DossierOptions{MaxExcerpts: 10})
	if err != nil {
		t.Fatalf("BuildAuditDossier: %v", err)
	}
	if len(dossier.EntityExcerpts) == 0 {
		t.Fatalf("expected Old Clocktower excerpt in audit dossier")
	}

	report, err := CheckBook(reopened, CheckOptions{})
	if err != nil {
		t.Fatal(err)
	}
	plan := PlanFixes(report, PlanOptions{UseSuggestions: true})
	if len(plan.Renames) != 1 || plan.Renames[0].To != "David Harrow" {
		t.Fatalf("expected rename suggestion David Mercer -> David Harrow, got %+v", plan.Renames)
	}

	// Comment-only suggestion mode.
	added, err := WriteFixComments(reopened, report, "Author")
	if err != nil || added == 0 {
		t.Fatalf("WriteFixComments: added=%d err=%v", added, err)
	}
	cmts, _ := comments.List(reopened, comments.Filter{Kind: "setting_drift"})
	if len(cmts) == 0 {
		t.Fatalf("expected setting_drift comments")
	}

	// Apply mode with automatic snapshot.
	res, err := ApplyFixes(plan, ApplyOptions{Author: "Author", IsAI: false})
	if err != nil {
		t.Fatalf("ApplyFixes: %v", err)
	}
	if res.AppliedRenames != 1 {
		t.Fatalf("expected 1 applied rename, got %+v", res)
	}
	ch, _ := reopened.LoadChapter(chID)
	if !strings.Contains(ch.RawContent, "David Harrow") || strings.Contains(ch.RawContent, "David Mercer") {
		t.Fatalf("chapter not renamed cleanly: %s", ch.RawContent)
	}
	snaps, _ := snapshot.List(reopened)
	if len(snaps) == 0 {
		t.Fatalf("expected pre-setting-fix snapshot to be created")
	}
}
```

- [ ] **Step 2: Run test to verify it fails**

Run: `CGO_ENABLED=0 go test ./pkg/setting -run TestDossierAndPlanApplyFixesWithSnapshot -v`
Expected: FAIL (`BuildAuditDossier`, `PlanFixes`, `WriteFixComments`, `ApplyFixes` undefined).

- [ ] **Step 3: Implement `pkg/setting/dossier.go` and `pkg/setting/fix.go`**

In `pkg/setting/dossier.go`:
- `DossierOptions` (`SettingFilter string`, `MaxExcerpts int`)
- `EntityExcerpt` (`EntityID`, `EntityTitle`, `NoteType`, `SettingScope`, `CanonSummary`, `SpatialEdges`, `Excerpts []ProseExcerpt`)
- `AuditDossier` (`BookID`, `BookTitle`, `Settings []string`, `EntityExcerpts []EntityExcerpt`, `Markdown string`)
- `BuildAuditDossier(proj *storage.Project, opts DossierOptions) (*AuditDossier, error)`: gathers Setting-scoped `location`, `faction`, `rule`, and `object` notes, scans chapter paragraphs mentioning their title/aliases, ranks paragraphs containing spatial/travel cues (`north`, `south`, `east`, `west`, `miles`, `km`, `minutes`, `hours`, `walk`, `train`, `across`, `beside`, `border`, `rule`, `law`) first, caps at `MaxExcerpts`, and formats both structured JSON and compact Markdown.

In `pkg/setting/fix.go`:
- `RenameFix` (`BookRoot`, `EntityID`, `From`, `To`, `Reason`, `SuggestedBy`)
- `CanonSyncFix` (`BookRoot`, `SettingRoot`, `EntityID`, `Field`, `BookValue`, `SettingValue`, `Direction`)
- `FixPlan` (`Renames []RenameFix`, `CanonSyncs []CanonSyncFix`)
- `SaveFixPlan(path string, plan *FixPlan) error` and `LoadFixPlan(path string) (*FixPlan, error)`
- `PlanFixes(report *CheckReport, opts PlanOptions) *FixPlan` (when `UseSuggestions` is true, substitutes the first matching denylist suggestion token into the colliding name while preserving non-colliding words like first names; otherwise leaves `To: ""`).
- `WriteFixComments(proj *storage.Project, report *CheckReport, author string) (int, error)` (files `kind: "setting_drift"` comments via `pkg/comments.Add`).
- `ApplyFixes(plan *FixPlan, opts ApplyOptions) (*ApplyResult, error)` (validates no empty `To` values, creates `pre-setting-fix` snapshot via `snapshot.Create`, delegates renames to `edittools.Rename` with `WordBoundary: true, PreserveCase: true, NoSnapshot: true` since we already created the batch snapshot, and applies `CanonSyncFix` updates via `bible.UpsertNote`).

- [ ] **Step 4: Run tests to verify pass**

Run: `CGO_ENABLED=0 go test ./pkg/setting -v`
Expected: PASS

- [ ] **Step 5: Commit**

```bash
git add pkg/setting/dossier.go pkg/setting/fix.go pkg/setting/fix_test.go
git commit -m "feat(setting): add Setting Audit Dossier builder and snapshot-backed FixPlan/ApplyFixes"
```

---

### Task 10: CLI Commands (`novel setting`, `novel names`) & MCP Tools (`pkg/mcp/setting_names.go`)

**Files:**
- Create: `cmd/novel/commands/setting.go`
- Create: `cmd/novel/commands/names.go`
- Test: `cmd/novel/commands/setting_names_test.go`
- Create: `pkg/mcp/setting_names.go`
- Modify: `pkg/mcp/server.go`
- Test: `pkg/mcp/setting_names_test.go`

- [ ] **Step 1: Write failing CLI and MCP tests for `novel setting`, `novel names`, and MCP tools**

Create `cmd/novel/commands/setting_names_test.go` exercising `setting init`, `setting build`, `setting check`, `names list`, `names collisions`, and `names denylist add/check` via Cobra command execution.

Create `pkg/mcp/setting_names_test.go` constructing `NewServer` on a project linked to a setting and invoking `setting_info`, `setting_check`, `setting_audit_dossier`, `names_list`, `names_lookup`, `names_collisions`, `denylist_check`, and Write-Policy-gated `setting_fix` / `denylist_manage`.

- [ ] **Step 2: Run tests to verify they fail**

Run: `CGO_ENABLED=0 go test ./cmd/novel/commands ./pkg/mcp -run "TestSetting|TestNames|TestMCPSetting" -v`
Expected: FAIL (commands and MCP tools undefined).

- [ ] **Step 3: Implement `cmd/novel/commands/setting.go` and `cmd/novel/commands/names.go`**

Wire all CLI subcommands from Spec Section 7.1 onto `rootCmd`:
- `novel setting init|build|info|list|register|unregister|add|remove|promote|check|audit-dossier|fix`
- `novel names list|lookup|collisions|denylist (list|add|remove|check)|exceptions (list|add|remove)`

Support `--json` (inherited from `flagJSON`) and clean human-readable tables/summaries in text mode. Keep each Cobra handler short and delegate all domain logic to `pkg/setting` and `pkg/names`.

- [ ] **Step 4: Implement `pkg/mcp/setting_names.go` and register in `pkg/mcp/server.go`**

In `pkg/mcp/setting_names.go`, implement `func (s *Server) registerSettingAndNameTools()` registering:
- Read-only tools: `setting_info`, `setting_check`, `setting_audit_dossier`, `names_list`, `names_lookup`, `names_collisions`, `denylist_check`
- Write-Policy-gated tools (enforcing `s.checkWritePolicy`): `setting_build`, `setting_add`, `setting_promote`, `setting_fix`, `denylist_manage`

Call `s.registerSettingAndNameTools()` inside `NewServer` in `pkg/mcp/server.go`.

- [ ] **Step 5: Run CLI and MCP tests**

Run: `CGO_ENABLED=0 go test ./cmd/novel/commands ./pkg/mcp -v`
Expected: PASS

- [ ] **Step 6: Commit**

```bash
git add cmd/novel/commands/setting.go cmd/novel/commands/names.go cmd/novel/commands/setting_names_test.go pkg/mcp/setting_names.go pkg/mcp/server.go pkg/mcp/setting_names_test.go
git commit -m "feat(cli,mcp): add novel setting and novel names CLI commands and MCP tools"
```

---

### Task 11: Embedded Skills Updates (`pkg/skills/assets/`) & Full Verification (`mise run check`)

**Files:**
- Modify: `pkg/skills/assets/novel-writer/SKILL.md`
- Modify: `pkg/skills/assets/novel-architect/SKILL.md`
- Modify: `pkg/skills/assets/novel-drafter/SKILL.md`
- Modify: `pkg/skills/assets/novel-dev-editor/SKILL.md`
- Modify: `pkg/skills/assets/novel-line-editor/SKILL.md`
- Modify: `pkg/skills/assets/novel-atelier/SKILL.md`
- Modify: `pkg/skills/assets/novel-prose-hygiene/SKILL.md`
- Modify (once `feat/critique-qa-skills` is pulled into `main`): `pkg/skills/assets/novel-qa-continuity/SKILL.md`, `pkg/skills/assets/novel-critique/SKILL.md`, `pkg/skills/assets/novel-critique-perspectives/SKILL.md`, `pkg/skills/assets/novel-qa-prose/SKILL.md`
- Modify: `docs/ARCHITECTURE.md` (document Shared Settings & Name Governance)

- [ ] **Step 1: Verify local branch includes the merged critique/QA skills**

Run: `ls pkg/skills/assets/`
If `novel-qa-continuity` is not yet present on local `main`, pull `origin/main` (or rebase the feature branch onto latest `origin/main`) before editing skills so all 11 affected skills from Spec Section 7.3 are updated in one pass.

- [ ] **Step 2: Update the embedded skills per Spec Section 7.3**

For each skill listed in Spec Section 7.3:
- `novel-writer`: Add Settings & Name Governance rows to the workflow router and operating protocol (`setting_check`, `names_lookup`, `denylist_check`, multi-setting `BibleRoots()` layering).
- `novel-architect`: Add mandatory pre-naming check (`names_lookup` + `denylist_check`), document `settingScope: external`, `canonLock`, `parent_location`/`region`, spatial `location` edges (`located_in`, `adjacent_to`, `north_of`, etc.), and `setting_build`/`setting_promote`.
- `novel-drafter`: Add pre-invention check (`names_lookup` / `denylist_check`) for incidental streets/shops/minor characters and Setting canon compliance.
- `novel-qa-continuity`: Add `setting_check` and `setting_audit_dossier` as standard cross-book continuity stages when a book belongs to one or more settings.
- `novel-dev-editor`, `novel-line-editor`, `novel-atelier`, `novel-prose-hygiene`, `novel-critique`, `novel-critique-perspectives`, `novel-qa-prose`: Apply the targeted additions from Spec Section 7.3.

- [ ] **Step 3: Update `docs/ARCHITECTURE.md` with Shared Settings & Name Registry section**

Add a concise subsection documenting `setting.json`, `names/denylist.yaml`, `names/exceptions.yaml`, multi-setting `BibleRoots()` precedence, and derived `Series.EffectiveSettings()`.

- [ ] **Step 4: Run full verification suite (`mise run check`)**

Run: `mise run check`
Expected: `golangci-lint` (0 issues), `govulncheck` (pass), `go test ./...` (pass), `racedetector test ./...` with `CGO_ENABLED=0` (pass).

- [ ] **Step 5: Commit**

```bash
git add pkg/skills/assets/ docs/ARCHITECTURE.md
git commit -m "docs(skills): integrate shared settings, name registry, and denylist checks into embedded skills"
```

---

## Verification Checklist (Before Declaring Complete)

- [ ] `mise run check` passes cleanly (`golangci-lint`, `govulncheck`, unit tests, pure-Go `racedetector` with `CGO_ENABLED=0`).
- [ ] `CGO_ENABLED=0 go build ./cmd/novel` builds cleanly.
- [ ] `pkg/skills/skills_test.go` passes with all updated skills.
- [ ] All spec requirements in `docs/superpowers/specs/2026-12-09-shared-settings-and-names-design.md` are implemented and covered by tests.
