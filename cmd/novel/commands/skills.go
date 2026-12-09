package commands

import (
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/darkliquid/novel/pkg/skills"
)

const minSkillNameWidth = 20

var (
	skillsExportNames []string
	skillsShowRef     string
)

var skillsCmd = &cobra.Command{
	Use:   "skills",
	Short: "Inspect or export embedded agent skills (SKILL.md) for using novel",
}

var skillsListCmd = &cobra.Command{
	Use:   subcmdList,
	Short: "List available embedded agent skills",
	RunE: func(_ *cobra.Command, _ []string) error {
		all, err := skills.List()
		if err != nil {
			return err
		}
		if flagJSON {
			return printJSON(all)
		}
		width := minSkillNameWidth
		for _, sk := range all {
			if len(sk.Name) > width {
				width = len(sk.Name)
			}
		}
		for _, sk := range all {
			fmt.Printf("%-*s %s\n", width, sk.Name, sk.Description)
		}
		return nil
	},
}

var skillsShowCmd = &cobra.Command{
	Use:   "show <name>",
	Short: "Print an embedded SKILL.md document (or --ref sibling file) to stdout",
	Args:  cobra.ExactArgs(1),
	RunE: func(_ *cobra.Command, args []string) error {
		sk, err := skills.Get(args[0])
		if err != nil {
			return err
		}
		if strings.TrimSpace(skillsShowRef) != "" {
			ref, refErr := sk.GetReference(skillsShowRef)
			if refErr != nil {
				return refErr
			}
			if flagJSON {
				return printJSON(ref)
			}
			fmt.Print(ref.Content)
			if !strings.HasSuffix(ref.Content, "\n") {
				fmt.Println()
			}
			return nil
		}
		if flagJSON {
			return printJSON(sk)
		}
		fmt.Print(sk.Content)
		if !strings.HasSuffix(sk.Content, "\n") {
			fmt.Println()
		}
		return nil
	},
}

var skillsExportCmd = &cobra.Command{
	Use:   "export [dest-dir]",
	Short: "Write embedded SKILL.md folders (default .agents/skills)",
	Args:  cobra.MaximumNArgs(1),
	RunE: func(_ *cobra.Command, args []string) error {
		dest := ".agents/skills"
		if len(args) > 0 {
			dest = args[0]
		}
		written, err := skills.Export(dest, skillsExportNames)
		if err != nil {
			return err
		}
		if flagJSON {
			return printJSON(map[string]any{"dir": dest, "files": written})
		}
		fmt.Printf("Exported %d skill file(s) to %s\n", len(written), dest)
		for _, p := range written {
			fmt.Printf("- %s\n", p)
		}
		return nil
	},
}

func init() {
	skillsShowCmd.Flags().
		StringVar(&skillsShowRef, "ref", "", "Optional relative reference file path (e.g. references/forensic-audit-gate.md)")
	skillsExportCmd.Flags().
		StringSliceVar(&skillsExportNames, "names", nil, "Specific skill names to export (defaults to all)")
	skillsCmd.AddCommand(skillsListCmd, skillsShowCmd, skillsExportCmd)
	rootCmd.AddCommand(skillsCmd)
}
