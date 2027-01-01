package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const cut = "out/final.mp4"

type hold func(t *testing.T, env []string, path string) (held []string, release func())

func stuck(t *testing.T, dir string, env []string, p string, args ...string) {
	t.Helper()
	for how, hold := range holds {
		held, release := hold(t, env, filepath.Join(dir, p))
		out, code := v2(t, dir, held, args...)
		release()
		if code != 1 || !strings.Contains(out, "stopped halfway at "+p) {
			t.Fatalf("%v with %s stuck (%s): exit %d: %s", args, p, how, code, out)
		}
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

func TestRerunKeepsIgnoredFilesOutOfTheSave(t *testing.T) {
	dir := twoCuts(t)
	appendTo(t, filepath.Join(dir, ".gitignore"), "secret.env\n")
	appendTo(t, filepath.Join(dir, ".v2ignore"), "scratch/\n")
	put(t, dir, "secret.env", "KEY=1")
	writeRandom(t, filepath.Join(dir, "scratch/take.mp4"), 1<<16)
	writeRandom(t, filepath.Join(dir, cut), 1<<16)
	save(t, dir, "-m", "three", "--change", "three")

	stuck(t, dir, gitIdentity, cut, "restore", "v1")
	mustRun(t, dir, gitIdentity, "restore", "v1")
	clean(t, dir)
	put(t, dir, "src/edit.txt", "four")
	save(t, dir, "-m", "four", "--change", "four")
	if tracked := git(t, dir, "ls-files", "secret.env", "scratch"); tracked != "" {
		t.Fatalf("ignored files were saved: %s", tracked)
	}
	if strings.Contains(read(t, filepath.Join(dir, ".v2/assets.json")), "scratch/") {
		t.Fatal("scratch/ was stored by the save")
	}
}

func TestSyncRerunReplacesTheVideoThatWasStuck(t *testing.T) {
	owner, laptop, alice := ownerAndLaptop(t)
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

const song = "assets/imported/song/take.mp3"

func stuckRemoving(t *testing.T, dir string, env []string, p, again string, args ...string) {
	t.Helper()
	defer makeUndeletable(t, filepath.Join(dir, p))()
	out, code := v2(t, dir, env, args...)
	if code != 1 || !strings.Contains(out, "stopped halfway at "+p) || !strings.Contains(out, again) {
		t.Fatalf("%v with %s stuck: exit %d: %s", args, p, code, out)
	}
}

func TestRestoreRerunRemovesTheSongThatWasStuck(t *testing.T) {
	dir := twoCuts(t)
	put(t, dir, song, "\x00song")
	save(t, dir, "-m", "three", "--change", "three")
	stuckRemoving(t, dir, gitIdentity, song, "run the same command again", "restore", "v2")
	mustRun(t, dir, gitIdentity, "restore", "v2")
	mediaIs(t, dir, "v4")
	clean(t, dir)
}

func ownerAndLaptop(t *testing.T) (string, string, []string) {
	t.Helper()
	_, alice := cloneSite(t)
	owner, _, _ := pushedProject(t, alice)
	laptop := filepath.Join(t.TempDir(), "laptop")
	mustRun(t, filepath.Dir(laptop), alice, "clone", "alice/demo", laptop)
	return owner, laptop, alice
}

func saveText(t *testing.T, dir, name string) {
	t.Helper()
	put(t, dir, "src/"+name+".txt", name)
	save(t, dir, "-m", name, "--prompt", name, "--change", name)
}

func TestCombiningSyncRerunRemovesTheSongThatWasStuck(t *testing.T) {
	owner, laptop, env := ownerAndLaptop(t)
	put(t, owner, song, "\x00song")
	saveText(t, owner, "with-song")
	mustRun(t, owner, env, "push")
	mustRun(t, laptop, env, "sync")
	saveText(t, laptop, "mine")
	must(t, os.Remove(filepath.Join(owner, song)))
	saveText(t, owner, "without-song")
	mustRun(t, owner, env, "push")

	stuckRemoving(t, laptop, env, song, "run `v2 sync` again", "sync")
	mustRun(t, laptop, env, "sync")
	if exists(filepath.Join(laptop, song)) {
		t.Fatal("the finished sync left the song they removed")
	}
}

func TestSyncUndoRerunRemovesTheSongThatWasStuck(t *testing.T) {
	owner, laptop, env := ownerAndLaptop(t)
	put(t, owner, song, "\x00song")
	saveText(t, owner, "with-song")
	mustRun(t, owner, env, "push")
	saveText(t, laptop, "mine")
	before := snapshot(t, laptop)
	mustRun(t, laptop, env, "sync")

	stuckRemoving(t, laptop, env, song, "run `v2 sync --undo` again", "sync", "--undo")
	mustRun(t, laptop, env, "sync", "--undo")
	sameFiles(t, "the folder after the undo", snapshot(t, laptop), before)
	clean(t, laptop)
}

func TestCombiningSyncRerunKeepsTextWrittenOverABinary(t *testing.T) {
	owner, laptop, env := ownerAndLaptop(t)
	const blob = "assets/blob.dat"
	put(t, owner, blob, "\x00theirs")
	put(t, owner, cut, "\x00their render")
	saveText(t, owner, "theirs")
	mustRun(t, owner, env, "push")
	saveText(t, laptop, "mine")

	stuck(t, laptop, env, cut, "sync")
	put(t, laptop, blob, "a note")
	refusedAs(t, laptop, env, []string{"sync"}, "1 change(s) made since it stopped would be lost:\n  M "+blob)
	if read(t, filepath.Join(laptop, blob)) != "a note" {
		t.Fatal("the refused rerun replaced the note")
	}
	must(t, os.Remove(filepath.Join(laptop, blob)))
	mustRun(t, laptop, env, "sync")
	if read(t, filepath.Join(laptop, blob)) != "\x00theirs" {
		t.Fatal("the finished sync doesn't have their blob")
	}
}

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
	owner, laptop, alice := ownerAndLaptop(t)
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
	stuck(t, dir, env, music, undo...)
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

func undoRefusedThenSetAside(t *testing.T, dir string, env []string) {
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
			undoRefusedThenSetAside(t, dir, env)

			put(t, dir, "assets/generated/new.mp3", "\x00new")
			stuck(t, dir, env, music, "sync", "--undo")
			put(t, dir, cut, "\x00another render")
			undoRefusedThenSetAside(t, dir, env)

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
	readable := makeUnreadable(t, render)
	refusedAs(t, dir, env, []string{"sync", "--undo"}, "nothing undone: open ")
	readable()
	if read(t, render) != "\x00a new render" {
		t.Fatal("the undo replaced a render it couldn't read")
	}
	undoRefusedThenSetAside(t, dir, env)
}

func TestStoppedSyncFinishesAfterARefusedUndo(t *testing.T) {
	dir, env, _, _ := bothMusics(t)
	stuck(t, dir, env, music, "sync", "--keep", "theirs", music)
	put(t, dir, cut, "\x00a new render")
	undoRefusedThenSetAside(t, dir, env)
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
