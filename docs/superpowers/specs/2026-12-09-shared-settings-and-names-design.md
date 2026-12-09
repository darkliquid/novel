# Shared Settings, Name Registry, Denylists & Compatibility Checking Design

**Date:** 2026-12-09
**Status:** Proposed (Awaiting User Review)

## Overview

`novel` already supports single-book Story Bibles and ordered multi-book **Series** (`series.json`) that share a World Bible. However, authors writing multiple unrelated novels alongside one or more series in the same fictional universe need a higher-level, unordered **Setting** layer that:

1. Groups arbitrary standalone books and series into a curated fictional setting without imposing reading order.
2. Allows books to participate in **multiple overlapping settings** (evaluating rules and canon against their union).
3. Tracks every name used across books, series, and settings—detecting both exact duplicates and distinctive-token/surname collisions (e.g., *Mercer* reused for a character, a road, and a business) while allowing intentional reuse.
4. Enforces composable **name denylists** scoped to any combination of global, setting, series, book, and entity type.
5. Builds and curates a Setting non-destructively from existing books and series, and supports attaching new books/series later.
6. Verifies **setting compatibility** (geography/spatial consistency, locked canon fields, name collisions, denylist rules, cross-setting conflicts, and off-setting exemptions) via deterministic pure-Go checks plus structured **Setting Audit Dossiers** for AI-assisted prose review.
7. Suggests and safely applies **remediations** (renames via `pkg/edittools.Rename`, entity merges, canon alignments, anchored `setting_drift` comments) with automatic pre-mutation snapshots and 2D attribution.

All new functionality remains **pure-Go (`CGO_ENABLED=0`)**, local-first, human-readable (JSON/YAML/Markdown), and Git/Dropbox-syncable.

---

## 1. Architecture & Package Boundaries

Two new library packages join `pkg/`, extending existing primitives cleanly without duplicating storage, graph, or editing logic:

| Package | Responsibility | Key Dependencies |
| :--- | :--- | :--- |
| `pkg/names` | Cross-book Name Registry, distinctive-token/surname normalization, optional prose proper-noun scanner, collision detection, exception allowlists, and multi-scope composable denylists. | `pkg/core`, `pkg/storage`, `pkg/bible` |
| `pkg/setting` | Setting lifecycle (`Init`, `Open`, `Save`, `AddBook`, `AddSeries`, `Remove`), candidate analysis (`BuildAnalysis`), selective promotion/merge (`Promote`), deterministic compatibility auditor (`Check`), Setting Audit Dossier builder (`BuildAuditDossier`), and fix planner/applier (`PlanFixes`, `ApplyFixes`). | `pkg/core`, `pkg/storage`, `pkg/bible`, `pkg/series`, `pkg/names`, `pkg/edittools`, `pkg/comments`, `pkg/snapshot`, `pkg/lock` |

### Existing Packages Extended

- **`pkg/core/types.go`:** Add `SettingManifest`, `SettingBookEntry`, `SettingSeriesEntry`, `NovelMeta.Settings []string`, `LocalConfig.Settings map[string]string` (global `@alias` shortcuts), and optional `Note` fields (`SettingScope`, `CanonLock`, runtime-only `SourceRoot`, `SourceScope`).
- **`pkg/storage/project.go` & `pkg/storage/config.go`:** Resolve `NovelMeta.Settings` (relative path, absolute path, or `@alias` from global `LocalConfig.Settings`), expose `Project.SettingRoots() []string`, and generalize `Project.BibleRoots()` to `[Setting_1, ..., Setting_N, SeriesRoot, BookRoot]`.
- **`pkg/bible/graph.go`:** Populate `Note.SourceRoot` and `Note.SourceScope` (`setting:<id>`, `series`, `book`) when loading across `proj.BibleRoots()`, and provide a non-collapsing layer loader (`LoadGraphLayers`) so auditors can inspect per-layer definitions and detect overrides/conflicts.
- **`pkg/series/series.go`:** Add `Series.EffectiveSettings() ([]string, error)` deriving the deduplicated union of settings across all member books (no direct `settings` field on `series.json`). `Series.CreateBook` inherits settings that are common to all existing books in the series.
- **`cmd/novel/commands/` & `pkg/mcp/`:** Expose CLI subcommands (`novel setting ...`, `novel names ...`) and corresponding MCP tools.
- **`pkg/skills/assets/`:** Update embedded agent skills so AI harnesses proactively query the Name Registry/Denylist before coining names and run Setting checks during continuity QA and critique workflows.

---

## 2. Setting Data Model, Storage Layout & Overlapping Resolution

### 2.1 On-Disk Layout

A Setting is a portable directory anywhere on disk:

```text
my-setting/
├── setting.json                 # Manifest: ID, title, description, tags, books[], series[], writePolicy
├── notes/                       # Curated Setting Bible (location/, faction/, rule/, character/, object/, ...)
│   ├── location/<id>.md         # Standard YAML frontmatter + Markdown
│   └── ...
├── links/
│   └── edges.jsonl              # Shared spatial & world edges (located_in, adjacent_to, north_of, etc.)
├── names/
│   ├── denylist.yaml            # Setting-scoped denylist rules
│   └── exceptions.yaml          # Intentional name-reuse / family-surname / cameo allowlist
├── assets/                      # Shared maps, location plates, crests, etc.
└── .novel/
    └── locks/                   # Cross-process flock & cooperative leases for Setting mutations
```

### 2.2 Manifest Schema (`setting.json`)

```go
type SettingBookEntry struct {
    ID    string `json:"id"`
    Title string `json:"title"`
    Path  string `json:"path"` // Relative to setting root when possible, else absolute
}

type SettingSeriesEntry struct {
    ID    string `json:"id"`
    Title string `json:"title"`
    Path  string `json:"path"` // Relative to setting root when possible, else absolute
}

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

### 2.3 Book Linkage, `@alias` Shortcuts & Series Derivation

- **`book.json` (`novel.settings`):** Ordered slice of setting references, e.g. `["../vermilion-setting", "@near-future-tech"]`.
  - Paths without a leading `@` are resolved relative to the book root (or cleaned if absolute).
  - Entries prefixed with `@` (e.g., `@vermilion`) look up `LocalConfig.Settings["vermilion"]` in `~/.config/novel/config.json` (or parent `.novel.json`). If an `@alias` is missing on a machine, `Project.ResolveSettingRoots()` returns a clear diagnostic warning rather than crashing project open.
- **No direct setting link on `series.json`:** `Series.EffectiveSettings()` computes the deduplicated union of resolved setting roots across all books registered in the series. This allows individual books in a trilogy to cross into additional settings without forcing sibling books to inherit them.
- **Adding a series to a setting (`setting add <setting> <series-dir>`):** Links the setting to every book currently in that series and records the series in `setting.json`'s `series[]` list for grouping/reporting.

### 2.4 Layered Bible Resolution & Overlapping Settings

`Project.BibleRoots()` returns deduplicated directories in precedence order:

```text
[Setting_1, Setting_2, ..., Setting_N, SeriesRoot (if linked), BookRoot]
```

- **Standard lookups (`bible.LoadGraph`, `pkg/linker`, `pkg/rag`, `pkg/studio`):** Later roots overlay earlier ones seamlessly, so all existing tools automatically inherit Setting notes, aliases, edges, and assets.
- **Overlapping Settings Union:** During compatibility and name checks, a book's effective rule set is the **union** of global rules + all linked settings (`S_1 ∪ ... ∪ S_N`) + series rules + book rules.
- **Cross-Setting Conflict Detection:** `bible.LoadGraphLayers(proj)` keeps each root's notes/edges separate so `setting check` can detect when `S_1` and `S_2` define contradictory notes, spatial edges, or denylist rules and emit `cross_setting_conflict` warnings.
- **Off-Setting Excursions:** Any book-local note (especially `location`) may set `settingScope: external` in YAML frontmatter (or `fields.setting_scope: external`) to declare that it lies outside the curated setting(s). External locations are exempt from setting map-anchoring/orphan checks while still participating in name-collision and denylist checks.

---

## 3. Name Registry, Collision Detection & Multi-Scope Denylists (`pkg/names`)

### 3.1 Name Registry

`pkg/names` builds an on-demand `Registry` across any target set (single book, series, setting, or explicit list of books/settings):

- **Primary source (always on):** Every Story Bible note's `Title`, `Aliases`, and `ContextualAliases` across all scanned roots. Each `NameEntry` records:
  - `RawName`, `Normalized` (lowercased, punctuation/diacritics stripped, possessive `'s` stripped)
  - `Tokens []string` (distinctive tokens after stripping titles/honorifics such as *Dr., Mr., Mrs., Ms., Lady, Lord, Captain, Inspector, Professor, St.* and generic place/business suffixes such as *Street, St, Road, Rd, Avenue, Ave, Lane, Way, Square, Plaza, District, Ward, Harbor, Station, Café, Diner, Bar, Tavern, Inn, Hotel, Corp, Inc, Guild, House, Tower, Bridge*)
  - `EntityID`, `NoteType`, `SourceScope`, `BookID`, `BookTitle`, `FilePath`, `FromProse bool`
- **Optional prose scanner (`ScanProse: true`):** Deterministically extracts capitalized multi-word or mid-sentence proper noun phrases from chapter plain text, filtering out:
  - Already-linked Bible entities (via `pkg/linker` gazetteer)
  - Sentence-initial common English words (embedded stopword table)
  - Standard dialogue/contraction artifacts
  Each prose hit records `ChapterID`, `SceneNum`, `ParagraphIdx`, and a short `Excerpt` so minor uncarded roads/shops/characters are visible in `names list`, `names collisions`, and `denylist check`.

### 3.2 Collision Detection & Intentional Reuse

- **`name_collision_exact` (`error`):** Two distinct `EntityID`s share the same `Normalized` name or alias (e.g., two different characters named *"Elena Vance"*, or a character and a street both named *"Mercer"*).
- **`name_collision_token` (`warning`):** Two distinct `EntityID`s share a distinctive token (length ≥ 3, not in generic stopword list) such as a surname or stem (e.g., `David Mercer` [`character`, Book 1], `Mercer Avenue` [`location`, Book 2], `Mercer's Diner` [`location`, Book 3]).
- **Intentional Reuse Exclusions:**
  1. Same `EntityID` referenced across multiple books (shared Setting/Series entity).
  2. Two entities connected by a `relationship` edge whose label indicates family/kinship (`family`, `sibling`, `parent`, `child`, `spouse`, `married`, `relative`, `named_after`).
  3. Explicit entries in `names/exceptions.yaml` (at setting, series, or book scope):
     ```yaml
     exceptions:
       - token: "mercer"
         entityIds: ["char-mayor-mercer", "loc-mercer-avenue"]
         reason: "Mercer Avenue is named after Mayor Mercer"
     ```

### 3.3 Multi-Scope Composable Denylists

Denylists are stored in YAML at four composable scopes:
- **Global:** `<os.UserConfigDir()>/novel/denylist.yaml`
- **Setting:** `<setting>/names/denylist.yaml`
- **Series:** `<series>/names/denylist.yaml`
- **Book:** `<book>/names/denylist.yaml`

Schema:
```yaml
rules:
  - id: "deny-mercer-global"
    pattern: "Mercer"
    match: token                     # token (default) | exact | regex
    caseSensitive: false             # default false
    types: []                        # empty = all NoteTypes; or [character, location, faction, ...]
    books: []                        # empty = all books; or book IDs/slugs
    series: []                       # empty = all series; or series IDs/slugs
    settings: []                     # empty = all settings; or setting IDs/slugs
    reason: "Overused across drafts; retired globally"
    suggest: ["Harrow", "Calloway"]  # optional replacement suggestions

allow:
  - ruleId: "deny-mercer-global"     # or pattern: "Mercer"
    entityIds: ["loc-mercer-memorial"]
    reason: "Canonical historical landmark kept in Book 1"
```

Evaluation unions all rules from `global ∪ setting_1..N ∪ series ∪ book`, filters by the rule's `types`/`books`/`series`/`settings` predicates, and subtracts matching `allow` entries.

---

## 4. Building & Curating Settings from Existing Books & Series

### 4.1 `setting init` & `setting build`

- **`novel setting init <dir> --title "..." [--alias <name>]`**: Creates the setting directory structure and optionally registers `@<name>` in global config.
- **`novel setting build <dir> --from <path1> [--from <path2> ...]`**:
  1. Resolves each `--from` path as either a Book (`book.json`) or a Series (`series.json`, expanding to all its member books).
  2. Initializes `<dir>` (if absent) and links all discovered books to the setting (recording both `books[]` and `series[]` in `setting.json` and appending the setting ref to each book's `novel.settings`).
  3. Runs a **non-destructive Candidate & Conflict Analysis** (`BuildReport`) classifying all notes across member books into four buckets:
     - **`shared_candidates`:** Notes appearing in 2+ books (matched by ID, normalized title, or alias), including a field/body divergence summary when books disagree.
     - **`world_candidates`:** Single-book notes of world-building types (`location`, `faction`, `rule`, `object`) not marked `settingScope: external`.
     - **`book_local`:** Single-book `character`, `plot`, `secret`, `theme`, `idea`, `question` notes (kept local by default).
     - **`conflicts`:** Pre-existing name collisions, denylist hits, and geography contradictions across the input books.
  4. Optionally writes a reviewable `candidates.yaml` plan (`--out-plan`) for selective promotion.

### 4.2 Selective Promotion & Deduplication (`setting promote`)

`novel setting promote <setting>` accepts `--plan <candidates.yaml>`, `--note <book>:<noteId>`, or `--shared-only`, and supports `--dry-run`:

1. Acquires locks on the setting and each touched book; creates a `pre-setting-promote` snapshot on every touched book.
2. Copies selected notes (plus referenced entity assets and world/spatial edges) into `<setting>/notes/<type>/<id>.md` and `<setting>/links/edges.jsonl`.
3. When merging duplicate entities from multiple books (e.g., `book-a:loc-old-docks` + `book-b:loc-the-docks` → `setting:loc-docks`):
   - Unions aliases and merges non-conflicting fields (using the chosen primary book's text or explicit merged text from the plan).
   - Rewrites entity ID references in affected books' `links/edges.jsonl`, `scenes/*.json` (`locationId`, `castIds`), and inline `<span data-entity="...">` spans.
   - Removes redundant book-local copies (unless `--keep-overlays` is specified).

### 4.3 Adding & Removing Books/Series Later

- **`novel setting add <setting> <book-or-series-path>`**: Links the book (or all books in the series) into the setting and immediately outputs a non-destructive **Preflight Compatibility Report** (new collisions, denylist hits, geo conflicts, and shared-entity merge candidates).
- **`novel setting remove <setting> <book-or-series-path> [--copy-referenced]`**: Detaches the setting link cleanly, optionally copying any Setting notes referenced by the book into the book's local `notes/` so the book stays self-contained.

---

## 5. Setting Compatibility Linter, Geography Checks & Audit Dossiers

### 5.1 Structured Geography & Canon Frontmatter Conventions

Notes remain 100% backward-compatible standard Markdown + YAML frontmatter. Setting-aware notes optionally use:

- **Frontmatter fields on `Note`:**
  - `settingScope: setting | external` (default `setting` for Setting notes; optional `external` on book-local notes for off-setting places).
  - `canonLock: [field1, field2, ...]` (list of frontmatter/field keys that book-local overlays must not contradict, e.g., `["region", "parent_location", "founded"]`).
- **Standardized `Fields` keys on `location` notes (optional):**
  - `parent_location` (entity ID or title of enclosing location/district/city)
  - `region` (broad geographical region)
  - `coordinates` (optional `x,y` or grid/lat-lon string)
- **Typed spatial edges in `links/edges.jsonl`** (using existing `category: "location"`):
  - Labels: `located_in`, `adjacent_to`, `north_of`, `south_of`, `east_of`, `west_of`, `northeast_of`, `northwest_of`, `southeast_of`, `southwest_of`, `distance` (with optional `history`/`stakes` or `label` value such as `"distance: 15km"`).

### 5.2 Deterministic Compatibility Checks (`setting check`)

`pkg/setting/audit.go` evaluates a Setting (all member books) or a single Book (against the union of all its settings + global rules) and emits structured `Finding` items (`Code`, `Severity`, `SettingID`, `BookID`, `EntityID`, `Location`, `Message`, `Evidence`, `SuggestedAction`):

| Check Code | Severity | What It Detects |
| :--- | :--- | :--- |
| `denylist_violation` | `error` | Note title, alias, or (with `--scan-prose`) prose matches an active denylist rule. |
| `name_collision_exact` | `error` | Two distinct `EntityID`s share an exact normalized name/alias across the setting's books. |
| `name_collision_token` | `warning` | Two distinct `EntityID`s share a distinctive token/surname without a family edge or exception. |
| `geo_parent_conflict` | `error` | Same location has conflicting `parent_location` / `located_in` parents across books or settings. |
| `geo_cycle` | `error` | Spatial containment cycle (`A located_in B located_in A`). |
| `geo_direction_conflict` | `error` | Contradictory directional edges (e.g., `A north_of B` and `B north_of A`, or `A north_of B` and `A south_of B`). |
| `geo_attribute_drift` | `warning` | Book-local overlay modifies a location's `region` or `coordinates` away from Setting canon. |
| `geo_orphan_location` | `info` | Book-local `location` not marked `settingScope: external` has no `parent_location`, `region`, or spatial edge tying it to the setting. |
| `canon_lock_violation` | `error` | Book-local overlay alters a field listed in a Setting note's `canonLock`. |
| `entity_type_mismatch` | `error` | Book-local or second-setting note reuses an `EntityID` with a different `NoteType`. |
| `cross_setting_conflict` | `warning` | Two overlapping settings linked by the same book define conflicting canon notes, spatial edges, or denylist/allow rules. |

### 5.3 Hybrid Setting Audit Dossiers (`setting audit-dossier`)

Following `pkg/lint/forensic`'s qualitative dossier architecture, `BuildAuditDossier` generates a compact, token-budgeted JSON/Markdown packet for a book (or pair of books in a setting):
- Lists all canonical Setting locations (with their spatial graph), factions, and world rules referenced by the book.
- Extracts prose paragraphs mentioning those entities—prioritizing paragraphs containing spatial, directional, travel-time, weather, or rule-related cues—alongside the canonical Setting card summaries.
- Designed to be consumed by an AI agent via MCP (`setting_audit_dossier`) or human editor to catch subtle prose-level geographic/lore contradictions and file anchored `setting_drift` comments via `pkg/comments`.

---

## 6. Remediation: Suggesting & Applying Fixes (`setting fix`)

`pkg/setting/fix.go` operates in two stages, strictly honoring `novel`'s Write Policy (`ask`, `comment-only`, `autonomous`) and never inventing creative replacement names autonomously:

### 6.1 Plan / Suggest Mode (`--dry-run` or `--suggest-comments`)

Consumes the findings from `setting check` and builds a reviewable `FixPlan` YAML/JSON:
- **`rename` actions (for `denylist_violation`, `name_collision_*`):** Generates an `edittools.RenameSpec` scoped to the target book(s), pre-populated with hit counts across `chapters`, `notes`, `sheets`, and `manifest`. If the triggering denylist rule has `suggest: [...]`, the first non-colliding suggestion is pre-filled as a candidate; otherwise `to` is left as `""` / `<REPLACE_ME>` for the author or MCP agent to supply.
- **`merge_entity` actions (for unpromoted duplicate cards):** Generates a `setting promote` merge entry unifying duplicate IDs.
- **`sync_canon` actions (for `canon_lock_violation` / `geo_attribute_drift`):** Proposes restoring the book-local note's locked fields to Setting canon (or promoting the book's value up to Setting canon if marked `direction: promote`).
- **`--suggest-comments`:** Files anchored editorial comments (`kind: "setting_drift"`) on the affected notes/scenes via `pkg/comments` so issues appear in `novel edit-tools triage` and Studio.

### 6.2 Apply Mode (`--apply --plan <fixplan.yaml>`)

1. Validates that all `rename` actions have non-empty, non-denylisted, non-colliding target names.
2. Creates a `pre-setting-fix` snapshot on every touched book before mutating anything.
3. Delegates prose/note/sheet/manifest replacements to `pkg/edittools.Rename` (preserving HTML tags, word boundaries, case preservation, and 2D attribution).
4. Executes note merges and canon alignments atomically under Setting + Book locks.
5. Re-runs `setting check` and returns a before/after summary report.

---

## 7. CLI, MCP & Embedded Skills Surface

### 7.1 CLI Commands

- **`novel setting`**
  - `init <dir> --title "..." [--description "..."] [--alias <name>]`
  - `build <dir> --from <book-or-series> [--from ...] [--title "..."] [--out-plan <path>]`
  - `info [setting-or-book-dir]`
  - `list` (lists registered `@alias` settings from config)
  - `register <alias> <dir>` / `unregister <alias>`
  - `add <setting> <book-or-series>`
  - `remove <setting> <book-or-series> [--copy-referenced]`
  - `promote <setting> (--plan <path> | --note <book>:<id> | --shared-only) [--keep-overlays] [--dry-run]`
  - `check [setting-or-book-dir] [--scan-prose] [--format text|json]`
  - `audit-dossier [book-dir] [--setting <setting>] [--max-excerpts <n>] [--format md|json]`
  - `fix [setting-or-book-dir] (--dry-run [--out-plan <path>] | --suggest-comments | --apply --plan <path>)`
- **`novel names`**
  - `list [book-or-setting-dir] [--type <noteType>] [--scan-prose] [--format text|json|csv]`
  - `lookup <query> [book-or-setting-dir] [--scan-prose]`
  - `collisions [book-or-setting-dir] [--scan-prose]`
  - `denylist list|add|remove|check [--scope global|setting|series|book] [--type ...] [--pattern ...] [--match token|exact|regex] [--reason ...] [--suggest ...]`
  - `exceptions list|add|remove [--scope setting|series|book] [--token ...] [--entities ...]`

### 7.2 MCP Tools

- `setting_info` — Inspect a book's linked settings or a setting's members, canon summary, and health.
- `setting_build` — Initialize a setting from books/series and return the Candidate & Conflict Analysis.
- `setting_add` — Link a book or series into a setting and return the preflight compatibility report.
- `setting_promote` — Promote/merge selected notes into a setting (supports `dry_run: true`, Write Policy gated).
- `setting_check` — Run deterministic compatibility, geography, name-collision, and denylist checks.
- `setting_audit_dossier` — Build a token-budgeted prose-vs-setting dossier for semantic geography/lore review.
- `setting_fix` — Generate a `FixPlan`, file `setting_drift` comments, or apply an approved `FixPlan` (Write Policy gated).
- `names_list`, `names_lookup`, `names_collisions` — Query the cross-book Name Registry and collision report.
- `denylist_manage`, `denylist_check` — Inspect, add/remove, and evaluate multi-scope denylist rules.

### 7.3 Embedded Skills Updates (`pkg/skills/assets/`)

Reviewing all 14 embedded skills (including the newly merged critique & QA skills from `feat/critique-qa-skills`):

| Skill | Update Scope | Specific Changes |
| :--- | :--- | :--- |
| `novel-writer` | **Update** | Add Settings & Name Governance to the workflow router, explain multi-setting `BibleRoots()` layering, and note `setting_check` / `names_lookup` / `denylist_check` in the operating protocol. |
| `novel-architect` | **Update** | Require checking `names_lookup` + `denylist_check` before coining new character/location/faction names; document `settingScope: external`, `canonLock`, `parent_location`/`region`, spatial edges (`located_in`, `adjacent_to`, `north_of`, etc.), and `setting_build` / `setting_promote` workflows. |
| `novel-drafter` | **Update** | Remind drafters to check `names_lookup` / `denylist_check` before inventing incidental street, shop, or minor-character names in prose, and honor Setting canon cards surfaced in drafting context. |
| `novel-qa-continuity` | **Major Update** | Integrate `setting_check` (deterministic geo/canon/name/denylist checks across all linked settings) and `setting_audit_dossier` (semantic prose-vs-setting geography & lore audit) as standard continuity QA stages whenever a book belongs to one or more settings. |
| `novel-dev-editor` | **Update** | Include `setting_check` and `setting_audit_dossier` in cross-book/setting continuity reviews. |
| `novel-line-editor` | **Minor Update** | Mention `names_collisions --scan-prose` and `denylist_check --scan-prose` as optional line-pass checks for incidental proper nouns. |
| `novel-atelier` | **Update** | Document `setting_build` / `setting_add` after importing manuscripts into a shared setting, and `setting_fix` for triaging `setting_drift` comments. |
| `novel-prose-hygiene` | **Minor Update** | Cross-reference Setting `canonLock` and denylists alongside continuity-lock defaults. |
| `novel-critique` | **Minor Update** | Include `setting_check` summary in Developmental and Comprehensive critique modes when the book belongs to one or more settings. |
| `novel-critique-perspectives` | **Minor Update** | Domain Expert lens pulls Setting canon rules and `setting_audit_dossier` to verify shared-world geographic/internal consistency. |
| `novel-qa-prose` | **Minor Update** | Note optional `denylist_check --scan-prose` integration for banning overused AI-favorite names (e.g., *Vance*, *Mercer*, *Kael*) alongside AI-ism tiers. |
| `novel-qa-experience`, `novel-critique-hooks`, `novel-voice-study` | **No Change** | Orthogonal to shared settings (focused on reader experience curve, chapter hooks, and author stylometrics). |

---

## 8. Error Handling, Concurrency & Testing Strategy

- **Error Handling & Resilience:**
  - Missing `@alias` or unreachable setting path logs a structured warning and degrades gracefully when opening a standalone book (`novel scene read` still works), while `setting check` reports it as an `error`.
  - All mutating commands (`setting promote`, `setting fix --apply`) acquire cross-process `flock` locks via `pkg/lock` and create automatic snapshots via `pkg/snapshot` before writing.
  - All YAML/JSON writes use `storage.WriteFileAtomic`.
- **Testing:**
  - `pkg/names`: Unit tests for title/suffix stripping, distinctive-token collision detection (`David Mercer` / `Mercer Avenue` / `Mercer's Diner`), family-edge & `exceptions.yaml` suppression, prose proper-noun scanner, and multi-scope denylist composition (`global ∪ setting ∪ series ∪ book` + `types`/`books`/`series`/`settings` filters + `allow` overrides).
  - `pkg/setting`: Unit tests for multi-setting `BibleRoots()` ordering, `@alias` resolution, `Series.EffectiveSettings()` derivation, `setting build` candidate bucketing, `setting promote` merge + reference rewriting, every deterministic check code (`geo_parent_conflict`, `geo_cycle`, `geo_direction_conflict`, `geo_orphan_location` with `settingScope: external` exemption, `canon_lock_violation`, `cross_setting_conflict`), `BuildAuditDossier`, and `PlanFixes`/`ApplyFixes` with snapshot verification.
  - `pkg/skills/skills_test.go`: Verify updated embedded skills compile and validate cleanly.
  - Full verification gate: `mise run check` (`golangci-lint`, `govulncheck`, unit tests, pure-Go `racedetector test ./...` with `CGO_ENABLED=0`).
