package sync

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/darkliquid/novel-mcp/pkg/attribution"
	"github.com/darkliquid/novel-mcp/pkg/core"
	"github.com/darkliquid/novel-mcp/pkg/lock"
	"github.com/darkliquid/novel-mcp/pkg/snapshot"
	"github.com/darkliquid/novel-mcp/pkg/storage"
)

const (
	syncDirPerm  = 0o750
	syncFilePerm = 0o600
	transportHub = "hub"
)

// Options configures a multi-author sync operation.
type Options struct {
	Author  string
	HubPath string
	UseGit  bool
	NoPush  bool
	Remote  string
	Branch  string
}

// Result reports snapshots, stamped human sentences, merged chapters/notes, and conflicts.
type Result struct {
	Transport             string   `json:"transport"`
	Author                string   `json:"author"`
	PreSyncSnapshot       string   `json:"preSyncSnapshot"`
	HumanSentencesStamped int      `json:"humanSentencesStamped"`
	ChaptersMerged        int      `json:"chaptersMerged"`
	NotesMerged           int      `json:"notesMerged"`
	AttributionMerged     int      `json:"attributionMerged"`
	Conflicts             []string `json:"conflicts,omitempty"`
}

// CloneHub creates a separate local working copy at localDir linked to a shared
// hub project at hubDir, saving the initial baseline into .novel/sync-base/.
func CloneHub(hubDir, localDir, author string) (*storage.Project, error) {
	absHub, err := filepath.Abs(hubDir)
	if err != nil {
		return nil, err
	}
	absLocal, err := filepath.Abs(localDir)
	if err != nil {
		return nil, err
	}
	if absHub == absLocal {
		return nil, errors.New("sync: working copy directory must be distinct from the shared hub directory")
	}

	if _, err := os.Stat(filepath.Join(absHub, "book.json")); err != nil {
		return nil, fmt.Errorf("sync: hub %q missing book.json: %w", absHub, err)
	}
	if err := copyProjectContent(absHub, absLocal); err != nil {
		return nil, err
	}
	proj, err := storage.OpenProject(absLocal)
	if err != nil {
		return nil, err
	}
	relHub, relErr := filepath.Rel(absLocal, absHub)
	if relErr != nil {
		relHub = absHub
	}
	if proj.Manifest.Novel == nil {
		proj.Manifest.Novel = &core.NovelMeta{}
	}
	proj.Manifest.Novel.Sync = core.SyncConfig{
		Transport: transportHub,
		HubPath:   filepath.ToSlash(relHub),
	}
	if strings.TrimSpace(author) != "" && strings.TrimSpace(proj.Manifest.Author) == "" {
		proj.Manifest.Author = strings.TrimSpace(author)
	}
	if err := proj.SaveManifest(); err != nil {
		return nil, err
	}
	if _, err := storage.UpdateConfigFile(storage.ProjectConfigPath(absLocal), func(cfg *core.LocalConfig) {
		if strings.TrimSpace(author) != "" {
			cfg.Author = strings.TrimSpace(author)
		}
		cfg.Sync.Transport = transportHub
		cfg.Sync.HubPath = filepath.ToSlash(relHub)
	}); err != nil {
		return nil, err
	}
	if err := writeBaseline(absLocal); err != nil {
		return nil, err
	}
	return storage.OpenProject(absLocal)
}

// Sync creates a mandatory pre-sync snapshot, stamps external human edits by
// opts.Author, performs a domain-aware 3-way merge against the configured Hub or
// Git remote, updates .novel/sync-base/, and writes back the synchronized state.
func Sync(ctx context.Context, proj *storage.Project, opts Options) (Result, error) {
	author := attribution.ResolveAuthor(proj, opts.Author)

	// 1. Always capture a local safety snapshot before syncing.
	snap, err := snapshot.CreateSnapshot(proj, "pre-sync")
	if err != nil {
		return Result{}, fmt.Errorf("sync: pre-sync snapshot: %w", err)
	}

	// 2. Stamp external human edits relative to last synced baseline before merging.
	baseTexts := loadBaselineTexts(proj.Root)
	stamped, err := attribution.StampUntrackedAsHuman(proj, baseTexts, author)
	if err != nil {
		return Result{}, fmt.Errorf("sync: stamp human attribution: %w", err)
	}

	useGit, hubPath := resolveTransport(proj, opts)
	res := Result{
		Author:                author,
		PreSyncSnapshot:       snap.Name,
		HumanSentencesStamped: stamped,
	}

	if useGit {
		res.Transport = "git"
		if err := syncWithGit(ctx, proj, opts, &res); err != nil {
			return res, err
		}
		return res, writeBaseline(proj.Root)
	}

	if hubPath == "" {
		return res, errors.New("sync: configure --hub <dir> or --git (or novel.sync in book.json)")
	}
	res.Transport = transportHub
	if err := syncWithHub(ctx, proj, hubPath, &res); err != nil {
		return res, err
	}
	return res, writeBaseline(proj.Root)
}

func resolveTransport(proj *storage.Project, opts Options) (bool, string) {
	if opts.UseGit {
		return true, ""
	}
	if strings.TrimSpace(opts.HubPath) != "" {
		return false, resolveHubDir(proj.Root, opts.HubPath)
	}
	sc := proj.EffectiveSyncConfig()
	switch strings.ToLower(sc.Transport) {
	case "git":
		return true, ""
	case transportHub:
		if sc.HubPath != "" {
			return false, resolveHubDir(proj.Root, sc.HubPath)
		}
	}
	if _, err := os.Stat(filepath.Join(proj.Root, ".git")); err == nil {
		return true, ""
	}
	return false, ""
}

func resolveHubDir(projRoot, hub string) string {
	if filepath.IsAbs(hub) {
		return filepath.Clean(hub)
	}
	return filepath.Clean(filepath.Join(projRoot, hub))
}

func syncWithHub(ctx context.Context, proj *storage.Project, hubDir string, res *Result) error {
	absHub, err := filepath.Abs(hubDir)
	if err != nil {
		return err
	}
	if absHub == proj.Root {
		return errors.New("sync: working copy and hub directory cannot be identical")
	}

	lm := lock.NewManager(absHub)
	return lm.WithLock(ctx, "sync-hub", func() error {
		if _, err := os.Stat(filepath.Join(absHub, "book.json")); errors.Is(err, os.ErrNotExist) {
			return pushInitialHub(proj, absHub)
		}

		hubProj, err := storage.OpenProject(absHub)
		if err != nil {
			return fmt.Errorf("sync: open hub %q: %w", absHub, err)
		}
		var baseProj *storage.Project
		baseDir := filepath.Join(proj.Root, ".novel", "sync-base")
		if bp, bErr := storage.OpenProject(baseDir); bErr == nil {
			baseProj = bp
		}

		if err := mergeTrees(baseProj, proj, hubProj, res); err != nil {
			return err
		}
		return copyProjectContent(proj.Root, absHub)
	})
}

func pushInitialHub(proj *storage.Project, absHub string) error {
	if err := copyProjectContent(proj.Root, absHub); err != nil {
		return err
	}
	// Strip working-copy-only sync config inside the shared hub manifest.
	hubProj, err := storage.OpenProject(absHub)
	if err == nil && hubProj.Manifest.Novel != nil {
		hubProj.Manifest.Novel.Sync = core.SyncConfig{}
		return hubProj.SaveManifest()
	}
	return nil
}

func syncBaseDir(projRoot string) string {
	return filepath.Join(projRoot, ".novel", "sync-base")
}

func writeBaseline(projRoot string) error {
	baseDir := syncBaseDir(projRoot)
	_ = os.RemoveAll(baseDir)
	return copyProjectContent(projRoot, baseDir)
}

func loadBaselineTexts(projRoot string) map[string]string {
	baseDir := syncBaseDir(projRoot)
	bp, err := storage.OpenProject(baseDir)
	if err != nil {
		return nil
	}
	texts, _ := attribution.CollectCurrentTextsByTarget(bp)
	return texts
}

func copyProjectContent(srcRoot, dstRoot string) error {
	for _, file := range []string{"book.json", "darlings.json", "stickies.json", "notes.html", "outline.html"} {
		src := filepath.Join(srcRoot, file)
		if data, err := os.ReadFile(src); err == nil {
			if wErr := storage.WriteFileAtomic(filepath.Join(dstRoot, file), data, syncFilePerm); wErr != nil {
				return wErr
			}
		}
	}
	dirs := []string{"chapters", "scenes", "notes", "links", "outlines", "comments", "assets", "attribution"}
	for _, d := range dirs {
		srcSub := filepath.Join(srcRoot, d)
		if _, err := os.Stat(srcSub); err != nil {
			continue
		}
		if err := copyDirTree(srcSub, filepath.Join(dstRoot, d)); err != nil {
			return err
		}
	}
	return nil
}

func copyDirTree(srcDir, dstDir string) error {
	if err := os.MkdirAll(dstDir, syncDirPerm); err != nil {
		return err
	}
	return filepath.WalkDir(srcDir, func(path string, d os.DirEntry, wErr error) error {
		if wErr != nil {
			return wErr
		}
		rel, err := filepath.Rel(srcDir, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dstDir, rel)
		if d.IsDir() {
			return os.MkdirAll(target, syncDirPerm)
		}
		return copyFileAtomic(path, target)
	})
}

func copyFileAtomic(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()
	data, err := io.ReadAll(in)
	if err != nil {
		return err
	}
	return storage.WriteFileAtomic(dst, data, syncFilePerm)
}
