package interop_test

import (
	"encoding/xml"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/darkliquid/novel/pkg/core"
	"github.com/darkliquid/novel/pkg/interop"
	"github.com/darkliquid/novel/pkg/storage"
)

func seedParatextBook(t *testing.T, dir, title string) *storage.Project {
	t.Helper()
	proj, err := storage.InitProject(dir, title, "Jane Author", core.ProseFormatNEOHTML)
	if err != nil {
		t.Fatalf("InitProject(%q): %v", title, err)
	}

	chID := proj.Manifest.ChapterOrder[0]
	proj.Manifest.ChapterTitles[chID] = "Chapter 1"
	if err := proj.SaveManifest(); err != nil {
		t.Fatalf("SaveManifest: %v", err)
	}
	if _, err := proj.SaveChapter(chID, []core.Scene{{
		ID: chID + "#s1",
		Paragraphs: []core.Paragraph{{
			HTML:      `<p>Harbor lanterns flickered through fog.</p>`,
			PlainText: `Harbor lanterns flickered through fog.`,
		}},
	}}); err != nil {
		t.Fatalf("SaveChapter: %v", err)
	}
	if err := proj.SetChapterEpigraph(chID, core.ChapterEpigraph{
		Text:        "Beware the tide.",
		Attribution: "Harbour Log",
	}); err != nil {
		t.Fatalf("SetChapterEpigraph: %v", err)
	}

	matterSeeds := []struct {
		placement core.MatterPlacement
		entry     core.MatterEntry
		content   string
	}{
		{
			placement: core.MatterFront,
			entry: core.MatterEntry{
				ID:   "copyright",
				Kind: core.MatterCopyright,
			},
			content: "<p>Copyright 2026 Jane Author. All rights reserved.</p>",
		},
		{
			placement: core.MatterFront,
			entry: core.MatterEntry{
				ID:   "dedication",
				Kind: core.MatterDedication,
			},
			content: "<p>For everyone who keeps the lighthouse lit.</p>",
		},
		{
			placement: core.MatterFront,
			entry: core.MatterEntry{
				ID:          "epigraph",
				Kind:        core.MatterEpigraph,
				Attribution: "Old Sailor's Almanac",
			},
			content: "<p>The sea forgets nothing.</p>",
		},
		{
			placement: core.MatterFront,
			entry: core.MatterEntry{
				ID:          "foreword",
				Kind:        core.MatterForeword,
				Title:       "Foreword",
				Attribution: "Guest Author",
			},
			content: "<p>Welcome to the harbor chronicle.</p><p>Read slowly by lamplight.</p>",
		},
		{
			placement: core.MatterBack,
			entry: core.MatterEntry{
				ID:    "afterword",
				Kind:  core.MatterAfterword,
				Title: "Afterword",
			},
			content: "<p>Thank you for sailing with us.</p>",
		},
	}

	for _, seed := range matterSeeds {
		if _, err := proj.CreateMatter(seed.placement, seed.entry, seed.content, false); err != nil {
			t.Fatalf("CreateMatter(%q): %v", seed.entry.ID, err)
		}
	}

	if _, err := proj.RecalcWordCount(); err != nil {
		t.Fatalf("RecalcWordCount: %v", err)
	}
	return proj
}

func assertSubstringsInOrder(t *testing.T, label, haystack string, needles ...string) {
	t.Helper()
	pos := 0
	for _, needle := range needles {
		idx := strings.Index(haystack[pos:], needle)
		if idx < 0 {
			t.Fatalf("%s: expected %q after offset %d in:\n%s", label, needle, pos, haystack)
		}
		pos += idx + len(needle)
	}
}

func assertWellFormedEPUBXML(t *testing.T, entries map[string]string) {
	t.Helper()
	for name, body := range entries {
		if !strings.HasSuffix(name, ".xhtml") &&
			!strings.HasSuffix(name, ".opf") &&
			!strings.HasSuffix(name, ".ncx") &&
			!strings.HasSuffix(name, ".xml") {
			continue
		}
		var doc any
		if err := xml.Unmarshal([]byte(body), &doc); err != nil {
			t.Fatalf("EPUB entry %q is not well-formed XML: %v\n%s", name, err, body)
		}
	}
}

func TestEPUB3OmnibusAndMarkdownExportsWithParatext(t *testing.T) {
	t.Parallel()

	t.Run("SingleBookEPUBWithParatextAndLandmarks", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		proj := seedParatextBook(t, filepath.Join(dir, "book"), "Tidewater")

		epubPath := filepath.Join(dir, "tidewater.epub")
		words, err := interop.ExportEPUB(proj, epubPath, interop.EPUBExportOptions{})
		if err != nil {
			t.Fatalf("ExportEPUB failed: %v", err)
		}
		if words != 5 {
			t.Fatalf("expected narrative word count strictly 5 (paratext excluded), got %d", words)
		}

		entries := readAllEPUBEntries(t, epubPath)
		assertWellFormedEPUBXML(t, entries)

		opf := entries["OEBPS/content.opf"]
		assertSubstringsInOrder(t, "content.opf spine", opf,
			`<itemref idref="titlepage"/>`,
			`<itemref idref="fm001"/>`,
			`<itemref idref="fm002"/>`,
			`<itemref idref="fm003"/>`,
			`<itemref idref="nav"/>`,
			`<itemref idref="fm004"/>`,
			`<itemref idref="ch001"/>`,
			`<itemref idref="bm001"/>`,
		)
		if !strings.Contains(opf, `<reference type="text" title="Beginning" href="ch-001.xhtml"/>`) {
			t.Fatalf("expected guide Beginning reference to ch-001.xhtml in content.opf:\n%s", opf)
		}

		nav := entries["OEBPS/nav.xhtml"]
		assertSubstringsInOrder(t, "nav.xhtml TOC", nav,
			`<a href="fm-004.xhtml">Foreword</a>`,
			`<a href="ch-001.xhtml">Chapter 1</a>`,
			`<a href="bm-001.xhtml">Afterword</a>`,
		)
		for _, omitted := range []string{"fm-001.xhtml", "fm-002.xhtml", "fm-003.xhtml"} {
			if strings.Contains(nav, omitted) {
				t.Fatalf("expected pre-TOC matter %q omitted from nav.xhtml:\n%s", omitted, nav)
			}
		}
		if !strings.Contains(nav, `<nav epub:type="landmarks" hidden="hidden">`) {
			t.Fatalf("expected landmarks nav in nav.xhtml:\n%s", nav)
		}
		if !strings.Contains(nav, `epub:type="bodymatter" href="ch-001.xhtml"`) {
			t.Fatalf("expected bodymatter landmark pointing to ch-001.xhtml in nav.xhtml:\n%s", nav)
		}

		ncx := entries["OEBPS/toc.ncx"]
		assertSubstringsInOrder(t, "toc.ncx", ncx,
			`<text>Foreword</text>`,
			`<text>Chapter 1</text>`,
			`<text>Afterword</text>`,
		)
		for _, omitted := range []string{"Copyright", "Dedication", "Epigraph"} {
			if strings.Contains(ncx, omitted) {
				t.Fatalf("expected pre-TOC %q omitted from toc.ncx:\n%s", omitted, ncx)
			}
		}

		fm1 := entries["OEBPS/fm-001.xhtml"]
		if !strings.Contains(fm1, `epub:type="copyright-page"`) {
			t.Fatalf("expected copyright-page epub:type in fm-001.xhtml:\n%s", fm1)
		}
		if strings.Contains(fm1, "<h1") || strings.Contains(fm1, "dropcap") {
			t.Fatalf("expected no h1 and no dropcap in copyright fm-001.xhtml:\n%s", fm1)
		}

		fm2 := entries["OEBPS/fm-002.xhtml"]
		if !strings.Contains(fm2, `epub:type="dedication"`) {
			t.Fatalf("expected dedication epub:type in fm-002.xhtml:\n%s", fm2)
		}
		if strings.Contains(fm2, "<h1") || strings.Contains(fm2, "dropcap") {
			t.Fatalf("expected no h1 and no dropcap in dedication fm-002.xhtml:\n%s", fm2)
		}

		fm3 := entries["OEBPS/fm-003.xhtml"]
		if !strings.Contains(fm3, `epub:type="epigraph"`) {
			t.Fatalf("expected epigraph epub:type in fm-003.xhtml:\n%s", fm3)
		}
		if strings.Contains(fm3, "<h1") || strings.Contains(fm3, "dropcap") {
			t.Fatalf("expected no h1 and no dropcap in epigraph fm-003.xhtml:\n%s", fm3)
		}
		if !strings.Contains(fm3, `class="epigraph-attr"`) || !strings.Contains(fm3, "— Old Sailor's Almanac") {
			t.Fatalf("expected right-aligned epigraph-attr in fm-003.xhtml:\n%s", fm3)
		}

		fm4 := entries["OEBPS/fm-004.xhtml"]
		if !strings.Contains(fm4, `epub:type="foreword"`) ||
			!strings.Contains(fm4, `<h1>Foreword</h1>`) ||
			!strings.Contains(fm4, `<p class="byline">Guest Author</p>`) {
			t.Fatalf("expected foreword semantics, h1, and byline in fm-004.xhtml:\n%s", fm4)
		}
		if strings.Contains(fm4, "dropcap") {
			t.Fatalf("expected no dropcap in foreword fm-004.xhtml:\n%s", fm4)
		}

		ch1 := entries["OEBPS/ch-001.xhtml"]
		if !strings.Contains(ch1, `epub:type="chapter bodymatter"`) {
			t.Fatalf("expected chapter bodymatter epub:type in ch-001.xhtml:\n%s", ch1)
		}
		if !strings.Contains(ch1, `<div class="chapter-epigraph" epub:type="epigraph">`) ||
			!strings.Contains(ch1, "Beware the tide.") ||
			!strings.Contains(ch1, "— Harbour Log") {
			t.Fatalf("expected chapter epigraph block in ch-001.xhtml:\n%s", ch1)
		}
		if !strings.Contains(ch1, `<span class="dropcap">H</span>arbor`) {
			t.Fatalf("expected dropcap preserved on Scene 1 opening paragraph in ch-001.xhtml:\n%s", ch1)
		}

		css := entries["OEBPS/style.css"]
		for _, wantCSS := range []string{
			".matter-copyright", ".matter-dedication", ".matter-epigraph",
			".epigraph-block", ".epigraph-attr", ".matter p.byline", ".chapter-epigraph",
		} {
			if !strings.Contains(css, wantCSS) {
				t.Fatalf("expected %q in style.css:\n%s", wantCSS, css)
			}
		}
		foundRightAlignedAttr := false
		for line := range strings.SplitSeq(css, "\n") {
			if strings.Contains(line, ".epigraph-block p.epigraph-attr") &&
				strings.Contains(line, "text-align: right") {
				foundRightAlignedAttr = true
				break
			}
		}
		if !foundRightAlignedAttr {
			t.Fatalf("expected .epigraph-block p.epigraph-attr rule with text-align: right in style.css:\n%s", css)
		}
	})

	t.Run("SingleBookEPUBIncludeInTOCOverrideAndMultiLineEscaping", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		proj := seedParatextBook(t, filepath.Join(dir, "book"), "Tidewater")

		includeTrue := true
		if _, err := proj.UpdateMatterMeta(
			"dedication",
			core.MatterFront,
			core.MatterDedication,
			"Dedication",
			"",
			&includeTrue,
		); err != nil {
			t.Fatalf("UpdateMatterMeta: %v", err)
		}

		chID := proj.Manifest.ChapterOrder[0]
		if err := proj.SetChapterEpigraph(chID, core.ChapterEpigraph{
			Text:        "First <line> & more\nSecond line > third\n\nSecond stanza",
			Attribution: "Log & Ledger <1899>",
		}); err != nil {
			t.Fatalf("SetChapterEpigraph: %v", err)
		}

		epubPath := filepath.Join(dir, "override.epub")
		if _, err := interop.ExportEPUB(proj, epubPath, interop.EPUBExportOptions{}); err != nil {
			t.Fatalf("ExportEPUB failed: %v", err)
		}

		entries := readAllEPUBEntries(t, epubPath)
		assertWellFormedEPUBXML(t, entries)
		nav := entries["OEBPS/nav.xhtml"]
		assertSubstringsInOrder(t, "nav.xhtml with override", nav,
			`<a href="fm-002.xhtml">Dedication</a>`,
			`<a href="fm-004.xhtml">Foreword</a>`,
			`<a href="ch-001.xhtml">Chapter 1</a>`,
			`<a href="bm-001.xhtml">Afterword</a>`,
		)
		if strings.Contains(nav, "fm-001.xhtml") || strings.Contains(nav, "fm-003.xhtml") {
			t.Fatalf("expected non-overridden pre-TOC matter still omitted from nav.xhtml:\n%s", nav)
		}

		ncx := entries["OEBPS/toc.ncx"]
		assertSubstringsInOrder(t, "toc.ncx with override", ncx,
			`<text>Dedication</text>`,
			`<text>Foreword</text>`,
			`<text>Chapter 1</text>`,
			`<text>Afterword</text>`,
		)

		ch1 := entries["OEBPS/ch-001.xhtml"]
		if !strings.Contains(
			ch1,
			`<p class="epigraph-text">First &lt;line&gt; &amp; more<br/>Second line &gt; third</p>`,
		) {
			t.Fatalf("expected multi-line <br/> and XML-escaped epigraph text in ch-001.xhtml:\n%s", ch1)
		}
		if !strings.Contains(ch1, `<p class="epigraph-text">Second stanza</p>`) {
			t.Fatalf("expected second epigraph paragraph in ch-001.xhtml:\n%s", ch1)
		}
		if !strings.Contains(ch1, `<p class="epigraph-attr">— Log &amp; Ledger &lt;1899&gt;</p>`) {
			t.Fatalf("expected XML-escaped epigraph attribution in ch-001.xhtml:\n%s", ch1)
		}
	})

	t.Run("SingleBookEPUBExcludeMatter", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		proj := seedParatextBook(t, filepath.Join(dir, "book"), "Tidewater")

		epubPath := filepath.Join(dir, "excluded.epub")
		words, err := interop.ExportEPUB(proj, epubPath, interop.EPUBExportOptions{
			ExcludeMatter: true,
		})
		if err != nil {
			t.Fatalf("ExportEPUB(ExcludeMatter: true) failed: %v", err)
		}
		if words != 5 {
			t.Fatalf("expected 5 words, got %d", words)
		}

		entries := readAllEPUBEntries(t, epubPath)
		for name := range entries {
			if strings.Contains(name, "fm-") || strings.Contains(name, "bm-") {
				t.Fatalf("expected no matter files when ExcludeMatter=true, found %q", name)
			}
		}
		ch1 := entries["OEBPS/ch-001.xhtml"]
		if strings.Contains(ch1, "chapter-epigraph") || strings.Contains(ch1, "Beware the tide.") {
			t.Fatalf("expected chapter epigraph omitted when ExcludeMatter=true:\n%s", ch1)
		}
		opf := entries["OEBPS/content.opf"]
		if strings.Contains(opf, "fm001") || strings.Contains(opf, "bm001") {
			t.Fatalf("expected no matter refs in content.opf when ExcludeMatter=true:\n%s", opf)
		}
	})

	t.Run("MarkdownExportWithAndWithoutMatter", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		proj := seedParatextBook(t, filepath.Join(dir, "book"), "Tidewater")

		mdPath := filepath.Join(dir, "full.md")
		words, err := interop.ExportMarkdown(proj, mdPath)
		if err != nil {
			t.Fatalf("ExportMarkdown failed: %v", err)
		}
		if words != 5 {
			t.Fatalf("expected ExportMarkdown narrative word count 5, got %d", words)
		}
		rawBytes, err := os.ReadFile(mdPath)
		if err != nil {
			t.Fatal(err)
		}
		md := string(rawBytes)
		assertSubstringsInOrder(t, "full markdown", md,
			"# Tidewater",
			"Copyright 2026 Jane Author.",
			"For everyone who keeps the lighthouse lit.",
			"The sea forgets nothing.",
			"## Foreword",
			"Guest Author",
			"## Chapter 1",
			"> *Beware the tide.*",
			"> — Harbour Log",
			"Harbor lanterns flickered through fog.",
			"## Afterword",
			"Thank you for sailing with us.",
		)

		excludedPath := filepath.Join(dir, "excluded.md")
		exWords, err := interop.ExportMarkdownWithOptions(proj, excludedPath, interop.MarkdownExportOptions{
			ExcludeMatter: true,
		})
		if err != nil {
			t.Fatalf("ExportMarkdownWithOptions(ExcludeMatter: true) failed: %v", err)
		}
		if exWords != 5 {
			t.Fatalf("expected ExportMarkdownWithOptions word count 5, got %d", exWords)
		}
		exBytes, err := os.ReadFile(excludedPath)
		if err != nil {
			t.Fatal(err)
		}
		exMD := string(exBytes)
		for _, forbidden := range []string{
			"Copyright 2026", "lighthouse lit", "sea forgets nothing",
			"## Foreword", "Beware the tide.", "Harbour Log", "## Afterword",
		} {
			if strings.Contains(exMD, forbidden) {
				t.Fatalf("expected %q omitted when ExcludeMatter=true:\n%s", forbidden, exMD)
			}
		}
		if !strings.Contains(exMD, "Harbor lanterns flickered through fog.") {
			t.Fatalf("expected narrative prose preserved when ExcludeMatter=true:\n%s", exMD)
		}
	})

	t.Run("OmnibusEPUBWithAndWithoutMatter", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		b1 := seedParatextBook(t, filepath.Join(dir, "book1"), "Tidewater")
		b2 := seedParatextBook(t, filepath.Join(dir, "book2"), "Breakwater")

		omnibusPath := filepath.Join(dir, "omnibus.epub")
		words, err := interop.ExportOmnibusEPUB(
			[]*storage.Project{b1, b2},
			omnibusPath,
			interop.OmnibusExportOptions{
				Title:  "Harbor Duology",
				Series: "Harbor Duology",
			},
		)
		if err != nil {
			t.Fatalf("ExportOmnibusEPUB failed: %v", err)
		}
		if words != 10 {
			t.Fatalf("expected omnibus narrative word count 10, got %d", words)
		}

		entries := readAllEPUBEntries(t, omnibusPath)
		assertWellFormedEPUBXML(t, entries)
		for _, wantFile := range []string{
			"OEBPS/b001-fm-001.xhtml",
			"OEBPS/b001-fm-004.xhtml",
			"OEBPS/b001-ch-001.xhtml",
			"OEBPS/b001-bm-001.xhtml",
			"OEBPS/b002-fm-001.xhtml",
			"OEBPS/b002-bm-001.xhtml",
		} {
			if _, ok := entries[wantFile]; !ok {
				t.Fatalf("expected %q in omnibus EPUB", wantFile)
			}
		}

		opf := entries["OEBPS/content.opf"]
		assertSubstringsInOrder(t, "omnibus content.opf manifest", opf,
			`id="b001-part"`,
			`id="b001-fm001"`,
			`id="b001-fm004"`,
			`id="b001-ch001"`,
			`id="b001-bm001"`,
			`id="b002-part"`,
			`id="b002-fm001"`,
			`id="b002-ch001"`,
			`id="b002-bm001"`,
		)
		assertSubstringsInOrder(t, "omnibus content.opf spine", opf,
			`<itemref idref="b001-part"/>`,
			`<itemref idref="b001-fm001"/>`,
			`<itemref idref="b001-fm004"/>`,
			`<itemref idref="b001-ch001"/>`,
			`<itemref idref="b001-bm001"/>`,
			`<itemref idref="b002-part"/>`,
			`<itemref idref="b002-fm001"/>`,
			`<itemref idref="b002-ch001"/>`,
			`<itemref idref="b002-bm001"/>`,
		)

		nav := entries["OEBPS/nav.xhtml"]
		assertSubstringsInOrder(t, "omnibus nav.xhtml", nav,
			"Book 1: Tidewater",
			`<a href="b001-fm-004.xhtml">Foreword</a>`,
			`<a href="b001-ch-001.xhtml">Chapter 1</a>`,
			`<a href="b001-bm-001.xhtml">Afterword</a>`,
			"Book 2: Breakwater",
			`<a href="b002-fm-004.xhtml">Foreword</a>`,
			`<a href="b002-ch-001.xhtml">Chapter 1</a>`,
			`<a href="b002-bm-001.xhtml">Afterword</a>`,
		)
		if strings.Contains(nav, "b001-fm-001.xhtml") || strings.Contains(nav, "b002-fm-002.xhtml") {
			t.Fatalf("expected non-TOC pre-TOC matter omitted from omnibus nav.xhtml:\n%s", nav)
		}

		ncx := entries["OEBPS/toc.ncx"]
		assertSubstringsInOrder(t, "omnibus toc.ncx", ncx,
			"Book 1: Tidewater",
			`<content src="b001-fm-004.xhtml"/>`,
			`<content src="b001-ch-001.xhtml"/>`,
			`<content src="b001-bm-001.xhtml"/>`,
		)
		if strings.Contains(ncx, "b001-fm-001.xhtml") {
			t.Fatalf("expected non-TOC pre-TOC matter omitted from omnibus toc.ncx:\n%s", ncx)
		}

		b1Ch1 := entries["OEBPS/b001-ch-001.xhtml"]
		if !strings.Contains(b1Ch1, `<div class="chapter-epigraph" epub:type="epigraph">`) ||
			!strings.Contains(b1Ch1, "Beware the tide.") {
			t.Fatalf("expected chapter epigraph in omnibus b001-ch-001.xhtml:\n%s", b1Ch1)
		}

		excludedOmnibus := filepath.Join(dir, "omnibus-excluded.epub")
		exWords, err := interop.ExportOmnibusEPUB(
			[]*storage.Project{b1, b2},
			excludedOmnibus,
			interop.OmnibusExportOptions{
				Title:         "Harbor Duology",
				ExcludeMatter: true,
			},
		)
		if err != nil {
			t.Fatalf("ExportOmnibusEPUB(ExcludeMatter: true) failed: %v", err)
		}
		if exWords != 10 {
			t.Fatalf("expected 10 words, got %d", exWords)
		}
		exEntries := readAllEPUBEntries(t, excludedOmnibus)
		for name := range exEntries {
			if strings.Contains(name, "-fm-") || strings.Contains(name, "-bm-") {
				t.Fatalf("expected no matter files in omnibus when ExcludeMatter=true, found %q", name)
			}
		}
		if strings.Contains(exEntries["OEBPS/b001-ch-001.xhtml"], "chapter-epigraph") {
			t.Fatalf("expected chapter epigraph omitted in omnibus when ExcludeMatter=true")
		}
	})

	t.Run("MarkdownProjectFormatExportWithParatext", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		proj, err := storage.InitProject(
			filepath.Join(dir, "md-book"),
			"Beacon Notes",
			"Jane Author",
			core.ProseFormatMarkdown,
		)
		if err != nil {
			t.Fatalf("InitProject(markdown): %v", err)
		}

		chID := proj.Manifest.ChapterOrder[0]
		proj.Manifest.ChapterTitles[chID] = "Chapter 1"
		if err := proj.SaveManifest(); err != nil {
			t.Fatalf("SaveManifest: %v", err)
		}
		if err := os.WriteFile(
			proj.ChapterPath(chID),
			[]byte("<https://example.com/log>\n\nThe *lantern* glowed **brightly** across the pier.\n"),
			0o600,
		); err != nil {
			t.Fatalf("write markdown chapter: %v", err)
		}
		if err := proj.SetChapterEpigraph(chID, core.ChapterEpigraph{
			Text:        "Keep the lamp trimmed.",
			Attribution: "Keeper's Manual",
		}); err != nil {
			t.Fatalf("SetChapterEpigraph: %v", err)
		}
		if _, err := proj.CreateMatter(
			core.MatterFront,
			core.MatterEntry{ID: "copyright", Kind: core.MatterCopyright},
			"<https://example.com>\n\nCopyright **2026** *Jane Author*.",
			true,
		); err != nil {
			t.Fatalf("CreateMatter(copyright): %v", err)
		}
		if _, err := proj.CreateMatter(
			core.MatterBack,
			core.MatterEntry{ID: "afterword", Kind: core.MatterAfterword},
			"Notes live at <https://example.com/notes> with *extra* maps.",
			true,
		); err != nil {
			t.Fatalf("CreateMatter(afterword): %v", err)
		}

		mdPath := filepath.Join(dir, "beacon.md")
		words, err := interop.ExportMarkdown(proj, mdPath)
		if err != nil {
			t.Fatalf("ExportMarkdown(markdown project): %v", err)
		}
		if words == 0 {
			t.Fatal("expected non-zero narrative word count")
		}
		rawMD, err := os.ReadFile(mdPath)
		if err != nil {
			t.Fatal(err)
		}
		md := string(rawMD)
		assertSubstringsInOrder(t, "markdown-format project export", md,
			"## Copyright",
			"<https://example.com>",
			"Copyright **2026** *Jane Author*.",
			"## Chapter 1",
			"> *Keep the lamp trimmed.*",
			"> — Keeper's Manual",
			"<https://example.com/log>",
			"The *lantern* glowed **brightly** across the pier.",
			"## Afterword",
			"Notes live at <https://example.com/notes> with *extra* maps.",
		)

		epubPath := filepath.Join(dir, "beacon.epub")
		epubWords, err := interop.ExportEPUB(proj, epubPath, interop.EPUBExportOptions{})
		if err != nil {
			t.Fatalf("ExportEPUB(markdown project): %v", err)
		}
		if epubWords != words {
			t.Fatalf("expected matching word counts between Markdown (%d) and EPUB (%d)", words, epubWords)
		}
		entries := readAllEPUBEntries(t, epubPath)
		assertWellFormedEPUBXML(t, entries)
		if !strings.Contains(entries["OEBPS/fm-001.xhtml"], "<strong>2026</strong>") {
			t.Fatalf("expected markdown bold rendered in EPUB copyright:\n%s", entries["OEBPS/fm-001.xhtml"])
		}
		if !strings.Contains(entries["OEBPS/ch-001.xhtml"], "<em>lantern</em>") {
			t.Fatalf("expected markdown italic rendered in EPUB chapter:\n%s", entries["OEBPS/ch-001.xhtml"])
		}
		if !strings.Contains(entries["OEBPS/bm-001.xhtml"], "<em>extra</em>") {
			t.Fatalf("expected markdown italic rendered in EPUB back matter:\n%s", entries["OEBPS/bm-001.xhtml"])
		}
	})

	t.Run("AttributionLeadingDashesTOCOverrideFalseAndMultiChapterBodymatter", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		proj := seedParatextBook(t, filepath.Join(dir, "book"), "Tidewater")

		includeFalse := false
		if _, err := proj.UpdateMatterMeta(
			"foreword",
			core.MatterFront,
			core.MatterForeword,
			"Foreword",
			"Guest Author",
			&includeFalse,
		); err != nil {
			t.Fatalf("UpdateMatterMeta(foreword): %v", err)
		}
		if _, err := proj.UpdateMatterMeta(
			"afterword",
			core.MatterBack,
			core.MatterAfterword,
			"Afterword",
			"",
			&includeFalse,
		); err != nil {
			t.Fatalf("UpdateMatterMeta(afterword): %v", err)
		}
		if _, err := proj.UpdateMatterMeta(
			"epigraph",
			core.MatterFront,
			core.MatterEpigraph,
			"Epigraph",
			"— Em Dash Source",
			nil,
		); err != nil {
			t.Fatalf("UpdateMatterMeta(epigraph): %v", err)
		}

		ch1ID := proj.Manifest.ChapterOrder[0]
		if err := proj.SetChapterEpigraph(ch1ID, core.ChapterEpigraph{
			Text:        "First quote.",
			Attribution: "– En Dash Source",
		}); err != nil {
			t.Fatalf("SetChapterEpigraph(ch1): %v", err)
		}

		ch2ID, err := proj.CreateChapter("Chapter 2", "")
		if err != nil {
			t.Fatalf("CreateChapter: %v", err)
		}
		if _, err := proj.SaveChapter(ch2ID, []core.Scene{{
			ID: ch2ID + "#s1",
			Paragraphs: []core.Paragraph{{
				HTML:      `<p>Dawn rose over the outer shoals.</p>`,
				PlainText: `Dawn rose over the outer shoals.`,
			}},
		}}); err != nil {
			t.Fatalf("SaveChapter(ch2): %v", err)
		}
		if err := proj.SetChapterEpigraph(ch2ID, core.ChapterEpigraph{
			Text:        "Second quote.",
			Attribution: "- Hyphen Source",
		}); err != nil {
			t.Fatalf("SetChapterEpigraph(ch2): %v", err)
		}

		epubPath := filepath.Join(dir, "multi.epub")
		if _, err := interop.ExportEPUB(proj, epubPath, interop.EPUBExportOptions{}); err != nil {
			t.Fatalf("ExportEPUB failed: %v", err)
		}

		entries := readAllEPUBEntries(t, epubPath)
		assertWellFormedEPUBXML(t, entries)

		// Leading dashes preserved without double-prefixing.
		fm3 := entries["OEBPS/fm-003.xhtml"]
		if !strings.Contains(fm3, `<p class="epigraph-attr">— Em Dash Source</p>`) {
			t.Fatalf("expected em-dash attribution not double-prefixed:\n%s", fm3)
		}
		ch1 := entries["OEBPS/ch-001.xhtml"]
		if !strings.Contains(ch1, `<p class="epigraph-attr">– En Dash Source</p>`) {
			t.Fatalf("expected en-dash attribution not double-prefixed:\n%s", ch1)
		}
		ch2 := entries["OEBPS/ch-002.xhtml"]
		if !strings.Contains(ch2, `<p class="epigraph-attr">- Hyphen Source</p>`) {
			t.Fatalf("expected hyphen attribution not double-prefixed:\n%s", ch2)
		}

		// IncludeInTOC=false omits foreword/afterword from nav.xhtml and toc.ncx, while keeping spine entries.
		nav := entries["OEBPS/nav.xhtml"]
		if strings.Contains(nav, "fm-004.xhtml") || strings.Contains(nav, "bm-001.xhtml") {
			t.Fatalf("expected IncludeInTOC=false matter omitted from nav.xhtml:\n%s", nav)
		}
		ncx := entries["OEBPS/toc.ncx"]
		if strings.Contains(ncx, "Foreword") || strings.Contains(ncx, "Afterword") {
			t.Fatalf("expected IncludeInTOC=false matter omitted from toc.ncx:\n%s", ncx)
		}
		opf := entries["OEBPS/content.opf"]
		if !strings.Contains(opf, `<itemref idref="fm004"/>`) || !strings.Contains(opf, `<itemref idref="bm001"/>`) {
			t.Fatalf("expected IncludeInTOC=false matter retained in spine:\n%s", opf)
		}

		// Only Chapter 1 carries bodymatter; Chapter 2 uses plain chapter.
		if !strings.Contains(ch1, `<section epub:type="chapter bodymatter">`) {
			t.Fatalf("expected bodymatter on ch-001.xhtml:\n%s", ch1)
		}
		if !strings.Contains(ch2, `<section epub:type="chapter">`) || strings.Contains(ch2, "bodymatter") {
			t.Fatalf("expected plain chapter epub:type without bodymatter on ch-002.xhtml:\n%s", ch2)
		}
	})
}
