package commands

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/darkliquid/novel/pkg/core"
	"github.com/darkliquid/novel/pkg/series"
	"github.com/darkliquid/novel/pkg/storage"
)

var (
	initTitle      string
	initAuthor     string
	initFormat     string
	initSeries     string
	initBookNumber int
)

var initCmd = &cobra.Command{
	Use:   "init [dir]",
	Short: "Initialize a new NEO-compatible (or Markdown) novel project",
	Args:  cobra.MaximumNArgs(1),
	RunE: func(_ *cobra.Command, args []string) error {
		dir := flagProject
		if len(args) > 0 {
			dir = args[0]
		}
		fmtType := core.ProseFormat(initFormat)
		var proj *storage.Project
		var err error
		if initSeries != "" {
			sr, sErr := series.OpenSeries(initSeries)
			if sErr != nil {
				return sErr
			}
			proj, err = sr.CreateBook(dir, initTitle, initBookNumber, fmtType)
		} else {
			proj, err = storage.InitProject(dir, initTitle, initAuthor, fmtType)
		}
		if err != nil {
			return err
		}
		if flagJSON {
			return printJSON(proj.Manifest)
		}
		fmt.Printf("Initialized novel project %q (%s) at %s\n", proj.Manifest.Title, proj.ProseFormat(), proj.Root)
		return nil
	},
}

var overviewCmd = &cobra.Command{
	Use:   "overview",
	Short: "Show project overview, chapters, scenes, and word counts",
	RunE: func(cmd *cobra.Command, _ []string) error {
		proj, err := openProj()
		if err != nil {
			return err
		}
		chapters, err := proj.LoadAllChapters()
		if err != nil {
			return err
		}
		front, back, err := proj.LoadAllMatter()
		if err != nil {
			return err
		}
		out := cmd.OutOrStdout()
		if flagJSON {
			payload := map[string]any{
				"manifest": proj.Manifest,
				"chapters": chapters,
			}
			if len(front) > 0 {
				payload["frontMatter"] = front
			}
			if len(back) > 0 {
				payload["backMatter"] = back
			}
			return writeCLIOutput(out, payload, "")
		}
		fmt.Fprintf(
			out,
			"# %s (by %s) — %d words across %d chapters\n",
			proj.Manifest.Title,
			proj.Manifest.Author,
			proj.Manifest.WordCount,
			len(chapters),
		)
		epigraphCount := 0
		for _, ch := range chapters {
			if ch.Epigraph != nil {
				epigraphCount++
			}
		}
		if len(front) > 0 || len(back) > 0 || epigraphCount > 0 {
			matterWords := sumMatterWords(front) + sumMatterWords(back)
			fmt.Fprintf(
				out,
				"Paratext: %d front, %d back (%d words) · %d chapter epigraph(s)\n",
				len(front),
				len(back),
				matterWords,
				epigraphCount,
			)
		}
		if proj.HasSharedBible() {
			bookNum := 0
			if proj.Manifest.Novel != nil {
				bookNum = proj.Manifest.Novel.BookNumber
			}
			fmt.Fprintf(out, "Series: %s (Book %d) | Shared World Bible: %s\n",
				proj.Manifest.Series, bookNum, proj.BibleRoot())
		}
		for _, ch := range chapters {
			fmt.Fprintf(out, "\nChapter %d: %s (`%s`, %d words)\n", ch.Number, ch.Title, ch.ID, ch.WordCount)
			for _, sc := range ch.Scenes {
				title := sc.Title
				if title == "" {
					title = fmt.Sprintf("Scene %d", sc.SceneInChap)
				}
				fmt.Fprintf(out, "  #%d [%s] %s (%d words)\n", sc.GlobalNum, sc.ID, title, sc.WordCount)
			}
		}
		return nil
	},
}

func init() {
	initCmd.Flags().StringVar(&initTitle, "title", "", "Book title")
	initCmd.Flags().StringVar(&initAuthor, "author", "", "Author name")
	initCmd.Flags().StringVar(&initFormat, "format", "neo-html", "Prose format: neo-html (default) or markdown")
	initCmd.Flags().StringVar(&initSeries, "series", "", "Link newly initialized book to a series root directory")
	initCmd.Flags().IntVar(&initBookNumber, "book-number", 0, "1-based book number when linking to a series")
	rootCmd.AddCommand(initCmd, overviewCmd)
}
