package studio

import (
	"slices"
	"strings"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"charm.land/huh/v2"
	lipgloss "charm.land/lipgloss/v2"

	"github.com/darkliquid/novel/pkg/core"
)

const (
	bibleFormNotesLines    = 5
	sceneFormSynopsisLines = 4
	formMinHeight          = 10
	formFieldRowCost       = 4
	formSelectExtraLines   = 1
	selectWithDescHeight   = 3
	formMinWidth           = 40
	keyNameTab             = "tab"
	keyNameShiftTab        = "shift+tab"
	formKeyTitle           = "title"
	formKeyType            = "type"
	formKeyBody            = "body"
	formKeySynopsis        = "synopsis"
)

type bibleFormState struct {
	orig           core.Note
	title          string
	noteType       string
	aliases        string
	contextAliases string
	inject         bool
	fieldValues    map[string]*string
	extraKeys      []string
	body           string
	form           *huh.Form
}

func formDimensionsForState(snap *DataSnapshot, st ViewState) (int, int) {
	_, width, colWidth, innerHeight := measureInnerHeight(snap, st)
	targetW := colWidth
	if (st.View == ViewBible && st.EditMode == EditBibleNote) ||
		(st.View == ViewOutline && st.EditMode == EditSceneSheet) {
		targetW = wideSurfaceWidth(width, colWidth, st.CustomWidthSet)
	}
	innerW := max(formMinWidth, targetW-editorCardChrome)
	formH := max(formMinHeight, innerHeight-formCardChromeLines)
	return innerW, formH
}

func buildStudioHuhKeyMap() *huh.KeyMap {
	km := huh.NewDefaultKeyMap()
	km.Quit = key.NewBinding(key.WithDisabled())
	km.Text.Editor = key.NewBinding(key.WithDisabled())
	km.Text.NewLine = key.NewBinding(key.WithKeys(keyNameEnter, "ctrl+j"), key.WithHelp("enter", "new line"))
	km.Text.Next = key.NewBinding(key.WithKeys(keyNameTab), key.WithHelp("tab", "next"))
	km.Text.Prev = key.NewBinding(key.WithKeys(keyNameShiftTab), key.WithHelp("shift+tab", "back"))
	km.Text.Submit = key.NewBinding(key.WithKeys("ctrl+s"), key.WithHelp("ctrl+s", "save"))
	return km
}

func newBibleFormState(n core.Note, width, height int, focusBody bool) *bibleFormState {
	nt := string(n.Type)
	if !core.ValidNoteType(n.Type) {
		nt = string(core.NoteTypeCharacter)
	}
	fieldVals := make(map[string]*string)
	known := make(map[string]bool)
	for _, spec := range ArchetypeFormFields(core.NoteType(nt)) {
		known[spec.Key] = true
		v := strings.TrimSpace(n.Fields[spec.Key])
		fieldVals[spec.Key] = &v
	}
	var extraKeys []string
	for k, rawVal := range n.Fields {
		if k == "source" || k == "first_scene" || k == "mentions" {
			continue
		}
		v := strings.TrimSpace(rawVal)
		fieldVals[k] = &v
		if !known[k] {
			extraKeys = append(extraKeys, k)
		}
	}
	slices.Sort(extraKeys)

	b := &bibleFormState{
		orig:           n,
		title:          n.Title,
		noteType:       nt,
		aliases:        strings.Join(n.Aliases, ", "),
		contextAliases: strings.Join(n.ContextualAliases, ", "),
		inject:         n.InjectInContext,
		fieldValues:    fieldVals,
		extraKeys:      extraKeys,
		body:           strings.TrimSpace(n.Body),
	}
	focusKey := ""
	if focusBody {
		focusKey = formKeyBody
	}
	b.rebuildForm(width, height, focusKey)
	return b
}

func (b *bibleFormState) ensureFieldPtr(keyName string) *string {
	if ptr, ok := b.fieldValues[keyName]; ok && ptr != nil {
		return ptr
	}
	var empty string
	b.fieldValues[keyName] = &empty
	return &empty
}

func (b *bibleFormState) baseFields() []huh.Field {
	typeOpts := make([]huh.Option[string], 0, len(core.AllNoteTypes))
	for _, nt := range core.AllNoteTypes {
		typeOpts = append(typeOpts, huh.NewOption(string(nt), string(nt)))
	}
	return []huh.Field{
		huh.NewInput().
			Key(formKeyTitle).
			Title("Title:").
			Description("Canonical display name matched in manuscript prose and entity cards").
			Placeholder("e.g. Clara Vance, Blackwood Station, The Iron Guild").
			Value(&b.title),
		huh.NewSelect[string]().
			Key(formKeyType).
			Title("Type:").
			Description("Entity archetype—selects form fields and prose highlight color (←/→ to change)").
			Options(typeOpts...).
			Inline(true).
			Height(selectWithDescHeight).
			Value(&b.noteType),
		huh.NewInput().
			Key("aliases").
			Title("Aliases:").
			Description("Comma-separated nicknames or alternate names auto-linked anywhere in prose").
			Placeholder("e.g. Watchmaker, Inspector Vance, Old Blackwood").
			Value(&b.aliases),
		huh.NewInput().
			Key("context_aliases").
			Title("Context Aliases:").
			Description("Titles or epithets linked only when this entity is already in the scene").
			Placeholder("e.g. the horologist, the landlord, her workshop").
			Value(&b.contextAliases),
		huh.NewConfirm().
			Key("inject").
			Title("Inject in AI Context:").
			Description("Always include this entity in AI drafting context even when unmentioned").
			Affirmative("Yes").
			Negative("No").
			WithButtonAlignment(lipgloss.Left).
			Value(&b.inject),
	}
}

func (b *bibleFormState) rebuildForm(width, height int, focusKey string) {
	specs := ArchetypeFormFields(core.NoteType(b.noteType))
	fields := b.baseFields()

	seen := make(map[string]bool, len(specs))
	for _, sp := range specs {
		seen[sp.Key] = true
		fields = append(fields, huh.NewInput().
			Key("field:"+sp.Key).
			Title(sp.Label+":").
			Description(sp.Description).
			Placeholder(sp.Placeholder).
			Value(b.ensureFieldPtr(sp.Key)))
	}
	for _, k := range b.extraKeys {
		if seen[k] {
			continue
		}
		fields = append(fields, huh.NewInput().
			Key("field:"+k).
			Title(k+":").
			Description("Custom metadata attribute stored in this note's frontmatter").
			Placeholder("Enter value for "+k).
			Value(b.ensureFieldPtr(k)))
	}

	precedingLines := len(fields)*formFieldRowCost + formSelectExtraLines
	notesLines := max(bibleFormNotesLines, height-precedingLines)
	fields = append(fields, huh.NewText().
		Key(formKeyBody).
		Title("Notes / Dossier").
		Description("Free-form canon, biography, continuity rules, and notes (Markdown supported)").
		Lines(notesLines).
		Placeholder("Write background notes, relationships, and continuity reminders here...").
		ExternalEditor(false).
		Value(&b.body))

	b.form = huh.NewForm(huh.NewGroup(fields...)).
		WithKeyMap(buildStudioHuhKeyMap()).
		WithTheme(huh.ThemeFunc(huh.ThemeCharm)).
		WithShowHelp(false).
		WithWidth(width).
		WithHeight(height)
	b.form.Init()
	focusFormField(b.form, focusKey, len(fields))
}

func (b *bibleFormState) toNote() core.Note {
	out := b.orig
	if trimmed := strings.TrimSpace(b.title); trimmed != "" {
		out.Title = trimmed
	}
	candType := core.NoteType(strings.ToLower(strings.TrimSpace(b.noteType)))
	if core.ValidNoteType(candType) {
		out.Type = candType
	}
	out.Aliases = splitCommaTrimmed(b.aliases)
	out.ContextualAliases = splitCommaTrimmed(b.contextAliases)
	out.InjectInContext = b.inject
	out.Body = strings.TrimSpace(b.body)

	out.Fields = copyNonFormMetaFields(b.orig.Fields)
	for _, sp := range ArchetypeFormFields(out.Type) {
		if ptr := b.fieldValues[sp.Key]; ptr != nil {
			if val := strings.TrimSpace(*ptr); val != "" {
				out.Fields[sp.Key] = val
			}
		}
	}
	for _, k := range b.extraKeys {
		if ptr := b.fieldValues[k]; ptr != nil {
			if val := strings.TrimSpace(*ptr); val != "" {
				out.Fields[k] = val
			}
		}
	}
	return out
}

type sceneSheetFormState struct {
	sv       SceneViewData
	title    string
	status   string
	pov      string
	polarity string
	goal     string
	conflict string
	turn     string
	synopsis string
	form     *huh.Form
}

func newSceneSheetFormState(sv SceneViewData, width, height int) *sceneSheetFormState {
	sh := sv.Sheet
	s := &sceneSheetFormState{
		sv:       sv,
		title:    nonEmpty(sh.Title, sv.Scene.Title),
		status:   nonEmpty(string(sh.Status), string(core.StatusDraft)),
		pov:      sh.POV,
		polarity: string(sh.Polarity),
		goal:     sh.Goal,
		conflict: sh.Conflict,
		turn:     sh.Turn,
		synopsis: sh.Synopsis,
	}
	s.buildForm(width, height, "")
	return s
}

func (s *sceneSheetFormState) buildForm(width, height int, focusKey string) {
	statusOpts := []huh.Option[string]{
		huh.NewOption(string(core.StatusToWrite), string(core.StatusToWrite)),
		huh.NewOption(string(core.StatusDraft), string(core.StatusDraft)),
		huh.NewOption(string(core.StatusToRevise), string(core.StatusToRevise)),
		huh.NewOption(string(core.StatusRevised), string(core.StatusRevised)),
		huh.NewOption(string(core.StatusDone), string(core.StatusDone)),
	}
	polarityOpts := []huh.Option[string]{
		huh.NewOption("(unset)", ""),
		huh.NewOption(string(core.PolarityPositive), string(core.PolarityPositive)),
		huh.NewOption(string(core.PolarityNegative), string(core.PolarityNegative)),
		huh.NewOption(string(core.PolarityMixed), string(core.PolarityMixed)),
		huh.NewOption(string(core.PolarityFlat), string(core.PolarityFlat)),
	}
	fields := []huh.Field{
		huh.NewInput().
			Key(formKeyTitle).
			Title("Scene Title:").
			Description("Short working title summarizing the dramatic event of this scene").
			Placeholder("e.g. The Stopped Pendulum, Ambush at Saltmarsh Terrace").
			Value(&s.title),
		huh.NewSelect[string]().
			Key("status").
			Title("Status:").
			Description("Drafting stage used for outline progress tracking (←/→ to change)").
			Options(statusOpts...).
			Inline(true).
			Height(selectWithDescHeight).
			Value(&s.status),
		huh.NewInput().
			Key("pov").
			Title("POV:").
			Description("Point-of-view character whose perspective and filter govern this scene").
			Placeholder("e.g. Clara, Gavin (character name or Story Bible note ID)").
			Value(&s.pov),
		huh.NewSelect[string]().
			Key("polarity").
			Title("Polarity:").
			Description("Dramaturgical value shift from scene opening to ending (←/→ to change)").
			Options(polarityOpts...).
			Inline(true).
			Height(selectWithDescHeight).
			Value(&s.polarity),
		huh.NewInput().
			Key("goal").
			Title("Goal:").
			Description("Immediate, concrete objective the POV character wants in this scene").
			Placeholder("e.g. Inspect the flooded cellar without alerting the landlord").
			Value(&s.goal),
		huh.NewInput().
			Key("conflict").
			Title("Conflict:").
			Description("Obstacle, opposition, or complication blocking the POV character's goal").
			Placeholder("e.g. Terry demands back rent while the sump pump begins smoking").
			Value(&s.conflict),
		huh.NewInput().
			Key("turn").
			Title("Turn:").
			Description("Pivotal discovery, decision, or reversal that shifts the scene's polarity").
			Placeholder("e.g. Discovers the sigil carved beneath the floorboards").
			Value(&s.turn),
	}
	precedingLines := len(fields)*formFieldRowCost + formSelectExtraLines
	synopsisLines := max(sceneFormSynopsisLines, height-precedingLines)
	fields = append(fields,
		huh.NewText().
			Key(formKeySynopsis).
			Title("Synopsis").
			Description("Beat-by-beat summary of what happens and what changes by scene end").
			Placeholder("Outline key beats, sensory details, and setup/payoff hooks...").
			Lines(synopsisLines).
			ExternalEditor(false).
			Value(&s.synopsis),
	)
	s.form = huh.NewForm(huh.NewGroup(fields...)).
		WithKeyMap(buildStudioHuhKeyMap()).
		WithTheme(huh.ThemeFunc(huh.ThemeCharm)).
		WithShowHelp(false).
		WithWidth(width).
		WithHeight(height)
	s.form.Init()
	focusFormField(s.form, focusKey, len(fields))
}

func (s *sceneSheetFormState) toSheet() core.SceneSheet {
	sh := s.sv.Sheet
	if sh.ID == "" {
		sh.ID = s.sv.Scene.ID
	}
	if sh.ChapterID == "" {
		sh.ChapterID = s.sv.ChapterID
	}
	if sh.SceneInChap == 0 {
		sh.SceneInChap = s.sv.Scene.SceneInChap
	}
	sh.Title = strings.TrimSpace(s.title)
	sh.Status = core.SceneStatus(strings.TrimSpace(s.status))
	sh.POV = strings.TrimSpace(s.pov)
	sh.Polarity = core.Polarity(strings.TrimSpace(s.polarity))
	sh.Goal = strings.TrimSpace(s.goal)
	sh.Conflict = strings.TrimSpace(s.conflict)
	sh.Turn = strings.TrimSpace(s.turn)
	sh.Synopsis = strings.TrimSpace(s.synopsis)
	return sh
}

func focusFormField(form *huh.Form, targetKey string, maxSteps int) {
	if form == nil || targetKey == "" {
		return
	}
	for range maxSteps {
		if f := form.GetFocusedField(); f != nil && f.GetKey() == targetKey {
			return
		}
		form.NextField()
	}
}

func activeFormKey(form *huh.Form) string {
	if form == nil {
		return ""
	}
	if f := form.GetFocusedField(); f != nil {
		return f.GetKey()
	}
	return ""
}

func (m *Model) activeForm() *huh.Form {
	switch m.state.EditMode {
	case EditBibleNote:
		if m.bibleForm != nil {
			return m.bibleForm.form
		}
	case EditSceneSheet:
		if m.sceneSheetForm != nil {
			return m.sceneSheetForm.form
		}
	case EditMatterNew:
		if m.matterNewForm != nil {
			return m.matterNewForm.form
		}
	case EditMatterMeta:
		if m.matterMetaForm != nil {
			return m.matterMetaForm.form
		}
	case EditChapterEpigraph:
		if m.chapterEpigraphForm != nil {
			return m.chapterEpigraphForm.form
		}
	case EditNone, EditParagraph, EditInsertBelow, EditInsertAbove, EditScene, EditSceneClean,
		EditSceneDraft, EditMatterProse:
	}
	return nil
}

func (m *Model) setActiveForm(f *huh.Form) {
	switch m.state.EditMode {
	case EditBibleNote:
		if m.bibleForm != nil {
			m.bibleForm.form = f
		}
	case EditSceneSheet:
		if m.sceneSheetForm != nil {
			m.sceneSheetForm.form = f
		}
	case EditMatterNew:
		if m.matterNewForm != nil {
			m.matterNewForm.form = f
		}
	case EditMatterMeta:
		if m.matterMetaForm != nil {
			m.matterMetaForm.form = f
		}
	case EditChapterEpigraph:
		if m.chapterEpigraphForm != nil {
			m.chapterEpigraphForm.form = f
		}
	case EditNone, EditParagraph, EditInsertBelow, EditInsertAbove, EditScene, EditSceneClean,
		EditSceneDraft, EditMatterProse:
	}
}

func (m *Model) clearAllForms() {
	m.bibleForm = nil
	m.sceneSheetForm = nil
	m.matterNewForm = nil
	m.matterMetaForm = nil
	m.chapterEpigraphForm = nil
}

func (m *Model) resizeActiveForms(fw, fh int) {
	resizeOne := func(f *huh.Form, active bool) {
		if f == nil {
			return
		}
		f.WithWidth(fw).WithHeight(fh)
		if active {
			m.state.EditorView = f.View()
		}
	}
	if m.bibleForm != nil {
		resizeOne(m.bibleForm.form, m.state.EditMode == EditBibleNote)
	}
	if m.sceneSheetForm != nil {
		resizeOne(m.sceneSheetForm.form, m.state.EditMode == EditSceneSheet)
	}
	if m.matterNewForm != nil {
		resizeOne(m.matterNewForm.form, m.state.EditMode == EditMatterNew)
	}
	if m.matterMetaForm != nil {
		resizeOne(m.matterMetaForm.form, m.state.EditMode == EditMatterMeta)
	}
	if m.chapterEpigraphForm != nil {
		resizeOne(m.chapterEpigraphForm.form, m.state.EditMode == EditChapterEpigraph)
	}
}

func (m *Model) handleFormEditorKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	form := m.activeForm()
	if form == nil {
		m.state.EditMode = EditNone
		return m, nil
	}
	switch {
	case key.Matches(msg, m.keys.EditorSave):
		return m, m.finishFormEdit(true)
	case key.Matches(msg, m.keys.EditorCancel):
		return m, m.finishFormEdit(false)
	}

	curKey := activeFormKey(form)
	switch msg.String() {
	case keyNameTab:
		cmd := form.NextField()
		m.state.EditorView = form.View()
		return m, cmd
	case keyNameShiftTab:
		cmd := form.PrevField()
		m.state.EditorView = form.View()
		return m, cmd
	case keyNameEnter:
		if curKey != formKeyBody && curKey != formKeySynopsis && curKey != formKeyEpigraphText {
			cmd := form.NextField()
			m.state.EditorView = form.View()
			return m, cmd
		}
	}

	prevType := ""
	if m.state.EditMode == EditBibleNote && m.bibleForm != nil {
		prevType = m.bibleForm.noteType
	}
	updatedModel, cmd := form.Update(msg)
	if f, ok := updatedModel.(*huh.Form); ok {
		form = f
		m.setActiveForm(f)
	}
	if m.state.EditMode == EditBibleNote && m.bibleForm != nil && m.bibleForm.noteType != prevType {
		w, h := formDimensionsForState(m.snap, m.state)
		m.bibleForm.rebuildForm(w, h, formKeyType)
		form = m.bibleForm.form
	}
	if form.State == huh.StateCompleted {
		return m, batchNonNilCmds(cmd, m.finishFormEdit(true))
	}
	if form.State == huh.StateAborted {
		return m, batchNonNilCmds(cmd, m.finishFormEdit(false))
	}
	m.state.EditorView = form.View()
	return m, cmd
}

func (m *Model) finishFormEdit(commit bool) tea.Cmd {
	wasNewMatter := m.state.EditMode == EditMatterNew
	createdMatter := false
	if commit {
		if wasNewMatter {
			createdMatter = m.saveMatterNewForm()
		} else {
			m.commitActiveEdit()
		}
	} else {
		m.state.StatusBanner = "edit canceled"
	}
	m.releaseEditLease()
	m.clearAllForms()
	m.state.EditMode = EditNone
	m.state.EditorView = ""
	if commit && wasNewMatter && createdMatter {
		m.broadcastFocus()
		return m.beginMatterProseEdit()
	}
	if commit {
		m.keepManuscriptCursorVisible()
		m.broadcastFocus()
	}
	return nil
}

func (m *Model) updateActiveFormMsg(msg tea.Msg) tea.Cmd {
	form := m.activeForm()
	if form == nil {
		return nil
	}
	updated, cmd := form.Update(msg)
	if f, ok := updated.(*huh.Form); ok {
		form = f
		m.setActiveForm(f)
	}
	m.state.EditorView = form.View()
	return cmd
}
