package e2e

import (
	"strings"
	"testing"
)

func TestFolders(t *testing.T) {
	site, env := newSite(t)
	proj := t.TempDir()
	newProject(t, proj)
	put(t, proj, "src/edit.txt", "a")
	save(t, proj, "-m", "first", "--change", "title card")
	mustRun(t, proj, env, "login")
	if out, code := v2(t, proj, env, "folders", "move", "Clients"); code != 1 || !strings.Contains(out, "Run v2 push first") {
		t.Fatalf("move before any push: exit %d: %s", code, out)
	}
	if out, code := v2(t, proj, env, "folders", "remove"); code != 1 || !strings.Contains(out, "Run v2 push first") {
		t.Fatalf("remove before any push: exit %d: %s", code, out)
	}
	mustRun(t, proj, env, "push")
	link := "https://site.test/v/demo"
	for _, step := range []struct {
		args       []string
		want, file string
	}{
		{[]string{"folders"}, "You have no folders on v2.video yet", ""},
		{[]string{"folders", "move", "Clients"}, "made the folder Clients and moved this video into it: " + link, "Clients"},
		{[]string{"folders"}, "* Clients (1 video)\nThis video is in Clients.", "Clients"},
		{[]string{"folders", "move", "Clients"}, "already in Clients: " + link, "Clients"},
		{[]string{"folders", "move", "Drafts"}, "made the folder Drafts and moved this video into it", "Drafts"},
		{[]string{"folders", "move", "  clients "}, "moved to Clients: " + link, "Clients"},
		{[]string{"folders"}, "* Clients (1 video)\n  Drafts (0 videos)\nThis video is in Clients.", "Clients"},
		{[]string{"folders", "remove"}, "taken out of its folder: " + link, ""},
		{[]string{"folders", "remove"}, "not in a folder: " + link, ""},
		{[]string{"folders"}, "This video isn't in a folder.", ""},
	} {
		out := mustRun(t, proj, env, step.args...)
		site.mu.Lock()
		file, folders := site.filed["vid1"], len(site.folders)
		site.mu.Unlock()
		if !strings.Contains(out, step.want) || file != step.file {
			t.Fatalf("%v: site has it in %q: %s", step.args, file, out)
		}
		if folders > 2 {
			t.Fatalf("%v made a near-duplicate folder: %d folders", step.args, folders)
		}
	}

	for _, step := range []struct {
		args []string
		want string
	}{
		{[]string{"Clients", "Long Form"}, "made the folder Long Form and moved this video to Clients / Long Form: " + link},
		{[]string{"Clients", "Long Form", "Interviews", "2026"}, "made the folder Interviews / 2026 and moved this video to Clients / Long Form / Interviews / 2026: " + link},
	} {
		out := mustRun(t, proj, env, append([]string{"folders", "move"}, step.args...)...)
		if !strings.Contains(out, step.want) {
			t.Fatalf("%v: %s", step.args, out)
		}
	}
	// A folder counts what the folders inside it hold.
	if out := mustRun(t, proj, env, "folders"); !strings.Contains(out, "  Clients (1 video)\n") || !strings.Contains(out, "* Clients / Long Form / Interviews / 2026 (1 video)") {
		t.Fatal(out)
	}

	// A slash is part of the one name it's in, and only the folder the video is in is marked.
	mustRun(t, proj, env, "folders", "move", "Clients", "Reels")
	for _, name := range []string{"Clients/Reels", "Clients / Reels"} {
		if out := mustRun(t, proj, env, "folders", "move", name); !strings.Contains(out, "made the folder "+name+" and moved this video into it") {
			t.Fatalf("move %q: %s", name, out)
		}
	}
	if out := mustRun(t, proj, env, "folders"); !strings.Contains(out, "  Clients / Reels (0 videos)\n") || strings.Count(out, "* Clients / Reels (1 video)\n") != 1 || strings.Count(out, "*") != 1 {
		t.Fatal(out)
	}

	carol := orgPerson(t, site, "Carol", "")
	refusedAs(t, proj, carol, []string{"folders", "move", "Clients"}, "you can't read it")
}

func TestPushIntoAFolder(t *testing.T) {
	site, env := cloneSite(t)
	proj := t.TempDir()
	newProject(t, proj)
	put(t, proj, "src/edit.txt", "a")
	save(t, proj, "-m", "first", "--change", "title card")
	if out, code := v2(t, proj, env, "push", "--folder", " "); code != 1 || !strings.Contains(out, "give the folder a name") {
		t.Fatalf("push with a blank folder name: exit %d: %s", code, out)
	}
	site.mu.Lock()
	pushes := len(site.pushes)
	site.mu.Unlock()
	if pushes != 0 {
		t.Fatalf("a blank folder name should stop the push before it uploads, got %d pushes", pushes)
	}
	out := mustRun(t, proj, env, "push", "--folder", "Clients")
	if !strings.Contains(out, "pushed v1: https://site.test/v/demo\nmade the folder Clients and moved this video into it") {
		t.Fatalf("push --folder: %s", out)
	}
	if out := mustRun(t, proj, env, "push", "--folder", "Clients"); !strings.Contains(out, "already in Clients") {
		t.Fatalf("second push --folder: %s", out)
	}
	site.mu.Lock()
	filed, folders := site.filed["vid1"], len(site.folders)
	site.foldersDown = true
	site.mu.Unlock()
	if filed != "Clients" || folders != 1 {
		t.Fatalf("site has it in %q with %d folders", filed, folders)
	}
	refusedAs(t, proj, env, []string{"push", "--folder", "Clients"}, "pushed, but not moved to the folder. Run v2 folders move again: can't reach v2.video")
}
