package setting

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/darkliquid/novel/pkg/core"
	"github.com/darkliquid/novel/pkg/lock"
	"github.com/darkliquid/novel/pkg/snapshot"
	"github.com/darkliquid/novel/pkg/storage"
)

const (
	promoteLockResource = "setting:promote"
	promoteSnapshotKind = "pre-setting-promote"
	minDivergentSources = 2
)

// PromoteOptions configures selective promotion of analyzed candidates into a shared setting.
type PromoteOptions struct {
	Candidates   []PromoteCandidate
	KeepOverlays bool
	DryRun       bool
	ForceMerge   bool
}

// PromoteResult summarizes the effects (or planned effects for DryRun) of Promote.
type PromoteResult struct {
	DryRun        bool              `json:"dryRun"`
	PromotedCount int               `json:"promotedCount"`
	MergedIDs     map[string]string `json:"mergedIds,omitempty"`
	Snapshots     map[string]string `json:"snapshots,omitempty"`
	RemovedLocal  []string          `json:"removedLocal,omitempty"`
}

type preparedPromotion struct {
	notes          []core.Note
	rewritesByBook map[string]map[string]string
	affectedBooks  []string
	removedLocal   []string
	mergedIDs      map[string]string
}

type loadedCandidateSource struct {
	source CandidateSource
	note   core.Note
}

// Promote selectively promotes opts.Candidates into s's notes/ directory,
// optionally rewrites local ID references in affected member books, creates
// pre-setting-promote snapshots, and removes redundant local note files unless
// opts.KeepOverlays is set. When opts.DryRun is true, no files are modified.
func (s *Setting) Promote(opts PromoteOptions) (*PromoteResult, error) {
	result := &PromoteResult{DryRun: opts.DryRun}
	if len(opts.Candidates) == 0 {
		return result, nil
	}

	prep, err := s.preparePromotion(opts)
	if err != nil {
		return nil, err
	}

	result.PromotedCount = len(prep.notes)
	if len(prep.mergedIDs) > 0 {
		result.MergedIDs = prep.mergedIDs
	}
	if len(prep.removedLocal) > 0 {
		result.RemovedLocal = prep.removedLocal
	}
	if opts.DryRun {
		return result, nil
	}

	lockMgr := lock.NewManager(s.Root)
	err = lockMgr.WithLock(context.Background(), promoteLockResource, func() error {
		return s.applyPromotion(prep, result)
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

func (s *Setting) preparePromotion(opts PromoteOptions) (*preparedPromotion, error) {
	prep := &preparedPromotion{
		notes:          make([]core.Note, 0, len(opts.Candidates)),
		rewritesByBook: make(map[string]map[string]string),
		mergedIDs:      make(map[string]string),
	}
	affectedSeen := make(map[string]bool)
	removedSeen := make(map[string]bool)

	for _, cand := range opts.Candidates {
		loaded, err := loadCandidateSources(cand)
		if err != nil {
			return nil, err
		}
		if !opts.ForceMerge {
			if err := checkDivergentCandidateTitles(cand.CanonicalID, loaded); err != nil {
				return nil, err
			}
		}
		unified, err := buildUnifiedNote(cand, loaded)
		if err != nil {
			return nil, err
		}
		prep.notes = append(prep.notes, unified)

		for _, item := range loaded {
			recordCandidateSource(prep, item.source, unified.ID, opts.KeepOverlays, affectedSeen, removedSeen)
		}
	}

	slices.Sort(prep.affectedBooks)
	slices.Sort(prep.removedLocal)
	return prep, nil
}

func recordCandidateSource(
	prep *preparedPromotion,
	src CandidateSource,
	canonicalID string,
	keepOverlays bool,
	affectedSeen map[string]bool,
	removedSeen map[string]bool,
) {
	cleanBookRoot := ""
	if strings.TrimSpace(src.BookRoot) != "" {
		cleanBookRoot = filepath.Clean(src.BookRoot)
	}
	if cleanBookRoot != "" && !affectedSeen[cleanBookRoot] {
		affectedSeen[cleanBookRoot] = true
		prep.affectedBooks = append(prep.affectedBooks, cleanBookRoot)
	}
	if src.NoteID != "" && src.NoteID != canonicalID {
		prep.mergedIDs[src.NoteID] = canonicalID
		if cleanBookRoot != "" {
			if prep.rewritesByBook[cleanBookRoot] == nil {
				prep.rewritesByBook[cleanBookRoot] = make(map[string]string)
			}
			prep.rewritesByBook[cleanBookRoot][src.NoteID] = canonicalID
		}
	}
	if keepOverlays || src.FilePath == "" || cleanBookRoot == "" {
		return
	}
	cleanFile := filepath.Clean(src.FilePath)
	if isPathInsideDir(cleanFile, cleanBookRoot) && !removedSeen[cleanFile] {
		removedSeen[cleanFile] = true
		prep.removedLocal = append(prep.removedLocal, cleanFile)
	}
}

func (s *Setting) applyPromotion(prep *preparedPromotion, result *PromoteResult) error {
	projectsByRoot := make(map[string]*storage.Project, len(prep.affectedBooks))
	if len(prep.affectedBooks) > 0 {
		result.Snapshots = make(map[string]string, len(prep.affectedBooks))
	}
	for _, bookRoot := range prep.affectedBooks {
		proj, err := storage.OpenProject(bookRoot)
		if err != nil {
			return fmt.Errorf("setting: open member book %q: %w", bookRoot, err)
		}
		info, err := snapshot.CreateSnapshot(proj, promoteSnapshotKind)
		if err != nil {
			return fmt.Errorf("setting: snapshot book %q: %w", bookRoot, err)
		}
		projectsByRoot[bookRoot] = proj
		result.Snapshots[bookIdentifier(proj)] = info.Name
	}

	for _, note := range prep.notes {
		raw, err := storage.RenderNoteMarkdown(note)
		if err != nil {
			return fmt.Errorf("setting: render note %q: %w", note.ID, err)
		}
		target := filepath.Join(s.Root, "notes", string(note.Type), note.ID+".md")
		if err := storage.WriteFileAtomic(target, raw, settingFilePerm); err != nil {
			return fmt.Errorf("setting: write promoted note %q: %w", note.ID, err)
		}
	}

	for _, bookRoot := range slices.Sorted(maps.Keys(prep.rewritesByBook)) {
		rewrites := prep.rewritesByBook[bookRoot]
		if len(rewrites) == 0 {
			continue
		}
		if err := rewriteBookEdges(bookRoot, rewrites); err != nil {
			return err
		}
		if err := rewriteBookScenes(projectsByRoot[bookRoot], bookRoot, rewrites); err != nil {
			return err
		}
	}

	for _, path := range prep.removedLocal {
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("setting: remove redundant local note %q: %w", path, err)
		}
	}
	return nil
}

func loadCandidateSources(cand PromoteCandidate) ([]loadedCandidateSource, error) {
	if len(cand.Sources) == 0 {
		return nil, fmt.Errorf("setting: promote candidate %q has no sources", cand.Title)
	}
	loaded := make([]loadedCandidateSource, 0, len(cand.Sources))
	for _, src := range cand.Sources {
		notePath := src.FilePath
		if strings.TrimSpace(notePath) == "" && strings.TrimSpace(src.BookRoot) != "" &&
			strings.TrimSpace(src.NoteID) != "" {
			noteType := cand.Type
			if noteType == "" {
				noteType = core.NoteTypeIdea
			}
			notePath = filepath.Join(src.BookRoot, "notes", string(noteType), src.NoteID+".md")
			src.FilePath = notePath
		}
		raw, err := os.ReadFile(notePath)
		if err != nil {
			return nil, fmt.Errorf("setting: read source note %q: %w", notePath, err)
		}
		idFallback := src.NoteID
		if idFallback == "" {
			idFallback = strings.TrimSuffix(filepath.Base(notePath), ".md")
		}
		note, err := storage.ParseNoteMarkdown(idFallback, raw)
		if err != nil {
			return nil, fmt.Errorf("setting: parse source note %q: %w", notePath, err)
		}
		if note.Type == "" {
			note.Type = cand.Type
		}
		loaded = append(loaded, loadedCandidateSource{
			source: src,
			note:   note,
		})
	}
	return loaded, nil
}

func buildUnifiedNote(cand PromoteCandidate, loaded []loadedCandidateSource) (core.Note, error) {
	primaryIdx := selectPrimarySourceIndex(cand.PrimaryBook, loaded)
	primary := loaded[primaryIdx].note

	noteType := firstNonEmptyNoteType(cand.Type, primary.Type, core.NoteTypeIdea)
	title := firstNonEmptyString(cand.Title, primary.Title)
	if title == "" {
		return core.Note{}, errors.New("setting: promote candidate title is required")
	}
	canonicalID := firstNonEmptyString(cand.CanonicalID, primary.ID, storage.Slugify(title))

	merged := core.Note{
		ID:           canonicalID,
		Type:         noteType,
		Title:        title,
		Aliases:      slices.Clone(cand.Aliases),
		Fields:       make(map[string]string),
		SettingScope: primary.SettingScope,
	}

	// Merge non-primary sources first so the primary book takes precedence on conflicting fields.
	for i, item := range loaded {
		if i != primaryIdx {
			mergeSourceNote(&merged, item.note)
		}
	}
	mergeSourceNote(&merged, primary)

	merged.Aliases = dedupStringsFold(merged.Aliases)
	merged.ContextualAliases = dedupStringsFold(merged.ContextualAliases)
	merged.Assets = dedupStringsFold(merged.Assets)
	merged.CanonLock = dedupStringsFold(merged.CanonLock)
	if len(merged.Fields) == 0 {
		merged.Fields = nil
	}
	merged.Body = resolveUnifiedBody(primary.Body, loaded)
	return merged, nil
}

func checkDivergentCandidateTitles(canonicalID string, loaded []loadedCandidateSource) error {
	if len(loaded) < minDivergentSources {
		return nil
	}
	base := loaded[0].note
	for _, other := range loaded[1:] {
		if notesShareTitleOrAlias(base, other.note) {
			continue
		}
		idLabel := canonicalID
		if idLabel == "" {
			idLabel = base.ID
		}
		return fmt.Errorf(
			"setting: promote candidate %q merges divergent note titles (%q vs %q); pass --force-merge to override",
			idLabel, base.Title, other.note.Title,
		)
	}
	return nil
}

func notesShareTitleOrAlias(a, b core.Note) bool {
	if strings.EqualFold(strings.TrimSpace(a.Title), strings.TrimSpace(b.Title)) {
		return true
	}
	aNames := collectNoteLowerNames(a)
	for bn := range collectNoteLowerNames(b) {
		if aNames[bn] {
			return true
		}
	}
	return false
}

func collectNoteLowerNames(n core.Note) map[string]bool {
	out := make(map[string]bool)
	if t := strings.ToLower(strings.TrimSpace(n.Title)); t != "" {
		out[t] = true
	}
	for _, al := range n.Aliases {
		if t := strings.ToLower(strings.TrimSpace(al)); t != "" {
			out[t] = true
		}
	}
	return out
}

func selectPrimarySourceIndex(primaryBook string, loaded []loadedCandidateSource) int {
	for i, item := range loaded {
		if primaryBook != "" && item.source.BookID == primaryBook {
			return i
		}
	}
	return 0
}

func mergeSourceNote(dst *core.Note, src core.Note) {
	dst.Aliases = append(dst.Aliases, src.Aliases...)
	dst.ContextualAliases = append(dst.ContextualAliases, src.ContextualAliases...)
	dst.Assets = append(dst.Assets, src.Assets...)
	dst.CanonLock = append(dst.CanonLock, src.CanonLock...)
	dst.InjectInContext = dst.InjectInContext || src.InjectInContext
	if dst.SettingScope == "" && src.SettingScope != "" {
		dst.SettingScope = src.SettingScope
	}
	for k, v := range src.Fields {
		if strings.TrimSpace(v) != "" {
			dst.Fields[k] = v
		}
	}
}

func resolveUnifiedBody(primaryBody string, loaded []loadedCandidateSource) string {
	if strings.TrimSpace(primaryBody) != "" {
		return primaryBody
	}
	for _, item := range loaded {
		if strings.TrimSpace(item.note.Body) != "" {
			return item.note.Body
		}
	}
	return primaryBody
}

func firstNonEmptyNoteType(values ...core.NoteType) core.NoteType {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}

func firstNonEmptyString(values ...string) string {
	for _, v := range values {
		if trimmed := strings.TrimSpace(v); trimmed != "" {
			return trimmed
		}
	}
	return ""
}

func rewriteBookEdges(bookRoot string, rewrites map[string]string) error {
	edgesPath := filepath.Join(bookRoot, "links", "edges.jsonl")
	raw, err := os.ReadFile(edgesPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return fmt.Errorf("setting: read edges %q: %w", edgesPath, err)
	}

	var edges []core.Edge
	changed := false
	sc := bufio.NewScanner(bytes.NewReader(raw))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var edge core.Edge
		if err := json.Unmarshal([]byte(line), &edge); err != nil {
			return fmt.Errorf("setting: parse edge in %q: %w", edgesPath, err)
		}
		if next, ok := rewrites[edge.From]; ok && next != edge.From {
			edge.From = next
			changed = true
		}
		if next, ok := rewrites[edge.To]; ok && next != edge.To {
			edge.To = next
			changed = true
		}
		edges = append(edges, edge)
	}
	if err := sc.Err(); err != nil {
		return fmt.Errorf("setting: scan edges %q: %w", edgesPath, err)
	}
	if !changed {
		return nil
	}

	var buf bytes.Buffer
	for _, edge := range edges {
		b, err := json.Marshal(edge)
		if err != nil {
			return fmt.Errorf("setting: marshal edge: %w", err)
		}
		buf.Write(b)
		buf.WriteByte('\n')
	}
	return storage.WriteFileAtomic(edgesPath, buf.Bytes(), settingFilePerm)
}

func rewriteBookScenes(proj *storage.Project, bookRoot string, rewrites map[string]string) error {
	scenesDir := filepath.Join(bookRoot, "scenes")
	entries, err := os.ReadDir(scenesDir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return fmt.Errorf("setting: read scenes dir %q: %w", scenesDir, err)
	}

	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		chapterID := strings.TrimSuffix(entry.Name(), ".json")
		sheets, err := proj.LoadSceneSheets(chapterID)
		if err != nil {
			return fmt.Errorf("setting: load scene sheets %q: %w", chapterID, err)
		}
		if !rewriteSceneSheets(sheets, rewrites) {
			continue
		}
		if err := proj.SaveSceneSheets(chapterID, sheets); err != nil {
			return fmt.Errorf("setting: save rewritten scene sheets %q: %w", chapterID, err)
		}
	}
	return nil
}

func rewriteSceneSheets(sheets []core.SceneSheet, rewrites map[string]string) bool {
	changed := false
	for i := range sheets {
		if next, ok := rewrites[sheets[i].LocationID]; ok && next != sheets[i].LocationID {
			sheets[i].LocationID = next
			changed = true
		}
		if next, ok := rewrites[sheets[i].POV]; ok && next != sheets[i].POV {
			sheets[i].POV = next
			changed = true
		}
		for j, castID := range sheets[i].CastIDs {
			if next, ok := rewrites[castID]; ok && next != castID {
				sheets[i].CastIDs[j] = next
				changed = true
			}
		}
	}
	return changed
}

func isPathInsideDir(path, dir string) bool {
	cleanPath := filepath.Clean(path)
	cleanDir := filepath.Clean(dir)
	rel, err := filepath.Rel(cleanDir, cleanPath)
	if err != nil {
		return false
	}
	return rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}
