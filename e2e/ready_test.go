package e2e

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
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
	if readyOf(t, site, 1) != nil {
		t.Fatal("their v1 carries a merged version; only the newest of the added person's does")
	}
	ready := readyOf(t, site, 2)
	if ready == nil || site.uploads[ready["bundle"].(string)] == nil {
		t.Fatalf("their v2 carries no merged version, or its bundle wasn't uploaded: %v", ready)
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
	if got, want := tree(owner, "v3"), tree(dir, "v2"); !slices.Equal(got, want) {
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
	if info.Version != "v3" || info.Message != "my ending, shorter" || !slices.Equal(info.Prompts, []string{"end on the product shot", "cut two seconds"}) || len(info.Changes) != 1 || info.Changes[0]["text"] != "shorter ending" || info.From.By != "Alice" || info.From.N != 2 {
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
	if again := readyOf(t, site, 2); again["commit"] != ready["commit"] || again["bundle"] != ready["bundle"] {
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
	first := readyOf(t, site, 2)
	site.takes = []map[string]any{{"lineN": 2.0, "mainN": 3.0, "commit": first["commit"]}}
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
		if want := map[float64]any{1: 2.0, 2: 2.0, 3: 3.0}[v["n"].(float64)]; v["base"] != want {
			t.Fatalf("V%v holds the owner's V%v, want V%v", v["n"], v["base"], want)
		}
	}
	next := readyOf(t, site, 3)
	if next == nil {
		t.Fatal("their v3 carries no merged version")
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
	if info.Version != "v4" || !slices.Equal(info.Prompts, []string{"add a title"}) || info.From.N != 3 {
		t.Fatalf("the second merge's commit.json: %+v", info)
	}

	// A first merge the site holds as another commit than this folder builds can't be built on.
	site.takes[0]["commit"] = strings.Repeat("0", 40)
	mustRun(t, dir, env, "push")
	if readyOf(t, site, 3) != nil {
		t.Fatal("their v3 carries a merged version built on a first merge the site doesn't have")
	}
}

// v2.video can't open a bundle, so an added person's push proves each version's files to it: the commit
// as git stores it, every file in its tree, and v2's records. A version over the cap on readable files
// still lists every file there, and a file that can run commands goes up as a readable file wherever it
// sorts, with its git object, so the review shows it.
func TestAddedPersonPushProvesEveryFile(t *testing.T) {
	site, env := cloneSite(t)
	owner, _, _ := pushedProject(t, env)
	dir := filepath.Join(t.TempDir(), "demo")
	addedClone(t, site, env, dir)
	for i := range 1001 {
		put(t, dir, fmt.Sprintf("src/captions/%04d.txt", i), strconv.Itoa(i))
	}
	risky := "src/zz/.vscode/tasks.json"
	put(t, dir, risky, `{"tasks":[{"command":"echo hi","runOptions":{"runOn":"folderOpen"}}]}`)
	must(t, os.Symlink("captions", filepath.Join(dir, "src/link")))
	save(t, dir, "-m", "captions", "--prompt", "add captions", "--change", "captions")
	if out := mustRun(t, dir, env, "push"); !strings.Contains(out, "v1 has over 1000 text files; the site shows the first 1000, and every file that can run commands") {
		t.Fatalf("push: %s", out)
	}

	var push struct {
		Versions []struct {
			N     int
			Proof string
			Files []struct{ Path, Sha256, Source, ID string }
			Ready struct{ Commit, Bundle, Proof, ParentProof string }
		}
	}
	recode(t, site.pushes[len(site.pushes)-1], &push)
	newest := push.Versions[len(push.Versions)-1]
	captions, sent := 0, map[string]string{}
	for _, f := range newest.Files {
		if f.Source != "code" && f.Source != "symlink" {
			continue
		}
		if strings.HasPrefix(f.Path, "src/captions/") {
			captions++
		}
		sent[f.Path] = f.ID
		if f.ID == "" || string(site.uploads[f.Sha256]) != git(t, dir, "cat-file", "blob", f.ID) {
			t.Fatalf("%s went up without its git object, or as other bytes: %q", f.Path, f.ID)
		}
	}
	if want := strings.TrimSpace(git(t, dir, "rev-parse", "v1:"+risky)); sent[risky] != want || sent["src/link"] == "" || sent[".v2/config.json"] == "" || captions == 1001 {
		t.Fatalf("sent %d of 1001 captions; %s as %q, want %s, and the symlink and config", captions, risky, sent[risky], want)
	}

	// Each proof is the commit and its whole tree as git has them; v2's records and the symlink come with their text.
	check := func(proofSum, repo, rev string) {
		t.Helper()
		var p struct {
			Commit string            `json:"commit"`
			Tree   [][3]string       `json:"tree"`
			Files  map[string]string `json:"files"`
		}
		must(t, json.Unmarshal(site.uploads[proofSum], &p))
		tree := make([]string, 0, len(p.Tree))
		for _, e := range p.Tree {
			kind := map[bool]string{true: "commit", false: "blob"}[e[0] == "160000"]
			tree = append(tree, e[0]+" "+kind+" "+e[1]+"\t"+e[2])
		}
		if want := strings.Split(strings.TrimSuffix(git(t, repo, "ls-tree", "-r", rev), "\n"), "\n"); !slices.Equal(tree, want) {
			t.Fatalf("%s's proof lists %d files, git %d", rev, len(tree), len(want))
		}
		if p.Commit != git(t, repo, "cat-file", "commit", rev) {
			t.Fatalf("%s's proof has another commit:\n%s", rev, p.Commit)
		}
		for _, f := range []string{".v2/commit.json", ".v2/assets.json"} {
			if p.Files[f] != git(t, repo, "show", rev+":"+f) {
				t.Fatalf("%s's proof has another %s", rev, f)
			}
		}
		if links := strings.Count(strings.Join(tree, "\n"), "120000 "); len(p.Files) != 2+links {
			t.Fatalf("%s's proof has %d texts for %d symlinks", rev, len(p.Files), links)
		}
	}
	check(newest.Proof, dir, "v1")
	if len(git(t, dir, "ls-tree", "-r", "v1")) < 1003*40 || newest.Ready.Proof == "" || newest.Ready.ParentProof == "" {
		t.Fatalf("the merge has no proof, or the tree is short")
	}
	bundle := filepath.Join(t.TempDir(), "ready.bundle")
	must(t, os.WriteFile(bundle, site.uploads[newest.Ready.Bundle], 0o644))
	git(t, owner, "fetch", "-q", "--no-tags", bundle, "refs/tags/v3:refs/ready")
	check(newest.Ready.Proof, owner, "refs/ready")
	check(newest.Ready.ParentProof, owner, "v2")
}
