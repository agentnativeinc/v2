package e2e

// End-to-end: build the real v2 binary once, then run it in throwaway folders.

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

var (
	bin    string
	binDir string
)

var exe = map[bool]string{true: ".exe"}[runtime.GOOS == "windows"]

const pathSep = string(os.PathListSeparator)

func skipOnWindows(t *testing.T, why string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("Windows: " + why)
	}
}

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "v2bin")
	emptyGitConfig := filepath.Join(dir, "gitconfig")
	if err == nil {
		err = os.WriteFile(emptyGitConfig, nil, 0o644)
	}
	if err = errors.Join(err,
		// Behave like a fresh machine: no global ignores or identity from the developer's git config.
		os.Setenv("GIT_CONFIG_GLOBAL", emptyGitConfig),
		os.Setenv("GIT_CONFIG_NOSYSTEM", "1"),
		// Linux reads config from here before HOME, so a test's logout would delete the developer's real login.
		os.Unsetenv("XDG_CONFIG_HOME"),
		os.Unsetenv("CLAUDE_CONFIG_DIR"),
		os.Unsetenv("CODEX_HOME"),
		// Tests run from inside Claude Code would install plugins with the developer's own claude.
		os.Unsetenv("CLAUDE_CODE_EXECPATH"),
		os.Unsetenv("CLAUDE_PID"),
	); err != nil {
		panic(err)
	}
	binDir = dir
	bin = filepath.Join(dir, "v2"+exe)
	goBuild(bin, "-X main.macOSCodexCLI=")
	home := isolateHome()
	code := m.Run()
	_ = os.RemoveAll(dir)
	_ = os.RemoveAll(home)
	os.Exit(code)
}

// isolateHome gives every test an empty HOME, so none reads the developer's own login: save asks the
// site whether it has a newer version. Go keeps its own settings and caches, so builds stay fast.
func isolateHome() string {
	names := []string{"GOENV", "GOCACHE", "GOMODCACHE", "GOPATH"}
	values, err := exec.Command("go", append([]string{"env"}, names...)...).Output()
	if err != nil {
		panic(err)
	}
	home, err := os.MkdirTemp("", "v2home")
	if err != nil {
		panic(err)
	}
	for i, value := range strings.Split(strings.TrimSpace(string(values)), "\n") {
		err = errors.Join(err, os.Setenv(names[i], strings.TrimSpace(value)))
	}
	err = errors.Join(err, os.Setenv("HOME", home))
	if runtime.GOOS == "windows" {
		err = errors.Join(err,
			os.Setenv("USERPROFILE", home),
			os.Setenv("APPDATA", filepath.Join(home, "appdata")),
			os.Setenv("LOCALAPPDATA", filepath.Join(home, "localappdata")),
		)
	}
	if err != nil {
		panic(err)
	}
	return home
}

// goBuild builds the v2 binary at path with -ldflags flags.
func goBuild(path, flags string) {
	args := []string{"build", "-ldflags", flags, "-o", path}
	if os.Getenv("GOCOVERDIR") != "" { // scripts/coverage.sh: the binary records which code each test ran
		args = append(args, "-cover", "-coverpkg=github.com/agentnativeinc/v2/...")
	}
	if out, err := exec.Command("go", append(args, "../cmd/v2")...).CombinedOutput(); err != nil {
		panic(string(out))
	}
}

func TestInitTwiceIsSafe(t *testing.T) {
	dir := t.TempDir()
	for range 2 {
		mustRun(t, dir, nil, "init")
	}
	for _, p := range []string{".git", ".v2/objects"} {
		if fi, err := os.Stat(filepath.Join(dir, p)); err != nil || !fi.IsDir() {
			t.Fatalf("%s missing", p)
		}
	}
	if got := read(t, filepath.Join(dir, ".v2/assets.json")); got != "{}\n" {
		t.Fatalf("assets.json = %q", got)
	}
	gitignore := read(t, filepath.Join(dir, ".gitignore")) // a new project: the rules travel with it
	for _, l := range []string{".v2/*", "!.v2/commit.json"} {
		if n := strings.Count(gitignore, l+"\n"); n != 1 {
			t.Fatalf("%q appears %d times in .gitignore, want 1", l, n)
		}
	}
}

func TestInitKeepsExistingRepo(t *testing.T) {
	dir := t.TempDir()
	git(t, dir, "init", "-q")
	put(t, dir, ".gitignore", "out/\n")
	git(t, dir, "add", "-A")
	git(t, dir, "commit", "-qm", "alice's history")
	before := git(t, dir, "log", "--format=%H")

	mustRun(t, dir, nil, "init")
	if after := git(t, dir, "log", "--format=%H"); after != before {
		t.Fatal("init changed git history")
	}
	if got := read(t, filepath.Join(dir, ".gitignore")); !strings.HasPrefix(got, "out/\n") {
		t.Fatalf("init changed the user's .gitignore lines: %q", got)
	}
	// Binaries in the store must not show up as untracked files.
	put(t, dir, ".v2/objects/ab", "x")
	if st := git(t, dir, "status", "--porcelain"); strings.Contains(st, "objects") {
		t.Fatalf("store is visible to git:\n%s", st)
	}
}

// Windows uses a compiled executable forwarder so tools like git.exe keep their sibling paths without symlinks.
func pathWith(t *testing.T, tools ...string) string {
	t.Helper()
	bare := t.TempDir()
	for _, tool := range tools {
		if p, err := exec.LookPath(tool); err == nil {
			if runtime.GOOS == "windows" {
				installToolShim(t, bare, tool, p)
			} else {
				must(t, os.Symlink(p, filepath.Join(bare, tool)))
			}
		}
	}
	return bare
}

// installHint is what v2 should tell the user here: the Linux test images are Debian, which has apt.
func installHint(pkg string) string {
	if runtime.GOOS == "darwin" {
		return map[string]string{"git": "`xcode-select --install`", "ffmpeg": "`brew install ffmpeg`"}[pkg]
	}
	if runtime.GOOS == "windows" {
		return map[string]string{"git": "`winget install -s winget Git.Git`", "ffmpeg": "`winget install -s winget Gyan.FFmpeg`"}[pkg]
	}
	if os.Geteuid() == 0 {
		return "`apt install " + pkg + "`"
	}
	return "`sudo apt install " + pkg + "`"
}

// needsApt skips a test that expects apt's install hints, on a Linux without apt (Fedora has dnf).
func needsApt(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("apt"); runtime.GOOS == "linux" && err != nil {
		t.Skip("expects apt's install hints, and this Linux has no apt")
	}
}

func TestNoGitThroughCLI(t *testing.T) {
	needsApt(t)
	out, code := v2(t, t.TempDir(), []string{"PATH=" + pathWith(t, "ffmpeg", "ffprobe", "apt")}, "init")
	if code != 1 || !strings.Contains(out, installHint("git")) {
		t.Fatalf("exit %d: %s", code, out)
	}
	if runtime.GOOS == "linux" {
		out, code := v2(t, t.TempDir(), []string{"PATH=" + pathWith(t, "ffmpeg", "ffprobe")}, "init")
		if code != 1 || !strings.Contains(out, "Install git with your package manager") {
			t.Fatalf("with no package manager: exit %d: %s", code, out)
		}
	}
}

func TestUnknownCommandExits1(t *testing.T) {
	if _, code := v2(t, t.TempDir(), nil, "frobnicate"); code != 1 {
		t.Fatalf("exit %d, want 1", code)
	}
}

// v2 guide prints, in any folder, the same instructions init writes into a project.
func TestGuidePrintsTheInstructionsInitWrites(t *testing.T) {
	dir := t.TempDir()
	mustRun(t, dir, nil, "init")
	guide := mustRun(t, t.TempDir(), nil, "guide")
	if !strings.Contains(guide, "v2 save -m") || !strings.Contains(read(t, filepath.Join(dir, "AGENTS.md")), guide) {
		t.Fatalf("guide differs from what init wrote:\n%s", guide)
	}
}

func TestInitTeachesAgents(t *testing.T) {
	dir := t.TempDir()
	put(t, dir, "AGENTS.md", "# Alice's rules\nuse tabs")
	for range 2 {
		mustRun(t, dir, nil, "init")
	}
	agents := read(t, filepath.Join(dir, "AGENTS.md"))
	if !strings.HasPrefix(agents, "# Alice's rules\nuse tabs\n") {
		t.Fatalf("init changed the user's AGENTS.md:\n%s", agents)
	}
	if strings.Count(agents, "<!-- v2: start -->") != 1 || !strings.Contains(agents, "v2 save -m") || !strings.Contains(agents, "discord.gg/") {
		t.Fatalf("v2 section missing or duplicated:\n%s", agents)
	}
	if got := read(t, filepath.Join(dir, "CLAUDE.md")); got != "@AGENTS.md\n" {
		t.Fatalf("CLAUDE.md = %q", got)
	}

	// After an upgrade, init again replaces an old v2 section and keeps the user's text around it.
	old := "# Alice's rules\n<!-- v2: start -->\nuse --changes and preview\n<!-- v2: end -->\nmy notes after\n"
	put(t, dir, "AGENTS.md", old)
	mustRun(t, dir, nil, "init")
	agents = read(t, filepath.Join(dir, "AGENTS.md"))
	if strings.Contains(agents, "--changes") || !strings.Contains(agents, "--change \"0:04-0:09") ||
		!strings.HasPrefix(agents, "# Alice's rules\n<!-- v2: start -->") || !strings.HasSuffix(agents, "<!-- v2: end -->\nmy notes after\n") {
		t.Fatalf("old section not replaced cleanly:\n%s", agents)
	}
}

// A section whose end marker was deleted or edited by hand must still be refreshed: init must not
// mistake the leftover start marker for "already up to date" and leave the stale text in place.
func TestInitRefreshesASectionMissingItsEndMarker(t *testing.T) {
	dir := t.TempDir()
	broken := "# Alice's rules\n<!-- v2: start -->\nuse --changes and preview\nmy notes after\n"
	put(t, dir, "AGENTS.md", broken)
	mustRun(t, dir, nil, "init")
	agents := read(t, filepath.Join(dir, "AGENTS.md"))
	if strings.Contains(agents, "--changes") {
		t.Fatalf("the stale section should have been replaced:\n%s", agents)
	}
	if !strings.HasPrefix(agents, "# Alice's rules\n<!-- v2: start -->") || !strings.Contains(agents, "v2 save -m") ||
		strings.Count(agents, "<!-- v2: start -->") != 1 || strings.Count(agents, "<!-- v2: end -->") != 1 {
		t.Fatalf("init should refresh a section with no end marker, with one start and one end:\n%s", agents)
	}
}

func TestNeedsFFmpeg(t *testing.T) {
	needsApt(t)
	bare := pathWith(t, "git", "apt")
	dir := t.TempDir()
	for _, args := range [][]string{{"init"}, {"diff", "--no-open"}} {
		out, code := v2(t, dir, []string{"PATH=" + bare}, args...)
		if code != 1 || !strings.Contains(out, installHint("ffmpeg")) {
			t.Fatalf("%v without ffmpeg: exit %d: %s", args, code, out)
		}
	}
}

// Fedora's own ffmpeg (ffmpeg-free) makes push's 1080p copy, so dnf users get the plain command.
func TestNeedsFFmpegWithDnf(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("dnf is Linux only")
	}
	fedora := pathWith(t, "git")
	must(t, os.WriteFile(filepath.Join(fedora, "dnf"), []byte("#!/bin/sh\n"), 0o755))
	want := strings.ReplaceAll(installHint("ffmpeg"), "apt", "dnf") + ", then try again"
	if out, code := v2(t, t.TempDir(), []string{"PATH=" + fedora}, "init"); code != 1 || !strings.Contains(out, want) {
		t.Fatalf("want %q: exit %d: %s", want, code, out)
	}
}
