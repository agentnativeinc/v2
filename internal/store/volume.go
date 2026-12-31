package store

import "fmt"

// Volume is the disk a folder is on.
type Volume struct {
	ID      string // the same at every drive letter or folder the volume is mounted at
	Name    string // where it's mounted: a drive like D:\, or a folder
	Free    int64  // bytes this user may still write there
	Cluster int64  // bytes in the smallest piece a file takes there; 0 when unknown
	clones  bool
}

// Shares reports whether a file cloned from v to w shares its blocks.
func (v Volume) Shares(w Volume) bool { return v.clones && v.ID == w.ID }

// Takes is the space a file of size bytes takes on v: whole clusters, or for a clone only the part
// past its last whole cluster, which is copied.
func (v Volume) Takes(size int64, cloned bool) int64 {
	if v.Cluster <= 0 {
		if cloned {
			return 0
		}
		return size
	}
	if cloned {
		size %= v.Cluster
	}
	return (size + v.Cluster - 1) / v.Cluster * v.Cluster
}

// NoRoomError is the error for writing Need bytes on a volume without room for them.
type NoRoomError struct {
	Volume

	Need int64
}

func (e NoRoomError) Error() string {
	return fmt.Sprintf("it needs about %s free on %s, which has %s (%s short). Free up space there, then run it again",
		human(e.Need), e.Name, human(e.Free), human(e.Need-e.Free))
}
