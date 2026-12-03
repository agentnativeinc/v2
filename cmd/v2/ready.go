package main

// The version a merge of someone's own versions makes on the site. The site has no git, and every
// version needs a commit and a bundle that clone can fetch, so the pusher's computer builds it.

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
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

// siteLine is someone's own versions of a video as cli:lines lists them: their name there, the owner's
// merges of them in order (the folder's version LineN became the owner's MainN), and the versions.
type siteLine struct {
	By    string
	Takes []struct{ LineN, MainN whole }
	// Versions are only matched against this folder's, to find its line.
	Versions []struct {
		N      whole
		Commit string
	}
}

// addReady sets, on this folder's own versions, the newest of the owner's versions each one holds
// (Base), and on the newest, unless the owner already merged it, the owner's next version a merge of it
// makes (Ready). The site merges only a version that holds the owner's newest, so after the owner
// merges one of this folder's versions, the later ones hold that merge and the next merge builds on
// it. payload is all of the folder's versions.
func (b pushBuild) addReady(l login, videoID string, payload []pushVersion) error {
	newest := &payload[len(payload)-1]
	if b.fork == 0 || newest.N <= b.fork {
		return nil
	}
	var lines []siteLine
	if err := l.call("query", "cli:lines", l.authed(map[string]any{"videoId": videoID}), &lines); err != nil {
		return err
	}
	line := b.mine(lines)
	if line == nil { // the first push: the site makes the line under the name cli:whoami gives
		var who whoami
		if err := l.call("query", "cli:whoami", l.authed(map[string]any{}), &who); err != nil {
			return err
		}
		line = &siteLine{By: who.Name}
	}

	repo := filepath.Join(b.tmp, "ready")
	if _, err := gitx.Run(b.tmp, "init", "-q", repo); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(repo, ".git", "objects", "info", "alternates"), []byte(filepath.Join(b.gitDir, "objects")+"\n"), 0o644); err != nil {
		return err
	}
	parent, err := gitx.Run(b.dir, "rev-parse", tagOf(b.fork)+"^{commit}")
	if err != nil {
		return err
	}
	parent = strings.TrimSpace(parent)
	// Each merge is rebuilt the way the push before it built it; its commit is the next one's parent.
	since, main := b.fork, b.fork
	for _, t := range line.Takes {
		// A merge after one of the owner's own versions builds on that version, which this folder
		// doesn't have; one of a version this folder lacks can't be rebuilt here.
		if int(t.MainN) != main+1 || int(t.LineN) > newest.N {
			break
		}
		if parent, err = b.merge(repo, since, int(t.LineN), parent, int(t.MainN), line.By); err != nil {
			return err
		}
		since, main = int(t.LineN), int(t.MainN)
	}
	for i := range payload {
		if payload[i].N > since {
			payload[i].Base = main
		}
	}
	if newest.N == since {
		return nil
	}
	if main > b.fork {
		var head struct {
			N      whole
			Commit string
		}
		if err := l.call("query", "cli:head", l.authed(map[string]any{"videoId": videoID}), &head); err != nil {
			return err
		}
		// A merge the site holds as another commit can't be built on: the owner's folder couldn't fetch it.
		if int(head.N) == main && head.Commit != parent {
			return nil
		}
	}
	commit, err := b.merge(repo, since, newest.N, parent, main+1, line.By)
	if err != nil {
		return err
	}
	bundle, err := gitx.Run(repo, "bundle", "create", "-", "refs/tags/"+tagOf(main+1), "^"+parent)
	if err != nil {
		return err
	}
	newest.Ready = &readyVersion{Commit: commit, Bundle: b.addData([]byte(bundle))}
	return nil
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
// change-log lines, and from. Like the site, it leaves out change maps, which compare each version with
// the one before it. Its author and dates are upTo's, so every push builds the same commit. It is made
// in repo, an empty repository that borrows this folder's objects, because its tag, v<n>, is one of
// this folder's own here. It returns the commit, tagged there.
func (b pushBuild) merge(repo string, since, upTo int, parent string, n int, by string) (string, error) {
	merged, err := commitAt(b.dir, tagOf(upTo))
	if err != nil {
		return "", err
	}
	merged.Version, merged.Prompts, merged.Changes = tagOf(n), nil, nil
	for i := since + 1; i <= upTo; i++ {
		info, err := commitAt(b.dir, tagOf(i))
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
	merged.From = &mergedFrom{By: by, N: upTo}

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
	from, err := gitx.Run(b.dir, "rev-parse", tagOf(upTo)+"^{commit}")
	if err != nil {
		return "", err
	}
	from = strings.TrimSpace(from)
	if _, err := git("read-tree", from); err != nil {
		return "", err
	}
	if _, err := git("update-index", "--add", "--cacheinfo", "100644,"+blob+","+commitFile); err != nil {
		return "", err
	}
	tree, err := git("write-tree")
	if err != nil {
		return "", err
	}
	raw, err := git("cat-file", "commit", from)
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
