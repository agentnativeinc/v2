package main

// v2 push: send saved versions to v2.video over the site's HTTP API. Media goes up once per user,
// keyed by sha256.

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/agentnativeinc/v2/internal/gitx"
)

var (
	heading   = regexp.MustCompile(`(?m)^#\s+(.+)$`)
	takenName = regexp.MustCompile(`already ha(ve|s) a project called "`)
)

// runPush uploads every saved version of the branch the folder is on, then files the video in the
// folder called *folder when it isn't nil. With orgHandle, a first push makes the video that
// organization's, and the folder remembers it until that push is done, so a plain `v2 push` finishes it.
func runPush(dir string, folder *string, orgHandle string) error {
	dir, err := findProject(dir)
	if err != nil {
		return err
	}
	branch := currentBranch(dir)
	if err := refuseMain(dir, "pushed"); err != nil {
		return err
	}
	head, err := refuseBehind(dir, "pushed", "push", false)
	if err != nil {
		return err
	}
	videoID := gitx.Config(dir, "v2.video")
	if branch != "main" && videoID == "" {
		return fmt.Errorf("nothing pushed: %s goes on the video's page, and main isn't on v2.video yet. Run `v2 switch main` and `v2 push`, then switch back and push %s", branch, branch)
	}
	l, err := readLogin()
	if err != nil {
		return err
	}
	to, whose, err := whereTo(dir, l, videoID, orgHandle)
	if err != nil {
		return err
	}
	head = headAgain(l, videoID, branch, head)
	versions, err := listVersions(dir)
	if err != nil {
		return err
	}
	if len(versions) == 0 {
		return fmt.Errorf("nothing to push; save a version on %s first", branch)
	}
	tmp, err := os.MkdirTemp("", "v2push")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(tmp) }()
	gitDir, err := gitx.Run(dir, "rev-parse", "--absolute-git-dir")
	if err != nil {
		return err
	}
	gitDir = strings.TrimSpace(gitDir)

	b := pushBuild{dir: dir, objects: objectsDir(dir), tmp: tmp, gitDir: gitDir, refs: versionRefs(dir), blobs: map[string]blobSource{}, code: map[string]pushFile{}, noCopy: map[string]bool{}, stored: map[int]string{}}
	if branch != "main" {
		b.branch = branch
	}
	payload, fork, err := b.payload(head, versions)
	if err != nil {
		return err
	}
	forkOf := gitx.Config(dir, "v2.forkOf")
	args, err := pushArgs(dir, l, payload, to, forkOf)
	if err != nil {
		return err
	}
	if b.branch != "" {
		if err := b.addBranch(l, videoID, fork, payload, args); err != nil {
			return err
		}
		to.branch = b.branch
	}
	missing, err := missingBlobs(l, slices.Collect(maps.Keys(b.blobs)), videoID == "" && forkOf != "", forkOf, to)
	if err != nil {
		return err
	}
	// The site names a new project before it looks at any file, so this push tells a taken name
	// before anything goes up. With the name free, the site refuses the files it lacks and keeps nothing.
	// Knows the refusal by its words; a reworded one arrives after the upload again. A name query on the site would end that.
	if videoID == "" && forkOf == "" && len(missing) > 0 {
		if err := l.call("mutation", "cli:push", args, nil); err != nil && takenName.MatchString(err.Error()) {
			return err
		}
	}
	if err := b.upload(l, missing, to); err != nil {
		return err
	}

	var out struct {
		VideoID string  `json:"videoId"`
		URL     string  `json:"url"`
		Pushed  []whole `json:"pushed"`
	}
	if err := l.call("mutation", "cli:push", args, &out); err != nil {
		return err
	}
	if err := rememberPush(dir, out.VideoID, branch); err != nil {
		return err
	}
	if err := sendSiteResolves(dir, l, out.VideoID); err != nil {
		return fmt.Errorf("pushed, but the fixed comments are still open on the site, the next push retries them: %w", err)
	}
	sayPushed(l.Site+out.URL, out.Pushed, branch)
	fmt.Print(whose)
	return fileAfterPush(l, out.VideoID, folder)
}

func fileAfterPush(l login, videoID string, folder *string) error {
	if folder == nil {
		return nil
	}
	err := moveToFolder(l, videoID, *folder)
	switch {
	case errors.Is(err, errUnreachable):
		return fmt.Errorf("pushed, but not moved to the folder. Run v2 folders move again: %w", err)
	case err != nil:
		return fmt.Errorf("pushed, but not moved to the folder: %w", err)
	}
	return nil
}

// upload sends the missing files once the account that pays has room for them.
func (b pushBuild) upload(l login, missing []string, to pushTo) error {
	if err := checkRoom(l, sizeOf(missing, b.blobs), to); err != nil {
		return err
	}
	// A push that stops from here on is finished in the same organization by a plain `v2 push`. A refused one isn't.
	if to.org != "" && len(missing) > 0 {
		if _, err := gitx.Run(b.dir, "config", "v2.org", to.org); err != nil {
			return err
		}
	}
	return uploadMissing(l, missing, b.blobs, b.gitDir, to)
}

// whereTo is the video main's push goes to. On a first push by someone in an organization, it also
// returns the line that says whose the new video is, to print once it's pushed.
func whereTo(dir string, l login, videoID, handle string) (pushTo, string, error) {
	if videoID != "" && handle != "" {
		return pushTo{}, "", fmt.Errorf("nothing pushed: this video is on v2.video already, and --org is only for a video's first push. `v2 move %s` moves it to that organization", handle)
	}
	if videoID != "" {
		return pushTo{videoID: videoID}, "", nil
	}
	who, err := askWho(l)
	if err != nil {
		return pushTo{}, "", err
	}
	begun := gitx.Config(dir, "v2.org")
	if handle = cmp.Or(handle, begun); handle != "" {
		o, err := who.named(handle)
		if err != nil && handle == begun {
			if _, err := gitx.Run(dir, "config", "--unset", "v2.org"); err != nil {
				return pushTo{}, "", err
			}
			return pushTo{}, "", fmt.Errorf("nothing pushed: an earlier push of this video to %s didn't finish, and %w. Run `v2 push` again to put it in your own account", begun, err)
		}
		if err != nil {
			return pushTo{}, "", fmt.Errorf("nothing pushed: %w", err)
		}
		return pushTo{org: o.Handle}, fmt.Sprintf("this video belongs to %s: everyone in it can watch it and push branches of it\n", o.Name), nil
	}
	if len(who.Orgs) > 0 {
		return pushTo{}, "this video is in your own account. `v2 orgs` lists your organizations, and `v2 move <handle>` moves it to one\n", nil
	}
	return pushTo{}, "", nil
}

// headAgainWait caps the push's second ask for the site's newest version: long enough for a slow site,
// short of the minute a site that never answers would cost every push.
const headAgainWait = 15 * time.Second

// headAgain is head, the site's newest version, which tells the versions the site has. A site that didn't
// answer within refuseBehind's short wait is asked again for longer, since without it every version's
// files are made and sent again.
func headAgain(l login, videoID, branch string, head siteHead) siteHead {
	if head.Commit != "" || videoID == "" {
		return head
	}
	ctx, cancel := context.WithTimeout(context.Background(), headAgainWait)
	defer cancel()
	if h, ok, err := askHead(ctx, l, videoID, branch); err == nil && ok {
		return h
	}
	return head
}

// payload builds every version to push, and returns it with the main version a branch started from.
// head is the branch's newest version on v2.video, if the site answered.
func (b pushBuild) payload(head siteHead, versions []string) ([]pushVersion, int, error) {
	fork := 0
	prev := ""
	if b.branch != "" {
		// A branch's first version builds on main's version it started from.
		fork, _ = strconv.Atoi(branchConfig(b.dir, b.branch, "fork"))
		prev = "refs/tags/" + tagOf(fork)
	}
	if err := b.findStored(head, versions); err != nil {
		return nil, 0, err
	}
	var payload []pushVersion
	for _, v := range versions {
		pv, err := b.version(v, prev)
		if err != nil {
			return nil, 0, err
		}
		payload = append(payload, pv)
		prev = b.refs + v
	}
	return payload, fork, nil
}

// addBranch names the branch and the main version it started from in args, and adds to the newest
// version the merge it makes on main.
func (b pushBuild) addBranch(l login, videoID string, fork int, payload []pushVersion, args map[string]any) error {
	head, _, err := askHead(context.Background(), l, videoID, "main")
	if err != nil {
		return err
	}
	// A branch on v2.video builds on main's version there that it started from, so that version has to
	// be on the site, and only the video's owner sends main's versions.
	if fork > int(head.N) {
		return fmt.Errorf("nothing pushed: %s starts from main's V%d, which isn't on v2.video yet. Run `v2 switch main` and `v2 push` to send it, then switch back and push %s again", b.branch, fork, b.branch)
	}
	if err := b.addReady(head, fork, payload); err != nil {
		return err
	}
	args["branch"] = map[string]any{"name": b.branch, "fork": fork}
	return nil
}

// rememberPush keeps the video's id, and that branch is on it, in .git/config: never part of a
// version, so restoring one can't lose it.
func rememberPush(dir, videoID, branch string) error {
	if _, err := gitx.Run(dir, "config", "v2.video", videoID); err != nil {
		return err
	}
	if gitx.Config(dir, "v2.org") != "" {
		if _, err := gitx.Run(dir, "config", "--unset", "v2.org"); err != nil {
			return err
		}
	}
	if branch == "main" {
		return nil
	}
	_, err := gitx.Run(dir, "config", "branch."+branch+".v2video", "true")
	return err
}

// sayPushed names the versions the site took, of branch.
func sayPushed(link string, pushed []whole, branch string) {
	if len(pushed) == 0 {
		fmt.Printf("already up to date: %s\n", link)
		return
	}
	first, last := tagOf(int(pushed[0])), tagOf(int(pushed[len(pushed)-1]))
	if first != last {
		first += "-" + last
	}
	fmt.Printf("pushed %s: %s\n", versionName(branch, first), link)
}

// pushArgs is cli:push's arguments: the project it updates, or the title of a new one, the
// organization it's for and the version of the project it forks.
func pushArgs(dir string, l login, payload []pushVersion, to pushTo, forkOf string) (map[string]any, error) {
	args := fileArgs(l, to, map[string]any{"versions": payload})
	if to.videoID != "" {
		return args, nil
	}
	args["title"] = projectTitle(dir, payload[len(payload)-1].Readme)
	if forkOf != "" {
		forkN, err := strconv.Atoi(gitx.Config(dir, "v2.forkN"))
		if err != nil {
			return nil, fmt.Errorf("v2.forkN in .git/config isn't the forked version's number: %w", err)
		}
		args["forkOf"] = map[string]any{"videoId": forkOf, "n": forkN}
	}
	return args, nil
}

// missingBlobs returns the hashes the site doesn't have, after sharing a fork's blobs from the
// project forkOf when share is set.
func missingBlobs(l login, hashes []string, share bool, forkOf string, to pushTo) ([]string, error) {
	if share {
		for batch := range slices.Chunk(hashes, blobBatch) {
			if err := l.call("mutation", "cli:shareBlobs", fileArgs(l, to, map[string]any{"from": forkOf, "hashes": batch}), nil); err != nil {
				return nil, err
			}
		}
	}
	var missing []string
	for batch := range slices.Chunk(hashes, blobBatch) {
		var some []string
		if err := l.call("query", "cli:missingBlobs", fileArgs(l, to, map[string]any{"hashes": batch}), &some); err != nil {
			return nil, err
		}
		missing = append(missing, some...)
	}
	return missing, nil
}

// projectTitle names a new video on the site: README's first heading, else the folder's name.
func projectTitle(dir, readme string) string {
	if m := heading.FindStringSubmatch(readme); m != nil && strings.TrimSpace(m[1]) != "Video" {
		return strings.TrimSpace(m[1])
	}
	if title := gitx.Config(dir, "v2.forkTitle"); title != "" {
		return title
	}
	abs, _ := filepath.Abs(dir)
	return filepath.Base(abs)
}
