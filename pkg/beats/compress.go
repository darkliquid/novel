package beats

import (
	"slices"
	"strings"
	"unicode"

	"github.com/darkliquid/novel/pkg/core"
	"github.com/darkliquid/novel/pkg/nlp"
)

const (
	infinitiveTwoTokens   = 2
	infinitiveThreeTokens = 3
	minElaborationPieces  = 2
	maxLeadElabPieces     = 5
	maxFollowElabPieces   = 6
	minTimeSuffixLen      = 2
)

func compressClause(cl candidateClause, score float64) (RenderedBeat, bool) {
	trimmed := trimEdgePunct(cl.units)
	if len(trimmed) == 0 {
		return RenderedBeat{}, false
	}
	var (
		pieces []RenderedPiece
		ok     bool
	)
	if hasDialogueUnit(trimmed) {
		pieces, ok = compressDialogueClause(trimmed)
	} else {
		pieces, ok = compressNarrativeClause(trimmed)
	}
	if !ok || len(pieces) == 0 {
		return RenderedBeat{}, false
	}
	text := renderPiecesText(pieces)
	if strings.TrimSpace(text) == "" {
		return RenderedBeat{}, false
	}
	return RenderedBeat{
		Text:   text,
		Score:  score,
		Pieces: pieces,
	}, true
}

func compressDialogueClause(clause []clauseUnit) ([]RenderedPiece, bool) {
	pieces := make([]RenderedPiece, 0, len(clause))
	nonDialogue := make([]clauseUnit, 0, len(clause))

	for _, u := range clause {
		if u.kind == unitDialogue {
			pieces = append(pieces, RenderedPiece{
				Text:          u.text,
				InnerMentions: u.innerMentions,
				OrigStart:     u.start,
			})
		} else {
			nonDialogue = append(nonDialogue, u)
		}
	}

	tagPieces := extractSpeechTag(nonDialogue)
	if len(tagPieces) > 0 && !isRedundantGenericTag(tagPieces) {
		pieces = append(pieces, RenderedPiece{
			Text:           beatTagSep,
			IsSeparator:    true,
			NoLeadingSpace: true,
		})
		tagPieces[0].NoLeadingSpace = true
		pieces = append(pieces, tagPieces...)
	}

	if len(pieces) == 0 {
		return nil, false
	}
	return pieces, true
}

func isRedundantGenericTag(tagPieces []RenderedPiece) bool {
	if len(tagPieces) != dialogueTagMinSplitLen {
		return false
	}
	if tagPieces[0].Mention != nil || tagPieces[1].Mention != nil {
		return false
	}
	subj := strings.ToLower(strings.TrimSpace(tagPieces[0].Text))
	verb := strings.ToLower(strings.TrimSpace(tagPieces[1].Text))
	if verb != "said" {
		return false
	}
	switch subj {
	case "he", "she", "they", "i", "we":
		return true
	default:
		return false
	}
}

func extractSpeechTag(units []clauseUnit) []RenderedPiece {
	trimmed := trimEdgePunct(units)
	if len(trimmed) == 0 {
		return nil
	}
	emittedEntities := make(map[int]bool)
	verbIdx := findFirstVerbIdx(trimmed)

	var pieces []RenderedPiece
	if verbIdx >= 0 {
		subj := extractNPHead(trimmed[:verbIdx], emittedEntities)
		pieces = append(pieces, subj...)
		verbCore, _ := extractVerbCore(trimmed, verbIdx)
		pieces = append(pieces, verbCore...)
	} else {
		pieces = append(pieces, collectEntities(trimmed, emittedEntities)...)
	}

	pieces = append(pieces, rescueMissingEntities(trimmed, emittedEntities)...)
	return pieces
}

func compressNarrativeClause(clause []clauseUnit) ([]RenderedPiece, bool) {
	emittedEntities := make(map[int]bool)
	verbIdx := findFirstVerbIdx(clause)
	if verbIdx < 0 {
		return compressVerblessClause(clause, emittedEntities)
	}

	subjEnd := verbIdx
	if subjEnd > 0 && clause[subjEnd-1].kind == unitWord && isNegationWord(clause[subjEnd-1].lower) {
		subjEnd--
	}

	subjPieces := extractNPHead(clause[:subjEnd], emittedEntities)

	verbStart := subjEnd
	verbPieces, afterVerb := extractVerbCore(clause, verbStart)
	linking := endsWithLinkingVerb(clause[verbStart:afterVerb])
	sensory := endsWithSensoryVerb(clause[verbStart:afterVerb])

	postLimit, appositiveVBN := truncatePostVerbTails(clause, afterVerb)
	if appositiveVBN != nil && shouldAttachAppositiveState(subjPieces) {
		subjPieces = append([]RenderedPiece{unitToPiece(*appositiveVBN)}, subjPieces...)
	}

	mainSlice := clause[:postLimit]
	objEnd := findObjectEnd(mainSlice, afterVerb)
	objUnits := mainSlice[afterVerb:objEnd]
	objPieces, objHeadLower := extractObjectOrPredicate(objUnits, linking, emittedEntities)

	restStart := objEnd
	var trailingParticle []RenderedPiece
	if restStart < len(mainSlice) && isTrailingParticle(mainSlice, restStart) {
		trailingParticle = append(trailingParticle, unitToPiece(mainSlice[restStart]))
		restStart++
	}

	allowRelPrep := sensory || isRelationalNoun(objHeadLower)
	ppPieces, usedRelPrep := extractPostObjectPPs(mainSlice[restStart:], allowRelPrep, emittedEntities)
	if usedRelPrep && isRelationalNoun(objHeadLower) {
		objPieces = maybePrependIndefiniteArticle(objUnits, objPieces)
	}

	pieces := make([]RenderedPiece, 0, len(clause))
	pieces = append(pieces, subjPieces...)
	pieces = append(pieces, verbPieces...)
	pieces = append(pieces, objPieces...)
	pieces = append(pieces, trailingParticle...)
	pieces = append(pieces, ppPieces...)
	pieces = append(pieces, rescueMissingEntities(mainSlice, emittedEntities)...)
	if len(pieces) == 0 {
		return nil, false
	}
	return pieces, true
}

func shouldAttachAppositiveState(subjPieces []RenderedPiece) bool {
	if len(subjPieces) != 1 {
		return false
	}
	p := subjPieces[0]
	if p.Mention != nil {
		return false
	}
	switch strings.ToLower(p.Text) {
	case "he", "she", "it", "they", "i", "we", "you", "there", "this", wordThat:
		return false
	default:
		return true
	}
}

func truncatePostVerbTails(clause []clauseUnit, afterVerb int) (int, *clauseUnit) {
	var appositiveVBN *clauseUnit
	for i := afterVerb; i < len(clause); i++ {
		if isRelativeClauseStart(clause, i) {
			return i, appositiveVBN
		}
		if isDegreeInfinitiveTail(clause, i) {
			return i, appositiveVBN
		}
		if clause[i].kind == unitPunct && clause[i].text == "," && i+1 < len(clause) {
			next := clause[i+1]
			if next.kind == unitWord && (next.tag == tagVBG || next.tag == tagVBN) {
				if isSubjectStateAppositive(clause, i+1) {
					vbn := next
					appositiveVBN = &vbn
				}
				return i, appositiveVBN
			}
		}
	}
	return len(clause), appositiveVBN
}

func isDegreeInfinitiveTail(clause []clauseUnit, idx int) bool {
	u := clause[idx]
	if u.kind != unitWord {
		return false
	}
	if u.lower == "enough" && idx+infinitiveTwoTokens < len(clause) &&
		clause[idx+1].kind == unitWord && clause[idx+1].lower == "to" &&
		clause[idx+infinitiveTwoTokens].kind == unitWord &&
		strings.HasPrefix(clause[idx+infinitiveTwoTokens].tag, tagPrefixVerb) {
		return true
	}
	return false
}

func isSubjectStateAppositive(clause []clauseUnit, vbnIdx int) bool {
	u := clause[vbnIdx]
	if u.kind != unitWord || u.tag != tagVBN || vbnIdx+1 >= len(clause) {
		return false
	}
	next := clause[vbnIdx+1]
	if next.kind != unitWord {
		return false
	}
	switch next.lower {
	case "with", "by", "from", "in", "at":
		return true
	default:
		return false
	}
}

func compressVerblessClause(clause []clauseUnit, emitted map[int]bool) ([]RenderedPiece, bool) {
	pieces := collectEntities(clause, emitted)
	if len(pieces) == 0 {
		for _, u := range clause {
			if u.kind == unitWord && (strings.HasPrefix(u.tag, tagPrefixNoun) || u.tag == tagPronoun) {
				pieces = append(pieces, unitToPiece(u))
			}
		}
	}
	if len(pieces) == 0 {
		return nil, false
	}
	return pieces, true
}

func extractNPHead(units []clauseUnit, emitted map[int]bool) []RenderedPiece {
	trimmed := trimTrailingBareTimeNP(units)
	if poss := extractPossessiveEntityNP(trimmed, emitted); len(poss) > 0 {
		return poss
	}
	if entNP := extractEntityBackedNP(trimmed, emitted); len(entNP) > 0 {
		return entNP
	}
	return extractCommonNounHead(trimmed)
}

func extractPossessiveEntityNP(units []clauseUnit, emitted map[int]bool) []RenderedPiece {
	for i := 0; i+1 < len(units); i++ {
		if units[i].kind != unitEntity || emitted[units[i].start] {
			continue
		}
		if units[i+1].kind != unitWord || !isPossessiveSuffix(units[i+1].text) {
			continue
		}
		head := extractCommonNounHead(units[i+infinitiveTwoTokens:])
		if len(head) == 0 {
			continue
		}
		emitted[units[i].start] = true
		possPiece := unitToPiece(units[i+1])
		possPiece.NoLeadingSpace = true
		out := make([]RenderedPiece, 0, infinitiveTwoTokens+len(head))
		out = append(out, unitToPiece(units[i]), possPiece)
		out = append(out, head...)
		return out
	}
	return nil
}

func extractEntityBackedNP(units []clauseUnit, emitted map[int]bool) []RenderedPiece {
	var out []RenderedPiece
	lastEntIdx := -1
	for i, u := range units {
		if u.kind != unitEntity || emitted[u.start] {
			continue
		}
		emitted[u.start] = true
		if i > 0 && isDigitAddressPrefix(units[i-1]) {
			out = append(out, unitToPiece(units[i-1]))
		}
		out = append(out, unitToPiece(u))
		lastEntIdx = i
	}
	if len(out) == 0 {
		return nil
	}
	// If a non-character entity directly modifies an immediately following common head noun
	// (e.g. "West Silby drizzle", "West Silby bridge"), keep the head noun too.
	if lastEntIdx+1 < len(units) && units[lastEntIdx].entityType != core.NoteTypeCharacter {
		next := units[lastEntIdx+1]
		if next.kind == unitWord && (next.tag == "NN" || next.tag == "NNS") {
			out = append(out, unitToPiece(next))
		}
	}
	return out
}

func isDigitAddressPrefix(u clauseUnit) bool {
	if u.kind != unitWord {
		return false
	}
	for _, r := range u.text {
		if unicode.IsDigit(r) {
			return true
		}
	}
	return false
}

func extractCommonNounHead(units []clauseUnit) []RenderedPiece {
	for i, u := range slices.Backward(units) {
		if u.kind != unitWord {
			continue
		}
		if strings.HasPrefix(u.tag, tagPrefixNoun) || u.tag == tagPronoun || u.tag == tagEX {
			return prependNounClassifier(units, i)
		}
	}
	return nil
}

func prependNounClassifier(units []clauseUnit, headIdx int) []RenderedPiece {
	head := units[headIdx]
	if headIdx > 0 {
		prev := units[headIdx-1]
		if prev.kind == unitWord && strings.Contains(prev.text, "-") && strings.HasPrefix(prev.tag, tagPrefixNoun) {
			return []RenderedPiece{unitToPiece(prev), unitToPiece(head)}
		}
		if prev.kind == unitWord && (prev.tag == tagCD || isNumberWord(prev.lower)) &&
			isCurrencyOrMeasureNoun(head.lower) {
			return []RenderedPiece{unitToPiece(prev), unitToPiece(head)}
		}
	}
	return []RenderedPiece{unitToPiece(head)}
}

func isNumberWord(lower string) bool {
	switch lower {
	case "one", "two", "three", "four", "five", "six", "seven", "eight", "nine", "ten",
		"eleven", "twelve", "fifteen", "twenty", "thirty", "forty", "fifty",
		"sixty", "seventy", "eighty", "ninety", "hundred", "thousand":
		return true
	default:
		return false
	}
}

func isCurrencyOrMeasureNoun(lower string) bool {
	switch lower {
	case "quid", "pound", "pounds", "dollar", "dollars", "buck", "bucks", "pence", "cent", "cents":
		return true
	default:
		return false
	}
}

func trimTrailingBareTimeNP(units []clauseUnit) []clauseUnit {
	if len(units) < minTimeSuffixLen+1 {
		return units
	}
	last := units[len(units)-1]
	if last.kind != unitWord || !isBareTemporalNoun(last.lower) {
		return units
	}
	prev := units[len(units)-minTimeSuffixLen]
	if prev.kind != unitWord || (prev.tag != tagDT && prev.tag != tagCD && prev.lower != "a" && prev.lower != "an") {
		return units
	}
	prefix := units[:len(units)-minTimeSuffixLen]
	if hasNominalInSlice(prefix) {
		return prefix
	}
	return units
}

func isBareTemporalNoun(lower string) bool {
	switch lower {
	case "moment", "second", "seconds", "minute", "minutes", "hour", "hours",
		"day", "days", "week", "weeks", "month", "months", "year", "years":
		return true
	default:
		return false
	}
}

func extractVerbCore(clause []clauseUnit, start int) ([]RenderedPiece, int) {
	chain := make([]clauseUnit, 0)
	pos := start
	for pos < len(clause) {
		u := clause[pos]
		if u.kind != unitWord {
			break
		}
		if isVerbOrModalTag(u.tag) || isNegationWord(u.lower) {
			chain = append(chain, u)
			pos++
			continue
		}
		if strings.HasPrefix(u.tag, tagPrefixAdv) && hasFollowingVerb(clause, pos+1) {
			pos++
			continue
		}
		break
	}

	pieces := make([]RenderedPiece, 0, len(chain)+infinitiveThreeTokens)
	for i, u := range chain {
		if shouldDropAuxiliary(chain, i) {
			continue
		}
		pieces = append(pieces, unitToPiece(u))
	}

	// Preserve infinitival complements attached to the verb core ("about to earn", "tried to open").
	if pos+infinitiveTwoTokens < len(clause) &&
		clause[pos].kind == unitWord && clause[pos].lower == "about" &&
		clause[pos+1].kind == unitWord && clause[pos+1].lower == "to" &&
		clause[pos+infinitiveTwoTokens].kind == unitWord && clause[pos+infinitiveTwoTokens].tag == "VB" {
		pieces = append(
			pieces,
			unitToPiece(clause[pos]),
			unitToPiece(clause[pos+1]),
			unitToPiece(clause[pos+infinitiveTwoTokens]),
		)
		pos += infinitiveThreeTokens
	} else if pos+1 < len(clause) &&
		clause[pos].kind == unitWord && clause[pos].lower == "to" &&
		clause[pos+1].kind == unitWord && clause[pos+1].tag == "VB" {
		pieces = append(pieces, unitToPiece(clause[pos]), unitToPiece(clause[pos+1]))
		pos += infinitiveTwoTokens
	}

	if pos < len(clause) && isPhrasalParticleUnit(clause, pos) {
		pieces = append(pieces, unitToPiece(clause[pos]))
		pos++
	}
	return pieces, pos
}

func shouldDropAuxiliary(chain []clauseUnit, idx int) bool {
	u := chain[idx]
	if !isPureAuxiliary(u.lower) {
		return false
	}
	if idx+1 < len(chain) && isAttachedSuffix(chain[idx+1].text) {
		return false
	}
	for j := idx + 1; j < len(chain); j++ {
		if strings.HasPrefix(chain[j].tag, tagPrefixVerb) {
			return true
		}
	}
	return false
}

func isPureAuxiliary(lower string) bool {
	switch lower {
	case "had", "have", "has", "did", "do", "does":
		return true
	default:
		return false
	}
}

func endsWithSensoryVerb(units []clauseUnit) bool {
	for _, u := range slices.Backward(units) {
		if u.kind == unitWord && strings.HasPrefix(u.tag, tagPrefixVerb) {
			switch u.lower {
			case "smell", "smells", "smelled", "smelt", "taste", "tastes", "tasted",
				"reek", "reeks", "reeked", "stink", "stinks", "stank":
				return true
			default:
				return false
			}
		}
	}
	return false
}

func isPhrasalParticleUnit(clause []clauseUnit, idx int) bool {
	u := clause[idx]
	if u.kind != unitWord {
		return false
	}
	if u.tag == tagParticle {
		return true
	}
	if !isDirectionalParticle(u.lower) {
		return false
	}
	return !hasPrepositionalObject(clause[idx+1:])
}

func isTrailingParticle(clause []clauseUnit, idx int) bool {
	u := clause[idx]
	if u.kind != unitWord {
		return false
	}
	if u.tag == tagParticle {
		return true
	}
	return isDirectionalParticle(u.lower) && !hasPrepositionalObject(clause[idx+1:])
}

func hasPrepositionalObject(rest []clauseUnit) bool {
	for _, u := range rest {
		if u.kind == unitPunct {
			return false
		}
		if u.kind == unitEntity {
			return true
		}
		if u.kind == unitWord {
			if u.tag == tagPrep || u.tag == tagTo || isVerbOrModalTag(u.tag) {
				return false
			}
			if u.tag == tagDT || u.tag == tagPRPPoss || u.tag == tagCD ||
				strings.HasPrefix(u.tag, tagPrefixNoun) ||
				strings.HasPrefix(u.tag, tagPrefixAdj) ||
				u.tag == tagPronoun {
				return true
			}
		}
	}
	return false
}

func findObjectEnd(clause []clauseUnit, start int) int {
	for i := start; i < len(clause); i++ {
		u := clause[i]
		if u.kind == unitPunct {
			if isIntraNPAdjComma(clause, start, i) {
				continue
			}
			return i
		}
		if u.kind == unitWord &&
			(u.tag == tagPrep || u.tag == tagTo || u.tag == tagParticle || isSpatialPrep(u.lower)) {
			if isDemonstrativeThat(clause, i) {
				continue
			}
			return i
		}
	}
	return len(clause)
}

func isIntraNPAdjComma(clause []clauseUnit, start, idx int) bool {
	if idx <= start || idx+1 >= len(clause) || clause[idx].text != "," {
		return false
	}
	prev := clause[idx-1]
	next := clause[idx+1]
	if prev.kind != unitWord || !strings.HasPrefix(prev.tag, tagPrefixAdj) {
		return false
	}
	return next.kind == unitEntity ||
		(next.kind == unitWord && (strings.HasPrefix(next.tag, tagPrefixAdj) || strings.HasPrefix(next.tag, tagPrefixNoun)))
}

func isDemonstrativeThat(clause []clauseUnit, idx int) bool {
	u := clause[idx]
	if u.kind != unitWord || u.lower != wordThat {
		return false
	}
	for j := idx + 1; j < len(clause); j++ {
		w := clause[j]
		if w.kind == unitEntity {
			return true
		}
		if w.kind == unitPunct {
			if w.text == "," {
				continue
			}
			return false
		}
		if strings.HasPrefix(w.tag, tagPrefixNoun) {
			return true
		}
		if strings.HasPrefix(w.tag, tagPrefixAdj) || strings.HasPrefix(w.tag, tagPrefixAdv) {
			continue
		}
		return false
	}
	return false
}

func extractObjectOrPredicate(units []clauseUnit, linking bool, emitted map[int]bool) ([]RenderedPiece, string) {
	if len(units) == 0 {
		return nil, ""
	}
	var pieces []RenderedPiece
	if linking {
		pieces = extractPredicateComplement(units, emitted)
	} else {
		pieces = extractObjectNP(units, emitted)
	}
	return pieces, lastPieceLower(pieces)
}

func extractObjectNP(units []clauseUnit, emitted map[int]bool) []RenderedPiece {
	trimmed := trimTrailingBareTimeNP(units)
	if poss := extractPossessiveEntityNP(trimmed, emitted); len(poss) > 0 {
		return poss
	}
	if entNP := extractEntityBackedNP(trimmed, emitted); len(entNP) > 0 {
		return entNP
	}
	return extractObjectHead(trimmed)
}

func extractPredicateComplement(units []clauseUnit, emitted map[int]bool) []RenderedPiece {
	// Stop before reduced-relative participles modifying a predicate nominal (e.g. "a grey pebbledash box wedged...").
	coreUnits := trimTrailingReducedRelative(units)
	lastNounIdx := findLastNominalIdx(coreUnits)

	if lastNounIdx >= 0 {
		head := coreUnits[lastNounIdx]
		if head.kind == unitWord && isGenericShapeClassifier(head.lower) {
			if adj, ok := findPrecedingAdj(coreUnits[:lastNounIdx]); ok {
				return []RenderedPiece{unitToPiece(adj)}
			}
		}
		return extractObjectNP(coreUnits, emitted)
	}

	entities := collectEntities(coreUnits, emitted)
	for _, u := range slices.Backward(coreUnits) {
		if u.kind == unitWord && (strings.HasPrefix(u.tag, tagPrefixAdj) || u.tag == tagVBN) {
			if len(entities) > 0 {
				return append(entities, unitToPiece(u))
			}
			return []RenderedPiece{unitToPiece(u)}
		}
	}
	if len(entities) > 0 {
		return entities
	}
	return extractObjectHead(coreUnits)
}

func trimTrailingReducedRelative(units []clauseUnit) []clauseUnit {
	seenNominal := false
	for i, u := range units {
		if u.kind == unitEntity || (u.kind == unitWord && strings.HasPrefix(u.tag, tagPrefixNoun)) {
			seenNominal = true
			continue
		}
		if seenNominal && u.kind == unitWord && (u.tag == tagVBN || u.tag == tagVBG || isFiniteVerbTag(u.tag)) {
			return units[:i]
		}
	}
	return units
}

func findLastNominalIdx(units []clauseUnit) int {
	for i, u := range slices.Backward(units) {
		if u.kind == unitEntity || (u.kind == unitWord && strings.HasPrefix(u.tag, tagPrefixNoun)) {
			return i
		}
	}
	return -1
}

func findPrecedingAdj(units []clauseUnit) (clauseUnit, bool) {
	for _, u := range slices.Backward(units) {
		if u.kind == unitWord && strings.HasPrefix(u.tag, tagPrefixAdj) {
			return u, true
		}
	}
	return clauseUnit{}, false
}

func isGenericShapeClassifier(lower string) bool {
	switch lower {
	case "box", "thing", "shape", "mass", "affair", "sort", "kind", "type", "one":
		return true
	default:
		return false
	}
}

func extractObjectHead(units []clauseUnit) []RenderedPiece {
	for i, u := range units {
		if u.kind == unitWord && u.tag == tagVBG {
			out := []RenderedPiece{unitToPiece(u)}
			for j := len(units) - 1; j > i; j-- {
				v := units[j]
				if v.kind == unitWord && (strings.HasPrefix(v.tag, tagPrefixNoun) || v.tag == tagPronoun) {
					out = append(out, unitToPiece(v))
					break
				}
			}
			return out
		}
	}
	return extractCommonNounHead(units)
}

func extractPostObjectPPs(
	rest []clauseUnit,
	allowRelPrep bool,
	emitted map[int]bool,
) ([]RenderedPiece, bool) {
	var out []RenderedPiece
	usedRel := false
	emittedFirst := false

	for i := 0; i < len(rest); i++ {
		ppPieces, consumed, isRel, ok := tryExtractOnePP(rest[i:], allowRelPrep, emittedFirst, emitted)
		if !ok {
			continue
		}
		out = append(out, ppPieces...)
		if isRel {
			usedRel = true
		}
		if emittedFirst {
			break
		}
		emittedFirst = true
		i += consumed
	}
	return out, usedRel
}

func tryExtractOnePP(
	rest []clauseUnit,
	allowRelPrep, emittedFirst bool,
	emitted map[int]bool,
) ([]RenderedPiece, int, bool, bool) {
	u := rest[0]
	if u.kind != unitWord {
		return nil, 0, false, false
	}
	isRel := allowRelPrep && !emittedFirst && (u.lower == "with" || u.lower == "of")
	isSpat := isSpatialPrep(u.lower)
	if !isRel && !isSpat {
		return nil, 0, false, false
	}
	ppUnits := collectPPBody(rest[1:])
	if len(ppUnits) == 0 {
		return nil, 0, false, false
	}
	if u.lower == "to" && ppUnits[0].kind == unitWord && strings.HasPrefix(ppUnits[0].tag, tagPrefixVerb) {
		return nil, 0, false, false
	}
	if emittedFirst && (!isSpat || !containsNamedAnchor(ppUnits)) {
		return nil, 0, false, false
	}
	head := extractPPHead(ppUnits, emitted)
	if len(head) == 0 {
		return nil, 0, false, false
	}
	if isRel && u.lower == "with" {
		head = maybePrependIndefiniteArticle(ppUnits, head)
	}
	pieces := make([]RenderedPiece, 0, 1+len(head))
	pieces = append(pieces, unitToPiece(u))
	pieces = append(pieces, head...)
	return pieces, len(ppUnits), isRel, true
}

func containsNamedAnchor(units []clauseUnit) bool {
	for _, u := range units {
		if u.kind == unitEntity || u.entityID != "" || isNamedNERLabel(u.nerLabel) {
			return true
		}
		if u.kind == unitWord && (u.tag == tagNNP || u.tag == tagNNPS) {
			return true
		}
	}
	return false
}

func maybePrependIndefiniteArticle(units []clauseUnit, head []RenderedPiece) []RenderedPiece {
	if len(head) != 1 || head[0].Mention != nil {
		return head
	}
	for _, u := range units {
		if u.kind == unitWord && (u.lower == "a" || u.lower == "an") {
			return []RenderedPiece{unitToPiece(u), head[0]}
		}
	}
	return head
}

func isRelationalNoun(lower string) bool {
	switch lower {
	case "fight", "argument", "battle", "struggle", "row", "deal",
		"plume", "cloud", "stack", "pile", "heap", "smell", "stench",
		"taste", "thread", "strip", "wedge", "ring":
		return true
	default:
		return false
	}
}

func collectPPBody(rest []clauseUnit) []clauseUnit {
	end := 0
	for end < len(rest) {
		u := rest[end]
		if u.kind == unitPunct {
			if isIntraNPAdjComma(rest, 0, end) {
				end++
				continue
			}
			break
		}
		if u.kind == unitWord && (u.tag == tagPrep || u.tag == tagTo) {
			if isDemonstrativeThat(rest, end) {
				end++
				continue
			}
			break
		}
		end++
	}
	return rest[:end]
}

func extractPPHead(units []clauseUnit, emitted map[int]bool) []RenderedPiece {
	trimmed := trimTrailingBareTimeNP(units)
	if poss := extractPossessiveEntityNP(trimmed, emitted); len(poss) > 0 {
		return poss
	}
	if entNP := extractEntityBackedNP(trimmed, emitted); len(entNP) > 0 {
		return entNP
	}
	if noun := extractCommonNounHead(trimmed); len(noun) > 0 {
		return noun
	}
	for _, u := range slices.Backward(trimmed) {
		if u.kind == unitWord && strings.HasPrefix(u.tag, tagPrefixAdj) {
			return []RenderedPiece{unitToPiece(u)}
		}
	}
	return nil
}

func lastPieceLower(pieces []RenderedPiece) string {
	if len(pieces) == 0 {
		return ""
	}
	return strings.ToLower(strings.TrimSpace(pieces[len(pieces)-1].Text))
}

func collectEntities(units []clauseUnit, emitted map[int]bool) []RenderedPiece {
	var out []RenderedPiece
	for _, u := range units {
		if u.kind == unitEntity && !emitted[u.start] {
			emitted[u.start] = true
			out = append(out, unitToPiece(u))
		}
	}
	return out
}

func rescueMissingEntities(clause []clauseUnit, emitted map[int]bool) []RenderedPiece {
	var out []RenderedPiece
	for _, u := range clause {
		if u.kind == unitEntity && !emitted[u.start] {
			emitted[u.start] = true
			out = append(out, unitToPiece(u))
		}
	}
	return out
}

func unitToPiece(u clauseUnit) RenderedPiece {
	if u.kind == unitEntity {
		m := u.mention
		return RenderedPiece{
			Text:    u.text,
			Mention: &m,
		}
	}
	return RenderedPiece{Text: u.text}
}

func renderPiecesText(pieces []RenderedPiece) string {
	var sb strings.Builder
	for i, p := range pieces {
		if i > 0 && !p.NoLeadingSpace && !isAttachedSuffix(p.Text) {
			sb.WriteByte(' ')
		}
		sb.WriteString(p.Text)
	}
	return sb.String()
}

// coalesceElaborationClauses merges an inanimate copular elaboration sentence
// (e.g. "rain wasn't heavy" + "It was West Silby drizzle") into a single crisp beat.
func coalesceElaborationClauses(scored []scoredClause) []scoredClause {
	if len(scored) < minElaborationPieces {
		return scored
	}
	sentCounts := make(map[int]int, len(scored))
	for _, sc := range scored {
		sentCounts[sc.sentIdx]++
	}

	out := make([]scoredClause, 0, len(scored))
	for i := 0; i < len(scored); i++ {
		cur := scored[i]
		if i+1 < len(scored) && canCoalesceElaboration(cur, scored[i+1], sentCounts) {
			nxt := scored[i+1]
			mergedPieces := mergeElaborationPieces(cur.beat.Pieces, nxt.beat.Pieces)
			cur.beat = RenderedBeat{
				Text:   renderPiecesText(mergedPieces),
				Score:  max(cur.score, nxt.score),
				Pieces: mergedPieces,
			}
			cur.score = cur.beat.Score
			i++
		}
		out = append(out, cur)
	}
	return out
}

func canCoalesceElaboration(a, b scoredClause, sentCounts map[int]int) bool {
	if a.isDialogue || b.isDialogue {
		return false
	}
	if b.sentIdx != a.sentIdx+1 {
		return false
	}
	if sentCounts[a.sentIdx] != 1 || sentCounts[b.sentIdx] != 1 {
		return false
	}
	if len(a.beat.Pieces) < minElaborationPieces || len(a.beat.Pieces) > maxLeadElabPieces {
		return false
	}
	if len(b.beat.Pieces) < minElaborationPieces || len(b.beat.Pieces) > maxFollowElabPieces {
		return false
	}
	if a.beat.Pieces[0].Mention != nil && a.beat.Pieces[0].Mention.NoteType == core.NoteTypeCharacter {
		return false
	}
	if !hasStateVerbPiece(a.beat.Pieces) {
		return false
	}
	return startsWithInanimateCopula(b.beat.Pieces)
}

func hasStateVerbPiece(pieces []RenderedPiece) bool {
	for _, p := range pieces[1:] {
		if nlp.IsLinkingVerb(strings.ToLower(p.Text)) {
			return true
		}
	}
	return false
}

func startsWithInanimateCopula(pieces []RenderedPiece) bool {
	if len(pieces) < minElaborationPieces {
		return false
	}
	switch strings.ToLower(pieces[0].Text) {
	case "it", wordThat, "this":
	default:
		return false
	}
	return nlp.IsBeVerb(strings.ToLower(pieces[1].Text))
}

func mergeElaborationPieces(a, b []RenderedPiece) []RenderedPiece {
	merged := make([]RenderedPiece, 0, len(a)+1+len(b))
	merged = append(merged, a...)
	merged = append(merged, RenderedPiece{Text: ",", NoLeadingSpace: true})
	follow := slices.Clone(b)
	follow[0].Text = strings.ToLower(follow[0].Text)
	merged = append(merged, follow...)
	return merged
}
