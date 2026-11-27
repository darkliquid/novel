package lint

import (
	"bytes"
	"context"
	"embed"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

//go:embed all:assets/vale
var embeddedValeFS embed.FS

const (
	valeTimeout  = 30 * time.Second
	valeDirPerm  = 0o750
	valeFilePerm = 0o600
)

// ValeFinding represents one alert emitted by Vale.
type ValeFinding struct {
	Check    string `json:"check"`
	Severity string `json:"severity"`
	Line     int    `json:"line"`
	Span     []int  `json:"span"`
	Match    string `json:"match"`
	Message  string `json:"message"`
}

// ValeReport wraps Vale execution status and findings.
type ValeReport struct {
	Available bool          `json:"available"`
	Command   string        `json:"command,omitempty"`
	Error     string        `json:"error,omitempty"`
	Findings  []ValeFinding `json:"findings,omitempty"`
}

// CombinedReport merges deterministic native stylometric lints and Vale alerts.
type CombinedReport struct {
	Source       string       `json:"source"`
	DialogueMode string       `json:"dialogueMode"`
	Native       NativeReport `json:"native"`
	Vale         ValeReport   `json:"vale"`
}

// RunVale materializes the embedded NovelCraft + AITells Vale config (unless
// customConfig is given) and runs `vale --output=JSON` on plain prose.
func RunVale(ctx context.Context, projectRoot, plainText, customConfig string, includeDialogue bool) ValeReport {
	valeBin, err := exec.LookPath("vale")
	if err != nil {
		return ValeReport{
			Available: false,
			Error:     "vale executable not found in PATH",
		}
	}

	cfgPath, err := resolveValeConfig(projectRoot, customConfig)
	if err != nil {
		return ValeReport{Available: true, Command: valeBin, Error: err.Error()}
	}

	inputText := plainText
	if !includeDialogue {
		inputText = MaskDialogueKeepOffsets(plainText)
	}
	return execVale(ctx, valeBin, cfgPath, inputText)
}

func resolveValeConfig(projectRoot, customConfig string) (string, error) {
	if customConfig != "" {
		return customConfig, nil
	}
	baseDir := projectRoot
	if baseDir == "" {
		baseDir = os.TempDir()
	}
	cacheDir := filepath.Join(baseDir, ".novel", "vale")
	if err := materializeValeAssets(cacheDir); err != nil {
		return "", fmt.Errorf("materialize vale assets: %w", err)
	}
	return filepath.Join(cacheDir, ".vale.ini"), nil
}

func execVale(ctx context.Context, valeBin, cfgPath, inputText string) ValeReport {
	tmpFile, err := os.CreateTemp("", "novel-vale-*.md")
	if err != nil {
		return ValeReport{Available: true, Command: valeBin, Error: err.Error()}
	}
	tmpName := tmpFile.Name()
	defer func() { _ = os.Remove(tmpName) }()

	if _, wErr := tmpFile.WriteString(inputText); wErr != nil {
		_ = tmpFile.Close()
		return ValeReport{Available: true, Command: valeBin, Error: wErr.Error()}
	}
	_ = tmpFile.Close()

	runCtx, cancel := context.WithTimeout(ctx, valeTimeout)
	defer cancel()

	cmd := exec.CommandContext(runCtx, valeBin, "--config", cfgPath, "--output=JSON", tmpName)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	runErr := cmd.Run()
	trimmed := strings.TrimSpace(stdout.String())
	if trimmed == "" {
		if runErr != nil {
			errMsg := strings.TrimSpace(stderr.String())
			if errMsg == "" {
				errMsg = runErr.Error()
			}
			return ValeReport{Available: true, Command: valeBin, Error: errMsg}
		}
		return ValeReport{Available: true, Command: valeBin}
	}

	return parseValeJSON(valeBin, trimmed)
}

func parseValeJSON(valeBin, rawJSON string) ValeReport {
	type rawValeItem struct {
		Check    string `json:"Check"`
		Severity string `json:"Severity"`
		Line     int    `json:"Line"`
		Span     []int  `json:"Span"`
		Match    string `json:"Match"`
		Message  string `json:"Message"`
	}
	var parsed map[string][]rawValeItem
	if jErr := json.Unmarshal([]byte(rawJSON), &parsed); jErr != nil {
		return ValeReport{Available: true, Command: valeBin, Error: jErr.Error()}
	}

	var findings []ValeFinding
	for _, list := range parsed {
		for _, item := range list {
			findings = append(findings, ValeFinding(item))
		}
	}
	slices.SortFunc(findings, func(a, b ValeFinding) int {
		if a.Line != b.Line {
			return a.Line - b.Line
		}
		sa, sb := 0, 0
		if len(a.Span) > 0 {
			sa = a.Span[0]
		}
		if len(b.Span) > 0 {
			sb = b.Span[0]
		}
		return sa - sb
	})
	return ValeReport{
		Available: true,
		Command:   valeBin,
		Findings:  findings,
	}
}

func materializeValeAssets(dstRoot string) error {
	return fs.WalkDir(embeddedValeFS, "assets/vale", func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		rel := strings.TrimPrefix(path, "assets/vale")
		rel = strings.TrimPrefix(rel, "/")
		target := filepath.Join(dstRoot, rel)
		if d.IsDir() {
			return os.MkdirAll(target, valeDirPerm)
		}
		data, err := embeddedValeFS.ReadFile(path)
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(target), valeDirPerm); err != nil {
			return err
		}
		return os.WriteFile(target, data, valeFilePerm)
	})
}
