package studio

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
)

// Supported layout presets, terminal multiplexers, and default agent command.
const (
	PresetCompanion   = "companion"
	PresetWritersRoom = "writers-room"
	PresetRewrite     = "rewrite"
	PresetFull        = "full"
	DefaultAgentKind  = "claude"

	muxTmux    = "tmux"
	muxZellij  = "zellij"
	muxHerdr   = "herdr"
	agentShell = "shell"
)

func supportedHerdrAgentKinds() []string {
	return []string{
		"pi", "claude", "codex", "gemini", "cursor", "devin", "agy", "cline",
		"omp", "mastracode", "opencode", "copilot", "kimi", "kiro", "droid",
		"amp", "grok", "hermes", "kilo", "qodercli", "qwen", "letta", "maki", "muse",
	}
}

type parsedAgent struct {
	raw  string
	bin  string
	args []string
	kind string
}

func parseAgentSpec(agentSpec string) parsedAgent {
	trimmed := strings.TrimSpace(agentSpec)
	if trimmed == "" {
		trimmed = DefaultAgentKind
	}
	parts := strings.Fields(trimmed)
	bin := parts[0]
	var args []string
	if len(parts) > 1 {
		args = parts[1:]
	}
	base := strings.ToLower(filepath.Base(bin))
	kind := ""
	if slices.Contains(supportedHerdrAgentKinds(), base) {
		kind = base
	}
	return parsedAgent{
		raw:  trimmed,
		bin:  bin,
		args: args,
		kind: kind,
	}
}

// GenerateLayout produces a turnkey configuration or launch script for tmux, zellij, or herdr
// wired up with the default agent pane alongside independent novel studio view panes.
func GenerateLayout(multiplexer, preset, projectRoot string) (string, error) {
	return GenerateLayoutWithAgent(multiplexer, preset, projectRoot, DefaultAgentKind)
}

// GenerateLayoutWithAgent produces a turnkey configuration or launch script for tmux, zellij, or herdr
// configuring both the agent pane (via agentSpec, or "shell" for a plain shell) and novel studio view panes.
func GenerateLayoutWithAgent(multiplexer, preset, projectRoot, agentSpec string) (string, error) {
	mux := strings.ToLower(strings.TrimSpace(multiplexer))
	if mux == "" {
		mux = muxTmux
	}
	p := strings.ToLower(strings.TrimSpace(preset))
	if p == "" {
		p = PresetWritersRoom
	}
	switch p {
	case PresetCompanion, PresetWritersRoom, PresetRewrite, PresetFull:
	default:
		return "", fmt.Errorf("studio: unknown layout preset %q (want companion|writers-room|rewrite|full)", preset)
	}
	root := strings.TrimSpace(projectRoot)
	if root == "" {
		root = "."
	}
	if abs, err := filepath.Abs(root); err == nil {
		root = abs
	}
	ag := parseAgentSpec(agentSpec)
	novelBin := ResolveNovelBinaryPath()

	switch mux {
	case muxTmux:
		return renderTmuxLayout(p, root, novelBin, ag), nil
	case muxZellij:
		return renderZellijLayout(p, root, novelBin, ag), nil
	case muxHerdr:
		return renderHerdrLayout(p, root, novelBin, ag), nil
	default:
		return "", fmt.Errorf("studio: unknown multiplexer %q (want tmux|zellij|herdr)", multiplexer)
	}
}

// ResolveNovelBinaryPath returns the absolute path of the running novel binary (or falls back
// to ./novel, ./bin/novel, PATH lookup, or "novel" when invoked under go run / go test).
func ResolveNovelBinaryPath() string {
	if exe, err := os.Executable(); err == nil && exe != "" {
		if resolved, rErr := filepath.EvalSymlinks(exe); rErr == nil {
			exe = resolved
		}
		if abs, aErr := filepath.Abs(exe); aErr == nil {
			exe = abs
		}
		if !isGoEphemeralBinary(exe) {
			return exe
		}
	}
	for _, rel := range []string{"novel", filepath.Join("bin", "novel"), "novel.exe"} {
		if info, err := os.Stat(rel); err == nil && !info.IsDir() {
			if abs, aErr := filepath.Abs(rel); aErr == nil {
				return abs
			}
			return rel
		}
	}
	if p, err := exec.LookPath("novel"); err == nil && p != "" {
		if abs, aErr := filepath.Abs(p); aErr == nil {
			return abs
		}
		return p
	}
	return "novel"
}

func isGoEphemeralBinary(exePath string) bool {
	lower := strings.ToLower(exePath)
	return strings.Contains(lower, string(filepath.Separator)+"go-build") ||
		strings.HasSuffix(lower, ".test") ||
		strings.HasSuffix(lower, ".test.exe")
}

func renderTmuxLayout(preset, root, novelBin string, ag parsedAgent) string {
	var sb strings.Builder
	sb.WriteString("#!/usr/bin/env bash\n")
	sb.WriteString("# Turnkey tmux Writer's Room layout for novel studio\n")
	sb.WriteString("# Usage: bash <script> [session-name]\n")
	sb.WriteString("set -euo pipefail\n\n")
	fmt.Fprintf(&sb,
		"SESSION=\"${1:-novel-studio}\"\nPROJECT=%q\n"+
			"NOVEL_BIN=\"${NOVEL_BIN:-%s}\"\nAGENT_CMD=\"${NOVEL_AGENT:-%s}\"\n\n",
		root, novelBin, ag.raw)

	sb.WriteString("if tmux has-session -t \"$SESSION\" 2>/dev/null; then\n")
	sb.WriteString("  if [ -n \"${TMUX:-}\" ]; then\n")
	sb.WriteString("    exec tmux switch-client -t \"$SESSION\"\n")
	sb.WriteString("  fi\n")
	sb.WriteString("  exec tmux attach-session -t \"$SESSION\"\n")
	sb.WriteString("fi\n\n")

	sb.WriteString("AGENT_PANE=\"$(tmux new-session -d -P -F '#{pane_id}' -s \"$SESSION\" " +
		"-n \"studio\" -c \"$PROJECT\")\"\n")
	sb.WriteString("tmux select-pane -t \"$AGENT_PANE\" -T \"agent\"\n\n")

	if preset == PresetRewrite {
		sb.WriteString("REF_PANE=\"$(tmux split-window -h -d -P -F '#{pane_id}' -l 68% -t \"$AGENT_PANE\" " +
			"-c \"$PROJECT\" \"\\\"$NOVEL_BIN\\\" studio reference --compare auto -p \\\"$PROJECT\\\"\")\"\n")
		sb.WriteString("tmux select-pane -t \"$REF_PANE\" -T \"reference\"\n")
		sb.WriteString("MS_PANE=\"$(tmux split-window -h -d -P -F '#{pane_id}' -l 50% -t \"$REF_PANE\" " +
			"-c \"$PROJECT\" \"\\\"$NOVEL_BIN\\\" studio manuscript -p \\\"$PROJECT\\\"\")\"\n")
		sb.WriteString("tmux select-pane -t \"$MS_PANE\" -T \"manuscript\"\n")
	} else {
		sb.WriteString("MS_PANE=\"$(tmux split-window -h -d -P -F '#{pane_id}' -l 58% -t \"$AGENT_PANE\" " +
			"-c \"$PROJECT\" \"\\\"$NOVEL_BIN\\\" studio manuscript -p \\\"$PROJECT\\\"\")\"\n")
		sb.WriteString("tmux select-pane -t \"$MS_PANE\" -T \"manuscript\"\n")

		if preset == PresetWritersRoom || preset == PresetFull {
			sb.WriteString("BIBLE_PANE=\"$(tmux split-window -v -d -P -F '#{pane_id}' -l 42% -t \"$MS_PANE\" " +
				"-c \"$PROJECT\" \"\\\"$NOVEL_BIN\\\" studio bible -p \\\"$PROJECT\\\"\")\"\n")
			sb.WriteString("tmux select-pane -t \"$BIBLE_PANE\" -T \"story-bible\"\n")
		}
		if preset == PresetFull {
			sb.WriteString("STATS_PANE=\"$(tmux split-window -v -d -P -F '#{pane_id}' -l 35% -t \"$AGENT_PANE\" " +
				"-c \"$PROJECT\" \"\\\"$NOVEL_BIN\\\" studio stats -p \\\"$PROJECT\\\"\")\"\n")
			sb.WriteString("tmux select-pane -t \"$STATS_PANE\" -T \"stats\"\n")
		}
	}

	sb.WriteString("\nif [ -n \"$AGENT_CMD\" ] && [ \"$AGENT_CMD\" != \"shell\" ]; then\n")
	sb.WriteString("  tmux send-keys -t \"$AGENT_PANE\" \"$AGENT_CMD\" C-m\n")
	sb.WriteString("fi\n\n")
	sb.WriteString("tmux select-pane -t \"$AGENT_PANE\"\n")
	sb.WriteString("if [ -n \"${TMUX:-}\" ]; then\n")
	sb.WriteString("  exec tmux switch-client -t \"$SESSION\"\n")
	sb.WriteString("fi\n")
	sb.WriteString("exec tmux attach-session -t \"$SESSION\"\n")
	return sb.String()
}

func renderZellijLayout(preset, root, novelBin string, ag parsedAgent) string {
	var sb strings.Builder
	sb.WriteString("// Turnkey Zellij KDL layout for novel studio\n")
	fmt.Fprintf(&sb, "// New session:      zellij --new-session-with-layout <file> -s novel-studio\n")
	fmt.Fprintf(&sb, "// New tab in-app:   zellij action new-tab --layout <file>  (project: %s)\n\n", root)
	sb.WriteString("layout {\n")
	fmt.Fprintf(&sb, "    cwd %q\n", root)
	sb.WriteString("    default_tab_template {\n")
	sb.WriteString("        pane size=1 borderless=true {\n            plugin location=\"tab-bar\"\n        }\n")
	sb.WriteString("        children\n")
	sb.WriteString("        pane size=2 borderless=true {\n            plugin location=\"status-bar\"\n        }\n")
	sb.WriteString("    }\n")
	sb.WriteString("    tab name=\"Novel Studio\" focus=true {\n")
	sb.WriteString("        pane split_direction=\"vertical\" {\n")

	if preset == PresetRewrite {
		writeZellijAgentPane(&sb, "            ", "32%", ag)
		fmt.Fprintf(&sb, "            pane name=\"Reference\" size=\"34%%\" command=%q {\n"+
			"                args \"studio\" \"reference\" \"--compare\" \"auto\" \"-p\" %q\n            }\n",
			novelBin, root)
		fmt.Fprintf(&sb, "            pane name=\"Manuscript\" size=\"34%%\" command=%q {\n"+
			"                args \"studio\" \"manuscript\" \"-p\" %q\n            }\n", novelBin, root)
	} else {
		writeZellijStandardPanes(&sb, preset, root, novelBin, ag)
	}

	sb.WriteString("        }\n")
	sb.WriteString("    }\n")
	sb.WriteString("}\n")
	return sb.String()
}

func writeZellijStandardPanes(sb *strings.Builder, preset, root, novelBin string, ag parsedAgent) {
	if preset == PresetFull {
		sb.WriteString("            pane split_direction=\"horizontal\" size=\"42%\" {\n")
		writeZellijAgentPane(sb, "                ", "65%", ag)
		fmt.Fprintf(sb, "                pane name=\"Stats\" size=\"35%%\" command=%q {\n"+
			"                    args \"studio\" \"stats\" \"-p\" %q\n                }\n", novelBin, root)
		sb.WriteString("            }\n")
	} else {
		writeZellijAgentPane(sb, "            ", "42%", ag)
	}

	if preset == PresetCompanion {
		fmt.Fprintf(sb, "            pane name=\"Manuscript\" size=\"58%%\" command=%q {\n"+
			"                args \"studio\" \"manuscript\" \"-p\" %q\n            }\n", novelBin, root)
		return
	}
	sb.WriteString("            pane split_direction=\"horizontal\" size=\"58%\" {\n")
	fmt.Fprintf(sb, "                pane name=\"Manuscript\" size=\"60%%\" command=%q {\n"+
		"                    args \"studio\" \"manuscript\" \"-p\" %q\n                }\n", novelBin, root)
	fmt.Fprintf(sb, "                pane name=\"Story Bible\" size=\"40%%\" command=%q {\n"+
		"                    args \"studio\" \"bible\" \"-p\" %q\n                }\n", novelBin, root)
	sb.WriteString("            }\n")
}

func writeZellijAgentPane(sb *strings.Builder, indent, size string, ag parsedAgent) {
	if ag.bin == agentShell {
		fmt.Fprintf(sb, "%spane name=\"Agent\" focus=true size=%q\n", indent, size)
		return
	}
	if len(ag.args) == 0 {
		fmt.Fprintf(sb, "%spane name=\"Agent\" focus=true size=%q command=%q\n", indent, size, ag.bin)
		return
	}
	fmt.Fprintf(sb, "%spane name=\"Agent\" focus=true size=%q command=%q {\n", indent, size, ag.bin)
	fmt.Fprintf(sb, "%s    args", indent)
	for _, a := range ag.args {
		fmt.Fprintf(sb, " %q", a)
	}
	sb.WriteString("\n" + indent + "}\n")
}

func renderHerdrLayout(preset, root, novelBin string, ag parsedAgent) string {
	var sb strings.Builder
	sb.WriteString("#!/usr/bin/env bash\n")
	sb.WriteString("# Turnkey Herdr workspace layout for novel studio\n")
	sb.WriteString("# Usage: bash <script> [--new-tab|--new-workspace]\n")
	sb.WriteString("set -euo pipefail\n\n")
	fmt.Fprintf(&sb, "PROJECT=%q\nNOVEL_BIN=\"${NOVEL_BIN:-%s}\"\nAGENT_CMD=\"${NOVEL_AGENT:-%s}\"\n\n",
		root, novelBin, ag.raw)

	writeHerdrHelpers(&sb)
	writeHerdrPaneTopology(&sb, preset)
	writeHerdrAgentSetup(&sb)
	return sb.String()
}

func writeHerdrHelpers(sb *strings.Builder) {
	sb.WriteString("MODE=\"current\"\n")
	sb.WriteString("case \"${1:-}\" in\n")
	sb.WriteString("  --new-tab)       MODE=\"tab\" ;;\n")
	sb.WriteString("  --new-workspace) MODE=\"workspace\" ;;\n")
	sb.WriteString("esac\n\n")

	sb.WriteString("extract_pane_id() {\n")
	sb.WriteString("  local json=\"$1\"\n")
	sb.WriteString("  if command -v jq >/dev/null 2>&1; then\n")
	sb.WriteString("    printf '%s' \"$json\" | jq -r '.result.pane.pane_id // .result.root_pane.pane_id // empty'\n")
	sb.WriteString("    return\n")
	sb.WriteString("  fi\n")
	sb.WriteString("  printf '%s' \"$json\" | grep -oE '\"pane_id\"[[:space:]]*:[[:space:]]*\"[^\"]+\"' | " +
		"head -n1 | sed -E 's/.*\"([^\"]+)\"$/\\1/'\n")
	sb.WriteString("}\n\n")

	sb.WriteString("AGENT_PANE=\"\"\n")
	sb.WriteString("if [ \"${HERDR_ENV:-}\" != \"1\" ] || [ \"$MODE\" = \"workspace\" ]; then\n")
	sb.WriteString("  WS_JSON=\"$(herdr workspace create --cwd \"$PROJECT\" --label \"Novel Studio\" --focus)\"\n")
	sb.WriteString("  AGENT_PANE=\"$(extract_pane_id \"$WS_JSON\")\"\n")
	sb.WriteString("elif [ \"$MODE\" = \"tab\" ]; then\n")
	sb.WriteString("  TAB_JSON=\"$(herdr tab create --workspace \"$HERDR_WORKSPACE_ID\" " +
		"--cwd \"$PROJECT\" --label \"Novel Studio\" --focus)\"\n")
	sb.WriteString("  AGENT_PANE=\"$(extract_pane_id \"$TAB_JSON\")\"\n")
	sb.WriteString("else\n")
	sb.WriteString("  AGENT_PANE=\"${HERDR_PANE_ID:-}\"\n")
	sb.WriteString("  if [ -z \"$AGENT_PANE\" ]; then\n")
	sb.WriteString("    CUR_JSON=\"$(herdr pane current --current)\"\n")
	sb.WriteString("    AGENT_PANE=\"$(extract_pane_id \"$CUR_JSON\")\"\n")
	sb.WriteString("  fi\n")
	sb.WriteString("fi\n")
	sb.WriteString("AGENT_NAME=\"${NOVEL_AGENT_NAME:-novel-${AGENT_PANE//:/-}}\"\n\n")
}

func writeHerdrPaneTopology(sb *strings.Builder, preset string) {
	if preset == PresetRewrite {
		sb.WriteString("REF_JSON=\"$(herdr pane split --pane \"$AGENT_PANE\" --direction right --ratio 0.68 " +
			"--cwd \"$PROJECT\" --no-focus)\"\n")
		sb.WriteString("REF_PANE=\"$(extract_pane_id \"$REF_JSON\")\"\n")
		sb.WriteString("herdr pane rename \"$REF_PANE\" \"reference\" >/dev/null\n")
		sb.WriteString("herdr pane run \"$REF_PANE\" " +
			"\"\\\"$NOVEL_BIN\\\" studio reference --compare auto -p \\\"$PROJECT\\\"\" >/dev/null\n\n")

		sb.WriteString("MS_JSON=\"$(herdr pane split --pane \"$REF_PANE\" --direction right --ratio 0.50 " +
			"--cwd \"$PROJECT\" --no-focus)\"\n")
		sb.WriteString("MS_PANE=\"$(extract_pane_id \"$MS_JSON\")\"\n")
		sb.WriteString("herdr pane rename \"$MS_PANE\" \"manuscript\" >/dev/null\n")
		sb.WriteString("herdr pane run \"$MS_PANE\" " +
			"\"\\\"$NOVEL_BIN\\\" studio manuscript -p \\\"$PROJECT\\\"\" >/dev/null\n\n")
		return
	}

	sb.WriteString("MS_JSON=\"$(herdr pane split --pane \"$AGENT_PANE\" --direction right --ratio 0.58 " +
		"--cwd \"$PROJECT\" --no-focus)\"\n")
	sb.WriteString("MS_PANE=\"$(extract_pane_id \"$MS_JSON\")\"\n")
	sb.WriteString("herdr pane rename \"$MS_PANE\" \"manuscript\" >/dev/null\n")
	sb.WriteString("herdr pane run \"$MS_PANE\" " +
		"\"\\\"$NOVEL_BIN\\\" studio manuscript -p \\\"$PROJECT\\\"\" >/dev/null\n")

	if preset == PresetWritersRoom || preset == PresetFull {
		sb.WriteString("\nBIBLE_JSON=\"$(herdr pane split --pane \"$MS_PANE\" --direction down --ratio 0.42 " +
			"--cwd \"$PROJECT\" --no-focus)\"\n")
		sb.WriteString("BIBLE_PANE=\"$(extract_pane_id \"$BIBLE_JSON\")\"\n")
		sb.WriteString("herdr pane rename \"$BIBLE_PANE\" \"story-bible\" >/dev/null\n")
		sb.WriteString("herdr pane run \"$BIBLE_PANE\" " +
			"\"\\\"$NOVEL_BIN\\\" studio bible -p \\\"$PROJECT\\\"\" >/dev/null\n")
	}

	if preset == PresetFull {
		sb.WriteString("\nSTATS_JSON=\"$(herdr pane split --pane \"$AGENT_PANE\" --direction down --ratio 0.35 " +
			"--cwd \"$PROJECT\" --no-focus)\"\n")
		sb.WriteString("STATS_PANE=\"$(extract_pane_id \"$STATS_JSON\")\"\n")
		sb.WriteString("herdr pane rename \"$STATS_PANE\" \"stats\" >/dev/null\n")
		sb.WriteString("herdr pane run \"$STATS_PANE\" " +
			"\"\\\"$NOVEL_BIN\\\" studio stats -p \\\"$PROJECT\\\"\" >/dev/null\n")
	}
	sb.WriteByte('\n')
}

func writeHerdrAgentSetup(sb *strings.Builder) {
	sb.WriteString("if [ -n \"$AGENT_CMD\" ] && [ \"$AGENT_CMD\" != \"shell\" ]; then\n")
	sb.WriteString("  if ! herdr agent get \"$AGENT_PANE\" >/dev/null 2>&1; then\n")
	sb.WriteString("    herdr pane rename \"$AGENT_PANE\" \"$AGENT_NAME\" >/dev/null 2>&1 || true\n")
	sb.WriteString("    if [ \"${HERDR_PANE_ID:-}\" = \"$AGENT_PANE\" ]; then\n")
	sb.WriteString("      if [ \"${HERDR_ENV:-}\" = \"1\" ]; then\n")
	sb.WriteString("        cd \"$PROJECT\"\n")
	sb.WriteString("        # shellcheck disable=SC2086\n")
	sb.WriteString("        exec $AGENT_CMD\n")
	sb.WriteString("      fi\n")
	sb.WriteString("    else\n")
	sb.WriteString("      herdr pane run \"$AGENT_PANE\" \"$AGENT_CMD\" >/dev/null\n")
	sb.WriteString("    fi\n")
	sb.WriteString("  fi\n")
	sb.WriteString("fi\n\n")
	sb.WriteString("if [ \"${HERDR_ENV:-}\" != \"1\" ] && [ \"${HERDR_NO_ATTACH:-}\" != \"1\" ]; then\n")
	sb.WriteString("  exec herdr\n")
	sb.WriteString("fi\n")
}
