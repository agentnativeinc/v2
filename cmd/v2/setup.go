package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	v2assets "github.com/agentnativeinc/v2"
	"github.com/spf13/cobra"
)

const (
	setupMarker           = "<!-- installed by v2 setup -->"
	claudeMarketplaceRepo = "agentnativeinc/v2"
	claudePluginCmd       = "/plugin install v2 --marketplace " + claudeMarketplaceRepo
	claudeCLITimeout      = 45 * time.Second
)

type pluginState int

const (
	pluginNone pluginState = iota
	pluginActive
	pluginDisabled
)

type claudePluginInfo struct {
	state       pluginState
	key         string
	marketplace string
	version     string
}

type agentTarget struct {
	name       string
	detectDirs []string
	skillPath  string
	hasPlugin  func() bool
	pluginCmd  string
	syncTarget func(content string, refresh bool) (string, error)
}

func setupCmd() *cobra.Command {
	var refresh bool

	cmd := &cobra.Command{
		Use:   "setup",
		Short: "Install the v2 skill for your coding agents",
		Args:  cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error {
			return runSetup(refresh)
		},
	}
	cmd.Flags().BoolVar(&refresh, "refresh", false, "")
	_ = cmd.Flags().MarkHidden("refresh")

	return cmd
}

func setupSkillContent() string {
	return strings.TrimRight(v2assets.SkillMD, "\n") + "\n\n" + setupMarker + "\n"
}

func claudeRootDir(home string) string {
	if dir := os.Getenv("CLAUDE_CONFIG_DIR"); dir != "" {
		return dir
	}

	return filepath.Join(home, ".claude")
}

func codexRootDir(home string) string {
	if dir := os.Getenv("CODEX_HOME"); dir != "" {
		return dir
	}

	return filepath.Join(home, ".codex")
}

func opencodeRootDir(home string) string {
	if xdg := os.Getenv("XDG_CONFIG_HOME"); xdg != "" {
		return filepath.Join(xdg, "opencode")
	}

	return filepath.Join(home, ".config", "opencode")
}

func agentTargets(home string) []agentTarget {
	claudeRoot := claudeRootDir(home)
	codexRoot := codexRootDir(home)
	opencodeRoot := opencodeRootDir(home)

	return []agentTarget{
		{
			name:       "Claude Code",
			detectDirs: []string{claudeRoot},
			skillPath:  filepath.Join(claudeRoot, "skills", "v2", "SKILL.md"),
			syncTarget: func(content string, refresh bool) (string, error) {
				return syncClaudeTarget(claudeRoot, home, filepath.Join(claudeRoot, "skills", "v2", "SKILL.md"), content, refresh)
			},
		},
		{
			name:       "Codex",
			detectDirs: []string{codexRoot},
			skillPath:  filepath.Join(codexRoot, "skills", "v2", "SKILL.md"),
			hasPlugin:  func() bool { return hasCodexPlugin(codexRoot) },
		},
		{
			name:       "Cursor",
			detectDirs: []string{filepath.Join(home, ".cursor")},
			skillPath:  filepath.Join(home, ".cursor", "skills", "v2", "SKILL.md"),
		},
		{
			name: "Antigravity",
			detectDirs: []string{
				filepath.Join(home, ".gemini", "config"),
				filepath.Join(home, ".gemini", "antigravity-cli"),
				filepath.Join(home, ".gemini", "antigravity"),
			},
			skillPath: filepath.Join(home, ".gemini", "config", "skills", "v2", "SKILL.md"),
		},
		{
			name:       "OpenCode",
			detectDirs: []string{opencodeRoot},
			skillPath:  filepath.Join(opencodeRoot, "skills", "v2", "SKILL.md"),
		},
	}
}

func fallbackTarget(home string) agentTarget {
	return agentTarget{
		name:       "Agents",
		detectDirs: []string{filepath.Join(home, ".agents")},
		skillPath:  filepath.Join(home, ".agents", "skills", "v2", "SKILL.md"),
	}
}

func isV2PluginKey(key string) bool {
	return key == "v2" || strings.HasPrefix(key, "v2@")
}

func readClaudeEnabledPlugins(claudeRoot string) map[string]bool {
	data, err := os.ReadFile(filepath.Join(claudeRoot, "settings.json"))
	if err != nil {
		return nil
	}

	var settings struct {
		EnabledPlugins map[string]bool `json:"enabledPlugins"`
	}
	if err := json.Unmarshal(data, &settings); err != nil {
		return nil
	}

	return settings.EnabledPlugins
}

func inspectClaudePlugin(claudeRoot string) claudePluginInfo {
	data, err := os.ReadFile(filepath.Join(claudeRoot, "plugins", "installed_plugins.json"))
	if err != nil {
		return claudePluginInfo{state: pluginNone}
	}

	var installed struct {
		Plugins map[string][]struct {
			Scope   string `json:"scope"`
			Version string `json:"version"`
		} `json:"plugins"`
	}
	if err := json.Unmarshal(data, &installed); err != nil {
		return claudePluginInfo{state: pluginNone}
	}

	enabledPlugins := readClaudeEnabledPlugins(claudeRoot)
	keys := make([]string, 0, len(installed.Plugins))
	for key := range installed.Plugins {
		if isV2PluginKey(key) {
			keys = append(keys, key)
		}
	}
	slices.Sort(keys)

	var disabled claudePluginInfo
	for _, key := range keys {
		for _, entry := range installed.Plugins[key] {
			if entry.Scope != "user" {
				continue
			}
			_, marketplace, _ := strings.Cut(key, "@")
			info := claudePluginInfo{
				key:         key,
				marketplace: marketplace,
				version:     entry.Version,
			}
			if enabled, ok := enabledPlugins[key]; ok && !enabled {
				if disabled.state == pluginNone {
					info.state = pluginDisabled
					disabled = info
				}
				continue
			}
			info.state = pluginActive
			return info
		}
	}

	return disabled
}

func findClaudeCLI(home string) string {
	if path, err := exec.LookPath("claude"); err == nil {
		return path
	}

	candidate := filepath.Join(home, ".local", "bin", "claude")
	info, err := os.Stat(candidate)
	if err == nil && !info.IsDir() && info.Mode()&0o111 != 0 {
		return candidate
	}

	return ""
}

func runClaudeCLI(claudeBin, claudeRoot string, args ...string) error {
	ctx, cancel := context.WithTimeout(context.Background(), claudeCLITimeout)
	defer cancel()

	cmd := exec.CommandContext(ctx, claudeBin, args...)
	env := make([]string, 0, len(os.Environ())+2)
	for _, entry := range os.Environ() {
		if strings.HasPrefix(entry, "CLAUDE_CONFIG_DIR=") || strings.HasPrefix(entry, "GIT_TERMINAL_PROMPT=") {
			continue
		}
		env = append(env, entry)
	}
	env = append(env, "GIT_TERMINAL_PROMPT=0", "CLAUDE_CONFIG_DIR="+claudeRoot)
	cmd.Env = env
	_, err := cmd.CombinedOutput()
	return err
}

func claudeSkillSkipReason(skillPath string) (string, error) {
	symPath, exists, err := inspectSkillPath(skillPath)
	if err != nil {
		return "", err
	}
	if symPath != "" {
		return fmt.Sprintf("skipped (%s is a symlink)", symPath), nil
	}
	if !exists {
		return "", nil
	}

	got, err := os.ReadFile(skillPath)
	if err != nil {
		return "", fmt.Errorf("read skill file: %w", err)
	}
	if !strings.Contains(string(got), setupMarker) {
		return fmt.Sprintf("skipped (%s was not installed by v2 setup)", skillPath), nil
	}

	return "", nil
}

func syncActiveClaudePlugin(claudeRoot, home, skillPath string, info claudePluginInfo, refresh bool) error {
	removed, removeErr := removeManagedSkillFile(skillPath)

	updated := false
	if claudeBin := findClaudeCLI(home); claudeBin != "" && info.marketplace != "" {
		if runClaudeCLI(claudeBin, claudeRoot, "plugin", "marketplace", "update", info.marketplace) == nil {
			if runClaudeCLI(claudeBin, claudeRoot, "plugin", "update", info.key, "--scope", "user") == nil {
				after := inspectClaudePlugin(claudeRoot)
				updated = after.state == pluginActive && after.version != "" && after.version != info.version
			}
		}
	}

	switch {
	case updated && removed:
		fmt.Printf("Claude Code: updated plugin (%s), removed old skill (%s)\n", info.key, skillPath)
	case updated:
		fmt.Printf("Claude Code: updated plugin (%s)\n", info.key)
	case removed:
		fmt.Printf("Claude Code: v2 plugin already installed, removed old skill (%s)\n", skillPath)
	case !refresh:
		fmt.Println("Claude Code: v2 plugin already installed")
	}

	return removeErr
}

func syncClaudeTarget(claudeRoot, home, skillPath, content string, refresh bool) (string, error) {
	info := inspectClaudePlugin(claudeRoot)
	switch info.state {
	case pluginActive:
		return "", syncActiveClaudePlugin(claudeRoot, home, skillPath, info, refresh)
	case pluginDisabled:
		if !refresh {
			fmt.Printf("Claude Code: v2 plugin is disabled (run /plugin enable %s in Claude Code)\n", info.key)
		}
		return "", nil
	case pluginNone:
	}

	skipReason, err := claudeSkillSkipReason(skillPath)
	if err != nil {
		return "", err
	}
	if skipReason != "" {
		if !refresh {
			fmt.Printf("Claude Code: %s\n", skipReason)
		}
		return "", nil
	}

	if claudeBin := findClaudeCLI(home); claudeBin != "" {
		if runClaudeCLI(claudeBin, claudeRoot, "plugin", "install", "v2", "--marketplace", claudeMarketplaceRepo, "--scope", "user") == nil {
			if after := inspectClaudePlugin(claudeRoot); after.state == pluginActive {
				removed, removeErr := removeManagedSkillFile(skillPath)
				if removed {
					fmt.Printf("Claude Code: installed plugin (%s), removed old skill (%s)\n", after.key, skillPath)
				} else {
					fmt.Printf("Claude Code: installed plugin (%s)\n", after.key)
				}
				return "", removeErr
			}
		}
	}

	status, err := installSkillFile(skillPath, content)
	if err != nil {
		return "", err
	}
	if refresh {
		if status == "installed" || status == "updated" {
			fmt.Printf("Claude Code: %s (%s)\n", status, skillPath)
		}
		if status == "installed" {
			return claudePluginCmd, nil
		}
		return "", nil
	}

	if strings.HasPrefix(status, "skipped") {
		fmt.Printf("Claude Code: %s\n", status)
		return "", nil
	}
	fmt.Printf("Claude Code: %s (%s)\n", status, skillPath)
	return claudePluginCmd, nil
}

func hasCodexPlugin(codexRoot string) bool {
	matches, err := filepath.Glob(filepath.Join(codexRoot, "plugins", "cache", "*", "v2"))
	if err != nil || len(matches) == 0 {
		return false
	}

	return codexPluginEnabled(filepath.Join(codexRoot, "config.toml"))
}

func codexPluginEnabled(configPath string) bool {
	data, err := os.ReadFile(configPath)
	if err != nil {
		return false
	}

	inV2Plugin := false
	for rawLine := range strings.SplitSeq(string(data), "\n") {
		line := strings.TrimSpace(stripTOMLComment(rawLine))
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			inV2Plugin = isCodexV2PluginHeader(line[1 : len(line)-1])
			continue
		}
		if !inV2Plugin {
			continue
		}
		key, val, ok := strings.Cut(line, "=")
		if ok && strings.TrimSpace(key) == "enabled" && strings.TrimSpace(val) == "true" {
			return true
		}
	}

	return false
}

func stripTOMLComment(line string) string {
	var quote byte
	escaped := false

	for i := range len(line) {
		ch := line[i]
		if escaped {
			escaped = false
			continue
		}
		if quote == '"' && ch == '\\' {
			escaped = true
			continue
		}
		if quote != 0 {
			if ch == quote {
				quote = 0
			}
			continue
		}
		if ch == '"' || ch == '\'' {
			quote = ch
			continue
		}
		if ch == '#' {
			return line[:i]
		}
	}

	return line
}

func isCodexV2PluginHeader(header string) bool {
	rest, ok := strings.CutPrefix(strings.TrimSpace(header), "plugins.")
	if !ok {
		return false
	}

	rest = strings.TrimSpace(rest)
	if len(rest) >= 2 && (rest[0] == '"' || rest[0] == '\'') {
		quote := rest[0]
		if rest[len(rest)-1] != quote {
			return false
		}
		name := rest[1 : len(rest)-1]
		return !strings.ContainsRune(name, rune(quote)) && isV2PluginKey(name)
	}

	return !strings.Contains(rest, ".") && isV2PluginKey(rest)
}

func dirExists(path string) bool {
	info, err := os.Stat(path)

	return err == nil && info.IsDir()
}

func anyDirExists(dirs []string) bool {
	return slices.ContainsFunc(dirs, dirExists)
}

func inspectSkillPath(skillPath string) (string, bool, error) {
	skillDir := filepath.Dir(skillPath)
	dirInfo, err := os.Lstat(skillDir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", false, nil
		}
		return "", false, fmt.Errorf("stat %s: %w", skillDir, err)
	}
	if dirInfo.Mode()&os.ModeSymlink != 0 {
		return skillDir, false, nil
	}
	if !dirInfo.IsDir() {
		return "", false, fmt.Errorf("%s exists and is not a directory", skillDir)
	}

	fileInfo, err := os.Lstat(skillPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", false, nil
		}
		return "", false, fmt.Errorf("stat %s: %w", skillPath, err)
	}
	if fileInfo.Mode()&os.ModeSymlink != 0 {
		return skillPath, false, nil
	}
	if !fileInfo.Mode().IsRegular() {
		return "", false, fmt.Errorf("%s exists and is not a regular file", skillPath)
	}

	return "", true, nil
}

func installSkillFile(path, content string) (string, error) {
	symPath, exists, err := inspectSkillPath(path)
	if err != nil {
		return "", err
	}
	if symPath != "" {
		return fmt.Sprintf("skipped (%s is a symlink)", symPath), nil
	}

	verb := "installed"
	if exists {
		got, err := os.ReadFile(path)
		if err != nil {
			return "", fmt.Errorf("read skill file: %w", err)
		}
		if string(got) == content {
			return "up to date", nil
		}
		if !strings.Contains(string(got), setupMarker) {
			return fmt.Sprintf("skipped (%s was not installed by v2 setup)", path), nil
		}
		verb = "updated"
	} else if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return "", fmt.Errorf("create skill directory: %w", err)
	}

	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		return "", fmt.Errorf("write skill file: %w", err)
	}

	return verb, nil
}

func removeManagedSkillFile(path string) (bool, error) {
	symPath, exists, err := inspectSkillPath(path)
	if err != nil {
		return false, err
	}
	if symPath != "" || !exists {
		return false, nil
	}

	got, err := os.ReadFile(path)
	if err != nil {
		return false, fmt.Errorf("read skill file: %w", err)
	}
	if !strings.Contains(string(got), setupMarker) {
		return false, nil
	}

	if err := os.Remove(path); err != nil {
		return false, fmt.Errorf("remove %s: %w", path, err)
	}
	_ = os.Remove(filepath.Dir(path))

	return true, nil
}

func runSetup(refresh bool) error {
	home, err := os.UserHomeDir()
	if err != nil {
		return fmt.Errorf("home directory: %w", err)
	}

	targets := agentTargets(home)
	fallback := fallbackTarget(home)
	if refresh {
		return refreshSetup(targets, fallback)
	}

	return installSetup(targets, fallback)
}

func refreshManagedSkillFile(path, content string) (bool, error) {
	symPath, exists, err := inspectSkillPath(path)
	if err != nil {
		return false, err
	}
	if symPath != "" || !exists {
		return false, nil
	}

	got, err := os.ReadFile(path)
	if err != nil {
		return false, fmt.Errorf("read skill file: %w", err)
	}
	if !strings.Contains(string(got), setupMarker) {
		return false, nil
	}
	if string(got) == content {
		return false, nil
	}

	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		return false, fmt.Errorf("write skill file: %w", err)
	}

	return true, nil
}

func refreshTarget(target agentTarget, content string) (string, error) {
	if target.syncTarget != nil {
		return target.syncTarget(content, true)
	}
	if target.hasPlugin != nil && target.hasPlugin() {
		removed, err := removeManagedSkillFile(target.skillPath)
		if removed {
			fmt.Printf("%s: v2 plugin already installed, removed old skill (%s)\n", target.name, target.skillPath)
		}
		return "", err
	}

	status, err := installSkillFile(target.skillPath, content)
	if err != nil {
		return "", err
	}
	if status == "installed" || status == "updated" {
		fmt.Printf("%s: %s (%s)\n", target.name, status, target.skillPath)
	}
	if status == "installed" {
		return target.pluginCmd, nil
	}

	return "", nil
}

func refreshSetup(targets []agentTarget, fallback agentTarget) error {
	content := setupSkillContent()
	concreteMatched := 0
	pluginTip := ""
	var errs []error

	for _, target := range targets {
		if !anyDirExists(target.detectDirs) {
			continue
		}
		concreteMatched++
		tip, err := refreshTarget(target, content)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", target.name, err))
			continue
		}
		if pluginTip == "" && tip != "" {
			pluginTip = tip
		}
	}

	if concreteMatched > 0 {
		removed, err := removeManagedSkillFile(fallback.skillPath)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", fallback.name, err))
		} else if removed {
			fmt.Printf("%s: removed extra copy (%s)\n", fallback.name, fallback.skillPath)
		}
	} else {
		updated, err := refreshManagedSkillFile(fallback.skillPath, content)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", fallback.name, err))
		} else if updated {
			fmt.Printf("%s: updated (%s)\n", fallback.name, fallback.skillPath)
		}
	}

	if pluginTip != "" {
		fmt.Printf("In Claude Code, run %s for the sign-in notice and /v2:login.\n", pluginTip)
	}

	return errors.Join(errs...)
}

func setupTarget(target agentTarget, content string) (string, error) {
	if target.syncTarget != nil {
		return target.syncTarget(content, false)
	}
	if target.hasPlugin != nil && target.hasPlugin() {
		removed, err := removeManagedSkillFile(target.skillPath)
		if err != nil {
			fmt.Printf("%s: v2 plugin already installed\n", target.name)
			return "", err
		}
		if removed {
			fmt.Printf("%s: v2 plugin already installed, removed old skill (%s)\n", target.name, target.skillPath)
		} else {
			fmt.Printf("%s: v2 plugin already installed\n", target.name)
		}
		return "", nil
	}

	status, err := installSkillFile(target.skillPath, content)
	if err != nil {
		return "", err
	}
	if strings.HasPrefix(status, "skipped") {
		fmt.Printf("%s: %s\n", target.name, status)
		return "", nil
	}

	fmt.Printf("%s: %s (%s)\n", target.name, status, target.skillPath)

	return target.pluginCmd, nil
}

func installSetup(targets []agentTarget, fallback agentTarget) error {
	content := setupSkillContent()
	matched := 0
	pluginTip := ""
	var errs []error

	for _, target := range targets {
		if !anyDirExists(target.detectDirs) {
			continue
		}
		matched++
		tip, err := setupTarget(target, content)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", target.name, err))
			continue
		}
		if pluginTip == "" && tip != "" {
			pluginTip = tip
		}
	}

	if matched == 0 {
		if _, err := setupTarget(fallback, content); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", fallback.name, err))
		}
	} else {
		removed, err := removeManagedSkillFile(fallback.skillPath)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", fallback.name, err))
		} else if removed {
			fmt.Printf("%s: removed extra copy (%s)\n", fallback.name, fallback.skillPath)
		}
	}

	if pluginTip != "" {
		fmt.Printf("In Claude Code, run %s for the sign-in notice and /v2:login.\n", pluginTip)
	}
	if _, err := readLogin(); err != nil {
		fmt.Println("Run `v2 login` to sign in.")
	}

	return errors.Join(errs...)
}
