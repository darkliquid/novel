package mcp

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/darkliquid/novel-mcp/pkg/bible"
	"github.com/darkliquid/novel-mcp/pkg/core"
	"github.com/darkliquid/novel-mcp/pkg/storage"
)

const (
	journalDirPerm  = 0o750
	journalFilePerm = 0o600
)

// ActionTier classifies MCP tool side effects for Write Policy enforcement.
type ActionTier int

const (
	TierRead ActionTier = iota
	TierAnnotate
	TierMutate
)

// ErrPolicyBlocked indicates an MCP mutation was rejected by the active Write Policy.
var ErrPolicyBlocked = errors.New("mcp: action blocked by active write policy")

// ResolveWritePolicy resolves the active write policy:
// explicit override > NOVEL_WRITE_POLICY > layered config (.novel.json / global config.json) >
// "AI Writing Policy" rule card > book.json > ask.
func ResolveWritePolicy(proj *storage.Project, explicit core.WritePolicy) core.WritePolicy {
	if validPolicy(explicit) {
		return explicit
	}
	if envP := core.WritePolicy(
		strings.ToLower(strings.TrimSpace(os.Getenv("NOVEL_WRITE_POLICY"))),
	); validPolicy(
		envP,
	) {
		return envP
	}
	if proj != nil && validPolicy(proj.Config.WritePolicy) {
		return proj.Config.WritePolicy
	}
	if g, err := bible.LoadGraph(proj); err == nil {
		if n, ok := bible.ResolveNote(g, "AI Writing Policy"); ok && n.Type == core.NoteTypeRule {
			lower := strings.ToLower(n.Body)
			switch {
			case strings.Contains(lower, "mode: autonomous"):
				return core.WritePolicyAutonomous
			case strings.Contains(lower, "mode: comment-only"):
				return core.WritePolicyCommentOnly
			case strings.Contains(lower, "mode: ask"):
				return core.WritePolicyAsk
			}
		}
	}
	if proj.Manifest.Novel != nil && validPolicy(proj.Manifest.Novel.WritePolicy) {
		return proj.Manifest.Novel.WritePolicy
	}
	return core.WritePolicyAsk
}

// CheckPolicy enforces Write Policy rules for a given action tier.
func CheckPolicy(policy core.WritePolicy, tier ActionTier) error {
	if tier == TierRead {
		return nil
	}
	switch policy {
	case core.WritePolicyAutonomous:
		return nil
	case core.WritePolicyCommentOnly:
		if tier == TierAnnotate {
			return nil
		}
		return fmt.Errorf(
			"%w (policy=comment-only): prose/structure/bible mutations are blocked; use add_comment instead",
			ErrPolicyBlocked,
		)
	case core.WritePolicyAsk:
		return fmt.Errorf(
			"%w (policy=ask): direct mutations require autonomous mode or explicit CLI/author approval",
			ErrPolicyBlocked,
		)
	default:
		return fmt.Errorf("%w: unknown policy %q", ErrPolicyBlocked, policy)
	}
}

// AppendJournal appends an audit entry to .novel/journal.jsonl.
func AppendJournal(proj *storage.Project, entry core.JournalEntry) error {
	if entry.Timestamp.IsZero() {
		entry.Timestamp = time.Now().UTC()
	}
	path := filepath.Join(proj.Root, ".novel", "journal.jsonl")
	if err := os.MkdirAll(filepath.Dir(path), journalDirPerm); err != nil {
		return err
	}
	line, err := json.Marshal(entry)
	if err != nil {
		return err
	}
	line = append(line, '\n')
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, journalFilePerm)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	_, err = f.Write(line)
	return err
}

func validPolicy(p core.WritePolicy) bool {
	return p == core.WritePolicyAsk || p == core.WritePolicyCommentOnly || p == core.WritePolicyAutonomous
}
