package forensic

import (
	"math"
	"regexp"
	"slices"
	"strings"
)

const (
	per10KScale            = 10000.0
	per1KScale             = 1000.0
	pctScale               = 100.0
	round2Scale            = 100.0
	characterLookbackCount = 3
	minChaptersForCV       = 3
	defaultMaxExamples     = 8
	filteredMaxExamples    = 50
	maxTopScenesPerMetric  = 8
)

type ruleScanOutcome struct {
	hits            []Hit
	extraContextCnt int
	exemptedHits    int
	nonExemptWords  int
}

func evaluateRule(
	pack *CompiledPack,
	rule CompiledRule,
	ms *preparedManuscript,
	exempt *exemptionIndex,
	maxExamples int,
) (MetricResult, []Hit) {
	if rule.Def.Kind == KindMetric {
		return evaluateMetricRule(pack, rule, ms, exempt)
	}

	outcome := scanStandardRule(pack, rule, ms, exempt)
	denom := max(outcome.nonExemptWords, 1)
	observed := round2(float64(len(outcome.hits)) * per10KScale / float64(denom))
	status := classifyVerdict(rule.Def, observed)
	toCeiling, toTarget := computeRateCutBudget(rule.Def, len(outcome.hits), outcome.nonExemptWords)

	return MetricResult{
		ID:              rule.Def.ID,
		Name:            rule.Def.Name,
		Category:        rule.Def.Category,
		Scope:           rule.Def.Scope,
		Unit:            rule.Def.Unit,
		Direction:       rule.Def.Direction,
		Status:          status,
		Observed:        observed,
		Ceiling:         rule.Def.Ceiling,
		Target:          rule.Def.Target,
		TargetMin:       rule.Def.TargetMin,
		TargetMax:       rule.Def.TargetMax,
		Hits:            len(outcome.hits),
		ExtraContextCnt: outcome.extraContextCnt,
		ExemptedHits:    outcome.exemptedHits,
		HitsToCeiling:   toCeiling,
		HitsToTarget:    toTarget,
		Why:             rule.Def.Why,
		Guidance:        rule.Def.Guidance,
		Examples:        selectRepresentativeHits(outcome.hits, maxExamples),
	}, outcome.hits
}

func scanStandardRule(
	pack *CompiledPack,
	rule CompiledRule,
	ms *preparedManuscript,
	exempt *exemptionIndex,
) ruleScanOutcome {
	var out ruleScanOutcome
	for chIdx := range ms.chapters {
		ch := &ms.chapters[chIdx]
		for scIdx := range ch.scenes {
			scanSceneForRule(pack, rule, &ch.scenes[scIdx], exempt, &out)
		}
	}
	return out
}

func scanSceneForRule(
	pack *CompiledPack,
	rule CompiledRule,
	sc *preparedScene,
	exempt *exemptionIndex,
	out *ruleScanOutcome,
) {
	exIdx, isExempt := exempt.match(sc, rule.Def.ID)
	if !isExempt {
		out.nonExemptWords += sc.wordCount
	}
	for pIdx := range sc.paras {
		pHits := matchRuleInParagraph(pack, rule, &sc.paras[pIdx])
		if len(pHits) == 0 {
			continue
		}
		if isExempt {
			out.exemptedHits += len(pHits)
			exempt.recordHits(exIdx, sc, len(pHits))
			continue
		}
		for _, h := range pHits {
			if h.ExtraContext {
				out.extraContextCnt++
			}
		}
		out.hits = append(out.hits, pHits...)
	}
}

func matchRuleInParagraph(pack *CompiledPack, rule CompiledRule, p *preparedPara) []Hit {
	targetText, skip := selectScopeText(rule.Def.Scope, p)
	if skip || strings.TrimSpace(targetText) == "" {
		return nil
	}

	maskedText := applyExcludePatterns(targetText, rule.ExcludePatterns)
	var hits []Hit
	var occupied []ByteSpan

	if rule.Def.Kind == KindLexicon {
		lexHits, lexSpans := matchLexiconInParagraph(pack, rule, p, maskedText)
		hits = append(hits, lexHits...)
		occupied = append(occupied, lexSpans...)
	}
	if len(rule.Patterns) > 0 {
		patHits := matchRegexPatternsInParagraph(pack, rule, p, maskedText, occupied)
		hits = append(hits, patHits...)
	}
	return hits
}

func selectScopeText(scope RuleScope, p *preparedPara) (string, bool) {
	switch scope {
	case ScopeNarrative:
		return p.narrative, false
	case ScopeFull:
		return p.raw, false
	case ScopeDialogue:
		if len(p.dialogueSpans) == 0 {
			return "", true
		}
		return p.dialogue, false
	case ScopeDialogueAdjacent:
		if len(p.dialogueSpans) == 0 {
			return "", true
		}
		return p.narrative, false
	case ScopeManuscript:
		return "", true
	default:
		return p.narrative, false
	}
}

func applyExcludePatterns(text string, excludes []*regexp.Regexp) string {
	if len(excludes) == 0 {
		return text
	}
	var spans []ByteSpan
	for _, re := range excludes {
		for _, loc := range re.FindAllStringIndex(text, -1) {
			spans = append(spans, ByteSpan{Start: loc[0], End: loc[1]})
		}
	}
	return MaskSpansWithSpaces(text, spans)
}

func matchLexiconInParagraph(
	pack *CompiledPack,
	rule CompiledRule,
	p *preparedPara,
	maskedText string,
) ([]Hit, []ByteSpan) {
	tokens := pack.Segmenter.Tokenize(maskedText)
	if len(tokens) == 0 {
		return nil, nil
	}
	var hits []Hit
	var spans []ByteSpan
	for _, tok := range tokens {
		if rule.ExcludeWords[tok.Lower] {
			continue
		}
		matched := rule.ExactTerms[tok.Lower]
		if !matched && len(rule.StemmedTerms) > 0 {
			matched = rule.StemmedTerms[pack.Normalizer.Stem(tok.Lower)]
		}
		if !matched {
			continue
		}
		if rule.Def.Scope == ScopeDialogueAdjacent &&
			!isNearDialogueSpan(p, tok.StartByte, tok.EndByte, rule.DialogueWindow) {
			continue
		}
		if rule.Def.SuppressAfterCharacter && isPrecededByCharacter(pack, p, tok.StartByte) {
			continue
		}
		extra := isExtraContextHit(rule.ExtraContextRe, p, tok.StartByte)
		hits = append(hits, buildHit(rule.Def.ID, p, tok.Text, extra))
		spans = append(spans, ByteSpan{Start: tok.StartByte, End: tok.EndByte})
	}
	return hits, spans
}

func matchRegexPatternsInParagraph(
	pack *CompiledPack,
	rule CompiledRule,
	p *preparedPara,
	maskedText string,
	occupied []ByteSpan,
) []Hit {
	var hits []Hit
	seen := slices.Clone(occupied)
	for _, re := range rule.Patterns {
		locs := re.FindAllStringSubmatchIndex(maskedText, -1)
		for _, loc := range locs {
			start, end := loc[0], loc[1]
			if spansOverlapAny(start, end, seen) {
				continue
			}
			if isExcludedCaptureWord(maskedText, loc, rule.Def.CaptureWordGroup, rule.ExcludeWords) {
				continue
			}
			if rule.Def.Scope == ScopeDialogueAdjacent &&
				!isNearDialogueSpan(p, start, end, rule.DialogueWindow) {
				continue
			}
			if rule.Def.SuppressAfterCharacter && isPrecededByCharacter(pack, p, start) {
				continue
			}
			extra := isExtraContextHit(rule.ExtraContextRe, p, start)
			seen = append(seen, ByteSpan{Start: start, End: end})
			matchText := strings.TrimSpace(maskedText[start:end])
			hits = append(hits, buildHit(rule.Def.ID, p, matchText, extra))
		}
	}
	return hits
}

func isExcludedCaptureWord(text string, loc []int, group int, excludes map[string]bool) bool {
	if group <= 0 || len(excludes) == 0 {
		return false
	}
	idx := group * quotePairEnds
	if idx+1 >= len(loc) || loc[idx] < 0 || loc[idx+1] < 0 {
		return false
	}
	captured := strings.ToLower(strings.TrimSpace(text[loc[idx]:loc[idx+1]]))
	return excludes[captured]
}

func isNearDialogueSpan(p *preparedPara, startByte, endByte, maxTokens int) bool {
	if len(p.dialogueSpans) == 0 {
		return false
	}
	for _, dsp := range p.dialogueSpans {
		if endByte <= dsp.Start {
			if countNarrativeTokensBetween(p.narrativeTokens, endByte, dsp.Start) <= maxTokens {
				return true
			}
		} else if startByte >= dsp.End {
			if countNarrativeTokensBetween(p.narrativeTokens, dsp.End, startByte) <= maxTokens {
				return true
			}
		}
	}
	return false
}

func countNarrativeTokensBetween(tokens []WordToken, loByte, hiByte int) int {
	cnt := 0
	for _, tok := range tokens {
		if tok.EndByte <= loByte {
			continue
		}
		if tok.StartByte >= hiByte {
			break
		}
		cnt++
	}
	return cnt
}

func isPrecededByCharacter(pack *CompiledPack, p *preparedPara, matchStart int) bool {
	checked := 0
	for _, tok := range slices.Backward(p.narrativeTokens) {
		if tok.EndByte > matchStart {
			continue
		}
		// Stop looking back across sentence or major clause boundaries.
		if containsClauseBreak(p.raw[tok.EndByte:matchStart]) {
			return false
		}
		if pack.Pronouns[tok.Lower] || tokenOverlapsAny(tok.StartByte, tok.EndByte, p.charSpans) {
			return true
		}
		checked++
		if checked >= characterLookbackCount {
			return false
		}
	}
	return false
}

func containsClauseBreak(between string) bool {
	for _, r := range between {
		if r == '.' || r == '!' || r == '?' || r == ';' || r == ':' || r == '\n' {
			return true
		}
	}
	return false
}

func isExtraContextHit(re *regexp.Regexp, p *preparedPara, matchStart int) bool {
	if re == nil {
		return false
	}
	if !p.hasCharacterMention {
		return true
	}
	sent := extractSurroundingSentence(p.raw, matchStart)
	return re.MatchString(sent)
}

func extractSurroundingSentence(text string, bytePos int) string {
	if bytePos < 0 {
		bytePos = 0
	}
	if bytePos > len(text) {
		bytePos = len(text)
	}
	start := 0
	for i := bytePos - 1; i >= 0; i-- {
		if text[i] == '.' || text[i] == '!' || text[i] == '?' || text[i] == '\n' {
			start = i + 1
			break
		}
	}
	end := len(text)
	for i := bytePos; i < len(text); i++ {
		if text[i] == '.' || text[i] == '!' || text[i] == '?' || text[i] == '\n' {
			end = i + 1
			break
		}
	}
	return strings.TrimSpace(text[start:end])
}

func buildHit(ruleID string, p *preparedPara, match string, extra bool) Hit {
	return Hit{
		RuleID:       ruleID,
		ChapterID:    p.chapterID,
		ChapterIndex: p.chapterIndex,
		SceneID:      p.sceneID,
		SceneNum:     p.sceneNum,
		ParaIdx:      p.paraIdx,
		Match:        match,
		Excerpt:      TruncateExcerpt(p.raw, defaultExcerptRunes),
		ExtraContext: extra,
	}
}

func evaluateMetricRule(
	pack *CompiledPack,
	rule CompiledRule,
	ms *preparedManuscript,
	exempt *exemptionIndex,
) (MetricResult, []Hit) {
	switch rule.Def.Metric {
	case "short_fragments":
		return evaluateShortFragments(pack, rule, ms, exempt)
	case "chapter_length_cv":
		return evaluateChapterLengthCV(rule, ms), nil
	default:
		return MetricResult{
			ID:        rule.Def.ID,
			Name:      rule.Def.Name,
			Category:  rule.Def.Category,
			Scope:     rule.Def.Scope,
			Unit:      rule.Def.Unit,
			Direction: rule.Def.Direction,
			Status:    VerdictSkipped,
			Why:       rule.Def.Why,
			Guidance:  rule.Def.Guidance,
		}, nil
	}
}

func evaluateShortFragments(
	pack *CompiledPack,
	rule CompiledRule,
	ms *preparedManuscript,
	exempt *exemptionIndex,
) (MetricResult, []Hit) {
	maxW := rule.Def.MaxWords
	if maxW <= 0 {
		maxW = defaultShortFragMaxWords
	}

	totalSents := 0
	shortSents := 0
	exemptHits := 0
	var allHits []Hit
	var sceneRates []SceneRate

	for chIdx := range ms.chapters {
		ch := &ms.chapters[chIdx]
		for scIdx := range ch.scenes {
			sc := &ch.scenes[scIdx]
			exIdx, isExempt := exempt.match(sc, rule.Def.ID)
			scTotal, scShort, scHits := countSceneShortFragments(pack, rule.Def.ID, sc, maxW)
			if isExempt {
				exemptHits += scShort
				exempt.recordHits(exIdx, sc, scShort)
				continue
			}
			totalSents += scTotal
			shortSents += scShort
			allHits = append(allHits, scHits...)
			if scTotal > 0 {
				sceneRates = append(sceneRates, SceneRate{
					ChapterID:  sc.chapterID,
					SceneID:    sc.sceneID,
					SceneNum:   sc.sceneNum,
					SceneTitle: sc.title,
					Value:      round2(float64(scShort) * pctScale / float64(scTotal)),
					Count:      scShort,
					Total:      scTotal,
				})
			}
		}
	}

	if totalSents == 0 {
		return MetricResult{
			ID:        rule.Def.ID,
			Name:      rule.Def.Name,
			Category:  rule.Def.Category,
			Scope:     rule.Def.Scope,
			Unit:      rule.Def.Unit,
			Direction: rule.Def.Direction,
			Status:    VerdictSkipped,
			Ceiling:   rule.Def.Ceiling,
			TargetMin: rule.Def.TargetMin,
			TargetMax: rule.Def.TargetMax,
			Note:      "No narrative sentences found.",
			Why:       rule.Def.Why,
			Guidance:  rule.Def.Guidance,
		}, nil
	}

	observed := round2(float64(shortSents) * pctScale / float64(totalSents))
	status := classifyVerdict(rule.Def, observed)
	toCeiling := max(0, shortSents-int(math.Floor(rule.Def.Ceiling*float64(totalSents)/pctScale)))
	targetBound := rule.Def.TargetMax
	if targetBound <= 0 {
		targetBound = rule.Def.Target
	}
	toTarget := max(0, shortSents-int(math.Floor(targetBound*float64(totalSents)/pctScale)))

	slices.SortFunc(sceneRates, func(a, b SceneRate) int {
		if b.Value != a.Value {
			if b.Value > a.Value {
				return 1
			}
			return -1
		}
		return b.Count - a.Count
	})
	if len(sceneRates) > maxTopScenesPerMetric {
		sceneRates = sceneRates[:maxTopScenesPerMetric]
	}

	return MetricResult{
		ID:            rule.Def.ID,
		Name:          rule.Def.Name,
		Category:      rule.Def.Category,
		Scope:         rule.Def.Scope,
		Unit:          rule.Def.Unit,
		Direction:     rule.Def.Direction,
		Status:        status,
		Observed:      observed,
		Ceiling:       rule.Def.Ceiling,
		Target:        rule.Def.Target,
		TargetMin:     rule.Def.TargetMin,
		TargetMax:     rule.Def.TargetMax,
		Hits:          shortSents,
		ExemptedHits:  exemptHits,
		HitsToCeiling: toCeiling,
		HitsToTarget:  toTarget,
		Why:           rule.Def.Why,
		Guidance:      rule.Def.Guidance,
		TopScenes:     sceneRates,
		Examples:      selectRepresentativeHits(allHits, defaultMaxExamples),
	}, allHits
}

func countSceneShortFragments(
	pack *CompiledPack,
	ruleID string,
	sc *preparedScene,
	maxWords int,
) (int, int, []Hit) {
	total, short := 0, 0
	var hits []Hit
	for pIdx := range sc.paras {
		p := &sc.paras[pIdx]
		if strings.TrimSpace(p.narrative) == "" {
			continue
		}
		for _, sent := range pack.Segmenter.SplitSentences(p.narrative) {
			wc := pack.Segmenter.CountWords(sent)
			if wc == 0 {
				continue
			}
			total++
			if wc <= maxWords {
				short++
				hits = append(hits, buildHit(ruleID, p, sent, false))
			}
		}
	}
	return total, short, hits
}

func evaluateChapterLengthCV(rule CompiledRule, ms *preparedManuscript) MetricResult {
	lens := make([]int, 0, len(ms.chapters))
	for _, ch := range ms.chapters {
		if ch.wordCount > 0 {
			lens = append(lens, ch.wordCount)
		}
	}
	res := MetricResult{
		ID:        rule.Def.ID,
		Name:      rule.Def.Name,
		Category:  rule.Def.Category,
		Scope:     rule.Def.Scope,
		Unit:      rule.Def.Unit,
		Direction: rule.Def.Direction,
		Ceiling:   rule.Def.Ceiling,
		Target:    rule.Def.Target,
		Hits:      len(lens),
		Why:       rule.Def.Why,
		Guidance:  rule.Def.Guidance,
	}
	if len(lens) < minChaptersForCV {
		res.Status = VerdictSkipped
		res.Note = "Requires at least 3 non-empty chapters to compute chapter-length uniformity CV."
		return res
	}
	cvPct := round2(coeffOfVariationInts(lens) * pctScale)
	res.Observed = cvPct
	res.Status = classifyVerdict(rule.Def, cvPct)
	return res
}

func classifyVerdict(def RuleDef, observed float64) Verdict {
	switch def.Direction {
	case DirectionMax:
		if observed > def.Ceiling {
			return VerdictFail
		}
		if observed > def.Target {
			return VerdictWarn
		}
		return VerdictPass
	case DirectionMin:
		if observed < def.Ceiling {
			return VerdictFail
		}
		if observed < def.Target {
			return VerdictWarn
		}
		return VerdictPass
	case DirectionRange:
		if observed > def.Ceiling {
			return VerdictFail
		}
		upper := def.TargetMax
		if upper <= 0 {
			upper = def.Target
		}
		if observed > upper {
			return VerdictWarn
		}
		return VerdictPass
	default:
		return VerdictPass
	}
}

func computeRateCutBudget(def RuleDef, hits, words int) (int, int) {
	if def.Direction != DirectionMax || words <= 0 {
		return 0, 0
	}
	atCeiling := int(math.Floor(def.Ceiling * float64(words) / per10KScale))
	atTarget := int(math.Floor(def.Target * float64(words) / per10KScale))
	return max(0, hits-atCeiling), max(0, hits-atTarget)
}

func selectRepresentativeHits(hits []Hit, limit int) []Hit {
	if len(hits) <= limit || limit <= 0 {
		return slices.Clone(hits)
	}
	// Sample evenly across the manuscript so editors see spread rather than only chapter 1.
	out := make([]Hit, 0, limit)
	step := float64(len(hits)) / float64(limit)
	for i := range limit {
		idx := min(int(float64(i)*step), len(hits)-1)
		out = append(out, hits[idx])
	}
	return out
}

func coeffOfVariationInts(nums []int) float64 {
	if len(nums) < minChaptersForCV-1 {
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

func spansOverlapAny(start, end int, occupied []ByteSpan) bool {
	for _, sp := range occupied {
		if start < sp.End && end > sp.Start {
			return true
		}
	}
	return false
}

func tokenOverlapsAny(start, end int, spans []ByteSpan) bool {
	return spansOverlapAny(start, end, spans)
}

func round2(v float64) float64 {
	return math.Round(v*round2Scale) / round2Scale
}
