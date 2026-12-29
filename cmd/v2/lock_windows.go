package main

import (
	"errors"
	"os"

	"golang.org/x/sys/windows"
)

// openLock opens lockPath without following a symlink (FILE_FLAG_OPEN_REPARSE_POINT). FILE_SHARE_DELETE
// lets a failed init remove the lock file while it still holds it, as on Unix. Read and write access
// comes first, then read only for a read-only lock file; LockFileEx needs one of the two.
func openLock(lockPath string) (*os.File, error) {
	name, err := windows.UTF16PtrFromString(lockPath)
	if err != nil {
		return nil, err
	}
	open := func(access, create uint32) (windows.Handle, error) {
		return windows.CreateFile(name, access, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
			nil, create, windows.FILE_ATTRIBUTE_NORMAL|windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	}
	h, err := open(windows.GENERIC_READ|windows.GENERIC_WRITE, windows.OPEN_ALWAYS)
	if errors.Is(err, windows.ERROR_ACCESS_DENIED) {
		h, err = open(windows.GENERIC_READ, windows.OPEN_EXISTING)
	}
	if err != nil {
		return nil, &os.PathError{Op: "open", Path: lockPath, Err: err}
	}
	return os.NewFile(uintptr(h), lockPath), nil
}

// lockRange locks f's first byte, which stands for the whole file. Windows drops it when the process exits.
func lockRange(f *os.File, flags uint32) error {
	return windows.LockFileEx(windows.Handle(f.Fd()), windows.LOCKFILE_EXCLUSIVE_LOCK|flags, 0, 1, 0, new(windows.Overlapped))
}

// tryLockFile takes f's lock if no one holds it, and says whether it did.
func tryLockFile(f *os.File) (bool, error) {
	err := lockRange(f, windows.LOCKFILE_FAIL_IMMEDIATELY)
	if errors.Is(err, windows.ERROR_LOCK_VIOLATION) {
		return false, nil
	}
	return err == nil, err
}

// lockFile waits for f's lock.
func lockFile(f *os.File) error {
	return lockRange(f, 0)
}

func unlockFile(f *os.File) {
	_ = windows.UnlockFileEx(windows.Handle(f.Fd()), 0, 1, 0, new(windows.Overlapped))
}
