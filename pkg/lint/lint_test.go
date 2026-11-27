package lint_test

import (
	"context"
	"os/exec"
	"testing"

	"github.com/darkliquid/novel-mcp/pkg/lint"
)

func TestNativeProseLinter(t *testing.T) {
	t.Parallel()
	prose := `"I felt angry," she said softly.

Gavin saw the colour fade from the gray wall, then the color shifted to grey. It was not just damp, but a testament to decay. Gavin checked the lock. Gavin checked the hinge. Gavin checked the bolt.`

	rep := lint.AnalyzeNative(prose, false)
	if rep.QuoteStyle != "straight" {
		t.Fatalf("expected straight quotes, got %q", rep.QuoteStyle)
	}
	if len(rep.OpenerRuns) != 1 || rep.OpenerRuns[0].Word != "gavin" {
		t.Fatalf("expected opener run for 'gavin', got %+v", rep.OpenerRuns)
	}
	if len(rep.AIHits) < 2 {
		t.Fatalf("expected AI pattern hits (not_just_but, testament_to), got %+v", rep.AIHits)
	}
	if len(rep.SpellingDrifts) != 2 {
		t.Fatalf("expected 2 UK/US spelling drifts, got %+v", rep.SpellingDrifts)
	}
}

func TestValeIntegrationIfAvailable(t *testing.T) {
	t.Parallel()
	if _, err := exec.LookPath("vale"); err != nil {
		t.Skip("vale not installed in PATH")
	}
	dir := t.TempDir()
	prose := "He felt angry and nodded his head. It was not just cold, but a testament to winter.\n"
	rep := lint.RunVale(context.Background(), dir, prose, "", false)
	if !rep.Available || rep.Error != "" {
		t.Fatalf("expected clean Vale run, got %+v", rep)
	}
	if len(rep.Findings) == 0 {
		t.Fatalf("expected Vale findings from NovelCraft/AITells, got 0")
	}
}
