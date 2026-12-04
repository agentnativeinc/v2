package main

// v2 catchup: bring in the video's versions on v2.video that this folder doesn't have yet, like one
// the owner merged on the site from someone's own versions, or one pushed from another computer.

import (
	"context"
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
	if videoID == "" || lineFork(dir) > 0 {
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
	tipRef := catchupRefs + tip.tag()
	c := &cloner{l: l, videoID: videoID, dir: dir, objects: objectsDir(dir), skipped: map[string]bool{}, placed: map[string]string{}}
	if err := c.fetchHistory(newer, catchupRefs); err != nil {
		return err
	}
	if err := checkTakes(c, newer, fetchedAs(shared)); err != nil {
		return err
	}
	media, err := c.gitMedia(newer, catchupRefs)
	if err != nil {
		return err
	}
	if err := c.fetch("media", media); err != nil {
		return err
	}
	if here > shared || len(dirty) > 0 {
		return catchupOwn(dir, shared, here, newer, len(dirty) > 0)
	}
	if err := moveTo(dir, tipRef, "bring in "+span(newer)); err != nil {
		return err
	}
	// HEAD moves before the tags are made: a run stopped in between is finished by running it again.
	if _, err := gitx.Run(dir, "reset", "-q", tip.Commit); err != nil {
		return err
	}
	if err := retag(dir, shared, here, newer); err != nil {
		return err
	}
	whose := ""
	if info, err := commitAt(dir, tip.tag()); err == nil && info.From != nil {
		whose = fmt.Sprintf(" (%s's version, merged on v2.video)", info.From.By)
	}
	fmt.Printf("brought in %s%s: this folder is on %s now\n", span(newer), whose, tip.tag())
	return nil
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

// retag makes the folder's tags the site's: the versions saved here after shared and never pushed
// lose theirs (their work is in HEAD), and the site's newer versions get theirs.
func retag(dir string, shared, here int, newer []siteVersion) error {
	for n := shared + 1; n <= here; n++ {
		if _, err := gitx.Run(dir, "tag", "-d", tagOf(n)); err != nil {
			return err
		}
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
	tipRef := catchupRefs + tip.tag()
	start, err := gitx.Run(dir, "rev-parse", "HEAD")
	if err != nil {
		return err
	}
	start = strings.TrimSpace(start)
	back := func() error { return nil }
	if dirty {
		if back, err = commitUnsaved(dir, start); err != nil {
			return err
		}
	}
	fail := func(err error) error {
		if e := back(); e != nil {
			return e
		}
		for _, v := range newer {
			_, _ = gitx.Run(dir, "update-ref", "-d", catchupRefs+v.tag())
		}
		return err
	}
	info, err := commitAt(dir, "HEAD")
	if err != nil {
		return fail(err)
	}
	base, err := gitx.Run(dir, "merge-base", "HEAD", tipRef)
	if err != nil {
		return fail(err)
	}
	mine, err := changedSince(dir, strings.TrimSpace(base), "HEAD", info.Render)
	if err != nil {
		return fail(err)
	}
	if !mine {
		// The work here is only a new render of the edit before the site's versions; theirs replaces it.
		if err := moveTo(dir, tipRef, "bring in "+span(newer)); err != nil {
			return fail(err)
		}
		if _, err := gitx.Run(dir, "reset", "-q", tip.Commit); err != nil {
			return err
		}
		if err := retag(dir, shared, here, newer); err != nil {
			return err
		}
		fmt.Printf("brought in %s: this folder is on %s now. The video rendered here was of the edit before it, so %s's video replaces it\n", span(newer), tip.tag(), tip.tag())
		return nil
	}
	err = combine(dir, start, tipRef, span(newer), ownerSide, nil)
	if !merging(dir) && !holds(dir, "HEAD", tipRef) {
		return fail(err)
	}
	if e := retag(dir, shared, here, newer); e != nil {
		return e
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

// commitUnsaved commits the folder's unsaved work, media included, the way save does but as no
// version, so a catch-up can combine it like a saved version. back puts the folder as it was, unsaved.
func commitUnsaved(dir, start string) (func() error, error) {
	exclude, err := gitInfoExclude(dir)
	if err != nil {
		return nil, err
	}
	// save rewrites these three; back writes them as they were.
	kept, missing := map[string][]byte{}, map[string]bool{}
	for _, p := range []string{filepath.Join(dir, ".gitignore"), filepath.Join(dir, assetsFile), exclude} {
		b, err := os.ReadFile(p)
		if err != nil && !os.IsNotExist(err) {
			return nil, err
		}
		kept[p], missing[p] = b, err != nil
	}
	back := func() error {
		if _, err := gitx.Run(dir, "reset", "-q", start); err != nil {
			return err
		}
		for p, b := range kept {
			if missing[p] {
				if err := os.Remove(p); err != nil && !os.IsNotExist(err) {
					return err
				}
			} else if err := walk.WriteFile(p, b); err != nil {
				return err
			}
		}
		return nil
	}
	fail := func(err error) (func() error, error) {
		if e := back(); e != nil {
			return nil, e
		}
		return nil, err
	}
	files, err := walk.Scan(dir, func(path string) (string, error) { return store.Put(objectsDir(dir), path) })
	if err != nil {
		return fail(err)
	}
	assets, err := storeMedia(dir, files)
	if err != nil {
		return fail(err)
	}
	if err := writeJSON(filepath.Join(dir, assetsFile), assets); err != nil {
		return fail(err)
	}
	if err := writeExclude(dir, slices.Collect(maps.Keys(assets))); err != nil {
		return fail(err)
	}
	if _, err := gitx.Run(dir, "add", "-A"); err != nil {
		return fail(err)
	}
	if _, err := gitx.Run(dir, append(fallbackIdentity(dir), "commit", "-q", "--allow-empty", "-m", "unsaved work, combined by v2 catchup")...); err != nil {
		return fail(err)
	}
	return back, nil
}

// carriedPrompts is the prompts of the owner's versions that a catch-up under way took the tags of
// (saved here, never pushed), oldest first: the save that finishes it records them with its own.
func carriedPrompts(dir string) ([]string, error) {
	if !merging(dir) || lineFork(dir) > 0 {
		return nil, nil
	}
	// The commits that saved a version and have no tag now; the unsaved work catch-up committed
	// leaves commit.json alone.
	out, err := gitx.Run(dir, "rev-list", "--reverse", "HEAD", "--not", "--tags=v*", "--", commitFile)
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
