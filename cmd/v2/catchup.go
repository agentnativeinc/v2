package main

// v2 catchup: bring in the video's versions on v2.video that this folder doesn't have yet, like one
// the owner merged on the site from someone's own versions, or one pushed from another computer.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/agentnativeinc/v2/internal/gitx"
	"github.com/agentnativeinc/v2/internal/store"
	"github.com/agentnativeinc/v2/internal/walk"
)

// headWait caps how long a save waits to hear whether the site is ahead: saving must work offline.
const headWait = 2 * time.Second

// catchupRefs holds the versions catchup fetched until the folder is on them, so a stopped run leaves
// no tag behind.
const catchupRefs = "refs/v2/catchup/"

// newestHere is the number of the folder's newest version, 0 with none.
func newestHere(dir string) (int, error) {
	versions, err := listVersions(dir)
	if err != nil || len(versions) == 0 {
		return 0, err
	}
	return strconv.Atoi(strings.TrimPrefix(versions[len(versions)-1], "v"))
}

// refuseBehind fails a command that would add to this folder's versions when the video on v2.video
// has a newer one. done and again finish its message ("saved", "save"). Only the owner's folder of a
// pushed video asks, and a site that doesn't answer within headWait lets the command go on.
func refuseBehind(dir, done, again string) error {
	videoID := gitx.Config(dir, "v2.video")
	if videoID == "" || lineFork(dir) > 0 || currentBranch(dir) != "main" {
		return nil
	}
	l, err := readLogin()
	if err != nil { // signed out: no check
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), headWait)
	defer cancel()
	var head struct {
		N      whole
		Commit string
	}
	if err := l.callCtx(ctx, "query", "cli:head", l.authed(map[string]any{"videoId": videoID}), &head); err != nil { // offline, or a site without cli:head
		return nil
	}
	here, err := newestHere(dir)
	if err != nil {
		return err
	}
	// The site's VN is this folder's own vN, or else the site has a VN this folder doesn't: one merged
	// on the site after vN was saved here and not pushed.
	if n := int(head.N); n <= here && (n == 0 || head.Commit == "" || sameCommit(dir, n, head.Commit)) {
		return nil
	}
	return fmt.Errorf("nothing %s: this video has a newer version on v2.video (V%d) that this folder doesn't have. Run `v2 catchup` to bring it in, then `v2 %s` again", done, int(head.N), again)
}

// sameCommit says whether this folder's version n is commit.
func sameCommit(dir string, n int, commit string) bool {
	mine, err := gitx.Run(dir, "rev-parse", "-q", "--verify", tagOf(n)+"^{commit}")
	return err == nil && strings.TrimSpace(mine) == commit
}

// ownerSide names the site's newer versions in what the owner's catch-up says.
const ownerSide = "v2.video"

func runCatchup(dir string) error {
	dir, err := findProject(dir)
	if err != nil {
		return err
	}
	videoID := gitx.Config(dir, "v2.video")
	if videoID == "" {
		return errors.New("this folder isn't on v2.video yet, so there is nothing to catch up with; `v2 push` puts it there")
	}
	if on := currentBranch(dir); on != "main" {
		return fmt.Errorf("nothing changed: this folder is on %s, and v2 catchup brings in main's newer versions on main only; run `v2 switch main` first", on)
	}
	if from := gitx.Config(dir, "v2.from"); from != "" {
		return fmt.Errorf("nothing changed: this folder holds %s's versions to watch and read, and v2 catchup works only in your own folder of the video. For %s's newer versions, clone them again into a new folder with `v2 clone <video> --from %s`", from, from, from)
	}
	l, err := readLogin()
	if err != nil {
		return err
	}
	var p siteProject
	if err := l.call("query", "cli:clone", l.authed(map[string]any{"videoId": videoID, "lines": true}), &p); err != nil {
		return err
	}
	if fork := lineFork(dir); fork > 0 {
		return catchupLine(dir, l, p, fork)
	}
	// Checked like a clone's, since its hashes become paths in .v2/objects.
	plan, err := planClone(p)
	if err != nil {
		return err
	}
	if err := settleOwn(dir); err != nil {
		return err
	}
	if finished, err := resume(dir, ownerSide); finished || err != nil {
		return err
	}
	if merging(dir) || unmerged(dir) {
		return underway(dir, ownerSide)
	}
	here, err := newestHere(dir)
	if err != nil {
		return err
	}
	site := slices.Concat(plan.git, plan.replay)
	shared := sharedWith(dir, site, here)
	newer, err := newerVersions(site, shared)
	if err != nil {
		return err
	}
	if len(newer) == 0 {
		if here > shared {
			fmt.Printf("already up to date: V%d is the newest version on v2.video, and this folder's newer versions aren't pushed yet; `v2 push` sends them\n", shared)
		} else {
			fmt.Printf("already up to date: v%d is the newest version on v2.video\n", here)
		}
		return nil
	}
	dirty, err := unsaved(dir)
	if err != nil {
		return err
	}
	tip := newer[len(newer)-1]
	c := &cloner{l: l, videoID: videoID, dir: dir, objects: objectsDir(dir), skipped: map[string]bool{}, placed: map[string]string{}}
	if err := stuckOn(c, newer, c.bringIn(newer, catchupRefs, fetchedAs(shared))); err != nil {
		return err
	}
	if here > shared || len(dirty) > 0 {
		return catchupOwn(dir, shared, here, newer, len(dirty) > 0)
	}
	if err := moveToSite(dir, newer, span(newer)); err != nil {
		return err
	}
	fmt.Printf("brought in %s%s: this folder is on %s now\n", span(newer), whoseMerges(dir, newer), tip.tag())
	return nil
}

// whoseMerges names, of the versions catch-up brought in, each one merged from someone's own versions,
// since they may not all be the same person's: " (V3 is Alice's version, merged on v2.video)".
func whoseMerges(dir string, newer []siteVersion) string {
	var merged []string
	for _, v := range newer {
		if info, err := commitAt(dir, v.tag()); err == nil && info.From != nil {
			merged = append(merged, fmt.Sprintf("V%d is %s's version", v.N, info.From.By))
			if len(newer) == 1 {
				merged[0] = info.From.By + "'s version"
			}
		}
	}
	if len(merged) == 0 {
		return ""
	}
	return " (" + strings.Join(merged, ", ") + ", merged on v2.video)"
}

// fetchedAs names version n's commit during a catch-up of a folder whose newest version the site has
// too is shared.
func fetchedAs(shared int) func(n int) string {
	return func(n int) string {
		if n > shared {
			return catchupRefs + tagOf(n)
		}
		return tagOf(n)
	}
}

// sharedWith is the newest version this folder and v2.video both have, with the same commit. The
// folder's versions after it were saved here and never pushed.
func sharedWith(dir string, site []siteVersion, here int) int {
	for _, v := range slices.Backward(site) {
		if n := int(v.N); n <= here && (v.Commit == "" || sameCommit(dir, n, v.Commit)) {
			return n
		}
	}
	return 0
}

// newerVersions returns the site's versions after shared.
func newerVersions(site []siteVersion, shared int) ([]siteVersion, error) {
	var newer []siteVersion
	for _, v := range site {
		if int(v.N) <= shared {
			continue
		}
		if v.Commit == "" {
			return nil, fmt.Errorf("V%d on v2.video wasn't pushed with v2, so it can't be brought in; clone the video again into a new folder", v.N)
		}
		newer = append(newer, v)
	}
	return newer, nil
}

// moveToSite moves a folder with no versions of its own since the site's to the site's newer versions,
// fetched under catchupRefs, and tags them. The errors call them names.
func moveToSite(dir string, newer []siteVersion, names string) error {
	tip := newer[len(newer)-1]
	if err := moveTo(dir, catchupRefs+tip.tag(), "bring in "+names); err != nil {
		return err
	}
	// HEAD moves before the tags are made: a run stopped in between is finished by running it again.
	if _, err := gitx.Run(dir, "reset", "-q", tip.Commit); err != nil {
		return err
	}
	for _, v := range newer {
		if _, err := gitx.Run(dir, "tag", v.tag(), v.Commit); err != nil {
			return err
		}
		if _, err := gitx.Run(dir, "update-ref", "-d", catchupRefs+v.tag()); err != nil {
			return err
		}
	}
	return nil
}

// catchupOwn brings in the site's newer versions under the owner's own work in this folder: versions
// saved here after shared and never pushed, and unsaved changes. Git combines both sides the way a
// collaborator's catch-up does, and the next save is the version after the site's newest.
func catchupOwn(dir string, shared, here int, newer []siteVersion, dirty bool) error {
	tip := newer[len(newer)-1]
	// In the folder of someone added to the video, the site's newer versions are their own, pushed from
	// another of their folders.
	names, said, theirs, side := span(newer), "brought in "+span(newer)+" from v2.video's versions", ownerSide+"'s "+span(newer), ownerSide
	if lineFork(dir) > 0 {
		names = ownSpan(newer)
		said, theirs, side = "brought in "+names+", pushed from another of your folders", names+" pushed from another of your folders", "your other folder"
	}
	st, err := startOwn(dir, shared, here, newer, dirty)
	if err != nil {
		return err
	}
	fail := func(err error) error {
		if e := st.undo(dir); e != nil {
			return e
		}
		return err
	}
	if dirty {
		if err := commitUnsaved(dir); err != nil {
			return fail(err)
		}
	}
	info, err := commitAt(dir, "HEAD")
	if err != nil {
		return fail(err)
	}
	base, err := gitx.Run(dir, "merge-base", "HEAD", tip.Commit)
	if err != nil {
		return fail(err)
	}
	mine, err := changedSince(dir, strings.TrimSpace(base), "HEAD", info.Render)
	if err != nil {
		return fail(err)
	}
	if !mine {
		// The work here is only a new render of the edit before the site's versions; theirs replaces it.
		if err := moveTo(dir, tip.Commit, "bring in "+names); err != nil {
			return fail(err)
		}
		if _, err := gitx.Run(dir, "reset", "-q", tip.Commit); err != nil {
			return err
		}
		if err := st.retag(dir); err != nil {
			return err
		}
		fmt.Printf("brought in %s: this folder is on %s now. The video rendered here was of the edit before it, so %s's video replaces it\n", names, tip.tag(), tip.tag())
		return st.done(dir)
	}
	err = combine(dir, st.Start, tip.Commit, said, theirs, side, nil)
	if !merging(dir) && !holds(dir, "HEAD", tip.Commit) {
		return fail(err)
	}
	if e := st.retag(dir); e != nil {
		return e
	}
	if !merging(dir) {
		if e := st.done(dir); e != nil {
			return e
		}
	}
	if here > shared {
		mine := tagOf(here)
		if here > shared+1 {
			mine = tagOf(shared+1) + "-" + mine
		}
		was := "was"
		if here > shared+1 {
			was = "were"
		}
		fmt.Printf("%s here %s saved and never pushed: the changes and prompts are in the files too, and the next save is %s\n", mine, was, tagOf(int(tip.N)+1))
	}
	return err
}

// ownCatchup is what the owner's catch-up over their own work changes besides git's merge. It is kept
// in .git/v2-catchup-own from before the catch-up changes anything until it is saved, so one stopped
// or undone puts all of it back: HEAD before it (Start), the site's newest it brings in (Tip), the
// tags of the versions saved here that the site's take over (Tags), the site's versions it tags
// (Newer), and, when it committed unsaved work, the files save rewrites as they were, as git blobs ("" for
// a file that wasn't there).
type ownCatchup struct {
	Start string            `json:"start"`
	Tip   string            `json:"tip"`
	Tags  map[string]string `json:"tags"`
	Newer map[string]string `json:"newer"`
	Kept  map[string]string `json:"kept,omitempty"`
}

// gitPath is the path of name in the folder's .git.
func gitPath(dir, name string) (string, error) {
	out, err := gitx.Run(dir, "rev-parse", "--git-path", name)
	if err != nil {
		return "", err
	}
	if path := strings.TrimSpace(out); !filepath.IsAbs(path) {
		return filepath.Join(dir, path), nil
	}
	return strings.TrimSpace(out), nil
}

// startOwn notes, before anything changes, what the owner's catch-up will change.
func startOwn(dir string, shared, here int, newer []siteVersion, dirty bool) (*ownCatchup, error) {
	start, err := gitx.Run(dir, "rev-parse", "HEAD")
	if err != nil {
		return nil, err
	}
	st := &ownCatchup{Start: strings.TrimSpace(start), Tip: newer[len(newer)-1].Commit, Tags: map[string]string{}, Newer: map[string]string{}}
	for n := shared + 1; n <= here; n++ {
		commit, err := gitx.Run(dir, "rev-parse", tagOf(n)+"^{commit}")
		if err != nil {
			return nil, err
		}
		st.Tags[tagOf(n)] = strings.TrimSpace(commit)
	}
	for _, v := range newer {
		st.Newer[v.tag()] = v.Commit
	}
	if dirty {
		exclude, err := gitInfoExclude(dir)
		if err != nil {
			return nil, err
		}
		st.Kept = map[string]string{}
		for _, p := range []string{filepath.Join(dir, ".gitignore"), filepath.Join(dir, assetsFile), exclude} {
			st.Kept[p] = ""
			if _, err := os.Lstat(p); err == nil {
				blob, err := gitx.Run(dir, "hash-object", "-w", "--no-filters", p)
				if err != nil {
					return nil, err
				}
				st.Kept[p] = strings.TrimSpace(blob)
			}
		}
	}
	data, err := json.Marshal(st)
	if err != nil {
		return nil, err
	}
	path, err := gitPath(dir, "v2-catchup-own")
	if err != nil {
		return nil, err
	}
	return st, walk.WriteFile(path, data)
}

// readOwn is the owner's catch-up noted in the folder, or nil.
func readOwn(dir string) *ownCatchup {
	path, err := gitPath(dir, "v2-catchup-own")
	if err != nil {
		return nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var st ownCatchup
	if json.Unmarshal(data, &st) != nil {
		return nil
	}
	return &st
}

// retag makes the folder's tags the site's: the versions saved here and never pushed lose theirs
// (their work is in HEAD), and the site's newer versions get theirs. Run again, it does the same.
func (st *ownCatchup) retag(dir string) error {
	for tag := range st.Tags {
		if _, err := gitx.Run(dir, "tag", "-d", tag); err != nil {
			return err
		}
	}
	for tag, commit := range st.Newer {
		if _, err := gitx.Run(dir, "tag", "-f", tag, commit); err != nil {
			return err
		}
	}
	return nil
}

// undo puts back what the owner's catch-up changed besides git's merge, once that is undone: HEAD,
// unsaved work as unsaved, and the tags.
func (st *ownCatchup) undo(dir string) error {
	if _, err := gitx.Run(dir, "reset", "-q", st.Start); err != nil {
		return err
	}
	for p, blob := range st.Kept {
		if blob == "" {
			if err := os.Remove(p); err != nil && !os.IsNotExist(err) {
				return err
			}
			continue
		}
		data, err := gitx.Run(dir, "cat-file", "blob", blob)
		if err != nil {
			return err
		}
		if err := walk.WriteFile(p, []byte(data)); err != nil {
			return err
		}
	}
	for tag := range st.Newer {
		if _, ok := st.Tags[tag]; !ok {
			_, _ = gitx.Run(dir, "tag", "-d", tag)
		}
	}
	for tag, commit := range st.Tags {
		if _, err := gitx.Run(dir, "tag", "-f", tag, commit); err != nil {
			return err
		}
	}
	return st.done(dir)
}

// done forgets the owner's catch-up, and the versions it fetched.
func (st *ownCatchup) done(dir string) error {
	if err := dropRefs(dir, catchupRefs); err != nil {
		return err
	}
	path, err := gitPath(dir, "v2-catchup-own")
	if err != nil {
		return err
	}
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

// undoOwn undoes the rest of an owner's catch-up whose git merge was undone. Elsewhere it does nothing.
func undoOwn(dir string) error {
	if st := readOwn(dir); st != nil {
		return st.undo(dir)
	}
	return nil
}

// settleOwn readies an owner's folder whose catch-up over its own work was stopped: one git is
// merging gets the site's tags, as the catch-up would have given them; one done is forgotten; and one
// stopped before git began, with no note of its own, goes back to before it. A note of its own means
// resume undoes it.
func settleOwn(dir string) error {
	st := readOwn(dir)
	if st == nil {
		return nil
	}
	_, said := stopped(dir)
	switch {
	case merging(dir):
		return st.retag(dir)
	case said != "":
		return nil
	case holds(dir, "HEAD", st.Tip):
		return st.done(dir)
	}
	return st.undo(dir)
}

// commitUnsaved commits the folder's unsaved work, media included, the way save does but as no
// version, so a catch-up can combine it like a saved version. The owner's catch-up undoes it.
func commitUnsaved(dir string) error {
	files, err := walk.Scan(dir, func(path string) (string, error) { return store.Put(objectsDir(dir), path) })
	if err != nil {
		return err
	}
	assets, err := storeMedia(dir, files)
	if err != nil {
		return err
	}
	if err := writeJSON(filepath.Join(dir, assetsFile), assets); err != nil {
		return err
	}
	if err := writeExclude(dir, slices.Collect(maps.Keys(assets))); err != nil {
		return err
	}
	if _, err := gitx.Run(dir, "add", "-A"); err != nil {
		return err
	}
	_, err = gitx.Run(dir, append(fallbackIdentity(dir), "commit", "-q", "--allow-empty", "-m", "unsaved work, combined by v2 catchup")...)
	return err
}

// carriedPrompts is the prompts of the owner's versions that a catch-up under way took the tags of
// (saved here, never pushed), oldest first: the save that finishes it records them with its own.
func carriedPrompts(dir string) ([]string, error) {
	if !merging(dir) || readOwn(dir) == nil {
		return nil, nil
	}
	// The commits that saved a version and have no tag now; the unsaved work catch-up committed
	// leaves commit.json alone. The owner's versions in a collaborator's folder aren't tags.
	out, err := gitx.Run(dir, "rev-list", "--reverse", "HEAD", "--not", "--tags=v*", "--glob="+mainRefs+"*", "--", commitFile)
	if err != nil {
		return nil, err
	}
	var prompts []string
	for commit := range strings.FieldsSeq(out) {
		info, err := commitAt(dir, commit)
		if err != nil {
			return nil, err
		}
		prompts = append(prompts, info.Prompts...)
	}
	return prompts, nil
}
