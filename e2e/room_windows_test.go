package e2e

import (
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/windows"
)

func TestWindowsSaveRefusesWhenTheDiskHasNoRoom(t *testing.T) {
	vol := testVolume(t, "ntfs", 64)
	proj := filepath.Join(vol, "Client Cut")
	must(t, os.MkdirAll(proj, 0o755))
	newProject(t, proj)
	clipPath := filepath.Join(proj, "assets", "imported", "clip.mp4")
	clip := writeRandom(t, clipPath, 16<<20)
	filler := fillVolume(t, vol, 8<<20)

	refused(t, proj, []string{"save", "-m", "first", "--change", "first cut", "--prompt", "make it"},
		"can't save, nothing was changed: it needs about 16 MB free on ", "short)")
	assertBytesEqual(t, clipPath, clip)
	if left := filesUnder(t, filepath.Join(proj, ".v2", "objects")); len(left) > 0 {
		t.Fatalf("a refused save left files in the store: %v", left)
	}

	must(t, os.Remove(filler))
	save(t, proj, "-m", "first", "--change", "first cut")
	if got := assets(t, proj)["assets/imported/clip.mp4"].Sha256; got != sum(clip) {
		t.Fatalf("saved clip hash %s, want %s", got, sum(clip))
	}
}

func TestWindowsRestoreRefusesWhenTheDiskHasNoRoom(t *testing.T) {
	vol := testVolume(t, "ntfs", 96)
	proj := filepath.Join(vol, "Client Cut")
	must(t, os.MkdirAll(proj, 0o755))
	newProject(t, proj)
	clipPath := filepath.Join(proj, "assets", "imported", "clip.mp4")
	first := writeRandom(t, clipPath, 16<<20)
	save(t, proj, "-m", "first", "--change", "first cut")
	second := writeRandom(t, clipPath, 16<<20)
	save(t, proj, "-m", "second", "--change", "second cut")
	filler := fillVolume(t, vol, 8<<20)

	refused(t, proj, []string{"restore", "v1"}, "can't restore v1, nothing was changed: it needs about 16 MB free on ", "short)")
	assertBytesEqual(t, clipPath, second)
	for _, f := range filesUnder(t, proj) {
		if strings.HasSuffix(f, ".v2tmp") {
			t.Fatalf("a refused restore left %s", f)
		}
	}

	must(t, os.Remove(filler))
	restore(t, proj, "v1")
	assertBytesEqual(t, clipPath, first)
}

// On a volume that shares blocks, a save and a restore clone instead of copying, so they work with less
// free space than the clip takes.
func TestWindowsSaveAndRestoreCloneOnReFS(t *testing.T) {
	vol := testVolume(t, "refs", 2048)
	proj := filepath.Join(vol, "Client Cut")
	must(t, os.MkdirAll(proj, 0o755))
	newProject(t, proj)
	clipPath := filepath.Join(proj, "assets", "imported", "clip.mp4")
	first := writeRandom(t, clipPath, 64<<20)
	filler := fillVolume(t, vol, 32<<20)
	save(t, proj, "-m", "first", "--change", "first cut")
	must(t, os.Remove(filler))

	second := writeRandom(t, clipPath, 64<<20)
	save(t, proj, "-m", "second", "--change", "second cut")
	fillVolume(t, vol, 32<<20)
	restore(t, proj, "v1")
	assertBytesEqual(t, clipPath, first)
	restore(t, proj, "v2")
	assertBytesEqual(t, clipPath, second)
}

// testVolume makes a disk of mb megabytes formatted as fs, mounted at an empty folder, and removes it
// when the test ends.
func testVolume(t *testing.T, fs string, mb int) string {
	t.Helper()
	if !windows.GetCurrentProcessToken().IsElevated() {
		t.Skip("making a test disk needs an administrator")
	}
	vhdx := filepath.Join(t.TempDir(), "test.vhdx")
	mount := t.TempDir()
	diskpart(t, fmt.Sprintf("create vdisk file=%q maximum=%d type=expandable\nselect vdisk file=%q\nattach vdisk\n"+
		"create partition primary\nformat fs=%s quick label=V2TEST\nassign mount=%q\n", vhdx, mb, vhdx, fs, mount))
	t.Cleanup(func() { diskpart(t, fmt.Sprintf("select vdisk file=%q\ndetach vdisk\n", vhdx)) })
	return mount
}

func diskpart(t *testing.T, script string) {
	t.Helper()
	f := filepath.Join(t.TempDir(), "diskpart.txt")
	must(t, os.WriteFile(f, []byte(script), 0o644))
	if out, err := exec.Command("diskpart", "/s", f).CombinedOutput(); err != nil {
		t.Fatalf("diskpart: %v\n%s", err, out)
	}
}

// fillVolume writes a file at the root of vol until about leave bytes are free there, and returns it.
func fillVolume(t *testing.T, vol string, leave int64) string {
	t.Helper()
	filler := filepath.Join(vol, "filler.bin")
	f, err := os.OpenFile(filler, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	must(t, err)
	chunk := make([]byte, 1<<20)
	for n := freeOn(t, vol) - leave; n > 0; n -= int64(len(chunk)) {
		_, err := f.Write(chunk[:min(n, int64(len(chunk)))])
		must(t, err)
	}
	must(t, f.Close())
	t.Logf("%s has %d bytes free", vol, freeOn(t, vol))
	return filler
}

func freeOn(t *testing.T, dir string) int64 {
	t.Helper()
	p, err := windows.UTF16PtrFromString(dir)
	must(t, err)
	var free uint64
	must(t, windows.GetDiskFreeSpaceEx(p, &free, nil, nil))
	return int64(free)
}

func filesUnder(t *testing.T, dir string) []string {
	t.Helper()
	var files []string
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			files = append(files, p)
		}
		return err
	})
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return files
}
