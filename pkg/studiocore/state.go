package studiocore

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/darkliquid/novel/pkg/lofi"
	"github.com/darkliquid/novel/pkg/storage"
)

const stateFilePerm = 0o640

// ViewMode selects the single active panel rendered by a novel studio pane.
type ViewMode string

const (
	ViewManuscript ViewMode = "manuscript"
	ViewBible      ViewMode = "bible"
	ViewOutline    ViewMode = "outline"
	ViewStats      ViewMode = "stats"
	ViewSearch     ViewMode = "search"
	ViewReference  ViewMode = "reference"
	ViewMatter     ViewMode = "matter"
)

// DisplayLayer selects an optional prose overlay rendered on top of clean text.
type DisplayLayer string

const (
	LayerEntities    DisplayLayer = "entities"
	LayerAttribution DisplayLayer = "attribution"
	LayerComments    DisplayLayer = "comments"
	LayerTags        DisplayLayer = "tags"
	LayerLint        DisplayLayer = "lint"
)

// FocusState represents the shared .novel/studio-state.json cursor and overlay state
// read and updated by studio panes and MCP tools.
type FocusState struct {
	View          ViewMode       `json:"view,omitempty"`
	ChapterID     string         `json:"chapterId,omitempty"`
	SceneID       string         `json:"sceneId,omitempty"`
	SceneNum      int            `json:"sceneNum,omitempty"`
	ParagraphIdx  int            `json:"paragraphIdx,omitempty"`
	NoteID        string         `json:"noteId,omitempty"`
	MatterID      string         `json:"matterId,omitempty"`
	HoveredEntity string         `json:"hoveredEntity,omitempty"`
	SearchQuery   string         `json:"searchQuery,omitempty"`
	Layers        []DisplayLayer `json:"layers,omitempty"`
	QuickReview   bool           `json:"quickReview,omitempty"`
	ZenMode       bool           `json:"zenMode,omitempty"`
	RefFilter     lofi.Mode      `json:"refFilter,omitempty"`
	HighlightText string         `json:"highlightText,omitempty"`
	Source        string         `json:"source,omitempty"`
	UpdatedAt     string         `json:"updatedAt"`
}

// ParseViewMode normalizes and validates a studio view name.
func ParseViewMode(s string) (ViewMode, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "", string(ViewManuscript), "prose", "read":
		return ViewManuscript, nil
	case string(ViewBible), "notes", "note":
		return ViewBible, nil
	case string(ViewOutline), "beats", "corkboard":
		return ViewOutline, nil
	case string(ViewStats), "telemetry", "attribution":
		return ViewStats, nil
	case string(ViewSearch), "find":
		return ViewSearch, nil
	case string(ViewReference), "ref", "compare":
		return ViewReference, nil
	case string(ViewMatter), "paratext", "frontmatter", "backmatter":
		return ViewMatter, nil
	default:
		return "", fmt.Errorf(
			"studio: unknown view %q (want manuscript|bible|outline|stats|search|reference|matter)",
			s,
		)
	}
}

// DefaultLayers returns the non-intrusive default overlay set (entities, comments, tags).
func DefaultLayers() []DisplayLayer {
	return []DisplayLayer{LayerEntities, LayerComments, LayerTags}
}

// ParseLayers parses a comma-separated list of display layer names.
func ParseLayers(spec string) ([]DisplayLayer, error) {
	trimmed := strings.TrimSpace(spec)
	if trimmed == "" || strings.EqualFold(trimmed, "none") {
		return nil, nil
	}
	if strings.EqualFold(trimmed, "all") {
		return []DisplayLayer{LayerEntities, LayerAttribution, LayerComments, LayerTags, LayerLint}, nil
	}
	var out []DisplayLayer
	for part := range strings.SplitSeq(trimmed, ",") {
		p := strings.ToLower(strings.TrimSpace(part))
		if p == "" {
			continue
		}
		var layer DisplayLayer
		switch p {
		case string(LayerEntities), "entity", "links":
			layer = LayerEntities
		case string(LayerAttribution), "attr":
			layer = LayerAttribution
		case string(LayerComments), "comment", "conflicts":
			layer = LayerComments
		case string(LayerTags), "tag", "review", "review_tags":
			layer = LayerTags
		case string(LayerLint), "craft":
			layer = LayerLint
		default:
			return nil, fmt.Errorf(
				"studio: unknown display layer %q (want entities|attribution|comments|tags|lint)",
				part,
			)
		}
		out = EnsureLayer(out, layer)
	}
	return out, nil
}

// HasLayer reports whether target is present in layers.
func HasLayer(layers []DisplayLayer, target DisplayLayer) bool {
	return slices.Contains(layers, target)
}

// EnsureLayer returns a copy of layers containing target if not already present.
func EnsureLayer(layers []DisplayLayer, target DisplayLayer) []DisplayLayer {
	out := slices.Clone(layers)
	if !HasLayer(out, target) {
		out = append(out, target)
	}
	return out
}

// ToggleLayer flips target in a copy of layers and returns the updated slice.
func ToggleLayer(layers []DisplayLayer, target DisplayLayer) []DisplayLayer {
	if HasLayer(layers, target) {
		out := make([]DisplayLayer, 0, len(layers)-1)
		for _, l := range layers {
			if l != target {
				out = append(out, l)
			}
		}
		return out
	}
	return EnsureLayer(layers, target)
}

// StateFilePath returns the path to <project>/.novel/studio-state.json.
func StateFilePath(projectRoot string) string {
	return filepath.Join(projectRoot, ".novel", "studio-state.json")
}

// LoadState reads .novel/studio-state.json if it exists.
func LoadState(projectRoot string) (FocusState, bool, error) {
	path := StateFilePath(projectRoot)
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return FocusState{}, false, nil
		}
		return FocusState{}, false, fmt.Errorf("studio: read state: %w", err)
	}
	var st FocusState
	if uErr := json.Unmarshal(data, &st); uErr != nil {
		return FocusState{}, false, fmt.Errorf("studio: parse state: %w", uErr)
	}
	return st, true, nil
}

// SaveState atomically writes .novel/studio-state.json.
func SaveState(projectRoot string, st FocusState) error {
	if st.UpdatedAt == "" {
		st.UpdatedAt = time.Now().UTC().Format(time.RFC3339Nano)
	}
	data, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return fmt.Errorf("studio: marshal state: %w", err)
	}
	data = append(data, '\n')
	return storage.WriteFileAtomic(StateFilePath(projectRoot), data, stateFilePerm)
}

// UpdateState loads existing focus state (if any), mutates it via fn, stamps UpdatedAt, and persists it.
func UpdateState(projectRoot string, fn func(*FocusState)) (FocusState, error) {
	st, _, err := LoadState(projectRoot)
	if err != nil {
		st = FocusState{}
	}
	if fn != nil {
		fn(&st)
	}
	st.UpdatedAt = time.Now().UTC().Format(time.RFC3339Nano)
	if sErr := SaveState(projectRoot, st); sErr != nil {
		return FocusState{}, sErr
	}
	return st, nil
}
