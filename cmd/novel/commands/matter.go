package commands

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"

	"github.com/darkliquid/novel/pkg/core"
	"github.com/darkliquid/novel/pkg/storage"
)

const (
	flagMatterPlacement = "placement"
	flagMatterTitle     = "title"
	flagMatterAttr      = "attribution"
	flagMatterFile      = "file"
	flagMatterTOC       = "toc"
	flagMatterNoTOC     = "no-toc"
	flagEpigraphText    = "text"
	flagEpigraphClear   = "clear"
)

type matterListOutput struct {
	Front      []core.MatterSection `json:"front"`
	Back       []core.MatterSection `json:"back"`
	TotalWords int                  `json:"totalWords"`
}

type matterReorderOutput struct {
	Placement core.MatterPlacement `json:"placement"`
	IDs       []string             `json:"ids"`
}

type matterDeleteOutput struct {
	Deleted   bool                 `json:"deleted"`
	ID        string               `json:"id"`
	Placement core.MatterPlacement `json:"placement"`
	Title     string               `json:"title"`
}

type chapterEpigraphOutput struct {
	ChapterID string                `json:"chapterId"`
	Epigraph  *core.ChapterEpigraph `json:"epigraph"`
}

var (
	matterListPlacement     string
	matterCreateKind        string
	matterCreatePlacement   string
	matterCreateTitle       string
	matterCreateAttribution string
	matterCreateFile        string
	matterCreateTOC         bool
	matterCreateNoTOC       bool

	matterWriteFile        string
	matterWriteTitle       string
	matterWriteAttribution string
	matterWriteTOC         bool
	matterWriteNoTOC       bool

	matterReorderPlacement string

	chapterEpigraphText        string
	chapterEpigraphFile        string
	chapterEpigraphAttribution string
	chapterEpigraphClear       bool
)

var matterCmd = &cobra.Command{
	Use:   "matter",
	Short: "Manage front and back matter (foreword, epigraph, dedication, afterword, etc.)",
}

var matterListCmd = &cobra.Command{
	Use:   "list",
	Short: "List front and back matter sections",
	Args:  cobra.NoArgs,
	RunE:  runMatterList,
}

var matterCreateCmd = &cobra.Command{
	Use:   subcmdCreate,
	Short: "Create a front or back matter section",
	Args:  cobra.NoArgs,
	RunE:  runMatterCreate,
}

var matterReadCmd = &cobra.Command{
	Use:   "read <ref>",
	Short: "Read a front or back matter section by ID, number, kind, or title",
	Args:  cobra.ExactArgs(1),
	RunE:  runMatterRead,
}

var matterWriteCmd = &cobra.Command{
	Use:   "write <ref>",
	Short: "Update prose and/or metadata for an existing matter section",
	Args:  cobra.ExactArgs(1),
	RunE:  runMatterWrite,
}

var matterReorderCmd = &cobra.Command{
	Use:   "reorder <id>...",
	Short: "Reorder front or back matter sections",
	Args:  cobra.MinimumNArgs(1),
	RunE:  runMatterReorder,
}

var matterDeleteCmd = &cobra.Command{
	Use:   "delete <ref>",
	Short: "Delete a front or back matter section",
	Args:  cobra.ExactArgs(1),
	RunE:  runMatterDelete,
}

var chapterEpigraphCmd = &cobra.Command{
	Use:   "epigraph <chapter>",
	Short: "Show, set, or clear a chapter epigraph",
	Args:  cobra.ExactArgs(1),
	RunE:  runChapterEpigraph,
}

func runMatterList(cmd *cobra.Command, _ []string) error {
	placement := core.MatterPlacement(strings.TrimSpace(matterListPlacement))
	if placement != "" && !core.ValidMatterPlacement(placement) {
		return fmt.Errorf("invalid matter placement %q (expected front or back)", placement)
	}
	proj, err := openProj()
	if err != nil {
		return err
	}
	allFront, allBack, err := proj.LoadAllMatter()
	if err != nil {
		return err
	}
	front, back := allFront, allBack
	backStartIdx := len(allFront) + 1
	switch placement {
	case core.MatterFront:
		back = nil
	case core.MatterBack:
		front = nil
	default:
	}
	if front == nil {
		front = []core.MatterSection{}
	}
	if back == nil {
		back = []core.MatterSection{}
	}

	totalWords := sumMatterWords(front) + sumMatterWords(back)
	payload := matterListOutput{
		Front:      front,
		Back:       back,
		TotalWords: totalWords,
	}
	text := formatMatterListText(placement, front, back, backStartIdx, totalWords)
	return writeCLIOutput(cmd.OutOrStdout(), payload, text)
}

func sumMatterWords(sections []core.MatterSection) int {
	total := 0
	for _, sec := range sections {
		total += sec.WordCount
	}
	return total
}

func matterTOCTag(sec core.MatterSection) string {
	switch {
	case sec.PreTOC && sec.IncludeInTOC:
		return "[pre-TOC, TOC]"
	case sec.PreTOC:
		return "[pre-TOC]"
	case sec.IncludeInTOC:
		return "[TOC]"
	default:
		return "[no-TOC]"
	}
}

func formatMatterListText(
	placement core.MatterPlacement,
	front, back []core.MatterSection,
	backStartIdx, totalWords int,
) string {
	if len(front) == 0 && len(back) == 0 {
		if placement != "" {
			return fmt.Sprintf("No %s matter sections.\n", placement)
		}
		return "No front or back matter sections.\n"
	}

	var sb strings.Builder
	if len(front) > 0 {
		sb.WriteString("Front Matter:\n")
		writeMatterGroup(&sb, front, 1)
	}
	if len(back) > 0 {
		if len(front) > 0 {
			sb.WriteByte('\n')
		}
		sb.WriteString("Back Matter:\n")
		writeMatterGroup(&sb, back, backStartIdx)
	}
	fmt.Fprintf(&sb, "\nTotal paratext: %d words\n", totalWords)
	return sb.String()
}

func writeMatterGroup(sb *strings.Builder, sections []core.MatterSection, startIdx int) {
	idx := startIdx
	for _, sec := range sections {
		fmt.Fprintf(
			sb,
			"  %d. [%s] %s — %s %s (%d words)\n",
			idx,
			sec.ID,
			sec.Kind,
			sec.Title,
			matterTOCTag(sec),
			sec.WordCount,
		)
		idx++
	}
}

func resolveMatterTOCFlag(cmd *cobra.Command, tocVal, noTOCVal bool) (*bool, bool, error) {
	tocSet := cmd.Flags().Changed(flagMatterTOC)
	noTOCSet := cmd.Flags().Changed(flagMatterNoTOC)
	if (tocVal && noTOCVal) || (tocSet && noTOCSet) {
		return nil, false, errors.New("cannot combine --toc and --no-toc")
	}
	switch {
	case tocSet:
		v := tocVal
		return &v, true, nil
	case noTOCSet:
		v := !noTOCVal
		return &v, true, nil
	default:
		return nil, false, nil
	}
}

func runMatterCreate(cmd *cobra.Command, _ []string) error {
	kind := core.MatterKind(strings.TrimSpace(matterCreateKind))
	if kind == "" {
		return errors.New("matter create requires --kind")
	}
	if !core.ValidMatterKind(kind) {
		return fmt.Errorf("invalid matter kind %q", kind)
	}
	includeInTOC, _, err := resolveMatterTOCFlag(cmd, matterCreateTOC, matterCreateNoTOC)
	if err != nil {
		return err
	}

	rawContent := ""
	isMarkdown := true
	if cmd.Flags().Changed(flagMatterFile) || strings.TrimSpace(matterCreateFile) != "" {
		rawContent, isMarkdown, err = readMatterFileInput(matterCreateFile)
		if err != nil {
			return err
		}
	}

	proj, err := openProj()
	if err != nil {
		return err
	}
	entry := core.MatterEntry{
		Kind:         kind,
		Title:        matterCreateTitle,
		Attribution:  matterCreateAttribution,
		IncludeInTOC: includeInTOC,
	}
	sec, err := proj.CreateMatter(
		core.MatterPlacement(strings.TrimSpace(matterCreatePlacement)),
		entry,
		rawContent,
		isMarkdown,
	)
	if err != nil {
		return err
	}
	text := fmt.Sprintf("Created %s matter %s (%s)\n", sec.Placement, sec.ID, sec.Title)
	return writeCLIOutput(cmd.OutOrStdout(), sec, text)
}

func runMatterRead(cmd *cobra.Command, args []string) error {
	proj, err := openProj()
	if err != nil {
		return err
	}
	sec, err := proj.ResolveMatter(args[0])
	if err != nil {
		return err
	}

	var sb strings.Builder
	fmt.Fprintf(&sb, "# %s (%s %s, %d words)\n", sec.Title, sec.Placement, sec.Kind, sec.WordCount)
	if sec.Attribution != "" {
		fmt.Fprintf(&sb, "Attribution: %s\n", sec.Attribution)
	}
	if sec.PlainText != "" {
		sb.WriteByte('\n')
		sb.WriteString(sec.PlainText)
		sb.WriteByte('\n')
	}
	return writeCLIOutput(cmd.OutOrStdout(), sec, sb.String())
}

func findMatterManifestEntry(proj *storage.Project, placement core.MatterPlacement, id string) core.MatterEntry {
	for _, entry := range proj.ListMatter(placement) {
		if entry.ID == id {
			return entry
		}
	}
	return core.MatterEntry{ID: id}
}

type matterWriteChanges struct {
	fileSet      bool
	titleSet     bool
	attrSet      bool
	tocChanged   bool
	includeInTOC *bool
}

func (c matterWriteChanges) metaChanged() bool {
	return c.titleSet || c.attrSet || c.tocChanged
}

func readMatterFileInput(path string) (string, bool, error) {
	if strings.TrimSpace(path) == "" {
		return "", false, errors.New("--file path cannot be empty")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return "", false, err
	}
	isMarkdown := !strings.EqualFold(filepath.Ext(path), ".html")
	return string(raw), isMarkdown, nil
}

func applyMatterWriteMeta(
	proj *storage.Project,
	sec core.MatterSection,
	ch matterWriteChanges,
) (core.MatterSection, error) {
	existing := findMatterManifestEntry(proj, sec.Placement, sec.ID)
	title := existing.Title
	if ch.titleSet {
		title = matterWriteTitle
	}
	attr := existing.Attribution
	if ch.attrSet {
		attr = matterWriteAttribution
	}
	includeInTOC := existing.IncludeInTOC
	if ch.tocChanged {
		includeInTOC = ch.includeInTOC
	}
	return proj.UpdateMatterMeta(sec.ID, "", "", title, attr, includeInTOC)
}

func runMatterWrite(cmd *cobra.Command, args []string) error {
	includeInTOC, tocChanged, err := resolveMatterTOCFlag(cmd, matterWriteTOC, matterWriteNoTOC)
	if err != nil {
		return err
	}
	ch := matterWriteChanges{
		fileSet:      cmd.Flags().Changed(flagMatterFile),
		titleSet:     cmd.Flags().Changed(flagMatterTitle),
		attrSet:      cmd.Flags().Changed(flagMatterAttr),
		tocChanged:   tocChanged,
		includeInTOC: includeInTOC,
	}
	if !ch.fileSet && !ch.metaChanged() {
		return errors.New("matter write requires at least one of --file, --title, --attribution, --toc, or --no-toc")
	}

	rawContent := ""
	isMarkdown := true
	if ch.fileSet {
		var err error
		rawContent, isMarkdown, err = readMatterFileInput(matterWriteFile)
		if err != nil {
			return err
		}
	}

	proj, err := openProj()
	if err != nil {
		return err
	}
	sec, err := proj.ResolveMatter(args[0])
	if err != nil {
		return err
	}

	if ch.metaChanged() {
		sec, err = applyMatterWriteMeta(proj, sec, ch)
		if err != nil {
			return err
		}
	}
	if ch.fileSet {
		sec, err = proj.SaveMatter(sec.ID, rawContent, isMarkdown)
		if err != nil {
			return err
		}
	}

	text := fmt.Sprintf("Saved matter %s (%s, %d words)\n", sec.ID, sec.Title, sec.WordCount)
	return writeCLIOutput(cmd.OutOrStdout(), sec, text)
}

func runMatterReorder(cmd *cobra.Command, args []string) error {
	placement := core.MatterPlacement(strings.TrimSpace(matterReorderPlacement))
	proj, err := openProj()
	if err != nil {
		return err
	}
	if err := proj.ReorderMatter(placement, args); err != nil {
		return err
	}
	payload := matterReorderOutput{
		Placement: placement,
		IDs:       args,
	}
	text := fmt.Sprintf("Reordered %s matter (%d sections)\n", placement, len(args))
	return writeCLIOutput(cmd.OutOrStdout(), payload, text)
}

func runMatterDelete(cmd *cobra.Command, args []string) error {
	proj, err := openProj()
	if err != nil {
		return err
	}
	sec, err := proj.ResolveMatter(args[0])
	if err != nil {
		return err
	}
	if err := proj.DeleteMatter(sec.ID); err != nil {
		return err
	}
	payload := matterDeleteOutput{
		Deleted:   true,
		ID:        sec.ID,
		Placement: sec.Placement,
		Title:     sec.Title,
	}
	text := fmt.Sprintf("Deleted %s matter %s (%s)\n", sec.Placement, sec.ID, sec.Title)
	return writeCLIOutput(cmd.OutOrStdout(), payload, text)
}

func runChapterEpigraph(cmd *cobra.Command, args []string) error {
	textSet := cmd.Flags().Changed(flagEpigraphText)
	fileSet := cmd.Flags().Changed(flagMatterFile)
	attrSet := cmd.Flags().Changed(flagMatterAttr)

	if chapterEpigraphClear && (textSet || fileSet || attrSet) {
		return errors.New("cannot combine --clear with --text, --file, or --attribution")
	}
	if textSet && fileSet {
		return errors.New("cannot combine --text and --file")
	}

	proj, err := openProj()
	if err != nil {
		return err
	}
	chID, chNum, err := proj.ResolveChapter(args[0])
	if err != nil {
		return err
	}

	if !chapterEpigraphClear && !textSet && !fileSet && !attrSet {
		return printChapterEpigraph(cmd, proj, chID, chNum)
	}
	if chapterEpigraphClear {
		if err := proj.SetChapterEpigraph(chID, core.ChapterEpigraph{}); err != nil {
			return err
		}
		text := fmt.Sprintf("Cleared epigraph for Chapter %d (%s)\n", chNum, proj.Manifest.ChapterTitles[chID])
		return writeCLIOutput(cmd.OutOrStdout(), chapterEpigraphOutput{ChapterID: chID}, text)
	}

	text, err := resolveChapterEpigraphText(proj, chID, chNum, textSet, fileSet)
	if err != nil {
		return err
	}
	if err := proj.SetChapterEpigraph(chID, core.ChapterEpigraph{
		Text:        text,
		Attribution: chapterEpigraphAttribution,
	}); err != nil {
		return err
	}
	ch, err := proj.LoadChapter(chID, chNum)
	if err != nil {
		return err
	}
	outText := fmt.Sprintf("Updated epigraph for Chapter %d (%s)\n", ch.Number, ch.Title)
	return writeCLIOutput(cmd.OutOrStdout(), chapterEpigraphOutput{ChapterID: chID, Epigraph: ch.Epigraph}, outText)
}

func printChapterEpigraph(cmd *cobra.Command, proj *storage.Project, chID string, chNum int) error {
	ch, err := proj.LoadChapter(chID, chNum)
	if err != nil {
		return err
	}
	var text string
	if ch.Epigraph == nil {
		text = fmt.Sprintf("No epigraph set for Chapter %d (%s)\n", ch.Number, ch.Title)
	} else {
		var sb strings.Builder
		fmt.Fprintf(&sb, "Chapter %d (%s) epigraph:\n%s\n", ch.Number, ch.Title, ch.Epigraph.Text)
		if ch.Epigraph.Attribution != "" {
			fmt.Fprintf(&sb, "— %s\n", ch.Epigraph.Attribution)
		}
		text = sb.String()
	}
	return writeCLIOutput(cmd.OutOrStdout(), chapterEpigraphOutput{ChapterID: chID, Epigraph: ch.Epigraph}, text)
}

func resolveChapterEpigraphText(
	proj *storage.Project,
	chID string,
	chNum int,
	textSet, fileSet bool,
) (string, error) {
	var text string
	switch {
	case textSet:
		text = chapterEpigraphText
	case fileSet:
		raw, err := os.ReadFile(chapterEpigraphFile)
		if err != nil {
			return "", err
		}
		text = string(raw)
	default:
		ch, err := proj.LoadChapter(chID, chNum)
		if err != nil {
			return "", err
		}
		if ch.Epigraph == nil || strings.TrimSpace(ch.Epigraph.Text) == "" {
			return "", errors.New("chapter has no existing epigraph; provide --text or --file")
		}
		text = ch.Epigraph.Text
	}
	if strings.TrimSpace(text) == "" {
		return "", errors.New("epigraph text cannot be empty (use --clear to remove)")
	}
	return text, nil
}

func init() {
	matterListCmd.Flags().StringVar(
		&matterListPlacement,
		flagMatterPlacement,
		"",
		"Filter by placement: front or back",
	)

	matterCreateCmd.Flags().
		StringVar(&matterCreateKind, "kind", "", "Matter kind (e.g. foreword, copyright, afterword)")
	matterCreateCmd.Flags().StringVar(
		&matterCreatePlacement,
		flagMatterPlacement,
		"",
		"Override placement: front or back (defaults by kind)",
	)
	matterCreateCmd.Flags().StringVar(&matterCreateTitle, flagMatterTitle, "", "Optional display title override")
	matterCreateCmd.Flags().StringVar(
		&matterCreateAttribution,
		flagMatterAttr,
		"",
		"Optional attribution (e.g. foreword author or epigraph source)",
	)
	matterCreateCmd.Flags().StringVar(
		&matterCreateFile,
		flagMatterFile,
		"",
		"Optional Markdown or HTML file containing section prose",
	)
	matterCreateCmd.Flags().BoolVar(&matterCreateTOC, flagMatterTOC, false, "Include section in table of contents")
	matterCreateCmd.Flags().
		BoolVar(&matterCreateNoTOC, flagMatterNoTOC, false, "Exclude section from table of contents")

	matterWriteCmd.Flags().StringVar(
		&matterWriteFile,
		flagMatterFile,
		"",
		"Markdown or HTML file to replace section prose",
	)
	matterWriteCmd.Flags().StringVar(&matterWriteTitle, flagMatterTitle, "", "Update display title")
	matterWriteCmd.Flags().StringVar(&matterWriteAttribution, flagMatterAttr, "", "Update attribution")
	matterWriteCmd.Flags().BoolVar(&matterWriteTOC, flagMatterTOC, false, "Include section in table of contents")
	matterWriteCmd.Flags().BoolVar(&matterWriteNoTOC, flagMatterNoTOC, false, "Exclude section from table of contents")

	matterReorderCmd.Flags().StringVar(
		&matterReorderPlacement,
		flagMatterPlacement,
		"",
		"Matter placement to reorder: front or back",
	)
	_ = matterReorderCmd.MarkFlagRequired(flagMatterPlacement)

	matterCmd.AddCommand(
		matterListCmd,
		matterCreateCmd,
		matterReadCmd,
		matterWriteCmd,
		matterReorderCmd,
		matterDeleteCmd,
	)
	rootCmd.AddCommand(matterCmd)

	chapterEpigraphCmd.Flags().StringVar(&chapterEpigraphText, flagEpigraphText, "", "Epigraph quote text")
	chapterEpigraphCmd.Flags().StringVar(&chapterEpigraphFile, flagMatterFile, "", "Read epigraph text from file")
	chapterEpigraphCmd.Flags().
		StringVar(&chapterEpigraphAttribution, flagMatterAttr, "", "Optional epigraph attribution")
	chapterEpigraphCmd.Flags().BoolVar(&chapterEpigraphClear, flagEpigraphClear, false, "Remove the chapter epigraph")
	chapterCmd.AddCommand(chapterEpigraphCmd)
}
