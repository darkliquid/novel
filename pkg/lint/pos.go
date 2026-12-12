package lint

import (
	"strings"

	"github.com/darkliquid/novel/pkg/lint/forensic"
	"github.com/darkliquid/novel/pkg/nlp"
)

const (
	posTagPrefixRB        = "RB"
	posTagPrefixJJ        = "JJ"
	posTagVBN             = "VBN"
	posTagVBG             = "VBG"
	posTagVBD             = "VBD"
	posTagVBP             = "VBP"
	posTagVBZ             = "VBZ"
	posTagIN              = "IN"
	tensePast             = "past"
	tensePresent          = "present"
	tenseNone             = "none"
	maxPassiveAdverbSkip  = 2
	maxProgAdverbSkip     = 1
	minAdjectiveStack     = 3
	adverbTagWindow       = 2
	minSyntacticOpenerRun = 3
	maxPOSExamples        = 5
	maxTenseDriftHits     = 8
	posExcerptMaxRunes    = 90
	posExcerptPadding     = 36
)

// POSHit records a single POS-level craft or AI-tell finding with location context.
type POSHit struct {
	Kind         string `json:"kind"`
	ParagraphIdx int    `json:"paragraphIndex"`
	Match        string `json:"match"`
	Excerpt      string `json:"excerpt"`
}

// SyntacticOpenerRun flags >=3 consecutive sentences beginning with the same syntactic opener.
type SyntacticOpenerRun struct {
	Pattern        string `json:"pattern"` // "VBG" | "RB" | "IN"
	RunLength      int    `json:"runLength"`
	EndingSentence int    `json:"endingSentence"`
}

// TenseSummary reports past/present finite-verb distribution and outlier tense-drift hits.
type TenseSummary struct {
	Expected     string   `json:"expected,omitempty"`
	Dominant     string   `json:"dominant"` // "past" | "present" | "none"
	PastCount    int      `json:"pastCount"`
	PresentCount int      `json:"presentCount"`
	DriftHits    []POSHit `json:"driftHits,omitempty"`
}

// POSReport summarizes opt-in POS-powered craft and AI-tell diagnostics.
type POSReport struct {
	NarrativeWords      int                  `json:"narrativeWords"`
	AdverbsPer1K        float64              `json:"adverbsPer1k"`
	PassiveVoicePer1K   float64              `json:"passiveVoicePer1k"`
	ProgressivePer1K    float64              `json:"progressivePer1k"`
	AdjectiveStacks     int                  `json:"adjectiveStacks"`
	AdverbDialogueTags  int                  `json:"adverbDialogueTags"`
	SyntacticOpenerRuns []SyntacticOpenerRun `json:"syntacticOpenerRuns,omitempty"`
	Tense               TenseSummary         `json:"tense"`
	PassiveExamples     []POSHit             `json:"passiveExamples,omitempty"`
	ProgressiveExamples []POSHit             `json:"progressiveExamples,omitempty"`
	AdjectiveStackHits  []POSHit             `json:"adjectiveStackHits,omitempty"`
	AdverbTagHits       []POSHit             `json:"adverbTagHits,omitempty"`
}

type posAccumulator struct {
	narrativeWords      int
	adverbCount         int
	passiveCount        int
	progressiveCount    int
	adjectiveStacks     int
	adverbDialogueTags  int
	passiveExamples     []POSHit
	progressiveExamples []POSHit
	adjectiveStackHits  []POSHit
	adverbTagHits       []POSHit
	sentenceOpeners     []string
	pastCount           int
	presentCount        int
	pastHits            []POSHit
	presentHits         []POSHit
}

// AnalyzePOS runs pure-Go POS craft and AI-tell diagnostics on plain prose.
func AnalyzePOS(plain string, includeDialogue bool, expectedTense string, tagger *nlp.Tagger) *POSReport {
	if tagger == nil {
		tagger = nlp.NewTagger()
	}
	seg := forensic.NewSegmenter(nil, nil)
	acc := &posAccumulator{}

	paraIdx := 0
	for rawPara := range strings.SplitSeq(plain, "\n") {
		if strings.TrimSpace(rawPara) == "" {
			continue
		}
		var tokens []nlp.Token
		var hasDialogue bool
		if includeDialogue {
			tokens = tagger.TagPlain(rawPara)
			hasDialogue = len(seg.FindDialogueSpans(rawPara)) > 0
		} else {
			tp := tagger.TagParagraph(rawPara, seg)
			tokens = tp.Tokens
			hasDialogue = len(tp.DialogueSpans) > 0
		}
		acc.analyzeParagraph(rawPara, paraIdx, tokens, hasDialogue)
		paraIdx++
	}

	return acc.buildReport(expectedTense)
}

func (a *posAccumulator) analyzeParagraph(para string, paraIdx int, tokens []nlp.Token, hasDialogue bool) {
	if len(tokens) == 0 {
		return
	}
	a.countWordsAndAdverbs(tokens)
	a.scanPassiveVoice(para, paraIdx, tokens)
	a.scanProgressives(para, paraIdx, tokens)
	a.scanAdjectiveStacks(para, paraIdx, tokens)
	if hasDialogue {
		a.scanAdverbDialogueTags(para, paraIdx, tokens)
	}
	a.scanSentences(para, paraIdx, tokens)
}

func (a *posAccumulator) countWordsAndAdverbs(tokens []nlp.Token) {
	for _, tok := range tokens {
		if nlp.IsPunctTag(tok.Tag, tok.Text) {
			continue
		}
		a.narrativeWords++
		if strings.HasPrefix(tok.Tag, posTagPrefixRB) && !nlp.IsEssentialAdverb(tok.Lower) {
			a.adverbCount++
		}
	}
}

func (a *posAccumulator) scanPassiveVoice(para string, paraIdx int, tokens []nlp.Token) {
	for i := 0; i < len(tokens); i++ {
		if !nlp.IsBeVerb(tokens[i].Lower) {
			continue
		}
		j := i + 1
		skipped := 0
		for j < len(tokens) && skipped < maxPassiveAdverbSkip && strings.HasPrefix(tokens[j].Tag, posTagPrefixRB) {
			j++
			skipped++
		}
		if j < len(tokens) && tokens[j].Tag == posTagVBN && !isStativeParticiple(tokens[j].Lower) {
			a.passiveCount++
			if len(a.passiveExamples) < maxPOSExamples {
				a.passiveExamples = append(a.passiveExamples, makeSpanHit(
					"passive_voice",
					para,
					paraIdx,
					tokens[i].StartByte,
					tokens[j].EndByte,
				))
			}
			i = j
		}
	}
}

func (a *posAccumulator) scanProgressives(para string, paraIdx int, tokens []nlp.Token) {
	for i := 0; i < len(tokens); i++ {
		if tokens[i].Lower != "was" && tokens[i].Lower != "were" {
			continue
		}
		j := i + 1
		skipped := 0
		for j < len(tokens) && skipped < maxProgAdverbSkip && strings.HasPrefix(tokens[j].Tag, posTagPrefixRB) {
			j++
			skipped++
		}
		if j < len(tokens) && tokens[j].Tag == posTagVBG {
			a.progressiveCount++
			if len(a.progressiveExamples) < maxPOSExamples {
				a.progressiveExamples = append(a.progressiveExamples, makeSpanHit(
					"progressive_crutch",
					para,
					paraIdx,
					tokens[i].StartByte,
					tokens[j].EndByte,
				))
			}
			i = j
		}
	}
}

func (a *posAccumulator) scanAdjectiveStacks(para string, paraIdx int, tokens []nlp.Token) {
	for i := 0; i < len(tokens); i++ {
		if !strings.HasPrefix(tokens[i].Tag, posTagPrefixJJ) {
			continue
		}
		adjCount := 1
		lastAdj := i
		j := i + 1
		for j < len(tokens) {
			if strings.HasPrefix(tokens[j].Tag, posTagPrefixJJ) {
				adjCount++
				lastAdj = j
				j++
				continue
			}
			if tokens[j].Text == "," && j+1 < len(tokens) && strings.HasPrefix(tokens[j+1].Tag, posTagPrefixJJ) {
				j++
				continue
			}
			break
		}
		if adjCount >= minAdjectiveStack {
			a.adjectiveStacks++
			if len(a.adjectiveStackHits) < maxPOSExamples {
				a.adjectiveStackHits = append(a.adjectiveStackHits, makeSpanHit(
					"adjective_stack",
					para,
					paraIdx,
					tokens[i].StartByte,
					tokens[lastAdj].EndByte,
				))
			}
		}
		i = lastAdj
	}
}

func (a *posAccumulator) scanAdverbDialogueTags(para string, paraIdx int, tokens []nlp.Token) {
	for i, tok := range tokens {
		if !nlp.IsSpeechVerb(tok.Lower) {
			continue
		}
		advIdx := findNearbyAdverb(tokens, i, adverbTagWindow)
		if advIdx < 0 {
			continue
		}
		a.adverbDialogueTags++
		if len(a.adverbTagHits) < maxPOSExamples {
			start := min(tok.StartByte, tokens[advIdx].StartByte)
			end := max(tok.EndByte, tokens[advIdx].EndByte)
			a.adverbTagHits = append(a.adverbTagHits, makeSpanHit(
				"adverb_dialogue_tag",
				para,
				paraIdx,
				start,
				end,
			))
		}
	}
}

func findNearbyAdverb(tokens []nlp.Token, center, window int) int {
	// Search forward first, then backward, within `window` non-punctuation tokens.
	if idx := searchAdverbDirection(tokens, center, 1, window); idx >= 0 {
		return idx
	}
	return searchAdverbDirection(tokens, center, -1, window)
}

func searchAdverbDirection(tokens []nlp.Token, center, step, window int) int {
	nonPunct := 0
	for j := center + step; j >= 0 && j < len(tokens) && nonPunct < window; j += step {
		tok := tokens[j]
		if isSentenceTerminal(tok) {
			break
		}
		if nlp.IsPunctTag(tok.Tag, tok.Text) {
			continue
		}
		nonPunct++
		if strings.HasPrefix(tok.Tag, posTagPrefixRB) && !nlp.IsEssentialAdverb(tok.Lower) {
			return j
		}
	}
	return -1
}

func (a *posAccumulator) scanSentences(para string, paraIdx int, tokens []nlp.Token) {
	sentences := splitTokenSentences(tokens)
	for _, sent := range sentences {
		opener := classifySentenceOpener(sent)
		a.sentenceOpeners = append(a.sentenceOpeners, opener)
		a.scanSentenceTense(para, paraIdx, sent)
	}
}

func splitTokenSentences(tokens []nlp.Token) [][]nlp.Token {
	var sentences [][]nlp.Token
	start := 0
	for i, tok := range tokens {
		if isSentenceTerminal(tok) {
			if hasWordToken(tokens[start : i+1]) {
				sentences = append(sentences, tokens[start:i+1])
			}
			start = i + 1
		}
	}
	if start < len(tokens) && hasWordToken(tokens[start:]) {
		sentences = append(sentences, tokens[start:])
	}
	return sentences
}

func hasWordToken(tokens []nlp.Token) bool {
	for _, tok := range tokens {
		if !nlp.IsPunctTag(tok.Tag, tok.Text) {
			return true
		}
	}
	return false
}

func isSentenceTerminal(tok nlp.Token) bool {
	return nlp.IsPunctTag(tok.Tag, tok.Text) && strings.ContainsAny(tok.Text, ".!?…")
}

func classifySentenceOpener(sent []nlp.Token) string {
	for _, tok := range sent {
		if nlp.IsPunctTag(tok.Tag, tok.Text) {
			continue
		}
		switch {
		case tok.Tag == posTagVBG:
			return posTagVBG
		case strings.HasPrefix(tok.Tag, posTagPrefixRB) && !nlp.IsEssentialAdverb(tok.Lower):
			return posTagPrefixRB
		case tok.Tag == posTagIN:
			return posTagIN
		default:
			return ""
		}
	}
	return ""
}

func (a *posAccumulator) scanSentenceTense(para string, paraIdx int, sent []nlp.Token) {
	excerpt := sentenceExcerpt(para, sent)
	for _, tok := range sent {
		if nlp.IsPunctTag(tok.Tag, tok.Text) {
			continue
		}
		switch tok.Tag {
		case posTagVBD:
			a.pastCount++
			if len(a.pastHits) < maxTenseDriftHits {
				a.pastHits = append(a.pastHits, POSHit{
					Kind:         "tense_drift",
					ParagraphIdx: paraIdx,
					Match:        tok.Text,
					Excerpt:      excerpt,
				})
			}
		case posTagVBP, posTagVBZ:
			a.presentCount++
			if len(a.presentHits) < maxTenseDriftHits {
				a.presentHits = append(a.presentHits, POSHit{
					Kind:         "tense_drift",
					ParagraphIdx: paraIdx,
					Match:        tok.Text,
					Excerpt:      excerpt,
				})
			}
		default:
		}
	}
}

func (a *posAccumulator) buildReport(expectedTense string) *POSReport {
	denom := float64(max(a.narrativeWords, 1))
	tense := a.buildTenseSummary(expectedTense)

	return &POSReport{
		NarrativeWords:      a.narrativeWords,
		AdverbsPer1K:        round2(float64(a.adverbCount) * per1KScale / denom),
		PassiveVoicePer1K:   round2(float64(a.passiveCount) * per1KScale / denom),
		ProgressivePer1K:    round2(float64(a.progressiveCount) * per1KScale / denom),
		AdjectiveStacks:     a.adjectiveStacks,
		AdverbDialogueTags:  a.adverbDialogueTags,
		SyntacticOpenerRuns: computeSyntacticOpenerRuns(a.sentenceOpeners),
		Tense:               tense,
		PassiveExamples:     a.passiveExamples,
		ProgressiveExamples: a.progressiveExamples,
		AdjectiveStackHits:  a.adjectiveStackHits,
		AdverbTagHits:       a.adverbTagHits,
	}
}

func (a *posAccumulator) buildTenseSummary(expectedTense string) TenseSummary {
	dominant := tenseNone
	if a.pastCount > 0 || a.presentCount > 0 {
		if a.pastCount >= a.presentCount {
			dominant = tensePast
		} else {
			dominant = tensePresent
		}
	}
	expected := normalizeExpectedTense(expectedTense)
	target := expected
	if target == "" {
		target = dominant
	}

	var driftHits []POSHit
	switch target {
	case tensePast:
		driftHits = a.presentHits
	case tensePresent:
		driftHits = a.pastHits
	default:
	}

	return TenseSummary{
		Expected:     expected,
		Dominant:     dominant,
		PastCount:    a.pastCount,
		PresentCount: a.presentCount,
		DriftHits:    driftHits,
	}
}

func normalizeExpectedTense(raw string) string {
	lower := strings.ToLower(strings.TrimSpace(raw))
	switch {
	case strings.Contains(lower, tensePast):
		return tensePast
	case strings.Contains(lower, tensePresent):
		return tensePresent
	default:
		return ""
	}
}

func computeSyntacticOpenerRuns(openers []string) []SyntacticOpenerRun {
	if len(openers) < minSyntacticOpenerRun {
		return nil
	}
	var runs []SyntacticOpenerRun
	cur := openers[0]
	rLen := 1
	for i := 1; i < len(openers); i++ {
		if openers[i] != "" && openers[i] == cur {
			rLen++
			continue
		}
		if cur != "" && rLen >= minSyntacticOpenerRun {
			runs = append(runs, SyntacticOpenerRun{
				Pattern:        cur,
				RunLength:      rLen,
				EndingSentence: i,
			})
		}
		cur = openers[i]
		rLen = 1
	}
	if cur != "" && rLen >= minSyntacticOpenerRun {
		runs = append(runs, SyntacticOpenerRun{
			Pattern:        cur,
			RunLength:      rLen,
			EndingSentence: len(openers),
		})
	}
	return runs
}

func isStativeParticiple(lower string) bool {
	switch lower {
	case "tired", "exhausted", "pleased", "worried", "scared", "frightened",
		"relieved", "surprised", "confused", "bored", "annoyed", "convinced",
		"dressed", "seated", "crowded", "married", "divorced", "finished",
		"done", "gone", "used":
		return true
	default:
		return false
	}
}

func makeSpanHit(kind, para string, paraIdx, startByte, endByte int) POSHit {
	match := safeSlice(para, startByte, endByte)
	excerpt := excerptAroundSpan(para, startByte, endByte)
	return POSHit{
		Kind:         kind,
		ParagraphIdx: paraIdx,
		Match:        match,
		Excerpt:      excerpt,
	}
}

func sentenceExcerpt(para string, sent []nlp.Token) string {
	if len(sent) == 0 {
		return ""
	}
	raw := safeSlice(para, sent[0].StartByte, sent[len(sent)-1].EndByte)
	return truncateExcerpt(raw, posExcerptMaxRunes)
}

func excerptAroundSpan(para string, startByte, endByte int) string {
	if startByte < 0 {
		startByte = 0
	}
	if endByte > len(para) {
		endByte = len(para)
	}
	lo := max(startByte-posExcerptPadding, 0)
	for lo > 0 && !nlp.IsRuneBoundary(para, lo) {
		lo--
	}
	hi := min(endByte+posExcerptPadding, len(para))
	for hi < len(para) && !nlp.IsRuneBoundary(para, hi) {
		hi++
	}
	return truncateExcerpt(para[lo:hi], posExcerptMaxRunes)
}

func safeSlice(s string, start, end int) string {
	if start < 0 {
		start = 0
	}
	if end > len(s) {
		end = len(s)
	}
	if start >= end {
		return ""
	}
	return s[start:end]
}
