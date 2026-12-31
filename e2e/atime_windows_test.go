package e2e

import (
	"os"
	"syscall"
	"testing"
)

func lastRead(t *testing.T, path string) int64 {
	t.Helper()
	fi, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	return fi.Sys().(*syscall.Win32FileAttributeData).LastAccessTime.Nanoseconds()
}
