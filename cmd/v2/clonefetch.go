package main

// Clone's downloads: the blobs a clone needs, fetched from the site into .v2/objects.

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"os"
	"slices"
	"strings"

	"github.com/agentnativeinc/v2/internal/gitx"
	"github.com/agentnativeinc/v2/internal/store"
)

// A blob stored in parts and never hashed is keyed by this prefix; only its size can be checked.
// Kept at store.Path like any other download, so a resumed clone finds it, and dropped at the end.
const unhashed = "unhashed:"

type siteBlob struct {
	Sha256 string
	Size   whole
	URLs   []string `json:"urls"`
}

// need is a blob the clone wants. Without must, a blob the site has no copy of is skipped with a warning.
// A version's render may be gone: v2.video stops keeping the videos of a branch's earlier versions once
// the owner merges it, so one it no longer has is left out and noted in gone.
type need struct {
	sum, path string
	must      bool
	render    bool
}

func (c *cloner) fetchReplayed(plan clonePlan, needs []need) error {
	versions := plan.replay
	if plan.starting != nil {
		versions = append([]siteVersion{*plan.starting}, versions...)
	}
	for _, v := range versions {
		for _, f := range v.Files {
			needs = append(needs, need{sum: f.Sha256, path: f.Path})
		}
		if v.Render != nil {
			needs = append(needs, need{sum: v.Render.Sha256, path: fmt.Sprintf("V%d's video %s", v.N, v.Render.Path), must: true})
		}
	}
	return c.fetch("media", needs)
}

func (c *cloner) fetch(what string, needs []need) error {
	have := map[string]bool{} // each sum needed, and whether the store has it
	var todo []string
	for _, n := range needs {
		if _, seen := have[n.sum]; seen || n.sum == "" {
			continue
		}
		have[n.sum] = store.Has(c.objects, n.sum)
		if !have[n.sum] {
			todo = append(todo, n.sum)
		}
	}
	blobs := map[string]siteBlob{}
	for batch := range slices.Chunk(todo, blobBatch) {
		var found []siteBlob
		args := c.l.authed(map[string]any{"videoId": c.videoID, "hashes": batch})
		if err := c.l.call("query", "cli:blobUrls", args, &found); err != nil {
			return err
		}
		for _, b := range found {
			if stored, asked := have[b.Sha256]; asked && !stored {
				blobs[b.Sha256] = b
			}
		}
	}
	if err := c.unlisted(needs, have, blobs); err != nil {
		return err
	}
	return c.download(what, needs, blobs)
}

// unlisted handles the needs that are neither stored nor on v2.video: a must fails the clone, a render
// is noted as gone, and anything else is skipped.
func (c *cloner) unlisted(needs []need, have map[string]bool, blobs map[string]siteBlob) error {
	for _, n := range needs {
		if _, ok := blobs[n.sum]; ok || have[n.sum] {
			continue
		}
		if c.renderOnly(n.sum, needs) {
			c.noteGone(n.sum, needs)
			continue
		}
		if n.must {
			return fmt.Errorf("%s isn't on v2.video, so this project can't be cloned", n.path)
		}
		c.skipped[n.path] = true
	}
	return nil
}

// download gets blobs into the store. A render v2.video lists but storage no longer has is noted as gone.
func (c *cloner) download(what string, needs []need, blobs map[string]siteBlob) error {
	sent := &store.Progress{}
	for _, b := range blobs {
		sent.Total += int64(b.Size)
	}
	if len(blobs) == 0 {
		return nil
	}
	fmt.Printf("%s: %d file(s), %.1f MB\n", what, len(blobs), float64(sent.Total)/1e6)
	for _, sum := range slices.Sorted(maps.Keys(blobs)) {
		err := download(c.objects, blobs[sum], sent)
		var status statusError
		if errors.As(err, &status) && status.code == http.StatusNotFound && c.renderOnly(sum, needs) {
			c.noteGone(sum, needs)
			continue
		}
		if err != nil {
			return fmt.Errorf("%w\nNothing is lost: run the same command again to continue", err)
		}
	}
	return nil
}

// renderOnly says whether every need for sum is a version's render, which v2.video may no longer keep.
func (c *cloner) renderOnly(sum string, needs []need) bool {
	return !slices.ContainsFunc(needs, func(n need) bool { return n.sum == sum && !n.render })
}

// noteGone notes the renders with hash sum as gone from v2.video.
func (c *cloner) noteGone(sum string, needs []need) {
	if c.gone == nil {
		c.gone = map[string]bool{}
	}
	for _, n := range needs {
		if n.sum == sum {
			c.gone[n.path] = true
		}
	}
}

// download puts a blob in the store under its hash, and only after its bytes check out.
func download(objects string, b siteBlob, sent *store.Progress) error {
	return store.Place(store.Path(objects, b.Sha256), func(tmp string) error {
		var sum string
		var err error
		before := sent.Done
		for try := 1; try <= tries; try++ {
			sent.Done = before
			if sum, err = getParts(b.URLs, tmp, sent); err == nil {
				break
			}
		}
		if err != nil {
			return fmt.Errorf("download failed %d times: %w", tries, err)
		}
		if strings.HasPrefix(b.Sha256, unhashed) {
			if fi, err := os.Stat(tmp); err != nil || fi.Size() != int64(b.Size) {
				return fmt.Errorf("a download came back the wrong size (expected %d bytes), so it wasn't kept", b.Size)
			}
		} else if sum != b.Sha256 {
			return fmt.Errorf("a download is corrupted (it should hash to %s, got %s), so it wasn't kept", b.Sha256, sum)
		}
		return nil
	})
}

// getParts downloads a blob's parts, in order, into tmp and returns their sha256.
func getParts(urls []string, tmp string, sent *store.Progress) (string, error) {
	f, err := os.Create(tmp)
	if err != nil {
		return "", err
	}
	h := sha256.New()
	err = getAll(urls, io.MultiWriter(f, h, sent))
	closeErr := f.Close()
	if err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), closeErr
}

// fetchMissing downloads from v2.video the media of target that this folder doesn't have, render being
// the version's video: a folder switched to a branch on v2.video holds only its newest version's.
// A render v2.video no longer keeps is left out, as clone leaves it out.
func fetchMissing(dir, what string, target map[string]asset, render string) error {
	var needs []need
	for _, p := range slices.Sorted(maps.Keys(target)) {
		if sum := target[p].Sha256; !store.Has(objectsDir(dir), sum) {
			needs = append(needs, need{sum: sum, path: p, must: true, render: p == render})
		}
	}
	videoID := gitx.Config(dir, "v2.video")
	if len(needs) == 0 || videoID == "" {
		return nil
	}
	l, err := readLogin()
	if err != nil {
		return fmt.Errorf("can't %s, nothing was changed: %s isn't in this folder yet and comes from v2.video: %w", what, needs[0].path, err)
	}
	c := &cloner{l: l, videoID: videoID, dir: dir, objects: objectsDir(dir), skipped: map[string]bool{}, placed: map[string]string{}}
	return c.fetch(what, needs)
}

// fetchRenders downloads, for the diff page, the videos of the versions under refs this folder doesn't
// have, when v2.video answers: one switched to a branch there holds only its newest version's.
func fetchRenders(dir, refs string) {
	versions, err := versionsUnder(dir, refs)
	if err != nil {
		return
	}
	for _, v := range versions {
		info, err := commitAt(dir, refs+v)
		if err != nil || info.Render == "" {
			continue
		}
		assets, err := assetsAt(dir, refs+v)
		if r, ok := assets[info.Render]; err == nil && ok {
			_ = fetchMissing(dir, "show "+v+"'s video", map[string]asset{info.Render: r}, info.Render)
		}
	}
}
