//go:build !windows

package e2e

import (
	"testing"

	"golang.org/x/sys/unix"
)

// lastRead is the file's access time, which the disk moves on a read while it is older than the mtime.
func lastRead(t *testing.T, path string) int64 {
	t.Helper()
	var st unix.Stat_t
	if err := unix.Stat(path, &st); err != nil {
		t.Fatal(err)
	}
	return st.Atim.Nano()
}
