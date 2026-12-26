package main

// Keeping an older v2 off a branch. An older v2 knows nothing about branches: in a folder on one, its
// save tags the branch's work as main's next version, and its restore puts main's files on the branch
// and saves that as main's next version. Both end in a git commit, so git's own pre-commit hook stops
// them, in a folder git runs from the hooks v2 wrote. It holds offline, and whichever v2 binary is run.

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/agentnativeinc/v2/internal/gitx"
)

// branchHookMark is on the second line of the hook v2 writes, so v2 knows its own and leaves anyone
// else's alone.
const branchHookMark = "# written by v2, so an older v2 can't save a branch's work as one of main's versions"

// branchHook refuses a commit while the folder is on a branch, unless v2 itself is the one running
// git. It matches currentBranch: a folder whose first branch git never named main is on main.
var branchHook = strings.Join([]string{
	"#!/bin/sh",
	branchHookMark,
	"# v2 writes it again, so changes to it are lost.",
	`[ -n "$` + gitx.OwnVar + `" ] && exit 0`,
	"on=$(git symbolic-ref -q --short HEAD) || exit 0",
	`[ "$on" = main ] && exit 0`,
	"git show-ref -q --verify refs/heads/main || exit 0",
	`echo "nothing saved: this folder is on the branch $on, and the v2 that ran is too old to save a branch: its work would have become one of main's versions instead." >&2`,
	"echo 'Run `v2 update`, then run it again.' >&2",
	"exit 1",
	"",
}, "\n")

// guardBranches writes the pre-commit hook into the folder, and refuses the branch command when git
// would run something else instead of it: a branch nothing guards is a branch an older v2 can take
// into main.
func guardBranches(dir string) error {
	if set := gitx.Config(dir, "core.hooksPath"); set != "" {
		return fmt.Errorf("branches need git to run this folder's own hooks, and git's settings here send it to %s instead (core.hooksPath). Unset that setting, then run the command again", set)
	}
	hooks, err := gitPath(dir, "hooks")
	if err != nil {
		return err
	}
	path := filepath.Join(hooks, "pre-commit")
	b, err := os.ReadFile(path)
	switch {
	case err == nil && strings.Contains(string(b), branchHookMark):
	case err == nil:
		return fmt.Errorf("branches need git's %s, and it already holds something else. Move it somewhere else, then run the command again", path)
	case !os.IsNotExist(err):
		return err
	}
	if err := os.MkdirAll(hooks, 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(path, []byte(branchHook), 0o755); err != nil {
		return err
	}
	// WriteFile leaves the mode of a file that was already there, and git skips a hook it can't run.
	return os.Chmod(path, 0o755)
}
