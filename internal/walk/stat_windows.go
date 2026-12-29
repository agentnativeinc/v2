package walk

import (
	"os"
	"unsafe"

	"golang.org/x/sys/windows"
)

// fileBasicInfo is FILE_BASIC_INFO, which golang.org/x/sys/windows doesn't define. The times count
// 100ns steps since 1601. Windows wants it 8-byte aligned, which the int64 fields give it and a byte
// array would not.
type fileBasicInfo struct {
	CreationTime, LastAccessTime, LastWriteTime, ChangeTime int64
	FileAttributes                                          uint32
	_                                                       uint32
}

// From 1601 to 1970, in 100ns steps.
const filetimeToUnix = 116444736000000000

// statKey reads the same four facts as lstat does elsewhere: NTFS's file index stands in for the
// inode, and the change time, which moves on any metadata change, for ctime.
func statKey(p string) (key, error) {
	fail := func(err error) (key, error) { return key{}, &os.PathError{Op: "lstat", Path: p, Err: err} }
	name, err := windows.UTF16PtrFromString(p)
	if err != nil {
		return fail(err)
	}
	// Reading attributes needs no read access, so a file another program holds open still works.
	// OPEN_REPARSE_POINT looks at a link itself, like lstat; BACKUP_SEMANTICS allows folders.
	h, err := windows.CreateFile(name, windows.FILE_READ_ATTRIBUTES,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, nil, windows.OPEN_EXISTING,
		windows.FILE_FLAG_OPEN_REPARSE_POINT|windows.FILE_FLAG_BACKUP_SEMANTICS, 0)
	if err != nil {
		return fail(err)
	}
	defer func() { _ = windows.CloseHandle(h) }()
	var info windows.ByHandleFileInformation
	if err := windows.GetFileInformationByHandle(h, &info); err != nil {
		return fail(err)
	}
	var basic fileBasicInfo
	buf := (*byte)(unsafe.Pointer(&basic)) //nolint:gosec // G103: the call fills exactly this struct, sized on the next line
	if err := windows.GetFileInformationByHandleEx(h, windows.FileBasicInfo, buf, uint32(unsafe.Sizeof(basic))); err != nil {
		return fail(err)
	}
	size := int64(info.FileSizeHigh)<<32 | int64(info.FileSizeLow)
	inode := uint64(info.FileIndexHigh)<<32 | uint64(info.FileIndexLow)
	return key{size, info.LastWriteTime.Nanoseconds(), (basic.ChangeTime - filetimeToUnix) * 100, inode}, nil
}
