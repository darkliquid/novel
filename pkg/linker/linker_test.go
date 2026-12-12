package linker_test

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/darkliquid/novel/pkg/bible"
	"github.com/darkliquid/novel/pkg/core"
	"github.com/darkliquid/novel/pkg/linker"
	"github.com/darkliquid/novel/pkg/nlp"
	"github.com/darkliquid/novel/pkg/storage"
)

func TestNonCanonicalAliasAndExplicitLinking(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "linker-test")
	proj, err := storage.InitProject(dir, "Linker Test", "Tester", core.ProseFormatNEOHTML)
	if err != nil {
		t.Fatal(err)
	}
	g, err := bible.LoadGraph(proj)
	if err != nil {
		t.Fatal(err)
	}
	brandon, err := bible.UpsertNote(proj, g, core.Note{
		ID:                "brandon-lee",
		Type:              core.NoteTypeCharacter,
		Title:             "Brandon Lee",
		Aliases:           []string{"Brandon", "Lee"},
		ContextualAliases: []string{"the courier"},
		Body:              "Protagonist.",
	})
	if err != nil {
		t.Fatal(err)
	}

	gz := linker.NewGazetteer(g)
	p := core.Paragraph{
		Index:     0,
		PlainText: "Brandon checked his watch. Seconds later, the courier slipped past the gate while Lee watched.",
	}
	mentions := gz.ScanParagraph(p, []string{brandon.ID})
	if len(mentions) != 3 {
		t.Fatalf("expected 3 mentions (Brandon, the courier, Lee), got %d: %+v", len(mentions), mentions)
	}
	for _, m := range mentions {
		if m.EntityID != brandon.ID {
			t.Fatalf("expected all mentions to resolve to brandon-lee, got %+v", m)
		}
	}

	compiled, unresolved := linker.ResolveExplicitLinks(g, "Ask [[Brandon Lee|Bran]] or [[Missing Person]].")
	if !strings.Contains(compiled, `<span data-entity="character:brandon-lee">Bran</span>`) {
		t.Fatalf("expected compiled entity span, got %q", compiled)
	}
	if len(unresolved) != 1 || unresolved[0] != "Missing Person" {
		t.Fatalf("expected 1 unresolved link, got %+v", unresolved)
	}
}

func FuzzLinker(f *testing.F) {
	f.Add("Brandon met the courier at [[Brandon Lee|Bran]]'s dock.")
	f.Fuzz(func(_ *testing.T, text string) {
		g := &bible.Graph{
			Notes: map[string]core.Note{
				"brandon-lee": {
					ID:                "brandon-lee",
					Type:              core.NoteTypeCharacter,
					Title:             "Brandon Lee",
					Aliases:           []string{"Brandon", "Lee"},
					ContextualAliases: []string{"the courier"},
				},
			},
		}
		gz := linker.NewGazetteer(g)
		_ = gz.ScanParagraph(core.Paragraph{Index: 0, PlainText: text}, []string{"brandon-lee"})
		_, _ = linker.ResolveExplicitLinks(g, text)
	})
}

func TestAuditManuscriptHygieneWithPOS(t *testing.T) {
	t.Parallel()
	g := &bible.Graph{
		Notes: map[string]core.Note{
			"brandon-lee": {
				ID:      "brandon-lee",
				Type:    core.NoteTypeCharacter,
				Title:   "Brandon Lee",
				Aliases: []string{"Brandon"},
			},
		},
	}

	chapters := []core.Chapter{
		{
			ID: "ch-01",
			Scenes: []core.Scene{
				{
					ID:        "ch-01#s1",
					GlobalNum: 1,
					Paragraphs: []core.Paragraph{
						{Index: 0, PlainText: `Vesper checked the lock. "STOP!" Brandon shouted.`},
					},
				},
				{
					ID:        "ch-01#s2",
					GlobalNum: 2,
					Paragraphs: []core.Paragraph{
						{Index: 0, PlainText: `Vesper stepped into the rain. "STOP!" he echoed.`},
					},
				},
				{
					ID:        "ch-01#s3",
					GlobalNum: 3,
					Paragraphs: []core.Paragraph{
						{Index: 0, PlainText: `Vesper turned back toward the harbor. "STOP!" cried the watchman.`},
					},
				},
			},
		},
	}

	// Default regex-only audit misses sentence-initial "Vesper".
	baseIssues := linker.AuditManuscriptHygiene(g, chapters, 3)
	for _, is := range baseIssues {
		if is.Kind == "uncarded_noun" && is.Surface == "Vesper" {
			t.Fatalf("expected default regex audit not to flag sentence-initial Vesper, got %+v", baseIssues)
		}
	}

	// POS-backed audit catches sentence-initial "Vesper" across 3 scenes while ignoring "STOP" and known "Brandon".
	posIssues := linker.AuditManuscriptHygieneWithPOS(g, chapters, 3, nlp.NewTagger())
	var foundVesper bool
	for _, is := range posIssues {
		if is.Kind != "uncarded_noun" {
			continue
		}
		if is.Surface == "Vesper" {
			foundVesper = true
		}
		if is.Surface == "STOP" || is.Surface == "Brandon" {
			t.Fatalf("unexpected uncarded_noun false positive %q in %+v", is.Surface, posIssues)
		}
	}
	if !foundVesper {
		t.Fatalf("expected POS audit to flag sentence-initial uncarded Vesper, got %+v", posIssues)
	}
}
