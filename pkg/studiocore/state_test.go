package studiocore_test

import (
	"strings"
	"testing"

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
