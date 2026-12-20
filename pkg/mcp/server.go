package mcp

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/darkliquid/novel/pkg/assets"
	"github.com/darkliquid/novel/pkg/attribution"
	"github.com/darkliquid/novel/pkg/beats"
	"github.com/darkliquid/novel/pkg/bible"
	"github.com/darkliquid/novel/pkg/comments"
	"github.com/darkliquid/novel/pkg/core"
	"github.com/darkliquid/novel/pkg/index"
	"github.com/darkliquid/novel/pkg/interop"
	"github.com/darkliquid/novel/pkg/linker"
	"github.com/darkliquid/novel/pkg/lint"
	"github.com/darkliquid/novel/pkg/lint/forensic"
	"github.com/darkliquid/novel/pkg/lock"
	"github.com/darkliquid/novel/pkg/nlp"
	"github.com/darkliquid/novel/pkg/outline"
	"github.com/darkliquid/novel/pkg/rag"
	"github.com/darkliquid/novel/pkg/series"
	"github.com/darkliquid/novel/pkg/snapshot"
	"github.com/darkliquid/novel/pkg/stats"
	"github.com/darkliquid/novel/pkg/storage"
	"github.com/darkliquid/novel/pkg/studiocore"
	novelsync "github.com/darkliquid/novel/pkg/sync"
	"github.com/darkliquid/novel/pkg/viz"
)

const (
	defaultLeaseTTL            = 5 * time.Minute
	defaultUncardedMinMentions = 3
	statsFormatJSON            = "json"
)

// Server wraps novel domain operations into an MCP server with Write Policy
// enforcement, locking, attribution, and snapshots.
type Server struct {
	projectRoot string
	policy      core.WritePolicy
	actor       string
	author      string
	mcpServer   *mcp.Server
}

// NewServer constructs a configured MCP server for the novel project at projectRoot.
func NewServer(projectRoot, version string, policyOverride core.WritePolicy) (*Server, error) {
	resolvedRoot := storage.ResolveProjectRoot(projectRoot)
	proj, err := storage.OpenProject(resolvedRoot)
	if err != nil {
		return nil, err
	}
	if version == "" {
		version = "dev"
	}
	pol := ResolveWritePolicy(proj, policyOverride)
	author := attribution.ResolveAuthor(proj, "")
	actor := "mcp-agent"
	if a := strings.TrimSpace(proj.Config.Actor); a != "" {
		actor = a
	}
	s := &Server{
		projectRoot: proj.Root,
		policy:      pol,
		actor:       actor,
		author:      author,
		mcpServer: mcp.NewServer(
			&mcp.Implementation{
				Name:    "novel",
				Version: version,
			},
			&mcp.ServerOptions{
				Instructions: buildServerInstructions(proj, pol, author),
			},
		),
	}
	s.registerReadTools()
	s.registerSeriesAndStudioTools()
	s.registerSettingAndNameTools()
	s.registerAnnotationTools()
	s.registerProseTools()
	s.registerBibleAndOutlineTools()
	s.registerMatterTools()
	return s, nil
}

func buildServerInstructions(proj *storage.Project, policy core.WritePolicy, author string) string {
	var parts []string
	parts = append(parts,
		"novel MCP operating rules:",
		"1. Always call project_overview first to check writePolicy ("+string(policy)+
			"), activeAuthor ("+author+"), sync status, openSyncConflicts, and sharedBibleRoot.",
	)
	effSync := proj.EffectiveSyncConfig()
	hasSync := effSync.Transport != "" || effSync.HubPath != "" || effSync.Remote != ""
	if hasSync {
		parts = append(parts,
			"2. Multi-author sync is configured: call sync_project at session start (to pull co-author edits "+
				"and stamp offline external prose) and after finishing edits. If openSyncConflicts > 0 or "+
				"sync_project reports conflicts, inspect list_comments(kind=\"sync_conflict\", status=\"open\"), "+
				"merge dual-kept paragraphs with write_scene/replace_passage, and call resolve_comment.",
		)
	} else {
		parts = append(parts,
			"2. If sync is configured later or openSyncConflicts > 0 in project_overview, call sync_project "+
				"and resolve any open sync_conflict comments before rewriting scenes.",
		)
	}
	parts = append(parts,
		"3. Attribution: agent writes stamp <activeAuthor>:ai automatically, and untracked external human text "+
			"in mutated scenes/notes is stamped human before rewriting. Never falsely accept AI prose as human-accepted.",
	)
	if proj.HasSharedBible() {
		parts = append(parts,
			"4. Series World Bible attached ("+proj.BibleRoot()+"): upsert_note, derive_bible, and link_entities "+
				"update the shared World Bible across all books in the series. Pass fields={\"scope\": \"book\"} "+
				"on upsert_note for book-private secret/plot notes, and consult series_overview, series_search, "+
				"and series_stats before changing recurring canon.",
		)
	}
	parts = append(parts,
		"5. Pass expectedHash from read_chapter to write_scene/replace_passage, and use "+
			"acquire_lock/release_lock for multi-step chapter edits.",
		"6. Terminal companion (novel studio): call studio_status (or inspect project_overview.studioFocus) to see "+
			"what scene, paragraph, review tags, or Bible note the user is viewing, and call studio_focus to highlight a "+
			"scene, note, or display layer (entities|attribution|comments|lint) in their open TUI pane.",
		"7. Quick Review tags: call get_review_tags to find paragraphs flagged SLOW (skimming), CONFUSING "+
			"(action/layout), or CLUNKY (voice/phrasing), and set_review_tag to assign or clear tags during agent review.",
	)
	return strings.Join(parts, "\n")
}

// SetAuthor overrides the attributed author name recorded on AI mutations.
func (s *Server) SetAuthor(author string) {
	if trimmed := strings.TrimSpace(author); trimmed != "" {
		s.author = trimmed
	}
}

// MCPServer returns the underlying SDK server (useful for in-memory testing).
func (s *Server) MCPServer() *mcp.Server {
	return s.mcpServer
}

// RunStdio serves the MCP protocol over stdin/stdout until ctx is cancelled.
func (s *Server) RunStdio(ctx context.Context) error {
	return s.mcpServer.Run(ctx, &mcp.StdioTransport{})
}

func (s *Server) openProject() (*storage.Project, error) {
	return storage.OpenProject(s.projectRoot)
}

func (s *Server) authorize(tier ActionTier) error {
	return CheckPolicy(s.policy, tier)
}

func (s *Server) withMutationLock(
	ctx context.Context,
	resource, leaseOwner string,
	fn func(*storage.Project) error,
) error {
	projProbe, err := s.openProject()
	if err != nil {
		return err
	}
	lockRoot := s.projectRoot
	if (resource == "bible" || resource == "links") && projProbe.HasSharedBible() {
		lockRoot = projProbe.BibleRoot()
	}
	lm := lock.NewManager(lockRoot)
	if _, err := lm.CheckExternalLocks(); err != nil {
		return err
	}
	if err := lm.VerifyLease(ctx, resource, leaseOwner); err != nil {
		return err
	}
	return lm.WithLock(ctx, resource, func() error {
		proj, err := s.openProject()
		if err != nil {
			return err
		}
		return fn(proj)
	})
}

type (
	emptyIn    struct{}
	sceneBrief struct {
		GlobalNum int    `json:"num"`
		ID        string `json:"id"`
		Chapter   string `json:"chapter"`
		Title     string `json:"title,omitempty"`
		WordCount int    `json:"wordCount"`
	}
	overviewOut struct {
		Title             string                 `json:"title"`
		Author            string                 `json:"author"`
		ActiveAuthor      string                 `json:"activeAuthor"`
		Series            string                 `json:"series,omitempty"`
		BookNumber        int                    `json:"bookNumber,omitempty"`
		SharedBibleRoot   string                 `json:"sharedBibleRoot,omitempty"`
		Sync              *core.SyncConfig       `json:"sync,omitempty"`
		ConfigSources     []string               `json:"configSources,omitempty"`
		ProseFormat       string                 `json:"proseFormat"`
		WritePolicy       string                 `json:"writePolicy"`
		TotalWords        int                    `json:"totalWords"`
		ChapterCount      int                    `json:"chapterCount"`
		Scenes            []sceneBrief           `json:"scenes"`
		NotesCount        int                    `json:"notesCount"`
		EdgesCount        int                    `json:"edgesCount"`
		OpenComments      int                    `json:"openComments"`
		OpenSyncConflicts int                    `json:"openSyncConflicts,omitempty"`
		OpenReviewTags    map[string]int         `json:"openReviewTags,omitempty"`
		WorkflowHints     []string               `json:"workflowHints,omitempty"`
		StudioFocus       *studiocore.FocusState `json:"studioFocus,omitempty"`
	}
	seriesSearchIn struct {
		Query string `json:"query"           jsonschema:"Search query across series books and shared World Bible"`
		Limit int    `json:"limit,omitempty"`
		Book  string `json:"book,omitempty"  jsonschema:"Optional book number, ID, or title filter"`
	}
	seriesSearchOut struct {
		Hits []series.SearchHit `json:"hits"`
	}
	seriesStatsIn struct {
		Format string `json:"format,omitempty" jsonschema:"json (default) | csv | tsv | ndjson"`
	}
	seriesStatsOut struct {
		Report   *series.StatsReport `json:"report,omitempty"`
		Format   string              `json:"format"`
		Exported string              `json:"exported,omitempty"`
	}
	readChapterIn struct {
		Chapter string `json:"chapter" jsonschema:"1-based chapter number, chapter ID, or title"`
	}
	readChapterOut struct {
		Chapter core.Chapter `json:"chapter"`
	}
	readSceneIn struct {
		Scenes string `json:"scenes" jsonschema:"Scene ref or range e.g. '1', '1-3, 5', '2.1', or title"`
	}
	readSceneOut struct {
		Scenes []core.Scene `json:"scenes"`
	}
	sceneBeatsInput struct {
		Scene          string `json:"scene"                    jsonschema:"Scene global number or scene ID"`
		ParagraphIndex *int   `json:"paragraphIndex,omitempty" jsonschema:"Optional 0-based paragraph index"`
	}
	sceneBeatsParagraph struct {
		ParagraphIndex int      `json:"paragraphIndex"`
		Beats          []string `json:"beats"`
		OneLiner       string   `json:"oneLiner,omitempty"`
		Source         string   `json:"source"`
		Entities       []string `json:"entities,omitempty"`
	}
	sceneBeatsOutput struct {
		SceneID    string                `json:"sceneId"`
		GlobalNum  int                   `json:"globalNum"`
		ChapterID  string                `json:"chapterId"`
		Title      string                `json:"title,omitempty"`
		Paragraphs []sceneBeatsParagraph `json:"paragraphs"`
	}
	listNotesIn struct {
		Type string `json:"type,omitempty" jsonschema:"Optional archetype filter: character, location, faction, object, event, rule, secret, plot, theme, idea, question"`
	}
	listNotesOut struct {
		Notes []core.Note `json:"notes"`
	}
	readNoteIn struct {
		Note string `json:"note" jsonschema:"Note ID, title, or alias"`
	}
	readNoteOut struct {
		Note  core.Note   `json:"note"`
		Edges []core.Edge `json:"edges,omitempty"`
	}
	searchIn struct {
		Query      string `json:"query"                jsonschema:"Search query"`
		Limit      int    `json:"limit,omitempty"      jsonschema:"Max hits (default 10)"`
		SourceType string `json:"sourceType,omitempty" jsonschema:"Filter by 'prose' or 'note'"`
	}
	searchOut struct {
		Hits []rag.SearchHit `json:"hits"`
	}
	contextIn struct {
		Scene     string `json:"scene"               jsonschema:"Scene ref (number, chapter.scene, ID, or title)"`
		TailWords int    `json:"tailWords,omitempty" jsonschema:"Trailing words from previous scene (default 300)"`
		RAGTopK   int    `json:"ragTopK,omitempty"   jsonschema:"Number of semantic RAG passages (default 5)"`
	}
	lintIn struct {
		Scene           string `json:"scene,omitempty"           jsonschema:"Optional scene ref; omit to lint full manuscript"`
		IncludeDialogue bool   `json:"includeDialogue,omitempty" jsonschema:"Include quoted dialogue in lint rules"`
		RunVale         bool   `json:"runVale,omitempty"         jsonschema:"Run Vale NovelCraft + AITells rules if vale is installed"`
	}
	forensicLintIn struct {
		Lang            string   `json:"lang,omitempty"            jsonschema:"Optional language code (default: auto or 'en')"`
		RulesPath       string   `json:"rulesPath,omitempty"       jsonschema:"Optional custom YAML rule pack or override file path"`
		IncludeDossiers *bool    `json:"includeDossiers,omitempty" jsonschema:"Include qualitative dossiers (openers/closers, weather, n-grams, motifs, POV head-hops, timeline); defaults to true"`
		MaxHotspots     int      `json:"maxHotspots,omitempty"     jsonschema:"Maximum ranked scene/paragraph hotspots (default 15)"`
		RuleFilter      []string `json:"ruleFilter,omitempty"      jsonschema:"Optional list of rule IDs to filter metrics and expand examples"`
	}
	auditOut struct {
		Issues  []linker.HygieneIssue `json:"issues"`
		Orphans []string              `json:"orphanNotes,omitempty"`
	}
	attributionIn struct {
		Target string `json:"target,omitempty" jsonschema:"Optional scene ref or Bible note ID/title for sentence inspection"`
	}
	attributionOut struct {
		Report    *attribution.ProjectReport   `json:"report,omitempty"`
		Summary   *attribution.UnitSummary     `json:"summary,omitempty"`
		Sentences []attribution.SentenceResult `json:"sentences,omitempty"`
	}
	studioFocusIn struct {
		View          string   `json:"view,omitempty"           jsonschema:"manuscript|bible|outline|stats|search"`
		Chapter       string   `json:"chapter,omitempty"        jsonschema:"Chapter number, ID, or title"`
		Scene         string   `json:"scene,omitempty"          jsonschema:"Scene ref (num, ch.scene, ID, or title)"`
		ParagraphIdx  int      `json:"paragraphIndex,omitempty" jsonschema:"0-based paragraph index to focus"`
		Note          string   `json:"note,omitempty"           jsonschema:"Story Bible note ID, title, or alias"`
		Layers        []string `json:"layers,omitempty"         jsonschema:"Layers: entities, attribution, comments, lint"`
		SearchQuery   string   `json:"searchQuery,omitempty"    jsonschema:"Search query for search view"`
		HighlightText string   `json:"highlightText,omitempty"  jsonschema:"Optional passage snippet to highlight"`
	}
	studioStatusOut struct {
		Active          bool                   `json:"active"`
		Focus           *studiocore.FocusState `json:"focus,omitempty"`
		ChapterTitle    string                 `json:"chapterTitle,omitempty"`
		SceneTitle      string                 `json:"sceneTitle,omitempty"`
		ParagraphText   string                 `json:"paragraphText,omitempty"`
		ParagraphTags   []core.ReviewTag       `json:"paragraphTags,omitempty"`
		NoteTitle       string                 `json:"noteTitle,omitempty"`
		HoveredNoteName string                 `json:"hoveredNoteName,omitempty"`
	}
	syncProjectIn struct {
		Author  string `json:"author,omitempty"  jsonschema:"Author identity for stamping external human edits"`
		HubPath string `json:"hubPath,omitempty" jsonschema:"Shared folder hub path"`
		UseGit  bool   `json:"useGit,omitempty"  jsonschema:"Sync using Git remote instead of folder hub"`
		NoPush  bool   `json:"noPush,omitempty"  jsonschema:"Commit/merge locally without pushing (Git mode)"`
	}
	listCommentsIn struct {
		Scope    string `json:"scope,omitempty"`
		TargetID string `json:"targetId,omitempty"`
		Status   string `json:"status,omitempty"`
		Kind     string `json:"kind,omitempty"`
	}
	listCommentsOut struct {
		Comments []core.Comment `json:"comments"`
	}
	vizIn struct {
		Format         string   `json:"format,omitempty"         jsonschema:"dot (default) or mermaid"`
		NodeTypes      []string `json:"nodeTypes,omitempty"`
		EdgeCategories []string `json:"edgeCategories,omitempty"`
		CenterID       string   `json:"centerId,omitempty"`
		Depth          int      `json:"depth,omitempty"`
		ClusterBy      string   `json:"clusterBy,omitempty"      jsonschema:"none or type"`
	}
	vizOut struct {
		Format string `json:"format"`
		Output string `json:"output"`
	}
	promptIn struct {
		Target string `json:"target"          jsonschema:"Entity ID/title, scene ref, or 'cover'"`
		Slot   string `json:"slot,omitempty"  jsonschema:"portrait | turnaround | location_plate | scene_illustration | cover"`
		Extra  string `json:"extra,omitempty" jsonschema:"Optional framing/style instructions"`
	}
	snapsOut struct {
		Snapshots []snapshot.Info `json:"snapshots"`
	}
	addCommentIn struct {
		Scope            string `json:"scope,omitempty"                jsonschema:"book | act | chapter | scene | paragraph | sentence | span | note"`
		TargetID         string `json:"targetId,omitempty"             jsonschema:"Chapter ID, scene ID, note ID, or beat ID"`
		SceneNum         int    `json:"sceneNum,omitempty"`
		ParagraphIdx     int    `json:"paragraphIndex,omitempty"`
		SentenceIdx      int    `json:"sentenceIndex,omitempty"`
		Quote            string `json:"quote,omitempty"`
		Kind             string `json:"kind,omitempty"                 jsonschema:"todo | comment | question | continuity | pacing | line_edit | ai_review"`
		Severity         string `json:"severity,omitempty"`
		Author           string `json:"author,omitempty"`
		Body             string `json:"body"`
		SuggestedReplace string `json:"suggestedReplacement,omitempty"`
	}
	resolveCommentIn struct {
		CommentID string `json:"commentId"`
		Status    string `json:"status,omitempty" jsonschema:"resolved (default) | open | wontfix | in_progress"`
	}
	applyCommentIn struct {
		CommentID string `json:"commentId"`
	}
	setReviewTagIn struct {
		Scene        string `json:"scene"            jsonschema:"Scene ref (num, ch.scene, ID)"`
		ParagraphIdx int    `json:"paragraphIndex"   jsonschema:"0-based paragraph index inside the scene"`
		Tag          string `json:"tag,omitempty"    jsonschema:"SLOW | CONFUSING | CLUNKY"`
		Note         string `json:"note,omitempty"   jsonschema:"Optional quick note for this review tag"`
		Clear        bool   `json:"clear,omitempty"  jsonschema:"Set true to clear matching tag(s)"`
		Author       string `json:"author,omitempty"`
	}
	setReviewTagOut struct {
		ChapterID     string           `json:"chapterId"`
		SceneID       string           `json:"sceneId"`
		SceneNum      int              `json:"sceneNum"`
		ParagraphIdx  int              `json:"paragraphIndex"`
		Tags          []core.ReviewTag `json:"tags,omitempty"`
		Cleared       int              `json:"cleared,omitempty"`
		ParagraphText string           `json:"paragraphText"`
		Comment       *core.Comment    `json:"comment,omitempty"`
	}
	getReviewTagsIn struct {
		Scene           string `json:"scene,omitempty"           jsonschema:"Optional scene ref (number, chapter.scene, ID, or title)"`
		Chapter         string `json:"chapter,omitempty"         jsonschema:"Optional chapter number, ID, or title"`
		Tag             string `json:"tag,omitempty"             jsonschema:"Optional filter: SLOW | CONFUSING | CLUNKY"`
		IncludeResolved bool   `json:"includeResolved,omitempty" jsonschema:"Include cleared/resolved historical tags"`
	}
	getReviewTagsOut struct {
		Total  int                      `json:"total"`
		Counts map[string]int           `json:"counts"`
		Items  []comments.ReviewTagItem `json:"items"`
	}
	writeSceneIn struct {
		Scene        string `json:"scene"                  jsonschema:"Scene ref (number, chapter.scene, ID, or title)"`
		Markdown     string `json:"markdown"               jsonschema:"Scene prose in Markdown (supports [[id|alias]] links)"`
		Mode         string `json:"mode,omitempty"         jsonschema:"replace (default) or append"`
		ExpectedHash string `json:"expectedHash,omitempty" jsonschema:"Optional chapter contentHash for optimistic 3-way merge/conflict check"`
		LeaseOwner   string `json:"leaseOwner,omitempty"   jsonschema:"Lease owner/token if resource is leased"`
	}
	writeSceneOut struct {
		ChapterID   string `json:"chapterId"`
		SceneID     string `json:"sceneId"`
		ContentHash string `json:"contentHash"`
		WordCount   int    `json:"wordCount"`
	}
	replacePassageIn struct {
		Scene        string `json:"scene"`
		Quote        string `json:"quote"                  jsonschema:"Exact passage to replace (multi-paragraph supported)"`
		Replacement  string `json:"replacement"            jsonschema:"Replacement Markdown or plain text"`
		ExpectedHash string `json:"expectedHash,omitempty"`
		LeaseOwner   string `json:"leaseOwner,omitempty"`
	}
	setSheetIn struct {
		Scene      string   `json:"scene"`
		Title      string   `json:"title,omitempty"`
		Synopsis   string   `json:"synopsis,omitempty"`
		Status     string   `json:"status,omitempty"`
		POV        string   `json:"pov,omitempty"`
		LocationID string   `json:"locationId,omitempty"`
		CastIDs    []string `json:"castIds,omitempty"`
		Goal       string   `json:"goal,omitempty"`
		Conflict   string   `json:"conflict,omitempty"`
		Turn       string   `json:"turn,omitempty"`
		Change     string   `json:"change,omitempty"`
		Polarity   string   `json:"polarity,omitempty"`
		CausalLink string   `json:"causalLink,omitempty"`
	}
	createChapterIn struct {
		Title           string `json:"title"`
		BeforeChapterID string `json:"beforeChapterId,omitempty"`
	}
	createChapterOut struct {
		ChapterID string `json:"chapterId"`
	}
	upsertNoteIn struct {
		ID                string            `json:"id,omitempty"`
		Type              string            `json:"type"`
		Title             string            `json:"title"`
		Aliases           []string          `json:"aliases,omitempty"`
		ContextualAliases []string          `json:"contextualAliases,omitempty"`
		Fields            map[string]string `json:"fields,omitempty"`
		InjectInContext   bool              `json:"injectInContext,omitempty"`
		Body              string            `json:"body"`
	}
	linkIn struct {
		ID           string `json:"id,omitempty"`
		From         string `json:"from"`
		To           string `json:"to"`
		Category     string `json:"category,omitempty"     jsonschema:"relationship | membership | ownership | location | causal | setup_payoff | conflict"`
		Label        string `json:"label,omitempty"`
		History      string `json:"history,omitempty"`
		Stakes       string `json:"stakes,omitempty"`
		Evolution    string `json:"evolution,omitempty"`
		SetupSceneID string `json:"setupSceneId,omitempty"`
	}
	assignBeatIn struct {
		Framework string `json:"framework"`
		SceneID   string `json:"sceneId"`
		BeatID    string `json:"beatId"`
	}
	snapIn struct {
		Kind string `json:"kind,omitempty" jsonschema:"Snapshot tag (default m)"`
	}
	stampAttributionIn struct {
		Mode   string `json:"mode,omitempty"   jsonschema:"ai (default) | human | human_accepted"`
		Author string `json:"author,omitempty" jsonschema:"Author identity override"`
	}
	stampAttributionOut struct {
		StampedSentences int    `json:"stampedSentences"`
		Mode             string `json:"mode"`
		Author           string `json:"author"`
	}
	leaseIn struct {
		Resource string `json:"resource"`
		Owner    string `json:"owner"`
		TTLSec   int    `json:"ttlSeconds,omitempty"`
	}
	releaseIn struct {
		Resource string `json:"resource"`
		Token    string `json:"token"`
	}
	releaseOut struct {
		Released bool `json:"released"`
	}
	granularStatsIn struct {
		Granularity string `json:"granularity,omitempty" jsonschema:"novel | act | chapter | scene | all (default all)"`
		Framework   string `json:"framework,omitempty"   jsonschema:"Outline framework for act grouping"`
		Format      string `json:"format,omitempty"      jsonschema:"json (default) | csv | tsv | ndjson"`
	}
	granularStatsOut struct {
		Report   *stats.GranularStatsReport `json:"report,omitempty"`
		Format   string                     `json:"format"`
		Exported string                     `json:"exported,omitempty"`
	}
	compareStatsIn struct {
		Mode        string `json:"mode,omitempty"        jsonschema:"trajectory (default) or version"`
		Granularity string `json:"granularity,omitempty" jsonschema:"novel | act | chapter | scene"`
		Framework   string `json:"framework,omitempty"   jsonschema:"Outline framework for act grouping"`
		FromRef     string `json:"fromRef,omitempty"     jsonschema:"Start snapshot ref (earliest, latest, name, or working)"`
		ToRef       string `json:"toRef,omitempty"       jsonschema:"Target ref (working, latest, or snapshot name)"`
		Format      string `json:"format,omitempty"      jsonschema:"json (default) | csv | tsv | ndjson"`
	}
	compareStatsOut struct {
		Mode        string                          `json:"mode"`
		Granularity string                          `json:"granularity"`
		Trajectory  []stats.MetricDelta             `json:"trajectory,omitempty"`
		VersionDiff *stats.SnapshotComparisonReport `json:"versionDiff,omitempty"`
		Format      string                          `json:"format"`
		Exported    string                          `json:"exported,omitempty"`
	}
	deriveBibleIn struct {
		MinMentions    int  `json:"minMentions,omitempty"    jsonschema:"Minimum recurring proper-noun mentions (default 2)"`
		AutoLinkProse  bool `json:"autoLinkProse,omitempty"  jsonschema:"Insert <span data-entity=...> links on first scene mention"`
		PopulateSheets bool `json:"populateSheets,omitempty" jsonschema:"Populate scene sheets with derived cast/POV/location"`
	}
)

func toolAnnotations(readOnly, destructive, idempotent, openWorld bool) *mcp.ToolAnnotations {
	return &mcp.ToolAnnotations{
		ReadOnlyHint:    readOnly,
		DestructiveHint: &destructive,
		IdempotentHint:  idempotent,
		OpenWorldHint:   &openWorld,
	}
}

func readOnlyAnnotations() *mcp.ToolAnnotations {
	return toolAnnotations(true, false, true, false)
}

func (s *Server) registerReadTools() {
	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "project_overview",
		Description: "Get project metadata, active write policy, ordered chapters/scenes, word counts, and Bible/comment counts.",
		Annotations: readOnlyAnnotations(),
	}, s.handleProjectOverview)
	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "read_chapter",
		Description: "Read a chapter with its content hash (ETag) and parsed scenes/paragraphs.",
		Annotations: readOnlyAnnotations(),
	}, s.handleReadChapter)
	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "read_scene",
		Description: "Read one or more scenes by global number, range ('1-3, 5'), chapter.scene ('2.1'), ID, or title.",
		Annotations: readOnlyAnnotations(),
	}, s.handleReadScene)
	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "list_notes",
		Description: "List Story Bible notes, optionally filtered by archetype.",
		Annotations: readOnlyAnnotations(),
	}, s.handleListNotes)
	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "read_note",
		Description: "Read a Story Bible note and all connected relationship edges.",
		Annotations: readOnlyAnnotations(),
	}, s.handleReadNote)
	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "search_hybrid",
		Description: "Hybrid FTS5 BM25 + vector cosine + 1-hop entity graph search across prose and Bible notes.",
		Annotations: readOnlyAnnotations(),
	}, s.handleSearchHybrid)
	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "get_drafting_context",
		Description: "Assemble a token-budgeted drafting context packet (sheet, previous tail, active Bible cards, open comments, RAG hits).",
		Annotations: readOnlyAnnotations(),
	}, s.handleGetDraftingContext)
	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "get_stats",
		Description: "Compute readability scores, stylometrics (burstiness, MATTR-100, dialogue %), pacing quartiles, and character presence.",
		Annotations: readOnlyAnnotations(),
	}, s.handleGetStats)
	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "get_granular_stats",
		Description: "Compute readability and stylometrics broken down by novel/act/chapter/scene with optional CSV/TSV/NDJSON export.",
		Annotations: readOnlyAnnotations(),
	}, s.handleGetGranularStats)
	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "compare_stats",
		Description: "Compare metrics sequentially across scenes/chapters/acts (trajectory) or across snapshots (version) with CSV/TSV/NDJSON export.",
		Annotations: readOnlyAnnotations(),
	}, s.handleCompareStats)
	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "lint_prose",
		Description: "Run native fiction/AI-tell diagnostics and optional Vale rules with dialogue masking.",
		Annotations: readOnlyAnnotations(),
	}, s.handleLintProse)
	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "forensic_lint",
		Description: "Run offline deterministic forensic audit gate (17 quantitative ceilings, cut budgets, ranked hotspots, and 6 qualitative dossiers) using YAML rule packs.",
		Annotations: readOnlyAnnotations(),
	}, s.handleForensicLint)
	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "audit_project",
		Description: "Audit link hygiene, meta-card leaks, uncarded recurring proper nouns, and orphan Bible cards.",
		Annotations: readOnlyAnnotations(),
	}, s.handleAuditProject)
	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "list_comments",
		Description: "List editorial todos, margin comments, and questions filtered by scope/target/status/kind.",
		Annotations: readOnlyAnnotations(),
	}, s.handleListComments)
	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "get_review_tags",
		Description: "List quick-review paragraph tags (SLOW, CONFUSING, CLUNKY) across scenes or chapters so agents can react to reviewed prose.",
		Annotations: readOnlyAnnotations(),
	}, s.handleGetReviewTags)
	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "visualize_graph",
		Description: "Generate filterable Graphviz DOT or Mermaid diagrams of the Story Bible graph.",
		Annotations: readOnlyAnnotations(),
	}, s.handleVisualizeGraph)
	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "assemble_asset_prompt",
		Description: "Assemble physical anchors, tone constraints, and reference asset paths for image generation.",
		Annotations: readOnlyAnnotations(),
	}, s.handleAssembleAssetPrompt)
	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "list_snapshots",
		Description: "List saved NEO-compatible project snapshots.",
		Annotations: readOnlyAnnotations(),
	}, s.handleListSnapshots)
	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "scene_beats",
		Description: "Extract deterministic SVO + dialogue + Story Bible beats for a scene (zero-LLM pacing/rewrite summary)",
		Annotations: readOnlyAnnotations(),
	}, s.handleSceneBeats)
}

func (s *Server) registerSeriesAndStudioTools() {
	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "series_overview",
		Description: "List all novels in the shared-world series, author metadata, and shared World Bible counts.",
		Annotations: readOnlyAnnotations(),
	}, s.handleSeriesOverview)
	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "series_search",
		Description: "Cross-book hybrid search across all linked series novels and the shared World Bible.",
		Annotations: readOnlyAnnotations(),
	}, s.handleSeriesSearch)
	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "series_stats",
		Description: "Compute per-book readability/stylometrics, book-to-book deltas, and cross-book character presence (with CSV/TSV/NDJSON export).",
		Annotations: readOnlyAnnotations(),
	}, s.handleSeriesStats)
	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "get_attribution",
		Description: "Inspect 2-dimensional (Author x human/ai) word attribution overall or sentence-by-sentence for a scene/note.",
		Annotations: readOnlyAnnotations(),
	}, s.handleGetAttribution)
	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "studio_status",
		Description: "Inspect what scene, paragraph, Story Bible note, and display layers the user is viewing in novel studio.",
		Annotations: readOnlyAnnotations(),
	}, s.handleStudioStatus)
	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "studio_focus",
		Description: "Direct an open novel studio TUI pane to a scene, paragraph, Bible note, view mode, or display layer.",
		Annotations: toolAnnotations(false, false, true, false),
	}, s.handleStudioFocus)
}

func (s *Server) registerAnnotationTools() {
	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "add_comment",
		Description: "Add a non-destructive todo, margin comment, or editorial question at any structural scope.",
		Annotations: toolAnnotations(false, false, false, false),
	}, s.handleAddComment)
	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "resolve_comment",
		Description: "Update the status of an editorial todo or comment.",
		Annotations: toolAnnotations(false, false, true, false),
	}, s.handleResolveComment)
	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "apply_comment_suggestion",
		Description: "Apply a comment's suggestedReplacement to the chapter (creating a pre-edit version) and resolve it.",
		Annotations: toolAnnotations(false, true, false, false),
	}, s.handleApplyCommentSuggestion)
	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "set_review_tag",
		Description: "Assign or clear a quick-review paragraph tag (SLOW, CONFUSING, CLUNKY) on a manuscript paragraph.",
		Annotations: toolAnnotations(false, false, true, false),
	}, s.handleSetReviewTag)
}

func (s *Server) registerProseTools() {
	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "write_scene",
		Description: "Write or append scene prose (with automatic chapter version snapshot, ETag/3-way merge, and darling capture).",
		Annotations: toolAnnotations(false, true, false, false),
	}, s.handleWriteScene)
	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "replace_passage",
		Description: "Replace an exact single- or multi-paragraph passage inside a scene, capturing a version snapshot and darling.",
		Annotations: toolAnnotations(false, true, false, false),
	}, s.handleReplacePassage)
	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "set_scene_sheet",
		Description: "Update dramaturgy metadata (POV, goal, conflict, turn, change, polarity, cast) for a scene.",
		Annotations: toolAnnotations(false, false, true, false),
	}, s.handleSetSceneSheet)
	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "create_chapter",
		Description: "Create a new chapter in book.json and initialize its prose file.",
		Annotations: toolAnnotations(false, false, false, false),
	}, s.handleCreateChapter)
}

func (s *Server) registerBibleAndOutlineTools() {
	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "upsert_note",
		Description: "Create or update a Story Bible note (character, location, faction, object, event, rule, secret, plot, theme, idea, question).",
		Annotations: toolAnnotations(false, true, true, false),
	}, s.handleUpsertNote)
	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "derive_bible",
		Description: "Scan manuscript chapters for recurring entities, aliases, and co-occurrence edges to enrich the Story Bible.",
		Annotations: toolAnnotations(false, false, true, false),
	}, s.handleDeriveBible)
	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "link_entities",
		Description: "Create or update a typed edge between two Bible cards or scenes.",
		Annotations: toolAnnotations(false, false, true, false),
	}, s.handleLinkEntities)
	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "assign_outline_beat",
		Description: "Place a scene into a beat of a multi-framework outline projection (save-the-cat, three-act, story-circle, snowflake, etc.).",
		Annotations: toolAnnotations(false, false, true, false),
	}, s.handleAssignOutlineBeat)
	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "create_snapshot",
		Description: "Create a NEO-compatible project snapshot.",
		Annotations: toolAnnotations(false, false, false, false),
	}, s.handleCreateSnapshot)
	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "stamp_attribution",
		Description: "Record all existing sentences across manuscript scenes and Story Bible notes as ai or human.",
		Annotations: toolAnnotations(false, false, true, false),
	}, s.handleStampAttribution)
	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "sync_project",
		Description: "Create a pre-sync snapshot, stamp external human edits, and 3-way merge with a shared hub or Git remote.",
		Annotations: toolAnnotations(false, true, false, true),
	}, s.handleSyncProject)
	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "acquire_lock",
		Description: "Acquire a cooperative resource lease before concurrent multi-agent edits.",
		Annotations: toolAnnotations(false, false, false, false),
	}, s.handleAcquireLock)
	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "release_lock",
		Description: "Release a cooperative resource lease.",
		Annotations: toolAnnotations(false, false, true, false),
	}, s.handleReleaseLock)
}

func (s *Server) handleProjectOverview(
	_ context.Context,
	_ *mcp.CallToolRequest,
	_ emptyIn,
) (*mcp.CallToolResult, overviewOut, error) {
	proj, err := s.openProject()
	if err != nil {
		return nil, overviewOut{}, err
	}
	chapters, err := proj.LoadAllChapters()
	if err != nil {
		return nil, overviewOut{}, err
	}
	g, _ := bible.LoadGraph(proj)
	cmts, _ := comments.LoadComments(proj)
	openCmts := 0
	openSyncConflicts := 0
	openReviewTags := make(map[string]int)
	for _, c := range cmts {
		if c.Status == core.CommentOpen {
			openCmts++
			if c.Kind == "sync_conflict" {
				openSyncConflicts++
			}
			if tag, ok := comments.CommentReviewTag(c); ok {
				openReviewTags[string(tag)]++
			}
		}
	}
	var scenes []sceneBrief
	totalWords := 0
	for _, ch := range chapters {
		totalWords += ch.WordCount
		for _, sc := range ch.Scenes {
			scenes = append(scenes, sceneBrief{
				GlobalNum: sc.GlobalNum,
				ID:        sc.ID,
				Chapter:   ch.Title,
				Title:     sc.Title,
				WordCount: sc.WordCount,
			})
		}
	}
	notesN, edgesN := 0, 0
	if g != nil {
		notesN = len(g.Notes)
		edgesN = len(g.Edges)
	}
	bookNum := 0
	if proj.Manifest.Novel != nil {
		bookNum = proj.Manifest.Novel.BookNumber
	}
	var syncCfg *core.SyncConfig
	sc := proj.EffectiveSyncConfig()
	if sc.Transport != "" || sc.HubPath != "" || sc.Remote != "" {
		syncCfg = &sc
	}
	sharedBible := ""
	if proj.HasSharedBible() {
		sharedBible = proj.BibleRoot()
	}
	hints := buildOverviewHints(syncCfg, openSyncConflicts, sharedBible)
	return nil, overviewOut{
		Title:             proj.Manifest.Title,
		Author:            proj.Manifest.Author,
		ActiveAuthor:      s.author,
		Series:            proj.Manifest.Series,
		BookNumber:        bookNum,
		SharedBibleRoot:   sharedBible,
		Sync:              syncCfg,
		ConfigSources:     proj.ConfigSources,
		ProseFormat:       string(proj.ProseFormat()),
		WritePolicy:       string(s.policy),
		TotalWords:        totalWords,
		ChapterCount:      len(chapters),
		Scenes:            scenes,
		NotesCount:        notesN,
		EdgesCount:        edgesN,
		OpenComments:      openCmts,
		OpenSyncConflicts: openSyncConflicts,
		OpenReviewTags:    nonEmptyTagMap(openReviewTags),
		WorkflowHints:     hints,
		StudioFocus:       s.studioFocusForOverview(proj),
	}, nil
}

func buildOverviewHints(syncCfg *core.SyncConfig, openSyncConflicts int, sharedBible string) []string {
	var hints []string
	if syncCfg != nil {
		hints = append(hints,
			"Sync configured ("+syncCfg.Transport+
				"): call sync_project before editing and after finishing a session.")
	}
	if openSyncConflicts > 0 {
		hints = append(hints,
			"Unresolved sync conflicts present: call list_comments(kind=\"sync_conflict\", status=\"open\"), "+
				"unify dual-kept paragraphs, and resolve_comment.")
	}
	if sharedBible != "" {
		hints = append(hints,
			"Shared series World Bible attached: Story Bible edits affect all linked books; "+
				"use fields={\"scope\":\"book\"} for book-private notes and series_search for cross-book continuity.")
	}
	return hints
}

func (s *Server) handleSeriesOverview(
	_ context.Context,
	_ *mcp.CallToolRequest,
	_ emptyIn,
) (*mcp.CallToolResult, series.Overview, error) {
	sr, err := series.OpenSeries(s.projectRoot)
	if err != nil {
		return nil, series.Overview{}, err
	}
	ov, err := sr.Overview()
	if err != nil {
		return nil, series.Overview{}, err
	}
	return nil, ov, nil
}

func (s *Server) handleSeriesSearch(
	ctx context.Context,
	_ *mcp.CallToolRequest,
	in seriesSearchIn,
) (*mcp.CallToolResult, seriesSearchOut, error) {
	sr, err := series.OpenSeries(s.projectRoot)
	if err != nil {
		return nil, seriesSearchOut{}, err
	}
	hits, err := sr.Search(ctx, in.Query, in.Limit, in.Book)
	if err != nil {
		return nil, seriesSearchOut{}, err
	}
	return nil, seriesSearchOut{Hits: hits}, nil
}

func (s *Server) handleSeriesStats(
	_ context.Context,
	_ *mcp.CallToolRequest,
	in seriesStatsIn,
) (*mcp.CallToolResult, seriesStatsOut, error) {
	sr, err := series.OpenSeries(s.projectRoot)
	if err != nil {
		return nil, seriesStatsOut{}, err
	}
	rep, err := sr.ComputeStats()
	if err != nil {
		return nil, seriesStatsOut{}, err
	}
	fmtName := strings.ToLower(strings.TrimSpace(in.Format))
	if fmtName != "" && fmtName != statsFormatJSON {
		exported, fErr := stats.FormatUnits(rep.BookUnits, fmtName)
		if fErr != nil {
			return nil, seriesStatsOut{}, fErr
		}
		return nil, seriesStatsOut{Format: fmtName, Exported: exported}, nil
	}
	return nil, seriesStatsOut{Report: &rep, Format: statsFormatJSON}, nil
}

func (s *Server) handleReadChapter(
	_ context.Context,
	_ *mcp.CallToolRequest,
	in readChapterIn,
) (*mcp.CallToolResult, readChapterOut, error) {
	proj, err := s.openProject()
	if err != nil {
		return nil, readChapterOut{}, err
	}
	id, num, err := proj.ResolveChapter(in.Chapter)
	if err != nil {
		return nil, readChapterOut{}, err
	}
	ch, err := proj.LoadChapter(id, num)
	if err != nil {
		return nil, readChapterOut{}, err
	}
	var scID string
	var scNum int
	if len(ch.Scenes) > 0 {
		scID = ch.Scenes[0].ID
		scNum = ch.Scenes[0].GlobalNum
	}
	s.recordStudioSceneFocus(proj, ch.ID, scID, scNum, 0, "mcp:read_chapter", "")
	return nil, readChapterOut{Chapter: ch}, nil
}

func (s *Server) handleReadScene(
	_ context.Context,
	_ *mcp.CallToolRequest,
	in readSceneIn,
) (*mcp.CallToolResult, readSceneOut, error) {
	proj, err := s.openProject()
	if err != nil {
		return nil, readSceneOut{}, err
	}
	scenes, err := resolveScenesSpec(proj, in.Scenes)
	if err != nil {
		return nil, readSceneOut{}, err
	}
	if len(scenes) > 0 {
		s.recordStudioSceneFocus(
			proj, scenes[0].ChapterID, scenes[0].ID, scenes[0].GlobalNum, 0, "mcp:read_scene", "",
		)
	}
	return nil, readSceneOut{Scenes: scenes}, nil
}

func (s *Server) handleSceneBeats(
	ctx context.Context,
	_ *mcp.CallToolRequest,
	in sceneBeatsInput,
) (*mcp.CallToolResult, sceneBeatsOutput, error) {
	proj, err := s.openProject()
	if err != nil {
		return nil, sceneBeatsOutput{}, err
	}
	_, sc, err := proj.ResolveScene(in.Scene)
	if err != nil {
		return nil, sceneBeatsOutput{}, err
	}
	if in.ParagraphIndex != nil && (*in.ParagraphIndex < 0 || *in.ParagraphIndex >= len(sc.Paragraphs)) {
		return nil, sceneBeatsOutput{}, fmt.Errorf(
			"paragraphIndex %d out of range (scene has %d paragraphs)",
			*in.ParagraphIndex,
			len(sc.Paragraphs),
		)
	}

	g, err := bible.LoadGraph(proj)
	if err != nil || g == nil {
		g = &bible.Graph{Notes: map[string]core.Note{}}
	}
	var gz *linker.Gazetteer
	if len(g.Notes) > 0 {
		gz = linker.NewGazetteer(g)
	}

	summarizer := beats.NewSummarizer(beats.ConfigFromCore(proj.EffectiveBeatsConfig(), "", ""))
	if closer, ok := summarizer.(io.Closer); ok {
		defer func() { _ = closer.Close() }()
	}
	tagger := nlp.NewTagger()
	seg := forensic.NewSegmenter(nil, nil)

	out := sceneBeatsOutput{
		SceneID:    sc.ID,
		GlobalNum:  sc.GlobalNum,
		ChapterID:  sc.ChapterID,
		Title:      sc.Title,
		Paragraphs: make([]sceneBeatsParagraph, 0, len(sc.Paragraphs)),
	}
	for i, p := range sc.Paragraphs {
		if in.ParagraphIndex != nil && i != *in.ParagraphIndex {
			continue
		}
		if strings.TrimSpace(p.PlainText) == "" {
			continue
		}
		var mentions []linker.Mention
		if gz != nil {
			mentions = gz.ScanParagraph(p, nil)
		}
		tagged := tagger.TagParagraph(p.PlainText, seg)
		res, sumErr := summarizer.Summarize(ctx, beats.BuildParagraphInput(tagged, mentions, nil))
		if sumErr != nil {
			return nil, sceneBeatsOutput{}, sumErr
		}
		if len(res.Beats) == 0 {
			continue
		}
		out.Paragraphs = append(out.Paragraphs, sceneBeatsParagraph{
			ParagraphIndex: i,
			Beats:          res.Beats,
			OneLiner:       res.OneLiner,
			Source:         res.Source,
			Entities:       collectBeatEntities(mentions),
		})
	}
	return nil, out, nil
}

func collectBeatEntities(mentions []linker.Mention) []string {
	if len(mentions) == 0 {
		return nil
	}
	var entities []string
	for _, m := range mentions {
		label := strings.TrimSpace(m.Title)
		if label == "" {
			label = strings.TrimSpace(m.Surface)
		}
		if label == "" || slices.Contains(entities, label) {
			continue
		}
		entities = append(entities, label)
	}
	return entities
}

func (s *Server) handleListNotes(
	_ context.Context,
	_ *mcp.CallToolRequest,
	in listNotesIn,
) (*mcp.CallToolResult, listNotesOut, error) {
	proj, err := s.openProject()
	if err != nil {
		return nil, listNotesOut{}, err
	}
	g, err := bible.LoadGraph(proj)
	if err != nil {
		return nil, listNotesOut{}, err
	}
	return nil, listNotesOut{Notes: bible.ListNotes(g, core.NoteType(in.Type))}, nil
}

func (s *Server) handleReadNote(
	_ context.Context,
	_ *mcp.CallToolRequest,
	in readNoteIn,
) (*mcp.CallToolResult, readNoteOut, error) {
	proj, err := s.openProject()
	if err != nil {
		return nil, readNoteOut{}, err
	}
	g, err := bible.LoadGraph(proj)
	if err != nil {
		return nil, readNoteOut{}, err
	}
	n, ok := bible.ResolveNote(g, in.Note)
	if !ok {
		return nil, readNoteOut{}, fmt.Errorf("note %q not found", in.Note)
	}
	var edges []core.Edge
	for _, e := range g.Edges {
		if e.From == n.ID || e.To == n.ID {
			edges = append(edges, e)
		}
	}
	s.recordStudioNoteFocus(proj, n.ID, "mcp:read_note", "")
	return nil, readNoteOut{Note: n, Edges: edges}, nil
}

func openIndexAndEmbedder(ctx context.Context, proj *storage.Project) (*index.DB, rag.Embedder, error) {
	db, err := index.Open(ctx, proj.Root)
	if err != nil {
		return nil, nil, err
	}
	emb, err := rag.NewEmbedder(proj.EffectiveEmbedConfig())
	if err != nil {
		_ = db.Close()
		return nil, nil, err
	}
	return db, emb, nil
}

func (s *Server) handleSearchHybrid(
	ctx context.Context,
	_ *mcp.CallToolRequest,
	in searchIn,
) (*mcp.CallToolResult, searchOut, error) {
	proj, err := s.openProject()
	if err != nil {
		return nil, searchOut{}, err
	}
	db, emb, err := openIndexAndEmbedder(ctx, proj)
	if err != nil {
		return nil, searchOut{}, err
	}
	defer func() { _ = db.Close() }()
	if _, err := rag.IndexProject(ctx, proj, db, emb); err != nil {
		return nil, searchOut{}, err
	}
	hits, err := rag.HybridSearch(ctx, proj, db, emb, in.Query, rag.SearchOptions{
		Limit:      in.Limit,
		SourceType: in.SourceType,
	})
	if err != nil {
		return nil, searchOut{}, err
	}
	return nil, searchOut{Hits: hits}, nil
}

func (s *Server) handleGetDraftingContext(
	ctx context.Context,
	_ *mcp.CallToolRequest,
	in contextIn,
) (*mcp.CallToolResult, rag.DraftingContext, error) {
	proj, err := s.openProject()
	if err != nil {
		return nil, rag.DraftingContext{}, err
	}
	db, emb, err := openIndexAndEmbedder(ctx, proj)
	if err != nil {
		return nil, rag.DraftingContext{}, err
	}
	defer func() { _ = db.Close() }()
	_, _ = rag.IndexProject(ctx, proj, db, emb)
	pkt, err := rag.BuildDraftingContext(ctx, proj, db, emb, in.Scene, in.TailWords, in.RAGTopK)
	if err != nil {
		return nil, rag.DraftingContext{}, err
	}
	if ch, sc, sErr := proj.ResolveScene(in.Scene); sErr == nil {
		s.recordStudioSceneFocus(proj, ch.ID, sc.ID, sc.GlobalNum, 0, "mcp:get_drafting_context", "")
	}
	return nil, pkt, nil
}

func (s *Server) handleGetStats(
	_ context.Context,
	_ *mcp.CallToolRequest,
	_ emptyIn,
) (*mcp.CallToolResult, stats.ProjectStatsReport, error) {
	proj, err := s.openProject()
	if err != nil {
		return nil, stats.ProjectStatsReport{}, err
	}
	rep, err := stats.ComputeProjectStats(proj)
	if err != nil {
		return nil, stats.ProjectStatsReport{}, err
	}
	return nil, rep, nil
}

func (s *Server) handleGetGranularStats(
	_ context.Context,
	_ *mcp.CallToolRequest,
	in granularStatsIn,
) (*mcp.CallToolResult, granularStatsOut, error) {
	proj, err := s.openProject()
	if err != nil {
		return nil, granularStatsOut{}, err
	}
	rep, err := stats.ComputeGranularStats(proj, in.Framework)
	if err != nil {
		return nil, granularStatsOut{}, err
	}
	gran := stats.Granularity(strings.ToLower(strings.TrimSpace(in.Granularity)))
	if gran == "" {
		gran = stats.GranularityAll
	}
	fmtName := strings.ToLower(strings.TrimSpace(in.Format))
	if fmtName != "" && fmtName != statsFormatJSON {
		exported, fErr := stats.FormatUnits(rep.SelectUnits(gran), fmtName)
		if fErr != nil {
			return nil, granularStatsOut{}, fErr
		}
		return nil, granularStatsOut{Format: fmtName, Exported: exported}, nil
	}
	return nil, granularStatsOut{Report: &rep, Format: statsFormatJSON}, nil
}

func (s *Server) handleCompareStats(
	_ context.Context,
	_ *mcp.CallToolRequest,
	in compareStatsIn,
) (*mcp.CallToolResult, compareStatsOut, error) {
	proj, err := s.openProject()
	if err != nil {
		return nil, compareStatsOut{}, err
	}
	mode := strings.ToLower(strings.TrimSpace(in.Mode))
	if mode == "" {
		mode = "trajectory"
	}
	fmtName := strings.ToLower(strings.TrimSpace(in.Format))
	if fmtName == "" {
		fmtName = statsFormatJSON
	}
	if mode == "version" {
		return compareVersionStats(proj, in, fmtName)
	}
	rep, err := stats.ComputeGranularStats(proj, in.Framework)
	if err != nil {
		return nil, compareStatsOut{}, err
	}
	gran := stats.Granularity(strings.ToLower(strings.TrimSpace(in.Granularity)))
	if gran == "" || gran == stats.GranularityNovel || gran == stats.GranularityAll {
		gran = stats.GranularityScene
	}
	deltas := stats.ComputeSequentialTrajectory(rep.SelectUnits(gran))
	out := compareStatsOut{Mode: "trajectory", Granularity: string(gran), Format: fmtName}
	if fmtName != statsFormatJSON {
		exported, fErr := stats.FormatDeltas(deltas, fmtName)
		if fErr != nil {
			return nil, compareStatsOut{}, fErr
		}
		out.Exported = exported
		return nil, out, nil
	}
	out.Trajectory = deltas
	return nil, out, nil
}

func compareVersionStats(
	proj *storage.Project,
	in compareStatsIn,
	fmtName string,
) (*mcp.CallToolResult, compareStatsOut, error) {
	gran := stats.Granularity(strings.ToLower(strings.TrimSpace(in.Granularity)))
	if gran == "" {
		gran = stats.GranularityChapter
	}
	fromRef := firstNonEmpty(in.FromRef, "earliest")
	toRef := firstNonEmpty(in.ToRef, "working")
	cmp, err := stats.CompareVersions(proj, fromRef, toRef, gran)
	if err != nil {
		return nil, compareStatsOut{}, err
	}
	out := compareStatsOut{Mode: "version", Granularity: string(cmp.Granularity), Format: fmtName}
	if fmtName != statsFormatJSON {
		rows := cmp.UnitDeltas
		if len(rows) == 0 {
			rows = []stats.MetricDelta{cmp.Overall}
		}
		exported, fErr := stats.FormatDeltas(rows, fmtName)
		if fErr != nil {
			return nil, compareStatsOut{}, fErr
		}
		out.Exported = exported
		return nil, out, nil
	}
	out.VersionDiff = &cmp
	return nil, out, nil
}

func loadScenesForLint(proj *storage.Project, sceneSpec string) ([]core.Scene, string, error) {
	if sceneSpec != "" {
		_, sc, sErr := proj.ResolveScene(sceneSpec)
		if sErr != nil {
			return nil, "", sErr
		}
		return []core.Scene{sc}, fmt.Sprintf("scene:%d", sc.GlobalNum), nil
	}
	chs, cErr := proj.LoadAllChapters()
	if cErr != nil {
		return nil, "", cErr
	}
	var scenes []core.Scene
	for _, ch := range chs {
		scenes = append(scenes, ch.Scenes...)
	}
	return scenes, proj.Manifest.Title, nil
}

func (s *Server) handleLintProse(
	ctx context.Context,
	_ *mcp.CallToolRequest,
	in lintIn,
) (*mcp.CallToolResult, lint.CombinedReport, error) {
	proj, err := s.openProject()
	if err != nil {
		return nil, lint.CombinedReport{}, err
	}
	scenes, srcLabel, err := loadScenesForLint(proj, in.Scene)
	if err != nil {
		return nil, lint.CombinedReport{}, err
	}
	plain, _ := lint.JoinScenesForLint(scenes)
	var valeRep lint.ValeReport
	if in.RunVale {
		valeRep = lint.RunVale(ctx, proj.Root, plain, "", in.IncludeDialogue)
	}
	_, _ = lint.UpdateSidecarForScenes(proj.Root, scenes, valeRep, in.IncludeDialogue)
	mode := "skip"
	if in.IncludeDialogue {
		mode = "include"
	}
	if in.Scene != "" {
		if ch, sc, sErr := proj.ResolveScene(in.Scene); sErr == nil {
			s.recordStudioSceneFocus(proj, ch.ID, sc.ID, sc.GlobalNum, 0, "mcp:lint_prose", studiocore.LayerLint)
		}
	}
	return nil, lint.CombinedReport{
		Source:       srcLabel,
		DialogueMode: mode,
		Native:       lint.AnalyzeNative(plain, in.IncludeDialogue),
		Vale:         valeRep,
	}, nil
}

func (s *Server) handleForensicLint(
	_ context.Context,
	_ *mcp.CallToolRequest,
	in forensicLintIn,
) (*mcp.CallToolResult, forensic.Report, error) {
	proj, err := s.openProject()
	if err != nil {
		return nil, forensic.Report{}, err
	}
	includeDossiers := true
	if in.IncludeDossiers != nil {
		includeDossiers = *in.IncludeDossiers
	}
	rep, err := forensic.AnalyzeProject(proj, forensic.Options{
		Lang:            in.Lang,
		RulesPath:       in.RulesPath,
		IncludeDossiers: includeDossiers,
		MaxHotspots:     in.MaxHotspots,
		RuleFilter:      in.RuleFilter,
	})
	if err != nil {
		return nil, forensic.Report{}, err
	}
	return nil, rep, nil
}

func (s *Server) handleAuditProject(
	_ context.Context,
	_ *mcp.CallToolRequest,
	_ emptyIn,
) (*mcp.CallToolResult, auditOut, error) {
	proj, err := s.openProject()
	if err != nil {
		return nil, auditOut{}, err
	}
	g, err := bible.LoadGraph(proj)
	if err != nil {
		return nil, auditOut{}, err
	}
	chs, err := proj.LoadAllChapters()
	if err != nil {
		return nil, auditOut{}, err
	}
	issues := linker.AuditManuscriptHygiene(g, chs, defaultUncardedMinMentions)
	var orphans []string
	for _, o := range bible.OrphanNotes(g) {
		orphans = append(orphans, o.ID)
	}
	return nil, auditOut{Issues: issues, Orphans: orphans}, nil
}

func (s *Server) handleGetAttribution(
	_ context.Context,
	_ *mcp.CallToolRequest,
	in attributionIn,
) (*mcp.CallToolResult, attributionOut, error) {
	proj, err := s.openProject()
	if err != nil {
		return nil, attributionOut{}, err
	}
	if strings.TrimSpace(in.Target) == "" {
		rep, rErr := attribution.AnalyzeProject(proj)
		if rErr != nil {
			return nil, attributionOut{}, rErr
		}
		return nil, attributionOut{Report: &rep}, nil
	}
	idx, err := attribution.LoadIndex(proj)
	if err != nil {
		return nil, attributionOut{}, err
	}
	defAuthor := attribution.ResolveAuthor(proj, "")
	if ch, sc, sErr := proj.ResolveScene(in.Target); sErr == nil {
		s.recordStudioSceneFocus(
			proj,
			ch.ID,
			sc.ID,
			sc.GlobalNum,
			0,
			"mcp:get_attribution",
			studiocore.LayerAttribution,
		)
		sum, res := idx.AnalyzePlain(sc.ID, sc.Title, sc.PlainText, defAuthor)
		return nil, attributionOut{Summary: &sum, Sentences: res}, nil
	}
	g, err := bible.LoadGraph(proj)
	if err != nil {
		return nil, attributionOut{}, err
	}
	n, ok := bible.ResolveNote(g, in.Target)
	if !ok {
		return nil, attributionOut{}, fmt.Errorf("target %q not found", in.Target)
	}
	s.recordStudioNoteFocus(proj, n.ID, "mcp:get_attribution", studiocore.LayerAttribution)
	sum, res := idx.AnalyzePlain(attribution.NoteTargetID(n.ID), n.Title, attribution.NotePlainText(n), defAuthor)
	return nil, attributionOut{Summary: &sum, Sentences: res}, nil
}

func (s *Server) handleSyncProject(
	ctx context.Context,
	_ *mcp.CallToolRequest,
	in syncProjectIn,
) (*mcp.CallToolResult, novelsync.Result, error) {
	if err := s.authorize(TierMutate); err != nil {
		return nil, novelsync.Result{}, err
	}
	proj, err := s.openProject()
	if err != nil {
		return nil, novelsync.Result{}, err
	}
	author := firstNonEmpty(in.Author, s.author)
	res, err := novelsync.Sync(ctx, proj, novelsync.Options{
		Author:  author,
		HubPath: in.HubPath,
		UseGit:  in.UseGit,
		NoPush:  in.NoPush,
	})
	return nil, res, err
}

func (s *Server) handleListComments(
	_ context.Context,
	_ *mcp.CallToolRequest,
	in listCommentsIn,
) (*mcp.CallToolResult, listCommentsOut, error) {
	proj, err := s.openProject()
	if err != nil {
		return nil, listCommentsOut{}, err
	}
	all, err := comments.LoadComments(proj)
	if err != nil {
		return nil, listCommentsOut{}, err
	}
	return nil, listCommentsOut{
		Comments: comments.FilterComments(
			all,
			core.CommentScope(in.Scope),
			in.TargetID,
			core.CommentStatus(in.Status),
			in.Kind,
		),
	}, nil
}

func (s *Server) handleVisualizeGraph(
	_ context.Context,
	_ *mcp.CallToolRequest,
	in vizIn,
) (*mcp.CallToolResult, vizOut, error) {
	proj, err := s.openProject()
	if err != nil {
		return nil, vizOut{}, err
	}
	g, err := bible.LoadGraph(proj)
	if err != nil {
		return nil, vizOut{}, err
	}
	nts := make([]core.NoteType, 0, len(in.NodeTypes))
	for _, t := range in.NodeTypes {
		nts = append(nts, core.NoteType(t))
	}
	ecs := make([]core.EdgeCategory, 0, len(in.EdgeCategories))
	for _, c := range in.EdgeCategories {
		ecs = append(ecs, core.EdgeCategory(c))
	}
	opts := viz.GraphOptions{
		NodeTypes:      nts,
		EdgeCategories: ecs,
		CenterID:       in.CenterID,
		Depth:          in.Depth,
		ClusterBy:      in.ClusterBy,
	}
	if strings.EqualFold(in.Format, "mermaid") {
		out, vErr := viz.GenerateMermaid(g, opts)
		return nil, vizOut{Format: "mermaid", Output: out}, vErr
	}
	out, vErr := viz.GenerateDOT(g, opts)
	return nil, vizOut{Format: "dot", Output: out}, vErr
}

func (s *Server) handleAssembleAssetPrompt(
	_ context.Context,
	_ *mcp.CallToolRequest,
	in promptIn,
) (*mcp.CallToolResult, assets.PromptBundle, error) {
	proj, err := s.openProject()
	if err != nil {
		return nil, assets.PromptBundle{}, err
	}
	b, err := assets.AssemblePrompt(proj, in.Target, core.AssetSlot(in.Slot), in.Extra)
	return nil, b, err
}

func (s *Server) handleListSnapshots(
	_ context.Context,
	_ *mcp.CallToolRequest,
	_ emptyIn,
) (*mcp.CallToolResult, snapsOut, error) {
	proj, err := s.openProject()
	if err != nil {
		return nil, snapsOut{}, err
	}
	list, err := snapshot.ListSnapshots(proj)
	return nil, snapsOut{Snapshots: list}, err
}

func (s *Server) handleAddComment(
	ctx context.Context,
	_ *mcp.CallToolRequest,
	in addCommentIn,
) (*mcp.CallToolResult, core.Comment, error) {
	if err := s.authorize(TierAnnotate); err != nil {
		return nil, core.Comment{}, err
	}
	var created core.Comment
	err := s.withMutationLock(ctx, "comments", s.actor, func(proj *storage.Project) error {
		c, cErr := comments.AddComment(proj, core.Comment{
			Scope:            core.CommentScope(in.Scope),
			TargetID:         in.TargetID,
			SceneNum:         in.SceneNum,
			ParagraphIdx:     in.ParagraphIdx,
			SentenceIdx:      in.SentenceIdx,
			Quote:            in.Quote,
			Kind:             in.Kind,
			Severity:         in.Severity,
			Author:           in.Author,
			Body:             in.Body,
			SuggestedReplace: in.SuggestedReplace,
		})
		if cErr != nil {
			return cErr
		}
		created = c
		s.recordStudioCommentFocus(proj, created, "mcp:add_comment")
		return AppendJournal(proj, core.JournalEntry{
			Actor:   s.actor,
			Policy:  string(s.policy),
			Action:  "add_comment",
			Target:  created.ID,
			Summary: created.Body,
		})
	})
	return nil, created, err
}

func nonEmptyTagMap(in map[string]int) map[string]int {
	if len(in) == 0 {
		return nil
	}
	return in
}

func (s *Server) handleGetReviewTags(
	_ context.Context,
	_ *mcp.CallToolRequest,
	in getReviewTagsIn,
) (*mcp.CallToolResult, getReviewTagsOut, error) {
	proj, err := s.openProject()
	if err != nil {
		return nil, getReviewTagsOut{}, err
	}
	var filterTag core.ReviewTag
	if strings.TrimSpace(in.Tag) != "" {
		filterTag, err = comments.ParseReviewTag(in.Tag)
		if err != nil {
			return nil, getReviewTagsOut{}, err
		}
	}
	items, counts, err := comments.ListReviewTags(proj, in.Chapter, in.Scene, filterTag, in.IncludeResolved)
	if err != nil {
		return nil, getReviewTagsOut{}, err
	}
	return nil, getReviewTagsOut{
		Total:  len(items),
		Counts: counts,
		Items:  items,
	}, nil
}

func (s *Server) handleSetReviewTag(
	ctx context.Context,
	_ *mcp.CallToolRequest,
	in setReviewTagIn,
) (*mcp.CallToolResult, setReviewTagOut, error) {
	if err := s.authorize(TierAnnotate); err != nil {
		return nil, setReviewTagOut{}, err
	}
	var out setReviewTagOut
	err := s.withMutationLock(ctx, "comments", s.actor, func(proj *storage.Project) error {
		ch, sc, rErr := proj.ResolveScene(in.Scene)
		if rErr != nil {
			return rErr
		}
		if in.ParagraphIdx < 0 || in.ParagraphIdx >= len(sc.Paragraphs) {
			return fmt.Errorf(
				"paragraphIndex %d out of range [0, %d) for scene %s",
				in.ParagraphIdx, len(sc.Paragraphs), sc.ID,
			)
		}
		out = setReviewTagOut{
			ChapterID:     ch.ID,
			SceneID:       sc.ID,
			SceneNum:      sc.GlobalNum,
			ParagraphIdx:  in.ParagraphIdx,
			ParagraphText: sc.Paragraphs[in.ParagraphIdx].PlainText,
		}
		summary, aErr := s.applyReviewTagChange(proj, sc, in, &out)
		if aErr != nil {
			return aErr
		}
		if all, lErr := comments.LoadComments(proj); lErr == nil {
			out.Tags = comments.ParagraphReviewTags(all, sc, in.ParagraphIdx)
		}
		s.recordStudioSceneFocus(
			proj,
			ch.ID,
			sc.ID,
			sc.GlobalNum,
			in.ParagraphIdx,
			"mcp:set_review_tag",
			studiocore.LayerTags,
		)
		return AppendJournal(proj, core.JournalEntry{
			Actor:   s.actor,
			Policy:  string(s.policy),
			Action:  "set_review_tag",
			Target:  fmt.Sprintf("%s#p%d", sc.ID, in.ParagraphIdx),
			Summary: summary,
		})
	})
	return nil, out, err
}

func (s *Server) applyReviewTagChange(
	proj *storage.Project,
	sc core.Scene,
	in setReviewTagIn,
	out *setReviewTagOut,
) (string, error) {
	if in.Clear {
		var filterTag core.ReviewTag
		if strings.TrimSpace(in.Tag) != "" {
			parsed, err := comments.ParseReviewTag(in.Tag)
			if err != nil {
				return "", err
			}
			filterTag = parsed
		}
		cleared, err := comments.ClearParagraphReviewTags(proj, sc.ID, in.ParagraphIdx, filterTag)
		if err != nil {
			return "", err
		}
		out.Cleared = cleared
		return fmt.Sprintf("Cleared %d review tag(s) on %s ¶%d", cleared, sc.ID, in.ParagraphIdx), nil
	}
	tag, err := comments.ParseReviewTag(in.Tag)
	if err != nil {
		return "", err
	}
	c, err := comments.SetReviewTag(
		proj, sc.ID, in.ParagraphIdx, tag, firstNonEmpty(in.Author, s.author), in.Note,
	)
	if err != nil {
		return "", err
	}
	out.Comment = &c
	return fmt.Sprintf("Tagged %s ¶%d as %s", sc.ID, in.ParagraphIdx, tag), nil
}

func (s *Server) handleResolveComment(
	ctx context.Context,
	_ *mcp.CallToolRequest,
	in resolveCommentIn,
) (*mcp.CallToolResult, core.Comment, error) {
	if err := s.authorize(TierAnnotate); err != nil {
		return nil, core.Comment{}, err
	}
	var updated core.Comment
	err := s.withMutationLock(ctx, "comments", s.actor, func(proj *storage.Project) error {
		c, rErr := comments.ResolveComment(proj, in.CommentID, core.CommentStatus(in.Status))
		if rErr != nil {
			return rErr
		}
		updated = c
		return nil
	})
	return nil, updated, err
}

func (s *Server) handleApplyCommentSuggestion(
	ctx context.Context,
	_ *mcp.CallToolRequest,
	in applyCommentIn,
) (*mcp.CallToolResult, core.Comment, error) {
	if err := s.authorize(TierMutate); err != nil {
		return nil, core.Comment{}, err
	}
	var updated core.Comment
	err := s.withMutationLock(ctx, "comments", s.actor, func(proj *storage.Project) error {
		_, _ = attribution.StampUntrackedAsHuman(proj, nil, s.author)
		c, aErr := comments.ApplySuggestion(proj, in.CommentID)
		if aErr != nil {
			return aErr
		}
		updated = c
		s.recordStudioCommentFocus(proj, updated, "mcp:apply_comment_suggestion")
		if updated.SuggestedReplace != "" {
			_, _ = attribution.RecordDiff(
				proj,
				updated.TargetID,
				"",
				updated.SuggestedReplace,
				s.author,
				s.actor,
				attribution.ModeAI,
			)
		}
		return AppendJournal(proj, core.JournalEntry{
			Actor:   s.actor,
			Policy:  string(s.policy),
			Action:  "apply_comment_suggestion",
			Target:  in.CommentID,
			Summary: "Applied suggested replacement",
		})
	})
	return nil, updated, err
}

func markdownToParagraphs(proj *storage.Project, chID string, chNum int, md string) ([]core.Paragraph, error) {
	g, _ := bible.LoadGraph(proj)
	bodyMD := md
	if g != nil {
		bodyMD, _ = linker.ResolveExplicitLinks(g, bodyMD)
	}
	htmlStr, err := storage.MarkdownToNEOHTML(bodyMD)
	if err != nil {
		return nil, err
	}
	parsed, err := storage.ParseNEOHTML(chID, chNum, htmlStr)
	if err != nil {
		return nil, err
	}
	var out []core.Paragraph
	for _, ps := range parsed {
		out = append(out, ps.Paragraphs...)
	}
	return out, nil
}

func (s *Server) resolveSceneChapterID(sceneSpec string) (string, error) {
	projProbe, err := s.openProject()
	if err != nil {
		return "", err
	}
	chProbe, _, err := projProbe.ResolveScene(sceneSpec)
	if err != nil {
		return "", err
	}
	return chProbe.ID, nil
}

func (s *Server) handleWriteScene(
	ctx context.Context,
	_ *mcp.CallToolRequest,
	in writeSceneIn,
) (*mcp.CallToolResult, writeSceneOut, error) {
	if err := s.authorize(TierMutate); err != nil {
		return nil, writeSceneOut{}, err
	}
	chID, err := s.resolveSceneChapterID(in.Scene)
	if err != nil {
		return nil, writeSceneOut{}, err
	}
	var out writeSceneOut
	err = s.withMutationLock(
		ctx,
		"chapter:"+chID,
		firstNonEmpty(in.LeaseOwner, s.actor),
		func(proj *storage.Project) error {
			res, wErr := s.applySceneWrite(proj, in)
			if wErr != nil {
				return wErr
			}
			out = res
			return nil
		},
	)
	return nil, out, err
}

func (s *Server) applySceneWrite(proj *storage.Project, in writeSceneIn) (writeSceneOut, error) {
	ch, sc, err := proj.ResolveScene(in.Scene)
	if err != nil {
		return writeSceneOut{}, err
	}
	if _, vErr := snapshot.SaveChapterVersion(proj, ch.ID, "pre-write-"+sc.ID); vErr != nil {
		return writeSceneOut{}, vErr
	}
	newParas, err := markdownToParagraphs(proj, ch.ID, ch.Number, in.Markdown)
	if err != nil {
		return writeSceneOut{}, err
	}
	idx := sc.SceneInChap - 1
	beforePlain := ch.Scenes[idx].PlainText
	_, _ = attribution.StampTargetUntrackedAsHuman(proj, sc.ID, beforePlain, s.author)
	if strings.EqualFold(in.Mode, "append") {
		ch.Scenes[idx].Paragraphs = append(ch.Scenes[idx].Paragraphs, newParas...)
	} else {
		if strings.TrimSpace(ch.Scenes[idx].PlainText) != "" {
			_ = snapshot.RecordDarling(proj, ch.ID, ch.Title, ch.Scenes[idx].HTML, ch.Scenes[idx].PlainText)
		}
		ch.Scenes[idx].Paragraphs = newParas
	}
	incomingHTML := storage.RenderNEOHTML(ch.Scenes)
	baseHTML, _ := snapshot.LatestChapterVersion(proj, ch.ID)
	mergedHTML, conflicts, err := lock.MergeOrVerify(ch.ID, baseHTML, ch.RawContent, incomingHTML, in.ExpectedHash)
	if err != nil {
		return writeSceneOut{}, fmt.Errorf("%w (conflicts: %d)", err, len(conflicts))
	}
	mergedScenes, err := storage.ParseNEOHTML(ch.ID, ch.Number, mergedHTML)
	if err != nil {
		return writeSceneOut{}, err
	}
	newHash, err := proj.SaveChapter(ch.ID, mergedScenes)
	if err != nil {
		return writeSceneOut{}, err
	}
	if idx < len(mergedScenes) {
		_, _ = attribution.RecordDiff(
			proj, sc.ID, beforePlain, mergedScenes[idx].PlainText,
			s.author, s.actor, attribution.ModeAI,
		)
	}
	totalWords, _ := proj.RecalcWordCount()
	reanchorSavedComments(proj, ch.ID, ch.Number)
	s.recordStudioSceneFocus(proj, ch.ID, sc.ID, sc.GlobalNum, 0, "mcp:write_scene", "")
	if jErr := AppendJournal(proj, core.JournalEntry{
		Actor:   s.actor,
		Policy:  string(s.policy),
		Action:  "write_scene",
		Target:  sc.ID,
		Summary: fmt.Sprintf("Updated scene %s (%s)", sc.ID, firstNonEmpty(in.Mode, "replace")),
	}); jErr != nil {
		return writeSceneOut{}, jErr
	}
	return writeSceneOut{
		ChapterID:   ch.ID,
		SceneID:     sc.ID,
		ContentHash: newHash,
		WordCount:   totalWords,
	}, nil
}

func reanchorSavedComments(proj *storage.Project, chID string, chNum int) {
	cmts, err := comments.LoadComments(proj)
	if err != nil || len(cmts) == 0 {
		return
	}
	reloadedCh, _ := proj.LoadChapter(chID, chNum)
	comments.ReanchorChapterComments(cmts, reloadedCh)
	_ = comments.SaveComments(proj, cmts)
}

func (s *Server) handleReplacePassage(
	ctx context.Context,
	_ *mcp.CallToolRequest,
	in replacePassageIn,
) (*mcp.CallToolResult, writeSceneOut, error) {
	if err := s.authorize(TierMutate); err != nil {
		return nil, writeSceneOut{}, err
	}
	chID, err := s.resolveSceneChapterID(in.Scene)
	if err != nil {
		return nil, writeSceneOut{}, err
	}
	var out writeSceneOut
	err = s.withMutationLock(
		ctx,
		"chapter:"+chID,
		firstNonEmpty(in.LeaseOwner, s.actor),
		func(proj *storage.Project) error {
			res, rErr := s.applyPassageReplace(proj, in)
			if rErr != nil {
				return rErr
			}
			out = res
			return nil
		},
	)
	return nil, out, err
}

func (s *Server) applyPassageReplace(proj *storage.Project, in replacePassageIn) (writeSceneOut, error) {
	ch, sc, err := proj.ResolveScene(in.Scene)
	if err != nil {
		return writeSceneOut{}, err
	}
	if in.ExpectedHash != "" && ch.ContentHash != in.ExpectedHash {
		return writeSceneOut{}, fmt.Errorf("%w: chapter %s hash changed", lock.ErrConflict, ch.ID)
	}
	if _, vErr := snapshot.SaveChapterVersion(proj, ch.ID, "pre-replace-"+sc.ID); vErr != nil {
		return writeSceneOut{}, vErr
	}
	idx := sc.SceneInChap - 1
	if !strings.Contains(ch.Scenes[idx].PlainText, in.Quote) {
		return writeSceneOut{}, fmt.Errorf("quote not found in scene %s", sc.ID)
	}
	_ = snapshot.RecordDarling(proj, ch.ID, ch.Title, "<p>"+in.Quote+"</p>", in.Quote)
	beforePlain := ch.Scenes[idx].PlainText
	_, _ = attribution.StampTargetUntrackedAsHuman(proj, sc.ID, beforePlain, s.author)
	updatedPlain := strings.Replace(beforePlain, in.Quote, in.Replacement, 1)
	newParas, err := markdownToParagraphs(proj, ch.ID, ch.Number, updatedPlain)
	if err != nil {
		return writeSceneOut{}, err
	}
	ch.Scenes[idx].Paragraphs = newParas
	newHash, err := proj.SaveChapter(ch.ID, ch.Scenes)
	if err != nil {
		return writeSceneOut{}, err
	}
	if reloaded, rErr := proj.LoadChapter(ch.ID, ch.Number); rErr == nil && idx < len(reloaded.Scenes) {
		_, _ = attribution.RecordDiff(
			proj, sc.ID, beforePlain, reloaded.Scenes[idx].PlainText,
			s.author, s.actor, attribution.ModeAI,
		)
	}
	totalWords, _ := proj.RecalcWordCount()
	s.recordStudioSceneFocus(proj, ch.ID, sc.ID, sc.GlobalNum, 0, "mcp:replace_passage", "")
	if jErr := AppendJournal(proj, core.JournalEntry{
		Actor:   s.actor,
		Policy:  string(s.policy),
		Action:  "replace_passage",
		Target:  sc.ID,
		Summary: "Replaced passage in " + sc.ID,
	}); jErr != nil {
		return writeSceneOut{}, jErr
	}
	return writeSceneOut{
		ChapterID:   ch.ID,
		SceneID:     sc.ID,
		ContentHash: newHash,
		WordCount:   totalWords,
	}, nil
}

func (s *Server) handleSetSceneSheet(
	ctx context.Context,
	_ *mcp.CallToolRequest,
	in setSheetIn,
) (*mcp.CallToolResult, core.SceneSheet, error) {
	if err := s.authorize(TierMutate); err != nil {
		return nil, core.SceneSheet{}, err
	}
	var saved core.SceneSheet
	err := s.withMutationLock(ctx, "sheets", s.actor, func(proj *storage.Project) error {
		ch, sc, rErr := proj.ResolveScene(in.Scene)
		if rErr != nil {
			return rErr
		}
		sheets, err := proj.LoadSceneSheets(ch.ID)
		if err != nil {
			return err
		}
		sh, found := findSceneSheet(sheets, ch.ID, sc.ID, sc.SceneInChap)
		mergeSceneSheetFields(&sh, in)
		if found >= 0 {
			sheets[found] = sh
		} else {
			sheets = append(sheets, sh)
		}
		saved = sh
		return proj.SaveSceneSheets(ch.ID, sheets)
	})
	return nil, saved, err
}

func findSceneSheet(sheets []core.SceneSheet, chID, scID string, sceneInChap int) (core.SceneSheet, int) {
	for i := range sheets {
		if sheets[i].SceneInChap == sceneInChap {
			return sheets[i], i
		}
	}
	return core.SceneSheet{
		ID:          scID,
		ChapterID:   chID,
		SceneInChap: sceneInChap,
	}, -1
}

func mergeSceneSheetFields(sh *core.SceneSheet, in setSheetIn) {
	if in.Title != "" {
		sh.Title = in.Title
	}
	if in.Synopsis != "" {
		sh.Synopsis = in.Synopsis
	}
	if in.Status != "" {
		sh.Status = core.SceneStatus(in.Status)
	}
	if in.POV != "" {
		sh.POV = in.POV
	}
	if in.LocationID != "" {
		sh.LocationID = in.LocationID
	}
	if len(in.CastIDs) > 0 {
		sh.CastIDs = in.CastIDs
	}
	if in.Goal != "" {
		sh.Goal = in.Goal
	}
	if in.Conflict != "" {
		sh.Conflict = in.Conflict
	}
	if in.Turn != "" {
		sh.Turn = in.Turn
	}
	if in.Change != "" {
		sh.Change = in.Change
	}
	if in.Polarity != "" {
		sh.Polarity = core.Polarity(in.Polarity)
	}
	if in.CausalLink != "" {
		sh.CausalLink = in.CausalLink
	}
}

func (s *Server) handleCreateChapter(
	ctx context.Context,
	_ *mcp.CallToolRequest,
	in createChapterIn,
) (*mcp.CallToolResult, createChapterOut, error) {
	if err := s.authorize(TierMutate); err != nil {
		return nil, createChapterOut{}, err
	}
	var chID string
	err := s.withMutationLock(ctx, "manifest", s.actor, func(proj *storage.Project) error {
		id, cErr := proj.CreateChapter(in.Title, in.BeforeChapterID)
		if cErr != nil {
			return cErr
		}
		chID = id
		return AppendJournal(proj, core.JournalEntry{
			Actor:   s.actor,
			Policy:  string(s.policy),
			Action:  "create_chapter",
			Target:  id,
			Summary: "Created chapter " + in.Title,
		})
	})
	return nil, createChapterOut{ChapterID: chID}, err
}

func (s *Server) handleUpsertNote(
	ctx context.Context,
	_ *mcp.CallToolRequest,
	in upsertNoteIn,
) (*mcp.CallToolResult, core.Note, error) {
	if err := s.authorize(TierMutate); err != nil {
		return nil, core.Note{}, err
	}
	var saved core.Note
	err := s.withMutationLock(ctx, "bible", s.actor, func(proj *storage.Project) error {
		g, err := bible.LoadGraph(proj)
		if err != nil {
			return err
		}
		var prevBody string
		if in.ID != "" {
			if existing, ok := g.Notes[in.ID]; ok {
				prevBody = existing.Body
			}
		} else if existing, ok := bible.ResolveNote(g, in.Title); ok {
			prevBody = existing.Body
		}
		n, uErr := bible.UpsertNote(proj, g, core.Note{
			ID:                in.ID,
			Type:              core.NoteType(in.Type),
			Title:             in.Title,
			Aliases:           in.Aliases,
			ContextualAliases: in.ContextualAliases,
			Fields:            in.Fields,
			InjectInContext:   in.InjectInContext,
			Body:              in.Body,
		})
		if uErr != nil {
			return uErr
		}
		saved = n
		if prevBody != "" {
			_, _ = attribution.StampTargetUntrackedAsHuman(proj, attribution.NoteTargetID(saved.ID), prevBody, s.author)
		}
		_, _ = attribution.RecordDiff(
			proj, attribution.NoteTargetID(saved.ID), prevBody, saved.Body,
			s.author, s.actor, attribution.ModeAI,
		)
		s.recordStudioNoteFocus(proj, saved.ID, "mcp:upsert_note", "")
		return AppendJournal(proj, core.JournalEntry{
			Actor:   s.actor,
			Policy:  string(s.policy),
			Action:  "upsert_note",
			Target:  saved.ID,
			Summary: fmt.Sprintf("Upserted %s note %q", saved.Type, saved.Title),
		})
	})
	return nil, saved, err
}

func (s *Server) handleDeriveBible(
	ctx context.Context,
	_ *mcp.CallToolRequest,
	in deriveBibleIn,
) (*mcp.CallToolResult, interop.DeriveResult, error) {
	if err := s.authorize(TierMutate); err != nil {
		return nil, interop.DeriveResult{}, err
	}
	var res interop.DeriveResult
	err := s.withMutationLock(ctx, "bible", s.actor, func(proj *storage.Project) error {
		dRes, dErr := interop.DeriveBibleAndLinks(proj, interop.DeriveOptions{
			MinMentions:    in.MinMentions,
			AutoLinkProse:  in.AutoLinkProse,
			PopulateSheets: in.PopulateSheets,
		})
		if dErr != nil {
			return dErr
		}
		res = dRes
		if g, gErr := bible.LoadGraph(proj); gErr == nil {
			for _, ent := range res.Entities {
				if n, ok := g.Notes[ent.ID]; ok {
					_, _ = attribution.RecordDiff(
						proj, attribution.NoteTargetID(n.ID), "", n.Body,
						s.author, s.actor, attribution.ModeAI,
					)
				}
			}
		}
		return AppendJournal(proj, core.JournalEntry{
			Actor:   s.actor,
			Policy:  string(s.policy),
			Action:  "derive_bible",
			Target:  "bible",
			Summary: fmt.Sprintf("Derived %d notes and %d edges", res.NotesCreated, res.EdgesCreated),
		})
	})
	return nil, res, err
}

func (s *Server) handleLinkEntities(
	ctx context.Context,
	_ *mcp.CallToolRequest,
	in linkIn,
) (*mcp.CallToolResult, core.Edge, error) {
	if err := s.authorize(TierMutate); err != nil {
		return nil, core.Edge{}, err
	}
	var saved core.Edge
	err := s.withMutationLock(ctx, "links", s.actor, func(proj *storage.Project) error {
		g, err := bible.LoadGraph(proj)
		if err != nil {
			return err
		}
		e, aErr := bible.AddOrUpdateEdge(proj, g, core.Edge{
			ID:           in.ID,
			From:         in.From,
			To:           in.To,
			Category:     core.EdgeCategory(in.Category),
			Label:        in.Label,
			History:      in.History,
			Stakes:       in.Stakes,
			Evolution:    in.Evolution,
			SetupSceneID: in.SetupSceneID,
		})
		if aErr != nil {
			return aErr
		}
		saved = e
		return nil
	})
	return nil, saved, err
}

func (s *Server) handleAssignOutlineBeat(
	ctx context.Context,
	_ *mcp.CallToolRequest,
	in assignBeatIn,
) (*mcp.CallToolResult, outline.Outline, error) {
	if err := s.authorize(TierMutate); err != nil {
		return nil, outline.Outline{}, err
	}
	var out outline.Outline
	err := s.withMutationLock(ctx, "outline", s.actor, func(proj *storage.Project) error {
		o, aErr := outline.AssignSceneToBeat(proj, in.Framework, in.SceneID, in.BeatID)
		if aErr != nil {
			return aErr
		}
		out = o
		return nil
	})
	return nil, out, err
}

func (s *Server) handleCreateSnapshot(
	ctx context.Context,
	_ *mcp.CallToolRequest,
	in snapIn,
) (*mcp.CallToolResult, snapshot.Info, error) {
	if err := s.authorize(TierMutate); err != nil {
		return nil, snapshot.Info{}, err
	}
	var info snapshot.Info
	err := s.withMutationLock(ctx, "snapshot", s.actor, func(proj *storage.Project) error {
		sn, sErr := snapshot.CreateSnapshot(proj, in.Kind)
		if sErr != nil {
			return sErr
		}
		info = sn
		return nil
	})
	return nil, info, err
}

func (s *Server) handleStampAttribution(
	ctx context.Context,
	_ *mcp.CallToolRequest,
	in stampAttributionIn,
) (*mcp.CallToolResult, stampAttributionOut, error) {
	if err := s.authorize(TierMutate); err != nil {
		return nil, stampAttributionOut{}, err
	}
	mode := attribution.Mode(strings.ToLower(strings.TrimSpace(in.Mode)))
	if mode == "" {
		mode = attribution.ModeAI
	}
	var out stampAttributionOut
	err := s.withMutationLock(ctx, "attribution", s.actor, func(proj *storage.Project) error {
		author := attribution.ResolveAuthor(proj, firstNonEmpty(in.Author, s.author))
		n, sErr := attribution.StampAll(proj, mode, author, s.actor)
		if sErr != nil {
			return sErr
		}
		out = stampAttributionOut{
			StampedSentences: n,
			Mode:             string(mode),
			Author:           author,
		}
		return AppendJournal(proj, core.JournalEntry{
			Actor:   s.actor,
			Policy:  string(s.policy),
			Action:  "stamp_attribution",
			Target:  "project",
			Summary: fmt.Sprintf("Stamped %d sentence(s) as %s (%s)", n, mode, author),
		})
	})
	return nil, out, err
}

func (s *Server) handleAcquireLock(
	ctx context.Context,
	_ *mcp.CallToolRequest,
	in leaseIn,
) (*mcp.CallToolResult, lock.Lease, error) {
	lm := lock.NewManager(s.projectRoot)
	ttl := defaultLeaseTTL
	if in.TTLSec > 0 {
		ttl = time.Duration(in.TTLSec) * time.Second
	}
	l, err := lm.AcquireLease(ctx, in.Resource, in.Owner, ttl)
	return nil, l, err
}

func (s *Server) handleReleaseLock(
	ctx context.Context,
	_ *mcp.CallToolRequest,
	in releaseIn,
) (*mcp.CallToolResult, releaseOut, error) {
	lm := lock.NewManager(s.projectRoot)
	if err := lm.ReleaseLease(ctx, in.Resource, in.Token); err != nil {
		return nil, releaseOut{}, err
	}
	return nil, releaseOut{Released: true}, nil
}

func parseSceneSelection(spec string) (map[int]bool, error) {
	selected := make(map[int]bool)
	for part := range strings.SplitSeq(spec, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		if loS, hiS, ok := strings.Cut(part, "-"); ok {
			lo, err1 := strconv.Atoi(strings.TrimSpace(loS))
			hi, err2 := strconv.Atoi(strings.TrimSpace(hiS))
			if err1 != nil || err2 != nil {
				return nil, fmt.Errorf("invalid scene range %q", part)
			}
			if lo > hi {
				lo, hi = hi, lo
			}
			for n := lo; n <= hi; n++ {
				selected[n] = true
			}
			continue
		}
		n, err := strconv.Atoi(part)
		if err != nil {
			return nil, fmt.Errorf("invalid scene number %q", part)
		}
		selected[n] = true
	}
	return selected, nil
}

func resolveScenesSpec(proj *storage.Project, spec string) ([]core.Scene, error) {
	spec = strings.TrimSpace(spec)
	if spec == "" {
		return nil, errors.New("empty scenes selector")
	}
	// If single non-range/non-comma reference, resolve directly.
	if !strings.ContainsAny(spec, ",-") {
		_, sc, err := proj.ResolveScene(spec)
		if err != nil {
			return nil, err
		}
		return []core.Scene{sc}, nil
	}
	selected, err := parseSceneSelection(spec)
	if err != nil {
		return nil, err
	}
	chapters, err := proj.LoadAllChapters()
	if err != nil {
		return nil, err
	}
	var out []core.Scene
	for _, ch := range chapters {
		for _, sc := range ch.Scenes {
			if selected[sc.GlobalNum] {
				out = append(out, sc)
			}
		}
	}
	return out, nil
}

func firstNonEmpty(a, b string) string {
	if strings.TrimSpace(a) != "" {
		return a
	}
	return b
}
