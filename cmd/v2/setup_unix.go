//go:build !windows

package main

import (
	"errors"
	"io"
	"os"
	"os/exec"
	"syscall"
)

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

// putOnPath does nothing here: the installer adds ~/.local/bin to the shell's profile.
func putOnPath(string, io.Writer) error { return nil }
