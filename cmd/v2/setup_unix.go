//go:build !windows

package main

import (
	"errors"
	"os"
	"os/exec"
	"syscall"
)

// killTreeOnCancel makes canceling cmd stop it and every process it started.
func killTreeOnCancel(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		err := syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		if errors.Is(err, syscall.ESRCH) {
			return os.ErrProcessDone
		}
		return err
	}
}
