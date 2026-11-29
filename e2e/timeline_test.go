package e2e

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
)

func TestSaveCanonicalTimelineAndRenderManifest(t *testing.T) {
	proj := t.TempDir()
	newProject(t, proj)
	put(t, proj, ".v2/timeline.json", `{
  "tracks": [{"id":"v1","kind":"video","items":[{
    "id":"clip-1","asset":"assets/imported/clip.mp4","timeline_range":{"start":{"numerator":0,"denominator":1},"duration":{"numerator":48000,"denominator":2000}},
    "source_range":{"start":{"numerator":120,"denominator":1},"duration":{"numerator":48000,"denominator":2000}}
  }]}],
  "timebase":{"numerator":48000,"denominator":2000},
  "schema":"v2.timeline/1"
}`)
	writeRandom(t, filepath.Join(proj, "assets/imported/clip.mp4"), 1<<10)
	writeRandom(t, filepath.Join(proj, "out/final.mp4"), 1<<10)
	save(t, proj, "-m", "first timeline", "--change", "clip", "--render", "out/final.mp4", "--assemble", "ffmpeg -i clip.mp4 final.mp4")

	canonical := git(t, proj, "show", "v1:.v2/timeline.json")
	if !strings.Contains(canonical, `"numerator": 24`) || !strings.Contains(canonical, `"denominator": 1`) {
		t.Fatalf("timeline was not canonicalized:\n%s", canonical)
	}
	commit := commitAt(t, proj, "v1")
	timeline := commit["timeline"].(map[string]any)
	if timeline["schema"] != "v2.timeline/1" {
		t.Fatalf("commit timeline = %v", timeline)
	}
	manifest := commit["render_manifest"].(map[string]any)
	if manifest["schema"] != "v2.render/1" || manifest["output_sha256"] == "" || manifest["timeline"] == "" {
		t.Fatalf("render manifest = %v", manifest)
	}
	if commit["timeline_digest"] != manifest["timeline"] || !strings.HasPrefix(commit["timeline_digest"].(string), "sha256:") {
		t.Fatalf("timeline digest = %v, manifest = %v", commit["timeline_digest"], manifest["timeline"])
	}

	// The JSON remains readable by a generic consumer and the sidecar is part of the tag.
	var decoded map[string]any
	if err := json.Unmarshal([]byte(canonical), &decoded); err != nil {
		t.Fatal(err)
	}
	if got := git(t, proj, "ls-tree", "-r", "--name-only", "v1"); !strings.Contains(got, ".v2/timeline.json") {
		t.Fatalf("timeline sidecar is not versioned:\n%s", got)
	}

	put(t, proj, ".v2/timeline.json", strings.Replace(canonical, `"numerator": 24`, `"numerator": 25`, 1))
	put(t, proj, "src/Video.tsx", "changed\n")
	save(t, proj, "-m", "retime timeline", "--change", "retime clip")
	if got := commitAt(t, proj, "v2")["timeline"]; got == nil {
		t.Fatal("v2 lost timeline")
	}
	restore(t, proj, "v1")
	if got := git(t, proj, "show", "v3:.v2/timeline.json"); got != canonical {
		t.Fatalf("restore did not preserve the timeline:\n%s", got)
	}
	clean(t, proj)
}

func TestSaveRejectsInvalidTimeline(t *testing.T) {
	proj := t.TempDir()
	newProject(t, proj)
	put(t, proj, ".v2/timeline.json", `{"schema":"v2.timeline/1","timebase":{"numerator":24,"denominator":0},"tracks":[]}`)
	refused(t, proj, []string{"save", "--prompt", "make it", "-m", "bad timeline", "--change", "test"}, ".v2/timeline.json", "denominator")
}

func TestSaveRejectsUnknownTimelineFields(t *testing.T) {
	proj := t.TempDir()
	newProject(t, proj)
	put(t, proj, ".v2/timeline.json", `{"schema":"v2.timeline/1","timebase":{"numerator":24,"denominator":1},"tracks":[],"future_field":true}`)
	refused(t, proj, []string{"save", "--prompt", "make it", "-m", "unknown field", "--change", "test"}, "unknown field")
}

func TestSaveRejectsTimelineReferenceToMissingMedia(t *testing.T) {
	proj := t.TempDir()
	newProject(t, proj)
	put(t, proj, ".v2/timeline.json", `{
  "schema":"v2.timeline/1",
  "timebase":{"numerator":24,"denominator":1},
  "tracks":[{"id":"v1","kind":"video","items":[{
    "id":"missing","asset":"assets/imported/not-there.mp4",
    "timeline_range":{"start":{"numerator":0,"denominator":1},"duration":{"numerator":1,"denominator":1}},
    "source_range":{"start":{"numerator":0,"denominator":1},"duration":{"numerator":1,"denominator":1}}
  }]}]
}`)
	refused(t, proj, []string{"save", "--prompt", "make it", "-m", "missing media", "--change", "test"}, "missing media path")
}

func TestDoctorValidatesCurrentTimeline(t *testing.T) {
	proj := t.TempDir()
	newProject(t, proj)
	put(t, proj, ".v2/timeline.json", `{
  "schema":"v2.timeline/1",
  "timebase":{"numerator":24,"denominator":1},
  "tracks":[{"id":"v1","kind":"video","items":[{
    "id":"clip-1","asset":"assets/imported/clip.mp4",
    "timeline_range":{"start":{"numerator":0,"denominator":1},"duration":{"numerator":1,"denominator":1}},
    "source_range":{"start":{"numerator":0,"denominator":1},"duration":{"numerator":1,"denominator":1}}
  }]}]
}`)
	writeRandom(t, filepath.Join(proj, "assets/imported/clip.mp4"), 1<<10)
	if out := mustRun(t, proj, nil, "doctor"); !strings.Contains(out, "1 clip(s)") {
		t.Fatalf("doctor output = %q", out)
	}
}

func TestDoctorDoesNotRewriteTimeline(t *testing.T) {
	proj := t.TempDir()
	newProject(t, proj)
	raw := `{
  "schema":"v2.timeline/1",
  "timebase":{"numerator":48000,"denominator":2000},
  "tracks":[],
  "markers":[{"id":"m1","at":{"numerator":24,"denominator":2},"name":"title"}]
}`
	put(t, proj, ".v2/timeline.json", raw)
	before := read(t, filepath.Join(proj, ".v2/timeline.json"))
	if out := mustRun(t, proj, nil, "doctor"); !strings.Contains(out, "0 track(s)") {
		t.Fatalf("doctor output = %q", out)
	}
	if got := read(t, filepath.Join(proj, ".v2/timeline.json")); got != before {
		t.Fatalf("doctor rewrote timeline:\nbefore %s\nafter %s", before, got)
	}
}
