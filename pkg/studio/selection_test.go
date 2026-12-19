package studio

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/darkliquid/novel/pkg/bible"
	"github.com/darkliquid/novel/pkg/core"
	"github.com/darkliquid/novel/pkg/storage"
)

func sendKeyRunes(m *Model, text string) tea.Cmd {
	var last tea.Cmd
	for _, r := range text {
		_, last = m.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
	return last
}

func makeRichTestScene(chID, title string, htmlParas []string) core.Scene {
	ps := make([]core.Paragraph, len(htmlParas))
	plains := make([]string, len(htmlParas))
	for i, h := range htmlParas {
		plain := strings.TrimSpace(storage.HTMLParaToMarkdown(h))
		plain = strings.ReplaceAll(plain, "**", "")
		plain = strings.ReplaceAll(plain, "*", "")
		ps[i] = core.Paragraph{
			Index:     i,
			HTML:      h,
			PlainText: plain,
		}
		plains[i] = plain
	}
	return core.Scene{
		ID:          chID + "#s1",
		ChapterID:   chID,
		ChapterNum:  1,
		SceneInChap: 1,
		GlobalNum:   1,
		Title:       title,
		Paragraphs:  ps,
		PlainText:   strings.Join(plains, "\n\n"),
	}
}

func TestNormalAndVisualCopyCutPasteAndDiskUndoRedo(t *testing.T) {
	t.Parallel()

	proj := initRewriteTestProject(t)
	chID := proj.Manifest.ChapterOrder[0]
	sc := makeRichTestScene(chID, "Ash & Gears", []string{
		"<p>Clara heard the <em>brass</em> bell chime.</p>",
		"<p>Marcus held the <strong>iron</strong> key.</p>",
		"<p>The lantern flickered in the fog.</p>",
	})
	if _, err := proj.SaveChapter(chID, []core.Scene{sc}); err != nil {
		t.Fatal(err)
	}

	g, err := bible.LoadGraph(proj)
	if err != nil {
		g = &bible.Graph{Notes: map[string]core.Note{}}
	}
	if _, err := bible.UpsertNote(proj, g, core.Note{
		Type:  core.NoteTypeCharacter,
		Title: "Clara Vance",
		Body:  "Watchmaker of the North Spire.",
	}); err != nil {
		t.Fatal(err)
	}

	snap, err := BuildDataSnapshot(proj, false)
	if err != nil {
		t.Fatal(err)
	}
	m := NewModel(snap, Options{View: ViewManuscript, Width: 120, Height: 30})
	cb := newMemoryClipboard()
	m.SetClipboard(cb)

	// 1. NORMAL y copies active paragraph as clean Markdown (*italic*, zero HTML).
	cmd := sendKeyRunes(m, "y")
	if cmd == nil {
		t.Fatal("expected OSC 52 SetClipboard cmd from y")
	}
	if cb.lastCopied != "Clara heard the *brass* bell chime." {
		t.Fatalf("y copied = %q, want %q", cb.lastCopied, "Clara heard the *brass* bell chime.")
	}
	if strings.ContainsAny(cb.lastCopied, "<>") {
		t.Fatalf("y copied raw HTML: %q", cb.lastCopied)
	}

	// 2. NORMAL Y copies full scene as clean Markdown.
	cmd = sendKeyRunes(m, "Y")
	if cmd == nil {
		t.Fatal("expected OSC 52 SetClipboard cmd from Y")
	}
	wantFull := "Clara heard the *brass* bell chime.\n\nMarcus held the **iron** key.\n\nThe lantern flickered in the fog."
	if cb.lastCopied != wantFull {
		t.Fatalf("Y copied = %q, want %q", cb.lastCopied, wantFull)
	}

	// 3. VISUAL V + j highlights selected range in RenderFrame.
	sendKeyRunes(m, "V")
	if !m.State().VisualActive || m.State().Mode != ModeVisual {
		t.Fatalf("expected VISUAL mode after V, got active=%v mode=%v", m.State().VisualActive, m.State().Mode)
	}
	sendKeyRunes(m, "j")
	start, end, ok := visualSelectionRange(m.State(), false, 3)
	if !ok || start != 0 || end != 1 {
		t.Fatalf("visualSelectionRange = (%d, %d, %v), want (0, 1, true)", start, end, ok)
	}
	visFrame := RenderFrame(m.snap, m.State())
	selBg := bgSGRSeq(DeriveThemeColors(m.State().Theme).BgSelected)
	if selBg == "" || !strings.Contains(visFrame, selBg) {
		t.Fatalf("expected VISUAL RenderFrame to contain BgSelected SGR %q", selBg)
	}

	// 4. VISUAL d cuts paragraphs 0..1, writes clean Markdown to clipboard, persists to disk, exits VISUAL.
	cmd = sendKeyRunes(m, "d")
	if cmd == nil {
		t.Fatal("expected SetClipboard cmd from VISUAL d")
	}
	if m.State().VisualActive || m.State().Mode != ModeNormal {
		t.Fatalf("expected NORMAL mode after VISUAL d, got active=%v mode=%v", m.State().VisualActive, m.State().Mode)
	}
	wantCut := "Clara heard the *brass* bell chime.\n\nMarcus held the **iron** key."
	if cb.lastCopied != wantCut {
		t.Fatalf("VISUAL d clipboard = %q, want %q", cb.lastCopied, wantCut)
	}
	if got := m.State().StatusBanner; got != "Cut 2 paragraph(s) (u to undo)" {
		t.Fatalf("StatusBanner = %q, want %q", got, "Cut 2 paragraph(s) (u to undo)")
	}
	if got := len(m.snap.Scenes[0].Scene.Paragraphs); got != 1 {
		t.Fatalf("remaining paragraphs = %d, want 1", got)
	}

	// 5. NORMAL p pastes below preserving <em> and <strong> HTML on disk.
	sendKeyRunes(m, "p")
	if got := len(m.snap.Scenes[0].Scene.Paragraphs); got != 3 {
		t.Fatalf("after p: paragraphs = %d, want 3", got)
	}
	if got := m.snap.Scenes[0].Scene.Paragraphs[1].HTML; !strings.Contains(got, "<em>brass</em>") {
		t.Fatalf("pasted ¶2 HTML = %q, want <em>brass</em>", got)
	}
	if got := m.snap.Scenes[0].Scene.Paragraphs[2].HTML; !strings.Contains(got, "<strong>iron</strong>") {
		t.Fatalf("pasted ¶3 HTML = %q, want <strong>iron</strong>", got)
	}

	// 6. NORMAL P pastes above active paragraph.
	cb.SetText("Inserted *above* line.")
	m.state.ParaIdx = 0
	sendKeyRunes(m, "P")
	if got := len(m.snap.Scenes[0].Scene.Paragraphs); got != 4 {
		t.Fatalf("after P: paragraphs = %d, want 4", got)
	}
	if got := m.snap.Scenes[0].Scene.Paragraphs[0].HTML; !strings.Contains(got, "<em>above</em>") {
		t.Fatalf("P pasted ¶1 HTML = %q, want <em>above</em>", got)
	}

	// 7. VISUAL V + j + p replaces selected range with clipboard.
	cb.SetText("Replaced **block**.")
	m.state.ParaIdx = 0
	sendKeyRunes(m, "V")
	sendKeyRunes(m, "j")
	sendKeyRunes(m, "p")
	if m.State().VisualActive {
		t.Fatal("expected VISUAL mode to exit after paste-replace")
	}
	if got := len(m.snap.Scenes[0].Scene.Paragraphs); got != 3 {
		t.Fatalf("after V+j+p: paragraphs = %d, want 3", got)
	}
	if got := m.snap.Scenes[0].Scene.Paragraphs[0].HTML; !strings.Contains(got, "<strong>block</strong>") {
		t.Fatalf("replaced ¶1 HTML = %q, want <strong>block</strong>", got)
	}

	// 8. NORMAL tea.PasteMsg pastes below active paragraph.
	m.state.ParaIdx = 0
	_, _ = m.Update(tea.PasteMsg{Content: "Bracketed *paste* paragraph."})
	if got := len(m.snap.Scenes[0].Scene.Paragraphs); got != 4 {
		t.Fatalf("after tea.PasteMsg: paragraphs = %d, want 4", got)
	}
	if got := m.snap.Scenes[0].Scene.Paragraphs[1].HTML; !strings.Contains(got, "<em>paste</em>") {
		t.Fatalf("bracketed pasted ¶2 HTML = %q, want <em>paste</em>", got)
	}

	// 9. u undoes and Ctrl+R redoes cleanly.
	sendKeyRunes(m, "u")
	if got := len(m.snap.Scenes[0].Scene.Paragraphs); got != 3 {
		t.Fatalf("after u: paragraphs = %d, want 3", got)
	}
	_, _ = m.Update(tea.KeyPressMsg{Code: 'r', Mod: tea.ModCtrl})
	if got := len(m.snap.Scenes[0].Scene.Paragraphs); got != 4 {
		t.Fatalf("after Ctrl+R: paragraphs = %d, want 4", got)
	}
	// Extra Ctrl+R reports nothing to redo.
	_, _ = m.Update(tea.KeyPressMsg{Code: 'r', Mod: tea.ModCtrl})
	if got := m.State().StatusBanner; got != nothingToRedoBanner {
		t.Fatalf("empty redo banner = %q, want %q", got, nothingToRedoBanner)
	}

	// 10. Cut final paragraphs into a 0-paragraph scene, undo to restore, redo, then paste into empty scene.
	m.state.ParaIdx = 0
	sendKeyRunes(m, "V")
	sendKeyRunes(m, "$")
	sendKeyRunes(m, "d")
	if got := len(m.snap.Scenes[0].Scene.Paragraphs); got != 0 {
		t.Fatalf("after cutting all paragraphs: got %d, want 0", got)
	}
	// Undo restores all 4 paragraphs.
	sendKeyRunes(m, "u")
	if got := len(m.snap.Scenes[0].Scene.Paragraphs); got != 4 {
		t.Fatalf("after u from 0-paragraph scene: got %d, want 4", got)
	}
	// Redo back to 0-paragraph scene, then paste into 0-paragraph scene.
	_, _ = m.Update(tea.KeyPressMsg{Code: 'r', Mod: tea.ModCtrl})
	if got := len(m.snap.Scenes[0].Scene.Paragraphs); got != 0 {
		t.Fatalf("after Ctrl+R back to 0-paragraph scene: got %d, want 0", got)
	}
	cb.SetText("Fresh *opening* paragraph.")
	sendKeyRunes(m, "p")
	if got := len(m.snap.Scenes[0].Scene.Paragraphs); got != 1 {
		t.Fatalf("after pasting into 0-paragraph scene: got %d, want 1", got)
	}
	if got := m.snap.Scenes[0].Scene.Paragraphs[0].HTML; !strings.Contains(got, "<em>opening</em>") {
		t.Fatalf("pasted into empty scene HTML = %q, want <em>opening</em>", got)
	}

	// 11. Paragraph edit via INSERT mode pushes onto manuscript undo stack so u reverts it.
	m.beginManuscriptEdit(EditParagraph)
	m.editor.SetValue("Edited *opening* paragraph.")
	_, _ = m.Update(tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl})
	if got := m.snap.Scenes[0].Scene.Paragraphs[0].PlainText; got != "Edited opening paragraph." {
		t.Fatalf("after edit save: got %q, want %q", got, "Edited opening paragraph.")
	}
	sendKeyRunes(m, "u")
	if got := m.snap.Scenes[0].Scene.Paragraphs[0].PlainText; got != "Fresh opening paragraph." {
		t.Fatalf("after u undoing INSERT edit: got %q, want %q", got, "Fresh opening paragraph.")
	}

	// 12. External disk edit prunes stale undo entries so u never clobbers external edits.
	extScene := makeRichTestScene(chID, "Ash & Gears", []string{
		"<p>External MCP paragraph that must survive.</p>",
		"<p>Second external paragraph.</p>",
	})
	if _, err := proj.SaveChapter(chID, []core.Scene{extScene}); err != nil {
		t.Fatal(err)
	}
	m.syncExternal()
	sendKeyRunes(m, "u")
	if got := m.State().StatusBanner; got != nothingToUndoBanner {
		t.Fatalf("after external edit + u: banner = %q, want %q", got, nothingToUndoBanner)
	}
	if got := m.snap.Scenes[0].Scene.Paragraphs[0].PlainText; got != "External MCP paragraph that must survive." {
		t.Fatalf("external edit was clobbered: got %q", got)
	}

	// 13. Story Bible y (body) and Y (# Title (type)\n\nBody), while x still toggles links.
	m.switchView(ViewBible)
	sendKeyRunes(m, "y")
	if cb.lastCopied != "Watchmaker of the North Spire." {
		t.Fatalf("Bible y copied = %q, want %q", cb.lastCopied, "Watchmaker of the North Spire.")
	}
	sendKeyRunes(m, "Y")
	wantBibleFull := "# Clara Vance (character)\n\nWatchmaker of the North Spire."
	if cb.lastCopied != wantBibleFull {
		t.Fatalf("Bible Y copied = %q, want %q", cb.lastCopied, wantBibleFull)
	}
	linksBefore := m.State().BibleLinksExpanded
	sendKeyRunes(m, "x")
	if m.State().BibleLinksExpanded == linksBefore {
		t.Fatal("expected x in Bible view to still toggle BibleLinksExpanded")
	}

	// 14. Reference 1·Prose: NORMAL y/d keep sync/diff; VISUAL V+j+y copies baseline; VISUAL d is read-only.
	m.switchView(ViewManuscript)
	m.openSplitPane()
	m.state.FocusPane = PaneLeft
	m.state.RefTab = RefTabProse
	m.refreshRefPaneState(true)

	// NORMAL d in Left Ref toggles RefDiff; NORMAL y toggles RefAutoSync.
	diffBefore := m.State().RefDiff
	sendKeyRunes(m, "d")
	if m.State().RefDiff == diffBefore {
		t.Fatal("expected NORMAL d in Reference pane to toggle RefDiff")
	}
	sendKeyRunes(m, "d") // restore diff off

	syncBefore := m.State().RefAutoSync
	sendKeyRunes(m, "y")
	if m.State().RefAutoSync == syncBefore {
		t.Fatal("expected NORMAL y in Reference pane to toggle RefAutoSync")
	}
	sendKeyRunes(m, "y") // restore auto-sync on

	// Enter VISUAL mode in Left Ref 1·Prose.
	m.state.RefParaIdx = 0
	sendKeyRunes(m, "V")
	if !m.State().VisualActive || m.State().Mode != ModeVisual {
		t.Fatalf("expected VISUAL mode in Ref 1·Prose, got active=%v mode=%v", m.State().VisualActive, m.State().Mode)
	}
	sendKeyRunes(m, "j")
	if m.State().RefParaIdx != 1 {
		t.Fatalf("expected RefParaIdx=1 after j in Ref VISUAL, got %d", m.State().RefParaIdx)
	}
	// RenderFrame highlights Left Ref selection.
	refVisFrame := RenderFrame(m.snap, m.State())
	if !strings.Contains(refVisFrame, selBg) {
		t.Fatal("expected Reference VISUAL RenderFrame to contain BgSelected highlight")
	}
	// VISUAL d in Reference shows read-only banner and does not mutate manuscript.
	sendKeyRunes(m, "d")
	if got := m.State().StatusBanner; got != refReadOnlyCutBanner {
		t.Fatalf("Ref VISUAL d banner = %q, want %q", got, refReadOnlyCutBanner)
	}
	if len(m.snap.Scenes[0].Scene.Paragraphs) != 2 {
		t.Fatalf("Ref VISUAL d mutated live scene: paragraphs = %d, want 2", len(m.snap.Scenes[0].Scene.Paragraphs))
	}

	// Re-enter VISUAL in Ref 1·Prose and press y to copy baseline range (Draft 1, distinct from live manuscript).
	m.state.RefParaIdx = 0
	sendKeyRunes(m, "V")
	sendKeyRunes(m, "j")
	// Verify Space does NOT trigger leader menu during VISUAL mode.
	_, _ = m.Update(tea.KeyPressMsg{Code: tea.KeySpace, Text: " "})
	if len(m.State().LeaderPrefix) > 0 {
		t.Fatalf("expected Space not to open leader during VISUAL mode, got %v", m.State().LeaderPrefix)
	}
	cmd = sendKeyRunes(m, "y")
	if cmd == nil {
		t.Fatal("expected SetClipboard cmd from Ref VISUAL y")
	}
	if m.State().VisualActive {
		t.Fatal("expected Ref VISUAL y to exit VISUAL mode")
	}
	wantRefCopy := "Clara heard the *brass* bell chime.\n\nMarcus held the **iron** key."
	if cb.lastCopied != wantRefCopy {
		t.Fatalf("Ref VISUAL y copied = %q, want %q", cb.lastCopied, wantRefCopy)
	}

	// Verify Left Ref VISUAL highlight does not bleed into Right live Manuscript pane.
	m.state.RefParaIdx = 0
	sendKeyRunes(m, "V")
	pal := newPalette(m.State().Width, m.State().Theme)
	rightLines, _, _, _ := buildManuscriptProseLines(pal, m.snap.Scenes[0], m.State(), 40, 44, 0, false)
	for _, line := range rightLines {
		if strings.Contains(line, selBg) {
			t.Fatalf(
				"Right live Manuscript pane must not highlight when Left Reference owns VISUAL: %q",
				line,
			)
		}
	}
	// Esc exits VISUAL mode cleanly.
	_, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	if m.State().VisualActive || m.State().Mode != ModeNormal {
		t.Fatalf("expected Esc to exit VISUAL mode, got active=%v mode=%v", m.State().VisualActive, m.State().Mode)
	}

	// Verify full-scene rewrite pushes onto manuscript undo stack so u reverts it.
	m.state.FocusPane = PaneRight
	m.beginSceneRewrite(false)
	m.editor.SetValue("Rewritten *scene* paragraph.")
	_, _ = m.Update(tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl})
	if got := m.snap.Scenes[0].Scene.Paragraphs[0].PlainText; got != "Rewritten scene paragraph." {
		t.Fatalf("after scene rewrite save: got %q", got)
	}
	sendKeyRunes(m, "u")
	if got := m.snap.Scenes[0].Scene.Paragraphs[0].PlainText; got != "External MCP paragraph that must survive." {
		t.Fatalf("after u undoing scene rewrite: got %q", got)
	}
}

func TestChainedUndoRedoColonCommandsRefPasteAndGuards(t *testing.T) {
	t.Parallel()

	proj := initRewriteTestProject(t)
	chID := proj.Manifest.ChapterOrder[0]
	sc := makeRichTestScene(chID, "Chained History", []string{
		"<p>First paragraph.</p>",
		"<p>Second paragraph.</p>",
		"<p>Third paragraph.</p>",
	})
	if _, err := proj.SaveChapter(chID, []core.Scene{sc}); err != nil {
		t.Fatal(err)
	}
	snap, err := BuildDataSnapshot(proj, false)
	if err != nil {
		t.Fatal(err)
	}
	m := NewModel(snap, Options{View: ViewManuscript, Width: 120, Height: 30})
	cb := newMemoryClipboard()
	m.SetClipboard(cb)

	// 1. Chained multi-step undo/redo (3 edits -> 2+ consecutive u -> 2+ consecutive Ctrl+R, verified on disk).
	cb.SetText("Appended **one**.")
	sendKeyRunes(m, "p") // 4 paras
	cb.SetText("Appended *two*.")
	sendKeyRunes(m, "p") // 5 paras
	sendKeyRunes(m, "d") // cut ¶3 -> 4 paras

	readDiskParaCount := func() int {
		p, oErr := storage.OpenProject(proj.Root)
		if oErr != nil {
			t.Fatal(oErr)
		}
		chs, lErr := p.LoadAllChapters()
		if lErr != nil {
			t.Fatal(lErr)
		}
		return len(chs[0].Scenes[0].Paragraphs)
	}
	if got := readDiskParaCount(); got != 4 {
		t.Fatalf("before chained undo: disk paras = %d, want 4", got)
	}

	// Undo #1 (restores cut -> 5 paras), Undo #2 (reverts 2nd paste -> 4 paras), Undo #3 (reverts 1st paste -> 3 paras).
	sendKeyRunes(m, "u")
	if got := readDiskParaCount(); got != 5 {
		t.Fatalf("after 1st u: disk paras = %d, want 5", got)
	}
	sendKeyRunes(m, "u")
	if got := readDiskParaCount(); got != 4 {
		t.Fatalf("after 2nd u: disk paras = %d, want 4", got)
	}
	sendKeyRunes(m, "u")
	if got := readDiskParaCount(); got != 3 {
		t.Fatalf("after 3rd u: disk paras = %d, want 3", got)
	}

	// Redo #1 (-> 4 paras), Redo #2 (-> 5 paras), Redo #3 (-> 4 paras).
	_, _ = m.Update(tea.KeyPressMsg{Code: 'r', Mod: tea.ModCtrl})
	if got := readDiskParaCount(); got != 4 {
		t.Fatalf("after 1st Ctrl+R: disk paras = %d, want 4", got)
	}
	_, _ = m.Update(tea.KeyPressMsg{Code: 'r', Mod: tea.ModCtrl})
	if got := readDiskParaCount(); got != 5 {
		t.Fatalf("after 2nd Ctrl+R: disk paras = %d, want 5", got)
	}
	_, _ = m.Update(tea.KeyPressMsg{Code: 'r', Mod: tea.ModCtrl})
	if got := readDiskParaCount(); got != 4 {
		t.Fatalf("after 3rd Ctrl+R: disk paras = %d, want 4", got)
	}

	// 2. Colon commands: :visual, :yank, :cut, :paste, :undo, :redo.
	if !m.ExecuteJump(":visual") || !m.State().VisualActive {
		t.Fatal("expected :visual to activate VISUAL mode")
	}
	if !m.ExecuteJump(":yank") || m.State().VisualActive {
		t.Fatal("expected :yank to copy and exit VISUAL mode")
	}
	if cb.lastCopied == "" {
		t.Fatal("expected :yank to populate clipboard")
	}
	beforeCut := len(m.snap.Scenes[0].Scene.Paragraphs)
	if !m.ExecuteJump(":cut") || len(m.snap.Scenes[0].Scene.Paragraphs) != beforeCut-1 {
		t.Fatalf("expected :cut to reduce paragraphs from %d", beforeCut)
	}
	if !m.ExecuteJump(":paste") || len(m.snap.Scenes[0].Scene.Paragraphs) != beforeCut {
		t.Fatalf("expected :paste to restore paragraph count to %d", beforeCut)
	}
	if !m.ExecuteJump(":undo") || len(m.snap.Scenes[0].Scene.Paragraphs) != beforeCut-1 {
		t.Fatal("expected :undo to revert :paste")
	}
	if !m.ExecuteJump(":redo") || len(m.snap.Scenes[0].Scene.Paragraphs) != beforeCut {
		t.Fatal("expected :redo to reapply :paste")
	}

	// 3. Reference VISUAL p and P show read-only notice without mutating manuscript.
	m.openSplitPane()
	m.state.FocusPane = PaneLeft
	m.state.RefTab = RefTabProse
	m.refreshRefPaneState(true)
	cb.SetText("Must not paste into ref")
	liveBefore := len(m.snap.Scenes[0].Scene.Paragraphs)

	sendKeyRunes(m, "V")
	sendKeyRunes(m, "p")
	if got := m.State().StatusBanner; got != refReadOnlyCutBanner {
		t.Fatalf("Ref VISUAL p banner = %q, want %q", got, refReadOnlyCutBanner)
	}
	if len(m.snap.Scenes[0].Scene.Paragraphs) != liveBefore {
		t.Fatal("Ref VISUAL p mutated live manuscript")
	}
	sendKeyRunes(m, "V")
	sendKeyRunes(m, "P")
	if got := m.State().StatusBanner; got != refReadOnlyCutBanner {
		t.Fatalf("Ref VISUAL P banner = %q, want %q", got, refReadOnlyCutBanner)
	}
	if len(m.snap.Scenes[0].Scene.Paragraphs) != liveBefore {
		t.Fatal("Ref VISUAL P mutated live manuscript")
	}

	// 4. Cross-pane split mouse click exits VISUAL; same-pane click keeps VISUAL active.
	m.state.FocusPane = PaneLeft
	sendKeyRunes(m, "V")
	if !m.State().VisualActive {
		t.Fatal("expected VISUAL active in Left pane")
	}
	pal, width, _, innerHeight := measureInnerHeight(m.snap, m.State())
	leftW, _, ok := SplitRewriteWidths(width)
	if !ok {
		t.Fatal("expected split widths at width 120")
	}
	// Same-pane click in Left prose keeps VISUAL active.
	m.handleSplitManuscriptClick(4, refPaneHeaderLines, pal, width, innerHeight)
	if !m.State().VisualActive || m.State().FocusPane != PaneLeft {
		t.Fatalf(
			"same-pane click should preserve VISUAL, got active=%v pane=%v",
			m.State().VisualActive, m.State().FocusPane,
		)
	}
	// Cross-pane click into Right pane exits VISUAL and switches focus.
	m.handleSplitManuscriptClick(leftW+splitGutterWidth+4, 2, pal, width, innerHeight)
	if m.State().VisualActive || m.State().FocusPane != PaneRight {
		t.Fatalf(
			"cross-pane click Left->Right must exit VISUAL, got active=%v pane=%v",
			m.State().VisualActive, m.State().FocusPane,
		)
	}
	// Cross-pane click Right -> Left also exits VISUAL.
	sendKeyRunes(m, "V")
	m.handleSplitManuscriptClick(4, refPaneHeaderLines, pal, width, innerHeight)
	if m.State().VisualActive || m.State().FocusPane != PaneLeft {
		t.Fatalf(
			"cross-pane click Right->Left must exit VISUAL, got active=%v pane=%v",
			m.State().VisualActive, m.State().FocusPane,
		)
	}

	// 5. handlePasteMsg guards: ignored in REVIEW, Help overlay, Leader prefix, and paused rewrite.
	m.closeSplitPane()
	parasGuard := len(m.snap.Scenes[0].Scene.Paragraphs)

	// REVIEW mode guard.
	m.toggleQuickReviewMode()
	_, _ = m.Update(tea.PasteMsg{Content: "Ignored in review."})
	if len(m.snap.Scenes[0].Scene.Paragraphs) != parasGuard {
		t.Fatal("PasteMsg must be ignored in REVIEW mode")
	}
	m.toggleQuickReviewMode()

	// Help overlay guard.
	m.state.ShowFullHelp = true
	_, _ = m.Update(tea.PasteMsg{Content: "Ignored in help."})
	if len(m.snap.Scenes[0].Scene.Paragraphs) != parasGuard {
		t.Fatal("PasteMsg must be ignored when ShowFullHelp is open")
	}
	m.state.ShowFullHelp = false

	// Leader prefix guard.
	m.state.LeaderPrefix = []string{defaultLeaderKey}
	_, _ = m.Update(tea.PasteMsg{Content: "Ignored in leader."})
	if len(m.snap.Scenes[0].Scene.Paragraphs) != parasGuard {
		t.Fatal("PasteMsg must be ignored when LeaderPrefix is active")
	}
	m.state.LeaderPrefix = nil

	// Paused rewrite buffer guard.
	m.beginSceneRewrite(false)
	m.pauseSceneRewrite()
	_, _ = m.Update(tea.PasteMsg{Content: "Ignored while rewrite paused."})
	if len(m.snap.Scenes[0].Scene.Paragraphs) != parasGuard {
		t.Fatal("PasteMsg must be ignored when a rewrite buffer is paused")
	}
	m.discardSceneRewrite()

	// VISUAL Manuscript PasteMsg replaces selected range cleanly.
	m.state.ParaIdx = 0
	sendKeyRunes(m, "V")
	sendKeyRunes(m, "j")
	_, _ = m.Update(tea.PasteMsg{Content: "Visual *bracketed* replacement."})
	if m.State().VisualActive {
		t.Fatal("expected VISUAL PasteMsg to exit VISUAL mode")
	}
	if len(m.snap.Scenes[0].Scene.Paragraphs) != parasGuard-1 {
		t.Fatalf("after VISUAL PasteMsg: paras = %d, want %d", len(m.snap.Scenes[0].Scene.Paragraphs), parasGuard-1)
	}
	if got := m.snap.Scenes[0].Scene.Paragraphs[0].HTML; !strings.Contains(got, "<em>bracketed</em>") {
		t.Fatalf("VISUAL PasteMsg HTML = %q, want <em>bracketed</em>", got)
	}
}

func TestManuscriptUndoStackCapAndPrune(t *testing.T) {
	t.Parallel()

	var st manuscriptUndoStack
	for i := range manuscriptUndoCap + 5 {
		st.push(manuscriptUndoEntry{
			chapterID:  "ch01",
			beforeHash: strings.Repeat("a", i+1),
			afterHash:  strings.Repeat("a", i+2),
			label:      "cut",
		})
	}
	if len(st.undo) != manuscriptUndoCap {
		t.Fatalf("undo len = %d, want %d", len(st.undo), manuscriptUndoCap)
	}
	// Latest entry has afterHash of length (cap + 5 + 1); pruning with matching disk hash keeps chained entries.
	latestHash := strings.Repeat("a", manuscriptUndoCap+6)
	st.pruneChapter("ch01", latestHash)
	if len(st.undo) != manuscriptUndoCap {
		t.Fatalf("after matching prune: undo len = %d, want %d", len(st.undo), manuscriptUndoCap)
	}
	// Pruning with mismatched external disk hash drops all entries for ch01.
	st.pruneChapter("ch01", "external-hash")
	if len(st.undo) != 0 {
		t.Fatalf("after mismatched prune: undo len = %d, want 0", len(st.undo))
	}
}

func TestCleanAndDirtyPausedRewriteMutations(t *testing.T) {
	t.Parallel()

	proj := initRewriteTestProject(t)
	chID := proj.Manifest.ChapterOrder[0]
	sc := makeRichTestScene(chID, "Paused Rewrite Guard", []string{
		"<p>Alpha paragraph.</p>",
		"<p>Beta paragraph.</p>",
	})
	if _, err := proj.SaveChapter(chID, []core.Scene{sc}); err != nil {
		t.Fatal(err)
	}
	snap, err := BuildDataSnapshot(proj, false)
	if err != nil {
		t.Fatal(err)
	}
	m := NewModel(snap, Options{View: ViewManuscript, Width: 120, Height: 30})
	cb := newMemoryClipboard()
	m.SetClipboard(cb)

	// 1. V does not enter invisible VISUAL mode over a paused rewrite in the live Manuscript pane.
	m.beginSceneRewrite(false)
	m.pauseSceneRewrite()
	if !m.State().DraftPaused || m.State().EditMode != EditScene {
		t.Fatalf("expected paused rewrite, got paused=%v mode=%v", m.State().DraftPaused, m.State().EditMode)
	}
	sendKeyRunes(m, "V")
	if m.State().VisualActive {
		t.Fatal("V must not enter VISUAL mode over a paused rewrite buffer")
	}

	// 2. Clean paused rewrite + d (cut) cleanly discards rewrite buffer & lease, then cuts paragraph.
	sendKeyRunes(m, "d")
	if m.State().EditMode != EditNone || m.State().DraftPaused {
		t.Fatalf(
			"expected clean paused rewrite discarded on cut, got mode=%v paused=%v",
			m.State().EditMode, m.State().DraftPaused,
		)
	}
	if m.activeLeaseResource != "" {
		t.Fatalf("expected lease released after cut, got %q", m.activeLeaseResource)
	}
	if got := len(m.snap.Scenes[0].Scene.Paragraphs); got != 1 {
		t.Fatalf("after cut: paras = %d, want 1", got)
	}

	// 3. Clean paused rewrite + p (paste) cleanly discards rewrite buffer & lease, then pastes.
	m.beginSceneRewrite(false)
	m.pauseSceneRewrite()
	cb.SetText("Gamma *pasted* paragraph.")
	sendKeyRunes(m, "p")
	if m.State().EditMode != EditNone || m.State().DraftPaused {
		t.Fatalf(
			"expected clean paused rewrite discarded on paste, got mode=%v paused=%v",
			m.State().EditMode, m.State().DraftPaused,
		)
	}
	if m.activeLeaseResource != "" {
		t.Fatalf("expected lease released after paste, got %q", m.activeLeaseResource)
	}
	if got := len(m.snap.Scenes[0].Scene.Paragraphs); got != 2 {
		t.Fatalf("after paste: paras = %d, want 2", got)
	}

	// 4. Clean paused rewrite + u (undo) cleanly discards rewrite buffer & lease, then undoes.
	m.beginSceneRewrite(false)
	m.pauseSceneRewrite()
	sendKeyRunes(m, "u")
	if m.State().EditMode != EditNone || m.State().DraftPaused {
		t.Fatalf(
			"expected clean paused rewrite discarded on undo, got mode=%v paused=%v",
			m.State().EditMode, m.State().DraftPaused,
		)
	}
	if m.activeLeaseResource != "" {
		t.Fatalf("expected lease released after undo, got %q", m.activeLeaseResource)
	}
	if got := len(m.snap.Scenes[0].Scene.Paragraphs); got != 1 {
		t.Fatalf("after undo: paras = %d, want 1", got)
	}

	// 5. Dirty paused rewrite blocks cut, paste, and undo with dirtyRewriteGuardBanner.
	m.beginSceneRewrite(false)
	m.editor.SetValue("Unsaved dirty rewrite draft.")
	m.updateEditorLivePreview()
	m.pauseSceneRewrite()
	for _, keySeq := range []string{"d", "p", "u"} {
		sendKeyRunes(m, keySeq)
		if got := m.State().StatusBanner; got != dirtyRewriteGuardBanner {
			t.Fatalf("dirty paused rewrite + %q: banner = %q, want %q", keySeq, got, dirtyRewriteGuardBanner)
		}
		if !m.State().DraftPaused || !m.State().EditorDirty {
			t.Fatalf("dirty paused rewrite + %q unexpectedly cleared draft state", keySeq)
		}
	}
	m.discardSceneRewrite()
}
