package edittools

import (
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/darkliquid/novel/pkg/attribution"
	"github.com/darkliquid/novel/pkg/core"
	"github.com/darkliquid/novel/pkg/storage"
)

// Scope selects which parts of a novel project an edit or scan inspects.
type Scope string

const (
	ScopeChapters Scope = "chapters"
	ScopeNotes    Scope = "notes"
	ScopeSheets   Scope = "sheets"
	ScopeManifest Scope = "manifest"
	ScopeAll      Scope = "all"

	defaultContextRunes = 50
	defaultMaxPreviews  = 40
	defaultMaxScanHits  = 100
	dirPerm             = 0o750
	filePerm            = 0o640
	modeDryRun          = "dry-run"
	modeApplied         = "applied"
)

// ParseScopes normalizes user-supplied scope names into a deduplicated set of
// concrete scopes, expanding "all" into chapters, notes, sheets, and manifest.
func ParseScopes(raw []string, defaultScopes []Scope) ([]Scope, error) {
	if len(raw) == 0 {
		return slices.Clone(defaultScopes), nil
	}
	seen := make(map[Scope]bool)
	var out []Scope
	add := func(s Scope) {
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	for _, entry := range raw {
		for part := range strings.SplitSeq(entry, ",") {
			norm := Scope(strings.ToLower(strings.TrimSpace(part)))
			if norm == "" {
				continue
			}
			switch norm {
			case ScopeAll:
				add(ScopeChapters)
				add(ScopeNotes)
				add(ScopeSheets)
				add(ScopeManifest)
			case ScopeChapters, ScopeNotes, ScopeSheets, ScopeManifest:
				add(norm)
			default:
				return nil, fmt.Errorf(
					"edittools: unknown scope %q (valid: chapters, notes, sheets, manifest, all)",
					norm,
				)
			}
		}
	}
	if len(out) == 0 {
		return slices.Clone(defaultScopes), nil
	}
	return out, nil
}

// HasScope reports whether target is present in scopes.
func HasScope(scopes []Scope, target Scope) bool {
	return slices.Contains(scopes, target)
}

// LoadSpecFile decodes a JSON or YAML specification file into dst.
func LoadSpecFile(path string, dst any) error {
	raw, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("edittools: read spec %q: %w", path, err)
	}
	return DecodeSpecBytes(raw, dst)
}

// DecodeSpecReader decodes a JSON or YAML specification from r into dst.
func DecodeSpecReader(r io.Reader, dst any) error {
	raw, err := io.ReadAll(r)
	if err != nil {
		return fmt.Errorf("edittools: read spec stream: %w", err)
	}
	return DecodeSpecBytes(raw, dst)
}

// DecodeSpecBytes decodes JSON or YAML bytes into dst via yaml.v3.
func DecodeSpecBytes(raw []byte, dst any) error {
	if len(strings.TrimSpace(string(raw))) == 0 {
		return errors.New("edittools: empty spec input")
	}
	if err := yaml.Unmarshal(raw, dst); err != nil {
		return fmt.Errorf("edittools: parse spec: %w", err)
	}
	return nil
}

// ParseKeyValPairs parses repeatable "old=new" CLI arguments, splitting on the
// first '=' so replacement text may contain '=' characters.
func ParseKeyValPairs(raw []string) ([]RenamePair, error) {
	out := make([]RenamePair, 0, len(raw))
	for _, item := range raw {
		from, to, ok := strings.Cut(item, "=")
		if !ok || from == "" {
			return nil, fmt.Errorf("edittools: invalid pair %q (expected old=new with non-empty old)", item)
		}
		out = append(out, RenamePair{From: from, To: to})
	}
	return out, nil
}

// FilterChapters selects chapters matching refs (1-based numbers, "1-5" ranges,
// comma-separated lists, chapter IDs, or case-insensitive titles). Empty refs
// returns all chapters.
func FilterChapters(proj *storage.Project, chapters []core.Chapter, refs []string) ([]core.Chapter, error) {
	tokens := splitCommaTokens(refs)
	if len(tokens) == 0 {
		return chapters, nil
	}
	allowed := make(map[string]bool, len(tokens))
	for _, tok := range tokens {
		if start, end, ok := parseIntRange(tok); ok {
			if start < 1 || end < start || end > len(chapters) {
				return nil, fmt.Errorf("edittools: chapter range %q out of bounds (1..%d)", tok, len(chapters))
			}
			for n := start; n <= end; n++ {
				allowed[chapters[n-1].ID] = true
			}
			continue
		}
		chID, _, err := proj.ResolveChapter(tok)
		if err != nil {
			return nil, fmt.Errorf("edittools: resolve chapter %q: %w", tok, err)
		}
		allowed[chID] = true
	}
	filtered := make([]core.Chapter, 0, len(allowed))
	for _, ch := range chapters {
		if allowed[ch.ID] {
			filtered = append(filtered, ch)
		}
	}
	return filtered, nil
}

// ResolveSceneIDSet expands scene selectors (global numbers, "1-5" ranges,
// "ch.sc", scene IDs, or case-insensitive scene titles) into a set of scene IDs.
func ResolveSceneIDSet(chapters []core.Chapter, refs []string) (map[string]bool, error) {
	tokens := splitCommaTokens(refs)
	if len(tokens) == 0 {
		return map[string]bool{}, nil
	}
	byGlobal := make(map[int]core.Scene)
	for _, ch := range chapters {
		for _, sc := range ch.Scenes {
			byGlobal[sc.GlobalNum] = sc
		}
	}
	selected := make(map[string]bool)
	for _, tok := range tokens {
		if start, end, ok := parseIntRange(tok); ok {
			if start < 1 || end < start || end > len(byGlobal) {
				return nil, fmt.Errorf("edittools: scene range %q out of bounds (1..%d)", tok, len(byGlobal))
			}
			for n := start; n <= end; n++ {
				selected[byGlobal[n].ID] = true
			}
			continue
		}
		sc, ok := resolveSceneFromLoaded(chapters, byGlobal, tok)
		if !ok {
			return nil, fmt.Errorf("edittools: scene %q not found", tok)
		}
		selected[sc.ID] = true
	}
	return selected, nil
}

func resolveSceneFromLoaded(chapters []core.Chapter, byGlobal map[int]core.Scene, ref string) (core.Scene, bool) {
	if gNum, err := strconv.Atoi(ref); err == nil {
		sc, ok := byGlobal[gNum]
		return sc, ok
	}
	if chStr, scStr, ok := strings.Cut(ref, "."); ok {
		chNum, err1 := strconv.Atoi(chStr)
		scNum, err2 := strconv.Atoi(scStr)
		if err1 == nil && err2 == nil && chNum >= 1 && chNum <= len(chapters) {
			for _, sc := range chapters[chNum-1].Scenes {
				if sc.SceneInChap == scNum {
					return sc, true
				}
			}
		}
	}
	for _, ch := range chapters {
		for _, sc := range ch.Scenes {
			if sc.ID == ref || (sc.Title != "" && strings.EqualFold(sc.Title, ref)) {
				return sc, true
			}
		}
	}
	return core.Scene{}, false
}

func splitCommaTokens(refs []string) []string {
	var out []string
	for _, r := range refs {
		for part := range strings.SplitSeq(r, ",") {
			trimmed := strings.TrimSpace(part)
			if trimmed != "" {
				out = append(out, trimmed)
			}
		}
	}
	return out
}

func parseIntRange(tok string) (int, int, bool) {
	aStr, bStr, ok := strings.Cut(tok, "-")
	if !ok || aStr == "" || bStr == "" {
		return 0, 0, false
	}
	start, err1 := strconv.Atoi(strings.TrimSpace(aStr))
	end, err2 := strconv.Atoi(strings.TrimSpace(bStr))
	if err1 != nil || err2 != nil {
		return 0, 0, false
	}
	return start, end, true
}

func resolveAttributionActorMode(isAI bool) (string, attribution.Mode) {
	if isAI {
		return "cli-agent", attribution.ModeAI
	}
	return "cli", attribution.ModeHuman
}
