package studio

import (
	"strings"
	"testing"
)

func TestGenerateRewriteLayoutAllMultiplexers(t *testing.T) {
	projRoot := t.TempDir()

	cases := []struct {
		name     string
		mux      string
		agent    string
		expected []string
		forbid   []string
	}{
		{
			name:  "tmux rewrite 3-column",
			mux:   muxTmux,
			agent: "claude",
			expected: []string{
				"#!/usr/bin/env bash",
				`tmux select-pane -t "$AGENT_PANE" -T "agent"`,
				`REF_PANE="$(tmux split-window -h -d -P -F '#{pane_id}' -l 68% -t "$AGENT_PANE"`,
				`studio reference --compare auto -p`,
				`tmux select-pane -t "$REF_PANE" -T "reference"`,
				`MS_PANE="$(tmux split-window -h -d -P -F '#{pane_id}' -l 50% -t "$REF_PANE"`,
				`studio manuscript -p`,
				`tmux select-pane -t "$MS_PANE" -T "manuscript"`,
			},
			forbid: []string{"BIBLE_PANE", "STATS_PANE"},
		},
		{
			name:  "zellij rewrite 3-column",
			mux:   muxZellij,
			agent: "codex",
			expected: []string{
				`pane split_direction="vertical"`,
				`pane name="Agent" focus=true size="32%" command="codex"`,
				`pane name="Reference" size="34%"`,
				`args "studio" "reference" "--compare" "auto" "-p"`,
				`pane name="Manuscript" size="34%"`,
				`args "studio" "manuscript" "-p"`,
			},
			forbid: []string{"Story Bible", `pane name="Stats"`},
		},
		{
			name:  "herdr rewrite 3-column",
			mux:   muxHerdr,
			agent: "gemini",
			expected: []string{
				"#!/usr/bin/env bash",
				`AGENT_PANE=`,
				`herdr pane split --pane "$AGENT_PANE" --direction right --ratio 0.68`,
				`herdr pane rename "$REF_PANE" "reference"`,
				`studio reference --compare auto -p`,
				`herdr pane split --pane "$REF_PANE" --direction right --ratio 0.50`,
				`herdr pane rename "$MS_PANE" "manuscript"`,
				`studio manuscript -p`,
			},
			forbid: []string{"BIBLE_PANE", "STATS_PANE"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			out, err := GenerateLayoutWithAgent(tc.mux, PresetRewrite, projRoot, tc.agent)
			if err != nil {
				t.Fatalf("GenerateLayoutWithAgent(%q, %q) failed: %v", tc.mux, PresetRewrite, err)
			}
			for _, want := range tc.expected {
				if !strings.Contains(out, want) {
					t.Errorf("%s rewrite layout missing %q:\n%s", tc.mux, want, out)
				}
			}
			for _, bad := range tc.forbid {
				if strings.Contains(out, bad) {
					t.Errorf("%s rewrite layout unexpectedly contained %q:\n%s", tc.mux, bad, out)
				}
			}
		})
	}

	t.Run("unknown preset error", func(t *testing.T) {
		_, err := GenerateLayoutWithAgent(muxTmux, "not-a-preset", projRoot, DefaultAgentKind)
		if err == nil {
			t.Fatal("expected error for unknown preset")
		}
		if !strings.Contains(err.Error(), "companion|writers-room|rewrite|full") {
			t.Fatalf("unexpected error message: %v", err)
		}
	})
}
