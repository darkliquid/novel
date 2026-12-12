package lofi

import (
	"slices"
	"strings"

	"github.com/darkliquid/novel/pkg/linker"
	"github.com/darkliquid/novel/pkg/lint/forensic"
	"github.com/darkliquid/novel/pkg/nlp"
)

const (
	beatBullet = "• "
	beatTagSep = " — "

	tagPrefixVerb = "VB"
	tagPrefixNoun = "NN"
	tagPrefixAdj  = "JJ"
	tagPrefixAdv  = "RB"
	tagModal      = "MD"
	tagPronoun    = "PRP"
	tagPRPPoss    = "PRP$"
	tagVBG        = "VBG"
	tagVBN        = "VBN"
	tagPrep       = "IN"
	tagTo         = "TO"
	tagParticle   = "RP"
	tagCC         = "CC"
	tagDT         = "DT"
	tagCD         = "CD"
	tagEX         = "EX"
	tagNNP        = "NNP"
)

type beatUnitKind int

const (
	unitWord beatUnitKind = iota
	unitEntity
	unitDialogue
	unitPunct
)

type beatUnit struct {
	kind          beatUnitKind
	start         int
	end           int
	text          string
	lower         string
	tag           string
	mention       linker.Mention
	innerMentions []linker.Mention
}

type beatPiece struct {
	text           string
	isMask         bool
	noLeadingSpace bool
	mention        *linker.Mention
	innerMentions  []linker.Mention
	origStart      int
}

type beatLine struct {
	pieces []beatPiece
}

func transformBeats(tagged nlp.TaggedParagraph, mentions []linker.Mention) Result {
	units := buildBeatUnits(tagged, mentions)
	applyParticipialGuard(units)

	sentences := splitBeatSentences(units)
	lines := make([]beatLine, 0, len(sentences))
	for _, sent := range sentences {
		clauses := splitBeatClauses(sent)
		for _, clause := range clauses {
			if line, ok := compressBeatClause(clause); ok {
				lines = append(lines, line)
			}
		}
	}
	return formatBeatLines(lines)
}

func buildBeatUnits(tagged nlp.TaggedParagraph, mentions []linker.Mention) []beatUnit {
	text := tagged.Text
	tokens := tagged.Tokens
	dialogues := validDialogueSpans(text, tagged.DialogueSpans)
	if len(tokens) == 0 && len(dialogues) == 0 && len(mentions) == 0 {
		return nil
	}
	outerMentions := partitionOuterMentions(dialogues, mentions)
	units := make([]beatUnit, 0, len(tokens)+len(dialogues))
	tIdx, dIdx, mIdx := 0, 0, 0
	emittedEnd := 0

	for tIdx < len(tokens) || dIdx < len(dialogues) {
		if dIdx < len(dialogues) && (tIdx >= len(tokens) || dialogues[dIdx].Start < tokens[tIdx].StartByte) {
			d := dialogues[dIdx]
			dIdx++
			units, mIdx, emittedEnd = emitPrecedingEntities(units, text, outerMentions, mIdx, d.Start, emittedEnd)
			units = append(units, makeDialogueUnit(text, d, mentions))
			emittedEnd = max(emittedEnd, d.End)
			for mIdx < len(outerMentions) && outerMentions[mIdx].StartByte < d.End {
				mIdx++
			}
			continue
		}

		tok := tokens[tIdx]
		tIdx++
		units, mIdx, emittedEnd = emitPrecedingEntities(units, text, outerMentions, mIdx, tok.StartByte, emittedEnd)
		if tok.StartByte < emittedEnd {
			continue
		}
		if mIdx < len(outerMentions) &&
			tok.StartByte < outerMentions[mIdx].EndByte &&
			tok.EndByte > outerMentions[mIdx].StartByte {
			m := outerMentions[mIdx]
			units = append(units, makeEntityUnit(text, m))
			emittedEnd = m.EndByte
			mIdx++
			continue
		}
		units = append(units, makeWordOrPunctUnit(tok))
	}

	for mIdx < len(outerMentions) {
		units = append(units, makeEntityUnit(text, outerMentions[mIdx]))
		mIdx++
	}
	return units
}

func validDialogueSpans(text string, spans []forensic.ByteSpan) []forensic.ByteSpan {
	if len(spans) == 0 {
		return nil
	}
	out := make([]forensic.ByteSpan, 0, len(spans))
	cursor := 0
	for _, sp := range spans {
		if sp.Start < cursor || sp.Start >= sp.End || sp.End > len(text) {
			continue
		}
		out = append(out, sp)
		cursor = sp.End
	}
	return out
}

func emitPrecedingEntities(
	units []beatUnit,
	text string,
	outerMentions []linker.Mention,
	mIdx int,
	limit int,
	emittedEnd int,
) ([]beatUnit, int, int) {
	for mIdx < len(outerMentions) && outerMentions[mIdx].EndByte <= limit {
		m := outerMentions[mIdx]
		units = append(units, makeEntityUnit(text, m))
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

func makeDialogueUnit(text string, sp forensic.ByteSpan, mentions []linker.Mention) beatUnit {
	return beatUnit{
		kind:          unitDialogue,
		start:         sp.Start,
		end:           sp.End,
		text:          text[sp.Start:sp.End],
		innerMentions: innerMentionsFor(sp.Start, sp.End, mentions),
	}
}

func makeWordOrPunctUnit(tok nlp.Token) beatUnit {
	if nlp.IsPunctTag(tok.Tag, tok.Text) {
		return beatUnit{
			kind:  unitPunct,
			start: tok.StartByte,
			end:   tok.EndByte,
			text:  tok.Text,
			lower: tok.Text,
			tag:   tok.Tag,
		}
	}
	return beatUnit{
		kind:  unitWord,
		start: tok.StartByte,
		end:   tok.EndByte,
		text:  tok.Text,
		lower: tok.Lower,
		tag:   tok.Tag,
	}
}

func makeEntityUnit(text string, m linker.Mention) beatUnit {
	surf := text[m.StartByte:m.EndByte]
	return beatUnit{
		kind:    unitEntity,
		start:   m.StartByte,
		end:     m.EndByte,
		text:    surf,
		lower:   strings.ToLower(surf),
		tag:     tagNNP,
		mention: m,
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

func applyParticipialGuard(units []beatUnit) {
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
		}
	}
}

func prevNonCommaUnit(units []beatUnit, idx int) *beatUnit {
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

func isPreNominalModifier(u *beatUnit) bool {
	if u.kind != unitWord {
		return false
	}
	return u.tag == tagDT || u.tag == tagPRPPoss || u.tag == tagCD || strings.HasPrefix(u.tag, tagPrefixAdj)
}

func isFollowedByNominal(units []beatUnit, idx int) bool {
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

func splitBeatSentences(units []beatUnit) [][]beatUnit {
	var sentences [][]beatUnit
	start := 0
	for i, u := range units {
		if u.kind == unitPunct && isSentenceTerminal(u.text) {
			if i > start {
				sentences = append(sentences, units[start:i])
			}
			start = i + 1
		}
	}
	if start < len(units) {
		sentences = append(sentences, units[start:])
	}
	return sentences
}

func isSentenceTerminal(s string) bool {
	switch s {
	case ".", "!", "?", "…", "...":
		return true
	default:
		return false
	}
}

func splitBeatClauses(sent []beatUnit) [][]beatUnit {
	var clauses [][]beatUnit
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

func isClauseSplitter(sent []beatUnit, idx, clauseStart int) bool {
	if idx <= clauseStart || idx+1 >= len(sent) {
		return false
	}
	u := sent[idx]
	cur := sent[clauseStart:idx]
	rest := sent[idx+1:]

	switch {
	case u.kind == unitPunct && (u.text == ";" || u.text == "—" || u.text == "--"):
		return hasVerbOrDialogue(cur) && hasVerbOrDialogue(rest)
	case u.kind == unitPunct && u.text == ",":
		return hasNarrativeVerb(cur) && startsWithFiniteVerb(rest)
	case u.kind == unitWord && (u.tag == tagCC || isCoordConj(u.lower) || isSubordinator(u.lower)):
		return hasVerbOrDialogue(cur) && hasVerbOrDialogue(rest)
	default:
		return false
	}
}

func hasVerbOrDialogue(units []beatUnit) bool {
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

func hasNarrativeVerb(units []beatUnit) bool {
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

func startsWithFiniteVerb(units []beatUnit) bool {
	for _, u := range units {
		if u.kind == unitPunct {
			continue
		}
		if u.kind != unitWord {
			return false
		}
		switch u.tag {
		case "VBD", "VBP", "VBZ", tagModal:
			return true
		default:
			return false
		}
	}
	return false
}

func isVerbOrModalTag(tag string) bool {
	return strings.HasPrefix(tag, tagPrefixVerb) || tag == tagModal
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
		"although", "though", "as", "since", "unless", "if", "where":
		return true
	default:
		return false
	}
}

func compressBeatClause(clause []beatUnit) (beatLine, bool) {
	trimmed := trimEdgePunct(clause)
	if len(trimmed) == 0 {
		return beatLine{}, false
	}
	if hasDialogueUnit(trimmed) {
		return compressDialogueClause(trimmed)
	}
	return compressNarrativeClause(trimmed)
}

func trimEdgePunct(units []beatUnit) []beatUnit {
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

func hasDialogueUnit(units []beatUnit) bool {
	for _, u := range units {
		if u.kind == unitDialogue {
			return true
		}
	}
	return false
}

func compressDialogueClause(clause []beatUnit) (beatLine, bool) {
	pieces := make([]beatPiece, 0, len(clause))
	nonDialogue := make([]beatUnit, 0, len(clause))

	for _, u := range clause {
		if u.kind == unitDialogue {
			pieces = append(pieces, beatPiece{
				text:          u.text,
				innerMentions: u.innerMentions,
				origStart:     u.start,
			})
		} else {
			nonDialogue = append(nonDialogue, u)
		}
	}

	tagPieces := extractSpeechTag(nonDialogue)
	if len(tagPieces) > 0 {
		pieces = append(pieces, beatPiece{
			text:           beatTagSep,
			isMask:         true,
			noLeadingSpace: true,
		})
		tagPieces[0].noLeadingSpace = true
		pieces = append(pieces, tagPieces...)
	}

	if len(pieces) == 0 {
		return beatLine{}, false
	}
	return beatLine{pieces: pieces}, true
}

func extractSpeechTag(units []beatUnit) []beatPiece {
	trimmed := trimEdgePunct(units)
	if len(trimmed) == 0 {
		return nil
	}
	emittedEntities := make(map[int]bool)
	verbIdx := findFirstVerbIdx(trimmed)

	var pieces []beatPiece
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

func compressNarrativeClause(clause []beatUnit) (beatLine, bool) {
	emittedEntities := make(map[int]bool)
	verbIdx := findFirstVerbIdx(clause)
	if verbIdx < 0 {
		return compressVerblessClause(clause, emittedEntities)
	}

	subjEnd := verbIdx
	if subjEnd > 0 && clause[subjEnd-1].kind == unitWord && isNegationWord(clause[subjEnd-1].lower) {
		subjEnd--
	}

	pieces := make([]beatPiece, 0, len(clause))
	pieces = append(pieces, extractNPHead(clause[:subjEnd], emittedEntities)...)

	verbStart := subjEnd
	verbPieces, afterVerb := extractVerbCore(clause, verbStart)
	pieces = append(pieces, verbPieces...)

	linking := endsWithLinkingVerb(clause[verbStart:afterVerb])
	objEnd := findObjectEnd(clause, afterVerb)
	objUnits := clause[afterVerb:objEnd]
	pieces = append(pieces, extractObjectOrPredicate(objUnits, linking, emittedEntities)...)

	if objEnd < len(clause) && isTrailingParticle(clause, objEnd) {
		pieces = append(pieces, unitToPiece(clause[objEnd]))
		objEnd++
	}

	ppPieces := extractSpatialPP(clause[objEnd:], emittedEntities)
	pieces = append(pieces, ppPieces...)

	pieces = append(pieces, rescueMissingEntities(clause, emittedEntities)...)
	if len(pieces) == 0 {
		return beatLine{}, false
	}
	return beatLine{pieces: pieces}, true
}

func compressVerblessClause(clause []beatUnit, emitted map[int]bool) (beatLine, bool) {
	pieces := collectEntities(clause, emitted)
	if len(pieces) == 0 {
		for _, u := range clause {
			if u.kind == unitWord && (strings.HasPrefix(u.tag, tagPrefixNoun) || u.tag == tagPronoun) {
				pieces = append(pieces, unitToPiece(u))
			}
		}
	}
	if len(pieces) == 0 {
		return beatLine{}, false
	}
	return beatLine{pieces: pieces}, true
}

func findFirstVerbIdx(units []beatUnit) int {
	for i, u := range units {
		if u.kind == unitWord && isVerbOrModalTag(u.tag) {
			return i
		}
	}
	return -1
}

func extractNPHead(units []beatUnit, emitted map[int]bool) []beatPiece {
	entities := collectEntities(units, emitted)
	if len(entities) > 0 {
		return entities
	}
	for _, u := range slices.Backward(units) {
		if u.kind != unitWord {
			continue
		}
		if strings.HasPrefix(u.tag, tagPrefixNoun) || u.tag == tagPronoun || u.tag == tagEX {
			return []beatPiece{unitToPiece(u)}
		}
	}
	return nil
}

func extractVerbCore(clause []beatUnit, start int) ([]beatPiece, int) {
	chain := make([]beatUnit, 0)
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

	pieces := make([]beatPiece, 0, len(chain)+1)
	for i, u := range chain {
		if shouldDropAuxiliary(chain, i) {
			continue
		}
		pieces = append(pieces, unitToPiece(u))
	}

	if pos < len(clause) && isPhrasalParticleUnit(clause, pos) {
		pieces = append(pieces, unitToPiece(clause[pos]))
		pos++
	}
	return pieces, pos
}

func hasFollowingVerb(clause []beatUnit, idx int) bool {
	if idx >= len(clause) {
		return false
	}
	u := clause[idx]
	return u.kind == unitWord && strings.HasPrefix(u.tag, tagPrefixVerb)
}

func shouldDropAuxiliary(chain []beatUnit, idx int) bool {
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

func endsWithLinkingVerb(units []beatUnit) bool {
	for _, u := range slices.Backward(units) {
		if u.kind == unitWord && strings.HasPrefix(u.tag, tagPrefixVerb) {
			return nlp.IsLinkingVerb(u.lower)
		}
	}
	return false
}

func isPhrasalParticleUnit(clause []beatUnit, idx int) bool {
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

func isTrailingParticle(clause []beatUnit, idx int) bool {
	u := clause[idx]
	if u.kind != unitWord {
		return false
	}
	if u.tag == tagParticle {
		return true
	}
	return isDirectionalParticle(u.lower) && !hasPrepositionalObject(clause[idx+1:])
}

func hasPrepositionalObject(rest []beatUnit) bool {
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

func findObjectEnd(clause []beatUnit, start int) int {
	for i := start; i < len(clause); i++ {
		u := clause[i]
		if u.kind == unitPunct {
			return i
		}
		if u.kind == unitWord &&
			(u.tag == tagPrep || u.tag == tagTo || u.tag == tagParticle || isSpatialPrep(u.lower)) {
			return i
		}
	}
	return len(clause)
}

func extractObjectOrPredicate(units []beatUnit, linking bool, emitted map[int]bool) []beatPiece {
	if len(units) == 0 {
		return nil
	}
	if linking {
		return extractPredicateComplement(units, emitted)
	}
	entities := collectEntities(units, emitted)
	if len(entities) > 0 {
		return entities
	}
	return extractObjectHead(units)
}

func extractPredicateComplement(units []beatUnit, emitted map[int]bool) []beatPiece {
	entities := collectEntities(units, emitted)
	for _, u := range slices.Backward(units) {
		if u.kind == unitWord && (strings.HasPrefix(u.tag, tagPrefixAdj) || u.tag == tagVBN) {
			if len(entities) > 0 {
				return append(entities, unitToPiece(u))
			}
			return []beatPiece{unitToPiece(u)}
		}
	}
	if len(entities) > 0 {
		return entities
	}
	return extractObjectHead(units)
}

func extractObjectHead(units []beatUnit) []beatPiece {
	for i, u := range units {
		if u.kind == unitWord && u.tag == tagVBG {
			out := []beatPiece{unitToPiece(u)}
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
	for _, u := range slices.Backward(units) {
		if u.kind != unitWord {
			continue
		}
		if strings.HasPrefix(u.tag, tagPrefixNoun) || u.tag == tagPronoun || u.tag == tagVBG {
			return []beatPiece{unitToPiece(u)}
		}
	}
	return nil
}

func extractSpatialPP(rest []beatUnit, emitted map[int]bool) []beatPiece {
	for i := range rest {
		u := rest[i]
		if u.kind != unitWord || !isSpatialPrep(u.lower) {
			continue
		}
		ppUnits := collectPPBody(rest[i+1:])
		if len(ppUnits) == 0 {
			continue
		}
		if u.lower == "to" && ppUnits[0].kind == unitWord && strings.HasPrefix(ppUnits[0].tag, tagPrefixVerb) {
			continue
		}
		head := extractPPHead(ppUnits, emitted)
		if len(head) == 0 {
			continue
		}
		out := make([]beatPiece, 0, 1+len(head))
		out = append(out, unitToPiece(u))
		out = append(out, head...)
		return out
	}
	return nil
}

func collectPPBody(rest []beatUnit) []beatUnit {
	end := 0
	for end < len(rest) {
		u := rest[end]
		if u.kind == unitPunct {
			break
		}
		if u.kind == unitWord && (u.tag == tagPrep || u.tag == tagTo) {
			break
		}
		end++
	}
	return rest[:end]
}

func extractPPHead(units []beatUnit, emitted map[int]bool) []beatPiece {
	entities := collectEntities(units, emitted)
	if len(entities) > 0 {
		return entities
	}
	for _, u := range slices.Backward(units) {
		if u.kind == unitWord && (strings.HasPrefix(u.tag, tagPrefixNoun) || u.tag == tagPronoun) {
			return []beatPiece{unitToPiece(u)}
		}
	}
	for _, u := range slices.Backward(units) {
		if u.kind == unitWord && strings.HasPrefix(u.tag, tagPrefixAdj) {
			return []beatPiece{unitToPiece(u)}
		}
	}
	return nil
}

func collectEntities(units []beatUnit, emitted map[int]bool) []beatPiece {
	var out []beatPiece
	for _, u := range units {
		if u.kind == unitEntity && !emitted[u.start] {
			emitted[u.start] = true
			out = append(out, unitToPiece(u))
		}
	}
	return out
}

func rescueMissingEntities(clause []beatUnit, emitted map[int]bool) []beatPiece {
	var out []beatPiece
	for _, u := range clause {
		if u.kind == unitEntity && !emitted[u.start] {
			emitted[u.start] = true
			out = append(out, unitToPiece(u))
		}
	}
	return out
}

func unitToPiece(u beatUnit) beatPiece {
	if u.kind == unitEntity {
		m := u.mention
		return beatPiece{
			text:    u.text,
			mention: &m,
		}
	}
	return beatPiece{text: u.text}
}

func formatBeatLines(lines []beatLine) Result {
	if len(lines) == 0 {
		fallback := beatBullet + collapsedMarker
		return Result{
			Text: fallback,
			MaskSpans: []ByteSpan{
				{Start: 0, End: len(beatBullet)},
				{Start: len(beatBullet), End: len(fallback)},
			},
		}
	}

	var buf strings.Builder
	var outMentions []linker.Mention
	maskSpans := make([]ByteSpan, 0, len(lines))

	for i, line := range lines {
		if i > 0 {
			buf.WriteByte('\n')
		}
		bStart := buf.Len()
		buf.WriteString(beatBullet)
		maskSpans = append(maskSpans, ByteSpan{Start: bStart, End: buf.Len()})

		for j, piece := range line.pieces {
			if j > 0 && !piece.noLeadingSpace && !isAttachedSuffix(piece.text) {
				buf.WriteByte(' ')
			}
			pStart := buf.Len()
			buf.WriteString(piece.text)
			pEnd := buf.Len()

			if piece.isMask {
				maskSpans = append(maskSpans, ByteSpan{Start: pStart, End: pEnd})
			}
			if piece.mention != nil {
				m := *piece.mention
				m.StartByte = pStart
				m.EndByte = pEnd
				m.Candidates = slices.Clone(m.Candidates)
				outMentions = append(outMentions, m)
			}
			for _, im := range piece.innerMentions {
				offset := pStart - piece.origStart
				m := im
				m.StartByte = im.StartByte + offset
				m.EndByte = im.EndByte + offset
				m.Candidates = slices.Clone(m.Candidates)
				outMentions = append(outMentions, m)
			}
		}
	}

	return Result{
		Text:      buf.String(),
		Mentions:  outMentions,
		MaskSpans: maskSpans,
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

func isDirectionalParticle(lower string) bool {
	switch lower {
	case "on", "off", "out", "up", "down", "away", "back", "round", "through":
		return true
	default:
		return false
	}
}

func isSpatialPrep(lower string) bool {
	switch lower {
	case "to", "into", "from", "toward", "towards", "onto", "through", "across",
		"down", "up", "over", "under", "behind", "beside", "against", "inside",
		"outside", "past", "along", "at", "in", "on":
		return true
	default:
		return false
	}
}

func isAttachedSuffix(s string) bool {
	if s == "" {
		return false
	}
	lower := strings.ToLower(s)
	if lower == "n't" || lower == "n’t" {
		return true
	}
	return strings.HasPrefix(s, "'") || strings.HasPrefix(s, "’")
}
