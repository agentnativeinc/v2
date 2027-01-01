//go:build !windows

package main

import "os"

func swapExecutable(next, exe string) error {
	return os.Rename(next, exe)
}

func removeOldExecutable() {}
