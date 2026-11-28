package e2e

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const (
	paneLeftWidth    = 74
	paneRightWidth   = 75
	paneHeight       = 31
	tmuxSessionW     = 150
	tmuxSessionH     = 31
	leftBoxInnerW    = 76
	rightBoxInnerW   = 77
	bannerInnerW     = 154
	intermissionW    = 72
	dirPerm          = 0o750
	filePerm         = 0o600
	execFilePerm     = 0o755
	asciicastVersion = 2
	pollIntervalNorm = 150 * time.Millisecond
	pollIntervalFast = 40 * time.Millisecond
	cmdTimeout       = 30 * time.Second
	frameHoldShort   = 0.5
	frameHoldMedium  = 1.2
	frameHoldLong    = 2.4
	frameHoldFast    = 0.2
	minSplitParts    = 2
	trimSeqOffset    = 2
	ansiPrefixLen    = 2
	intermissionTop  = 7
)

type paneActor string

const (
	actorAlice paneActor = "alice"
	actorBob   paneActor = "bob"
)

type demoRunner struct {
	workRoot    string
	hubDir      string
	aliceDir    string
	bobDir      string
	draftsDir   string
	chID        string
	sceneID     string
	novelBin    string
	binDir      string
	sentinelDir string
	recordDir   string
	fast        bool

	tmuxSock    string
	tmuxTmpDir  string
	leftPane    string
	rightPane   string
	stepSeq     map[paneActor]int
	actTitle    string
	actSubtitle string
	frames      []recordedFrame
}

func newDemoRunner(ctx context.Context, opts Options, workRoot string) (*demoRunner, error) {
	binDir := filepath.Join(workRoot, "bin")
	if err := os.MkdirAll(binDir, dirPerm); err != nil {
		return nil, err
	}
	novelLink := filepath.Join(binDir, "novel")
	absBin, err := filepath.Abs(opts.NovelBin)
	if err != nil {
		return nil, err
	}
	if err := ensureBinSymlink(absBin, binDir, novelLink); err != nil {
		return nil, err
	}

	dr := &demoRunner{
		workRoot:    workRoot,
		hubDir:      filepath.Join(workRoot, "dropbox-hub"),
		aliceDir:    filepath.Join(workRoot, "alice-work"),
		bobDir:      filepath.Join(workRoot, "bob-work"),
		draftsDir:   filepath.Join(workRoot, "drafts"),
		novelBin:    novelLink,
		binDir:      binDir,
		sentinelDir: filepath.Join(workRoot, "sentinel"),
		recordDir:   opts.RecordDir,
		fast:        opts.FastRecord,
		stepSeq:     map[paneActor]int{actorAlice: 0, actorBob: 0},
		actTitle:    "Multi-Author Collaboration",
		actSubtitle: "Shared Hub + Separate Local Working Copies",
	}
	for _, d := range []string{dr.draftsDir, dr.sentinelDir, dr.xdgDir(actorAlice), dr.xdgDir(actorBob)} {
		if mErr := os.MkdirAll(d, dirPerm); mErr != nil {
			return nil, mErr
		}
	}
	if dr.recordDir != "" {
		if mErr := os.MkdirAll(dr.recordDir, dirPerm); mErr != nil {
			return nil, mErr
		}
		if err := dr.startTmux(ctx); err != nil {
			return nil, err
		}
	}
	return dr, nil
}

func ensureBinSymlink(absBin, binDir, novelLink string) error {
	if _, statErr := os.Lstat(novelLink); statErr == nil {
		return nil
	}
	if lErr := os.Symlink(absBin, novelLink); lErr == nil {
		return nil
	}
	raw, rErr := os.ReadFile(absBin)
	if rErr != nil {
		return rErr
	}
	root, err := os.OpenRoot(binDir)
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	f, err := root.OpenFile("novel", os.O_CREATE|os.O_WRONLY|os.O_TRUNC, execFilePerm)
	if err != nil {
		return err
	}
	_, wErr := f.Write(raw)
	cErr := f.Close()
	if wErr != nil {
		return wErr
	}
	return cErr
}

func (d *demoRunner) xdgDir(actor paneActor) string {
	return filepath.Join(d.workRoot, "xdg-"+string(actor))
}

func (d *demoRunner) startTmux(ctx context.Context) error {
	if _, err := exec.LookPath("tmux"); err != nil {
		return fmt.Errorf("demo recording requires tmux in PATH: %w", err)
	}
	d.tmuxTmpDir = filepath.Join(d.workRoot, "tmux-tmp")
	if err := os.MkdirAll(d.tmuxTmpDir, 0o700); err != nil {
		return err
	}
	d.tmuxSock = filepath.Join(d.tmuxTmpDir, "demo.sock")

	if out, err := d.runTmux(
		ctx,
		"new-session", "-d", "-s", "novel-demo",
		"-x", strconv.Itoa(tmuxSessionW),
		"-y", strconv.Itoa(tmuxSessionH),
		"bash", "--norc", "--noprofile",
	); err != nil {
		return fmt.Errorf("tmux new-session: %w (%s)", err, out)
	}
	if out, err := d.runTmux(
		ctx,
		"split-window", "-h", "-t", "novel-demo:0",
		"-l", strconv.Itoa(paneRightWidth),
		"bash", "--norc", "--noprofile",
	); err != nil {
		return fmt.Errorf("tmux split-window: %w (%s)", err, out)
	}
	_, _ = d.runTmux(ctx, "resize-pane", "-t", "novel-demo:0.0", "-x", strconv.Itoa(paneLeftWidth))
	_, _ = d.runTmux(ctx, "resize-pane", "-t", "novel-demo:0.1", "-x", strconv.Itoa(paneRightWidth))
	d.leftPane = "novel-demo:0.0"
	d.rightPane = "novel-demo:0.1"

	if err := d.initShellPane(ctx, actorAlice, d.leftPane, "1;35"); err != nil {
		return err
	}
	if err := d.initShellPane(ctx, actorBob, d.rightPane, "1;36"); err != nil {
		return err
	}
	d.captureFrame(ctx, d.hold(frameHoldShort))
	return nil
}

func (d *demoRunner) initShellPane(ctx context.Context, actor paneActor, pane, colorCode string) error {
	baseEnv := fmt.Sprintf(
		`export PATH=%q:"$PATH" NOVEL_SENTINEL=%q NOVEL_PANE=%q XDG_CONFIG_HOME=%q TERM=xterm-256color`,
		d.binDir, d.sentinelDir, string(actor), d.xdgDir(actor),
	)
	promptCmd := `export PS1='\[\e[` + colorCode + `m\]` + string(actor) + `\[\e[0m\] $ '; ` +
		`PROMPT_COMMAND='rc=$?; s=$(cat "$NOVEL_SENTINEL/seq_$NOVEL_PANE" 2>/dev/null || echo 0); ` +
		`if [ "$s" != "0" ] && [ ! -f "$NOVEL_SENTINEL/done_${NOVEL_PANE}_${s}" ]; then ` +
		`printf "%s" "$rc" > "$NOVEL_SENTINEL/tmp_${NOVEL_PANE}_${s}" && ` +
		`mv "$NOVEL_SENTINEL/tmp_${NOVEL_PANE}_${s}" "$NOVEL_SENTINEL/done_${NOVEL_PANE}_${s}"; fi'`

	if err := d.runPaneRaw(ctx, actor, pane, baseEnv+" && "+promptCmd+" && clear"); err != nil {
		return fmt.Errorf("init %s shell: %w", actor, err)
	}
	return nil
}

func (d *demoRunner) runTmux(ctx context.Context, args ...string) (string, error) {
	full := append([]string{"-S", d.tmuxSock, "-f", "/dev/null"}, args...)
	cmd := exec.CommandContext(ctx, "tmux", full...)
	cmd.Env = append(os.Environ(), "TMUX_TMPDIR="+d.tmuxTmpDir)
	out, err := cmd.CombinedOutput()
	return strings.TrimSpace(string(out)), err
}

func (d *demoRunner) setBanner(ctx context.Context, actTitle, subtitle string) {
	d.actTitle = actTitle
	d.actSubtitle = subtitle
	if d.recordDir != "" {
		d.captureFrame(ctx, d.hold(frameHoldMedium))
	}
}

func (d *demoRunner) cdPane(ctx context.Context, actor paneActor, dir string) error {
	if d.recordDir == "" {
		return nil
	}
	pane := d.paneFor(actor)
	return d.runPaneRaw(ctx, actor, pane, fmt.Sprintf("cd %q", dir))
}

func (d *demoRunner) runPanePair(
	ctx context.Context,
	aliceWork string, aliceArgs []string,
	bobWork string, bobArgs []string,
) error {
	if _, err := d.execDirect(ctx, actorAlice, aliceWork, aliceArgs...); err != nil {
		return err
	}
	if _, err := d.execDirect(ctx, actorBob, bobWork, bobArgs...); err != nil {
		return err
	}
	if d.recordDir != "" {
		cmdA := "novel " + shellJoin(aliceArgs)
		cmdB := "novel " + shellJoin(bobArgs)
		return d.runBothPanes(ctx, cmdA, cmdB)
	}
	return nil
}

func (d *demoRunner) execDirect(ctx context.Context, actor paneActor, workDir string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, d.novelBin, args...) //nolint:gosec // runs compiled novel binary in e2e harness
	cmd.Dir = workDir
	cmd.Env = append(os.Environ(), "XDG_CONFIG_HOME="+d.xdgDir(actor))
	out, err := cmd.CombinedOutput()
	if err != nil {
		return string(out), fmt.Errorf("novel %s (dir=%s): %w\n%s",
			strings.Join(args, " "), workDir, err, string(out))
	}
	return string(out), nil
}

// runVisualOnly executes a command visually inside the pane without duplicating mutating writes.
func (d *demoRunner) runVisualOnly(
	ctx context.Context,
	actor paneActor,
	workDir string,
	args ...string,
) error {
	if d.recordDir == "" {
		_, err := d.execDirect(ctx, actor, workDir, args...)
		return err
	}
	cmdStr := "novel " + shellJoin(args)
	return d.runPaneCmd(ctx, actor, cmdStr)
}

// runVisualPair runs two mutating CLI commands in the real tmux panes so they don't execute twice.
func (d *demoRunner) runVisualPair(
	ctx context.Context,
	aliceWork string, aliceArgs []string,
	bobWork string, bobArgs []string,
) error {
	if d.recordDir == "" {
		if _, err := d.execDirect(ctx, actorAlice, aliceWork, aliceArgs...); err != nil {
			return err
		}
		_, err := d.execDirect(ctx, actorBob, bobWork, bobArgs...)
		return err
	}
	return d.runBothPanes(ctx, "novel "+shellJoin(aliceArgs), "novel "+shellJoin(bobArgs))
}

// runVisualRead executes a read-only CLI command in tmux while verifying exit status directly.
func (d *demoRunner) runVisualRead(
	ctx context.Context,
	actor paneActor,
	workDir string,
	args ...string,
) error {
	if d.recordDir != "" {
		if err := d.runPaneCmd(ctx, actor, "novel "+shellJoin(args)); err != nil {
			return err
		}
	}
	_, err := d.execDirect(ctx, actor, workDir, args...)
	return err
}

func (d *demoRunner) runVisualReadJSON(
	ctx context.Context,
	actor paneActor,
	workDir string,
	displayArgs ...string,
) (string, error) {
	if d.recordDir != "" {
		if err := d.runPaneCmd(ctx, actor, "novel "+shellJoin(displayArgs)); err != nil {
			return "", err
		}
	}
	jsonArgs := append([]string{"--json"}, displayArgs...)
	return d.execDirect(ctx, actor, workDir, jsonArgs...)
}

func (d *demoRunner) runPaneCmd(ctx context.Context, actor paneActor, cmdStr string) error {
	pane := d.paneFor(actor)
	if err := d.runPaneRaw(ctx, actor, pane, cmdStr); err != nil {
		return err
	}
	d.captureFrame(ctx, d.hold(frameHoldMedium))
	return nil
}

func (d *demoRunner) runBothPanes(ctx context.Context, cmdAlice, cmdBob string) error {
	doneA, err := d.prepareStep(actorAlice)
	if err != nil {
		return err
	}
	doneB, err := d.prepareStep(actorBob)
	if err != nil {
		return err
	}

	if _, err := d.runTmux(ctx, "send-keys", "-t", d.leftPane, "-l", cmdAlice); err != nil {
		return err
	}
	if _, err := d.runTmux(ctx, "send-keys", "-t", d.rightPane, "-l", cmdBob); err != nil {
		return err
	}
	d.captureFrame(ctx, d.hold(frameHoldShort))

	if _, err := d.runTmux(ctx, "send-keys", "-t", d.leftPane, "Enter"); err != nil {
		return err
	}
	if _, err := d.runTmux(ctx, "send-keys", "-t", d.rightPane, "Enter"); err != nil {
		return err
	}
	if err := d.waitForSentinels(ctx, map[paneActor]string{
		actorAlice: doneA,
		actorBob:   doneB,
	}); err != nil {
		return err
	}
	d.captureFrame(ctx, d.hold(frameHoldMedium))
	return nil
}

func (d *demoRunner) runPaneRaw(ctx context.Context, actor paneActor, pane, cmdStr string) error {
	donePath, err := d.prepareStep(actor)
	if err != nil {
		return err
	}
	if _, err := d.runTmux(ctx, "send-keys", "-t", pane, "-l", cmdStr); err != nil {
		return err
	}
	if !d.fast && !strings.HasPrefix(cmdStr, "export ") && !strings.HasPrefix(cmdStr, "cd ") {
		d.captureFrame(ctx, d.hold(frameHoldShort))
	}
	if _, err := d.runTmux(ctx, "send-keys", "-t", pane, "Enter"); err != nil {
		return err
	}
	targets := make(map[paneActor]string, 1)
	targets[actor] = donePath
	return d.waitForSentinels(ctx, targets)
}

func (d *demoRunner) prepareStep(actor paneActor) (string, error) {
	d.stepSeq[actor]++
	seq := d.stepSeq[actor]
	seqFile := filepath.Join(d.sentinelDir, "seq_"+string(actor))
	doneFile := filepath.Join(d.sentinelDir, fmt.Sprintf("done_%s_%d", actor, seq))
	_ = os.Remove(doneFile)
	if err := os.WriteFile(seqFile, []byte(strconv.Itoa(seq)), filePerm); err != nil {
		return "", err
	}
	return doneFile, nil
}

func (d *demoRunner) waitForSentinels(ctx context.Context, targets map[paneActor]string) error {
	deadline := time.Now().Add(cmdTimeout)
	poll := pollIntervalNorm
	if d.fast {
		poll = pollIntervalFast
	}
	doneSet := make(map[paneActor]bool, len(targets))
	for len(doneSet) < len(targets) {
		if time.Now().After(deadline) {
			return fmt.Errorf("timeout waiting for tmux pane command completion: %v", targets)
		}
		for actor, path := range targets {
			if doneSet[actor] {
				continue
			}
			raw, err := os.ReadFile(path)
			if err != nil {
				continue
			}
			rcStr := strings.TrimSpace(string(raw))
			if rcStr != "0" && rcStr != "" {
				return fmt.Errorf("pane %s command failed with exit %s\n%s",
					actor, rcStr, d.capturePanePlain(ctx, d.paneFor(actor)))
			}
			doneSet[actor] = true
		}
		if len(doneSet) < len(targets) {
			d.captureFrame(ctx, poll.Seconds())
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(poll):
			}
		}
	}
	return nil
}

func (d *demoRunner) showIntermission(title string, details []string) {
	if d.recordDir == "" {
		return
	}
	leftLines := []string{"", "  \x1b[1;33m[OFF-TERMINAL EXTERNAL EDITOR INTERMISSION]\x1b[0m", "  " + title, ""}
	rightLines := []string{"", "  \x1b[1;33m[FILES MUTATED DIRECTLY ON DISK]\x1b[0m", ""}
	half := len(details) / minSplitParts
	for i, line := range details {
		if i < half {
			leftLines = append(leftLines, "  \x1b[36m•\x1b[0m "+line)
		} else {
			rightLines = append(rightLines, "  \x1b[36m•\x1b[0m "+line)
		}
	}
	lines := d.composeScreen(leftLines, rightLines)
	d.frames = append(d.frames, recordedFrame{lines: lines, duration: d.hold(frameHoldLong)})
}

func (d *demoRunner) hold(norm float64) float64 {
	if d.fast {
		return frameHoldFast
	}
	return norm
}

func (d *demoRunner) paneFor(actor paneActor) string {
	if actor == actorAlice {
		return d.leftPane
	}
	return d.rightPane
}

func (d *demoRunner) capturePanePlain(ctx context.Context, pane string) string {
	out, _ := d.runTmux(ctx, "capture-pane", "-p", "-t", pane)
	return out
}

func (d *demoRunner) capturePaneANSI(ctx context.Context, pane string) []string {
	cmd := exec.CommandContext( //nolint:gosec // controlled internal tmux pane target
		ctx, "tmux", "-S", d.tmuxSock, "-f", "/dev/null", "capture-pane", "-p", "-e", "-t", pane,
	)
	cmd.Env = append(os.Environ(), "TMUX_TMPDIR="+d.tmuxTmpDir)
	out, err := cmd.Output()
	if err != nil {
		return nil
	}
	rawLines := strings.Split(strings.TrimRight(string(out), "\n"), "\n")
	if len(rawLines) > paneHeight {
		rawLines = rawLines[len(rawLines)-paneHeight:]
	}
	return rawLines
}

func (d *demoRunner) captureFrame(ctx context.Context, duration float64) {
	left := d.capturePaneANSI(ctx, d.leftPane)
	right := d.capturePaneANSI(ctx, d.rightPane)
	lines := d.composeScreen(left, right)
	d.frames = append(d.frames, recordedFrame{lines: lines, duration: duration})
}

func (d *demoRunner) composeScreen(left, right []string) []string {
	lines := make([]string, 0, termRows)
	borderFG := "\x1b[38;5;60m"
	reset := "\x1b[0m"

	topBorder := borderFG + "┌" + strings.Repeat("─", bannerInnerW) + "┐" + reset
	head1Text := padClipANSI(
		fmt.Sprintf(" \x1b[1;34mnovel-mcp Multi-Author Demo\x1b[0m  │  \x1b[1;33m%s\x1b[0m", d.actTitle),
		bannerInnerW,
	)
	head1 := borderFG + "│" + reset + head1Text + borderFG + "│" + reset
	head2Text := padClipANSI(
		fmt.Sprintf(" \x1b[38;5;247mShared Hub: The Glass Meridian\x1b[0m  │  \x1b[36m%s\x1b[0m", d.actSubtitle),
		bannerInnerW,
	)
	head2 := borderFG + "│" + reset + head2Text + borderFG + "│" + reset
	sep1 := borderFG + "├" + strings.Repeat("─", leftBoxInnerW) +
		"┬" + strings.Repeat("─", rightBoxInnerW) + "┤" + reset

	aliceHdr := padClipANSI(
		" \x1b[1;35mALICE\x1b[0m \x1b[38;5;247m— Local Working Copy (alice-work)\x1b[0m",
		leftBoxInnerW,
	)
	bobHdr := padClipANSI(
		" \x1b[1;36mBOB\x1b[0m \x1b[38;5;247m— Local Working Copy (bob-work)\x1b[0m",
		rightBoxInnerW,
	)
	hdrRow := borderFG + "│" + reset + aliceHdr + borderFG + "│" + reset + bobHdr + borderFG + "│" + reset
	sep2 := borderFG + "├" + strings.Repeat("─", leftBoxInnerW) +
		"┼" + strings.Repeat("─", rightBoxInnerW) + "┤" + reset

	lines = append(lines, topBorder, head1, head2, sep1, hdrRow, sep2)
	for i := range paneHeight {
		var lStr, rStr string
		if i < len(left) {
			lStr = " " + left[i]
		}
		if i < len(right) {
			rStr = " " + right[i]
		}
		lCell := padClipANSI(lStr, leftBoxInnerW)
		rCell := padClipANSI(rStr, rightBoxInnerW)
		lines = append(lines, borderFG+"│"+reset+lCell+borderFG+"│"+reset+rCell+borderFG+"│"+reset)
	}
	bottomBorder := borderFG + "└" + strings.Repeat("─", leftBoxInnerW) +
		"┴" + strings.Repeat("─", rightBoxInnerW) + "┘" + reset
	lines = append(lines, bottomBorder)
	return lines
}

func padClipANSI(s string, width int) string {
	var out strings.Builder
	vis := 0
	for i := 0; i < len(s); {
		if s[i] == '\x1b' && i+1 < len(s) && s[i+1] == '[' {
			end := i + ansiPrefixLen
			for end < len(s) && (s[end] < '@' || s[end] > '~') {
				end++
			}
			if end < len(s) {
				out.WriteString(s[i : end+1])
				i = end + 1
				continue
			}
		}
		r, sz := decodeUTF8Rune(s[i:])
		if r == '\r' || r == '\n' {
			i += sz
			continue
		}
		if vis >= width {
			break
		}
		out.WriteRune(r)
		vis++
		i += sz
	}
	out.WriteString("\x1b[0m")
	if vis < width {
		out.WriteString(strings.Repeat(" ", width-vis))
	}
	return out.String()
}

func (d *demoRunner) finish(ctx context.Context) (Artifacts, bool, error) {
	if d.recordDir == "" {
		return Artifacts{}, false, nil
	}
	defer func() {
		_, _ = d.runTmux(ctx, "kill-server")
	}()
	d.captureFrame(ctx, d.hold(frameHoldLong))

	castPath, err := writeAsciicast(d.frames, d.recordDir)
	if err != nil {
		return Artifacts{}, false, err
	}
	tapePath, err := writeVHSTape(d.recordDir)
	if err != nil {
		return Artifacts{}, false, err
	}
	mp4Path, gifPath, err := encodeMP4AndGIF(ctx, d.frames, d.recordDir)
	if err != nil {
		return Artifacts{}, false, err
	}
	return Artifacts{
		CastPath: castPath,
		GIFPath:  gifPath,
		MP4Path:  mp4Path,
		TapePath: tapePath,
	}, true, nil
}

func writeAsciicast(frames []recordedFrame, outDir string) (string, error) {
	path := filepath.Join(outDir, "multi-author-demo.cast")
	var buf strings.Builder
	header, _ := json.Marshal(map[string]any{
		"version": asciicastVersion,
		"width":   termCols,
		"height":  termRows,
		"title":   "novel-mcp Multi-Author Sync & Attribution Demo",
		"env":     map[string]string{"SHELL": "/bin/bash", "TERM": "xterm-256color"},
	})
	buf.Write(header)
	buf.WriteByte('\n')

	t := 0.0
	for _, fr := range frames {
		payload := "\x1b[H\x1b[2J" + strings.Join(fr.lines, "\r\n")
		ev, _ := json.Marshal([]any{t, "o", payload})
		buf.Write(ev)
		buf.WriteByte('\n')
		t += fr.duration
	}
	if err := os.WriteFile(path, []byte(buf.String()), filePerm); err != nil {
		return "", err
	}
	return path, nil
}

func writeVHSTape(outDir string) (string, error) {
	path := filepath.Join(outDir, "multi-author-demo.tape")
	tape := `# VHS reference tape matching pkg/e2e RunMultiAuthorScenario
Output multi-author-demo.gif
Output multi-author-demo.mp4
Set Shell "bash"
Set FontSize 14
Set Width 1440
Set Height 760
Set Padding 16
Set TypingSpeed 25ms

Type "novel demo --out-dir docs/demo"
Enter
Wait+Screen /RESTORED CLEANLY/
Sleep 3s
`
	if err := os.WriteFile(path, []byte(tape), filePerm); err != nil {
		return "", err
	}
	return path, nil
}

func shellJoin(args []string) string {
	parts := make([]string, 0, len(args))
	for _, a := range args {
		if a == "" || strings.ContainsAny(a, " \t\n\"'\\$`()[]{}*?;&|<>!") {
			parts = append(parts, strconv.Quote(a))
			continue
		}
		parts = append(parts, a)
	}
	return strings.Join(parts, " ")
}
