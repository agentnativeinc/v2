package e2e

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// The render re-encodes an imported clip and needs a file from node_modules, which versions don't
// keep. T, NEG and FAIL let a test change what the rebuild does without changing the version.
const renderScript = `[ -f node_modules/tool/ready ] || exit 9
[ -z "$FAIL" ] || exit 3
ffmpeg -nostdin -v error -y -i assets/imported/clip.mp4 ${NEG:+-vf negate} -c:v mpeg4 -threads ${T:-1} -pix_fmt yuv420p out/final.mp4
`

// assembleProject saves v1 with a render its assemble command made.
func assembleProject(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	newProject(t, dir)
	ffmpegRender(t, filepath.Join(dir, "assets/imported/clip.mp4"), "testsrc2=size=320x240")
	put(t, dir, "node_modules/tool/ready", "")
	put(t, dir, ".v2/config.json", `{"assemble": "sh scripts/render.sh", "render": "out/final.mp4"}`)
	put(t, dir, "scripts/render.sh", renderScript)
	renderNow(t, dir)
	save(t, dir, "-m", "first cut", "--change", "x")
	return dir
}

func renderNow(t *testing.T, dir string) {
	t.Helper()
	cmd := exec.Command("sh", "scripts/render.sh")
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("render: %v: %s", err, out)
	}
}

func TestAssembleRebuildsAVersionByteForByte(t *testing.T) {
	dir := assembleProject(t)
	first := assetsAt(t, dir, "v1")["out/final.mp4"].Sha256

	put(t, dir, "scripts/render.sh", strings.Replace(renderScript, "mpeg4", "mpeg4 -vf hflip", 1))
	renderNow(t, dir)
	save(t, dir, "-m", "mirrored", "--change", "y")
	latest := read(t, filepath.Join(dir, "out/final.mp4"))

	out := mustRun(t, dir, nil, "assemble", "v1")
	if !strings.Contains(out, "v1 rebuilt: identical, byte for byte") {
		t.Fatalf("v1 should rebuild from its own files: %s", out)
	}
	out = mustRun(t, dir, nil, "assemble")
	if !strings.Contains(out, "v2 rebuilt: identical") {
		t.Fatalf("no version given means the latest: %s", out)
	}
	if read(t, filepath.Join(dir, "out/final.mp4")) != latest {
		t.Fatal("assemble changed the project's render")
	}
	clean(t, dir)

	// A render the store no longer has comes back when the rebuild is identical.
	must(t, os.Remove(objectPath(dir, first)))
	out = mustRun(t, dir, nil, "assemble", "v1")
	if !strings.Contains(out, "brought it back") || !exists(objectPath(dir, first)) {
		t.Fatalf("an identical rebuild should restore the missing render: %s", out)
	}
	restore(t, dir, "v1")
	if got := sum([]byte(read(t, filepath.Join(dir, "out/final.mp4")))); got != first {
		t.Fatal("restoring v1 after the rebuild didn't bring back its exact render")
	}
}

func TestAssembleSaysHowARebuildDiffers(t *testing.T) {
	dir := assembleProject(t)
	saved := assetsAt(t, dir, "v1")["out/final.mp4"].Sha256
	objects := countObjects(t, dir)

	for _, c := range []struct {
		env  string
		want string
	}{
		{"T=2", "v1 rebuilt, looks the same, bytes differ"},
		{"NEG=1", "v1 rebuilt, but it looks different"},
		{"FAIL=1", "rebuild of v1 failed"},
	} {
		out, code := v2(t, dir, []string{c.env}, "assemble", "v1")
		if code != 1 || !strings.Contains(out, c.want) || !strings.Contains(out, "nothing was stored") {
			t.Fatalf("%s: want exit 1 and %q: exit %d: %s", c.env, c.want, code, out)
		}
		if n := countObjects(t, dir); n != objects {
			t.Fatalf("%s: a rebuild that isn't identical was stored (%d objects, was %d)", c.env, n, objects)
		}
	}

	must(t, os.Remove(objectPath(dir, saved)))
	out, code := v2(t, dir, []string{"T=2"}, "assemble", "v1")
	if code != 1 || !strings.Contains(out, "isn't on this computer to compare") || exists(objectPath(dir, saved)) {
		t.Fatalf("a different rebuild must not take the missing render's place: exit %d: %s", code, out)
	}
	clean(t, dir)
}

func countObjects(t *testing.T, dir string) int {
	t.Helper()
	n := 0
	must(t, filepath.WalkDir(filepath.Join(dir, ".v2/objects"), func(_ string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			n++
		}
		return err
	}))
	return n
}

func TestSaveWarnsWhenTheEncoderPicksItsOwnThreads(t *testing.T) {
	if out, _ := exec.Command("ffmpeg", "-hide_banner", "-encoders").Output(); !strings.Contains(string(out), " libx264 ") {
		t.Skip("this ffmpeg has no libx264")
	}
	dir := t.TempDir()
	newProject(t, dir)
	put(t, dir, ".v2/config.json", `{"assemble": "sh scripts/render.sh", "render": "out/final.mp4"}`)
	put(t, dir, "scripts/render.sh", "mkdir -p out && ffmpeg -nostdin -v error -y -f lavfi -i testsrc2=size=640x360:rate=10:duration=2 -c:v libx264 -threads ${T:-16} -pix_fmt yuv420p out/final.mp4\n")

	cmd := exec.Command("sh", "-c", "T=3 sh scripts/render.sh")
	cmd.Dir = dir
	must(t, cmd.Run())
	if out := save(t, dir, "-m", "x", "--change", "y"); !strings.Contains(out, "ran with threads=3") || !strings.Contains(out, "-threads 16") {
		t.Fatalf("save should say the render's thread count makes rebuilds differ: %s", out)
	}

	renderNow(t, dir)
	put(t, dir, "src/a.txt", "b")
	if out := save(t, dir, "-m", "x", "--change", "y"); strings.Contains(out, "warning") {
		t.Fatalf("a render with 16 threads rebuilds anywhere: %s", out)
	}

	out, code := v2(t, dir, []string{"T=3"}, "assemble")
	if code != 1 || !strings.Contains(out, "threads=16 (saved) vs threads=3 (rebuilt)") {
		t.Fatalf("assemble should name the setting that differs: exit %d: %s", code, out)
	}
}

// ffmpeg gives each .mkv a random id, so the same frames come out in a different file every time.
func TestAssembleSaysWhenOnlyTheFileAroundTheFramesDiffers(t *testing.T) {
	dir := t.TempDir()
	newProject(t, dir)
	put(t, dir, ".v2/config.json", `{"assemble": "sh scripts/render.sh", "render": "out/final.mkv"}`)
	put(t, dir, "scripts/render.sh", "mkdir -p out && ffmpeg -nostdin -v error -y -f lavfi -i testsrc2=size=320x240:rate=10:duration=1 -c:v mpeg4 -threads 1 out/final.mkv\n")
	renderNow(t, dir)
	save(t, dir, "-m", "x", "--change", "y")

	out, code := v2(t, dir, nil, "assemble")
	if code != 1 || !strings.Contains(out, "looks the same, bytes differ: every frame is identical") {
		t.Fatalf("exit %d: %s", code, out)
	}
}
