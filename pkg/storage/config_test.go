package storage_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/darkliquid/novel/pkg/core"
	"github.com/darkliquid/novel/pkg/storage"
)

func TestMergeStudioConfigPresetAndEmptyUnbind(t *testing.T) {
	t.Parallel()
	base := core.StudioConfig{
		KeymapPreset: "modal",
		Keybindings: map[string][]string{
			"toggle_entities": {"<leader> l e"},
			"quit":            {"q"},
		},
	}
	high := core.StudioConfig{
		KeymapPreset: "classic",
		Keybindings: map[string][]string{
			"toggle_entities": {}, // explicit unbind must override base
		},
	}
	got := storage.MergeStudioConfig(high, base)
	if got.KeymapPreset != "classic" {
		t.Fatalf("KeymapPreset = %q, want classic", got.KeymapPreset)
	}
	unbind, exists := got.Keybindings["toggle_entities"]
	if !exists || unbind == nil || len(unbind) != 0 {
		t.Fatalf("toggle_entities = %#v (exists=%v), want explicit non-nil empty slice", unbind, exists)
	}
	if len(got.Keybindings["quit"]) != 1 || got.Keybindings["quit"][0] != "q" {
		t.Fatalf("quit = %#v, want [q]", got.Keybindings["quit"])
	}

	// Empty high preset must inherit base preset; nil high keybinding must become non-nil empty slice.
	highNilUnbind := core.StudioConfig{
		KeymapPreset: "   ",
		Keybindings: map[string][]string{
			"toggle_entities": nil,
		},
	}
	gotNil := storage.MergeStudioConfig(highNilUnbind, base)
	if gotNil.KeymapPreset != "modal" {
		t.Fatalf("KeymapPreset with blank high = %q, want modal", gotNil.KeymapPreset)
	}
	nilUnbind, nilExists := gotNil.Keybindings["toggle_entities"]
	if !nilExists || nilUnbind == nil || len(nilUnbind) != 0 {
		t.Fatalf("nil override toggle_entities = %#v (exists=%v), want non-nil empty slice", nilUnbind, nilExists)
	}

	// JSON round-tripping must preserve explicit empty slice as [] (not null or omitted).
	raw, err := json.Marshal(got)
	if err != nil {
		t.Fatalf("json.Marshal failed: %v", err)
	}
	rawStr := string(raw)
	if !strings.Contains(rawStr, `"keymapPreset":"classic"`) {
		t.Fatalf("marshaled JSON missing keymapPreset: %s", rawStr)
	}
	if !strings.Contains(rawStr, `"toggle_entities":[]`) {
		t.Fatalf("marshaled JSON missing explicit empty array for toggle_entities: %s", rawStr)
	}

	var roundTripped core.StudioConfig
	if err := json.Unmarshal(raw, &roundTripped); err != nil {
		t.Fatalf("json.Unmarshal failed: %v", err)
	}
	if roundTripped.KeymapPreset != "classic" {
		t.Fatalf("round-tripped KeymapPreset = %q, want classic", roundTripped.KeymapPreset)
	}
	rtUnbind, rtExists := roundTripped.Keybindings["toggle_entities"]
	if !rtExists || rtUnbind == nil || len(rtUnbind) != 0 {
		t.Fatalf(
			"round-tripped toggle_entities = %#v (exists=%v), want explicit non-nil empty slice",
			rtUnbind,
			rtExists,
		)
	}
	if len(roundTripped.Keybindings["quit"]) != 1 || roundTripped.Keybindings["quit"][0] != "q" {
		t.Fatalf("round-tripped quit = %#v, want [q]", roundTripped.Keybindings["quit"])
	}
}

func TestMergeBeatsConfig(t *testing.T) {
	t.Parallel()
	base := core.BeatsConfig{
		ModelPath:      "/base/minilm-int8.onnx",
		TokenizerPath:  "/base/tokenizer.json",
		ORTLibraryPath: "/usr/lib64/libonnxruntime.so",
		MaxBeats:       4,
	}
	high := core.BeatsConfig{
		ModelPath: "/override/custom-int8.onnx",
		MaxBeats:  3,
	}
	got := storage.MergeBeatsConfig(high, base)
	if got.ModelPath != "/override/custom-int8.onnx" {
		t.Fatalf("ModelPath = %q, want override", got.ModelPath)
	}
	if got.TokenizerPath != "/base/tokenizer.json" {
		t.Fatalf("TokenizerPath = %q, want inherited base", got.TokenizerPath)
	}
	if got.ORTLibraryPath != "/usr/lib64/libonnxruntime.so" {
		t.Fatalf("ORTLibraryPath = %q, want inherited base", got.ORTLibraryPath)
	}
	if got.MaxBeats != 3 {
		t.Fatalf("MaxBeats = %d, want 3", got.MaxBeats)
	}

	merged := storage.MergeLocalConfig(core.LocalConfig{Beats: high}, core.LocalConfig{Beats: base})
	if merged.Beats != got {
		t.Fatalf("MergeLocalConfig Beats = %+v, want %+v", merged.Beats, got)
	}
}
