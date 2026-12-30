package e2e

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

func TestWindowsSaveRefusesWhenTheDiskHasNoRoom(t *testing.T) {
	disk := testVolume(t, "NTFS", 64)
	proj := filepath.Join(disk.dir, "Client Cut")
	must(t, os.MkdirAll(proj, 0o755))
	newProject(t, proj)
	clipPath := filepath.Join(proj, "assets", "imported", "clip.mp4")
	clip := writeRandom(t, clipPath, 16<<20)
	filler := disk.fill(t, 8<<20)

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
	disk := testVolume(t, "NTFS", 96)
	proj := filepath.Join(disk.dir, "Client Cut")
	must(t, os.MkdirAll(proj, 0o755))
	newProject(t, proj)
	clipPath := filepath.Join(proj, "assets", "imported", "clip.mp4")
	first := writeRandom(t, clipPath, 16<<20)
	save(t, proj, "-m", "first", "--change", "first cut")
	second := writeRandom(t, clipPath, 16<<20)
	save(t, proj, "-m", "second", "--change", "second cut")
	filler := disk.fill(t, 8<<20)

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

// Something else filling the disk after v2 checked for room fails the save with the drive and how
// much more room it needs, and leaves nothing half written.
func TestWindowsSaveSaysHowMuchRoomWhenTheDiskFillsDuringIt(t *testing.T) {
	disk := testVolume(t, "NTFS", 192)
	proj := filepath.Join(disk.dir, "Client Cut")
	must(t, os.MkdirAll(proj, 0o755))
	newProject(t, proj)
	clipPath := filepath.Join(proj, "assets", "imported", "clip.mp4")
	clip := writeRandom(t, clipPath, 64<<20)
	filler := disk.fill(t, 66<<20)
	objects := filepath.Join(proj, ".v2", "objects")
	taker := filepath.Join(disk.dir, "taker.bin")
	took := make(chan error, 1)
	go func() { took <- disk.takeRoomOnceWriting(objects, taker) }()

	refused(t, proj, []string{"save", "-m", "first", "--change", "first cut", "--prompt", "make it"},
		filepath.Join("assets", "imported", "clip.mp4"), "it needs about 64 MB free on ", "short)")
	must(t, <-took)
	assertBytesEqual(t, clipPath, clip)
	if left := filesUnder(t, objects); len(left) > 0 {
		t.Fatalf("a failed save left files in the store: %v", left)
	}

	must(t, os.Remove(taker))
	must(t, os.Remove(filler))
	save(t, proj, "-m", "first", "--change", "first cut")
}

// On a volume that shares blocks, a save and a restore clone instead of copying, so they work with a
// fraction of the free space the clip takes, and leave no file sparse that wasn't.
func TestWindowsSaveAndRestoreCloneOnReFS(t *testing.T) {
	disk := testVolume(t, "ReFS", 2048)
	proj := filepath.Join(disk.dir, "Client Cut")
	must(t, os.MkdirAll(proj, 0o755))
	newProject(t, proj)
	clipPath := filepath.Join(proj, "assets", "imported", "clip.mp4")
	first := writeRandom(t, clipPath, 64<<20)
	filler := disk.fill(t, 16<<20)
	save(t, proj, "-m", "first", "--change", "first cut")
	must(t, os.Remove(filler))

	second := writeRandom(t, clipPath, 64<<20)
	save(t, proj, "-m", "second", "--change", "second cut")
	disk.fill(t, 16<<20)
	restore(t, proj, "v1")
	assertBytesEqual(t, clipPath, first)
	restore(t, proj, "v2")
	assertBytesEqual(t, clipPath, second)
	for _, f := range append(filesUnder(t, filepath.Join(proj, ".v2", "objects")), clipPath) {
		if isSparse(t, f) {
			t.Fatalf("%s is sparse, but the clip it came from isn't", f)
		}
	}
}

// testDisk is a volume a test made, mounted at the empty folder dir and at most max bytes big.
type testDisk struct {
	dir string
	max int64
}

// testVolume makes a disk of mb megabytes formatted as fs, mounted at an empty folder, and removes it
// when the test ends. It formats nothing but the new, empty virtual disk it made.
func testVolume(t *testing.T, fs string, mb int) testDisk {
	t.Helper()
	if !windows.GetCurrentProcessToken().IsElevated() {
		t.Skip("making a test disk needs an administrator")
	}
	vhdx := filepath.Join(longPath(t, t.TempDir()), "v2-test.vhdx")
	mount := longPath(t, t.TempDir())
	env := []string{"V2_TEST_VHDX=" + vhdx, "V2_TEST_MOUNT=" + mount, "V2_TEST_FS=" + fs, fmt.Sprintf("V2_TEST_MB=%d", mb)}
	t.Cleanup(func() { powershell(t, removeDisk, env) })
	powershell(t, makeDisk, env)
	d := testDisk{dir: mount, max: int64(mb) << 20}
	d.check(t)
	return d
}

const makeDisk = `$ErrorActionPreference = 'Stop'
$vhd = $env:V2_TEST_VHDX
if (Test-Path -LiteralPath $vhd) { throw "refusing to reuse $vhd" }
$script = "$vhd.diskpart.txt"
Set-Content -LiteralPath $script -Encoding ascii -Value "create vdisk file=""$vhd"" maximum=$env:V2_TEST_MB type=expandable"
diskpart /s $script | Out-Null
if ($LASTEXITCODE -ne 0 -or -not (Test-Path -LiteralPath $vhd)) { throw "diskpart did not make $vhd" }
Mount-DiskImage -ImagePath $vhd -NoDriveLetter | Out-Null
$disk = Get-Disk -Number (Get-DiskImage -ImagePath $vhd).Number
if ($disk.Location -ne $vhd -or $disk.IsSystem -or $disk.IsBoot -or $disk.NumberOfPartitions -ne 0 -or $disk.Size -gt [int64]$env:V2_TEST_MB * 1MB) {
  throw "refusing to format disk $($disk.Number) at $($disk.Location): it isn't the new, empty $vhd"
}
Initialize-Disk -Number $disk.Number -PartitionStyle GPT
$part = New-Partition -DiskNumber $disk.Number -UseMaximumSize
Format-Volume -Partition $part -FileSystem $env:V2_TEST_FS -Confirm:$false | Out-Null
Add-PartitionAccessPath -DiskNumber $disk.Number -PartitionNumber $part.PartitionNumber -AccessPath $env:V2_TEST_MOUNT
`

const removeDisk = `$ErrorActionPreference = 'Stop'
$vhd = $env:V2_TEST_VHDX
if (-not (Test-Path -LiteralPath $vhd)) { exit 0 }
$image = Get-DiskImage -ImagePath $vhd
if ($image.Attached) {
  Get-Partition -DiskNumber $image.Number | ForEach-Object {
    Remove-PartitionAccessPath -DiskNumber $image.Number -PartitionNumber $_.PartitionNumber -AccessPath $env:V2_TEST_MOUNT -ErrorAction SilentlyContinue
  }
  Dismount-DiskImage -ImagePath $vhd | Out-Null
}
Remove-Item -LiteralPath $vhd -Force
`

func powershell(t *testing.T, script string, env []string) {
	t.Helper()
	cmd := exec.Command("powershell", "-NoProfile", "-NonInteractive", "-Command", script)
	cmd.Env = append(os.Environ(), env...)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("powershell: %v\n%s", err, out)
	}
}

// longPath is dir without short names like RUNNER~1, as Windows reports a disk's location.
func longPath(t *testing.T, dir string) string {
	t.Helper()
	p, err := windows.UTF16PtrFromString(dir)
	must(t, err)
	buf := make([]uint16, windows.MAX_LONG_PATH)
	n, err := windows.GetLongPathName(p, &buf[0], windows.MAX_LONG_PATH)
	must(t, err)
	return windows.UTF16ToString(buf[:n])
}

// check stops the test unless d.dir is the root of a volume of its own, other than its parent's, and no
// bigger than d.max, so filling it can't fill any other disk.
func (d testDisk) check(t *testing.T) {
	t.Helper()
	if root := volumeRoot(t, d.dir); !strings.EqualFold(root, d.dir+`\`) || strings.EqualFold(root, volumeRoot(t, filepath.Dir(d.dir))) {
		t.Fatalf("%s isn't a disk of its own: its volume is at %s", d.dir, root)
	}
	p, err := windows.UTF16PtrFromString(d.dir)
	must(t, err)
	var total uint64
	must(t, windows.GetDiskFreeSpaceEx(p, nil, &total, nil))
	if int64(total) > d.max {
		t.Fatalf("%s holds %d bytes, more than the %d of the disk the test made", d.dir, total, d.max)
	}
}

func volumeRoot(t *testing.T, dir string) string {
	t.Helper()
	p, err := windows.UTF16PtrFromString(dir)
	must(t, err)
	buf := make([]uint16, windows.MAX_LONG_PATH)
	must(t, windows.GetVolumePathName(p, &buf[0], windows.MAX_LONG_PATH))
	return windows.UTF16ToString(buf)
}

// fill writes a file at the root of d until about leave bytes are free there, never more than d.max,
// and returns it.
func (d testDisk) fill(t *testing.T, leave int64) string {
	t.Helper()
	d.check(t)
	filler := filepath.Join(d.dir, "filler.bin")
	f, err := os.OpenFile(filler, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	must(t, err)
	chunk := make([]byte, 1<<20)
	for n := min(freeOn(t, d.dir)-leave, d.max); n > 0; n -= int64(len(chunk)) {
		_, err := f.Write(chunk[:min(n, int64(len(chunk)))])
		must(t, err)
	}
	must(t, f.Close())
	t.Logf("%s has %d bytes free", d.dir, freeOn(t, d.dir))
	return filler
}

// takeRoomOnceWriting waits for a file to appear under dir, then writes the file taker until the disk is
// full, never more than d.max.
func (d testDisk) takeRoomOnceWriting(dir, taker string) error {
	for deadline := time.Now().Add(time.Minute); len(entries(dir)) == 0; time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			return errors.New("nothing was written under " + dir)
		}
	}
	f, err := os.OpenFile(taker, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	chunk := make([]byte, 1<<20)
	for n := int64(0); n < d.max; n += int64(len(chunk)) {
		if _, err := f.Write(chunk); err != nil {
			break
		}
	}
	return f.Close()
}

func entries(dir string) []os.DirEntry {
	list, _ := os.ReadDir(dir)
	return list
}

func isSparse(t *testing.T, path string) bool {
	t.Helper()
	p, err := windows.UTF16PtrFromString(path)
	must(t, err)
	attrs, err := windows.GetFileAttributes(p)
	must(t, err)
	return attrs&windows.FILE_ATTRIBUTE_SPARSE_FILE != 0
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
