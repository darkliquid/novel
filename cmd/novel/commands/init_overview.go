package commands

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/darkliquid/novel-mcp/pkg/core"
	"github.com/darkliquid/novel-mcp/pkg/storage"
)

var (
	initTitle  string
	initAuthor string
	initFormat string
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
		proj, err := storage.InitProject(dir, initTitle, initAuthor, fmtType)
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
	RunE: func(_ *cobra.Command, _ []string) error {
		proj, err := openProj()
		if err != nil {
			return err
		}
		chapters, err := proj.LoadAllChapters()
		if err != nil {
			return err
		}
		if flagJSON {
			return printJSON(map[string]any{
				"manifest": proj.Manifest,
				"chapters": chapters,
			})
		}
		fmt.Printf(
			"# %s (by %s) — %d words across %d chapters\n",
			proj.Manifest.Title,
			proj.Manifest.Author,
			proj.Manifest.WordCount,
			len(chapters),
		)
		for _, ch := range chapters {
			fmt.Printf("\nChapter %d: %s (`%s`, %d words)\n", ch.Number, ch.Title, ch.ID, ch.WordCount)
			for _, sc := range ch.Scenes {
				title := sc.Title
				if title == "" {
					title = fmt.Sprintf("Scene %d", sc.SceneInChap)
				}
				fmt.Printf("  #%d [%s] %s (%d words)\n", sc.GlobalNum, sc.ID, title, sc.WordCount)
			}
		}
		return nil
	},
}

func init() {
	initCmd.Flags().StringVar(&initTitle, "title", "", "Book title")
	initCmd.Flags().StringVar(&initAuthor, "author", "", "Author name")
	initCmd.Flags().StringVar(&initFormat, "format", "neo-html", "Prose format: neo-html (default) or markdown")
	rootCmd.AddCommand(initCmd, overviewCmd)
}
