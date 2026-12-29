package e2e

import (
	"os"
	"syscall"
	"testing"
)

// lastRead is the file's access time, which NTFS moves on a read while it is older than the mtime
// (unless the volume turned last-access updates off, in which case the test can't see a read).
func lastRead(t *testing.T, path string) int64 {
	t.Helper()
	fi, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	return fi.Sys().(*syscall.Win32FileAttributeData).LastAccessTime.Nanoseconds()
}
