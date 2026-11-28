package comments

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/darkliquid/novel-mcp/pkg/core"
	"github.com/darkliquid/novel-mcp/pkg/storage"
)

// ReviewTagItem represents a resolved quick-review paragraph tag returned by queries and MCP tools.
type ReviewTagItem struct {
	CommentID     string             `json:"commentId"`
	Tag           core.ReviewTag     `json:"tag"`
	Description   string             `json:"description"`
	Note          string             `json:"note,omitempty"`
	Author        string             `json:"author"`
	Status        core.CommentStatus `json:"status"`
	ChapterID     string             `json:"chapterId"`
	ChapterNum    int                `json:"chapterNum"`
	SceneID       string             `json:"sceneId"`
	SceneNum      int                `json:"sceneNum"`
	SceneInChap   int                `json:"sceneInChapter"`
	ParagraphIdx  int                `json:"paragraphIndex"`
	ParagraphText string             `json:"paragraphText"`
}

// OrderedReviewTags returns the canonical display order for quick-review tags.
func OrderedReviewTags() []core.ReviewTag {
	return []core.ReviewTag{
		core.ReviewTagSlow,
		core.ReviewTagConfusing,
		core.ReviewTagClunky,
	}
}

// ParseReviewTag validates and normalizes a review tag name (SLOW, CONFUSING, CLUNKY).
func ParseReviewTag(raw string) (core.ReviewTag, error) {
	switch strings.ToUpper(strings.TrimSpace(raw)) {
	case string(core.ReviewTagSlow):
		return core.ReviewTagSlow, nil
	case string(core.ReviewTagConfusing):
		return core.ReviewTagConfusing, nil
	case string(core.ReviewTagClunky):
		return core.ReviewTagClunky, nil
	default:
		return "", fmt.Errorf("comments: unknown review tag %q (want SLOW|CONFUSING|CLUNKY)", raw)
	}
}

// ReviewTagDescription returns the canonical editorial guideline for tag.
func ReviewTagDescription(tag core.ReviewTag) string {
	switch tag {
	case core.ReviewTagSlow:
		return "any place where your eyes start skimming"
	case core.ReviewTagConfusing:
		return "any physical action or room layout you couldn't picture instantly"
	case core.ReviewTagClunky:
		return "any line of dialogue or phrasing that doesn't sound like you"
	default:
		return ""
	}
}

// CommentReviewTag reports whether c is a quick-review paragraph tag and returns its normalized tag.
func CommentReviewTag(c core.Comment) (core.ReviewTag, bool) {
	if c.Kind != core.KindReviewTag {
		return "", false
	}
	if tag, err := ParseReviewTag(string(c.Tag)); err == nil {
		return tag, true
	}
	return "", false
}

// SetReviewTag assigns tag to paragraphIdx in sceneRef (updating any open duplicate on that paragraph).
func SetReviewTag(
	proj *storage.Project,
	sceneRef string,
	paraIdx int,
	tag core.ReviewTag,
	author, note string,
) (core.Comment, error) {
	normTag, err := ParseReviewTag(string(tag))
	if err != nil {
		return core.Comment{}, err
	}
	sc, p, err := resolveSceneParagraph(proj, sceneRef, paraIdx)
	if err != nil {
		return core.Comment{}, err
	}
	items, err := LoadComments(proj)
	if err != nil {
		return core.Comment{}, err
	}
	body := strings.TrimSpace(note)
	if body == "" {
		body = string(normTag) + ": " + ReviewTagDescription(normTag)
	}
	for i := range items {
		if commentMatchesReviewTag(&items[i], sc.ID, paraIdx, p.PlainText, normTag) {
			items[i].ParagraphIdx = paraIdx
			items[i].Quote = p.PlainText
			items[i].SimHash = SimHashText(p.PlainText)
			items[i].Body = body
			if strings.TrimSpace(author) != "" {
				items[i].Author = author
			}
			updated := items[i]
			if sErr := SaveComments(proj, items); sErr != nil {
				return core.Comment{}, sErr
			}
			return updated, nil
		}
	}
	if strings.TrimSpace(author) == "" {
		author = "human"
	}
	return AddComment(proj, core.Comment{
		Scope:        core.ScopeParagraph,
		TargetID:     sc.ID,
		SceneNum:     sc.GlobalNum,
		ParagraphIdx: paraIdx,
		Quote:        p.PlainText,
		Kind:         core.KindReviewTag,
		Tag:          normTag,
		Author:       author,
		Body:         body,
	})
}

// ToggleReviewTag adds tag on the addressed paragraph if absent, or resolves it if already present.
// The bool result reports whether tag is now active (true) or removed (false).
func ToggleReviewTag(
	proj *storage.Project,
	sceneRef string,
	paraIdx int,
	tag core.ReviewTag,
	author string,
) (core.Comment, bool, error) {
	normTag, err := ParseReviewTag(string(tag))
	if err != nil {
		return core.Comment{}, false, err
	}
	sc, p, err := resolveSceneParagraph(proj, sceneRef, paraIdx)
	if err != nil {
		return core.Comment{}, false, err
	}
	items, err := LoadComments(proj)
	if err != nil {
		return core.Comment{}, false, err
	}
	now := time.Now().UTC()
	for i := range items {
		if commentMatchesReviewTag(&items[i], sc.ID, paraIdx, p.PlainText, normTag) {
			items[i].Status = core.CommentResolved
			items[i].ResolvedAt = &now
			resolved := items[i]
			if sErr := SaveComments(proj, items); sErr != nil {
				return core.Comment{}, false, sErr
			}
			return resolved, false, nil
		}
	}
	created, err := SetReviewTag(proj, sceneRef, paraIdx, normTag, author, "")
	if err != nil {
		return core.Comment{}, false, err
	}
	return created, true, nil
}

// ClearParagraphReviewTags resolves open quick-review tags on (sceneRef, paraIdx), optionally filtered by tag.
func ClearParagraphReviewTags(
	proj *storage.Project,
	sceneRef string,
	paraIdx int,
	filterTag core.ReviewTag,
) (int, error) {
	sc, p, err := resolveSceneParagraph(proj, sceneRef, paraIdx)
	if err != nil {
		return 0, err
	}
	items, err := LoadComments(proj)
	if err != nil {
		return 0, err
	}
	now := time.Now().UTC()
	cleared := 0
	for i := range items {
		tag, ok := CommentReviewTag(items[i])
		if !ok || items[i].Status != core.CommentOpen {
			continue
		}
		if filterTag != "" && tag != filterTag {
			continue
		}
		if commentMatchesScenePara(&items[i], sc.ID, paraIdx, p.PlainText) {
			items[i].Status = core.CommentResolved
			items[i].ResolvedAt = &now
			cleared++
		}
	}
	if cleared > 0 {
		if err := SaveComments(proj, items); err != nil {
			return 0, err
		}
	}
	return cleared, nil
}

// ParagraphReviewTags returns deduplicated, canonically ordered open review tags on paragraphIdx in sc.
func ParagraphReviewTags(items []core.Comment, sc core.Scene, paraIdx int) []core.ReviewTag {
	if paraIdx < 0 || paraIdx >= len(sc.Paragraphs) {
		return nil
	}
	plain := sc.Paragraphs[paraIdx].PlainText
	present := make(map[core.ReviewTag]bool)
	for i := range items {
		if items[i].Status != core.CommentOpen {
			continue
		}
		tag, ok := CommentReviewTag(items[i])
		if !ok {
			continue
		}
		if commentMatchesScenePara(&items[i], sc.ID, paraIdx, plain) {
			present[tag] = true
		}
	}
	if len(present) == 0 {
		return nil
	}
	var out []core.ReviewTag
	for _, candidate := range OrderedReviewTags() {
		if present[candidate] {
			out = append(out, candidate)
		}
	}
	return out
}

// ListReviewTags returns quick-review tags across the project along with per-tag counts.
func ListReviewTags(
	proj *storage.Project,
	chapterRef, sceneRef string,
	filterTag core.ReviewTag,
	includeResolved bool,
) ([]ReviewTagItem, map[string]int, error) {
	counts := make(map[string]int)
	if proj == nil {
		return nil, counts, nil
	}
	targetChID, targetScID, err := resolveTagFilters(proj, chapterRef, sceneRef)
	if err != nil {
		return nil, counts, err
	}
	chapters, err := proj.LoadAllChapters()
	if err != nil {
		return nil, counts, err
	}
	allComments, err := LoadComments(proj)
	if err != nil {
		return nil, counts, err
	}
	var out []ReviewTagItem
	for _, c := range allComments {
		tag, ok := CommentReviewTag(c)
		if !ok || (!includeResolved && c.Status != core.CommentOpen) {
			continue
		}
		if filterTag != "" && tag != filterTag {
			continue
		}
		item, matched := matchReviewTagToScene(chapters, c, tag, targetChID, targetScID)
		if !matched {
			continue
		}
		counts[string(tag)]++
		out = append(out, item)
	}
	return out, counts, nil
}

func resolveTagFilters(proj *storage.Project, chapterRef, sceneRef string) (string, string, error) {
	var targetChID, targetScID string
	if strings.TrimSpace(sceneRef) != "" {
		ch, sc, err := proj.ResolveScene(sceneRef)
		if err != nil {
			return "", "", err
		}
		targetChID, targetScID = ch.ID, sc.ID
	} else if strings.TrimSpace(chapterRef) != "" {
		chID, _, err := proj.ResolveChapter(chapterRef)
		if err != nil {
			return "", "", err
		}
		targetChID = chID
	}
	return targetChID, targetScID, nil
}

func matchReviewTagToScene(
	chapters []core.Chapter,
	c core.Comment,
	tag core.ReviewTag,
	targetChID, targetScID string,
) (ReviewTagItem, bool) {
	for _, ch := range chapters {
		if targetChID != "" && ch.ID != targetChID {
			continue
		}
		for _, sc := range ch.Scenes {
			if targetScID != "" && sc.ID != targetScID {
				continue
			}
			if c.TargetID != sc.ID && c.TargetID != ch.ID && c.SceneNum != sc.GlobalNum {
				continue
			}
			pIdx := resolveCommentParaIdx(c, sc)
			if pIdx < 0 || pIdx >= len(sc.Paragraphs) {
				continue
			}
			return ReviewTagItem{
				CommentID:     c.ID,
				Tag:           tag,
				Description:   ReviewTagDescription(tag),
				Note:          c.Body,
				Author:        c.Author,
				Status:        c.Status,
				ChapterID:     ch.ID,
				ChapterNum:    ch.Number,
				SceneID:       sc.ID,
				SceneNum:      sc.GlobalNum,
				SceneInChap:   sc.SceneInChap,
				ParagraphIdx:  pIdx,
				ParagraphText: sc.Paragraphs[pIdx].PlainText,
			}, true
		}
	}
	return ReviewTagItem{}, false
}

func resolveCommentParaIdx(c core.Comment, sc core.Scene) int {
	if c.Quote != "" {
		for _, p := range sc.Paragraphs {
			if p.PlainText == c.Quote || strings.Contains(p.PlainText, c.Quote) {
				return p.Index
			}
		}
	}
	if c.ParagraphIdx >= 0 && c.ParagraphIdx < len(sc.Paragraphs) {
		return c.ParagraphIdx
	}
	return -1
}

func resolveSceneParagraph(
	proj *storage.Project,
	sceneRef string,
	paraIdx int,
) (core.Scene, core.Paragraph, error) {
	if proj == nil {
		return core.Scene{}, core.Paragraph{}, errors.New("comments: nil project")
	}
	_, sc, err := proj.ResolveScene(sceneRef)
	if err != nil {
		return core.Scene{}, core.Paragraph{}, err
	}
	if paraIdx < 0 || paraIdx >= len(sc.Paragraphs) {
		return core.Scene{}, core.Paragraph{}, fmt.Errorf(
			"comments: paragraphIndex %d out of range [0, %d) for scene %s",
			paraIdx, len(sc.Paragraphs), sc.ID,
		)
	}
	return sc, sc.Paragraphs[paraIdx], nil
}

func commentMatchesReviewTag(
	c *core.Comment,
	sceneID string,
	paraIdx int,
	paraPlain string,
	want core.ReviewTag,
) bool {
	if c.Status != core.CommentOpen {
		return false
	}
	got, ok := CommentReviewTag(*c)
	if !ok || got != want {
		return false
	}
	return commentMatchesScenePara(c, sceneID, paraIdx, paraPlain)
}

func commentMatchesScenePara(c *core.Comment, sceneID string, paraIdx int, paraPlain string) bool {
	if c.TargetID != sceneID && !slices.Contains(strings.Split(c.TargetID, "#"), sceneID) {
		return false
	}
	if c.Scope == core.ScopeParagraph && c.ParagraphIdx == paraIdx {
		return true
	}
	return c.Quote != "" && (paraPlain == c.Quote || strings.Contains(paraPlain, c.Quote))
}
