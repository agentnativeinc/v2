//go:build !windows

package e2e

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"syscall"
	"testing"
)

func makeNonRegularLock(t *testing.T, lockPath string) {
	t.Helper()
	must(t, syscall.Mkfifo(lockPath, 0o644))
}

func setProcessGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
}

func interruptProcessGroup(t *testing.T, cmd *exec.Cmd) {
	t.Helper()
	must(t, syscall.Kill(-cmd.Process.Pid, syscall.SIGINT))
}

// No file on Unix refuses to be replaced in a way an ordinary user can set up everywhere, so a git
// first on PATH removes the copy v2 is about to put in its place. v2 fails at the same rename.
var holds = map[string]hold{"copy gone": func(t *testing.T, env []string, path string) ([]string, func()) {
	t.Helper()
	gitBin, err := exec.LookPath("git")
	must(t, err)
	shim := t.TempDir()
	script := "#!/bin/sh\n" + gitBin + " \"$@\"\ncode=$?\nrm -f '" + path + ".restore.v2tmp'\nexit $code\n"
	must(t, os.WriteFile(filepath.Join(shim, "git"), []byte(script), 0o755))
	return append(slices.Clone(env), "PATH="+shim+":"+os.Getenv("PATH")), func() {}
}}

func makeUnreadable(t *testing.T, path string) func() {
	t.Helper()
	if os.Geteuid() == 0 {
		t.Skip("root ignores chmod 0")
	}
	must(t, os.Chmod(path, 0))
	return func() { must(t, os.Chmod(path, 0o644)) }
}

func makeUndeletable(t *testing.T, path string) func() {
	t.Helper()
	if os.Geteuid() == 0 {
		t.Skip("root ignores a folder's mode")
	}
	must(t, os.Chmod(filepath.Dir(path), 0o555))
	return func() { must(t, os.Chmod(filepath.Dir(path), 0o755)) }
}
