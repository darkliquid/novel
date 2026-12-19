package beats

import (
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/darkliquid/novel/pkg/core"
	"github.com/darkliquid/novel/pkg/linker"
	"github.com/darkliquid/novel/pkg/lint/forensic"
	"github.com/darkliquid/novel/pkg/nlp"
)

const (
	tagPrefixVerb = "VB"
	tagPrefixNoun = "NN"
	tagPrefixAdj  = "JJ"
	tagPrefixAdv  = "RB"
	tagModal      = "MD"
	tagPronoun    = "PRP"
	tagPRPPoss    = "PRP$"
	tagPOS        = "POS"
	tagVBD        = "VBD"
	tagVBP        = "VBP"
	tagVBZ        = "VBZ"
	tagVBG        = "VBG"
	tagVBN        = "VBN"
	tagPrep       = "IN"
	tagTo         = "TO"
	tagParticle   = "RP"
	tagCC         = "CC"
	tagDT         = "DT"
	tagCD         = "CD"
	tagEX         = "EX"
	tagNNS        = "NNS"
	tagNNP        = "NNP"
	tagNNPS       = "NNPS"
	tagWDT        = "WDT"
	tagWP         = "WP"
	tagWPPoss     = "WP$"

	hedgeLenTwo        = 2
	hedgeLenThree      = 3
	hedgeLenFour       = 4
	maxCommaHedgeWords = 3
	wordThat           = "that"
	wordOf             = "of"
	wordWith           = "with"
	wordFor            = "for"
	wordOff            = "off"
)

type clauseUnitKind int

const (
	unitWord clauseUnitKind = iota
	unitEntity
	unitDialogue
	unitPunct
)

type clauseUnit struct {
	kind          clauseUnitKind
	tokIdx        int
	start         int
	end           int
	text          string
	lower         string
	tag           string
	dep           DepRel
	entityID      string
	entityType    core.NoteType
	nerLabel      string
	mention       linker.Mention
	innerMentions []linker.Mention
}

type candidateClause struct {
	units           []clauseUnit
	startByte       int
	endByte         int
	sentIdx         int
	clauseIdx       int
	hedgedPrefix    bool
	subordinateLead bool
}

// AnnotateShallowDeps populates shallow dependency Head and Dep fields on any
// token in in.Tokens whose Dep is empty, using existing POS tags and entity spans.
// Caller-supplied Dep values are preserved.
func AnnotateShallowDeps(in *ParagraphInput) {
	if in == nil || len(in.Tokens) == 0 {
		return
	}
	for i := range in.Tokens {
		if in.Tokens[i].Dep == "" && in.Tokens[i].Head == 0 {
			in.Tokens[i].Head = unsetHeadIdx
		}
	}
	units := buildClauseUnits(*in)
	applyPossessiveGuard(units)
	applyNominalGuard(units)
	applyParticipialGuard(units, in.Tokens)
	clauses := splitParagraphClauses(units)
	for _, cl := range clauses {
		annotateClauseDeps(cl.units, in.Tokens)
	}
}

func buildClauseUnits(in ParagraphInput) []clauseUnit {
	text := in.Text
	tokens := in.Tokens
	dialogues := validDialogueSpans(text, in.DialogueSpans)
	mentions := normalizeMentions(text, in.Mentions)
	if len(tokens) == 0 && len(dialogues) == 0 && len(mentions) == 0 {
		return nil
	}
	outerMentions := partitionOuterMentions(dialogues, mentions)
	units := make([]clauseUnit, 0, len(tokens)+len(dialogues))
	tIdx, dIdx, mIdx := 0, 0, 0
	emittedEnd := 0

	for tIdx < len(tokens) || dIdx < len(dialogues) {
		if dIdx < len(dialogues) && (tIdx >= len(tokens) || dialogues[dIdx].Start < tokens[tIdx].StartByte) {
			d := dialogues[dIdx]
			dIdx++
			units, mIdx, emittedEnd = emitPrecedingEntities(units, text, outerMentions, mIdx, d.Start, emittedEnd)
			if isInlineQuotedNominal(text, d, units) {
				units = append(units, makeQuotedNominalUnit(text, d, mentions))
			} else {
				units = append(units, makeDialogueUnit(text, d, mentions))
			}
			emittedEnd = max(emittedEnd, d.End)
			for mIdx < len(outerMentions) && outerMentions[mIdx].StartByte < d.End {
				mIdx++
			}
			continue
		}

		tok := tokens[tIdx]
		curTokIdx := tIdx
		tIdx++
		units, mIdx, emittedEnd = emitPrecedingEntities(units, text, outerMentions, mIdx, tok.StartByte, emittedEnd)
		if tok.StartByte < emittedEnd {
			continue
		}
		if mIdx < len(outerMentions) &&
			tok.StartByte < outerMentions[mIdx].EndByte &&
			tok.EndByte > outerMentions[mIdx].StartByte {
			m := outerMentions[mIdx]
			mIdx++
			if isNoisyNumberMention(text, m, tokens, tIdx) {
				cleanTok := tok
				cleanTok.EntityID = ""
				cleanTok.EntityType = ""
				cleanTok.NERLabel = ""
				units = append(units, makeWordOrPunctUnit(cleanTok, curTokIdx))
				continue
			}
			units = append(units, makeEntityUnit(text, m, curTokIdx))
			emittedEnd = m.EndByte
			continue
		}
		units = append(units, makeWordOrPunctUnit(tok, curTokIdx))
	}

	for mIdx < len(outerMentions) {
		units = append(units, makeEntityUnit(text, outerMentions[mIdx], unsetHeadIdx))
		mIdx++
	}
	return units
}

func isNoisyNumberMention(text string, m linker.Mention, tokens []Token, nextTokIdx int) bool {
	surf := strings.TrimSpace(text[m.StartByte:m.EndByte])
	if !isNumberWord(strings.ToLower(surf)) {
		return false
	}
	for i := nextTokIdx; i < len(tokens); i++ {
		nxt := tokens[i]
		if nxt.StartByte < m.EndByte {
			continue
		}
		if nxt.Tag != tagPrefixNoun && nxt.Tag != tagNNS {
			return false
		}
		r, _ := utf8.DecodeRuneInString(nxt.Text)
		return unicode.IsLower(r)
	}
	return false
}

func emitPrecedingEntities(
	units []clauseUnit,
	text string,
	outerMentions []linker.Mention,
	mIdx int,
	limit int,
	emittedEnd int,
) ([]clauseUnit, int, int) {
	for mIdx < len(outerMentions) && outerMentions[mIdx].EndByte <= limit {
		m := outerMentions[mIdx]
		units = append(units, makeEntityUnit(text, m, unsetHeadIdx))
		emittedEnd = max(emittedEnd, m.EndByte)
		mIdx++
	}
	return units, mIdx, emittedEnd
}

func partitionOuterMentions(dialogueSpans []forensic.ByteSpan, mentions []linker.Mention) []linker.Mention {
	outer := make([]linker.Mention, 0, len(mentions))
	for _, m := range mentions {
		if !insideAnySpan(m.StartByte, m.EndByte, dialogueSpans) {
			outer = append(outer, m)
		}
	}
	return outer
}

func makeDialogueUnit(text string, sp forensic.ByteSpan, mentions []linker.Mention) clauseUnit {
	return clauseUnit{
		kind:          unitDialogue,
		tokIdx:        unsetHeadIdx,
		start:         sp.Start,
		end:           sp.End,
		text:          text[sp.Start:sp.End],
		innerMentions: innerMentionsFor(sp.Start, sp.End, mentions),
	}
}

func makeQuotedNominalUnit(text string, sp forensic.ByteSpan, mentions []linker.Mention) clauseUnit {
	surf := text[sp.Start:sp.End]
	return clauseUnit{
		kind:          unitWord,
		tokIdx:        unsetHeadIdx,
		start:         sp.Start,
		end:           sp.End,
		text:          surf,
		lower:         strings.ToLower(surf),
		tag:           tagPrefixNoun,
		innerMentions: innerMentionsFor(sp.Start, sp.End, mentions),
	}
}

func isInlineQuotedNominal(text string, sp forensic.ByteSpan, prevUnits []clauseUnit) bool {
	surf := strings.TrimSpace(text[sp.Start:sp.End])
	inner := strings.TrimSpace(strings.Trim(surf, `"'“”‘’`))
	if inner == "" {
		return false
	}
	last, _ := utf8.DecodeLastRuneInString(inner)
	switch last {
	case '.', '!', '?', ',', '…', '—', ';', ':':
		return false
	default:
	}
	for _, r := range inner {
		if unicode.IsLetter(r) {
			if unicode.IsLower(r) {
				return true
			}
			break
		}
	}
	if len(prevUnits) == 0 {
		return false
	}
	prev := prevUnits[len(prevUnits)-1]
	if prev.kind != unitWord {
		return false
	}
	switch prev.tag {
	case tagDT, tagPRPPoss, tagPOS, tagPrep, tagTo:
		return true
	default:
	}
	switch prev.lower {
	case "called", "named", "titled", "labeled", "labelled", "termed", "dubbed":
		return true
	default:
		return false
	}
}

func makeWordOrPunctUnit(tok Token, tokIdx int) clauseUnit {
	lower := tok.Lower
	if lower == "" {
		lower = strings.ToLower(tok.Text)
	}
	if nlp.IsPunctTag(tok.Tag, tok.Text) {
		return clauseUnit{
			kind:   unitPunct,
			tokIdx: tokIdx,
			start:  tok.StartByte,
			end:    tok.EndByte,
			text:   tok.Text,
			lower:  tok.Text,
			tag:    tok.Tag,
			dep:    tok.Dep,
		}
	}
	return clauseUnit{
		kind:       unitWord,
		tokIdx:     tokIdx,
		start:      tok.StartByte,
		end:        tok.EndByte,
		text:       tok.Text,
		lower:      lower,
		tag:        tok.Tag,
		dep:        tok.Dep,
		entityID:   tok.EntityID,
		entityType: tok.EntityType,
		nerLabel:   tok.NERLabel,
	}
}

func makeEntityUnit(text string, m linker.Mention, tokIdx int) clauseUnit {
	surf := text[m.StartByte:m.EndByte]
	return clauseUnit{
		kind:       unitEntity,
		tokIdx:     tokIdx,
		start:      m.StartByte,
		end:        m.EndByte,
		text:       surf,
		lower:      strings.ToLower(surf),
		tag:        tagNNP,
		entityID:   m.EntityID,
		entityType: m.NoteType,
		nerLabel:   noteTypeToNERLabel(m.NoteType),
		mention:    m,
	}
}

func insideAnySpan(start, end int, spans []forensic.ByteSpan) bool {
	for _, sp := range spans {
		if start >= sp.Start && end <= sp.End {
			return true
		}
	}
	return false
}

func innerMentionsFor(start, end int, mentions []linker.Mention) []linker.Mention {
	var out []linker.Mention
	for _, m := range mentions {
		if m.StartByte >= start && m.EndByte <= end {
			out = append(out, m)
		}
	}
	return out
}

// applyPossessiveGuard prevents possessive "'s" / "’s" (e.g. "Gavin’s phone buzzed")
// from being mistaken for a finite "is" verb when followed by a nominal + later verb.
func applyPossessiveGuard(units []clauseUnit) {
	for i := 1; i+1 < len(units); i++ {
		u := &units[i]
		if u.kind != unitWord || !isPossessiveSuffix(u.text) {
			continue
		}
		prev := units[i-1]
		if prev.kind != unitEntity && (prev.kind != unitWord || !strings.HasPrefix(prev.tag, tagPrefixNoun)) {
			continue
		}
		if isFollowedByNominal(units, i+1) {
			u.tag = tagPOS
		}
	}
}

func isPossessiveSuffix(text string) bool {
	return text == "'s" || text == "’s" || text == "'" || text == "’"
}

// applyNominalGuard disambiguates base-form words (e.g. "drizzle") and determiner-bounded
// words (e.g. "the lid down") that prose/v2 mis-tags as JJ/VB/VBP/VBD/VBZ.
func applyNominalGuard(units []clauseUnit) {
	for i := 1; i < len(units); i++ {
		u := &units[i]
		if u.kind != unitWord {
			continue
		}
		prev := units[i-1]
		if isStrictDetNominalCandidate(prev, *u, units, i) {
			u.tag = tagPrefixNoun
			continue
		}
		isBadVerb := u.tag == tagPrefixVerb || u.tag == tagVBP || (u.tag == tagVBZ && !strings.HasSuffix(u.lower, "s"))
		if !isBadVerb {
			continue
		}
		isPreMod := prev.kind == unitEntity ||
			(prev.kind == unitWord && (prev.tag == tagDT || prev.tag == tagPRPPoss ||
				prev.tag == tagNNP || prev.tag == tagNNPS || strings.HasPrefix(prev.tag, tagPrefixAdj)))
		if !isPreMod {
			continue
		}
		if i+1 == len(units) {
			u.tag = tagPrefixNoun
			continue
		}
		next := units[i+1]
		if next.kind == unitPunct ||
			(next.kind == unitWord && (next.tag == tagPrep || next.tag == tagWDT || next.tag == tagWP ||
				next.lower == wordThat || next.lower == "which" || next.lower == "who")) {
			u.tag = tagPrefixNoun
		}
	}
}

func isStrictDetNominalCandidate(prev, u clauseUnit, units []clauseUnit, idx int) bool {
	if !isStrictNominalDet(prev) && !hasStrictDetBeforeAdjChain(units, idx-1) {
		return false
	}
	if nlp.IsBeVerb(u.lower) || isPureAuxiliary(u.lower) {
		return false
	}
	switch u.tag {
	case tagPrefixAdj, tagPrefixVerb, tagVBP, tagVBD:
	case tagVBZ:
		if strings.HasSuffix(u.lower, "s") {
			return false
		}
	default:
		return false
	}
	if idx+1 == len(units) {
		return true
	}
	next := units[idx+1]
	if next.kind == unitPunct {
		if next.text == "," && isFollowedByCoordNPWord(units, idx+hedgeLenTwo) {
			return false
		}
		return true
	}
	return next.kind == unitWord &&
		(next.tag == tagParticle || next.tag == tagPrep || next.tag == tagTo || isDirectionalParticle(next.lower))
}

func hasStrictDetBeforeAdjChain(units []clauseUnit, idx int) bool {
	seenAdj := false
	for i := idx; i >= 0; i-- {
		u := units[i]
		if u.kind == unitPunct && u.text == "," {
			continue
		}
		if u.kind != unitWord {
			return false
		}
		if strings.HasPrefix(u.tag, tagPrefixAdj) {
			seenAdj = true
			continue
		}
		return seenAdj && isStrictNominalDet(u)
	}
	return false
}

func isFollowedByCoordNPWord(units []clauseUnit, idx int) bool {
	if idx >= len(units) {
		return false
	}
	w := units[idx]
	if w.kind == unitEntity {
		return true
	}
	if w.kind != unitWord {
		return false
	}
	return strings.HasPrefix(w.tag, tagPrefixAdj) ||
		strings.HasPrefix(w.tag, tagPrefixNoun) ||
		w.tag == tagVBG || w.tag == tagVBN
}

func isStrictNominalDet(u clauseUnit) bool {
	if u.kind != unitWord {
		return false
	}
	if u.tag == tagPRPPoss && u.lower != "her" {
		return true
	}
	if u.tag != tagDT {
		return false
	}
	switch u.lower {
	case "the", "a", "an", "every":
		return true
	default:
		return false
	}
}

func applyParticipialGuard(units []clauseUnit, tokens []Token) {
	for i := range units {
		u := &units[i]
		if u.kind != unitWord || (u.tag != tagVBG && u.tag != tagVBN) {
			continue
		}
		if i == 0 || i+1 >= len(units) {
			continue
		}
		prev := prevNonCommaUnit(units, i-1)
		if prev == nil || !isPreNominalModifier(prev) {
			continue
		}
		if isFollowedByNominal(units, i+1) {
			u.tag = tagPrefixAdj
			if u.tokIdx >= 0 && u.tokIdx < len(tokens) && tokens[u.tokIdx].Dep == "" {
				tokens[u.tokIdx].Dep = DepAdjMod
			}
		}
	}
}

func prevNonCommaUnit(units []clauseUnit, idx int) *clauseUnit {
	if idx < 0 {
		return nil
	}
	if units[idx].kind == unitPunct && units[idx].text == "," {
		if idx-1 >= 0 {
			return &units[idx-1]
		}
		return nil
	}
	return &units[idx]
}

func isPreNominalModifier(u *clauseUnit) bool {
	if u.kind != unitWord {
		return false
	}
	return u.tag == tagDT || u.tag == tagPRPPoss || u.tag == tagPOS ||
		u.tag == tagCD || strings.HasPrefix(u.tag, tagPrefixAdj)
}

func isFollowedByNominal(units []clauseUnit, idx int) bool {
	if idx >= len(units) {
		return false
	}
	next := units[idx]
	if next.kind == unitEntity || (next.kind == unitWord && strings.HasPrefix(next.tag, tagPrefixNoun)) {
		return true
	}
	if next.kind == unitWord && strings.HasPrefix(next.tag, tagPrefixAdj) && idx+1 < len(units) {
		after := units[idx+1]
		return after.kind == unitEntity || (after.kind == unitWord && strings.HasPrefix(after.tag, tagPrefixNoun))
	}
	return false
}

func splitParagraphClauses(units []clauseUnit) []candidateClause {
	sentences := splitSentences(units)
	var out []candidateClause
	for sIdx, rawSent := range sentences {
		sent := stripParentheticalUnits(rawSent)
		clauses := splitClauses(sent)
		for cIdx, raw := range clauses {
			trimmed := trimEdgePunct(raw)
			if len(trimmed) == 0 {
				continue
			}
			subLead := cIdx == 0 && len(clauses) > 1 && startsWithSubordinator(trimmed)
			if subLead {
				trimmed = trimEdgePunct(trimmed[1:])
				if len(trimmed) == 0 {
					continue
				}
			}
			unwrapped, hedged := unwrapMatrixHedge(trimmed)
			if len(unwrapped) == 0 {
				unwrapped = trimmed
			}
			startB, endB := clauseByteBounds(unwrapped)
			out = append(out, candidateClause{
				units:           unwrapped,
				startByte:       startB,
				endByte:         endB,
				sentIdx:         sIdx,
				clauseIdx:       len(out),
				hedgedPrefix:    hedged,
				subordinateLead: subLead,
			})
		}
	}
	return out
}

func stripParentheticalUnits(sent []clauseUnit) []clauseUnit {
	depth := 0
	hasParen := false
	cleaned := make([]clauseUnit, 0, len(sent))
	for _, u := range sent {
		if u.kind == unitPunct && (u.text == "(" || u.tag == "-LRB-") {
			depth++
			hasParen = true
			continue
		}
		if u.kind == unitPunct && (u.text == ")" || u.tag == "-RRB-") {
			if depth > 0 {
				depth--
			}
			continue
		}
		if depth == 0 {
			cleaned = append(cleaned, u)
		}
	}
	base := sent
	if hasParen && hasVerbOrDialogue(cleaned) {
		base = cleaned
	}
	return stripSubjectAppositives(stripCommaHedges(base))
}

func stripSubjectAppositives(units []clauseUnit) []clauseUnit {
	c1 := -1
	for i := 1; i < len(units); i++ {
		if units[i].kind == unitPunct && units[i].text == "," {
			c1 = i
			break
		}
	}
	if c1 <= 0 || c1+hedgeLenThree >= len(units) {
		return units
	}
	before := units[:c1]
	if hasVerbOrDialogue(before) || !hasNominalInSlice(before) || startsWithPrepOrSubordinator(before) {
		return units
	}
	for c2 := c1 + hedgeLenThree; c2+1 < len(units); c2++ {
		if units[c2].kind != unitPunct || units[c2].text != "," {
			continue
		}
		if hasEntityOrDialogue(units[c1+1 : c2]) {
			return units
		}
		after := units[c2+1:]
		if after[0].kind == unitWord && (isFiniteVerbTag(after[0].tag) || after[0].tag == tagModal) {
			out := make([]clauseUnit, 0, len(before)+len(after))
			out = append(out, before...)
			out = append(out, after...)
			return out
		}
	}
	return units
}

func startsWithPrepOrSubordinator(units []clauseUnit) bool {
	if len(units) == 0 || units[0].kind != unitWord {
		return false
	}
	u := units[0]
	return u.tag == tagPrep || u.tag == tagTo || isSubordinator(u.lower)
}

func hasEntityOrDialogue(units []clauseUnit) bool {
	for _, u := range units {
		if u.kind == unitEntity || u.kind == unitDialogue || u.entityID != "" {
			return true
		}
	}
	return false
}

func stripCommaHedges(units []clauseUnit) []clauseUnit {
	if len(units) < hedgeLenFour {
		return units
	}
	out := make([]clauseUnit, 0, len(units))
	removed := false
	for i := 0; i < len(units); i++ {
		if endIdx, ok := matchCommaHedgeAt(units, i); ok {
			removed = true
			i = endIdx
			continue
		}
		out = append(out, units[i])
	}
	if !removed || !hasVerbOrDialogue(out) {
		return units
	}
	return out
}

func matchCommaHedgeAt(units []clauseUnit, start int) (int, bool) {
	if start == 0 || units[start].kind != unitPunct || units[start].text != "," {
		return 0, false
	}
	limit := min(len(units)-1, start+maxCommaHedgeWords+1)
	for end := start + hedgeLenTwo; end <= limit; end++ {
		if units[end].kind != unitPunct || units[end].text != "," {
			continue
		}
		if end+1 >= len(units) {
			return 0, false
		}
		if isInlineParentheticalHedge(units[start+1 : end]) {
			return end, true
		}
		return 0, false
	}
	return 0, false
}

func isInlineParentheticalHedge(inner []clauseUnit) bool {
	if isHedgingClauseUnits(inner) {
		return true
	}
	for _, u := range inner {
		if u.kind == unitEntity || u.kind == unitDialogue || u.entityID != "" || u.nerLabel != "" {
			return false
		}
	}
	switch joinLowerWords(inner) {
	case "though", "however", "after all", "at least":
		return true
	default:
		return false
	}
}

func clauseByteBounds(units []clauseUnit) (int, int) {
	if len(units) == 0 {
		return 0, 0
	}
	lo := units[0].start
	hi := units[0].end
	for _, u := range units[1:] {
		if u.start < lo {
			lo = u.start
		}
		if u.end > hi {
			hi = u.end
		}
	}
	return lo, hi
}

func splitSentences(units []clauseUnit) [][]clauseUnit {
	var sentences [][]clauseUnit
	start := 0
	for i, u := range units {
		if u.kind == unitPunct && isSentenceTerminal(u.text) {
			if i > start {
				sentences = append(sentences, units[start:i])
			}
			start = i + 1
			continue
		}
		if u.kind == unitDialogue && shouldSplitAfterDialogue(units, i) {
			sentences = append(sentences, units[start:i+1])
			start = i + 1
		}
	}
	if start < len(units) {
		sentences = append(sentences, units[start:])
	}
	return sentences
}

func shouldSplitAfterDialogue(units []clauseUnit, idx int) bool {
	if idx+1 >= len(units) || !endsWithTerminalQuote(units[idx].text) {
		return false
	}
	next := units[idx+1]
	if next.kind != unitWord && next.kind != unitEntity {
		return false
	}
	r, _ := utf8.DecodeRuneInString(next.text)
	if !unicode.IsUpper(r) {
		return false
	}
	rest := sliceUntilNextBoundary(units[idx+1:])
	verbIdx := findClauseVerbIdx(rest)
	if verbIdx < 0 {
		return false
	}
	return !isAttributionVerb(rest[verbIdx].lower)
}

func endsWithTerminalQuote(text string) bool {
	trimmed := strings.TrimSpace(text)
	withoutQuote := strings.TrimRight(trimmed, `"'”’`)
	if withoutQuote == "" || len(withoutQuote) == len(trimmed) {
		return false
	}
	last, _ := utf8.DecodeLastRuneInString(withoutQuote)
	switch last {
	case '.', '!', '?', '…':
		return true
	default:
		return false
	}
}

func sliceUntilNextBoundary(units []clauseUnit) []clauseUnit {
	for i, u := range units {
		if u.kind == unitDialogue || (u.kind == unitPunct && isSentenceTerminal(u.text)) {
			return units[:i]
		}
	}
	return units
}

func isAttributionVerb(lower string) bool {
	if nlp.IsSpeechVerb(lower) {
		return true
	}
	switch lower {
	case "grunted", "scoffed", "chuckled", "choked", "coughed", "hissed", "barked", "rasped":
		return true
	default:
		return false
	}
}

func isSentenceTerminal(s string) bool {
	switch s {
	case ".", "!", "?", "…", "...":
		return true
	default:
		return false
	}
}

func splitClauses(sent []clauseUnit) [][]clauseUnit {
	var clauses [][]clauseUnit
	start := 0
	for i := range sent {
		u := sent[i]
		if !isClauseSplitter(sent, i, start) {
			continue
		}
		if i > start {
			clauses = append(clauses, sent[start:i])
		}
		if u.kind == unitPunct || u.tag == tagCC || isCoordConj(u.lower) || isSubordinator(u.lower) {
			start = i + 1
		} else {
			start = i
		}
	}
	if start < len(sent) {
		clauses = append(clauses, sent[start:])
	}
	return clauses
}

func isClauseSplitter(sent []clauseUnit, idx, clauseStart int) bool {
	if idx <= clauseStart || idx+1 >= len(sent) {
		return false
	}
	if inRelativeClause(sent, clauseStart, idx) {
		return false
	}
	u := sent[idx]
	cur := sent[clauseStart:idx]
	rest := sent[idx+1:]

	switch {
	case u.kind == unitPunct && (u.text == ";" || u.text == "—" || u.text == "--"):
		return hasVerbOrDialogue(cur) && hasVerbOrDialogue(rest)
	case u.kind == unitPunct && u.text == ",":
		return isCommaClauseBoundary(cur, rest)
	case u.kind == unitWord && (u.tag == tagCC || isCoordConj(u.lower)):
		return hasVerbOrDialogue(cur) && hasVerbOrDialogue(rest)
	case u.kind == unitWord && isSubordinator(u.lower):
		if hasDialogueUnit(cur) && !hasDialogueUnit(rest) {
			return false
		}
		return hasVerbOrDialogue(cur) && hasVerbOrDialogue(rest)
	default:
		return false
	}
}

func isCommaClauseBoundary(cur, rest []clauseUnit) bool {
	if hasNarrativeVerb(cur) && startsWithCoordinatedVP(rest) {
		return true
	}
	if isHedgingClauseUnits(cur) && hasVerbOrDialogue(rest) {
		return true
	}
	if startsWithSubordinator(cur) && hasNarrativeVerb(cur) && hasSubjectAndFiniteVerb(rest) {
		return true
	}
	return false
}

func isRelativeClauseStart(units []clauseUnit, idx int) bool {
	if idx <= 0 || idx+1 >= len(units) {
		return false
	}
	u := units[idx]
	if u.kind != unitWord {
		return false
	}
	switch u.lower {
	case wordThat, "which", "who", "whom", "whose":
	default:
		if u.tag != tagWDT && u.tag != tagWP && u.tag != tagWPPoss {
			return false
		}
	}
	prev := prevNonCommaUnit(units, idx-1)
	if prev == nil {
		return false
	}
	if prev.kind != unitEntity && (prev.kind != unitWord || !strings.HasPrefix(prev.tag, tagPrefixNoun)) {
		return false
	}
	return hasVerbOrDialogue(units[idx+1:])
}

func inRelativeClause(sent []clauseUnit, clauseStart, idx int) bool {
	inRel := false
	for k := clauseStart + 1; k < idx; k++ {
		if !inRel && isRelativeClauseStart(sent, k) {
			inRel = true
			continue
		}
		if inRel && sent[k].kind == unitPunct && sent[k].text == "," && startsWithCoordinatedVP(sent[k+1:]) {
			inRel = false
		}
	}
	return inRel
}

func startsWithSubordinator(units []clauseUnit) bool {
	trimmed := trimEdgePunct(units)
	if len(trimmed) == 0 || trimmed[0].kind != unitWord {
		return false
	}
	return isSubordinator(trimmed[0].lower)
}

func hasSubjectAndFiniteVerb(units []clauseUnit) bool {
	seenNominal := false
	for _, u := range units {
		if u.kind == unitDialogue {
			return true
		}
		if u.kind == unitPunct {
			continue
		}
		if u.kind == unitEntity || (u.kind == unitWord &&
			(strings.HasPrefix(u.tag, tagPrefixNoun) || u.tag == tagPronoun || u.tag == tagEX)) {
			seenNominal = true
			continue
		}
		if seenNominal && u.kind == unitWord && isVerbOrModalTag(u.tag) && u.tag != tagVBG {
			return true
		}
	}
	return false
}

func unwrapMatrixHedge(units []clauseUnit) ([]clauseUnit, bool) {
	if len(units) < hedgeLenTwo || hasDialogueUnit(units) {
		return units, false
	}
	cur := units
	hedged := false
	for {
		skip := matchLeadingHedgeTokens(cur)
		if skip == 0 {
			skip = matchMatrixSeemingPrefix(cur)
		}
		if skip <= 0 || skip >= len(cur) {
			break
		}
		rest := trimEdgePunct(cur[skip:])
		if len(rest) == 0 || !hasVerbOrDialogue(rest) {
			break
		}
		cur = rest
		hedged = true
	}
	return cur, hedged
}

func matchLeadingHedgeTokens(units []clauseUnit) int {
	u0 := units[0]
	if u0.kind != unitWord {
		return 0
	}
	switch u0.lower {
	case "perhaps", "maybe", "honestly", "frankly", "apparently", "allegedly", "supposedly", "arguably":
		return 1
	case "of":
		if len(units) >= hedgeLenTwo && units[1].kind == unitWord && units[1].lower == "course" {
			return hedgeLenTwo
		}
	case "in":
		if len(units) >= hedgeLenTwo && units[1].kind == unitWord &&
			(units[1].lower == "truth" || units[1].lower == "fact" || units[1].lower == "reality") {
			return hedgeLenTwo
		}
	case "to":
		if len(units) >= hedgeLenThree && units[1].kind == unitWord && units[1].lower == "be" &&
			units[2].kind == unitWord && (units[2].lower == "sure" || units[2].lower == "honest") {
			return hedgeLenThree
		}
	default:
	}
	return 0
}

func matchMatrixSeemingPrefix(units []clauseUnit) int {
	if len(units) < hedgeLenThree {
		return 0
	}
	if units[0].kind != unitWord || units[0].lower != "it" {
		return 0
	}
	if units[1].kind != unitWord {
		return 0
	}
	switch units[1].lower {
	case "seemed", "seems", "appeared", "appears", "felt", "feels":
	default:
		return 0
	}
	if units[2].kind == unitWord && units[2].lower == wordThat {
		return hedgeLenThree
	}
	if len(units) >= hedgeLenFour && units[2].kind == unitWord && units[2].lower == "as" &&
		units[3].kind == unitWord && (units[3].lower == "if" || units[3].lower == "though") {
		return hedgeLenFour
	}
	return 0
}

func annotateClauseDeps(units []clauseUnit, tokens []Token) {
	if len(units) == 0 {
		return
	}
	if hasDialogueUnit(units) {
		annotateDialogueClauseDeps(units, tokens)
		return
	}
	verbPos := findClauseVerbIdx(units)
	rootTokIdx := unsetHeadIdx
	if verbPos >= 0 {
		rootUnitIdx := findMainVerbInChain(units, verbPos)
		rootTokIdx = units[rootUnitIdx].tokIdx
		setTokenDep(tokens, rootTokIdx, unsetHeadIdx, DepRoot)
		annotatePreVerbDeps(units[:verbPos], rootTokIdx, tokens)
		annotateVerbChainDeps(units, verbPos, rootUnitIdx, rootTokIdx, tokens)
		afterVerb := advancePastVerbChain(units, verbPos)
		linking := endsWithLinkingVerb(units[verbPos:afterVerb])
		annotatePostVerbDeps(units[afterVerb:], linking, rootTokIdx, tokens)
		return
	}
	for _, u := range units {
		if u.kind == unitPunct {
			setTokenDep(tokens, u.tokIdx, rootTokIdx, DepPunct)
			continue
		}
		if rootTokIdx == unsetHeadIdx && (u.kind == unitEntity || strings.HasPrefix(u.tag, tagPrefixNoun) ||
			u.tag == tagPronoun) {
			rootTokIdx = u.tokIdx
			setTokenDep(tokens, u.tokIdx, unsetHeadIdx, DepRoot)
			continue
		}
		setDefaultModifierDep(tokens, u, rootTokIdx)
	}
}

func annotateDialogueClauseDeps(units []clauseUnit, tokens []Token) {
	for _, u := range units {
		if u.kind == unitDialogue {
			continue
		}
		if u.kind == unitPunct {
			setTokenDep(tokens, u.tokIdx, unsetHeadIdx, DepPunct)
			continue
		}
		if strings.HasPrefix(u.tag, tagPrefixAdv) && !nlp.IsEssentialAdverb(u.lower) {
			setTokenDep(tokens, u.tokIdx, unsetHeadIdx, DepAdvMod)
			continue
		}
		setTokenDep(tokens, u.tokIdx, unsetHeadIdx, DepSpeechTag)
	}
}

func findMainVerbInChain(units []clauseUnit, start int) int {
	mainIdx := start
	for pos := start; pos < len(units); pos++ {
		u := units[pos]
		if u.kind != unitWord {
			break
		}
		if isVerbOrModalTag(u.tag) {
			mainIdx = pos
			continue
		}
		if isNegationWord(u.lower) || (strings.HasPrefix(u.tag, tagPrefixAdv) && hasFollowingVerb(units, pos+1)) {
			continue
		}
		break
	}
	return mainIdx
}

func advancePastVerbChain(units []clauseUnit, start int) int {
	pos := start
	for pos < len(units) {
		u := units[pos]
		if u.kind != unitWord {
			break
		}
		if isVerbOrModalTag(u.tag) || isNegationWord(u.lower) {
			pos++
			continue
		}
		if strings.HasPrefix(u.tag, tagPrefixAdv) && hasFollowingVerb(units, pos+1) {
			pos++
			continue
		}
		break
	}
	return pos
}

func annotatePreVerbDeps(subjUnits []clauseUnit, rootTokIdx int, tokens []Token) {
	subjHeadIdx := unsetHeadIdx
	for _, u := range slices.Backward(subjUnits) {
		if u.kind == unitEntity || (u.kind == unitWord &&
			(strings.HasPrefix(u.tag, tagPrefixNoun) || u.tag == tagPronoun || u.tag == tagEX)) {
			subjHeadIdx = u.tokIdx
			setTokenDep(tokens, u.tokIdx, rootTokIdx, DepSubj)
			break
		}
	}
	for _, u := range subjUnits {
		if u.tokIdx == subjHeadIdx {
			continue
		}
		if u.kind == unitPunct {
			setTokenDep(tokens, u.tokIdx, rootTokIdx, DepPunct)
			continue
		}
		if u.kind == unitEntity {
			setTokenDep(tokens, u.tokIdx, rootTokIdx, DepSubj)
			continue
		}
		head := subjHeadIdx
		if head == unsetHeadIdx {
			head = rootTokIdx
		}
		setDefaultModifierDep(tokens, u, head)
	}
}

func annotateVerbChainDeps(units []clauseUnit, start, mainIdx, rootTokIdx int, tokens []Token) {
	end := advancePastVerbChain(units, start)
	for i := start; i < end; i++ {
		if i == mainIdx {
			continue
		}
		u := units[i]
		switch {
		case isNegationWord(u.lower):
			setTokenDep(tokens, u.tokIdx, rootTokIdx, DepNeg)
		case isVerbOrModalTag(u.tag):
			setTokenDep(tokens, u.tokIdx, rootTokIdx, DepAux)
		default:
			setTokenDep(tokens, u.tokIdx, rootTokIdx, DepAdvMod)
		}
	}
}

func annotatePostVerbDeps(rest []clauseUnit, linking bool, rootTokIdx int, tokens []Token) {
	inPP := false
	prepTokIdx := unsetHeadIdx
	for _, u := range rest {
		if u.kind == unitPunct {
			setTokenDep(tokens, u.tokIdx, rootTokIdx, DepPunct)
			inPP = false
			prepTokIdx = unsetHeadIdx
			continue
		}
		if u.kind == unitWord && u.tag == tagParticle {
			setTokenDep(tokens, u.tokIdx, rootTokIdx, DepParticle)
			continue
		}
		if u.kind == unitWord && (u.tag == tagPrep || u.tag == tagTo) {
			inPP = true
			prepTokIdx = u.tokIdx
			setTokenDep(tokens, u.tokIdx, rootTokIdx, DepPrep)
			continue
		}
		if inPP {
			if u.kind == unitEntity || strings.HasPrefix(u.tag, tagPrefixNoun) || u.tag == tagPronoun {
				setTokenDep(tokens, u.tokIdx, prepTokIdx, DepPrepObj)
			} else {
				setDefaultModifierDep(tokens, u, prepTokIdx)
			}
			continue
		}
		if linking && u.kind == unitWord && (strings.HasPrefix(u.tag, tagPrefixAdj) || u.tag == tagVBN) {
			setTokenDep(tokens, u.tokIdx, rootTokIdx, DepPred)
			continue
		}
		if u.kind == unitEntity || strings.HasPrefix(u.tag, tagPrefixNoun) || u.tag == tagPronoun {
			setTokenDep(tokens, u.tokIdx, rootTokIdx, DepObj)
			continue
		}
		setDefaultModifierDep(tokens, u, rootTokIdx)
	}
}

func setDefaultModifierDep(tokens []Token, u clauseUnit, head int) {
	switch {
	case u.kind == unitPunct:
		setTokenDep(tokens, u.tokIdx, head, DepPunct)
	case u.tag == tagDT || u.tag == tagPRPPoss:
		setTokenDep(tokens, u.tokIdx, head, DepDet)
	case strings.HasPrefix(u.tag, tagPrefixAdj):
		setTokenDep(tokens, u.tokIdx, head, DepAdjMod)
	case isNegationWord(u.lower):
		setTokenDep(tokens, u.tokIdx, head, DepNeg)
	case strings.HasPrefix(u.tag, tagPrefixAdv):
		setTokenDep(tokens, u.tokIdx, head, DepAdvMod)
	case u.tag == tagCC || isCoordConj(u.lower):
		setTokenDep(tokens, u.tokIdx, head, DepConj)
	case isSubordinator(u.lower):
		setTokenDep(tokens, u.tokIdx, head, DepMark)
	default:
		setTokenDep(tokens, u.tokIdx, head, DepObj)
	}
}

func setTokenDep(tokens []Token, idx, head int, dep DepRel) {
	if idx < 0 || idx >= len(tokens) {
		return
	}
	if tokens[idx].Dep != "" {
		return
	}
	tokens[idx].Head = head
	tokens[idx].Dep = dep
}

func trimEdgePunct(units []clauseUnit) []clauseUnit {
	start := 0
	for start < len(units) && units[start].kind == unitPunct {
		start++
	}
	end := len(units)
	for end > start && units[end-1].kind == unitPunct {
		end--
	}
	return units[start:end]
}

func hasDialogueUnit(units []clauseUnit) bool {
	for _, u := range units {
		if u.kind == unitDialogue {
			return true
		}
	}
	return false
}

func hasVerbOrDialogue(units []clauseUnit) bool {
	for _, u := range units {
		if u.kind == unitDialogue {
			return true
		}
		if u.kind == unitWord && isVerbOrModalTag(u.tag) {
			return true
		}
	}
	return false
}

func hasNarrativeVerb(units []clauseUnit) bool {
	for _, u := range units {
		if u.kind == unitDialogue {
			return false
		}
		if u.kind == unitWord && isVerbOrModalTag(u.tag) {
			return true
		}
	}
	return false
}

func startsWithCoordinatedVP(units []clauseUnit) bool {
	skippedSequencer := false
	for _, u := range units {
		if u.kind == unitPunct {
			continue
		}
		if u.kind != unitWord {
			return false
		}
		if !skippedSequencer && isSequencerAdverb(u.lower) {
			skippedSequencer = true
			continue
		}
		return isFiniteVerbTag(u.tag) || u.tag == tagModal
	}
	return false
}

func isSequencerAdverb(lower string) bool {
	switch lower {
	case "then", "finally", "next":
		return true
	default:
		return false
	}
}

func isFiniteVerbTag(tag string) bool {
	switch tag {
	case tagVBD, tagVBP, tagVBZ:
		return true
	default:
		return false
	}
}

func isVerbOrModalTag(tag string) bool {
	return strings.HasPrefix(tag, tagPrefixVerb) || tag == tagModal
}

// findClauseVerbIdx prefers finite/modal verbs first, then non-infinitive base verbs
// (ignoring "to <VB>" purpose openers), before falling back to bare VBN/VBG participles.
func findClauseVerbIdx(units []clauseUnit) int {
	for i, u := range units {
		if u.kind == unitWord && (isFiniteVerbTag(u.tag) || u.tag == tagModal) {
			return i
		}
	}
	for i, u := range units {
		if u.kind != unitWord || u.tag != tagPrefixVerb {
			continue
		}
		if i > 0 && units[i-1].kind == unitWord && units[i-1].lower == "to" {
			continue
		}
		return i
	}
	return findFirstVerbIdx(units)
}

func findFirstVerbIdx(units []clauseUnit) int {
	for i, u := range units {
		if u.kind == unitWord && isVerbOrModalTag(u.tag) {
			return i
		}
	}
	return -1
}

func hasFollowingVerb(units []clauseUnit, idx int) bool {
	if idx >= len(units) {
		return false
	}
	u := units[idx]
	return u.kind == unitWord && strings.HasPrefix(u.tag, tagPrefixVerb)
}

func endsWithLinkingVerb(units []clauseUnit) bool {
	for _, u := range slices.Backward(units) {
		if u.kind == unitWord && strings.HasPrefix(u.tag, tagPrefixVerb) {
			return nlp.IsLinkingVerb(u.lower)
		}
	}
	return false
}

func isCoordConj(lower string) bool {
	switch lower {
	case "and", "but", "yet", "so", "or":
		return true
	default:
		return false
	}
}

func isSubordinator(lower string) bool {
	switch lower {
	case "until", "before", "after", "while", "when", "because",
		"although", "though", "as", "since", "unless", "if", "where", "once":
		return true
	default:
		return false
	}
}

func isNegationWord(lower string) bool {
	switch lower {
	case "not", "n't", "n’t", "never", "no":
		return true
	default:
		return false
	}
}

func isHedgingClauseUnits(units []clauseUnit) bool {
	trimmed := trimEdgePunct(units)
	if len(trimmed) == 0 {
		return false
	}
	for _, u := range trimmed {
		if u.kind == unitEntity || u.kind == unitDialogue {
			return false
		}
		if u.entityID != "" || u.nerLabel != "" {
			return false
		}
	}
	joined := joinLowerWords(trimmed)
	switch joined {
	case "perhaps", "maybe", "of course", "in truth", "in fact", "to be sure",
		"to be honest", "so to speak", "as it were", "or so he thought",
		"or so she thought", "or so they thought", "or so it seemed",
		"so he thought", "so she thought", "so they thought", "so it seemed",
		"it seemed", "it appeared", "it was hard to tell", "it was hard to say",
		"if one could call it that", "if you could call it that":
		return true
	default:
		return false
	}
}

func joinLowerWords(units []clauseUnit) string {
	words := make([]string, 0, len(units))
	for _, u := range units {
		if u.kind == unitPunct {
			continue
		}
		words = append(words, u.lower)
	}
	return strings.Join(words, " ")
}
