package stats

import (
	"strings"

	"github.com/darkliquid/novel/pkg/lint/forensic"
	"github.com/darkliquid/novel/pkg/nlp"
)

const (
	posTagPrefixNN       = "NN"
	posTagPrefixVB       = "VB"
	posTagPrefixJJ       = "JJ"
	posTagPrefixRB       = "RB"
	posTagPRP            = "PRP"
	posTagPRPPos         = "PRP$"
	posTagWP             = "WP"
	posTagWPPos          = "WP$"
	posTagDT             = "DT"
	posTagVBG            = "VBG"
	posTagVBN            = "VBN"
	posTagIN             = "IN"
	posTagTO             = "TO"
	maxPassiveAdverbSkip = 2

	openerDialogue    = "dialogue"
	openerNoun        = "noun"
	openerPronoun     = "pronoun"
	openerDeterminer  = "determiner"
	openerParticiple  = "participle"
	openerAdverb      = "adverb"
	openerPreposition = "preposition"
	openerOther       = "other"
)

// POSProfile summarizes part-of-speech texture and syntactic opener diversity on narrative prose.
type POSProfile struct {
	NarrativeWords  int                `json:"narrativeWords"`
	NounPct         float64            `json:"nounPct"`
	VerbPct         float64            `json:"verbPct"`
	AdjPct          float64            `json:"adjPct"`
	AdvPct          float64            `json:"advPct"`
	PronounPct      float64            `json:"pronounPct"`
	ModifierRatio   float64            `json:"modifierRatio"`
	PassivePer1K    float64            `json:"passivePer1k"`
	BeVerbPct       float64            `json:"beVerbPct"`
	OpenerSyntaxPct map[string]float64 `json:"openerSyntaxPct,omitempty"`
}

type posCounts struct {
	hasContent     bool
	narrativeWords int
	nouns          int
	verbs          int
	beVerbs        int
	adjs           int
	advs           int
	pronouns       int
	passiveCount   int
	totalSentences int
	openerCounts   map[string]int
}

// AnalyzePOSProfile computes part-of-speech texture, passive voice density, and
// sentence opener syntax diversity on narrative prose.
func AnalyzePOSProfile(plain string, tagger *nlp.Tagger) *POSProfile {
	if strings.TrimSpace(plain) == "" {
		return nil
	}
	if tagger == nil {
		tagger = nlp.NewTagger()
	}
	seg := forensic.NewSegmenter(nil, nil)
	return analyzePOSCounts(plain, tagger, seg).toProfile()
}

func analyzePOSCounts(plain string, tagger *nlp.Tagger, seg *forensic.Segmenter) *posCounts {
	if strings.TrimSpace(plain) == "" {
		return nil
	}
	acc := &posCounts{
		hasContent:   true,
		openerCounts: make(map[string]int),
	}
	for _, para := range splitParagraphs(plain) {
		cleanPara := strings.Join(strings.Fields(para), " ")
		if cleanPara == "" {
			continue
		}
		tp := tagger.TagParagraph(cleanPara, seg)
		acc.addTokens(tp.Tokens)
		acc.passiveCount += countPassiveVoice(tp.Tokens)
		acc.addSentenceOpeners(cleanPara, tp, seg)
	}
	return acc
}

func (c *posCounts) merge(other *posCounts) {
	if other == nil || !other.hasContent {
		return
	}
	c.hasContent = true
	c.narrativeWords += other.narrativeWords
	c.nouns += other.nouns
	c.verbs += other.verbs
	c.beVerbs += other.beVerbs
	c.adjs += other.adjs
	c.advs += other.advs
	c.pronouns += other.pronouns
	c.passiveCount += other.passiveCount
	c.totalSentences += other.totalSentences
	if len(other.openerCounts) > 0 && c.openerCounts == nil {
		c.openerCounts = make(map[string]int, len(other.openerCounts))
	}
	for k, v := range other.openerCounts {
		c.openerCounts[k] += v
	}
}

func (c *posCounts) toProfile() *POSProfile {
	if c == nil || !c.hasContent {
		return nil
	}
	prof := &POSProfile{
		NarrativeWords: c.narrativeWords,
	}
	if c.narrativeWords > 0 {
		nw := float64(c.narrativeWords)
		prof.NounPct = round1(pctScaleFactor * float64(c.nouns) / nw)
		prof.VerbPct = round1(pctScaleFactor * float64(c.verbs) / nw)
		prof.AdjPct = round1(pctScaleFactor * float64(c.adjs) / nw)
		prof.AdvPct = round1(pctScaleFactor * float64(c.advs) / nw)
		prof.PronounPct = round1(pctScaleFactor * float64(c.pronouns) / nw)
		prof.PassivePer1K = round2(per1KScale * float64(c.passiveCount) / nw)
	}
	if c.verbs > 0 {
		prof.BeVerbPct = round1(pctScaleFactor * float64(c.beVerbs) / float64(c.verbs))
	}
	if denom := c.nouns + c.verbs; denom > 0 {
		prof.ModifierRatio = round3(float64(c.adjs+c.advs) / float64(denom))
	}
	if c.totalSentences > 0 && len(c.openerCounts) > 0 {
		openers := make(map[string]float64, len(c.openerCounts))
		ts := float64(c.totalSentences)
		for cat, cnt := range c.openerCounts {
			if cnt > 0 {
				openers[cat] = round1(pctScaleFactor * float64(cnt) / ts)
			}
		}
		if len(openers) > 0 {
			prof.OpenerSyntaxPct = openers
		}
	}
	return prof
}

func (c *posCounts) addTokens(tokens []nlp.Token) {
	for _, tok := range tokens {
		if nlp.IsPunctTag(tok.Tag, tok.Text) {
			continue
		}
		c.narrativeWords++
		switch {
		case strings.HasPrefix(tok.Tag, posTagPrefixNN):
			c.nouns++
		case strings.HasPrefix(tok.Tag, posTagPrefixVB):
			c.verbs++
			if nlp.IsBeVerb(tok.Lower) {
				c.beVerbs++
			}
		case strings.HasPrefix(tok.Tag, posTagPrefixJJ):
			c.adjs++
		case strings.HasPrefix(tok.Tag, posTagPrefixRB):
			c.advs++
		case isPronounTag(tok.Tag):
			c.pronouns++
		default:
		}
	}
}

func (c *posCounts) addSentenceOpeners(cleanPara string, tp nlp.TaggedParagraph, seg *forensic.Segmenter) {
	sentences := seg.SplitSentences(cleanPara)
	cursor := 0
	for _, sent := range sentences {
		rel := strings.Index(cleanPara[cursor:], sent)
		if rel < 0 {
			continue
		}
		sentStart := cursor + rel
		sentEnd := sentStart + len(sent)
		cursor = sentEnd

		cat := classifyOpenerCategory(sent, sentStart, sentEnd, tp, seg)
		if cat == "" {
			continue
		}
		c.totalSentences++
		c.openerCounts[cat]++
	}
}

func classifyOpenerCategory(
	sent string,
	sentStart, sentEnd int,
	tp nlp.TaggedParagraph,
	seg *forensic.Segmenter,
) string {
	if seg.StartsWithQuote(sent) {
		return openerDialogue
	}
	firstTok, ok := firstNarrativeTokenInSpan(tp.Tokens, sentStart, sentEnd)
	if !ok {
		if hasDialogueSpanInRange(tp.DialogueSpans, sentStart, sentEnd) {
			return openerDialogue
		}
		return ""
	}
	if hasDialogueSpanInRange(tp.DialogueSpans, sentStart, firstTok.StartByte) {
		return openerDialogue
	}
	return openerCategoryFromTag(firstTok.Tag)
}

func firstNarrativeTokenInSpan(tokens []nlp.Token, startByte, endByte int) (nlp.Token, bool) {
	for _, tok := range tokens {
		if tok.StartByte < startByte {
			continue
		}
		if tok.StartByte >= endByte {
			break
		}
		if nlp.IsPunctTag(tok.Tag, tok.Text) {
			continue
		}
		return tok, true
	}
	return nlp.Token{}, false
}

func hasDialogueSpanInRange(spans []forensic.ByteSpan, startByte, endByte int) bool {
	for _, sp := range spans {
		if sp.Start >= startByte && sp.Start < endByte {
			return true
		}
	}
	return false
}

func openerCategoryFromTag(tag string) string {
	switch {
	case strings.HasPrefix(tag, posTagPrefixNN):
		return openerNoun
	case isPronounTag(tag):
		return openerPronoun
	case tag == posTagDT:
		return openerDeterminer
	case tag == posTagVBG || tag == posTagVBN:
		return openerParticiple
	case strings.HasPrefix(tag, posTagPrefixRB):
		return openerAdverb
	case tag == posTagIN || tag == posTagTO:
		return openerPreposition
	default:
		return openerOther
	}
}

func isPronounTag(tag string) bool {
	return tag == posTagPRP || tag == posTagPRPPos || tag == posTagWP || tag == posTagWPPos
}

func countPassiveVoice(tokens []nlp.Token) int {
	count := 0
	for i := 0; i < len(tokens); i++ {
		if !nlp.IsBeVerb(tokens[i].Lower) {
			continue
		}
		j := i + 1
		skipped := 0
		for j < len(tokens) && skipped < maxPassiveAdverbSkip && strings.HasPrefix(tokens[j].Tag, posTagPrefixRB) {
			j++
			skipped++
		}
		if j < len(tokens) && tokens[j].Tag == posTagVBN && !isStativeParticiple(tokens[j].Lower) {
			count++
			i = j
		}
	}
	return count
}

func isStativeParticiple(lower string) bool {
	switch lower {
	case "tired", "exhausted", "pleased", "worried", "scared", "frightened",
		"relieved", "surprised", "confused", "bored", "annoyed", "convinced",
		"dressed", "seated", "crowded", "married", "divorced", "finished",
		"done", "gone", "used":
		return true
	default:
		return false
	}
}
