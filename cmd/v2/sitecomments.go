package main

// Comments left on v2.video: read from the site, and the ones a save fixed queued until push closes them there.

import (
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"

	"github.com/agentnativeinc/v2/internal/gitx"
)

type siteComment struct {
	ID      string  `json:"id"`
	Version string  `json:"version"`
	At      float64 `json:"at"`
	Author  string  `json:"author"`
	Text    string  `json:"text"`
	Mine    bool    `json:"mine"`
	Replies []struct {
		Author string `json:"author"`
		Text   string `json:"text"`
		Mine   bool   `json:"mine"`
	} `json:"replies"`
}

var localCommentID = regexp.MustCompile(`^c\d+$`)

func siteComments(dir string) ([]siteComment, error) {
	id := gitx.Config(dir, "v2.video")
	if id == "" {
		return nil, nil
	}
	l, err := readLogin()
	if err != nil {
		return nil, err
	}
	args := map[string]any{"videoId": id}
	if branch := currentBranch(dir); branch != "main" {
		args["branch"] = branch
	}
	var cs []siteComment
	if err := l.call("query", "cli:comments", l.authed(args), &cs); err != nil {
		return nil, err
	}
	done, err := readSiteDone(dir)
	return slices.DeleteFunc(cs, func(c siteComment) bool {
		return slices.ContainsFunc(done, func(d siteDone) bool { return d.ID == c.ID })
	}), err
}

// siteCommentsFor asks the site only when ids names one of its comments, so local ids work offline.
func siteCommentsFor(dir string, ids []string) ([]siteComment, error) {
	if !slices.ContainsFunc(ids, func(id string) bool { return !localCommentID.MatchString(id) }) {
		return nil, nil
	}
	return siteComments(dir)
}

func siteDoneFile(dir string) string {
	return filepath.Join(commentsDir(dir), "site-done.json")
}

type siteDone struct {
	ID      string `json:"id"`
	Version string `json:"version"`
	// Branch is the branch of Version, "" for main; the site closes comments one branch at a time.
	Branch string `json:"branch,omitempty"`
}

func readSiteDone(dir string) ([]siteDone, error) {
	var done []siteDone
	return done, readJSON(siteDoneFile(dir), &done)
}

func queueSiteResolves(dir, version string, resolves []string) error {
	done, err := readSiteDone(dir)
	if err != nil {
		return err
	}
	branch := currentBranch(dir)
	if branch == "main" {
		branch = ""
	}
	for _, id := range resolves {
		if !localCommentID.MatchString(id) {
			done = append(done, siteDone{id, version, branch})
		}
	}
	if len(done) == 0 {
		return nil
	}
	if err := protectComments(dir); err != nil {
		return err
	}
	return writeJSON(siteDoneFile(dir), done)
}

func sendSiteResolves(dir string, l login, videoID string) error {
	done, err := readSiteDone(dir)
	if err != nil || len(done) == 0 {
		return err
	}
	byBranch := map[string][]map[string]string{}
	for _, d := range done {
		byBranch[d.Branch] = append(byBranch[d.Branch], map[string]string{"id": d.ID, "version": d.Version})
	}
	for _, branch := range slices.Sorted(maps.Keys(byBranch)) {
		args := map[string]any{"videoId": videoID, "done": byBranch[branch]}
		if branch != "" {
			args["branch"] = branch
		}
		if err := l.call("mutation", "cli:resolveComments", l.authed(args), nil); err != nil {
			return err
		}
	}
	return os.Remove(siteDoneFile(dir))
}
