package beats

import (
	"slices"
	"strings"

	"github.com/darkliquid/novel/pkg/core"
	"github.com/darkliquid/novel/pkg/linker"
)

// Fixed Penn Treebank POS vocabulary IDs aligned 1:1 with encoder subword tokens.
const (
	POSIDPad   int64 = 0
	POSIDNN    int64 = 1
	POSIDNNS   int64 = 2
	POSIDNNP   int64 = 3
	POSIDNNPS  int64 = 4
	POSIDPRP   int64 = 5
	POSIDPRPP  int64 = 6
	POSIDVBD   int64 = 7
	POSIDVBP   int64 = 8
	POSIDVBZ   int64 = 9
	POSIDVB    int64 = 10
	POSIDVBG   int64 = 11
	POSIDVBN   int64 = 12
	POSIDMD    int64 = 13
	POSIDJJ    int64 = 14
	POSIDJJR   int64 = 15
	POSIDJJS   int64 = 16
	POSIDRB    int64 = 17
	POSIDRBR   int64 = 18
	POSIDRBS   int64 = 19
	POSIDIN    int64 = 20
	POSIDTO    int64 = 21
	POSIDRP    int64 = 22
	POSIDDT    int64 = 23
	POSIDCC    int64 = 24
	POSIDCD    int64 = 25
	POSIDEX    int64 = 26
	POSIDPunct int64 = 27
	POSIDOther int64 = 28
)

// Fixed entity / proper-noun / dialogue vocabulary IDs aligned with encoder subword tokens.
const (
	EntityIDNone      int64 = 0
	EntityIDCharacter int64 = 1
	EntityIDLocation  int64 = 2
	EntityIDFaction   int64 = 3
	EntityIDObject    int64 = 4
	EntityIDEvent     int64 = 5
	EntityIDPropN     int64 = 6
	EntityIDDialogue  int64 = 7
)

// Fixed shallow dependency role vocabulary IDs aligned with encoder subword tokens.
const (
	DepIDNone      int64 = 0
	DepIDRoot      int64 = 1
	DepIDSubj      int64 = 2
	DepIDObj       int64 = 3
	DepIDPred      int64 = 4
	DepIDAux       int64 = 5
	DepIDNeg       int64 = 6
	DepIDParticle  int64 = 7
	DepIDPrep      int64 = 8
	DepIDPrepObj   int64 = 9
	DepIDAdjMod    int64 = 10
	DepIDAdvMod    int64 = 11
	DepIDDiscourse int64 = 12
	DepIDSpeechTag int64 = 13
	DepIDPunct     int64 = 14
)

// POSTagID maps a Penn Treebank POS tag to its fixed feature tensor integer ID.
func POSTagID(tag string) int64 {
	switch tag {
	case "":
		return POSIDPad
	case "NN":
		return POSIDNN
	case "NNS":
		return POSIDNNS
	case "NNP":
		return POSIDNNP
	case "NNPS":
		return POSIDNNPS
	case "PRP":
		return POSIDPRP
	case "PRP$":
		return POSIDPRPP
	case "VBD":
		return POSIDVBD
	case "VBP":
		return POSIDVBP
	case "VBZ":
		return POSIDVBZ
	case "VB":
		return POSIDVB
	case "VBG":
		return POSIDVBG
	case "VBN":
		return POSIDVBN
	case "MD":
		return POSIDMD
	case "JJ":
		return POSIDJJ
	case "JJR":
		return POSIDJJR
	case "JJS":
		return POSIDJJS
	case "RB":
		return POSIDRB
	case "RBR":
		return POSIDRBR
	case "RBS":
		return POSIDRBS
	case "IN":
		return POSIDIN
	case "TO":
		return POSIDTO
	case "RP":
		return POSIDRP
	case "DT":
		return POSIDDT
	case "CC":
		return POSIDCC
	case "CD":
		return POSIDCD
	case "EX":
		return POSIDEX
	case ".", ",", ":", "(", ")", "``", "''", `""`, "#", "$", "SYM", "HYPH", "-LRB-", "-RRB-":
		return POSIDPunct
	default:
		return POSIDOther
	}
}

// EntityKindID maps a Token's Story Bible archetype, NER label, or proper-noun tag to a fixed integer ID.
func EntityKindID(tok Token, inDialogue bool) int64 {
	if id := noteTypeEntityID(tok.EntityType); id != EntityIDNone {
		return id
	}
	switch strings.ToUpper(strings.TrimSpace(tok.NERLabel)) {
	case "PERSON", "CHARACTER":
		return EntityIDCharacter
	case "LOC", "GPE", "LOCATION":
		return EntityIDLocation
	case "ORG", "FACTION":
		return EntityIDFaction
	case "OBJECT":
		return EntityIDObject
	case "EVENT":
		return EntityIDEvent
	case nerLabelPropN:
		return EntityIDPropN
	default:
	}
	if tok.Tag == tagNNP || tok.Tag == tagNNPS {
		return EntityIDPropN
	}
	if inDialogue {
		return EntityIDDialogue
	}
	return EntityIDNone
}

func noteTypeEntityID(nt core.NoteType) int64 {
	switch nt {
	case core.NoteTypeCharacter:
		return EntityIDCharacter
	case core.NoteTypeLocation:
		return EntityIDLocation
	case core.NoteTypeFaction:
		return EntityIDFaction
	case core.NoteTypeObject:
		return EntityIDObject
	case core.NoteTypeEvent:
		return EntityIDEvent
	case core.NoteTypeRule, core.NoteTypeSecret, core.NoteTypePlot,
		core.NoteTypeTheme, core.NoteTypeIdea, core.NoteTypeQuestion:
		return EntityIDPropN
	default:
		return EntityIDNone
	}
}

// DepRelID maps a shallow DepRel label to its fixed feature tensor integer ID.
func DepRelID(dep DepRel) int64 {
	switch dep {
	case DepRoot:
		return DepIDRoot
	case DepSubj:
		return DepIDSubj
	case DepObj:
		return DepIDObj
	case DepPred:
		return DepIDPred
	case DepAux:
		return DepIDAux
	case DepNeg:
		return DepIDNeg
	case DepParticle:
		return DepIDParticle
	case DepPrep:
		return DepIDPrep
	case DepPrepObj:
		return DepIDPrepObj
	case DepAdjMod:
		return DepIDAdjMod
	case DepAdvMod:
		return DepIDAdvMod
	case DepDiscourse:
		return DepIDDiscourse
	case DepSpeechTag:
		return DepIDSpeechTag
	case DepPunct:
		return DepIDPunct
	case DepConj, DepMark, DepDet:
		return DepIDNone
	default:
		return DepIDNone
	}
}

// AlignSubwordFeatures projects pre-tagged ParagraphInput POS tags, entity/proper-noun labels,
// and shallow dependency roles onto subword token positions via UTF-8 byte-span overlap.
func AlignSubwordFeatures(subwords []SubwordToken, in ParagraphInput) ([]int64, []int64, []int64) {
	n := len(subwords)
	posIDs := make([]int64, n)
	entityIDs := make([]int64, n)
	depIDs := make([]int64, n)

	for i, sw := range subwords {
		if sw.IsSpecial || sw.EndByte <= sw.StartByte {
			continue
		}
		inDlg := insideAnySpan(sw.StartByte, sw.EndByte, in.DialogueSpans)
		if tok, ok := findOverlappingToken(in.Tokens, sw.StartByte, sw.EndByte); ok {
			posIDs[i] = POSTagID(tok.Tag)
			entityIDs[i] = EntityKindID(tok, inDlg)
			depIDs[i] = DepRelID(tok.Dep)
			continue
		}
		if m, ok := findOverlappingMention(in.Mentions, sw.StartByte, sw.EndByte); ok {
			posIDs[i] = POSIDNNP
			entityIDs[i] = noteTypeEntityID(m.NoteType)
			continue
		}
		if inDlg {
			entityIDs[i] = EntityIDDialogue
		}
	}
	return posIDs, entityIDs, depIDs
}

func findOverlappingToken(tokens []Token, start, end int) (Token, bool) {
	idx, _ := slices.BinarySearchFunc(tokens, start, func(tok Token, target int) int {
		if tok.EndByte <= target {
			return -1
		}
		if tok.StartByte > target {
			return 1
		}
		return 0
	})
	for j := max(0, idx-1); j < len(tokens); j++ {
		tok := tokens[j]
		if tok.StartByte >= end {
			break
		}
		if tok.EndByte > start {
			return tok, true
		}
	}
	return Token{}, false
}

// BuildInlineAnnotatedText injects inline entity markers (e.g. "[ENT:CHARACTER] ") before
// Story Bible mentions for standard 2/3-input encoder models trained with inline tags,
// returning the annotated string and a byte-index map back into in.Text.
func BuildInlineAnnotatedText(in ParagraphInput) (string, []int) {
	mentions := normalizeMentions(in.Text, in.Mentions)
	if len(mentions) == 0 {
		identity := make([]int, len(in.Text)+1)
		for i := range identity {
			identity[i] = i
		}
		return in.Text, identity
	}

	var sb strings.Builder
	sb.Grow(len(in.Text) + len(mentions)*int(POSIDOther))
	posMap := make([]int, 0, len(in.Text)+len(mentions)*int(POSIDOther)+1)
	cursor := 0
	for _, m := range mentions {
		if m.StartByte < cursor {
			continue
		}
		appendMappedSlice(&sb, &posMap, in.Text, cursor, m.StartByte)
		marker := inlineMarkerForMention(m)
		sb.WriteString(marker)
		for range len(marker) {
			posMap = append(posMap, m.StartByte)
		}
		appendMappedSlice(&sb, &posMap, in.Text, m.StartByte, m.EndByte)
		cursor = m.EndByte
	}
	appendMappedSlice(&sb, &posMap, in.Text, cursor, len(in.Text))
	posMap = append(posMap, len(in.Text))
	return sb.String(), posMap
}

func appendMappedSlice(sb *strings.Builder, posMap *[]int, text string, start, end int) {
	if end <= start {
		return
	}
	sb.WriteString(text[start:end])
	for i := start; i < end; i++ {
		*posMap = append(*posMap, i)
	}
}

func inlineMarkerForMention(m linker.Mention) string {
	switch m.NoteType {
	case core.NoteTypeCharacter:
		return "[ENT:CHARACTER] "
	case core.NoteTypeLocation:
		return "[ENT:LOCATION] "
	case core.NoteTypeFaction:
		return "[ENT:FACTION] "
	case core.NoteTypeObject:
		return "[ENT:OBJECT] "
	case core.NoteTypeEvent:
		return "[ENT:EVENT] "
	case core.NoteTypeRule, core.NoteTypeSecret, core.NoteTypePlot,
		core.NoteTypeTheme, core.NoteTypeIdea, core.NoteTypeQuestion:
		return "[ENT:PROPN] "
	default:
		return "[ENT:PROPN] "
	}
}
