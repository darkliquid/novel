//go:build !darwin && !freebsd && !linux && !netbsd && !windows

package beats

import "errors"

func openSharedLib(_ string) (uintptr, error) {
	return 0, errors.New("beats: dynamic ONNX Runtime loading is unsupported on this OS")
}

func lookupSymbol(_ uintptr, _ string) (uintptr, error) {
	return 0, errors.New("beats: dynamic ONNX Runtime loading is unsupported on this OS")
}

func closeSharedLib(_ uintptr) error {
	return nil
}

func defaultORTLibCandidates() []string {
	return nil
}
