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

	"github.com/darkliquid/novel/pkg/core"
	"github.com/darkliquid/novel/pkg/linker"
	"github.com/darkliquid/novel/pkg/lint/forensic"
)

// Mode identifies a lo-fi prose degradation filter level.
type Mode string

const (
	ModeFull     Mode = "full"
	ModeBlur     Mode = "blur"
	ModeSkeleton Mode = "skeleton"
	ModeDialogue Mode = "dialogue"
)

const (
	blurDot         = "·"
	collapsedMarker = "[~]"
	cueSeparator    = " · "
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
	Text      string           // Transformed paragraph plain text
	Mentions  []linker.Mention // Bible mentions remapped to Text byte offsets
	MaskSpans []ByteSpan       // Byte ranges in Text to render muted ([~], ····, [Entity · Cue])
}

// ParseMode parses a user-supplied mode string into a canonical Mode value.
func ParseMode(raw string) (Mode, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "full", "off", "none":
		return ModeFull, nil
	case "blur":
		return ModeBlur, nil
	case "skeleton":
		return ModeSkeleton, nil
	case "dialogue", "script":
		return ModeDialogue, nil
	default:
		return "", fmt.Errorf("unknown lo-fi mode %q (expected full|blur|skeleton|dialogue)", raw)
	}
}

// CycleMode advances to the next lo-fi mode in full -> blur -> skeleton -> dialogue -> full order.
func CycleMode(cur Mode) Mode {
	switch cur {
	case ModeFull:
		return ModeBlur
	case ModeBlur:
		return ModeSkeleton
	case ModeSkeleton:
		return ModeDialogue
	case ModeDialogue:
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
	case ModeSkeleton:
		return "SKELETON"
	case ModeDialogue:
		return "DIALOGUE"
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

	anchors := buildAnchors(p.PlainText, mentions, seg)
	switch mode {
	case ModeBlur:
		return transformBlur(p.PlainText, anchors)
	case ModeSkeleton:
		return transformSkeleton(p.PlainText, anchors)
	case ModeDialogue:
		return transformDialogue(p.PlainText, anchors)
	case ModeFull:
		return Result{
			Text:     p.PlainText,
			Mentions: cloneMentions(mentions),
		}
	default:
		return Result{
			Text:     p.PlainText,
			Mentions: cloneMentions(mentions),
		}
	}
}

// TransformScene applies the requested lo-fi filter to every paragraph in a scene.
func TransformScene(
	paras []core.Paragraph,
	mentionsByPara map[int][]linker.Mention,
	seg *forensic.Segmenter,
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
		out[i] = TransformParagraph(p, lookupMentions(mentionsByPara, i, p), seg, mode)
	}
	return out
}

// Cache memoizes scene-level lo-fi transformations keyed by xxhash64.
type Cache struct {
	mu      sync.Mutex
	seg     *forensic.Segmenter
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

	res := TransformScene(paras, mentionsByPara, c.seg, mode)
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

type anchorKind uint8

const (
	anchorDialogue anchorKind = iota
	anchorMention
)

type anchor struct {
	kind          anchorKind
	start         int
	end           int
	mention       linker.Mention
	innerMentions []linker.Mention
}

func buildAnchors(text string, mentions []linker.Mention, seg *forensic.Segmenter) []anchor {
	dialogueSpans := seg.FindDialogueSpans(text)
	cleanMentions := normalizeMentions(text, mentions)

	anchors := make([]anchor, 0, len(dialogueSpans)+len(cleanMentions))
	for _, d := range dialogueSpans {
		var inner []linker.Mention
		for _, m := range cleanMentions {
			if m.StartByte >= d.Start && m.EndByte <= d.End {
				inner = append(inner, m)
			}
		}
		anchors = append(anchors, anchor{
			kind:          anchorDialogue,
			start:         d.Start,
			end:           d.End,
			innerMentions: inner,
		})
	}

	for _, m := range cleanMentions {
		if overlapsDialogue(m, dialogueSpans) {
			continue
		}
		anchors = append(anchors, anchor{
			kind:    anchorMention,
			start:   m.StartByte,
			end:     m.EndByte,
			mention: m,
		})
	}

	slices.SortFunc(anchors, func(a, b anchor) int {
		return a.start - b.start
	})
	return anchors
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

func overlapsDialogue(m linker.Mention, dialogueSpans []forensic.ByteSpan) bool {
	for _, d := range dialogueSpans {
		if m.StartByte < d.End && m.EndByte > d.Start {
			return true
		}
	}
	return false
}

func emitAnchor(buf *strings.Builder, outMentions *[]linker.Mention, text string, a anchor) {
	outStart := buf.Len()
	buf.WriteString(text[a.start:a.end])
	delta := outStart - a.start
	switch a.kind {
	case anchorMention:
		m := a.mention
		m.StartByte += delta
		m.EndByte += delta
		*outMentions = append(*outMentions, m)
	case anchorDialogue:
		for _, m := range a.innerMentions {
			m.StartByte += delta
			m.EndByte += delta
			*outMentions = append(*outMentions, m)
		}
	}
}

func transformBlur(text string, anchors []anchor) Result {
	var buf strings.Builder
	var outMentions []linker.Mention
	var maskSpans []ByteSpan

	cursor := 0
	for _, a := range anchors {
		if a.start > cursor {
			writeBlurredGap(&buf, &maskSpans, text[cursor:a.start])
		}
		emitAnchor(&buf, &outMentions, text, a)
		cursor = a.end
	}
	if cursor < len(text) {
		writeBlurredGap(&buf, &maskSpans, text[cursor:])
	}

	return Result{
		Text:      buf.String(),
		Mentions:  outMentions,
		MaskSpans: maskSpans,
	}
}

func writeBlurredGap(buf *strings.Builder, maskSpans *[]ByteSpan, gap string) {
	i := 0
	for i < len(gap) {
		r, sz := utf8.DecodeRuneInString(gap[i:])
		if !isWordCore(r) {
			buf.WriteString(gap[i : i+sz])
			i += sz
			continue
		}

		runeCount := 0
		for i < len(gap) {
			cur, curSz := utf8.DecodeRuneInString(gap[i:])
			if isWordCore(cur) {
				runeCount++
				i += curSz
				continue
			}
			if isInternalApostrophe(cur, gap[i+curSz:]) {
				runeCount++
				i += curSz
				continue
			}
			break
		}

		start := buf.Len()
		buf.WriteString(strings.Repeat(blurDot, runeCount))
		*maskSpans = append(*maskSpans, ByteSpan{Start: start, End: buf.Len()})
	}
}

func isWordCore(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r)
}

func isInternalApostrophe(r rune, rest string) bool {
	if r != '\'' && r != '’' {
		return false
	}
	if rest == "" {
		return false
	}
	next, _ := utf8.DecodeRuneInString(rest)
	return isWordCore(next)
}

func transformSkeleton(text string, anchors []anchor) Result {
	var buf strings.Builder
	var outMentions []linker.Mention
	var maskSpans []ByteSpan

	emitCollapsed := func() {
		if buf.Len() > 0 {
			buf.WriteByte(' ')
		}
		start := buf.Len()
		buf.WriteString(collapsedMarker)
		maskSpans = append(maskSpans, ByteSpan{Start: start, End: buf.Len()})
	}

	processGap := func(gap string) {
		hasWord := false
		for _, r := range gap {
			if isWordCore(r) {
				hasWord = true
				continue
			}
			if isSentenceTerminal(r) {
				if hasWord {
					emitCollapsed()
					hasWord = false
				}
				buf.WriteRune(r)
			}
		}
		if hasWord {
			emitCollapsed()
		}
	}

	cursor := 0
	for _, a := range anchors {
		if a.start > cursor {
			processGap(text[cursor:a.start])
		}
		if buf.Len() > 0 {
			buf.WriteByte(' ')
		}
		emitAnchor(&buf, &outMentions, text, a)
		cursor = a.end
	}
	if cursor < len(text) {
		processGap(text[cursor:])
	}
	if buf.Len() == 0 {
		emitCollapsed()
	}

	return Result{
		Text:      buf.String(),
		Mentions:  outMentions,
		MaskSpans: maskSpans,
	}
}

func isSentenceTerminal(r rune) bool {
	return r == '.' || r == '!' || r == '?' || r == '…'
}

func transformDialogue(text string, anchors []anchor) Result {
	var buf strings.Builder
	var outMentions []linker.Mention
	var maskSpans []ByteSpan

	cueLabels := collectNarrativeEntityLabels(anchors)
	dialogueAnchors := collectDialogueAnchors(anchors)

	if len(cueLabels) > 0 {
		start := buf.Len()
		buf.WriteByte('[')
		buf.WriteString(strings.Join(cueLabels, cueSeparator))
		buf.WriteByte(']')
		maskSpans = append(maskSpans, ByteSpan{Start: start, End: buf.Len()})
	}

	if len(dialogueAnchors) > 0 {
		for _, a := range dialogueAnchors {
			if buf.Len() > 0 {
				buf.WriteByte(' ')
			}
			emitAnchor(&buf, &outMentions, text, a)
		}
		return Result{
			Text:      buf.String(),
			Mentions:  outMentions,
			MaskSpans: maskSpans,
		}
	}

	if buf.Len() == 0 {
		start := buf.Len()
		buf.WriteString(collapsedMarker)
		maskSpans = append(maskSpans, ByteSpan{Start: start, End: buf.Len()})
	}

	return Result{
		Text:      buf.String(),
		Mentions:  outMentions,
		MaskSpans: maskSpans,
	}
}

func collectNarrativeEntityLabels(anchors []anchor) []string {
	seen := make(map[string]bool)
	var labels []string
	for _, a := range anchors {
		if a.kind != anchorMention {
			continue
		}
		m := a.mention
		label := strings.TrimSpace(m.Surface)
		if label == "" {
			label = strings.TrimSpace(m.Title)
		}
		if label == "" {
			continue
		}
		key := strings.TrimSpace(m.EntityID)
		if key == "" {
			key = strings.ToLower(label)
		}
		if seen[key] {
			continue
		}
		seen[key] = true
		labels = append(labels, label)
	}
	return labels
}

func collectDialogueAnchors(anchors []anchor) []anchor {
	var out []anchor
	for _, a := range anchors {
		if a.kind == anchorDialogue {
			out = append(out, a)
		}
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
