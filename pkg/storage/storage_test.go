package storage_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/darkliquid/novel/pkg/core"
	"github.com/darkliquid/novel/pkg/storage"
)

func TestInitOpenAndRoundTripNEOProject(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "my-novel")

	proj, err := storage.InitProject(dir, "Test Novel", "Jane Doe", core.ProseFormatNEOHTML)
	if err != nil {
		t.Fatalf("InitProject failed: %v", err)
	}
	if proj.ProseFormat() != core.ProseFormatNEOHTML {
		t.Fatalf("expected neo-html format, got %q", proj.ProseFormat())
	}

	chID := proj.Manifest.ChapterOrder[0]
	md := `First scene with [[char:brandon-lee|Brandon]] and *rain*.

***

Second scene with **thunder** and [the harbour](@location:harbour).`
	htmlStr, err := storage.MarkdownToNEOHTML(md)
	if err != nil {
		t.Fatalf("MarkdownToNEOHTML failed: %v", err)
	}
	if !strings.Contains(htmlStr, `<p class="scene-break">***</p>`) {
		t.Fatalf("expected scene-break tag in %q", htmlStr)
	}
	if !strings.Contains(htmlStr, `<span data-entity="char:brandon-lee">Brandon</span>`) {
		t.Fatalf("expected entity span in %q", htmlStr)
	}

	scenes, err := storage.ParseNEOHTML(chID, 1, htmlStr)
	if err != nil {
		t.Fatalf("ParseNEOHTML failed: %v", err)
	}
	if len(scenes) != 2 {
		t.Fatalf("expected 2 scenes, got %d", len(scenes))
	}
	if len(scenes[0].Paragraphs[0].EntityRefs) != 1 || scenes[0].Paragraphs[0].EntityRefs[0].Surface != "Brandon" {
		t.Fatalf("unexpected entity refs: %+v", scenes[0].Paragraphs[0].EntityRefs)
	}

	if _, err := proj.SaveChapter(chID, scenes); err != nil {
		t.Fatalf("SaveChapter failed: %v", err)
	}
	totalWords, err := proj.RecalcWordCount()
	if err != nil {
		t.Fatalf("RecalcWordCount failed: %v", err)
	}
	if totalWords != 13 {
		t.Fatalf("expected 13 words, got %d", totalWords)
	}

	reopened, err := storage.OpenProject(dir)
	if err != nil {
		t.Fatalf("OpenProject failed: %v", err)
	}
	if reopened.Manifest.WordCount != 13 {
		t.Fatalf("expected persisted word count 13, got %d", reopened.Manifest.WordCount)
	}
	if _, _, err := reopened.ResolveScene("1.2"); err != nil {
		t.Fatalf("ResolveScene 1.2 failed: %v", err)
	}
	if _, _, err := reopened.ResolveScene("2"); err != nil {
		t.Fatalf("ResolveScene global 2 failed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "darlings.json")); err != nil {
		t.Fatalf("darlings.json missing: %v", err)
	}
}

func TestNoteMarkdownRoundTrip(t *testing.T) {
	t.Parallel()
	note := core.Note{
		ID:                "brandon-lee",
		Type:              core.NoteTypeCharacter,
		Title:             "Brandon Lee",
		Aliases:           []string{"Brandon", "Lee"},
		ContextualAliases: []string{"the courier"},
		Fields:            map[string]string{"role": "Protagonist", "age": "28"},
		Body:              "Wiry courier with a chipped tooth.",
	}
	raw, err := storage.RenderNoteMarkdown(note)
	if err != nil {
		t.Fatalf("RenderNoteMarkdown failed: %v", err)
	}
	parsed, err := storage.ParseNoteMarkdown("brandon-lee", raw)
	if err != nil {
		t.Fatalf("ParseNoteMarkdown failed: %v", err)
	}
	if parsed.Title != "Brandon Lee" || len(parsed.Aliases) != 2 || parsed.Fields["role"] != "Protagonist" {
		t.Fatalf("unexpected parsed note: %+v", parsed)
	}
}

func TestLayeredConfigPrecedence(t *testing.T) {
	root := t.TempDir()
	sysPath := filepath.Join(root, "etc", "novel", "config.json")
	xdgDir := filepath.Join(root, "xdg")
	userPath := filepath.Join(xdgDir, "novel", "config.json")
	projDir := filepath.Join(root, "book-work")

	t.Setenv("NOVEL_SYSTEM_CONFIG", sysPath)
	t.Setenv("XDG_CONFIG_HOME", xdgDir)

	if err := storage.SaveConfigFile(sysPath, core.LocalConfig{
		Author:      "System Author",
		WritePolicy: core.WritePolicyCommentOnly,
		Sync: core.SyncConfig{
			Transport: "git",
			Remote:    "upstream",
			Branch:    "trunk",
		},
		Embed: core.EmbedConfig{Provider: "hash", Dim: 256},
	}); err != nil {
		t.Fatal(err)
	}

	if err := storage.SaveConfigFile(userPath, core.LocalConfig{
		Author:      "User Author",
		WritePolicy: core.WritePolicyAutonomous,
		Sync: core.SyncConfig{
			Remote: "origin",
		},
	}); err != nil {
		t.Fatal(err)
	}

	if _, err := storage.InitProject(projDir, "Layered Test", "Book Primary", core.ProseFormatNEOHTML); err != nil {
		t.Fatal(err)
	}
	if _, err := storage.UpdateConfigFile(storage.ProjectConfigPath(projDir), func(cfg *core.LocalConfig) {
		cfg.Author = "Project CoAuthor"
		cfg.Sync.Branch = "alice-draft"
	}); err != nil {
		t.Fatal(err)
	}

	proj, err := storage.OpenProject(projDir)
	if err != nil {
		t.Fatal(err)
	}
	if proj.Config.EffectiveAuthor() != "Project CoAuthor" {
		t.Fatalf("expected project config author to win, got %q", proj.Config.EffectiveAuthor())
	}
	if proj.Config.WritePolicy != core.WritePolicyAutonomous {
		t.Fatalf("expected user config writePolicy autonomous to override system, got %q", proj.Config.WritePolicy)
	}
	effSync := proj.EffectiveSyncConfig()
	if effSync.Transport != "git" || effSync.Remote != "origin" || effSync.Branch != "alice-draft" {
		t.Fatalf("unexpected merged sync config: %+v", effSync)
	}
	if proj.EffectiveEmbedConfig().Dim != 256 {
		t.Fatalf("expected system fallback embed dim 256, got %+v", proj.EffectiveEmbedConfig())
	}
	if len(proj.ConfigSources) != 3 {
		t.Fatalf("expected 3 layered config sources, got %v", proj.ConfigSources)
	}
}

func TestCrossPlatformAndNestedConfigDiscovery(t *testing.T) {
	// 1. Verify OS-specific system & user config resolution (Windows, macOS, Linux).
	winSys := storage.SystemConfigPathsForOS("windows", func(k string) string {
		if k == "ProgramData" {
			return `D:\ProgramData`
		}
		return ""
	})
	if len(winSys) != 1 || winSys[0] != `D:\ProgramData\novel\config.json` {
		t.Fatalf("unexpected Windows system config paths: %v", winSys)
	}

	winUsr := storage.UserConfigPathsForOS("windows", `C:\Users\Alice\AppData\Roaming`, `C:\Users\Alice`, nil)
	if len(winUsr) != 2 ||
		winUsr[0] != `C:\Users\Alice\AppData\Roaming\novel\config.json` ||
		winUsr[1] != `C:\Users\Alice\.config\novel\config.json` {
		t.Fatalf("unexpected Windows user config paths: %v", winUsr)
	}

	macSys := storage.SystemConfigPathsForOS("darwin", nil)
	if len(macSys) != 2 ||
		macSys[0] != "/Library/Application Support/novel/config.json" ||
		macSys[1] != "/etc/novel/config.json" {
		t.Fatalf("unexpected macOS system config paths: %v", macSys)
	}

	linSys := storage.SystemConfigPathsForOS("linux", func(k string) string {
		if k == "XDG_CONFIG_DIRS" {
			return "/opt/xdg:/etc/xdg"
		}
		return ""
	})
	if len(linSys) != 3 ||
		linSys[0] != "/opt/xdg/novel/config.json" ||
		linSys[2] != "/etc/novel/config.json" {
		t.Fatalf("unexpected Linux system config paths: %v", linSys)
	}

	// 2. Verify nested workspace/.novel.json -> workspace/book/.novel.json inheritance
	// and ResolveProjectRoot discovery from inside nested chapters/ subdirectory.
	ws := t.TempDir()
	t.Setenv("NOVEL_SYSTEM_CONFIG", filepath.Join(ws, "none-sys.json"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(ws, "xdg-none"))

	if err := storage.SaveConfigFile(storage.ProjectConfigPath(ws), core.LocalConfig{
		Author:      "Workspace Author",
		WritePolicy: core.WritePolicyCommentOnly,
		Sync:        core.SyncConfig{Transport: "git", Remote: "origin"},
	}); err != nil {
		t.Fatal(err)
	}

	bookDir := filepath.Join(ws, "series", "book-one")
	if _, err := storage.InitProject(bookDir, "Nested Book", "Fallback", core.ProseFormatNEOHTML); err != nil {
		t.Fatal(err)
	}
	if err := storage.SaveConfigFile(storage.ProjectConfigPath(bookDir), core.LocalConfig{
		WritePolicy: core.WritePolicyAutonomous,
	}); err != nil {
		t.Fatal(err)
	}

	resolved := storage.ResolveProjectRoot(filepath.Join(bookDir, "chapters"))
	if resolved != bookDir {
		t.Fatalf("expected ResolveProjectRoot from chapters/ to find %s, got %s", bookDir, resolved)
	}

	proj, err := storage.OpenProject(resolved)
	if err != nil {
		t.Fatal(err)
	}
	if proj.Config.EffectiveAuthor() != "Workspace Author" ||
		proj.Config.WritePolicy != core.WritePolicyAutonomous ||
		proj.EffectiveSyncConfig().Transport != "git" {
		t.Fatalf("expected nested parent workspace inheritance + book override, got %+v", proj.Config)
	}
}

func TestProjectSettingRootsAndBibleRoots(t *testing.T) {
	ws := t.TempDir()
	userCfg := filepath.Join(ws, "user", "config.json")
	t.Setenv("NOVEL_USER_CONFIG", userCfg)
	t.Setenv("NOVEL_SYSTEM_CONFIG", filepath.Join(ws, "none-sys.json"))

	settingA := filepath.Join(ws, "settings", "earth-2100")
	settingB := filepath.Join(ws, "settings", "orbital-lore")
	seriesDir := filepath.Join(ws, "series")
	bookDir := filepath.Join(seriesDir, "book-one")

	if err := storage.RegisterSettingAlias("orbital", settingB); err != nil {
		t.Fatalf("RegisterSettingAlias failed: %v", err)
	}

	proj, err := storage.InitProject(bookDir, "Orbital Tales", "Author", core.ProseFormatNEOHTML)
	if err != nil {
		t.Fatalf("InitProject failed: %v", err)
	}
	proj.Manifest.Novel.SeriesRoot = ".."
	proj.Manifest.Novel.Settings = []string{
		filepath.Join("..", "..", "settings", "earth-2100"),
		"@orbital",
		settingA, // duplicate of first relative entry
		".",      // self root should be skipped
		"@missing-alias",
	}
	if err := proj.SaveManifest(); err != nil {
		t.Fatalf("SaveManifest failed: %v", err)
	}

	reopened, err := storage.OpenProject(bookDir)
	if err != nil {
		t.Fatalf("OpenProject failed: %v", err)
	}

	roots, warnings := reopened.ResolveSettingRoots()
	wantSettings := []string{settingA, settingB}
	if !slices.Equal(roots, wantSettings) {
		t.Fatalf("ResolveSettingRoots() = %v, want %v", roots, wantSettings)
	}
	if len(warnings) != 1 || !strings.Contains(warnings[0], "@missing-alias") {
		t.Fatalf("expected 1 warning mentioning @missing-alias, got %v", warnings)
	}
	if !slices.Equal(reopened.SettingRoots(), wantSettings) {
		t.Fatalf("SettingRoots() = %v, want %v", reopened.SettingRoots(), wantSettings)
	}

	wantBible := []string{settingA, settingB, seriesDir, bookDir}
	if got := reopened.BibleRoots(); !slices.Equal(got, wantBible) {
		t.Fatalf("BibleRoots() = %v, want %v", got, wantBible)
	}
}

func TestGlobalDenylistAndSettingAliases(t *testing.T) {
	cfgDir := t.TempDir()
	cfgPath := filepath.Join(cfgDir, "config.json")
	t.Setenv("NOVEL_USER_CONFIG", cfgPath)

	wantDenylist := filepath.Join(cfgDir, "denylist.yaml")
	if got := storage.GlobalDenylistPath(); got != wantDenylist {
		t.Fatalf("GlobalDenylistPath() = %q, want %q", got, wantDenylist)
	}

	settingDir := filepath.Join(cfgDir, "worlds", "sol")
	if err := storage.RegisterSettingAlias("@sol", settingDir); err != nil {
		t.Fatalf("RegisterSettingAlias failed: %v", err)
	}
	cfg, ok, err := storage.LoadConfigFile(cfgPath)
	if err != nil || !ok {
		t.Fatalf("LoadConfigFile failed: ok=%v err=%v", ok, err)
	}
	if cfg.Settings["sol"] != settingDir {
		t.Fatalf("expected alias sol=%q, got %+v", settingDir, cfg.Settings)
	}

	if err := storage.UnregisterSettingAlias("sol"); err != nil {
		t.Fatalf("UnregisterSettingAlias failed: %v", err)
	}
	cfg, ok, err = storage.LoadConfigFile(cfgPath)
	if err != nil || !ok {
		t.Fatalf("LoadConfigFile after unregister failed: ok=%v err=%v", ok, err)
	}
	if len(cfg.Settings) != 0 {
		t.Fatalf("expected empty settings after unregister, got %+v", cfg.Settings)
	}

	// Unregistering a missing alias is a no-op.
	if err := storage.UnregisterSettingAlias("nonexistent"); err != nil {
		t.Fatalf("UnregisterSettingAlias(nonexistent) failed: %v", err)
	}

	// Verify MergeLocalConfig merges settings with trimming and high-over-low precedence.
	paddedKey := " shared "
	blankKey := "   "
	merged := storage.MergeLocalConfig(
		core.LocalConfig{Settings: map[string]string{paddedKey: " /high/shared ", "onlyHigh": "/h", "emptyVal": "   "}},
		core.LocalConfig{Settings: map[string]string{"shared": "/low/shared", "onlyLow": "/l", blankKey: "/ignored"}},
	)
	if merged.Settings["shared"] != "/high/shared" ||
		merged.Settings["onlyHigh"] != "/h" ||
		merged.Settings["onlyLow"] != "/l" ||
		len(merged.Settings) != 3 {
		t.Fatalf("unexpected merged settings: %+v", merged.Settings)
	}
}

func FuzzHTMLCodec(f *testing.F) {
	f.Add(
		`<p>Hello <i>world</i>.</p><p class="scene-break">***</p><p><span data-entity="character:gavin">Gav</span> ran.</p>`,
	)
	f.Add(`Plain text *** second scene`)
	f.Fuzz(func(_ *testing.T, input string) {
		scenes, err := storage.ParseNEOHTML("ch-fuzz", 1, input)
		if err != nil {
			return
		}
		rendered := storage.RenderNEOHTML(scenes)
		_, _ = storage.ParseNEOHTML("ch-fuzz", 1, rendered)
	})
}

func FuzzFrontmatter(f *testing.F) {
	f.Add("---\nid: test\ntype: character\ntitle: Test\n---\n\nBody text.")
	f.Add("No frontmatter body")
	f.Fuzz(func(_ *testing.T, input string) {
		_, _ = storage.ParseNoteMarkdown("fuzz", []byte(input))
	})
}
