//go:build !windows

package store

// VolumeOf reports false: v2 checks for room before writing on Windows only.
func VolumeOf(string) (Volume, bool) { return Volume{}, false }
