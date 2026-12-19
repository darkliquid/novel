package interop

import (
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	stdhtml "html"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/darkliquid/novel/pkg/core"
	"github.com/darkliquid/novel/pkg/storage"
)

// OmnibusExportOptions configures multi-book or series omnibus EPUB export.
type OmnibusExportOptions struct {
	Title             string
	Subtitle          string
	Author            string
	Series            string
	Description       string
	Language          string
	CoverImage        string
	CompositeCover    *bool
	IncludeBookCovers *bool
	ExcludeMatter     bool
	Config            core.EPUBConfig
}

type omnibusBookSection struct {
	bookNum    int
	label      string
	title      string
	subtitle   string
	author     string
	partID     string
	partHref   string
	partXHTML  string
	coverID    string
	coverHref  string
	coverMIME  string
	coverData  []byte
	frontFiles []epubChapterFile
	chapters   []epubChapterFile
	backFiles  []epubChapterFile
}

// ExportOmnibusEPUB exports an ordered list of novel projects as a single NEO-styled
// omnibus EPUB with hierarchical navigation, per-book opener pages, and either a supplied
// cover or an auto-generated composite cover with overlaid series typography.
func ExportOmnibusEPUB(books []*storage.Project, outPath string, opts OmnibusExportOptions) (int, error) {
	if len(books) == 0 {
		return 0, errors.New("interop: at least one book is required for omnibus export")
	}
	baseEPUB := books[0].EffectiveEPUBConfig()
	mergedCfg := storage.MergeEPUBConfig(opts.Config, baseEPUB)
	if strings.TrimSpace(opts.CoverImage) != "" {
		mergedCfg.CoverImage = strings.TrimSpace(opts.CoverImage)
	}
	cfg, err := resolveOmnibusEPUBConfig(books, opts, mergedCfg)
	if err != nil {
		return 0, err
	}
	meta := resolveOmnibusMeta(books, opts, cfg)

	includeBookCovers := boolOrTrue(opts.IncludeBookCovers)
	sections, rawBookCovers, totalWords, err := buildOmnibusBookSections(
		books,
		meta,
		cfg,
		includeBookCovers,
		opts.ExcludeMatter,
	)
	if err != nil {
		return 0, err
	}
	if totalWords == 0 && countOmnibusChapters(sections) == 0 {
		return 0, errors.New("interop: omnibus books contain no chapters")
	}

	if err := attachOmnibusCompositeCover(&cfg, meta, opts, rawBookCovers); err != nil {
		return 0, err
	}

	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	if err := writeOmnibusEntries(zw, meta, cfg, sections); err != nil {
		_ = zw.Close()
		return 0, err
	}
	if err := zw.Close(); err != nil {
		return 0, fmt.Errorf("interop: finalize omnibus epub zip: %w", err)
	}
	if err := storage.WriteFileAtomic(outPath, buf.Bytes(), exportFilePerm); err != nil {
		return 0, err
	}
	return totalWords, nil
}

func resolveOmnibusEPUBConfig(
	books []*storage.Project,
	opts OmnibusExportOptions,
	merged core.EPUBConfig,
) (epubResolvedConfig, error) {
	lang := firstNonEmptyStr(opts.Language, merged.Language, epubDefaultLang)
	indent := firstNonEmptyStr(merged.Indent, epubDefaultIndent)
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
	if err := attachEPUBFont(&cfg, books[0], merged); err != nil {
		return epubResolvedConfig{}, err
	}
	if cfg.includeCover && strings.TrimSpace(merged.CoverImage) != "" {
		explicitCfg := merged
		if err := attachEPUBCover(&cfg, books[0], explicitCfg); err != nil {
			return epubResolvedConfig{}, err
		}
	}
	return cfg, nil
}

func resolveOmnibusMeta(books []*storage.Project, opts OmnibusExportOptions, cfg epubResolvedConfig) epubMeta {
	seriesName := firstNonEmptyStr(opts.Series, books[0].Manifest.Series)
	title := firstNonEmptyStr(opts.Title, seriesName)
	if title == "" {
		title = books[0].Manifest.Title + " Omnibus"
	}
	author := firstNonEmptyStr(opts.Author, collectOmnibusAuthors(books))
	subtitle := strings.TrimSpace(opts.Subtitle)
	if subtitle == "" && len(books) > 1 {
		subtitle = fmt.Sprintf("Omnibus Edition • %d Books", len(books))
	}
	desc := strings.TrimSpace(opts.Description)
	if desc == "" {
		desc = buildDefaultOmnibusDescription(books)
	}
	id := resolveEPUBIdentifier(books[0]) + "-omnibus"
	return epubMeta{
		id:          id,
		title:       title,
		subtitle:    subtitle,
		author:      author,
		series:      seriesName,
		language:    cfg.language,
		description: desc,
		modified:    time.Now().UTC().Format("2006-01-02T15:04:05Z"),
	}
}

func collectOmnibusAuthors(books []*storage.Project) string {
	var authors []string
	for _, b := range books {
		a := strings.TrimSpace(b.Manifest.Author)
		if a != "" && !slices.Contains(authors, a) {
			authors = append(authors, a)
		}
	}
	return strings.Join(authors, ", ")
}

func buildDefaultOmnibusDescription(books []*storage.Project) string {
	titles := make([]string, 0, len(books))
	for _, b := range books {
		if t := strings.TrimSpace(b.Manifest.Title); t != "" {
			titles = append(titles, t)
		}
	}
	if len(titles) == 0 {
		return ""
	}
	return "Includes: " + strings.Join(titles, "; ")
}

func buildOmnibusBookSections(
	books []*storage.Project,
	meta epubMeta,
	cfg epubResolvedConfig,
	includeBookCovers, excludeMatter bool,
) ([]omnibusBookSection, [][]byte, int, error) {
	sections := make([]omnibusBookSection, 0, len(books))
	rawCovers := make([][]byte, 0, len(books))
	totalWords := 0

	for i, proj := range books {
		if proj == nil {
			continue
		}
		sec, rawCov, bookWords, err := buildSingleOmnibusSection(
			proj,
			i+1,
			meta,
			cfg,
			includeBookCovers,
			excludeMatter,
		)
		if err != nil {
			return nil, nil, 0, err
		}
		if len(rawCov) > 0 {
			rawCovers = append(rawCovers, rawCov)
		}
		totalWords += bookWords
		sections = append(sections, sec)
	}
	return sections, rawCovers, totalWords, nil
}

func buildSingleOmnibusSection(
	proj *storage.Project,
	bIdx int,
	meta epubMeta,
	cfg epubResolvedConfig,
	includeBookCovers, excludeMatter bool,
) (omnibusBookSection, []byte, int, error) {
	chapters, err := proj.LoadAllChapters()
	if err != nil {
		return omnibusBookSection{}, nil, 0, fmt.Errorf("interop: load chapters for %q: %w", proj.Manifest.Title, err)
	}
	prefix := fmt.Sprintf("b%03d-", bIdx)
	matterBundle, err := buildEPUBMatterFiles(proj, prefix, meta.language, excludeMatter)
	if err != nil {
		return omnibusBookSection{}, nil, 0, fmt.Errorf("interop: load matter for %q: %w", proj.Manifest.Title, err)
	}

	bookNum := resolveEPUBBookNumber(proj, 0)
	if bookNum <= 0 {
		bookNum = bIdx
	}
	bookTitle := firstNonEmptyStr(proj.Manifest.Title, fmt.Sprintf("Book %d", bookNum))
	bookAuthor := strings.TrimSpace(proj.Manifest.Author)
	label := fmt.Sprintf("Book %d", bookNum)

	var rawCov []byte
	var coverID, coverHref, coverMIME string
	var coverData []byte
	if data, ext, mime, ok := loadProjectCoverBytes(proj); ok {
		rawCov = data
		if includeBookCovers {
			coverID = fmt.Sprintf("b%03d-cover-img", bIdx)
			coverHref = fmt.Sprintf("b%03d-cover%s", bIdx, ext)
			coverMIME = mime
			coverData = data
		}
	}

	chFiles := make([]epubChapterFile, 0, len(chapters))
	bookWords := 0
	for cIdx, ch := range chapters {
		cNum := cIdx + 1
		chTitle := strings.TrimSpace(ch.Title)
		if chTitle == "" {
			chTitle = fmt.Sprintf("Chapter %d", cNum)
		}
		chFiles = append(chFiles, epubChapterFile{
			id:           fmt.Sprintf("b%03d-ch%03d", bIdx, cNum),
			href:         fmt.Sprintf("b%03d-ch-%03d.xhtml", bIdx, cNum),
			title:        chTitle,
			navLabel:     chTitle,
			includeInTOC: true,
			content:      renderEPUBChapterXHTML(ch, chTitle, meta.language, cfg, cIdx == 0, excludeMatter),
		})
		bookWords += ch.WordCount
	}

	partAuthor := ""
	if bookAuthor != "" && !strings.EqualFold(bookAuthor, meta.author) {
		partAuthor = bookAuthor
	}
	sec := omnibusBookSection{
		bookNum:    bookNum,
		label:      label,
		title:      bookTitle,
		subtitle:   strings.TrimSpace(proj.Manifest.Subtitle),
		author:     partAuthor,
		partID:     fmt.Sprintf("b%03d-part", bIdx),
		partHref:   fmt.Sprintf("b%03d-part.xhtml", bIdx),
		coverID:    coverID,
		coverHref:  coverHref,
		coverMIME:  coverMIME,
		coverData:  coverData,
		frontFiles: matterBundle.front,
		chapters:   chFiles,
		backFiles:  matterBundle.back,
	}
	sec.partXHTML = renderOmnibusPartXHTML(sec, meta.language)
	return sec, rawCov, bookWords, nil
}

func loadProjectCoverBytes(proj *storage.Project) ([]byte, string, string, bool) {
	if proj == nil {
		return nil, "", "", false
	}
	spec := strings.TrimSpace(proj.Manifest.CoverImage)
	if spec == "" {
		spec = strings.TrimSpace(proj.EffectiveEPUBConfig().CoverImage)
	}
	if spec == "" {
		return nil, "", "", false
	}
	resolved, ok := resolveExistingAssetPath(proj, spec)
	if !ok {
		return nil, "", "", false
	}
	ext := strings.ToLower(filepath.Ext(resolved))
	mime, ok := coverImageMIMEType(ext)
	if !ok {
		return nil, "", "", false
	}
	data, err := os.ReadFile(resolved)
	if err != nil {
		return nil, "", "", false
	}
	return data, ext, mime, true
}

func attachOmnibusCompositeCover(
	cfg *epubResolvedConfig,
	meta epubMeta,
	opts OmnibusExportOptions,
	rawBookCovers [][]byte,
) error {
	if !cfg.includeCover || cfg.coverHref != "" || !boolOrTrue(opts.CompositeCover) {
		return nil
	}
	coverJPEG, err := generateOmnibusCoverJPEG(omnibusCoverSpec{
		title:      meta.title,
		subtitle:   meta.subtitle,
		author:     meta.author,
		bookCovers: rawBookCovers,
		fontData:   cfg.embeddedFontData,
	})
	if err != nil {
		return err
	}
	cfg.coverHref = "cover.jpg"
	cfg.coverMIME = "image/jpeg"
	cfg.coverData = coverJPEG
	return nil
}

func countOmnibusChapters(sections []omnibusBookSection) int {
	n := 0
	for _, s := range sections {
		n += len(s.chapters)
	}
	return n
}

func renderOmnibusPartXHTML(sec omnibusBookSection, lang string) string {
	var sb strings.Builder
	sb.WriteString(`<?xml version="1.0" encoding="utf-8"?>` + "\n")
	sb.WriteString(`<!DOCTYPE html>` + "\n")
	fmt.Fprintf(
		&sb,
		`<html xmlns="http://www.w3.org/1999/xhtml" xmlns:epub="http://www.idpf.org/2007/ops" xml:lang="%s">`+"\n",
		stdhtml.EscapeString(lang),
	)
	fmt.Fprintf(
		&sb,
		"<head><meta charset=\"utf-8\"/><title>%s</title>"+
			"<link rel=\"stylesheet\" type=\"text/css\" href=\"style.css\"/></head>\n",
		stdhtml.EscapeString(sec.title),
	)
	sb.WriteString(`<body><section epub:type="part"><div class="part">` + "\n")
	fmt.Fprintf(
		&sb,
		`  <h1><span class="pl">%s</span><span class="pt">%s</span></h1>`+"\n",
		stdhtml.EscapeString(sec.label),
		stdhtml.EscapeString(sec.title),
	)
	if sec.subtitle != "" {
		fmt.Fprintf(&sb, `  <p class="sub">%s</p>`+"\n", stdhtml.EscapeString(sec.subtitle))
	}
	if sec.author != "" {
		fmt.Fprintf(&sb, `  <p class="byline">%s</p>`+"\n", stdhtml.EscapeString(sec.author))
	}
	if sec.coverHref != "" {
		fmt.Fprintf(
			&sb,
			`  <div class="part-cover"><img src="%s" alt="%s"/></div>`+"\n",
			stdhtml.EscapeString(sec.coverHref),
			stdhtml.EscapeString(sec.title),
		)
	}
	sb.WriteString("</div></section></body>\n</html>\n")
	return sb.String()
}

func renderOmnibusCSS(cfg epubResolvedConfig) string {
	return renderEPUBCSS(cfg) + `
.part { text-align: center; margin-top: 22%; }
.part h1 { margin: 0 0 1.2em; }
.part .pl { display: block; font-size: 0.8em; letter-spacing: 0.25em; }
.part .pt { display: block; margin-top: 0.8em; font-size: 1.6em; letter-spacing: 0.04em; text-transform: none; }
.part .sub { text-align: center; text-indent: 0; font-style: italic; margin-top: 0.4em; }
.part .byline { text-align: center; text-indent: 0; letter-spacing: 0.2em; text-transform: uppercase; font-size: 0.85em; margin-top: 1.2em; }
.part-cover { text-align: center; margin-top: 2em; }
.part-cover img { max-width: 55%; max-height: 45vh; border: 1px solid #888; }
`
}

func renderOmnibusNavXHTML(meta epubMeta, cfg epubResolvedConfig, sections []omnibusBookSection) string {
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
	for _, sec := range sections {
		fmt.Fprintf(
			&sb,
			"    <li><a href=\"%s\">%s: %s</a>\n      <ol>\n",
			sec.partHref,
			stdhtml.EscapeString(sec.label),
			stdhtml.EscapeString(sec.title),
		)
		for _, item := range omnibusSectionTOCEntries(sec) {
			fmt.Fprintf(&sb, "        <li><a href=\"%s\">%s</a></li>\n", item.href, stdhtml.EscapeString(item.navLabel))
		}
		sb.WriteString("      </ol>\n    </li>\n")
	}
	sb.WriteString("  </ol>\n</nav>\n")
	firstHref := ""
	if len(sections) > 0 {
		firstHref = sections[0].partHref
	}
	writeEPUBLandmarksNav(&sb, cfg, firstHref)
	sb.WriteString("</body>\n</html>\n")
	return sb.String()
}

func omnibusSectionTOCEntries(sec omnibusBookSection) []epubChapterFile {
	out := make([]epubChapterFile, 0, len(sec.frontFiles)+len(sec.chapters)+len(sec.backFiles))
	for _, fm := range sec.frontFiles {
		if fm.includeInTOC {
			out = append(out, fm)
		}
	}
	out = append(out, sec.chapters...)
	for _, bm := range sec.backFiles {
		if bm.includeInTOC {
			out = append(out, bm)
		}
	}
	return out
}

func renderOmnibusNCX(meta epubMeta, sections []omnibusBookSection) string {
	var sb strings.Builder
	sb.WriteString(`<?xml version="1.0" encoding="utf-8"?>` + "\n")
	sb.WriteString(`<ncx xmlns="http://www.daisy.org/z3986/2005/ncx/" version="2005-1">` + "\n")
	sb.WriteString("<head>\n")
	fmt.Fprintf(&sb, `  <meta name="dtb:uid" content="%s"/>`+"\n", stdhtml.EscapeString(meta.id))
	sb.WriteString("</head>\n")
	fmt.Fprintf(&sb, "<docTitle><text>%s</text></docTitle>\n", stdhtml.EscapeString(meta.title))
	sb.WriteString("<navMap>\n")
	playOrder := 1
	for _, sec := range sections {
		fmt.Fprintf(&sb, "  <navPoint id=\"%s\" playOrder=\"%d\">\n", sec.partID, playOrder)
		playOrder++
		fmt.Fprintf(
			&sb,
			"    <navLabel><text>%s: %s</text></navLabel>\n",
			stdhtml.EscapeString(sec.label),
			stdhtml.EscapeString(sec.title),
		)
		fmt.Fprintf(&sb, "    <content src=\"%s\"/>\n", sec.partHref)
		for _, item := range omnibusSectionTOCEntries(sec) {
			fmt.Fprintf(&sb, "    <navPoint id=\"%s\" playOrder=\"%d\">\n", item.id, playOrder)
			playOrder++
			fmt.Fprintf(&sb, "      <navLabel><text>%s</text></navLabel>\n", stdhtml.EscapeString(item.navLabel))
			fmt.Fprintf(&sb, "      <content src=\"%s\"/>\n", item.href)
			sb.WriteString("    </navPoint>\n")
		}
		sb.WriteString("  </navPoint>\n")
	}
	sb.WriteString("</navMap>\n</ncx>\n")
	return sb.String()
}

func writeOmnibusEntries(
	zw *zip.Writer,
	meta epubMeta,
	cfg epubResolvedConfig,
	sections []omnibusBookSection,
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
		{epubStyleCSS, renderOmnibusCSS(cfg)},
		{epubNavXHTML, renderOmnibusNavXHTML(meta, cfg, sections)},
		{epubTOCNCX, renderOmnibusNCX(meta, sections)},
		{epubContentOPF, renderOmnibusOPF(meta, cfg, sections)},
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
	return writeOmnibusBookSectionEntries(zw, sections)
}

func writeOmnibusBookSectionEntries(zw *zip.Writer, sections []omnibusBookSection) error {
	for _, sec := range sections {
		if err := writeZipTextEntry(zw, "OEBPS/"+sec.partHref, sec.partXHTML); err != nil {
			return err
		}
		if sec.coverHref != "" {
			if err := writeZipBinaryEntry(zw, "OEBPS/"+sec.coverHref, sec.coverData); err != nil {
				return err
			}
		}
		for _, group := range [][]epubChapterFile{sec.frontFiles, sec.chapters, sec.backFiles} {
			for _, item := range group {
				if err := writeZipTextEntry(zw, "OEBPS/"+item.href, item.content); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func renderOmnibusOPF(meta epubMeta, cfg epubResolvedConfig, sections []omnibusBookSection) string {
	var sb strings.Builder
	sb.WriteString(`<?xml version="1.0" encoding="utf-8"?>` + "\n")
	sb.WriteString(`<package xmlns="http://www.idpf.org/2007/opf" unique-identifier="bookid" version="3.0">` + "\n")
	writeEPUBOPFMetadata(&sb, meta, cfg)
	writeOmnibusOPFManifest(&sb, cfg, sections)
	writeOmnibusOPFSpineAndGuide(&sb, cfg, sections)
	sb.WriteString("</package>\n")
	return sb.String()
}

func writeOmnibusOPFManifest(sb *strings.Builder, cfg epubResolvedConfig, sections []omnibusBookSection) {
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
	for _, sec := range sections {
		fmt.Fprintf(
			sb,
			`    <item id="%s" href="%s" media-type="application/xhtml+xml"/>`+"\n",
			sec.partID,
			sec.partHref,
		)
		if sec.coverHref != "" {
			fmt.Fprintf(
				sb,
				`    <item id="%s" href="%s" media-type="%s"/>`+"\n",
				sec.coverID,
				stdhtml.EscapeString(sec.coverHref),
				stdhtml.EscapeString(sec.coverMIME),
			)
		}
		for _, group := range [][]epubChapterFile{sec.frontFiles, sec.chapters, sec.backFiles} {
			for _, item := range group {
				fmt.Fprintf(
					sb,
					`    <item id="%s" href="%s" media-type="application/xhtml+xml"/>`+"\n",
					item.id,
					item.href,
				)
			}
		}
	}
	sb.WriteString("  </manifest>\n")
}

func writeOmnibusOPFSpineAndGuide(sb *strings.Builder, cfg epubResolvedConfig, sections []omnibusBookSection) {
	sb.WriteString("  <spine toc=\"ncx\">\n")
	if cfg.coverHref != "" {
		sb.WriteString(`    <itemref idref="cover" linear="no"/>` + "\n")
	}
	if cfg.includeTitlePage {
		sb.WriteString(`    <itemref idref="titlepage"/>` + "\n")
	}
	if cfg.includeTOCPage {
		sb.WriteString(`    <itemref idref="nav"/>` + "\n")
	}
	for _, sec := range sections {
		fmt.Fprintf(sb, `    <itemref idref="%s"/>`+"\n", sec.partID)
		for _, group := range [][]epubChapterFile{sec.frontFiles, sec.chapters, sec.backFiles} {
			for _, item := range group {
				fmt.Fprintf(sb, `    <itemref idref="%s"/>`+"\n", item.id)
			}
		}
	}
	sb.WriteString("  </spine>\n  <guide>\n")
	if cfg.coverHref != "" {
		sb.WriteString(`    <reference type="cover" title="Cover" href="cover.xhtml"/>` + "\n")
	}
	if cfg.includeTitlePage {
		sb.WriteString(`    <reference type="title-page" title="Title Page" href="title.xhtml"/>` + "\n")
	}
	sb.WriteString(`    <reference type="toc" title="Table of Contents" href="nav.xhtml"/>` + "\n")
	if len(sections) > 0 {
		fmt.Fprintf(sb, `    <reference type="text" title="Beginning" href="%s"/>`+"\n", sections[0].partHref)
	}
	sb.WriteString("  </guide>\n")
}
