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
	maxRescueLookback     = 4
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
	verbIdx := findClauseVerbIdx(clause)
	if verbIdx < 0 {
		return compressVerblessClause(clause, emittedEntities)
	}

	subjEnd := verbIdx
	if subjEnd > 0 && clause[subjEnd-1].kind == unitWord && isNegationWord(clause[subjEnd-1].lower) {
		subjEnd--
	}

	subjSlice := trimLeadingSubjectFrame(clause[:subjEnd])
	subjPieces := extractNPHead(subjSlice, emittedEntities)

	verbStart := subjEnd
	verbPieces, afterVerb := extractVerbCore(clause, verbStart)
	verbSpan := clause[verbStart:afterVerb]
	linking := endsWithLinkingVerb(verbSpan)
	sensory := endsWithSensoryVerb(verbSpan)
	allowForPrep := endsWithForComplementVerb(verbSpan)
	ditransitive := endsWithDitransitiveVerb(verbSpan)

	postLimit, appositiveVBN := truncatePostVerbTails(clause, afterVerb)
	if appositiveVBN != nil && shouldAttachAppositiveState(subjPieces) {
		subjPieces = append([]RenderedPiece{unitToPiece(*appositiveVBN)}, subjPieces...)
	}

	mainSlice := clause[:postLimit]
	objEnd := findObjectEnd(mainSlice, afterVerb)
	objUnits := mainSlice[afterVerb:objEnd]
	objPieces, objHeadLower := extractObjectOrPredicate(objUnits, linking, ditransitive, emittedEntities)

	restStart := objEnd
	var trailingParticle []RenderedPiece
	if restStart < len(mainSlice) && isTrailingParticle(mainSlice, restStart) {
		trailingParticle = append(trailingParticle, unitToPiece(mainSlice[restStart]))
		restStart++
	}

	allowRelPrep := sensory || isRelationalNoun(objHeadLower)
	ppPieces, usedRelPrep := extractPostObjectPPs(
		mainSlice[restStart:],
		allowRelPrep,
		allowForPrep,
		emittedEntities,
	)
	if usedRelPrep && isRelationalNoun(objHeadLower) {
		objPieces = maybePrependIndefiniteArticle(objUnits, objPieces)
	}
	rescued := rescueMissingEntities(mainSlice, emittedEntities)
	if isBareCopulaBeat(subjPieces, verbPieces, objPieces, trailingParticle, ppPieces, rescued) {
		return nil, false
	}

	pieces := make([]RenderedPiece, 0, len(clause))
	pieces = append(pieces, subjPieces...)
	pieces = append(pieces, verbPieces...)
	pieces = append(pieces, objPieces...)
	pieces = append(pieces, trailingParticle...)
	pieces = append(pieces, ppPieces...)
	pieces = append(pieces, rescued...)
	if len(pieces) == 0 {
		return nil, false
	}
	return pieces, true
}

func isBareCopulaBeat(
	subj, verb, obj, particle, pp, rescued []RenderedPiece,
) bool {
	if len(subj) > 0 || len(obj) > 0 || len(particle) > 0 || len(pp) > 0 || len(rescued) > 0 {
		return false
	}
	return len(verb) == 1 && nlp.IsBeVerb(strings.ToLower(verb[0].Text))
}

func trimLeadingSubjectFrame(units []clauseUnit) []clauseUnit {
	lastComma := -1
	for i, u := range units {
		if u.kind == unitPunct && u.text == "," {
			lastComma = i
		}
	}
	if lastComma < 0 || lastComma+1 >= len(units) {
		return units
	}
	after := units[lastComma+1:]
	if after[0].kind == unitWord && (after[0].lower == "and" || after[0].lower == "or") {
		return units
	}
	if hasNominalInSlice(after) {
		return after
	}
	return units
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
	case wordWith, "from", "in":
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
	if pieces, ok := extractPrepositionalSubjectNP(trimmed, emitted); ok {
		return pieces
	}
	return extractSimpleNPHead(trimmed, emitted)
}

func extractSimpleNPHead(trimmed []clauseUnit, emitted map[int]bool) []RenderedPiece {
	trimmed = trimTrailingContactRelative(trimmed)
	if poss := extractPossessiveEntityNP(trimmed, emitted); len(poss) > 0 {
		return poss
	}
	if entNP := extractEntityBackedNP(trimmed, emitted); len(entNP) > 0 {
		return entNP
	}
	return extractCommonNounHead(trimmed)
}

func trimTrailingContactRelative(units []clauseUnit) []clauseUnit {
	seenNominal := false
	for i := range units {
		u := units[i]
		if u.kind == unitEntity || (u.kind == unitWord && strings.HasPrefix(u.tag, tagPrefixNoun)) {
			seenNominal = true
		}
		if seenNominal && startsContactRelativeAt(units, i+1) {
			return units[:i+1]
		}
	}
	return units
}

func startsContactRelativeAt(units []clauseUnit, idx int) bool {
	if idx+1 >= len(units) {
		return false
	}
	subj := units[idx]
	if subj.kind != unitWord || !isNominativeSubjectPronoun(subj.lower) {
		return false
	}
	nxt := units[idx+1]
	if nxt.kind != unitWord {
		return false
	}
	return isVerbOrModalTag(nxt.tag) ||
		isAttachedSuffix(nxt.text) ||
		isNegationWord(nxt.lower) ||
		(strings.HasPrefix(nxt.tag, tagPrefixAdv) && hasFollowingVerb(units, idx+infinitiveTwoTokens))
}

func isNominativeSubjectPronoun(lower string) bool {
	switch lower {
	case "i", "he", "she", "we", "they", "you":
		return true
	default:
		return false
	}
}

func extractPrepositionalSubjectNP(trimmed []clauseUnit, emitted map[int]bool) ([]RenderedPiece, bool) {
	for i := 1; i+1 < len(trimmed); i++ {
		u := trimmed[i]
		if u.kind != unitWord || u.tag != tagPrep || isDemonstrativeThat(trimmed, i) {
			continue
		}
		before := trimmed[:i]
		if !hasNominalInSlice(before) {
			continue
		}
		if u.lower == wordOf {
			if pieces, ok := extractOfSubjectNP(before, trimmed[i+1:], u, emitted); ok {
				return pieces, true
			}
		}
		if head := extractSimpleNPHead(before, emitted); len(head) > 0 {
			return head, true
		}
		return nil, false
	}
	return nil, false
}

func extractOfSubjectNP(
	before, after []clauseUnit,
	prep clauseUnit,
	emitted map[int]bool,
) ([]RenderedPiece, bool) {
	beforeHead, ok := lastCommonNounUnit(before)
	if !ok {
		return nil, false
	}
	if isPartitiveMeasureNoun(beforeHead.lower) {
		if sub := extractNPHead(after, emitted); len(sub) > 0 {
			return sub, true
		}
		return nil, false
	}
	if isContainerNoun(beforeHead.lower) {
		if sub := extractNPHead(after, emitted); len(sub) > 0 {
			out := make([]RenderedPiece, 0, infinitiveTwoTokens+len(sub))
			out = append(out, unitToPiece(beforeHead), unitToPiece(prep))
			out = append(out, sub...)
			return out, true
		}
	}
	return nil, false
}

func lastCommonNounUnit(units []clauseUnit) (clauseUnit, bool) {
	for _, u := range slices.Backward(units) {
		if u.kind == unitWord && strings.HasPrefix(u.tag, tagPrefixNoun) {
			return u, true
		}
	}
	return clauseUnit{}, false
}

func isPartitiveMeasureNoun(lower string) bool {
	switch lower {
	case "pair", "pairs", "inch", "inches", "foot", "feet", "yard", "yards",
		"mile", "miles", "metre", "metres", "meter", "meters",
		"pound", "pounds", "ounce", "ounces", "ton", "tons",
		"loop", "loops", "piece", "pieces", "bit", "handful",
		"couple", "dozen", "lot", "lots", "half", "quarter", "rest":
		return true
	default:
		return false
	}
}

func isContainerNoun(lower string) bool {
	switch lower {
	case "stack", "stacks", "pile", "piles", "heap", "heaps", "row", "rows",
		"box", "boxes", "jar", "jars", "tin", "tins", "bucket", "buckets":
		return true
	default:
		return false
	}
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
	// If a non-character entity directly modifies a following common head noun
	// (e.g. "West Silby drizzle", "West Silby Echo newsprint"), keep the head noun too.
	if lastEntIdx+1 < len(units) && units[lastEntIdx].entityType != core.NoteTypeCharacter {
		if head, ok := findModifiedCommonNounAfterEntity(units[lastEntIdx+1:]); ok {
			out = append(out, unitToPiece(head))
		}
	}
	return out
}

func findModifiedCommonNounAfterEntity(tail []clauseUnit) (clauseUnit, bool) {
	for _, u := range tail {
		if u.kind != unitWord {
			return clauseUnit{}, false
		}
		if u.tag == tagPrefixNoun || u.tag == tagNNS {
			return u, true
		}
		if u.tag == tagNNP || u.tag == tagNNPS || strings.HasPrefix(u.tag, tagPrefixAdj) {
			continue
		}
		return clauseUnit{}, false
	}
	return clauseUnit{}, false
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
		if u.kind != unitWord || isNonNominalAdverb(u.lower) {
			continue
		}
		if strings.HasPrefix(u.tag, tagPrefixNoun) || u.tag == tagPronoun || u.tag == tagEX {
			return prependNounClassifier(units, i)
		}
	}
	for _, u := range slices.Backward(units) {
		if u.kind == unitWord && u.tag == tagCD {
			return []RenderedPiece{unitToPiece(u)}
		}
	}
	return nil
}

func isNonNominalAdverb(lower string) bool {
	switch lower {
	case "inward", "inwards", "outward", "outwards", "upward", "upwards",
		"downward", "downwards", "forward", "forwards", "backward", "backwards",
		"sideways", "once", "twice":
		return true
	default:
		return false
	}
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
	if a, b, ok := strings.Cut(lower, "-"); ok {
		return isSimpleNumberWord(a) && isSimpleNumberWord(b)
	}
	return isSimpleNumberWord(lower)
}

func isSimpleNumberWord(lower string) bool {
	switch lower {
	case "one", "two", "three", "four", "five", "six", "seven", "eight", "nine", "ten",
		"eleven", "twelve", "thirteen", "fourteen", "fifteen", "sixteen", "seventeen",
		"eighteen", "nineteen", "twenty", "thirty", "forty", "fifty",
		"sixty", "seventy", "eighty", "ninety", "hundred", "thousand":
		return true
	default:
		return false
	}
}

func isCurrencyOrMeasureNoun(lower string) bool {
	switch lower {
	case "quid", "pound", "pounds", "dollar", "dollars", "buck", "bucks", "pence", "cent", "cents",
		"inch", "inches", "foot", "feet", "yard", "yards", "mile", "miles",
		"hour", "hours", "minute", "minutes", "day", "days", "week", "weeks",
		"month", "months", "year", "years", "decibel", "decibels", "percent",
		"degree", "degrees":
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
	prev := units[len(units)-minTimeSuffixLen]
	if last.kind != unitWord || prev.kind != unitWord {
		return units
	}
	isBareDuration := isBareTemporalNoun(last.lower) &&
		(prev.tag == tagDT || prev.tag == tagCD || prev.lower == "a" || prev.lower == "an" ||
			isWeekdayOrTimeDeictic(prev.lower))
	isDayPart := isDayPartNoun(last.lower) && isWeekdayOrTimeDeictic(prev.lower)
	if !isBareDuration && !isDayPart {
		return units
	}
	prefix := units[:len(units)-minTimeSuffixLen]
	if hasNominalInSlice(prefix) {
		return prefix
	}
	return units
}

func isDayPartNoun(lower string) bool {
	switch lower {
	case "morning", "afternoon", "evening", "night":
		return true
	default:
		return false
	}
}

func isWeekdayOrTimeDeictic(lower string) bool {
	switch lower {
	case "monday", "tuesday", "wednesday", "thursday", "friday", "saturday", "sunday",
		"last", "next", "this", wordThat, "tomorrow", "yesterday":
		return true
	default:
		return false
	}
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
	if idx+1 < len(chain) && (isAttachedSuffix(chain[idx+1].text) || isNegationWord(chain[idx+1].lower)) {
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

func endsWithForComplementVerb(units []clauseUnit) bool {
	for _, u := range slices.Backward(units) {
		if u.kind == unitWord && strings.HasPrefix(u.tag, tagPrefixVerb) {
			for _, prefix := range []string{"spoil", "look", "wait", "reach", "ask", "search", "head"} {
				if strings.HasPrefix(u.lower, prefix) {
					return true
				}
			}
			return false
		}
	}
	return false
}

func endsWithDitransitiveVerb(units []clauseUnit) bool {
	for _, u := range slices.Backward(units) {
		if u.kind == unitWord && strings.HasPrefix(u.tag, tagPrefixVerb) {
			switch u.lower {
			case "give", "gives", "gave", "given", "giving",
				"hand", "hands", "handed", "handing",
				"tell", "tells", "told", "telling",
				"offer", "offers", "offered", "offering",
				"pass", "passes", "passed", "passing",
				"send", "sends", "sent", "sending",
				"show", "shows", "showed", "shown", "showing",
				"bring", "brings", "brought", "bringing",
				"buy", "buys", "bought", "buying",
				"throw", "throws", "threw", "thrown", "throwing",
				"toss", "tosses", "tossed", "tossing",
				"pay", "pays", "paid", "paying",
				"lend", "lends", "lent", "lending",
				"owe", "owes", "owed", "owing",
				"teach", "teaches", "taught", "teaching":
				return true
			default:
				return false
			}
		}
	}
	return false
}

func isCompoundOutOf(units []clauseUnit, idx int) bool {
	if idx+1 >= len(units) {
		return false
	}
	u := units[idx]
	nxt := units[idx+1]
	if u.kind != unitWord || u.lower != "out" || nxt.kind != unitWord || nxt.lower != wordOf {
		return false
	}
	return hasPrepositionalObject(units[idx+infinitiveTwoTokens:])
}

func isPhrasalParticleUnit(clause []clauseUnit, idx int) bool {
	u := clause[idx]
	if u.kind != unitWord || isCompoundOutOf(clause, idx) {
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
	if u.kind != unitWord || isCompoundOutOf(clause, idx) {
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
			(u.tag == tagPrep || u.tag == tagTo || u.tag == tagParticle ||
				isSpatialPrep(u.lower) || isCompoundOutOf(clause, i)) {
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
	if prev.kind == unitWord && strings.HasPrefix(prev.tag, tagPrefixAdj) {
		if next.kind == unitEntity ||
			(next.kind == unitWord && (strings.HasPrefix(next.tag, tagPrefixAdj) || strings.HasPrefix(next.tag, tagPrefixNoun))) {
			return true
		}
	}
	if idx >= start+infinitiveTwoTokens &&
		isStrictNominalDet(clause[idx-infinitiveTwoTokens]) &&
		idx+infinitiveTwoTokens < len(clause) {
		after := clause[idx+infinitiveTwoTokens]
		return after.kind == unitEntity || (after.kind == unitWord && strings.HasPrefix(after.tag, tagPrefixNoun))
	}
	return false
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

func extractObjectOrPredicate(
	units []clauseUnit,
	linking, ditransitive bool,
	emitted map[int]bool,
) ([]RenderedPiece, string) {
	if len(units) == 0 {
		return nil, ""
	}
	var pieces []RenderedPiece
	if linking {
		pieces = extractPredicateComplement(units, emitted)
	} else {
		pieces = extractObjectNP(units, ditransitive, emitted)
	}
	return pieces, lastPieceLower(pieces)
}

func extractObjectNP(units []clauseUnit, ditransitive bool, emitted map[int]bool) []RenderedPiece {
	trimmed := trimTrailingContactRelative(trimTrailingBareTimeNP(units))
	if ditransitive {
		if pair := extractDitransitiveObjectNP(trimmed, emitted); len(pair) > 0 {
			return pair
		}
	}
	if poss := extractPossessiveEntityNP(trimmed, emitted); len(poss) > 0 {
		return poss
	}
	if entNP := extractEntityBackedNP(trimmed, emitted); len(entNP) > 0 {
		return entNP
	}
	return extractObjectHead(trimmed)
}

func extractDitransitiveObjectNP(trimmed []clauseUnit, emitted map[int]bool) []RenderedPiece {
	if len(trimmed) < infinitiveTwoTokens {
		return nil
	}
	first := trimmed[0]
	if first.kind == unitEntity && first.entityType == core.NoteTypeCharacter && !emitted[first.start] {
		direct := extractObjectNP(trimmed[1:], false, emitted)
		if len(direct) == 0 {
			return nil
		}
		emitted[first.start] = true
		return append([]RenderedPiece{unitToPiece(first)}, direct...)
	}
	if first.kind == unitWord && isObjectivePersonalPronoun(first.lower) {
		direct := extractObjectNP(trimmed[1:], false, emitted)
		if len(direct) == 0 {
			return nil
		}
		return append([]RenderedPiece{unitToPiece(first)}, direct...)
	}
	return nil
}

func isObjectivePersonalPronoun(lower string) bool {
	switch lower {
	case "me", "him", "her", "us", "them", "you":
		return true
	default:
		return false
	}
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
		if lastNounIdx+1 < len(coreUnits) &&
			coreUnits[lastNounIdx+1].kind == unitWord &&
			(strings.HasPrefix(coreUnits[lastNounIdx+1].tag, tagPrefixAdj) || coreUnits[lastNounIdx+1].tag == "RBR") {
			base := extractObjectNP(coreUnits[:lastNounIdx+1], false, emitted)
			return append(base, unitToPiece(coreUnits[lastNounIdx+1]))
		}
		return extractObjectNP(coreUnits, false, emitted)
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
	units = trimTrailingContactRelative(units)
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
	allowRelPrep, allowForPrep bool,
	emitted map[int]bool,
) ([]RenderedPiece, bool) {
	var out []RenderedPiece
	usedRel := false
	emittedFirst := false

	for i := 0; i < len(rest); i++ {
		ppPieces, consumed, isRel, isNamedOf, ok := tryExtractOnePP(
			rest[i:],
			allowRelPrep,
			allowForPrep,
			emittedFirst,
			emitted,
		)
		if !ok {
			continue
		}
		out = append(out, ppPieces...)
		if isRel {
			usedRel = true
		}
		if emittedFirst && !isNamedOf {
			break
		}
		emittedFirst = true
		i += consumed
	}
	return out, usedRel
}

func tryExtractOnePP(
	rest []clauseUnit,
	allowRelPrep, allowForPrep, emittedFirst bool,
	emitted map[int]bool,
) ([]RenderedPiece, int, bool, bool, bool) {
	if isCompoundOutOf(rest, 0) {
		return tryExtractCompoundOutOfPP(rest, emittedFirst, emitted)
	}
	u := rest[0]
	if u.kind != unitWord {
		return nil, 0, false, false, false
	}
	isRel := allowRelPrep && !emittedFirst && (u.lower == wordWith || u.lower == wordOf)
	isFor := allowForPrep && !emittedFirst && u.lower == wordFor
	isNamedOf := emittedFirst && u.lower == wordOf
	isSpat := isSpatialPrep(u.lower) || u.lower == wordOff
	if !isRel && !isFor && !isNamedOf && !isSpat {
		return nil, 0, false, false, false
	}
	ppUnits := collectPPBody(rest[1:])
	if len(ppUnits) == 0 {
		return nil, 0, false, false, false
	}
	if u.lower == "to" && ppUnits[0].kind == unitWord && strings.HasPrefix(ppUnits[0].tag, tagPrefixVerb) {
		return nil, 0, false, false, false
	}
	if emittedFirst && !containsNamedAnchor(ppUnits) {
		return nil, 0, false, false, false
	}
	head := extractPPHead(ppUnits, emitted)
	if len(head) == 0 {
		return nil, 0, false, false, false
	}
	if (isRel && u.lower == wordWith) || (isFor && isRelationalNoun(lastPieceLower(head))) {
		head = maybePrependIndefiniteArticle(ppUnits, head)
	}
	pieces := make([]RenderedPiece, 0, 1+len(head))
	pieces = append(pieces, unitToPiece(u))
	pieces = append(pieces, head...)
	return pieces, len(ppUnits), isRel, isNamedOf, true
}

func tryExtractCompoundOutOfPP(
	rest []clauseUnit,
	emittedFirst bool,
	emitted map[int]bool,
) ([]RenderedPiece, int, bool, bool, bool) {
	ppUnits := collectPPBody(rest[infinitiveTwoTokens:])
	if len(ppUnits) == 0 {
		return nil, 0, false, false, false
	}
	if emittedFirst && !containsNamedAnchor(ppUnits) {
		return nil, 0, false, false, false
	}
	head := extractPPHead(ppUnits, emitted)
	if len(head) == 0 {
		return nil, 0, false, false, false
	}
	pieces := make([]RenderedPiece, 0, infinitiveTwoTokens+len(head))
	pieces = append(pieces, unitToPiece(rest[0]), unitToPiece(rest[1]))
	pieces = append(pieces, head...)
	return pieces, 1 + len(ppUnits), false, false, true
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
	trimmed := trimTrailingContactRelative(trimTrailingBareTimeNP(units))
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
	for i, u := range clause {
		if u.kind != unitEntity || emitted[u.start] {
			continue
		}
		emitted[u.start] = true
		if gov := findRescueGovernor(clause, i); gov != nil {
			out = append(out, unitToPiece(*gov))
		}
		if i > 0 && isDigitAddressPrefix(clause[i-1]) {
			out = append(out, unitToPiece(clause[i-1]))
		}
		out = append(out, unitToPiece(u))
		out = append(out, extractRescueEntityTail(clause, i)...)
	}
	return out
}

func findRescueGovernor(clause []clauseUnit, entIdx int) *clauseUnit {
	lo := max(0, entIdx-maxRescueLookback)
	for j := entIdx - 1; j >= lo; j-- {
		w := clause[j]
		if w.kind == unitEntity || w.kind == unitDialogue || w.kind == unitPunct {
			return nil
		}
		if w.kind != unitWord {
			continue
		}
		if isFiniteVerbTag(w.tag) || w.tag == tagModal {
			return nil
		}
		if isRescueGovernorWord(w.lower) {
			gov := w
			return &gov
		}
	}
	return nil
}

func isRescueGovernorWord(lower string) bool {
	switch lower {
	case wordOf, wordWith, "from", "to", "toward", "towards", "near",
		"in", "on", "at", "by", wordFor, "under", "underneath", "inside", "outside",
		"past", "through", "across", "among", "amid", "beyond", "above", "below",
		"beneath", "around", "within", "throughout",
		"clutching", "holding", "carrying", "watching":
		return true
	default:
		return false
	}
}

func extractRescueEntityTail(clause []clauseUnit, entIdx int) []RenderedPiece {
	if entIdx+1 >= len(clause) {
		return nil
	}
	next := clause[entIdx+1]
	if next.kind == unitWord && isPossessiveSuffix(next.text) {
		tail := collectRescuePossessiveTail(clause[entIdx+infinitiveTwoTokens:])
		head := extractCommonNounHead(tail)
		if len(head) == 0 {
			return nil
		}
		possPiece := unitToPiece(next)
		possPiece.NoLeadingSpace = true
		out := make([]RenderedPiece, 0, 1+len(head))
		out = append(out, possPiece)
		out = append(out, head...)
		return out
	}
	if clause[entIdx].entityType != core.NoteTypeCharacter {
		if head, ok := findModifiedCommonNounAfterEntity(clause[entIdx+1:]); ok {
			return []RenderedPiece{unitToPiece(head)}
		}
	}
	return nil
}

func collectRescuePossessiveTail(rest []clauseUnit) []clauseUnit {
	end := 0
	for end < len(rest) {
		w := rest[end]
		if w.kind == unitPunct || w.kind == unitEntity || w.kind == unitDialogue {
			break
		}
		if w.kind == unitWord && (w.tag == tagPrep || w.tag == tagTo || isVerbOrModalTag(w.tag)) {
			break
		}
		end++
	}
	return rest[:end]
}

func unitToPiece(u clauseUnit) RenderedPiece {
	if u.kind == unitEntity {
		m := u.mention
		return RenderedPiece{
			Text:    u.text,
			Mention: &m,
		}
	}
	if len(u.innerMentions) > 0 {
		return RenderedPiece{
			Text:          u.text,
			InnerMentions: u.innerMentions,
			OrigStart:     u.start,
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
