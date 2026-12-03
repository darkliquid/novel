package commands

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/darkliquid/novel/pkg/core"
	"github.com/darkliquid/novel/pkg/storage"
	"github.com/darkliquid/novel/pkg/studio"
)

func resetStudioCLIFlags(t *testing.T) {
	t.Helper()
	origProject := flagProject
	origJSON := flagJSON
	origKeymap := studioKeymap
	origImagePreview := studioImagePreview
	origCompare := studioCompare
	origDiff := studioDiff
	origPreset := studioPreset
	origAgent := studioAgent
	origOutputFile := studioOutputFile
	origOnce := studioOnce
	origWidth := studioWidth
	origHeight := studioHeight
	origLayers := studioLayers
	origColWidth := studioColWidth
	origFollow := studioFollow
	origListPreset := studioKeysListPreset
	origExportPreset := studioKeysExportPreset
	origMigLocal := studioKeysMigrateLocal
	origMigGlobal := studioKeysMigrateGlobal
	origMigDry := studioKeysMigrateDryRun
	origMigPreset := studioKeysMigratePreset
	origMigFile := studioKeysMigrateFile

	t.Cleanup(func() {
		flagProject = origProject
		flagJSON = origJSON
		studioKeymap = origKeymap
		studioImagePreview = origImagePreview
		studioCompare = origCompare
		studioDiff = origDiff
		studioPreset = origPreset
		studioAgent = origAgent
		studioOutputFile = origOutputFile
		studioOnce = origOnce
		studioWidth = origWidth
		studioHeight = origHeight
		studioLayers = origLayers
		studioColWidth = origColWidth
		studioFollow = origFollow
		studioKeysListPreset = origListPreset
		studioKeysExportPreset = origExportPreset
		studioKeysMigrateLocal = origMigLocal
		studioKeysMigrateGlobal = origMigGlobal
		studioKeysMigrateDryRun = origMigDry
		studioKeysMigratePreset = origMigPreset
		studioKeysMigrateFile = origMigFile
	})

	flagProject = "."
	flagJSON = false
	studioKeymap = ""
	studioImagePreview = ""
	studioCompare = ""
	studioDiff = false
	studioPreset = studio.PresetWritersRoom
	studioAgent = studio.DefaultAgentKind
	studioOutputFile = ""
	studioOnce = false
	studioWidth = 100
	studioHeight = 32
	studioLayers = "entities,comments"
	studioColWidth = "80"
	studioFollow = true
	studioKeysListPreset = ""
	studioKeysExportPreset = studio.KeymapPresetModal
	studioKeysMigrateLocal = false
	studioKeysMigrateGlobal = false
	studioKeysMigrateDryRun = false
	studioKeysMigratePreset = ""
	studioKeysMigrateFile = ""
}

func TestStudioKeysListTableJSONAndOutsideProject(t *testing.T) {
	resetStudioCLIFlags(t)

	// Isolate from real user/system configs on the host machine.
	emptyCfgDir := t.TempDir()
	t.Setenv("NOVEL_USER_CONFIG", filepath.Join(emptyCfgDir, "user.json"))
	t.Setenv("NOVEL_SYSTEM_CONFIG", filepath.Join(emptyCfgDir, "system.json"))
	t.Setenv("NOVEL_PROJECT", "")

	// 1. Outside any project directory: should fall back cleanly to layered config defaults.
	outsideDir := t.TempDir()
	flagProject = outsideDir
	var out bytes.Buffer
	if err := runStudioKeysList(&out); err != nil {
		t.Fatalf("runStudioKeysList outside project failed: %v", err)
	}
	table := out.String()
	wantTable := []string{
		"Preset: modal",
		"ACTION",
		"BINDINGS",
		"SOURCE",
		"COMMAND",
		"DESCRIPTION",
		"Space l e",
		"default",
	}
	for _, want := range wantTable {
		if !strings.Contains(table, want) {
			t.Fatalf("expected %q in studio keys list table:\n%s", want, table)
		}
	}

	// 2. Inside a project with custom overrides, explicit unbind, and legacy alias.
	projDir := filepath.Join(t.TempDir(), "keys-novel")
	proj, err := storage.InitProject(projDir, "Keys Test", "Author", core.ProseFormatNEOHTML)
	if err != nil {
		t.Fatal(err)
	}
	cfgContent := `{
  "studio": {
    "keymapPreset": "modal",
    "keybindings": {
      "leader": [","],
      "toggle_entities": ["E"],
      "toggle_lint": []
    }
  }
}`
	if err := os.WriteFile(storage.ProjectConfigPath(proj.Root), []byte(cfgContent), 0o600); err != nil {
		t.Fatal(err)
	}
	flagProject = proj.Root

	out.Reset()
	if err := runStudioKeysList(&out); err != nil {
		t.Fatalf("runStudioKeysList inside project failed: %v", err)
	}
	projTable := out.String()
	for _, want := range []string{"Leader: ,", "override", "unbound", ", l z"} {
		if !strings.Contains(projTable, want) {
			t.Fatalf("expected %q in project studio keys table:\n%s", want, projTable)
		}
	}

	// 3. JSON output reflects preset, leader, and action metadata accurately.
	flagJSON = true
	out.Reset()
	if err := runStudioKeysList(&out); err != nil {
		t.Fatalf("runStudioKeysList --json failed: %v", err)
	}
	var parsed studioKeysListJSON
	if err := json.Unmarshal(out.Bytes(), &parsed); err != nil {
		t.Fatalf("unmarshal studio keys list JSON: %v\n%s", err, out.String())
	}
	if parsed.Preset != studio.KeymapPresetModal || parsed.Leader != "," || len(parsed.Actions) == 0 {
		t.Fatalf(
			"unexpected JSON header: preset=%q leader=%q actions=%d",
			parsed.Preset,
			parsed.Leader,
			len(parsed.Actions),
		)
	}
	var foundEnt, foundLint bool
	for _, act := range parsed.Actions {
		switch act.ID {
		case "toggle_entities":
			foundEnt = true
			if !act.Overridden || act.Display != "E" || act.Command != ":entities" {
				t.Fatalf("unexpected toggle_entities entry: %+v", act)
			}
		case "toggle_lint":
			foundLint = true
			if !act.Overridden || len(act.Bindings) != 0 {
				t.Fatalf("unexpected toggle_lint entry: %+v", act)
			}
		}
	}
	if !foundEnt || !foundLint {
		t.Fatalf("missing expected actions in JSON output (foundEnt=%v foundLint=%v)", foundEnt, foundLint)
	}

	// 4. --preset classic override and invalid preset rejection.
	studioKeysListPreset = studio.KeymapPresetClassic
	out.Reset()
	if err := runStudioKeysList(&out); err != nil {
		t.Fatalf("runStudioKeysList --preset classic failed: %v", err)
	}
	var classicParsed studioKeysListJSON
	if err := json.Unmarshal(out.Bytes(), &classicParsed); err != nil {
		t.Fatal(err)
	}
	if classicParsed.Preset != studio.KeymapPresetClassic {
		t.Fatalf("expected classic preset, got %q", classicParsed.Preset)
	}

	studioKeysListPreset = "bogus"
	if err := runStudioKeysList(&out); err == nil {
		t.Fatalf("expected error for invalid --preset on keys list")
	}
}

func TestStudioKeysExportModalClassicAndInvalid(t *testing.T) {
	resetStudioCLIFlags(t)

	for _, tc := range []struct {
		preset     string
		wantEntity string
	}{
		{preset: studio.KeymapPresetModal, wantEntity: "<leader> l e"},
		{preset: studio.KeymapPresetClassic, wantEntity: "e"},
	} {
		studioKeysExportPreset = tc.preset
		var out bytes.Buffer
		if err := runStudioKeysExport(&out); err != nil {
			t.Fatalf("runStudioKeysExport(%q) failed: %v", tc.preset, err)
		}
		if tc.preset == studio.KeymapPresetModal && !strings.Contains(out.String(), `"<leader> l e"`) {
			t.Fatalf("expected unescaped <leader> placeholder in export JSON:\n%s", out.String())
		}
		var parsed studioKeysExportJSON
		if err := json.Unmarshal(out.Bytes(), &parsed); err != nil {
			t.Fatalf("unmarshal export JSON (%s): %v", tc.preset, err)
		}
		if parsed.Studio.KeymapPreset != tc.preset {
			t.Fatalf("export preset = %q, want %q", parsed.Studio.KeymapPreset, tc.preset)
		}
		got := parsed.Studio.Keybindings["toggle_entities"]
		if len(got) == 0 || got[0] != tc.wantEntity {
			t.Fatalf("export(%s) toggle_entities = %v, want [%s]", tc.preset, got, tc.wantEntity)
		}
	}

	studioKeysExportPreset = "unknown"
	var out bytes.Buffer
	if err := runStudioKeysExport(&out); err == nil {
		t.Fatalf("expected error for invalid --preset on keys export")
	}
}

func TestStudioKeysMigrateDryRunWriteBackupAndJSON(t *testing.T) {
	resetStudioCLIFlags(t)

	dir := t.TempDir()
	cfgPath := filepath.Join(dir, ".novel.json")
	origJSON := `{
  "author": "Clara",
  "customSibling": true,
  "studio": {
    "keybindings": {
      "edit": ["f9"],
      "jump": ["ctrl+g"],
      "toggle_entities": ["j"]
    }
  }
}
`
	if err := os.WriteFile(cfgPath, []byte(origJSON), 0o600); err != nil {
		t.Fatal(err)
	}

	// 1. Dry-run should report renames and collisions without touching disk or creating .bak.
	studioKeysMigrateFile = cfgPath
	studioKeysMigrateDryRun = true
	studioKeysMigratePreset = studio.KeymapPresetModal
	var out bytes.Buffer
	if err := runStudioKeysMigrate(&out); err != nil {
		t.Fatalf("dry-run migrate failed: %v", err)
	}
	dryText := out.String()
	wantDry := []string{
		"Dry-run",
		"edit -> insert",
		"jump -> command",
		"toggle_entities (j) conflicts with down",
	}
	for _, want := range wantDry {
		if !strings.Contains(dryText, want) {
			t.Fatalf("expected %q in dry-run migrate output:\n%s", want, dryText)
		}
	}
	if _, err := os.Stat(cfgPath + ".bak"); !os.IsNotExist(err) {
		t.Fatalf("dry-run should not create backup file")
	}
	afterDry, _ := os.ReadFile(cfgPath)
	if string(afterDry) != origJSON {
		t.Fatalf("dry-run modified config file on disk")
	}

	// 2. Real migration writes updated file and .bak backup.
	studioKeysMigrateDryRun = false
	out.Reset()
	if err := runStudioKeysMigrate(&out); err != nil {
		t.Fatalf("real migrate failed: %v", err)
	}
	realText := out.String()
	wantReal := []string{
		"Migrated",
		"Backup:",
		cfgPath + ".bak",
		"edit -> insert",
		"toggle_entities (j) conflicts with down",
	}
	for _, want := range wantReal {
		if !strings.Contains(realText, want) {
			t.Fatalf("expected %q in migrate output:\n%s", want, realText)
		}
	}
	bakData, err := os.ReadFile(cfgPath + ".bak")
	if err != nil {
		t.Fatalf("expected backup file %s: %v", cfgPath+".bak", err)
	}
	if string(bakData) != origJSON {
		t.Fatalf("backup content mismatch")
	}
	migratedRaw, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	var root map[string]any
	if err := json.Unmarshal(migratedRaw, &root); err != nil {
		t.Fatal(err)
	}
	if root["author"] != "Clara" || root["customSibling"] != true {
		t.Fatalf("expected unknown/sibling keys preserved, got %+v", root)
	}
	studioObj, _ := root["studio"].(map[string]any)
	if studioObj["keymapPreset"] != studio.KeymapPresetModal {
		t.Fatalf("expected keymapPreset=modal, got %+v", studioObj)
	}
	kbObj, _ := studioObj["keybindings"].(map[string]any)
	if _, hasLegacy := kbObj["edit"]; hasLegacy {
		t.Fatalf("expected legacy 'edit' removed after migration: %+v", kbObj)
	}
	if _, hasCanonical := kbObj["insert"]; !hasCanonical {
		t.Fatalf("expected canonical 'insert' present after migration: %+v", kbObj)
	}

	// 3. Re-running with --json reports changed=false and still reports modal collision.
	flagJSON = true
	out.Reset()
	if err := runStudioKeysMigrate(&out); err != nil {
		t.Fatalf("re-run migrate --json failed: %v", err)
	}
	var rep studio.MigrationReport
	if err := json.Unmarshal(out.Bytes(), &rep); err != nil {
		t.Fatalf("unmarshal migrate JSON: %v", err)
	}
	if rep.Changed || rep.Preset != studio.KeymapPresetModal || len(rep.Collisions) != 1 {
		t.Fatalf("unexpected idempotent migrate JSON report: %+v", rep)
	}

	// 4. Error handling for conflicting flags and invalid preset.
	studioKeysMigrateLocal = true
	studioKeysMigrateGlobal = true
	if err := runStudioKeysMigrate(&out); err == nil {
		t.Fatalf("expected error when combining --local and --global")
	}
	studioKeysMigrateLocal = false
	studioKeysMigrateGlobal = false
	studioKeysMigratePreset = "invalid"
	if err := runStudioKeysMigrate(&out); err == nil {
		t.Fatalf("expected error for invalid migrate --preset")
	}
}

func TestStudioKeysMigrateCobraFlagsNoProjectShadowing(t *testing.T) {
	resetStudioCLIFlags(t)

	projDir := filepath.Join(t.TempDir(), "cobra-migrate-novel")
	proj, err := storage.InitProject(projDir, "Cobra Migrate", "Author", core.ProseFormatNEOHTML)
	if err != nil {
		t.Fatal(err)
	}
	projCfgPath := storage.ProjectConfigPath(proj.Root)
	projCfg := `{
  "studio": {
    "keybindings": {
      "edit": ["f9"]
    }
  }
}
`
	if err := os.WriteFile(projCfgPath, []byte(projCfg), 0o600); err != nil {
		t.Fatal(err)
	}

	globalCfgPath := filepath.Join(t.TempDir(), "global-config.json")
	globalCfg := `{
  "studio": {
    "keybindings": {
      "jump": ["ctrl+g"]
    }
  }
}
`
	if err := os.WriteFile(globalCfgPath, []byte(globalCfg), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("NOVEL_USER_CONFIG", globalCfgPath)
	t.Setenv("NOVEL_PROJECT", "")

	var out, errBuf bytes.Buffer
	rootCmd.SetOut(&out)
	rootCmd.SetErr(&errBuf)
	t.Cleanup(func() {
		rootCmd.SetArgs(nil)
		rootCmd.SetOut(nil)
		rootCmd.SetErr(nil)
	})

	// 1. novel -p <dir> studio keys migrate --local --dry-run parses -p without shadowing.
	rootCmd.SetArgs([]string{"-p", proj.Root, "studio", "keys", "migrate", "--local", "--dry-run"})
	if err := rootCmd.Execute(); err != nil {
		t.Fatalf("rootCmd execute (-p <dir> studio keys migrate --local --dry-run) failed: %v\nstderr=%s",
			err, errBuf.String())
	}
	localOut := out.String()
	for _, want := range []string{"Dry-run", projCfgPath, "edit -> insert"} {
		if !strings.Contains(localOut, want) {
			t.Fatalf("expected %q in --local dry-run output:\n%s", want, localOut)
		}
	}

	// 2. novel studio keys migrate --global --dry-run targets NOVEL_USER_CONFIG.
	studioKeysMigrateLocal = false
	studioKeysMigrateGlobal = false
	studioKeysMigrateDryRun = false
	flagProject = "."
	out.Reset()
	errBuf.Reset()
	rootCmd.SetArgs([]string{"studio", "keys", "migrate", "--global", "--dry-run"})
	if err := rootCmd.Execute(); err != nil {
		t.Fatalf("rootCmd execute (studio keys migrate --global --dry-run) failed: %v\nstderr=%s",
			err, errBuf.String())
	}
	globalOut := out.String()
	for _, want := range []string{"Dry-run", globalCfgPath, "jump -> command"} {
		if !strings.Contains(globalOut, want) {
			t.Fatalf("expected %q in --global dry-run output:\n%s", want, globalOut)
		}
	}
}

func TestStudioKeymapFlagValidationAndOnceRender(t *testing.T) {
	resetStudioCLIFlags(t)

	// Invalid --keymap should return a clean CLI error before launching.
	studioKeymap = "invalid-preset"
	studioOnce = true
	var out bytes.Buffer
	studioCmd.SetOut(&out)
	t.Cleanup(func() { studioCmd.SetOut(nil) })
	err := studioCmd.RunE(studioCmd, []string{"manuscript"})
	if err == nil || !strings.Contains(err.Error(), "invalid keymap preset") {
		t.Fatalf("expected invalid keymap preset error, got %v", err)
	}

	// Valid --keymap classic with --once should render cleanly without error.
	projDir := filepath.Join(t.TempDir(), "keymap-once-novel")
	proj, err := storage.InitProject(projDir, "Keymap Once", "Author", core.ProseFormatNEOHTML)
	if err != nil {
		t.Fatal(err)
	}
	flagProject = proj.Root
	studioKeymap = studio.KeymapPresetClassic
	studioOnce = true
	studioWidth = 130
	studioHeight = 30
	out.Reset()
	if err := studioCmd.RunE(studioCmd, []string{"manuscript"}); err != nil {
		t.Fatalf("studio --keymap classic --once failed: %v", err)
	}
	if !strings.Contains(out.String(), "Keymap Once") {
		t.Fatalf("expected rendered studio frame to include project title")
	}
}

func TestStudioKeysMigratePreservesClassicPresetWhenOmittedAndRejectsFileConflicts(t *testing.T) {
	resetStudioCLIFlags(t)

	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "classic-config.json")
	origJSON := `{
  "studio": {
    "keymapPreset": "classic",
    "keybindings": {
      "edit": ["f9"],
      "jump": ["ctrl+g"]
    }
  }
}
`
	if err := os.WriteFile(cfgPath, []byte(origJSON), 0o600); err != nil {
		t.Fatal(err)
	}

	var out, errBuf bytes.Buffer
	rootCmd.SetOut(&out)
	rootCmd.SetErr(&errBuf)
	t.Cleanup(func() {
		rootCmd.SetArgs(nil)
		rootCmd.SetOut(nil)
		rootCmd.SetErr(nil)
	})

	// Omitting --preset preserves existing "classic" preset while renaming legacy action IDs.
	rootCmd.SetArgs([]string{"studio", "keys", "migrate", "--file", cfgPath})
	if err := rootCmd.Execute(); err != nil {
		t.Fatalf("studio keys migrate --file failed: %v\nstderr=%s", err, errBuf.String())
	}
	migratedRaw, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	var root map[string]any
	if err := json.Unmarshal(migratedRaw, &root); err != nil {
		t.Fatal(err)
	}
	studioObj, _ := root["studio"].(map[string]any)
	if studioObj["keymapPreset"] != studio.KeymapPresetClassic {
		t.Fatalf("expected keymapPreset=%q preserved when --preset omitted, got %+v",
			studio.KeymapPresetClassic, studioObj)
	}
	kbObj, _ := studioObj["keybindings"].(map[string]any)
	if _, hasLegacy := kbObj["edit"]; hasLegacy {
		t.Fatalf("expected legacy 'edit' removed after migration: %+v", kbObj)
	}
	if _, hasInsert := kbObj["insert"]; !hasInsert {
		t.Fatalf("expected canonical 'insert' present after migration: %+v", kbObj)
	}
	if _, hasCommand := kbObj["command"]; !hasCommand {
		t.Fatalf("expected canonical 'command' present after migration: %+v", kbObj)
	}

	// Combining --file with --local or --global must be rejected.
	resetStudioCLIFlags(t)
	studioKeysMigrateFile = cfgPath
	studioKeysMigrateLocal = true
	if _, err := resolveStudioMigrateTarget(); err == nil {
		t.Fatal("expected error when combining --file and --local")
	}
	studioKeysMigrateLocal = false
	studioKeysMigrateGlobal = true
	if _, err := resolveStudioMigrateTarget(); err == nil {
		t.Fatal("expected error when combining --file and --global")
	}
}

func TestStudioReferenceCompareDiffAndRewriteLayoutCLI(t *testing.T) {
	resetStudioCLIFlags(t)

	projDir := filepath.Join(t.TempDir(), "rewrite-cli-novel")
	proj, err := storage.InitProject(projDir, "Rewrite CLI Novel", "Author", core.ProseFormatNEOHTML)
	if err != nil {
		t.Fatal(err)
	}
	chID := proj.Manifest.ChapterOrder[0]
	if _, err := proj.SaveChapter(chID, []core.Scene{
		{
			ID:          chID + ":s1",
			ChapterID:   chID,
			SceneInChap: 1,
			Title:       "Opening",
			Paragraphs: []core.Paragraph{
				{
					Index:     0,
					HTML:      "<p>The rain fell across the harbor lanterns.</p>",
					PlainText: "The rain fell across the harbor lanterns.",
				},
			},
		},
	}); err != nil {
		t.Fatal(err)
	}

	t.Setenv("NOVEL_PROJECT", "")
	var out, errBuf bytes.Buffer
	rootCmd.SetOut(&out)
	rootCmd.SetErr(&errBuf)
	t.Cleanup(func() {
		rootCmd.SetArgs(nil)
		rootCmd.SetOut(nil)
		rootCmd.SetErr(nil)
	})

	// 1. Dual-pane split view via --compare auto --diff.
	rootCmd.SetArgs([]string{
		"studio", "manuscript", "--compare", "auto", "--diff",
		"--once", "--width", "130", "--height", "36", "-p", proj.Root,
	})
	if err := rootCmd.Execute(); err != nil {
		t.Fatalf("studio manuscript --compare auto --diff --once failed: %v\nstderr=%s", err, errBuf.String())
	}
	splitOut := out.String()
	for _, want := range []string{"[split]", "1·Prose", "2·Feedback", "3·Context", "[DIFF]", "harbor lanterns"} {
		if !strings.Contains(splitOut, want) {
			t.Fatalf("expected %q in split manuscript --once frame:\n%s", want, splitOut)
		}
	}

	// 2. Standalone Reference Pane via `novel studio reference --compare auto --diff`.
	resetStudioCLIFlags(t)
	out.Reset()
	errBuf.Reset()
	rootCmd.SetArgs([]string{
		"studio", "reference", "--compare", "auto", "--diff",
		"--once", "--width", "100", "--height", "32", "-p", proj.Root,
	})
	if err := rootCmd.Execute(); err != nil {
		t.Fatalf("studio reference --compare auto --diff --once failed: %v\nstderr=%s", err, errBuf.String())
	}
	refOut := out.String()
	for _, want := range []string{"6:Ref", "1·Prose", "2·Feedback", "3·Context", "[DIFF]", "harbor", "lanterns"} {
		if !strings.Contains(refOut, want) {
			t.Fatalf("expected %q in standalone reference --once frame:\n%s", want, refOut)
		}
	}

	// 3. Rewrite layout preset via `novel studio layout tmux --preset rewrite`.
	resetStudioCLIFlags(t)
	out.Reset()
	errBuf.Reset()
	rootCmd.SetArgs([]string{"studio", "layout", "tmux", "--preset", "rewrite", "-p", proj.Root})
	if err := rootCmd.Execute(); err != nil {
		t.Fatalf("studio layout tmux --preset rewrite failed: %v\nstderr=%s", err, errBuf.String())
	}
	layoutOut := out.String()
	for _, want := range []string{
		"#!/usr/bin/env bash",
		`studio reference --compare auto -p`,
		`studio manuscript -p`,
		`tmux select-pane -t "$REF_PANE" -T "reference"`,
		`tmux select-pane -t "$MS_PANE" -T "manuscript"`,
	} {
		if !strings.Contains(layoutOut, want) {
			t.Fatalf("expected %q in tmux rewrite layout output:\n%s", want, layoutOut)
		}
	}
}

func TestStudioImagePreviewFlagValidation(t *testing.T) {
	resetStudioCLIFlags(t)

	projDir := filepath.Join(t.TempDir(), "img-preview-cli-novel")
	proj, err := storage.InitProject(projDir, "Image Preview CLI", "Author", core.ProseFormatNEOHTML)
	if err != nil {
		t.Fatal(err)
	}
	flagProject = proj.Root
	studioOnce = true
	var out bytes.Buffer
	studioCmd.SetOut(&out)
	t.Cleanup(func() { studioCmd.SetOut(nil) })

	for _, valid := range []string{"auto", "kitty", "halfblock", "off"} {
		studioImagePreview = valid
		out.Reset()
		if err := studioCmd.RunE(studioCmd, []string{"manuscript"}); err != nil {
			t.Fatalf("studio --image-preview %s --once failed: %v", valid, err)
		}
	}

	studioImagePreview = "sixel-bogus"
	err = studioCmd.RunE(studioCmd, []string{"manuscript"})
	if err == nil || !strings.Contains(err.Error(), "invalid image preview mode") {
		t.Fatalf("expected invalid image preview mode error, got %v", err)
	}
}
