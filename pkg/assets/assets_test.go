package assets_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/darkliquid/novel-mcp/pkg/assets"
	"github.com/darkliquid/novel-mcp/pkg/bible"
	"github.com/darkliquid/novel-mcp/pkg/core"
	"github.com/darkliquid/novel-mcp/pkg/storage"
)

func TestAssetLinkAndReferencePromptAssembly(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "asset-test")
	proj, err := storage.InitProject(dir, "Asset Test", "Tester", core.ProseFormatNEOHTML)
	if err != nil {
		t.Fatal(err)
	}
	g, err := bible.LoadGraph(proj)
	if err != nil {
		t.Fatal(err)
	}
	gavin, err := bible.UpsertNote(proj, g, core.Note{
		ID:     "gavin",
		Type:   core.NoteTypeCharacter,
		Title:  "Gavin Mercer",
		Fields: map[string]string{"appearance": "Wiry 20yo, hunched shoulders, crooked nose"},
	})
	if err != nil {
		t.Fatal(err)
	}

	imgSrc := filepath.Join(t.TempDir(), "gavin.png")
	if err := os.WriteFile(imgSrc, []byte("fakepng"), 0o640); err != nil {
		t.Fatal(err)
	}
	meta, err := assets.LinkAsset(
		proj,
		imgSrc,
		gavin.ID,
		core.AssetSlotPortrait,
		"Wiry scavenger portrait",
		"",
		nil,
		true,
	)
	if err != nil {
		t.Fatal(err)
	}

	chID := proj.Manifest.ChapterOrder[0]
	if err := proj.SaveSceneSheets(chID, []core.SceneSheet{{
		ID:          chID + "#s1",
		ChapterID:   chID,
		SceneInChap: 1,
		Title:       "Kerbside",
		Synopsis:    "Gavin meets Terry by the wheelie bin.",
		CastIDs:     []string{gavin.ID},
	}}); err != nil {
		t.Fatal(err)
	}

	bundle, err := assets.AssemblePrompt(proj, "1", core.AssetSlotSceneIllustration, "rainy coastal street")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(bundle.Prompt, "Gavin Mercer") || len(bundle.ReferenceAssets) != 1 ||
		bundle.ReferenceAssets[0].ID != meta.ID {
		t.Fatalf("unexpected scene prompt bundle: %+v", bundle)
	}
}
