package storage_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/darkliquid/novel-mcp/pkg/core"
	"github.com/darkliquid/novel-mcp/pkg/storage"
)

func TestInitOpenAndRoundTripNEOProject(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "my-novel")

	proj, err := storage.InitProject(dir, "Test Novel", "Jane Doe", core.ProseFormatNEOHTML)
	if err != nil {
		t.Fatalf("InitProject failed: %v", err)
	}
	if proj.ProseFormat() != core.ProseFormatNEOHTML {
		t.Fatalf("expected neo-html format, got %q", proj.ProseFormat())
	}

	chID := proj.Manifest.ChapterOrder[0]
	md := `First scene with [[char:brandon-lee|Brandon]] and *rain*.

***

Second scene with **thunder** and [the harbour](@location:harbour).`
	htmlStr, err := storage.MarkdownToNEOHTML(md)
	if err != nil {
		t.Fatalf("MarkdownToNEOHTML failed: %v", err)
	}
	if !strings.Contains(htmlStr, `<p class="scene-break">***</p>`) {
		t.Fatalf("expected scene-break tag in %q", htmlStr)
	}
	if !strings.Contains(htmlStr, `<span data-entity="char:brandon-lee">Brandon</span>`) {
		t.Fatalf("expected entity span in %q", htmlStr)
	}

	scenes, err := storage.ParseNEOHTML(chID, 1, htmlStr)
	if err != nil {
		t.Fatalf("ParseNEOHTML failed: %v", err)
	}
	if len(scenes) != 2 {
		t.Fatalf("expected 2 scenes, got %d", len(scenes))
	}
	if len(scenes[0].Paragraphs[0].EntityRefs) != 1 || scenes[0].Paragraphs[0].EntityRefs[0].Surface != "Brandon" {
		t.Fatalf("unexpected entity refs: %+v", scenes[0].Paragraphs[0].EntityRefs)
	}

	if _, err := proj.SaveChapter(chID, scenes); err != nil {
		t.Fatalf("SaveChapter failed: %v", err)
	}
	totalWords, err := proj.RecalcWordCount()
	if err != nil {
		t.Fatalf("RecalcWordCount failed: %v", err)
	}
	if totalWords != 13 {
		t.Fatalf("expected 13 words, got %d", totalWords)
	}

	reopened, err := storage.OpenProject(dir)
	if err != nil {
		t.Fatalf("OpenProject failed: %v", err)
	}
	if reopened.Manifest.WordCount != 13 {
		t.Fatalf("expected persisted word count 13, got %d", reopened.Manifest.WordCount)
	}
	if _, _, err := reopened.ResolveScene("1.2"); err != nil {
		t.Fatalf("ResolveScene 1.2 failed: %v", err)
	}
	if _, _, err := reopened.ResolveScene("2"); err != nil {
		t.Fatalf("ResolveScene global 2 failed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "darlings.json")); err != nil {
		t.Fatalf("darlings.json missing: %v", err)
	}
}

func TestNoteMarkdownRoundTrip(t *testing.T) {
	t.Parallel()
	note := core.Note{
		ID:                "brandon-lee",
		Type:              core.NoteTypeCharacter,
		Title:             "Brandon Lee",
		Aliases:           []string{"Brandon", "Lee"},
		ContextualAliases: []string{"the courier"},
		Fields:            map[string]string{"role": "Protagonist", "age": "28"},
		Body:              "Wiry courier with a chipped tooth.",
	}
	raw, err := storage.RenderNoteMarkdown(note)
	if err != nil {
		t.Fatalf("RenderNoteMarkdown failed: %v", err)
	}
	parsed, err := storage.ParseNoteMarkdown("brandon-lee", raw)
	if err != nil {
		t.Fatalf("ParseNoteMarkdown failed: %v", err)
	}
	if parsed.Title != "Brandon Lee" || len(parsed.Aliases) != 2 || parsed.Fields["role"] != "Protagonist" {
		t.Fatalf("unexpected parsed note: %+v", parsed)
	}
}

func TestLayeredConfigPrecedence(t *testing.T) {
	root := t.TempDir()
	sysPath := filepath.Join(root, "etc", "novel", "config.json")
	xdgDir := filepath.Join(root, "xdg")
	userPath := filepath.Join(xdgDir, "novel", "config.json")
	projDir := filepath.Join(root, "book-work")

	t.Setenv("NOVEL_SYSTEM_CONFIG", sysPath)
	t.Setenv("XDG_CONFIG_HOME", xdgDir)

	if err := storage.SaveConfigFile(sysPath, core.LocalConfig{
		Author:      "System Author",
		WritePolicy: core.WritePolicyCommentOnly,
		Sync: core.SyncConfig{
			Transport: "git",
			Remote:    "upstream",
			Branch:    "trunk",
		},
		Embed: core.EmbedConfig{Provider: "hash", Dim: 256},
	}); err != nil {
		t.Fatal(err)
	}

	if err := storage.SaveConfigFile(userPath, core.LocalConfig{
		Author:      "User Author",
		WritePolicy: core.WritePolicyAutonomous,
		Sync: core.SyncConfig{
			Remote: "origin",
		},
	}); err != nil {
		t.Fatal(err)
	}

	if _, err := storage.InitProject(projDir, "Layered Test", "Book Primary", core.ProseFormatNEOHTML); err != nil {
		t.Fatal(err)
	}
	if _, err := storage.UpdateConfigFile(storage.ProjectConfigPath(projDir), func(cfg *core.LocalConfig) {
		cfg.Author = "Project CoAuthor"
		cfg.Sync.Branch = "alice-draft"
	}); err != nil {
		t.Fatal(err)
	}

	proj, err := storage.OpenProject(projDir)
	if err != nil {
		t.Fatal(err)
	}
	if proj.Config.EffectiveAuthor() != "Project CoAuthor" {
		t.Fatalf("expected project config author to win, got %q", proj.Config.EffectiveAuthor())
	}
	if proj.Config.WritePolicy != core.WritePolicyAutonomous {
		t.Fatalf("expected user config writePolicy autonomous to override system, got %q", proj.Config.WritePolicy)
	}
	effSync := proj.EffectiveSyncConfig()
	if effSync.Transport != "git" || effSync.Remote != "origin" || effSync.Branch != "alice-draft" {
		t.Fatalf("unexpected merged sync config: %+v", effSync)
	}
	if proj.EffectiveEmbedConfig().Dim != 256 {
		t.Fatalf("expected system fallback embed dim 256, got %+v", proj.EffectiveEmbedConfig())
	}
	if len(proj.ConfigSources) != 3 {
		t.Fatalf("expected 3 layered config sources, got %v", proj.ConfigSources)
	}
}

func FuzzHTMLCodec(f *testing.F) {
	f.Add(
		`<p>Hello <i>world</i>.</p><p class="scene-break">***</p><p><span data-entity="character:gavin">Gav</span> ran.</p>`,
	)
	f.Add(`Plain text *** second scene`)
	f.Fuzz(func(_ *testing.T, input string) {
		scenes, err := storage.ParseNEOHTML("ch-fuzz", 1, input)
		if err != nil {
			return
		}
		rendered := storage.RenderNEOHTML(scenes)
		_, _ = storage.ParseNEOHTML("ch-fuzz", 1, rendered)
	})
}

func FuzzFrontmatter(f *testing.F) {
	f.Add("---\nid: test\ntype: character\ntitle: Test\n---\n\nBody text.")
	f.Add("No frontmatter body")
	f.Fuzz(func(_ *testing.T, input string) {
		_, _ = storage.ParseNoteMarkdown("fuzz", []byte(input))
	})
}
