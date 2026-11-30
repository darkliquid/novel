package comments

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"unicode"
)

const (
	maxLuaTableDepth        = 64
	luaByteBase             = 10
	luaHexBase              = 16
	luaMaxByteVal           = 255
	luaLongBracketPrefixLen = 2
)

type luaNilValue struct{}

// LuaTable represents a parsed Lua table with string-keyed fields and sequential items.
type LuaTable struct {
	Fields map[string]any
	Items  []any
}

// ParseLuaTableFile parses a KOReader Lua metadata file (such as metadata.epub.lua)
// and returns the root table returned by the script.
func ParseLuaTableFile(raw []byte) (*LuaTable, error) {
	p := &luaParser{src: string(raw)}
	p.skipWSAndComments()
	if p.matchKeyword("return") {
		p.skipWSAndComments()
	}
	val, err := p.parseValue(0)
	if err != nil {
		return nil, err
	}
	tbl, ok := val.(*LuaTable)
	if !ok {
		return nil, errors.New("comments: lua metadata did not return a table")
	}
	return tbl, nil
}

type luaParser struct {
	src string
	pos int
}

func (p *luaParser) eof() bool {
	return p.pos >= len(p.src)
}

func (p *luaParser) peek() byte {
	if p.eof() {
		return 0
	}
	return p.src[p.pos]
}

func (p *luaParser) skipWSAndComments() {
	for !p.eof() {
		b := p.src[p.pos]
		if unicode.IsSpace(rune(b)) {
			p.pos++
			continue
		}
		if strings.HasPrefix(p.src[p.pos:], "--") {
			p.pos += 2
			if eqCount, ok := p.matchLongBracketOpen(); ok {
				p.skipLongBracketBody(eqCount)
				continue
			}
			for !p.eof() && p.src[p.pos] != '\n' {
				p.pos++
			}
			continue
		}
		break
	}
}

func (p *luaParser) matchKeyword(kw string) bool {
	if !strings.HasPrefix(p.src[p.pos:], kw) {
		return false
	}
	end := p.pos + len(kw)
	if end < len(p.src) && isLuaIdentContinue(p.src[end]) {
		return false
	}
	p.pos = end
	return true
}

func (p *luaParser) parseValue(depth int) (any, error) {
	if depth > maxLuaTableDepth {
		return nil, errors.New("comments: lua table nesting exceeds limit")
	}
	p.skipWSAndComments()
	if p.eof() {
		return nil, errors.New("comments: unexpected end of lua input")
	}
	switch p.peek() {
	case '{':
		return p.parseTable(depth + 1)
	case '"', '\'':
		return p.parseQuotedString()
	case '[':
		if eqCount, ok := p.matchLongBracketOpen(); ok {
			return p.readLongBracketString(eqCount)
		}
	}
	if p.matchKeyword("true") {
		return true, nil
	}
	if p.matchKeyword("false") {
		return false, nil
	}
	if p.matchKeyword("nil") {
		return luaNilValue{}, nil
	}
	if p.peek() == '-' || (p.peek() >= '0' && p.peek() <= '9') {
		return p.parseNumber()
	}
	return nil, fmt.Errorf("comments: unexpected token near byte %d in lua table", p.pos)
}

func (p *luaParser) parseTable(depth int) (*LuaTable, error) {
	p.pos++ // skip '{'
	tbl := &LuaTable{Fields: make(map[string]any)}
	for {
		p.skipWSAndComments()
		if p.eof() {
			return nil, errors.New("comments: unterminated lua table")
		}
		if p.peek() == '}' {
			p.pos++
			return tbl, nil
		}
		if err := p.parseTableEntry(tbl, depth); err != nil {
			return nil, err
		}
		p.skipWSAndComments()
		if !p.eof() && (p.peek() == ',' || p.peek() == ';') {
			p.pos++
		}
	}
}

func (p *luaParser) parseTableEntry(tbl *LuaTable, depth int) error {
	if p.peek() == '[' {
		if _, isLong := p.matchLongBracketOpenPeek(); !isLong {
			return p.parseBracketKeyEntry(tbl, depth)
		}
	}
	if keyName, ok := p.tryBareIdentAssign(); ok {
		val, err := p.parseValue(depth)
		if err != nil {
			return err
		}
		tbl.Fields[keyName] = val
		return nil
	}
	val, err := p.parseValue(depth)
	if err != nil {
		return err
	}
	tbl.Items = append(tbl.Items, val)
	return nil
}

func (p *luaParser) parseBracketKeyEntry(tbl *LuaTable, depth int) error {
	p.pos++ // skip '['
	keyVal, err := p.parseValue(depth)
	if err != nil {
		return err
	}
	p.skipWSAndComments()
	if p.eof() || p.peek() != ']' {
		return fmt.Errorf("comments: expected ']' after lua key at %d", p.pos)
	}
	p.pos++
	p.skipWSAndComments()
	if p.eof() || p.peek() != '=' {
		return fmt.Errorf("comments: expected '=' after lua key at %d", p.pos)
	}
	p.pos++
	val, err := p.parseValue(depth)
	if err != nil {
		return err
	}
	assignLuaKey(tbl, keyVal, val)
	return nil
}

func assignLuaKey(tbl *LuaTable, keyVal, val any) {
	switch k := keyVal.(type) {
	case string:
		tbl.Fields[k] = val
	case int64:
		tbl.Items = append(tbl.Items, val)
		tbl.Fields[strconv.FormatInt(k, luaByteBase)] = val
	case float64:
		tbl.Items = append(tbl.Items, val)
		tbl.Fields[strconv.FormatFloat(k, 'f', -1, 64)] = val
	}
}

func (p *luaParser) tryBareIdentAssign() (string, bool) {
	save := p.pos
	if p.eof() || !isLuaIdentStart(p.src[p.pos]) {
		return "", false
	}
	start := p.pos
	p.pos++
	for !p.eof() && isLuaIdentContinue(p.src[p.pos]) {
		p.pos++
	}
	name := p.src[start:p.pos]
	if name == "true" || name == "false" || name == "nil" {
		p.pos = save
		return "", false
	}
	p.skipWSAndComments()
	if p.eof() || p.peek() != '=' {
		p.pos = save
		return "", false
	}
	p.pos++
	return name, true
}

func (p *luaParser) parseQuotedString() (string, error) {
	quote := p.src[p.pos]
	p.pos++
	var sb strings.Builder
	for !p.eof() {
		ch := p.src[p.pos]
		p.pos++
		if ch == quote {
			return sb.String(), nil
		}
		if ch != '\\' {
			sb.WriteByte(ch)
			continue
		}
		if err := p.writeLuaEscape(&sb); err != nil {
			return "", err
		}
	}
	return "", errors.New("comments: unterminated lua string")
}

func (p *luaParser) writeLuaEscape(sb *strings.Builder) error {
	if p.eof() {
		return errors.New("comments: unterminated lua escape")
	}
	esc := p.src[p.pos]
	p.pos++
	switch esc {
	case 'a':
		sb.WriteByte('\a')
	case 'b':
		sb.WriteByte('\b')
	case 'f':
		sb.WriteByte('\f')
	case 'n', '\n':
		sb.WriteByte('\n')
	case 'r':
		sb.WriteByte('\r')
	case 't':
		sb.WriteByte('\t')
	case 'v':
		sb.WriteByte('\v')
	case '\\', '"', '\'':
		sb.WriteByte(esc)
	case 'x':
		if p.pos+2 > len(p.src) {
			return errors.New("comments: invalid lua hex escape")
		}
		v, err := strconv.ParseUint(p.src[p.pos:p.pos+2], luaHexBase, 8)
		if err != nil {
			return fmt.Errorf("comments: invalid lua hex escape: %w", err)
		}
		p.pos += 2
		sb.WriteByte(byte(v))
	case 'z':
		for !p.eof() && unicode.IsSpace(rune(p.src[p.pos])) {
			p.pos++
		}
	default:
		if esc >= '0' && esc <= '9' {
			return p.writeLuaDecimalEscape(sb, esc)
		}
		sb.WriteByte(esc)
	}
	return nil
}

func (p *luaParser) writeLuaDecimalEscape(sb *strings.Builder, first byte) error {
	digits := []byte{first}
	for range 2 {
		if !p.eof() && p.src[p.pos] >= '0' && p.src[p.pos] <= '9' {
			digits = append(digits, p.src[p.pos])
			p.pos++
		}
	}
	v, err := strconv.Atoi(string(digits))
	if err != nil || v < 0 || v > luaMaxByteVal {
		return errors.New("comments: invalid lua decimal escape")
	}
	sb.WriteByte(byte(v))
	return nil
}

func (p *luaParser) matchLongBracketOpenPeek() (int, bool) {
	if p.eof() || p.src[p.pos] != '[' {
		return 0, false
	}
	i := p.pos + 1
	eq := 0
	for i < len(p.src) && p.src[i] == '=' {
		eq++
		i++
	}
	if i < len(p.src) && p.src[i] == '[' {
		return eq, true
	}
	return 0, false
}

func (p *luaParser) matchLongBracketOpen() (int, bool) {
	eq, ok := p.matchLongBracketOpenPeek()
	if !ok {
		return 0, false
	}
	p.pos += luaLongBracketPrefixLen + eq
	return eq, true
}

func (p *luaParser) readLongBracketString(eqCount int) (string, error) {
	if !p.eof() && p.src[p.pos] == '\n' {
		p.pos++
	}
	closing := "]" + strings.Repeat("=", eqCount) + "]"
	idx := strings.Index(p.src[p.pos:], closing)
	if idx < 0 {
		return "", errors.New("comments: unterminated lua long string")
	}
	out := p.src[p.pos : p.pos+idx]
	p.pos += idx + len(closing)
	return out, nil
}

func (p *luaParser) skipLongBracketBody(eqCount int) {
	_, _ = p.readLongBracketString(eqCount)
}

func (p *luaParser) parseNumber() (any, error) {
	start := p.pos
	if p.src[p.pos] == '-' {
		p.pos++
	}
	isFloat := false
	for !p.eof() {
		c := p.src[p.pos]
		if (c >= '0' && c <= '9') || c == 'x' || c == 'X' ||
			(c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F') {
			p.pos++
			continue
		}
		if c == '.' || c == 'e' || c == 'E' || c == '+' || c == '-' {
			isFloat = true
			p.pos++
			continue
		}
		break
	}
	raw := p.src[start:p.pos]
	if !isFloat {
		if v, err := strconv.ParseInt(raw, 0, 64); err == nil {
			return v, nil
		}
	}
	v, err := strconv.ParseFloat(raw, 64)
	if err != nil {
		return nil, fmt.Errorf("comments: invalid lua number %q: %w", raw, err)
	}
	return v, nil
}

func isLuaIdentStart(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || b == '_'
}

func isLuaIdentContinue(b byte) bool {
	return isLuaIdentStart(b) || (b >= '0' && b <= '9')
}
