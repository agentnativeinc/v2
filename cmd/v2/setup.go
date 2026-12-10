package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	v2assets "github.com/agentnativeinc/v2"
	"github.com/spf13/cobra"
)

type agentTarget struct {
	name      string
	detectDir string
	skillPath string
	hasPlugin func(home string) bool
	pluginCmd string
}

func setupCmd() *cobra.Command {
	var remove bool

	cmd := &cobra.Command{
		Use:   "setup",
		Short: "Install the v2 agent skill for detected coding agents",
		Args:  cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error {
			return runSetup(remove)
		},
	}
	cmd.Flags().BoolVar(&remove, "remove", false, "Remove v2 skill files installed by setup")

	return cmd
}

func opencodeRootDir(home string) string {
	if xdg := os.Getenv("XDG_CONFIG_HOME"); xdg != "" {
		return filepath.Join(xdg, "opencode")
	}

	return filepath.Join(home, ".config", "opencode")
}

func agentTargets(home string) []agentTarget {
	opencodeRoot := opencodeRootDir(home)

	return []agentTarget{
		{
			name:      "Claude Code",
			detectDir: filepath.Join(home, ".claude"),
			skillPath: filepath.Join(home, ".claude", "skills", "v2", "SKILL.md"),
			hasPlugin: hasClaudePlugin,
			pluginCmd: "/plugin install v2 --marketplace agentnativeinc/v2",
		},
		{
			name:      "Codex",
			detectDir: filepath.Join(home, ".codex"),
			skillPath: filepath.Join(home, ".codex", "skills", "v2", "SKILL.md"),
			hasPlugin: hasCodexPlugin,
		},
		{
			name:      "Cursor",
			detectDir: filepath.Join(home, ".cursor"),
			skillPath: filepath.Join(home, ".cursor", "skills", "v2", "SKILL.md"),
		},
		{
			name:      "Antigravity",
			detectDir: filepath.Join(home, ".gemini", "antigravity"),
			skillPath: filepath.Join(home, ".gemini", "antigravity", "skills", "v2", "SKILL.md"),
		},
		{
			name:      "OpenCode",
			detectDir: opencodeRoot,
			skillPath: filepath.Join(opencodeRoot, "skills", "v2", "SKILL.md"),
		},
		{
			name:      "Agents",
			detectDir: filepath.Join(home, ".agents"),
			skillPath: filepath.Join(home, ".agents", "skills", "v2", "SKILL.md"),
		},
	}
}

func hasClaudePlugin(home string) bool {
	path := filepath.Join(home, ".claude", "plugins", "installed_plugins.json")
	data, err := os.ReadFile(path)
	if err != nil {
		return false
	}

	var installed struct {
		Plugins map[string]json.RawMessage `json:"plugins"`
	}
	if err := json.Unmarshal(data, &installed); err != nil {
		return false
	}

	for key := range installed.Plugins {
		if key == "v2" || strings.HasPrefix(key, "v2@") {
			return true
		}
	}

	return false
}

func hasCodexPlugin(home string) bool {
	matches, err := filepath.Glob(filepath.Join(home, ".codex", "plugins", "cache", "*", "v2"))

	return err == nil && len(matches) > 0
}

func dirExists(path string) bool {
	info, err := os.Stat(path)

	return err == nil && info.IsDir()
}

func installSkillFile(path, content string) (string, error) {
	got, err := os.ReadFile(path)
	if err == nil && string(got) == content {
		return "up to date", nil
	}

	verb := "installed"
	if err == nil {
		verb = "updated"
	}

	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return "", fmt.Errorf("create skill directory: %w", err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		return "", fmt.Errorf("write skill file: %w", err)
	}

	return verb, nil
}

func runSetup(remove bool) error {
	home, err := os.UserHomeDir()
	if err != nil {
		return fmt.Errorf("home directory: %w", err)
	}

	targets := agentTargets(home)
	if remove {
		return removeSetup(targets)
	}

	return installSetup(home, targets)
}

func removeSetup(targets []agentTarget) error {
	removed := 0

	for _, target := range targets {
		if _, err := os.Stat(target.skillPath); err != nil {
			continue
		}
		if err := os.Remove(target.skillPath); err != nil {
			return fmt.Errorf("remove %s: %w", target.skillPath, err)
		}
		_ = os.Remove(filepath.Dir(target.skillPath))
		fmt.Printf("%s: removed (%s)\n", target.name, target.skillPath)
		removed++
	}

	if removed == 0 {
		fmt.Println("No v2 skill files found.")
	}

	return nil
}

func installSetup(home string, targets []agentTarget) error {
	matched := 0
	pluginTip := ""

	for _, target := range targets {
		if !dirExists(target.detectDir) {
			continue
		}
		matched++
		if target.hasPlugin != nil && target.hasPlugin(home) {
			fmt.Printf("%s: v2 plugin already installed\n", target.name)
			continue
		}

		verb, err := installSkillFile(target.skillPath, v2assets.SkillMD)
		if err != nil {
			return err
		}
		fmt.Printf("%s: %s (%s)\n", target.name, verb, target.skillPath)
		if pluginTip == "" && target.pluginCmd != "" {
			pluginTip = target.pluginCmd
		}
	}

	if matched == 0 {
		fallback := targets[len(targets)-1]
		verb, err := installSkillFile(fallback.skillPath, v2assets.SkillMD)
		if err != nil {
			return err
		}
		fmt.Printf("%s: %s (%s)\n", fallback.name, verb, fallback.skillPath)
	}

	if pluginTip != "" {
		fmt.Printf("For the full Claude Code plugin (sign-in notice and /v2:login): %s\n", pluginTip)
	}
	if _, err := readLogin(); err != nil {
		fmt.Println("Next: run `v2 login` to sign in.")
	}

	return nil
}
