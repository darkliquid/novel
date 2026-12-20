package studio

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"charm.land/bubbles/v2/key"
)

const (
	// KeymapPresetModal selects the strict modal NORMAL/INSERT/REVIEW/COMMAND keymap.
	KeymapPresetModal = "modal"
	// KeymapPresetClassic selects the legacy flat single-key keymap.
	KeymapPresetClassic = "classic"

	leaderPlaceholder      = "<leader>"
	defaultLeaderKey       = "space"
	defaultPaletteKeyLabel = "Ctrl+P"

	keyNameEnter     = "enter"
	keyNameEsc       = "esc"
	keyNameBackspace = "backspace"
	keyNameDelete    = "delete"
	keyNameUp        = "up"
	keyNameDown      = "down"
	keyNameLeft      = "left"
	keyNameRight     = "right"
	keyNamePgUp      = "pgup"
	keyNamePgDown    = "pgdown"
	keyNameHome      = "home"
	keyNameEnd       = "end"
	keyNameCtrlP     = "ctrl+p"
	keyNameCtrlJ     = "ctrl+j"
	keyNameCtrlK     = "ctrl+k"
	keyNameAltUp     = "alt+up"
	keyNameAltDown   = "alt+down"
	keyLabelTab      = "Tab"
	cmdNameComment   = "comment"

	actionLeader               = "leader"
	actionCommandPalette       = "command_palette"
	actionInsert               = "insert"
	actionInsertBelow          = "insert_below"
	actionInsertAbove          = "insert_above"
	actionDraftScene           = "draft_scene"
	actionCommand              = "command"
	actionEnterReview          = "enter_review"
	actionNewScene             = "new_scene"
	actionNewChapter           = "new_chapter"
	actionRenameChapter        = "rename_chapter"
	actionRenameScene          = "rename_scene"
	actionNewNote              = "new_note"
	actionLinkAsset            = "link_asset"
	actionPreviewAsset         = "preview_asset"
	actionOpenAsset            = "open_asset"
	actionNextAsset            = "next_asset"
	actionPrevAsset            = "prev_asset"
	actionSearch               = "search"
	actionHelp                 = "help"
	actionQuit                 = "quit"
	actionReload               = "reload"
	actionViewManuscript       = "view_manuscript"
	actionViewBible            = "view_bible"
	actionViewOutline          = "view_outline"
	actionViewStats            = "view_stats"
	actionViewSearch           = "view_search"
	actionViewReference        = "view_reference"
	actionViewMatter           = "view_matter"
	actionNewMatter            = "new_matter"
	actionEditMatterMeta       = "edit_matter_meta"
	actionDeleteMatter         = "delete_matter"
	actionChapterEpigraph      = "chapter_epigraph"
	actionNextView             = "next_view"
	actionPrevView             = "prev_view"
	actionFocusLeft            = "focus_left"
	actionFocusRight           = "focus_right"
	actionToggleSplit          = "toggle_split"
	actionTogglePaneFocus      = "toggle_pane_focus"
	actionRewriteScene         = "rewrite_scene"
	actionRewriteSceneClean    = "rewrite_scene_clean"
	actionToggleRefDiff        = "toggle_ref_diff"
	actionToggleRefSync        = "toggle_ref_sync"
	actionCycleRefBaseline     = "cycle_ref_baseline"
	actionCycleRefFilter       = "cycle_ref_filter"
	actionArchiveDarling       = "archive_darling"
	actionRefTabProse          = "ref_tab_prose"
	actionRefTabFeedback       = "ref_tab_feedback"
	actionRefTabContext        = "ref_tab_context"
	actionSaveDraft            = "save_draft"
	actionDiscardDraft         = "discard_draft"
	actionToggleEntities       = "toggle_entities"
	actionToggleAttr           = "toggle_attribution"
	actionToggleComments       = "toggle_comments"
	actionToggleTags           = "toggle_tags"
	actionToggleLint           = "toggle_lint"
	actionToggleZen            = "toggle_zen"
	actionToggleSpine          = "toggle_spine"
	actionCycleWidth           = "cycle_width"
	actionWidenCol             = "widen_col"
	actionNarrowCol            = "narrow_col"
	actionToggleFollow         = "toggle_follow"
	actionAddComment           = "add_comment"
	actionResolveComment       = "resolve_comment"
	actionNextTag              = "next_tag"
	actionPrevTag              = "prev_tag"
	actionTagSlow              = "tag_slow"
	actionTagConfusing         = "tag_confusing"
	actionTagClunky            = "tag_clunky"
	actionClearTag             = "clear_tag"
	actionOpenSelection        = "open_selection"
	actionInspect              = "inspect"
	actionNextLink             = "next_link"
	actionPrevLink             = "prev_link"
	actionToggleLinks          = "toggle_links"
	actionToggleCorkboard      = "toggle_corkboard"
	actionFilterBible          = "filter_bible"
	actionBackNote             = "back_note"
	actionLineDown             = "line_down"
	actionLineUp               = "line_up"
	actionPageDown             = "page_down"
	actionPageUp               = "page_up"
	actionSceneStart           = "scene_start"
	actionSceneEnd             = "scene_end"
	actionNovelStart           = "novel_start"
	actionNovelEnd             = "novel_end"
	actionNextScene            = "next_scene"
	actionPrevScene            = "prev_scene"
	actionNextChapter          = "next_chapter"
	actionPrevChapter          = "prev_chapter"
	actionNextAct              = "next_act"
	actionPrevAct              = "prev_act"
	actionEditorBold           = "editor_bold"
	actionEditorItalic         = "editor_italic"
	actionEditorWordLeft       = "editor_word_left"
	actionEditorWordRight      = "editor_word_right"
	actionEditorSentenceLeft   = "editor_sentence_left"
	actionEditorSentenceRight  = "editor_sentence_right"
	actionEditorParaUp         = "editor_para_up"
	actionEditorParaDown       = "editor_para_down"
	actionEditorDeleteWordBack = "editor_delete_word_back"
	actionEditorDeleteWordFwd  = "editor_delete_word_fwd"

	actionEnterVisual               = "enter_visual"
	actionYankPara                  = "yank_paragraph"
	actionYankScene                 = "yank_scene"
	actionCutPara                   = "cut_paragraph"
	actionPasteBelow                = "paste_below"
	actionPasteAbove                = "paste_above"
	actionUndoEdit                  = "undo_edit"
	actionRedoEdit                  = "redo_edit"
	actionEditorSelectLeft          = "editor_select_left"
	actionEditorSelectRight         = "editor_select_right"
	actionEditorSelectUp            = "editor_select_up"
	actionEditorSelectDown          = "editor_select_down"
	actionEditorSelectWordLeft      = "editor_select_word_left"
	actionEditorSelectWordRight     = "editor_select_word_right"
	actionEditorSelectSentenceLeft  = "editor_select_sentence_left"
	actionEditorSelectSentenceRight = "editor_select_sentence_right"
	actionEditorSelectParaUp        = "editor_select_para_up"
	actionEditorSelectParaDown      = "editor_select_para_down"
	actionEditorSelectLineStart     = "editor_select_line_start"
	actionEditorSelectLineEnd       = "editor_select_line_end"
	actionEditorSelectAll           = "editor_select_all"
	actionEditorCopy                = "editor_copy"
	actionEditorCut                 = "editor_cut"
	actionEditorPaste               = "editor_paste"
	actionEditorUndo                = "editor_undo"
	actionEditorRedo                = "editor_redo"

	catCore       = "Core"
	catPalette    = "Palette"
	catNavigation = "Navigation"
	catEditing    = "Editing"
	catReview     = "Review"
	catViews      = "Views"
	catLayers     = "Layers"
	catComments   = "Comments"
	catNew        = "New"
	catBuffer     = "Buffer"
	catBible      = "Bible"
	catOutline    = "Outline"
	catEditor     = "Editor"
	catRewrite    = "Rewrite"
	catCompare    = "Compare"
	catAssets     = "Assets"
	catMatter     = "Matter"

	minSequenceTokens = 2
	minFKeyDigits     = 2
	maxFKeyLen        = 3
)

// ActionSpec defines one canonical studio action shared across Which-Key, Command Palette,
// colon commands, and layered studio.keybindings configuration.
type ActionSpec struct {
	ID           string
	Category     string
	Title        string
	Keywords     []string
	Command      string
	ModalDefault []string
	ClassicDef   []string
}

// KeybindingEntry describes one resolved studio action binding for CLI inspection and JSON output.
type KeybindingEntry struct {
	ID         string   `json:"id"`
	Category   string   `json:"category"`
	Title      string   `json:"title"`
	Bindings   []string `json:"bindings"`
	Display    string   `json:"display"`
	Command    string   `json:"command"`
	Overridden bool     `json:"overridden"`
}

type resolvedSequence struct {
	tokens     []string
	actionID   string
	overridden bool
}

type keyFieldTarget struct {
	action         string
	target         *key.Binding
	modalHelpKey   string
	classicHelpKey string
	helpDesc       string
}

type retiredClassicSpec struct {
	actionID string
	label    string
}

// studioKeyMap defines structured Bubble Tea v2 keybindings implementing help.KeyMap
// with full user customizability via layered config and <leader> sequence expansion.
type studioKeyMap struct {
	Leader               key.Binding
	CommandPalette       key.Binding
	LineDown             key.Binding
	LineUp               key.Binding
	Down                 key.Binding
	Up                   key.Binding
	PageDown             key.Binding
	PageUp               key.Binding
	SceneStart           key.Binding
	SceneEnd             key.Binding
	NovelStart           key.Binding
	NovelEnd             key.Binding
	NextScene            key.Binding
	PrevScene            key.Binding
	NextChapter          key.Binding
	PrevChapter          key.Binding
	NextAct              key.Binding
	PrevAct              key.Binding
	FocusLeft            key.Binding
	FocusRight           key.Binding
	TogglePaneFocus      key.Binding
	Jump                 key.Binding
	CycleWidth           key.Binding
	WidenCol             key.Binding
	NarrowCol            key.Binding
	NextView             key.Binding
	PrevView             key.Binding
	View1                key.Binding
	View2                key.Binding
	View3                key.Binding
	View4                key.Binding
	View5                key.Binding
	View6                key.Binding
	View7                key.Binding
	NewMatter            key.Binding
	EditMatterMeta       key.Binding
	DeleteMatter         key.Binding
	ChapterEpigraph      key.Binding
	ToggleEntity         key.Binding
	ToggleAttr           key.Binding
	ToggleComment        key.Binding
	ToggleTags           key.Binding
	ToggleLint           key.Binding
	ToggleFollow         key.Binding
	ToggleReview         key.Binding
	ToggleZen            key.Binding
	ToggleSpine          key.Binding
	ToggleCorkboard      key.Binding
	TagSlow              key.Binding
	TagConfusing         key.Binding
	TagClunky            key.Binding
	ClearTag             key.Binding
	NextTag              key.Binding
	PrevTag              key.Binding
	OpenSelection        key.Binding
	Inspect              key.Binding
	NextLink             key.Binding
	PrevLink             key.Binding
	ToggleLinks          key.Binding
	FilterBible          key.Binding
	BackNote             key.Binding
	Edit                 key.Binding
	InsertBelow          key.Binding
	InsertAbove          key.Binding
	DraftScene           key.Binding
	NewItem              key.Binding
	NewChapter           key.Binding
	RenameChapter        key.Binding
	RenameScene          key.Binding
	NewNote              key.Binding
	AddComment           key.Binding
	ResolveComment       key.Binding
	EditorSave           key.Binding
	EditorCancel         key.Binding
	EditorBold           key.Binding
	EditorItalic         key.Binding
	EditorWordLeft       key.Binding
	EditorWordRight      key.Binding
	EditorSentenceLeft   key.Binding
	EditorSentenceRight  key.Binding
	EditorParaUp         key.Binding
	EditorParaDown       key.Binding
	EditorDeleteWordBack key.Binding
	EditorDeleteWordFwd  key.Binding
	Search               key.Binding
	Reload               key.Binding
	Help                 key.Binding
	Quit                 key.Binding

	EnterVisual               key.Binding
	YankPara                  key.Binding
	YankScene                 key.Binding
	CutPara                   key.Binding
	PasteBelow                key.Binding
	PasteAbove                key.Binding
	UndoEdit                  key.Binding
	RedoEdit                  key.Binding
	EditorSelectLeft          key.Binding
	EditorSelectRight         key.Binding
	EditorSelectUp            key.Binding
	EditorSelectDown          key.Binding
	EditorSelectWordLeft      key.Binding
	EditorSelectWordRight     key.Binding
	EditorSelectSentenceLeft  key.Binding
	EditorSelectSentenceRight key.Binding
	EditorSelectParaUp        key.Binding
	EditorSelectParaDown      key.Binding
	EditorSelectLineStart     key.Binding
	EditorSelectLineEnd       key.Binding
	EditorSelectAll           key.Binding
	EditorCopy                key.Binding
	EditorCut                 key.Binding
	EditorPaste               key.Binding
	EditorUndo                key.Binding
	EditorRedo                key.Binding

	LeaderKey        string
	Preset           string
	HasLegacyAliases bool
	LegacyWarnings   []string

	rawByAction      map[string][]string
	directByAction   map[string][]string
	directKeyActions map[string][]string
	leaderSeqs       map[string]string
	sequences        []resolvedSequence
}

// ParseKeymapPreset validates and normalizes a studio keymap preset name.
func ParseKeymapPreset(raw string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", KeymapPresetModal:
		return KeymapPresetModal, nil
	case KeymapPresetClassic:
		return KeymapPresetClassic, nil
	default:
		return "", fmt.Errorf(
			"invalid keymap preset %q: expected %q or %q",
			raw,
			KeymapPresetModal,
			KeymapPresetClassic,
		)
	}
}

// LegacyActionAliases returns deprecated flat keymap action IDs mapped to their canonical IDs.
func LegacyActionAliases() map[string]string {
	return map[string]string{
		"edit":          actionInsert,
		"jump":          actionCommand,
		"toggle_review": actionEnterReview,
		"new_item":      actionNewScene,
	}
}

// CanonicalActions returns the single source of truth for all studio actions across
// Which-Key, Command Palette, colon commands, and layered studio.keybindings config.
func CanonicalActions() []ActionSpec {
	return slices.Concat(
		coreAndNavActions(),
		editingAndViewActions(),
		layerActions(),
		rewriteActions(),
		assetActions(),
		matterActions(),
		commentNewBufferActions(),
		clipboardAndUndoActions(),
		reviewAndViewLocalActions(),
		editorMotionActions(),
		editorSelectionActions(),
	)
}

func actionKeywords(words string) []string {
	return strings.Fields(words)
}

func coreAndNavActions() []ActionSpec {
	return []ActionSpec{
		{
			ID: actionLeader, Category: catCore, Title: "Leader Menu",
			Keywords:     actionKeywords("which-key prefix menus"),
			ModalDefault: []string{defaultLeaderKey}, ClassicDef: []string{},
		},
		{
			ID: actionCommandPalette, Category: catPalette, Title: "Command Palette",
			Keywords: actionKeywords("commands actions search fuzzy menu"), Command: ":palette",
			ModalDefault: []string{keyNameCtrlP, "<leader> <leader>"}, ClassicDef: []string{keyNameCtrlP},
		},
		{
			ID: keyNameDown, Category: catNavigation, Title: "Next Paragraph / Item",
			Keywords:     actionKeywords("move next cursor"),
			ModalDefault: []string{"j", keyNameDown}, ClassicDef: []string{"j", keyNameDown},
		},
		{
			ID: keyNameUp, Category: catNavigation, Title: "Previous Paragraph / Item",
			Keywords:     actionKeywords("move prev cursor"),
			ModalDefault: []string{"k", keyNameUp}, ClassicDef: []string{"k", keyNameUp},
		},
		{
			ID: "line_down", Category: catNavigation, Title: "Scroll Line Down",
			Keywords:     actionKeywords("scroll line"),
			ModalDefault: []string{keyNameCtrlJ, keyNameAltDown}, ClassicDef: []string{keyNameCtrlJ, keyNameAltDown},
		},
		{
			ID: "line_up", Category: catNavigation, Title: "Scroll Line Up",
			Keywords:     actionKeywords("scroll line"),
			ModalDefault: []string{keyNameCtrlK, keyNameAltUp}, ClassicDef: []string{keyNameCtrlK, keyNameAltUp},
		},
		{
			ID: "page_down", Category: catNavigation, Title: "Page Down",
			Keywords:     actionKeywords("scroll page"),
			ModalDefault: []string{keyNamePgDown, "ctrl+d"},
			ClassicDef:   []string{keyNamePgDown, "ctrl+d", defaultLeaderKey},
		},
		{
			ID: "page_up", Category: catNavigation, Title: "Page Up",
			Keywords:     actionKeywords("scroll page"),
			ModalDefault: []string{keyNamePgUp, "ctrl+u"},
			ClassicDef:   []string{keyNamePgUp, "ctrl+u", "b"},
		},
		{
			ID: "scene_start", Category: catNavigation, Title: "Start of Scene",
			Keywords:     actionKeywords("top edge home"),
			ModalDefault: []string{keyNameHome, "0"}, ClassicDef: []string{keyNameHome, "0"},
		},
		{
			ID: "scene_end", Category: catNavigation, Title: "End of Scene",
			Keywords:     actionKeywords("bottom edge end"),
			ModalDefault: []string{keyNameEnd, "$"}, ClassicDef: []string{keyNameEnd, "$"},
		},
		{
			ID: "novel_start", Category: catNavigation, Title: "Start of Novel",
			Keywords: actionKeywords("first beginning top"), Command: ":start",
			ModalDefault: []string{"g"}, ClassicDef: []string{"g"},
		},
		{
			ID: "novel_end", Category: catNavigation, Title: "End of Novel",
			Keywords: actionKeywords("last bottom"), Command: ":end",
			ModalDefault: []string{"G"}, ClassicDef: []string{"G"},
		},
		{
			ID: "next_scene", Category: catNavigation, Title: "Next Scene",
			Keywords:     actionKeywords("scene forward"),
			ModalDefault: []string{"]", keyNameRight}, ClassicDef: []string{"n", keyNameRight, "]"},
		},
		{
			ID: "prev_scene", Category: catNavigation, Title: "Previous Scene",
			Keywords:     actionKeywords("scene back"),
			ModalDefault: []string{"[", keyNameLeft}, ClassicDef: []string{"p", keyNameLeft, "["},
		},
		{
			ID: "next_chapter", Category: catNavigation, Title: "Next Chapter",
			Keywords:     actionKeywords("chapter forward"),
			ModalDefault: []string{"}"}, ClassicDef: []string{"N", "}"},
		},
		{
			ID: "prev_chapter", Category: catNavigation, Title: "Previous Chapter",
			Keywords:     actionKeywords("chapter back"),
			ModalDefault: []string{"{"}, ClassicDef: []string{"P", "{"},
		},
		{
			ID: "next_act", Category: catNavigation, Title: "Next Act",
			Keywords:     actionKeywords("act forward"),
			ModalDefault: []string{")", ">"}, ClassicDef: []string{")", ">"},
		},
		{
			ID: "prev_act", Category: catNavigation, Title: "Previous Act",
			Keywords:     actionKeywords("act back"),
			ModalDefault: []string{"(", "<"}, ClassicDef: []string{"(", "<"},
		},
		{
			ID: actionFocusLeft, Category: catNavigation, Title: "Focus Left Pane",
			Keywords:     actionKeywords("pane split reference left"),
			ModalDefault: []string{"ctrl+h"}, ClassicDef: []string{"ctrl+h"},
		},
		{
			ID: actionFocusRight, Category: catNavigation, Title: "Focus Right Pane",
			Keywords:     actionKeywords("pane split manuscript live right"),
			ModalDefault: []string{"ctrl+l"}, ClassicDef: []string{"ctrl+l"},
		},
	}
}

func editingAndViewActions() []ActionSpec {
	return []ActionSpec{
		{
			ID: actionInsert, Category: catEditing, Title: "Edit Active Paragraph / Form",
			Keywords:     actionKeywords("edit insert write draft"),
			ModalDefault: []string{"i"}, ClassicDef: []string{"E", "ctrl+e"},
		},
		{
			ID: "insert_below", Category: catEditing, Title: "Insert Paragraph Below",
			Keywords:     actionKeywords("new paragraph append"),
			ModalDefault: []string{"o"}, ClassicDef: []string{"o"},
		},
		{
			ID: "insert_above", Category: catEditing, Title: "Insert Paragraph Above",
			Keywords:     actionKeywords("new paragraph prepend"),
			ModalDefault: []string{"O"}, ClassicDef: []string{"O"},
		},
		{
			ID: actionDraftScene, Category: catEditing, Title: "Continuous Scene Drafting",
			Keywords: actionKeywords("draft write continuous prose scene blank breaks"), Command: ":draft",
			ModalDefault: []string{"A", "<leader> b e"}, ClassicDef: []string{"A"},
		},
		{
			ID: actionEnterReview, Category: catReview, Title: "Toggle Quick Review Mode",
			Keywords:     actionKeywords("review tags skim pacing"),
			ModalDefault: []string{"v", "<leader> c v"}, ClassicDef: []string{"v"},
		},
		{
			ID: actionOpenSelection, Category: catNavigation, Title: "Edit Paragraph / Open Selection",
			Keywords:     actionKeywords("enter edit open follow activate"),
			ModalDefault: []string{keyNameEnter}, ClassicDef: []string{keyNameEnter},
		},
		{
			ID: actionInspect, Category: catNavigation, Title: "Inspect Entity in Paragraph",
			Keywords: actionKeywords("open entity bible hover inspect"), Command: ":inspect",
			ModalDefault: []string{"K", "<leader> v e"}, ClassicDef: []string{"i"},
		},
		{
			ID: actionCommand, Category: catCore, Title: "Command / Quick-Jump Prompt",
			Keywords:     actionKeywords("jump goto colon command"),
			ModalDefault: []string{":"}, ClassicDef: []string{"J", ":"},
		},
		{
			ID: actionSearch, Category: catCore, Title: "Search Manuscript",
			Keywords:     actionKeywords("find grep query"),
			ModalDefault: []string{"/"}, ClassicDef: []string{"/"},
		},
		{
			ID: actionHelp, Category: catCore, Title: "Toggle Help Cheatsheet",
			Keywords:     actionKeywords("keys shortcuts cheatsheet"),
			ModalDefault: []string{"?"}, ClassicDef: []string{"?"},
		},
		{
			ID: actionQuit, Category: catCore, Title: "Quit Studio",
			Keywords: actionKeywords("exit close"), Command: ":q",
			ModalDefault: []string{"q", "ctrl+c"}, ClassicDef: []string{"q", "ctrl+c"},
		},
		{
			ID: "view_manuscript", Category: catViews, Title: "Manuscript View",
			Keywords: actionKeywords("read prose chapters"), Command: ":manuscript",
			ModalDefault: []string{"<leader> v m"}, ClassicDef: []string{"1", "f1"},
		},
		{
			ID: "view_bible", Category: catViews, Title: "Story Bible View",
			Keywords: actionKeywords("notes characters locations world"), Command: ":bible",
			ModalDefault: []string{"<leader> v b"}, ClassicDef: []string{"2", "f2"},
		},
		{
			ID: "view_outline", Category: catViews, Title: "Outline View",
			Keywords: actionKeywords("beats acts structure corkboard"), Command: ":outline",
			ModalDefault: []string{"<leader> v o"}, ClassicDef: []string{"3", "f3"},
		},
		{
			ID: "view_stats", Category: catViews, Title: "Stats & Analytics View",
			Keywords: actionKeywords("words metrics pacing snapshots"), Command: ":stats",
			ModalDefault: []string{"<leader> v s"}, ClassicDef: []string{"4", "f4"},
		},
		{
			ID: "view_search", Category: catViews, Title: "Search View",
			Keywords: actionKeywords("find results filter"), Command: ":search",
			ModalDefault: []string{"<leader> v f"}, ClassicDef: []string{"5", "f5"},
		},
		{
			ID: actionViewReference, Category: catViews, Title: "View Reference Pane",
			Keywords: actionKeywords("reference compare baseline diff feedback darlings"), Command: ":reference",
			ModalDefault: []string{"<leader> v r"}, ClassicDef: []string{"6", "f6"},
		},
		{
			ID: actionViewMatter, Category: catViews, Title: "Front & Back Matter View",
			Keywords:     actionKeywords("matter paratext front back foreword copyright dedication epigraph afterword"),
			Command:      ":matter",
			ModalDefault: []string{"<leader> v p", "<leader> m m"}, ClassicDef: []string{"7", "f7"},
		},
		{
			ID: actionNextView, Category: catViews, Title: "Next View",
			Keywords:     actionKeywords("tab cycle"),
			ModalDefault: []string{keyNameTab}, ClassicDef: []string{keyNameTab},
		},
		{
			ID: actionPrevView, Category: catViews, Title: "Previous View",
			Keywords:     actionKeywords("tab cycle"),
			ModalDefault: []string{keyNameShiftTab}, ClassicDef: []string{keyNameShiftTab},
		},
	}
}

func layerActions() []ActionSpec {
	return []ActionSpec{
		{
			ID: "toggle_entities", Category: catLayers, Title: "Toggle Entities Layer",
			Keywords: actionKeywords("characters locations highlights links"), Command: ":entities",
			ModalDefault: []string{"<leader> l e"}, ClassicDef: []string{"e"},
		},
		{
			ID: "toggle_attribution", Category: catLayers, Title: "Toggle Attribution Layer",
			Keywords: actionKeywords("author human ai provenance"), Command: ":attribution",
			ModalDefault: []string{"<leader> l a"}, ClassicDef: []string{"a"},
		},
		{
			ID: "toggle_comments", Category: catLayers, Title: "Toggle Comments Layer",
			Keywords: actionKeywords("notes feedback margins"), Command: ":comments",
			ModalDefault: []string{"<leader> l c"}, ClassicDef: []string{"c"},
		},
		{
			ID: "toggle_tags", Category: catLayers, Title: "Toggle Review Tags Layer",
			Keywords: actionKeywords("slow confusing clunky"), Command: ":tags",
			ModalDefault: []string{"<leader> l t"}, ClassicDef: []string{"t"},
		},
		{
			ID: "toggle_lint", Category: catLayers, Title: "Toggle Craft Lint Layer",
			Keywords: actionKeywords("style warnings readability"), Command: ":lint",
			ModalDefault: []string{"<leader> l l"}, ClassicDef: []string{"l"},
		},
		{
			ID: "toggle_zen", Category: catLayers, Title: "Toggle Zen Mode",
			Keywords: actionKeywords("focus distraction clean"), Command: ":zen",
			ModalDefault: []string{"<leader> l z"}, ClassicDef: []string{"z"},
		},
		{
			ID: "toggle_spine", Category: catLayers, Title: "Toggle Chapter Spine Rail",
			Keywords: actionKeywords("sidebar tree toc drawer"), Command: ":spine",
			ModalDefault: []string{"<leader> l s"}, ClassicDef: []string{"T", `\`},
		},
		{
			ID: "cycle_width", Category: catLayers, Title: "Cycle Reading Column Width",
			Keywords: actionKeywords("80 120 full layout"), Command: ":width",
			ModalDefault: []string{"<leader> l w"}, ClassicDef: []string{"w"},
		},
		{
			ID: "widen_col", Category: catLayers, Title: "Widen Reading Column",
			Keywords:     actionKeywords("width bigger expand"),
			ModalDefault: []string{"<leader> l +", "<leader> l ="}, ClassicDef: []string{"+", "="},
		},
		{
			ID: "narrow_col", Category: catLayers, Title: "Narrow Reading Column",
			Keywords:     actionKeywords("width smaller shrink"),
			ModalDefault: []string{"<leader> l -"}, ClassicDef: []string{"-"},
		},
		{
			ID: "toggle_follow", Category: catLayers, Title: "Toggle Follow Mode",
			Keywords: actionKeywords("sync pane state"), Command: ":follow",
			ModalDefault: []string{"<leader> l f"}, ClassicDef: []string{"f"},
		},
	}
}

func rewriteActions() []ActionSpec {
	return []ActionSpec{
		{
			ID: actionToggleSplit, Category: catRewrite, Title: "Toggle Dual-Pane Split",
			Keywords: actionKeywords("split reference compare dual pane"), Command: ":split",
			ModalDefault: []string{"<leader> r s"}, ClassicDef: []string{},
		},
		{
			ID: actionTogglePaneFocus, Category: catRewrite, Title: "Flip Split Pane Focus",
			Keywords:     actionKeywords("pane split focus toggle switch tab"),
			ModalDefault: []string{keyNameTab, keyNameShiftTab}, ClassicDef: []string{},
		},
		{
			ID: actionRewriteScene, Category: catRewrite, Title: "Full-Scene Rewrite",
			Keywords: actionKeywords("rewrite scene edit draft"), Command: ":rewrite",
			ModalDefault: []string{"<leader> r w"}, ClassicDef: []string{},
		},
		{
			ID: actionRewriteSceneClean, Category: catRewrite, Title: "Clean-Sheet Rewrite",
			Keywords: actionKeywords("clean rewrite scratch blank scene"), Command: ":clean",
			ModalDefault: []string{"<leader> r c"}, ClassicDef: []string{},
		},
		{
			ID: actionToggleRefDiff, Category: catRewrite, Title: "Toggle Reference Word Diff",
			Keywords: actionKeywords("diff compare strikethrough words"), Command: ":diff",
			ModalDefault: []string{"<leader> r d"}, ClassicDef: []string{},
		},
		{
			ID: actionToggleRefSync, Category: catRewrite, Title: "Toggle Reference Auto-Sync",
			Keywords: actionKeywords("sync scroll align paragraph"), Command: ":sync",
			ModalDefault: []string{"<leader> r y"}, ClassicDef: []string{},
		},
		{
			ID: actionCycleRefBaseline, Category: catRewrite, Title: "Cycle Reference Baseline",
			Keywords: actionKeywords("baseline snapshot pre-edit compare"), Command: ":baseline",
			ModalDefault: []string{"<leader> r b"}, ClassicDef: []string{},
		},
		{
			ID:           actionCycleRefFilter,
			Category:     catRewrite,
			Title:        "Cycle Reference Prose Filter",
			Keywords:     actionKeywords("filter lofi blur masked compact beats svo mask degrade rewrite"),
			Command:      ":filter",
			ModalDefault: []string{"<leader> r f"},
			ClassicDef:   []string{},
		},
		{
			ID: actionArchiveDarling, Category: catRewrite, Title: "Stash Paragraph to Darlings",
			Keywords: actionKeywords("darling stash archive cut kill"), Command: ":darling",
			ModalDefault: []string{"<leader> r k"}, ClassicDef: []string{},
		},
		{
			ID: actionRefTabProse, Category: catRewrite, Title: "Reference Tab: Prose",
			Keywords:     actionKeywords("reference prose baseline tab"),
			ModalDefault: []string{"<leader> r 1"}, ClassicDef: []string{},
		},
		{
			ID: actionRefTabFeedback, Category: catRewrite, Title: "Reference Tab: Feedback",
			Keywords:     actionKeywords("reference feedback comments review tab"),
			ModalDefault: []string{"<leader> r 2"}, ClassicDef: []string{},
		},
		{
			ID: actionRefTabContext, Category: catRewrite, Title: "Reference Tab: Context",
			Keywords:     actionKeywords("reference context dramaturgy darlings tab"),
			ModalDefault: []string{"<leader> r 3"}, ClassicDef: []string{},
		},
	}
}

func assetActions() []ActionSpec {
	return []ActionSpec{
		{
			ID: actionPreviewAsset, Category: catAssets, Title: "Preview Asset",
			Keywords: actionKeywords("image asset lightbox preview portrait illustration"), Command: ":asset",
			ModalDefault: []string{"<leader> a p"}, ClassicDef: []string{},
		},
		{
			ID: actionOpenAsset, Category: catAssets, Title: "Open Asset Externally",
			Keywords: actionKeywords("image asset open viewer external file"), Command: ":open-asset",
			ModalDefault: []string{"<leader> a o"}, ClassicDef: []string{},
		},
		{
			ID: actionNextAsset, Category: catAssets, Title: "Next Asset",
			Keywords:     actionKeywords("image asset next cycle"),
			ModalDefault: []string{"<leader> a n"}, ClassicDef: []string{},
		},
		{
			ID: actionPrevAsset, Category: catAssets, Title: "Previous Asset",
			Keywords:     actionKeywords("image asset previous back cycle"),
			ModalDefault: []string{"<leader> a b"}, ClassicDef: []string{},
		},
	}
}

func matterActions() []ActionSpec {
	return []ActionSpec{
		{
			ID: actionNewMatter, Category: catNew, Title: "New Front/Back Matter",
			Keywords:     actionKeywords("create paratext front back foreword copyright dedication afterword"),
			Command:      ":new-matter",
			ModalDefault: []string{"<leader> m n"}, ClassicDef: []string{},
		},
		{
			ID: actionEditMatterMeta, Category: catEditing, Title: "Edit Matter Metadata",
			Keywords:     actionKeywords("matter paratext title attribution toc placement kind"),
			Command:      ":matter-meta",
			ModalDefault: []string{"<leader> m e"}, ClassicDef: []string{},
		},
		{
			ID: actionDeleteMatter, Category: catEditing, Title: "Delete Matter Section",
			Keywords:     actionKeywords("remove delete paratext front back matter"),
			Command:      ":delete-matter",
			ModalDefault: []string{"<leader> m x"}, ClassicDef: []string{},
		},
		{
			ID: actionChapterEpigraph, Category: catNew, Title: "Edit Chapter Epigraph",
			Keywords:     actionKeywords("epigraph quote chapter header attribution"),
			Command:      ":epigraph",
			ModalDefault: []string{"<leader> n e"}, ClassicDef: []string{},
		},
	}
}

func commentNewBufferActions() []ActionSpec {
	return []ActionSpec{
		{
			ID: "add_comment", Category: catComments, Title: "Add Comment",
			Keywords: actionKeywords("annotate feedback note"), Command: ":comment",
			ModalDefault: []string{"<leader> c a"}, ClassicDef: []string{"C"},
		},
		{
			ID: "resolve_comment", Category: catComments, Title: "Resolve Open Comment",
			Keywords: actionKeywords("close done feedback"), Command: ":resolve",
			ModalDefault: []string{"<leader> c r"}, ClassicDef: []string{"R"},
		},
		{
			ID: "next_tag", Category: catComments, Title: "Next Tagged Paragraph",
			Keywords:     actionKeywords("review tag jump"),
			ModalDefault: []string{"<leader> c n"}, ClassicDef: []string{".", "'"},
		},
		{
			ID: "prev_tag", Category: catComments, Title: "Previous Tagged Paragraph",
			Keywords:     actionKeywords("review tag jump"),
			ModalDefault: []string{"<leader> c p"}, ClassicDef: []string{",", ";"},
		},
		{
			ID: actionNewScene, Category: catNew, Title: "New Scene",
			Keywords: actionKeywords("create chapter add item"), Command: ":new-scene",
			ModalDefault: []string{"<leader> n s"}, ClassicDef: []string{"S"},
		},
		{
			ID: actionNewChapter, Category: catNew, Title: "New Chapter",
			Keywords: actionKeywords("create chapter add blank section"), Command: ":new-chapter",
			ModalDefault: []string{"<leader> n c"}, ClassicDef: []string{},
		},
		{
			ID: actionRenameChapter, Category: catNew, Title: "Rename Chapter",
			Keywords: actionKeywords("rename chapter title heading"), Command: ":rename",
			ModalDefault: []string{"<leader> n r"}, ClassicDef: []string{},
		},
		{
			ID: actionRenameScene, Category: catNew, Title: "Rename Scene",
			Keywords: actionKeywords("rename scene title heading"), Command: ":rename-scene",
			ModalDefault: []string{"<leader> n t"}, ClassicDef: []string{},
		},
		{
			ID: actionNewNote, Category: catNew, Title: "New Story Bible Note",
			Keywords: actionKeywords("create character location entity"), Command: ":new-note",
			ModalDefault: []string{"<leader> n n"}, ClassicDef: []string{},
		},
		{
			ID: actionLinkAsset, Category: catNew, Title: "Link Local Asset",
			Keywords: actionKeywords("attach import image asset portrait illustration"), Command: ":link-asset",
			ModalDefault: []string{"<leader> n a"}, ClassicDef: []string{},
		},
		{
			ID: actionReload, Category: catBuffer, Title: "Reload Project from Disk",
			Keywords: actionKeywords("refresh sync disk"), Command: ":reload",
			ModalDefault: []string{"<leader> b r"}, ClassicDef: []string{"r"},
		},
		{
			ID: actionSaveDraft, Category: catBuffer, Title: "Save Active Rewrite Draft",
			Keywords: actionKeywords("save write commit rewrite draft"), Command: ":w",
			ModalDefault: []string{"<leader> b w"}, ClassicDef: []string{},
		},
		{
			ID: actionDiscardDraft, Category: catBuffer, Title: "Discard Unsaved Rewrite Draft",
			Keywords: actionKeywords("discard cancel abort rewrite draft"), Command: ":q!",
			ModalDefault: []string{"<leader> b x"}, ClassicDef: []string{},
		},
	}
}

func reviewAndViewLocalActions() []ActionSpec {
	return []ActionSpec{
		{
			ID: "tag_slow", Category: catReview, Title: "Tag Paragraph SLOW",
			Keywords:     actionKeywords("pacing skim"),
			ModalDefault: []string{"s"}, ClassicDef: []string{"s"},
		},
		{
			ID: "tag_confusing", Category: catReview, Title: "Tag Paragraph CONFUSING",
			Keywords:     actionKeywords("clarity action"),
			ModalDefault: []string{"u"}, ClassicDef: []string{"u"},
		},
		{
			ID: "tag_clunky", Category: catReview, Title: "Tag Paragraph CLUNKY",
			Keywords:     actionKeywords("prose voice"),
			ModalDefault: []string{"y"}, ClassicDef: []string{"y"},
		},
		{
			ID: "clear_tag", Category: catReview, Title: "Clear Paragraph Review Tag",
			Keywords:     actionKeywords("remove untag"),
			ModalDefault: []string{"x", "X"}, ClassicDef: []string{"X"},
		},
		{
			ID: "next_link", Category: catBible, Title: "Next Linked Entity",
			Keywords:     actionKeywords("relation graph"),
			ModalDefault: []string{"]"}, ClassicDef: []string{"]", "n", keyNameRight},
		},
		{
			ID: "prev_link", Category: catBible, Title: "Previous Linked Entity",
			Keywords:     actionKeywords("relation graph"),
			ModalDefault: []string{"["}, ClassicDef: []string{"[", "p", keyNameLeft},
		},
		{
			ID: "toggle_links", Category: catBible, Title: "Expand / Collapse Links",
			Keywords:     actionKeywords("relations chapters tree"),
			ModalDefault: []string{"x"}, ClassicDef: []string{"x"},
		},
		{
			ID: "toggle_corkboard", Category: catOutline, Title: "Toggle Corkboard / Stats Tab",
			Keywords:     actionKeywords("cards grid trends"),
			ModalDefault: []string{"m"}, ClassicDef: []string{"m"},
		},
		{
			ID: "filter_bible", Category: catBible, Title: "Filter Story Bible",
			Keywords:     actionKeywords("search notes"),
			ModalDefault: []string{"/"}, ClassicDef: []string{"F"},
		},
		{
			ID: "back_note", Category: catBible, Title: "Previous Story Bible Note",
			Keywords:     actionKeywords("history back"),
			ModalDefault: []string{keyNameBackspace}, ClassicDef: []string{keyNameBackspace, "B"},
		},
		{
			ID: "editor_save", Category: catEditor, Title: "Save Editor Buffer",
			Keywords:     actionKeywords("write commit"),
			ModalDefault: []string{"ctrl+s", "alt+enter"}, ClassicDef: []string{"ctrl+s", "alt+enter"},
		},
		{
			ID: "editor_cancel", Category: catEditor, Title: "Cancel / Pause Editor",
			Keywords:     actionKeywords("escape close"),
			ModalDefault: []string{keyNameEsc}, ClassicDef: []string{keyNameEsc},
		},
		{
			ID: actionEditorBold, Category: catEditor, Title: "Format Bold",
			Keywords:     actionKeywords("markdown strong"),
			ModalDefault: []string{"ctrl+b"}, ClassicDef: []string{"ctrl+b"},
		},
		{
			ID: actionEditorItalic, Category: catEditor, Title: "Format Italic",
			Keywords:     actionKeywords("markdown emphasis"),
			ModalDefault: []string{"alt+i", "ctrl+t"}, ClassicDef: []string{"alt+i", "ctrl+t"},
		},
	}
}

func editorMotionActions() []ActionSpec {
	return []ActionSpec{
		{
			ID: actionEditorWordLeft, Category: catEditor, Title: "Move Word Left",
			Keywords:     actionKeywords("cursor word back left"),
			ModalDefault: []string{"alt+left", "alt+b"}, ClassicDef: []string{"alt+left", "alt+b"},
		},
		{
			ID: actionEditorWordRight, Category: catEditor, Title: "Move Word Right",
			Keywords:     actionKeywords("cursor word forward right"),
			ModalDefault: []string{"alt+right", "alt+f"}, ClassicDef: []string{"alt+right", "alt+f"},
		},
		{
			ID: actionEditorSentenceLeft, Category: catEditor, Title: "Move Sentence Left",
			Keywords:     actionKeywords("cursor sentence back previous"),
			ModalDefault: []string{"ctrl+left"}, ClassicDef: []string{"ctrl+left"},
		},
		{
			ID: actionEditorSentenceRight, Category: catEditor, Title: "Move Sentence Right",
			Keywords:     actionKeywords("cursor sentence forward next"),
			ModalDefault: []string{"ctrl+right"}, ClassicDef: []string{"ctrl+right"},
		},
		{
			ID: actionEditorParaUp, Category: catEditor, Title: "Move Paragraph Up",
			Keywords:     actionKeywords("cursor paragraph previous up"),
			ModalDefault: []string{"ctrl+up"}, ClassicDef: []string{"ctrl+up"},
		},
		{
			ID: actionEditorParaDown, Category: catEditor, Title: "Move Paragraph Down",
			Keywords:     actionKeywords("cursor paragraph next down"),
			ModalDefault: []string{"ctrl+down"}, ClassicDef: []string{"ctrl+down"},
		},
		{
			ID: actionEditorDeleteWordBack, Category: catEditor, Title: "Delete Word Backward",
			Keywords:     actionKeywords("kill delete word back backspace"),
			ModalDefault: []string{"alt+backspace", "ctrl+backspace", "ctrl+w"},
			ClassicDef:   []string{"alt+backspace", "ctrl+backspace", "ctrl+w"},
		},
		{
			ID: actionEditorDeleteWordFwd, Category: catEditor, Title: "Delete Word Forward",
			Keywords:     actionKeywords("kill delete word forward"),
			ModalDefault: []string{"alt+delete", "ctrl+delete", "alt+d"},
			ClassicDef:   []string{"alt+delete", "ctrl+delete", "alt+d"},
		},
	}
}

func clipboardAndUndoActions() []ActionSpec {
	return []ActionSpec{
		{
			ID: actionEnterVisual, Category: catEditing, Title: "Visual Selection Mode",
			Keywords:     actionKeywords("visual select range highlight paragraphs"),
			Command:      ":visual",
			ModalDefault: []string{"V"}, ClassicDef: []string{"V"},
		},
		{
			ID: actionYankPara, Category: catBuffer, Title: "Yank Paragraph",
			Keywords:     actionKeywords("copy yank clipboard paragraph selection"),
			Command:      ":yank",
			ModalDefault: []string{"y", "<leader> b y"}, ClassicDef: []string{"<leader> b y"},
		},
		{
			ID: actionYankScene, Category: catBuffer, Title: "Yank Scene",
			Keywords:     actionKeywords("copy yank clipboard full scene"),
			Command:      ":yank-scene",
			ModalDefault: []string{"Y", "<leader> b Y"}, ClassicDef: []string{"<leader> b Y"},
		},
		{
			ID: actionCutPara, Category: catBuffer, Title: "Cut Paragraph",
			Keywords:     actionKeywords("cut delete kill clipboard paragraph selection"),
			Command:      ":cut",
			ModalDefault: []string{"d", "x", "<leader> b d"}, ClassicDef: []string{"<leader> b d"},
		},
		{
			ID: actionPasteBelow, Category: catBuffer, Title: "Paste Below",
			Keywords:     actionKeywords("paste insert clipboard after below"),
			Command:      ":paste",
			ModalDefault: []string{"p", "<leader> b p"}, ClassicDef: []string{"<leader> b p"},
		},
		{
			ID: actionPasteAbove, Category: catBuffer, Title: "Paste Above",
			Keywords:     actionKeywords("paste insert clipboard before above"),
			Command:      ":paste-above",
			ModalDefault: []string{"P", "<leader> b P"}, ClassicDef: []string{"<leader> b P"},
		},
		{
			ID: actionUndoEdit, Category: catBuffer, Title: "Undo Edit",
			Keywords:     actionKeywords("undo revert history rollback"),
			Command:      ":undo",
			ModalDefault: []string{"u", "<leader> b u"}, ClassicDef: []string{"u"},
		},
		{
			ID: actionRedoEdit, Category: catBuffer, Title: "Redo Edit",
			Keywords:     actionKeywords("redo reapply history forward"),
			Command:      ":redo",
			ModalDefault: []string{"ctrl+r", "<leader> b R"}, ClassicDef: []string{"ctrl+r"},
		},
	}
}

func editorActionSpec(id, title, keywords string, keys ...string) ActionSpec {
	return ActionSpec{
		ID:           id,
		Category:     catEditor,
		Title:        title,
		Keywords:     actionKeywords(keywords),
		ModalDefault: keys,
		ClassicDef:   slices.Clone(keys),
	}
}

func editorSelectionActions() []ActionSpec {
	return []ActionSpec{
		editorActionSpec(actionEditorSelectLeft, "Select Left", "select highlight char left", "shift+left"),
		editorActionSpec(actionEditorSelectRight, "Select Right", "select highlight char right", "shift+right"),
		editorActionSpec(actionEditorSelectUp, "Select Up", "select highlight line up", "shift+up"),
		editorActionSpec(actionEditorSelectDown, "Select Down", "select highlight line down", "shift+down"),
		editorActionSpec(
			actionEditorSelectWordLeft, "Select Word Left", "select highlight word back left", "alt+shift+left",
		),
		editorActionSpec(
			actionEditorSelectWordRight, "Select Word Right", "select highlight word forward right", "alt+shift+right",
		),
		editorActionSpec(
			actionEditorSelectSentenceLeft, "Select Sentence Left", "select highlight sentence back", "ctrl+shift+left",
		),
		editorActionSpec(
			actionEditorSelectSentenceRight,
			"Select Sentence Right",
			"select highlight sentence forward",
			"ctrl+shift+right",
		),
		editorActionSpec(
			actionEditorSelectParaUp, "Select Paragraph Up", "select highlight paragraph previous up", "ctrl+shift+up",
		),
		editorActionSpec(
			actionEditorSelectParaDown,
			"Select Paragraph Down",
			"select highlight paragraph next down",
			"ctrl+shift+down",
		),
		editorActionSpec(
			actionEditorSelectLineStart, "Select to Line Start", "select highlight line start home", "shift+home",
		),
		editorActionSpec(
			actionEditorSelectLineEnd, "Select to Line End", "select highlight line end", "shift+end",
		),
		editorActionSpec(actionEditorSelectAll, "Select All", "select all buffer", "ctrl+a"),
		editorActionSpec(actionEditorCopy, "Copy Selection", "copy clipboard selection", "ctrl+c"),
		editorActionSpec(actionEditorCut, "Cut Selection", "cut clipboard selection", "ctrl+x"),
		editorActionSpec(actionEditorPaste, "Paste Clipboard", "paste clipboard insert", "ctrl+v"),
		editorActionSpec(actionEditorUndo, "Undo Editor Change", "undo editor history", "ctrl+z"),
		editorActionSpec(actionEditorRedo, "Redo Editor Change", "redo editor history", "ctrl+y", "ctrl+shift+z"),
	}
}

// DefaultKeybindings returns a copy of all canonical modal action IDs mapped to default keys.
func DefaultKeybindings() map[string][]string {
	return DefaultKeybindingsForPreset(KeymapPresetModal)
}

// DefaultKeybindingsForPreset returns a copy of all canonical action IDs mapped to defaults
// for the requested preset ("modal" or "classic").
func DefaultKeybindingsForPreset(preset string) map[string][]string {
	norm, err := ParseKeymapPreset(preset)
	if err != nil {
		norm = KeymapPresetModal
	}
	actions := CanonicalActions()
	out := make(map[string][]string, len(actions))
	for _, sp := range actions {
		if norm == KeymapPresetClassic {
			out[sp.ID] = nonNilSliceClone(sp.ClassicDef)
		} else {
			out[sp.ID] = nonNilSliceClone(sp.ModalDefault)
		}
	}
	return out
}

// ResolveKeybindingList resolves all canonical studio actions for the requested preset and
// user overrides, returning display-formatted entries in canonical order.
func ResolveKeybindingList(preset string, overrides map[string][]string) []KeybindingEntry {
	km := NewKeyMapWithPreset(preset, overrides)
	resolvedOverrides, _ := normalizeKeyOverrides(overrides)
	actions := CanonicalActions()
	entries := make([]KeybindingEntry, 0, len(actions))
	for _, sp := range actions {
		bindings := km.BindingsFor(sp.ID)
		_, isOverridden := resolvedOverrides[sp.ID]
		entries = append(entries, KeybindingEntry{
			ID:         sp.ID,
			Category:   sp.Category,
			Title:      sp.Title,
			Bindings:   bindings,
			Display:    formatBindingsDisplay(bindings),
			Command:    sp.Command,
			Overridden: isOverridden,
		})
	}
	return entries
}

// NewKeyMap builds a studioKeyMap applying overrides onto the default modal preset.
func NewKeyMap(overrides map[string][]string) studioKeyMap {
	return NewKeyMapWithPreset(KeymapPresetModal, overrides)
}

// NewKeyMapWithPreset resolves all canonical actions for the selected preset, expands <leader>,
// applies legacy action aliases, honors explicit empty-slice unbinds, and builds lookup tables.
func NewKeyMapWithPreset(preset string, overrides map[string][]string) studioKeyMap {
	normPreset, err := ParseKeymapPreset(preset)
	if err != nil {
		normPreset = KeymapPresetModal
	}
	resolvedOverrides, warnings := normalizeKeyOverrides(overrides)
	leaderKey := resolveLeaderKey(normPreset, resolvedOverrides)

	km := studioKeyMap{
		LeaderKey:        leaderKey,
		Preset:           normPreset,
		HasLegacyAliases: len(warnings) > 0,
		LegacyWarnings:   warnings,
		rawByAction:      make(map[string][]string),
		directByAction:   make(map[string][]string),
		directKeyActions: make(map[string][]string),
		leaderSeqs:       make(map[string]string),
	}

	actions := CanonicalActions()
	overriddenSet := make(map[string]bool, len(resolvedOverrides))
	for id := range resolvedOverrides {
		overriddenSet[id] = true
	}

	registerGroup := func(onlyOverridden bool) {
		for _, sp := range actions {
			isOverridden := overriddenSet[sp.ID]
			if isOverridden != onlyOverridden {
				continue
			}
			rawList := presetBindingsForSpec(sp, normPreset)
			if isOverridden {
				rawList = resolvedOverrides[sp.ID]
			}
			registerActionBindings(&km, sp.ID, rawList, isOverridden)
		}
	}
	registerGroup(false)
	registerGroup(true)
	finalizeResolvedSequences(&km)
	bindKeyFields(&km, overriddenSet)
	return km
}

func normalizeKeyOverrides(overrides map[string][]string) (map[string][]string, []string) {
	if len(overrides) == 0 {
		return nil, nil
	}
	aliases := LegacyActionAliases()
	canonicalSet := make(map[string]bool, len(overrides))
	keys := make([]string, 0, len(overrides))
	for k := range overrides {
		trimmed := strings.TrimSpace(k)
		if trimmed == "" {
			continue
		}
		keys = append(keys, k)
		if _, isLegacy := aliases[trimmed]; !isLegacy {
			canonicalSet[trimmed] = true
		}
	}
	slices.Sort(keys)

	resolved := make(map[string][]string, len(keys))
	var warnings []string
	for _, rawKey := range keys {
		trimmed := strings.TrimSpace(rawKey)
		cleaned := cleanKeyBindings(overrides[rawKey])
		if target, isLegacy := aliases[trimmed]; isLegacy {
			warnings = append(
				warnings,
				fmt.Sprintf("legacy keybinding %q maps to %q (run 'novel studio keys migrate')", trimmed, target),
			)
			if !canonicalSet[target] {
				resolved[target] = cleaned
			}
			continue
		}
		resolved[trimmed] = cleaned
	}
	return resolved, warnings
}

func resolveLeaderKey(preset string, overrides map[string][]string) string {
	if rawList, exists := overrides[actionLeader]; exists {
		for _, item := range rawList {
			toks := tokenizeBinding(item, "")
			if len(toks) > 0 && toks[0] != "" {
				return toks[0]
			}
		}
		return ""
	}
	if preset == KeymapPresetClassic {
		return ""
	}
	return defaultLeaderKey
}

func presetBindingsForSpec(sp ActionSpec, preset string) []string {
	if preset == KeymapPresetClassic {
		return sp.ClassicDef
	}
	return sp.ModalDefault
}

func registerActionBindings(k *studioKeyMap, actionID string, rawList []string, overridden bool) {
	if len(rawList) == 0 {
		k.rawByAction[actionID] = []string{}
		k.directByAction[actionID] = []string{}
		return
	}
	var resolvedRaw []string
	var direct []string
	for _, entry := range rawList {
		tokens := tokenizeBinding(entry, k.LeaderKey)
		if len(tokens) == 0 {
			continue
		}
		joined := strings.Join(tokens, " ")
		if !slices.Contains(resolvedRaw, joined) {
			resolvedRaw = append(resolvedRaw, joined)
		}
		if len(tokens) == 1 {
			tok := tokens[0]
			if !slices.Contains(direct, tok) {
				direct = append(direct, tok)
			}
			if !slices.Contains(k.directKeyActions[tok], actionID) {
				k.directKeyActions[tok] = append(k.directKeyActions[tok], actionID)
			}
			continue
		}
		insertResolvedSequence(k, resolvedSequence{
			tokens:     tokens,
			actionID:   actionID,
			overridden: overridden,
		})
	}
	k.rawByAction[actionID] = nonNilSliceClone(resolvedRaw)
	k.directByAction[actionID] = nonNilSliceClone(direct)
}

func insertResolvedSequence(k *studioKeyMap, cand resolvedSequence) {
	kept := make([]resolvedSequence, 0, len(k.sequences)+1)
	for _, existing := range k.sequences {
		if sequencesConflict(existing.tokens, cand.tokens) {
			if cand.overridden || !existing.overridden {
				continue
			}
			return
		}
		kept = append(kept, existing)
	}
	kept = append(kept, cand)
	k.sequences = kept
}

func sequencesConflict(a, b []string) bool {
	minLen := min(len(a), len(b))
	return minLen > 0 && slices.Equal(a[:minLen], b[:minLen])
}

func finalizeResolvedSequences(k *studioKeyMap) {
	clear(k.leaderSeqs)
	for _, rs := range k.sequences {
		k.leaderSeqs[strings.Join(rs.tokens, " ")] = rs.actionID
	}
	for actionID, rawList := range k.rawByAction {
		if len(rawList) == 0 {
			continue
		}
		filtered := make([]string, 0, len(rawList))
		for _, entry := range rawList {
			if len(strings.Fields(entry)) < minSequenceTokens || k.leaderSeqs[entry] == actionID {
				filtered = append(filtered, entry)
			}
		}
		k.rawByAction[actionID] = nonNilSliceClone(filtered)
	}
}

func bindKeyFields(k *studioKeyMap, overridden map[string]bool) {
	for _, spec := range keyFieldTargets(k) {
		direct := k.directByAction[spec.action]
		if len(direct) == 0 {
			*spec.target = key.NewBinding(key.WithDisabled())
			continue
		}
		helpKey := spec.modalHelpKey
		if k.Preset == KeymapPresetClassic && spec.classicHelpKey != "" {
			helpKey = spec.classicHelpKey
		}
		if spec.helpDesc != "" && (overridden[spec.action] || helpKey == "") {
			helpKey = strings.Join(direct, "/")
		}
		if helpKey != "" || spec.helpDesc != "" {
			*spec.target = key.NewBinding(key.WithKeys(direct...), key.WithHelp(helpKey, spec.helpDesc))
		} else {
			*spec.target = key.NewBinding(key.WithKeys(direct...))
		}
	}
}

func keyFieldTargets(k *studioKeyMap) []keyFieldTarget {
	return slices.Concat(
		coreKeyFieldTargets(k),
		clipboardAndEditorKeyFieldTargets(k),
	)
}

func coreKeyFieldTargets(k *studioKeyMap) []keyFieldTarget {
	return []keyFieldTarget{
		{actionLeader, &k.Leader, "Space", "", "menus"},
		{actionCommandPalette, &k.CommandPalette, "C-p", "C-p", "palette"},
		{"line_down", &k.LineDown, "C-j/C-k", "C-j/C-k", "line"},
		{"line_up", &k.LineUp, "C-k", "C-k", "line up"},
		{keyNameDown, &k.Down, "j/k", "j/k", "para"},
		{keyNameUp, &k.Up, "k/↑", "k/↑", "para up"},
		{"page_down", &k.PageDown, "PgDn/C-d", "PgDn/Spc", "page"},
		{"page_up", &k.PageUp, "PgUp/C-u", "PgUp/b", "page up"},
		{"scene_start", &k.SceneStart, "Home/End", "Home/End", "scene edge"},
		{"scene_end", &k.SceneEnd, "End/$", "End/$", "scene end"},
		{"novel_start", &k.NovelStart, "g/G", "g/G", "novel start/end"},
		{"novel_end", &k.NovelEnd, "G", "G", "novel end"},
		{"next_scene", &k.NextScene, "]/[", "n/p", "scene"},
		{"prev_scene", &k.PrevScene, "[", "p", "prev scene"},
		{"next_chapter", &k.NextChapter, "}/{", "N/P", "chapter"},
		{"prev_chapter", &k.PrevChapter, "{", "P/{", "prev chap"},
		{"next_act", &k.NextAct, "(/):", "(/):", "act"},
		{"prev_act", &k.PrevAct, "(/<", "(/<", "prev act"},
		{actionFocusLeft, &k.FocusLeft, "C-h", "C-h", "left pane"},
		{actionFocusRight, &k.FocusRight, "C-l", "C-l", "right pane"},
		{actionTogglePaneFocus, &k.TogglePaneFocus, keyLabelTab, "", "pane"},
		{actionCommand, &k.Jump, ":", "J", "command"},
		{"cycle_width", &k.CycleWidth, "w/+/-", "w/+/-", "width"},
		{"widen_col", &k.WidenCol, "+", "+", "widen"},
		{"narrow_col", &k.NarrowCol, "-", "-", "narrow"},
		{actionNextView, &k.NextView, keyLabelTab, keyLabelTab, "view"},
		{actionPrevView, &k.PrevView, "S-Tab", "S-Tab", "prev view"},
		{"view_manuscript", &k.View1, "1-7", "1-7", "views"},
		{"view_bible", &k.View2, "", "", ""},
		{"view_outline", &k.View3, "", "", ""},
		{"view_stats", &k.View4, "", "", ""},
		{"view_search", &k.View5, "", "", ""},
		{actionViewReference, &k.View6, "", "", ""},
		{actionViewMatter, &k.View7, "", "", ""},
		{actionNewMatter, &k.NewMatter, "", "", "new matter"},
		{actionEditMatterMeta, &k.EditMatterMeta, "", "", "matter meta"},
		{actionDeleteMatter, &k.DeleteMatter, "", "", "del matter"},
		{actionChapterEpigraph, &k.ChapterEpigraph, "", "", "epigraph"},
		{"toggle_entities", &k.ToggleEntity, "e/a/c/t/l", "e/a/c/t/l", "layers"},
		{"toggle_attribution", &k.ToggleAttr, "", "", ""},
		{"toggle_comments", &k.ToggleComment, "", "", ""},
		{"toggle_tags", &k.ToggleTags, "", "", ""},
		{"toggle_lint", &k.ToggleLint, "", "", ""},
		{"toggle_follow", &k.ToggleFollow, "f", "f", "follow"},
		{actionEnterReview, &k.ToggleReview, "v", "v", "review"},
		{"toggle_zen", &k.ToggleZen, "z", "z", "zen"},
		{"toggle_spine", &k.ToggleSpine, "T", "T", "spine"},
		{"toggle_corkboard", &k.ToggleCorkboard, "m", "m", "corkboard"},
		{"tag_slow", &k.TagSlow, "s", "s", "SLOW"},
		{"tag_confusing", &k.TagConfusing, "u", "u", "CONFUSING"},
		{"tag_clunky", &k.TagClunky, "y", "y", "CLUNKY"},
		{"clear_tag", &k.ClearTag, "x/X", "X", "clear tag"},
		{"next_tag", &k.NextTag, ",/.", ",/.", "tag nav"},
		{"prev_tag", &k.PrevTag, ",", ",", "prev tag"},
		{actionOpenSelection, &k.OpenSelection, "↵", "↵", "open"},
		{actionInspect, &k.Inspect, "K", "i", "inspect"},
		{"next_link", &k.NextLink, "]", "]/n", "next link"},
		{"prev_link", &k.PrevLink, "[", "[/p", "prev link"},
		{"toggle_links", &k.ToggleLinks, "x", "x", "expand links"},
		{"filter_bible", &k.FilterBible, "/", "F", "filter bible"},
		{"back_note", &k.BackNote, "Bksp", "Bksp/B", "back note"},
		{actionInsert, &k.Edit, "↵/i", "E/C-e", "edit"},
		{"insert_below", &k.InsertBelow, "o/O", "o/O", "insert ¶"},
		{"insert_above", &k.InsertAbove, "O", "O", "insert above"},
		{actionDraftScene, &k.DraftScene, "A", "A", "draft scene"},
		{actionNewScene, &k.NewItem, "S", "S", "new scene"},
		{actionNewChapter, &k.NewChapter, "", "", "new chapter"},
		{actionRenameChapter, &k.RenameChapter, "", "", "rename chapter"},
		{actionRenameScene, &k.RenameScene, "", "", "rename scene"},
		{actionNewNote, &k.NewNote, "", "", "new note"},
		{"add_comment", &k.AddComment, "C", "C", cmdNameComment},
		{"resolve_comment", &k.ResolveComment, "R", "R", "resolve"},
		{actionSearch, &k.Search, "/", "/", "search"},
		{actionReload, &k.Reload, "r", "r", "reload"},
		{actionHelp, &k.Help, "?", "?", "help"},
		{actionQuit, &k.Quit, "q", "q", "quit"},
	}
}

func clipboardAndEditorKeyFieldTargets(k *studioKeyMap) []keyFieldTarget {
	return []keyFieldTarget{
		{actionEnterVisual, &k.EnterVisual, "V", "V", "visual"},
		{actionYankPara, &k.YankPara, "y", "", "yank"},
		{actionYankScene, &k.YankScene, "Y", "", "yank scene"},
		{actionCutPara, &k.CutPara, "d/x", "", "cut"},
		{actionPasteBelow, &k.PasteBelow, "p", "", "paste below"},
		{actionPasteAbove, &k.PasteAbove, "P", "", "paste above"},
		{actionUndoEdit, &k.UndoEdit, "u", "u", "undo"},
		{actionRedoEdit, &k.RedoEdit, "C-r", "C-r", "redo"},
		{"editor_save", &k.EditorSave, "C-s", "C-s", "save"},
		{"editor_cancel", &k.EditorCancel, "Esc", "Esc", "cancel"},
		{actionEditorBold, &k.EditorBold, "C-b", "C-b", "bold"},
		{actionEditorItalic, &k.EditorItalic, "M-i/C-t", "M-i/C-t", "italic"},
		{actionEditorWordLeft, &k.EditorWordLeft, "M-←/M-b", "M-←/M-b", "word left"},
		{actionEditorWordRight, &k.EditorWordRight, "M-→/M-f", "M-→/M-f", "word right"},
		{actionEditorSentenceLeft, &k.EditorSentenceLeft, "C-←", "C-←", "sentence left"},
		{actionEditorSentenceRight, &k.EditorSentenceRight, "C-→", "C-→", "sentence right"},
		{actionEditorParaUp, &k.EditorParaUp, "C-↑", "C-↑", "para up"},
		{actionEditorParaDown, &k.EditorParaDown, "C-↓", "C-↓", "para down"},
		{actionEditorDeleteWordBack, &k.EditorDeleteWordBack, "M-Bksp/C-w", "M-Bksp/C-w", "del word back"},
		{actionEditorDeleteWordFwd, &k.EditorDeleteWordFwd, "M-Del/M-d", "M-Del/M-d", "del word fwd"},
		{actionEditorSelectLeft, &k.EditorSelectLeft, "S-←", "S-←", "sel left"},
		{actionEditorSelectRight, &k.EditorSelectRight, "S-→", "S-→", "sel right"},
		{actionEditorSelectUp, &k.EditorSelectUp, "S-↑", "S-↑", "sel up"},
		{actionEditorSelectDown, &k.EditorSelectDown, "S-↓", "S-↓", "sel down"},
		{actionEditorSelectWordLeft, &k.EditorSelectWordLeft, "M-S-←", "M-S-←", "sel word left"},
		{actionEditorSelectWordRight, &k.EditorSelectWordRight, "M-S-→", "M-S-→", "sel word right"},
		{actionEditorSelectSentenceLeft, &k.EditorSelectSentenceLeft, "C-S-←", "C-S-←", "sel sent left"},
		{actionEditorSelectSentenceRight, &k.EditorSelectSentenceRight, "C-S-→", "C-S-→", "sel sent right"},
		{actionEditorSelectParaUp, &k.EditorSelectParaUp, "C-S-↑", "C-S-↑", "sel para up"},
		{actionEditorSelectParaDown, &k.EditorSelectParaDown, "C-S-↓", "C-S-↓", "sel para down"},
		{actionEditorSelectLineStart, &k.EditorSelectLineStart, "S-Home", "S-Home", "sel line start"},
		{actionEditorSelectLineEnd, &k.EditorSelectLineEnd, "S-End", "S-End", "sel line end"},
		{actionEditorSelectAll, &k.EditorSelectAll, "C-a", "C-a", "select all"},
		{actionEditorCopy, &k.EditorCopy, "C-c", "C-c", "copy"},
		{actionEditorCut, &k.EditorCut, "C-x", "C-x", "cut"},
		{actionEditorPaste, &k.EditorPaste, "C-v", "C-v", "paste"},
		{actionEditorUndo, &k.EditorUndo, "C-z", "C-z", "undo"},
		{actionEditorRedo, &k.EditorRedo, "C-y/C-S-z", "C-y/C-S-z", "redo"},
	}
}

// BindingsFor returns the resolved key or sequence bindings for an action ID (supporting legacy aliases).
func (k studioKeyMap) BindingsFor(actionID string) []string {
	id := resolveCanonicalActionID(actionID)
	return nonNilSliceClone(k.rawByAction[id])
}

// DisplayShortcut formats the primary resolved binding for an action ID for on-screen UI hints.
func (k studioKeyMap) DisplayShortcut(actionID string) string {
	bindings := k.BindingsFor(actionID)
	if len(bindings) == 0 {
		return ""
	}
	return formatSequenceDisplay(strings.Fields(bindings[0]))
}

// MatchesDirect reports whether a single key press matches a direct binding of actionID.
func (k studioKeyMap) MatchesDirect(actionID, keyStr string) bool {
	id := resolveCanonicalActionID(actionID)
	norm := normalizeKeyToken(keyStr)
	if norm == "" {
		return false
	}
	return slices.Contains(k.directByAction[id], norm)
}

// MatchLeaderSequence resolves an accumulated key sequence to a canonical action ID.
func (k studioKeyMap) MatchLeaderSequence(seq []string) (string, bool) {
	norm := normalizeKeySequence(seq)
	if len(norm) < minSequenceTokens {
		return "", false
	}
	actionID, ok := k.leaderSeqs[strings.Join(norm, " ")]
	return actionID, ok
}

// HasLeaderPrefix reports whether at least one multi-key sequence extends prefix.
func (k studioKeyMap) HasLeaderPrefix(seq []string) bool {
	norm := normalizeKeySequence(seq)
	if len(norm) == 0 {
		return false
	}
	for _, rs := range k.sequences {
		if len(rs.tokens) > len(norm) && slices.Equal(rs.tokens[:len(norm)], norm) {
			return true
		}
	}
	return false
}

// LeaderHintsForPrefix builds sorted Which-Key next-key hints dynamically from the resolved keymap.
func (k studioKeyMap) LeaderHintsForPrefix(prefix []string) []LeaderHint {
	norm := normalizeKeySequence(prefix)
	if len(norm) == 0 {
		return nil
	}
	specByID := actionSpecMap()
	groupChildren := make(map[string][]ActionSpec)
	leafAction := make(map[string]ActionSpec)
	seenFull := make(map[string]bool)

	for _, rs := range k.sequences {
		if len(rs.tokens) <= len(norm) || !slices.Equal(rs.tokens[:len(norm)], norm) {
			continue
		}
		fullKey := strings.Join(rs.tokens, " ")
		if seenFull[fullKey] {
			continue
		}
		seenFull[fullKey] = true

		winnerID := k.leaderSeqs[fullKey]
		spec := specByID[winnerID]
		nextKey := rs.tokens[len(norm)]
		if len(rs.tokens) == len(norm)+1 {
			leafAction[nextKey] = spec
		} else {
			groupChildren[nextKey] = append(groupChildren[nextKey], spec)
		}
	}

	hints := make([]LeaderHint, 0, len(groupChildren)+len(leafAction))
	for nextKey, children := range groupChildren {
		hints = append(hints, LeaderHint{
			Key:     nextKey,
			Label:   inferLeaderGroupLabel(nextKey, children),
			IsGroup: true,
		})
	}
	for nextKey, spec := range leafAction {
		if _, isGroup := groupChildren[nextKey]; isGroup {
			continue
		}
		hints = append(hints, LeaderHint{
			Key:     nextKey,
			Label:   shortWhichKeyLabel(spec),
			IsGroup: false,
		})
	}

	slices.SortFunc(hints, func(a, b LeaderHint) int {
		aLeader := a.Key == k.LeaderKey
		bLeader := b.Key == k.LeaderKey
		if aLeader != bLeader {
			if aLeader {
				return -1
			}
			return 1
		}
		if c := cmp.Compare(strings.ToLower(a.Key), strings.ToLower(b.Key)); c != 0 {
			return c
		}
		return cmp.Compare(a.Key, b.Key)
	})
	return hints
}

// RetiredClassicHint returns an onboarding status hint when a user presses an unbound classic
// single-key shortcut in modal NORMAL mode. Returns ("", false) in classic mode or when bound.
func (k studioKeyMap) RetiredClassicHint(keyStr string) (string, bool) {
	if k.Preset == KeymapPresetClassic {
		return "", false
	}
	norm := normalizeKeyToken(keyStr)
	if norm == "" || len(k.directKeyActions[norm]) > 0 {
		return "", false
	}
	retired, ok := retiredClassicTable()[norm]
	if !ok {
		return "", false
	}
	spec := actionSpecMap()[retired.actionID]
	shortcut := k.DisplayShortcut(retired.actionID)
	paletteKey := k.DisplayShortcut(actionCommandPalette)
	if paletteKey == "" {
		paletteKey = defaultPaletteKeyLabel
	}

	alt := paletteKey
	if spec.Command != "" {
		alt = paletteKey + " · " + spec.Command
	}
	if shortcut == "" {
		return fmt.Sprintf("%s is unbound (use %s)", retired.label, alt), true
	}
	return fmt.Sprintf("%s moved to %s (or %s)", retired.label, shortcut, alt), true
}

func retiredClassicTable() map[string]retiredClassicSpec {
	return map[string]retiredClassicSpec{
		"e": {actionID: "toggle_entities", label: "Entities"},
		"a": {actionID: "toggle_attribution", label: "Attribution"},
		"c": {actionID: "toggle_comments", label: "Comments"},
		"t": {actionID: "toggle_tags", label: "Review tags"},
		"l": {actionID: "toggle_lint", label: "Craft lint"},
		"w": {actionID: "cycle_width", label: "Column width"},
		"f": {actionID: "toggle_follow", label: "Follow mode"},
		"T": {actionID: "toggle_spine", label: "Spine rail"},
		"E": {actionID: actionInsert, label: "Edit"},
		"J": {actionID: actionCommand, label: "Command / Jump"},
		"1": {actionID: "view_manuscript", label: "Manuscript view"},
		"2": {actionID: "view_bible", label: "Story Bible view"},
		"3": {actionID: "view_outline", label: "Outline view"},
		"4": {actionID: "view_stats", label: "Stats view"},
		"5": {actionID: "view_search", label: "Search view"},
		"6": {actionID: actionViewReference, label: "Reference view"},
		"7": {actionID: actionViewMatter, label: "Matter view"},
		"z": {actionID: "toggle_zen", label: "Zen mode"},
		"r": {actionID: actionReload, label: "Reload"},
		"C": {actionID: "add_comment", label: "Add comment"},
		"R": {actionID: "resolve_comment", label: "Resolve comment"},
		"S": {actionID: actionNewScene, label: "New scene"},
		"n": {actionID: "next_scene", label: "Next scene"},
		"p": {actionID: "prev_scene", label: "Previous scene"},
		"N": {actionID: "next_chapter", label: "Next chapter"},
		"P": {actionID: "prev_chapter", label: "Previous chapter"},
	}
}

func inferLeaderGroupLabel(groupKey string, children []ActionSpec) string {
	if groupKey == "m" && hasMatterAction(children) {
		return catMatter
	}
	counts := make(map[string]int, len(children))
	bestCat := ""
	bestCount := 0
	for _, ch := range children {
		if ch.Category == "" {
			continue
		}
		counts[ch.Category]++
		if counts[ch.Category] > bestCount || (counts[ch.Category] == bestCount && ch.Category < bestCat) {
			bestCat = ch.Category
			bestCount = counts[ch.Category]
		}
	}
	if bestCat != "" {
		return bestCat
	}
	switch groupKey {
	case "v":
		return catViews
	case "l":
		return catLayers
	case "c":
		return catComments
	case "n":
		return catNew
	case "b":
		return catBuffer
	case "r":
		return catRewrite
	case "a":
		return catAssets
	case "m":
		return catMatter
	default:
		return strings.ToUpper(groupKey)
	}
}

func hasMatterAction(children []ActionSpec) bool {
	for _, ch := range children {
		switch ch.ID {
		case actionViewMatter, actionNewMatter, actionEditMatterMeta, actionDeleteMatter:
			return true
		}
	}
	return false
}

func shortWhichKeyLabel(sp ActionSpec) string {
	switch sp.ID {
	case actionCommandPalette:
		return catPalette
	case actionYankPara:
		return "Yank ¶"
	case actionYankScene:
		return "Yank Scene"
	case actionCutPara:
		return "Cut ¶"
	case actionPasteBelow:
		return "Paste Below"
	case actionPasteAbove:
		return "Paste Above"
	case actionUndoEdit:
		return "Undo"
	case actionRedoEdit:
		return "Redo"
	case actionDraftScene:
		return "Draft Scene"
	case actionNewChapter:
		return "New Chapter"
	case actionRenameChapter:
		return "Rename Ch"
	case actionRenameScene:
		return "Rename Sc"
	case actionViewMatter:
		return catMatter
	case actionNewMatter:
		return "New Matter"
	case actionEditMatterMeta:
		return "Matter Meta"
	case actionDeleteMatter:
		return "Del Matter"
	case actionChapterEpigraph:
		return "Epigraph"
	}
	if sp.Title != "" {
		return sp.Title
	}
	return sp.ID
}

func actionSpecMap() map[string]ActionSpec {
	actions := CanonicalActions()
	m := make(map[string]ActionSpec, len(actions))
	for _, sp := range actions {
		m[sp.ID] = sp
	}
	return m
}

func resolveCanonicalActionID(id string) string {
	trimmed := strings.TrimSpace(id)
	if canonical, ok := LegacyActionAliases()[trimmed]; ok {
		return canonical
	}
	return trimmed
}

func cleanKeyBindings(in []string) []string {
	out := make([]string, 0, len(in))
	for _, raw := range in {
		if raw == " " {
			out = append(out, defaultLeaderKey)
			continue
		}
		if t := strings.TrimSpace(raw); t != "" {
			out = append(out, t)
		}
	}
	return out
}

func tokenizeBinding(raw, leaderKey string) []string {
	if raw == " " {
		return []string{defaultLeaderKey}
	}
	fields := strings.Fields(raw)
	if len(fields) == 0 {
		return nil
	}
	tokens := make([]string, 0, len(fields))
	for _, f := range fields {
		if strings.EqualFold(f, leaderPlaceholder) {
			if leaderKey == "" {
				return nil
			}
			tokens = append(tokens, leaderKey)
			continue
		}
		norm := normalizeKeyToken(f)
		if norm == "" {
			return nil
		}
		tokens = append(tokens, norm)
	}
	return tokens
}

func normalizeKeySequence(seq []string) []string {
	out := make([]string, 0, len(seq))
	for _, s := range seq {
		tok := normalizeKeyToken(s)
		if tok != "" {
			out = append(out, tok)
		}
	}
	return out
}

func normalizeKeyToken(tok string) string {
	if tok == " " {
		return defaultLeaderKey
	}
	trimmed := strings.TrimSpace(tok)
	if trimmed == "" {
		return ""
	}
	lower := strings.ToLower(trimmed)
	switch lower {
	case defaultLeaderKey, "spc":
		return defaultLeaderKey
	case keyNameEnter, "return":
		return keyNameEnter
	case keyNameEsc, "escape":
		return keyNameEsc
	case keyNameBackspace, "bksp":
		return keyNameBackspace
	case keyNameDelete, "del":
		return keyNameDelete
	case keyNamePgDown, "pgdn":
		return keyNamePgDown
	case keyNameTab, keyNameShiftTab, keyNamePgUp, keyNameHome, keyNameEnd,
		keyNameUp, keyNameDown, keyNameLeft, keyNameRight:
		return lower
	default:
		return normalizeModifierOrOtherToken(trimmed, lower)
	}
}

func normalizeModifierOrOtherToken(trimmed, lower string) string {
	for _, prefix := range []string{"ctrl+", "alt+", "shift+"} {
		if rest, ok := strings.CutPrefix(lower, prefix); ok && rest != "" {
			if normRest := normalizeKeyToken(rest); normRest != "" {
				return prefix + normRest
			}
			return lower
		}
	}
	if isFunctionKeyToken(lower) {
		return lower
	}
	return trimmed
}

func isFunctionKeyToken(lower string) bool {
	if len(lower) < minFKeyDigits || len(lower) > maxFKeyLen || lower[0] != 'f' {
		return false
	}
	for _, r := range lower[1:] {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func formatBindingsDisplay(bindings []string) string {
	if len(bindings) == 0 {
		return ""
	}
	parts := make([]string, 0, len(bindings))
	for _, b := range bindings {
		if formatted := formatSequenceDisplay(strings.Fields(b)); formatted != "" {
			parts = append(parts, formatted)
		}
	}
	return strings.Join(parts, ", ")
}

func formatSequenceDisplay(tokens []string) string {
	if len(tokens) == 0 {
		return ""
	}
	formatted := make([]string, 0, len(tokens))
	for _, tok := range tokens {
		formatted = append(formatted, formatKeyToken(tok))
	}
	return strings.Join(formatted, " ")
}

func formatKeyToken(tok string) string {
	norm := normalizeKeyToken(tok)
	switch norm {
	case defaultLeaderKey:
		return "Space"
	case keyNameEnter:
		return "Enter"
	case keyNameEsc:
		return "Esc"
	case keyNameTab:
		return keyLabelTab
	case keyNameShiftTab:
		return "Shift+Tab"
	case keyNameBackspace:
		return "Bksp"
	case keyNameDelete:
		return "Del"
	case keyNamePgUp:
		return "PgUp"
	case keyNamePgDown:
		return "PgDn"
	case keyNameHome:
		return "Home"
	case keyNameEnd:
		return "End"
	case keyNameUp:
		return "↑"
	case keyNameDown:
		return "↓"
	case keyNameLeft:
		return "←"
	case keyNameRight:
		return "→"
	default:
		return formatModifierOrFKey(norm)
	}
}

func formatModifierOrFKey(norm string) string {
	for _, prefix := range []struct {
		raw   string
		label string
	}{
		{"ctrl+", "Ctrl+"},
		{"alt+", "Alt+"},
		{"shift+", "Shift+"},
	} {
		if rest, ok := strings.CutPrefix(norm, prefix.raw); ok && rest != "" {
			if len(rest) == 1 {
				return prefix.label + strings.ToUpper(rest)
			}
			return prefix.label + formatKeyToken(rest)
		}
	}
	if isFunctionKeyToken(norm) {
		return strings.ToUpper(norm)
	}
	return norm
}

func nonNilSliceClone(in []string) []string {
	if len(in) == 0 {
		return []string{}
	}
	return slices.Clone(in)
}

// ShortHelp returns keybindings shown in the compact bottom help bar.
func (k studioKeyMap) ShortHelp() []key.Binding {
	return []key.Binding{
		k.Down, k.NextScene, k.NextChapter, k.Jump, k.CycleWidth,
		k.Edit, k.InsertBelow, k.ToggleReview, k.ToggleZen, k.NextTag,
		k.AddComment, k.ResolveComment, k.ToggleEntity, k.Inspect, k.Search, k.Help, k.Quit,
	}
}

// FullHelp returns grouped keybindings for expanded help display.
func (k studioKeyMap) FullHelp() [][]key.Binding {
	return [][]key.Binding{
		{k.LineDown, k.Down, k.PageDown, k.PageUp, k.SceneStart, k.NovelStart},
		{k.NextScene, k.PrevScene, k.NextChapter, k.PrevChapter, k.NextAct, k.Jump},
		{k.Edit, k.InsertBelow, k.NewItem, k.AddComment, k.ResolveComment, k.BackNote},
		{
			k.ToggleReview,
			k.ToggleZen,
			k.ToggleSpine,
			k.ToggleCorkboard,
			k.TagSlow,
			k.TagConfusing,
			k.TagClunky,
			k.ClearTag,
		},
		{
			k.NextTag,
			k.PrevTag,
			k.CycleWidth,
			k.ToggleEntity,
			k.ToggleFollow,
			k.OpenSelection,
			k.Inspect,
			k.Search,
			k.Reload,
			k.Quit,
		},
	}
}
