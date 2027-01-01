package main

// Combining two sides' versions in a sync: git combines the code; v2 settles its own records and
// the media.

import (
	"bytes"
	"encoding/json"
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

// combine starts git's merge of the versions at tipRef, settles v2's records and the media, and says
// what is left to do. said is what it brought in ("brought in V3 from v2.video's versions"), theirs
// names those versions ("v2.video's V3"), owner the side they're from in git's marks; start is HEAD
// before the sync, so a refusal can undo what it did.
func combine(dir, start, tipRef, said, theirs, owner string) error {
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
	// refuseClash normally stops a sync before any media is downloaded. This check catches the rest:
	// nothing is combined while one side's media would be dropped unasked.
	if err := noteClash(dir, sides, both, theirs); err != nil {
		return undo(err)
	}
	if err := roomToMove(dir, "sync", sides[1], settled); err != nil {
		return undo(err)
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
	fetched, err := fetchMedia(dir, "sync", sides[1], settled)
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
	settled, both := settleMedia(sides[0], sides[1], sides[2], info.Render, readKept(dir))
	return sides, settled, both, nil
}

// keptPath is where a sync notes each media file it stopped over because both sides changed it: the
// two versions (their hashes), and the side `v2 sync --keep mine|theirs <file>` picked. A side answers
// only that conflict: a new take saved since, or the other side's next version, asks again. The note
// lasts until a sync gets past those files, so one stopped finishes the same way, and a run refused
// over another such file keeps the choice for the next.
func keptPath(dir string) (string, error) { return gitPath(dir, "v2-keep") }

// conflict is a media file both sides changed: the hash of each side's version, and the side kept.
type conflict struct {
	Mine   string `json:"mine"`
	Theirs string `json:"theirs"`
	Side   string `json:"side,omitempty"`
}

// readKept is the conflicts noted, by path.
func readKept(dir string) map[string]conflict {
	kept := map[string]conflict{}
	if path, err := keptPath(dir); err == nil {
		if b, err := os.ReadFile(path); err == nil {
			_ = json.Unmarshal(b, &kept)
		}
	}
	return kept
}

func writeKept(dir string, kept map[string]conflict) error {
	data, err := json.Marshal(kept)
	if err != nil {
		return err
	}
	path, err := keptPath(dir)
	if err != nil {
		return err
	}
	return walk.WriteFile(path, data)
}

// noteClash says a sync can't combine two versions of one media file, and notes each file it stopped
// over so `v2 sync --keep` can answer it. both is the files both sides changed, theirs names the
// versions coming in ("main's V3"). With none it changes nothing and returns nil.
func noteClash(dir string, sides [3]map[string]asset, both []string, theirs string) error {
	if len(both) == 0 {
		return nil
	}
	if err := noteConflicts(dir, sides, both); err != nil {
		return err
	}
	files := strings.Join(both, " ")
	return fmt.Errorf("nothing changed, and nothing was downloaded: %s changed both in your versions and in %s, and v2 can't combine two versions of a media file. To watch both, run `v2 diff` for the versions in this folder, and open the project on v2.video for the ones coming in. Ask the user which to keep, then run `v2 sync --keep mine %s` to keep yours, or `v2 sync --keep theirs %s` to take %s's; for some of each, run one, then the other", strings.Join(both, ", "), theirs, files, files, theirs)
}

// refuseClash refuses a sync of the versions at tip, theirs, before it downloads their media or
// changes anything, when both sides changed the same media file. With unsaved changes in the folder
// (dirty), the folder's side is the media in the folder now: a sync commits that first, so it is what
// git combines. It forgets the versions fetched under syncRefs, so a stopped run leaves nothing
// behind and the next one asks the same question.
func refuseClash(dir, tip, theirs string, dirty bool) error {
	sides, _, both, err := mediaSides(dir, tip)
	if err != nil {
		return err
	}
	if dirty {
		if sides[1], err = diskMedia(dir); err != nil {
			return err
		}
		info, err := commitAt(dir, "HEAD")
		if err != nil {
			return err
		}
		_, both = settleMedia(sides[0], sides[1], sides[2], info.Render, readKept(dir))
	}
	err = noteClash(dir, sides, both, theirs)
	if err == nil {
		return nil
	}
	if e := dropRefs(dir, syncRefs); e != nil {
		return e
	}
	return err
}

// noteConflicts notes the media files in both, which both sides changed, with each side's version.
// A side already kept for one stays only while the versions are the same.
func noteConflicts(dir string, sides [3]map[string]asset, both []string) error {
	kept := readKept(dir)
	for _, p := range both {
		now := conflict{Mine: sides[1][p].Sha256, Theirs: sides[2][p].Sha256}
		if was := kept[p]; was.Mine != now.Mine || was.Theirs != now.Theirs {
			kept[p] = now
		}
	}
	return writeKept(dir, kept)
}

// dropKept forgets the sides noted for a sync.
func dropKept(dir string) {
	if path, err := keptPath(dir); err == nil {
		_ = os.Remove(path)
	}
}

// syncKeeping syncs, keeping side's version ("mine" or "theirs") of each media file in files where
// both sides changed it.
func syncKeeping(dir, side string, files []string) error {
	root, err := findProject(dir)
	if err != nil {
		return err
	}
	unlock, err := lockGitProject(root)
	if err != nil {
		return err
	}
	defer unlock()
	kept := readKept(root)
	for _, p := range files {
		p, err := projectPath(dir, root, p)
		if err != nil {
			return err
		}
		// Only a conflict a sync stopped over is answered; for any other file the sync asks.
		if c, ok := kept[p]; ok {
			c.Side = side
			kept[p] = c
		}
	}
	if err := writeKept(root, kept); err != nil {
		return err
	}
	return runSyncLocked(root)
}

// projectPath is p, given from the folder dir the command runs in, as a path in the project at root.
func projectPath(dir, root, p string) (string, error) {
	abs, err := filepath.Abs(filepath.Join(dir, p))
	if err != nil {
		return "", err
	}
	if rel, err := filepath.Rel(root, abs); err == nil {
		p = filepath.ToSlash(rel)
	}
	return p, nil
}

// halfway is the file that says a sync's git merge started and v2's records and media aren't
// settled yet. It holds the owner's version being brought in, then what the sync says it brought
// in. A run stopped before it is removed is finished by `v2 sync`.
func halfway(dir string) (string, error) {
	return gitPath(dir, "v2-sync")
}

// stopped says which version a sync stopped halfway was bringing in, and what it said it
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

// resume finishes a sync that was stopped after git started merging, and says it did. One stopped
// while git was starting its merge is undone, so the sync starts again.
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

// abandon puts the folder back on HEAD after a sync stopped before git said it was merging. v2 had
// placed no media yet, and may have fetched some into temporary files. The folder had nothing unsaved
// when the sync started, so every change in it came from the merge: files go back to HEAD's, and files
// only the owner's version at tip has are removed.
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

// dropTemps removes the temporary files a stopped sync left while fetching media for these paths.
func dropTemps(dir string, media ...map[string]asset) {
	for _, m := range media {
		for p := range m {
			tmp := filepath.Join(dir, p) + ".restore.v2tmp"
			_ = os.Remove(tmp)
			_ = os.Remove(tmp + ".v2tmp") // the store's own, while it copies
		}
	}
}

// settle settles v2's records and the media of the sync git is merging, and says what is left to do.
// Run again, it does the same: a sync stopped before it was done is finished this way. fetched is
// the media already fetched into temporary files, or nil to fetch it.
func settle(dir, owner, said string, fetched map[string]string) error {
	sides, settled, _, err := mediaSides(dir, "MERGE_HEAD")
	if err != nil {
		return err
	}
	current := sides[1]
	if fetched == nil {
		dropTemps(dir, sides[0], sides[1], sides[2], settled)
		current, fetched, err = fetchRest(dir, sides, settled)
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
	stoppedAt := func(path string, err error) error {
		return fmt.Errorf("sync stopped halfway at %s: %w; run `v2 sync` again to finish it", path, err)
	}
	if path, err := removeMedia(dir, current, settled); err != nil {
		return stoppedAt(path, err)
	}
	placed := map[string]string{}
	for path, tmp := range fetched {
		if err := os.Rename(tmp, filepath.Join(dir, path)); err != nil {
			return stoppedAt(path, err)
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
		// that side's, and there is nothing to render; a save still makes them a version (unversioned).
		if _, err := gitx.Run(dir, append(fallbackIdentity(dir), "commit", "-q", "--no-edit", "-m", said)...); err != nil {
			return err
		}
	}
	mark, err := halfway(dir)
	if err == nil {
		err = os.Remove(mark)
	}
	if err != nil {
		return fmt.Errorf("%s, but couldn't note that it's done: %w", said, err)
	}
	if !render {
		if unversioned(dir) {
			fmt.Printf("%s: nothing to render. Run `v2 save` and `v2 push` so v2.video has it\n", said)
		} else {
			fmt.Printf("%s: nothing to render or save\n", said)
		}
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

func refuseMediaMadeSince(media, ours, theirs map[string]asset) error {
	var dirty []string
	for _, p := range slices.Sorted(maps.Keys(media)) {
		dirty = appendUnmoved(dirty, p, media[p].Sha256, []map[string]asset{ours, theirs}, func(m map[string]asset) string { return m[p].Sha256 })
	}
	return refuseLosing(dirty, "finish the sync", "sync")
}

// addOnDisk adds to media what the folder has now, media or text, at each path of named that media lacks.
func addOnDisk(dir string, media, named map[string]asset) error {
	for p := range named {
		if _, ok := media[p]; ok {
			continue
		}
		sum, err := store.Hash(filepath.Join(dir, p))
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return err
		}
		media[p] = asset{Sha256: sum}
	}
	return nil
}

func fetchRest(dir string, sides [3]map[string]asset, settled map[string]asset) (map[string]asset, map[string]string, error) {
	media, err := diskMedia(dir)
	if err != nil {
		return nil, nil, err
	}
	// Text written over a video since isn't media on disk, and would be replaced all the same.
	if err := addOnDisk(dir, media, settled); err != nil {
		return nil, nil, err
	}
	if err := refuseMediaMadeSince(media, sides[1], sides[2]); err != nil {
		return nil, nil, err
	}
	if err := roomToMove(dir, "finish the sync", media, settled); err != nil {
		return nil, nil, err
	}
	fetched, err := fetchMedia(dir, "finish the sync", media, settled)
	return media, fetched, err
}

// settleMedia combines two sides' media with the version they both came from, path by path: what one
// side changed is taken from it. A path both changed is kept as ours when it's the render, which is made
// again, or the side kept for that very conflict; any other is listed in both.
func settleMedia(base, ours, theirs map[string]asset, render string, kept map[string]conflict) (map[string]asset, []string) {
	settled := maps.Clone(ours)
	var both []string
	paths := slices.Sorted(maps.Keys(base))
	paths = append(paths, slices.Sorted(maps.Keys(ours))...)
	paths = append(paths, slices.Sorted(maps.Keys(theirs))...)
	slices.Sort(paths)
	for _, p := range slices.Compact(paths) {
		b, o, t := base[p].Sha256, ours[p].Sha256, theirs[p].Sha256
		side := ""
		if c := kept[p]; c.Mine == o && c.Theirs == t {
			side = c.Side
		}
		switch {
		case o == t || t == b:
		case o == b && t == "":
			delete(settled, p)
		case o == b:
			settled[p] = theirs[p]
		case p == render || side == "mine":
		case side == "theirs" && t == "":
			delete(settled, p)
		case side == "theirs":
			settled[p] = theirs[p]
		default:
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

// refuseStopped refuses a save after a sync stopped before it settled v2's records and the media.
func refuseStopped(dir string) error {
	if _, said := stopped(dir); said != "" || stoppedMove(dir) != "" || (unmerged(dir) && !merging(dir)) {
		return refuseSync(dir, "saved")
	}
	return nil
}

// refuseUnfinished refuses a save during a sync that isn't finished: one stopped, a file that still
// has the lines git marked, or both sides' changes combined and the render still one side's old one.
func refuseUnfinished(dir, render string, assets map[string]asset) error {
	if err := refuseStopped(dir); err != nil {
		return err
	}
	if !merging(dir) {
		return nil
	}
	marked, deleted := clashes(dir, sideOf(dir))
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
			return fmt.Errorf("nothing saved: %s is still a video from before `v2 sync` combined %s with yours; render the video again, then save", render, broughtIn(dir))
		}
	}
	return nil
}

// merging says whether a sync is under way: git is merging, and the next save finishes it.
func merging(dir string) bool {
	_, err := gitx.Run(dir, "rev-parse", "-q", "--verify", "MERGE_HEAD")
	return err == nil
}

// underway says what is left of a sync that is under way.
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
	return fmt.Errorf("a sync is under way: once %s, run `v2 save` and `v2 push` to finish it. %s", strings.Join(left, ", and "), undoIt)
}

// broughtIn names what a sync under way brought in: main's changes into a branch, or, in a sync over
// the folder's own unpushed work (combineOwn), the newer versions on v2.video.
func broughtIn(dir string) string {
	if readOwn(dir) == nil {
		return "main's changes"
	}
	return "v2.video's newer versions"
}

// undoIt says how to go back to before a sync.
const undoIt = "To go back to before it instead, run `v2 sync --undo`"

// refuseSync refuses a command that would lose a sync under way, or take the files of a move that was
// stopped for the user's own. done says what isn't done.
func refuseSync(dir, done string) error {
	_, said := stopped(dir)
	switch again := stoppedMove(dir); {
	case again != "":
		return fmt.Errorf("nothing %s: `v2 %s` was stopped before it finished, so the files are partly moved; run `v2 %s` again to finish it", done, again, again)
	case said != "" || (unmerged(dir) && !merging(dir)):
		return fmt.Errorf("nothing %s: `v2 sync` was stopped before it finished; run `v2 sync` again to finish it. %s", done, undoIt)
	case merging(dir):
		return fmt.Errorf("nothing %s: a sync is under way, and %s it brought in aren't saved yet. Finish it (run `v2 sync` to see what's left), or run `v2 sync --undo` to go back to before it", done, broughtIn(dir))
	}
	return nil
}

// undoSync takes the folder back to its newest version, as it was before a sync that is under
// way or was stopped: git's merge is undone, and every media file either side names is put back.
func undoSync(dir string) error {
	dir, err := findProject(dir)
	if err != nil {
		return err
	}
	unlock, err := lockGitProject(dir)
	if err != nil {
		return err
	}
	defer unlock()
	tip, said := stopped(dir)
	switch again := stoppedMove(dir); {
	case merging(dir):
		return undoMerge(dir, "MERGE_HEAD")
	case again == undoAgain:
		return undoMerge(dir, moveTargets(dir)[0])
	case said == "" && again == "sync":
		return undoMove(dir)
	case said == "":
		return errors.New("nothing changed: no sync is under way, so there is nothing to undo")
	}
	if err := abandon(dir, tip); err != nil {
		return err
	}
	return undone(dir)
}

const undoAgain = "sync --undo"

// undoMerge undoes git's merge of theirs, then puts the media back. Git goes first because it refuses
// over text edited since, and then no media may have changed.
func undoMerge(dir, theirs string) error {
	sides, settled, _, err := mediaSides(dir, theirs)
	if err != nil {
		return err
	}
	ours := sides[1]
	// What is on disk may be either side's, or a render made since: hash it, rather than trust a record.
	current := map[string]asset{}
	either := maps.Clone(ours)
	maps.Copy(either, sides[2])
	if err := addOnDisk(dir, current, either); err != nil {
		return fmt.Errorf("nothing undone: %w", err)
	}
	if err := refuseUndoOver(current, ours, sides[2]); err != nil {
		return err
	}
	dropTemps(dir, sides[0], sides[1], sides[2], settled)
	if err := roomToMove(dir, "undo the sync", current, ours); err != nil {
		return err
	}
	fetched, err := fetchMedia(dir, "undo the sync", current, ours)
	defer removeTemps(fetched)
	if err != nil {
		return err
	}
	if merging(dir) {
		if err := startMove(dir, undoAgain, theirs); err != nil {
			return err
		}
		if _, err := gitx.Run(dir, "merge", "--abort"); err != nil {
			return errors.Join(err, endMove(dir))
		}
	}
	stoppedAt := func(path string, err error) error {
		return fmt.Errorf("undoing the sync stopped halfway at %s; run `v2 %s` again to finish it: %w", path, undoAgain, err)
	}
	if path, err := removeMedia(dir, current, ours); err != nil {
		return stoppedAt(path, err)
	}
	placed := map[string]string{}
	for path, tmp := range fetched {
		if err := os.Rename(tmp, filepath.Join(dir, path)); err != nil {
			return stoppedAt(path, err)
		}
		placed[path] = ours[path].Sha256
	}
	if err := walk.Remember(dir, placed); err != nil {
		return err
	}
	if mark, err := halfway(dir); err == nil {
		_ = os.Remove(mark)
	}
	if err := endMove(dir); err != nil {
		return err
	}
	if err := undoOwn(dir); err != nil {
		return err
	}
	return undone(dir)
}

func refuseUndoOver(current, ours, theirs map[string]asset) error {
	var made []string
	for _, p := range slices.Sorted(maps.Keys(current)) {
		if sum := current[p].Sha256; sum != ours[p].Sha256 && sum != theirs[p].Sha256 {
			made = append(made, p)
		}
	}
	if len(made) == 0 {
		return nil
	}
	return fmt.Errorf("nothing undone: undoing the sync would replace media made since that isn't saved:\n  %s\nTo keep a file, move it out of the folder; to drop it, delete it. Then run `v2 %s` again", strings.Join(firstTen(made), "\n  "), undoAgain)
}

func undoMove(dir string) error {
	if err := refuseUnmoved(dir, "undo the sync", undoAgain); err != nil {
		return err
	}
	if err := settleOwn(dir); err != nil {
		return err
	}
	if stoppedMove(dir) != "" {
		if err := moveBackToUnsaved(dir, "undo the sync"); err != nil {
			return err
		}
	}
	return undone(dir)
}

func moveBackToUnsaved(dir, what string) error {
	if err := moveTo(dir, "HEAD", what, "sync"); err != nil {
		return err
	}
	if err := dropRefs(dir, syncRefs); err != nil {
		return err
	}
	if err := endMove(dir); err != nil {
		return err
	}
	return undoOwn(dir)
}

func undone(dir string) error {
	here, err := newestOn(dir, versionRefs(dir))
	if err != nil {
		return err
	}
	dropKept(dir)
	fmt.Printf("undid the sync: this folder is as it was at %s, before `v2 sync`\n", versionName(currentBranch(dir), tagOf(here)))
	return nil
}

// keepOrDrop says how to decide about a file one side deleted and the other changed.
const keepOrDrop = "ask the user whether to keep each file one side deleted, then delete the file to drop it, or run `v2 sync --keep <file>` to keep it as it is now"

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

// keepFiles keeps files one side deleted and the other changed in a sync under way, as they are
// in the folder now.
func keepFiles(dir string, paths []string) error {
	root, err := findProject(dir)
	if err != nil {
		return err
	}
	unlock, err := lockGitProject(root)
	if err != nil {
		return err
	}
	defer unlock()
	if !merging(root) {
		if err := refuseSync(root, "kept"); err != nil {
			return err
		}
		return errors.New("nothing changed: no sync is under way, so there is nothing to keep")
	}
	_, deleted := clashes(root, sideOf(root))
	for i, p := range paths {
		paths[i], err = projectPath(dir, root, p)
		if err != nil {
			return err
		}
		if deleted[paths[i]] == "" {
			return fmt.Errorf("nothing changed: %s isn't a file in this folder that one side deleted and the other changed", paths[i])
		}
	}
	if _, err := gitx.Run(root, append([]string{"add", "--"}, paths...)...); err != nil {
		return err
	}
	fmt.Printf("kept %s; %s\n", strings.Join(paths, ", "), underway(root, sideOf(root)))
	return nil
}

// holds says whether rev's history has commit.
func holds(dir, rev, commit string) bool {
	_, err := gitx.Run(dir, "merge-base", "--is-ancestor", commit, rev)
	return err == nil
}

// span names versions like "V3" or "V3-V5".
func span(versions []siteVersion) string {
	first, last := versions[0].N, versions[len(versions)-1].N
	if first == last {
		return fmt.Sprintf("V%d", first)
	}
	return fmt.Sprintf("V%d-V%d", first, last)
}
