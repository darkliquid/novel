package mcp

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/darkliquid/novel-mcp/pkg/bible"
	"github.com/darkliquid/novel-mcp/pkg/comments"
	"github.com/darkliquid/novel-mcp/pkg/core"
	"github.com/darkliquid/novel-mcp/pkg/storage"
	"github.com/darkliquid/novel-mcp/pkg/studio"
)

func (s *Server) studioFocusForOverview(proj *storage.Project) *studio.FocusState {
	st, ok, err := studio.LoadState(proj.Root)
	if err != nil || !ok {
		return nil
	}
	return &st
}

func (s *Server) handleStudioStatus(
	_ context.Context,
	_ *sdkmcp.CallToolRequest,
	_ emptyIn,
) (*sdkmcp.CallToolResult, studioStatusOut, error) {
	proj, err := s.openProject()
	if err != nil {
		return nil, studioStatusOut{}, err
	}
	st, ok, err := studio.LoadState(proj.Root)
	if err != nil {
		return nil, studioStatusOut{}, err
	}
	if !ok {
		return nil, studioStatusOut{Active: false}, nil
	}
	out := studioStatusOut{
		Active: true,
		Focus:  &st,
	}
	populateStudioStatusScene(proj, st, &out)
	populateStudioStatusNotes(proj, st, &out)
	return nil, out, nil
}

func populateStudioStatusScene(proj *storage.Project, st studio.FocusState, out *studioStatusOut) {
	if st.SceneID == "" && st.ChapterID == "" {
		return
	}
	ref := firstNonEmpty(st.SceneID, st.ChapterID)
	ch, sc, err := proj.ResolveScene(ref)
	if err != nil {
		return
	}
	out.ChapterTitle = ch.Title
	out.SceneTitle = sc.Title
	if st.ParagraphIdx >= 0 && st.ParagraphIdx < len(sc.Paragraphs) {
		out.ParagraphText = sc.Paragraphs[st.ParagraphIdx].PlainText
		if allCmts, cErr := comments.LoadComments(proj); cErr == nil {
			out.ParagraphTags = comments.ParagraphReviewTags(allCmts, sc, st.ParagraphIdx)
		}
	}
}

func populateStudioStatusNotes(proj *storage.Project, st studio.FocusState, out *studioStatusOut) {
	if st.NoteID == "" && st.HoveredEntity == "" {
		return
	}
	g, err := bible.LoadGraph(proj)
	if err != nil {
		return
	}
	if st.NoteID != "" {
		if n, found := bible.ResolveNote(g, st.NoteID); found {
			out.NoteTitle = n.Title
		}
	}
	if st.HoveredEntity != "" {
		if n, found := bible.ResolveNote(g, st.HoveredEntity); found {
			out.HoveredNoteName = n.Title
		}
	}
}

func (s *Server) handleStudioFocus(
	_ context.Context,
	_ *sdkmcp.CallToolRequest,
	in studioFocusIn,
) (*sdkmcp.CallToolResult, studio.FocusState, error) {
	proj, err := s.openProject()
	if err != nil {
		return nil, studio.FocusState{}, err
	}
	var viewMode studio.ViewMode
	if strings.TrimSpace(in.View) != "" {
		viewMode, err = studio.ParseViewMode(in.View)
		if err != nil {
			return nil, studio.FocusState{}, err
		}
	}
	chID, scID, scNum, err := resolveStudioSceneInput(proj, in.Chapter, in.Scene)
	if err != nil {
		return nil, studio.FocusState{}, err
	}
	noteID, err := resolveStudioNoteInput(proj, in.Note)
	if err != nil {
		return nil, studio.FocusState{}, err
	}
	var parsedLayers []studio.DisplayLayer
	if len(in.Layers) > 0 {
		parsedLayers, err = studio.ParseLayers(strings.Join(in.Layers, ","))
		if err != nil {
			return nil, studio.FocusState{}, err
		}
	}
	st, err := studio.UpdateState(proj.Root, func(f *studio.FocusState) {
		f.Source = "mcp:studio_focus"
		if viewMode != "" {
			f.View = viewMode
		}
		if chID != "" {
			f.ChapterID = chID
		}
		if scID != "" {
			f.SceneID = scID
			f.SceneNum = scNum
		}
		if in.ParagraphIdx >= 0 {
			f.ParagraphIdx = in.ParagraphIdx
		}
		if noteID != "" {
			f.NoteID = noteID
		}
		if len(in.Layers) > 0 {
			f.Layers = parsedLayers
		}
		if in.SearchQuery != "" {
			f.SearchQuery = in.SearchQuery
		}
		f.HighlightText = in.HighlightText
	})
	return nil, st, err
}

func resolveStudioSceneInput(proj *storage.Project, chapterRef, sceneRef string) (string, string, int, error) {
	if strings.TrimSpace(sceneRef) != "" {
		ch, sc, err := proj.ResolveScene(sceneRef)
		if err != nil {
			return "", "", 0, err
		}
		return ch.ID, sc.ID, sc.GlobalNum, nil
	}
	if strings.TrimSpace(chapterRef) != "" {
		id, _, err := proj.ResolveChapter(chapterRef)
		if err != nil {
			return "", "", 0, err
		}
		return id, "", 0, nil
	}
	return "", "", 0, nil
}

func resolveStudioNoteInput(proj *storage.Project, noteRef string) (string, error) {
	if strings.TrimSpace(noteRef) == "" {
		return "", nil
	}
	g, err := bible.LoadGraph(proj)
	if err != nil {
		return "", err
	}
	n, ok := bible.ResolveNote(g, noteRef)
	if !ok {
		return "", fmt.Errorf("note %q not found", noteRef)
	}
	return n.ID, nil
}

func (s *Server) recordStudioSceneFocus(
	proj *storage.Project,
	chID, scID string,
	scNum, paraIdx int,
	source string,
	layer studio.DisplayLayer,
) {
	if proj == nil {
		return
	}
	_, _ = studio.UpdateState(proj.Root, func(f *studio.FocusState) {
		f.Source = source
		if chID != "" {
			f.ChapterID = chID
		}
		if scID != "" {
			f.SceneID = scID
			f.SceneNum = scNum
			f.ParagraphIdx = max(0, paraIdx)
		}
		if layer != "" {
			if len(f.Layers) == 0 {
				f.Layers = studio.DefaultLayers()
			}
			f.Layers = studio.EnsureLayer(f.Layers, layer)
		}
	})
}

func (s *Server) recordStudioNoteFocus(
	proj *storage.Project,
	noteID, source string,
	layer studio.DisplayLayer,
) {
	if proj == nil || noteID == "" {
		return
	}
	_, _ = studio.UpdateState(proj.Root, func(f *studio.FocusState) {
		f.Source = source
		f.NoteID = noteID
		if layer != "" {
			if len(f.Layers) == 0 {
				f.Layers = studio.DefaultLayers()
			}
			f.Layers = studio.EnsureLayer(f.Layers, layer)
		}
	})
}

func (s *Server) recordStudioCommentFocus(proj *storage.Project, c core.Comment, source string) {
	if proj == nil {
		return
	}
	var chID, scID string
	var scNum int
	if c.SceneNum > 0 {
		if ch, sc, err := proj.ResolveScene(strconv.Itoa(c.SceneNum)); err == nil {
			chID, scID, scNum = ch.ID, sc.ID, sc.GlobalNum
		}
	} else if c.TargetID != "" {
		if ch, sc, err := proj.ResolveScene(c.TargetID); err == nil {
			chID, scID, scNum = ch.ID, sc.ID, sc.GlobalNum
		} else if id, _, cErr := proj.ResolveChapter(c.TargetID); cErr == nil {
			chID = id
		}
	}
	s.recordStudioSceneFocus(proj, chID, scID, scNum, c.ParagraphIdx, source, studio.LayerComments)
}
