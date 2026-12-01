package commands

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/darkliquid/novel/pkg/bible"
	"github.com/darkliquid/novel/pkg/comments"
	"github.com/darkliquid/novel/pkg/core"
	"github.com/darkliquid/novel/pkg/snapshot"
	"github.com/darkliquid/novel/pkg/storage"
)

type cleanReport struct {
	DryRun          bool                      `json:"dryRun"`
	PreCleanSnap    string                    `json:"preCleanSnapshot,omitempty"`
	ChaptersCleaned int                       `json:"chaptersCleaned"`
	NotesCleaned    int                       `json:"notesCleaned"`
	SheetsCleaned   int                       `json:"sheetsCleaned"`
	CommentsCleaned int                       `json:"commentsCleaned"`
	ManifestCleaned bool                      `json:"manifestCleaned,omitempty"`
	Anomalies       storage.TextAnomalyReport `json:"anomalies"`
}

var cleanDryRun bool

var cleanCmd = &cobra.Command{
	Use:   "clean",
	Short: "Sanitize chapters, Bible notes, sheets, comments, and manifest of invisible/anomalous UTF-8 characters",
	RunE: func(_ *cobra.Command, _ []string) error {
		proj, err := openProj()
		if err != nil {
			return err
		}
		rep, err := runProjectClean(proj, cleanDryRun)
		if err != nil {
			return err
		}
		if flagJSON {
			return printJSON(rep)
		}
		mode := "cleaned"
		if rep.DryRun {
			mode = "dry-run"
		}
		fmt.Printf(
			"# Clean Report (%s): %d anomaly(ies) — chapters=%d notes=%d sheets=%d comments=%d manifest=%v\n",
			mode,
			rep.Anomalies.Total,
			rep.ChaptersCleaned,
			rep.NotesCleaned,
			rep.SheetsCleaned,
			rep.CommentsCleaned,
			rep.ManifestCleaned,
		)
		if rep.Anomalies.Total > 0 {
			fmt.Printf(
				"Breakdown: invisible=%d spaces=%d hyphens=%d separators=%d homoglyphs=%d nfc=%d whitespace=%d\n",
				rep.Anomalies.InvisibleChars,
				rep.Anomalies.AnomalousSpaces,
				rep.Anomalies.AnomalousHyphens,
				rep.Anomalies.LineSeparators,
				rep.Anomalies.Homoglyphs,
				rep.Anomalies.NonNFC,
				rep.Anomalies.WhitespaceCleanup,
			)
		}
		if rep.PreCleanSnap != "" {
			fmt.Printf("Snapshot: %s\n", rep.PreCleanSnap)
		}
		return nil
	},
}

func runProjectClean(proj *storage.Project, dryRun bool) (cleanReport, error) {
	rep := cleanReport{DryRun: dryRun}
	chapters, err := proj.LoadAllChapters()
	if err != nil {
		return rep, err
	}
	g, err := bible.LoadGraph(proj)
	if err != nil {
		return rep, err
	}
	cmts, err := comments.LoadComments(proj)
	if err != nil {
		return rep, err
	}

	dirtyChapters := findDirtyChapters(chapters, &rep.Anomalies)
	dirtyNotes := findDirtyNotes(g, &rep.Anomalies)
	dirtySheets := findDirtySheets(proj, chapters, &rep.Anomalies)
	dirtyComments := findDirtyComments(cmts, &rep.Anomalies)
	dirtyManifest := isManifestDirty(proj.Manifest, &rep.Anomalies)

	rep.ChaptersCleaned = len(dirtyChapters)
	rep.NotesCleaned = len(dirtyNotes)
	rep.SheetsCleaned = len(dirtySheets)
	rep.CommentsCleaned = dirtyComments
	rep.ManifestCleaned = dirtyManifest

	if dryRun || rep.Anomalies.Total == 0 {
		return rep, nil
	}
	if snap, sErr := snapshot.CreateSnapshot(proj, "pre-clean"); sErr == nil {
		rep.PreCleanSnap = snap.Name
	}
	for _, ch := range dirtyChapters {
		if _, sErr := proj.SaveChapter(ch.ID, ch.Scenes); sErr != nil {
			return rep, sErr
		}
	}
	for _, n := range dirtyNotes {
		if _, uErr := bible.UpsertNote(proj, g, n); uErr != nil {
			return rep, uErr
		}
	}
	for chID, sh := range dirtySheets {
		if sErr := proj.SaveSceneSheets(chID, sh); sErr != nil {
			return rep, sErr
		}
	}
	if dirtyComments > 0 {
		if cErr := comments.SaveComments(proj, cmts); cErr != nil {
			return rep, cErr
		}
	}
	if dirtyManifest {
		if mErr := proj.SaveManifest(); mErr != nil {
			return rep, mErr
		}
	}
	return rep, nil
}

func findDirtyChapters(chapters []core.Chapter, total *storage.TextAnomalyReport) []core.Chapter {
	var dirty []core.Chapter
	for _, ch := range chapters {
		var sub storage.TextAnomalyReport
		if ch.RawContent != "" {
			if projFormatIsHTML(ch.RawContent) {
				_, sub = storage.SanitizeHTML(ch.RawContent)
			} else {
				_, sub = storage.SanitizeText(ch.RawContent)
			}
		}
		if sub.Total > 0 {
			total.Merge(sub)
			dirty = append(dirty, ch)
		}
	}
	return dirty
}

func projFormatIsHTML(raw string) bool {
	for _, r := range raw {
		if r == ' ' || r == '\t' || r == '\n' || r == '\r' || r == '\uFEFF' {
			continue
		}
		return r == '<'
	}
	return false
}

func findDirtyNotes(g *bible.Graph, total *storage.TextAnomalyReport) []core.Note {
	var dirty []core.Note
	for _, n := range bible.ListNotes(g, "") {
		var sub storage.TextAnomalyReport
		sub.Merge(storage.InspectTextAnomalies(n.Title))
		sub.Merge(storage.InspectTextAnomalies(n.Body))
		for _, a := range n.Aliases {
			sub.Merge(storage.InspectTextAnomalies(a))
		}
		for _, a := range n.ContextualAliases {
			sub.Merge(storage.InspectTextAnomalies(a))
		}
		for k, v := range n.Fields {
			sub.Merge(storage.InspectTextAnomalies(k))
			sub.Merge(storage.InspectTextAnomalies(v))
		}
		if sub.Total > 0 {
			total.Merge(sub)
			dirty = append(dirty, n)
		}
	}
	return dirty
}

func findDirtySheets(
	proj *storage.Project,
	chapters []core.Chapter,
	total *storage.TextAnomalyReport,
) map[string][]core.SceneSheet {
	dirty := make(map[string][]core.SceneSheet)
	for _, ch := range chapters {
		sheets, err := proj.LoadSceneSheets(ch.ID)
		if err != nil || len(sheets) == 0 {
			continue
		}
		var sub storage.TextAnomalyReport
		for _, sh := range sheets {
			for _, field := range []string{
				sh.Title, sh.Synopsis, sh.POV, sh.Goal, sh.Conflict, sh.Turn, sh.Change, sh.CausalLink,
			} {
				sub.Merge(storage.InspectTextAnomalies(field))
			}
		}
		if sub.Total > 0 {
			total.Merge(sub)
			dirty[ch.ID] = sheets
		}
	}
	return dirty
}

func findDirtyComments(items []core.Comment, total *storage.TextAnomalyReport) int {
	dirtyCount := 0
	for _, c := range items {
		var sub storage.TextAnomalyReport
		for _, field := range []string{c.Author, c.Body, c.Quote, c.Prefix, c.Suffix, c.SuggestedReplace} {
			sub.Merge(storage.InspectTextAnomalies(field))
		}
		if sub.Total > 0 {
			total.Merge(sub)
			dirtyCount++
		}
	}
	return dirtyCount
}

func isManifestDirty(m core.BookManifest, total *storage.TextAnomalyReport) bool {
	var sub storage.TextAnomalyReport
	for _, field := range []string{m.Title, m.Subtitle, m.Series, m.Author} {
		sub.Merge(storage.InspectTextAnomalies(field))
	}
	for _, v := range m.ChapterTitles {
		sub.Merge(storage.InspectTextAnomalies(v))
	}
	for _, v := range m.ChapterNotes {
		sub.Merge(storage.InspectTextAnomalies(v))
	}
	for _, v := range m.SectionNotes {
		sub.Merge(storage.InspectTextAnomalies(v))
	}
	if sub.Total > 0 {
		total.Merge(sub)
		return true
	}
	return false
}

func init() {
	cleanCmd.Flags().BoolVar(&cleanDryRun, "dry-run", false, "Report detected anomalies without modifying files")
	rootCmd.AddCommand(cleanCmd)
}
