package commands

import (
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/darkliquid/novel/pkg/core"
	"github.com/darkliquid/novel/pkg/names"
	"github.com/darkliquid/novel/pkg/series"
	"github.com/darkliquid/novel/pkg/setting"
	"github.com/darkliquid/novel/pkg/storage"
)

const (
	formatCSV          = "csv"
	scopeGlobal        = "global"
	namesLookupMaxArgs = 2
)

var (
	namesListType      string
	namesListScanProse bool
	namesListFormat    string

	namesLookupScanProse        bool
	namesCollisionsScanProse    bool
	namesCollisionsCrossBook    bool
	namesCollisionsCrossSeries  bool
	namesCollisionsType         string
	namesCollisionsFilterCommon bool
	namesCollisionsSummary      bool
	namesAvailableTarget        string
	namesAvailableScanProse     bool

	namesDenylistListScope string

	namesDenylistAddPattern       string
	namesDenylistAddScope         string
	namesDenylistAddTarget        string
	namesDenylistAddMatch         string
	namesDenylistAddCaseSensitive bool
	namesDenylistAddTypes         []string
	namesDenylistAddBooks         []string
	namesDenylistAddSeries        []string
	namesDenylistAddSettings      []string
	namesDenylistAddReason        string
	namesDenylistAddSuggest       []string

	namesDenylistRemoveScope  string
	namesDenylistRemoveTarget string

	namesDenylistCheckScanProse bool

	namesExceptionsAddScope    string
	namesExceptionsAddTarget   string
	namesExceptionsAddToken    string
	namesExceptionsAddName     string
	namesExceptionsAddEntities []string
	namesExceptionsAddBooks    []string
	namesExceptionsAddSeries   []string
	namesExceptionsAddSettings []string
	namesExceptionsAddReason   string

	namesExceptionsRemoveScope  string
	namesExceptionsRemoveTarget string
)

var namesCmd = &cobra.Command{
	Use:   "names",
	Short: "Inspect cross-book name registries, collisions, denylists, and exceptions",
}

var namesListCmd = &cobra.Command{
	Use:   subcmdList + " [book-or-setting-dir]",
	Short: "List indexed Story Bible names (and optionally prose proper nouns)",
	Args:  cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		return runNamesList(cmd.OutOrStdout(), resolveOptionalTarget(args))
	},
}

var namesLookupCmd = &cobra.Command{
	Use:   "lookup <query> [book-or-setting-dir]",
	Short: "Look up names matching a query by exact name, substring, or distinctive token",
	Args:  cobra.RangeArgs(1, namesLookupMaxArgs),
	RunE: func(cmd *cobra.Command, args []string) error {
		target := flagProject
		if len(args) > 1 && strings.TrimSpace(args[1]) != "" {
			target = args[1]
		}
		return runNamesLookup(cmd.OutOrStdout(), args[0], target)
	},
}

var namesCollisionsCmd = &cobra.Command{
	Use:   "collisions [book-or-setting-dir]",
	Short: "Detect exact-name and shared-token collisions across entities",
	Args:  cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		return runNamesCollisions(cmd.OutOrStdout(), resolveOptionalTarget(args))
	},
}

var namesAvailableCmd = &cobra.Command{
	Use:   "available <name> [name...]",
	Short: "Check whether candidate names are unused across Bible notes and prose",
	Args:  cobra.MinimumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		target := strings.TrimSpace(namesAvailableTarget)
		if target == "" {
			target = flagProject
		}
		return runNamesAvailable(cmd.OutOrStdout(), args, target)
	},
}

var namesDenylistCmd = &cobra.Command{
	Use:   "denylist",
	Short: "Manage and evaluate layered name denylist rules",
}

var namesDenylistListCmd = &cobra.Command{
	Use:   subcmdList + " [book-or-setting-dir]",
	Short: "List effective denylist rules and allow exemptions",
	Args:  cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		return runNamesDenylistList(cmd.OutOrStdout(), resolveOptionalTarget(args))
	},
}

var namesDenylistAddCmd = &cobra.Command{
	Use:   "add",
	Short: "Add a rule to a global, setting, series, or book denylist",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, _ []string) error {
		return runNamesDenylistAdd(cmd.OutOrStdout())
	},
}

var namesDenylistRemoveCmd = &cobra.Command{
	Use:   "remove <rule-id-or-pattern>",
	Short: "Remove a denylist rule by ID or pattern",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		return runNamesDenylistRemove(cmd.OutOrStdout(), args[0])
	},
}

var namesDenylistCheckCmd = &cobra.Command{
	Use:   "check [book-or-setting-dir]",
	Short: "Evaluate layered denylist rules against a book, series, or setting",
	Args:  cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		return runNamesDenylistCheck(cmd.OutOrStdout(), resolveOptionalTarget(args))
	},
}

var namesExceptionsCmd = &cobra.Command{
	Use:   "exceptions",
	Short: "Manage intentional name/token reuse exceptions",
}

var namesExceptionsListCmd = &cobra.Command{
	Use:   subcmdList + " [book-or-setting-dir]",
	Short: "List layered name collision exceptions",
	Args:  cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		return runNamesExceptionsList(cmd.OutOrStdout(), resolveOptionalTarget(args))
	},
}

var namesExceptionsAddCmd = &cobra.Command{
	Use:   "add",
	Short: "Add an intentional name or token reuse exception",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, _ []string) error {
		return runNamesExceptionsAdd(cmd.OutOrStdout())
	},
}

var namesExceptionsRemoveCmd = &cobra.Command{
	Use:   "remove <token-or-name>",
	Short: "Remove an exception matching a token or name",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		return runNamesExceptionsRemove(cmd.OutOrStdout(), args[0])
	},
}

type namesScopeBundle struct {
	projects        []*storage.Project
	exceptionRoots  []string
	denylistSources []names.DenylistSource
	evalCtx         names.EvalContext
}

func loadNamesScopeBundle(target string) (*namesScopeBundle, error) {
	switch {
	case isSettingTarget(target):
		return loadSettingNamesBundle(target)
	case isSeriesTarget(target):
		return loadSeriesNamesBundle(target)
	default:
		return loadBookNamesBundle(target)
	}
}

func loadSettingNamesBundle(target string) (*namesScopeBundle, error) {
	s, err := setting.Open(target)
	if err != nil {
		return nil, err
	}
	books, err := s.OpenMemberBooks()
	if err != nil {
		return nil, err
	}
	excRoots := collectUniqueRoots(s.Root, books)
	sources := collectSettingDenylistSources(s, books)
	return &namesScopeBundle{
		projects:        books,
		exceptionRoots:  excRoots,
		denylistSources: sources,
		evalCtx: names.EvalContext{
			SettingIDs: []string{s.Manifest.ID},
		},
	}, nil
}

func loadSeriesNamesBundle(target string) (*namesScopeBundle, error) {
	sr, err := series.OpenSeries(target)
	if err != nil {
		return nil, err
	}
	books, err := sr.OpenBooks()
	if err != nil {
		return nil, err
	}
	excRoots := collectUniqueRoots(sr.Root, books)
	sources := collectSeriesDenylistSources(sr, books)
	return &namesScopeBundle{
		projects:        books,
		exceptionRoots:  excRoots,
		denylistSources: sources,
		evalCtx: names.EvalContext{
			SeriesID: sr.Manifest.ID,
		},
	}, nil
}

func loadBookNamesBundle(target string) (*namesScopeBundle, error) {
	proj, err := storage.OpenProject(storage.ResolveProjectRoot(target))
	if err != nil {
		return nil, err
	}
	bookID := proj.Manifest.ID
	if bookID == "" {
		bookID = filepath.Base(proj.Root)
	}
	var settingIDs []string
	for _, r := range proj.SettingRoots() {
		if s, openErr := setting.Open(r); openErr == nil && s.Manifest.ID != "" {
			settingIDs = append(settingIDs, s.Manifest.ID)
		}
	}
	seriesID := ""
	if proj.HasSharedBible() {
		if sr, openErr := series.OpenSeries(proj.SeriesRoot()); openErr == nil {
			seriesID = sr.Manifest.ID
		}
	}
	return &namesScopeBundle{
		projects:        []*storage.Project{proj},
		exceptionRoots:  proj.BibleRoots(),
		denylistSources: names.SourcesForProject(proj),
		evalCtx: names.EvalContext{
			BookID:     bookID,
			SeriesID:   seriesID,
			SettingIDs: settingIDs,
		},
	}, nil
}

func collectUniqueRoots(primary string, books []*storage.Project) []string {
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
	add(primary)
	for _, b := range books {
		for _, r := range b.BibleRoots() {
			add(r)
		}
	}
	return roots
}

func collectSettingDenylistSources(s *setting.Setting, books []*storage.Project) []names.DenylistSource {
	var raw []names.DenylistSource
	if gp := storage.GlobalDenylistPath(); gp != "" {
		raw = append(raw, names.DenylistSource{Scope: scopeGlobal, Path: gp})
	}
	raw = append(raw, names.DenylistSource{
		Scope: scopeSettingPrefix + s.Manifest.ID,
		Path:  names.DenylistPath(s.Root),
	})
	for _, b := range books {
		raw = append(raw, names.SourcesForProject(b)...)
	}
	return dedupeDenylistSources(raw)
}

func collectSeriesDenylistSources(sr *series.Series, books []*storage.Project) []names.DenylistSource {
	var raw []names.DenylistSource
	if gp := storage.GlobalDenylistPath(); gp != "" {
		raw = append(raw, names.DenylistSource{Scope: scopeGlobal, Path: gp})
	}
	raw = append(raw, names.DenylistSource{
		Scope: settingTargetSeries,
		Path:  names.DenylistPath(sr.Root),
	})
	for _, b := range books {
		raw = append(raw, names.SourcesForProject(b)...)
	}
	return dedupeDenylistSources(raw)
}

func dedupeDenylistSources(raw []names.DenylistSource) []names.DenylistSource {
	seen := make(map[string]bool, len(raw))
	out := make([]names.DenylistSource, 0, len(raw))
	for _, src := range raw {
		if strings.TrimSpace(src.Path) == "" {
			continue
		}
		clean := filepath.Clean(src.Path)
		if seen[clean] {
			continue
		}
		seen[clean] = true
		src.Path = clean
		out = append(out, src)
	}
	return out
}

func runNamesList(w io.Writer, target string) error {
	bundle, err := loadNamesScopeBundle(target)
	if err != nil {
		return err
	}
	reg, err := names.BuildRegistry(bundle.projects, names.RegistryOptions{ScanProse: namesListScanProse})
	if err != nil {
		return err
	}
	entries := reg.Entries
	if strings.TrimSpace(namesListType) != "" {
		entries = reg.Filter(core.NoteType(strings.TrimSpace(namesListType)), "")
	}
	if entries == nil {
		entries = []names.NameEntry{}
	}

	fmtName := strings.ToLower(strings.TrimSpace(namesListFormat))
	if flagJSON {
		fmtName = formatJSON
	}
	switch fmtName {
	case "", formatText:
		printNameEntriesText(w, entries)
		return nil
	case formatJSON:
		return writeJSON(w, entries)
	case formatCSV:
		return writeNameEntriesCSV(w, entries)
	default:
		return fmt.Errorf("names list: unsupported format %q (expected text, json, or csv)", namesListFormat)
	}
}

func printNameEntriesText(w io.Writer, entries []names.NameEntry) {
	if len(entries) == 0 {
		_, _ = fmt.Fprintln(w, "No names found.")
		return
	}
	for _, e := range entries {
		kind := string(e.NoteType)
		if e.FromProse {
			kind = "prose"
		}
		aliasTag := ""
		if e.IsAlias {
			aliasTag = " (alias)"
		}
		scope := e.SourceScope
		if e.BookID != "" {
			scope = e.BookID
		}
		_, _ = fmt.Fprintf(w, "- %s%s [%s | %s | %s]\n", e.RawName, aliasTag, kind, e.EntityID, scope)
	}
}

func writeNameEntriesCSV(w io.Writer, entries []names.NameEntry) error {
	cw := csv.NewWriter(w)
	if err := cw.Write([]string{
		"raw_name", "normalized", "entity_id", "note_type",
		"is_alias", "source_scope", "book_id", "from_prose",
	}); err != nil {
		return err
	}
	for _, e := range entries {
		if err := cw.Write([]string{
			e.RawName,
			e.Normalized,
			e.EntityID,
			string(e.NoteType),
			strconv.FormatBool(e.IsAlias),
			e.SourceScope,
			e.BookID,
			strconv.FormatBool(e.FromProse),
		}); err != nil {
			return err
		}
	}
	cw.Flush()
	return cw.Error()
}

func runNamesLookup(w io.Writer, query, target string) error {
	bundle, err := loadNamesScopeBundle(target)
	if err != nil {
		return err
	}
	reg, err := names.BuildRegistry(bundle.projects, names.RegistryOptions{ScanProse: namesLookupScanProse})
	if err != nil {
		return err
	}
	matches := reg.Lookup(query)
	if matches == nil {
		matches = []names.NameEntry{}
	}
	if flagJSON {
		return writeJSON(w, matches)
	}
	if len(matches) == 0 {
		_, err = fmt.Fprintf(w, "No names matching %q.\n", query)
		return err
	}
	printNameEntriesText(w, matches)
	return nil
}

func runNamesCollisions(w io.Writer, target string) error {
	bundle, err := loadNamesScopeBundle(target)
	if err != nil {
		return err
	}
	reg, err := names.BuildRegistry(bundle.projects, names.RegistryOptions{ScanProse: namesCollisionsScanProse})
	if err != nil {
		return err
	}
	excs, err := names.LoadLayeredExceptions(bundle.exceptionRoots)
	if err != nil {
		return err
	}
	collisions := names.DetectCollisions(reg, names.CollisionOptions{
		Projects:     bundle.projects,
		Exceptions:   excs,
		CrossBook:    namesCollisionsCrossBook,
		CrossSeries:  namesCollisionsCrossSeries,
		NoteType:     core.NoteType(strings.TrimSpace(namesCollisionsType)),
		FilterCommon: namesCollisionsFilterCommon,
	})
	if collisions == nil {
		collisions = []names.Collision{}
	}
	if namesCollisionsSummary {
		summaries := make([]names.CollisionSummary, 0, len(collisions))
		for _, col := range collisions {
			summaries = append(summaries, names.SummarizeCollision(col))
		}
		if flagJSON {
			return writeJSON(w, summaries)
		}
		if len(summaries) == 0 {
			_, err = fmt.Fprintln(w, "No name collisions found.")
			return err
		}
		for _, s := range summaries {
			_, _ = fmt.Fprintf(w, "[%s/%s] %q books=[%s]\n",
				strings.ToUpper(s.Severity), s.Kind, s.Key, strings.Join(s.Books, ", "))
			for _, b := range s.BibleEntities {
				_, _ = fmt.Fprintf(w, "  BIBLE: %s (%s, %s) names=%v\n", b.EntityID, b.NoteType, b.SourceScope, b.Names)
			}
			for _, p := range s.ProseByBook {
				_, _ = fmt.Fprintf(
					w,
					"  PROSE [%s] (%d ch, forms=%v): %s\n",
					p.BookTitle,
					p.ChapterHits,
					p.Forms,
					p.Sample,
				)
			}
		}
		return nil
	}
	if flagJSON {
		return writeJSON(w, collisions)
	}
	if len(collisions) == 0 {
		_, err = fmt.Fprintln(w, "No name collisions found.")
		return err
	}
	for _, col := range collisions {
		_, _ = fmt.Fprintf(w, "[%s] %s collision on %q: entities=%s books=%s\n",
			strings.ToUpper(col.Severity), col.Kind, col.Key,
			strings.Join(col.EntityIDs, ", "), strings.Join(col.Books, ", "))
	}
	return nil
}

func runNamesAvailable(w io.Writer, queries []string, target string) error {
	bundle, err := loadNamesScopeBundle(target)
	if err != nil {
		return err
	}
	reg, err := names.BuildRegistry(bundle.projects, names.RegistryOptions{ScanProse: namesAvailableScanProse})
	if err != nil {
		return err
	}
	results := names.CheckAvailability(reg, queries)
	if flagJSON {
		return writeJSON(w, results)
	}
	for _, r := range results {
		if r.Available {
			_, _ = fmt.Fprintf(w, "[CLEAN] %s\n", r.Query)
			continue
		}
		_, _ = fmt.Fprintf(w, "[USED]  %s (bible=%d prose=%d books=[%s])\n",
			r.Query, r.BibleHits, r.ProseHits, strings.Join(r.Books, ", "))
	}
	return nil
}

func runNamesDenylistList(w io.Writer, target string) error {
	var sources []names.DenylistSource
	scope := strings.ToLower(strings.TrimSpace(namesDenylistListScope))
	if scope != "" {
		path, resolvedScope, err := resolveDenylistFilePath(scope, target)
		if err != nil {
			return err
		}
		sources = []names.DenylistSource{{Scope: resolvedScope, Path: path}}
	} else {
		bundle, err := loadNamesScopeBundle(target)
		if err != nil {
			return err
		}
		sources = bundle.denylistSources
	}

	dl, err := names.LoadLayeredDenylist(sources)
	if err != nil {
		return err
	}
	if dl.Rules == nil {
		dl.Rules = []names.DenylistRule{}
	}
	if dl.Allow == nil {
		dl.Allow = []names.AllowEntry{}
	}
	if flagJSON {
		return writeJSON(w, dl)
	}
	if len(dl.Rules) == 0 && len(dl.Allow) == 0 {
		_, err = fmt.Fprintln(w, "No denylist rules configured.")
		return err
	}
	for _, r := range dl.Rules {
		_, _ = fmt.Fprintf(w, "- [%s] %s (%s, match=%s) %s\n",
			r.SourceScope, r.Pattern, r.ID, r.Match, r.Reason)
	}
	return nil
}

func runNamesDenylistAdd(w io.Writer) error {
	pattern := strings.TrimSpace(namesDenylistAddPattern)
	if pattern == "" {
		return errors.New("names denylist add: --pattern is required")
	}
	matchMode, err := parseMatchMode(namesDenylistAddMatch)
	if err != nil {
		return err
	}
	if matchMode == names.MatchRegex {
		expr := pattern
		if !namesDenylistAddCaseSensitive {
			expr = "(?i)" + expr
		}
		if _, compileErr := regexp.Compile(expr); compileErr != nil {
			return fmt.Errorf("names denylist add: invalid regex %q: %w", pattern, compileErr)
		}
	}

	target := namesDenylistAddTarget
	if strings.TrimSpace(target) == "" {
		target = flagProject
	}
	path, scopeLabel, err := resolveDenylistFilePath(namesDenylistAddScope, target)
	if err != nil {
		return err
	}
	df, err := names.LoadDenylistFile(path)
	if err != nil {
		return err
	}

	noteTypes := make([]core.NoteType, 0, len(namesDenylistAddTypes))
	for _, t := range namesDenylistAddTypes {
		if trimmed := strings.TrimSpace(t); trimmed != "" {
			noteTypes = append(noteTypes, core.NoteType(trimmed))
		}
	}
	rule := names.DenylistRule{
		ID:            "rule-" + storage.Slugify(pattern),
		Pattern:       pattern,
		Match:         matchMode,
		CaseSensitive: namesDenylistAddCaseSensitive,
		Types:         noteTypes,
		Books:         trimNonEmpty(namesDenylistAddBooks),
		Series:        trimNonEmpty(namesDenylistAddSeries),
		Settings:      trimNonEmpty(namesDenylistAddSettings),
		Reason:        strings.TrimSpace(namesDenylistAddReason),
		Suggest:       trimNonEmpty(namesDenylistAddSuggest),
		SourceScope:   scopeLabel,
		SourcePath:    path,
	}
	df.Rules = append(df.Rules, rule)
	if err := names.SaveDenylistFile(path, df); err != nil {
		return err
	}
	if flagJSON {
		return writeJSON(w, rule)
	}
	_, err = fmt.Fprintf(w, "Added denylist rule %q (%s) to %s\n", rule.Pattern, rule.ID, path)
	return err
}

func runNamesDenylistRemove(w io.Writer, idOrPattern string) error {
	target := namesDenylistRemoveTarget
	if strings.TrimSpace(target) == "" {
		target = flagProject
	}
	path, _, err := resolveDenylistFilePath(namesDenylistRemoveScope, target)
	if err != nil {
		return err
	}
	df, err := names.LoadDenylistFile(path)
	if err != nil {
		return err
	}
	kept := make([]names.DenylistRule, 0, len(df.Rules))
	removed := 0
	for _, r := range df.Rules {
		if r.ID == idOrPattern || strings.EqualFold(r.Pattern, idOrPattern) {
			removed++
			continue
		}
		kept = append(kept, r)
	}
	if removed == 0 {
		return fmt.Errorf("names denylist remove: rule %q not found in %s", idOrPattern, path)
	}
	df.Rules = kept
	if err := names.SaveDenylistFile(path, df); err != nil {
		return err
	}
	if flagJSON {
		return writeJSON(w, map[string]any{
			"removed":   removed,
			"query":     idOrPattern,
			jsonKeyPath: path,
		})
	}
	_, err = fmt.Fprintf(w, "Removed %d denylist rule(s) matching %q from %s\n", removed, idOrPattern, path)
	return err
}

func runNamesDenylistCheck(w io.Writer, target string) error {
	bundle, err := loadNamesScopeBundle(target)
	if err != nil {
		return err
	}
	reg, err := names.BuildRegistry(bundle.projects, names.RegistryOptions{ScanProse: namesDenylistCheckScanProse})
	if err != nil {
		return err
	}
	dl, err := names.LoadLayeredDenylist(bundle.denylistSources)
	if err != nil {
		return err
	}
	hits, err := names.EvaluateDenylist(dl, reg.Entries, bundle.evalCtx)
	if err != nil {
		return err
	}
	if hits == nil {
		hits = []names.DenylistHit{}
	}
	if flagJSON {
		return writeJSON(w, hits)
	}
	if len(hits) == 0 {
		_, err = fmt.Fprintln(w, "No denylist violations found.")
		return err
	}
	for _, h := range hits {
		_, _ = fmt.Fprintf(w, "[DENYLIST] %q matched pattern %q (%s) in %s\n",
			h.Entry.RawName, h.Rule.Pattern, h.Rule.SourceScope, h.Entry.EntityID)
	}
	return nil
}

func runNamesExceptionsList(w io.Writer, target string) error {
	bundle, err := loadNamesScopeBundle(target)
	if err != nil {
		return err
	}
	excs, err := names.LoadLayeredExceptions(bundle.exceptionRoots)
	if err != nil {
		return err
	}
	if excs == nil {
		excs = []names.ExceptionEntry{}
	}
	if flagJSON {
		return writeJSON(w, excs)
	}
	if len(excs) == 0 {
		_, err = fmt.Fprintln(w, "No name exceptions configured.")
		return err
	}
	for _, e := range excs {
		key := e.Name
		if key == "" {
			key = e.Token
		}
		var scopeParts []string
		if e.SourceScope != "" {
			scopeParts = append(scopeParts, "scope="+e.SourceScope)
		}
		if len(e.Books) > 0 {
			scopeParts = append(scopeParts, "books=["+strings.Join(e.Books, ", ")+"]")
		}
		if len(e.Series) > 0 {
			scopeParts = append(scopeParts, "series=["+strings.Join(e.Series, ", ")+"]")
		}
		if len(e.Settings) > 0 {
			scopeParts = append(scopeParts, "settings=["+strings.Join(e.Settings, ", ")+"]")
		}
		scopeSuffix := ""
		if len(scopeParts) > 0 {
			scopeSuffix = " " + strings.Join(scopeParts, " ")
		}
		_, _ = fmt.Fprintf(w, "- %q entities=[%s]%s reason=%q (%s)\n",
			key, strings.Join(e.EntityIDs, ", "), scopeSuffix, e.Reason, e.SourcePath)
	}
	return nil
}

func runNamesExceptionsAdd(w io.Writer) error {
	token := strings.TrimSpace(namesExceptionsAddToken)
	name := strings.TrimSpace(namesExceptionsAddName)
	entities := trimNonEmpty(namesExceptionsAddEntities)
	if token == "" && name == "" && len(entities) == 0 {
		return errors.New("names exceptions add: at least one of --token, --name, or --entity is required")
	}

	target := namesExceptionsAddTarget
	if strings.TrimSpace(target) == "" {
		target = flagProject
	}
	path, err := resolveExceptionsFilePath(namesExceptionsAddScope, target)
	if err != nil {
		return err
	}
	ef, err := names.LoadExceptionFile(path)
	if err != nil {
		return err
	}
	entry := names.ExceptionEntry{
		Token:      token,
		Name:       name,
		EntityIDs:  entities,
		Books:      trimNonEmpty(namesExceptionsAddBooks),
		Series:     trimNonEmpty(namesExceptionsAddSeries),
		Settings:   trimNonEmpty(namesExceptionsAddSettings),
		Reason:     strings.TrimSpace(namesExceptionsAddReason),
		SourcePath: path,
	}
	ef.Exceptions = append(ef.Exceptions, entry)
	if err := names.SaveExceptionFile(path, ef); err != nil {
		return err
	}
	if flagJSON {
		return writeJSON(w, entry)
	}
	_, err = fmt.Fprintf(w, "Added name exception to %s\n", path)
	return err
}

func runNamesExceptionsRemove(w io.Writer, tokenOrName string) error {
	target := namesExceptionsRemoveTarget
	if strings.TrimSpace(target) == "" {
		target = flagProject
	}
	path, err := resolveExceptionsFilePath(namesExceptionsRemoveScope, target)
	if err != nil {
		return err
	}
	ef, err := names.LoadExceptionFile(path)
	if err != nil {
		return err
	}
	kept := make([]names.ExceptionEntry, 0, len(ef.Exceptions))
	removed := 0
	for _, e := range ef.Exceptions {
		if strings.EqualFold(e.Token, tokenOrName) || strings.EqualFold(e.Name, tokenOrName) {
			removed++
			continue
		}
		kept = append(kept, e)
	}
	if removed == 0 {
		return fmt.Errorf("names exceptions remove: exception %q not found in %s", tokenOrName, path)
	}
	ef.Exceptions = kept
	if err := names.SaveExceptionFile(path, ef); err != nil {
		return err
	}
	if flagJSON {
		return writeJSON(w, map[string]any{
			"removed":   removed,
			"query":     tokenOrName,
			jsonKeyPath: path,
		})
	}
	_, err = fmt.Fprintf(w, "Removed %d exception(s) matching %q from %s\n", removed, tokenOrName, path)
	return err
}

func resolveDenylistFilePath(scope, target string) (string, string, error) {
	normScope := strings.ToLower(strings.TrimSpace(scope))
	if normScope == "" {
		normScope = inferScopeFromTarget(target)
	}
	switch normScope {
	case scopeGlobal:
		gp := storage.GlobalDenylistPath()
		if gp == "" {
			return "", "", errors.New("names: cannot determine global denylist path")
		}
		return gp, scopeGlobal, nil
	case settingTargetSetting:
		s, err := setting.Open(target)
		if err != nil {
			return "", "", err
		}
		return names.DenylistPath(s.Root), scopeSettingPrefix + s.Manifest.ID, nil
	case settingTargetSeries:
		sr, err := series.OpenSeries(target)
		if err != nil {
			return "", "", err
		}
		return names.DenylistPath(sr.Root), settingTargetSeries, nil
	case settingTargetBook:
		proj, err := storage.OpenProject(storage.ResolveProjectRoot(target))
		if err != nil {
			return "", "", err
		}
		return names.DenylistPath(proj.Root), "book:" + proj.Manifest.ID, nil
	default:
		return "", "", fmt.Errorf("names: unsupported scope %q (expected global, setting, series, or book)", scope)
	}
}

func resolveExceptionsFilePath(scope, target string) (string, error) {
	normScope := strings.ToLower(strings.TrimSpace(scope))
	if normScope == "" {
		normScope = inferScopeFromTarget(target)
	}
	switch normScope {
	case settingTargetSetting:
		s, err := setting.Open(target)
		if err != nil {
			return "", err
		}
		return names.ExceptionsPath(s.Root), nil
	case settingTargetSeries:
		sr, err := series.OpenSeries(target)
		if err != nil {
			return "", err
		}
		return names.ExceptionsPath(sr.Root), nil
	case settingTargetBook:
		proj, err := storage.OpenProject(storage.ResolveProjectRoot(target))
		if err != nil {
			return "", err
		}
		return names.ExceptionsPath(proj.Root), nil
	default:
		return "", fmt.Errorf("names: unsupported exception scope %q (expected setting, series, or book)", scope)
	}
}

func inferScopeFromTarget(target string) string {
	switch {
	case isSettingTarget(target):
		return settingTargetSetting
	case isSeriesTarget(target):
		return settingTargetSeries
	default:
		return settingTargetBook
	}
}

func parseMatchMode(raw string) (names.MatchMode, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", string(names.MatchToken):
		return names.MatchToken, nil
	case string(names.MatchExact):
		return names.MatchExact, nil
	case string(names.MatchRegex):
		return names.MatchRegex, nil
	default:
		return "", fmt.Errorf("names: unsupported match mode %q (expected token, exact, or regex)", raw)
	}
}

func trimNonEmpty(values []string) []string {
	var out []string
	for _, v := range values {
		if trimmed := strings.TrimSpace(v); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

func init() {
	namesListCmd.Flags().StringVar(&namesListType, "type", "", "Filter by note type (e.g. character, location)")
	namesListCmd.Flags().BoolVar(&namesListScanProse, "scan-prose", false, "Include prose proper nouns")
	namesListCmd.Flags().StringVar(&namesListFormat, "format", formatText, "Output format: text | json | csv")

	namesLookupCmd.Flags().BoolVar(&namesLookupScanProse, "scan-prose", false, "Include prose proper nouns")
	namesCollisionsCmd.Flags().BoolVar(&namesCollisionsScanProse, "scan-prose", false, "Include prose proper nouns")
	namesCollisionsCmd.Flags().
		BoolVar(&namesCollisionsCrossBook, "cross-book", false, "Only report collisions spanning 2+ books")
	namesCollisionsCmd.Flags().
		BoolVar(&namesCollisionsCrossSeries, "cross-series", false, "Only report collisions spanning 2+ independent books/series")
	namesCollisionsCmd.Flags().
		StringVar(&namesCollisionsType, "type", "", "Filter to collisions involving a Bible note type (e.g. character, location)")
	namesCollisionsCmd.Flags().
		BoolVar(&namesCollisionsFilterCommon, "filter-common", false, "Filter out common prose-only noise and sentence-initial words")
	namesCollisionsCmd.Flags().
		BoolVar(&namesCollisionsSummary, "summary", false, "Print compact grouped summaries instead of raw per-chapter hits")

	namesAvailableCmd.Flags().
		StringVar(&namesAvailableTarget, "target", "", "Target setting, series, or book directory")
	namesAvailableCmd.Flags().
		BoolVar(&namesAvailableScanProse, "scan-prose", true, "Include prose proper nouns (default true)")

	namesDenylistListCmd.Flags().
		StringVar(&namesDenylistListScope, "scope", "", "Filter to one scope: global | setting | series | book")

	namesDenylistAddCmd.Flags().StringVar(&namesDenylistAddPattern, "pattern", "", "Pattern to deny (required)")
	namesDenylistAddCmd.Flags().
		StringVar(&namesDenylistAddScope, "scope", "", "Target scope: global | setting | series | book")
	namesDenylistAddCmd.Flags().
		StringVar(&namesDenylistAddTarget, "target", "", "Target setting, series, or book directory")
	namesDenylistAddCmd.Flags().
		StringVar(&namesDenylistAddMatch, "match", string(names.MatchToken), "Match mode: token | exact | regex")
	namesDenylistAddCmd.Flags().
		BoolVar(&namesDenylistAddCaseSensitive, "case-sensitive", false, "Enable case-sensitive matching")
	namesDenylistAddCmd.Flags().
		StringArrayVar(&namesDenylistAddTypes, "type", nil, "Restrict to note type (repeatable)")
	namesDenylistAddCmd.Flags().
		StringArrayVar(&namesDenylistAddBooks, "book", nil, "Restrict to book ID (repeatable)")
	namesDenylistAddCmd.Flags().
		StringArrayVar(&namesDenylistAddSeries, "series", nil, "Restrict to series ID (repeatable)")
	namesDenylistAddCmd.Flags().
		StringArrayVar(&namesDenylistAddSettings, "setting", nil, "Restrict to setting ID (repeatable)")
	namesDenylistAddCmd.Flags().StringVar(&namesDenylistAddReason, "reason", "", "Reason for denying this name")
	namesDenylistAddCmd.Flags().
		StringArrayVar(&namesDenylistAddSuggest, "suggest", nil, "Suggested replacement name (repeatable)")

	namesDenylistRemoveCmd.Flags().
		StringVar(&namesDenylistRemoveScope, "scope", "", "Target scope: global | setting | series | book")
	namesDenylistRemoveCmd.Flags().
		StringVar(&namesDenylistRemoveTarget, "target", "", "Target setting, series, or book directory")

	namesDenylistCheckCmd.Flags().
		BoolVar(&namesDenylistCheckScanProse, "scan-prose", false, "Include prose proper nouns")

	namesDenylistCmd.AddCommand(
		namesDenylistListCmd,
		namesDenylistAddCmd,
		namesDenylistRemoveCmd,
		namesDenylistCheckCmd,
	)

	namesExceptionsAddCmd.Flags().
		StringVar(&namesExceptionsAddScope, "scope", "", "Target scope: setting | series | book")
	namesExceptionsAddCmd.Flags().
		StringVar(&namesExceptionsAddTarget, "target", "", "Target setting, series, or book directory")
	namesExceptionsAddCmd.Flags().StringVar(&namesExceptionsAddToken, "token", "", "Exempted distinctive token")
	namesExceptionsAddCmd.Flags().StringVar(&namesExceptionsAddName, "name", "", "Exempted full name")
	namesExceptionsAddCmd.Flags().
		StringArrayVar(&namesExceptionsAddEntities, "entity", nil, "Exempted entity ID (repeatable)")
	namesExceptionsAddCmd.Flags().
		StringArrayVar(&namesExceptionsAddBooks, "book", nil, "Restrict exception to book ID (repeatable)")
	namesExceptionsAddCmd.Flags().
		StringArrayVar(&namesExceptionsAddSeries, "series", nil, "Restrict exception to series ID (repeatable)")
	namesExceptionsAddCmd.Flags().
		StringArrayVar(&namesExceptionsAddSettings, "setting", nil, "Restrict exception to setting ID (repeatable)")
	namesExceptionsAddCmd.Flags().StringVar(&namesExceptionsAddReason, "reason", "", "Reason for intentional reuse")

	namesExceptionsRemoveCmd.Flags().
		StringVar(&namesExceptionsRemoveScope, "scope", "", "Target scope: setting | series | book")
	namesExceptionsRemoveCmd.Flags().
		StringVar(&namesExceptionsRemoveTarget, "target", "", "Target setting, series, or book directory")

	namesExceptionsCmd.AddCommand(
		namesExceptionsListCmd,
		namesExceptionsAddCmd,
		namesExceptionsRemoveCmd,
	)

	namesCmd.AddCommand(
		namesListCmd,
		namesLookupCmd,
		namesCollisionsCmd,
		namesAvailableCmd,
		namesDenylistCmd,
		namesExceptionsCmd,
	)
	rootCmd.AddCommand(namesCmd)
}
