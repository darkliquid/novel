package commands

import (
	"fmt"
	"io"
	"os"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/darkliquid/novel/pkg/attribution"
	"github.com/darkliquid/novel/pkg/bible"
	"github.com/darkliquid/novel/pkg/core"
	"github.com/darkliquid/novel/pkg/linker"
	"github.com/darkliquid/novel/pkg/lint/forensic"
	"github.com/darkliquid/novel/pkg/lofi"
	"github.com/darkliquid/novel/pkg/snapshot"
	"github.com/darkliquid/novel/pkg/storage"
)

var chapterCmd = &cobra.Command{
	Use:   "chapter",
	Short: "Manage chapters (list, create, read)",
}

var chapterCreateTitle string

var chapterCreateCmd = &cobra.Command{
	Use:   "create",
	Short: "Create a new chapter",
	RunE: func(_ *cobra.Command, _ []string) error {
		proj, err := openProj()
		if err != nil {
			return err
		}
		id, err := proj.CreateChapter(chapterCreateTitle, "")
		if err != nil {
			return err
		}
		if flagJSON {
			return printJSON(map[string]string{"id": id, "title": proj.Manifest.ChapterTitles[id]})
		}
		fmt.Printf("Created chapter %s (%s)\n", id, proj.Manifest.ChapterTitles[id])
		return nil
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
	sceneReadAttribution bool
	sceneWriteFile       string
	sceneWriteAuthor     string
	sceneWriteAI         bool
)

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
	Entities       []string `json:"entities,omitempty"`
}

type sceneBeatsOutput struct {
	SceneID    string                `json:"sceneId"`
	GlobalNum  int                   `json:"globalNum"`
	ChapterID  string                `json:"chapterId"`
	Title      string                `json:"title,omitempty"`
	Paragraphs []sceneBeatsParagraph `json:"paragraphs"`
}

var sceneBeatsCmd = &cobra.Command{
	Use:   "beats <scene>",
	Short: "Extract deterministic SVO + dialogue + Story Bible beats for a scene",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		return runSceneBeats(cmd.OutOrStdout(), args[0])
	},
}

func runSceneBeats(out io.Writer, sceneRef string) error {
	proj, err := openProj()
	if err != nil {
		return err
	}
	_, sc, err := proj.ResolveScene(sceneRef)
	if err != nil {
		return err
	}

	g, err := bible.LoadGraph(proj)
	if err != nil || g == nil {
		g = &bible.Graph{Notes: map[string]core.Note{}}
	}
	mentionsByPara := make(map[int][]linker.Mention, len(sc.Paragraphs))
	if len(g.Notes) > 0 {
		gz := linker.NewGazetteer(g)
		for i, p := range sc.Paragraphs {
			mentionsByPara[i] = gz.ScanParagraph(p, nil)
		}
	}

	results := lofi.TransformScene(sc.Paragraphs, mentionsByPara, forensic.NewSegmenter(nil, nil), lofi.ModeBeats)
	payload, plainText := buildSceneBeatsOutput(sc, results)
	return writeCLIOutput(out, payload, plainText)
}

func buildSceneBeatsOutput(sc core.Scene, results []lofi.Result) (sceneBeatsOutput, string) {
	out := sceneBeatsOutput{
		SceneID:    sc.ID,
		GlobalNum:  sc.GlobalNum,
		ChapterID:  sc.ChapterID,
		Title:      sc.Title,
		Paragraphs: make([]sceneBeatsParagraph, 0, len(results)),
	}
	var sb strings.Builder
	fmt.Fprintf(&sb, "# Beats — Scene #%d (%s)\n", sc.GlobalNum, sc.ID)

	for i, res := range results {
		trimmed := strings.TrimSpace(res.Text)
		if trimmed == "" {
			continue
		}
		fmt.Fprintf(&sb, "\n%s\n", res.Text)
		rawLines := strings.Split(res.Text, "\n")
		beats := make([]string, 0, len(rawLines))
		for _, line := range rawLines {
			clean := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(line), "•"))
			if clean != "" {
				beats = append(beats, clean)
			}
		}
		entities := collectUniqueMentionEntities(res.Mentions)
		out.Paragraphs = append(out.Paragraphs, sceneBeatsParagraph{
			ParagraphIndex: i,
			Beats:          beats,
			Entities:       entities,
		})
	}
	return out, sb.String()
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
	chapterCmd.AddCommand(chapterCreateCmd, chapterReadCmd)

	sceneReadCmd.Flags().
		BoolVar(&sceneReadAttribution, "attribution", false, "Annotate each sentence with human vs. AI attribution")
	sceneWriteCmd.Flags().StringVar(&sceneWriteFile, "file", "", "Markdown file to write into scene")
	sceneWriteCmd.Flags().StringVar(&sceneWriteAuthor, "author", "", "Author name for attribution tracking")
	sceneWriteCmd.Flags().BoolVar(&sceneWriteAI, "ai", false, "Mark newly written sentences as AI-contributed")
	_ = sceneWriteCmd.MarkFlagRequired("file")
	sceneCmd.AddCommand(sceneReadCmd, sceneWriteCmd, sceneBeatsCmd)

	rootCmd.AddCommand(chapterCmd, sceneCmd)
}
