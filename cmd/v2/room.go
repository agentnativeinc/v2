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

type room struct {
	what           string
	needByID       map[string]int64
	volumeByID     map[string]store.Volume
	volumeByFolder map[string]store.Volume
}

func newRoom(what, dir string) (*room, bool) {
	if _, ok := store.VolumeOf(filepath.Join(dir, ".v2")); !ok {
		return nil, false
	}
	return &room{what: what, needByID: map[string]int64{}, volumeByID: map[string]store.Volume{}, volumeByFolder: map[string]store.Volume{}}, true
}

func (r *room) add(path, from string, size int64) {
	to, ok := r.volume(path)
	if !ok {
		return
	}
	cloned := false
	if from != "" {
		v, ok := r.volume(from)
		cloned = ok && v.Shares(to)
	}
	r.volumeByID[to.ID] = to
	r.needByID[to.ID] += to.Takes(size, cloned)
}

func (r *room) volume(path string) (store.Volume, bool) {
	dir := filepath.Dir(path)
	v, ok := r.volumeByFolder[dir]
	if !ok {
		v, ok = store.VolumeOf(path)
		if ok {
			r.volumeByFolder[dir] = v
		}
	}
	return v, ok
}

func (r *room) check() error {
	for _, v := range slices.SortedFunc(maps.Values(r.volumeByID), func(a, b store.Volume) int { return cmp.Compare(a.MountedAt, b.MountedAt) }) {
		if need := r.needByID[v.ID]; need > v.FreeBytes {
			return fmt.Errorf("can't %s, nothing was changed: %w", r.what, store.NoRoomError{Volume: v, NeedBytes: need})
		}
	}
	return nil
}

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
		return countPuts(r, dir, puts)
	}
}

func countPuts(r *room, dir string, puts []walk.File) error {
	clear(r.needByID)
	into := filepath.Join(objectsDir(dir), "new")
	seen := map[string]bool{}
	var largestDuplicate walk.File
	for _, f := range puts {
		if f.Sha256 != "" && (seen[f.Sha256] || store.Has(objectsDir(dir), f.Sha256)) {
			if f.Size > largestDuplicate.Size {
				largestDuplicate = f
			}
			continue
		}
		seen[f.Sha256] = f.Sha256 != ""
		r.add(into, filepath.Join(dir, f.Path), f.Size)
	}
	if largestDuplicate.Size > 0 {
		r.add(into, filepath.Join(dir, largestDuplicate.Path), largestDuplicate.Size)
	}
	return r.check()
}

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
