package storage_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/darkliquid/novel/pkg/bible"
	"github.com/darkliquid/novel/pkg/comments"
	"github.com/darkliquid/novel/pkg/core"
	"github.com/darkliquid/novel/pkg/storage"
)

func TestSanitizeTextInvisibleSpacesHyphensAndLiteraryMarks(t *testing.T) {
	t.Parallel()

	raw := "\uFEFFHe\u200Bllo\u202Fworld\u00A0—\u2009“self\u2011taught”\u00AD\u2062\u202E" +
		"\U000E0061\U000E0062\uFE00\u034F and\u2003more…\u2028next\u2029para  here.   \r\n"
	got, rep := storage.SanitizeText(raw)

	want := "Hello world — “self-taught” and more…\nnext\n\npara here.\n"
	if got != want {
		t.Fatalf("SanitizeText mismatch:\ngot:  %q\nwant: %q", got, want)
	}
	if rep.InvisibleChars == 0 || rep.AnomalousSpaces == 0 || rep.AnomalousHyphens == 0 ||
		rep.LineSeparators == 0 || rep.WhitespaceCleanup == 0 {
		t.Fatalf("expected non-zero anomaly breakdown, got %+v", rep)
	}

	// Sanitization must be idempotent.
	got2, rep2 := storage.SanitizeText(got)
	if got2 != got || rep2.Total != 0 {
		t.Fatalf("expected idempotent second pass with 0 anomalies, got %q (%+v)", got2, rep2)
	}
}

func TestSanitizeTextEmojiZWJAndVS16Preservation(t *testing.T) {
	t.Parallel()

	// Valid emoji sequences (ZWJ family, VS-16 heart, pirate flag, keycap) must survive,
	// while stray ZWJ and VS-16 embedded in prose words must be stripped.
	in := "Text message: \U0001F468\u200D\U0001F469\u200D\U0001F467 \u2764\uFE0F 1\uFE0F\u20E3 — " +
		"but str\u200Day and wa\uFE0Ftermark are cleaned."
	got, rep := storage.SanitizeText(in)

	want := "Text message: \U0001F468\u200D\U0001F469\u200D\U0001F467 \u2764\uFE0F 1\uFE0F\u20E3 — " +
		"but stray and watermark are cleaned."
	if got != want {
		t.Fatalf("emoji preservation mismatch:\ngot:  %q\nwant: %q", got, want)
	}
	if rep.InvisibleChars != 2 {
		t.Fatalf("expected exactly 2 stray invisible chars stripped, got %+v", rep)
	}
}

func TestSanitizeTextContextAwareHomoglyphsAndNFC(t *testing.T) {
	t.Parallel()

	// Mixed Cyrillic/Greek homoglyphs + isolated spoofed letter + fullwidth + NFD accent.
	// Genuine Cyrillic ("Привет") and Greek ("λόγος") must remain intact.
	in := "h\u0435llo \u0391lpha \u0430 cat \uFF21\uFF22 cafe\u0301 — she whispered Привет and λόγος."
	got, rep := storage.SanitizeText(in)

	want := "hello Alpha a cat AB café — she whispered Привет and λόγος."
	if got != want {
		t.Fatalf("homoglyph/NFC mismatch:\ngot:  %q\nwant: %q", got, want)
	}
	if rep.Homoglyphs < 4 || rep.NonNFC != 1 {
		t.Fatalf("expected >=4 homoglyphs and 1 non-NFC fix, got %+v", rep)
	}
}

func TestSanitizeHTMLPreservesEntitiesAndInlineSpaces(t *testing.T) {
	t.Parallel()

	rawHTML := `<p>She met&#8203; <span data-entity="elena">El&#x0435;na</span>&nbsp;at&#x202f;<em>dawn</em>.</p>`
	got, rep := storage.SanitizeHTML(rawHTML)

	want := `<p>She met <span data-entity="elena">Elena</span> at <em>dawn</em>.</p>`
	if got != want {
		t.Fatalf("SanitizeHTML mismatch:\ngot:  %q\nwant: %q", got, want)
	}
	if rep.Total == 0 {
		t.Fatalf("expected anomalies reported for dirty HTML, got %+v", rep)
	}
}

func TestSavePathsAlwaysSanitizeText(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "sanitized-novel")
	proj, err := storage.InitProject(dir, "Clean\u200B Novel", "Al\u0456ce", core.ProseFormatNEOHTML)
	if err != nil {
		t.Fatal(err)
	}

	// Manifest title and author sanitized on save.
	reopened, err := storage.OpenProject(dir)
	if err != nil {
		t.Fatal(err)
	}
	if reopened.Manifest.Title != "Clean Novel" || reopened.Manifest.Author != "Alice" {
		t.Fatalf("expected sanitized manifest, got title=%q author=%q",
			reopened.Manifest.Title, reopened.Manifest.Author)
	}

	// Chapter prose sanitized on SaveChapter (both raw UTF-8 and HTML entity watermarks).
	chID := proj.Manifest.ChapterOrder[0]
	dirtyHTML := "<p>El\u0435na\u200B stepped\u202Fonto the self\u2011built pier — \u2764\uFE0F.</p>"
	if _, err := proj.SaveChapter(chID, []core.Scene{{
		ID:          chID + "#s1",
		ChapterID:   chID,
		ChapterNum:  1,
		SceneInChap: 1,
		Paragraphs:  []core.Paragraph{{Index: 0, HTML: dirtyHTML}},
	}}); err != nil {
		t.Fatal(err)
	}
	rawDisk, err := os.ReadFile(proj.ChapterPath(chID))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(rawDisk), "\u200B") || strings.Contains(string(rawDisk), "\u202F") ||
		strings.Contains(string(rawDisk), "\u0435") || strings.Contains(string(rawDisk), "\u2011") {
		t.Fatalf("chapter file still contains anomalies: %q", string(rawDisk))
	}
	if !strings.Contains(string(rawDisk), "Elena stepped onto the self-built pier — \u2764\uFE0F.") {
		t.Fatalf("unexpected sanitized chapter on disk: %q", string(rawDisk))
	}

	// Scene sheet sanitized on SaveSceneSheets.
	if err := proj.SaveSceneSheets(chID, []core.SceneSheet{{
		ID:          chID + "#s1",
		ChapterID:   chID,
		SceneInChap: 1,
		Title:       "Pi\u0435r\u200B Arrival",
		Goal:        "Cross\u202Fthe gate",
	}}); err != nil {
		t.Fatal(err)
	}
	sheets, err := proj.LoadSceneSheets(chID)
	if err != nil || len(sheets) != 1 || sheets[0].Title != "Pier Arrival" || sheets[0].Goal != "Cross the gate" {
		t.Fatalf("expected sanitized scene sheet, got %+v (err=%v)", sheets, err)
	}

	// Story Bible note sanitized on UpsertNote.
	g, err := bible.LoadGraph(proj)
	if err != nil {
		t.Fatal(err)
	}
	note, err := bible.UpsertNote(proj, g, core.Note{
		Type:    core.NoteTypeCharacter,
		Title:   "El\u0435na\u200B Vance",
		Aliases: []string{"El\u0435na"},
		Body:    "Carries\u202Fa self\u2011made compass.",
	})
	if err != nil {
		t.Fatal(err)
	}
	if note.Title != "Elena Vance" || note.Body != "Carries a self-made compass." {
		t.Fatalf("expected sanitized Bible note, got %+v", note)
	}

	// Comment sanitized on AddComment / SaveComments.
	cmt, err := comments.AddComment(proj, core.Comment{
		Scope:            core.ScopeBook,
		Body:             "Fix\u200B spacing\u202Fhere.",
		Quote:            "self\u2011built",
		SuggestedReplace: "hand\u2011built",
	})
	if err != nil {
		t.Fatal(err)
	}
	if cmt.Body != "Fix spacing here." || cmt.Quote != "self-built" || cmt.SuggestedReplace != "hand-built" {
		t.Fatalf("expected sanitized comment, got %+v", cmt)
	}
}

func FuzzSanitizeText(f *testing.F) {
	f.Add("Hello\u200Bworld\u202F—\u2011test Привет h\u0435llo \U0001F468\u200D\U0001F469")
	f.Add("cafe\u0301 \U000E0061\uFE0F 1\uFE0F\u20E3")
	f.Fuzz(func(t *testing.T, input string) {
		first, _ := storage.SanitizeText(input)
		second, rep := storage.SanitizeText(first)
		if first != second {
			t.Fatalf("SanitizeText not idempotent:\nfirst:  %q\nsecond: %q\nrep: %+v", first, second, rep)
		}
	})
}
