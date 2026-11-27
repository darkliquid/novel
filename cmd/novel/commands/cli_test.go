package commands_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/darkliquid/novel-mcp/pkg/core"
	"github.com/darkliquid/novel-mcp/pkg/skills"
	"github.com/darkliquid/novel-mcp/pkg/stats"
	"github.com/darkliquid/novel-mcp/pkg/storage"
)

func TestCLIProjectFixtureCreation(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "cli-novel")
	proj, err := storage.InitProject(dir, "CLI Smoke", "Author", core.ProseFormatNEOHTML)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(proj.Root, "book.json")); err != nil {
		t.Fatalf("expected book.json: %v", err)
	}

	allSkills, err := skills.List()
	if err != nil || len(allSkills) == 0 {
		t.Fatalf("expected embedded skills list, got len=%d err=%v", len(allSkills), err)
	}
	rep, err := stats.ComputeGranularStats(proj, "three-act")
	if err != nil || rep.Framework != "three-act" {
		t.Fatalf("expected granular stats on empty fixture: %+v err=%v", rep, err)
	}
}
