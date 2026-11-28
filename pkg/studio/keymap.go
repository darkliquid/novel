package studio

import "charm.land/bubbles/v2/key"

// studioKeyMap defines structured Bubble Tea v2 keybindings implementing help.KeyMap.
type studioKeyMap struct {
	LineDown      key.Binding
	LineUp        key.Binding
	Down          key.Binding
	Up            key.Binding
	PageDown      key.Binding
	PageUp        key.Binding
	SceneStart    key.Binding
	SceneEnd      key.Binding
	NovelStart    key.Binding
	NovelEnd      key.Binding
	NextScene     key.Binding
	PrevScene     key.Binding
	NextChapter   key.Binding
	PrevChapter   key.Binding
	NextAct       key.Binding
	PrevAct       key.Binding
	Jump          key.Binding
	CycleWidth    key.Binding
	WidenCol      key.Binding
	NarrowCol     key.Binding
	NextView      key.Binding
	PrevView      key.Binding
	View1         key.Binding
	View2         key.Binding
	View3         key.Binding
	View4         key.Binding
	View5         key.Binding
	ToggleEntity  key.Binding
	ToggleAttr    key.Binding
	ToggleComment key.Binding
	ToggleLint    key.Binding
	ToggleFollow  key.Binding
	Inspect       key.Binding
	Search        key.Binding
	Reload        key.Binding
	Help          key.Binding
	Quit          key.Binding
}

func defaultKeyMap() studioKeyMap {
	return studioKeyMap{
		LineDown:      key.NewBinding(key.WithKeys("ctrl+j", "alt+down"), key.WithHelp("C-j/C-k", "line")),
		LineUp:        key.NewBinding(key.WithKeys("ctrl+k", "alt+up"), key.WithHelp("C-k", "line up")),
		Down:          key.NewBinding(key.WithKeys("j", "down"), key.WithHelp("j/k", "para")),
		Up:            key.NewBinding(key.WithKeys("k", "up"), key.WithHelp("k/↑", "para up")),
		PageDown:      key.NewBinding(key.WithKeys("pgdown", "ctrl+d", "space"), key.WithHelp("PgDn/Spc", "page")),
		PageUp:        key.NewBinding(key.WithKeys("pgup", "ctrl+u", "b"), key.WithHelp("PgUp/b", "page up")),
		SceneStart:    key.NewBinding(key.WithKeys("home", "0"), key.WithHelp("Home/End", "scene edge")),
		SceneEnd:      key.NewBinding(key.WithKeys("end", "$"), key.WithHelp("End/$", "scene end")),
		NovelStart:    key.NewBinding(key.WithKeys("g"), key.WithHelp("g/G", "novel start/end")),
		NovelEnd:      key.NewBinding(key.WithKeys("G"), key.WithHelp("G", "novel end")),
		NextScene:     key.NewBinding(key.WithKeys("n", "right", "]"), key.WithHelp("n/p", "scene")),
		PrevScene:     key.NewBinding(key.WithKeys("p", "left", "["), key.WithHelp("p", "prev scene")),
		NextChapter:   key.NewBinding(key.WithKeys("N", "}"), key.WithHelp("N/P", "chapter")),
		PrevChapter:   key.NewBinding(key.WithKeys("P", "{"), key.WithHelp("P/{", "prev chap")),
		NextAct:       key.NewBinding(key.WithKeys(")", ">"), key.WithHelp("(/):", "act")),
		PrevAct:       key.NewBinding(key.WithKeys("(", "<"), key.WithHelp("(/<", "prev act")),
		Jump:          key.NewBinding(key.WithKeys("J", ":"), key.WithHelp("J", "jump")),
		CycleWidth:    key.NewBinding(key.WithKeys("w"), key.WithHelp("w/+/-", "width")),
		WidenCol:      key.NewBinding(key.WithKeys("+", "="), key.WithHelp("+", "widen")),
		NarrowCol:     key.NewBinding(key.WithKeys("-"), key.WithHelp("-", "narrow")),
		NextView:      key.NewBinding(key.WithKeys("tab"), key.WithHelp("Tab", "view")),
		PrevView:      key.NewBinding(key.WithKeys("shift+tab"), key.WithHelp("S-Tab", "prev view")),
		View1:         key.NewBinding(key.WithKeys("1", "f1"), key.WithHelp("1-5", "views")),
		View2:         key.NewBinding(key.WithKeys("2", "f2")),
		View3:         key.NewBinding(key.WithKeys("3", "f3")),
		View4:         key.NewBinding(key.WithKeys("4", "f4")),
		View5:         key.NewBinding(key.WithKeys("5", "f5")),
		ToggleEntity:  key.NewBinding(key.WithKeys("e"), key.WithHelp("e/a/c/l", "layers")),
		ToggleAttr:    key.NewBinding(key.WithKeys("a")),
		ToggleComment: key.NewBinding(key.WithKeys("c")),
		ToggleLint:    key.NewBinding(key.WithKeys("l")),
		ToggleFollow:  key.NewBinding(key.WithKeys("f"), key.WithHelp("f", "follow")),
		Inspect:       key.NewBinding(key.WithKeys("enter", "i"), key.WithHelp("↵/i", "inspect")),
		Search:        key.NewBinding(key.WithKeys("/"), key.WithHelp("/", "search")),
		Reload:        key.NewBinding(key.WithKeys("r"), key.WithHelp("r", "reload")),
		Help:          key.NewBinding(key.WithKeys("?"), key.WithHelp("?", "help")),
		Quit:          key.NewBinding(key.WithKeys("q", "ctrl+c"), key.WithHelp("q", "quit")),
	}
}

// ShortHelp returns keybindings shown in the compact bottom help bar.
func (k studioKeyMap) ShortHelp() []key.Binding {
	return []key.Binding{
		k.Down, k.PageDown, k.NextScene, k.NextChapter, k.NextAct, k.NovelStart,
		k.Jump, k.CycleWidth, k.ToggleEntity, k.ToggleFollow, k.Inspect, k.Search, k.Help, k.Quit,
	}
}

// FullHelp returns grouped keybindings for expanded help display.
func (k studioKeyMap) FullHelp() [][]key.Binding {
	return [][]key.Binding{
		{k.LineDown, k.Down, k.PageDown, k.PageUp, k.SceneStart, k.NovelStart},
		{k.NextScene, k.PrevScene, k.NextChapter, k.PrevChapter, k.NextAct, k.Jump},
		{k.CycleWidth, k.WidenCol, k.NarrowCol, k.View1, k.NextView},
		{k.ToggleEntity, k.ToggleFollow, k.Inspect, k.Search, k.Reload, k.Quit},
	}
}
