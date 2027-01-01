package store

import "fmt"

// Volume is the disk a folder is on.
type Volume struct {
	ID           string
	MountedAt    string
	FreeBytes    int64
	ClusterBytes int64 // 0 when Windows can't say
	clones       bool
}

// Shares reports whether a file cloned from v to w shares its blocks.
func (v Volume) Shares(w Volume) bool { return v.clones && v.ID == w.ID }

// Takes is the space a file of size bytes takes on v: whole clusters, or for a clone only the part
// past its last whole cluster, which is copied.
func (v Volume) Takes(size int64, cloned bool) int64 {
	if v.ClusterBytes <= 0 {
		if cloned {
			return 0
		}
		return size
	}
	if cloned {
		size %= v.ClusterBytes
	}
	return (size + v.ClusterBytes - 1) / v.ClusterBytes * v.ClusterBytes
}

// NoRoomError is the error for writing NeedBytes on a volume without room for them.
type NoRoomError struct {
	Volume

	NeedBytes int64
}

func (e NoRoomError) Error() string {
	return fmt.Sprintf("it needs about %s free on %s, which has %s (%s short). Free up space there, then run it again",
		human(e.NeedBytes), e.MountedAt, human(e.FreeBytes), human(e.NeedBytes-e.FreeBytes))
}
