package comments_test

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/darkliquid/novel-mcp/pkg/comments"
	"github.com/darkliquid/novel-mcp/pkg/core"
	"github.com/darkliquid/novel-mcp/pkg/storage"
)

func TestCommentAddReanchorAndApply(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "cmt-test")
	proj, err := storage.InitProject(dir, "Comment Test", "Tester", core.ProseFormatNEOHTML)
	if err != nil {
		t.Fatal(err)
	}
	chID := proj.Manifest.ChapterOrder[0]
	if _, err := proj.SaveChapter(chID, []core.Scene{{
		ID:          chID + "#s1",
		ChapterID:   chID,
		ChapterNum:  1,
		SceneInChap: 1,
		Paragraphs: []core.Paragraph{
			{
				Index:     0,
				HTML:      "<p>Gavin felt angry at the rusted pipe.</p>",
				PlainText: "Gavin felt angry at the rusted pipe.",
			},
		},
	}}); err != nil {
		t.Fatal(err)
	}

	cmt, err := comments.AddComment(proj, core.Comment{
		Scope:            core.ScopeSentence,
		TargetID:         chID,
		Kind:             "line_edit",
		Severity:         "tier3_pacing",
		Author:           "line-editor",
		Quote:            "Gavin felt angry at the rusted pipe.",
		Body:             "Show anger physically instead of telling.",
		SuggestedReplace: "Gavin kicked the rusted pipe until his toe throbbed.",
	})
	if err != nil {
		t.Fatal(err)
	}

	// Simulate an edit inserting a new paragraph above the target sentence.
	editedCh := core.Chapter{
		ID: chID,
		Scenes: []core.Scene{{
			ID:        chID + "#s1",
			GlobalNum: 1,
			Paragraphs: []core.Paragraph{
				{Index: 0, PlainText: "Rain hammered the alley."},
				{Index: 1, PlainText: "Gavin felt angry at the rusted pipe!"},
			},
		}},
	}
	all := []core.Comment{cmt}
	upd, orph := comments.ReanchorChapterComments(all, editedCh)
	if upd != 1 || orph != 0 || all[0].ParagraphIdx != 1 {
		t.Fatalf("expected fuzzy reanchor to para 1, got upd=%d orph=%d item=%+v", upd, orph, all[0])
	}

	applied, err := comments.ApplySuggestion(proj, cmt.ID)
	if err != nil {
		t.Fatal(err)
	}
	if applied.Status != core.CommentResolved {
		t.Fatalf("expected resolved status, got %q", applied.Status)
	}
	ch, err := proj.LoadChapter(chID, 1)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(ch.Scenes[0].PlainText, "kicked the rusted pipe") {
		t.Fatalf("expected applied suggestion in chapter text: %q", ch.Scenes[0].PlainText)
	}
}

func FuzzCommentReanchor(f *testing.F) {
	f.Add("Gavin walked to the rusted door.", "Gavin ran toward the rusted door.")
	f.Fuzz(func(_ *testing.T, quote, candidate string) {
		items := []core.Comment{{
			ID:       "c1",
			Scope:    core.ScopeSentence,
			TargetID: "ch-1",
			Quote:    quote,
			SimHash:  comments.SimHashText(quote),
			Status:   core.CommentOpen,
		}}
		ch := core.Chapter{
			ID: "ch-1",
			Scenes: []core.Scene{{
				ID:        "ch-1#s1",
				GlobalNum: 1,
				Paragraphs: []core.Paragraph{
					{Index: 0, PlainText: candidate},
				},
			}},
		}
		_, _ = comments.ReanchorChapterComments(items, ch)
	})
}
