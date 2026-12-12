package nlp

import (
	"strconv"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	"github.com/jdkato/prose/v2"

	"github.com/darkliquid/novel/pkg/lint/forensic"
)

const (
	quotePrefix = "Quote"
	entityRsquo = "&rsquo;"
	tagPrefixRB = "RB"
)

// Token is a POS-tagged token mapped back to exact byte offsets in the original paragraph.
type Token struct {
	Text      string
	Lower     string
	Tag       string
	StartByte int
	EndByte   int
}

// TaggedParagraph holds dialogue spans and POS-tagged non-dialogue tokens for one paragraph.
type TaggedParagraph struct {
	Text          string
	DialogueSpans []forensic.ByteSpan
	Tokens        []Token
}

// Tagger lazily initializes and reuses prose/v2 models safely across goroutines.
type Tagger struct {
	mu       sync.Mutex
	model    *prose.Model
	nerModel *prose.Model
}

// NewTagger creates a reusable Tagger whose underlying prose/v2 model is loaded lazily on first use.
func NewTagger() *Tagger {
	return &Tagger{}
}

// TagParagraph finds dialogue spans in text using seg and POS-tags the surrounding non-dialogue prose,
// mapping every returned token back to exact byte offsets in text.
// Calling TagParagraph on a nil *Tagger is safe and uses a one-off tagging document.
func (t *Tagger) TagParagraph(text string, seg *forensic.Segmenter) TaggedParagraph {
	if strings.TrimSpace(text) == "" {
		return TaggedParagraph{Text: text}
	}
	if seg == nil {
		seg = forensic.NewSegmenter(nil, nil)
	}
	dialogueSpans := seg.FindDialogueSpans(text)
	posData := buildPOSInput(text, dialogueSpans)
	tokens := t.tagAndMap(text, posData)
	return TaggedParagraph{
		Text:          text,
		DialogueSpans: dialogueSpans,
		Tokens:        tokens,
	}
}

// TagPlain POS-tags text without dialogue masking and maps every returned token back to exact byte offsets in text.
// Calling TagPlain on a nil *Tagger is safe and uses a one-off tagging document.
func (t *Tagger) TagPlain(text string) []Token {
	if strings.TrimSpace(text) == "" {
		return nil
	}
	posData := buildPOSInput(text, nil)
	return t.tagAndMap(text, posData)
}

func (t *Tagger) getModel() *prose.Model {
	if t == nil {
		return nil
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.model == nil {
		doc, err := prose.NewDocument("", prose.WithExtraction(false), prose.WithSegmentation(false))
		if err == nil && doc != nil {
			t.model = doc.Model
		}
	}
	return t.model
}

type placeholderSpan struct {
	posStart int
	posEnd   int
}

type posInputData struct {
	text         string
	posToOrig    []int
	placeholders []placeholderSpan
}

func buildPOSInput(text string, dialogueSpans []forensic.ByteSpan) posInputData {
	var buf strings.Builder
	buf.Grow(len(text))
	posToOrig := make([]int, 0, len(text)+1)
	placeholders := make([]placeholderSpan, 0, len(dialogueSpans))

	cursor := 0
	for idx, sp := range dialogueSpans {
		if sp.Start < cursor || sp.Start >= sp.End || sp.End > len(text) {
			continue
		}
		if sp.Start > cursor {
			appendSanitizedSegment(&buf, &posToOrig, text, cursor, sp.Start)
		}
		if buf.Len() > 0 && !isASCIIWhitespace(buf.String()[buf.Len()-1]) {
			buf.WriteByte(' ')
			posToOrig = append(posToOrig, sp.Start)
		}

		phStart := buf.Len()
		ph := quotePrefix + strconv.Itoa(idx)
		buf.WriteString(ph)
		for range len(ph) {
			posToOrig = append(posToOrig, sp.Start)
		}
		phEnd := buf.Len()
		placeholders = append(placeholders, placeholderSpan{
			posStart: phStart,
			posEnd:   phEnd,
		})

		if sp.End < len(text) && needsTrailingSpace(text[sp.End]) {
			buf.WriteByte(' ')
			posToOrig = append(posToOrig, sp.End)
		}
		cursor = sp.End
	}
	if cursor < len(text) {
		appendSanitizedSegment(&buf, &posToOrig, text, cursor, len(text))
	}
	posToOrig = append(posToOrig, len(text))

	return posInputData{
		text:         buf.String(),
		posToOrig:    posToOrig,
		placeholders: placeholders,
	}
}

func appendSanitizedSegment(buf *strings.Builder, posToOrig *[]int, text string, start, end int) {
	for i := start; i < end; {
		if strings.HasPrefix(text[i:end], entityRsquo) {
			buf.WriteByte('\'')
			*posToOrig = append(*posToOrig, i)
			i += len(entityRsquo)
			continue
		}
		r, sz := utf8.DecodeRuneInString(text[i:end])
		switch r {
		case '\u201c', '\u201d':
			buf.WriteByte('"')
			*posToOrig = append(*posToOrig, i)
		case '\u2018', '\u2019':
			buf.WriteByte('\'')
			*posToOrig = append(*posToOrig, i)
		default:
			buf.WriteString(text[i : i+sz])
			for k := range sz {
				*posToOrig = append(*posToOrig, i+k)
			}
		}
		i += sz
	}
}

func isASCIIWhitespace(b byte) bool {
	return b == ' ' || b == '\t' || b == '\n' || b == '\r'
}

func needsTrailingSpace(b byte) bool {
	if isASCIIWhitespace(b) {
		return false
	}
	switch b {
	case '.', ',', ';', ':', '!', '?', ')', ']':
		return false
	default:
		return true
	}
}

func (t *Tagger) tagAndMap(orig string, posData posInputData) []Token {
	if strings.TrimSpace(posData.text) == "" {
		return nil
	}
	opts := []prose.DocOpt{
		prose.WithExtraction(false),
		prose.WithSegmentation(false),
	}
	if model := t.getModel(); model != nil {
		opts = append(opts, prose.UsingModel(model))
	}
	doc, err := prose.NewDocument(posData.text, opts...)
	if err != nil || doc == nil {
		return nil
	}

	rawTokens := doc.Tokens()
	tokens := make([]Token, 0, len(rawTokens))
	posCursor := 0
	phIdx := 0

	for _, tok := range rawTokens {
		if tok.Text == "" {
			continue
		}
		rel := strings.Index(posData.text[posCursor:], tok.Text)
		if rel < 0 {
			continue
		}
		matchStart := posCursor + rel
		matchEnd := matchStart + len(tok.Text)
		posCursor = matchEnd

		for phIdx < len(posData.placeholders) && posData.placeholders[phIdx].posEnd <= matchStart {
			phIdx++
		}
		if phIdx < len(posData.placeholders) {
			ph := posData.placeholders[phIdx]
			if matchStart < ph.posEnd && matchEnd > ph.posStart {
				continue
			}
		}

		origStart := posData.posToOrig[matchStart]
		origEnd := posData.posToOrig[matchEnd]
		if origStart < 0 || origStart >= origEnd || origEnd > len(orig) ||
			!IsRuneBoundary(orig, origStart) || !IsRuneBoundary(orig, origEnd) {
			continue
		}
		tokens = append(tokens, Token{
			Text:      orig[origStart:origEnd],
			Lower:     strings.ToLower(tok.Text),
			Tag:       tok.Tag,
			StartByte: origStart,
			EndByte:   origEnd,
		})
	}
	return tokens
}

// IsLinkingVerb reports whether lower is a common English linking/copular verb.
func IsLinkingVerb(lower string) bool {
	switch lower {
	case "is", "was", "were", "are", "am", "be", "been", "being",
		"seem", "seems", "seemed",
		"feel", "feels", "felt",
		"look", "looks", "looked",
		"become", "becomes", "became",
		"remain", "remains", "remained",
		"stay", "stays", "stayed",
		"grow", "grows", "grew",
		"turn", "turns", "turned",
		"sound", "sounds", "sounded",
		"appear", "appears", "appeared",
		"smell", "smells", "smelled",
		"taste", "tastes", "tasted":
		return true
	default:
		return false
	}
}

// IsBeVerb reports whether lower is a form or contraction of the verb "be".
func IsBeVerb(lower string) bool {
	switch lower {
	case "am", "is", "are", "was", "were", "be", "been", "being", "'m", "'s", "'re":
		return true
	default:
		return false
	}
}

// IsEssentialAdverb reports whether lower is a negation or directional/temporal particle
// that should not be treated as a decorative modifier.
func IsEssentialAdverb(lower string) bool {
	switch lower {
	case "not", "n't", "never", "no", "neither", "nor",
		"up", "down", "in", "out", "off", "away", "back", "on", "over",
		"through", "around", "forward", "ahead", "aside", "apart", "together",
		"here", "there", "now", "then", "again", "still", "yet", "already":
		return true
	default:
		return false
	}
}

// IsSpeechVerb reports whether lower is a common English dialogue attribution verb.
func IsSpeechVerb(lower string) bool {
	switch lower {
	case "said", "asked", "replied", "muttered", "whispered", "shouted", "snapped",
		"growled", "sighed", "murmured", "answered", "called", "cried", "yelled",
		"laughed", "added", "continued", "demanded", "exclaimed", "explained",
		"insisted", "interrupted", "noted", "offered", "promised", "remarked",
		"repeated", "responded", "returned", "screamed", "snorted", "stated",
		"suggested", "told", "warned":
		return true
	default:
		return false
	}
}

// IsPredicateAdjective reports whether tokens[idx] is preceded (looking back past adverbs)
// by a linking verb.
func IsPredicateAdjective(tokens []Token, idx int) bool {
	if idx <= 0 || idx >= len(tokens) {
		return false
	}
	for j := idx - 1; j >= 0; j-- {
		prev := tokens[j]
		if strings.HasPrefix(prev.Tag, tagPrefixRB) || IsEssentialAdverb(prev.Lower) {
			continue
		}
		return IsLinkingVerb(prev.Lower)
	}
	return false
}

// IsPunctTag reports whether a token's POS tag or surface text represents punctuation or whitespace.
func IsPunctTag(tag, text string) bool {
	switch tag {
	case ".", ",", ":", "(", ")", "``", "''", `""`, "#", "$", "SYM", "HYPH", "-LRB-", "-RRB-":
		return true
	default:
	}
	if text == "" {
		return false
	}
	for _, r := range text {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return false
		}
	}
	return true
}

// IsRuneBoundary reports whether byte offset pos lies on a valid UTF-8 rune boundary in s.
func IsRuneBoundary(s string, pos int) bool {
	if pos < 0 || pos > len(s) {
		return false
	}
	return pos == 0 || pos == len(s) || utf8.RuneStart(s[pos])
}
