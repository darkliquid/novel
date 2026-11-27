package outline

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/darkliquid/novel-mcp/pkg/core"
	"github.com/darkliquid/novel-mcp/pkg/storage"
)

const (
	filePerm           = 0o640
	pctScale           = 100.0
	beatLowerTolerance = 0.25
)

// BeatAssignment maps a beat ID to ordered scene IDs and optional notes.
type BeatAssignment struct {
	BeatID   string   `json:"beatId"`
	Notes    string   `json:"notes,omitempty"`
	SceneIDs []string `json:"sceneIds"`
}

// Outline stores one framework projection in outlines/<framework>.json.
type Outline struct {
	Framework   string           `json:"framework"`
	Name        string           `json:"name"`
	Premise     string           `json:"premise,omitempty"`
	Paragraph   string           `json:"paragraph,omitempty"`
	Assignments []BeatAssignment `json:"assignments"`
}

// BeatAudit reports actual vs. target word proportions for a single beat.
type BeatAudit struct {
	BeatID         string  `json:"beatId"`
	Name           string  `json:"name"`
	SceneCount     int     `json:"sceneCount"`
	Words          int     `json:"words"`
	ActualSharePct float64 `json:"actualSharePct"`
	TargetStartPct float64 `json:"targetStartPct"`
	TargetEndPct   float64 `json:"targetEndPct"`
	InRange        bool    `json:"inRange"`
}

// AuditReport summarizes structural pacing and causality across an outline.
type AuditReport struct {
	Framework     string      `json:"framework"`
	TotalWords    int         `json:"totalWords"`
	UnplacedCount int         `json:"unplacedSceneCount"`
	AndThenBreaks []int       `json:"andThenCausalityScenes,omitempty"`
	Beats         []BeatAudit `json:"beats"`
}

// InitOutline creates or resets an outline projection file from a template ID.
func InitOutline(proj *storage.Project, frameworkID, premise string) (Outline, error) {
	tpls := Templates()
	tpl, ok := tpls[frameworkID]
	if !ok {
		return Outline{}, fmt.Errorf("outline: unknown framework %q", frameworkID)
	}
	assignments := make([]BeatAssignment, len(tpl.Beats))
	for i, b := range tpl.Beats {
		assignments[i] = BeatAssignment{BeatID: b.ID, SceneIDs: []string{}}
	}
	out := Outline{
		Framework:   tpl.ID,
		Name:        tpl.Name,
		Premise:     premise,
		Assignments: assignments,
	}
	if err := SaveOutline(proj, out); err != nil {
		return Outline{}, err
	}
	if proj.Manifest.Novel != nil {
		proj.Manifest.Novel.ActiveOutline = tpl.ID
		_ = proj.SaveManifest()
	}
	return out, nil
}

// LoadOutline reads outlines/<frameworkID>.json, initializing from template if absent.
func LoadOutline(proj *storage.Project, frameworkID string) (Outline, error) {
	if frameworkID == "" {
		if proj.Manifest.Novel != nil && proj.Manifest.Novel.ActiveOutline != "" {
			frameworkID = proj.Manifest.Novel.ActiveOutline
		} else {
			frameworkID = "three-act"
		}
	}
	path := filepath.Join(proj.Root, "outlines", frameworkID+".json")
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return InitOutline(proj, frameworkID, "")
		}
		return Outline{}, fmt.Errorf("outline: read %q: %w", path, err)
	}
	var out Outline
	if err := json.Unmarshal(data, &out); err != nil {
		return Outline{}, fmt.Errorf("outline: parse %q: %w", path, err)
	}
	return out, nil
}

// SaveOutline persists an outline projection atomically.
func SaveOutline(proj *storage.Project, out Outline) error {
	path := filepath.Join(proj.Root, "outlines", out.Framework+".json")
	data, err := json.MarshalIndent(out, "", "  ")
	if err != nil {
		return fmt.Errorf("outline: marshal: %w", err)
	}
	data = append(data, '\n')
	return storage.WriteFileAtomic(path, data, filePerm)
}

// ListOutlines returns all saved outline framework IDs in outlines/.
func ListOutlines(proj *storage.Project) ([]string, error) {
	dir := filepath.Join(proj.Root, "outlines")
	entries, err := os.ReadDir(dir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, fmt.Errorf("outline: list: %w", err)
	}
	var ids []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".json") {
			ids = append(ids, strings.TrimSuffix(e.Name(), ".json"))
		}
	}
	slices.Sort(ids)
	return ids, nil
}

// AssignSceneToBeat places sceneID into beatID (removing it from any prior beat
// in the same outline projection).
func AssignSceneToBeat(proj *storage.Project, frameworkID, sceneID, beatID string) (Outline, error) {
	out, err := LoadOutline(proj, frameworkID)
	if err != nil {
		return Outline{}, err
	}
	foundBeat := false
	for i := range out.Assignments {
		filtered := out.Assignments[i].SceneIDs[:0]
		for _, sid := range out.Assignments[i].SceneIDs {
			if sid != sceneID {
				filtered = append(filtered, sid)
			}
		}
		out.Assignments[i].SceneIDs = filtered
		if out.Assignments[i].BeatID == beatID {
			out.Assignments[i].SceneIDs = append(out.Assignments[i].SceneIDs, sceneID)
			foundBeat = true
		}
	}
	if !foundBeat {
		return Outline{}, fmt.Errorf("outline: beat %q not found in framework %q", beatID, out.Framework)
	}
	if err := SaveOutline(proj, out); err != nil {
		return Outline{}, err
	}
	return out, nil
}

// Audit compares actual manuscript word counts mapped onto beats against template
// target bands and checks scene causality connectors.
func Audit(proj *storage.Project, frameworkID string) (AuditReport, error) {
	out, err := LoadOutline(proj, frameworkID)
	if err != nil {
		return AuditReport{}, err
	}
	chapters, err := proj.LoadAllChapters()
	if err != nil {
		return AuditReport{}, err
	}

	sceneWords := make(map[string]int)
	totalWords := 0
	var andThen []int
	for _, ch := range chapters {
		sheets, _ := proj.LoadSceneSheets(ch.ID)
		sheetByIdx := make(map[int]core.SceneSheet, len(sheets))
		for _, sh := range sheets {
			sheetByIdx[sh.SceneInChap] = sh
		}
		for _, sc := range ch.Scenes {
			sceneWords[sc.ID] = sc.WordCount
			totalWords += sc.WordCount
			if sh, ok := sheetByIdx[sc.SceneInChap]; ok && sh.CausalLink == "and_then" {
				andThen = append(andThen, sc.GlobalNum)
			}
		}
	}

	tpl := Templates()[out.Framework]
	tplByID := make(map[string]BeatTemplate, len(tpl.Beats))
	for _, b := range tpl.Beats {
		tplByID[b.ID] = b
	}

	placed := make(map[string]bool)
	var beatAudits []BeatAudit
	for _, asgn := range out.Assignments {
		words := 0
		for _, sid := range asgn.SceneIDs {
			placed[sid] = true
			words += sceneWords[sid]
		}
		share := 0.0
		if totalWords > 0 {
			share = float64(words) * pctScale / float64(totalWords)
		}
		bt := tplByID[asgn.BeatID]
		inRange := true
		if totalWords > 0 && (bt.TargetEnd > 0) {
			span := bt.TargetEnd - bt.TargetStart
			inRange = share >= (span*beatLowerTolerance) || words == 0
		}
		beatAudits = append(beatAudits, BeatAudit{
			BeatID:         asgn.BeatID,
			Name:           bt.Name,
			SceneCount:     len(asgn.SceneIDs),
			Words:          words,
			ActualSharePct: share,
			TargetStartPct: bt.TargetStart,
			TargetEndPct:   bt.TargetEnd,
			InRange:        inRange,
		})
	}

	unplaced := 0
	for sid := range sceneWords {
		if !placed[sid] {
			unplaced++
		}
	}

	return AuditReport{
		Framework:     out.Framework,
		TotalWords:    totalWords,
		UnplacedCount: unplaced,
		AndThenBreaks: andThen,
		Beats:         beatAudits,
	}, nil
}
