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

// CollisionOptions configures kinship and exception suppression during
// collision detection.
type CollisionOptions struct {
	Projects    []*storage.Project
	Exceptions  []ExceptionEntry
	FamilyPairs map[[2]string]bool
}

// DetectCollisions finds exact normalized name collisions and shared
// distinctive-token collisions in reg, respecting Story Bible kinship edges
// and intentional reuse exceptions.
func DetectCollisions(reg *Registry, opts CollisionOptions) []Collision {
	if reg == nil || len(reg.Entries) == 0 {
		return nil
	}

	familyPairs := collectFamilyPairs(opts.Projects, opts.FamilyPairs)
	exactCollisions, exactEntitySets := detectExactCollisions(reg.Entries, opts.Exceptions)
	tokenCollisions := detectTokenCollisions(reg.Entries, exactEntitySets, familyPairs, opts.Exceptions)

	collisions := make([]Collision, 0, len(exactCollisions)+len(tokenCollisions))
	collisions = append(collisions, exactCollisions...)
	collisions = append(collisions, tokenCollisions...)
	slices.SortFunc(collisions, compareCollisions)
	return collisions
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
		if isCoveredByExceptions(exceptions, normKey, entityKeys) {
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
		if isCoveredByExceptions(exceptions, tok, entityKeys) {
			continue
		}
		if allPairsExplained(tok, entityKeys, familyPairs, exceptions) {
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
	familyPairs map[[2]string]bool,
	exceptions []ExceptionEntry,
) bool {
	for i := range entityKeys {
		for j := i + 1; j < len(entityKeys); j++ {
			a, b := entityKeys[i], entityKeys[j]
			if familyPairs[canonicalPair(a, b)] {
				continue
			}
			if isCoveredByExceptions(exceptions, token, []string{a, b}) {
				continue
			}
			return false
		}
	}
	return true
}

func isCoveredByExceptions(exceptions []ExceptionEntry, key string, entityIDs []string) bool {
	for _, exc := range exceptions {
		if exc.Covers(key, entityIDs) {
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
