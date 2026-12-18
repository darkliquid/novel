package commands

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"

	"github.com/darkliquid/novel/pkg/attribution"
	"github.com/darkliquid/novel/pkg/core"
	novelmcp "github.com/darkliquid/novel/pkg/mcp"
	"github.com/darkliquid/novel/pkg/storage"
)

var (
	cfgGlobal         bool
	cfgFile           string
	cfgAuthor         string
	cfgEmail          string
	cfgRole           string
	cfgPolicy         string
	cfgActor          string
	cfgFormat         string
	cfgSyncTransport  string
	cfgSyncHub        string
	cfgSyncRemote     string
	cfgSyncBranch     string
	cfgSyncAutoSync   bool
	cfgSyncNoPush     bool
	cfgBeatsModel     string
	cfgBeatsTokenizer string
	cfgBeatsORTLib    string
	cfgBeatsMax       int
)

var configCmd = &cobra.Command{
	Use:   "config",
	Short: "Inspect and update layered config (.novel.json -> ~/.config/novel/config.json -> /etc/novel/config.json)",
	RunE:  runConfigShow,
}

var configShowCmd = &cobra.Command{
	Use:   "show",
	Short: "Show effective merged configuration and active config files",
	RunE:  runConfigShow,
}

var configPathCmd = &cobra.Command{
	Use:   jsonKeyPath,
	Short: "Print candidate configuration file paths in precedence order",
	RunE: func(_ *cobra.Command, _ []string) error {
		absProj, _ := filepath.Abs(flagProject)
		seriesRoot := ""
		if proj, err := openProj(); err == nil {
			seriesRoot = proj.SeriesRoot()
		}
		paths := storage.CandidateConfigPaths(absProj, seriesRoot)
		type pathEntry struct {
			Path   string `json:"path"`
			Exists bool   `json:"exists"`
		}
		entries := make([]pathEntry, 0, len(paths))
		for _, p := range paths {
			_, sErr := os.Stat(p)
			entries = append(entries, pathEntry{Path: p, Exists: sErr == nil})
		}
		if flagJSON {
			return printJSON(entries)
		}
		for i, e := range entries {
			marker := "missing"
			if e.Exists {
				marker = "active"
			}
			fmt.Printf("%d. [%s] %s\n", i+1, marker, e.Path)
		}
		return nil
	},
}

var configSetCmd = &cobra.Command{
	Use:   "set",
	Short: "Write defaults into <project>/.novel.json (or ~/.config/novel/config.json with --global)",
	RunE: func(cmd *cobra.Command, _ []string) error {
		targetPath, err := resolveConfigWriteTarget()
		if err != nil {
			return err
		}
		updated, err := storage.UpdateConfigFile(targetPath, func(cfg *core.LocalConfig) {
			applyConfigSetFlags(cmd, cfg)
		})
		if err != nil {
			return err
		}
		if flagJSON {
			return printJSON(map[string]any{"path": targetPath, "config": updated})
		}
		fmt.Printf("Updated config %s (author=%q, policy=%q, sync=%q)\n",
			targetPath, updated.EffectiveAuthor(), updated.WritePolicy, updated.Sync.Transport)
		return nil
	},
}

func runConfigShow(_ *cobra.Command, _ []string) error {
	absProj, _ := filepath.Abs(flagProject)
	if proj, err := openProj(); err == nil {
		effAuthor := attribution.ResolveAuthor(proj, "")
		effPolicy := novelmcp.ResolveWritePolicy(proj, "")
		effSync := proj.EffectiveSyncConfig()
		if flagJSON {
			return printJSON(map[string]any{
				"projectRoot":   proj.Root,
				"author":        effAuthor,
				"authorInfo":    proj.Config.AuthorInfo,
				"writePolicy":   effPolicy,
				"proseFormat":   proj.ProseFormat(),
				"sync":          effSync,
				"embed":         proj.EffectiveEmbedConfig(),
				"beats":         proj.EffectiveBeatsConfig(),
				"reviewSync":    proj.EffectiveReviewSyncConfig(),
				"epub":          proj.EffectiveEPUBConfig(),
				"configSources": proj.ConfigSources,
			})
		}
		fmt.Printf("# Effective Configuration (%s)\n", proj.Manifest.Title)
		fmt.Printf("Author:       %s\n", effAuthor)
		fmt.Printf("WritePolicy:  %s\n", effPolicy)
		fmt.Printf("ProseFormat:  %s\n", proj.ProseFormat())
		fmt.Printf("Sync:         transport=%q hub=%q remote=%q branch=%q auto=%v noPush=%v\n",
			effSync.Transport, effSync.HubPath, effSync.Remote, effSync.Branch, effSync.AutoSync, effSync.NoPush)
		if effBeats := proj.EffectiveBeatsConfig(); effBeats != (core.BeatsConfig{}) {
			fmt.Printf("Beats:        model=%q tokenizer=%q ortLib=%q maxBeats=%d\n",
				effBeats.ModelPath, effBeats.TokenizerPath, effBeats.ORTLibraryPath, effBeats.MaxBeats)
		}
		fmt.Printf("Sources:      %v\n", proj.ConfigSources)
		return nil
	}
	cfg, sources, err := storage.LoadLayeredConfig(absProj, "")
	if err != nil {
		return err
	}
	if flagJSON {
		return printJSON(map[string]any{"config": cfg, "configSources": sources})
	}
	fmt.Printf("Author=%q WritePolicy=%q Sync=%q Sources=%v\n",
		cfg.EffectiveAuthor(), cfg.WritePolicy, cfg.Sync.Transport, sources)
	return nil
}

func resolveConfigWriteTarget() (string, error) {
	if strings.TrimSpace(cfgFile) != "" {
		return filepath.Abs(cfgFile)
	}
	if cfgGlobal {
		up := storage.UserConfigPath()
		if up == "" {
			return "", errors.New("config: unable to resolve user config directory")
		}
		return up, nil
	}
	absProj, err := filepath.Abs(flagProject)
	if err != nil {
		return "", err
	}
	return storage.ProjectConfigPath(absProj), nil
}

func applyConfigSetFlags(cmd *cobra.Command, cfg *core.LocalConfig) {
	if cmd.Flags().Changed("author") {
		cfg.Author = cfgAuthor
	}
	if cmd.Flags().Changed("email") {
		cfg.AuthorInfo.Email = cfgEmail
	}
	if cmd.Flags().Changed("role") {
		cfg.AuthorInfo.Role = cfgRole
	}
	if cmd.Flags().Changed("policy") {
		cfg.WritePolicy = core.WritePolicy(cfgPolicy)
	}
	if cmd.Flags().Changed("actor") {
		cfg.Actor = cfgActor
	}
	if cmd.Flags().Changed("format") {
		cfg.ProseFormat = core.ProseFormat(cfgFormat)
	}
	if cmd.Flags().Changed("sync-transport") {
		cfg.Sync.Transport = cfgSyncTransport
	}
	if cmd.Flags().Changed("hub") {
		cfg.Sync.HubPath = cfgSyncHub
	}
	if cmd.Flags().Changed("remote") {
		cfg.Sync.Remote = cfgSyncRemote
	}
	if cmd.Flags().Changed("branch") {
		cfg.Sync.Branch = cfgSyncBranch
	}
	if cmd.Flags().Changed("auto-sync") {
		cfg.Sync.AutoSync = cfgSyncAutoSync
	}
	if cmd.Flags().Changed("no-push") {
		cfg.Sync.NoPush = cfgSyncNoPush
	}
	if cmd.Flags().Changed("beats-model") {
		cfg.Beats.ModelPath = cfgBeatsModel
	}
	if cmd.Flags().Changed("beats-tokenizer") {
		cfg.Beats.TokenizerPath = cfgBeatsTokenizer
	}
	if cmd.Flags().Changed("beats-ort-lib") {
		cfg.Beats.ORTLibraryPath = cfgBeatsORTLib
	}
	if cmd.Flags().Changed("beats-max") {
		cfg.Beats.MaxBeats = cfgBeatsMax
	}
}

func init() {
	configSetCmd.Flags().BoolVar(&cfgGlobal, "global", false, "Write to ~/.config/novel/config.json")
	configSetCmd.Flags().StringVar(&cfgFile, "file", "", "Write to an explicit config file path")
	configSetCmd.Flags().StringVar(&cfgAuthor, "author", "", "Contributor name for human and AI attribution")
	configSetCmd.Flags().StringVar(&cfgEmail, "email", "", "Contributor email metadata")
	configSetCmd.Flags().StringVar(&cfgRole, "role", "", "Contributor role metadata (e.g. co-author)")
	configSetCmd.Flags().StringVar(&cfgPolicy, "policy", "", "Default MCP write policy: ask|comment-only|autonomous")
	configSetCmd.Flags().StringVar(&cfgActor, "actor", "", "Default MCP actor identifier")
	configSetCmd.Flags().StringVar(&cfgFormat, "format", "", "Default prose format: neo-html|markdown")
	configSetCmd.Flags().StringVar(&cfgSyncTransport, "sync-transport", "", "Default sync transport: hub|git")
	configSetCmd.Flags().StringVar(&cfgSyncHub, "hub", "", "Default shared hub directory")
	configSetCmd.Flags().StringVar(&cfgSyncRemote, "remote", "", "Default Git remote (e.g. origin)")
	configSetCmd.Flags().StringVar(&cfgSyncBranch, "branch", "", "Default Git branch (e.g. main)")
	configSetCmd.Flags().BoolVar(&cfgSyncAutoSync, "auto-sync", false, "Enable auto-sync preference flag")
	configSetCmd.Flags().BoolVar(&cfgSyncNoPush, "no-push", false, "Default to local Git merge without auto-push")
	configSetCmd.Flags().StringVar(
		&cfgBeatsModel, "beats-model", "", "Optional INT8 encoder-only ONNX model path for paragraph beat summarization",
	)
	configSetCmd.Flags().StringVar(
		&cfgBeatsTokenizer, "beats-tokenizer", "", "Optional tokenizer.json or vocab.txt path for the beats ONNX model",
	)
	configSetCmd.Flags().StringVar(
		&cfgBeatsORTLib, "beats-ort-lib", "", "Optional explicit path to libonnxruntime shared library",
	)
	configSetCmd.Flags().IntVar(
		&cfgBeatsMax, "beats-max", 0, "Optional maximum beats per paragraph (0 = adaptive default)",
	)

	configCmd.AddCommand(configShowCmd, configSetCmd, configPathCmd)
	rootCmd.AddCommand(configCmd)
}
