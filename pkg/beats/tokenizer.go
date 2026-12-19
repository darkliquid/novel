package beats

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	defaultContinuePrefix  = "##"
	metaspacePrefix        = "▁"
	specialBoundaryReserve = 2
	maxSubwordChars        = 100
	unigramEntryMinFields  = 2
)

// SubwordToken represents one encoded subword ID aligned back to UTF-8 byte offsets
// in the original text.
type SubwordToken struct {
	ID        int64
	Text      string
	StartByte int
	EndByte   int
	IsSpecial bool
}

// Tokenizer is a pure-Go WordPiece/Unigram/BPE subword tokenizer supporting
// HuggingFace tokenizer.json and vocab.txt with exact UTF-8 byte offsets.
type Tokenizer struct {
	vocab          map[string]int64
	addedSpecial   map[string]int64
	lowercase      bool
	continuePrefix string
	useMetaspace   bool
	clsID          int64
	sepID          int64
	unkID          int64
	padID          int64
	hasCLS         bool
	hasSEP         bool
}

type hfTokenizerJSON struct {
	AddedTokens []hfAddedToken  `json:"added_tokens"`
	Normalizer  *hfNormalizer   `json:"normalizer"`
	Model       hfTokenizerSpec `json:"model"`
}

type hfAddedToken struct {
	ID      int64  `json:"id"`
	Content string `json:"content"`
	Special bool   `json:"special"`
}

type hfNormalizer struct {
	Type        string          `json:"type"`
	Lowercase   bool            `json:"lowercase"`
	Normalizers []*hfNormalizer `json:"normalizers"`
}

type hfTokenizerSpec struct {
	Type                    string          `json:"type"`
	ContinuingSubwordPrefix string          `json:"continuing_subword_prefix"`
	UnkToken                string          `json:"unk_token"`
	UnkID                   *int64          `json:"unk_id"`
	Vocab                   json.RawMessage `json:"vocab"`
}

// ResolveTokenizerPath locates tokenizer.json or vocab.txt next to modelPath when explicitPath is empty.
func ResolveTokenizerPath(modelPath, explicitPath string) string {
	if p := strings.TrimSpace(explicitPath); p != "" {
		return p
	}
	dir := filepath.Dir(strings.TrimSpace(modelPath))
	if dir == "" || dir == "." {
		return ""
	}
	for _, name := range []string{"tokenizer.json", "vocab.txt"} {
		cand := filepath.Join(dir, name)
		if info, err := os.Stat(cand); err == nil && !info.IsDir() {
			return cand
		}
	}
	return ""
}

// LoadTokenizer loads a HuggingFace tokenizer.json or WordPiece vocab.txt file.
func LoadTokenizer(path string) (*Tokenizer, error) {
	cleaned := strings.TrimSpace(path)
	if cleaned == "" {
		return nil, errors.New("beats: tokenizer path is empty")
	}
	if strings.EqualFold(filepath.Ext(cleaned), ".json") {
		return loadHFTokenizerJSON(cleaned)
	}
	return loadVocabTxt(cleaned)
}

func loadHFTokenizerJSON(path string) (*Tokenizer, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("beats: read tokenizer %q: %w", path, err)
	}
	var spec hfTokenizerJSON
	if err := json.Unmarshal(data, &spec); err != nil {
		return nil, fmt.Errorf("beats: parse tokenizer %q: %w", path, err)
	}
	vocab, err := parseHFVocab(spec.Model.Vocab)
	if err != nil {
		return nil, fmt.Errorf("beats: parse vocab in %q: %w", path, err)
	}
	added := make(map[string]int64, len(spec.AddedTokens))
	for _, at := range spec.AddedTokens {
		if at.Content == "" {
			continue
		}
		vocab[at.Content] = at.ID
		if at.Special {
			added[at.Content] = at.ID
		}
	}
	if len(vocab) == 0 {
		return nil, fmt.Errorf("beats: tokenizer %q has empty vocabulary", path)
	}

	tok := &Tokenizer{
		vocab:          vocab,
		addedSpecial:   added,
		lowercase:      hasLowercaseNormalizer(spec.Normalizer),
		continuePrefix: spec.Model.ContinuingSubwordPrefix,
		useMetaspace:   strings.EqualFold(spec.Model.Type, "Unigram"),
	}
	if tok.continuePrefix == "" && !tok.useMetaspace {
		tok.continuePrefix = defaultContinuePrefix
	}
	tok.resolveSpecialIDs(spec.Model.UnkToken, spec.Model.UnkID)
	return tok, nil
}

func parseHFVocab(raw json.RawMessage) (map[string]int64, error) {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return map[string]int64{}, nil
	}
	if strings.HasPrefix(trimmed, "{") {
		var obj map[string]int64
		if err := json.Unmarshal(raw, &obj); err != nil {
			return nil, err
		}
		return obj, nil
	}
	if strings.HasPrefix(trimmed, "[") {
		var rows [][]json.RawMessage
		if err := json.Unmarshal(raw, &rows); err != nil {
			return nil, err
		}
		out := make(map[string]int64, len(rows))
		for i, row := range rows {
			if len(row) < unigramEntryMinFields {
				continue
			}
			var piece string
			if err := json.Unmarshal(row[0], &piece); err != nil {
				continue
			}
			out[piece] = int64(i)
		}
		return out, nil
	}
	return nil, errors.New("unsupported vocab JSON structure")
}

func hasLowercaseNormalizer(n *hfNormalizer) bool {
	if n == nil {
		return false
	}
	if n.Lowercase || strings.EqualFold(n.Type, "Lowercase") {
		return true
	}
	return slices.ContainsFunc(n.Normalizers, hasLowercaseNormalizer)
}

func loadVocabTxt(path string) (*Tokenizer, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("beats: open vocab %q: %w", path, err)
	}
	defer func() { _ = f.Close() }()

	vocab := make(map[string]int64)
	scanner := bufio.NewScanner(f)
	var id int64
	hasUpper := false
	for scanner.Scan() {
		line := strings.TrimRight(scanner.Text(), "\r\n")
		if line != "" {
			vocab[line] = id
			if !strings.HasPrefix(line, "[") && hasUpperRune(line) {
				hasUpper = true
			}
		}
		id++
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("beats: scan vocab %q: %w", path, err)
	}
	if len(vocab) == 0 {
		return nil, fmt.Errorf("beats: vocab %q is empty", path)
	}
	tok := &Tokenizer{
		vocab:          vocab,
		addedSpecial:   make(map[string]int64),
		lowercase:      !hasUpper,
		continuePrefix: defaultContinuePrefix,
	}
	tok.resolveSpecialIDs("[UNK]", nil)
	return tok, nil
}

func hasUpperRune(s string) bool {
	for _, r := range s {
		if unicode.IsUpper(r) {
			return true
		}
	}
	return false
}

func (t *Tokenizer) resolveSpecialIDs(unkTok string, unkID *int64) {
	for _, cand := range []string{"[CLS]", "<s>"} {
		if id, ok := t.vocab[cand]; ok {
			t.clsID = id
			t.hasCLS = true
			break
		}
	}
	for _, cand := range []string{"[SEP]", "</s>"} {
		if id, ok := t.vocab[cand]; ok {
			t.sepID = id
			t.hasSEP = true
			break
		}
	}
	for _, cand := range []string{"[PAD]", "<pad>"} {
		if id, ok := t.vocab[cand]; ok {
			t.padID = id
			break
		}
	}
	if unkID != nil {
		t.unkID = *unkID
		return
	}
	cands := []string{"[UNK]", "<unk>"}
	if unkTok != "" {
		cands = append([]string{unkTok}, cands...)
	}
	for _, cand := range cands {
		if id, ok := t.vocab[cand]; ok {
			t.unkID = id
			return
		}
	}
}

// HasToken reports whether token exists verbatim in the tokenizer vocabulary.
func (t *Tokenizer) HasToken(token string) bool {
	if t == nil {
		return false
	}
	_, ok := t.vocab[token]
	return ok
}

// Encode segments text into subword IDs with exact UTF-8 byte offsets and optional
// [CLS]/[SEP] wrapper tokens, truncated to maxSeqLen.
func (t *Tokenizer) Encode(text string, maxSeqLen int) []SubwordToken {
	if t == nil {
		return nil
	}
	if maxSeqLen <= 0 {
		maxSeqLen = defaultMaxSeqLen
	}
	preTokens := preTokenizeWithOffsets(text)
	out := make([]SubwordToken, 0, min(maxSeqLen, len(preTokens)+specialBoundaryReserve))

	if t.hasCLS {
		out = append(out, SubwordToken{
			ID:        t.clsID,
			Text:      "[CLS]",
			IsSpecial: true,
		})
	}

	limit := maxSeqLen
	if t.hasSEP && limit > 1 {
		limit--
	}

	for _, pt := range preTokens {
		if len(out) >= limit {
			break
		}
		if id, ok := t.addedSpecial[pt.text]; ok {
			out = append(out, SubwordToken{
				ID:        id,
				Text:      pt.text,
				StartByte: pt.start,
				EndByte:   pt.end,
				IsSpecial: true,
			})
			continue
		}
		pieces := t.segmentWord(pt.text, pt.start, pt.end)
		for _, p := range pieces {
			if len(out) >= limit {
				break
			}
			out = append(out, p)
		}
	}

	if t.hasSEP && len(out) < maxSeqLen {
		out = append(out, SubwordToken{
			ID:        t.sepID,
			Text:      "[SEP]",
			IsSpecial: true,
		})
	}
	return out
}

type preToken struct {
	text  string
	start int
	end   int
}

func preTokenizeWithOffsets(text string) []preToken {
	var out []preToken
	i := 0
	for i < len(text) {
		r, sz := utf8.DecodeRuneInString(text[i:])
		if unicode.IsSpace(r) {
			i += sz
			continue
		}
		if r == '[' {
			if closeRel := strings.IndexByte(text[i:], ']'); closeRel > 1 && closeRel < maxSubwordChars {
				cand := text[i : i+closeRel+1]
				if isBracketSpecialToken(cand) {
					out = append(out, preToken{text: cand, start: i, end: i + closeRel + 1})
					i += closeRel + 1
					continue
				}
			}
		}
		if isPreTokenPunct(r) {
			out = append(out, preToken{text: text[i : i+sz], start: i, end: i + sz})
			i += sz
			continue
		}
		start := i
		for i < len(text) {
			nr, nsz := utf8.DecodeRuneInString(text[i:])
			if unicode.IsSpace(nr) || isPreTokenPunct(nr) {
				break
			}
			i += nsz
		}
		out = append(out, preToken{text: text[start:i], start: start, end: i})
	}
	return out
}

func isBracketSpecialToken(s string) bool {
	if len(s) < specialBoundaryReserve+1 || s[0] != '[' || s[len(s)-1] != ']' {
		return false
	}
	for _, r := range s[1 : len(s)-1] {
		if unicode.IsSpace(r) {
			return false
		}
	}
	return true
}

func isPreTokenPunct(r rune) bool {
	return unicode.IsPunct(r) || unicode.IsSymbol(r)
}

func (t *Tokenizer) segmentWord(word string, startByte, endByte int) []SubwordToken {
	if t.useMetaspace {
		return t.segmentUnigram(word, startByte, endByte)
	}
	return t.segmentWordPiece(word, startByte, endByte)
}

func (t *Tokenizer) segmentWordPiece(word string, startByte, endByte int) []SubwordToken {
	norm := word
	if t.lowercase {
		norm = strings.ToLower(word)
	}
	if len([]rune(norm)) > maxSubwordChars {
		return []SubwordToken{{ID: t.unkID, Text: norm, StartByte: startByte, EndByte: endByte}}
	}
	if id, ok := t.vocab[norm]; ok {
		return []SubwordToken{{ID: id, Text: norm, StartByte: startByte, EndByte: endByte}}
	}

	runes := []rune(norm)
	origBytes := runeByteOffsets(word)
	var out []SubwordToken
	start := 0
	for start < len(runes) {
		end := len(runes)
		matchedID := int64(0)
		matchedText := ""
		found := false
		for end > start {
			sub := string(runes[start:end])
			if start > 0 {
				sub = t.continuePrefix + sub
			}
			if id, ok := t.vocab[sub]; ok {
				matchedID = id
				matchedText = sub
				found = true
				break
			}
			end--
		}
		if !found {
			return []SubwordToken{{ID: t.unkID, Text: norm, StartByte: startByte, EndByte: endByte}}
		}
		bStart, bEnd := mapRuneRangeToBytes(origBytes, startByte, endByte, start, end)
		out = append(out, SubwordToken{
			ID:        matchedID,
			Text:      matchedText,
			StartByte: bStart,
			EndByte:   bEnd,
		})
		start = end
	}
	return out
}

func (t *Tokenizer) segmentUnigram(word string, startByte, endByte int) []SubwordToken {
	norm := word
	if t.lowercase {
		norm = strings.ToLower(word)
	}
	if id, ok := t.vocab[metaspacePrefix+norm]; ok {
		return []SubwordToken{{ID: id, Text: metaspacePrefix + norm, StartByte: startByte, EndByte: endByte}}
	}
	if id, ok := t.vocab[norm]; ok {
		return []SubwordToken{{ID: id, Text: norm, StartByte: startByte, EndByte: endByte}}
	}

	runes := []rune(norm)
	origBytes := runeByteOffsets(word)
	var out []SubwordToken
	start := 0
	for start < len(runes) {
		end := len(runes)
		matchedID := int64(0)
		matchedText := ""
		found := false
		for end > start {
			sub := string(runes[start:end])
			if start == 0 {
				if id, ok := t.vocab[metaspacePrefix+sub]; ok {
					matchedID = id
					matchedText = metaspacePrefix + sub
					found = true
					break
				}
			}
			if id, ok := t.vocab[sub]; ok {
				matchedID = id
				matchedText = sub
				found = true
				break
			}
			end--
		}
		if !found {
			return []SubwordToken{{ID: t.unkID, Text: norm, StartByte: startByte, EndByte: endByte}}
		}
		bStart, bEnd := mapRuneRangeToBytes(origBytes, startByte, endByte, start, end)
		out = append(out, SubwordToken{
			ID:        matchedID,
			Text:      matchedText,
			StartByte: bStart,
			EndByte:   bEnd,
		})
		start = end
	}
	return out
}

func runeByteOffsets(s string) []int {
	offsets := make([]int, 0, utf8.RuneCountInString(s)+1)
	for i := range s {
		offsets = append(offsets, i)
	}
	offsets = append(offsets, len(s))
	return offsets
}

func mapRuneRangeToBytes(origOffsets []int, baseStart, baseEnd, rStart, rEnd int) (int, int) {
	if rStart >= 0 && rEnd < len(origOffsets) && rStart < rEnd {
		return baseStart + origOffsets[rStart], baseStart + origOffsets[rEnd]
	}
	return baseStart, baseEnd
}
