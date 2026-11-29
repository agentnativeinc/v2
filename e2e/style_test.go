package e2e

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// styleReference makes a 5 s vertical video with cuts at 2 s and 3 s: dark grey, then a white
// panel stacked on a black one (a hard line halfway down), then dark red.
func styleReference(t *testing.T, out string) {
	t.Helper()
	b, err := exec.Command("ffmpeg", "-v", "error", "-y",
		"-f", "lavfi", "-i", "color=c=0x303030:s=360x640:r=30:d=2",
		"-f", "lavfi", "-i", "color=c=white:s=360x320:r=30:d=1",
		"-f", "lavfi", "-i", "color=c=black:s=360x320:r=30:d=1",
		"-f", "lavfi", "-i", "color=c=0x800000:s=360x640:r=30:d=2",
		"-filter_complex", "[1][2]vstack[split];[0][split][3]concat=n=3:v=1:a=0,format=yuv420p",
		out).CombinedOutput()
	if err != nil {
		t.Fatalf("ffmpeg: %s", b)
	}
}

func TestStyleExtractMeasuresAReference(t *testing.T) {
	dir := t.TempDir()
	newProject(t, dir)
	ref := filepath.Join(t.TempDir(), "Their Reel (1).mp4")
	styleReference(t, ref)

	out := mustRun(t, dir, nil, "style", "extract", ref)
	for _, want := range []string{"wrote src/styles/their-reel-1.md", "sheet.jpg shows all 3", "03 Subtitles & typography"} {
		if !strings.Contains(out, want) {
			t.Fatalf("output should mention %q:\n%s", want, out)
		}
	}
	guide := read(t, filepath.Join(dir, "src/styles/their-reel-1.md"))
	for _, want := range []string{
		"# Style: their-reel-1",
		"## 01 Layout & format\nFrom: their-reel-1",
		"**Vertical 9:16, 360×640, 30 fps, 0:05 long.**",
		"A hard line across the picture 50% from the top, in 20% of frames: a stacked split.",
		"## 05 Pace & cuts",
		"**Fast: a new shot every 1.7 s.**",
		"- 2 cuts in 5 s (24 a minute).",
		"Cuts at 0:02, 0:03.",
		"**Still inside shots: a locked-off camera and little movement.**",
		"## 09 Color grade",
		"**Low-key (dark)",
		"never its content",
		"_To fill in: words on screen at a time",
	} {
		if !strings.Contains(guide, want) {
			t.Fatalf("guide should contain %q:\n%s", want, guide)
		}
	}
	if strings.Count(guide, "\n## ") != 10 {
		t.Fatalf("want How to use this and nine numbered sections:\n%s", guide)
	}
	frames := filepath.Join(dir, "assets/scratch/styles/their-reel-1")
	for _, f := range []string{"shot-01.jpg", "shot-02.jpg", "shot-03.jpg", "sheet.jpg"} {
		if !exists(filepath.Join(frames, f)) {
			t.Fatalf("missing %s", f)
		}
	}

	// The guide is saved like any text the edit reads; the frames are scratch, never saved.
	saved := save(t, dir, "-m", "reference style", "--change", "style guide from their reel")
	if strings.Contains(saved, "goes in") {
		t.Fatalf("save should accept where style extract puts things: %s", saved)
	}
	if !strings.Contains(git(t, dir, "show", "--stat", "v1"), "src/styles/their-reel-1.md") {
		t.Fatal("the guide should be in v1")
	}
	if strings.Contains(read(t, filepath.Join(dir, ".v2/assets.json")), "sheet.jpg") {
		t.Fatal("frames from someone else's video must not be saved")
	}
	clean(t, dir)
}

func TestStyleExtractKeepsAGuideItWouldOverwrite(t *testing.T) {
	dir := t.TempDir()
	newProject(t, dir)
	ref := filepath.Join(t.TempDir(), "ref.mp4")
	styleReference(t, ref)
	mustRun(t, dir, nil, "style", "extract", ref, "--name", "Mine")
	guide := filepath.Join(dir, "src/styles/mine.md")
	put(t, dir, "src/styles/mine.md", "filled in by hand\n")

	out, code := v2(t, dir, nil, "style", "extract", ref, "--name", "mine")
	if code != 1 || !strings.Contains(out, "src/styles/mine.md already exists") {
		t.Fatalf("want refusal, got exit %d: %s", code, out)
	}
	if read(t, guide) != "filled in by hand\n" {
		t.Fatal("a refused extract changed the guide")
	}
	mustRun(t, dir, nil, "style", "extract", ref, "--name", "mine 2")
	if !exists(filepath.Join(dir, "src/styles/mine-2.md")) {
		t.Fatal("--name with a space should become mine-2")
	}
}

func TestStyleExtractRefusesWhatIsNotAVideo(t *testing.T) {
	dir := t.TempDir()
	newProject(t, dir)
	text := filepath.Join(t.TempDir(), "notes.mp4")
	must(t, os.WriteFile(text, []byte("not a video"), 0o644))
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"style", "extract", text}, "ffmpeg can't read"},
		{[]string{"style", "extract", filepath.Join(dir, "missing.mp4")}, "is not a video file"},
		{[]string{"style", "extract", dir}, "is not a video file"},
		{[]string{"style", "extract", text, "--name", "!!"}, "pass --name"},
	} {
		out, code := v2(t, dir, nil, c.args...)
		if code != 1 || !strings.Contains(out, c.want) {
			t.Fatalf("%v: want exit 1 mentioning %q, got %d: %s", c.args, c.want, code, out)
		}
	}
	if exists(filepath.Join(dir, "src/styles")) {
		t.Fatal("a refused extract left a styles folder")
	}

	out, code := v2(t, t.TempDir(), nil, "style", "extract", text)
	if code != 1 || !strings.Contains(out, "v2 init") {
		t.Fatalf("outside a project: exit %d: %s", code, out)
	}
}

// One continuous moving shot, landscape: no cuts to measure, and the sheet tiles four across.
func TestStyleExtractOneLandscapeShot(t *testing.T) {
	dir := t.TempDir()
	newProject(t, dir)
	ref := filepath.Join(t.TempDir(), "wide.mp4")
	ffmpegRender(t, ref, "testsrc2=size=640x360")

	out := mustRun(t, dir, nil, "style", "extract", ref)
	if !strings.Contains(out, "One shot, no cuts") || !strings.Contains(out, "sheet.jpg shows all 1,") {
		t.Fatalf("output: %s", out)
	}
	guide := read(t, filepath.Join(dir, "src/styles/wide.md"))
	for _, want := range []string{"**Horizontal 16:9, 640×360, 10 fps, 0:01 long.**", "**One shot, no cuts.**", "No hard line across the picture"} {
		if !strings.Contains(guide, want) {
			t.Fatalf("guide should contain %q:\n%s", want, guide)
		}
	}
	if strings.Contains(guide, "Cuts at") {
		t.Fatalf("no cuts to list:\n%s", guide)
	}
}
