package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/agentnativeinc/v2/internal/walk"
)

const (
	lockRelPath    = ".v2/.lock"
	lockIgnoreLine = "/.v2/.lock"
)

// lockProject serializes mutating commands in dir. The OS drops the lock if the process dies.
func lockProject(dir string) (func(), error) {
	v2Dir := filepath.Join(dir, ".v2")
	lockPath := filepath.Join(dir, lockRelPath)

	for {
		f, err := openLockFile(v2Dir, lockPath)
		if err != nil {
			return nil, err
		}
		unlock := func() {
			unlockFile(f)
			_ = f.Close()
		}
		if err := lockExclusive(f); err != nil {
			_ = f.Close()
			return nil, err
		}
		if !sameLockInode(f, lockPath) {
			unlock()
			continue
		}
		return unlock, nil
	}
}

// lockGitProject takes the project lock and ensures pre-v0.12 repos exclude .v2/.lock from git.
func lockGitProject(dir string) (func(), error) {
	unlock, err := lockProject(dir)
	if err != nil {
		return nil, err
	}
	if err := excludeLock(dir, false); err != nil {
		unlock()
		return nil, err
	}
	return unlock, nil
}

func openLockFile(v2Dir, lockPath string) (*os.File, error) {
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

	if fi, err := os.Lstat(lockPath); err == nil {
		if fi.Mode()&os.ModeSymlink != 0 {
			if err := os.Remove(lockPath); err != nil && !errors.Is(err, os.ErrNotExist) {
				return nil, err
			}
		} else if !fi.Mode().IsRegular() {
			return nil, fmt.Errorf("%s is not a regular file", lockPath)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}

	f, err := openLock(lockPath)
	if err != nil {
		return nil, err
	}
	if fi, err := f.Stat(); err != nil || !fi.Mode().IsRegular() {
		_ = f.Close()
		if err != nil {
			return nil, err
		}
		return nil, fmt.Errorf("%s is not a regular file", lockPath)
	}
	return f, nil
}

func lockExclusive(f *os.File) error {
	if locked, err := tryLockFile(f); locked || err != nil {
		return err
	}
	fmt.Fprintln(os.Stderr, "waiting for another v2 command in this folder...")
	return lockFile(f)
}

func sameLockInode(f *os.File, lockPath string) bool {
	fdInfo, err := f.Stat()
	if err != nil {
		return false
	}
	pathInfo, err := os.Lstat(lockPath)
	return err == nil && os.SameFile(fdInfo, pathInfo)
}

func gitignoreCoversV2(dir string) bool {
	b, err := os.ReadFile(filepath.Join(dir, ".gitignore"))
	if err != nil {
		return false
	}
	for line := range strings.SplitSeq(strings.TrimRight(string(b), "\n"), "\n") {
		if line == ".v2/*" || line == "/.v2/*" || line == lockIgnoreLine || line == lockRelPath {
			return true
		}
	}
	return false
}

// excludeLock keeps .v2/.lock out of git status even in repos whose .gitignore predates .v2/*.
func excludeLock(dir string, force bool) error {
	if !force && gitignoreCoversV2(dir) {
		return nil
	}
	if _, err := os.Lstat(filepath.Join(dir, ".git")); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	exclude, err := gitInfoExclude(dir)
	if err != nil {
		return err
	}
	b, err := os.ReadFile(exclude)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	inBlock := false
	for line := range strings.SplitSeq(strings.TrimRight(string(b), "\n"), "\n") {
		switch {
		case line == blockStart || line == restoreBlockStart:
			inBlock = true
		case line == blockEnd || line == restoreBlockEnd:
			inBlock = false
		case !inBlock && (line == lockIgnoreLine || line == lockRelPath):
			return nil
		}
	}
	if err := os.MkdirAll(filepath.Dir(exclude), 0o755); err != nil {
		return err
	}
	content := string(b)
	if len(content) > 0 && !strings.HasSuffix(content, "\n") {
		content += "\n"
	}
	return walk.WriteFile(exclude, []byte(content+lockIgnoreLine+"\n"))
}
