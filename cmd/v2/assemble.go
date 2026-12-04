package main

import (
	"errors"
	"fmt"
	"maps"
	"math"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/agentnativeinc/v2/internal/gitx"
	"github.com/agentnativeinc/v2/internal/media"
	"github.com/agentnativeinc/v2/internal/store"
)

// looksTheSame is the worst-frame PSNR, in dB, above which two encodes of a video can't be told apart
// by eye. Encodes that differ only in the encoder's thread count score about 44 to 50.
const looksTheSame = 40

// runAssemble rebuilds version v's render with the assemble command saved with it, in a copy of v
// outside the project, and checks it is byte for byte the render v saved. The project folder is never
// touched. Only an identical rebuild is kept: it brings back a render the store no longer has.
func runAssemble(dir, v string) error {
	dir, err := findProject(dir)
	if err != nil {
		return err
	}
	if v, err = pickVersion(dir, v); err != nil {
		return err
	}
	info, err := commitAt(dir, v)
	if err != nil {
		return err
	}
	if info.Render == "" || !insideProject(info.Render) {
		return fmt.Errorf("%s has no render in the project, so there's nothing to rebuild", v)
	}
	if info.Assemble == "" {
		return fmt.Errorf("%s has no assemble command recorded, so it can't be rebuilt; set \"assemble\" in %s so the next versions record it", v, configFile)
	}
	assets, err := assetsAt(dir, v)
	if err != nil {
		return err
	}
	want, ok := assets[info.Render]
	if !ok {
		return fmt.Errorf("%s records %s as its render, but didn't save that file", v, info.Render)
	}

	work, err := os.MkdirTemp("", "v2-assemble-")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(work) }()
	if err := copyVersion(dir, v, work, assets, info.Render); err != nil {
		return fmt.Errorf("can't rebuild %s: %w", v, err)
	}

	fmt.Printf("rebuilding %s with: %s\n", v, info.Assemble)
	cmd := exec.Command("sh", "-c", info.Assemble)
	cmd.Dir, cmd.Stdout, cmd.Stderr = work, os.Stderr, os.Stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("rebuild of %s failed: the assemble command stopped with %w; nothing was stored", v, err)
	}
	rebuilt := filepath.Join(work, filepath.FromSlash(info.Render))
	got, err := store.Hash(rebuilt)
	if err != nil {
		return fmt.Errorf("rebuild of %s failed: the assemble command made no %s; nothing was stored", v, info.Render)
	}

	objects := objectsDir(dir)
	if got == want.Sha256 {
		if !store.Has(objects, want.Sha256) {
			if _, err := store.Put(objects, rebuilt); err != nil {
				return err
			}
			fmt.Printf("%s's render was missing from this computer; the rebuild brought it back\n", v)
		}
		fmt.Printf("%s rebuilt: identical, byte for byte, to the saved %s\n", v, info.Render)
		return nil
	}
	if !store.Has(objects, want.Sha256) {
		return fmt.Errorf("%s rebuilt, but the bytes differ from the saved %s, and that file isn't on this computer to compare by eye; nothing was stored", v, info.Render)
	}
	saved := store.Path(objects, want.Sha256)
	why := settingsThatDiffer(saved, rebuilt)
	average, worst, ok := media.PSNR(saved, rebuilt)
	sameLength := media.Probe(saved).Duration == media.Probe(rebuilt).Duration
	switch {
	case ok && sameLength && math.IsInf(worst, 1):
		return fmt.Errorf("%s rebuilt, looks the same, bytes differ: every frame is identical to the saved %s, only the file around them differs%s; nothing was stored", v, info.Render, why)
	case ok && sameLength && worst >= looksTheSame:
		return fmt.Errorf("%s rebuilt, looks the same, bytes differ: compared with the saved %s, its worst frame scores %.1f dB PSNR (average %.1f; %d or more looks the same)%s; nothing was stored", v, info.Render, worst, average, looksTheSame, why)
	case ok && sameLength:
		return fmt.Errorf("%s rebuilt, but it looks different from the saved %s: its worst frame scores %.1f dB PSNR (average %.1f; %d or more looks the same)%s; nothing was stored", v, info.Render, worst, average, looksTheSame, why)
	default:
		return fmt.Errorf("%s rebuilt, but it isn't the same video as the saved %s: a different length or no picture to compare%s; nothing was stored", v, info.Render, why)
	}
}

func pickVersion(dir, v string) (string, error) {
	versions, err := listVersions(dir)
	if err != nil {
		return "", err
	}
	switch {
	case len(versions) == 0:
		return "", errors.New("no versions yet; run `v2 save` first")
	case v == "":
		return versions[len(versions)-1], nil
	case !slices.Contains(versions, v):
		return "", fmt.Errorf("no version %s; run `v2 log` to see versions", v)
	}
	return v, nil
}

// copyVersion puts version v's files in work: its text from git and its media from the store, all but
// the render. What the project keeps out of versions (node_modules, a .venv, .env) is linked in, so
// the assemble command finds the tools it ran with.
func copyVersion(dir, v, work string, assets map[string]asset, render string) error {
	if _, err := gitx.Run(dir, "--work-tree="+work, "restore", "--source="+v, "--worktree", "--", ".", ":(exclude,glob)**/._*"); err != nil {
		return err
	}
	// The render's folder is there, as it was when the render was made: ffmpeg won't make it.
	if err := os.MkdirAll(filepath.Join(work, filepath.FromSlash(path.Dir(render))), 0o755); err != nil {
		return err
	}
	paths := slices.Collect(maps.Keys(assets))
	for _, p := range paths {
		if p == render {
			continue
		}
		if !insideProject(p) {
			return fmt.Errorf("%s isn't inside the project", p)
		}
		if err := store.Get(objectsDir(dir), assets[p].Sha256, filepath.Join(work, filepath.FromSlash(p))); err != nil {
			return fmt.Errorf("%s: %w", p, err)
		}
	}
	current, err := readAssets(dir)
	if err != nil {
		return err
	}
	paths = append(slices.AppendSeq(paths, maps.Keys(current)), render)
	ignored, err := gitx.IgnoredOthers(dir, "--exclude-standard")
	if err != nil {
		return err
	}
	for _, entry := range ignored {
		entry = strings.TrimSuffix(entry, "/")
		holdsMedia := slices.ContainsFunc(paths, func(p string) bool { return p == entry || strings.HasPrefix(p, entry+"/") })
		if holdsMedia || entry == ".v2" || strings.HasPrefix(entry, ".v2/") {
			continue
		}
		link := filepath.Join(work, filepath.FromSlash(entry))
		if _, err := os.Lstat(link); err == nil {
			continue
		}
		if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
			return err
		}
		if err := os.Symlink(filepath.Join(dir, filepath.FromSlash(entry)), link); err != nil {
			return err
		}
	}
	return nil
}

// settingsThatDiffer names the encoder settings the two videos record differently, like
// "threads=15" against "threads=8", or "" when neither records any.
func settingsThatDiffer(saved, rebuilt string) string {
	was, now := media.EncoderOptions(saved), media.EncoderOptions(rebuilt)
	var diffs []string
	for _, o := range was {
		if !slices.Contains(now, o) {
			key, _, _ := strings.Cut(o, "=")
			i := slices.IndexFunc(now, func(n string) bool { return strings.HasPrefix(n, key+"=") })
			if i >= 0 {
				diffs = append(diffs, fmt.Sprintf("%s (saved) vs %s (rebuilt)", o, now[i]))
			}
		}
	}
	if len(diffs) == 0 {
		return ""
	}
	return ". The encoder's settings differ: " + strings.Join(diffs, ", ")
}
