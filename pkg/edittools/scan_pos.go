package edittools

import (
	"fmt"
	"slices"
	"strings"

	"github.com/darkliquid/novel/pkg/core"
	"github.com/darkliquid/novel/pkg/lint/forensic"
	"github.com/darkliquid/novel/pkg/nlp"
)

const (
	posPresetPassive     = "passive"
	posPresetVBGOpener   = "vbg-opener"
	posPresetAdverbTag   = "adverb-tag"
	posPresetProgressive = "progressive"

	posTagPrefixRB = "RB"
	posTagVBN      = "VBN"
	posTagVBG      = "VBG"

	maxPassiveAdverbs     = 2
	maxProgressiveAdverbs = 2
	adverbTagWindowSize   = 2
)

type posScanConfig struct {
	posPrefix string
	presets   []string
	tagger    *nlp.Tagger
	seg       *forensic.Segmenter
}

func preparePOSScanConfig(posTag string, rawPresets []string) (posScanConfig, error) {
	presets, err := normalizePOSPresets(rawPresets)
	if err != nil {
		return posScanConfig{}, err
	}
	prefix := strings.ToUpper(strings.TrimSpace(posTag))
	cfg := posScanConfig{
		posPrefix: prefix,
		presets:   presets,
	}
	if cfg.posPrefix != "" || len(cfg.presets) > 0 {
		cfg.tagger = nlp.NewTagger()
		cfg.seg = forensic.NewSegmenter(nil, nil)
	}
	return cfg, nil
}

func normalizePOSPresets(raw []string) ([]string, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	out := make([]string, 0, len(raw))
	for _, entry := range raw {
		p := strings.ToLower(strings.TrimSpace(entry))
		if p == "" {
			continue
		}
		switch p {
		case posPresetPassive, posPresetVBGOpener, posPresetAdverbTag, posPresetProgressive:
			if !slices.Contains(out, p) {
				out = append(out, p)
			}
		default:
			return nil, fmt.Errorf(
				"edittools: unknown POS preset %q (valid: passive|vbg-opener|adverb-tag|progressive)",
				entry,
			)
		}
	}
	return out, nil
}

func spanMatchesPOSPrefix(tokens []nlp.Token, start, end int, prefix string) bool {
	for _, tok := range tokens {
		if tok.StartByte >= end {
			return false
		}
		if tok.EndByte > start && strings.HasPrefix(tok.Tag, prefix) {
			return true
		}
	}
	return false
}

func scanParagraphPOSPresets(
	p core.Paragraph,
	ch core.Chapter,
	sc core.Scene,
	pIdx int,
	cfg posScanConfig,
	ctxRunes, maxMatches int,
	rep *ScanReport,
) {
	if len(cfg.presets) == 0 || strings.TrimSpace(p.PlainText) == "" {
		return
	}
	tp := cfg.tagger.TagParagraph(p.PlainText, cfg.seg)
	if len(tp.Tokens) == 0 {
		return
	}
	loc := fmt.Sprintf("ch%d %s ¶%d", ch.Number, sc.ID, pIdx)
	record := func(preset string, start, end int) {
		if start < 0 || start >= end || end > len(p.PlainText) {
			return
		}
		recordScanMatch(rep, maxMatches, ScanMatch{
			Scope:      ScopeChapters,
			Location:   loc,
			ChapterNum: ch.Number,
			SceneID:    sc.ID,
			ParaIdx:    pIdx,
			Rule:       "pos:" + preset,
			Match:      p.PlainText[start:end],
			Excerpt:    BuildExcerpt(p.PlainText, start, end, ctxRunes),
		})
	}

	for _, preset := range cfg.presets {
		switch preset {
		case posPresetPassive:
			scanPassivePreset(tp, record)
		case posPresetProgressive:
			scanProgressivePreset(tp, record)
		case posPresetVBGOpener:
			scanVBGOpenerPreset(tp, record)
		case posPresetAdverbTag:
			scanAdverbTagPreset(tp, record)
		}
	}
}

func scanPassivePreset(tp nlp.TaggedParagraph, record func(preset string, start, end int)) {
	tokens := tp.Tokens
	for i := range tokens {
		if !nlp.IsBeVerb(tokens[i].Lower) {
			continue
		}
		j := skipAdverbs(tokens, tp.DialogueSpans, i+1, maxPassiveAdverbs)
		if j >= len(tokens) {
			continue
		}
		if hasDialogueBetween(tp.DialogueSpans, tokens[i].EndByte, tokens[j].StartByte) {
			continue
		}
		if tokens[j].Tag == posTagVBN && !isStativeParticiple(tokens[j].Lower) {
			record(posPresetPassive, tokens[i].StartByte, tokens[j].EndByte)
		}
	}
}

func scanProgressivePreset(tp nlp.TaggedParagraph, record func(preset string, start, end int)) {
	tokens := tp.Tokens
	for i := range tokens {
		if tokens[i].Lower != "was" && tokens[i].Lower != "were" {
			continue
		}
		j := skipAdverbs(tokens, tp.DialogueSpans, i+1, maxProgressiveAdverbs)
		if j >= len(tokens) {
			continue
		}
		if hasDialogueBetween(tp.DialogueSpans, tokens[i].EndByte, tokens[j].StartByte) {
			continue
		}
		if tokens[j].Tag == posTagVBG {
			record(posPresetProgressive, tokens[i].StartByte, tokens[j].EndByte)
		}
	}
}

func scanVBGOpenerPreset(tp nlp.TaggedParagraph, record func(preset string, start, end int)) {
	atSentenceStart := true
	prevEnd := 0
	for _, tok := range tp.Tokens {
		if dlg, ok := lastDialogueBetween(tp.DialogueSpans, prevEnd, tok.StartByte); ok {
			atSentenceStart = dialogueEndsSentence(tp.Text, dlg)
		}
		if nlp.IsPunctTag(tok.Tag, tok.Text) {
			if isSentenceTerminalToken(tok) {
				atSentenceStart = true
			}
			prevEnd = tok.EndByte
			continue
		}
		if atSentenceStart {
			if tok.Tag == posTagVBG {
				record(posPresetVBGOpener, tok.StartByte, tok.EndByte)
			}
			atSentenceStart = false
		}
		prevEnd = tok.EndByte
	}
}

func scanAdverbTagPreset(tp nlp.TaggedParagraph, record func(preset string, start, end int)) {
	if len(tp.DialogueSpans) == 0 {
		return
	}
	tokens := tp.Tokens
	for i, tok := range tokens {
		if !nlp.IsSpeechVerb(tok.Lower) {
			continue
		}
		prevIdx := findNearbyAdverb(tokens, tp.DialogueSpans, i, -1)
		nextIdx := findNearbyAdverb(tokens, tp.DialogueSpans, i, 1)
		switch {
		case prevIdx >= 0 && nextIdx >= 0:
			record(posPresetAdverbTag, tokens[prevIdx].StartByte, tokens[nextIdx].EndByte)
		case prevIdx >= 0:
			record(posPresetAdverbTag, tokens[prevIdx].StartByte, tok.EndByte)
		case nextIdx >= 0:
			record(posPresetAdverbTag, tok.StartByte, tokens[nextIdx].EndByte)
		}
	}
}

func findNearbyAdverb(tokens []nlp.Token, dialogues []forensic.ByteSpan, center, step int) int {
	nonPunctSeen := 0
	prevIdx := center
	for j := center + step; j >= 0 && j < len(tokens); j += step {
		if step < 0 {
			if hasDialogueBetween(dialogues, tokens[j].EndByte, tokens[prevIdx].StartByte) {
				return -1
			}
		} else {
			if hasDialogueBetween(dialogues, tokens[prevIdx].EndByte, tokens[j].StartByte) {
				return -1
			}
		}
		prevIdx = j
		if nlp.IsPunctTag(tokens[j].Tag, tokens[j].Text) {
			if isSentenceTerminalToken(tokens[j]) {
				return -1
			}
			continue
		}
		nonPunctSeen++
		if strings.HasPrefix(tokens[j].Tag, posTagPrefixRB) && !nlp.IsEssentialAdverb(tokens[j].Lower) {
			return j
		}
		if nonPunctSeen >= adverbTagWindowSize {
			return -1
		}
	}
	return -1
}

func skipAdverbs(tokens []nlp.Token, dialogues []forensic.ByteSpan, start, maxCount int) int {
	j := start
	adverbs := 0
	for j < len(tokens) && adverbs < maxCount {
		if j > start && hasDialogueBetween(dialogues, tokens[j-1].EndByte, tokens[j].StartByte) {
			break
		}
		if !strings.HasPrefix(tokens[j].Tag, posTagPrefixRB) {
			break
		}
		adverbs++
		j++
	}
	return j
}

func hasDialogueBetween(spans []forensic.ByteSpan, startByte, endByte int) bool {
	for _, sp := range spans {
		if sp.Start >= startByte && sp.End <= endByte {
			return true
		}
	}
	return false
}

func lastDialogueBetween(spans []forensic.ByteSpan, startByte, endByte int) (forensic.ByteSpan, bool) {
	var last forensic.ByteSpan
	found := false
	for _, sp := range spans {
		if sp.Start >= startByte && sp.End <= endByte {
			last = sp
			found = true
		}
	}
	return last, found
}

func dialogueEndsSentence(text string, sp forensic.ByteSpan) bool {
	if sp.Start < 0 || sp.End > len(text) || sp.Start >= sp.End {
		return false
	}
	trimmed := strings.TrimRight(text[sp.Start:sp.End], "\"”'’»")
	return strings.HasSuffix(trimmed, ".") ||
		strings.HasSuffix(trimmed, "!") ||
		strings.HasSuffix(trimmed, "?") ||
		strings.HasSuffix(trimmed, "…")
}

func isSentenceTerminalToken(tok nlp.Token) bool {
	if tok.Tag == "." {
		return true
	}
	return strings.ContainsAny(tok.Text, ".!?…")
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
