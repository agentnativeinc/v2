//go:build windows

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
