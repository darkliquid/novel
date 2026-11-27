package interop_test

import (
	"archive/zip"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/darkliquid/novel-mcp/pkg/bible"
	"github.com/darkliquid/novel-mcp/pkg/core"
	"github.com/darkliquid/novel-mcp/pkg/interop"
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
