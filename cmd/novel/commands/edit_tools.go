package commands

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/spf13/cobra"

	"github.com/darkliquid/novel/pkg/edittools"
	"github.com/darkliquid/novel/pkg/lint/forensic"
	"github.com/darkliquid/novel/pkg/stats"
)

const (
	defaultEditContextRunes         = 50
	defaultEditMaxPreviews          = 40
	defaultEditMaxScanHits          = 100
	defaultEditTriageLimit          = 10
	defaultEditTriageHotspot        = 8
	defaultEditAuditCap             = 20
	defaultEditAuditMin             = 3
	defaultEditDewatermarkNGramLen  = 5
	defaultEditDewatermarkIntensity = 0.35
	defaultEditDewatermarkCoverage  = 0.85
)

var editToolsCmd = &cobra.Command{
	Use:   "edit-tools",
	Short: "Deterministic batch editing, directory sync, scanning, sheet patching, and compact triage",
}

type triageCLIFlags struct {
	view              string
	lang              string
	rulesPath         string
	ruleFilter        []string
	allMetrics        bool
	section           string
	limit             int
	maxHotspots       int
	auditMinMentions  int
	auditKinds        []string
	auditExcludeKinds []string
	auditLimit        int
	granularity       string
	framework         string
	failOn            string
}

var editTriageFlags triageCLIFlags

var editTriageCmd = &cobra.Command{
	Use:   "triage",
	Short: "Compact token-efficient summary for forensic lint, grouped audit, and chapter/scene stats",
	RunE: func(cmd *cobra.Command, _ []string) error {
		return runEditTriage(cmd.OutOrStdout(), editTriageFlags)
	},
}

func runEditTriage(out io.Writer, f triageCLIFlags) error {
	view, err := edittools.ParseTriageView(f.view)
	if err != nil {
		return err
	}
	failOn, err := forensic.ParseFailOnMode(f.failOn)
	if err != nil {
		return err
	}
	proj, err := openProj()
	if err != nil {
		return err
	}
	rep, err := edittools.Triage(proj, edittools.TriageOptions{
		View:              view,
		Lang:              f.lang,
		RulesPath:         f.rulesPath,
		RuleFilter:        f.ruleFilter,
		AllMetrics:        f.allMetrics,
		Section:           f.section,
		ExampleLimit:      f.limit,
		MaxHotspots:       f.maxHotspots,
		AuditMinMentions:  f.auditMinMentions,
		AuditKinds:        f.auditKinds,
		AuditExcludeKinds: f.auditExcludeKinds,
		AuditLimit:        f.auditLimit,
		StatsGranularity:  stats.Granularity(f.granularity),
		StatsFramework:    f.framework,
	})
	if err != nil {
		return err
	}
	if err := writeCLIOutput(out, rep, edittools.FormatTriageText(rep)); err != nil {
		return err
	}
	if rep.Forensic != nil && forensic.ShouldFailExit(rep.Forensic.Verdict, failOn) {
		return fmt.Errorf("forensic gate %s (fail-on=%s)", rep.Forensic.Verdict, failOn)
	}
	return nil
}

type scanCLIFlags struct {
	scopes           []string
	chapters         []string
	terms            []string
	patterns         []string
	posTag           string
	posPresets       []string
	ignoreCase       bool
	checkPunctuation bool
	wordCounts       bool
	targetWords      int
	openings         bool
	contextRunes     int
	maxMatches       int
	failOnMatch      bool
}

var editScanFlags scanCLIFlags

var editScanCmd = &cobra.Command{
	Use:   "scan",
	Short: "Scan chapters, notes, sheets, or manifest for banned terms, regexes, punctuation defects, word counts, and openings",
	RunE: func(cmd *cobra.Command, _ []string) error {
		return runEditScan(cmd.OutOrStdout(), editScanFlags)
	},
}

func runEditScan(out io.Writer, f scanCLIFlags) error {
	if len(f.terms) == 0 && len(f.patterns) == 0 && len(f.posPresets) == 0 &&
		!f.checkPunctuation && !f.wordCounts && !f.openings {
		return errors.New(
			"specify at least one of --term, --pattern, --pos-preset, --check-punctuation, --word-counts, or --openings",
		)
	}
	scopes, err := edittools.ParseScopes(f.scopes, []edittools.Scope{edittools.ScopeChapters})
	if err != nil {
		return err
	}
	proj, err := openProj()
	if err != nil {
		return err
	}
	rep, err := edittools.Scan(proj, edittools.ScanOptions{
		Scopes:            scopes,
		Chapters:          f.chapters,
		Terms:             f.terms,
		Patterns:          f.patterns,
		POSTag:            f.posTag,
		POSPresets:        f.posPresets,
		IgnoreCase:        f.ignoreCase,
		CheckPunctuation:  f.checkPunctuation,
		IncludeWordCounts: f.wordCounts,
		TargetWords:       f.targetWords,
		IncludeOpenings:   f.openings,
		ContextRunes:      f.contextRunes,
		MaxMatches:        f.maxMatches,
	})
	if err != nil {
		return err
	}
	if err := writeCLIOutput(out, rep, edittools.FormatScanText(rep)); err != nil {
		return err
	}
	if f.failOnMatch && (rep.TotalMatches > 0 || rep.PunctuationCount > 0) {
		return fmt.Errorf(
			"scan found %d match(es) and %d punctuation issue(s)",
			rep.TotalMatches, rep.PunctuationCount,
		)
	}
	return nil
}

type renameCLIFlags struct {
	pairs              []string
	from               string
	to                 string
	mapFile            string
	scopes             []string
	chapters           []string
	noWordBoundary     bool
	ignoreCase         bool
	preserveCase       bool
	dryRun             bool
	contextRunes       int
	maxPreviews        int
	author             string
	isAI               bool
	noSnapshot         bool
	includeSharedNotes bool
}

var editRenameFlags renameCLIFlags

var editRenameCmd = &cobra.Command{
	Use:   "rename",
	Short: "Rename characters, locations, or terms longest-first across chapters (HTML-safe), notes, sheets, and manifest",
	RunE: func(cmd *cobra.Command, _ []string) error {
		return runEditRename(cmd.OutOrStdout(), editRenameFlags)
	},
}

func runEditRename(out io.Writer, f renameCLIFlags) error {
	var pairs []edittools.RenamePair
	if strings.TrimSpace(f.mapFile) != "" {
		loaded, err := edittools.LoadRenamePairs(f.mapFile)
		if err != nil {
			return err
		}
		pairs = append(pairs, loaded...)
	}
	if len(f.pairs) > 0 {
		parsed, err := edittools.ParseKeyValPairs(f.pairs)
		if err != nil {
			return err
		}
		pairs = append(pairs, parsed...)
	}
	if f.from != "" {
		pairs = append(pairs, edittools.RenamePair{From: f.from, To: f.to})
	}
	if len(pairs) == 0 {
		return errors.New("provide rename mappings via --pair old=new, --from/--to, or --map <file>")
	}
	scopes, err := edittools.ParseScopes(f.scopes, []edittools.Scope{
		edittools.ScopeChapters, edittools.ScopeNotes, edittools.ScopeSheets, edittools.ScopeManifest,
	})
	if err != nil {
		return err
	}
	proj, err := openProj()
	if err != nil {
		return err
	}
	rep, err := edittools.Rename(proj, edittools.RenameOptions{
		Pairs:              pairs,
		Scopes:             scopes,
		Chapters:           f.chapters,
		WordBoundary:       !f.noWordBoundary,
		IgnoreCase:         f.ignoreCase,
		PreserveCase:       f.preserveCase,
		DryRun:             f.dryRun,
		ContextRunes:       f.contextRunes,
		MaxPreviews:        f.maxPreviews,
		Author:             f.author,
		IsAI:               f.isAI,
		NoSnapshot:         f.noSnapshot,
		IncludeSharedNotes: f.includeSharedNotes,
	})
	if err != nil {
		return err
	}
	return writeCLIOutput(out, rep, edittools.FormatRenameText(rep))
}

type replaceCLIFlags struct {
	specFile      string
	rules         []string
	from          string
	to            string
	wordBoundary  bool
	regex         bool
	ignoreCase    bool
	preserveCase  bool
	expectMatches int
	maxMatches    int
	maxPerScene   int
	chapters      []string
	scenes        []string
	dryRun        bool
	contextRunes  int
	maxPreviews   int
	author        string
	isAI          bool
	noSnapshot    bool
}

var editReplaceFlags replaceCLIFlags

var editReplaceCmd = &cobra.Command{
	Use:   "replace",
	Short: "Apply exact literal (or opt-in regex) batch replacements from --spec or --rule with snapshot and match guards",
	RunE: func(cmd *cobra.Command, _ []string) error {
		return runEditReplace(cmd.OutOrStdout(), editReplaceFlags)
	},
}

func runEditReplace(out io.Writer, f replaceCLIFlags) error {
	var rules []edittools.ReplaceRule
	if strings.TrimSpace(f.specFile) != "" {
		loaded, err := edittools.LoadReplaceSpec(f.specFile)
		if err != nil {
			return err
		}
		rules = append(rules, loaded...)
	}
	if len(f.rules) > 0 {
		parsed, err := edittools.ParseKeyValPairs(f.rules)
		if err != nil {
			return err
		}
		for _, p := range parsed {
			rules = append(rules, edittools.ReplaceRule{
				From:          p.From,
				To:            p.To,
				WordBoundary:  f.wordBoundary,
				Regex:         f.regex,
				IgnoreCase:    f.ignoreCase,
				PreserveCase:  f.preserveCase,
				ExpectMatches: f.expectMatches,
				MaxMatches:    f.maxMatches,
				MaxPerScene:   f.maxPerScene,
			})
		}
	}
	if f.from != "" {
		rules = append(rules, edittools.ReplaceRule{
			From:          f.from,
			To:            f.to,
			WordBoundary:  f.wordBoundary,
			Regex:         f.regex,
			IgnoreCase:    f.ignoreCase,
			PreserveCase:  f.preserveCase,
			ExpectMatches: f.expectMatches,
			MaxMatches:    f.maxMatches,
			MaxPerScene:   f.maxPerScene,
		})
	}
	if len(rules) == 0 {
		return errors.New("provide replacement rules via --spec <file>, --rule old=new, or --from/--to")
	}
	proj, err := openProj()
	if err != nil {
		return err
	}
	rep, err := edittools.Replace(proj, edittools.ReplaceOptions{
		Rules:        rules,
		Chapters:     f.chapters,
		Scenes:       f.scenes,
		DryRun:       f.dryRun,
		ContextRunes: f.contextRunes,
		MaxPreviews:  f.maxPreviews,
		Author:       f.author,
		IsAI:         f.isAI,
		NoSnapshot:   f.noSnapshot,
	})
	if err != nil {
		return err
	}
	return writeCLIOutput(out, rep, edittools.FormatReplaceText(rep))
}

type exportDirCLIFlags struct {
	chapters  []string
	byScene   bool
	pattern   string
	overwrite bool
	dryRun    bool
}

var editExportDirFlags exportDirCLIFlags

var editExportDirCmd = &cobra.Command{
	Use:   "export-dir <out-dir>",
	Short: "Export each chapter (or scene) as an individual Markdown file for batch editing/review",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		return runEditExportDir(cmd.OutOrStdout(), args[0], editExportDirFlags)
	},
}

func runEditExportDir(out io.Writer, outDir string, f exportDirCLIFlags) error {
	proj, err := openProj()
	if err != nil {
		return err
	}
	rep, err := edittools.ExportDir(proj, edittools.ExportDirOptions{
		OutDir:    outDir,
		Chapters:  f.chapters,
		ByScene:   f.byScene,
		Pattern:   f.pattern,
		Overwrite: f.overwrite,
		DryRun:    f.dryRun,
	})
	if err != nil {
		return err
	}
	return writeCLIOutput(out, rep, edittools.FormatExportDirText(rep))
}

type syncDirCLIFlags struct {
	glob        string
	chapters    []string
	onlyChanged bool
	dryRun      bool
	author      string
	isAI        bool
	noSnapshot  bool
}

var editSyncDirFlags syncDirCLIFlags

var editSyncDirCmd = &cobra.Command{
	Use:   "sync-dir <src-dir>",
	Short: "Sync a directory of edited Markdown chapter/scene files back into the project in one snapshot-backed batch",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		return runEditSyncDir(cmd.OutOrStdout(), args[0], editSyncDirFlags)
	},
}

func runEditSyncDir(out io.Writer, srcDir string, f syncDirCLIFlags) error {
	proj, err := openProj()
	if err != nil {
		return err
	}
	rep, err := edittools.SyncDir(proj, edittools.SyncDirOptions{
		SrcDir:      srcDir,
		Glob:        f.glob,
		Chapters:    f.chapters,
		OnlyChanged: f.onlyChanged,
		DryRun:      f.dryRun,
		Author:      f.author,
		IsAI:        f.isAI,
		NoSnapshot:  f.noSnapshot,
	})
	if err != nil {
		return err
	}
	return writeCLIOutput(out, rep, edittools.FormatSyncDirText(rep))
}

type patchSheetsCLIFlags struct {
	specFile       string
	scene          string
	title          string
	synopsis       string
	synopsisAppend string
	status         string
	pov            string
	locationID     string
	goal           string
	conflict       string
	turn           string
	change         string
	polarity       string
	elapsedTime    string
	causalLink     string
	castIDs        []string
	addCast        []string
	removeCast     []string
	dryRun         bool
}

var editPatchSheetsFlags patchSheetsCLIFlags

var editPatchSheetsCmd = &cobra.Command{
	Use:   "patch-sheets",
	Short: "Batch-update scenes/<chapter>.json dramaturgy sheets from --spec or CLI flags",
	RunE: func(cmd *cobra.Command, _ []string) error {
		return runEditPatchSheets(cmd, cmd.OutOrStdout(), editPatchSheetsFlags)
	},
}

func runEditPatchSheets(cmd *cobra.Command, out io.Writer, f patchSheetsCLIFlags) error {
	var patches []edittools.SceneSheetPatch
	if strings.TrimSpace(f.specFile) != "" {
		loaded, err := edittools.LoadPatchSheetsSpec(f.specFile)
		if err != nil {
			return err
		}
		patches = append(patches, loaded...)
	}
	if strings.TrimSpace(f.scene) != "" {
		patches = append(patches, buildCLISheetPatch(cmd, f))
	}
	if len(patches) == 0 {
		return errors.New("provide scene sheet updates via --spec <file> or --scene with field flags")
	}
	proj, err := openProj()
	if err != nil {
		return err
	}
	rep, err := edittools.PatchSheets(proj, edittools.PatchSheetsOptions{
		Patches: patches,
		DryRun:  f.dryRun,
	})
	if err != nil {
		return err
	}
	return writeCLIOutput(out, rep, edittools.FormatPatchSheetsText(rep))
}

func buildCLISheetPatch(cmd *cobra.Command, f patchSheetsCLIFlags) edittools.SceneSheetPatch {
	p := edittools.SceneSheetPatch{
		Scene:          f.scene,
		SynopsisAppend: f.synopsisAppend,
		AddCast:        f.addCast,
		RemoveCast:     f.removeCast,
	}
	optStr := func(flagName, val string) *string {
		if cmd != nil && cmd.Flags().Changed(flagName) {
			v := val
			return &v
		}
		if cmd == nil && val != "" {
			v := val
			return &v
		}
		return nil
	}
	p.Title = optStr("title", f.title)
	p.Synopsis = optStr("synopsis", f.synopsis)
	p.Status = optStr("status", f.status)
	p.POV = optStr("pov", f.pov)
	p.LocationID = optStr("location", f.locationID)
	p.Goal = optStr("goal", f.goal)
	p.Conflict = optStr("conflict", f.conflict)
	p.Turn = optStr("turn", f.turn)
	p.Change = optStr("change", f.change)
	p.Polarity = optStr("polarity", f.polarity)
	p.ElapsedTime = optStr("elapsed-time", f.elapsedTime)
	p.CausalLink = optStr("causal-link", f.causalLink)
	if (cmd != nil && cmd.Flags().Changed("cast")) || (cmd == nil && len(f.castIDs) > 0) {
		p.CastIDs = f.castIDs
		p.ReplaceCast = true
	}
	return p
}

func writeCLIOutput(out io.Writer, jsonVal any, text string) error {
	if flagJSON {
		enc := json.NewEncoder(out)
		enc.SetIndent("", "  ")
		return enc.Encode(jsonVal)
	}
	_, err := fmt.Fprint(out, text)
	return err
}

func init() {
	registerTriageFlags()
	registerScanFlags()
	registerRenameFlags()
	registerReplaceFlags()
	registerDirSyncFlags()
	registerPatchSheetsFlags()
	registerDewatermarkFlags()

	editToolsCmd.AddCommand(
		editTriageCmd,
		editScanCmd,
		editRenameCmd,
		editReplaceCmd,
		editExportDirCmd,
		editSyncDirCmd,
		editPatchSheetsCmd,
		editDewatermarkCmd,
	)
	rootCmd.AddCommand(editToolsCmd)
}

func registerTriageFlags() {
	f := editTriageCmd.Flags()
	f.StringVar(&editTriageFlags.view, "view", "forensic", "Triage view: forensic | audit | stats | all")
	f.StringVar(&editTriageFlags.lang, "lang", "", "Forensic rule-pack language override")
	f.StringVar(&editTriageFlags.rulesPath, "rules", "", "Optional custom forensic YAML rule pack")
	f.StringSliceVar(&editTriageFlags.ruleFilter, "rule", nil, "Filter forensic output to specific rule ID(s)")
	f.BoolVar(&editTriageFlags.allMetrics, "all-metrics", false, "Include passing forensic metrics in table")
	f.StringVar(
		&editTriageFlags.section,
		"section",
		"",
		"Include one forensic dossier: openings | weather | ngrams | motifs | head-hops | timeline",
	)
	f.IntVar(&editTriageFlags.limit, "limit", defaultEditTriageLimit, "Max examples per metric (-1 for all)")
	f.IntVar(&editTriageFlags.maxHotspots, "max-hotspots", defaultEditTriageHotspot, "Max scene hotspots")
	f.IntVar(
		&editTriageFlags.auditMinMentions,
		"audit-min-mentions",
		defaultEditAuditMin,
		"Min mentions for uncarded nouns",
	)
	f.StringSliceVar(&editTriageFlags.auditKinds, "audit-kind", nil, "Only show specified audit issue kinds")
	f.StringSliceVar(
		&editTriageFlags.auditExcludeKinds,
		"audit-exclude-kind",
		nil,
		"Exclude specified audit issue kinds",
	)
	f.IntVar(&editTriageFlags.auditLimit, "audit-limit", defaultEditAuditCap, "Max samples per audit kind (-1 for all)")
	f.StringVar(&editTriageFlags.granularity, "granularity", "chapter", "Stats granularity: chapter | scene")
	f.StringVar(&editTriageFlags.framework, "framework", "", "Outline framework for stats")
	f.StringVar(&editTriageFlags.failOn, "fail-on", "none", "Exit non-zero on forensic verdict: none | fail | warn")
}

func registerScanFlags() {
	f := editScanCmd.Flags()
	f.StringSliceVar(&editScanFlags.scopes, "scope", nil, "Scopes: chapters | notes | sheets | manifest | all")
	f.StringSliceVar(&editScanFlags.chapters, "chapters", nil, "Filter chapters (e.g. 1-5,8 or chapter ID)")
	f.StringSliceVar(&editScanFlags.terms, "term", nil, "Word-boundary literal term to scan for (repeatable)")
	f.StringSliceVar(&editScanFlags.patterns, "pattern", nil, "Go RE2 regex pattern to scan for (repeatable)")
	f.StringVar(
		&editScanFlags.posTag,
		"pos",
		"",
		"Filter chapter term/pattern matches by Penn Treebank POS prefix (e.g. VB, NN, JJ, RB)",
	)
	f.StringSliceVar(
		&editScanFlags.posPresets,
		"pos-preset",
		nil,
		"Scan chapter prose for POS craft patterns: passive, progressive, vbg-opener, adverb-tag",
	)
	f.BoolVar(&editScanFlags.ignoreCase, "ignore-case", false, "Case-insensitive term/pattern matching")
	f.BoolVar(
		&editScanFlags.checkPunctuation,
		"check-punctuation",
		false,
		"Flag spacing, stray Markdown, and quote issues",
	)
	f.BoolVar(&editScanFlags.wordCounts, "word-counts", false, "Print per-chapter word counts, goal delta, and CV%")
	f.IntVar(
		&editScanFlags.targetWords,
		"target-words",
		0,
		"Target total words for --word-counts (defaults to book.json wordGoal)",
	)
	f.BoolVar(&editScanFlags.openings, "openings", false, "Print each chapter's opening and closing sentence")
	f.IntVar(
		&editScanFlags.contextRunes,
		"context",
		defaultEditContextRunes,
		"Context characters around match excerpts",
	)
	f.IntVar(
		&editScanFlags.maxMatches,
		"max-matches",
		defaultEditMaxScanHits,
		"Max matches to print (-1 for unlimited)",
	)
	f.BoolVar(
		&editScanFlags.failOnMatch,
		"fail-on-match",
		false,
		"Exit non-zero if any term, pattern, or punctuation match is found",
	)
}

func registerRenameFlags() {
	f := editRenameCmd.Flags()
	f.StringArrayVar(&editRenameFlags.pairs, "pair", nil, "Rename pair old=new (repeatable; applied longest-first)")
	f.StringVar(&editRenameFlags.from, "from", "", "Single source term to rename")
	f.StringVar(&editRenameFlags.to, "to", "", "Replacement for --from")
	f.StringVar(&editRenameFlags.mapFile, "map", "", "YAML or JSON rename mapping file")
	f.StringSliceVar(
		&editRenameFlags.scopes,
		"scope",
		nil,
		"Scopes: chapters | notes | sheets | manifest | all (default all)",
	)
	f.StringSliceVar(&editRenameFlags.chapters, "chapters", nil, "Filter chapters (e.g. 1-5,8)")
	f.BoolVar(&editRenameFlags.noWordBoundary, "no-word-boundary", false, "Allow substring matches inside larger words")
	f.BoolVar(&editRenameFlags.ignoreCase, "ignore-case", false, "Case-insensitive matching")
	f.BoolVar(
		&editRenameFlags.preserveCase,
		"preserve-case",
		false,
		"Preserve ALL-CAPS / lowercase / Capitalized casing",
	)
	f.BoolVar(&editRenameFlags.dryRun, "dry-run", false, "Preview rename counts and excerpts without writing files")
	f.IntVar(
		&editRenameFlags.contextRunes,
		"context",
		defaultEditContextRunes,
		"Context characters around preview excerpts",
	)
	f.IntVar(&editRenameFlags.maxPreviews, "max-previews", defaultEditMaxPreviews, "Max preview excerpts (-1 for all)")
	f.StringVar(&editRenameFlags.author, "author", "", "Author name for attribution tracking")
	f.BoolVar(&editRenameFlags.isAI, "ai", false, "Mark modified sentences as AI-contributed")
	f.BoolVar(&editRenameFlags.noSnapshot, "no-snapshot", false, "Skip creating a pre-edit-rename snapshot")
	f.BoolVar(
		&editRenameFlags.includeSharedNotes,
		"include-shared-notes",
		false,
		"Also apply renames to inherited series/setting Bible notes (default: book-local notes only)",
	)
}

func registerReplaceFlags() {
	f := editReplaceCmd.Flags()
	f.StringVar(&editReplaceFlags.specFile, "spec", "", "YAML or JSON replacement rules spec file")
	f.StringArrayVar(&editReplaceFlags.rules, "rule", nil, "Literal replacement old=new (repeatable)")
	f.StringVar(&editReplaceFlags.from, "from", "", "Single literal/regex search string")
	f.StringVar(&editReplaceFlags.to, "to", "", "Replacement for --from")
	f.BoolVar(&editReplaceFlags.wordBoundary, "word-boundary", false, "Require word boundaries on --rule / --from")
	f.BoolVar(
		&editReplaceFlags.regex,
		"regex",
		false,
		"Treat --rule / --from as Go RE2 regex (preview with --dry-run first)",
	)
	f.BoolVar(&editReplaceFlags.ignoreCase, "ignore-case", false, "Case-insensitive matching on --rule / --from")
	f.BoolVar(&editReplaceFlags.preserveCase, "preserve-case", false, "Preserve matched casing on --rule / --from")
	f.IntVar(
		&editReplaceFlags.expectMatches,
		"expect-matches",
		0,
		"Abort without writing unless rule matches exactly N times",
	)
	f.IntVar(&editReplaceFlags.maxMatches, "max-matches", 0, "Abort without writing if rule matches more than N times")
	f.IntVar(&editReplaceFlags.maxPerScene, "max-per-scene", 0, "Replace at most N matches per scene")
	f.StringSliceVar(&editReplaceFlags.chapters, "chapters", nil, "Filter chapters (e.g. 1-5,8)")
	f.StringSliceVar(&editReplaceFlags.scenes, "scenes", nil, "Filter scenes (e.g. 1-3,5 or 2.1)")
	f.BoolVar(&editReplaceFlags.dryRun, "dry-run", false, "Preview match counts and excerpts without writing files")
	f.IntVar(
		&editReplaceFlags.contextRunes,
		"context",
		defaultEditContextRunes,
		"Context characters around preview excerpts",
	)
	f.IntVar(&editReplaceFlags.maxPreviews, "max-previews", defaultEditMaxPreviews, "Max preview excerpts (-1 for all)")
	f.StringVar(&editReplaceFlags.author, "author", "", "Author name for attribution tracking")
	f.BoolVar(&editReplaceFlags.isAI, "ai", false, "Mark modified sentences as AI-contributed")
	f.BoolVar(&editReplaceFlags.noSnapshot, "no-snapshot", false, "Skip creating a pre-edit-replace snapshot")
}

func registerDirSyncFlags() {
	ef := editExportDirCmd.Flags()
	ef.StringSliceVar(&editExportDirFlags.chapters, "chapters", nil, "Filter chapters (e.g. 1-5,8)")
	ef.BoolVar(&editExportDirFlags.byScene, "by-scene", false, "Export one file per scene instead of per chapter")
	ef.StringVar(
		&editExportDirFlags.pattern,
		"pattern",
		"",
		"Filename printf pattern (default ch%02d.md or sc%03d.md; use %s for ID)",
	)
	ef.BoolVar(&editExportDirFlags.overwrite, "overwrite", false, "Overwrite existing files in destination directory")
	ef.BoolVar(&editExportDirFlags.dryRun, "dry-run", false, "Preview files to export without writing")

	sf := editSyncDirCmd.Flags()
	sf.StringVar(&editSyncDirFlags.glob, "glob", "*.md", "Filename glob inside source directory")
	sf.StringSliceVar(&editSyncDirFlags.chapters, "chapters", nil, "Filter chapters to sync (e.g. 1-5,8)")
	sf.BoolVar(
		&editSyncDirFlags.onlyChanged,
		"only-changed",
		true,
		"Skip files whose rendered content matches existing chapter",
	)
	sf.BoolVar(&editSyncDirFlags.dryRun, "dry-run", false, "Preview matched files and word deltas without writing")
	sf.StringVar(&editSyncDirFlags.author, "author", "", "Author name for attribution tracking")
	sf.BoolVar(&editSyncDirFlags.isAI, "ai", false, "Mark updated sentences as AI-contributed")
	sf.BoolVar(&editSyncDirFlags.noSnapshot, "no-snapshot", false, "Skip creating a pre-edit-sync snapshot")
}

func registerPatchSheetsFlags() {
	f := editPatchSheetsCmd.Flags()
	f.StringVar(&editPatchSheetsFlags.specFile, "spec", "", "YAML or JSON file of scene sheet patches")
	f.StringVar(&editPatchSheetsFlags.scene, "scene", "", "Scene selector or range (e.g. 1, 1-5, 3.1, ch-xxx#s1)")
	f.StringVar(&editPatchSheetsFlags.title, "title", "", "Set scene title")
	f.StringVar(&editPatchSheetsFlags.synopsis, "synopsis", "", "Set scene synopsis")
	f.StringVar(&editPatchSheetsFlags.synopsisAppend, "synopsis-append", "", "Append note to existing synopsis")
	f.StringVar(&editPatchSheetsFlags.status, "status", "", "Set status: to_write | draft | to_revise | revised | done")
	f.StringVar(&editPatchSheetsFlags.pov, "pov", "", "Set POV character")
	f.StringVar(&editPatchSheetsFlags.locationID, "location", "", "Set locationId")
	f.StringVar(&editPatchSheetsFlags.goal, "goal", "", "Set scene goal")
	f.StringVar(&editPatchSheetsFlags.conflict, "conflict", "", "Set scene conflict")
	f.StringVar(&editPatchSheetsFlags.turn, "turn", "", "Set scene turn")
	f.StringVar(&editPatchSheetsFlags.change, "change", "", "Set scene change")
	f.StringVar(&editPatchSheetsFlags.polarity, "polarity", "", "Set polarity: + | - | +/- | =")
	f.StringVar(&editPatchSheetsFlags.elapsedTime, "elapsed-time", "", "Set elapsedTime")
	f.StringVar(&editPatchSheetsFlags.causalLink, "causal-link", "", "Set causalLink")
	f.StringSliceVar(&editPatchSheetsFlags.castIDs, "cast", nil, "Replace castIds list")
	f.StringSliceVar(&editPatchSheetsFlags.addCast, "add-cast", nil, "Append entity IDs to castIds")
	f.StringSliceVar(&editPatchSheetsFlags.removeCast, "remove-cast", nil, "Remove entity IDs from castIds")
	f.BoolVar(&editPatchSheetsFlags.dryRun, "dry-run", false, "Preview sheet changes without writing")
}

type dewatermarkCLIFlags struct {
	chapters             []string
	scenes               []string
	ops                  []string
	seed                 uint64
	ngramLen             int
	intensity            float64
	targetCoverage       float64
	preserveDialogue     bool
	allowSentenceReorder bool
	dryRun               bool
	maxPreviews          int
	author               string
	isAI                 bool
	noSnapshot           bool
}

var editDewatermarkFlags dewatermarkCLIFlags

var editDewatermarkCmd = &cobra.Command{
	Use:   "dewatermark",
	Short: "Deterministic, non-AI n-gram disruption to break statistical text watermarks (e.g. SynthID)",
	RunE: func(cmd *cobra.Command, _ []string) error {
		return runEditDewatermark(cmd.OutOrStdout(), editDewatermarkFlags)
	},
}

func runEditDewatermark(out io.Writer, f dewatermarkCLIFlags) error {
	ops, err := edittools.ParseDewatermarkOps(f.ops)
	if err != nil {
		return err
	}
	proj, err := openProj()
	if err != nil {
		return err
	}
	rep, err := edittools.Dewatermark(proj, edittools.DewatermarkOptions{
		Chapters:             f.chapters,
		Scenes:               f.scenes,
		Ops:                  ops,
		Seed:                 f.seed,
		NGramLen:             f.ngramLen,
		Intensity:            f.intensity,
		TargetCoverage:       f.targetCoverage,
		PreserveDialogue:     f.preserveDialogue,
		AllowSentenceReorder: f.allowSentenceReorder,
		DryRun:               f.dryRun,
		MaxPreviews:          f.maxPreviews,
		Author:               f.author,
		IsAI:                 f.isAI,
		NoSnapshot:           f.noSnapshot,
	})
	if err != nil {
		return err
	}
	return writeCLIOutput(out, rep, edittools.FormatDewatermarkText(rep))
}

func registerDewatermarkFlags() {
	f := editDewatermarkCmd.Flags()
	f.StringSliceVar(&editDewatermarkFlags.chapters, "chapters", nil, "Filter chapters (e.g. 1-5,8)")
	f.StringSliceVar(&editDewatermarkFlags.scenes, "scenes", nil, "Filter scenes (e.g. 1-3,5 or 2.1)")
	f.StringSliceVar(
		&editDewatermarkFlags.ops,
		"ops",
		nil,
		"Transform passes: restructure,reorder,substitute,delete,insert (default: all)",
	)
	f.Uint64Var(&editDewatermarkFlags.seed, "seed", 1, "Deterministic PRNG seed")
	f.IntVar(
		&editDewatermarkFlags.ngramLen,
		"ngram-len",
		defaultEditDewatermarkNGramLen,
		"Target n-gram window length (SynthID default: 5)",
	)
	f.Float64Var(
		&editDewatermarkFlags.intensity,
		"intensity",
		defaultEditDewatermarkIntensity,
		"Base per-pass edit intensity (0.0-1.0)",
	)
	f.Float64Var(
		&editDewatermarkFlags.targetCoverage,
		"target-coverage",
		defaultEditDewatermarkCoverage,
		"Target fraction of n-gram windows disrupted (0.0-1.0)",
	)
	f.BoolVar(&editDewatermarkFlags.preserveDialogue, "preserve-dialogue", true, "Keep quoted dialogue untouched")
	f.BoolVar(
		&editDewatermarkFlags.allowSentenceReorder,
		"allow-sentence-reorder",
		false,
		"Allow shuffling interior sentences within paragraphs",
	)
	f.BoolVar(&editDewatermarkFlags.dryRun, "dry-run", false, "Preview changes and metrics without writing files")
	f.IntVar(
		&editDewatermarkFlags.maxPreviews,
		"max-previews",
		defaultEditMaxPreviews,
		"Max preview excerpts (-1 for all)",
	)
	f.StringVar(&editDewatermarkFlags.author, "author", "", "Author name for attribution tracking")
	f.BoolVar(&editDewatermarkFlags.isAI, "ai", false, "Mark modified sentences as AI-contributed")
	f.BoolVar(&editDewatermarkFlags.noSnapshot, "no-snapshot", false, "Skip creating a pre-edit-dewatermark snapshot")
}
