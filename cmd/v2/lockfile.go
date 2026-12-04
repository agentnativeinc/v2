package main

// A lockfile's diff is thousands of lines nobody reads. The review shows what matters instead: each
// package added, removed or changed, with its version, where it comes from and its checksum, and which
// ones run an install script.

import (
	"encoding/json"
	"fmt"
	"maps"
	"path"
	"slices"
	"strings"

	"github.com/agentnativeinc/v2/internal/gitx"
)

// lockPackage is what a lockfile pins for one package: its fields by name (version, resolved,
// integrity and the like), and whether it runs an install script.
type lockPackage struct {
	fields  map[string]string
	scripts bool
}

// lockSummary says what rev changes in the lockfile at p since from, or ok false when it can't read
// the lockfile's format, so the review shows the full diff instead.
func lockSummary(dir, from, rev, p string) (string, bool) {
	read := func(at string) (map[string]lockPackage, bool) {
		text, err := gitx.Run(dir, "show", at+":"+p)
		if err != nil {
			return map[string]lockPackage{}, true // not in that version
		}
		return parseLock(folded(path.Base(p)), text)
	}
	was, okWas := read(from)
	now, okNow := read(rev)
	if !okWas || !okNow {
		return "", false
	}
	var b strings.Builder
	for _, k := range slices.Sorted(maps.Keys(now)) {
		old, had := was[k]
		pkg := now[k]
		runs := ""
		if pkg.scripts && (!had || !old.scripts) {
			runs = "   <- runs an install script"
		}
		switch {
		case !had:
			fmt.Fprintf(&b, "  + %s %s%s\n", k, describeFields(pkg.fields), runs)
		case !maps.Equal(old.fields, pkg.fields) || runs != "":
			var diff []string
			for _, f := range slices.Sorted(maps.Keys(joinKeys(old.fields, pkg.fields))) {
				if old.fields[f] != pkg.fields[f] {
					diff = append(diff, fmt.Sprintf("%s %q -> %q", f, old.fields[f], pkg.fields[f]))
				}
			}
			fmt.Fprintf(&b, "  ~ %s %s%s\n", k, strings.Join(diff, ", "), runs)
		}
	}
	for _, k := range slices.Sorted(maps.Keys(was)) {
		if _, has := now[k]; !has {
			fmt.Fprintf(&b, "  - %s %s\n", k, describeFields(was[k].fields))
		}
	}
	if b.Len() == 0 {
		return "  no package changes its version, source or checksum\n", true
	}
	return b.String(), true
}

func describeFields(fields map[string]string) string {
	out := make([]string, 0, len(fields))
	for _, f := range slices.Sorted(maps.Keys(fields)) {
		out = append(out, fmt.Sprintf("%s %q", f, fields[f]))
	}
	return strings.Join(out, ", ")
}

func joinKeys(a, b map[string]string) map[string]string {
	all := maps.Clone(a)
	maps.Copy(all, b)
	return all
}

// parseLock reads the packages a lockfile named name pins, or ok false for a format it doesn't know.
func parseLock(name, text string) (map[string]lockPackage, bool) {
	switch name {
	case "package-lock.json", "npm-shrinkwrap.json":
		return npmLock(text)
	case "bun.lock":
		return bunLock(text)
	case "yarn.lock":
		return indentedLock(text, "", 0)
	case "pnpm-lock.yaml":
		return indentedLock(text, "packages:", 2)
	}
	return nil, false
}

// npmLock reads npm's lockfile from version 2 on: every package under "packages", keyed by where it
// installs. Version 1 has no "packages" and isn't read.
func npmLock(text string) (map[string]lockPackage, bool) {
	var lock struct {
		Packages map[string]struct {
			Version          string `json:"version"`
			Resolved         string `json:"resolved"`
			Integrity        string `json:"integrity"`
			Link             bool   `json:"link"`
			HasInstallScript bool   `json:"hasInstallScript"`
		} `json:"packages"`
	}
	if json.Unmarshal([]byte(text), &lock) != nil || lock.Packages == nil {
		return nil, false
	}
	out := map[string]lockPackage{}
	for k, p := range lock.Packages {
		if k == "" {
			continue // the project itself
		}
		f := map[string]string{"version": p.Version, "resolved": p.Resolved, "integrity": p.Integrity}
		if p.Link {
			f["link"] = "true"
		}
		maps.DeleteFunc(f, func(_, v string) bool { return v == "" })
		out[k] = lockPackage{fields: f, scripts: p.HasInstallScript}
	}
	return out, true
}

// bunLock reads bun's text lockfile, JSON with trailing commas: each package is
// [name@version, registry or source, details, integrity].
func bunLock(text string) (map[string]lockPackage, bool) {
	var lock struct {
		Packages map[string][]json.RawMessage `json:"packages"`
	}
	if json.Unmarshal([]byte(noTrailingCommas(text)), &lock) != nil || lock.Packages == nil {
		return nil, false
	}
	out := map[string]lockPackage{}
	for k, entry := range lock.Packages {
		f := map[string]string{}
		for i, field := range []string{"version", "resolved", "", "integrity"} {
			var s string
			if field != "" && i < len(entry) && json.Unmarshal(entry[i], &s) == nil && s != "" {
				f[field] = s
			}
		}
		// Anything past the four fields (a git or tarball source's own) counts too.
		for i := 4; i < len(entry); i++ {
			f[fmt.Sprintf("field %d", i+1)] = string(entry[i])
		}
		out[k] = lockPackage{fields: f}
	}
	return out, true
}

// noTrailingCommas drops each comma that only whitespace separates from a closing } or ], outside strings.
func noTrailingCommas(s string) string {
	var b strings.Builder
	inString, escaped := false, false
	for i := range len(s) {
		c := s[i]
		switch {
		case inString:
			inString = c != '"' || escaped
			escaped = c == '\\' && !escaped
		case c == '"':
			inString = true
		case c == ',':
			rest := strings.TrimLeft(s[i+1:], " \t\r\n")
			if rest != "" && (rest[0] == '}' || rest[0] == ']') {
				continue
			}
		}
		b.WriteByte(c)
	}
	return b.String()
}

// installFields are the fields of yarn's and pnpm's lockfiles that say what is installed and whether it
// runs a script.
var installFields = []string{"version", "resolved", "integrity", "checksum", "resolution", "tarball", "requiresBuild"}

// indentedLock reads yarn's lockfile (indent 0) or pnpm's (indent 2 under "packages:"): each package is a
// line ending in ":" at that indent, and its fields are the lines below it indented further.
func indentedLock(text, section string, indent int) (map[string]lockPackage, bool) {
	out := map[string]lockPackage{}
	inSection := section == ""
	key := ""
	for line := range strings.Lines(text) {
		line = strings.TrimRight(line, "\r\n")
		trimmed := strings.TrimLeft(line, " ")
		depth := len(line) - len(trimmed)
		switch {
		case trimmed == "" || strings.HasPrefix(trimmed, "#"):
		case section != "" && depth == 0:
			inSection, key = line == section, ""
		case !inSection:
		case depth == indent && strings.HasSuffix(trimmed, ":"):
			key = strings.TrimSuffix(trimmed, ":")
			out[key] = lockPackage{fields: map[string]string{}}
		case depth <= indent:
			key = ""
		case key != "" && depth == indent+2:
			field, value, _ := strings.Cut(trimmed, " ")
			field, value = strings.TrimSuffix(field, ":"), strings.Trim(value, `"`)
			if slices.Contains(installFields, field) {
				pkg := out[key]
				pkg.fields[field] = value
				pkg.scripts = pkg.scripts || field == "requiresBuild" && value == "true"
				out[key] = pkg
			}
		}
	}
	return out, len(out) > 0 || strings.TrimSpace(text) == ""
}
