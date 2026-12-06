package main

// The version a merge of a branch makes on main on the site. The site has no git, and every version
// needs a commit and a bundle that clone can fetch, so the pusher's computer builds it.

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/agentnativeinc/v2/internal/gitx"
)

// mergedFrom is, on main's version made by merging a branch, the number of the branch's version
// merged. It doesn't name the branch: anyone who can clone the video reads it, and branches are only
// for the people on the video. The site writes the same key.
type mergedFrom struct {
	N int `json:"n"`
}

// name says what was merged: "a branch's v3".
func (f mergedFrom) name() string {
	return "a branch's " + tagOf(f.N)
}

// readyVersion is the commit a merge of a branch's newest version makes, and the bundle that carries it.
type readyVersion struct {
	Commit string `json:"commit"`
	Bundle string `json:"bundle"`
	// Proof and ParentProof are proofOf's blobs for the merge and main's version it builds on, so the
	// site can show what the merge changes, and check it is the newest version's files and nothing else.
	Proof       string `json:"proof,omitempty"`
	ParentProof string `json:"parentProof,omitempty"`
	// Check is cli:branch's verdict on the bundle against the commit: "pending", "ok" or "bad" (Why).
	Check *readyCheck `json:"check,omitempty"`
}

// readyCheck is the site's check of a branch's merge.
type readyCheck struct {
	State string `json:"state"`
	Why   string `json:"why"`
}

// addReady sets, on a branch's versions, the newest of main's versions each one holds (Base), and on
// the newest the version a merge of it makes on main (Ready). The site merges only a version that holds
// main's newest there, head, so the merge builds on that, and isn't made when the branch lacks it.
func (b pushBuild) addReady(head siteHead, fork int, payload []pushVersion) error {
	mainTags, err := numbersUnder(b.dir, "refs/tags/")
	if err != nil {
		return err
	}
	base := fork
	for i := range payload {
		v := &payload[i]
		// Each version holds main's versions in its history, more from one version to the next.
		for _, n := range mainTags {
			if n > base && holds(b.dir, v.Commit, tagOf(n)) {
				base = n
			}
		}
		v.Base = base
	}
	newest := &payload[len(payload)-1]
	switch {
	case int(head.N) > base:
		fmt.Printf("main has a newer version on v2.video (V%d) that %s doesn't hold yet, so it can't be merged: run `v2 sync`, then save and push\n", int(head.N), b.branch)
		return nil
	case int(head.N) != base || !sameCommit(b.dir, "refs/tags/", base, head.Commit):
		return nil
	}
	repo, err := b.readyRepo()
	if err != nil {
		return err
	}
	commit, err := b.merge(repo, 0, newest.N, head.Commit, base+1)
	if err != nil {
		return err
	}
	bundle, err := fullBundle(repo, head.Commit, commit, "refs/tags/"+tagOf(base+1))
	if err != nil {
		return err
	}
	newest.Ready = &readyVersion{Commit: commit, Bundle: b.addData([]byte(bundle))}
	if newest.Ready.Proof, err = b.proofOf(repo, commit); err != nil {
		return err
	}
	newest.Ready.ParentProof, err = b.proofOf(repo, head.Commit)
	return err
}

// fullBundle is a git bundle of commit, on parent, as ref, whose pack holds every object commit adds
// whole: none is a delta against an object outside it. `git bundle create` makes a thin pack, which the
// site can't check without the objects it leaves out.
func fullBundle(repo, parent, commit, ref string) (string, error) {
	parent, err := gitx.Run(repo, "rev-parse", parent+"^{commit}")
	if err != nil {
		return "", err
	}
	parent = strings.TrimSpace(parent)
	objects, err := gitx.Run(repo, "rev-list", "--objects", commit, "^"+parent)
	if err != nil {
		return "", err
	}
	return packed(repo, parent, commit, ref, objects)
}

// snapshotBundle is a git bundle of commit, on parent, as ref, whose pack holds commit and its whole
// tree: it needs nothing of parent's but parent itself, which every folder of the video has. A branch's
// first version is sent this way, so v2.video can check that bundle without reading main's history,
// however long that history is and whatever it holds.
func snapshotBundle(repo, parent, commit, ref string) (string, error) {
	parent, err := gitx.Run(repo, "rev-parse", parent+"^{commit}")
	if err != nil {
		return "", err
	}
	tree, err := gitx.Run(repo, "rev-parse", commit+"^{tree}")
	if err != nil {
		return "", err
	}
	// -t lists the folders too; a submodule's commit lives in another repository, so it is left out.
	rows, err := gitx.Run(repo, "ls-tree", "-r", "-t", "-z", commit)
	if err != nil {
		return "", err
	}
	var objects strings.Builder
	objects.WriteString(commit + "\n" + strings.TrimSpace(tree) + "\n")
	// Each row is "<mode> <type> <object>\t<path>", as every git since 2.25 writes it.
	for row := range strings.SplitSeq(rows, "\x00") {
		meta, _, ok := strings.Cut(row, "\t")
		if fields := strings.Fields(meta); ok && len(fields) == 3 && fields[1] != "commit" {
			objects.WriteString(fields[2] + "\n")
		}
	}
	return packed(repo, strings.TrimSpace(parent), commit, ref, objects.String())
}

// packed is a bundle of commit on parent as ref, carrying these objects, one name per line, whole:
// `git bundle create` makes a thin pack, which the site can't check without the objects it leaves out.
func packed(repo, parent, commit, ref, objects string) (string, error) {
	pack, err := gitx.RunInput(repo, objects, "pack-objects", "--stdout", "-q")
	if err != nil {
		return "", err
	}
	return "# v2 git bundle\n-" + parent + "\n" + commit + " " + ref + "\n\n" + pack, nil
}

// readyRepo makes the empty repository merge builds in, borrowing this folder's objects.
func (b pushBuild) readyRepo() (string, error) {
	repo := filepath.Join(b.tmp, "ready")
	if _, err := gitx.Run(b.tmp, "init", "-q", repo); err != nil {
		return "", err
	}
	return repo, os.WriteFile(filepath.Join(repo, ".git", "objects", "info", "alternates"), []byte(filepath.Join(b.gitDir, "objects")+"\n"), 0o644)
}

// merge builds main's version n as the site makes it from a branch's versions after since, up to upTo:
// upTo's files on parent, with a commit.json that has the number n, their prompts, their change-log
// lines, and from: upTo. Like the site, it leaves out change maps, which compare each version with
// the one before it. Its author and dates are upTo's, so every push builds the same commit. It is made
// in repo, an empty repository that borrows this folder's objects, because its tag, v<n>, is one of
// this folder's own here. It returns the commit, tagged there. The versions are read at b.refs+tag.
func (b pushBuild) merge(repo string, since, upTo int, parent string, n int) (string, error) {
	merged, err := commitAt(b.dir, b.refs+tagOf(upTo))
	if err != nil {
		return "", err
	}
	merged.Version, merged.Prompts, merged.Changes = tagOf(n), nil, nil
	for i := since + 1; i <= upTo; i++ {
		info, err := commitAt(b.dir, b.refs+tagOf(i))
		if err != nil {
			return "", err
		}
		merged.Prompts = append(merged.Prompts, info.Prompts...)
		for _, c := range info.Changes {
			if c.Type == "" && c.Kind == "" && c.To == nil {
				merged.Changes = append(merged.Changes, c)
			}
		}
	}
	merged.From = &mergedFrom{N: upTo}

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
		return "", err
	}
	blob, err := hashed("blob", append(info, '\n'))
	if err != nil {
		return "", err
	}
	tip, err := gitx.Run(b.dir, "rev-parse", b.refs+tagOf(upTo)+"^{commit}")
	if err != nil {
		return "", err
	}
	tip = strings.TrimSpace(tip)
	if _, err := git("read-tree", tip); err != nil {
		return "", err
	}
	if _, err := git("update-index", "--add", "--cacheinfo", "100644,"+blob+","+commitFile); err != nil {
		return "", err
	}
	tree, err := git("write-tree")
	if err != nil {
		return "", err
	}
	raw, err := git("cat-file", "commit", tip)
	if err != nil {
		return "", err
	}
	header, _, _ := strings.Cut(raw, "\n\n")
	var who []string
	for line := range strings.SplitSeq(header, "\n") {
		if strings.HasPrefix(line, "author ") || strings.HasPrefix(line, "committer ") {
			who = append(who, line)
		}
	}
	text := fmt.Sprintf("tree %s\nparent %s\n%s\n\n%s: %s\n\n%s\n", tree, parent, strings.Join(who, "\n"), merged.Version, merged.Message, describe(merged.Changes))
	commit, err := hashed("commit", []byte(text))
	if err != nil {
		return "", err
	}
	if _, err := git("tag", merged.Version, commit); err != nil {
		return "", err
	}
	return commit, nil
}
