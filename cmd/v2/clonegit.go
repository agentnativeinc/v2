package main

// Clone's git side: the versions pushed from the CLI come back from their bundles, checked before use.

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/agentnativeinc/v2/internal/gitx"
	"github.com/agentnativeinc/v2/internal/store"
	"github.com/agentnativeinc/v2/internal/walk"
)

// rebuild makes the folder from plan, after checking that each of merges the owner merged from someone's
// versions on v2.video is what `v2 take` reviewed.
func (c *cloner) rebuild(plan clonePlan, merges []siteVersion) error {
	if _, err := gitx.Run(c.dir, "init", "-q"); err != nil {
		return err
	}
	if len(plan.git) == 0 {
		if err := setUpProject(c.dir); err != nil {
			return err
		}
		if err := c.fetchReplayed(plan, nil); err != nil {
			return err
		}
		return c.replay(plan, "")
	}

	tip := plan.git[len(plan.git)-1].tag()
	if err := c.fetchHistory(plan.git, "refs/tags/"); err != nil {
		return stuckOn(c, plan.git, err)
	}
	if err := checkTakes(c, merges, tagOf); err != nil {
		return stuckOn(c, plan.git, err)
	}
	media, err := c.gitMedia(plan.git, "refs/tags/")
	if err != nil {
		return stuckOn(c, plan.git, err)
	}
	if err := c.fetchReplayed(plan, media); err != nil {
		return err
	}
	// The second checkout undoes what setup refreshes in tracked files (AGENTS.md, .gitignore), which a
	// version from an older v2 would otherwise show as unsaved changes.
	if err := checkout(c.dir, tip); err != nil {
		return err
	}
	if err := setUpProject(c.dir); err != nil {
		return err
	}
	if err := checkout(c.dir, tip); err != nil {
		return err
	}
	assets, err := assetsAt(c.dir, tip)
	if err != nil {
		return err
	}
	for _, p := range slices.Sorted(maps.Keys(assets)) {
		if !writable(c.dir, p) {
			return fmt.Errorf("%s: %s can't be written inside the project; refusing to clone it", tip, p)
		}
		if err := c.place(p, assets[p].Sha256); err != nil {
			return err
		}
	}
	info, err := commitAt(c.dir, tip)
	if err != nil {
		return err
	}
	return c.replay(plan, info.Render)
}

// ownLine finishes the clone of someone added to the video: the owner's versions, rebuilt as tags, move
// under mainRefs, and the person's own versions become the folder's tags, with the folder on the newest.
func (c *cloner) ownLine(plan clonePlan) error {
	owners, err := listVersions(c.dir)
	if err != nil {
		return err
	}
	for _, v := range owners {
		if _, err := gitx.Run(c.dir, "update-ref", mainRefs+v, "refs/tags/"+v); err != nil {
			return err
		}
		if _, err := gitx.Run(c.dir, "tag", "-d", v); err != nil {
			return err
		}
	}
	if len(plan.own) == 0 {
		return nil
	}
	if err := c.fetchHistory(plan.own, "refs/tags/"); err != nil {
		return err
	}
	media, err := c.gitMedia(plan.own, "refs/tags/")
	if err != nil {
		return err
	}
	if err := c.fetch("media", media); err != nil {
		return err
	}
	tip := plan.own[len(plan.own)-1].tag()
	// The owner's versions after the fork that the person's versions hold, brought in by catchup or
	// merged from theirs, go under mainRefs too, as catchup keeps them: push builds on them.
	var held []siteVersion
	for _, v := range plan.ahead {
		if v.Commit != "" && holds(c.dir, tip, v.Commit) {
			if _, err := gitx.Run(c.dir, "update-ref", mainRefs+v.tag(), v.Commit); err != nil {
				return err
			}
			held = append(held, v)
		}
	}
	// Those the owner merged from someone's versions are checked as the owner's catch-up checks them.
	if err := checkTakes(c, held, func(n int) string { return mainRefs + tagOf(n) }); err != nil {
		return err
	}
	if err := moveTo(c.dir, tip, "clone"); err != nil {
		return err
	}
	_, err = gitx.Run(c.dir, "reset", "-q", tip)
	return err
}

// checkout is reset --hard, except for the Mac's ._ files an old version tracks: they stay in git
// marked skip-worktree, so git never writes them, and ignores the Mac's own on an exFAT drive.
func checkout(dir, tip string) error {
	if _, err := gitx.Run(dir, "reset", "-q", tip); err != nil {
		return err
	}
	tracked, err := gitx.Run(dir, "ls-files", "-z")
	if err != nil {
		return err
	}
	mac := slices.DeleteFunc(gitx.SplitZ(tracked), func(p string) bool { return !walk.AppleDouble(p) })
	if len(mac) > 0 {
		if _, err := gitx.Run(dir, append([]string{"update-index", "--skip-worktree", "--"}, mac...)...); err != nil {
			return err
		}
	}
	if _, err := gitx.Run(dir, "checkout-index", "-a", "-f"); err != nil {
		return err
	}
	// Git before 2.37 (Ubuntu 22.04 has 2.34) writes skip-worktree files too.
	for _, p := range mac {
		if err := os.Remove(filepath.Join(dir, p)); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return nil
}

// bringIn fetches versions as into+tag, checks those merged from someone's versions (fetched as ref(n)),
// and fetches their media.
func (c *cloner) bringIn(versions []siteVersion, into string, ref func(n int) string) error {
	if err := c.fetchHistory(versions, into); err != nil {
		return err
	}
	if err := checkTakes(c, versions, ref); err != nil {
		return err
	}
	media, err := c.gitMedia(versions, into)
	if err != nil {
		return err
	}
	return c.fetch("media", media)
}

// stuckOn adds to err, from bringing in versions, that the video's owner can undo the newest of them on
// v2.video when it was merged there from someone's versions: a merge this v2 can't bring in would
// otherwise keep every folder of the video from going on.
func stuckOn(c *cloner, versions []siteVersion, err error) error {
	if err == nil || len(versions) == 0 {
		return err
	}
	newest := versions[len(versions)-1].N
	var lines []siteLine
	if c.l.call("query", "cli:lines", c.l.authed(map[string]any{"videoId": c.videoID}), &lines) != nil {
		return err
	}
	for _, line := range lines {
		for _, t := range line.Takes {
			if t.MainN == newest {
				return fmt.Errorf("%w\nV%d was merged on v2.video from %s's versions. If this fails the same way again, the video's owner can undo that merge on V%d's page on v2.video, then run this again", err, int(newest), line.By, int(newest))
			}
		}
	}
	return err
}

// fetchHistory brings each git version's commits in from its bundle as the ref into+tag, and checks
// what they hold.
func (c *cloner) fetchHistory(versions []siteVersion, into string) error {
	needs := make([]need, 0, len(versions))
	for _, v := range versions {
		needs = append(needs, need{sum: v.Bundle, path: fmt.Sprintf("V%d's history", v.N), must: true})
	}
	if err := c.fetch("history", needs); err != nil {
		return err
	}
	for _, v := range versions {
		ref := into + v.tag()
		// --no-tags: git would also copy the bundle's tag as a tag, before the folder is on it. "+": a
		// later review of someone's versions fetches another merge into the same ref; the commit is
		// checked below either way.
		if _, err := gitx.Run(c.dir, "fetch", "-q", "--no-tags", store.Path(c.objects, v.Bundle), "+refs/tags/"+v.tag()+":"+ref); err != nil {
			return fmt.Errorf("V%d: %w", v.N, err)
		}
		got, err := gitx.Run(c.dir, "rev-parse", ref+"^{commit}")
		if err != nil {
			return err
		}
		if strings.TrimSpace(got) != v.Commit {
			return fmt.Errorf("V%d's history is commit %s, not %s as the site says", v.N, strings.TrimSpace(got), v.Commit)
		}
		if err := c.checkTree(ref, v.tag()); err != nil {
			return err
		}
	}
	return nil
}

// gitMedia lists the media of every git version, fetched as into+tag, so restore and diff work on all of them.
func (c *cloner) gitMedia(versions []siteVersion, into string) ([]need, error) {
	var needs []need
	for _, v := range versions {
		tag := v.tag()
		assets, err := savedAssetsAt(c.dir, into+tag)
		if err != nil {
			return nil, err
		}
		info, err := commitAt(c.dir, into+tag)
		if err != nil {
			return nil, err
		}
		for _, p := range slices.Sorted(maps.Keys(assets)) {
			if !insideProject(p) {
				return nil, fmt.Errorf("%s lists %s, which isn't a file inside the project; refusing to clone it", tag, p)
			}
			needs = append(needs, need{sum: assets[p].Sha256, path: tag + " " + p, must: true, render: p == info.Render})
		}
	}
	return needs, nil
}

// v2Records are the only files a version may track in .v2. Anything else there, like a comments
// file, would be read as the user's own.
var v2Records = []string{assetsFile, commitFile, configFile, ".v2/ignore"}

// checkTree refuses a version that tracks other files in .v2, or whose symlinks leave the project or
// reach into .git or .v2. A clean relative target can't climb back out through another link. ref is
// version tag's commit.
func (c *cloner) checkTree(ref, tag string) error {
	entries, err := lsTree(c.dir, ref)
	if err != nil {
		return err
	}
	for _, e := range entries {
		// On exFAT the Mac writes ._name next to each of v2's records, and v0.9.2 saved them.
		top, rest, _ := strings.Cut(e.path, "/")
		macFile := walk.AppleDouble(e.path) && !strings.Contains(rest, "/")
		if strings.EqualFold(top, ".v2") && !slices.Contains(v2Records, e.path) && !macFile {
			return fmt.Errorf("%s: %s is inside .v2, where only v2's own records belong; refusing to clone it", tag, e.path)
		}
		if e.mode != "120000" {
			continue
		}
		target, err := gitx.Run(c.dir, "cat-file", "blob", e.object)
		if err != nil {
			return err
		}
		inside := filepath.Join(path.Dir(e.path), target)
		if path.IsAbs(target) || path.Clean(target) != target || inside == ".." || strings.HasPrefix(inside, "../") {
			return fmt.Errorf("%s: the symlink %s points outside the project; refusing to clone it", tag, e.path)
		}
		if top, _, _ := strings.Cut(inside, "/"); strings.EqualFold(top, ".git") || strings.EqualFold(top, ".v2") {
			return fmt.Errorf("%s: the symlink %s points into .git or .v2; refusing to clone it", tag, e.path)
		}
	}
	return nil
}
