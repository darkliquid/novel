package commands

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/darkliquid/novel/pkg/attribution"
	"github.com/darkliquid/novel/pkg/beats"
	"github.com/darkliquid/novel/pkg/bible"
	"github.com/darkliquid/novel/pkg/core"
	"github.com/darkliquid/novel/pkg/linker"
	"github.com/darkliquid/novel/pkg/lint/forensic"
	"github.com/darkliquid/novel/pkg/nlp"
	"github.com/darkliquid/novel/pkg/snapshot"
	"github.com/darkliquid/novel/pkg/storage"
)

var chapterCmd = &cobra.Command{
	Use:   "chapter",
	Short: "Manage chapters (list, create, read)",
}

var (
	chapterCreateTitle  string
	chapterCreateAfter  string
	chapterCreateBefore string
)

var chapterCreateCmd = &cobra.Command{
	Use:   subcmdCreate,
	Short: "Create a new chapter",
	RunE: func(cmd *cobra.Command, _ []string) error {
		if chapterCreateAfter != "" && chapterCreateBefore != "" {
			return errors.New("chapter create: cannot combine --after and --before")
		}
		proj, err := openProj()
		if err != nil {
			return err
		}
		var id string
		switch {
		case chapterCreateAfter != "":
			afterID, _, resolveErr := proj.ResolveChapter(chapterCreateAfter)
			if resolveErr != nil {
				return resolveErr
			}
			id, err = proj.InsertChapterAfter(afterID, chapterCreateTitle)
		case chapterCreateBefore != "":
			beforeID, _, resolveErr := proj.ResolveChapter(chapterCreateBefore)
			if resolveErr != nil {
				return resolveErr
			}
			id, err = proj.CreateChapter(chapterCreateTitle, beforeID)
		default:
			id, err = proj.CreateChapter(chapterCreateTitle, "")
		}
		if err != nil {
			return err
		}
		title := proj.Manifest.ChapterTitles[id]
		return writeCLIOutput(
			cmd.OutOrStdout(),
			map[string]string{"id": id, "title": title},
			fmt.Sprintf("Created chapter %s (%s)\n", id, title),
		)
	},
}

var chapterReadCmd = &cobra.Command{
	Use:   "read <chapter>",
	Short: "Read a chapter by number, ID, or title",
	Args:  cobra.ExactArgs(1),
	RunE: func(_ *cobra.Command, args []string) error {
		proj, err := openProj()
		if err != nil {
			return err
		}
		id, num, err := proj.ResolveChapter(args[0])
		if err != nil {
			return err
		}
		ch, err := proj.LoadChapter(id, num)
		if err != nil {
			return err
		}
		if flagJSON {
			return printJSON(ch)
		}
		fmt.Printf("# Chapter %d: %s (%d words, hash=%s)\n\n", ch.Number, ch.Title, ch.WordCount, ch.ContentHash)
		for i, sc := range ch.Scenes {
			if i > 0 {
				fmt.Println("\n***")
			}
			fmt.Println(sc.PlainText)
		}
		return nil
	},
}

var sceneCmd = &cobra.Command{
	Use:   "scene",
	Short: "Read or write individual scenes",
}

var (
	sceneCreateChapter   string
	sceneCreateAfter     = -1
	sceneCreateTitle     string
	sceneReadAttribution bool
	sceneWriteFile       string
	sceneWriteAuthor     string
	sceneWriteAI         bool
)

var sceneCreateCmd = &cobra.Command{
	Use:   subcmdCreate,
	Short: "Create a new scene in a chapter",
	RunE: func(cmd *cobra.Command, _ []string) error {
		proj, err := openProj()
		if err != nil {
			return err
		}
		if len(proj.Manifest.ChapterOrder) == 0 {
			return errors.New("scene create: project has no chapters")
		}
		var (
			chID  string
			chNum int
		)
		if sceneCreateChapter != "" {
			chID, chNum, err = proj.ResolveChapter(sceneCreateChapter)
			if err != nil {
				return err
			}
		} else {
			chNum = len(proj.Manifest.ChapterOrder)
			chID = proj.Manifest.ChapterOrder[chNum-1]
		}
		afterIdx := sceneCreateAfter
		if afterIdx < 0 {
			ch, loadErr := proj.LoadChapter(chID, chNum)
			if loadErr != nil {
				return loadErr
			}
			afterIdx = len(ch.Scenes)
		}
		sc, err := proj.InsertSceneAfter(chID, afterIdx, sceneCreateTitle)
		if err != nil {
			return err
		}
		text := fmt.Sprintf("Created scene %s\n", sc.ID)
		if sc.Title != "" {
			text = fmt.Sprintf("Created scene %s (%s)\n", sc.ID, sc.Title)
		}
		return writeCLIOutput(
			cmd.OutOrStdout(),
			map[string]any{
				"id":          sc.ID,
				"chapterId":   sc.ChapterID,
				"sceneInChap": sc.SceneInChap,
				"title":       sc.Title,
			},
			text,
		)
	},
}

var sceneReadCmd = &cobra.Command{
	Use:   "read <scene>",
	Short: "Read a scene by global number, chapter.scene, ID, or title",
	Args:  cobra.ExactArgs(1),
	RunE: func(_ *cobra.Command, args []string) error {
		proj, err := openProj()
		if err != nil {
			return err
		}
		_, sc, err := proj.ResolveScene(args[0])
		if err != nil {
			return err
		}
		if flagJSON {
			if sceneReadAttribution {
				idx, _ := attribution.LoadIndex(proj)
				sum, res := idx.AnalyzePlain(sc.ID, sc.Title, sc.PlainText, attribution.ResolveAuthor(proj, ""))
				return printJSON(map[string]any{"scene": sc, "attribution": sum, "sentences": res})
			}
			return printJSON(sc)
		}
		if sceneReadAttribution {
			idx, _ := attribution.LoadIndex(proj)
			sum, res := idx.AnalyzePlain(sc.ID, sc.Title, sc.PlainText, attribution.ResolveAuthor(proj, ""))
			fmt.Printf("# Scene #%d (%s) — %d words (human=%d, ai=%d, ai->human=%d)\n\n%s",
				sc.GlobalNum, sc.ID, sc.WordCount, sum.HumanWords, sum.AIWords, sum.HumanEditedAIWords,
				attribution.FormatAnnotatedSentences(res))
			return nil
		}
		fmt.Printf("# Scene #%d (%s) — %d words\n\n%s\n", sc.GlobalNum, sc.ID, sc.WordCount, sc.PlainText)
		return nil
	},
}

var sceneWriteCmd = &cobra.Command{
	Use:   "write <scene>",
	Short: "Replace a scene's prose from --file",
	Args:  cobra.ExactArgs(1),
	RunE: func(_ *cobra.Command, args []string) error {
		proj, err := openProj()
		if err != nil {
			return err
		}
		ch, sc, err := proj.ResolveScene(args[0])
		if err != nil {
			return err
		}
		raw, err := os.ReadFile(sceneWriteFile)
		if err != nil {
			return err
		}
		beforePlain := sc.PlainText
		_, _ = snapshot.SaveChapterVersion(proj, ch.ID, "cli-write-"+sc.ID)
		htmlStr, err := storage.MarkdownToNEOHTML(string(raw))
		if err != nil {
			return err
		}
		parsed, err := storage.ParseNEOHTML(ch.ID, ch.Number, htmlStr)
		if err != nil {
			return err
		}
		var newParas []core.Paragraph
		for _, ps := range parsed {
			newParas = append(newParas, ps.Paragraphs...)
		}
		ch.Scenes[sc.SceneInChap-1].Paragraphs = newParas
		hash, err := proj.SaveChapter(ch.ID, ch.Scenes)
		if err != nil {
			return err
		}
		mode := attribution.ModeHuman
		actor := "cli"
		if sceneWriteAI {
			mode = attribution.ModeAI
			actor = "cli-agent"
		}
		if reloaded, rErr := proj.LoadChapter(
			ch.ID,
			ch.Number,
		); rErr == nil &&
			sc.SceneInChap-1 < len(reloaded.Scenes) {
			_, _ = attribution.RecordDiff(
				proj, sc.ID, beforePlain, reloaded.Scenes[sc.SceneInChap-1].PlainText,
				sceneWriteAuthor, actor, mode,
			)
		}
		total, _ := proj.RecalcWordCount()
		if flagJSON {
			return printJSON(map[string]any{"sceneId": sc.ID, "contentHash": hash, "totalWords": total})
		}
		fmt.Printf("Saved scene %s (hash=%s, book words=%d)\n", sc.ID, hash, total)
		return nil
	},
}

type sceneBeatsParagraph struct {
	ParagraphIndex int      `json:"paragraphIndex"`
	Beats          []string `json:"beats"`
	OneLiner       string   `json:"oneLiner,omitempty"`
	Source         string   `json:"source"`
	Entities       []string `json:"entities,omitempty"`
}

type sceneBeatsOutput struct {
	SceneID    string                `json:"sceneId"`
	GlobalNum  int                   `json:"globalNum"`
	ChapterID  string                `json:"chapterId"`
	Title      string                `json:"title,omitempty"`
	Paragraphs []sceneBeatsParagraph `json:"paragraphs"`
}

type sceneBeatsCLIFlags struct {
	paraIdx    int
	oneLiner   bool
	beatsModel string
	ortLib     string
}

var sceneBeatsFlags = sceneBeatsCLIFlags{paraIdx: -1}

var sceneBeatsCmd = &cobra.Command{
	Use:   "beats <scene>",
	Short: "Extract offline paragraph beats and one-sentence summaries for a scene",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		return runSceneBeatsWithFlags(cmd.Context(), cmd.OutOrStdout(), args[0], sceneBeatsFlags)
	},
}

func runSceneBeats(out io.Writer, sceneRef string) error {
	return runSceneBeatsWithFlags(context.Background(), out, sceneRef, sceneBeatsCLIFlags{paraIdx: -1})
}

func runSceneBeatsWithFlags(ctx context.Context, out io.Writer, sceneRef string, f sceneBeatsCLIFlags) error {
	if ctx == nil {
		ctx = context.Background()
	}
	proj, err := openProj()
	if err != nil {
		return err
	}
	_, sc, err := proj.ResolveScene(sceneRef)
	if err != nil {
		return err
	}
	if f.paraIdx >= len(sc.Paragraphs) {
		return fmt.Errorf("paragraph index %d out of range (scene has %d paragraphs)", f.paraIdx, len(sc.Paragraphs))
	}

	g, err := bible.LoadGraph(proj)
	if err != nil || g == nil {
		g = &bible.Graph{Notes: map[string]core.Note{}}
	}
	var gz *linker.Gazetteer
	if len(g.Notes) > 0 {
		gz = linker.NewGazetteer(g)
	}

	cfg := beats.ConfigFromCore(proj.EffectiveBeatsConfig(), f.beatsModel, f.ortLib)
	summarizer := beats.NewSummarizer(cfg)
	if closer, ok := summarizer.(io.Closer); ok {
		defer func() { _ = closer.Close() }()
	}

	tagger := nlp.NewTagger()
	seg := forensic.NewSegmenter(nil, nil)
	payload, plainText, err := buildSceneBeatsOutput(ctx, sc, gz, tagger, seg, summarizer, f.paraIdx, f.oneLiner)
	if err != nil {
		return err
	}
	return writeCLIOutput(out, payload, plainText)
}

func buildSceneBeatsOutput(
	ctx context.Context,
	sc core.Scene,
	gz *linker.Gazetteer,
	tagger *nlp.Tagger,
	seg *forensic.Segmenter,
	summarizer beats.Summarizer,
	paraFilter int,
	showOneLiner bool,
) (sceneBeatsOutput, string, error) {
	out := sceneBeatsOutput{
		SceneID:    sc.ID,
		GlobalNum:  sc.GlobalNum,
		ChapterID:  sc.ChapterID,
		Title:      sc.Title,
		Paragraphs: make([]sceneBeatsParagraph, 0, len(sc.Paragraphs)),
	}
	var sb strings.Builder
	fmt.Fprintf(&sb, "# Beats — Scene #%d (%s)\n", sc.GlobalNum, sc.ID)

	for i, p := range sc.Paragraphs {
		if paraFilter >= 0 && i != paraFilter {
			continue
		}
		if strings.TrimSpace(p.PlainText) == "" {
			continue
		}
		var mentions []linker.Mention
		if gz != nil {
			mentions = gz.ScanParagraph(p, nil)
		}
		tagged := tagger.TagParagraph(p.PlainText, seg)
		in := beats.BuildParagraphInput(tagged, mentions, nil)
		res, err := summarizer.Summarize(ctx, in)
		if err != nil {
			return sceneBeatsOutput{}, "", err
		}
		if len(res.Beats) == 0 {
			continue
		}
		sb.WriteByte('\n')
		if showOneLiner && res.OneLiner != "" {
			fmt.Fprintf(&sb, "Summary: %s\n", res.OneLiner)
		}
		for _, b := range res.Beats {
			fmt.Fprintf(&sb, "• %s\n", b)
		}
		out.Paragraphs = append(out.Paragraphs, sceneBeatsParagraph{
			ParagraphIndex: i,
			Beats:          res.Beats,
			OneLiner:       res.OneLiner,
			Source:         res.Source,
			Entities:       collectUniqueMentionEntities(mentions),
		})
	}
	return out, sb.String(), nil
}

func collectUniqueMentionEntities(mentions []linker.Mention) []string {
	if len(mentions) == 0 {
		return nil
	}
	var entities []string
	for _, m := range mentions {
		label := strings.TrimSpace(m.Title)
		if label == "" {
			label = strings.TrimSpace(m.Surface)
		}
		if label == "" || slices.Contains(entities, label) {
			continue
		}
		entities = append(entities, label)
	}
	return entities
}

func init() {
	chapterCreateCmd.Flags().StringVar(&chapterCreateTitle, "title", "", "Chapter title")
	chapterCreateCmd.Flags().StringVar(
		&chapterCreateAfter, "after", "", "Insert immediately after this chapter (number, ID, or title)",
	)
	chapterCreateCmd.Flags().StringVar(
		&chapterCreateBefore, "before", "", "Insert immediately before this chapter (number, ID, or title)",
	)
	chapterCmd.AddCommand(chapterCreateCmd, chapterReadCmd)

	sceneCreateCmd.Flags().StringVar(
		&sceneCreateChapter, "chapter", "", "Target chapter (number, ID, or title; defaults to last chapter)",
	)
	sceneCreateCmd.Flags().IntVar(
		&sceneCreateAfter, "after", -1,
		"Insert after this 1-based scene number (0 = start of chapter, -1 = append at end)",
	)
	sceneCreateCmd.Flags().StringVar(&sceneCreateTitle, "title", "", "Optional scene title")
	sceneReadCmd.Flags().
		BoolVar(&sceneReadAttribution, "attribution", false, "Annotate each sentence with human vs. AI attribution")
	sceneWriteCmd.Flags().StringVar(&sceneWriteFile, "file", "", "Markdown file to write into scene")
	sceneWriteCmd.Flags().StringVar(&sceneWriteAuthor, "author", "", "Author name for attribution tracking")
	sceneWriteCmd.Flags().BoolVar(&sceneWriteAI, "ai", false, "Mark newly written sentences as AI-contributed")
	_ = sceneWriteCmd.MarkFlagRequired("file")
	sceneBeatsCmd.Flags().IntVar(
		&sceneBeatsFlags.paraIdx, "para", -1, "Optional 0-based paragraph index to summarize (default: all paragraphs)",
	)
	sceneBeatsCmd.Flags().BoolVar(
		&sceneBeatsFlags.oneLiner, "one-liner", false, "Include one-sentence summary lines in plain-text output",
	)
	sceneBeatsCmd.Flags().StringVar(
		&sceneBeatsFlags.beatsModel, "beats-model", "", "Optional INT8 encoder-only ONNX model path",
	)
	sceneBeatsCmd.Flags().StringVar(
		&sceneBeatsFlags.ortLib, "ort-lib", "", "Optional explicit path to libonnxruntime shared library",
	)
	sceneCmd.AddCommand(sceneCreateCmd, sceneReadCmd, sceneWriteCmd, sceneBeatsCmd)

	rootCmd.AddCommand(chapterCmd, sceneCmd)
}
