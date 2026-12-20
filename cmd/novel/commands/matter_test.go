package commands

import (
	"archive/zip"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/darkliquid/novel/pkg/core"
	"github.com/darkliquid/novel/pkg/series"
	"github.com/darkliquid/novel/pkg/storage"
)

func resetCmdChangedFlags(cmds ...*cobra.Command) {
	for _, c := range cmds {
		if c == nil {
			continue
		}
		c.Flags().VisitAll(func(f *pflag.Flag) {
			f.Changed = false
		})
		c.PersistentFlags().VisitAll(func(f *pflag.Flag) {
			f.Changed = false
		})
	}
}

func resetMatterCLIFlags() {
	matterListPlacement = ""

	matterCreateKind = ""
	matterCreatePlacement = ""
	matterCreateTitle = ""
	matterCreateAttribution = ""
	matterCreateFile = ""
	matterCreateTOC = false
	matterCreateNoTOC = false

	matterWriteFile = ""
	matterWriteTitle = ""
	matterWriteAttribution = ""
	matterWriteTOC = false
	matterWriteNoTOC = false

	matterReorderPlacement = ""

	chapterEpigraphText = ""
	chapterEpigraphFile = ""
	chapterEpigraphAttribution = ""
	chapterEpigraphClear = false

	exportMarkdownNoMatter = false
	exportEPUBFlags = epubCLIFlags{
		lang:           "en",
		dropCaps:       true,
		dialogueIndent: true,
		justify:        true,
		hyphens:        true,
		includeCover:   true,
		titlePage:      true,
		tocPage:        true,
		compositeCover: true,
		bookCovers:     true,
	}
	seriesEPUBFlags = epubCLIFlags{
		lang:           "en",
		dropCaps:       true,
		dialogueIndent: true,
		justify:        true,
		hyphens:        true,
		includeCover:   true,
		titlePage:      true,
		tocPage:        true,
		compositeCover: true,
		bookCovers:     true,
	}
	seriesExportBooks = nil

	resetCmdChangedFlags(
		rootCmd,
		matterListCmd,
		matterCreateCmd,
		matterReadCmd,
		matterWriteCmd,
		matterReorderCmd,
		matterDeleteCmd,
		chapterEpigraphCmd,
		exportMarkdownCmd,
		exportEPUBCmd,
		seriesExportEPUBCmd,
	)
}

func runMatterCLI(t *testing.T, args ...string) (string, error) {
	t.Helper()
	resetMatterCLIFlags()
	t.Cleanup(resetMatterCLIFlags)
	return runCLI(t, args...)
}

func setupMatterCLIBook(t *testing.T, dir string) *storage.Project {
	t.Helper()
	t.Setenv("NOVEL_USER_CONFIG", filepath.Join(t.TempDir(), "user-config", "config.json"))
	proj, err := storage.InitProject(dir, "Salt and Lanterns", "Clara Vance", core.ProseFormatNEOHTML)
	if err != nil {
		t.Fatalf("InitProject: %v", err)
	}
	chID := proj.Manifest.ChapterOrder[0]
	proj.Manifest.ChapterTitles[chID] = "The First Tide"
	if err := proj.SaveManifest(); err != nil {
		t.Fatalf("SaveManifest: %v", err)
	}
	if _, err := proj.SaveChapter(chID, []core.Scene{{
		ID: chID + "#s1",
		Paragraphs: []core.Paragraph{{
			HTML:      `<p>Fog lifted slowly.</p>`,
			PlainText: `Fog lifted slowly.`,
		}},
	}}); err != nil {
		t.Fatalf("SaveChapter: %v", err)
	}
	if _, err := proj.RecalcWordCount(); err != nil {
		t.Fatalf("RecalcWordCount: %v", err)
	}
	return proj
}

func readZipTextFiles(t *testing.T, epubPath string) map[string]string {
	t.Helper()
	zr, err := zip.OpenReader(epubPath)
	if err != nil {
		t.Fatalf("zip.OpenReader(%q): %v", epubPath, err)
	}
	defer func() { _ = zr.Close() }()

	files := make(map[string]string, len(zr.File))
	for _, f := range zr.File {
		rc, err := f.Open()
		if err != nil {
			t.Fatalf("open zip entry %q: %v", f.Name, err)
		}
		raw, err := io.ReadAll(rc)
		_ = rc.Close()
		if err != nil {
			t.Fatalf("read zip entry %q: %v", f.Name, err)
		}
		files[f.Name] = string(raw)
	}
	return files
}

func TestCLIMatterCRUDAndReorder(t *testing.T) {
	tmp := t.TempDir()
	proj := setupMatterCLIBook(t, filepath.Join(tmp, "book"))

	// Empty list and invalid --placement handling.
	emptyListOut, err := runMatterCLI(t, "-p", proj.Root, "matter", "list")
	if err != nil {
		t.Fatalf("empty matter list failed: %v\n%s", err, emptyListOut)
	}
	if !strings.Contains(emptyListOut, "No front or back matter sections.") {
		t.Fatalf("unexpected empty matter list output:\n%s", emptyListOut)
	}
	if _, err := runMatterCLI(t, "-p", proj.Root, "matter", "list", "--placement", "middle"); err == nil {
		t.Fatal("expected error for invalid --placement")
	}

	forewordFile := filepath.Join(tmp, "foreword.md")
	if err := os.WriteFile(
		forewordFile,
		[]byte("Welcome to the harbor chronicle.\n\nRead by lamplight.\n"),
		0o600,
	); err != nil {
		t.Fatal(err)
	}

	// 1. matter create foreword with --file, --attribution, --json.
	createOut, err := runMatterCLI(
		t,
		"-p", proj.Root,
		"--json",
		"matter", "create",
		"--kind", "foreword",
		"--attribution", "Guest",
		"--file", forewordFile,
	)
	if err != nil {
		t.Fatalf("matter create foreword failed: %v\n%s", err, createOut)
	}
	var foreword core.MatterSection
	if err := json.Unmarshal([]byte(createOut), &foreword); err != nil {
		t.Fatalf("unmarshal foreword JSON: %v\n%s", err, createOut)
	}
	if foreword.Placement != core.MatterFront || foreword.Kind != core.MatterForeword ||
		foreword.Attribution != "Guest" {
		t.Fatalf("unexpected foreword section: %+v", foreword)
	}
	if !foreword.IncludeInTOC || foreword.PreTOC {
		t.Fatalf("expected foreword IncludeInTOC=true PreTOC=false, got %+v", foreword)
	}
	if !strings.Contains(foreword.PlainText, "Welcome to the harbor chronicle.") {
		t.Fatalf("expected foreword prose, got %q", foreword.PlainText)
	}

	// Reject missing/invalid --kind and combining --toc + --no-toc.
	if _, err := runMatterCLI(t, "-p", proj.Root, "matter", "create"); err == nil {
		t.Fatal("expected error when --kind is omitted")
	}
	if _, err := runMatterCLI(t, "-p", proj.Root, "matter", "create", "--kind", "bogus"); err == nil {
		t.Fatal("expected error for invalid --kind")
	}
	if _, err := runMatterCLI(
		t,
		"-p", proj.Root,
		"matter", "create",
		"--kind", "preface",
		"--toc",
		"--no-toc",
	); err == nil {
		t.Fatal("expected error when combining --toc and --no-toc")
	}

	// 2. matter create copyright (--no-toc, default front) and afterword (default back).
	cpOut, err := runMatterCLI(
		t,
		"-p", proj.Root,
		"--json",
		"matter", "create",
		"--kind", "copyright",
		"--no-toc",
	)
	if err != nil {
		t.Fatalf("matter create copyright failed: %v\n%s", err, cpOut)
	}
	var copyright core.MatterSection
	if err := json.Unmarshal([]byte(cpOut), &copyright); err != nil {
		t.Fatalf("unmarshal copyright JSON: %v\n%s", err, cpOut)
	}
	if copyright.Placement != core.MatterFront || copyright.IncludeInTOC || !copyright.PreTOC {
		t.Fatalf("unexpected copyright section: %+v", copyright)
	}

	awOut, err := runMatterCLI(
		t,
		"-p", proj.Root,
		"--json",
		"matter", "create",
		"--kind", "afterword",
	)
	if err != nil {
		t.Fatalf("matter create afterword failed: %v\n%s", err, awOut)
	}
	var afterword core.MatterSection
	if err := json.Unmarshal([]byte(awOut), &afterword); err != nil {
		t.Fatalf("unmarshal afterword JSON: %v\n%s", err, awOut)
	}
	if afterword.Placement != core.MatterBack || !afterword.IncludeInTOC {
		t.Fatalf("unexpected afterword section: %+v", afterword)
	}

	// 3. matter list (text + --json + --placement front/back).
	listText, err := runMatterCLI(t, "-p", proj.Root, "matter", "list")
	if err != nil {
		t.Fatalf("matter list text failed: %v\n%s", err, listText)
	}
	if !strings.Contains(listText, "Front Matter") || !strings.Contains(listText, "Back Matter") {
		t.Fatalf("expected Front and Back Matter sections in text output:\n%s", listText)
	}
	if !strings.Contains(listText, foreword.ID) || !strings.Contains(listText, "[pre-TOC]") ||
		!strings.Contains(listText, "[TOC]") {
		t.Fatalf("expected IDs and TOC markers in list output:\n%s", listText)
	}

	listFrontJSON, err := runMatterCLI(t, "-p", proj.Root, "--json", "matter", "list", "--placement", "front")
	if err != nil {
		t.Fatalf("matter list --placement front failed: %v\n%s", err, listFrontJSON)
	}
	var listResp struct {
		Front      []core.MatterSection `json:"front"`
		Back       []core.MatterSection `json:"back"`
		TotalWords int                  `json:"totalWords"`
	}
	if err := json.Unmarshal([]byte(listFrontJSON), &listResp); err != nil {
		t.Fatalf("unmarshal list front JSON: %v\n%s", err, listFrontJSON)
	}
	if len(listResp.Front) != 2 || len(listResp.Back) != 0 {
		t.Fatalf("expected 2 front and 0 back sections, got %+v", listResp)
	}

	listBackText, err := runMatterCLI(t, "-p", proj.Root, "matter", "list", "--placement", "back")
	if err != nil {
		t.Fatalf("matter list --placement back text failed: %v\n%s", err, listBackText)
	}
	if !strings.Contains(listBackText, "  3. ["+afterword.ID+"]") {
		t.Fatalf("expected combined 1-based ordinal 3 for back matter:\n%s", listBackText)
	}

	listBackJSON, err := runMatterCLI(t, "-p", proj.Root, "--json", "matter", "list", "--placement", "back")
	if err != nil {
		t.Fatalf("matter list --placement back failed: %v\n%s", err, listBackJSON)
	}
	listResp = struct {
		Front      []core.MatterSection `json:"front"`
		Back       []core.MatterSection `json:"back"`
		TotalWords int                  `json:"totalWords"`
	}{}
	if err := json.Unmarshal([]byte(listBackJSON), &listResp); err != nil {
		t.Fatalf("unmarshal list back JSON: %v\n%s", err, listBackJSON)
	}
	if len(listResp.Front) != 0 || len(listResp.Back) != 1 {
		t.Fatalf("expected 0 front and 1 back sections, got %+v", listResp)
	}

	// 4. matter read by kind (text) and by ID (--json).
	readText, err := runMatterCLI(t, "-p", proj.Root, "matter", "read", "foreword")
	if err != nil {
		t.Fatalf("matter read foreword failed: %v\n%s", err, readText)
	}
	if !strings.Contains(readText, "Foreword") || !strings.Contains(readText, "Guest") ||
		!strings.Contains(readText, "Welcome to the harbor chronicle.") {
		t.Fatalf("unexpected matter read text:\n%s", readText)
	}

	readJSON, err := runMatterCLI(t, "-p", proj.Root, "--json", "matter", "read", foreword.ID)
	if err != nil {
		t.Fatalf("matter read --json failed: %v\n%s", err, readJSON)
	}
	var readSec core.MatterSection
	if err := json.Unmarshal([]byte(readJSON), &readSec); err != nil {
		t.Fatalf("unmarshal matter read JSON: %v\n%s", err, readJSON)
	}
	if readSec.ID != foreword.ID || readSec.Attribution != "Guest" {
		t.Fatalf("unexpected matter read JSON: %+v", readSec)
	}

	// 5. matter write updates both content & metadata.
	updatedFile := filepath.Join(tmp, "foreword-v2.md")
	if err := os.WriteFile(updatedFile, []byte("Revised harbor greeting for all sailors.\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	writeOut, err := runMatterCLI(
		t,
		"-p", proj.Root,
		"--json",
		"matter", "write", foreword.ID,
		"--file", updatedFile,
		"--title", "Updated Foreword",
		"--attribution", "New Guest",
		"--no-toc",
	)
	if err != nil {
		t.Fatalf("matter write failed: %v\n%s", err, writeOut)
	}
	var updated core.MatterSection
	if err := json.Unmarshal([]byte(writeOut), &updated); err != nil {
		t.Fatalf("unmarshal matter write JSON: %v\n%s", err, writeOut)
	}
	if updated.Title != "Updated Foreword" || updated.Attribution != "New Guest" || updated.IncludeInTOC {
		t.Fatalf("unexpected updated metadata: %+v", updated)
	}
	if !strings.Contains(updated.PlainText, "Revised harbor greeting for all sailors.") {
		t.Fatalf("expected updated prose, got %q", updated.PlainText)
	}

	// matter write with no flags or conflicting --toc/--no-toc errors.
	if _, err := runMatterCLI(t, "-p", proj.Root, "matter", "write", foreword.ID); err == nil {
		t.Fatal("expected error when calling matter write with no update flags")
	}
	if _, err := runMatterCLI(
		t,
		"-p", proj.Root,
		"matter", "write", foreword.ID,
		"--toc",
		"--no-toc",
	); err == nil {
		t.Fatal("expected error combining --toc and --no-toc in matter write")
	}
	partialOut, err := runMatterCLI(
		t,
		"-p", proj.Root,
		"--json",
		"matter", "write", foreword.ID,
		"--title", "Final Foreword",
	)
	if err != nil {
		t.Fatalf("matter write partial meta failed: %v\n%s", err, partialOut)
	}
	var partial core.MatterSection
	if err := json.Unmarshal([]byte(partialOut), &partial); err != nil {
		t.Fatalf("unmarshal partial matter JSON: %v\n%s", err, partialOut)
	}
	if partial.Title != "Final Foreword" || partial.Attribution != "New Guest" || partial.IncludeInTOC {
		t.Fatalf("partial metadata update should preserve attribution & no-toc, got: %+v", partial)
	}

	// 6. matter reorder --placement front <copyright.ID> <foreword.ID>.
	reorderOut, err := runMatterCLI(
		t,
		"-p", proj.Root,
		"matter", "reorder",
		"--placement", "front",
		copyright.ID, foreword.ID,
	)
	if err != nil {
		t.Fatalf("matter reorder failed: %v\n%s", err, reorderOut)
	}
	reloaded, err := storage.OpenProject(proj.Root)
	if err != nil {
		t.Fatalf("reopen project: %v", err)
	}
	frontEntries := reloaded.ListMatter(core.MatterFront)
	if len(frontEntries) != 2 || frontEntries[0].ID != copyright.ID || frontEntries[1].ID != foreword.ID {
		t.Fatalf("unexpected front matter order on disk: %+v", frontEntries)
	}

	// 10. matter delete <id>.
	delOut, err := runMatterCLI(t, "-p", proj.Root, "matter", "delete", copyright.ID)
	if err != nil {
		t.Fatalf("matter delete failed: %v\n%s", err, delOut)
	}
	reloaded, err = storage.OpenProject(proj.Root)
	if err != nil {
		t.Fatalf("reopen project after delete: %v", err)
	}
	if got := reloaded.ListMatter(core.MatterFront); len(got) != 1 || got[0].ID != foreword.ID {
		t.Fatalf("expected only foreword left after delete, got %+v", got)
	}

	// Verify --toc=false, .html file input, and --placement override on matter create.
	htmlNoteFile := filepath.Join(tmp, "note.html")
	if err := os.WriteFile(htmlNoteFile, []byte("<p><em>Harbor</em> note in HTML.</p>\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	htmlOut, err := runMatterCLI(
		t,
		"-p", proj.Root,
		"--json",
		"matter", "create",
		"--kind", "authors_note",
		"--placement", "back",
		"--toc=false",
		"--file", htmlNoteFile,
	)
	if err != nil {
		t.Fatalf("matter create with --toc=false and .html file failed: %v\n%s", err, htmlOut)
	}
	var htmlSec core.MatterSection
	if err := json.Unmarshal([]byte(htmlOut), &htmlSec); err != nil {
		t.Fatalf("unmarshal html note JSON: %v\n%s", err, htmlOut)
	}
	if htmlSec.Placement != core.MatterBack || htmlSec.IncludeInTOC {
		t.Fatalf("expected back placement and IncludeInTOC=false, got %+v", htmlSec)
	}
	if !strings.Contains(htmlSec.HTML, "<em>Harbor</em>") ||
		!strings.Contains(htmlSec.PlainText, "Harbor note in HTML.") {
		t.Fatalf("expected HTML input preserved, got HTML=%q PlainText=%q", htmlSec.HTML, htmlSec.PlainText)
	}
}

func TestCLIMatterChapterEpigraph(t *testing.T) {
	tmp := t.TempDir()
	proj := setupMatterCLIBook(t, filepath.Join(tmp, "book"))

	// Attribution-only update without an existing epigraph and whitespace-only text error.
	if _, err := runMatterCLI(
		t,
		"-p", proj.Root,
		"chapter", "epigraph", "1",
		"--attribution", "Harbour Log",
	); err == nil {
		t.Fatal("expected error updating attribution when no epigraph exists")
	}
	if _, err := runMatterCLI(
		t,
		"-p", proj.Root,
		"chapter", "epigraph", "1",
		"--text", "   ",
	); err == nil {
		t.Fatal("expected error for whitespace-only epigraph text")
	}

	// Set epigraph.
	setOut, err := runMatterCLI(
		t,
		"-p", proj.Root,
		"chapter", "epigraph", "1",
		"--text", "Beware the tide.",
		"--attribution", "Harbour Log",
	)
	if err != nil {
		t.Fatalf("chapter epigraph set failed: %v\n%s", err, setOut)
	}

	// Read epigraph (text + JSON).
	readOut, err := runMatterCLI(t, "-p", proj.Root, "chapter", "epigraph", "1")
	if err != nil {
		t.Fatalf("chapter epigraph read failed: %v\n%s", err, readOut)
	}
	if !strings.Contains(readOut, "Beware the tide.") || !strings.Contains(readOut, "Harbour Log") {
		t.Fatalf("unexpected chapter epigraph text:\n%s", readOut)
	}

	readJSON, err := runMatterCLI(t, "-p", proj.Root, "--json", "chapter", "epigraph", "1")
	if err != nil {
		t.Fatalf("chapter epigraph read --json failed: %v\n%s", err, readJSON)
	}
	var epResp struct {
		ChapterID string                `json:"chapterId"`
		Epigraph  *core.ChapterEpigraph `json:"epigraph"`
	}
	if err := json.Unmarshal([]byte(readJSON), &epResp); err != nil {
		t.Fatalf("unmarshal chapter epigraph JSON: %v\n%s", err, readJSON)
	}
	if epResp.Epigraph == nil || epResp.Epigraph.Text != "Beware the tide." ||
		epResp.Epigraph.Attribution != "Harbour Log" {
		t.Fatalf("unexpected chapter epigraph JSON: %+v", epResp)
	}

	// Update attribution alone preserves existing text.
	if _, err := runMatterCLI(
		t,
		"-p", proj.Root,
		"chapter", "epigraph", "1",
		"--attribution", "Old Mariner",
	); err != nil {
		t.Fatalf("chapter epigraph attribution-only update failed: %v", err)
	}
	reloaded, err := storage.OpenProject(proj.Root)
	if err != nil {
		t.Fatal(err)
	}
	ch, err := reloaded.LoadChapter(reloaded.Manifest.ChapterOrder[0], 1)
	if err != nil {
		t.Fatal(err)
	}
	if ch.Epigraph == nil || ch.Epigraph.Text != "Beware the tide." || ch.Epigraph.Attribution != "Old Mariner" {
		t.Fatalf("expected text preserved with updated attribution, got %+v", ch.Epigraph)
	}

	// Reject conflicting flags.
	if _, err := runMatterCLI(
		t,
		"-p", proj.Root,
		"chapter", "epigraph", "1",
		"--clear",
		"--text", "Conflict",
	); err == nil {
		t.Fatal("expected error combining --clear and --text")
	}
	epFile := filepath.Join(tmp, "ep.txt")
	if err := os.WriteFile(epFile, []byte("From file.\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := runMatterCLI(
		t,
		"-p", proj.Root,
		"chapter", "epigraph", "1",
		"--text", "Inline",
		"--file", epFile,
	); err == nil {
		t.Fatal("expected error combining --text and --file")
	}

	// Set epigraph from --file.
	if _, err := runMatterCLI(
		t,
		"-p", proj.Root,
		"chapter", "epigraph", "1",
		"--file", epFile,
		"--attribution", "Logbook",
	); err != nil {
		t.Fatalf("chapter epigraph --file failed: %v", err)
	}
	fromFileOut, err := runMatterCLI(t, "-p", proj.Root, "chapter", "epigraph", "1")
	if err != nil {
		t.Fatalf("read epigraph after --file failed: %v", err)
	}
	if !strings.Contains(fromFileOut, "From file.") || !strings.Contains(fromFileOut, "Logbook") {
		t.Fatalf("expected epigraph from file, got:\n%s", fromFileOut)
	}

	// Clear epigraph.
	clearOut, err := runMatterCLI(t, "-p", proj.Root, "chapter", "epigraph", "1", "--clear")
	if err != nil {
		t.Fatalf("chapter epigraph --clear failed: %v\n%s", err, clearOut)
	}
	afterClear, err := runMatterCLI(t, "-p", proj.Root, "chapter", "epigraph", "1")
	if err != nil {
		t.Fatalf("chapter epigraph read after clear failed: %v\n%s", err, afterClear)
	}
	if !strings.Contains(afterClear, "No epigraph set for Chapter 1") {
		t.Fatalf("expected cleared epigraph message, got:\n%s", afterClear)
	}
}

func TestCLIMatterOverviewAndNoMatterExports(t *testing.T) {
	tmp := t.TempDir()
	proj := setupMatterCLIBook(t, filepath.Join(tmp, "book"))

	// Overview before paratext has no Paratext line and omits frontMatter/backMatter keys.
	ovEmptyText, err := runMatterCLI(t, "-p", proj.Root, "overview")
	if err != nil {
		t.Fatalf("overview empty paratext failed: %v\n%s", err, ovEmptyText)
	}
	if strings.Contains(ovEmptyText, "Paratext:") {
		t.Fatalf("overview without paratext should not show Paratext line:\n%s", ovEmptyText)
	}
	ovEmptyJSON, err := runMatterCLI(t, "-p", proj.Root, "--json", "overview")
	if err != nil {
		t.Fatalf("overview empty paratext JSON failed: %v\n%s", err, ovEmptyJSON)
	}
	if strings.Contains(ovEmptyJSON, "frontMatter") || strings.Contains(ovEmptyJSON, "backMatter") {
		t.Fatalf("overview JSON without paratext should omit frontMatter/backMatter:\n%s", ovEmptyJSON)
	}

	frontFile := filepath.Join(tmp, "front.md")
	backFile := filepath.Join(tmp, "back.md")
	if err := os.WriteFile(frontFile, []byte("Front matter sentinel prose.\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(backFile, []byte("Back matter sentinel prose.\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	if _, err := runMatterCLI(
		t,
		"-p", proj.Root,
		"matter", "create",
		"--kind", "foreword",
		"--file", frontFile,
	); err != nil {
		t.Fatalf("create front matter: %v", err)
	}
	if _, err := runMatterCLI(
		t,
		"-p", proj.Root,
		"matter", "create",
		"--kind", "afterword",
		"--file", backFile,
	); err != nil {
		t.Fatalf("create back matter: %v", err)
	}
	if _, err := runMatterCLI(
		t,
		"-p", proj.Root,
		"chapter", "epigraph", "1",
		"--text", "Chapter epigraph sentinel.",
		"--attribution", "Harbour Log",
	); err != nil {
		t.Fatalf("set chapter epigraph: %v", err)
	}

	// 8. novel overview (text + --json).
	ovText, err := runMatterCLI(t, "-p", proj.Root, "overview")
	if err != nil {
		t.Fatalf("overview text failed: %v\n%s", err, ovText)
	}
	if !strings.Contains(ovText, "3 words across 1 chapters") {
		t.Fatalf("expected narrative word count to stay 3 words (paratext excluded):\n%s", ovText)
	}
	if !strings.Contains(ovText, "Paratext: 1 front, 1 back (8 words) · 1 chapter epigraph(s)") {
		t.Fatalf("expected Paratext summary line in overview:\n%s", ovText)
	}

	ovJSON, err := runMatterCLI(t, "-p", proj.Root, "--json", "overview")
	if err != nil {
		t.Fatalf("overview --json failed: %v\n%s", err, ovJSON)
	}
	var ovResp struct {
		Manifest    core.BookManifest    `json:"manifest"`
		Chapters    []core.Chapter       `json:"chapters"`
		FrontMatter []core.MatterSection `json:"frontMatter"`
		BackMatter  []core.MatterSection `json:"backMatter"`
	}
	if err := json.Unmarshal([]byte(ovJSON), &ovResp); err != nil {
		t.Fatalf("unmarshal overview JSON: %v\n%s", err, ovJSON)
	}
	if ovResp.Manifest.WordCount != 3 || len(ovResp.FrontMatter) != 1 || len(ovResp.BackMatter) != 1 {
		t.Fatalf("unexpected overview JSON: words=%d front=%d back=%d",
			ovResp.Manifest.WordCount, len(ovResp.FrontMatter), len(ovResp.BackMatter))
	}

	sentinels := []string{
		"Front matter sentinel prose.",
		"Back matter sentinel prose.",
		"Chapter epigraph sentinel.",
	}

	// 9. Export Markdown default vs --no-matter.
	mdWith := filepath.Join(tmp, "with-matter.md")
	if _, err := runMatterCLI(t, "-p", proj.Root, "export", "markdown", mdWith); err != nil {
		t.Fatalf("export markdown default failed: %v", err)
	}
	mdWithBytes, err := os.ReadFile(mdWith)
	if err != nil {
		t.Fatal(err)
	}
	mdWithStr := string(mdWithBytes)
	for _, want := range sentinels {
		if !strings.Contains(mdWithStr, want) {
			t.Fatalf("default markdown export should include %q:\n%s", want, mdWithStr)
		}
	}

	mdWithout := filepath.Join(tmp, "no-matter.md")
	if _, err := runMatterCLI(t, "-p", proj.Root, "export", "markdown", "--no-matter", mdWithout); err != nil {
		t.Fatalf("export markdown --no-matter failed: %v", err)
	}
	mdWithoutBytes, err := os.ReadFile(mdWithout)
	if err != nil {
		t.Fatal(err)
	}
	mdWithoutStr := string(mdWithoutBytes)
	if !strings.Contains(mdWithoutStr, "Fog lifted slowly.") {
		t.Fatalf("no-matter markdown export should preserve narrative prose:\n%s", mdWithoutStr)
	}
	for _, forbid := range sentinels {
		if strings.Contains(mdWithoutStr, forbid) {
			t.Fatalf("--no-matter markdown export must omit %q:\n%s", forbid, mdWithoutStr)
		}
	}

	// Export EPUB default vs --no-matter.
	epubWith := filepath.Join(tmp, "with-matter.epub")
	if _, err := runMatterCLI(t, "-p", proj.Root, "export", "epub", epubWith); err != nil {
		t.Fatalf("export epub default failed: %v", err)
	}
	withFiles := readZipTextFiles(t, epubWith)
	if !strings.Contains(withFiles["OEBPS/fm-001.xhtml"], "Front matter sentinel prose.") ||
		!strings.Contains(withFiles["OEBPS/bm-001.xhtml"], "Back matter sentinel prose.") ||
		!strings.Contains(withFiles["OEBPS/ch-001.xhtml"], "Chapter epigraph sentinel.") {
		t.Fatalf("default EPUB export should include front/back matter and chapter epigraph")
	}

	epubWithout := filepath.Join(tmp, "no-matter.epub")
	if _, err := runMatterCLI(t, "-p", proj.Root, "export", "epub", "--no-matter", epubWithout); err != nil {
		t.Fatalf("export epub --no-matter failed: %v", err)
	}
	withoutFiles := readZipTextFiles(t, epubWithout)
	if _, ok := withoutFiles["OEBPS/fm-001.xhtml"]; ok {
		t.Fatal("--no-matter EPUB should not contain front matter file")
	}
	if _, ok := withoutFiles["OEBPS/bm-001.xhtml"]; ok {
		t.Fatal("--no-matter EPUB should not contain back matter file")
	}
	if strings.Contains(withoutFiles["OEBPS/ch-001.xhtml"], "Chapter epigraph sentinel.") {
		t.Fatal("--no-matter EPUB should omit chapter epigraph")
	}

	// Verify series export epub --no-matter flag is wired via registerEPUBExportFlags & buildOmnibusOptsFromCLIFlags.
	if seriesExportEPUBCmd.Flags().Lookup("no-matter") == nil {
		t.Fatal("expected --no-matter flag on series export epub command")
	}
	srDir := filepath.Join(tmp, "series")
	sr, err := series.InitSeries(srDir, "Harbor Trilogy", "Clara Vance", "Desc")
	if err != nil {
		t.Fatalf("InitSeries: %v", err)
	}
	if _, _, _, err := sr.AttachBook(proj.Root, 1, false); err != nil {
		t.Fatalf("AttachBook: %v", err)
	}
	omnibusWithMatter := filepath.Join(tmp, "omnibus-with-matter.epub")
	if _, err := runMatterCLI(
		t,
		"-p", sr.Root,
		"series", "export", "epub",
		omnibusWithMatter,
	); err != nil {
		t.Fatalf("series export epub default failed: %v", err)
	}
	omniWithFiles := readZipTextFiles(t, omnibusWithMatter)
	foundOmnibusFront := false
	for _, body := range omniWithFiles {
		if strings.Contains(body, "Front matter sentinel prose.") {
			foundOmnibusFront = true
			break
		}
	}
	if !foundOmnibusFront {
		t.Fatal("default series export epub should include book front matter")
	}

	omnibusNoMatter := filepath.Join(tmp, "omnibus-no-matter.epub")
	if _, err := runMatterCLI(
		t,
		"-p", sr.Root,
		"series", "export", "epub",
		"--no-matter",
		omnibusNoMatter,
	); err != nil {
		t.Fatalf("series export epub --no-matter failed: %v", err)
	}
	omniFiles := readZipTextFiles(t, omnibusNoMatter)
	for name, body := range omniFiles {
		for _, forbid := range sentinels {
			if strings.Contains(body, forbid) {
				t.Fatalf("series export epub --no-matter leaked %q in %s", forbid, name)
			}
		}
	}
}
