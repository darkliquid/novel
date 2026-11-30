package commands

import (
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"github.com/darkliquid/novel/pkg/assets"
	"github.com/darkliquid/novel/pkg/bible"
	"github.com/darkliquid/novel/pkg/core"
	"github.com/darkliquid/novel/pkg/interop"
	"github.com/darkliquid/novel/pkg/linker"
	novelmcp "github.com/darkliquid/novel/pkg/mcp"
	"github.com/darkliquid/novel/pkg/series"
	"github.com/darkliquid/novel/pkg/viz"
)

const (
	twoArgs                = 2
	defaultVizDepth        = 2
	defaultAuditMinMention = 3
	defaultImportMinMent   = 2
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

var (
	importTitle       string
	importAuthor      string
	importDeriveBible bool
	importMinMentions int
	importLinkProse   bool
	importPopulateSh  bool
	importSeriesDir   string
	importBookNum     int
)

func maybeAttachImportedBook(dstDir string) error {
	if strings.TrimSpace(importSeriesDir) == "" {
		return nil
	}
	sr, err := series.OpenSeries(importSeriesDir)
	if err != nil {
		return err
	}
	_, _, _, err = sr.AttachBook(dstDir, importBookNum, importDeriveBible)
	return err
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
		if err := maybeAttachImportedBook(args[1]); err != nil {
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

var importMarkdownCmd = &cobra.Command{
	Use:   "markdown <src-file.md> <dst-dir>",
	Short: "Import a monolithic Markdown manuscript and optionally derive its Story Bible",
	Args:  cobra.ExactArgs(twoArgs),
	RunE: func(_ *cobra.Command, args []string) error {
		_, res, err := interop.ImportMarkdownFile(args[0], args[1], interop.ImportOptions{
			Title:          importTitle,
			Author:         importAuthor,
			DeriveBible:    importDeriveBible,
			MinMentions:    importMinMentions,
			AutoLinkProse:  importLinkProse,
			PopulateSheets: importPopulateSh,
		})
		if err != nil {
			return err
		}
		if err := maybeAttachImportedBook(args[1]); err != nil {
			return err
		}
		if flagJSON {
			return printJSON(res)
		}
		fmt.Printf("Imported Markdown: %d chapters, %d scenes, %d derived notes, %d derived edges into %s\n",
			res.Chapters, res.Scenes, res.Notes, res.Edges, args[1])
		return nil
	},
}

var importEPUBCmd = &cobra.Command{
	Use:   "epub <src-file.epub> <dst-dir>",
	Short: "Import an EPUB into a NEO-compatible project and optionally derive its Story Bible",
	Args:  cobra.ExactArgs(twoArgs),
	RunE: func(_ *cobra.Command, args []string) error {
		_, res, err := interop.ImportEPUB(args[0], args[1], interop.ImportOptions{
			Title:          importTitle,
			Author:         importAuthor,
			DeriveBible:    importDeriveBible,
			MinMentions:    importMinMentions,
			AutoLinkProse:  importLinkProse,
			PopulateSheets: importPopulateSh,
		})
		if err != nil {
			return err
		}
		if err := maybeAttachImportedBook(args[1]); err != nil {
			return err
		}
		if flagJSON {
			return printJSON(res)
		}
		fmt.Printf("Imported EPUB: %d chapters, %d scenes, %d derived notes, %d derived edges into %s\n",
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

var (
	exportEPUBTitle  string
	exportEPUBAuthor string
	exportEPUBLang   string
)

var exportEPUBCmd = &cobra.Command{
	Use:   "epub <out-file.epub>",
	Short: "Export the manuscript as a clean EPUB for e-readers (such as KOReader)",
	Args:  cobra.ExactArgs(1),
	RunE: func(_ *cobra.Command, args []string) error {
		proj, err := openProj()
		if err != nil {
			return err
		}
		words, err := interop.ExportEPUB(proj, args[0], interop.EPUBExportOptions{
			Title:    exportEPUBTitle,
			Author:   exportEPUBAuthor,
			Language: exportEPUBLang,
		})
		if err != nil {
			return err
		}
		if flagJSON {
			return printJSON(map[string]any{"path": args[0], "words": words})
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

var (
	mcpPolicy string
	mcpAuthor string
)

var mcpCmd = &cobra.Command{
	Use:   "mcp",
	Short: "Run the stdio MCP server for the novel project",
	RunE: func(cmd *cobra.Command, _ []string) error {
		srv, err := novelmcp.NewServer(flagProject, Version, core.WritePolicy(mcpPolicy))
		if err != nil {
			return err
		}
		srv.SetAuthor(mcpAuthor)
		fmt.Fprintf(os.Stderr, "novel mcp serving %s (policy=%s)\n", flagProject, mcpPolicy)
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

	for _, c := range []*cobra.Command{importMarkdownCmd, importEPUBCmd} {
		c.Flags().StringVar(&importTitle, "title", "", "Override book title")
		c.Flags().StringVar(&importAuthor, "author", "", "Override author name")
		c.Flags().BoolVar(&importDeriveBible, "derive-bible", true, "Derive Story Bible nodes and co-occurrence edges")
		c.Flags().
			IntVar(&importMinMentions, "min-mentions", defaultImportMinMent, "Minimum mentions to create a derived Bible note")
		c.Flags().
			BoolVar(&importLinkProse, "link-prose", false, "Insert <span data-entity=...> links on first entity mention per scene")
		c.Flags().
			BoolVar(&importPopulateSh, "populate-sheets", true, "Populate derived cast, POV, and location on scene sheets")
	}
	importCmd.PersistentFlags().
		StringVar(&importSeriesDir, "series", "", "Attach imported book to a series root directory")
	importCmd.PersistentFlags().
		IntVar(&importBookNum, "book-number", 0, "1-based book number when attaching to a series")
	importCmd.AddCommand(importMondoCmd, importMarkdownCmd, importEPUBCmd)
	exportEPUBCmd.Flags().StringVar(&exportEPUBTitle, "title", "", "Override EPUB book title")
	exportEPUBCmd.Flags().StringVar(&exportEPUBAuthor, "author", "", "Override EPUB creator/author")
	exportEPUBCmd.Flags().StringVar(&exportEPUBLang, "lang", "en", "EPUB language code")
	exportCmd.AddCommand(exportMarkdownCmd, exportBibleCmd, exportEPUBCmd)

	mcpCmd.Flags().StringVar(&mcpPolicy, "policy", "", "Write policy override: ask|comment-only|autonomous")
	mcpCmd.Flags().StringVar(&mcpAuthor, "author", "", "Author identity attributed to AI contributions from this agent")

	rootCmd.AddCommand(assetCmd, vizCmd, importCmd, exportCmd, auditCmd, mcpCmd)
}
