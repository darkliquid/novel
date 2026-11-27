package outline

import (
	_ "embed"
	"encoding/json"
)

//go:embed templates.json
var templatesData []byte

// BeatTemplate defines one beat/stage in a narrative structure framework.
type BeatTemplate struct {
	ID          string  `json:"id"`
	Name        string  `json:"name"`
	Description string  `json:"description"`
	TargetStart float64 `json:"targetStartPct"`
	TargetEnd   float64 `json:"targetEndPct"`
}

// FrameworkTemplate defines a named outlining structure.
type FrameworkTemplate struct {
	ID          string         `json:"id"`
	Name        string         `json:"name"`
	Description string         `json:"description"`
	Beats       []BeatTemplate `json:"beats"`
}

// Templates returns all built-in narrative structure frameworks.
func Templates() map[string]FrameworkTemplate {
	var list []FrameworkTemplate
	if err := json.Unmarshal(templatesData, &list); err != nil {
		return map[string]FrameworkTemplate{}
	}
	out := make(map[string]FrameworkTemplate, len(list))
	for _, fw := range list {
		out[fw.ID] = fw
	}
	return out
}
