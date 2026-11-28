package sync

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/darkliquid/novel-mcp/pkg/attribution"
	"github.com/darkliquid/novel-mcp/pkg/bible"
	"github.com/darkliquid/novel-mcp/pkg/comments"
	"github.com/darkliquid/novel-mcp/pkg/core"
	"github.com/darkliquid/novel-mcp/pkg/storage"
)

// mergeTrees merges theirs into ours relative to base (may be nil on first sync)
// across manifest, chapters, notes, edges, comments, attribution shards, and auxiliary data.
func mergeTrees(baseProj, oursProj, theirsProj *storage.Project, res *Result) error {
	mergeManifest(baseProj, oursProj, theirsProj)

	chMerged, conflicts, err := mergeChapters(baseProj, oursProj, theirsProj)
	if err != nil {
		return err
	}
	res.ChaptersMerged = chMerged
	res.Conflicts = append(res.Conflicts, conflicts...)

	notesMerged, err := mergeNotesAndEdges(baseProj, oursProj, theirsProj)
	if err != nil {
		return err
	}
	res.NotesMerged = notesMerged

	if err := mergeComments(oursProj, theirsProj); err != nil {
		return err
	}

	attrMerged, err := mergeAttributionShards(oursProj, theirsProj)
	if err != nil {
		return err
	}
	res.AttributionMerged = attrMerged

	mergeMissingSubdirFiles(theirsProj.Root, oursProj.Root, []string{"scenes", "outlines", "assets"})

	_, _ = oursProj.RecalcWordCount()
	return nil
}

func mergeManifest(_ *storage.Project, ours, theirs *storage.Project) {
	seen := make(map[string]bool, len(ours.Manifest.ChapterOrder))
	for _, id := range ours.Manifest.ChapterOrder {
		seen[id] = true
	}
	for _, id := range theirs.Manifest.ChapterOrder {
		if !seen[id] {
			ours.Manifest.ChapterOrder = append(ours.Manifest.ChapterOrder, id)
			seen[id] = true
		}
		if t := theirs.Manifest.ChapterTitles[id]; t != "" && ours.Manifest.ChapterTitles[id] == "" {
			ours.Manifest.ChapterTitles[id] = t
		}
		if n := theirs.Manifest.ChapterNotes[id]; n != "" && ours.Manifest.ChapterNotes[id] == "" {
			ours.Manifest.ChapterNotes[id] = n
		}
	}
	if theirs.Manifest.Modified > ours.Manifest.Modified && theirs.Manifest.Title != "" {
		ours.Manifest.Title = theirs.Manifest.Title
	}
	// Preserve local sync config and local LastPosition.
	_ = ours.SaveManifest()
}

func mergeChapters(base, ours, theirs *storage.Project) (int, []string, error) {
	baseMap := mapChaptersByID(base)
	oursMap := mapChaptersByID(ours)
	theirsMap := mapChaptersByID(theirs)

	allIDs := unionKeys(oursMap, theirsMap)
	mergedCount := 0
	var conflictMsgs []string

	for _, chID := range allIDs {
		bCh, hasBase := baseMap[chID]
		oCh, hasOurs := oursMap[chID]
		tCh, hasTheirs := theirsMap[chID]

		merged, conflicts, mErr := mergeOneChapter(ours, chID, hasBase, hasOurs, hasTheirs, bCh, oCh, tCh)
		if mErr != nil {
			return mergedCount, conflictMsgs, mErr
		}
		if merged {
			mergedCount++
		}
		conflictMsgs = append(conflictMsgs, conflicts...)
	}
	return mergedCount, conflictMsgs, nil
}

func mergeOneChapter(
	ours *storage.Project,
	chID string,
	hasBase, hasOurs, hasTheirs bool,
	bCh, oCh, tCh core.Chapter,
) (bool, []string, error) {
	switch {
	case !hasOurs && hasTheirs:
		if _, err := ours.SaveChapter(chID, tCh.Scenes); err != nil {
			return false, nil, err
		}
		return true, nil, nil
	case !hasOurs || !hasTheirs:
		return false, nil, nil
	case oCh.ContentHash == tCh.ContentHash:
		return false, nil, nil
	case hasBase && oCh.ContentHash == bCh.ContentHash:
		if _, err := ours.SaveChapter(chID, tCh.Scenes); err != nil {
			return false, nil, err
		}
		return true, nil, nil
	case hasBase && tCh.ContentHash == bCh.ContentHash:
		return false, nil, nil
	}

	mergedScenes, chConflicts := threeWayMergeChapter(bCh, oCh, tCh)
	if _, err := ours.SaveChapter(chID, mergedScenes); err != nil {
		return false, nil, err
	}
	for _, msg := range chConflicts {
		_, _ = comments.AddComment(ours, core.Comment{
			Scope:    core.ScopeChapter,
			TargetID: chID,
			Kind:     "sync_conflict",
			Severity: "tier1_structural",
			Author:   "novel-sync",
			Body:     msg,
		})
	}
	return true, chConflicts, nil
}

func threeWayMergeChapter(baseCh, oursCh, theirsCh core.Chapter) ([]core.Scene, []string) {
	maxScenes := max(len(oursCh.Scenes), len(theirsCh.Scenes))
	out := make([]core.Scene, 0, maxScenes)
	var conflicts []string

	for sIdx := range maxScenes {
		var bSc, oSc, tSc core.Scene
		if sIdx < len(baseCh.Scenes) {
			bSc = baseCh.Scenes[sIdx]
		}
		hasOurs := sIdx < len(oursCh.Scenes)
		hasTheirs := sIdx < len(theirsCh.Scenes)
		if hasOurs {
			oSc = oursCh.Scenes[sIdx]
		}
		if hasTheirs {
			tSc = theirsCh.Scenes[sIdx]
		}
		switch {
		case !hasOurs && hasTheirs:
			out = append(out, tSc)
		case hasOurs && !hasTheirs:
			out = append(out, oSc)
		default:
			mergedParas, scConflicts := mergeSceneParagraphs(
				oursCh.ID,
				sIdx+1,
				bSc.Paragraphs,
				oSc.Paragraphs,
				tSc.Paragraphs,
			)
			oSc.Paragraphs = mergedParas
			out = append(out, oSc)
			conflicts = append(conflicts, scConflicts...)
		}
	}
	return out, conflicts
}

func mergeSceneParagraphs(
	chID string,
	sceneInChap int,
	baseParas, oursParas, theirsParas []core.Paragraph,
) ([]core.Paragraph, []string) {
	maxP := max(len(oursParas), len(theirsParas))
	var out []core.Paragraph
	var conflicts []string

	for i := range maxP {
		var bH, oH, tH string
		var bPlain string
		if i < len(baseParas) {
			bH = baseParas[i].HTML
			bPlain = baseParas[i].PlainText
		}
		hasO := i < len(oursParas)
		hasT := i < len(theirsParas)
		if hasO {
			oH = oursParas[i].HTML
		}
		if hasT {
			tH = theirsParas[i].HTML
		}

		switch {
		case !hasO && hasT:
			out = append(out, theirsParas[i])
		case hasO && !hasT:
			out = append(out, oursParas[i])
		case oH == tH:
			out = append(out, oursParas[i])
		case oH == bH:
			out = append(out, theirsParas[i])
		case tH == bH:
			out = append(out, oursParas[i])
		default:
			// True same-paragraph conflict: preserve both versions sequentially (never inject Git conflict syntax).
			out = append(out, oursParas[i], theirsParas[i])
			conflicts = append(conflicts, fmt.Sprintf(
				"%s#s%d paragraph %d modified concurrently (base: %.60q); preserved both versions sequentially",
				chID, sceneInChap, i+1, bPlain,
			))
		}
	}
	return out, conflicts
}

func mergeNotesAndEdges(base, ours, theirs *storage.Project) (int, error) {
	og, err := bible.LoadGraph(ours)
	if err != nil {
		return 0, err
	}
	tg, err := bible.LoadGraph(theirs)
	if err != nil {
		return 0, err
	}
	var baseNotes map[string]core.Note
	if base != nil {
		if bg, bErr := bible.LoadGraph(base); bErr == nil {
			baseNotes = bg.Notes
		}
	}

	mergedCount := 0
	for _, tn := range bible.ListNotes(tg, "") {
		on, exists := og.Notes[tn.ID]
		if !exists {
			if _, err := bible.UpsertNote(ours, og, tn); err != nil {
				return mergedCount, err
			}
			mergedCount++
			continue
		}
		if on.ContentHash != tn.ContentHash && tn.Body != on.Body && shouldTakeTheirNote(tn, on, baseNotes) {
			if _, err := bible.UpsertNote(ours, og, tn); err != nil {
				return mergedCount, err
			}
			mergedCount++
		}
	}

	for _, te := range tg.Edges {
		if _, err := bible.AddOrUpdateEdge(ours, og, te); err != nil {
			return mergedCount, err
		}
	}
	return mergedCount, nil
}

func shouldTakeTheirNote(tn, on core.Note, baseNotes map[string]core.Note) bool {
	bn, hasBase := baseNotes[tn.ID]
	if hasBase && tn.Body == bn.Body {
		return false
	}
	if hasBase && on.Body == bn.Body {
		return true
	}
	return on.Body == "" || modTimeAfter(tn.FilePath, on.FilePath)
}

func mergeComments(ours, theirs *storage.Project) error {
	oCmts, err := comments.LoadComments(ours)
	if err != nil {
		return err
	}
	tCmts, err := comments.LoadComments(theirs)
	if err != nil {
		return err
	}
	byID := make(map[string]core.Comment, len(oCmts)+len(tCmts))
	for _, c := range oCmts {
		byID[c.ID] = c
	}
	for _, tc := range tCmts {
		oc, ok := byID[tc.ID]
		if !ok || (tc.ResolvedAt != nil && oc.ResolvedAt == nil) {
			byID[tc.ID] = tc
		}
	}
	merged := make([]core.Comment, 0, len(byID))
	for _, c := range byID {
		merged = append(merged, c)
	}
	slices.SortFunc(merged, func(a, b core.Comment) int {
		return a.CreatedAt.Compare(b.CreatedAt)
	})
	return comments.SaveComments(ours, merged)
}

func mergeAttributionShards(ours, theirs *storage.Project) (int, error) {
	tDir := filepath.Join(theirs.Root, "attribution")
	oDir := filepath.Join(ours.Root, "attribution")
	entries, err := os.ReadDir(tDir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return 0, nil
		}
		return 0, fmt.Errorf("sync: read attribution dir %q: %w", tDir, err)
	}
	if err := os.MkdirAll(oDir, syncDirPerm); err != nil {
		return 0, err
	}
	mergedCount := 0
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".jsonl") {
			continue
		}
		tBytes, rErr := os.ReadFile(filepath.Join(tDir, e.Name()))
		if rErr != nil {
			continue
		}
		oPath := filepath.Join(oDir, e.Name())
		oBytes, _ := os.ReadFile(oPath)
		merged := attribution.MergeShardFiles(oBytes, tBytes)
		if err := storage.WriteFileAtomic(oPath, merged, syncFilePerm); err != nil {
			return mergedCount, err
		}
		mergedCount++
	}
	return mergedCount, nil
}

func mergeMissingSubdirFiles(srcRoot, dstRoot string, subdirs []string) {
	for _, sub := range subdirs {
		srcSub := filepath.Join(srcRoot, sub)
		if _, err := os.Stat(srcSub); err != nil {
			continue
		}
		_ = filepath.WalkDir(srcSub, func(path string, d os.DirEntry, wErr error) error {
			if wErr != nil || d.IsDir() {
				return wErr
			}
			rel, relErr := filepath.Rel(srcSub, path)
			if relErr != nil {
				return relErr
			}
			dst := filepath.Join(dstRoot, sub, rel)
			if _, statErr := os.Stat(dst); errors.Is(statErr, os.ErrNotExist) {
				return copyFileAtomic(path, dst)
			}
			return nil
		})
	}
}

func mapChaptersByID(proj *storage.Project) map[string]core.Chapter {
	out := make(map[string]core.Chapter)
	if proj == nil {
		return out
	}
	chs, err := proj.LoadAllChapters()
	if err != nil {
		return out
	}
	for _, ch := range chs {
		out[ch.ID] = ch
	}
	return out
}

func unionKeys(a, b map[string]core.Chapter) []string {
	seen := make(map[string]bool, len(a)+len(b))
	var out []string
	for k := range a {
		if !seen[k] {
			seen[k] = true
			out = append(out, k)
		}
	}
	for k := range b {
		if !seen[k] {
			seen[k] = true
			out = append(out, k)
		}
	}
	slices.Sort(out)
	return out
}

func modTimeAfter(pathA, pathB string) bool {
	sa, errA := os.Stat(pathA)
	sb, errB := os.Stat(pathB)
	if errA != nil || errB != nil {
		return false
	}
	return sa.ModTime().After(sb.ModTime())
}
