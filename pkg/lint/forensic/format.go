package forensic

import (
	"fmt"
	"slices"
	"strings"
)

const (
	textTopNGramsPreview  = 10
	textTopHotspotsLimit  = 8
	textTopTimelineLimit  = 15
	textTopExamplesPerMet = 3
)

// FormatText renders a scannable terminal/Markdown scorecard suitable for human editors.
func FormatText(rep Report) string {
	var sb strings.Builder

	fmt.Fprintf(&sb, "# Forensic Prose Audit — %s\n", rep.ProjectTitle)
	fmt.Fprintf(
		&sb,
		"Verdict: %s | Lang: %s (stemmer=%s) | Words: %d | Chapters: %d | Scenes: %d\n",
		strings.ToUpper(string(rep.Verdict)),
		rep.Language,
		rep.Stemmer,
		rep.WordCount,
		rep.ChapterCount,
		rep.SceneCount,
	)
	fmt.Fprintf(
		&sb,
		"Metrics: fail=%d warn=%d pass=%d skipped=%d | Hygiene: passed=%t (anomalies=%d quotes=%s links=%d orphans=%d)\n",
		rep.FailingCount,
		rep.WarningCount,
		rep.PassingCount,
		rep.SkippedCount,
		rep.Hygiene.Passed,
		rep.Hygiene.SurfaceAnomalies,
		rep.Hygiene.QuoteStyle,
		rep.Hygiene.LinkIssuesTotal,
		rep.Hygiene.OrphanNotesCount,
	)
	if rep.LowSampleWarning {
		sb.WriteString("Note: Manuscript has <1,000 words; per-10k rates may be noisy on short excerpts.\n")
	}
	if len(rep.GateReasons) > 0 {
		sb.WriteString("\n## Gate Blockers / Warnings\n")
		for _, r := range rep.GateReasons {
			fmt.Fprintf(&sb, "- %s\n", r)
		}
	}

	writeMetricsSection(&sb, rep.Metrics)
	writeHotspotsSection(&sb, rep.SceneHotspots, rep.ParagraphHotspots)
	writeExemptionsSection(&sb, rep.ExemptedHits)
	if rep.Dossiers != nil {
		writeDossiersSection(&sb, rep.Dossiers)
	}
	if len(rep.SemanticChecklist) > 0 {
		sb.WriteString("\n## Remaining Semantic Checks (Human / AI Judgment)\n")
		for _, item := range rep.SemanticChecklist {
			fmt.Fprintf(&sb, "- [ ] %s\n", item)
		}
	}
	return sb.String()
}

func writeMetricsSection(sb *strings.Builder, metrics []MetricResult) {
	if len(metrics) == 0 {
		return
	}
	sb.WriteString("\n## Quantitative Ceilings\n")
	for _, m := range metrics {
		fmt.Fprintf(
			sb,
			"- [%s] %s (%s): %s (hits=%d%s)\n",
			strings.ToUpper(string(m.Status)),
			m.Name,
			m.ID,
			formatObservedBounds(m),
			m.Hits,
			formatBudgetSuffix(m),
		)
		if m.Status == VerdictFail || m.Status == VerdictWarn {
			fmt.Fprintf(sb, "    Why: %s\n    Fix: %s\n", m.Why, m.Guidance)
			for i, ex := range m.Examples {
				if i >= textTopExamplesPerMet {
					break
				}
				fmt.Fprintf(sb, "    ex [ch%d:sc%d ¶%d] %q — %s\n",
					ex.ChapterIndex, ex.SceneNum, ex.ParaIdx, ex.Match, ex.Excerpt)
			}
		} else if m.Note != "" {
			fmt.Fprintf(sb, "    Note: %s\n", m.Note)
		}
	}
}

func formatObservedBounds(m MetricResult) string {
	unitSuffix := "/10k"
	if m.Unit == UnitPct || m.Unit == UnitCVPct {
		unitSuffix = "%"
	}
	switch m.Direction {
	case DirectionMin:
		return fmt.Sprintf("%.2f%s vs ceiling ≥%.1f%s (target ≥%.1f%s)",
			m.Observed, unitSuffix, m.Ceiling, unitSuffix, m.Target, unitSuffix)
	case DirectionRange:
		return fmt.Sprintf("%.2f%s vs ceiling ≤%.1f%s (target %.0f–%.0f%s)",
			m.Observed, unitSuffix, m.Ceiling, unitSuffix, m.TargetMin, m.TargetMax, unitSuffix)
	case DirectionMax:
		return fmt.Sprintf("%.2f%s vs ceiling ≤%.1f%s (target ≤%.1f%s)",
			m.Observed, unitSuffix, m.Ceiling, unitSuffix, m.Target, unitSuffix)
	default:
		return fmt.Sprintf("%.2f%s", m.Observed, unitSuffix)
	}
}

func formatBudgetSuffix(m MetricResult) string {
	var parts []string
	if m.HitsToCeiling > 0 {
		parts = append(parts, fmt.Sprintf("cut ≥%d for ceiling", m.HitsToCeiling))
	}
	if m.HitsToTarget > 0 {
		parts = append(parts, fmt.Sprintf("cut ≥%d for target", m.HitsToTarget))
	}
	if m.ExtraContextCnt > 0 {
		parts = append(parts, fmt.Sprintf("extra-context=%d", m.ExtraContextCnt))
	}
	if m.ExemptedHits > 0 {
		parts = append(parts, fmt.Sprintf("exempted=%d", m.ExemptedHits))
	}
	if len(parts) == 0 {
		return ""
	}
	return "; " + strings.Join(parts, ", ")
}

func writeHotspotsSection(sb *strings.Builder, scenes []SceneHotspot, paras []ParagraphHotspot) {
	if len(scenes) > 0 {
		sb.WriteString("\n## Top Scene Hotspots\n")
		for i, sc := range scenes {
			if i >= textTopHotspotsLimit {
				break
			}
			fmt.Fprintf(sb, "- ch%d:sc%d (%s, %dw) score=%d (%.1f/1k): %s\n",
				sc.ChapterIndex, sc.SceneNum, sc.SceneTitle, sc.WordCount,
				sc.Score, sc.DensityPer1K, formatRuleCounts(sc.RuleCounts))
		}
	}
	if len(paras) > 0 {
		sb.WriteString("\n## Top Paragraph Hotspots\n")
		for i, p := range paras {
			if i >= textTopHotspotsLimit {
				break
			}
			fmt.Fprintf(sb, "- ch%d:sc%d ¶%d (score=%d, rules=%s): %s\n",
				p.ChapterIndex, p.SceneNum, p.ParaIdx, p.Score,
				strings.Join(p.Rules, ","), p.Excerpt)
		}
	}
}

func formatRuleCounts(counts map[string]int) string {
	keys := make([]string, 0, len(counts))
	for k := range counts {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, fmt.Sprintf("%s=%d", k, counts[k]))
	}
	return strings.Join(parts, ", ")
}

func writeExemptionsSection(sb *strings.Builder, exemptions []ExemptedRecord) {
	if len(exemptions) == 0 {
		return
	}
	sb.WriteString("\n## Justified Scene Exemptions\n")
	for _, ex := range exemptions {
		fmt.Fprintf(sb, "- sc%d (%s) rules=[%s] exemptedHits=%d — %s\n",
			ex.SceneNum, ex.SceneID, strings.Join(ex.Rules, ","), ex.HitCount, ex.Reason)
	}
}

func writeDossiersSection(sb *strings.Builder, d *Dossiers) {
	sb.WriteString("\n## Qualitative Dossiers\n")

	oc := d.OpeningsClosings
	fmt.Fprintf(
		sb,
		"- Openings/Closings: %d chapters | weather/atmosphere openers=%.1f%% (%d/%d, cap %.0f%%) | adjacent repeats=%d\n",
		len(oc.Chapters),
		oc.WeatherOpeningPct,
		oc.WeatherOpeningCount,
		len(oc.Chapters),
		oc.MaxWeatherSharePct,
		len(oc.AdjacentRepeats),
	)
	for _, ch := range oc.Chapters {
		fmt.Fprintf(sb, "    Ch%d [%s / %s]: %q ... %q\n",
			ch.ChapterIndex, ch.OpeningClass, ch.ClosingClass, ch.OpeningSentence, ch.ClosingSentence)
	}

	w := d.Weather
	fmt.Fprintf(
		sb,
		"- Weather Map: status=%s | wet chapters=%.1f%% | dry contrast=%.1f%% | dry-chapter wet leaks=%d\n",
		w.MonocultureStatus, w.WetChapterSharePct, w.DryContrastSharePct, w.TotalWetLeakCandidate,
	)

	if len(d.NGrams.EchoWatchlistHits) > 0 {
		sb.WriteString("- Echo Watchlist Hits:\n")
		for i, h := range d.NGrams.EchoWatchlistHits {
			if i >= textTopNGramsPreview {
				break
			}
			fmt.Fprintf(
				sb,
				"    %q x%d (%d ch): %s\n",
				h.Phrase,
				h.Count,
				h.ChapterCount,
				strings.Join(h.Locations, ", "),
			)
		}
	}
	if len(d.NGrams.TopBigrams) > 0 || len(d.NGrams.TopTrigrams) > 0 {
		fmt.Fprintf(sb, "- Top Content N-Grams: %d bigrams, %d trigrams (top samples):\n",
			len(d.NGrams.TopBigrams), len(d.NGrams.TopTrigrams))
		for i, h := range d.NGrams.TopBigrams {
			if i >= textTopNGramsPreview/2 {
				break
			}
			fmt.Fprintf(sb, "    2g %q x%d (%d ch)\n", h.Phrase, h.Count, h.ChapterCount)
		}
		for i, h := range d.NGrams.TopTrigrams {
			if i >= textTopNGramsPreview/2 {
				break
			}
			fmt.Fprintf(sb, "    3g %q x%d (%d ch)\n", h.Phrase, h.Count, h.ChapterCount)
		}
	}

	writeMotifsAndSeamsSummary(sb, d)
}

func writeMotifsAndSeamsSummary(sb *strings.Builder, d *Dossiers) {
	if len(d.Motifs.BibleMotifs)+len(d.Motifs.CustomMotifs)+len(d.Motifs.AutoLemmas) > 0 {
		fmt.Fprintf(sb, "- Motifs: bible=%d custom=%d auto-recurring=%d\n",
			len(d.Motifs.BibleMotifs), len(d.Motifs.CustomMotifs), len(d.Motifs.AutoLemmas))
		for i, m := range d.Motifs.AutoLemmas {
			if i >= textTopNGramsPreview/2 {
				break
			}
			fmt.Fprintf(sb, "    [%s] %q total=%d ch=%d midBook=%d\n",
				m.Source, m.Label, m.TotalCount, m.ChapterCount, m.MidBookCount)
		}
	}
	if len(d.POVHeadHops) > 0 {
		fmt.Fprintf(sb, "- Potential POV Head-Hops: %d\n", len(d.POVHeadHops))
		for i, h := range d.POVHeadHops {
			if i >= textTopHotspotsLimit {
				break
			}
			fmt.Fprintf(sb, "    sc%d ¶%d (POV=%s, other=%s + %q): %s\n",
				h.SceneNum, h.ParaIdx, h.POVCharacter, h.OtherCharacter, h.Verb, h.Excerpt)
		}
	}
	if d.Timeline.TotalExtracted > 0 {
		fmt.Fprintf(sb, "- Timeline/Date/Age Mentions: %d extracted\n", d.Timeline.TotalExtracted)
		for i, m := range d.Timeline.Mentions {
			if i >= textTopTimelineLimit {
				break
			}
			fmt.Fprintf(sb, "    ch%d:sc%d [%s] %q\n", m.ChapterIndex, m.SceneNum, m.Kind, m.Match)
		}
	}
}
