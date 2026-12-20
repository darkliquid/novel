package mcp

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/darkliquid/novel/pkg/attribution"
	"github.com/darkliquid/novel/pkg/core"
	"github.com/darkliquid/novel/pkg/lock"
	"github.com/darkliquid/novel/pkg/storage"
)

const (
	matterResourcePrefix = "matter:"
	matterCreateResource = "matter:create"
)

type (
	matterListIn struct {
		Placement string `json:"placement,omitempty" jsonschema:"Optional placement filter: front or back"`
	}
	matterListOut struct {
		Front      []core.MatterSection `json:"front"`
		Back       []core.MatterSection `json:"back"`
		TotalWords int                  `json:"totalWords"`
	}
	matterReadIn struct {
		Ref string `json:"ref" jsonschema:"Matter section ID, 1-based index, kind, or title"`
	}
	matterReadOut struct {
		Section  core.MatterSection `json:"section"`
		Markdown string             `json:"markdown"`
	}
	matterUpsertIn struct {
		ID           string  `json:"id,omitempty"             jsonschema:"Existing matter section ID to update, or explicit ID when creating"`
		Kind         string  `json:"kind,omitempty"           jsonschema:"Matter kind (copyright, dedication, epigraph, foreword, preface, introduction, authors_note, dramatis_personae, afterword, acknowledgments, appendix, glossary, about_author, also_by, custom); required when creating"`
		Placement    string  `json:"placement,omitempty"      jsonschema:"Optional placement override: front or back (defaults by kind)"`
		Title        *string `json:"title,omitempty"          jsonschema:"Optional display title override (omit on update to preserve existing)"`
		Attribution  *string `json:"attribution,omitempty"    jsonschema:"Optional attribution line (omit on update to preserve existing)"`
		IncludeInTOC *bool   `json:"include_in_toc,omitempty" jsonschema:"Override whether section appears in table of contents (omit on update to preserve existing)"`
		Markdown     *string `json:"markdown,omitempty"       jsonschema:"Section prose in Markdown (omit on update to preserve existing prose)"`
		Author       string  `json:"author,omitempty"         jsonschema:"Optional author override for attribution recording"`
		LeaseOwner   string  `json:"lease_owner,omitempty"    jsonschema:"Lease owner/token if the matter resource is leased"`
	}
	matterUpsertOut struct {
		Section  core.MatterSection `json:"section"`
		Markdown string             `json:"markdown"`
		Created  bool               `json:"created"`
	}
	matterDeleteIn struct {
		Ref        string `json:"ref"                   jsonschema:"Matter section ID, 1-based index, kind, or title"`
		LeaseOwner string `json:"lease_owner,omitempty" jsonschema:"Lease owner/token if the matter resource is leased"`
	}
	matterDeleteOut struct {
		Deleted   bool                 `json:"deleted"`
		ID        string               `json:"id"`
		Placement core.MatterPlacement `json:"placement,omitempty"`
		Title     string               `json:"title"`
	}
	chapterEpigraphIn struct {
		Chapter     string  `json:"chapter"               jsonschema:"1-based chapter number, chapter ID, or title"`
		Text        *string `json:"text,omitempty"        jsonschema:"Epigraph quote text (omit to read or preserve existing text when updating attribution)"`
		Attribution *string `json:"attribution,omitempty" jsonschema:"Optional epigraph attribution (omitting when replacing text clears any prior attribution)"`
		Clear       bool    `json:"clear,omitempty"       jsonschema:"Set true to clear the chapter epigraph"`
		LeaseOwner  string  `json:"lease_owner,omitempty" jsonschema:"Lease owner/token if the chapter resource is leased"`
	}
	chapterEpigraphOut struct {
		ChapterID    string                `json:"chapterId"`
		ChapterNum   int                   `json:"chapterNum"`
		ChapterTitle string                `json:"chapterTitle"`
		Epigraph     *core.ChapterEpigraph `json:"epigraph"`
	}
)

func (s *Server) registerMatterTools() {
	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "matter_list",
		Description: "List front- and back-matter paratext sections (foreword, dedication, copyright, epigraph, afterword, etc.), optionally filtered by placement.",
		Annotations: readOnlyAnnotations(),
	}, s.handleMatterList)
	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "matter_read",
		Description: "Read a front- or back-matter section by ID, 1-based index, kind, or title, returning metadata, plain text, and Markdown.",
		Annotations: readOnlyAnnotations(),
	}, s.handleMatterRead)
	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "matter_upsert",
		Description: "Create or update a front- or back-matter section (metadata and/or Markdown prose) with AI attribution tracking.",
		Annotations: toolAnnotations(false, true, true, false),
	}, s.handleMatterUpsert)
	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "matter_delete",
		Description: "Delete a front- or back-matter section from book.json and remove its prose file on disk.",
		Annotations: toolAnnotations(false, true, false, false),
	}, s.handleMatterDelete)
	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "chapter_epigraph",
		Description: "Read, set, update, or clear a chapter's opening epigraph (read-only when no mutation arguments are supplied).",
		Annotations: toolAnnotations(false, true, true, false),
	}, s.handleChapterEpigraph)
}

func (s *Server) handleMatterList(
	_ context.Context,
	_ *mcp.CallToolRequest,
	in matterListIn,
) (*mcp.CallToolResult, matterListOut, error) {
	placement := core.MatterPlacement(strings.TrimSpace(in.Placement))
	if placement != "" && !core.ValidMatterPlacement(placement) {
		return nil, matterListOut{}, fmt.Errorf(
			"invalid matter placement %q (expected front or back)",
			placement,
		)
	}
	proj, err := s.openProject()
	if err != nil {
		return nil, matterListOut{}, err
	}
	front, back, err := proj.LoadAllMatter()
	if err != nil {
		return nil, matterListOut{}, err
	}
	switch placement {
	case core.MatterFront:
		back = nil
	case core.MatterBack:
		front = nil
	default:
	}
	if front == nil {
		front = []core.MatterSection{}
	}
	if back == nil {
		back = []core.MatterSection{}
	}
	totalWords := sumMatterWords(front) + sumMatterWords(back)
	return nil, matterListOut{
		Front:      front,
		Back:       back,
		TotalWords: totalWords,
	}, nil
}

func (s *Server) handleMatterRead(
	_ context.Context,
	_ *mcp.CallToolRequest,
	in matterReadIn,
) (*mcp.CallToolResult, matterReadOut, error) {
	proj, err := s.openProject()
	if err != nil {
		return nil, matterReadOut{}, err
	}
	sec, err := proj.ResolveMatter(in.Ref)
	if err != nil {
		return nil, matterReadOut{}, err
	}
	md, err := matterSectionMarkdown(proj, sec)
	if err != nil {
		return nil, matterReadOut{}, err
	}
	return nil, matterReadOut{
		Section:  sec,
		Markdown: md,
	}, nil
}

func (s *Server) withManifestMutationLock(
	ctx context.Context,
	leaseResource, leaseOwner string,
	fn func(*storage.Project) error,
) error {
	lm := lock.NewManager(s.projectRoot)
	if _, err := lm.CheckExternalLocks(); err != nil {
		return err
	}
	if err := lm.VerifyLease(ctx, leaseResource, leaseOwner); err != nil {
		return err
	}
	return lm.WithLock(ctx, "manifest", func() error {
		proj, err := s.openProject()
		if err != nil {
			return err
		}
		return fn(proj)
	})
}

func (s *Server) handleMatterUpsert(
	ctx context.Context,
	_ *mcp.CallToolRequest,
	in matterUpsertIn,
) (*mcp.CallToolResult, matterUpsertOut, error) {
	if err := s.authorize(TierMutate); err != nil {
		return nil, matterUpsertOut{}, err
	}
	id := strings.TrimSpace(in.ID)
	leaseResource := matterCreateResource
	if id != "" {
		leaseResource = matterResourcePrefix + id
	}
	var out matterUpsertOut
	err := s.withManifestMutationLock(
		ctx,
		leaseResource,
		firstNonEmpty(in.LeaseOwner, s.actor),
		func(proj *storage.Project) error {
			res, uErr := s.applyMatterUpsert(proj, id, in)
			if uErr != nil {
				return uErr
			}
			out = res
			return nil
		},
	)
	return nil, out, err
}

func (s *Server) applyMatterUpsert(
	proj *storage.Project,
	id string,
	in matterUpsertIn,
) (matterUpsertOut, error) {
	author := attribution.ResolveAuthor(proj, firstNonEmpty(in.Author, s.author))

	var (
		saved       core.MatterSection
		beforePlain string
		created     bool
		mutated     bool
		err         error
	)
	if existing, found := findMatterEntryByID(proj, id); found {
		saved, beforePlain, mutated, err = updateExistingMatter(proj, existing, author, in)
		if err != nil {
			return matterUpsertOut{}, err
		}
	} else {
		saved, err = createNewMatter(proj, id, in)
		if err != nil {
			return matterUpsertOut{}, err
		}
		created = true
		mutated = true
	}

	if saved.PlainText != beforePlain {
		if _, aErr := attribution.RecordDiff(
			proj,
			matterResourcePrefix+saved.ID,
			beforePlain,
			saved.PlainText,
			author,
			s.actor,
			attribution.ModeAI,
		); aErr != nil {
			return matterUpsertOut{}, aErr
		}
	}

	md, err := matterSectionMarkdown(proj, saved)
	if err != nil {
		return matterUpsertOut{}, err
	}
	if mutated {
		actionSummary := fmt.Sprintf("Updated %s matter %s (%s)", saved.Placement, saved.ID, saved.Title)
		if created {
			actionSummary = fmt.Sprintf("Created %s matter %s (%s)", saved.Placement, saved.ID, saved.Title)
		}
		if jErr := AppendJournal(proj, core.JournalEntry{
			Actor:   s.actor,
			Policy:  string(s.policy),
			Action:  "matter_upsert",
			Target:  matterResourcePrefix + saved.ID,
			Summary: actionSummary,
		}); jErr != nil {
			return matterUpsertOut{}, jErr
		}
	}
	return matterUpsertOut{
		Section:  saved,
		Markdown: md,
		Created:  created,
	}, nil
}

func updateExistingMatter(
	proj *storage.Project,
	existing core.MatterEntry,
	author string,
	in matterUpsertIn,
) (core.MatterSection, string, bool, error) {
	beforeSec, err := proj.LoadMatter(existing.ID)
	if err != nil {
		return core.MatterSection{}, "", false, err
	}
	beforePlain := beforeSec.PlainText
	saved := beforeSec

	placement := core.MatterPlacement(strings.TrimSpace(in.Placement))
	kind := core.MatterKind(strings.TrimSpace(in.Kind))
	metaRequested := placement != "" || kind != "" ||
		in.Title != nil || in.Attribution != nil || in.IncludeInTOC != nil
	if metaRequested {
		title := existing.Title
		if in.Title != nil {
			title = *in.Title
		}
		attr := existing.Attribution
		if in.Attribution != nil {
			attr = *in.Attribution
		}
		includeInTOC := existing.IncludeInTOC
		if in.IncludeInTOC != nil {
			includeInTOC = in.IncludeInTOC
		}
		saved, err = proj.UpdateMatterMeta(existing.ID, placement, kind, title, attr, includeInTOC)
		if err != nil {
			return core.MatterSection{}, "", false, err
		}
	}

	if in.Markdown != nil {
		if beforePlain != "" {
			_, _ = attribution.StampTargetUntrackedAsHuman(
				proj,
				matterResourcePrefix+existing.ID,
				beforePlain,
				author,
			)
		}
		saved, err = proj.SaveMatter(existing.ID, *in.Markdown, true)
		if err != nil {
			return core.MatterSection{}, "", false, err
		}
	}
	mutated := metaRequested || in.Markdown != nil
	return saved, beforePlain, mutated, nil
}

func createNewMatter(
	proj *storage.Project,
	id string,
	in matterUpsertIn,
) (core.MatterSection, error) {
	kind := core.MatterKind(strings.TrimSpace(in.Kind))
	if !core.ValidMatterKind(kind) {
		return core.MatterSection{}, fmt.Errorf(
			"matter_upsert requires a valid kind when creating a new section (got %q)",
			in.Kind,
		)
	}
	placement := core.MatterPlacement(strings.TrimSpace(in.Placement))
	if placement != "" && !core.ValidMatterPlacement(placement) {
		return core.MatterSection{}, fmt.Errorf(
			"invalid matter placement %q (expected front or back)",
			placement,
		)
	}
	entry := core.MatterEntry{
		ID:           id,
		Kind:         kind,
		IncludeInTOC: in.IncludeInTOC,
	}
	if in.Title != nil {
		entry.Title = *in.Title
	}
	if in.Attribution != nil {
		entry.Attribution = *in.Attribution
	}
	md := ""
	if in.Markdown != nil {
		md = *in.Markdown
	}
	return proj.CreateMatter(placement, entry, md, true)
}

func (s *Server) handleMatterDelete(
	ctx context.Context,
	_ *mcp.CallToolRequest,
	in matterDeleteIn,
) (*mcp.CallToolResult, matterDeleteOut, error) {
	if err := s.authorize(TierMutate); err != nil {
		return nil, matterDeleteOut{}, err
	}
	projProbe, err := s.openProject()
	if err != nil {
		return nil, matterDeleteOut{}, err
	}
	secProbe, err := projProbe.ResolveMatter(in.Ref)
	if err != nil {
		return nil, matterDeleteOut{}, err
	}

	var out matterDeleteOut
	err = s.withManifestMutationLock(
		ctx,
		matterResourcePrefix+secProbe.ID,
		firstNonEmpty(in.LeaseOwner, s.actor),
		func(proj *storage.Project) error {
			sec, loadErr := proj.LoadMatter(secProbe.ID)
			if loadErr != nil {
				return loadErr
			}
			if delErr := proj.DeleteMatter(sec.ID); delErr != nil {
				return delErr
			}
			out = matterDeleteOut{
				Deleted:   true,
				ID:        sec.ID,
				Placement: sec.Placement,
				Title:     sec.Title,
			}
			return AppendJournal(proj, core.JournalEntry{
				Actor:   s.actor,
				Policy:  string(s.policy),
				Action:  "matter_delete",
				Target:  matterResourcePrefix + sec.ID,
				Summary: fmt.Sprintf("Deleted %s matter %s (%s)", sec.Placement, sec.ID, sec.Title),
			})
		},
	)
	return nil, out, err
}

func (s *Server) handleChapterEpigraph(
	ctx context.Context,
	_ *mcp.CallToolRequest,
	in chapterEpigraphIn,
) (*mcp.CallToolResult, chapterEpigraphOut, error) {
	if !in.Clear && in.Text == nil && in.Attribution == nil {
		return s.readChapterEpigraph(in.Chapter)
	}
	if in.Clear && (in.Text != nil || in.Attribution != nil) {
		return nil, chapterEpigraphOut{}, errors.New("cannot combine clear with text or attribution")
	}
	if err := s.authorize(TierMutate); err != nil {
		return nil, chapterEpigraphOut{}, err
	}
	projProbe, err := s.openProject()
	if err != nil {
		return nil, chapterEpigraphOut{}, err
	}
	chID, _, err := projProbe.ResolveChapter(in.Chapter)
	if err != nil {
		return nil, chapterEpigraphOut{}, err
	}

	var out chapterEpigraphOut
	err = s.withManifestMutationLock(
		ctx,
		chID,
		firstNonEmpty(in.LeaseOwner, s.actor),
		func(proj *storage.Project) error {
			resolvedID, chNum, rErr := proj.ResolveChapter(chID)
			if rErr != nil {
				return rErr
			}
			res, mErr := s.applyChapterEpigraphMutation(proj, resolvedID, chNum, in)
			if mErr != nil {
				return mErr
			}
			out = res
			return nil
		},
	)
	return nil, out, err
}

func (s *Server) readChapterEpigraph(chapterRef string) (*mcp.CallToolResult, chapterEpigraphOut, error) {
	proj, err := s.openProject()
	if err != nil {
		return nil, chapterEpigraphOut{}, err
	}
	chID, chNum, err := proj.ResolveChapter(chapterRef)
	if err != nil {
		return nil, chapterEpigraphOut{}, err
	}
	ch, err := proj.LoadChapter(chID, chNum)
	if err != nil {
		return nil, chapterEpigraphOut{}, err
	}
	return nil, chapterEpigraphOut{
		ChapterID:    ch.ID,
		ChapterNum:   ch.Number,
		ChapterTitle: ch.Title,
		Epigraph:     ch.Epigraph,
	}, nil
}

func (s *Server) applyChapterEpigraphMutation(
	proj *storage.Project,
	chID string,
	chNum int,
	in chapterEpigraphIn,
) (chapterEpigraphOut, error) {
	var ep core.ChapterEpigraph
	summary := fmt.Sprintf("Cleared epigraph for Chapter %d", chNum)
	if !in.Clear {
		nextEp, err := resolveChapterEpigraphInput(proj, chID, chNum, in)
		if err != nil {
			return chapterEpigraphOut{}, err
		}
		ep = nextEp
		summary = fmt.Sprintf("Updated epigraph for Chapter %d", chNum)
	}
	if err := proj.SetChapterEpigraph(chID, ep); err != nil {
		return chapterEpigraphOut{}, err
	}
	ch, err := proj.LoadChapter(chID, chNum)
	if err != nil {
		return chapterEpigraphOut{}, err
	}
	if jErr := AppendJournal(proj, core.JournalEntry{
		Actor:   s.actor,
		Policy:  string(s.policy),
		Action:  "chapter_epigraph",
		Target:  ch.ID,
		Summary: summary,
	}); jErr != nil {
		return chapterEpigraphOut{}, jErr
	}
	return chapterEpigraphOut{
		ChapterID:    ch.ID,
		ChapterNum:   ch.Number,
		ChapterTitle: ch.Title,
		Epigraph:     ch.Epigraph,
	}, nil
}

func resolveChapterEpigraphInput(
	proj *storage.Project,
	chID string,
	chNum int,
	in chapterEpigraphIn,
) (core.ChapterEpigraph, error) {
	var text string
	if in.Text != nil {
		text = *in.Text
		if strings.TrimSpace(text) == "" {
			return core.ChapterEpigraph{}, errors.New("epigraph text cannot be empty (set clear=true to remove)")
		}
	} else {
		ch, err := proj.LoadChapter(chID, chNum)
		if err != nil {
			return core.ChapterEpigraph{}, err
		}
		if ch.Epigraph == nil || strings.TrimSpace(ch.Epigraph.Text) == "" {
			return core.ChapterEpigraph{}, errors.New("chapter has no existing epigraph; provide text")
		}
		text = ch.Epigraph.Text
	}
	attr := ""
	if in.Attribution != nil {
		attr = *in.Attribution
	}
	return core.ChapterEpigraph{
		Text:        text,
		Attribution: attr,
	}, nil
}

func findMatterEntryByID(proj *storage.Project, id string) (core.MatterEntry, bool) {
	if id == "" {
		return core.MatterEntry{}, false
	}
	for _, entry := range proj.ListMatter("") {
		if entry.ID == id {
			return entry, true
		}
	}
	return core.MatterEntry{}, false
}

func matterSectionMarkdown(proj *storage.Project, sec core.MatterSection) (string, error) {
	mPath := proj.MatterPath(sec.ID)
	isMarkdown := proj.ProseFormat() == core.ProseFormatMarkdown
	if strings.HasSuffix(mPath, ".md") {
		isMarkdown = true
	} else if strings.HasSuffix(mPath, ".html") {
		isMarkdown = false
	}
	if isMarkdown {
		return strings.TrimSpace(sec.RawContent), nil
	}
	md, err := storage.NEOHTMLToMarkdown(sec.RawContent)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(md), nil
}

func sumMatterWords(sections []core.MatterSection) int {
	total := 0
	for _, sec := range sections {
		total += sec.WordCount
	}
	return total
}
