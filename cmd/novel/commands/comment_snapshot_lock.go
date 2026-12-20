package commands

import (
	"fmt"
	"time"

	"github.com/spf13/cobra"

	"github.com/darkliquid/novel/pkg/comments"
	"github.com/darkliquid/novel/pkg/core"
	"github.com/darkliquid/novel/pkg/lock"
	"github.com/darkliquid/novel/pkg/snapshot"
)

const defaultLockTTL = 5 * time.Minute

var commentCmd = &cobra.Command{
	Use:   "comment",
	Short: "Manage multi-granularity editorial todos and margin comments",
}

var (
	cmtScope           string
	cmtTarget          string
	cmtQuote           string
	cmtKind            string
	cmtBody            string
	cmtReplace         string
	cmtListScope       string
	cmtListTarget      string
	cmtListStatus      string
	cmtListKind        string
	cmtResolveStatus   string
	cmtImportAuthor    string
	cmtImportDefKind   string
	cmtImportHighlight string
	cmtImportDryRun    bool
)

var commentAddCmd = &cobra.Command{
	Use:   "add",
	Short: "Add a todo or comment",
	RunE: func(_ *cobra.Command, _ []string) error {
		proj, err := openProj()
		if err != nil {
			return err
		}
		c, err := comments.AddComment(proj, core.Comment{
			Scope:            core.CommentScope(cmtScope),
			TargetID:         cmtTarget,
			Quote:            cmtQuote,
			Kind:             cmtKind,
			Body:             cmtBody,
			SuggestedReplace: cmtReplace,
		})
		if err != nil {
			return err
		}
		if flagJSON {
			return printJSON(c)
		}
		fmt.Printf("Added comment %s [%s/%s]: %s\n", c.ID, c.Scope, c.Kind, c.Body)
		return nil
	},
}

var commentListCmd = &cobra.Command{
	Use:   subcmdList,
	Short: "List editorial todos and comments",
	RunE: func(_ *cobra.Command, _ []string) error {
		proj, err := openProj()
		if err != nil {
			return err
		}
		all, err := comments.LoadComments(proj)
		if err != nil {
			return err
		}
		filtered := comments.FilterComments(
			all,
			core.CommentScope(cmtListScope),
			cmtListTarget,
			core.CommentStatus(cmtListStatus),
			cmtListKind,
		)
		if flagJSON {
			return printJSON(filtered)
		}
		for _, c := range filtered {
			fmt.Printf("- %s [%s|%s|%s] target=%s: %s\n", c.ID, c.Status, c.Scope, c.Kind, c.TargetID, c.Body)
		}
		return nil
	},
}

var commentResolveCmd = &cobra.Command{
	Use:   "resolve <comment-id>",
	Short: "Resolve or update a comment's status",
	Args:  cobra.ExactArgs(1),
	RunE: func(_ *cobra.Command, args []string) error {
		proj, err := openProj()
		if err != nil {
			return err
		}
		c, err := comments.ResolveComment(proj, args[0], core.CommentStatus(cmtResolveStatus))
		if err != nil {
			return err
		}
		if flagJSON {
			return printJSON(c)
		}
		fmt.Printf("Comment %s marked %s\n", c.ID, c.Status)
		return nil
	},
}

var commentApplyCmd = &cobra.Command{
	Use:   "apply <comment-id>",
	Short: "Apply a comment's suggested replacement into prose and resolve it",
	Args:  cobra.ExactArgs(1),
	RunE: func(_ *cobra.Command, args []string) error {
		proj, err := openProj()
		if err != nil {
			return err
		}
		c, err := comments.ApplySuggestion(proj, args[0])
		if err != nil {
			return err
		}
		if flagJSON {
			return printJSON(c)
		}
		fmt.Printf("Applied suggestion for %s and marked resolved\n", c.ID)
		return nil
	},
}

var commentImportCmd = &cobra.Command{
	Use:     "import <koreader-lua-json-sdr-or-epub>",
	Aliases: []string{"sync"},
	Short:   "Import or sync external e-reader notes and highlights (KOReader metadata.epub.lua / JSON)",
	Args:    cobra.ExactArgs(1),
	RunE: func(_ *cobra.Command, args []string) error {
		proj, err := openProj()
		if err != nil {
			return err
		}
		res, err := comments.SyncReaderAnnotations(proj, args[0], comments.ReaderSyncOptions{
			Author:      cmtImportAuthor,
			DefaultKind: cmtImportDefKind,
			HighlightAs: cmtImportHighlight,
			DryRun:      cmtImportDryRun,
		})
		if err != nil {
			return err
		}
		if flagJSON {
			return printJSON(res)
		}
		prefix := "Synced"
		if res.DryRun {
			prefix = "Dry-run"
		}
		fmt.Printf(
			"%s %d annotation(s) from %s (%s): created=%d updated=%d skipped=%d unmatched=%d\n",
			prefix, res.Total, res.Source, res.Format, res.Created, res.Updated, res.Skipped, res.Unmatched,
		)
		for _, item := range res.Items {
			if item.Action == "unmatched" {
				fmt.Printf("  ! unmatched: %q (%s)\n", item.Quote, item.Reason)
			}
		}
		return nil
	},
}

var snapshotCmd = &cobra.Command{
	Use:   "snapshot",
	Short: "Manage NEO-compatible snapshots and zip backups",
}

var snapKind string

var snapshotCreateCmd = &cobra.Command{
	Use:   subcmdCreate,
	Short: "Create a NEO-compatible snapshot",
	RunE: func(_ *cobra.Command, _ []string) error {
		proj, err := openProj()
		if err != nil {
			return err
		}
		info, err := snapshot.CreateSnapshot(proj, snapKind)
		if err != nil {
			return err
		}
		if flagJSON {
			return printJSON(info)
		}
		fmt.Printf("Created snapshot %s (%d chapters, %d words)\n", info.Name, info.ChapterCount, info.TotalWords)
		return nil
	},
}

var snapshotListCmd = &cobra.Command{
	Use:   "list",
	Short: "List saved snapshots",
	RunE: func(_ *cobra.Command, _ []string) error {
		proj, err := openProj()
		if err != nil {
			return err
		}
		list, err := snapshot.ListSnapshots(proj)
		if err != nil {
			return err
		}
		if flagJSON {
			return printJSON(list)
		}
		for _, s := range list {
			fmt.Printf("- %s (%s, %d chapters, %d words)\n", s.Name, s.At, s.ChapterCount, s.TotalWords)
		}
		return nil
	},
}

var snapshotRestoreCmd = &cobra.Command{
	Use:   "restore <snapshot-name>",
	Short: "Restore manuscript chapters from a snapshot",
	Args:  cobra.ExactArgs(1),
	RunE: func(_ *cobra.Command, args []string) error {
		proj, err := openProj()
		if err != nil {
			return err
		}
		if err := snapshot.RestoreSnapshot(proj, args[0]); err != nil {
			return err
		}
		fmt.Printf("Restored snapshot %s\n", args[0])
		return nil
	},
}

var lockCmd = &cobra.Command{
	Use:   "lock",
	Short: "Check external locks or manage cooperative agent leases",
}

var (
	lockOwner string
	lockTTL   time.Duration
)

var lockStatusCmd = &cobra.Command{
	Use:   "status",
	Short: "Check external editor locks (verrous/) and active leases",
	RunE: func(cmd *cobra.Command, _ []string) error {
		lm := lock.NewManager(flagProject)
		ext, extErr := lm.CheckExternalLocks()
		leases, err := lm.ListLeases(cmd.Context())
		if err != nil {
			return err
		}
		if flagJSON {
			return printJSON(map[string]any{
				"externalLocked": extErr != nil,
				"externalLocks":  ext,
				"leases":         leases,
			})
		}
		fmt.Printf("External locks: %d | Active leases: %d\n", len(ext), len(leases))
		for _, l := range leases {
			fmt.Printf(
				"- %s (owner=%s, token=%s, expires=%s)\n",
				l.Resource,
				l.Owner,
				l.Token,
				l.ExpiresAt.Format(time.RFC3339),
			)
		}
		return nil
	},
}

var lockAcquireCmd = &cobra.Command{
	Use:   "acquire <resource>",
	Short: "Acquire a cooperative lease on a resource",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		lm := lock.NewManager(flagProject)
		l, err := lm.AcquireLease(cmd.Context(), args[0], lockOwner, lockTTL)
		if err != nil {
			return err
		}
		if flagJSON {
			return printJSON(l)
		}
		fmt.Printf("Acquired %s (token=%s, expires=%s)\n", l.Resource, l.Token, l.ExpiresAt.Format(time.RFC3339))
		return nil
	},
}

func init() {
	commentAddCmd.Flags().
		StringVar(&cmtScope, "scope", "", "Scope: book|act|chapter|scene|paragraph|sentence|span|note")
	commentAddCmd.Flags().StringVar(&cmtTarget, "target", "", "Target ID")
	commentAddCmd.Flags().StringVar(&cmtQuote, "quote", "", "Exact quote anchor")
	commentAddCmd.Flags().
		StringVar(&cmtKind, "kind", "todo", "Kind: todo|comment|question|continuity|pacing|line_edit|ai_review")
	commentAddCmd.Flags().StringVar(&cmtBody, "body", "", "Comment text")
	commentAddCmd.Flags().StringVar(&cmtReplace, "replace", "", "Suggested replacement text")
	_ = commentAddCmd.MarkFlagRequired("body")

	commentListCmd.Flags().StringVar(&cmtListScope, "scope", "", "Filter scope")
	commentListCmd.Flags().StringVar(&cmtListTarget, "target", "", "Filter target ID")
	commentListCmd.Flags().StringVar(&cmtListStatus, "status", "", "Filter status")
	commentListCmd.Flags().StringVar(&cmtListKind, "kind", "", "Filter kind")

	commentResolveCmd.Flags().StringVar(&cmtResolveStatus, "status", "resolved", "New status")
	commentImportCmd.Flags().StringVar(&cmtImportAuthor, "author", "", "Author attributed to imported reader notes")
	commentImportCmd.Flags().
		StringVar(&cmtImportDefKind, "default-kind", "", "Fallback comment kind (default: comment)")
	commentImportCmd.Flags().
		StringVar(&cmtImportHighlight, "highlight-as", "", "Note-less highlight handling: comment|ignore")
	commentImportCmd.Flags().BoolVar(&cmtImportDryRun, "dry-run", false, "Preview matches without writing comments")
	commentCmd.AddCommand(commentAddCmd, commentListCmd, commentResolveCmd, commentApplyCmd, commentImportCmd)

	snapshotCreateCmd.Flags().StringVar(&snapKind, "kind", "m", "Snapshot kind tag")
	snapshotCmd.AddCommand(snapshotCreateCmd, snapshotListCmd, snapshotRestoreCmd)

	lockAcquireCmd.Flags().StringVar(&lockOwner, "owner", "cli", "Lease owner")
	lockAcquireCmd.Flags().DurationVar(&lockTTL, "ttl", defaultLockTTL, "Lease TTL")
	lockCmd.AddCommand(lockStatusCmd, lockAcquireCmd)

	rootCmd.AddCommand(commentCmd, snapshotCmd, lockCmd)
}
