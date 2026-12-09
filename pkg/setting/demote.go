package setting

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/darkliquid/novel/pkg/snapshot"
	"github.com/darkliquid/novel/pkg/storage"
)

// DemoteOptions configures moving over-promoted notes from a shared setting back
// to a target book/series directory or their original paths in a promote plan.
type DemoteOptions struct {
	NoteIDs      []string
	TargetRoot   string
	FromPlanPath string
	DryRun       bool
}

// DemotedNote records one note demoted from setting scope to a destination path.
type DemotedNote struct {
	ID          string `json:"id"`
	Type        string `json:"type"`
	FromPath    string `json:"fromPath"`
	ToPath      string `json:"toPath"`
	RemovedOnly bool   `json:"removedOnly,omitempty"`
}

// DemoteResult summarizes the effects (or planned effects for DryRun) of Demote.
type DemoteResult struct {
	DryRun  bool          `json:"dryRun"`
	Demoted []DemotedNote `json:"demoted"`
	Skipped []string      `json:"skipped,omitempty"`
}

// Demote safely moves selected notes out of s's notes/ directory back into
// opts.TargetRoot (or original paths from opts.FromPlanPath). If the destination
// file already exists, Demote removes the redundant setting copy without
// clobbering the destination.
func (s *Setting) Demote(opts DemoteOptions) (*DemoteResult, error) {
	if len(opts.NoteIDs) == 0 {
		return nil, errors.New("setting: demote requires at least one note ID")
	}
	planOrigins := make(map[string]string)
	if strings.TrimSpace(opts.FromPlanPath) != "" {
		cands, err := LoadPromotePlan(opts.FromPlanPath)
		if err != nil {
			return nil, err
		}
		for _, c := range cands {
			if c.CanonicalID != "" && len(c.Sources) > 0 && strings.TrimSpace(c.Sources[0].FilePath) != "" {
				planOrigins[c.CanonicalID] = filepath.Clean(c.Sources[0].FilePath)
			}
		}
	}
	if strings.TrimSpace(opts.TargetRoot) == "" && len(planOrigins) == 0 {
		return nil, errors.New("setting: demote requires --to <book-or-series-dir> or --from-plan <promote-plan.yaml>")
	}

	res := &DemoteResult{DryRun: opts.DryRun}
	for _, rawID := range opts.NoteIDs {
		id := strings.TrimSpace(rawID)
		if id == "" {
			continue
		}
		item, found, err := s.demoteSingleNote(id, opts.TargetRoot, planOrigins, opts.DryRun)
		if err != nil {
			return nil, err
		}
		if !found {
			res.Skipped = append(res.Skipped, id)
			continue
		}
		res.Demoted = append(res.Demoted, item)
	}
	slices.Sort(res.Skipped)
	return res, nil
}

func (s *Setting) demoteSingleNote(
	id, targetRoot string,
	planOrigins map[string]string,
	dryRun bool,
) (DemotedNote, bool, error) {
	srcPath, noteType, found, err := findSettingNoteFile(s.Root, id)
	if err != nil {
		return DemotedNote{}, false, err
	}
	if !found {
		return DemotedNote{}, false, nil
	}
	dstPath, err := resolveDemoteDestination(id, noteType, targetRoot, planOrigins)
	if err != nil {
		return DemotedNote{}, false, err
	}
	_, statErr := os.Stat(dstPath)
	dstExists := statErr == nil
	item := DemotedNote{
		ID:          id,
		Type:        noteType,
		FromPath:    srcPath,
		ToPath:      dstPath,
		RemovedOnly: dstExists,
	}
	if dryRun {
		return item, true, nil
	}
	if err := executeDemoteMove(srcPath, dstPath, dstExists); err != nil {
		return DemotedNote{}, false, err
	}
	return item, true, nil
}

func resolveDemoteDestination(id, noteType, targetRoot string, planOrigins map[string]string) (string, error) {
	if orig, ok := planOrigins[id]; ok {
		return orig, nil
	}
	absTarget, err := filepath.Abs(targetRoot)
	if err != nil {
		return "", fmt.Errorf("setting: resolve target %q: %w", targetRoot, err)
	}
	return filepath.Join(absTarget, "notes", noteType, id+".md"), nil
}

func executeDemoteMove(srcPath, dstPath string, dstExists bool) error {
	if !dstExists {
		raw, err := os.ReadFile(srcPath)
		if err != nil {
			return fmt.Errorf("setting: read setting note %q: %w", srcPath, err)
		}
		if err := storage.WriteFileAtomic(dstPath, raw, settingFilePerm); err != nil {
			return fmt.Errorf("setting: write demoted note %q: %w", dstPath, err)
		}
	}
	if err := os.Remove(srcPath); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("setting: remove demoted setting note %q: %w", srcPath, err)
	}
	return nil
}

func findSettingNoteFile(settingRoot, id string) (string, string, bool, error) {
	notesDir := filepath.Join(settingRoot, "notes")
	entries, err := os.ReadDir(notesDir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", "", false, nil
		}
		return "", "", false, err
	}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		candidate := filepath.Join(notesDir, e.Name(), id+".md")
		if _, statErr := os.Stat(candidate); statErr == nil {
			return candidate, e.Name(), true, nil
		}
	}
	return "", "", false, nil
}

// SnapshotAll creates a coordinated snapshot across all member books in s.
func (s *Setting) SnapshotAll(kind string) (map[string]string, error) {
	if strings.TrimSpace(kind) == "" {
		kind = "m"
	}
	books, err := s.OpenMemberBooks()
	if err != nil {
		return nil, err
	}
	out := make(map[string]string, len(books))
	for _, proj := range books {
		info, err := snapshot.CreateSnapshot(proj, kind)
		if err != nil {
			return out, fmt.Errorf("setting: snapshot book %q: %w", proj.Root, err)
		}
		out[bookIdentifier(proj)] = info.Name
	}
	return out, nil
}
