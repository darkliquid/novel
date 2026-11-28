package studio

import (
	"slices"
	"strings"

	"charm.land/bubbles/v2/key"
)

const (
	keyNameEnter = "enter"
	keyNameEsc   = "esc"
)

// studioKeyMap defines structured Bubble Tea v2 keybindings implementing help.KeyMap
// with full user customizability via layered config.
type studioKeyMap struct {
	LineDown        key.Binding
	LineUp          key.Binding
	Down            key.Binding
	Up              key.Binding
	PageDown        key.Binding
	PageUp          key.Binding
	SceneStart      key.Binding
	SceneEnd        key.Binding
	NovelStart      key.Binding
	NovelEnd        key.Binding
	NextScene       key.Binding
	PrevScene       key.Binding
	NextChapter     key.Binding
	PrevChapter     key.Binding
	NextAct         key.Binding
	PrevAct         key.Binding
	Jump            key.Binding
	CycleWidth      key.Binding
	WidenCol        key.Binding
	NarrowCol       key.Binding
	NextView        key.Binding
	PrevView        key.Binding
	View1           key.Binding
	View2           key.Binding
	View3           key.Binding
	View4           key.Binding
	View5           key.Binding
	ToggleEntity    key.Binding
	ToggleAttr      key.Binding
	ToggleComment   key.Binding
	ToggleTags      key.Binding
	ToggleLint      key.Binding
	ToggleFollow    key.Binding
	ToggleReview    key.Binding
	ToggleZen       key.Binding
	ToggleSpine     key.Binding
	ToggleCorkboard key.Binding
	TagSlow         key.Binding
	TagConfusing    key.Binding
	TagClunky       key.Binding
	ClearTag        key.Binding
	NextTag         key.Binding
	PrevTag         key.Binding
	Inspect         key.Binding
	NextLink        key.Binding
	PrevLink        key.Binding
	ToggleLinks     key.Binding
	FilterBible     key.Binding
	BackNote        key.Binding
	Edit            key.Binding
	InsertBelow     key.Binding
	InsertAbove     key.Binding
	NewItem         key.Binding
	AddComment      key.Binding
	ResolveComment  key.Binding
	EditorSave      key.Binding
	EditorCancel    key.Binding
	EditorBold      key.Binding
	EditorItalic    key.Binding
	Search          key.Binding
	Reload          key.Binding
	Help            key.Binding
	Quit            key.Binding
}

type keyBindingSpec struct {
	action   string
	target   *key.Binding
	defaults []string
	helpKey  string
	helpDesc string
}

// DefaultKeybindings returns a copy of all customizable action names mapped to default keys.
func DefaultKeybindings() map[string][]string {
	var km studioKeyMap
	specs := keyMapSpecs(&km)
	out := make(map[string][]string, len(specs))
	for _, sp := range specs {
		out[sp.action] = slices.Clone(sp.defaults)
	}
	return out
}

// NewKeyMap builds a studioKeyMap applying any non-empty key overrides from config.
func NewKeyMap(overrides map[string][]string) studioKeyMap {
	var km studioKeyMap
	for _, sp := range keyMapSpecs(&km) {
		keys := sp.defaults
		helpKey := sp.helpKey
		if custom := cleanKeys(overrides[sp.action]); len(custom) > 0 {
			keys = custom
			if sp.helpDesc != "" {
				helpKey = strings.Join(custom, "/")
			}
		}
		if helpKey != "" || sp.helpDesc != "" {
			*sp.target = key.NewBinding(key.WithKeys(keys...), key.WithHelp(helpKey, sp.helpDesc))
		} else {
			*sp.target = key.NewBinding(key.WithKeys(keys...))
		}
	}
	return km
}

func keyMapSpecs(k *studioKeyMap) []keyBindingSpec {
	return []keyBindingSpec{
		{"line_down", &k.LineDown, []string{"ctrl+j", "alt+down"}, "C-j/C-k", "line"},
		{"line_up", &k.LineUp, []string{"ctrl+k", "alt+up"}, "C-k", "line up"},
		{"down", &k.Down, []string{"j", "down"}, "j/k", "para"},
		{"up", &k.Up, []string{"k", "up"}, "k/↑", "para up"},
		{"page_down", &k.PageDown, []string{"pgdown", "ctrl+d", "space"}, "PgDn/Spc", "page"},
		{"page_up", &k.PageUp, []string{"pgup", "ctrl+u", "b"}, "PgUp/b", "page up"},
		{"scene_start", &k.SceneStart, []string{"home", "0"}, "Home/End", "scene edge"},
		{"scene_end", &k.SceneEnd, []string{"end", "$"}, "End/$", "scene end"},
		{"novel_start", &k.NovelStart, []string{"g"}, "g/G", "novel start/end"},
		{"novel_end", &k.NovelEnd, []string{"G"}, "G", "novel end"},
		{"next_scene", &k.NextScene, []string{"n", "right", "]"}, "n/p", "scene"},
		{"prev_scene", &k.PrevScene, []string{"p", "left", "["}, "p", "prev scene"},
		{"next_chapter", &k.NextChapter, []string{"N", "}"}, "N/P", "chapter"},
		{"prev_chapter", &k.PrevChapter, []string{"P", "{"}, "P/{", "prev chap"},
		{"next_act", &k.NextAct, []string{")", ">"}, "(/):", "act"},
		{"prev_act", &k.PrevAct, []string{"(", "<"}, "(/<", "prev act"},
		{"jump", &k.Jump, []string{"J", ":"}, "J", "jump"},
		{"cycle_width", &k.CycleWidth, []string{"w"}, "w/+/-", "width"},
		{"widen_col", &k.WidenCol, []string{"+", "="}, "+", "widen"},
		{"narrow_col", &k.NarrowCol, []string{"-"}, "-", "narrow"},
		{"next_view", &k.NextView, []string{"tab"}, "Tab", "view"},
		{"prev_view", &k.PrevView, []string{"shift+tab"}, "S-Tab", "prev view"},
		{"view_manuscript", &k.View1, []string{"1", "f1"}, "1-5", "views"},
		{"view_bible", &k.View2, []string{"2", "f2"}, "", ""},
		{"view_outline", &k.View3, []string{"3", "f3"}, "", ""},
		{"view_stats", &k.View4, []string{"4", "f4"}, "", ""},
		{"view_search", &k.View5, []string{"5", "f5"}, "", ""},
		{"toggle_entities", &k.ToggleEntity, []string{"e"}, "e/a/c/t/l", "layers"},
		{"toggle_attribution", &k.ToggleAttr, []string{"a"}, "", ""},
		{"toggle_comments", &k.ToggleComment, []string{"c"}, "", ""},
		{"toggle_tags", &k.ToggleTags, []string{"t"}, "", ""},
		{"toggle_lint", &k.ToggleLint, []string{"l"}, "", ""},
		{"toggle_follow", &k.ToggleFollow, []string{"f"}, "f", "follow"},
		{"toggle_review", &k.ToggleReview, []string{"v"}, "v", "review"},
		{"toggle_zen", &k.ToggleZen, []string{"z"}, "z", "zen"},
		{"toggle_spine", &k.ToggleSpine, []string{"T", "\\"}, "T", "spine"},
		{"toggle_corkboard", &k.ToggleCorkboard, []string{"m"}, "m", "corkboard"},
		{"tag_slow", &k.TagSlow, []string{"s"}, "s", "SLOW"},
		{"tag_confusing", &k.TagConfusing, []string{"u"}, "u", "CONFUSING"},
		{"tag_clunky", &k.TagClunky, []string{"y"}, "y", "CLUNKY"},
		{"clear_tag", &k.ClearTag, []string{"X"}, "X", "clear tag"},
		{"next_tag", &k.NextTag, []string{".", "'"}, ",/.", "tag nav"},
		{"prev_tag", &k.PrevTag, []string{",", ";"}, ",", "prev tag"},
		{"inspect", &k.Inspect, []string{keyNameEnter, "i"}, "↵/i", "inspect"},
		{"next_link", &k.NextLink, []string{"]", "n", "right"}, "]/n", "next link"},
		{"prev_link", &k.PrevLink, []string{"[", "p", "left"}, "[/p", "prev link"},
		{"toggle_links", &k.ToggleLinks, []string{"x"}, "x", "expand links"},
		{"filter_bible", &k.FilterBible, []string{"F"}, "F", "filter bible"},
		{"back_note", &k.BackNote, []string{"backspace", "B"}, "Bksp/B", "back note"},
		{"edit", &k.Edit, []string{"E", "ctrl+e"}, "E/C-e", "edit"},
		{"insert_below", &k.InsertBelow, []string{"o"}, "o/O", "insert ¶"},
		{"insert_above", &k.InsertAbove, []string{"O"}, "O", "insert above"},
		{"new_item", &k.NewItem, []string{"S"}, "S", "new scene/note"},
		{"add_comment", &k.AddComment, []string{"C"}, "C", "comment"},
		{"resolve_comment", &k.ResolveComment, []string{"R"}, "R", "resolve"},
		{"editor_save", &k.EditorSave, []string{"ctrl+s", "alt+enter"}, "C-s", "save"},
		{"editor_cancel", &k.EditorCancel, []string{keyNameEsc}, "Esc", "cancel"},
		{"editor_bold", &k.EditorBold, []string{"ctrl+b", "alt+b"}, "C-b", "bold"},
		{"editor_italic", &k.EditorItalic, []string{"alt+i", "ctrl+t"}, "M-i/C-t", "italic"},
		{"search", &k.Search, []string{"/"}, "/", "search"},
		{"reload", &k.Reload, []string{"r"}, "r", "reload"},
		{"help", &k.Help, []string{"?"}, "?", "help"},
		{"quit", &k.Quit, []string{"q", "ctrl+c"}, "q", "quit"},
	}
}

func cleanKeys(in []string) []string {
	var out []string
	for _, k := range in {
		if t := strings.TrimSpace(k); t != "" {
			out = append(out, t)
		}
	}
	return out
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
		{k.NextTag, k.PrevTag, k.CycleWidth, k.ToggleEntity, k.ToggleFollow, k.Inspect, k.Search, k.Reload, k.Quit},
	}
}
