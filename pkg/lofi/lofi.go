package lofi

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	"github.com/cespare/xxhash/v2"
	"github.com/jdkato/prose/v2"

	"github.com/darkliquid/novel/pkg/core"
	"github.com/darkliquid/novel/pkg/linker"
	"github.com/darkliquid/novel/pkg/lint/forensic"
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
	quotePrefix     = "Quote"
	entityRsquo     = "&rsquo;"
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
	return transformParagraphWithModel(p, mentions, seg, nil, mode)
}

// TransformScene applies the requested lo-fi filter to every paragraph in a scene.
func TransformScene(
	paras []core.Paragraph,
	mentionsByPara map[int][]linker.Mention,
	seg *forensic.Segmenter,
	mode Mode,
) []Result {
	var model *prose.Model
	if mode.Active() && len(paras) > 0 {
		model = loadTaggerModel()
	}
	return transformSceneWithModel(paras, mentionsByPara, seg, model, mode)
}

// Cache memoizes scene-level lo-fi transformations keyed by xxhash64.
type Cache struct {
	mu      sync.Mutex
	seg     *forensic.Segmenter
	model   *prose.Model
	entries map[uint64][]Result
}

// NewCache creates a bounded scene transformation cache.
func NewCache() *Cache {
	return &Cache{
		seg:     forensic.NewSegmenter(nil, nil),
		entries: make(map[uint64][]Result, maxCacheEntries),
	}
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
	key := hashSceneInputs(paras, mentionsByPara, mode)

	c.mu.Lock()
	defer c.mu.Unlock()
	if c.entries == nil {
		c.entries = make(map[uint64][]Result, maxCacheEntries)
	}
	if c.seg == nil {
		c.seg = forensic.NewSegmenter(nil, nil)
	}
	if cached, ok := c.entries[key]; ok {
		return cloneResults(cached)
	}
	if mode.Active() && c.model == nil {
		c.model = loadTaggerModel()
	}

	res := transformSceneWithModel(paras, mentionsByPara, c.seg, c.model, mode)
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

func transformSceneWithModel(
	paras []core.Paragraph,
	mentionsByPara map[int][]linker.Mention,
	seg *forensic.Segmenter,
	model *prose.Model,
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
		out[i] = transformParagraphWithModel(p, lookupMentions(mentionsByPara, i, p), seg, model, mode)
	}
	return out
}

func transformParagraphWithModel(
	p core.Paragraph,
	mentions []linker.Mention,
	seg *forensic.Segmenter,
	model *prose.Model,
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
	dialogueSpans := seg.FindDialogueSpans(text)
	cleanMentions := normalizeMentions(text, mentions)
	posData := buildPOSInput(text, dialogueSpans)
	tokens := tagAndMapTokens(text, posData, model)

	var reps []replacement
	switch mode {
	case ModeBlur:
		classifyTokens(text, tokens, cleanMentions)
		reps = buildBlurReplacements(text, tokens)
	case ModeMasked:
		classifyTokens(text, tokens, cleanMentions)
		reps = buildMaskedReplacements(text, tokens, cleanMentions)
	case ModeBeats:
		return transformBeats(text, tokens, cleanMentions)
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

func loadTaggerModel() *prose.Model {
	doc, err := prose.NewDocument("", prose.WithExtraction(false), prose.WithSegmentation(false))
	if err != nil || doc == nil {
		return nil
	}
	return doc.Model
}

type placeholderSpan struct {
	posStart  int
	posEnd    int
	origStart int
	origEnd   int
}

type posInputData struct {
	text         string
	posToOrig    []int
	placeholders []placeholderSpan
}

type mappedToken struct {
	start      int
	end        int
	tag        string
	lower      string
	isDialogue bool
	dropped    bool
}

type replacement struct {
	start int
	end   int
	text  string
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
			posStart:  phStart,
			posEnd:    phEnd,
			origStart: sp.Start,
			origEnd:   sp.End,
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

func tagAndMapTokens(orig string, posData posInputData, model *prose.Model) []mappedToken {
	if strings.TrimSpace(posData.text) == "" {
		return nil
	}
	opts := []prose.DocOpt{
		prose.WithExtraction(false),
		prose.WithSegmentation(false),
	}
	if model != nil {
		opts = append(opts, prose.UsingModel(model))
	}
	doc, err := prose.NewDocument(posData.text, opts...)
	if err != nil || doc == nil {
		return nil
	}

	rawTokens := doc.Tokens()
	mapped := make([]mappedToken, 0, len(rawTokens))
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
				mapped = append(mapped, mappedToken{
					start:      ph.origStart,
					end:        ph.origEnd,
					tag:        tok.Tag,
					isDialogue: true,
				})
				continue
			}
		}

		origStart := posData.posToOrig[matchStart]
		origEnd := posData.posToOrig[matchEnd]
		if origStart >= origEnd || !isRuneBoundary(orig, origStart) || !isRuneBoundary(orig, origEnd) {
			continue
		}
		mapped = append(mapped, mappedToken{
			start: origStart,
			end:   origEnd,
			tag:   tok.Tag,
			lower: strings.ToLower(tok.Text),
		})
	}
	return mapped
}

func classifyTokens(text string, tokens []mappedToken, mentions []linker.Mention) {
	for i := range tokens {
		tok := &tokens[i]
		if tok.isDialogue {
			continue
		}
		if hasMentionOverlap(mentions, tok.start, tok.end) {
			continue
		}
		if isPunctOrSpace(text[tok.start:tok.end]) {
			continue
		}
		if strings.HasPrefix(tok.tag, "JJ") {
			if !isPredicateAdjective(tokens, i) {
				tok.dropped = true
			}
			continue
		}
		if strings.HasPrefix(tok.tag, "RB") && !isKeepAdverb(tok.lower) {
			tok.dropped = true
		}
	}
}

func isPredicateAdjective(tokens []mappedToken, idx int) bool {
	for j := idx - 1; j >= 0; j-- {
		prev := tokens[j]
		if prev.isDialogue {
			return false
		}
		if prev.dropped && strings.HasPrefix(prev.tag, "RB") {
			continue
		}
		if !prev.dropped && isKeepAdverb(prev.lower) {
			continue
		}
		return isLinkingVerb(prev.lower)
	}
	return false
}

func isLinkingVerb(lower string) bool {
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

func isKeepAdverb(lower string) bool {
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

func isPunctOrSpace(s string) bool {
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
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

func buildBlurReplacements(text string, tokens []mappedToken) []replacement {
	var reps []replacement
	for _, tok := range tokens {
		if !tok.dropped {
			continue
		}
		reps = append(reps, replacement{
			start: tok.start,
			end:   tok.end,
			text:  blurWord(text[tok.start:tok.end]),
		})
	}
	return reps
}

func buildMaskedReplacements(text string, tokens []mappedToken, mentions []linker.Mention) []replacement {
	var reps []replacement
	for _, tok := range tokens {
		if !tok.dropped {
			continue
		}
		if len(reps) > 0 {
			prev := &reps[len(reps)-1]
			if canMergeMaskedGap(text, prev.end, tok.start, mentions) {
				prev.end = tok.end
				continue
			}
		}
		reps = append(reps, replacement{
			start: tok.start,
			end:   tok.end,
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
		if start >= end || !isRuneBoundary(text, start) || !isRuneBoundary(text, end) {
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

func isRuneBoundary(s string, pos int) bool {
	return pos == 0 || pos == len(s) || utf8.RuneStart(s[pos])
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

func hashSceneInputs(paras []core.Paragraph, mentionsByPara map[int][]linker.Mention, mode Mode) uint64 {
	h := xxhash.New()
	writeHashField(h, string(mode), 0)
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
