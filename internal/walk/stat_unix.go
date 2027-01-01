//go:build !windows

package walk

import (
	"os"

	"golang.org/x/sys/unix"
)

func statKey(p string) (key, error) {
	var st unix.Stat_t
	if err := unix.Lstat(p, &st); err != nil {
		return key{}, &os.PathError{Op: "lstat", Path: p, Err: err}
	}
	return key{st.Size, st.Mtim.Nano(), st.Ctim.Nano(), st.Ino}, nil
}
