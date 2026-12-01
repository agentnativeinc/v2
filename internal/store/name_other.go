//go:build !windows

package store

// fileName is an object's file name in the store: the rest of its key, as is.
func fileName(rest string) string { return rest }
