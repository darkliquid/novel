package interop_test

import (
	"archive/zip"
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/darkliquid/novel/pkg/bible"
	"github.com/darkliquid/novel/pkg/core"
	"github.com/darkliquid/novel/pkg/interop"
	"github.com/darkliquid/novel/pkg/storage"
)

func TestImportMondoWriteAndExportMarkdown(t *testing.T) {
	t.Parallel()
	src := t.TempDir()
	dst := filepath.Join(t.TempDir(), "imported-novel")

	for _, d := range []string{"cartes", "manuscrit"} {
		if err := os.MkdirAll(filepath.Join(src, d), 0o750); err != nil {
			t.Fatal(err)
		}
	}

	cosmos := `{
  "title": "Test Mondo",
  "plan": {
    "template": "libre",
    "chapters": [
      {"id": "ch1", "title": "The Beginning", "scenes": ["sc1"]}
    ]
  },
  "goals": {"total": 50000},
  "links": [{"id": "l1", "source": "c1", "target": "sc1", "label": "appears"}],
  "setups": {"l1": "sc1"}
}`
	if err := os.WriteFile(filepath.Join(src, "cosmos.json"), []byte(cosmos), 0o640); err != nil {
		t.Fatal(err)
	}
	charCard := "---\nid: c1\ntype: personnage\ntitle: \"Brandon Lee\"\nfiche: {\"role\":\"Hero\"}\n---\nWiry courier.\n"
	if err := os.WriteFile(filepath.Join(src, "cartes", "c1.md"), []byte(charCard), 0o640); err != nil {
		t.Fatal(err)
	}
	scCard := "---\nid: sc1\ntype: scene\ntitle: \"Opening\"\nfiche: {\"pov\":\"c1\",\"statut\":\"brouillon\",\"issue\":\"pire\"}\n---\n"
	if err := os.WriteFile(filepath.Join(src, "cartes", "sc1.md"), []byte(scCard), 0o640); err != nil {
		t.Fatal(err)
	}
	prose := "<span data-ia=\"abc\">[@Brandon Lee](cosmos:c1) stepped out into the rain.</span>\n"
	if err := os.WriteFile(filepath.Join(src, "manuscrit", "sc1.md"), []byte(prose), 0o640); err != nil {
		t.Fatal(err)
	}

	proj, res, err := interop.ImportMondoWrite(src, dst)
	if err != nil {
		t.Fatalf("ImportMondoWrite failed: %v", err)
	}
	if res.Chapters != 1 || res.Scenes != 1 || res.Notes != 1 || res.Edges != 1 {
		t.Fatalf("unexpected import result: %+v", res)
	}

	mdOut := filepath.Join(t.TempDir(), "out.md")
	wc, err := interop.ExportMarkdown(proj, mdOut)
	if err != nil || wc == 0 {
		t.Fatalf("ExportMarkdown failed: wc=%d err=%v", wc, err)
	}
	rawMD, _ := os.ReadFile(mdOut)
	if !strings.Contains(string(rawMD), "Brandon Lee") {
		t.Fatalf("expected exported markdown to contain Brandon Lee:\n%s", string(rawMD))
	}
}

func TestImportMarkdownAndDeriveBibleAndLinks(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	mdPath := filepath.Join(dir, "manuscript.md")
	dst := filepath.Join(dir, "novel-from-md")

	manuscript := `---
title: The Harbor Clock
author: Jane Tester
---
# The Harbor Clock

## Chapter 1: Arrival
Brandon Lee stepped out in Blackwater Harbor. "Anyone home?" Brandon asked.

He clutched the Brass Key as Iron Guild guards patrolled the fog.

***

Elena Vance met Brandon Lee inside Blackwater Harbor. "Keep the Brass Key hidden," Elena whispered.

## Chapter 2: Vault
Elena Vance unlocked the Obsidian Vault with the Brass Key while Iron Guild lanterns closed in.
`
	if err := os.WriteFile(mdPath, []byte(manuscript), 0o600); err != nil {
		t.Fatal(err)
	}

	proj, res, err := interop.ImportMarkdownFile(mdPath, dst, interop.ImportOptions{
		DeriveBible:    true,
		MinMentions:    2,
		AutoLinkProse:  true,
		PopulateSheets: true,
	})
	if err != nil {
		t.Fatalf("ImportMarkdownFile failed: %v", err)
	}
	if res.Chapters != 2 || res.Scenes != 3 {
		t.Fatalf("expected 2 chapters and 3 scenes, got %+v", res)
	}
	if res.Notes < 4 || res.Edges < 3 {
		t.Fatalf("expected derived notes >=4 and edges >=3, got %+v", res)
	}

	g, err := bible.LoadGraph(proj)
	if err != nil {
		t.Fatal(err)
	}
	brandon, ok := bible.ResolveNote(g, "Brandon")
	if !ok || brandon.Type != core.NoteTypeCharacter {
		t.Fatalf("expected alias 'Brandon' to resolve to Brandon Lee character note, got ok=%v note=%+v", ok, brandon)
	}
	harbor, ok := bible.ResolveNote(g, "Blackwater Harbor")
	if !ok || harbor.Type != core.NoteTypeLocation {
		t.Fatalf("expected Blackwater Harbor as location, got ok=%v note=%+v", ok, harbor)
	}
	guild, ok := bible.ResolveNote(g, "Iron Guild")
	if !ok || guild.Type != core.NoteTypeFaction {
		t.Fatalf("expected Iron Guild as faction, got ok=%v note=%+v", ok, guild)
	}

	ch1, err := proj.LoadChapter(proj.Manifest.ChapterOrder[0], 1)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(ch1.RawContent, `data-entity="character:`) {
		t.Fatalf("expected auto-linked character entity span in ch1 HTML:\n%s", ch1.RawContent)
	}
	sheets, err := proj.LoadSceneSheets(ch1.ID)
	if err != nil || len(sheets) == 0 || len(sheets[0].CastIDs) < 2 {
		t.Fatalf("expected populated scene sheet cast, got err=%v sheets=%+v", err, sheets)
	}
}

func TestImportEPUBWithDerivedBible(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	epubPath := filepath.Join(dir, "sample.epub")
	dst := filepath.Join(dir, "novel-from-epub")

	writeTestEPUB(t, epubPath)

	proj, res, err := interop.ImportEPUB(epubPath, dst, interop.ImportOptions{
		DeriveBible: true,
		MinMentions: 2,
	})
	if err != nil {
		t.Fatalf("ImportEPUB failed: %v", err)
	}
	if proj.Manifest.Title != "Glass Meridian" || proj.Manifest.Author != "A. Writer" {
		t.Fatalf("unexpected EPUB metadata: title=%q author=%q", proj.Manifest.Title, proj.Manifest.Author)
	}
	if res.Chapters != 2 || res.Scenes != 3 {
		t.Fatalf("expected 2 chapters and 3 scenes from EPUB, got %+v", res)
	}
	if res.Notes < 2 {
		t.Fatalf("expected derived Bible notes from EPUB, got %+v", res)
	}
}

func TestExportEPUBRoundTrip(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	proj, err := storage.InitProject(
		filepath.Join(dir, "book"),
		"Clockwork Harbor",
		"Clara Vance",
		core.ProseFormatNEOHTML,
	)
	if err != nil {
		t.Fatal(err)
	}
	proj.Manifest.Subtitle = "A Brass & Fog Novel"
	proj.Manifest.Series = "Meridian Chronicles"
	proj.Manifest.Novel.BookNumber = 2
	proj.Manifest.Novel.Pitch.Summary = "An investigator hunts a clockmaker across a drowned harbor."
	proj.Manifest.Novel.Pitch.Genre = "Gaslamp Fantasy"
	proj.Manifest.Print.ISBN = "978-0-00-000001-0"
	coverPath := filepath.Join(proj.Root, "cover-sample.png")
	if err := os.WriteFile(coverPath, []byte("PNGFAKE"), 0o600); err != nil {
		t.Fatal(err)
	}
	proj.Manifest.CoverImage = "cover-sample.png"
	proj.Manifest.CoverMode = "image"
	if err := proj.SaveManifest(); err != nil {
		t.Fatal(err)
	}

	ch1ID := proj.Manifest.ChapterOrder[0]
	if _, err := proj.SaveChapter(ch1ID, []core.Scene{
		{
			ID: ch1ID + "#s1",
			Paragraphs: []core.Paragraph{
				{
					HTML:      `<p><span data-entity="char-clara">Clara</span> waited at the <em>iron</em> pier.</p>`,
					PlainText: `Clara waited at the iron pier.`,
				},
				{
					HTML:      `<p>She checked her pocket watch twice.</p>`,
					PlainText: `She checked her pocket watch twice.`,
				},
			},
		},
		{
			ID: ch1ID + "#s2",
			Paragraphs: []core.Paragraph{
				{
					HTML:      `<p>"Not a soul in sight," she murmured.</p>`,
					PlainText: `"Not a soul in sight," she murmured.`,
				},
				{
					HTML:      `<p>Fog rolled past <strong>Blackwood</strong> Station.</p>`,
					PlainText: `Fog rolled past Blackwood Station.`,
				},
			},
		},
	}); err != nil {
		t.Fatal(err)
	}
	ch2ID, err := proj.CreateChapter("Two: Rising Tide", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := proj.SaveChapter(ch2ID, []core.Scene{
		{
			ID: ch2ID + "#s1",
			Paragraphs: []core.Paragraph{
				{HTML: `<p>The bell struck midnight.</p>`, PlainText: `The bell struck midnight.`},
			},
		},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := proj.RecalcWordCount(); err != nil {
		t.Fatal(err)
	}

	epubPath := filepath.Join(dir, "clockwork.epub")
	words, err := interop.ExportEPUB(proj, epubPath, interop.EPUBExportOptions{
		Config: core.EPUBConfig{Font: "palatino"},
	})
	if err != nil {
		t.Fatalf("ExportEPUB failed: %v", err)
	}
	if words < 15 {
		t.Fatalf("expected exported word count >= 15, got %d", words)
	}

	entries := readAllEPUBEntries(t, epubPath)
	if _, ok := entries["OEBPS/cover.png"]; !ok {
		t.Fatal("expected OEBPS/cover.png in exported EPUB")
	}
	if _, ok := entries["OEBPS/cover.xhtml"]; !ok {
		t.Fatal("expected OEBPS/cover.xhtml in exported EPUB")
	}
	titleXHTML := entries["OEBPS/title.xhtml"]
	for _, want := range []string{"Clockwork Harbor", "A Brass &amp; Fog Novel", "Meridian Chronicles — Book 2", "Clara Vance", "978-0-00-000001-0"} {
		if !strings.Contains(titleXHTML, want) {
			t.Fatalf("expected %q in title.xhtml:\n%s", want, titleXHTML)
		}
	}
	opf := entries["OEBPS/content.opf"]
	for _, want := range []string{
		`belongs-to-collection`, `Meridian Chronicles`, `group-position`, `>2<`,
		`calibre:series`, `properties="cover-image"`, `urn:isbn:978-0-00-000001-0`,
	} {
		if !strings.Contains(opf, want) {
			t.Fatalf("expected %q in content.opf:\n%s", want, opf)
		}
	}
	css := entries["OEBPS/style.css"]
	if !strings.Contains(css, "Palatino") ||
		!strings.Contains(css, "span.dropcap") ||
		!strings.Contains(css, "p.first.dialogue") {
		t.Fatalf("expected NEO font/dropcap/dialogue rules in style.css:\n%s", css)
	}

	ch1XHTML := entries["OEBPS/ch-001.xhtml"]
	if strings.Contains(ch1XHTML, "data-entity") {
		t.Fatalf("expected data-entity stripped from EPUB XHTML:\n%s", ch1XHTML)
	}
	if !strings.Contains(ch1XHTML, `<span class="dropcap">C</span>lara`) {
		t.Fatalf("expected drop cap on opening paragraph:\n%s", ch1XHTML)
	}
	if !strings.Contains(ch1XHTML, `<p class="first dialogue">"Not a soul in sight,"`) {
		t.Fatalf("expected dialogue-opening scene paragraph marked p.first.dialogue:\n%s", ch1XHTML)
	}
	if !strings.Contains(ch1XHTML, `<p class="brk">* * *</p>`) {
		t.Fatalf("expected NEO scene break p.brk:\n%s", ch1XHTML)
	}
	if !strings.Contains(ch1XHTML, "<em>iron</em>") || !strings.Contains(ch1XHTML, "<strong>Blackwood</strong>") {
		t.Fatalf("expected inline formatting preserved in EPUB XHTML:\n%s", ch1XHTML)
	}

	reimported, res, err := interop.ImportEPUB(epubPath, filepath.Join(dir, "reimported"), interop.ImportOptions{
		DeriveBible: false,
	})
	if err != nil {
		t.Fatalf("re-ImportEPUB failed: %v", err)
	}
	if reimported.Manifest.Title != "Clockwork Harbor" || reimported.Manifest.Author != "Clara Vance" {
		t.Fatalf("unexpected re-imported metadata: %+v", reimported.Manifest)
	}
	if res.Chapters != 2 || res.Scenes != 3 {
		t.Fatalf("expected 2 chapters and 3 scenes on EPUB round-trip (skipping cover/title/nav), got %+v", res)
	}
	reimportedCh1, err := reimported.LoadChapter(reimported.Manifest.ChapterOrder[0], 1)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(reimportedCh1.Scenes[0].Paragraphs[0].PlainText, "Clara waited") {
		t.Fatalf(
			"expected dropcap word 'Clara' intact after round-trip, got %q",
			reimportedCh1.Scenes[0].Paragraphs[0].PlainText,
		)
	}
}

func TestExportEPUBConfigDisableDropCapsCoverAndEmbedFont(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	proj, err := storage.InitProject(filepath.Join(dir, "book"), "Custom Fonts", "Author", core.ProseFormatNEOHTML)
	if err != nil {
		t.Fatal(err)
	}
	fontPath := filepath.Join(proj.Root, "assets", "TestSerif.ttf")
	if err := os.MkdirAll(filepath.Dir(fontPath), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(fontPath, []byte("TTFFAKE"), 0o600); err != nil {
		t.Fatal(err)
	}
	chID := proj.Manifest.ChapterOrder[0]
	if _, err := proj.SaveChapter(chID, []core.Scene{{
		ID: chID + "#s1",
		Paragraphs: []core.Paragraph{{
			HTML:      `<p>Morning broke quietly.</p>`,
			PlainText: `Morning broke quietly.`,
		}},
	}}); err != nil {
		t.Fatal(err)
	}
	boolFalse := false
	outPath := filepath.Join(dir, "custom.epub")
	if _, err := interop.ExportEPUB(proj, outPath, interop.EPUBExportOptions{
		Config: core.EPUBConfig{
			FontFile:         "assets/TestSerif.ttf",
			DropCaps:         &boolFalse,
			IncludeCover:     &boolFalse,
			IncludeTitlePage: &boolFalse,
			Justify:          &boolFalse,
			Hyphens:          &boolFalse,
			Indent:           "1.8em",
		},
	}); err != nil {
		t.Fatalf("ExportEPUB custom config failed: %v", err)
	}
	entries := readAllEPUBEntries(t, outPath)
	if _, ok := entries["OEBPS/fonts/TestSerif.ttf"]; !ok {
		t.Fatal("expected embedded font OEBPS/fonts/TestSerif.ttf")
	}
	if _, ok := entries["OEBPS/title.xhtml"]; ok {
		t.Fatal("expected title.xhtml omitted when includeTitlePage=false")
	}
	if strings.Contains(entries["OEBPS/ch-001.xhtml"], "dropcap") {
		t.Fatalf("expected dropcaps omitted when dropCaps=false:\n%s", entries["OEBPS/ch-001.xhtml"])
	}
	css := entries["OEBPS/style.css"]
	if !strings.Contains(css, "@font-face") ||
		!strings.Contains(css, "text-align: left") ||
		!strings.Contains(css, "text-indent: 1.8em") {
		t.Fatalf("expected custom CSS rules:\n%s", css)
	}
}

func readAllEPUBEntries(t *testing.T, epubPath string) map[string]string {
	t.Helper()
	zr, err := zip.OpenReader(epubPath)
	if err != nil {
		t.Fatal(err)
	}
	defer zr.Close()
	if len(zr.File) == 0 || zr.File[0].Name != "mimetype" || zr.File[0].Method != zip.Store {
		t.Fatalf("expected first zip entry to be uncompressed mimetype, got %+v", zr.File[0])
	}
	out := make(map[string]string, len(zr.File))
	for _, f := range zr.File {
		out[f.Name] = readZipEntryString(t, f)
	}
	return out
}

func makeTestCoverBytes(t *testing.T, col color.RGBA, asPNG bool) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 200, 300))
	for y := range 300 {
		for x := range 200 {
			img.SetRGBA(x, y, col)
		}
	}
	var buf bytes.Buffer
	if asPNG {
		if err := png.Encode(&buf, img); err != nil {
			t.Fatal(err)
		}
		return buf.Bytes()
	}
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 85}); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestExportOmnibusEPUBCompositeCoverAndRoundTrip(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()

	type bookSeed struct {
		title   string
		sub     string
		chap    string
		prose   string
		col     color.RGBA
		asPNG   bool
		covName string
	}
	seeds := []bookSeed{
		{
			title:   "Iron Tide",
			sub:     "Part One",
			chap:    "Chapter 1: Harbor",
			prose:   "Clara watched the steam ferries dock.",
			col:     color.RGBA{R: 180, G: 60, B: 50, A: 255},
			asPNG:   true,
			covName: "cover1.png",
		},
		{
			title:   "Brass Meridian",
			sub:     "Part Two",
			chap:    "Chapter 1: Bells",
			prose:   "Marcus tuned the astrolabe at midnight.",
			col:     color.RGBA{R: 40, G: 110, B: 170, A: 255},
			asPNG:   false,
			covName: "cover2.jpg",
		},
		{
			title:   "Glass Crown",
			sub:     "Part Three",
			chap:    "Chapter 1: Spire",
			prose:   "Dawn broke over the iron citadel.",
			col:     color.RGBA{R: 60, G: 150, B: 90, A: 255},
			asPNG:   true,
			covName: "cover3.png",
		},
	}

	books := make([]*storage.Project, 0, len(seeds))
	for i, sd := range seeds {
		bDir := filepath.Join(dir, sd.title)
		proj, err := storage.InitProject(bDir, sd.title, "Clara Vance", core.ProseFormatNEOHTML)
		if err != nil {
			t.Fatal(err)
		}
		proj.Manifest.Subtitle = sd.sub
		proj.Manifest.Series = "Meridian Chronicles"
		proj.Manifest.Novel.BookNumber = i + 1
		proj.Manifest.CoverImage = sd.covName
		proj.Manifest.CoverMode = "image"
		covBytes := makeTestCoverBytes(t, sd.col, sd.asPNG)
		if err := os.WriteFile(filepath.Join(bDir, sd.covName), covBytes, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := proj.SaveManifest(); err != nil {
			t.Fatal(err)
		}
		chID := proj.Manifest.ChapterOrder[0]
		proj.Manifest.ChapterTitles[chID] = sd.chap
		if err := proj.SaveManifest(); err != nil {
			t.Fatal(err)
		}
		if _, err := proj.SaveChapter(chID, []core.Scene{{
			ID: chID + "#s1",
			Paragraphs: []core.Paragraph{{
				HTML:      "<p>" + sd.prose + "</p>",
				PlainText: sd.prose,
			}},
		}}); err != nil {
			t.Fatal(err)
		}
		if _, err := proj.RecalcWordCount(); err != nil {
			t.Fatal(err)
		}
		books = append(books, proj)
	}

	outPath := filepath.Join(dir, "meridian-omnibus.epub")
	words, err := interop.ExportOmnibusEPUB(books, outPath, interop.OmnibusExportOptions{
		Series: "Meridian Chronicles",
	})
	if err != nil {
		t.Fatalf("ExportOmnibusEPUB failed: %v", err)
	}
	if words < 15 {
		t.Fatalf("expected >= 15 words across 3 books, got %d", words)
	}

	entries := readAllEPUBEntries(t, outPath)
	rawCov, ok := entries["OEBPS/cover.jpg"]
	if !ok {
		t.Fatal("expected auto-composited OEBPS/cover.jpg")
	}
	covImg, err := jpeg.Decode(strings.NewReader(rawCov))
	if err != nil {
		t.Fatalf("composite cover is not valid JPEG: %v", err)
	}
	if covImg.Bounds().Dx() != 1200 || covImg.Bounds().Dy() != 1800 {
		t.Fatalf("expected 1200x1800 composite cover, got %v", covImg.Bounds())
	}

	for _, wantKey := range []string{
		"OEBPS/b001-part.xhtml", "OEBPS/b002-part.xhtml", "OEBPS/b003-part.xhtml",
		"OEBPS/b001-cover.png", "OEBPS/b002-cover.jpg", "OEBPS/b003-cover.png",
		"OEBPS/b001-ch-001.xhtml", "OEBPS/b002-ch-001.xhtml", "OEBPS/b003-ch-001.xhtml",
	} {
		if _, ok := entries[wantKey]; !ok {
			t.Fatalf("expected %q in omnibus EPUB", wantKey)
		}
	}
	nav := entries["OEBPS/nav.xhtml"]
	if !strings.Contains(nav, "Book 1: Iron Tide") || !strings.Contains(nav, "Book 3: Glass Crown") {
		t.Fatalf("expected hierarchical book titles in nav.xhtml:\n%s", nav)
	}
	ncx := entries["OEBPS/toc.ncx"]
	if !strings.Contains(ncx, "Book 2: Brass Meridian") {
		t.Fatalf("expected nested book navPoint in toc.ncx:\n%s", ncx)
	}

	// Re-importing the omnibus skips cover/title/nav/part openers and keeps all 3 book chapters.
	_, impRes, err := interop.ImportEPUB(outPath, filepath.Join(dir, "reimported"), interop.ImportOptions{
		DeriveBible: false,
	})
	if err != nil {
		t.Fatalf("ImportEPUB on omnibus failed: %v", err)
	}
	if impRes.Chapters != 3 {
		t.Fatalf("expected 3 imported prose chapters from 3-book omnibus, got %+v", impRes)
	}
}

func TestExportOmnibusEPUBTypographicFallbackAndExplicitCover(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	var books []*storage.Project
	for _, title := range []string{"Alpha", "Beta"} {
		bDir := filepath.Join(dir, title)
		proj, err := storage.InitProject(bDir, title, "Author", core.ProseFormatNEOHTML)
		if err != nil {
			t.Fatal(err)
		}
		chID := proj.Manifest.ChapterOrder[0]
		if _, err := proj.SaveChapter(chID, []core.Scene{{
			ID:         chID + "#s1",
			Paragraphs: []core.Paragraph{{HTML: "<p>Prose line.</p>", PlainText: "Prose line."}},
		}}); err != nil {
			t.Fatal(err)
		}
		books = append(books, proj)
	}

	// 1. Typographic composite cover when no books have covers.
	typoOut := filepath.Join(dir, "typo-omnibus.epub")
	if _, err := interop.ExportOmnibusEPUB(books, typoOut, interop.OmnibusExportOptions{
		Title:  "Alpha & Beta",
		Author: "Author",
	}); err != nil {
		t.Fatalf("ExportOmnibusEPUB typographic failed: %v", err)
	}
	typoEntries := readAllEPUBEntries(t, typoOut)
	img, err := jpeg.Decode(strings.NewReader(typoEntries["OEBPS/cover.jpg"]))
	if err != nil || img.Bounds().Dx() != 1200 || img.Bounds().Dy() != 1800 {
		t.Fatalf("expected valid 1200x1800 typographic cover, got err=%v bounds=%v", err, img)
	}

	// 2. Explicit omnibus cover overrides composite generator.
	customCovPath := filepath.Join(dir, "custom-omnibus.png")
	customCovBytes := makeTestCoverBytes(t, color.RGBA{R: 12, G: 34, B: 56, A: 255}, true)
	if err := os.WriteFile(customCovPath, customCovBytes, 0o600); err != nil {
		t.Fatal(err)
	}
	explicitOut := filepath.Join(dir, "explicit-omnibus.epub")
	if _, err := interop.ExportOmnibusEPUB(books, explicitOut, interop.OmnibusExportOptions{
		Title:      "Alpha & Beta",
		CoverImage: customCovPath,
	}); err != nil {
		t.Fatalf("ExportOmnibusEPUB explicit cover failed: %v", err)
	}
	explicitEntries := readAllEPUBEntries(t, explicitOut)
	if _, ok := explicitEntries["OEBPS/cover.png"]; !ok {
		t.Fatal("expected explicit OEBPS/cover.png when CoverImage is supplied")
	}
}

func readZipEntryString(t *testing.T, f *zip.File) string {
	t.Helper()
	rc, err := f.Open()
	if err != nil {
		t.Fatal(err)
	}
	defer rc.Close()
	var raw strings.Builder
	buf := make([]byte, 4096)
	for {
		n, rErr := rc.Read(buf)
		if n > 0 {
			raw.Write(buf[:n])
		}
		if rErr != nil {
			break
		}
	}
	return raw.String()
}

func writeTestEPUB(t *testing.T, epubPath string) {
	t.Helper()
	f, err := os.Create(epubPath)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)

	entries := map[string]string{
		"META-INF/container.xml": `<?xml version="1.0"?>
<container version="1.0" xmlns="urn:oasis:names:tc:opendocument:xmlns:container">
  <rootfiles>
    <rootfile full-path="OEBPS/content.opf" media-type="application/oebps-package+xml"/>
  </rootfiles>
</container>`,
		"OEBPS/content.opf": `<?xml version="1.0" encoding="utf-8"?>
<package xmlns="http://www.idpf.org/2007/opf" version="3.0">
  <metadata xmlns:dc="http://purl.org/dc/elements/1.1/">
    <dc:title>Glass Meridian</dc:title>
    <dc:creator>A. Writer</dc:creator>
  </metadata>
  <manifest>
    <item id="ch1" href="ch1.xhtml" media-type="application/xhtml+xml"/>
    <item id="ch2" href="ch2.xhtml" media-type="application/xhtml+xml"/>
  </manifest>
  <spine>
    <itemref idref="ch1"/>
    <itemref idref="ch2"/>
  </spine>
</package>`,
		"OEBPS/ch1.xhtml": `<html><body>
<h1>One: Rain Over Docks</h1>
<p>Mira Thorne waited in North Pier. "Too late," Mira whispered.</p>
<hr/>
<p>Captain Thorne crossed North Pier before dawn.</p>
</body></html>`,
		"OEBPS/ch2.xhtml": `<html><body>
<h1>Two: Bells</h1>
<p>Mira Thorne climbed Bell Tower alone.</p>
</body></html>`,
	}

	for name, content := range entries {
		w, wErr := zw.Create(name)
		if wErr != nil {
			t.Fatal(wErr)
		}
		if _, wErr = w.Write([]byte(content)); wErr != nil {
			t.Fatal(wErr)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestDeriveBibleWithNER(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	proj, err := storage.InitProject(filepath.Join(dir, "ner-book"), "NER Test", "Tester", core.ProseFormatNEOHTML)
	if err != nil {
		t.Fatal(err)
	}

	chID := proj.Manifest.ChapterOrder[0]
	if _, err := proj.SaveChapter(chID, []core.Scene{
		{
			ID:        chID + "#s1",
			GlobalNum: 1,
			Paragraphs: []core.Paragraph{
				{
					HTML:      `<p>John Smith arrived in London for an urgent meeting with the United Nations.</p>`,
					PlainText: `John Smith arrived in London for an urgent meeting with the United Nations.`,
				},
				{
					HTML:      `<p>London was cold, and the United Nations had already briefed John Smith.</p>`,
					PlainText: `London was cold, and the United Nations had already briefed John Smith.`,
				},
			},
		},
		{
			ID:        chID + "#s2",
			GlobalNum: 2,
			Paragraphs: []core.Paragraph{
				{
					HTML:      `<p>John Smith left London before the United Nations issued the statement.</p>`,
					PlainText: `John Smith left London before the United Nations issued the statement.`,
				},
			},
		},
	}); err != nil {
		t.Fatal(err)
	}

	res, err := interop.DeriveBibleAndLinks(proj, interop.DeriveOptions{
		MinMentions: 2,
		UseNER:      true,
	})
	if err != nil {
		t.Fatalf("DeriveBibleAndLinks(UseNER: true) failed: %v", err)
	}
	if res.NotesCreated < 3 {
		t.Fatalf("expected at least 3 derived notes, got %+v", res)
	}

	g, err := bible.LoadGraph(proj)
	if err != nil {
		t.Fatal(err)
	}

	john, ok := bible.ResolveNote(g, "John Smith")
	if !ok || john.Type != core.NoteTypeCharacter {
		t.Fatalf("expected John Smith as character, got ok=%v note=%+v", ok, john)
	}
	london, ok := bible.ResolveNote(g, "London")
	if !ok || london.Type != core.NoteTypeLocation {
		t.Fatalf("expected London as location, got ok=%v note=%+v", ok, london)
	}
	un, ok := bible.ResolveNote(g, "United Nations")
	if !ok || un.Type != core.NoteTypeFaction {
		t.Fatalf("expected United Nations as faction, got ok=%v note=%+v", ok, un)
	}
}
