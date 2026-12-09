package names

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/darkliquid/novel/pkg/bible"
	"github.com/darkliquid/novel/pkg/core"
	"github.com/darkliquid/novel/pkg/storage"
)

func TestDenylistMultiScopeAndTypeFiltering(t *testing.T) {
	cfgHome := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", cfgHome)

	ws := t.TempDir()
	settingDir := filepath.Join(ws, "settings", "noir-city")
	if err := os.MkdirAll(settingDir, 0o750); err != nil {
		t.Fatalf("MkdirAll settingDir: %v", err)
	}
	if err := os.WriteFile(
		filepath.Join(settingDir, "setting.json"),
		[]byte(`{"id":"noir-city","title":"Noir City"}`),
		0o640,
	); err != nil {
		t.Fatalf("write setting.json: %v", err)
	}

	bookDir := filepath.Join(ws, "book-one")
	proj, err := storage.InitProject(bookDir, "Book One", "Author", core.ProseFormatNEOHTML)
	if err != nil {
		t.Fatalf("InitProject: %v", err)
	}
	proj.Manifest.Novel.Settings = []string{settingDir}
	if err := proj.SaveManifest(); err != nil {
		t.Fatalf("SaveManifest: %v", err)
	}

	// Global denylist: ban token "Mercer" (default match=token) and regex "^Kaelen\\b".
	globalPath := storage.GlobalDenylistPath()
	if globalPath == "" {
		t.Fatal("GlobalDenylistPath() returned empty path")
	}
	if err := SaveDenylistFile(globalPath, DenylistFile{
		Rules: []DenylistRule{
			{
				ID:      "global-mercer",
				Pattern: "Mercer",
				Reason:  "Overused surname",
				Suggest: []string{"Halstead", "Kovacs"},
			},
			{
				ID:      "global-kaelen",
				Pattern: `^Kaelen\b`,
				Match:   MatchRegex,
				Reason:  "AI cliché given name",
			},
		},
	}); err != nil {
		t.Fatalf("SaveDenylistFile global: %v", err)
	}

	// Setting denylist: ban token "Vance" for characters only.
	if err := SaveDenylistFile(DenylistPath(settingDir), DenylistFile{
		Rules: []DenylistRule{
			{
				ID:      "setting-vance",
				Pattern: "Vance",
				Match:   MatchToken,
				Types:   []core.NoteType{core.NoteTypeCharacter},
				Reason:  "Reserved for historical street names",
			},
		},
	}); err != nil {
		t.Fatalf("SaveDenylistFile setting: %v", err)
	}

	// Book denylist: allow loc-mercer-memorial despite global-mercer rule.
	if err := SaveDenylistFile(DenylistPath(bookDir), DenylistFile{
		Allow: []AllowEntry{
			{
				RuleID:    "global-mercer",
				EntityIDs: []string{"loc-mercer-memorial"},
				Reason:    "Historical landmark in Book One",
			},
		},
	}); err != nil {
		t.Fatalf("SaveDenylistFile book: %v", err)
	}

	// Populate Story Bible notes.
	graph, err := bible.LoadGraph(proj)
	if err != nil {
		t.Fatalf("LoadGraph: %v", err)
	}
	notes := []core.Note{
		{ID: "char-david-mercer", Type: core.NoteTypeCharacter, Title: "David Mercer"},
		{ID: "loc-mercer-memorial", Type: core.NoteTypeLocation, Title: "Mercer Memorial"},
		{ID: "char-elena-vance", Type: core.NoteTypeCharacter, Title: "Elena Vance"},
		{ID: "loc-vance-street", Type: core.NoteTypeLocation, Title: "Vance Street"},
		{ID: "char-kaelen-thorne", Type: core.NoteTypeCharacter, Title: "Kaelen Thorne"},
	}
	for _, n := range notes {
		if _, err := bible.UpsertNote(proj, graph, n); err != nil {
			t.Fatalf("UpsertNote %s: %v", n.ID, err)
		}
	}

	reg, err := BuildRegistry([]*storage.Project{proj}, RegistryOptions{})
	if err != nil {
		t.Fatalf("BuildRegistry: %v", err)
	}

	sources := SourcesForProject(proj)
	wantScopes := []string{"global", "setting:noir-city", "book:" + proj.Manifest.ID}
	gotScopes := make([]string, 0, len(sources))
	for _, s := range sources {
		gotScopes = append(gotScopes, s.Scope)
	}
	if !slices.Equal(gotScopes, wantScopes) {
		t.Fatalf("SourcesForProject scopes = %v, want %v", gotScopes, wantScopes)
	}

	dl, err := LoadLayeredDenylist(sources)
	if err != nil {
		t.Fatalf("LoadLayeredDenylist: %v", err)
	}

	hits, err := EvaluateDenylist(dl, reg.Entries, EvalContext{
		BookID:     proj.Manifest.ID,
		SettingIDs: []string{"noir-city"},
	})
	if err != nil {
		t.Fatalf("EvaluateDenylist: %v", err)
	}

	gotFlagged := make([]string, 0, len(hits))
	hitByEntity := make(map[string]DenylistHit, len(hits))
	for _, h := range hits {
		gotFlagged = append(gotFlagged, h.Entry.EntityID)
		hitByEntity[h.Entry.EntityID] = h
	}

	wantFlagged := []string{"char-david-mercer", "char-elena-vance", "char-kaelen-thorne"}
	if !slices.Equal(gotFlagged, wantFlagged) {
		t.Fatalf("flagged entities = %v, want %v (hits=%+v)", gotFlagged, wantFlagged, hits)
	}

	if got := hitByEntity["char-david-mercer"].Rule.SourceScope; got != "global" {
		t.Fatalf("expected global scope for char-david-mercer, got %q", got)
	}
	if got := hitByEntity["char-david-mercer"].Rule.Match; got != MatchToken {
		t.Fatalf("expected default MatchToken, got %q", got)
	}
	if got := hitByEntity["char-elena-vance"].Rule.SourceScope; got != "setting:noir-city" {
		t.Fatalf("expected setting:noir-city scope for char-elena-vance, got %q", got)
	}
	if got := hitByEntity["char-kaelen-thorne"].Rule.Match; got != MatchRegex {
		t.Fatalf("expected MatchRegex for char-kaelen-thorne, got %q", got)
	}
}

func TestDenylistScopeFiltersBookSeriesSetting(t *testing.T) {
	t.Parallel()

	dl := &LayeredDenylist{
		Rules: []DenylistRule{
			{
				ID:      "book-only",
				Pattern: "Voss",
				Match:   MatchToken,
				Books:   []string{"book-alpha"},
			},
			{
				ID:      "series-only",
				Pattern: "Ashford",
				Match:   MatchToken,
				Series:  []string{"starfall-trilogy"},
			},
			{
				ID:       "setting-only",
				Pattern:  "Cinder Gate",
				Match:    MatchExact,
				Settings: []string{"amber-reach"},
			},
			{
				ID:            "case-sensitive-exact",
				Pattern:       "NOVA",
				Match:         MatchExact,
				CaseSensitive: true,
			},
		},
	}

	entries := []NameEntry{
		{
			RawName:    "Marcus Voss",
			Normalized: NormalizeName("Marcus Voss"),
			Tokens:     ExtractDistinctiveTokens("Marcus Voss"),
			EntityID:   "char-voss",
			NoteType:   core.NoteTypeCharacter,
			BookID:     "book-alpha",
		},
		{
			RawName:    "Clara Ashford",
			Normalized: NormalizeName("Clara Ashford"),
			Tokens:     ExtractDistinctiveTokens("Clara Ashford"),
			EntityID:   "char-ashford",
			NoteType:   core.NoteTypeCharacter,
			BookID:     "book-beta",
		},
		{
			RawName:    "Cinder Gate",
			Normalized: NormalizeName("Cinder Gate"),
			Tokens:     ExtractDistinctiveTokens("Cinder Gate"),
			EntityID:   "loc-cinder-gate",
			NoteType:   core.NoteTypeLocation,
		},
		{
			RawName:    "Nova",
			Normalized: NormalizeName("Nova"),
			Tokens:     ExtractDistinctiveTokens("Nova"),
			EntityID:   "org-nova-lower",
			NoteType:   core.NoteTypeFaction,
		},
		{
			RawName:    "NOVA",
			Normalized: NormalizeName("NOVA"),
			Tokens:     ExtractDistinctiveTokens("NOVA"),
			EntityID:   "org-nova-upper",
			NoteType:   core.NoteTypeFaction,
		},
	}

	// Context matching book-alpha, starfall-trilogy, amber-reach (case-insensitive check).
	hits, err := EvaluateDenylist(dl, entries, EvalContext{
		BookID:     "BOOK-ALPHA",
		SeriesID:   "Starfall-Trilogy",
		SettingIDs: []string{"AMBER-REACH"},
	})
	if err != nil {
		t.Fatalf("EvaluateDenylist matching ctx: %v", err)
	}

	gotRuleIDs := make([]string, 0, len(hits))
	for _, h := range hits {
		gotRuleIDs = append(gotRuleIDs, h.Rule.ID+":"+h.Entry.EntityID)
	}
	wantRuleIDs := []string{
		"setting-only:loc-cinder-gate",
		"series-only:char-ashford",
		"book-only:char-voss",
		"case-sensitive-exact:org-nova-upper",
	}
	if !slices.Equal(gotRuleIDs, wantRuleIDs) {
		t.Fatalf("matching ctx hits = %v, want %v", gotRuleIDs, wantRuleIDs)
	}

	// Context with non-matching series and settings: series-only and setting-only must not fire,
	// book-only still fires because entry.BookID == "book-alpha", and case-sensitive-exact fires on NOVA.
	hitsOther, err := EvaluateDenylist(dl, entries, EvalContext{
		BookID:     "book-gamma",
		SeriesID:   "other-series",
		SettingIDs: []string{"other-setting"},
	})
	if err != nil {
		t.Fatalf("EvaluateDenylist other ctx: %v", err)
	}
	gotOther := make([]string, 0, len(hitsOther))
	for _, h := range hitsOther {
		gotOther = append(gotOther, h.Rule.ID+":"+h.Entry.EntityID)
	}
	wantOther := []string{
		"book-only:char-voss",
		"case-sensitive-exact:org-nova-upper",
	}
	if !slices.Equal(gotOther, wantOther) {
		t.Fatalf("other ctx hits = %v, want %v", gotOther, wantOther)
	}
}
