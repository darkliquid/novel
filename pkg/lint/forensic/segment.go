package forensic

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	defaultExcerptRunes   = 120
	ellipsisRune          = "…"
	minWordCharsForNumber = 1
	quotePairEnds         = 2
	maxDottedAbbrevLen    = 5
)

// WordToken captures one Unicode word token with exact byte offsets in its source string.
type WordToken struct {
	Text      string
	Lower     string
	StartByte int
	EndByte   int
	Index     int
}

// ByteSpan represents a half-open [Start, End) byte interval inside a paragraph string.
type ByteSpan struct {
	Start int
	End   int
}

// Segmenter performs Unicode-aware tokenization, dialogue masking, and
// abbreviation-aware sentence splitting driven by a language pack.
type Segmenter struct {
	wordRe      *regexp.Regexp
	quotePairs  [][2]string
	abbrevSet   map[string]bool
	quoteTokens map[rune]bool
}

// NewSegmenter builds a Segmenter from a RulePack's quote pairs and abbreviations.
func NewSegmenter(quotePairs [][2]string, abbreviations []string) *Segmenter {
	if len(quotePairs) == 0 {
		quotePairs = [][2]string{{"“", "”"}, {`"`, `"`}}
	}
	abbrevs := make(map[string]bool, len(abbreviations))
	for _, a := range abbreviations {
		clean := strings.ToLower(strings.TrimSpace(a))
		clean = strings.TrimSuffix(clean, ".")
		if clean != "" {
			abbrevs[clean] = true
		}
	}
	qRunes := make(map[rune]bool, len(quotePairs)*quotePairEnds)
	for _, pair := range quotePairs {
		for _, s := range pair {
			if r, _ := utf8.DecodeRuneInString(s); r != utf8.RuneError {
				qRunes[r] = true
			}
		}
	}
	return &Segmenter{
		wordRe:      regexp.MustCompile(`[\p{L}]+(?:['’\-][\p{L}]+)*`),
		quotePairs:  quotePairs,
		abbrevSet:   abbrevs,
		quoteTokens: qRunes,
	}
}

// Tokenize extracts Unicode word tokens with exact byte offsets.
func (s *Segmenter) Tokenize(text string) []WordToken {
	locs := s.wordRe.FindAllStringIndex(text, -1)
	if len(locs) == 0 {
		return nil
	}
	out := make([]WordToken, 0, len(locs))
	for i, loc := range locs {
		tok := text[loc[0]:loc[1]]
		out = append(out, WordToken{
			Text:      tok,
			Lower:     strings.ToLower(tok),
			StartByte: loc[0],
			EndByte:   loc[1],
			Index:     i,
		})
	}
	return out
}

// CountWords counts Unicode word tokens in text.
func (s *Segmenter) CountWords(text string) int {
	return len(s.wordRe.FindAllStringIndex(text, -1))
}

// FindDialogueSpans locates quoted dialogue spans inside a single paragraph using
// the configured language-pack quote pairs.
func (s *Segmenter) FindDialogueSpans(text string) []ByteSpan {
	var spans []ByteSpan
	i := 0
	for i < len(text) {
		openLen, closeStr, matched := s.matchQuoteOpen(text, i)
		if !matched {
			_, sz := utf8.DecodeRuneInString(text[i:])
			i += sz
			continue
		}
		searchStart := i + openLen
		relClose := strings.Index(text[searchStart:], closeStr)
		if relClose < 0 {
			// Unclosed dialogue quote (e.g. multi-paragraph speech): mask until paragraph end.
			spans = append(spans, ByteSpan{Start: i, End: len(text)})
			break
		}
		end := searchStart + relClose + len(closeStr)
		spans = append(spans, ByteSpan{Start: i, End: end})
		i = end
	}
	return spans
}

func (s *Segmenter) matchQuoteOpen(text string, pos int) (int, string, bool) {
	for _, pair := range s.quotePairs {
		openStr, closeStr := pair[0], pair[1]
		if openStr == "" || closeStr == "" {
			continue
		}
		if strings.HasPrefix(text[pos:], openStr) {
			return len(openStr), closeStr, true
		}
	}
	return 0, "", false
}

// MaskDialogueKeepOffsets replaces quoted dialogue spans with ASCII spaces
// (preserving newlines and exact byte lengths for all non-dialogue segments).
func (s *Segmenter) MaskDialogueKeepOffsets(text string, spans []ByteSpan) string {
	if len(spans) == 0 {
		return text
	}
	var sb strings.Builder
	sb.Grow(len(text))
	cur := 0
	for _, sp := range spans {
		if sp.Start > cur {
			sb.WriteString(text[cur:sp.Start])
		}
		for _, b := range []byte(text[sp.Start:sp.End]) {
			if b == '\n' {
				sb.WriteByte('\n')
			} else {
				sb.WriteByte(' ')
			}
		}
		cur = sp.End
	}
	if cur < len(text) {
		sb.WriteString(text[cur:])
	}
	return sb.String()
}

// ExtractDialogueKeepOffsets masks everything outside quoted dialogue spans with spaces.
func (s *Segmenter) ExtractDialogueKeepOffsets(text string, spans []ByteSpan) string {
	if len(spans) == 0 {
		return ""
	}
	var sb strings.Builder
	sb.Grow(len(text))
	cur := 0
	for _, sp := range spans {
		for _, b := range []byte(text[cur:sp.Start]) {
			if b == '\n' {
				sb.WriteByte('\n')
			} else {
				sb.WriteByte(' ')
			}
		}
		sb.WriteString(text[sp.Start:sp.End])
		cur = sp.End
	}
	if cur < len(text) {
		for _, b := range []byte(text[cur:]) {
			if b == '\n' {
				sb.WriteByte('\n')
			} else {
				sb.WriteByte(' ')
			}
		}
	}
	return sb.String()
}

// SplitSentences splits a paragraph into trimmed non-empty sentences while
// respecting language-pack abbreviations (e.g. Mr., Dr., U.S., a.m.) and ellipses.
func (s *Segmenter) SplitSentences(text string) []string {
	cleaned := strings.Join(strings.Fields(text), " ")
	if cleaned == "" {
		return nil
	}
	var out []string
	start := 0
	i := 0
	for i < len(cleaned) {
		r, sz := utf8.DecodeRuneInString(cleaned[i:])
		if !isSentenceTerminal(r) {
			i += sz
			continue
		}
		end := s.consumeTerminalCluster(cleaned, i)
		if r == '.' && s.isAbbreviationBoundary(cleaned[start:i]) {
			i = end
			continue
		}
		// Require whitespace or end-of-string after terminal punctuation cluster.
		if end < len(cleaned) {
			nextR, _ := utf8.DecodeRuneInString(cleaned[end:])
			if !unicode.IsSpace(nextR) {
				i = end
				continue
			}
		}
		part := strings.TrimSpace(cleaned[start:end])
		if part != "" && s.CountWords(part) >= minWordCharsForNumber {
			out = append(out, part)
		}
		start = end
		for start < len(cleaned) {
			sr, ssz := utf8.DecodeRuneInString(cleaned[start:])
			if !unicode.IsSpace(sr) {
				break
			}
			start += ssz
		}
		i = start
	}
	if start < len(cleaned) {
		tail := strings.TrimSpace(cleaned[start:])
		if tail != "" && s.CountWords(tail) >= minWordCharsForNumber {
			out = append(out, tail)
		}
	}
	return out
}

func (s *Segmenter) consumeTerminalCluster(text string, pos int) int {
	end := pos
	for end < len(text) {
		r, sz := utf8.DecodeRuneInString(text[end:])
		if isSentenceTerminal(r) || s.quoteTokens[r] || r == ')' || r == ']' || r == '\'' || r == '’' {
			end += sz
			continue
		}
		break
	}
	return end
}

func (s *Segmenter) isAbbreviationBoundary(beforeDot string) bool {
	trimmed := strings.TrimRight(beforeDot, " \t")
	if trimmed == "" {
		return false
	}
	// Extract the last whitespace-delimited token before the dot.
	lastIdx := strings.LastIndexAny(trimmed, " \t(\"[“«„")
	tok := trimmed
	if lastIdx >= 0 {
		tok = trimmed[lastIdx+1:]
	}
	lower := strings.ToLower(tok)
	if s.abbrevSet[lower] {
		return true
	}
	// Single capital letter initial (e.g. "J. K. Rowling" or "U.S.").
	if utf8.RuneCountInString(tok) == 1 {
		r, _ := utf8.DecodeRuneInString(tok)
		if unicode.IsLetter(r) {
			return true
		}
	}
	// Dotted initials like "U.S" or "a.m" or "p.m".
	if strings.Contains(lower, ".") && len(lower) <= maxDottedAbbrevLen {
		return true
	}
	return false
}

// StartsWithQuote reports whether text begins with any configured opening quote.
func (s *Segmenter) StartsWithQuote(text string) bool {
	trimmed := strings.TrimSpace(text)
	for _, pair := range s.quotePairs {
		if pair[0] != "" && strings.HasPrefix(trimmed, pair[0]) {
			return true
		}
	}
	return false
}

func isSentenceTerminal(r rune) bool {
	return r == '.' || r == '!' || r == '?' || r == '…'
}

// TruncateExcerpt collapses whitespace and trims s to maxRunes with a trailing ellipsis.
func TruncateExcerpt(s string, maxRunes int) string {
	if maxRunes <= 0 {
		maxRunes = defaultExcerptRunes
	}
	s = strings.Join(strings.Fields(s), " ")
	runes := []rune(s)
	if len(runes) <= maxRunes {
		return s
	}
	return string(runes[:maxRunes-1]) + ellipsisRune
}

// MaskSpansWithSpaces replaces byte spans in text with ASCII spaces preserving byte offsets.
func MaskSpansWithSpaces(text string, spans []ByteSpan) string {
	if len(spans) == 0 {
		return text
	}
	buf := []byte(text)
	for _, sp := range spans {
		lo := max(0, sp.Start)
		hi := min(len(buf), sp.End)
		for i := lo; i < hi; i++ {
			if buf[i] != '\n' {
				buf[i] = ' '
			}
		}
	}
	return string(buf)
}
