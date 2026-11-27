package snapshot

import (
	"archive/zip"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/darkliquid/novel-mcp/pkg/core"
	"github.com/darkliquid/novel-mcp/pkg/storage"
)

const (
	snapDirPerm  = 0o750
	snapFilePerm = 0o640
)

// NEOSnapshotManifest matches NEO's snapshots/<dir>/snapshot.json schema.
type NEOSnapshotManifest struct {
	Version       int               `json:"v"`
	At            string            `json:"at"`
	Kind          string            `json:"kind"`
	Title         string            `json:"title"`
	ChapterOrder  []string          `json:"chapterOrder"`
	ChapterTitles map[string]string `json:"chapterTitles"`
	ChapterKinds  map[string]string `json:"chapterKinds"`
	Hashes        map[string]string `json:"hashes"`
	Words         map[string]int    `json:"words"`
	Changed       []string          `json:"changed"`
	Total         int               `json:"total"`
}

// Info summarizes a created or listed snapshot.
type Info struct {
	Name         string `json:"name"`
	Path         string `json:"path"`
	At           string `json:"at"`
	Kind         string `json:"kind"`
	ChapterCount int    `json:"chapterCount"`
	TotalWords   int    `json:"totalWords"`
}

// CreateSnapshot writes a NEO-compatible snapshot under snapshots/<ts>-<kind>-<ch>-<words>-<id>/.
func CreateSnapshot(proj *storage.Project, kind string) (Info, error) {
	if kind == "" {
		kind = "m"
	}
	chapters, err := proj.LoadAllChapters()
	if err != nil {
		return Info{}, fmt.Errorf("snapshot: load chapters: %w", err)
	}

	now := time.Now().UTC()
	tsDir := now.Format("20060102T150405Z")
	short := strings.ReplaceAll(uuid.NewString(), "-", "")[:4]

	hashes := make(map[string]string, len(chapters))
	words := make(map[string]int, len(chapters))
	changed := make([]string, 0, len(chapters))
	total := 0
	for _, ch := range chapters {
		hashes[ch.ID] = fmt.Sprintf("%s:%d", ch.ContentHash, len(ch.RawContent))
		words[ch.ID] = ch.WordCount
		changed = append(changed, ch.ID)
		total += ch.WordCount
	}

	name := fmt.Sprintf("%s-%s-%d-%d-%s", tsDir, kind, len(chapters), total, short)
	snapDir := filepath.Join(proj.Root, "snapshots", name)
	if err := os.MkdirAll(snapDir, snapDirPerm); err != nil {
		return Info{}, fmt.Errorf("snapshot: mkdir %q: %w", snapDir, err)
	}

	for _, ch := range chapters {
		src := proj.ChapterPath(ch.ID)
		dst := filepath.Join(snapDir, filepath.Base(src))
		data, readErr := os.ReadFile(src)
		if readErr != nil && !errors.Is(readErr, os.ErrNotExist) {
			return Info{}, fmt.Errorf("snapshot: read chapter %q: %w", ch.ID, readErr)
		}
		if err := storage.WriteFileAtomic(dst, data, snapFilePerm); err != nil {
			return Info{}, err
		}
	}

	manifest := NEOSnapshotManifest{
		Version:       1,
		At:            now.Format(time.RFC3339Nano),
		Kind:          kind,
		Title:         proj.Manifest.Title,
		ChapterOrder:  proj.Manifest.ChapterOrder,
		ChapterTitles: proj.Manifest.ChapterTitles,
		ChapterKinds:  map[string]string{},
		Hashes:        hashes,
		Words:         words,
		Changed:       changed,
		Total:         total,
	}
	mBytes, err := json.MarshalIndent(manifest, "", " ")
	if err != nil {
		return Info{}, fmt.Errorf("snapshot: marshal manifest: %w", err)
	}
	mBytes = append(mBytes, '\n')
	if err := storage.WriteFileAtomic(filepath.Join(snapDir, "snapshot.json"), mBytes, snapFilePerm); err != nil {
		return Info{}, err
	}

	return Info{
		Name:         name,
		Path:         snapDir,
		At:           manifest.At,
		Kind:         kind,
		ChapterCount: len(chapters),
		TotalWords:   total,
	}, nil
}

// ListSnapshots lists snapshots in reverse chronological order.
func ListSnapshots(proj *storage.Project) ([]Info, error) {
	snapsRoot := filepath.Join(proj.Root, "snapshots")
	entries, err := os.ReadDir(snapsRoot)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, fmt.Errorf("snapshot: list snapshots: %w", err)
	}
	var infos []Info
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		mPath := filepath.Join(snapsRoot, e.Name(), "snapshot.json")
		data, readErr := os.ReadFile(mPath)
		if readErr != nil {
			continue
		}
		var m NEOSnapshotManifest
		if err := json.Unmarshal(data, &m); err != nil {
			continue
		}
		infos = append(infos, Info{
			Name:         e.Name(),
			Path:         filepath.Join(snapsRoot, e.Name()),
			At:           m.At,
			Kind:         m.Kind,
			ChapterCount: len(m.ChapterOrder),
			TotalWords:   m.Total,
		})
	}
	slices.SortFunc(infos, func(a, b Info) int {
		return strings.Compare(b.Name, a.Name)
	})
	return infos, nil
}

// RestoreSnapshot restores chapter files and chapter ordering from a named snapshot.
func RestoreSnapshot(proj *storage.Project, snapshotName string) error {
	snapDir := filepath.Join(proj.Root, "snapshots", snapshotName)
	mBytes, err := os.ReadFile(filepath.Join(snapDir, "snapshot.json"))
	if err != nil {
		return fmt.Errorf("snapshot: read %q: %w", snapshotName, err)
	}
	var m NEOSnapshotManifest
	if err := json.Unmarshal(mBytes, &m); err != nil {
		return fmt.Errorf("snapshot: parse manifest: %w", err)
	}
	for _, chID := range m.ChapterOrder {
		for _, ext := range []string{".html", ".md"} {
			src := filepath.Join(snapDir, chID+ext)
			data, readErr := os.ReadFile(src)
			if readErr == nil {
				dst := filepath.Join(proj.Root, "chapters", chID+ext)
				if err := storage.WriteFileAtomic(dst, data, snapFilePerm); err != nil {
					return err
				}
				break
			}
		}
	}
	proj.Manifest.ChapterOrder = m.ChapterOrder
	if len(m.ChapterTitles) > 0 {
		proj.Manifest.ChapterTitles = m.ChapterTitles
	}
	proj.Manifest.WordCount = m.Total
	return proj.SaveManifest()
}

// SaveChapterVersion saves a pre-edit version of a chapter under .novel/versions/<chapterID>/.
func SaveChapterVersion(proj *storage.Project, chapterID, label string) (string, error) {
	chPath := proj.ChapterPath(chapterID)
	data, err := os.ReadFile(chPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", nil
		}
		return "", fmt.Errorf("snapshot: read chapter %q for version: %w", chapterID, err)
	}
	verDir := filepath.Join(proj.Root, ".novel", "versions", chapterID)
	if err := os.MkdirAll(verDir, snapDirPerm); err != nil {
		return "", fmt.Errorf("snapshot: mkdir versions: %w", err)
	}
	ext := filepath.Ext(chPath)
	if ext == "" {
		ext = ".html"
	}
	ts := time.Now().UTC().Format("20060102-150405.000000")
	slug := storage.Slugify(label)
	name := ts + ext
	if slug != "" {
		name = ts + "-" + slug + ext
	}
	outPath := filepath.Join(verDir, name)
	if err := storage.WriteFileAtomic(outPath, data, snapFilePerm); err != nil {
		return "", err
	}
	return outPath, nil
}

// LatestChapterVersion returns the most recent saved version content for chapterID.
func LatestChapterVersion(proj *storage.Project, chapterID string) (string, error) {
	verDir := filepath.Join(proj.Root, ".novel", "versions", chapterID)
	entries, err := os.ReadDir(verDir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", nil
		}
		return "", fmt.Errorf("snapshot: read versions dir: %w", err)
	}
	var files []string
	for _, e := range entries {
		if !e.IsDir() {
			files = append(files, e.Name())
		}
	}
	if len(files) == 0 {
		return "", nil
	}
	slices.Sort(files)
	data, err := os.ReadFile(filepath.Join(verDir, files[len(files)-1]))
	if err != nil {
		return "", err
	}
	return string(data), nil
}

// RecordDarling appends an excised passage to NEO-compatible darlings.json.
func RecordDarling(proj *storage.Project, chapterID, chapterLabel, htmlFragment, plainText string) error {
	darlingsPath := filepath.Join(proj.Root, "darlings.json")
	var darlings []core.Darling
	if data, err := os.ReadFile(darlingsPath); err == nil && len(strings.TrimSpace(string(data))) > 0 {
		if uErr := json.Unmarshal(data, &darlings); uErr != nil {
			return fmt.Errorf("snapshot: parse darlings.json: %w", uErr)
		}
	}
	if existing, err := os.ReadFile(darlingsPath); err == nil {
		_ = storage.WriteFileAtomic(darlingsPath+".bak", existing, snapFilePerm)
	}
	darlings = append(darlings, core.Darling{
		ID:           "d-" + strings.ReplaceAll(uuid.NewString(), "-", "")[:9],
		HTML:         htmlFragment,
		Text:         plainText,
		ChapterID:    chapterID,
		ChapterLabel: chapterLabel,
		Date:         time.Now().UTC().Format(time.RFC3339Nano),
	})
	out, err := json.MarshalIndent(darlings, "", "  ")
	if err != nil {
		return fmt.Errorf("snapshot: marshal darlings.json: %w", err)
	}
	out = append(out, '\n')
	return storage.WriteFileAtomic(darlingsPath, out, snapFilePerm)
}

// ExportBackupZip writes a full zip archive of the project (excluding .novel/index.db and Backups/)
// to outPath.
func ExportBackupZip(proj *storage.Project, outPath string) (int, error) {
	if err := os.MkdirAll(filepath.Dir(outPath), snapDirPerm); err != nil {
		return 0, fmt.Errorf("snapshot: mkdir backup dir: %w", err)
	}
	tmpPath := outPath + ".tmp"
	f, err := os.OpenFile(tmpPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, snapFilePerm)
	if err != nil {
		return 0, fmt.Errorf("snapshot: open backup zip: %w", err)
	}
	root, err := os.OpenRoot(proj.Root)
	if err != nil {
		_ = f.Close()
		_ = os.Remove(tmpPath)
		return 0, fmt.Errorf("snapshot: open root: %w", err)
	}
	defer func() { _ = root.Close() }()

	zw := zip.NewWriter(f)
	count := 0

	walkErr := fs.WalkDir(root.FS(), ".", func(rel string, d fs.DirEntry, wErr error) error {
		if wErr != nil || rel == "." {
			return wErr
		}
		if d.IsDir() {
			if rel == ".novel" || rel == "Backups" || strings.HasPrefix(rel, ".novel/") {
				return filepath.SkipDir
			}
			return nil
		}
		if err := addZipEntry(zw, root, rel); err != nil {
			return err
		}
		count++
		return nil
	})
	closeZipErr := zw.Close()
	closeFileErr := f.Close()
	if walkErr != nil {
		_ = os.Remove(tmpPath)
		return 0, walkErr
	}
	if closeZipErr != nil {
		_ = os.Remove(tmpPath)
		return 0, closeZipErr
	}
	if closeFileErr != nil {
		_ = os.Remove(tmpPath)
		return 0, closeFileErr
	}
	if err := os.Rename(tmpPath, outPath); err != nil {
		_ = os.Remove(tmpPath)
		return 0, err
	}
	return count, nil
}

func addZipEntry(zw *zip.Writer, root *os.Root, rel string) error {
	info, err := root.Stat(rel)
	if err != nil {
		return err
	}
	hdr, err := zip.FileInfoHeader(info)
	if err != nil {
		return err
	}
	hdr.Name = filepath.ToSlash(rel)
	hdr.Method = zip.Deflate
	w, err := zw.CreateHeader(hdr)
	if err != nil {
		return err
	}
	src, err := root.Open(rel)
	if err != nil {
		return err
	}
	defer func() { _ = src.Close() }()
	_, err = io.Copy(w, src)
	return err
}
