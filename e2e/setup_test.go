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

func setupEnv(home string, extra ...string) []string {
	env := make([]string, 0, 4+len(extra))
	env = append(env,
		"HOME="+home,
		"XDG_CONFIG_HOME=",
		"CLAUDE_CONFIG_DIR=",
		"CODEX_HOME=",
	)

	return append(env, extra...)
}

func TestSetupInstallsUpdatesAndRemoves(t *testing.T) {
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

	mustRun(t, home, env, "setup", "--remove")
	for _, path := range skillPaths {
		if exists(path) {
			t.Fatalf("expected %s to be removed", path)
		}
	}

	out = mustRun(t, home, env, "setup", "--remove")
	if !strings.Contains(out, "No v2 skill files found.") {
		t.Fatalf("expected empty remove notice, got:\n%s", out)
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
	if !strings.Contains(out, "Codex: installed") || !strings.Contains(out, "Agents: removed redundant fallback") {
		t.Fatalf("expected Codex install and fallback removal, got:\n%s", out)
	}
	if exists(fallback) {
		t.Fatalf("expected redundant %s to be removed", fallback)
	}
	if got := read(t, filepath.Join(home, ".codex", "skills", "v2", "SKILL.md")); got != want {
		t.Fatalf("Codex skill mismatch")
	}

	out = mustRun(t, home, env, "setup", "--remove")
	if !strings.Contains(out, "Codex: removed") {
		t.Fatalf("expected Codex removed notice, got:\n%s", out)
	}
	if exists(filepath.Join(home, ".codex", "skills", "v2", "SKILL.md")) {
		t.Fatalf("expected Codex skill to be removed")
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
	if !strings.Contains(out, "Claude Code: v2 plugin already installed (removed standalone skill") {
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
		{
			name:      "disabled_user_plugin",
			installed: `{"version":2,"plugins":{"v2@agentnativeinc":[{"scope":"user"}]}}`,
			settings:  `{"enabledPlugins":{"v2@agentnativeinc":false}}`,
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

	rmOut := mustRun(t, home, env, "setup", "--remove")
	for _, agent := range []string{"Claude Code: skipped", "Codex: skipped", "Cursor: skipped", "OpenCode: skipped"} {
		if !strings.Contains(rmOut, agent) {
			t.Fatalf("remove missing %q in:\n%s", agent, rmOut)
		}
	}
	if strings.Contains(rmOut, "No v2 skill files found.") {
		t.Fatalf("did not expect empty notice when skipped targets were printed:\n%s", rmOut)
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

	mustRun(t, home, env, "setup", "--remove")
	if exists(filepath.Join(claudeCfg, "skills", "v2", "SKILL.md")) || exists(filepath.Join(codexCfg, "skills", "v2", "SKILL.md")) {
		t.Fatalf("expected custom config skills to be removed")
	}
}
