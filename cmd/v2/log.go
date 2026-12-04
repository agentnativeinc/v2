package main

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/agentnativeinc/v2/internal/gitx"
)

// runLog prints every version, newest first: its title, the prompts and model, what changed,
// which recipe files changed and which binaries were added, changed or removed.
func runLog(dir string) error {
	dir, err := findProject(dir)
	if err != nil {
		return err
	}
	versions, err := listVersions(dir)
	if err != nil {
		return err
	}
	by := whose(dir)
	if by != "" {
		by = "  (" + by + ")"
	}
	refs, branch := versionRefs(dir), currentBranch(dir)
	// A branch's first version is compared with main's version it started from.
	start := ""
	if fork := branchConfig(dir, branch, "fork"); branch != "main" && fork != "" {
		start = "refs/tags/v" + fork
	}
	for i, v := range slices.Backward(versions) {
		if i < len(versions)-1 {
			fmt.Println()
		}
		prev := start
		if i > 0 {
			prev = refs + versions[i-1]
		}
		if err := printVersion(dir, versionName(branch, v), refs+v, prev, by); err != nil {
			return err
		}
	}
	if branch != "main" {
		if len(versions) > 0 {
			fmt.Println()
		}
		if len(versions) == 0 {
			fmt.Printf("no versions on %s yet; run `v2 save`\n", branch)
		}
		if start != "" {
			fmt.Printf("%s started from main's %s; `v2 switch main` shows main's versions\n", branch, strings.TrimPrefix(start, "refs/tags/"))
		}
		return nil
	}
	return printOwners(dir, len(versions) > 0)
}

// printOwners prints, in the folder of someone added to the video, the owner's versions it holds,
// newest first, named V1, V2, ... as the owner numbers them. gap says something was printed before.
func printOwners(dir string, gap bool) error {
	if lineFork(dir) == 0 {
		if !gap {
			fmt.Println("no versions yet; run `v2 save`")
		}
		return nil
	}
	numbers, err := numbersUnder(dir, mainRefs)
	if err != nil {
		return err
	}
	for i, n := range slices.Backward(numbers) {
		if gap || i < len(numbers)-1 {
			fmt.Println()
		}
		prev := ""
		if i > 0 {
			prev = mainRefs + tagOf(numbers[i-1])
		}
		if err := printVersion(dir, fmt.Sprintf("V%d", n), mainRefs+tagOf(n), prev, "  (the owner's)"); err != nil {
			return err
		}
	}
	return nil
}

// printVersion prints the version at rev as name, and its media changes since prev ("" for the first
// version: everything is added). by ends its first line.
func printVersion(dir, name, rev, prev, by string) error {
	info, err := commitAt(dir, rev)
	if err != nil {
		return err
	}
	recipe, err := recipeChanges(dir, rev, prev)
	if err != nil {
		return err
	}
	now, err := assetsAt(dir, rev)
	if err != nil {
		return err
	}
	before := map[string]asset{}
	if prev != "" {
		if before, err = assetsAt(dir, prev); err != nil {
			return err
		}
	}
	switch {
	case info.From != nil && info.From.Branch != "":
		by += fmt.Sprintf("  (from %s v%d)", info.From.Branch, info.From.N)
	case info.From != nil:
		by += fmt.Sprintf("  (from %s's v%d)", info.From.By, info.From.N)
	}
	fmt.Printf("%s  %s  %s%s\n", name, savedTime(info.SavedAt), info.Message, by)
	if len(info.Prompts) > 0 {
		fmt.Printf("    prompts:  \"%s\"\n", strings.Join(info.Prompts, `" ; "`))
	}
	if info.Model != "" {
		fmt.Printf("    model:    %s\n", info.Model)
	}
	fmt.Printf("    changes:  %s\n", describe(info.Changes))
	fmt.Printf("    recipe:   %s\n", orNone(recipe))
	fmt.Printf("    assets:   %s\n", orNone(assetChanges(before, now)))
	if info.Assemble != "" {
		fmt.Printf("    assemble: %s\n", info.Assemble)
	}
	if info.Render != "" {
		fmt.Printf("    render:   %s\n", info.Render)
	}
	return nil
}

// savedTime is a version's saved_at as log shows it: "2026-12-05 10:04:00 UTC".
func savedTime(savedAt string) string {
	return strings.Replace(strings.TrimSuffix(savedAt, "Z"), "T", " ", 1) + " UTC"
}

// recipeChanges lists text files changed since version prev ("" for the first version) by version v,
// e.g. "M src/Video.tsx", leaving out v2's own files. A version that combined a catch-up has two parents,
// so it is compared with prev rather than with its parents.
func recipeChanges(dir, v, prev string) ([]string, error) {
	args := []string{"diff-tree", "--root", "--no-commit-id", "-r", "--name-status", v}
	if prev != "" {
		args = []string{"diff-tree", "-r", "--name-status", prev, v}
	}
	out, err := gitx.Run(dir, append(args, "--", ".", ":(exclude).v2")...)
	if err != nil {
		return nil, err
	}
	var lines []string
	for line := range strings.SplitSeq(strings.TrimSpace(out), "\n") {
		if line != "" {
			lines = append(lines, strings.Replace(line, "\t", " ", 1))
		}
	}
	return lines, nil
}

// assetChanges lists media added, changed or removed between two assets.json maps, like "+ out/new.mp4".
func assetChanges(before, now map[string]asset) []string {
	var lines []string
	for _, path := range slices.Sorted(maps.Keys(now)) {
		old, existed := before[path]
		if !existed {
			lines = append(lines, "+ "+path)
		} else if old.Sha256 != now[path].Sha256 {
			lines = append(lines, "M "+path)
		}
	}
	for _, path := range slices.Sorted(maps.Keys(before)) {
		if _, kept := now[path]; !kept {
			lines = append(lines, "- "+path)
		}
	}
	return lines
}

func orNone(lines []string) string {
	if len(lines) == 0 {
		return "(none)"
	}
	return strings.Join(lines, ", ")
}
