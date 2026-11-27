package viz

import (
	"fmt"
	"slices"
	"strings"

	"github.com/darkliquid/novel-mcp/pkg/bible"
	"github.com/darkliquid/novel-mcp/pkg/core"
	"github.com/darkliquid/novel-mcp/pkg/linker"
	"github.com/darkliquid/novel-mcp/pkg/storage"
)

// FormatPresenceMatrix builds a Markdown table showing character appearances
// across chapters.
func FormatPresenceMatrix(proj *storage.Project) (string, error) {
	chapters, err := proj.LoadAllChapters()
	if err != nil {
		return "", err
	}
	g, err := bible.LoadGraph(proj)
	if err != nil {
		return "", err
	}
	chars := bible.ListNotes(g, core.NoteTypeCharacter)
	if len(chars) == 0 || len(chapters) == 0 {
		return "No character notes or chapters to display.\n", nil
	}
	gz := linker.NewGazetteer(g)

	counts := make(map[string]map[string]int, len(chapters))
	for _, ch := range chapters {
		counts[ch.ID] = countChapterCharacters(proj, ch, gz)
	}

	var sb strings.Builder
	sb.WriteString("| Chapter | Words |")
	for _, c := range chars {
		fmt.Fprintf(&sb, " %s |", c.Title)
	}
	sb.WriteString("\n| :--- | ---: |")
	for range chars {
		sb.WriteString(" ---: |")
	}
	sb.WriteString("\n")

	for _, ch := range chapters {
		fmt.Fprintf(&sb, "| %d. %s | %d |", ch.Number, ch.Title, ch.WordCount)
		for _, c := range chars {
			n := counts[ch.ID][c.ID]
			if n == 0 {
				sb.WriteString(" · |")
			} else {
				fmt.Fprintf(&sb, " %d |", n)
			}
		}
		sb.WriteString("\n")
	}
	return sb.String(), nil
}

func countChapterCharacters(proj *storage.Project, ch core.Chapter, gz *linker.Gazetteer) map[string]int {
	counts := make(map[string]int)
	sheets, _ := proj.LoadSceneSheets(ch.ID)
	sheetMap := make(map[int]core.SceneSheet, len(sheets))
	for _, sh := range sheets {
		sheetMap[sh.SceneInChap] = sh
	}
	for _, sc := range ch.Scenes {
		sh := sheetMap[sc.SceneInChap]
		cast := slices.Clone(sh.CastIDs)
		if sh.POV != "" {
			cast = append(cast, sh.POV)
		}
		for _, p := range sc.Paragraphs {
			for _, m := range gz.ScanParagraph(p, cast) {
				if m.NoteType == core.NoteTypeCharacter {
					counts[m.EntityID]++
				}
			}
		}
	}
	return counts
}

// GenerateSetupPayoffDOT emits a DOT graph of setup->payoff scene links.
func GenerateSetupPayoffDOT(proj *storage.Project, g *bible.Graph) (string, error) {
	chapters, err := proj.LoadAllChapters()
	if err != nil {
		return "", err
	}
	sceneLabels := make(map[string]string)
	for _, ch := range chapters {
		for _, sc := range ch.Scenes {
			title := sc.Title
			if title == "" {
				title = fmt.Sprintf("Scene %d", sc.GlobalNum)
			}
			sceneLabels[sc.ID] = fmt.Sprintf("#%d %s", sc.GlobalNum, title)
		}
	}

	var sb strings.Builder
	sb.WriteString(
		"digraph SetupPayoff {\n  rankdir=LR;\n  node [shape=box, style=filled, fillcolor=\"#ede9fe\", fontname=\"Helvetica\"];\n",
	)
	for _, e := range g.Edges {
		if e.Category != core.EdgeSetupPayoff {
			continue
		}
		fromL := sceneLabels[e.From]
		if fromL == "" {
			fromL = e.From
		}
		toL := sceneLabels[e.To]
		if toL == "" {
			toL = e.To
		}
		fmt.Fprintf(&sb, "  %q -> %q [label=%q, color=\"#7c3aed\"];\n", fromL, toL, e.Label)
	}
	sb.WriteString("}\n")
	return sb.String(), nil
}
