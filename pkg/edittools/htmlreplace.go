package edittools

import (
	"bytes"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	xhtml "golang.org/x/net/html"

	"github.com/darkliquid/novel/pkg/storage"
)

// MatchConfig defines how text matching and replacement behave for one rule.
type MatchConfig struct {
	From         string
	To           string
	WordBoundary bool
	Regex        bool
	IgnoreCase   bool
	PreserveCase bool
}

// TextMatcher compiles a MatchConfig for repeated plain-text and HTML-safe matching.
type TextMatcher struct {
	cfg MatchConfig
	re  *regexp.Regexp
}

// MatchOccurrence records one concrete text match and its replacement excerpt.
type MatchOccurrence struct {
	Start       int
	End         int
	Matched     string
	Replacement string
	Before      string
	After       string
}

type textSpan struct {
	start       int
	end         int
	matched     string
	replacement string
}

type htmlTextNodeSpan struct {
	node  *xhtml.Node
	start int
	end   int
}

// NewTextMatcher compiles cfg into a reusable TextMatcher.
func NewTextMatcher(cfg MatchConfig) (TextMatcher, error) {
	if cfg.From == "" {
		return TextMatcher{}, errors.New("edittools: empty search pattern")
	}
	if cfg.Regex {
		pat := cfg.From
		if cfg.IgnoreCase && !strings.HasPrefix(pat, "(?i)") {
			pat = "(?i)" + pat
		}
		re, err := regexp.Compile(pat)
		if err != nil {
			return TextMatcher{}, fmt.Errorf("edittools: compile regex %q: %w", cfg.From, err)
		}
		return TextMatcher{cfg: cfg, re: re}, nil
	}
	pat := regexp.QuoteMeta(cfg.From)
	if cfg.IgnoreCase {
		pat = "(?i)" + pat
	}
	re, err := regexp.Compile(pat)
	if err != nil {
		return TextMatcher{}, fmt.Errorf("edittools: compile literal matcher %q: %w", cfg.From, err)
	}
	return TextMatcher{cfg: cfg, re: re}, nil
}

// FindAll locates non-overlapping matches in text honoring word boundaries and maxCount.
// A maxCount <= 0 returns all matches.
func (m TextMatcher) FindAll(text string, maxCount int) []textSpan {
	if text == "" || m.re == nil {
		return nil
	}
	rawIndices := m.re.FindAllStringSubmatchIndex(text, -1)
	if len(rawIndices) == 0 {
		return nil
	}
	spans := make([]textSpan, 0, len(rawIndices))
	for _, idx := range rawIndices {
		start, end := idx[0], idx[1]
		if start == end {
			continue
		}
		if m.cfg.WordBoundary && !hasWordBoundaries(text, start, end) {
			continue
		}
		matched := text[start:end]
		repl := m.computeReplacement(text, idx, matched)
		spans = append(spans, textSpan{
			start:       start,
			end:         end,
			matched:     matched,
			replacement: repl,
		})
		if maxCount > 0 && len(spans) >= maxCount {
			break
		}
	}
	return spans
}

func (m TextMatcher) computeReplacement(text string, submatchIdx []int, matched string) string {
	repl := m.cfg.To
	if m.cfg.Regex {
		var dst []byte
		dst = m.re.ExpandString(dst, m.cfg.To, text, submatchIdx)
		repl = string(dst)
	}
	if m.cfg.PreserveCase {
		return matchCase(matched, repl)
	}
	return repl
}

// ReplacePlain applies m to plain text, returning the updated string and recorded
// match occurrences with context excerpts.
func ReplacePlain(text string, m TextMatcher, maxCount, contextRunes int) (string, []MatchOccurrence) {
	spans := m.FindAll(text, maxCount)
	if len(spans) == 0 {
		return text, nil
	}
	if contextRunes <= 0 {
		contextRunes = defaultContextRunes
	}
	occs := make([]MatchOccurrence, 0, len(spans))
	var sb strings.Builder
	last := 0
	for _, sp := range spans {
		sb.WriteString(text[last:sp.start])
		sb.WriteString(sp.replacement)
		last = sp.end
		beforeEx := BuildExcerpt(text, sp.start, sp.end, contextRunes)
		afterSample := text[:sp.start] + sp.replacement + text[sp.end:]
		afterEx := BuildExcerpt(afterSample, sp.start, sp.start+len(sp.replacement), contextRunes)
		occs = append(occs, MatchOccurrence{
			Start:       sp.start,
			End:         sp.end,
			Matched:     sp.matched,
			Replacement: sp.replacement,
			Before:      beforeEx,
			After:       afterEx,
		})
	}
	sb.WriteString(text[last:])
	return sb.String(), occs
}

// ReplaceHTML applies m to the visible text nodes of an HTML fragment without
// modifying HTML tag names or attributes such as <span data-entity="...">.
func ReplaceHTML(rawHTML string, m TextMatcher, maxCount, contextRunes int) (string, []MatchOccurrence, error) {
	if rawHTML == "" {
		return "", nil, nil
	}
	wrapped := "<div>" + rawHTML + "</div>"
	root, err := xhtml.Parse(strings.NewReader(wrapped))
	if err != nil {
		return "", nil, fmt.Errorf("edittools: parse paragraph html: %w", err)
	}
	container := findDivNode(root)
	if container == nil {
		return "", nil, errors.New("edittools: paragraph html missing wrapper")
	}

	var nodeSpans []htmlTextNodeSpan
	var plainBuf strings.Builder
	collectHTMLTextNodes(container, &nodeSpans, &plainBuf)
	plain := plainBuf.String()

	spans := m.FindAll(plain, maxCount)
	if len(spans) == 0 {
		return rawHTML, nil, nil
	}
	if contextRunes <= 0 {
		contextRunes = defaultContextRunes
	}

	occs := make([]MatchOccurrence, 0, len(spans))
	for _, sp := range spans {
		beforeEx := BuildExcerpt(plain, sp.start, sp.end, contextRunes)
		afterSample := plain[:sp.start] + sp.replacement + plain[sp.end:]
		afterEx := BuildExcerpt(afterSample, sp.start, sp.start+len(sp.replacement), contextRunes)
		occs = append(occs, MatchOccurrence{
			Start:       sp.start,
			End:         sp.end,
			Matched:     sp.matched,
			Replacement: sp.replacement,
			Before:      beforeEx,
			After:       afterEx,
		})
	}

	// Apply replacements right-to-left so earlier byte offsets stay valid.
	for _, sp := range slices.Backward(spans) {
		applySpanToTextNodes(nodeSpans, sp)
	}

	var out strings.Builder
	for c := container.FirstChild; c != nil; c = c.NextSibling {
		var buf bytes.Buffer
		if rErr := xhtml.Render(&buf, c); rErr != nil {
			return "", nil, fmt.Errorf("edittools: render paragraph html: %w", rErr)
		}
		out.WriteString(buf.String())
	}
	cleaned, _ := storage.SanitizeHTML(out.String())
	return cleaned, occs, nil
}

func applySpanToTextNodes(nodes []htmlTextNodeSpan, sp textSpan) {
	firstIdx := -1
	lastIdx := -1
	for i, ns := range nodes {
		if ns.end <= sp.start || ns.start >= sp.end {
			continue
		}
		if firstIdx < 0 {
			firstIdx = i
		}
		lastIdx = i
	}
	if firstIdx < 0 {
		return
	}
	if firstIdx == lastIdx {
		ns := nodes[firstIdx]
		localStart := sp.start - ns.start
		localEnd := sp.end - ns.start
		ns.node.Data = ns.node.Data[:localStart] + sp.replacement + ns.node.Data[localEnd:]
		return
	}
	first := nodes[firstIdx]
	localStart := sp.start - first.start
	first.node.Data = first.node.Data[:localStart] + sp.replacement

	for mid := firstIdx + 1; mid < lastIdx; mid++ {
		nodes[mid].node.Data = ""
	}

	last := nodes[lastIdx]
	localEnd := sp.end - last.start
	last.node.Data = last.node.Data[localEnd:]
}

func findDivNode(n *xhtml.Node) *xhtml.Node {
	if n.Type == xhtml.ElementNode && n.Data == "div" {
		return n
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if found := findDivNode(c); found != nil {
			return found
		}
	}
	return nil
}

func collectHTMLTextNodes(n *xhtml.Node, out *[]htmlTextNodeSpan, plain *strings.Builder) {
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		switch c.Type {
		case xhtml.TextNode:
			start := plain.Len()
			plain.WriteString(c.Data)
			*out = append(*out, htmlTextNodeSpan{
				node:  c,
				start: start,
				end:   plain.Len(),
			})
		case xhtml.ElementNode:
			if c.Data == "br" {
				plain.WriteByte('\n')
				continue
			}
			collectHTMLTextNodes(c, out, plain)
		case xhtml.ErrorNode, xhtml.DocumentNode, xhtml.CommentNode, xhtml.DoctypeNode, xhtml.RawNode:
			// Ignore non-rendered nodes.
		}
	}
}

func hasWordBoundaries(text string, start, end int) bool {
	firstRune, _ := utf8.DecodeRuneInString(text[start:end])
	if isWordRune(firstRune) && start > 0 {
		prevRune, _ := utf8.DecodeLastRuneInString(text[:start])
		if isWordRune(prevRune) {
			return false
		}
	}
	lastRune, _ := utf8.DecodeLastRuneInString(text[start:end])
	if isWordRune(lastRune) && end < len(text) {
		nextRune, _ := utf8.DecodeRuneInString(text[end:])
		if isWordRune(nextRune) {
			return false
		}
	}
	return true
}

func isWordRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_'
}

func matchCase(matched, repl string) string {
	if matched == "" || repl == "" {
		return repl
	}
	if isAllUpper(matched) {
		return strings.ToUpper(repl)
	}
	if isAllLower(matched) {
		return strings.ToLower(repl)
	}
	firstM, _ := utf8.DecodeRuneInString(matched)
	firstR, sizeR := utf8.DecodeRuneInString(repl)
	if unicode.IsUpper(firstM) && unicode.IsLower(firstR) {
		return string(unicode.ToUpper(firstR)) + repl[sizeR:]
	}
	return repl
}

func isAllUpper(s string) bool {
	hasLetter := false
	for _, r := range s {
		if unicode.IsLetter(r) {
			hasLetter = true
			if !unicode.IsUpper(r) {
				return false
			}
		}
	}
	return hasLetter
}

func isAllLower(s string) bool {
	hasLetter := false
	for _, r := range s {
		if unicode.IsLetter(r) {
			hasLetter = true
			if !unicode.IsLower(r) {
				return false
			}
		}
	}
	return hasLetter
}

// BuildExcerpt extracts a clean single-line excerpt around byte range [start, end).
func BuildExcerpt(text string, start, end, contextRunes int) string {
	if contextRunes <= 0 {
		contextRunes = defaultContextRunes
	}
	prefixRunes := []rune(text[:start])
	matchStr := text[start:end]
	suffixRunes := []rune(text[end:])

	leadEllipsis := ""
	if len(prefixRunes) > contextRunes {
		prefixRunes = prefixRunes[len(prefixRunes)-contextRunes:]
		leadEllipsis = "..."
	}
	trailEllipsis := ""
	if len(suffixRunes) > contextRunes {
		suffixRunes = suffixRunes[:contextRunes]
		trailEllipsis = "..."
	}
	raw := leadEllipsis + string(prefixRunes) + matchStr + string(suffixRunes) + trailEllipsis
	return strings.Join(strings.Fields(raw), " ")
}
