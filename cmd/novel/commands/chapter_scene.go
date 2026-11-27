package commands

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"

	"github.com/darkliquid/novel-mcp/pkg/core"
	"github.com/darkliquid/novel-mcp/pkg/snapshot"
	"github.com/darkliquid/novel-mcp/pkg/storage"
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
			return printJSON(sc)
		}
		fmt.Printf("# Scene #%d (%s) — %d words\n\n%s\n", sc.GlobalNum, sc.ID, sc.WordCount, sc.PlainText)
		return nil
	},
}

var sceneWriteFile string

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
		total, _ := proj.RecalcWordCount()
		if flagJSON {
			return printJSON(map[string]any{"sceneId": sc.ID, "contentHash": hash, "totalWords": total})
		}
		fmt.Printf("Saved scene %s (hash=%s, book words=%d)\n", sc.ID, hash, total)
		return nil
	},
}

func init() {
	chapterCreateCmd.Flags().StringVar(&chapterCreateTitle, "title", "", "Chapter title")
	chapterCmd.AddCommand(chapterCreateCmd, chapterReadCmd)

	sceneWriteCmd.Flags().StringVar(&sceneWriteFile, "file", "", "Markdown file to write into scene")
	_ = sceneWriteCmd.MarkFlagRequired("file")
	sceneCmd.AddCommand(sceneReadCmd, sceneWriteCmd)

	rootCmd.AddCommand(chapterCmd, sceneCmd)
}
