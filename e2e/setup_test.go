package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSetupInstallsUpdatesAndRemoves(t *testing.T) {
	home := t.TempDir()
	env := []string{"HOME=" + home, "XDG_CONFIG_HOME="}

	agentDirs := []string{
		".claude",
		".codex",
		".cursor",
		".gemini/antigravity",
		".config/opencode",
	}
	for _, dir := range agentDirs {
		must(t, os.MkdirAll(filepath.Join(home, dir), 0o755))
	}

	want := read(t, "../plugin/skills/v2/SKILL.md")
	skillPaths := []string{
		filepath.Join(home, ".claude", "skills", "v2", "SKILL.md"),
		filepath.Join(home, ".codex", "skills", "v2", "SKILL.md"),
		filepath.Join(home, ".cursor", "skills", "v2", "SKILL.md"),
		filepath.Join(home, ".gemini", "antigravity", "skills", "v2", "SKILL.md"),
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

	put(t, home, ".cursor/skills/v2/SKILL.md", "stale")
	out = mustRun(t, home, env, "setup")
	if !strings.Contains(out, "Cursor: updated") {
		t.Fatalf("expected Cursor updated in output, got:\n%s", out)
	}
	if got := read(t, filepath.Join(home, ".cursor", "skills", "v2", "SKILL.md")); got != want {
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
}

func TestSetupFallbackToAgentsDir(t *testing.T) {
	home := t.TempDir()
	env := []string{"HOME=" + home, "XDG_CONFIG_HOME="}
	want := read(t, "../plugin/skills/v2/SKILL.md")
	fallback := filepath.Join(home, ".agents", "skills", "v2", "SKILL.md")

	out := mustRun(t, home, env, "setup")
	if !strings.Contains(out, "Agents: installed") {
		t.Fatalf("expected Agents fallback install, got:\n%s", out)
	}
	if got := read(t, fallback); got != want {
		t.Fatalf("fallback skill mismatch")
	}

	out = mustRun(t, home, env, "setup", "--remove")
	if !strings.Contains(out, "Agents: removed") {
		t.Fatalf("expected Agents removed notice, got:\n%s", out)
	}
	if exists(fallback) {
		t.Fatalf("expected %s to be removed", fallback)
	}
}

func TestSetupSkipsAgentsWithPluginInstalled(t *testing.T) {
	home := t.TempDir()
	env := []string{"HOME=" + home, "XDG_CONFIG_HOME="}

	put(t, home, ".claude/plugins/installed_plugins.json", `{"plugins":{"v2@agentnativeinc":[]}}`)
	must(t, os.MkdirAll(filepath.Join(home, ".codex", "plugins", "cache", "agentnativeinc", "v2"), 0o755))
	must(t, os.MkdirAll(filepath.Join(home, ".cursor"), 0o755))

	out := mustRun(t, home, env, "setup")
	if !strings.Contains(out, "Claude Code: v2 plugin already installed") {
		t.Fatalf("expected Claude plugin notice, got:\n%s", out)
	}
	if !strings.Contains(out, "Codex: v2 plugin already installed") {
		t.Fatalf("expected Codex plugin notice, got:\n%s", out)
	}
	if exists(filepath.Join(home, ".claude", "skills", "v2", "SKILL.md")) {
		t.Fatalf("did not expect Claude skill file when plugin is installed")
	}
	if exists(filepath.Join(home, ".codex", "skills", "v2", "SKILL.md")) {
		t.Fatalf("did not expect Codex skill file when plugin is installed")
	}
	if !exists(filepath.Join(home, ".cursor", "skills", "v2", "SKILL.md")) {
		t.Fatalf("expected Cursor skill file to be installed")
	}
	if strings.Contains(out, "/plugin install v2") {
		t.Fatalf("did not expect Claude plugin tip when plugin already installed, got:\n%s", out)
	}
}
