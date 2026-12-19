package studio

import (
	"fmt"
	"strings"
	"unicode"

	tea "charm.land/bubbletea/v2"
	lipgloss "charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/darkliquid/novel/pkg/storage"
)

const (
	draftScenePlaceholder = "Start writing… (1 blank = ¶ · 2 blanks or *** = scene break · " +
		"3+ blanks or # Title = chapter break)"
	ghostSceneBreakLabel      = "── scene break ──"
	ghostChapterBreakLabel    = "══ chapter break ══"
	ghostChapterBreakPrefix   = "══ chapter break: "
	ghostChapterBreakSuffix   = " ══"
	draftBreakSummaryPartsCap = 3
)

func (m *Model) beginSceneDraft() tea.Cmd {
	if m.snap == nil || len(m.snap.Scenes) == 0 {
		return nil
	}
	sIdx := clampIndex(m.state.SceneIdx, len(m.snap.Scenes))
	sv := m.snap.Scenes[sIdx]
	if m.state.DraftPaused && isFullSceneEditMode(m.state.EditMode) {
		if m.draftSceneID == sv.Scene.ID {
			return m.resumeSceneRewrite()
		}
		if m.state.EditorDirty {
			m.state.StatusBanner = pausedDraftClobberGuardBanner
			return nil
		}
	}
	if !m.acquireEditLease(sv.ChapterID) {
		return nil
	}
	m.capturePreEditChapter(sv.ChapterID)
	m.state.View = ViewManuscript
	m.configureEditorSize(m.state.Width, m.state.Height, m.state.ColumnWidth)

	initial := serializeSceneMarkdown(sv.Scene)
	title := fmt.Sprintf("Drafting Scene %d.%d", sv.ChapterNum, sv.Scene.SceneInChap)
	if scTitle := strings.TrimSpace(sv.Scene.Title); scTitle != "" {
		title += " · " + scTitle
	}
	if strings.TrimSpace(initial) == "" {
		m.editor.Placeholder = draftScenePlaceholder
	} else {
		m.editor.Placeholder = ""
	}

	m.editorOriginal = initial
	m.draftSceneID = sv.Scene.ID
	m.confirmEscSingle = false
	m.editor.SetValue(initial)
	m.editor.MoveToEnd()
	cmd := m.editor.Focus()
	m.state.EditMode = EditSceneDraft
	m.state.DraftPaused = false
	m.state.EditorDirty = false
	m.state.Mode = ModeInsert
	m.state.EditorTitle = title
	m.state.StatusBanner = ""
	if m.state.SplitOpen {
		m.state.FocusPane = PaneRight
		m.refreshRefBaseline()
	}
	m.updateEditorLivePreview()
	return cmd
}

func (m *Model) renderLiveEditorView() string {
	raw := m.editor.Value()
	summary := storage.InspectDraftBreaks(raw)
	return m.renderLiveEditorViewWithSummary(raw, summary)
}

func (m *Model) renderLiveEditorViewWithSummary(raw string, summary storage.DraftBreakSummary) string {
	baseView := m.editor.View()
	if len(summary.Annotations) == 0 {
		return baseView
	}
	pal := newPalette(m.state.Width, m.state.Theme)
	return renderEditorViewWithBreakGuides(
		pal,
		raw,
		baseView,
		m.editor.Width(),
		m.editor.ScrollYOffset(),
		m.editor.Line(),
		summary.Annotations,
	)
}

func formatDraftBreakSummary(s storage.DraftBreakSummary) string {
	parts := make([]string, 0, draftBreakSummaryPartsCap)
	if s.LeadingChapterTitle != "" {
		parts = append(parts, "rename ch")
	}
	if s.ExtraScenes > 0 {
		parts = append(parts, pluralizeDraftUnit(s.ExtraScenes, "scene"))
	}
	if s.ExtraChapters > 0 {
		parts = append(parts, pluralizeDraftUnit(s.ExtraChapters, "chapter"))
	}
	if len(parts) == 0 {
		return ""
	}
	return "[→ " + strings.Join(parts, " · ") + "]"
}

func pluralizeDraftUnit(n int, singular string) string {
	if n == 1 {
		return fmt.Sprintf("+%d %s", n, singular)
	}
	return fmt.Sprintf("+%d %ss", n, singular)
}

func renderEditorViewWithBreakGuides(
	pal studioPalette,
	raw, baseView string,
	width, scrollY, cursorLogicalRow int,
	annots []storage.DraftBreakAnnotation,
) string {
	if len(annots) == 0 || width <= 0 || baseView == "" {
		return baseView
	}
	logicalStartVisRow := computeLogicalStartVisRows(raw, width)
	viewLines := strings.Split(baseView, "\n")
	changed := false
	for _, a := range annots {
		if a.Line == cursorLogicalRow || a.Line < 0 || a.Line >= len(logicalStartVisRow) {
			continue
		}
		visRow := logicalStartVisRow[a.Line] - scrollY
		if visRow < 0 || visRow >= len(viewLines) {
			continue
		}
		if strings.TrimSpace(ansi.Strip(viewLines[visRow])) != "" {
			continue
		}
		label := formatGhostBreakLabel(a, width)
		if label == "" {
			continue
		}
		viewLines[visRow] = lipgloss.PlaceHorizontal(width, lipgloss.Center, pal.muted.Render(label))
		changed = true
	}
	if !changed {
		return baseView
	}
	return strings.Join(viewLines, "\n")
}

func computeLogicalStartVisRows(raw string, width int) []int {
	norm := strings.ReplaceAll(strings.ReplaceAll(raw, "\r\n", "\n"), "\r", "\n")
	lines := strings.Split(norm, "\n")
	starts := make([]int, len(lines))
	visRow := 0
	for i, line := range lines {
		starts[i] = visRow
		visRow += textareaVisualRowCount(line, width)
	}
	return starts
}

func textareaVisualRowCount(line string, width int) int {
	if width <= 0 || line == "" {
		return 1
	}
	rows := 1
	curW := 0
	var word []rune
	for _, r := range line {
		if unicode.IsSpace(r) {
			wordW := ansi.StringWidth(string(word))
			if curW+wordW+1 > width {
				rows++
				curW = wordW + 1
			} else {
				curW += wordW + 1
			}
			word = word[:0]
			continue
		}
		word = append(word, r)
		wordW := ansi.StringWidth(string(word))
		lastW := ansi.StringWidth(string(r))
		if wordW+lastW > width {
			if curW > 0 {
				rows++
			}
			curW = wordW
			word = word[:0]
		}
	}
	if curW+ansi.StringWidth(string(word)) >= width {
		rows++
	}
	return rows
}

func formatGhostBreakLabel(a storage.DraftBreakAnnotation, width int) string {
	var label string
	switch a.Kind {
	case storage.DraftBreakScene:
		label = ghostSceneBreakLabel
	case storage.DraftBreakChapter:
		label = ghostChapterBreakLabel
		if title := strings.TrimSpace(a.Title); title != "" {
			cand := ghostChapterBreakPrefix + title + ghostChapterBreakSuffix
			if ansi.StringWidth(cand) <= width {
				label = cand
			}
		}
	case storage.DraftBreakNone:
		return ""
	}
	if ansi.StringWidth(label) > width {
		return ansi.Truncate(label, width, "")
	}
	return label
}

func renderBlankSlateGuide(pal studioPalette, sv SceneViewData, st ViewState, colWidth int) string {
	innerW := max(1, colWidth-proseGutterWidth*bibleColSplitDivisor)
	heading := fmt.Sprintf("Blank Scene %d.%d — Ready to Draft", sv.ChapterNum, sv.Scene.SceneInChap)
	if title := strings.TrimSpace(sv.Scene.Title); title != "" {
		heading = fmt.Sprintf("Blank Scene %d.%d (%s) — Ready to Draft", sv.ChapterNum, sv.Scene.SceneInChap, title)
	}
	divider := pal.muted.Render(strings.Repeat("─", innerW))
	startHint := strings.TrimSpace(emptyScenePrompt(st))
	startKeys := "Enter / i / A"
	structLine1 := "  " + pal.cursorBar.Render("Space n s") + " " + pal.muted.Render("(:new-scene)") + "    " +
		pal.cursorBar.Render("Space n c") + " " + pal.muted.Render("(:new-chapter)")
	structLine2 := "  " + pal.cursorBar.Render("Space n r") + " " + pal.muted.Render("(:rename)") + "       " +
		pal.cursorBar.Render("Space n t") + " " + pal.muted.Render("(:rename-scene)")
	if !isModalPreset(st) {
		startKeys = "E / o / A"
		structLine1 = "  " + pal.cursorBar.Render("S") + " " + pal.muted.Render("(:new-scene)") + "            " +
			pal.cursorBar.Render(":new-chapter")
		structLine2 = "  " + pal.cursorBar.Render(":rename") + "                  " +
			pal.cursorBar.Render(":rename-scene")
	}
	lines := []string{
		pal.sectionHdr.Render(heading),
		pal.muted.Render(startHint),
		divider,
		pal.sectionHdr.Render("Start writing"),
		"  " + pal.cursorBar.Render(startKeys) + "   " +
			pal.prose.Render("Continuous drafting in place (Ctrl+S saves)"),
		"",
		pal.sectionHdr.Render("Inline breaks while drafting"),
		"  " + pal.cursorBar.Render("Enter×2 (1 blank line)") + "           " +
			pal.prose.Render("New paragraph"),
		"  " + pal.cursorBar.Render("Enter×3 (2 blank lines) or ***") + "   " +
			pal.prose.Render("New scene break"),
		"  " + pal.cursorBar.Render("Enter×4 (3+ blank lines) or # H1") + " " +
			pal.prose.Render("New chapter break (## Title = scene)"),
		"",
		pal.sectionHdr.Render("Structure shortcuts"),
		structLine1,
		structLine2,
	}
	return paintSurfaceBox(strings.Join(lines, "\n"), pal.colors.BgCard, colWidth, 0, 1, proseGutterWidth)
}

func renderEmptyProjectBlankSlateGuide(pal studioPalette, colWidth int) string {
	innerW := max(1, colWidth-proseGutterWidth*bibleColSplitDivisor)
	divider := pal.muted.Render(strings.Repeat("─", innerW))
	lines := []string{
		pal.sectionHdr.Render("Fresh Manuscript — Ready to Begin"),
		pal.muted.Render("No chapters or scenes exist in this project yet."),
		divider,
		"  " + pal.cursorBar.Render("Space n c") + " " + pal.muted.Render("or") + " " +
			pal.cursorBar.Render(":new-chapter") + "   " + pal.prose.Render("Create your first chapter"),
		"  " + pal.cursorBar.Render("Space n n") + " " + pal.muted.Render("or") + " " +
			pal.cursorBar.Render(":new-note") + "      " + pal.prose.Render("Add a Story Bible note"),
		"  " + pal.cursorBar.Render("Ctrl+P") + "                        " +
			pal.prose.Render("Open Command Palette"),
	}
	return paintSurfaceBox(strings.Join(lines, "\n"), pal.colors.BgCard, colWidth, 0, 1, proseGutterWidth)
}
