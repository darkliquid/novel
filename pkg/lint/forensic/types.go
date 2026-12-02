package forensic

import (
	"github.com/darkliquid/novel/pkg/bible"
	"github.com/darkliquid/novel/pkg/core"
)

// RuleScope controls which slice of paragraph text a rule scans.
type RuleScope string

const (
	ScopeNarrative        RuleScope = "narrative"
	ScopeFull             RuleScope = "full"
	ScopeDialogue         RuleScope = "dialogue"
	ScopeDialogueAdjacent RuleScope = "dialogue_adjacent"
	ScopeManuscript       RuleScope = "manuscript"
)

// RuleKind identifies the matching engine used by a quantitative rule.
type RuleKind string

const (
	KindRegex   RuleKind = "regex"
	KindLexicon RuleKind = "lexicon"
	KindMetric  RuleKind = "metric"
)

// RuleUnit describes how a quantitative metric value is expressed.
type RuleUnit string

const (
	UnitPer10K RuleUnit = "per_10k"
	UnitPct    RuleUnit = "pct"
	UnitCVPct  RuleUnit = "cv_pct"
)

// RuleDirection defines how observed values compare to target and ceiling.
type RuleDirection string

const (
	DirectionMax   RuleDirection = "max"
	DirectionMin   RuleDirection = "min"
	DirectionRange RuleDirection = "range"
)

// Verdict summarizes pass/warn/fail/skipped status for a rule or full report.
type Verdict string

const (
	VerdictPass    Verdict = "pass"
	VerdictWarn    Verdict = "warn"
	VerdictFail    Verdict = "fail"
	VerdictSkipped Verdict = "skipped"
)

// FailOnMode selects which verdict triggers a non-zero exit code in CLI gates.
type FailOnMode string

const (
	FailOnNone FailOnMode = "none"
	FailOnFail FailOnMode = "fail"
	FailOnWarn FailOnMode = "warn"
)

// RulePack defines a complete or extending language rule pack loaded from YAML.
type RulePack struct {
	Version           int                     `json:"version"                     yaml:"version"`
	Language          string                  `json:"language"                    yaml:"language"`
	Extends           string                  `json:"extends,omitempty"           yaml:"extends,omitempty"`
	Stemmer           string                  `json:"stemmer"                     yaml:"stemmer"`
	QuotePairs        [][2]string             `json:"quotePairs"                  yaml:"quote_pairs"`
	Abbreviations     []string                `json:"abbreviations,omitempty"     yaml:"abbreviations,omitempty"`
	Stopwords         []string                `json:"stopwords,omitempty"         yaml:"stopwords,omitempty"`
	PersonalPronouns  []string                `json:"personalPronouns,omitempty"  yaml:"personal_pronouns,omitempty"`
	IrregularLemmas   map[string]string       `json:"irregularLemmas,omitempty"   yaml:"irregular_lemmas,omitempty"`
	Rules             []RuleDef               `json:"rules"                       yaml:"rules"`
	Dossiers          DossierConfig           `json:"dossiers"                    yaml:"dossiers"`
	SemanticChecklist []string                `json:"semanticChecklist,omitempty" yaml:"semantic_checklist,omitempty"`
	Overrides         map[string]RuleOverride `json:"overrides,omitempty"         yaml:"overrides,omitempty"`
	ExtraMotifs       []string                `json:"extraMotifs,omitempty"       yaml:"extra_motifs,omitempty"`
	ExtraEchoPhrases  []string                `json:"extraEchoPhrases,omitempty"  yaml:"extra_echo_phrases,omitempty"`
	ExemptScenes      []SceneExemption        `json:"exemptScenes,omitempty"      yaml:"exempt_scenes,omitempty"`
}

// RuleDef defines one quantitative forensic rule in a RulePack.
type RuleDef struct {
	ID                     string        `json:"id"                               yaml:"id"`
	Name                   string        `json:"name"                             yaml:"name"`
	Category               string        `json:"category"                         yaml:"category"`
	Scope                  RuleScope     `json:"scope"                            yaml:"scope"`
	Kind                   RuleKind      `json:"kind"                             yaml:"kind"`
	Enabled                *bool         `json:"enabled,omitempty"                yaml:"enabled,omitempty"`
	Patterns               []string      `json:"patterns,omitempty"               yaml:"patterns,omitempty"`
	CaptureWordGroup       int           `json:"captureWordGroup,omitempty"       yaml:"capture_word_group,omitempty"`
	Terms                  []string      `json:"terms,omitempty"                  yaml:"terms,omitempty"`
	ExactTerms             []string      `json:"exactTerms,omitempty"             yaml:"exact_terms,omitempty"`
	ExcludeWords           []string      `json:"excludeWords,omitempty"           yaml:"exclude_words,omitempty"`
	ExcludePatterns        []string      `json:"excludePatterns,omitempty"        yaml:"exclude_patterns,omitempty"`
	DialogueWindowTokens   int           `json:"dialogueWindowTokens,omitempty"   yaml:"dialogue_window_tokens,omitempty"`
	SuppressAfterCharacter bool          `json:"suppressAfterCharacter,omitempty" yaml:"suppress_after_character,omitempty"`
	ExtraContextPattern    string        `json:"extraContextPattern,omitempty"    yaml:"extra_context_pattern,omitempty"`
	Metric                 string        `json:"metric,omitempty"                 yaml:"metric,omitempty"`
	MaxWords               int           `json:"maxWords,omitempty"               yaml:"max_words,omitempty"`
	Unit                   RuleUnit      `json:"unit"                             yaml:"unit"`
	Direction              RuleDirection `json:"direction"                        yaml:"direction"`
	Ceiling                float64       `json:"ceiling"                          yaml:"ceiling"`
	Target                 float64       `json:"target,omitempty"                 yaml:"target,omitempty"`
	TargetMin              float64       `json:"targetMin,omitempty"              yaml:"target_min,omitempty"`
	TargetMax              float64       `json:"targetMax,omitempty"              yaml:"target_max,omitempty"`
	Weight                 int           `json:"weight,omitempty"                 yaml:"weight,omitempty"`
	Why                    string        `json:"why"                              yaml:"why"`
	Guidance               string        `json:"guidance"                         yaml:"guidance"`
}

// IsEnabled reports whether the rule is active (defaults to true when unset).
func (r RuleDef) IsEnabled() bool {
	if r.Enabled == nil {
		return true
	}
	return *r.Enabled
}

// RuleOverride selectively adjusts a base rule from a project override file.
type RuleOverride struct {
	Enabled         *bool    `json:"enabled,omitempty"         yaml:"enabled,omitempty"`
	Ceiling         *float64 `json:"ceiling,omitempty"         yaml:"ceiling,omitempty"`
	Target          *float64 `json:"target,omitempty"          yaml:"target,omitempty"`
	TargetMin       *float64 `json:"targetMin,omitempty"       yaml:"target_min,omitempty"`
	TargetMax       *float64 `json:"targetMax,omitempty"       yaml:"target_max,omitempty"`
	Weight          *int     `json:"weight,omitempty"          yaml:"weight,omitempty"`
	AddTerms        []string `json:"addTerms,omitempty"        yaml:"add_terms,omitempty"`
	AddExactTerms   []string `json:"addExactTerms,omitempty"   yaml:"add_exact_terms,omitempty"`
	RemoveTerms     []string `json:"removeTerms,omitempty"     yaml:"remove_terms,omitempty"`
	AddExcludeWords []string `json:"addExcludeWords,omitempty" yaml:"add_exclude_words,omitempty"`
	AddPatterns     []string `json:"addPatterns,omitempty"     yaml:"add_patterns,omitempty"`
	Why             string   `json:"why,omitempty"             yaml:"why,omitempty"`
	Guidance        string   `json:"guidance,omitempty"        yaml:"guidance,omitempty"`
}

// SceneExemption exempts a specific scene from one or more rules with an explicit justification.
type SceneExemption struct {
	Scene  string   `json:"scene"  yaml:"scene"`
	Rules  []string `json:"rules"  yaml:"rules"`
	Reason string   `json:"reason" yaml:"reason"`
}

// DossierConfig holds language-pack lexicons and templates for qualitative dossiers.
type DossierConfig struct {
	Weather             WeatherDossierConfig   `json:"weather"                       yaml:"weather"`
	Openers             OpenerDossierConfig    `json:"openers"                       yaml:"openers"`
	Closers             CloserDossierConfig    `json:"closers"                       yaml:"closers"`
	EchoWatchlist       []string               `json:"echoWatchlist,omitempty"       yaml:"echo_watchlist,omitempty"`
	POVInteriorityVerbs []string               `json:"povInteriorityVerbs,omitempty" yaml:"pov_interiority_verbs,omitempty"`
	TimelinePatterns    TimelinePatternsConfig `json:"timelinePatterns"              yaml:"timeline_patterns"`
}

// WeatherDossierConfig defines wet/dry weather lexicons and chapter share ceilings.
type WeatherDossierConfig struct {
	WetTerms               []string `json:"wetTerms"               yaml:"wet_terms"`
	DryTerms               []string `json:"dryTerms"               yaml:"dry_terms"`
	WarnWetChapterSharePct float64  `json:"warnWetChapterSharePct" yaml:"warn_wet_chapter_share_pct"`
	FailWetChapterSharePct float64  `json:"failWetChapterSharePct" yaml:"fail_wet_chapter_share_pct"`
}

// OpenerDossierConfig defines chapter-opening classifier lexicons and template cap.
type OpenerDossierConfig struct {
	WeatherAtmosphereTerms []string `json:"weatherAtmosphereTerms" yaml:"weather_atmosphere_terms"`
	ThoughtVerbs           []string `json:"thoughtVerbs"           yaml:"thought_verbs"`
	MaxWeatherSharePct     float64  `json:"maxWeatherSharePct"     yaml:"max_weather_share_pct"`
}

// CloserTemplate defines one named regex template for chapter-ending classification.
type CloserTemplate struct {
	Name    string `json:"name"    yaml:"name"`
	Pattern string `json:"pattern" yaml:"pattern"`
}

// CloserDossierConfig lists closing beat templates to monitor across chapters.
type CloserDossierConfig struct {
	Templates []CloserTemplate `json:"templates,omitempty" yaml:"templates,omitempty"`
}

// TimelinePatternsConfig holds regexes for extracting date, elapsed-time, and age mentions.
type TimelinePatternsConfig struct {
	Dates   string `json:"dates,omitempty"   yaml:"dates,omitempty"`
	Elapsed string `json:"elapsed,omitempty" yaml:"elapsed,omitempty"`
	Ages    string `json:"ages,omitempty"    yaml:"ages,omitempty"`
}

// Options configures a forensic scan invocation.
type Options struct {
	Lang            string
	RulesPath       string
	IncludeDossiers bool
	MaxHotspots     int
	RuleFilter      []string
}

// ManuscriptInput provides in-memory chapters, scene sheets, and Story Bible graph
// for deterministic testing without disk I/O.
type ManuscriptInput struct {
	Title       string
	Language    string
	Chapters    []core.Chapter
	SceneSheets map[string][]core.SceneSheet // keyed by chapter ID
	Graph       *bible.Graph
}

// Hit represents one concrete match of a forensic rule inside a paragraph.
type Hit struct {
	RuleID       string `json:"ruleId"`
	ChapterID    string `json:"chapterId"`
	ChapterIndex int    `json:"chapterIndex"`
	SceneID      string `json:"sceneId"`
	SceneNum     int    `json:"sceneNum"`
	ParaIdx      int    `json:"paragraphIndex"`
	Match        string `json:"match"`
	Excerpt      string `json:"excerpt"`
	ExtraContext bool   `json:"extraContext,omitempty"`
}

// SceneRate records a single scene's value for distribution metrics (e.g. short_fragments).
type SceneRate struct {
	ChapterID  string  `json:"chapterId"`
	SceneID    string  `json:"sceneId"`
	SceneNum   int     `json:"sceneNum"`
	SceneTitle string  `json:"sceneTitle"`
	Value      float64 `json:"value"`
	Count      int     `json:"count"`
	Total      int     `json:"total"`
}

// MetricResult summarizes one quantitative forensic rule's result and revision budget.
type MetricResult struct {
	ID              string        `json:"id"`
	Name            string        `json:"name"`
	Category        string        `json:"category"`
	Scope           RuleScope     `json:"scope"`
	Unit            RuleUnit      `json:"unit"`
	Direction       RuleDirection `json:"direction"`
	Status          Verdict       `json:"status"`
	Observed        float64       `json:"observed"`
	Ceiling         float64       `json:"ceiling"`
	Target          float64       `json:"target,omitempty"`
	TargetMin       float64       `json:"targetMin,omitempty"`
	TargetMax       float64       `json:"targetMax,omitempty"`
	Hits            int           `json:"hits"`
	ExtraContextCnt int           `json:"extraContextHits,omitempty"`
	ExemptedHits    int           `json:"exemptedHits,omitempty"`
	HitsToCeiling   int           `json:"hitsToCeiling,omitempty"`
	HitsToTarget    int           `json:"hitsToTarget,omitempty"`
	Note            string        `json:"note,omitempty"`
	Why             string        `json:"why"`
	Guidance        string        `json:"guidance"`
	TopScenes       []SceneRate   `json:"topScenes,omitempty"`
	Examples        []Hit         `json:"examples,omitempty"`
}

// SceneHotspot ranks a scene by weighted density of fired forensic signals.
type SceneHotspot struct {
	ChapterID    string         `json:"chapterId"`
	ChapterIndex int            `json:"chapterIndex"`
	SceneID      string         `json:"sceneId"`
	SceneNum     int            `json:"sceneNum"`
	SceneTitle   string         `json:"sceneTitle"`
	WordCount    int            `json:"wordCount"`
	Score        int            `json:"score"`
	DensityPer1K float64        `json:"densityPer1k"`
	RuleCounts   map[string]int `json:"ruleCounts"`
}

// ParagraphHotspot pinpoints a paragraph where multiple forensic tells cluster.
type ParagraphHotspot struct {
	ChapterID    string   `json:"chapterId"`
	ChapterIndex int      `json:"chapterIndex"`
	SceneID      string   `json:"sceneId"`
	SceneNum     int      `json:"sceneNum"`
	ParaIdx      int      `json:"paragraphIndex"`
	Score        int      `json:"score"`
	Rules        []string `json:"rules"`
	Matches      []string `json:"matches,omitempty"`
	Excerpt      string   `json:"excerpt"`
}

// ExemptedRecord documents matches excluded via .novel/forensic.yaml exemptions.
type ExemptedRecord struct {
	SceneID  string   `json:"sceneId"`
	SceneNum int      `json:"sceneNum"`
	Rules    []string `json:"rules"`
	Reason   string   `json:"reason"`
	HitCount int      `json:"hitCount"`
}

// ChapterBookend records the verbatim opening and closing sentence of one chapter.
type ChapterBookend struct {
	ChapterID       string `json:"chapterId"`
	ChapterIndex    int    `json:"chapterIndex"`
	ChapterTitle    string `json:"chapterTitle"`
	OpeningSentence string `json:"openingSentence"`
	OpeningClass    string `json:"openingClass"`
	ClosingSentence string `json:"closingSentence"`
	ClosingClass    string `json:"closingClass"`
}

// AdjacentRepeat flags consecutive chapters sharing a repeated opener or closer template.
type AdjacentRepeat struct {
	Position    string `json:"position"` // opening | closing
	Class       string `json:"class"`
	FromChapter int    `json:"fromChapter"`
	ToChapter   int    `json:"toChapter"`
}

// OpeningsClosingsDossier summarizes chapter-opening and chapter-closing variety.
type OpeningsClosingsDossier struct {
	Chapters            []ChapterBookend `json:"chapters,omitempty"`
	WeatherOpeningCount int              `json:"weatherOpeningCount"`
	WeatherOpeningPct   float64          `json:"weatherOpeningPct"`
	MaxWeatherSharePct  float64          `json:"maxWeatherSharePct"`
	WeatherExceedsLimit bool             `json:"weatherExceedsLimit,omitempty"`
	AdjacentRepeats     []AdjacentRepeat `json:"adjacentRepeats,omitempty"`
}

// WeatherLeak pinpoints a wet-weather term inside a predominantly dry chapter.
type WeatherLeak struct {
	ChapterID string `json:"chapterId"`
	SceneNum  int    `json:"sceneNum"`
	ParaIdx   int    `json:"paragraphIndex"`
	Match     string `json:"match"`
	Excerpt   string `json:"excerpt"`
}

// ChapterWeather summarizes wet vs. dry weather density for one chapter.
type ChapterWeather struct {
	ChapterID      string        `json:"chapterId"`
	ChapterIndex   int           `json:"chapterIndex"`
	ChapterTitle   string        `json:"chapterTitle"`
	WetCount       int           `json:"wetCount"`
	DryCount       int           `json:"dryCount"`
	Classification string        `json:"classification"` // wet | dry | mixed | none
	LeakCandidates []WeatherLeak `json:"leakCandidates,omitempty"`
}

// WeatherDossier tracks wet vs. dry contrast across the full manuscript.
type WeatherDossier struct {
	Chapters              []ChapterWeather `json:"chapters,omitempty"`
	WetChapterSharePct    float64          `json:"wetChapterSharePct"`
	DryContrastSharePct   float64          `json:"dryContrastSharePct"`
	MonocultureStatus     Verdict          `json:"monocultureStatus"`
	TotalWetLeakCandidate int              `json:"totalWetLeakCandidates"`
}

// NGramSpike summarizes a repeated content 2-gram, 3-gram, or echo-crutch phrase.
type NGramSpike struct {
	Phrase       string   `json:"phrase"`
	Count        int      `json:"count"`
	ChapterCount int      `json:"chapterCount"`
	Locations    []string `json:"locations,omitempty"`
}

// NGramsDossier collects top-30 content 2/3-grams and echo-watchlist spikes.
type NGramsDossier struct {
	TopBigrams        []NGramSpike `json:"topBigrams,omitempty"`
	TopTrigrams       []NGramSpike `json:"topTrigrams,omitempty"`
	EchoWatchlistHits []NGramSpike `json:"echoWatchlistHits,omitempty"`
}

// ChapterCount records how many times a motif occurs within one chapter.
type ChapterCount struct {
	ChapterIndex int `json:"chapterIndex"`
	Count        int `json:"count"`
}

// MotifEntry tracks cross-chapter recurrence of a Story Bible motif, user motif, or rare lemma.
type MotifEntry struct {
	Label         string         `json:"label"`
	Source        string         `json:"source"` // bible | custom | auto_lemma
	TotalCount    int            `json:"totalCount"`
	ChapterCount  int            `json:"chapterCount"`
	MidBookCount  int            `json:"midBookCount"`
	ChapterCounts []ChapterCount `json:"chapterCounts,omitempty"`
	Note          string         `json:"note,omitempty"`
	SampleScenes  []int          `json:"sampleScenes,omitempty"`
	EntityType    core.NoteType  `json:"entityType,omitempty"`
	EntityID      string         `json:"entityId,omitempty"`
	MidBookShare  float64        `json:"midBookSharePct,omitempty"`
	Flagged       bool           `json:"flagged,omitempty"`
	SampleExcerpt string         `json:"sampleExcerpt,omitempty"`
}

// MotifsDossier reports recurring motifs and mid-book over-explanation candidates.
type MotifsDossier struct {
	BibleMotifs  []MotifEntry `json:"bibleMotifs,omitempty"`
	CustomMotifs []MotifEntry `json:"customMotifs,omitempty"`
	AutoLemmas   []MotifEntry `json:"autoLemmas,omitempty"`
}

// POVHeadHop flags a potential POV slip where a non-POV character gets interiority verbs.
type POVHeadHop struct {
	ChapterID      string `json:"chapterId"`
	SceneID        string `json:"sceneId"`
	SceneNum       int    `json:"sceneNum"`
	ParaIdx        int    `json:"paragraphIndex"`
	POVCharacter   string `json:"povCharacter"`
	OtherCharacter string `json:"otherCharacter"`
	Verb           string `json:"verb"`
	Excerpt        string `json:"excerpt"`
}

// TimelineMention records an extracted date, elapsed-time phrase, or character age mention.
type TimelineMention struct {
	ChapterID    string `json:"chapterId"`
	ChapterIndex int    `json:"chapterIndex"`
	SceneNum     int    `json:"sceneNum"`
	ParaIdx      int    `json:"paragraphIndex"`
	Kind         string `json:"kind"` // date | elapsed | age
	Match        string `json:"match"`
	Excerpt      string `json:"excerpt"`
}

// TimelineDossier presents extracted chronological markers in manuscript order.
type TimelineDossier struct {
	TotalExtracted int               `json:"totalExtracted"`
	Mentions       []TimelineMention `json:"mentions,omitempty"`
}

// Dossiers bundles all 6 qualitative revision dossiers.
type Dossiers struct {
	OpeningsClosings OpeningsClosingsDossier `json:"openingsClosings"`
	Weather          WeatherDossier          `json:"weather"`
	NGrams           NGramsDossier           `json:"ngrams"`
	Motifs           MotifsDossier           `json:"motifs"`
	POVHeadHops      []POVHeadHop            `json:"povHeadHops,omitempty"`
	Timeline         TimelineDossier         `json:"timeline"`
}

// HygieneSummary rolls up surface anomaly, quote consistency, and link hygiene checks.
type HygieneSummary struct {
	Passed           bool           `json:"passed"`
	SurfaceAnomalies int            `json:"surfaceAnomalies"`
	QuoteStyle       string         `json:"quoteStyle"` // curly | straight | mixed | none
	LinkIssuesTotal  int            `json:"linkIssuesTotal"`
	LinkIssuesByKind map[string]int `json:"linkIssuesByKind,omitempty"`
	OrphanNotesCount int            `json:"orphanNotesCount"`
	BlockingReasons  []string       `json:"blockingReasons,omitempty"`
}

// Report is the complete output of a deterministic forensic prose audit.
type Report struct {
	ProjectTitle      string             `json:"projectTitle"`
	Language          string             `json:"language"`
	Stemmer           string             `json:"stemmer"`
	Verdict           Verdict            `json:"verdict"`
	WordCount         int                `json:"wordCount"`
	ChapterCount      int                `json:"chapterCount"`
	SceneCount        int                `json:"sceneCount"`
	LowSampleWarning  bool               `json:"lowSampleWarning,omitempty"`
	FailingCount      int                `json:"failingCount"`
	WarningCount      int                `json:"warningCount"`
	PassingCount      int                `json:"passingCount"`
	SkippedCount      int                `json:"skippedCount"`
	GateReasons       []string           `json:"gateReasons,omitempty"`
	Metrics           []MetricResult     `json:"metrics"`
	SceneHotspots     []SceneHotspot     `json:"sceneHotspots,omitempty"`
	ParagraphHotspots []ParagraphHotspot `json:"paragraphHotspots,omitempty"`
	ExemptedHits      []ExemptedRecord   `json:"exemptedHits,omitempty"`
	Hygiene           HygieneSummary     `json:"hygiene"`
	Dossiers          *Dossiers          `json:"dossiers,omitempty"`
	SemanticChecklist []string           `json:"semanticChecklist,omitempty"`
}
