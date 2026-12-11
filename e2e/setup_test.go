package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const testSetupMarker = "<!-- installed by v2 setup -->"

func wantSetupSkill(t *testing.T) string {
	t.Helper()

	return strings.TrimRight(read(t, "../plugin/skills/v2/SKILL.md"), "\n") + "\n\n" + testSetupMarker + "\n"
}

func pathWithoutAgentCLIs() string {
	var kept []string
	for _, dir := range filepath.SplitList(os.Getenv("PATH")) {
		if dir == "" {
			continue
		}
		skip := false
		for _, name := range []string{"claude", "codex", "agy"} {
			if info, err := os.Stat(filepath.Join(dir, name)); err == nil && !info.IsDir() && info.Mode()&0o111 != 0 {
				skip = true
				break
			}
		}
		if skip {
			continue
		}
		kept = append(kept, dir)
	}
	return strings.Join(kept, string(os.PathListSeparator))
}

func writeFakeClaude(t *testing.T, dir string) {
	t.Helper()
	script := `#!/bin/sh
set -eu
echo "${CLAUDE_CONFIG_DIR:-}|$*" >> "$FAKE_CLAUDE_LOG"
case "${FAKE_CLAUDE_MODE:-install}" in
  fail)
    exit 1
    ;;
  install)
    mkdir -p "$CLAUDE_CONFIG_DIR/plugins"
    cat > "$CLAUDE_CONFIG_DIR/plugins/installed_plugins.json" <<'JSON'
{"version":2,"plugins":{"v2@agentnativeinc":[{"scope":"user","version":"111111111111"}]}}
JSON
    cat > "$CLAUDE_CONFIG_DIR/settings.json" <<'JSON'
{"enabledPlugins":{"v2@agentnativeinc":true}}
JSON
    exit 0
    ;;
  bump)
    if [ "${1:-} ${2:-} ${3:-}" = "plugin marketplace update" ]; then
      : > "$CLAUDE_CONFIG_DIR/plugins/.refreshed"
      exit 0
    fi
    if [ "${1:-} ${2:-}" = "plugin update" ] && [ -f "$CLAUDE_CONFIG_DIR/plugins/.refreshed" ]; then
      cat > "$CLAUDE_CONFIG_DIR/plugins/installed_plugins.json" <<'JSON'
{"version":2,"plugins":{"v2@agentnativeinc":[{"scope":"user","version":"222222222222"}]}}
JSON
      exit 0
    fi
    exit 0
    ;;
  noop)
    exit 0
    ;;
esac
`
	path := filepath.Join(dir, "claude")
	must(t, os.MkdirAll(dir, 0o755))
	must(t, os.WriteFile(path, []byte(script), 0o755))
}

func writeFakeCodex(t *testing.T, dir string) {
	t.Helper()
	script := `#!/bin/sh
set -eu
echo "${CODEX_HOME:-}|$*" >> "$FAKE_CODEX_LOG"
case "${FAKE_CODEX_MODE:-install}" in
  fail)
    exit 1
    ;;
  install)
    case "$*" in
      "plugin marketplace add agentnativeinc/v2")
        mkdir -p "$CODEX_HOME/.tmp/marketplaces/agentnativeinc"
        exit 0
        ;;
      "plugin add v2@agentnativeinc")
        mkdir -p "$CODEX_HOME/plugins/cache/agentnativeinc/v2/0.0.2/skills/v2"
        printf 'v1\n' > "$CODEX_HOME/plugins/cache/agentnativeinc/v2/0.0.2/skills/v2/SKILL.md"
        cat > "$CODEX_HOME/config.toml" <<'TOML'
[marketplaces.agentnativeinc]
source_type = "git"
source = "https://github.com/agentnativeinc/v2.git"

[plugins."v2@agentnativeinc"]
enabled = true
TOML
        exit 0
        ;;
    esac
    exit 0
    ;;
  bump)
    case "$*" in
      "plugin marketplace upgrade agentnativeinc")
        mkdir -p "$CODEX_HOME/.tmp/marketplaces/agentnativeinc"
        : > "$CODEX_HOME/.tmp/marketplaces/agentnativeinc/.upgraded"
        exit 0
        ;;
      "plugin add v2@agentnativeinc")
        if [ -f "$CODEX_HOME/.tmp/marketplaces/agentnativeinc/.upgraded" ]; then
          mkdir -p "$CODEX_HOME/plugins/cache/agentnativeinc/v2/0.0.2/skills/v2"
          printf 'v2\n' > "$CODEX_HOME/plugins/cache/agentnativeinc/v2/0.0.2/skills/v2/SKILL.md"
        fi
        exit 0
        ;;
    esac
    exit 0
    ;;
  noop)
    exit 0
    ;;
esac
`
	path := filepath.Join(dir, "codex")
	must(t, os.MkdirAll(dir, 0o755))
	must(t, os.WriteFile(path, []byte(script), 0o755))
}

func writeFakeAgy(t *testing.T, dir string) {
	t.Helper()
	script := `#!/bin/sh
set -eu
echo "${HOME:-}|$*" >> "$FAKE_AGY_LOG"
case "${FAKE_AGY_MODE:-install}" in
  fail)
    exit 1
    ;;
  install)
    if [ "$*" = "plugin install https://github.com/agentnativeinc/v2" ]; then
      mkdir -p "$HOME/.gemini/config/plugins/v2/skills/v2"
      printf 'v1\n' > "$HOME/.gemini/config/plugins/v2/skills/v2/SKILL.md"
    fi
    exit 0
    ;;
  bump)
    if [ "$*" = "plugin install https://github.com/agentnativeinc/v2" ]; then
      mkdir -p "$HOME/.gemini/config/plugins/v2/skills/v2"
      printf 'v2\n' > "$HOME/.gemini/config/plugins/v2/skills/v2/SKILL.md"
    fi
    exit 0
    ;;
  noop)
    exit 0
    ;;
esac
`
	path := filepath.Join(dir, "agy")
	must(t, os.MkdirAll(dir, 0o755))
	must(t, os.WriteFile(path, []byte(script), 0o755))
}

func setupEnv(home string, extra ...string) []string {
	env := make([]string, 0, 5+len(extra))
	env = append(env,
		"HOME="+home,
		"PATH="+pathWithoutAgentCLIs(),
		"XDG_CONFIG_HOME=",
		"CLAUDE_CONFIG_DIR=",
		"CODEX_HOME=",
	)

	return append(env, extra...)
}

func TestSetupInstallsAndUpdates(t *testing.T) {
	home := t.TempDir()
	env := setupEnv(home)

	agentDirs := []string{
		".claude",
		".codex",
		".cursor",
		".gemini/config",
		".config/opencode",
	}
	for _, dir := range agentDirs {
		must(t, os.MkdirAll(filepath.Join(home, dir), 0o755))
	}

	want := wantSetupSkill(t)
	skillPaths := []string{
		filepath.Join(home, ".claude", "skills", "v2", "SKILL.md"),
		filepath.Join(home, ".codex", "skills", "v2", "SKILL.md"),
		filepath.Join(home, ".cursor", "skills", "v2", "SKILL.md"),
		filepath.Join(home, ".gemini", "config", "skills", "v2", "SKILL.md"),
		filepath.Join(home, ".config", "opencode", "skills", "v2", "SKILL.md"),
	}

	out := mustRun(t, home, env, "setup")
	for _, path := range skillPaths {
		if got := read(t, path); got != want {
			t.Fatalf("%s content mismatch", path)
		}
	}
	if !strings.Contains(out, "/plugin install v2 --marketplace agentnativeinc/v2") {
		t.Fatalf("expected Claude plugin tip in output, got:\n%s", out)
	}
	if !strings.Contains(out, "v2 login") {
		t.Fatalf("expected login prompt in output, got:\n%s", out)
	}

	out = mustRun(t, home, env, "setup")
	for _, agent := range []string{"Claude Code", "Codex", "Cursor", "Antigravity", "OpenCode"} {
		if !strings.Contains(out, agent+": up to date") {
			t.Fatalf("expected %s up to date in output, got:\n%s", agent, out)
		}
	}

	put(t, home, ".cursor/skills/v2/SKILL.md", "stale\n"+testSetupMarker+"\n")
	out = mustRun(t, home, env, "setup")
	if !strings.Contains(out, "Cursor: updated") {
		t.Fatalf("expected Cursor updated in output, got:\n%s", out)
	}
	if got := read(t, filepath.Join(home, ".cursor/skills/v2/SKILL.md")); got != want {
		t.Fatalf("Cursor skill not restored to embedded SKILL.md")
	}

	// Antigravity CLI/legacy directories also install into ~/.gemini/config/skills/v2/SKILL.md.
	for _, detectDir := range []string{".gemini/antigravity-cli", ".gemini/antigravity"} {
		agyHome := t.TempDir()
		must(t, os.MkdirAll(filepath.Join(agyHome, detectDir), 0o755))
		agyOut := mustRun(t, agyHome, setupEnv(agyHome), "setup")
		if !strings.Contains(agyOut, "Antigravity: installed") {
			t.Fatalf("%s did not detect Antigravity:\n%s", detectDir, agyOut)
		}
		if got := read(t, filepath.Join(agyHome, ".gemini", "config", "skills", "v2", "SKILL.md")); got != want {
			t.Fatalf("%s installed wrong Antigravity skill content", detectDir)
		}
		if exists(filepath.Join(agyHome, ".gemini", "antigravity", "skills", "v2", "SKILL.md")) {
			t.Fatalf("%s wrote to legacy antigravity/skills path", detectDir)
		}
	}
}

func TestSetupFallbackToAgentsDir(t *testing.T) {
	home := t.TempDir()
	env := setupEnv(home)
	want := wantSetupSkill(t)
	fallback := filepath.Join(home, ".agents", "skills", "v2", "SKILL.md")

	out := mustRun(t, home, env, "setup")
	if !strings.Contains(out, "Agents: installed") {
		t.Fatalf("expected Agents fallback install, got:\n%s", out)
	}
	if got := read(t, fallback); got != want {
		t.Fatalf("fallback skill mismatch")
	}

	out = mustRun(t, home, env, "setup")
	if !strings.Contains(out, "Agents: up to date") {
		t.Fatalf("expected Agents up to date on second run, got:\n%s", out)
	}

	// Adding a concrete agent cleans up the managed ~/.agents fallback copy.
	must(t, os.MkdirAll(filepath.Join(home, ".codex"), 0o755))
	out = mustRun(t, home, env, "setup")
	if !strings.Contains(out, "Codex: installed") || !strings.Contains(out, "Agents: removed extra copy") {
		t.Fatalf("expected Codex install and fallback removal, got:\n%s", out)
	}
	if exists(fallback) {
		t.Fatalf("expected redundant %s to be removed", fallback)
	}
	if got := read(t, filepath.Join(home, ".codex", "skills", "v2", "SKILL.md")); got != want {
		t.Fatalf("Codex skill mismatch")
	}

	// When both ~/.codex and ~/.agents already exist, ~/.agents is not written.
	bothHome := t.TempDir()
	must(t, os.MkdirAll(filepath.Join(bothHome, ".codex"), 0o755))
	must(t, os.MkdirAll(filepath.Join(bothHome, ".agents"), 0o755))
	bothOut := mustRun(t, bothHome, setupEnv(bothHome), "setup")
	if !strings.Contains(bothOut, "Codex: installed") || strings.Contains(bothOut, "Agents:") {
		t.Fatalf("expected only Codex when .codex and .agents exist, got:\n%s", bothOut)
	}
	if exists(filepath.Join(bothHome, ".agents", "skills", "v2", "SKILL.md")) {
		t.Fatalf("did not expect ~/.agents fallback when Codex exists")
	}
}

func TestSetupSkipsAgentsWithPluginInstalled(t *testing.T) {
	home := t.TempDir()
	env := setupEnv(home)
	want := wantSetupSkill(t)

	claudeSkill := filepath.Join(home, ".claude", "skills", "v2", "SKILL.md")
	put(t, home, ".claude/skills/v2/SKILL.md", want)
	put(t, home, ".claude/plugins/installed_plugins.json", `{"version":2,"plugins":{"v2@agentnativeinc":[{"scope":"user"}]}}`)
	put(t, home, ".claude/settings.json", `{"enabledPlugins":{"v2@agentnativeinc":true}}`)

	must(t, os.MkdirAll(filepath.Join(home, ".codex", "plugins", "cache", "agentnativeinc", "v2"), 0o755))
	put(t, home, ".codex/config.toml", "[plugins.\"v2@agentnativeinc\"]\nenabled = true\n")
	must(t, os.MkdirAll(filepath.Join(home, ".agents"), 0o755))
	must(t, os.MkdirAll(filepath.Join(home, ".cursor"), 0o755))

	out := mustRun(t, home, env, "setup")
	if !strings.Contains(out, "Claude Code: v2 plugin already installed, removed old skill") {
		t.Fatalf("expected Claude plugin migration notice, got:\n%s", out)
	}
	if !strings.Contains(out, "Codex: v2 plugin already installed") {
		t.Fatalf("expected Codex plugin notice, got:\n%s", out)
	}
	if exists(claudeSkill) {
		t.Fatalf("expected standalone Claude skill to be removed when plugin is installed")
	}
	if exists(filepath.Join(home, ".codex", "skills", "v2", "SKILL.md")) {
		t.Fatalf("did not expect Codex skill file when plugin is installed")
	}
	if exists(filepath.Join(home, ".agents", "skills", "v2", "SKILL.md")) {
		t.Fatalf("did not expect ~/.agents skill file when Codex plugin is installed")
	}
	if !exists(filepath.Join(home, ".cursor", "skills", "v2", "SKILL.md")) {
		t.Fatalf("expected Cursor skill file to be installed")
	}
	if strings.Contains(out, "/plugin install v2") {
		t.Fatalf("did not expect Claude plugin tip when plugin already installed, got:\n%s", out)
	}
}

func TestSetupInstallsWhenPluginInactiveOrScoped(t *testing.T) {
	want := wantSetupSkill(t)

	claudeCases := []struct {
		name      string
		installed string
		settings  string
	}{
		{
			name:      "project_scope",
			installed: `{"version":2,"plugins":{"v2@agentnativeinc":[{"scope":"project"}]}}`,
			settings:  `{}`,
		},
		{
			name:      "local_scope",
			installed: `{"version":2,"plugins":{"v2@agentnativeinc":[{"scope":"local"}]}}`,
			settings:  `{}`,
		},
		{
			name:      "empty_entries",
			installed: `{"version":2,"plugins":{"v2@agentnativeinc":[]}}`,
			settings:  `{}`,
		},
	}

	for _, tc := range claudeCases {
		home := t.TempDir()
		put(t, home, ".claude/plugins/installed_plugins.json", tc.installed)
		put(t, home, ".claude/settings.json", tc.settings)
		out := mustRun(t, home, setupEnv(home), "setup")
		if !strings.Contains(out, "Claude Code: installed") {
			t.Fatalf("%s: expected standalone Claude skill install, got:\n%s", tc.name, out)
		}
		if got := read(t, filepath.Join(home, ".claude", "skills", "v2", "SKILL.md")); got != want {
			t.Fatalf("%s: installed skill mismatch", tc.name)
		}
	}

	// Disabled user plugin stays disabled and never gets a duplicate standalone skill.
	disabledHome := t.TempDir()
	put(t, disabledHome, ".claude/plugins/installed_plugins.json", `{"version":2,"plugins":{"v2@agentnativeinc":[{"scope":"user"}]}}`)
	put(t, disabledHome, ".claude/settings.json", `{"enabledPlugins":{"v2@agentnativeinc":false}}`)
	disabledOut := mustRun(t, disabledHome, setupEnv(disabledHome), "setup")
	if !strings.Contains(disabledOut, "Claude Code: v2 plugin is disabled (run /plugin enable v2@agentnativeinc in Claude Code)") {
		t.Fatalf("disabled_user_plugin: expected disabled notice, got:\n%s", disabledOut)
	}
	if exists(filepath.Join(disabledHome, ".claude", "skills", "v2", "SKILL.md")) {
		t.Fatalf("disabled_user_plugin: did not expect standalone skill install")
	}
	if got := read(t, filepath.Join(disabledHome, ".claude", "settings.json")); got != `{"enabledPlugins":{"v2@agentnativeinc":false}}` {
		t.Fatalf("disabled_user_plugin: settings modified: %q", got)
	}

	codexCachedHome := t.TempDir()
	must(t, os.MkdirAll(filepath.Join(codexCachedHome, ".codex", "plugins", "cache", "agentnativeinc", "v2"), 0o755))
	put(t, codexCachedHome, ".codex/config.toml", "[marketplaces.agentnativeinc]\nsource_type = \"local\"\n")
	codexCachedOut := mustRun(t, codexCachedHome, setupEnv(codexCachedHome), "setup")
	if !strings.Contains(codexCachedOut, "Codex: installed") {
		t.Fatalf("codex cached_only: expected standalone Codex skill install, got:\n%s", codexCachedOut)
	}
	if got := read(t, filepath.Join(codexCachedHome, ".codex", "skills", "v2", "SKILL.md")); got != want {
		t.Fatalf("codex cached_only: installed skill mismatch")
	}

	codexDisabledHome := t.TempDir()
	codexDisabledCfg := "[plugins.\"v2@agentnativeinc\"]\nenabled = false\n"
	must(t, os.MkdirAll(filepath.Join(codexDisabledHome, ".codex", "plugins", "cache", "agentnativeinc", "v2"), 0o755))
	put(t, codexDisabledHome, ".codex/config.toml", codexDisabledCfg)
	codexDisabledOut := mustRun(t, codexDisabledHome, setupEnv(codexDisabledHome), "setup")
	if !strings.Contains(codexDisabledOut, "Codex: v2 plugin is disabled") {
		t.Fatalf("codex disabled: expected disabled notice, got:\n%s", codexDisabledOut)
	}
	if exists(filepath.Join(codexDisabledHome, ".codex", "skills", "v2", "SKILL.md")) {
		t.Fatalf("codex disabled: did not expect standalone skill install")
	}
	if got := read(t, filepath.Join(codexDisabledHome, ".codex", "config.toml")); got != codexDisabledCfg {
		t.Fatalf("codex disabled: config.toml modified: %q", got)
	}

	agyDisabledHome := t.TempDir()
	agyDisabledCfg := `{"plugins":{"v2":{"enabled":false}}}`
	must(t, os.MkdirAll(filepath.Join(agyDisabledHome, ".gemini", "config", "plugins", "v2"), 0o755))
	put(t, agyDisabledHome, ".gemini/config/config.json", agyDisabledCfg)
	agyDisabledOut := mustRun(t, agyDisabledHome, setupEnv(agyDisabledHome), "setup")
	if !strings.Contains(agyDisabledOut, "Antigravity: v2 plugin is disabled") {
		t.Fatalf("antigravity disabled: expected disabled notice, got:\n%s", agyDisabledOut)
	}
	if exists(filepath.Join(agyDisabledHome, ".gemini", "config", "skills", "v2", "SKILL.md")) {
		t.Fatalf("antigravity disabled: did not expect standalone skill install")
	}
	if got := read(t, filepath.Join(agyDisabledHome, ".gemini", "config", "config.json")); got != agyDisabledCfg {
		t.Fatalf("antigravity disabled: config.json modified: %q", got)
	}
}

func TestSetupPreservesUnownedFilesAndSymlinks(t *testing.T) {
	home := t.TempDir()
	env := setupEnv(home)

	// 1. User-authored regular SKILL.md without marker.
	put(t, home, ".claude/skills/v2/SKILL.md", "MY OWN SKILL\n")

	// 2. Symlinked SKILL.md pointing to dotfiles.
	must(t, os.MkdirAll(filepath.Join(home, ".codex", "skills", "v2"), 0o755))
	put(t, home, "dot/v2.md", "src\n")
	must(t, os.Symlink(filepath.Join(home, "dot", "v2.md"), filepath.Join(home, ".codex", "skills", "v2", "SKILL.md")))

	// 3. Symlinked skills/v2 directory pointing to an external checkout.
	must(t, os.MkdirAll(filepath.Join(home, ".cursor", "skills"), 0o755))
	put(t, home, "ext/v2/SKILL.md", "ext skill\n")
	must(t, os.Symlink(filepath.Join(home, "ext", "v2"), filepath.Join(home, ".cursor", "skills", "v2")))

	// 4. Dangling skills/v2 symlink.
	must(t, os.MkdirAll(filepath.Join(home, ".config", "opencode", "skills"), 0o755))
	must(t, os.Symlink(filepath.Join(home, "nonexistent"), filepath.Join(home, ".config", "opencode", "skills", "v2")))

	out := mustRun(t, home, env, "setup")
	for _, agent := range []string{"Claude Code: skipped", "Codex: skipped", "Cursor: skipped", "OpenCode: skipped"} {
		if !strings.Contains(out, agent) {
			t.Fatalf("setup missing %q in:\n%s", agent, out)
		}
	}

	if got := read(t, filepath.Join(home, ".claude", "skills", "v2", "SKILL.md")); got != "MY OWN SKILL\n" {
		t.Fatalf("user-authored skill modified: %q", got)
	}
	if got := read(t, filepath.Join(home, "dot", "v2.md")); got != "src\n" {
		t.Fatalf("dotfile symlink target modified: %q", got)
	}
	if got := read(t, filepath.Join(home, "ext", "v2", "SKILL.md")); got != "ext skill\n" {
		t.Fatalf("external symlinked directory modified: %q", got)
	}
	if _, err := os.Lstat(filepath.Join(home, ".config", "opencode", "skills", "v2")); err != nil {
		t.Fatalf("dangling symlink unexpectedly removed: %v", err)
	}
}

func TestSetupContinuesAfterUnwritableTarget(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root ignores chmod 0555")
	}

	home := t.TempDir()
	env := setupEnv(home)
	want := wantSetupSkill(t)

	claudeSkills := filepath.Join(home, ".claude", "skills")
	must(t, os.MkdirAll(claudeSkills, 0o755))
	must(t, os.MkdirAll(filepath.Join(home, ".codex"), 0o755))
	must(t, os.MkdirAll(filepath.Join(home, ".cursor"), 0o755))
	must(t, os.Chmod(claudeSkills, 0o555))
	t.Cleanup(func() { _ = os.Chmod(claudeSkills, 0o755) })

	out, code := v2(t, home, env, "setup")
	if code == 0 {
		t.Fatalf("expected non-zero exit when Claude skills dir is unwritable, got:\n%s", out)
	}
	if !strings.Contains(out, "Claude Code:") {
		t.Fatalf("expected Claude error in output, got:\n%s", out)
	}
	if got := read(t, filepath.Join(home, ".codex", "skills", "v2", "SKILL.md")); got != want {
		t.Fatalf("Codex should still have been installed")
	}
	if got := read(t, filepath.Join(home, ".cursor", "skills", "v2", "SKILL.md")); got != want {
		t.Fatalf("Cursor should still have been installed")
	}
}

func TestSetupRespectsClaudeConfigDirAndCodexHome(t *testing.T) {
	home := t.TempDir()
	claudeCfg := filepath.Join(home, "custom-claude")
	codexCfg := filepath.Join(home, "custom-codex")
	must(t, os.MkdirAll(claudeCfg, 0o755))
	must(t, os.MkdirAll(codexCfg, 0o755))

	env := setupEnv(home, "CLAUDE_CONFIG_DIR="+claudeCfg, "CODEX_HOME="+codexCfg)
	want := wantSetupSkill(t)

	out := mustRun(t, home, env, "setup")
	if !strings.Contains(out, "Claude Code: installed") || !strings.Contains(out, "Codex: installed") {
		t.Fatalf("expected custom config installs, got:\n%s", out)
	}
	if got := read(t, filepath.Join(claudeCfg, "skills", "v2", "SKILL.md")); got != want {
		t.Fatalf("custom CLAUDE_CONFIG_DIR skill mismatch")
	}
	if got := read(t, filepath.Join(codexCfg, "skills", "v2", "SKILL.md")); got != want {
		t.Fatalf("custom CODEX_HOME skill mismatch")
	}
	if exists(filepath.Join(home, ".agents", "skills", "v2", "SKILL.md")) {
		t.Fatalf("did not expect fallback .agents skill when custom config dirs matched")
	}
}

func TestSetupInstallsAndUpdatesClaudePlugin(t *testing.T) {
	home := t.TempDir()
	fakeBin := filepath.Join(t.TempDir(), "bin")
	logPath := filepath.Join(t.TempDir(), "claude.log")
	put(t, filepath.Dir(logPath), filepath.Base(logPath), "")
	writeFakeClaude(t, fakeBin)

	claudeRoot := filepath.Join(home, ".claude")
	put(t, home, ".claude/skills/v2/SKILL.md", "stale\n"+testSetupMarker+"\n")
	pathWithFake := fakeBin + string(os.PathListSeparator) + pathWithoutAgentCLIs()
	envFor := func(mode string) []string {
		return setupEnv(home, "PATH="+pathWithFake, "FAKE_CLAUDE_LOG="+logPath, "FAKE_CLAUDE_MODE="+mode)
	}

	// 1. Fresh install removes stale managed SKILL.md and omits /plugin install tip.
	out := mustRun(t, home, envFor("install"), "setup")
	if !strings.Contains(out, "Claude Code: installed plugin (v2@agentnativeinc), removed old skill") {
		t.Fatalf("install plugin: got:\n%s", out)
	}
	if strings.Contains(out, "/plugin install v2") {
		t.Fatalf("did not expect manual plugin tip after direct install:\n%s", out)
	}
	if exists(filepath.Join(claudeRoot, "skills", "v2", "SKILL.md")) {
		t.Fatalf("expected stale standalone skill to be removed after plugin install")
	}
	if got := read(t, logPath); got != claudeRoot+"|plugin install v2 --marketplace agentnativeinc/v2 --scope user\n" {
		t.Fatalf("unexpected claude calls on install:\n%s", got)
	}

	// 2. Active plugin runs marketplace update before plugin update.
	put(t, filepath.Dir(logPath), filepath.Base(logPath), "")
	out = mustRun(t, home, envFor("bump"), "setup")
	if !strings.Contains(out, "Claude Code: updated plugin (v2@agentnativeinc)") {
		t.Fatalf("update plugin: got:\n%s", out)
	}
	wantUpdateCalls := claudeRoot + "|plugin marketplace update agentnativeinc\n" +
		claudeRoot + "|plugin update v2@agentnativeinc --scope user\n"
	if got := read(t, logPath); got != wantUpdateCalls {
		t.Fatalf("unexpected claude calls on update:\n%s", got)
	}

	// 3. Up-to-date plugin reports already installed.
	out = mustRun(t, home, envFor("noop"), "setup")
	if !strings.Contains(out, "Claude Code: v2 plugin already installed") {
		t.Fatalf("noop plugin: got:\n%s", out)
	}

	// 4. Disabled plugin is never re-enabled via claude CLI and gets no standalone SKILL.md.
	put(t, home, ".claude/settings.json", `{"enabledPlugins":{"v2@agentnativeinc":false}}`)
	put(t, filepath.Dir(logPath), filepath.Base(logPath), "")
	out = mustRun(t, home, envFor("install"), "setup")
	if !strings.Contains(out, "Claude Code: v2 plugin is disabled") {
		t.Fatalf("disabled plugin: got:\n%s", out)
	}
	if got := read(t, logPath); got != "" {
		t.Fatalf("disabled plugin should not invoke claude CLI, got:\n%s", got)
	}
	if exists(filepath.Join(claudeRoot, "skills", "v2", "SKILL.md")) {
		t.Fatalf("disabled plugin should not create standalone skill")
	}

	// 5. Fallback ~/.local/bin/claude detection works when claude is not on PATH.
	localHome := t.TempDir()
	localLog := filepath.Join(t.TempDir(), "local-claude.log")
	put(t, filepath.Dir(localLog), filepath.Base(localLog), "")
	writeFakeClaude(t, filepath.Join(localHome, ".local", "bin"))
	must(t, os.MkdirAll(filepath.Join(localHome, ".claude"), 0o755))
	localOut := mustRun(t, localHome, setupEnv(localHome, "FAKE_CLAUDE_LOG="+localLog, "FAKE_CLAUDE_MODE=install"), "setup")
	if !strings.Contains(localOut, "Claude Code: installed plugin (v2@agentnativeinc)") {
		t.Fatalf("~/.local/bin/claude fallback failed:\n%s", localOut)
	}

	// 6. User-owned SKILL.md and symlinks never trigger claude CLI and are preserved.
	ownedHome := t.TempDir()
	put(t, filepath.Dir(logPath), filepath.Base(logPath), "")
	put(t, ownedHome, ".claude/skills/v2/SKILL.md", "MY OWN SKILL\n")
	ownedOut := mustRun(t, ownedHome, setupEnv(ownedHome, "PATH="+pathWithFake, "FAKE_CLAUDE_LOG="+logPath, "FAKE_CLAUDE_MODE=install"), "setup")
	if !strings.Contains(ownedOut, "Claude Code: skipped") || read(t, filepath.Join(ownedHome, ".claude", "skills", "v2", "SKILL.md")) != "MY OWN SKILL\n" {
		t.Fatalf("user-owned SKILL.md not preserved:\n%s", ownedOut)
	}
	if got := read(t, logPath); got != "" {
		t.Fatalf("user-owned SKILL.md should not invoke claude CLI, got:\n%s", got)
	}

	symHome := t.TempDir()
	put(t, symHome, "dot/v2.md", "src\n")
	must(t, os.MkdirAll(filepath.Join(symHome, ".claude", "skills", "v2"), 0o755))
	must(t, os.Symlink(filepath.Join(symHome, "dot", "v2.md"), filepath.Join(symHome, ".claude", "skills", "v2", "SKILL.md")))
	symOut := mustRun(t, symHome, setupEnv(symHome, "PATH="+pathWithFake, "FAKE_CLAUDE_LOG="+logPath, "FAKE_CLAUDE_MODE=install"), "setup")
	if !strings.Contains(symOut, "Claude Code: skipped") || read(t, filepath.Join(symHome, "dot", "v2.md")) != "src\n" {
		t.Fatalf("symlink SKILL.md not preserved:\n%s", symOut)
	}
	if got := read(t, logPath); got != "" {
		t.Fatalf("symlink SKILL.md should not invoke claude CLI, got:\n%s", got)
	}

	// 7. Offline / failing claude falls back cleanly to standalone SKILL.md + manual tip.
	offlineHome := t.TempDir()
	must(t, os.MkdirAll(filepath.Join(offlineHome, ".claude"), 0o755))
	offlineOut := mustRun(t, offlineHome, setupEnv(offlineHome, "PATH="+pathWithFake, "FAKE_CLAUDE_LOG="+logPath, "FAKE_CLAUDE_MODE=fail"), "setup")
	if !strings.Contains(offlineOut, "Claude Code: installed") || !strings.Contains(offlineOut, "/plugin install v2 --marketplace agentnativeinc/v2") {
		t.Fatalf("offline fallback missing expected output:\n%s", offlineOut)
	}
	if got := read(t, filepath.Join(offlineHome, ".claude", "skills", "v2", "SKILL.md")); got != wantSetupSkill(t) {
		t.Fatalf("offline fallback SKILL.md mismatch")
	}
}

func TestSetupInstallsAndUpdatesCodexAndAntigravityPlugins(t *testing.T) {
	home := t.TempDir()
	fakeBin := filepath.Join(t.TempDir(), "bin")
	codexLog := filepath.Join(t.TempDir(), "codex.log")
	agyLog := filepath.Join(t.TempDir(), "agy.log")
	put(t, filepath.Dir(codexLog), filepath.Base(codexLog), "")
	put(t, filepath.Dir(agyLog), filepath.Base(agyLog), "")
	writeFakeCodex(t, fakeBin)
	writeFakeAgy(t, fakeBin)

	codexRoot := filepath.Join(home, ".codex")
	geminiConfigRoot := filepath.Join(home, ".gemini", "config")
	must(t, os.MkdirAll(filepath.Join(home, ".gemini", "antigravity"), 0o755))
	put(t, home, ".codex/skills/v2/SKILL.md", "stale\n"+testSetupMarker+"\n")
	put(t, home, ".gemini/config/skills/v2/SKILL.md", "stale\n"+testSetupMarker+"\n")

	pathWithFake := fakeBin + string(os.PathListSeparator) + pathWithoutAgentCLIs()
	envFor := func(codexMode, agyMode string) []string {
		return setupEnv(
			home,
			"PATH="+pathWithFake,
			"FAKE_CODEX_LOG="+codexLog,
			"FAKE_CODEX_MODE="+codexMode,
			"FAKE_AGY_LOG="+agyLog,
			"FAKE_AGY_MODE="+agyMode,
		)
	}

	// 1. Fresh install installs plugins directly and removes stale managed SKILL.md files.
	out := mustRun(t, home, envFor("install", "install"), "setup")
	if !strings.Contains(out, "Codex: installed plugin (v2@agentnativeinc), removed old skill") {
		t.Fatalf("codex install plugin: got:\n%s", out)
	}
	if !strings.Contains(out, "Antigravity: installed plugin (v2), removed old skill") {
		t.Fatalf("antigravity install plugin: got:\n%s", out)
	}
	if exists(filepath.Join(codexRoot, "skills", "v2", "SKILL.md")) || exists(filepath.Join(geminiConfigRoot, "skills", "v2", "SKILL.md")) {
		t.Fatalf("expected stale standalone skills to be removed after plugin installs")
	}
	wantCodexInstall := codexRoot + "|plugin marketplace add agentnativeinc/v2\n" +
		codexRoot + "|plugin add v2@agentnativeinc\n"
	if got := read(t, codexLog); got != wantCodexInstall {
		t.Fatalf("unexpected codex install calls:\n%s", got)
	}
	if got := read(t, agyLog); got != home+"|plugin install https://github.com/agentnativeinc/v2\n" {
		t.Fatalf("unexpected agy install calls:\n%s", got)
	}

	// 2. Active update reports updated plugin when cached plugin files change.
	put(t, filepath.Dir(codexLog), filepath.Base(codexLog), "")
	put(t, filepath.Dir(agyLog), filepath.Base(agyLog), "")
	out = mustRun(t, home, envFor("bump", "bump"), "setup")
	if !strings.Contains(out, "Codex: updated plugin (v2@agentnativeinc)") ||
		!strings.Contains(out, "Antigravity: updated plugin (v2)") {
		t.Fatalf("expected updated plugins: got:\n%s", out)
	}
	wantCodexUpdate := codexRoot + "|plugin marketplace upgrade agentnativeinc\n" +
		codexRoot + "|plugin add v2@agentnativeinc\n"
	if got := read(t, codexLog); got != wantCodexUpdate {
		t.Fatalf("unexpected codex update calls:\n%s", got)
	}
	if got := read(t, agyLog); got != home+"|plugin install https://github.com/agentnativeinc/v2\n" {
		t.Fatalf("unexpected agy update calls:\n%s", got)
	}

	// 3. Up-to-date plugins report already installed on setup and stay quiet on --refresh.
	out = mustRun(t, home, envFor("noop", "noop"), "setup")
	if !strings.Contains(out, "Codex: v2 plugin already installed") ||
		!strings.Contains(out, "Antigravity: v2 plugin already installed") {
		t.Fatalf("noop plugins: got:\n%s", out)
	}
	refreshOut := mustRun(t, home, envFor("noop", "noop"), "setup", "--refresh")
	if strings.Contains(refreshOut, "Codex:") || strings.Contains(refreshOut, "Antigravity:") {
		t.Fatalf("noop refresh should stay quiet:\n%s", refreshOut)
	}

	// 4. Disabled plugins never invoke codex/agy CLIs and get no standalone SKILL.md.
	put(t, home, ".codex/config.toml", "[plugins.\"v2@agentnativeinc\"]\nenabled = false\n")
	put(t, home, ".gemini/config/config.json", `{"plugins":{"v2":{"enabled":false}}}`)
	put(t, filepath.Dir(codexLog), filepath.Base(codexLog), "")
	put(t, filepath.Dir(agyLog), filepath.Base(agyLog), "")
	out = mustRun(t, home, envFor("install", "install"), "setup")
	if !strings.Contains(out, "Codex: v2 plugin is disabled") ||
		!strings.Contains(out, "Antigravity: v2 plugin is disabled") {
		t.Fatalf("disabled plugins: got:\n%s", out)
	}
	if read(t, codexLog) != "" || read(t, agyLog) != "" {
		t.Fatalf("disabled plugins should not invoke CLIs: codex=%q agy=%q", read(t, codexLog), read(t, agyLog))
	}
	if exists(filepath.Join(codexRoot, "skills", "v2", "SKILL.md")) || exists(filepath.Join(geminiConfigRoot, "skills", "v2", "SKILL.md")) {
		t.Fatalf("disabled plugins should not create standalone skills")
	}
}

func TestSetupCodexAndAntigravityEdgeCases(t *testing.T) {
	fakeBin := filepath.Join(t.TempDir(), "bin")
	codexLog := filepath.Join(t.TempDir(), "codex.log")
	agyLog := filepath.Join(t.TempDir(), "agy.log")
	put(t, filepath.Dir(codexLog), filepath.Base(codexLog), "")
	put(t, filepath.Dir(agyLog), filepath.Base(agyLog), "")
	writeFakeCodex(t, fakeBin)
	writeFakeAgy(t, fakeBin)
	pathWithFake := fakeBin + string(os.PathListSeparator) + pathWithoutAgentCLIs()

	// Fallback ~/.local/bin/codex and ~/.local/bin/agy detection works when absent from PATH.
	localHome := t.TempDir()
	localCodexLog := filepath.Join(t.TempDir(), "local-codex.log")
	localAgyLog := filepath.Join(t.TempDir(), "local-agy.log")
	put(t, filepath.Dir(localCodexLog), filepath.Base(localCodexLog), "")
	put(t, filepath.Dir(localAgyLog), filepath.Base(localAgyLog), "")
	writeFakeCodex(t, filepath.Join(localHome, ".local", "bin"))
	writeFakeAgy(t, filepath.Join(localHome, ".local", "bin"))
	must(t, os.MkdirAll(filepath.Join(localHome, ".codex"), 0o755))
	must(t, os.MkdirAll(filepath.Join(localHome, ".gemini", "antigravity"), 0o755))
	localOut := mustRun(t, localHome, setupEnv(
		localHome,
		"FAKE_CODEX_LOG="+localCodexLog,
		"FAKE_CODEX_MODE=install",
		"FAKE_AGY_LOG="+localAgyLog,
		"FAKE_AGY_MODE=install",
	), "setup")
	if !strings.Contains(localOut, "Codex: installed plugin (v2@agentnativeinc)") ||
		!strings.Contains(localOut, "Antigravity: installed plugin (v2)") {
		t.Fatalf("~/.local/bin fallback failed:\n%s", localOut)
	}

	// 6. User-owned SKILL.md and symlinks never trigger CLIs and are preserved.
	ownedHome := t.TempDir()
	put(t, filepath.Dir(codexLog), filepath.Base(codexLog), "")
	put(t, filepath.Dir(agyLog), filepath.Base(agyLog), "")
	put(t, ownedHome, ".codex/skills/v2/SKILL.md", "MY CODEX SKILL\n")
	put(t, ownedHome, ".gemini/config/skills/v2/SKILL.md", "MY AGY SKILL\n")
	ownedOut := mustRun(t, ownedHome, setupEnv(
		ownedHome,
		"PATH="+pathWithFake,
		"FAKE_CODEX_LOG="+codexLog,
		"FAKE_CODEX_MODE=install",
		"FAKE_AGY_LOG="+agyLog,
		"FAKE_AGY_MODE=install",
	), "setup")
	if !strings.Contains(ownedOut, "Codex: skipped") || !strings.Contains(ownedOut, "Antigravity: skipped") {
		t.Fatalf("user-owned SKILL.md not skipped:\n%s", ownedOut)
	}
	if read(t, filepath.Join(ownedHome, ".codex", "skills", "v2", "SKILL.md")) != "MY CODEX SKILL\n" ||
		read(t, filepath.Join(ownedHome, ".gemini", "config", "skills", "v2", "SKILL.md")) != "MY AGY SKILL\n" {
		t.Fatalf("user-owned SKILL.md modified")
	}
	if read(t, codexLog) != "" || read(t, agyLog) != "" {
		t.Fatalf("user-owned SKILL.md should not invoke CLIs: codex=%q agy=%q", read(t, codexLog), read(t, agyLog))
	}

	symHome := t.TempDir()
	put(t, symHome, "dot/v2.md", "src\n")
	must(t, os.MkdirAll(filepath.Join(symHome, ".codex", "skills", "v2"), 0o755))
	must(t, os.MkdirAll(filepath.Join(symHome, ".gemini", "config", "skills", "v2"), 0o755))
	must(t, os.Symlink(filepath.Join(symHome, "dot", "v2.md"), filepath.Join(symHome, ".codex", "skills", "v2", "SKILL.md")))
	must(t, os.Symlink(filepath.Join(symHome, "dot", "v2.md"), filepath.Join(symHome, ".gemini", "config", "skills", "v2", "SKILL.md")))
	symOut := mustRun(t, symHome, setupEnv(
		symHome,
		"PATH="+pathWithFake,
		"FAKE_CODEX_LOG="+codexLog,
		"FAKE_CODEX_MODE=install",
		"FAKE_AGY_LOG="+agyLog,
		"FAKE_AGY_MODE=install",
	), "setup")
	if !strings.Contains(symOut, "Codex: skipped") || !strings.Contains(symOut, "Antigravity: skipped") ||
		read(t, filepath.Join(symHome, "dot", "v2.md")) != "src\n" {
		t.Fatalf("symlink SKILL.md not preserved:\n%s", symOut)
	}
	if read(t, codexLog) != "" || read(t, agyLog) != "" {
		t.Fatalf("symlink SKILL.md should not invoke CLIs: codex=%q agy=%q", read(t, codexLog), read(t, agyLog))
	}

	// 7. Offline / failing CLIs fall back cleanly to standalone SKILL.md.
	offlineHome := t.TempDir()
	must(t, os.MkdirAll(filepath.Join(offlineHome, ".codex"), 0o755))
	must(t, os.MkdirAll(filepath.Join(offlineHome, ".gemini", "config"), 0o755))
	offlineOut := mustRun(t, offlineHome, setupEnv(
		offlineHome,
		"PATH="+pathWithFake,
		"FAKE_CODEX_LOG="+codexLog,
		"FAKE_CODEX_MODE=fail",
		"FAKE_AGY_LOG="+agyLog,
		"FAKE_AGY_MODE=fail",
	), "setup")
	if !strings.Contains(offlineOut, "Codex: installed") || !strings.Contains(offlineOut, "Antigravity: installed") {
		t.Fatalf("offline fallback missing expected output:\n%s", offlineOut)
	}
	want := wantSetupSkill(t)
	if read(t, filepath.Join(offlineHome, ".codex", "skills", "v2", "SKILL.md")) != want ||
		read(t, filepath.Join(offlineHome, ".gemini", "config", "skills", "v2", "SKILL.md")) != want {
		t.Fatalf("offline fallback SKILL.md mismatch")
	}
}
