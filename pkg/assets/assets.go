package assets

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/darkliquid/novel/pkg/bible"
	"github.com/darkliquid/novel/pkg/core"
	"github.com/darkliquid/novel/pkg/storage"
)

const (
	filePerm = 0o600
	dirPerm  = 0o750
)

// PromptBundle contains everything an agent or external generator needs to
// render visually consistent art for a character, location, scene, or cover.
type PromptBundle struct {
	TargetID        string           `json:"targetId"`
	TargetType      string           `json:"targetType"`
	Title           string           `json:"title"`
	Slot            core.AssetSlot   `json:"slot"`
	Prompt          string           `json:"prompt"`
	PhysicalAnchors []string         `json:"physicalAnchors,omitempty"`
	ToneAndSetting  []string         `json:"toneAndSetting,omitempty"`
	ReferenceAssets []core.AssetMeta `json:"referenceAssets,omitempty"`
}

// LinkAsset copies (if copyFile is true) or registers a media file in assets/
// and writes its sidecar assets/<id>.json metadata, attaching it to the target note
// or cover if applicable.
func LinkAsset(
	proj *storage.Project,
	srcPath, targetID string,
	slot core.AssetSlot,
	prompt, notes string,
	refIDs []string,
	copyFile bool,
) (core.AssetMeta, error) {
	if slot == "" {
		slot = core.AssetSlotPortrait
	}
	id := "ast-" + strings.ReplaceAll(uuid.NewString(), "-", "")[:8]
	ext := filepath.Ext(srcPath)
	fileName := filepath.Base(srcPath)

	assetRoot := proj.BibleRoot()
	if slot == core.AssetSlotCover || slot == core.AssetSlotSceneIllustration {
		assetRoot = proj.Root
	}

	if copyFile && srcPath != "" {
		fileName = id + ext
		dst := filepath.Join(assetRoot, "assets", fileName)
		if err := copyMediaFile(srcPath, dst); err != nil {
			return core.AssetMeta{}, err
		}
	}

	meta := core.AssetMeta{
		ID:           id,
		TargetID:     targetID,
		Slot:         slot,
		FileName:     fileName,
		MimeType:     mime.TypeByExtension(ext),
		Prompt:       prompt,
		ReferenceIDs: refIDs,
		Notes:        notes,
		CreatedAt:    time.Now().UTC(),
	}

	raw, err := json.MarshalIndent(meta, "", "  ")
	if err != nil {
		return core.AssetMeta{}, fmt.Errorf("assets: marshal meta: %w", err)
	}
	raw = append(raw, '\n')
	if err := storage.WriteFileAtomic(filepath.Join(assetRoot, "assets", id+".json"), raw, filePerm); err != nil {
		return core.AssetMeta{}, err
	}

	attachAssetToTarget(proj, slot, targetID, id, fileName)
	return meta, nil
}

// ListAssets reads all asset metadata sidecars from assets/*.json across the
// shared series World Bible (if linked) and the book root.
func ListAssets(proj *storage.Project, targetID string) ([]core.AssetMeta, error) {
	byID := make(map[string]core.AssetMeta)
	for _, root := range proj.BibleRoots() {
		dir := filepath.Join(root, "assets")
		entries, err := os.ReadDir(dir)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			return nil, fmt.Errorf("assets: read dir: %w", err)
		}
		for _, e := range entries {
			if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
				continue
			}
			meta, ok := readAssetMetaFile(filepath.Join(dir, e.Name()))
			if !ok || (targetID != "" && meta.TargetID != targetID) {
				continue
			}
			byID[meta.ID] = meta
		}
	}
	out := make([]core.AssetMeta, 0, len(byID))
	for _, meta := range byID {
		out = append(out, meta)
	}
	slices.SortFunc(out, func(a, b core.AssetMeta) int {
		if cmp := a.CreatedAt.Compare(b.CreatedAt); cmp != 0 {
			return cmp
		}
		return strings.Compare(a.ID, b.ID)
	})
	return out, nil
}

// ResolveAssetPath locates the on-disk media file for meta across absolute paths
// and every Bible root (book-local overlay first, then shared series World Bible).
func ResolveAssetPath(proj *storage.Project, meta core.AssetMeta) (string, bool) {
	name := strings.TrimSpace(meta.FileName)
	if name == "" {
		return "", false
	}
	if filepath.IsAbs(name) {
		cleaned := filepath.Clean(name)
		if isRegularFile(cleaned) {
			return cleaned, true
		}
		return "", false
	}
	if proj == nil || !filepath.IsLocal(name) {
		return "", false
	}
	for _, root := range slices.Backward(proj.BibleRoots()) {
		cand := filepath.Join(root, "assets", name)
		if isRegularFile(cand) {
			return cand, true
		}
	}
	return "", false
}

func isRegularFile(path string) bool {
	info, err := os.Stat(path)
	if err != nil {
		return false
	}
	return info.Mode().IsRegular()
}

// AssemblePrompt builds a rich, reference-chained prompt bundle for an entity,
// scene, or book cover using Story Bible cards and already-generated portrait/plate
// assets.
func AssemblePrompt(proj *storage.Project, targetRef string, slot core.AssetSlot, extra string) (PromptBundle, error) {
	if slot == "" {
		slot = core.AssetSlotPortrait
	}
	allAssets, _ := ListAssets(proj, "")
	assetByTarget := groupAssetsByTarget(allAssets)
	tone := extractToneConstraints(proj)

	if slot == core.AssetSlotCover || strings.EqualFold(targetRef, "cover") || strings.EqualFold(targetRef, "book") {
		return assembleCoverPrompt(proj, extra, tone, allAssets), nil
	}

	g, err := bible.LoadGraph(proj)
	if err != nil {
		return PromptBundle{}, err
	}
	if n, ok := bible.ResolveNote(g, targetRef); ok {
		return assembleNotePrompt(n, slot, extra, tone, assetByTarget[n.ID]), nil
	}

	return assembleScenePrompt(proj, g, targetRef, extra, tone, assetByTarget)
}

func attachAssetToTarget(proj *storage.Project, slot core.AssetSlot, targetID, id, fileName string) {
	if slot == core.AssetSlotCover && fileName != "" {
		proj.Manifest.CoverImage = filepath.Join("assets", fileName)
		proj.Manifest.CoverMode = "image"
		_ = proj.SaveManifest()
		return
	}
	if targetID == "" {
		return
	}
	g, err := bible.LoadGraph(proj)
	if err != nil {
		return
	}
	n, ok := bible.ResolveNote(g, targetID)
	if !ok || slices.Contains(n.Assets, id) {
		return
	}
	n.Assets = append(n.Assets, id)
	_, _ = bible.UpsertNote(proj, g, n)
}

func readAssetMetaFile(path string) (core.AssetMeta, bool) {
	data, err := os.ReadFile(path)
	if err != nil {
		return core.AssetMeta{}, false
	}
	var m core.AssetMeta
	if err := json.Unmarshal(data, &m); err != nil {
		return core.AssetMeta{}, false
	}
	return m, true
}

func groupAssetsByTarget(all []core.AssetMeta) map[string][]core.AssetMeta {
	byTarget := make(map[string][]core.AssetMeta)
	for _, a := range all {
		byTarget[a.TargetID] = append(byTarget[a.TargetID], a)
	}
	return byTarget
}

func extractToneConstraints(proj *storage.Project) []string {
	if proj.Manifest.Novel == nil {
		return nil
	}
	p := proj.Manifest.Novel.Pitch
	var tone []string
	if p.Genre != "" {
		tone = append(tone, "Genre: "+p.Genre)
	}
	if p.Tone != "" {
		tone = append(tone, "Tone: "+p.Tone)
	}
	if p.Intention != "" {
		tone = append(tone, "Style/Intention: "+p.Intention)
	}
	return tone
}

func assembleCoverPrompt(proj *storage.Project, extra string, tone []string, allAssets []core.AssetMeta) PromptBundle {
	parts := []string{fmt.Sprintf("Book cover art for %q by %s.", proj.Manifest.Title, proj.Manifest.Author)}
	if proj.Manifest.Novel != nil && proj.Manifest.Novel.Pitch.Logline != "" {
		parts = append(parts, "Premise: "+proj.Manifest.Novel.Pitch.Logline)
	}
	if extra != "" {
		parts = append(parts, extra)
	}
	return PromptBundle{
		TargetID:        proj.Manifest.ID,
		TargetType:      "book",
		Title:           proj.Manifest.Title,
		Slot:            core.AssetSlotCover,
		Prompt:          strings.Join(parts, " "),
		ToneAndSetting:  tone,
		ReferenceAssets: allAssets,
	}
}

func assembleNotePrompt(
	n core.Note,
	slot core.AssetSlot,
	extra string,
	tone []string,
	refs []core.AssetMeta,
) PromptBundle {
	var anchors []string
	for _, k := range []string{"appearance", "apparence", "age", "occupation", "sensory_cues", "role"} {
		if v := strings.TrimSpace(n.Fields[k]); v != "" {
			anchors = append(anchors, fmt.Sprintf("%s: %s", k, v))
		}
	}
	if trimmedBody := strings.TrimSpace(n.Body); trimmedBody != "" {
		firstLine, _, _ := strings.Cut(trimmedBody, "\n")
		anchors = append(anchors, firstLine)
	}
	parts := []string{fmt.Sprintf("%s for %s (%s).", slot, n.Title, n.Type)}
	parts = append(parts, anchors...)
	parts = append(parts, tone...)
	if extra != "" {
		parts = append(parts, extra)
	}
	return PromptBundle{
		TargetID:        n.ID,
		TargetType:      string(n.Type),
		Title:           n.Title,
		Slot:            slot,
		Prompt:          strings.Join(parts, " "),
		PhysicalAnchors: anchors,
		ToneAndSetting:  tone,
		ReferenceAssets: refs,
	}
}

func assembleScenePrompt(
	proj *storage.Project,
	g *bible.Graph,
	targetRef, extra string,
	tone []string,
	assetByTarget map[string][]core.AssetMeta,
) (PromptBundle, error) {
	ch, sc, err := proj.ResolveScene(targetRef)
	if err != nil {
		return PromptBundle{}, fmt.Errorf("assets: target %q not found as note or scene", targetRef)
	}
	sheet := findSceneSheet(proj, ch.ID, sc.SceneInChap)

	var refs []core.AssetMeta
	var anchors []string
	if sheet != nil {
		if loc, ok := bible.ResolveNote(g, sheet.LocationID); ok {
			anchors = append(anchors, "Location: "+loc.Title)
			refs = append(refs, assetByTarget[loc.ID]...)
		}
		for _, cid := range sheet.CastIDs {
			if charN, ok := bible.ResolveNote(g, cid); ok {
				anchors = append(anchors, "Character: "+charN.Title)
				refs = append(refs, assetByTarget[charN.ID]...)
			}
		}
	}

	parts := []string{fmt.Sprintf("Scene illustration for %s (Scene #%d).", sc.Title, sc.GlobalNum)}
	if sheet != nil && sheet.Synopsis != "" {
		parts = append(parts, sheet.Synopsis)
	}
	parts = append(parts, anchors...)
	parts = append(parts, tone...)
	if extra != "" {
		parts = append(parts, extra)
	}
	return PromptBundle{
		TargetID:        sc.ID,
		TargetType:      "scene",
		Title:           sc.Title,
		Slot:            core.AssetSlotSceneIllustration,
		Prompt:          strings.Join(parts, " "),
		PhysicalAnchors: anchors,
		ToneAndSetting:  tone,
		ReferenceAssets: refs,
	}, nil
}

func findSceneSheet(proj *storage.Project, chapterID string, sceneInChap int) *core.SceneSheet {
	sheets, _ := proj.LoadSceneSheets(chapterID)
	for i := range sheets {
		if sheets[i].SceneInChap == sceneInChap {
			return &sheets[i]
		}
	}
	return nil
}

func copyMediaFile(src, dst string) error {
	if err := os.MkdirAll(filepath.Dir(dst), dirPerm); err != nil {
		return err
	}
	in, err := os.Open(src)
	if err != nil {
		return fmt.Errorf("assets: open source %q: %w", src, err)
	}
	defer func() { _ = in.Close() }()

	tmp := dst + ".tmp"
	out, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, filePerm)
	if err != nil {
		return fmt.Errorf("assets: create %q: %w", tmp, err)
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := out.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, dst)
}
