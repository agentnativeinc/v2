package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// secondFolder clones the added person's versions into another folder, as their second agent or
// computer would.
func secondFolder(t *testing.T, env []string) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "demo")
	mustRun(t, filepath.Dir(dir), env, "clone", "alice/demo", dir)
	return dir
}

// Two folders of the same person's versions each save their v2. The second push is refused, and its
// catchup brings in the v2 the other folder pushed and combines it with the one saved here, as the
// owner's catch-up combines the site's versions; the next save is v3 and carries the prompt of the v2
// saved here. The other folder then catches up by moving to v3.
func TestCatchupBringsInYourVersionsFromAnotherFolder(t *testing.T) {
	site, env, _, first := lineAndOwner(t)
	put(t, first, "src/a.txt", "A1")
	save(t, first, "-m", "A1", "--change", "A1")
	mustRun(t, first, env, "push")

	other := secondFolder(t, env)
	put(t, other, "src/b.txt", "B2")
	save(t, other, "-m", "B2", "--prompt", "make B2", "--change", "B2")
	mustRun(t, other, env, "push")

	put(t, first, "src/a.txt", "A2")
	save(t, first, "-m", "A2", "--prompt", "make A2", "--change", "A2")
	if out, code := v2(t, first, env, "push"); code != 1 || !strings.Contains(out, "Run `v2 catchup` to bring it in") {
		t.Fatalf("push of a second v2: exit %d: %s", code, out)
	}
	out := mustRun(t, first, env, "catchup")
	if !strings.Contains(out, "brought in your version 2, pushed from another of your folders. Your changes and theirs are both in the files now.") || !strings.Contains(out, "v2 here was saved and never pushed: the changes and prompts are in the files too, and the next save is v3") {
		t.Fatalf("catchup: %s", out)
	}
	if read(t, filepath.Join(first, "src/a.txt")) != "A2" || read(t, filepath.Join(first, "src/b.txt")) != "B2" {
		t.Fatal("the folder doesn't hold both folders' changes")
	}
	if out, code := v2(t, first, env, "save", "-m", "both", "--prompt", "x", "--change", "both"); code != 1 || !strings.Contains(out, "combined your versions from another folder with yours") {
		t.Fatalf("save before rendering: exit %d: %s", code, out)
	}
	ffmpegRender(t, filepath.Join(first, "out/final.mp4"), "color=c=blue:size=320x240")
	if out := save(t, first, "-m", "both", "--prompt", "keep both", "--change", "both"); !strings.Contains(out, "saved v3 (yours; ") {
		t.Fatalf("save after rendering: %s", out)
	}
	if prompts := git(t, first, "show", "v3:.v2/commit.json"); !strings.Contains(prompts, `"make A2"`) || !strings.Contains(prompts, `"keep both"`) {
		t.Fatalf("v3 lost the prompt of the v2 saved here: %s", prompts)
	}
	if out := mustRun(t, first, env, "push"); !strings.Contains(out, "pushed your version 3:") {
		t.Fatalf("push after the catch-up: %s", out)
	}
	if readyOf(t, site, 3) == nil {
		t.Fatal("v3 carries no merge for the owner")
	}

	if out := mustRun(t, other, env, "catchup"); !strings.Contains(out, "brought in your version 3, pushed from another of your folders: this folder is on v3 now") {
		t.Fatalf("the other folder's catchup: %s", out)
	}
	sameFiles(t, "the other folder after catching up", snapshot(t, other), snapshot(t, first))
}

// Both folders changed the same line: git marks it, as in the owner's catch-up, and save waits for it.
func TestCatchupFromAnotherFolderMarksClashingLines(t *testing.T) {
	_, env, _, first := lineAndOwner(t)
	put(t, first, "src/a.txt", "one")
	save(t, first, "-m", "one", "--change", "one")
	mustRun(t, first, env, "push")
	other := secondFolder(t, env)
	put(t, other, "src/a.txt", "theirs")
	save(t, other, "-m", "theirs", "--change", "theirs")
	mustRun(t, other, env, "push")
	put(t, first, "src/a.txt", "mine")
	save(t, first, "-m", "mine", "--change", "mine")

	if out, code := v2(t, first, env, "catchup"); code != 1 || !strings.Contains(out, "brought in your version 2, pushed from another of your folders, but both sides changed the same lines of src/a.txt, and git marked them") {
		t.Fatalf("catchup: exit %d: %s", code, out)
	}
	if out, code := v2(t, first, env, "save", "-m", "x", "--prompt", "x", "--change", "x"); code != 1 || !strings.Contains(out, "src/a.txt still has the lines git marked") {
		t.Fatalf("save with markers: exit %d: %s", code, out)
	}
	mustRun(t, first, env, "catchup", "--undo")
	if read(t, filepath.Join(first, "src/a.txt")) != "mine" {
		t.Fatal("undo didn't put the folder back")
	}
}

// Someone added to the video clones it, and the owner saves V3 before their first push: catchup moves
// the folder to V3, though the site now offers a line from V3.
func TestCatchupBeforeTheFirstPushAfterTheOwnerMovedOn(t *testing.T) {
	_, env, owner, added := lineAndOwner(t)
	put(t, owner, "src/intro.txt", "the owner's intro")
	save(t, owner, "-m", "new intro", "--change", "0:00-0:04 new intro")
	if out := mustRun(t, owner, env, "push"); !strings.Contains(out, "pushed v3: ") {
		t.Fatalf("the owner's push of one version: %s", out)
	}
	if out := mustRun(t, added, env, "catchup"); !strings.Contains(out, "brought in V3 from alice's versions: your next save builds on it") {
		t.Fatalf("catchup: %s", out)
	}
	if out := mustRun(t, added, env, "catchup"); !strings.Contains(out, "already up to date") {
		t.Fatalf("catchup again: %s", out)
	}
}

// In the folder of someone added to the video, log lists the owner's V1, and restore brings it back.
func TestRestoreTheOwnersVersionInYourFolder(t *testing.T) {
	_, env, owner, added := lineAndOwner(t)
	put(t, added, "src/edit.txt", "mine")
	save(t, added, "-m", "mine", "--change", "mine")
	if out := mustRun(t, added, env, "restore", "V1"); !strings.Contains(out, "restored V1 (saved as v2)") {
		t.Fatalf("restore V1: %s", out)
	}
	if read(t, filepath.Join(added, "src/edit.txt")) != "first" || !exists(filepath.Join(added, "assets/generated/clip.mp4")) {
		t.Fatal("the folder isn't the owner's V1")
	}
	if out, code := v2(t, owner, env, "restore", "V1"); code != 1 || !strings.Contains(out, "no version V1") {
		t.Fatalf("V1 in the owner's own folder: exit %d: %s", code, out)
	}
}

// A clone of someone's versions into a folder that exists suggests the same command, --from and all.
func TestCloneFromSuggestsFromAgain(t *testing.T) {
	_, env, _, added := lineAndOwner(t)
	put(t, added, "src/edit.txt", "mine")
	save(t, added, "-m", "mine", "--change", "mine")
	mustRun(t, added, env, "push")
	where := t.TempDir()
	must(t, os.Mkdir(filepath.Join(where, "demo-alice"), 0o755))
	if out, code := v2(t, where, env, "clone", "alice/demo", "--from", "alice"); code != 1 || !strings.Contains(out, "v2 clone alice/demo --from alice <folder>") {
		t.Fatalf("clone into a folder that exists: exit %d: %s", code, out)
	}
}

// A person restores their version from before a catch-up, so their newest removes a file the owner's
// V3 added: the owner's review says which version added it. Taking an earlier version says how.
func TestTakeReviewNamesWhatARemovedFileCameFrom(t *testing.T) {
	site, env, owner, added := lineAndOwner(t)
	put(t, added, "src/ending.txt", "my ending")
	save(t, added, "-m", "my ending", "--change", "ending")
	put(t, owner, "src/intro.txt", "the owner's intro")
	save(t, owner, "-m", "new intro", "--change", "intro")
	mustRun(t, owner, env, "push")
	mustRun(t, added, env, "catchup")
	ffmpegRender(t, filepath.Join(added, "out/final.mp4"), "color=c=blue:size=320x240")
	save(t, added, "-m", "both", "--change", "both")
	restore(t, added, "v1")
	mustRun(t, added, env, "push")

	site.owner = true
	out := mustRun(t, owner, env, "take", "alice")
	if !strings.Contains(out, "  - src/intro.txt   <- V3 added it; taking this removes it\n") {
		t.Fatalf("the review doesn't name the version that added the removed file:\n%s", out)
	}
	if out, code := v2(t, owner, env, "take", "alice", "v2"); code != 1 || !strings.Contains(out, "only someone's newest version can be taken") || !strings.Contains(out, "To take their v2 instead, Alice restores it in their folder (`v2 restore v2`) and pushes") {
		t.Fatalf("taking an earlier version: exit %d: %s", code, out)
	}
}

// The owner's folder brings in V3, merged from Alice's v2, and V4, the owner's own from another folder:
// catchup names only V3 as Alice's, and log says whose version V3 came from.
func TestOwnerCatchupNamesEachMergedVersion(t *testing.T) {
	site, env, owner, _, _ := mergedVideo(t)
	site.project = siteProject(t, site, true)
	site.project["versions"] = site.ownerVersions()
	other := filepath.Join(t.TempDir(), "demo")
	mustRun(t, filepath.Dir(other), env, "clone", "alice/demo", other)
	put(t, other, "src/outro.txt", "the owner's outro")
	save(t, other, "-m", "outro", "--change", "outro")
	mustRun(t, other, env, "push")

	if out := mustRun(t, owner, env, "catchup"); !strings.Contains(out, "brought in V3-V4 (V3 is Alice's version, merged on v2.video): this folder is on v4 now") {
		t.Fatalf("catchup: %s", out)
	}
	if log := mustRun(t, owner, env, "log"); !strings.Contains(log, "my ending, shorter  (from Alice's v2)\n") {
		t.Fatalf("log doesn't say whose version V3 came from:\n%s", log)
	}
}
