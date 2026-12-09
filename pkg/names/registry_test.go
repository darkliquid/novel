package names

import (
	"slices"
	"testing"

	"github.com/darkliquid/novel/pkg/bible"
	"github.com/darkliquid/novel/pkg/core"
	"github.com/darkliquid/novel/pkg/storage"
)

func TestExtractDistinctiveTokensMercerVariants(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		raw  string
		want []string
	}{
		{
			name: "titled person",
			raw:  "Inspector David Mercer",
			want: []string{"david", "mercer"},
		},
		{
			name: "street suffix",
			raw:  "Mercer Avenue",
			want: []string{"mercer"},
		},
		{
			name: "possessive business",
			raw:  "Mercer's Diner",
			want: []string{"mercer"},
		},
		{
			name: "curly possessive business",
			raw:  "Mercer\u2019s Diner",
			want: []string{"mercer"},
		},
		{
			name: "all generic words",
			raw:  "The Old Harbor Tavern",
			want: nil,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := ExtractDistinctiveTokens(tc.raw)
			if len(tc.want) == 0 {
				if len(got) != 0 {
					t.Fatalf("ExtractDistinctiveTokens(%q) = %v, want empty", tc.raw, got)
				}
				return
			}
			if !slices.Equal(got, tc.want) {
				t.Fatalf("ExtractDistinctiveTokens(%q) = %v, want %v", tc.raw, got, tc.want)
			}
		})
	}
}

func TestBuildRegistryAndLookupWithProseScan(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	proj, err := storage.InitProject(dir, "Ashwater Case", "Author", core.ProseFormatNEOHTML)
	if err != nil {
		t.Fatalf("InitProject: %v", err)
	}

	g, err := bible.LoadGraph(proj)
	if err != nil {
		t.Fatalf("LoadGraph: %v", err)
	}
	_, err = bible.UpsertNote(proj, g, core.Note{
		ID:      "david-mercer",
		Type:    core.NoteTypeCharacter,
		Title:   "David Mercer",
		Aliases: []string{"Inspector Mercer"},
	})
	if err != nil {
		t.Fatalf("UpsertNote: %v", err)
	}

	chID := proj.Manifest.ChapterOrder[0]
	scenes := []core.Scene{
		{
			ID:          "sc-1-1",
			ChapterID:   chID,
			ChapterNum:  1,
			SceneInChap: 1,
			GlobalNum:   1,
			Paragraphs: []core.Paragraph{
				{
					Index:     0,
					PlainText: "Suddenly David Mercer stopped outside Redwick Pharmacy and checked his watch.",
				},
			},
		},
	}
	if _, err := proj.SaveChapter(chID, scenes); err != nil {
		t.Fatalf("SaveChapter: %v", err)
	}

	reg, err := BuildRegistry([]*storage.Project{proj}, RegistryOptions{ScanProse: true})
	if err != nil {
		t.Fatalf("BuildRegistry: %v", err)
	}

	// Bible title + alias hits for "Mercer".
	mercerHits := reg.Lookup("Mercer")
	var sawTitle, sawAlias, sawMercerProse bool
	for _, h := range mercerHits {
		if h.FromProse && h.Normalized == "david mercer" {
			sawMercerProse = true
		}
		if !h.FromProse && h.EntityID == "david-mercer" && !h.IsAlias && h.RawName == "David Mercer" {
			sawTitle = true
		}
		if !h.FromProse && h.EntityID == "david-mercer" && h.IsAlias && h.RawName == "Inspector Mercer" {
			sawAlias = true
		}
	}
	if !sawTitle || !sawAlias {
		t.Fatalf("expected Bible title and alias hits for Mercer, got %+v", mercerHits)
	}
	if sawMercerProse {
		t.Fatalf("expected known Bible entity David Mercer to be skipped in prose scan, got %+v", mercerHits)
	}

	// Prose proper-noun hit for "Redwick Pharmacy".
	redwickHits := reg.Lookup("Redwick")
	if len(redwickHits) != 1 {
		t.Fatalf("expected 1 prose hit for Redwick, got %+v", redwickHits)
	}
	hit := redwickHits[0]
	if !hit.FromProse || hit.RawName != "Redwick Pharmacy" || hit.ChapterID != chID || hit.SceneNum != 1 {
		t.Fatalf("unexpected Redwick hit: %+v", hit)
	}
	if hit.Excerpt == "" {
		t.Fatalf("expected non-empty excerpt for prose hit")
	}

	// Sentence-initial common word "Suddenly" should not be indexed.
	if suddenHits := reg.Lookup("Suddenly"); len(suddenHits) != 0 {
		t.Fatalf("expected no hits for sentence-initial common word Suddenly, got %+v", suddenHits)
	}

	// Filter by note type and book ID.
	chars := reg.Filter(core.NoteTypeCharacter, proj.Manifest.ID)
	if len(chars) != 2 {
		t.Fatalf("expected 2 character entries (title + alias), got %+v", chars)
	}
}
