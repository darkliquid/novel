package studio

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	lipgloss "charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/darkliquid/novel/pkg/bible"
	"github.com/darkliquid/novel/pkg/core"
	"github.com/darkliquid/novel/pkg/storage"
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

func TestClassicPresetSpaceNoCollisionAndHelpLabels(t *testing.T) {
	t.Parallel()
	kmClassic := NewKeyMapWithPreset(KeymapPresetClassic, nil)
	if kmClassic.LeaderKey != "" {
		t.Fatalf("classic LeaderKey = %q, want empty", kmClassic.LeaderKey)
	}
	if kmClassic.Leader.Enabled() {
		t.Fatalf("expected classic Leader binding disabled by default")
	}
	if kmClassic.MatchesDirect("leader", "space") {
		t.Fatalf("classic leader must not claim space")
	}
	if !kmClassic.MatchesDirect("page_down", "space") {
		t.Fatalf("classic page_down should retain space")
	}
	if got := kmClassic.Edit.Help().Key; got != "E/C-e" {
		t.Fatalf("classic Edit.Help().Key = %q, want E/C-e", got)
	}
	if got := kmClassic.FilterBible.Help().Key; got != "F" {
		t.Fatalf("classic FilterBible.Help().Key = %q, want F", got)
	}

	// Explicit leader override in classic still works when requested.
	kmClassicLeader := NewKeyMapWithPreset(KeymapPresetClassic, map[string][]string{
		"leader": {","},
	})
	if kmClassicLeader.LeaderKey != "," || !kmClassicLeader.MatchesDirect("leader", ",") {
		t.Fatalf("expected explicit classic leader ',' to activate")
	}
}

func TestModalHelpKeyUpdatesAndKeyAliasNormalization(t *testing.T) {
	t.Parallel()
	kmDefault := NewKeyMapWithPreset(KeymapPresetModal, nil)
	if got := kmDefault.NextScene.Help().Key; got != "]/[" {
		t.Fatalf("modal NextScene.Help().Key = %q, want ]/[", got)
	}

	km := NewKeyMapWithPreset(KeymapPresetModal, map[string][]string{
		"leader":        {","},
		"insert":        {"f9"},
		"quit":          {"Q"},
		"inspect":       {"return"},
		"editor_cancel": {"escape"},
		"page_down":     {"pgdn"},
		"back_note":     {"bksp"},
		"clear_tag":     {"del"},
	})
	if got := km.Leader.Help().Key; got != "," {
		t.Fatalf("overridden modal Leader.Help().Key = %q, want ,", got)
	}
	if got := km.Edit.Help().Key; got != "f9" {
		t.Fatalf("overridden modal Edit.Help().Key = %q, want f9", got)
	}
	if got := km.Quit.Help().Key; got != "Q" {
		t.Fatalf("overridden modal Quit.Help().Key = %q, want Q", got)
	}
	if !km.MatchesDirect("inspect", "enter") ||
		!km.MatchesDirect("editor_cancel", "esc") ||
		!km.MatchesDirect("page_down", "pgdown") ||
		!km.MatchesDirect("back_note", "backspace") ||
		!km.MatchesDirect("clear_tag", "delete") {
		t.Fatalf("expected key aliases return/escape/pgdn/bksp/del to normalize cleanly")
	}
}

func TestMigrateConfigFilePreservesUnknownKeysAndIsIdempotent(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, ".novel.json")
	raw := `{"$schema":"https://novel.dev/schema.json","customRoot":{"keep":true},` +
		`"studio":{"columnWidth":"120","customStudioFlag":42,"keybindings":{"edit":["f9"]}}}`
	if err := os.WriteFile(cfgPath, []byte(raw), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}

	rep, err := MigrateConfigFile(cfgPath, KeymapPresetModal, false)
	if err != nil {
		t.Fatalf("first MigrateConfigFile: %v", err)
	}
	if !rep.Changed || rep.BackupPath != cfgPath+".bak" {
		t.Fatalf("unexpected first migration report: %+v", rep)
	}

	updatedBytes, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatalf("read updated config: %v", err)
	}
	var root map[string]json.RawMessage
	if err := json.Unmarshal(updatedBytes, &root); err != nil {
		t.Fatalf("unmarshal root: %v", err)
	}
	if string(root["$schema"]) != `"https://novel.dev/schema.json"` {
		t.Fatalf("$schema not preserved: %s", string(root["$schema"]))
	}
	if string(root["customRoot"]) == "" {
		t.Fatalf("customRoot not preserved:\n%s", string(updatedBytes))
	}
	var studioMap map[string]json.RawMessage
	if err := json.Unmarshal(root["studio"], &studioMap); err != nil {
		t.Fatalf("unmarshal studio map: %v", err)
	}
	if string(studioMap["customStudioFlag"]) != "42" {
		t.Fatalf("studio.customStudioFlag not preserved: %s", string(studioMap["customStudioFlag"]))
	}

	// Second run on the already-migrated config must be a no-op.
	rep2, err := MigrateConfigFile(cfgPath, KeymapPresetModal, false)
	if err != nil {
		t.Fatalf("second MigrateConfigFile: %v", err)
	}
	if rep2.Changed || rep2.BackupPath != "" {
		t.Fatalf("expected idempotent second run, got %+v", rep2)
	}
}

func TestMigrateCollisionRemappedLeaderAndViewLocalScoping(t *testing.T) {
	t.Parallel()
	_, rep := MigrateStudioKeybindings(core.StudioConfig{
		Keybindings: map[string][]string{
			"leader":       {","},
			"page_down":    {"space"},
			"toggle_zen":   {",", ","},
			"filter_bible": {"/"},
			"tag_slow":     {"q"},
			"editor_save":  {"i"},
		},
	}, KeymapPresetModal)

	if len(rep.Collisions) != 1 {
		t.Fatalf("Collisions = %+v, want exactly 1 deduplicated collision for toggle_zen ','", rep.Collisions)
	}
	c := rep.Collisions[0]
	if c.ActionID != "toggle_zen" || c.Key != "," || c.ConflictsWith != "leader" {
		t.Fatalf("unexpected collision: %+v", c)
	}
}

func TestPrefixVsLeafAndShadowedSequenceCleanup(t *testing.T) {
	t.Parallel()

	// Exact duplicate override shadows default sequence and strips it from rawByAction.
	kmExact := NewKeyMapWithPreset(KeymapPresetModal, map[string][]string{
		"toggle_zen": {"<leader> l e"},
	})
	if action, ok := kmExact.MatchLeaderSequence([]string{"space", "l", "e"}); !ok || action != "toggle_zen" {
		t.Fatalf("space l e -> (%q, %v), want (toggle_zen, true)", action, ok)
	}
	if got := kmExact.DisplayShortcut("toggle_entities"); got != "" {
		t.Fatalf("shadowed toggle_entities DisplayShortcut = %q, want empty", got)
	}

	// Leaf override at <leader> l prunes default <leader> l * subtree.
	kmLeaf := NewKeyMapWithPreset(KeymapPresetModal, map[string][]string{
		"toggle_zen": {"<leader> l"},
	})
	if action, ok := kmLeaf.MatchLeaderSequence([]string{"space", "l"}); !ok || action != "toggle_zen" {
		t.Fatalf("space l -> (%q, %v), want (toggle_zen, true)", action, ok)
	}
	if kmLeaf.HasLeaderPrefix([]string{"space", "l"}) {
		t.Fatalf("HasLeaderPrefix([space l]) must be false when [space l] is a leaf")
	}
	if _, ok := kmLeaf.MatchLeaderSequence([]string{"space", "l", "e"}); ok {
		t.Fatalf("pruned descendant space l e should not match")
	}
	if got := kmLeaf.DisplayShortcut("toggle_entities"); got != "" {
		t.Fatalf("pruned toggle_entities DisplayShortcut = %q, want empty", got)
	}

	// Deeper override at <leader> <leader> z prunes default leaf <leader> <leader> on command_palette.
	kmDeep := NewKeyMapWithPreset(KeymapPresetModal, map[string][]string{
		"toggle_zen": {"<leader> <leader> z"},
	})
	if _, ok := kmDeep.MatchLeaderSequence([]string{"space", "space"}); ok {
		t.Fatalf("pruned leaf space space should not match when deeper sequence exists")
	}
	if !kmDeep.HasLeaderPrefix([]string{"space", "space"}) {
		t.Fatalf("HasLeaderPrefix([space space]) should be true")
	}
	if action, ok := kmDeep.MatchLeaderSequence([]string{"space", "space", "z"}); !ok || action != "toggle_zen" {
		t.Fatalf("space space z -> (%q, %v), want (toggle_zen, true)", action, ok)
	}
	if got := kmDeep.BindingsFor("command_palette"); len(got) != 1 || got[0] != "ctrl+p" {
		t.Fatalf("command_palette bindings = %v, want only [ctrl+p]", got)
	}
}

func TestRenderCommandPaletteExactHeightShortTerminal(t *testing.T) {
	t.Parallel()
	km := NewKeyMapWithPreset(KeymapPresetModal, nil)
	entries := BuildPaletteEntries(km, nil)
	pal := newPalette(80, core.StudioThemeConfig{})

	out := renderCommandPalette(pal, entries, 0, "Palette: █", 80, 12)
	lines := strings.Split(out, "\n")
	if len(lines) != 12 {
		t.Fatalf("renderCommandPalette height=12 produced %d lines, want 12", len(lines))
	}
}

func makeMinimalRenderSnapshot() *DataSnapshot {
	return &DataSnapshot{
		TotalWords:   18,
		ChapterCount: 1,
		Scenes: []SceneViewData{
			{
				ChapterID:     "ch-1",
				ChapterNum:    1,
				ChapterTitle:  "Clockwork Dawn",
				TotalChapters: 1,
				ScenesInChap:  1,
				ChapterWords:  18,
				ActNum:        1,
				ActTotal:      1,
				ActName:       "Act I",
				ActSceneIdx:   1,
				ActSceneTotal: 1,
				Scene: core.Scene{
					ID:          "ch-1#s1",
					ChapterID:   "ch-1",
					ChapterNum:  1,
					SceneInChap: 1,
					GlobalNum:   1,
					Title:       "Arrival",
					WordCount:   18,
					Paragraphs: []core.Paragraph{
						{
							Index:     0,
							HTML:      "<p>Clara stepped onto the iron platform as fog curled over the rails.</p>",
							PlainText: "Clara stepped onto the iron platform as fog curled over the rails.",
						},
						{
							Index:     1,
							HTML:      "<p>The brass clock struck four.</p>",
							PlainText: "The brass clock struck four.",
						},
					},
				},
			},
		},
	}
}

func TestRenderModePillWhichKeyAndCommandPalette(t *testing.T) {
	t.Parallel()
	snap := makeMinimalRenderSnapshot()
	km := NewKeyMapWithPreset(KeymapPresetModal, nil)
	entries := BuildPaletteEntries(km, nil)

	// 1. Mode pills across NORMAL, INSERT, REVIEW, and COMMAND states.
	normalFrame := ansi.Strip(RenderFrame(snap, ViewState{
		View:         ViewManuscript,
		KeymapPreset: KeymapPresetModal,
		Width:        110,
		Height:       28,
	}))
	if !strings.Contains(normalFrame, "NORMAL") {
		t.Fatalf("expected NORMAL mode pill in normal frame:\n%s", normalFrame)
	}
	if strings.Contains(normalFrame, "Tip:") {
		t.Fatalf("expected onboarding tip omitted when ShowOnboardingTip=false:\n%s", normalFrame)
	}

	insertFrame := ansi.Strip(RenderFrame(snap, ViewState{
		View:         ViewManuscript,
		KeymapPreset: KeymapPresetModal,
		EditMode:     EditParagraph,
		EditorTitle:  "Paragraph 1",
		EditorView:   "Drafting line...",
		Width:        110,
		Height:       28,
	}))
	if !strings.Contains(insertFrame, "INSERT") {
		t.Fatalf("expected INSERT mode pill when EditMode!=EditNone:\n%s", insertFrame)
	}

	reviewFrame := ansi.Strip(RenderFrame(snap, ViewState{
		View:         ViewManuscript,
		KeymapPreset: KeymapPresetModal,
		QuickReview:  true,
		Width:        110,
		Height:       28,
	}))
	if !strings.Contains(reviewFrame, "REVIEW") || !strings.Contains(reviewFrame, "QUICK REVIEW") {
		t.Fatalf("expected REVIEW mode pill and QUICK REVIEW hint:\n%s", reviewFrame)
	}

	// 2. Which-Key bar with LeaderPrefix=["space"] stays within Height and lists Layers & Views.
	const wkHeight = 28
	wkFrame := ansi.Strip(RenderFrame(snap, ViewState{
		View:         ViewManuscript,
		KeymapPreset: KeymapPresetModal,
		LeaderPrefix: []string{"space"},
		Width:        110,
		Height:       wkHeight,
	}))
	if !strings.Contains(wkFrame, "Layers") || !strings.Contains(wkFrame, "Views") {
		t.Fatalf("expected Which-Key bar with Layers and Views:\n%s", wkFrame)
	}
	if gotLines := countLines(wkFrame); gotLines > wkHeight {
		t.Fatalf("Which-Key frame overflowed terminal height: got %d lines, want <= %d", gotLines, wkHeight)
	}

	// 3. Command Palette overlay centers card within exact Height lines and shows COMMAND pill.
	const palHeight = 28
	palFrame := ansi.Strip(RenderFrame(snap, ViewState{
		View:           ViewBible,
		KeymapPreset:   KeymapPresetModal,
		PaletteOpen:    true,
		PaletteQuery:   "zen",
		PaletteView:    "Palette: zen",
		PaletteEntries: FuzzyMatchPalette(entries, "zen"),
		PaletteIdx:     0,
		Width:          110,
		Height:         palHeight,
	}))
	for _, want := range []string{"COMMAND", "Command Palette", "Palette: zen", "Ctrl+J/K"} {
		if !strings.Contains(palFrame, want) {
			t.Fatalf("expected %q in Command Palette frame:\n%s", want, palFrame)
		}
	}
	if gotLines := countLines(palFrame); gotLines != palHeight {
		t.Fatalf("Command Palette frame height = %d lines, want exact %d", gotLines, palHeight)
	}

	// 4. Dismissible onboarding tip shows when enabled and reflects custom leader/palette keys.
	tipFrame := ansi.Strip(RenderFrame(snap, ViewState{
		View:              ViewManuscript,
		KeymapPreset:      KeymapPresetModal,
		ShowOnboardingTip: true,
		Width:             110,
		Height:            28,
	}))
	if !strings.Contains(tipFrame, "Tip: Space = menus") || !strings.Contains(tipFrame, "Ctrl+P = command palette") {
		t.Fatalf("expected onboarding tip bar when ShowOnboardingTip=true:\n%s", tipFrame)
	}
	customTipFrame := ansi.Strip(RenderFrame(snap, ViewState{
		View:              ViewManuscript,
		KeymapPreset:      KeymapPresetModal,
		ShowOnboardingTip: true,
		KeyOverrides: map[string][]string{
			"leader":          {","},
			"command_palette": {"ctrl+k"},
		},
		Width:  110,
		Height: 28,
	}))
	if !strings.Contains(customTipFrame, "Tip: , = menus") ||
		!strings.Contains(customTipFrame, "Ctrl+K = command palette") {
		t.Fatalf("expected onboarding tip to reflect custom leader/palette keys:\n%s", customTipFrame)
	}

	// 5. Upgraded ? modal cheatsheet renders Modes, Leader Groups, and Moved from Classic
	// cleanly at standard, wide, and narrow terminal widths.
	for _, w := range []int{72, 110, 140} {
		helpFrame := ansi.Strip(RenderFrame(snap, ViewState{
			View:         ViewManuscript,
			KeymapPreset: KeymapPresetModal,
			ShowFullHelp: true,
			Width:        w,
			Height:       28,
		}))
		for _, want := range []string{
			"Modes", "NORMAL", "INSERT", "REVIEW", "COMMAND",
			"Space Leader Groups", "Layers", "Views", "Comments", "New", "Buffer", "Palette",
			"Moved from Classic",
		} {
			if !strings.Contains(helpFrame, want) {
				t.Fatalf("width=%d: expected %q in modal cheatsheet frame:\n%s", w, want, helpFrame)
			}
		}
		if gotLines := countLines(helpFrame); gotLines > 28 {
			t.Fatalf("width=%d: modal cheatsheet frame overflowed height: got %d lines, want <= 28", w, gotLines)
		}
	}

	// 6. Zen mode still surfaces Which-Key bar and Command Palette within exact terminal height.
	zenPalFrame := ansi.Strip(RenderFrame(snap, ViewState{
		View:           ViewManuscript,
		ZenMode:        true,
		KeymapPreset:   KeymapPresetModal,
		PaletteOpen:    true,
		PaletteView:    "Palette: █",
		PaletteEntries: entries,
		Width:          100,
		Height:         24,
	}))
	if !strings.Contains(zenPalFrame, "COMMAND") || !strings.Contains(zenPalFrame, "Command Palette") {
		t.Fatalf("expected Zen Command Palette overlay and COMMAND pill:\n%s", zenPalFrame)
	}
	if gotLines := countLines(zenPalFrame); gotLines != 24 {
		t.Fatalf("Zen Command Palette height = %d lines, want 24", gotLines)
	}

	zenWkFrame := ansi.Strip(RenderFrame(snap, ViewState{
		View:         ViewManuscript,
		ZenMode:      true,
		KeymapPreset: KeymapPresetModal,
		LeaderPrefix: []string{"space"},
		Width:        100,
		Height:       24,
	}))
	if !strings.Contains(zenWkFrame, "Layers") || !strings.Contains(zenWkFrame, "NORMAL") {
		t.Fatalf("expected Zen Which-Key bar and NORMAL pill:\n%s", zenWkFrame)
	}
	if gotLines := countLines(zenWkFrame); gotLines > 24 {
		t.Fatalf("Zen Which-Key height = %d lines, want <= 24", gotLines)
	}
}

func TestRenderReviewRegressionsPalettePrecedenceZenHelp80ColAndShortHeight(t *testing.T) {
	t.Parallel()
	snap := makeMinimalRenderSnapshot()
	km := NewKeyMapWithPreset(KeymapPresetModal, nil)
	entries := BuildPaletteEntries(km, nil)

	// 1. PaletteOpen takes precedence over EditMode != EditNone (COMMAND pill + palette footer, not EDIT MODE)
	// and falls back to PaletteQuery when PaletteView is empty.
	palOverEdit := ansi.Strip(RenderFrame(snap, ViewState{
		View:           ViewManuscript,
		KeymapPreset:   KeymapPresetModal,
		EditMode:       EditParagraph,
		EditorTitle:    "Paragraph 1",
		EditorView:     "Drafting...",
		PaletteOpen:    true,
		PaletteQuery:   "zen",
		PaletteEntries: FuzzyMatchPalette(entries, "zen"),
		Width:          110,
		Height:         28,
	}))
	for _, want := range []string{"COMMAND", "Command Palette", "Palette: zen█", "Ctrl+J/K"} {
		if !strings.Contains(palOverEdit, want) {
			t.Fatalf("expected %q when PaletteOpen over EditMode:\n%s", want, palOverEdit)
		}
	}
	if strings.Contains(palOverEdit, "EDIT MODE") || strings.Contains(palOverEdit, "INSERT") {
		t.Fatalf("expected PaletteOpen to suppress EDIT MODE / INSERT pill:\n%s", palOverEdit)
	}

	// 2. ZenMode + ShowFullHelp renders modal cheatsheet cleanly.
	zenHelp := ansi.Strip(RenderFrame(snap, ViewState{
		View:         ViewManuscript,
		ZenMode:      true,
		KeymapPreset: KeymapPresetModal,
		ShowFullHelp: true,
		Width:        100,
		Height:       24,
	}))
	for _, want := range []string{"MODAL CHEATSHEET", "Space Leader Groups", "Moved from Classic"} {
		if !strings.Contains(zenHelp, want) {
			t.Fatalf("expected %q in Zen ShowFullHelp frame:\n%s", want, zenHelp)
		}
	}

	// 3. 80-col ShowFullHelp wraps Moved from Classic so J -> : and S -> Space n s never clip,
	// and every rendered line respects lipgloss.Width(line) <= 80.
	const col80 = 80
	help80 := ansi.Strip(RenderFrame(snap, ViewState{
		View:         ViewManuscript,
		KeymapPreset: KeymapPresetModal,
		ShowFullHelp: true,
		Width:        col80,
		Height:       28,
	}))
	for _, want := range []string{"Moved from Classic:", "J → :", "S → Space n s"} {
		if !strings.Contains(help80, want) {
			t.Fatalf("expected %q unclipped in 80-col cheatsheet:\n%s", want, help80)
		}
	}
	for i, line := range strings.Split(help80, "\n") {
		if lw := lipgloss.Width(line); lw > col80 {
			t.Fatalf("80-col cheatsheet line %d exceeded width %d: got %d (%q)", i, col80, lw, line)
		}
	}

	// 4. Short terminal (Height=12) with PaletteOpen never exceeds Height lines,
	// and paletteLayoutBounds matches the actual rendered first entry row.
	for _, w := range []int{100, 120} {
		shortPal := ansi.Strip(RenderFrame(snap, ViewState{
			View:           ViewManuscript,
			KeymapPreset:   KeymapPresetModal,
			PaletteOpen:    true,
			PaletteEntries: entries,
			PaletteIdx:     0,
			Width:          w,
			Height:         12,
		}))
		if got := countLines(shortPal); got > 12 {
			t.Fatalf("width=%d height=12 PaletteOpen overflowed: got %d lines, want <= 12", w, got)
		}
	}

	pal := newPalette(110, core.StudioThemeConfig{})
	renderedCard := ansi.Strip(renderCommandPalette(pal, entries, 0, "Palette: █", 110, 22))
	_, _, _, firstRowY, visStart, visEnd := paletteLayoutBounds(entries, 0, 110, 22)
	cardLines := strings.Split(renderedCard, "\n")
	if visStart >= visEnd || firstRowY >= len(cardLines) {
		t.Fatalf(
			"invalid paletteLayoutBounds: firstRowY=%d vis=[%d,%d) lines=%d",
			firstRowY, visStart, visEnd, len(cardLines),
		)
	}
	if !strings.Contains(cardLines[firstRowY], entries[visStart].Title) {
		t.Fatalf(
			"expected firstRowY=%d to contain %q, got %q",
			firstRowY, entries[visStart].Title, cardLines[firstRowY],
		)
	}

	// 5. Onboarding tip hidden in classic preset, omits menus when leader unbound;
	// Which-Key bar suppressed during EditMode.
	classicTip := ansi.Strip(RenderFrame(snap, ViewState{
		View:              ViewManuscript,
		KeymapPreset:      KeymapPresetClassic,
		ShowOnboardingTip: true,
		Width:             100,
		Height:            24,
	}))
	if strings.Contains(classicTip, "Tip:") {
		t.Fatalf("expected onboarding tip hidden in classic preset:\n%s", classicTip)
	}
	noLeaderTip := ansi.Strip(RenderFrame(snap, ViewState{
		View:              ViewManuscript,
		KeymapPreset:      KeymapPresetModal,
		ShowOnboardingTip: true,
		KeyOverrides:      map[string][]string{"leader": {}},
		Width:             100,
		Height:            24,
	}))
	if !strings.Contains(noLeaderTip, "Tip: Ctrl+P = command palette") || strings.Contains(noLeaderTip, "= menus") {
		t.Fatalf("expected unbound leader tip to omit menus segment:\n%s", noLeaderTip)
	}
	wkInEdit := ansi.Strip(RenderFrame(snap, ViewState{
		View:         ViewManuscript,
		KeymapPreset: KeymapPresetModal,
		EditMode:     EditParagraph,
		LeaderPrefix: []string{"space"},
		Width:        100,
		Height:       24,
	}))
	if strings.Contains(wkInEdit, "Esc cancel") {
		t.Fatalf("expected Which-Key bar suppressed during EditMode:\n%s", wkInEdit)
	}
}

func TestAssetActionsAndLinkAssetPrompt(t *testing.T) {
	t.Parallel()

	verifyAssetCanonicalActions(t)
	verifyParseLinkAssetInput(t)
	verifyImagePreviewModeResolution(t)
	verifyLinkAssetPromptEndToEnd(t)
}

func verifyAssetCanonicalActions(t *testing.T) {
	t.Helper()

	specs := actionSpecMap()
	wantSpecs := []struct {
		id       string
		category string
		binding  string
		command  string
	}{
		{id: actionPreviewAsset, category: catAssets, binding: "<leader> a p", command: ":asset"},
		{id: actionOpenAsset, category: catAssets, binding: "<leader> a o", command: ":open-asset"},
		{id: actionNextAsset, category: catAssets, binding: "<leader> a n", command: ""},
		{id: actionPrevAsset, category: catAssets, binding: "<leader> a b", command: ""},
		{id: actionLinkAsset, category: catNew, binding: "<leader> n a", command: ":link-asset"},
	}
	for _, want := range wantSpecs {
		sp, ok := specs[want.id]
		if !ok {
			t.Fatalf("missing canonical action %q", want.id)
		}
		if sp.Category != want.category {
			t.Fatalf("action %q category = %q, want %q", want.id, sp.Category, want.category)
		}
		if len(sp.ModalDefault) == 0 || sp.ModalDefault[0] != want.binding {
			t.Fatalf("action %q ModalDefault = %v, want [%q]", want.id, sp.ModalDefault, want.binding)
		}
		if sp.Command != want.command {
			t.Fatalf("action %q Command = %q, want %q", want.id, sp.Command, want.command)
		}
	}

	km := NewKeyMapWithPreset(KeymapPresetModal, nil)
	rootHints := km.LeaderHintsForPrefix([]string{"space"})
	var foundAssetsGroup bool
	for _, h := range rootHints {
		if h.Key == "a" {
			foundAssetsGroup = true
			if !h.IsGroup || h.Label != catAssets {
				t.Fatalf("Space a hint = %+v, want group label %q", h, catAssets)
			}
		}
	}
	if !foundAssetsGroup {
		t.Fatalf("expected Space a Assets leader group in %+v", rootHints)
	}
	if act, ok := km.MatchLeaderSequence([]string{"space", "n", "a"}); !ok || act != actionLinkAsset {
		t.Fatalf("Space n a -> (%q, %v), want (%q, true)", act, ok, actionLinkAsset)
	}
	if act, ok := colonCommandActionID("link-asset"); !ok || act != actionLinkAsset {
		t.Fatalf("colonCommandActionID(link-asset) -> (%q, %v), want (%q, true)", act, ok, actionLinkAsset)
	}
}

func verifyParseLinkAssetInput(t *testing.T) {
	t.Helper()

	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatalf("UserHomeDir: %v", err)
	}
	cases := []struct {
		name        string
		raw         string
		defaultSlot core.AssetSlot
		wantPath    string
		wantSlot    core.AssetSlot
	}{
		{
			name:        "plain path",
			raw:         "img/clara.png",
			defaultSlot: core.AssetSlotPortrait,
			wantPath:    "img/clara.png",
			wantSlot:    core.AssetSlotPortrait,
		},
		{
			name:        "path with trailing slot",
			raw:         "img/clara.png moodboard",
			defaultSlot: core.AssetSlotPortrait,
			wantPath:    "img/clara.png",
			wantSlot:    core.AssetSlotMoodboard,
		},
		{
			name:        "single-quoted path with spaces and slot",
			raw:         "'/tmp/my art/clara.png' turnaround",
			defaultSlot: core.AssetSlotPortrait,
			wantPath:    "/tmp/my art/clara.png",
			wantSlot:    core.AssetSlotTurnaround,
		},
		{
			name:        "double-quoted path with spaces",
			raw:         `"/tmp/my art/clara.png"`,
			defaultSlot: core.AssetSlotLocationPlate,
			wantPath:    "/tmp/my art/clara.png",
			wantSlot:    core.AssetSlotLocationPlate,
		},
		{
			name:        "leading tilde expansion",
			raw:         "~/art/clara.png",
			defaultSlot: core.AssetSlotPortrait,
			wantPath:    filepath.Join(home, "art", "clara.png"),
			wantSlot:    core.AssetSlotPortrait,
		},
	}
	for _, tc := range cases {
		gotPath, gotSlot, parseErr := parseLinkAssetInput(tc.raw, tc.defaultSlot)
		if parseErr != nil {
			t.Fatalf("%s: unexpected parseLinkAssetInput(%q) error: %v", tc.name, tc.raw, parseErr)
		}
		if gotPath != tc.wantPath || gotSlot != tc.wantSlot {
			t.Fatalf(
				"%s: parseLinkAssetInput(%q, %q) = (%q, %q), want (%q, %q)",
				tc.name, tc.raw, tc.defaultSlot, gotPath, gotSlot, tc.wantPath, tc.wantSlot,
			)
		}
	}

	if _, _, parseErr := parseLinkAssetInput("'/tmp/clara.png' portrat", core.AssetSlotPortrait); parseErr == nil {
		t.Fatal("expected error for invalid trailing slot after quoted path")
	}
}

func verifyImagePreviewModeResolution(t *testing.T) {
	t.Helper()

	snap := &DataSnapshot{
		Project: &storage.Project{
			Config: core.LocalConfig{
				Studio: core.StudioConfig{ImagePreview: "kitty"},
			},
		},
	}
	if got := resolveModelImagePreviewMode(snap, Options{Interactive: true}); got != ImageModeKitty {
		t.Fatalf("config fallback ImagePreviewMode = %v, want ImageModeKitty", got)
	}
	if got := resolveModelImagePreviewMode(
		snap,
		Options{ImagePreview: "halfblock", Interactive: true},
	); got != ImageModeHalfBlock {
		t.Fatalf("opts override ImagePreviewMode = %v, want ImageModeHalfBlock", got)
	}
	if got := resolveModelImagePreviewMode(
		snap,
		Options{ImagePreview: "kitty", Interactive: false},
	); got != ImageModeOff {
		t.Fatalf("non-interactive ImagePreviewMode = %v, want ImageModeOff", got)
	}
}

func verifyLinkAssetPromptEndToEnd(t *testing.T) {
	t.Helper()

	projDir := filepath.Join(t.TempDir(), "asset-prompt-novel")
	proj, err := storage.InitProject(projDir, "Asset Prompt Test", "Author", core.ProseFormatNEOHTML)
	if err != nil {
		t.Fatalf("InitProject: %v", err)
	}
	chID := proj.Manifest.ChapterOrder[0]
	scID := chID + "#s1"
	if _, err := proj.SaveChapter(chID, []core.Scene{{
		ID:          scID,
		ChapterID:   chID,
		SceneInChap: 1,
		Title:       "Station Arrival",
		Paragraphs: []core.Paragraph{{
			Index:     0,
			HTML:      "<p>Clara stepped onto the iron platform.</p>",
			PlainText: "Clara stepped onto the iron platform.",
		}},
	}}); err != nil {
		t.Fatalf("SaveChapter: %v", err)
	}
	g := &bible.Graph{Notes: map[string]core.Note{}}
	clara, err := bible.UpsertNote(proj, g, core.Note{
		ID:    "char-clara",
		Type:  core.NoteTypeCharacter,
		Title: "Clara Vance",
	})
	if err != nil {
		t.Fatalf("UpsertNote clara: %v", err)
	}
	station, err := bible.UpsertNote(proj, g, core.Note{
		ID:    "loc-station",
		Type:  core.NoteTypeLocation,
		Title: "Iron Station",
	})
	if err != nil {
		t.Fatalf("UpsertNote station: %v", err)
	}

	tmpDir := t.TempDir()
	pngPath := filepath.Join(tmpDir, "clara portrait.png")
	if err := os.WriteFile(pngPath, []byte("fakepng-clara"), 0o600); err != nil {
		t.Fatalf("write temp png: %v", err)
	}

	snap, err := BuildDataSnapshot(proj, false)
	if err != nil {
		t.Fatalf("BuildDataSnapshot: %v", err)
	}

	// 1. In ViewBible on character note: links portrait, reloads snapshot, selects new asset.
	m := NewModel(snap, Options{
		View:         ViewBible,
		Note:         clara.ID,
		ImagePreview: "halfblock",
		Interactive:  true,
		Width:        110,
		Height:       30,
	})
	if m.state.ImagePreviewMode != ImageModeHalfBlock {
		t.Fatalf("ImagePreviewMode = %v, want ImageModeHalfBlock", m.state.ImagePreviewMode)
	}
	if _, handled := m.executePromptOrEditAction(actionLinkAsset); !handled {
		t.Fatal("expected actionLinkAsset to be handled")
	}
	if m.state.PromptMode != PromptLinkAsset {
		t.Fatalf("PromptMode = %v, want PromptLinkAsset", m.state.PromptMode)
	}
	m.promptInput.SetValue("'" + pngPath + "'")
	_, _ = m.handlePromptKey(tea.KeyPressMsg{Code: tea.KeyEnter})

	claraAssets := m.snap.AssetsForTarget(clara.ID)
	if len(claraAssets) != 1 {
		t.Fatalf("expected 1 linked asset for clara, got %d (banner=%q)", len(claraAssets), m.state.StatusBanner)
	}
	if claraAssets[0].Slot != core.AssetSlotPortrait {
		t.Fatalf("clara asset slot = %q, want %q", claraAssets[0].Slot, core.AssetSlotPortrait)
	}
	if m.state.AssetIdx != 0 {
		t.Fatalf("AssetIdx = %d, want 0", m.state.AssetIdx)
	}
	if !strings.Contains(strings.ToLower(m.state.StatusBanner), "linked") {
		t.Fatalf("StatusBanner = %q, want substring 'linked'", m.state.StatusBanner)
	}

	// 2. In ViewBible on location note: defaults slot to location_plate.
	locIdx := m.snap.FindNoteIndex(station.ID)
	if locIdx < 0 {
		t.Fatal("expected station note index")
	}
	m.state.NoteIdx = locIdx
	m.beginPrompt(PromptLinkAsset)
	m.promptInput.SetValue(pngPath)
	_, _ = m.handlePromptKey(tea.KeyPressMsg{Code: tea.KeyEnter})

	locAssets := m.snap.AssetsForTarget(station.ID)
	if len(locAssets) != 1 || locAssets[0].Slot != core.AssetSlotLocationPlate {
		t.Fatalf("location assets = %+v, want 1 asset with slot %q", locAssets, core.AssetSlotLocationPlate)
	}

	// 3. In ViewManuscript: defaults target to active scene ID and slot to scene_illustration.
	m.state.View = ViewManuscript
	m.beginPrompt(PromptLinkAsset)
	m.promptInput.SetValue(pngPath)
	_, _ = m.handlePromptKey(tea.KeyPressMsg{Code: tea.KeyEnter})

	scAssets := m.snap.AssetsForTarget(scID)
	if len(scAssets) != 1 || scAssets[0].Slot != core.AssetSlotSceneIllustration {
		t.Fatalf("scene assets = %+v, want 1 asset with slot %q", scAssets, core.AssetSlotSceneIllustration)
	}

	// 4. Missing file path, directory, and invalid trailing slot set error StatusBanner without mutating assets.
	for _, bad := range []string{
		filepath.Join(tmpDir, "does-not-exist.png"),
		tmpDir,
		"'" + pngPath + "' portrat",
	} {
		m.state.StatusBanner = ""
		m.beginPrompt(PromptLinkAsset)
		m.promptInput.SetValue(bad)
		_, _ = m.handlePromptKey(tea.KeyPressMsg{Code: tea.KeyEnter})
		if m.state.StatusBanner == "" || strings.Contains(strings.ToLower(m.state.StatusBanner), "linked ") {
			t.Fatalf("expected error StatusBanner for %q, got %q", bad, m.state.StatusBanner)
		}
		if got := len(m.snap.AssetsForTarget(scID)); got != 1 {
			t.Fatalf("scene asset count mutated on invalid input %q: got %d, want 1", bad, got)
		}
	}

	// 5. Empty ViewBible must not fall through to linking against a scene.
	emptyBibleModel := &Model{
		projectRoot: proj.Root,
		snap: &DataSnapshot{
			Project: proj,
			Scenes:  m.snap.Scenes,
			Notes:   nil,
		},
		state: ViewState{View: ViewBible},
	}
	if targetID, _, _, ok := emptyBibleModel.inferLinkAssetTarget(); ok || targetID != "" {
		t.Fatalf("empty ViewBible inferLinkAssetTarget() = (%q, %v), want (\"\", false)", targetID, ok)
	}
}
