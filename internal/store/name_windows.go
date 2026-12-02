package store

import "strings"

// fileName is an object's file name in the store. Windows doesn't allow ':' in a name (it opens an
// alternate data stream instead), so "unhashed:<id>" is stored as "unhashed-<id>". A real key is hex
// and has no '-', so the two can't meet.
func fileName(rest string) string { return strings.ReplaceAll(rest, ":", "-") }
