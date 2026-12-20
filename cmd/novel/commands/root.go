package commands

import (
	"encoding/json"
	"fmt"
	"os"

	"github.com/spf13/cobra"

	"github.com/darkliquid/novel/pkg/storage"
)

const (
	subcmdList   = "list"
	subcmdCreate = "create"
	formatJSON   = "json"
	formatText   = "text"
	jsonKeyPath  = "path"
)

// Build metadata injected by GoReleaser.
var (
	Version   = "dev"
	Commit    = "none"
	BuildDate = "unknown"
)

var (
	flagProject string
	flagJSON    bool
)

var rootCmd = &cobra.Command{
	Use:   "novel",
	Short: "CLI toolkit and MCP server for writing, outlining, analysing, and managing novels",
}

// Execute runs the root Cobra CLI command.
func Execute() error {
	return rootCmd.Execute()
}

func init() {
	rootCmd.PersistentFlags().StringVarP(&flagProject, "project", "p", ".", "Path to the novel project directory")
	rootCmd.PersistentFlags().BoolVar(&flagJSON, "json", false, "Output structured JSON")
	rootCmd.Version = fmt.Sprintf("%s (commit %s, built %s)", Version, Commit, BuildDate)
}

func openProj() (*storage.Project, error) {
	return storage.OpenProject(storage.ResolveProjectRoot(flagProject))
}

func printJSON(v any) error {
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}
