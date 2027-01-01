package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const cut = "out/final.mp4"

// hold keeps v2 from replacing the file at path until release, when v2 runs with env held.
type hold func(t *testing.T, env []string, path string) (held []string, release func())

// stuck runs v2 while hold has the media file p, and checks that it stops there.
func stuck(t *testing.T, hold hold, dir string, env []string, p string, args ...string) {
	t.Helper()
	held, release := hold(t, env, filepath.Join(dir, p))
	defer release()
	if out, code := v2(t, dir, held, args...); code != 1 || !strings.Contains(out, "stopped halfway at "+p) {
		t.Fatalf("%v with %s stuck: exit %d: %s", args, p, code, out)
	}
}

// twoCuts is a project on main's v2, whose v1 has other text and another render.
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

// A video that can't be replaced (on Windows, one open in a player or marked read-only) stops a move
// after git changed the text and the list of media. However often the command runs again, it fails
// until the video is the version's, and it never replaces a video made since.
func TestRerunReplacesTheVideoThatWasStuck(t *testing.T) {
	for how, hold := range holds {
		for _, c := range []struct {
			name, to     string
			before, move []string
		}{
			{"restore", "v1", nil, []string{"restore", "v1"}},
			{"branch", "v1", nil, []string{"branch", "old-cut", "v1"}},
			{"switch", "v2", []string{"branch", "old-cut", "v1"}, []string{"switch", "main"}},
		} {
			t.Run(how+"/"+c.name, func(t *testing.T) {
				dir := twoCuts(t)
				if c.before != nil {
					mustRun(t, dir, gitIdentity, c.before...)
				}
				old := read(t, filepath.Join(dir, cut))
				stuck(t, hold, dir, gitIdentity, cut, c.move...)
				stuck(t, hold, dir, gitIdentity, cut, c.move...)
				if tags := git(t, dir, "tag", "--list"); tags != "v1\nv2\n" {
					t.Fatalf("a stopped %s made a version: %s", c.name, tags)
				}

				put(t, dir, cut, "\x00a render made since")
				refused(t, dir, c.move, "1 change(s) made since it stopped would be lost:\n  M "+cut)
				if read(t, filepath.Join(dir, cut)) != "\x00a render made since" {
					t.Fatal("the refused rerun replaced the render made since")
				}
				put(t, dir, cut, old)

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
}

// The same for a sync: the folder ends on the newest version's own video, so the next version and its
// push don't send the old one back.
func TestSyncRerunReplacesTheVideoThatWasStuck(t *testing.T) {
	for how, hold := range holds {
		t.Run(how, func(t *testing.T) {
			_, alice := cloneSite(t)
			owner, _, _ := pushedProject(t, alice)
			laptop := filepath.Join(t.TempDir(), "laptop")
			mustRun(t, filepath.Dir(laptop), alice, "clone", "alice/demo", laptop)
			put(t, owner, "src/edit.txt", "a new edit")
			ffmpegRender(t, filepath.Join(owner, cut), "color=c=blue:size=320x240")
			save(t, owner, "-m", "new edit", "--prompt", "new edit", "--change", "edit")
			mustRun(t, owner, alice, "push")

			stuck(t, hold, laptop, alice, cut, "sync")
			stuck(t, hold, laptop, alice, cut, "sync")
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
		})
	}
}

const music = "assets/generated/music.mp3"

// bothMusics is a folder whose sync stopped over the music, which both sides changed along with text
// of their own. It returns the folder, its env, and its own and their music.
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

// A sync told to keep their music, stopped because this folder's couldn't be replaced, still takes
// theirs when it runs again, with the choice repeated or not.
func TestSyncRerunKeepsTheSideThatWasPicked(t *testing.T) {
	keepTheirs := []string{"sync", "--keep", "theirs", music}
	for how, hold := range holds {
		for name, again := range map[string][]string{"sync": {"sync"}, "the same command": keepTheirs} {
			t.Run(how+"/"+name, func(t *testing.T) {
				dir, env, _, theirs := bothMusics(t)
				stuck(t, hold, dir, env, music, keepTheirs...)
				stuck(t, hold, dir, env, music, again...)

				put(t, dir, music, "\x00music made since")
				refusedAs(t, dir, env, again, "can't finish the sync: 1 change(s) made since it stopped would be lost:\n  M "+music)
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
}

// The other answer given before the rerun wins, even over their music already in the folder.
func TestSyncRerunTakesTheOtherSideWhenAsked(t *testing.T) {
	for how, hold := range holds {
		t.Run(how, func(t *testing.T) {
			dir, env, mine, theirs := bothMusics(t)
			stuck(t, hold, dir, env, music, "sync", "--keep", "theirs", music)
			put(t, dir, music, theirs)
			mustRun(t, dir, env, "sync", "--keep", "mine", music)
			if read(t, filepath.Join(dir, music)) != mine || assets(t, dir)[music].Sha256 != sum([]byte(mine)) {
				t.Fatal("the finished sync doesn't have this folder's music")
			}
		})
	}
}

// Undoing that sync puts this folder's music back, however many runs it takes.
func TestSyncUndoPutsBackTheMusicThatWasStuck(t *testing.T) {
	for how, hold := range holds {
		t.Run(how, func(t *testing.T) {
			dir, env, _, _ := bothMusics(t)
			before := snapshot(t, dir)
			mustRun(t, dir, env, "sync", "--keep", "theirs", music)
			held, release := hold(t, env, filepath.Join(dir, music))
			out, code := v2(t, dir, held, "sync", "--undo")
			release()
			if code != 0 {
				out = mustRun(t, dir, env, "sync", "--undo")
			}
			if !strings.Contains(out, "undid the sync") {
				t.Fatalf("undo: %s", out)
			}
			sameFiles(t, "the folder after the undo", snapshot(t, dir), before)
			clean(t, dir)
		})
	}
}
