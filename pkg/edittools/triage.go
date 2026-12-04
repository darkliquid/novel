package edittools

import (
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/darkliquid/novel/pkg/bible"
	"github.com/darkliquid/novel/pkg/linker"
	"github.com/darkliquid/novel/pkg/lint/forensic"
	"github.com/darkliquid/novel/pkg/stats"
	"github.com/darkliquid/novel/pkg/storage"
)

// TriageView selects which diagnostic dashboard(s) Triage renders.
type TriageView string

const (
	ViewForensic TriageView = "forensic"
	ViewAudit    TriageView = "audit"
	ViewStats    TriageView = "stats"
	ViewAll      TriageView = "all"

	defaultTriageExamples    = 10
	defaultTriageHotspots    = 8
	defaultTriageAuditCap    = 20
	defaultUncardedSampleCap = 5
	defaultAuditMinMention   = 3
	driftOutlierThreshold    = 2.0
	maxTriageTitleWidth      = 26
	maxMetricIDWidth         = 24
)

// TriageOptions configures compact forensic, audit, and stats triage reports.
type TriageOptions struct {
	View              TriageView
	Lang              string
	RulesPath         string
	RuleFilter        []string
	AllMetrics        bool
	Section           string // openings | weather | ngrams | motifs | head-hops | timeline
	ExampleLimit      int    // <=0 prints all available examples
	MaxHotspots       int
	AuditMinMentions  int
	AuditKinds        []string
	AuditExcludeKinds []string
	AuditLimit        int
	StatsGranularity  stats.Granularity
	StatsFramework    string
}

// ForensicMetricTriage is a compact summary of one forensic ceiling metric.
type ForensicMetricTriage struct {
	ID            string                 `json:"id"`
	Name          string                 `json:"name"`
	Status        forensic.Verdict       `json:"status"`
	Observed      float64                `json:"observed"`
	Ceiling       float64                `json:"ceiling"`
	Unit          forensic.RuleUnit      `json:"unit"`
	Direction     forensic.RuleDirection `json:"direction"`
	Hits          int                    `json:"hits"`
	HitsToCeiling int                    `json:"hitsToCeiling,omitempty"`
	HitsToTarget  int                    `json:"hitsToTarget,omitempty"`
	ChapterCounts map[int]int            `json:"chapterCounts,omitempty"`
	Examples      []forensic.Hit         `json:"examples,omitempty"`
}

// ForensicTriage holds a compact, agent-friendly projection of forensic.Report.
type ForensicTriage struct {
	Verdict       forensic.Verdict        `json:"verdict"`
	WordCount     int                     `json:"wordCount"`
	ChapterCount  int                     `json:"chapterCount"`
	FailingCount  int                     `json:"failingCount"`
	WarningCount  int                     `json:"warningCount"`
	PassingCount  int                     `json:"passingCount"`
	GateReasons   []string                `json:"gateReasons,omitempty"`
	Hygiene       forensic.HygieneSummary `json:"hygiene"`
	Metrics       []ForensicMetricTriage  `json:"metrics,omitempty"`
	SceneHotspots []forensic.SceneHotspot `json:"sceneHotspots,omitempty"`
	Section       string                  `json:"section,omitempty"`
	Dossiers      *forensic.Dossiers      `json:"dossiers,omitempty"`
}

// AuditKindSummary summarizes one audit issue category and its capped samples.
type AuditKindSummary struct {
	Kind    string                `json:"kind"`
	Count   int                   `json:"count"`
	Samples []linker.HygieneIssue `json:"samples,omitempty"`
}

// AuditTriage groups manuscript audit findings by issue kind.
type AuditTriage struct {
	TotalIssues int                `json:"totalIssues"`
	OrphanCount int                `json:"orphanCount"`
	Orphans     []string           `json:"orphans,omitempty"`
	ByKind      []AuditKindSummary `json:"byKind,omitempty"`
}

// StatsRow holds compact per-unit telemetry for the triage table.
type StatsRow struct {
	Index       int     `json:"index"`
	ID          string  `json:"id"`
	Title       string  `json:"title"`
	Words       int     `json:"words"`
	SharePct    float64 `json:"sharePct"`
	DialoguePct float64 `json:"dialoguePct"`
	AvgSent     float64 `json:"avgSent"`
	Burstiness  float64 `json:"burstiness"`
	MATTR100    float64 `json:"mattr100"`
	EmDashes1K  float64 `json:"emDashesPer1k"`
	VoiceDriftZ float64 `json:"voiceDriftZ"`
}

// StatsTriage holds compact chapter/scene statistics and pacing summary.
type StatsTriage struct {
	Granularity   stats.Granularity `json:"granularity"`
	TotalWords    int               `json:"totalWords"`
	MeanWords     float64           `json:"meanWords"`
	UnitCVPct     float64           `json:"unitCvPct"`
	DriftOutliers []string          `json:"driftOutliers,omitempty"`
	Rows          []StatsRow        `json:"rows"`
}

// TriageReport combines whichever triage views were requested.
type TriageReport struct {
	ProjectTitle string          `json:"projectTitle"`
	View         TriageView      `json:"view"`
	Forensic     *ForensicTriage `json:"forensic,omitempty"`
	Audit        *AuditTriage    `json:"audit,omitempty"`
	Stats        *StatsTriage    `json:"stats,omitempty"`
}

// ParseTriageView validates and normalizes a triage view name.
func ParseTriageView(raw string) (TriageView, error) {
	v := TriageView(strings.ToLower(strings.TrimSpace(raw)))
	if v == "" {
		return ViewForensic, nil
	}
	switch v {
	case ViewForensic, ViewAudit, ViewStats, ViewAll:
		return v, nil
	default:
		return "", fmt.Errorf("edittools: unknown triage view %q (valid: forensic, audit, stats, all)", raw)
	}
}

// Triage computes compact forensic, grouped audit, and/or compact stats summaries.
func Triage(proj *storage.Project, opts TriageOptions) (TriageReport, error) {
	view := opts.View
	if view == "" {
		view = ViewForensic
	}
	rep := TriageReport{
		ProjectTitle: proj.Manifest.Title,
		View:         view,
	}

	if view == ViewForensic || view == ViewAll {
		ft, err := buildForensicTriage(proj, opts)
		if err != nil {
			return TriageReport{}, err
		}
		rep.Forensic = &ft
	}
	if view == ViewAudit || view == ViewAll {
		at, err := buildAuditTriage(proj, opts)
		if err != nil {
			return TriageReport{}, err
		}
		rep.Audit = &at
	}
	if view == ViewStats || view == ViewAll {
		st, err := buildStatsTriage(proj, opts)
		if err != nil {
			return TriageReport{}, err
		}
		rep.Stats = &st
	}
	return rep, nil
}

func buildForensicTriage(proj *storage.Project, opts TriageOptions) (ForensicTriage, error) {
	section := strings.ToLower(strings.TrimSpace(opts.Section))
	if section != "" && !validForensicSection(section) {
		return ForensicTriage{}, fmt.Errorf(
			"edittools: unknown forensic section %q (valid: openings, weather, ngrams, motifs, head-hops, timeline)",
			opts.Section,
		)
	}
	maxHotspots := opts.MaxHotspots
	if maxHotspots <= 0 {
		maxHotspots = defaultTriageHotspots
	}
	includeDossiers := section != ""
	full, err := forensic.AnalyzeProject(proj, forensic.Options{
		Lang:            opts.Lang,
		RulesPath:       opts.RulesPath,
		IncludeDossiers: includeDossiers,
		MaxHotspots:     maxHotspots,
		RuleFilter:      opts.RuleFilter,
	})
	if err != nil {
		return ForensicTriage{}, fmt.Errorf("edittools: forensic analysis: %w", err)
	}

	exampleLimit := opts.ExampleLimit
	if exampleLimit == 0 {
		exampleLimit = defaultTriageExamples
	}

	ft := ForensicTriage{
		Verdict:       full.Verdict,
		WordCount:     full.WordCount,
		ChapterCount:  full.ChapterCount,
		FailingCount:  full.FailingCount,
		WarningCount:  full.WarningCount,
		PassingCount:  full.PassingCount,
		GateReasons:   full.GateReasons,
		Hygiene:       full.Hygiene,
		SceneHotspots: full.SceneHotspots,
		Section:       section,
	}
	if includeDossiers {
		ft.Dossiers = full.Dossiers
	}

	showAll := opts.AllMetrics || len(opts.RuleFilter) > 0
	showExamples := len(opts.RuleFilter) > 0
	for _, m := range full.Metrics {
		if !showAll && m.Status != forensic.VerdictFail && m.Status != forensic.VerdictWarn {
			continue
		}
		var chCounts map[int]int
		var examples []forensic.Hit
		if showExamples {
			chCounts = make(map[int]int)
			for _, ex := range m.Examples {
				chCounts[ex.ChapterIndex]++
			}
			examples = m.Examples
			if exampleLimit > 0 && len(examples) > exampleLimit {
				examples = examples[:exampleLimit]
			}
			if len(chCounts) == 0 {
				chCounts = nil
			}
		}
		ft.Metrics = append(ft.Metrics, ForensicMetricTriage{
			ID:            m.ID,
			Name:          m.Name,
			Status:        m.Status,
			Observed:      m.Observed,
			Ceiling:       m.Ceiling,
			Unit:          m.Unit,
			Direction:     m.Direction,
			Hits:          m.Hits,
			HitsToCeiling: m.HitsToCeiling,
			HitsToTarget:  m.HitsToTarget,
			ChapterCounts: chCounts,
			Examples:      examples,
		})
	}
	return ft, nil
}

func validForensicSection(s string) bool {
	switch s {
	case "openings", "weather", "ngrams", "motifs", "head-hops", "timeline":
		return true
	default:
		return false
	}
}

func buildAuditTriage(proj *storage.Project, opts TriageOptions) (AuditTriage, error) {
	g, err := bible.LoadGraph(proj)
	if err != nil {
		return AuditTriage{}, fmt.Errorf("edittools: load bible graph: %w", err)
	}
	chapters, err := proj.LoadAllChapters()
	if err != nil {
		return AuditTriage{}, fmt.Errorf("edittools: load chapters: %w", err)
	}
	minMentions := opts.AuditMinMentions
	if minMentions <= 0 {
		minMentions = defaultAuditMinMention
	}
	issues := linker.AuditManuscriptHygiene(g, chapters, minMentions)
	orphans := bible.OrphanNotes(g)

	includeSet := makeLowerSet(opts.AuditKinds)
	excludeSet := makeLowerSet(opts.AuditExcludeKinds)
	limit := opts.AuditLimit
	if limit == 0 {
		limit = defaultTriageAuditCap
	}

	grouped := make(map[string][]linker.HygieneIssue)
	for _, iss := range issues {
		kind := strings.ToLower(iss.Kind)
		if len(includeSet) > 0 && !includeSet[kind] {
			continue
		}
		if excludeSet[kind] {
			continue
		}
		grouped[iss.Kind] = append(grouped[iss.Kind], iss)
	}

	kinds := make([]string, 0, len(grouped))
	for k := range grouped {
		kinds = append(kinds, k)
	}
	slices.Sort(kinds)

	byKind := make([]AuditKindSummary, 0, len(kinds))
	totalFiltered := 0
	for _, k := range kinds {
		list := grouped[k]
		totalFiltered += len(list)
		samples := list
		// Keep uncarded_noun compact unless explicitly requested by --audit-kind.
		capLen := limit
		if k == "uncarded_noun" && len(includeSet) == 0 && capLen > defaultUncardedSampleCap {
			capLen = defaultUncardedSampleCap
		}
		if capLen > 0 && len(samples) > capLen {
			samples = samples[:capLen]
		}
		byKind = append(byKind, AuditKindSummary{
			Kind:    k,
			Count:   len(list),
			Samples: samples,
		})
	}

	orphanIDs := make([]string, 0, len(orphans))
	for _, n := range orphans {
		orphanIDs = append(orphanIDs, fmt.Sprintf("%s:%s (%s)", n.Type, n.ID, n.Title))
	}
	return AuditTriage{
		TotalIssues: totalFiltered,
		OrphanCount: len(orphans),
		Orphans:     orphanIDs,
		ByKind:      byKind,
	}, nil
}

func buildStatsTriage(proj *storage.Project, opts TriageOptions) (StatsTriage, error) {
	gran := opts.StatsGranularity
	if gran == "" || gran == stats.GranularityAll || gran == stats.GranularityNovel {
		gran = stats.GranularityChapter
	}
	rep, err := stats.ComputeGranularStats(proj, opts.StatsFramework)
	if err != nil {
		return StatsTriage{}, fmt.Errorf("edittools: compute stats: %w", err)
	}
	units := rep.SelectUnits(gran)
	rows := make([]StatsRow, 0, len(units))
	var outliers []string
	totalWords := 0

	for _, u := range units {
		totalWords += u.WordCount
		rows = append(rows, StatsRow{
			Index:       u.Index,
			ID:          u.ID,
			Title:       u.Title,
			Words:       u.WordCount,
			SharePct:    u.WordSharePct,
			DialoguePct: u.Stylometrics.DialogueRatioPct,
			AvgSent:     u.Stylometrics.SentenceLength.Avg,
			Burstiness:  u.Stylometrics.SentenceLength.Burstiness,
			MATTR100:    u.Stylometrics.MATTR100,
			EmDashes1K:  u.Stylometrics.EmDashesPer1K,
			VoiceDriftZ: u.VoiceDriftZ,
		})
		if math.Abs(u.VoiceDriftZ) >= driftOutlierThreshold {
			outliers = append(outliers, fmt.Sprintf("#%d %s (DriftZ=%.2f)", u.Index, u.Title, u.VoiceDriftZ))
		}
	}

	mean := 0.0
	cvPct := 0.0
	if len(rows) > 0 {
		mean = float64(totalWords) / float64(len(rows))
		if len(rows) >= minChaptersForCV && mean > 0 {
			var sumSq float64
			for _, r := range rows {
				d := float64(r.Words) - mean
				sumSq += d * d
			}
			cvPct = math.Sqrt(sumSq/float64(len(rows))) * pctMultiplier / mean
		}
	}

	return StatsTriage{
		Granularity:   gran,
		TotalWords:    totalWords,
		MeanWords:     mean,
		UnitCVPct:     cvPct,
		DriftOutliers: outliers,
		Rows:          rows,
	}, nil
}

func makeLowerSet(items []string) map[string]bool {
	out := make(map[string]bool)
	for _, raw := range items {
		for part := range strings.SplitSeq(raw, ",") {
			norm := strings.ToLower(strings.TrimSpace(part))
			if norm != "" {
				out[norm] = true
			}
		}
	}
	return out
}

// FormatTriageText renders a compact, scannable TriageReport.
func FormatTriageText(rep TriageReport) string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "# Triage — %s (view=%s)\n", rep.ProjectTitle, rep.View)
	if rep.Forensic != nil {
		writeForensicTriageText(&sb, *rep.Forensic)
	}
	if rep.Audit != nil {
		writeAuditTriageText(&sb, *rep.Audit)
	}
	if rep.Stats != nil {
		writeStatsTriageText(&sb, *rep.Stats)
	}
	return sb.String()
}

func writeForensicTriageText(sb *strings.Builder, ft ForensicTriage) {
	fmt.Fprintf(
		sb,
		"\n## Forensic: %s | words=%d ch=%d | fail=%d warn=%d pass=%d | hygiene=%t (anomalies=%d links=%d)\n",
		strings.ToUpper(string(ft.Verdict)),
		ft.WordCount,
		ft.ChapterCount,
		ft.FailingCount,
		ft.WarningCount,
		ft.PassingCount,
		ft.Hygiene.Passed,
		ft.Hygiene.SurfaceAnomalies,
		ft.Hygiene.LinkIssuesTotal,
	)
	for _, reason := range ft.GateReasons {
		fmt.Fprintf(sb, "  Gate: %s\n", reason)
	}
	if len(ft.Metrics) == 0 {
		sb.WriteString("  No failing or warning metrics.\n")
	} else {
		sb.WriteString("  STATUS  RULE                      OBSERVED  CEILING   HITS  CUT_CEIL  CUT_TGT\n")
		for _, m := range ft.Metrics {
			fmt.Fprintf(sb, "  %-6s  %-24s  %8.2f  %7.1f  %5d  %8d  %7d\n",
				strings.ToUpper(string(m.Status)), truncateRunes(m.ID, maxMetricIDWidth),
				m.Observed, m.Ceiling, m.Hits, m.HitsToCeiling, m.HitsToTarget)
			if len(m.ChapterCounts) > 0 {
				label := "by chapter"
				if len(m.Examples) < m.Hits {
					label = "sampled chapters"
				}
				fmt.Fprintf(sb, "    %s: %s\n", label, formatChapterCounts(m.ChapterCounts))
			}
			for _, ex := range m.Examples {
				fmt.Fprintf(sb, "    [ch%d:sc%d ¶%d] %q — %s\n",
					ex.ChapterIndex, ex.SceneNum, ex.ParaIdx, ex.Match, ex.Excerpt)
			}
		}
	}
	if len(ft.SceneHotspots) > 0 && ft.Section == "" {
		sb.WriteString("  Top hotspots:\n")
		for _, h := range ft.SceneHotspots {
			fmt.Fprintf(sb, "    ch%02d:sc%d (%dw) score=%d density=%.1f/1k\n",
				h.ChapterIndex, h.SceneNum, h.WordCount, h.Score, h.DensityPer1K)
		}
	}
	if ft.Section != "" && ft.Dossiers != nil {
		writeForensicSectionText(sb, ft.Section, ft.Dossiers)
	}
}

func formatChapterCounts(counts map[int]int) string {
	keys := make([]int, 0, len(counts))
	for k := range counts {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, fmt.Sprintf("ch%02d=%d", k, counts[k]))
	}
	return strings.Join(parts, ", ")
}

func writeForensicSectionText(sb *strings.Builder, section string, d *forensic.Dossiers) {
	fmt.Fprintf(sb, "\n### Dossier: %s\n", section)
	switch section {
	case "openings":
		oc := d.OpeningsClosings
		fmt.Fprintf(
			sb,
			"Weather openers: %.1f%% (%d/%d, cap %.0f%%) | adjacent repeats=%d\n",
			oc.WeatherOpeningPct,
			oc.WeatherOpeningCount,
			len(oc.Chapters),
			oc.MaxWeatherSharePct,
			len(oc.AdjacentRepeats),
		)
		for _, ch := range oc.Chapters {
			fmt.Fprintf(sb, "- Ch%02d [%s / %s]: %q ... %q\n",
				ch.ChapterIndex, ch.OpeningClass, ch.ClosingClass, ch.OpeningSentence, ch.ClosingSentence)
		}
	case "weather":
		w := d.Weather
		fmt.Fprintf(sb, "Status=%s | wet=%.1f%% dry=%.1f%% | dry-chapter wet leaks=%d\n",
			w.MonocultureStatus, w.WetChapterSharePct, w.DryContrastSharePct, w.TotalWetLeakCandidate)
		for _, ch := range w.Chapters {
			fmt.Fprintf(sb, "- Ch%02d (%s): %s (wet=%d dry=%d leaks=%d)\n",
				ch.ChapterIndex, ch.ChapterTitle, ch.Classification, ch.WetCount, ch.DryCount, len(ch.LeakCandidates))
		}
	case "ngrams":
		for _, h := range d.NGrams.EchoWatchlistHits {
			fmt.Fprintf(
				sb,
				"- [echo] %q x%d (%d ch): %s\n",
				h.Phrase,
				h.Count,
				h.ChapterCount,
				strings.Join(h.Locations, ", "),
			)
		}
		for _, h := range d.NGrams.TopTrigrams {
			fmt.Fprintf(sb, "- [3g] %q x%d (%d ch)\n", h.Phrase, h.Count, h.ChapterCount)
		}
	case "motifs":
		for _, m := range d.Motifs.BibleMotifs {
			fmt.Fprintf(sb, "- [bible] %q total=%d ch=%d midBook=%d flagged=%t\n",
				m.Label, m.TotalCount, m.ChapterCount, m.MidBookCount, m.Flagged)
		}
		for _, m := range d.Motifs.AutoLemmas {
			fmt.Fprintf(sb, "- [auto] %q total=%d ch=%d midBook=%d flagged=%t\n",
				m.Label, m.TotalCount, m.ChapterCount, m.MidBookCount, m.Flagged)
		}
	case "head-hops":
		fmt.Fprintf(sb, "Potential POV head-hops: %d\n", len(d.POVHeadHops))
		for _, h := range d.POVHeadHops {
			fmt.Fprintf(sb, "- sc%d ¶%d (POV=%s, other=%s + %q): %s\n",
				h.SceneNum, h.ParaIdx, h.POVCharacter, h.OtherCharacter, h.Verb, h.Excerpt)
		}
	case "timeline":
		fmt.Fprintf(sb, "Timeline mentions: %d\n", d.Timeline.TotalExtracted)
		for _, m := range d.Timeline.Mentions {
			fmt.Fprintf(sb, "- ch%02d:sc%d [%s] %q — %s\n", m.ChapterIndex, m.SceneNum, m.Kind, m.Match, m.Excerpt)
		}
	}
}

func writeAuditTriageText(sb *strings.Builder, at AuditTriage) {
	fmt.Fprintf(sb, "\n## Audit: issues=%d | orphans=%d\n", at.TotalIssues, at.OrphanCount)
	for _, g := range at.ByKind {
		fmt.Fprintf(sb, "- %s: %d\n", g.Kind, g.Count)
		for _, s := range g.Samples {
			fmt.Fprintf(sb, "    %s: %q\n", s.Location, s.Surface)
		}
		if len(g.Samples) < g.Count {
			fmt.Fprintf(sb, "    ... +%d more (use --audit-kind %s --audit-limit -1 to see all)\n",
				g.Count-len(g.Samples), g.Kind)
		}
	}
	if len(at.Orphans) > 0 {
		fmt.Fprintf(sb, "- Orphan notes (%d): %s\n", at.OrphanCount, strings.Join(at.Orphans, ", "))
	}
}

func writeStatsTriageText(sb *strings.Builder, st StatsTriage) {
	fmt.Fprintf(sb, "\n## Stats (%s): total=%dw | mean=%.0fw | CV=%.1f%%\n",
		st.Granularity, st.TotalWords, st.MeanWords, st.UnitCVPct)
	sb.WriteString("  #   TITLE                       WORDS  SHARE  DIAL%  AVGSNT  BURST  MATTR  EMD/1K  DRIFTZ\n")
	for _, r := range st.Rows {
		fmt.Fprintf(sb, "  %2d  %-26s  %5d  %4.1f%%  %4.1f%%  %6.1f  %5.3f  %5.3f  %6.2f  %6.2f\n",
			r.Index, truncateRunes(r.Title, maxTriageTitleWidth),
			r.Words, r.SharePct, r.DialoguePct, r.AvgSent, r.Burstiness, r.MATTR100, r.EmDashes1K, r.VoiceDriftZ)
	}
	if len(st.DriftOutliers) > 0 {
		fmt.Fprintf(sb, "  Voice drift outliers (|Z|>=%.1f): %s\n",
			driftOutlierThreshold, strings.Join(st.DriftOutliers, ", "))
	}
}
