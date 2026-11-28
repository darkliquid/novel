package commands

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"

	"github.com/darkliquid/novel-mcp/pkg/e2e"
)

var (
	demoOutDir     string
	demoVerifyOnly bool
	demoFast       bool
)

var demoCmd = &cobra.Command{
	Use:   "demo",
	Short: "Run the 7-act multi-author E2E workflow and optionally record a split-pane tmux demo",
	RunE: func(cmd *cobra.Command, _ []string) error {
		recordDir := demoOutDir
		if demoVerifyOnly {
			recordDir = ""
		}
		exe, _ := os.Executable()
		rep, err := e2e.RunMultiAuthorScenario(cmd.Context(), e2e.Options{
			NovelBin:   exe,
			RecordDir:  recordDir,
			FastRecord: demoFast,
		})
		if err != nil {
			return err
		}
		if flagJSON {
			return printJSON(rep)
		}
		fmt.Printf("Completed %d-act multi-author E2E scenario (work=%s)\n", len(rep.Acts), rep.WorkRoot)
		for _, a := range rep.Acts {
			fmt.Printf("  Act %d: %s", a.Act, a.Name)
			if a.TotalWords > 0 {
				fmt.Printf(" | words=%d (human=%d ai=%d ai->human=%d)",
					a.TotalWords, a.HumanWords, a.AIWords, a.EditedAIW)
			}
			if a.Conflicts > 0 {
				fmt.Printf(" | conflicts=%d (resolved)", a.Conflicts)
			}
			if a.SnapshotRef != "" {
				fmt.Printf(" | restored=%s", a.SnapshotRef)
			}
			fmt.Println()
		}
		if rep.Artifacts != nil {
			fmt.Printf("Recorded artifacts:\n  - %s\n  - %s\n  - %s\n  - %s\n",
				rep.Artifacts.CastPath, rep.Artifacts.GIFPath, rep.Artifacts.MP4Path, rep.Artifacts.TapePath)
		}
		return nil
	},
}

func init() {
	demoCmd.Flags().StringVar(&demoOutDir, "out-dir", "docs/demo", "Output directory for cast/gif/mp4/tape files")
	demoCmd.Flags().BoolVar(&demoVerifyOnly, "verify-only", false, "Run assertions headlessly without tmux recording")
	demoCmd.Flags().BoolVar(&demoFast, "fast", false, "Shorten visual pause durations while recording")
	rootCmd.AddCommand(demoCmd)
}
