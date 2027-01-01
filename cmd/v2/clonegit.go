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
	"unicode"
	"unicode/utf8"

	"github.com/agentnativeinc/v2/internal/gitx"
	"github.com/agentnativeinc/v2/internal/store"
	"github.com/agentnativeinc/v2/internal/walk"
)

// rebuild makes the folder from plan. First it checks each version in merges that v2.video merged
// from a branch, the way `v2 merge` reviews it (checkMerges).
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
	if err := c.fetchHistory(plan.git, "refs/tags/", "refs/tags/"); err != nil {
		return stuckOn(c, err)
	}
	if err := checkMerges(c, merges, tagOf); err != nil {
		return stuckOn(c, err)
	}
	media, err := c.gitMedia(plan.git, "refs/tags/")
	if err != nil {
		return stuckOn(c, err)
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

// bringHistory fetches main's versions as into+tag and checks those merged from a branch (fetched as
// ref(n)). It downloads only their history, so a sync can read what they hold and stop, over media
// both sides changed, before any media comes down.
func (c *cloner) bringHistory(versions []siteVersion, into string, ref func(n int) string) error {
	if err := c.fetchHistory(versions, "refs/tags/", into); err != nil {
		return err
	}
	return checkMerges(c, versions, ref)
}

// bringMedia fetches the media of main's versions, already fetched as into+tag, so restore and diff
// work on all of them.
func (c *cloner) bringMedia(versions []siteVersion, into string) error {
	media, err := c.gitMedia(versions, into)
	if err != nil {
		return err
	}
	return c.fetch("media", media)
}

// versionError is err from bringing in version n, of main or of a branch.
type versionError struct {
	n   whole
	err error
}

func (e versionError) Error() string { return e.err.Error() }
func (e versionError) Unwrap() error { return e.err }

// stuckOn adds to err, from bringing in main's versions, that the version it failed on was merged on
// v2.video from a branch: a merge v2 can't bring in keeps every folder of the video from going on, and
// nothing done in a folder gets past it.
func stuckOn(c *cloner, err error) error {
	var failed versionError
	if !errors.As(err, &failed) {
		return err
	}
	var branches []branchSummary
	if c.l.call("query", "cli:branches", c.l.authed(map[string]any{"videoId": c.videoID}), &branches) != nil {
		return err
	}
	for _, b := range branches {
		if b.MergedAs == failed.n {
			return fmt.Errorf("%w\nV%d was merged on v2.video from the branch %s. If this fails the same way again, v2 can't bring that merge into any folder, and nothing done in a folder fixes it. Tell the user that it needs the v2 team", err, int(failed.n), b.Name)
		}
	}
	return err
}

// fetchHistory brings each git version's commits in from its bundle, where they are the ref from+tag,
// as the ref into+tag, and checks what they hold.
func (c *cloner) fetchHistory(versions []siteVersion, from, into string) error {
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
		// later review of a branch fetches another merge into the same ref; the commit is checked below
		// either way.
		if _, err := gitx.Run(c.dir, "fetch", "-q", "--no-tags", store.Path(c.objects, v.Bundle), "+"+from+v.tag()+":"+ref); err != nil {
			return versionError{v.N, fmt.Errorf("V%d: %w", v.N, err)}
		}
		got, err := gitx.Run(c.dir, "rev-parse", ref+"^{commit}")
		if err != nil {
			return versionError{v.N, err}
		}
		if strings.TrimSpace(got) != v.Commit {
			return versionError{v.N, fmt.Errorf("V%d's history is commit %s, not %s as the site says", v.N, strings.TrimSpace(got), v.Commit)}
		}
		// Only the newest version is written into the folder. A path v2 won't write, left in an older
		// version by an older v2, must not keep the folder from being cloned at all; moveTo checks that
		// version instead, if anyone ever moves the folder to it.
		if v.N == versions[len(versions)-1].N {
			why, err := refusedTree(c.dir, ref)
			if err != nil {
				return versionError{v.N, err}
			}
			if why != "" {
				return versionError{v.N, fmt.Errorf("%s: %s; refusing to clone it", v.tag(), why)}
			}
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
			return nil, versionError{v.N, err}
		}
		info, err := commitAt(c.dir, into+tag)
		if err != nil {
			return nil, versionError{v.N, err}
		}
		for _, p := range slices.Sorted(maps.Keys(assets)) {
			if !insideProject(p) {
				return nil, versionError{v.N, fmt.Errorf("%s lists %s, which isn't a file inside the project; refusing to clone it", tag, p)}
			}
			needs = append(needs, need{sum: assets[p].Sha256, path: tag + " " + p, must: true, render: p == info.Render})
		}
	}
	return needs, nil
}

// v2Records are the only files a version may track in .v2. Anything else there, like a comments
// file, would be read as the user's own.
var v2Records = []string{assetsFile, commitFile, configFile, ".v2/ignore"}

// maxTarget is the longest symlink target a folder holds: PATH_MAX - 1 on the Mac, where every folder
// may be cloned again. Past it the filesystem refuses the link and git stops halfway through writing
// the folder. docs/decisions.md says why this number and not Linux's larger one.
const maxTarget = 1023

// refusedTree says why v2 won't write rev's tree into a folder, or "" when it will: a path git won't
// check out, a file in .v2 that isn't one of v2's own records, or a symlink that doesn't stay inside
// the project. This is the one rule, which save, clone, sync, switch, restore and the site's
// proof.ts refused() all read. docs/decisions.md lists it. On Windows it also refuses a name Windows
// can't hold, which the site doesn't: the project is fine everywhere else.
func refusedTree(dir, rev string) (string, error) {
	entries, err := lsTree(dir, rev)
	if err != nil {
		return "", err
	}
	isV2 := v2Folder(dir)
	for _, e := range entries {
		if gitWontCheckOut(e.path, e.mode == "120000") {
			return fmt.Sprintf("git won't check out %q", e.path), nil
		}
		// On exFAT the Mac writes ._name next to each of v2's records, and v0.9.2 saved them.
		top, rest, _ := strings.Cut(e.path, "/")
		macFile := walk.AppleDouble(e.path) && !strings.Contains(rest, "/")
		if isV2(top) && !slices.Contains(v2Records, e.path) && !macFile {
			return e.path + " is inside .v2, where only v2's own records belong", nil
		}
		if refusedHere(e.path) {
			return fmt.Sprintf("%q is a name Windows can't hold", e.path), nil
		}
		if e.mode != "120000" {
			continue
		}
		target, err := gitx.Run(dir, "cat-file", "blob", e.object)
		if err != nil {
			return "", err
		}
		if why := refusedLink(e.path, target); why != "" {
			return why, nil
		}
	}
	return "", nil
}

// refusedLink says why v2 won't write the symlink at p pointing at target, or "". A target of "./x",
// "a//b" or "../assets/x" is the plain in-project link anyone writes, so it is read the way the folder
// reads it. A ".." only leads: there it climbs out of the link's own folder, whose every name is a
// real folder in the tree, while later it would be resolved through whatever the names before it point
// at, which may be another link, somewhere v2 never looked.
func refusedLink(p, target string) string {
	if len(target) > maxTarget {
		return fmt.Sprintf("the symlink %s points at a path of %d bytes, more than the %d a folder holds", p, len(target), maxTarget)
	}
	outside := fmt.Sprintf("the symlink %s points outside the project", p)
	leading := true
	for name := range strings.SplitSeq(target, "/") {
		switch name {
		case "", ".":
		case "..":
			if !leading {
				return outside
			}
		default:
			leading = false
		}
	}
	inside := path.Join(path.Dir(p), target)
	// Windows reads a backslash or a drive (C: or C:/) in a target as a way out, so both are refused on
	// every OS: the project may be cloned on Windows later.
	drive := len(target) >= 2 && target[1] == ':' && ('a' <= target[0]|0x20 && target[0]|0x20 <= 'z')
	if path.IsAbs(target) || inside == ".." || strings.HasPrefix(inside, "../") || strings.Contains(target, `\`) || drive {
		return outside
	}
	if top, _, _ := strings.Cut(inside, "/"); hfsDot(top, "git") || ntfsDotGit(top) || dotV2(top) {
		return fmt.Sprintf("the symlink %s points into .git or .v2", p)
	}
	return ""
}

// tooLongName says whether name is longer than a filesystem holds: 255 UTF-16 code units, which is
// what the Mac's APFS, HFS+ and exFAT count (measured, docs/decisions.md). Bytes that aren't UTF-8
// count one unit each.
func tooLongName(name string) bool {
	units := 0
	for _, r := range name {
		if units++; r > 0xffff {
			units++
		}
		if units > 255 {
			return true
		}
	}
	return false
}

// gitWontCheckOut says whether git refuses to check out a file at p (a symlink when link), as
// verify_path in git's read-cache.c does with core.protectHFS and core.protectNTFS on, or a name in p
// is longer than a filesystem holds. Like git, each check reads from where it starts to the end of p.
// docs/decisions.md lists the rules.
func gitWontCheckOut(p string, link bool) bool {
	for {
		name, rest, deeper := strings.Cut(p, "/")
		if name == "" || name == "." || name == ".." || tooLongName(name) || hfsDot(p, "git") || ntfsDotGit(p) ||
			link && (hfsDot(p, "gitmodules") || ntfsDot(p, "gitmodules", "gi7eba")) {
			return true
		}
		// Git checks the name after a backslash too, except one that starts the name.
		for i := 1; i < len(name); i++ {
			if name[i] == '\\' && (ntfsDotGit(p[i+1:]) || link && ntfsDot(p[i+1:], "gitmodules", "gi7eba")) {
				return true
			}
		}
		if !deeper {
			return false
		}
		p = rest
	}
}

// hfsDot is git's is_hfs_dot_generic: whether the name p starts with is "." and needle in any ASCII
// case, once the code points HFS+ ignores are left out. Git reads bad UTF-8 as the end of the name.
func hfsDot(p, needle string) bool {
	next := func() rune {
		for {
			r, size := utf8.DecodeRuneInString(p)
			if p == "" || r == utf8.RuneError && size == 1 || r == 0xfffe || r == 0xffff {
				return 0
			}
			p = p[size:]
			if left := r >= 0x200c && r <= 0x200f || r >= 0x202a && r <= 0x202e || r >= 0x206a && r <= 0x206f || r == 0xfeff; !left {
				return r
			}
		}
	}
	if next() != '.' {
		return false
	}
	for _, want := range needle {
		if r := next(); r > 127 || unicode.ToLower(r) != want {
			return false
		}
	}
	r := next()
	return r == 0 || r == '/'
}

// ntfsDotGit is git's is_ntfs_dotgit: ".git" or "git~1" in any ASCII case, then only dots and spaces,
// which Windows drops, up to the end of the name, a backslash or a ":" (an NTFS stream).
func ntfsDotGit(p string) bool {
	var tail string
	switch {
	case len(p) >= 4 && p[0] == '.' && strings.EqualFold(p[1:4], "git"):
		tail = p[4:]
	case len(p) >= 5 && strings.EqualFold(p[:5], "git~1"):
		tail = p[5:]
	default:
		return false
	}
	tail = strings.TrimLeft(tail, ". ")
	return tail == "" || strings.IndexByte("/\\:", tail[0]) >= 0
}

// ntfsDot is git's is_ntfs_dot_generic: "." and needle, its short name (6 letters, ~1 to ~4) or the
// other short name Windows may give it (up to 6 letters of short, ~ and 1 to 9, then digits, 8 in all),
// in any ASCII case, then only dots and spaces up to the end of p or a ":". A "/" ends nothing here.
func ntfsDot(p, needle, short string) bool {
	ends := func(i int) bool {
		tail := strings.TrimLeft(p[i:], ". ")
		return tail == "" || tail[0] == ':'
	}
	if len(p) > len(needle) && p[0] == '.' && strings.EqualFold(p[1:1+len(needle)], needle) {
		return ends(1 + len(needle))
	}
	if len(p) >= 8 && strings.EqualFold(p[:6], needle[:6]) && p[6] == '~' && p[7] >= '1' && p[7] <= '4' {
		return ends(8)
	}
	i, tilde := 0, false
	for ; i < 8; i++ {
		switch {
		case i >= len(p):
			return false
		case tilde:
			if p[i] < '0' || p[i] > '9' {
				return false
			}
		case p[i] == '~':
			if i++; i >= len(p) || p[i] < '1' || p[i] > '9' {
				return false
			}
			tilde = true
		case i >= 6 || p[i] >= 0x80 || unicode.ToLower(rune(p[i])) != rune(short[i]):
			return false
		}
	}
	return ends(i)
}
