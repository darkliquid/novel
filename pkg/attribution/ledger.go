package attribution

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/cespare/xxhash/v2"
	"github.com/google/uuid"

	"github.com/darkliquid/novel-mcp/pkg/core"
	"github.com/darkliquid/novel-mcp/pkg/storage"
)

const (
	attrDirPerm      = 0o750
	attrFilePerm     = 0o600
	shingleSizeWords = 4
	deviceIDHexLen   = 6
)

var (
	sentenceBoundaryRe = regexp.MustCompile(`[.!?…]+(?:\s+|$)`)
	attrWordRe         = regexp.MustCompile(`[A-Za-z0-9]+(?:['’][A-Za-z0-9]+)*`)
)

// Mode records how a contribution entered the project.
type Mode string

const (
	ModeAI            Mode = "ai"
	ModeHuman         Mode = "human"
	ModeHumanAccepted Mode = "human_accepted"
)

// SentenceClass classifies a sentence into pure human, unedited AI, or human-edited AI.
type SentenceClass string

const (
	ClassHuman         SentenceClass = "human"
	ClassAI            SentenceClass = "ai"
	ClassHumanEditedAI SentenceClass = "human_edited_ai"
)

// Entry represents a single sentence attribution fact in attribution/<author>.<device>.jsonl.
type Entry struct {
	Timestamp    string   `json:"ts"`
	Author       string   `json:"author"`
	DeviceID     string   `json:"deviceId"`
	Mode         Mode     `json:"mode"`
	Actor        string   `json:"actor,omitempty"`
	TargetID     string   `json:"targetId"`
	SentenceHash string   `json:"sentenceHash"`
	Shingles     []uint64 `json:"shingles,omitempty"`
	Words        int      `json:"words"`
}

// ResolveAuthor resolves the active contributor name in precedence order:
// explicit flag override > NOVEL_AUTHOR > layered config (.novel.json / global config.json) > book.json > "author".
func ResolveAuthor(proj *storage.Project, override string) string {
	if a := strings.TrimSpace(override); a != "" {
		return a
	}
	if a := strings.TrimSpace(os.Getenv("NOVEL_AUTHOR")); a != "" {
		return a
	}
	if proj != nil {
		if a := proj.Config.EffectiveAuthor(); a != "" {
			return a
		}
		if a := strings.TrimSpace(proj.Manifest.Author); a != "" {
			return a
		}
	} else if cfg, _, err := storage.LoadLayeredConfig("", ""); err == nil {
		if a := cfg.EffectiveAuthor(); a != "" {
			return a
		}
	}
	return "author"
}

// ResolveDeviceID returns a persistent 6-hex-char device identifier stored in
// the OS user config directory (or projRoot/.novel/device-id in restricted sandboxes).
func ResolveDeviceID(projRoot string) string {
	if cfgDir, err := os.UserConfigDir(); err == nil && cfgDir != "" {
		legacy := filepath.Join(cfgDir, "novel-mcp", "device-id")
		if raw, rErr := os.ReadFile(legacy); rErr == nil {
			if id := strings.TrimSpace(string(raw)); len(id) >= deviceIDHexLen {
				return id[:deviceIDHexLen]
			}
		}
		path := filepath.Join(cfgDir, "novel", "device-id")
		if id, ok := readOrCreateDeviceID(path); ok {
			return id
		}
	}
	fallback := filepath.Join(projRoot, ".novel", "device-id")
	if id, ok := readOrCreateDeviceID(fallback); ok {
		return id
	}
	return strings.ReplaceAll(uuid.NewString(), "-", "")[:deviceIDHexLen]
}

func readOrCreateDeviceID(path string) (string, bool) {
	if raw, err := os.ReadFile(path); err == nil {
		id := strings.TrimSpace(string(raw))
		if len(id) >= deviceIDHexLen {
			return id[:deviceIDHexLen], true
		}
	}
	id := strings.ReplaceAll(uuid.NewString(), "-", "")[:deviceIDHexLen]
	if err := storage.WriteFileAtomic(path, []byte(id+"\n"), attrFilePerm); err != nil {
		return "", false
	}
	return id, true
}

// ShardPath returns the per-(author, device) JSONL ledger path under root.
func ShardPath(root, author, deviceID string) string {
	slug := storage.Slugify(author)
	if slug == "" {
		slug = "author"
	}
	return filepath.Join(root, "attribution", fmt.Sprintf("%s.%s.jsonl", slug, deviceID))
}

// RecordDiff diffs afterPlain against beforePlain by normalized sentence hash and
// appends new/changed sentences to the author's device-sharded attribution ledger.
func RecordDiff(
	proj *storage.Project,
	targetID, beforePlain, afterPlain, author, actor string,
	mode Mode,
) (int, error) {
	author = ResolveAuthor(proj, author)
	if mode == "" {
		mode = ModeAI
	}
	beforeSet := make(map[string]bool)
	for _, s := range SplitSentences(beforePlain) {
		beforeSet[SentenceDigest(s)] = true
	}

	var toAppend []Entry
	now := time.Now().UTC().Format(time.RFC3339Nano)
	devID := ResolveDeviceID(proj.Root)

	for _, s := range SplitSentences(afterPlain) {
		hash := SentenceDigest(s)
		if hash == "" || beforeSet[hash] {
			continue
		}
		words := CountWords(s)
		if words == 0 {
			continue
		}
		toAppend = append(toAppend, Entry{
			Timestamp:    now,
			Author:       author,
			DeviceID:     devID,
			Mode:         mode,
			Actor:        actor,
			TargetID:     targetID,
			SentenceHash: hash,
			Shingles:     SentenceShingles(s),
			Words:        words,
		})
	}
	if len(toAppend) == 0 {
		return 0, nil
	}

	ledgerRoot := proj.Root
	if strings.HasPrefix(targetID, "note:") {
		ledgerRoot = proj.BibleRoot()
	}
	return len(toAppend), appendEntriesToShard(ShardPath(ledgerRoot, author, devID), toAppend)
}

func appendEntriesToShard(shardPath string, entries []Entry) error {
	if err := os.MkdirAll(filepath.Dir(shardPath), attrDirPerm); err != nil {
		return fmt.Errorf("attribution: mkdir %q: %w", filepath.Dir(shardPath), err)
	}
	f, err := os.OpenFile(shardPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, attrFilePerm)
	if err != nil {
		return fmt.Errorf("attribution: open shard %q: %w", shardPath, err)
	}
	defer func() { _ = f.Close() }()

	var buf bytes.Buffer
	for _, e := range entries {
		line, mErr := json.Marshal(e)
		if mErr != nil {
			return fmt.Errorf("attribution: marshal entry: %w", mErr)
		}
		buf.Write(line)
		buf.WriteByte('\n')
	}
	if _, err := f.Write(buf.Bytes()); err != nil {
		return fmt.Errorf("attribution: append shard: %w", err)
	}
	return f.Sync()
}

// Index holds the merged CRDT view across all attribution/*.jsonl shards.
type Index struct {
	BySentence map[string]Entry
	AIEntries  []Entry
}

// LoadIndex globs attribution/*.jsonl across proj.BibleRoots() and builds a merged Index.
func LoadIndex(proj *storage.Project) (*Index, error) {
	idx := &Index{
		BySentence: make(map[string]Entry),
	}
	for _, root := range proj.BibleRoots() {
		dir := filepath.Join(root, "attribution")
		entries, err := readAttributionDir(dir)
		if err != nil {
			return nil, err
		}
		for _, e := range entries {
			prev, exists := idx.BySentence[e.SentenceHash]
			if !exists || e.Timestamp >= prev.Timestamp {
				idx.BySentence[e.SentenceHash] = e
			}
			if e.Mode == ModeAI && len(e.Shingles) > 0 {
				idx.AIEntries = append(idx.AIEntries, e)
			}
		}
	}
	return idx, nil
}

func readAttributionDir(dir string) ([]Entry, error) {
	dirEntries, err := os.ReadDir(dir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, fmt.Errorf("attribution: read dir %q: %w", dir, err)
	}
	var out []Entry
	for _, de := range dirEntries {
		if de.IsDir() || !strings.HasSuffix(de.Name(), ".jsonl") {
			continue
		}
		shard, sErr := ReadShardFile(filepath.Join(dir, de.Name()))
		if sErr != nil {
			return nil, sErr
		}
		out = append(out, shard...)
	}
	return out, nil
}

// ReadShardFile parses one JSONL attribution shard file.
func ReadShardFile(path string) ([]Entry, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, fmt.Errorf("attribution: read shard %q: %w", path, err)
	}
	var out []Entry
	sc := bufio.NewScanner(bytes.NewReader(raw))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var e Entry
		if uErr := json.Unmarshal([]byte(line), &e); uErr != nil {
			continue
		}
		out = append(out, e)
	}
	return out, sc.Err()
}

// MergeShardFiles merges two attribution JSONL files by deduplicating on
// (SentenceHash, Mode, Author, Timestamp) and returns sorted JSONL bytes.
func MergeShardFiles(aBytes, bBytes []byte) []byte {
	seen := make(map[string]Entry)
	collect := func(raw []byte) {
		sc := bufio.NewScanner(bytes.NewReader(raw))
		for sc.Scan() {
			line := strings.TrimSpace(sc.Text())
			if line == "" {
				continue
			}
			var e Entry
			if err := json.Unmarshal([]byte(line), &e); err != nil {
				continue
			}
			key := fmt.Sprintf("%s|%s|%s|%s", e.SentenceHash, e.Mode, e.Author, e.Timestamp)
			seen[key] = e
		}
	}
	collect(aBytes)
	collect(bBytes)

	list := make([]Entry, 0, len(seen))
	for _, e := range seen {
		list = append(list, e)
	}
	slices.SortFunc(list, func(a, b Entry) int {
		if a.Timestamp != b.Timestamp {
			return strings.Compare(a.Timestamp, b.Timestamp)
		}
		return strings.Compare(a.SentenceHash, b.SentenceHash)
	})

	var buf bytes.Buffer
	for _, e := range list {
		raw, err := json.Marshal(e)
		if err != nil {
			continue
		}
		buf.Write(raw)
		buf.WriteByte('\n')
	}
	return buf.Bytes()
}

// SplitSentences splits plain prose into trimmed non-empty sentences.
func SplitSentences(plain string) []string {
	var out []string
	for para := range strings.SplitSeq(strings.ReplaceAll(plain, "\r\n", "\n"), "\n\n") {
		single := strings.Join(strings.Fields(para), " ")
		if single == "" {
			continue
		}
		for _, part := range sentenceBoundaryRe.Split(single, -1) {
			pt := strings.TrimSpace(part)
			if pt != "" && attrWordRe.MatchString(pt) {
				out = append(out, pt)
			}
		}
	}
	return out
}

// CountWords counts lexical words in text.
func CountWords(text string) int {
	return len(attrWordRe.FindAllString(text, -1))
}

// SentenceDigest returns a canonical xxhash64 hex digest for a normalized sentence.
func SentenceDigest(sentence string) string {
	tokens := normalizedWords(sentence)
	if len(tokens) == 0 {
		return ""
	}
	norm := strings.Join(tokens, " ")
	return fmt.Sprintf("%016x", xxhash.Sum64String(norm))
}

// SentenceShingles extracts unique 4-word shingle hashes from a sentence for
// partial human-edited-AI overlap matching.
func SentenceShingles(sentence string) []uint64 {
	tokens := normalizedWords(sentence)
	if len(tokens) < shingleSizeWords {
		return nil
	}
	seen := make(map[uint64]bool, len(tokens))
	var out []uint64
	for i := 0; i+shingleSizeWords <= len(tokens); i++ {
		h := xxhash.Sum64String(strings.Join(tokens[i:i+shingleSizeWords], " "))
		if !seen[h] {
			seen[h] = true
			out = append(out, h)
		}
	}
	return out
}

func normalizedWords(s string) []string {
	raw := attrWordRe.FindAllString(strings.ToLower(s), -1)
	return raw
}

// NoteTargetID returns the canonical ledger target ID for a Story Bible note.
func NoteTargetID(noteID string) string {
	return "note:" + noteID
}

// NotePlainText extracts trimmed plain text for note attribution scanning.
func NotePlainText(n core.Note) string {
	return strings.TrimSpace(n.Body)
}
