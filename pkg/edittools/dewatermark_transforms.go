package edittools

import (
	"math/rand/v2"
	"regexp"
	"strings"
	"unicode"

	"github.com/darkliquid/novel/pkg/lint/forensic"
)

const (
	emDashToken          = " \u2014 "
	minWordsForClause    = 3
	minSentencesForSwap  = 3
	maxEditRateCap       = 0.95
	halfProbability      = 0.5
	commaSpace           = ", "
	periodSpace          = ". "
	semicolonSpace       = "; "
	minWordsAfterSwap    = 2
	maxInsertionsPerPara = 6
)

type textSegment struct {
	text       string
	isDialogue bool
}

func splitDialogueSegments(text string, seg *forensic.Segmenter, preserveDialogue bool) []textSegment {
	if !preserveDialogue || text == "" {
		return []textSegment{{text: text, isDialogue: false}}
	}
	spans := seg.FindDialogueSpans(text)
	if len(spans) == 0 {
		return []textSegment{{text: text, isDialogue: false}}
	}
	out := make([]textSegment, 0, len(spans)*minWordsForWindow+1)
	cur := 0
	for _, sp := range spans {
		if sp.Start > cur {
			out = append(out, textSegment{text: text[cur:sp.Start], isDialogue: false})
		}
		out = append(out, textSegment{text: text[sp.Start:sp.End], isDialogue: true})
		cur = sp.End
	}
	if cur < len(text) {
		out = append(out, textSegment{text: text[cur:], isDialogue: false})
	}
	return out
}

func applyToNonDialogue(
	text string,
	seg *forensic.Segmenter,
	preserveDialogue bool,
	fn func(string) string,
) string {
	segments := splitDialogueSegments(text, seg, preserveDialogue)
	var sb strings.Builder
	sb.Grow(len(text))
	for _, s := range segments {
		if s.isDialogue || s.text == "" {
			sb.WriteString(s.text)
			continue
		}
		sb.WriteString(fn(s.text))
	}
	return sb.String()
}

// applyRestructurePass performs deterministic clause fronting, tailing, and compound-sentence splitting.
func applyRestructurePass(
	text string,
	seg *forensic.Segmenter,
	lex *dewatermarkLexicon,
	opts DewatermarkOptions,
	rng *rand.Rand,
	counts *DewatermarkOpCounts,
) string {
	sentences := seg.SplitSentences(text)
	if len(sentences) == 0 {
		return text
	}
	changed := false
	out := make([]string, 0, len(sentences))
	for _, sent := range sentences {
		if opts.PreserveDialogue && len(seg.FindDialogueSpans(sent)) > 0 {
			out = append(out, sent)
			continue
		}
		if rng.Float64() > opts.Intensity {
			out = append(out, sent)
			continue
		}
		if updated, ok := flipSubordinateClause(sent, seg, lex); ok {
			out = append(out, updated)
			counts.Restructure++
			changed = true
			continue
		}
		if parts, ok := splitCompoundSentence(sent, seg); ok {
			out = append(out, parts...)
			counts.Restructure++
			changed = true
			continue
		}
		out = append(out, sent)
	}
	if !changed {
		return text
	}
	return strings.Join(out, " ")
}

func flipSubordinateClause(sent string, seg *forensic.Segmenter, lex *dewatermarkLexicon) (string, bool) {
	if len(sent) < minSentenceWordsForSplit {
		return "", false
	}
	term := ""
	last := sent[len(sent)-1]
	if last == '.' || last == '!' || last == '?' {
		term = string(last)
		sent = sent[:len(sent)-1]
	}
	if rebuilt, ok := flipLeadingSubordinateClause(sent, term, seg, lex); ok {
		return rebuilt, true
	}
	return flipTrailingSubordinateClause(sent, term, seg, lex)
}

func flipLeadingSubordinateClause(
	sent, term string,
	seg *forensic.Segmenter,
	lex *dewatermarkLexicon,
) (string, bool) {
	firstSpace := strings.IndexByte(sent, ' ')
	if firstSpace <= 0 {
		return "", false
	}
	firstWord := strings.ToLower(sent[:firstSpace])
	if !lex.subordinators[firstWord] {
		return "", false
	}
	commaIdx := strings.Index(sent, commaSpace)
	if commaIdx <= firstSpace {
		return "", false
	}
	subPart := strings.TrimSpace(sent[:commaIdx])
	mainPart := strings.TrimSpace(sent[commaIdx+len(commaSpace):])
	if seg.CountWords(subPart) < minWordsForClause || seg.CountWords(mainPart) < minWordsForClause {
		return "", false
	}
	return upperFirstRune(mainPart) + commaSpace + lowerFirstRune(subPart) + term, true
}

func flipTrailingSubordinateClause(
	sent, term string,
	seg *forensic.Segmenter,
	lex *dewatermarkLexicon,
) (string, bool) {
	lower := strings.ToLower(sent)
	for _, sub := range lex.subordinatorList {
		needle := commaSpace + sub + " "
		idx := strings.Index(lower, needle)
		if idx <= 0 {
			continue
		}
		mainPart := strings.TrimSpace(sent[:idx])
		subPart := strings.TrimSpace(sent[idx+len(commaSpace):])
		if seg.CountWords(mainPart) >= minWordsForClause && seg.CountWords(subPart) >= minWordsForClause {
			return upperFirstRune(subPart) + commaSpace + lowerFirstRune(mainPart) + term, true
		}
	}
	return "", false
}

func splitCompoundSentence(sent string, seg *forensic.Segmenter) ([]string, bool) {
	if seg.CountWords(sent) < minSentenceWordsForSplit {
		return nil, false
	}
	term := "."
	body := sent
	last := sent[len(sent)-1]
	if last == '.' || last == '!' || last == '?' {
		term = string(last)
		body = sent[:len(sent)-1]
	}
	for _, conj := range []string{", and ", ", but ", ", so "} {
		idx := strings.Index(body, conj)
		if idx <= 0 {
			continue
		}
		left := strings.TrimSpace(body[:idx])
		right := strings.TrimSpace(body[idx+len(conj):])
		if seg.CountWords(left) >= minClauseWordsForRestructure+1 &&
			seg.CountWords(right) >= minClauseWordsForRestructure+1 {
			return []string{left + ".", upperFirstRune(right) + term}, true
		}
	}
	return nil, false
}

// applyReorderPass swaps symmetric coordinate pairs, migrates mobile adverbs, and optionally shuffles interior sentences.
func applyReorderPass(
	text string,
	seg *forensic.Segmenter,
	lex *dewatermarkLexicon,
	opts DewatermarkOptions,
	rng *rand.Rand,
	counts *DewatermarkOpCounts,
) string {
	updated := applyToNonDialogue(text, seg, opts.PreserveDialogue, func(chunk string) string {
		chunk = swapCoordinatedPairs(chunk, lex, opts.Intensity, rng, counts)
		chunk = migrateMobileAdverbs(chunk, lex, opts.Intensity, rng, counts)
		return chunk
	})
	if opts.AllowSentenceReorder {
		updated = shuffleInteriorSentences(updated, seg, opts.PreserveDialogue, rng, counts)
	}
	return updated
}

func swapCoordinatedPairs(
	chunk string,
	lex *dewatermarkLexicon,
	intensity float64,
	rng *rand.Rand,
	counts *DewatermarkOpCounts,
) string {
	re := regexp.MustCompile(`\b([A-Za-z]{3,})\s+(and|or)\s+([a-z]{3,})\b`)
	locs := re.FindAllStringSubmatchIndex(chunk, -1)
	if len(locs) == 0 {
		return chunk
	}
	var sb strings.Builder
	last := 0
	for _, m := range locs {
		sb.WriteString(chunk[last:m[0]])
		left := chunk[m[2]:m[3]]
		conj := chunk[m[4]:m[5]]
		right := chunk[m[6]:m[7]]
		if lex.symmetricPairs[strings.ToLower(conj)] &&
			!unicode.IsUpper(rune(left[0])) &&
			rng.Float64() < intensity {
			sb.WriteString(right)
			sb.WriteByte(' ')
			sb.WriteString(conj)
			sb.WriteByte(' ')
			sb.WriteString(left)
			counts.Reorder++
		} else {
			sb.WriteString(chunk[m[0]:m[1]])
		}
		last = m[1]
	}
	sb.WriteString(chunk[last:])
	return sb.String()
}

func migrateMobileAdverbs(
	chunk string,
	lex *dewatermarkLexicon,
	intensity float64,
	rng *rand.Rand,
	counts *DewatermarkOpCounts,
) string {
	// Shift "Subj adverb verb" -> "Adverb, subj verb" when safe.
	re := regexp.MustCompile(`\b([A-Z][a-z]+)\s+([a-z]+ly)\s+([a-z]{3,})\b`)
	locs := re.FindAllStringSubmatchIndex(chunk, -1)
	if len(locs) == 0 {
		return chunk
	}
	var sb strings.Builder
	last := 0
	for _, m := range locs {
		sb.WriteString(chunk[last:m[0]])
		subj := chunk[m[2]:m[3]]
		adv := chunk[m[4]:m[5]]
		verb := chunk[m[6]:m[7]]
		if lex.mobileAdverbs[strings.ToLower(adv)] && rng.Float64() < intensity {
			sb.WriteString(upperFirstRune(adv))
			sb.WriteString(commaSpace)
			sb.WriteString(lowerFirstRune(subj))
			sb.WriteByte(' ')
			sb.WriteString(verb)
			counts.Reorder++
		} else {
			sb.WriteString(chunk[m[0]:m[1]])
		}
		last = m[1]
	}
	sb.WriteString(chunk[last:])
	return sb.String()
}

func shuffleInteriorSentences(
	text string,
	seg *forensic.Segmenter,
	preserveDialogue bool,
	rng *rand.Rand,
	counts *DewatermarkOpCounts,
) string {
	sentences := seg.SplitSentences(text)
	if len(sentences) < minSentencesForSwap {
		return text
	}
	if preserveDialogue {
		for _, s := range sentences {
			if len(seg.FindDialogueSpans(s)) > 0 {
				return text
			}
		}
	}
	middle := append([]string(nil), sentences[1:len(sentences)-1]...)
	if len(middle) < minWordsAfterSwap {
		return text
	}
	rng.Shuffle(len(middle), func(i, j int) {
		middle[i], middle[j] = middle[j], middle[i]
	})
	rebuilt := make([]string, 0, len(sentences))
	rebuilt = append(rebuilt, sentences[0])
	rebuilt = append(rebuilt, middle...)
	rebuilt = append(rebuilt, sentences[len(sentences)-1])
	counts.Reorder++
	return strings.Join(rebuilt, " ")
}

// applySubstitutePass applies contraction toggling, em-dash variation, and synonym/discourse swaps.
func applySubstitutePass(
	text string,
	seg *forensic.Segmenter,
	lex *dewatermarkLexicon,
	opts DewatermarkOptions,
	rng *rand.Rand,
	counts *DewatermarkOpCounts,
) string {
	return applyToNonDialogue(text, seg, opts.PreserveDialogue, func(chunk string) string {
		chunk = toggleContractions(chunk, lex, opts.Intensity, rng, counts)
		chunk = varyEmDash(chunk, opts.Intensity, rng, counts)
		chunk = substituteLexiconWords(chunk, seg, lex, opts.Intensity, rng, counts)
		return chunk
	})
}

func toggleContractions(
	chunk string,
	lex *dewatermarkLexicon,
	intensity float64,
	rng *rand.Rand,
	counts *DewatermarkOpCounts,
) string {
	for _, pair := range lex.contractions {
		if rng.Float64() > intensity {
			continue
		}
		expanded, contracted := pair[0], pair[1]
		if rng.Float64() < halfProbability {
			re := regexp.MustCompile(`(?i)\b` + regexp.QuoteMeta(expanded) + `\b`)
			if loc := re.FindStringIndex(chunk); loc != nil {
				repl := matchWordCase(chunk[loc[0]:loc[1]], contracted)
				chunk = chunk[:loc[0]] + repl + chunk[loc[1]:]
				counts.Substitute++
			}
		} else {
			re := regexp.MustCompile(`(?i)\b` + regexp.QuoteMeta(contracted) + `\b`)
			if loc := re.FindStringIndex(chunk); loc != nil {
				repl := matchWordCase(chunk[loc[0]:loc[1]], expanded)
				chunk = chunk[:loc[0]] + repl + chunk[loc[1]:]
				counts.Substitute++
			}
		}
	}
	return chunk
}

func varyEmDash(chunk string, intensity float64, rng *rand.Rand, counts *DewatermarkOpCounts) string {
	if !strings.Contains(chunk, emDashToken) {
		return chunk
	}
	for {
		idx := strings.Index(chunk, emDashToken)
		if idx < 0 || rng.Float64() > intensity {
			break
		}
		repl := semicolonSpace
		if rng.Float64() < halfProbability {
			repl = commaSpace
		}
		chunk = chunk[:idx] + repl + chunk[idx+len(emDashToken):]
		counts.Substitute++
	}
	return chunk
}

func substituteLexiconWords(
	chunk string,
	seg *forensic.Segmenter,
	lex *dewatermarkLexicon,
	intensity float64,
	rng *rand.Rand,
	counts *DewatermarkOpCounts,
) string {
	tokens := seg.Tokenize(chunk)
	if len(tokens) == 0 {
		return chunk
	}
	var sb strings.Builder
	sb.Grow(len(chunk))
	last := 0
	for _, tok := range tokens {
		sb.WriteString(chunk[last:tok.StartByte])
		if rng.Float64() < intensity {
			if repl, ok := lex.pickSynonym(tok.Text, rng); ok {
				sb.WriteString(repl)
				counts.Substitute++
				last = tok.EndByte
				continue
			}
		}
		sb.WriteString(tok.Text)
		last = tok.EndByte
	}
	sb.WriteString(chunk[last:])
	return sb.String()
}

// applyDeletePass removes redundant filler modifiers and optional complementizer "that".
func applyDeletePass(
	text string,
	seg *forensic.Segmenter,
	lex *dewatermarkLexicon,
	opts DewatermarkOptions,
	rng *rand.Rand,
	counts *DewatermarkOpCounts,
) string {
	return applyToNonDialogue(text, seg, opts.PreserveDialogue, func(chunk string) string {
		// Remove optional complementizer "that" after cognitive/reporting verbs.
		for _, verb := range lex.cognitiveVerbList {
			if rng.Float64() > opts.Intensity {
				continue
			}
			pat := regexp.MustCompile(`(?i)\b(` + regexp.QuoteMeta(verb) + `)\s+that\b`)
			if loc := pat.FindStringSubmatchIndex(chunk); loc != nil {
				chunk = chunk[:loc[0]] + chunk[loc[2]:loc[3]] + chunk[loc[1]:]
				counts.Delete++
			}
		}
		// Remove redundant intensifiers/fillers.
		for _, filler := range lex.redundantFillerList {
			if rng.Float64() > opts.Intensity {
				continue
			}
			pat := regexp.MustCompile(`\s+\b` + regexp.QuoteMeta(filler) + `\b`)
			if loc := pat.FindStringIndex(chunk); loc != nil {
				chunk = chunk[:loc[0]] + chunk[loc[1]:]
				counts.Delete++
			}
		}
		return chunk
	})
}

// applyGapInsertPass inserts light syntactic tokens into untouched n-gram runs of length >= ngramLen.
func applyGapInsertPass(
	origText string,
	currentText string,
	seg *forensic.Segmenter,
	lex *dewatermarkLexicon,
	opts DewatermarkOptions,
	rng *rand.Rand,
	counts *DewatermarkOpCounts,
) string {
	origTokens := seg.Tokenize(origText)
	curTokens := seg.Tokenize(currentText)
	if len(curTokens) < opts.NGramLen || len(origTokens) < opts.NGramLen {
		return currentText
	}
	untouched := findUntouchedTokenRuns(origTokens, curTokens, opts.NGramLen)
	if len(untouched) == 0 {
		return currentText
	}

	return applyToNonDialogue(currentText, seg, opts.PreserveDialogue, func(chunk string) string {
		updated, inserted := insertThatInChunk(chunk, seg, lex, untouched, counts)
		if inserted == 0 && len(untouched) >= opts.NGramLen {
			updated = insertSentenceOpenerInChunk(updated, seg, lex, rng, counts)
		}
		return updated
	})
}

func insertThatInChunk(
	chunk string,
	seg *forensic.Segmenter,
	lex *dewatermarkLexicon,
	untouched map[string]bool,
	counts *DewatermarkOpCounts,
) (string, int) {
	inserted := 0
	for _, tok := range seg.Tokenize(chunk) {
		if inserted >= maxInsertionsPerPara {
			break
		}
		if !untouched[tok.Lower] || !lex.cognitiveVerbs[tok.Lower] {
			continue
		}
		pat := regexp.MustCompile(`(?i)\b(` + regexp.QuoteMeta(tok.Text) + `)\s+([a-z]{2,})\b`)
		loc := pat.FindStringSubmatchIndex(chunk)
		if loc == nil {
			continue
		}
		nextWord := strings.ToLower(chunk[loc[4]:loc[5]])
		if nextWord == "that" || nextWord == "to" || nextWord == "about" {
			continue
		}
		chunk = chunk[:loc[3]] + " that" + chunk[loc[3]:]
		counts.Insert++
		inserted++
	}
	return chunk, inserted
}

func insertSentenceOpenerInChunk(
	chunk string,
	seg *forensic.Segmenter,
	lex *dewatermarkLexicon,
	rng *rand.Rand,
	counts *DewatermarkOpCounts,
) string {
	leadWS, trimmed, trailWS := splitOuterWhitespace(chunk)
	sentences := seg.SplitSentences(trimmed)
	if len(sentences) == 0 {
		return chunk
	}
	idx := rng.IntN(len(sentences))
	opener := lex.sentenceOpeners[rng.IntN(len(lex.sentenceOpeners))]
	if len(sentences[idx]) == 0 || !unicode.IsUpper(rune(sentences[idx][0])) ||
		startsWithAnyOpener(sentences[idx], lex.sentenceOpeners) {
		return chunk
	}
	sentences[idx] = opener + " " + lowerFirstRune(sentences[idx])
	counts.Insert++
	return leadWS + strings.Join(sentences, " ") + trailWS
}

func splitOuterWhitespace(s string) (string, string, string) {
	trimmedLeft := strings.TrimLeftFunc(s, unicode.IsSpace)
	leadWS := s[:len(s)-len(trimmedLeft)]
	trimmed := strings.TrimRightFunc(trimmedLeft, unicode.IsSpace)
	trailWS := trimmedLeft[len(trimmed):]
	return leadWS, trimmed, trailWS
}

func startsWithAnyOpener(sent string, openers []string) bool {
	lower := strings.ToLower(strings.TrimSpace(sent))
	for _, op := range openers {
		if strings.HasPrefix(lower, strings.ToLower(op)) {
			return true
		}
	}
	return false
}

func findUntouchedTokenRuns(origTokens, curTokens []forensic.WordToken, ngramLen int) map[string]bool {
	origSet := make(map[string]bool, len(origTokens))
	for i := 0; i <= len(origTokens)-ngramLen; i++ {
		origSet[buildNGramKey(origTokens[i:i+ngramLen])] = true
	}
	untouched := make(map[string]bool)
	for i := 0; i <= len(curTokens)-ngramLen; i++ {
		key := buildNGramKey(curTokens[i : i+ngramLen])
		if origSet[key] {
			for j := i; j < i+ngramLen; j++ {
				untouched[curTokens[j].Lower] = true
			}
		}
	}
	return untouched
}

func buildNGramKey(tokens []forensic.WordToken) string {
	parts := make([]string, len(tokens))
	for i, t := range tokens {
		parts[i] = t.Lower
	}
	return strings.Join(parts, "\x00")
}
