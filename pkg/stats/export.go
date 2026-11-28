package stats

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

// FormatUnits serializes UnitStats rows into json, csv, tsv, or ndjson for
// spreadsheets, pandas, R, Vega-Lite, or other external graphing pipelines.
func FormatUnits(units []UnitStats, format string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(format)) {
	case "", "json":
		raw, err := json.MarshalIndent(units, "", "  ")
		return string(raw) + "\n", err
	case "ndjson", "jsonl":
		return encodeNDJSON(units)
	case "csv":
		return writeUnitsDelimited(units, ',')
	case "tsv":
		return writeUnitsDelimited(units, '\t')
	default:
		return "", fmt.Errorf("stats: unsupported export format %q (want json|csv|tsv|ndjson)", format)
	}
}

// FormatDeltas serializes MetricDelta rows into json, csv, tsv, or ndjson.
func FormatDeltas(deltas []MetricDelta, format string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(format)) {
	case "", "json":
		raw, err := json.MarshalIndent(deltas, "", "  ")
		return string(raw) + "\n", err
	case "ndjson", "jsonl":
		return encodeNDJSON(deltas)
	case "csv":
		return writeDeltasDelimited(deltas, ',')
	case "tsv":
		return writeDeltasDelimited(deltas, '\t')
	default:
		return "", fmt.Errorf("stats: unsupported export format %q (want json|csv|tsv|ndjson)", format)
	}
}

func encodeNDJSON[T any](items []T) (string, error) {
	var sb strings.Builder
	for _, it := range items {
		line, err := json.Marshal(it)
		if err != nil {
			return "", err
		}
		sb.Write(line)
		sb.WriteByte('\n')
	}
	return sb.String(), nil
}

func writeUnitsDelimited(units []UnitStats, comma rune) (string, error) {
	var buf bytes.Buffer
	w := csv.NewWriter(&buf)
	w.Comma = comma

	header := []string{
		"granularity", "index", "id", "title", "parent_id",
		"word_count", "word_share_pct", "sentence_count", "paragraph_count",
		"avg_sentence_len", "median_sentence_len", "burstiness", "voice_drift_z",
		"dialogue_ratio_pct", "ttr", "mattr_100", "contraction_rate_pct",
		"em_dashes_per_1k", "flesch_reading_ease", "fk_grade", "gunning_fog",
		"reading_time_min",
		"human_words", "ai_words", "human_edited_ai_words", "ai_share_pct",
	}
	if err := w.Write(header); err != nil {
		return "", err
	}
	for _, u := range units {
		row := []string{
			string(u.Granularity),
			strconv.Itoa(u.Index),
			u.ID,
			u.Title,
			u.ParentID,
			strconv.Itoa(u.WordCount),
			formatFloat(u.WordSharePct),
			strconv.Itoa(u.Stylometrics.SentenceCount),
			strconv.Itoa(u.Stylometrics.ParagraphCount),
			formatFloat(u.Stylometrics.SentenceLength.Avg),
			formatFloat(u.Stylometrics.SentenceLength.Median),
			formatFloat(u.Stylometrics.SentenceLength.Burstiness),
			formatFloat(u.VoiceDriftZ),
			formatFloat(u.Stylometrics.DialogueRatioPct),
			formatFloat(u.Stylometrics.TTR),
			formatFloat(u.Stylometrics.MATTR100),
			formatFloat(u.Stylometrics.ContractionRatePct),
			formatFloat(u.Stylometrics.EmDashesPer1K),
			formatFloat(u.Readability.FleschReadingEase),
			formatFloat(u.Readability.FleschKincaidGrade),
			formatFloat(u.Readability.GunningFog),
			formatFloat(u.Readability.ReadingTimeMinutes),
			strconv.Itoa(u.Attribution.HumanWords),
			strconv.Itoa(u.Attribution.AIWords),
			strconv.Itoa(u.Attribution.HumanEditedAIWords),
			formatFloat(u.Attribution.AISharePct),
		}
		if err := w.Write(row); err != nil {
			return "", err
		}
	}
	w.Flush()
	return buf.String(), w.Error()
}

func writeDeltasDelimited(deltas []MetricDelta, comma rune) (string, error) {
	var buf bytes.Buffer
	w := csv.NewWriter(&buf)
	w.Comma = comma

	header := []string{
		"from_id", "from_title", "to_id", "to_title",
		"from_words", "to_words", "word_count_delta",
		"avg_sent_len_delta", "burstiness_delta", "mattr_delta",
		"dialogue_delta_pct", "flesch_ease_delta", "fk_grade_delta",
		"em_dashes_per_1k_delta",
	}
	if err := w.Write(header); err != nil {
		return "", err
	}
	for _, d := range deltas {
		row := []string{
			d.FromID,
			d.FromTitle,
			d.ToID,
			d.ToTitle,
			strconv.Itoa(d.FromWords),
			strconv.Itoa(d.ToWords),
			strconv.Itoa(d.WordCountDelta),
			formatFloat(d.AvgSentLenDelta),
			formatFloat(d.BurstinessDelta),
			formatFloat(d.MATTRDelta),
			formatFloat(d.DialogueDeltaPct),
			formatFloat(d.FleschEaseDelta),
			formatFloat(d.FKGradeDelta),
			formatFloat(d.EmDashesPer1KDiff),
		}
		if err := w.Write(row); err != nil {
			return "", err
		}
	}
	w.Flush()
	return buf.String(), w.Error()
}

func formatFloat(v float64) string {
	return strconv.FormatFloat(v, 'f', -1, 64)
}
