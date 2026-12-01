package lint

import (
	"fmt"
	"math"
	"regexp"
	"slices"
	"strings"

	"github.com/darkliquid/novel/pkg/storage"
)

const (
	minBurstinessSentences     = 6
	lowBurstinessCVThreshold   = 0.35
	minUniformParagraphs       = 4
	uniformParagraphCVThresh   = 0.25
	highEmDashPer1K            = 12.0
	highParticipialPer1K       = 10.0
	minNGramRepeatCount        = 3
	maxRepeatedNGrams          = 8
	ngramWindow                = 3
	maxHotspots                = 8
	hotspotExcerptMaxRunes     = 90
	hotspotMedScore            = 3
	hotspotHighScore           = 5
	overallHighScore           = 5
	overallMedScore            = 2
	paraMinWordsForRhythm      = 40
	paraMinSentencesForRhythm  = 4
	paraHighEmDashes           = 3
	paraHighParticipials       = 2
	weightSurfaceAnomaly       = 3
	weightHighEmDash           = 2
	weightHighParticipial      = 2
	weightLowBurstiness        = 2
	weightUniformParagraphs    = 1
	weightRepeatedNGramCluster = 1
	weightAIPatternBase        = 2
	maxExtraAIPatternBonus     = 2
	minSamplesForCV            = 2
)

var (
	emDashRe          = regexp.MustCompile(`—|--`)
	participialTailRe = regexp.MustCompile(`,\s+[a-z]{3,}ing\b[^.!?\n]{0,80}[.!?…]`)
	paraSplitRe       = regexp.MustCompile(`\n\s*\n+`)
)

// FingerprintHotspot pinpoints a paragraph exhibiting multiple surface or
// stylometric AI-fingerprint signals that benefits from syntactic rewriting.
type FingerprintHotspot struct {
	ParagraphIndex int      `json:"paragraphIndex"`
	RiskLevel      string   `json:"riskLevel"` // medium | high
	Score          int      `json:"score"`
	Signals        []string `json:"signals"`
	Excerpt        string   `json:"excerpt"`
}

// FingerprintReport summarizes deterministic surface-watermark and
// stylometric/statistical-fingerprint signals to guide human or agent revision.
type FingerprintReport struct {
	RiskLevel             string                    `json:"riskLevel"` // low | medium | high
	SurfaceAnomalies      storage.TextAnomalyReport `json:"surfaceAnomalies"`
	SentenceLengthCV      float64                   `json:"sentenceLengthCv"`
	LowBurstiness         bool                      `json:"lowBurstiness,omitempty"`
	ParagraphLengthCV     float64                   `json:"paragraphLengthCv,omitempty"`
	UniformParagraphs     bool                      `json:"uniformParagraphs,omitempty"`
	EmDashesPer1K         float64                   `json:"emDashesPer1k"`
	ParticipialTailsPer1K float64                   `json:"participialTailsPer1k"`
	RepeatedNGrams        []WordCountHit            `json:"repeatedNGrams,omitempty"`
	Hotspots              []FingerprintHotspot      `json:"hotspots,omitempty"`
	Guidance              []string                  `json:"guidance,omitempty"`
}

func analyzeFingerprint(rawPlain, narrative string, aiHits []AIPatternHit) *FingerprintReport {
	surface := storage.InspectTextAnomalies(rawPlain)
	words := wordRe.FindAllString(narrative, -1)
	wc := max(len(words), 1)

	sentLens := sentenceWordLengths(narrative)
	sentCV := round2(coeffOfVariation(sentLens))
	lowBurst := len(sentLens) >= minBurstinessSentences && sentCV < lowBurstinessCVThreshold

	paras := splitNonEmptyParagraphs(rawPlain)
	paraLens := make([]int, 0, len(paras))
	for _, p := range paras {
		paraLens = append(paraLens, len(wordRe.FindAllString(p, -1)))
	}
	paraCV := round2(coeffOfVariation(paraLens))
	uniformParas := len(paraLens) >= minUniformParagraphs && paraCV < uniformParagraphCVThresh

	emDashes := len(emDashRe.FindAllString(narrative, -1))
	emPer1K := round2(float64(emDashes) * per1KScale / float64(wc))

	participials := len(participialTailRe.FindAllString(narrative, -1))
	partPer1K := round2(float64(participials) * per1KScale / float64(wc))

	ngrams := computeRepeatedTrigrams(words)
	hotspots := scoreParagraphHotspots(paras)

	rep := &FingerprintReport{
		SurfaceAnomalies:      surface,
		SentenceLengthCV:      sentCV,
		LowBurstiness:         lowBurst,
		ParagraphLengthCV:     paraCV,
		UniformParagraphs:     uniformParas,
		EmDashesPer1K:         emPer1K,
		ParticipialTailsPer1K: partPer1K,
		RepeatedNGrams:        ngrams,
		Hotspots:              hotspots,
	}
	rep.RiskLevel, rep.Guidance = classifyFingerprintRisk(rep, aiHits)
	return rep
}

func classifyFingerprintRisk(rep *FingerprintReport, aiHits []AIPatternHit) (string, []string) {
	score := 0
	var guidance []string

	if rep.SurfaceAnomalies.Total > 0 {
		score += weightSurfaceAnomaly
		guidance = append(guidance, fmt.Sprintf(
			"Surface Unicode/whitespace anomalies detected (%d): re-save or run `novel clean` to strip invisible watermarks, anomalous spaces, and homoglyphs.",
			rep.SurfaceAnomalies.Total,
		))
	}
	if rep.LowBurstiness {
		score += weightLowBurstiness
		guidance = append(guidance, fmt.Sprintf(
			"Sentence-length rhythm is overly uniform (CV=%.2f < %.2f): vary sentence lengths by mixing short beats with longer complex clauses.",
			rep.SentenceLengthCV,
			lowBurstinessCVThreshold,
		))
	}
	if rep.UniformParagraphs {
		score += weightUniformParagraphs
		guidance = append(guidance, fmt.Sprintf(
			"Paragraph lengths are overly uniform (CV=%.2f < %.2f): break or combine paragraphs to disrupt mechanical pacing.",
			rep.ParagraphLengthCV,
			uniformParagraphCVThresh,
		))
	}
	if rep.EmDashesPer1K > highEmDashPer1K {
		score += weightHighEmDash
		guidance = append(guidance, fmt.Sprintf(
			"High em-dash density (%.1f/1k words): replace excess em-dashes with periods, commas, or restructured clauses.",
			rep.EmDashesPer1K,
		))
	}
	if rep.ParticipialTailsPer1K > highParticipialPer1K {
		score += weightHighParticipial
		guidance = append(guidance, fmt.Sprintf(
			"Frequent trailing participial clauses (%.1f/1k words, e.g. ', sending...'): rewrite tails as concrete finite verbs or separate sentences.",
			rep.ParticipialTailsPer1K,
		))
	}
	if len(rep.RepeatedNGrams) > 0 {
		score += weightRepeatedNGramCluster
		guidance = append(
			guidance,
			"Repeated 3-word phrase clusters found: vary recurring phrasing and syntactic cadence.",
		)
	}
	if len(aiHits) > 0 {
		score += weightAIPatternBase
		guidance = append(
			guidance,
			"AI structural/vocabulary tells detected: perform deep syntactic rewriting (clause reordering and concrete sensory detail) rather than single-word synonym swaps to break statistical n-gram fingerprints.",
		)
	}

	switch {
	case score >= overallHighScore:
		return "high", guidance
	case score >= overallMedScore:
		return "medium", guidance
	default:
		return "low", guidance
	}
}

func scoreParagraphHotspots(paras []string) []FingerprintHotspot {
	var hotspots []FingerprintHotspot
	for idx, p := range paras {
		score, signals := scoreSingleParagraph(p)
		if score < hotspotMedScore {
			continue
		}
		level := "medium"
		if score >= hotspotHighScore {
			level = "high"
		}
		hotspots = append(hotspots, FingerprintHotspot{
			ParagraphIndex: idx,
			RiskLevel:      level,
			Score:          score,
			Signals:        signals,
			Excerpt:        truncateExcerpt(p, hotspotExcerptMaxRunes),
		})
	}
	slices.SortFunc(hotspots, func(a, b FingerprintHotspot) int {
		if b.Score != a.Score {
			return b.Score - a.Score
		}
		return a.ParagraphIndex - b.ParagraphIndex
	})
	if len(hotspots) > maxHotspots {
		return hotspots[:maxHotspots]
	}
	return hotspots
}

func scoreSingleParagraph(p string) (int, []string) {
	score := 0
	var signals []string

	if an := storage.InspectTextAnomalies(p); an.Total > 0 {
		score += weightSurfaceAnomaly
		signals = append(signals, "surface_anomalies")
	}

	narr := MaskDialogueKeepOffsets(p)
	if hits := computeAIHits(narr); len(hits) > 0 {
		score += weightAIPatternBase + min(len(hits)-1, maxExtraAIPatternBonus)
		signals = append(signals, "ai_patterns")
	}
	if len(emDashRe.FindAllString(narr, -1)) >= paraHighEmDashes {
		score += weightHighEmDash
		signals = append(signals, "em_dash_density")
	}
	if len(participialTailRe.FindAllString(narr, -1)) >= paraHighParticipials {
		score += weightHighParticipial
		signals = append(signals, "participial_tails")
	}

	words := wordRe.FindAllString(narr, -1)
	if len(words) >= paraMinWordsForRhythm {
		sLens := sentenceWordLengths(narr)
		if len(sLens) >= paraMinSentencesForRhythm && coeffOfVariation(sLens) < lowBurstinessCVThreshold {
			score += weightLowBurstiness
			signals = append(signals, "uniform_sentence_rhythm")
		}
	}
	return score, signals
}

func splitNonEmptyParagraphs(plain string) []string {
	raw := paraSplitRe.Split(strings.TrimSpace(plain), -1)
	out := make([]string, 0, len(raw))
	for _, p := range raw {
		p = strings.TrimSpace(p)
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

func sentenceWordLengths(text string) []int {
	collapsed := strings.Join(strings.Fields(text), " ")
	if collapsed == "" {
		return nil
	}
	parts := sentenceSplitRe.Split(collapsed, -1)
	lens := make([]int, 0, len(parts))
	for _, part := range parts {
		wc := len(wordRe.FindAllString(part, -1))
		if wc > 0 {
			lens = append(lens, wc)
		}
	}
	return lens
}

func coeffOfVariation(nums []int) float64 {
	if len(nums) < minSamplesForCV {
		return 0
	}
	sum := 0.0
	for _, n := range nums {
		sum += float64(n)
	}
	mean := sum / float64(len(nums))
	if mean == 0 {
		return 0
	}
	varSq := 0.0
	for _, n := range nums {
		d := float64(n) - mean
		varSq += d * d
	}
	return math.Sqrt(varSq/float64(len(nums))) / mean
}

func computeRepeatedTrigrams(words []string) []WordCountHit {
	if len(words) < ngramWindow {
		return nil
	}
	lower := make([]string, len(words))
	for i, w := range words {
		lower[i] = strings.ToLower(w)
	}
	counts := make(map[string]int)
	for i := 0; i <= len(lower)-ngramWindow; i++ {
		if stopwords[lower[i]] && stopwords[lower[i+1]] && stopwords[lower[i+2]] {
			continue
		}
		tri := lower[i] + " " + lower[i+1] + " " + lower[i+2]
		counts[tri]++
	}
	var hits []WordCountHit
	for phrase, c := range counts {
		if c >= minNGramRepeatCount {
			hits = append(hits, WordCountHit{Word: phrase, Count: c})
		}
	}
	slices.SortFunc(hits, func(a, b WordCountHit) int {
		if b.Count != a.Count {
			return b.Count - a.Count
		}
		return strings.Compare(a.Word, b.Word)
	})
	if len(hits) > maxRepeatedNGrams {
		return hits[:maxRepeatedNGrams]
	}
	return hits
}

func truncateExcerpt(s string, maxRunes int) string {
	s = strings.Join(strings.Fields(s), " ")
	runes := []rune(s)
	if len(runes) <= maxRunes {
		return s
	}
	return string(runes[:maxRunes-1]) + "…"
}

func round2(v float64) float64 {
	return math.Round(v*roundFactor) / roundFactor
}
