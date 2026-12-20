package studio

import (
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/darkliquid/novel/pkg/bible"
	"github.com/darkliquid/novel/pkg/comments"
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

	// 3. VISUAL V + j highlights selected range in RenderFrame, shows VISUAL footer hint, and suppresses onboarding tip.
	m.state.ShowOnboardingTip = true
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
	visStripped := ansi.Strip(visFrame)
	wantVisHint := "j/k:extend  y:copy  Y:scene  d/x:cut  p/P:replace  Esc/V:exit"
	if !strings.Contains(visStripped, wantVisHint) {
		t.Fatalf("expected Manuscript VISUAL footer hint %q:\n%s", wantVisHint, visStripped)
	}
	if strings.Contains(visStripped, "Tip: ") {
		t.Fatalf("expected onboarding tip suppressed during VISUAL mode:\n%s", visStripped)
	}
	m.state.ShowOnboardingTip = false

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
	// RenderFrame highlights Left Ref selection and shows read-only VISUAL footer hint.
	refVisFrame := RenderFrame(m.snap, m.State())
	if !strings.Contains(refVisFrame, selBg) {
		t.Fatal("expected Reference VISUAL RenderFrame to contain BgSelected highlight")
	}
	refVisStripped := ansi.Strip(refVisFrame)
	wantRefVisHint := "j/k:extend  y:copy  Y:scene  Esc/V:exit"
	if !strings.Contains(refVisStripped, wantRefVisHint) {
		t.Fatalf("expected Reference VISUAL footer hint %q:\n%s", wantRefVisHint, refVisStripped)
	}
	if strings.Contains(refVisStripped, "d/x:cut") {
		t.Fatalf("Reference VISUAL footer should not advertise cut:\n%s", refVisStripped)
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

func findTokenPosInFrame(frame, token string) (int, int, bool) {
	for y, rawLine := range strings.Split(frame, "\n") {
		clean := ansi.Strip(rawLine)
		if before, _, ok := strings.Cut(clean, token); ok {
			return ansi.StringWidth(before), y, true
		}
	}
	return 0, 0, false
}

func bgRGBParams(hex string) string {
	sgr := bgSGRSeq(hex)
	sgr = strings.TrimPrefix(sgr, "\x1b[")
	return strings.TrimSuffix(sgr, "m")
}

func TestReadOnlyCanvasMouseDragAutoCopiesCleanProseAndPreservesClick(t *testing.T) {
	t.Parallel()

	proj := initRewriteTestProject(t)
	chID := proj.Manifest.ChapterOrder[0]
	wrappedPara := "Clara Vance heard the brass bell chime across the cobbled courtyard—a sharp " +
		"“resonance” that echoed beneath the iron archway and rattled every windowpane."
	secondPara := "Marcus held the rusted key beside the lantern while mist curled over the steps."
	thirdPara := "A distant clocktower struck midnight through the harbor fog."
	sc := makeRichTestScene(chID, "Clockwork Alley", []string{
		"<p>Clara Vance heard the <em>brass</em> bell chime across the cobbled courtyard—a sharp " +
			"“resonance” that echoed beneath the iron archway and rattled every windowpane.</p>",
		"<p>Marcus held the <strong>rusted</strong> key beside the lantern while mist curled over the steps.</p>",
		"<p>A distant clocktower struck midnight through the harbor fog.</p>",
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
		Body:  "Watchmaker of the North Spire who repairs brass chronometers.\n\nCarries a silver loupe everywhere.",
	}); err != nil {
		t.Fatal(err)
	}

	if _, err := comments.SetReviewTag(proj, sc.ID, 0, core.ReviewTagSlow, "editor", "Pacing"); err != nil {
		t.Fatal(err)
	}
	if _, err := comments.AddComment(proj, core.Comment{
		Scope:        core.ScopeParagraph,
		TargetID:     sc.ID,
		SceneNum:     1,
		ParagraphIdx: 0,
		Author:       "editor",
		Kind:         "note",
		Body:         "Tighten the courtyard cadence.",
	}); err != nil {
		t.Fatal(err)
	}

	reloaded, err := storage.OpenProject(proj.Root)
	if err != nil {
		t.Fatal(err)
	}
	snap, err := BuildDataSnapshot(reloaded, false)
	if err != nil {
		t.Fatal(err)
	}

	// 1. Manuscript single-pane (wide 140 cols with Entities, Comments, and Tags in right margin).
	m := NewModel(snap, Options{
		View:   ViewManuscript,
		Width:  140,
		Height: 32,
		Layers: []DisplayLayer{LayerEntities, LayerComments, LayerTags},
	})
	cb := newMemoryClipboard()
	m.SetClipboard(cb)

	frame := RenderFrame(m.snap, m.State())
	tokX, tokY, found := findTokenPosInFrame(frame, "Clara Vance heard")
	if !found {
		t.Fatalf("could not locate manuscript first line in RenderFrame:\n%s", ansi.Strip(frame))
	}
	// Verify right-margin tag and comment are actually rendered on this wide screen.
	if !strings.Contains(ansi.Strip(frame), "SLOW") ||
		!strings.Contains(ansi.Strip(frame), "Tighten") ||
		!strings.Contains(ansi.Strip(frame), "the courtyard cadence.") {
		t.Fatalf("expected wide manuscript frame to render right-margin tag & comment:\n%s", ansi.Strip(frame))
	}
	rect, ok := m.resolveReadOnlyDragSurface(tokX, tokY)
	if !ok || rect.surface != canvasSurfaceManuscript {
		t.Fatalf("resolveReadOnlyDragSurface(%d,%d) = (%+v, %v), want manuscript", tokX, tokY, rect, ok)
	}
	if rect.x != tokX || rect.y != tokY {
		t.Fatalf("manuscript rect origin = (%d,%d), want exact first prose char (%d,%d)", rect.x, rect.y, tokX, tokY)
	}

	// Single click + release on paragraph 2 focuses paragraph 2 without writing to clipboard.
	p2X, p2Y, foundP2 := findTokenPosInFrame(frame, "Marcus held")
	if !foundP2 {
		t.Fatalf("could not locate paragraph 2 in RenderFrame:\n%s", ansi.Strip(frame))
	}
	_, _ = m.Update(tea.MouseClickMsg{X: p2X + 2, Y: p2Y, Button: tea.MouseLeft})
	_, _ = m.Update(tea.MouseReleaseMsg{X: p2X + 2, Y: p2Y, Button: tea.MouseLeft})
	if m.State().ParaIdx != 1 {
		t.Fatalf("single click should focus ¶2 (ParaIdx=1), got %d", m.State().ParaIdx)
	}
	if cb.copyCalls != 0 {
		t.Fatalf("single click + release must not copy, got copyCalls=%d", cb.copyCalls)
	}
	if m.State().CanvasSel.active {
		t.Fatal("single click + release must leave CanvasSel inactive")
	}

	// Forward drag across line 0 AND far right past right-margin tags/comments and scrollbar.
	_, _ = m.Update(tea.MouseClickMsg{X: rect.x, Y: rect.y, Button: tea.MouseLeft})
	_, _ = m.Update(tea.MouseMotionMsg{X: rect.x + rect.w + 30, Y: rect.y, Button: tea.MouseLeft})
	if !m.State().CanvasSel.active || !m.State().CanvasSel.dragging {
		t.Fatalf("expected active dragging state during motion, got %+v", m.State().CanvasSel)
	}
	dragFrame := RenderFrame(m.snap, m.State())
	selRGB := bgRGBParams(DeriveThemeColors(m.State().Theme).BgSelected)
	if !strings.Contains(dragFrame, selRGB) {
		t.Fatalf("expected live drag RenderFrame to contain BgSelected RGB %q", selRGB)
	}
	// Stripped line must preserve right-margin annotations intact at the same width.
	dragLines := strings.Split(dragFrame, "\n")
	origLines := strings.Split(frame, "\n")
	if ansi.Strip(dragLines[rect.y]) != ansi.Strip(origLines[rect.y]) {
		t.Fatalf("highlighting altered stripped prose/margin line:\ngot:  %q\nwant: %q",
			ansi.Strip(dragLines[rect.y]), ansi.Strip(origLines[rect.y]))
	}
	_, cmd := m.Update(tea.MouseReleaseMsg{X: rect.x + rect.w + 30, Y: rect.y, Button: tea.MouseLeft})
	if cmd == nil {
		t.Fatal("expected OSC 52 SetClipboard cmd on drag release")
	}
	if cb.copyCalls != 1 {
		t.Fatalf("expected copyCalls=1 on drag release, got %d", cb.copyCalls)
	}
	if m.State().CanvasSel.dragging || !m.State().CanvasSel.active {
		t.Fatalf("after release expected active=true dragging=false, got %+v", m.State().CanvasSel)
	}
	if !strings.HasPrefix(m.State().StatusBanner, "Copied selection (") {
		t.Fatalf("StatusBanner = %q, want prefix %q", m.State().StatusBanner, "Copied selection (")
	}
	for _, forbidden := range []string{"▌", "┃", "│", "SLOW", "Tighten", "\x1b["} {
		if strings.Contains(cb.lastCopied, forbidden) {
			t.Fatalf("copied prose leaked chrome %q: %q", forbidden, cb.lastCopied)
		}
	}
	if !strings.HasPrefix(cb.lastCopied, "Clara Vance heard") {
		t.Fatalf("copied line 0 = %q, want prefix %q", cb.lastCopied, "Clara Vance heard")
	}

	// Multi-paragraph forward drag (wrapped paragraph 1 + paragraph 2) joins wrapped lines with " " and splits paras with "\n\n".
	p2EndY := p2Y
	for i, pl := range rect.plainLines {
		if strings.Contains(pl, "steps.") {
			p2EndY = rect.y + (i - rect.scrollOff)
			break
		}
	}
	_, _ = m.Update(tea.MouseClickMsg{X: rect.x, Y: rect.y, Button: tea.MouseLeft})
	_, _ = m.Update(tea.MouseMotionMsg{X: rect.x + rect.w + 20, Y: p2EndY, Button: tea.MouseLeft})
	_, _ = m.Update(tea.MouseReleaseMsg{X: rect.x + rect.w + 20, Y: p2EndY, Button: tea.MouseLeft})
	wantMulti := wrappedPara + "\n\n" + secondPara
	if cb.lastCopied != wantMulti {
		t.Fatalf("multi-paragraph forward drag copied:\ngot:  %q\nwant: %q", cb.lastCopied, wantMulti)
	}

	// Reverse drag (bottom-right to top-left) copies cleanly in reading order.
	_, _ = m.Update(tea.MouseClickMsg{X: rect.x + rect.w + 20, Y: p2EndY, Button: tea.MouseLeft})
	_, _ = m.Update(tea.MouseMotionMsg{X: rect.x, Y: rect.y, Button: tea.MouseLeft})
	_, _ = m.Update(tea.MouseReleaseMsg{X: rect.x, Y: rect.y, Button: tea.MouseLeft})
	if cb.lastCopied != wantMulti {
		t.Fatalf("reverse drag copied:\ngot:  %q\nwant: %q", cb.lastCopied, wantMulti)
	}

	// Esc in NORMAL mode clears CanvasSel.active.
	_, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	if m.State().CanvasSel.active {
		t.Fatal("expected Esc in NORMAL mode to clear CanvasSel.active")
	}

	// Non-left MouseMotionMsg while dragging cancels and clears selection cleanly without copying.
	callsBefore := cb.copyCalls
	_, _ = m.Update(tea.MouseClickMsg{X: rect.x, Y: rect.y, Button: tea.MouseLeft})
	_, _ = m.Update(tea.MouseMotionMsg{X: rect.x + 11, Y: rect.y, Button: tea.MouseLeft})
	_, _ = m.Update(tea.MouseMotionMsg{X: rect.x + 15, Y: rect.y, Button: tea.MouseNone})
	if m.State().CanvasSel.active || m.State().CanvasSel.dragging || m.pendingCanvasClick != nil {
		t.Fatalf(
			"expected non-left MouseMotionMsg to clear CanvasSel immediately, got sel=%+v pending=%v",
			m.State().CanvasSel, m.pendingCanvasClick != nil,
		)
	}
	_, _ = m.Update(tea.MouseReleaseMsg{X: rect.x + 15, Y: rect.y, Button: tea.MouseLeft})
	if cb.copyCalls != callsBefore {
		t.Fatalf("cancelled drag should not copy on release, got %d want %d", cb.copyCalls, callsBefore)
	}

	// 2. Dual-Pane Split: lock BOTH Left Reference 1·Prose AND Right Manuscript bounding boxes.
	mSplit := NewModel(snap, Options{
		View:   ViewManuscript,
		Width:  140,
		Height: 32,
		Layers: []DisplayLayer{LayerEntities, LayerComments, LayerTags},
	})
	cbSplit := newMemoryClipboard()
	mSplit.SetClipboard(cbSplit)
	mSplit.openSplitPane()
	mSplit.state.RefTab = RefTabProse
	mSplit.refreshRefPaneState(true)

	// Make live manuscript distinct from baseline so cross-pane leaks are unmistakable.
	mSplit.snap.Scenes[0].Scene.Paragraphs = slices.Clone(mSplit.snap.Scenes[0].Scene.Paragraphs)
	mSplit.snap.Scenes[0].Scene.Paragraphs[0].PlainText = "LIVE_RIGHT_ONLY: " + thirdPara
	mSplit.snap.Scenes[0].Scene.Paragraphs[0].HTML = "<p>LIVE_RIGHT_ONLY: " + thirdPara + "</p>"
	mSplit.state.RefResolved.Scene.Paragraphs = slices.Clone(mSplit.state.RefResolved.Scene.Paragraphs)
	mSplit.state.RefResolved.Scene.Paragraphs[0].PlainText = "REF_LEFT_ONLY: Clara heard the brass bell."
	mSplit.state.RefResolved.Scene.Paragraphs[0].HTML = "<p>REF_LEFT_ONLY: Clara heard the brass bell.</p>"

	splitFrame := RenderFrame(mSplit.snap, mSplit.State())
	leftX, leftY, foundLeft := findTokenPosInFrame(splitFrame, "REF_LEFT_ONLY:")
	if !foundLeft {
		t.Fatalf("could not locate Left Reference prose in split frame:\n%s", ansi.Strip(splitFrame))
	}
	rightX, rightY, foundRight := findTokenPosInFrame(splitFrame, "LIVE_RIGHT_ONLY:")
	if !foundRight {
		t.Fatalf("could not locate Right Manuscript prose in split frame:\n%s", ansi.Strip(splitFrame))
	}

	leftRect, okL := mSplit.resolveReadOnlyDragSurface(leftX, leftY)
	if !okL || leftRect.surface != canvasSurfaceReference || leftRect.x != leftX || leftRect.y != leftY {
		t.Fatalf("split Left rect = (%+v, %v), want ref at (%d,%d)", leftRect, okL, leftX, leftY)
	}
	rightRect, okR := mSplit.resolveReadOnlyDragSurface(rightX, rightY)
	if !okR || rightRect.surface != canvasSurfaceManuscript || rightRect.x != rightX || rightRect.y != rightY {
		t.Fatalf("split Right rect = (%+v, %v), want manuscript at (%d,%d)", rightRect, okR, rightX, rightY)
	}

	// Drag Left Reference past the split gutter into the Right pane — must copy ONLY Left Reference text.
	_, _ = mSplit.Update(tea.MouseClickMsg{X: leftRect.x, Y: leftRect.y, Button: tea.MouseLeft})
	_, _ = mSplit.Update(tea.MouseMotionMsg{X: rightRect.x + 20, Y: leftRect.y, Button: tea.MouseLeft})
	splitDragLeftFrame := RenderFrame(mSplit.snap, mSplit.State())
	if !strings.Contains(splitDragLeftFrame, selRGB) {
		t.Fatal("expected split Left Reference drag highlight in RenderFrame")
	}
	_, _ = mSplit.Update(tea.MouseReleaseMsg{X: rightRect.x + 20, Y: leftRect.y, Button: tea.MouseLeft})
	wantLeft := "REF_LEFT_ONLY: Clara heard the brass bell."
	if cbSplit.lastCopied != wantLeft {
		t.Fatalf("split Left drag copied = %q, want %q", cbSplit.lastCopied, wantLeft)
	}
	if strings.Contains(cbSplit.lastCopied, "LIVE_RIGHT_ONLY") {
		t.Fatalf("split Left drag leaked Right pane text: %q", cbSplit.lastCopied)
	}

	// Drag Right Manuscript past the left gutter into Left pane — must copy ONLY Right Manuscript text.
	_, _ = mSplit.Update(tea.MouseClickMsg{X: rightRect.x + 15, Y: rightRect.y, Button: tea.MouseLeft})
	_, _ = mSplit.Update(tea.MouseMotionMsg{X: leftRect.x, Y: rightRect.y, Button: tea.MouseLeft})
	_, _ = mSplit.Update(tea.MouseReleaseMsg{X: leftRect.x, Y: rightRect.y, Button: tea.MouseLeft})
	if cbSplit.lastCopied != "LIVE_RIGHT_ONLY" {
		t.Fatalf("split Right drag copied = %q, want %q", cbSplit.lastCopied, "LIVE_RIGHT_ONLY")
	}

	// 3. Story Bible right-hand dossier viewport bounding box and drag-to-copy.
	mBible := NewModel(snap, Options{View: ViewBible, Width: 140, Height: 32})
	cbBible := newMemoryClipboard()
	mBible.SetClipboard(cbBible)

	bibleFrame := RenderFrame(mBible.snap, mBible.State())
	noteX, noteY, foundNote := findTokenPosInFrame(bibleFrame, "Watchmaker of the North Spire")
	if !foundNote {
		t.Fatalf("could not locate Bible Notes text in RenderFrame:\n%s", ansi.Strip(bibleFrame))
	}
	bibleRect, okB := mBible.resolveReadOnlyDragSurface(noteX, noteY)
	if !okB || bibleRect.surface != canvasSurfaceBible {
		t.Fatalf("resolveReadOnlyDragSurface Bible = (%+v, %v), want bible", bibleRect, okB)
	}
	if bibleRect.x != noteX {
		t.Fatalf("bible rect.x = %d, want exact first char col %d", bibleRect.x, noteX)
	}
	note2X, note2Y, foundNote2 := findTokenPosInFrame(bibleFrame, "Carries a silver loupe")
	if !foundNote2 || note2X != bibleRect.x {
		t.Fatalf(
			"could not locate second Bible Notes para at x=%d (got %d,%d,%v)",
			bibleRect.x, note2X, note2Y, foundNote2,
		)
	}

	_, _ = mBible.Update(tea.MouseClickMsg{X: bibleRect.x, Y: noteY, Button: tea.MouseLeft})
	_, _ = mBible.Update(tea.MouseMotionMsg{X: bibleRect.x + bibleRect.w + 10, Y: note2Y, Button: tea.MouseLeft})
	bibleDragFrame := RenderFrame(mBible.snap, mBible.State())
	if !strings.Contains(bibleDragFrame, selRGB) {
		t.Fatal("expected Story Bible drag highlight in RenderFrame")
	}
	_, _ = mBible.Update(tea.MouseReleaseMsg{X: bibleRect.x + bibleRect.w + 10, Y: note2Y, Button: tea.MouseLeft})
	wantBibleNotes := "Watchmaker of the North Spire who repairs brass chronometers.\n\nCarries a silver loupe everywhere."
	if cbBible.lastCopied != wantBibleNotes {
		t.Fatalf("Bible dossier drag copied:\ngot:  %q\nwant: %q", cbBible.lastCopied, wantBibleNotes)
	}
	for _, forbidden := range []string{"┃", "│", "STORY BIBLE", "\x1b["} {
		if strings.Contains(cbBible.lastCopied, forbidden) {
			t.Fatalf("Bible drag leaked chrome %q: %q", forbidden, cbBible.lastCopied)
		}
	}
}

func TestCanvasSelectionUnicodeAndHighlightWidth(t *testing.T) {
	t.Parallel()

	// Em-dashes, curly quotes, and wide CJK characters must slice by visual cell column without panics.
	plainLines := []string{
		"Clara—日本語“quote” end",
		"wrapped tail",
		"",
		"Second ¶ paragraph.",
	}
	paraBreaks := map[int]bool{2: true}

	// "Clara—" is 6 cells, "日本語" is 6 cells (cols 6..12), “quote” is 7 cells (cols 12..19).
	gotCJK := sliceLineByVisualCols(plainLines[0], 6, 12)
	if gotCJK != "日本語" {
		t.Fatalf("sliceLineByVisualCols CJK = %q, want %q", gotCJK, "日本語")
	}
	gotQuote := sliceLineByVisualCols(plainLines[0], 12, 19)
	if gotQuote != "“quote”" {
		t.Fatalf("sliceLineByVisualCols curly quote = %q, want %q", gotQuote, "“quote”")
	}

	sel := canvasDragState{
		surface:   canvasSurfaceManuscript,
		active:    true,
		startLine: 0,
		startCol:  6,
		endLine:   3,
		endCol:    6,
	}
	got := extractCanvasSelectionText(plainLines, paraBreaks, sel)
	want := "日本語“quote” end wrapped tail\n\nSecond"
	if got != want {
		t.Fatalf("extractCanvasSelectionText = %q, want %q", got, want)
	}

	// Highlighting preserves exact visual width and untouched right-margin ANSI annotations.
	pal := newPalette(120, core.StudioThemeConfig{})
	prosePart := pal.cursorBar.Render("▌ ") + pal.prose.Render("Clara—日本語“quote”   ")
	marginPart := "  " + pal.tagSlow.Render("SLOW")
	line := prosePart + marginPart
	origW := ansi.StringWidth(line)
	origStripped := ansi.Strip(line)

	highlighted := highlightCanvasSelectionLines(
		pal,
		[]string{line},
		0,
		proseGutterWidth,
		22,
		canvasDragState{
			surface:   canvasSurfaceManuscript,
			active:    true,
			startLine: 0,
			startCol:  6,
			endLine:   0,
			endCol:    19,
		},
		canvasSurfaceManuscript,
	)
	if gotW := ansi.StringWidth(highlighted[0]); gotW != origW {
		t.Fatalf("highlighted width = %d, want %d", gotW, origW)
	}
	if gotStripped := ansi.Strip(highlighted[0]); gotStripped != origStripped {
		t.Fatalf("highlighted stripped = %q, want %q", gotStripped, origStripped)
	}
	if !strings.Contains(highlighted[0], bgRGBParams(pal.colors.BgSelected)) {
		t.Fatal("expected BgSelected in highlighted line")
	}
	if !strings.Contains(highlighted[0], bgRGBParams(pal.colors.TagSlowBg)) {
		t.Fatal("expected right-margin SLOW tag ANSI color preserved outside selection")
	}

	// Non-zero scrollY maps visual index i to docLine = scrollY + i.
	scrolled := highlightCanvasSelectionLines(
		pal,
		[]string{line},
		3,
		proseGutterWidth,
		22,
		canvasDragState{
			surface:   canvasSurfaceManuscript,
			active:    true,
			startLine: 3,
			startCol:  0,
			endLine:   3,
			endCol:    5,
		},
		canvasSurfaceManuscript,
	)
	if !strings.Contains(scrolled[0], bgRGBParams(pal.colors.BgSelected)) {
		t.Fatal("expected highlightCanvasSelectionLines with non-zero scrollY to highlight docLine 3")
	}
}

func TestReadOnlyCanvasMouseDragLayoutsAutoScrollAndClearGuards(t *testing.T) {
	t.Parallel()

	proj := initRewriteTestProject(t)
	chID := proj.Manifest.ChapterOrder[0]
	var paras []string
	for i := range 20 {
		paras = append(paras, "<p>Paragraph line number "+strings.Repeat("x", i+1)+" with distinct prose.</p>")
	}
	sc1 := makeRichTestScene(chID, "Long Scene", paras)
	sc2 := makeRichTestScene(chID, "Second Scene", []string{"<p>Second scene prose here.</p>"})
	sc2.ID = chID + "#s2"
	sc2.SceneInChap = 2
	sc2.GlobalNum = 2
	if _, err := proj.SaveChapter(chID, []core.Scene{sc1, sc2}); err != nil {
		t.Fatal(err)
	}
	g, err := bible.LoadGraph(proj)
	if err != nil {
		g = &bible.Graph{Notes: map[string]core.Note{}}
	}
	if _, err := bible.UpsertNote(proj, g, core.Note{
		Type:  core.NoteTypeCharacter,
		Title: "Elena",
		Body:  "Compact bible dossier prose for testing.",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := bible.UpsertNote(proj, g, core.Note{
		Type:  core.NoteTypeLocation,
		Title: "North Spire",
		Body:  "Second note body.",
	}); err != nil {
		t.Fatal(err)
	}

	reloaded, err := storage.OpenProject(proj.Root)
	if err != nil {
		t.Fatal(err)
	}
	snap, err := BuildDataSnapshot(reloaded, false)
	if err != nil {
		t.Fatal(err)
	}

	// 1. Manuscript with Spine rail open: pixel-exact rect & clean drag copy.
	mSpine := NewModel(snap, Options{View: ViewManuscript, Width: 140, Height: 26})
	cbSpine := newMemoryClipboard()
	mSpine.SetClipboard(cbSpine)
	mSpine.state.SpineOpen = true
	spineFrame := RenderFrame(mSpine.snap, mSpine.State())
	spX, spY, ok := findTokenPosInFrame(spineFrame, "Paragraph line number x ")
	if !ok {
		t.Fatalf("could not locate prose with spine open:\n%s", ansi.Strip(spineFrame))
	}
	spRect, okRect := mSpine.resolveReadOnlyDragSurface(spX, spY)
	if !okRect || spRect.surface != canvasSurfaceManuscript || spRect.x != spX || spRect.y != spY {
		t.Fatalf("spine manuscript rect = (%+v, %v), want (%d,%d)", spRect, okRect, spX, spY)
	}
	_, _ = mSpine.Update(tea.MouseClickMsg{X: spRect.x, Y: spRect.y, Button: tea.MouseLeft})
	_, _ = mSpine.Update(tea.MouseMotionMsg{X: spRect.x + 9, Y: spRect.y, Button: tea.MouseLeft})
	_, _ = mSpine.Update(tea.MouseReleaseMsg{X: spRect.x + 9, Y: spRect.y, Button: tea.MouseLeft})
	if cbSpine.lastCopied != "Paragraph" {
		t.Fatalf("spine drag copied = %q, want %q", cbSpine.lastCopied, "Paragraph")
	}

	// 2. Manuscript in Zen mode: pixel-exact rect & edge auto-scroll down/up during drag.
	mZen := NewModel(snap, Options{View: ViewManuscript, Width: 120, Height: 16})
	cbZen := newMemoryClipboard()
	mZen.SetClipboard(cbZen)
	mZen.state.ZenMode = true
	zenFrame := RenderFrame(mZen.snap, mZen.State())
	zX, zY, okZ := findTokenPosInFrame(zenFrame, "Paragraph line number x ")
	if !okZ {
		t.Fatalf("could not locate zen prose:\n%s", ansi.Strip(zenFrame))
	}
	zRect, okZRect := mZen.resolveReadOnlyDragSurface(zX, zY)
	if !okZRect || zRect.surface != canvasSurfaceManuscript || zRect.x != zX || zRect.y != zY {
		t.Fatalf("zen manuscript rect = (%+v, %v), want (%d,%d)", zRect, okZRect, zX, zY)
	}
	_, _ = mZen.Update(tea.MouseClickMsg{X: zRect.x, Y: zRect.y, Button: tea.MouseLeft})
	_, _ = mZen.Update(tea.MouseMotionMsg{X: zRect.x + 9, Y: zRect.y + zRect.h + 2, Button: tea.MouseLeft})
	if mZen.State().ScrollOffset <= 0 {
		t.Fatalf("expected downward edge drag to auto-scroll, ScrollOffset=%d", mZen.State().ScrollOffset)
	}
	scrollAfterDown := mZen.State().ScrollOffset
	_, _ = mZen.Update(tea.MouseMotionMsg{X: zRect.x + 9, Y: zRect.y - 1, Button: tea.MouseLeft})
	if mZen.State().ScrollOffset >= scrollAfterDown {
		t.Fatalf(
			"expected upward edge drag to auto-scroll up, got %d was %d",
			mZen.State().ScrollOffset, scrollAfterDown,
		)
	}
	_, _ = mZen.Update(tea.MouseReleaseMsg{X: zRect.x + 9, Y: zRect.y, Button: tea.MouseLeft})

	// 3. Standalone ViewReference 1·Prose: pixel-exact rect & drag copy.
	mRef := NewModel(snap, Options{View: ViewReference, Width: 120, Height: 24})
	cbRef := newMemoryClipboard()
	mRef.SetClipboard(cbRef)
	mRef.state.RefTab = RefTabProse
	mRef.refreshRefPaneState(true)
	refFrame := RenderFrame(mRef.snap, mRef.State())
	rX, rY, okR := findTokenPosInFrame(refFrame, "Paragraph line number x ")
	if !okR {
		t.Fatalf("could not locate standalone ref prose:\n%s", ansi.Strip(refFrame))
	}
	rRect, okRRect := mRef.resolveReadOnlyDragSurface(rX, rY)
	if !okRRect || rRect.surface != canvasSurfaceReference || rRect.x != rX || rRect.y != rY {
		t.Fatalf("standalone ref rect = (%+v, %v), want (%d,%d)", rRect, okRRect, rX, rY)
	}
	_, _ = mRef.Update(tea.MouseClickMsg{X: rRect.x, Y: rRect.y, Button: tea.MouseLeft})
	_, _ = mRef.Update(tea.MouseMotionMsg{X: rRect.x + 14, Y: rRect.y, Button: tea.MouseLeft})
	_, _ = mRef.Update(tea.MouseReleaseMsg{X: rRect.x + 14, Y: rRect.y, Button: tea.MouseLeft})
	if cbRef.lastCopied != "Paragraph line" {
		t.Fatalf("standalone ref drag copied = %q, want %q", cbRef.lastCopied, "Paragraph line")
	}

	// 4. Compact Story Bible (width < splitViewMinWidth): pixel-exact rect & drag copy.
	mCompactBible := NewModel(snap, Options{View: ViewBible, Width: 84, Height: 30})
	cbCB := newMemoryClipboard()
	mCompactBible.SetClipboard(cbCB)
	cbFrame := RenderFrame(mCompactBible.snap, mCompactBible.State())
	bX, bY, okB := findTokenPosInFrame(cbFrame, "Compact bible dossier")
	if !okB {
		t.Fatalf("could not locate compact bible notes:\n%s", ansi.Strip(cbFrame))
	}
	bRect, okBRect := mCompactBible.resolveReadOnlyDragSurface(bX, bY)
	if !okBRect || bRect.surface != canvasSurfaceBible || bRect.x != bX {
		t.Fatalf("compact bible rect = (%+v, %v), want x=%d", bRect, okBRect, bX)
	}
	_, _ = mCompactBible.Update(tea.MouseClickMsg{X: bRect.x, Y: bY, Button: tea.MouseLeft})
	_, _ = mCompactBible.Update(tea.MouseMotionMsg{X: bRect.x + bRect.w + 5, Y: bY, Button: tea.MouseLeft})
	_, _ = mCompactBible.Update(tea.MouseReleaseMsg{X: bRect.x + bRect.w + 5, Y: bY, Button: tea.MouseLeft})
	if cbCB.lastCopied != "Compact bible dossier prose for testing." {
		t.Fatalf("compact bible drag copied = %q", cbCB.lastCopied)
	}

	// 5. Clear guards: Palette, VISUAL, REVIEW, INSERT edit, view/scene/note switch all clear CanvasSel.
	armSelection := func(m *Model, surf canvasSurface) {
		m.state.CanvasSel = canvasDragState{
			surface: surf, active: true, startLine: 0, startCol: 0, endLine: 0, endCol: 5,
		}
		click := tea.MouseClickMsg{X: 1, Y: 1, Button: tea.MouseLeft}
		m.pendingCanvasClick = &click
	}

	// Command Palette clears CanvasSel.
	armSelection(mSpine, canvasSurfaceManuscript)
	mSpine.openCommandPalette()
	if mSpine.State().CanvasSel.active || mSpine.pendingCanvasClick != nil {
		t.Fatal("openCommandPalette must clear CanvasSel and pendingCanvasClick")
	}
	mSpine.closeCommandPalette(false)

	// VISUAL mode clears CanvasSel.
	armSelection(mSpine, canvasSurfaceManuscript)
	mSpine.enterOrToggleVisualMode()
	if mSpine.State().CanvasSel.active || mSpine.pendingCanvasClick != nil {
		t.Fatal("enterOrToggleVisualMode must clear CanvasSel and pendingCanvasClick")
	}
	mSpine.exitVisualMode()

	// REVIEW mode enter and Esc exit both clear CanvasSel.
	armSelection(mSpine, canvasSurfaceManuscript)
	mSpine.toggleQuickReviewMode()
	if mSpine.State().CanvasSel.active || mSpine.pendingCanvasClick != nil {
		t.Fatal("toggleQuickReviewMode must clear CanvasSel and pendingCanvasClick")
	}
	armSelection(mSpine, canvasSurfaceManuscript)
	_, _ = mSpine.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	if mSpine.State().QuickReview || mSpine.State().CanvasSel.active || mSpine.pendingCanvasClick != nil {
		t.Fatal("Esc exiting REVIEW mode must clear CanvasSel and pendingCanvasClick")
	}

	// Resuming a paused scene rewrite into INSERT mode clears CanvasSel.
	mSpine.beginSceneRewrite(false)
	mSpine.pauseSceneRewrite()
	armSelection(mSpine, canvasSurfaceReference)
	mSpine.resumeSceneRewrite()
	if mSpine.State().CanvasSel.active || mSpine.pendingCanvasClick != nil {
		t.Fatal("resumeSceneRewrite must clear CanvasSel and pendingCanvasClick")
	}
	mSpine.discardSceneRewrite()

	// INSERT edit (beginManuscriptEdit) clears CanvasSel.
	armSelection(mSpine, canvasSurfaceManuscript)
	mSpine.beginManuscriptEdit(EditParagraph)
	if mSpine.State().CanvasSel.active || mSpine.pendingCanvasClick != nil {
		t.Fatal("beginManuscriptEdit must clear CanvasSel and pendingCanvasClick")
	}
	mSpine.cancelActiveEdit()

	// Switching scene clears CanvasSel.
	armSelection(mSpine, canvasSurfaceManuscript)
	mSpine.stepScene(1)
	if mSpine.State().CanvasSel.active || mSpine.pendingCanvasClick != nil {
		t.Fatal("stepScene must clear CanvasSel and pendingCanvasClick")
	}

	// Switching view clears CanvasSel.
	armSelection(mSpine, canvasSurfaceManuscript)
	mSpine.setView(ViewBible)
	if mSpine.State().CanvasSel.active || mSpine.pendingCanvasClick != nil {
		t.Fatal("setView must clear CanvasSel and pendingCanvasClick")
	}

	// Switching Bible note clears CanvasSel.
	armSelection(mSpine, canvasSurfaceBible)
	mSpine.moveBibleCursor(1, scopePara)
	if mSpine.State().CanvasSel.active || mSpine.pendingCanvasClick != nil {
		t.Fatal("moveBibleCursor must clear CanvasSel and pendingCanvasClick")
	}

	// Toggling Story Bible Relationships ('x') clears CanvasSel.
	armSelection(mSpine, canvasSurfaceBible)
	linksBefore := mSpine.State().BibleLinksExpanded
	sendKeyRunes(mSpine, "x")
	if mSpine.State().BibleLinksExpanded == linksBefore {
		t.Fatal("expected 'x' in Story Bible view to toggle BibleLinksExpanded")
	}
	if mSpine.State().CanvasSel.active || mSpine.pendingCanvasClick != nil {
		t.Fatal("toggling BibleLinksExpanded via 'x' must clear CanvasSel and pendingCanvasClick")
	}

	// Entering Bible note form edit clears CanvasSel.
	armSelection(mSpine, canvasSurfaceBible)
	mSpine.beginBibleNoteEdit()
	if mSpine.State().CanvasSel.active || mSpine.pendingCanvasClick != nil {
		t.Fatal("beginBibleNoteEdit must clear CanvasSel and pendingCanvasClick")
	}
	mSpine.cancelActiveEdit()
}
