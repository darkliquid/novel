package commands

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"

	"github.com/spf13/cobra"

	"github.com/darkliquid/novel/pkg/storage"
	"github.com/darkliquid/novel/pkg/studiocore"
)

var (
	studioFocusView   string
	studioFocusCh     string
	studioFocusScene  string
	studioFocusPara   int
	studioFocusNote   string
	studioFocusLayers string
	studioHighlight   string
	studioSearch      string
)

var studioCmd = &cobra.Command{
	Use:   "studio [manuscript|bible|outline|stats|search|reference|status|focus|layout|keys]",
	Short: "Launch the configured studio frontend (novel-tui by default, or novel-gui)",
	Long: "Launch the configured novel studio frontend (default: novel-tui; set studio.frontend to \"gui\" " +
		"in config or pass --gui / --tui / --frontend to override).\n\n" +
		"Subcommands `status` and `focus` run directly in novel; all other views and flags are forwarded " +
		"to novel-tui or novel-gui.",
	DisableFlagParsing: true,
	RunE:               runStudioLauncher,
}

var studioStatusCmd = &cobra.Command{
	Use:   "status",
	Short: "Show current .novel/studio-state.json focus state",
	RunE: func(_ *cobra.Command, _ []string) error {
		proj, err := openProj()
		if err != nil {
			return err
		}
		st, ok, err := studiocore.LoadState(proj.Root)
		if err != nil {
			return err
		}
		if flagJSON {
			return printJSON(map[string]any{"active": ok, "state": st})
		}
		if !ok {
			fmt.Println("No studio focus state recorded yet (.novel/studio-state.json).")
			return nil
		}
		fmt.Printf("View:      %s\n", st.View)
		fmt.Printf(
			"Scene:     %s (#%d)  Chapter: %s  Para: %d\n",
			st.SceneID, st.SceneNum, st.ChapterID, st.ParagraphIdx,
		)
		if st.NoteID != "" {
			fmt.Printf("Note:      %s\n", st.NoteID)
		}
		fmt.Printf("Layers:    %v\n", st.Layers)
		fmt.Printf("Source:    %s  UpdatedAt: %s\n", st.Source, st.UpdatedAt)
		return nil
	},
}

var studioFocusCmd = &cobra.Command{
	Use:   "focus",
	Short: "Update .novel/studio-state.json to steer open studio panes",
	RunE: func(_ *cobra.Command, _ []string) error {
		proj, err := openProj()
		if err != nil {
			return err
		}
		st, err := applyStudioFocusUpdate(proj)
		if err != nil {
			return err
		}
		if flagJSON {
			return printJSON(st)
		}
		fmt.Printf("Updated studio focus -> view=%s scene=%s note=%s layers=%v\n",
			st.View, st.SceneID, st.NoteID, st.Layers)
		return nil
	},
}

type studioFocusTargets struct {
	sceneID   string
	chapterID string
	sceneNum  int
	noteID    string
}

func resolveStudioFocusTargets(proj *storage.Project) (studioFocusTargets, error) {
	if studioFocusScene == "" && studioFocusCh == "" && studioFocusNote == "" {
		return studioFocusTargets{}, nil
	}
	snap, err := studiocore.BuildDataSnapshot(proj, false)
	if err != nil {
		return studioFocusTargets{}, err
	}
	var out studioFocusTargets
	switch {
	case studioFocusScene != "":
		idx := snap.FindSceneIndex(studioFocusScene)
		if idx < 0 {
			return studioFocusTargets{}, fmt.Errorf("studio focus: scene %q not found", studioFocusScene)
		}
		sc := snap.Scenes[idx].Scene
		out.sceneID, out.chapterID, out.sceneNum = sc.ID, sc.ChapterID, sc.GlobalNum
	case studioFocusCh != "":
		idx := snap.FindChapterFirstScene(studioFocusCh)
		if idx < 0 {
			return studioFocusTargets{}, fmt.Errorf("studio focus: chapter %q not found", studioFocusCh)
		}
		sc := snap.Scenes[idx].Scene
		out.sceneID, out.chapterID, out.sceneNum = sc.ID, sc.ChapterID, sc.GlobalNum
	}
	if studioFocusNote != "" {
		idx := snap.FindNoteIndex(studioFocusNote)
		if idx < 0 {
			return studioFocusTargets{}, fmt.Errorf("studio focus: note %q not found", studioFocusNote)
		}
		out.noteID = snap.Notes[idx].ID
	}
	return out, nil
}

func applyStudioFocusUpdate(proj *storage.Project) (studiocore.FocusState, error) {
	var viewMode studiocore.ViewMode
	if studioFocusView != "" {
		vm, err := studiocore.ParseViewMode(studioFocusView)
		if err != nil {
			return studiocore.FocusState{}, err
		}
		viewMode = vm
	}
	var parsedLayers []studiocore.DisplayLayer
	if studioFocusLayers != "" {
		pl, err := studiocore.ParseLayers(studioFocusLayers)
		if err != nil {
			return studiocore.FocusState{}, err
		}
		parsedLayers = pl
	}
	targets, err := resolveStudioFocusTargets(proj)
	if err != nil {
		return studiocore.FocusState{}, err
	}
	return studiocore.UpdateState(proj.Root, func(f *studiocore.FocusState) {
		f.Source = "cli"
		if viewMode != "" {
			f.View = viewMode
		}
		if targets.sceneID != "" {
			f.SceneID, f.ChapterID, f.SceneNum = targets.sceneID, targets.chapterID, targets.sceneNum
		}
		if studioFocusPara >= 0 {
			f.ParagraphIdx = studioFocusPara
		}
		if targets.noteID != "" {
			f.NoteID = targets.noteID
		}
		if studioFocusLayers != "" {
			f.Layers = parsedLayers
		}
		if studioHighlight != "" {
			f.HighlightText = studioHighlight
		}
		if studioSearch != "" {
			f.SearchQuery = studioSearch
		}
	})
}

type studioLaunchSpec struct {
	frontendOverride string
	projectDir       string
	firstPositional  string
	forceTUI         bool
	showHelp         bool
	forwardArgs      []string
}

func parseStudioLauncherArgs(args []string) (studioLaunchSpec, error) {
	var spec studioLaunchSpec
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--tui":
			spec.frontendOverride = string(studiocore.FrontendTUI)
		case arg == "--gui":
			spec.frontendOverride = string(studiocore.FrontendGUI)
		case arg == "--frontend":
			if i+1 >= len(args) {
				return spec, errors.New("studio: --frontend requires a value (tui|gui)")
			}
			i++
			spec.frontendOverride = args[i]
		case strings.HasPrefix(arg, "--frontend="):
			spec.frontendOverride = strings.TrimPrefix(arg, "--frontend=")
		case arg == "-p" || arg == "--project":
			if i+1 < len(args) {
				spec.projectDir = args[i+1]
				spec.forwardArgs = append(spec.forwardArgs, arg, args[i+1])
				i++
			} else {
				spec.forwardArgs = append(spec.forwardArgs, arg)
			}
		case strings.HasPrefix(arg, "--project="):
			spec.projectDir = strings.TrimPrefix(arg, "--project=")
			spec.forwardArgs = append(spec.forwardArgs, arg)
		case strings.HasPrefix(arg, "-p="):
			spec.projectDir = strings.TrimPrefix(arg, "-p=")
			spec.forwardArgs = append(spec.forwardArgs, arg)
		case arg == "--once":
			spec.forceTUI = true
			spec.forwardArgs = append(spec.forwardArgs, arg)
		case (arg == "-h" || arg == "--help") && spec.firstPositional == "":
			spec.showHelp = true
		default:
			if spec.firstPositional == "" && !strings.HasPrefix(arg, "-") {
				spec.firstPositional = arg
				if arg == "keys" || arg == "layout" {
					spec.forceTUI = true
				}
			}
			spec.forwardArgs = append(spec.forwardArgs, arg)
		}
	}
	return spec, nil
}

func resolveStudioFrontend(spec studioLaunchSpec, configured string) (studiocore.Frontend, error) {
	if spec.frontendOverride != "" {
		return studiocore.ParseFrontend(spec.frontendOverride)
	}
	if spec.forceTUI {
		return studiocore.FrontendTUI, nil
	}
	return studiocore.ParseFrontend(configured)
}

func runStudioLauncher(cmd *cobra.Command, args []string) error {
	spec, err := parseStudioLauncherArgs(args)
	if err != nil {
		return err
	}
	if spec.showHelp {
		return cmd.Help()
	}
	if spec.firstPositional == "status" || spec.firstPositional == "focus" {
		return runInlineStudioSubcommand(cmd, spec.firstPositional, spec.forwardArgs[1:])
	}

	projFlag := spec.projectDir
	if projFlag == "" {
		projFlag = flagProject
	}
	configured := ""
	if cfg, _, cfgErr := storage.LoadLayeredConfig(storage.ResolveProjectRoot(projFlag), ""); cfgErr == nil {
		configured = cfg.Studio.Frontend
	}

	frontend, err := resolveStudioFrontend(spec, configured)
	if err != nil {
		return err
	}
	binPath, err := studiocore.ResolveStudioBinary(frontend)
	if err != nil {
		return err
	}

	forward := spec.forwardArgs
	if spec.projectDir == "" && flagProject != "" {
		forward = append([]string{"-p", flagProject}, forward...)
	}
	if flagJSON {
		forward = append([]string{"--json"}, forward...)
	}
	return execFrontendBinary(cmd.Context(), binPath, forward)
}

func runInlineStudioSubcommand(parent *cobra.Command, name string, subArgs []string) error {
	target := studioStatusCmd
	if name == "focus" {
		target = studioFocusCmd
	}
	if err := target.ParseFlags(subArgs); err != nil {
		return err
	}
	if helpVal, err := target.Flags().GetBool("help"); err == nil && helpVal {
		return target.Help()
	}
	return target.RunE(parent, target.Flags().Args())
}

func execFrontendBinary(ctx context.Context, binPath string, args []string) error {
	if ctx == nil {
		ctx = context.Background()
	}
	c := exec.CommandContext(ctx, binPath, args...)
	c.Stdin = os.Stdin
	c.Stdout = os.Stdout
	c.Stderr = os.Stderr
	return c.Run()
}

func init() {
	studioFocusCmd.Flags().StringVar(
		&studioFocusView, "view", "", "Target view (manuscript|bible|outline|stats|search|reference)",
	)
	studioFocusCmd.Flags().StringVar(&studioFocusCh, "chapter", "", "Target chapter ref")
	studioFocusCmd.Flags().StringVarP(&studioFocusScene, "scene", "s", "", "Target scene ref")
	studioFocusCmd.Flags().IntVar(&studioFocusPara, "para", -1, "Target 0-based paragraph index")
	studioFocusCmd.Flags().StringVarP(&studioFocusNote, "note", "n", "", "Target Story Bible note ID or title")
	studioFocusCmd.Flags().StringVarP(&studioFocusLayers, "layers", "l", "", "Set display layers")
	studioFocusCmd.Flags().StringVar(&studioHighlight, "highlight", "", "Passage snippet to highlight")
	studioFocusCmd.Flags().StringVar(&studioSearch, "search", "", "Search query to populate")

	studioCmd.AddCommand(studioStatusCmd, studioFocusCmd)
	rootCmd.AddCommand(studioCmd)
}
