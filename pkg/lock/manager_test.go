package lock_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/darkliquid/novel-mcp/pkg/lock"
	"github.com/darkliquid/novel-mcp/pkg/storage"
)

func TestLeaseLifecycleAndExternalLock(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	mgr := lock.NewManager(dir)
	ctx := context.Background()

	lease, err := mgr.AcquireLease(ctx, "chapter:ch-1", "agent-a", time.Minute)
	if err != nil {
		t.Fatalf("AcquireLease failed: %v", err)
	}
	if err := mgr.VerifyLease(ctx, "chapter:ch-1", "agent-b"); !errors.Is(err, lock.ErrLeased) {
		t.Fatalf("expected ErrLeased for agent-b, got %v", err)
	}
	if err := mgr.VerifyLease(ctx, "chapter:ch-1", lease.Token); err != nil {
		t.Fatalf("VerifyLease with valid token failed: %v", err)
	}
	if err := mgr.ReleaseLease(ctx, "chapter:ch-1", lease.Token); err != nil {
		t.Fatalf("ReleaseLease failed: %v", err)
	}

	verrous := filepath.Join(dir, "verrous")
	if err := os.MkdirAll(verrous, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(verrous, "app.lock"), []byte("1"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := mgr.CheckExternalLocks(); !errors.Is(err, lock.ErrExternalLock) {
		t.Fatalf("expected ErrExternalLock, got %v", err)
	}
}

func TestParagraphThreeWayMerge(t *testing.T) {
	t.Parallel()
	base := `<p>Paragraph one.</p><p>Paragraph two.</p>`
	curr := `<p>Paragraph one edited by human.</p><p>Paragraph two.</p>`
	inc := `<p>Paragraph one.</p><p>Paragraph two edited by agent.</p>`

	merged, conflicts, err := lock.MergeOrVerify("ch-1", base, curr, inc, storage.ContentHash([]byte(base)))
	if err != nil {
		t.Fatalf("expected clean 3-way merge, got err=%v conflicts=%+v", err, conflicts)
	}
	want := `<p>Paragraph one edited by human.</p><p>Paragraph two edited by agent.</p>`
	if merged != want {
		t.Fatalf("merged mismatch:\ngot:  %s\nwant: %s", merged, want)
	}

	conflictInc := `<p>Paragraph one edited by agent.</p><p>Paragraph two.</p>`
	_, conflicts, err = lock.MergeOrVerify("ch-1", base, curr, conflictInc, storage.ContentHash([]byte(base)))
	if !errors.Is(err, lock.ErrConflict) || len(conflicts) != 1 {
		t.Fatalf("expected 1 conflict, got err=%v conflicts=%+v", err, conflicts)
	}
}
