package commands

import (
	"slices"
	"testing"

	"github.com/darkliquid/novel/pkg/studiocore"
)

func TestParseStudioLauncherArgsAndFrontendResolution(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name        string
		args        []string
		configured  string
		wantFront   studiocore.Frontend
		wantForward []string
		wantPos     string
		wantErr     bool
	}{
		{
			name:        "default tui",
			args:        []string{"manuscript", "--layers", "entities"},
			configured:  "",
			wantFront:   studiocore.FrontendTUI,
			wantForward: []string{"manuscript", "--layers", "entities"},
			wantPos:     "manuscript",
		},
		{
			name:        "configured gui",
			args:        []string{"manuscript", "-p", "/tmp/book"},
			configured:  "gui",
			wantFront:   studiocore.FrontendGUI,
			wantForward: []string{"manuscript", "-p", "/tmp/book"},
			wantPos:     "manuscript",
		},
		{
			name:        "explicit tui flag overrides gui config",
			args:        []string{"--tui", "bible"},
			configured:  "gui",
			wantFront:   studiocore.FrontendTUI,
			wantForward: []string{"bible"},
			wantPos:     "bible",
		},
		{
			name:        "explicit gui flag overrides tui config",
			args:        []string{"--gui", "manuscript"},
			configured:  "tui",
			wantFront:   studiocore.FrontendGUI,
			wantForward: []string{"manuscript"},
			wantPos:     "manuscript",
		},
		{
			name:        "keys subcommand forces tui even when gui configured",
			args:        []string{"keys", "list"},
			configured:  "gui",
			wantFront:   studiocore.FrontendTUI,
			wantForward: []string{"keys", "list"},
			wantPos:     "keys",
		},
		{
			name:        "once flag forces tui even when gui configured",
			args:        []string{"manuscript", "--once", "--width", "120"},
			configured:  "gui",
			wantFront:   studiocore.FrontendTUI,
			wantForward: []string{"manuscript", "--once", "--width", "120"},
			wantPos:     "manuscript",
		},
		{
			name:       "invalid frontend rejected",
			args:       []string{"--frontend", "web"},
			configured: "",
			wantErr:    true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			spec, err := parseStudioLauncherArgs(tc.args)
			if err != nil {
				if !tc.wantErr {
					t.Fatalf("parseStudioLauncherArgs unexpected error: %v", err)
				}
				return
			}
			gotFront, err := resolveStudioFrontend(spec, tc.configured)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("expected error, got frontend=%q", gotFront)
				}
				return
			}
			if err != nil {
				t.Fatalf("resolveStudioFrontend unexpected error: %v", err)
			}
			if gotFront != tc.wantFront {
				t.Fatalf("frontend = %q, want %q", gotFront, tc.wantFront)
			}
			if spec.firstPositional != tc.wantPos {
				t.Fatalf("firstPositional = %q, want %q", spec.firstPositional, tc.wantPos)
			}
			if !slices.Equal(spec.forwardArgs, tc.wantForward) {
				t.Fatalf("forwardArgs = %v, want %v", spec.forwardArgs, tc.wantForward)
			}
		})
	}
}
