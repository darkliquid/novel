package lofi

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
	"unicode"

	"github.com/cespare/xxhash/v2"

	"github.com/darkliquid/novel/pkg/beats"
	"github.com/darkliquid/novel/pkg/core"
	"github.com/darkliquid/novel/pkg/linker"
	"github.com/darkliquid/novel/pkg/lint/forensic"
	"github.com/darkliquid/novel/pkg/nlp"
)

// Mode identifies a lo-fi prose degradation filter level.
type Mode string

const (
	ModeFull   Mode = "full"
	ModeBlur   Mode = "blur"
	ModeMasked Mode = "masked"
	ModeBeats  Mode = "beats"
)

const (
	blurDot         = "·"
	collapsedMarker = "[~]"
	maxCacheEntries = 64
)

// ByteSpan represents a half-open [Start, End) byte interval inside Result.Text.
type ByteSpan struct {
	Start int
	End   int
}

// Result holds the transformed paragraph text along with remapped Bible mentions
// and muted mask byte spans.
type Result struct {
	Text      string           // Transformed paragraph plain text.
	Mentions  []linker.Mention // Bible mentions remapped to Text byte offsets.
	MaskSpans []ByteSpan       // Byte ranges in Text to render muted ([~] or ····).
}

// ParseMode parses a user-supplied mode string into a canonical Mode value.
func ParseMode(raw string) (Mode, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "full", "off", "none":
		return ModeFull, nil
	case "blur":
		return ModeBlur, nil
	case "masked", "compact":
		return ModeMasked, nil
	case "beats", "beat", "svo":
		return ModeBeats, nil
	default:
		return "", fmt.Errorf("unknown lo-fi mode %q (expected full|blur|masked|beats)", raw)
	}
}

// CycleMode advances to the next lo-fi mode in full -> blur -> masked -> beats -> full order.
func CycleMode(cur Mode) Mode {
	switch cur {
	case ModeFull:
		return ModeBlur
	case ModeBlur:
		return ModeMasked
	case ModeMasked:
		return ModeBeats
	case ModeBeats:
		return ModeFull
	default:
		return ModeBlur
	}
}

// Label returns the short uppercase badge label for the mode, or "" for ModeFull.
func (m Mode) Label() string {
	switch m {
	case ModeBlur:
		return "BLUR"
	case ModeMasked:
		return "MASKED"
	case ModeBeats:
		return "BEATS"
	case ModeFull:
		return ""
	default:
		return ""
	}
}

// Active reports whether the mode applies a non-identity transformation.
func (m Mode) Active() bool {
	return m != "" && m != ModeFull
}

// TransformParagraph applies the requested lo-fi filter to a single paragraph.
func TransformParagraph(
	p core.Paragraph,
	mentions []linker.Mention,
	seg *forensic.Segmenter,
	mode Mode,
) Result {
	return transformParagraphWithTagger(p, mentions, seg, nil, nil, mode)
}

// TransformParagraphWithSummarizer applies the requested lo-fi filter using summarizer for ModeBeats.
func TransformParagraphWithSummarizer(
	p core.Paragraph,
	mentions []linker.Mention,
	seg *forensic.Segmenter,
	summarizer beats.Summarizer,
	mode Mode,
) Result {
	return transformParagraphWithTagger(p, mentions, seg, nil, summarizer, mode)
}

// TransformScene applies the requested lo-fi filter to every paragraph in a scene.
func TransformScene(
	paras []core.Paragraph,
	mentionsByPara map[int][]linker.Mention,
	seg *forensic.Segmenter,
	mode Mode,
) []Result {
	return TransformSceneWithSummarizer(paras, mentionsByPara, seg, nil, mode)
}

// TransformSceneWithSummarizer applies the requested lo-fi filter to every paragraph in a scene,
// delegating ModeBeats to summarizer when non-nil.
func TransformSceneWithSummarizer(
	paras []core.Paragraph,
	mentionsByPara map[int][]linker.Mention,
	seg *forensic.Segmenter,
	summarizer beats.Summarizer,
	mode Mode,
) []Result {
	var tagger *nlp.Tagger
	if mode.Active() && len(paras) > 0 {
		tagger = nlp.NewTagger()
	}
	return transformSceneWithTagger(paras, mentionsByPara, seg, tagger, summarizer, mode)
}

// Cache memoizes scene-level lo-fi transformations keyed by xxhash64.
type Cache struct {
	mu            sync.Mutex
	seg           *forensic.Segmenter
	tagger        *nlp.Tagger
	summarizer    beats.Summarizer
	summarizerKey string
	entries       map[uint64][]Result
}

// NewCache creates a bounded scene transformation cache.
func NewCache() *Cache {
	return NewCacheWithSummarizer(nil)
}

// NewCacheWithSummarizer creates a bounded scene transformation cache wired to summarizer for ModeBeats.
func NewCacheWithSummarizer(summarizer beats.Summarizer) *Cache {
	return &Cache{
		seg:           forensic.NewSegmenter(nil, nil),
		tagger:        nlp.NewTagger(),
		summarizer:    summarizer,
		summarizerKey: summarizerCacheKey(summarizer),
		entries:       make(map[uint64][]Result, maxCacheEntries),
	}
}

// SetSummarizer replaces the beat summarizer used for ModeBeats and clears cached entries.
func (c *Cache) SetSummarizer(summarizer beats.Summarizer) {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.summarizer = summarizer
	c.summarizerKey = summarizerCacheKey(summarizer)
	clear(c.entries)
}

// TransformScene transforms a scene using cached results when inputs match.
func (c *Cache) TransformScene(
	paras []core.Paragraph,
	mentionsByPara map[int][]linker.Mention,
	mode Mode,
) []Result {
	if c == nil {
		return TransformScene(paras, mentionsByPara, nil, mode)
	}
	if len(paras) == 0 {
		return nil
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	key := hashSceneInputs(paras, mentionsByPara, mode, c.summarizerKey)
	if c.entries == nil {
		c.entries = make(map[uint64][]Result, maxCacheEntries)
	}
	if c.seg == nil {
		c.seg = forensic.NewSegmenter(nil, nil)
	}
	if c.tagger == nil {
		c.tagger = nlp.NewTagger()
	}
	if cached, ok := c.entries[key]; ok {
		return cloneResults(cached)
	}

	res := transformSceneWithTagger(paras, mentionsByPara, c.seg, c.tagger, c.summarizer, mode)
	if len(c.entries) >= maxCacheEntries {
		clear(c.entries)
	}
	c.entries[key] = res
	return cloneResults(res)
}

// Clear removes all cached scene transformations.
func (c *Cache) Clear() {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	clear(c.entries)
}

// Len returns the number of cached scene entries.
func (c *Cache) Len() int {
	if c == nil {
		return 0
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.entries)
}

func transformSceneWithTagger(
	paras []core.Paragraph,
	mentionsByPara map[int][]linker.Mention,
	seg *forensic.Segmenter,
	tagger *nlp.Tagger,
	summarizer beats.Summarizer,
	mode Mode,
) []Result {
	if len(paras) == 0 {
		return nil
	}
	if seg == nil {
		seg = forensic.NewSegmenter(nil, nil)
	}
	out := make([]Result, len(paras))
	for i, p := range paras {
		out[i] = transformParagraphWithTagger(p, lookupMentions(mentionsByPara, i, p), seg, tagger, summarizer, mode)
	}
	return out
}

func transformParagraphWithTagger(
	p core.Paragraph,
	mentions []linker.Mention,
	seg *forensic.Segmenter,
	tagger *nlp.Tagger,
	summarizer beats.Summarizer,
	mode Mode,
) Result {
	if strings.TrimSpace(p.PlainText) == "" {
		return Result{}
	}
	if !mode.Active() {
		return Result{
			Text:     p.PlainText,
			Mentions: cloneMentions(mentions),
		}
	}
	if seg == nil {
		seg = forensic.NewSegmenter(nil, nil)
	}

	text := p.PlainText
	cleanMentions := normalizeMentions(text, mentions)
	tagged := tagger.TagParagraph(text, seg)

	var reps []replacement
	switch mode {
	case ModeBlur:
		dropped := classifyTokens(tagged, cleanMentions)
		reps = buildBlurReplacements(text, tagged.Tokens, dropped)
	case ModeMasked:
		dropped := classifyTokens(tagged, cleanMentions)
		reps = buildMaskedReplacements(text, tagged.Tokens, dropped, cleanMentions)
	case ModeBeats:
		return transformBeats(tagged, cleanMentions, summarizer)
	case ModeFull:
		return Result{
			Text:     text,
			Mentions: cloneMentions(mentions),
		}
	default:
		return Result{
			Text:     text,
			Mentions: cloneMentions(mentions),
		}
	}

	return applyReplacements(text, cleanMentions, reps)
}

type replacement struct {
	start int
	end   int
	text  string
}

func classifyTokens(tagged nlp.TaggedParagraph, mentions []linker.Mention) []bool {
	dropped := make([]bool, len(tagged.Tokens))
	for i, tok := range tagged.Tokens {
		if hasMentionOverlap(mentions, tok.StartByte, tok.EndByte) {
			continue
		}
		if nlp.IsPunctTag(tok.Tag, tok.Text) {
			continue
		}
		if strings.HasPrefix(tok.Tag, "JJ") {
			if !isPredicateAdjective(tagged, i) {
				dropped[i] = true
			}
			continue
		}
		if strings.HasPrefix(tok.Tag, "RB") && !nlp.IsEssentialAdverb(tok.Lower) {
			dropped[i] = true
		}
	}
	return dropped
}

func isPredicateAdjective(tagged nlp.TaggedParagraph, idx int) bool {
	if !nlp.IsPredicateAdjective(tagged.Tokens, idx) {
		return false
	}
	if len(tagged.DialogueSpans) == 0 {
		return true
	}
	verbIdx := idx - 1
	for verbIdx >= 0 && (strings.HasPrefix(tagged.Tokens[verbIdx].Tag, "RB") ||
		nlp.IsEssentialAdverb(tagged.Tokens[verbIdx].Lower)) {
		verbIdx--
	}
	if verbIdx < 0 {
		return false
	}
	verbEnd := tagged.Tokens[verbIdx].EndByte
	adjStart := tagged.Tokens[idx].StartByte
	for _, sp := range tagged.DialogueSpans {
		if sp.Start >= verbEnd && sp.End <= adjStart {
			return false
		}
	}
	return true
}

func hasMentionOverlap(mentions []linker.Mention, start, end int) bool {
	for _, m := range mentions {
		if m.StartByte >= end {
			return false
		}
		if m.EndByte > start {
			return true
		}
	}
	return false
}

func buildBlurReplacements(text string, tokens []nlp.Token, dropped []bool) []replacement {
	var reps []replacement
	for i, tok := range tokens {
		if !dropped[i] {
			continue
		}
		reps = append(reps, replacement{
			start: tok.StartByte,
			end:   tok.EndByte,
			text:  blurWord(text[tok.StartByte:tok.EndByte]),
		})
	}
	return reps
}

func buildMaskedReplacements(
	text string,
	tokens []nlp.Token,
	dropped []bool,
	mentions []linker.Mention,
) []replacement {
	var reps []replacement
	for i, tok := range tokens {
		if !dropped[i] {
			continue
		}
		if len(reps) > 0 {
			prev := &reps[len(reps)-1]
			if canMergeMaskedGap(text, prev.end, tok.StartByte, mentions) {
				prev.end = tok.EndByte
				continue
			}
		}
		reps = append(reps, replacement{
			start: tok.StartByte,
			end:   tok.EndByte,
			text:  collapsedMarker,
		})
	}
	return reps
}

func canMergeMaskedGap(text string, gapStart, gapEnd int, mentions []linker.Mention) bool {
	if gapStart > gapEnd {
		return false
	}
	if hasMentionOverlap(mentions, gapStart, gapEnd) {
		return false
	}
	for _, r := range text[gapStart:gapEnd] {
		if r != ' ' && r != '\t' && r != ',' {
			return false
		}
	}
	return true
}

func blurWord(s string) string {
	var buf strings.Builder
	buf.Grow(len(s) * len(blurDot))
	for _, r := range s {
		switch {
		case unicode.IsLetter(r), unicode.IsDigit(r), unicode.IsMark(r):
			buf.WriteString(blurDot)
		default:
			buf.WriteRune(r)
		}
	}
	return buf.String()
}

func applyReplacements(text string, mentions []linker.Mention, reps []replacement) Result {
	if len(reps) == 0 {
		return Result{
			Text:     text,
			Mentions: cloneMentions(mentions),
		}
	}

	var buf strings.Builder
	buf.Grow(len(text))
	outMentions := make([]linker.Mention, 0, len(mentions))
	maskSpans := make([]ByteSpan, 0, len(reps))

	cursor := 0
	delta := 0
	mIdx := 0

	for _, rep := range reps {
		if rep.start > cursor {
			buf.WriteString(text[cursor:rep.start])
		}
		for mIdx < len(mentions) && mentions[mIdx].EndByte <= rep.start {
			m := mentions[mIdx]
			m.StartByte += delta
			m.EndByte += delta
			m.Candidates = slices.Clone(m.Candidates)
			outMentions = append(outMentions, m)
			mIdx++
		}
		maskStart := buf.Len()
		buf.WriteString(rep.text)
		maskSpans = append(maskSpans, ByteSpan{Start: maskStart, End: buf.Len()})
		delta += len(rep.text) - (rep.end - rep.start)
		cursor = rep.end
	}

	if cursor < len(text) {
		buf.WriteString(text[cursor:])
	}
	for mIdx < len(mentions) {
		m := mentions[mIdx]
		m.StartByte += delta
		m.EndByte += delta
		m.Candidates = slices.Clone(m.Candidates)
		outMentions = append(outMentions, m)
		mIdx++
	}

	return Result{
		Text:      buf.String(),
		Mentions:  outMentions,
		MaskSpans: maskSpans,
	}
}

func cloneResults(in []Result) []Result {
	if in == nil {
		return nil
	}
	out := make([]Result, len(in))
	for i, r := range in {
		out[i] = Result{
			Text:      r.Text,
			Mentions:  cloneMentions(r.Mentions),
			MaskSpans: slices.Clone(r.MaskSpans),
		}
	}
	return out
}

func cloneMentions(in []linker.Mention) []linker.Mention {
	if in == nil {
		return nil
	}
	out := make([]linker.Mention, len(in))
	for i, m := range in {
		m.Candidates = slices.Clone(m.Candidates)
		out[i] = m
	}
	return out
}

func normalizeMentions(text string, mentions []linker.Mention) []linker.Mention {
	if len(mentions) == 0 {
		return nil
	}
	n := len(text)
	clamped := make([]linker.Mention, 0, len(mentions))
	for _, m := range mentions {
		start := max(0, m.StartByte)
		end := min(n, m.EndByte)
		if start >= end || !nlp.IsRuneBoundary(text, start) || !nlp.IsRuneBoundary(text, end) {
			continue
		}
		m.StartByte = start
		m.EndByte = end
		clamped = append(clamped, m)
	}
	slices.SortFunc(clamped, func(a, b linker.Mention) int {
		if a.StartByte != b.StartByte {
			return a.StartByte - b.StartByte
		}
		return (b.EndByte - b.StartByte) - (a.EndByte - a.StartByte)
	})

	out := make([]linker.Mention, 0, len(clamped))
	lastEnd := 0
	for _, m := range clamped {
		if m.StartByte < lastEnd {
			continue
		}
		out = append(out, m)
		lastEnd = m.EndByte
	}
	return out
}

func lookupMentions(mentionsByPara map[int][]linker.Mention, idx int, para core.Paragraph) []linker.Mention {
	if len(mentionsByPara) == 0 {
		return nil
	}
	if ms, ok := mentionsByPara[idx]; ok {
		return ms
	}
	if para.Index > 0 && para.Index != idx {
		return mentionsByPara[para.Index]
	}
	return nil
}

func summarizerCacheKey(s beats.Summarizer) string {
	if s == nil {
		return ""
	}
	type signatureProvider interface {
		ConfigSignature() string
	}
	if sp, ok := s.(signatureProvider); ok {
		return sp.ConfigSignature()
	}
	return fmt.Sprintf("%T:%p", s, s)
}

func hashSceneInputs(
	paras []core.Paragraph,
	mentionsByPara map[int][]linker.Mention,
	mode Mode,
	summarizerKey string,
) uint64 {
	h := xxhash.New()
	writeHashField(h, string(mode), 0)
	if mode == ModeBeats {
		writeHashField(h, summarizerKey, '\x1b')
	}
	for i, p := range paras {
		writeHashField(h, p.PlainText, '\x1e')
		for _, m := range lookupMentions(mentionsByPara, i, p) {
			writeHashMention(h, m)
		}
		_, _ = h.Write([]byte{'\x1d'})
	}
	return h.Sum64()
}

func writeHashMention(h *xxhash.Digest, m linker.Mention) {
	writeHashField(h, m.EntityID, '\x1f')
	writeHashField(h, string(m.NoteType), '\x1f')
	writeHashField(h, string(m.MatchKind), '\x1f')
	writeHashField(h, strconv.Itoa(m.ParaIdx), '\x1f')
	writeHashField(h, strconv.Itoa(m.StartByte), '\x1f')
	writeHashField(h, strconv.Itoa(m.EndByte), '\x1f')
	writeHashField(h, strconv.FormatBool(m.Ambiguous), '\x1f')
	writeHashField(h, m.Surface, '\x1f')
	writeHashField(h, m.Title, '\x1f')
	for _, cand := range m.Candidates {
		writeHashField(h, cand, '\x1c')
	}
	_, _ = h.Write([]byte{'\x1e'})
}

func writeHashField(h *xxhash.Digest, s string, sep byte) {
	_, _ = h.WriteString(s)
	_, _ = h.Write([]byte{sep})
}
