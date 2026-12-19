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

func TestPersistentEmptyScenesAndInPlaceChapterSceneOps(t *testing.T) {
	t.Parallel()

	t.Run("canonical scene breaks preserve empty scenes and loose hr does not", func(t *testing.T) {
		t.Parallel()

		raw := `<p>Scene one.</p><p class="scene-break">***</p><p class="scene-break">***</p>` +
			`<p>Scene three.</p><p class="scene-break">***</p>`
		scenes, err := storage.ParseNEOHTML("ch-1", 1, raw)
		if err != nil {
			t.Fatalf("ParseNEOHTML failed: %v", err)
		}
		if len(scenes) != 4 {
			t.Fatalf("expected 4 scenes, got %d", len(scenes))
		}
		if scenes[0].PlainText != "Scene one." {
			t.Fatalf("scenes[0] = %q, want %q", scenes[0].PlainText, "Scene one.")
		}
		if len(scenes[1].Paragraphs) != 0 || scenes[1].PlainText != "" {
			t.Fatalf("expected scenes[1] empty, got %+v", scenes[1])
		}
		if scenes[2].PlainText != "Scene three." {
			t.Fatalf("scenes[2] = %q, want %q", scenes[2].PlainText, "Scene three.")
		}
		if len(scenes[3].Paragraphs) != 0 || scenes[3].PlainText != "" {
			t.Fatalf("expected scenes[3] empty, got %+v", scenes[3])
		}

		// Leading empty scene before content.
		leading, err := storage.ParseNEOHTML("ch-lead", 1, `<p class="scene-break">***</p><p>Scene two.</p>`)
		if err != nil {
			t.Fatalf("ParseNEOHTML leading empty failed: %v", err)
		}
		if len(leading) != 2 || len(leading[0].Paragraphs) != 0 || leading[1].PlainText != "Scene two." {
			t.Fatalf("unexpected leading empty scenes: %+v", leading)
		}

		// Lone canonical break represents two empty scenes and round-trips cleanly.
		twoEmpty, err := storage.ParseNEOHTML("ch-empty", 1, `<p class="scene-break">***</p>`)
		if err != nil {
			t.Fatalf("ParseNEOHTML lone break failed: %v", err)
		}
		if len(twoEmpty) != 2 || len(twoEmpty[0].Paragraphs) != 0 || len(twoEmpty[1].Paragraphs) != 0 {
			t.Fatalf("expected 2 empty scenes, got %+v", twoEmpty)
		}
		rendered := storage.RenderNEOHTML(twoEmpty)
		reparsed, err := storage.ParseNEOHTML("ch-empty", 1, rendered)
		if err != nil {
			t.Fatalf("ParseNEOHTML round-trip failed: %v", err)
		}
		if len(reparsed) != 2 || len(reparsed[0].Paragraphs) != 0 || len(reparsed[1].Paragraphs) != 0 {
			t.Fatalf("expected 2 empty scenes after round-trip (%q), got %+v", rendered, reparsed)
		}

		// Loose trailing <hr/> does not create a phantom empty scene.
		loose, err := storage.ParseNEOHTML("ch-loose", 1, `<p>Only scene.</p><hr/>`)
		if err != nil {
			t.Fatalf("ParseNEOHTML loose hr failed: %v", err)
		}
		if len(loose) != 1 || loose[0].PlainText != "Only scene." {
			t.Fatalf("expected 1 scene for loose trailing hr, got %+v", loose)
		}

		// Substring class like "not-scene-break" is not treated as an explicit scene break.
		nonBreak, err := storage.ParseNEOHTML("ch-cls", 1, `<p class="not-scene-break">Hello.</p>`)
		if err != nil {
			t.Fatalf("ParseNEOHTML non-scene-break class failed: %v", err)
		}
		if len(nonBreak) != 1 || nonBreak[0].PlainText != "Hello." {
			t.Fatalf("expected 1 scene with paragraph Hello., got %+v", nonBreak)
		}
	})

	t.Run("markdown empty scenes round-trip through SaveChapter and LoadChapter", func(t *testing.T) {
		t.Parallel()

		cases := []struct {
			name   string
			plains []string
		}{
			{name: "leading empty", plains: []string{"", "Opening."}},
			{name: "middle empty", plains: []string{"Opening.", "", "Closing."}},
			{name: "trailing empty", plains: []string{"Opening.", ""}},
			{name: "two empty", plains: []string{"", ""}},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()

				dir := filepath.Join(t.TempDir(), "md-rt")
				proj, err := storage.InitProject(dir, "MD RT", "Author", core.ProseFormatMarkdown)
				if err != nil {
					t.Fatalf("InitProject failed: %v", err)
				}
				chID := proj.Manifest.ChapterOrder[0]
				scenes := make([]core.Scene, len(tc.plains))
				for i, plain := range tc.plains {
					scenes[i] = core.Scene{
						ID:          chID + "#s" + string(rune('1'+i)),
						ChapterID:   chID,
						ChapterNum:  1,
						SceneInChap: i + 1,
						PlainText:   plain,
					}
				}
				if _, err := proj.SaveChapter(chID, scenes); err != nil {
					t.Fatalf("SaveChapter failed: %v", err)
				}
				loaded, err := proj.LoadChapter(chID, 1)
				if err != nil {
					t.Fatalf("LoadChapter failed: %v", err)
				}
				if len(loaded.Scenes) != len(tc.plains) {
					t.Fatalf("got %d scenes, want %d (raw=%q)", len(loaded.Scenes), len(tc.plains), loaded.RawContent)
				}
				for i, want := range tc.plains {
					if loaded.Scenes[i].PlainText != want {
						t.Fatalf("scene %d = %q, want %q", i+1, loaded.Scenes[i].PlainText, want)
					}
				}
			})
		}
	})

	t.Run("insert scene after in neo-html and markdown projects", func(t *testing.T) {
		t.Parallel()

		dir := filepath.Join(t.TempDir(), "neo-book")
		proj, err := storage.InitProject(dir, "Harbour Tales", "Author", core.ProseFormatNEOHTML)
		if err != nil {
			t.Fatalf("InitProject failed: %v", err)
		}
		ch1 := proj.Manifest.ChapterOrder[0]
		htmlStr, err := storage.MarkdownToNEOHTML("Opening.\n\n***\n\nClosing.")
		if err != nil {
			t.Fatalf("MarkdownToNEOHTML failed: %v", err)
		}
		initialScenes, err := storage.ParseNEOHTML(ch1, 1, htmlStr)
		if err != nil {
			t.Fatalf("ParseNEOHTML failed: %v", err)
		}
		if _, err := proj.SaveChapter(ch1, initialScenes); err != nil {
			t.Fatalf("SaveChapter failed: %v", err)
		}
		if err := proj.SaveSceneSheets(ch1, []core.SceneSheet{
			{ID: ch1 + "#s1", ChapterID: ch1, SceneInChap: 1, Title: "Open"},
			{ID: ch1 + "#s2", ChapterID: ch1, SceneInChap: 2, Title: "Close"},
		}); err != nil {
			t.Fatalf("SaveSceneSheets failed: %v", err)
		}

		inserted, err := proj.InsertSceneAfter(ch1, 1, "Bridge")
		if err != nil {
			t.Fatalf("InsertSceneAfter failed: %v", err)
		}
		if inserted.SceneInChap != 2 || inserted.ID != ch1+"#s2" || inserted.Title != "Bridge" {
			t.Fatalf("unexpected inserted scene: %+v", inserted)
		}

		reloaded, err := proj.LoadChapter(ch1, 1)
		if err != nil {
			t.Fatalf("LoadChapter failed: %v", err)
		}
		if len(reloaded.Scenes) != 3 {
			t.Fatalf("expected 3 scenes after insert, got %d", len(reloaded.Scenes))
		}
		if reloaded.Scenes[0].Title != "Open" || reloaded.Scenes[0].PlainText != "Opening." {
			t.Fatalf("unexpected scene 1: %+v", reloaded.Scenes[0])
		}
		if reloaded.Scenes[1].Title != "Bridge" || len(reloaded.Scenes[1].Paragraphs) != 0 {
			t.Fatalf("expected empty middle scene titled Bridge, got %+v", reloaded.Scenes[1])
		}
		if reloaded.Scenes[2].Title != "Close" || reloaded.Scenes[2].PlainText != "Closing." {
			t.Fatalf("unexpected scene 3: %+v", reloaded.Scenes[2])
		}

		// Clamping: negative afterSceneInChap inserts at index 0; >len appends at end.
		clampedStart, err := proj.InsertSceneAfter(ch1, -3, "Prologue")
		if err != nil {
			t.Fatalf("InsertSceneAfter clamped start failed: %v", err)
		}
		if clampedStart.SceneInChap != 1 || clampedStart.ID != ch1+"#s1" {
			t.Fatalf("expected clamped start scene 1, got %+v", clampedStart)
		}
		clampedEnd, err := proj.InsertSceneAfter(ch1, 99, "Epilogue")
		if err != nil {
			t.Fatalf("InsertSceneAfter clamped end failed: %v", err)
		}
		if clampedEnd.SceneInChap != 5 || clampedEnd.ID != ch1+"#s5" {
			t.Fatalf("expected clamped end scene 5, got %+v", clampedEnd)
		}

		// Markdown project leading and middle InsertSceneAfter keep prose aligned with SceneSheet titles.
		mdDir := filepath.Join(t.TempDir(), "md-book")
		mdProj, err := storage.InitProject(mdDir, "MD Book", "Author", core.ProseFormatMarkdown)
		if err != nil {
			t.Fatalf("InitProject markdown failed: %v", err)
		}
		mdCh1 := mdProj.Manifest.ChapterOrder[0]
		mdScenes, err := storage.ParseChapterContent(mdCh1, 1, "Opening.\n\n***\n\nClosing.", core.ProseFormatMarkdown)
		if err != nil {
			t.Fatalf("ParseChapterContent failed: %v", err)
		}
		if _, err := mdProj.SaveChapter(mdCh1, mdScenes); err != nil {
			t.Fatalf("SaveChapter markdown failed: %v", err)
		}
		if err := mdProj.SaveSceneSheets(mdCh1, []core.SceneSheet{
			{ID: mdCh1 + "#s1", ChapterID: mdCh1, SceneInChap: 1, Title: "Open"},
			{ID: mdCh1 + "#s2", ChapterID: mdCh1, SceneInChap: 2, Title: "Close"},
		}); err != nil {
			t.Fatalf("SaveSceneSheets markdown failed: %v", err)
		}
		if _, err := mdProj.InsertSceneAfter(mdCh1, 1, "Middle"); err != nil {
			t.Fatalf("InsertSceneAfter middle markdown failed: %v", err)
		}
		if _, err := mdProj.InsertSceneAfter(mdCh1, 0, "Lead"); err != nil {
			t.Fatalf("InsertSceneAfter leading markdown failed: %v", err)
		}
		mdReloaded, err := mdProj.LoadChapter(mdCh1, 1)
		if err != nil {
			t.Fatalf("LoadChapter markdown failed: %v", err)
		}
		wantTitles := []string{"Lead", "Open", "Middle", "Close"}
		wantPlains := []string{"", "Opening.", "", "Closing."}
		if len(mdReloaded.Scenes) != len(wantTitles) {
			t.Fatalf("expected %d markdown scenes, got %d", len(wantTitles), len(mdReloaded.Scenes))
		}
		for i := range wantTitles {
			sc := mdReloaded.Scenes[i]
			if sc.Title != wantTitles[i] || sc.PlainText != wantPlains[i] {
				t.Fatalf(
					"md scene %d = (%q, %q), want (%q, %q)",
					i+1,
					sc.Title,
					sc.PlainText,
					wantTitles[i],
					wantPlains[i],
				)
			}
		}

		// Corrupted SceneSheets file prevents partial chapter write on InsertSceneAfter.
		chBefore, err := os.ReadFile(mdProj.ChapterPath(mdCh1))
		if err != nil {
			t.Fatalf("read chapter before corrupt sheet: %v", err)
		}
		sheetPath := filepath.Join(mdDir, "scenes", mdCh1+".json")
		if err := os.WriteFile(sheetPath, []byte("{not valid json"), 0o600); err != nil {
			t.Fatalf("write corrupt sheet: %v", err)
		}
		if _, err := mdProj.InsertSceneAfter(mdCh1, 1, "ShouldFail"); err == nil {
			t.Fatal("expected error when scenes json is corrupted")
		}
		chAfter, err := os.ReadFile(mdProj.ChapterPath(mdCh1))
		if err != nil {
			t.Fatalf("read chapter after failed insert: %v", err)
		}
		if string(chAfter) != string(chBefore) {
			t.Fatalf("chapter file mutated despite corrupt SceneSheets: before=%q after=%q", chBefore, chAfter)
		}
	})

	t.Run("insert chapter after, rename chapter, rename scene, and error paths", func(t *testing.T) {
		t.Parallel()

		dir := filepath.Join(t.TempDir(), "rename-book")
		proj, err := storage.InitProject(dir, "Storm Book", "Author", core.ProseFormatNEOHTML)
		if err != nil {
			t.Fatalf("InitProject failed: %v", err)
		}
		ch1 := proj.Manifest.ChapterOrder[0]

		// Clearing an already-unset scene title does not create an empty scene sheet file.
		if err := proj.RenameScene(ch1, 1, ""); err != nil {
			t.Fatalf("RenameScene no-op clear failed: %v", err)
		}
		if _, err := os.Stat(filepath.Join(dir, "scenes", ch1+".json")); !os.IsNotExist(err) {
			t.Fatalf("expected no scene sheet file to be created on no-op clear, stat err=%v", err)
		}

		if _, err := proj.InsertSceneAfter(ch1, 1, "Initial Bridge"); err != nil {
			t.Fatalf("InsertSceneAfter failed: %v", err)
		}

		ch3, err := proj.CreateChapter("Chapter 3", "")
		if err != nil {
			t.Fatalf("CreateChapter failed: %v", err)
		}
		ch2, err := proj.InsertChapterAfter(ch1, "")
		if err != nil {
			t.Fatalf("InsertChapterAfter failed: %v", err)
		}
		ch4, err := proj.InsertChapterAfter("", "Appendix")
		if err != nil {
			t.Fatalf("InsertChapterAfter append failed: %v", err)
		}
		wantOrder := []string{ch1, ch2, ch3, ch4}
		if !slices.Equal(proj.Manifest.ChapterOrder, wantOrder) {
			t.Fatalf("ChapterOrder = %v, want %v", proj.Manifest.ChapterOrder, wantOrder)
		}
		if proj.Manifest.ChapterTitles[ch2] != "Chapter 2" {
			t.Fatalf("default title = %q, want %q", proj.Manifest.ChapterTitles[ch2], "Chapter 2")
		}
		if proj.Manifest.ChapterTitles[ch4] != "Appendix" {
			t.Fatalf("appended title = %q, want %q", proj.Manifest.ChapterTitles[ch4], "Appendix")
		}

		if err := proj.RenameChapter(ch2, "The Storm"); err != nil {
			t.Fatalf("RenameChapter failed: %v", err)
		}
		if err := proj.RenameScene(ch1, 2, "The Harbour Bridge"); err != nil {
			t.Fatalf("RenameScene failed: %v", err)
		}

		reopened, err := storage.OpenProject(dir)
		if err != nil {
			t.Fatalf("OpenProject failed: %v", err)
		}
		if reopened.Manifest.ChapterTitles[ch2] != "The Storm" {
			t.Fatalf("persisted chapter title = %q, want %q", reopened.Manifest.ChapterTitles[ch2], "The Storm")
		}
		reloadedCh1, err := reopened.LoadChapter(ch1, 1)
		if err != nil {
			t.Fatalf("LoadChapter failed: %v", err)
		}
		if len(reloadedCh1.Scenes) != 2 || reloadedCh1.Scenes[1].Title != "The Harbour Bridge" {
			t.Fatalf("persisted scene 2 = %+v, want title The Harbour Bridge", reloadedCh1.Scenes)
		}

		if err := reopened.RenameScene(ch1, 2, ""); err != nil {
			t.Fatalf("RenameScene clear title failed: %v", err)
		}
		clearedCh1, err := reopened.LoadChapter(ch1, 1)
		if err != nil {
			t.Fatalf("LoadChapter after clear failed: %v", err)
		}
		if clearedCh1.Scenes[1].Title != "" {
			t.Fatalf("expected cleared scene title, got %q", clearedCh1.Scenes[1].Title)
		}

		if err := reopened.RenameChapter(ch2, "   "); err == nil {
			t.Fatal("expected error when renaming chapter to whitespace-only title")
		}
		if _, err := reopened.InsertChapterAfter("ch-missing", "Ghost"); err == nil {
			t.Fatal("expected error for InsertChapterAfter unknown chapter ID")
		}
		if _, err := reopened.InsertSceneAfter("ch-missing", 1, "Ghost"); err == nil {
			t.Fatal("expected error for InsertSceneAfter unknown chapter ID")
		}
		if err := reopened.RenameChapter("ch-missing", "Ghost"); err == nil {
			t.Fatal("expected error for RenameChapter unknown chapter ID")
		}
		if err := reopened.RenameScene("ch-missing", 1, "Ghost"); err == nil {
			t.Fatal("expected error for RenameScene unknown chapter ID")
		}
		if err := reopened.RenameScene(ch1, 0, "Zero"); err == nil {
			t.Fatal("expected error for RenameScene sceneInChap=0")
		}
		if err := reopened.RenameScene(ch1, 3, "OutOfRange"); err == nil {
			t.Fatal("expected error for RenameScene out-of-range sceneInChap")
		}
	})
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
