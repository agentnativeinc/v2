package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWindowsUpdateNamesAnOlderV2StillRunning(t *testing.T) {
	buildReleases(t)
	site := startSite(t)
	newer, err := os.ReadFile(newBin)
	must(t, err)
	publish(t, site, "v0.9.1", newer, releaseKey)
	older, err := os.ReadFile(oldBin)
	must(t, err)

	home := t.TempDir()
	installed := filepath.Join(home, "v2.exe")
	must(t, os.WriteFile(installed, older, 0o755))
	must(t, os.WriteFile(installed+".old", older, 0o755))
	env := setupEnv(home, "V2_SERVER="+site.url)

	release := makeUndeletable(t, installed+".old")
	out, code := runBin(t, installed, t.TempDir(), env, "update")
	release()
	if code != 1 || !strings.Contains(out, "is still running; close it") {
		t.Fatalf("update: exit %d:\n%s", code, out)
	}
	assertBytesEqual(t, installed, older)

	if out, code := runBin(t, installed, t.TempDir(), env, "update"); code != 0 || !strings.Contains(out, "v0.9.0 -> v0.9.1") {
		t.Fatalf("update once it's closed: exit %d:\n%s", code, out)
	}
}
