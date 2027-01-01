package e2e

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const cut = "out/final.mp4"

// held is env with a git first on PATH that removes the copy v2 is about to put at path, so v2 fails
// there as it does over a locked file: no one way to lock a file works on both macOS and Linux without root.
func held(t *testing.T, env []string, path string) []string {
	t.Helper()
	gitBin, err := exec.LookPath("git")
	must(t, err)
	shim := t.TempDir()
	script := "#!/bin/sh\n" + gitBin + " \"$@\"\ncode=$?\nrm -f '" + path + ".restore.v2tmp'\nexit $code\n"
	must(t, os.WriteFile(filepath.Join(shim, "git"), []byte(script), 0o755))
	return append(slices.Clone(env), "PATH="+shim+":"+os.Getenv("PATH"))
}

func stuck(t *testing.T, dir string, env []string, p string, args ...string) {
	t.Helper()
	if out, code := v2(t, dir, held(t, env, filepath.Join(dir, p)), args...); code != 1 || !strings.Contains(out, "stopped halfway at "+p) {
		t.Fatalf("%v with %s stuck: exit %d: %s", args, p, code, out)
	}
}

func twoCuts(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	newProject(t, dir)
	for _, v := range []string{"one", "two"} {
		put(t, dir, "src/edit.txt", v)
		writeRandom(t, filepath.Join(dir, cut), 1<<16)
		save(t, dir, "-m", v, "--change", v)
	}
	return dir
}

func TestRerunReplacesTheVideoThatWasStuck(t *testing.T) {
	for _, c := range []struct {
		name, to     string
		before, move []string
	}{
		{"restore", "v1", nil, []string{"restore", "v1"}},
		{"branch", "v1", nil, []string{"branch", "old-cut", "v1"}},
		{"switch", "v2", []string{"branch", "old-cut", "v1"}, []string{"switch", "main"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir := twoCuts(t)
			if c.before != nil {
				mustRun(t, dir, gitIdentity, c.before...)
			}
			stuck(t, dir, gitIdentity, cut, c.move...)
			stuck(t, dir, gitIdentity, cut, c.move...)
			if tags := git(t, dir, "tag", "--list"); tags != "v1\nv2\n" {
				t.Fatalf("a stopped %s made a version: %s", c.name, tags)
			}

			put(t, dir, cut, "\x00a render made since")
			refused(t, dir, c.move, "1 change(s) made since it stopped would be lost:\n  M "+cut)
			if read(t, filepath.Join(dir, cut)) != "\x00a render made since" {
				t.Fatal("the refused rerun replaced the render made since")
			}
			must(t, os.Remove(filepath.Join(dir, cut)))

			mustRun(t, dir, gitIdentity, c.move...)
			mediaIs(t, dir, c.to)
			clean(t, dir)
			if c.name == "restore" {
				mediaIs(t, dir, "v3")
				if assetsAt(t, dir, "v3")[cut] != assetsAt(t, dir, "v1")[cut] {
					t.Fatal("v3 doesn't have v1's render")
				}
			}
		})
	}
}

func TestSyncRerunReplacesTheVideoThatWasStuck(t *testing.T) {
	_, alice := cloneSite(t)
	owner, _, _ := pushedProject(t, alice)
	laptop := filepath.Join(t.TempDir(), "laptop")
	mustRun(t, filepath.Dir(laptop), alice, "clone", "alice/demo", laptop)
	put(t, owner, "src/edit.txt", "a new edit")
	ffmpegRender(t, filepath.Join(owner, cut), "color=c=blue:size=320x240")
	save(t, owner, "-m", "new edit", "--prompt", "new edit", "--change", "edit")
	mustRun(t, owner, alice, "push")

	stuck(t, laptop, alice, cut, "sync")
	stuck(t, laptop, alice, cut, "sync")
	mustRun(t, laptop, alice, "sync")
	mediaIs(t, laptop, "v3")
	clean(t, laptop)

	put(t, laptop, "src/title.txt", "a title")
	save(t, laptop, "-m", "title", "--prompt", "title", "--change", "title")
	if assetsAt(t, laptop, "v4")[cut] != assetsAt(t, owner, "v3")[cut] {
		t.Fatal("the version after the sync has the old video")
	}
	mustRun(t, laptop, alice, "push")
	mustRun(t, owner, alice, "sync")
	mediaIs(t, owner, "v4")
}

func TestRerunKeepsTextWrittenOverABinary(t *testing.T) {
	dir := t.TempDir()
	newProject(t, dir)
	const blob = "assets/blob.dat"
	for _, v := range []string{"one", "two"} {
		put(t, dir, blob, "\x00"+v)
		writeRandom(t, filepath.Join(dir, cut), 1<<16)
		save(t, dir, "-m", v, "--change", v)
	}
	stuck(t, dir, gitIdentity, cut, "restore", "v1")
	put(t, dir, blob, "a note")
	refused(t, dir, []string{"restore", "v1"}, "1 change(s) made since it stopped would be lost:\n  - "+blob)
	if read(t, filepath.Join(dir, blob)) != "a note" {
		t.Fatal("the refused rerun replaced the note")
	}
	must(t, os.Remove(filepath.Join(dir, blob)))
	mustRun(t, dir, gitIdentity, "restore", "v1")
	mediaIs(t, dir, "v1")
}

// A sync stopped at the video is finished or undone even with a render made before or after the stop.
func TestStoppedSyncOfNewerVersionsKeepsRenders(t *testing.T) {
	for _, c := range []struct {
		name           string
		unsaved, since bool
	}{
		{"saved render", false, false},
		{"unsaved render", true, false},
		{"render made since", false, true},
		{"unsaved render, another since", true, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			_, env, dir, added, _, _ := mergedVideo(t)
			if c.unsaved {
				put(t, dir, cut, "\x00an unsaved render")
			}
			before := folderState(t, dir)
			for _, end := range [][]string{{"sync", "--undo"}, {"sync"}} {
				stuck(t, dir, env, cut, "sync")
				stuck(t, dir, env, cut, "sync")
				if c.since {
					put(t, dir, cut, "\x00a render made since")
					refusedAs(t, dir, env, end, "1 change(s) made since it stopped would be lost:\n  M "+cut, "run `v2 "+strings.Join(end, " ")+"` again")
					if read(t, filepath.Join(dir, cut)) != "\x00a render made since" {
						t.Fatal("the refusal replaced the render made since")
					}
					must(t, os.Remove(filepath.Join(dir, cut)))
				}
				mustRun(t, dir, env, end...)
				if len(end) == 2 && folderState(t, dir) != before {
					t.Fatalf("the undo left the folder as\n%s\nwant\n%s", folderState(t, dir), before)
				}
			}
			sameFiles(t, "the folder after the sync", snapshot(t, dir), snapshot(t, added))
			clean(t, dir)
		})
	}
}

const music = "assets/generated/music.mp3"

func bothMusics(t *testing.T) (string, []string, string, string) {
	t.Helper()
	_, alice := cloneSite(t)
	owner, _, _ := pushedProject(t, alice)
	laptop := filepath.Join(t.TempDir(), "laptop")
	mustRun(t, filepath.Dir(laptop), alice, "clone", "alice/demo", laptop)
	edit := func(dir, text string) string {
		b := writeRandom(t, filepath.Join(dir, music), 1<<16)
		put(t, dir, "src/"+text+".txt", text)
		save(t, dir, "-m", text, "--prompt", text, "--change", text)
		return string(b)
	}
	theirs, mine := edit(owner, "theirs"), edit(laptop, "mine")
	mustRun(t, owner, alice, "push")
	refusedAs(t, laptop, alice, []string{"sync"}, music+" changed both")
	return laptop, alice, mine, theirs
}

func TestSyncRerunKeepsTheSideThatWasPicked(t *testing.T) {
	keepTheirs := []string{"sync", "--keep", "theirs", music}
	for name, again := range map[string][]string{"sync": {"sync"}, "the same command": keepTheirs} {
		t.Run(name, func(t *testing.T) {
			dir, env, _, theirs := bothMusics(t)
			stuck(t, dir, env, music, keepTheirs...)
			stuck(t, dir, env, music, again...)

			put(t, dir, music, "\x00music made since")
			put(t, dir, "assets/generated/new.mp3", "\x00new")
			refusedAs(t, dir, env, again, "can't finish the sync: 2 change(s) made since it stopped would be lost:\n  M "+music+"\n  + assets/generated/new.mp3")
			must(t, os.Remove(filepath.Join(dir, "assets/generated/new.mp3")))
			if read(t, filepath.Join(dir, music)) != "\x00music made since" {
				t.Fatal("the refused rerun replaced the music made since")
			}
			must(t, os.Remove(filepath.Join(dir, music)))

			mustRun(t, dir, env, again...)
			if read(t, filepath.Join(dir, music)) != theirs || assets(t, dir)[music].Sha256 != sum([]byte(theirs)) {
				t.Fatal("the finished sync doesn't have their music")
			}
			ffmpegRender(t, filepath.Join(dir, cut), "color=c=green:size=320x240")
			save(t, dir, "-m", "both", "--prompt", "both", "--change", "both")
			mediaIs(t, dir, "v4")
			if assetsAt(t, dir, "v4")[music].Sha256 != sum([]byte(theirs)) {
				t.Fatal("the version after the sync doesn't have their music")
			}
		})
	}
}

func TestSyncRerunTakesTheOtherSideWhenAsked(t *testing.T) {
	dir, env, mine, theirs := bothMusics(t)
	stuck(t, dir, env, music, "sync", "--keep", "theirs", music)
	put(t, dir, music, theirs)
	mustRun(t, dir, env, "sync", "--keep", "mine", music)
	if read(t, filepath.Join(dir, music)) != mine || assets(t, dir)[music].Sha256 != sum([]byte(mine)) {
		t.Fatal("the finished sync doesn't have this folder's music")
	}
}

func TestSyncUndoThatWasStuckRunsAgain(t *testing.T) {
	dir, env, _, _ := bothMusics(t)
	before := snapshot(t, dir)
	mustRun(t, dir, env, "sync", "--keep", "theirs", music)
	undo := []string{"sync", "--undo"}
	refusedAs(t, dir, held(t, env, filepath.Join(dir, music)), undo, "stopped halfway at "+music, "run `v2 sync --undo` again")
	refusedAs(t, dir, env, []string{"sync"}, "run `v2 sync --undo` again")
	refusedAs(t, dir, env, []string{"save", "-m", "half", "--prompt", "half", "--change", "half"}, "run `v2 sync --undo` again")
	mustRun(t, dir, env, undo...)
	sameFiles(t, "the folder after the undo", snapshot(t, dir), before)
	clean(t, dir)
}

func TestSyncUndoThatGitRefusesChangesNoMedia(t *testing.T) {
	dir, env, _, theirs := bothMusics(t)
	mustRun(t, dir, env, "sync", "--keep", "theirs", music)
	synced := read(t, filepath.Join(dir, "src/theirs.txt"))
	put(t, dir, "src/theirs.txt", "edited since")
	refusedAs(t, dir, env, []string{"sync", "--undo"}, "src/theirs.txt")
	if read(t, filepath.Join(dir, music)) != theirs {
		t.Fatal("the refused undo changed the media")
	}
	put(t, dir, "src/theirs.txt", synced)
	put(t, dir, cut, "\x00a new render")
	save(t, dir, "-m", "both", "--prompt", "both", "--change", "both")
	mediaIs(t, dir, "v4")
}

// undoKeeps is refused to undo a sync over the unsaved render at cut, and moves the render out of the folder.
func undoKeeps(t *testing.T, dir string, env []string) {
	t.Helper()
	files, render := snapshot(t, dir), read(t, filepath.Join(dir, cut))
	refusedAs(t, dir, env, []string{"sync", "--undo"}, "nothing undone: undoing the sync would replace media made since that isn't saved:\n  "+cut+"\n", "move it out of the folder", "run `v2 sync --undo` again")
	sameFiles(t, "the folder after the refused undo", snapshot(t, dir), files)
	aside := filepath.Join(t.TempDir(), "final.mp4")
	must(t, os.Rename(filepath.Join(dir, cut), aside))
	t.Cleanup(func() {
		if read(t, aside) != render {
			t.Error("the render moved out of the folder changed")
		}
	})
}

func TestSyncUndoKeepsTheNewRender(t *testing.T) {
	keepTheirs := []string{"sync", "--keep", "theirs", music}
	for name, stopped := range map[string]bool{"stopped sync": true, "finished sync": false} {
		t.Run(name, func(t *testing.T) {
			dir, env, _, theirs := bothMusics(t)
			before := snapshot(t, dir)
			if stopped {
				stuck(t, dir, env, music, keepTheirs...)
				put(t, dir, music, theirs)
			} else {
				mustRun(t, dir, env, keepTheirs...)
			}
			put(t, dir, cut, "\x00a new render")
			undoKeeps(t, dir, env)

			put(t, dir, "assets/generated/new.mp3", "\x00new")
			stuck(t, dir, env, music, "sync", "--undo")
			put(t, dir, cut, "\x00another render")
			undoKeeps(t, dir, env)

			mustRun(t, dir, env, "sync", "--undo")
			if read(t, filepath.Join(dir, "assets/generated/new.mp3")) != "\x00new" {
				t.Fatal("the undo changed a media file neither side has")
			}
			must(t, os.Remove(filepath.Join(dir, "assets/generated/new.mp3")))
			sameFiles(t, "the folder after the undo", snapshot(t, dir), before)
			clean(t, dir)
		})
	}
}

func TestSyncUndoKeepsARenderItCantRead(t *testing.T) {
	dir, env, _, _ := bothMusics(t)
	mustRun(t, dir, env, "sync", "--keep", "theirs", music)
	render := filepath.Join(dir, cut)
	put(t, dir, cut, "\x00a new render")
	must(t, os.Chmod(render, 0))
	if _, err := os.ReadFile(render); err == nil {
		t.Skip("this user can read every file")
	}
	refusedAs(t, dir, env, []string{"sync", "--undo"}, "nothing undone: open ")
	must(t, os.Chmod(render, 0o644))
	if read(t, render) != "\x00a new render" {
		t.Fatal("the undo replaced a render it couldn't read")
	}
	undoKeeps(t, dir, env)
}

func TestStoppedSyncFinishesAfterARefusedUndo(t *testing.T) {
	dir, env, _, _ := bothMusics(t)
	stuck(t, dir, env, music, "sync", "--keep", "theirs", music)
	put(t, dir, cut, "\x00a new render")
	undoKeeps(t, dir, env)
	mustRun(t, dir, env, "sync")
	put(t, dir, cut, "\x00a new render")
	save(t, dir, "-m", "both", "--prompt", "both", "--change", "both")
	mediaIs(t, dir, "v4")
	if assetsAt(t, dir, "v4")[cut].Sha256 != sum([]byte("\x00a new render")) {
		t.Fatal("the version after the sync doesn't have the new render")
	}
}

func TestSyncUndoForgetsTheSideThatWasPicked(t *testing.T) {
	dir, env, mine, _ := bothMusics(t)
	stuck(t, dir, env, music, "sync", "--keep", "theirs", music)
	mustRun(t, dir, env, "sync", "--undo")
	refusedAs(t, dir, env, []string{"sync"}, music+" changed both")
	if read(t, filepath.Join(dir, music)) != mine {
		t.Fatal("the sync after the undo replaced this folder's music")
	}
}

func TestSyncUndoRemovesTheirMusicWhereThisFolderHadNone(t *testing.T) {
	_, alice := cloneSite(t)
	owner, _, _ := pushedProject(t, alice)
	writeRandom(t, filepath.Join(owner, music), 1<<16)
	save(t, owner, "-m", "music", "--prompt", "music", "--change", "music")
	mustRun(t, owner, alice, "push")
	laptop := filepath.Join(t.TempDir(), "laptop")
	mustRun(t, filepath.Dir(laptop), alice, "clone", "alice/demo", laptop)
	writeRandom(t, filepath.Join(owner, music), 1<<16)
	save(t, owner, "-m", "louder", "--prompt", "louder", "--change", "louder")
	mustRun(t, owner, alice, "push")
	must(t, os.Remove(filepath.Join(laptop, music)))
	put(t, laptop, "src/mine.txt", "mine")
	save(t, laptop, "-m", "no music", "--prompt", "no music", "--change", "no music")
	before := snapshot(t, laptop)

	refusedAs(t, laptop, alice, []string{"sync"}, music+" changed both")
	mustRun(t, laptop, alice, "sync", "--keep", "theirs", music)
	mustRun(t, laptop, alice, "sync", "--undo")
	sameFiles(t, "the folder after the undo", snapshot(t, laptop), before)
}
