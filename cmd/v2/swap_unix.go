//go:build !windows

package main

import "os"

// swapExecutable puts next in exe's place. A running binary can be renamed over in one step.
func swapExecutable(next, exe string) error {
	return os.Rename(next, exe)
}

// removeOldExecutable does nothing here: swapExecutable leaves no old binary behind.
func removeOldExecutable() {}
