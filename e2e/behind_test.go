package e2e

import (
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// mergeOnSite does what the site's merge does: the newest version of the last line push becomes the
// owner's next version, with the commit and bundle it carries as ready. It returns that commit.
func mergeOnSite(t *testing.T, site *fakeSite) string {
	t.Helper()
	var owner, line map[string]any
	for _, push := range site.pushes {
		if push["line"] == nil {
			owner = push
		} else {
			line = push
		}
	}
	versions := cloneVersions(t, owner["versions"])
	theirs := cloneVersions(t, line["versions"])
	merged := theirs[len(theirs)-1]
	ready := merged["ready"].(map[string]any)
	merged["n"], merged["commit"], merged["bundle"] = float64(len(versions)+1), ready["commit"], ready["bundle"]
	delete(merged, "ready")
	delete(merged, "base")
	site.project = map[string]any{"videoId": "vid1", "mine": true, "owner": "alice", "slug": "demo", "latestN": float64(len(versions) + 1), "versions": append(versions, merged)}
	return ready["commit"].(string)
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
	if out, code := v2(t, added, env, "catchup"); code != 1 || !strings.Contains(out, "only in the owner's folder") {
		t.Fatalf("catchup in the collaborator's folder: exit %d: %s", code, out)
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
	sameFiles(t, "the release's clone", withoutAgents(snapshot(t, clone)), withoutAgents(snapshot(t, added)))
}

// Catchup doesn't run over unsaved work, or over a version saved here that the site has a different
// one of; either way the folder stays as it was.
func TestCatchupLeavesWorkAlone(t *testing.T) {
	_, env, owner, _, _ := mergedVideo(t)
	put(t, owner, "src/edit.txt", "unsaved intro")
	before := folderState(t, owner)
	if out, code := v2(t, owner, env, "catchup"); code != 1 || !strings.Contains(out, "this folder has 1 unsaved change(s):\n  M src/edit.txt") {
		t.Fatalf("catchup with unsaved work: exit %d: %s", code, out)
	}
	if folderState(t, owner) != before {
		t.Fatal("catchup changed a folder with unsaved work")
	}

	save(t, owner, "-m", "offline intro", "--change", "0:00-0:04 offline intro") // signed out, as offline: no check
	before = folderState(t, owner)
	if out, code := v2(t, owner, env, "catchup"); code != 1 || !strings.Contains(out, "this folder's v3 isn't the V3 on v2.video (it was saved here and never pushed)") {
		t.Fatalf("catchup over a version saved here: exit %d: %s", code, out)
	}
	if folderState(t, owner) != before {
		t.Fatal("catchup changed a folder whose v3 isn't the site's")
	}
	local := t.TempDir()
	newProject(t, local)
	if out, code := v2(t, local, env, "catchup"); code != 1 || !strings.Contains(out, "this folder isn't on v2.video yet") {
		t.Fatalf("catchup in a folder never pushed: exit %d: %s", code, out)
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
