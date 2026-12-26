package main

// What a merge of a branch into main changes, and the checks that a merge on v2.video is the branch's
// newest version and nothing else.

import (
	"cmp"
	"errors"
	"fmt"
	"os"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/agentnativeinc/v2/internal/gitx"
	"golang.org/x/text/unicode/norm"
)

// plain is s with the control characters a terminal acts on written out, so text from a branch can't
// erase or redraw the lines of a review around it. Newlines and tabs are kept: they lay the review out.
func plain(s string) string {
	if !strings.ContainsFunc(s, hidden) {
		return s
	}
	var b strings.Builder
	for _, r := range s {
		if hidden(r) {
			b.WriteString(strings.Trim(strconv.QuoteRune(r), "'"))
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

// hidden says whether r is a control character that doesn't lay text out.
func hidden(r rune) bool { return unicode.IsControl(r) && r != '\n' && r != '\t' }

// writeChanges writes what a merge changes since this folder's main version here: every file, the
// render command, the lockfiles' packages, and what changes inside the files that can run commands.
func writeChanges(w *strings.Builder, dir string, changed changes, here int) {
	fmt.Fprintf(w, "\nfiles it changes, compared with main's V%d:\n", here)
	for _, f := range changed.files {
		// A removed file may be one main got from another branch since this one started.
		if p, removed := strings.CutPrefix(f, "- "); removed {
			if v := addedIn(dir, p, here); v != "" {
				f += "   <- " + v + " added it; merging this removes it"
			}
		}
		fmt.Fprintf(w, "  %s\n", f)
	}
	if changed.assemble != "" {
		fmt.Fprintf(w, "\nthe command that renders the video changes, and the agent runs it:\n  %s\n", changed.assemble)
	}
	if changed.locks != "" {
		fmt.Fprintf(w, "\npackages the lockfiles change (installing fetches these and runs their install scripts):\n%s", changed.locks)
	}
	if len(changed.risky) > 0 {
		fmt.Fprintf(w, "\nwhat changes inside the files that can run commands:\n%s", changed.riskyDiff)
	}
}

// addedIn names main's version, up to here, that added the file at p, and the branch version it was
// when merged from one: "V3 (merged from a branch's v2)". "" when here doesn't have it.
func addedIn(dir, p string, here int) string {
	first := 0
	for n := here; n >= 1 && hasFile(dir, tagOf(n), p); n-- {
		first = n
	}
	if first == 0 {
		return ""
	}
	if info, err := commitAt(dir, tagOf(first)); err == nil && info.From != nil {
		return fmt.Sprintf("V%d (merged from %s)", first, info.From.name())
	}
	return fmt.Sprintf("V%d", first)
}

// hasFile says whether version rev has the file at p, code or media.
func hasFile(dir, rev, p string) bool {
	if _, err := gitx.Run(dir, "cat-file", "-e", rev+":"+p); err == nil {
		return true
	}
	media, err := assetsAt(dir, rev)
	_, ok := media[p]
	return err == nil && ok
}

// dropRefs deletes the refs under prefix.
func dropRefs(dir, prefix string) error {
	refs, err := gitx.Run(dir, "for-each-ref", "--format=%(refname)", prefix)
	for ref := range strings.FieldsSeq(refs) {
		if _, err := gitx.Run(dir, "update-ref", "-d", ref); err != nil {
			return err
		}
	}
	return err
}

// checkVersions refuses versions of branch name that weren't pushed with v2.
func checkVersions(name string, versions []siteVersion) error {
	for _, v := range versions {
		if v.Commit == "" || !validSum.MatchString(v.Bundle) {
			return fmt.Errorf("%s v%d on v2.video wasn't pushed with v2, so it can't be brought in", name, v.N)
		}
	}
	return nil
}

// pushedVersions is b's versions, refused unless each was pushed with v2 (see checkVersions).
func (b siteBranch) pushedVersions(name string) ([]siteVersion, error) {
	versions := make([]siteVersion, 0, len(b.Versions))
	for _, v := range b.Versions {
		versions = append(versions, v.siteVersion)
	}
	return versions, checkVersions(name, versions)
}

// sameMerge fails unless the commit at merged is the merge of a branch's versions 1..upTo that v2
// builds when it pushes them (ready.go): rebuilt here from those versions, fetched under into, as main's
// version n on parent, it must have the same files and commit.json, and parent as its only parent.
// Anything else would bring in files, prompts or commands, or leave out versions, that no review showed:
// that is errNotTheMerge, and any other error is git's or the disk's.
func sameMerge(dir, into string, upTo, n int, merged, parent string) error {
	tmp, err := os.MkdirTemp("", "v2merge")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(tmp) }()
	gitDir, err := gitx.Run(dir, "rev-parse", "--absolute-git-dir")
	if err != nil {
		return err
	}
	b := pushBuild{dir: dir, tmp: tmp, gitDir: strings.TrimSpace(gitDir), refs: into}
	repo, err := b.readyRepo()
	if err != nil {
		return err
	}
	want, err := gitx.Run(dir, "rev-parse", parent+"^{commit}")
	if err != nil {
		return err
	}
	rebuilt, err := b.merge(repo, upTo, strings.TrimSpace(want), n)
	if err != nil {
		return err
	}
	wantTree, err := gitx.Run(repo, "rev-parse", rebuilt+"^{tree}")
	if err != nil {
		return err
	}
	tree, err := gitx.Run(dir, "rev-parse", merged+"^{tree}")
	if err != nil {
		return err
	}
	parents, err := gitx.Run(dir, "rev-parse", merged+"^@")
	if err != nil {
		return err
	}
	if tree != wantTree || parents != want {
		return errNotTheMerge
	}
	return nil
}

var errNotTheMerge = errors.New("not the merge it claims to be")

// checkMerges refuses any of main's versions, fetched as ref(n), that was merged on v2.video from a
// branch (cli:branches says which) unless it is that branch's newest version on main's version before
// it, as `v2 merge` reviews it: a changed v2 could otherwise put files in a merge that no review showed.
func checkMerges(c *cloner, versions []siteVersion, ref func(n int) string) error {
	if len(versions) == 0 {
		return nil
	}
	var branches []branchSummary
	if err := c.l.call("query", "cli:branches", c.l.authed(map[string]any{"videoId": c.videoID}), &branches); err != nil {
		return err
	}
	for _, s := range branches {
		main := int(s.MergedAs)
		if main == 0 || !slices.ContainsFunc(versions, func(v siteVersion) bool { return int(v.N) == main }) {
			continue
		}
		into, err := c.fetchBranch(s.Name)
		if err != nil {
			return versionError{s.MergedAs, err}
		}
		err = sameMerge(c.dir, into, int(s.LatestN), main, ref(main), ref(main-1))
		if e := dropRefs(c.dir, into); e != nil {
			return e
		}
		if errors.Is(err, errNotTheMerge) {
			return versionError{s.MergedAs, fmt.Errorf("V%d on v2.video was merged from %s v%d, but it isn't that version on V%d, so it can't be brought in. Tell the user: it may hold files nobody reviewed", main, s.Name, int(s.LatestN), main-1)}
		}
		if err != nil {
			return versionError{s.MergedAs, err}
		}
	}
	return nil
}

// fetchBranch fetches every version of branch name on v2.video under refs/v2/merging/<name>/, which it
// returns, and the branch itself.
func (c *cloner) fetchBranch(name string) (string, error) {
	b, err := askBranch(c.l, c.videoID, name)
	if err != nil {
		return "", err
	}
	versions, err := b.pushedVersions(name)
	if err != nil {
		return "", err
	}
	into := "refs/v2/merging/" + name + "/"
	return into, c.fetchHistory(versions, branchRefs+name+"/", into)
}

// changes is what a version changes since another: every file, those that can run commands first and
// marked, the risky ones' pathspecs, those of them stored as binaries, and what changed inside them.
type changes struct {
	files, risky, binary []string
	riskyDiff, locks     string
	// assemble is the render command's change, "" when it doesn't change.
	assemble string
}

// addRisky notes the file at p that can run commands: refused when it's stored as a binary, summed up
// when it's a lockfile, and otherwise diffed.
func (ch *changes) addRisky(dir, from, rev, p string, media, link bool) {
	if media {
		ch.binary = append(ch.binary, p)
		return
	}
	if slices.Contains(lockNames, folded(path.Base(p))) && !link {
		if summary, ok := lockSummary(dir, from, rev, p); ok {
			ch.locks += p + ":\n" + summary
			return
		}
	}
	ch.risky = append(ch.risky, ":(literal)"+p)
}

// changedFiles lists what rev changes since from, code and media, with the files that can run commands
// when an agent or editor opens the folder first and marked, and what changed inside those.
func changedFiles(dir, from, rev string) (changes, error) {
	// --raw gives each file's modes: a symlink (120000) is flagged whatever its name.
	out, err := gitx.Run(dir, "diff", "--raw", "--no-renames", "-z", from, rev)
	if err != nil {
		return changes{}, err
	}
	var ch changes
	var files []string
	links := map[string]bool{}
	fields := gitx.SplitZ(out)
	for i := 0; i+1 < len(fields); i += 2 {
		meta, p := strings.Fields(fields[i]), fields[i+1]
		if len(meta) < 5 {
			continue
		}
		if meta[0] == ":120000" || meta[1] == "120000" {
			links[p] = true
		} else if p == commitFile || p == assetsFile {
			continue
		}
		files = append(files, cmp.Or(map[string]string{"A": "+", "D": "-"}[meta[4]], meta[4])+" "+p)
	}
	was, err := assetsAt(dir, from)
	if err != nil {
		return changes{}, err
	}
	now, err := assetsAt(dir, rev)
	if err != nil {
		return changes{}, err
	}
	files = append(files, assetChanges(was, now)...)
	assemble, runByRender, err := renderCommand(dir, from, rev)
	if err != nil {
		return changes{}, err
	}
	ch.assemble = assemble
	imported, err := importedBy(dir, from, rev)
	if err != nil {
		return changes{}, err
	}
	if len(files) == 0 {
		ch.files = []string{"(none)"}
		return ch, nil
	}
	var rest []string
	for _, f := range files {
		p := f[strings.IndexByte(f, ' ')+1:]
		if strings.ContainsFunc(p, unicode.IsControl) { // a newline in a name could pass for another line of the list
			f = f[:2] + strconv.Quote(p)
		}
		how := runsHowHere(p, runByRender[p], imported[folded(p)], links[p])
		if how != "" {
			ch.files = append(ch.files, f+"   <- "+how)
			_, media := now[p]
			ch.addRisky(dir, from, rev, p, media, links[p])
		} else {
			rest = append(rest, f)
		}
	}
	ch.files = append(ch.files, rest...)
	if len(ch.risky) > 0 {
		args := append([]string{"diff", "--no-color", "--no-ext-diff", "--no-textconv", "--text", "--no-renames", from, rev, "--"}, ch.risky...)
		if ch.riskyDiff, err = gitx.Run(dir, args...); err != nil {
			return changes{}, err
		}
	}
	return ch, nil
}

// importRef is an import in an agent's instructions: `@docs/house-style.md`, a path after an @ that
// starts the line or follows a space, with `\ ` for a space in it. This is Claude Code's own pattern.
var importRef = regexp.MustCompile(`(?:^|\s)@((?:[^\s\\]|\\ )+)`)

// importedBy is every file in from or rev that an instruction file there imports, and the files those
// import, five deep as Claude Code reads them, keyed by their folded paths. An import is from the
// importing file's real folder, following the version's symlinks; one outside the project or from home
// isn't the project's. Imports in code are counted too, which only marks more.
func importedBy(dir string, revs ...string) (map[string]bool, error) {
	imported := map[string]bool{}
	for _, rev := range revs {
		if err := importedIn(dir, rev, imported); err != nil {
			return nil, err
		}
	}
	return imported, nil
}

// importedIn adds what rev's instruction files import to imported.
func importedIn(dir, rev string, imported map[string]bool) error {
	entries, err := lsTree(dir, rev)
	if err != nil {
		return err
	}
	tree := map[string]treeEntry{} // folded path -> entry
	var next []string
	for _, e := range entries {
		tree[folded(e.path)] = e
		if instructions(e.path) {
			next = append(next, e.path)
		}
	}
	link := func(p string) (string, bool) {
		e, ok := tree[folded(p)]
		if !ok || e.mode != "120000" {
			return "", false
		}
		target, _ := gitx.Run(dir, "cat-file", "blob", e.object)
		return target, true
	}
	// A symlinked instruction file is read, and imports, from where it points, which is the
	// instructions too.
	for i, p := range next {
		if r := realPath(p, link); r != p && r != "" {
			imported[folded(r)] = true
			next[i] = r
		}
	}
	for depth := 0; depth < 5 && len(next) > 0; depth++ {
		var found []string
		for _, p := range next {
			e, ok := tree[folded(p)]
			if !ok {
				continue
			}
			text, _ := gitx.Run(dir, "cat-file", "blob", e.object)
			for _, ref := range importsOf(p, text) {
				target := realPath(ref, link)
				if target != "" && !imported[folded(target)] {
					imported[folded(target)] = true
					found = append(found, target)
				}
			}
		}
		next = found
	}
	return nil
}

// instructions says whether an agent reads the file at p as instructions, which can import others:
// the list's, at any depth and inside .claude too, and every file in a .claude/rules folder.
func instructions(p string) bool {
	parts := strings.Split(folded(p), "/")
	i := slices.Index(parts, ".claude")
	return runsHow(p) == followsHow || slices.Contains(agentNames, parts[len(parts)-1]) || i >= 0 && i+2 < len(parts) && parts[i+1] == "rules"
}

// importsOf is the paths the instructions at p, text, import, from p's folder and not yet through
// symlinks: each cut at its first # and with `\ ` read as a space, as Claude Code reads it, and also
// without punctuation that ends a sentence, which only marks more.
func importsOf(p, text string) []string {
	var paths []string
	for _, m := range importRef.FindAllStringSubmatch(text, -1) {
		ref, _, _ := strings.Cut(m[1], "#")
		ref = strings.ReplaceAll(ref, `\ `, " ")
		if ref == "" || strings.HasPrefix(ref, "~") || strings.HasPrefix(ref, "/") {
			continue
		}
		paths = append(paths, path.Dir(p)+"/"+ref)
		if trimmed := strings.TrimRight(ref, ".,;:)]`'\""); trimmed != ref && trimmed != "" {
			paths = append(paths, path.Dir(p)+"/"+trimmed)
		}
	}
	return paths
}

// realPath is where p leads in a version, each part read in turn and each symlink on the way followed
// as the disk would follow it (link gives a symlink's target), or "" when it leads outside the project.
func realPath(p string, link func(string) (string, bool)) string {
	var done []string
	todo := strings.Split(p, "/")
	for hops := 0; len(todo) > 0; {
		part := todo[0]
		todo = todo[1:]
		switch part {
		case "", ".":
			continue
		case "..":
			if len(done) == 0 {
				return ""
			}
			done = done[:len(done)-1]
			continue
		}
		if target, ok := link(strings.Join(append(done, part), "/")); ok {
			if hops++; hops > 40 || strings.HasPrefix(target, "/") {
				return ""
			}
			todo = append(strings.Split(target, "/"), todo...)
			continue
		}
		done = append(done, part)
	}
	return strings.Join(done, "/")
}

// renderCommand says how rev's commit.json changes the command that renders the video since from, as
// "old" -> "new" or "" when it doesn't, and names the files either version's command runs. A
// collaborator's save can set the command with --assemble, and a merge keeps it, so the review shows
// it, and what changes in the files it runs, like a file that can run commands.
func renderCommand(dir, from, rev string) (string, map[string]bool, error) {
	was, err := commitAt(dir, from)
	if err != nil {
		return "", nil, err
	}
	now, err := commitAt(dir, rev)
	if err != nil {
		return "", nil, err
	}
	runs := map[string]bool{}
	for _, command := range []string{was.Assemble, now.Assemble} {
		for word := range strings.FieldsSeq(command) {
			// A word of the command names a file as the shell reads it: quoted, or against the folder.
			runs[strings.TrimPrefix(strings.Trim(word, `"'();&|`), "./")] = true
		}
	}
	if was.Assemble == now.Assemble {
		return "", runs, nil
	}
	return fmt.Sprintf("%q -> %q", was.Assemble, now.Assemble), runs, nil
}

// The files that can run commands on this computer when an agent, editor or package manager opens the
// folder, and what each does. The site marks the same ones, with the same test cases.
var (
	// Settings folders and files, at any depth: their hooks, servers, tasks and containers run commands.
	settingsNames = []string{".claude", ".mcp.json", ".codex", ".cursor", ".vscode", ".zed", ".idea", ".envrc", ".gemini", ".grok", ".agents", ".claude-plugin", ".env", ".devcontainer", ".devcontainer.json"}
	// Under .github at the top: Copilot's skills, agents, hooks, settings and servers.
	githubNames = []string{"skills", "agents", "hooks", "copilot", "mcp.json"}
	// Instructions an agent follows, at any depth.
	agentNames = []string{"agents.md", "agents.override.md", "agent.md", "claude.md", "claude.local.md", "gemini.md", ".cursorrules", ".windsurfrules"}
	// Package managers' files, at any depth: installing runs what they say.
	packageNames = []string{"package.json", ".npmrc", ".yarnrc", ".yarnrc.yml", "bunfig.toml", ".pnpmfile.cjs", "pnpm-workspace.yaml"}
	// Lockfiles, at any depth: installing fetches the packages they pin and runs their install scripts.
	lockNames = []string{"package-lock.json", "npm-shrinkwrap.json", "yarn.lock", "pnpm-lock.yaml", "bun.lock", "bun.lockb"}
	// mise's settings, at any depth: its hooks run when a shell enters the folder.
	shellNames = []string{"mise.toml", ".mise.toml", "mise.local.toml", ".mise.local.toml"}
)

// followsHow is how an agent's instructions run commands.
const followsHow = "instructions an agent working here follows, which can tell it to run commands"

// runsHowHere is runsHow for a file of this project, which the render command may run (byRender), the
// agent's instructions may import (imported), and which may be a symlink (link).
func runsHowHere(p string, byRender, imported, link bool) string {
	switch how := runsHow(p); {
	case link:
		return "a shortcut (symlink): what it points to is read as if it were here, and can run commands"
	case how != "":
		return how
	case byRender:
		return "the command that renders the video runs it, and the agent runs that command"
	case imported:
		return "an agent's instructions import it, so the agent follows it too, and it can tell it to run commands"
	}
	return ""
}

// runsHow says how the file at p can run commands on this computer without anyone choosing to run it,
// or "" when it can't. Names are compared folded, so .Claude, .vſcode and bunﬁg.toml match.
func runsHow(p string) string {
	parts := strings.Split(folded(p), "/")
	name := parts[len(parts)-1]
	in := func(names []string) func(string) bool {
		return func(part string) bool { return slices.Contains(names, part) }
	}
	under := func(dirs ...string) bool {
		return len(parts) > len(dirs) && slices.Equal(parts[:len(dirs)], dirs)
	}
	switch {
	case slices.ContainsFunc(parts, in(settingsNames)), len(parts) > 1 && parts[0] == ".github" && in(githubNames)(parts[1]):
		return "can run commands on this computer when an agent or editor opens the folder"
	case in(agentNames)(name) || len(parts) == 2 && under(".github") && name == "copilot-instructions.md",
		len(parts) == 3 && under(".github", "instructions") && strings.HasSuffix(name, ".instructions.md"):
		return followsHow
	case in(packageNames)(name) || under(".yarn", "releases") || under(".yarn", "plugins"):
		return "installing its packages can run commands on this computer"
	case in(lockNames)(name):
		return "installing its packages fetches what it pins and runs their install scripts"
	case in(shellNames)(name):
		return "can run commands on this computer when a shell enters the folder"
	case name == ".gitattributes":
		return "tells git how to show and change files, which can hide what changed or run commands"
	case parts[0] == ".v2" && len(parts) == 2 && name == "config.json":
		return "holds the command that renders the video, which the agent runs"
	}
	return ""
}

// folded is s as names are compared: NFKC-normalized, then each letter lowercased on its own. NFKC
// makes ﬁ fi, ﬆ st, ſ s and fullwidth letters plain, so every name the Mac's disk opens as one of the
// list folds to it (and a few it doesn't, which only flags more). The site folds the same way.
func folded(s string) string {
	return strings.Map(unicode.ToLower, norm.NFKC.String(s))
}
