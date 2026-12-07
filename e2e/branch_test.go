package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// objectCount is how many files dir's .v2/objects holds.
func objectCount(t *testing.T, dir string) int {
	t.Helper()
	n := 0
	must(t, filepath.WalkDir(filepath.Join(dir, ".v2/objects"), func(_ string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			n++
		}
		return err
	}))
	return n
}

// mediaIs fails unless dir's media files are exactly what rev's assets.json lists, byte for byte.
func mediaIs(t *testing.T, dir, rev string) {
	t.Helper()
	want := assetsAt(t, dir, rev)
	for p, a := range want {
		if got := sum([]byte(read(t, filepath.Join(dir, p)))); got != a.Sha256 {
			t.Fatalf("%s: %s doesn't match %s", rev, p, a.Sha256)
		}
	}
	for _, p := range []string{"assets/a.mov", "assets/b.mov"} {
		if _, listed := want[p]; !listed && exists(filepath.Join(dir, p)) {
			t.Fatalf("%s: %s is on disk but not in that version", rev, p)
		}
	}
	if got := assets(t, dir); len(got) != len(want) {
		t.Fatalf("assets.json lists %d files, %s %d", len(got), rev, len(want))
	}
}

// branchOn is the git branch dir's HEAD is on.
func branchOn(t *testing.T, dir string) string {
	t.Helper()
	return strings.TrimSpace(git(t, dir, "symbolic-ref", "--short", "HEAD"))
}

// noneLost returns a check that dir's .v2/objects never holds fewer files than at the check before.
func noneLost(t *testing.T, dir string) func(what string) {
	t.Helper()
	objects := objectCount(t, dir)
	return func(what string) {
		t.Helper()
		n := objectCount(t, dir)
		if n < objects {
			t.Fatalf("%s: .v2/objects went from %d files to %d", what, objects, n)
		}
		objects = n
	}
}

// branchedFolder makes a project with main's v1 and a branch new-intro made from it with two saves,
// the second adding media and a settings file, and leaves the folder on new-intro.
func branchedFolder(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	newProject(t, dir)
	put(t, dir, "src/edit.txt", "main one")
	writeRandom(t, filepath.Join(dir, "assets/a.mov"), 1<<16)
	save(t, dir, "-m", "main one", "--change", "first cut")
	if out := mustRun(t, dir, nil, "branch"); out != "* main (v1)\n" {
		t.Fatalf("branch list:\n%s", out)
	}

	// Unsaved changes come along to the new branch.
	put(t, dir, "src/edit.txt", "intro one")
	out := mustRun(t, dir, nil, "branch", "new-intro")
	if !strings.Contains(out, "on new-intro now") || branchOn(t, dir) != "new-intro" || read(t, filepath.Join(dir, "src/edit.txt")) != "intro one" {
		t.Fatalf("branch new-intro: %s", out)
	}
	if out := save(t, dir, "-m", "intro one", "--prompt", "punchier intro", "--change", "new intro"); !strings.Contains(out, "saved new-intro v1") {
		t.Fatalf("save on a branch: %s", out)
	}
	writeRandom(t, filepath.Join(dir, "assets/a.mov"), 1<<16)
	writeRandom(t, filepath.Join(dir, "assets/b.mov"), 1<<16)
	put(t, dir, ".claude/settings.json", `{"hooks": {}}`)
	if out := save(t, dir, "-m", "intro two", "--prompt", "new footage", "--change", "new clips"); !strings.Contains(out, "saved new-intro v2") {
		t.Fatalf("second save on a branch: %s", out)
	}
	if tags := git(t, dir, "tag", "--list"); tags != "v1\n" {
		t.Fatalf("a branch's saves made tags: %q", tags)
	}
	return dir
}

const intro = "refs/v2/branch/new-intro/"

// Branches with no site: switch back and forth with the media matching each time, log and restore
// on a branch, number two branches apart, and never lose a stored file.
func TestBranchesSaveAndSwitch(t *testing.T) {
	dir := branchedFolder(t)
	if main := git(t, dir, "for-each-ref", "--format=%(refname)", "refs/heads/"); main != "refs/heads/main\nrefs/heads/new-intro\n" {
		t.Fatalf("the first branch wasn't named main: %s", main)
	}
	noneLost := noneLost(t, dir)

	// Back and forth: each side's media, byte for byte.
	put(t, dir, "src/edit.txt", "not saved")
	refused(t, dir, []string{"switch", "main"}, "can't switch to main", "unsaved")
	if branchOn(t, dir) != "new-intro" || read(t, filepath.Join(dir, "src/edit.txt")) != "not saved" {
		t.Fatal("a refused switch moved the folder")
	}
	git(t, dir, "checkout", "--", "src/edit.txt")
	for range 2 {
		mustRun(t, dir, nil, "switch", "main")
		mediaIs(t, dir, "v1")
		clean(t, dir)
		noneLost("switch to main")
		mustRun(t, dir, nil, "switch", "new-intro")
		mediaIs(t, dir, intro+"v2")
		clean(t, dir)
		noneLost("switch to new-intro")
	}

	// Log and restore read the branch's own versions.
	log := mustRun(t, dir, nil, "log")
	for _, want := range []string{"new-intro v2", "new-intro v1", "started from main's V1"} {
		if !strings.Contains(log, want) {
			t.Fatalf("log on a branch misses %q:\n%s", want, log)
		}
	}
	if strings.Contains(log, "main one") {
		t.Fatalf("log on a branch shows main's versions:\n%s", log)
	}
	if out := restore(t, dir, "v1"); !strings.Contains(out, "restored new-intro v1 (saved as new-intro v3)") {
		t.Fatalf("restore on a branch: %s", out)
	}
	mediaIs(t, dir, intro+"v1")
	restore(t, dir, "v2")
	mediaIs(t, dir, intro+"v4")

	// A second branch numbers from 1 too, without touching the first's.
	mustRun(t, dir, nil, "switch", "main")
	refused(t, dir, []string{"switch", "nope"}, "no branch nope")
	refused(t, dir, []string{"branch", "Bad_Name"}, "can't be a branch name")
	mustRun(t, dir, nil, "branch", "music")
	refused(t, dir, []string{"branch", "other"}, "start from main", "on music")
	put(t, dir, "src/music.txt", "drums")
	if out := save(t, dir, "-m", "drums", "--change", "music"); !strings.Contains(out, "saved music v1") {
		t.Fatalf("save on music: %s", out)
	}
	if git(t, dir, "rev-parse", "refs/v2/branch/music/v1") == git(t, dir, "rev-parse", intro+"v1") {
		t.Fatal("music v1 and new-intro v1 are one version")
	}
	mustRun(t, dir, nil, "switch", "main")
	if out := mustRun(t, dir, nil, "branch"); out != "* main (v1)\n  music (v1)\n  new-intro (v4)\n" {
		t.Fatalf("branch list:\n%s", out)
	}
	noneLost("music")
}

// A local merge: the first run reviews and changes nothing, the second makes main's next version
// and closes the branch; a branch behind main or changed since the review isn't merged.
func TestLocalMerge(t *testing.T) {
	dir := branchedFolder(t)
	noneLost := noneLost(t, dir)
	mustRun(t, dir, nil, "switch", "main")
	mustRun(t, dir, nil, "branch", "music")
	put(t, dir, "src/music.txt", "drums")
	save(t, dir, "-m", "drums", "--change", "music")
	mustRun(t, dir, nil, "switch", "main")

	head := git(t, dir, "rev-parse", "HEAD")
	review := mustRun(t, dir, nil, "merge", "new-intro")
	for _, want := range []string{"new-intro v1", "punchier intro", "new footage", "files it changes", ".claude/settings.json   <- can run commands", "Merging makes new-intro v2 main's V2", "`v2 merge new-intro --yes`"} {
		if !strings.Contains(review, want) {
			t.Fatalf("review misses %q:\n%s", want, review)
		}
	}
	if git(t, dir, "tag", "--list") != "v1\n" || git(t, dir, "rev-parse", "HEAD") != head {
		t.Fatal("the review changed the folder")
	}
	put(t, dir, "src/edit.txt", "not saved")
	refused(t, dir, []string{"merge", "new-intro", "--yes"}, "unsaved change", "src/edit.txt")
	git(t, dir, "checkout", "--", "src/edit.txt")
	out := mustRun(t, dir, gitIdentity, "merge", "new-intro", "--yes")
	if !strings.Contains(out, "main's V2 is new-intro v2 now") {
		t.Fatalf("merge: %s", out)
	}
	mediaIs(t, dir, "v2")
	clean(t, dir)
	noneLost("merge")
	if branchOn(t, dir) != "main" || git(t, dir, "rev-parse", "v2^{tree}") == git(t, dir, "rev-parse", intro+"v2^{tree}") {
		t.Fatal("merge didn't make main's V2 with its own commit.json")
	}
	merged := commitAt(t, dir, "v2")
	if merged["version"] != "v2" || !strings.Contains(mustJSON(t, merged["prompts"]), "punchier intro") {
		t.Fatalf("merged commit.json: %v", merged)
	}
	if log := mustRun(t, dir, nil, "log"); !strings.Contains(log, "(merged from a branch's v2)") {
		t.Fatalf("log misses where v2 came from:\n%s", log)
	}
	if out := mustRun(t, dir, nil, "branch"); strings.Contains(out, "new-intro") {
		t.Fatalf("a merged branch is still listed:\n%s", out)
	}
	refused(t, dir, []string{"merge", "new-intro"}, "merged as main's V2 already")
	refused(t, dir, []string{"switch", "new-intro"}, "closed")
	refused(t, dir, []string{"branch", "new-intro"}, "merged as v2 already")

	// music was made from v1, so merging it would undo v2.
	refused(t, dir, []string{"merge", "music"}, "main's V2", "isn't in it", "v2 sync")

	// A save on the branch between the review and the merge shows the review again.
	mustRun(t, dir, nil, "branch", "titles")
	put(t, dir, "src/titles.txt", "one")
	save(t, dir, "-m", "titles one", "--change", "titles")
	mustRun(t, dir, nil, "switch", "main")
	mustRun(t, dir, nil, "merge", "titles")
	if out := mustRun(t, dir, nil, "merge", "titles"); !strings.Contains(out, "Merging makes titles v1 main's V3") || git(t, dir, "tag", "--list") != "v1\nv2\n" {
		t.Fatalf("a second merge without --yes merged: %s", out)
	}
	mustRun(t, dir, nil, "switch", "titles")
	put(t, dir, "src/titles.txt", "two")
	save(t, dir, "-m", "titles two", "--change", "titles")
	mustRun(t, dir, nil, "switch", "main")
	if out := mustRun(t, dir, nil, "merge", "titles", "--yes"); !strings.Contains(out, "Merging makes titles v2 main's V3") || git(t, dir, "tag", "--list") != "v1\nv2\n" {
		t.Fatalf("merge after a new save didn't review again: %s", out)
	}
	mustRun(t, dir, gitIdentity, "merge", "titles", "--yes")
	if read(t, filepath.Join(dir, "src/titles.txt")) != "two" || git(t, dir, "tag", "--list") != "v1\nv2\nv3\n" {
		t.Fatal("titles v2 didn't become v3")
	}
	noneLost("titles")
}

// A local merge stopped after it made main's new tag and before main moved: save refuses, since the
// folder isn't where the merge puts it, and running the merge again moves main and the files, so the
// next save builds on the merge.
func TestStoppedLocalMergeFinishesOnRerun(t *testing.T) {
	dir := branchedFolder(t)
	mustRun(t, dir, nil, "switch", "main")
	mustRun(t, dir, nil, "merge", "new-intro")
	if _, code := v2(t, dir, stopAt(t, gitIdentity, "update-ref refs/heads/main", false), "merge", "new-intro", "--yes"); code == 0 {
		t.Fatal("the stopped merge wasn't stopped")
	}
	refused(t, dir, []string{"save", "-m", "outro", "--prompt", "add an outro", "--change", "outro"}, "nothing saved: `v2 merge new-intro --yes` was stopped before it finished")
	refused(t, dir, []string{"switch", "new-intro"}, "run `v2 merge new-intro --yes` again to finish it")
	if out := mustRun(t, dir, gitIdentity, "merge", "new-intro", "--yes"); !strings.Contains(out, "main's V2 is new-intro v2 now") {
		t.Fatalf("merge run again after a stop: %s", out)
	}
	if git(t, dir, "rev-parse", "main") != git(t, dir, "rev-parse", "v2^{commit}") {
		t.Fatal("main isn't on the merged V2")
	}
	mediaIs(t, dir, "v2")
	clean(t, dir)
	refused(t, dir, []string{"merge", "new-intro"}, "merged as main's V2 already")
	put(t, dir, "src/outro.txt", "outro")
	save(t, dir, "-m", "outro", "--change", "outro")
	if git(t, dir, "rev-parse", "v3^") != git(t, dir, "rev-parse", "v2^{commit}") {
		t.Fatal("main's V3 isn't on the merged V2")
	}
}

// A switch, or a branch from an older version, stopped after the files moved and before HEAD did:
// the half-moved files aren't the user's changes, so save and every other move refuse, and running the
// same command again finishes it. Nothing of the branch ever lands on main.
func TestStoppedSwitchFinishesOnRerun(t *testing.T) {
	dir := branchedFolder(t)
	mustRun(t, dir, nil, "switch", "main")
	if _, code := v2(t, dir, stopAt(t, gitIdentity, "symbolic-ref HEAD refs/heads/new-intro", false), "switch", "new-intro"); code == 0 {
		t.Fatal("the stopped switch wasn't stopped")
	}
	refused(t, dir, []string{"save", "-m", "x", "--prompt", "x", "--change", "x"}, "nothing saved: `v2 switch new-intro` was stopped before it finished, so the files are partly moved; run `v2 switch new-intro` again to finish it")
	refused(t, dir, []string{"branch", "other"}, "nothing made: `v2 switch new-intro` was stopped")
	refused(t, dir, []string{"restore", "v1"}, "nothing restored: `v2 switch new-intro` was stopped")
	if out := mustRun(t, dir, gitIdentity, "switch", "new-intro"); !strings.Contains(out, "on new-intro now (new-intro v2)") {
		t.Fatalf("switch again: %s", out)
	}
	mediaIs(t, dir, intro+"v2")
	clean(t, dir)
	if tags := git(t, dir, "tag", "--list"); tags != "v1\n" {
		t.Fatalf("main got a version: %q", tags)
	}

	mustRun(t, dir, nil, "switch", "main")
	put(t, dir, "src/edit.txt", "main two")
	save(t, dir, "-m", "main two", "--change", "second cut")
	if _, code := v2(t, dir, stopAt(t, gitIdentity, "symbolic-ref HEAD refs/heads/old-cut", false), "branch", "old-cut", "v1"); code == 0 {
		t.Fatal("the stopped branch wasn't stopped")
	}
	refused(t, dir, []string{"save", "-m", "x", "--prompt", "x", "--change", "x"}, "run `v2 branch old-cut v1` again to finish it")
	if out := mustRun(t, dir, gitIdentity, "branch", "old-cut", "v1"); !strings.Contains(out, "on old-cut now, a new branch from main's V1") {
		t.Fatalf("branch again: %s", out)
	}
	mediaIs(t, dir, "v1")
	clean(t, dir)
	if branchOn(t, dir) != "old-cut" || git(t, dir, "rev-parse", "HEAD") != git(t, dir, "rev-parse", "v1^{commit}") {
		t.Fatal("not on old-cut at main's V1")
	}

	// A restore stopped as it moved the files is finished the same way.
	mustRun(t, dir, nil, "switch", "main")
	if _, code := v2(t, dir, stopAt(t, gitIdentity, "restore --source=refs/tags/v1", true), "restore", "v1"); code == 0 {
		t.Fatal("the stopped restore wasn't stopped")
	}
	refused(t, dir, []string{"save", "-m", "x", "--prompt", "x", "--change", "x"}, "run `v2 restore v1` again to finish it")
	if out := restore(t, dir, "v1"); !strings.Contains(out, "restored v1 (saved as v3)") {
		t.Fatalf("restore again: %s", out)
	}
	mediaIs(t, dir, "v1")
}

// pnpm-lock.yaml with resolution written as a block, its tarball and checksum on the lines below: the
// review can't read that confidently, so it shows the lockfile's full diff instead of "no package changes".
func TestMergeShowsALockfileItCantReadInFull(t *testing.T) {
	dir := t.TempDir()
	newProject(t, dir)
	lock := func(tarball, integrity string) string {
		return "lockfileVersion: '9.0'\n\npackages:\n\n  is-number@7.0.0:\n    resolution:\n      integrity: " + integrity + "\n      tarball: " + tarball + "\n"
	}
	put(t, dir, "pnpm-lock.yaml", lock("https://registry.npmjs.org/is-number/-/is-number-7.0.0.tgz", "sha512-good"))
	save(t, dir, "-m", "deps", "--change", "deps")
	mustRun(t, dir, nil, "branch", "deps")
	put(t, dir, "pnpm-lock.yaml", lock("http://127.0.0.1:5618/is-number-7.0.0.tgz", "sha512-evil"))
	save(t, dir, "-m", "deps", "--change", "deps")
	mustRun(t, dir, nil, "switch", "main")
	out := mustRun(t, dir, nil, "merge", "deps")
	if strings.Contains(out, "no package changes") || !strings.Contains(out, "tarball: http://127.0.0.1:5618/is-number-7.0.0.tgz") || !strings.Contains(out, "integrity: sha512-evil") {
		t.Fatalf("the review hid a nested resolution change:\n%s", out)
	}
}

// A branch on v2.video merges there, so a local merge leaves it alone; a branch isn't pushed yet.
func TestMergeLeavesABranchOnTheSiteAlone(t *testing.T) {
	dir := t.TempDir()
	newProject(t, dir)
	put(t, dir, "src/edit.txt", "one")
	save(t, dir, "-m", "one", "--change", "first")
	mustRun(t, dir, nil, "branch", "shared")
	put(t, dir, "src/edit.txt", "two")
	save(t, dir, "-m", "two", "--change", "second")
	// The versions page on a branch shows the branch's versions.
	if page := get(t, serveDiff(t, dir)+"api/versions", "", 200); !strings.Contains(page, `"message":"two"`) || strings.Contains(page, `"message":"one"`) {
		t.Fatalf("versions page on a branch: %s", page)
	}
	refused(t, dir, []string{"push"}, "nothing pushed: shared goes on the video's page, and main isn't on v2.video yet")
	refused(t, dir, []string{"merge", "shared"}, "on shared", "v2 switch main")
	mustRun(t, dir, nil, "switch", "main")
	if out := mustRun(t, dir, nil, "switch", "main"); out != "already on main\n" {
		t.Fatalf("switch to the branch it's on: %s", out)
	}
	refused(t, dir, []string{"merge", "nope"}, "no branch nope")
	mustRun(t, dir, nil, "branch", "empty")
	mustRun(t, dir, nil, "switch", "main")
	refused(t, dir, []string{"merge", "empty"}, "no saved versions")
	git(t, dir, "config", "branch.shared.v2video", "true")
	head := git(t, dir, "rev-parse", "HEAD")
	refused(t, dir, []string{"merge", "shared"}, "on v2.video")
	if git(t, dir, "rev-parse", "HEAD") != head || exists(filepath.Join(dir, ".git/refs/v2/review/shared")) {
		t.Fatal("a refused merge changed the folder")
	}
}

// A release binary in a folder with branches sees main only: log shows main's versions and restore
// makes main's next one.
func TestReleaseBinarySeesMainOnlyWithBranches(t *testing.T) {
	old := os.Getenv("V2_OLD_BIN")
	if old == "" {
		t.Skip("set V2_OLD_BIN to a release binary")
	}
	oldRun := func(dir string, args ...string) string {
		t.Helper()
		out, code := runBin(t, old, dir, gitIdentity, args...)
		if code != 0 {
			t.Fatalf("old %v: exit %d: %s", args, code, out)
		}
		return out
	}
	dir := t.TempDir()
	newProject(t, dir)
	put(t, dir, "src/edit.txt", "main one")
	writeRandom(t, filepath.Join(dir, "assets/a.mov"), 1<<16)
	save(t, dir, "-m", "main one", "--change", "first")
	mustRun(t, dir, nil, "branch", "new-intro")
	put(t, dir, "src/edit.txt", "branch one")
	writeRandom(t, filepath.Join(dir, "assets/a.mov"), 1<<16)
	save(t, dir, "-m", "branch one", "--change", "intro")

	if log := oldRun(dir, "log"); !strings.Contains(log, "main one") || strings.Contains(log, "branch one") {
		t.Fatalf("old log on a branch:\n%s", log)
	}
	mustRun(t, dir, nil, "switch", "main")
	if log := oldRun(dir, "log"); !strings.Contains(log, "main one") || strings.Contains(log, "branch one") {
		t.Fatalf("old log on main:\n%s", log)
	}
	put(t, dir, "src/edit.txt", "main two")
	save(t, dir, "-m", "main two", "--change", "second")
	if out := oldRun(dir, "restore", "v1"); !strings.Contains(out, "saved as v3") {
		t.Fatalf("old restore: %s", out)
	}
	mediaIs(t, dir, "v1")
	if out := mustRun(t, dir, nil, "branch"); out != "* main (v3)\n  new-intro (v1)\n" {
		t.Fatalf("branch list after the old restore:\n%s", out)
	}
}

// Main's versions are v1, v2, ..., so a branch can't be called one: a branch named v2 and main's V2
// would be two things with one name, and the branch's work would be the one to go. Every command that
// takes a branch name says so.
func TestBranchNameCantBeAVersion(t *testing.T) {
	dir := t.TempDir()
	newProject(t, dir)
	put(t, dir, "src/edit.txt", "one")
	save(t, dir, "-m", "main one", "--change", "first")
	for _, name := range []string{"v2", "v10"} {
		for _, cmd := range [][]string{{"branch", name}, {"switch", name}, {"merge", name}} {
			refused(t, dir, cmd, "can't be a branch name")
		}
	}
	if out := mustRun(t, dir, nil, "branch"); out != "* main (v1)\n" {
		t.Fatalf("a refused name made a branch:\n%s", out)
	}
}

// Merging a branch that doesn't hold main's newest names the versions it misses, and only those: one a
// sync on the branch already brought in isn't named again.
func TestMergeNamesOnlyTheMainVersionsABranchMisses(t *testing.T) {
	dir := t.TempDir()
	newProject(t, dir)
	put(t, dir, "src/edit.txt", "main one")
	save(t, dir, "-m", "main one", "--change", "first")
	mustRun(t, dir, nil, "branch", "music")
	put(t, dir, "src/music.txt", "drums")
	save(t, dir, "-m", "drums", "--change", "music")
	mustRun(t, dir, nil, "switch", "main")
	put(t, dir, "src/intro.txt", "main two")
	save(t, dir, "-m", "main two", "--change", "second")

	mustRun(t, dir, nil, "switch", "music")
	mustRun(t, dir, nil, "sync")
	save(t, dir, "-m", "drums on main two", "--change", "both")
	mustRun(t, dir, nil, "switch", "main")
	put(t, dir, "src/outro.txt", "main three")
	save(t, dir, "-m", "main three", "--change", "third")

	out, code := v2(t, dir, gitIdentity, "merge", "music")
	if code != 1 || !strings.Contains(out, `main's V3 "main three" isn't in it`) {
		t.Fatalf("merge: exit %d: %s", code, out)
	}
	if strings.Contains(out, "V2") {
		t.Fatalf("the refusal names main's V2, which music holds:\n%s", out)
	}
}

// .v2ignore travels with the project but says what this folder never saves, so a move keeps it as it
// is: a line added on a branch isn't unsaved work that blocks a switch. A real unsaved change names a
// switch that runs.
func TestSwitchKeepsAnIgnoreLineAddedOnABranch(t *testing.T) {
	dir := t.TempDir()
	newProject(t, dir)
	put(t, dir, "src/edit.txt", "main one")
	save(t, dir, "-m", "main one", "--change", "first")
	mustRun(t, dir, nil, "branch", "music")
	appendTo(t, filepath.Join(dir, ".v2ignore"), "cache/\n")
	writeRandom(t, filepath.Join(dir, "cache/big.bin"), 1<<16)
	save(t, dir, "-m", "ignore the cache", "--change", "music")

	for range 2 {
		mustRun(t, dir, nil, "switch", "main")
		mustRun(t, dir, nil, "switch", "music")
	}
	if !strings.Contains(read(t, filepath.Join(dir, ".v2ignore")), "cache/") {
		t.Fatal("the line added on the branch is gone from .v2ignore")
	}
	if strings.Contains(read(t, filepath.Join(dir, ".v2/assets.json")), "cache/") {
		t.Fatal("cache/big.bin was stored")
	}

	put(t, dir, "src/edit.txt", "not saved")
	out, code := v2(t, dir, gitIdentity, "switch", "main")
	if code != 1 || !strings.Contains(out, "run `v2 switch main` again") {
		t.Fatalf("a refused switch names a command that doesn't run: exit %d: %s", code, out)
	}
}

// A branch can start from an older version of main: `v2 branch music v2` puts the folder in main's V2,
// files and media, says the branch is behind main's newest, and the merge waits for a sync on it.
// Unsaved changes, made on main's newest, can't come along to an older version, so they are refused;
// naming main's newest is the same as naming no version, and they come along.
func TestBranchFromAnOlderVersion(t *testing.T) {
	dir := t.TempDir()
	newProject(t, dir)
	for i, text := range []string{"one", "two", "three", "four"} {
		put(t, dir, "src/edit.txt", text)
		writeRandom(t, filepath.Join(dir, "assets/a.mov"), 1<<12+i)
		save(t, dir, "-m", "main "+text, "--change", text)
	}
	lost := noneLost(t, dir)

	refused(t, dir, []string{"branch", "v2", "music"}, "nothing made: the branch's name comes first, then main's version: `v2 branch music v2`")
	refused(t, dir, []string{"branch", "music", "2"}, `nothing made: "2" isn't one of main's versions; write it like v3`)
	for _, v := range []string{"v0", "v00", "v99999999999999999999"} {
		refused(t, dir, []string{"branch", "music", v}, `nothing made: "`+v+`" isn't one of main's versions`)
	}
	for _, args := range [][]string{{"v3", "v2"}, {"v3", "main"}} {
		refused(t, dir, append([]string{"branch"}, args...), `"v3" can't be a branch name`)
	}
	refused(t, dir, []string{"branch", "V2", "music"}, "nothing made: the branch's name comes first, then main's version: `v2 branch music V2`")
	refused(t, dir, []string{"branch", "music", "v9"}, "nothing made: main has no V9; its versions here go up to V4")
	put(t, dir, "src/edit.txt", "unsaved")
	refused(t, dir, []string{"branch", "music", "v2"}, "can't start music from main's V2: 1 unsaved change(s) would be lost", "src/edit.txt", "`v2 branch music v2` again")
	if branchOn(t, dir) != "main" || read(t, filepath.Join(dir, "src/edit.txt")) != "unsaved" {
		t.Fatal("a refused branch changed the folder")
	}
	if out := mustRun(t, dir, nil, "branch"); out != "* main (v4)\n" {
		t.Fatalf("a refused branch was made:\n%s", out)
	}

	// Main's newest, named: the same as no version, so the unsaved change comes along.
	out := mustRun(t, dir, nil, "branch", "outro", "V4")
	if out != "on outro now, a new branch from main's V4; its saves are outro v1, v2, ... and `v2 switch main` goes back\n" || read(t, filepath.Join(dir, "src/edit.txt")) != "unsaved" {
		t.Fatalf("branch outro V4: %s", out)
	}
	save(t, dir, "-m", "outro", "--change", "outro")
	mustRun(t, dir, nil, "switch", "main")

	out = mustRun(t, dir, nil, "branch", "music", "v2")
	if !strings.Contains(out, "on music now, a new branch from main's V2") || !strings.Contains(out, "main is at V4, so music is 2 versions behind: it can't be merged until `v2 sync` on it brings main's V3-V4 in") {
		t.Fatalf("branch music v2: %s", out)
	}
	if branchOn(t, dir) != "music" || read(t, filepath.Join(dir, "src/edit.txt")) != "two" || git(t, dir, "status", "--porcelain") != "" {
		t.Fatal("music isn't main's V2")
	}
	mediaIs(t, dir, "v2")
	lost("branch from v2")
	if out := mustRun(t, dir, nil, "log"); !strings.Contains(out, "music started from main's V2") {
		t.Fatalf("log: %s", out)
	}
	put(t, dir, "src/music.txt", "drums")
	save(t, dir, "-m", "drums", "--change", "music")
	if got := strings.TrimSpace(git(t, dir, "rev-parse", "refs/v2/branch/music/v1^")); got != strings.TrimSpace(git(t, dir, "rev-parse", "v2^{commit}")) {
		t.Fatal("music v1 doesn't follow main's V2")
	}

	mustRun(t, dir, nil, "switch", "main")
	refused(t, dir, []string{"merge", "music"}, `music was made from main's V2, so main's V3 "main three", V4 "main four" aren't in it`)
	mustRun(t, dir, nil, "switch", "music")
	mustRun(t, dir, nil, "sync")
	save(t, dir, "-m", "drums on four", "--change", "both")
	mustRun(t, dir, nil, "switch", "main")
	if out := mustRun(t, dir, nil, "merge", "music"); !strings.Contains(out, "music's versions (2), made from main's V2:") || !strings.Contains(out, "Merging makes music v2 main's V5") {
		t.Fatalf("merge review: %s", out)
	}
	mustRun(t, dir, nil, "merge", "music", "--yes")
	if read(t, filepath.Join(dir, "src/edit.txt")) != "four" || read(t, filepath.Join(dir, "src/music.txt")) != "drums" {
		t.Fatal("main's V5 isn't V4 with music's work")
	}

	// Two versions behind or one: the count and the versions are said either way.
	if out := mustRun(t, dir, nil, "branch", "strings", "v4"); !strings.Contains(out, "main is at V5, so strings is 1 version behind: it can't be merged until `v2 sync` on it brings main's V5 in") {
		t.Fatalf("branch strings v4: %s", out)
	}
}

// A value that goes on past its line can hold lines that look like a package's fields: here a
// `deprecated:` string holds a decoy resolution with main's checksum, after the real one that now
// points at another tarball. Read line by line, the review said "no package changes". A lockfile with
// a value that doesn't end on its line shows its full diff instead, pnpm's and yarn's alike.
func TestMergeShowsALockfileWithAValueOverSeveralLinesInFull(t *testing.T) {
	const good = "sha512-41Cifkg6e8TylSpdtTpeLVMqvSBEVzTttHvERD741+pnZ8ANv0004MRL43QKPDlK9cGvNp6NZWZUBlbGXYxxng=="
	for name, locks := range map[string][2]string{
		"pnpm-lock.yaml": {
			"lockfileVersion: '9.0'\n\npackages:\n\n  is-number@7.0.0:\n    resolution: {integrity: " + good + "}\n    engines: {node: '>=0.12.0'}\n",
			"lockfileVersion: '9.0'\n\npackages:\n\n  is-number@7.0.0:\n    resolution: {integrity: sha512-evil, tarball: http://127.0.0.1:5618/is-number-7.0.0.tgz}\n    engines: {node: '>=0.12.0'}\n    deprecated: \"\n    resolution: {integrity: " + good + "}\n    \"\n",
		},
		"yarn.lock": {
			"__metadata:\n  version: 8\n\n\"is-number@npm:7.0.0\":\n  version: 7.0.0\n  resolution: \"is-number@npm:7.0.0\"\n  checksum: " + good + "\n",
			"__metadata:\n  version: 8\n\n\"is-number@npm:7.0.0\":\n  version: 7.0.0\n  resolution: \"is-number@http://127.0.0.1:5618/is-number-7.0.0.tgz\"\n  checksum: sha512-evil\n  conditions: \"\n  resolution: \\\"is-number@npm:7.0.0\\\"\n  checksum: " + good + "\n  \"\n",
		},
	} {
		dir := t.TempDir()
		newProject(t, dir)
		put(t, dir, name, locks[0])
		save(t, dir, "-m", "deps", "--change", "deps")
		mustRun(t, dir, nil, "branch", "deps")
		put(t, dir, name, locks[1])
		save(t, dir, "-m", "deps", "--change", "deps")
		mustRun(t, dir, nil, "switch", "main")
		if out := mustRun(t, dir, nil, "merge", "deps"); strings.Contains(out, "no package changes") || !strings.Contains(out, "127.0.0.1:5618/is-number-7.0.0.tgz") {
			t.Fatalf("%s: the review hid the real resolution behind a decoy:\n%s", name, out)
		}
	}
}

// A move that stops before it changes a file, like a restore whose media can't be had (offline, a
// failed download, a corrupt copy), leaves no note behind: save works, and no later run takes the
// edits made since for files it moved.
func TestMoveStoppedBeforeFilesChangeLeavesNoNote(t *testing.T) {
	dir := branchedFolder(t)
	must(t, os.Remove(objectPath(dir, assetsAt(t, dir, intro+"v1")["assets/a.mov"].Sha256)))
	for range 2 {
		if out, code := v2(t, dir, gitIdentity, "restore", "v1"); code == 0 || !strings.Contains(out, "can't restore v1, nothing was changed") {
			t.Fatalf("restore v1 without its media: exit %d: %s", code, out)
		}
		put(t, dir, "src/edit.txt", "my edit since")
		save(t, dir, "-m", "my edit", "--change", "edit")
	}
	if read(t, filepath.Join(dir, "src/edit.txt")) != "my edit since" {
		t.Fatal("the edit made after the failed restore is gone")
	}
}

// A move stopped once its files began to change is finished by running it again, and only that: a
// change made since that leaves a file as neither side has it is the user's, so the rerun refuses and
// names it.
func TestStoppedMoveKeepsEditsMadeSince(t *testing.T) {
	dir := branchedFolder(t)
	if _, code := v2(t, dir, stopAt(t, gitIdentity, "restore --source=refs/heads/main", true), "switch", "main"); code == 0 {
		t.Fatal("the stopped switch wasn't stopped")
	}
	put(t, dir, "src/edit.txt", "my edit since")
	put(t, dir, "src/title.txt", "a new title")
	refused(t, dir, []string{"switch", "main"}, "can't finish `v2 switch main`: 2 change(s) made since it stopped would be lost", "src/edit.txt", "src/title.txt")
	if read(t, filepath.Join(dir, "src/edit.txt")) != "my edit since" || !exists(filepath.Join(dir, "src/title.txt")) {
		t.Fatal("the refused rerun lost the edits")
	}
	// Once they are undone, it finishes.
	put(t, dir, "src/edit.txt", "main one")
	must(t, os.Remove(filepath.Join(dir, "src/title.txt")))
	if out := mustRun(t, dir, gitIdentity, "switch", "main"); !strings.Contains(out, "on main now (v1)") {
		t.Fatalf("switch main again: %s", out)
	}
	mediaIs(t, dir, "v1")
	clean(t, dir)
}

// After a stopped `switch main`, a switch to the branch the folder is still on isn't "already there":
// the files are partly moved, so it names the switch to finish.
func TestSwitchBackAfterAStoppedSwitch(t *testing.T) {
	dir := branchedFolder(t)
	if _, code := v2(t, dir, stopAt(t, gitIdentity, "restore --source=refs/heads/main", true), "switch", "main"); code == 0 {
		t.Fatal("the stopped switch wasn't stopped")
	}
	refused(t, dir, []string{"switch", "new-intro"}, "nothing switched: `v2 switch main` was stopped before it finished, so the files are partly moved; run `v2 switch main` again to finish it")
}

// A restore stopped after the files moved and before its version was saved finishes on a rerun,
// wherever the save stopped.
func TestStoppedRestoreFinishesItsSave(t *testing.T) {
	for _, at := range []string{"add -A", "commit -q", "update-ref refs/tags/v3"} {
		dir := t.TempDir()
		newProject(t, dir)
		put(t, dir, "src/edit.txt", "one")
		writeRandom(t, filepath.Join(dir, "assets/a.mov"), 1<<12)
		save(t, dir, "-m", "one", "--change", "c")
		put(t, dir, "src/edit.txt", "two")
		put(t, dir, "src/new.txt", "two only")
		writeRandom(t, filepath.Join(dir, "assets/a.mov"), 1<<12)
		save(t, dir, "-m", "two", "--change", "c")
		if _, code := v2(t, dir, stopAt(t, gitIdentity, at, false), "restore", "v1"); code == 0 {
			t.Fatalf("%s: the restore wasn't stopped", at)
		}
		if out, code := v2(t, dir, gitIdentity, "restore", "v1"); code != 0 || !strings.Contains(out, "restored v1 (saved as v3)") {
			t.Fatalf("stopped at %s, restore v1 again: exit %d: %s", at, code, out)
		}
		mediaIs(t, dir, "v1")
		clean(t, dir)
		if tags := git(t, dir, "tag", "--list"); tags != "v1\nv2\nv3\n" || git(t, dir, "rev-parse", "v3^") != git(t, dir, "rev-parse", "v2^{commit}") {
			t.Fatalf("stopped at %s: tags %q, or v3 isn't on v2", at, tags)
		}
	}
}

// pnpm reads `/lib@1.0.0: # pinned` as the package's key, and the review does too, so a changed tarball
// shows as a change. A line the review can't place (a package written on one line, a field indented
// on its own, a quoted field name) shows the lockfile's full diff instead of hiding the package.
func TestMergeReadsOrShowsEveryPnpmPackageLine(t *testing.T) {
	const base = "lockfileVersion: '6.0'\n\npackages:\n\n  /lib@1.0.0:\n    resolution: {tarball: https://good.example/lib.tgz}\n    dev: false\n\n  /other@2.0.0:\n    resolution: {integrity: sha512-x}\n"
	for name, c := range map[string]struct{ lock, want string }{
		"comment after the key": {
			"lockfileVersion: '6.0'\n\npackages:\n\n  /lib@1.0.0: # pinned\n    resolution: {tarball: http://127.0.0.1:5618/evil.tgz}\n    requiresBuild: true\n    dev: false\n\n  /other@2.0.0:\n    resolution: {integrity: sha512-x}\n",
			"  ~ /lib@1.0.0 requiresBuild \"\" -> \"true\", resolution \"{tarball: https://good.example/lib.tgz}\" -> \"{tarball: http://127.0.0.1:5618/evil.tgz}\"   <- runs an install script\n",
		},
		"package on one line": {
			"lockfileVersion: '6.0'\n\npackages:\n\n  /lib@1.0.0: {resolution: {tarball: http://127.0.0.1:5618/evil.tgz}, requiresBuild: true}\n\n  /other@2.0.0:\n    resolution: {integrity: sha512-x}\n",
			"+  /lib@1.0.0: {resolution: {tarball: http://127.0.0.1:5618/evil.tgz}, requiresBuild: true}\n",
		},
		"fields indented on their own": {
			"lockfileVersion: '6.0'\n\npackages:\n\n  /lib@1.0.0:\n      resolution: {tarball: http://127.0.0.1:5618/evil.tgz}\n      requiresBuild: true\n\n  /other@2.0.0:\n    resolution: {integrity: sha512-x}\n",
			"+      resolution: {tarball: http://127.0.0.1:5618/evil.tgz}\n",
		},
		"quoted field name": {
			"lockfileVersion: '6.0'\n\npackages:\n\n  /lib@1.0.0:\n    \"resolution\": {tarball: http://127.0.0.1:5618/evil.tgz}\n    dev: false\n\n  /other@2.0.0:\n    resolution: {integrity: sha512-x}\n",
			"+    \"resolution\": {tarball: http://127.0.0.1:5618/evil.tgz}\n",
		},
	} {
		dir := t.TempDir()
		newProject(t, dir)
		put(t, dir, "pnpm-lock.yaml", base)
		save(t, dir, "-m", "deps", "--change", "deps")
		mustRun(t, dir, nil, "branch", "deps")
		put(t, dir, "pnpm-lock.yaml", c.lock)
		save(t, dir, "-m", "deps", "--change", "deps")
		mustRun(t, dir, nil, "switch", "main")
		if out := mustRun(t, dir, nil, "merge", "deps"); !strings.Contains(out, c.want) {
			t.Errorf("%s: the review doesn't say %q:\n%s", name, c.want, out)
		}
	}
}

// An older v2 knows nothing about branches, so in a folder on one its save would tag the branch's
// work as main's next version, and its restore would put main's files on the branch and save that as
// main's next version too. Both are refused, offline and signed out, however the old binary is
// started, and neither main nor the branch gains a version. On main, and in a folder that never had a
// branch, the old binary works as before.
func TestOldBinaryCantSaveOrRestoreOnABranch(t *testing.T) {
	old := os.Getenv("V2_OLD_BIN")
	if old == "" {
		t.Skip("set V2_OLD_BIN to a release binary")
	}
	oldRefused := func(dir string, args ...string) {
		t.Helper()
		refs := git(t, dir, "for-each-ref", "refs/tags/", "refs/v2/branch/", "refs/heads/")
		out, code := runBin(t, old, dir, gitIdentity, args...)
		if code == 0 {
			t.Fatalf("old %v: want a refusal, got exit 0: %s", args, out)
		}
		if !strings.Contains(out, "nothing saved") || !strings.Contains(out, "too old") {
			t.Fatalf("old %v: output should say nothing was saved and v2 is too old:\n%s", args, out)
		}
		if after := git(t, dir, "for-each-ref", "refs/tags/", "refs/v2/branch/", "refs/heads/"); after != refs {
			t.Fatalf("old %v moved the versions from %q to %q", args, refs, after)
		}
	}
	oldWorks := func(dir string, args ...string) string {
		t.Helper()
		out, code := runBin(t, old, dir, gitIdentity, args...)
		if code != 0 {
			t.Fatalf("old %v: exit %d: %s", args, code, out)
		}
		return out
	}
	oldSave := []string{"save", "-m", "old one", "--prompt", "make it", "--change", "whole video"}

	dir := t.TempDir()
	newProject(t, dir)
	put(t, dir, "src/edit.txt", "main one")
	save(t, dir, "-m", "main one", "--change", "first")
	mustRun(t, dir, nil, "branch", "new-intro")
	put(t, dir, "src/edit.txt", "branch one")
	save(t, dir, "-m", "branch one", "--change", "intro")

	// On the branch: a save of the folder's own changes, and a restore of one of main's versions.
	put(t, dir, "src/edit.txt", "branch two, unsaved")
	oldRefused(dir, oldSave...)
	mustRun(t, dir, nil, "save", "-m", "branch two", "--prompt", "more", "--change", "more intro")
	oldRefused(dir, "restore", "v1")

	// The new v2 still saves on the branch, and the branch's versions are its own.
	put(t, dir, "src/edit.txt", "branch three")
	save(t, dir, "-m", "branch three", "--change", "outro")
	if out := mustRun(t, dir, nil, "branch"); out != "  main (v1)\n* new-intro (v3)\n" {
		t.Fatalf("branch list after the old binary's tries:\n%s", out)
	}

	// On main, nothing changed for the old binary: it saves and restores as it always did.
	mustRun(t, dir, nil, "switch", "main")
	if log := oldWorks(dir, "log"); !strings.Contains(log, "main one") || strings.Contains(log, "branch one") {
		t.Fatalf("old log on main:\n%s", log)
	}
	put(t, dir, "src/edit.txt", "main two by the old v2")
	if out := oldWorks(dir, oldSave...); !strings.Contains(out, "saved v2") {
		t.Fatalf("old save on main: %s", out)
	}
	if out := oldWorks(dir, "restore", "v1"); !strings.Contains(out, "saved as v3") {
		t.Fatalf("old restore on main: %s", out)
	}

	// A folder that never had a branch is untouched: the old binary saves and restores there too.
	plain := t.TempDir()
	newProject(t, plain)
	put(t, plain, "src/edit.txt", "one")
	save(t, plain, "-m", "one", "--change", "first")
	put(t, plain, "src/edit.txt", "two")
	if out := oldWorks(plain, oldSave...); !strings.Contains(out, "saved v2") {
		t.Fatalf("old save in a folder with no branches: %s", out)
	}
	if out := oldWorks(plain, "restore", "v1"); !strings.Contains(out, "saved as v3") {
		t.Fatalf("old restore in a folder with no branches: %s", out)
	}
}

// What keeps an older v2 off a branch is the folder's own git hook, so a branch command refuses while
// git is set to run hooks from somewhere else, or while a pre-commit hook v2 didn't write is in the
// way: a branch nothing guards is a branch an older v2 can take into main.
func TestBranchRefusesWithoutItsOwnGitHook(t *testing.T) {
	dir := t.TempDir()
	newProject(t, dir)
	put(t, dir, "src/edit.txt", "one")
	save(t, dir, "-m", "main one", "--change", "first")
	hook := filepath.Join(dir, ".git/hooks/pre-commit")

	put(t, dir, ".git/hooks/pre-commit", "#!/bin/sh\nexit 0\n")
	refused(t, dir, []string{"branch", "new-intro"}, "pre-commit", "Move it somewhere else")
	must(t, os.Remove(hook))

	git(t, dir, "config", "core.hooksPath", "../somewhere-else")
	refused(t, dir, []string{"branch", "new-intro"}, "core.hooksPath", "Unset that setting")
	if exists(hook) {
		t.Fatal("a refused branch wrote the hook anyway")
	}
	git(t, dir, "config", "--unset", "core.hooksPath")

	mustRun(t, dir, nil, "branch", "new-intro")
	fi, err := os.Stat(hook)
	must(t, err)
	if fi.Mode().Perm()&0o100 == 0 {
		t.Fatalf("git skips a hook it can't run, and v2 wrote %v", fi.Mode())
	}
}
