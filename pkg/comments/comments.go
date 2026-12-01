package comments

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math/bits"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/cespare/xxhash/v2"
	"github.com/google/uuid"

	"github.com/darkliquid/novel/pkg/core"
	"github.com/darkliquid/novel/pkg/snapshot"
	"github.com/darkliquid/novel/pkg/storage"
)

const (
	filePerm           = 0o640
	contextWindow      = 32
	simHashBits        = 64
	maxSimHamming      = 14
	defaultCommentKind = "comment"
)

// LoadComments reads all editorial comments/todos from comments/comments.jsonl.
func LoadComments(proj *storage.Project) ([]core.Comment, error) {
	path := filepath.Join(proj.Root, "comments", "comments.jsonl")
	raw, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, fmt.Errorf("comments: read comments: %w", err)
	}
	var out []core.Comment
	sc := bufio.NewScanner(bytes.NewReader(raw))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var c core.Comment
		if uErr := json.Unmarshal([]byte(line), &c); uErr != nil {
			return nil, fmt.Errorf("comments: parse line: %w", uErr)
		}
		out = append(out, c)
	}
	if err := sc.Err(); err != nil {
		return nil, fmt.Errorf("comments: scan: %w", err)
	}
	return out, nil
}

// SaveComments atomically persists sanitized comments/comments.jsonl.
func SaveComments(proj *storage.Project, items []core.Comment) error {
	var buf bytes.Buffer
	for _, c := range items {
		c = sanitizeComment(c)
		b, err := json.Marshal(c)
		if err != nil {
			return fmt.Errorf("comments: marshal: %w", err)
		}
		buf.Write(b)
		buf.WriteByte('\n')
	}
	return storage.WriteFileAtomic(filepath.Join(proj.Root, "comments", "comments.jsonl"), buf.Bytes(), filePerm)
}

func sanitizeComment(c core.Comment) core.Comment {
	c.Author, _ = storage.SanitizeText(c.Author)
	c.Body, _ = storage.SanitizeText(c.Body)
	c.Quote, _ = storage.SanitizeText(c.Quote)
	c.Prefix, _ = storage.SanitizeText(c.Prefix)
	c.Suffix, _ = storage.SanitizeText(c.Suffix)
	c.SuggestedReplace, _ = storage.SanitizeText(c.SuggestedReplace)
	return c
}

// AddComment creates a new todo/comment anchored to any structural scope.
func AddComment(proj *storage.Project, c core.Comment) (core.Comment, error) {
	c = sanitizeComment(c)
	if strings.TrimSpace(c.Body) == "" {
		return core.Comment{}, errors.New("comments: body is required")
	}
	switch {
	case c.Scope != "":
	case c.Quote != "":
		c.Scope = core.ScopeSpan
	case c.TargetID != "":
		c.Scope = core.ScopeScene
	default:
		c.Scope = core.ScopeBook
	}
	if c.Kind == "" {
		c.Kind = defaultCommentKind
	}
	if c.Author == "" {
		c.Author = "human"
	}
	if c.Status == "" {
		c.Status = core.CommentOpen
	}
	if c.ID == "" {
		c.ID = "cmt-" + strings.ReplaceAll(uuid.NewString(), "-", "")[:8]
	}
	c.CreatedAt = time.Now().UTC()

	if c.Quote != "" {
		c.SimHash = SimHashText(c.Quote)
		if c.Prefix == "" && c.Suffix == "" && c.TargetID != "" {
			populateAnchorContext(proj, &c)
		}
	}

	existing, err := LoadComments(proj)
	if err != nil {
		return core.Comment{}, err
	}
	existing = append(existing, c)
	if err := SaveComments(proj, existing); err != nil {
		return core.Comment{}, err
	}
	return c, nil
}

// ResolveComment updates a comment's status (default resolved).
func ResolveComment(proj *storage.Project, id string, status core.CommentStatus) (core.Comment, error) {
	if status == "" {
		status = core.CommentResolved
	}
	items, err := LoadComments(proj)
	if err != nil {
		return core.Comment{}, err
	}
	var updated core.Comment
	found := false
	now := time.Now().UTC()
	for i := range items {
		if items[i].ID == id {
			items[i].Status = status
			if status == core.CommentResolved || status == core.CommentWontFix {
				items[i].ResolvedAt = &now
			} else {
				items[i].ResolvedAt = nil
			}
			updated = items[i]
			found = true
			break
		}
	}
	if !found {
		return core.Comment{}, fmt.Errorf("comments: %q not found", id)
	}
	if err := SaveComments(proj, items); err != nil {
		return core.Comment{}, err
	}
	return updated, nil
}

// FilterComments lists comments filtered by scope, targetID, status, or kind.
func FilterComments(
	items []core.Comment,
	scope core.CommentScope,
	targetID string,
	status core.CommentStatus,
	kind string,
) []core.Comment {
	var out []core.Comment
	for _, c := range items {
		if scope != "" && c.Scope != scope {
			continue
		}
		if targetID != "" && c.TargetID != targetID && !strings.HasPrefix(c.TargetID, targetID+"#") {
			continue
		}
		if status != "" && c.Status != status {
			continue
		}
		if kind != "" && c.Kind != kind {
			continue
		}
		out = append(out, c)
	}
	return out
}

// ReanchorChapterComments updates paragraph/sentence indices for comments
// anchored in chapterID after prose edits, marking missing passages as orphaned.
func ReanchorChapterComments(items []core.Comment, ch core.Chapter) (int, int) {
	updated, orphaned := 0, 0
	for i := range items {
		c := &items[i]
		if c.Status == core.CommentResolved || c.Status == core.CommentWontFix {
			continue
		}
		if c.TargetID != ch.ID && !strings.HasPrefix(c.TargetID, ch.ID+"#") {
			continue
		}
		if c.Quote == "" {
			continue
		}
		if reanchorOne(c, ch) {
			updated++
		} else {
			c.Status = core.CommentOrphaned
			orphaned++
		}
	}
	return updated, orphaned
}

// ApplySuggestion applies a comment's SuggestedReplace directly into the target
// chapter (saving a pre-edit version first) and marks the comment resolved.
func ApplySuggestion(proj *storage.Project, commentID string) (core.Comment, error) {
	items, err := LoadComments(proj)
	if err != nil {
		return core.Comment{}, err
	}
	target := findCommentByID(items, commentID)
	if target == nil {
		return core.Comment{}, fmt.Errorf("comments: %q not found", commentID)
	}
	if target.Quote == "" || target.SuggestedReplace == "" {
		return core.Comment{}, errors.New("comments: comment lacks both quote and suggestedReplacement")
	}

	chID, _, _ := strings.Cut(target.TargetID, "#")
	resolvedID, chNum, err := proj.ResolveChapter(chID)
	if err != nil {
		return core.Comment{}, err
	}
	ch, err := proj.LoadChapter(resolvedID, chNum)
	if err != nil {
		return core.Comment{}, err
	}

	if !replaceCommentQuoteInChapter(proj, &ch, target) {
		return core.Comment{}, fmt.Errorf("comments: quote %q not found in chapter %s", target.Quote, resolvedID)
	}
	if _, err := proj.SaveChapter(ch.ID, ch.Scenes); err != nil {
		return core.Comment{}, err
	}
	_, _ = proj.RecalcWordCount()

	now := time.Now().UTC()
	target.Status = core.CommentResolved
	target.ResolvedAt = &now
	out := *target
	if err := SaveComments(proj, items); err != nil {
		return core.Comment{}, err
	}
	return out, nil
}

func findCommentByID(items []core.Comment, id string) *core.Comment {
	for i := range items {
		if items[i].ID == id {
			return &items[i]
		}
	}
	return nil
}

func replaceCommentQuoteInChapter(proj *storage.Project, ch *core.Chapter, target *core.Comment) bool {
	for sIdx := range ch.Scenes {
		for pIdx := range ch.Scenes[sIdx].Paragraphs {
			p := &ch.Scenes[sIdx].Paragraphs[pIdx]
			if !strings.Contains(p.PlainText, target.Quote) {
				continue
			}
			if _, vErr := snapshot.SaveChapterVersion(proj, ch.ID, "apply-"+target.ID); vErr != nil {
				return false
			}
			newPlain := strings.Replace(p.PlainText, target.Quote, target.SuggestedReplace, 1)
			if strings.Contains(p.HTML, target.Quote) {
				p.HTML = strings.Replace(p.HTML, target.Quote, target.SuggestedReplace, 1)
			} else {
				p.HTML = "<p>" + newPlain + "</p>"
			}
			p.PlainText = newPlain
			return true
		}
	}
	return false
}

// SimHashText computes a 64-bit token-shingle SimHash for resilient fuzzy matching.
func SimHashText(text string) uint64 {
	var counts [simHashBits]int
	tokens := tokenize(text)
	if len(tokens) == 0 {
		return 0
	}
	for i := range tokens {
		shingle := tokens[i]
		if i+1 < len(tokens) {
			shingle += " " + tokens[i+1]
		}
		h := xxhash.Sum64String(shingle)
		for b := range simHashBits {
			if (h>>b)&1 == 1 {
				counts[b]++
			} else {
				counts[b]--
			}
		}
	}
	var fp uint64
	for b := range simHashBits {
		if counts[b] > 0 {
			fp |= 1 << b
		}
	}
	return fp
}

func reanchorOne(c *core.Comment, ch core.Chapter) bool {
	if reanchorExactContext(c, ch) || reanchorExactQuote(c, ch) {
		return true
	}
	return reanchorFuzzySimHash(c, ch)
}

func reanchorExactContext(c *core.Comment, ch core.Chapter) bool {
	if c.Prefix == "" && c.Suffix == "" {
		return false
	}
	for _, sc := range ch.Scenes {
		for _, p := range sc.Paragraphs {
			idx := strings.Index(p.PlainText, c.Quote)
			if idx < 0 {
				continue
			}
			pref := slicePrefix(p.PlainText, idx, contextWindow)
			suff := sliceSuffix(p.PlainText, idx+len(c.Quote), contextWindow)
			if matchesContext(pref, c.Prefix) && matchesContext(suff, c.Suffix) {
				c.SceneNum = sc.GlobalNum
				c.ParagraphIdx = p.Index
				return true
			}
		}
	}
	return false
}

func matchesContext(actual, expected string) bool {
	return expected == "" || strings.Contains(actual, expected) || strings.Contains(expected, actual)
}

func reanchorExactQuote(c *core.Comment, ch core.Chapter) bool {
	for _, sc := range ch.Scenes {
		for _, p := range sc.Paragraphs {
			if strings.Contains(p.PlainText, c.Quote) {
				c.SceneNum = sc.GlobalNum
				c.ParagraphIdx = p.Index
				return true
			}
		}
	}
	return false
}

func reanchorFuzzySimHash(c *core.Comment, ch core.Chapter) bool {
	targetHash := c.SimHash
	if targetHash == 0 {
		targetHash = SimHashText(c.Quote)
	}
	bestDist := maxSimHamming + 1
	bestScene, bestPara := 0, 0
	for _, sc := range ch.Scenes {
		for _, p := range sc.Paragraphs {
			for _, sent := range splitSentencesSimple(p.PlainText) {
				d := bits.OnesCount64(targetHash ^ SimHashText(sent))
				if d < bestDist {
					bestDist = d
					bestScene = sc.GlobalNum
					bestPara = p.Index
				}
			}
		}
	}
	if bestDist <= maxSimHamming {
		c.SceneNum = bestScene
		c.ParagraphIdx = bestPara
		return true
	}
	return false
}

func populateAnchorContext(proj *storage.Project, c *core.Comment) {
	chID, _, _ := strings.Cut(c.TargetID, "#")
	resolvedID, chNum, err := proj.ResolveChapter(chID)
	if err != nil {
		return
	}
	ch, err := proj.LoadChapter(resolvedID, chNum)
	if err != nil {
		return
	}
	for _, sc := range ch.Scenes {
		for _, p := range sc.Paragraphs {
			if idx := strings.Index(p.PlainText, c.Quote); idx >= 0 {
				c.Prefix = slicePrefix(p.PlainText, idx, contextWindow)
				c.Suffix = sliceSuffix(p.PlainText, idx+len(c.Quote), contextWindow)
				c.ParagraphIdx = p.Index
				return
			}
		}
	}
}

func slicePrefix(s string, idx, n int) string {
	r := []rune(s[:idx])
	if len(r) > n {
		r = r[len(r)-n:]
	}
	return string(r)
}

func sliceSuffix(s string, idx, n int) string {
	r := []rune(s[idx:])
	if len(r) > n {
		r = r[:n]
	}
	return string(r)
}

func splitSentencesSimple(s string) []string {
	var out []string
	var cur strings.Builder
	for _, r := range s {
		cur.WriteRune(r)
		if r == '.' || r == '!' || r == '?' {
			part := strings.TrimSpace(cur.String())
			if part != "" {
				out = append(out, part)
			}
			cur.Reset()
		}
	}
	if rem := strings.TrimSpace(cur.String()); rem != "" {
		out = append(out, rem)
	}
	return out
}

func tokenize(s string) []string {
	return strings.FieldsFunc(strings.ToLower(s), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
}

// Ensure slices import is used cleanly when sorting comments if needed.
var _ = slices.Sort[[]string]
