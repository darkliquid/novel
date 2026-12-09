package setting_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/darkliquid/novel/pkg/bible"
	"github.com/darkliquid/novel/pkg/core"
	"github.com/darkliquid/novel/pkg/names"
	"github.com/darkliquid/novel/pkg/setting"
	"github.com/darkliquid/novel/pkg/storage"
)

func writeSettingNote(t *testing.T, settingRoot string, note core.Note) {
	t.Helper()
	raw, err := storage.RenderNoteMarkdown(note)
	if err != nil {
		t.Fatalf("RenderNoteMarkdown(%s): %v", note.ID, err)
	}
	target := filepath.Join(settingRoot, "notes", string(note.Type), note.ID+".md")
	if err := os.MkdirAll(filepath.Dir(target), 0o750); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	if err := storage.WriteFileAtomic(target, raw, 0o640); err != nil {
		t.Fatalf("WriteFileAtomic(%s): %v", target, err)
	}
}

func writeBookNote(t *testing.T, proj *storage.Project, note core.Note) {
	t.Helper()
	raw, err := storage.RenderNoteMarkdown(note)
	if err != nil {
		t.Fatalf("RenderNoteMarkdown(%s): %v", note.ID, err)
	}
	target := filepath.Join(proj.Root, "notes", string(note.Type), note.ID+".md")
	if err := os.MkdirAll(filepath.Dir(target), 0o750); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	if err := storage.WriteFileAtomic(target, raw, 0o640); err != nil {
		t.Fatalf("WriteFileAtomic(%s): %v", target, err)
	}
}

func findFindingsByCode(findings []setting.Finding, code string) []setting.Finding {
	var out []setting.Finding
	for _, f := range findings {
		if f.Code == code {
			out = append(out, f)
		}
	}
	return out
}

func TestCheckSettingGeoCanonLockExternalAndCrossSetting(t *testing.T) {
	t.Parallel()
	root := t.TempDir()

	s1, err := setting.Init(filepath.Join(root, "settings", "shattered-sea"), "The Shattered Sea", "", nil)
	if err != nil {
		t.Fatalf("Init s1: %v", err)
	}
	s2, err := setting.Init(filepath.Join(root, "settings", "clockwork-empire"), "Clockwork Empire", "", nil)
	if err != nil {
		t.Fatalf("Init s2: %v", err)
	}

	book1, err := storage.InitProject(
		filepath.Join(root, "books", "book1"),
		"Salt and Iron",
		"Ada",
		core.ProseFormatNEOHTML,
	)
	if err != nil {
		t.Fatalf("InitProject book1: %v", err)
	}
	book2, err := storage.InitProject(
		filepath.Join(root, "books", "book2"),
		"Storm Ledger",
		"Ada",
		core.ProseFormatNEOHTML,
	)
	if err != nil {
		t.Fatalf("InitProject book2: %v", err)
	}

	if err := s1.AddBook(book1.Root); err != nil {
		t.Fatalf("s1.AddBook(book1): %v", err)
	}
	if err := s1.AddBook(book2.Root); err != nil {
		t.Fatalf("s1.AddBook(book2): %v", err)
	}
	if err := s2.AddBook(book1.Root); err != nil {
		t.Fatalf("s2.AddBook(book1): %v", err)
	}

	// Setting 1 defines a canon-locked location and a shared citadel.
	writeSettingNote(t, s1.Root, core.Note{
		ID:        "loc-highport",
		Type:      core.NoteTypeLocation,
		Title:     "Highport",
		CanonLock: []string{"region", "title"},
		Fields: map[string]string{
			"region":      "Northern Reach",
			"coordinates": "54N, 12W",
		},
	})
	writeSettingNote(t, s1.Root, core.Note{
		ID:    "loc-border-keep",
		Type:  core.NoteTypeLocation,
		Title: "Border Keep",
		Fields: map[string]string{
			"region": "Eastern March",
		},
	})
	writeSettingNote(t, s1.Root, core.Note{
		ID:    "loc-sunspire",
		Type:  core.NoteTypeLocation,
		Title: "Sunspire",
	})

	// Setting 2 defines the same entity ID with a conflicting region -> CodeCrossSettingConflict.
	writeSettingNote(t, s2.Root, core.Note{
		ID:    "loc-border-keep",
		Type:  core.NoteTypeLocation,
		Title: "Border Keep",
		Fields: map[string]string{
			"region": "Western Wastes",
		},
	})

	// Setting 1 denylist bans "Vex".
	if err := names.SaveDenylistFile(names.DenylistPath(s1.Root), names.DenylistFile{
		Rules: []names.DenylistRule{
			{
				ID:      "ban-vex",
				Pattern: "Vex",
				Match:   names.MatchToken,
				Reason:  "Overused name",
				Suggest: []string{"Tarin"},
			},
		},
	}); err != nil {
		t.Fatalf("SaveDenylistFile: %v", err)
	}

	// Re-open books so their manifest includes linked settings.
	book1, err = storage.OpenProject(book1.Root)
	if err != nil {
		t.Fatalf("OpenProject book1: %v", err)
	}
	book2, err = storage.OpenProject(book2.Root)
	if err != nil {
		t.Fatalf("OpenProject book2: %v", err)
	}

	// Book 1 violates canonLock on "region" and "title", drifts unlocked "coordinates",
	// has an external-scoped unanchored location (should NOT trigger orphan),
	// and has a character violating the denylist.
	writeBookNote(t, book1, core.Note{
		ID:    "loc-highport",
		Type:  core.NoteTypeLocation,
		Title: "Lowport",
		Fields: map[string]string{
			"region":      "Southern Shallows",
			"coordinates": "10S, 4E",
		},
	})
	writeBookNote(t, book1, core.Note{
		ID:           "loc-distant-earth",
		Type:         core.NoteTypeLocation,
		Title:        "London",
		SettingScope: "external",
	})
	writeBookNote(t, book1, core.Note{
		ID:    "loc-old-world",
		Type:  core.NoteTypeLocation,
		Title: "Paris",
		Fields: map[string]string{
			"setting_scope": "external",
		},
	})
	writeBookNote(t, book1, core.Note{
		ID:    "char-vex",
		Type:  core.NoteTypeCharacter,
		Title: "Captain Vex",
	})

	// Book 1 says Highport is north_of Sunspire; Book 2 says Sunspire is north_of Highport (conflict!).
	// Book 1 says Border Keep is east_of Sunspire; Book 2 says Sunspire is west_of Border Keep (consistent!).
	g1, err := bible.LoadGraph(book1)
	if err != nil {
		t.Fatalf("LoadGraph book1: %v", err)
	}
	if _, err := bible.AddOrUpdateEdge(book1, g1, core.Edge{
		From:     "loc-highport",
		To:       "loc-sunspire",
		Category: core.EdgeLocation,
		Label:    "north_of",
	}); err != nil {
		t.Fatalf("AddOrUpdateEdge book1 dir1: %v", err)
	}
	if _, err := bible.AddOrUpdateEdge(book1, g1, core.Edge{
		From:     "loc-border-keep",
		To:       "loc-sunspire",
		Category: core.EdgeLocation,
		Label:    "east_of",
	}); err != nil {
		t.Fatalf("AddOrUpdateEdge book1 dir2: %v", err)
	}

	g2, err := bible.LoadGraph(book2)
	if err != nil {
		t.Fatalf("LoadGraph book2: %v", err)
	}
	if _, err := bible.AddOrUpdateEdge(book2, g2, core.Edge{
		From:     "loc-sunspire",
		To:       "loc-highport",
		Category: core.EdgeLocation,
		Label:    "north_of",
	}); err != nil {
		t.Fatalf("AddOrUpdateEdge book2 dir1: %v", err)
	}
	if _, err := bible.AddOrUpdateEdge(book2, g2, core.Edge{
		From:     "loc-sunspire",
		To:       "loc-border-keep",
		Category: core.EdgeLocation,
		Label:    "west_of",
	}); err != nil {
		t.Fatalf("AddOrUpdateEdge book2 dir2: %v", err)
	}

	// Add an unresolved setting alias on book2 to verify CodeSettingUnresolved.
	book2.Manifest.Novel.Settings = append(book2.Manifest.Novel.Settings, "@missing-world")
	if err := book2.SaveManifest(); err != nil {
		t.Fatalf("book2.SaveManifest: %v", err)
	}

	report, err := s1.Check(setting.CheckOptions{})
	if err != nil {
		t.Fatalf("s1.Check: %v", err)
	}

	// Verify CanonLock violations (both region and title).
	canonViolations := findFindingsByCode(report.Findings, setting.CodeCanonLockViolation)
	if len(canonViolations) != 2 {
		t.Fatalf("expected 2 canon_lock_violation findings, got %d: %+v", len(canonViolations), canonViolations)
	}
	var lockedFields []string
	for _, f := range canonViolations {
		if f.Severity != setting.SeverityError {
			t.Errorf("expected error severity for canon_lock_violation, got %q", f.Severity)
		}
		lockedFields = append(lockedFields, f.Evidence["field"])
	}
	slices.Sort(lockedFields)
	if !slices.Equal(lockedFields, []string{"region", "title"}) {
		t.Errorf("expected locked fields [region title], got %v", lockedFields)
	}

	// Verify CrossSettingConflict.
	crossFindings := findFindingsByCode(report.Findings, setting.CodeCrossSettingConflict)
	if len(crossFindings) != 1 {
		t.Fatalf("expected 1 cross_setting_conflict finding, got %d: %+v", len(crossFindings), crossFindings)
	}
	if crossFindings[0].Severity != setting.SeverityWarning || crossFindings[0].EntityID != "loc-border-keep" {
		t.Errorf("unexpected cross_setting_conflict: %+v", crossFindings[0])
	}

	// Verify external-scoped locations are exempt from CodeGeoOrphanLocation.
	orphanFindings := findFindingsByCode(report.Findings, setting.CodeGeoOrphanLocation)
	if len(orphanFindings) != 0 {
		t.Errorf("expected 0 geo_orphan_location findings for external locations, got %+v", orphanFindings)
	}

	// Verify GeoDirectionConflict only triggers on (loc-highport, loc-sunspire), not the consistent east/west pair.
	dirFindings := findFindingsByCode(report.Findings, setting.CodeGeoDirectionConflict)
	if len(dirFindings) != 1 {
		t.Fatalf("expected 1 geo_direction_conflict finding, got %d: %+v", len(dirFindings), dirFindings)
	}
	if dirFindings[0].Severity != setting.SeverityError {
		t.Errorf("expected error severity for geo_direction_conflict, got %q", dirFindings[0].Severity)
	}

	// Verify GeoAttributeDrift on unlocked coordinates.
	driftFindings := findFindingsByCode(report.Findings, setting.CodeGeoAttributeDrift)
	if len(driftFindings) != 1 || driftFindings[0].Evidence["field"] != "coordinates" {
		t.Errorf("expected 1 geo_attribute_drift on coordinates, got %+v", driftFindings)
	}

	// Verify DenylistViolation evidence fields for PlanFixes compatibility.
	denyFindings := findFindingsByCode(report.Findings, setting.CodeDenylistViolation)
	if len(denyFindings) != 1 {
		t.Fatalf("expected 1 denylist_violation finding, got %d: %+v", len(denyFindings), denyFindings)
	}
	if denyFindings[0].Evidence["rawName"] != "Captain Vex" ||
		denyFindings[0].Evidence["ruleId"] != "ban-vex" ||
		denyFindings[0].Evidence["suggest"] != "Tarin" {
		t.Errorf("unexpected denylist evidence: %+v", denyFindings[0].Evidence)
	}

	// Verify CodeSettingUnresolved.
	unresolvedFindings := findFindingsByCode(report.Findings, setting.CodeSettingUnresolved)
	if len(unresolvedFindings) != 1 || !strings.Contains(unresolvedFindings[0].Message, "@missing-world") {
		t.Errorf("expected 1 setting_unresolved finding for @missing-world, got %+v", unresolvedFindings)
	}

	// Verify CheckSummary matches total findings.
	if report.Summary.Total != len(report.Findings) {
		t.Errorf("summary total %d != len(findings) %d", report.Summary.Total, len(report.Findings))
	}
	if report.Summary.Errors+report.Summary.Warnings+report.Summary.Infos != report.Summary.Total {
		t.Errorf("summary breakdown %+v does not sum to total", report.Summary)
	}
}

func TestCheckGeoParentConflictCycleAndEntityTypeMismatch(t *testing.T) {
	t.Parallel()
	root := t.TempDir()

	s, err := setting.Init(filepath.Join(root, "settings", "iron-coast"), "Iron Coast", "", nil)
	if err != nil {
		t.Fatalf("Init setting: %v", err)
	}
	book1, err := storage.InitProject(
		filepath.Join(root, "books", "b1"),
		"Book One",
		"Ada",
		core.ProseFormatNEOHTML,
	)
	if err != nil {
		t.Fatalf("InitProject b1: %v", err)
	}
	book2, err := storage.InitProject(
		filepath.Join(root, "books", "b2"),
		"Book Two",
		"Ada",
		core.ProseFormatNEOHTML,
	)
	if err != nil {
		t.Fatalf("InitProject b2: %v", err)
	}
	if err := s.AddBook(book1.Root); err != nil {
		t.Fatalf("AddBook b1: %v", err)
	}
	if err := s.AddBook(book2.Root); err != nil {
		t.Fatalf("AddBook b2: %v", err)
	}

	// Setting defines ent-citadel as a location and loc-harbor with parent_location = loc-north.
	writeSettingNote(t, s.Root, core.Note{
		ID:    "ent-citadel",
		Type:  core.NoteTypeLocation,
		Title: "Iron Citadel",
		Fields: map[string]string{
			"region": "Iron Coast",
		},
	})
	writeSettingNote(t, s.Root, core.Note{
		ID:    "loc-harbor",
		Type:  core.NoteTypeLocation,
		Title: "Grey Harbor",
		Fields: map[string]string{
			"parent_location": "loc-north",
		},
	})
	writeSettingNote(t, s.Root, core.Note{
		ID:    "loc-north",
		Type:  core.NoteTypeLocation,
		Title: "North Province",
	})
	writeSettingNote(t, s.Root, core.Note{
		ID:    "loc-south",
		Type:  core.NoteTypeLocation,
		Title: "South Province",
	})

	// Re-open books with linked setting.
	book1, err = storage.OpenProject(book1.Root)
	if err != nil {
		t.Fatalf("OpenProject b1: %v", err)
	}
	book2, err = storage.OpenProject(book2.Root)
	if err != nil {
		t.Fatalf("OpenProject b2: %v", err)
	}

	// Book 1 reuses ent-citadel with NoteTypeFaction -> CodeEntityTypeMismatch.
	writeBookNote(t, book1, core.Note{
		ID:    "ent-citadel",
		Type:  core.NoteTypeFaction,
		Title: "Iron Citadel Guild",
	})

	// Book 1 adds a non-external unanchored book-local location -> CodeGeoOrphanLocation.
	writeBookNote(t, book1, core.Note{
		ID:    "loc-orphan-inn",
		Type:  core.NoteTypeLocation,
		Title: "The Stray Lantern",
	})

	// Book 2 asserts loc-harbor is located_in loc-south (conflicts with setting's parent_location: loc-north).
	g2, err := bible.LoadGraph(book2)
	if err != nil {
		t.Fatalf("LoadGraph b2: %v", err)
	}
	if _, err := bible.AddOrUpdateEdge(book2, g2, core.Edge{
		From:     "loc-harbor",
		To:       "loc-south",
		Category: core.EdgeLocation,
		Label:    "located_in",
	}); err != nil {
		t.Fatalf("AddOrUpdateEdge parent conflict: %v", err)
	}

	// Create a 3-node hierarchy cycle across book1 and book2: loc-alpha -> loc-beta -> loc-gamma -> loc-alpha.
	writeBookNote(t, book1, core.Note{
		ID:    "loc-alpha",
		Type:  core.NoteTypeLocation,
		Title: "Alpha Isle",
		Fields: map[string]string{
			"parent_location": "loc-beta",
		},
	})
	writeBookNote(t, book1, core.Note{
		ID:    "loc-beta",
		Type:  core.NoteTypeLocation,
		Title: "Beta Sea",
		Fields: map[string]string{
			"parent_location": "loc-gamma",
		},
	})
	writeBookNote(t, book2, core.Note{
		ID:    "loc-gamma",
		Type:  core.NoteTypeLocation,
		Title: "Gamma Realm",
		Fields: map[string]string{
			"parent_location": "loc-alpha",
		},
	})

	// Verify CheckBook on book1 catches entity_type_mismatch and geo_orphan_location.
	bookReport, err := setting.CheckBook(book1, setting.CheckOptions{})
	if err != nil {
		t.Fatalf("CheckBook(book1): %v", err)
	}
	if len(findFindingsByCode(bookReport.Findings, setting.CodeEntityTypeMismatch)) != 1 {
		t.Errorf("expected 1 entity_type_mismatch in CheckBook, got %+v", bookReport.Findings)
	}
	if len(findFindingsByCode(bookReport.Findings, setting.CodeGeoOrphanLocation)) != 1 {
		t.Errorf("expected 1 geo_orphan_location in CheckBook, got %+v", bookReport.Findings)
	}

	// Verify Setting.Check catches parent conflict, cycle, entity type mismatch, and orphan location.
	report, err := s.Check(setting.CheckOptions{})
	if err != nil {
		t.Fatalf("s.Check: %v", err)
	}

	parentConflicts := findFindingsByCode(report.Findings, setting.CodeGeoParentConflict)
	if len(parentConflicts) != 1 || parentConflicts[0].EntityID != "loc-harbor" {
		t.Fatalf("expected 1 geo_parent_conflict on loc-harbor, got %+v", parentConflicts)
	}
	if parentConflicts[0].Severity != setting.SeverityError {
		t.Errorf("expected error severity for geo_parent_conflict, got %q", parentConflicts[0].Severity)
	}

	cycleFindings := findFindingsByCode(report.Findings, setting.CodeGeoCycle)
	if len(cycleFindings) != 1 {
		t.Fatalf("expected 1 geo_cycle finding, got %d: %+v", len(cycleFindings), cycleFindings)
	}
	if cycleFindings[0].Severity != setting.SeverityError ||
		!strings.Contains(cycleFindings[0].Evidence["cycle"], "loc-alpha") ||
		!strings.Contains(cycleFindings[0].Evidence["cycle"], "loc-beta") ||
		!strings.Contains(cycleFindings[0].Evidence["cycle"], "loc-gamma") {
		t.Errorf("unexpected geo_cycle finding: %+v", cycleFindings[0])
	}

	mismatchFindings := findFindingsByCode(report.Findings, setting.CodeEntityTypeMismatch)
	if len(mismatchFindings) != 1 || mismatchFindings[0].EntityID != "ent-citadel" {
		t.Fatalf("expected 1 entity_type_mismatch on ent-citadel, got %+v", mismatchFindings)
	}

	orphanFindings := findFindingsByCode(report.Findings, setting.CodeGeoOrphanLocation)
	if len(orphanFindings) != 1 || orphanFindings[0].EntityID != "loc-orphan-inn" {
		t.Fatalf("expected 1 geo_orphan_location on loc-orphan-inn, got %+v", orphanFindings)
	}
	if orphanFindings[0].Severity != setting.SeverityInfo {
		t.Errorf("expected info severity for geo_orphan_location, got %q", orphanFindings[0].Severity)
	}
}
