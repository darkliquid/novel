package studiocore

import (
	"math"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	diffMaxLCSTokens    = 600
	diffPercentScale    = 100
	diffPercentMax      = 100
	diffAlignWindow     = 4
	diffAlignMinWordLen = 3
	diffAlignMinJaccard = 0.18
)

func clampRange(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// DiffKind marks whether a baseline token survived in the live prose or was removed.
type DiffKind int

const (
	DiffKept DiffKind = iota
	DiffRemoved
)

// DiffToken is a single verbatim word or non-word separator run from baseline prose.
type DiffToken struct {
	Text   string
	IsWord bool
	Kind   DiffKind
}

// DiffResult summarizes a baseline-to-live word survival diff.
type DiffResult struct {
	Tokens        []DiffToken
	BaselineWords int
	LiveWords     int
	WordDelta     int
	ChangedPct    int
}

// DiffWords compares baselinePlain against livePlain and returns baseline tokens tagged
// as DiffKept or DiffRemoved along with word count and percentage-changed metrics.
func DiffWords(baselinePlain, livePlain string) DiffResult {
	tokens, baseWords, baseWordTokIdx := tokenizeBaselineProse(baselinePlain)
	liveWords := extractNormalizedWords(livePlain)

	keptBase := matchSurvivingWords(baseWords, liveWords)
	keptCount := applyWordDiffMarks(tokens, baseWordTokIdx, keptBase)
	applySeparatorDiffMarks(tokens)

	baseW := len(baseWords)
	liveW := len(liveWords)
	denom := max(baseW, liveW)
	changedPct := 0
	if denom > 0 {
		diff := denom - keptCount
		changedPct = clampRange(
			int(math.Round(float64(diff*diffPercentScale)/float64(denom))),
			0,
			diffPercentMax,
		)
	}

	return DiffResult{
		Tokens:        tokens,
		BaselineWords: baseW,
		LiveWords:     liveW,
		WordDelta:     liveW - baseW,
		ChangedPct:    changedPct,
	}
}

// AlignParagraph maps a live paragraph at (liveIdx, liveTotal) to the closest matching
// baseline paragraph index using windowed Jaccard similarity with proportional fallback.
func AlignParagraph(baselineParas []string, livePara string, liveIdx, liveTotal int) int {
	nBase := len(baselineParas)
	if nBase == 0 {
		return 0
	}

	prop := proportionalIndex(liveIdx, liveTotal, nBase)
	liveSet := significantWordSet(livePara)
	if len(liveSet) == 0 {
		return prop
	}

	lo := max(0, prop-diffAlignWindow)
	hi := min(nBase-1, prop+diffAlignWindow)
	bestIdx := prop
	bestScore := 0.0
	for i := lo; i <= hi; i++ {
		score := jaccardSimilarity(liveSet, significantWordSet(baselineParas[i]))
		if score > bestScore || (score == bestScore && absInt(i-prop) < absInt(bestIdx-prop)) {
			bestScore = score
			bestIdx = i
		}
	}
	if bestScore >= diffAlignMinJaccard {
		return bestIdx
	}
	return prop
}

func isDiffWordRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r) || r == '\'' || r == '\u2019' || r == '-'
}

func hasAlphaNumRune(s string) bool {
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return true
		}
	}
	return false
}

func normalizeDiffWord(s string) string {
	lower := strings.ToLower(s)
	replaced := strings.ReplaceAll(lower, "\u2019", "'")
	return strings.Trim(replaced, "'-")
}

func tokenizeBaselineProse(s string) ([]DiffToken, []string, []int) {
	if s == "" {
		return nil, nil, nil
	}
	var tokens []DiffToken
	var words []string
	var wordTokIdx []int

	pos := 0
	for pos < len(s) {
		r, _ := utf8.DecodeRuneInString(s[pos:])
		inWord := isDiffWordRune(r)
		start := pos
		for pos < len(s) {
			cur, size := utf8.DecodeRuneInString(s[pos:])
			if isDiffWordRune(cur) != inWord {
				break
			}
			pos += size
		}
		chunk := s[start:pos]
		isWord := inWord && hasAlphaNumRune(chunk)
		if !isWord && len(tokens) > 0 && !tokens[len(tokens)-1].IsWord {
			tokens[len(tokens)-1].Text += chunk
			continue
		}
		if isWord {
			wordTokIdx = append(wordTokIdx, len(tokens))
			words = append(words, normalizeDiffWord(chunk))
		}
		tokens = append(tokens, DiffToken{
			Text:   chunk,
			IsWord: isWord,
			Kind:   DiffKept,
		})
	}
	return tokens, words, wordTokIdx
}

func extractNormalizedWords(s string) []string {
	if s == "" {
		return nil
	}
	var words []string
	pos := 0
	for pos < len(s) {
		r, _ := utf8.DecodeRuneInString(s[pos:])
		inWord := isDiffWordRune(r)
		start := pos
		for pos < len(s) {
			cur, size := utf8.DecodeRuneInString(s[pos:])
			if isDiffWordRune(cur) != inWord {
				break
			}
			pos += size
		}
		if !inWord {
			continue
		}
		chunk := s[start:pos]
		if hasAlphaNumRune(chunk) {
			words = append(words, normalizeDiffWord(chunk))
		}
	}
	return words
}

func matchSurvivingWords(baseWords, liveWords []string) []bool {
	nBase := len(baseWords)
	nLive := len(liveWords)
	kept := make([]bool, nBase)
	if nBase == 0 || nLive == 0 {
		return kept
	}

	prefix := 0
	for prefix < nBase && prefix < nLive && baseWords[prefix] == liveWords[prefix] {
		kept[prefix] = true
		prefix++
	}

	suffix := 0
	for suffix < nBase-prefix && suffix < nLive-prefix &&
		baseWords[nBase-1-suffix] == liveWords[nLive-1-suffix] {
		kept[nBase-1-suffix] = true
		suffix++
	}

	baseMid := baseWords[prefix : nBase-suffix]
	liveMid := liveWords[prefix : nLive-suffix]
	if len(baseMid) == 0 || len(liveMid) == 0 {
		return kept
	}

	midKept := kept[prefix : nBase-suffix]
	if len(baseMid) <= diffMaxLCSTokens && len(liveMid) <= diffMaxLCSTokens {
		markLCSKept(baseMid, liveMid, midKept)
		return kept
	}
	markBagOfWordsKept(baseMid, liveMid, midKept)
	return kept
}

func markLCSKept(baseMid, liveMid []string, keptOut []bool) {
	m := len(baseMid)
	n := len(liveMid)
	cols := n + 1
	dp := make([]int, (m+1)*cols)
	for i := m - 1; i >= 0; i-- {
		row := i * cols
		nextRow := (i + 1) * cols
		for j := n - 1; j >= 0; j-- {
			if baseMid[i] == liveMid[j] {
				dp[row+j] = dp[nextRow+j+1] + 1
			} else {
				dp[row+j] = max(dp[nextRow+j], dp[row+j+1])
			}
		}
	}

	i, j := 0, 0
	for i < m && j < n {
		switch {
		case baseMid[i] == liveMid[j]:
			keptOut[i] = true
			i++
			j++
		case dp[(i+1)*cols+j] >= dp[i*cols+j+1]:
			i++
		default:
			j++
		}
	}
}

func markBagOfWordsKept(baseMid, liveMid []string, keptOut []bool) {
	counts := make(map[string]int, len(liveMid))
	for _, w := range liveMid {
		counts[w]++
	}
	for i, w := range baseMid {
		if counts[w] > 0 {
			keptOut[i] = true
			counts[w]--
		}
	}
}

func applyWordDiffMarks(tokens []DiffToken, wordTokIdx []int, keptBase []bool) int {
	keptCount := 0
	for i, tokIdx := range wordTokIdx {
		if keptBase[i] {
			tokens[tokIdx].Kind = DiffKept
			keptCount++
		} else {
			tokens[tokIdx].Kind = DiffRemoved
		}
	}
	return keptCount
}

func applySeparatorDiffMarks(tokens []DiffToken) {
	for i := range tokens {
		if tokens[i].IsWord {
			continue
		}
		prevRemoved := i > 0 && tokens[i-1].IsWord && tokens[i-1].Kind == DiffRemoved
		nextRemoved := i+1 < len(tokens) && tokens[i+1].IsWord && tokens[i+1].Kind == DiffRemoved
		if prevRemoved && nextRemoved {
			tokens[i].Kind = DiffRemoved
		} else {
			tokens[i].Kind = DiffKept
		}
	}
}

func proportionalIndex(liveIdx, liveTotal, nBase int) int {
	if nBase <= 1 {
		return 0
	}
	if liveTotal <= 1 {
		return clampRange(liveIdx, 0, nBase-1)
	}
	scaled := math.Round(float64(liveIdx*(nBase-1)) / float64(liveTotal-1))
	return clampRange(int(scaled), 0, nBase-1)
}

func significantWordSet(s string) map[string]struct{} {
	words := extractNormalizedWords(s)
	if len(words) == 0 {
		return nil
	}
	set := make(map[string]struct{}, len(words))
	for _, w := range words {
		if utf8.RuneCountInString(w) >= diffAlignMinWordLen {
			set[w] = struct{}{}
		}
	}
	return set
}

func jaccardSimilarity(a, b map[string]struct{}) float64 {
	if len(a) == 0 || len(b) == 0 {
		return 0
	}
	small, large := a, b
	if len(a) > len(b) {
		small, large = b, a
	}
	inter := 0
	for w := range small {
		if _, ok := large[w]; ok {
			inter++
		}
	}
	union := len(a) + len(b) - inter
	if union == 0 {
		return 0
	}
	return float64(inter) / float64(union)
}

func absInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}
