package storage

import (
	"bytes"
	"strings"
	"unicode"

	xhtml "golang.org/x/net/html"
	"golang.org/x/text/unicode/norm"
)

const (
	fullwidthOffset    = 0xFEE0
	fullwidthMin       = 0xFF01
	fullwidthMax       = 0xFF5E
	latinDominanceMin  = 3 // require >= 75% (3/4) Latin letters among non-confusable letters
	latinDominanceBase = 4
	doubleSpaceRun     = 2
)

// TextAnomalyReport summarizes invisible characters, anomalous spaces/hyphens,
// homoglyphs, non-NFC sequences, and whitespace anomalies detected or cleaned.
type TextAnomalyReport struct {
	Total             int `json:"total"`
	InvisibleChars    int `json:"invisibleChars,omitempty"`
	AnomalousSpaces   int `json:"anomalousSpaces,omitempty"`
	AnomalousHyphens  int `json:"anomalousHyphens,omitempty"`
	LineSeparators    int `json:"lineSeparators,omitempty"`
	Homoglyphs        int `json:"homoglyphs,omitempty"`
	WhitespaceCleanup int `json:"whitespaceCleanup,omitempty"`
	NonNFC            int `json:"nonNfc,omitempty"`
}

// Merge adds counts from other into r.
func (r *TextAnomalyReport) Merge(other TextAnomalyReport) {
	r.Total += other.Total
	r.InvisibleChars += other.InvisibleChars
	r.AnomalousSpaces += other.AnomalousSpaces
	r.AnomalousHyphens += other.AnomalousHyphens
	r.LineSeparators += other.LineSeparators
	r.Homoglyphs += other.Homoglyphs
	r.WhitespaceCleanup += other.WhitespaceCleanup
	r.NonNFC += other.NonNFC
}

func (r *TextAnomalyReport) finalizeTotal() {
	r.Total = r.InvisibleChars +
		r.AnomalousSpaces +
		r.AnomalousHyphens +
		r.LineSeparators +
		r.Homoglyphs +
		r.WhitespaceCleanup +
		r.NonNFC
}

// InspectTextAnomalies scans plain text for anomalous Unicode, invisible
// watermark characters, non-standard spaces/hyphens, homoglyphs, non-NFC
// sequences, and whitespace anomalies without modifying the caller's string.
func InspectTextAnomalies(text string) TextAnomalyReport {
	_, rep := SanitizeText(text)
	return rep
}

// SanitizeText cleans plain text or Markdown of invisible UTF-8/watermark
// characters, anomalous spaces/hyphens, non-NFC sequences, context-aware
// homoglyphs, and trailing/repeated inline spaces while preserving literary
// punctuation (em/en dashes, ellipses, curly quotes) and emoji ZWJ/VS-16
// sequences.
func SanitizeText(text string) (string, TextAnomalyReport) {
	return sanitizeString(text, true)
}

// SanitizeInlineText cleans a text span (such as an HTML text node between
// inline elements) without stripping a single leading or trailing space that
// separates adjacent elements.
func SanitizeInlineText(text string) (string, TextAnomalyReport) {
	return sanitizeString(text, false)
}

// SanitizeHTML cleans all text nodes within an HTML fragment while preserving
// element structure and attributes (such as <span data-entity="...">).
func SanitizeHTML(rawHTML string) (string, TextAnomalyReport) {
	if rawHTML == "" {
		return "", TextAnomalyReport{}
	}
	wrapped := "<div>" + rawHTML + "</div>"
	root, err := xhtml.Parse(strings.NewReader(wrapped))
	if err != nil {
		return SanitizeText(rawHTML)
	}
	container := findDivContainer(root)
	if container == nil {
		return SanitizeText(rawHTML)
	}

	var totalRep TextAnomalyReport
	sanitizeHTMLNode(container, &totalRep)

	var out strings.Builder
	for c := container.FirstChild; c != nil; c = c.NextSibling {
		var buf bytes.Buffer
		if rErr := xhtml.Render(&buf, c); rErr != nil {
			return SanitizeText(rawHTML)
		}
		out.WriteString(buf.String())
	}
	return out.String(), totalRep
}

func sanitizeHTMLNode(n *xhtml.Node, rep *TextAnomalyReport) {
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		switch c.Type {
		case xhtml.TextNode:
			cleaned, sub := SanitizeInlineText(c.Data)
			// Trim trailing whitespace only when this text node ends a block element.
			if c.NextSibling == nil && isBlockElement(n) {
				trimmed := strings.TrimRight(cleaned, " \t")
				if len(trimmed) != len(cleaned) {
					sub.WhitespaceCleanup++
					sub.finalizeTotal()
					cleaned = trimmed
				}
			}
			c.Data = cleaned
			rep.Merge(sub)
		case xhtml.ElementNode:
			sanitizeHTMLNode(c, rep)
		case xhtml.ErrorNode, xhtml.DocumentNode, xhtml.CommentNode, xhtml.DoctypeNode, xhtml.RawNode:
			// Non-text/non-element HTML nodes are left untouched.
		}
	}
}

func isBlockElement(n *xhtml.Node) bool {
	if n == nil || n.Type != xhtml.ElementNode {
		return false
	}
	switch n.Data {
	case "p", "div", "blockquote", "li", "h1", "h2", "h3", "h4", "h5", "h6":
		return true
	default:
		return false
	}
}

func sanitizeString(text string, trimLineTrailing bool) (string, TextAnomalyReport) {
	var rep TextAnomalyReport
	if text == "" {
		return "", rep
	}

	// 1. Normalize line endings first (\r\n and standalone \r -> \n).
	if strings.ContainsRune(text, '\r') {
		hasLF := strings.Contains(text, "\n") && strings.Contains(strings.ReplaceAll(text, "\r\n", ""), "\n")
		if hasLF {
			rep.LineSeparators++
		}
		text = strings.ReplaceAll(text, "\r\n", "\n")
		text = strings.ReplaceAll(text, "\r", "\n")
	}

	// 2. Rune-level pass: strip invisible/format/control chars and normalize
	// anomalous spaces, hyphens, and Unicode line/paragraph separators.
	runes := []rune(text)
	var sb strings.Builder
	sb.Grow(len(text))

	for i, r := range runes {
		switch {
		case r == '\u2028' || r == '\u0085':
			sb.WriteByte('\n')
			rep.LineSeparators++
		case r == '\u2029':
			sb.WriteString("\n\n")
			rep.LineSeparators++
		case isAnomalousSpace(r):
			sb.WriteByte(' ')
			rep.AnomalousSpaces++
		case r == '\u2010' || r == '\u2011':
			sb.WriteByte('-')
			rep.AnomalousHyphens++
		case r == '\u200D':
			if isEmojiZWJContext(runes, i) {
				sb.WriteRune(r)
			} else {
				rep.InvisibleChars++
			}
		case r == '\uFE0F':
			if isEmojiVS16Context(runes, i) {
				sb.WriteRune(r)
			} else {
				rep.InvisibleChars++
			}
		case isStrippableInvisible(r):
			rep.InvisibleChars++
		default:
			sb.WriteRune(r)
		}
	}

	cleaned := sb.String()

	// 3. Unicode NFC normalization before homoglyphs so singleton canonical
	// equivalents (e.g. U+212A Kelvin -> K, U+212B Angstrom -> Å) are already
	// in canonical Latin/script form for script detection.
	if !norm.NFC.IsNormalString(cleaned) {
		cleaned = norm.NFC.String(cleaned)
		rep.NonNFC++
	}

	// 4. Context-aware homoglyph neutralization. Loop at most twice in case
	// normalizing mixed-script tokens tips Latin dominance.
	for range doubleSpaceRun {
		var homoCount int
		cleaned, homoCount = normalizeHomoglyphs(cleaned)
		rep.Homoglyphs += homoCount
		if homoCount == 0 {
			break
		}
	}

	// 5. Re-apply NFC if homoglyph conversion exposed a composable base+mark
	// sequence (e.g. fullwidth 'ａ' + U+0301 -> 'a' + U+0301 -> 'á').
	if !norm.NFC.IsNormalString(cleaned) {
		cleaned = norm.NFC.String(cleaned)
		rep.NonNFC++
	}

	// 6. Inline whitespace normalization (collapse 2+ internal spaces, trim trailing line spaces).
	var wsCount int
	cleaned, wsCount = normalizeWhitespace(cleaned, trimLineTrailing)
	rep.WhitespaceCleanup += wsCount

	rep.finalizeTotal()
	return cleaned, rep
}

func isAnomalousSpace(r rune) bool {
	if r >= 0x2000 && r <= 0x200A {
		return true
	}
	switch r {
	case '\u00A0', // Non-Breaking Space
		'\u1680', // Ogham Space Mark
		'\u202F', // Narrow No-Break Space (frequent LLM output artifact)
		'\u205F', // Medium Mathematical Space
		'\u2800', // Braille Pattern Blank
		'\u3000': // Ideographic Space
		return true
	default:
		return false
	}
}

func isStrippableInvisible(r rune) bool {
	if r == '\t' || r == '\n' {
		return false
	}
	// C0 and C1 control characters (DEL included).
	if (r >= 0x0000 && r <= 0x001F) || r == 0x007F || (r >= 0x0080 && r <= 0x009F) {
		return true
	}
	// Variation selectors (VS-1..VS-15; VS-16 handled separately for emoji) & supplement.
	if (r >= 0xFE00 && r <= 0xFE0E) || (r >= 0xE0100 && r <= 0xE01EF) {
		return true
	}
	// Supplementary Unicode Tag block (U+E0000..U+E007F, used in ASCII smuggling).
	if r >= 0xE0000 && r <= 0xE007F {
		return true
	}
	// Invisible math operators, bidi isolates/embeddings/overrides, interlinear anchors.
	if (r >= 0x202A && r <= 0x202E) || (r >= 0x2060 && r <= 0x2069) || (r >= 0xFFF9 && r <= 0xFFFB) {
		return true
	}
	switch r {
	case '\u00AD', // Soft Hyphen
		'\u034F', // Combining Grapheme Joiner
		'\u061C', // Arabic Letter Mark
		'\u115F', // Hangul Choseong Filler
		'\u1160', // Hangul Jungseong Filler
		'\u17B4', // Khmer Vowel Inherent Aq
		'\u17B5', // Khmer Vowel Inherent Aa
		'\u180E', // Mongolian Vowel Separator
		'\u200B', // Zero-Width Space
		'\u200C', // Zero-Width Non-Joiner
		'\u200E', // Left-to-Right Mark
		'\u200F', // Right-to-Left Mark
		'\u3164', // Hangul Filler
		'\uFEFF', // Byte Order Mark
		'\uFFA0', // Halfwidth Hangul Filler
		'\uFFFC', // Object Replacement Character
		'\uFFFD': // Replacement Character
		return true
	}
	// Catch-all for any remaining Unicode Format (Cf) runes.
	return unicode.Is(unicode.Cf, r)
}

func isEmojiZWJContext(runes []rune, idx int) bool {
	if idx == 0 || idx+1 >= len(runes) {
		return false
	}
	prevIdx := idx - 1
	if prevIdx > 0 && runes[prevIdx] == '\uFE0F' {
		prevIdx--
	}
	return isEmojiRune(runes[prevIdx]) && isEmojiRune(runes[idx+1])
}

func isEmojiVS16Context(runes []rune, idx int) bool {
	if idx == 0 {
		return false
	}
	prev := runes[idx-1]
	if isEmojiRune(prev) {
		return true
	}
	// Keycap emoji sequence: [0-9#*] + U+FE0F + U+20E3.
	if idx+1 < len(runes) && runes[idx+1] == '\u20E3' {
		return (prev >= '0' && prev <= '9') || prev == '#' || prev == '*'
	}
	return false
}

func isEmojiRune(r rune) bool {
	switch {
	case r >= 0x1F000 && r <= 0x1FAFF:
		return true
	case r >= 0x2600 && r <= 0x27BF:
		return true
	case r >= 0x231A && r <= 0x23FF:
		return true
	case r >= 0x2B05 && r <= 0x2B55:
		return true
	case r >= 0x25AA && r <= 0x25FE:
		return true
	case r >= 0x2194 && r <= 0x21AA:
		return true
	}
	switch r {
	case '\u00A9', '\u00AE', '\u203C', '\u2049', '\u2122', '\u2139',
		'\u2934', '\u2935', '\u3030', '\u303D', '\u3297', '\u3299':
		return true
	default:
		return false
	}
}

// normalizeHomoglyphs converts fullwidth ASCII unconditionally and replaces
// Cyrillic/Greek confusable lookalikes only when embedded in Latin-mixed tokens
// or when a confusable-only token sits inside Latin-dominant text. Genuine
// Cyrillic/Greek words (containing script-specific letters) are preserved.
func normalizeHomoglyphs(s string) (string, int) {
	runes := []rune(s)
	latinDominant := isLatinDominant(runes)

	var sb strings.Builder
	sb.Grow(len(s))
	replaced := 0

	i := 0
	for i < len(runes) {
		r := runes[i]
		if r >= fullwidthMin && r <= fullwidthMax {
			sb.WriteRune(r - fullwidthOffset)
			replaced++
			i++
			continue
		}
		if !unicode.IsLetter(r) {
			sb.WriteRune(r)
			i++
			continue
		}

		// Consume a contiguous letter token.
		start := i
		for i < len(runes) && unicode.IsLetter(runes[i]) {
			i++
		}
		tok := runes[start:i]
		replaced += writeNormalizedLetterToken(&sb, tok, latinDominant)
	}
	return sb.String(), replaced
}

func isLatinDominant(runes []rune) bool {
	latinCount := 0
	otherNonConfusable := 0
	for _, r := range runes {
		if !unicode.IsLetter(r) {
			continue
		}
		if unicode.Is(unicode.Latin, r) {
			latinCount++
			continue
		}
		if _, ok := scriptConfusableToLatin(r); !ok {
			otherNonConfusable++
		}
	}
	total := latinCount + otherNonConfusable
	if total == 0 {
		return false
	}
	return latinCount*latinDominanceBase >= total*latinDominanceMin
}

func writeNormalizedLetterToken(sb *strings.Builder, tok []rune, latinDominant bool) int {
	hasLatin := false
	hasConfusable := false
	hasOtherScript := false

	for _, r := range tok {
		if unicode.Is(unicode.Latin, r) {
			hasLatin = true
		} else if _, ok := scriptConfusableToLatin(r); ok {
			hasConfusable = true
		} else {
			hasOtherScript = true
		}
	}

	shouldNormalize := hasConfusable && (hasLatin || (!hasOtherScript && latinDominant))
	if !shouldNormalize {
		for _, r := range tok {
			sb.WriteRune(r)
		}
		return 0
	}

	count := 0
	for _, r := range tok {
		if lat, ok := scriptConfusableToLatin(r); ok {
			sb.WriteRune(lat)
			count++
		} else {
			sb.WriteRune(r)
		}
	}
	return count
}

func scriptConfusableToLatin(r rune) (rune, bool) {
	if lat, ok := cyrillicUpperConfusable(r); ok {
		return lat, true
	}
	if lat, ok := cyrillicLowerConfusable(r); ok {
		return lat, true
	}
	return greekConfusable(r)
}

func cyrillicUpperConfusable(r rune) (rune, bool) {
	switch r {
	case '\u0410': // А
		return 'A', true
	case '\u0412': // В
		return 'B', true
	case '\u0421': // С
		return 'C', true
	case '\u0415': // Е
		return 'E', true
	case '\u041D': // Н
		return 'H', true
	case '\u0406': // І
		return 'I', true
	case '\u0408': // Ј
		return 'J', true
	case '\u041A': // К
		return 'K', true
	case '\u041C': // М
		return 'M', true
	case '\u041E': // О
		return 'O', true
	case '\u0420': // Р
		return 'P', true
	case '\u0405': // Ѕ
		return 'S', true
	case '\u0422': // Т
		return 'T', true
	case '\u0425': // Х
		return 'X', true
	default:
		return 0, false
	}
}

func cyrillicLowerConfusable(r rune) (rune, bool) {
	switch r {
	case '\u0430': // а
		return 'a', true
	case '\u0441': // с
		return 'c', true
	case '\u0501': // ԁ
		return 'd', true
	case '\u0435': // е
		return 'e', true
	case '\u04BB': // һ
		return 'h', true
	case '\u0456': // і
		return 'i', true
	case '\u0458': // ј
		return 'j', true
	case '\u04CF': // ӏ
		return 'l', true
	case '\u043E': // о
		return 'o', true
	case '\u0440': // р
		return 'p', true
	case '\u0455': // ѕ
		return 's', true
	case '\u0443': // у
		return 'y', true
	case '\u0445': // х
		return 'x', true
	default:
		return 0, false
	}
}

func greekConfusable(r rune) (rune, bool) {
	switch r {
	case '\u0391': // Α
		return 'A', true
	case '\u0392': // Β
		return 'B', true
	case '\u0395': // Ε
		return 'E', true
	case '\u0396': // Ζ
		return 'Z', true
	case '\u0397': // Η
		return 'H', true
	case '\u0399': // Ι
		return 'I', true
	case '\u039A': // Κ
		return 'K', true
	case '\u039C': // Μ
		return 'M', true
	case '\u039D': // Ν
		return 'N', true
	case '\u039F': // Ο
		return 'O', true
	case '\u03A1': // Ρ
		return 'P', true
	case '\u03A4': // Τ
		return 'T', true
	case '\u03A5': // Υ
		return 'Y', true
	case '\u03A7': // Χ
		return 'X', true
	case '\u03BF': // ο
		return 'o', true
	default:
		return 0, false
	}
}

func normalizeWhitespace(s string, trimLineTrailing bool) (string, int) {
	lines := strings.Split(s, "\n")
	fixes := 0
	for i, line := range lines {
		cleaned, n := normalizeLineSpaces(line, trimLineTrailing)
		lines[i] = cleaned
		fixes += n
	}
	return strings.Join(lines, "\n"), fixes
}

func normalizeLineSpaces(line string, trimTrailing bool) (string, int) {
	fixes := 0
	if trimTrailing {
		trimmed := strings.TrimRight(line, " \t")
		if len(trimmed) != len(line) {
			line = trimmed
			fixes++
		}
	}
	if !strings.Contains(line, "  ") {
		return line, fixes
	}

	// Preserve leading indentation (e.g. Markdown lists/quotes), collapse internal runs of 2+ spaces.
	var sb strings.Builder
	sb.Grow(len(line))
	inLeading := true
	spaceRun := 0
	for _, r := range line {
		if r == ' ' {
			if inLeading {
				sb.WriteByte(' ')
				continue
			}
			spaceRun++
			switch spaceRun {
			case 1:
				sb.WriteByte(' ')
			case doubleSpaceRun:
				fixes++
			}
			continue
		}
		inLeading = false
		spaceRun = 0
		sb.WriteRune(r)
	}
	return sb.String(), fixes
}
