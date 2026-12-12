package lint

import (
	"math"
	"regexp"
	"slices"
	"strings"
)

const (
	topCrutchLimit = 10
	minCrutchCount = 3
	minOpenerRun   = 3
	maxAIExamples  = 3
	per1KScale     = 1000.0
	roundFactor    = 100.0
	minLyWordLen   = 4
	minCrutchLen   = 3
)

var (
	wordRe          = regexp.MustCompile(`[A-Za-z]+(?:['’][A-Za-z]+)*`)
	dialogueRe      = regexp.MustCompile(`"[^"\n]*"|“[^”\n]*”`)
	sentenceSplitRe = regexp.MustCompile(`[.!?…]+(?:\s+|$)`)
	curlyQuoteRe    = regexp.MustCompile(`[“”]`)
)

type aiRule struct {
	name string
	rx   *regexp.Regexp
}

var aiPatterns = []aiRule{ //nolint:gochecknoglobals // compiled immutable regex table
	{"not_just_but", regexp.MustCompile(`(?i)\bnot\s+(?:just|merely|only)\s+[^.!?\n]{1,60},\s*but\b`)},
	{"em_dash_negation", regexp.MustCompile(`(?i)\bnot\s+[^.!?\n]{1,40}(?:—|--)\s*just\b`)},
	{"triad_negation", regexp.MustCompile(`(?i)\bno\s+[^.!?\n]{1,25}\.\s+no\s+[^.!?\n]{1,25}\.\s+just\b`)},
	{
		"tricolon_not_just",
		regexp.MustCompile(`(?i)\bnot\s+just\s+[^,.!?\n]{1,30},\s+not\s+just\s+[^,.!?\n]{1,30},\s+but\b`),
	},
	{"wasnt_just_it_was", regexp.MustCompile(`(?i)\bit\s+wasn['’]t\s+just\s+[^.!?\n]{1,60},\s*it\s+was\b`)},
	{"testament_to", regexp.MustCompile(`(?i)\ba\s+testament\s+to\b`)},
	{"something_shifted", regexp.MustCompile(`(?i)\bsomething\s+shifted\b`)},
	{"in_that_moment", regexp.MustCompile(`(?i)\bin\s+that\s+moment\b`)},
	{"hung_heavy", regexp.MustCompile(`(?i)\bhung\s+heavy\s+in\s+the\s+air\b`)},
	{"air_thick_with", regexp.MustCompile(`(?i)\bair\s+(?:was\s+)?(?:thick|heavy|charged)\s+with\b`)},
	{"couldnt_help_but", regexp.MustCompile(`(?i)\bcouldn['’]t\s+help\s+but\b`)},
	{"a_sense_of", regexp.MustCompile(`(?i)\ba\s+(?:deep|quiet|profound|growing|sudden|palpable)\s+sense\s+of\b`)},
	{
		"breath_didnt_know",
		regexp.MustCompile(
			`(?i)\blet\s+out\s+a\s+breath\s+(?:he|she|they)\s+didn['’]t\s+(?:know|realize)\s+(?:he|she|they)\s+(?:was|were)\s+holding\b`,
		),
	},
	{
		"ai_buzzword",
		regexp.MustCompile(
			`(?i)\b(?:delve|delved|delving|tapestry|testament|symphony|labyrinth|crucible|kaleidoscope|ineffable|unspoken|palpable|resonate|resonated|underscored|beacon|abyss|tendrils|cacophony|ephemeral|visceral|ethereal|myriad|enigmatic|indelible|unwavering|orchestrated|meticulous|meticulously|intricate|profoundly|unbeknownst|beckoned|camaraderie|reverberated|crescendo|solace)\b`,
		),
	},
}

type spellingPair struct {
	name string
	uk   *regexp.Regexp
	us   *regexp.Regexp
}

var spellingPairs = []spellingPair{ //nolint:gochecknoglobals // compiled immutable regex table
	{"colour/color", regexp.MustCompile(`(?i)\bcolours?\b`), regexp.MustCompile(`(?i)\bcolors?\b`)},
	{"grey/gray", regexp.MustCompile(`(?i)\bgreys?\b`), regexp.MustCompile(`(?i)\bgrays?\b`)},
	{
		"realise/realize",
		regexp.MustCompile(`(?i)\brealis(?:e|ed|es|ing)\b`),
		regexp.MustCompile(`(?i)\brealiz(?:e|ed|es|ing)\b`),
	},
	{"towards/toward", regexp.MustCompile(`(?i)\btowards\b`), regexp.MustCompile(`(?i)\btoward\b`)},
	{"whilst/while", regexp.MustCompile(`(?i)\bwhilst\b`), regexp.MustCompile(`(?i)\bwhile\b`)},
}

// WordCountHit reports a repeated word or phrase count.
type WordCountHit struct {
	Word  string `json:"word"`
	Count int    `json:"count"`
}

// OpenerRun flags >=3 consecutive sentences beginning with the same word.
type OpenerRun struct {
	Word           string `json:"word"`
	RunLength      int    `json:"runLength"`
	EndingSentence int    `json:"endingSentence"`
}

// AIPatternHit summarizes a detected AI structural or vocabulary pattern.
type AIPatternHit struct {
	Pattern  string   `json:"pattern"`
	Count    int      `json:"count"`
	Examples []string `json:"examples"`
}

// SpellingDrift reports mixed UK/US spelling within the audited prose.
type SpellingDrift struct {
	Pair    string `json:"pair"`
	UKCount int    `json:"ukCount"`
	USCount int    `json:"usCount"`
}

// NativeReport summarizes fast deterministic prose lint findings.
type NativeReport struct {
	WordCount        int                `json:"wordCount"`
	FilterWordsPer1K float64            `json:"filterWordsPer1k"`
	LyAdverbsPer1K   float64            `json:"lyAdverbsPer1k"`
	QuoteStyle       string             `json:"quoteStyle"` // curly | straight | mixed | none
	OpenerRuns       []OpenerRun        `json:"openerRuns,omitempty"`
	TopCrutchWords   []WordCountHit     `json:"topCrutchWords,omitempty"`
	AIHits           []AIPatternHit     `json:"aiPatternHits,omitempty"`
	SpellingDrifts   []SpellingDrift    `json:"spellingDrifts,omitempty"`
	Fingerprint      *FingerprintReport `json:"fingerprint,omitempty"`
	POS              *POSReport         `json:"pos,omitempty"`
}

// AnalyzeNative runs deterministic fiction and AI-tell diagnostics on plain prose.
func AnalyzeNative(plain string, includeDialogue bool) NativeReport {
	words := wordRe.FindAllString(plain, -1)
	narrative := plain
	if !includeDialogue {
		narrative = MaskDialogueKeepOffsets(plain)
	}
	narrWords := wordRe.FindAllString(narrative, -1)
	nc := max(len(narrWords), 1)
	filterHits, lyCount := countFilterAndAdverbs(narrWords)
	aiHits := computeAIHits(narrative)

	return NativeReport{
		WordCount:        len(words),
		FilterWordsPer1K: math.Round(float64(filterHits)*per1KScale/float64(nc)*roundFactor) / roundFactor,
		LyAdverbsPer1K:   math.Round(float64(lyCount)*per1KScale/float64(nc)*roundFactor) / roundFactor,
		QuoteStyle:       detectQuoteStyle(plain),
		OpenerRuns:       computeOpenerRuns(plain),
		TopCrutchWords:   computeCrutchWords(words),
		AIHits:           aiHits,
		SpellingDrifts:   computeSpellingDrifts(plain),
		Fingerprint:      analyzeFingerprint(plain, narrative, aiHits),
	}
}

func countFilterAndAdverbs(words []string) (int, int) {
	filterHits, lyCount := 0, 0
	for _, w := range words {
		lw := strings.ToLower(w)
		if filterWords[lw] {
			filterHits++
		}
		if len(lw) > minLyWordLen && strings.HasSuffix(lw, "ly") && !lyExceptions[lw] {
			lyCount++
		}
	}
	return filterHits, lyCount
}

func computeCrutchWords(words []string) []WordCountHit {
	freq := make(map[string]int)
	for _, w := range words {
		lw := strings.ToLower(w)
		if len(lw) >= minCrutchLen && !stopwords[lw] {
			freq[lw]++
		}
	}
	var list []WordCountHit
	for w, c := range freq {
		if c >= minCrutchCount {
			list = append(list, WordCountHit{Word: w, Count: c})
		}
	}
	slices.SortFunc(list, func(a, b WordCountHit) int {
		if b.Count != a.Count {
			return b.Count - a.Count
		}
		return strings.Compare(a.Word, b.Word)
	})
	if len(list) > topCrutchLimit {
		return list[:topCrutchLimit]
	}
	return list
}

func computeOpenerRuns(plain string) []OpenerRun {
	var openers []string
	for _, s := range sentenceSplitRe.Split(strings.Join(strings.Fields(plain), " "), -1) {
		if fw := wordRe.FindString(s); fw != "" {
			openers = append(openers, strings.ToLower(fw))
		}
	}
	if len(openers) == 0 {
		return nil
	}
	var runs []OpenerRun
	cur := openers[0]
	rLen := 1
	for i := 1; i < len(openers); i++ {
		if openers[i] == cur {
			rLen++
			continue
		}
		if rLen >= minOpenerRun {
			runs = append(runs, OpenerRun{Word: cur, RunLength: rLen, EndingSentence: i})
		}
		cur = openers[i]
		rLen = 1
	}
	if rLen >= minOpenerRun {
		runs = append(runs, OpenerRun{Word: cur, RunLength: rLen, EndingSentence: len(openers)})
	}
	return runs
}

func computeAIHits(narrative string) []AIPatternHit {
	var hits []AIPatternHit
	for _, rule := range aiPatterns {
		matches := rule.rx.FindAllString(narrative, -1)
		if len(matches) == 0 {
			continue
		}
		seen := make(map[string]bool)
		var ex []string
		for _, m := range matches {
			if !seen[m] {
				seen[m] = true
				ex = append(ex, m)
			}
			if len(ex) >= maxAIExamples {
				break
			}
		}
		hits = append(hits, AIPatternHit{
			Pattern:  rule.name,
			Count:    len(matches),
			Examples: ex,
		})
	}
	return hits
}

func detectQuoteStyle(plain string) string {
	hasCurly := curlyQuoteRe.MatchString(plain)
	hasStraight := strings.Contains(plain, `"`)
	switch {
	case hasCurly && hasStraight:
		return "mixed"
	case hasCurly:
		return "curly"
	case hasStraight:
		return "straight"
	default:
		return "none"
	}
}

func computeSpellingDrifts(plain string) []SpellingDrift {
	var drifts []SpellingDrift
	for _, sp := range spellingPairs {
		ukN := len(sp.uk.FindAllString(plain, -1))
		usN := len(sp.us.FindAllString(plain, -1))
		if ukN > 0 && usN > 0 {
			drifts = append(drifts, SpellingDrift{Pair: sp.name, UKCount: ukN, USCount: usN})
		}
	}
	return drifts
}

// MaskDialogueKeepOffsets replaces quoted dialogue with spaces while keeping newlines
// intact so line/column offsets remain identical.
func MaskDialogueKeepOffsets(text string) string {
	return dialogueRe.ReplaceAllStringFunc(text, func(m string) string {
		var sb strings.Builder
		sb.Grow(len(m))
		for _, r := range m {
			if r == '\n' {
				sb.WriteByte('\n')
			} else {
				sb.WriteByte(' ')
			}
		}
		return sb.String()
	})
}

var (
	filterWords = map[string]bool{ //nolint:gochecknoglobals // immutable fiction filter words
		"saw": true, "heard": true, "felt": true, "noticed": true, "realized": true,
		"realised": true, "wondered": true, "watched": true, "seemed": true,
		"appeared": true, "knew": true, "thought": true, "decided": true,
	}
	lyExceptions = map[string]bool{ //nolint:gochecknoglobals // immutable -ly non-adverbs
		"only": true, "early": true, "family": true, "reply": true, "belly": true, "ally": true,
	}
	stopwords = map[string]bool{ //nolint:gochecknoglobals // immutable English stopwords
		"a": true, "an": true, "and": true, "are": true, "as": true, "at": true, "be": true,
		"been": true, "being": true, "but": true, "by": true, "can": true, "could": true,
		"did": true, "do": true, "does": true, "for": true, "from": true, "had": true,
		"has": true, "have": true, "he": true, "her": true, "here": true, "hers": true,
		"him": true, "his": true, "i": true, "if": true, "in": true, "into": true,
		"is": true, "it": true, "its": true, "me": true, "my": true, "no": true, "not": true,
		"of": true, "on": true, "or": true, "our": true, "out": true, "she": true, "so": true,
		"some": true, "that": true, "the": true, "their": true, "them": true, "then": true,
		"there": true, "these": true, "they": true, "this": true, "to": true, "up": true,
		"us": true, "was": true, "we": true, "were": true, "what": true, "when": true,
		"where": true, "which": true, "who": true, "will": true, "with": true, "would": true,
		"you": true, "your": true,
	}
)
