package commands

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/darkliquid/novel/pkg/e2e"
	"github.com/darkliquid/novel/pkg/e2e/studiodemo"
)

var (
	tuiDemoOutDir     string
	tuiDemoVerifyOnly bool
	tuiDemoFast       bool
)

var tuiDemoCmd = &cobra.Command{
	Use:   "demo",
	Short: "Run and record the interactive novel-tui studio showcase",
	RunE: func(cmd *cobra.Command, _ []string) error {
		recordDir := tuiDemoOutDir
		if tuiDemoVerifyOnly {
			recordDir = ""
		}
		rep, err := studiodemo.RunStudioDemoScenario(cmd.Context(), e2e.Options{
			RecordDir:  recordDir,
			FastRecord: tuiDemoFast,
		})
		if err != nil {
			return err
		}
		if flagJSON {
			return writeJSON(cmd.OutOrStdout(), rep)
		}
		fmt.Fprintf(cmd.OutOrStdout(), "Recorded Studio TUI demo (%d frames across %d steps, work=%s)\n",
			rep.FrameCount, len(rep.Steps), rep.WorkRoot)
		if rep.Artifacts != nil {
			fmt.Fprintf(cmd.OutOrStdout(), "Recorded artifacts:\n  - %s\n  - %s\n  - %s\n  - %s\n",
				rep.Artifacts.CastPath, rep.Artifacts.GIFPath, rep.Artifacts.MP4Path, rep.Artifacts.TapePath)
		}
		return nil
	},
}

func init() {
	tuiDemoCmd.Flags().StringVar(&tuiDemoOutDir, "out-dir", "docs/demo", "Output directory for cast/gif/mp4/tape files")
	tuiDemoCmd.Flags().BoolVar(&tuiDemoVerifyOnly, "verify-only", false, "Run assertions headlessly without recording")
	tuiDemoCmd.Flags().BoolVar(&tuiDemoFast, "fast", false, "Shorten visual pause durations while recording")
	rootCmd.AddCommand(tuiDemoCmd)
}
