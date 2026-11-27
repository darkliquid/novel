package skills_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/darkliquid/novel-mcp/pkg/skills"
)

func TestListGetAndExportSkills(t *testing.T) {
	t.Parallel()

	all, err := skills.List()
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(all) != 7 {
		t.Fatalf("expected 7 embedded skills, got %d", len(all))
	}

	byShort, err := skills.Get("writer")
	if err != nil {
		t.Fatalf("Get(writer): %v", err)
	}
	if byShort.Name != "novel-writer" || !strings.Contains(byShort.Content, "project_overview") {
		t.Fatalf("unexpected writer skill: %+v", byShort)
	}

	byFull, err := skills.Get("novel-drafter")
	if err != nil {
		t.Fatalf("Get(novel-drafter): %v", err)
	}
	if !strings.Contains(byFull.Description, "Drafting") && !strings.Contains(byFull.Content, "get_drafting_context") {
		t.Fatalf("unexpected drafter skill: %+v", byFull)
	}

	dest := t.TempDir()
	written, err := skills.Export(dest, []string{"drafter", "novel-dev-editor"})
	if err != nil {
		t.Fatalf("Export: %v", err)
	}
	if len(written) != 2 {
		t.Fatalf("expected 2 exported skills, got %d", len(written))
	}
	for _, p := range written {
		if _, statErr := os.Stat(p); statErr != nil {
			t.Fatalf("expected %s to exist: %v", p, statErr)
		}
	}
	if _, statErr := os.Stat(filepath.Join(dest, "novel-drafter", "SKILL.md")); statErr != nil {
		t.Fatalf("expected novel-drafter/SKILL.md: %v", statErr)
	}
}
