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
	"unicode"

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
	var packages map[string]map[string]json.RawMessage
	if err := readLockSection(text, &packages); err != nil || packages == nil {
		return nil, false
	}
	out := map[string]lockPackage{}
	for k, p := range packages {
		if k == "" {
			continue // the project itself
		}
		f := map[string]string{}
		for _, name := range []string{"version", "resolved", "integrity", "link"} {
			if v := lockField(p, name); v != "" {
				f[name] = v
			}
		}
		out[k] = lockPackage{fields: f, scripts: lockField(p, "hasInstallScript") == "true"}
	}
	return out, true
}

// readLockSection reads a JSON lockfile's "packages" into out, as the package manager's own JSON.parse
// does: the key exactly, never one that differs in case. Go's own decoding matches a field's name
// however it is spelled, and merges every such key into it, which a crafted lockfile could use to show
// a review packages other than the ones it installs.
func readLockSection(text string, out any) error {
	var top map[string]json.RawMessage
	if err := json.Unmarshal([]byte(text), &top); err != nil {
		return err
	}
	if top["packages"] == nil {
		return nil
	}
	return json.Unmarshal(top["packages"], out)
}

// lockField is the value a lockfile's entry gives field, read as the package manager's own JSON.parse
// does: the key exactly, never one that differs in case, and the last of a repeated one. A key that
// only differs in case can't hide what is installed that way. A string comes out unquoted, anything
// else as it was written.
func lockField(entry map[string]json.RawMessage, field string) string {
	raw, ok := entry[field]
	if !ok {
		return ""
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	return strings.TrimSpace(string(raw))
}

// bunLock reads bun's text lockfile, JSON with trailing commas: each package is
// [name@version, registry or source, details, integrity].
func bunLock(text string) (map[string]lockPackage, bool) {
	var packages map[string][]json.RawMessage
	if err := readLockSection(noTrailingCommas(text), &packages); err != nil || packages == nil {
		return nil, false
	}
	out := map[string]lockPackage{}
	for k, entry := range packages {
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

// oneLine says whether a line of YAML (or yarn's own format) holds only values that end on it: every
// quote it opens is closed, every flow bracket too, and nothing starts a block, anchor, alias, tag or
// complex key. A quote or indicator counts where a value can start: at the start, after ": " or "- ",
// or in brackets after "{", "[" or ",". Inside a plain value (platform's, ^14 || ^15) it is a letter.
// yarn's own format (`version "1.0.0"`) can't continue a quoted value on the next line. It returns s
// without its comment, as YAML reads it.
func oneLine(s string) (string, bool) {
	brackets := 0
	start := true // a value can start here
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c == ' ' || c == '\t':
		case c == '-' && start && (i+1 == len(s) || s[i+1] == ' '):
		case c == '#' && (i == 0 || s[i-1] == ' '):
			return strings.TrimRight(s[:i], " \t"), brackets == 0
		case start && (c == '"' || c == '\''):
			end := closeQuote(s, i)
			if end < 0 {
				return "", false
			}
			i, start = end, false
		case start && strings.IndexByte("|>&*!?%@`", c) >= 0:
			return "", false
		case c == '{' || c == '[':
			brackets++
			start = true
		case c == '}' || c == ']':
			brackets--
			start = false
		case c == ',' && brackets > 0:
			start = true
		case c == ':':
			start = i+1 == len(s) || s[i+1] == ' ' || brackets > 0
		default:
			start = false
		}
	}
	return s, brackets == 0
}

// closeQuote is the index of the quote that closes the one at s[open], or -1: a double-quoted value
// escapes with a backslash, a single-quoted one by doubling the quote.
func closeQuote(s string, open int) int {
	q := s[open]
	for i := open + 1; i < len(s); i++ {
		switch {
		case q == '"' && s[i] == '\\':
			i++
		case s[i] == q && q == '\'' && i+1 < len(s) && s[i+1] == '\'':
			i++
		case s[i] == q:
			return i
		}
	}
	return -1
}

// indentedLock reads yarn's lockfile (indent 0) or pnpm's (indent 2 under "packages:"): each package is a
// line ending in ":" at that indent, and its fields are the lines below it, two further in, each named
// in plain letters. Any other line in the packages (one it can't place, so can't be sure what the
// package manager reads there) makes the review show the full diff instead.
func indentedLock(text, section string, indent int) (map[string]lockPackage, bool) {
	out := map[string]lockPackage{}
	inSection := section == ""
	key := ""
	nested := false // the field above opens a block, so deeper lines are its own
	for line := range strings.Lines(text) {
		line = strings.TrimRight(line, "\r\n")
		depth := len(line) - len(strings.TrimLeft(line, " "))
		// Lines are read one at a time, so a value that goes on past its line (a quote or bracket left
		// open, a block) could hold lines that look like fields and aren't, or the reverse.
		trimmed, ok := oneLine(line[depth:])
		if !ok {
			return nil, false
		}
		switch {
		case trimmed == "":
		case section != "" && depth == 0:
			inSection, key = trimmed == section, ""
			if name, _, _ := strings.Cut(trimmed, ":"); !inSection && strings.Trim(name, `"'`)+":" == section {
				return nil, false // packages written some other way, on this line
			}
		case !inSection:
		case depth == indent && strings.HasSuffix(trimmed, ":"):
			key, nested = strings.TrimSuffix(trimmed, ":"), false
			out[key] = lockPackage{fields: map[string]string{}}
		case depth > indent+2 && nested:
		case key == "" || depth != indent+2:
			return nil, false
		default:
			field, value, _ := strings.Cut(trimmed, " ")
			field, value = strings.TrimSuffix(field, ":"), strings.Trim(value, `"`)
			if field == "" || strings.ContainsFunc(field, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '_' && r != '-' }) {
				return nil, false
			}
			nested = value == ""
			if slices.Contains(installFields, field) {
				// A value on the lines below, or one YAML reads another way (|, >, an anchor, a tag),
				// isn't the value on this line: the review shows the full diff instead.
				if value == "" || strings.ContainsAny(value[:1], "|>&*!") {
					return nil, false
				}
				pkg := out[key]
				pkg.fields[field] = value
				pkg.scripts = pkg.scripts || field == "requiresBuild" && value == "true"
				out[key] = pkg
			}
		}
	}
	return out, len(out) > 0 || strings.TrimSpace(text) == ""
}
