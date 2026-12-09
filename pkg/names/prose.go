package names

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/darkliquid/novel/pkg/storage"
)

const (
	proseExcerptMaxChars   = 140
	proseExcerptHalfChars  = 70
	proseExcerptMidDivisor = 2
	scopeBook              = "book"
)

type proseCandidate struct {
	raw           string
	startByte     int
	endByte       int
	sentenceStart bool
	wordCount     int
}

type proseToken struct {
	text           string
	clean          string
	startByte      int
	endByte        int
	opensQuote     bool
	endsPhrase     bool
	endsSentence   bool
	startsWithCaps bool
}

type proseDedupKey struct {
	normalized string
	chapterID  string
}

func scanProjectProse(proj *storage.Project, knownNormalized map[string]bool) ([]NameEntry, error) {
	chapters, err := proj.LoadAllChapters()
	if err != nil {
		return nil, err
	}

	seen := make(map[proseDedupKey]bool)
	var entries []NameEntry

	for _, ch := range chapters {
		for _, sc := range ch.Scenes {
			for _, p := range sc.Paragraphs {
				entries = appendParagraphProseHits(
					entries, proj, ch.ID, sc.GlobalNum, p.Index, p.PlainText, knownNormalized, seen,
				)
			}
		}
	}

	return entries, nil
}

func appendParagraphProseHits(
	dst []NameEntry,
	proj *storage.Project,
	chapterID string,
	sceneNum int,
	paraIdx int,
	plainText string,
	knownNormalized map[string]bool,
	seen map[proseDedupKey]bool,
) []NameEntry {
	for _, cand := range extractParagraphProperNouns(plainText) {
		norm := NormalizeName(cand.raw)
		if norm == "" || knownNormalized[norm] {
			continue
		}
		tokens := ExtractDistinctiveTokens(cand.raw)
		if len(tokens) == 0 {
			continue
		}
		key := proseDedupKey{normalized: norm, chapterID: chapterID}
		if seen[key] {
			continue
		}
		seen[key] = true
		dst = append(dst, NameEntry{
			RawName:      cand.raw,
			Normalized:   norm,
			Tokens:       tokens,
			SourceScope:  scopeBook,
			SourceRoot:   proj.Root,
			BookID:       proj.Manifest.ID,
			BookTitle:    proj.Manifest.Title,
			FromProse:    true,
			ChapterID:    chapterID,
			SceneNum:     sceneNum,
			ParagraphIdx: paraIdx,
			Excerpt:      buildExcerpt(plainText, cand.startByte, cand.endByte),
		})
	}
	return dst
}

func extractParagraphProperNouns(text string) []proseCandidate {
	tokens := tokenizeProse(text)
	var out []proseCandidate

	atSentenceStart := true
	i := 0
	for i < len(tokens) {
		tok := tokens[i]
		isSentStart := atSentenceStart || tok.opensQuote

		if !tok.startsWithCaps || tok.clean == "" {
			atSentenceStart = tok.endsSentence
			i++
			continue
		}

		if isSentStart && isCommonSentenceStarter(strings.ToLower(tok.clean)) {
			atSentenceStart = tok.endsSentence
			i++
			continue
		}

		cand, nextIdx, endedSentence := collectCapitalizedRun(tokens, i, isSentStart)
		if cand.wordCount > 1 || !cand.sentenceStart || !isCommonSentenceStarter(strings.ToLower(cand.raw)) {
			out = append(out, cand)
		}
		atSentenceStart = endedSentence
		i = nextIdx
	}

	return out
}

func collectCapitalizedRun(tokens []proseToken, startIdx int, sentStart bool) (proseCandidate, int, bool) {
	endIdx := startIdx
	for endIdx+1 < len(tokens) {
		curr := tokens[endIdx]
		if curr.endsPhrase || curr.endsSentence {
			break
		}
		next := tokens[endIdx+1]
		if !next.startsWithCaps || next.clean == "" || next.opensQuote {
			break
		}
		endIdx++
	}

	parts := make([]string, 0, endIdx-startIdx+1)
	for j := startIdx; j <= endIdx; j++ {
		parts = append(parts, tokens[j].clean)
	}

	cand := proseCandidate{
		raw:           strings.Join(parts, " "),
		startByte:     tokens[startIdx].startByte,
		endByte:       tokens[endIdx].endByte,
		sentenceStart: sentStart,
		wordCount:     len(parts),
	}
	return cand, endIdx + 1, tokens[endIdx].endsSentence
}

func tokenizeProse(text string) []proseToken {
	var tokens []proseToken
	n := len(text)
	i := 0
	for i < n {
		r, size := utf8.DecodeRuneInString(text[i:])
		if unicode.IsSpace(r) {
			i += size
			continue
		}
		start := i
		for i < n {
			r, size = utf8.DecodeRuneInString(text[i:])
			if unicode.IsSpace(r) {
				break
			}
			i += size
		}
		tokens = append(tokens, classifyProseToken(text[start:i], start, i))
	}
	return tokens
}

func classifyProseToken(raw string, startByte, endByte int) proseToken {
	opensQuote := hasLeadingQuote(raw)
	clean := trimEdgePunct(raw)

	startsCaps := false
	if clean != "" {
		first, _ := utf8.DecodeRuneInString(clean)
		startsCaps = unicode.IsUpper(first)
	}

	endsSent := hasSentenceEndPunct(raw, clean)
	endsPhrase := endsSent || hasPhraseBreakPunct(raw, clean)

	return proseToken{
		text:           raw,
		clean:          clean,
		startByte:      startByte,
		endByte:        endByte,
		opensQuote:     opensQuote,
		endsPhrase:     endsPhrase,
		endsSentence:   endsSent,
		startsWithCaps: startsCaps,
	}
}

func hasLeadingQuote(raw string) bool {
	if raw == "" {
		return false
	}
	r, _ := utf8.DecodeRuneInString(raw)
	switch r {
	case '"', '\u201c', '\'', '\u2018', '(', '[':
		return true
	default:
		return false
	}
}

func trimEdgePunct(raw string) string {
	return strings.TrimFunc(raw, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
}

func hasSentenceEndPunct(raw, clean string) bool {
	if isAbbrevTitle(clean) && strings.HasSuffix(raw, ".") {
		return false
	}
	trimmed := strings.TrimRight(raw, "\"\u201d'\u2019)]")
	if trimmed == "" {
		return false
	}
	last, _ := utf8.DecodeLastRuneInString(trimmed)
	return last == '.' || last == '!' || last == '?'
}

func hasPhraseBreakPunct(raw, clean string) bool {
	if isAbbrevTitle(clean) && strings.HasSuffix(raw, ".") {
		return false
	}
	last, _ := utf8.DecodeLastRuneInString(raw)
	switch last {
	case ',', ';', ':', '.', '!', '?', '"', '\u201d', ')', ']', '\u2014', '\u2013':
		return true
	default:
		return false
	}
}

func isAbbrevTitle(clean string) bool {
	switch strings.ToLower(clean) {
	case "mr", "mrs", "ms", "dr", "prof", "rev", "st", "sgt", "capt", "lt", "gen", "col":
		return true
	default:
		return false
	}
}

func buildExcerpt(text string, startByte, endByte int) string {
	runes := []rune(text)
	if len(runes) <= proseExcerptMaxChars {
		return strings.TrimSpace(text)
	}

	matchStartRune := utf8.RuneCountInString(text[:startByte])
	matchEndRune := utf8.RuneCountInString(text[:endByte])
	mid := (matchStartRune + matchEndRune) / proseExcerptMidDivisor

	winStart := max(mid-proseExcerptHalfChars, 0)
	winEnd := min(winStart+proseExcerptMaxChars, len(runes))
	if winEnd-winStart < proseExcerptMaxChars {
		winStart = max(winEnd-proseExcerptMaxChars, 0)
	}

	excerpt := strings.TrimSpace(string(runes[winStart:winEnd]))
	if winStart > 0 {
		excerpt = "..." + excerpt
	}
	if winEnd < len(runes) {
		excerpt += "..."
	}
	return excerpt
}

func isCommonSentenceStarter(lower string) bool {
	switch lower {
	case "the", "she", "he", "they", "when", "after", "before", "inside", "outside",
		"then", "still", "only", "even", "once", "never", "always", "just", "here",
		"there", "what", "where", "why", "how", "this", "that", "these", "those",
		"some", "many", "most", "every", "each", "both", "either", "neither", "all",
		"no", "not", "yes", "well", "now", "but", "and", "or", "yet", "so", "if", "as",
		"in", "on", "at", "to", "for", "from", "with", "by", "into", "over", "under",
		"between", "through", "during", "until", "while", "although", "because",
		"since", "though", "unless", "however", "meanwhile", "suddenly", "finally",
		"slowly", "quickly", "quietly", "perhaps", "maybe", "almost", "already",
		"again", "back", "down", "up", "out", "off", "away", "one", "two", "three",
		"four", "five", "first", "second", "third", "last", "next", "another", "other",
		"someone", "anyone", "everyone", "nobody", "nothing", "something", "everything",
		"i", "it", "we", "you", "his", "her", "my", "our", "your", "their", "its":
		return true
	default:
		return false
	}
}
