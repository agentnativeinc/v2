package main

// The version a merge of someone's own versions makes on the site. The site has no git, and every
// version needs a commit and a bundle that clone can fetch, so the pusher's computer builds it.

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/agentnativeinc/v2/internal/gitx"
)

// mergedFrom is, on a version made by merging someone's own versions, who made them and the folder
// number of the one merged.
type mergedFrom struct {
	By string `json:"by"`
	N  int    `json:"n"`
	// Branch is set instead of By on a version merged from a branch in this folder.
	Branch string `json:"branch,omitempty"`
}

// readyVersion is the commit a merge of a line's newest version makes, and the bundle that carries it.
type readyVersion struct {
	Commit string `json:"commit"`
	Bundle string `json:"bundle"`
	// Proof and ParentProof are proofOf's blobs for the merge and the owner's version it builds on, so the
	// site can show what the merge changes, and check it is the newest version's files and nothing else.
	Proof       string `json:"proof,omitempty"`
	ParentProof string `json:"parentProof,omitempty"`
	// Bad is set by cli:lines when the site couldn't check the bundle against the commit.
	Bad any `json:"bad,omitempty"`
}

// bad says whether v2.video couldn't check this merge, so it can't be taken.
func (r *readyVersion) bad() bool { return r.Bad != nil && r.Bad != false }

// siteLine is someone's own versions of a video as cli:lines lists them: their username and their name
// there, the owner's version they started from, the owner's merges of them in order (the folder's
// version LineN became the owner's MainN), the owner's version the newest holds, the merge it makes, and
// the versions.
type siteLine struct {
	User     string
	By       string
	Fork     whole
	Base     whole
	Ready    *readyVersion
	Takes    []struct{ LineN, MainN whole }
	Versions []lineVersion
}

// lineVersion is one of someone's own versions, with the open comments on it.
type lineVersion struct {
	siteVersion

	Comments []siteComment
}

// addReady sets, on this folder's own versions, the newest of the owner's versions each one holds
// (Base), and on the newest, unless the owner already merged it, the owner's next version a merge of it
// makes (Ready). The site merges only a version that holds the owner's newest, so the merge builds on
// the newest the folder holds: one v2 catchup brought in, or the owner's merge of one of its own
// versions. payload is all of the folder's versions, and lines cli:lines' answer for the video.
func (b pushBuild) addReady(l login, videoID string, lines []siteLine, payload []pushVersion) error {
	newest := &payload[len(payload)-1]
	if b.fork == 0 {
		return nil
	}
	line := b.mine(lines)
	if line == nil { // the first push: the site makes the line under the name cli:whoami gives
		var who whoami
		if err := l.call("query", "cli:whoami", l.authed(map[string]any{}), &who); err != nil {
			return err
		}
		line = &siteLine{By: who.Name}
	}
	var head struct {
		N      whole
		Commit string
	}
	if err := l.call("query", "cli:head", l.authed(map[string]any{"videoId": videoID}), &head); err != nil {
		return err
	}

	repo, err := b.readyRepo()
	if err != nil {
		return err
	}
	owner, since, err := b.owners(repo, line, newest.N)
	if err != nil {
		return err
	}
	// Each own version holds the owner's versions in its history, and those the owner merged from an
	// earlier one of them. Both only grow from one version to the next.
	held := slices.Sorted(maps.Keys(owner))
	base, next := b.fork, 0
	for i := range payload {
		v := &payload[i]
		for _, t := range line.Takes {
			if int(t.LineN) < v.N {
				base = max(base, int(t.MainN))
			}
		}
		for next < len(held) && (held[next] <= base || holds(b.dir, v.Commit, owner[held[next]])) {
			base = max(base, held[next])
			next++
		}
		v.Base = base
	}
	switch {
	case newest.N == since: // the owner already merged it
		return nil
	case int(head.N) > base:
		fmt.Printf("this video has a newer version on v2.video (V%d) that yours don't hold yet: run `v2 catchup` so the owner can merge them, then save and push\n", int(head.N))
		return nil
	}
	parent, ok := owner[base]
	// The owner's folder can fetch the merge only when its parent is the site's.
	if !ok || int(head.N) != base || head.Commit != "" && head.Commit != parent {
		return nil
	}
	commit, err := b.merge(repo, since, newest.N, parent, base+1, mergedFrom{By: line.By})
	if err != nil {
		return err
	}
	bundle, err := gitx.Run(repo, "bundle", "create", "-", "refs/tags/"+tagOf(base+1), "^"+parent)
	if err != nil {
		return err
	}
	newest.Ready = &readyVersion{Commit: commit, Bundle: b.addData([]byte(bundle))}
	if newest.Ready.Proof, err = b.proofOf(repo, commit); err != nil {
		return err
	}
	newest.Ready.ParentProof, err = b.proofOf(repo, parent)
	return err
}

// readyRepo makes the empty repository merge builds in, borrowing this folder's objects.
func (b pushBuild) readyRepo() (string, error) {
	repo := filepath.Join(b.tmp, "ready")
	if _, err := gitx.Run(b.tmp, "init", "-q", repo); err != nil {
		return "", err
	}
	return repo, os.WriteFile(filepath.Join(repo, ".git", "objects", "info", "alternates"), []byte(filepath.Join(b.gitDir, "objects")+"\n"), 0o644)
}

// owners is the owner's versions this folder can build on, by number: the one it started from and those
// v2 catchup brought in (all under mainRefs), and the owner's merges of its own versions up to upTo, each rebuilt the way the
// push before built it, since the same inputs make the same commit. since is the version of the last of
// those merges, whose prompts the next one leaves out, or 0.
func (b pushBuild) owners(repo string, line *siteLine, upTo int) (map[int]string, int, error) {
	owner := map[int]string{}
	refs, err := gitx.Run(b.dir, "for-each-ref", "--format=%(refname:lstrip=3) %(objectname)", mainRefs)
	if err != nil {
		return nil, 0, err
	}
	for ref := range strings.Lines(refs) {
		tag, commit, _ := strings.Cut(strings.TrimSpace(ref), " ")
		if m := versionTag.FindStringSubmatch(tag); m != nil {
			n, _ := strconv.Atoi(m[1])
			owner[n] = commit
		}
	}
	since := 0
	for _, t := range line.Takes {
		if int(t.LineN) > upTo {
			break
		}
		// A merge after one of the owner's own versions builds on that version, which only v2 catchup
		// brings into this folder.
		if parent, ok := owner[int(t.MainN)-1]; ok && owner[int(t.MainN)] == "" {
			if owner[int(t.MainN)], err = b.merge(repo, since, int(t.LineN), parent, int(t.MainN), mergedFrom{By: line.By}); err != nil {
				return nil, 0, err
			}
		}
		since = int(t.LineN)
	}
	return owner, since, nil
}

// mine is the line in lines that holds this folder's versions, nil before its first push.
func (b pushBuild) mine(lines []siteLine) *siteLine {
	for i, line := range lines {
		if len(line.Versions) == 0 {
			continue
		}
		v := line.Versions[0]
		here, err := gitx.Run(b.dir, "rev-parse", "-q", "--verify", tagOf(int(v.N))+"^{commit}")
		if err == nil && strings.TrimSpace(here) == v.Commit {
			return &lines[i]
		}
	}
	return nil
}

// merge builds the owner's version n as the site makes it from this folder's versions after since, up
// to upTo: upTo's files on parent, with a commit.json that has the number n, their prompts, their
// change-log lines, and from, whose N it sets. Like the site, it leaves out change maps, which compare each version with
// the one before it. Its author and dates are upTo's, so every push builds the same commit. It is made
// in repo, an empty repository that borrows this folder's objects, because its tag, v<n>, is one of
// this folder's own here. It returns the commit, tagged there. The versions are read at b.refs+tag.
func (b pushBuild) merge(repo string, since, upTo int, parent string, n int, from mergedFrom) (string, error) {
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
	from.N = upTo
	merged.From = &from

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
