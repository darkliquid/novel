package commands

import (
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/darkliquid/novel/pkg/core"
	"github.com/darkliquid/novel/pkg/setting"
	"github.com/darkliquid/novel/pkg/storage"
)

const (
	settingManifestFile  = "setting.json"
	seriesManifestFile   = "series.json"
	bookManifestFile     = "book.json"
	formatMarkdown       = "md"
	formatMarkdownLong   = "markdown"
	minNoteSpecParts     = 2
	exactTwoArgs         = 2
	defaultDossierLimit  = 0
	scopeSettingPrefix   = "setting:"
	settingTargetBook    = "book"
	settingTargetSeries  = "series"
	settingTargetSetting = "setting"
)

var (
	settingInitTitle       string
	settingInitDescription string
	settingInitTags        []string
	settingInitAlias       string

	settingBuildFrom        []string
	settingBuildTitle       string
	settingBuildDescription string
	settingBuildOutPlan     string

	settingRemoveCopyReferenced bool

	settingPromotePlan         string
	settingPromoteNotes        []string
	settingPromoteSharedOnly   bool
	settingPromoteKeepOverlays bool
	settingPromoteDryRun       bool
	settingPromoteForceMerge   bool

	settingDemoteIDs      []string
	settingDemoteTo       string
	settingDemoteFromPlan string
	settingDemoteDryRun   bool

	settingSnapshotKind string

	settingCheckScanProse bool
	settingCheckFormat    string

	settingDossierSetting     string
	settingDossierMaxExcerpts int
	settingDossierFormat      string

	settingFixDryRun          bool
	settingFixUseSuggestions  bool
	settingFixOutPlan         string
	settingFixSuggestComments bool
	settingFixApply           bool
	settingFixPlan            string
	settingFixAuthor          string
)

var settingCmd = &cobra.Command{
	Use:   "setting",
	Short: "Manage shared settings, cross-book continuity checks, and promotion plans",
}

var settingInitCmd = &cobra.Command{
	Use:   "init <dir>",
	Short: "Initialize a new shared setting workspace (setting.json, notes/, links/, names/)",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		return runSettingInit(cmd.OutOrStdout(), args[0])
	},
}

var settingBuildCmd = &cobra.Command{
	Use:   "build <dir>",
	Short: "Create or update a setting from books or series and analyze promotion candidates",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		return runSettingBuild(cmd.OutOrStdout(), args[0])
	},
}

var settingInfoCmd = &cobra.Command{
	Use:   "info [setting-or-book-dir]",
	Short: "Show setting details or a book's linked settings",
	Args:  cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		return runSettingInfo(cmd.OutOrStdout(), resolveOptionalTarget(args))
	},
}

var settingListCmd = &cobra.Command{
	Use:   subcmdList,
	Short: "List registered @alias settings from user global config",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, _ []string) error {
		return runSettingList(cmd.OutOrStdout())
	},
}

var settingRegisterCmd = &cobra.Command{
	Use:   "register <alias> <dir>",
	Short: "Register a global @alias for a shared setting directory",
	Args:  cobra.ExactArgs(exactTwoArgs),
	RunE: func(cmd *cobra.Command, args []string) error {
		return runSettingRegister(cmd.OutOrStdout(), args[0], args[1])
	},
}

var settingUnregisterCmd = &cobra.Command{
	Use:   "unregister <alias>",
	Short: "Remove a global @alias for a shared setting",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		return runSettingUnregister(cmd.OutOrStdout(), args[0])
	},
}

var settingAddCmd = &cobra.Command{
	Use:   "add <setting> <book-or-series>",
	Short: "Link a book or series into a shared setting and run a preflight check",
	Args:  cobra.ExactArgs(exactTwoArgs),
	RunE: func(cmd *cobra.Command, args []string) error {
		return runSettingAdd(cmd.OutOrStdout(), args[0], args[1])
	},
}

var settingRemoveCmd = &cobra.Command{
	Use:   "remove <setting> <book-or-series>",
	Short: "Detach a book or series from a shared setting",
	Args:  cobra.ExactArgs(exactTwoArgs),
	RunE: func(cmd *cobra.Command, args []string) error {
		return runSettingRemove(cmd.OutOrStdout(), args[0], args[1])
	},
}

var settingPromoteCmd = &cobra.Command{
	Use:   "promote <setting>",
	Short: "Promote selected Story Bible entities from member books into a shared setting",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		return runSettingPromote(cmd.OutOrStdout(), args[0])
	},
}

var settingCheckCmd = &cobra.Command{
	Use:          "check [setting-or-book-dir]",
	Short:        "Run deterministic setting compatibility, naming, and geography checks",
	Args:         cobra.MaximumNArgs(1),
	SilenceUsage: true,
	RunE: func(cmd *cobra.Command, args []string) error {
		return runSettingCheck(cmd.OutOrStdout(), resolveOptionalTarget(args))
	},
}

var settingAuditDossierCmd = &cobra.Command{
	Use:   "audit-dossier [book-dir]",
	Short: "Build a continuity audit dossier pairing setting canon with manuscript excerpts",
	Args:  cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		return runSettingAuditDossier(cmd.OutOrStdout(), resolveOptionalTarget(args))
	},
}

var settingFixCmd = &cobra.Command{
	Use:   "fix [setting-or-book-dir]",
	Short: "Plan, comment, or apply deterministic fixes for setting check findings",
	Args:  cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		return runSettingFix(cmd.OutOrStdout(), resolveOptionalTarget(args))
	},
}

func writeJSON(w io.Writer, v any) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}

func resolveOptionalTarget(args []string) string {
	if len(args) > 0 && strings.TrimSpace(args[0]) != "" {
		return args[0]
	}
	return flagProject
}

func isSettingTarget(target string) bool {
	trimmed := strings.TrimSpace(target)
	if strings.HasPrefix(trimmed, "@") {
		return true
	}
	_, err := os.Stat(filepath.Join(trimmed, settingManifestFile))
	return err == nil
}

func isSeriesTarget(target string) bool {
	trimmed := strings.TrimSpace(target)
	_, err := os.Stat(filepath.Join(trimmed, seriesManifestFile))
	return err == nil
}

type settingWorkspacePayload struct {
	Root     string               `json:"root"`
	Alias    string               `json:"alias,omitempty"`
	Manifest core.SettingManifest `json:"manifest"`
}

func runSettingInit(w io.Writer, dir string) error {
	s, err := setting.Init(dir, settingInitTitle, settingInitDescription, settingInitTags)
	if err != nil {
		return err
	}
	alias := strings.TrimPrefix(strings.TrimSpace(settingInitAlias), "@")
	if alias != "" {
		if err := storage.RegisterSettingAlias(alias, s.Root); err != nil {
			return err
		}
	}
	if flagJSON {
		return writeJSON(w, settingWorkspacePayload{
			Root:     s.Root,
			Alias:    alias,
			Manifest: s.Manifest,
		})
	}
	aliasNote := ""
	if alias != "" {
		aliasNote = fmt.Sprintf(" (registered as @%s)", alias)
	}
	_, err = fmt.Fprintf(w, "Initialized setting %q (%s) at %s%s\n",
		s.Manifest.Title, s.Manifest.ID, s.Root, aliasNote)
	return err
}

func runSettingBuild(w io.Writer, dir string) error {
	resolvedFrom := make([]string, 0, len(settingBuildFrom))
	for _, raw := range settingBuildFrom {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			continue
		}
		absPath, err := filepath.Abs(trimmed)
		if err != nil {
			return fmt.Errorf("setting build: resolve --from %q: %w", raw, err)
		}
		resolvedFrom = append(resolvedFrom, absPath)
	}

	s, report, err := setting.Build(dir, setting.BuildOptions{
		Title:       settingBuildTitle,
		Description: settingBuildDescription,
		From:        resolvedFrom,
	})
	if err != nil {
		return err
	}

	if strings.TrimSpace(settingBuildOutPlan) != "" {
		planCandidates := make([]setting.PromoteCandidate, 0,
			len(report.SharedCandidates)+len(report.WorldCandidates))
		planCandidates = append(planCandidates, report.SharedCandidates...)
		planCandidates = append(planCandidates, report.WorldCandidates...)
		if err := setting.SavePromotePlan(settingBuildOutPlan, planCandidates); err != nil {
			return err
		}
	}

	if flagJSON {
		return writeJSON(w, report)
	}
	_, _ = fmt.Fprintf(w, "Built setting %q (%s) at %s\n", s.Manifest.Title, s.Manifest.ID, s.Root)
	_, _ = fmt.Fprintf(w, "Member books: %d | Shared candidates: %d | World candidates: %d | Book-local: %d\n",
		len(report.MemberBooks), len(report.SharedCandidates),
		len(report.WorldCandidates), len(report.BookLocal))
	if len(report.Collisions) > 0 || len(report.DenylistHits) > 0 {
		_, _ = fmt.Fprintf(w, "Diagnostics: %d collision(s), %d denylist hit(s)\n",
			len(report.Collisions), len(report.DenylistHits))
	}
	if strings.TrimSpace(settingBuildOutPlan) != "" {
		_, _ = fmt.Fprintf(w, "Wrote promote plan to %s\n", settingBuildOutPlan)
	}
	return nil
}

type linkedSettingInfo struct {
	ID    string `json:"id,omitempty"`
	Title string `json:"title,omitempty"`
	Root  string `json:"root"`
}

func runSettingInfo(w io.Writer, target string) error {
	if isSettingTarget(target) {
		return printSettingWorkspaceInfo(w, target)
	}
	return printBookLinkedSettingsInfo(w, target)
}

func printSettingWorkspaceInfo(w io.Writer, target string) error {
	s, err := setting.Open(target)
	if err != nil {
		return err
	}
	if flagJSON {
		return writeJSON(w, settingWorkspacePayload{
			Root:     s.Root,
			Manifest: s.Manifest,
		})
	}
	_, _ = fmt.Fprintf(w, "# Setting: %s (`%s`)\n", s.Manifest.Title, s.Manifest.ID)
	_, _ = fmt.Fprintf(w, "Root: %s\n", s.Root)
	if s.Manifest.Description != "" {
		_, _ = fmt.Fprintf(w, "Description: %s\n", s.Manifest.Description)
	}
	if len(s.Manifest.Tags) > 0 {
		_, _ = fmt.Fprintf(w, "Tags: %s\n", strings.Join(s.Manifest.Tags, ", "))
	}
	_, _ = fmt.Fprintf(w, "Books (%d):\n", len(s.Manifest.Books))
	for _, b := range s.Manifest.Books {
		_, _ = fmt.Fprintf(w, "  - %s (`%s`) -> %s\n", b.Title, b.ID, b.Path)
	}
	if len(s.Manifest.Series) > 0 {
		_, _ = fmt.Fprintf(w, "Series (%d):\n", len(s.Manifest.Series))
		for _, sr := range s.Manifest.Series {
			_, _ = fmt.Fprintf(w, "  - %s (`%s`) -> %s\n", sr.Title, sr.ID, sr.Path)
		}
	}
	return nil
}

func printBookLinkedSettingsInfo(w io.Writer, target string) error {
	proj, err := storage.OpenProject(storage.ResolveProjectRoot(target))
	if err != nil {
		return err
	}
	roots, warnings := proj.ResolveSettingRoots()
	linked := make([]linkedSettingInfo, 0, len(roots))
	for _, r := range roots {
		item := linkedSettingInfo{Root: r}
		if s, openErr := setting.Open(r); openErr == nil {
			item.ID = s.Manifest.ID
			item.Title = s.Manifest.Title
		}
		linked = append(linked, item)
	}
	if flagJSON {
		return writeJSON(w, map[string]any{
			"bookId":    proj.Manifest.ID,
			"bookTitle": proj.Manifest.Title,
			"bookRoot":  proj.Root,
			"settings":  linked,
			"warnings":  warnings,
		})
	}
	_, _ = fmt.Fprintf(w, "# Book: %s (`%s`)\n", proj.Manifest.Title, proj.Manifest.ID)
	if len(linked) == 0 {
		_, _ = fmt.Fprintln(w, "Linked settings: none")
	} else {
		_, _ = fmt.Fprintf(w, "Linked settings (%d):\n", len(linked))
		for _, item := range linked {
			if item.Title != "" {
				_, _ = fmt.Fprintf(w, "  - %s (`%s`) -> %s\n", item.Title, item.ID, item.Root)
			} else {
				_, _ = fmt.Fprintf(w, "  - %s\n", item.Root)
			}
		}
	}
	for _, warn := range warnings {
		_, _ = fmt.Fprintf(w, "Warning: %s\n", warn)
	}
	return nil
}

func runSettingList(w io.Writer) error {
	cfg, _, err := storage.LoadConfigFile(storage.UserConfigPath())
	if err != nil {
		return err
	}
	settingsMap := cfg.Settings
	if settingsMap == nil {
		settingsMap = map[string]string{}
	}
	if flagJSON {
		return writeJSON(w, settingsMap)
	}
	if len(settingsMap) == 0 {
		_, _ = fmt.Fprintln(w, "No registered settings.")
		return nil
	}
	aliases := make([]string, 0, len(settingsMap))
	for k := range settingsMap {
		aliases = append(aliases, k)
	}
	slices.Sort(aliases)
	for _, alias := range aliases {
		_, _ = fmt.Fprintf(w, "@%s -> %s\n", alias, settingsMap[alias])
	}
	return nil
}

func runSettingRegister(w io.Writer, alias, dir string) error {
	if err := storage.RegisterSettingAlias(alias, dir); err != nil {
		return err
	}
	cleanAlias := strings.TrimPrefix(strings.TrimSpace(alias), "@")
	absDir, _ := filepath.Abs(dir)
	if flagJSON {
		return writeJSON(w, map[string]string{
			"alias":     cleanAlias,
			jsonKeyPath: filepath.Clean(absDir),
		})
	}
	_, err := fmt.Fprintf(w, "Registered @%s -> %s\n", cleanAlias, filepath.Clean(absDir))
	return err
}

func runSettingUnregister(w io.Writer, alias string) error {
	if err := storage.UnregisterSettingAlias(alias); err != nil {
		return err
	}
	cleanAlias := strings.TrimPrefix(strings.TrimSpace(alias), "@")
	if flagJSON {
		return writeJSON(w, map[string]string{"unregistered": cleanAlias})
	}
	_, err := fmt.Fprintf(w, "Unregistered @%s\n", cleanAlias)
	return err
}

func runSettingAdd(w io.Writer, settingRef, target string) error {
	s, err := setting.Open(settingRef)
	if err != nil {
		return err
	}
	absTarget, err := filepath.Abs(target)
	if err != nil {
		return fmt.Errorf("setting add: resolve target %q: %w", target, err)
	}
	addedBooks, err := s.AddPath(absTarget)
	if err != nil {
		return err
	}
	report, err := s.Check(setting.CheckOptions{})
	if err != nil {
		return err
	}
	if flagJSON {
		return writeJSON(w, map[string]any{
			"settingId":  s.Manifest.ID,
			"addedBooks": addedBooks,
			"check":      report,
		})
	}
	_, _ = fmt.Fprintf(w, "Linked %d book(s) into setting %q (%s)\n",
		len(addedBooks), s.Manifest.Title, s.Manifest.ID)
	printCheckReportText(w, report)
	return nil
}

func runSettingRemove(w io.Writer, settingRef, target string) error {
	s, err := setting.Open(settingRef)
	if err != nil {
		return err
	}
	absTarget, err := filepath.Abs(target)
	if err != nil {
		return fmt.Errorf("setting remove: resolve target %q: %w", target, err)
	}
	var removedKind string
	switch {
	case isSeriesTarget(absTarget):
		if err := s.RemoveSeries(absTarget, settingRemoveCopyReferenced); err != nil {
			return err
		}
		removedKind = settingTargetSeries
	case fileExists(filepath.Join(absTarget, bookManifestFile)):
		if err := s.RemoveBook(absTarget, settingRemoveCopyReferenced); err != nil {
			return err
		}
		removedKind = settingTargetBook
	default:
		return fmt.Errorf("setting remove: %q contains neither %s nor %s",
			absTarget, seriesManifestFile, bookManifestFile)
	}
	if flagJSON {
		return writeJSON(w, map[string]any{
			"settingId":      s.Manifest.ID,
			"removedKind":    removedKind,
			"target":         absTarget,
			"copyReferenced": settingRemoveCopyReferenced,
		})
	}
	_, err = fmt.Fprintf(w, "Removed %s %s from setting %q\n", removedKind, absTarget, s.Manifest.Title)
	return err
}

func runSettingPromote(w io.Writer, settingRef string) error {
	s, err := setting.Open(settingRef)
	if err != nil {
		return err
	}
	candidates, err := selectPromoteCandidates(s)
	if err != nil {
		return err
	}
	res, err := s.Promote(setting.PromoteOptions{
		Candidates:   candidates,
		KeepOverlays: settingPromoteKeepOverlays,
		DryRun:       settingPromoteDryRun,
		ForceMerge:   settingPromoteForceMerge,
	})
	if err != nil {
		return err
	}
	if flagJSON {
		return writeJSON(w, res)
	}
	prefix := "Promoted"
	if res.DryRun {
		prefix = "Dry-run: would promote"
	}
	_, _ = fmt.Fprintf(w, "%s %d note(s) into setting %q (%s)\n",
		prefix, res.PromotedCount, s.Manifest.Title, s.Manifest.ID)
	if len(res.MergedIDs) > 0 {
		_, _ = fmt.Fprintf(w, "Merged IDs: %d\n", len(res.MergedIDs))
	}
	if len(res.RemovedLocal) > 0 {
		_, _ = fmt.Fprintf(w, "Removed local overlays: %d\n", len(res.RemovedLocal))
	}
	return nil
}

func selectPromoteCandidates(s *setting.Setting) ([]setting.PromoteCandidate, error) {
	if strings.TrimSpace(settingPromotePlan) != "" {
		return setting.LoadPromotePlan(settingPromotePlan)
	}
	report, err := s.AnalyzeCandidates()
	if err != nil {
		return nil, err
	}
	if len(settingPromoteNotes) > 0 {
		all := make([]setting.PromoteCandidate, 0,
			len(report.SharedCandidates)+len(report.WorldCandidates)+len(report.BookLocal))
		all = append(all, report.SharedCandidates...)
		all = append(all, report.WorldCandidates...)
		all = append(all, report.BookLocal...)
		return filterCandidatesByNoteSpecs(all, settingPromoteNotes)
	}
	if settingPromoteSharedOnly {
		return report.SharedCandidates, nil
	}
	combined := make([]setting.PromoteCandidate, 0, len(report.SharedCandidates)+len(report.WorldCandidates))
	combined = append(combined, report.SharedCandidates...)
	combined = append(combined, report.WorldCandidates...)
	return combined, nil
}

func filterCandidatesByNoteSpecs(
	all []setting.PromoteCandidate,
	specs []string,
) ([]setting.PromoteCandidate, error) {
	var selected []setting.PromoteCandidate
	seen := make(map[string]bool)
	for _, spec := range specs {
		parts := strings.SplitN(strings.TrimSpace(spec), ":", minNoteSpecParts)
		if len(parts) != minNoteSpecParts || parts[0] == "" || parts[1] == "" {
			return nil, fmt.Errorf("setting promote: invalid --note %q (expected <book>:<id>)", spec)
		}
		bookFilter, noteFilter := parts[0], parts[1]
		matched := false
		for _, cand := range all {
			if candidateMatchesNoteSpec(cand, bookFilter, noteFilter) {
				matched = true
				if !seen[cand.CanonicalID] {
					seen[cand.CanonicalID] = true
					selected = append(selected, cand)
				}
			}
		}
		if !matched {
			return nil, fmt.Errorf("setting promote: note %q not found in setting member books", spec)
		}
	}
	return selected, nil
}

func candidateMatchesNoteSpec(cand setting.PromoteCandidate, bookFilter, noteFilter string) bool {
	for _, src := range cand.Sources {
		bookMatch := strings.EqualFold(src.BookID, bookFilter) ||
			strings.EqualFold(src.BookTitle, bookFilter) ||
			strings.EqualFold(filepath.Base(src.BookRoot), bookFilter)
		noteMatch := strings.EqualFold(src.NoteID, noteFilter) ||
			strings.EqualFold(cand.CanonicalID, noteFilter)
		if bookMatch && noteMatch {
			return true
		}
	}
	return false
}

func runSettingCheck(w io.Writer, target string) error {
	report, err := executeSettingCheck(target, settingCheckScanProse)
	if err != nil {
		return err
	}

	fmtName := strings.ToLower(strings.TrimSpace(settingCheckFormat))
	if flagJSON {
		fmtName = formatJSON
	}
	switch fmtName {
	case "", formatText:
		printCheckReportText(w, report)
	case formatJSON:
		if err := writeJSON(w, report); err != nil {
			return err
		}
	default:
		return fmt.Errorf("setting check: unsupported format %q (expected text or json)", settingCheckFormat)
	}

	if report.Summary.Errors > 0 {
		return fmt.Errorf("setting check found %d error(s)", report.Summary.Errors)
	}
	return nil
}

func executeSettingCheck(target string, scanProse bool) (*setting.CheckReport, error) {
	opts := setting.CheckOptions{ScanProse: scanProse}
	if isSettingTarget(target) {
		s, err := setting.Open(target)
		if err != nil {
			return nil, err
		}
		return s.Check(opts)
	}
	proj, err := storage.OpenProject(storage.ResolveProjectRoot(target))
	if err != nil {
		return nil, err
	}
	return setting.CheckBook(proj, opts)
}

func printCheckReportText(w io.Writer, report *setting.CheckReport) {
	_, _ = fmt.Fprintf(w, "# Setting Check: %s\n", report.Target)
	_, _ = fmt.Fprintf(w, "Summary: %d error(s), %d warning(s), %d info(s) (%d total)\n",
		report.Summary.Errors, report.Summary.Warnings, report.Summary.Infos, report.Summary.Total)
	for _, f := range report.Findings {
		loc := ""
		if f.Location != "" {
			loc = " @ " + f.Location
		}
		_, _ = fmt.Fprintf(w, "  [%s] %s%s: %s\n", strings.ToUpper(f.Severity), f.Code, loc, f.Message)
		if f.SuggestedAction != "" {
			_, _ = fmt.Fprintf(w, "    suggestion: %s\n", f.SuggestedAction)
		}
	}
}

func runSettingAuditDossier(w io.Writer, target string) error {
	proj, err := storage.OpenProject(storage.ResolveProjectRoot(target))
	if err != nil {
		return err
	}
	dossier, err := setting.BuildAuditDossier(proj, setting.DossierOptions{
		SettingFilter: settingDossierSetting,
		MaxExcerpts:   settingDossierMaxExcerpts,
	})
	if err != nil {
		return err
	}

	fmtName := strings.ToLower(strings.TrimSpace(settingDossierFormat))
	if flagJSON {
		fmtName = formatJSON
	}
	switch fmtName {
	case "", formatMarkdown, formatMarkdownLong:
		_, err = fmt.Fprint(w, dossier.Markdown)
		return err
	case formatJSON:
		return writeJSON(w, dossier)
	default:
		return fmt.Errorf("setting audit-dossier: unsupported format %q (expected md or json)", settingDossierFormat)
	}
}

func runSettingFix(w io.Writer, target string) error {
	if settingFixSuggestComments {
		return runSettingFixComments(w, target)
	}

	plan, err := loadOrBuildFixPlan(target)
	if err != nil {
		return err
	}
	if strings.TrimSpace(settingFixOutPlan) != "" {
		if err := setting.SaveFixPlan(settingFixOutPlan, plan); err != nil {
			return err
		}
	}

	if settingFixApply && !settingFixDryRun {
		res, err := setting.ApplyFixes(plan, setting.ApplyOptions{
			Author: settingFixAuthor,
			IsAI:   false,
		})
		if err != nil {
			return err
		}
		if flagJSON {
			return writeJSON(w, res)
		}
		_, err = fmt.Fprintf(w, "Applied %d rename(s), %d canon sync(s) (%d total replacements)\n",
			res.AppliedRenames, res.AppliedCanonSyncs, res.TotalReplacements)
		return err
	}

	if flagJSON {
		return writeJSON(w, plan)
	}
	printFixPlanText(w, plan)
	if strings.TrimSpace(settingFixOutPlan) != "" {
		_, _ = fmt.Fprintf(w, "Wrote fix plan to %s\n", settingFixOutPlan)
	}
	return nil
}

func loadOrBuildFixPlan(target string) (*setting.FixPlan, error) {
	if strings.TrimSpace(settingFixPlan) != "" {
		return setting.LoadFixPlan(settingFixPlan)
	}
	report, err := executeSettingCheck(target, false)
	if err != nil {
		return nil, err
	}
	return setting.PlanFixes(report, setting.PlanOptions{
		UseSuggestions: settingFixUseSuggestions,
	}), nil
}

func runSettingFixComments(w io.Writer, target string) error {
	var (
		totalWritten int
		err          error
	)
	if isSettingTarget(target) {
		totalWritten, err = writeSettingFixComments(target)
	} else {
		totalWritten, err = writeBookFixComments(target)
	}
	if err != nil {
		return err
	}

	if flagJSON {
		return writeJSON(w, map[string]int{"commentsWritten": totalWritten})
	}
	_, err = fmt.Fprintf(w, "Filed %d setting_drift comment(s)\n", totalWritten)
	return err
}

func writeSettingFixComments(target string) (int, error) {
	s, err := setting.Open(target)
	if err != nil {
		return 0, err
	}
	report, err := s.Check(setting.CheckOptions{})
	if err != nil {
		return 0, err
	}
	books, err := s.OpenMemberBooks()
	if err != nil {
		return 0, err
	}
	totalWritten := 0
	for _, book := range books {
		bookReport := filterCheckReportForBook(report, book)
		n, writeErr := setting.WriteFixComments(book, bookReport, settingFixAuthor)
		if writeErr != nil {
			return totalWritten, writeErr
		}
		totalWritten += n
	}
	return totalWritten, nil
}

func writeBookFixComments(target string) (int, error) {
	proj, err := storage.OpenProject(storage.ResolveProjectRoot(target))
	if err != nil {
		return 0, err
	}
	report, err := setting.CheckBook(proj, setting.CheckOptions{})
	if err != nil {
		return 0, err
	}
	return setting.WriteFixComments(proj, report, settingFixAuthor)
}

func filterCheckReportForBook(report *setting.CheckReport, book *storage.Project) *setting.CheckReport {
	bookID := book.Manifest.ID
	if bookID == "" {
		bookID = filepath.Base(book.Root)
	}
	filtered := &setting.CheckReport{
		Target:   bookID,
		Settings: report.Settings,
		Books:    []string{bookID},
	}
	for _, f := range report.Findings {
		if f.BookID == "" || f.BookID == bookID {
			filtered.Findings = append(filtered.Findings, f)
		}
	}
	return filtered
}

func printFixPlanText(w io.Writer, plan *setting.FixPlan) {
	_, _ = fmt.Fprintf(w, "Fix Plan: %d rename(s), %d canon sync(s)\n",
		len(plan.Renames), len(plan.CanonSyncs))
	for _, r := range plan.Renames {
		to := r.To
		if to == "" {
			to = "<unset>"
		}
		_, _ = fmt.Fprintf(w, "  rename [%s]: %q -> %q (%s)\n", r.BookID, r.From, to, r.Reason)
	}
	for _, cs := range plan.CanonSyncs {
		_, _ = fmt.Fprintf(w, "  canon-sync [%s.%s] (%s): book=%q setting=%q\n",
			cs.EntityID, cs.Field, cs.Direction, cs.BookValue, cs.SettingValue)
	}
}

var settingDemoteCmd = &cobra.Command{
	Use:   "demote <setting-dir>",
	Short: "Move over-promoted notes from a shared setting back to a book/series Bible",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		return runSettingDemote(cmd.OutOrStdout(), args[0])
	},
}

var settingSnapshotCmd = &cobra.Command{
	Use:   "snapshot [setting-dir]",
	Short: "Create a coordinated snapshot across all member books in a shared setting",
	Args:  cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		return runSettingSnapshot(cmd.OutOrStdout(), resolveOptionalTarget(args))
	},
}

func runSettingDemote(w io.Writer, settingRef string) error {
	s, err := setting.Open(settingRef)
	if err != nil {
		return err
	}
	res, err := s.Demote(setting.DemoteOptions{
		NoteIDs:      settingDemoteIDs,
		TargetRoot:   settingDemoteTo,
		FromPlanPath: settingDemoteFromPlan,
		DryRun:       settingDemoteDryRun,
	})
	if err != nil {
		return err
	}
	if flagJSON {
		return writeJSON(w, res)
	}
	prefix := "Demoted"
	if res.DryRun {
		prefix = "Dry-run: would demote"
	}
	_, _ = fmt.Fprintf(w, "%s %d note(s) from setting %q\n", prefix, len(res.Demoted), s.Manifest.Title)
	for _, d := range res.Demoted {
		action := "move"
		if d.RemovedOnly {
			action = "remove-duplicate"
		}
		_, _ = fmt.Fprintf(w, "  [%s] %s/%s -> %s\n", action, d.Type, d.ID, d.ToPath)
	}
	if len(res.Skipped) > 0 {
		_, _ = fmt.Fprintf(w, "Skipped (not found in setting): %s\n", strings.Join(res.Skipped, ", "))
	}
	return nil
}

func runSettingSnapshot(w io.Writer, settingRef string) error {
	s, err := setting.Open(settingRef)
	if err != nil {
		return err
	}
	snaps, err := s.SnapshotAll(settingSnapshotKind)
	if err != nil {
		return err
	}
	if flagJSON {
		return writeJSON(w, snaps)
	}
	_, _ = fmt.Fprintf(w, "Created %d snapshot(s) across setting %q:\n", len(snaps), s.Manifest.Title)
	for _, bookID := range slices.Sorted(maps.Keys(snaps)) {
		_, _ = fmt.Fprintf(w, "  - %s: %s\n", bookID, snaps[bookID])
	}
	return nil
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func init() {
	settingInitCmd.Flags().StringVar(&settingInitTitle, "title", "", "Setting title")
	settingInitCmd.Flags().StringVar(&settingInitDescription, "description", "", "Setting description")
	settingInitCmd.Flags().StringArrayVar(&settingInitTags, "tag", nil, "Setting tag (repeatable)")
	settingInitCmd.Flags().StringVar(&settingInitAlias, "alias", "", "Register a global @alias for this setting")

	settingBuildCmd.Flags().
		StringArrayVar(&settingBuildFrom, "from", nil, "Book or series directory to include (repeatable)")
	settingBuildCmd.Flags().StringVar(&settingBuildTitle, "title", "", "Setting title when initializing")
	settingBuildCmd.Flags().StringVar(&settingBuildDescription, "description", "", "Setting description")
	settingBuildCmd.Flags().StringVar(&settingBuildOutPlan, "out-plan", "", "Write YAML promote plan to path")

	settingRemoveCmd.Flags().
		BoolVar(&settingRemoveCopyReferenced, "copy-referenced", false,
			"Copy referenced setting notes into the book before detaching")

	settingPromoteCmd.Flags().StringVar(&settingPromotePlan, "plan", "", "YAML promote plan file path")
	settingPromoteCmd.Flags().
		StringArrayVar(&settingPromoteNotes, "note", nil, "Specific note to promote as <book>:<id> (repeatable)")
	settingPromoteCmd.Flags().
		BoolVar(&settingPromoteSharedOnly, "shared-only", false, "Promote only entities shared across 2+ books")
	settingPromoteCmd.Flags().
		BoolVar(&settingPromoteKeepOverlays, "keep-overlays", false, "Keep book-local note files after promoting")
	settingPromoteCmd.Flags().
		BoolVar(&settingPromoteDryRun, "dry-run", false, "Preview promotion without modifying disk")
	settingPromoteCmd.Flags().
		BoolVar(&settingPromoteForceMerge, "force-merge", false, "Allow merging source notes with divergent titles")

	settingDemoteCmd.Flags().StringArrayVar(&settingDemoteIDs, "id", nil, "Note ID to demote (repeatable)")
	settingDemoteCmd.Flags().StringVar(&settingDemoteTo, "to", "", "Target book or series directory")
	settingDemoteCmd.Flags().
		StringVar(&settingDemoteFromPlan, "from-plan", "", "Restore notes to original paths from a promote-plan.yaml")
	settingDemoteCmd.Flags().BoolVar(&settingDemoteDryRun, "dry-run", false, "Preview demotion without modifying disk")

	settingSnapshotCmd.Flags().StringVar(&settingSnapshotKind, "kind", "m", "Snapshot kind tag (default \"m\")")

	settingCheckCmd.Flags().BoolVar(&settingCheckScanProse, "scan-prose", false, "Scan prose for proper nouns")
	settingCheckCmd.Flags().StringVar(&settingCheckFormat, "format", formatText, "Output format: text | json")

	settingAuditDossierCmd.Flags().StringVar(&settingDossierSetting, "setting", "", "Filter to a specific setting ID")
	settingAuditDossierCmd.Flags().
		IntVar(&settingDossierMaxExcerpts, "max-excerpts", defaultDossierLimit, "Maximum excerpts per entity")
	settingAuditDossierCmd.Flags().
		StringVar(&settingDossierFormat, "format", formatMarkdown, "Output format: md | json")

	settingFixCmd.Flags().BoolVar(&settingFixDryRun, "dry-run", false, "Preview planned fixes without applying")
	settingFixCmd.Flags().
		BoolVar(&settingFixUseSuggestions, "use-suggestions", false, "Pre-fill renames from denylist suggestions")
	settingFixCmd.Flags().StringVar(&settingFixOutPlan, "out-plan", "", "Write YAML fix plan to path")
	settingFixCmd.Flags().
		BoolVar(&settingFixSuggestComments, "suggest-comments", false, "File setting_drift editorial comments")
	settingFixCmd.Flags().BoolVar(&settingFixApply, "apply", false, "Apply the fix plan to disk")
	settingFixCmd.Flags().StringVar(&settingFixPlan, "plan", "", "Load a YAML fix plan from path")
	settingFixCmd.Flags().StringVar(&settingFixAuthor, "author", "", "Attribution author name for applied fixes")

	settingCmd.AddCommand(
		settingInitCmd,
		settingBuildCmd,
		settingInfoCmd,
		settingListCmd,
		settingRegisterCmd,
		settingUnregisterCmd,
		settingAddCmd,
		settingRemoveCmd,
		settingPromoteCmd,
		settingDemoteCmd,
		settingSnapshotCmd,
		settingCheckCmd,
		settingAuditDossierCmd,
		settingFixCmd,
	)
	rootCmd.AddCommand(settingCmd)
}
