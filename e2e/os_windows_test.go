package e2e

import (
	"os"
	"os/exec"
	"testing"
)

// Windows has no POSIX FIFO; a directory exercises the same non-regular-file refusal.
func makeNonRegularLock(t *testing.T, lockPath string) {
	t.Helper()
	must(t, os.Mkdir(lockPath, 0o755))
}

func setProcessGroup(*exec.Cmd) {}

func interruptProcessGroup(t *testing.T, cmd *exec.Cmd) {
	t.Helper()
	must(t, cmd.Process.Kill())
}

// Go opens files without sharing their deletion, as most players do.
var holds = map[string]hold{
	"open": func(t *testing.T, env []string, path string) ([]string, func()) {
		t.Helper()
		f, err := os.Open(path)
		must(t, err)
		return env, func() { must(t, f.Close()) }
	},
	"read-only": func(t *testing.T, env []string, path string) ([]string, func()) {
		t.Helper()
		must(t, os.Chmod(path, 0o444))
		return env, func() { must(t, os.Chmod(path, 0o644)) }
	},
}
