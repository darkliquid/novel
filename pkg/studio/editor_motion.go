package studio

import (
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"charm.land/bubbles/v2/textarea"
)

const (
	minEllipsisDots        = 2
	minBlankLineNewlines   = 2
	maxDottedAbbrevRunes   = 10
	maxDottedAbbrevPartLen = 3
	cursorMoveStepSlack    = 4
)

type editorParagraphSpan struct {
	startRow int
	endRow   int
	text     string
}

func moveTextareaCursor(ed *textarea.Model, targetRow, targetCol int) {
	if ed == nil {
		return
	}
	lines := strings.Split(ed.Value(), "\n")
	row := clampRange(targetRow, 0, len(lines)-1)
	col := clampRange(targetCol, 0, utf8.RuneCountInString(lines[row]))

	maxSteps := len(lines) + cursorMoveStepSlack
	for steps := 0; ed.Line() < row && steps < maxSteps; steps++ {
		prev := ed.Line()
		ed.CursorEnd()
		ed.CursorDown()
		if ed.Line() == prev {
			break
		}
	}
	for steps := 0; ed.Line() > row && steps < maxSteps; steps++ {
		prev := ed.Line()
		ed.CursorStart()
		ed.CursorUp()
		if ed.Line() == prev {
			break
		}
	}
	ed.SetCursorColumn(col)
	ensureTextareaCursorVisible(ed)
}

func ensureTextareaCursorVisible(ed *textarea.Model) {
	// Refresh internal viewport lines and call SetHeight to trigger repositionView()
	// so column jumps across soft-wrapped rows of the same logical line stay visible.
	_ = ed.View()
	ed.SetHeight(ed.Height())
}

func rowColToRuneOffset(val string, row, col int) int {
	lines := strings.Split(val, "\n")
	clampedRow := clampRange(row, 0, len(lines)-1)
	offset := 0
	for i := range clampedRow {
		offset += utf8.RuneCountInString(lines[i]) + 1
	}
	return offset + clampRange(col, 0, utf8.RuneCountInString(lines[clampedRow]))
}

func runeOffsetToRowCol(val string, offset int) (int, int) {
	if offset <= 0 {
		return 0, 0
	}
	lines := strings.Split(val, "\n")
	rem := offset
	for row, line := range lines {
		lineLen := utf8.RuneCountInString(line)
		if rem <= lineLen {
			return row, rem
		}
		rem -= lineLen + 1
	}
	lastRow := len(lines) - 1
	return lastRow, utf8.RuneCountInString(lines[lastRow])
}

// findSentenceStarts returns sorted 0-based rune offsets for the start of each sentence in text.
func findSentenceStarts(text string) []int {
	runes := []rune(text)
	first, _ := skipWhitespace(runes, 0)
	if first >= len(runes) {
		return nil
	}
	starts := []int{first}
	for i := first; i < len(runes); {
		if runes[i] == '\n' {
			next, nl := skipWhitespace(runes, i)
			if nl >= minBlankLineNewlines && next < len(runes) {
				starts = appendUniqueStart(starts, next)
				i = next
				continue
			}
			i++
			continue
		}
		if !isSentenceTerminalRune(runes[i]) {
			i++
			continue
		}
		next, split := evaluateSentenceBoundary(runes, i)
		if split && next < len(runes) {
			starts = appendUniqueStart(starts, next)
		}
		if next <= i {
			i++
			continue
		}
		i = next
	}
	return starts
}

func appendUniqueStart(starts []int, pos int) []int {
	if len(starts) > 0 && starts[len(starts)-1] >= pos {
		return starts
	}
	return append(starts, pos)
}

func skipWhitespace(runes []rune, pos int) (int, int) {
	nl := 0
	i := pos
	for i < len(runes) && unicode.IsSpace(runes[i]) {
		if runes[i] == '\n' {
			nl++
		}
		i++
	}
	return i, nl
}

func evaluateSentenceBoundary(runes []rune, pos int) (int, bool) {
	clusterEnd, hasStrongTerm, hasEllipsis := consumeSentenceTerminal(runes, pos)
	if clusterEnd >= len(runes) || !unicode.IsSpace(runes[clusterEnd]) {
		return clusterEnd, false
	}
	next, nl := skipWhitespace(runes, clusterEnd)
	if next >= len(runes) {
		return next, false
	}
	if nl >= minBlankLineNewlines || hasStrongTerm {
		return next, true
	}
	if hasEllipsis {
		return next, startsWithSentenceUpperOrSymbol(runes, next)
	}
	if isAbbreviationBeforeDot(runes, pos) {
		return next, false
	}
	return next, true
}

func consumeSentenceTerminal(runes []rune, pos int) (int, bool, bool) {
	i := pos
	dots := 0
	hasStrong := false
	hasUnicodeEllipsis := false
	for i < len(runes) && isSentenceTerminalRune(runes[i]) {
		switch runes[i] {
		case '.':
			dots++
		case '!', '?':
			hasStrong = true
		case '…':
			hasUnicodeEllipsis = true
		}
		i++
	}
	for i < len(runes) && isSentenceCloser(runes[i]) {
		i++
	}
	return i, hasStrong, dots >= minEllipsisDots || hasUnicodeEllipsis
}

func isSentenceTerminalRune(r rune) bool {
	return r == '.' || r == '!' || r == '?' || r == '…'
}

func isSentenceCloser(r rune) bool {
	switch r {
	case '"', '\'', '”', '’', '»', '›', '」', '』', ')', ']', '}', '*', '_', '~', '`':
		return true
	default:
		return false
	}
}

func isSentenceOpener(r rune) bool {
	switch r {
	case '"', '\'', '“', '‘', '«', '„', '「', '『', '(', '[', '{', '*', '_', '~', '`', '—', '–', '¡', '¿':
		return true
	default:
		return false
	}
}

func startsWithSentenceUpperOrSymbol(runes []rune, pos int) bool {
	i := pos
	for i < len(runes) && isSentenceOpener(runes[i]) {
		i++
	}
	if i >= len(runes) {
		return false
	}
	return !unicode.IsLower(runes[i])
}

func isAbbreviationBeforeDot(runes []rune, dotIdx int) bool {
	start := dotIdx
	for start > 0 && !isAbbrevTokenStop(runes, start-1) {
		start--
	}
	tok := runes[start:dotIdx]
	if len(tok) == 0 {
		return false
	}
	if len(tok) == 1 && unicode.IsUpper(tok[0]) {
		return true
	}
	if isKnownAbbreviation(strings.ToLower(string(tok))) {
		return true
	}
	return isDottedAlphaAbbrev(tok)
}

func isAbbrevTokenStop(runes []rune, idx int) bool {
	r := runes[idx]
	if r == '\'' || r == '’' {
		if idx == 0 {
			return true
		}
		prev := runes[idx-1]
		return !unicode.IsLetter(prev) && !unicode.IsDigit(prev)
	}
	return isAbbrevBoundaryStop(r)
}

func isAbbrevBoundaryStop(r rune) bool {
	if unicode.IsSpace(r) {
		return true
	}
	switch r {
	case '"', '“', '”', '‘', '«', '»', '„', '(', ')', '[', ']', '{', '}',
		'*', '_', '~', '`', ',', ';', ':', '—', '–', '/':
		return true
	default:
		return false
	}
}

func isKnownAbbreviation(lower string) bool {
	switch lower {
	case "mr", "mrs", "ms", "dr", "st", "prof", "sgt", "lt", "capt", "det", "insp",
		"jr", "sr", "vs", "etc", "rev", "gen", "col", "maj", "cpl", "gov", "sen",
		"rep", "pres", "messrs", "mt", "ft", "ave", "blvd", "rd", "ln", "ct", "pl",
		"sq", "ste", "apt", "dept", "corp", "inc", "ltd", "co", "bros", "vol", "ch",
		"pp", "est", "approx", "jan", "feb", "apr", "aug", "sept", "oct", "nov",
		"dec", "mon", "tue", "tues", "thu", "thur", "thurs", "fri",
		"a.m", "p.m", "u.s", "u.k", "e.g", "i.e", "ph.d":
		return true
	default:
		return false
	}
}

func isDottedAlphaAbbrev(tok []rune) bool {
	if len(tok) > maxDottedAbbrevRunes {
		return false
	}
	sawDot := false
	partLen := 0
	for _, r := range tok {
		if r == '.' {
			if partLen == 0 || partLen > maxDottedAbbrevPartLen {
				return false
			}
			sawDot = true
			partLen = 0
			continue
		}
		if !unicode.IsLetter(r) {
			return false
		}
		partLen++
		if partLen > maxDottedAbbrevPartLen {
			return false
		}
	}
	return sawDot && partLen > 0
}

func moveEditorSentence(ed *textarea.Model, dir int) {
	if ed == nil || dir == 0 {
		return
	}
	val := ed.Value()
	totalRunes := utf8.RuneCountInString(val)
	if totalRunes == 0 {
		return
	}
	starts := findSentenceStarts(val)
	curOffset := rowColToRuneOffset(val, ed.Line(), ed.Column())

	targetOffset := 0
	if dir > 0 {
		targetOffset = totalRunes
		for _, s := range starts {
			if s > curOffset {
				targetOffset = s
				break
			}
		}
	} else {
		for _, s := range slices.Backward(starts) {
			if s < curOffset {
				targetOffset = s
				break
			}
		}
	}
	targetRow, targetCol := runeOffsetToRowCol(val, targetOffset)
	moveTextareaCursor(ed, targetRow, targetCol)
}

func collectEditorParagraphs(val string) []editorParagraphSpan {
	return collectEditorParagraphsFromLines(strings.Split(val, "\n"))
}

func collectEditorParagraphsFromLines(lines []string) []editorParagraphSpan {
	var spans []editorParagraphSpan
	for r := 0; r < len(lines); {
		if strings.TrimSpace(lines[r]) == "" {
			r++
			continue
		}
		start := r
		parts := make([]string, 0, 1)
		for r < len(lines) && strings.TrimSpace(lines[r]) != "" {
			parts = append(parts, strings.TrimSpace(lines[r]))
			r++
		}
		spans = append(spans, editorParagraphSpan{
			startRow: start,
			endRow:   r - 1,
			text:     strings.Join(parts, " "),
		})
	}
	return spans
}

func moveEditorParagraph(ed *textarea.Model, dir int) {
	if ed == nil || dir == 0 {
		return
	}
	lines := strings.Split(ed.Value(), "\n")
	spans := collectEditorParagraphsFromLines(lines)
	if len(spans) == 0 {
		if dir > 0 {
			last := len(lines) - 1
			moveTextareaCursor(ed, last, utf8.RuneCountInString(lines[last]))
			return
		}
		moveTextareaCursor(ed, 0, 0)
		return
	}
	if dir > 0 {
		moveEditorParagraphDown(ed, lines, spans)
		return
	}
	moveEditorParagraphUp(ed, spans)
}

func moveEditorParagraphDown(ed *textarea.Model, lines []string, spans []editorParagraphSpan) {
	curRow, curCol := ed.Line(), ed.Column()
	for _, sp := range spans {
		if sp.startRow > curRow {
			moveTextareaCursor(ed, sp.startRow, 0)
			return
		}
	}
	last := spans[len(spans)-1]
	lastEndCol := utf8.RuneCountInString(lines[last.endRow])
	if curRow < last.endRow || (curRow == last.endRow && curCol < lastEndCol) {
		moveTextareaCursor(ed, last.endRow, lastEndCol)
		return
	}
	finalRow := len(lines) - 1
	moveTextareaCursor(ed, finalRow, utf8.RuneCountInString(lines[finalRow]))
}

func moveEditorParagraphUp(ed *textarea.Model, spans []editorParagraphSpan) {
	curRow, curCol := ed.Line(), ed.Column()
	for i, sp := range spans {
		if curRow >= sp.startRow && curRow <= sp.endRow {
			if curRow > sp.startRow || curCol > 0 {
				moveTextareaCursor(ed, sp.startRow, 0)
				return
			}
			if i > 0 {
				moveTextareaCursor(ed, spans[i-1].startRow, 0)
				return
			}
			moveTextareaCursor(ed, 0, 0)
			return
		}
	}
	for _, sp := range slices.Backward(spans) {
		if sp.startRow < curRow {
			moveTextareaCursor(ed, sp.startRow, 0)
			return
		}
	}
	moveTextareaCursor(ed, 0, 0)
}

func moveEditorWord(ed *textarea.Model, dir int) bool {
	if ed == nil || dir == 0 {
		return false
	}
	lines := strings.Split(ed.Value(), "\n")
	row := clampRange(ed.Line(), 0, len(lines)-1)
	lineRunes := []rune(lines[row])
	col := clampRange(ed.Column(), 0, len(lineRunes))

	if dir < 0 {
		if col > 0 && hasNonSpaceInRange(lineRunes, 0, col) {
			return false
		}
		targetRow, targetCol := prevLineLastWordStart(lines, row)
		moveTextareaCursor(ed, targetRow, targetCol)
		return true
	}

	if col < len(lineRunes) && hasNonSpaceInRange(lineRunes, col, len(lineRunes)) {
		return false
	}
	if row+1 >= len(lines) {
		return false
	}
	targetRow, targetCol := nextLineFirstWordStart(lines, row)
	moveTextareaCursor(ed, targetRow, targetCol)
	return true
}

func hasNonSpaceInRange(runes []rune, start, end int) bool {
	for i := start; i < end; i++ {
		if !unicode.IsSpace(runes[i]) {
			return true
		}
	}
	return false
}

func prevLineLastWordStart(lines []string, fromRow int) (int, int) {
	for r := fromRow - 1; r >= 0; r-- {
		runes := []rune(lines[r])
		end := len(runes) - 1
		for end >= 0 && unicode.IsSpace(runes[end]) {
			end--
		}
		if end < 0 {
			continue
		}
		start := end
		for start > 0 && !unicode.IsSpace(runes[start-1]) {
			start--
		}
		return r, start
	}
	return 0, 0
}

func nextLineFirstWordStart(lines []string, fromRow int) (int, int) {
	for r := fromRow + 1; r < len(lines); r++ {
		runes := []rune(lines[r])
		for c, ch := range runes {
			if !unicode.IsSpace(ch) {
				return r, c
			}
		}
	}
	last := len(lines) - 1
	return last, utf8.RuneCountInString(lines[last])
}

func activeEditorParagraph(val string, cursorLine int) (int, string, int) {
	spans := collectEditorParagraphs(val)
	if len(spans) == 0 {
		return 0, "", 0
	}
	best := 0
	for i, sp := range spans {
		if cursorLine >= sp.startRow && cursorLine <= sp.endRow {
			return i, sp.text, len(spans)
		}
		if sp.endRow < cursorLine {
			best = i
		}
	}
	return best, spans[best].text, len(spans)
}
