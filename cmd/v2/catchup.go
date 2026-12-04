package main

// v2 catchup: bring in the video's versions on v2.video that this folder doesn't have yet, like one
// the owner merged on the site from someone's own versions, or one pushed from another computer.

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/agentnativeinc/v2/internal/gitx"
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
	var head struct{ N whole }
	if err := l.callCtx(ctx, "query", "cli:head", l.authed(map[string]any{"videoId": videoID}), &head); err != nil { // offline, or a site without cli:head
		return nil
	}
	here, err := newestHere(dir)
	if err != nil || int(head.N) <= here {
		return err
	}
	return fmt.Errorf("nothing %s: this video has a newer version on v2.video (V%d) that this folder doesn't have. Run `v2 catchup` to bring it in, then `v2 %s` again", done, int(head.N), again)
}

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
	here, err := newestHere(dir)
	if err != nil {
		return err
	}
	newer, err := newerVersions(dir, append(plan.git, plan.replay...), here)
	if err != nil || len(newer) == 0 {
		if err == nil {
			fmt.Printf("already up to date: v%d is the newest version on v2.video\n", here)
		}
		return err
	}
	tip := newer[len(newer)-1]
	names := fmt.Sprintf("V%d", newer[0].N)
	if len(newer) > 1 {
		names += fmt.Sprintf("-V%d", tip.N)
	}
	if dirty, err := unsaved(dir); err != nil || len(dirty) > 0 {
		if err != nil {
			return err
		}
		return fmt.Errorf("nothing changed: v2 catchup brings in %s only when nothing is unsaved, and this folder has %d unsaved change(s):\n  %s\n"+
			"Copy them out of the folder and undo them here, run `v2 catchup`, then make them again on top of %s", names, len(dirty), strings.Join(dirty, "\n  "), tip.tag())
	}

	c := &cloner{l: l, videoID: videoID, dir: dir, objects: objectsDir(dir), skipped: map[string]bool{}, placed: map[string]string{}}
	if err := c.fetchHistory(newer, catchupRefs); err != nil {
		return err
	}
	if err := checkTakes(c, newer, fetchedAs(here)); err != nil {
		return err
	}
	media, err := c.gitMedia(newer, catchupRefs)
	if err != nil {
		return err
	}
	if err := c.fetch("media", media); err != nil {
		return err
	}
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
	whose := ""
	if info, err := commitAt(dir, tip.tag()); err == nil && info.From != nil {
		whose = fmt.Sprintf(" (%s's version, merged on v2.video)", info.From.By)
	}
	fmt.Printf("brought in %s%s: this folder is on %s now\n", names, whose, tip.tag())
	return nil
}

// fetchedAs names version n's commit during a catch-up of a folder whose newest is here.
func fetchedAs(here int) func(n int) string {
	return func(n int) string {
		if n > here {
			return catchupRefs + tagOf(n)
		}
		return tagOf(n)
	}
}

// newerVersions returns the site's versions after here, the folder's newest. The site's version here
// must be the folder's own: one saved here and never pushed is a different version of that number.
func newerVersions(dir string, site []siteVersion, here int) ([]siteVersion, error) {
	i := slices.IndexFunc(site, func(v siteVersion) bool { return int(v.N) == here })
	if i >= 0 && site[i].Commit != "" {
		mine, err := gitx.Run(dir, "rev-parse", tagOf(here)+"^{commit}")
		if err != nil {
			return nil, err
		}
		if strings.TrimSpace(mine) != site[i].Commit {
			return nil, fmt.Errorf("nothing changed: this folder's v%d isn't the V%d on v2.video (it was saved here and never pushed), so v2 catchup can't bring in the newer versions on top of it", here, here)
		}
	}
	var newer []siteVersion
	for _, v := range site {
		if int(v.N) <= here {
			continue
		}
		if v.Commit == "" {
			return nil, fmt.Errorf("V%d on v2.video wasn't pushed with v2, so it can't be brought in; clone the video again into a new folder", v.N)
		}
		newer = append(newer, v)
	}
	return newer, nil
}
