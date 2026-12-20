package studio

import (
	"fmt"
	"strings"

	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
	"charm.land/huh/v2"
	lipgloss "charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/darkliquid/novel/pkg/attribution"
	"github.com/darkliquid/novel/pkg/core"
	"github.com/darkliquid/novel/pkg/storage"
)

const (
	matterWideMinWidth     = 100
	matterListPct          = 34
	matterListMinWidth     = 30
	matterListMaxWidth     = 46
	matterIndexFooterLines = 2
	epigraphFormLines      = 4
	epigraphInsetSpaces    = 3
	epigraphInsetCols      = 6
	epigraphMinWidth       = 20
	epigraphAttrRightPad   = 2
	matterTOCAuto          = "auto"
	matterTOCYes           = "yes"
	matterTOCNo            = "no"
	matterPlacementAuto    = "auto"
	formKeyEpigraphText    = "epigraph_text"
	errPrefixOpenFailed    = "open failed: "
)

func isMatterEditMode(k EditKind) bool {
	switch k {
	case EditMatterProse, EditMatterNew, EditMatterMeta, EditChapterEpigraph:
		return true
	case EditNone, EditParagraph, EditInsertBelow, EditInsertAbove, EditScene, EditSceneClean,
		EditSceneDraft, EditBibleNote, EditSceneSheet:
		return false
	}
	return false
}

func matterTOCBadge(sec core.MatterSection) string {
	switch {
	case sec.PreTOC:
		return "[pre-TOC]"
	case sec.IncludeInTOC:
		return "[TOC]"
	default:
		return "[no-TOC]"
	}
}

func isMatterWideLayout(width, colWidth int, customSet bool) (int, bool) {
	spanW := wideSurfaceWidth(width, colWidth, customSet)
	return spanW, spanW >= matterWideMinWidth
}

func renderMatter(
	pal studioPalette,
	snap *DataSnapshot,
	st ViewState,
	width, colWidth, innerHeight int,
) string {
	if isMatterEditMode(st.EditMode) {
		return centerColumnBlock(renderEditorCard(pal, st, colWidth, innerHeight), colWidth, width)
	}
	if snap == nil || len(snap.Matter) == 0 {
		return renderMatterBlankSlate(pal, width, colWidth, innerHeight)
	}
	if spanW, wide := isMatterWideLayout(width, colWidth, st.CustomWidthSet); wide {
		return renderMatterWide(pal, snap, st, width, spanW, colWidth, innerHeight)
	}
	return renderMatterNarrow(pal, snap, st, width, colWidth, innerHeight)
}

func renderMatterBlankSlate(pal studioPalette, width, colWidth, innerHeight int) string {
	innerW := max(minProseWidth-colMarginPad, colWidth-colMarginPad)
	wrap := func(s string) string { return pal.prose.Width(innerW).Render(s) }
	wrapMuted := func(s string) string { return pal.muted.Width(innerW).Render(s) }

	lines := []string{
		pal.sectionHdr.Render("Front & Back Matter"),
		wrapMuted("Paratext sections live outside 1:Manuscript and never skew narrative word goals or chapter stats."),
		"",
		pal.cursorBar.Render("Front Matter Kinds"),
		wrap(
			"Copyright  •  Dedication  •  Epigraph  •  Foreword  •  Preface  •  Introduction  •  Author's Note  •  Dramatis Personae",
		),
		"",
		pal.cursorBar.Render("Back Matter Kinds"),
		wrap(
			"Afterword  •  Acknowledgments  •  Appendix  •  Glossary  •  About the Author  •  Also by the Author  •  Custom",
		),
		"",
		pal.sectionHdr.Render("Quick Actions"),
		wrap("• n / Space m n / :new-matter — create a front- or back-matter section"),
		wrap("• Space n e / :epigraph       — add or edit an inline per-chapter epigraph"),
	}
	joined := strings.Join(lines, "\n")
	rawLines := strings.Split(joined, "\n")
	maxContentLines := max(1, innerHeight-cardBorderLines)
	if len(rawLines) > maxContentLines {
		rawLines = rawLines[:maxContentLines]
		joined = strings.Join(rawLines, "\n")
	}
	cardH := min(max(1, innerHeight), len(rawLines)+cardBorderLines)
	card := paintSurfaceBox(joined, pal.colors.BgCard, colWidth, cardH, 1, proseGutterWidth)
	return centerColumnBlock(card, colWidth, width)
}

func resolveMatterListWidth(spanW int) int {
	return clampRange(spanW*matterListPct/pctHundred, matterListMinWidth, matterListMaxWidth)
}

func renderMatterWide(
	pal studioPalette,
	snap *DataSnapshot,
	st ViewState,
	width, spanW, colWidth, innerHeight int,
) string {
	leftW := resolveMatterListWidth(spanW)
	rightW := max(minProseWidth, spanW-leftW-proseGutterWidth)
	leftPanel := renderMatterIndexPanel(pal, snap, st, leftW, innerHeight)
	rightPanel := renderMatterProsePanel(pal, snap, st, rightW, colWidth, innerHeight)
	return centerColumnBlock(joinHorizontalPanels(pal, leftPanel, rightPanel), spanW, width)
}

func renderMatterNarrow(
	pal studioPalette,
	snap *DataSnapshot,
	st ViewState,
	width, colWidth, innerHeight int,
) string {
	strip := renderMatterCompactSelector(pal, snap, st, colWidth)
	proseH := max(minProseViewportLines, innerHeight-countLines(strip))
	prosePanel := renderMatterProsePanel(pal, snap, st, colWidth, colWidth, proseH)
	return centerColumnBlock(strip+"\n"+prosePanel, colWidth, width)
}

type matterIndexRow struct {
	text      string
	matterIdx int
}

func buildMatterIndexRows(pal studioPalette, snap *DataSnapshot, activeIdx, innerW int) []matterIndexRow {
	var rows []matterIndexRow
	rows = append(rows, matterIndexRow{
		text:      pal.sectionHdr.Render(fmt.Sprintf("FRONT MATTER (%d)", len(snap.FrontMatter))),
		matterIdx: -1,
	})
	if len(snap.FrontMatter) == 0 {
		rows = append(rows, matterIndexRow{text: pal.muted.Render("  (none)"), matterIdx: -1})
	}
	for i, sec := range snap.FrontMatter {
		rows = append(rows, matterIndexRow{
			text:      formatMatterIndexItem(pal, sec, i == activeIdx, innerW),
			matterIdx: i,
		})
	}
	rows = append(rows, matterIndexRow{text: "", matterIdx: -1})
	rows = append(rows, matterIndexRow{
		text:      pal.sectionHdr.Render(fmt.Sprintf("BACK MATTER (%d)", len(snap.BackMatter))),
		matterIdx: -1,
	})
	if len(snap.BackMatter) == 0 {
		rows = append(rows, matterIndexRow{text: pal.muted.Render("  (none)"), matterIdx: -1})
	}
	frontCount := len(snap.FrontMatter)
	for i, sec := range snap.BackMatter {
		idx := frontCount + i
		rows = append(rows, matterIndexRow{
			text:      formatMatterIndexItem(pal, sec, idx == activeIdx, innerW),
			matterIdx: idx,
		})
	}
	return rows
}

func formatMatterIndexItem(pal studioPalette, sec core.MatterSection, active bool, innerW int) string {
	badge := matterTOCBadge(sec)
	words := fmt.Sprintf("%dw", sec.WordCount)
	right := pal.muted.Render(badge + " " + words)
	rightW := lipgloss.Width(right)
	prefix := "  "
	if active {
		prefix = pal.cursorBar.Render("▌ ")
	}
	titleBudget := max(titleMinRunes, innerW-lipgloss.Width(prefix)-rightW-1)
	title := truncateRunes(sec.Title, titleBudget)
	left := prefix + pal.prose.Render(title)
	if active {
		left = prefix + pal.selectedRow.Render(title)
	}
	row := fullWidthRow(left, right, innerW)
	if active {
		return paintSurfaceRow(row, pal.colors.BgSelected, innerW)
	}
	return row
}

func matterIndexWindow(rows []matterIndexRow, activeIdx, panelH int) (int, int) {
	maxListLines := max(1, panelH-cardBorderLines-matterIndexFooterLines)
	activeRowIdx := 0
	for i, r := range rows {
		if r.matterIdx == activeIdx {
			activeRowIdx = i
			break
		}
	}
	return windowRange(activeRowIdx, len(rows), maxListLines)
}

func renderMatterIndexPanel(
	pal studioPalette,
	snap *DataSnapshot,
	st ViewState,
	panelW, panelH int,
) string {
	innerW := max(1, panelW-colMarginPad)
	activeIdx := clampIndex(st.MatterIdx, len(snap.Matter))
	rows := buildMatterIndexRows(pal, snap, activeIdx, innerW)
	start, end := matterIndexWindow(rows, activeIdx, panelH)

	lines := make([]string, 0, (end-start)+matterIndexFooterLines)
	for i := start; i < end; i++ {
		lines = append(lines, rows[i].text)
	}
	lines = append(lines,
		"",
		pal.muted.Render(truncateRunes("n:new  e:meta  Enter:edit  J/K:move  x:del", innerW)),
	)
	return paintSurfaceBox(strings.Join(lines, "\n"), pal.colors.BgPanel, panelW, panelH, 1, proseGutterWidth)
}

func renderMatterCompactSelector(
	pal studioPalette,
	snap *DataSnapshot,
	st ViewState,
	colWidth int,
) string {
	activeIdx := clampIndex(st.MatterIdx, len(snap.Matter))
	sec := snap.Matter[activeIdx]
	groupLabel := "Front"
	groupPos := activeIdx + 1
	groupTotal := len(snap.FrontMatter)
	if sec.Placement == core.MatterBack {
		groupLabel = "Back"
		groupPos = activeIdx - len(snap.FrontMatter) + 1
		groupTotal = len(snap.BackMatter)
	}
	summary := fmt.Sprintf(
		"%s %d/%d: %s • %s • %dw",
		groupLabel, groupPos, max(1, groupTotal), sec.Title, matterTOCBadge(sec), sec.WordCount,
	)
	left := pal.sectionHdr.Render(truncateRunes(summary, max(titleMinRunes, colWidth-colMarginPad)))
	hint := pal.muted.Render("[/]:switch • n:new • e:meta • Enter:edit")
	return paintSurfaceRow(fullWidthRow(left, hint, colWidth), pal.colors.BgSubBar, colWidth)
}

func renderMatterProsePanel(
	pal studioPalette,
	snap *DataSnapshot,
	st ViewState,
	panelW, colWidth, panelH int,
) string {
	activeIdx := clampIndex(st.MatterIdx, len(snap.Matter))
	sec := snap.Matter[activeIdx]
	innerW := max(minProseWidth-colMarginPad, panelW-colMarginPad)
	readW := min(innerW, max(minProseWidth-colMarginPad, colWidth-colMarginPad))

	pill := fmt.Sprintf("[%s · %s] %s  •  %dw", sec.Placement, sec.Kind, matterTOCBadge(sec), sec.WordCount)
	hdrLines := []string{
		pal.sectionHdr.Render(truncateRunes(sec.Title, readW)),
		pal.muted.Render(truncateRunes(pill, readW)),
	}
	if attr := strings.TrimSpace(sec.Attribution); attr != "" {
		hdrLines = append(hdrLines, pal.muted.Italic(true).Render(truncateRunes("— "+attr, readW)))
	}
	hdrLines = append(hdrLines, pal.muted.Render(strings.Repeat("─", readW)))

	maxInnerH := max(1, panelH-cardBorderLines)
	availH := max(1, maxInnerH-len(hdrLines))
	var body string
	if len(sec.Paragraphs) == 0 {
		body = pal.muted.Width(readW).Render("  (empty section — press Enter or 'i' to write prose)")
	} else {
		pIdx := clampIndex(st.MatterParaIdx, len(sec.Paragraphs))
		proseW := max(minProseWidth-colMarginPad, readW-proseGutterWidth)
		allLines, spans := buildProseParagraphLines(pal, proseBuildOpts{
			Paragraphs: sec.Paragraphs,
			ActiveIdx:  pIdx,
			ProseWidth: proseW,
		})
		vp := viewport.New(viewport.WithWidth(readW), viewport.WithHeight(availH))
		vp.SoftWrap = false
		vp.FillHeight = false
		vp.SetContentLines(allLines)
		if pIdx >= 0 && pIdx < len(spans) {
			sp := spans[pIdx]
			vp.SetYOffset(centeredManuscriptOffset(sp.StartLine, sp.EndLine, availH, len(allLines)))
		}
		body = vp.View()
	}

	content := strings.Join(hdrLines, "\n") + "\n" + body
	if contentLines := strings.Split(content, "\n"); len(contentLines) > maxInnerH {
		content = strings.Join(contentLines[:maxInnerH], "\n")
	}
	if innerW > readW {
		content = centerColumnBlock(content, readW, innerW)
	}
	return paintSurfaceBox(content, pal.colors.BgDetail, panelW, panelH, 1, proseGutterWidth)
}

func renderChapterEpigraphBlock(pal studioPalette, ep *core.ChapterEpigraph, colWidth int) string {
	if ep == nil || strings.TrimSpace(ep.Text) == "" {
		return ""
	}
	text := strings.TrimSpace(ep.Text)
	wrapW := max(epigraphMinWidth, colWidth-epigraphInsetCols)
	epStyle := lipgloss.NewStyle().Italic(true).Foreground(lipgloss.Color(pal.colors.FgMuted))
	wrapped := epStyle.Width(wrapW).Render(text)
	prefix := strings.Repeat(" ", epigraphInsetSpaces)

	var lines []string
	for ln := range strings.SplitSeq(strings.TrimRight(wrapped, "\n"), "\n") {
		lines = append(lines, prefix+ln)
	}
	if attr := strings.TrimSpace(ep.Attribution); attr != "" {
		attrStr := epStyle.Render("— " + attr)
		attrW := max(epigraphMinWidth, colWidth-epigraphAttrRightPad)
		if lipgloss.Width(attrStr) > attrW {
			attrStr = ansi.Truncate(attrStr, attrW, "…")
		}
		lines = append(lines, lipgloss.PlaceHorizontal(attrW, lipgloss.Right, attrStr))
	}
	return strings.Join(lines, "\n")
}

func renderSceneEpigraphSection(pal studioPalette, sv SceneViewData, colWidth int) (string, int) {
	if sv.Scene.SceneInChap != 1 || sv.ChapterEpigraph == nil {
		return "", 0
	}
	block := renderChapterEpigraphBlock(pal, sv.ChapterEpigraph, colWidth)
	if block == "" {
		return "", 0
	}
	return block, countLines(block) + 1
}

type matterNewFormState struct {
	kind        string
	placement   string
	title       string
	attribution string
	form        *huh.Form
}

func matterKindOptions() []huh.Option[string] {
	kinds := core.AllMatterKinds()
	opts := make([]huh.Option[string], 0, len(kinds))
	for _, k := range kinds {
		label := fmt.Sprintf("%s (%s)", core.DefaultMatterTitle(k), k)
		opts = append(opts, huh.NewOption(label, string(k)))
	}
	return opts
}

func newMatterNewFormState(width, height int) *matterNewFormState {
	st := &matterNewFormState{
		kind:      string(core.MatterForeword),
		placement: matterPlacementAuto,
	}
	placementOpts := []huh.Option[string]{
		huh.NewOption("Auto (conventional for kind)", matterPlacementAuto),
		huh.NewOption("Front Matter", string(core.MatterFront)),
		huh.NewOption("Back Matter", string(core.MatterBack)),
	}
	fields := []huh.Field{
		huh.NewSelect[string]().
			Key("kind").
			Title("Kind:").
			Description("Paratext section kind (←/→ to change)").
			Options(matterKindOptions()...).
			Inline(true).
			Height(selectWithDescHeight).
			Value(&st.kind),
		huh.NewSelect[string]().
			Key("placement").
			Title("Placement:").
			Description("Front or back matter, or auto from kind (←/→ to change)").
			Options(placementOpts...).
			Inline(true).
			Height(selectWithDescHeight).
			Value(&st.placement),
		huh.NewInput().
			Key(formKeyTitle).
			Title("Title:").
			Description("Optional heading override (leave blank for default kind title)").
			Placeholder("e.g. Foreword, Note on the Chronology").
			Value(&st.title),
		huh.NewInput().
			Key("attribution").
			Title("Attribution:").
			Description("Optional byline or epigraph source").
			Placeholder("e.g. Dr. Elena Vance").
			Value(&st.attribution),
	}
	st.form = huh.NewForm(huh.NewGroup(fields...)).
		WithKeyMap(buildStudioHuhKeyMap()).
		WithTheme(huh.ThemeFunc(huh.ThemeCharm)).
		WithShowHelp(false).
		WithWidth(width).
		WithHeight(height)
	st.form.Init()
	return st
}

type matterMetaFormState struct {
	id           string
	placement    string
	kind         string
	title        string
	attribution  string
	includeInTOC string
	form         *huh.Form
}

func resolveMatterTOCOption(proj *storage.Project, sec core.MatterSection) string {
	if proj == nil {
		return matterTOCAuto
	}
	for _, e := range proj.ListMatter(sec.Placement) {
		if e.ID == sec.ID {
			if e.IncludeInTOC == nil {
				return matterTOCAuto
			}
			if *e.IncludeInTOC {
				return matterTOCYes
			}
			return matterTOCNo
		}
	}
	return matterTOCAuto
}

func newMatterMetaFormState(proj *storage.Project, sec core.MatterSection, width, height int) *matterMetaFormState {
	st := &matterMetaFormState{
		id:           sec.ID,
		placement:    string(sec.Placement),
		kind:         string(sec.Kind),
		title:        sec.Title,
		attribution:  sec.Attribution,
		includeInTOC: resolveMatterTOCOption(proj, sec),
	}
	placementOpts := []huh.Option[string]{
		huh.NewOption("Front Matter", string(core.MatterFront)),
		huh.NewOption("Back Matter", string(core.MatterBack)),
	}
	tocOpts := []huh.Option[string]{
		huh.NewOption("Auto (default for kind)", matterTOCAuto),
		huh.NewOption("Yes (include in TOC)", matterTOCYes),
		huh.NewOption("No (omit from TOC)", matterTOCNo),
	}
	fields := []huh.Field{
		huh.NewSelect[string]().
			Key("placement").
			Title("Placement:").
			Description("Move section between front and back matter (←/→ to change)").
			Options(placementOpts...).
			Inline(true).
			Height(selectWithDescHeight).
			Value(&st.placement),
		huh.NewSelect[string]().
			Key("kind").
			Title("Kind:").
			Description("Paratext semantic kind (←/→ to change)").
			Options(matterKindOptions()...).
			Inline(true).
			Height(selectWithDescHeight).
			Value(&st.kind),
		huh.NewInput().
			Key(formKeyTitle).
			Title("Title:").
			Description("Heading shown in Studio and exports (blank uses default kind title)").
			Value(&st.title),
		huh.NewInput().
			Key("attribution").
			Title("Attribution:").
			Description("Optional byline or quote source").
			Value(&st.attribution),
		huh.NewSelect[string]().
			Key("include_in_toc").
			Title("Include in TOC:").
			Description("Override whether this section appears in the Table of Contents").
			Options(tocOpts...).
			Inline(true).
			Height(selectWithDescHeight).
			Value(&st.includeInTOC),
	}
	st.form = huh.NewForm(huh.NewGroup(fields...)).
		WithKeyMap(buildStudioHuhKeyMap()).
		WithTheme(huh.ThemeFunc(huh.ThemeCharm)).
		WithShowHelp(false).
		WithWidth(width).
		WithHeight(height)
	st.form.Init()
	return st
}

type chapterEpigraphFormState struct {
	chapterID   string
	chapterNum  int
	text        string
	attribution string
	form        *huh.Form
}

func newChapterEpigraphFormState(sv SceneViewData, width, height int) *chapterEpigraphFormState {
	st := &chapterEpigraphFormState{
		chapterID:  sv.ChapterID,
		chapterNum: sv.ChapterNum,
	}
	if sv.ChapterEpigraph != nil {
		st.text = sv.ChapterEpigraph.Text
		st.attribution = sv.ChapterEpigraph.Attribution
	}
	fields := []huh.Field{
		huh.NewText().
			Key(formKeyEpigraphText).
			Title("Epigraph Text").
			Description("Quote displayed beneath the chapter header (leave blank to clear)").
			Placeholder("e.g. Beware the tide when the brass bell sleeps.").
			Lines(epigraphFormLines).
			ExternalEditor(false).
			Value(&st.text),
		huh.NewInput().
			Key("epigraph_attribution").
			Title("Attribution:").
			Description("Optional quote source or author").
			Placeholder("e.g. Harbour Log, 1884").
			Value(&st.attribution),
	}
	st.form = huh.NewForm(huh.NewGroup(fields...)).
		WithKeyMap(buildStudioHuhKeyMap()).
		WithTheme(huh.ThemeFunc(huh.ThemeCharm)).
		WithShowHelp(false).
		WithWidth(width).
		WithHeight(height)
	st.form.Init()
	return st
}

func (m *Model) beginMatterNewForm() {
	m.confirmDeleteMatterID = ""
	if !m.guardOrClearPausedDraftForForm() {
		return
	}
	m.setView(ViewMatter)
	editSt := m.state
	editSt.EditMode = EditMatterNew
	editSt.DraftPaused = false
	w, h := formDimensionsForState(m.snap, editSt)
	m.clearAllForms()
	m.matterNewForm = newMatterNewFormState(w, h)
	m.state.EditMode = EditMatterNew
	m.state.DraftPaused = false
	m.state.Mode = ModeInsert
	m.state.EditorTitle = "New Front/Back Matter Section"
	m.state.EditorView = m.matterNewForm.form.View()
}

func (m *Model) saveMatterNewForm() bool {
	if m.projectRoot == "" || m.matterNewForm == nil {
		return false
	}
	proj, err := storage.OpenProject(m.projectRoot)
	if err != nil {
		m.state.StatusBanner = errPrefixOpenFailed + err.Error()
		return false
	}
	m.ensureSessionSnapshot(proj)

	var placement core.MatterPlacement
	if m.matterNewForm.placement != matterPlacementAuto {
		placement = core.MatterPlacement(strings.TrimSpace(m.matterNewForm.placement))
	}
	created, err := proj.CreateMatter(placement, core.MatterEntry{
		Kind:        core.MatterKind(strings.TrimSpace(m.matterNewForm.kind)),
		Title:       strings.TrimSpace(m.matterNewForm.title),
		Attribution: strings.TrimSpace(m.matterNewForm.attribution),
	}, "", true)
	if err != nil {
		m.state.StatusBanner = "create matter failed: " + err.Error()
		return false
	}
	m.forceReloadSnapshot()
	m.setView(ViewMatter)
	if idx := m.snap.FindMatterIndex(created.ID); idx >= 0 {
		m.state.MatterIdx = idx
	}
	m.state.MatterParaIdx = 0
	m.state.StatusBanner = "created matter: " + created.Title
	return true
}

func (m *Model) beginMatterMetaForm() {
	m.confirmDeleteMatterID = ""
	if !m.guardOrClearPausedDraftForForm() {
		return
	}
	if m.snap == nil || len(m.snap.Matter) == 0 {
		m.state.StatusBanner = "no matter section to edit"
		return
	}
	sec := m.snap.Matter[clampIndex(m.state.MatterIdx, len(m.snap.Matter))]
	if !m.acquireEditLease("matter:" + sec.ID) {
		return
	}
	m.setView(ViewMatter)
	editSt := m.state
	editSt.EditMode = EditMatterMeta
	editSt.DraftPaused = false
	w, h := formDimensionsForState(m.snap, editSt)
	m.clearAllForms()
	m.matterMetaForm = newMatterMetaFormState(m.snap.Project, sec, w, h)
	m.state.EditMode = EditMatterMeta
	m.state.DraftPaused = false
	m.state.Mode = ModeInsert
	m.state.EditorTitle = fmt.Sprintf("Matter Metadata: %s (%s)", sec.Title, sec.ID)
	m.state.EditorView = m.matterMetaForm.form.View()
}

func (m *Model) saveMatterMetaForm() {
	if m.projectRoot == "" || m.matterMetaForm == nil {
		return
	}
	proj, err := storage.OpenProject(m.projectRoot)
	if err != nil {
		m.state.StatusBanner = errPrefixOpenFailed + err.Error()
		return
	}
	m.ensureSessionSnapshot(proj)

	var includePtr *bool
	switch m.matterMetaForm.includeInTOC {
	case matterTOCYes:
		v := true
		includePtr = &v
	case matterTOCNo:
		v := false
		includePtr = &v
	}

	saved, err := proj.UpdateMatterMeta(
		m.matterMetaForm.id,
		core.MatterPlacement(strings.TrimSpace(m.matterMetaForm.placement)),
		core.MatterKind(strings.TrimSpace(m.matterMetaForm.kind)),
		m.matterMetaForm.title,
		m.matterMetaForm.attribution,
		includePtr,
	)
	if err != nil {
		m.state.StatusBanner = "update matter failed: " + err.Error()
		return
	}
	m.forceReloadSnapshot()
	if idx := m.snap.FindMatterIndex(saved.ID); idx >= 0 {
		m.state.MatterIdx = idx
	}
	m.state.StatusBanner = "updated matter: " + saved.Title
}

func (m *Model) beginChapterEpigraphForm() {
	m.confirmDeleteMatterID = ""
	if !m.guardOrClearPausedDraftForForm() {
		return
	}
	if m.snap == nil || len(m.snap.Scenes) == 0 {
		m.state.StatusBanner = "no active chapter for epigraph"
		return
	}
	sIdx := clampIndex(m.state.SceneIdx, len(m.snap.Scenes))
	if m.state.View == ViewOutline {
		sIdx = clampIndex(m.state.OutlineIdx, len(m.snap.Scenes))
	}
	sv := m.snap.Scenes[sIdx]
	if !m.acquireEditLease(sv.ChapterID) {
		return
	}
	editSt := m.state
	editSt.EditMode = EditChapterEpigraph
	editSt.DraftPaused = false
	w, h := formDimensionsForState(m.snap, editSt)
	m.clearAllForms()
	m.chapterEpigraphForm = newChapterEpigraphFormState(sv, w, h)
	m.state.EditMode = EditChapterEpigraph
	m.state.DraftPaused = false
	m.state.Mode = ModeInsert
	m.state.EditorTitle = fmt.Sprintf("Chapter %d Epigraph: %s", sv.ChapterNum, sv.ChapterTitle)
	m.state.EditorView = m.chapterEpigraphForm.form.View()
}

func (m *Model) saveChapterEpigraphForm() {
	if m.projectRoot == "" || m.chapterEpigraphForm == nil {
		return
	}
	proj, err := storage.OpenProject(m.projectRoot)
	if err != nil {
		m.state.StatusBanner = errPrefixOpenFailed + err.Error()
		return
	}
	m.ensureSessionSnapshot(proj)

	ep := core.ChapterEpigraph{
		Text:        strings.TrimSpace(m.chapterEpigraphForm.text),
		Attribution: strings.TrimSpace(m.chapterEpigraphForm.attribution),
	}
	if err := proj.SetChapterEpigraph(m.chapterEpigraphForm.chapterID, ep); err != nil {
		m.state.StatusBanner = "save epigraph failed: " + err.Error()
		return
	}
	chNum := m.chapterEpigraphForm.chapterNum
	m.forceReloadSnapshot()
	if ep.Text == "" {
		m.state.StatusBanner = fmt.Sprintf("cleared epigraph on Ch %d", chNum)
	} else {
		m.state.StatusBanner = fmt.Sprintf("saved epigraph on Ch %d", chNum)
	}
}

func (m *Model) beginMatterProseEdit() tea.Cmd {
	m.confirmDeleteMatterID = ""
	if !m.guardOrClearPausedDraftForForm() {
		return nil
	}
	if m.snap == nil || len(m.snap.Matter) == 0 {
		m.state.StatusBanner = "no matter section to edit (press n to create)"
		return nil
	}
	sec := m.snap.Matter[clampIndex(m.state.MatterIdx, len(m.snap.Matter))]
	if !m.acquireEditLease("matter:" + sec.ID) {
		return nil
	}
	m.configureEditorSize(m.state.Width, m.state.Height, m.state.ColumnWidth)

	initial := matterSectionToMarkdown(m.snap.Project, sec)
	m.editor.Placeholder = "Write front/back matter prose (Markdown supported). Ctrl+S to save, Esc to cancel."
	m.editorOriginal = initial
	m.editingMatterID = sec.ID
	m.editingMatterBeforePlain = sec.PlainText
	m.confirmEscSingle = false
	m.editor.SetValue(initial)
	m.editor.MoveToEnd()
	cmd := m.editor.Focus()
	m.state.EditMode = EditMatterProse
	m.state.DraftPaused = false
	m.state.EditorDirty = false
	m.state.Mode = ModeInsert
	m.state.EditorTitle = fmt.Sprintf("Editing Matter: %s (%s)", sec.Title, sec.Kind)
	m.state.EditorView = m.editor.View()
	m.state.HasEditorLivePlain = false
	m.state.EditorLivePlain = ""
	return cmd
}

func matterSectionToMarkdown(proj *storage.Project, sec core.MatterSection) string {
	if proj != nil && proj.ProseFormat() == core.ProseFormatMarkdown {
		return strings.TrimRight(sec.RawContent, "\n")
	}
	if strings.TrimSpace(sec.RawContent) == "" {
		return ""
	}
	md, err := storage.NEOHTMLToMarkdown(sec.RawContent)
	if err == nil && strings.TrimSpace(md) != "" {
		return strings.TrimRight(md, "\n")
	}
	return sec.PlainText
}

func (m *Model) saveMatterProseEdit() {
	if m.projectRoot == "" {
		return
	}
	targetID := m.editingMatterID
	beforePlain := m.editingMatterBeforePlain
	if targetID == "" {
		if m.snap == nil || len(m.snap.Matter) == 0 {
			return
		}
		sec := m.snap.Matter[clampIndex(m.state.MatterIdx, len(m.snap.Matter))]
		targetID = sec.ID
		beforePlain = sec.PlainText
	}
	proj, err := storage.OpenProject(m.projectRoot)
	if err != nil {
		m.state.StatusBanner = errPrefixOpenFailed + err.Error()
		return
	}
	m.ensureSessionSnapshot(proj)

	saved, err := proj.SaveMatter(targetID, m.editor.Value(), true)
	if err != nil {
		m.state.StatusBanner = "save matter failed: " + err.Error()
		return
	}
	author := attribution.ResolveAuthor(proj, "")
	_, _ = attribution.RecordDiff(
		proj,
		"matter:"+targetID,
		beforePlain,
		saved.PlainText,
		author,
		"studio",
		attribution.ModeHuman,
	)
	m.forceReloadSnapshot()
	if idx := m.snap.FindMatterIndex(targetID); idx >= 0 {
		m.state.MatterIdx = idx
	}
	m.clampActiveMatterParaIdx()
	m.state.StatusBanner = "saved matter: " + saved.Title
}

func (m *Model) moveActiveMatter(delta int) {
	m.confirmDeleteMatterID = ""
	if !m.guardOrClearPausedDraftForForm() {
		return
	}
	if m.snap == nil || len(m.snap.Matter) == 0 || m.projectRoot == "" {
		return
	}
	sec := m.snap.Matter[clampIndex(m.state.MatterIdx, len(m.snap.Matter))]
	if !m.acquireEditLease("matter:" + sec.ID) {
		return
	}
	defer m.releaseEditLease()

	proj, err := storage.OpenProject(m.projectRoot)
	if err != nil {
		m.state.StatusBanner = errPrefixOpenFailed + err.Error()
		return
	}
	m.ensureSessionSnapshot(proj)
	if _, err := proj.MoveMatter(sec.ID, delta); err != nil {
		m.state.StatusBanner = "move matter failed: " + err.Error()
		return
	}
	m.forceReloadSnapshot()
	if idx := m.snap.FindMatterIndex(sec.ID); idx >= 0 {
		m.state.MatterIdx = idx
	}
	m.state.StatusBanner = fmt.Sprintf("moved %q", sec.Title)
}

func (m *Model) confirmOrDeleteActiveMatter() {
	if !m.guardOrClearPausedDraftForForm() {
		return
	}
	if m.snap == nil || len(m.snap.Matter) == 0 || m.projectRoot == "" {
		m.confirmDeleteMatterID = ""
		m.state.StatusBanner = "no matter section to delete"
		return
	}
	sec := m.snap.Matter[clampIndex(m.state.MatterIdx, len(m.snap.Matter))]
	if m.confirmDeleteMatterID != sec.ID {
		m.confirmDeleteMatterID = sec.ID
		m.state.StatusBanner = fmt.Sprintf("Press x again to delete %q (%s)", sec.Title, sec.ID)
		return
	}
	m.confirmDeleteMatterID = ""
	if !m.acquireEditLease("matter:" + sec.ID) {
		return
	}
	defer m.releaseEditLease()

	proj, err := storage.OpenProject(m.projectRoot)
	if err != nil {
		m.state.StatusBanner = errPrefixOpenFailed + err.Error()
		return
	}
	m.ensureSessionSnapshot(proj)
	if err := proj.DeleteMatter(sec.ID); err != nil {
		m.state.StatusBanner = "delete matter failed: " + err.Error()
		return
	}
	m.forceReloadSnapshot()
	m.state.MatterIdx = clampIndex(m.state.MatterIdx, len(m.snap.Matter))
	m.state.MatterParaIdx = 0
	m.state.StatusBanner = fmt.Sprintf("deleted matter %q", sec.Title)
}

func (m *Model) activeMatterID() string {
	if m.snap == nil || len(m.snap.Matter) == 0 {
		return ""
	}
	return m.snap.Matter[clampIndex(m.state.MatterIdx, len(m.snap.Matter))].ID
}

func (m *Model) restoreMatterSelection(prevID string) {
	if m.snap == nil || len(m.snap.Matter) == 0 {
		m.state.MatterIdx = 0
		m.state.MatterParaIdx = 0
		return
	}
	if prevID != "" {
		if idx := m.snap.FindMatterIndex(prevID); idx >= 0 {
			m.state.MatterIdx = idx
			m.clampActiveMatterParaIdx()
			return
		}
	}
	m.state.MatterIdx = clampIndex(m.state.MatterIdx, len(m.snap.Matter))
	m.clampActiveMatterParaIdx()
}

func (m *Model) stepMatter(delta int) {
	m.confirmDeleteMatterID = ""
	m.state.StatusBanner = ""
	if m.snap == nil || len(m.snap.Matter) == 0 {
		return
	}
	m.state.MatterIdx = clampIndex(m.state.MatterIdx+delta, len(m.snap.Matter))
	m.state.MatterParaIdx = 0
}

func (m *Model) stepMatterPara(delta int) {
	m.confirmDeleteMatterID = ""
	if m.snap == nil || len(m.snap.Matter) == 0 {
		return
	}
	sec := m.snap.Matter[clampIndex(m.state.MatterIdx, len(m.snap.Matter))]
	if len(sec.Paragraphs) == 0 {
		m.state.MatterParaIdx = 0
		return
	}
	m.state.MatterParaIdx = clampIndex(m.state.MatterParaIdx+delta, len(sec.Paragraphs))
}

func (m *Model) clampActiveMatterParaIdx() {
	if m.snap == nil || len(m.snap.Matter) == 0 {
		m.state.MatterParaIdx = 0
		return
	}
	sec := m.snap.Matter[clampIndex(m.state.MatterIdx, len(m.snap.Matter))]
	m.state.MatterParaIdx = clampIndex(m.state.MatterParaIdx, len(sec.Paragraphs))
}

func (m *Model) moveMatterCursor(delta int, scope moveScope) {
	m.confirmDeleteMatterID = ""
	if m.snap == nil || len(m.snap.Matter) == 0 {
		return
	}
	switch scope {
	case scopeScene, scopeChapter, scopeAct:
		m.stepMatter(delta)
	case scopeNovelEdge:
		m.state.MatterIdx = edgeIndex(delta, len(m.snap.Matter))
		m.state.MatterParaIdx = 0
	case scopeSceneEdge:
		sec := m.snap.Matter[clampIndex(m.state.MatterIdx, len(m.snap.Matter))]
		m.state.MatterParaIdx = edgeIndex(delta, len(sec.Paragraphs))
	case scopePara, scopePage:
		m.stepMatterPara(delta)
	}
}

func (m *Model) handleMatterLocalKey(msg tea.KeyPressMsg) bool {
	keyStr := normalizeKeyToken(msg.String())
	if keyStr != "x" {
		m.confirmDeleteMatterID = ""
	}
	switch keyStr {
	case "n":
		m.beginMatterNewForm()
		return true
	case "e":
		m.beginMatterMetaForm()
		return true
	case "J":
		m.moveActiveMatter(1)
		return true
	case "K":
		m.moveActiveMatter(-1)
		return true
	case "x":
		m.confirmOrDeleteActiveMatter()
		return true
	case "]", keyNameRight:
		m.stepMatter(1)
		return true
	case "[", keyNameLeft:
		m.stepMatter(-1)
		return true
	default:
		return false
	}
}

func (m *Model) handleMatterWheel(delta int) {
	m.confirmDeleteMatterID = ""
	if m.snap == nil || len(m.snap.Matter) == 0 {
		return
	}
	sec := m.snap.Matter[clampIndex(m.state.MatterIdx, len(m.snap.Matter))]
	if len(sec.Paragraphs) > 1 {
		m.stepMatterPara(delta)
		return
	}
	m.stepMatter(delta)
}

func (m *Model) handleMatterClick(x, relY int, pal studioPalette, width, colWidth, innerHeight int) bool {
	m.confirmDeleteMatterID = ""
	if m.snap == nil || len(m.snap.Matter) == 0 {
		return false
	}
	spanW, wide := isMatterWideLayout(width, colWidth, m.state.CustomWidthSet)
	if !wide {
		return false
	}
	leftPad := centeredSpanLeftPad(width, spanW)
	leftW := resolveMatterListWidth(spanW)
	if x < leftPad || x >= leftPad+leftW {
		return false
	}
	activeIdx := clampIndex(m.state.MatterIdx, len(m.snap.Matter))
	rows := buildMatterIndexRows(pal, m.snap, activeIdx, max(1, leftW-colMarginPad))
	start, end := matterIndexWindow(rows, activeIdx, innerHeight)
	rowIdx := relY - panelPadTopRows
	if rowIdx < 0 || rowIdx >= end-start {
		return false
	}
	target := rows[start+rowIdx].matterIdx
	if target < 0 {
		return false
	}
	m.state.MatterIdx = target
	m.state.MatterParaIdx = 0
	m.state.StatusBanner = ""
	return true
}
