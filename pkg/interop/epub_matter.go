package interop

import (
	"fmt"
	stdhtml "html"
	"path/filepath"
	"strings"

	"github.com/darkliquid/novel/pkg/core"
	"github.com/darkliquid/novel/pkg/storage"
)

type epubMatterBundle struct {
	front   []epubChapterFile
	preTOC  []epubChapterFile
	postTOC []epubChapterFile
	back    []epubChapterFile
}

func buildEPUBMatterFiles(proj *storage.Project, prefix, lang string, exclude bool) (epubMatterBundle, error) {
	if exclude || proj == nil {
		return epubMatterBundle{}, nil
	}
	front, back, err := proj.LoadAllMatter()
	if err != nil {
		return epubMatterBundle{}, err
	}

	bundle := epubMatterBundle{
		front: make([]epubChapterFile, 0, len(front)),
		back:  make([]epubChapterFile, 0, len(back)),
	}
	for i, sec := range front {
		num := i + 1
		title := effectiveMatterHeading(sec)
		item := epubChapterFile{
			id:           fmt.Sprintf("%sfm%03d", prefix, num),
			href:         fmt.Sprintf("%sfm-%03d.xhtml", prefix, num),
			title:        title,
			navLabel:     title,
			content:      renderEPUBMatterXHTML(sec, lang),
			includeInTOC: sec.IncludeInTOC,
		}
		bundle.front = append(bundle.front, item)
		if sec.PreTOC {
			bundle.preTOC = append(bundle.preTOC, item)
		} else {
			bundle.postTOC = append(bundle.postTOC, item)
		}
	}

	for i, sec := range back {
		num := i + 1
		title := effectiveMatterHeading(sec)
		bundle.back = append(bundle.back, epubChapterFile{
			id:           fmt.Sprintf("%sbm%03d", prefix, num),
			href:         fmt.Sprintf("%sbm-%03d.xhtml", prefix, num),
			title:        title,
			navLabel:     title,
			content:      renderEPUBMatterXHTML(sec, lang),
			includeInTOC: sec.IncludeInTOC,
		})
	}

	return bundle, nil
}

func effectiveMatterHeading(sec core.MatterSection) string {
	if t := strings.TrimSpace(sec.Title); t != "" {
		return t
	}
	return core.DefaultMatterTitle(sec.Kind)
}

func formatEpigraphAttribution(attr string) string {
	trimmed := strings.TrimSpace(attr)
	if trimmed == "" {
		return ""
	}
	if strings.HasPrefix(trimmed, "—") || strings.HasPrefix(trimmed, "–") || strings.HasPrefix(trimmed, "-") {
		return trimmed
	}
	return "— " + trimmed
}

func renderEPUBMatterXHTML(sec core.MatterSection, lang string) string {
	title := effectiveMatterHeading(sec)
	epubType := core.MatterEPUBType(sec.Placement, sec.Kind)
	sectionClass := "matter matter-" + string(sec.Kind)

	var sb strings.Builder
	sb.WriteString(`<?xml version="1.0" encoding="utf-8"?>` + "\n")
	sb.WriteString(`<!DOCTYPE html>` + "\n")
	fmt.Fprintf(
		&sb,
		`<html xmlns="http://www.w3.org/1999/xhtml" xmlns:epub="http://www.idpf.org/2007/ops" xml:lang="%s" lang="%s">`+"\n",
		stdhtml.EscapeString(lang),
		stdhtml.EscapeString(lang),
	)
	sb.WriteString("<head>\n")
	sb.WriteString(`  <meta charset="utf-8"/>` + "\n")
	fmt.Fprintf(&sb, "  <title>%s</title>\n", stdhtml.EscapeString(title))
	sb.WriteString(`  <link rel="stylesheet" type="text/css" href="style.css"/>` + "\n")
	sb.WriteString("</head>\n<body>\n")
	fmt.Fprintf(
		&sb,
		`<section epub:type="%s" class="%s">`+"\n",
		stdhtml.EscapeString(epubType),
		stdhtml.EscapeString(sectionClass),
	)

	switch sec.Kind {
	case core.MatterCopyright, core.MatterDedication:
		for _, p := range sec.Paragraphs {
			sb.WriteString("  " + renderEPUBParagraph(p, true, false, false) + "\n")
		}
	case core.MatterEpigraph:
		sb.WriteString("  <div class=\"epigraph-block\">\n")
		for _, p := range sec.Paragraphs {
			sb.WriteString("    " + renderEPUBParagraph(p, true, false, false) + "\n")
		}
		if attr := formatEpigraphAttribution(sec.Attribution); attr != "" {
			fmt.Fprintf(&sb, "    <p class=\"epigraph-attr\">%s</p>\n", escapeXMLText(attr))
		}
		sb.WriteString("  </div>\n")
	default:
		fmt.Fprintf(&sb, "  <h1>%s</h1>\n", stdhtml.EscapeString(title))
		if attr := strings.TrimSpace(sec.Attribution); attr != "" {
			fmt.Fprintf(&sb, "  <p class=\"byline\">%s</p>\n", stdhtml.EscapeString(attr))
		}
		for pIdx, p := range sec.Paragraphs {
			sb.WriteString("  " + renderEPUBParagraph(p, pIdx == 0, false, false) + "\n")
		}
	}

	sb.WriteString("</section>\n</body>\n</html>\n")
	return sb.String()
}

func renderEPUBChapterEpigraph(ep *core.ChapterEpigraph) string {
	if ep == nil || strings.TrimSpace(ep.Text) == "" {
		return ""
	}
	paragraphs := splitEpigraphParagraphs(ep.Text)
	if len(paragraphs) == 0 {
		return ""
	}

	var sb strings.Builder
	sb.WriteString(`  <div class="chapter-epigraph" epub:type="epigraph">` + "\n")
	for _, lines := range paragraphs {
		escaped := make([]string, len(lines))
		for i, line := range lines {
			escaped[i] = escapeXMLText(line)
		}
		fmt.Fprintf(&sb, "    <p class=\"epigraph-text\">%s</p>\n", strings.Join(escaped, "<br/>"))
	}
	if attr := formatEpigraphAttribution(ep.Attribution); attr != "" {
		fmt.Fprintf(&sb, "    <p class=\"epigraph-attr\">%s</p>\n", escapeXMLText(attr))
	}
	sb.WriteString("  </div>\n")
	return sb.String()
}

func splitEpigraphParagraphs(raw string) [][]string {
	normalized := strings.ReplaceAll(strings.ReplaceAll(raw, "\r\n", "\n"), "\r", "\n")
	rawLines := strings.Split(normalized, "\n")

	var paragraphs [][]string
	var cur []string
	for _, line := range rawLines {
		if strings.TrimSpace(line) == "" {
			if len(cur) > 0 {
				paragraphs = append(paragraphs, cur)
				cur = nil
			}
			continue
		}
		cur = append(cur, strings.TrimSpace(line))
	}
	if len(cur) > 0 {
		paragraphs = append(paragraphs, cur)
	}
	return paragraphs
}

func epubMatterCSS() string {
	return `.matter-copyright { margin-top: 2em; font-size: 0.85em; line-height: 1.45; }
.matter-copyright p { text-indent: 0; text-align: left; margin: 0 0 0.6em; -webkit-hyphens: none; -epub-hyphens: none; hyphens: none; }
.matter-dedication { margin-top: 25%; text-align: center; font-style: italic; }
.matter-dedication p { text-indent: 0; text-align: center; margin: 0 0 0.8em; }
.matter-epigraph { margin: 20% 10% 0; }
.epigraph-block { font-style: italic; }
.epigraph-block p { text-indent: 0; text-align: left; margin: 0 0 0.6em; }
.epigraph-block p.epigraph-attr, .epigraph-attr { text-indent: 0; text-align: right; font-style: normal; margin-top: 0.8em; font-size: 0.9em; }
.matter p.byline { text-indent: 0; text-align: center; font-style: italic; margin: -1em 0 2em; font-size: 0.95em; }
.chapter-epigraph { margin: 0 10% 2em; font-style: italic; font-size: 0.92em; }
.chapter-epigraph .epigraph-text { text-indent: 0; text-align: left; margin: 0 0 0.5em; }
.chapter-epigraph .epigraph-attr { text-indent: 0; text-align: right; font-style: normal; margin: 0.4em 0 0; font-size: 0.92em; }
`
}

func writeEPUBLandmarksNav(sb *strings.Builder, cfg epubResolvedConfig, firstChapterHref string) {
	sb.WriteString("<nav epub:type=\"landmarks\" hidden=\"hidden\">\n  <h2>Guide</h2>\n  <ol>\n")
	if cfg.coverHref != "" {
		sb.WriteString("    <li><a epub:type=\"cover\" href=\"cover.xhtml\">Cover</a></li>\n")
	}
	if cfg.includeTitlePage {
		sb.WriteString("    <li><a epub:type=\"titlepage\" href=\"title.xhtml\">Title Page</a></li>\n")
	}
	sb.WriteString("    <li><a epub:type=\"toc\" href=\"nav.xhtml#toc\">Table of Contents</a></li>\n")
	if firstChapterHref != "" {
		fmt.Fprintf(
			sb,
			"    <li><a epub:type=\"bodymatter\" href=\"%s\">Start of Content</a></li>\n",
			stdhtml.EscapeString(firstChapterHref),
		)
	}
	sb.WriteString("  </ol>\n</nav>\n")
}

func collectEPUBTOCEntries(matter epubMatterBundle, chFiles []epubChapterFile) []epubChapterFile {
	out := make([]epubChapterFile, 0, len(matter.preTOC)+len(matter.postTOC)+len(chFiles)+len(matter.back))
	for _, fm := range matter.preTOC {
		if fm.includeInTOC {
			out = append(out, fm)
		}
	}
	for _, fm := range matter.postTOC {
		if fm.includeInTOC {
			out = append(out, fm)
		}
	}
	out = append(out, chFiles...)
	for _, bm := range matter.back {
		if bm.includeInTOC {
			out = append(out, bm)
		}
	}
	return out
}

func resolveProseFormatForPath(filePath string, fallback core.ProseFormat) core.ProseFormat {
	switch strings.ToLower(filepath.Ext(filePath)) {
	case ".md":
		return core.ProseFormatMarkdown
	case ".html":
		return core.ProseFormatNEOHTML
	default:
		return fallback
	}
}

func proseToMarkdown(raw string, format core.ProseFormat) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", nil
	}
	if format == core.ProseFormatMarkdown {
		return trimmed, nil
	}
	md, err := storage.NEOHTMLToMarkdown(raw)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(md), nil
}

func writeMarkdownMatterSection(sb *strings.Builder, sec core.MatterSection, format core.ProseFormat) error {
	title := effectiveMatterHeading(sec)
	fmt.Fprintf(sb, "## %s\n\n", title)
	if sec.Kind != core.MatterEpigraph {
		if attr := strings.TrimSpace(sec.Attribution); attr != "" {
			fmt.Fprintf(sb, "*%s*\n\n", attr)
		}
	}

	body, err := proseToMarkdown(sec.RawContent, format)
	if err != nil {
		return err
	}
	if body != "" {
		sb.WriteString(body)
		sb.WriteString("\n\n")
	}

	if sec.Kind == core.MatterEpigraph {
		if attr := formatEpigraphAttribution(sec.Attribution); attr != "" {
			fmt.Fprintf(sb, "*%s*\n\n", attr)
		}
	}
	return nil
}

func writeMarkdownChapterEpigraph(sb *strings.Builder, ep *core.ChapterEpigraph) {
	if ep == nil || strings.TrimSpace(ep.Text) == "" {
		return
	}
	normalized := strings.ReplaceAll(strings.ReplaceAll(strings.TrimSpace(ep.Text), "\r\n", "\n"), "\r", "\n")
	for line := range strings.SplitSeq(normalized, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			sb.WriteString(">\n")
			continue
		}
		fmt.Fprintf(sb, "> *%s*\n", trimmed)
	}
	if attr := formatEpigraphAttribution(ep.Attribution); attr != "" {
		sb.WriteString(">\n")
		fmt.Fprintf(sb, "> %s\n", attr)
	}
	sb.WriteString("\n")
}
