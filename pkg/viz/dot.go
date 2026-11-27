package viz

import (
	"fmt"
	"slices"
	"strings"

	"github.com/darkliquid/novel-mcp/pkg/bible"
	"github.com/darkliquid/novel-mcp/pkg/core"
)

// GraphOptions configures filtering, clustering, and styling of graph exports.
type GraphOptions struct {
	NodeTypes      []core.NoteType
	EdgeCategories []core.EdgeCategory
	CenterID       string
	Depth          int
	ChapterFilter  int
	ClusterBy      string // none | type
	IncludeImages  bool
}

// GenerateDOT renders a filtered Story Bible graph in Graphviz DOT format.
func GenerateDOT(g *bible.Graph, opts GraphOptions) (string, error) {
	sub, err := bible.Subgraph(g, bible.SubgraphFilter{
		NodeTypes:      opts.NodeTypes,
		EdgeCategories: opts.EdgeCategories,
		CenterID:       opts.CenterID,
		Depth:          opts.Depth,
		ChapterFilter:  opts.ChapterFilter,
	})
	if err != nil {
		return "", err
	}

	var sb strings.Builder
	sb.WriteString("digraph StoryBible {\n")
	sb.WriteString("  rankdir=LR;\n")
	sb.WriteString("  node [fontname=\"Helvetica\", fontsize=10, style=filled];\n")
	sb.WriteString("  edge [fontname=\"Helvetica\", fontsize=9];\n\n")

	notes := bible.ListNotes(sub, "")
	if opts.ClusterBy == "type" {
		byType := make(map[core.NoteType][]core.Note)
		for _, n := range notes {
			byType[n.Type] = append(byType[n.Type], n)
		}
		for _, nt := range core.AllNoteTypes {
			list := byType[nt]
			if len(list) == 0 {
				continue
			}
			fmt.Fprintf(&sb, "  subgraph cluster_%s {\n", nt)
			fmt.Fprintf(&sb, "    label=%q;\n", strings.ToUpper(string(nt)))
			sb.WriteString("    style=dashed; color=\"#94a3b8\";\n")
			for _, n := range list {
				writeDOTNode(&sb, "    ", n, opts.IncludeImages)
			}
			sb.WriteString("  }\n")
		}
	} else {
		for _, n := range notes {
			writeDOTNode(&sb, "  ", n, opts.IncludeImages)
		}
	}

	sb.WriteString("\n")
	edges := slices.Clone(sub.Edges)
	slices.SortFunc(edges, func(a, b core.Edge) int {
		if a.From != b.From {
			return strings.Compare(a.From, b.From)
		}
		return strings.Compare(a.To, b.To)
	})
	for _, e := range edges {
		style, color := edgeStyle(e.Category)
		label := e.Label
		if label == "" {
			label = string(e.Category)
		}
		fmt.Fprintf(&sb, "  %q -> %q [label=%q, style=%s, color=%q];\n",
			e.From, e.To, label, style, color)
	}
	sb.WriteString("}\n")
	return sb.String(), nil
}

// GenerateMermaid renders a filtered Story Bible graph in Mermaid flowchart syntax.
func GenerateMermaid(g *bible.Graph, opts GraphOptions) (string, error) {
	sub, err := bible.Subgraph(g, bible.SubgraphFilter{
		NodeTypes:      opts.NodeTypes,
		EdgeCategories: opts.EdgeCategories,
		CenterID:       opts.CenterID,
		Depth:          opts.Depth,
		ChapterFilter:  opts.ChapterFilter,
	})
	if err != nil {
		return "", err
	}

	var sb strings.Builder
	sb.WriteString("flowchart LR\n")
	for _, n := range bible.ListNotes(sub, "") {
		safeID := mermaidID(n.ID)
		label := strings.ReplaceAll(n.Title, `"`, `'`)
		fmt.Fprintf(&sb, "  %s[%q]\n", safeID, fmt.Sprintf("%s (%s)", label, n.Type))
	}
	for _, e := range sub.Edges {
		label := e.Label
		if label == "" {
			label = string(e.Category)
		}
		label = strings.ReplaceAll(label, `"`, `'`)
		fmt.Fprintf(&sb, "  %s -->|%q| %s\n", mermaidID(e.From), label, mermaidID(e.To))
	}
	return sb.String(), nil
}

func writeDOTNode(sb *strings.Builder, indent string, n core.Note, includeImg bool) {
	shape, fill := nodeStyle(n.Type)
	label := n.Title
	if includeImg && len(n.Assets) > 0 {
		label += fmt.Sprintf("\\n[%d asset(s)]", len(n.Assets))
	}
	fmt.Fprintf(sb, "%s%q [label=%q, shape=%s, fillcolor=%q];\n",
		indent, n.ID, label, shape, fill)
}

func nodeStyle(t core.NoteType) (string, string) {
	switch t {
	case core.NoteTypeCharacter:
		return "box", "#dbeafe"
	case core.NoteTypeLocation:
		return "house", "#dcfce7"
	case core.NoteTypeFaction:
		return "hexagon", "#fae8ff"
	case core.NoteTypeObject:
		return "diamond", "#fef3c7"
	case core.NoteTypeEvent:
		return "component", "#ffedd5"
	case core.NoteTypeSecret:
		return "note", "#fee2e2"
	case core.NoteTypeRule:
		return "tab", "#e2e8f0"
	default:
		return "ellipse", "#f1f5f9"
	}
}

func edgeStyle(c core.EdgeCategory) (string, string) {
	switch c {
	case core.EdgeConflict:
		return "dashed", "#dc2626"
	case core.EdgeSetupPayoff:
		return "bold", "#7c3aed"
	case core.EdgeCausal:
		return "solid", "#0284c7"
	case core.EdgeMembership:
		return "dotted", "#059669"
	default:
		return "solid", "#475569"
	}
}

func mermaidID(s string) string {
	var sb strings.Builder
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' {
			sb.WriteRune(r)
		} else {
			sb.WriteByte('_')
		}
	}
	return sb.String()
}
