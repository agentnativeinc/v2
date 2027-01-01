package e2e

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"golang.org/x/sys/windows/registry"
)

func TestWindowsSetupPutsV2OnTheUserPath(t *testing.T) {
	if os.Getenv("GITHUB_ACTIONS") != "true" {
		t.Skip("changes the signed-in user's PATH, so it runs only on a throwaway CI machine")
	}
	before, kind := userPath(t)
	t.Cleanup(func() { restoreUserPath(t, before, kind) })
	home := t.TempDir()
	localBin := filepath.Join(home, ".local", "bin")
	must(t, os.MkdirAll(localBin, 0o755))
	exe := filepath.Join(localBin, "v2.exe")
	b, err := os.ReadFile(bin)
	must(t, err)
	must(t, os.WriteFile(exe, b, 0o755))
	env := setupEnv(home)
	refresh := func(binary string) string {
		t.Helper()
		out, code := runBin(t, binary, t.TempDir(), env, "setup", "--refresh")
		if code != 0 {
			t.Fatalf("setup --refresh: exit %d:\n%s", code, out)
		}
		return out
	}

	refresh(bin)
	if got, _ := userPath(t); got != before {
		t.Fatalf("a v2.exe outside ~/.local/bin changed PATH to %q", got)
	}

	out := refresh(exe)
	if !strings.Contains(out, "Added "+localBin+" to your PATH") {
		t.Fatalf("setup didn't say it added %s to PATH:\n%s", localBin, out)
	}
	added, _ := userPath(t)
	dirs := strings.Split(added, ";")
	if !strings.HasPrefix(added, strings.TrimRight(before, ";")) || !slices.Contains(dirs, localBin) {
		t.Fatalf("PATH is %q, want %q then %s", added, before, localBin)
	}

	out = refresh(exe)
	if got, _ := userPath(t); got != added || strings.Contains(out, "to your PATH") {
		t.Fatalf("a second setup changed PATH to %q:\n%s", got, out)
	}

	restoreUserPath(t, before, kind)
	refresh(exe)
	if got, _ := userPath(t); got != before {
		t.Fatalf("setup put v2 back on PATH after the user took it off: %q", got)
	}
}

func userPath(t *testing.T) (string, uint32) {
	t.Helper()
	k, err := registry.OpenKey(registry.CURRENT_USER, "Environment", registry.QUERY_VALUE)
	must(t, err)
	defer func() { _ = k.Close() }()
	path, kind, err := k.GetStringValue("Path")
	if errors.Is(err, registry.ErrNotExist) {
		return "", 0
	}
	must(t, err)
	return path, kind
}

func restoreUserPath(t *testing.T, path string, kind uint32) {
	t.Helper()
	k, err := registry.OpenKey(registry.CURRENT_USER, "Environment", registry.SET_VALUE)
	must(t, err)
	defer func() { _ = k.Close() }()
	switch kind {
	case 0:
		if err := k.DeleteValue("Path"); err != nil && !errors.Is(err, registry.ErrNotExist) {
			t.Error(err)
		}
	case registry.SZ:
		must(t, k.SetStringValue("Path", path))
	default:
		must(t, k.SetExpandStringValue("Path", path))
	}
}
