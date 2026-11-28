package commands

import (
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/darkliquid/novel-mcp/pkg/attribution"
	"github.com/darkliquid/novel-mcp/pkg/bible"
	novelsync "github.com/darkliquid/novel-mcp/pkg/sync"
)

var (
	attrGranularity string
	attrAuthor      string
	attrMode        string
	syncHubPath     string
	syncUseGit      bool
	syncNoPush      bool
	syncRemote      string
	syncBranch      string
	syncAuthor      string
)

var attributionCmd = &cobra.Command{
	Use:   "attribution",
	Short: "Inspect 2-dimensional (Author x Mode: human/ai) word attribution",
	RunE: func(_ *cobra.Command, _ []string) error {
		proj, err := openProj()
		if err != nil {
			return err
		}
		rep, err := attribution.AnalyzeProject(proj)
		if err != nil {
			return err
		}
		if flagJSON {
			return printJSON(rep)
		}
		printAttributionReport(rep)
		return nil
	},
}

var attributionInspectCmd = &cobra.Command{
	Use:   "inspect <scene-or-note>",
	Short: "Print sentence-by-sentence human vs. AI attribution for a scene or Story Bible note",
	Args:  cobra.ExactArgs(1),
	RunE: func(_ *cobra.Command, args []string) error {
		proj, err := openProj()
		if err != nil {
			return err
		}
		idx, err := attribution.LoadIndex(proj)
		if err != nil {
			return err
		}
		defaultAuthor := attribution.ResolveAuthor(proj, "")
		if _, sc, sErr := proj.ResolveScene(args[0]); sErr == nil {
			sum, res := idx.AnalyzePlain(sc.ID, sc.Title, sc.PlainText, defaultAuthor)
			if flagJSON {
				return printJSON(map[string]any{"summary": sum, "sentences": res})
			}
			fmt.Printf("# %s (%d words | human=%d | ai=%d | ai->human=%d | tuples=%v)\n\n%s",
				sc.ID, sum.TotalWords, sum.HumanWords, sum.AIWords, sum.HumanEditedAIWords,
				sum.Contributors, attribution.FormatAnnotatedSentences(res))
			return nil
		}
		g, gErr := bible.LoadGraph(proj)
		if gErr != nil {
			return gErr
		}
		n, ok := bible.ResolveNote(g, args[0])
		if !ok {
			return fmt.Errorf("target %q not found as scene or note", args[0])
		}
		sum, res := idx.AnalyzePlain(
			attribution.NoteTargetID(n.ID),
			n.Title,
			attribution.NotePlainText(n),
			defaultAuthor,
		)
		if flagJSON {
			return printJSON(map[string]any{"summary": sum, "sentences": res})
		}
		fmt.Printf("# Note %s (%s)\n\n%s", n.ID, n.Title, attribution.FormatAnnotatedSentences(res))
		return nil
	},
}

var attributionStampCmd = &cobra.Command{
	Use:   "stamp",
	Short: "Record sentences in the working tree as authored by a human (or AI with --mode ai)",
	RunE: func(_ *cobra.Command, _ []string) error {
		proj, err := openProj()
		if err != nil {
			return err
		}
		mode := attribution.Mode(strings.ToLower(strings.TrimSpace(attrMode)))
		if mode == attribution.ModeAI {
			n, sErr := attribution.StampAll(proj, attribution.ModeAI, attrAuthor, "cli")
			if sErr != nil {
				return sErr
			}
			if flagJSON {
				return printJSON(map[string]any{
					"stampedSentences": n,
					"mode":             attribution.ModeAI,
					"author":           attribution.ResolveAuthor(proj, attrAuthor),
				})
			}
			fmt.Printf("Stamped %d sentence(s) as ai under %s\n", n, attribution.ResolveAuthor(proj, attrAuthor))
			return nil
		}
		n, err := attribution.StampUntrackedAsHuman(proj, nil, attrAuthor)
		if err != nil {
			return err
		}
		if flagJSON {
			return printJSON(
				map[string]any{"stampedSentences": n, "author": attribution.ResolveAuthor(proj, attrAuthor)},
			)
		}
		fmt.Printf("Stamped %d sentence(s) as human under %s\n", n, attribution.ResolveAuthor(proj, attrAuthor))
		return nil
	},
}

var attributionAcceptCmd = &cobra.Command{
	Use:   "accept <scene|chapter|note|all>",
	Short: "Mark AI-generated prose or notes as human-accepted after review",
	Args:  cobra.ExactArgs(1),
	RunE: func(_ *cobra.Command, args []string) error {
		proj, err := openProj()
		if err != nil {
			return err
		}
		n, err := attribution.AcceptTarget(proj, args[0], attrAuthor)
		if err != nil {
			return err
		}
		if flagJSON {
			return printJSON(map[string]any{"acceptedSentences": n, "target": args[0]})
		}
		fmt.Printf("Accepted %d sentence(s) under %s for %q\n", n, attribution.ResolveAuthor(proj, attrAuthor), args[0])
		return nil
	},
}

var syncCmd = &cobra.Command{
	Use:   "sync",
	Short: "Snapshot, stamp human edits, and 3-way merge with a shared hub folder or Git remote",
	RunE: func(cmd *cobra.Command, _ []string) error {
		proj, err := openProj()
		if err != nil {
			return err
		}
		res, err := novelsync.Sync(cmd.Context(), proj, novelsync.Options{
			Author:  syncAuthor,
			HubPath: syncHubPath,
			UseGit:  syncUseGit,
			NoPush:  syncNoPush,
			Remote:  syncRemote,
			Branch:  syncBranch,
		})
		if err != nil {
			return err
		}
		if flagJSON {
			return printJSON(res)
		}
		fmt.Printf("Synced via %s (author=%s, snapshot=%s)\n", res.Transport, res.Author, res.PreSyncSnapshot)
		fmt.Printf("  Human stamped: %d sentence(s) | Chapters merged: %d | Notes merged: %d | Shards: %d\n",
			res.HumanSentencesStamped, res.ChaptersMerged, res.NotesMerged, res.AttributionMerged)
		if len(res.Conflicts) > 0 {
			fmt.Printf("  Conflicts (%d — both versions preserved + comments filed):\n", len(res.Conflicts))
			for _, c := range res.Conflicts {
				fmt.Printf("  - %s\n", c)
			}
		}
		return nil
	},
}

var syncCloneCmd = &cobra.Command{
	Use:   "clone <hub-dir> <local-dir>",
	Short: "Create a separate local working copy linked to a shared hub directory",
	Args:  cobra.ExactArgs(twoArgs),
	RunE: func(_ *cobra.Command, args []string) error {
		proj, err := novelsync.CloneHub(args[0], args[1], syncAuthor)
		if err != nil {
			return err
		}
		if flagJSON {
			return printJSON(proj.Manifest)
		}
		fmt.Printf("Cloned %q into working copy %s (linked to hub %s)\n",
			proj.Manifest.Title, proj.Root, args[0])
		return nil
	},
}

func printAttributionReport(rep attribution.ProjectReport) {
	fmt.Printf("# Attribution — %s\n", rep.ProjectTitle)
	fmt.Printf("Manuscript: %d words (human=%d | ai=%d | ai->human=%d | AI%%=%.1f%%)\n",
		rep.Overall.TotalWords, rep.Overall.HumanWords, rep.Overall.AIWords,
		rep.Overall.HumanEditedAIWords, rep.Overall.AISharePct)
	for _, a := range rep.Overall.ByAuthor {
		fmt.Printf("  - %-16s %5d words (%5.1f%%) | human=%d ai=%d ai->human=%d\n",
			a.Author, a.TotalWords, a.SharePct, a.HumanWords, a.AIWords, a.HumanEditedAIWords)
	}
	fmt.Printf("Story Bible Notes: %d words (human=%d | ai=%d | ai->human=%d)\n",
		rep.NotesOverall.TotalWords, rep.NotesOverall.HumanWords,
		rep.NotesOverall.AIWords, rep.NotesOverall.HumanEditedAIWords)

	gran := strings.ToLower(strings.TrimSpace(attrGranularity))
	units := rep.Chapters
	switch gran {
	case "scene":
		units = rep.Scenes
	case "note":
		units = rep.Notes
	}
	for _, u := range units {
		fmt.Printf("  [%s] %-24s words=%d | human=%d | ai=%d | ai->human=%d | %v\n",
			u.TargetID, u.Title, u.TotalWords, u.HumanWords, u.AIWords, u.HumanEditedAIWords, u.Contributors)
	}
}

func init() {
	attributionCmd.PersistentFlags().StringVar(&attrGranularity, "granularity", "chapter", "chapter | scene | note")
	attributionStampCmd.Flags().StringVar(&attrAuthor, "author", "", "Author name for newly stamped text")
	attributionStampCmd.Flags().StringVar(&attrMode, "mode", "human", "Attribution mode: human | ai")
	attributionAcceptCmd.Flags().StringVar(&attrAuthor, "author", "", "Author accepting AI-generated text")
	attributionCmd.AddCommand(attributionInspectCmd, attributionStampCmd, attributionAcceptCmd)

	syncCmd.PersistentFlags().StringVar(&syncAuthor, "author", "", "Contributor name for human attribution")
	syncCmd.Flags().StringVar(&syncHubPath, "hub", "", "Path to shared synced hub directory (e.g. Dropbox)")
	syncCmd.Flags().BoolVar(&syncUseGit, "git", false, "Sync via Git remote instead of shared folder hub")
	syncCmd.Flags().BoolVar(&syncNoPush, "no-push", false, "Merge locally without pushing (Git mode)")
	syncCmd.Flags().StringVar(&syncRemote, "remote", "", "Git remote name (default origin)")
	syncCmd.Flags().StringVar(&syncBranch, "branch", "", "Git branch name (default current branch or main)")
	syncCmd.AddCommand(syncCloneCmd)

	rootCmd.AddCommand(attributionCmd, syncCmd)
}
