package studiocore

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

// Frontend selects which studio frontend binary `novel studio` launches.
type Frontend string

const (
	FrontendTUI Frontend = "tui"
	FrontendGUI Frontend = "gui"
)

const (
	// BinaryNameTUI is the dedicated Bubble Tea v2 studio binary name.
	BinaryNameTUI = "novel-tui"
	// BinaryNameGUI is the dedicated native GUI studio binary name.
	BinaryNameGUI = "novel-gui"
)

// ParseFrontend normalizes and validates a configured studio frontend name.
// Empty defaults to FrontendTUI.
func ParseFrontend(s string) (Frontend, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "", string(FrontendTUI):
		return FrontendTUI, nil
	case string(FrontendGUI):
		return FrontendGUI, nil
	default:
		return "", fmt.Errorf("studio: unknown frontend %q (want tui|gui)", s)
	}
}

// BinaryName returns the executable basename (without .exe) for a frontend.
func (f Frontend) BinaryName() string {
	switch f {
	case FrontendGUI:
		return BinaryNameGUI
	case FrontendTUI:
		return BinaryNameTUI
	default:
		return BinaryNameTUI
	}
}

// ResolveStudioBinary locates the requested studio frontend binary (novel-tui
// or novel-gui) by checking the directory containing the currently running
// executable first, then falling back to $PATH.
func ResolveStudioBinary(frontend Frontend) (string, error) {
	name := frontend.BinaryName()
	exeName := name
	if runtime.GOOS == "windows" {
		exeName += ".exe"
	}

	if self, err := os.Executable(); err == nil && self != "" {
		if resolved, rErr := filepath.EvalSymlinks(self); rErr == nil && resolved != "" {
			self = resolved
		}
		sibling := filepath.Join(filepath.Dir(self), exeName)
		if info, statErr := os.Stat(sibling); statErr == nil && !info.IsDir() {
			return sibling, nil
		}
	}

	if path, err := exec.LookPath(name); err == nil && path != "" {
		return path, nil
	}
	return "", fmt.Errorf(
		"%s binary not found next to novel or on $PATH (build it with `mise run build-tui` or `mise run build`)",
		name,
	)
}
