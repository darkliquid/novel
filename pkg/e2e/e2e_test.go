package e2e_test

import (
	"context"
	"os"
	"os/exec"
	"testing"

	"github.com/darkliquid/novel/pkg/e2e"
)

func TestMultiAuthorEndToEndScenario(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	rep, err := e2e.RunMultiAuthorScenario(ctx, e2e.Options{
		WorkRoot: t.TempDir(),
	})
	if err != nil {
		t.Fatalf("multi-author e2e scenario failed: %v", err)
	}
	if len(rep.Acts) != 7 {
		t.Fatalf("expected 7 acts, got %d", len(rep.Acts))
	}
	act5 := rep.Acts[4]
	if act5.AIWords == 0 || act5.HumanWords == 0 || act5.EditedAIW == 0 {
		t.Fatalf("expected all 3 attribution modes in Act 5, got %+v", act5)
	}
	act6 := rep.Acts[5]
	if act6.Conflicts != 1 {
		t.Fatalf("expected 1 conflict in Act 6, got %+v", act6)
	}
	act7 := rep.Acts[6]
	if act7.SnapshotRef == "" || act7.TotalWords == 0 {
		t.Fatalf("expected pre-sync snapshot rollback in Act 7, got %+v", act7)
	}
}

func TestStudioDemoScenarioHeadless(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	rep, err := e2e.RunStudioDemoScenario(ctx, e2e.Options{
		WorkRoot:   t.TempDir(),
		FastRecord: true,
	})
	if err != nil {
		t.Fatalf("studio demo scenario failed: %v", err)
	}
	if rep.FrameCount < 15 || len(rep.Steps) < 6 {
		t.Fatalf("expected >=15 frames and >=6 steps in studio demo, got frames=%d steps=%v",
			rep.FrameCount, rep.Steps)
	}
}

func TestMultiAuthorTmuxDemoRecorder(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping tmux/ffmpeg demo video rasterization in -short mode")
	}
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip("tmux not installed")
	}
	if err := exec.Command("tmux", "-V").Run(); err != nil {
		t.Skipf("tmux not runnable: %v", err)
	}
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg not installed")
	}
	if err := exec.Command("ffmpeg", "-version").Run(); err != nil {
		t.Skipf("ffmpeg not runnable: %v", err)
	}
	t.Parallel()
	ctx := context.Background()
	outDir := t.TempDir()
	rep, err := e2e.RunMultiAuthorScenario(ctx, e2e.Options{
		WorkRoot:   t.TempDir(),
		RecordDir:  outDir,
		FastRecord: true,
	})
	if err != nil {
		t.Fatalf("multi-author tmux demo recording failed: %v", err)
	}
	if rep.Artifacts == nil {
		t.Fatal("expected demo artifacts to be produced")
	}
	for _, path := range []string{
		rep.Artifacts.CastPath,
		rep.Artifacts.GIFPath,
		rep.Artifacts.MP4Path,
		rep.Artifacts.TapePath,
	} {
		st, sErr := os.Stat(path)
		if sErr != nil || st.Size() == 0 {
			t.Fatalf("expected non-empty recorded artifact %s (err=%v)", path, sErr)
		}
	}
}
