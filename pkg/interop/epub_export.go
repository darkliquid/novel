package interop

import (
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	stdhtml "html"
	"strings"
	"time"

	xhtml "golang.org/x/net/html"

	"github.com/darkliquid/novel/pkg/core"
	"github.com/darkliquid/novel/pkg/storage"
)

const (
	epubMimetype      = "application/epub+zip"
	epubDefaultLang   = "en"
	epubContentOPF    = "OEBPS/content.opf"
	epubNavXHTML      = "OEBPS/nav.xhtml"
	epubTOCNCX        = "OEBPS/toc.ncx"
	epubStyleCSS      = "OEBPS/style.css"
	epubContainerPath = "META-INF/container.xml"
)

// EPUBExportOptions customizes EPUB export metadata.
type EPUBExportOptions struct {
	Title    string
	Author   string
	Language string
}

type epubChapterFile struct {
	id       string
	href     string
	title    string
	content  string
	navLabel string
}

// ExportEPUB exports the novel manuscript as a clean, valid EPUB 3/2 archive for external readers.
func ExportEPUB(proj *storage.Project, outPath string, opts EPUBExportOptions) (int, error) {
	if proj == nil {
		return 0, errors.New("interop: nil project")
	}
	chapters, err := proj.LoadAllChapters()
	if err != nil {
		return 0, err
	}
	if len(chapters) == 0 {
		return 0, errors.New("interop: no chapters to export")
	}

	meta := resolveEPUBMeta(proj, opts)
	chFiles, totalWords := buildEPUBChapterFiles(chapters, meta.language)

	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	if err := writeEPUBEntries(zw, meta, chFiles); err != nil {
		_ = zw.Close()
		return 0, err
	}
	if err := zw.Close(); err != nil {
		return 0, fmt.Errorf("interop: finalize epub zip: %w", err)
	}
	if err := storage.WriteFileAtomic(outPath, buf.Bytes(), exportFilePerm); err != nil {
		return 0, err
	}
	return totalWords, nil
}

type epubMeta struct {
	id       string
	title    string
	author   string
	language string
	modified string
}

func resolveEPUBMeta(proj *storage.Project, opts EPUBExportOptions) epubMeta {
	id := strings.TrimSpace(proj.Manifest.UUID)
	if id == "" {
		id = strings.TrimSpace(proj.Manifest.ID)
	}
	if id == "" {
		id = "novel-export"
	}
	title := strings.TrimSpace(opts.Title)
	if title == "" {
		title = strings.TrimSpace(proj.Manifest.Title)
	}
	if title == "" {
		title = "Untitled"
	}
	author := strings.TrimSpace(opts.Author)
	if author == "" {
		author = strings.TrimSpace(proj.Manifest.Author)
	}
	lang := strings.TrimSpace(opts.Language)
	if lang == "" {
		lang = epubDefaultLang
	}
	return epubMeta{
		id:       id,
		title:    title,
		author:   author,
		language: lang,
		modified: time.Now().UTC().Format("2006-01-02T15:04:05Z"),
	}
}

func buildEPUBChapterFiles(chapters []core.Chapter, lang string) ([]epubChapterFile, int) {
	files := make([]epubChapterFile, 0, len(chapters))
	totalWords := 0
	for i, ch := range chapters {
		num := i + 1
		chTitle := strings.TrimSpace(ch.Title)
		if chTitle == "" {
			chTitle = fmt.Sprintf("Chapter %d", num)
		}
		href := fmt.Sprintf("ch-%03d.xhtml", num)
		files = append(files, epubChapterFile{
			id:       fmt.Sprintf("ch%03d", num),
			href:     href,
			title:    chTitle,
			navLabel: chTitle,
			content:  renderEPUBChapterXHTML(ch, chTitle, lang),
		})
		totalWords += ch.WordCount
	}
	return files, totalWords
}

func renderEPUBChapterXHTML(ch core.Chapter, chTitle, lang string) string {
	var sb strings.Builder
	sb.WriteString(`<?xml version="1.0" encoding="utf-8"?>` + "\n")
	sb.WriteString(`<!DOCTYPE html>` + "\n")
	fmt.Fprintf(
		&sb,
		`<html xmlns="http://www.w3.org/1999/xhtml" xml:lang="%s" lang="%s">`+"\n",
		stdhtml.EscapeString(lang),
		stdhtml.EscapeString(lang),
	)
	sb.WriteString("<head>\n")
	sb.WriteString(`  <meta charset="utf-8"/>` + "\n")
	fmt.Fprintf(&sb, "  <title>%s</title>\n", stdhtml.EscapeString(chTitle))
	sb.WriteString(`  <link rel="stylesheet" type="text/css" href="style.css"/>` + "\n")
	sb.WriteString("</head>\n<body>\n")
	fmt.Fprintf(&sb, "  <h1>%s</h1>\n", stdhtml.EscapeString(chTitle))

	for sIdx, sc := range ch.Scenes {
		if sIdx > 0 {
			sb.WriteString(`  <hr class="scene-break"/>` + "\n")
		}
		for _, p := range sc.Paragraphs {
			sb.WriteString("  " + renderEPUBParagraph(p) + "\n")
		}
	}
	sb.WriteString("</body>\n</html>\n")
	return sb.String()
}

func renderEPUBParagraph(p core.Paragraph) string {
	if strings.TrimSpace(p.HTML) == "" {
		return "<p>" + stdhtml.EscapeString(p.PlainText) + "</p>"
	}
	doc, err := xhtml.Parse(strings.NewReader("<div>" + p.HTML + "</div>"))
	if err != nil {
		return "<p>" + stdhtml.EscapeString(p.PlainText) + "</p>"
	}
	var sb strings.Builder
	writeCleanEPUBXHTML(&sb, doc)
	rendered := strings.TrimSpace(sb.String())
	if rendered == "" {
		return "<p>" + stdhtml.EscapeString(p.PlainText) + "</p>"
	}
	if !strings.HasPrefix(rendered, "<p") && !strings.HasPrefix(rendered, "<blockquote") {
		return "<p>" + rendered + "</p>"
	}
	return rendered
}

func writeCleanEPUBXHTML(sb *strings.Builder, n *xhtml.Node) {
	switch n.Type {
	case xhtml.TextNode:
		sb.WriteString(stdhtml.EscapeString(n.Data))
		return
	case xhtml.ElementNode:
		switch n.Data {
		case "html", "head", "body", "div", "span":
			for c := n.FirstChild; c != nil; c = c.NextSibling {
				writeCleanEPUBXHTML(sb, c)
			}
			return
		case "br":
			sb.WriteString("<br/>")
			return
		case "p", "blockquote", "em", "i", "strong", "b", "u", "s", "code":
			fmt.Fprintf(sb, "<%s>", n.Data)
			for c := n.FirstChild; c != nil; c = c.NextSibling {
				writeCleanEPUBXHTML(sb, c)
			}
			fmt.Fprintf(sb, "</%s>", n.Data)
			return
		}
	case xhtml.DocumentNode, xhtml.CommentNode, xhtml.DoctypeNode, xhtml.ErrorNode, xhtml.RawNode:
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		writeCleanEPUBXHTML(sb, c)
	}
}

func writeEPUBEntries(zw *zip.Writer, meta epubMeta, chFiles []epubChapterFile) error {
	// The EPUB spec requires `mimetype` to be the first entry and stored uncompressed.
	mh := &zip.FileHeader{Name: "mimetype", Method: zip.Store}
	mw, err := zw.CreateHeader(mh)
	if err != nil {
		return fmt.Errorf("interop: create epub mimetype: %w", err)
	}
	if _, err := mw.Write([]byte(epubMimetype)); err != nil {
		return fmt.Errorf("interop: write epub mimetype: %w", err)
	}

	entries := []struct {
		path    string
		content string
	}{
		{epubContainerPath, epubContainerXML()},
		{epubStyleCSS, epubDefaultCSS()},
		{epubNavXHTML, renderEPUBNavXHTML(meta, chFiles)},
		{epubTOCNCX, renderEPUBNCX(meta, chFiles)},
		{epubContentOPF, renderEPUBOPF(meta, chFiles)},
	}
	for _, entry := range entries {
		if err := writeZipTextEntry(zw, entry.path, entry.content); err != nil {
			return err
		}
	}
	for _, ch := range chFiles {
		if err := writeZipTextEntry(zw, "OEBPS/"+ch.href, ch.content); err != nil {
			return err
		}
	}
	return nil
}

func writeZipTextEntry(zw *zip.Writer, name, content string) error {
	w, err := zw.Create(name)
	if err != nil {
		return fmt.Errorf("interop: create zip entry %q: %w", name, err)
	}
	if _, err := w.Write([]byte(content)); err != nil {
		return fmt.Errorf("interop: write zip entry %q: %w", name, err)
	}
	return nil
}

func epubContainerXML() string {
	return `<?xml version="1.0" encoding="utf-8"?>
<container version="1.0" xmlns="urn:oasis:names:tc:opendocument:xmlns:container">
  <rootfiles>
    <rootfile full-path="` + epubContentOPF + `" media-type="application/oebps-package+xml"/>
  </rootfiles>
</container>
`
}

func epubDefaultCSS() string {
	return `body { font-family: Georgia, serif; line-height: 1.5; margin: 1.2em; }
h1 { font-size: 1.4em; margin: 1.2em 0 1em; text-align: center; }
p { margin: 0 0 0.8em; text-indent: 1.2em; }
h1 + p, hr.scene-break + p { text-indent: 0; }
hr.scene-break { border: 0; text-align: center; margin: 1.4em 0; }
hr.scene-break::after { content: "* * *"; letter-spacing: 0.4em; }
`
}

func renderEPUBNavXHTML(meta epubMeta, chFiles []epubChapterFile) string {
	var sb strings.Builder
	sb.WriteString(`<?xml version="1.0" encoding="utf-8"?>` + "\n")
	sb.WriteString(`<!DOCTYPE html>` + "\n")
	fmt.Fprintf(
		&sb,
		`<html xmlns="http://www.w3.org/1999/xhtml" xmlns:epub="http://www.idpf.org/2007/ops" xml:lang="%s">`+"\n",
		stdhtml.EscapeString(meta.language),
	)
	fmt.Fprintf(&sb, "<head><meta charset=\"utf-8\"/><title>%s</title></head>\n", stdhtml.EscapeString(meta.title))
	sb.WriteString("<body>\n<nav epub:type=\"toc\" id=\"toc\">\n  <h1>Contents</h1>\n  <ol>\n")
	for _, ch := range chFiles {
		fmt.Fprintf(&sb, "    <li><a href=\"%s\">%s</a></li>\n", ch.href, stdhtml.EscapeString(ch.navLabel))
	}
	sb.WriteString("  </ol>\n</nav>\n</body>\n</html>\n")
	return sb.String()
}

func renderEPUBNCX(meta epubMeta, chFiles []epubChapterFile) string {
	var sb strings.Builder
	sb.WriteString(`<?xml version="1.0" encoding="utf-8"?>` + "\n")
	sb.WriteString(`<ncx xmlns="http://www.daisy.org/z3986/2005/ncx/" version="2005-1">` + "\n")
	sb.WriteString("<head>\n")
	fmt.Fprintf(&sb, `  <meta name="dtb:uid" content="%s"/>`+"\n", stdhtml.EscapeString(meta.id))
	sb.WriteString("</head>\n")
	fmt.Fprintf(&sb, "<docTitle><text>%s</text></docTitle>\n", stdhtml.EscapeString(meta.title))
	sb.WriteString("<navMap>\n")
	for i, ch := range chFiles {
		fmt.Fprintf(&sb, "  <navPoint id=\"nav-%d\" playOrder=\"%d\">\n", i+1, i+1)
		fmt.Fprintf(&sb, "    <navLabel><text>%s</text></navLabel>\n", stdhtml.EscapeString(ch.navLabel))
		fmt.Fprintf(&sb, "    <content src=\"%s\"/>\n", ch.href)
		sb.WriteString("  </navPoint>\n")
	}
	sb.WriteString("</navMap>\n</ncx>\n")
	return sb.String()
}

func renderEPUBOPF(meta epubMeta, chFiles []epubChapterFile) string {
	var sb strings.Builder
	sb.WriteString(`<?xml version="1.0" encoding="utf-8"?>` + "\n")
	sb.WriteString(`<package xmlns="http://www.idpf.org/2007/opf" unique-identifier="bookid" version="3.0">` + "\n")
	sb.WriteString(`  <metadata xmlns:dc="http://purl.org/dc/elements/1.1/">` + "\n")
	fmt.Fprintf(&sb, `    <dc:identifier id="bookid">%s</dc:identifier>`+"\n", stdhtml.EscapeString(meta.id))
	fmt.Fprintf(&sb, `    <dc:title>%s</dc:title>`+"\n", stdhtml.EscapeString(meta.title))
	if meta.author != "" {
		fmt.Fprintf(&sb, `    <dc:creator>%s</dc:creator>`+"\n", stdhtml.EscapeString(meta.author))
	}
	fmt.Fprintf(&sb, `    <dc:language>%s</dc:language>`+"\n", stdhtml.EscapeString(meta.language))
	fmt.Fprintf(&sb, `    <meta property="dcterms:modified">%s</meta>`+"\n", meta.modified)
	sb.WriteString("  </metadata>\n  <manifest>\n")
	sb.WriteString(`    <item id="nav" href="nav.xhtml" media-type="application/xhtml+xml" properties="nav"/>` + "\n")
	sb.WriteString(`    <item id="ncx" href="toc.ncx" media-type="application/x-dtbncx+xml"/>` + "\n")
	sb.WriteString(`    <item id="css" href="style.css" media-type="text/css"/>` + "\n")
	for _, ch := range chFiles {
		fmt.Fprintf(
			&sb,
			`    <item id="%s" href="%s" media-type="application/xhtml+xml"/>`+"\n",
			ch.id,
			ch.href,
		)
	}
	sb.WriteString("  </manifest>\n  <spine toc=\"ncx\">\n")
	for _, ch := range chFiles {
		fmt.Fprintf(&sb, `    <itemref idref="%s"/>`+"\n", ch.id)
	}
	sb.WriteString("  </spine>\n</package>\n")
	return sb.String()
}
