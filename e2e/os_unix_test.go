//go:build !windows

package e2e

import (
	"os/exec"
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
