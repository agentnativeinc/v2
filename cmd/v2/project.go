package main

// A project folder, and the records v2 keeps for it in .v2.

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/agentnativeinc/v2/internal/walk"
)

const (
	assetsFile = ".v2/assets.json"
	commitFile = ".v2/commit.json"
	configFile = ".v2/config.json"
)

type asset struct {
	Sha256 string `json:"sha256"`
	Size   int64  `json:"size"`
	Source string `json:"source"`
}

type config struct {
	Assemble string `json:"assemble"`
	Render   string `json:"render"`
}

type commitInfo struct {
	Version  string   `json:"version"`
	Message  string   `json:"message"`
	Prompts  []string `json:"prompts,omitempty"`
	Model    string   `json:"model,omitempty"`
	Changes  []change `json:"changes"`
	Assemble string   `json:"assemble"`
	Render   string   `json:"render,omitempty"`
	SavedAt  string   `json:"saved_at"`
	// From is set on main's version made by merging a branch.
	From *mergedFrom `json:"from,omitempty"`
}

// findProject returns the project folder that holds dir, looking up from dir like git does.
func findProject(dir string) (string, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	for d := abs; ; d = filepath.Dir(d) {
		if _, err := os.Stat(filepath.Join(d, assetsFile)); err == nil {
			return d, nil
		}
		if d == filepath.Dir(d) {
			return "", errors.New("not a v2 project here; run `v2 init` first")
		}
	}
}

func objectsDir(dir string) string {
	return filepath.Join(dir, ".v2", "objects")
}

func readAssets(dir string) (map[string]asset, error) {
	b, err := os.ReadFile(filepath.Join(dir, assetsFile))
	if err != nil {
		return nil, err
	}
	assets := map[string]asset{}
	if err := json.Unmarshal(b, &assets); err != nil {
		return nil, fmt.Errorf("%s is not valid JSON: %w", assetsFile, err)
	}
	return withoutAppleDouble(assets), nil
}

// withoutAppleDouble drops the Mac's ._ files, which versions saved before v2 skipped them list as media.
// Restoring one can stop a restore halfway: the Mac moves and deletes them along with their partners.
func withoutAppleDouble(assets map[string]asset) map[string]asset {
	maps.DeleteFunc(assets, func(path string, _ asset) bool { return walk.AppleDouble(path) })
	return assets
}

func readConfig(dir string) (config, error) {
	var cfg config
	return cfg, readJSON(filepath.Join(dir, configFile), &cfg)
}

// readJSON decodes the file at path into v, and leaves v as it is when there's no such file.
func readJSON(path string, v any) error {
	b, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if err := json.Unmarshal(b, v); err != nil {
		return fmt.Errorf("%s is not valid JSON: %w", path, err)
	}
	return nil
}

// writeJSON writes map keys sorted, so git diffs stay small.
func writeJSON(path string, v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	return walk.WriteFile(path, append(b, '\n'))
}

// validSum is the only shape a hash from the site may have, because it becomes a path in .v2/objects.
var validSum = regexp.MustCompile(`^([0-9a-f]{64}|unhashed:[A-Za-z0-9_-]+)$`)

// insideProject refuses paths that aren't inside the project: older uploads recorded absolute ones, and a
// stranger's project could name .git/hooks, or .v2, under any name Windows reads as either.
func insideProject(p string) bool {
	return filepath.IsLocal(p) && !strings.Contains(p, `\`) && !gitWontCheckOut(p, false) && !dotV2(p) && !refusedHere(p)
}

// dotV2 says whether the name p starts with reads as .v2, as ntfsDotGit reads .git: in any case, then
// only the dots and spaces Windows drops, up to the end of the name, a backslash or a ":" (an NTFS
// stream). Like git's protection of .git, this holds on every OS, so a project stays safe to clone on any.
func dotV2(p string) bool {
	if len(p) < 3 || !strings.EqualFold(p[:3], ".v2") {
		return false
	}
	tail := strings.TrimLeft(p[3:], ". ")
	return tail == "" || strings.IndexByte("/\\:", tail[0]) >= 0
}

// v2Folder says whether a name at the top of the project in dir is its .v2 folder: spelled as one, or
// another name Windows has for the same folder, such as its short name. A name nothing on disk answers
// to can't be another name for .v2.
func v2Folder(dir string) func(top string) bool {
	v2, v2Err := os.Lstat(filepath.Join(dir, ".v2"))
	same := map[string]bool{}
	return func(top string) bool {
		if dotV2(top) {
			return true
		}
		if is, ok := same[top]; ok {
			return is
		}
		fi, err := os.Lstat(filepath.Join(dir, top))
		same[top] = err == nil && v2Err == nil && os.SameFile(fi, v2)
		return same[top]
	}
}

// writable is insideProject, and it also refuses going through anything that isn't a real folder,
// so a link can't send a write somewhere else, like .git/config.
func writable(dir, p string) bool {
	parts := strings.Split(p, "/")
	if !insideProject(p) || v2Folder(dir)(parts[0]) {
		return false
	}
	here := dir
	for i, part := range parts {
		here = filepath.Join(here, part)
		fi, err := os.Lstat(here)
		if err != nil {
			continue
		}
		last := i == len(parts)-1
		if last && !fi.Mode().IsRegular() || !last && !fi.IsDir() {
			return false
		}
	}
	return true
}
