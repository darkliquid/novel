package assets_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/darkliquid/novel/pkg/assets"
	"github.com/darkliquid/novel/pkg/bible"
	"github.com/darkliquid/novel/pkg/core"
	"github.com/darkliquid/novel/pkg/series"
	"github.com/darkliquid/novel/pkg/storage"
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

func TestResolveAssetPathAcrossBookSeriesAndAbsolute(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	seriesDir := filepath.Join(root, "shared-series")
	sr, err := series.InitSeries(seriesDir, "Ash Chronicles", "Tester", "Shared world")
	if err != nil {
		t.Fatalf("InitSeries: %v", err)
	}
	bookDir := filepath.Join(seriesDir, "book-1")
	proj, err := sr.CreateBook(bookDir, "Book One", 1, core.ProseFormatNEOHTML)
	if err != nil {
		t.Fatalf("CreateBook: %v", err)
	}

	// 1. Copied scene illustration lives in <bookRoot>/assets/<fileName>.
	sceneSrc := filepath.Join(t.TempDir(), "scene.png")
	if err := os.WriteFile(sceneSrc, []byte("scenepng"), 0o640); err != nil {
		t.Fatal(err)
	}
	sceneMeta, err := assets.LinkAsset(
		proj, sceneSrc, "sc-1-1", core.AssetSlotSceneIllustration, "station scene", "", nil, true,
	)
	if err != nil {
		t.Fatalf("LinkAsset scene: %v", err)
	}
	gotScene, ok := assets.ResolveAssetPath(proj, sceneMeta)
	wantScene := filepath.Join(proj.Root, "assets", sceneMeta.FileName)
	if !ok || gotScene != wantScene {
		t.Fatalf("book asset resolve = (%q, %v), want (%q, true)", gotScene, ok, wantScene)
	}

	// 2. Copied portrait lives in <seriesRoot>/assets/<fileName>.
	portraitSrc := filepath.Join(t.TempDir(), "clara.png")
	if err := os.WriteFile(portraitSrc, []byte("clarapng"), 0o640); err != nil {
		t.Fatal(err)
	}
	portraitMeta, err := assets.LinkAsset(
		proj, portraitSrc, "char-clara", core.AssetSlotPortrait, "clara portrait", "", nil, true,
	)
	if err != nil {
		t.Fatalf("LinkAsset portrait: %v", err)
	}
	gotPortrait, ok := assets.ResolveAssetPath(proj, portraitMeta)
	wantPortrait := filepath.Join(seriesDir, "assets", portraitMeta.FileName)
	if !ok || gotPortrait != wantPortrait {
		t.Fatalf("series asset resolve = (%q, %v), want (%q, true)", gotPortrait, ok, wantPortrait)
	}

	// 3. Book-local overlay overrides a same-named file in the shared series root.
	overrideName := "shared-override.png"
	if err := os.WriteFile(filepath.Join(seriesDir, "assets", overrideName), []byte("series"), 0o640); err != nil {
		t.Fatal(err)
	}
	bookOverridePath := filepath.Join(proj.Root, "assets", overrideName)
	if err := os.WriteFile(bookOverridePath, []byte("book"), 0o640); err != nil {
		t.Fatal(err)
	}
	gotOverride, ok := assets.ResolveAssetPath(proj, core.AssetMeta{ID: "ast-ovr", FileName: overrideName})
	if !ok || gotOverride != bookOverridePath {
		t.Fatalf("overlay asset resolve = (%q, %v), want (%q, true)", gotOverride, ok, bookOverridePath)
	}

	// 4. Uncopied asset with existing absolute FileName resolves cleanly.
	absDir := filepath.Join(t.TempDir(), "external")
	if err := os.MkdirAll(absDir, 0o750); err != nil {
		t.Fatal(err)
	}
	absFile := filepath.Join(absDir, "ref.jpg")
	if err := os.WriteFile(absFile, []byte("fakejpg"), 0o640); err != nil {
		t.Fatal(err)
	}
	dirtyAbs := filepath.Join(absDir, "..", "external", "ref.jpg")
	gotAbs, ok := assets.ResolveAssetPath(proj, core.AssetMeta{ID: "ast-abs", FileName: dirtyAbs})
	if !ok || gotAbs != filepath.Clean(absFile) {
		t.Fatalf("absolute asset resolve = (%q, %v), want (%q, true)", gotAbs, ok, filepath.Clean(absFile))
	}

	// 5. Missing file, empty FileName, directory path, and relative traversal all return ("", false).
	missingAbs := filepath.Join(absDir, "missing.png")
	for _, tc := range []struct {
		name string
		meta core.AssetMeta
	}{
		{name: "empty", meta: core.AssetMeta{ID: "ast-empty", FileName: "   "}},
		{name: "missing relative", meta: core.AssetMeta{ID: "ast-miss", FileName: "nope.png"}},
		{name: "missing absolute", meta: core.AssetMeta{ID: "ast-miss-abs", FileName: missingAbs}},
		{name: "directory path", meta: core.AssetMeta{ID: "ast-dir", FileName: absDir}},
		{name: "relative traversal", meta: core.AssetMeta{ID: "ast-trav", FileName: "../book.json"}},
	} {
		if got, ok := assets.ResolveAssetPath(proj, tc.meta); ok || got != "" {
			t.Fatalf("%s: ResolveAssetPath = (%q, %v), want (\"\", false)", tc.name, got, ok)
		}
	}
}
