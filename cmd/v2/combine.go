package main

// v2 catchup in a folder of someone's own versions of another's video: the owner's newer versions come
// in and are combined with theirs. Git combines the code; v2 settles its own records and the media.

import (
	"bytes"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/agentnativeinc/v2/internal/gitx"
	"github.com/agentnativeinc/v2/internal/store"
	"github.com/agentnativeinc/v2/internal/walk"
)

// mainRefs holds the owner's versions a catch-up brought in, never as tags: the folder's own v3 isn't
// the owner's V3.
const mainRefs = "refs/v2/main/"

func catchupLine(dir string, l login, p siteProject, fork int) error {
	if err := fromFork(&p, fork); err != nil {
		return err
	}
	if err := settleOwn(dir); err != nil {
		return err
	}
	if finished, err := resume(dir, p.Owner); finished || err != nil {
		return err
	}
	if merging(dir) || unmerged(dir) {
		return underway(dir, p.Owner)
	}
	if dirty, err := unsaved(dir); err != nil || len(dirty) > 0 {
		if err != nil {
			return err
		}
		return fmt.Errorf("nothing changed: save first (`v2 save ...`), then run `v2 catchup` again. Unsaved:\n  %s", strings.Join(dirty, "\n  "))
	}
	// Their own versions on v2.video that this folder lacks, pushed from another of their folders, come
	// in first, the way the owner's folder brings in the site's.
	if done, err := catchupMine(dir, l, p); done || err != nil {
		return err
	}
	for _, v := range p.Ahead {
		if v.Commit == "" || !validSum.MatchString(v.Bundle) {
			return fmt.Errorf("the owner's V%d on v2.video wasn't pushed with v2, so it can't be brought in", v.N)
		}
	}
	newest := fork
	if len(p.Ahead) > 0 {
		newest = int(p.Ahead[len(p.Ahead)-1].N)
	}
	tipRef := mainRefs + tagOf(newest)
	if newest == fork || holds(dir, "HEAD", tipRef) {
		fmt.Printf("already up to date: your versions hold the owner's newest, V%d\n", newest)
		return nil
	}
	tip := p.Ahead[len(p.Ahead)-1]
	c := &cloner{l: l, videoID: p.VideoID, dir: dir, objects: objectsDir(dir), skipped: map[string]bool{}, placed: map[string]string{}}
	if err := c.fetchAhead(p.Ahead); err != nil {
		return err
	}
	media, err := c.gitMedia([]siteVersion{tip}, mainRefs)
	if err != nil {
		return err
	}
	if err := c.fetch("media", media); err != nil {
		return err
	}

	// No versions of its own yet: the folder moves to the owner's newest, like the owner's folder does.
	if holds(dir, tipRef, "HEAD") {
		if err := moveTo(dir, tipRef, "catch up"); err != nil {
			return err
		}
		if _, err := gitx.Run(dir, "reset", "-q", tipRef); err != nil {
			return err
		}
		fmt.Printf("brought in %s from %s's versions: your next save builds on it\n", span(p.Ahead), p.Owner)
		return nil
	}

	start, err := gitx.Run(dir, "rev-parse", "HEAD")
	if err != nil {
		return err
	}
	recorded, brought, err := record(dir, p.Ahead)
	if err != nil {
		return err
	}
	if len(brought) == 0 {
		fmt.Printf("%s: recorded, nothing to render or save\n", strings.Join(recorded, "; "))
		return nil
	}
	return combine(dir, strings.TrimSpace(start), tipRef, fmt.Sprintf("brought in %s from %s's versions", span(brought), p.Owner), p.Owner+"'s "+span(brought), p.Owner, recorded)
}

// fromFork checks that the site's line of this person starts where the folder's does, fork. Before their
// first push the site offers a line from the owner's newest, so p is changed to start at fork, with the
// owner's versions after it as the ones the folder lacks.
func fromFork(p *siteProject, fork int) error {
	if p.Line != nil && int(p.Line.Fork) > fork && p.LatestN == 0 {
		p.Ahead = append(slices.DeleteFunc(slices.Clone(p.Versions), func(v siteVersion) bool { return int(v.N) <= fork }), p.Ahead...)
		p.Versions = slices.DeleteFunc(p.Versions, func(v siteVersion) bool { return int(v.N) > fork })
		p.Line.Fork = whole(fork)
	}
	if p.Line == nil || int(p.Line.Fork) != fork {
		return errors.New("v2.video has no versions of yours on this video that started from this folder's (were you removed from it?), so there is nothing to catch up with")
	}
	return nil
}

// catchupMine brings in the versions of this folder's line on v2.video that it doesn't have, pushed
// from another of the person's folders, and says whether there were any. Their own unpushed versions
// here are combined with them as the owner's are with the site's (catchupOwn).
func catchupMine(dir string, l login, p siteProject) (bool, error) {
	plan, err := planClone(p)
	if err != nil {
		return false, err
	}
	here, err := newestHere(dir)
	if err != nil {
		return false, err
	}
	shared := sharedWith(dir, plan.own, here)
	newer, err := newerVersions(plan.own, shared)
	if err != nil || len(newer) == 0 {
		return false, err
	}
	c := &cloner{l: l, videoID: p.VideoID, dir: dir, objects: objectsDir(dir), skipped: map[string]bool{}, placed: map[string]string{}}
	if err := c.fetchHistory(newer, catchupRefs); err != nil {
		return true, err
	}
	media, err := c.gitMedia(newer, catchupRefs)
	if err != nil {
		return true, err
	}
	if err := c.fetch("media", media); err != nil {
		return true, err
	}
	if here > shared {
		return true, catchupOwn(dir, shared, here, newer, false)
	}
	if err := moveToSite(dir, newer, ownSpan(newer)); err != nil {
		return true, err
	}
	fmt.Printf("brought in %s, pushed from another of your folders: this folder is on %s now\n", ownSpan(newer), newer[len(newer)-1].tag())
	return true, nil
}

// fetchAhead fetches the owner's versions in ahead under mainRefs, and checks the merges among them as
// the owner's catch-up checks them. One refused leaves no new version here.
func (c *cloner) fetchAhead(ahead []siteVersion) error {
	had, err := gitx.Run(c.dir, "for-each-ref", "--format=%(refname)", mainRefs)
	if err != nil {
		return err
	}
	if err := c.fetchHistory(ahead, mainRefs); err != nil {
		return stuckOn(c, ahead, err)
	}
	if err := checkTakes(c, ahead, func(n int) string { return mainRefs + tagOf(n) }); err != nil {
		err = stuckOn(c, ahead, err)
		for _, v := range ahead {
			if !slices.Contains(strings.Fields(had), mainRefs+v.tag()) {
				_, _ = gitx.Run(c.dir, "update-ref", "-d", mainRefs+v.tag())
			}
		}
		return err
	}
	return nil
}

// record records, in order, the owner's versions in ahead that were merged from this folder's own
// versions, with no file change, so git knows this folder already has them: combining one would undo
// whatever the later saves changed. It returns what it said for each, and the versions from the first
// one that isn't such a merge, which are left to combine.
func record(dir string, ahead []siteVersion) ([]string, []siteVersion, error) {
	var recorded []string
	for i, v := range ahead {
		ref := mainRefs + v.tag()
		if holds(dir, "HEAD", ref) {
			continue
		}
		own, err := ownMerge(dir, ref)
		if err != nil || own == 0 {
			return recorded, ahead[i:], err
		}
		said := fmt.Sprintf("V%d is your v%d, merged on v2.video", v.N, own)
		if _, err := gitx.Run(dir, append(fallbackIdentity(dir), "merge", "-q", "-s", "ours", "--no-edit", "-m", said, ref)...); err != nil {
			return nil, nil, err
		}
		recorded = append(recorded, said)
	}
	return recorded, nil, nil
}

// combine starts git's merge of the versions at tipRef, settles v2's records and the media, and says
// what is left to do. said is what it brought in ("brought in V3 from alice's versions"), theirs names
// those versions ("alice's V3"), owner the side they're from in git's marks; start is HEAD before any
// recorded merge, so a refusal can undo them.
func combine(dir, start, tipRef, said, theirs, owner string, recorded []string) error {
	undo := func(err error) error {
		if _, e := gitx.Run(dir, "reset", "-q", "--soft", start); e != nil {
			return e
		}
		return err
	}
	sides, settled, both, err := mediaSides(dir, tipRef)
	if err != nil {
		return undo(err)
	}
	if len(both) > 0 {
		return undo(fmt.Errorf("nothing changed: %s changed both in your versions and in %s, and v2 can't yet combine two versions of a media file, so this folder can't bring in %s. Tell the user which file it is, and that v2 can't combine it yet", strings.Join(both, ", "), theirs, theirs))
	}
	if len(recorded) > 0 {
		said += " (and " + strings.Join(recorded, "; ") + ")"
	}
	// Written before media is fetched into temporary files, so a run stopped from here on is finished
	// or undone, temporary files and all.
	mark, err := halfway(dir)
	if err != nil {
		return undo(err)
	}
	if err := walk.WriteFile(mark, []byte(tipRef+"\n"+said)); err != nil {
		return undo(err)
	}
	// Media is fetched first, so nothing in the folder changes if an object is missing or corrupt.
	fetched, err := fetchMedia(dir, "catch up", sides[1], settled)
	defer removeTemps(fetched)
	if err != nil {
		_ = os.Remove(mark)
		return undo(err)
	}
	// Git exits 1 when lines clash, and leaves its markers in them; either way it is now merging.
	_, mergeErr := gitx.Run(dir, append(fallbackIdentity(dir), "merge", "-q", "--no-commit", "--no-ff", tipRef)...)
	if !merging(dir) {
		_ = os.Remove(mark)
		return undo(mergeErr)
	}
	return settle(dir, owner, said, fetched)
}

// mediaSides reads the media saved in the version HEAD and theirs both came from, HEAD and theirs, and
// settles it (see settleMedia).
func mediaSides(dir, theirs string) ([3]map[string]asset, map[string]asset, []string, error) {
	var sides [3]map[string]asset
	base, err := gitx.Run(dir, "merge-base", "HEAD", theirs)
	if err != nil {
		return sides, nil, nil, err
	}
	info, err := commitAt(dir, "HEAD")
	if err != nil {
		return sides, nil, nil, err
	}
	for i, rev := range []string{strings.TrimSpace(base), "HEAD", theirs} {
		if sides[i], err = savedAssetsAt(dir, rev); err != nil {
			return sides, nil, nil, err
		}
	}
	settled, both := settleMedia(sides[0], sides[1], sides[2], info.Render)
	return sides, settled, both, nil
}

// halfway is the file that says a catch-up's git merge started and v2's records and media aren't
// settled yet. It holds the owner's version being brought in, then what the catch-up says it brought
// in. A run stopped before it is removed is finished by `v2 catchup`.
func halfway(dir string) (string, error) {
	return gitPath(dir, "v2-catchup")
}

// stopped says which owner's version a catch-up stopped halfway was bringing in, and what it said it
// brought in, or "" when none was stopped. Git may not have got as far as saying it is merging.
func stopped(dir string) (string, string) {
	mark, err := halfway(dir)
	if err != nil {
		return "", ""
	}
	b, _ := os.ReadFile(mark)
	tip, said, _ := strings.Cut(string(b), "\n")
	return tip, said
}

// resume finishes a catch-up that was stopped after git started merging, and says it did. One stopped
// while git was starting its merge is undone, so the catch-up starts again.
func resume(dir, owner string) (bool, error) {
	tip, said := stopped(dir)
	switch {
	case said == "":
		return false, nil
	case merging(dir):
		return true, settle(dir, owner, said, nil)
	}
	return false, abandon(dir, tip)
}

// unmerged says whether git has files it couldn't combine, which a git merge stopped as it started
// leaves even when it doesn't say it is merging.
func unmerged(dir string) bool {
	out, _ := gitx.Run(dir, "ls-files", "-u")
	return out != ""
}

// abandon puts the folder back on HEAD after a catch-up stopped before git said it was merging, so v2
// had placed no media yet, only maybe fetched some into temporary files. The folder had nothing unsaved when the catch-up started, so every change
// in it came from the merge: files go back to HEAD's, and files only the owner's version at tip has go.
func abandon(dir, tip string) error {
	added, err := gitx.Run(dir, "diff", "--name-only", "-z", "--no-renames", "--diff-filter=A", "HEAD", tip)
	if err != nil {
		return err
	}
	if _, err := gitx.Run(dir, "reset", "-q", "--hard", "HEAD"); err != nil {
		return err
	}
	for _, p := range gitx.SplitZ(added) {
		if err := os.Remove(filepath.Join(dir, p)); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	if sides, settled, _, err := mediaSides(dir, tip); err == nil {
		dropTemps(dir, sides[0], sides[1], sides[2], settled)
	}
	mark, err := halfway(dir)
	if err != nil {
		return err
	}
	if err := os.Remove(mark); err != nil {
		return err
	}
	return undoOwn(dir)
}

// dropTemps removes the temporary files a stopped catch-up left while fetching media for these paths.
func dropTemps(dir string, media ...map[string]asset) {
	for _, m := range media {
		for p := range m {
			tmp := filepath.Join(dir, p) + ".restore.v2tmp"
			_ = os.Remove(tmp)
			_ = os.Remove(tmp + ".v2tmp") // the store's own, while it copies
		}
	}
}

// settle settles v2's records and the media of the catch-up git is merging, and says what is left to do.
// Run again, it does the same: a catch-up stopped before it was done is finished this way. fetched is
// the media already fetched into temporary files, or nil to fetch it.
func settle(dir, owner, said string, fetched map[string]string) error {
	sides, settled, _, err := mediaSides(dir, "MERGE_HEAD")
	if err != nil {
		return err
	}
	if fetched == nil {
		dropTemps(dir, sides[0], sides[1], sides[2], settled)
		fetched, err = fetchMedia(dir, "finish the catch-up", sides[1], settled)
		defer removeTemps(fetched)
		if err != nil {
			return err
		}
	}
	base, err := gitx.Run(dir, "merge-base", "HEAD", "MERGE_HEAD")
	if err != nil {
		return err
	}
	info, err := commitAt(dir, "HEAD")
	if err != nil {
		return err
	}

	// v2's records: commit.json is rewritten by the next save, and assets.json says what is placed below.
	commitJSON, err := gitx.Run(dir, "show", "MERGE_HEAD:"+commitFile)
	if err != nil {
		return err
	}
	if err := walk.WriteFile(filepath.Join(dir, commitFile), []byte(commitJSON)); err != nil {
		return err
	}
	if err := writeJSON(filepath.Join(dir, assetsFile), settled); err != nil {
		return err
	}
	if _, err := gitx.Run(dir, "add", "--", commitFile, assetsFile); err != nil {
		return err
	}
	if err := removeMedia(dir, sides[1], settled); err != nil {
		return err
	}
	placed := map[string]string{}
	for path, tmp := range fetched {
		if err := os.Rename(tmp, filepath.Join(dir, path)); err != nil {
			return fmt.Errorf("catch up stopped halfway at %s: %w; run `v2 catchup` again to finish it", path, err)
		}
		placed[path] = settled[path].Sha256
	}
	if err := walk.Remember(dir, placed); err != nil {
		return err
	}

	render, err := bothChanged(dir, strings.TrimSpace(base), "HEAD", "MERGE_HEAD", info.Render)
	if err != nil {
		return err
	}
	if !render {
		// Only one side changed files since the two met (after a recorded merge): the combined files are
		// that side's, and there is nothing to render or save.
		if _, err := gitx.Run(dir, append(fallbackIdentity(dir), "commit", "-q", "--no-edit", "-m", said)...); err != nil {
			return err
		}
	}
	if mark, err := halfway(dir); err != nil || os.Remove(mark) != nil {
		return fmt.Errorf("%s, but couldn't note that it's done: %w", said, err)
	}
	if !render {
		fmt.Printf("%s: nothing to render or save\n", said)
		return nil
	}
	// The command isn't printed: the newest version's commit.json may be a collaborator's, merged in.
	how := "render the video again the way this project renders"
	marked, deleted := clashes(dir, owner)
	var todo, fix []string
	if len(marked) > 0 {
		todo = append(todo, fmt.Sprintf("both sides changed the same lines of %s, and git marked them (<<<<<<< yours, >>>>>>> %s's)", strings.Join(marked, ", "), owner))
		fix = append(fix, "fix them, keeping both changes where you can")
	}
	if len(deleted) > 0 {
		todo = append(todo, sayDeleted(deleted))
		fix = append(fix, keepOrDrop)
	}
	if len(todo) > 0 {
		do := strings.Join(fix, ", and ")
		return fmt.Errorf("%s, but %s. %s%s, then %s, then `v2 save` and `v2 push`", said, strings.Join(todo, "; and "), strings.ToUpper(do[:1]), do[1:], how)
	}
	fmt.Printf("%s. Your changes and theirs are both in the files now.\n%s, then `v2 save` and `v2 push`\n", said, how)
	return nil
}

// settleMedia combines two sides' media with the version they both came from, path by path: what one
// side changed is taken from it. A path both changed is kept as ours when it's the render, which is made
// again; any other is listed in both.
func settleMedia(base, ours, theirs map[string]asset, render string) (map[string]asset, []string) {
	settled := maps.Clone(ours)
	var both []string
	paths := slices.Sorted(maps.Keys(base))
	paths = append(paths, slices.Sorted(maps.Keys(ours))...)
	paths = append(paths, slices.Sorted(maps.Keys(theirs))...)
	slices.Sort(paths)
	for _, p := range slices.Compact(paths) {
		b, o, t := base[p].Sha256, ours[p].Sha256, theirs[p].Sha256
		switch {
		case o == t || t == b:
		case o == b && t == "":
			delete(settled, p)
		case o == b:
			settled[p] = theirs[p]
		case p != render:
			both = append(both, p)
		}
	}
	return settled, both
}

// bothChanged says whether ours and theirs both changed something since base, their render left out:
// then the combined edit is new and must be rendered again.
func bothChanged(dir, base, ours, theirs, render string) (bool, error) {
	for _, rev := range []string{ours, theirs} {
		changed, err := changedSince(dir, base, rev, render)
		if err != nil || !changed {
			return false, err
		}
	}
	return true, nil
}

// changedSince says whether rev changed a file since base, other than v2's records and the render.
func changedSince(dir, base, rev, render string) (bool, error) {
	out, err := gitx.Run(dir, "diff", "--name-only", "-z", base, rev)
	if err != nil {
		return false, err
	}
	if slices.ContainsFunc(gitx.SplitZ(out), func(p string) bool { return p != commitFile && p != assetsFile }) {
		return true, nil
	}
	was, err := savedAssetsAt(dir, base)
	if err != nil {
		return false, err
	}
	now, err := savedAssetsAt(dir, rev)
	if err != nil {
		return false, err
	}
	return slices.ContainsFunc(assetChanges(was, now), func(line string) bool { return line[2:] != render }), nil
}

// refuseStopped refuses a save after a catch-up stopped before it settled v2's records and the media.
func refuseStopped(dir string) error {
	if _, said := stopped(dir); said != "" || (unmerged(dir) && !merging(dir)) {
		return refuseCatchup(dir, "saved")
	}
	return nil
}

// refuseUnfinished refuses a save during a catch-up that isn't finished: one stopped, a file that still
// has the lines git marked, or both sides' changes combined and the render still one side's old one.
func refuseUnfinished(dir, render string, assets map[string]asset) error {
	if err := refuseStopped(dir); err != nil {
		return err
	}
	if !merging(dir) {
		return nil
	}
	marked, deleted := clashes(dir, "the owner")
	for _, p := range marked {
		if b, _ := os.ReadFile(filepath.Join(dir, p)); bytes.HasPrefix(b, []byte("<<<<<<< ")) || bytes.Contains(b, []byte("\n<<<<<<< ")) {
			return fmt.Errorf("nothing saved: %s still has the lines git marked (<<<<<<<, =======, >>>>>>>). Fix them, keeping both changes where you can, then save", p)
		}
	}
	if len(deleted) > 0 {
		return fmt.Errorf("nothing saved: %s. Decide first: %s, then save", sayDeleted(deleted), keepOrDrop)
	}
	base, err := gitx.Run(dir, "merge-base", "HEAD", "MERGE_HEAD")
	if err != nil {
		return err
	}
	if both, err := bothChanged(dir, strings.TrimSpace(base), "HEAD", "MERGE_HEAD", render); err != nil || !both {
		return err
	}
	now := assets[render].Sha256
	for _, rev := range []string{"HEAD", "MERGE_HEAD"} {
		was, err := savedAssetsAt(dir, rev)
		if err != nil {
			return err
		}
		if now != "" && now == was[render].Sha256 {
			return fmt.Errorf("nothing saved: %s is still a video from before `v2 catchup` combined %s with yours; render the video again, then save", render, broughtIn(dir))
		}
	}
	return nil
}

// merging says whether a catch-up is under way: git is merging, and the next save finishes it.
func merging(dir string) bool {
	_, err := gitx.Run(dir, "rev-parse", "-q", "--verify", "MERGE_HEAD")
	return err == nil
}

// underway says what is left of a catch-up that is under way.
func underway(dir, owner string) error {
	marked, deleted := clashes(dir, owner)
	var left []string
	if len(marked) > 0 {
		left = append(left, "the lines git marked in "+strings.Join(marked, ", ")+" are fixed")
	}
	if len(deleted) > 0 {
		left = append(left, "you decide about what's deleted ("+sayDeleted(deleted)+"; "+keepOrDrop+")")
	}
	left = append(left, "the video is rendered again")
	return fmt.Errorf("a catch-up is under way: once %s, run `v2 save` and `v2 push` to finish it. %s", strings.Join(left, ", and "), undoIt)
}

// broughtIn names what a catch-up under way brought in: the owner's changes, or, in a catch-up over the
// folder's own unpushed work (catchupOwn), the newer versions on v2.video.
func broughtIn(dir string) string {
	switch {
	case readOwn(dir) == nil:
		return "the owner's changes"
	case lineFork(dir) > 0:
		return "your versions from another folder"
	}
	return "v2.video's newer versions"
}

// undoIt says how to go back to before a catch-up.
const undoIt = "To go back to before it instead, run `v2 catchup --undo`"

// refuseCatchup refuses a command that would lose a catch-up under way. done says what isn't done.
func refuseCatchup(dir, done string) error {
	_, said := stopped(dir)
	switch {
	case said != "" || (unmerged(dir) && !merging(dir)):
		return fmt.Errorf("nothing %s: `v2 catchup` was stopped before it finished; run `v2 catchup` again to finish it. %s", done, undoIt)
	case merging(dir):
		return fmt.Errorf("nothing %s: a catch-up is under way, and %s it brought in aren't saved yet. Finish it (run `v2 catchup` to see what's left), or run `v2 catchup --undo` to go back to before it", done, broughtIn(dir))
	}
	return nil
}

// undoCatchup takes the folder back to its newest version, as it was before a catch-up that is under
// way or was stopped: git's merge is undone, and every media file either side names is put back.
func undoCatchup(dir string) error {
	dir, err := findProject(dir)
	if err != nil {
		return err
	}
	if !merging(dir) {
		tip, said := stopped(dir)
		if said == "" {
			return errors.New("nothing changed: no catch-up is under way, so there is nothing to undo")
		}
		if err := abandon(dir, tip); err != nil {
			return err
		}
		return undone(dir)
	}
	sides, settled, _, err := mediaSides(dir, "MERGE_HEAD")
	if err != nil {
		return err
	}
	ours := sides[1]
	// What is on disk may be either side's, or a render made since: hash it, rather than trust a record.
	current := map[string]asset{}
	for _, p := range slices.Concat(slices.Collect(maps.Keys(settled)), slices.Collect(maps.Keys(ours))) {
		if sum, err := store.Hash(filepath.Join(dir, p)); err == nil {
			current[p] = asset{Sha256: sum}
		}
	}
	dropTemps(dir, sides[0], sides[1], sides[2], settled)
	fetched, err := fetchMedia(dir, "undo the catch-up", current, ours)
	defer removeTemps(fetched)
	if err != nil {
		return err
	}
	if _, err := gitx.Run(dir, "merge", "--abort"); err != nil {
		return err
	}
	if err := removeMedia(dir, current, ours); err != nil {
		return err
	}
	placed := map[string]string{}
	for path, tmp := range fetched {
		if err := os.Rename(tmp, filepath.Join(dir, path)); err != nil {
			return err
		}
		placed[path] = ours[path].Sha256
	}
	if err := walk.Remember(dir, placed); err != nil {
		return err
	}
	if mark, err := halfway(dir); err == nil {
		_ = os.Remove(mark)
	}
	if err := undoOwn(dir); err != nil {
		return err
	}
	return undone(dir)
}

func undone(dir string) error {
	here, err := newestHere(dir)
	if err != nil {
		return err
	}
	fmt.Printf("undid the catch-up: this folder is as it was at v%d, before `v2 catchup`\n", here)
	return nil
}

// keepOrDrop says how to decide about a file one side deleted and the other changed.
const keepOrDrop = "ask the user whether to keep each file one side deleted, then delete the file to drop it, or run `v2 catchup --keep <file>` to keep it as it is now"

// clashes lists the files git couldn't combine. marked are those whose lines both sides changed;
// deleted maps each file one side deleted and the other changed to which did which. A deleted file
// that is gone from the folder is decided, and isn't listed.
func clashes(dir, owner string) ([]string, map[string]string) {
	out, _ := gitx.Run(dir, "ls-files", "-u", "-z")
	var marked []string
	deleted := map[string]string{}
	sides := map[string]*[2]bool{} // stage 2 is ours, stage 3 theirs
	var paths []string
	for _, line := range gitx.SplitZ(out) {
		meta, path, _ := strings.Cut(line, "\t")
		if sides[path] == nil {
			sides[path] = &[2]bool{}
			paths = append(paths, path)
		}
		switch f := strings.Fields(meta); f[len(f)-1] {
		case "2":
			sides[path][0] = true
		case "3":
			sides[path][1] = true
		}
	}
	for _, p := range paths {
		ours, theirs := sides[p][0], sides[p][1]
		switch {
		case ours && theirs:
			marked = append(marked, p)
		case !ours && !theirs:
		case !onDisk(filepath.Join(dir, p)):
		case ours:
			deleted[p] = fmt.Sprintf("%s's versions deleted %s, and yours changed it", owner, p)
		default:
			deleted[p] = fmt.Sprintf("your versions deleted %s, and %s's changed it", p, owner)
		}
	}
	return marked, deleted
}

// sayDeleted lists what deleted says, in path order.
func sayDeleted(deleted map[string]string) string {
	lines := make([]string, 0, len(deleted))
	for _, p := range slices.Sorted(maps.Keys(deleted)) {
		lines = append(lines, deleted[p])
	}
	return strings.Join(lines, "; ")
}

func onDisk(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

// keepFiles keeps files one side deleted and the other changed in a catch-up under way, as they are
// in the folder now.
func keepFiles(dir string, paths []string) error {
	root, err := findProject(dir)
	if err != nil {
		return err
	}
	if !merging(root) {
		if err := refuseCatchup(root, "kept"); err != nil {
			return err
		}
		return errors.New("nothing changed: no catch-up is under way, so there is nothing to keep")
	}
	_, deleted := clashes(root, "the owner")
	for i, p := range paths {
		// A path is from the folder the command runs in, like any other.
		abs, err := filepath.Abs(filepath.Join(dir, p))
		if err != nil {
			return err
		}
		if rel, err := filepath.Rel(root, abs); err == nil {
			paths[i] = filepath.ToSlash(rel)
		}
		if deleted[paths[i]] == "" {
			return fmt.Errorf("nothing changed: %s isn't a file in this folder that one side deleted and the other changed", paths[i])
		}
	}
	if _, err := gitx.Run(root, append([]string{"add", "--"}, paths...)...); err != nil {
		return err
	}
	fmt.Printf("kept %s; %s\n", strings.Join(paths, ", "), underway(root, "the owner"))
	return nil
}

// holds says whether rev's history has commit.
func holds(dir, rev, commit string) bool {
	_, err := gitx.Run(dir, "merge-base", "--is-ancestor", commit, rev)
	return err == nil
}

// ownMerge is the folder's own version that the owner's version at ref was merged from, or 0: ref's
// commit.json says from, and its files are that version's but for commit.json.
func ownMerge(dir, ref string) (int, error) {
	info, err := commitAt(dir, ref)
	if err != nil || info.From == nil || info.From.N < 1 {
		return 0, err
	}
	tag := tagOf(info.From.N)
	if !holds(dir, "HEAD", tag) {
		return 0, nil
	}
	diff, err := gitx.Run(dir, "diff", "--name-only", tag, ref)
	if err != nil {
		return 0, err
	}
	if d := strings.TrimSpace(diff); d != "" && d != commitFile {
		return 0, nil
	}
	return info.From.N, nil
}

// ownSpan names someone's own versions in their folder, like "your version 2" or "your versions 2-3".
func ownSpan(versions []siteVersion) string {
	first, last := versions[0].N, versions[len(versions)-1].N
	if first == last {
		return fmt.Sprintf("your version %d", first)
	}
	return fmt.Sprintf("your versions %d-%d", first, last)
}

// span names versions like "V3" or "V3-V5".
func span(versions []siteVersion) string {
	first, last := versions[0].N, versions[len(versions)-1].N
	if first == last {
		return fmt.Sprintf("V%d", first)
	}
	return fmt.Sprintf("V%d-V%d", first, last)
}
