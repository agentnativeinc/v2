package e2e

import (
	"os"
	"os/exec"
	"testing"

	"golang.org/x/sys/windows"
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

// makeUnreadable opens path without sharing it: Windows' chmod can't take reading away.
func makeUnreadable(t *testing.T, path string) func() {
	t.Helper()
	p, err := windows.UTF16PtrFromString(path)
	must(t, err)
	h, err := windows.CreateFile(p, windows.GENERIC_READ, 0, nil, windows.OPEN_EXISTING, windows.FILE_ATTRIBUTE_NORMAL, 0)
	must(t, err)
	return func() { must(t, windows.CloseHandle(h)) }
}

func makeUndeletable(t *testing.T, path string) func() {
	t.Helper()
	f, err := os.Open(path)
	must(t, err)
	return func() { must(t, f.Close()) }
}
