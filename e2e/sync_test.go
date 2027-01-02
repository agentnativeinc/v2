package e2e

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// branchAndMain is sharedVideo with Sam's folder on a new branch, new-intro, made from main's V2.
func branchAndMain(t *testing.T) (*fakeSite, []string, string, []string, string) {
	t.Helper()
	site, alice, owner, sam, dir := sharedVideo(t)
	mustRun(t, dir, sam, "branch", "new-intro")
	return site, alice, owner, sam, dir
}

// When main moves on, sync on a branch brings main's newest in: git combines the code, v2 its records
// and the media, and the combined edit must be rendered again before it saves. The save finishes it,
// the push's merge builds on main's newest, and the owner's sync after the merge lands on it. Sync on
// the closed branch then moves the folder to main.
func TestSyncBringsMainIntoABranch(t *testing.T) {
	site, alice, owner, sam, dir := branchAndMain(t)
	put(t, owner, "src/intro.txt", "the owner's intro")
	ffmpegRender(t, filepath.Join(owner, "out/final.mp4"), "testsrc2=size=320x240")
	music := writeRandom(t, filepath.Join(owner, "assets/generated/music.mp3"), 1<<16)
	save(t, owner, "-m", "new intro", "--change", "0:00-0:04 new intro")
	mustRun(t, owner, alice, "push")

	put(t, dir, "src/ending.txt", "my ending")
	ffmpegRender(t, filepath.Join(dir, "out/final.mp4"), "color=c=red:size=320x240")
	save(t, dir, "-m", "my ending", "--prompt", "end on the product shot", "--change", "0:01-0:02 new ending")
	if out := mustRun(t, dir, sam, "push"); !strings.Contains(out, "main has a newer version on v2.video (V3) that new-intro doesn't hold yet, so it can't be merged: run `v2 sync`") || readyOf(t, site, 1) != nil {
		t.Fatalf("a push behind main sent a merge, or didn't say to sync: %s", out)
	}

	mine := git(t, dir, "rev-parse", "HEAD")
	out := mustRun(t, dir, sam, "sync")
	if !strings.Contains(out, "brought in main's V3. Your changes and theirs are both in the files now.\nrender the video again the way this project renders, then `v2 save` and `v2 push`") {
		t.Fatalf("sync: %s", out)
	}
	if read(t, filepath.Join(dir, "src/intro.txt")) != "the owner's intro" || read(t, filepath.Join(dir, "src/ending.txt")) != "my ending" || read(t, filepath.Join(dir, "assets/generated/music.mp3")) != string(music) {
		t.Fatal("the folder doesn't hold both sides' changes")
	}
	if git(t, dir, "rev-parse", "HEAD") != mine || git(t, dir, "tag", "--list") != "v1\nv2\nv3\n" || git(t, dir, "rev-parse", "main") != git(t, owner, "rev-parse", "v3") {
		t.Fatal("sync made a version or moved HEAD, or main isn't the site's V3")
	}
	if out, code := v2(t, dir, sam, "sync"); code != 1 || !strings.Contains(out, "a sync is under way: once the video is rendered again, run `v2 save` and `v2 push` to finish it") {
		t.Fatalf("sync again: exit %d: %s", code, out)
	}
	refused(t, dir, []string{"save", "-m", "both", "--prompt", "combine", "--change", "both"}, "nothing saved: out/final.mp4 is still a video from before `v2 sync` combined main's changes with yours")
	refused(t, dir, []string{"switch", "main"}, "nothing switched: a sync is under way")

	ffmpegRender(t, filepath.Join(dir, "out/final.mp4"), "color=c=blue:size=320x240")
	if out := save(t, dir, "-m", "my ending on the new intro", "--change", "both"); !strings.Contains(out, "saved new-intro v2 (") {
		t.Fatalf("save after rendering: %s", out)
	}
	ownerV3 := strings.TrimSpace(git(t, owner, "rev-parse", "v3"))
	if parents := strings.Fields(git(t, dir, "rev-list", "--parents", "-n1", "refs/v2/branch/new-intro/v2")); len(parents) != 3 || parents[1] != strings.TrimSpace(mine) || parents[2] != ownerV3 {
		t.Fatalf("new-intro v2's parents are %v; want its v1 and main's V3, %s", parents[1:], ownerV3)
	}
	if git(t, dir, "status", "--porcelain", "--untracked-files=all") != "" {
		t.Fatal("the folder isn't clean after the save")
	}
	if log := mustRun(t, dir, sam, "log"); !strings.Contains(log, "    recipe:   A src/intro.txt\n    assets:   + assets/generated/music.mp3, M out/final.mp4\n") {
		t.Fatalf("log after the sync: %s", log)
	}

	mustRun(t, dir, sam, "push")
	for _, v := range site.branchPushes[len(site.branchPushes)-1]["versions"].([]any) {
		v := v.(map[string]any)
		if want := map[float64]any{1: 2.0, 2: 3.0}[v["n"].(float64)]; v["base"] != want {
			t.Fatalf("v%v holds main's V%v, want V%v", v["n"], v["base"], want)
		}
	}
	merged := mergeOnSite(t, site, "new-intro")
	if out := mustRun(t, owner, alice, "sync"); !strings.Contains(out, "brought in V4 (V4 is new-intro v2, merged on v2.video): this folder is on V4 now") {
		t.Fatalf("the owner's sync: %s", out)
	}
	if parents := strings.Fields(git(t, owner, "rev-list", "--parents", "-n1", "v4")); len(parents) != 2 || parents[0] != merged || parents[1] != ownerV3 {
		t.Fatalf("the merged V4's parents are %v; want only main's V3", parents[1:])
	}
	sameFiles(t, "the owner's folder after the merge", snapshot(t, owner), snapshot(t, dir))
	var info struct {
		Prompts []string `json:"prompts"`
	}
	must(t, json.Unmarshal([]byte(git(t, owner, "show", "v4:.v2/commit.json")), &info))
	if !slices.Equal(info.Prompts, []string{"end on the product shot", "make it"}) {
		t.Fatalf("the merged V4's prompts: %q", info.Prompts)
	}

	// Nothing of Sam's since: sync moves the closed branch's folder to main's newest.
	if out := mustRun(t, dir, sam, "sync"); !strings.Contains(out, "new-intro was merged as V4, so it's closed. For more work, make a new branch: `v2 branch <name>`\non main now (v4)") {
		t.Fatalf("sync on the closed branch: %s", out)
	}
	if git(t, dir, "rev-parse", "HEAD") != git(t, owner, "rev-parse", "v4") || git(t, dir, "status", "--porcelain", "--untracked-files=all") != "" {
		t.Fatal("the folder isn't on main's V4")
	}
	if out := mustRun(t, dir, sam, "branch"); strings.Contains(out, "new-intro") {
		t.Fatalf("the closed branch is still listed: %s", out)
	}
	releaseReadsMain(t, dir, music)
}

// releaseReadsMain checks that a release binary reads main in a folder whose branch combined main's
// V3, which added music, and was merged as V4.
func releaseReadsMain(t *testing.T, dir string, music []byte) {
	t.Helper()
	old := os.Getenv("V2_OLD_BIN")
	if old == "" {
		return
	}
	if out, code := runBin(t, old, dir, gitIdentity, "log"); code != 0 || !strings.Contains(out, "my ending on the new intro") || !strings.Contains(out, "new intro") {
		t.Fatalf("release log: exit %d: %s", code, out)
	}
	if out, code := runBin(t, old, dir, gitIdentity, "restore", "v2"); code != 0 || exists(filepath.Join(dir, "src/intro.txt")) || exists(filepath.Join(dir, "assets/generated/music.mp3")) {
		t.Fatalf("release restore of main's V2: exit %d: %s", code, out)
	}
	if out, code := runBin(t, old, dir, gitIdentity, "restore", "v4"); code != 0 || read(t, filepath.Join(dir, "assets/generated/music.mp3")) != string(music) || read(t, filepath.Join(dir, "src/ending.txt")) != "my ending" {
		t.Fatalf("release restore of the merged V4: exit %d: %s", code, out)
	}
}

// The owner saves main's V3 with only a new render. Sam's branch merges it with nothing to render,
// and must still be able to save that as a version and push it holding V3, so it can be merged.
func TestBranchSavesAndPushesAMergeWithNothingToRender(t *testing.T) {
	site, alice, owner, sam, dir := branchAndMain(t)
	put(t, dir, "src/ending.txt", "my ending")
	save(t, dir, "-m", "my ending", "--prompt", "end on the product shot", "--change", "new ending")
	mustRun(t, dir, sam, "push")
	ffmpegRender(t, filepath.Join(owner, "out/final.mp4"), "testsrc2=size=320x240")
	save(t, owner, "-m", "rendered again", "--change", "sharper render")
	mustRun(t, owner, alice, "push")

	if out := mustRun(t, dir, sam, "sync"); !strings.Contains(out, "nothing to render") || !strings.Contains(out, "`v2 save`") {
		t.Fatalf("sync with nothing to render didn't say to save: %s", out)
	}
	if out := save(t, dir, "-m", "on main's V3", "--change", "main's render"); !strings.Contains(out, "saved new-intro v2") {
		t.Fatalf("save after the sync: %s", out)
	}
	if out := mustRun(t, dir, sam, "push"); strings.Contains(out, "main has a newer version") || readyOf(t, site, 2) == nil {
		t.Fatalf("push after the sync didn't send a merge: %s", out)
	}
	if out := save(t, dir, "-m", "again", "--change", "again"); !strings.Contains(out, "nothing changed since the last save") {
		t.Fatalf("a save with nothing new made a version: %s", out)
	}
}

// A sync on a branch stopped after it wrote main's new version and before main moved: the next sync
// finds nothing newer on v2.video and still moves main there.
func TestStoppedSyncMovesMainOnRerun(t *testing.T) {
	_, alice, owner, sam, dir := branchAndMain(t)
	put(t, owner, "src/intro.txt", "the owner's intro")
	save(t, owner, "-m", "new intro", "--change", "new intro")
	mustRun(t, owner, alice, "push")
	git(t, dir, "fetch", "-q", "--no-tags", owner, "refs/tags/v3:refs/tags/v3")
	mustRun(t, dir, sam, "sync")
	if git(t, dir, "rev-parse", "main") != git(t, owner, "rev-parse", "v3") {
		t.Fatal("main stayed behind main's V3 after the sync was run again")
	}
}

// A branch with no versions yet starts again from main's newest, and its first version builds on it.
func TestSyncMovesABranchWithNoVersions(t *testing.T) {
	site, alice, owner, sam, dir := branchAndMain(t)
	put(t, owner, "src/intro.txt", "the owner's intro")
	save(t, owner, "-m", "new intro", "--change", "0:00-0:04 new intro")
	mustRun(t, owner, alice, "push")

	if out := mustRun(t, dir, sam, "sync"); !strings.Contains(out, "brought in main's V3: new-intro has no versions yet, so it starts from V3 now") {
		t.Fatalf("sync: %s", out)
	}
	sameFiles(t, "the folder after sync", snapshot(t, dir), snapshot(t, owner))
	if out := mustRun(t, dir, sam, "sync"); !strings.Contains(out, "already up to date: new-intro holds main's newest version, V3") {
		t.Fatalf("sync again: %s", out)
	}
	put(t, dir, "src/ending.txt", "my ending")
	if out := save(t, dir, "-m", "my ending", "--change", "new ending"); !strings.Contains(out, "saved new-intro v1 (") {
		t.Fatalf("save: %s", out)
	}
	mustRun(t, dir, sam, "push")
	last := site.branchPushes[len(site.branchPushes)-1]
	if readyOf(t, site, 1) == nil || last["versions"].([]any)[0].(map[string]any)["base"] != 3.0 || last["branch"].(map[string]any)["fork"] != 3.0 {
		t.Fatal("new-intro v1 doesn't start from or hold main's V3, or carries no merge")
	}
}

// Sync stops, and names the files, where it can't combine: lines both sides changed are marked for the
// agent to fix, and save refuses until they are; a media file both changed changes nothing at all.
func TestSyncStopsWhereBothSidesChangedTheSameThing(t *testing.T) {
	site, alice, owner, sam, dir := branchAndMain(t)
	put(t, owner, "src/edit.txt", "the owner's line")
	save(t, owner, "-m", "owner's line", "--change", "new line")
	mustRun(t, owner, alice, "push")
	put(t, dir, "src/edit.txt", "my line")
	save(t, dir, "-m", "my line", "--change", "new line")

	put(t, dir, "src/edit.txt", "unsaved")
	refusedAs(t, dir, sam, []string{"sync"}, "nothing changed: save first (`v2 save ...`), then run `v2 sync` again. Unsaved:\n  M src/edit.txt")
	put(t, dir, "src/edit.txt", "my line")

	out, code := v2(t, dir, sam, "sync")
	if code != 1 || !strings.Contains(out, "brought in main's V3, but both sides changed the same lines of src/edit.txt, and git marked them (<<<<<<< yours, >>>>>>> main's). Fix them") {
		t.Fatalf("sync over a clash: exit %d: %s", code, out)
	}
	if !strings.Contains(read(t, filepath.Join(dir, "src/edit.txt")), "<<<<<<<") {
		t.Fatal("src/edit.txt isn't marked")
	}
	if out, code := v2(t, dir, sam, "sync"); code != 1 || !strings.Contains(out, "a sync is under way: once the lines git marked in src/edit.txt are fixed") {
		t.Fatalf("sync again: exit %d: %s", code, out)
	}
	refused(t, dir, []string{"save", "-m", "both", "--prompt", "combine", "--change", "both"}, "nothing saved: src/edit.txt still has the lines git marked")
	put(t, dir, "src/edit.txt", "the owner's line, then mine")
	ffmpegRender(t, filepath.Join(dir, "out/final.mp4"), "color=c=green:size=320x240")
	if out := save(t, dir, "-m", "both lines", "--change", "both lines"); !strings.Contains(out, "saved new-intro v2") {
		t.Fatalf("save after fixing: %s", out)
	}
	mustRun(t, dir, sam, "push")
	if readyOf(t, site, 2) == nil {
		t.Fatal("new-intro v2 carries no merge")
	}

	// Media both sides changed: nothing in the folder changes.
	_, alice2, owner2, sam2, dir2 := branchAndMain(t)
	writeRandom(t, filepath.Join(owner2, "assets/generated/music.mp3"), 1<<16)
	save(t, owner2, "-m", "owner's music", "--change", "music")
	mustRun(t, owner2, alice2, "push")
	writeRandom(t, filepath.Join(dir2, "assets/generated/music.mp3"), 1<<16)
	save(t, dir2, "-m", "my music", "--change", "music")
	was, files := folderState(t, dir2), snapshot(t, dir2)
	if out, code := v2(t, dir2, sam2, "sync"); code != 1 || !strings.Contains(out, "nothing changed, and nothing was downloaded: assets/generated/music.mp3 changed both in your versions and in main's V3, and v2 can't combine two versions of a media file. To watch both, run `v2 diff` for the versions in this folder, and open the project on v2.video for the ones coming in. Ask the user which to keep, then run `v2 sync --keep mine assets/generated/music.mp3` to keep yours, or `v2 sync --keep theirs assets/generated/music.mp3` to take main's V3's") {
		t.Fatalf("sync over media both changed: exit %d: %s", code, out)
	}
	// Nothing came in: not main's version as a tag, not the branch, not the files.
	if folderState(t, dir2) != was {
		t.Fatal("the refusal changed the folder")
	}
	sameFiles(t, "the folder after the refusal", snapshot(t, dir2), files)

	// The user picks a side, and the sync goes on with it; the combined edit is rendered and saved.
	refusedAs(t, dir2, sam2, []string{"sync", "assets/generated/music.mp3"}, "`v2 sync` takes files only after --keep mine or --keep theirs")
	theirs := read(t, filepath.Join(owner2, "assets/generated/music.mp3"))
	if out := mustRun(t, dir2, sam2, "sync", "--keep", "theirs", "assets/generated/music.mp3"); !strings.Contains(out, "brought in main's V3") {
		t.Fatalf("sync keeping main's music: %s", out)
	}
	if read(t, filepath.Join(dir2, "assets/generated/music.mp3")) != theirs {
		t.Fatal("the music isn't main's")
	}
	ffmpegRender(t, filepath.Join(dir2, "out/final.mp4"), "color=c=green:size=320x240")
	save(t, dir2, "-m", "main's music", "--change", "music")
	mediaIs(t, dir2, intro+"v2")
	mustRun(t, dir2, sam2, "push")

	// Or keeps their own, from a folder below the project's top.
	_, alice3, owner3, sam3, dir3 := branchAndMain(t)
	writeRandom(t, filepath.Join(owner3, "assets/generated/music.mp3"), 1<<16)
	save(t, owner3, "-m", "owner's music", "--change", "music")
	mustRun(t, owner3, alice3, "push")
	mine := writeRandom(t, filepath.Join(dir3, "assets/generated/music.mp3"), 1<<16)
	save(t, dir3, "-m", "my music", "--change", "music")
	v2(t, dir3, sam3, "sync")
	mustRun(t, filepath.Join(dir3, "assets"), sam3, "sync", "--keep", "mine", "generated/music.mp3")
	if read(t, filepath.Join(dir3, "assets/generated/music.mp3")) != string(mine) || !exists(filepath.Join(dir3, ".git/MERGE_HEAD")) {
		t.Fatal("the music isn't this folder's, or main wasn't brought in")
	}
}

// When one side deleted a file and the other changed it, sync says which side did which, and save
// refuses until the file is decided: deleted to drop it, or kept with `v2 sync --keep`.
func TestSyncAsksAboutAFileOneSideDeleted(t *testing.T) {
	for _, mainDeletes := range []bool{true, false} {
		_, alice, owner, sam, dir := branchAndMain(t)
		deleter, changer := owner, dir
		said := "main's versions deleted src/edit.txt, and yours changed it"
		if !mainDeletes {
			deleter, changer = dir, owner
			said = "your versions deleted src/edit.txt, and main's changed it"
		}
		put(t, owner, "src/intro.txt", "the owner's intro")
		must(t, os.Remove(filepath.Join(deleter, "src/edit.txt")))
		put(t, changer, "src/edit.txt", "changed")
		save(t, owner, "-m", "owner's", "--change", "owner's")
		mustRun(t, owner, alice, "push")
		save(t, dir, "-m", "mine", "--change", "mine")

		out, code := v2(t, dir, sam, "sync")
		if code != 1 || !strings.Contains(out, "brought in main's V3, but "+said+". Ask the user whether to keep each file one side deleted, then delete the file to drop it, or run `v2 sync --keep <file>` to keep it as it is now") {
			t.Fatalf("sync: exit %d: %s", code, out)
		}
		if out, code := v2(t, dir, sam, "sync"); code != 1 || !strings.Contains(out, "a sync is under way: once you decide about what's deleted ("+said) {
			t.Fatalf("sync again: exit %d: %s", code, out)
		}
		ffmpegRender(t, filepath.Join(dir, "out/final.mp4"), "color=c=blue:size=320x240")
		refused(t, dir, []string{"save", "-m", "both", "--prompt", "combine", "--change", "both"}, "nothing saved: "+said+". Decide first")
		if out, code := v2(t, dir, sam, "sync", "--keep", "src/intro.txt"); code != 1 || !strings.Contains(out, "src/intro.txt isn't a file in this folder that one side deleted") {
			t.Fatalf("keep of another file: exit %d: %s", code, out)
		}
		if mainDeletes { // kept, named from the folder the command runs in
			if out := mustRun(t, filepath.Join(dir, "src"), sam, "sync", "--keep", "edit.txt"); !strings.Contains(out, "kept src/edit.txt; a sync is under way: once the video is rendered again") {
				t.Fatalf("keep: %s", out)
			}
		} else { // dropped
			must(t, os.Remove(filepath.Join(dir, "src/edit.txt")))
		}
		save(t, dir, "-m", "both", "--change", "both")
		v2ref := "refs/v2/branch/new-intro/v2"
		if got := strings.Contains(git(t, dir, "ls-tree", "-r", "--name-only", v2ref), "src/edit.txt"); got != mainDeletes {
			t.Fatalf("new-intro v2 holds src/edit.txt: %v, want %v", got, mainDeletes)
		}
		if git(t, dir, "show", v2ref+":src/intro.txt") != "the owner's intro" {
			t.Fatal("new-intro v2 lost the owner's intro")
		}
	}
	_, _, _, sam, dir := branchAndMain(t)
	if out, code := v2(t, dir, sam, "sync", "--keep", "src/edit.txt"); code != 1 || !strings.Contains(out, "no sync is under way") {
		t.Fatalf("keep with no sync: exit %d: %s", code, out)
	}
}

// A sync under way can be undone, and restore says so instead of calling main's changes unsaved. One
// stopped after git started merging and before v2 settled its records and the media (here put in that
// state by hand, as a Ctrl-C would leave it) is finished by running sync again, or undone.
func TestSyncStoppedHalfwayIsFinishedOrUndone(t *testing.T) {
	_, alice, owner, sam, dir := branchAndMain(t)
	put(t, owner, "src/intro.txt", "the owner's intro")
	music := writeRandom(t, filepath.Join(owner, "assets/generated/music.mp3"), 1<<16)
	save(t, owner, "-m", "new intro", "--change", "new intro")
	mustRun(t, owner, alice, "push")
	put(t, dir, "src/ending.txt", "my ending")
	ffmpegRender(t, filepath.Join(dir, "out/final.mp4"), "color=c=red:size=320x240")
	save(t, dir, "-m", "my ending", "--change", "new ending")
	files, head := snapshot(t, dir), git(t, dir, "rev-parse", "HEAD")
	backToV1 := func(label string) {
		t.Helper()
		out := mustRun(t, dir, sam, "sync", "--undo")
		if !strings.Contains(out, "undid the sync: this folder is as it was at new-intro v1, before `v2 sync`") {
			t.Fatalf("%s: undo: %s", label, out)
		}
		sameFiles(t, label, snapshot(t, dir), files)
		if git(t, dir, "rev-parse", "HEAD") != head || git(t, dir, "status", "--porcelain", "--untracked-files=all") != "" {
			t.Fatalf("%s: the folder isn't back on new-intro v1", label)
		}
	}

	mustRun(t, dir, sam, "sync")
	ffmpegRender(t, filepath.Join(dir, "out/final.mp4"), "color=c=blue:size=320x240")
	refused(t, dir, []string{"restore", "v1"}, "nothing restored: a sync is under way, and main's changes it brought in aren't saved yet. Finish it (run `v2 sync` to see what's left), or run `v2 sync --undo`")
	undoRefusedThenSetAside(t, dir, sam)
	backToV1("undo after sync")
	if out, code := v2(t, dir, sam, "sync", "--undo"); code != 1 || !strings.Contains(out, "no sync is under way, so there is nothing to undo") {
		t.Fatalf("undo again: exit %d: %s", code, out)
	}

	// Each state a stop leaves, the music half fetched in all of them: while v2 fetched the media, as git
	// began merging (its files are marked, but it doesn't yet say it is merging), and after git merged.
	tmp := filepath.Join(dir, "assets/generated/music.mp3.restore.v2tmp")
	stops := map[string]func(){
		"fetching": func() {},
		"git starting": func() {
			_ = exec.Command("git", "-C", dir, "merge", "-q", "--no-commit", "--no-ff", "refs/tags/v3").Run()
			put(t, dir, ".git/MERGE_HEAD", "")
		},
		"git merged": func() {
			_ = exec.Command("git", "-C", dir, "merge", "-q", "--no-commit", "--no-ff", "refs/tags/v3").Run()
		},
	}
	for _, when := range []string{"fetching", "git starting", "git merged"} {
		stop := func() {
			put(t, dir, ".git/v2-sync", "refs/tags/v3\nbrought in main's V3")
			put(t, dir, "assets/generated/music.mp3.restore.v2tmp", "half")
			stops[when]()
		}
		stop()
		for _, args := range [][]string{{"save", "-m", "x", "--prompt", "x", "--change", "x"}, {"restore", "v1"}} {
			refused(t, dir, args, "`v2 sync` was stopped before it finished; run `v2 sync` again to finish it")
		}
		backToV1("undo after a stop while " + when)
		stop()
		if out := mustRun(t, dir, sam, "sync"); !strings.Contains(out, "brought in main's V3. Your changes and theirs are both in the files now.") {
			t.Fatalf("sync after a stop while %s: %s", when, out)
		}
		if exists(filepath.Join(dir, ".git/v2-sync")) || exists(tmp) || read(t, filepath.Join(dir, "assets/generated/music.mp3")) != string(music) || read(t, filepath.Join(dir, "src/intro.txt")) != "the owner's intro" {
			t.Fatalf("sync didn't finish the one stopped while %s", when)
		}
		if when != "git merged" {
			backToV1("undo after sync finished one stopped while " + when)
		}
	}
	ffmpegRender(t, filepath.Join(dir, "out/final.mp4"), "color=c=blue:size=320x240")
	if out := save(t, dir, "-m", "both", "--change", "both"); !strings.Contains(out, "saved new-intro v2") {
		t.Fatalf("save: %s", out)
	}
	v2ref := "refs/v2/branch/new-intro/v2"
	if !strings.Contains(git(t, dir, "show", v2ref+":.v2/assets.json"), "assets/generated/music.mp3") || git(t, dir, "show", v2ref+":src/ending.txt") != "my ending" {
		t.Fatal("new-intro v2 doesn't hold both sides")
	}
	if git(t, dir, "status", "--porcelain", "--untracked-files=all") != "" {
		t.Fatal("the folder isn't clean after the save")
	}
}

// Two people push one branch. Sam saved his own v2 while Priya pushed hers: his push is refused, and sync
// brings her v2 in and combines it with his, the way the owner's sync combines main's; his next save
// is v3 and carries the prompt of the v2 saved here. Priya's folder then moves to v3.
func TestSyncBringsInNewerVersionsOfTheBranch(t *testing.T) {
	site, _, _, sam, dir := branchAndMain(t)
	put(t, dir, "src/edit.txt", "sam's edit")
	save(t, dir, "-m", "sam's", "--change", "sam's")
	mustRun(t, dir, sam, "push")
	priya := person(t, site, "Priya")
	other := filepath.Join(t.TempDir(), "demo")
	mustRun(t, filepath.Dir(other), priya, "clone", "alice/demo", other)
	mustRun(t, other, priya, "switch", "new-intro")
	put(t, other, "src/intro.txt", "priya's intro")
	save(t, other, "-m", "priya's intro", "--prompt", "a new intro", "--change", "0:00-0:02 intro")
	mustRun(t, other, priya, "push")

	put(t, dir, "src/ending.txt", "sam's ending")
	save(t, dir, "-m", "sam's ending", "--prompt", "end on the logo", "--change", "0:03-0:04 ending")
	refusedAs(t, dir, sam, []string{"push"}, "new-intro has a newer version on v2.video (v2, Priya) that this folder doesn't have. Run `v2 sync`")
	out := mustRun(t, dir, sam, "sync")
	if !strings.Contains(out, "brought in new-intro v2 from v2.video. Your changes and theirs are both in the files now.") || !strings.Contains(out, "new-intro v2 here was saved and never pushed: the changes and prompts are in the files too, and the next save is v3") {
		t.Fatalf("sync: %s", out)
	}
	if read(t, filepath.Join(dir, "src/intro.txt")) != "priya's intro" || read(t, filepath.Join(dir, "src/ending.txt")) != "sam's ending" {
		t.Fatal("the folder doesn't hold both people's changes")
	}
	if git(t, dir, "rev-parse", "refs/v2/branch/new-intro/v2") != git(t, other, "rev-parse", "refs/v2/branch/new-intro/v2") {
		t.Fatal("this folder's new-intro v2 isn't Priya's")
	}
	ffmpegRender(t, filepath.Join(dir, "out/final.mp4"), "color=c=green:size=320x240")
	if out := save(t, dir, "-m", "both", "--change", "both"); !strings.Contains(out, "saved new-intro v3") {
		t.Fatalf("save: %s", out)
	}
	var info struct {
		Prompts []string `json:"prompts"`
	}
	must(t, json.Unmarshal([]byte(git(t, dir, "show", "refs/v2/branch/new-intro/v3:.v2/commit.json")), &info))
	if !slices.Equal(info.Prompts, []string{"end on the logo", "make it"}) {
		t.Fatalf("new-intro v3's prompts: %q", info.Prompts)
	}
	mustRun(t, dir, sam, "push")
	if out := mustRun(t, other, priya, "sync"); !strings.Contains(out, "brought in new-intro v3, by Sam: this folder is on new-intro v3 now") {
		t.Fatalf("Priya's sync: %s", out)
	}
	sameFiles(t, "Priya's folder after sync", snapshot(t, other), snapshot(t, dir))
	if out := mustRun(t, other, priya, "sync"); !strings.Contains(out, "already up to date: new-intro holds main's newest version, V2") {
		t.Fatalf("Priya's second sync: %s", out)
	}

	// Both changed the same line: git marks it, and save waits for it.
	put(t, other, "src/edit.txt", "priya's edit")
	save(t, other, "-m", "priya's edit", "--change", "edit")
	mustRun(t, other, priya, "push")
	put(t, dir, "src/edit.txt", "sam's other edit")
	if out, code := v2(t, dir, sam, "sync"); code != 1 || !strings.Contains(out, "both sides changed the same lines of src/edit.txt, and git marked them (<<<<<<< yours, >>>>>>> v2.video's)") {
		t.Fatalf("sync over a clash: exit %d: %s", code, out)
	}
	refused(t, dir, []string{"save", "-m", "x", "--prompt", "x", "--change", "x"}, "nothing saved: src/edit.txt still has the lines git marked")
}

// Sam saved one more version just as the owner merged his branch: the branch is closed, so push and
// save are refused, and sync moves the folder to main's merged version with that work still in the
// files, for a new branch. A folder behind the branch's newest brings it in first.
func TestSyncOnAClosedBranchKeepsYourWork(t *testing.T) {
	site, alice, owner, sam, dir := branchAndMain(t)
	put(t, dir, "src/edit.txt", "sam's edit")
	save(t, dir, "-m", "sam's", "--change", "sam's")
	mustRun(t, dir, sam, "push")
	put(t, dir, "src/ending.txt", "one more")
	save(t, dir, "-m", "one more", "--change", "one more")
	mergeOnSite(t, site, "new-intro")

	closed := "new-intro was merged into main as V3, so it's closed. Run `v2 sync`"
	refusedAs(t, dir, sam, []string{"push"}, closed)
	put(t, dir, "src/intro.txt", "unsaved intro")
	refusedAs(t, dir, sam, []string{"save", "-m", "x", "--prompt", "x", "--change", "x"}, closed)
	if out := mustRun(t, dir, sam, "sync"); !strings.Contains(out, "new-intro was merged as V3, so it's closed: this folder is on main's V3 now, with your work since in the files, unsaved. Make a new branch for it: `v2 branch <name>`") {
		t.Fatalf("sync on the closed branch: %s", out)
	}
	mustRun(t, owner, alice, "sync")
	if git(t, dir, "rev-parse", "HEAD") != git(t, owner, "rev-parse", "v3") || git(t, dir, "rev-parse", "--abbrev-ref", "HEAD") != "main\n" {
		t.Fatal("the folder isn't on main's V3")
	}
	if read(t, filepath.Join(dir, "src/ending.txt")) != "one more" || read(t, filepath.Join(dir, "src/intro.txt")) != "unsaved intro" || read(t, filepath.Join(dir, "src/edit.txt")) != "sam's edit" {
		t.Fatal("the work since the merged version isn't in the files")
	}
	if out := mustRun(t, dir, sam, "branch"); strings.Contains(out, "new-intro") {
		t.Fatalf("the closed branch is still listed: %s", out)
	}
	mustRun(t, dir, sam, "branch", "more")
	save(t, dir, "-m", "more", "--change", "more")
	mustRun(t, dir, sam, "push")
	if last := site.branchPushes[len(site.branchPushes)-1]; last["branch"].(map[string]any)["fork"] != 3.0 || readyOf(t, site, 1) == nil {
		t.Fatal("the new branch doesn't start from the merged V3, or carries no merge")
	}
	if git(t, dir, "show", "refs/v2/branch/more/v1:src/ending.txt") != "one more" {
		t.Fatal("more v1 doesn't hold the work saved on the closed branch")
	}
}

// A closed branch's folder that is behind it, with work of its own, brings the branch's newest in first;
// that save is allowed though the branch is closed, and the next sync moves the folder to main.
func TestSyncOnAClosedBranchBehindIt(t *testing.T) {
	site, _, _, sam, dir := branchAndMain(t)
	put(t, dir, "src/edit.txt", "sam's edit")
	save(t, dir, "-m", "sam's", "--change", "sam's")
	mustRun(t, dir, sam, "push")
	priya := person(t, site, "Priya")
	other := filepath.Join(t.TempDir(), "demo")
	mustRun(t, filepath.Dir(other), priya, "clone", "alice/demo", other)
	mustRun(t, other, priya, "switch", "new-intro")
	put(t, other, "src/intro.txt", "priya's intro")
	save(t, other, "-m", "priya's intro", "--change", "intro")
	mustRun(t, other, priya, "push")
	mergeOnSite(t, site, "new-intro")

	put(t, dir, "src/ending.txt", "sam's ending")
	out := mustRun(t, dir, sam, "sync")
	if !strings.Contains(out, "brought in new-intro v2 from v2.video. Your changes and theirs are both in the files now.") || !strings.Contains(out, "new-intro was merged as V3, so once this is saved, `v2 sync` again moves this folder to main with your work") {
		t.Fatalf("sync: %s", out)
	}
	ffmpegRender(t, filepath.Join(dir, "out/final.mp4"), "color=c=green:size=320x240")
	if out := mustRun(t, dir, sam, "save", "-m", "both", "--prompt", "both", "--change", "both"); !strings.Contains(out, "saved new-intro v3") {
		t.Fatalf("save during the sync on a closed branch: %s", out)
	}
	if out := mustRun(t, dir, sam, "sync"); !strings.Contains(out, "this folder is on main's V3 now, with your work since in the files, unsaved") {
		t.Fatalf("second sync: %s", out)
	}
	if read(t, filepath.Join(dir, "src/ending.txt")) != "sam's ending" || read(t, filepath.Join(dir, "src/intro.txt")) != "priya's intro" || git(t, dir, "rev-parse", "--abbrev-ref", "HEAD") != "main\n" {
		t.Fatal("the folder isn't on main with both people's work")
	}
}

// The owner's folder brings in V3, merged from new-intro, and V4, the owner's own from another folder:
// sync names only V3 as the branch's, and log says which version V3 came from.
func TestOwnerSyncNamesEachMergedVersion(t *testing.T) {
	_, alice, owner, _, _, _ := mergedVideo(t)
	other := filepath.Join(t.TempDir(), "demo")
	mustRun(t, filepath.Dir(other), alice, "clone", "alice/demo", other)
	put(t, other, "src/outro.txt", "the owner's outro")
	save(t, other, "-m", "outro", "--change", "outro")
	mustRun(t, other, alice, "push")

	if out := mustRun(t, owner, alice, "sync"); !strings.Contains(out, "brought in V3-V4 (V3 is new-intro v2, merged on v2.video): this folder is on V4 now") {
		t.Fatalf("sync: %s", out)
	}
	// A merged version's record names no branch; log says only that it was merged. The clone took V3
	// from the merge's bundle, a whole pack the site can check.
	for _, dir := range []string{owner, other} {
		if log := mustRun(t, dir, alice, "log"); !strings.Contains(log, "my ending, shorter  (merged from a branch's v2)\n") {
			t.Fatalf("log doesn't say V3 was merged:\n%s", log)
		}
	}
}

// A branch merged on v2.video is closed for every folder that has it, not only the one that was on it:
// the sync that brings main's merged version in records that the branch became it, so the branch list,
// switch and a new branch of that name all say so.
func TestSyncOnMainClosesABranchMergedOnTheSite(t *testing.T) {
	site, alice, owner, sam, dir := branchAndMain(t)
	put(t, dir, "src/edit.txt", "sam's edit")
	save(t, dir, "-m", "sam's", "--prompt", "punchier intro", "--change", "sam's")
	mustRun(t, dir, sam, "push")

	// The owner looked at the branch in the folder, went back to main, and merged it on the page.
	mustRun(t, owner, alice, "switch", "new-intro")
	mustRun(t, owner, alice, "switch", "main")
	mergeOnSite(t, site, "new-intro")
	if out := mustRun(t, owner, alice, "sync"); !strings.Contains(out, "brought in V3 (V3 is new-intro v1, merged on v2.video)") {
		t.Fatalf("the owner's sync: %s", out)
	}
	if out := mustRun(t, owner, alice, "branch"); strings.Contains(out, "new-intro") {
		t.Fatalf("the merged branch is still listed:\n%s", out)
	}
	refusedAs(t, owner, alice, []string{"switch", "new-intro"}, "new-intro was merged as main's V3, so it's closed")
	refusedAs(t, owner, alice, []string{"branch", "new-intro"}, "was merged as v3 already")
}

// Refused twice while someone else keeps pushing the branch: each sync drops the version saved here and
// never pushed, and the save that finishes it records that version's prompts with its own. A prompt one
// sync carried isn't carried again by the next.
func TestEverySyncCarriesAPromptOnce(t *testing.T) {
	site, _, _, sam, dir := branchAndMain(t)
	put(t, dir, "src/edit.txt", "sam's edit")
	save(t, dir, "-m", "sam's", "--prompt", "sam-1", "--change", "sam's")
	mustRun(t, dir, sam, "push")
	priya := person(t, site, "Priya")
	other := filepath.Join(t.TempDir(), "demo")
	mustRun(t, filepath.Dir(other), priya, "clone", "alice/demo", other)
	mustRun(t, other, priya, "switch", "new-intro")

	for round, prompt := range []string{"sam-combine-1", "sam-combine-2"} {
		colour := [...]string{"green", "blue"}[round]
		put(t, other, "src/intro.txt", fmt.Sprintf("priya %d", round))
		save(t, other, "-m", "priya's", "--prompt", fmt.Sprintf("priya-%d", round), "--change", "intro")
		mustRun(t, other, priya, "push")
		put(t, dir, "src/ending.txt", fmt.Sprintf("sam %d", round))
		save(t, dir, "-m", "sam's ending", "--prompt", fmt.Sprintf("sam-%d", round), "--change", "ending")
		refusedAs(t, dir, sam, []string{"push"}, "has a newer version on v2.video")
		mustRun(t, dir, sam, "sync")
		ffmpegRender(t, filepath.Join(dir, "out/final.mp4"), "color=c="+colour+":size=320x240")
		save(t, dir, "-m", "both", "--prompt", prompt, "--change", "both")
	}
	if got := mustJSON(t, commitAt(t, dir, intro+"v4")["prompts"]); got != `["sam-0","sam-combine-1","sam-1","sam-combine-2"]` {
		t.Fatalf("new-intro v4's prompts: %s", got)
	}
}

// The owner merged the branch while a version saved here was never pushed: sync moves that work into
// the files on main, so its prompt has no version any more. The save on the next branch records it.
func TestSyncOnAClosedBranchCarriesYourPrompts(t *testing.T) {
	site, _, _, sam, dir := branchAndMain(t)
	put(t, dir, "src/edit.txt", "sam's edit")
	save(t, dir, "-m", "sam's", "--prompt", "punchier intro", "--change", "sam's")
	mustRun(t, dir, sam, "push")
	put(t, dir, "src/ending.txt", "pop ending")
	save(t, dir, "-m", "pop ending", "--prompt", "make the ending pop", "--change", "ending")
	mergeOnSite(t, site, "new-intro")

	mustRun(t, dir, sam, "sync")
	mustRun(t, dir, sam, "branch", "more")
	save(t, dir, "-m", "more", "--prompt", "keep going", "--change", "more")
	if got := mustJSON(t, commitAt(t, dir, "refs/v2/branch/more/v1")["prompts"]); got != `["make the ending pop","keep going"]` {
		t.Fatalf("more v1's prompts: %s", got)
	}
}

// A collaborator can't save on main, so a sync that would combine main's newer version with the
// unsaved work here refuses and says to put that work on a branch, where saving it works. Without the
// refusal the combine could only be undone.
func TestSyncRefusesACollaboratorsUnsavedWorkOnMain(t *testing.T) {
	_, alice, owner, sam, dir := sharedVideo(t)
	put(t, owner, "src/intro.txt", "the owner's intro")
	save(t, owner, "-m", "new intro", "--change", "new intro")
	mustRun(t, owner, alice, "push")

	put(t, dir, "src/ending.txt", "my ending")
	refusedAs(t, dir, sam, []string{"sync"}, "nothing changed:", "only its owner adds to main", "`v2 branch <name>`")
	if git(t, dir, "tag", "--list") != "v1\nv2\n" || read(t, filepath.Join(dir, "src/ending.txt")) != "my ending" {
		t.Fatal("the refused sync brought a version in, or lost the unsaved work")
	}

	mustRun(t, dir, sam, "branch", "mine")
	save(t, dir, "-m", "my ending", "--change", "ending")
	if out := mustRun(t, dir, sam, "sync"); !strings.Contains(out, "brought in main's V3") {
		t.Fatalf("sync on the branch: %s", out)
	}
	ffmpegRender(t, filepath.Join(dir, "out/final.mp4"), "color=c=blue:size=320x240")
	save(t, dir, "-m", "my ending on the new intro", "--change", "both")
	mustRun(t, dir, sam, "push")
}

// Two folders on one video, and one of them only renders again and pushes: the other's sync commits
// the merge at once, with nothing to render, and the work saved there is only in HEAD, with no number.
// The next sync, after one more push, combines that work with the site's newest instead of moving the
// folder onto it.
func TestASecondSyncKeepsWorkTheFirstCommittedAtOnce(t *testing.T) {
	_, alice := cloneSite(t)
	owner, _, _ := pushedProject(t, alice)
	laptop := filepath.Join(t.TempDir(), "laptop")
	mustRun(t, filepath.Dir(laptop), alice, "clone", "alice/demo", laptop)
	put(t, laptop, "src/edit.txt", "the laptop's line")
	save(t, laptop, "-m", "laptop line", "--prompt", "use my line", "--change", "laptop line")
	ffmpegRender(t, filepath.Join(owner, "out/final.mp4"), "color=c=blue:size=320x240")
	save(t, owner, "-m", "sharper", "--prompt", "sharper render", "--change", "sharper")
	mustRun(t, owner, alice, "push")
	if out := mustRun(t, laptop, alice, "sync"); !strings.Contains(out, "nothing to render") {
		t.Fatalf("first sync: %s", out)
	}

	put(t, owner, "src/intro.txt", "the desktop's intro")
	save(t, owner, "-m", "intro", "--prompt", "add an intro", "--change", "intro")
	mustRun(t, owner, alice, "push")
	mustRun(t, laptop, alice, "sync")
	if got := read(t, filepath.Join(laptop, "src/edit.txt")); got != "the laptop's line" || !exists(filepath.Join(laptop, "src/intro.txt")) {
		t.Fatalf("the second sync dropped the laptop's work, or didn't bring in V4: src/edit.txt is %q", got)
	}
	ffmpegRender(t, filepath.Join(laptop, "out/final.mp4"), "color=c=green:size=320x240")
	if out := save(t, laptop, "-m", "both", "--change", "both"); !strings.Contains(out, "saved v5") {
		t.Fatalf("save after the second sync: %s", out)
	}
	if prompts := commitAt(t, laptop, "v5")["prompts"]; !strings.Contains(fmt.Sprint(prompts), "use my line") {
		t.Fatalf("V5 lost the laptop's prompt: %v", prompts)
	}
}

// The same on a branch worked on from two folders: the folder's saved version survives two syncs.
func TestASecondSyncKeepsBranchWorkSavedHere(t *testing.T) {
	_, _, _, sam, dir := branchAndMain(t)
	put(t, dir, "src/ending.txt", "my ending")
	save(t, dir, "-m", "my ending", "--prompt", "end on the product shot", "--change", "new ending")
	mustRun(t, dir, sam, "push")
	two := filepath.Join(t.TempDir(), "demo2")
	mustRun(t, filepath.Dir(two), sam, "clone", "alice/demo", two)
	mustRun(t, two, sam, "switch", "new-intro")

	put(t, dir, "src/ending.txt", "my longer ending")
	save(t, dir, "-m", "longer ending", "--prompt", "make the ending longer", "--change", "longer")
	ffmpegRender(t, filepath.Join(two, "out/final.mp4"), "color=c=blue:size=320x240")
	save(t, two, "-m", "sharper", "--prompt", "sharper", "--change", "sharper")
	mustRun(t, two, sam, "push")
	mustRun(t, dir, sam, "sync")
	put(t, two, "src/credits.txt", "credits")
	save(t, two, "-m", "credits", "--prompt", "add credits", "--change", "credits")
	mustRun(t, two, sam, "push")
	mustRun(t, dir, sam, "sync")
	if got := read(t, filepath.Join(dir, "src/ending.txt")); got != "my longer ending" || !exists(filepath.Join(dir, "src/credits.txt")) {
		t.Fatalf("the second sync dropped this folder's new-intro v2, or didn't bring in v3: src/ending.txt is %q", got)
	}
	ffmpegRender(t, filepath.Join(dir, "out/final.mp4"), "color=c=green:size=320x240")
	save(t, dir, "-m", "both", "--change", "both")
	if prompts := fmt.Sprint(commitAt(t, dir, intro+"v4")["prompts"]); !strings.Contains(prompts, "make the ending longer") {
		t.Fatalf("new-intro v4 lost the prompt of the version saved here: %s", prompts)
	}
}

// twoFolders is a video in two folders: dir on main's V2 with alt v1 pushed, and other on main's V3,
// which adds src/other.txt and assets/b.mov and which dir doesn't have yet.
func twoFolders(t *testing.T) ([]string, string, string) {
	t.Helper()
	_, alice := cloneSite(t)
	dir, _, _ := pushedProject(t, alice)
	other := filepath.Join(t.TempDir(), "other")
	mustRun(t, filepath.Dir(other), alice, "clone", "alice/demo", other)
	mustRun(t, dir, alice, "branch", "alt")
	put(t, dir, "src/alt.txt", "alt")
	save(t, dir, "-m", "alt", "--change", "alt")
	mustRun(t, dir, alice, "push")
	mustRun(t, dir, alice, "switch", "main")
	put(t, other, "src/other.txt", "other")
	writeRandom(t, filepath.Join(other, "assets/b.mov"), 1<<16)
	save(t, other, "-m", "other", "--change", "other")
	mustRun(t, other, alice, "push")
	return alice, dir, other
}

// syncKeepsVersions syncs dir, and fails if a version it had is gone or moved, or its branch went back.
func syncKeepsVersions(t *testing.T, dir string, env []string) {
	t.Helper()
	versions := func() string { return git(t, dir, "for-each-ref", "refs/tags/", "refs/v2/branch/") }
	before, head := versions(), strings.TrimSpace(git(t, dir, "rev-parse", "HEAD"))
	v2(t, dir, env, "sync")
	after := versions()
	for line := range strings.Lines(before) {
		if !strings.Contains(after, line) {
			t.Errorf("sync on %s moved or removed %s", branchOn(t, dir), line)
		}
	}
	if exec.Command("git", "-C", dir, "merge-base", "--is-ancestor", head, "HEAD").Run() != nil {
		t.Errorf("sync moved %s back to %s", branchOn(t, dir), git(t, dir, "log", "-1", "--format=%s"))
	}
}

// A sync on main that combined unsaved work is saved and pushed. The next sync, on a branch with nothing
// unsaved, brings main in, and the branch can then be merged.
func TestSyncOnABranchAfterASavedSyncOnMain(t *testing.T) {
	alice, dir, _ := twoFolders(t)
	put(t, dir, "src/mine.txt", "mine")
	mustRun(t, dir, alice, "sync")
	ffmpegRender(t, filepath.Join(dir, "out/final.mp4"), "color=c=green:size=320x240")
	save(t, dir, "-m", "both", "--change", "both")
	mustRun(t, dir, alice, "push")
	mustRun(t, dir, alice, "switch", "alt")
	syncKeepsVersions(t, dir, alice)
	for _, f := range []string{"src/alt.txt", "src/mine.txt", "src/other.txt", "assets/b.mov"} {
		if !exists(filepath.Join(dir, f)) {
			t.Errorf("alt doesn't have %s after its sync", f)
		}
	}
	ffmpegRender(t, filepath.Join(dir, "out/final.mp4"), "color=c=red:size=320x240")
	save(t, dir, "-m", "alt on V4", "--change", "alt on V4")
	mustRun(t, dir, alice, "push")
	mustRun(t, dir, alice, "propose")
	mustRun(t, dir, alice, "switch", "main")
	mustRun(t, dir, alice, "merge", "alt")
}

// A sync that combined work on one branch, once saved, is never undone by a sync on another: every
// version stays where it was, and so does .gitignore with a line not saved yet. That holds too in a
// folder where a release left the sync's note behind after the save.
func TestASavedSyncIsNotUndoneOnAnotherBranch(t *testing.T) {
	const note = ".git/v2-sync-own"
	for _, c := range []struct {
		name, on, to string
		localV3      bool
		noteLeft     bool
	}{
		{name: "main then alt", on: "main", to: "alt"},
		{name: "main with an unpushed V3 then alt", on: "main", to: "alt", localV3: true},
		{name: "main then alt, note left", on: "main", to: "alt", localV3: true, noteLeft: true},
		{name: "alt then main", on: "alt", to: "main"},
		{name: "alt then main, note left", on: "alt", to: "main", noteLeft: true},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			alice, dir, other := twoFolders(t)
			if c.on == "alt" {
				mustRun(t, other, alice, "switch", "alt")
				put(t, other, "src/other-alt.txt", "other alt")
				save(t, other, "-m", "other alt", "--change", "other alt")
				mustRun(t, other, alice, "push")
				mustRun(t, dir, alice, "switch", "alt")
			}
			put(t, dir, "src/mine.txt", "mine")
			if c.localV3 {
				save(t, dir, "-m", "mine", "--change", "mine")
			}
			mustRun(t, dir, alice, "sync")
			left := read(t, filepath.Join(dir, note))
			ffmpegRender(t, filepath.Join(dir, "out/final.mp4"), "color=c=green:size=320x240")
			save(t, dir, "-m", "both", "--change", "both")
			mustRun(t, dir, alice, "push")
			if exists(filepath.Join(dir, note)) {
				t.Error("the save left the sync's note behind")
			}
			if c.noteLeft {
				put(t, dir, note, left)
			}

			mustRun(t, dir, alice, "switch", c.to)
			put(t, dir, ".gitignore", read(t, filepath.Join(dir, ".gitignore"))+"drafts/\n")
			render := read(t, filepath.Join(dir, "out/final.mp4"))
			syncKeepsVersions(t, dir, alice) // on alt it stops over the unsaved line; on main it combines it with V3
			if read(t, filepath.Join(dir, "out/final.mp4")) != render {
				t.Errorf("sync on %s replaced the video", c.to)
			}
			if got := read(t, filepath.Join(dir, ".gitignore")); !strings.Contains(got, "drafts/\n") {
				t.Fatalf("sync on %s dropped the unsaved line from .gitignore: %q", c.to, got)
			}

			ffmpegRender(t, filepath.Join(dir, "out/final.mp4"), "color=c=red:size=320x240")
			save(t, dir, "-m", "ignore drafts", "--change", "ignore drafts")
			mustRun(t, dir, alice, "sync")
			for file, want := range map[string]bool{"src/other.txt": true, "src/alt.txt": c.to == "alt", "src/mine.txt": c.to == "alt"} {
				if exists(filepath.Join(dir, file)) != want {
					t.Errorf("%s on %s after its sync: %v, want %v", file, c.to, !want, want)
				}
			}

			ffmpegRender(t, filepath.Join(dir, "out/final.mp4"), "color=c=blue:size=320x240")
			save(t, dir, "-m", "on the newest", "--change", "on the newest")
			mustRun(t, dir, alice, "push")
			mediaIs(t, dir, "HEAD")
			if assetsAt(t, dir, "HEAD")["assets/b.mov"] != assetsAt(t, dir, "v3")["assets/b.mov"] {
				t.Errorf("%s doesn't have V3's media", c.to)
			}
			mustRun(t, dir, alice, "switch", c.on)
			syncKeepsVersions(t, dir, alice)
		})
	}
}

// A sync stopped after it committed the unsaved work and before git combined it goes back and starts
// again on its own branch, is left alone on another, and isn't undone once that work is saved.
func TestStoppedSyncIsUndoneOnlyOnItsBranch(t *testing.T) {
	stopped := func(t *testing.T) ([]string, string) {
		t.Helper()
		alice, dir, _ := twoFolders(t)
		put(t, dir, "src/mine.txt", "mine")
		if _, code := v2(t, dir, stopAt(t, alice, "commit -q --allow-empty", true), "sync"); code == 0 || !exists(filepath.Join(dir, ".git/v2-sync-own")) {
			t.Fatal("the sync wasn't stopped after it committed the unsaved work")
		}
		return alice, dir
	}
	t.Run("on its branch", func(t *testing.T) {
		t.Parallel()
		alice, dir, _ := twoFolders(t)
		refs := git(t, dir, "for-each-ref", "refs/heads/", "refs/tags/", "refs/v2/branch/")
		put(t, dir, "src/mine.txt", "mine")
		put(t, dir, ".gitignore", read(t, filepath.Join(dir, ".gitignore"))+"drafts/\n")
		before, status := snapshot(t, dir), git(t, dir, "status", "--porcelain")
		v2(t, dir, stopAt(t, alice, "commit -q --allow-empty", true), "sync")
		mustRun(t, dir, alice, "sync")
		if read(t, filepath.Join(dir, "src/mine.txt")) != "mine" || !exists(filepath.Join(dir, "src/other.txt")) {
			t.Fatal("the sync, run again, lost a side")
		}
		refused(t, dir, []string{"save", "-m", "both", "--prompt", "make it", "--change", "both"}, "render the video again, then save")
		mustRun(t, dir, alice, "sync", "--undo")
		sameFiles(t, "the folder after the undo", snapshot(t, dir), before)
		if got := git(t, dir, "status", "--porcelain"); got != status {
			t.Errorf("unsaved work after the undo: %q, want %q", got, status)
		}
		if got := git(t, dir, "for-each-ref", "refs/heads/", "refs/tags/", "refs/v2/branch/"); got != refs {
			t.Errorf("versions after the undo:\n%swant:\n%s", got, refs)
		}
		mustRun(t, dir, alice, "sync")
		ffmpegRender(t, filepath.Join(dir, "out/final.mp4"), "color=c=green:size=320x240")
		if out := save(t, dir, "-m", "both", "--change", "both"); !strings.Contains(out, "saved v4") {
			t.Errorf("save after the undo and another sync: %s", out)
		}
	})
	t.Run("on another branch", func(t *testing.T) {
		t.Parallel()
		alice, dir := stopped(t)
		mustRun(t, dir, alice, "switch", "alt")
		mustRun(t, dir, alice, "sync")
		git(t, dir, "merge-base", "--is-ancestor", "refs/v2/branch/alt/v1", "HEAD")
		mustRun(t, dir, alice, "sync", "--undo")
		mustRun(t, dir, alice, "switch", "main")
		mustRun(t, dir, alice, "sync")
		if read(t, filepath.Join(dir, "src/mine.txt")) != "mine" || !exists(filepath.Join(dir, "src/other.txt")) {
			t.Fatal("the sync on main, run again, lost a side")
		}
	})
	t.Run("once saved", func(t *testing.T) {
		t.Parallel()
		alice, dir := stopped(t)
		put(t, dir, "src/more.txt", "more")
		save(t, dir, "-m", "offline", "--prompt", "keep this prompt", "--change", "more")
		saved := strings.TrimSpace(git(t, dir, "rev-parse", "HEAD"))
		mustRun(t, dir, alice, "sync")
		git(t, dir, "merge-base", "--is-ancestor", saved, "HEAD")
		ffmpegRender(t, filepath.Join(dir, "out/final.mp4"), "color=c=green:size=320x240")
		save(t, dir, "-m", "both", "--change", "both")
		if prompts := fmt.Sprint(commitAt(t, dir, "v4")["prompts"]); !strings.Contains(prompts, "keep this prompt") {
			t.Fatalf("V4 lost the prompt of the version saved after the stop: %s", prompts)
		}
	})
}

// The owner's sync onto a merged version, stopped after git placed the files and before the media and
// HEAD moved: run again, it finishes the move instead of taking the half-moved files for the owner's
// work and starting a combine. Save refuses in between, and `v2 sync --undo` puts the folder back.
func TestStoppedSyncFinishesItsMoveOnRerun(t *testing.T) {
	_, env, owner, _, _, _ := mergedVideo(t)
	if _, code := v2(t, owner, stopAt(t, env, "restore --source=refs/v2/sync/v3", true), "sync"); code == 0 {
		t.Fatal("the stopped sync wasn't stopped")
	}
	refusedAs(t, owner, env, []string{"save", "-m", "x", "--prompt", "x", "--change", "x"}, "nothing saved: `v2 sync` was stopped before it finished, so the files are partly moved; run `v2 sync` again to finish it")
	if out := mustRun(t, owner, env, "sync"); !strings.Contains(out, "brought in V3") {
		t.Fatalf("sync again: %s", out)
	}
	if git(t, owner, "rev-parse", "HEAD") != git(t, owner, "rev-parse", "v3^{commit}") || exists(filepath.Join(owner, ".git/MERGE_HEAD")) {
		t.Fatal("the rerun didn't land on V3, or started a combine")
	}
	mediaIs(t, owner, "v3")
	clean(t, owner)

	_, env, owner, _, _, _ = mergedVideo(t)
	before := snapshot(t, owner)
	v2(t, owner, stopAt(t, env, "restore --source=refs/v2/sync/v3", true), "sync")
	if out := mustRun(t, owner, env, "sync", "--undo"); !strings.Contains(out, "undid the sync") {
		t.Fatalf("undo: %s", out)
	}
	sameFiles(t, "the folder after undoing the stopped sync", snapshot(t, owner), before)
	clean(t, owner)
	if out := mustRun(t, owner, env, "sync"); !strings.Contains(out, "this folder is on V3 now") {
		t.Fatalf("sync after the undo: %s", out)
	}
}

// A collaborator saves again on a proposed branch, never pushes, and the owner merges: their sync on
// main says the version saved here wasn't merged and leaves the branch open, and a sync on the branch
// moves that work to main, unsaved, for a new branch.
func TestSyncKeepsBranchVersionsTheMergeLeftOut(t *testing.T) {
	_, alice, owner, sam, dir := proposed(t)
	put(t, dir, "src/ending.txt", "my ending, never pushed")
	save(t, dir, "-m", "ending two", "--prompt", "longer ending", "--change", "c")
	mustRun(t, dir, sam, "switch", "main")
	mustRun(t, owner, alice, "merge", "new-intro")
	mustRun(t, owner, alice, "merge", "new-intro", "--yes")
	if out := mustRun(t, dir, sam, "sync"); !strings.Contains(out, "new-intro was merged on v2.video as V3 without new-intro v2, saved here and never pushed. To keep that work, run `v2 switch new-intro` and `v2 sync`") {
		t.Fatalf("sync on main: %s", out)
	}
	// On the branch, the sync does it, so it doesn't also say to run it.
	mustRun(t, dir, sam, "switch", "new-intro")
	if out := mustRun(t, dir, sam, "sync"); !strings.Contains(out, "this folder is on main's V3 now, with your work since in the files, unsaved") || strings.Contains(out, "To keep that work") {
		t.Fatalf("sync on the branch: %s", out)
	}
	if read(t, filepath.Join(dir, "src/ending.txt")) != "my ending, never pushed" {
		t.Fatal("the version saved here is gone")
	}
	mustRun(t, dir, sam, "branch", "longer-ending")
	if out := save(t, dir, "-m", "longer", "--change", "longer"); !strings.Contains(out, "saved longer-ending v1") {
		t.Fatalf("save on the new branch: %s", out)
	}
	if prompts := fmt.Sprint(commitAt(t, dir, "refs/v2/branch/longer-ending/v1")["prompts"]); !strings.Contains(prompts, "longer ending") {
		t.Fatalf("the prompt of the version saved here is lost: %s", prompts)
	}
}

// A branch merged on v2.video keeps its name there: `v2 branch` of that name is refused, from what
// a sync noted or from v2.video, instead of making a branch no save, sync or push could ever go on from.
func TestBranchRefusesTheNameOfABranchMergedOnTheSite(t *testing.T) {
	site, alice, owner, sam, dir := branchAndMain(t)
	put(t, dir, "src/ending.txt", "my ending")
	save(t, dir, "-m", "my ending", "--prompt", "end on the product shot", "--change", "new ending")
	mustRun(t, dir, sam, "push")
	mergeOnSite(t, site, "new-intro")
	other := filepath.Join(t.TempDir(), "demo")
	mustRun(t, filepath.Dir(other), alice, "clone", "alice/demo", other)
	refusedAs(t, other, alice, []string{"branch", "new-intro"}, "nothing made: new-intro was merged on v2.video as main's V3 already; give the new branch another name")
	mustRun(t, owner, alice, "sync")
	refusedAs(t, owner, nil, []string{"branch", "new-intro"}, "nothing made: new-intro was merged as v3 already; give the new branch another name")
}

// A side picked with `v2 sync --keep` answers the conflict the sync stopped over: that file, with that
// version on each side. A new take saved since asks again, and so does the other side's next version
// of the file, instead of the old answer replacing work nobody was asked about.
func TestKeepAnswersOnlyTheConflictItWasFor(t *testing.T) {
	// A sync that stops over media changes nothing, so this checks only the stop.
	stops := func(dir string, env []string, args []string, want string) {
		t.Helper()
		if out, code := v2(t, dir, env, args...); code != 1 || !strings.Contains(out, want) {
			t.Fatalf("%v: exit %d, want %q: %s", args, code, want, out)
		}
	}
	_, alice, owner, sam, dir := branchAndMain(t)
	a, b := "assets/generated/a.mp3", "assets/generated/b.mp3"
	writeRandom(t, filepath.Join(owner, a), 1<<12)
	writeRandom(t, filepath.Join(owner, b), 1<<12)
	save(t, owner, "-m", "main music", "--change", "m")
	mustRun(t, owner, alice, "push")
	writeRandom(t, filepath.Join(dir, a), 1<<12)
	writeRandom(t, filepath.Join(dir, b), 1<<12)
	save(t, dir, "-m", "sam music", "--change", "c")
	stops(dir, sam, []string{"sync"}, a+", "+b+" changed both")
	stops(dir, sam, []string{"sync", "--keep", "theirs", a}, "nothing was downloaded: "+b+" changed both")
	newTake := writeRandom(t, filepath.Join(dir, a), 1<<12)
	save(t, dir, "-m", "new take of a", "--prompt", "redo a", "--change", "c")
	stops(dir, sam, []string{"sync", "--keep", "mine", b}, "nothing was downloaded: "+a+" changed both")
	if read(t, filepath.Join(dir, a)) != string(newTake) {
		t.Fatal("the new take of a was replaced")
	}

	// Sam is told main changed the file too, and the user picks main's. Meanwhile Priya pushes the
	// branch with her own take of it: that is another conflict, so Sam's sync asks again.
	site, alice, owner, sam, dir := sharedVideo(t)
	writeRandom(t, filepath.Join(owner, a), 1<<12)
	save(t, owner, "-m", "music", "--change", "music")
	mustRun(t, owner, alice, "push")
	mustRun(t, dir, sam, "sync")
	mustRun(t, dir, sam, "branch", "new-intro")
	writeRandom(t, filepath.Join(dir, a), 1<<12)
	save(t, dir, "-m", "sam one", "--change", "c")
	mustRun(t, dir, sam, "push")
	writeRandom(t, filepath.Join(owner, a), 1<<12)
	save(t, owner, "-m", "main music", "--change", "music")
	mustRun(t, owner, alice, "push")
	samA := writeRandom(t, filepath.Join(dir, a), 1<<12)
	save(t, dir, "-m", "sam two", "--prompt", "louder music", "--change", "c")
	stops(dir, sam, []string{"sync"}, a+" changed both in your versions and in main's V4")
	priya := person(t, site, "Priya")
	other := filepath.Join(t.TempDir(), "demo")
	mustRun(t, filepath.Dir(other), priya, "clone", "alice/demo", other)
	mustRun(t, other, priya, "switch", "new-intro")
	writeRandom(t, filepath.Join(other, a), 1<<12)
	save(t, other, "-m", "priya", "--prompt", "priya's music", "--change", "c")
	mustRun(t, other, priya, "push")
	stops(dir, sam, []string{"sync", "--keep", "theirs", a}, a+" changed both in your versions and in v2.video's new-intro v2")
	if read(t, filepath.Join(dir, a)) != string(samA) {
		t.Fatal("Sam's music was replaced by Priya's without asking")
	}
}

// `v2 sync --help` shows each use of --keep on a line of its own.
func TestSyncHelpShowsBothUsesOfKeep(t *testing.T) {
	out := mustRun(t, t.TempDir(), nil, "sync", "--help")
	for _, want := range []string{"v2 sync --keep mine <file>...", "v2 sync --keep theirs <file>...", "v2 sync --keep <file>..."} {
		if !strings.Contains(out, want) || strings.Contains(out, "--keep --keep") {
			t.Fatalf("sync --help misses %q, or repeats --keep:\n%s", want, out)
		}
	}
	if strings.Contains(out, "mine|theirs") {
		t.Fatalf("sync --help still runs the two uses of --keep together:\n%s", out)
	}
}

// Every sync says in one line what came in: whose versions they are, what was asked for in them, and
// which files changed. With nothing new it says that in one line instead.
func TestSyncSaysWhatCameIn(t *testing.T) {
	site, alice, owner, sam, dir := branchAndMain(t)
	put(t, dir, "src/edit.txt", "sam's edit")
	save(t, dir, "-m", "sam's", "--prompt", "sam's edit", "--change", "edit")
	mustRun(t, dir, sam, "push")
	priya := person(t, site, "Priya")
	other := filepath.Join(t.TempDir(), "demo")
	mustRun(t, filepath.Dir(other), priya, "clone", "alice/demo", other)
	mustRun(t, other, priya, "switch", "new-intro")
	put(t, other, "src/intro.txt", "priya's intro")
	save(t, other, "-m", "priya's intro", "--prompt", "punch up the intro", "--change", "0:00-0:02 new intro")
	writeRandom(t, filepath.Join(other, "assets/generated/music.mp3"), 1<<12)
	save(t, other, "-m", "priya's music", "--prompt", "add music under it", "--change", "music")
	mustRun(t, other, priya, "push")

	out := mustRun(t, dir, sam, "sync")
	came := "new-intro v2-v3 came in, by Priya: punch up the intro; add music under it. Files changed: A src/intro.txt, + assets/generated/music.mp3"
	if !strings.Contains(out, came) {
		t.Fatalf("sync didn't say what came in:\nwant %q\n%s", came, out)
	}
	if out := mustRun(t, dir, sam, "sync"); !strings.Contains(out, "already up to date: new-intro holds main's newest version, V2") || strings.Contains(out, "came in") {
		t.Fatalf("a sync with nothing new didn't say so in one line: %s", out)
	}

	put(t, owner, "src/outro.txt", "the owner's outro")
	save(t, owner, "-m", "outro", "--prompt", "end on the logo", "--change", "0:08 outro")
	mustRun(t, owner, alice, "push")
	out = mustRun(t, dir, sam, "sync")
	if came := "main's V3 came in: end on the logo. Files changed: A src/outro.txt"; !strings.Contains(out, came) {
		t.Fatalf("sync didn't say what came in from main:\nwant %q\n%s", came, out)
	}
}

// A sync that would have to combine two versions of one media file stops before it changes anything
// and before it downloads a byte of the versions coming in: not the file both sides changed, and not
// main's other new media either. It says how to watch both and the exact `--keep` commands. Run
// again it stops the same way; after `--keep` it goes through and brings main's media in.
func TestSyncStopsOverMediaBeforeDownloadingIt(t *testing.T) {
	_, alice, owner, sam, dir := branchAndMain(t)
	music := writeRandom(t, filepath.Join(owner, "assets/generated/music.mp3"), 1<<16)
	broll := writeRandom(t, filepath.Join(owner, "assets/generated/broll.mp4"), 1<<16)
	put(t, owner, "src/intro.txt", "the owner's intro")
	save(t, owner, "-m", "music and b-roll", "--prompt", "add music and b-roll", "--change", "music")
	mustRun(t, owner, alice, "push")
	writeRandom(t, filepath.Join(dir, "assets/generated/music.mp3"), 1<<16)
	save(t, dir, "-m", "my music", "--prompt", "my own music", "--change", "music")

	was, files := folderState(t, dir), snapshot(t, dir)
	stops := func(args ...string) {
		t.Helper()
		out, code := v2(t, dir, sam, args...)
		want := []string{
			"nothing changed, and nothing was downloaded: assets/generated/music.mp3 changed both in your versions and in main's V3",
			"To watch both, run `v2 diff` for the versions in this folder, and open the project on v2.video for the ones coming in",
			"`v2 sync --keep mine assets/generated/music.mp3`",
			"`v2 sync --keep theirs assets/generated/music.mp3`",
		}
		for _, w := range want {
			if code != 1 || !strings.Contains(out, w) {
				t.Fatalf("%v: exit %d, want %q: %s", args, code, w, out)
			}
		}
		if folderState(t, dir) != was {
			t.Fatalf("%v changed the folder", args)
		}
		sameFiles(t, "the folder after "+strings.Join(args, " "), snapshot(t, dir), files)
		for _, b := range [][]byte{music, broll} {
			if exists(objectPath(dir, sum(b))) {
				t.Fatalf("%v downloaded main's media before it stopped", args)
			}
		}
		for _, name := range []string{"v2-sync", "v2-sync-own", "v2-carry", "v2-move"} {
			if exists(filepath.Join(dir, ".git", name)) {
				t.Fatalf("%v left .git/%s behind", args, name)
			}
		}
		if kept := read(t, filepath.Join(dir, ".git/v2-keep")); strings.Contains(kept, "side") {
			t.Fatalf("%v picked a side by itself: %s", args, kept)
		}
	}
	stops("sync")
	stops("sync")

	if out := mustRun(t, dir, sam, "sync", "--keep", "theirs", "assets/generated/music.mp3"); !strings.Contains(out, "brought in main's V3") {
		t.Fatalf("sync keeping main's music: %s", out)
	}
	if read(t, filepath.Join(dir, "assets/generated/music.mp3")) != string(music) || read(t, filepath.Join(dir, "assets/generated/broll.mp4")) != string(broll) {
		t.Fatal("the sync that went through didn't bring main's media in")
	}
}

// The clash can be between a take not saved yet and the version coming in: a sync combines unsaved
// work too, so it stops over that the same way, before downloading the other side's media.
func TestSyncStopsOverUnsavedMediaBeforeDownloadingIt(t *testing.T) {
	_, alice := cloneSite(t)
	owner, _, _ := pushedProject(t, alice)
	laptop := filepath.Join(t.TempDir(), "laptop")
	mustRun(t, filepath.Dir(laptop), alice, "clone", "alice/demo", laptop)
	music := writeRandom(t, filepath.Join(owner, "assets/generated/music.mp3"), 1<<16)
	broll := writeRandom(t, filepath.Join(owner, "assets/generated/broll.mp4"), 1<<16)
	save(t, owner, "-m", "music and b-roll", "--prompt", "add music and b-roll", "--change", "music")
	mustRun(t, owner, alice, "push")

	// The laptop's own take of the same file, never saved.
	writeRandom(t, filepath.Join(laptop, "assets/generated/music.mp3"), 1<<16)
	was, files := folderState(t, laptop), snapshot(t, laptop)
	out, code := v2(t, laptop, alice, "sync")
	if code != 1 || !strings.Contains(out, "nothing changed, and nothing was downloaded: assets/generated/music.mp3 changed both in your versions and in v2.video's V3") {
		t.Fatalf("sync over a take not saved yet: exit %d: %s", code, out)
	}
	if folderState(t, laptop) != was {
		t.Fatal("the refusal changed the folder")
	}
	sameFiles(t, "the folder after the refusal", snapshot(t, laptop), files)
	for _, b := range [][]byte{music, broll} {
		if exists(objectPath(laptop, sum(b))) {
			t.Fatal("the sync downloaded V3's media before it stopped")
		}
	}
	if out := mustRun(t, laptop, alice, "sync", "--keep", "mine", "assets/generated/music.mp3"); !strings.Contains(out, "brought in V3 from v2.video") {
		t.Fatalf("sync keeping the unsaved take: %s", out)
	}
	if read(t, filepath.Join(laptop, "assets/generated/broll.mp4")) != string(broll) {
		t.Fatal("the sync that went through didn't bring V3's b-roll in")
	}
	if read(t, filepath.Join(laptop, "assets/generated/music.mp3")) == string(music) {
		t.Fatal("the take not saved yet was replaced by main's")
	}
}
