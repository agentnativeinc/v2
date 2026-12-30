package store

import (
	"errors"
	"io"
	"os"
	"unsafe"

	"golang.org/x/sys/windows"
)

// copyReason is empty: NTFS can't share blocks, so most restores copy, not only one from another disk.
const copyReason = ""

// fileSupportsBlockRefcounting is FILE_SUPPORTS_BLOCK_REFCOUNTING: ReFS, Dev Drives included, can share blocks.
const fileSupportsBlockRefcounting = 0x08000000

// integrityInformation is FSCTL_GET_INTEGRITY_INFORMATION_BUFFER.
type integrityInformation struct {
	ChecksumAlgorithm uint16
	_                 uint16
	Flags             uint32
	ChunkSize         uint32
	ClusterSize       uint32
}

// setIntegrityInformation is FSCTL_SET_INTEGRITY_INFORMATION_BUFFER.
type setIntegrityInformation struct {
	ChecksumAlgorithm uint16
	_                 uint16
	Flags             uint32
}

// fileSetSparse is FILE_SET_SPARSE_BUFFER.
type fileSetSparse struct {
	SetSparse bool
}

// duplicateExtents is DUPLICATE_EXTENTS_DATA.
type duplicateExtents struct {
	FileHandle       windows.Handle
	SourceFileOffset int64
	TargetFileOffset int64
	ByteCount        int64
}

// Clone makes dst share src's blocks when both are on one volume that can (ReFS, Dev Drives), and copies
// otherwise: NTFS can't, and no volume shares blocks with another.
func Clone(src, dst string) error {
	err := cloneOrCopy(src, dst)
	if errors.Is(err, windows.ERROR_DISK_FULL) || errors.Is(err, windows.ERROR_HANDLE_DISK_FULL) {
		return errors.Join(err, noRoomFor(src, dst))
	}
	return err
}

// noRoomFor says how much more room a copy of src at dst needs, after something else took the space
// v2 checked for before writing. It is nil when that can't be told.
func noRoomFor(src, dst string) error {
	if fi, err := os.Stat(src); err == nil {
		if v, ok := VolumeOf(dst); ok && v.Takes(fi.Size(), false) > v.Free {
			return NoRoomError{Volume: v, Need: v.Takes(fi.Size(), false)}
		}
	}
	return nil
}

func cloneOrCopy(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()
	var flags uint32
	if windows.GetVolumeInformationByHandle(windows.Handle(in.Fd()), nil, 0, nil, nil, &flags, nil, 0) != nil || flags&fileSupportsBlockRefcounting == 0 {
		return copyFile(src, dst)
	}
	// Setting integrity checksums needs a handle that can read as well as write.
	out, err := os.OpenFile(dst, os.O_RDWR|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	cloned, err := cloneInto(out, in)
	err = errors.Join(err, out.Close())
	if cloned && err == nil {
		return nil
	}
	if removeErr := os.Remove(dst); err != nil || removeErr != nil {
		return errors.Join(err, removeErr)
	}
	return copyRefused(src, dst)
}

// copyRefused copies src to dst after the volume refused to clone it, once there is room: what v2
// checked before writing counted a clone.
func copyRefused(src, dst string) error {
	if err := noRoomFor(src, dst); err != nil {
		return err
	}
	return copyFile(src, dst)
}

// cloneInto makes the empty file out share the blocks of in, which is on a volume that can share them,
// and reports false, with nothing to undo but out itself, where it can't.
func cloneInto(out, in *os.File) (bool, error) {
	src, dst := windows.Handle(in.Fd()), windows.Handle(out.Fd())
	var from, to windows.ByHandleFileInformation
	if err := windows.GetFileInformationByHandle(src, &from); err != nil {
		return false, err
	}
	if err := windows.GetFileInformationByHandle(dst, &to); err != nil {
		return false, err
	}
	if from.VolumeSerialNumber != to.VolumeSerialNumber {
		return false, nil
	}
	var integrity integrityInformation
	if err := fsctl(src, windows.FSCTL_GET_INTEGRITY_INFORMATION, none, &integrity); err != nil {
		return false, unlessCannotShare(err)
	}
	cluster := int64(integrity.ClusterSize)
	if cluster <= 0 || cluster&(cluster-1) != 0 {
		return false, nil
	}

	// ReFS shares blocks only between files with the same integrity checksums.
	set := setIntegrityInformation{ChecksumAlgorithm: integrity.ChecksumAlgorithm, Flags: integrity.Flags}
	if err := fsctl(dst, windows.FSCTL_SET_INTEGRITY_INFORMATION, &set, none); err != nil {
		return false, err
	}
	// Setting the end of a file that isn't sparse takes room for all of it, so out is sparse until its
	// blocks are shared.
	if err := fsctl(dst, windows.FSCTL_SET_SPARSE, &fileSetSparse{SetSparse: true}, none); err != nil {
		return false, unlessCannotShare(err)
	}

	size := int64(from.FileSizeHigh)<<32 | int64(from.FileSizeLow)
	// Blocks are shared only up to the end of the file: without setting it first, the clone is silently empty.
	if err := out.Truncate(size); err != nil {
		return false, err
	}
	whole := size / cluster * cluster
	// One call shares whole clusters only, and less than 4 GiB of them.
	most := (1<<32 - 1) / cluster * cluster
	for at := int64(0); at < whole; {
		n := min(most, whole-at)
		extents := duplicateExtents{FileHandle: src, SourceFileOffset: at, TargetFileOffset: at, ByteCount: n}
		if err := fsctl(dst, windows.FSCTL_DUPLICATE_EXTENTS_TO_FILE, &extents, none); err != nil {
			return false, unlessCannotShare(err)
		}
		at += n
	}
	if _, err := io.CopyN(io.NewOffsetWriter(out, whole), io.NewSectionReader(in, whole, size-whole), size-whole); err != nil {
		return false, err
	}
	if from.FileAttributes&windows.FILE_ATTRIBUTE_SPARSE_FILE == 0 {
		if err := fsctl(dst, windows.FSCTL_SET_SPARSE, &fileSetSparse{SetSparse: false}, none); err != nil {
			return false, err
		}
	}
	return true, nil
}

// unlessCannotShare is nil for an error that means these blocks can't be shared, so a copy can do
// instead, and err for any other. A block shared by too many files is one: ReFS caps how many share it.
func unlessCannotShare(err error) error {
	if errors.Is(err, windows.ERROR_NOT_SUPPORTED) || errors.Is(err, windows.ERROR_INVALID_FUNCTION) ||
		errors.Is(err, windows.ERROR_INVALID_PARAMETER) || errors.Is(err, windows.ERROR_BLOCK_TOO_MANY_REFERENCES) {
		return nil
	}
	return err
}

// none is an empty buffer for fsctl.
var none *struct{}

// fsctl sends code to h, in being the buffer it reads and out the one it fills.
func fsctl[In, Out any](h windows.Handle, code uint32, in *In, out *Out) error {
	var n uint32
	//nolint:gosec // G103, G115: each buffer is the call's own struct, a few bytes long
	return windows.DeviceIoControl(h, code, (*byte)(unsafe.Pointer(in)), uint32(unsafe.Sizeof(*in)), (*byte)(unsafe.Pointer(out)), uint32(unsafe.Sizeof(*out)), &n, nil)
}
