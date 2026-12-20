package interop

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	stdhtml "html"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	xhtml "golang.org/x/net/html"

	"github.com/darkliquid/novel/pkg/core"
	"github.com/darkliquid/novel/pkg/storage"
)

const (
	epubMimetype      = "application/epub+zip"
	epubDefaultLang   = "en"
	epubDefaultIndent = "1.2em"
	epubContentOPF    = "OEBPS/content.opf"
	epubNavXHTML      = "OEBPS/nav.xhtml"
	epubTOCNCX        = "OEBPS/toc.ncx"
	epubStyleCSS      = "OEBPS/style.css"
	epubCoverXHTML    = "OEBPS/cover.xhtml"
	epubTitleXHTML    = "OEBPS/title.xhtml"
	epubContainerPath = "META-INF/container.xml"
	epubCustomFontFam = "NovelEmbeddedFont"
	epubTagBlockquote = "blockquote"
)

// EPUBExportOptions customizes EPUB export metadata and NEO-style typography.
type EPUBExportOptions struct {
	Title         string
	Subtitle      string
	Author        string
	Series        string
	BookNumber    int
	Language      string
	ExcludeMatter bool
	Config        core.EPUBConfig
}

type epubResolvedConfig struct {
	language         string
	fontFamily       string
	fontFaceCSS      string
	embeddedFontHref string
	embeddedFontMIME string
	embeddedFontData []byte
	indent           string
	dropCaps         bool
	dialogueIndent   bool
	justify          bool
	hyphens          bool
	includeCover     bool
	coverHref        string
	coverMIME        string
	coverData        []byte
	includeTitlePage bool
	includeTOCPage   bool
}

type epubMeta struct {
	id          string
	isbn        string
	title       string
	subtitle    string
	author      string
	series      string
	bookNumber  int
	language    string
	description string
	subject     string
	modified    string
}

type epubChapterFile struct {
	id           string
	href         string
	title        string
	content      string
	navLabel     string
	includeInTOC bool
}

// ExportEPUB exports the novel manuscript as a styled, valid EPUB 3/2 archive with
// NEO-inspired typography, smart paragraph indentation, optional drop caps, cover, and series metadata.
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

	cfg, err := resolveEPUBExportConfig(proj, opts)
	if err != nil {
		return 0, err
	}
	meta := resolveEPUBMeta(proj, opts, cfg)
	matterBundle, err := buildEPUBMatterFiles(proj, "", meta.language, opts.ExcludeMatter)
	if err != nil {
		return 0, err
	}
	chFiles, totalWords := buildEPUBChapterFiles(chapters, meta.language, cfg, opts.ExcludeMatter)

	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	if err := writeEPUBEntries(zw, meta, cfg, matterBundle, chFiles); err != nil {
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

func resolveEPUBExportConfig(proj *storage.Project, opts EPUBExportOptions) (epubResolvedConfig, error) {
	merged := storage.MergeEPUBConfig(opts.Config, proj.EffectiveEPUBConfig())
	lang := strings.TrimSpace(opts.Language)
	if lang == "" {
		lang = strings.TrimSpace(merged.Language)
	}
	if lang == "" {
		lang = epubDefaultLang
	}
	indent := strings.TrimSpace(merged.Indent)
	if indent == "" {
		indent = epubDefaultIndent
	}

	cfg := epubResolvedConfig{
		language:         lang,
		indent:           sanitizeCSSValue(indent, epubDefaultIndent),
		dropCaps:         boolOrTrue(merged.DropCaps),
		dialogueIndent:   boolOrTrue(merged.DialogueIndent),
		justify:          boolOrTrue(merged.Justify),
		hyphens:          boolOrTrue(merged.Hyphens),
		includeCover:     boolOrTrue(merged.IncludeCover),
		includeTitlePage: boolOrTrue(merged.IncludeTitlePage),
		includeTOCPage:   boolOrTrue(merged.IncludeTOCPage),
	}

	if err := attachEPUBFont(&cfg, proj, merged); err != nil {
		return epubResolvedConfig{}, err
	}
	if cfg.includeCover {
		if err := attachEPUBCover(&cfg, proj, merged); err != nil {
			return epubResolvedConfig{}, err
		}
	}
	return cfg, nil
}

func boolOrTrue(ptr *bool) bool {
	if ptr == nil {
		return true
	}
	return *ptr
}

func attachEPUBFont(cfg *epubResolvedConfig, proj *storage.Project, merged core.EPUBConfig) error {
	fontPath := strings.TrimSpace(merged.FontFile)
	if fontPath != "" {
		resolved, ok := resolveExistingAssetPath(proj, fontPath)
		if !ok {
			return fmt.Errorf("interop: epub font file %q not found", fontPath)
		}
		data, err := os.ReadFile(resolved)
		if err != nil {
			return fmt.Errorf("interop: read epub font %q: %w", resolved, err)
		}
		ext := strings.ToLower(filepath.Ext(resolved))
		mime, ok := fontMIMEType(ext)
		if !ok {
			return fmt.Errorf("interop: unsupported font extension %q (want .ttf, .otf, .woff, or .woff2)", ext)
		}
		baseName := filepath.Base(resolved)
		cfg.embeddedFontHref = "fonts/" + baseName
		cfg.embeddedFontMIME = mime
		cfg.embeddedFontData = data
		cfg.fontFaceCSS = fmt.Sprintf(
			"@font-face {\n  font-family: %q;\n  src: url(%q);\n  font-weight: normal;\n  font-style: normal;\n}\n",
			epubCustomFontFam,
			cfg.embeddedFontHref,
		)
		cfg.fontFamily = fmt.Sprintf("%q, serif", epubCustomFontFam)
		return nil
	}
	cfg.fontFamily = resolveEPUBFontStack(merged.Font)
	return nil
}

func resolveEPUBFontStack(spec string) string {
	switch strings.ToLower(strings.TrimSpace(spec)) {
	case "", "serif":
		return "serif"
	case "georgia":
		return `Georgia, "Times New Roman", serif`
	case "palatino":
		return `"Palatino Linotype", "Book Antiqua", Palatino, serif`
	case "garamond":
		return `"EB Garamond", Garamond, "Times New Roman", serif`
	case "literata":
		return `Literata, Georgia, serif`
	case "sans", "sans-serif":
		return `"Helvetica Neue", Helvetica, Arial, sans-serif`
	default:
		return sanitizeCSSValue(spec, "serif")
	}
}

func sanitizeCSSValue(raw, fallback string) string {
	cleaned := strings.NewReplacer(";", "", "{", "", "}", "", "\n", " ", "\r", " ").Replace(strings.TrimSpace(raw))
	if cleaned == "" {
		return fallback
	}
	return cleaned
}

func fontMIMEType(ext string) (string, bool) {
	switch ext {
	case ".ttf":
		return "font/ttf", true
	case ".otf":
		return "font/otf", true
	case ".woff":
		return "font/woff", true
	case ".woff2":
		return "font/woff2", true
	default:
		return "", false
	}
}

func attachEPUBCover(cfg *epubResolvedConfig, proj *storage.Project, merged core.EPUBConfig) error {
	coverSpec := strings.TrimSpace(merged.CoverImage)
	explicit := coverSpec != ""
	if !explicit {
		coverSpec = strings.TrimSpace(proj.Manifest.CoverImage)
	}
	if coverSpec == "" {
		return nil
	}
	resolved, ok := resolveExistingAssetPath(proj, coverSpec)
	if !ok {
		if explicit {
			return fmt.Errorf("interop: epub cover image %q not found", coverSpec)
		}
		return nil
	}
	data, err := os.ReadFile(resolved)
	if err != nil {
		return fmt.Errorf("interop: read epub cover %q: %w", resolved, err)
	}
	ext := strings.ToLower(filepath.Ext(resolved))
	mime, ok := coverImageMIMEType(ext)
	if !ok {
		if explicit {
			return fmt.Errorf("interop: unsupported cover image extension %q", ext)
		}
		return nil
	}
	cfg.coverHref = "cover" + ext
	cfg.coverMIME = mime
	cfg.coverData = data
	return nil
}

func resolveExistingAssetPath(proj *storage.Project, rawPath string) (string, bool) {
	cleaned := filepath.Clean(strings.TrimSpace(rawPath))
	if cleaned == "." || cleaned == "" {
		return "", false
	}
	candidates := []string{cleaned}
	if !filepath.IsAbs(cleaned) && proj != nil {
		candidates = []string{
			filepath.Join(proj.Root, cleaned),
			filepath.Join(proj.Root, "assets", cleaned),
		}
		if br := proj.BibleRoot(); br != "" && br != proj.Root {
			candidates = append(candidates,
				filepath.Join(br, cleaned),
				filepath.Join(br, "assets", cleaned),
			)
		}
	}
	for _, cand := range candidates {
		info, err := os.Stat(cand)
		if err == nil && !info.IsDir() {
			return cand, true
		}
	}
	return "", false
}

func coverImageMIMEType(ext string) (string, bool) {
	switch ext {
	case ".jpg", ".jpeg":
		return "image/jpeg", true
	case ".png":
		return "image/png", true
	case ".webp":
		return "image/webp", true
	case ".gif":
		return "image/gif", true
	case ".svg":
		return "image/svg+xml", true
	default:
		return "", false
	}
}

func resolveEPUBMeta(proj *storage.Project, opts EPUBExportOptions, cfg epubResolvedConfig) epubMeta {
	id := resolveEPUBIdentifier(proj)
	title := firstNonEmptyStr(opts.Title, proj.Manifest.Title, "Untitled")
	subtitle := firstNonEmptyStr(opts.Subtitle, proj.Manifest.Subtitle)
	author := firstNonEmptyStr(opts.Author, proj.Manifest.Author)
	series := firstNonEmptyStr(opts.Series, proj.Manifest.Series)
	bookNum := resolveEPUBBookNumber(proj, opts.BookNumber)

	var description, subject string
	if proj.Manifest.Novel != nil {
		description = firstNonEmptyStr(proj.Manifest.Novel.Pitch.Summary, proj.Manifest.Novel.Pitch.Logline)
		subject = strings.TrimSpace(proj.Manifest.Novel.Pitch.Genre)
	}
	return epubMeta{
		id:          id,
		isbn:        strings.TrimSpace(proj.Manifest.Print.ISBN),
		title:       title,
		subtitle:    subtitle,
		author:      author,
		series:      series,
		bookNumber:  bookNum,
		language:    cfg.language,
		description: description,
		subject:     subject,
		modified:    time.Now().UTC().Format("2006-01-02T15:04:05Z"),
	}
}

func resolveEPUBIdentifier(proj *storage.Project) string {
	if u := strings.TrimSpace(proj.Manifest.UUID); u != "" {
		if strings.HasPrefix(strings.ToLower(u), "urn:") {
			return u
		}
		return "urn:uuid:" + u
	}
	if id := strings.TrimSpace(proj.Manifest.ID); id != "" {
		return id
	}
	return "novel-export"
}

func resolveEPUBBookNumber(proj *storage.Project, override int) int {
	if override > 0 {
		return override
	}
	if proj.Manifest.Novel != nil && proj.Manifest.Novel.BookNumber > 0 {
		return proj.Manifest.Novel.BookNumber
	}
	sr := proj.SeriesRoot()
	if sr == "" {
		return 0
	}
	raw, err := os.ReadFile(filepath.Join(sr, "series.json"))
	if err != nil {
		return 0
	}
	var sm core.SeriesManifest
	if err := json.Unmarshal(raw, &sm); err != nil {
		return 0
	}
	for _, b := range sm.Books {
		if b.ID == proj.Manifest.ID {
			return b.BookNumber
		}
	}
	return 0
}

func firstNonEmptyStr(vals ...string) string {
	for _, v := range vals {
		if trimmed := strings.TrimSpace(v); trimmed != "" {
			return trimmed
		}
	}
	return ""
}

func buildEPUBChapterFiles(
	chapters []core.Chapter,
	lang string,
	cfg epubResolvedConfig,
	excludeMatter bool,
) ([]epubChapterFile, int) {
	files := make([]epubChapterFile, 0, len(chapters))
	totalWords := 0
	for i, ch := range chapters {
		num := i + 1
		chTitle := strings.TrimSpace(ch.Title)
		if chTitle == "" {
			chTitle = fmt.Sprintf("Chapter %d", num)
		}
		href := fmt.Sprintf("ch-%03d.xhtml", num)
		isFirstChapter := i == 0
		files = append(files, epubChapterFile{
			id:           fmt.Sprintf("ch%03d", num),
			href:         href,
			title:        chTitle,
			navLabel:     chTitle,
			includeInTOC: true,
			content:      renderEPUBChapterXHTML(ch, chTitle, lang, cfg, isFirstChapter, excludeMatter),
		})
		totalWords += ch.WordCount
	}
	return files, totalWords
}

func renderEPUBChapterXHTML(
	ch core.Chapter,
	chTitle, lang string,
	cfg epubResolvedConfig,
	isFirstChapter, excludeMatter bool,
) string {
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
	fmt.Fprintf(&sb, "  <title>%s</title>\n", stdhtml.EscapeString(chTitle))
	sb.WriteString(`  <link rel="stylesheet" type="text/css" href="style.css"/>` + "\n")
	sb.WriteString("</head>\n<body>\n")
	sectionType := "chapter"
	if isFirstChapter {
		sectionType = "chapter bodymatter"
	}
	fmt.Fprintf(&sb, "<section epub:type=\"%s\">\n", sectionType)
	fmt.Fprintf(&sb, "  <h1>%s</h1>\n", stdhtml.EscapeString(chTitle))
	if !excludeMatter && ch.Epigraph != nil {
		sb.WriteString(renderEPUBChapterEpigraph(ch.Epigraph))
	}

	for sIdx, sc := range ch.Scenes {
		if sIdx > 0 {
			sb.WriteString(`  <p class="brk">* * *</p>` + "\n")
		}
		for pIdx, p := range sc.Paragraphs {
			isFirst := pIdx == 0
			applyDropCap := cfg.dropCaps && sIdx == 0 && pIdx == 0
			sb.WriteString("  " + renderEPUBParagraph(p, isFirst, applyDropCap, cfg.dialogueIndent) + "\n")
		}
	}
	sb.WriteString("</section>\n</body>\n</html>\n")
	return sb.String()
}

func renderEPUBParagraph(p core.Paragraph, isFirst, applyDropCap, dialogueIndent bool) string {
	classes, innerHTML := extractParagraphClassesAndHTML(p)
	if isFirst && !slices.Contains(classes, "first") {
		classes = append([]string{"first"}, classes...)
	}
	if dialogueIndent && isFirst && startsWithDialogue(p.PlainText) && !slices.Contains(classes, "dialogue") {
		classes = append(classes, "dialogue")
	}
	if applyDropCap && shouldApplyDropCap(p.PlainText, classes) {
		if dropped, ok := wrapOpeningDropCap(innerHTML); ok {
			innerHTML = dropped
			classes = append(classes, "has-dropcap")
		}
	}
	if slices.Contains(classes, epubTagBlockquote) {
		return "<blockquote>" + innerHTML + "</blockquote>"
	}
	if len(classes) > 0 {
		return fmt.Sprintf(`<p class="%s">%s</p>`, stdhtml.EscapeString(strings.Join(classes, " ")), innerHTML)
	}
	return "<p>" + innerHTML + "</p>"
}

func extractParagraphClassesAndHTML(p core.Paragraph) ([]string, string) {
	if strings.TrimSpace(p.HTML) == "" {
		return nil, stdhtml.EscapeString(p.PlainText)
	}
	doc, err := xhtml.Parse(strings.NewReader("<div>" + p.HTML + "</div>"))
	if err != nil {
		return nil, stdhtml.EscapeString(p.PlainText)
	}
	var classes []string
	var sb strings.Builder
	extractCleanInnerParagraph(doc, &sb, &classes)
	inner := strings.TrimSpace(sb.String())
	if inner == "" {
		return classes, stdhtml.EscapeString(p.PlainText)
	}
	return classes, inner
}

func extractCleanInnerParagraph(n *xhtml.Node, sb *strings.Builder, classes *[]string) {
	if n.Type == xhtml.ElementNode && (n.Data == "p" || n.Data == epubTagBlockquote) {
		if n.Data == epubTagBlockquote {
			*classes = append(*classes, epubTagBlockquote)
		}
		for _, attr := range n.Attr {
			if attr.Key == "class" {
				for cls := range strings.FieldsSeq(attr.Val) {
					if isAllowedEPUBParaClass(cls) && !slices.Contains(*classes, cls) {
						*classes = append(*classes, cls)
					}
				}
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			writeCleanEPUBXHTML(sb, c)
		}
		return
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		extractCleanInnerParagraph(c, sb, classes)
	}
}

func isAllowedEPUBParaClass(cls string) bool {
	switch cls {
	case "first", "dialogue", "center", "right", "flush", "poetry", "litrpg", "lt-top", "lt-end":
		return true
	default:
		return false
	}
}

func startsWithDialogue(plain string) bool {
	trimmed := strings.TrimSpace(plain)
	if trimmed == "" {
		return false
	}
	r, _ := utf8.DecodeRuneInString(trimmed)
	switch r {
	case '"', '\'', '\u201c', '\u2018', '\u2014', '\u2013', '\u00ab':
		return true
	default:
		return false
	}
}

func shouldApplyDropCap(plain string, classes []string) bool {
	if startsWithDialogue(plain) {
		return false
	}
	for _, blocked := range []string{"center", "right", "poetry", "litrpg", epubTagBlockquote, "dialogue"} {
		if slices.Contains(classes, blocked) {
			return false
		}
	}
	trimmed := strings.TrimSpace(plain)
	if trimmed == "" {
		return false
	}
	r, _ := utf8.DecodeRuneInString(trimmed)
	return unicode.IsLetter(r)
}

func wrapOpeningDropCap(innerHTML string) (string, bool) {
	// Skip opening inline wrapper tags (e.g. <em>) until the first rune of visible text.
	i := 0
	for i < len(innerHTML) {
		if innerHTML[i] == '<' {
			closeIdx := strings.IndexByte(innerHTML[i:], '>')
			if closeIdx < 0 {
				return innerHTML, false
			}
			i += closeIdx + 1
			continue
		}
		if unicode.IsSpace(rune(innerHTML[i])) {
			i++
			continue
		}
		if innerHTML[i] == '&' {
			// Skip HTML entities as opening drop cap source for simplicity.
			return innerHTML, false
		}
		r, width := utf8.DecodeRuneInString(innerHTML[i:])
		if !unicode.IsLetter(r) {
			return innerHTML, false
		}
		capSpan := `<span class="dropcap">` + escapeXMLText(string(r)) + `</span>`
		return innerHTML[:i] + capSpan + innerHTML[i+width:], true
	}
	return innerHTML, false
}

func escapeXMLText(s string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;").Replace(s)
}

func writeCleanEPUBXHTML(sb *strings.Builder, n *xhtml.Node) {
	switch n.Type {
	case xhtml.TextNode:
		sb.WriteString(escapeXMLText(n.Data))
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
		case "p", epubTagBlockquote, "em", "i", "strong", "b", "u", "s", "code":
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

func writeEPUBEntries(
	zw *zip.Writer,
	meta epubMeta,
	cfg epubResolvedConfig,
	matter epubMatterBundle,
	chFiles []epubChapterFile,
) error {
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
		{epubStyleCSS, renderEPUBCSS(cfg)},
		{epubNavXHTML, renderEPUBNavXHTML(meta, cfg, matter, chFiles)},
		{epubTOCNCX, renderEPUBNCX(meta, matter, chFiles)},
		{epubContentOPF, renderEPUBOPF(meta, cfg, matter, chFiles)},
	}
	if cfg.coverHref != "" {
		entries = append(entries, struct {
			path    string
			content string
		}{epubCoverXHTML, renderEPUBCoverXHTML(meta, cfg)})
	}
	if cfg.includeTitlePage {
		entries = append(entries, struct {
			path    string
			content string
		}{epubTitleXHTML, renderEPUBTitleXHTML(meta)})
	}
	for _, entry := range entries {
		if err := writeZipTextEntry(zw, entry.path, entry.content); err != nil {
			return err
		}
	}
	if err := writeEPUBBinaryAssets(zw, cfg); err != nil {
		return err
	}
	return writeEPUBContentFiles(zw, matter, chFiles)
}

func writeEPUBBinaryAssets(zw *zip.Writer, cfg epubResolvedConfig) error {
	if cfg.coverHref != "" {
		if err := writeZipBinaryEntry(zw, "OEBPS/"+cfg.coverHref, cfg.coverData); err != nil {
			return err
		}
	}
	if cfg.embeddedFontHref != "" {
		if err := writeZipBinaryEntry(zw, "OEBPS/"+cfg.embeddedFontHref, cfg.embeddedFontData); err != nil {
			return err
		}
	}
	return nil
}

func writeEPUBContentFiles(zw *zip.Writer, matter epubMatterBundle, chFiles []epubChapterFile) error {
	groups := [][]epubChapterFile{matter.preTOC, matter.postTOC, chFiles, matter.back}
	for _, group := range groups {
		for _, item := range group {
			if err := writeZipTextEntry(zw, "OEBPS/"+item.href, item.content); err != nil {
				return err
			}
		}
	}
	return nil
}

func writeZipTextEntry(zw *zip.Writer, name, content string) error {
	return writeZipBinaryEntry(zw, name, []byte(content))
}

func writeZipBinaryEntry(zw *zip.Writer, name string, content []byte) error {
	w, err := zw.Create(name)
	if err != nil {
		return fmt.Errorf("interop: create zip entry %q: %w", name, err)
	}
	if _, err := w.Write(content); err != nil {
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

func renderEPUBCSS(cfg epubResolvedConfig) string {
	align := "left"
	if cfg.justify {
		align = "justify"
	}
	hyphens := "manual"
	if cfg.hyphens {
		hyphens = "auto"
	}
	dialogueRule := ""
	if cfg.dialogueIndent {
		dialogueRule = fmt.Sprintf("p.first.dialogue:not(.center):not(.right) { text-indent: %s; }\n", cfg.indent)
	}
	dropCapRule := ""
	if cfg.dropCaps {
		dropCapRule = "p.has-dropcap { text-indent: 0; }\n" +
			"span.dropcap { float: left; font-size: 3.1em; line-height: 0.85; " +
			"padding: 0.04em 0.1em 0 0; font-weight: normal; }\n"
	}
	return fmt.Sprintf(
		`%sbody { font-family: %s; line-height: 1.5; margin: 1em; }
h1 { text-align: center; font-weight: normal; letter-spacing: 0.2em; text-transform: uppercase; font-size: 1.2em; margin: 3em 0 2em; }
p { text-indent: %s; margin: 0; text-align: %s; -webkit-hyphens: %s; -epub-hyphens: %s; hyphens: %s; widows: 2; orphans: 2; }
h1, p.brk { -webkit-hyphens: none; -epub-hyphens: none; hyphens: none; }
p.first, p.brk + p, p.byline + p { text-indent: 0; }
%s%sp.center { text-align: center; text-indent: 0; }
p.right { text-align: right; text-indent: 0; }
p.flush { text-indent: 0; }
p.brk { text-align: center; text-indent: 0; margin: 2.5em 0; letter-spacing: 0.5em; }
p.poetry { text-indent: 0; margin: 0 2em; text-align: left; }
p.litrpg { font-family: "IBM Plex Mono", Menlo, Consolas, "Courier New", monospace; font-size: 0.8em; line-height: 1.45; text-indent: 0; text-align: left; hyphens: none; white-space: pre-wrap; margin: 0 0.8em; padding: 0 0.6em; background-color: rgba(128, 128, 128, 0.14); border-left: 1px solid rgba(128, 128, 128, 0.6); border-right: 1px solid rgba(128, 128, 128, 0.6); }
p.litrpg.lt-top { margin-top: 1em; padding-top: 0.4em; border-top: 1px solid rgba(128, 128, 128, 0.6); }
p.litrpg.lt-end { margin-bottom: 1em; padding-bottom: 0.4em; border-bottom: 1px solid rgba(128, 128, 128, 0.6); }
nav#toc ol { list-style: none; padding-left: 0; }
nav#toc ol ol { padding-left: 1.5em; }
.titlepage { text-align: center; margin-top: 25%%; }
.titlepage h2 { font-size: 2em; margin: 0; font-weight: normal; }
.titlepage .sub { text-align: center; text-indent: 0; font-style: italic; margin-top: 0.6em; }
.titlepage .series { text-align: center; text-indent: 0; margin-top: 1.2em; letter-spacing: 0.12em; text-transform: uppercase; font-size: 0.85em; }
.titlepage .auth { text-align: center; text-indent: 0; margin-top: 3.5em; letter-spacing: 0.3em; text-transform: uppercase; }
.titlepage .meta { text-align: center; text-indent: 0; margin-top: 4em; font-size: 0.8em; color: #666; }
.coverimg { text-align: center; margin: 0; padding: 0; }
.coverimg img { max-width: 100%%; max-height: 100%%; }
`,
		cfg.fontFaceCSS,
		cfg.fontFamily,
		cfg.indent,
		align,
		hyphens, hyphens, hyphens,
		dialogueRule,
		dropCapRule,
	) + epubMatterCSS()
}

func renderEPUBCoverXHTML(meta epubMeta, cfg epubResolvedConfig) string {
	return fmt.Sprintf(`<?xml version="1.0" encoding="utf-8"?>
<!DOCTYPE html>
<html xmlns="http://www.w3.org/1999/xhtml" xmlns:epub="http://www.idpf.org/2007/ops" xml:lang="%s">
<head><meta charset="utf-8"/><title>Cover</title><link rel="stylesheet" type="text/css" href="style.css"/></head>
<body><section epub:type="cover"><div class="coverimg"><img src="%s" alt="%s"/></div></section></body>
</html>
`, stdhtml.EscapeString(meta.language), stdhtml.EscapeString(cfg.coverHref), stdhtml.EscapeString(meta.title))
}

func renderEPUBTitleXHTML(meta epubMeta) string {
	var sb strings.Builder
	sb.WriteString(`<?xml version="1.0" encoding="utf-8"?>` + "\n")
	sb.WriteString(`<!DOCTYPE html>` + "\n")
	fmt.Fprintf(
		&sb,
		`<html xmlns="http://www.w3.org/1999/xhtml" xmlns:epub="http://www.idpf.org/2007/ops" xml:lang="%s">`+"\n",
		stdhtml.EscapeString(meta.language),
	)
	fmt.Fprintf(
		&sb,
		"<head><meta charset=\"utf-8\"/><title>%s</title>"+
			"<link rel=\"stylesheet\" type=\"text/css\" href=\"style.css\"/></head>\n",
		stdhtml.EscapeString(meta.title),
	)
	sb.WriteString(`<body><section epub:type="titlepage"><div class="titlepage">` + "\n")
	fmt.Fprintf(&sb, "  <h2>%s</h2>\n", stdhtml.EscapeString(meta.title))
	if meta.subtitle != "" {
		fmt.Fprintf(&sb, "  <p class=\"sub\">%s</p>\n", stdhtml.EscapeString(meta.subtitle))
	}
	if meta.series != "" {
		seriesLine := meta.series
		if meta.bookNumber > 0 {
			seriesLine = fmt.Sprintf("%s — Book %d", meta.series, meta.bookNumber)
		}
		fmt.Fprintf(&sb, "  <p class=\"series\">%s</p>\n", stdhtml.EscapeString(seriesLine))
	}
	if meta.author != "" {
		fmt.Fprintf(&sb, "  <p class=\"auth\">%s</p>\n", stdhtml.EscapeString(meta.author))
	}
	if meta.isbn != "" {
		fmt.Fprintf(&sb, "  <p class=\"meta\">ISBN %s</p>\n", stdhtml.EscapeString(meta.isbn))
	}
	sb.WriteString("</div></section></body>\n</html>\n")
	return sb.String()
}

func renderEPUBNavXHTML(
	meta epubMeta,
	cfg epubResolvedConfig,
	matter epubMatterBundle,
	chFiles []epubChapterFile,
) string {
	var sb strings.Builder
	sb.WriteString(`<?xml version="1.0" encoding="utf-8"?>` + "\n")
	sb.WriteString(`<!DOCTYPE html>` + "\n")
	fmt.Fprintf(
		&sb,
		`<html xmlns="http://www.w3.org/1999/xhtml" xmlns:epub="http://www.idpf.org/2007/ops" xml:lang="%s">`+"\n",
		stdhtml.EscapeString(meta.language),
	)
	fmt.Fprintf(
		&sb,
		"<head><meta charset=\"utf-8\"/><title>%s</title>"+
			"<link rel=\"stylesheet\" type=\"text/css\" href=\"style.css\"/></head>\n",
		stdhtml.EscapeString(meta.title),
	)
	sb.WriteString("<body>\n<nav epub:type=\"toc\" id=\"toc\">\n  <h1>Contents</h1>\n  <ol>\n")
	for _, item := range collectEPUBTOCEntries(matter, chFiles) {
		fmt.Fprintf(&sb, "    <li><a href=\"%s\">%s</a></li>\n", item.href, stdhtml.EscapeString(item.navLabel))
	}
	sb.WriteString("  </ol>\n</nav>\n")
	firstHref := ""
	if len(chFiles) > 0 {
		firstHref = chFiles[0].href
	}
	writeEPUBLandmarksNav(&sb, cfg, firstHref)
	sb.WriteString("</body>\n</html>\n")
	return sb.String()
}

func renderEPUBNCX(meta epubMeta, matter epubMatterBundle, chFiles []epubChapterFile) string {
	var sb strings.Builder
	sb.WriteString(`<?xml version="1.0" encoding="utf-8"?>` + "\n")
	sb.WriteString(`<ncx xmlns="http://www.daisy.org/z3986/2005/ncx/" version="2005-1">` + "\n")
	sb.WriteString("<head>\n")
	fmt.Fprintf(&sb, `  <meta name="dtb:uid" content="%s"/>`+"\n", stdhtml.EscapeString(meta.id))
	sb.WriteString("</head>\n")
	fmt.Fprintf(&sb, "<docTitle><text>%s</text></docTitle>\n", stdhtml.EscapeString(meta.title))
	sb.WriteString("<navMap>\n")
	for i, item := range collectEPUBTOCEntries(matter, chFiles) {
		fmt.Fprintf(&sb, "  <navPoint id=\"nav-%d\" playOrder=\"%d\">\n", i+1, i+1)
		fmt.Fprintf(&sb, "    <navLabel><text>%s</text></navLabel>\n", stdhtml.EscapeString(item.navLabel))
		fmt.Fprintf(&sb, "    <content src=\"%s\"/>\n", item.href)
		sb.WriteString("  </navPoint>\n")
	}
	sb.WriteString("</navMap>\n</ncx>\n")
	return sb.String()
}

func renderEPUBOPF(
	meta epubMeta,
	cfg epubResolvedConfig,
	matter epubMatterBundle,
	chFiles []epubChapterFile,
) string {
	var sb strings.Builder
	sb.WriteString(`<?xml version="1.0" encoding="utf-8"?>` + "\n")
	sb.WriteString(`<package xmlns="http://www.idpf.org/2007/opf" unique-identifier="bookid" version="3.0">` + "\n")
	writeEPUBOPFMetadata(&sb, meta, cfg)
	writeEPUBOPFManifest(&sb, cfg, matter, chFiles)
	writeEPUBOPFSpineAndGuide(&sb, cfg, matter, chFiles)
	sb.WriteString("</package>\n")
	return sb.String()
}

func writeEPUBOPFMetadata(sb *strings.Builder, meta epubMeta, cfg epubResolvedConfig) {
	sb.WriteString(`  <metadata xmlns:dc="http://purl.org/dc/elements/1.1/">` + "\n")
	fmt.Fprintf(sb, `    <dc:identifier id="bookid">%s</dc:identifier>`+"\n", stdhtml.EscapeString(meta.id))
	if meta.isbn != "" {
		fmt.Fprintf(
			sb,
			`    <dc:identifier id="isbn">urn:isbn:%s</dc:identifier>`+"\n",
			stdhtml.EscapeString(meta.isbn),
		)
	}
	fmt.Fprintf(sb, `    <dc:title id="title-main">%s</dc:title>`+"\n", stdhtml.EscapeString(meta.title))
	if meta.subtitle != "" {
		fmt.Fprintf(sb, `    <meta property="dcterms:alternative">%s</meta>`+"\n", stdhtml.EscapeString(meta.subtitle))
	}
	if meta.author != "" {
		fmt.Fprintf(sb, `    <dc:creator id="creator">%s</dc:creator>`+"\n", stdhtml.EscapeString(meta.author))
		sb.WriteString(`    <meta refines="#creator" property="role" scheme="marc:relators">aut</meta>` + "\n")
	}
	fmt.Fprintf(sb, `    <dc:language>%s</dc:language>`+"\n", stdhtml.EscapeString(meta.language))
	if meta.description != "" {
		fmt.Fprintf(sb, `    <dc:description>%s</dc:description>`+"\n", stdhtml.EscapeString(meta.description))
	}
	if meta.subject != "" {
		fmt.Fprintf(sb, `    <dc:subject>%s</dc:subject>`+"\n", stdhtml.EscapeString(meta.subject))
	}
	fmt.Fprintf(sb, `    <meta property="dcterms:modified">%s</meta>`+"\n", meta.modified)
	if meta.series != "" {
		fmt.Fprintf(
			sb,
			`    <meta property="belongs-to-collection" id="series-coll">%s</meta>`+"\n",
			stdhtml.EscapeString(meta.series),
		)
		sb.WriteString(`    <meta refines="#series-coll" property="collection-type">series</meta>` + "\n")
		if meta.bookNumber > 0 {
			fmt.Fprintf(
				sb,
				`    <meta refines="#series-coll" property="group-position">%d</meta>`+"\n",
				meta.bookNumber,
			)
			fmt.Fprintf(sb, `    <meta name="calibre:series_index" content="%d"/>`+"\n", meta.bookNumber)
		}
		fmt.Fprintf(sb, `    <meta name="calibre:series" content="%s"/>`+"\n", stdhtml.EscapeString(meta.series))
	}
	if cfg.coverHref != "" {
		sb.WriteString(`    <meta name="cover" content="cover-image"/>` + "\n")
	}
	sb.WriteString("  </metadata>\n")
}

func writeEPUBOPFManifest(
	sb *strings.Builder,
	cfg epubResolvedConfig,
	matter epubMatterBundle,
	chFiles []epubChapterFile,
) {
	sb.WriteString("  <manifest>\n")
	if cfg.coverHref != "" {
		fmt.Fprintf(
			sb,
			`    <item id="cover-image" href="%s" media-type="%s" properties="cover-image"/>`+"\n",
			stdhtml.EscapeString(cfg.coverHref),
			stdhtml.EscapeString(cfg.coverMIME),
		)
		sb.WriteString(`    <item id="cover" href="cover.xhtml" media-type="application/xhtml+xml"/>` + "\n")
	}
	if cfg.includeTitlePage {
		sb.WriteString(`    <item id="titlepage" href="title.xhtml" media-type="application/xhtml+xml"/>` + "\n")
	}
	sb.WriteString(`    <item id="nav" href="nav.xhtml" media-type="application/xhtml+xml" properties="nav"/>` + "\n")
	sb.WriteString(`    <item id="ncx" href="toc.ncx" media-type="application/x-dtbncx+xml"/>` + "\n")
	sb.WriteString(`    <item id="css" href="style.css" media-type="text/css"/>` + "\n")
	if cfg.embeddedFontHref != "" {
		fmt.Fprintf(
			sb,
			`    <item id="book-font" href="%s" media-type="%s"/>`+"\n",
			stdhtml.EscapeString(cfg.embeddedFontHref),
			stdhtml.EscapeString(cfg.embeddedFontMIME),
		)
	}
	for _, group := range [][]epubChapterFile{matter.preTOC, matter.postTOC, chFiles, matter.back} {
		for _, item := range group {
			fmt.Fprintf(
				sb,
				`    <item id="%s" href="%s" media-type="application/xhtml+xml"/>`+"\n",
				item.id,
				item.href,
			)
		}
	}
	sb.WriteString("  </manifest>\n")
}

func writeEPUBOPFSpineAndGuide(
	sb *strings.Builder,
	cfg epubResolvedConfig,
	matter epubMatterBundle,
	chFiles []epubChapterFile,
) {
	sb.WriteString("  <spine toc=\"ncx\">\n")
	if cfg.coverHref != "" {
		sb.WriteString(`    <itemref idref="cover" linear="no"/>` + "\n")
	}
	if cfg.includeTitlePage {
		sb.WriteString(`    <itemref idref="titlepage"/>` + "\n")
	}
	for _, fm := range matter.preTOC {
		fmt.Fprintf(sb, `    <itemref idref="%s"/>`+"\n", fm.id)
	}
	if cfg.includeTOCPage {
		sb.WriteString(`    <itemref idref="nav"/>` + "\n")
	}
	for _, fm := range matter.postTOC {
		fmt.Fprintf(sb, `    <itemref idref="%s"/>`+"\n", fm.id)
	}
	for _, ch := range chFiles {
		fmt.Fprintf(sb, `    <itemref idref="%s"/>`+"\n", ch.id)
	}
	for _, bm := range matter.back {
		fmt.Fprintf(sb, `    <itemref idref="%s"/>`+"\n", bm.id)
	}
	sb.WriteString("  </spine>\n")
	sb.WriteString("  <guide>\n")
	if cfg.coverHref != "" {
		sb.WriteString(`    <reference type="cover" title="Cover" href="cover.xhtml"/>` + "\n")
	}
	if cfg.includeTitlePage {
		sb.WriteString(`    <reference type="title-page" title="Title Page" href="title.xhtml"/>` + "\n")
	}
	sb.WriteString(`    <reference type="toc" title="Table of Contents" href="nav.xhtml"/>` + "\n")
	if len(chFiles) > 0 {
		fmt.Fprintf(sb, `    <reference type="text" title="Beginning" href="%s"/>`+"\n", chFiles[0].href)
	}
	sb.WriteString("  </guide>\n")
}
