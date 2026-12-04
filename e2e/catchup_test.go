package e2e

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// lineAndOwner is a video whose owner pushed V1 and V2, and the folder of someone added to it after V2.
func lineAndOwner(t *testing.T) (*fakeSite, []string, string, string) {
	t.Helper()
	site, env := cloneSite(t)
	owner, _, _ := pushedProject(t, env)
	added := filepath.Join(t.TempDir(), "demo")
	addedClone(t, site, env, added)
	return site, env, owner, added
}

// When the owner moves on, catchup in the added person's folder brings the owner's version in: git
// combines the code, v2 its records and the media, and the combined edit must be rendered again before
// it saves. The save finishes the combine, and the push's merge then builds on the owner's newest, so
// the owner can merge it.
func TestCatchupCombinesTheOwnersNewVersion(t *testing.T) {
	site, env, owner, added := lineAndOwner(t)
	put(t, owner, "src/intro.txt", "the owner's intro")
	ffmpegRender(t, filepath.Join(owner, "out/final.mp4"), "testsrc2=size=320x240")
	music := writeRandom(t, filepath.Join(owner, "assets/generated/music.mp3"), 1<<16)
	save(t, owner, "-m", "new intro", "--change", "0:00-0:04 new intro")
	mustRun(t, owner, env, "push")

	put(t, added, "src/ending.txt", "my ending")
	ffmpegRender(t, filepath.Join(added, "out/final.mp4"), "color=c=red:size=320x240")
	save(t, added, "-m", "my ending", "--prompt", "end on the product shot", "--change", "0:01-0:02 new ending")
	if out := mustRun(t, added, env, "push"); !strings.Contains(out, "this video has a newer version on v2.video (V3) that yours don't hold yet: run `v2 catchup`") || readyOf(t, site, 1) != nil {
		t.Fatalf("a push behind the owner sent a merge, or didn't say to catch up: %s", out)
	}

	tags, mine := git(t, added, "tag", "--list"), git(t, added, "rev-parse", "HEAD")
	out := mustRun(t, added, env, "catchup")
	if !strings.Contains(out, "brought in V3 from alice's versions. Your changes and theirs are both in the files now.\nrender the video again the way this project renders, then `v2 save` and `v2 push`") {
		t.Fatalf("catchup: %s", out)
	}
	if read(t, filepath.Join(added, "src/intro.txt")) != "the owner's intro" || read(t, filepath.Join(added, "src/ending.txt")) != "my ending" || read(t, filepath.Join(added, "assets/generated/music.mp3")) != string(music) {
		t.Fatal("the folder doesn't hold both sides' changes")
	}
	if git(t, added, "tag", "--list") != tags || git(t, added, "rev-parse", "HEAD") != mine {
		t.Fatal("catchup made a version or moved HEAD; the next save does")
	}
	if out, code := v2(t, added, env, "catchup"); code != 1 || !strings.Contains(out, "a catch-up is under way: once the video is rendered again, run `v2 save` and `v2 push` to finish it") {
		t.Fatalf("catchup again: exit %d: %s", code, out)
	}
	refusal := "nothing saved: out/final.mp4 is still a video from before `v2 catchup` combined the owner's changes with yours"
	if out, code := v2(t, added, env, "save", "-m", "both", "--prompt", "combine", "--change", "both"); code != 1 || !strings.Contains(out, refusal) {
		t.Fatalf("save before rendering: exit %d: %s", code, out)
	}

	ffmpegRender(t, filepath.Join(added, "out/final.mp4"), "color=c=blue:size=320x240")
	if out := save(t, added, "-m", "my ending on the new intro", "--change", "both"); !strings.Contains(out, "saved v2 (yours; ") {
		t.Fatalf("save after rendering: %s", out)
	}
	ownerV3 := strings.TrimSpace(git(t, owner, "rev-parse", "v3"))
	if parents := strings.Fields(git(t, added, "rev-list", "--parents", "-n1", "v2")); len(parents) != 3 || parents[1] != strings.TrimSpace(mine) || parents[2] != ownerV3 {
		t.Fatalf("v2's parents are %v; want the folder's v1 and the owner's V3, %s", parents[1:], ownerV3)
	}
	if git(t, added, "status", "--porcelain", "--untracked-files=all") != "" {
		t.Fatal("the folder isn't clean after the save")
	}
	// The log shows what v4 changed since v3, though it has two parents: the owner's intro came in.
	if log := mustRun(t, added, env, "log"); !strings.Contains(log, "    recipe:   A src/intro.txt\n    assets:   + assets/generated/music.mp3, M out/final.mp4\n") {
		t.Fatalf("log after the catch-up: %s", log)
	}

	mustRun(t, added, env, "push")
	for _, v := range site.pushes[len(site.pushes)-1]["versions"].([]any) {
		v := v.(map[string]any)
		if want := map[float64]any{1: 2.0, 2: 3.0}[v["n"].(float64)]; v["base"] != want {
			t.Fatalf("V%v holds the owner's V%v, want V%v", v["n"], v["base"], want)
		}
	}
	ready := readyOf(t, site, 2)
	if ready == nil {
		t.Fatal("their v2 carries no merge")
	}
	merged := mergeOnSite(t, site)
	if out := mustRun(t, owner, env, "catchup"); !strings.Contains(out, "brought in V4 (Alice's version, merged on v2.video): this folder is on v4 now") {
		t.Fatalf("the owner's catchup: %s", out)
	}
	if parents := strings.Fields(git(t, owner, "rev-list", "--parents", "-n1", "v4")); len(parents) != 2 || parents[0] != merged || parents[1] != ownerV3 {
		t.Fatalf("the merged V4's parents are %v; want only the owner's V3", parents[1:])
	}
	sameFiles(t, "the owner's folder after the merge", snapshot(t, owner), snapshot(t, added))
	var info struct {
		Prompts []string `json:"prompts"`
	}
	must(t, json.Unmarshal([]byte(git(t, owner, "show", "v4:.v2/commit.json")), &info))
	if !slices.Equal(info.Prompts, []string{"end on the product shot", "make it"}) {
		t.Fatalf("the merged V4's prompts: %q", info.Prompts)
	}

	// The owner's merge of the folder's own v2 comes back as a record, not a change.
	site.owner = false
	head := git(t, added, "rev-parse", "HEAD^{tree}")
	if out := mustRun(t, added, env, "catchup"); !strings.Contains(out, "V4 is your v2, merged on v2.video: recorded, nothing to render or save") {
		t.Fatalf("catchup after the merge: %s", out)
	}
	if git(t, added, "rev-parse", "HEAD^{tree}") != head || git(t, added, "status", "--porcelain", "--untracked-files=all") != "" {
		t.Fatal("recording the merge changed the files")
	}
	if out := mustRun(t, added, env, "catchup"); !strings.Contains(out, "already up to date: your versions hold the owner's newest, V4") {
		t.Fatalf("catchup once more: %s", out)
	}

	releaseReadsCombined(t, added, music)
}

// releaseReadsCombined checks that a release binary reads a folder whose v2 combined the owner's V3,
// which added music, with the folder's own v1.
func releaseReadsCombined(t *testing.T, added string, music []byte) {
	t.Helper()
	old := os.Getenv("V2_OLD_BIN")
	if old == "" {
		return
	}
	// A release binary reads the combined folder and brings its versions back.
	if out, code := runBin(t, old, added, gitIdentity, "log"); code != 0 || !strings.Contains(out, "my ending on the new intro") || !strings.Contains(out, "new intro") {
		t.Fatalf("release log: exit %d: %s", code, out)
	}
	if out, code := runBin(t, old, added, gitIdentity, "restore", "v1"); code != 0 || exists(filepath.Join(added, "src/intro.txt")) || exists(filepath.Join(added, "assets/generated/music.mp3")) {
		t.Fatalf("release restore of the folder's v1: exit %d: %s", code, out)
	}
	if out, code := runBin(t, old, added, gitIdentity, "restore", "v2"); code != 0 || read(t, filepath.Join(added, "assets/generated/music.mp3")) != string(music) {
		t.Fatalf("release restore of the combined v2: exit %d: %s", code, out)
	}
}

// After the owner merges the folder's own version and saves on top, catchup records the merge and
// brings in what the owner changed since, with nothing to render: only one side changed files. The next
// push's merge builds on the owner's newest.
func TestCatchupRecordsTheMergeThenBringsTheRest(t *testing.T) {
	site, env, owner, added, _ := mergedVideo(t)
	mustRun(t, owner, env, "catchup")
	put(t, owner, "src/intro.txt", "the owner's intro")
	save(t, owner, "-m", "new intro", "--change", "0:00-0:04 new intro")
	mustRun(t, owner, env, "push")

	site.owner = false
	out := mustRun(t, added, env, "catchup")
	if !strings.Contains(out, "brought in V4 from alice's versions (and V3 is your v2, merged on v2.video): nothing to render or save") {
		t.Fatalf("catchup: %s", out)
	}
	if git(t, added, "rev-parse", "HEAD^{tree}") != git(t, added, "rev-parse", "refs/v2/main/v4^{tree}") || git(t, added, "status", "--porcelain", "--untracked-files=all") != "" {
		t.Fatal("the folder isn't the owner's V4")
	}
	if git(t, added, "tag", "--list") != "v1\nv2\n" {
		t.Fatalf("catchup made a version: %s", git(t, added, "tag", "--list"))
	}

	put(t, added, "src/ending.txt", "my ending on the new intro")
	save(t, added, "-m", "ending again", "--prompt", "one more ending", "--change", "0:01-0:02 ending again")
	mustRun(t, added, env, "push")
	for _, v := range site.pushes[len(site.pushes)-1]["versions"].([]any) {
		v := v.(map[string]any)
		if want := map[float64]any{1: 2.0, 2: 2.0, 3: 4.0}[v["n"].(float64)]; v["base"] != want {
			t.Fatalf("V%v holds the owner's V%v, want V%v", v["n"], v["base"], want)
		}
	}
	if readyOf(t, site, 3) == nil {
		t.Fatal("their v3 carries no merge")
	}
	mergeOnSite(t, site)
	if out := mustRun(t, owner, env, "catchup"); !strings.Contains(out, "this folder is on v5 now") {
		t.Fatalf("the owner's catchup: %s", out)
	}
	sameFiles(t, "the owner's folder after the second merge", snapshot(t, owner), snapshot(t, added))
	var info struct {
		Prompts []string `json:"prompts"`
	}
	must(t, json.Unmarshal([]byte(git(t, owner, "show", "v5:.v2/commit.json")), &info))
	if !slices.Equal(info.Prompts, []string{"one more ending"}) {
		t.Fatalf("the second merge's prompts: %q", info.Prompts)
	}
}

// With no versions of its own, the folder moves to the owner's newest, and its next version builds on it.
func TestCatchupMovesAFolderWithNoVersionsOfItsOwn(t *testing.T) {
	site, env, owner, added := lineAndOwner(t)
	put(t, owner, "src/intro.txt", "the owner's intro")
	save(t, owner, "-m", "new intro", "--change", "0:00-0:04 new intro")
	mustRun(t, owner, env, "push")

	if out := mustRun(t, added, env, "catchup"); !strings.Contains(out, "brought in V3 from alice's versions: your next save builds on it") {
		t.Fatalf("catchup: %s", out)
	}
	sameFiles(t, "the folder after catchup", snapshot(t, added), snapshot(t, owner))
	put(t, added, "src/ending.txt", "my ending")
	if out := save(t, added, "-m", "my ending", "--change", "new ending"); !strings.Contains(out, "saved v1 (yours; ") {
		t.Fatalf("save: %s", out)
	}
	mustRun(t, added, env, "push")
	if readyOf(t, site, 1) == nil || site.pushes[len(site.pushes)-1]["versions"].([]any)[0].(map[string]any)["base"] != 3.0 {
		t.Fatal("their v1 doesn't hold the owner's V3, or carries no merge")
	}
}

// Catchup stops, and names the files, where it can't combine: lines both sides changed are marked for
// the agent to fix, and save refuses until they are; a media file both changed changes nothing at all.
func TestCatchupStopsWhereBothSidesChangedTheSameThing(t *testing.T) {
	site, env, owner, added := lineAndOwner(t)
	put(t, owner, "src/edit.txt", "the owner's line")
	save(t, owner, "-m", "owner's line", "--change", "new line")
	mustRun(t, owner, env, "push")
	put(t, added, "src/edit.txt", "my line")
	save(t, added, "-m", "my line", "--change", "new line")

	put(t, added, "src/edit.txt", "unsaved")
	if out, code := v2(t, added, env, "catchup"); code != 1 || !strings.Contains(out, "nothing changed: save first (`v2 save ...`), then run `v2 catchup` again. Unsaved:\n  M src/edit.txt") {
		t.Fatalf("catchup over unsaved work: exit %d: %s", code, out)
	}
	put(t, added, "src/edit.txt", "my line")

	out, code := v2(t, added, env, "catchup")
	if code != 1 || !strings.Contains(out, "brought in V3 from alice's versions, but both sides changed the same lines of src/edit.txt, and git marked them (<<<<<<< yours, >>>>>>> alice's). Fix them") {
		t.Fatalf("catchup over a clash: exit %d: %s", code, out)
	}
	if !strings.Contains(read(t, filepath.Join(added, "src/edit.txt")), "<<<<<<<") {
		t.Fatal("src/edit.txt isn't marked")
	}
	if out, code := v2(t, added, env, "catchup"); code != 1 || !strings.Contains(out, "a catch-up is under way: once the lines git marked in src/edit.txt are fixed") {
		t.Fatalf("catchup again: exit %d: %s", code, out)
	}
	if out, code := v2(t, added, env, "save", "-m", "both", "--prompt", "combine", "--change", "both"); code != 1 || !strings.Contains(out, "nothing saved: src/edit.txt still has the lines git marked") {
		t.Fatalf("save over the marks: exit %d: %s", code, out)
	}
	put(t, added, "src/edit.txt", "the owner's line, then mine")
	ffmpegRender(t, filepath.Join(added, "out/final.mp4"), "color=c=green:size=320x240")
	if out := save(t, added, "-m", "both lines", "--change", "both lines"); !strings.Contains(out, "saved v2") {
		t.Fatalf("save after fixing: %s", out)
	}
	mustRun(t, added, env, "push")
	if readyOf(t, site, 2) == nil {
		t.Fatal("their v2 carries no merge")
	}

	// Media both sides changed: nothing in the folder changes.
	_, env2, owner2, added2 := lineAndOwner(t)
	writeRandom(t, filepath.Join(owner2, "assets/generated/music.mp3"), 1<<16)
	save(t, owner2, "-m", "owner's music", "--change", "music")
	mustRun(t, owner2, env2, "push")
	writeRandom(t, filepath.Join(added2, "assets/generated/music.mp3"), 1<<16)
	save(t, added2, "-m", "my music", "--change", "music")
	before := []string{git(t, added2, "rev-parse", "HEAD"), git(t, added2, "tag", "--list"), git(t, added2, "status", "--porcelain", "--untracked-files=all")}
	files := snapshot(t, added2)
	if out, code := v2(t, added2, env2, "catchup"); code != 1 || !strings.Contains(out, "nothing changed: assets/generated/music.mp3 changed both in your versions and in alice's V3") {
		t.Fatalf("catchup over media both changed: exit %d: %s", code, out)
	}
	if after := []string{git(t, added2, "rev-parse", "HEAD"), git(t, added2, "tag", "--list"), git(t, added2, "status", "--porcelain", "--untracked-files=all")}; !slices.Equal(after, before) {
		t.Fatalf("the refusal changed the folder: %q, was %q", after, before)
	}
	sameFiles(t, "the folder after the refusal", snapshot(t, added2), files)
}

// When one side deleted a file and the other changed it, catchup says which side did which, and save
// refuses until the file is decided: deleted to drop it, or kept with `v2 catchup --keep`.
func TestCatchupAsksAboutAFileOneSideDeleted(t *testing.T) {
	for _, ownerDeletes := range []bool{true, false} {
		_, env, owner, added := lineAndOwner(t)
		deleter, changer := owner, added
		said := "alice's versions deleted src/edit.txt, and yours changed it"
		if !ownerDeletes {
			deleter, changer = added, owner
			said = "your versions deleted src/edit.txt, and alice's changed it"
		}
		put(t, owner, "src/intro.txt", "the owner's intro")
		must(t, os.Remove(filepath.Join(deleter, "src/edit.txt")))
		put(t, changer, "src/edit.txt", "changed")
		save(t, owner, "-m", "owner's", "--change", "owner's")
		mustRun(t, owner, env, "push")
		save(t, added, "-m", "mine", "--change", "mine")

		out, code := v2(t, added, env, "catchup")
		if code != 1 || !strings.Contains(out, "brought in V3 from alice's versions, but "+said+". Ask the user whether to keep each file one side deleted, then delete the file to drop it, or run `v2 catchup --keep <file>` to keep it as it is now") {
			t.Fatalf("catchup: exit %d: %s", code, out)
		}
		if out, code := v2(t, added, env, "catchup"); code != 1 || !strings.Contains(out, "a catch-up is under way: once you decide about what's deleted ("+said) {
			t.Fatalf("catchup again: exit %d: %s", code, out)
		}
		ffmpegRender(t, filepath.Join(added, "out/final.mp4"), "color=c=blue:size=320x240")
		if out, code := v2(t, added, env, "save", "-m", "both", "--prompt", "combine", "--change", "both"); code != 1 || !strings.Contains(out, "nothing saved: "+strings.ReplaceAll(said, "alice's", "the owner's")+". Decide first") {
			t.Fatalf("save before deciding: exit %d: %s", code, out)
		}
		if out, code := v2(t, added, env, "catchup", "--keep", "src/intro.txt"); code != 1 || !strings.Contains(out, "src/intro.txt isn't a file in this folder that one side deleted") {
			t.Fatalf("keep of another file: exit %d: %s", code, out)
		}

		if ownerDeletes { // kept, named from the folder the command runs in
			if out := mustRun(t, filepath.Join(added, "src"), env, "catchup", "--keep", "edit.txt"); !strings.Contains(out, "kept src/edit.txt; a catch-up is under way: once the video is rendered again") {
				t.Fatalf("keep: %s", out)
			}
		} else { // dropped
			must(t, os.Remove(filepath.Join(added, "src/edit.txt")))
		}
		save(t, added, "-m", "both", "--change", "both")
		if got := strings.Contains(git(t, added, "ls-tree", "-r", "--name-only", "v2"), "src/edit.txt"); got != ownerDeletes {
			t.Fatalf("v2 holds src/edit.txt: %v, want %v", got, ownerDeletes)
		}
		if git(t, added, "show", "v2:src/intro.txt") != "the owner's intro" {
			t.Fatal("v2 lost the owner's intro")
		}
	}
	_, env, _, added := lineAndOwner(t)
	if out, code := v2(t, added, env, "catchup", "--keep", "src/edit.txt"); code != 1 || !strings.Contains(out, "no catch-up is under way") {
		t.Fatalf("keep with no catch-up: exit %d: %s", code, out)
	}
}

// A catch-up under way can be undone, and restore says so instead of calling the owner's changes
// unsaved. One stopped after git started merging and before v2 settled its records and the media (here
// put in that state by hand, as a Ctrl-C would leave it) is finished by running catchup again, or undone.
func TestCatchupStoppedHalfwayIsFinishedOrUndone(t *testing.T) {
	_, env, owner, added := lineAndOwner(t)
	put(t, owner, "src/intro.txt", "the owner's intro")
	music := writeRandom(t, filepath.Join(owner, "assets/generated/music.mp3"), 1<<16)
	save(t, owner, "-m", "new intro", "--change", "new intro")
	mustRun(t, owner, env, "push")
	put(t, added, "src/ending.txt", "my ending")
	ffmpegRender(t, filepath.Join(added, "out/final.mp4"), "color=c=red:size=320x240")
	save(t, added, "-m", "my ending", "--change", "new ending")
	files, head := snapshot(t, added), git(t, added, "rev-parse", "HEAD")
	backToV1 := func(label string) {
		t.Helper()
		out := mustRun(t, added, env, "catchup", "--undo")
		if !strings.Contains(out, "undid the catch-up: this folder is as it was at v1, before `v2 catchup`") {
			t.Fatalf("%s: undo: %s", label, out)
		}
		sameFiles(t, label, snapshot(t, added), files)
		if git(t, added, "rev-parse", "HEAD") != head || git(t, added, "status", "--porcelain", "--untracked-files=all") != "" {
			t.Fatalf("%s: the folder isn't back on v1", label)
		}
	}

	mustRun(t, added, env, "catchup")
	ffmpegRender(t, filepath.Join(added, "out/final.mp4"), "color=c=blue:size=320x240") // a render since is undone too
	for _, v := range []string{"v1"} {
		if out, code := v2(t, added, env, "restore", v); code != 1 || !strings.Contains(out, "nothing restored: a catch-up is under way, and the owner's changes it brought in aren't saved yet. Finish it (run `v2 catchup` to see what's left), or run `v2 catchup --undo`") {
			t.Fatalf("restore %s during the catch-up: exit %d: %s", v, code, out)
		}
	}
	backToV1("undo after catchup")
	if out, code := v2(t, added, env, "catchup", "--undo"); code != 1 || !strings.Contains(out, "no catch-up is under way, so there is nothing to undo") {
		t.Fatalf("undo again: exit %d: %s", code, out)
	}

	// Each state a stop leaves, the music half fetched in all of them: while v2 fetched the media, as git
	// began merging (its files are marked, but it doesn't yet say it is merging), and after git merged.
	tmp := filepath.Join(added, "assets/generated/music.mp3.restore.v2tmp")
	stops := map[string]func(){
		"fetching": func() {},
		"git starting": func() {
			_ = exec.Command("git", "-C", added, "merge", "-q", "--no-commit", "--no-ff", "refs/v2/main/v3").Run()
			put(t, added, ".git/MERGE_HEAD", "")
		},
		"git merged": func() {
			_ = exec.Command("git", "-C", added, "merge", "-q", "--no-commit", "--no-ff", "refs/v2/main/v3").Run()
		},
	}
	for _, when := range []string{"fetching", "git starting", "git merged"} {
		stop := func() {
			put(t, added, ".git/v2-catchup", "refs/v2/main/v3\nbrought in V3 from alice's versions")
			put(t, added, "assets/generated/music.mp3.restore.v2tmp", "half")
			stops[when]()
		}
		stop()
		for _, args := range [][]string{{"save", "-m", "x", "--prompt", "x", "--change", "x"}, {"restore", "v1"}} {
			if out, code := v2(t, added, env, args...); code != 1 || !strings.Contains(out, "`v2 catchup` was stopped before it finished; run `v2 catchup` again to finish it") {
				t.Fatalf("%s after a stop while %s: exit %d: %s", args[0], when, code, out)
			}
		}
		backToV1("undo after a stop while " + when)
		stop()
		if out := mustRun(t, added, env, "catchup"); !strings.Contains(out, "brought in V3 from alice's versions. Your changes and theirs are both in the files now.") {
			t.Fatalf("catchup after a stop while %s: %s", when, out)
		}
		if exists(filepath.Join(added, ".git/v2-catchup")) || exists(tmp) || read(t, filepath.Join(added, "assets/generated/music.mp3")) != string(music) || read(t, filepath.Join(added, "src/intro.txt")) != "the owner's intro" {
			t.Fatalf("catchup didn't finish the one stopped while %s", when)
		}
		if when != "git merged" {
			backToV1("undo after catchup finished one stopped while " + when)
		}
	}
	ffmpegRender(t, filepath.Join(added, "out/final.mp4"), "color=c=blue:size=320x240")
	if out := save(t, added, "-m", "both", "--change", "both"); !strings.Contains(out, "saved v2") {
		t.Fatalf("save: %s", out)
	}
	if !strings.Contains(git(t, added, "show", "v2:.v2/assets.json"), "assets/generated/music.mp3") || git(t, added, "show", "v2:src/ending.txt") != "my ending" {
		t.Fatal("v2 doesn't hold both sides")
	}
	if git(t, added, "status", "--porcelain", "--untracked-files=all") != "" {
		t.Fatal("the folder isn't clean after the save")
	}
}
