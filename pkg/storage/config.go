package storage

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/darkliquid/novel-mcp/pkg/core"
)

const (
	// ProjectConfigFileName is the per-working-copy configuration file inside a project directory.
	ProjectConfigFileName = ".novel.json"
	// DefaultSystemConfigPath is the default system-wide fallback configuration path.
	DefaultSystemConfigPath = "/etc/novel/config.json"
	configFilePerm          = 0o600
)

// ProjectConfigPath returns the per-project config path (<projectRoot>/.novel.json).
func ProjectConfigPath(projectRoot string) string {
	return filepath.Join(projectRoot, ProjectConfigFileName)
}

// UserConfigPath returns the per-user global config path (~/.config/novel/config.json).
func UserConfigPath() string {
	cfgDir, err := os.UserConfigDir()
	if err != nil || strings.TrimSpace(cfgDir) == "" {
		return ""
	}
	return filepath.Join(cfgDir, "novel", "config.json")
}

// SystemConfigPath returns the system-wide config path (NOVEL_SYSTEM_CONFIG or /etc/novel/config.json).
func SystemConfigPath() string {
	if env := strings.TrimSpace(os.Getenv("NOVEL_SYSTEM_CONFIG")); env != "" {
		return filepath.Clean(env)
	}
	return DefaultSystemConfigPath
}

// CandidateConfigPaths returns config paths ordered from highest to lowest precedence.
func CandidateConfigPaths(projectRoot, seriesRoot string) []string {
	var paths []string
	seen := make(map[string]bool)
	add := func(p string) {
		p = strings.TrimSpace(p)
		if p == "" {
			return
		}
		if abs, err := filepath.Abs(p); err == nil {
			p = abs
		}
		p = filepath.Clean(p)
		if !seen[p] {
			seen[p] = true
			paths = append(paths, p)
		}
	}

	if strings.TrimSpace(projectRoot) != "" {
		add(ProjectConfigPath(projectRoot))
	}
	if strings.TrimSpace(seriesRoot) != "" {
		add(ProjectConfigPath(seriesRoot))
	}
	add(UserConfigPath())
	add(SystemConfigPath())
	return paths
}

// LoadConfigFile reads a single JSON config file if present.
func LoadConfigFile(path string) (core.LocalConfig, bool, error) {
	if strings.TrimSpace(path) == "" {
		return core.LocalConfig{}, false, nil
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return core.LocalConfig{}, false, nil
		}
		return core.LocalConfig{}, false, fmt.Errorf("storage: read config %q: %w", path, err)
	}
	var cfg core.LocalConfig
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return core.LocalConfig{}, true, fmt.Errorf("storage: parse config %q: %w", path, err)
	}
	return cfg, true, nil
}

// MergeLocalConfig overlays high-precedence config values onto low-precedence defaults.
func MergeLocalConfig(high, low core.LocalConfig) core.LocalConfig {
	out := low
	if v := strings.TrimSpace(high.Author); v != "" {
		out.Author = v
	}
	out.AuthorInfo = mergeAuthorConfig(high.AuthorInfo, low.AuthorInfo)
	if high.WritePolicy != "" {
		out.WritePolicy = high.WritePolicy
	}
	if v := strings.TrimSpace(high.Actor); v != "" {
		out.Actor = v
	}
	if high.ProseFormat != "" {
		out.ProseFormat = high.ProseFormat
	}
	out.Sync = MergeSyncConfig(high.Sync, low.Sync)
	out.Embed = MergeEmbedConfig(high.Embed, low.Embed)
	return out
}

func mergeAuthorConfig(high, low core.AuthorConfig) core.AuthorConfig {
	out := low
	if v := strings.TrimSpace(high.Name); v != "" {
		out.Name = v
	}
	if v := strings.TrimSpace(high.Email); v != "" {
		out.Email = v
	}
	if v := strings.TrimSpace(high.Role); v != "" {
		out.Role = v
	}
	return out
}

// MergeSyncConfig overlays high-precedence SyncConfig fields onto base defaults.
func MergeSyncConfig(high, base core.SyncConfig) core.SyncConfig {
	out := base
	if v := strings.TrimSpace(high.Transport); v != "" {
		out.Transport = strings.ToLower(v)
	}
	if v := strings.TrimSpace(high.HubPath); v != "" {
		out.HubPath = v
	}
	if v := strings.TrimSpace(high.Remote); v != "" {
		out.Remote = v
	}
	if v := strings.TrimSpace(high.Branch); v != "" {
		out.Branch = v
	}
	if high.NoPush {
		out.NoPush = true
	}
	if high.AutoSync {
		out.AutoSync = true
	}
	return out
}

// MergeEmbedConfig overlays high-precedence EmbedConfig fields onto base defaults.
func MergeEmbedConfig(high, base core.EmbedConfig) core.EmbedConfig {
	out := base
	if v := strings.TrimSpace(high.Provider); v != "" {
		out.Provider = v
	}
	if v := strings.TrimSpace(high.URL); v != "" {
		out.URL = v
	}
	if v := strings.TrimSpace(high.Model); v != "" {
		out.Model = v
	}
	if v := strings.TrimSpace(high.APIKey); v != "" {
		out.APIKey = v
	}
	if high.Dim > 0 {
		out.Dim = high.Dim
	}
	return out
}

// LoadLayeredConfig merges all discovered config files from lowest to highest precedence
// and returns the effective configuration plus the ordered list of loaded source file paths.
func LoadLayeredConfig(projectRoot, seriesRoot string) (core.LocalConfig, []string, error) {
	candidates := CandidateConfigPaths(projectRoot, seriesRoot)
	var merged core.LocalConfig
	var sources []string

	// Apply lowest precedence first so higher precedence layers override cleanly.
	for _, p := range slices.Backward(candidates) {
		cfg, ok, err := LoadConfigFile(p)
		if err != nil {
			return core.LocalConfig{}, nil, err
		}
		if !ok {
			continue
		}
		merged = MergeLocalConfig(cfg, merged)
		sources = append([]string{p}, sources...)
	}
	return merged, sources, nil
}

// SaveConfigFile atomically writes a LocalConfig file formatted cleanly as JSON.
func SaveConfigFile(path string, cfg core.LocalConfig) error {
	if strings.TrimSpace(path) == "" {
		return errors.New("storage: config path cannot be empty")
	}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return fmt.Errorf("storage: marshal config %q: %w", path, err)
	}
	data = append(data, '\n')
	return WriteFileAtomic(path, data, configFilePerm)
}

// UpdateConfigFile loads the target config file (if any), mutates it via fn, and saves it atomically.
func UpdateConfigFile(path string, fn func(*core.LocalConfig)) (core.LocalConfig, error) {
	cfg, _, err := LoadConfigFile(path)
	if err != nil {
		return core.LocalConfig{}, err
	}
	if fn != nil {
		fn(&cfg)
	}
	if err := SaveConfigFile(path, cfg); err != nil {
		return core.LocalConfig{}, err
	}
	return cfg, nil
}
