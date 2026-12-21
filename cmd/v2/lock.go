package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
)

// lockProject acquires an exclusive advisory lock for dir so concurrent v2 init, save and restore
// processes in the same folder serialize instead of racing on .git/index.lock or .v2/ records.
// The lock lives at .v2/.lock (git-ignored by .v2/* and skipped by walk.Scan) and is released
// automatically by the OS if the process exits or is killed.
func lockProject(dir string) (func(), error) {
	v2Dir := filepath.Join(dir, ".v2")
	if fi, err := os.Lstat(v2Dir); err == nil {
		if fi.Mode()&os.ModeSymlink != 0 || !fi.IsDir() {
			return nil, fmt.Errorf("%s is not a directory", v2Dir)
		}
	} else if errors.Is(err, os.ErrNotExist) {
		if err := os.MkdirAll(v2Dir, 0o755); err != nil {
			return nil, err
		}
	} else {
		return nil, err
	}

	lockPath := filepath.Join(v2Dir, ".lock")
	if fi, err := os.Lstat(lockPath); err == nil && fi.Mode()&os.ModeSymlink != 0 {
		if err := os.Remove(lockPath); err != nil && !errors.Is(err, os.ErrNotExist) {
			return nil, err
		}
	}

	f, err := os.OpenFile(lockPath, os.O_CREATE|os.O_RDWR|syscall.O_NOFOLLOW, 0o644)
	if err != nil {
		return nil, err
	}
	for {
		err = syscall.Flock(int(f.Fd()), syscall.LOCK_EX)
		if !errors.Is(err, syscall.EINTR) {
			break
		}
	}
	if err != nil {
		_ = f.Close()
		return nil, err
	}
	return func() {
		_ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
		_ = f.Close()
	}, nil
}
