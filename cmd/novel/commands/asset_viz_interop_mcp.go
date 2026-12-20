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
	"github.com/darkliquid/novel/pkg/nlp"
	"github.com/darkliquid/novel/pkg/series"
	"github.com/darkliquid/novel/pkg/storage"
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
	importUseNER      bool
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
			UseNER:         importUseNER,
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
			UseNER:         importUseNER,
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

var exportMarkdownNoMatter bool

var exportMarkdownCmd = &cobra.Command{
	Use:   "markdown <out-file>",
	Short: "Export the manuscript as Markdown",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		proj, err := openProj()
		if err != nil {
			return err
		}
		words, err := interop.ExportMarkdownWithOptions(proj, args[0], interop.MarkdownExportOptions{
			ExcludeMatter: exportMarkdownNoMatter,
		})
		if err != nil {
			return err
		}
		fmt.Fprintf(cmd.OutOrStdout(), "Exported %d words to %s\n", words, args[0])
		return nil
	},
}

type epubCLIFlags struct {
	title          string
	subtitle       string
	author         string
	series         string
	bookNum        int
	lang           string
	font           string
	fontFile       string
	indent         string
	coverImage     string
	dropCaps       bool
	dialogueIndent bool
	justify        bool
	hyphens        bool
	includeCover   bool
	titlePage      bool
	tocPage        bool
	noMatter       bool
	compositeCover bool
	bookCovers     bool
	omnibus        bool
	books          []string
}

var exportEPUBFlags epubCLIFlags

func registerEPUBExportFlags(cmd *cobra.Command, f *epubCLIFlags, includeSingleBookFlags, includeOmnibusFlags bool) {
	cmd.Flags().StringVar(&f.title, "title", "", "Override EPUB book title")
	cmd.Flags().StringVar(&f.subtitle, "subtitle", "", "Override EPUB subtitle")
	cmd.Flags().StringVar(&f.author, "author", "", "Override EPUB creator/author")
	if includeSingleBookFlags {
		cmd.Flags().StringVar(&f.series, "series", "", "Override EPUB series name")
		cmd.Flags().IntVar(&f.bookNum, "book-number", 0, "Override series book number")
	}
	cmd.Flags().StringVar(&f.lang, "lang", "en", "EPUB language code")
	cmd.Flags().
		StringVar(&f.font, "font", "", "Font preset or CSS stack (serif|georgia|palatino|garamond|literata|sans)")
	cmd.Flags().StringVar(&f.fontFile, "font-file", "", "Optional .ttf/.otf/.woff2 font file to embed")
	cmd.Flags().StringVar(&f.indent, "indent", "", "Paragraph first-line indent (default 1.2em)")
	cmd.Flags().StringVar(&f.coverImage, "cover", "", "Override cover image path")
	cmd.Flags().BoolVar(&f.dropCaps, "drop-caps", true, "Render drop caps on chapter openers")
	cmd.Flags().
		BoolVar(&f.dialogueIndent, "dialogue-indent", true, "Indent opening paragraphs that begin with dialogue")
	cmd.Flags().BoolVar(&f.justify, "justify", true, "Justify body prose")
	cmd.Flags().BoolVar(&f.hyphens, "hyphens", true, "Enable automatic hyphenation")
	cmd.Flags().BoolVar(&f.includeCover, "include-cover", true, "Include cover image and page")
	cmd.Flags().BoolVar(&f.titlePage, "title-page", true, "Include title page")
	cmd.Flags().BoolVar(&f.tocPage, "toc-page", true, "Include table of contents in reading spine")
	cmd.Flags().BoolVar(&f.noMatter, "no-matter", false, "Exclude front/back matter and chapter epigraphs")
	if includeOmnibusFlags {
		cmd.Flags().
			BoolVar(&f.compositeCover, "composite-cover", true, "Auto-build composite cover when --cover is omitted")
		cmd.Flags().BoolVar(&f.bookCovers, "book-covers", true, "Include each book's cover on its omnibus opener page")
	}
}

func buildEPUBConfigFromCLIFlags(cmd *cobra.Command, f *epubCLIFlags) (core.EPUBConfig, string) {
	cfg := core.EPUBConfig{
		Font:       f.font,
		FontFile:   f.fontFile,
		Indent:     f.indent,
		CoverImage: f.coverImage,
	}
	setOptBool := func(flagName string, val bool, dst **bool) {
		if cmd.Flags().Changed(flagName) {
			v := val
			*dst = &v
		}
	}
	setOptBool("drop-caps", f.dropCaps, &cfg.DropCaps)
	setOptBool("dialogue-indent", f.dialogueIndent, &cfg.DialogueIndent)
	setOptBool("justify", f.justify, &cfg.Justify)
	setOptBool("hyphens", f.hyphens, &cfg.Hyphens)
	setOptBool("include-cover", f.includeCover, &cfg.IncludeCover)
	setOptBool("title-page", f.titlePage, &cfg.IncludeTitlePage)
	setOptBool("toc-page", f.tocPage, &cfg.IncludeTOCPage)
	lang := ""
	if cmd.Flags().Changed("lang") {
		lang = f.lang
	}
	return cfg, lang
}

func buildOmnibusOptsFromCLIFlags(
	cmd *cobra.Command,
	f *epubCLIFlags,
	baseCfg core.EPUBConfig,
) interop.OmnibusExportOptions {
	cliCfg, lang := buildEPUBConfigFromCLIFlags(cmd, f)
	merged := storage.MergeEPUBConfig(cliCfg, baseCfg)
	opts := interop.OmnibusExportOptions{
		Title:         f.title,
		Subtitle:      f.subtitle,
		Author:        f.author,
		Series:        f.series,
		Language:      lang,
		CoverImage:    f.coverImage,
		ExcludeMatter: f.noMatter,
		Config:        merged,
	}
	if cmd.Flags().Changed("composite-cover") {
		v := f.compositeCover
		opts.CompositeCover = &v
	}
	if cmd.Flags().Changed("book-covers") {
		v := f.bookCovers
		opts.IncludeBookCovers = &v
	}
	return opts
}

var exportEPUBCmd = &cobra.Command{
	Use:   "epub <out-file.epub>",
	Short: "Export a book (or --books / --omnibus series) as a NEO-styled EPUB",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		if exportEPUBFlags.omnibus {
			sr, err := series.OpenSeries(flagProject)
			if err != nil {
				return err
			}
			return runSeriesOmnibusExport(cmd, sr, args[0], &exportEPUBFlags, nil)
		}
		if len(exportEPUBFlags.books) > 0 {
			books := make([]*storage.Project, 0, len(exportEPUBFlags.books))
			for _, dir := range exportEPUBFlags.books {
				p, err := storage.OpenProject(strings.TrimSpace(dir))
				if err != nil {
					return err
				}
				books = append(books, p)
			}
			opts := buildOmnibusOptsFromCLIFlags(cmd, &exportEPUBFlags, core.EPUBConfig{})
			words, err := interop.ExportOmnibusEPUB(books, args[0], opts)
			if err != nil {
				return err
			}
			if flagJSON {
				return printJSON(map[string]any{jsonKeyPath: args[0], "books": len(books), "words": words})
			}
			fmt.Printf("Exported %d-book omnibus (%d words) to %s\n", len(books), words, args[0])
			return nil
		}

		proj, err := openProj()
		if err != nil {
			return err
		}
		cfg, lang := buildEPUBConfigFromCLIFlags(cmd, &exportEPUBFlags)
		words, err := interop.ExportEPUB(proj, args[0], interop.EPUBExportOptions{
			Title:         exportEPUBFlags.title,
			Subtitle:      exportEPUBFlags.subtitle,
			Author:        exportEPUBFlags.author,
			Series:        exportEPUBFlags.series,
			BookNumber:    exportEPUBFlags.bookNum,
			Language:      lang,
			ExcludeMatter: exportEPUBFlags.noMatter,
			Config:        cfg,
		})
		if err != nil {
			return err
		}
		if flagJSON {
			return printJSON(map[string]any{jsonKeyPath: args[0], "words": words})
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

var auditPOS bool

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
		var issues []linker.HygieneIssue
		if auditPOS {
			issues = linker.AuditManuscriptHygieneWithPOS(g, chs, defaultAuditMinMention, nlp.NewTagger())
		} else {
			issues = linker.AuditManuscriptHygiene(g, chs, defaultAuditMinMention)
		}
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
		c.Flags().
			BoolVar(&importUseNER, "ner", false, "Use pure-Go NER to assist Story Bible derivation")
	}
	importCmd.PersistentFlags().
		StringVar(&importSeriesDir, "series", "", "Attach imported book to a series root directory")
	importCmd.PersistentFlags().
		IntVar(&importBookNum, "book-number", 0, "1-based book number when attaching to a series")
	importCmd.AddCommand(importMondoCmd, importMarkdownCmd, importEPUBCmd)
	exportMarkdownCmd.Flags().
		BoolVar(&exportMarkdownNoMatter, "no-matter", false, "Exclude front/back matter and chapter epigraphs")
	registerEPUBExportFlags(exportEPUBCmd, &exportEPUBFlags, true, true)
	exportEPUBCmd.Flags().
		BoolVar(&exportEPUBFlags.omnibus, "omnibus", false, "Export the linked series as a multi-book omnibus EPUB")
	exportEPUBCmd.Flags().
		StringSliceVar(&exportEPUBFlags.books, "books", nil, "Export specific book directories as an omnibus EPUB")
	exportCmd.AddCommand(exportMarkdownCmd, exportBibleCmd, exportEPUBCmd)

	auditCmd.Flags().BoolVar(
		&auditPOS,
		"pos",
		false,
		"Use pure-Go POS tagging to catch sentence-initial uncarded proper nouns and reduce false positives",
	)

	mcpCmd.Flags().StringVar(&mcpPolicy, "policy", "", "Write policy override: ask|comment-only|autonomous")
	mcpCmd.Flags().StringVar(&mcpAuthor, "author", "", "Author identity attributed to AI contributions from this agent")

	rootCmd.AddCommand(assetCmd, vizCmd, importCmd, exportCmd, auditCmd, mcpCmd)
}
