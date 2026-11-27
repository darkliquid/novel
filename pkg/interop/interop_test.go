package interop_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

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
