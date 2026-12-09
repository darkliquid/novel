package setting

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/darkliquid/novel/pkg/bible"
	"github.com/darkliquid/novel/pkg/core"
	"github.com/darkliquid/novel/pkg/names"
	"github.com/darkliquid/novel/pkg/storage"
)

// FindingCode constants identify deterministic compatibility and geography
// diagnostics emitted by CheckBook and Setting.Check.
const (
	CodeDenylistViolation    = "denylist_violation"
	CodeNameCollisionExact   = "name_collision_exact"
	CodeNameCollisionToken   = "name_collision_token"
	CodeGeoParentConflict    = "geo_parent_conflict"
	CodeGeoCycle             = "geo_cycle"
	CodeGeoDirectionConflict = "geo_direction_conflict"
	CodeGeoAttributeDrift    = "geo_attribute_drift"
	CodeGeoOrphanLocation    = "geo_orphan_location"
	CodeCanonLockViolation   = "canon_lock_violation"
	CodeEntityTypeMismatch   = "entity_type_mismatch"
	CodeCrossSettingConflict = "cross_setting_conflict"
	CodeSettingUnresolved    = "setting_unresolved"
)

// Severity constants classify Finding urgency.
const (
	SeverityError   = "error"
	SeverityWarning = "warning"
	SeverityInfo    = "info"
)

const (
	severityRankError   = 0
	severityRankWarning = 1
	severityRankInfo    = 2
	severityRankOther   = 3
	canonFieldTitle     = "title"
	minSettingOverlap   = 2
)

// CheckOptions configures optional behavior for CheckBook and Setting.Check.
type CheckOptions struct {
	ScanProse bool
}

// Finding represents a single deterministic compatibility, naming, or geography
// diagnostic.
type Finding struct {
	Code            string            `json:"code"`
	Severity        string            `json:"severity"`
	SettingID       string            `json:"settingId,omitempty"`
	BookID          string            `json:"bookId,omitempty"`
	EntityID        string            `json:"entityId,omitempty"`
	Location        string            `json:"location,omitempty"`
	Message         string            `json:"message"`
	Evidence        map[string]string `json:"evidence,omitempty"`
	SuggestedAction string            `json:"suggestedAction,omitempty"`
}

// CheckSummary aggregates finding counts by severity.
type CheckSummary struct {
	Errors   int `json:"errors"`
	Warnings int `json:"warnings"`
	Infos    int `json:"infos"`
	Total    int `json:"total"`
}

// CheckReport is the structured result of CheckBook or Setting.Check.
type CheckReport struct {
	Target   string       `json:"target"`
	Settings []string     `json:"settings"`
	Books    []string     `json:"books"`
	Findings []Finding    `json:"findings"`
	Summary  CheckSummary `json:"summary"`
}

type denylistHitKey struct {
	scope        string
	ruleID       string
	pattern      string
	entityID     string
	normalized   string
	bookID       string
	chapterID    string
	sceneNum     int
	paragraphIdx int
}

// CheckBook runs deterministic setting, naming, layer, and geography checks on
// a single novel project.
func CheckBook(proj *storage.Project, opts CheckOptions) (*CheckReport, error) {
	if proj == nil {
		return nil, errors.New("setting: project is required")
	}

	bookID := bookIdentifier(proj)
	settingRoots, warnings := proj.ResolveSettingRoots()
	settingIDs := settingIDsFromRoots(settingRoots)

	report := &CheckReport{
		Target:   bookID,
		Settings: settingIDs,
		Books:    []string{bookID},
		Findings: []Finding{},
	}

	report.Findings = append(report.Findings, unresolvedSettingFindings("", bookID, warnings)...)

	layerFindings, err := checkBookLayers(proj, bookID)
	if err != nil {
		return nil, err
	}
	report.Findings = append(report.Findings, layerFindings...)

	nameFindings, err := checkSingleBookNames(proj, bookID, settingIDs, opts)
	if err != nil {
		return nil, err
	}
	report.Findings = append(report.Findings, nameFindings...)

	geoFindings, err := checkGeography("", []*storage.Project{proj})
	if err != nil {
		return nil, err
	}
	report.Findings = append(report.Findings, geoFindings...)

	finalizeCheckReport(report)
	return report, nil
}

// Check runs deterministic cross-book naming, denylist, layer, and geography
// checks across all member books registered in this setting.
func (s *Setting) Check(opts CheckOptions) (*CheckReport, error) {
	if s == nil {
		return nil, errors.New("setting: setting is required")
	}

	books, err := s.OpenMemberBooks()
	if err != nil {
		return nil, err
	}

	report := &CheckReport{
		Target:   s.Manifest.ID,
		Settings: []string{s.Manifest.ID},
		Books:    make([]string, 0, len(books)),
		Findings: []Finding{},
	}

	seenSettings := map[string]bool{s.Manifest.ID: true}
	for _, book := range books {
		bookID := bookIdentifier(book)
		report.Books = append(report.Books, bookID)

		roots, warnings := book.ResolveSettingRoots()
		for _, sid := range settingIDsFromRoots(roots) {
			if !seenSettings[sid] {
				seenSettings[sid] = true
				report.Settings = append(report.Settings, sid)
			}
		}
		report.Findings = append(report.Findings, unresolvedSettingFindings(s.Manifest.ID, bookID, warnings)...)

		layerFindings, layerErr := checkBookLayers(book, bookID)
		if layerErr != nil {
			return nil, layerErr
		}
		report.Findings = append(report.Findings, layerFindings...)
	}

	nameFindings, err := s.checkSettingNames(books, opts)
	if err != nil {
		return nil, err
	}
	report.Findings = append(report.Findings, nameFindings...)

	geoFindings, err := checkGeography(s.Manifest.ID, books)
	if err != nil {
		return nil, err
	}
	report.Findings = append(report.Findings, geoFindings...)

	finalizeCheckReport(report)
	return report, nil
}

func checkSingleBookNames(
	proj *storage.Project,
	bookID string,
	settingIDs []string,
	opts CheckOptions,
) ([]Finding, error) {
	books := []*storage.Project{proj}
	reg, err := names.BuildRegistry(books, names.RegistryOptions{ScanProse: opts.ScanProse})
	if err != nil {
		return nil, fmt.Errorf("setting: build name registry: %w", err)
	}
	exceptions, err := names.LoadLayeredExceptions(proj.BibleRoots())
	if err != nil {
		return nil, fmt.Errorf("setting: load name exceptions: %w", err)
	}
	collisions := names.DetectCollisions(reg, names.CollisionOptions{
		Projects:   books,
		Exceptions: exceptions,
	})

	findings := make([]Finding, 0, len(collisions))
	bookRoots := map[string]string{bookID: proj.Root}
	for _, col := range collisions {
		findings = append(findings, collisionToFinding("", bookID, col, bookRoots))
	}

	dl, err := names.LoadLayeredDenylist(names.SourcesForProject(proj))
	if err != nil {
		return nil, fmt.Errorf("setting: load denylist: %w", err)
	}
	hits, err := names.EvaluateDenylist(dl, reg.Entries, names.EvalContext{
		BookID:     bookID,
		SeriesID:   seriesIDForProject(proj),
		SettingIDs: settingIDs,
	})
	if err != nil {
		return nil, fmt.Errorf("setting: evaluate denylist: %w", err)
	}
	for _, hit := range hits {
		findings = append(findings, denylistHitToFinding("", bookID, proj.Root, hit))
	}
	return findings, nil
}

func (s *Setting) checkSettingNames(books []*storage.Project, opts CheckOptions) ([]Finding, error) {
	if len(books) == 0 {
		return nil, nil
	}

	reg, err := names.BuildRegistry(books, names.RegistryOptions{ScanProse: opts.ScanProse})
	if err != nil {
		return nil, fmt.Errorf("setting: build name registry: %w", err)
	}
	exceptions, err := names.LoadLayeredExceptions(collectExceptionRoots(s.Root, books))
	if err != nil {
		return nil, fmt.Errorf("setting: load name exceptions: %w", err)
	}
	collisions := names.DetectCollisions(reg, names.CollisionOptions{
		Projects:   books,
		Exceptions: exceptions,
	})

	bookRoots := make(map[string]string, len(books))
	for _, book := range books {
		bookRoots[bookIdentifier(book)] = book.Root
	}

	findings := make([]Finding, 0, len(collisions))
	for _, col := range collisions {
		findings = append(findings, collisionToFinding(s.Manifest.ID, "", col, bookRoots))
	}

	seenHits := make(map[denylistHitKey]bool)
	for _, book := range books {
		bookID := bookIdentifier(book)
		sources := collectDenylistSourcesForBook(s, book)
		dl, dlErr := names.LoadLayeredDenylist(sources)
		if dlErr != nil {
			return nil, fmt.Errorf("setting: load denylist for %q: %w", book.Manifest.Title, dlErr)
		}
		settingIDs := settingIDsFromRoots(book.SettingRoots())
		if !slices.Contains(settingIDs, s.Manifest.ID) {
			settingIDs = append(settingIDs, s.Manifest.ID)
		}
		entries := filterEntriesForBook(reg.Entries, bookID)
		hits, evalErr := names.EvaluateDenylist(dl, entries, names.EvalContext{
			BookID:     bookID,
			SeriesID:   seriesIDForProject(book),
			SettingIDs: settingIDs,
		})
		if evalErr != nil {
			return nil, fmt.Errorf("setting: evaluate denylist for %q: %w", book.Manifest.Title, evalErr)
		}
		for _, hit := range hits {
			key := makeDenylistHitKey(hit)
			if seenHits[key] {
				continue
			}
			seenHits[key] = true
			findings = append(findings, denylistHitToFinding(s.Manifest.ID, bookID, book.Root, hit))
		}
	}
	return findings, nil
}

func checkBookLayers(proj *storage.Project, bookID string) ([]Finding, error) {
	layers, err := bible.LoadGraphLayers(proj)
	if err != nil {
		return nil, fmt.Errorf("setting: load graph layers for %q: %w", proj.Manifest.Title, err)
	}

	var findings []Finding
	findings = append(findings, checkEntityTypeMismatches(layers, bookID)...)
	findings = append(findings, checkCrossSettingConflicts(layers, bookID)...)
	findings = append(findings, checkCanonLockViolations(layers, bookID, proj.Root)...)
	return findings, nil
}

func checkEntityTypeMismatches(layers []bible.GraphLayer, bookID string) []Finding {
	type firstSeen struct {
		scope    string
		noteType core.NoteType
	}
	firstByID := make(map[string]firstSeen)
	var findings []Finding

	for _, layer := range layers {
		noteIDs := slices.Sorted(maps.Keys(layer.Notes))
		for _, id := range noteIDs {
			note := layer.Notes[id]
			if note.Type == "" {
				continue
			}
			first, exists := firstByID[id]
			if !exists {
				firstByID[id] = firstSeen{scope: layer.Scope, noteType: note.Type}
				continue
			}
			if note.Type == first.noteType {
				continue
			}
			sid := settingIDFromScope(first.scope)
			if sid == "" {
				sid = settingIDFromScope(layer.Scope)
			}
			findings = append(findings, Finding{
				Code:      CodeEntityTypeMismatch,
				Severity:  SeverityError,
				SettingID: sid,
				BookID:    bookID,
				EntityID:  id,
				Location:  note.FilePath,
				Message: fmt.Sprintf(
					"entity %q has type %q in %s but %q in %s",
					id,
					note.Type,
					layer.Scope,
					first.noteType,
					first.scope,
				),
				Evidence: map[string]string{
					"expectedType":  string(first.noteType),
					"actualType":    string(note.Type),
					"firstScope":    first.scope,
					"overrideScope": layer.Scope,
				},
				SuggestedAction: "Use the same note type across layers or assign a distinct entity ID",
			})
		}
	}
	return findings
}

func checkCrossSettingConflicts(layers []bible.GraphLayer, bookID string) []Finding {
	type settingEntry struct {
		scope string
		note  core.Note
	}
	byID := make(map[string][]settingEntry)
	for _, layer := range layers {
		if !strings.HasPrefix(layer.Scope, settingScopePrefix) {
			continue
		}
		noteIDs := slices.Sorted(maps.Keys(layer.Notes))
		for _, id := range noteIDs {
			byID[id] = append(byID[id], settingEntry{
				scope: layer.Scope,
				note:  layer.Notes[id],
			})
		}
	}

	var findings []Finding
	ids := slices.Sorted(maps.Keys(byID))
	for _, id := range ids {
		entries := byID[id]
		if len(entries) < minSettingOverlap {
			continue
		}
		first := entries[0]
		for _, other := range entries[1:] {
			diffs := diffSettingNotes(first.note, other.note)
			if len(diffs) == 0 {
				continue
			}
			findings = append(findings, Finding{
				Code:      CodeCrossSettingConflict,
				Severity:  SeverityWarning,
				SettingID: settingIDFromScope(other.scope),
				BookID:    bookID,
				EntityID:  id,
				Location:  other.note.FilePath,
				Message: fmt.Sprintf(
					"entity %q differs between %s and %s (%s)",
					id,
					first.scope,
					other.scope,
					strings.Join(diffs, ", "),
				),
				Evidence: map[string]string{
					"firstSetting":  settingIDFromScope(first.scope),
					"secondSetting": settingIDFromScope(other.scope),
					"conflicts":     strings.Join(diffs, ", "),
				},
				SuggestedAction: "Reconcile the entity across both settings or override intentionally in the book",
			})
		}
	}
	return findings
}

func diffSettingNotes(a, b core.Note) []string {
	var diffs []string
	if a.Type != "" && b.Type != "" && a.Type != b.Type {
		diffs = append(diffs, fmt.Sprintf("type: %s vs %s", a.Type, b.Type))
	}
	titleA := strings.TrimSpace(a.Title)
	titleB := strings.TrimSpace(b.Title)
	if titleA != "" && titleB != "" && titleA != titleB {
		diffs = append(diffs, fmt.Sprintf("title: %q vs %q", titleA, titleB))
	}
	fieldKeys := slices.Sorted(maps.Keys(a.Fields))
	for _, key := range fieldKeys {
		valA := strings.TrimSpace(a.Fields[key])
		valB, ok := lookupFieldFold(b.Fields, key)
		valB = strings.TrimSpace(valB)
		if !ok || valA == "" || valB == "" || valA == valB {
			continue
		}
		diffs = append(diffs, fmt.Sprintf("field %s: %q vs %q", key, valA, valB))
	}
	return diffs
}

func checkCanonLockViolations(layers []bible.GraphLayer, bookID, bookRoot string) []Finding {
	var settingLayers []bible.GraphLayer
	var overlayLayers []bible.GraphLayer
	for _, layer := range layers {
		if strings.HasPrefix(layer.Scope, settingScopePrefix) {
			settingLayers = append(settingLayers, layer)
		} else {
			overlayLayers = append(overlayLayers, layer)
		}
	}
	if len(settingLayers) == 0 || len(overlayLayers) == 0 {
		return nil
	}

	var findings []Finding
	for _, settingLayer := range settingLayers {
		settingID := settingIDFromScope(settingLayer.Scope)
		noteIDs := slices.Sorted(maps.Keys(settingLayer.Notes))
		for _, id := range noteIDs {
			settingNote := settingLayer.Notes[id]
			if len(settingNote.CanonLock) == 0 {
				continue
			}
			for _, overlayLayer := range overlayLayers {
				overlayNote, exists := overlayLayer.Notes[id]
				if !exists {
					continue
				}
				targetBookRoot := bookRoot
				if overlayLayer.Scope != scopeBook && overlayLayer.Root != "" {
					targetBookRoot = overlayLayer.Root
				}
				findings = append(
					findings,
					checkNoteCanonLock(
						settingID,
						settingLayer.Scope,
						settingLayer.Root,
						bookID,
						targetBookRoot,
						overlayLayer.Scope,
						settingNote,
						overlayNote,
					)...,
				)
			}
		}
	}
	return findings
}

func checkNoteCanonLock(
	settingID, settingScope, settingRoot, bookID, bookRoot, overlayScope string,
	settingNote, overlayNote core.Note,
) []Finding {
	var findings []Finding
	for _, rawKey := range settingNote.CanonLock {
		key := strings.TrimSpace(rawKey)
		if key == "" {
			continue
		}
		settingVal, overlayVal, violated := evalCanonLockField(key, settingNote, overlayNote)
		if !violated {
			continue
		}
		evidence := map[string]string{
			"field":         key,
			"settingValue":  settingVal,
			"overrideValue": overlayVal,
			"bookValue":     overlayVal,
			"settingScope":  settingScope,
			"overrideScope": overlayScope,
		}
		if settingRoot != "" {
			evidence["settingRoot"] = settingRoot
		}
		if bookRoot != "" {
			evidence["bookRoot"] = bookRoot
		}
		findings = append(findings, Finding{
			Code:      CodeCanonLockViolation,
			Severity:  SeverityError,
			SettingID: settingID,
			BookID:    bookID,
			EntityID:  settingNote.ID,
			Location:  overlayNote.FilePath,
			Message: fmt.Sprintf(
				"overlay in %s modifies canon-locked field %q on %q (%q -> %q)",
				overlayScope,
				key,
				settingNote.ID,
				settingVal,
				overlayVal,
			),
			Evidence:        evidence,
			SuggestedAction: "Revert the canon-locked field in the overlay or update the canonical setting note",
		})
	}
	return findings
}

func evalCanonLockField(key string, settingNote, overlayNote core.Note) (string, string, bool) {
	if strings.EqualFold(key, canonFieldTitle) {
		sTitle := strings.TrimSpace(settingNote.Title)
		oTitle := strings.TrimSpace(overlayNote.Title)
		if oTitle != "" && oTitle != sTitle {
			return sTitle, oTitle, true
		}
		return "", "", false
	}
	oVal, exists := lookupFieldFold(overlayNote.Fields, key)
	if !exists {
		return "", "", false
	}
	sVal, _ := lookupFieldFold(settingNote.Fields, key)
	sTrim := strings.TrimSpace(sVal)
	oTrim := strings.TrimSpace(oVal)
	if oTrim != sTrim {
		return sTrim, oTrim, true
	}
	return "", "", false
}

func lookupFieldFold(fields map[string]string, key string) (string, bool) {
	if len(fields) == 0 {
		return "", false
	}
	if v, ok := fields[key]; ok {
		return v, true
	}
	for k, v := range fields {
		if strings.EqualFold(strings.TrimSpace(k), key) {
			return v, true
		}
	}
	return "", false
}

func unresolvedSettingFindings(settingID, bookID string, warnings []string) []Finding {
	findings := make([]Finding, 0, len(warnings))
	for _, warn := range warnings {
		findings = append(findings, Finding{
			Code:            CodeSettingUnresolved,
			Severity:        SeverityError,
			SettingID:       settingID,
			BookID:          bookID,
			Message:         warn,
			SuggestedAction: "Register the setting alias in config.yaml or fix the path in book.json",
		})
	}
	return findings
}

func collisionToFinding(
	settingID, fallbackBookID string,
	col names.Collision,
	bookRoots map[string]string,
) Finding {
	code := CodeNameCollisionToken
	severity := SeverityWarning
	if col.Kind == names.CollisionExact {
		code = CodeNameCollisionExact
		severity = SeverityError
	}

	entityID := ""
	if len(col.EntityIDs) > 0 {
		entityID = col.EntityIDs[0]
	}
	bookID := fallbackBookID
	if len(col.Books) == 1 {
		bookID = col.Books[0]
	}
	location := ""
	rawName := ""
	bookRoot := bookRoots[bookID]
	if len(col.Entries) > 0 {
		location = formatEntryLocation(col.Entries[0])
		rawName = col.Entries[0].RawName
		if bookRoot == "" && col.Entries[0].BookID != "" {
			bookRoot = bookRoots[col.Entries[0].BookID]
		}
		if bookRoot == "" && col.Entries[0].SourceScope == scopeBook {
			bookRoot = col.Entries[0].SourceRoot
		}
	}

	evidence := map[string]string{
		"key":       col.Key,
		"kind":      string(col.Kind),
		"entityIds": strings.Join(col.EntityIDs, ", "),
	}
	if len(col.Books) > 0 {
		evidence["books"] = strings.Join(col.Books, ", ")
	}
	if rawName != "" {
		evidence["rawName"] = rawName
	}
	if bookRoot != "" {
		evidence["bookRoot"] = bookRoot
	}

	return Finding{
		Code:      code,
		Severity:  severity,
		SettingID: settingID,
		BookID:    bookID,
		EntityID:  entityID,
		Location:  location,
		Message: fmt.Sprintf(
			"%s name collision on %q across entities: %s",
			col.Kind,
			col.Key,
			strings.Join(col.EntityIDs, ", "),
		),
		Evidence:        evidence,
		SuggestedAction: "Rename one of the colliding entities or add an exception in names/exceptions.yaml",
	}
}

func denylistHitToFinding(settingID, fallbackBookID, bookRoot string, hit names.DenylistHit) Finding {
	sid := settingID
	if s := settingIDFromScope(hit.Rule.SourceScope); s != "" {
		sid = s
	}
	bookID := hit.Entry.BookID
	if bookID == "" {
		bookID = fallbackBookID
	}

	evidence := map[string]string{
		"rawName":     hit.Entry.RawName,
		"pattern":     hit.Rule.Pattern,
		"match":       string(hit.Rule.Match),
		"sourceScope": hit.Rule.SourceScope,
	}
	if bookRoot != "" {
		evidence["bookRoot"] = bookRoot
	}
	if hit.Rule.ID != "" {
		evidence["ruleId"] = hit.Rule.ID
	}
	if len(hit.Rule.Suggest) > 0 {
		evidence["suggest"] = strings.Join(hit.Rule.Suggest, ", ")
	}
	if hit.Rule.SourcePath != "" {
		evidence["sourcePath"] = hit.Rule.SourcePath
	}

	msg := fmt.Sprintf("name %q matches denylist pattern %q", hit.Entry.RawName, hit.Rule.Pattern)
	if strings.TrimSpace(hit.Rule.Reason) != "" {
		msg += " (" + strings.TrimSpace(hit.Rule.Reason) + ")"
	}
	action := "Rename the entity or add an allow entry in names/denylist.yaml"
	if len(hit.Rule.Suggest) > 0 {
		action = fmt.Sprintf("Consider renaming %q to %q", hit.Entry.RawName, hit.Rule.Suggest[0])
	}

	return Finding{
		Code:            CodeDenylistViolation,
		Severity:        SeverityError,
		SettingID:       sid,
		BookID:          bookID,
		EntityID:        hit.Entry.EntityID,
		Location:        formatEntryLocation(hit.Entry),
		Message:         msg,
		Evidence:        evidence,
		SuggestedAction: action,
	}
}

func formatEntryLocation(entry names.NameEntry) string {
	if entry.FilePath != "" {
		return entry.FilePath
	}
	if entry.ChapterID != "" {
		return entry.ChapterID + ":s" + strconv.Itoa(entry.SceneNum) + ":p" + strconv.Itoa(entry.ParagraphIdx)
	}
	return ""
}

func collectDenylistSourcesForBook(s *Setting, book *storage.Project) []names.DenylistSource {
	seen := make(map[string]bool)
	var sources []names.DenylistSource
	add := func(src names.DenylistSource) {
		if strings.TrimSpace(src.Path) == "" {
			return
		}
		clean := filepath.Clean(src.Path)
		if seen[clean] {
			return
		}
		seen[clean] = true
		src.Path = clean
		sources = append(sources, src)
	}
	add(names.DenylistSource{
		Scope: settingScopePrefix + s.Manifest.ID,
		Path:  names.DenylistPath(s.Root),
	})
	for _, src := range names.SourcesForProject(book) {
		add(src)
	}
	return sources
}

func filterEntriesForBook(entries []names.NameEntry, bookID string) []names.NameEntry {
	out := make([]names.NameEntry, 0, len(entries))
	for _, entry := range entries {
		if entry.BookID == "" || entry.BookID == bookID {
			out = append(out, entry)
		}
	}
	return out
}

func makeDenylistHitKey(hit names.DenylistHit) denylistHitKey {
	return denylistHitKey{
		scope:        hit.Rule.SourceScope,
		ruleID:       hit.Rule.ID,
		pattern:      hit.Rule.Pattern,
		entityID:     hit.Entry.EntityID,
		normalized:   hit.Entry.Normalized,
		bookID:       hit.Entry.BookID,
		chapterID:    hit.Entry.ChapterID,
		sceneNum:     hit.Entry.SceneNum,
		paragraphIdx: hit.Entry.ParagraphIdx,
	}
}

func settingIDsFromRoots(roots []string) []string {
	ids := make([]string, 0, len(roots))
	seen := make(map[string]bool, len(roots))
	for _, root := range roots {
		sid := readSettingIDFromRoot(root)
		if sid == "" || seen[sid] {
			continue
		}
		seen[sid] = true
		ids = append(ids, sid)
	}
	return ids
}

func readSettingIDFromRoot(root string) string {
	cleanRoot := filepath.Clean(root)
	raw, err := os.ReadFile(filepath.Join(cleanRoot, settingManifestFile))
	if err == nil {
		var manifest core.SettingManifest
		if uErr := json.Unmarshal(raw, &manifest); uErr == nil && strings.TrimSpace(manifest.ID) != "" {
			return strings.TrimSpace(manifest.ID)
		}
	}
	return filepath.Base(cleanRoot)
}

func settingIDFromScope(scope string) string {
	if after, ok := strings.CutPrefix(scope, settingScopePrefix); ok {
		return after
	}
	return ""
}

func seriesIDForProject(proj *storage.Project) string {
	if proj == nil || !proj.HasSharedBible() {
		return ""
	}
	seriesRoot := filepath.Clean(proj.SeriesRoot())
	raw, err := os.ReadFile(filepath.Join(seriesRoot, "series.json"))
	if err == nil {
		var manifest core.SeriesManifest
		if uErr := json.Unmarshal(raw, &manifest); uErr == nil && strings.TrimSpace(manifest.ID) != "" {
			return strings.TrimSpace(manifest.ID)
		}
	}
	return filepath.Base(seriesRoot)
}

func finalizeCheckReport(report *CheckReport) {
	slices.SortFunc(report.Findings, compareFindings)
	summary := CheckSummary{Total: len(report.Findings)}
	for _, f := range report.Findings {
		switch f.Severity {
		case SeverityError:
			summary.Errors++
		case SeverityWarning:
			summary.Warnings++
		case SeverityInfo:
			summary.Infos++
		}
	}
	report.Summary = summary
}

func compareFindings(a, b Finding) int {
	return cmp.Or(
		cmp.Compare(severityRank(a.Severity), severityRank(b.Severity)),
		cmp.Compare(a.Code, b.Code),
		cmp.Compare(a.SettingID, b.SettingID),
		cmp.Compare(a.BookID, b.BookID),
		cmp.Compare(a.EntityID, b.EntityID),
		cmp.Compare(a.Location, b.Location),
		cmp.Compare(a.Message, b.Message),
	)
}

func severityRank(sev string) int {
	switch sev {
	case SeverityError:
		return severityRankError
	case SeverityWarning:
		return severityRankWarning
	case SeverityInfo:
		return severityRankInfo
	default:
		return severityRankOther
	}
}
