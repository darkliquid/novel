package setting

import (
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"

	"github.com/darkliquid/novel/pkg/bible"
	"github.com/darkliquid/novel/pkg/core"
	"github.com/darkliquid/novel/pkg/storage"
)

const (
	scopeBook              = "book"
	fieldParentLocation    = "parent_location"
	fieldRegion            = "region"
	fieldCoordinates       = "coordinates"
	fieldSettingScope      = "setting_scope"
	minGeoConflictDistinct = 2

	dfsUnvisited = 0
	dfsVisiting  = 1
	dfsVisited   = 2
)

type geoParentObservation struct {
	parentID string
	source   string
}

type geoDirectionPair struct {
	first  string
	second string
}

type geoDirectionObservation struct {
	direction string
	source    string
}

type geoCollector struct {
	settingID          string
	seenLayers         map[string]bool
	settingLocations   map[string]core.Note
	settingLocScope    map[string]string
	settingLocRoot     map[string]string
	bookLocalLocations []bookLocationRecord
	parentsByChild     map[string][]geoParentObservation
	directionsByPair   map[geoDirectionPair][]geoDirectionObservation
	locationConnected  map[string]bool
}

type bookLocationRecord struct {
	bookID   string
	bookRoot string
	note     core.Note
}

func newGeoCollector(settingID string) *geoCollector {
	return &geoCollector{
		settingID:         settingID,
		seenLayers:        make(map[string]bool),
		settingLocations:  make(map[string]core.Note),
		settingLocScope:   make(map[string]string),
		settingLocRoot:    make(map[string]string),
		parentsByChild:    make(map[string][]geoParentObservation),
		directionsByPair:  make(map[geoDirectionPair][]geoDirectionObservation),
		locationConnected: make(map[string]bool),
	}
}

func checkGeography(settingID string, books []*storage.Project) ([]Finding, error) {
	col := newGeoCollector(settingID)
	for _, book := range books {
		if book == nil {
			continue
		}
		if err := col.collectBook(book); err != nil {
			return nil, err
		}
	}

	var findings []Finding
	findings = append(findings, col.findParentConflicts()...)
	findings = append(findings, col.findCycles()...)
	findings = append(findings, col.findDirectionConflicts()...)
	findings = append(findings, col.findAttributeDrift()...)
	findings = append(findings, col.findOrphanLocations()...)
	return findings, nil
}

func (c *geoCollector) collectBook(book *storage.Project) error {
	layers, err := bible.LoadGraphLayers(book)
	if err != nil {
		return fmt.Errorf("setting: load graph layers for %q: %w", book.Manifest.Title, err)
	}
	bookID := bookIdentifier(book)

	for _, layer := range layers {
		isSetting := strings.HasPrefix(layer.Scope, settingScopePrefix)
		layerKey := filepath.Clean(layer.Root)
		if isSetting && c.seenLayers[layerKey] {
			continue
		}
		if isSetting {
			c.seenLayers[layerKey] = true
		}

		sourceLabel := layer.Scope
		if layer.Scope == scopeBook {
			sourceLabel = "book:" + bookID
		}
		c.collectLayerNotes(layer, bookID, book.Root, sourceLabel, isSetting)
		c.collectLayerEdges(layer, sourceLabel)
	}
	return nil
}

func (c *geoCollector) collectLayerNotes(
	layer bible.GraphLayer,
	bookID, bookRoot, sourceLabel string,
	isSetting bool,
) {
	noteIDs := slices.Sorted(maps.Keys(layer.Notes))
	for _, id := range noteIDs {
		note := layer.Notes[id]
		if isSetting && note.Type == core.NoteTypeLocation {
			c.settingLocations[id] = note
			c.settingLocScope[id] = strings.TrimPrefix(layer.Scope, settingScopePrefix)
			c.settingLocRoot[id] = layer.Root
		}
		if layer.Scope == scopeBook && note.Type == core.NoteTypeLocation {
			c.bookLocalLocations = append(c.bookLocalLocations, bookLocationRecord{
				bookID:   bookID,
				bookRoot: bookRoot,
				note:     note,
			})
		}
		if parentID := strings.TrimSpace(note.Fields[fieldParentLocation]); parentID != "" {
			c.addParent(id, parentID, sourceLabel)
		}
	}
}

func (c *geoCollector) collectLayerEdges(layer bible.GraphLayer, sourceLabel string) {
	for _, edge := range layer.Edges {
		if edge.Category != core.EdgeLocation {
			continue
		}
		from := strings.TrimSpace(edge.From)
		to := strings.TrimSpace(edge.To)
		if from == "" || to == "" {
			continue
		}
		c.locationConnected[from] = true
		c.locationConnected[to] = true

		normLabel := normalizeGeoLabel(edge.Label)
		if normLabel == "located_in" || normLabel == "part_of" {
			c.addParent(from, to, sourceLabel)
			continue
		}
		if _, ok := oppositeGeoDirection(normLabel); ok && from != to {
			c.addDirection(from, to, normLabel, sourceLabel)
		}
	}
}

func (c *geoCollector) addParent(childID, parentID, source string) {
	c.parentsByChild[childID] = append(c.parentsByChild[childID], geoParentObservation{
		parentID: parentID,
		source:   source,
	})
}

func (c *geoCollector) addDirection(from, to, dir, source string) {
	pair := geoDirectionPair{first: from, second: to}
	canonicalDir := dir
	if from > to {
		pair = geoDirectionPair{first: to, second: from}
		if flipped, ok := oppositeGeoDirection(dir); ok {
			canonicalDir = flipped
		}
	}
	c.directionsByPair[pair] = append(c.directionsByPair[pair], geoDirectionObservation{
		direction: canonicalDir,
		source:    source,
	})
}

func (c *geoCollector) findParentConflicts() []Finding {
	var findings []Finding
	childIDs := slices.Sorted(maps.Keys(c.parentsByChild))
	for _, childID := range childIDs {
		obs := c.parentsByChild[childID]
		distinctParents := make(map[string]string)
		for _, ob := range obs {
			if _, exists := distinctParents[ob.parentID]; !exists {
				distinctParents[ob.parentID] = ob.source
			}
		}
		if len(distinctParents) < minGeoConflictDistinct {
			continue
		}
		parentList := slices.Sorted(maps.Keys(distinctParents))
		sources := make([]string, 0, len(parentList))
		for _, p := range parentList {
			sources = append(sources, p+" ("+distinctParents[p]+")")
		}
		findings = append(findings, Finding{
			Code:      CodeGeoParentConflict,
			Severity:  SeverityError,
			SettingID: c.settingID,
			EntityID:  childID,
			Message: fmt.Sprintf(
				"location %q has conflicting parent locations: %s",
				childID,
				strings.Join(parentList, ", "),
			),
			Evidence: map[string]string{
				"parents": strings.Join(parentList, ", "),
				"sources": strings.Join(sources, "; "),
			},
			SuggestedAction: "Reconcile parent_location and located_in/part_of edges so the location has one parent",
		})
	}
	return findings
}

func (c *geoCollector) findCycles() []Finding {
	adj := make(map[string][]string, len(c.parentsByChild))
	for child, obs := range c.parentsByChild {
		seen := make(map[string]bool, len(obs))
		for _, ob := range obs {
			if seen[ob.parentID] {
				continue
			}
			seen[ob.parentID] = true
			adj[child] = append(adj[child], ob.parentID)
		}
		slices.Sort(adj[child])
	}

	state := make(map[string]int, len(adj))
	seenCycles := make(map[string]bool)
	var findings []Finding
	var stack []string

	var dfs func(node string)
	dfs = func(node string) {
		state[node] = dfsVisiting
		stack = append(stack, node)
		for _, parent := range adj[node] {
			switch state[parent] {
			case dfsVisiting:
				idx := slices.Index(stack, parent)
				if idx >= 0 {
					cycle := canonicalCycle(stack[idx:])
					key := strings.Join(cycle, " -> ")
					if !seenCycles[key] {
						seenCycles[key] = true
						closed := append(slices.Clone(cycle), cycle[0])
						chain := strings.Join(closed, " -> ")
						findings = append(findings, Finding{
							Code:      CodeGeoCycle,
							Severity:  SeverityError,
							SettingID: c.settingID,
							EntityID:  cycle[0],
							Message:   fmt.Sprintf("location hierarchy contains cycle: %s", chain),
							Evidence: map[string]string{
								"cycle": chain,
							},
							SuggestedAction: "Break the parent_location or located_in/part_of cycle between these locations",
						})
					}
				}
			case dfsUnvisited:
				dfs(parent)
			case dfsVisited:
			}
		}
		stack = stack[:len(stack)-1]
		state[node] = dfsVisited
	}

	nodes := slices.Sorted(maps.Keys(adj))
	for _, node := range nodes {
		if state[node] == dfsUnvisited {
			dfs(node)
		}
	}
	return findings
}

func (c *geoCollector) findDirectionConflicts() []Finding {
	pairs := make([]geoDirectionPair, 0, len(c.directionsByPair))
	for p := range c.directionsByPair {
		pairs = append(pairs, p)
	}
	slices.SortFunc(pairs, func(a, b geoDirectionPair) int {
		if cmpFirst := strings.Compare(a.first, b.first); cmpFirst != 0 {
			return cmpFirst
		}
		return strings.Compare(a.second, b.second)
	})

	var findings []Finding
	for _, pair := range pairs {
		obs := c.directionsByPair[pair]
		distinctDirs := make(map[string]string)
		for _, ob := range obs {
			if _, exists := distinctDirs[ob.direction]; !exists {
				distinctDirs[ob.direction] = ob.source
			}
		}
		if len(distinctDirs) < minGeoConflictDistinct {
			continue
		}
		dirList := slices.Sorted(maps.Keys(distinctDirs))
		findings = append(findings, Finding{
			Code:      CodeGeoDirectionConflict,
			Severity:  SeverityError,
			SettingID: c.settingID,
			EntityID:  pair.first,
			Message: fmt.Sprintf(
				"locations %q and %q have contradictory directional relations (%s)",
				pair.first,
				pair.second,
				strings.Join(dirList, " vs "),
			),
			Evidence: map[string]string{
				"from":       pair.first,
				"to":         pair.second,
				"directions": strings.Join(dirList, ", "),
			},
			SuggestedAction: "Align directional location edges between these two locations",
		})
	}
	return findings
}

func (c *geoCollector) findAttributeDrift() []Finding {
	var findings []Finding
	trackedAttrs := [...]string{fieldRegion, fieldCoordinates}

	for _, rec := range c.bookLocalLocations {
		settingNote, exists := c.settingLocations[rec.note.ID]
		if !exists {
			continue
		}
		for _, attr := range trackedAttrs {
			if isCanonLocked(settingNote, attr) {
				continue
			}
			settingVal := strings.TrimSpace(settingNote.Fields[attr])
			bookVal := strings.TrimSpace(rec.note.Fields[attr])
			if settingVal == "" || bookVal == "" || settingVal == bookVal {
				continue
			}
			sid := c.settingLocScope[rec.note.ID]
			if sid == "" {
				sid = c.settingID
			}
			evidence := map[string]string{
				"field":        attr,
				"settingValue": settingVal,
				"bookValue":    bookVal,
			}
			if rec.bookRoot != "" {
				evidence["bookRoot"] = rec.bookRoot
			}
			if sRoot := c.settingLocRoot[rec.note.ID]; sRoot != "" {
				evidence["settingRoot"] = sRoot
			}
			findings = append(findings, Finding{
				Code:      CodeGeoAttributeDrift,
				Severity:  SeverityWarning,
				SettingID: sid,
				BookID:    rec.bookID,
				EntityID:  rec.note.ID,
				Location:  rec.note.FilePath,
				Message: fmt.Sprintf(
					"book-local location %q overrides setting %s from %q to %q",
					rec.note.ID,
					attr,
					settingVal,
					bookVal,
				),
				Evidence:        evidence,
				SuggestedAction: "Align the book-local field with the setting note or promote the change to the setting",
			})
		}
	}
	return findings
}

func (c *geoCollector) findOrphanLocations() []Finding {
	var findings []Finding
	for _, rec := range c.bookLocalLocations {
		if _, inSetting := c.settingLocations[rec.note.ID]; inSetting {
			continue
		}
		if isExternalScope(rec.note) {
			continue
		}
		if strings.TrimSpace(rec.note.Fields[fieldParentLocation]) != "" {
			continue
		}
		if strings.TrimSpace(rec.note.Fields[fieldRegion]) != "" {
			continue
		}
		if c.locationConnected[rec.note.ID] {
			continue
		}
		findings = append(findings, Finding{
			Code:      CodeGeoOrphanLocation,
			Severity:  SeverityInfo,
			SettingID: c.settingID,
			BookID:    rec.bookID,
			EntityID:  rec.note.ID,
			Location:  rec.note.FilePath,
			Message: fmt.Sprintf(
				"book-local location %q has no parent_location, region, or location edge",
				rec.note.ID,
			),
			SuggestedAction: "Add parent_location, region, or a location edge, or set settingScope: external",
		})
	}
	return findings
}

func isExternalScope(note core.Note) bool {
	if strings.EqualFold(strings.TrimSpace(note.SettingScope), settingScopeExternal) {
		return true
	}
	return strings.EqualFold(strings.TrimSpace(note.Fields[fieldSettingScope]), settingScopeExternal)
}

func isCanonLocked(note core.Note, key string) bool {
	for _, locked := range note.CanonLock {
		if strings.EqualFold(strings.TrimSpace(locked), key) {
			return true
		}
	}
	return false
}

func normalizeGeoLabel(label string) string {
	norm := strings.ToLower(strings.TrimSpace(label))
	norm = strings.ReplaceAll(norm, "-", "_")
	norm = strings.ReplaceAll(norm, " ", "_")
	return norm
}

func oppositeGeoDirection(dir string) (string, bool) {
	switch dir {
	case "north_of":
		return "south_of", true
	case "south_of":
		return "north_of", true
	case "east_of":
		return "west_of", true
	case "west_of":
		return "east_of", true
	case "northeast_of":
		return "southwest_of", true
	case "southwest_of":
		return "northeast_of", true
	case "northwest_of":
		return "southeast_of", true
	case "southeast_of":
		return "northwest_of", true
	default:
		return "", false
	}
}

func canonicalCycle(cycle []string) []string {
	if len(cycle) <= 1 {
		return slices.Clone(cycle)
	}
	minIdx := 0
	for i := 1; i < len(cycle); i++ {
		if cycle[i] < cycle[minIdx] {
			minIdx = i
		}
	}
	out := make([]string, 0, len(cycle))
	out = append(out, cycle[minIdx:]...)
	out = append(out, cycle[:minIdx]...)
	return out
}
