package studio

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/darkliquid/novel/pkg/core"
)

func TestModalKeymapLeaderExpansionPromotionAndUnbind(t *testing.T) {
	t.Parallel()
	preset, err := ParseKeymapPreset("")
	if err != nil || preset != KeymapPresetModal {
		t.Fatalf("ParseKeymapPreset(\"\") = (%q, %v), want (%q, nil)", preset, err, KeymapPresetModal)
	}
	if _, err := ParseKeymapPreset("invalid"); err == nil {
		t.Fatalf("ParseKeymapPreset(\"invalid\") expected error")
	}

	km := NewKeyMapWithPreset(KeymapPresetModal, map[string][]string{
		"leader":          {","},
		"toggle_entities": {"E"},
		"toggle_lint":     {},
	})
	if km.LeaderKey != "," {
		t.Fatalf("LeaderKey = %q, want ,", km.LeaderKey)
	}
	if !km.MatchesDirect("toggle_entities", "E") {
		t.Fatalf("expected E to directly match toggle_entities")
	}
	if action, ok := km.MatchLeaderSequence([]string{",", "l", "z"}); !ok || action != "toggle_zen" {
		t.Fatalf("sequence , l z -> (%q, %v), want (toggle_zen, true)", action, ok)
	}
	if action, ok := km.MatchLeaderSequence([]string{",", ","}); !ok || action != "command_palette" {
		t.Fatalf("sequence , , -> (%q, %v), want (command_palette, true)", action, ok)
	}
	if !km.HasLeaderPrefix([]string{","}) || !km.HasLeaderPrefix([]string{",", "l"}) {
		t.Fatalf("expected HasLeaderPrefix true for [,] and [, l]")
	}
	if km.HasLeaderPrefix([]string{"space"}) {
		t.Fatalf("expected HasLeaderPrefix false for [space] after remapping leader to ,")
	}
	if len(km.BindingsFor("toggle_lint")) != 0 {
		t.Fatalf("toggle_lint bindings = %v, want empty", km.BindingsFor("toggle_lint"))
	}
	if got := km.DisplayShortcut("toggle_zen"); got != ", l z" {
		t.Fatalf("DisplayShortcut(toggle_zen) = %q, want %q", got, ", l z")
	}
	if got := km.DisplayShortcut("command_palette"); got != "Ctrl+P" {
		t.Fatalf("DisplayShortcut(command_palette) = %q, want %q", got, "Ctrl+P")
	}

	defaults := DefaultKeybindings()
	if len(defaults["toggle_entities"]) == 0 || defaults["toggle_entities"][0] != "<leader> l e" {
		t.Fatalf("DefaultKeybindings()[toggle_entities] = %v, want [<leader> l e]", defaults["toggle_entities"])
	}
	classicDefs := DefaultKeybindingsForPreset(KeymapPresetClassic)
	if len(classicDefs["toggle_entities"]) == 0 || classicDefs["toggle_entities"][0] != "e" {
		t.Fatalf("classic toggle_entities = %v, want [e]", classicDefs["toggle_entities"])
	}
}

func TestLegacyAliasClassicPresetAndRetiredHints(t *testing.T) {
	t.Parallel()
	km := NewKeyMapWithPreset(KeymapPresetModal, map[string][]string{
		"edit":     {"f9"},
		"new_item": {"<leader> n x"},
	})
	if !km.HasLegacyAliases || len(km.LegacyWarnings) < 2 {
		t.Fatalf(
			"expected legacy alias warnings, got HasLegacyAliases=%v Warnings=%v",
			km.HasLegacyAliases,
			km.LegacyWarnings,
		)
	}
	if !km.MatchesDirect("insert", "f9") {
		t.Fatalf("legacy alias 'edit' did not resolve to 'insert'")
	}
	if action, ok := km.MatchLeaderSequence([]string{"space", "n", "x"}); !ok || action != "new_scene" {
		t.Fatalf("legacy alias 'new_item' did not resolve to 'new_scene': (%q, %v)", action, ok)
	}

	hint, ok := km.RetiredClassicHint("e")
	if !ok || !strings.Contains(hint, "Space l e") || !strings.Contains(hint, ":entities") {
		t.Fatalf("RetiredClassicHint('e') = (%q, %v), want pointer to Space l e and :entities", hint, ok)
	}
	// Retired hint reflects remapped shortcut dynamically!
	editHint, ok := km.RetiredClassicHint("E")
	if !ok || !strings.Contains(editHint, "F9") {
		t.Fatalf("RetiredClassicHint('E') = (%q, %v), want pointer to remapped F9", editHint, ok)
	}

	// Explicitly binding "e" suppresses the retired hint.
	kmBound := NewKeyMapWithPreset(KeymapPresetModal, map[string][]string{
		"toggle_entities": {"e"},
	})
	if _, ok := kmBound.RetiredClassicHint("e"); ok {
		t.Fatalf("expected retired hint for 'e' to be suppressed when bound")
	}

	// Classic preset keeps flat single-key toggles active and suppresses retired hints.
	kmClassic := NewKeyMapWithPreset(KeymapPresetClassic, nil)
	if !kmClassic.MatchesDirect("toggle_entities", "e") || !kmClassic.MatchesDirect("insert", "E") {
		t.Fatalf("classic preset missing expected flat bindings")
	}
	if _, ok := kmClassic.RetiredClassicHint("e"); ok {
		t.Fatalf("classic preset should never emit retired hints")
	}
}

func TestFuzzyCommandPaletteScoringAndDynamicThemes(t *testing.T) {
	t.Parallel()
	km := NewKeyMapWithPreset(KeymapPresetModal, nil)
	extra := []PaletteEntry{{
		ActionID: "compare:snap-1",
		Category: "Snapshot",
		Title:    "Compare Snapshot: draft-1",
		Keywords: "baseline diff",
		Shortcut: ":compare draft-1",
	}}
	entries := BuildPaletteEntries(km, extra)

	// Empty query returns all entries in canonical order.
	all := FuzzyMatchPalette(entries, "")
	if len(all) != len(entries) {
		t.Fatalf("empty query returned %d entries, want %d", len(all), len(entries))
	}

	mZen := FuzzyMatchPalette(entries, "zen")
	if len(mZen) == 0 || mZen[0].ActionID != "toggle_zen" {
		t.Fatalf("FuzzyMatchPalette('zen') = %+v, want toggle_zen first", mZen)
	}
	if mZen[0].Shortcut != "Space l z" {
		t.Fatalf("toggle_zen shortcut = %q, want %q", mZen[0].Shortcut, "Space l z")
	}

	mTheme := FuzzyMatchPalette(entries, "nord")
	if len(mTheme) == 0 || mTheme[0].ActionID != "theme:nord" {
		t.Fatalf("FuzzyMatchPalette('nord') = %+v, want theme:nord first", mTheme)
	}

	mSnap := FuzzyMatchPalette(entries, "draft-1")
	if len(mSnap) == 0 || mSnap[0].ActionID != "compare:snap-1" {
		t.Fatalf("FuzzyMatchPalette('draft-1') = %+v, want compare:snap-1 first", mSnap)
	}

	// Verify Mode labels and renderers produce non-empty styled surfaces.
	if ModeNormal.Label() != "NORMAL" || ModeInsert.Label() != "INSERT" ||
		ModeReview.Label() != "REVIEW" || ModeCommand.Label() != "COMMAND" {
		t.Fatalf("unexpected StudioMode labels")
	}
	pal := newPalette(110, core.StudioThemeConfig{})
	wk := renderWhichKeyBar(pal, km, []string{"space"}, 110)
	if !strings.Contains(wk, "Layers") || !strings.Contains(wk, "Views") {
		t.Fatalf("renderWhichKeyBar missing expected groups:\n%s", wk)
	}
	card := renderCommandPalette(pal, mZen, 0, "Palette: zen", 110, 26)
	if !strings.Contains(card, "Command Palette") || !strings.Contains(card, "Palette: zen") {
		t.Fatalf("renderCommandPalette missing header or input:\n%s", card)
	}
}

func TestMigrateConfigFileBackupAndCollisionReport(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, ".novel.json")
	raw := `{"author":"Ada","studio":{"columnWidth":"120","keybindings":{"edit":["f9"],"jump":["ctrl+g"],"toggle_zen":["i"]}}}`
	if err := os.WriteFile(cfgPath, []byte(raw), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}

	// Dry-run does not modify disk or create .bak.
	dryRep, err := MigrateConfigFile(cfgPath, KeymapPresetModal, true)
	if err != nil {
		t.Fatalf("dry-run MigrateConfigFile: %v", err)
	}
	if !dryRep.Changed {
		t.Fatalf("expected dryRep.Changed=true")
	}
	if len(dryRep.Renamed) != 2 {
		t.Fatalf("dry-run Renamed = %+v, want 2", dryRep.Renamed)
	}
	if len(dryRep.Collisions) == 0 || dryRep.Collisions[0].ActionID != "toggle_zen" || dryRep.Collisions[0].Key != "i" {
		t.Fatalf("expected collision warning for toggle_zen binding 'i', got %+v", dryRep.Collisions)
	}
	if _, err := os.Stat(cfgPath + ".bak"); err == nil {
		t.Fatalf("dry-run should not write .bak file")
	}

	// Real write creates .bak and writes canonical IDs while preserving non-studio fields.
	rep, err := MigrateConfigFile(cfgPath, KeymapPresetModal, false)
	if err != nil {
		t.Fatalf("MigrateConfigFile: %v", err)
	}
	if rep.BackupPath != cfgPath+".bak" {
		t.Fatalf("BackupPath = %q, want %q", rep.BackupPath, cfgPath+".bak")
	}
	backupRaw, err := os.ReadFile(rep.BackupPath)
	if err != nil {
		t.Fatalf("missing backup file: %v", err)
	}
	if string(backupRaw) != raw {
		t.Fatalf("backup contents mismatch: got %q, want %q", string(backupRaw), raw)
	}

	updated, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatalf("read updated config: %v", err)
	}
	var parsed core.LocalConfig
	if err := json.Unmarshal(updated, &parsed); err != nil {
		t.Fatalf("unmarshal updated config: %v", err)
	}
	if parsed.Author != "Ada" || parsed.Studio.ColumnWidth != "120" {
		t.Fatalf("non-keybinding fields not preserved: %+v", parsed)
	}
	if parsed.Studio.KeymapPreset != KeymapPresetModal {
		t.Fatalf("KeymapPreset = %q, want %q", parsed.Studio.KeymapPreset, KeymapPresetModal)
	}
	if _, exists := parsed.Studio.Keybindings["edit"]; exists {
		t.Fatalf("legacy key 'edit' still present in migrated config")
	}
	if got := parsed.Studio.Keybindings["insert"]; len(got) != 1 || got[0] != "f9" {
		t.Fatalf("migrated insert = %v, want [f9]", got)
	}
	if got := parsed.Studio.Keybindings["command"]; len(got) != 1 || got[0] != "ctrl+g" {
		t.Fatalf("migrated command = %v, want [ctrl+g]", got)
	}
}

func TestLeaderHintsForPrefixDynamic(t *testing.T) {
	t.Parallel()
	// Default leader = space: root shows Views, Layers, Comments, New, Buffer, Palette.
	kmDefault := NewKeyMapWithPreset(KeymapPresetModal, nil)
	rootHints := kmDefault.LeaderHintsForPrefix([]string{"space"})
	foundGroups := make(map[string]LeaderHint, len(rootHints))
	for _, h := range rootHints {
		foundGroups[h.Key] = h
	}
	for _, key := range []string{"v", "l", "c", "n", "b"} {
		h, ok := foundGroups[key]
		if !ok || !h.IsGroup {
			t.Fatalf("expected group hint for %q under [space], got %+v", key, foundGroups)
		}
	}
	if h, ok := foundGroups["space"]; !ok || h.IsGroup {
		t.Fatalf("expected leaf hint for space->space palette, got %+v", h)
	}

	// Remap leader to ',' and promote toggle_entities to 'E' (removing it from <leader> l).
	kmCustom := NewKeyMapWithPreset(KeymapPresetModal, map[string][]string{
		"leader":          {","},
		"toggle_entities": {"E"},
	})
	if len(kmCustom.LeaderHintsForPrefix([]string{"space"})) != 0 {
		t.Fatalf("expected no hints under [space] after remapping leader to ','")
	}
	commaRoot := kmCustom.LeaderHintsForPrefix([]string{","})
	if len(commaRoot) == 0 {
		t.Fatalf("expected dynamic hints under [',']")
	}
	layerHints := kmCustom.LeaderHintsForPrefix([]string{",", "l"})
	for _, h := range layerHints {
		if h.Key == "e" {
			t.Fatalf("promoted toggle_entities should no longer appear under [, l], got %+v", layerHints)
		}
	}
	hasZen := false
	for _, h := range layerHints {
		if h.Key == "z" && !h.IsGroup {
			hasZen = true
		}
	}
	if !hasZen {
		t.Fatalf("expected 'z' (Zen) leaf hint under [, l], got %+v", layerHints)
	}
}
