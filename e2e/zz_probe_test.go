package e2e

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"
)

// TestProbe logs one row per run of each command while its media file can't be replaced and after,
// with the file's hash on disk next to the hash it should have. It judges nothing but the end count.
func TestProbe(t *testing.T) {
	short := func(s string) string { return s[:min(12, len(s))] }
	wrong := 0
	for how, hold := range holds {
		for _, c := range []string{"restore", "branch", "switch", "sync", "keep-theirs/same", "keep-theirs/plain"} {
			for _, retry := range []string{"blocked", "freed"} {
				var dir, file, want, label string
				var env, first, again []string
				switch c {
				case "sync":
					_, alice := cloneSite(t)
					owner, _, _ := pushedProject(t, alice)
					dir = filepath.Join(t.TempDir(), "laptop")
					mustRun(t, filepath.Dir(dir), alice, "clone", "alice/demo", dir)
					put(t, owner, "src/edit.txt", "a new edit")
					ffmpegRender(t, filepath.Join(owner, cut), "color=c=blue:size=320x240")
					save(t, owner, "-m", "new edit", "--prompt", "new edit", "--change", "edit")
					mustRun(t, owner, alice, "push")
					env, file, want = alice, cut, assetsAt(t, owner, "v3")[cut].Sha256
					first, again = []string{"sync"}, []string{"sync"}
				case "keep-theirs/same", "keep-theirs/plain":
					var theirs string
					dir, env, _, theirs = bothMusics(t)
					file, want = music, sum([]byte(theirs))
					first = []string{"sync", "--keep", "theirs", music}
					again = first
					if c == "keep-theirs/plain" {
						again = []string{"sync"}
					}
				default:
					dir, env, file = twoCuts(t), gitIdentity, cut
					want = assetsAt(t, dir, "v1")[cut].Sha256
					first = []string{"restore", "v1"}
					if c == "branch" {
						first = []string{"branch", "old-cut", "v1"}
					}
					if c == "switch" {
						mustRun(t, dir, env, "branch", "old-cut", "v1")
						want = assetsAt(t, dir, "v2")[cut].Sha256
						first = []string{"switch", "main"}
					}
					again = first
				}
				row := func(step string, env, args []string) int {
					out, code := v2(t, dir, env, args...)
					disk := sum([]byte(read(t, filepath.Join(dir, file))))
					label = "ok"
					switch {
					case code == 0 && disk != want:
						label = "FALSE SUCCESS"
						wrong++
					case code != 0:
						label = "honest failure"
					}
					lines := strings.Split(strings.TrimSpace(out), "\n")
					last := ""
					for _, l := range lines {
						if strings.HasPrefix(l, "Error:") {
							last = l[strings.LastIndex(l, ": ")+2:]
						}
					}
					t.Logf("ROW | %s | %s | %s | %s | exit %d | disk %s | expected %s | list %s | %s | %s",
						c, how, retry, step, code, short(disk), short(want), short(assets(t, dir)[file].Sha256), label, last)
					return code
				}
				held, release := hold(t, env, filepath.Join(dir, file))
				row("first run, blocked", held, first)
				code := 1
				if retry == "blocked" {
					code = row("run again, blocked", held, again)
				}
				release()
				if code != 0 {
					row("run again, freed", env, again)
				}
				// What the next version records.
				put(t, dir, "src/next.txt", "next")
				if strings.HasPrefix(c, "keep") {
					ffmpegRender(t, filepath.Join(dir, cut), "color=c=green:size=320x240")
				}
				out := save(t, dir, "-m", "next", "--prompt", "next", "--change", "next")
				got := assetsAt(t, dir, "HEAD")[file].Sha256
				verdict := "ok"
				if got != want {
					verdict = "WRONG VERSION"
					wrong++
				}
				t.Logf("ROW | %s | %s | %s | next save | %s | saved %s | expected %s | %s", c, how, retry, strings.Join(strings.Fields(out)[:2], " "), short(got), short(want), verdict)
			}
		}
	}
	fmt.Printf("PROBE wrong results: %d\n", wrong)
}
