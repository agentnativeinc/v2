package main

import (
	"os/exec"
	"strconv"
)

// Windows has no process groups to signal; taskkill /T walks the tree from cmd's process.
func killTreeOnCancel(cmd *exec.Cmd) {
	cmd.Cancel = func() error {
		if exec.Command("taskkill", "/T", "/F", "/PID", strconv.Itoa(cmd.Process.Pid)).Run() == nil {
			return nil
		}
		return cmd.Process.Kill()
	}
}
