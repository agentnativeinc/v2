package store

// Volume is the disk a folder is on.
type Volume struct {
	ID     string // the same at every drive letter or folder the volume is mounted at
	Name   string // where it's mounted: a drive like D:\, or a folder
	Free   int64  // bytes this user may still write there
	clones bool
}

// Shares reports whether a file cloned from v to w takes no new space.
func (v Volume) Shares(w Volume) bool { return v.clones && v.ID == w.ID }
