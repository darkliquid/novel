package forensic

import (
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"
)

const (
	defaultLanguage             = "en"
	defaultDialogueWindowTokens = 12
	defaultRuleWeight           = 1
	defaultMaxWeatherOpenerPct  = 25.0
	defaultWarnWetSharePct      = 50.0
	defaultFailWetSharePct      = 70.0
	defaultShortFragMaxWords    = 4
	projectOverrideRelPath      = ".novel/forensic.yaml"
	rulesEmbedDir               = "rules"
)

//go:embed rules/*.yaml
var embeddedRulesFS embed.FS

// CompiledRule holds a validated quantitative rule and its precompiled matchers.
type CompiledRule struct {
	Def             RuleDef
	Patterns        []*regexp.Regexp
	ExcludePatterns []*regexp.Regexp
	ExtraContextRe  *regexp.Regexp
	StemmedTerms    map[string]bool
	ExactTerms      map[string]bool
	ExcludeWords    map[string]bool
	DialogueWindow  int
	Weight          int
}

type compiledCloserTemplate struct {
	Name string
	Re   *regexp.Regexp
}

type compiledDossiers struct {
	WetStems        map[string]bool
	DryStems        map[string]bool
	OpenerWeather   map[string]bool
	OpenerThought   map[string]bool
	CloserTemplates []compiledCloserTemplate
	EchoPhrases     []string
	Interiority     map[string]bool
	TimelineDates   *regexp.Regexp
	TimelineElapsed *regexp.Regexp
	TimelineAges    *regexp.Regexp
}

// CompiledPack is a validated, thread-safe, ready-to-run forensic rule pack.
type CompiledPack struct {
	Pack       RulePack
	Normalizer *Normalizer
	Segmenter  *Segmenter
	Stopwords  map[string]bool
	Pronouns   map[string]bool
	Rules      []CompiledRule
	RuleByID   map[string]int
	Dossiers   compiledDossiers
}

// BuiltinLanguages returns the sorted list of embedded built-in language codes.
func BuiltinLanguages() []string {
	entries, err := fs.ReadDir(embeddedRulesFS, rulesEmbedDir)
	if err != nil {
		return nil
	}
	var langs []string
	for _, ent := range entries {
		if ent.IsDir() || !strings.HasSuffix(ent.Name(), ".yaml") {
			continue
		}
		langs = append(langs, strings.TrimSuffix(ent.Name(), ".yaml"))
	}
	slices.Sort(langs)
	return langs
}

// LoadBuiltinPack loads an embedded built-in YAML rule pack by language code (e.g. "en").
func LoadBuiltinPack(lang string) (RulePack, error) {
	code := normalizeLangCode(lang)
	if code == "" {
		code = defaultLanguage
	}
	raw, err := fs.ReadFile(embeddedRulesFS, path.Join(rulesEmbedDir, code+".yaml"))
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return RulePack{}, fmt.Errorf(
				"forensic: no built-in rule pack for language %q (built-in: %s; supply --rules for custom languages)",
				lang, strings.Join(BuiltinLanguages(), ", "),
			)
		}
		return RulePack{}, fmt.Errorf("forensic: read built-in pack %q: %w", code, err)
	}
	var pack RulePack
	if uErr := yaml.Unmarshal(raw, &pack); uErr != nil {
		return RulePack{}, fmt.Errorf("forensic: parse built-in pack %q: %w", code, uErr)
	}
	return pack, nil
}

// LoadRulePack resolves built-in, custom (--rules), and project-local (.novel/forensic.yaml)
// YAML rule packs in precedence order and compiles them for scanning.
func LoadRulePack(projectRoot, lang, projectLang, customRulesPath string) (*CompiledPack, error) {
	var customPack *RulePack
	if strings.TrimSpace(customRulesPath) != "" {
		p, err := readPackFile(customRulesPath)
		if err != nil {
			return nil, err
		}
		customPack = &p
	}

	projOverride, projOverridePath, err := loadProjectOverride(projectRoot, customRulesPath)
	if err != nil {
		return nil, err
	}

	resolved, sourceLabel, err := resolveAndMergePacks(
		lang, projectLang, customRulesPath, customPack, projOverridePath, projOverride,
	)
	if err != nil {
		return nil, err
	}
	return CompilePack(resolved, sourceLabel)
}

func loadProjectOverride(projectRoot, customRulesPath string) (*RulePack, string, error) {
	if strings.TrimSpace(projectRoot) == "" {
		return nil, "", nil
	}
	cand := filepath.Join(projectRoot, filepath.FromSlash(projectOverrideRelPath))
	if sameFilePath(cand, customRulesPath) {
		return nil, "", nil
	}
	if _, statErr := os.Stat(cand); statErr != nil {
		if errors.Is(statErr, os.ErrNotExist) {
			return nil, "", nil
		}
		return nil, "", fmt.Errorf("forensic: stat project override %q: %w", cand, statErr)
	}
	p, err := readPackFile(cand)
	if err != nil {
		return nil, "", err
	}
	return &p, cand, nil
}

func resolveAndMergePacks(
	lang, projectLang, customPath string,
	customPack *RulePack,
	projPath string,
	projOverride *RulePack,
) (RulePack, string, error) {
	if customPack != nil && strings.TrimSpace(customPack.Extends) == "" && len(customPack.Rules) > 0 {
		merged := *customPack
		if projOverride != nil {
			var err error
			merged, err = mergeOverride(merged, *projOverride, projPath)
			if err != nil {
				return RulePack{}, "", err
			}
		}
		return merged, customPath, nil
	}

	baseLang := pickBaseLanguage(lang, projectLang, customPack, projOverride)
	base, err := LoadBuiltinPack(baseLang)
	if err != nil {
		return RulePack{}, "", err
	}
	label := "builtin:" + base.Language

	if customPack != nil {
		base, err = mergeOverride(base, *customPack, customPath)
		if err != nil {
			return RulePack{}, "", err
		}
		label = customPath
	}
	if projOverride != nil {
		base, err = mergeOverride(base, *projOverride, projPath)
		if err != nil {
			return RulePack{}, "", err
		}
		label = projPath
	}
	return base, label, nil
}

func pickBaseLanguage(lang, projectLang string, customPack, projOverride *RulePack) string {
	if c := normalizeLangCode(lang); c != "" {
		return c
	}
	if customPack != nil {
		if c := normalizeLangCode(customPack.Extends); c != "" {
			return c
		}
		if c := normalizeLangCode(customPack.Language); c != "" {
			return c
		}
	}
	if projOverride != nil {
		if c := normalizeLangCode(projOverride.Extends); c != "" {
			return c
		}
		if c := normalizeLangCode(projOverride.Language); c != "" {
			return c
		}
	}
	if c := normalizeLangCode(projectLang); c != "" && slices.Contains(BuiltinLanguages(), c) {
		return c
	}
	return defaultLanguage
}

func mergeOverride(base, over RulePack, source string) (RulePack, error) {
	out := base
	if strings.TrimSpace(over.Language) != "" {
		out.Language = strings.TrimSpace(over.Language)
	}
	if strings.TrimSpace(over.Stemmer) != "" {
		out.Stemmer = strings.TrimSpace(over.Stemmer)
	}
	if len(over.QuotePairs) > 0 {
		out.QuotePairs = slices.Clone(over.QuotePairs)
	}
	out.Abbreviations = appendUniqueStrings(out.Abbreviations, over.Abbreviations)
	out.Stopwords = appendUniqueStrings(out.Stopwords, over.Stopwords)
	out.PersonalPronouns = appendUniqueStrings(out.PersonalPronouns, over.PersonalPronouns)
	out.IrregularLemmas = mergeStringMaps(out.IrregularLemmas, over.IrregularLemmas)
	out.ExtraMotifs = appendUniqueStrings(out.ExtraMotifs, over.ExtraMotifs)
	out.ExtraEchoPhrases = appendUniqueStrings(out.ExtraEchoPhrases, over.ExtraEchoPhrases)
	if len(over.ExemptScenes) > 0 {
		out.ExemptScenes = append(slices.Clone(out.ExemptScenes), over.ExemptScenes...)
	}
	if len(over.SemanticChecklist) > 0 {
		out.SemanticChecklist = slices.Clone(over.SemanticChecklist)
	}
	out.Dossiers = mergeDossierConfig(out.Dossiers, over.Dossiers)
	rules, err := mergeRules(out.Rules, over.Rules, over.Overrides, source)
	if err != nil {
		return RulePack{}, err
	}
	out.Rules = rules
	out.Overrides = nil
	out.Extends = ""
	return out, nil
}

func mergeDossierConfig(base, over DossierConfig) DossierConfig {
	out := base
	out.Weather.WetTerms = appendUniqueStrings(out.Weather.WetTerms, over.Weather.WetTerms)
	out.Weather.DryTerms = appendUniqueStrings(out.Weather.DryTerms, over.Weather.DryTerms)
	if over.Weather.WarnWetChapterSharePct > 0 {
		out.Weather.WarnWetChapterSharePct = over.Weather.WarnWetChapterSharePct
	}
	if over.Weather.FailWetChapterSharePct > 0 {
		out.Weather.FailWetChapterSharePct = over.Weather.FailWetChapterSharePct
	}
	out.Openers.WeatherAtmosphereTerms = appendUniqueStrings(
		out.Openers.WeatherAtmosphereTerms, over.Openers.WeatherAtmosphereTerms,
	)
	out.Openers.ThoughtVerbs = appendUniqueStrings(out.Openers.ThoughtVerbs, over.Openers.ThoughtVerbs)
	if over.Openers.MaxWeatherSharePct > 0 {
		out.Openers.MaxWeatherSharePct = over.Openers.MaxWeatherSharePct
	}
	if len(over.Closers.Templates) > 0 {
		out.Closers.Templates = append(slices.Clone(out.Closers.Templates), over.Closers.Templates...)
	}
	out.EchoWatchlist = appendUniqueStrings(out.EchoWatchlist, over.EchoWatchlist)
	out.POVInteriorityVerbs = appendUniqueStrings(out.POVInteriorityVerbs, over.POVInteriorityVerbs)
	if over.TimelinePatterns.Dates != "" {
		out.TimelinePatterns.Dates = over.TimelinePatterns.Dates
	}
	if over.TimelinePatterns.Elapsed != "" {
		out.TimelinePatterns.Elapsed = over.TimelinePatterns.Elapsed
	}
	if over.TimelinePatterns.Ages != "" {
		out.TimelinePatterns.Ages = over.TimelinePatterns.Ages
	}
	return out
}

func mergeRules(
	baseRules, extraRules []RuleDef,
	overrides map[string]RuleOverride,
	source string,
) ([]RuleDef, error) {
	out := slices.Clone(baseRules)
	idxByID := make(map[string]int, len(out))
	for i, r := range out {
		idxByID[r.ID] = i
	}
	for _, er := range extraRules {
		if idx, exists := idxByID[er.ID]; exists {
			out[idx] = er
			continue
		}
		idxByID[er.ID] = len(out)
		out = append(out, er)
	}
	for id, ov := range overrides {
		idx, ok := idxByID[id]
		if !ok {
			return nil, fmt.Errorf("forensic: %s: override references unknown rule %q", source, id)
		}
		out[idx] = applyRuleOverride(out[idx], ov)
	}
	return out, nil
}

func applyRuleOverride(r RuleDef, ov RuleOverride) RuleDef {
	if ov.Enabled != nil {
		v := *ov.Enabled
		r.Enabled = &v
	}
	if ov.Ceiling != nil {
		r.Ceiling = *ov.Ceiling
	}
	if ov.Target != nil {
		r.Target = *ov.Target
	}
	if ov.TargetMin != nil {
		r.TargetMin = *ov.TargetMin
	}
	if ov.TargetMax != nil {
		r.TargetMax = *ov.TargetMax
	}
	if ov.Weight != nil {
		r.Weight = *ov.Weight
	}
	r.Terms = appendUniqueStrings(r.Terms, ov.AddTerms)
	r.ExactTerms = appendUniqueStrings(r.ExactTerms, ov.AddExactTerms)
	if len(ov.RemoveTerms) > 0 {
		removeSet := lowerSet(ov.RemoveTerms)
		r.Terms = filterOutStrings(r.Terms, removeSet)
		r.ExactTerms = filterOutStrings(r.ExactTerms, removeSet)
	}
	r.ExcludeWords = appendUniqueStrings(r.ExcludeWords, ov.AddExcludeWords)
	r.Patterns = appendUniqueStrings(r.Patterns, ov.AddPatterns)
	if ov.Why != "" {
		r.Why = ov.Why
	}
	if ov.Guidance != "" {
		r.Guidance = ov.Guidance
	}
	return r
}

// CompilePack validates a RulePack and precompiles all regexes, stemmers, and lookup tables.
func CompilePack(pack RulePack, sourceLabel string) (*CompiledPack, error) {
	if sourceLabel == "" {
		sourceLabel = "rulepack"
	}
	if strings.TrimSpace(pack.Language) == "" {
		return nil, fmt.Errorf("forensic: %s: missing language field", sourceLabel)
	}
	if len(pack.Rules) == 0 {
		return nil, fmt.Errorf("forensic: %s: rule pack defines zero rules", sourceLabel)
	}
	norm, err := NewNormalizer(pack.Stemmer, pack.IrregularLemmas)
	if err != nil {
		return nil, fmt.Errorf("forensic: %s: %w", sourceLabel, err)
	}
	seg := NewSegmenter(pack.QuotePairs, pack.Abbreviations)

	compiledRules := make([]CompiledRule, 0, len(pack.Rules))
	ruleByID := make(map[string]int, len(pack.Rules))
	for _, r := range pack.Rules {
		if strings.TrimSpace(r.ID) == "" {
			return nil, fmt.Errorf("forensic: %s: rule is missing required id", sourceLabel)
		}
		if _, dup := ruleByID[r.ID]; dup {
			return nil, fmt.Errorf("forensic: %s: duplicate rule id %q", sourceLabel, r.ID)
		}
		cr, cErr := compileRule(r, norm, sourceLabel)
		if cErr != nil {
			return nil, cErr
		}
		ruleByID[r.ID] = len(compiledRules)
		compiledRules = append(compiledRules, cr)
	}

	dossiers, err := compileDossiers(pack, norm, sourceLabel)
	if err != nil {
		return nil, err
	}

	applyDossierDefaults(&pack.Dossiers)
	pack.Stemmer = norm.Name()

	return &CompiledPack{
		Pack:       pack,
		Normalizer: norm,
		Segmenter:  seg,
		Stopwords:  lowerSet(pack.Stopwords),
		Pronouns:   lowerSet(pack.PersonalPronouns),
		Rules:      compiledRules,
		RuleByID:   ruleByID,
		Dossiers:   dossiers,
	}, nil
}

func compileRule(r RuleDef, norm *Normalizer, source string) (CompiledRule, error) {
	if err := validateRuleMetadata(r, source); err != nil {
		return CompiledRule{}, err
	}
	patterns, err := compileRegexSlice(r.Patterns, source, r.ID, "pattern")
	if err != nil {
		return CompiledRule{}, err
	}
	excludes, err := compileRegexSlice(r.ExcludePatterns, source, r.ID, "exclude_pattern")
	if err != nil {
		return CompiledRule{}, err
	}
	var extraRe *regexp.Regexp
	if strings.TrimSpace(r.ExtraContextPattern) != "" {
		extraRe, err = regexp.Compile(r.ExtraContextPattern)
		if err != nil {
			return CompiledRule{}, fmt.Errorf("forensic: %s: rule %q invalid extra_context_pattern: %w",
				source, r.ID, err)
		}
	}

	stemmed := make(map[string]bool, len(r.Terms))
	for _, t := range r.Terms {
		if st := norm.Stem(t); st != "" {
			stemmed[st] = true
		}
	}
	win := r.DialogueWindowTokens
	if win <= 0 {
		win = defaultDialogueWindowTokens
	}
	weight := r.Weight
	if weight <= 0 {
		weight = defaultRuleWeight
	}
	if r.Kind == KindMetric && r.Metric == "short_fragments" && r.MaxWords <= 0 {
		r.MaxWords = defaultShortFragMaxWords
	}

	return CompiledRule{
		Def:             r,
		Patterns:        patterns,
		ExcludePatterns: excludes,
		ExtraContextRe:  extraRe,
		StemmedTerms:    stemmed,
		ExactTerms:      lowerSet(r.ExactTerms),
		ExcludeWords:    lowerSet(r.ExcludeWords),
		DialogueWindow:  win,
		Weight:          weight,
	}, nil
}

func validateRuleMetadata(r RuleDef, source string) error {
	switch r.Scope {
	case ScopeNarrative, ScopeFull, ScopeDialogue, ScopeDialogueAdjacent, ScopeManuscript:
	default:
		return fmt.Errorf("forensic: %s: rule %q has invalid scope %q", source, r.ID, r.Scope)
	}
	switch r.Kind {
	case KindRegex:
		if len(r.Patterns) == 0 {
			return fmt.Errorf("forensic: %s: regex rule %q requires at least one pattern", source, r.ID)
		}
	case KindLexicon:
		if len(r.Terms) == 0 && len(r.ExactTerms) == 0 && len(r.Patterns) == 0 {
			return fmt.Errorf("forensic: %s: lexicon rule %q requires terms, exact_terms, or patterns", source, r.ID)
		}
	case KindMetric:
		if r.Metric != "short_fragments" && r.Metric != "chapter_length_cv" {
			return fmt.Errorf("forensic: %s: rule %q has unknown metric %q", source, r.ID, r.Metric)
		}
	default:
		return fmt.Errorf("forensic: %s: rule %q has invalid kind %q", source, r.ID, r.Kind)
	}
	switch r.Direction {
	case DirectionMax:
		if r.Target > r.Ceiling {
			return fmt.Errorf("forensic: %s: rule %q target (%.2f) exceeds ceiling (%.2f)",
				source, r.ID, r.Target, r.Ceiling)
		}
	case DirectionMin:
		if r.Target < r.Ceiling {
			return fmt.Errorf("forensic: %s: rule %q min-direction target (%.2f) is below ceiling (%.2f)",
				source, r.ID, r.Target, r.Ceiling)
		}
	case DirectionRange:
		if r.TargetMax > r.Ceiling || r.TargetMin > r.TargetMax {
			return fmt.Errorf("forensic: %s: rule %q has invalid range target_min=%.2f target_max=%.2f ceiling=%.2f",
				source, r.ID, r.TargetMin, r.TargetMax, r.Ceiling)
		}
	default:
		return fmt.Errorf("forensic: %s: rule %q has invalid direction %q", source, r.ID, r.Direction)
	}
	return nil
}

func compileDossiers(pack RulePack, norm *Normalizer, source string) (compiledDossiers, error) {
	cd := compiledDossiers{
		WetStems:      stemmedSet(pack.Dossiers.Weather.WetTerms, norm),
		DryStems:      stemmedSet(pack.Dossiers.Weather.DryTerms, norm),
		OpenerWeather: stemmedSet(pack.Dossiers.Openers.WeatherAtmosphereTerms, norm),
		OpenerThought: lowerSet(pack.Dossiers.Openers.ThoughtVerbs),
		Interiority:   lowerSet(pack.Dossiers.POVInteriorityVerbs),
	}
	for _, phrase := range appendUniqueStrings(pack.Dossiers.EchoWatchlist, pack.ExtraEchoPhrases) {
		if lp := strings.ToLower(strings.TrimSpace(phrase)); lp != "" {
			cd.EchoPhrases = append(cd.EchoPhrases, lp)
		}
	}
	for _, tpl := range pack.Dossiers.Closers.Templates {
		re, err := regexp.Compile(tpl.Pattern)
		if err != nil {
			return compiledDossiers{}, fmt.Errorf("forensic: %s: invalid closer template %q: %w",
				source, tpl.Name, err)
		}
		cd.CloserTemplates = append(cd.CloserTemplates, compiledCloserTemplate{Name: tpl.Name, Re: re})
	}
	var err error
	if p := strings.TrimSpace(pack.Dossiers.TimelinePatterns.Dates); p != "" {
		if cd.TimelineDates, err = regexp.Compile(p); err != nil {
			return compiledDossiers{}, fmt.Errorf("forensic: %s: invalid timeline_patterns.dates: %w", source, err)
		}
	}
	if p := strings.TrimSpace(pack.Dossiers.TimelinePatterns.Elapsed); p != "" {
		if cd.TimelineElapsed, err = regexp.Compile(p); err != nil {
			return compiledDossiers{}, fmt.Errorf("forensic: %s: invalid timeline_patterns.elapsed: %w", source, err)
		}
	}
	if p := strings.TrimSpace(pack.Dossiers.TimelinePatterns.Ages); p != "" {
		if cd.TimelineAges, err = regexp.Compile(p); err != nil {
			return compiledDossiers{}, fmt.Errorf("forensic: %s: invalid timeline_patterns.ages: %w", source, err)
		}
	}
	return cd, nil
}

func applyDossierDefaults(dc *DossierConfig) {
	if dc.Openers.MaxWeatherSharePct <= 0 {
		dc.Openers.MaxWeatherSharePct = defaultMaxWeatherOpenerPct
	}
	if dc.Weather.WarnWetChapterSharePct <= 0 {
		dc.Weather.WarnWetChapterSharePct = defaultWarnWetSharePct
	}
	if dc.Weather.FailWetChapterSharePct <= 0 {
		dc.Weather.FailWetChapterSharePct = defaultFailWetSharePct
	}
}

// DumpPackYAML serializes a resolved RulePack back to clean YAML for --dump-rules.
func DumpPackYAML(pack RulePack) ([]byte, error) {
	return yaml.Marshal(pack)
}

func readPackFile(filePath string) (RulePack, error) {
	raw, err := os.ReadFile(filePath)
	if err != nil {
		return RulePack{}, fmt.Errorf("forensic: read rule pack %q: %w", filePath, err)
	}
	var pack RulePack
	if uErr := yaml.Unmarshal(raw, &pack); uErr != nil {
		return RulePack{}, fmt.Errorf("forensic: parse rule pack %q: %w", filePath, uErr)
	}
	return pack, nil
}

func compileRegexSlice(raw []string, source, ruleID, field string) ([]*regexp.Regexp, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	out := make([]*regexp.Regexp, 0, len(raw))
	for _, pat := range raw {
		re, err := regexp.Compile(pat)
		if err != nil {
			return nil, fmt.Errorf("forensic: %s: rule %q invalid %s %q: %w", source, ruleID, field, pat, err)
		}
		out = append(out, re)
	}
	return out, nil
}

func normalizeLangCode(lang string) string {
	clean := strings.ToLower(strings.TrimSpace(lang))
	if clean == "" {
		return ""
	}
	if base, _, ok := strings.Cut(clean, "-"); ok {
		clean = base
	}
	if base, _, ok := strings.Cut(clean, "_"); ok {
		clean = base
	}
	return clean
}

func sameFilePath(a, b string) bool {
	if strings.TrimSpace(a) == "" || strings.TrimSpace(b) == "" {
		return false
	}
	absA, errA := filepath.Abs(a)
	absB, errB := filepath.Abs(b)
	if errA != nil || errB != nil {
		return filepath.Clean(a) == filepath.Clean(b)
	}
	return absA == absB
}

func stemmedSet(words []string, norm *Normalizer) map[string]bool {
	out := make(map[string]bool, len(words))
	for _, w := range words {
		if st := norm.Stem(w); st != "" {
			out[st] = true
		}
	}
	return out
}

func lowerSet(words []string) map[string]bool {
	out := make(map[string]bool, len(words))
	for _, w := range words {
		if lw := strings.ToLower(strings.TrimSpace(w)); lw != "" {
			out[lw] = true
		}
	}
	return out
}

func appendUniqueStrings(base, extra []string) []string {
	if len(extra) == 0 {
		return slices.Clone(base)
	}
	seen := make(map[string]bool, len(base)+len(extra))
	out := make([]string, 0, len(base)+len(extra))
	for _, s := range base {
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	for _, s := range extra {
		if s != "" && !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}

func mergeStringMaps(base, extra map[string]string) map[string]string {
	if len(base) == 0 && len(extra) == 0 {
		return nil
	}
	out := make(map[string]string, len(base)+len(extra))
	maps.Copy(out, base)
	maps.Copy(out, extra)
	return out
}

func filterOutStrings(in []string, remove map[string]bool) []string {
	out := make([]string, 0, len(in))
	for _, s := range in {
		if !remove[strings.ToLower(strings.TrimSpace(s))] {
			out = append(out, s)
		}
	}
	return out
}
