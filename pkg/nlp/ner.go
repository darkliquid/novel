package nlp

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/jdkato/prose/v2"
)

const (
	maxProperPhraseWords = 3
	tagNNP               = "NNP"
	tagNNPS              = "NNPS"
)

// Entity represents a named entity extracted by prose/v2 NER.
type Entity struct {
	Text  string
	Label string // e.g. "PERSON", "GPE", "LOC", "ORG"
}

// ExtractEntities runs lazy prose/v2 named-entity extraction on text.
// Calling ExtractEntities on a nil *Tagger is safe and uses a one-off extraction document.
func (t *Tagger) ExtractEntities(text string) []Entity {
	if strings.TrimSpace(text) == "" {
		return nil
	}
	opts := []prose.DocOpt{
		prose.WithExtraction(true),
		prose.WithSegmentation(false),
	}
	if model := t.getNERModel(); model != nil {
		opts = append(opts, prose.UsingModel(model))
	}
	doc, err := prose.NewDocument(text, opts...)
	if err != nil || doc == nil {
		return nil
	}
	raw := doc.Entities()
	if len(raw) == 0 {
		return nil
	}
	entities := make([]Entity, 0, len(raw))
	for _, ent := range raw {
		cleaned := strings.TrimSpace(ent.Text)
		if cleaned == "" {
			continue
		}
		entities = append(entities, Entity{
			Text:  cleaned,
			Label: ent.Label,
		})
	}
	return entities
}

// ExtractProperNounPhrases POS-tags text and groups contiguous NNP/NNPS tokens (up to 3 words)
// where each token starts with an uppercase letter and contains at least one lowercase letter,
// capturing sentence-initial proper nouns while ignoring ALL-CAPS shouting.
func (t *Tagger) ExtractProperNounPhrases(text string) []string {
	tokens := t.TagPlain(text)
	if len(tokens) == 0 {
		return nil
	}
	var phrases []string
	var cur []string
	flush := func() {
		if len(cur) == 0 {
			return
		}
		phrase := trimPhrasePunct(strings.Join(cur, " "))
		if phrase != "" {
			phrases = append(phrases, phrase)
		}
		cur = cur[:0]
	}

	for _, tok := range tokens {
		if tok.Tag != tagNNP && tok.Tag != tagNNPS {
			flush()
			continue
		}
		cleaned := trimPhrasePunct(tok.Text)
		if !isTitleCaseProperToken(cleaned) {
			flush()
			continue
		}
		cur = append(cur, cleaned)
		if len(cur) >= maxProperPhraseWords {
			flush()
		}
	}
	flush()
	return phrases
}

func (t *Tagger) getNERModel() *prose.Model {
	if t == nil {
		return nil
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.nerModel == nil {
		doc, err := prose.NewDocument("init", prose.WithExtraction(true), prose.WithSegmentation(false))
		if err == nil && doc != nil {
			t.nerModel = doc.Model
		}
	}
	return t.nerModel
}

func trimPhrasePunct(s string) string {
	return strings.TrimFunc(s, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
}

func isTitleCaseProperToken(word string) bool {
	if word == "" {
		return false
	}
	first, _ := utf8.DecodeRuneInString(word)
	if !unicode.IsUpper(first) {
		return false
	}
	for _, r := range word {
		if unicode.IsLower(r) {
			return true
		}
	}
	return false
}
