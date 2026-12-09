package skills_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/darkliquid/novel/pkg/skills"
)

func TestListGetAndExportSkills(t *testing.T) {
	t.Parallel()

	all, err := skills.List()
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(all) != 14 {
		t.Fatalf("expected 14 embedded skills, got %d", len(all))
	}
	for _, sk := range all {
		if sk.Name == "" || sk.Description == "" {
			t.Fatalf("expected non-empty name and description for %+v", sk)
		}
		if strings.HasPrefix(sk.Description, ">") || strings.HasPrefix(sk.Description, "|") {
			t.Fatalf("expected parsed YAML description for %s, got %q", sk.Name, sk.Description)
		}
	}

	byShort, err := skills.Get("writer")
	if err != nil {
		t.Fatalf("Get(writer): %v", err)
	}
	if byShort.Name != "novel-writer" || !strings.Contains(byShort.Content, "project_overview") ||
		!strings.Contains(byShort.Content, "novel edit-tools") {
		t.Fatalf("unexpected writer skill: %+v", byShort)
	}

	byFull, err := skills.Get("novel-drafter")
	if err != nil {
		t.Fatalf("Get(novel-drafter): %v", err)
	}
	if !strings.Contains(byFull.Description, "Drafting") && !strings.Contains(byFull.Content, "get_drafting_context") {
		t.Fatalf("unexpected drafter skill: %+v", byFull)
	}
	if !strings.Contains(byFull.Content, "novel edit-tools sync-dir") {
		t.Fatalf("expected novel-drafter to reference edit-tools sync-dir: %+v", byFull)
	}

	atelier, err := skills.Get("atelier")
	if err != nil {
		t.Fatalf("Get(atelier): %v", err)
	}
	if !strings.Contains(atelier.Content, "novel edit-tools rename") {
		t.Fatalf("expected novel-atelier to reference edit-tools rename: %+v", atelier)
	}

	hygiene, err := skills.Get("prose-hygiene")
	if err != nil {
		t.Fatalf("Get(prose-hygiene): %v", err)
	}
	if hygiene.Name != "novel-prose-hygiene" || len(hygiene.References) != 1 {
		t.Fatalf("unexpected prose-hygiene skill: %+v", hygiene)
	}
	ref, err := hygiene.GetReference("references/forensic-audit-gate.md")
	if err != nil {
		t.Fatalf("GetReference: %v", err)
	}
	if !strings.Contains(ref.Content, "novel lint forensic") || !strings.Contains(ref.Content, "forensic_lint") {
		t.Fatalf("unexpected forensic-audit-gate content: %q", ref.Content)
	}
	if _, missingErr := hygiene.GetReference("references/nonexistent.md"); missingErr == nil {
		t.Fatal("expected error for missing reference")
	}

	dest := t.TempDir()
	written, err := skills.Export(dest, []string{"drafter", "novel-dev-editor", "prose-hygiene"})
	if err != nil {
		t.Fatalf("Export: %v", err)
	}
	if len(written) != 4 {
		t.Fatalf("expected 4 exported files (3 SKILL.md + 1 reference), got %d: %v", len(written), written)
	}
	for _, p := range written {
		if _, statErr := os.Stat(p); statErr != nil {
			t.Fatalf("expected %s to exist: %v", p, statErr)
		}
	}
	if _, statErr := os.Stat(filepath.Join(dest, "novel-drafter", "SKILL.md")); statErr != nil {
		t.Fatalf("expected novel-drafter/SKILL.md: %v", statErr)
	}
	if _, statErr := os.Stat(
		filepath.Join(dest, "novel-prose-hygiene", "references", "forensic-audit-gate.md"),
	); statErr != nil {
		t.Fatalf("expected novel-prose-hygiene/references/forensic-audit-gate.md: %v", statErr)
	}
}

func TestCritiqueAndQASkills(t *testing.T) {
	t.Parallel()

	cases := []struct {
		query    string
		wantName string
		wantRefs []string
	}{
		{
			query:    "critique",
			wantName: "novel-critique",
			wantRefs: []string{"references/critique-modes.md"},
		},
		{
			query:    "critique-hooks",
			wantName: "novel-critique-hooks",
		},
		{
			query:    "critique-perspectives",
			wantName: "novel-critique-perspectives",
		},
		{
			query:    "qa-continuity",
			wantName: "novel-qa-continuity",
			wantRefs: []string{"references/structural-audits.md"},
		},
		{
			query:    "qa-experience",
			wantName: "novel-qa-experience",
		},
		{
			query:    "qa-prose",
			wantName: "novel-qa-prose",
			wantRefs: []string{"references/ai-writing-patterns.md", "references/good-prose.md"},
		},
	}

	for _, tc := range cases {
		sk, err := skills.Get(tc.query)
		if err != nil {
			t.Fatalf("Get(%q): %v", tc.query, err)
		}
		if sk.Name != tc.wantName {
			t.Fatalf("Get(%q): expected name %q, got %q", tc.query, tc.wantName, sk.Name)
		}
		if len(sk.References) != len(tc.wantRefs) {
			t.Fatalf("Get(%q): expected %d references, got %d", tc.query, len(tc.wantRefs), len(sk.References))
		}
		for _, refPath := range tc.wantRefs {
			ref, refErr := sk.GetReference(refPath)
			if refErr != nil {
				t.Fatalf("GetReference(%q, %q): %v", sk.Name, refPath, refErr)
			}
			if strings.TrimSpace(ref.Content) == "" {
				t.Fatalf("expected non-empty reference %q for %s", refPath, sk.Name)
			}
		}
	}

	dest := t.TempDir()
	written, err := skills.Export(dest, nil)
	if err != nil {
		t.Fatalf("Export(all): %v", err)
	}
	if len(written) != 19 {
		t.Fatalf("expected 19 exported files (14 SKILL.md + 5 references), got %d: %v", len(written), written)
	}
}
