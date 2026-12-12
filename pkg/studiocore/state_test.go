package studiocore_test

import (
	"os"
	"strings"
	"testing"

	"github.com/darkliquid/novel/pkg/lofi"
	"github.com/darkliquid/novel/pkg/studiocore"
)

func TestParseViewModeReference(t *testing.T) {
	t.Parallel()

	validCases := []string{"reference", "ref", "compare", "REFERENCE", "  Ref  "}
	for _, in := range validCases {
		got, err := studiocore.ParseViewMode(in)
		if err != nil {
			t.Fatalf("ParseViewMode(%q) returned unexpected error: %v", in, err)
		}
		if got != studiocore.ViewReference {
			t.Fatalf("ParseViewMode(%q) = %q, want %q", in, got, studiocore.ViewReference)
		}
	}

	_, err := studiocore.ParseViewMode("bogus-view")
	if err == nil {
		t.Fatal("ParseViewMode(\"bogus-view\") expected error, got nil")
	}
	wantSubstr := "(want manuscript|bible|outline|stats|search|reference)"
	if !strings.Contains(err.Error(), wantSubstr) {
		t.Fatalf("ParseViewMode invalid error = %q, want substring %q", err.Error(), wantSubstr)
	}
}

func TestFocusStateRefFilterRoundTrip(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	want := studiocore.FocusState{
		View:      studiocore.ViewReference,
		RefFilter: lofi.ModeSkeleton,
	}
	if err := studiocore.SaveState(dir, want); err != nil {
		t.Fatalf("SaveState returned unexpected error: %v", err)
	}

	got, ok, err := studiocore.LoadState(dir)
	if err != nil {
		t.Fatalf("LoadState returned unexpected error: %v", err)
	}
	if !ok {
		t.Fatal("LoadState reported state missing after SaveState")
	}
	if got.RefFilter != lofi.ModeSkeleton {
		t.Fatalf("LoadState RefFilter = %q, want %q", got.RefFilter, lofi.ModeSkeleton)
	}

	emptyDir := t.TempDir()
	emptyState := studiocore.FocusState{
		View: studiocore.ViewReference,
	}
	if err := studiocore.SaveState(emptyDir, emptyState); err != nil {
		t.Fatalf("SaveState(empty) returned unexpected error: %v", err)
	}

	raw, err := os.ReadFile(studiocore.StateFilePath(emptyDir))
	if err != nil {
		t.Fatalf("ReadFile(state) returned unexpected error: %v", err)
	}
	if strings.Contains(string(raw), "refFilter") {
		t.Fatalf("expected refFilter to be omitted when empty, got:\n%s", string(raw))
	}

	gotEmpty, ok, err := studiocore.LoadState(emptyDir)
	if err != nil {
		t.Fatalf("LoadState(empty) returned unexpected error: %v", err)
	}
	if !ok {
		t.Fatal("LoadState(empty) reported state missing after SaveState")
	}
	if gotEmpty.RefFilter != "" {
		t.Fatalf("LoadState(empty) RefFilter = %q, want empty", gotEmpty.RefFilter)
	}
}
