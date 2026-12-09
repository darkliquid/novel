package names

import (
	"cmp"
	"slices"
	"strings"

	"github.com/darkliquid/novel/pkg/bible"
	"github.com/darkliquid/novel/pkg/core"
	"github.com/darkliquid/novel/pkg/storage"
)

// CollisionKind distinguishes exact normalized name collisions from shared
// distinctive-token collisions.
type CollisionKind string

const (
	CollisionExact CollisionKind = "exact"
	CollisionToken CollisionKind = "token"

	severityError        = "error"
	severityWarning      = "warning"
	minCollisionEntities = 2

	rankExact = 0
	rankToken = 1
	rankOther = 2
)

// Collision describes an exact-name or shared-token collision across distinct
// entities in a Registry.
type Collision struct {
	Kind      CollisionKind `json:"kind"`
	Severity  string        `json:"severity"`
	Key       string        `json:"key"`
	Entries   []NameEntry   `json:"entries"`
	EntityIDs []string      `json:"entityIds"`
	Books     []string      `json:"books"`
}

// CollisionOptions configures kinship, exception suppression, and optional
// scope/noise filtering during collision detection.
type CollisionOptions struct {
	Projects     []*storage.Project
	Exceptions   []ExceptionEntry
	FamilyPairs  map[[2]string]bool
	CrossBook    bool
	CrossSeries  bool
	NoteType     core.NoteType
	FilterCommon bool
}

// DetectCollisions finds exact normalized name collisions and shared
// distinctive-token collisions in reg, respecting Story Bible kinship edges
// and intentional reuse exceptions.
func DetectCollisions(reg *Registry, opts CollisionOptions) []Collision {
	if reg == nil || len(reg.Entries) == 0 {
		return nil
	}

	familyPairs := collectFamilyPairs(opts.Projects, opts.FamilyPairs)
	scopeIdx := buildScopeLookup(opts.Projects)
	exactCollisions, exactEntitySets := detectExactCollisions(reg.Entries, opts.Exceptions, scopeIdx)
	tokenCollisions := detectTokenCollisions(reg.Entries, exactEntitySets, familyPairs, opts.Exceptions, scopeIdx)

	collisions := make([]Collision, 0, len(exactCollisions)+len(tokenCollisions))
	collisions = append(collisions, exactCollisions...)
	collisions = append(collisions, tokenCollisions...)
	collisions = filterCollisions(collisions, opts, scopeIdx)
	slices.SortFunc(collisions, compareCollisions)
	return collisions
}

func filterCollisions(collisions []Collision, opts CollisionOptions, scopeIdx *scopeLookup) []Collision {
	if !opts.CrossBook && !opts.CrossSeries && opts.NoteType == "" && !opts.FilterCommon {
		return collisions
	}
	out := make([]Collision, 0, len(collisions))
	for _, col := range collisions {
		if opts.FilterCommon && isProseOnlyCommonNoise(col) {
			continue
		}
		if opts.NoteType != "" && !collisionHasNoteType(col, opts.NoteType) {
			continue
		}
		if opts.CrossBook && !collisionSpansMultipleBooks(col) {
			continue
		}
		if opts.CrossSeries && !collisionSpansMultipleGroups(col, scopeIdx) {
			continue
		}
		out = append(out, col)
	}
	return out
}

func collisionHasNoteType(col Collision, want core.NoteType) bool {
	for _, e := range col.Entries {
		if !e.FromProse && e.NoteType == want {
			return true
		}
	}
	return false
}

func collisionSpansMultipleBooks(col Collision) bool {
	// If any Bible entry is present across 2+ entities, keep unless all entries are prose in a single book.
	hasBible := false
	books := make(map[string]bool)
	for _, e := range col.Entries {
		if !e.FromProse {
			hasBible = true
		}
		if e.BookID != "" {
			books[e.BookID] = true
		}
	}
	if !hasBible {
		return len(books) >= minCollisionEntities
	}
	return len(books) >= minCollisionEntities || len(books) == 0
}

func collisionSpansMultipleGroups(col Collision, scopeIdx *scopeLookup) bool {
	groups := make(map[string]bool)
	for _, e := range col.Entries {
		if e.BookID != "" {
			g := "book:" + e.BookID
			if scopeIdx != nil {
				if meta, ok := scopeIdx.byBookID[strings.ToLower(e.BookID)]; ok && meta.seriesID != "" {
					g = "series:" + meta.seriesID
				}
			}
			groups[g] = true
			continue
		}
		if strings.HasPrefix(e.SourceScope, scopeSeries) {
			g := scopeSeries
			if scopeIdx != nil && e.SourceRoot != "" {
				if sid, ok := scopeIdx.seriesByRoot[e.SourceRoot]; ok && sid != "" {
					g = scopePrefixSeries + sid
				}
			}
			groups[g] = true
		}
	}
	return len(groups) >= minCollisionEntities
}

func collectFamilyPairs(projects []*storage.Project, extra map[[2]string]bool) map[[2]string]bool {
	pairs := make(map[[2]string]bool, len(extra))
	for pair, ok := range extra {
		if !ok || pair[0] == "" || pair[1] == "" {
			continue
		}
		pairs[canonicalPair(pair[0], pair[1])] = true
	}

	for _, proj := range projects {
		if proj == nil {
			continue
		}
		graph, err := bible.LoadGraph(proj)
		if err != nil {
			continue
		}
		for _, edge := range graph.Edges {
			if edge.Category != core.EdgeRelationship {
				continue
			}
			if edge.From == "" || edge.To == "" || !isKinshipLabel(edge.Label) {
				continue
			}
			pairs[canonicalPair(edge.From, edge.To)] = true
		}
	}
	return pairs
}

func isKinshipLabel(label string) bool {
	lower := strings.ToLower(label)
	keywords := [...]string{
		"family", "sibling", "brother", "sister",
		"parent", "child", "mother", "father",
		"spouse", "married", "relative", "cousin",
		"named_after", "named after",
	}
	for _, kw := range keywords {
		if strings.Contains(lower, kw) {
			return true
		}
	}
	return false
}

func canonicalPair(a, b string) [2]string {
	if a <= b {
		return [2]string{a, b}
	}
	return [2]string{b, a}
}

func detectExactCollisions(
	entries []NameEntry,
	exceptions []ExceptionEntry,
	scopeIdx *scopeLookup,
) ([]Collision, map[string]bool) {
	byNorm := make(map[string][]NameEntry)
	for _, entry := range entries {
		if entry.Normalized == "" {
			continue
		}
		byNorm[entry.Normalized] = append(byNorm[entry.Normalized], entry)
	}

	var collisions []Collision
	exactSets := make(map[string]bool)
	for normKey, group := range byNorm {
		entityKeys := distinctEntityKeys(group)
		if len(entityKeys) < minCollisionEntities {
			continue
		}
		if isCoveredByExceptions(exceptions, normKey, group, scopeIdx) {
			continue
		}
		exactSets[entitySetSignature(entityKeys)] = true
		collisions = append(collisions, Collision{
			Kind:      CollisionExact,
			Severity:  severityError,
			Key:       normKey,
			Entries:   slices.Clone(group),
			EntityIDs: entityKeys,
			Books:     distinctBooks(group),
		})
	}
	return collisions, exactSets
}

func detectTokenCollisions(
	entries []NameEntry,
	exactSets map[string]bool,
	familyPairs map[[2]string]bool,
	exceptions []ExceptionEntry,
	scopeIdx *scopeLookup,
) []Collision {
	byToken := make(map[string][]NameEntry)
	for _, entry := range entries {
		for _, tok := range entry.Tokens {
			if tok == "" {
				continue
			}
			byToken[tok] = append(byToken[tok], entry)
		}
	}

	var collisions []Collision
	for tok, group := range byToken {
		entityKeys := distinctEntityKeys(group)
		if len(entityKeys) < minCollisionEntities {
			continue
		}
		if exactSets[entitySetSignature(entityKeys)] {
			continue
		}
		if isCoveredByExceptions(exceptions, tok, group, scopeIdx) {
			continue
		}
		if allPairsExplained(tok, entityKeys, group, familyPairs, exceptions, scopeIdx) {
			continue
		}
		collisions = append(collisions, Collision{
			Kind:      CollisionToken,
			Severity:  severityWarning,
			Key:       tok,
			Entries:   slices.Clone(group),
			EntityIDs: entityKeys,
			Books:     distinctBooks(group),
		})
	}
	return collisions
}

func allPairsExplained(
	token string,
	entityKeys []string,
	group []NameEntry,
	familyPairs map[[2]string]bool,
	exceptions []ExceptionEntry,
	scopeIdx *scopeLookup,
) bool {
	byEntity := make(map[string][]NameEntry, len(entityKeys))
	for _, entry := range group {
		ek := entryEntityKey(entry)
		byEntity[ek] = append(byEntity[ek], entry)
	}
	for i := range entityKeys {
		for j := i + 1; j < len(entityKeys); j++ {
			a, b := entityKeys[i], entityKeys[j]
			if familyPairs[canonicalPair(a, b)] {
				continue
			}
			pairEntries := make([]NameEntry, 0, len(byEntity[a])+len(byEntity[b]))
			pairEntries = append(pairEntries, byEntity[a]...)
			pairEntries = append(pairEntries, byEntity[b]...)
			if isCoveredByExceptions(exceptions, token, pairEntries, scopeIdx) {
				continue
			}
			return false
		}
	}
	return true
}

func isCoveredByExceptions(
	exceptions []ExceptionEntry,
	key string,
	entries []NameEntry,
	scopeIdx *scopeLookup,
) bool {
	for _, exc := range exceptions {
		if exc.CoversEntries(key, entries, scopeIdx) {
			return true
		}
	}
	return false
}

func entryEntityKey(entry NameEntry) string {
	if entry.EntityID != "" {
		return entry.EntityID
	}
	return "prose:" + entry.BookID + ":" + entry.ChapterID
}

func distinctEntityKeys(entries []NameEntry) []string {
	seen := make(map[string]bool, len(entries))
	out := make([]string, 0, len(entries))
	for _, entry := range entries {
		key := entryEntityKey(entry)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, key)
	}
	slices.Sort(out)
	return out
}

func distinctBooks(entries []NameEntry) []string {
	seen := make(map[string]bool, len(entries))
	var out []string
	for _, entry := range entries {
		if entry.BookID == "" || seen[entry.BookID] {
			continue
		}
		seen[entry.BookID] = true
		out = append(out, entry.BookID)
	}
	slices.Sort(out)
	return out
}

func entitySetSignature(entityKeys []string) string {
	return strings.Join(entityKeys, "\x00")
}

func compareCollisions(a, b Collision) int {
	return cmp.Or(
		cmp.Compare(collisionKindRank(a.Kind), collisionKindRank(b.Kind)),
		cmp.Compare(a.Key, b.Key),
	)
}

func collisionKindRank(kind CollisionKind) int {
	switch kind {
	case CollisionExact:
		return rankExact
	case CollisionToken:
		return rankToken
	default:
		return rankOther
	}
}
