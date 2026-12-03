package e2e

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// folderState is a folder's refs, HEAD, git status and files.
func folderState(t *testing.T, dir string) string {
	t.Helper()
	return fmt.Sprint(git(t, dir, "for-each-ref"), git(t, dir, "rev-parse", "HEAD"), git(t, dir, "status", "--porcelain", "--untracked-files=all"), snapshot(t, dir))
}

// readyOf is the ready version the fake site's last push sent with version n, or nil.
func readyOf(t *testing.T, site *fakeSite, n float64) map[string]any {
	t.Helper()
	for _, v := range site.pushes[len(site.pushes)-1]["versions"].([]any) {
		if v := v.(map[string]any); v["n"] == n {
			ready, _ := v["ready"].(map[string]any)
			return ready
		}
	}
	t.Fatalf("the last push has no V%g", n)
	return nil
}

// A push from the folder of someone added to the video also carries the owner's next version as a
// merge of their newest would make it: their files on the owner's version the line started from,
// with all their prompts and change-log lines. Building it leaves their folder untouched, and the owner's
// folder, which has none of their versions, takes it from its bundle the way clone does.
func TestAddedPersonPushCarriesTheMergedVersion(t *testing.T) {
	site, env := cloneSite(t)
	owner, _, _ := pushedProject(t, env)
	dir := filepath.Join(t.TempDir(), "demo")
	addedClone(t, site, env, dir)
	put(t, dir, "src/edit.txt", "mine")
	put(t, dir, "scripts/render.sh", "#!/bin/sh\necho render\n")
	must(t, os.Chmod(filepath.Join(dir, "scripts/render.sh"), 0o755))
	save(t, dir, "-m", "my ending", "--prompt", "end on the product shot", "--change", "0:01-0:02 new ending")
	put(t, dir, "src/edit.txt", "mine, shorter")
	writeRandom(t, filepath.Join(dir, "assets/generated/outro.mp3"), 1<<16)
	save(t, dir, "-m", "my ending, shorter", "--prompt", "cut two seconds", "--change", "shorter ending")

	before := folderState(t, dir)
	mustRun(t, dir, env, "push")
	if after := folderState(t, dir); after != before {
		t.Fatalf("push changed the folder:\n%s\nwas:\n%s", after, before)
	}
	for _, n := range []float64{1, 2, 3} {
		if readyOf(t, site, n) != nil {
			t.Fatalf("V%g carries a merged version; only the newest of the added person's does", n)
		}
	}
	ready := readyOf(t, site, 4)
	if ready == nil || site.uploads[ready["bundle"].(string)] == nil {
		t.Fatalf("V4 carries no merged version, or its bundle wasn't uploaded: %v", ready)
	}

	bundle := filepath.Join(t.TempDir(), "ready.bundle")
	must(t, os.WriteFile(bundle, site.uploads[ready["bundle"].(string)], 0o644))
	git(t, owner, "fetch", "-q", bundle, "refs/tags/v3:refs/tags/v3")
	if got := strings.TrimSpace(git(t, owner, "rev-parse", "v3")); got != ready["commit"] {
		t.Fatalf("the bundle's v3 is %s, not the commit the push named, %s", got, ready["commit"])
	}
	if parents, v2 := git(t, owner, "rev-list", "--parents", "-n1", "v3"), git(t, owner, "rev-parse", "v2"); parents != strings.TrimSpace(ready["commit"].(string))+" "+v2 {
		t.Fatalf("the merged version's parents are %q; want only the owner's V2, %s", parents, v2)
	}
	tree := func(dir, rev string) []string {
		return slices.DeleteFunc(strings.Split(git(t, dir, "ls-tree", "-r", rev), "\n"), func(l string) bool { return strings.HasSuffix(l, "\t.v2/commit.json") })
	}
	if got, want := tree(owner, "v3"), tree(dir, "v4"); !slices.Equal(got, want) {
		t.Fatalf("the merged version's files differ from the added person's newest beyond .v2/commit.json:\n%v\nwant\n%v", got, want)
	}
	var info struct {
		Version string           `json:"version"`
		Message string           `json:"message"`
		Prompts []string         `json:"prompts"`
		Changes []map[string]any `json:"changes"`
		From    struct {
			By string `json:"by"`
			N  int    `json:"n"`
		} `json:"from"`
	}
	must(t, json.Unmarshal([]byte(git(t, owner, "show", "v3:.v2/commit.json")), &info))
	if info.Version != "v3" || info.Message != "my ending, shorter" || !slices.Equal(info.Prompts, []string{"end on the product shot", "cut two seconds"}) || len(info.Changes) != 1 || info.Changes[0]["text"] != "shorter ending" || info.From.By != "Alice" || info.From.N != 4 {
		t.Fatalf("the merged version's commit.json: %+v", info)
	}

	// A release binary reads a merged version's commit.json, which has a field it doesn't know.
	if old := os.Getenv("V2_OLD_BIN"); old != "" {
		if out, code := runBin(t, old, owner, gitIdentity, "log"); code != 0 || !strings.Contains(out, "v3  ") || !strings.Contains(out, `"end on the product shot" ; "cut two seconds"`) {
			t.Fatalf("release log of the merged version: exit %d: %s", code, out)
		}
	}

	if out := mustRun(t, dir, env, "push"); !strings.Contains(out, "already up to date") {
		t.Fatalf("second push: %s", out)
	}
	if again := readyOf(t, site, 4); again["commit"] != ready["commit"] || again["bundle"] != ready["bundle"] {
		t.Fatalf("a second push built another merged version: %v, then %v", ready, again)
	}
}

// After the owner merges someone's version, their next versions hold that merge: they say so (base),
// and the next merge builds on it with only the prompts since. Its bundle then needs only what the
// owner's folder took from the first merge.
func TestAddedPersonBuildsOnTheirMergedVersion(t *testing.T) {
	site, env := cloneSite(t)
	owner, _, _ := pushedProject(t, env)
	dir := filepath.Join(t.TempDir(), "demo")
	addedClone(t, site, env, dir)
	for _, text := range []string{"mine", "mine, shorter"} {
		put(t, dir, "src/edit.txt", text)
		save(t, dir, "-m", text, "--prompt", text, "--change", text)
	}
	mustRun(t, dir, env, "push")
	first := readyOf(t, site, 4)
	site.takes = []map[string]any{{"lineN": 4.0, "mainN": 3.0, "commit": first["commit"]}}
	fetch := func(ready map[string]any, tag string) {
		t.Helper()
		bundle := filepath.Join(t.TempDir(), "ready.bundle")
		must(t, os.WriteFile(bundle, site.uploads[ready["bundle"].(string)], 0o644))
		git(t, owner, "fetch", "-q", bundle, "refs/tags/"+tag+":refs/tags/"+tag)
	}
	fetch(first, "v3")

	put(t, dir, "src/edit.txt", "mine, after the merge")
	save(t, dir, "-m", "after the merge", "--prompt", "add a title", "--change", "a title")
	mustRun(t, dir, env, "push")
	for _, v := range site.pushes[len(site.pushes)-1]["versions"].([]any) {
		v := v.(map[string]any)
		if want := map[float64]any{3: 2.0, 4: 2.0, 5: 3.0}[v["n"].(float64)]; v["base"] != want {
			t.Fatalf("V%v holds the owner's V%v, want V%v", v["n"], v["base"], want)
		}
	}
	next := readyOf(t, site, 5)
	if next == nil {
		t.Fatal("V5 carries no merged version")
	}
	fetch(next, "v4")
	if parents := git(t, owner, "rev-list", "--parents", "-n1", "v4"); parents != next["commit"].(string)+" "+first["commit"].(string)+"\n" {
		t.Fatalf("the second merge's parents are %q; want only the first merge, %s", parents, first["commit"])
	}
	var info struct {
		Version string   `json:"version"`
		Prompts []string `json:"prompts"`
		From    struct {
			N int `json:"n"`
		} `json:"from"`
	}
	must(t, json.Unmarshal([]byte(git(t, owner, "show", "v4:.v2/commit.json")), &info))
	if info.Version != "v4" || !slices.Equal(info.Prompts, []string{"add a title"}) || info.From.N != 5 {
		t.Fatalf("the second merge's commit.json: %+v", info)
	}

	// A first merge the site holds as another commit than this folder builds can't be built on.
	site.takes[0]["commit"] = strings.Repeat("0", 40)
	mustRun(t, dir, env, "push")
	if readyOf(t, site, 5) != nil {
		t.Fatal("V5 carries a merged version built on a first merge the site doesn't have")
	}
}
