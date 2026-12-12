package commands

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"github.com/spf13/cobra"

	"github.com/darkliquid/novel/pkg/core"
	"github.com/darkliquid/novel/pkg/index"
	"github.com/darkliquid/novel/pkg/lint"
	"github.com/darkliquid/novel/pkg/lint/forensic"
	"github.com/darkliquid/novel/pkg/nlp"
	"github.com/darkliquid/novel/pkg/rag"
	"github.com/darkliquid/novel/pkg/stats"
	"github.com/darkliquid/novel/pkg/storage"
)

const (
	defaultSearchLimit      = 10
	defaultContextTailW     = 300
	defaultContextRAGTopK   = 5
	statsExportFilePerm     = 0o600
	defaultForensicHotspots = 15
	maxPOSCLIExamples       = 3
)

var (
	searchLimit int
	searchType  string
)

var searchCmd = &cobra.Command{
	Use:   "search <query>",
	Short: "Hybrid FTS5 + vector similarity + graph search across prose and Bible notes",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		proj, err := openProj()
		if err != nil {
			return err
		}
		ctx := cmd.Context()
		db, err := index.Open(ctx, proj.Root)
		if err != nil {
			return err
		}
		defer func() { _ = db.Close() }()
		emb, err := rag.NewEmbedder(proj.EffectiveEmbedConfig())
		if err != nil {
			return err
		}
		if _, err := rag.IndexProject(ctx, proj, db, emb); err != nil {
			return err
		}
		hits, err := rag.HybridSearch(ctx, proj, db, emb, args[0], rag.SearchOptions{
			Limit:      searchLimit,
			SourceType: searchType,
		})
		if err != nil {
			return err
		}
		if flagJSON {
			return printJSON(hits)
		}
		for i, h := range hits {
			fmt.Printf("%d. [%.4f %v] (%s:%s scene=%d) %s\n   %s\n",
				i+1, h.Score, h.MatchedBy, h.SourceType, h.SourceID, h.SceneNum, h.Title, h.Snippet)
		}
		return nil
	},
}

var (
	ctxScene     string
	ctxTailWords int
	ctxRAGTopK   int
)

var contextCmd = &cobra.Command{
	Use:   "context",
	Short: "Build a compact drafting context packet for a scene",
	RunE: func(cmd *cobra.Command, _ []string) error {
		proj, err := openProj()
		if err != nil {
			return err
		}
		ctx := cmd.Context()
		db, err := index.Open(ctx, proj.Root)
		if err != nil {
			return err
		}
		defer func() { _ = db.Close() }()
		emb, err := rag.NewEmbedder(proj.EffectiveEmbedConfig())
		if err != nil {
			return err
		}
		_, _ = rag.IndexProject(ctx, proj, db, emb)
		pkt, err := rag.BuildDraftingContext(ctx, proj, db, emb, ctxScene, ctxTailWords, ctxRAGTopK)
		if err != nil {
			return err
		}
		if flagJSON {
			return printJSON(pkt)
		}
		fmt.Printf("# Context — Scene #%d (%s, %s)\n", pkt.Scene.GlobalNum, pkt.Scene.ID, pkt.ChapterTitle)
		if pkt.Sheet != nil {
			fmt.Printf("POV: %s | Goal: %s | Conflict: %s | Polarity: %s\n",
				pkt.Sheet.POV, pkt.Sheet.Goal, pkt.Sheet.Conflict, pkt.Sheet.Polarity)
		}
		if pkt.PreviousTail != "" {
			fmt.Printf("\n## Previous Tail\n%s\n", pkt.PreviousTail)
		}
		if len(pkt.ActiveNotes) > 0 {
			fmt.Println("\n## Active Notes")
			for _, n := range pkt.ActiveNotes {
				fmt.Printf("- [%s] %s\n", n.Type, n.Title)
			}
		}
		return nil
	},
}

var (
	statsGranularity string
	statsFramework   string
	statsFormat      string
	statsOutFile     string
	statsPOS         bool
	compareFromRef   string
	compareToRef     string
)

var statsCmd = &cobra.Command{
	Use:   "stats",
	Short: "Compute readability, stylometrics, multi-granularity breakdowns, and exportable comparisons",
	RunE: func(_ *cobra.Command, _ []string) error {
		proj, err := openProj()
		if err != nil {
			return err
		}
		if statsGranularity == "" && statsFormat == "" && statsOutFile == "" {
			return runLegacyProjectStats(proj)
		}
		rep, err := computeGranularForCLI(proj)
		if err != nil {
			return err
		}
		gran := stats.Granularity(statsGranularity)
		if gran == "" {
			gran = stats.GranularityNovel
		}
		units := rep.SelectUnits(gran)
		fmtName := effectiveStatsFormat()
		if fmtName != formatText {
			return emitFormattedUnits(units, rep, fmtName, statsOutFile)
		}
		printGranularUnitsText(rep, gran, units)
		return nil
	},
}

var statsTrajectoryCmd = &cobra.Command{
	Use:   "trajectory",
	Short: "Compare sequential unit-to-unit deltas across scenes, chapters, or acts",
	RunE: func(_ *cobra.Command, _ []string) error {
		proj, err := openProj()
		if err != nil {
			return err
		}
		rep, err := computeGranularForCLI(proj)
		if err != nil {
			return err
		}
		gran := stats.Granularity(statsGranularity)
		if gran == "" || gran == stats.GranularityNovel || gran == stats.GranularityAll {
			gran = stats.GranularityScene
		}
		deltas := stats.ComputeSequentialTrajectory(rep.SelectUnits(gran))
		return emitDeltasOutput(deltas, nil, "Trajectory ("+string(gran)+")")
	},
}

var statsCompareCmd = &cobra.Command{
	Use:   "compare",
	Short: "Compare readability and voice metrics between two snapshots or working tree",
	RunE: func(_ *cobra.Command, _ []string) error {
		proj, err := openProj()
		if err != nil {
			return err
		}
		gran := stats.Granularity(statsGranularity)
		if gran == "" {
			gran = stats.GranularityChapter
		}
		var cmp stats.SnapshotComparisonReport
		if statsPOS {
			cmp, err = stats.CompareVersionsWithPOS(proj, compareFromRef, compareToRef, gran, nlp.NewTagger())
		} else {
			cmp, err = stats.CompareVersions(proj, compareFromRef, compareToRef, gran)
		}
		if err != nil {
			return err
		}
		return emitDeltasOutput(
			cmp.UnitDeltas,
			&cmp,
			fmt.Sprintf("Compare %s -> %s (%s)", cmp.FromRef, cmp.ToRef, cmp.Granularity),
		)
	},
}

func computeGranularForCLI(proj *storage.Project) (stats.GranularStatsReport, error) {
	if statsPOS {
		return stats.ComputeGranularStatsWithPOS(proj, statsFramework, nlp.NewTagger())
	}
	return stats.ComputeGranularStats(proj, statsFramework)
}

func runLegacyProjectStats(proj *storage.Project) error {
	var rep stats.ProjectStatsReport
	var err error
	if statsPOS {
		var ptr *stats.ProjectStatsReport
		ptr, err = stats.ComputeProjectStatsWithPOS(proj, nlp.NewTagger())
		if err == nil && ptr != nil {
			rep = *ptr
		}
	} else {
		rep, err = stats.ComputeProjectStats(proj)
	}
	if err != nil {
		return err
	}
	if flagJSON {
		return printJSON(rep)
	}
	fmt.Printf("# Stats — %s (%d chapters, %d scenes, %d words)\n",
		rep.ProjectTitle, rep.ChapterCount, rep.SceneCount, rep.Readability.Words)
	fmt.Printf("Readability: Flesch=%.1f | FK-Grade=%.1f | Fog=%.1f | SMOG=%.1f | Read=%.1f min\n",
		rep.Readability.FleschReadingEase, rep.Readability.FleschKincaidGrade,
		rep.Readability.GunningFog, rep.Readability.SMOGIndex, rep.Readability.ReadingTimeMinutes)
	fmt.Printf("Voice: AvgSent=%.1fw | Burstiness=%.3f | MATTR-100=%.4f | Dialogue=%.1f%% | EmDash/1k=%.2f\n",
		rep.Stylometrics.SentenceLength.Avg, rep.Stylometrics.SentenceLength.Burstiness,
		rep.Stylometrics.MATTR100, rep.Stylometrics.DialogueRatioPct, rep.Stylometrics.EmDashesPer1K)
	if pos := rep.Stylometrics.POS; pos != nil {
		fmt.Printf(
			"POS Texture: Noun=%.1f%% | Verb=%.1f%% | Adj=%.1f%% | Adv=%.1f%% | "+
				"ModRatio=%.3f | Passive/1k=%.2f | BeVerb=%.1f%%\n",
			pos.NounPct, pos.VerbPct, pos.AdjPct, pos.AdvPct,
			pos.ModifierRatio, pos.PassivePer1K, pos.BeVerbPct,
		)
	}
	fmt.Printf("Attribution: human=%d | ai=%d | ai->human=%d (AI=%.1f%%) | contributors=%v\n",
		rep.Attribution.HumanWords, rep.Attribution.AIWords,
		rep.Attribution.HumanEditedAIWords, rep.Attribution.AISharePct,
		rep.Attribution.Contributors)
	return nil
}

func effectiveStatsFormat() string {
	if statsFormat != "" {
		return strings.ToLower(strings.TrimSpace(statsFormat))
	}
	if flagJSON {
		return formatJSON
	}
	return formatText
}

func emitFormattedUnits(units []stats.UnitStats, rep stats.GranularStatsReport, fmtName, outFile string) error {
	var body string
	if fmtName == formatJSON && (statsGranularity == "" || statsGranularity == string(stats.GranularityAll)) {
		if outFile == "" {
			return printJSON(rep)
		}
		formatted, err := stats.FormatUnits(units, formatJSON)
		if err != nil {
			return err
		}
		body = formatted
	} else {
		formatted, err := stats.FormatUnits(units, fmtName)
		if err != nil {
			return err
		}
		body = formatted
	}
	return writeOrPrintStats(body, outFile)
}

func emitDeltasOutput(deltas []stats.MetricDelta, cmp *stats.SnapshotComparisonReport, heading string) error {
	fmtName := effectiveStatsFormat()
	if fmtName != formatText {
		if fmtName == formatJSON && cmp != nil && statsOutFile == "" {
			return printJSON(cmp)
		}
		rows := deltas
		if len(rows) == 0 && cmp != nil {
			rows = []stats.MetricDelta{cmp.Overall}
		}
		body, err := stats.FormatDeltas(rows, fmtName)
		if err != nil {
			return err
		}
		return writeOrPrintStats(body, statsOutFile)
	}
	fmt.Printf("# %s\n", heading)
	if cmp != nil {
		fmt.Printf("Overall: words %+d (%d->%d) | avgSent %+.2f | burst %+.3f | dialogue %+.1f%% | FK %+.2f%s\n",
			cmp.Overall.WordCountDelta, cmp.Overall.FromWords, cmp.Overall.ToWords,
			cmp.Overall.AvgSentLenDelta, cmp.Overall.BurstinessDelta,
			cmp.Overall.DialogueDeltaPct, cmp.Overall.FKGradeDelta,
			formatPOSDeltaSuffix(cmp.Overall))
	}
	for _, d := range deltas {
		fmt.Printf("- %s -> %s: words %+d (%d->%d) | avgSent %+.2f | burst %+.3f | dialogue %+.1f%%%s\n",
			d.FromTitle, d.ToTitle, d.WordCountDelta, d.FromWords, d.ToWords,
			d.AvgSentLenDelta, d.BurstinessDelta, d.DialogueDeltaPct,
			formatPOSDeltaSuffix(d))
	}
	return nil
}

func formatPOSDeltaSuffix(d stats.MetricDelta) string {
	if !statsPOS && d.ModifierRatioDelta == 0 && d.PassivePer1KDelta == 0 {
		return ""
	}
	return fmt.Sprintf(" | modRatio %+.3f | passive/1k %+.2f", d.ModifierRatioDelta, d.PassivePer1KDelta)
}

func writeOrPrintStats(body, outFile string) error {
	if outFile == "" {
		fmt.Print(body)
		return nil
	}
	return storage.WriteFileAtomic(outFile, []byte(body), statsExportFilePerm)
}

func printGranularUnitsText(rep stats.GranularStatsReport, gran stats.Granularity, units []stats.UnitStats) {
	fmt.Printf("# Stats (%s, gran=%s, framework=%s)\n", rep.ProjectTitle, gran, rep.Framework)
	for _, u := range units {
		posSuffix := ""
		if u.Stylometrics.POS != nil {
			posSuffix = fmt.Sprintf(
				" | ModRatio=%.3f | Pass/1k=%.1f",
				u.Stylometrics.POS.ModifierRatio,
				u.Stylometrics.POS.PassivePer1K,
			)
		}
		fmt.Printf(
			"- [%s #%d] %s (%s): %d words (%.1f%%) | FK=%.1f | AvgSent=%.1f | "+
				"Burst=%.3f | Dial=%.1f%% | DriftZ=%.2f%s\n",
			u.Granularity,
			u.Index,
			u.Title,
			u.ID,
			u.WordCount,
			u.WordSharePct,
			u.Readability.FleschKincaidGrade,
			u.Stylometrics.SentenceLength.Avg,
			u.Stylometrics.SentenceLength.Burstiness,
			u.Stylometrics.DialogueRatioPct,
			u.VoiceDriftZ,
			posSuffix,
		)
	}
}

var (
	lintScene           string
	lintIncludeDialogue bool
	lintNoVale          bool
	lintNoSave          bool
	lintValeConfig      string
	lintPOS             bool

	forensicLang        string
	forensicRulesPath   string
	forensicFailOn      string
	forensicRuleFilter  []string
	forensicNoDossiers  bool
	forensicMaxHotspots int
	forensicDumpRules   bool
)

var lintCmd = &cobra.Command{
	Use:   "lint",
	Short: "Run native fiction/AI-tell linter and embedded Vale rules",
	RunE: func(cmd *cobra.Command, _ []string) error {
		proj, err := openProj()
		if err != nil {
			return err
		}
		scenes, srcLabel, err := loadLintScenes(proj, lintScene)
		if err != nil {
			return err
		}
		plain, _ := lint.JoinScenesForLint(scenes)
		var valeRep lint.ValeReport
		if !lintNoVale {
			valeRep = lint.RunVale(cmd.Context(), proj.Root, plain, lintValeConfig, lintIncludeDialogue)
		}
		savedCount := 0
		if !lintNoSave {
			savedCount, err = lint.UpdateSidecarForScenes(proj.Root, scenes, valeRep, lintIncludeDialogue)
			if err != nil {
				return err
			}
		}
		mode := "skip"
		if lintIncludeDialogue {
			mode = "include"
		}
		rep := lint.CombinedReport{
			Source:       srcLabel,
			DialogueMode: mode,
			Native:       lint.AnalyzeNative(plain, lintIncludeDialogue),
			Vale:         valeRep,
		}
		if lintPOS {
			expectedTense := ""
			if proj.Manifest.Novel != nil {
				expectedTense = proj.Manifest.Novel.Pitch.Tense
			}
			rep.Native.POS = lint.AnalyzePOS(
				plain,
				lintIncludeDialogue,
				expectedTense,
				nlp.NewTagger(),
			)
		}
		if flagJSON {
			return printJSON(rep)
		}
		fmt.Printf("# Lint Report (%s, dialogue=%s)\n", rep.Source, rep.DialogueMode)
		fmt.Printf("Words=%d | Filter/1k=%.2f | -ly/1k=%.2f | Quotes=%s | AIHits=%d | Vale=%d\n",
			rep.Native.WordCount, rep.Native.FilterWordsPer1K, rep.Native.LyAdverbsPer1K,
			rep.Native.QuoteStyle, len(rep.Native.AIHits), len(rep.Vale.Findings))
		if fp := rep.Native.Fingerprint; fp != nil {
			fmt.Printf(
				"Fingerprint: risk=%s | surfaceAnomalies=%d | sentCV=%.2f | emDash/1k=%.1f | partTail/1k=%.1f | hotspots=%d\n",
				fp.RiskLevel,
				fp.SurfaceAnomalies.Total,
				fp.SentenceLengthCV,
				fp.EmDashesPer1K,
				fp.ParticipialTailsPer1K,
				len(fp.Hotspots),
			)
			for _, g := range fp.Guidance {
				fmt.Printf("  * %s\n", g)
			}
		}
		if pos := rep.Native.POS; pos != nil {
			printPOSReportText(pos)
		}
		for _, f := range rep.Vale.Findings {
			fmt.Printf("- L%d [%s] %s (%q): %s\n", f.Line, f.Severity, f.Check, f.Match, f.Message)
		}
		if !lintNoSave {
			fmt.Printf("Saved %d lint issues to %s\n", savedCount, lint.SidecarRelPath)
		}
		return nil
	},
}

func printPOSReportText(pos *lint.POSReport) {
	fmt.Printf(
		"POS: narrativeWords=%d | adverbs/1k=%.2f | passive/1k=%.2f | progressive/1k=%.2f | adjStacks=%d | advTags=%d\n",
		pos.NarrativeWords,
		pos.AdverbsPer1K,
		pos.PassiveVoicePer1K,
		pos.ProgressivePer1K,
		pos.AdjectiveStacks,
		pos.AdverbDialogueTags,
	)
	expectedStr := ""
	if pos.Tense.Expected != "" {
		expectedStr = fmt.Sprintf(" expected=%s", pos.Tense.Expected)
	}
	fmt.Printf("  Tense: dominant=%s%s | past=%d | present=%d | drift=%d\n",
		pos.Tense.Dominant, expectedStr, pos.Tense.PastCount, pos.Tense.PresentCount, len(pos.Tense.DriftHits))
	for i, hit := range pos.Tense.DriftHits {
		if i >= maxPOSCLIExamples {
			break
		}
		fmt.Printf("  * tense drift [P%d] %q: %s\n", hit.ParagraphIdx, hit.Match, hit.Excerpt)
	}
	for i, hit := range pos.PassiveExamples {
		if i >= maxPOSCLIExamples {
			break
		}
		fmt.Printf("  * passive [P%d] %q: %s\n", hit.ParagraphIdx, hit.Match, hit.Excerpt)
	}
	for i, run := range pos.SyntacticOpenerRuns {
		if i >= maxPOSCLIExamples {
			break
		}
		fmt.Printf("  * opener run: %d consecutive %s openers (ending sentence %d)\n",
			run.RunLength, run.Pattern, run.EndingSentence)
	}
}

func loadLintScenes(proj *storage.Project, sceneSpec string) ([]core.Scene, string, error) {
	if sceneSpec != "" {
		_, sc, err := proj.ResolveScene(sceneSpec)
		if err != nil {
			return nil, "", err
		}
		return []core.Scene{sc}, fmt.Sprintf("scene:%d", sc.GlobalNum), nil
	}
	chs, err := proj.LoadAllChapters()
	if err != nil {
		return nil, "", err
	}
	var scenes []core.Scene
	for _, ch := range chs {
		scenes = append(scenes, ch.Scenes...)
	}
	return scenes, proj.Manifest.Title, nil
}

var lintForensicCmd = &cobra.Command{
	Use:   "forensic",
	Short: "Run offline deterministic forensic audit gate (17 quantitative ceilings + 6 qualitative dossiers)",
	RunE: func(cmd *cobra.Command, _ []string) error {
		return runLintForensic(cmd.OutOrStdout())
	},
}

func runLintForensic(out io.Writer) error {
	failOn, err := forensic.ParseFailOnMode(forensicFailOn)
	if err != nil {
		return err
	}
	if forensicDumpRules {
		return runForensicDumpRules(out)
	}
	proj, err := openProj()
	if err != nil {
		return err
	}
	rep, err := forensic.AnalyzeProject(proj, forensic.Options{
		Lang:            forensicLang,
		RulesPath:       forensicRulesPath,
		IncludeDossiers: !forensicNoDossiers,
		MaxHotspots:     forensicMaxHotspots,
		RuleFilter:      forensicRuleFilter,
	})
	if err != nil {
		return err
	}
	if flagJSON {
		enc := json.NewEncoder(out)
		enc.SetIndent("", "  ")
		if jErr := enc.Encode(rep); jErr != nil {
			return jErr
		}
	} else {
		_, _ = fmt.Fprint(out, forensic.FormatText(rep))
	}
	if forensic.ShouldFailExit(rep.Verdict, failOn) {
		return fmt.Errorf("forensic gate %s (fail-on=%s)", rep.Verdict, failOn)
	}
	return nil
}

func runForensicDumpRules(out io.Writer) error {
	projRoot := ""
	projLang := ""
	if proj, err := openProj(); err == nil && proj != nil {
		projRoot = proj.Root
		if proj.Manifest.Novel != nil {
			projLang = proj.Manifest.Novel.EPUB.Language
		}
		if projLang == "" {
			projLang = proj.Config.EPUB.Language
		}
	}
	pack, err := forensic.LoadRulePack(projRoot, forensicLang, projLang, forensicRulesPath)
	if err != nil {
		return err
	}
	raw, err := forensic.DumpPackYAML(pack.Pack)
	if err != nil {
		return err
	}
	_, _ = fmt.Fprint(out, string(raw))
	return nil
}

func init() {
	searchCmd.Flags().IntVar(&searchLimit, "limit", defaultSearchLimit, "Maximum search hits")
	searchCmd.Flags().StringVar(&searchType, "type", "", "Source filter: prose or note")

	contextCmd.Flags().StringVar(&ctxScene, "scene", "1", "Target scene selector")
	contextCmd.Flags().IntVar(&ctxTailWords, "tail-words", defaultContextTailW, "Trailing words from previous scene")
	contextCmd.Flags().IntVar(&ctxRAGTopK, "rag-top-k", defaultContextRAGTopK, "Number of RAG passages")

	statsCmd.PersistentFlags().
		StringVar(&statsGranularity, "granularity", "", "Granularity: novel | act | chapter | scene | all")
	statsCmd.PersistentFlags().
		StringVar(&statsFramework, "framework", "", "Outline framework for act grouping (default active/three-act)")
	statsCmd.PersistentFlags().StringVar(&statsFormat, "format", "", "Output format: text | json | csv | tsv | ndjson")
	statsCmd.PersistentFlags().StringVar(&statsOutFile, "out", "", "Write stats/export output to a file path")
	statsCmd.PersistentFlags().BoolVar(
		&statsPOS,
		"pos",
		false,
		"Include pure-Go POS texture & voice-drift metrics (modifier ratio, passive rate, opener syntax)",
	)

	statsCompareCmd.Flags().
		StringVar(&compareFromRef, "from", "earliest", "Base snapshot ref: earliest | latest | <snapshot-name> | working")
	statsCompareCmd.Flags().
		StringVar(&compareToRef, "to", "working", "Target ref: working | latest | earliest | <snapshot-name>")
	statsCmd.AddCommand(statsTrajectoryCmd, statsCompareCmd)

	lintCmd.Flags().StringVar(&lintScene, "scene", "", "Optional scene selector")
	lintCmd.Flags().BoolVar(&lintIncludeDialogue, "include-dialogue", false, "Include quoted dialogue in lint rules")
	lintCmd.Flags().BoolVar(&lintNoVale, "no-vale", false, "Skip Vale execution and run native diagnostics only")
	lintCmd.Flags().BoolVar(&lintNoSave, "no-save", false, "Do not persist anchored findings to .novel/lint.json")
	lintCmd.Flags().StringVar(&lintValeConfig, "vale-config", "", "Custom .vale.ini path")
	lintCmd.Flags().BoolVar(
		&lintPOS,
		"pos",
		false,
		"Run pure-Go POS craft & AI-tell checks (tense drift, passive voice, syntactic openers, adverb tags)",
	)

	lintForensicCmd.Flags().
		StringVar(&forensicLang, "lang", "", "Rule-pack language code (default: auto or 'en')")
	lintForensicCmd.Flags().
		StringVar(&forensicRulesPath, "rules", "", "Optional custom YAML rule pack or override file")
	lintForensicCmd.Flags().
		StringVar(&forensicFailOn, "fail-on", "none", "Exit non-zero on gate verdict: none | fail | warn")
	lintForensicCmd.Flags().
		StringSliceVar(&forensicRuleFilter, "rule", nil, "Optional rule ID filter (expands per-rule examples)")
	lintForensicCmd.Flags().
		BoolVar(&forensicNoDossiers, "no-dossiers", false, "Omit qualitative dossiers and print scorecard/hotspots only")
	lintForensicCmd.Flags().
		IntVar(&forensicMaxHotspots, "max-hotspots", defaultForensicHotspots, "Maximum ranked scene/paragraph hotspots")
	lintForensicCmd.Flags().
		BoolVar(&forensicDumpRules, "dump-rules", false, "Print the resolved YAML rule pack to stdout and exit")
	lintCmd.AddCommand(lintForensicCmd)

	rootCmd.AddCommand(searchCmd, contextCmd, statsCmd, lintCmd)
}
