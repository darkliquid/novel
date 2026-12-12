package commands

import (
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"github.com/darkliquid/novel/pkg/attribution"
	"github.com/darkliquid/novel/pkg/bible"
	"github.com/darkliquid/novel/pkg/core"
	"github.com/darkliquid/novel/pkg/interop"
	"github.com/darkliquid/novel/pkg/outline"
	"github.com/darkliquid/novel/pkg/storage"
)

const (
	linkArgsCount            = 2
	defaultDeriveMinMentions = 2
	noteAliasFilePerm        = 0o640
)

var noteCmd = &cobra.Command{
	Use:   "note",
	Short: "Manage Story Bible notes (list, get, upsert, delete)",
}

var (
	noteTypeFilter string
	noteID         string
	noteType       string
	noteTitle      string
	noteAliases    []string
	noteBody       string
	noteBodyFile   string
	noteAuthor     string
	noteIsAI       bool
)

var noteListCmd = &cobra.Command{
	Use:   subcmdList,
	Short: "List Story Bible notes",
	RunE: func(_ *cobra.Command, _ []string) error {
		proj, err := openProj()
		if err != nil {
			return err
		}
		g, err := bible.LoadGraph(proj)
		if err != nil {
			return err
		}
		notes := bible.ListNotes(g, core.NoteType(noteTypeFilter))
		if flagJSON {
			return printJSON(notes)
		}
		for _, n := range notes {
			fmt.Printf("- [%s] %s (`%s`)\n", n.Type, n.Title, n.ID)
		}
		return nil
	},
}

var noteUpsertCmd = &cobra.Command{
	Use:   "upsert",
	Short: "Create or update a Story Bible note",
	RunE: func(_ *cobra.Command, _ []string) error {
		proj, err := openProj()
		if err != nil {
			return err
		}
		g, err := bible.LoadGraph(proj)
		if err != nil {
			return err
		}
		body := noteBody
		if noteBodyFile != "" {
			raw, rErr := os.ReadFile(noteBodyFile)
			if rErr != nil {
				return rErr
			}
			body = string(raw)
		}
		var prevBody string
		if noteID != "" {
			if existing, ok := bible.ResolveNote(g, noteID); ok {
				prevBody = existing.Body
			}
		}
		saved, err := bible.UpsertNote(proj, g, core.Note{
			ID:      noteID,
			Type:    core.NoteType(noteType),
			Title:   noteTitle,
			Aliases: noteAliases,
			Body:    body,
		})
		if err != nil {
			return err
		}
		if noteIsAI || noteAuthor != "" {
			mode := attribution.ModeHuman
			actor := "cli"
			if noteIsAI {
				mode = attribution.ModeAI
				actor = "cli-agent"
			}
			_, _ = attribution.RecordDiff(
				proj, attribution.NoteTargetID(saved.ID), prevBody, attribution.NotePlainText(saved),
				noteAuthor, actor, mode,
			)
		}
		if flagJSON {
			return printJSON(saved)
		}
		fmt.Printf("Saved %s note %q (%s)\n", saved.Type, saved.Title, saved.ID)
		return nil
	},
}

var noteAliasCmd = &cobra.Command{
	Use:   "alias",
	Short: "Add or remove aliases on a Story Bible note (YAML-safe)",
}

var noteAliasRemoveCmd = &cobra.Command{
	Use:   "remove <note-id> <alias> [alias...]",
	Short: "Remove one or more aliases from a Story Bible note",
	Args:  cobra.MinimumNArgs(linkArgsCount),
	RunE: func(_ *cobra.Command, args []string) error {
		return runNoteAliasEdit(args[0], args[1:], true)
	},
}

var noteAliasAddCmd = &cobra.Command{
	Use:   "add <note-id> <alias> [alias...]",
	Short: "Add one or more aliases to a Story Bible note",
	Args:  cobra.MinimumNArgs(linkArgsCount),
	RunE: func(_ *cobra.Command, args []string) error {
		return runNoteAliasEdit(args[0], args[1:], false)
	},
}

func runNoteAliasEdit(idOrTitle string, aliases []string, remove bool) error {
	proj, err := openProj()
	if err != nil {
		return err
	}
	g, err := bible.LoadGraph(proj)
	if err != nil {
		return err
	}
	note, ok := bible.ResolveNote(g, idOrTitle)
	if !ok {
		return fmt.Errorf("note %q not found", idOrTitle)
	}
	note.Aliases = applyNoteAliasUpdate(note.Aliases, aliases, remove)
	if err := persistNoteAliases(proj, g, note); err != nil {
		return err
	}
	if flagJSON {
		return printJSON(note)
	}
	fmt.Printf("Updated aliases for %q (%s): %v\n", note.Title, note.ID, note.Aliases)
	return nil
}

func applyNoteAliasUpdate(existing, aliases []string, remove bool) []string {
	if remove {
		targets := make(map[string]bool, len(aliases))
		for _, a := range aliases {
			if t := strings.ToLower(strings.TrimSpace(a)); t != "" {
				targets[t] = true
			}
		}
		kept := make([]string, 0, len(existing))
		for _, cur := range existing {
			if !targets[strings.ToLower(strings.TrimSpace(cur))] {
				kept = append(kept, cur)
			}
		}
		return kept
	}
	seen := make(map[string]bool, len(existing))
	out := make([]string, 0, len(existing)+len(aliases))
	for _, cur := range existing {
		seen[strings.ToLower(strings.TrimSpace(cur))] = true
		out = append(out, cur)
	}
	for _, a := range aliases {
		trimmed := strings.TrimSpace(a)
		low := strings.ToLower(trimmed)
		if trimmed == "" || seen[low] {
			continue
		}
		seen[low] = true
		out = append(out, trimmed)
	}
	return out
}

func persistNoteAliases(proj *storage.Project, g *bible.Graph, note core.Note) error {
	if note.FilePath != "" {
		raw, err := storage.RenderNoteMarkdown(note)
		if err != nil {
			return err
		}
		return storage.WriteFileAtomic(note.FilePath, raw, noteAliasFilePerm)
	}
	_, err := bible.UpsertNote(proj, g, note)
	return err
}

var (
	deriveMinMentions    int
	deriveLinkProse      bool
	derivePopulateSheets bool
	deriveUseNER         bool
)

var noteDeriveCmd = &cobra.Command{
	Use:   "derive",
	Short: "Derive Story Bible notes, aliases, co-occurrence edges, and optional prose links from existing chapters",
	RunE: func(_ *cobra.Command, _ []string) error {
		proj, err := openProj()
		if err != nil {
			return err
		}
		res, err := interop.DeriveBibleAndLinks(proj, interop.DeriveOptions{
			MinMentions:    deriveMinMentions,
			AutoLinkProse:  deriveLinkProse,
			PopulateSheets: derivePopulateSheets,
			UseNER:         deriveUseNER,
		})
		if err != nil {
			return err
		}
		if flagJSON {
			return printJSON(res)
		}
		fmt.Printf("Derived %d new note(s), %d edge(s), %d updated scene sheet(s)\n",
			res.NotesCreated, res.EdgesCreated, res.ScenesUpdated)
		for _, ent := range res.Entities {
			fmt.Printf("- [%s] %s (id=%s, mentions=%d, first_scene=%d)\n",
				ent.Type, ent.Title, ent.ID, ent.Mentions, ent.FirstScene)
		}
		return nil
	},
}

var linkCmd = &cobra.Command{
	Use:   "link <from> <to>",
	Short: "Link two Story Bible notes or scenes",
	Args:  cobra.ExactArgs(linkArgsCount),
	RunE: func(_ *cobra.Command, args []string) error {
		proj, err := openProj()
		if err != nil {
			return err
		}
		g, err := bible.LoadGraph(proj)
		if err != nil {
			return err
		}
		edge, err := bible.AddOrUpdateEdge(proj, g, core.Edge{
			From:     args[0],
			To:       args[1],
			Category: core.EdgeCategory(linkCat),
			Label:    linkLabel,
		})
		if err != nil {
			return err
		}
		if flagJSON {
			return printJSON(edge)
		}
		fmt.Printf("Linked %s -> %s (%s: %s)\n", edge.From, edge.To, edge.Category, edge.Label)
		return nil
	},
}

var (
	linkCat   string
	linkLabel string
)

var outlineCmd = &cobra.Command{
	Use:   "outline",
	Short: "Manage multi-framework outlines (templates, init, assign, audit)",
}

var outlineTemplatesCmd = &cobra.Command{
	Use:   "templates",
	Short: "List supported outline frameworks",
	RunE: func(_ *cobra.Command, _ []string) error {
		tpls := outline.Templates()
		if flagJSON {
			return printJSON(tpls)
		}
		for id, t := range tpls {
			fmt.Printf("- %-15s %s (%d beats)\n", id, t.Name, len(t.Beats))
		}
		return nil
	},
}

var outlineInitPremise string

var outlineInitCmd = &cobra.Command{
	Use:   "init <framework>",
	Short: "Initialize an outline projection",
	Args:  cobra.ExactArgs(1),
	RunE: func(_ *cobra.Command, args []string) error {
		proj, err := openProj()
		if err != nil {
			return err
		}
		out, err := outline.InitOutline(proj, args[0], outlineInitPremise)
		if err != nil {
			return err
		}
		if flagJSON {
			return printJSON(out)
		}
		fmt.Printf("Initialized outline %q (%d beats)\n", out.Framework, len(out.Assignments))
		return nil
	},
}

var outlineAuditCmd = &cobra.Command{
	Use:   "audit [framework]",
	Short: "Audit scene word proportions against an outline framework",
	Args:  cobra.MaximumNArgs(1),
	RunE: func(_ *cobra.Command, args []string) error {
		proj, err := openProj()
		if err != nil {
			return err
		}
		fw := ""
		if len(args) > 0 {
			fw = args[0]
		}
		rep, err := outline.Audit(proj, fw)
		if err != nil {
			return err
		}
		if flagJSON {
			return printJSON(rep)
		}
		fmt.Printf(
			"# Outline Audit (%s) — %d total words (%d unplaced scenes)\n",
			rep.Framework,
			rep.TotalWords,
			rep.UnplacedCount,
		)
		for _, b := range rep.Beats {
			fmt.Printf("- %-28s %2d scenes | %5d words (%5.1f%%, target %.0f-%.0f%%)\n",
				b.Name, b.SceneCount, b.Words, b.ActualSharePct, b.TargetStartPct, b.TargetEndPct)
		}
		return nil
	},
}

func init() {
	noteListCmd.Flags().StringVar(&noteTypeFilter, "type", "", "Filter by archetype")
	noteUpsertCmd.Flags().StringVar(&noteID, "id", "", "Note ID")
	noteUpsertCmd.Flags().StringVar(&noteType, "type", "idea", "Note archetype")
	noteUpsertCmd.Flags().StringVar(&noteTitle, "title", "", "Note title")
	noteUpsertCmd.Flags().StringSliceVar(&noteAliases, "alias", nil, "Alias (repeatable)")
	noteUpsertCmd.Flags().StringVar(&noteBody, "body", "", "Note body text")
	noteUpsertCmd.Flags().StringVar(&noteBodyFile, "body-file", "", "Read note body from file")
	noteUpsertCmd.Flags().StringVar(&noteAuthor, "author", "", "Author name for attribution tracking")
	noteUpsertCmd.Flags().BoolVar(&noteIsAI, "ai", false, "Mark newly written note sentences as AI-contributed")
	_ = noteUpsertCmd.MarkFlagRequired("title")
	noteDeriveCmd.Flags().
		IntVar(&deriveMinMentions, "min-mentions", defaultDeriveMinMentions, "Minimum mentions to create a Bible note")
	noteDeriveCmd.Flags().
		BoolVar(&deriveLinkProse, "link-prose", false, "Wrap first mention per scene with <span data-entity=...>")
	noteDeriveCmd.Flags().
		BoolVar(&derivePopulateSheets, "populate-sheets", true, "Populate derived cast, POV, and location on scene sheets")
	noteDeriveCmd.Flags().
		BoolVar(&deriveUseNER, "ner", false, "Use pure-Go NER to assist entity discovery and archetype classification")
	noteAliasCmd.AddCommand(noteAliasAddCmd, noteAliasRemoveCmd)
	noteCmd.AddCommand(noteListCmd, noteUpsertCmd, noteDeriveCmd, noteAliasCmd)

	linkCmd.Flags().StringVar(&linkCat, "category", "relationship", "Edge category")
	linkCmd.Flags().StringVar(&linkLabel, "label", "", "Edge label")

	outlineInitCmd.Flags().StringVar(&outlineInitPremise, "premise", "", "One-sentence premise")
	outlineCmd.AddCommand(outlineTemplatesCmd, outlineInitCmd, outlineAuditCmd)

	rootCmd.AddCommand(noteCmd, linkCmd, outlineCmd)
}
