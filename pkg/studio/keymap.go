package studio

import "charm.land/bubbles/v2/key"

// studioKeyMap defines structured Bubble Tea v2 keybindings implementing help.KeyMap.
type studioKeyMap struct {
	Down          key.Binding
	Up            key.Binding
	PageDown      key.Binding
	PageUp        key.Binding
	Top           key.Binding
	Bottom        key.Binding
	NextScene     key.Binding
	PrevScene     key.Binding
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
		Down:          key.NewBinding(key.WithKeys("j", "down"), key.WithHelp("j/↓", "down")),
		Up:            key.NewBinding(key.WithKeys("k", "up"), key.WithHelp("k/↑", "up")),
		PageDown:      key.NewBinding(key.WithKeys("pgdown", "ctrl+d"), key.WithHelp("PgDn", "page down")),
		PageUp:        key.NewBinding(key.WithKeys("pgup", "ctrl+u"), key.WithHelp("PgUp", "page up")),
		Top:           key.NewBinding(key.WithKeys("home"), key.WithHelp("Home", "start")),
		Bottom:        key.NewBinding(key.WithKeys("end", "G"), key.WithHelp("End", "end")),
		NextScene:     key.NewBinding(key.WithKeys("n", "right", "]"), key.WithHelp("n/p", "scene")),
		PrevScene:     key.NewBinding(key.WithKeys("p", "left", "["), key.WithHelp("p", "prev scene")),
		NextView:      key.NewBinding(key.WithKeys("tab"), key.WithHelp("Tab", "next view")),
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
		Inspect:       key.NewBinding(key.WithKeys("enter", "g"), key.WithHelp("g/↵", "inspect")),
		Search:        key.NewBinding(key.WithKeys("/"), key.WithHelp("/", "search")),
		Reload:        key.NewBinding(key.WithKeys("r"), key.WithHelp("r", "reload")),
		Help:          key.NewBinding(key.WithKeys("?"), key.WithHelp("?", "help")),
		Quit:          key.NewBinding(key.WithKeys("q", "ctrl+c"), key.WithHelp("q", "quit")),
	}
}

// ShortHelp returns keybindings shown in the compact bottom help bar.
func (k studioKeyMap) ShortHelp() []key.Binding {
	return []key.Binding{
		k.Down, k.Up, k.PageDown, k.NextScene, k.ToggleEntity, k.ToggleFollow,
		k.Inspect, k.View1, k.Search, k.Help, k.Quit,
	}
}

// FullHelp returns grouped keybindings for expanded help display.
func (k studioKeyMap) FullHelp() [][]key.Binding {
	return [][]key.Binding{
		{k.Down, k.Up, k.PageDown, k.PageUp, k.Top, k.Bottom},
		{k.NextScene, k.PrevScene, k.NextView, k.PrevView, k.View1},
		{k.ToggleEntity, k.ToggleFollow, k.Inspect, k.Search, k.Reload, k.Quit},
	}
}
