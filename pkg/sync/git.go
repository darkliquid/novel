package sync

import (
	"archive/tar"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/darkliquid/novel-mcp/pkg/storage"
)

const maxArchiveEntryBytes = 32 * 1024 * 1024

func syncWithGit(ctx context.Context, proj *storage.Project, opts Options, res *Result) error {
	// Stage and commit any local working changes + newly stamped attribution shard first
	// so HEAD and the active branch always exist even in an initially empty repository.
	if err := gitCommitWorkingTree(
		ctx,
		proj.Root,
		fmt.Sprintf("sync: %s checkpoint via novel sync", res.Author),
	); err != nil {
		return err
	}

	remote := firstNonEmptyStr(opts.Remote, syncCfgRemote(proj), "origin")
	branch := firstNonEmptyStr(opts.Branch, syncCfgBranch(proj), currentGitBranch(ctx, proj.Root))

	if !hasGitRemote(ctx, proj.Root, remote) {
		return nil
	}

	pushRefspec := "HEAD:" + branch
	if err := runGit(ctx, proj.Root, "fetch", remote, branch); err != nil {
		// Remote branch may not exist yet; attempt initial push if requested.
		if !opts.NoPush {
			return runGit(ctx, proj.Root, "push", "-u", remote, pushRefspec)
		}
		return nil
	}

	remoteRef := remote + "/" + branch
	headSHA, err := runGitOutput(ctx, proj.Root, "rev-parse", "HEAD")
	if err != nil {
		return err
	}
	remoteSHA, err := runGitOutput(ctx, proj.Root, "rev-parse", remoteRef)
	if err != nil {
		if !opts.NoPush {
			return runGit(ctx, proj.Root, "push", "-u", remote, pushRefspec)
		}
		return nil
	}

	if headSHA == remoteSHA {
		return nil
	}

	baseSHA, err := runGitOutput(ctx, proj.Root, "merge-base", "HEAD", remoteRef)
	if err != nil {
		baseSHA = ""
	}

	if baseSHA == remoteSHA {
		// Local is strictly ahead; push our commits.
		if !opts.NoPush {
			return runGit(ctx, proj.Root, "push", remote, pushRefspec)
		}
		return nil
	}

	if err := applyDomainGitMerge(ctx, proj, baseSHA, remoteRef, res); err != nil {
		return err
	}
	// Record clean Git merge parent (ours-theirs tree already resolved by domain merge).
	if err := runGit(ctx, proj.Root, "merge", "-s", "ours", "--no-edit", remoteRef); err != nil {
		return err
	}
	if !opts.NoPush {
		return runGit(ctx, proj.Root, "push", remote, pushRefspec)
	}
	return nil
}

func applyDomainGitMerge(
	ctx context.Context,
	proj *storage.Project,
	baseSHA, remoteRef string,
	res *Result,
) error {
	tmpRoot, err := os.MkdirTemp("", "novel-git-merge-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(tmpRoot) }()

	theirsDir := filepath.Join(tmpRoot, "theirs")
	if err := extractGitTree(ctx, proj.Root, remoteRef, theirsDir); err != nil {
		return err
	}
	theirsProj, err := storage.OpenProject(theirsDir)
	if err != nil {
		return fmt.Errorf("sync: open remote project %q: %w", remoteRef, err)
	}

	var baseProj *storage.Project
	if baseSHA != "" {
		baseDir := filepath.Join(tmpRoot, "base")
		if exErr := extractGitTree(ctx, proj.Root, baseSHA, baseDir); exErr == nil {
			baseProj, _ = storage.OpenProject(baseDir)
		}
	}

	if err := mergeTrees(baseProj, proj, theirsProj, res); err != nil {
		return err
	}
	return gitCommitWorkingTree(ctx, proj.Root, fmt.Sprintf("sync: domain merge %s (%s)", remoteRef, res.Author))
}

func extractGitTree(ctx context.Context, repoRoot, ref, dstDir string) error {
	if err := os.MkdirAll(dstDir, syncDirPerm); err != nil {
		return err
	}
	cmd := exec.CommandContext(ctx, "git", "archive", "--format=tar", ref)
	cmd.Dir = repoRoot
	var outBuf, errBuf bytes.Buffer
	cmd.Stdout = &outBuf
	cmd.Stderr = &errBuf
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("git archive %s: %w: %s", ref, err, errBuf.String())
	}

	tr := tar.NewReader(&outBuf)
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return err
		}
		cleanRel := filepath.Clean(hdr.Name)
		if cleanRel == "." || strings.HasPrefix(cleanRel, "..") || filepath.IsAbs(cleanRel) {
			continue
		}
		target := filepath.Join(dstDir, cleanRel)
		switch hdr.Typeflag {
		case tar.TypeDir:
			if mkErr := os.MkdirAll(target, syncDirPerm); mkErr != nil {
				return mkErr
			}
		case tar.TypeReg:
			data, rErr := io.ReadAll(io.LimitReader(tr, maxArchiveEntryBytes))
			if rErr != nil {
				return rErr
			}
			if wErr := storage.WriteFileAtomic(target, data, syncFilePerm); wErr != nil {
				return wErr
			}
		}
	}
	return nil
}

func gitCommitWorkingTree(ctx context.Context, repoRoot, msg string) error {
	if err := runGit(
		ctx, repoRoot, "add", "-A", "--",
		".", ":!.novel/sync-base", ":!.novel/index.db", ":!.novel/locks",
	); err != nil {
		return err
	}
	status, err := runGitOutput(ctx, repoRoot, "status", "--porcelain")
	if err != nil {
		return err
	}
	if strings.TrimSpace(status) == "" {
		return nil
	}
	return runGit(ctx, repoRoot, "commit", "-m", msg)
}

func hasGitRemote(ctx context.Context, repoRoot, remote string) bool {
	out, err := runGitOutput(ctx, repoRoot, "remote")
	if err != nil {
		return false
	}
	for line := range strings.SplitSeq(out, "\n") {
		if strings.TrimSpace(line) == remote {
			return true
		}
	}
	return false
}

func currentGitBranch(ctx context.Context, repoRoot string) string {
	if b, err := runGitOutput(ctx, repoRoot, "symbolic-ref", "--short", "HEAD"); err == nil && b != "" {
		return b
	}
	b, err := runGitOutput(ctx, repoRoot, "rev-parse", "--abbrev-ref", "HEAD")
	if err != nil || b == "" || b == "HEAD" {
		return "main"
	}
	return b
}

func syncCfgRemote(proj *storage.Project) string {
	if proj.Manifest.Novel != nil {
		return proj.Manifest.Novel.Sync.Remote
	}
	return ""
}

func syncCfgBranch(proj *storage.Project) string {
	if proj.Manifest.Novel != nil {
		return proj.Manifest.Novel.Sync.Branch
	}
	return ""
}

func runGit(ctx context.Context, dir string, args ...string) error {
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("git %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(string(out)))
	}
	return nil
}

func runGitOutput(ctx context.Context, dir string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("git %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(string(out)))
	}
	return strings.TrimSpace(string(out)), nil
}

func firstNonEmptyStr(vals ...string) string {
	for _, v := range vals {
		if s := strings.TrimSpace(v); s != "" {
			return s
		}
	}
	return ""
}
