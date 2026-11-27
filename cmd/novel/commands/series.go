package commands

import (
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/darkliquid/novel-mcp/pkg/core"
	"github.com/darkliquid/novel-mcp/pkg/series"
	"github.com/darkliquid/novel-mcp/pkg/stats"
	"github.com/darkliquid/novel-mcp/pkg/storage"
)

const (
	defaultSeriesSearchLimit = 10
	seriesFilePerm           = 0o600
)

var (
	seriesTitle        string
	seriesAuthor       string
	seriesDescription  string
	seriesBookNum      int
	seriesBookFormat   string
	seriesMigrateBible bool
	seriesSearchLimit  int
	seriesSearchBook   string
	seriesStatsFormat  string
	seriesStatsOut     string
)

var seriesCmd = &cobra.Command{
	Use:   "series",
	Short: "Manage multi-book series sharing a World Bible, assets, and author",
}

var seriesInitCmd = &cobra.Command{
	Use:   "init [dir]",
	Short: "Initialize a shared-world series directory (series.json, notes/, links/, assets/)",
	Args:  cobra.MaximumNArgs(1),
	RunE: func(_ *cobra.Command, args []string) error {
		dir := flagProject
		if len(args) > 0 {
			dir = args[0]
		}
		sr, err := series.InitSeries(dir, seriesTitle, seriesAuthor, seriesDescription)
		if err != nil {
			return err
		}
		if flagJSON {
			return printJSON(sr.Manifest)
		}
		fmt.Printf("Initialized series %q by %s at %s\n", sr.Manifest.Title, sr.Manifest.Author, sr.Root)
		return nil
	},
}

var seriesOverviewCmd = &cobra.Command{
	Use:   "overview",
	Short: "Show series books, word counts, author, and shared World Bible counts",
	RunE: func(_ *cobra.Command, _ []string) error {
		sr, err := series.OpenSeries(flagProject)
		if err != nil {
			return err
		}
		ov, err := sr.Overview()
		if err != nil {
			return err
		}
		if flagJSON {
			return printJSON(ov)
		}
		fmt.Printf("# Series: %s (by %s) — %d total words across %d book(s)\n",
			ov.Title, ov.Author, ov.TotalWords, len(ov.Books))
		fmt.Printf("Shared World Bible (%s): %d notes, %d edges\n",
			ov.SharedBibleRoot, ov.SharedNotes, ov.SharedEdges)
		for _, b := range ov.Books {
			fmt.Printf("  Book %d: %s (`%s`) — %d ch, %d scenes, %d words (%s)\n",
				b.BookNumber, b.Title, b.ID, b.Chapters, b.Scenes, b.Words, b.Path)
		}
		return nil
	},
}

var seriesCreateBookCmd = &cobra.Command{
	Use:   "create-book <book-dir>",
	Short: "Create a new novel project linked into the series",
	Args:  cobra.ExactArgs(1),
	RunE: func(_ *cobra.Command, args []string) error {
		sr, err := series.OpenSeries(flagProject)
		if err != nil {
			return err
		}
		proj, err := sr.CreateBook(args[0], seriesTitle, seriesBookNum, core.ProseFormat(seriesBookFormat))
		if err != nil {
			return err
		}
		if flagJSON {
			return printJSON(proj.Manifest)
		}
		fmt.Printf("Created Book %d (%s) at %s (shared bible: %s)\n",
			proj.Manifest.Novel.BookNumber, proj.Manifest.Title, proj.Root, proj.BibleRoot())
		return nil
	},
}

var seriesAddBookCmd = &cobra.Command{
	Use:   "add-book <book-dir>",
	Short: "Attach an existing novel directory to the series (optionally migrating its local Bible)",
	Args:  cobra.ExactArgs(1),
	RunE: func(_ *cobra.Command, args []string) error {
		sr, err := series.OpenSeries(flagProject)
		if err != nil {
			return err
		}
		proj, movedNotes, movedEdges, err := sr.AttachBook(args[0], seriesBookNum, seriesMigrateBible)
		if err != nil {
			return err
		}
		if flagJSON {
			return printJSON(map[string]any{
				"manifest":      proj.Manifest,
				"migratedNotes": movedNotes,
				"migratedEdges": movedEdges,
			})
		}
		fmt.Printf("Linked Book %d (%s) into series %q (migrated %d notes, %d edges)\n",
			proj.Manifest.Novel.BookNumber, proj.Manifest.Title, sr.Manifest.Title, movedNotes, movedEdges)
		return nil
	},
}

var seriesSearchCmd = &cobra.Command{
	Use:   "search <query>",
	Short: "Hybrid search across all books in the series and shared World Bible",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		sr, err := series.OpenSeries(flagProject)
		if err != nil {
			return err
		}
		hits, err := sr.Search(cmd.Context(), args[0], seriesSearchLimit, seriesSearchBook)
		if err != nil {
			return err
		}
		if flagJSON {
			return printJSON(hits)
		}
		for i, h := range hits {
			fmt.Printf("%d. [Book %d: %s | %.4f] (%s:%s scene=%d) %s\n   %s\n",
				i+1, h.BookNumber, h.BookTitle, h.Score, h.SourceType, h.SourceID, h.SceneNum, h.Title, h.Snippet)
		}
		return nil
	},
}

var seriesStatsCmd = &cobra.Command{
	Use:   "stats",
	Short: "Compute cross-book stats, book-to-book deltas, and shared character presence",
	RunE: func(_ *cobra.Command, _ []string) error {
		sr, err := series.OpenSeries(flagProject)
		if err != nil {
			return err
		}
		rep, err := sr.ComputeStats()
		if err != nil {
			return err
		}
		return emitSeriesStats(rep)
	},
}

func emitSeriesStats(rep series.StatsReport) error {
	fmtName := strings.ToLower(strings.TrimSpace(seriesStatsFormat))
	if fmtName == "" && flagJSON {
		fmtName = formatJSON
	}
	if fmtName != "" && fmtName != formatText {
		if fmtName == formatJSON && seriesStatsOut == "" {
			return printJSON(rep)
		}
		body, err := stats.FormatUnits(rep.BookUnits, fmtName)
		if err != nil {
			return err
		}
		if seriesStatsOut == "" {
			fmt.Print(body)
			return nil
		}
		return storage.WriteFileAtomic(seriesStatsOut, []byte(body), seriesFilePerm)
	}

	fmt.Printf("# Series Stats — %s (by %s, %d words across %d book(s))\n",
		rep.SeriesTitle, rep.Author, rep.TotalWords, len(rep.BookUnits))
	for _, u := range rep.BookUnits {
		fmt.Printf("- Book %d (%s): %d words | FK=%.1f | AvgSent=%.1f | Burst=%.3f | Dial=%.1f%%\n",
			u.Index, u.Title, u.WordCount, u.Readability.FleschKincaidGrade,
			u.Stylometrics.SentenceLength.Avg, u.Stylometrics.SentenceLength.Burstiness,
			u.Stylometrics.DialogueRatioPct)
	}
	for _, d := range rep.BookDeltas {
		fmt.Printf("  Delta %s -> %s: words %+d | avgSent %+.2f | burst %+.3f | dialogue %+.1f%%\n",
			d.FromTitle, d.ToTitle, d.WordCountDelta, d.AvgSentLenDelta, d.BurstinessDelta, d.DialogueDeltaPct)
	}
	return nil
}

func init() {
	seriesInitCmd.Flags().StringVar(&seriesTitle, "title", "", "Series title")
	seriesInitCmd.Flags().StringVar(&seriesAuthor, "author", "", "Series author name")
	seriesInitCmd.Flags().StringVar(&seriesDescription, "description", "", "Optional series description")

	seriesCreateBookCmd.Flags().StringVar(&seriesTitle, "title", "", "Book title")
	seriesCreateBookCmd.Flags().
		IntVar(&seriesBookNum, "number", 0, "1-based book number in series (auto-increments if 0)")
	seriesCreateBookCmd.Flags().StringVar(&seriesBookFormat, "format", "neo-html", "Prose format: neo-html or markdown")

	seriesAddBookCmd.Flags().IntVar(&seriesBookNum, "number", 0, "1-based book number in series (auto-increments if 0)")
	seriesAddBookCmd.Flags().
		BoolVar(&seriesMigrateBible, "migrate-bible", true, "Migrate book-local notes, edges, and assets into the shared World Bible")

	seriesSearchCmd.Flags().IntVar(&seriesSearchLimit, "limit", defaultSeriesSearchLimit, "Maximum hits")
	seriesSearchCmd.Flags().StringVar(&seriesSearchBook, "book", "", "Optional book number, ID, or title filter")

	seriesStatsCmd.Flags().
		StringVar(&seriesStatsFormat, "format", "", "Output format: text | json | csv | tsv | ndjson")
	seriesStatsCmd.Flags().StringVar(&seriesStatsOut, "out", "", "Write output to file path")

	seriesCmd.AddCommand(
		seriesInitCmd,
		seriesOverviewCmd,
		seriesCreateBookCmd,
		seriesAddBookCmd,
		seriesSearchCmd,
		seriesStatsCmd,
	)
	rootCmd.AddCommand(seriesCmd)
}
