package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	v2assets "github.com/agentnativeinc/v2"
	"github.com/spf13/cobra"
)

const (
	setupMarker           = "<!-- installed by v2 setup -->"
	pluginMarketplaceRepo = "agentnativeinc/v2"
	codexPluginKey        = "v2@agentnativeinc"
	pluginRepoURL         = "https://github.com/" + pluginMarketplaceRepo
	claudePluginCmd       = "/plugin install v2 --marketplace " + pluginMarketplaceRepo
	agentCLITimeout       = 45 * time.Second
)

// macOSCodexCLI is overridden to empty via -ldflags in e2e tests.
var macOSCodexCLI = "/Applications/Codex.app/Contents/Resources/codex"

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

type codexPluginInfo struct {
	state       pluginState
	key         string
	marketplace string
	cacheDir    string
}

type agentTarget struct {
	name       string
	detectDirs []string
	skillPath  string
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
	geminiConfigRoot := filepath.Join(home, ".gemini", "config")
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
			syncTarget: func(content string, refresh bool) (string, error) {
				return syncCodexTarget(codexRoot, home, filepath.Join(codexRoot, "skills", "v2", "SKILL.md"), content, refresh)
			},
		},
		{
			name:       "Cursor",
			detectDirs: []string{filepath.Join(home, ".cursor")},
			skillPath:  filepath.Join(home, ".cursor", "skills", "v2", "SKILL.md"),
		},
		{
			name: "Antigravity",
			detectDirs: []string{
				geminiConfigRoot,
				filepath.Join(home, ".gemini", "antigravity-cli"),
				filepath.Join(home, ".gemini", "antigravity"),
			},
			skillPath: filepath.Join(geminiConfigRoot, "skills", "v2", "SKILL.md"),
			syncTarget: func(content string, refresh bool) (string, error) {
				return syncAntigravityTarget(geminiConfigRoot, home, filepath.Join(geminiConfigRoot, "skills", "v2", "SKILL.md"), content, refresh)
			},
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

func codexExtraCLI() string {
	if runtime.GOOS == "darwin" {
		return macOSCodexCLI
	}

	return ""
}

func isExecutableFile(path string) bool {
	if path == "" {
		return false
	}
	info, err := os.Stat(path)

	return err == nil && !info.IsDir() && info.Mode()&0o111 != 0
}

func findAgentCLI(name, home, extraPath string) string {
	if path, err := exec.LookPath(name); err == nil {
		return path
	}

	candidates := []string{
		filepath.Join(home, ".local", "bin", name),
		extraPath,
	}
	for _, candidate := range candidates {
		if isExecutableFile(candidate) {
			return candidate
		}
	}

	return ""
}

func runAgentCLI(bin string, envOverrides map[string]string, args ...string) error {
	ctx, cancel := context.WithTimeout(context.Background(), agentCLITimeout)
	defer cancel()

	overrides := make(map[string]string, len(envOverrides)+1)
	maps.Copy(overrides, envOverrides)
	overrides["GIT_TERMINAL_PROMPT"] = "0"

	env := make([]string, 0, len(os.Environ())+len(overrides))
	for _, entry := range os.Environ() {
		key, _, ok := strings.Cut(entry, "=")
		if ok {
			if _, overridden := overrides[key]; overridden {
				continue
			}
		}
		env = append(env, entry)
	}
	for key, val := range overrides {
		env = append(env, key+"="+val)
	}

	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Env = env
	_, err := cmd.CombinedOutput()
	return err
}

func dirFingerprint(root string) string {
	if root == "" {
		return ""
	}

	r, err := os.OpenRoot(root)
	if err != nil {
		return ""
	}
	defer func() { _ = r.Close() }()

	h := sha256.New()
	err = fs.WalkDir(r.FS(), ".", func(rel string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			if d.Name() == ".git" {
				return fs.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() {
			return nil
		}
		data, err := r.ReadFile(rel)
		if err != nil {
			return err
		}
		_, _ = h.Write([]byte(rel))
		_, _ = h.Write([]byte{0})
		_, _ = h.Write(data)
		_, _ = h.Write([]byte{0})
		return nil
	})
	if err != nil {
		return ""
	}

	return hex.EncodeToString(h.Sum(nil))
}

func skillSkipReason(skillPath string) (string, error) {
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

func printActivePluginStatus(agentName, key, skillPath string, updated, removed, refresh bool) {
	switch {
	case updated && removed:
		fmt.Printf("%s: updated plugin (%s), removed old skill (%s)\n", agentName, key, skillPath)
	case updated:
		fmt.Printf("%s: updated plugin (%s)\n", agentName, key)
	case removed:
		fmt.Printf("%s: v2 plugin already installed, removed old skill (%s)\n", agentName, skillPath)
	case !refresh:
		fmt.Printf("%s: v2 plugin already installed\n", agentName)
	}
}

func printInstalledPluginStatus(agentName, key, skillPath string, removed bool) {
	if removed {
		fmt.Printf("%s: installed plugin (%s), removed old skill (%s)\n", agentName, key, skillPath)
		return
	}
	fmt.Printf("%s: installed plugin (%s)\n", agentName, key)
}

func syncSkillFallback(agentName, skillPath, content, pluginCmd string, refresh bool) (string, error) {
	status, err := installSkillFile(skillPath, content)
	if err != nil {
		return "", err
	}
	if refresh {
		if status == "installed" || status == "updated" {
			fmt.Printf("%s: %s (%s)\n", agentName, status, skillPath)
		}
		if status == "installed" {
			return pluginCmd, nil
		}
		return "", nil
	}

	if strings.HasPrefix(status, "skipped") {
		fmt.Printf("%s: %s\n", agentName, status)
		return "", nil
	}
	fmt.Printf("%s: %s (%s)\n", agentName, status, skillPath)
	return pluginCmd, nil
}

func syncActiveClaudePlugin(claudeRoot, home, skillPath string, info claudePluginInfo, refresh bool) error {
	removed, removeErr := removeManagedSkillFile(skillPath)

	updated := false
	if claudeBin := findAgentCLI("claude", home, ""); claudeBin != "" && info.marketplace != "" {
		env := map[string]string{"CLAUDE_CONFIG_DIR": claudeRoot}
		if runAgentCLI(claudeBin, env, "plugin", "marketplace", "update", info.marketplace) == nil {
			if runAgentCLI(claudeBin, env, "plugin", "update", info.key, "--scope", "user") == nil {
				after := inspectClaudePlugin(claudeRoot)
				updated = after.state == pluginActive && after.version != "" && after.version != info.version
			}
		}
	}

	printActivePluginStatus("Claude Code", info.key, skillPath, updated, removed, refresh)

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

	skipReason, err := skillSkipReason(skillPath)
	if err != nil {
		return "", err
	}
	if skipReason != "" {
		if !refresh {
			fmt.Printf("Claude Code: %s\n", skipReason)
		}
		return "", nil
	}

	if claudeBin := findAgentCLI("claude", home, ""); claudeBin != "" {
		env := map[string]string{"CLAUDE_CONFIG_DIR": claudeRoot}
		if runAgentCLI(claudeBin, env, "plugin", "install", "v2", "--marketplace", pluginMarketplaceRepo, "--scope", "user") == nil {
			if after := inspectClaudePlugin(claudeRoot); after.state == pluginActive {
				removed, removeErr := removeManagedSkillFile(skillPath)
				printInstalledPluginStatus("Claude Code", after.key, skillPath, removed)
				return "", removeErr
			}
		}
	}

	return syncSkillFallback("Claude Code", skillPath, content, claudePluginCmd, refresh)
}

func inspectCodexPlugin(codexRoot string) codexPluginInfo {
	matches, err := filepath.Glob(filepath.Join(codexRoot, "plugins", "cache", "*", "v2"))
	if err != nil || len(matches) == 0 {
		return codexPluginInfo{state: pluginNone}
	}
	slices.Sort(matches)

	cacheByMarketplace := make(map[string]string, len(matches))
	firstCacheDir := ""
	for _, dir := range matches {
		if !dirExists(dir) {
			continue
		}
		marketplace := filepath.Base(filepath.Dir(dir))
		cacheByMarketplace[marketplace] = dir
		if firstCacheDir == "" {
			firstCacheDir = dir
		}
	}
	if len(cacheByMarketplace) == 0 {
		return codexPluginInfo{state: pluginNone}
	}

	states := readCodexPluginStates(filepath.Join(codexRoot, "config.toml"))
	keys := make([]string, 0, len(states))
	for key := range states {
		keys = append(keys, key)
	}
	slices.Sort(keys)

	var disabled codexPluginInfo
	for _, key := range keys {
		info, ok := matchCodexCache(key, firstCacheDir, cacheByMarketplace)
		if !ok {
			continue
		}
		if !states[key] {
			if disabled.state == pluginNone {
				info.state = pluginDisabled
				disabled = info
			}
			continue
		}
		info.state = pluginActive
		return info
	}

	return disabled
}

func matchCodexCache(key, firstCacheDir string, cacheByMarketplace map[string]string) (codexPluginInfo, bool) {
	if key == "v2" {
		return codexPluginInfo{key: key, cacheDir: firstCacheDir}, true
	}
	_, mp, ok := strings.Cut(key, "@")
	if !ok {
		return codexPluginInfo{}, false
	}
	dir, found := cacheByMarketplace[mp]
	if !found {
		return codexPluginInfo{}, false
	}

	return codexPluginInfo{key: key, marketplace: mp, cacheDir: dir}, true
}

func readCodexPluginStates(configPath string) map[string]bool {
	data, err := os.ReadFile(configPath)
	if err != nil {
		return nil
	}

	states := make(map[string]bool)
	currentKey := ""
	for rawLine := range strings.SplitSeq(string(data), "\n") {
		line := strings.TrimSpace(stripTOMLComment(rawLine))
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			if key, ok := parseCodexV2PluginHeader(line[1 : len(line)-1]); ok {
				currentKey = key
			} else {
				currentKey = ""
			}
			continue
		}
		if currentKey == "" {
			continue
		}
		key, val, ok := strings.Cut(line, "=")
		if !ok || strings.TrimSpace(key) != "enabled" {
			continue
		}
		switch strings.TrimSpace(val) {
		case "true":
			states[currentKey] = true
		case "false":
			states[currentKey] = false
		}
	}

	return states
}

func syncActiveCodexPlugin(codexRoot, home, skillPath string, info codexPluginInfo, refresh bool) error {
	removed, removeErr := removeManagedSkillFile(skillPath)

	updated := false
	if codexBin := findAgentCLI("codex", home, codexExtraCLI()); codexBin != "" && info.marketplace != "" {
		before := dirFingerprint(info.cacheDir)
		env := map[string]string{"CODEX_HOME": codexRoot}
		if runAgentCLI(codexBin, env, "plugin", "marketplace", "upgrade", info.marketplace) == nil {
			if runAgentCLI(codexBin, env, "plugin", "add", info.key) == nil {
				after := inspectCodexPlugin(codexRoot)
				afterFP := dirFingerprint(after.cacheDir)
				updated = after.state == pluginActive && before != "" && afterFP != "" && afterFP != before
			}
		}
	}

	printActivePluginStatus("Codex", info.key, skillPath, updated, removed, refresh)

	return removeErr
}

func syncCodexTarget(codexRoot, home, skillPath, content string, refresh bool) (string, error) {
	info := inspectCodexPlugin(codexRoot)
	switch info.state {
	case pluginActive:
		return "", syncActiveCodexPlugin(codexRoot, home, skillPath, info, refresh)
	case pluginDisabled:
		if !refresh {
			fmt.Printf("Codex: v2 plugin is disabled (enable %s in %s)\n", info.key, filepath.Join(codexRoot, "config.toml"))
		}
		return "", nil
	case pluginNone:
	}

	skipReason, err := skillSkipReason(skillPath)
	if err != nil {
		return "", err
	}
	if skipReason != "" {
		if !refresh {
			fmt.Printf("Codex: %s\n", skipReason)
		}
		return "", nil
	}

	if codexBin := findAgentCLI("codex", home, codexExtraCLI()); codexBin != "" {
		env := map[string]string{"CODEX_HOME": codexRoot}
		if runAgentCLI(codexBin, env, "plugin", "marketplace", "add", pluginMarketplaceRepo) == nil {
			if runAgentCLI(codexBin, env, "plugin", "add", codexPluginKey) == nil {
				if after := inspectCodexPlugin(codexRoot); after.state == pluginActive {
					removed, removeErr := removeManagedSkillFile(skillPath)
					printInstalledPluginStatus("Codex", after.key, skillPath, removed)
					return "", removeErr
				}
			}
		}
	}

	return syncSkillFallback("Codex", skillPath, content, "", refresh)
}

func inspectAntigravityPlugin(geminiConfigRoot string) pluginState {
	if !dirExists(filepath.Join(geminiConfigRoot, "plugins", "v2")) {
		return pluginNone
	}

	data, err := os.ReadFile(filepath.Join(geminiConfigRoot, "config.json"))
	if err != nil {
		return pluginActive
	}

	var cfg struct {
		Plugins map[string]struct {
			Enabled *bool `json:"enabled"`
		} `json:"plugins"`
	}
	if err := json.Unmarshal(data, &cfg); err != nil {
		return pluginActive
	}

	if entry, ok := cfg.Plugins["v2"]; ok && entry.Enabled != nil && !*entry.Enabled {
		return pluginDisabled
	}

	return pluginActive
}

func syncActiveAntigravityPlugin(geminiConfigRoot, home, skillPath string, refresh bool) error {
	removed, removeErr := removeManagedSkillFile(skillPath)

	updated := false
	pluginDir := filepath.Join(geminiConfigRoot, "plugins", "v2")
	if agyBin := findAgentCLI("agy", home, ""); agyBin != "" {
		before := dirFingerprint(pluginDir)
		env := map[string]string{"HOME": home}
		if runAgentCLI(agyBin, env, "plugin", "install", pluginRepoURL) == nil {
			if inspectAntigravityPlugin(geminiConfigRoot) == pluginActive {
				after := dirFingerprint(pluginDir)
				updated = before != "" && after != "" && after != before
			}
		}
	}

	printActivePluginStatus("Antigravity", "v2", skillPath, updated, removed, refresh)

	return removeErr
}

func syncAntigravityTarget(geminiConfigRoot, home, skillPath, content string, refresh bool) (string, error) {
	switch inspectAntigravityPlugin(geminiConfigRoot) {
	case pluginActive:
		return "", syncActiveAntigravityPlugin(geminiConfigRoot, home, skillPath, refresh)
	case pluginDisabled:
		if !refresh {
			fmt.Println("Antigravity: v2 plugin is disabled (run `agy plugin enable v2`)")
		}
		return "", nil
	case pluginNone:
	}

	skipReason, err := skillSkipReason(skillPath)
	if err != nil {
		return "", err
	}
	if skipReason != "" {
		if !refresh {
			fmt.Printf("Antigravity: %s\n", skipReason)
		}
		return "", nil
	}

	if agyBin := findAgentCLI("agy", home, ""); agyBin != "" {
		env := map[string]string{"HOME": home}
		if runAgentCLI(agyBin, env, "plugin", "install", pluginRepoURL) == nil {
			if inspectAntigravityPlugin(geminiConfigRoot) == pluginActive {
				removed, removeErr := removeManagedSkillFile(skillPath)
				printInstalledPluginStatus("Antigravity", "v2", skillPath, removed)
				return "", removeErr
			}
		}
	}

	return syncSkillFallback("Antigravity", skillPath, content, "", refresh)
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

func parseCodexV2PluginHeader(header string) (string, bool) {
	rest, ok := strings.CutPrefix(strings.TrimSpace(header), "plugins.")
	if !ok {
		return "", false
	}

	rest = strings.TrimSpace(rest)
	if len(rest) >= 2 && (rest[0] == '"' || rest[0] == '\'') {
		quote := rest[0]
		if rest[len(rest)-1] != quote {
			return "", false
		}
		name := rest[1 : len(rest)-1]
		if strings.ContainsRune(name, rune(quote)) || !isV2PluginKey(name) {
			return "", false
		}

		return name, true
	}

	if strings.Contains(rest, ".") || !isV2PluginKey(rest) {
		return "", false
	}

	return rest, true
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

	return syncSkillFallback(target.name, target.skillPath, content, "", true)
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

	return syncSkillFallback(target.name, target.skillPath, content, "", false)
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
