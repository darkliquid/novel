package commands

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"text/tabwriter"

	"github.com/spf13/cobra"

	"github.com/darkliquid/novel/pkg/core"
	"github.com/darkliquid/novel/pkg/storage"
	"github.com/darkliquid/novel/pkg/studio"
)

const (
	keysTabWidth = 4
	keysTabPad   = 2
)

var (
	studioScene             string
	studioNote              string
	studioPara              int
	studioLayers            string
	studioFollow            bool
	studioOnce              bool
	studioWidth             int
	studioHeight            int
	studioColWidth          string
	studioKeymap            string
	studioImagePreview      string
	studioCompare           string
	studioDiff              bool
	studioFilter            string
	studioBeatsModel        string
	studioFocusView         string
	studioFocusCh           string
	studioFocusScene        string
	studioFocusPara         int
	studioFocusNote         string
	studioFocusLayers       string
	studioHighlight         string
	studioSearch            string
	studioPreset            string
	studioAgent             string
	studioOutputFile        string
	studioKeysListPreset    string
	studioKeysExportPreset  string
	studioKeysMigrateLocal  bool
	studioKeysMigrateGlobal bool
	studioKeysMigrateDryRun bool
	studioKeysMigratePreset string
	studioKeysMigrateFile   string
)

func runStudioRoot(cmd *cobra.Command, args []string) error {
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
	keymapPreset := ""
	if strings.TrimSpace(studioKeymap) != "" {
		keymapPreset, err = studio.ParseKeymapPreset(studioKeymap)
		if err != nil {
			return err
		}
	}
	imagePreview := strings.TrimSpace(studioImagePreview)
	if imagePreview != "" {
		if _, err = studio.ParseImagePreviewMode(imagePreview); err != nil {
			return err
		}
	}
	var refFilter studio.RefFilter
	if strings.TrimSpace(studioFilter) != "" {
		refFilter, err = studio.ParseRefFilter(studioFilter)
		if err != nil {
			return err
		}
	}
	proj, err := openProj()
	if err != nil {
		return err
	}
	opts := studio.Options{
		View:         viewMode,
		Scene:        studioScene,
		Note:         studioNote,
		ParaIdx:      studioPara,
		Layers:       layers,
		Follow:       studioFollow,
		ColumnWidth:  colWidth,
		KeymapPreset: keymapPreset,
		ImagePreview: imagePreview,
		Compare:      studioCompare,
		Diff:         studioDiff,
		Filter:       refFilter,
		BeatsModel:   studioBeatsModel,
		Interactive:  !studioOnce,
		Width:        studioWidth,
		Height:       studioHeight,
	}
	if studioOnce {
		snap, sErr := studio.BuildDataSnapshot(proj, studio.HasLayer(layers, studio.LayerLint))
		if sErr != nil {
			return sErr
		}
		m := studio.NewModel(snap, opts)
		_, err = fmt.Fprintln(cmd.OutOrStdout(), studio.RenderFrame(snap, m.State()))
		return err
	}
	ctx := cmd.Context()
	if ctx == nil {
		ctx = context.Background()
	}
	return studio.Run(ctx, proj, opts)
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
	RunE: func(cmd *cobra.Command, args []string) error {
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
			_, err = fmt.Fprintf(cmd.OutOrStdout(), "Wrote %s (%s) layout to %s\n", mux, studioPreset, studioOutputFile)
			return err
		}
		_, err = fmt.Fprint(cmd.OutOrStdout(), out)
		return err
	},
}

type studioKeysListJSON struct {
	Preset  string                   `json:"preset"`
	Leader  string                   `json:"leader"`
	Actions []studio.KeybindingEntry `json:"actions"`
}

type studioKeysExportStudioJSON struct {
	KeymapPreset string              `json:"keymapPreset"`
	Keybindings  map[string][]string `json:"keybindings"`
}

type studioKeysExportJSON struct {
	Studio studioKeysExportStudioJSON `json:"studio"`
}

var studioKeysCmd = &cobra.Command{
	Use:   "keys",
	Short: "Inspect, export, or migrate novel studio keybindings",
}

var studioKeysListCmd = &cobra.Command{
	Use:   subcmdList,
	Short: "List resolved novel studio keybindings and their sources",
	RunE: func(cmd *cobra.Command, _ []string) error {
		return runStudioKeysList(cmd.OutOrStdout())
	},
}

var studioKeysExportCmd = &cobra.Command{
	Use:   "export",
	Short: "Export a preset's default studio keybindings as JSON",
	RunE: func(cmd *cobra.Command, _ []string) error {
		return runStudioKeysExport(cmd.OutOrStdout())
	},
}

var studioKeysMigrateCmd = &cobra.Command{
	Use:   "migrate",
	Short: "Migrate legacy studio keybindings to canonical modal IDs",
	RunE: func(cmd *cobra.Command, _ []string) error {
		return runStudioKeysMigrate(cmd.OutOrStdout())
	},
}

func runStudioKeysList(w io.Writer) error {
	cfg, err := loadEffectiveStudioConfig()
	if err != nil {
		return err
	}
	effectivePreset, err := resolveStudioKeysPreset(studioKeysListPreset, cfg.KeymapPreset)
	if err != nil {
		return err
	}
	km := studio.NewKeyMapWithPreset(effectivePreset, cfg.Keybindings)
	entries := studio.ResolveKeybindingList(effectivePreset, cfg.Keybindings)
	if flagJSON {
		return writeJSON(w, studioKeysListJSON{
			Preset:  km.Preset,
			Leader:  km.LeaderKey,
			Actions: entries,
		})
	}
	return writeStudioKeysTable(w, km.Preset, km.LeaderKey, entries, km.LegacyWarnings)
}

func writeStudioKeysTable(
	w io.Writer,
	preset, leader string,
	entries []studio.KeybindingEntry,
	legacyWarnings []string,
) error {
	leaderLabel := leader
	if leaderLabel == "" {
		leaderLabel = "none"
	}
	if _, err := fmt.Fprintf(w, "Preset: %s  |  Leader: %s\n\n", preset, leaderLabel); err != nil {
		return err
	}
	tw := tabwriter.NewWriter(w, 0, keysTabWidth, keysTabPad, ' ', 0)
	if _, err := fmt.Fprintln(tw, "ACTION\tBINDINGS\tSOURCE\tCOMMAND\tDESCRIPTION"); err != nil {
		return err
	}
	for _, entry := range entries {
		bindings, source := formatStudioKeyRow(entry)
		cmdStr := entry.Command
		if cmdStr == "" {
			cmdStr = "-"
		}
		if _, err := fmt.Fprintf(
			tw,
			"%s\t%s\t%s\t%s\t%s\n",
			entry.ID,
			bindings,
			source,
			cmdStr,
			entry.Title,
		); err != nil {
			return err
		}
	}
	if err := tw.Flush(); err != nil {
		return err
	}
	if len(legacyWarnings) > 0 {
		if _, err := fmt.Fprintln(w, "\nLegacy keybinding notices:"); err != nil {
			return err
		}
		for _, warn := range legacyWarnings {
			if _, err := fmt.Fprintf(w, "  - %s\n", warn); err != nil {
				return err
			}
		}
	}
	return nil
}

func formatStudioKeyRow(entry studio.KeybindingEntry) (string, string) {
	if len(entry.Bindings) == 0 {
		return "-", "unbound"
	}
	if entry.Overridden {
		return entry.Display, "override"
	}
	return entry.Display, "default"
}

func runStudioKeysExport(w io.Writer) error {
	preset, err := studio.ParseKeymapPreset(studioKeysExportPreset)
	if err != nil {
		return err
	}
	payload := studioKeysExportJSON{
		Studio: studioKeysExportStudioJSON{
			KeymapPreset: preset,
			Keybindings:  studio.DefaultKeybindingsForPreset(preset),
		},
	}
	return writeJSON(w, payload)
}

func runStudioKeysMigrate(w io.Writer) error {
	preset := ""
	if strings.TrimSpace(studioKeysMigratePreset) != "" {
		var err error
		preset, err = studio.ParseKeymapPreset(studioKeysMigratePreset)
		if err != nil {
			return err
		}
	}
	targetPath, err := resolveStudioMigrateTarget()
	if err != nil {
		return err
	}
	rep, err := studio.MigrateConfigFile(targetPath, preset, studioKeysMigrateDryRun)
	if err != nil {
		return err
	}
	if flagJSON {
		return writeJSON(w, rep)
	}
	return writeStudioMigrateSummary(w, rep, studioKeysMigrateDryRun)
}

func writeStudioMigrateSummary(w io.Writer, rep studio.MigrationReport, dryRun bool) error {
	if err := writeStudioMigrateHeader(w, rep, dryRun); err != nil {
		return err
	}
	if len(rep.Renamed) > 0 {
		if _, err := fmt.Fprintln(w, "Renamed legacy action IDs:"); err != nil {
			return err
		}
		for _, r := range rep.Renamed {
			if _, err := fmt.Fprintf(w, "  - %s -> %s\n", r.From, r.To); err != nil {
				return err
			}
		}
	}
	if len(rep.Collisions) > 0 {
		if _, err := fmt.Fprintln(w, "Modal key collision warnings:"); err != nil {
			return err
		}
		for _, c := range rep.Collisions {
			if _, err := fmt.Fprintf(
				w,
				"  - %s (%s) conflicts with %s\n",
				c.ActionID,
				c.Key,
				c.ConflictsWith,
			); err != nil {
				return err
			}
		}
	}
	return nil
}

func writeStudioMigrateHeader(w io.Writer, rep studio.MigrationReport, dryRun bool) error {
	switch {
	case dryRun && rep.Changed:
		_, err := fmt.Fprintf(
			w,
			"Dry-run migration for %s (preset=%s, would update config)\n",
			rep.ConfigPath,
			rep.Preset,
		)
		return err
	case dryRun:
		_, err := fmt.Fprintf(
			w,
			"Dry-run migration for %s (preset=%s, already up to date)\n",
			rep.ConfigPath,
			rep.Preset,
		)
		return err
	case rep.Changed:
		if _, err := fmt.Fprintf(w, "Migrated %s (preset=%s)\n", rep.ConfigPath, rep.Preset); err != nil {
			return err
		}
		if rep.BackupPath != "" {
			if _, err := fmt.Fprintf(w, "Backup: %s\n", rep.BackupPath); err != nil {
				return err
			}
		}
		return nil
	default:
		_, err := fmt.Fprintf(w, "No changes needed for %s (preset=%s)\n", rep.ConfigPath, rep.Preset)
		return err
	}
}

func loadEffectiveStudioConfig() (core.StudioConfig, error) {
	if proj, err := openProj(); err == nil {
		return proj.Config.Studio, nil
	}
	cfg, _, err := storage.LoadLayeredConfig("", "")
	if err != nil {
		return core.StudioConfig{}, err
	}
	return cfg.Studio, nil
}

func resolveStudioKeysPreset(override, configured string) (string, error) {
	if strings.TrimSpace(override) != "" {
		return studio.ParseKeymapPreset(override)
	}
	if strings.TrimSpace(configured) != "" {
		return studio.ParseKeymapPreset(configured)
	}
	return studio.KeymapPresetModal, nil
}

func resolveStudioMigrateTarget() (string, error) {
	hasFile := strings.TrimSpace(studioKeysMigrateFile) != ""
	if studioKeysMigrateLocal && studioKeysMigrateGlobal {
		return "", errors.New("cannot combine --local and --global")
	}
	if hasFile && (studioKeysMigrateLocal || studioKeysMigrateGlobal) {
		return "", errors.New("cannot combine --file with --local or --global")
	}
	if hasFile {
		return filepath.Abs(studioKeysMigrateFile)
	}
	if studioKeysMigrateGlobal {
		up := storage.UserConfigPath()
		if up == "" {
			return "", errors.New("studio keys migrate: unable to resolve user config directory")
		}
		return up, nil
	}
	if proj, err := openProj(); err == nil {
		return storage.ProjectConfigPath(proj.Root), nil
	} else if studioKeysMigrateLocal {
		return "", err
	}
	up := storage.UserConfigPath()
	if up == "" {
		return "", errors.New("studio keys migrate: unable to resolve user config directory")
	}
	return up, nil
}

func writeJSON(w io.Writer, v any) error {
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}

func init() {
	const (
		defaultRenderWidth  = 100
		defaultRenderHeight = 32
	)
	rootCmd.RunE = runStudioRoot
	rootCmd.Flags().StringVarP(&studioScene, "scene", "s", "", "Initial scene number, chapter.scene, ID, or title")
	rootCmd.Flags().StringVarP(&studioNote, "note", "n", "", "Initial Story Bible note ID or title")
	rootCmd.Flags().IntVar(&studioPara, "para", 0, "Initial 0-based paragraph index")
	rootCmd.Flags().StringVarP(
		&studioLayers, "layers", "l", "entities,comments",
		"Initial display layers (entities,attribution,comments,lint|none|all)",
	)
	rootCmd.Flags().BoolVar(
		&studioFollow, "follow", true,
		"Automatically follow external MCP and sibling pane focus updates",
	)
	rootCmd.Flags().BoolVar(&studioOnce, "once", false, "Render one frame to stdout and exit (non-interactive)")
	rootCmd.Flags().IntVar(
		&studioWidth, "width", defaultRenderWidth,
		"Viewport width when rendering non-interactively",
	)
	rootCmd.Flags().IntVar(
		&studioHeight, "height", defaultRenderHeight,
		"Viewport height when rendering non-interactively",
	)
	rootCmd.Flags().StringVarP(
		&studioColWidth, "column-width", "w", "80",
		"Central reading column width: 80, 120, full, or a custom integer width",
	)
	rootCmd.Flags().StringVar(
		&studioKeymap, "keymap", "",
		"Keymap preset: modal (default) or classic",
	)
	rootCmd.Flags().StringVar(
		&studioImagePreview, "image-preview", "",
		"Image preview mode: auto, kitty, halfblock, or off",
	)
	rootCmd.Flags().StringVar(
		&studioCompare, "compare", "",
		"Baseline reference for Dual-Pane Rewrite or Reference view: auto|pre-edit|latest|<snapshot>",
	)
	rootCmd.Flags().BoolVar(
		&studioDiff, "diff", false,
		"Enable inline word-level diff on the Reference pane",
	)
	rootCmd.Flags().StringVar(
		&studioFilter, "filter", "",
		"Reference prose filter: full|blur|masked|beats",
	)
	rootCmd.Flags().StringVar(
		&studioBeatsModel, "beats-model", "",
		"Optional INT8 encoder-only ONNX model path for --filter beats",
	)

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

	studioLayoutCmd.Flags().StringVar(
		&studioPreset, "preset", studio.PresetWritersRoom,
		"Layout preset: companion | writers-room | rewrite | full",
	)
	studioLayoutCmd.Flags().StringVarP(
		&studioAgent, "agent", "a", studio.DefaultAgentKind,
		"Agent command/kind to launch in the Agent pane (e.g. claude, codex, gemini, agy, or shell)",
	)
	studioLayoutCmd.Flags().StringVarP(
		&studioOutputFile, "output", "o", "", "Write generated layout to file instead of stdout",
	)

	studioKeysListCmd.Flags().StringVar(
		&studioKeysListPreset, "preset", "",
		"Override keymap preset: modal or classic",
	)
	studioKeysExportCmd.Flags().StringVar(
		&studioKeysExportPreset, "preset", studio.KeymapPresetModal,
		"Keymap preset to export: modal or classic",
	)
	studioKeysMigrateCmd.Flags().BoolVar(
		&studioKeysMigrateLocal, "local", false,
		"Migrate local project config (<project>/.novel.json)",
	)
	studioKeysMigrateCmd.Flags().BoolVar(
		&studioKeysMigrateGlobal, "global", false,
		"Migrate user global config (~/.config/novel/config.json)",
	)
	studioKeysMigrateCmd.Flags().BoolVar(
		&studioKeysMigrateDryRun, "dry-run", false,
		"Preview migration changes without writing files",
	)
	studioKeysMigrateCmd.Flags().StringVar(
		&studioKeysMigratePreset, "preset", "",
		"Target keymap preset: modal or classic (default: preserve existing preset, or modal if unset)",
	)
	studioKeysMigrateCmd.Flags().StringVar(
		&studioKeysMigrateFile, "file", "",
		"Explicit config file path to migrate",
	)

	studioKeysCmd.AddCommand(studioKeysListCmd, studioKeysExportCmd, studioKeysMigrateCmd)
	rootCmd.AddCommand(studioStatusCmd, studioFocusCmd, studioLayoutCmd, studioKeysCmd)
}
