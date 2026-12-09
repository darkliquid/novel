package names

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/darkliquid/novel/pkg/storage"
)

const (
	exceptionsDirPerm  = 0o750
	exceptionsFilePerm = 0o640
)

// ExceptionEntry records an intentional name or token reuse that suppresses
// collision diagnostics for the matching key and entities.
type ExceptionEntry struct {
	Token      string   `yaml:"token,omitempty"     json:"token,omitempty"`
	Name       string   `yaml:"name,omitempty"      json:"name,omitempty"`
	EntityIDs  []string `yaml:"entityIds,omitempty" json:"entityIds,omitempty"`
	Reason     string   `yaml:"reason,omitempty"    json:"reason,omitempty"`
	SourcePath string   `yaml:"-"                   json:"sourcePath,omitempty"`
}

// ExceptionFile is the on-disk YAML representation of names/exceptions.yaml.
type ExceptionFile struct {
	Exceptions []ExceptionEntry `yaml:"exceptions" json:"exceptions"`
}

// ExceptionsPath returns the standard exceptions file path under root.
func ExceptionsPath(root string) string {
	return filepath.Join(root, "names", "exceptions.yaml")
}

// LoadExceptionFile reads and parses an exceptions YAML file from path.
// If the file does not exist, it returns an empty ExceptionFile and nil error.
func LoadExceptionFile(path string) (ExceptionFile, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return ExceptionFile{}, nil
		}
		return ExceptionFile{}, fmt.Errorf("names: read exceptions %q: %w", path, err)
	}
	if len(strings.TrimSpace(string(raw))) == 0 {
		return ExceptionFile{}, nil
	}

	var parsed ExceptionFile
	if err := yaml.Unmarshal(raw, &parsed); err != nil {
		return ExceptionFile{}, fmt.Errorf("names: parse exceptions %q: %w", path, err)
	}
	for i := range parsed.Exceptions {
		parsed.Exceptions[i].SourcePath = path
	}
	return parsed, nil
}

// SaveExceptionFile writes f as YAML to path atomically, creating parent
// directories as needed.
func SaveExceptionFile(path string, f ExceptionFile) error {
	if err := os.MkdirAll(filepath.Dir(path), exceptionsDirPerm); err != nil {
		return fmt.Errorf("names: create exceptions directory for %q: %w", path, err)
	}
	data, err := yaml.Marshal(f)
	if err != nil {
		return fmt.Errorf("names: marshal exceptions %q: %w", path, err)
	}
	if err := storage.WriteFileAtomic(path, data, exceptionsFilePerm); err != nil {
		return fmt.Errorf("names: write exceptions %q: %w", path, err)
	}
	return nil
}

// LoadLayeredExceptions loads and concatenates exception entries from
// ExceptionsPath(root) for each root in roots.
func LoadLayeredExceptions(roots []string) ([]ExceptionEntry, error) {
	var all []ExceptionEntry
	for _, root := range roots {
		if strings.TrimSpace(root) == "" {
			continue
		}
		file, err := LoadExceptionFile(ExceptionsPath(root))
		if err != nil {
			return nil, err
		}
		all = append(all, file.Exceptions...)
	}
	return all, nil
}

// Covers reports whether e exempts a collision on key involving entityIDs.
func (e ExceptionEntry) Covers(key string, entityIDs []string) bool {
	normKey := NormalizeName(key)
	normToken := NormalizeName(e.Token)
	normName := NormalizeName(e.Name)

	hasKeyFilter := normToken != "" || normName != ""
	if !hasKeyFilter && len(e.EntityIDs) == 0 {
		return false
	}
	if hasKeyFilter && normToken != normKey && normName != normKey {
		return false
	}
	if len(e.EntityIDs) == 0 {
		return true
	}
	for _, id := range entityIDs {
		if id == "" {
			continue
		}
		if !slices.Contains(e.EntityIDs, id) {
			return false
		}
	}
	return true
}
