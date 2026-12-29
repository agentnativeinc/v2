//go:build !windows

package store

func fileName(rest string) string { return rest }
