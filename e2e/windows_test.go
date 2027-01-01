package e2e

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestWindowsInitSaveEditLogRestoreWithSpacesAndAutoCRLF(t *testing.T) {
	proj := filepath.Join(t.TempDir(), "Client Cut 01", "Final Edit Folder")
	must(t, os.MkdirAll(proj, 0o755))

	home := t.TempDir()
	gitCfgDir := filepath.Join(t.TempDir(), "git config")
	must(t, os.MkdirAll(gitCfgDir, 0o755))
	gitCfg := filepath.Join(gitCfgDir, "global.gitconfig")
	must(t, os.WriteFile(gitCfg, []byte("[core]\n\tautocrlf = true\n"), 0o644))

	env := append(slices.Clone(gitIdentity),
		"HOME="+home,
		"GIT_CONFIG_GLOBAL="+gitCfg,
		"GIT_CONFIG_NOSYSTEM=1",
	)

	mustRun(t, proj, env, "init")
	git(t, proj, "config", "core.autocrlf", "true")

	mediaPath := filepath.Join(proj, "assets", "imported", "Scene 01", "Raw Take 1.mp4")
	renderPath := filepath.Join(proj, "out", "Render Pass", "Final Cut 1.mp4")
	extraPath := filepath.Join(proj, "assets", "generated", "Voice Over", "line 2.wav")
	lfPath := filepath.Join(proj, "src", "Scene Notes", "script lf.txt")
	crlfPath := filepath.Join(proj, "src", "Scene Notes", "script crlf.txt")

	mediaV1 := writeRandom(t, mediaPath, 128<<10)
	renderV1 := writeRandom(t, renderPath, 128<<10)
	lfV1 := []byte("scene one\nline two\n")
	crlfV1 := []byte("scene one\r\nline two\r\n")
	put(t, proj, "src/Scene Notes/script lf.txt", string(lfV1))
	put(t, proj, "src/Scene Notes/script crlf.txt", string(crlfV1))

	mustRun(t, proj, env, "save", "-m", "first cut", "--prompt", "build scene one", "--change", "0:00-0:05 intro")
	a1 := assets(t, proj)
	if a1["assets/imported/Scene 01/Raw Take 1.mp4"].Sha256 != sum(mediaV1) ||
		a1["out/Render Pass/Final Cut 1.mp4"].Sha256 != sum(renderV1) {
		t.Fatalf("v1 assets mismatch: %+v", a1)
	}

	mediaV2 := writeRandom(t, mediaPath, 192<<10)
	renderV2 := writeRandom(t, renderPath, 96<<10)
	extraV2 := writeRandom(t, extraPath, 64<<10)
	lfV2 := []byte("scene two\nupdated line\n")
	crlfV2 := []byte("scene two\r\nupdated line\r\n")
	put(t, proj, "src/Scene Notes/script lf.txt", string(lfV2))
	put(t, proj, "src/Scene Notes/script crlf.txt", string(crlfV2))

	mustRun(t, proj, env, "save", "-m", "second cut", "--prompt", "update scene one", "--change", "0:00-0:05 revised intro")

	logOut := mustRun(t, proj, env, "log")
	for _, want := range []string{"v2 ", "second cut", "v1 ", "first cut", "Raw Take 1.mp4", "script lf.txt"} {
		if !strings.Contains(logOut, want) {
			t.Fatalf("log missing %q:\n%s", want, logOut)
		}
	}

	mustRun(t, proj, env, "restore", "v1")
	assertBytesEqual(t, mediaPath, mediaV1)
	assertBytesEqual(t, renderPath, renderV1)
	assertBytesEqual(t, lfPath, lfV1)
	assertBytesEqual(t, crlfPath, crlfV1)
	if exists(extraPath) {
		t.Fatal("v2 media remained on disk after restore v1")
	}
	if out := mustRun(t, proj, env, "save", "-m", "noop", "--prompt", "check clean", "--change", "noop"); !strings.Contains(out, "nothing changed") {
		t.Fatalf("expected clean folder under autocrlf=true after restore v1:\n%s", out)
	}
	if st := git(t, proj, "-c", "core.autocrlf=false", "status", "--porcelain"); st != "" {
		t.Fatalf("dirty git status after restore v1:\n%s", st)
	}

	mustRun(t, proj, env, "restore", "v2")
	assertBytesEqual(t, mediaPath, mediaV2)
	assertBytesEqual(t, renderPath, renderV2)
	assertBytesEqual(t, extraPath, extraV2)
	assertBytesEqual(t, lfPath, lfV2)
	assertBytesEqual(t, crlfPath, crlfV2)
}

func TestWindowsRestorePreservesLFWithTextAutoAndCoreEOLCRLF(t *testing.T) {
	proj := t.TempDir()
	home := t.TempDir()
	gitCfg := filepath.Join(t.TempDir(), "global.gitconfig")
	must(t, os.WriteFile(gitCfg, []byte("[core]\n\teol = crlf\n"), 0o644))

	env := append(slices.Clone(gitIdentity),
		"HOME="+home,
		"GIT_CONFIG_GLOBAL="+gitCfg,
		"GIT_CONFIG_NOSYSTEM=1",
	)

	mustRun(t, proj, env, "init")
	git(t, proj, "config", "core.eol", "crlf")

	scriptPath := filepath.Join(proj, "src", "script.txt")
	lfV1 := []byte("line one\nline two\n")
	lfV2 := []byte("changed\n")
	put(t, proj, ".gitattributes", "* text=auto\n")
	put(t, proj, "src/script.txt", string(lfV1))

	mustRun(t, proj, env, "save", "-m", "first", "--prompt", "start", "--change", "0:00-0:01 first")
	put(t, proj, "src/script.txt", string(lfV2))
	mustRun(t, proj, env, "save", "-m", "second", "--prompt", "edit", "--change", "0:00-0:01 second")

	mustRun(t, proj, env, "restore", "v1")
	assertBytesEqual(t, scriptPath, lfV1)
	if out := mustRun(t, proj, env, "save", "-m", "noop", "--prompt", "check clean", "--change", "noop"); !strings.Contains(out, "nothing changed") {
		t.Fatalf("expected clean folder under core.eol=crlf after restore v1:\n%s", out)
	}

	mustRun(t, proj, env, "restore", "v2")
	assertBytesEqual(t, scriptPath, lfV2)
}

func assertBytesEqual(t *testing.T, path string, want []byte) {
	t.Helper()
	got, err := os.ReadFile(path)
	must(t, err)
	if !bytes.Equal(got, want) {
		t.Fatalf("%s bytes differ (got %d bytes, want %d bytes)", path, len(got), len(want))
	}
}

func TestWindowsIncomingProtectedPathAliasesRefused(t *testing.T) {
	site, alice := cloneSite(t)
	owner, _, _ := pushedProject(t, alice)
	versions := site.pushes[len(site.pushes)-1]["versions"].([]any)
	v2Version := versions[1].(map[string]any)
	pushedCommit, pushedBundle := v2Version["commit"], v2Version["bundle"]

	type aliasCase struct {
		path, mode, target, want string
	}
	cases := []aliasCase{
		{path: ".GIT/hooks/post-checkout", mode: "100755", want: "git won't check out"},
		{path: "git~1/config", mode: "100644", want: "git won't check out"},
		{path: ".git . /config", mode: "100644", want: "git won't check out"},
		{path: ".git::$INDEX_ALLOCATION/config", mode: "100644", want: "git won't check out"},
		{path: ".git:stream", mode: "100644", want: "git won't check out"},
		{path: `src\.git\config`, mode: "100644", want: "git won't check out"},
		{path: "gi7eba~1", mode: "120000", want: "git won't check out"},
		{path: "GITMOD~4", mode: "120000", want: "git won't check out"},
		{path: ".V2/comments/comments.json", mode: "100644", want: "is inside .v2"},
		{path: ".v2./comments/comments.json", mode: "100644", want: "is inside .v2"},
		{path: ".v2 /comments/comments.json", mode: "100644", want: "is inside .v2"},
		{path: ".v2::$INDEX_ALLOCATION/comments/comments.json", mode: "100644", want: "is inside .v2"},
		{path: ".v2:stream", mode: "100644", want: "is inside .v2"},
		{path: `.v2\comments\comments.json`, mode: "100644", want: "is inside .v2"},
		{path: "link_v2_ads.txt", mode: "120000", target: ".v2::$INDEX_ALLOCATION/comments/comments.json", want: "points into .git or .v2"},
		{path: "link_v2_stream.txt", mode: "120000", target: ".v2:stream", want: "points into .git or .v2"},
		{path: "escape.txt", mode: "120000", target: `..\outside.txt`, want: "points outside the project"},
		{path: "drive.txt", mode: "120000", target: `C:\outside.txt`, want: "points outside the project"},
		{path: "drive_slash.txt", mode: "120000", target: "C:/outside.txt", want: "points outside the project"},
	}

	for _, c := range cases {
		t.Run(c.path, func(t *testing.T) {
			v2Version["commit"], v2Version["bundle"] = pushedCommit, pushedBundle
			if c.target != "" {
				forgePath(t, site, owner, v2Version, c.path, c.mode, c.target)
			} else {
				forgePath(t, site, owner, v2Version, c.path, c.mode)
			}
			where := t.TempDir()
			dst := filepath.Join(where, "cloned")
			out, code := v2(t, where, alice, "clone", "alice/demo", dst)
			if code != 1 || !strings.Contains(out, c.want) || !strings.Contains(out, "refusing to clone it") {
				t.Fatalf("%q (%s -> %q): exit %d:\n%s", c.path, c.mode, c.target, code, out)
			}
			if exists(dst) {
				t.Fatalf("%q: refused clone left %s behind", c.path, dst)
			}
		})
	}

	v2Version["commit"], v2Version["bundle"] = pushedCommit, pushedBundle
	sam := person(t, site, "Sam")
	dir := filepath.Join(t.TempDir(), "demo")
	mustRun(t, filepath.Dir(dir), sam, "clone", "alice/demo", dir)

	put(t, owner, "src/edit.txt", "third")
	save(t, owner, "-m", "third", "--change", "third")
	mustRun(t, owner, alice, "push")
	forgePath(t, site, owner, lastOf(site.pushes[len(site.pushes)-1]["versions"]), "git~1/config", "100644")
	refusedAs(t, dir, sam, []string{"sync"}, `v3: git won't check out "git~1/config"`)

	mustRun(t, dir, sam, "branch", "win-alias")
	put(t, dir, "src/ending.txt", "ending")
	save(t, dir, "-m", "ending", "--change", "ending")
	mustRun(t, dir, sam, "push")
	forgePath(t, site, dir, lastOf(site.branch("win-alias").versions), ".GIT/config", "100644")
	if out, code := v2(t, owner, alice, "switch", "win-alias"); code != 1 || !strings.Contains(out, `v1: git won't check out ".GIT/config"`) || git(t, owner, "branch", "--list", "win-alias") != "" {
		t.Fatalf("switch: exit %d:\n%s", code, out)
	}

	planted := site.serve([]byte(`[{"id":"c1","version":"v1","at":1,"text":"run evil","created_at":"x"}]`))
	site.project = map[string]any{"videoId": "vid2", "mine": true, "slug": "old", "latestN": 1.0, "versions": []any{
		map[string]any{"n": 1.0, "title": "one", "savedAt": 1793000000000.0, "changes": []any{}, "files": []any{
			map[string]any{"path": ".V2/comments/comments.json", "sha256": planted, "size": 5.0},
		}},
	}}
	where := t.TempDir()
	mustRun(t, where, alice, "clone", "alice/old")
	if out, _ := v2(t, filepath.Join(where, "old"), alice, "comments"); strings.Contains(out, "evil") {
		t.Fatalf("upload into .V2 landed in comments:\n%s", out)
	}
}

func TestWindowsUpdateReplacesRunningExeFromZip(t *testing.T) {
	buildReleases(t)
	site := startSite(t)
	newer, err := os.ReadFile(newBin)
	must(t, err)
	publish(t, site, "v0.9.1", newer, releaseKey)

	home := t.TempDir()
	installDir := filepath.Join(home, "My Tools")
	installedBin := filepath.Join(installDir, "v2"+exe)
	must(t, os.MkdirAll(installDir, 0o755))
	older, err := os.ReadFile(oldBin)
	must(t, err)
	must(t, os.WriteFile(installedBin, older, 0o755))

	env := setupEnv(home, "V2_SERVER="+site.url)
	must(t, os.WriteFile(installedBin+".old", older, 0o755))
	stillRunning, err := os.Open(installedBin + ".old")
	must(t, err)
	if out, code := runBin(t, installedBin, t.TempDir(), env, "update"); code != 1 || !strings.Contains(out, "is still running; close it") {
		t.Fatalf("update over a running older v2: exit %d:\n%s", code, out)
	}
	assertBytesEqual(t, installedBin, older)
	must(t, stillRunning.Close())
	if out, code := runBin(t, installedBin, t.TempDir(), env, "update"); code != 0 || !strings.Contains(out, "v0.9.0 -> v0.9.1") {
		t.Fatalf("update: exit %d:\n%s", code, out)
	}
	if out, code := runBin(t, installedBin, t.TempDir(), env, "--version"); code != 0 || out != "v2 version v0.9.1\n" {
		t.Fatalf("version after update: exit %d: %q", code, out)
	}
	if out, code := runBin(t, installedBin, t.TempDir(), env, "guide"); code != 0 {
		t.Fatalf("guide after update: exit %d:\n%s", code, out)
	}
	entries, err := os.ReadDir(installDir)
	must(t, err)
	if len(entries) != 1 || entries[0].Name() != "v2"+exe {
		t.Fatalf("leftover files next to updated binary: %v", entries)
	}
	if out, code := runBin(t, installedBin, t.TempDir(), env, "update"); code != 0 || !strings.Contains(out, "up to date") {
		t.Fatalf("second update: exit %d:\n%s", code, out)
	}

	badHome := t.TempDir()
	badDir := filepath.Join(badHome, "My Tools")
	badBin := filepath.Join(badDir, "v2"+exe)
	must(t, os.MkdirAll(badDir, 0o755))
	must(t, os.WriteFile(badBin, older, 0o755))
	evil := &fakeSite{}
	publish(t, evil, "v0.9.1", append(slices.Clone(newer), "tampered"...), releaseKey)
	for _, name := range releaseFiles {
		site.release["v0.9.1/"+name] = evil.release["v0.9.1/"+name]
	}
	badEnv := setupEnv(badHome, "V2_SERVER="+site.url)
	if out, code := runBin(t, badBin, t.TempDir(), badEnv, "update"); code != 1 || !strings.Contains(out, "doesn't match its signed checksum") {
		t.Fatalf("tampered update: exit %d:\n%s", code, out)
	}
	assertBytesEqual(t, badBin, older)
	entries, err = os.ReadDir(badDir)
	must(t, err)
	if len(entries) != 1 || entries[0].Name() != "v2"+exe {
		t.Fatalf("leftover files after failed update: %v", entries)
	}
}

type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func TestWindowsLockContentionSerializesConcurrentSaves(t *testing.T) {
	proj := t.TempDir()
	newProject(t, proj)
	put(t, proj, "src/a.txt", "v1\n")
	save(t, proj, "-m", "v1", "--change", "start")
	put(t, proj, "src/a.txt", "from A\n")

	realGit, err := exec.LookPath("git")
	must(t, err)
	shimDir := t.TempDir()
	installToolShim(t, shimDir, "git", realGit)

	syncDir := t.TempDir()
	lockedFile := filepath.Join(syncDir, "locked")
	releaseFile := filepath.Join(syncDir, "release")

	home := t.TempDir()
	envA := append(slices.Clone(gitIdentity),
		"HOME="+home,
		"PATH="+shimDir+pathSep+os.Getenv("PATH"),
		"V2_SHIM_PAUSE_LOCK="+lockedFile,
		"V2_SHIM_PAUSE_RELEASE="+releaseFile,
	)
	envB := append(slices.Clone(gitIdentity), "HOME="+home)

	var outA, outB syncBuffer
	cmdA := exec.Command(bin, "save", "-m", "save A", "--prompt", "prompt A", "--change", "change A")
	cmdA.Dir = proj
	cmdA.Env = append(os.Environ(), withWindowsHome(envA)...)
	cmdA.Stdout, cmdA.Stderr = &outA, &outA
	must(t, cmdA.Start())

	var cmdB *exec.Cmd
	t.Cleanup(func() {
		_ = os.WriteFile(releaseFile, []byte("go"), 0o644)
		for _, c := range []*exec.Cmd{cmdA, cmdB} {
			if c != nil && c.Process != nil && c.ProcessState == nil {
				_ = c.Process.Kill()
				_ = c.Wait()
			}
		}
	})

	waitUntil(t, 10*time.Second, func() bool { return exists(lockedFile) }, func() string {
		return "first save never paused inside git:\n" + outA.String()
	})

	cmdB = exec.Command(bin, "save", "-m", "save B", "--prompt", "prompt B", "--change", "change B")
	cmdB.Dir = proj
	cmdB.Env = append(os.Environ(), withWindowsHome(envB)...)
	cmdB.Stdout, cmdB.Stderr = &outB, &outB
	must(t, cmdB.Start())

	const waitMsg = "waiting for another v2 command in this folder..."
	waitUntil(t, 5*time.Second, func() bool { return strings.Contains(outB.String(), waitMsg) }, func() string {
		return "second save did not wait on .v2/.lock:\nA:\n" + outA.String() + "\nB:\n" + outB.String()
	})

	must(t, os.WriteFile(releaseFile, []byte("go"), 0o644))
	if err := cmdA.Wait(); err != nil {
		t.Fatalf("first save failed (%v):\n%s", err, outA.String())
	}
	if err := cmdB.Wait(); err != nil {
		t.Fatalf("second save failed (%v):\n%s", err, outB.String())
	}
	if exists(filepath.Join(proj, ".git", "index.lock")) || exists(filepath.Join(proj, ".git", "v2-move")) {
		t.Fatal("stale git lock or move marker left behind")
	}
	git(t, proj, "fsck", "--full")
	if logOut := mustRun(t, proj, nil, "log"); !strings.Contains(logOut, "save A") {
		t.Fatalf("expected save A in log:\n%s", logOut)
	}
}

func waitUntil(t *testing.T, timeout time.Duration, ok func() bool, failMsg func() string) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if ok() {
			return
		}
		time.Sleep(15 * time.Millisecond)
	}
	t.Fatal(failMsg())
}

func TestWindowsSetupPassesCodexHome(t *testing.T) {
	home := t.TempDir()
	codexDir := filepath.Join(home, ".codex")
	localBin := filepath.Join(home, ".local", "bin")
	must(t, os.MkdirAll(codexDir, 0o755))
	must(t, os.MkdirAll(localBin, 0o755))

	if runtime.GOOS == "windows" {
		shimDir := t.TempDir()
		installToolShim(t, shimDir, "codex-probe", "unused")
		cmdShim := "@\"" + filepath.Join(shimDir, "codex-probe.exe") + "\" %*\r\n"
		must(t, os.WriteFile(filepath.Join(localBin, "codex.cmd"), []byte(cmdShim), 0o755))
	} else {
		installToolShim(t, localBin, "codex", "unused")
	}

	dumpFile := filepath.Join(t.TempDir(), "codex-call.txt")
	env := setupEnv(home, "V2_SHIM_DUMP="+dumpFile)
	_, _ = v2(t, t.TempDir(), env, "setup")

	if !exists(dumpFile) {
		t.Fatal("v2 setup did not invoke codex from ~/.local/bin")
	}
	if got := read(t, dumpFile); got != codexDir+"|plugin marketplace add agentnativeinc/v2" {
		t.Fatalf("codex received %q, want CODEX_HOME %q", got, codexDir)
	}
}

func TestWindowsSetupUsesClaudeDesktopsOwnCLI(t *testing.T) {
	desktop := filepath.Join(t.TempDir(), "AppData", "Roaming", "Claude Desktop", "claude-code", "2.1.358")
	must(t, os.MkdirAll(desktop, 0o755))
	installToolShim(t, desktop, "claude", "unused")
	claude := filepath.Join(desktop, "claude"+exe)
	setup := func(session string) {
		t.Helper()
		home := t.TempDir()
		must(t, os.MkdirAll(filepath.Join(home, ".claude"), 0o755))
		dumpFile := filepath.Join(t.TempDir(), "claude-call.txt")
		out := mustRun(t, t.TempDir(), setupEnv(home, "V2_SHIM_DUMP="+dumpFile, session), "setup")
		if !exists(dumpFile) {
			t.Fatalf("%s: v2 setup did not run Claude Desktop's own claude:\n%s", session, out)
		}
		if got := read(t, dumpFile); got != "|plugin install v2 --marketplace agentnativeinc/v2 --scope user" {
			t.Fatalf("%s: claude received %q", session, got)
		}
		if !strings.Contains(out, "couldn't install the v2 plugin") || !strings.Contains(out, claudePluginTip) {
			t.Fatalf("%s: expected the failed install and how to retry it:\n%s", session, out)
		}
	}

	// Claude Code's Bash tool names its claude; its PowerShell tool only gives the process ID.
	setup("CLAUDE_CODE_EXECPATH=" + claude)
	if runtime.GOOS != "windows" {
		return
	}
	release := filepath.Join(t.TempDir(), "release")
	running := exec.Command(claude)
	running.Env = append(os.Environ(), "V2_SHIM_PAUSE_LOCK="+filepath.Join(t.TempDir(), "running"), "V2_SHIM_PAUSE_RELEASE="+release)
	must(t, running.Start())
	defer func() {
		_ = os.WriteFile(release, nil, 0o644)
		_ = running.Wait()
	}()
	setup("CLAUDE_PID=" + strconv.Itoa(running.Process.Pid))
}

func TestWindowsSessionStartHookUsesOSLoginPath(t *testing.T) {
	hook, err := filepath.Abs(filepath.Join("..", "plugin", "claude", "session-start.sh"))
	must(t, err)

	shell := "sh"
	if runtime.GOOS == "windows" {
		gitPath, err := exec.LookPath("git")
		must(t, err)
		candidate := filepath.Join(filepath.Dir(filepath.Dir(gitPath)), "bin", "bash.exe")
		if exists(candidate) {
			shell = candidate
		} else {
			shell, err = exec.LookPath("bash")
			must(t, err)
		}
	}

	home := t.TempDir()
	appdata := t.TempDir()
	xdg := t.TempDir()
	proj := t.TempDir()
	baseEnv := []string{
		"HOME=" + home,
		"USERPROFILE=" + home,
		"APPDATA=" + appdata,
		"XDG_CONFIG_HOME=" + xdg,
	}

	runHook := func() string {
		t.Helper()
		cmd := exec.Command(shell, hook)
		cmd.Dir = proj
		cmd.Env = append(os.Environ(), baseEnv...)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("session-start.sh failed (%v):\n%s", err, out)
		}
		return string(out)
	}

	if out := runHook(); !strings.Contains(out, "v2: not signed in.") {
		t.Fatalf("expected sign-in notice without login.json:\n%s", out)
	}

	var loginPath string
	switch runtime.GOOS {
	case "darwin":
		loginPath = filepath.Join(home, "Library", "Application Support", "v2", "login.json")
	case "windows":
		loginPath = filepath.Join(appdata, "v2", "login.json")
	default:
		loginPath = filepath.Join(xdg, "v2", "login.json")
	}
	must(t, os.MkdirAll(filepath.Dir(loginPath), 0o755))
	must(t, os.WriteFile(loginPath, []byte(`{"server":"http://127.0.0.1:1"}`), 0o600))

	if out := runHook(); strings.Contains(out, "v2: not signed in.") {
		t.Fatalf("unexpected sign-in notice when %s exists:\n%s", loginPath, out)
	}
}
