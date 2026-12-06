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

// A push of a branch also carries main's next version as a merge of its newest would make it: the
// newest's files on main's version the branch holds, with the prompts and change-log lines of all its
// versions. Building it leaves the folder untouched, and the owner's folder, which has none of the
// branch's versions, takes it from its bundle the way clone does.
func TestBranchPushCarriesTheMergedVersion(t *testing.T) {
	site, _, owner, env, dir := sharedVideo(t)
	mustRun(t, dir, env, "branch", "new-intro")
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
		t.Fatal("new-intro v1 carries a merged version; only the branch's newest does")
	}
	ready := readyOf(t, site, 2)
	if ready == nil || site.uploads[ready["bundle"].(string)] == nil {
		t.Fatalf("new-intro v2 carries no merged version, or its bundle wasn't uploaded: %v", ready)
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
	if got, want := tree(owner, "v3"), tree(dir, intro+"v2"); !slices.Equal(got, want) {
		t.Fatalf("the merged version's files differ from the branch's newest beyond .v2/commit.json:\n%v\nwant\n%v", got, want)
	}
	var info struct {
		Version string           `json:"version"`
		Message string           `json:"message"`
		Prompts []string         `json:"prompts"`
		Changes []map[string]any `json:"changes"`
	}
	record := git(t, owner, "show", "v3:.v2/commit.json")
	must(t, json.Unmarshal([]byte(record), &info))
	if info.Version != "v3" || info.Message != "my ending, shorter" || !slices.Equal(info.Prompts, []string{"end on the product shot", "cut two seconds"}) || len(info.Changes) != 1 || info.Changes[0]["text"] != "shorter ending" {
		t.Fatalf("the merged version's commit.json: %+v", info)
	}
	// The site checks the record as it writes it: from is {n} alone. It names no branch, since anyone
	// who can clone the video reads it.
	if !strings.Contains(record, "\"from\": {\n    \"n\": 2\n  }") || strings.Contains(record, "new-intro") {
		t.Fatalf("the merged version's from:\n%s", record)
	}
	// The log says it was merged, without the branch.
	if out := mustRun(t, owner, nil, "log"); !strings.Contains(out, "(merged from a branch's v2)") {
		t.Fatalf("log of the merged version: %s", out)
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

// A push of a branch that doesn't hold main's newest on v2.video carries no merge, and says to sync;
// a branch made from the merged main builds its merge on it, with only its own prompts.
func TestBranchBuildsOnTheMergedVersion(t *testing.T) {
	site, alice, owner, env, dir := sharedVideo(t)
	mustRun(t, dir, env, "branch", "new-intro")
	for _, text := range []string{"mine", "mine, shorter"} {
		put(t, dir, "src/edit.txt", text)
		save(t, dir, "-m", text, "--prompt", text, "--change", text)
	}
	mustRun(t, dir, env, "push")
	first := mergeOnSite(t, site, "new-intro")
	mustRun(t, owner, alice, "sync")

	mustRun(t, dir, env, "switch", "main")
	mustRun(t, dir, env, "branch", "titles")
	put(t, dir, "src/titles.txt", "a title")
	save(t, dir, "-m", "a title", "--prompt", "add a title", "--change", "a title")
	if out := mustRun(t, dir, env, "push"); !strings.Contains(out, "main has a newer version on v2.video (V3) that titles doesn't hold yet, so it can't be merged: run `v2 sync`") || readyOf(t, site, 1) != nil {
		t.Fatalf("a push behind main sent a merge, or didn't say to sync: %s", out)
	}
	mustRun(t, dir, env, "switch", "main")
	mustRun(t, dir, env, "sync")
	mustRun(t, dir, env, "branch", "titles-two")
	put(t, dir, "src/titles.txt", "a title")
	save(t, dir, "-m", "a title", "--prompt", "add a title", "--change", "a title")
	mustRun(t, dir, env, "push")
	if v := site.branchPushes[len(site.branchPushes)-1]["versions"].([]any)[0].(map[string]any); v["base"] != 3.0 {
		t.Fatalf("titles-two v1 holds main's V%v, want V3", v["base"])
	}
	next := readyOf(t, site, 1)
	if next == nil {
		t.Fatal("titles-two v1 carries no merged version")
	}
	bundle := filepath.Join(t.TempDir(), "ready.bundle")
	must(t, os.WriteFile(bundle, site.uploads[next["bundle"].(string)], 0o644))
	git(t, owner, "fetch", "-q", bundle, "refs/tags/v4:refs/tags/v4")
	if parents := git(t, owner, "rev-list", "--parents", "-n1", "v4"); parents != next["commit"].(string)+" "+first+"\n" {
		t.Fatalf("the second merge's parents are %q; want only the first merge, %s", parents, first)
	}
	var info struct {
		Version string   `json:"version"`
		Prompts []string `json:"prompts"`
	}
	must(t, json.Unmarshal([]byte(git(t, owner, "show", "v4:.v2/commit.json")), &info))
	if info.Version != "v4" || !slices.Equal(info.Prompts, []string{"add a title"}) {
		t.Fatalf("the second merge's commit.json: %+v", info)
	}
}

// v2.video can't open a bundle, so a branch's push proves each version's files to it: the commit as git
// stores it, every file in its tree, and v2's records. A version over the cap on readable files still
// lists every file there, and a file that can run commands goes up as a readable file wherever it sorts,
// with its git object, so the review shows it.
func TestBranchPushProvesEveryFile(t *testing.T) {
	site, _, owner, env, dir := sharedVideo(t)
	mustRun(t, dir, env, "branch", "captions")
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
	recode(t, site.branchPushes[len(site.branchPushes)-1], &push)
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
	if want := strings.TrimSpace(git(t, dir, "rev-parse", "refs/v2/branch/captions/v1:"+risky)); sent[risky] != want || sent["src/link"] == "" || sent[".v2/config.json"] == "" || captions == 1001 {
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
	check(newest.Proof, dir, "refs/v2/branch/captions/v1")
	if len(git(t, dir, "ls-tree", "-r", "refs/v2/branch/captions/v1")) < 1003*40 || newest.Ready.Proof == "" || newest.Ready.ParentProof == "" {
		t.Fatalf("the merge has no proof, or the tree is short")
	}
	bundle := filepath.Join(t.TempDir(), "ready.bundle")
	must(t, os.WriteFile(bundle, site.uploads[newest.Ready.Bundle], 0o644))
	git(t, owner, "fetch", "-q", "--no-tags", bundle, "refs/tags/v3:refs/ready")
	check(newest.Ready.Proof, owner, "refs/ready")
	check(newest.Ready.ParentProof, owner, "v2")
}

// Every branch version's bundle is a whole pack whose one ref is the one v2 fetches from it, so the
// site can check what it holds. A one-line change to a big file is where `git bundle create` would
// send a delta against the version before, which the site doesn't have in the bundle.
func TestBranchVersionBundlesAreWholePacks(t *testing.T) {
	site, _, _, env, dir := sharedVideo(t)
	mustRun(t, dir, env, "branch", "new-intro")
	var words strings.Builder
	for i := range 5000 {
		fmt.Fprintf(&words, "word %d at %d ms\n", i, i*137)
	}
	put(t, dir, "src/words.txt", words.String())
	save(t, dir, "-m", "words", "--change", "words")
	put(t, dir, "src/words.txt", strings.Replace(words.String(), "word 7 ", "Word 7 ", 1))
	save(t, dir, "-m", "typo", "--change", "typo")
	mustRun(t, dir, env, "push")
	if b := site.branch("new-intro"); b == nil || len(b.versions) != 2 {
		t.Fatal("new-intro's versions didn't reach the site")
	}
}
