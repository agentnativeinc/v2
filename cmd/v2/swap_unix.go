//go:build !windows

package main

import "os"

// A running binary can be renamed over in one step.
func swapExecutable(next, exe string) error {
	return os.Rename(next, exe)
}

func removeOldExecutable() {}
