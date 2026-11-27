package commands

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"

	"github.com/darkliquid/novel-mcp/pkg/assets"
	"github.com/darkliquid/novel-mcp/pkg/bible"
	"github.com/darkliquid/novel-mcp/pkg/core"
	"github.com/darkliquid/novel-mcp/pkg/interop"
	"github.com/darkliquid/novel-mcp/pkg/linker"
	novelmcp "github.com/darkliquid/novel-mcp/pkg/mcp"
	"github.com/darkliquid/novel-mcp/pkg/viz"
)

const (
	twoArgs                = 2
	defaultVizDepth        = 2
	defaultAuditMinMention = 3
)

var assetCmd = &cobra.Command{
	Use:   "asset",
	Short: "Link media assets and assemble visual prompts",
}

var (
	assetTarget string
	assetSlot   string
	assetPrompt string
	assetExtra  string
	assetCopy   bool
)

var assetLinkCmd = &cobra.Command{
	Use:   "link <file>",
	Short: "Link an image/media file to a note, scene, or cover",
	Args:  cobra.ExactArgs(1),
	RunE: func(_ *cobra.Command, args []string) error {
		proj, err := openProj()
		if err != nil {
			return err
		}
		meta, err := assets.LinkAsset(
			proj,
			args[0],
			assetTarget,
			core.AssetSlot(assetSlot),
			assetPrompt,
			"",
			nil,
			assetCopy,
		)
		if err != nil {
			return err
		}
		if flagJSON {
			return printJSON(meta)
		}
		fmt.Printf("Linked asset %s (%s -> %s)\n", meta.ID, meta.Slot, meta.FileName)
		return nil
	},
}

var assetPromptCmd = &cobra.Command{
	Use:   "prompt <target>",
	Short: "Assemble physical anchors and reference assets into an image-generation prompt",
	Args:  cobra.ExactArgs(1),
	RunE: func(_ *cobra.Command, args []string) error {
		proj, err := openProj()
		if err != nil {
			return err
		}
		bundle, err := assets.AssemblePrompt(proj, args[0], core.AssetSlot(assetSlot), assetExtra)
		if err != nil {
			return err
		}
		if flagJSON {
			return printJSON(bundle)
		}
		fmt.Printf("# Prompt (%s: %s)\n\n%s\n", bundle.Slot, bundle.Title, bundle.Prompt)
		for _, r := range bundle.ReferenceAssets {
			fmt.Printf("- Ref: assets/%s (%s)\n", r.FileName, r.Slot)
		}
		return nil
	},
}

var vizCmd = &cobra.Command{
	Use:   "viz",
	Short: "Generate Graphviz DOT, Mermaid, Setup-Payoff, and Presence Matrix visualizations",
}

var (
	vizFormat    string
	vizTypes     []string
	vizEdges     []string
	vizCenter    string
	vizDepth     int
	vizClusterBy string
)

var vizGraphCmd = &cobra.Command{
	Use:   "graph",
	Short: "Render a filterable DOT or Mermaid Story Bible graph",
	RunE: func(_ *cobra.Command, _ []string) error {
		proj, err := openProj()
		if err != nil {
			return err
		}
		g, err := bible.LoadGraph(proj)
		if err != nil {
			return err
		}
		var nts []core.NoteType
		for _, t := range vizTypes {
			nts = append(nts, core.NoteType(t))
		}
		var ecs []core.EdgeCategory
		for _, c := range vizEdges {
			ecs = append(ecs, core.EdgeCategory(c))
		}
		opts := viz.GraphOptions{
			NodeTypes:      nts,
			EdgeCategories: ecs,
			CenterID:       vizCenter,
			Depth:          vizDepth,
			ClusterBy:      vizClusterBy,
			IncludeImages:  true,
		}
		var out string
		if vizFormat == "mermaid" {
			out, err = viz.GenerateMermaid(g, opts)
		} else {
			out, err = viz.GenerateDOT(g, opts)
		}
		if err != nil {
			return err
		}
		if flagJSON {
			return printJSON(map[string]string{"format": vizFormat, "output": out})
		}
		fmt.Print(out)
		return nil
	},
}

var vizMatrixCmd = &cobra.Command{
	Use:   "matrix",
	Short: "Display character presence matrix across chapters",
	RunE: func(_ *cobra.Command, _ []string) error {
		proj, err := openProj()
		if err != nil {
			return err
		}
		out, err := viz.FormatPresenceMatrix(proj)
		if err != nil {
			return err
		}
		fmt.Print(out)
		return nil
	},
}

var vizSetupsCmd = &cobra.Command{
	Use:   "setups",
	Short: "Render setup->payoff DOT graph",
	RunE: func(_ *cobra.Command, _ []string) error {
		proj, err := openProj()
		if err != nil {
			return err
		}
		g, err := bible.LoadGraph(proj)
		if err != nil {
			return err
		}
		out, err := viz.GenerateSetupPayoffDOT(proj, g)
		if err != nil {
			return err
		}
		fmt.Print(out)
		return nil
	},
}

var importCmd = &cobra.Command{
	Use:   "import",
	Short: "Import external novel formats",
}

var importMondoCmd = &cobra.Command{
	Use:   "mondowrite <src-dir> <dst-dir>",
	Short: "Import a MondoWrite project into a NEO-compatible novel project",
	Args:  cobra.ExactArgs(twoArgs),
	RunE: func(_ *cobra.Command, args []string) error {
		_, res, err := interop.ImportMondoWrite(args[0], args[1])
		if err != nil {
			return err
		}
		if flagJSON {
			return printJSON(res)
		}
		fmt.Printf("Imported %d chapters, %d scenes, %d notes, %d edges into %s\n",
			res.Chapters, res.Scenes, res.Notes, res.Edges, args[1])
		return nil
	},
}

var exportCmd = &cobra.Command{
	Use:   "export",
	Short: "Export manuscript or Story Bible",
}

var exportMarkdownCmd = &cobra.Command{
	Use:   "markdown <out-file>",
	Short: "Export the manuscript as Markdown",
	Args:  cobra.ExactArgs(1),
	RunE: func(_ *cobra.Command, args []string) error {
		proj, err := openProj()
		if err != nil {
			return err
		}
		words, err := interop.ExportMarkdown(proj, args[0])
		if err != nil {
			return err
		}
		fmt.Printf("Exported %d words to %s\n", words, args[0])
		return nil
	},
}

var exportBibleCmd = &cobra.Command{
	Use:   "bible <out-file>",
	Short: "Export the Story Bible compendium as Markdown",
	Args:  cobra.ExactArgs(1),
	RunE: func(_ *cobra.Command, args []string) error {
		proj, err := openProj()
		if err != nil {
			return err
		}
		if err := interop.ExportBibleCompendium(proj, args[0]); err != nil {
			return err
		}
		fmt.Printf("Exported Story Bible to %s\n", args[0])
		return nil
	},
}

var auditCmd = &cobra.Command{
	Use:   "audit",
	Short: "Audit link hygiene, uncarded proper nouns, meta-card leaks, and orphan cards",
	RunE: func(_ *cobra.Command, _ []string) error {
		proj, err := openProj()
		if err != nil {
			return err
		}
		g, err := bible.LoadGraph(proj)
		if err != nil {
			return err
		}
		chs, err := proj.LoadAllChapters()
		if err != nil {
			return err
		}
		issues := linker.AuditManuscriptHygiene(g, chs, defaultAuditMinMention)
		orphans := bible.OrphanNotes(g)
		if flagJSON {
			return printJSON(map[string]any{"issues": issues, "orphans": orphans})
		}
		fmt.Printf("Audit: %d hygiene issue(s), %d orphan note(s)\n", len(issues), len(orphans))
		for _, is := range issues {
			fmt.Printf("- [%s] %s: %q\n", is.Kind, is.Location, is.Surface)
		}
		return nil
	},
}

var mcpPolicy string

var mcpCmd = &cobra.Command{
	Use:   "mcp",
	Short: "Run the stdio MCP server for the novel project",
	RunE: func(cmd *cobra.Command, _ []string) error {
		srv, err := novelmcp.NewServer(flagProject, Version, core.WritePolicy(mcpPolicy))
		if err != nil {
			return err
		}
		fmt.Fprintf(os.Stderr, "novel-mcp serving %s (policy=%s)\n", flagProject, mcpPolicy)
		return srv.RunStdio(cmd.Context())
	},
}

func init() {
	assetLinkCmd.Flags().StringVar(&assetTarget, "target", "", "Target note ID or scene ID")
	assetLinkCmd.Flags().
		StringVar(&assetSlot, "slot", "portrait", "Asset slot: portrait|turnaround|location_plate|scene_illustration|moodboard|cover")
	assetLinkCmd.Flags().StringVar(&assetPrompt, "prompt", "", "Generation prompt used")
	assetLinkCmd.Flags().BoolVar(&assetCopy, "copy", true, "Copy media file into project assets/")
	assetPromptCmd.Flags().StringVar(&assetSlot, "slot", "portrait", "Target asset slot")
	assetPromptCmd.Flags().StringVar(&assetExtra, "extra", "", "Extra prompt instructions")
	assetCmd.AddCommand(assetLinkCmd, assetPromptCmd)

	vizGraphCmd.Flags().StringVar(&vizFormat, "format", "dot", "Output format: dot or mermaid")
	vizGraphCmd.Flags().StringSliceVar(&vizTypes, "types", nil, "Filter node archetypes")
	vizGraphCmd.Flags().StringSliceVar(&vizEdges, "edges", nil, "Filter edge categories")
	vizGraphCmd.Flags().StringVar(&vizCenter, "center", "", "Center node for k-hop ego graph")
	vizGraphCmd.Flags().IntVar(&vizDepth, "depth", defaultVizDepth, "Ego graph hop depth")
	vizGraphCmd.Flags().StringVar(&vizClusterBy, "cluster-by", "none", "Cluster mode: none or type")
	vizCmd.AddCommand(vizGraphCmd, vizMatrixCmd, vizSetupsCmd)

	importCmd.AddCommand(importMondoCmd)
	exportCmd.AddCommand(exportMarkdownCmd, exportBibleCmd)

	mcpCmd.Flags().StringVar(&mcpPolicy, "policy", "", "Write policy override: ask|comment-only|autonomous")

	rootCmd.AddCommand(assetCmd, vizCmd, importCmd, exportCmd, auditCmd, mcpCmd)
}
