package e2e

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// mergeOnSite merges the line's newest version on the fake site the way the owner's take does, and
// has cli:clone answer as it answers the owner. It returns the merged commit.
func mergeOnSite(t *testing.T, site *fakeSite) string {
	t.Helper()
	_, line := site.lineVersions()
	if _, refusal := site.merge("alice", lastOf(line)["n"].(float64)); refusal != "" {
		t.Fatal(refusal)
	}
	site.owner = true
	return site.head()["commit"].(string)
}

// mergedVideo is a video whose owner pushed V1 and V2, and whose collaborator pushed two versions of
// their own that the owner merged on the site as V3. It returns the site, the env, the owner's folder,
// the collaborator's, and V3's commit.
func mergedVideo(t *testing.T) (*fakeSite, []string, string, string, string) {
	t.Helper()
	site, env := cloneSite(t)
	owner, _, _ := pushedProject(t, env)
	added := filepath.Join(t.TempDir(), "demo")
	addedClone(t, site, env, added)
	put(t, added, "src/edit.txt", "mine")
	put(t, added, "scripts/render.sh", "#!/bin/sh\necho render\n")
	must(t, os.Chmod(filepath.Join(added, "scripts/render.sh"), 0o755))
	save(t, added, "-m", "my ending", "--prompt", "end on the product shot", "--change", "0:01-0:02 new ending")
	put(t, added, "src/edit.txt", "mine, shorter")
	ffmpegRender(t, filepath.Join(added, "out/final.mp4"), "testsrc2=size=320x240")
	writeRandom(t, filepath.Join(added, "assets/generated/outro.mp3"), 1<<16)
	save(t, added, "-m", "my ending, shorter", "--prompt", "cut two seconds", "--change", "shorter ending")
	mustRun(t, added, env, "push")
	return site, env, owner, added, mergeOnSite(t, site)
}

// After the owner merges a collaborator's version on the site, the owner's folder is one version
// behind. Save, restore and push refuse and say to catch up; catchup brings the merged version in
// exactly, and the owner goes on from it.
func TestOwnerCatchesUpWithAMergedVersion(t *testing.T) {
	site, env, owner, added, merged := mergedVideo(t)
	before, pushes := folderState(t, owner), len(site.pushes)
	for _, args := range [][]string{{"save", "-m", "tighter intro", "--prompt", "make it tighter", "--change", "0:00-0:04 tighter intro"}, {"restore", "v1"}, {"push"}} {
		out, code := v2(t, owner, env, args...)
		if code != 1 || !strings.Contains(out, "this video has a newer version on v2.video (V3) that this folder doesn't have. Run `v2 catchup` to bring it in, then `v2 "+args[0]) {
			t.Fatalf("%s in a folder behind the site: exit %d: %s", args[0], code, out)
		}
	}
	if folderState(t, owner) != before || len(site.pushes) != pushes {
		t.Fatal("a refusal changed the folder or pushed")
	}

	if out := mustRun(t, owner, env, "catchup"); !strings.Contains(out, "brought in V3 (Alice's version, merged on v2.video): this folder is on v3 now") {
		t.Fatalf("catchup: %s", out)
	}
	if git(t, owner, "tag", "--list") != "v1\nv2\nv3\n" || strings.TrimSpace(git(t, owner, "rev-parse", "v3")) != merged || git(t, owner, "rev-parse", "HEAD") != git(t, owner, "rev-parse", "v3") {
		t.Fatalf("tags %q, v3 %s, HEAD %s; want v3 = HEAD = %s", git(t, owner, "tag", "--list"), git(t, owner, "rev-parse", "v3"), git(t, owner, "rev-parse", "HEAD"), merged)
	}
	if status, refs := git(t, owner, "status", "--porcelain", "--untracked-files=all"), git(t, owner, "for-each-ref", "refs/v2"); status != "" || refs != "" {
		t.Fatalf("after catchup: status %q, leftover refs %q", status, refs)
	}
	sameFiles(t, "the owner's folder after catchup", snapshot(t, owner), snapshot(t, added))
	if fi, err := os.Stat(filepath.Join(owner, "scripts/render.sh")); err != nil || fi.Mode()&0o111 == 0 {
		t.Fatalf("scripts/render.sh lost its executable bit: %v", err)
	}
	if log := mustRun(t, owner, env, "log"); !strings.Contains(log, "my ending, shorter") || !strings.Contains(log, `"end on the product shot" ; "cut two seconds"`) {
		t.Fatalf("log after catchup:\n%s", log)
	}
	if out := mustRun(t, owner, env, "catchup"); !strings.Contains(out, "already up to date: v3 is the newest version on v2.video") {
		t.Fatalf("second catchup: %s", out)
	}

	put(t, owner, "src/edit.txt", "the owner's intro")
	if out := mustRun(t, owner, env, "save", "-m", "tighter intro", "--prompt", "make it tighter", "--change", "0:00-0:04 tighter intro"); !strings.Contains(out, "saved v4") {
		t.Fatalf("save after catchup: %s", out)
	}
	mustRun(t, owner, env, "push")
	if git(t, owner, "rev-parse", "v4^") != merged+"\n" || readyOf(t, site, 3) != nil {
		t.Fatal("v4 isn't on the merged V3, or the owner's push sent a merged version")
	}
	mustRun(t, added, env, "save", "-m", "music up", "--prompt", "bring the music up", "--change", "music up")

	old := os.Getenv("V2_OLD_BIN")
	if old == "" {
		return
	}
	// A release binary reads the folder, and clones the video with the merged version.
	withoutAgents := func(files map[string]string) map[string]string {
		files = maps.Clone(files)
		delete(files, "AGENTS.md")
		return files
	}
	if out, code := runBin(t, old, owner, env, "restore", "v3"); code != 0 {
		t.Fatalf("release restore v3: exit %d: %s", code, out)
	}
	sameFiles(t, "the release's restore of v3", withoutAgents(snapshot(t, owner)), withoutAgents(snapshot(t, added)))
	clone := filepath.Join(t.TempDir(), "demo")
	if out, code := runBin(t, old, filepath.Dir(clone), env, "clone", "alice/demo", clone); code != 0 {
		t.Fatalf("release clone: exit %d: %s", code, out)
	}
	if strings.TrimSpace(git(t, clone, "rev-parse", "v3")) != merged {
		t.Fatal("the release's clone has another v3")
	}
	if read(t, filepath.Join(clone, "src/edit.txt")) != "the owner's intro" || git(t, clone, "rev-parse", "v4^") != merged+"\n" {
		t.Fatal("the release's clone isn't on the owner's V4, made on the merged V3")
	}
}

// The owner saved versions here that never reached the site (offline, or with a v2 that didn't ask),
// then merged someone's version on the site. Push refuses before sending any file, and catchup puts
// the versions saved here on top of the merged one: the next save is the version after it.
func TestOwnerCatchesUpUnderVersionsNeverPushed(t *testing.T) {
	site, env, owner, added, merged := mergedVideo(t)
	put(t, owner, "src/intro.txt", "offline intro")
	save(t, owner, "-m", "offline intro", "--prompt", "new intro", "--change", "0:00-0:04 offline intro") // signed out, as offline: no check
	put(t, owner, "src/intro.txt", "offline intro, shorter")
	save(t, owner, "-m", "shorter", "--prompt", "shorter", "--change", "0:00-0:03 shorter")
	mine := strings.TrimSpace(git(t, owner, "rev-parse", "HEAD"))

	before, pushes, asked := folderState(t, owner), len(site.pushes), len(site.argsOf["cli:missingBlobs"])
	if out, code := v2(t, owner, env, "push"); code != 1 || !strings.Contains(out, "this video has a newer version on v2.video (V3) that this folder doesn't have. Run `v2 catchup`") {
		t.Fatalf("push with a v3 the site doesn't have: exit %d: %s", code, out)
	}
	if folderState(t, owner) != before || len(site.pushes) != pushes || len(site.argsOf["cli:missingBlobs"]) != asked {
		t.Fatal("a refused push changed the folder or got as far as the files")
	}
	if out, code := v2(t, owner, env, "take", "alice"); code != 1 || !strings.Contains(out, "this video has a newer version on v2.video (V3) that this folder doesn't have. Run `v2 catchup` first") {
		t.Fatalf("take with a v3 the site doesn't have: exit %d: %s", code, out)
	}

	out := mustRun(t, owner, env, "catchup")
	if !strings.Contains(out, "brought in V3 from v2.video's versions. Your changes and theirs are both in the files now.") || !strings.Contains(out, "v3-v4 here were saved and never pushed: the changes and prompts are in the files too, and the next save is v4") {
		t.Fatalf("catchup: %s", out)
	}
	if git(t, owner, "tag", "--list") != "v1\nv2\nv3\n" || strings.TrimSpace(git(t, owner, "rev-parse", "v3")) != merged || strings.TrimSpace(git(t, owner, "rev-parse", "HEAD")) != mine {
		t.Fatal("after catchup the tags aren't the site's, or HEAD moved")
	}
	if read(t, filepath.Join(owner, "src/intro.txt")) != "offline intro, shorter" || read(t, filepath.Join(owner, "src/edit.txt")) != "mine, shorter" || read(t, filepath.Join(owner, "assets/generated/outro.mp3")) != read(t, filepath.Join(added, "assets/generated/outro.mp3")) {
		t.Fatal("the folder doesn't hold both sides' changes")
	}
	if out, code := v2(t, owner, env, "save", "-m", "both", "--prompt", "combine", "--change", "both"); code != 1 || !strings.Contains(out, "render the video again, then save") {
		t.Fatalf("save before rendering: exit %d: %s", code, out)
	}
	ffmpegRender(t, filepath.Join(owner, "out/final.mp4"), "color=c=green:size=320x240")
	if out := mustRun(t, owner, env, "save", "-m", "offline intro on the new ending", "--prompt", "combine", "--change", "both"); !strings.Contains(out, "saved v4") {
		t.Fatalf("save after rendering: %s", out)
	}
	if parents := strings.Fields(git(t, owner, "rev-list", "--parents", "-n1", "v4")); len(parents) != 3 || parents[1] != mine || parents[2] != merged {
		t.Fatalf("v4's parents are %v; want the folder's work %s and the merged V3 %s", parents[1:], mine, merged)
	}
	if log := mustRun(t, owner, env, "log"); !strings.Contains(log, `"new intro" ; "shorter" ; "combine"`) {
		t.Fatalf("v4 doesn't keep the prompts of the versions it combined:\n%s", log)
	}
	mustRun(t, owner, env, "push")
	if out := mustRun(t, owner, env, "catchup"); !strings.Contains(out, "already up to date: v4 is the newest version on v2.video") {
		t.Fatalf("catchup after the push: %s", out)
	}
	releaseClones(t, env, merged, map[string]string{"src/intro.txt": "offline intro, shorter", "src/edit.txt": "mine, shorter"})
}

// The owner edited and rendered again, unsaved, when a merge landed on the site. Catchup combines that
// work with the merged version, and the next save needs a render of the combined edit.
func TestOwnerCatchesUpUnderUnsavedWork(t *testing.T) {
	_, env, owner, _, merged := mergedVideo(t)
	put(t, owner, "src/intro.txt", "unsaved intro")
	ffmpegRender(t, filepath.Join(owner, "out/final.mp4"), "color=c=yellow:size=320x240")
	mine := read(t, filepath.Join(owner, "out/final.mp4"))
	if out, code := v2(t, owner, env, "save", "-m", "intro", "--prompt", "new intro", "--change", "intro"); code != 1 || !strings.Contains(out, "Run `v2 catchup`") {
		t.Fatalf("save behind the site: exit %d: %s", code, out)
	}

	if out := mustRun(t, owner, env, "catchup"); !strings.Contains(out, "brought in V3 from v2.video's versions. Your changes and theirs are both in the files now.") {
		t.Fatalf("catchup: %s", out)
	}
	if git(t, owner, "tag", "--list") != "v1\nv2\nv3\n" || strings.TrimSpace(git(t, owner, "rev-parse", "v3")) != merged {
		t.Fatal("after catchup the tags aren't the site's")
	}
	if read(t, filepath.Join(owner, "src/intro.txt")) != "unsaved intro" || read(t, filepath.Join(owner, "src/edit.txt")) != "mine, shorter" || read(t, filepath.Join(owner, "out/final.mp4")) != mine {
		t.Fatal("catchup lost the unsaved work, or didn't bring in the merged edit")
	}
	if log := mustRun(t, owner, env, "log"); strings.Contains(log, "unsaved work") {
		t.Fatalf("the unsaved work shows as a version:\n%s", log)
	}
	if out, code := v2(t, owner, env, "save", "-m", "both", "--prompt", "combine", "--change", "both"); code != 1 || !strings.Contains(out, "render the video again, then save") {
		t.Fatalf("save with the video rendered before the catchup: exit %d: %s", code, out)
	}
	ffmpegRender(t, filepath.Join(owner, "out/final.mp4"), "color=c=green:size=320x240")
	if out := mustRun(t, owner, env, "save", "-m", "intro on the new ending", "--prompt", "combine", "--change", "both"); !strings.Contains(out, "saved v4") {
		t.Fatalf("save after rendering: %s", out)
	}
	if git(t, owner, "rev-parse", "v4^2") != merged+"\n" || git(t, owner, "status", "--porcelain", "--untracked-files=all") != "" {
		t.Fatal("v4 isn't on the merged V3, or the folder isn't clean")
	}
	if prompts := commitAt(t, owner, "v4")["prompts"]; fmt.Sprint(prompts) != "[combine]" {
		t.Fatalf("v4's prompts are %v; want only its own", prompts)
	}
	mustRun(t, owner, env, "push")
}

// The owner only rendered again when a merge landed: that video is of the edit before the merge, so
// catchup puts the folder on the merged version, video and all.
func TestOwnerCatchesUpOverANewRenderOnly(t *testing.T) {
	_, env, owner, added, merged := mergedVideo(t)
	ffmpegRender(t, filepath.Join(owner, "out/final.mp4"), "color=c=yellow:size=320x240")
	if out := mustRun(t, owner, env, "catchup"); !strings.Contains(out, "brought in V3: this folder is on v3 now. The video rendered here was of the edit before it, so v3's video replaces it") {
		t.Fatalf("catchup: %s", out)
	}
	if strings.TrimSpace(git(t, owner, "rev-parse", "HEAD")) != merged || git(t, owner, "status", "--porcelain", "--untracked-files=all") != "" {
		t.Fatal("the folder isn't on the merged V3")
	}
	sameFiles(t, "the owner's folder after catchup", snapshot(t, owner), snapshot(t, added))
}

// Catchup that can't combine leaves the folder exactly as it was, unsaved work included.
func TestCatchupLeavesWorkAloneWhenItCantCombine(t *testing.T) {
	_, env, owner, _, _ := mergedVideo(t)
	put(t, owner, "src/intro.txt", "unsaved intro")
	writeRandom(t, filepath.Join(owner, "assets/generated/outro.mp3"), 1<<12) // the merged version has its own
	before := folderState(t, owner)
	if out, code := v2(t, owner, env, "catchup"); code != 1 || !strings.Contains(out, "assets/generated/outro.mp3 changed both in your versions and in v2.video's V3") {
		t.Fatalf("catchup with a media file changed on both sides: exit %d: %s", code, out)
	}
	if folderState(t, owner) != before {
		t.Fatal("a refused catchup changed the folder")
	}
	local := t.TempDir()
	newProject(t, local)
	if out, code := v2(t, local, env, "catchup"); code != 1 || !strings.Contains(out, "this folder isn't on v2.video yet") {
		t.Fatalf("catchup in a folder never pushed: exit %d: %s", code, out)
	}
}

// releaseClones checks that a release binary clones the video, with merged as its V3 and these files.
func releaseClones(t *testing.T, env []string, merged string, files map[string]string) {
	t.Helper()
	old := os.Getenv("V2_OLD_BIN")
	if old == "" {
		return
	}
	clone := filepath.Join(t.TempDir(), "demo")
	if out, code := runBin(t, old, filepath.Dir(clone), env, "clone", "alice/demo", clone); code != 0 {
		t.Fatalf("release clone: exit %d: %s", code, out)
	}
	if strings.TrimSpace(git(t, clone, "rev-parse", "v3")) != merged {
		t.Fatal("the release's clone has another v3")
	}
	for path, want := range files {
		if read(t, filepath.Join(clone, path)) != want {
			t.Fatalf("the release's clone has another %s", path)
		}
	}
}

// Save asks the site whether it is ahead, but doesn't wait on a site that doesn't answer.
func TestSaveDoesNotWaitForASilentSite(t *testing.T) {
	site, env := cloneSite(t)
	proj, _, _ := pushedProject(t, env)
	site.stallHead = true
	put(t, proj, "src/edit.txt", "third")
	start := time.Now()
	if out := mustRun(t, proj, env, "save", "-m", "third", "--prompt", "make it", "--change", "third"); !strings.Contains(out, "saved v3") {
		t.Fatalf("save: %s", out)
	}
	if took := time.Since(start); took > 20*time.Second || len(site.argsOf["cli:head"]) != 1 {
		t.Fatalf("save took %v and asked the site %d time(s)", took, len(site.argsOf["cli:head"]))
	}
}

// The owner saved with a release v2, which never asks the site, after a merge on the site: the
// folder's v3 isn't the site's V3. This v2 refuses the push before any file goes up, catchup puts that
// v3 on top of the merged V3 (never "already up to date"), and the owner goes on from it.
func TestOwnerCatchesUpUnderAReleaseSave(t *testing.T) {
	old := os.Getenv("V2_OLD_BIN")
	if old == "" {
		t.Skip("V2_OLD_BIN isn't set")
	}
	site, env, owner, added, merged := mergedVideo(t)
	put(t, owner, "src/intro.txt", "release intro")
	if out, code := runBin(t, old, owner, env, "save", "-m", "release intro", "--prompt", "new intro", "--change", "0:00-0:04 release intro"); code != 0 || !strings.Contains(out, "saved v3") {
		t.Fatalf("release save behind the site: exit %d: %s", code, out)
	}
	mine := strings.TrimSpace(git(t, owner, "rev-parse", "HEAD"))
	if mine == merged {
		t.Fatal("the release's v3 is the merged V3")
	}

	before, pushes, asked := folderState(t, owner), len(site.pushes), len(site.argsOf["cli:missingBlobs"])
	if out, code := v2(t, owner, env, "push"); code != 1 || !strings.Contains(out, "this video has a newer version on v2.video (V3) that this folder doesn't have. Run `v2 catchup`") {
		t.Fatalf("push with the release's v3: exit %d: %s", code, out)
	}
	if folderState(t, owner) != before || len(site.pushes) != pushes || len(site.argsOf["cli:missingBlobs"]) != asked {
		t.Fatal("a refused push changed the folder or got as far as the files")
	}

	out := mustRun(t, owner, env, "catchup")
	if strings.Contains(out, "already up to date") || !strings.Contains(out, "brought in V3 from v2.video's versions. Your changes and theirs are both in the files now.") || !strings.Contains(out, "v3 here was saved and never pushed: the changes and prompts are in the files too, and the next save is v4") {
		t.Fatalf("catchup with a v3 that isn't the site's: %s", out)
	}
	if git(t, owner, "tag", "--list") != "v1\nv2\nv3\n" || strings.TrimSpace(git(t, owner, "rev-parse", "v3")) != merged || strings.TrimSpace(git(t, owner, "rev-parse", "HEAD")) != mine {
		t.Fatal("after catchup the tags aren't the site's, or HEAD moved")
	}
	if read(t, filepath.Join(owner, "src/intro.txt")) != "release intro" || read(t, filepath.Join(owner, "src/edit.txt")) != "mine, shorter" || read(t, filepath.Join(owner, "assets/generated/outro.mp3")) != read(t, filepath.Join(added, "assets/generated/outro.mp3")) {
		t.Fatal("the folder doesn't hold both sides' changes")
	}
	ffmpegRender(t, filepath.Join(owner, "out/final.mp4"), "color=c=green:size=320x240")
	if out := mustRun(t, owner, env, "save", "-m", "release intro on the new ending", "--prompt", "combine", "--change", "both"); !strings.Contains(out, "saved v4") {
		t.Fatalf("save after rendering: %s", out)
	}
	if parents := strings.Fields(git(t, owner, "rev-list", "--parents", "-n1", "v4")); len(parents) != 3 || parents[1] != mine || parents[2] != merged {
		t.Fatalf("v4's parents are %v; want the release's v3 %s and the merged V3 %s", parents[1:], mine, merged)
	}
	mustRun(t, owner, env, "push")
	if out := mustRun(t, owner, env, "catchup"); !strings.Contains(out, "already up to date: v4 is the newest version on v2.video") {
		t.Fatalf("catchup after the push: %s", out)
	}
	releaseClones(t, env, merged, map[string]string{"src/intro.txt": "release intro", "src/edit.txt": "mine, shorter"})
}

// The owner deleted a file in a version saved here and never pushed, and edited another unsaved, when
// a merge that changed the deleted file landed on the site. Catchup combines all of it, names the
// file one side deleted, and save waits until it is kept; the save after keeps the unpushed prompts.
func TestOwnerCatchesUpOverADeleteWithUnpushedWork(t *testing.T) {
	_, env, owner, _, merged := mergedVideo(t)
	must(t, os.Remove(filepath.Join(owner, "src/edit.txt")))
	save(t, owner, "-m", "no edit", "--prompt", "drop the edit", "--change", "0:01-0:02 no edit") // signed out, as offline
	mine := strings.TrimSpace(git(t, owner, "rev-parse", "HEAD"))
	put(t, owner, "src/intro.txt", "unsaved intro")

	said := "your versions deleted src/edit.txt, and v2.video's changed it"
	out, code := v2(t, owner, env, "catchup")
	if code != 1 || !strings.Contains(out, "brought in V3 from v2.video's versions, but "+said+". Ask the user whether to keep each file one side deleted") || !strings.Contains(out, "v3 here was saved and never pushed") {
		t.Fatalf("catchup: exit %d: %s", code, out)
	}
	if git(t, owner, "tag", "--list") != "v1\nv2\nv3\n" || strings.TrimSpace(git(t, owner, "rev-parse", "v3")) != merged {
		t.Fatal("after catchup the tags aren't the site's")
	}
	if read(t, filepath.Join(owner, "src/intro.txt")) != "unsaved intro" || read(t, filepath.Join(owner, "src/edit.txt")) != "mine, shorter" {
		t.Fatal("the folder doesn't hold both sides' work")
	}
	ffmpegRender(t, filepath.Join(owner, "out/final.mp4"), "color=c=green:size=320x240")
	if out, code := v2(t, owner, env, "save", "-m", "both", "--prompt", "combine", "--change", "both"); code != 1 || !strings.Contains(out, "nothing saved: your versions deleted src/edit.txt") {
		t.Fatalf("save before deciding: exit %d: %s", code, out)
	}
	if out := mustRun(t, owner, env, "catchup", "--keep", "src/edit.txt"); !strings.Contains(out, "kept src/edit.txt") {
		t.Fatalf("keep: %s", out)
	}
	if out := mustRun(t, owner, env, "save", "-m", "both", "--prompt", "combine", "--change", "both"); !strings.Contains(out, "saved v4") {
		t.Fatalf("save: %s", out)
	}
	if parents := strings.Fields(git(t, owner, "rev-list", "--parents", "-n1", "v4")); len(parents) != 3 || parents[2] != merged || !strings.Contains(git(t, owner, "rev-list", "v4"), mine) {
		t.Fatalf("v4's parents are %v", parents[1:])
	}
	if git(t, owner, "show", "v4:src/edit.txt") != "mine, shorter" || git(t, owner, "show", "v4:src/intro.txt") != "unsaved intro" {
		t.Fatal("v4 doesn't hold the kept file and the unsaved intro")
	}
	if prompts := fmt.Sprint(commitAt(t, owner, "v4")["prompts"]); prompts != "[drop the edit combine]" {
		t.Fatalf("v4's prompts are %s", prompts)
	}
	mustRun(t, owner, env, "push")
}

// The owner's catch-up over unpushed and unsaved work can be undone, back to exactly before it: the
// folder's own tags, HEAD, and the unsaved work still unsaved. One stopped after git began merging,
// before its tags were the site's, is finished by catchup and then undone the same way.
func TestOwnerCatchupStoppedIsUndone(t *testing.T) {
	_, env, owner, _, merged := mergedVideo(t)
	put(t, owner, "src/intro.txt", "offline intro")
	save(t, owner, "-m", "offline intro", "--prompt", "new intro", "--change", "0:00-0:04 offline intro") // signed out, as offline
	mine := strings.TrimSpace(git(t, owner, "rev-parse", "HEAD"))
	put(t, owner, "src/ending.txt", "unsaved ending")
	writeRandom(t, filepath.Join(owner, "assets/generated/music.mp3"), 1<<12)
	before := folderState(t, owner)
	undoes := func(label string) {
		t.Helper()
		if out := mustRun(t, owner, env, "catchup", "--undo"); !strings.Contains(out, "undid the catch-up: this folder is as it was at v3, before `v2 catchup`") {
			t.Fatalf("%s: undo: %s", label, out)
		}
		if folderState(t, owner) != before {
			t.Fatalf("%s: the folder isn't as it was before the catch-up:\n%s", label, git(t, owner, "status", "--porcelain"))
		}
	}

	if out := mustRun(t, owner, env, "catchup"); !strings.Contains(out, "brought in V3 from v2.video's versions. Your changes and theirs are both in the files now.") {
		t.Fatalf("catchup: %s", out)
	}
	ffmpegRender(t, filepath.Join(owner, "out/final.mp4"), "color=c=blue:size=320x240") // a render since is undone too
	if out, code := v2(t, owner, env, "restore", "v1"); code != 1 || !strings.Contains(out, "nothing restored: a catch-up is under way") {
		t.Fatalf("restore during the catch-up: exit %d: %s", code, out)
	}
	undoes("after catchup")

	// Stopped after git began merging, before the tags were the site's: the merge is there, the note
	// says what it was bringing in, and the folder's own v3 is still its tag.
	mustRun(t, owner, env, "catchup")
	git(t, owner, "tag", "-f", "v3", mine)
	put(t, owner, ".git/v2-catchup", merged+"\nbrought in V3 from v2.video's versions")
	if out, code := v2(t, owner, env, "restore", "v1"); code != 1 || !strings.Contains(out, "`v2 catchup` was stopped before it finished") {
		t.Fatalf("restore after a stop: exit %d: %s", code, out)
	}
	if out, code := v2(t, owner, env, "save", "-m", "x", "--prompt", "x", "--change", "x"); code != 1 || !strings.Contains(out, "Run `v2 catchup`") {
		t.Fatalf("save after a stop: exit %d: %s", code, out)
	}
	if out := mustRun(t, owner, env, "catchup"); !strings.Contains(out, "brought in V3 from v2.video's versions. Your changes and theirs are both in the files now.") {
		t.Fatalf("catchup after a stop: %s", out)
	}
	if strings.TrimSpace(git(t, owner, "rev-parse", "v3")) != merged || exists(filepath.Join(owner, ".git/v2-catchup")) {
		t.Fatal("catchup didn't finish the stopped one with the site's tags")
	}
	undoes("after a stop")

	// Undone, it can run again and be saved.
	mustRun(t, owner, env, "catchup")
	ffmpegRender(t, filepath.Join(owner, "out/final.mp4"), "color=c=green:size=320x240")
	if out := mustRun(t, owner, env, "save", "-m", "both", "--prompt", "combine", "--change", "both"); !strings.Contains(out, "saved v4") {
		t.Fatalf("save: %s", out)
	}
	if git(t, owner, "show", "v4:src/ending.txt") != "unsaved ending" || git(t, owner, "rev-parse", "v4^2") != merged+"\n" {
		t.Fatal("v4 doesn't hold both sides")
	}
	if out, code := v2(t, owner, env, "catchup", "--undo"); code != 1 || !strings.Contains(out, "no catch-up is under way") {
		t.Fatalf("undo after the save: exit %d: %s", code, out)
	}
}
