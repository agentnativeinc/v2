package store

import (
	"errors"
	"path/filepath"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

// VolumeOf is the volume a file made at path would be on, through links and mounted folders. It reports
// false when Windows can't say, and then v2 writes without checking first.
func VolumeOf(path string) (Volume, bool) {
	h, err := openFolder(filepath.Dir(path))
	if err != nil {
		return Volume{}, false
	}
	defer func() { _ = windows.CloseHandle(h) }()
	var flags uint32
	if windows.GetVolumeInformationByHandle(h, nil, 0, nil, nil, &flags, nil, 0) != nil {
		return Volume{}, false
	}
	final := make([]uint16, windows.MAX_LONG_PATH)
	n, err := windows.GetFinalPathNameByHandle(h, &final[0], windows.MAX_LONG_PATH, 0)
	if err != nil || n >= windows.MAX_LONG_PATH {
		return Volume{}, false
	}
	// Room for the trailing backslash a mounted folder's path lacks: one short, Windows leaves it off, and
	// GetVolumeNameForVolumeMountPoint then fails.
	root := make([]uint16, n+2)
	if windows.GetVolumePathName(&final[0], &root[0], n+2) != nil {
		return Volume{}, false
	}
	var free uint64
	if windows.GetDiskFreeSpaceEx(&root[0], &free, nil, nil) != nil {
		return Volume{}, false
	}
	name := strings.Replace(windows.UTF16ToString(root), `\\?\UNC\`, `\\`, 1)
	v := Volume{Name: strings.TrimPrefix(name, `\\?\`), Free: int64(free), Cluster: clusterSize(&root[0]), clones: flags&fileSupportsBlockRefcounting != 0}
	v.ID = v.Name
	guid := make([]uint16, windows.MAX_PATH)
	if windows.GetVolumeNameForVolumeMountPoint(&root[0], &guid[0], windows.MAX_PATH) == nil {
		v.ID = windows.UTF16ToString(guid)
	}
	return v, true
}

var getDiskFreeSpace = windows.NewLazySystemDLL("kernel32.dll").NewProc("GetDiskFreeSpaceW")

// clusterSize is the cluster size of the volume mounted at root, or 0 when Windows can't say.
func clusterSize(root *uint16) int64 {
	var sectors, bytes, free, total uint32
	//nolint:gosec // G103: GetDiskFreeSpaceW fills these four counts
	ok, _, _ := getDiskFreeSpace.Call(uintptr(unsafe.Pointer(root)), uintptr(unsafe.Pointer(&sectors)), uintptr(unsafe.Pointer(&bytes)),
		uintptr(unsafe.Pointer(&free)), uintptr(unsafe.Pointer(&total)))
	if ok == 0 {
		return 0
	}
	return int64(sectors) * int64(bytes)
}

// openFolder opens dir, or the nearest folder above it that exists.
func openFolder(dir string) (windows.Handle, error) {
	p, err := windows.UTF16PtrFromString(dir)
	if err != nil {
		return 0, err
	}
	h, err := windows.CreateFile(p, 0, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, nil,
		windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS, 0)
	if up := filepath.Dir(dir); up != dir && (errors.Is(err, windows.ERROR_FILE_NOT_FOUND) || errors.Is(err, windows.ERROR_PATH_NOT_FOUND)) {
		return openFolder(up)
	}
	return h, err
}
