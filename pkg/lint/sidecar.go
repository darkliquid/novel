package lint

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/darkliquid/novel/pkg/core"
	"github.com/darkliquid/novel/pkg/storage"
)

const (
	// SidecarRelPath is the project-relative path to the persisted lint sidecar.
	SidecarRelPath = ".novel/lint.json"
	sidecarVersion = 1
	sidecarPerm    = 0o640
	idHashPrefix   = 10
)

// Issue represents a paragraph- or quote-anchored lint finding persisted in .novel/lint.json.
type Issue struct {
	ID           string    `json:"id"`
	TargetID     string    `json:"targetId"`
	SceneNum     int       `json:"sceneNum,omitempty"`
	ParagraphIdx int       `json:"paragraphIdx"`
	Quote        string    `json:"quote,omitempty"`
	Source       string    `json:"source"`   // vale | native | fingerprint
	Check        string    `json:"check"`    // e.g. AITells.Buzzwords, ai:not_just_but, fingerprint:hotspot
	Severity     string    `json:"severity"` // suggestion | warning | error | medium | high
	Message      string    `json:"message"`
	CreatedAt    time.Time `json:"createdAt"`
}

// ToComment converts an Issue into a core.Comment-compatible overlay item for Studio rendering.
func (i Issue) ToComment() core.Comment {
	scope := core.ScopeParagraph
	if i.ParagraphIdx < 0 {
		scope = core.ScopeScene
	}
	return core.Comment{
		ID:           i.ID,
		Scope:        scope,
		TargetID:     i.TargetID,
		SceneNum:     i.SceneNum,
		ParagraphIdx: max(i.ParagraphIdx, 0),
		Quote:        i.Quote,
		Kind:         "lint",
		Severity:     i.Severity,
		Author:       i.Check,
		Body:         i.Message,
		Status:       core.CommentOpen,
		CreatedAt:    i.CreatedAt,
	}
}

// Sidecar stores persisted lint issues for a novel project.
type Sidecar struct {
	Version   int       `json:"version"`
	UpdatedAt time.Time `json:"updatedAt"`
	Issues    []Issue   `json:"issues"`
}

// LoadSidecar reads .novel/lint.json if present; returns an empty sidecar when missing.
func LoadSidecar(projectRoot string) (*Sidecar, error) {
	if projectRoot == "" {
		return &Sidecar{Version: sidecarVersion}, nil
	}
	path := filepath.Join(projectRoot, SidecarRelPath)
	raw, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return &Sidecar{Version: sidecarVersion}, nil
		}
		return nil, fmt.Errorf("lint: read sidecar: %w", err)
	}
	var sc Sidecar
	if err := json.Unmarshal(raw, &sc); err != nil {
		return nil, fmt.Errorf("lint: parse sidecar: %w", err)
	}
	if sc.Version == 0 {
		sc.Version = sidecarVersion
	}
	return &sc, nil
}

// SaveSidecar atomically writes .novel/lint.json.
func SaveSidecar(projectRoot string, sc *Sidecar) error {
	if projectRoot == "" || sc == nil {
		return nil
	}
	sc.Version = sidecarVersion
	sc.UpdatedAt = time.Now().UTC()
	data, err := json.MarshalIndent(sc, "", "  ")
	if err != nil {
		return fmt.Errorf("lint: marshal sidecar: %w", err)
	}
	data = append(data, '\n')
	return storage.WriteFileAtomic(filepath.Join(projectRoot, SidecarRelPath), data, sidecarPerm)
}

// UpdateSidecarForScenes anchors Vale and native findings for scenes, merges them into
// any existing .novel/lint.json (replacing only the audited scene IDs), and saves atomically.
func UpdateSidecarForScenes(
	projectRoot string,
	scenes []core.Scene,
	valeRep ValeReport,
	includeDialogue bool,
) (int, error) {
	if projectRoot == "" || len(scenes) == 0 {
		return 0, nil
	}
	_, spans := JoinScenesForLint(scenes)
	fresh := AnchorScenesFindings(spans, valeRep, includeDialogue)
	existing, err := LoadSidecar(projectRoot)
	if err != nil {
		return 0, err
	}
	ids := make([]string, 0, len(scenes))
	for _, sc := range scenes {
		ids = append(ids, sc.ID)
	}
	merged := MergeSidecarScope(existing, ids, fresh)
	if err := SaveSidecar(projectRoot, merged); err != nil {
		return 0, err
	}
	return len(fresh), nil
}

// MergeSidecarScope replaces issues belonging to auditedSceneIDs with fresh issues while
// preserving issues from other scenes.
func MergeSidecarScope(existing *Sidecar, auditedSceneIDs []string, fresh []Issue) *Sidecar {
	replaced := make(map[string]bool, len(auditedSceneIDs))
	for _, id := range auditedSceneIDs {
		if id != "" {
			replaced[id] = true
		}
	}
	var merged []Issue
	if existing != nil {
		for _, iss := range existing.Issues {
			if !replaced[iss.TargetID] {
				merged = append(merged, iss)
			}
		}
	}
	merged = append(merged, fresh...)
	slices.SortFunc(merged, func(a, b Issue) int {
		if a.SceneNum != b.SceneNum {
			return a.SceneNum - b.SceneNum
		}
		if a.ParagraphIdx != b.ParagraphIdx {
			return a.ParagraphIdx - b.ParagraphIdx
		}
		if a.Source != b.Source {
			return strings.Compare(a.Source, b.Source)
		}
		return strings.Compare(a.ID, b.ID)
	})
	return &Sidecar{
		Version:   sidecarVersion,
		UpdatedAt: time.Now().UTC(),
		Issues:    merged,
	}
}

// SceneLineSpan tracks the 1-based inclusive line range of a scene inside a combined plain-text buffer.
type SceneLineSpan struct {
	Scene     core.Scene
	StartLine int
	EndLine   int
}

// JoinScenesForLint joins scenes with blank lines and returns the combined plain text plus
// each scene's 1-based line span for accurate Vale finding attribution.
func JoinScenesForLint(scenes []core.Scene) (string, []SceneLineSpan) {
	if len(scenes) == 0 {
		return "", nil
	}
	var sb strings.Builder
	spans := make([]SceneLineSpan, 0, len(scenes))
	curLine := 1
	for i, sc := range scenes {
		if i > 0 {
			sb.WriteString("\n\n")
			curLine += 2
		}
		lineCount := strings.Count(sc.PlainText, "\n") + 1
		spans = append(spans, SceneLineSpan{
			Scene:     sc,
			StartLine: curLine,
			EndLine:   curLine + lineCount - 1,
		})
		sb.WriteString(sc.PlainText)
		curLine += lineCount - 1
	}
	return sb.String(), spans
}

// AnchorScenesFindings converts Vale findings (against joined scenes) and per-scene native
// AI/fingerprint diagnostics into paragraph-anchored Issues.
func AnchorScenesFindings(
	spans []SceneLineSpan,
	valeRep ValeReport,
	includeDialogue bool,
) []Issue {
	now := time.Now().UTC()
	seen := make(map[string]bool)
	var out []Issue

	addUnique := func(iss Issue) {
		key := fmt.Sprintf("%s|%d|%s|%s|%s", iss.TargetID, iss.ParagraphIdx, iss.Source, iss.Check, iss.Quote)
		if seen[key] {
			return
		}
		seen[key] = true
		iss.ID = deterministicIssueID(key)
		iss.CreatedAt = now
		out = append(out, iss)
	}

	paraMaps := make([][]paraLineRange, len(spans))
	for i, sp := range spans {
		paraMaps[i] = buildParaLineRanges(sp.Scene)
		for _, iss := range anchorNativeScene(sp.Scene, includeDialogue) {
			addUnique(iss)
		}
	}

	for _, f := range valeRep.Findings {
		spIdx := findSceneSpanForLine(spans, f.Line)
		if spIdx < 0 {
			continue
		}
		sp := spans[spIdx]
		relLine := f.Line - sp.StartLine + 1
		pIdx := findParaForLine(paraMaps[spIdx], relLine, sp.Scene.Paragraphs, f.Match)
		addUnique(Issue{
			TargetID:     sp.Scene.ID,
			SceneNum:     sp.Scene.GlobalNum,
			ParagraphIdx: pIdx,
			Quote:        strings.TrimSpace(f.Match),
			Source:       "vale",
			Check:        f.Check,
			Severity:     nonEmptySeverity(f.Severity),
			Message:      f.Message,
		})
	}
	return out
}

func anchorNativeScene(sc core.Scene, includeDialogue bool) []Issue {
	var out []Issue
	for _, p := range sc.Paragraphs {
		text := p.PlainText
		if !includeDialogue {
			text = MaskDialogueKeepOffsets(text)
		}
		for _, rule := range aiPatterns {
			matches := rule.rx.FindAllString(text, -1)
			for _, m := range matches {
				out = append(out, Issue{
					TargetID:     sc.ID,
					SceneNum:     sc.GlobalNum,
					ParagraphIdx: p.Index,
					Quote:        strings.TrimSpace(m),
					Source:       "native",
					Check:        "ai:" + rule.name,
					Severity:     "warning",
					Message:      fmt.Sprintf("AI pattern %q (%s)", strings.TrimSpace(m), rule.name),
				})
			}
		}
	}
	rep := AnalyzeNative(sc.PlainText, includeDialogue)
	if rep.Fingerprint != nil {
		for _, h := range rep.Fingerprint.Hotspots {
			pIdx := h.ParagraphIndex
			if pIdx >= 0 && pIdx < len(sc.Paragraphs) {
				pIdx = sc.Paragraphs[pIdx].Index
			}
			out = append(out, Issue{
				TargetID:     sc.ID,
				SceneNum:     sc.GlobalNum,
				ParagraphIdx: pIdx,
				Source:       "fingerprint",
				Check:        "fingerprint:hotspot",
				Severity:     nonEmptySeverity(h.RiskLevel),
				Message: fmt.Sprintf(
					"AI-fingerprint hotspot (%s, score=%d): %s",
					h.RiskLevel, h.Score, strings.Join(h.Signals, ", "),
				),
			})
		}
	}
	return out
}

type paraLineRange struct {
	paraIdx   int
	startLine int
	endLine   int
}

func buildParaLineRanges(sc core.Scene) []paraLineRange {
	if len(sc.Paragraphs) == 0 {
		return nil
	}
	ranges := make([]paraLineRange, 0, len(sc.Paragraphs))
	cursor := 0
	line := 1
	for _, p := range sc.Paragraphs {
		idx := strings.Index(sc.PlainText[cursor:], p.PlainText)
		if idx < 0 {
			ranges = append(ranges, paraLineRange{paraIdx: p.Index, startLine: line, endLine: line})
			continue
		}
		gap := sc.PlainText[cursor : cursor+idx]
		line += strings.Count(gap, "\n")
		pLines := strings.Count(p.PlainText, "\n")
		start := line
		end := line + pLines
		ranges = append(ranges, paraLineRange{paraIdx: p.Index, startLine: start, endLine: end})
		line = end
		cursor += idx + len(p.PlainText)
	}
	return ranges
}

func findSceneSpanForLine(spans []SceneLineSpan, line int) int {
	for i, sp := range spans {
		if line >= sp.StartLine && line <= sp.EndLine {
			return i
		}
	}
	return -1
}

func findParaForLine(ranges []paraLineRange, relLine int, paras []core.Paragraph, match string) int {
	for _, r := range ranges {
		if relLine >= r.startLine && relLine <= r.endLine {
			return r.paraIdx
		}
	}
	if m := strings.TrimSpace(match); m != "" {
		for _, p := range paras {
			if strings.Contains(p.PlainText, m) {
				return p.Index
			}
		}
	}
	return -1
}

func deterministicIssueID(key string) string {
	sum := sha256.Sum256([]byte(key))
	return "lnt-" + hex.EncodeToString(sum[:])[:idHashPrefix]
}

func nonEmptySeverity(s string) string {
	if strings.TrimSpace(s) == "" {
		return "warning"
	}
	return s
}
