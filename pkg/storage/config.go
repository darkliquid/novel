package storage

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/darkliquid/novel/pkg/core"
)

const (
	// ProjectConfigFileName is the per-working-copy configuration file inside a project directory.
	ProjectConfigFileName = ".novel.json"
	// DefaultSystemConfigPath is the default POSIX system-wide fallback configuration path.
	DefaultSystemConfigPath = "/etc/novel/config.json"
	// DefaultDarwinSystemConfigPath is the standard macOS system-wide Application Support config path.
	DefaultDarwinSystemConfigPath = "/Library/Application Support/novel/config.json"
	configFilePerm                = 0o600
	maxConfigAncestorWalk         = 6
	osWindows                     = "windows"
	osDarwin                      = "darwin"
)

// ProjectConfigPath returns the per-project config path (<projectRoot>/.novel.json).
func ProjectConfigPath(projectRoot string) string {
	return filepath.Join(projectRoot, ProjectConfigFileName)
}

// UserConfigPath returns the primary per-user global config path for the current OS.
func UserConfigPath() string {
	paths := UserConfigPaths()
	if len(paths) == 0 {
		return ""
	}
	return paths[0]
}

// GlobalDenylistPath returns the per-user global name denylist path alongside the user config file.
func GlobalDenylistPath() string {
	cfgPath := UserConfigPath()
	if cfgPath == "" {
		return ""
	}
	return filepath.Join(filepath.Dir(cfgPath), "denylist.yaml")
}

// RegisterSettingAlias registers or updates a named setting alias in the user config file.
func RegisterSettingAlias(alias, settingDir string) error {
	key := strings.TrimPrefix(strings.TrimSpace(alias), "@")
	if key == "" {
		return errors.New("storage: setting alias cannot be empty")
	}
	dir := strings.TrimSpace(settingDir)
	if dir == "" {
		return errors.New("storage: setting directory cannot be empty")
	}
	absDir, err := filepath.Abs(dir)
	if err != nil {
		return fmt.Errorf("storage: resolve setting path %q: %w", dir, err)
	}
	cfgPath := UserConfigPath()
	if cfgPath == "" {
		return errors.New("storage: cannot determine user config path")
	}
	cfg, _, err := LoadConfigFile(cfgPath)
	if err != nil {
		return err
	}
	if cfg.Settings == nil {
		cfg.Settings = make(map[string]string)
	}
	cfg.Settings[key] = filepath.Clean(absDir)
	return SaveConfigFile(cfgPath, cfg)
}

// UnregisterSettingAlias removes a named setting alias from the user config file.
func UnregisterSettingAlias(alias string) error {
	key := strings.TrimPrefix(strings.TrimSpace(alias), "@")
	if key == "" {
		return errors.New("storage: setting alias cannot be empty")
	}
	cfgPath := UserConfigPath()
	if cfgPath == "" {
		return errors.New("storage: cannot determine user config path")
	}
	cfg, ok, err := LoadConfigFile(cfgPath)
	if err != nil {
		return err
	}
	if !ok || len(cfg.Settings) == 0 {
		return nil
	}
	if _, exists := cfg.Settings[key]; !exists {
		return nil
	}
	delete(cfg.Settings, key)
	return SaveConfigFile(cfgPath, cfg)
}

// UserConfigPaths returns ordered per-user config paths (highest precedence first).
func UserConfigPaths() []string {
	cfgDir, _ := os.UserConfigDir()
	homeDir, _ := os.UserHomeDir()
	return UserConfigPathsForOS(runtime.GOOS, cfgDir, homeDir, os.Getenv)
}

// UserConfigPathsForOS returns per-user config paths for a target OS, honoring
// NOVEL_USER_CONFIG, XDG_CONFIG_HOME, the OS user config directory, and ~/.config fallback.
func UserConfigPathsForOS(goos, userCfgDir, homeDir string, getenv func(string) string) []string {
	var paths []string
	seen := make(map[string]bool)
	add := func(p string) {
		p = strings.TrimSpace(p)
		if p == "" || seen[p] {
			return
		}
		seen[p] = true
		paths = append(paths, p)
	}

	if getenv != nil {
		if explicit := strings.TrimSpace(getenv("NOVEL_USER_CONFIG")); explicit != "" {
			add(explicit)
		}
		if xdg := strings.TrimSpace(getenv("XDG_CONFIG_HOME")); xdg != "" {
			add(joinTargetOSPath(goos, xdg, "novel", "config.json"))
		}
	}
	if strings.TrimSpace(userCfgDir) != "" {
		add(joinTargetOSPath(goos, userCfgDir, "novel", "config.json"))
	}
	if (goos == osDarwin || goos == osWindows) && strings.TrimSpace(homeDir) != "" {
		add(joinTargetOSPath(goos, homeDir, ".config", "novel", "config.json"))
	}
	return paths
}

// SystemConfigPath returns the primary system-wide config path for the current OS.
func SystemConfigPath() string {
	paths := SystemConfigPaths()
	if len(paths) == 0 {
		return DefaultSystemConfigPath
	}
	return paths[0]
}

// SystemConfigPaths returns system-wide config paths ordered highest to lowest for the current OS.
func SystemConfigPaths() []string {
	return SystemConfigPathsForOS(runtime.GOOS, os.Getenv)
}

// SystemConfigPathsForOS returns OS-appropriate system config paths:
// Windows (%ProgramData%\novel\config.json), macOS (/Library/Application Support/... + /etc/...),
// and Linux/Unix ($XDG_CONFIG_DIRS + /etc/novel/config.json), all overridable by NOVEL_SYSTEM_CONFIG.
func SystemConfigPathsForOS(goos string, getenv func(string) string) []string {
	if envVal(getenv, "NOVEL_SYSTEM_CONFIG") != "" {
		return []string{envVal(getenv, "NOVEL_SYSTEM_CONFIG")}
	}
	var raw []string
	switch goos {
	case osWindows:
		raw = []string{joinTargetOSPath(goos, windowsSystemConfigDir(getenv), "novel", "config.json")}
	case osDarwin:
		raw = []string{DefaultDarwinSystemConfigPath, DefaultSystemConfigPath}
	default:
		raw = append(xdgSystemConfigPaths(goos, getenv), DefaultSystemConfigPath)
	}
	return dedupeNonEmpty(raw)
}

func envVal(getenv func(string) string, key string) string {
	if getenv == nil {
		return ""
	}
	return strings.TrimSpace(getenv(key))
}

func windowsSystemConfigDir(getenv func(string) string) string {
	if v := envVal(getenv, "ProgramData"); v != "" {
		return v
	}
	if v := envVal(getenv, "ALLUSERSPROFILE"); v != "" {
		return v
	}
	return `C:\ProgramData`
}

func xdgSystemConfigPaths(goos string, getenv func(string) string) []string {
	var out []string
	for dir := range strings.SplitSeq(envVal(getenv, "XDG_CONFIG_DIRS"), ":") {
		if d := strings.TrimSpace(dir); d != "" {
			out = append(out, joinTargetOSPath(goos, d, "novel", "config.json"))
		}
	}
	return out
}

func dedupeNonEmpty(in []string) []string {
	seen := make(map[string]bool, len(in))
	out := make([]string, 0, len(in))
	for _, p := range in {
		if p == "" || seen[p] {
			continue
		}
		seen[p] = true
		out = append(out, p)
	}
	return out
}

func joinTargetOSPath(goos string, elem ...string) string {
	if goos == runtime.GOOS {
		return filepath.Join(elem...)
	}
	sep := "/"
	if goos == osWindows {
		sep = `\`
	}
	var cleaned []string
	for i, e := range elem {
		e = strings.TrimSpace(e)
		if e == "" {
			continue
		}
		if i > 0 {
			e = strings.TrimLeft(e, `/\`)
		}
		e = strings.TrimRight(e, `/\`)
		if goos == osWindows {
			e = strings.ReplaceAll(e, "/", `\`)
		}
		if e != "" {
			cleaned = append(cleaned, e)
		}
	}
	return strings.Join(cleaned, sep)
}

// ResolveProjectRoot walks up from dir (up to maxConfigAncestorWalk levels) to find
// an enclosing directory containing book.json. When dir is empty or "." and no enclosing
// book.json is found in pwd, it falls back to NOVEL_PROJECT or layered config's "project" field.
func ResolveProjectRoot(dir string) string {
	trimmed := strings.TrimSpace(dir)
	if trimmed == "" {
		trimmed = "."
	}
	absDir, err := filepath.Abs(trimmed)
	if err != nil {
		return dir
	}
	cur := absDir
	for range maxConfigAncestorWalk {
		if _, sErr := os.Stat(filepath.Join(cur, "book.json")); sErr == nil {
			return cur
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			break
		}
		cur = parent
	}
	if trimmed != "." {
		return absDir
	}
	return fallbackProjectRoot(absDir)
}

func fallbackProjectRoot(absDir string) string {
	if envProj := strings.TrimSpace(os.Getenv("NOVEL_PROJECT")); envProj != "" {
		if absEnv, aErr := filepath.Abs(envProj); aErr == nil {
			return absEnv
		}
		return envProj
	}
	cfg, _, lErr := LoadLayeredConfig(absDir, "")
	if lErr != nil || strings.TrimSpace(cfg.Project) == "" {
		return absDir
	}
	cfgProj := strings.TrimSpace(cfg.Project)
	if !filepath.IsAbs(cfgProj) {
		cfgProj = filepath.Join(absDir, cfgProj)
	}
	return filepath.Clean(cfgProj)
}

// CandidateConfigPaths returns config paths ordered from highest to lowest precedence,
// walking parent workspace directories up to maxConfigAncestorWalk levels before falling back
// to per-user and system-wide config files.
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

	homeDir, _ := os.UserHomeDir()
	cleanHome := filepath.Clean(homeDir)

	if strings.TrimSpace(projectRoot) != "" {
		cur, err := filepath.Abs(projectRoot)
		if err == nil {
			for range maxConfigAncestorWalk {
				add(ProjectConfigPath(cur))
				parent := filepath.Dir(cur)
				if parent == cur || (homeDir != "" && filepath.Clean(parent) == cleanHome) {
					break
				}
				cur = parent
			}
		}
	}
	if strings.TrimSpace(seriesRoot) != "" {
		add(ProjectConfigPath(seriesRoot))
	}
	for _, p := range UserConfigPaths() {
		add(p)
	}
	for _, p := range SystemConfigPaths() {
		add(p)
	}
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
	if v := strings.TrimSpace(high.Project); v != "" {
		out.Project = v
	}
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
	out.Beats = MergeBeatsConfig(high.Beats, low.Beats)
	out.Studio = MergeStudioConfig(high.Studio, low.Studio)
	out.ReviewSync = MergeReviewSyncConfig(high.ReviewSync, low.ReviewSync)
	out.EPUB = MergeEPUBConfig(high.EPUB, low.EPUB)
	out.Settings = mergeSettingsMap(high.Settings, low.Settings)
	return out
}

func mergeSettingsMap(high, base map[string]string) map[string]string {
	if len(base) == 0 && len(high) == 0 {
		return nil
	}
	merged := make(map[string]string, len(base)+len(high))
	applySettingsMap(merged, base)
	applySettingsMap(merged, high)
	if len(merged) == 0 {
		return nil
	}
	return merged
}

func applySettingsMap(dst, src map[string]string) {
	for k, v := range src {
		key := strings.TrimSpace(k)
		val := strings.TrimSpace(v)
		if key == "" || val == "" {
			continue
		}
		dst[key] = val
	}
}

// MergeEPUBConfig overlays high-precedence EPUBConfig fields onto base defaults.
func MergeEPUBConfig(high, base core.EPUBConfig) core.EPUBConfig {
	out := base
	overlayStr := func(dst *string, src string) {
		if v := strings.TrimSpace(src); v != "" {
			*dst = v
		}
	}
	overlayBool := func(dst **bool, src *bool) {
		if src != nil {
			v := *src
			*dst = &v
		}
	}
	overlayStr(&out.Language, high.Language)
	overlayStr(&out.Font, high.Font)
	overlayStr(&out.FontFile, high.FontFile)
	overlayStr(&out.Indent, high.Indent)
	overlayStr(&out.CoverImage, high.CoverImage)
	overlayBool(&out.DropCaps, high.DropCaps)
	overlayBool(&out.DialogueIndent, high.DialogueIndent)
	overlayBool(&out.Justify, high.Justify)
	overlayBool(&out.Hyphens, high.Hyphens)
	overlayBool(&out.IncludeCover, high.IncludeCover)
	overlayBool(&out.IncludeTitlePage, high.IncludeTitlePage)
	overlayBool(&out.IncludeTOCPage, high.IncludeTOCPage)
	return out
}

// MergeReviewSyncConfig overlays high-precedence ReviewSyncConfig fields and maps onto base defaults.
func MergeReviewSyncConfig(high, base core.ReviewSyncConfig) core.ReviewSyncConfig {
	out := base
	if v := strings.TrimSpace(high.Author); v != "" {
		out.Author = v
	}
	if v := strings.TrimSpace(high.DefaultKind); v != "" {
		out.DefaultKind = strings.ToLower(v)
	}
	if v := strings.TrimSpace(high.HighlightAs); v != "" {
		out.HighlightAs = strings.ToLower(v)
	}
	out.ColorMap = mergeReaderRuleMap(high.ColorMap, base.ColorMap)
	out.DrawerMap = mergeReaderRuleMap(high.DrawerMap, base.DrawerMap)
	out.PrefixMap = mergeReaderRuleMap(high.PrefixMap, base.PrefixMap)
	return out
}

func mergeReaderRuleMap(high, base map[string]core.ReaderRule) map[string]core.ReaderRule {
	if len(base) == 0 && len(high) == 0 {
		return nil
	}
	merged := make(map[string]core.ReaderRule, len(base)+len(high))
	for k, rule := range base {
		if norm := strings.ToLower(strings.TrimSpace(k)); norm != "" {
			merged[norm] = rule
		}
	}
	for k, rule := range high {
		if norm := strings.ToLower(strings.TrimSpace(k)); norm != "" {
			merged[norm] = rule
		}
	}
	return merged
}

// MergeStudioConfig overlays high-precedence StudioConfig fields and keybindings onto base defaults.
func MergeStudioConfig(high, base core.StudioConfig) core.StudioConfig {
	out := base
	if v := strings.TrimSpace(high.Frontend); v != "" {
		out.Frontend = v
	}
	if v := strings.TrimSpace(high.ColumnWidth); v != "" {
		out.ColumnWidth = v
	}
	if v := strings.TrimSpace(high.KeymapPreset); v != "" {
		out.KeymapPreset = v
	}
	if v := strings.TrimSpace(high.ImagePreview); v != "" {
		out.ImagePreview = v
	}
	out.Theme = mergeStudioThemeConfig(high.Theme, base.Theme)
	out.Keybindings = mergeKeybindings(high.Keybindings, base.Keybindings)
	return out
}

func mergeKeybindings(high, base map[string][]string) map[string][]string {
	if len(base) == 0 && len(high) == 0 {
		return nil
	}
	merged := make(map[string][]string, len(base)+len(high))
	applyKeybindings(merged, base)
	applyKeybindings(merged, high)
	if len(merged) == 0 {
		return nil
	}
	return merged
}

func applyKeybindings(dst, src map[string][]string) {
	for k, keys := range src {
		name := strings.TrimSpace(k)
		if name == "" {
			continue
		}
		if len(keys) == 0 {
			dst[name] = []string{}
			continue
		}
		dst[name] = slices.Clone(keys)
	}
}

func mergeStudioThemeConfig(high, base core.StudioThemeConfig) core.StudioThemeConfig {
	out := base
	overlay := func(dst *string, src string) {
		if v := strings.TrimSpace(src); v != "" {
			*dst = v
		}
	}
	overlay(&out.Preset, high.Preset)
	overlay(&out.Background, high.Background)
	overlay(&out.Foreground, high.Foreground)
	overlay(&out.Accent, high.Accent)
	overlay(&out.Secondary, high.Secondary)
	overlay(&out.Success, high.Success)
	overlay(&out.Warning, high.Warning)
	overlay(&out.Danger, high.Danger)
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

// MergeBeatsConfig overlays high-precedence BeatsConfig fields onto base defaults.
func MergeBeatsConfig(high, base core.BeatsConfig) core.BeatsConfig {
	out := base
	if v := strings.TrimSpace(high.ModelPath); v != "" {
		out.ModelPath = v
	}
	if v := strings.TrimSpace(high.TokenizerPath); v != "" {
		out.TokenizerPath = v
	}
	if v := strings.TrimSpace(high.ORTLibraryPath); v != "" {
		out.ORTLibraryPath = v
	}
	if high.MaxBeats > 0 {
		out.MaxBeats = high.MaxBeats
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
