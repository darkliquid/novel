package studiodemo_test

import (
	"context"
	"testing"

	"github.com/darkliquid/novel/pkg/e2e"
	"github.com/darkliquid/novel/pkg/e2e/studiodemo"
)

func TestStudioDemoScenarioHeadless(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	rep, err := studiodemo.RunStudioDemoScenario(ctx, e2e.Options{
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
