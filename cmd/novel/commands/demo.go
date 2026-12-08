package commands

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"

	"github.com/darkliquid/novel/pkg/e2e"
	"github.com/darkliquid/novel/pkg/studiocore"
)

var (
	demoOutDir     string
	demoVerifyOnly bool
	demoFast       bool
	demoStudioOnly bool
)

var demoCmd = &cobra.Command{
	Use:   "demo",
	Short: "Run demo scenarios (studio TUI showcase and 7-act multi-author workflow)",
	RunE: func(cmd *cobra.Command, _ []string) error {
		recordDir := demoOutDir
		if demoVerifyOnly {
			recordDir = ""
		}
		if demoStudioOnly {
			binPath, bErr := studiocore.ResolveStudioBinary(studiocore.FrontendTUI)
			if bErr != nil {
				return bErr
			}
			args := []string{"demo", "--out-dir", demoOutDir}
			if demoVerifyOnly {
				args = append(args, "--verify-only")
			}
			if demoFast {
				args = append(args, "--fast")
			}
			if flagJSON {
				args = append(args, "--json")
			}
			return execFrontendBinary(cmd.Context(), binPath, args)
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
		printDemoArtifacts(rep.Artifacts)
		return nil
	},
}

func printDemoArtifacts(arts *e2e.Artifacts) {
	if arts == nil {
		return
	}
	fmt.Printf("Recorded artifacts:\n  - %s\n  - %s\n  - %s\n  - %s\n",
		arts.CastPath, arts.GIFPath, arts.MP4Path, arts.TapePath)
}

func init() {
	demoCmd.Flags().StringVar(&demoOutDir, "out-dir", "docs/demo", "Output directory for cast/gif/mp4/tape files")
	demoCmd.Flags().BoolVar(&demoVerifyOnly, "verify-only", false, "Run assertions headlessly without recording")
	demoCmd.Flags().BoolVar(&demoFast, "fast", false, "Shorten visual pause durations while recording")
	demoCmd.Flags().BoolVar(
		&demoStudioOnly, "studio", false, "Run and record the interactive novel studio TUI showcase",
	)
	rootCmd.AddCommand(demoCmd)
}
