//go:build !windows

package main

// refusedHere is false: macOS and Linux hold every name git checks out.
func refusedHere(string) bool { return false }
