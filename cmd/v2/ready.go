package main

// The version a merge of someone's own versions makes on the site. The site has no git, and every
// version needs a commit and a bundle that clone can fetch, so the pusher's computer builds it.

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/agentnativeinc/v2/internal/gitx"
)

// mergedFrom is, on a version made by merging someone's own versions, who made them and the folder
// number of the one merged.
type mergedFrom struct {
	By string `json:"by"`
	N  int    `json:"n"`
}

// readyVersion is the commit a merge of a line's newest version makes, and the bundle that carries it.
type readyVersion struct {
	Commit string `json:"commit"`
	Bundle string `json:"bundle"`
}

// addReady sets newest's Ready when it is one of this folder's own versions. versions are all of them.
func (b pushBuild) addReady(l login, newest *pushVersion, versions []string) error {
	if b.fork == 0 || newest.N <= b.fork {
		return nil
	}
	var who whoami
	if err := l.call("query", "cli:whoami", l.authed(map[string]any{}), &who); err != nil {
		return err
	}
	ready, err := b.ready(versions, who.Name)
	if err != nil {
		return err
	}
	newest.Ready = &ready
	return nil
}

// ready builds the owner's next version as a merge of this folder's own versions would make it: the
// newest one's files, on the owner's version the line started from, with a commit.json that has the
// owner's next number, every own version's prompts and changes, and from. Its author and dates are
// the newest version's, so every push builds the same commit. It is made in an empty repository that
// borrows this folder's objects, because its tag, v<fork+1>, is one of this folder's own here. The
// newest of versions must be an own version.
func (b pushBuild) ready(versions []string, by string) (readyVersion, error) {
	var own []string
	for _, v := range versions {
		if n, _ := strconv.Atoi(strings.TrimPrefix(v, "v")); n > b.fork {
			own = append(own, v)
		}
	}
	newest := own[len(own)-1]
	merged, err := commitAt(b.dir, newest)
	if err != nil {
		return readyVersion{}, err
	}
	merged.Version, merged.Prompts, merged.Changes = tagOf(b.fork+1), nil, nil
	for _, v := range own {
		info, err := commitAt(b.dir, v)
		if err != nil {
			return readyVersion{}, err
		}
		merged.Prompts = append(merged.Prompts, info.Prompts...)
		merged.Changes = append(merged.Changes, info.Changes...)
	}
	n, _ := strconv.Atoi(strings.TrimPrefix(newest, "v"))
	merged.From = &mergedFrom{By: by, N: n}

	repo := filepath.Join(b.tmp, "ready")
	if _, err := gitx.Run(b.tmp, "init", "-q", repo); err != nil {
		return readyVersion{}, err
	}
	if err := os.WriteFile(filepath.Join(repo, ".git", "objects", "info", "alternates"), []byte(filepath.Join(b.gitDir, "objects")+"\n"), 0o644); err != nil {
		return readyVersion{}, err
	}
	git := func(args ...string) (string, error) {
		out, err := gitx.Run(repo, args...)
		return strings.TrimSpace(out), err
	}
	// hashed writes data to a file and stores it in the repository as a kind object.
	hashed := func(kind string, data []byte) (string, error) {
		file := filepath.Join(b.tmp, "ready-"+kind)
		if err := os.WriteFile(file, data, 0o644); err != nil {
			return "", err
		}
		return git("hash-object", "-t", kind, "-w", "--no-filters", file)
	}

	info, err := json.MarshalIndent(merged, "", "  ")
	if err != nil {
		return readyVersion{}, err
	}
	blob, err := hashed("blob", append(info, '\n'))
	if err != nil {
		return readyVersion{}, err
	}
	from, err := gitx.Run(b.dir, "rev-parse", newest+"^{commit}")
	if err != nil {
		return readyVersion{}, err
	}
	base, err := gitx.Run(b.dir, "rev-parse", tagOf(b.fork)+"^{commit}")
	if err != nil {
		return readyVersion{}, err
	}
	from, base = strings.TrimSpace(from), strings.TrimSpace(base)
	if _, err := git("read-tree", from); err != nil {
		return readyVersion{}, err
	}
	if _, err := git("update-index", "--add", "--cacheinfo", "100644,"+blob+","+commitFile); err != nil {
		return readyVersion{}, err
	}
	tree, err := git("write-tree")
	if err != nil {
		return readyVersion{}, err
	}
	raw, err := git("cat-file", "commit", from)
	if err != nil {
		return readyVersion{}, err
	}
	header, _, _ := strings.Cut(raw, "\n\n")
	var who []string
	for line := range strings.SplitSeq(header, "\n") {
		if strings.HasPrefix(line, "author ") || strings.HasPrefix(line, "committer ") {
			who = append(who, line)
		}
	}
	text := fmt.Sprintf("tree %s\nparent %s\n%s\n\n%s: %s\n\n%s\n", tree, base, strings.Join(who, "\n"), merged.Version, merged.Message, describe(merged.Changes))
	commit, err := hashed("commit", []byte(text))
	if err != nil {
		return readyVersion{}, err
	}
	if _, err := git("tag", merged.Version, commit); err != nil {
		return readyVersion{}, err
	}
	bundle, err := gitx.Run(repo, "bundle", "create", "-", "refs/tags/"+merged.Version, "^"+base)
	if err != nil {
		return readyVersion{}, err
	}
	return readyVersion{Commit: commit, Bundle: b.addData([]byte(bundle))}, nil
}
