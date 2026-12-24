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

	mustRun(t, proj, env, "folders", "move", "Clients", "Long Form", "Interviews")
	if out := mustRun(t, proj, env, "folders"); !strings.Contains(out, "* Clients / Long Form / Interviews (1 video)") {
		t.Fatal(out)
	}

	site.mu.Lock()
	site.notOwner = true
	site.mu.Unlock()
	if out, code := v2(t, proj, env, "folders", "move", "Clients"); code != 1 || !strings.Contains(out, "you can't read it") {
		t.Fatalf("someone else's video: exit %d: %s", code, out)
	}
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
	defer site.mu.Unlock()
	if site.filed["vid1"] != "Clients" || len(site.folders) != 1 {
		t.Fatalf("site has it in %q with folders %v", site.filed["vid1"], site.folders)
	}
}
