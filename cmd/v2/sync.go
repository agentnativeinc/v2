package main

// v2 sync: bring in what's newer on v2.video. On main, main's versions this folder doesn't have yet,
// like one merged on the site or pushed from another computer. On a branch, first the branch's own
// newer versions, pushed by someone else or from another folder, then main's newer versions.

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

// syncRefs holds the versions sync fetched until the folder is on them, so a stopped run leaves no
// version behind.
const syncRefs = "refs/v2/sync/"

// refuseBehind fails a command that would add to the versions of the branch the folder is on when that
// branch on v2.video has a newer one, or was merged and is closed. done and again finish its message
// ("saved", "save"); finishesSync lets it save a sync under way on a closed branch. Only a folder of a
// pushed video asks, and a site that doesn't answer within headWait lets the command go on. It returns
// what the site answered, if anything.
func refuseBehind(dir, done, again string, finishesSync bool) (siteHead, error) {
	videoID := gitx.Config(dir, "v2.video")
	if videoID == "" {
		return siteHead{}, nil
	}
	l, err := readLogin()
	if err != nil { // signed out: no check
		return siteHead{}, nil
	}
	branch := currentBranch(dir)
	ctx, cancel := context.WithTimeout(context.Background(), headWait)
	defer cancel()
	head, ok, err := askHead(ctx, l, videoID, branch)
	if err != nil || !ok { // offline, a site without cli:head, or a branch not on v2.video yet
		return siteHead{}, nil
	}
	if branch == "main" && head.Role == "collaborator" {
		noteRole(dir, head.Role)
		return head, refuseMain(dir, done)
	}
	// A sync under way on a closed branch is saved there, and the next sync moves it to main.
	if head.MergedAs > 0 && (!finishesSync || !merging(dir)) {
		return head, fmt.Errorf("nothing %s: %s was merged into main as V%d, so it's closed. Run `v2 sync` to move this folder to main with your work, then make a new branch for it: `v2 branch <name>`", done, branch, int(head.MergedAs))
	}
	refs := versionRefs(dir)
	here, err := newestOn(dir, refs)
	if err != nil {
		return head, err
	}
	// The site's newest is this folder's own, or else the site has one this folder doesn't: merged or
	// pushed from another folder after this folder's was saved and not pushed.
	if n := int(head.N); n <= here && (n == 0 || head.Commit == "" || sameCommit(dir, refs, n, head.Commit)) {
		return head, nil
	}
	if branch != "main" {
		return head, fmt.Errorf("nothing %s: %s has a newer version on v2.video (v%d, %s) that this folder doesn't have. Run `v2 sync` to bring it in, then `v2 %s` again", done, branch, int(head.N), head.By, again)
	}
	return head, fmt.Errorf("nothing %s: this video has a newer version on v2.video (V%d) that this folder doesn't have. Run `v2 sync` to bring it in, then `v2 %s` again", done, int(head.N), again)
}

// sameCommit says whether this folder's version n, under refs, is commit.
func sameCommit(dir, refs string, n int, commit string) bool {
	mine, err := gitx.Run(dir, "rev-parse", "-q", "--verify", refs+tagOf(n)+"^{commit}")
	return err == nil && strings.TrimSpace(mine) == commit
}

// siteSide is what git's markers and sync's messages call the side a sync over the folder's own work
// brings in. A sync of main into a branch calls its side "main".
const siteSide = "v2.video"

// sideOf names the side the sync under way brings in.
func sideOf(dir string) string {
	if readOwn(dir) != nil {
		return siteSide
	}
	return "main"
}

func runSync(dir string) error {
	dir, err := findProject(dir)
	if err != nil {
		return err
	}
	unlock, err := lockGitProject(dir)
	if err != nil {
		return err
	}
	defer unlock()
	return runSyncLocked(dir)
}

func runSyncLocked(dir string) error {
	err := syncFolder(dir)
	_, unfinished := stopped(dir)
	mediaPlaced := merging(dir) && unfinished == ""
	if err == nil || mediaPlaced {
		dropKept(dir)
	}
	return err
}

// syncFolder is runSync in the project at dir.
func syncFolder(dir string) error {
	branch := currentBranch(dir)
	videoID := gitx.Config(dir, "v2.video")
	if videoID == "" && branch == "main" {
		return errors.New("this folder isn't on v2.video yet, so there is nothing to sync with; `v2 push` puts it there")
	}
	if err := settleOwn(dir); err != nil {
		return err
	}
	if finished, err := resume(dir, sideOf(dir)); finished || err != nil {
		return err
	}
	if merging(dir) || unmerged(dir) {
		return underway(dir, sideOf(dir))
	}
	if videoID == "" {
		return syncFromMain(dir, branch)
	}
	l, err := readLogin()
	if err != nil {
		return err
	}
	c := newCloner(l, videoID, dir)
	if branch == "main" {
		return syncMain(dir, c)
	}
	head, onSite, err := askHead(context.Background(), l, videoID, branch)
	if err != nil {
		// A branch never pushed has nothing of its own on v2.video, and merges without the site, so its
		// sync works without the site too: main stays as this folder has it.
		if branchConfig(dir, branch, "video") == "" && errors.Is(err, errUnreachable) {
			return syncFromMain(dir, branch)
		}
		return err
	}
	if onSite {
		b, err := askBranch(l, videoID, branch)
		if err != nil {
			return err
		}
		if err := syncOwn(dir, c, branch, b); err != nil || merging(dir) {
			if err == nil && head.MergedAs > 0 {
				fmt.Printf("%s was merged as V%d, so once this is saved, `v2 sync` again moves this folder to main with your work\n", branch, int(head.MergedAs))
			}
			return err
		}
		if head.MergedAs > 0 {
			return syncClosed(dir, c, branch, int(head.MergedAs), b.Commit)
		}
	}
	if err := saveFirst(dir); err != nil {
		return err
	}
	if err := bringMain(dir, c, 0); err != nil {
		return err
	}
	return syncFromMain(dir, branch)
}

func newCloner(l login, videoID, dir string) *cloner {
	return &cloner{l: l, videoID: videoID, dir: dir, objects: objectsDir(dir), skipped: map[string]bool{}, placed: map[string]string{}}
}

// syncUnsaved is the folder's unsaved changes as a sync sees them: none while a move a sync began is
// stopped, since then they are only the files it partly moved, and running it again finishes the move.
func syncUnsaved(dir string) ([]string, error) {
	if stoppedMove(dir) == "sync" {
		return nil, refuseUnmoved(dir, "finish `v2 sync`", "sync")
	}
	return unsaved(dir)
}

// saveFirst refuses to bring main into a branch with unsaved work: git combines saved versions.
func saveFirst(dir string) error {
	dirty, err := syncUnsaved(dir)
	if err != nil || len(dirty) == 0 {
		return err
	}
	return fmt.Errorf("nothing changed: save first (`v2 save ...`), then run `v2 sync` again. Unsaved:\n  %s", strings.Join(dirty, "\n  "))
}

// siteMain is main's versions on v2.video, checked like a clone's, since their hashes become paths in
// .v2/objects. It also notes which of this folder's branches were merged there, and the person's role,
// which an organization's owner can change.
func siteMain(c *cloner) ([]siteVersion, error) {
	p, err := askVideo(c.l, c.videoID)
	if err != nil {
		return nil, err
	}
	noteRole(c.dir, p.Role)
	if err := recordMerged(c.dir, p.Branches); err != nil {
		return nil, err
	}
	plan, err := planClone(p)
	return slices.Concat(plan.git, plan.replay), err
}

// recordMerged notes, for each branch merged on v2.video, which of main's versions it became, so the
// branch list, switch, save and push all treat it as closed, `v2 branch` doesn't make another of that
// name, and sync names the branch a merged version came from. A folder sees a merge of a branch it isn't
// on only here: nothing else looks the branch up again.
func recordMerged(dir string, site []branchSummary) error {
	for _, b := range site {
		if b.MergedAs == 0 || !branchName.MatchString(b.Name) {
			continue
		}
		if branchConfig(dir, b.Name, "merged") != "" {
			continue
		}
		// Versions saved here and never pushed weren't merged. The branch stays open here, so they stay
		// within reach: a sync on it moves them to main, unsaved, for a new branch. On it, this sync does.
		n := unpushed(dir, b.Name, int(b.LatestN), b.Commit)
		if n > 0 && b.Name != currentBranch(dir) {
			fmt.Printf("%s was merged on v2.video as V%d without %s, saved here and never pushed. To keep that work, run `v2 switch %s` and `v2 sync`: they move it to main, unsaved, for a new branch\n", b.Name, int(b.MergedAs), versionName(b.Name, tagOf(n)), b.Name)
		}
		if n > 0 {
			continue
		}
		if _, err := gitx.Run(dir, "config", "branch."+b.Name+".v2merged", tagOf(int(b.MergedAs))); err != nil {
			return err
		}
	}
	return nil
}

// unpushed is the newest version of branch name saved here when v2.video's newest, latest with commit,
// doesn't hold it, or 0: this folder has work on the branch the site doesn't.
func unpushed(dir, name string, latest int, commit string) int {
	here, err := newestOn(dir, branchRefs+name+"/")
	if err != nil || here == 0 {
		return 0
	}
	ref := branchRefs + name + "/" + tagOf(here)
	// A site newest this folder hasn't fetched is a version pushed from somewhere else, after this one.
	if here > latest || (hasRef(dir, commit+"^{commit}") && !holds(dir, commit, ref)) {
		return here
	}
	return 0
}

// syncMain brings main's newer versions on v2.video into a folder on main, under its own versions saved
// here and never pushed, and its unsaved work.
func syncMain(dir string, c *cloner) error {
	site, err := siteMain(c)
	if err != nil {
		return err
	}
	here, err := newestOn(dir, "refs/tags/")
	if err != nil {
		return err
	}
	shared := sharedWith(dir, "refs/tags/", site, here)
	newer, err := newerVersions(site, shared)
	if err != nil {
		return err
	}
	if len(newer) == 0 {
		switch {
		case here > shared && gitx.Config(dir, "v2.role") == "collaborator":
			fmt.Printf("already up to date: V%d is the newest version on v2.video. This folder's newer versions can't go to main: %s\n", shared, ownersMain)
		case here > shared:
			fmt.Printf("already up to date: V%d is the newest version on v2.video, and this folder's newer versions aren't pushed yet; `v2 push` sends them\n", shared)
		default:
			fmt.Printf("already up to date: v%d is the newest version on v2.video\n", here)
		}
		return nil
	}
	dirty, err := syncUnsaved(dir)
	if err != nil {
		return err
	}
	tip := newer[len(newer)-1]
	// A collaborator can't save on main, so they could never finish the combine this would start.
	if len(dirty) > 0 || here > shared {
		if err := refuseMain(dir, "changed"); err != nil {
			return err
		}
	}
	if err := stuckOn(c, c.bringHistory(newer, syncRefs, fetchedAs("refs/tags/", shared))); err != nil {
		return err
	}
	if err := refuseClash(dir, tip.Commit, siteSide+"'s "+span(newer), len(dirty) > 0); err != nil {
		return err
	}
	if err := stuckOn(c, c.bringMedia(newer, syncRefs)); err != nil {
		return err
	}
	sayCameIn(dir, span(newer), credit(newBy(newer)), sharedRef("refs/tags/", shared), refsOf(newer, syncRefs))
	if here > shared || len(dirty) > 0 || !holds(dir, tip.Commit, "HEAD") {
		return combineOwn(dir, "refs/tags/", shared, here, newer, span(newer), len(dirty) > 0)
	}
	if err := moveToSite(dir, "refs/tags/", newer, span(newer)); err != nil {
		return err
	}
	fmt.Printf("brought in %s%s: this folder is on V%d now\n", span(newer), whoseMerges(dir, newer), int(tip.N))
	return nil
}

// syncOwn brings in branch's newer versions on v2.video, b, under the versions saved here and never
// pushed, and the unsaved work.
func syncOwn(dir string, c *cloner, branch string, b siteBranch) error {
	if fork, _ := strconv.Atoi(branchConfig(dir, branch, "fork")); fork != int(b.Fork) {
		return fmt.Errorf("nothing changed: %s on v2.video is another branch, made by %s from main's V%d, and this folder's is from V%d. Make a branch with another name for this work: `v2 switch main`, then `v2 branch <name>`", branch, b.By, int(b.Fork), fork)
	}
	versions, err := b.pushedVersions(branch)
	if err != nil {
		return err
	}
	refs := branchRefs + branch + "/"
	here, err := newestOn(dir, refs)
	if err != nil {
		return err
	}
	shared := sharedWith(dir, refs, versions, here)
	newer, err := newerVersions(versions, shared)
	if err != nil || len(newer) == 0 {
		return err
	}
	dirty, err := syncUnsaved(dir)
	if err != nil {
		return err
	}
	if err := c.fetchHistory(newer, refs, syncRefs); err != nil {
		return err
	}
	tip := newer[len(newer)-1]
	names := versionName(branch, strings.ToLower(span(newer)))
	if err := refuseClash(dir, tip.Commit, siteSide+"'s "+names, len(dirty) > 0); err != nil {
		return err
	}
	media, err := c.gitMedia([]siteVersion{tip}, syncRefs)
	if err != nil {
		return err
	}
	if err := c.fetch("media", media); err != nil {
		return err
	}
	sayCameIn(dir, names, credit(newBy(newer)), sharedRef(refs, shared), refsOf(newer, syncRefs))
	// Work of this folder's own is what the site's newest doesn't hold: versions saved here, unsaved
	// changes, and a merge an earlier sync committed with nothing to render, which has no number.
	if here > shared || len(dirty) > 0 || !holds(dir, tip.Commit, "HEAD") {
		return combineOwn(dir, refs, shared, here, newer, names, len(dirty) > 0)
	}
	if err := moveToSite(dir, refs, newer, names); err != nil {
		return err
	}
	fmt.Printf("brought in %s, by %s: this folder is on %s now\n", names, credit(newBy(newer)), versionName(branch, tip.tag()))
	return nil
}

// newBy is who pushed versions, each once, in order.
func newBy(versions []siteVersion) []string {
	var by []string
	for _, v := range versions {
		if !slices.Contains(by, v.By) {
			by = append(by, v.By)
		}
	}
	return by
}

// syncClosed moves a folder on branch, merged as main's V merged and so closed, to main. The folder
// holds the branch's newest version on v2.video, newest. With no work of its own since, it goes to
// main's newest. Otherwise it goes to main's merged version, which has the same files as newest, with
// that work unsaved in the files, for a new branch.
func syncClosed(dir string, c *cloner, branch string, merged int, newest string) error {
	dirty, err := syncUnsaved(dir)
	if err != nil {
		return err
	}
	head, err := gitx.Run(dir, "rev-parse", "HEAD")
	if err != nil {
		return err
	}
	work := len(dirty) > 0 || strings.TrimSpace(head) != newest
	upTo := 0
	if work {
		upTo = merged
		// The versions saved here after the branch's newest on v2.video keep no number of their own
		// here: their work goes into the files, so their prompts go to the next save.
		if err := noteCarry(dir, branchRefs+branch+"/", newest); err != nil {
			return err
		}
	}
	if err := bringMain(dir, c, upTo); err != nil {
		return err
	}
	if _, err := gitx.Run(dir, "config", "branch."+branch+".v2merged", tagOf(merged)); err != nil {
		return err
	}
	if !work {
		fmt.Printf("%s was merged as V%d, so it's closed. For more work, make a new branch: `v2 branch <name>`\n", branch, merged)
		return moveOnto(dir, "main", "sync")
	}
	// The files stay as they are; only what git compares them with changes.
	mergedRef := "refs/tags/" + tagOf(merged)
	if _, err := gitx.Run(dir, "update-ref", "refs/heads/main", mergedRef); err != nil {
		return err
	}
	if _, err := gitx.Run(dir, "symbolic-ref", "HEAD", "refs/heads/main"); err != nil {
		return err
	}
	if _, err := gitx.Run(dir, "reset", "-q", mergedRef); err != nil {
		return err
	}
	fmt.Printf("%s was merged as V%d, so it's closed: this folder is on main's V%d now, with your work since in the files, unsaved. Make a new branch for it: `v2 branch <name>`, then save and push\n", branch, merged, merged)
	return nil
}

// bringMain brings main's versions on v2.video that this folder doesn't have in as its tags, up to V
// upTo (0 for all), while the folder is on a branch, and moves main to the newest.
func bringMain(dir string, c *cloner, upTo int) error {
	site, err := siteMain(c)
	if err != nil {
		return err
	}
	here, err := newestOn(dir, "refs/tags/")
	if err != nil {
		return err
	}
	shared := sharedWith(dir, "refs/tags/", site, here)
	if here > shared && gitx.Config(dir, "v2.role") == "collaborator" {
		return fmt.Errorf("nothing changed: main has versions saved in this folder after V%d, and only the video's owner pushes main. Run `v2 switch main` and `v2 branch <name>` to move them to a branch of their own, save and push it, then switch back and sync again", shared)
	}
	if here > shared {
		return fmt.Errorf("nothing changed: main has versions saved in this folder after V%d that aren't on v2.video. Run `v2 switch main` and `v2 sync`, push them, then switch back and sync again", shared)
	}
	newer, err := newerVersions(site, shared)
	if err != nil {
		return err
	}
	if upTo > 0 {
		newer = slices.DeleteFunc(newer, func(v siteVersion) bool { return int(v.N) > upTo })
	}
	if len(newer) > 0 {
		if err := stuckOn(c, c.bringHistory(newer, syncRefs, fetchedAs("refs/tags/", shared))); err != nil {
			return err
		}
		tip := newer[len(newer)-1]
		// A sync refuses unsaved work before it brings main in (saveFirst), so HEAD is the folder's side.
		if err := refuseClash(dir, tip.Commit, fmt.Sprintf("main's V%d", int(tip.N)), false); err != nil {
			return err
		}
		if err := stuckOn(c, c.bringMedia(newer, syncRefs)); err != nil {
			return err
		}
		for _, v := range newer {
			if _, err := gitx.Run(dir, "update-ref", "refs/tags/"+v.tag(), v.Commit); err != nil {
				return err
			}
			if _, err := gitx.Run(dir, "update-ref", "-d", syncRefs+v.tag()); err != nil {
				return err
			}
		}
		here = int(tip.N)
	}
	// Main moves to the newest tag even with nothing newer: a run stopped after the tags were written
	// and before main moved is finished here.
	tip := "refs/tags/" + tagOf(here)
	if here > 0 && holds(dir, tip, "refs/heads/main") {
		_, err = gitx.Run(dir, "update-ref", "refs/heads/main", tip+"^{commit}")
	}
	return err
}

// syncFromMain combines main's newest version in this folder into branch, the folder's.
func syncFromMain(dir, branch string) error {
	main, err := newestOn(dir, "refs/tags/")
	if err != nil {
		return err
	}
	tipRef := "refs/tags/" + tagOf(main)
	if main == 0 || holds(dir, "HEAD", tipRef) {
		fmt.Printf("already up to date: %s holds main's newest version, V%d\n", branch, main)
		return nil
	}
	if err := saveFirst(dir); err != nil {
		return err
	}
	// Before saying anything came in: a sync with no site behind it, or one whose main was already
	// here, reaches its only clash check in combine below, too late for the line above it.
	if err := refuseClash(dir, tipRef, fmt.Sprintf("main's V%d", main), false); err != nil {
		return err
	}
	if err := sayMainCameIn(dir, main); err != nil {
		return err
	}
	here, err := newestOn(dir, versionRefs(dir))
	if err != nil {
		return err
	}
	if here == 0 {
		// No versions of its own yet: the branch starts from main's newest instead.
		if err := moveTo(dir, tipRef, "sync", "sync"); err != nil {
			return err
		}
		if _, err := gitx.Run(dir, "reset", "-q", tipRef); err != nil {
			return err
		}
		if _, err := gitx.Run(dir, "config", "branch."+branch+".v2fork", strconv.Itoa(main)); err != nil {
			return err
		}
		if err := endMove(dir); err != nil {
			return err
		}
		fmt.Printf("brought in main's V%d: %s has no versions yet, so it starts from V%d now\n", main, branch, main)
		return nil
	}
	start, err := gitx.Run(dir, "rev-parse", "HEAD")
	if err != nil {
		return err
	}
	return combine(dir, strings.TrimSpace(start), tipRef, fmt.Sprintf("brought in main's V%d", main), fmt.Sprintf("main's V%d", main), "main")
}

// whoseMerges names, of the versions sync brought in, each one merged from a branch: " (V3 is
// new-intro v2, merged on v2.video)". The branch's name is the one recordMerged noted for that version;
// someone who can't see the video's branches gets "a branch's v2".
func whoseMerges(dir string, newer []siteVersion) string {
	names := map[string]string{}
	out, _ := gitx.Run(dir, "config", "--get-regexp", `^branch\..*\.v2merged$`)
	for line := range strings.Lines(out) {
		if key, v, ok := strings.Cut(strings.TrimSpace(line), " "); ok {
			names[v] = strings.TrimSuffix(strings.TrimPrefix(key, "branch."), ".v2merged")
		}
	}
	var merged []string
	for _, v := range newer {
		if info, err := commitAt(dir, v.tag()); err == nil && info.From != nil {
			what := info.From.name()
			if name := names[v.tag()]; name != "" {
				what = versionName(name, tagOf(info.From.N))
			}
			merged = append(merged, fmt.Sprintf("V%d is %s", v.N, what))
		}
	}
	if len(merged) == 0 {
		return ""
	}
	return " (" + strings.Join(merged, ", ") + ", merged on v2.video)"
}

// sayCameIn says, in one line, what a sync brought in: the versions under the name the sync calls
// them ("new-intro v2-v3", "main's V3"), who saved them (by, "" when nobody is named), what was asked
// for in them, and which files changed. from is the version this folder already had that they build
// on, or "" when it had none of them; refs are the versions themselves, oldest first.
func sayCameIn(dir, names, by, from string, refs []string) {
	var asked []string
	for _, ref := range refs {
		info, err := commitAt(dir, ref)
		switch {
		case err != nil:
		case len(info.Prompts) > 0:
			asked = append(asked, info.Prompts...)
		case len(info.Changes) > 0:
			asked = append(asked, describe(info.Changes))
		case info.Message != "":
			asked = append(asked, info.Message)
		}
	}
	whose, what := "", ""
	if by != "" {
		whose = ", by " + by
	}
	if len(asked) > 0 {
		what = ": " + strings.Join(asked, "; ")
	}
	fmt.Printf("%s came in%s%s. Files changed: %s\n", names, whose, what, orNone(filesChanged(dir, from, refs[len(refs)-1])))
}

// sayMainCameIn says what main's versions in this folder, up to V upTo, bring that the branch the
// folder is on doesn't hold yet.
func sayMainCameIn(dir string, upTo int) error {
	numbers, err := numbersUnder(dir, "refs/tags/")
	if err != nil {
		return err
	}
	from, first, last := "", 0, 0
	var refs []string
	for _, n := range numbers {
		if n > upTo {
			break
		}
		ref := "refs/tags/" + tagOf(n)
		if holds(dir, "HEAD", ref) { // a version the folder's own work already builds on
			from = ref
			continue
		}
		if first == 0 {
			first = n
		}
		last, refs = n, append(refs, ref)
	}
	if len(refs) == 0 {
		return nil
	}
	names := fmt.Sprintf("main's V%d", first)
	if last > first {
		names = fmt.Sprintf("main's V%d-V%d", first, last)
	}
	sayCameIn(dir, names, "", from, refs)
	return nil
}

// filesChanged lists what changed between versions from and to, the way `v2 log` does: the text
// files, then the media added, changed or removed. from is "" when to is the folder's first version.
func filesChanged(dir, from, to string) []string {
	lines, err := recipeChanges(dir, to, from)
	if err != nil {
		return nil
	}
	was := map[string]asset{}
	if from != "" {
		if was, err = assetsAt(dir, from); err != nil {
			return lines
		}
	}
	now, err := assetsAt(dir, to)
	if err != nil {
		return lines
	}
	return firstTen(append(lines, assetChanges(was, now)...))
}

// refsOf names the versions, fetched under into, by their full refs, oldest first.
func refsOf(versions []siteVersion, into string) []string {
	refs := make([]string, 0, len(versions))
	for _, v := range versions {
		refs = append(refs, into+v.tag())
	}
	return refs
}

// sharedRef names the version this folder and v2.video both have under refs, or "" when they share
// none: then everything coming in is new.
func sharedRef(refs string, shared int) string {
	if shared == 0 {
		return ""
	}
	return refs + tagOf(shared)
}

// fetchedAs names version n's commit during a sync of the versions under refs, of a folder whose
// newest version the site has too is shared.
func fetchedAs(refs string, shared int) func(n int) string {
	return func(n int) string {
		if n > shared {
			return syncRefs + tagOf(n)
		}
		return refs + tagOf(n)
	}
}

// sharedWith is the newest version under refs that this folder and v2.video both have, with the same
// commit. The folder's versions after it were saved here and never pushed.
func sharedWith(dir, refs string, site []siteVersion, here int) int {
	for _, v := range slices.Backward(site) {
		if n := int(v.N); n <= here && (v.Commit == "" || sameCommit(dir, refs, n, v.Commit)) {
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
// fetched under syncRefs, and makes them its versions under refs. The errors call them names.
func moveToSite(dir, refs string, newer []siteVersion, names string) error {
	tip := newer[len(newer)-1]
	if err := moveTo(dir, syncRefs+tip.tag(), "bring in "+names, "sync"); err != nil {
		return err
	}
	// HEAD moves before the versions are made: a run stopped in between is finished by running it again.
	if _, err := gitx.Run(dir, "reset", "-q", tip.Commit); err != nil {
		return err
	}
	for _, v := range newer {
		if _, err := gitx.Run(dir, "update-ref", refs+v.tag(), v.Commit); err != nil {
			return err
		}
		if _, err := gitx.Run(dir, "update-ref", "-d", syncRefs+v.tag()); err != nil {
			return err
		}
	}
	return endMove(dir)
}

// combineOwn brings in the site's newer versions under refs, names, under the folder's own work: versions
// saved here after shared and never pushed, and unsaved changes. Git combines both sides, and the
// next save is the version after the site's newest.
func combineOwn(dir, refs string, shared, here int, newer []siteVersion, names string, dirty bool) error {
	tip := newer[len(newer)-1]
	said, theirs := "brought in "+names+" from v2.video", siteSide+"'s "+names
	st, err := startOwn(dir, refs, shared, here, newer, dirty)
	if err != nil {
		return err
	}
	fail := func(err error) error {
		if partlyMoved := stoppedMove(dir) != ""; partlyMoved {
			return err
		}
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
	tipName := versionName(currentBranch(dir), tip.tag())
	if currentBranch(dir) == "main" {
		tipName = fmt.Sprintf("V%d", int(tip.N))
	}
	if !mine {
		// The work here is only a new render of the edit before the site's versions; theirs replaces it.
		if err := moveTo(dir, tip.Commit, "bring in "+names, "sync"); err != nil {
			return fail(err)
		}
		if _, err := gitx.Run(dir, "reset", "-q", tip.Commit); err != nil {
			return err
		}
		if err := st.retag(dir); err != nil {
			return err
		}
		fmt.Printf("brought in %s: this folder is on %s now. The video rendered here was of the edit before it, so its video replaces it\n", names, tipName)
		if err := st.done(dir); err != nil {
			return err
		}
		return endMove(dir)
	}
	err = combine(dir, st.Start, tip.Commit, said, theirs, siteSide)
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
		mine, was := tagOf(here), "was"
		if here > shared+1 {
			mine, was = tagOf(shared+1)+"-"+mine, "were"
		}
		fmt.Printf("%s here %s saved and never pushed: the changes and prompts are in the files too, and the next save is %s\n", versionName(currentBranch(dir), mine), was, tagOf(int(tip.N)+1))
	}
	return err
}

// ownSync is what a sync over the folder's own work changes besides git's merge. It is kept in
// .git/v2-sync-own from before the sync changes anything until it is saved, so one stopped or undone
// puts all of it back: HEAD before it (Start), the site's newest it brings in (Tip), the versions saved
// here that the site's take the numbers of (Tags), the site's versions it adds (Newer), each by its
// full ref, and, when it committed unsaved work, the files save rewrites as they were, as git blobs (""
// for a file that wasn't there).
type ownSync struct {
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
	path := strings.TrimSpace(out)
	if !filepath.IsAbs(path) {
		path = filepath.Join(dir, path)
	}
	return path, nil
}

// startOwn notes, before anything changes, what a sync over the folder's own work will change.
func startOwn(dir, refs string, shared, here int, newer []siteVersion, dirty bool) (*ownSync, error) {
	start, err := gitx.Run(dir, "rev-parse", "HEAD")
	if err != nil {
		return nil, err
	}
	st := &ownSync{Start: strings.TrimSpace(start), Tip: newer[len(newer)-1].Commit, Tags: map[string]string{}, Newer: map[string]string{}}
	for n := shared + 1; n <= here; n++ {
		commit, err := gitx.Run(dir, "rev-parse", refs+tagOf(n)+"^{commit}")
		if err != nil {
			return nil, err
		}
		st.Tags[refs+tagOf(n)] = strings.TrimSpace(commit)
	}
	for _, v := range newer {
		st.Newer[refs+v.tag()] = v.Commit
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
	path, err := gitPath(dir, "v2-sync-own")
	if err != nil {
		return nil, err
	}
	return st, walk.WriteFile(path, data)
}

// readOwn is the sync over the folder's own work noted in it, or nil. One noted on another branch
// counts as none: undoing it here would move this branch.
func readOwn(dir string) *ownSync {
	path, err := gitPath(dir, "v2-sync-own")
	if err != nil {
		return nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var st ownSync
	if json.Unmarshal(data, &st) != nil {
		return nil
	}
	refs := versionRefs(dir)
	for ref := range st.Newer {
		if !strings.HasPrefix(ref, refs) {
			return nil
		}
	}
	return &st
}

// retag makes the folder's versions the site's: the versions saved here and never pushed lose their
// numbers (their work is in HEAD), and the site's newer versions get theirs. Run again, it does the same.
func (st *ownSync) retag(dir string) error {
	// Noted before the numbers move, while the versions losing them are still under their refs.
	if err := noteCarry(dir, versionRefs(dir), st.Tip); err != nil {
		return err
	}
	for ref := range st.Tags {
		if _, err := gitx.Run(dir, "update-ref", "-d", ref); err != nil {
			return err
		}
	}
	for ref, commit := range st.Newer {
		if _, err := gitx.Run(dir, "update-ref", ref, commit); err != nil {
			return err
		}
	}
	return nil
}

// undo puts back what a sync over the folder's own work changed besides git's merge, once that is
// undone: HEAD, unsaved work as unsaved, and the versions.
func (st *ownSync) undo(dir string) error {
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
	for ref := range st.Newer {
		if _, ok := st.Tags[ref]; !ok {
			_, _ = gitx.Run(dir, "update-ref", "-d", ref)
		}
	}
	for ref, commit := range st.Tags {
		if _, err := gitx.Run(dir, "update-ref", ref, commit); err != nil {
			return err
		}
	}
	if err := dropCarry(dir); err != nil {
		return err
	}
	return st.done(dir)
}

// done forgets a sync over the folder's own work, and the versions it fetched.
func (st *ownSync) done(dir string) error {
	if err := dropRefs(dir, syncRefs); err != nil {
		return err
	}
	path, err := gitPath(dir, "v2-sync-own")
	if err != nil {
		return err
	}
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

// finishOwn forgets a sync, and the prompts it noted, once a save has recorded its work: from then on
// undoing it would drop a version.
func finishOwn(dir string) error {
	if err := dropCarry(dir); err != nil {
		return err
	}
	if st := readOwn(dir); st != nil {
		return st.done(dir)
	}
	return nil
}

// undoOwn undoes the rest of a sync over the folder's own work whose git merge was undone. Elsewhere it
// does nothing.
func undoOwn(dir string) error {
	if st := readOwn(dir); st != nil {
		return st.undo(dir)
	}
	return nil
}

// settleOwn readies a folder whose sync over its own work was stopped: one git is merging gets the
// site's versions, as the sync would have given them; one done is forgotten; and one
// stopped before git began, with no note of its own, goes back to before it. A note of its own means
// resume undoes it.
func settleOwn(dir string) error {
	// Another command's move stopped halfway is finished by that command, not by a sync.
	if again := stoppedMove(dir); again != "" && again != "sync" {
		return refuseSync(dir, "changed")
	}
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
	case stoppedMove(dir) != "":
		const what = "finish `v2 sync`"
		if err := refuseUnmoved(dir, what, "sync"); err != nil {
			return err
		}
		return moveBackToUnsaved(dir, what)
	}
	return st.undo(dir)
}

// commitUnsaved commits the folder's unsaved work, media included, the way save does but as no
// version, so a sync can combine it like a saved version. Undoing the sync undoes it.
func commitUnsaved(dir string) error {
	files, err := walk.Scan(dir, roomToSave(dir), func(path string) (string, error) { return store.Put(objectsDir(dir), path) })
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
	_, err = gitx.Run(dir, append(fallbackIdentity(dir), "commit", "-q", "--allow-empty", "-m", "unsaved work, combined by v2 sync")...)
	return err
}

// carryPath is where a sync notes the prompts of versions it left without a number, their work in the
// files: the next save records them with its own, so no prompt is lost with its version. It is written
// once per sync, so a prompt a save already recorded is never noted again.
func carryPath(dir string) (string, error) {
	return gitPath(dir, "v2-carry")
}

// noteCarry notes the prompts of the versions under refs that commit doesn't hold: those are the ones
// a sync left without a number, their work in the files.
func noteCarry(dir, refs, commit string) error {
	numbers, err := numbersUnder(dir, refs)
	if err != nil {
		return err
	}
	var prompts []string
	for _, n := range numbers {
		if holds(dir, commit, refs+tagOf(n)+"^{commit}") {
			continue
		}
		info, err := commitAt(dir, refs+tagOf(n))
		if err != nil {
			return err
		}
		prompts = append(prompts, info.Prompts...)
	}
	if len(prompts) == 0 {
		return nil
	}
	data, err := json.Marshal(prompts)
	if err != nil {
		return err
	}
	path, err := carryPath(dir)
	if err != nil {
		return err
	}
	return walk.WriteFile(path, data)
}

// carriedPrompts is the prompts a sync noted for this save, oldest version first.
func carriedPrompts(dir string) ([]string, error) {
	path, err := carryPath(dir)
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var prompts []string
	if err := json.Unmarshal(data, &prompts); err != nil {
		return nil, fmt.Errorf("bad %s: %w", path, err)
	}
	return prompts, nil
}

// dropCarry forgets the prompts a sync noted, once a save has recorded them or the sync was undone.
func dropCarry(dir string) error {
	path, err := carryPath(dir)
	if err != nil {
		return err
	}
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}
