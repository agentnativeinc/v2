package main

import (
	"path/filepath"
	"strings"
)

// refusedHere says whether Windows can't hold a name in p, as Git for Windows' is_valid_win32_path reads
// it: a device name such as NUL, a ":" (IsLocal refuses both), one of <>"|?*\ or a control character, or
// a trailing dot or space, which Windows drops and so writes another file. Git refuses to check these
// out, and a media file would land under another name or not at all.
func refusedHere(p string) bool {
	if !filepath.IsLocal(p) {
		return true
	}
	for name := range strings.SplitSeq(p, "/") {
		if strings.ContainsAny(name, `<>"|?*\`) || strings.TrimRight(name, ". ") != name ||
			strings.IndexFunc(name, func(r rune) bool { return r < 32 }) >= 0 {
			return true
		}
	}
	return false
}
