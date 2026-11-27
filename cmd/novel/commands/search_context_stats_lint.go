package commands

import (
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/darkliquid/novel-mcp/pkg/core"
	"github.com/darkliquid/novel-mcp/pkg/index"
	"github.com/darkliquid/novel-mcp/pkg/lint"
	"github.com/darkliquid/novel-mcp/pkg/rag"
	"github.com/darkliquid/novel-mcp/pkg/stats"
)

const (
	defaultSearchLimit    = 10
	defaultContextTailW   = 300
	defaultContextRAGTopK = 5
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
		var cfg core.EmbedConfig
		if proj.Manifest.Novel != nil {
			cfg = proj.Manifest.Novel.Embed
		}
		emb, err := rag.NewEmbedder(cfg)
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
		var cfg core.EmbedConfig
		if proj.Manifest.Novel != nil {
			cfg = proj.Manifest.Novel.Embed
		}
		emb, err := rag.NewEmbedder(cfg)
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

var statsCmd = &cobra.Command{
	Use:   "stats",
	Short: "Compute readability, stylometrics, pacing quartiles, and cast presence",
	RunE: func(_ *cobra.Command, _ []string) error {
		proj, err := openProj()
		if err != nil {
			return err
		}
		rep, err := stats.ComputeProjectStats(proj)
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
		return nil
	},
}

var (
	lintScene           string
	lintIncludeDialogue bool
	lintNoVale          bool
	lintValeConfig      string
)

var lintCmd = &cobra.Command{
	Use:   "lint",
	Short: "Run native fiction/AI-tell linter and embedded Vale rules",
	RunE: func(cmd *cobra.Command, _ []string) error {
		proj, err := openProj()
		if err != nil {
			return err
		}
		var plain string
		srcLabel := proj.Manifest.Title
		if lintScene != "" {
			_, sc, sErr := proj.ResolveScene(lintScene)
			if sErr != nil {
				return sErr
			}
			plain = sc.PlainText
			srcLabel = fmt.Sprintf("scene:%d", sc.GlobalNum)
		} else {
			chs, cErr := proj.LoadAllChapters()
			if cErr != nil {
				return cErr
			}
			var parts []string
			for _, ch := range chs {
				for _, sc := range ch.Scenes {
					parts = append(parts, sc.PlainText)
				}
			}
			plain = strings.Join(parts, "\n\n")
		}
		var valeRep lint.ValeReport
		if !lintNoVale {
			valeRep = lint.RunVale(cmd.Context(), proj.Root, plain, lintValeConfig, lintIncludeDialogue)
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
		if flagJSON {
			return printJSON(rep)
		}
		fmt.Printf("# Lint Report (%s, dialogue=%s)\n", rep.Source, rep.DialogueMode)
		fmt.Printf("Words=%d | Filter/1k=%.2f | -ly/1k=%.2f | Quotes=%s | AIHits=%d | Vale=%d\n",
			rep.Native.WordCount, rep.Native.FilterWordsPer1K, rep.Native.LyAdverbsPer1K,
			rep.Native.QuoteStyle, len(rep.Native.AIHits), len(rep.Vale.Findings))
		for _, f := range rep.Vale.Findings {
			fmt.Printf("- L%d [%s] %s (%q): %s\n", f.Line, f.Severity, f.Check, f.Match, f.Message)
		}
		return nil
	},
}

func init() {
	searchCmd.Flags().IntVar(&searchLimit, "limit", defaultSearchLimit, "Maximum search hits")
	searchCmd.Flags().StringVar(&searchType, "type", "", "Source filter: prose or note")

	contextCmd.Flags().StringVar(&ctxScene, "scene", "1", "Target scene selector")
	contextCmd.Flags().IntVar(&ctxTailWords, "tail-words", defaultContextTailW, "Trailing words from previous scene")
	contextCmd.Flags().IntVar(&ctxRAGTopK, "rag-top-k", defaultContextRAGTopK, "Number of RAG passages")

	lintCmd.Flags().StringVar(&lintScene, "scene", "", "Optional scene selector")
	lintCmd.Flags().BoolVar(&lintIncludeDialogue, "include-dialogue", false, "Include quoted dialogue in lint rules")
	lintCmd.Flags().BoolVar(&lintNoVale, "no-vale", false, "Skip Vale execution and run native diagnostics only")
	lintCmd.Flags().StringVar(&lintValeConfig, "vale-config", "", "Custom .vale.ini path")

	rootCmd.AddCommand(searchCmd, contextCmd, statsCmd, lintCmd)
}
