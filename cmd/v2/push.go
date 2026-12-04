package main

// v2 push: send saved versions to v2.video over the site's HTTP API. Media goes up once per user,
// keyed by sha256.

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/agentnativeinc/v2/internal/gitx"
)

var heading = regexp.MustCompile(`(?m)^#\s+(.+)$`)

// runPush uploads every saved version, then files the video in the folder called *folder when it isn't nil.
func runPush(dir string, folder *string) error {
	dir, err := findProject(dir)
	if err != nil {
		return err
	}
	if err := refuseFrom(dir, "pushed"); err != nil {
		return err
	}
	if on := currentBranch(dir); on != "main" {
		return fmt.Errorf("nothing pushed: this folder is on %s, and v2 pushes only main for now; run `v2 switch main` to push main", on)
	}
	if err := refuseBehind(dir, "pushed", "push"); err != nil {
		return err
	}
	l, err := readLogin()
	if err != nil {
		return err
	}
	versions, err := listVersions(dir)
	if err != nil {
		return err
	}
	if len(versions) == 0 {
		return errors.New("nothing to push; save a version first")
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

	b := pushBuild{dir: dir, objects: objectsDir(dir), tmp: tmp, gitDir: gitDir, fork: lineFork(dir), blobs: map[string]blobSource{}, code: map[string]pushFile{}, noCopy: map[string]bool{}, stored: map[int]string{}}
	videoID := gitx.Config(dir, "v2.video")
	lines, err := b.findStored(l, videoID, versions)
	if err != nil {
		return err
	}
	var payload []pushVersion
	prev := ""
	if b.fork > 0 { // the first of someone's own versions builds on the owner's version they started from
		prev = mainRefs + tagOf(b.fork)
	}
	// Rebuilds every version's bundle on each push; skip versions the site has if pushes get slow.
	for _, v := range versions {
		pv, err := b.version(v, prev)
		if err != nil {
			return err
		}
		payload = append(payload, pv)
		prev = v
	}
	if err := b.addReady(l, videoID, lines, payload); err != nil {
		return err
	}
	forkOf := gitx.Config(dir, "v2.forkOf")
	args, err := pushArgs(dir, l, payload, videoID, forkOf)
	if err != nil {
		return err
	}
	// In a folder cloned by someone added to the video, the versions after fork are their own and go to
	// their own line on it. Their files are counted as the owner's, so storage calls name the video.
	ownerFiles := ""
	if b.fork > 0 {
		args["line"] = map[string]any{"fork": b.fork}
		ownerFiles = videoID
	}
	missing, err := missingBlobs(l, slices.Collect(maps.Keys(b.blobs)), videoID == "" && forkOf != "", forkOf, ownerFiles)
	if err != nil {
		return err
	}
	// The site names a new project before it looks at any file, so this push tells a taken name
	// before anything goes up. With the name free, the site refuses the files it lacks and keeps nothing.
	// Knows the refusal by its first words; a reworded one arrives after the upload again. A name query on the site would end that.
	if videoID == "" && forkOf == "" && len(missing) > 0 {
		if err := l.call("mutation", "cli:push", args, nil); err != nil && strings.HasPrefix(err.Error(), "You already have a project called") {
			return err
		}
	}
	if err := uploadMissing(l, missing, b.blobs, gitDir, ownerFiles); err != nil {
		return err
	}

	var out struct {
		VideoID string    `json:"videoId"`
		URL     string    `json:"url"`
		Pushed  []float64 `json:"pushed"` // the site sends every number as a float: [1.0, 2.0]
	}
	if err := l.call("mutation", "cli:push", args, &out); err != nil {
		return err
	}
	// Kept in .git/config: never part of a version, so restoring one can't lose it.
	if _, err := gitx.Run(dir, "config", "v2.video", out.VideoID); err != nil {
		return err
	}
	if err := sendSiteResolves(dir, l, out.VideoID); err != nil {
		return fmt.Errorf("pushed, but the fixed comments are still open on the site, the next push retries them: %w", err)
	}
	sayPushed(l.Site+out.URL, out.Pushed, b.fork)
	if folder == nil {
		return nil
	}
	if err := moveToFolder(l, out.VideoID, folder); err != nil {
		return fmt.Errorf("pushed, but not moved to the folder. Run v2 folders move again: %w", err)
	}
	return nil
}

// sayPushed names the versions the site took; in a folder of someone added to the video they are
// that person's own.
func sayPushed(link string, pushed []float64, fork int) {
	if len(pushed) == 0 {
		fmt.Printf("already up to date: %s\n", link)
		return
	}
	first, last := pushed[0], pushed[len(pushed)-1]
	switch {
	case fork == 0 && first == last:
		fmt.Printf("pushed v%g: %s\n", first, link)
	case fork == 0:
		fmt.Printf("pushed v%g-v%g: %s\n", first, last, link)
	case first == last:
		fmt.Printf("pushed your version %g: %s\n", first, link)
	default:
		fmt.Printf("pushed your versions %g-%g: %s\n", first, last, link)
	}
}

// pushArgs is cli:push's arguments: the project it updates, or the title of a new one and the
// version of the project it forks.
func pushArgs(dir string, l login, payload []pushVersion, videoID, forkOf string) (map[string]any, error) {
	args := l.authed(map[string]any{"versions": payload})
	if videoID != "" {
		args["videoId"] = videoID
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
// project forkOf when share is set. With ownerFiles, it asks about the files of that video's owner.
func missingBlobs(l login, hashes []string, share bool, forkOf, ownerFiles string) ([]string, error) {
	if share {
		for batch := range slices.Chunk(hashes, blobBatch) {
			if err := l.call("mutation", "cli:shareBlobs", l.authed(map[string]any{"from": forkOf, "hashes": batch}), nil); err != nil {
				return nil, err
			}
		}
	}
	var missing []string
	for batch := range slices.Chunk(hashes, blobBatch) {
		var some []string
		if err := l.call("query", "cli:missingBlobs", fileArgs(l, ownerFiles, map[string]any{"hashes": batch}), &some); err != nil {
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
