package commands

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"github.com/spf13/cobra"

	"github.com/darkliquid/novel-mcp/pkg/storage"
	"github.com/darkliquid/novel-mcp/pkg/studio"
)

var (
	studioScene       string
	studioNote        string
	studioPara        int
	studioLayers      string
	studioFollow      bool
	studioOnce        bool
	studioWidth       int
	studioHeight      int
	studioColWidth    string
	studioFocusView   string
	studioFocusCh     string
	studioFocusScene  string
	studioFocusPara   int
	studioFocusNote   string
	studioFocusLayers string
	studioHighlight   string
	studioSearch      string
	studioPreset      string
	studioAgent       string
	studioOutputFile  string
)

var studioCmd = &cobra.Command{
	Use:   "studio [manuscript|bible|outline|stats|search]",
	Short: "Launch a focused single-view TUI pane (or companion layout helpers)",
	Args:  cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		viewStr := ""
		if len(args) == 1 {
			viewStr = args[0]
		}
		viewMode, err := studio.ParseViewMode(viewStr)
		if err != nil {
			return err
		}
		layers, err := studio.ParseLayers(studioLayers)
		if err != nil {
			return err
		}
		colWidth, err := studio.ParseColumnWidth(studioColWidth)
		if err != nil {
			return err
		}
		proj, err := openProj()
		if err != nil {
			return err
		}
		opts := studio.Options{
			View:        viewMode,
			Scene:       studioScene,
			Note:        studioNote,
			ParaIdx:     studioPara,
			Layers:      layers,
			Follow:      studioFollow,
			ColumnWidth: colWidth,
			Width:       studioWidth,
			Height:      studioHeight,
		}
		if studioOnce {
			snap, sErr := studio.BuildDataSnapshot(proj, studio.HasLayer(layers, studio.LayerLint))
			if sErr != nil {
				return sErr
			}
			m := studio.NewModel(snap, opts)
			fmt.Println(studio.RenderFrame(snap, m.State()))
			return nil
		}
		ctx := cmd.Context()
		if ctx == nil {
			ctx = context.Background()
		}
		return studio.Run(ctx, proj, opts)
	},
}

var studioStatusCmd = &cobra.Command{
	Use:   "status",
	Short: "Show current .novel/studio-state.json focus state",
	RunE: func(_ *cobra.Command, _ []string) error {
		proj, err := openProj()
		if err != nil {
			return err
		}
		st, ok, err := studio.LoadState(proj.Root)
		if err != nil {
			return err
		}
		if flagJSON {
			return printJSON(map[string]any{"active": ok, "focus": st})
		}
		if !ok {
			fmt.Println("No studio focus state recorded yet (.novel/studio-state.json).")
			return nil
		}
		fmt.Printf("View=%s Chapter=%s Scene=%s (#%d) Para=%d Note=%s Hover=%s Layers=%v Source=%s\n",
			st.View, st.ChapterID, st.SceneID, st.SceneNum, st.ParagraphIdx,
			st.NoteID, st.HoveredEntity, st.Layers, st.Source)
		return nil
	},
}

var studioFocusCmd = &cobra.Command{
	Use:   "focus",
	Short: "Update .novel/studio-state.json to steer open studio panes",
	RunE: func(cmd *cobra.Command, _ []string) error {
		proj, err := openProj()
		if err != nil {
			return err
		}
		var viewMode studio.ViewMode
		if studioFocusView != "" {
			var vErr error
			viewMode, vErr = studio.ParseViewMode(studioFocusView)
			if vErr != nil {
				return vErr
			}
		}
		var parsedLayers []studio.DisplayLayer
		hasLayersFlag := cmd.Flags().Changed("layers")
		if hasLayersFlag {
			var lErr error
			parsedLayers, lErr = studio.ParseLayers(studioFocusLayers)
			if lErr != nil {
				return lErr
			}
		}
		st, err := updateStudioFocusFromCLI(proj, viewMode, hasLayersFlag, parsedLayers)
		if err != nil {
			return err
		}
		if flagJSON {
			return printJSON(st)
		}
		fmt.Printf("Updated studio focus (%s): scene=%s para=%d note=%s\n",
			st.Source, st.SceneID, st.ParagraphIdx, st.NoteID)
		return nil
	},
}

func resolveCLIStudioTarget(proj *storage.Project) (string, string, int, string, error) {
	var chID, scID, noteID string
	var scNum int
	if studioFocusScene != "" {
		ch, sc, err := proj.ResolveScene(studioFocusScene)
		if err != nil {
			return "", "", 0, "", err
		}
		chID, scID, scNum = ch.ID, sc.ID, sc.GlobalNum
	} else if studioFocusCh != "" {
		id, _, err := proj.ResolveChapter(studioFocusCh)
		if err != nil {
			return "", "", 0, "", err
		}
		chID = id
	}
	if studioFocusNote != "" {
		snap, err := studio.BuildDataSnapshot(proj, false)
		if err != nil {
			return "", "", 0, "", err
		}
		idx := snap.FindNoteIndex(studioFocusNote)
		if idx < 0 {
			return "", "", 0, "", fmt.Errorf("note %q not found", studioFocusNote)
		}
		noteID = snap.Notes[idx].ID
	}
	return chID, scID, scNum, noteID, nil
}

func updateStudioFocusFromCLI(
	proj *storage.Project,
	viewMode studio.ViewMode,
	setLayers bool,
	layers []studio.DisplayLayer,
) (studio.FocusState, error) {
	chID, scID, scNum, noteID, err := resolveCLIStudioTarget(proj)
	if err != nil {
		return studio.FocusState{}, err
	}
	return studio.UpdateState(proj.Root, func(f *studio.FocusState) {
		f.Source = "cli:focus"
		if viewMode != "" {
			f.View = viewMode
		}
		if chID != "" {
			f.ChapterID = chID
		}
		if scID != "" {
			f.SceneID = scID
			f.SceneNum = scNum
		}
		if studioFocusPara >= 0 {
			f.ParagraphIdx = studioFocusPara
		}
		if noteID != "" {
			f.NoteID = noteID
		}
		if setLayers {
			f.Layers = layers
		}
		if studioHighlight != "" {
			f.HighlightText = studioHighlight
		}
		if studioSearch != "" {
			f.SearchQuery = studioSearch
		}
	})
}

var studioLayoutCmd = &cobra.Command{
	Use:   "layout [tmux|zellij|herdr]",
	Short: "Generate turnkey multi-pane multiplexer layout for novel studio",
	Args:  cobra.MaximumNArgs(1),
	RunE: func(_ *cobra.Command, args []string) error {
		mux := "tmux"
		if len(args) == 1 {
			mux = args[0]
		}
		projRoot := storage.ResolveProjectRoot(flagProject)
		agent := studioAgent
		if agent == "" {
			agent = os.Getenv("NOVEL_AGENT")
		}
		out, err := studio.GenerateLayoutWithAgent(mux, studioPreset, projRoot, agent)
		if err != nil {
			return err
		}
		if studioOutputFile != "" {
			const (
				studioDirPerm  = 0o750
				studioFilePerm = 0o640
				studioExecPerm = 0o750
			)
			if err := os.MkdirAll(filepath.Dir(studioOutputFile), studioDirPerm); err != nil {
				return err
			}
			perm := os.FileMode(studioFilePerm)
			if mux == "tmux" || mux == "herdr" {
				perm = studioExecPerm
			}
			if err := storage.WriteFileAtomic(studioOutputFile, []byte(out), perm); err != nil {
				return err
			}
			fmt.Printf("Wrote %s (%s) layout to %s\n", mux, studioPreset, studioOutputFile)
			return nil
		}
		fmt.Print(out)
		return nil
	},
}

func init() {
	const (
		defaultRenderWidth  = 100
		defaultRenderHeight = 32
	)
	studioCmd.Flags().StringVarP(&studioScene, "scene", "s", "", "Initial scene number, chapter.scene, ID, or title")
	studioCmd.Flags().StringVarP(&studioNote, "note", "n", "", "Initial Story Bible note ID or title")
	studioCmd.Flags().IntVar(&studioPara, "para", 0, "Initial 0-based paragraph index")
	studioCmd.Flags().StringVarP(
		&studioLayers, "layers", "l", "entities,comments",
		"Initial display layers (entities,attribution,comments,lint|none|all)",
	)
	studioCmd.Flags().BoolVar(
		&studioFollow, "follow", true,
		"Automatically follow external MCP and sibling pane focus updates",
	)
	studioCmd.Flags().BoolVar(&studioOnce, "once", false, "Render one frame to stdout and exit (non-interactive)")
	studioCmd.Flags().IntVar(
		&studioWidth, "width", defaultRenderWidth,
		"Viewport width when rendering non-interactively",
	)
	studioCmd.Flags().IntVar(
		&studioHeight, "height", defaultRenderHeight,
		"Viewport height when rendering non-interactively",
	)
	studioCmd.Flags().StringVarP(
		&studioColWidth, "column-width", "w", "80",
		"Central reading column width: 80, 120, full, or a custom integer width",
	)

	studioFocusCmd.Flags().StringVar(
		&studioFocusView, "view", "", "Target view (manuscript|bible|outline|stats|search)",
	)
	studioFocusCmd.Flags().StringVar(&studioFocusCh, "chapter", "", "Target chapter ref")
	studioFocusCmd.Flags().StringVarP(&studioFocusScene, "scene", "s", "", "Target scene ref")
	studioFocusCmd.Flags().IntVar(&studioFocusPara, "para", -1, "Target 0-based paragraph index")
	studioFocusCmd.Flags().StringVarP(&studioFocusNote, "note", "n", "", "Target Story Bible note ID or title")
	studioFocusCmd.Flags().StringVarP(&studioFocusLayers, "layers", "l", "", "Set display layers")
	studioFocusCmd.Flags().StringVar(&studioHighlight, "highlight", "", "Passage snippet to highlight")
	studioFocusCmd.Flags().StringVar(&studioSearch, "search", "", "Search query to populate")

	studioLayoutCmd.Flags().StringVar(
		&studioPreset, "preset", studio.PresetWritersRoom,
		"Layout preset: companion | writers-room | full",
	)
	studioLayoutCmd.Flags().StringVarP(
		&studioAgent, "agent", "a", studio.DefaultAgentKind,
		"Agent command/kind to launch in the Agent pane (e.g. claude, codex, gemini, agy, or shell)",
	)
	studioLayoutCmd.Flags().StringVarP(
		&studioOutputFile, "output", "o", "", "Write generated layout to file instead of stdout",
	)

	studioCmd.AddCommand(studioStatusCmd, studioFocusCmd, studioLayoutCmd)
	rootCmd.AddCommand(studioCmd)
}
