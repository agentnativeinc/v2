package main

import (
	"errors"
	"os"
	"path/filepath"
)

const oldSuffix = ".old"

// Windows won't replace or delete the running v2.exe, but it will rename it, so the old one moves
// aside first and comes back if the move in fails. It is still running now, so it stays on disk
// until removeOldExecutable finds it.
func swapExecutable(next, exe string) error {
	old := exe + oldSuffix
	_ = os.Remove(old)
	if err := os.Rename(exe, old); err != nil {
		return err
	}
	if err := os.Rename(next, exe); err != nil {
		return errors.Join(err, os.Rename(old, exe))
	}
	return nil
}

func removeOldExecutable() {
	exe, err := os.Executable()
	if err == nil {
		exe, err = filepath.EvalSymlinks(exe)
	}
	if err == nil {
		_ = os.Remove(exe + oldSuffix)
	}
}
