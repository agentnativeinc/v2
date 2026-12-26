package main

// What a push sends: each version's payload, and every blob the payloads name.

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/agentnativeinc/v2/internal/gitx"
	"github.com/agentnativeinc/v2/internal/media"
	"github.com/agentnativeinc/v2/internal/store"
)

type pushFile struct {
	Path   string `json:"path"`
	Sha256 string `json:"sha256"`
	Size   int64  `json:"size"`
	Source string `json:"source"`
	// ID is, on a branch's version, a text file's git object, which the site matches with the version's
	// tree before it shows the file.
	ID string `json:"id,omitempty"`
}

type pushVersion struct {
	N        int        `json:"n"`
	Commit   string     `json:"commit"`
	Parents  []string   `json:"parents,omitempty"`
	Bundle   string     `json:"bundle"`
	Title    string     `json:"title"`
	Prompts  []string   `json:"prompts"`
	Model    string     `json:"model,omitempty"`
	SavedAt  string     `json:"savedAt"`
	Readme   string     `json:"readme"`
	Files    []pushFile `json:"files"`
	Changes  []change   `json:"changes"`
	Assemble string     `json:"assemble"`
	Render   string     `json:"render,omitempty"`
	Poster   string     `json:"poster,omitempty"`
	Preview  string     `json:"preview,omitempty"`
	Duration float64    `json:"duration,omitempty"`
	Width    int        `json:"width,omitempty"`
	Height   int        `json:"height,omitempty"`
	FPS      float64    `json:"fps,omitempty"`
	// Base is, for a branch's version, the newest of main's versions it holds. N is then the branch's
	// own number, from 1.
	Base int `json:"base,omitempty"`
	// Ready is, on a branch's newest version, main's version a merge of it makes.
	Ready *readyVersion `json:"ready,omitempty"`
	// Proof is, on a branch's versions, the blob of proofOf: what the site checks the version's files
	// with, since it runs no git.
	Proof string `json:"proof,omitempty"`
}

// blobSource is where a blob's bytes are: a file on disk (store objects, posters) or git output (bundles).
type blobSource struct {
	path string
	data []byte
	size int64
}

// pushBuild gathers what a push sends: the versions under refs, of branch (empty for main).
type pushBuild struct {
	dir, objects, tmp, gitDir string
	branch                    string
	refs                      string
	blobs                     map[string]blobSource
	noCopy                    map[string]bool     // why a 1080p copy wasn't made, once said
	code                      map[string]pushFile // by git object, since most text files repeat across versions
	stored                    map[int]string      // the versions v2.video already has, number -> commit (findStored)
}

// siteHead is a branch's newest version on v2.video as cli:head answers, or main's without a branch.
type siteHead struct {
	N        whole
	Commit   string
	By       string
	MergedAs whole
	Role     string // the person's, with main's only
}

// askHead is cli:head's answer for branch, or for main when branch is "main". ok is false when the site
// has no such branch yet.
func askHead(ctx context.Context, l login, videoID, branch string) (siteHead, bool, error) {
	args := map[string]any{"videoId": videoID}
	if branch != "main" {
		args["branch"] = branch
	}
	var head *siteHead
	if err := l.callCtx(ctx, "query", "cli:head", l.authed(args), &head); err != nil || head == nil {
		return siteHead{}, false, err
	}
	return *head, true, nil
}

// findStored notes the versions v2.video already has, so their media isn't needed again: the site keeps
// a stored version as it is, and may have deleted the videos of a branch's versions once it was merged,
// which a folder switched to it since never got. They are every version up to head, the site's newest
// of the branch, when that is this folder's own. A site that didn't answer cli:head (head.Commit empty)
// has none noted, and the push sends every version's media.
func (b pushBuild) findStored(head siteHead, versions []string) error {
	if head.Commit == "" || !sameCommit(b.dir, b.refs, int(head.N), head.Commit) {
		return nil
	}
	for _, v := range versions {
		if n, _ := strconv.Atoi(strings.TrimPrefix(v, "v")); n <= int(head.N) {
			commit, err := gitx.Run(b.dir, "rev-parse", b.refs+v+"^{commit}")
			if err != nil {
				return err
			}
			b.stored[n] = strings.TrimSpace(commit)
		}
	}
	return nil
}

func (b pushBuild) addFile(sum, path string) error {
	fi, err := os.Stat(path)
	if err != nil {
		return err
	}
	b.blobs[sum] = blobSource{path: path, size: fi.Size()}
	return nil
}

func (b pushBuild) addData(data []byte) string {
	sum := store.Sum(data)
	b.blobs[sum] = blobSource{data: data, size: int64(len(data))}
	return sum
}

// bundle is version n's git bundle, commit under ref: it packs what the previous version's bundle
// didn't carry, prev being that version (main's version a branch starts from, for its first). A
// branch version's is a whole pack, so the site can check what it holds (fullBundle), and its first
// version's carries its whole tree (snapshotBundle), so that check reads nothing of main's history.
// Main's stays as release binaries send it.
func (b pushBuild) bundle(n int, ref, prev, commit string) (string, error) {
	switch {
	case b.branch != "" && n == 1:
		return snapshotBundle(b.dir, prev, commit, ref)
	case b.branch != "":
		return fullBundle(b.dir, prev, commit, ref)
	}
	args := []string{"bundle", "create", "-", ref}
	if prev != "" {
		args = append(args, "^"+prev)
	}
	return gitx.Run(b.dir, args...)
}

// version builds v's payload: its saved details, media, code, git bundle and, when it has a
// render, the render's shape, poster and, for a big render, a 1080p copy.
func (b pushBuild) version(v, prev string) (pushVersion, error) {
	n, _ := strconv.Atoi(strings.TrimPrefix(v, "v"))
	ref := b.refs + v
	info, err := commitAt(b.dir, ref)
	if err != nil {
		return pushVersion{}, err
	}
	assets, err := savedAssetsAt(b.dir, ref)
	if err != nil {
		return pushVersion{}, err
	}
	commit, err := gitx.Run(b.dir, "rev-parse", ref+"^{commit}")
	if err != nil {
		return pushVersion{}, err
	}
	entries, err := lsTree(b.dir, ref)
	if err != nil {
		return pushVersion{}, err
	}
	readme, err := readmeIn(b.dir, entries)
	if err != nil {
		return pushVersion{}, err
	}
	commit = strings.TrimSpace(commit)
	// A version the site has needs none of its media, nor on main its bundle: the site keeps it as it is,
	// and a bundle rebuilt after git repacks the folder has new bytes. A branch's version still sends its
	// bundle, which the site checks again when the last check failed.
	stored := b.stored[n] == commit
	bundle := ""
	if !stored || b.branch != "" {
		data, err := b.bundle(n, ref, prev, commit)
		if err != nil {
			return pushVersion{}, err
		}
		bundle = b.addData([]byte(data))
	}
	pv := pushVersion{
		N: n, Commit: commit, Bundle: bundle, Title: info.Message,
		Prompts: info.Prompts, Model: info.Model, SavedAt: info.SavedAt, Readme: readme,
		Changes: info.Changes, Assemble: info.Assemble, Render: info.Render, Files: []pushFile{},
	}
	// Main's version says what it was saved on, so v2.video refuses one saved on top of a branch's work.
	if b.branch == "" {
		line, err := gitx.Run(b.dir, "rev-list", "--parents", "-n", "1", ref)
		if err != nil {
			return pushVersion{}, err
		}
		pv.Parents = strings.Fields(line)[1:]
	} else {
		if pv.Proof, err = b.proofOf(b.dir, ref); err != nil {
			return pushVersion{}, err
		}
	}
	if pv.Prompts == nil {
		pv.Prompts = []string{}
	}
	if pv.Changes == nil {
		pv.Changes = []change{}
	}
	for path, a := range assets {
		pv.Files = append(pv.Files, pushFile{Path: path, Sha256: a.Sha256, Size: a.Size, Source: a.Source})
		if stored {
			continue
		}
		if !store.Has(b.objects, a.Sha256) {
			return pushVersion{}, fmt.Errorf("%s: %s is missing from .v2/objects", v, path)
		}
		if err := b.addFile(a.Sha256, store.Path(b.objects, a.Sha256)); err != nil {
			return pushVersion{}, err
		}
	}
	// Code still goes for every version: the site adds it to versions pushed before v2 sent code.
	if err := b.addCode(v, entries, assets, &pv); err != nil {
		return pushVersion{}, err
	}
	if r, ok := assets[info.Render]; ok && !stored {
		if err := b.addRender(r, &pv); err != nil {
			return pushVersion{}, err
		}
	}
	return pv, nil
}

// readmeIn is the README.md in a version's tree, or "" when it has none.
func readmeIn(dir string, entries []treeEntry) (string, error) {
	for _, e := range entries {
		if e.path == "README.md" {
			return gitx.Run(dir, "cat-file", "blob", e.object)
		}
	}
	return "", nil
}

// addRender adds the render's shape, its poster and, for a big render, a 1080p copy.
func (b pushBuild) addRender(r asset, pv *pushVersion) error {
	src := store.Path(b.objects, r.Sha256)
	p := media.Probe(src)
	pv.Duration, pv.Width, pv.Height, pv.FPS = p.Duration, p.Width, p.Height, p.FPS
	if jpg := media.Poster(src, p.Duration/2, 1280); jpg != nil {
		pv.Poster = store.Sum(jpg)
		path := filepath.Join(b.tmp, pv.Poster+".jpg")
		if err := os.WriteFile(path, jpg, 0o644); err != nil {
			return err
		}
		if err := b.addFile(pv.Poster, path); err != nil {
			return err
		}
	}
	// The site plays the original; only a big one also gets a 1080p copy for slower connections.
	if min(p.Width, p.Height) > 1080 || p.Duration > 0 && float64(r.Size)*8/p.Duration > 8e6 {
		sum, err := b.addPreview(src, r.Sha256)
		if err != nil {
			// Every version fails the same way on a machine that can't encode, so each reason shows once.
			if !b.noCopy[err.Error()] {
				b.noCopy[err.Error()] = true
				fmt.Fprintf(os.Stderr, "warning: no 1080p copy for slower connections, so the site plays the full-size render: %v\n", err)
			}
			return nil
		}
		pv.Preview = sum
	}
	return nil
}

// addPreview makes the render's 1080p copy, kept in .git so the next push reuses it, and returns its sha256.
func (b pushBuild) addPreview(src, sum string) (string, error) {
	mp4 := filepath.Join(b.gitDir, "v2-1080p", sum+".mp4")
	if err := media.Copy1080(src, mp4, len(b.noCopy) == 0); err != nil {
		return "", err
	}
	preview, err := store.Hash(mp4)
	if err != nil {
		return "", err
	}
	return preview, b.addFile(preview, mp4)
}

// maxCodeFiles keeps a repo with a committed vendor folder from breaking its video page, which reads
// every listed file. All the code is still in the version's bundle, and every file that can run commands
// goes up whatever the count, so the review can show it.
const maxCodeFiles = 1000

// addCode sends version v's git-tracked files as readable files, because the site can't open a bundle.
// .v2/ is v2's own bookkeeping, but for its config, whose render command an agent runs. A symlink goes as
// the path it points to, with source "symlink", so the site can show it.
func (b pushBuild) addCode(v string, entries []treeEntry, assets map[string]asset, pv *pushVersion) error {
	sent := 0
	for _, e := range entries {
		link := e.mode == "120000"
		if !link && !strings.HasPrefix(e.mode, "100") || strings.HasPrefix(e.path, ".v2/") && e.path != configFile {
			continue
		}
		if _, isAsset := assets[e.path]; isAsset {
			continue
		}
		if !link && runsHow(e.path) == "" {
			if sent == maxCodeFiles {
				fmt.Printf("%s has over %d text files; the site shows the first %d, and every file that can run commands\n", v, maxCodeFiles, maxCodeFiles)
			}
			if sent++; sent > maxCodeFiles {
				continue
			}
		}
		f, seen := b.code[e.mode+e.object]
		if !seen {
			data, err := gitx.Run(b.dir, "cat-file", "blob", e.object)
			if err != nil {
				return err
			}
			f = pushFile{Sha256: b.addData([]byte(data)), Size: int64(len(data)), Source: "code"}
			if link {
				f.Source = "symlink"
			}
			if b.branch != "" {
				f.ID = e.object
			}
			b.code[e.mode+e.object] = f
		}
		f.Path = e.path
		pv.Files = append(pv.Files, f)
	}
	return nil
}

// proof is what v2.video checks a version with, since it runs no git: the commit as git stores it, every
// file in its tree as {mode, git object, path}, and the text of the files the site reads (.v2's records and
// where each symlink points). The site hashes them the way git does, so they must match the commit.
type proof struct {
	Commit string            `json:"commit"`
	Tree   [][3]string       `json:"tree"`
	Files  map[string]string `json:"files"`
}

// proofOf adds the proof of commit rev in the repository at dir, and returns its blob.
func (b pushBuild) proofOf(dir, rev string) (string, error) {
	raw, err := gitx.Run(dir, "cat-file", "commit", rev)
	if err != nil {
		return "", err
	}
	entries, err := lsTree(dir, rev)
	if err != nil {
		return "", err
	}
	p := proof{Commit: raw, Tree: [][3]string{}, Files: map[string]string{}}
	for _, e := range entries {
		p.Tree = append(p.Tree, [3]string{e.mode, e.object, e.path})
		if e.mode == "120000" || e.path == commitFile || e.path == assetsFile {
			if p.Files[e.path], err = gitx.Run(dir, "cat-file", "blob", e.object); err != nil {
				return "", err
			}
		}
	}
	data, err := json.Marshal(p)
	if err != nil {
		return "", err
	}
	return b.addData(data), nil
}
