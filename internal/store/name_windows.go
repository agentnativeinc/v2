package store

import "strings"

// fileName is an object's file name in the store. Windows doesn't allow ':' in a name (it opens an
// alternate data stream instead), so "unhashed:<id>" is stored as "unhashed-<id>".
func fileName(rest string) string { return strings.ReplaceAll(rest, ":", "-") }
