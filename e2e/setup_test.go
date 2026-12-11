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

func pathWithoutClaude() string {
	var kept []string
	for _, dir := range filepath.SplitList(os.Getenv("PATH")) {
		if dir == "" {
			continue
		}
		if info, err := os.Stat(filepath.Join(dir, "claude")); err == nil && !info.IsDir() && info.Mode()&0o111 != 0 {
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

func setupEnv(home string, extra ...string) []string {
	env := make([]string, 0, 5+len(extra))
	env = append(env,
		"HOME="+home,
		"PATH="+pathWithoutClaude(),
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

	codexCases := []struct {
		name   string
		config string
	}{
		{
			name:   "disabled",
			config: "[plugins.\"v2@agentnativeinc\"]\nenabled = false\n",
		},
		{
			name:   "cached_only",
			config: "[marketplaces.agentnativeinc]\nsource_type = \"local\"\n",
		},
	}

	for _, tc := range codexCases {
		home := t.TempDir()
		must(t, os.MkdirAll(filepath.Join(home, ".codex", "plugins", "cache", "agentnativeinc", "v2"), 0o755))
		put(t, home, ".codex/config.toml", tc.config)
		out := mustRun(t, home, setupEnv(home), "setup")
		if !strings.Contains(out, "Codex: installed") {
			t.Fatalf("codex %s: expected standalone Codex skill install, got:\n%s", tc.name, out)
		}
		if got := read(t, filepath.Join(home, ".codex", "skills", "v2", "SKILL.md")); got != want {
			t.Fatalf("codex %s: installed skill mismatch", tc.name)
		}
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
	pathWithFake := fakeBin + string(os.PathListSeparator) + pathWithoutClaude()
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
