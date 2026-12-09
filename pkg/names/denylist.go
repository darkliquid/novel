package names

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"gopkg.in/yaml.v3"

	"github.com/darkliquid/novel/pkg/core"
	"github.com/darkliquid/novel/pkg/storage"
)

// MatchMode controls how a DenylistRule pattern is matched against name entries.
type MatchMode string

const (
	MatchToken MatchMode = "token"
	MatchExact MatchMode = "exact"
	MatchRegex MatchMode = "regex"

	denylistDirPerm  = 0o750
	denylistFilePerm = 0o640
)

// DenylistRule defines a single name denylist rule loaded from a denylist file.
type DenylistRule struct {
	ID            string          `yaml:"id,omitempty"            json:"id,omitempty"`
	Pattern       string          `yaml:"pattern"                 json:"pattern"`
	Match         MatchMode       `yaml:"match,omitempty"         json:"match,omitempty"`
	CaseSensitive bool            `yaml:"caseSensitive,omitempty" json:"caseSensitive,omitempty"`
	Types         []core.NoteType `yaml:"types,omitempty"         json:"types,omitempty"`
	Books         []string        `yaml:"books,omitempty"         json:"books,omitempty"`
	Series        []string        `yaml:"series,omitempty"        json:"series,omitempty"`
	Settings      []string        `yaml:"settings,omitempty"      json:"settings,omitempty"`
	Reason        string          `yaml:"reason,omitempty"        json:"reason,omitempty"`
	Suggest       []string        `yaml:"suggest,omitempty"       json:"suggest,omitempty"`
	SourceScope   string          `yaml:"-"                       json:"sourceScope,omitempty"`
	SourcePath    string          `yaml:"-"                       json:"sourcePath,omitempty"`
}

// AllowEntry records an exemption from a denylist rule for matching entities.
type AllowEntry struct {
	RuleID      string   `yaml:"ruleId,omitempty"    json:"ruleId,omitempty"`
	Pattern     string   `yaml:"pattern,omitempty"   json:"pattern,omitempty"`
	EntityIDs   []string `yaml:"entityIds,omitempty" json:"entityIds,omitempty"`
	Reason      string   `yaml:"reason,omitempty"    json:"reason,omitempty"`
	SourceScope string   `yaml:"-"                   json:"sourceScope,omitempty"`
	SourcePath  string   `yaml:"-"                   json:"sourcePath,omitempty"`
}

// DenylistFile is the on-disk YAML representation of names/denylist.yaml.
type DenylistFile struct {
	Rules []DenylistRule `yaml:"rules,omitempty" json:"rules,omitempty"`
	Allow []AllowEntry   `yaml:"allow,omitempty" json:"allow,omitempty"`
}

// DenylistSource identifies a scope label and path for a denylist layer.
type DenylistSource struct {
	Scope string `json:"scope"`
	Path  string `json:"path"`
}

// LayeredDenylist holds the union of denylist rules and allow exemptions across
// all configured scopes.
type LayeredDenylist struct {
	Rules []DenylistRule `json:"rules"`
	Allow []AllowEntry   `json:"allow"`
}

// EvalContext provides book, series, and setting identifiers used to evaluate
// scope-filtered denylist rules.
type EvalContext struct {
	BookID     string
	SeriesID   string
	SettingIDs []string
}

// DenylistHit pairs a matched denylist rule with the offending name entry.
type DenylistHit struct {
	Rule  DenylistRule `json:"rule"`
	Entry NameEntry    `json:"entry"`
}

type compiledDenylistRule struct {
	rule DenylistRule
	re   *regexp.Regexp
}

// DenylistPath returns the standard denylist file path under root.
func DenylistPath(root string) string {
	return filepath.Join(root, "names", "denylist.yaml")
}

// LoadDenylistFile reads and parses a denylist YAML file from path.
// If the file does not exist, it returns an empty DenylistFile and nil error.
func LoadDenylistFile(path string) (DenylistFile, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return DenylistFile{}, nil
		}
		return DenylistFile{}, fmt.Errorf("names: read denylist %q: %w", path, err)
	}
	if len(strings.TrimSpace(string(raw))) == 0 {
		return DenylistFile{}, nil
	}

	var parsed DenylistFile
	if err := yaml.Unmarshal(raw, &parsed); err != nil {
		return DenylistFile{}, fmt.Errorf("names: parse denylist %q: %w", path, err)
	}
	for i := range parsed.Rules {
		parsed.Rules[i].SourcePath = path
	}
	for i := range parsed.Allow {
		parsed.Allow[i].SourcePath = path
	}
	return parsed, nil
}

// SaveDenylistFile writes f as YAML to path atomically, creating parent
// directories as needed.
func SaveDenylistFile(path string, f DenylistFile) error {
	if err := os.MkdirAll(filepath.Dir(path), denylistDirPerm); err != nil {
		return fmt.Errorf("names: create denylist directory for %q: %w", path, err)
	}
	data, err := yaml.Marshal(f)
	if err != nil {
		return fmt.Errorf("names: marshal denylist %q: %w", path, err)
	}
	if err := storage.WriteFileAtomic(path, data, denylistFilePerm); err != nil {
		return fmt.Errorf("names: write denylist %q: %w", path, err)
	}
	return nil
}

// LoadLayeredDenylist loads and unions denylist rules and allow entries across
// sources, annotating each with its source scope and path and defaulting empty
// match modes to MatchToken.
func LoadLayeredDenylist(sources []DenylistSource) (*LayeredDenylist, error) {
	layered := &LayeredDenylist{}
	for _, src := range sources {
		if strings.TrimSpace(src.Path) == "" {
			continue
		}
		file, err := LoadDenylistFile(src.Path)
		if err != nil {
			return nil, err
		}
		for _, rule := range file.Rules {
			if rule.Match == "" {
				rule.Match = MatchToken
			}
			rule.SourceScope = src.Scope
			rule.SourcePath = src.Path
			layered.Rules = append(layered.Rules, rule)
		}
		for _, allow := range file.Allow {
			allow.SourceScope = src.Scope
			allow.SourcePath = src.Path
			layered.Allow = append(layered.Allow, allow)
		}
	}
	return layered, nil
}

// SourcesForProject returns the ordered denylist sources for proj: global,
// linked shared settings, shared series (if any), and the book itself.
func SourcesForProject(proj *storage.Project) []DenylistSource {
	var sources []DenylistSource
	if globalPath := storage.GlobalDenylistPath(); globalPath != "" {
		sources = append(sources, DenylistSource{
			Scope: "global",
			Path:  globalPath,
		})
	}
	if proj == nil {
		return sources
	}
	for _, sr := range proj.SettingRoots() {
		sources = append(sources, DenylistSource{
			Scope: "setting:" + settingIDOrBase(sr),
			Path:  DenylistPath(sr),
		})
	}
	if proj.HasSharedBible() {
		sources = append(sources, DenylistSource{
			Scope: "series",
			Path:  DenylistPath(proj.SeriesRoot()),
		})
	}
	bookID := proj.Manifest.ID
	if bookID == "" {
		bookID = filepath.Base(proj.Root)
	}
	sources = append(sources, DenylistSource{
		Scope: "book:" + bookID,
		Path:  DenylistPath(proj.Root),
	})
	return sources
}

func settingIDOrBase(root string) string {
	cleanRoot := filepath.Clean(root)
	raw, err := os.ReadFile(filepath.Join(cleanRoot, "setting.json"))
	if err == nil {
		var manifest core.SettingManifest
		if uErr := json.Unmarshal(raw, &manifest); uErr == nil && strings.TrimSpace(manifest.ID) != "" {
			return strings.TrimSpace(manifest.ID)
		}
	}
	return filepath.Base(cleanRoot)
}

// EvaluateDenylist evaluates dl against entries within ctx, returning all
// non-exempted hits sorted deterministically.
func EvaluateDenylist(dl *LayeredDenylist, entries []NameEntry, ctx EvalContext) ([]DenylistHit, error) {
	if dl == nil || len(dl.Rules) == 0 || len(entries) == 0 {
		return nil, nil
	}

	compiled, err := compileDenylistRules(dl.Rules)
	if err != nil {
		return nil, err
	}

	var hits []DenylistHit
	for _, cr := range compiled {
		for _, entry := range entries {
			if !rulePredicatesMatch(cr.rule, entry, ctx) {
				continue
			}
			if !rulePatternMatches(cr, entry) {
				continue
			}
			if isAllowedByEntries(dl.Allow, cr.rule, entry) {
				continue
			}
			hits = append(hits, DenylistHit{
				Rule:  cr.rule,
				Entry: entry,
			})
		}
	}

	slices.SortFunc(hits, compareDenylistHits)
	return hits, nil
}

func compileDenylistRules(rules []DenylistRule) ([]compiledDenylistRule, error) {
	compiled := make([]compiledDenylistRule, 0, len(rules))
	for _, rule := range rules {
		if strings.TrimSpace(rule.Pattern) == "" {
			continue
		}
		if rule.Match == "" {
			rule.Match = MatchToken
		}
		cr := compiledDenylistRule{rule: rule}
		switch rule.Match {
		case MatchToken, MatchExact:
		case MatchRegex:
			expr := rule.Pattern
			if !rule.CaseSensitive {
				expr = "(?i)" + expr
			}
			re, err := regexp.Compile(expr)
			if err != nil {
				return nil, fmt.Errorf("names: compile denylist regex %q: %w", rule.Pattern, err)
			}
			cr.re = re
		default:
			return nil, fmt.Errorf("names: unsupported denylist match mode %q", rule.Match)
		}
		compiled = append(compiled, cr)
	}
	return compiled, nil
}

func rulePredicatesMatch(rule DenylistRule, entry NameEntry, ctx EvalContext) bool {
	if len(rule.Types) > 0 && !matchesNoteType(rule.Types, entry.NoteType) {
		return false
	}
	if len(rule.Books) > 0 {
		bookID := entry.BookID
		if bookID == "" {
			bookID = ctx.BookID
		}
		if !containsFold(rule.Books, bookID) {
			return false
		}
	}
	if len(rule.Series) > 0 && !containsFold(rule.Series, ctx.SeriesID) {
		return false
	}
	if len(rule.Settings) > 0 && !matchesSettingPredicate(rule.Settings, entry, ctx) {
		return false
	}
	return true
}

func matchesNoteType(allowed []core.NoteType, got core.NoteType) bool {
	if got == "" {
		return false
	}
	for _, candidate := range allowed {
		if strings.EqualFold(string(candidate), string(got)) {
			return true
		}
	}
	return false
}

func matchesSettingPredicate(ruleSettings []string, entry NameEntry, ctx EvalContext) bool {
	for _, sid := range ctx.SettingIDs {
		if containsFold(ruleSettings, sid) {
			return true
		}
	}
	if after, ok := strings.CutPrefix(entry.SourceScope, "setting:"); ok {
		return containsFold(ruleSettings, after)
	}
	return false
}

func rulePatternMatches(cr compiledDenylistRule, entry NameEntry) bool {
	switch cr.rule.Match {
	case MatchToken:
		return matchTokenRule(cr.rule, entry)
	case MatchExact:
		return matchExactRule(cr.rule, entry)
	case MatchRegex:
		target := strings.TrimSpace(entry.RawName)
		if target == "" {
			target = entry.Normalized
		}
		return cr.re != nil && cr.re.MatchString(target)
	default:
		return false
	}
}

func matchTokenRule(rule DenylistRule, entry NameEntry) bool {
	if rule.CaseSensitive {
		pat := strings.TrimSpace(rule.Pattern)
		if pat == "" {
			return false
		}
		return slices.Contains(extractRawWords(entry.RawName), pat)
	}

	normPat := NormalizeName(rule.Pattern)
	if normPat == "" {
		return false
	}
	if slices.Contains(entry.Tokens, normPat) {
		return true
	}

	words := normalizedWords(entry)
	patWords := strings.Fields(normPat)
	if len(patWords) == 1 {
		return slices.Contains(words, normPat)
	}
	return containsWordSequence(words, patWords)
}

func matchExactRule(rule DenylistRule, entry NameEntry) bool {
	if rule.CaseSensitive {
		return strings.TrimSpace(entry.RawName) == strings.TrimSpace(rule.Pattern)
	}
	normPat := NormalizeName(rule.Pattern)
	if normPat == "" {
		return false
	}
	normEntry := entry.Normalized
	if normEntry == "" {
		normEntry = NormalizeName(entry.RawName)
	}
	return normEntry == normPat
}

func normalizedWords(entry NameEntry) []string {
	norm := entry.Normalized
	if norm == "" {
		norm = NormalizeName(entry.RawName)
	}
	if norm == "" {
		return nil
	}
	fields := strings.Fields(norm)
	words := make([]string, 0, len(fields))
	for _, w := range fields {
		w = strings.Trim(w, "-")
		if w != "" {
			words = append(words, w)
		}
	}
	return words
}

func extractRawWords(raw string) []string {
	var words []string
	var cur strings.Builder
	flush := func() {
		w := strings.Trim(cur.String(), "-")
		if w != "" {
			words = append(words, w)
		}
		cur.Reset()
	}

	for _, r := range raw {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '-' {
			cur.WriteRune(r)
			continue
		}
		flush()
	}
	flush()
	return words
}

func containsWordSequence(words, seq []string) bool {
	if len(seq) == 0 || len(seq) > len(words) {
		return false
	}
	limit := len(words) - len(seq)
	for i := 0; i <= limit; i++ {
		if slices.Equal(words[i:i+len(seq)], seq) {
			return true
		}
	}
	return false
}

func isAllowedByEntries(allows []AllowEntry, rule DenylistRule, entry NameEntry) bool {
	for _, allow := range allows {
		if allowCovers(allow, rule, entry) {
			return true
		}
	}
	return false
}

func allowCovers(allow AllowEntry, rule DenylistRule, entry NameEntry) bool {
	ruleID := strings.TrimSpace(allow.RuleID)
	pattern := strings.TrimSpace(allow.Pattern)
	if ruleID == "" && pattern == "" {
		return false
	}
	if ruleID != "" && !strings.EqualFold(ruleID, strings.TrimSpace(rule.ID)) {
		return false
	}
	if pattern != "" && !strings.EqualFold(pattern, strings.TrimSpace(rule.Pattern)) {
		return false
	}
	if len(allow.EntityIDs) == 0 {
		return true
	}
	return containsFold(allow.EntityIDs, entry.EntityID)
}

func containsFold(values []string, target string) bool {
	target = strings.TrimSpace(target)
	if target == "" {
		return false
	}
	for _, v := range values {
		if strings.EqualFold(strings.TrimSpace(v), target) {
			return true
		}
	}
	return false
}

func compareDenylistHits(a, b DenylistHit) int {
	return cmp.Or(
		cmp.Compare(a.Entry.Normalized, b.Entry.Normalized),
		cmp.Compare(a.Entry.EntityID, b.Entry.EntityID),
		cmp.Compare(a.Entry.BookID, b.Entry.BookID),
		cmp.Compare(a.Rule.SourceScope, b.Rule.SourceScope),
		cmp.Compare(a.Rule.ID, b.Rule.ID),
		cmp.Compare(a.Rule.Pattern, b.Rule.Pattern),
	)
}
