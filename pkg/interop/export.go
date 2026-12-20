package interop

import (
	"errors"
	"fmt"
	"strings"

	"github.com/darkliquid/novel/pkg/bible"
	"github.com/darkliquid/novel/pkg/core"
	"github.com/darkliquid/novel/pkg/storage"
)

const exportFilePerm = 0o600

// MarkdownExportOptions configures Markdown manuscript export.
type MarkdownExportOptions struct {
	ExcludeMatter bool
}

// ExportMarkdown renders the full manuscript as a clean Markdown document.
func ExportMarkdown(proj *storage.Project, outPath string) (int, error) {
	return ExportMarkdownWithOptions(proj, outPath, MarkdownExportOptions{})
}

// ExportMarkdownWithOptions renders the full manuscript as a clean Markdown document,
// optionally omitting front/back matter and per-chapter epigraphs.
func ExportMarkdownWithOptions(proj *storage.Project, outPath string, opts MarkdownExportOptions) (int, error) {
	if proj == nil {
		return 0, errors.New("interop: nil project")
	}
	chapters, err := proj.LoadAllChapters()
	if err != nil {
		return 0, err
	}
	var front, back []core.MatterSection
	if !opts.ExcludeMatter {
		front, back, err = proj.LoadAllMatter()
		if err != nil {
			return 0, err
		}
	}

	var sb strings.Builder
	fmt.Fprintf(&sb, "# %s\n\n", proj.Manifest.Title)
	if proj.Manifest.Author != "" {
		fmt.Fprintf(&sb, "*by %s*\n\n", proj.Manifest.Author)
	}
	for _, sec := range front {
		format := resolveProseFormatForPath(proj.MatterPath(sec.ID), proj.ProseFormat())
		if err := writeMarkdownMatterSection(&sb, sec, format); err != nil {
			return 0, err
		}
	}

	words := 0
	for _, ch := range chapters {
		fmt.Fprintf(&sb, "## %s\n\n", ch.Title)
		if !opts.ExcludeMatter && ch.Epigraph != nil {
			writeMarkdownChapterEpigraph(&sb, ch.Epigraph)
		}
		format := resolveProseFormatForPath(proj.ChapterPath(ch.ID), proj.ProseFormat())
		md, mErr := proseToMarkdown(ch.RawContent, format)
		if mErr != nil {
			return 0, mErr
		}
		sb.WriteString(md)
		sb.WriteString("\n\n")
		words += ch.WordCount
	}

	for _, sec := range back {
		format := resolveProseFormatForPath(proj.MatterPath(sec.ID), proj.ProseFormat())
		if err := writeMarkdownMatterSection(&sb, sec, format); err != nil {
			return 0, err
		}
	}
	if err := storage.WriteFileAtomic(outPath, []byte(sb.String()), exportFilePerm); err != nil {
		return 0, err
	}
	return words, nil
}

// ExportBibleCompendium renders all Story Bible notes and edges into Markdown.
func ExportBibleCompendium(proj *storage.Project, outPath string) error {
	g, err := bible.LoadGraph(proj)
	if err != nil {
		return err
	}
	var sb strings.Builder
	fmt.Fprintf(&sb, "# Story Bible — %s\n\n", proj.Manifest.Title)
	for _, nt := range core.AllNoteTypes {
		notes := bible.ListNotes(g, nt)
		if len(notes) == 0 {
			continue
		}
		fmt.Fprintf(&sb, "## %ss\n\n", strings.Title(string(nt))) //nolint:staticcheck // simple heading capitalization
		for _, n := range notes {
			fmt.Fprintf(&sb, "### %s (`%s`)\n\n", n.Title, n.ID)
			if len(n.Aliases) > 0 {
				fmt.Fprintf(&sb, "- **Aliases:** %s\n", strings.Join(n.Aliases, ", "))
			}
			for k, v := range n.Fields {
				fmt.Fprintf(&sb, "- **%s:** %s\n", k, v)
			}
			if n.Body != "" {
				sb.WriteString("\n" + n.Body + "\n")
			}
			sb.WriteString("\n")
		}
	}
	if len(g.Edges) > 0 {
		sb.WriteString("## Relationships & Wires\n\n")
		for _, e := range g.Edges {
			fmt.Fprintf(&sb, "- `%s` -> `%s` (%s): %s\n", e.From, e.To, e.Category, e.Label)
		}
	}
	return storage.WriteFileAtomic(outPath, []byte(sb.String()), exportFilePerm)
}
