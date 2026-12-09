package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/darkliquid/novel/pkg/core"
	"github.com/darkliquid/novel/pkg/names"
	"github.com/darkliquid/novel/pkg/setting"
	"github.com/darkliquid/novel/pkg/storage"
)

const (
	fixModePlan     = "plan"
	fixModeComments = "comments"
	fixModeApply    = "apply"

	denylistActionList   = "list"
	denylistActionAdd    = "add"
	denylistActionRemove = "remove"

	denylistScopeGlobal  = "global"
	denylistScopeSetting = "setting"
	denylistScopeSeries  = "series"
	denylistScopeBook    = "book"
)

type (
	settingInfoIn struct {
		SettingPath string `json:"setting_path,omitempty" jsonschema:"Optional setting directory or @alias; defaults to active project's linked settings"`
	}
	settingDetail struct {
		ID          string                    `json:"id"`
		Title       string                    `json:"title"`
		Description string                    `json:"description,omitempty"`
		Root        string                    `json:"root"`
		Tags        []string                  `json:"tags,omitempty"`
		Books       []core.SettingBookEntry   `json:"books,omitempty"`
		Series      []core.SettingSeriesEntry `json:"series,omitempty"`
		WritePolicy core.WritePolicy          `json:"writePolicy,omitempty"`
	}
	settingInfoOut struct {
		Settings []settingDetail `json:"settings"`
		Warnings []string        `json:"warnings,omitempty"`
	}

	settingCheckIn struct {
		SettingPath string `json:"setting_path,omitempty" jsonschema:"Optional setting directory or @alias; defaults to checking the active book"`
		ScanProse   bool   `json:"scan_prose,omitempty"   jsonschema:"Also scan manuscript prose for proper nouns"`
	}

	settingAuditDossierIn struct {
		SettingFilter string `json:"setting_filter,omitempty" jsonschema:"Optional setting ID or scope filter"`
		MaxExcerpts   int    `json:"max_excerpts,omitempty"   jsonschema:"Maximum prose excerpts to include (default 25)"`
	}

	namesListIn struct {
		SettingPath string `json:"setting_path,omitempty" jsonschema:"Optional setting directory or @alias; defaults to active book"`
		NoteType    string `json:"note_type,omitempty"    jsonschema:"Optional Story Bible note type filter (character, location, faction, etc.)"`
		ScanProse   bool   `json:"scan_prose,omitempty"   jsonschema:"Also scan manuscript prose for proper nouns"`
	}
	namesListOut struct {
		Books   []string          `json:"books,omitempty"`
		Entries []names.NameEntry `json:"entries"`
	}

	namesLookupIn struct {
		Query       string `json:"query"                  jsonschema:"Name or distinctive token to search for"`
		SettingPath string `json:"setting_path,omitempty" jsonschema:"Optional setting directory or @alias; defaults to active book"`
		ScanProse   bool   `json:"scan_prose,omitempty"   jsonschema:"Also scan manuscript prose for proper nouns"`
	}
	namesLookupOut struct {
		Query   string            `json:"query"`
		Matches []names.NameEntry `json:"matches"`
	}

	namesCollisionsIn struct {
		SettingPath string `json:"setting_path,omitempty" jsonschema:"Optional setting directory or @alias; defaults to active book"`
		ScanProse   bool   `json:"scan_prose,omitempty"   jsonschema:"Also scan manuscript prose for proper nouns"`
	}
	namesCollisionsOut struct {
		Collisions []names.Collision `json:"collisions"`
	}

	denylistCheckIn struct {
		SettingPath string `json:"setting_path,omitempty" jsonschema:"Optional setting directory or @alias; defaults to active book"`
		ScanProse   bool   `json:"scan_prose,omitempty"   jsonschema:"Also scan manuscript prose for proper nouns"`
	}
	denylistCheckOut struct {
		Hits []names.DenylistHit `json:"hits"`
	}

	settingBuildIn struct {
		SettingPath string   `json:"setting_path"          jsonschema:"Directory path or @alias for the shared setting"`
		Title       string   `json:"title,omitempty"       jsonschema:"Human-readable setting title (when initializing)"`
		Description string   `json:"description,omitempty" jsonschema:"Setting description (when initializing)"`
		Tags        []string `json:"tags,omitempty"        jsonschema:"Optional tags (e.g. sci-fi, alt-history)"`
		FromPaths   []string `json:"from_paths,omitempty"  jsonschema:"Book or series paths to link and analyze"`
	}

	settingAddIn struct {
		SettingPath string `json:"setting_path"          jsonschema:"Setting directory path or @alias"`
		TargetPath  string `json:"target_path,omitempty" jsonschema:"Book or series path to link (defaults to active book)"`
	}
	settingAddOut struct {
		SettingID   string               `json:"settingId"`
		SettingRoot string               `json:"settingRoot"`
		AddedBooks  []string             `json:"addedBooks"`
		CheckReport *setting.CheckReport `json:"checkReport,omitempty"`
	}

	settingPromoteIn struct {
		SettingPath  string   `json:"setting_path"            jsonschema:"Setting directory path or @alias"`
		NoteIDs      []string `json:"note_ids,omitempty"      jsonschema:"Explicit note IDs or titles to promote; omit to use analyzed candidates"`
		SharedOnly   bool     `json:"shared_only,omitempty"   jsonschema:"Only promote entities shared across 2+ member books"`
		KeepOverlays bool     `json:"keep_overlays,omitempty" jsonschema:"Keep book-local note files as overlays after promoting"`
		DryRun       bool     `json:"dry_run,omitempty"       jsonschema:"Preview promotion without modifying disk"`
	}

	renameFixIn struct {
		BookRoot    string `json:"bookRoot,omitempty"    jsonschema:"Target book directory (defaults to active book)"`
		BookID      string `json:"bookId,omitempty"`
		EntityID    string `json:"entityId,omitempty"`
		From        string `json:"from"                  jsonschema:"Original name to replace"`
		To          string `json:"to"                    jsonschema:"Replacement name"`
		Reason      string `json:"reason,omitempty"`
		SuggestedBy string `json:"suggestedBy,omitempty"`
	}
	canonSyncFixIn struct {
		BookRoot     string `json:"bookRoot,omitempty"     jsonschema:"Target book directory (defaults to active book)"`
		SettingRoot  string `json:"settingRoot,omitempty"  jsonschema:"Target setting directory"`
		EntityID     string `json:"entityId"               jsonschema:"Note ID to synchronize"`
		Field        string `json:"field"                  jsonschema:"Frontmatter field name"`
		BookValue    string `json:"bookValue,omitempty"`
		SettingValue string `json:"settingValue,omitempty"`
		Direction    string `json:"direction,omitempty"    jsonschema:"to_book (default) | to_setting"`
	}
	settingFixIn struct {
		Mode           string           `json:"mode,omitempty"            jsonschema:"plan (default) | comments | apply"`
		SettingPath    string           `json:"setting_path,omitempty"    jsonschema:"Optional setting directory or @alias; defaults to active book"`
		ScanProse      bool             `json:"scan_prose,omitempty"      jsonschema:"Include prose proper-noun scanning during plan/comments"`
		UseSuggestions bool             `json:"use_suggestions,omitempty" jsonschema:"Populate denylist suggestion replacements in plan mode"`
		Renames        []renameFixIn    `json:"renames,omitempty"         jsonschema:"Explicit rename fixes to execute when mode=apply"`
		CanonSyncs     []canonSyncFixIn `json:"canon_syncs,omitempty"     jsonschema:"Explicit canon sync fixes to execute when mode=apply"`
	}
	settingFixOut struct {
		Mode            string               `json:"mode"`
		Plan            *setting.FixPlan     `json:"plan,omitempty"`
		CommentsWritten int                  `json:"commentsWritten,omitempty"`
		ApplyResult     *setting.ApplyResult `json:"applyResult,omitempty"`
	}

	denylistManageIn struct {
		Action        string   `json:"action,omitempty"         jsonschema:"list (default) | add | remove"`
		Scope         string   `json:"scope,omitempty"          jsonschema:"global | setting | series | book"`
		SettingPath   string   `json:"setting_path,omitempty"   jsonschema:"Setting directory or @alias when scope=setting"`
		Pattern       string   `json:"pattern,omitempty"        jsonschema:"Pattern to add or remove"`
		Match         string   `json:"match,omitempty"          jsonschema:"token (default) | exact | regex"`
		CaseSensitive bool     `json:"case_sensitive,omitempty" jsonschema:"Match pattern case-sensitively"`
		Types         []string `json:"types,omitempty"          jsonschema:"Optional note types filter"`
		Books         []string `json:"books,omitempty"          jsonschema:"Optional book IDs filter"`
		Series        []string `json:"series,omitempty"         jsonschema:"Optional series IDs filter"`
		Settings      []string `json:"settings,omitempty"       jsonschema:"Optional setting IDs filter"`
		Reason        string   `json:"reason,omitempty"         jsonschema:"Reason for rule or allow entry"`
		Suggest       []string `json:"suggest,omitempty"        jsonschema:"Suggested replacement names"`
		RuleID        string   `json:"rule_id,omitempty"        jsonschema:"Rule ID to assign on add or match on remove"`
		EntityIDs     []string `json:"entity_ids,omitempty"     jsonschema:"If provided with action=add, adds an allow exemption instead of a rule"`
	}
	denylistManageOut struct {
		Action  string               `json:"action"`
		Scope   string               `json:"scope"`
		Path    string               `json:"path,omitempty"`
		Rules   []names.DenylistRule `json:"rules,omitempty"`
		Allow   []names.AllowEntry   `json:"allow,omitempty"`
		Removed int                  `json:"removed,omitempty"`
	}
)

func (s *Server) registerSettingAndNameTools() {
	s.registerSettingReadTools()
	s.registerSettingMutationTools()
}

func (s *Server) registerSettingReadTools() {
	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "setting_info",
		Description: "Inspect the active project's linked shared settings or a specific setting path (members, tags, unresolved warnings).",
		Annotations: readOnlyAnnotations(),
	}, s.handleSettingInfo)
	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "setting_check",
		Description: "Run deterministic compatibility, geography, name-collision, and denylist checks on the active book or a shared setting.",
		Annotations: readOnlyAnnotations(),
	}, s.handleSettingCheck)
	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "setting_audit_dossier",
		Description: "Build a token-budgeted prose-vs-setting dossier with canonical facts, spatial edges, and ranked excerpts for semantic review.",
		Annotations: readOnlyAnnotations(),
	}, s.handleSettingAuditDossier)
	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "names_list",
		Description: "List Name Registry entries (Bible titles, aliases, and optional prose proper nouns) for the active book or a setting.",
		Annotations: readOnlyAnnotations(),
	}, s.handleNamesList)
	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "names_lookup",
		Description: "Look up a name or distinctive token across the active book or a shared setting.",
		Annotations: readOnlyAnnotations(),
	}, s.handleNamesLookup)
	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "names_collisions",
		Description: "Detect exact normalized name collisions and shared distinctive-token collisions across the book or setting.",
		Annotations: readOnlyAnnotations(),
	}, s.handleNamesCollisions)
	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "denylist_check",
		Description: "Evaluate layered name denylists (global, setting, series, book) against the active book or a shared setting.",
		Annotations: readOnlyAnnotations(),
	}, s.handleDenylistCheck)
}

func (s *Server) registerSettingMutationTools() {
	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "setting_build",
		Description: "Initialize or update a shared setting from one or more books/series and analyze promotion candidates.",
		Annotations: toolAnnotations(false, false, true, false),
	}, s.handleSettingBuild)
	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "setting_add",
		Description: "Link a book or series (defaulting to the active book) into a shared setting and run preflight compatibility checks.",
		Annotations: toolAnnotations(false, false, true, false),
	}, s.handleSettingAdd)
	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "setting_promote",
		Description: "Promote shared Story Bible candidates or explicit note IDs into a shared setting (supports dry_run and keep_overlays).",
		Annotations: toolAnnotations(false, true, false, false),
	}, s.handleSettingPromote)
	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "setting_fix",
		Description: "Plan setting/naming fixes (mode=plan), file setting_drift comments (mode=comments), or apply explicit renames/canon syncs (mode=apply).",
		Annotations: toolAnnotations(false, true, false, false),
	}, s.handleSettingFix)
	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "denylist_manage",
		Description: "List, add, or remove rules and allow exemptions in global, setting, series, or book name denylists.",
		Annotations: toolAnnotations(false, true, false, false),
	}, s.handleDenylistManage)
}

func (s *Server) handleSettingInfo(
	_ context.Context,
	_ *mcp.CallToolRequest,
	in settingInfoIn,
) (*mcp.CallToolResult, settingInfoOut, error) {
	proj, err := s.openProject()
	if err != nil {
		return nil, settingInfoOut{}, err
	}
	if strings.TrimSpace(in.SettingPath) != "" {
		st, openErr := resolveMCPSetting(proj, in.SettingPath)
		if openErr != nil {
			return nil, settingInfoOut{}, openErr
		}
		return nil, settingInfoOut{
			Settings: []settingDetail{toSettingDetail(st)},
		}, nil
	}

	roots, warnings := proj.ResolveSettingRoots()
	details := make([]settingDetail, 0, len(roots))
	for _, root := range roots {
		st, openErr := setting.Open(root)
		if openErr != nil {
			warnings = append(warnings, fmt.Sprintf("open setting %q: %v", root, openErr))
			continue
		}
		details = append(details, toSettingDetail(st))
	}
	return nil, settingInfoOut{
		Settings: details,
		Warnings: warnings,
	}, nil
}

func (s *Server) handleSettingCheck(
	_ context.Context,
	_ *mcp.CallToolRequest,
	in settingCheckIn,
) (*mcp.CallToolResult, setting.CheckReport, error) {
	proj, err := s.openProject()
	if err != nil {
		return nil, setting.CheckReport{}, err
	}
	report, err := runSettingCheck(proj, in.SettingPath, in.ScanProse)
	if err != nil {
		return nil, setting.CheckReport{}, err
	}
	return nil, *report, nil
}

func (s *Server) handleSettingAuditDossier(
	_ context.Context,
	_ *mcp.CallToolRequest,
	in settingAuditDossierIn,
) (*mcp.CallToolResult, setting.AuditDossier, error) {
	proj, err := s.openProject()
	if err != nil {
		return nil, setting.AuditDossier{}, err
	}
	dossier, err := setting.BuildAuditDossier(proj, setting.DossierOptions{
		SettingFilter: in.SettingFilter,
		MaxExcerpts:   in.MaxExcerpts,
	})
	if err != nil {
		return nil, setting.AuditDossier{}, err
	}
	return nil, *dossier, nil
}

func (s *Server) handleNamesList(
	_ context.Context,
	_ *mcp.CallToolRequest,
	in namesListIn,
) (*mcp.CallToolResult, namesListOut, error) {
	proj, err := s.openProject()
	if err != nil {
		return nil, namesListOut{}, err
	}
	books, _, err := loadTargetProjects(proj, in.SettingPath)
	if err != nil {
		return nil, namesListOut{}, err
	}
	reg, err := names.BuildRegistry(books, names.RegistryOptions{ScanProse: in.ScanProse})
	if err != nil {
		return nil, namesListOut{}, err
	}
	entries := reg.Entries
	if nt := strings.TrimSpace(in.NoteType); nt != "" {
		entries = reg.Filter(core.NoteType(nt), "")
	}
	if entries == nil {
		entries = []names.NameEntry{}
	}
	return nil, namesListOut{
		Books:   reg.Books,
		Entries: entries,
	}, nil
}

func (s *Server) handleNamesLookup(
	_ context.Context,
	_ *mcp.CallToolRequest,
	in namesLookupIn,
) (*mcp.CallToolResult, namesLookupOut, error) {
	query := strings.TrimSpace(in.Query)
	if query == "" {
		return nil, namesLookupOut{}, errors.New("query is required")
	}
	proj, err := s.openProject()
	if err != nil {
		return nil, namesLookupOut{}, err
	}
	books, _, err := loadTargetProjects(proj, in.SettingPath)
	if err != nil {
		return nil, namesLookupOut{}, err
	}
	reg, err := names.BuildRegistry(books, names.RegistryOptions{ScanProse: in.ScanProse})
	if err != nil {
		return nil, namesLookupOut{}, err
	}
	matches := reg.Lookup(query)
	if matches == nil {
		matches = []names.NameEntry{}
	}
	return nil, namesLookupOut{
		Query:   query,
		Matches: matches,
	}, nil
}

func (s *Server) handleNamesCollisions(
	_ context.Context,
	_ *mcp.CallToolRequest,
	in namesCollisionsIn,
) (*mcp.CallToolResult, namesCollisionsOut, error) {
	proj, err := s.openProject()
	if err != nil {
		return nil, namesCollisionsOut{}, err
	}
	books, st, err := loadTargetProjects(proj, in.SettingPath)
	if err != nil {
		return nil, namesCollisionsOut{}, err
	}
	reg, err := names.BuildRegistry(books, names.RegistryOptions{ScanProse: in.ScanProse})
	if err != nil {
		return nil, namesCollisionsOut{}, err
	}
	exceptions, err := names.LoadLayeredExceptions(collectSettingExceptionRoots(st, books))
	if err != nil {
		return nil, namesCollisionsOut{}, err
	}
	cols := names.DetectCollisions(reg, names.CollisionOptions{
		Projects:   books,
		Exceptions: exceptions,
	})
	if cols == nil {
		cols = []names.Collision{}
	}
	return nil, namesCollisionsOut{Collisions: cols}, nil
}

func (s *Server) handleDenylistCheck(
	_ context.Context,
	_ *mcp.CallToolRequest,
	in denylistCheckIn,
) (*mcp.CallToolResult, denylistCheckOut, error) {
	proj, err := s.openProject()
	if err != nil {
		return nil, denylistCheckOut{}, err
	}
	books, st, err := loadTargetProjects(proj, in.SettingPath)
	if err != nil {
		return nil, denylistCheckOut{}, err
	}
	reg, err := names.BuildRegistry(books, names.RegistryOptions{ScanProse: in.ScanProse})
	if err != nil {
		return nil, denylistCheckOut{}, err
	}
	hits, err := evaluateDenylistForTargets(st, books, reg)
	if err != nil {
		return nil, denylistCheckOut{}, err
	}
	if hits == nil {
		hits = []names.DenylistHit{}
	}
	return nil, denylistCheckOut{Hits: hits}, nil
}

func (s *Server) handleSettingBuild(
	_ context.Context,
	_ *mcp.CallToolRequest,
	in settingBuildIn,
) (*mcp.CallToolResult, setting.BuildReport, error) {
	if err := s.authorize(TierMutate); err != nil {
		return nil, setting.BuildReport{}, err
	}
	if strings.TrimSpace(in.SettingPath) == "" {
		return nil, setting.BuildReport{}, errors.New("setting_path is required")
	}
	proj, err := s.openProject()
	if err != nil {
		return nil, setting.BuildReport{}, err
	}
	resolvedSetting := resolveMCPPath(proj.Root, in.SettingPath)
	resolvedFrom := make([]string, 0, len(in.FromPaths))
	for _, p := range in.FromPaths {
		if trimmed := strings.TrimSpace(p); trimmed != "" {
			resolvedFrom = append(resolvedFrom, resolveMCPPath(proj.Root, trimmed))
		}
	}
	_, report, err := setting.Build(resolvedSetting, setting.BuildOptions{
		Title:       in.Title,
		Description: in.Description,
		Tags:        in.Tags,
		From:        resolvedFrom,
	})
	if err != nil {
		return nil, setting.BuildReport{}, err
	}
	_ = AppendJournal(proj, core.JournalEntry{
		Actor:   s.actor,
		Policy:  string(s.policy),
		Action:  "setting_build",
		Target:  report.SettingID,
		Summary: fmt.Sprintf("built setting at %s with %d member books", report.SettingRoot, len(report.MemberBooks)),
	})
	return nil, *report, nil
}

func (s *Server) handleSettingAdd(
	_ context.Context,
	_ *mcp.CallToolRequest,
	in settingAddIn,
) (*mcp.CallToolResult, settingAddOut, error) {
	if err := s.authorize(TierMutate); err != nil {
		return nil, settingAddOut{}, err
	}
	proj, err := s.openProject()
	if err != nil {
		return nil, settingAddOut{}, err
	}
	st, err := resolveMCPSetting(proj, in.SettingPath)
	if err != nil {
		return nil, settingAddOut{}, err
	}
	target := proj.Root
	if strings.TrimSpace(in.TargetPath) != "" {
		target = resolveMCPPath(proj.Root, in.TargetPath)
	}
	addedBooks, err := st.AddPath(target)
	if err != nil {
		return nil, settingAddOut{}, err
	}
	checkReport, err := st.Check(setting.CheckOptions{})
	if err != nil {
		return nil, settingAddOut{}, err
	}
	_ = AppendJournal(proj, core.JournalEntry{
		Actor:   s.actor,
		Policy:  string(s.policy),
		Action:  "setting_add",
		Target:  st.Manifest.ID,
		Summary: fmt.Sprintf("linked %s (%d books) into %s", target, len(addedBooks), st.Manifest.ID),
	})
	return nil, settingAddOut{
		SettingID:   st.Manifest.ID,
		SettingRoot: st.Root,
		AddedBooks:  addedBooks,
		CheckReport: checkReport,
	}, nil
}

func (s *Server) handleSettingPromote(
	_ context.Context,
	_ *mcp.CallToolRequest,
	in settingPromoteIn,
) (*mcp.CallToolResult, setting.PromoteResult, error) {
	if !in.DryRun {
		if err := s.authorize(TierMutate); err != nil {
			return nil, setting.PromoteResult{}, err
		}
	}
	proj, err := s.openProject()
	if err != nil {
		return nil, setting.PromoteResult{}, err
	}
	st, err := resolveMCPSetting(proj, in.SettingPath)
	if err != nil {
		return nil, setting.PromoteResult{}, err
	}
	report, err := st.AnalyzeCandidates()
	if err != nil {
		return nil, setting.PromoteResult{}, err
	}
	selected := selectPromoteCandidates(report, in.NoteIDs, in.SharedOnly)
	res, err := st.Promote(setting.PromoteOptions{
		Candidates:   selected,
		KeepOverlays: in.KeepOverlays,
		DryRun:       in.DryRun,
	})
	if err != nil {
		return nil, setting.PromoteResult{}, err
	}
	if !in.DryRun {
		_ = AppendJournal(proj, core.JournalEntry{
			Actor:   s.actor,
			Policy:  string(s.policy),
			Action:  "setting_promote",
			Target:  st.Manifest.ID,
			Summary: fmt.Sprintf("promoted %d notes into %s", res.PromotedCount, st.Manifest.ID),
		})
	}
	return nil, *res, nil
}

func (s *Server) handleSettingFix(
	ctx context.Context,
	_ *mcp.CallToolRequest,
	in settingFixIn,
) (*mcp.CallToolResult, settingFixOut, error) {
	mode := strings.ToLower(strings.TrimSpace(in.Mode))
	if mode == "" {
		mode = fixModePlan
	}
	switch mode {
	case fixModePlan:
		return s.handleSettingFixPlan(in)
	case fixModeComments:
		return s.handleSettingFixComments(ctx, in)
	case fixModeApply:
		return s.handleSettingFixApply(in)
	default:
		return nil, settingFixOut{}, fmt.Errorf(
			"unsupported setting_fix mode %q (expected plan, comments, or apply)",
			mode,
		)
	}
}

func (s *Server) handleSettingFixPlan(in settingFixIn) (*mcp.CallToolResult, settingFixOut, error) {
	proj, err := s.openProject()
	if err != nil {
		return nil, settingFixOut{}, err
	}
	report, err := runSettingCheck(proj, in.SettingPath, in.ScanProse)
	if err != nil {
		return nil, settingFixOut{}, err
	}
	plan := setting.PlanFixes(report, setting.PlanOptions{
		UseSuggestions: in.UseSuggestions,
	})
	return nil, settingFixOut{
		Mode: fixModePlan,
		Plan: plan,
	}, nil
}

func (s *Server) handleSettingFixComments(
	ctx context.Context,
	in settingFixIn,
) (*mcp.CallToolResult, settingFixOut, error) {
	if err := s.authorize(TierAnnotate); err != nil {
		return nil, settingFixOut{}, err
	}
	written := 0
	err := s.withMutationLock(ctx, "comments", s.actor, func(proj *storage.Project) error {
		report, cErr := runSettingCheck(proj, in.SettingPath, in.ScanProse)
		if cErr != nil {
			return cErr
		}
		n, wErr := setting.WriteFixComments(proj, report, s.author)
		if wErr != nil {
			return wErr
		}
		written = n
		return AppendJournal(proj, core.JournalEntry{
			Actor:   s.actor,
			Policy:  string(s.policy),
			Action:  "setting_fix:comments",
			Target:  report.Target,
			Summary: fmt.Sprintf("filed %d setting_drift comments", n),
		})
	})
	if err != nil {
		return nil, settingFixOut{}, err
	}
	return nil, settingFixOut{
		Mode:            fixModeComments,
		CommentsWritten: written,
	}, nil
}

func (s *Server) handleSettingFixApply(in settingFixIn) (*mcp.CallToolResult, settingFixOut, error) {
	if err := s.authorize(TierMutate); err != nil {
		return nil, settingFixOut{}, err
	}
	proj, err := s.openProject()
	if err != nil {
		return nil, settingFixOut{}, err
	}
	var defaultSettingRoot string
	if strings.TrimSpace(in.SettingPath) != "" {
		st, sErr := resolveMCPSetting(proj, in.SettingPath)
		if sErr != nil {
			return nil, settingFixOut{}, sErr
		}
		defaultSettingRoot = st.Root
	}
	plan := buildFixPlanFromInput(proj.Root, defaultSettingRoot, in)
	res, err := setting.ApplyFixes(plan, setting.ApplyOptions{
		Author: s.author,
		IsAI:   true,
	})
	if err != nil {
		return nil, settingFixOut{}, err
	}
	_ = AppendJournal(proj, core.JournalEntry{
		Actor:  s.actor,
		Policy: string(s.policy),
		Action: "setting_fix:apply",
		Target: proj.Manifest.ID,
		Summary: fmt.Sprintf(
			"applied %d renames (%d replacements) and %d canon syncs",
			res.AppliedRenames,
			res.TotalReplacements,
			res.AppliedCanonSyncs,
		),
	})
	return nil, settingFixOut{
		Mode:        fixModeApply,
		ApplyResult: res,
	}, nil
}

func (s *Server) handleDenylistManage(
	_ context.Context,
	_ *mcp.CallToolRequest,
	in denylistManageIn,
) (*mcp.CallToolResult, denylistManageOut, error) {
	action := strings.ToLower(strings.TrimSpace(in.Action))
	if action == "" {
		action = denylistActionList
	}
	switch action {
	case denylistActionList:
		return s.handleDenylistList(in)
	case denylistActionAdd:
		return s.handleDenylistAdd(in)
	case denylistActionRemove:
		return s.handleDenylistRemove(in)
	default:
		return nil, denylistManageOut{}, fmt.Errorf(
			"unsupported denylist_manage action %q (expected list, add, or remove)",
			action,
		)
	}
}

func (s *Server) handleDenylistList(in denylistManageIn) (*mcp.CallToolResult, denylistManageOut, error) {
	proj, err := s.openProject()
	if err != nil {
		return nil, denylistManageOut{}, err
	}
	scope := strings.ToLower(strings.TrimSpace(in.Scope))
	if scope == "" && strings.TrimSpace(in.SettingPath) == "" {
		layered, lErr := names.LoadLayeredDenylist(names.SourcesForProject(proj))
		if lErr != nil {
			return nil, denylistManageOut{}, lErr
		}
		return nil, denylistManageOut{
			Action: denylistActionList,
			Scope:  "layered",
			Rules:  layered.Rules,
			Allow:  layered.Allow,
		}, nil
	}
	if scope == "" {
		scope = denylistScopeSetting
	}
	dlPath, err := resolveDenylistScopePath(proj, scope, in.SettingPath)
	if err != nil {
		return nil, denylistManageOut{}, err
	}
	dlFile, err := names.LoadDenylistFile(dlPath)
	if err != nil {
		return nil, denylistManageOut{}, err
	}
	return nil, denylistManageOut{
		Action: denylistActionList,
		Scope:  scope,
		Path:   dlPath,
		Rules:  dlFile.Rules,
		Allow:  dlFile.Allow,
	}, nil
}

func (s *Server) handleDenylistAdd(in denylistManageIn) (*mcp.CallToolResult, denylistManageOut, error) {
	if err := s.authorize(TierMutate); err != nil {
		return nil, denylistManageOut{}, err
	}
	proj, err := s.openProject()
	if err != nil {
		return nil, denylistManageOut{}, err
	}
	scope := strings.ToLower(strings.TrimSpace(in.Scope))
	if scope == "" {
		scope = denylistScopeBook
	}
	dlPath, err := resolveDenylistScopePath(proj, scope, in.SettingPath)
	if err != nil {
		return nil, denylistManageOut{}, err
	}
	dlFile, err := names.LoadDenylistFile(dlPath)
	if err != nil {
		return nil, denylistManageOut{}, err
	}
	if len(in.EntityIDs) > 0 {
		if strings.TrimSpace(in.RuleID) == "" && strings.TrimSpace(in.Pattern) == "" {
			return nil, denylistManageOut{}, errors.New("rule_id or pattern is required when adding an allow entry")
		}
		dlFile.Allow = append(dlFile.Allow, names.AllowEntry{
			RuleID:    strings.TrimSpace(in.RuleID),
			Pattern:   strings.TrimSpace(in.Pattern),
			EntityIDs: slices.Clone(in.EntityIDs),
			Reason:    strings.TrimSpace(in.Reason),
		})
	} else {
		rule, rErr := buildDenylistRule(in)
		if rErr != nil {
			return nil, denylistManageOut{}, rErr
		}
		dlFile.Rules = append(dlFile.Rules, rule)
	}
	if err := names.SaveDenylistFile(dlPath, dlFile); err != nil {
		return nil, denylistManageOut{}, err
	}
	_ = AppendJournal(proj, core.JournalEntry{
		Actor:   s.actor,
		Policy:  string(s.policy),
		Action:  "denylist_manage:add",
		Target:  dlPath,
		Summary: fmt.Sprintf("added denylist entry (%s) in %s scope", firstNonEmpty(in.Pattern, in.RuleID), scope),
	})
	return nil, denylistManageOut{
		Action: denylistActionAdd,
		Scope:  scope,
		Path:   dlPath,
		Rules:  dlFile.Rules,
		Allow:  dlFile.Allow,
	}, nil
}

func (s *Server) handleDenylistRemove(in denylistManageIn) (*mcp.CallToolResult, denylistManageOut, error) {
	if err := s.authorize(TierMutate); err != nil {
		return nil, denylistManageOut{}, err
	}
	ruleID := strings.TrimSpace(in.RuleID)
	pattern := strings.TrimSpace(in.Pattern)
	if ruleID == "" && pattern == "" {
		return nil, denylistManageOut{}, errors.New("rule_id or pattern is required for remove")
	}
	proj, err := s.openProject()
	if err != nil {
		return nil, denylistManageOut{}, err
	}
	scope := strings.ToLower(strings.TrimSpace(in.Scope))
	if scope == "" {
		scope = denylistScopeBook
	}
	dlPath, err := resolveDenylistScopePath(proj, scope, in.SettingPath)
	if err != nil {
		return nil, denylistManageOut{}, err
	}
	dlFile, err := names.LoadDenylistFile(dlPath)
	if err != nil {
		return nil, denylistManageOut{}, err
	}
	keptRules, removedRules := filterDenylistRules(dlFile.Rules, ruleID, pattern)
	keptAllow, removedAllow := filterDenylistAllows(dlFile.Allow, ruleID, pattern)
	removed := removedRules + removedAllow
	dlFile.Rules = keptRules
	dlFile.Allow = keptAllow
	if removed > 0 {
		if err := names.SaveDenylistFile(dlPath, dlFile); err != nil {
			return nil, denylistManageOut{}, err
		}
		_ = AppendJournal(proj, core.JournalEntry{
			Actor:   s.actor,
			Policy:  string(s.policy),
			Action:  "denylist_manage:remove",
			Target:  dlPath,
			Summary: fmt.Sprintf("removed %d denylist entries from %s scope", removed, scope),
		})
	}
	return nil, denylistManageOut{
		Action:  denylistActionRemove,
		Scope:   scope,
		Path:    dlPath,
		Rules:   dlFile.Rules,
		Allow:   dlFile.Allow,
		Removed: removed,
	}, nil
}

func resolveMCPPath(baseDir, rawPath string) string {
	trimmed := strings.TrimSpace(rawPath)
	if trimmed == "" || strings.HasPrefix(trimmed, "@") || filepath.IsAbs(trimmed) {
		return trimmed
	}
	if strings.TrimSpace(baseDir) == "" {
		return trimmed
	}
	return filepath.Clean(filepath.Join(baseDir, trimmed))
}

func resolveMCPSetting(proj *storage.Project, settingPath string) (*setting.Setting, error) {
	trimmed := strings.TrimSpace(settingPath)
	if trimmed == "" {
		return nil, errors.New("setting_path is required")
	}
	baseDir := ""
	if proj != nil {
		baseDir = proj.Root
	}
	return setting.Open(resolveMCPPath(baseDir, trimmed))
}

func toSettingDetail(st *setting.Setting) settingDetail {
	return settingDetail{
		ID:          st.Manifest.ID,
		Title:       st.Manifest.Title,
		Description: st.Manifest.Description,
		Root:        st.Root,
		Tags:        st.Manifest.Tags,
		Books:       st.Manifest.Books,
		Series:      st.Manifest.Series,
		WritePolicy: st.Manifest.WritePolicy,
	}
}

func runSettingCheck(proj *storage.Project, settingPath string, scanProse bool) (*setting.CheckReport, error) {
	opts := setting.CheckOptions{ScanProse: scanProse}
	if strings.TrimSpace(settingPath) != "" {
		st, err := resolveMCPSetting(proj, settingPath)
		if err != nil {
			return nil, err
		}
		return st.Check(opts)
	}
	return setting.CheckBook(proj, opts)
}

func loadTargetProjects(proj *storage.Project, settingPath string) ([]*storage.Project, *setting.Setting, error) {
	if strings.TrimSpace(settingPath) != "" {
		st, err := resolveMCPSetting(proj, settingPath)
		if err != nil {
			return nil, nil, err
		}
		books, err := st.OpenMemberBooks()
		if err != nil {
			return nil, nil, err
		}
		return books, st, nil
	}
	return []*storage.Project{proj}, nil, nil
}

func collectSettingExceptionRoots(st *setting.Setting, books []*storage.Project) []string {
	seen := make(map[string]bool)
	var roots []string
	add := func(r string) {
		if strings.TrimSpace(r) == "" {
			return
		}
		clean := filepath.Clean(r)
		if seen[clean] {
			return
		}
		seen[clean] = true
		roots = append(roots, clean)
	}
	if st != nil {
		add(st.Root)
	}
	for _, book := range books {
		for _, r := range book.BibleRoots() {
			add(r)
		}
	}
	return roots
}

func evaluateDenylistForTargets(
	st *setting.Setting,
	books []*storage.Project,
	reg *names.Registry,
) ([]names.DenylistHit, error) {
	if len(books) == 0 || reg == nil || len(reg.Entries) == 0 {
		return nil, nil
	}
	if st == nil && len(books) == 1 {
		proj := books[0]
		dl, err := names.LoadLayeredDenylist(names.SourcesForProject(proj))
		if err != nil {
			return nil, err
		}
		return names.EvaluateDenylist(dl, reg.Entries, evalContextForBook(proj, nil))
	}

	var allHits []names.DenylistHit
	seen := make(map[string]bool)
	for _, book := range books {
		bookID := mcpBookID(book)
		sources := denylistSourcesForSettingBook(st, book)
		dl, err := names.LoadLayeredDenylist(sources)
		if err != nil {
			return nil, err
		}
		entries := filterEntriesForMCPBook(reg.Entries, bookID)
		hits, err := names.EvaluateDenylist(dl, entries, evalContextForBook(book, st))
		if err != nil {
			return nil, err
		}
		for _, hit := range hits {
			key := fmt.Sprintf(
				"%s|%s|%s|%s|%s|%s|%d|%d",
				hit.Rule.SourceScope,
				hit.Rule.ID,
				hit.Rule.Pattern,
				hit.Entry.EntityID,
				hit.Entry.Normalized,
				hit.Entry.BookID,
				hit.Entry.SceneNum,
				hit.Entry.ParagraphIdx,
			)
			if seen[key] {
				continue
			}
			seen[key] = true
			allHits = append(allHits, hit)
		}
	}
	return allHits, nil
}

func denylistSourcesForSettingBook(st *setting.Setting, book *storage.Project) []names.DenylistSource {
	seen := make(map[string]bool)
	var sources []names.DenylistSource
	add := func(src names.DenylistSource) {
		if strings.TrimSpace(src.Path) == "" {
			return
		}
		clean := filepath.Clean(src.Path)
		if seen[clean] {
			return
		}
		seen[clean] = true
		sources = append(sources, names.DenylistSource{Scope: src.Scope, Path: clean})
	}
	if st != nil {
		add(names.DenylistSource{
			Scope: "setting:" + st.Manifest.ID,
			Path:  names.DenylistPath(st.Root),
		})
	}
	for _, src := range names.SourcesForProject(book) {
		add(src)
	}
	return sources
}

func filterEntriesForMCPBook(entries []names.NameEntry, bookID string) []names.NameEntry {
	out := make([]names.NameEntry, 0, len(entries))
	for _, e := range entries {
		if e.BookID == "" || e.BookID == bookID {
			out = append(out, e)
		}
	}
	return out
}

func evalContextForBook(proj *storage.Project, st *setting.Setting) names.EvalContext {
	var settingIDs []string
	seen := make(map[string]bool)
	addID := func(id string) {
		if id != "" && !seen[id] {
			seen[id] = true
			settingIDs = append(settingIDs, id)
		}
	}
	for _, root := range proj.SettingRoots() {
		addID(readMCPSettingID(root))
	}
	if st != nil {
		addID(st.Manifest.ID)
	}
	return names.EvalContext{
		BookID:     mcpBookID(proj),
		SeriesID:   mcpSeriesID(proj),
		SettingIDs: settingIDs,
	}
}

func mcpBookID(proj *storage.Project) string {
	if proj == nil {
		return ""
	}
	if id := strings.TrimSpace(proj.Manifest.ID); id != "" {
		return id
	}
	return filepath.Base(proj.Root)
}

func mcpSeriesID(proj *storage.Project) string {
	if proj == nil || !proj.HasSharedBible() {
		return ""
	}
	seriesRoot := filepath.Clean(proj.SeriesRoot())
	raw, err := os.ReadFile(filepath.Join(seriesRoot, "series.json"))
	if err == nil {
		var manifest core.SeriesManifest
		if uErr := json.Unmarshal(raw, &manifest); uErr == nil && strings.TrimSpace(manifest.ID) != "" {
			return strings.TrimSpace(manifest.ID)
		}
	}
	return filepath.Base(seriesRoot)
}

func readMCPSettingID(root string) string {
	clean := filepath.Clean(root)
	raw, err := os.ReadFile(filepath.Join(clean, "setting.json"))
	if err == nil {
		var manifest core.SettingManifest
		if uErr := json.Unmarshal(raw, &manifest); uErr == nil && strings.TrimSpace(manifest.ID) != "" {
			return strings.TrimSpace(manifest.ID)
		}
	}
	return filepath.Base(clean)
}

func selectPromoteCandidates(
	report *setting.BuildReport,
	noteIDs []string,
	sharedOnly bool,
) []setting.PromoteCandidate {
	if report == nil {
		return nil
	}
	if len(noteIDs) > 0 {
		total := len(report.SharedCandidates) + len(report.WorldCandidates) + len(report.BookLocal)
		all := make([]setting.PromoteCandidate, 0, total)
		all = append(all, report.SharedCandidates...)
		all = append(all, report.WorldCandidates...)
		all = append(all, report.BookLocal...)
		var selected []setting.PromoteCandidate
		for _, cand := range all {
			if candidateMatchesNoteIDs(cand, noteIDs) {
				selected = append(selected, cand)
			}
		}
		return selected
	}
	if sharedOnly {
		return slices.Clone(report.SharedCandidates)
	}
	out := make([]setting.PromoteCandidate, 0, len(report.SharedCandidates)+len(report.WorldCandidates))
	out = append(out, report.SharedCandidates...)
	out = append(out, report.WorldCandidates...)
	return out
}

func candidateMatchesNoteIDs(cand setting.PromoteCandidate, noteIDs []string) bool {
	for _, raw := range noteIDs {
		want := strings.TrimSpace(raw)
		if want == "" {
			continue
		}
		if strings.EqualFold(cand.CanonicalID, want) || strings.EqualFold(cand.Title, want) {
			return true
		}
		for _, mid := range cand.MergeIDs {
			if strings.EqualFold(mid, want) {
				return true
			}
		}
		for _, src := range cand.Sources {
			if strings.EqualFold(src.NoteID, want) {
				return true
			}
		}
	}
	return false
}

func resolveDenylistScopePath(proj *storage.Project, scope, settingPath string) (string, error) {
	switch scope {
	case denylistScopeGlobal:
		p := storage.GlobalDenylistPath()
		if p == "" {
			return "", errors.New("global denylist path could not be resolved")
		}
		return p, nil
	case denylistScopeSetting:
		if strings.TrimSpace(settingPath) != "" {
			st, err := resolveMCPSetting(proj, settingPath)
			if err != nil {
				return "", err
			}
			return names.DenylistPath(st.Root), nil
		}
		roots := proj.SettingRoots()
		if len(roots) == 1 {
			return names.DenylistPath(roots[0]), nil
		}
		return "", errors.New("setting_path is required when scope=setting")
	case denylistScopeSeries:
		if !proj.HasSharedBible() {
			return "", errors.New("project is not linked to a series")
		}
		return names.DenylistPath(proj.SeriesRoot()), nil
	case denylistScopeBook:
		return names.DenylistPath(proj.Root), nil
	default:
		return "", fmt.Errorf("unsupported denylist scope %q (expected global, setting, series, or book)", scope)
	}
}

func buildDenylistRule(in denylistManageIn) (names.DenylistRule, error) {
	pattern := strings.TrimSpace(in.Pattern)
	if pattern == "" {
		return names.DenylistRule{}, errors.New("pattern is required when adding a denylist rule")
	}
	mode := names.MatchMode(strings.ToLower(strings.TrimSpace(in.Match)))
	if mode == "" {
		mode = names.MatchToken
	}
	switch mode {
	case names.MatchToken, names.MatchExact, names.MatchRegex:
	default:
		return names.DenylistRule{}, fmt.Errorf("unsupported match mode %q (expected token, exact, or regex)", mode)
	}
	var noteTypes []core.NoteType
	for _, t := range in.Types {
		if trimmed := strings.TrimSpace(t); trimmed != "" {
			noteTypes = append(noteTypes, core.NoteType(trimmed))
		}
	}
	return names.DenylistRule{
		ID:            strings.TrimSpace(in.RuleID),
		Pattern:       pattern,
		Match:         mode,
		CaseSensitive: in.CaseSensitive,
		Types:         noteTypes,
		Books:         slices.Clone(in.Books),
		Series:        slices.Clone(in.Series),
		Settings:      slices.Clone(in.Settings),
		Reason:        strings.TrimSpace(in.Reason),
		Suggest:       slices.Clone(in.Suggest),
	}, nil
}

func filterDenylistRules(rules []names.DenylistRule, ruleID, pattern string) ([]names.DenylistRule, int) {
	kept := make([]names.DenylistRule, 0, len(rules))
	removed := 0
	for _, r := range rules {
		if (ruleID != "" && strings.EqualFold(r.ID, ruleID)) ||
			(pattern != "" && strings.EqualFold(r.Pattern, pattern)) {
			removed++
			continue
		}
		kept = append(kept, r)
	}
	return kept, removed
}

func buildFixPlanFromInput(projectRoot, defaultSettingRoot string, in settingFixIn) *setting.FixPlan {
	plan := &setting.FixPlan{
		Renames:    make([]setting.RenameFix, 0, len(in.Renames)),
		CanonSyncs: make([]setting.CanonSyncFix, 0, len(in.CanonSyncs)),
	}
	for _, r := range in.Renames {
		bookRoot := projectRoot
		if strings.TrimSpace(r.BookRoot) != "" {
			bookRoot = resolveMCPPath(projectRoot, r.BookRoot)
		}
		plan.Renames = append(plan.Renames, setting.RenameFix{
			BookRoot:    bookRoot,
			BookID:      r.BookID,
			EntityID:    r.EntityID,
			From:        r.From,
			To:          r.To,
			Reason:      r.Reason,
			SuggestedBy: r.SuggestedBy,
		})
	}
	for _, cs := range in.CanonSyncs {
		bookRoot := projectRoot
		if strings.TrimSpace(cs.BookRoot) != "" {
			bookRoot = resolveMCPPath(projectRoot, cs.BookRoot)
		}
		settingRoot := defaultSettingRoot
		if strings.TrimSpace(cs.SettingRoot) != "" {
			settingRoot = resolveMCPPath(projectRoot, cs.SettingRoot)
		}
		plan.CanonSyncs = append(plan.CanonSyncs, setting.CanonSyncFix{
			BookRoot:     bookRoot,
			SettingRoot:  settingRoot,
			EntityID:     cs.EntityID,
			Field:        cs.Field,
			BookValue:    cs.BookValue,
			SettingValue: cs.SettingValue,
			Direction:    cs.Direction,
		})
	}
	return plan
}

func filterDenylistAllows(allows []names.AllowEntry, ruleID, pattern string) ([]names.AllowEntry, int) {
	kept := make([]names.AllowEntry, 0, len(allows))
	removed := 0
	for _, a := range allows {
		if (ruleID != "" && strings.EqualFold(a.RuleID, ruleID)) ||
			(pattern != "" && strings.EqualFold(a.Pattern, pattern)) {
			removed++
			continue
		}
		kept = append(kept, a)
	}
	return kept, removed
}
