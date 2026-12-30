package main

import (
	"cmp"
	"fmt"
	"maps"
	"path/filepath"
	"slices"

	"github.com/agentnativeinc/v2/internal/store"
	"github.com/agentnativeinc/v2/internal/walk"
)

// room adds up what a command will write on each volume, so it can refuse before writing any of it
// instead of filling the disk partway through. Free space can still run out while it writes, when
// something else writes there too.
type room struct {
	what    string
	need    map[string]int64 // by volume ID
	volumes map[string]store.Volume
	at      map[string]store.Volume // by folder, so each is looked up once
}

// newRoom starts counting for what, or reports false where v2 doesn't check: anywhere but Windows.
func newRoom(what, dir string) (*room, bool) {
	if _, ok := store.VolumeOf(filepath.Join(dir, ".v2")); !ok {
		return nil, false
	}
	return &room{what: what, need: map[string]int64{}, volumes: map[string]store.Volume{}, at: map[string]store.Volume{}}, true
}

// add counts size bytes written at path, cloned or copied from the file from, or downloaded when from
// is "". A clone on a volume that shares blocks writes none.
func (r *room) add(path, from string, size int64) {
	to, ok := r.volume(path)
	if !ok {
		return
	}
	if from != "" {
		if v, ok := r.volume(from); ok && v.Shares(to) {
			return
		}
	}
	r.volumes[to.ID] = to
	r.need[to.ID] += size
}

func (r *room) volume(path string) (store.Volume, bool) {
	dir := filepath.Dir(path)
	v, ok := r.at[dir]
	if !ok {
		v, ok = store.VolumeOf(path)
		if ok {
			r.at[dir] = v
		}
	}
	return v, ok
}

func (r *room) check() error {
	for _, v := range slices.SortedFunc(maps.Values(r.volumes), func(a, b store.Volume) int { return cmp.Compare(a.Name, b.Name) }) {
		if need := r.need[v.ID]; need > v.Free {
			return fmt.Errorf("can't %s, nothing was changed: it needs about %s free on %s, which has %s (%s short). Free up space there, then run it again",
				r.what, store.Human(need), v.Name, store.Human(v.Free), store.Human(need-v.Free))
		}
	}
	return nil
}

// roomToSave checks there is room in the store for what a save copies into it: each binary it hashes,
// and each one the store has lost. Counted whole, binaries not yet hashed may be content the store
// already has, so when they don't fit they are hashed where they are, and each content is counted once.
func roomToSave(dir string) func([]walk.File) error {
	return func(files []walk.File) error {
		r, ok := newRoom("save", dir)
		if !ok {
			return nil
		}
		var puts []walk.File
		for _, f := range files {
			if f.Binary && (f.Sha256 == "" || !store.Has(objectsDir(dir), f.Sha256)) {
				puts = append(puts, f)
			}
		}
		err := countPuts(r, dir, puts)
		if err == nil || !slices.ContainsFunc(puts, func(f walk.File) bool { return f.Sha256 == "" }) {
			return err
		}
		for i, f := range puts {
			if f.Sha256 == "" {
				if puts[i].Sha256, err = store.Hash(filepath.Join(dir, f.Path)); err != nil {
					return err
				}
			}
		}
		r, _ = newRoom("save", dir)
		return countPuts(r, dir, puts)
	}
}

// countPuts counts each new content once, and the largest of the rest once more: a copy into the store
// takes its whole size until it replaces the object it matches.
func countPuts(r *room, dir string, puts []walk.File) error {
	into := filepath.Join(objectsDir(dir), "new")
	seen := map[string]bool{}
	var again walk.File
	for _, f := range puts {
		if f.Sha256 != "" && (seen[f.Sha256] || store.Has(objectsDir(dir), f.Sha256)) {
			if f.Size > again.Size {
				again = f
			}
			continue
		}
		seen[f.Sha256] = f.Sha256 != ""
		r.add(into, filepath.Join(dir, f.Path), f.Size)
	}
	if again.Size > 0 {
		r.add(into, filepath.Join(dir, again.Path), again.Size)
	}
	return r.check()
}

// roomToMove checks there is room for what moving the folder's media from current to target writes:
// each object the store doesn't have, downloaded once, and each changed file, all held as temporary
// copies until every one is in hand.
func roomToMove(dir, what string, current, target map[string]asset) error {
	r, ok := newRoom(what, dir)
	if !ok {
		return nil
	}
	into := filepath.Join(objectsDir(dir), "new")
	missing := map[string]bool{}
	for path, a := range target {
		if !missing[a.Sha256] && !store.Has(objectsDir(dir), a.Sha256) {
			missing[a.Sha256] = true
			r.add(into, "", a.Size)
		}
		if current[path].Sha256 != a.Sha256 {
			r.add(filepath.Join(dir, path), into, a.Size)
		}
	}
	return r.check()
}
