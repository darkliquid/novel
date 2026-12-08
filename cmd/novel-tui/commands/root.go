// Package commands implements the novel-tui command-line interface.
package commands

import (
	"os"

	"github.com/spf13/cobra"

	"github.com/darkliquid/novel/pkg/storage"
)

const subcmdList = "list"

var (
	flagProject string
	flagJSON    bool
)

var rootCmd = &cobra.Command{
	Use:           "novel-tui [manuscript|bible|outline|stats|search|reference]",
	Short:         "Interactive Bubble Tea v2 companion studio for novel projects",
	SilenceUsage:  true,
	SilenceErrors: false,
	Args:          cobra.MaximumNArgs(1),
}

// Execute runs the novel-tui root command, accepting an optional leading "studio"
// compatibility token so multiplexer layouts targeting either novel or novel-tui work.
func Execute() error {
	if len(os.Args) > 1 && os.Args[1] == "studio" {
		rootCmd.SetArgs(os.Args[2:])
	}
	return rootCmd.Execute()
}

func init() {
	rootCmd.PersistentFlags().StringVarP(
		&flagProject, "project", "p", "", "Novel project directory (auto-discovers cwd/ancestors)",
	)
	rootCmd.PersistentFlags().BoolVar(&flagJSON, "json", false, "Output structured JSON")
}

func openProj() (*storage.Project, error) {
	dir := storage.ResolveProjectRoot(flagProject)
	return storage.OpenProject(dir)
}

func printJSON(v any) error {
	return writeJSON(os.Stdout, v)
}
