//go:build !windows

package main

import (
	"errors"
	"os"
	"syscall"
)

// openLock opens lockPath without following a symlink. O_NONBLOCK keeps it from hanging on a FIFO
// swapped in after Lstat. O_RDWR comes first (flock over NFS needs it), then O_RDONLY for a 0444 lock
// file on a local disk.
func openLock(lockPath string) (*os.File, error) {
	f, err := os.OpenFile(lockPath, os.O_CREATE|os.O_RDWR|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0o644)
	if errors.Is(err, os.ErrPermission) {
		f, err = os.OpenFile(lockPath, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0o644)
	}
	return f, err
}

// tryLockFile takes f's lock if no one holds it, and says whether it did.
func tryLockFile(f *os.File) (bool, error) {
	err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
	if errors.Is(err, syscall.EWOULDBLOCK) || errors.Is(err, syscall.EINTR) {
		return false, nil
	}
	return err == nil, err
}

// lockFile waits for f's lock.
func lockFile(f *os.File) error {
	for {
		err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX)
		if !errors.Is(err, syscall.EINTR) {
			return err
		}
	}
}

func unlockFile(f *os.File) {
	_ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
}
