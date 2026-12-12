package studio

import (
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	lipgloss "charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/darkliquid/novel/pkg/assets"
	"github.com/darkliquid/novel/pkg/attribution"
	"github.com/darkliquid/novel/pkg/bible"
	"github.com/darkliquid/novel/pkg/comments"
	"github.com/darkliquid/novel/pkg/core"
	"github.com/darkliquid/novel/pkg/lock"
	"github.com/darkliquid/novel/pkg/snapshot"
	"github.com/darkliquid/novel/pkg/storage"
)

func TestParseAndCycleBaselineRef(t *testing.T) {
	t.Parallel()

	t.Run("parse and format baseline refs", func(t *testing.T) {
		t.Parallel()
		cases := []struct {
			raw      string
			wantMode BaselineMode
			wantName string
			wantFmt  string
		}{
			{"", BaselineAuto, "", "auto"},
			{"auto", BaselineAuto, "", "auto"},
			{"LATEST", BaselineAuto, "", "auto"},
			{"pre-edit", BaselinePreEdit, "", "pre-edit"},
			{"preedit", BaselinePreEdit, "", "pre-edit"},
			{"PRE", BaselinePreEdit, "", "pre-edit"},
			{"  draft1  ", BaselineSnapshot, "draft1", "draft1"},
			{
				"20261201T100000Z-m-1-50-abcd",
				BaselineSnapshot,
				"20261201T100000Z-m-1-50-abcd",
				"20261201T100000Z-m-1-50-abcd",
			},
		}
		for _, tc := range cases {
			got := ParseBaselineRef(tc.raw)
			if got.Mode != tc.wantMode || got.SnapshotName != tc.wantName {
				t.Fatalf("ParseBaselineRef(%q) = %+v, want mode=%v name=%q",
					tc.raw, got, tc.wantMode, tc.wantName)
			}
			if formatted := FormatBaselineRef(got); formatted != tc.wantFmt {
				t.Fatalf("FormatBaselineRef(%+v) = %q, want %q", got, formatted, tc.wantFmt)
			}
		}
		if got := FormatBaselineRef(BaselineRef{Mode: BaselineSnapshot}); got != "auto" {
			t.Fatalf("FormatBaselineRef(empty snapshot) = %q, want auto", got)
		}
	})

	t.Run("cycle stays pre-edit when no snapshots exist", func(t *testing.T) {
		t.Parallel()
		proj := initRewriteTestProject(t)
		for _, dir := range []int{1, -1} {
			got := CycleBaselineRef(proj, BaselineRef{Mode: BaselineAuto}, dir)
			if got.Mode != BaselinePreEdit {
				t.Fatalf("CycleBaselineRef(no snaps, dir=%d) = %+v, want BaselinePreEdit", dir, got)
			}
		}
	})

	t.Run("cycle forward and backward across snapshots and pre-edit", func(t *testing.T) {
		t.Parallel()
		proj := initRewriteTestProject(t)

		// Create two snapshots with guaranteed distinct sorted directory names.
		snap1, err := snapshot.CreateSnapshot(proj, "draft1")
		if err != nil {
			t.Fatal(err)
		}
		olderName := "20250101T000000Z-draft1-1-10-aaaa"
		if err := os.Rename(snap1.Path, filepath.Join(proj.Root, "snapshots", olderName)); err != nil {
			t.Fatal(err)
		}
		snap1.Name = olderName
		snap2, err := snapshot.CreateSnapshot(proj, "draft2")
		if err != nil {
			t.Fatal(err)
		}

		// Ring is [snap2 (newest), snap1 (older), pre-edit].
		step1 := CycleBaselineRef(proj, BaselineRef{Mode: BaselineAuto}, 1)
		if step1.Mode != BaselineSnapshot || step1.SnapshotName != snap1.Name {
			t.Fatalf("auto +1 = %+v, want %q", step1, snap1.Name)
		}
		step2 := CycleBaselineRef(proj, step1, 1)
		if step2.Mode != BaselinePreEdit {
			t.Fatalf("snap1 +1 = %+v, want BaselinePreEdit", step2)
		}
		step3 := CycleBaselineRef(proj, step2, 1)
		if step3.Mode != BaselineSnapshot || step3.SnapshotName != snap2.Name {
			t.Fatalf("pre-edit +1 = %+v, want %q", step3, snap2.Name)
		}

		back1 := CycleBaselineRef(proj, BaselineRef{Mode: BaselineAuto}, -1)
		if back1.Mode != BaselinePreEdit {
			t.Fatalf("auto -1 = %+v, want BaselinePreEdit", back1)
		}
		back2 := CycleBaselineRef(proj, back1, -1)
		if back2.Mode != BaselineSnapshot || back2.SnapshotName != snap1.Name {
			t.Fatalf("pre-edit -1 = %+v, want %q", back2, snap1.Name)
		}
		back3 := CycleBaselineRef(proj, back2, -1)
		if back3.Mode != BaselineSnapshot || back3.SnapshotName != snap2.Name {
			t.Fatalf("snap1 -1 = %+v, want %q", back3, snap2.Name)
		}
	})

	t.Run("split width helper respects minimum threshold", func(t *testing.T) {
		t.Parallel()
		if _, _, ok := SplitRewriteWidths(minSplitWidth - 1); ok {
			t.Fatalf("expected SplitRewriteWidths(%d) to be false", minSplitWidth-1)
		}
		l, r, ok := SplitRewriteWidths(120)
		if !ok || l+r+splitGutterWidth != 120 {
			t.Fatalf("SplitRewriteWidths(120) = (%d, %d, %v), want sum+%d=120", l, r, ok, splitGutterWidth)
		}
	})
}

func TestResolveBaselineAutoPreEditSnapshotAndBridgeContext(t *testing.T) {
	t.Parallel()

	proj := initRewriteTestProject(t)
	ch1 := proj.Manifest.ChapterOrder[0]

	// Save initial Draft 1 with 2 scenes (scene 2 has 4 paragraphs to test tail cap of 3).
	draft1Scenes := []core.Scene{
		makeTestScene(ch1, 1, 1, "Arrival", []string{
			"Clara stepped onto the frosted platform.",
			"The brass lantern flickered twice.",
		}),
		makeTestScene(ch1, 1, 2, "Ledger", []string{
			"Prev para one.",
			"Prev para two.",
			"Prev para three.",
			"Prev para four.",
		}),
	}
	if _, err := proj.SaveChapter(ch1, draft1Scenes); err != nil {
		t.Fatal(err)
	}

	// Verify auto without snapshots falls back to unchanged pre-edit.
	snapBefore, err := BuildDataSnapshot(proj, false)
	if err != nil {
		t.Fatal(err)
	}
	noSnapRes := ResolveBaselineScene(proj, snapBefore, BaselineRef{Mode: BaselineAuto}, 0, nil, nil)
	if noSnapRes.Mode != BaselinePreEdit || !noSnapRes.Unchanged || noSnapRes.Label != "pre-edit (unchanged)" {
		t.Fatalf("no-snapshot auto = %+v, want unchanged pre-edit", noSnapRes)
	}

	// Create Draft 1 snapshot.
	draft1Info, err := snapshot.CreateSnapshot(proj, "draft1")
	if err != nil {
		t.Fatal(err)
	}

	// Save a pre-edit version to .novel/versions/<ch1>/ before editing live prose.
	if _, err := snapshot.SaveChapterVersion(proj, ch1, "before-rewrite"); err != nil {
		t.Fatal(err)
	}

	// Edit Ch 1 scene 1, append a brand new Scene 1.3, and create Chapter 2 with 4 paragraphs.
	liveCh1 := []core.Scene{
		makeTestScene(ch1, 1, 1, "Arrival", []string{
			"Clara strode across the frost-rimmed platform.",
			"The brass lantern burned steady.",
		}),
		draft1Scenes[1],
		makeTestScene(ch1, 1, 3, "Interlude", []string{
			"A brand new bridge scene inserted between chapters.",
		}),
	}
	if _, err := proj.SaveChapter(ch1, liveCh1); err != nil {
		t.Fatal(err)
	}

	ch2, err := proj.CreateChapter("Glass Harbor", "")
	if err != nil {
		t.Fatal(err)
	}
	liveCh2 := []core.Scene{
		makeTestScene(ch2, 2, 1, "Harbor", []string{
			"Next para one.",
			"Next para two.",
			"Next para three.",
			"Next para four.",
		}),
	}
	if _, err := proj.SaveChapter(ch2, liveCh2); err != nil {
		t.Fatal(err)
	}

	dataSnap, err := BuildDataSnapshot(proj, false)
	if err != nil {
		t.Fatal(err)
	}

	snapCache := make(map[string][]core.Scene)
	preEditCache := make(map[string][]core.Scene)

	// 1. BaselineAuto resolves newest snapshot (draft1) and populates snapCache.
	autoRes := ResolveBaselineScene(proj, dataSnap, BaselineRef{Mode: BaselineAuto}, 0, preEditCache, snapCache)
	if autoRes.Mode != BaselineSnapshot || !autoRes.HasScene || autoRes.IsBridge {
		t.Fatalf("BaselineAuto = %+v, want resolved snapshot scene", autoRes)
	}
	if autoRes.SnapshotName != draft1Info.Name {
		t.Fatalf("SnapshotName = %q, want %q", autoRes.SnapshotName, draft1Info.Name)
	}
	if !strings.Contains(autoRes.Label, "(draft1)") {
		t.Fatalf("Label = %q, want (draft1)", autoRes.Label)
	}
	if !strings.Contains(autoRes.Scene.PlainText, "frosted platform") {
		t.Fatalf("expected Draft 1 prose, got %q", autoRes.Scene.PlainText)
	}
	cacheKey := draft1Info.Name + ":" + ch1
	if len(snapCache[cacheKey]) != 2 {
		t.Fatalf("expected lazy snapCache[%q] to hold 2 scenes, got %d", cacheKey, len(snapCache[cacheKey]))
	}

	// 2. Match by Kind ("draft1") and verify cache hit without re-reading disk.
	snapCache[cacheKey] = []core.Scene{
		makeTestScene(ch1, 1, 1, "Cached", []string{"Served straight from lazy cache."}),
	}
	cachedRes := ResolveBaselineScene(
		proj, dataSnap, BaselineRef{Mode: BaselineSnapshot, SnapshotName: "draft1"}, 0, preEditCache, snapCache,
	)
	if !cachedRes.HasScene || cachedRes.Scene.PlainText != "Served straight from lazy cache." {
		t.Fatalf("expected lazy cache hit, got %+v", cachedRes)
	}
	// Restore clean cache for remaining assertions.
	delete(snapCache, cacheKey)

	// 3. BaselinePreEdit: .novel/versions/<ch1>/ fallback when preEditCache is empty.
	verRes := ResolveBaselineScene(proj, dataSnap, BaselineRef{Mode: BaselinePreEdit}, 0, preEditCache, snapCache)
	if verRes.Mode != BaselinePreEdit || !verRes.HasScene || verRes.Unchanged || verRes.Label != "pre-edit" {
		t.Fatalf("BaselinePreEdit from .novel/versions/ = %+v", verRes)
	}
	if !strings.Contains(verRes.Scene.PlainText, "frosted platform") {
		t.Fatalf("expected .novel/versions/ prose, got %q", verRes.Scene.PlainText)
	}

	// 4. BaselinePreEdit: in-session preEditCache takes precedence over .novel/versions/.
	preEditCache[ch1] = []core.Scene{
		makeTestScene(ch1, 1, 1, "InSession", []string{"Captured in session before edit."}),
	}
	inSessRes := ResolveBaselineScene(proj, dataSnap, BaselineRef{Mode: BaselinePreEdit}, 0, preEditCache, snapCache)
	if !inSessRes.HasScene || inSessRes.Scene.PlainText != "Captured in session before edit." {
		t.Fatalf("expected in-session preEditCache to win, got %+v", inSessRes)
	}

	// 5. BaselinePreEdit on Chapter 2 (no preEditCache, no .novel/versions/) -> unchanged live fallback.
	ch2PreRes := ResolveBaselineScene(proj, dataSnap, BaselineRef{Mode: BaselinePreEdit}, 3, preEditCache, snapCache)
	if !ch2PreRes.HasScene || !ch2PreRes.Unchanged || ch2PreRes.Label != "pre-edit (unchanged)" {
		t.Fatalf("expected pre-edit (unchanged) for unversioned ch2, got %+v", ch2PreRes)
	}

	// 6. Deleted/missing pinned snapshot falls back to BaselineAuto with Warning.
	missRes := ResolveBaselineScene(
		proj, dataSnap, BaselineRef{Mode: BaselineSnapshot, SnapshotName: "deleted-snap"}, 0, preEditCache, snapCache,
	)
	if !missRes.HasScene || missRes.SnapshotName != draft1Info.Name {
		t.Fatalf("missing snapshot fallback = %+v, want fallback to %q", missRes, draft1Info.Name)
	}
	if !strings.Contains(missRes.Warning, "deleted-snap") || !strings.Contains(missRes.Warning, "fell back") {
		t.Fatalf("expected missing snapshot warning, got %q", missRes.Warning)
	}

	// 7. New-Scene Bridge Context across chapter boundary (Scene 1.3 at index 2 between Ch 1.2 and Ch 2.1).
	bridgeRes := ResolveBaselineScene(proj, dataSnap, BaselineRef{Mode: BaselineAuto}, 2, preEditCache, snapCache)
	if !bridgeRes.IsBridge || bridgeRes.HasScene {
		t.Fatalf("expected bridge context for new scene 1.3, got %+v", bridgeRes)
	}
	if bridgeRes.Bridge.PrevLabel != "Ch 1.2" ||
		bridgeRes.Bridge.CurrentLabel != "Ch 1.3" ||
		bridgeRes.Bridge.NextLabel != "Ch 2.1" {
		t.Fatalf("unexpected bridge labels: %+v", bridgeRes.Bridge)
	}
	wantPrev := []string{"Prev para two.", "Prev para three.", "Prev para four."}
	wantNext := []string{"Next para one.", "Next para two.", "Next para three."}
	if strings.Join(bridgeRes.Bridge.PrevParas, "|") != strings.Join(wantPrev, "|") {
		t.Fatalf("PrevParas = %v, want %v", bridgeRes.Bridge.PrevParas, wantPrev)
	}
	if strings.Join(bridgeRes.Bridge.NextParas, "|") != strings.Join(wantNext, "|") {
		t.Fatalf("NextParas = %v, want %v", bridgeRes.Bridge.NextParas, wantNext)
	}

	// 8. New chapter (Ch 2.1 at index 3, absent from Draft 1) also yields bridge context with no NextLabel.
	ch2Bridge := ResolveBaselineScene(proj, dataSnap, BaselineRef{Mode: BaselineAuto}, 3, preEditCache, snapCache)
	if !ch2Bridge.IsBridge || ch2Bridge.Bridge.PrevLabel != "Ch 1.3" || ch2Bridge.Bridge.NextLabel != "" {
		t.Fatalf("unexpected ch2 bridge context: %+v", ch2Bridge)
	}

	// 9. Exact, unambiguous prefix, unambiguous substring, and ambiguous pinned-snapshot matching.
	snap1Name := "20251201T100000Z-draft1-1-10-aaaa"
	if err := os.Rename(draft1Info.Path, filepath.Join(proj.Root, "snapshots", snap1Name)); err != nil {
		t.Fatal(err)
	}
	draft2Raw, err := snapshot.CreateSnapshot(proj, "draft2")
	if err != nil {
		t.Fatal(err)
	}
	snap2Name := "20251201T110000Z-draft2-2-20-bbbb"
	if err := os.Rename(draft2Raw.Path, filepath.Join(proj.Root, "snapshots", snap2Name)); err != nil {
		t.Fatal(err)
	}
	freshCache := make(map[string][]core.Scene)

	exactRes := ResolveBaselineScene(
		proj, dataSnap, BaselineRef{Mode: BaselineSnapshot, SnapshotName: snap1Name}, 0, preEditCache, freshCache,
	)
	if !exactRes.HasScene || exactRes.SnapshotName != snap1Name || exactRes.Warning != "" {
		t.Fatalf("exact snapshot match = %+v, want %q with no warning", exactRes, snap1Name)
	}

	prefixRes := ResolveBaselineScene(
		proj, dataSnap, BaselineRef{Mode: BaselineSnapshot, SnapshotName: "20251201t10"}, 0, preEditCache, freshCache,
	)
	if !prefixRes.HasScene || prefixRes.SnapshotName != snap1Name || prefixRes.Warning != "" {
		t.Fatalf("prefix snapshot match = %+v, want %q with no warning", prefixRes, snap1Name)
	}

	substrRes := ResolveBaselineScene(
		proj, dataSnap, BaselineRef{Mode: BaselineSnapshot, SnapshotName: "AAAA"}, 0, preEditCache, freshCache,
	)
	if !substrRes.HasScene || substrRes.SnapshotName != snap1Name || substrRes.Warning != "" {
		t.Fatalf("substring snapshot match = %+v, want %q with no warning", substrRes, snap1Name)
	}

	ambigRes := ResolveBaselineScene(
		proj, dataSnap, BaselineRef{Mode: BaselineSnapshot, SnapshotName: "20251201"}, 0, preEditCache, freshCache,
	)
	if !ambigRes.HasScene || ambigRes.SnapshotName != snap2Name {
		t.Fatalf("ambiguous snapshot match = %+v, want fallback to newest %q", ambigRes, snap2Name)
	}
	if !strings.Contains(ambigRes.Warning, "20251201") || !strings.Contains(ambigRes.Warning, "fell back") {
		t.Fatalf("expected ambiguous snapshot fallback warning, got %q", ambigRes.Warning)
	}
}

func TestLoadChapterDarlings(t *testing.T) {
	t.Parallel()

	proj := initRewriteTestProject(t)
	ch1 := proj.Manifest.ChapterOrder[0]
	ch2, err := proj.CreateChapter("Second", "")
	if err != nil {
		t.Fatal(err)
	}

	// Missing darlings.json returns nil, nil cleanly.
	active, others := LoadChapterDarlings(proj, ch1)
	if active != nil || others != nil {
		t.Fatalf("missing darlings.json = (%v, %v), want (nil, nil)", active, others)
	}

	// Record darlings in chronological order.
	if err := snapshot.RecordDarling(proj, ch1, "Ch 1", "<p>Oldest ch1</p>", "Oldest ch1"); err != nil {
		t.Fatal(err)
	}
	if err := snapshot.RecordDarling(proj, ch2, "Ch 2", "<p>Older ch2</p>", "Older ch2"); err != nil {
		t.Fatal(err)
	}
	if err := snapshot.RecordDarling(proj, ch1, "Ch 1", "<p>Newest ch1</p>", "Newest ch1"); err != nil {
		t.Fatal(err)
	}
	if err := snapshot.RecordDarling(proj, ch2, "Ch 2", "<p>Newest ch2</p>", "Newest ch2"); err != nil {
		t.Fatal(err)
	}

	active, others = LoadChapterDarlings(proj, ch1)
	if len(active) != 2 || active[0].Text != "Newest ch1" || active[1].Text != "Oldest ch1" {
		t.Fatalf("active darlings = %+v, want newest-first [Newest ch1, Oldest ch1]", active)
	}
	if len(others) != 2 || others[0].Text != "Newest ch2" || others[1].Text != "Older ch2" {
		t.Fatalf("other darlings = %+v, want newest-first [Newest ch2, Older ch2]", others)
	}

	// Corrupted darlings.json returns nil, nil cleanly.
	if err := os.WriteFile(filepath.Join(proj.Root, "darlings.json"), []byte("{bad json"), 0o600); err != nil {
		t.Fatal(err)
	}
	active, others = LoadChapterDarlings(proj, ch1)
	if active != nil || others != nil {
		t.Fatalf("malformed darlings.json = (%v, %v), want (nil, nil)", active, others)
	}
}

func TestRenderReferencePaneAllTabsAndBridge(t *testing.T) {
	t.Parallel()

	pal := newPalette(100, core.StudioThemeConfig{})
	baseScene := makeTestScene("ch-1", 1, 1, "Arrival", []string{
		"The old brass lantern trembled in the sudden northern gale outside Blackwood Station.",
		"Julian stood quietly beside the iron gate with his ledger tucked beneath his arm.",
		"A distant train whistle echoed across the darkened valley.",
	})
	livePlain := "The lantern trembled in the gale outside Blackwood Station.\n\n" +
		"Julian waited beside the iron gate with his ledger.\n\n" +
		"A train whistle echoed across the valley."

	sv := SceneViewData{
		ChapterID:  "ch-1",
		ChapterNum: 1,
		Scene:      baseScene,
		Sheet: core.SceneSheet{
			POV:      "Clara",
			Polarity: core.PolarityNegative,
			Goal:     "Intercept the courier",
			Conflict: "Station locked down by curfew",
			Turn:     "Julian reveals the forged pass",
			Change:   "Clara loses her anonymity",
			Synopsis: "Clara reaches Blackwood Station only to discover the curfew trap.",
		},
		Comments: []core.Comment{
			{
				ID:           "c-p2",
				Scope:        core.ScopeParagraph,
				ParagraphIdx: 2,
				Kind:         "line_edit",
				Author:       "ai",
				Body:         "Tighten the echo metaphor.",
				Status:       core.CommentOpen,
			},
			{
				ID:               "c-p0",
				Scope:            core.ScopeParagraph,
				ParagraphIdx:     0,
				Kind:             core.KindReviewTag,
				Tag:              core.ReviewTagSlow,
				Author:           "Clara",
				Quote:            "sudden northern gale",
				Body:             "Pacing drags at the opening.",
				SuggestedReplace: "Cut directly to the lantern flare.",
				Status:           core.CommentOpen,
			},
			{
				ID:     "c-chap",
				Scope:  core.ScopeChapter,
				Kind:   kindSyncConflict,
				Author: "Editor",
				Body:   "Chapter opening conflicts with remote edit.",
				Status: core.CommentOpen,
			},
			{
				ID:           "c-resolved",
				Scope:        core.ScopeParagraph,
				ParagraphIdx: 1,
				Kind:         "comment",
				Author:       "Clara",
				Body:         "Already fixed.",
				Status:       core.CommentResolved,
			},
		},
	}
	snap := &DataSnapshot{Scenes: []SceneViewData{sv}}
	resolved := ResolvedBaseline{
		Mode:         BaselineSnapshot,
		Label:        "snap: 20261201 (draft1)",
		SnapshotName: "20261201T100000Z-draft1-1-30-abcd",
		Scene:        baseScene,
		HasScene:     true,
	}

	const (
		paneW = 58
		paneH = 22
	)

	t.Run("prose tab normal and diff mode with height width and paraLineSpans", func(t *testing.T) {
		t.Parallel()
		opts := RefPaneRenderOpts{
			Tab:         RefTabProse,
			Resolved:    resolved,
			LivePlain:   livePlain,
			DiffEnabled: false,
			AutoSync:    true,
			Focused:     true,
			SceneIdx:    0,
		}
		out, totalLines, availLines, spans := renderReferencePane(pal, snap, opts, paneW, paneH)
		assertPaneGeometry(t, out, paneW, paneH, availLines)
		if totalLines < len(baseScene.Paragraphs) {
			t.Fatalf("totalLines = %d, expected at least %d", totalLines, len(baseScene.Paragraphs))
		}
		if len(spans) != len(baseScene.Paragraphs) {
			t.Fatalf("len(spans) = %d, want %d", len(spans), len(baseScene.Paragraphs))
		}
		for i, sp := range spans {
			if sp.ParaIdx != i || sp.EndLine <= sp.StartLine {
				t.Fatalf("invalid span[%d]: %+v", i, sp)
			}
			if i > 0 && sp.StartLine <= spans[i-1].EndLine {
				t.Fatalf("spans not strictly separated: %+v", spans)
			}
		}

		plain := ansi.Strip(out)
		for _, want := range []string{
			"◉ REF", "1·Prose", "2·Feedback", "3·Context", "snap: 20261201 (draft1)", "[SYNC]",
			"▌ The old brass lantern", "Julian stood", "A distant train whistle",
		} {
			if !strings.Contains(plain, want) {
				t.Fatalf("prose tab missing %q in:\n%s", want, plain)
			}
		}
		if strings.Contains(plain, "¶1 ") || strings.Contains(plain, "¶2 ") || strings.Contains(plain, "¶3 ") {
			t.Fatalf("prose tab must not render legacy inline ¶N prefixes:\n%s", plain)
		}

		// Diff mode adds [DIFF] badge and strikethrough ANSI SGR on removed tokens,
		// and fits cleanly at narrower widths and shorter heights too.
		opts.DiffEnabled = true
		diffOut, _, diffAvail, diffSpans := renderReferencePane(pal, snap, opts, 44, 18)
		assertPaneGeometry(t, diffOut, 44, 18, diffAvail)
		if len(diffSpans) != len(baseScene.Paragraphs) {
			t.Fatalf("diff len(spans) = %d, want %d", len(diffSpans), len(baseScene.Paragraphs))
		}
		if !strings.Contains(ansi.Strip(diffOut), "[DIFF]") {
			t.Fatalf("expected [DIFF] badge in diff mode")
		}
		hasStrike := strings.Contains(diffOut, ";9m") ||
			strings.Contains(diffOut, "\x1b[9;") ||
			strings.Contains(diffOut, ";9;")
		if !hasStrike {
			t.Fatalf("expected ANSI strikethrough SGR for DiffRemoved tokens in diff output")
		}
		diffPlain := ansi.Strip(diffOut)
		for _, word := range []string{"▌ ", "old", "brass", "northern", "quietly", "darkened"} {
			if !strings.Contains(diffPlain, word) {
				t.Fatalf("diff output lost baseline token %q:\n%s", word, diffPlain)
			}
		}
	})

	t.Run("prose tab bridge context and empty bridge", func(t *testing.T) {
		t.Parallel()
		bridgeResolved := ResolvedBaseline{
			Mode:     BaselineSnapshot,
			Label:    "snap: 20261201 (draft1)",
			IsBridge: true,
			Bridge: BridgeContext{
				PrevLabel:    "Ch 1.2",
				PrevParas:    []string{"Ending line of previous scene."},
				CurrentLabel: "Ch 1.3",
				NextLabel:    "Ch 2.1",
				NextParas:    []string{"Opening line of next chapter."},
			},
		}
		opts := RefPaneRenderOpts{
			Tab:      RefTabProse,
			Resolved: bridgeResolved,
			Focused:  false,
		}
		out, _, avail, spans := renderReferencePane(pal, snap, opts, paneW, paneH)
		assertPaneGeometry(t, out, paneW, paneH, avail)
		if spans != nil {
			t.Fatalf("expected nil paraLineSpans in bridge mode, got %v", spans)
		}
		plain := ansi.Strip(out)
		for _, want := range []string{
			"○ REF",
			"← End of Ch 1.2",
			"Ending line of previous scene.",
			"NEW SCENE HERE · Ch 1.3",
			"→ Start of Ch 2.1",
			"Opening line of next chapter.",
		} {
			if !strings.Contains(plain, want) {
				t.Fatalf("bridge view missing %q in:\n%s", want, plain)
			}
		}

		emptyBridge := bridgeResolved
		emptyBridge.Bridge = BridgeContext{CurrentLabel: "Ch 1.1"}
		opts.Resolved = emptyBridge
		emptyOut, _, _, _ := renderReferencePane(pal, snap, opts, paneW, paneH)
		if !strings.Contains(ansi.Strip(emptyOut), "New scene (no surrounding scenes yet)") {
			t.Fatalf("expected empty bridge message, got:\n%s", ansi.Strip(emptyOut))
		}
	})

	t.Run("feedback tab ordering badges and selection", func(t *testing.T) {
		t.Parallel()
		open := OpenSceneFeedback(sv)
		if len(open) != 3 {
			t.Fatalf("OpenSceneFeedback len = %d, want 3", len(open))
		}
		if open[0].ID != "c-chap" || open[1].ID != "c-p0" || open[2].ID != "c-p2" {
			t.Fatalf("OpenSceneFeedback order = [%s, %s, %s], want [c-chap, c-p0, c-p2]",
				open[0].ID, open[1].ID, open[2].ID)
		}

		opts := RefPaneRenderOpts{
			Tab:         RefTabFeedback,
			Resolved:    resolved,
			LivePlain:   livePlain,
			FeedbackIdx: 1,
			Focused:     true,
			SceneIdx:    0,
		}
		out, _, avail, _ := renderReferencePane(pal, snap, opts, paneW, paneH)
		assertPaneGeometry(t, out, paneW, paneH, avail)
		plain := ansi.Strip(out)
		for _, want := range []string{
			"[CONFLICT]",
			"[human]",
			"[SLOW]",
			"[ai]",
			"▶",
			"sudden northern gale",
			"Pacing drags at the opening.",
			"→ Cut directly to the lantern flare.",
		} {
			if !strings.Contains(plain, want) {
				t.Fatalf("feedback tab missing %q in:\n%s", want, plain)
			}
		}
		if strings.Contains(plain, "Already fixed.") {
			t.Fatalf("resolved comment should not appear in feedback tab")
		}
	})

	t.Run("context tab dramaturgy sheet and darlings", func(t *testing.T) {
		t.Parallel()
		opts := RefPaneRenderOpts{
			Tab:       RefTabContext,
			Resolved:  resolved,
			LivePlain: livePlain,
			Focused:   true,
			SceneIdx:  0,
			ActiveDarlings: []core.Darling{
				{
					ID:           "d1",
					ChapterID:    "ch-1",
					ChapterLabel: "Ch 1",
					Text:         "Frost curled along the brass dial.",
					Date:         "2026-12-01T14:35:22.123456Z",
				},
			},
			OtherDarlings: []core.Darling{
				{
					ID:           "d2",
					ChapterID:    "ch-2",
					ChapterLabel: "Ch 2",
					Text:         "The harbor bells tolled at noon.",
					Date:         "2026-11-30",
				},
			},
		}
		out, _, avail, _ := renderReferencePane(pal, snap, opts, paneW, paneH)
		assertPaneGeometry(t, out, paneW, paneH, avail)
		plain := ansi.Strip(out)
		for _, want := range []string{
			"POV:", "Clara",
			"Polarity:", "-",
			"Goal:", "Intercept the courier",
			"Conflict:", "Station locked down",
			"Turn:", "Julian reveals",
			"Change:", "Clara loses",
			"Summary:", "curfew trap",
			"DARLINGS · THIS CHAPTER (1)",
			"[Ch 1] 2026-12-01 14:35",
			"Frost curled along the brass dial.",
			"DARLINGS · OTHER CHAPTERS (1)",
			"[Ch 2] 2026-11-30",
			"The harbor bells tolled at noon.",
		} {
			if !strings.Contains(plain, want) {
				t.Fatalf("context tab missing %q in:\n%s", want, plain)
			}
		}
	})

	t.Run("tab hit spans align exactly with rendered header row", func(t *testing.T) {
		t.Parallel()
		for _, focused := range []bool{true, false} {
			spans := refTabHitSpans(pal, focused, RefTabFeedback)
			if len(spans) != 3 {
				t.Fatalf("len(spans) = %d, want 3", len(spans))
			}
			opts := RefPaneRenderOpts{
				Tab:      RefTabFeedback,
				Resolved: resolved,
				Focused:  focused,
			}
			out, _, _, _ := renderReferencePane(pal, snap, opts, paneW, paneH)
			headerPlain := ansi.Strip(strings.SplitN(out, "\n", 2)[0])
			labels := []string{"1·Prose", "2·Feedback", "3·Context"}
			for i, lbl := range labels {
				if spans[i].end <= spans[i].start {
					t.Fatalf("invalid span %d: %+v", i, spans[i])
				}
				if i > 0 && spans[i].start < spans[i-1].end {
					t.Fatalf("overlapping spans %d and %d: %+v", i-1, i, spans)
				}
				idx := strings.Index(headerPlain, lbl)
				if idx < 0 {
					t.Fatalf("header missing %q: %q", lbl, headerPlain)
				}
				// Visual byte offset in ASCII+middot string: compute visual column of label start.
				col := lipgloss.Width(headerPlain[:idx])
				if !spans[i].contains(col) {
					t.Fatalf("span[%d]=%+v does not contain label %q at col %d (header=%q)",
						i, spans[i], lbl, col, headerPlain)
				}
			}
		}
	})
}

func TestRenderSplitNarrowStandardUltrawideAndStandalone(t *testing.T) {
	t.Parallel()

	proj := initRewriteTestProject(t)
	ch1 := proj.Manifest.ChapterOrder[0]

	baseScene := makeTestScene(ch1, 1, 1, "Arrival", []string{
		"The old brass lantern trembled in the sudden northern gale outside Blackwood Station.",
		"Julian stood quietly beside the iron gate with his ledger tucked beneath his arm.",
		"A distant train whistle echoed across the darkened valley.",
	})
	if _, err := proj.SaveChapter(ch1, []core.Scene{baseScene}); err != nil {
		t.Fatal(err)
	}
	if _, err := snapshot.CreateSnapshot(proj, "draft1"); err != nil {
		t.Fatal(err)
	}

	liveScene := makeTestScene(ch1, 1, 1, "Arrival", []string{
		"The lantern flared in the bitter wind outside Blackwood Station.",
		"Julian waited beside the iron gate with his leather ledger.",
		"A train whistle echoed across the valley.",
	})
	if _, err := proj.SaveChapter(ch1, []core.Scene{liveScene}); err != nil {
		t.Fatal(err)
	}

	if _, err := comments.AddComment(proj, core.Comment{
		TargetID:     liveScene.ID,
		Scope:        core.ScopeParagraph,
		SceneNum:     1,
		ParagraphIdx: 0,
		Kind:         core.KindReviewTag,
		Tag:          core.ReviewTagSlow,
		Author:       "Clara",
		Body:         "Opening drags slightly.",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := comments.AddComment(proj, core.Comment{
		TargetID:     liveScene.ID,
		Scope:        core.ScopeParagraph,
		SceneNum:     1,
		ParagraphIdx: 0,
		Kind:         "comment",
		Author:       "Editor",
		Body:         "Sharpen lantern image.",
	}); err != nil {
		t.Fatal(err)
	}

	snap, err := BuildDataSnapshot(proj, false)
	if err != nil {
		t.Fatal(err)
	}

	t.Run("narrow 80x28 falls back to single pane with split paused pill", func(t *testing.T) {
		t.Parallel()
		frame := RenderFrame(snap, ViewState{
			View:        ViewManuscript,
			SplitOpen:   true,
			Layers:      DefaultLayers(),
			ColumnWidth: ColWidth80,
			Width:       80,
			Height:      28,
		})
		assertFrameBounds(t, frame, 80, 28)
		plain := ansi.Strip(frame)
		if !strings.Contains(plain, "split paused: <100c") {
			t.Fatalf("expected narrow fallback pill 'split paused: <100c' in:\n%s", plain)
		}
		if strings.Contains(plain, "1·Prose") || strings.Contains(plain, "◉ REF") || strings.Contains(plain, "○ REF") {
			t.Fatalf("expected single pane (no reference pane chrome) at 80 cols:\n%s", plain)
		}
		if !strings.Contains(plain, "The lantern flared") {
			t.Fatalf("expected live manuscript prose in narrow fallback:\n%s", plain)
		}
	})

	t.Run("standard 130x36 renders 50/50 split suppresses spine and shows modified/zen", func(t *testing.T) {
		t.Parallel()
		frame := RenderFrame(snap, ViewState{
			View:        ViewManuscript,
			SplitOpen:   true,
			SpineOpen:   true,
			RefDiff:     true,
			RefAutoSync: true,
			DraftPaused: true,
			EditorDirty: true,
			Layers:      DefaultLayers(),
			ColumnWidth: ColWidth80,
			Width:       130,
			Height:      36,
		})
		assertFrameBounds(t, frame, 130, 36)
		plain := ansi.Strip(frame)
		for _, want := range []string{
			"[split]",
			"1·Prose",
			"2·Feedback",
			"3·Context",
			"REF",
			"◉ LIVE",
			"[MODIFIED]",
			"[DIFF]",
			"[SYNC]",
			"old brass lantern",
			"The lantern flared",
		} {
			if !strings.Contains(plain, want) {
				t.Fatalf("standard split missing %q in:\n%s", want, plain)
			}
		}
		if strings.Contains(plain, "SPINE") {
			t.Fatalf("expected Spine rail to be auto-suppressed when Split is open:\n%s", plain)
		}

		// Live editor inside Split mode renders in right pane while left pane diffs against EditorLivePlain.
		editFrame := RenderFrame(snap, ViewState{
			View:            ViewManuscript,
			SplitOpen:       true,
			RefDiff:         true,
			EditMode:        EditParagraph,
			EditorTitle:     "Paragraph 1",
			EditorView:      "Editing live draft text",
			EditorDirty:     true,
			EditorLivePlain: "Completely fresh opening sentence.",
			Layers:          DefaultLayers(),
			ColumnWidth:     ColWidth80,
			Width:           130,
			Height:          36,
		})
		assertFrameBounds(t, editFrame, 130, 36)
		editPlain := ansi.Strip(editFrame)
		for _, want := range []string{"1·Prose", "Editing live draft text", "[MODIFIED]", "[DIFF]"} {
			if !strings.Contains(editPlain, want) {
				t.Fatalf("split live-editor missing %q in:\n%s", want, editPlain)
			}
		}

		// Zen mode preserves Split while stripping top/bottom chrome, scene card, drawers, and scrollbars.
		zenFrame := RenderFrame(snap, ViewState{
			View:        ViewManuscript,
			SplitOpen:   true,
			ZenMode:     true,
			Layers:      DefaultLayers(),
			ColumnWidth: ColWidth80,
			Width:       130,
			Height:      36,
		})
		zenPlain := ansi.Strip(zenFrame)
		for _, want := range []string{"1·Prose", "◉ LIVE"} {
			if !strings.Contains(zenPlain, want) {
				t.Fatalf("expected Zen mode to preserve Split (%q missing):\n%s", want, zenPlain)
			}
		}
		for _, forbid := range []string{"✦ STUDIO", "Layers:", "POV:", "┃"} {
			if strings.Contains(zenPlain, forbid) {
				t.Fatalf("expected Zen mode in Split to strip %q:\n%s", forbid, zenPlain)
			}
		}
	})

	t.Run("ultrawide 200x40 renders right-pane outer margin alongside paragraphs", func(t *testing.T) {
		t.Parallel()
		frame := RenderFrame(snap, ViewState{
			View:        ViewManuscript,
			SplitOpen:   true,
			FocusPane:   PaneLeft,
			Layers:      DefaultLayers(),
			ColumnWidth: ColWidth80,
			Width:       200,
			Height:      40,
		})
		assertFrameBounds(t, frame, 200, 40)
		plain := ansi.Strip(frame)
		for _, want := range []string{"◉ REF", "○ LIVE", "▌ The old brass lantern", "The lantern flared"} {
			if !strings.Contains(plain, want) {
				t.Fatalf("ultrawide split missing %q in:\n%s", want, plain)
			}
		}
		if strings.Contains(plain, "¶1 ") {
			t.Fatalf("ultrawide split must not render legacy inline ¶1 prefix:\n%s", plain)
		}

		leftW, rightW, ok := SplitRewriteWidths(200)
		if !ok || leftW != 99 || rightW != 99 {
			t.Fatalf("SplitRewriteWidths(200) = (%d, %d, %v), want (99, 99, true)", leftW, rightW, ok)
		}

		// Verify SLOW review tag and comment appear in the right pane's outer margin
		// alongside paragraph 0 (to the right of the 80c prose column, not stacked below it).
		foundSlowInMargin := false
		foundCommentInMargin := false
		foundRefOnLeft := false
		rightPaneStart := leftW + splitGutterWidth
		marginColThreshold := rightPaneStart + ColWidth80
		for line := range strings.SplitSeq(plain, "\n") {
			runes := []rune(line)
			if len(runes) < rightPaneStart {
				continue
			}
			leftHalf := string(runes[:leftW])
			if strings.Contains(leftHalf, "old brass lantern") {
				foundRefOnLeft = true
			}
			if len(runes) <= marginColThreshold {
				continue
			}
			proseSlice := string(runes[rightPaneStart:marginColThreshold])
			marginSlice := string(runes[marginColThreshold:])
			if strings.Contains(proseSlice, "The lantern flared") && strings.Contains(marginSlice, "SLOW") {
				foundSlowInMargin = true
			}
			if strings.Contains(marginSlice, "COMMENT") || strings.Contains(marginSlice, "Editor") ||
				strings.Contains(marginSlice, "Sharpen") {
				foundCommentInMargin = true
			}
		}
		if !foundRefOnLeft {
			t.Fatalf("expected baseline reference prose in left half of 200-col split:\n%s", plain)
		}
		if !foundSlowInMargin {
			t.Fatalf("expected SLOW tag pill in right-pane outer margin alongside paragraph 0:\n%s", plain)
		}
		if !foundCommentInMargin {
			t.Fatalf("expected paragraph 0 comment in right-pane outer margin:\n%s", plain)
		}
	})

	t.Run("standalone 100x32 ViewReference renders full-width reference pane", func(t *testing.T) {
		t.Parallel()
		frame := RenderFrame(snap, ViewState{
			View:   ViewReference,
			Width:  100,
			Height: 32,
		})
		assertFrameBounds(t, frame, 100, 32)
		plain := ansi.Strip(frame)
		for _, want := range []string{"6:Ref", "◉ REF", "1·Prose", "2·Feedback", "3·Context", "old brass lantern"} {
			if !strings.Contains(plain, want) {
				t.Fatalf("standalone ViewReference missing %q in:\n%s", want, plain)
			}
		}
	})
}

func TestRenderSplitReviewRegressions(t *testing.T) {
	t.Parallel()

	proj := initRewriteTestProject(t)
	ch1 := proj.Manifest.ChapterOrder[0]
	longTitle := "The Extraordinary Clockwork Lantern of Blackwood Station Midnight Express"
	baseScene := makeTestScene(ch1, 1, 1, longTitle, []string{
		"The old brass lantern trembled in the sudden northern gale outside Blackwood Station.",
		"Julian stood quietly beside the iron gate with his ledger tucked beneath his arm.",
	})
	if _, err := proj.SaveChapter(ch1, []core.Scene{baseScene}); err != nil {
		t.Fatal(err)
	}
	if _, err := snapshot.CreateSnapshot(proj, "draft1"); err != nil {
		t.Fatal(err)
	}
	snap, err := BuildDataSnapshot(proj, false)
	if err != nil {
		t.Fatal(err)
	}

	t.Run("paused draft renders EditorView in split and narrow fallback with MODIFIED", func(t *testing.T) {
		t.Parallel()
		st := ViewState{
			View:               ViewManuscript,
			SplitOpen:          true,
			DraftPaused:        true,
			EditorDirty:        true,
			EditorTitle:        "Rewrite Draft",
			EditorView:         "Paused rewrite draft body visible in normal mode.",
			EditorLivePlain:    "Paused rewrite draft body visible in normal mode.",
			HasEditorLivePlain: true,
			RefDiff:            true,
			Layers:             DefaultLayers(),
			ColumnWidth:        ColWidth80,
			Width:              130,
			Height:             36,
		}
		splitFrame := RenderFrame(snap, st)
		assertFrameBounds(t, splitFrame, 130, 36)
		splitPlain := ansi.Strip(splitFrame)
		for _, want := range []string{"Paused rewrite draft body visible", "◉ LIVE", "[MODIFIED]"} {
			if !strings.Contains(splitPlain, want) {
				t.Fatalf("split paused draft missing %q in:\n%s", want, splitPlain)
			}
		}

		st.Width = 80
		st.Height = 28
		narrowFrame := RenderFrame(snap, st)
		assertFrameBounds(t, narrowFrame, 80, 28)
		narrowPlain := ansi.Strip(narrowFrame)
		for _, want := range []string{"Paused rewrite draft body visible", "split paused: <100c", "[MODIFIED]"} {
			if !strings.Contains(narrowPlain, want) {
				t.Fatalf("narrow paused draft missing %q in:\n%s", want, narrowPlain)
			}
		}
	})

	t.Run("long scene title at 100 cols never clips LIVE or MODIFIED", func(t *testing.T) {
		t.Parallel()
		frame := RenderFrame(snap, ViewState{
			View:        ViewManuscript,
			SplitOpen:   true,
			EditorDirty: true,
			Layers:      DefaultLayers(),
			ColumnWidth: ColWidth80,
			Width:       100,
			Height:      32,
		})
		assertFrameBounds(t, frame, 100, 32)
		plain := ansi.Strip(frame)
		for _, want := range []string{"◉ LIVE", "[MODIFIED]"} {
			if !strings.Contains(plain, want) {
				t.Fatalf("100-col split with long title missing %q in:\n%s", want, plain)
			}
		}
	})

	t.Run("clicking col and follow at 100 and 80 cols is never hijacked by 6:Ref", func(t *testing.T) {
		t.Parallel()
		for _, w := range []int{100, 80} {
			m := NewModel(snap, Options{
				View:   ViewManuscript,
				Width:  w,
				Height: 30,
			})
			row0 := ansi.Strip(strings.SplitN(RenderFrame(snap, m.State()), "\n", 2)[0])
			beforeCol, _, foundCol := strings.Cut(row0, "col:")
			if !foundCol {
				t.Fatalf("width=%d missing col: badge in row0: %q", w, row0)
			}
			colX := lipgloss.Width(beforeCol)
			m.Update(tea.MouseClickMsg{X: colX, Y: 0, Button: tea.MouseLeft})
			if m.State().View != ViewManuscript {
				t.Fatalf("width=%d clicking col: at x=%d hijacked view to %s", w, colX, m.State().View)
			}
			if m.State().ColumnWidth != ColWidth120 {
				t.Fatalf(
					"width=%d clicking col: expected ColumnWidth=%d, got %d",
					w, ColWidth120, m.State().ColumnWidth,
				)
			}

			row0After := ansi.Strip(strings.SplitN(RenderFrame(snap, m.State()), "\n", 2)[0])
			beforeFollow, _, foundFollow := strings.Cut(row0After, "follow:")
			if !foundFollow {
				t.Fatalf("width=%d missing follow: badge in row0: %q", w, row0After)
			}
			followX := lipgloss.Width(beforeFollow)
			m.Update(tea.MouseClickMsg{X: followX, Y: 0, Button: tea.MouseLeft})
			if m.State().View != ViewManuscript || !m.State().Follow {
				t.Fatalf("width=%d clicking follow: at x=%d got view=%s follow=%v",
					w, followX, m.State().View, m.State().Follow)
			}
		}

		// At 100 cols, 6:Ref is visible and clickable.
		m100 := NewModel(snap, Options{View: ViewManuscript, Width: 100, Height: 30})
		row0 := ansi.Strip(strings.SplitN(RenderFrame(snap, m100.State()), "\n", 2)[0])
		beforeRef, _, foundRef := strings.Cut(row0, "6:Ref")
		if !foundRef {
			t.Fatalf("width=100 expected 6:Ref visible in row0: %q", row0)
		}
		refX := lipgloss.Width(beforeRef)
		m100.Update(tea.MouseClickMsg{X: refX + 1, Y: 0, Button: tea.MouseLeft})
		if m100.State().View != ViewReference {
			t.Fatalf("clicking 6:Ref at x=%d expected ViewReference, got %s", refX+1, m100.State().View)
		}
	})

	t.Run("empty clean-sheet live plain reports 0w and 100 percent changed", func(t *testing.T) {
		t.Parallel()
		frame := RenderFrame(snap, ViewState{
			View:               ViewManuscript,
			SplitOpen:          true,
			EditMode:           EditParagraph,
			EditorTitle:        "Clean-Sheet Rewrite",
			EditorView:         "",
			EditorDirty:        true,
			EditorLivePlain:    "",
			HasEditorLivePlain: true,
			RefDiff:            true,
			Layers:             DefaultLayers(),
			ColumnWidth:        ColWidth80,
			Width:              130,
			Height:             36,
		})
		assertFrameBounds(t, frame, 130, 36)
		plain := ansi.Strip(frame)
		if !strings.Contains(plain, "→ 0w") || !strings.Contains(plain, "100%") {
			t.Fatalf("expected empty clean-sheet diff to report '→ 0w' and '100%%', got:\n%s", plain)
		}
	})

	t.Run("ultrawide right-pane outer margin is monotonic at 200 and 224 cols", func(t *testing.T) {
		t.Parallel()
		st := ViewState{
			View:        ViewManuscript,
			SplitOpen:   true,
			Layers:      DefaultLayers(),
			ColumnWidth: ColWidth80,
		}
		_, right200, ok200 := SplitRewriteWidths(200)
		_, right224, ok224 := SplitRewriteWidths(224)
		_, right240, ok240 := SplitRewriteWidths(240)
		if !ok200 || !ok224 || !ok240 {
			t.Fatalf("expected SplitRewriteWidths ok for 200/224/240")
		}
		_, m200, side200 := splitRightMarginLayout(right200, ColWidth80, st)
		_, m224, side224 := splitRightMarginLayout(right224, ColWidth80, st)
		_, m240, side240 := splitRightMarginLayout(right240, ColWidth80, st)
		if !side200 || !side224 || !side240 {
			t.Fatalf("expected side annotations enabled at 200/224/240, got (%v, %v, %v)", side200, side224, side240)
		}
		if m224 < m200 || m240 < m224 {
			t.Fatalf("expected monotonic right margin across 200->224->240, got (%d, %d, %d)", m200, m224, m240)
		}
	})
}

func TestFullSceneRewriteCleanSheetPauseSaveAndDarling(t *testing.T) {
	t.Parallel()

	proj := initRewriteTestProject(t)
	ch1 := proj.Manifest.ChapterOrder[0]
	draft1Paras := []string{
		"Clara stepped onto the frosted platform.",
		"The brass lantern flickered twice in the gale.",
	}
	if _, err := proj.SaveChapter(ch1, []core.Scene{
		makeTestScene(ch1, 1, 1, "Arrival", draft1Paras),
	}); err != nil {
		t.Fatal(err)
	}

	snap, err := BuildDataSnapshot(proj, false)
	if err != nil {
		t.Fatal(err)
	}
	m := NewModel(snap, Options{
		View:   ViewManuscript,
		Width:  130,
		Height: 36,
	})
	lockMgr := lock.NewManager(proj.Root)
	hasChapterLease := func() bool {
		leases, lErr := lockMgr.ListLeases(t.Context())
		if lErr != nil {
			t.Fatalf("ListLeases: %v", lErr)
		}
		for _, l := range leases {
			if l.Resource == ch1 {
				return true
			}
		}
		return false
	}

	// 1. archiveActiveParagraphDarling() records active paragraph in darlings.json and updates ViewState.
	m.archiveActiveParagraphDarling()
	if !m.State().RefDarlingsLoaded || len(m.State().RefActiveDarlings) != 1 {
		t.Fatalf("expected 1 active darling loaded, got loaded=%v active=%+v",
			m.State().RefDarlingsLoaded, m.State().RefActiveDarlings)
	}
	if m.State().RefActiveDarlings[0].Text != draft1Paras[0] {
		t.Fatalf("archived darling text = %q, want %q", m.State().RefActiveDarlings[0].Text, draft1Paras[0])
	}
	if m.State().StatusBanner != "Archived ¶1 to darlings.json" {
		t.Fatalf("unexpected darling banner: %q", m.State().StatusBanner)
	}
	diskActive, _ := LoadChapterDarlings(proj, ch1)
	if len(diskActive) != 1 || diskActive[0].Text != draft1Paras[0] {
		t.Fatalf("darlings.json on disk = %+v, want %q", diskActive, draft1Paras[0])
	}

	// 2. beginSceneRewrite(true) enters EditSceneClean, ModeInsert, opens Split, acquires lease, captures preEditCache.
	if cmd := m.beginSceneRewrite(true); cmd == nil {
		t.Fatal("expected beginSceneRewrite(true) to return editor Focus cmd")
	}
	st := m.State()
	if st.EditMode != EditSceneClean || st.Mode != ModeInsert || effectiveStudioMode(st) != ModeInsert {
		t.Fatalf("expected EditSceneClean/ModeInsert, got edit=%v mode=%v eff=%v",
			st.EditMode, st.Mode, effectiveStudioMode(st))
	}
	if !st.SplitOpen || st.SpineOpen || !st.RefAutoSync || st.FocusPane != PaneRight {
		t.Fatalf("expected split auto-opened with right focus, got split=%v spine=%v sync=%v focus=%v",
			st.SplitOpen, st.SpineOpen, st.RefAutoSync, st.FocusPane)
	}
	if !st.HasEditorLivePlain || st.EditorLivePlain != "" || st.EditorDirty {
		t.Fatalf("expected clean-sheet live plain empty & not dirty, got has=%v plain=%q dirty=%v",
			st.HasEditorLivePlain, st.EditorLivePlain, st.EditorDirty)
	}
	if !hasChapterLease() {
		t.Fatal("expected on-disk chapter lease acquired for EditSceneClean")
	}
	if len(m.preEditCache[ch1]) != 1 || !strings.Contains(m.preEditCache[ch1][0].PlainText, "frosted platform") {
		t.Fatalf("expected preEditCache[%q] captured, got %+v", ch1, m.preEditCache[ch1])
	}
	if !st.RefResolved.HasScene || !strings.Contains(st.RefResolved.Scene.PlainText, "frosted platform") {
		t.Fatalf("expected RefResolved populated immediately, got %+v", st.RefResolved)
	}
	_, rightW, okSplit := SplitRewriteWidths(130)
	if !okSplit || m.editor.Width() >= rightW {
		t.Fatalf("expected split textarea width (%d) < rightW (%d)", m.editor.Width(), rightW)
	}

	// 3. Empty clean-sheet commitSceneRewrite() returns false with warning banner and leaves disk untouched.
	if m.commitSceneRewrite() {
		t.Fatal("expected empty clean-sheet commitSceneRewrite() to return false")
	}
	if !strings.Contains(m.State().StatusBanner, "Clean-sheet buffer is empty") {
		t.Fatalf("expected empty clean-sheet warning banner, got %q", m.State().StatusBanner)
	}
	// Ctrl+S while empty also keeps editor open without clobbering disk.
	m.Update(tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl})
	if m.State().EditMode != EditSceneClean {
		t.Fatalf("expected empty Ctrl+S to stay in EditSceneClean, got %v", m.State().EditMode)
	}
	chBefore, err := proj.LoadChapter(ch1, 1)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(chBefore.Scenes[0].PlainText, "frosted platform") {
		t.Fatalf("expected Draft 1 on disk untouched, got %q", chBefore.Scenes[0].PlainText)
	}

	// 4. Type new multi-paragraph Markdown prose, press Esc to pause, verify lease/state, then resume.
	typeEditorText(m, "A **cold** wind swept Blackwood.\n\nClara raised the *silver* key.")
	if !m.State().EditorDirty {
		t.Fatal("expected EditorDirty=true after typing")
	}
	wantPlain := "A cold wind swept Blackwood.\n\nClara raised the silver key."
	if m.State().EditorLivePlain != wantPlain {
		t.Fatalf("EditorLivePlain = %q, want %q", m.State().EditorLivePlain, wantPlain)
	}

	m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	paused := m.State()
	if !paused.DraftPaused || paused.EditMode != EditSceneClean ||
		paused.Mode != ModeNormal || effectiveStudioMode(paused) != ModeNormal {
		t.Fatalf("expected paused NORMAL state, got paused=%v edit=%v mode=%v eff=%v",
			paused.DraftPaused, paused.EditMode, paused.Mode, effectiveStudioMode(paused))
	}
	if !paused.EditorDirty || paused.EditorLivePlain != wantPlain || !hasChapterLease() {
		t.Fatalf("expected paused draft to preserve dirty/livePlain/lease, got dirty=%v plain=%q lease=%v",
			paused.EditorDirty, paused.EditorLivePlain, hasChapterLease())
	}
	if !strings.Contains(paused.StatusBanner, "rewrite paused") {
		t.Fatalf("expected rewrite paused banner, got %q", paused.StatusBanner)
	}

	// While paused, keys route to NORMAL mode (e.g., Space opens leader instead of typing into textarea).
	m.Update(tea.KeyPressMsg{Code: tea.KeySpace})
	if len(m.State().LeaderPrefix) == 0 {
		t.Fatal("expected Space while DraftPaused to open leader sequence in NORMAL mode")
	}
	m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})

	// Resume restores ModeInsert and right focus.
	if cmd := m.resumeSceneRewrite(); cmd == nil {
		t.Fatal("expected resumeSceneRewrite() to return editor Focus cmd")
	}
	resumed := m.State()
	if resumed.DraftPaused || resumed.Mode != ModeInsert || resumed.FocusPane != PaneRight {
		t.Fatalf("expected resumeSceneRewrite to restore ModeInsert/PaneRight, got paused=%v mode=%v focus=%v",
			resumed.DraftPaused, resumed.Mode, resumed.FocusPane)
	}

	// 5. commitSceneRewrite() writes new paragraphs, creates .novel/versions/<ch1>/, stamps human attribution, releases lease.
	if !m.commitSceneRewrite() {
		t.Fatalf("expected commitSceneRewrite() to succeed, banner=%q", m.State().StatusBanner)
	}
	afterSave := m.State()
	if afterSave.EditMode != EditNone || afterSave.DraftPaused || afterSave.EditorDirty ||
		afterSave.HasEditorLivePlain || afterSave.EditorLivePlain != "" || afterSave.Mode != ModeNormal {
		t.Fatalf("expected clean post-save state, got %+v", afterSave)
	}
	if hasChapterLease() {
		t.Fatal("expected on-disk chapter lease released after commitSceneRewrite")
	}
	chAfter, err := proj.LoadChapter(ch1, 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(chAfter.Scenes[0].Paragraphs) != 2 || chAfter.Scenes[0].PlainText != wantPlain {
		t.Fatalf("saved chapter scene = %q (%d paras), want %q (2 paras)",
			chAfter.Scenes[0].PlainText, len(chAfter.Scenes[0].Paragraphs), wantPlain)
	}
	verRaw, err := snapshot.LatestChapterVersion(proj, ch1)
	if err != nil || !strings.Contains(verRaw, "frosted platform") {
		t.Fatalf("LatestChapterVersion = (%q, %v), want original Draft 1 backup", verRaw, err)
	}
	idx, err := attribution.LoadIndex(proj)
	if err != nil {
		t.Fatal(err)
	}
	if len(idx.BySentence) < 2 {
		t.Fatalf("expected >= 2 human attribution entries stamped on rewrite, got %d", len(idx.BySentence))
	}
	for _, entry := range idx.BySentence {
		if entry.Mode != attribution.ModeHuman || entry.Actor != "studio" {
			t.Fatalf("expected ModeHuman/studio attribution entry, got %+v", entry)
		}
	}
	report, err := attribution.AnalyzeProject(proj)
	if err != nil {
		t.Fatal(err)
	}
	if report.Overall.HumanWords == 0 {
		t.Fatalf("expected human attribution words > 0 on rewrite, got overall=%+v", report.Overall)
	}

	// 6. Single-paragraph EditParagraph dirty Esc requires second Esc to discard.
	m.beginManuscriptEdit(EditParagraph)
	if m.State().EditMode != EditParagraph {
		t.Fatalf("expected EditParagraph, got %v", m.State().EditMode)
	}
	typeEditorText(m, " extra")
	m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	if m.State().EditMode != EditParagraph || !strings.Contains(m.State().StatusBanner, "Unsaved changes") {
		t.Fatalf("expected first Esc on dirty EditParagraph to warn and stay, got edit=%v banner=%q",
			m.State().EditMode, m.State().StatusBanner)
	}
	m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	if m.State().EditMode != EditNone || hasChapterLease() {
		t.Fatalf("expected second Esc to discard and release lease, got edit=%v lease=%v",
			m.State().EditMode, hasChapterLease())
	}

	// 7. EditScene (pre-filled) loads existing paragraphs joined by blank lines, edits, and discardSceneRewrite() preserves disk.
	if cmd := m.beginSceneRewrite(false); cmd == nil {
		t.Fatal("expected beginSceneRewrite(false) to return editor Focus cmd")
	}
	if m.State().EditMode != EditScene || !hasChapterLease() {
		t.Fatalf("expected EditScene with active lease, got edit=%v lease=%v",
			m.State().EditMode, hasChapterLease())
	}
	if !strings.Contains(m.editor.Value(), "\n\n") || !strings.Contains(m.editor.Value(), "**cold**") {
		t.Fatalf(
			"expected EditScene pre-filled with Markdown paragraphs joined by blank line, got %q",
			m.editor.Value(),
		)
	}
	typeEditorText(m, " DISCARD_ME")
	m.discardSceneRewrite()
	if m.State().EditMode != EditNone || m.State().DraftPaused || m.State().EditorDirty || hasChapterLease() {
		t.Fatalf("expected discardSceneRewrite to clear state and lease, got edit=%v paused=%v dirty=%v lease=%v",
			m.State().EditMode, m.State().DraftPaused, m.State().EditorDirty, hasChapterLease())
	}
	chFinal, err := proj.LoadChapter(ch1, 1)
	if err != nil {
		t.Fatal(err)
	}
	if chFinal.Scenes[0].PlainText != wantPlain {
		t.Fatalf("expected discardSceneRewrite not to modify disk, got %q, want %q",
			chFinal.Scenes[0].PlainText, wantPlain)
	}
}

func typeEditorText(m *Model, text string) {
	for _, r := range text {
		if r == '\n' {
			m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
			continue
		}
		m.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
}

func TestSceneRewriteReviewRegressions(t *testing.T) {
	t.Parallel()

	proj := initRewriteTestProject(t)
	ch1 := proj.Manifest.ChapterOrder[0]
	if _, err := proj.SaveChapter(ch1, []core.Scene{
		makeTestScene(ch1, 1, 1, "Arrival", []string{"Clara stepped onto the frosted platform."}),
		makeTestScene(ch1, 1, 2, "Departure", []string{"The iron bell rang twice across the yard."}),
	}); err != nil {
		t.Fatal(err)
	}
	ch2, err := proj.CreateChapter("Second Chapter", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := proj.SaveChapter(ch2, []core.Scene{
		makeTestScene(ch2, 2, 1, "Harbor", []string{"Salt mist clung to the quay."}),
	}); err != nil {
		t.Fatal(err)
	}
	g, err := bible.LoadGraph(proj)
	if err != nil {
		g = &bible.Graph{Notes: map[string]core.Note{}}
	}
	if _, err := bible.UpsertNote(proj, g, core.Note{
		Type:  core.NoteTypeCharacter,
		Title: "Clara",
		Body:  "Clockmaker of Blackwood.",
	}); err != nil {
		t.Fatal(err)
	}

	snap, err := BuildDataSnapshot(proj, false)
	if err != nil {
		t.Fatal(err)
	}
	m := NewModel(snap, Options{
		View:   ViewManuscript,
		Width:  130,
		Height: 36,
	})
	lockMgr := lock.NewManager(proj.Root)
	hasLease := func(res string) bool {
		leases, lErr := lockMgr.ListLeases(t.Context())
		if lErr != nil {
			t.Fatalf("ListLeases: %v", lErr)
		}
		for _, l := range leases {
			if l.Resource == res {
				return true
			}
		}
		return false
	}

	// 1. Syntax-only "***" in EditSceneClean and empty EditScene are rejected before writing versions or deleting scenes.
	m.beginSceneRewrite(true)
	typeEditorText(m, "***")
	if m.commitSceneRewrite() {
		t.Fatal("expected syntax-only '***' in EditSceneClean to be rejected")
	}
	if !strings.Contains(m.State().StatusBanner, "no prose paragraphs") {
		t.Fatalf("unexpected banner for '***' clean-sheet: %q", m.State().StatusBanner)
	}
	m.discardSceneRewrite()

	m.beginSceneRewrite(false)
	m.editor.SetValue("   \n\n  ")
	if m.commitSceneRewrite() {
		t.Fatal("expected empty EditScene buffer to be rejected")
	}
	if !strings.Contains(m.State().StatusBanner, "no prose paragraphs") {
		t.Fatalf("unexpected banner for empty EditScene: %q", m.State().StatusBanner)
	}
	if ver, vErr := snapshot.LatestChapterVersion(proj, ch1); vErr != nil || ver != "" {
		t.Fatalf("expected zero .novel/versions/%s files after rejected commits, got (%q, %v)", ch1, ver, vErr)
	}
	chCheck, err := proj.LoadChapter(ch1, 1)
	if err != nil || len(chCheck.Scenes) != 2 {
		t.Fatalf("expected 2 intact scenes on disk after rejected commits, got %d (err=%v)", len(chCheck.Scenes), err)
	}
	m.discardSceneRewrite()

	// 2. Active edit blocks mouse input; paused draft allows mouse input (hasActiveModalInput() == false).
	m.beginSceneRewrite(true)
	if !m.hasActiveModalInput() {
		t.Fatal("expected hasActiveModalInput()=true while actively editing scene rewrite")
	}
	typeEditorText(m, "Fresh paused draft prose.")
	m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	if !m.State().DraftPaused || m.hasActiveModalInput() {
		t.Fatalf("expected hasActiveModalInput()=false while DraftPaused, got paused=%v modal=%v",
			m.State().DraftPaused, m.hasActiveModalInput())
	}

	// 3. Ctrl+P running a normal action (view_bible) while DraftPaused preserves buffer, DraftPaused, and lease.
	m.Update(tea.KeyPressMsg{Code: 'p', Mod: tea.ModCtrl})
	if !m.State().PaletteOpen {
		t.Fatal("expected Ctrl+P to open palette while DraftPaused")
	}
	for _, r := range "view_bible" {
		m.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
	m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if m.State().View != ViewBible || !m.State().DraftPaused || m.State().EditMode != EditSceneClean ||
		!m.State().EditorDirty || !hasLease(ch1) {
		t.Fatalf(
			"expected palette view_bible while DraftPaused to preserve draft+lease, "+
				"got view=%s paused=%v edit=%v dirty=%v lease=%v",
			m.State().View, m.State().DraftPaused, m.State().EditMode, m.State().EditorDirty, hasLease(ch1),
		)
	}
	if m.editor.Focused() {
		t.Fatal("expected editor to remain blurred after palette action while DraftPaused")
	}

	// 4. Opening Bible form or SceneSheet form while dirty-paused is guarded (does not lock out input or drop draft).
	m.beginBibleNoteEditWithFocus(false)
	if m.State().EditMode != EditSceneClean || !m.State().DraftPaused ||
		!strings.Contains(m.State().StatusBanner, "before editing forms") {
		t.Fatalf("expected dirty-paused Bible form guard, got edit=%v paused=%v banner=%q",
			m.State().EditMode, m.State().DraftPaused, m.State().StatusBanner)
	}
	m.beginSceneSheetEdit()
	if m.State().EditMode != EditSceneClean || !m.State().DraftPaused ||
		!strings.Contains(m.State().StatusBanner, "before editing forms") {
		t.Fatalf("expected dirty-paused SceneSheet form guard, got edit=%v paused=%v banner=%q",
			m.State().EditMode, m.State().DraftPaused, m.State().StatusBanner)
	}

	// 5. Attempting to start rewrite on another scene or insert paragraph while dirty-paused is guarded;
	// resumeSceneRewrite() restores ViewManuscript + original draftSceneID.
	m.state.SceneIdx = 1
	m.beginSceneRewrite(false)
	if m.State().EditMode != EditSceneClean || !m.State().DraftPaused ||
		!strings.Contains(m.State().StatusBanner, ":w to save or :q! to discard first") {
		t.Fatalf("expected dirty-paused clobber guard on different scene, got edit=%v paused=%v banner=%q",
			m.State().EditMode, m.State().DraftPaused, m.State().StatusBanner)
	}
	m.beginManuscriptEdit(EditInsertBelow)
	if m.State().EditMode != EditSceneClean || !m.State().DraftPaused ||
		!strings.Contains(m.State().StatusBanner, ":w to save or :q! to discard first") {
		t.Fatalf("expected dirty-paused clobber guard on EditInsertBelow, got edit=%v paused=%v banner=%q",
			m.State().EditMode, m.State().DraftPaused, m.State().StatusBanner)
	}
	if cmd := m.resumeSceneRewrite(); cmd == nil {
		t.Fatal("expected resumeSceneRewrite() to return focus cmd")
	}
	if m.State().View != ViewManuscript || m.State().SceneIdx != 0 ||
		m.State().DraftPaused || m.State().Mode != ModeInsert {
		t.Fatalf(
			"expected resumeSceneRewrite to restore ViewManuscript & scene 0, got view=%s idx=%d paused=%v mode=%v",
			m.State().View, m.State().SceneIdx, m.State().DraftPaused, m.State().Mode,
		)
	}

	// 6. Lease acquisition atomicity: failing to acquire ch2 lease preserves ch1 lease.
	if _, lErr := lockMgr.AcquireLease(t.Context(), ch2, "other-agent", editorLeaseTTL); lErr != nil {
		t.Fatal(lErr)
	}
	if m.acquireEditLease(ch2) {
		t.Fatal("expected acquireEditLease(ch2) to fail when held by another owner")
	}
	if !hasLease(ch1) || m.activeLeaseResource != ch1 {
		t.Fatalf("expected failed acquireEditLease(ch2) to keep ch1 lease intact, got active=%q lease=%v",
			m.activeLeaseResource, hasLease(ch1))
	}
	m.discardSceneRewrite()

	// 7. Clean (unmodified) paused rewrite cleanly discards when opening Bible form, leaving DraftPaused==false.
	m.beginSceneRewrite(true)
	m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	if !m.State().DraftPaused || m.State().EditorDirty {
		t.Fatalf("expected clean paused draft, got paused=%v dirty=%v", m.State().DraftPaused, m.State().EditorDirty)
	}
	m.state.View = ViewBible
	m.beginBibleNoteEditWithFocus(false)
	if m.State().EditMode != EditBibleNote || m.State().DraftPaused ||
		effectiveStudioMode(m.State()) != ModeInsert {
		t.Fatalf("expected clean paused draft to open Bible form cleanly, got edit=%v paused=%v mode=%v",
			m.State().EditMode, m.State().DraftPaused, effectiveStudioMode(m.State()))
	}
	// Esc closes the Bible form (proving form input is NOT locked out).
	m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	if m.State().EditMode != EditNone {
		t.Fatalf("expected Esc to close Bible form, got edit=%v", m.State().EditMode)
	}
}

func TestReferenceProseVisualParityAndParagraphStepping(t *testing.T) {
	t.Parallel()

	proj := initRewriteTestProject(t)
	ch1 := proj.Manifest.ChapterOrder[0]

	g, err := bible.LoadGraph(proj)
	if err != nil {
		g = &bible.Graph{Notes: map[string]core.Note{}}
	}
	if _, err := bible.UpsertNote(proj, g, core.Note{
		Type:  core.NoteTypeCharacter,
		Title: "Clara",
		Body:  "Clockmaker investigating Blackwood Station.",
	}); err != nil {
		t.Fatal(err)
	}

	draft1Paras := []core.Paragraph{
		{
			Index: 0,
			HTML: "<p>Clara inspected the <em>brass</em> dial beside the <strong>iron</strong> lantern " +
				"while cold fog drifted across Blackwood Station.</p>",
			PlainText: "Clara inspected the brass dial beside the iron lantern " +
				"while cold fog drifted across Blackwood Station.",
		},
		{
			Index: 1,
			HTML: "<p>Second paragraph of the frosted platform scene where distant rails hummed " +
				"beneath the midnight freight schedule.</p>",
			PlainText: "Second paragraph of the frosted platform scene where distant rails hummed " +
				"beneath the midnight freight schedule.",
		},
		{
			Index: 2,
			HTML: "<p>Third paragraph describing the locked signal box and the copper wire " +
				"stretching north over the frozen embankment.</p>",
			PlainText: "Third paragraph describing the locked signal box and the copper wire " +
				"stretching north over the frozen embankment.",
		},
		{
			Index: 3,
			HTML: "<p>Fourth paragraph noting how the watchman stamped his boots beside the " +
				"coal brazier and checked his pocket timepiece.</p>",
			PlainText: "Fourth paragraph noting how the watchman stamped his boots beside the " +
				"coal brazier and checked his pocket timepiece.",
		},
		{
			Index: 4,
			HTML: "<p>Fifth paragraph centering Clara as she unlatched the leather satchel " +
				"and spread the stamped harbor manifest over the bench.</p>",
			PlainText: "Fifth paragraph centering Clara as she unlatched the leather satchel " +
				"and spread the stamped harbor manifest over the bench.",
		},
		{
			Index: 5,
			HTML: "<p>Sixth paragraph tracing the smudged ink seal along the lower margin " +
				"where someone had altered the berth assignment.</p>",
			PlainText: "Sixth paragraph tracing the smudged ink seal along the lower margin " +
				"where someone had altered the berth assignment.",
		},
		{
			Index: 6,
			HTML: "<p>Seventh paragraph hearing an iron gate rattle at the far end of the " +
				"concourse as footsteps approached through the mist.</p>",
			PlainText: "Seventh paragraph hearing an iron gate rattle at the far end of the " +
				"concourse as footsteps approached through the mist.",
		},
		{
			Index: 7,
			HTML: "<p>Eighth paragraph closing the opening scene as the departing whistle " +
				"cut cleanly across the darkened valley below.</p>",
			PlainText: "Eighth paragraph closing the opening scene as the departing whistle " +
				"cut cleanly across the darkened valley below.",
		},
	}
	draft1Plain := make([]string, len(draft1Paras))
	for i, p := range draft1Paras {
		draft1Plain[i] = p.PlainText
	}
	draft1Scene := core.Scene{
		ID:          ch1 + "#s1",
		ChapterID:   ch1,
		ChapterNum:  1,
		SceneInChap: 1,
		GlobalNum:   1,
		Title:       "Blackwood Arrival",
		Paragraphs:  draft1Paras,
		PlainText:   strings.Join(draft1Plain, "\n\n"),
	}
	if _, err := proj.SaveChapter(ch1, []core.Scene{draft1Scene}); err != nil {
		t.Fatal(err)
	}
	if _, err := snapshot.CreateSnapshot(proj, "draft1"); err != nil {
		t.Fatal(err)
	}

	// Edit live scene 1 slightly so [DIFF] produces DiffRemoved tokens, and append a brand-new
	// scene 1.2 (Bridge Context) plus scene 1.3 so bridge context overflows vertically.
	liveParas := append([]core.Paragraph(nil), draft1Paras...)
	liveParas[0] = core.Paragraph{
		Index: 0,
		HTML: "<p>Clara checked the <em>silver</em> dial beside the <strong>steel</strong> lamp " +
			"while mist drifted across Blackwood Station.</p>",
		PlainText: "Clara checked the silver dial beside the steel lamp " +
			"while mist drifted across Blackwood Station.",
	}
	livePlain := make([]string, len(liveParas))
	for i, p := range liveParas {
		livePlain[i] = p.PlainText
	}
	liveScene1 := core.Scene{
		ID:          ch1 + "#s1",
		ChapterID:   ch1,
		ChapterNum:  1,
		SceneInChap: 1,
		GlobalNum:   1,
		Title:       "Blackwood Arrival",
		Paragraphs:  liveParas,
		PlainText:   strings.Join(livePlain, "\n\n"),
	}
	bridgeScene := makeTestScene(ch1, 1, 2, "Bridge Interlude", []string{
		"A newly inserted interlude scene with no baseline counterpart in draft1.",
	})
	nextScene := makeTestScene(ch1, 1, 3, "Harbor Quays", []string{
		"Next scene opening paragraph one with enough prose to wrap across multiple lines in the split pane.",
		"Next scene opening paragraph two carrying lantern smoke across the wet granite cobbles.",
		"Next scene opening paragraph three watching the ferry lamps disappear into the northern channel.",
	})
	if _, err := proj.SaveChapter(ch1, []core.Scene{liveScene1, bridgeScene, nextScene}); err != nil {
		t.Fatal(err)
	}

	snap, err := BuildDataSnapshot(proj, false)
	if err != nil {
		t.Fatal(err)
	}
	m := NewModel(snap, Options{
		View:    ViewManuscript,
		Compare: "auto",
		Width:   130,
		Height:  24,
		Layers:  DefaultLayers(),
	})

	leftW, _, okSplit := SplitRewriteWidths(130)
	if !okSplit {
		t.Fatal("expected SplitRewriteWidths(130) to succeed")
	}

	// 1. Rendered left 1·Prose pane omits inline "¶1 " prefixes and renders "▌ " on active paragraph 0.
	splitFrame := RenderFrame(m.snap, m.State())
	assertFrameBounds(t, splitFrame, 130, 24)
	var leftLines []string
	for line := range strings.SplitSeq(ansi.Strip(splitFrame), "\n") {
		runes := []rune(line)
		if len(runes) >= leftW {
			leftLines = append(leftLines, string(runes[:leftW]))
		}
	}
	leftPlain := strings.Join(leftLines, "\n")
	if strings.Contains(leftPlain, "¶1 ") || strings.Contains(leftPlain, "¶2 ") {
		t.Fatalf("left 1·Prose pane must omit inline ¶N prefixes:\n%s", leftPlain)
	}
	if !strings.Contains(leftPlain, "▌ Clara inspected") {
		t.Fatalf("left 1·Prose pane missing active cursor bar on paragraph 0 ('▌ Clara inspected'):\n%s", leftPlain)
	}

	// 2. Inline italic (<em>brass</em>), bold (<strong>iron</strong>), and Story Bible entity highlight (Clara)
	// render in 1·Prose when LayerEntities is ON, and entity highlight turns OFF when LayerEntities is removed.
	pal, refW, refH := m.refPaneGeometry()
	refProseOut, refTotal, refAvail, refRenderedSpans := renderReferencePane(
		pal, m.snap, refOptsFromState(m.snap, m.State(), true), refW, refH,
	)
	assertPaneGeometry(t, refProseOut, refW, refH, refAvail)
	if refTotal <= refAvail || !strings.Contains(ansi.Strip(refProseOut), "── ¶ 1/8") {
		t.Fatalf("expected overflowing 1·Prose pane with scroll footer '── ¶ 1/8', total=%d avail=%d:\n%s",
			refTotal, refAvail, ansi.Strip(refProseOut))
	}
	if len(refRenderedSpans) != len(draft1Paras) {
		t.Fatalf("len(refRenderedSpans) = %d, want %d", len(refRenderedSpans), len(draft1Paras))
	}
	wantItalic := pal.proseActive.Italic(true).Render("brass")
	if !strings.Contains(refProseOut, wantItalic) {
		t.Fatalf("1·Prose missing inline italic fragment %q in:\n%q", wantItalic, refProseOut)
	}
	wantBold := pal.proseActive.Bold(true).Render("iron")
	if !strings.Contains(refProseOut, wantBold) {
		t.Fatalf("1·Prose missing inline bold fragment %q in:\n%q", wantBold, refProseOut)
	}
	wantClara := pal.entityChar.Render("Clara")
	if !strings.Contains(refProseOut, wantClara) {
		t.Fatalf("1·Prose missing Story Bible entityChar highlight %q when LayerEntities ON:\n%q",
			wantClara, refProseOut)
	}
	if strings.Contains(ansi.Strip(refProseOut), "… │") || strings.Contains(ansi.Strip(refProseOut), "… ┃") {
		t.Fatalf("1·Prose viewport should not append spurious ellipsis before scrollbar:\n%s", ansi.Strip(refProseOut))
	}

	// Toggle LayerEntities OFF and verify entity highlight disappears while inline italic remains,
	// and verify the cached baselineGazetteer is reused when toggling back ON.
	initialGazetteer := m.baselineGazetteer
	if initialGazetteer == nil || !m.State().RefMentionsLoaded {
		t.Fatalf("expected lazy baselineGazetteer and RefMentionsLoaded populated, got gz=%v loaded=%v",
			initialGazetteer != nil, m.State().RefMentionsLoaded)
	}
	m.toggleDisplayLayer(LayerEntities)
	refNoEntOut, _, _, _ := renderReferencePane(pal, m.snap, refOptsFromState(m.snap, m.State(), true), refW, refH)
	if strings.Contains(refNoEntOut, wantClara) {
		t.Fatalf("1·Prose should NOT render entityChar highlight when LayerEntities is OFF:\n%q", refNoEntOut)
	}
	if !strings.Contains(refNoEntOut, wantItalic) {
		t.Fatalf("1·Prose should keep inline italic when LayerEntities is OFF")
	}
	m.toggleDisplayLayer(LayerEntities)
	if m.baselineGazetteer != initialGazetteer || !m.State().RefMentionsLoaded {
		t.Fatal("expected toggling LayerEntities back ON to reuse cached baselineGazetteer and mentions")
	}

	// 3. 1·Prose body does NOT paint BgPanel background wash, while 2·Feedback and 3·Context retain BgPanel.
	bgPanelSeq := bgSGRSeq(pal.colors.BgPanel)
	if bgPanelSeq == "" {
		t.Fatal("expected non-empty BgPanel SGR sequence for default theme")
	}
	proseBodyRows := strings.Split(refProseOut, "\n")[refPaneHeaderLines:]
	if strings.Contains(strings.Join(proseBodyRows, "\n"), bgPanelSeq) {
		t.Fatalf("1·Prose body must NOT paint BgPanel wash (%q)", bgPanelSeq)
	}
	for _, tab := range []RefTab{RefTabFeedback, RefTabContext} {
		tabState := m.State()
		tabState.RefTab = tab
		tabOut, _, _, _ := renderReferencePane(pal, m.snap, refOptsFromState(m.snap, tabState, true), refW, refH)
		tabBodyRows := strings.Split(tabOut, "\n")[refPaneHeaderLines:]
		if !strings.Contains(strings.Join(tabBodyRows, "\n"), bgPanelSeq) {
			t.Fatalf("%s body must retain BgPanel wash (%q)", tab.Label(), bgPanelSeq)
		}
	}

	// 4. When [DIFF] is ON, "▌ " active-paragraph highlight is preserved alongside strikethrough DiffRemoved tokens.
	diffState := m.State()
	diffState.RefDiff = true
	diffOut, _, _, _ := renderReferencePane(pal, m.snap, refOptsFromState(m.snap, diffState, true), refW, refH)
	diffPlain := ansi.Strip(diffOut)
	if !strings.Contains(diffPlain, "▌ Clara inspected") {
		t.Fatalf("1·Prose [DIFF] mode must preserve '▌ ' active paragraph gutter:\n%s", diffPlain)
	}
	hasStrike := strings.Contains(diffOut, ";9m") ||
		strings.Contains(diffOut, "\x1b[9;") ||
		strings.Contains(diffOut, ";9;")
	if !hasStrike {
		t.Fatalf("1·Prose [DIFF] mode missing strikethrough SGR for DiffRemoved tokens")
	}

	// 5. Focus Left pane (Ctrl+H) and verify paragraph stepping, jumps, and fine line scrolling.
	m.Update(tea.KeyPressMsg{Code: 'h', Mod: tea.ModCtrl})
	if m.State().FocusPane != PaneLeft {
		t.Fatalf("expected FocusPane=PaneLeft, got %v", m.State().FocusPane)
	}

	// j / ↓ steps RefParaIdx to 1 and sets RefManualScroll=true; k / ↑ steps back to 0.
	m.Update(tea.KeyPressMsg{Code: 'j', Text: "j"})
	if m.State().RefParaIdx != 1 || !m.State().RefManualScroll {
		t.Fatalf("after j: RefParaIdx=%d RefManualScroll=%v, want 1/true",
			m.State().RefParaIdx, m.State().RefManualScroll)
	}
	m.Update(tea.KeyPressMsg{Code: tea.KeyDown})
	if m.State().RefParaIdx != 2 {
		t.Fatalf("after ↓: RefParaIdx=%d, want 2", m.State().RefParaIdx)
	}
	m.Update(tea.KeyPressMsg{Code: 'k', Text: "k"})
	if m.State().RefParaIdx != 1 {
		t.Fatalf("after k: RefParaIdx=%d, want 1", m.State().RefParaIdx)
	}
	m.Update(tea.KeyPressMsg{Code: tea.KeyUp})
	if m.State().RefParaIdx != 0 {
		t.Fatalf("after ↑: RefParaIdx=%d, want 0", m.State().RefParaIdx)
	}

	// Ctrl+D / PgDn steps RefParaIdx forward by pageJumpCount; Ctrl+U / PgUp steps backward.
	m.Update(tea.KeyPressMsg{Code: 'd', Mod: tea.ModCtrl})
	if m.State().RefParaIdx != pageJumpCount {
		t.Fatalf("after Ctrl+D: RefParaIdx=%d, want %d", m.State().RefParaIdx, pageJumpCount)
	}
	m.Update(tea.KeyPressMsg{Code: 'u', Mod: tea.ModCtrl})
	if m.State().RefParaIdx != 0 {
		t.Fatalf("after Ctrl+U: RefParaIdx=%d, want 0", m.State().RefParaIdx)
	}
	m.Update(tea.KeyPressMsg{Code: tea.KeyPgDown})
	if m.State().RefParaIdx != pageJumpCount {
		t.Fatalf("after PgDn: RefParaIdx=%d, want %d", m.State().RefParaIdx, pageJumpCount)
	}
	m.Update(tea.KeyPressMsg{Code: tea.KeyPgUp})
	if m.State().RefParaIdx != 0 {
		t.Fatalf("after PgUp: RefParaIdx=%d, want 0", m.State().RefParaIdx)
	}

	// $ / End / G jumps RefParaIdx to len(paras)-1 (vertically centered); 0 / Home / g jumps to 0.
	lastIdx := len(draft1Paras) - 1
	for _, endKey := range []tea.KeyPressMsg{
		{Code: '$', Text: "$"},
		{Code: tea.KeyEnd},
		{Code: 'G', Text: "G"},
	} {
		m.Update(tea.KeyPressMsg{Code: 'g', Text: "g"})
		m.Update(endKey)
		if m.State().RefParaIdx != lastIdx || m.State().RefScrollOffset <= 0 {
			t.Fatalf("after %q: RefParaIdx=%d RefScrollOffset=%d, want %d/>0",
				endKey.String(), m.State().RefParaIdx, m.State().RefScrollOffset, lastIdx)
		}
	}
	for _, startKey := range []tea.KeyPressMsg{
		{Code: '0', Text: "0"},
		{Code: tea.KeyHome},
		{Code: 'g', Text: "g"},
	} {
		m.Update(tea.KeyPressMsg{Code: 'G', Text: "G"})
		m.Update(startKey)
		if m.State().RefParaIdx != 0 || m.State().RefScrollOffset != 0 {
			t.Fatalf("after %q: RefParaIdx=%d RefScrollOffset=%d, want 0/0",
				startKey.String(), m.State().RefParaIdx, m.State().RefScrollOffset)
		}
	}

	// Ctrl+J / Ctrl+K and Alt+Down / Alt+Up fine-scroll RefScrollOffset by ±1 line without changing RefParaIdx.
	beforeFineIdx := m.State().RefParaIdx
	beforeFineOff := m.State().RefScrollOffset
	m.Update(tea.KeyPressMsg{Code: 'j', Mod: tea.ModCtrl})
	if m.State().RefParaIdx != beforeFineIdx || m.State().RefScrollOffset != beforeFineOff+1 {
		t.Fatalf("after Ctrl+J: RefParaIdx=%d RefScrollOffset=%d, want %d/%d",
			m.State().RefParaIdx, m.State().RefScrollOffset, beforeFineIdx, beforeFineOff+1)
	}
	m.Update(tea.KeyPressMsg{Code: 'k', Mod: tea.ModCtrl})
	if m.State().RefParaIdx != beforeFineIdx || m.State().RefScrollOffset != beforeFineOff {
		t.Fatalf("after Ctrl+K: RefParaIdx=%d RefScrollOffset=%d, want %d/%d",
			m.State().RefParaIdx, m.State().RefScrollOffset, beforeFineIdx, beforeFineOff)
	}
	m.Update(tea.KeyPressMsg{Code: tea.KeyDown, Mod: tea.ModAlt})
	if m.State().RefParaIdx != beforeFineIdx || m.State().RefScrollOffset != beforeFineOff+1 {
		t.Fatalf("after Alt+Down: RefParaIdx=%d RefScrollOffset=%d, want %d/%d",
			m.State().RefParaIdx, m.State().RefScrollOffset, beforeFineIdx, beforeFineOff+1)
	}
	m.Update(tea.KeyPressMsg{Code: tea.KeyUp, Mod: tea.ModAlt})
	if m.State().RefParaIdx != beforeFineIdx || m.State().RefScrollOffset != beforeFineOff {
		t.Fatalf("after Alt+Up: RefParaIdx=%d RefScrollOffset=%d, want %d/%d",
			m.State().RefParaIdx, m.State().RefScrollOffset, beforeFineIdx, beforeFineOff)
	}

	// 6. Focus Right pane (Ctrl+L), move down 4 paragraphs, focus Left pane (Ctrl+H), press y ->
	// clears RefManualScroll, aligns RefParaIdx == 4, and vertically centers paragraph 4 via centeredManuscriptOffset.
	m.Update(tea.KeyPressMsg{Code: 'l', Mod: tea.ModCtrl})
	if m.State().FocusPane != PaneRight {
		t.Fatalf("expected FocusPane=PaneRight, got %v", m.State().FocusPane)
	}
	for range 4 {
		m.Update(tea.KeyPressMsg{Code: 'j', Text: "j"})
	}
	if m.State().ParaIdx != 4 {
		t.Fatalf("expected right pane ParaIdx=4, got %d", m.State().ParaIdx)
	}
	m.Update(tea.KeyPressMsg{Code: 'h', Mod: tea.ModCtrl})
	m.Update(tea.KeyPressMsg{Code: 'y', Text: "y"})
	if m.State().RefManualScroll || !m.State().RefAutoSync || m.State().RefParaIdx != 4 {
		t.Fatalf("after y re-sync: manual=%v sync=%v RefParaIdx=%d, want false/true/4",
			m.State().RefManualScroll, m.State().RefAutoSync, m.State().RefParaIdx)
	}
	colW := min(refW, resolveColumnWidth(refW, m.State().ColumnWidth))
	proseW := max(minProseWidth-proseGutterWidth-scrollbarGutter, colW-proseGutterWidth-scrollbarGutter)
	refLines, refSpans := buildProseParagraphLines(pal, proseBuildOpts{
		Paragraphs:     m.State().RefResolved.Scene.Paragraphs,
		ActiveIdx:      4,
		ProseWidth:     proseW,
		MentionsByPara: resolveBaselineMentions(m.snap.Graph, nil, m.State().RefResolved.Scene.Paragraphs),
	})
	bodyH := max(1, refH-refPaneHeaderLines)
	availLines := bodyH
	if len(refLines) > bodyH && bodyH > 1 {
		availLines = bodyH - 1
	}
	wantCenteredOff := centeredManuscriptOffset(refSpans[4].StartLine, refSpans[4].EndLine, availLines, len(refLines))
	if wantCenteredOff <= 0 {
		t.Fatalf("test setup sanity: expected centered offset > 0 for paragraph 4, got %d (total=%d avail=%d)",
			wantCenteredOff, len(refLines), availLines)
	}
	if m.State().RefScrollOffset != wantCenteredOff {
		t.Fatalf("after y re-sync: RefScrollOffset=%d, want centeredManuscriptOffset=%d",
			m.State().RefScrollOffset, wantCenteredOff)
	}

	// 7. In Bridge Context (new scene 1.2 without baseline counterpart), j/k/g/G fall back to line scrolling cleanly.
	m.Update(tea.KeyPressMsg{Code: 'l', Mod: tea.ModCtrl})
	m.jumpToSceneIndex(1, 0)
	if !m.State().RefResolved.IsBridge || m.State().RefResolved.HasScene {
		t.Fatalf("expected scene 1.2 to resolve Bridge Context, got %+v", m.State().RefResolved)
	}
	m.Update(tea.KeyPressMsg{Code: 'h', Mod: tea.ModCtrl})
	m.Update(tea.KeyPressMsg{Code: 'j', Text: "j"})
	if !m.State().RefManualScroll || m.State().RefScrollOffset != 1 {
		t.Fatalf("bridge j: manual=%v off=%d, want true/1", m.State().RefManualScroll, m.State().RefScrollOffset)
	}
	m.Update(tea.KeyPressMsg{Code: 'k', Text: "k"})
	if m.State().RefScrollOffset != 0 {
		t.Fatalf("bridge k: off=%d, want 0", m.State().RefScrollOffset)
	}
	m.Update(tea.KeyPressMsg{Code: 'G', Text: "G"})
	if m.State().RefScrollOffset <= 0 {
		t.Fatalf("bridge G: expected RefScrollOffset > 0, got %d", m.State().RefScrollOffset)
	}
	m.Update(tea.KeyPressMsg{Code: 'g', Text: "g"})
	if m.State().RefScrollOffset != 0 {
		t.Fatalf("bridge g: off=%d, want 0", m.State().RefScrollOffset)
	}

	// 8. Standalone ViewReference shares exact 1·Prose parity and paragraph stepping.
	mRef := NewModel(snap, Options{
		View:    ViewReference,
		Compare: "auto",
		Width:   120,
		Height:  24,
		Layers:  DefaultLayers(),
	})
	refFrame := RenderFrame(mRef.snap, mRef.State())
	assertFrameBounds(t, refFrame, 120, 24)
	refFramePlain := ansi.Strip(refFrame)
	if strings.Contains(refFramePlain, "¶1 ") || !strings.Contains(refFramePlain, "▌ Clara inspected") {
		t.Fatalf("standalone ViewReference missing parity gutter or has legacy ¶1:\n%s", refFramePlain)
	}
	if !strings.Contains(refFrame, wantItalic) || !strings.Contains(refFrame, wantClara) {
		t.Fatalf("standalone ViewReference missing inline italic or Clara entity highlight")
	}
	mRef.Update(tea.KeyPressMsg{Code: 'j', Text: "j"})
	if mRef.State().RefParaIdx != 1 || !mRef.State().RefManualScroll {
		t.Fatalf("standalone ViewReference j: RefParaIdx=%d manual=%v, want 1/true",
			mRef.State().RefParaIdx, mRef.State().RefManualScroll)
	}

	// 9. Edge cases: narrow <44 cols, empty baseline scene nav, stateless RenderFrame entity highlights,
	// post-forceReloadSnapshot cache warmth, and top-bar col: click re-clamping Reference scroll.
	narrowOut, _, narrowAvail, narrowSpans := renderReferencePane(
		pal, m.snap, refOptsFromState(m.snap, mRef.State(), true), 30, 14,
	)
	assertPaneGeometry(t, narrowOut, 30, 14, narrowAvail)
	if len(narrowSpans) != len(draft1Paras) {
		t.Fatalf("narrow 30x14 len(spans) = %d, want %d", len(narrowSpans), len(draft1Paras))
	}

	mEmpty := NewModel(snap, Options{
		View:    ViewReference,
		Compare: "auto",
		Width:   100,
		Height:  20,
		Layers:  DefaultLayers(),
	})
	mEmpty.state.RefResolved = ResolvedBaseline{
		Mode:     BaselineSnapshot,
		Label:    "snap: empty",
		HasScene: true,
		Scene:    core.Scene{ID: ch1 + "#s1", ChapterID: ch1, ChapterNum: 1, SceneInChap: 1},
	}
	for _, msg := range []tea.KeyPressMsg{
		{Code: 'j', Text: "j"},
		{Code: 'k', Text: "k"},
		{Code: 'g', Text: "g"},
		{Code: 'G', Text: "G"},
		{Code: '0', Text: "0"},
		{Code: '$', Text: "$"},
		{Code: 'd', Mod: tea.ModCtrl},
		{Code: 'u', Mod: tea.ModCtrl},
		{Code: 'j', Mod: tea.ModCtrl},
		{Code: 'k', Mod: tea.ModCtrl},
	} {
		mEmpty.Update(msg)
	}
	if mEmpty.State().RefParaIdx != 0 || mEmpty.State().RefScrollOffset != 0 {
		t.Fatalf("empty baseline scene nav: RefParaIdx=%d off=%d, want 0/0",
			mEmpty.State().RefParaIdx, mEmpty.State().RefScrollOffset)
	}
	emptyOut := RenderFrame(mEmpty.snap, mEmpty.State())
	if !strings.Contains(ansi.Strip(emptyOut), "(empty baseline scene)") {
		t.Fatalf("expected empty baseline placeholder in:\n%s", ansi.Strip(emptyOut))
	}

	statelessFrame := RenderFrame(snap, ViewState{
		View:   ViewReference,
		Layers: DefaultLayers(),
		Width:  100,
		Height: 24,
	})
	assertFrameBounds(t, statelessFrame, 100, 24)
	if !strings.Contains(statelessFrame, wantClara) || !strings.Contains(statelessFrame, wantItalic) {
		t.Fatalf("stateless ViewReference RenderFrame missing entity highlight or inline italic")
	}

	mRef.forceReloadSnapshot()
	if !mRef.State().RefMentionsLoaded || mRef.baselineGazetteer == nil {
		t.Fatalf("expected forceReloadSnapshot to keep mention cache warm, got loaded=%v gz=%v",
			mRef.State().RefMentionsLoaded, mRef.baselineGazetteer != nil)
	}

	mCol := NewModel(snap, Options{
		View:        ViewReference,
		Compare:     "auto",
		ColumnWidth: ColWidth80,
		Width:       130,
		Height:      18,
		Layers:      DefaultLayers(),
	})
	mCol.Update(tea.KeyPressMsg{Code: 'G', Text: "G"})
	off80 := mCol.State().RefScrollOffset
	if off80 <= 0 {
		t.Fatalf("expected RefScrollOffset > 0 at bottom of 80c ViewReference, got %d", off80)
	}
	row0 := ansi.Strip(strings.SplitN(RenderFrame(mCol.snap, mCol.State()), "\n", 2)[0])
	beforeCol, _, foundCol := strings.Cut(row0, "col:")
	if !foundCol {
		t.Fatalf("missing col: badge in top bar: %q", row0)
	}
	colX := lipgloss.Width(beforeCol)
	mCol.Update(tea.MouseClickMsg{X: colX, Y: 0, Button: tea.MouseLeft})
	if mCol.State().ColumnWidth != ColWidth120 {
		t.Fatalf("clicking col: expected ColumnWidth=%d, got %d", ColWidth120, mCol.State().ColumnWidth)
	}
	palCol, colRefW, colRefH := mCol.refPaneGeometry()
	_, total120, avail120, _ := renderReferencePane(
		palCol, mCol.snap, refOptsFromState(mCol.snap, mCol.State(), true), colRefW, colRefH,
	)
	maxOff120 := max(0, total120-avail120)
	if mCol.State().RefScrollOffset > maxOff120 || mCol.State().RefScrollOffset >= off80 {
		t.Fatalf("top-bar col: click failed to re-clamp RefScrollOffset: got %d (max=%d, prev80=%d)",
			mCol.State().RefScrollOffset, maxOff120, off80)
	}
}

func assertFrameBounds(t *testing.T, frame string, maxW, maxH int) {
	t.Helper()
	lines := strings.Split(frame, "\n")
	if len(lines) > maxH {
		t.Fatalf("frame height = %d, want <= %d", len(lines), maxH)
	}
	for i, line := range lines {
		if w := lipgloss.Width(line); w > maxW {
			t.Fatalf("line %d visual width = %d, want <= %d (plain=%q)", i, w, maxW, ansi.Strip(line))
		}
	}
}

func assertPaneGeometry(t *testing.T, rendered string, wantW, wantH, gotAvail int) {
	t.Helper()
	lines := strings.Split(rendered, "\n")
	if len(lines) != wantH {
		t.Fatalf("rendered lines = %d, want %d", len(lines), wantH)
	}
	bodyH := wantH - refPaneHeaderLines
	if gotAvail != bodyH && gotAvail != max(1, bodyH-1) {
		t.Fatalf("availLines = %d, want %d or %d", gotAvail, bodyH, max(1, bodyH-1))
	}
	for i, line := range lines {
		if w := lipgloss.Width(line); w != wantW {
			t.Fatalf("line %d visual width = %d, want %d (plain=%q)", i, w, wantW, ansi.Strip(line))
		}
	}
}

func initRewriteTestProject(t *testing.T) *storage.Project {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "rewrite-novel")
	proj, err := storage.InitProject(dir, "The Ash Clock", "Clara", core.ProseFormatNEOHTML)
	if err != nil {
		t.Fatal(err)
	}
	return proj
}

func makeTestScene(chID string, chNum, sceneInChap int, title string, paras []string) core.Scene {
	ps := make([]core.Paragraph, len(paras))
	for i, text := range paras {
		ps[i] = core.Paragraph{
			Index:     i,
			HTML:      "<p>" + text + "</p>",
			PlainText: text,
		}
	}
	return core.Scene{
		ID:          chID + "#s" + strings.TrimSpace(string(rune('0'+sceneInChap))),
		ChapterID:   chID,
		ChapterNum:  chNum,
		SceneInChap: sceneInChap,
		GlobalNum:   sceneInChap,
		Title:       title,
		Paragraphs:  ps,
		PlainText:   strings.Join(paras, "\n\n"),
	}
}

func findMarkerPosInFrame(frame, marker string, xStart, xEnd int) (int, int, bool) {
	lines := strings.Split(ansi.Strip(frame), "\n")
	for y, line := range lines {
		runes := []rune(line)
		lo := max(0, min(xStart, len(runes)))
		hi := len(runes)
		if xEnd > 0 {
			hi = min(xEnd, len(runes))
		}
		if lo >= hi {
			continue
		}
		seg := string(runes[lo:hi])
		if before, _, found := strings.Cut(seg, marker); found {
			colOffset := lipgloss.Width(before)
			return lo + colOffset, y, true
		}
	}
	return 0, 0, false
}

func TestMouseLeftClickSelectsParagraphWithoutScrollJump(t *testing.T) {
	t.Parallel()

	proj := initRewriteTestProject(t)
	ch1 := proj.Manifest.ChapterOrder[0]
	proj.Manifest.ChapterTitles[ch1] = "Brass Station"
	_ = proj.SaveManifest()

	baseParas := []string{
		"BASE_P0 opening sentence describing the brass engine hall beneath the arched glass roof and drifting coal smoke.",
		"BASE_P1 second baseline paragraph following the ticket clerk along the damp granite concourse in pale light.",
		"BASE_P2 third baseline paragraph counting the iron levers beside the northern switchbox as the clock chimes.",
		"BASE_P3 fourth baseline paragraph inspecting the copper pressure gauges along the boiler walkway in silence.",
		"BASE_P4 fifth baseline paragraph listening to distant whistle echoes fading across the salt marsh channel.",
		"BASE_P5 sixth baseline paragraph opening the leather ledger filled with neat timetables and grease smudges.",
		"BASE_P6 seventh baseline paragraph checking the waxed parcels stacked beside the telegraph booth counter.",
		"BASE_P7 eighth baseline paragraph watching lantern shadows stretch across the frosted glass canopy doors.",
		"BASE_P8 ninth baseline paragraph folding the dispatch telegram into a coat pocket before stepping outside.",
		"BASE_P9 tenth baseline paragraph hearing the midnight express slow along the frosted steel rails ahead.",
	}
	if _, err := proj.SaveChapter(ch1, []core.Scene{
		makeTestScene(ch1, 1, 1, "Engine Hall", baseParas),
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := snapshot.CreateSnapshot(proj, "draft1"); err != nil {
		t.Fatal(err)
	}

	liveParas := []string{
		"LIVE_P0 opening sentence describing the brass engine hall beneath the arched glass roof and drifting coal smoke.",
		"LIVE_P1 second live paragraph following the ticket clerk along the damp granite concourse in pale light.",
		"LIVE_P2 third live paragraph counting the iron levers beside the northern switchbox as the clock chimes.",
		"LIVE_P3 fourth live paragraph inspecting the copper pressure gauges along the boiler walkway in silence.",
		"LIVE_P4 fifth live paragraph listening to distant whistle echoes fading across the salt marsh channel.",
		"LIVE_P5 sixth live paragraph opening the leather ledger filled with neat timetables and grease smudges.",
		"LIVE_P6 seventh live paragraph checking the waxed parcels stacked beside the telegraph booth counter.",
		"LIVE_P7 eighth live paragraph watching lantern shadows stretch across the frosted glass canopy doors.",
		"LIVE_P8 ninth live paragraph folding the dispatch telegram into a coat pocket before stepping outside.",
		"LIVE_P9 tenth live paragraph hearing the midnight express slow along the frosted steel rails ahead.",
	}
	if _, err := proj.SaveChapter(ch1, []core.Scene{
		makeTestScene(ch1, 1, 1, "Engine Hall", liveParas),
	}); err != nil {
		t.Fatal(err)
	}

	snap, err := BuildDataSnapshot(proj, false)
	if err != nil {
		t.Fatal(err)
	}

	// 1. Single-pane Manuscript (normal mode): scroll manually, click visible prose line ->
	// moves ParaIdx WITHOUT changing ScrollOffset; clicking blank separator is safe no-op.
	m := NewModel(snap, Options{
		View:   ViewManuscript,
		Width:  100,
		Height: 24,
	})
	m.scrollLine(4)
	if m.State().ScrollOffset != 4 || !m.State().ManualScroll || m.State().ParaIdx != 0 {
		t.Fatalf("after scrollLine(4): ScrollOffset=%d Manual=%v ParaIdx=%d, want 4/true/0",
			m.State().ScrollOffset, m.State().ManualScroll, m.State().ParaIdx)
	}
	frame := RenderFrame(m.snap, m.State())
	p3X, p3Y, ok := findMarkerPosInFrame(frame, "LIVE_P3", 0, 0)
	if !ok {
		t.Fatalf("expected LIVE_P3 visible after scrollLine(4):\n%s", ansi.Strip(frame))
	}
	m.Update(tea.MouseClickMsg{X: p3X, Y: p3Y, Button: tea.MouseLeft})
	if m.State().ParaIdx != 3 || m.State().ScrollOffset != 4 || !m.State().ManualScroll {
		t.Fatalf("single-pane click LIVE_P3: ParaIdx=%d ScrollOffset=%d Manual=%v, want 3/4/true",
			m.State().ParaIdx, m.State().ScrollOffset, m.State().ManualScroll)
	}
	// Blank separator line immediately above LIVE_P3 does not crash or jump scroll.
	m.Update(tea.MouseClickMsg{X: p3X, Y: p3Y - 1, Button: tea.MouseLeft})
	if m.State().ParaIdx != 3 || m.State().ScrollOffset != 4 {
		t.Fatalf("single-pane blank separator click: ParaIdx=%d ScrollOffset=%d, want 3/4",
			m.State().ParaIdx, m.State().ScrollOffset)
	}

	// 2. Single-pane Manuscript (Zen mode): scroll manually, click visible prose line -> no scroll jump.
	mZen := NewModel(snap, Options{
		View:   ViewManuscript,
		Width:  100,
		Height: 22,
	})
	mZen.toggleZenMode()
	mZen.scrollLine(4)
	if mZen.State().ScrollOffset != 4 || mZen.State().ParaIdx != 0 {
		t.Fatalf("Zen after scrollLine(4): ScrollOffset=%d ParaIdx=%d, want 4/0",
			mZen.State().ScrollOffset, mZen.State().ParaIdx)
	}
	zenFrame := RenderFrame(mZen.snap, mZen.State())
	zX, zY, ok := findMarkerPosInFrame(zenFrame, "LIVE_P4", 0, 0)
	if !ok {
		t.Fatalf("expected LIVE_P4 visible in Zen mode after scrollLine(4):\n%s", ansi.Strip(zenFrame))
	}
	mZen.Update(tea.MouseClickMsg{X: zX, Y: zY, Button: tea.MouseLeft})
	if mZen.State().ParaIdx != 4 || mZen.State().ScrollOffset != 4 || !mZen.State().ManualScroll {
		t.Fatalf("Zen click LIVE_P4: ParaIdx=%d ScrollOffset=%d Manual=%v, want 4/4/true",
			mZen.State().ParaIdx, mZen.State().ScrollOffset, mZen.State().ManualScroll)
	}

	// 3. Split-pane Manuscript Right pane: click visible prose line -> focuses PaneRight,
	// selects clicked paragraph WITHOUT jumping ScrollOffset, and triggers Reference Auto-Sync.
	mSplit := NewModel(snap, Options{
		View:    ViewManuscript,
		Compare: "auto",
		Width:   130,
		Height:  24,
	})
	leftW, _, okSplit := SplitRewriteWidths(130)
	if !okSplit {
		t.Fatal("expected SplitRewriteWidths(130) ok")
	}
	mSplit.scrollLine(4)
	wantRightScroll := mSplit.State().ScrollOffset
	if wantRightScroll != 4 {
		t.Fatalf("split scrollLine(4): ScrollOffset=%d, want 4", wantRightScroll)
	}
	mSplit.state.FocusPane = PaneLeft
	splitFrame := RenderFrame(mSplit.snap, mSplit.State())
	rX, rY, ok := findMarkerPosInFrame(splitFrame, "LIVE_P2", leftW+splitGutterWidth, 130)
	if !ok {
		t.Fatalf("expected LIVE_P2 visible in Split Right pane:\n%s", ansi.Strip(splitFrame))
	}
	mSplit.Update(tea.MouseClickMsg{X: rX, Y: rY, Button: tea.MouseLeft})
	if mSplit.State().FocusPane != PaneRight ||
		mSplit.State().ParaIdx != 2 ||
		mSplit.State().ScrollOffset != wantRightScroll ||
		mSplit.State().RefParaIdx != 2 {
		t.Fatalf("split right click LIVE_P2: Focus=%v ParaIdx=%d Scroll=%d RefParaIdx=%d, want PaneRight/2/%d/2",
			mSplit.State().FocusPane, mSplit.State().ParaIdx, mSplit.State().ScrollOffset,
			mSplit.State().RefParaIdx, wantRightScroll)
	}

	// 4. Split-pane Reference 1·Prose Left pane: scroll ref pane manually, click visible baseline prose ->
	// focuses PaneLeft, selects RefParaIdx WITHOUT changing RefScrollOffset or Right ScrollOffset.
	mSplit.scrollRefPane(2)
	wantRefScroll := mSplit.State().RefScrollOffset
	if wantRefScroll <= 0 {
		t.Fatalf("expected RefScrollOffset > 0 after scrollRefPane(2), got %d", wantRefScroll)
	}
	splitFrame2 := RenderFrame(mSplit.snap, mSplit.State())
	lX, lY, ok := findMarkerPosInFrame(splitFrame2, "BASE_P3", 0, leftW)
	if !ok {
		t.Fatalf("expected BASE_P3 visible in Split Left pane:\n%s", ansi.Strip(splitFrame2))
	}
	mSplit.Update(tea.MouseClickMsg{X: lX, Y: lY, Button: tea.MouseLeft})
	if mSplit.State().FocusPane != PaneLeft ||
		mSplit.State().RefParaIdx != 3 ||
		!mSplit.State().RefManualScroll ||
		mSplit.State().RefScrollOffset != wantRefScroll ||
		mSplit.State().ScrollOffset != wantRightScroll {
		t.Fatalf(
			"split left click BASE_P3: Focus=%v RefPara=%d RefManual=%v RefScroll=%d RightScroll=%d, "+
				"want PaneLeft/3/true/%d/%d",
			mSplit.State().FocusPane, mSplit.State().RefParaIdx, mSplit.State().RefManualScroll,
			mSplit.State().RefScrollOffset, mSplit.State().ScrollOffset, wantRefScroll, wantRightScroll,
		)
	}
	// Blank separator line above BASE_P3 in Left pane does not crash or jump scroll.
	mSplit.Update(tea.MouseClickMsg{X: lX, Y: lY - 1, Button: tea.MouseLeft})
	if mSplit.State().RefParaIdx != 3 || mSplit.State().RefScrollOffset != wantRefScroll ||
		mSplit.State().ScrollOffset != wantRightScroll {
		t.Fatalf("split left blank separator click: RefPara=%d RefScroll=%d RightScroll=%d, want 3/%d/%d",
			mSplit.State().RefParaIdx, mSplit.State().RefScrollOffset, mSplit.State().ScrollOffset,
			wantRefScroll, wantRightScroll)
	}

	// 5. Standalone ViewReference: scroll manually, click visible baseline prose -> selects RefParaIdx without jump.
	mRef := NewModel(snap, Options{
		View:    ViewReference,
		Compare: "auto",
		Width:   110,
		Height:  24,
	})
	mRef.scrollRefPane(2)
	wantStandaloneScroll := mRef.State().RefScrollOffset
	if wantStandaloneScroll != 2 {
		t.Fatalf("standalone ViewReference scrollRefPane(2): RefScrollOffset=%d, want 2", wantStandaloneScroll)
	}
	refFrame := RenderFrame(mRef.snap, mRef.State())
	srX, srY, ok := findMarkerPosInFrame(refFrame, "BASE_P3", 0, 110)
	if !ok {
		t.Fatalf("expected BASE_P3 visible in standalone ViewReference:\n%s", ansi.Strip(refFrame))
	}
	mRef.Update(tea.MouseClickMsg{X: srX, Y: srY, Button: tea.MouseLeft})
	if mRef.State().RefParaIdx != 3 || !mRef.State().RefManualScroll ||
		mRef.State().RefScrollOffset != wantStandaloneScroll {
		t.Fatalf("standalone ViewReference click BASE_P3: RefPara=%d RefManual=%v RefScroll=%d, want 3/true/%d",
			mRef.State().RefParaIdx, mRef.State().RefManualScroll, mRef.State().RefScrollOffset, wantStandaloneScroll)
	}
	mRef.Update(tea.MouseClickMsg{X: srX, Y: srY - 1, Button: tea.MouseLeft})
	if mRef.State().RefParaIdx != 3 || mRef.State().RefScrollOffset != wantStandaloneScroll {
		t.Fatalf("standalone ViewReference blank separator click: RefPara=%d RefScroll=%d, want 3/%d",
			mRef.State().RefParaIdx, mRef.State().RefScrollOffset, wantStandaloneScroll)
	}

	// 6. Single-pane Manuscript with Spine open: clicking visible prose right of spine selects paragraph without jump.
	mSpine := NewModel(snap, Options{
		View:   ViewManuscript,
		Width:  130,
		Height: 24,
	})
	mSpine.state.SpineOpen = true
	mSpine.scrollLine(4)
	spineFrame := RenderFrame(mSpine.snap, mSpine.State())
	spX, spY, ok := findMarkerPosInFrame(spineFrame, "LIVE_P3", resolveSpineWidth(130)+proseGutterWidth, 130)
	if !ok {
		t.Fatalf("expected LIVE_P3 visible alongside Spine:\n%s", ansi.Strip(spineFrame))
	}
	mSpine.Update(tea.MouseClickMsg{X: spX, Y: spY, Button: tea.MouseLeft})
	if mSpine.State().ParaIdx != 3 || mSpine.State().ScrollOffset != 4 || !mSpine.State().ManualScroll {
		t.Fatalf("spine-open click LIVE_P3: ParaIdx=%d ScrollOffset=%d Manual=%v, want 3/4/true",
			mSpine.State().ParaIdx, mSpine.State().ScrollOffset, mSpine.State().ManualScroll)
	}

	// 7. Non-prose clicks (Split Right header relY==0, Reference subheader relY==1 in both Split and standalone)
	// do not crash or jump scroll, and single-pane click during paused Split still aligns RefParaIdx.
	_, _, _, _, splitTopChrome, _ := computeInnerHeight(mSplit.snap, mSplit.State())
	splitBodyY := countLines(splitTopChrome)
	mSplit.state.FocusPane = PaneLeft
	beforeSplitPara := mSplit.State().ParaIdx
	beforeSplitRightScroll := mSplit.State().ScrollOffset
	beforeSplitRefPara := mSplit.State().RefParaIdx
	beforeSplitRefScroll := mSplit.State().RefScrollOffset

	// Click Split Right header (relY == 0): focuses PaneRight without changing ParaIdx or jumping scroll.
	mSplit.Update(tea.MouseClickMsg{X: leftW + splitGutterWidth + 2, Y: splitBodyY, Button: tea.MouseLeft})
	if mSplit.State().FocusPane != PaneRight ||
		mSplit.State().ParaIdx != beforeSplitPara ||
		mSplit.State().ScrollOffset != beforeSplitRightScroll {
		t.Fatalf("split right header click: Focus=%v ParaIdx=%d Scroll=%d, want PaneRight/%d/%d",
			mSplit.State().FocusPane, mSplit.State().ParaIdx, mSplit.State().ScrollOffset,
			beforeSplitPara, beforeSplitRightScroll)
	}

	// Click Split Left Reference subheader (relY == 1): focuses PaneLeft without changing RefParaIdx or jumping scroll.
	mSplit.Update(tea.MouseClickMsg{X: 2, Y: splitBodyY + 1, Button: tea.MouseLeft})
	if mSplit.State().FocusPane != PaneLeft ||
		mSplit.State().RefParaIdx != beforeSplitRefPara ||
		mSplit.State().RefScrollOffset != beforeSplitRefScroll ||
		mSplit.State().ScrollOffset != beforeSplitRightScroll {
		t.Fatalf("split left subheader click: Focus=%v RefPara=%d RefScroll=%d RightScroll=%d, want PaneLeft/%d/%d/%d",
			mSplit.State().FocusPane, mSplit.State().RefParaIdx, mSplit.State().RefScrollOffset,
			mSplit.State().ScrollOffset, beforeSplitRefPara, beforeSplitRefScroll, beforeSplitRightScroll)
	}

	// Click standalone ViewReference subheader (relY == 1): no crash, RefParaIdx and RefScrollOffset unchanged.
	_, _, _, _, refTopChrome, _ := computeInnerHeight(mRef.snap, mRef.State())
	refBodyY := countLines(refTopChrome)
	mRef.Update(tea.MouseClickMsg{X: 2, Y: refBodyY + 1, Button: tea.MouseLeft})
	if mRef.State().RefParaIdx != 3 || mRef.State().RefScrollOffset != wantStandaloneScroll {
		t.Fatalf("standalone ViewReference subheader click: RefPara=%d RefScroll=%d, want 3/%d",
			mRef.State().RefParaIdx, mRef.State().RefScrollOffset, wantStandaloneScroll)
	}

	// Paused Split (narrow width < minSplitWidth): single-pane click still aligns RefParaIdx when auto-synced.
	mNarrowSplit := NewModel(snap, Options{
		View:    ViewManuscript,
		Compare: "auto",
		Width:   120,
		Height:  24,
	})
	mNarrowSplit.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	if !mNarrowSplit.State().SplitOpen || isSplitLayoutActive(mNarrowSplit.State(), mNarrowSplit.State().Width) {
		t.Fatalf("expected paused split at width 80, got SplitOpen=%v active=%v",
			mNarrowSplit.State().SplitOpen, isSplitLayoutActive(mNarrowSplit.State(), mNarrowSplit.State().Width))
	}
	mNarrowSplit.scrollLine(4)
	narrowFrame := RenderFrame(mNarrowSplit.snap, mNarrowSplit.State())
	npX, npY, ok := findMarkerPosInFrame(narrowFrame, "LIVE_P2", 0, 80)
	if !ok {
		t.Fatalf("expected LIVE_P2 visible in narrow paused-split frame:\n%s", ansi.Strip(narrowFrame))
	}
	mNarrowSplit.Update(tea.MouseClickMsg{X: npX, Y: npY, Button: tea.MouseLeft})
	if mNarrowSplit.State().ParaIdx != 2 || mNarrowSplit.State().ScrollOffset != 4 ||
		mNarrowSplit.State().RefParaIdx != 2 {
		t.Fatalf("paused-split single-pane click LIVE_P2: ParaIdx=%d Scroll=%d RefParaIdx=%d, want 2/4/2",
			mNarrowSplit.State().ParaIdx, mNarrowSplit.State().ScrollOffset, mNarrowSplit.State().RefParaIdx)
	}
}

func writeStudioAssetPNG(t *testing.T, dir, name string, w, h int) string {
	t.Helper()
	p := filepath.Join(dir, name)
	f, err := os.Create(p)
	if err != nil {
		t.Fatalf("create test PNG %s: %v", name, err)
	}
	if err := png.Encode(f, makeTestRGBA(w, h)); err != nil {
		_ = f.Close()
		t.Fatalf("encode test PNG %s: %v", name, err)
	}
	if err := f.Close(); err != nil {
		t.Fatalf("close test PNG %s: %v", name, err)
	}
	return p
}

func collectCmdMsgs(cmd tea.Cmd) []tea.Msg {
	if cmd == nil {
		return nil
	}
	msg := cmd()
	if msg == nil {
		return nil
	}
	rv := reflect.ValueOf(msg)
	if rv.Kind() == reflect.Slice && rv.Type().Elem() == reflect.TypeFor[tea.Cmd]() {
		var out []tea.Msg
		for i := range rv.Len() {
			sub, ok := reflect.TypeAssert[tea.Cmd](rv.Index(i))
			if ok && sub != nil {
				out = append(out, collectCmdMsgs(sub)...)
			}
		}
		return out
	}
	return []tea.Msg{msg}
}

func TestInlineAssetsAndLightboxPreviewLifecycle(t *testing.T) {
	t.Parallel()

	proj := initRewriteTestProject(t)
	g, err := bible.LoadGraph(proj)
	if err != nil {
		g = &bible.Graph{Notes: map[string]core.Note{}}
	}
	clara, err := bible.UpsertNote(proj, g, core.Note{
		ID:    "char-clara",
		Type:  core.NoteTypeCharacter,
		Title: "Clara Voss",
		Body:  "Clockmaker's apprentice with oil-stained sleeves.",
	})
	if err != nil {
		t.Fatalf("UpsertNote Clara: %v", err)
	}

	snap0, err := BuildDataSnapshot(proj, false)
	if err != nil {
		t.Fatalf("BuildDataSnapshot initial: %v", err)
	}
	if len(snap0.Scenes) == 0 {
		t.Fatal("expected at least one scene in test project")
	}
	sceneID := snap0.Scenes[0].Scene.ID

	imgDir := t.TempDir()
	portraitSrc := writeStudioAssetPNG(t, imgDir, "clara-portrait.png", 64, 48)
	sheetSrc := writeStudioAssetPNG(t, imgDir, "clara-sheet.png", 48, 48)
	sceneSrc := writeStudioAssetPNG(t, imgDir, "station-fog.png", 80, 40)

	portraitMeta, err := assets.LinkAsset(
		proj, portraitSrc, clara.ID, core.AssetSlotPortrait,
		"Warm lantern-lit portrait of Clara Voss", "Approved cover portrait", nil, true,
	)
	if err != nil {
		t.Fatalf("LinkAsset portrait: %v", err)
	}
	sheetMeta, err := assets.LinkAsset(
		proj, sheetSrc, clara.ID, core.AssetSlotTurnaround,
		"Full-length turnaround reference", "", nil, true,
	)
	if err != nil {
		t.Fatalf("LinkAsset sheet: %v", err)
	}
	sceneMeta, err := assets.LinkAsset(
		proj, sceneSrc, sceneID, core.AssetSlotSceneIllustration,
		"Misty brass station platform at dusk", "", nil, true,
	)
	if err != nil {
		t.Fatalf("LinkAsset scene: %v", err)
	}

	reopened, err := storage.OpenProject(proj.Root)
	if err != nil {
		t.Fatalf("OpenProject: %v", err)
	}
	snap, err := BuildDataSnapshot(reopened, false)
	if err != nil {
		t.Fatalf("BuildDataSnapshot: %v", err)
	}

	// 1. ViewBible renders Assets (2), slot badges, filenames, and inline half-block thumbnail
	// in interactive ImageModeHalfBlock mode — and metadata-only with NO ▀ in --once / ImageModeOff.
	mHalf := NewModel(snap, Options{
		View:         ViewBible,
		Note:         clara.ID,
		Interactive:  true,
		ImagePreview: "halfblock",
		Width:        120,
		Height:       42,
	})
	frameHalf := RenderFrame(mHalf.snap, mHalf.State())
	plainHalf := ansi.Strip(frameHalf)
	for _, want := range []string{
		"Assets (2)",
		"[portrait]",
		portraitMeta.FileName + " · 64×48",
		sheetMeta.FileName,
	} {
		if !strings.Contains(plainHalf, want) {
			t.Errorf("ViewBible halfblock frame missing %q\n%s", want, plainHalf)
		}
	}
	if !strings.ContainsRune(frameHalf, '\u2580') {
		t.Errorf("ViewBible halfblock frame missing inline half-block pixels (▀)")
	}

	mOff := NewModel(snap, Options{
		View:        ViewBible,
		Note:        clara.ID,
		Interactive: false,
		Width:       120,
		Height:      42,
	})
	frameOff := RenderFrame(mOff.snap, mOff.State())
	plainOff := ansi.Strip(frameOff)
	for _, want := range []string{"Assets (2)", "[portrait]", portraitMeta.FileName} {
		if !strings.Contains(plainOff, want) {
			t.Errorf("ViewBible --once/off frame missing metadata %q\n%s", want, plainOff)
		}
	}
	if strings.ContainsRune(frameOff, '\u2580') {
		t.Errorf("ViewBible --once/off frame must NOT contain half-block pixels (▀)")
	}

	// 2. Reference 3·Context renders ASSETS · THIS SCENE (1) with scene illustration filename.
	mRef := NewModel(snap, Options{
		View:        ViewReference,
		Interactive: true,
		Width:       120,
		Height:      36,
	})
	mRef.Update(tea.KeyPressMsg{Code: '3', Text: "3"})
	refFrame := ansi.Strip(RenderFrame(mRef.snap, mRef.State()))
	for _, want := range []string{"ASSETS · THIS SCENE (1)", sceneMeta.FileName} {
		if !strings.Contains(refFrame, want) {
			t.Errorf("Reference 3·Context missing %q\n%s", want, refFrame)
		}
	}

	// 3. ViewOutline scene detail panel renders ASSETS (1) with scene illustration filename.
	mOut := NewModel(snap, Options{
		View:        ViewOutline,
		Interactive: true,
		Width:       120,
		Height:      36,
	})
	outFrame := ansi.Strip(RenderFrame(mOut.snap, mOut.State()))
	for _, want := range []string{"ASSETS (1)", sceneMeta.FileName} {
		if !strings.Contains(outFrame, want) {
			t.Errorf("ViewOutline dossier missing %q\n%s", want, outFrame)
		}
	}

	// 4. Pressing 'p' in ViewBible opens Lightbox overlay with full metadata and preview.
	noteIdxBefore := mHalf.State().NoteIdx
	mHalf.Update(tea.KeyPressMsg{Code: 'p', Text: "p"})
	if !mHalf.State().AssetPreviewOpen {
		t.Fatal("expected pressing 'p' in ViewBible to open Lightbox (AssetPreviewOpen == true)")
	}
	lbFrame := RenderFrame(mHalf.snap, mHalf.State())
	assertFrameBounds(t, lbFrame, 120, 42)

	// Verify narrow (40×14) and ultra-wide (240×60) terminal bounds for Lightbox.
	narrowState := mHalf.State()
	narrowState.Width, narrowState.Height = 40, 14
	assertFrameBounds(t, RenderFrame(mHalf.snap, narrowState), 40, 14)

	wideState := mHalf.State()
	wideState.Width, wideState.Height = 240, 60
	assertFrameBounds(t, RenderFrame(mHalf.snap, wideState), 240, 60)
	lbPlain := ansi.Strip(lbFrame)
	for _, want := range []string{
		"✦ ASSET PREVIEW",
		"[1/2]",
		portraitMeta.FileName,
		"64×48",
		"Warm lantern-lit portrait",
		"←/→: Cycle • o/Enter: Open Externally • Esc/q: Close",
	} {
		if !strings.Contains(lbPlain, want) {
			t.Errorf("Lightbox frame missing %q\n%s", want, lbPlain)
		}
	}
	if !strings.ContainsRune(lbFrame, '\u2580') {
		t.Errorf("Lightbox halfblock frame missing image preview pixels (▀)")
	}

	// 5. Right cycles to [2/2], Left cycles back to [1/2], Esc closes preserving ViewBible & NoteIdx.
	mHalf.Update(tea.KeyPressMsg{Code: tea.KeyRight})
	lbPlain2 := ansi.Strip(RenderFrame(mHalf.snap, mHalf.State()))
	if !strings.Contains(lbPlain2, "[2/2]") || !strings.Contains(lbPlain2, sheetMeta.FileName) {
		t.Errorf("expected Right to cycle to [2/2] %s\n%s", sheetMeta.FileName, lbPlain2)
	}
	mHalf.Update(tea.KeyPressMsg{Code: tea.KeyLeft})
	lbPlainBack := ansi.Strip(RenderFrame(mHalf.snap, mHalf.State()))
	if !strings.Contains(lbPlainBack, "[1/2]") || !strings.Contains(lbPlainBack, portraitMeta.FileName) {
		t.Errorf("expected Left to cycle back to [1/2] %s\n%s", portraitMeta.FileName, lbPlainBack)
	}
	mHalf.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	if mHalf.State().AssetPreviewOpen {
		t.Fatal("expected Esc to close Lightbox")
	}
	if mHalf.State().View != ViewBible || mHalf.State().NoteIdx != noteIdxBefore {
		t.Fatalf("expected Esc to preserve ViewBible & NoteIdx=%d, got view=%v noteIdx=%d",
			noteIdxBefore, mHalf.State().View, mHalf.State().NoteIdx)
	}

	// 6. Quitting in ImageModeKitty after transmitting an image emits tea.Raw with d=A and tea.QuitMsg.
	mKitty := NewModel(snap, Options{
		View:         ViewBible,
		Note:         clara.ID,
		Interactive:  true,
		ImagePreview: "kitty",
		Width:        120,
		Height:       42,
	})
	_, openCmd := mKitty.Update(tea.KeyPressMsg{Code: 'p', Text: "p"})
	if openCmd == nil && !mKitty.media.transmittedKitty {
		t.Fatal("expected Kitty preview to transmit image")
	}
	mKitty.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	_, quitCmd := mKitty.Update(tea.KeyPressMsg{Code: 'q', Text: "q"})
	if quitCmd == nil {
		t.Fatal("expected quit command in Kitty mode")
	}
	msgs := collectCmdMsgs(quitCmd)
	var sawDeleteAll, sawQuit bool
	for _, msg := range msgs {
		switch v := msg.(type) {
		case tea.RawMsg:
			if strings.Contains(fmt.Sprint(v.Msg), "d=A") {
				sawDeleteAll = true
			}
		case tea.QuitMsg:
			sawQuit = true
		}
	}
	if !sawDeleteAll {
		t.Errorf("expected Kitty quit command sequence to emit tea.Raw with d=A, got msgs=%#v", msgs)
	}
	if !sawQuit {
		t.Errorf("expected Kitty quit command sequence to emit tea.QuitMsg, got msgs=%#v", msgs)
	}
}

func TestAssetMouseClicksAndLightboxDismiss(t *testing.T) {
	t.Parallel()

	proj := initRewriteTestProject(t)
	g, err := bible.LoadGraph(proj)
	if err != nil {
		g = &bible.Graph{Notes: map[string]core.Note{}}
	}
	clara, err := bible.UpsertNote(proj, g, core.Note{
		ID:    "char-clara",
		Type:  core.NoteTypeCharacter,
		Title: "Clara Voss",
		Body:  "Clockmaker's apprentice with oil-stained sleeves.",
	})
	if err != nil {
		t.Fatalf("UpsertNote Clara: %v", err)
	}

	imgDir := t.TempDir()
	portraitSrc := writeStudioAssetPNG(t, imgDir, "clara-portrait.png", 64, 48)
	sheetSrc := writeStudioAssetPNG(t, imgDir, "clara-sheet.png", 36, 72)

	if _, err := assets.LinkAsset(
		proj, portraitSrc, clara.ID, core.AssetSlotPortrait,
		"Warm lantern-lit portrait", "", nil, true,
	); err != nil {
		t.Fatalf("LinkAsset portrait: %v", err)
	}
	if _, err := assets.LinkAsset(
		proj, sheetSrc, clara.ID, core.AssetSlotTurnaround,
		"Tall turnaround reference", "", nil, true,
	); err != nil {
		t.Fatalf("LinkAsset sheet: %v", err)
	}

	reopened, err := storage.OpenProject(proj.Root)
	if err != nil {
		t.Fatalf("OpenProject: %v", err)
	}
	snap, err := BuildDataSnapshot(reopened, false)
	if err != nil {
		t.Fatalf("BuildDataSnapshot: %v", err)
	}

	m := NewModel(snap, Options{
		View:         ViewBible,
		Note:         clara.ID,
		Interactive:  true,
		ImagePreview: "halfblock",
		Width:        120,
		Height:       42,
	})

	pal, width, colWidth, innerHeight, topChrome, _ := computeInnerHeight(m.snap, m.state)
	bodyY := countLines(topChrome)
	spanW := wideSurfaceWidth(width, colWidth, m.state.CustomWidthSet)
	leftPad := centeredSpanLeftPad(width, spanW)
	listW := resolveBibleListWidth(spanW)
	rightStart := leftPad + listW + proseGutterWidth

	filtered := m.snap.FilterNoteIndices(m.state.BibleFilter)
	activeNote, hasActive, vpColW, maxCardLines := resolveBibleViewportMetrics(
		pal, m.snap, m.state, filtered, width, colWidth, innerHeight,
	)
	if !hasActive {
		t.Fatal("expected active Bible note")
	}
	vp, _, _ := buildBibleViewport(pal, m.snap, m.state, activeNote, vpColW, maxCardLines)
	contentW := max(minProseWidth-cardBorderPad-scrollbarGutter, vpColW-proseGutterWidth-cardBorderPad-scrollbarGutter)
	formLines := buildBibleFormLines(pal, m.snap, m.state, activeNote, contentW)

	assetsHdrIdx := -1
	for i, l := range formLines {
		if strings.HasPrefix(ansi.Strip(l), "Assets (") {
			assetsHdrIdx = i
			break
		}
	}
	if assetsHdrIdx < 0 {
		t.Fatalf("expected 'Assets (' header in Bible form lines")
	}

	assetClickX := rightStart + 2
	assetRow1Y := bodyY + panelPadTopRows + (assetsHdrIdx + 2 - vp.YOffset())
	thumbBefore := m.State().InlineThumbView
	if thumbBefore == "" {
		t.Fatal("expected initial inline half-block thumbnail for asset 0")
	}

	// 1. First click on asset row 1 selects asset 1 without opening Lightbox and updates inline thumbnail.
	m.Update(tea.MouseClickMsg{X: assetClickX, Y: assetRow1Y, Button: tea.MouseLeft})
	if m.State().AssetIdx != 1 {
		t.Fatalf("after first click on asset row 1: AssetIdx = %d, want 1", m.State().AssetIdx)
	}
	if m.State().AssetPreviewOpen {
		t.Fatal("after first click on asset row 1: expected AssetPreviewOpen == false")
	}
	if m.State().InlineThumbView == "" || m.State().InlineThumbView == thumbBefore {
		t.Fatal("after first click on asset row 1: expected InlineThumbView to update for asset 1")
	}

	// 2. Second click on already-selected asset row 1 opens Lightbox.
	m.Update(tea.MouseClickMsg{X: assetClickX, Y: assetRow1Y, Button: tea.MouseLeft})
	if !m.State().AssetPreviewOpen {
		t.Fatal("after second click on asset row 1: expected AssetPreviewOpen == true")
	}
	if m.State().AssetIdx != 1 {
		t.Fatalf("after second click on asset row 1: AssetIdx = %d, want 1", m.State().AssetIdx)
	}

	// 3. Mouse wheel down inside Lightbox cycles to next asset (0); wheel up cycles back (1).
	_, lbWidth, _, lbInnerHeight, lbTopChrome, _ := computeInnerHeight(m.snap, m.state)
	lbBodyY := countLines(lbTopChrome)
	cardX, cardY, cardW, cardH := computeLightboxBounds(lbWidth, lbInnerHeight)
	insideX := cardX + cardW/2
	insideY := lbBodyY + cardY + cardH/2

	m.Update(tea.MouseWheelMsg{X: insideX, Y: insideY, Button: tea.MouseWheelDown})
	if !m.State().AssetPreviewOpen || m.State().AssetIdx != 0 {
		t.Fatalf("after Lightbox wheel down: open=%v idx=%d, want open=true idx=0",
			m.State().AssetPreviewOpen, m.State().AssetIdx)
	}
	m.Update(tea.MouseWheelMsg{X: insideX, Y: insideY, Button: tea.MouseWheelUp})
	if !m.State().AssetPreviewOpen || m.State().AssetIdx != 1 {
		t.Fatalf("after Lightbox wheel up: open=%v idx=%d, want open=true idx=1",
			m.State().AssetPreviewOpen, m.State().AssetIdx)
	}

	// 4. Left-clicking inside the Lightbox card keeps it open; right-click outside does not dismiss or switch views.
	m.Update(tea.MouseClickMsg{X: insideX, Y: insideY, Button: tea.MouseLeft})
	if !m.State().AssetPreviewOpen {
		t.Fatal("after left-clicking inside Lightbox card: expected AssetPreviewOpen == true")
	}
	tabSpans, _, _ := topBarInteractiveBounds(pal, proj.Manifest.Title, m.snap, m.state, lbWidth)
	topBarTabX := tabSpans[0].start
	m.Update(tea.MouseClickMsg{X: topBarTabX, Y: 0, Button: tea.MouseRight})
	if !m.State().AssetPreviewOpen || m.State().View != ViewBible {
		t.Fatalf("right-click outside Lightbox must not dismiss or switch views: open=%v view=%v",
			m.State().AssetPreviewOpen, m.State().View)
	}

	// 5. Left-clicking outside the Lightbox card on the top bar area dismisses Lightbox
	// without switching views or toggling top-bar controls.
	m.Update(tea.MouseClickMsg{X: topBarTabX, Y: 0, Button: tea.MouseLeft})
	if m.State().AssetPreviewOpen {
		t.Fatal("after clicking top bar outside Lightbox: expected AssetPreviewOpen == false")
	}
	if m.State().View != ViewBible {
		t.Fatalf("clicking top bar while Lightbox open must not switch views: got View=%v, want ViewBible",
			m.State().View)
	}

	// 6. Reopen Lightbox and click outside card in the body margin -> closes Lightbox.
	m.Update(tea.KeyPressMsg{Code: 'p', Text: "p"})
	if !m.State().AssetPreviewOpen {
		t.Fatal("expected 'p' to reopen Lightbox")
	}
	m.Update(tea.MouseClickMsg{X: 0, Y: lbBodyY, Button: tea.MouseLeft})
	if m.State().AssetPreviewOpen {
		t.Fatal("after clicking body margin outside Lightbox: expected AssetPreviewOpen == false")
	}
	if m.State().View != ViewBible {
		t.Fatalf("expected ViewBible to remain active, got %v", m.State().View)
	}
}

func TestRenderReferencePaneLoFiFilters(t *testing.T) {
	t.Parallel()

	pal := newPalette(100, core.StudioThemeConfig{})
	baseScene := makeTestScene("ch-1", 1, 1, "Arrival", []string{
		`Clara walked quietly past Blackwood Station onto the narrow, bitter platform. "Stay close."`,
		"The iron lantern was bright in the cold wind.",
		`"We leave at dawn," Clara answered bitterly.`,
	})
	livePlain := "Clara crossed the platform and said, \"Stay close.\"\n\n" +
		"The lantern burned steady.\n\n" +
		"\"We leave at dawn,\" Clara whispered."

	g := &bible.Graph{
		Notes: map[string]core.Note{
			"char-clara": {
				ID:    "char-clara",
				Type:  core.NoteTypeCharacter,
				Title: "Clara",
			},
			"loc-station": {
				ID:    "loc-station",
				Type:  core.NoteTypeLocation,
				Title: "Blackwood Station",
			},
		},
	}
	mentionsByPara := resolveBaselineMentions(g, nil, baseScene.Paragraphs)

	sv := SceneViewData{
		ChapterID:  "ch-1",
		ChapterNum: 1,
		Scene:      baseScene,
	}
	snap := &DataSnapshot{Scenes: []SceneViewData{sv}}
	resolved := ResolvedBaseline{
		Mode:         BaselineSnapshot,
		Label:        "snap: 20261201 (draft1)",
		SnapshotName: "20261201T100000Z-draft1-1-30-abcd",
		Scene:        baseScene,
		HasScene:     true,
	}

	const (
		paneW = 84
		paneH = 22
	)

	t.Run("blur filter", func(t *testing.T) {
		t.Parallel()
		opts := RefPaneRenderOpts{
			Tab:            RefTabProse,
			Resolved:       resolved,
			LivePlain:      livePlain,
			AutoSync:       true,
			Layers:         DefaultLayers(),
			MentionsByPara: mentionsByPara,
			Focused:        true,
			SceneIdx:       0,
			Filter:         RefFilterBlur,
		}
		out, _, avail, spans := renderReferencePane(pal, snap, opts, paneW, paneH)
		assertPaneGeometry(t, out, paneW, paneH, avail)
		if len(spans) != len(baseScene.Paragraphs) {
			t.Fatalf("len(spans) = %d, want %d", len(spans), len(baseScene.Paragraphs))
		}
		lines := strings.Split(out, "\n")
		subPlain := ansi.Strip(lines[1])
		if !strings.Contains(subPlain, "[BLUR]") {
			t.Fatalf("subheader missing [BLUR]: %q", subPlain)
		}
		bodyPlain := ansi.Strip(strings.Join(lines[2:], "\n"))
		for _, want := range []string{
			"Clara", "Blackwood Station", `"Stay close."`, `"We leave at dawn,"`,
			"walked", "platform", "lantern", "was bright", "·",
		} {
			if !strings.Contains(bodyPlain, want) {
				t.Fatalf("blur body missing %q in:\n%s", want, bodyPlain)
			}
		}
		for _, forbidden := range []string{"quietly", "narrow", "bitter", "cold", "bitterly"} {
			if strings.Contains(bodyPlain, forbidden) {
				t.Fatalf("blur body should mask modifier %q:\n%s", forbidden, bodyPlain)
			}
		}
	})

	t.Run("masked filter", func(t *testing.T) {
		t.Parallel()
		opts := RefPaneRenderOpts{
			Tab:            RefTabProse,
			Resolved:       resolved,
			LivePlain:      livePlain,
			AutoSync:       true,
			Layers:         DefaultLayers(),
			MentionsByPara: mentionsByPara,
			Focused:        true,
			SceneIdx:       0,
			Filter:         RefFilterMasked,
		}
		out, _, avail, spans := renderReferencePane(pal, snap, opts, paneW, paneH)
		assertPaneGeometry(t, out, paneW, paneH, avail)
		if len(spans) != len(baseScene.Paragraphs) {
			t.Fatalf("len(spans) = %d, want %d", len(spans), len(baseScene.Paragraphs))
		}
		lines := strings.Split(out, "\n")
		subPlain := ansi.Strip(lines[1])
		if !strings.Contains(subPlain, "[MASKED]") {
			t.Fatalf("subheader missing [MASKED]: %q", subPlain)
		}
		bodyPlain := ansi.Strip(strings.Join(lines[2:], "\n"))
		for _, want := range []string{
			"[~]", "Clara", "Blackwood Station", `"Stay close."`, `"We leave at dawn,"`,
			"walked", "platform", "was bright",
		} {
			if !strings.Contains(bodyPlain, want) {
				t.Fatalf("masked body missing %q in:\n%s", want, bodyPlain)
			}
		}
		for _, forbidden := range []string{"quietly", "narrow", "bitter", "cold", "bitterly"} {
			if strings.Contains(bodyPlain, forbidden) {
				t.Fatalf("masked body should collapse modifier %q:\n%s", forbidden, bodyPlain)
			}
		}
	})

	t.Run("diff enabled with masked filter suspends inline diff but keeps subheader stats", func(t *testing.T) {
		t.Parallel()
		opts := RefPaneRenderOpts{
			Tab:            RefTabProse,
			Resolved:       resolved,
			LivePlain:      livePlain,
			DiffEnabled:    true,
			AutoSync:       true,
			Layers:         DefaultLayers(),
			MentionsByPara: mentionsByPara,
			Focused:        true,
			SceneIdx:       0,
			Filter:         RefFilterMasked,
		}
		out, _, avail, spans := renderReferencePane(pal, snap, opts, paneW, paneH)
		assertPaneGeometry(t, out, paneW, paneH, avail)
		if len(spans) != len(baseScene.Paragraphs) {
			t.Fatalf("len(spans) = %d, want %d", len(spans), len(baseScene.Paragraphs))
		}
		lines := strings.Split(out, "\n")
		subPlain := ansi.Strip(lines[1])
		for _, want := range []string{"→", "[MASKED]", "[DIFF]", "[SYNC]"} {
			if !strings.Contains(subPlain, want) {
				t.Fatalf("subheader missing %q: %q", want, subPlain)
			}
		}
		bodyRaw := strings.Join(lines[2:], "\n")
		hasStrike := strings.Contains(bodyRaw, ";9m") ||
			strings.Contains(bodyRaw, "\x1b[9;") ||
			strings.Contains(bodyRaw, ";9;")
		if hasStrike {
			t.Fatalf("filtered body must suspend inline diff strikethrough")
		}
		bodyPlain := ansi.Strip(bodyRaw)
		if !strings.Contains(bodyPlain, "[~]") {
			t.Fatalf("expected masked body with [~], got:\n%s", bodyPlain)
		}
		if strings.Contains(bodyPlain, "quietly") || strings.Contains(bodyPlain, "cold") {
			t.Fatalf("expected filtered masked body instead of raw baseline diff:\n%s", bodyPlain)
		}
	})

	t.Run("beats filter emits bullets and preserves 1:1 paraLineSpan across multi-line paragraphs", func(t *testing.T) {
		t.Parallel()
		opts := RefPaneRenderOpts{
			Tab:            RefTabProse,
			Resolved:       resolved,
			LivePlain:      livePlain,
			AutoSync:       true,
			Layers:         DefaultLayers(),
			MentionsByPara: mentionsByPara,
			Focused:        true,
			SceneIdx:       0,
			Filter:         RefFilterBeats,
		}
		out, _, avail, spans := renderReferencePane(pal, snap, opts, paneW, paneH)
		assertPaneGeometry(t, out, paneW, paneH, avail)
		if len(spans) != len(baseScene.Paragraphs) {
			t.Fatalf("len(spans) = %d, want %d", len(spans), len(baseScene.Paragraphs))
		}
		if spans[0].EndLine-spans[0].StartLine < 2 {
			t.Fatalf("expected multi-bullet paragraph 0 to span >=2 lines, got %+v", spans[0])
		}
		for i, sp := range spans {
			if sp.ParaIdx != i || sp.EndLine <= sp.StartLine {
				t.Fatalf("invalid beats span[%d]: %+v", i, sp)
			}
			if i > 0 && sp.StartLine <= spans[i-1].EndLine {
				t.Fatalf("beats spans not strictly separated: %+v", spans)
			}
		}
		lines := strings.Split(out, "\n")
		subPlain := ansi.Strip(lines[1])
		if !strings.Contains(subPlain, "[BEATS]") {
			t.Fatalf("subheader missing [BEATS]: %q", subPlain)
		}
		bodyPlain := ansi.Strip(strings.Join(lines[2:], "\n"))
		for _, want := range []string{
			"• ", "Clara", "Blackwood Station", `"Stay close."`, `"We leave at dawn,"`,
			"— Clara answered", "was bright",
		} {
			if !strings.Contains(bodyPlain, want) {
				t.Fatalf("beats body missing %q in:\n%s", want, bodyPlain)
			}
		}
		for _, forbidden := range []string{"quietly", "narrow", "bitter", "cold", "bitterly"} {
			if strings.Contains(bodyPlain, forbidden) {
				t.Fatalf("beats body should strip modifier %q:\n%s", forbidden, bodyPlain)
			}
		}
	})
}

func TestStudioRefFilterKeybindCommandAndPersistence(t *testing.T) {
	t.Parallel()

	proj := initRewriteTestProject(t)
	ch1 := proj.Manifest.ChapterOrder[0]
	if _, err := proj.SaveChapter(ch1, []core.Scene{
		makeTestScene(ch1, 1, 1, "Arrival", []string{
			`Clara stepped quietly onto the cold platform. "Stay close."`,
			"The lantern was bright in the bitter gale.",
		}),
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := snapshot.CreateSnapshot(proj, "draft1"); err != nil {
		t.Fatal(err)
	}
	snap, err := BuildDataSnapshot(proj, false)
	if err != nil {
		t.Fatal(err)
	}

	m := NewModel(snap, Options{
		View:    ViewManuscript,
		Compare: "auto",
		Width:   130,
		Height:  36,
	})
	if m.State().RefFilter != RefFilterFull {
		t.Fatalf("initial RefFilter = %q, want %q", m.State().RefFilter, RefFilterFull)
	}

	sendLeaderRF := func(mod *Model) {
		mod.Update(tea.KeyPressMsg{Code: tea.KeySpace})
		mod.Update(tea.KeyPressMsg{Code: 'r', Text: "r"})
		mod.Update(tea.KeyPressMsg{Code: 'f', Text: "f"})
	}

	// 1. <leader> r f cycles Full -> Blur -> Masked -> Beats -> Full and persists to .novel/studio-state.json.
	wantCycle := []RefFilter{RefFilterBlur, RefFilterMasked, RefFilterBeats, RefFilterFull}
	for _, want := range wantCycle {
		sendLeaderRF(m)
		if got := m.State().RefFilter; got != want {
			t.Fatalf("after <leader> r f: RefFilter = %q, want %q", got, want)
		}
		persisted, ok, loadErr := LoadState(proj.Root)
		if loadErr != nil || !ok {
			t.Fatalf("LoadState after cycling to %q: ok=%v err=%v", want, ok, loadErr)
		}
		if persisted.RefFilter != want {
			t.Fatalf("persisted RefFilter = %q, want %q", persisted.RefFilter, want)
		}
	}

	// 2. :filter masked sets RefFilterMasked and populates RefFiltered; :filter invalid errors without changing it.
	if _, ok := m.applyJumpQuery(":filter masked"); !ok {
		t.Fatal("expected :filter masked to be handled")
	}
	if m.State().RefFilter != RefFilterMasked {
		t.Fatalf("after :filter masked: RefFilter = %q, want %q", m.State().RefFilter, RefFilterMasked)
	}
	if len(m.State().RefFiltered) != 2 {
		t.Fatalf("after :filter masked: len(RefFiltered) = %d, want 2", len(m.State().RefFiltered))
	}
	if _, ok := m.applyJumpQuery(":filter invalid"); !ok {
		t.Fatal("expected :filter invalid to be handled")
	}
	if m.State().RefFilter != RefFilterMasked {
		t.Fatalf("after :filter invalid: RefFilter changed to %q, want %q", m.State().RefFilter, RefFilterMasked)
	}
	if !strings.Contains(strings.ToLower(m.State().StatusBanner), "unknown") &&
		!strings.Contains(strings.ToLower(m.State().StatusBanner), "invalid") &&
		!strings.Contains(strings.ToLower(m.State().StatusBanner), "filter") {
		t.Fatalf("expected error status banner for :filter invalid, got %q", m.State().StatusBanner)
	}

	// 3. Entering :clean keeps the current RefFilter unchanged (sticky/manual).
	if _, ok := m.applyJumpQuery(":clean"); !ok {
		t.Fatal("expected :clean to be handled")
	}
	if m.State().EditMode != EditSceneClean {
		t.Fatalf("expected EditSceneClean after :clean, got %v", m.State().EditMode)
	}
	if m.State().RefFilter != RefFilterMasked {
		t.Fatalf("entering :clean altered RefFilter to %q, want %q", m.State().RefFilter, RefFilterMasked)
	}
	m.releaseEditLease()

	// 4. ApplyFocus updates a standalone ViewReference model's filter.
	mRef := NewModel(snap, Options{
		View:   ViewReference,
		Width:  100,
		Height: 32,
	})
	mRef.ApplyFocus(FocusState{RefFilter: RefFilterMasked}, false)
	if mRef.State().RefFilter != RefFilterMasked {
		t.Fatalf("after ApplyFocus(Masked): RefFilter = %q, want %q", mRef.State().RefFilter, RefFilterMasked)
	}
	if len(mRef.State().RefFiltered) != 2 {
		t.Fatalf("after ApplyFocus(Masked): len(RefFiltered) = %d, want 2", len(mRef.State().RefFiltered))
	}
	mRef.ApplyFocus(FocusState{RefFilter: RefFilterFull}, false)
	if mRef.State().RefFilter != RefFilterFull {
		t.Fatalf("after ApplyFocus(Full): RefFilter = %q, want %q", mRef.State().RefFilter, RefFilterFull)
	}
	if len(mRef.State().RefFiltered) != 0 {
		t.Fatalf("after ApplyFocus(Full): len(RefFiltered) = %d, want 0", len(mRef.State().RefFiltered))
	}

	// 5. Options{Filter: RefFilterBlur} sets initial filter without overwriting .novel/studio-state.json,
	//    and Options{Filter: ""} restores the persisted filter (masked) from .novel/studio-state.json.
	mOverride := NewModel(snap, Options{
		View:   ViewReference,
		Filter: RefFilterBlur,
		Width:  100,
		Height: 32,
	})
	if mOverride.State().RefFilter != RefFilterBlur {
		t.Fatalf("Options{Filter: Blur} RefFilter = %q, want %q", mOverride.State().RefFilter, RefFilterBlur)
	}
	persisted, ok, loadErr := LoadState(proj.Root)
	if loadErr != nil || !ok {
		t.Fatalf("LoadState after Options override: ok=%v err=%v", ok, loadErr)
	}
	if persisted.RefFilter != RefFilterMasked {
		t.Fatalf(
			"Options override overwrote persisted RefFilter to %q, want %q",
			persisted.RefFilter, RefFilterMasked,
		)
	}

	mRestored := NewModel(snap, Options{
		View:   ViewReference,
		Width:  100,
		Height: 32,
	})
	if mRestored.State().RefFilter != RefFilterMasked {
		t.Fatalf("restored RefFilter = %q, want %q", mRestored.State().RefFilter, RefFilterMasked)
	}
	if len(mRestored.State().RefFiltered) != 2 {
		t.Fatalf("restored len(RefFiltered) = %d, want 2", len(mRestored.State().RefFiltered))
	}
}
