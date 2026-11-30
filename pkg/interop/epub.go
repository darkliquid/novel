package interop

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"path"
	"path/filepath"
	"strings"

	xhtml "golang.org/x/net/html"

	"github.com/darkliquid/novel/pkg/storage"
)

const maxEPUBEntryBytes = 32 * 1024 * 1024 // 32 MiB per zip entry safety cap

type epubContainer struct {
	Rootfiles []struct {
		FullPath string `xml:"full-path,attr"`
	} `xml:"rootfiles>rootfile"`
}

type epubPackage struct {
	Metadata struct {
		Title   string `xml:"title"`
		Creator string `xml:"creator"`
	} `xml:"metadata"`
	Manifest []struct {
		ID         string `xml:"id,attr"`
		Href       string `xml:"href,attr"`
		MediaType  string `xml:"media-type,attr"`
		Properties string `xml:"properties,attr"`
	} `xml:"manifest>item"`
	Spine []struct {
		IDRef  string `xml:"idref,attr"`
		Linear string `xml:"linear,attr"`
	} `xml:"spine>itemref"`
}

// ImportEPUB extracts spine XHTML chapters from an EPUB 2/3 archive into a
// NEO-compatible project at dstDir and optionally derives Story Bible notes and edges.
func ImportEPUB(epubPath, dstDir string, opts ImportOptions) (*storage.Project, ImportResult, error) {
	zr, err := zip.OpenReader(epubPath)
	if err != nil {
		return nil, ImportResult{}, fmt.Errorf("interop: open epub %q: %w", epubPath, err)
	}
	defer func() { _ = zr.Close() }()

	files := indexZipFiles(&zr.Reader)
	opfPath, err := findEPUBOPFPath(files)
	if err != nil {
		return nil, ImportResult{}, err
	}
	pkg, err := parseEPUBPackage(files, opfPath)
	if err != nil {
		return nil, ImportResult{}, err
	}

	sections, err := extractEPUBSpineSections(files, opfPath, pkg)
	if err != nil {
		return nil, ImportResult{}, err
	}
	if len(sections) == 0 {
		return nil, ImportResult{}, errors.New("interop: epub contains no readable prose chapters")
	}

	title := opts.Title
	if title == "" {
		title = strings.TrimSpace(pkg.Metadata.Title)
	}
	if title == "" {
		base := filepath.Base(epubPath)
		title = strings.TrimSuffix(base, filepath.Ext(base))
	}
	author := opts.Author
	if author == "" {
		author = strings.TrimSpace(pkg.Metadata.Creator)
	}

	return populateImportedMarkdownChapters(dstDir, title, author, sections, opts)
}

func indexZipFiles(r *zip.Reader) map[string]*zip.File {
	m := make(map[string]*zip.File, len(r.File))
	for _, f := range r.File {
		m[path.Clean(filepath.ToSlash(f.Name))] = f
	}
	return m
}

func readZipEntry(f *zip.File) ([]byte, error) {
	rc, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer func() { _ = rc.Close() }()
	data, err := io.ReadAll(io.LimitReader(rc, maxEPUBEntryBytes))
	if err != nil {
		return nil, err
	}
	return data, nil
}

func findEPUBOPFPath(files map[string]*zip.File) (string, error) {
	cf, ok := files["META-INF/container.xml"]
	if !ok {
		return "", errors.New("interop: epub missing META-INF/container.xml")
	}
	raw, err := readZipEntry(cf)
	if err != nil {
		return "", fmt.Errorf("interop: read container.xml: %w", err)
	}
	var c epubContainer
	if err := xml.Unmarshal(raw, &c); err != nil {
		return "", fmt.Errorf("interop: parse container.xml: %w", err)
	}
	for _, rf := range c.Rootfiles {
		if rf.FullPath != "" {
			return path.Clean(rf.FullPath), nil
		}
	}
	return "", errors.New("interop: epub container.xml missing rootfile")
}

func parseEPUBPackage(files map[string]*zip.File, opfPath string) (epubPackage, error) {
	f, ok := files[opfPath]
	if !ok {
		return epubPackage{}, fmt.Errorf("interop: epub missing package %q", opfPath)
	}
	raw, err := readZipEntry(f)
	if err != nil {
		return epubPackage{}, fmt.Errorf("interop: read opf %q: %w", opfPath, err)
	}
	var pkg epubPackage
	if err := xml.Unmarshal(raw, &pkg); err != nil {
		return epubPackage{}, fmt.Errorf("interop: parse opf %q: %w", opfPath, err)
	}
	return pkg, nil
}

func extractEPUBSpineSections(
	files map[string]*zip.File,
	opfPath string,
	pkg epubPackage,
) ([]parsedChapterSection, error) {
	manifestHref := make(map[string]string, len(pkg.Manifest))
	manifestType := make(map[string]string, len(pkg.Manifest))
	manifestProps := make(map[string]string, len(pkg.Manifest))
	for _, item := range pkg.Manifest {
		manifestHref[item.ID] = item.Href
		manifestType[item.ID] = item.MediaType
		manifestProps[item.ID] = item.Properties
	}
	opfDir := path.Dir(opfPath)
	if opfDir == "." {
		opfDir = ""
	}

	var sections []parsedChapterSection
	for _, itemRef := range pkg.Spine {
		if strings.EqualFold(itemRef.Linear, "no") {
			continue
		}
		if strings.Contains(manifestProps[itemRef.IDRef], "nav") {
			continue
		}
		mt := manifestType[itemRef.IDRef]
		if mt != "" && !strings.Contains(mt, "html") {
			continue
		}
		href := manifestHref[itemRef.IDRef]
		if href == "" || isFrontmatterEPUBItem(itemRef.IDRef, href) {
			continue
		}
		entryPath := path.Clean(path.Join(opfDir, href))
		zf, ok := files[entryPath]
		if !ok {
			continue
		}
		raw, err := readZipEntry(zf)
		if err != nil {
			return nil, fmt.Errorf("interop: read spine item %q: %w", entryPath, err)
		}
		if isFrontmatterXHTML(raw) {
			continue
		}
		chTitle, md, hasProse := extractXHTMLChapter(raw)
		if !hasProse {
			continue
		}
		sections = append(sections, parsedChapterSection{
			title:    chTitle,
			markdown: md,
		})
	}
	return sections, nil
}

func isFrontmatterEPUBItem(idRef, href string) bool {
	idLow := strings.ToLower(strings.TrimSpace(idRef))
	base := strings.ToLower(path.Base(href))
	switch idLow {
	case "cover", "titlepage", "nav", "toc":
		return true
	}
	switch base {
	case "cover.xhtml", "cover.html", "title.xhtml", "titlepage.xhtml", "nav.xhtml", "toc.xhtml":
		return true
	}
	return false
}

func isFrontmatterXHTML(raw []byte) bool {
	lower := strings.ToLower(string(raw))
	return strings.Contains(lower, `epub:type="titlepage"`) ||
		strings.Contains(lower, `epub:type="cover"`) ||
		strings.Contains(lower, `epub:type="part"`) ||
		strings.Contains(lower, `class="titlepage"`) ||
		strings.Contains(lower, `class="coverimg"`)
}

func extractXHTMLChapter(raw []byte) (string, string, bool) {
	doc, err := xhtml.Parse(bytes.NewReader(raw))
	if err != nil {
		return "", "", false
	}
	var title string
	var blocks []string

	var walk func(*xhtml.Node)
	walk = func(n *xhtml.Node) {
		if n.Type != xhtml.ElementNode {
			for c := n.FirstChild; c != nil; c = c.NextSibling {
				walk(c)
			}
			return
		}
		switch n.Data {
		case "h1", "h2", "title":
			if t := cleanNodeText(n); t != "" && title == "" {
				title = t
			}
			return
		case "hr":
			blocks = append(blocks, "***")
			return
		case "p", epubTagBlockquote:
			txt := cleanNodeText(n)
			if txt == "" {
				return
			}
			if txt == "***" || txt == "* * *" || txt == "*" || txt == "---" {
				blocks = append(blocks, "***")
			} else {
				blocks = append(blocks, txt)
			}
			return
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(doc)

	hasProse := false
	for _, b := range blocks {
		if b != "***" {
			hasProse = true
			break
		}
	}
	return title, strings.Join(blocks, "\n\n"), hasProse
}

func cleanNodeText(n *xhtml.Node) string {
	var sb strings.Builder
	var rec func(*xhtml.Node)
	rec = func(cur *xhtml.Node) {
		if cur.Type == xhtml.TextNode {
			sb.WriteString(cur.Data)
			return
		}
		if cur.Type == xhtml.ElementNode && cur.Data == "br" {
			sb.WriteString(" ")
			return
		}
		for c := cur.FirstChild; c != nil; c = c.NextSibling {
			rec(c)
		}
	}
	rec(n)
	return strings.Join(strings.Fields(sb.String()), " ")
}
