package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// Windows has no process groups to signal; taskkill /T walks the tree from cmd's process.
func killTreeOnCancel(cmd *exec.Cmd) {
	cmd.Cancel = func() error {
		if exec.Command("taskkill", "/T", "/F", "/PID", strconv.Itoa(cmd.Process.Pid)).Run() == nil {
			return nil
		}
		return cmd.Process.Kill()
	}
}

// processPath is the program running as pid. On Windows, Claude Code's PowerShell tool sets CLAUDE_PID
// but not CLAUDE_CODE_EXECPATH.
func processPath(pid string) string {
	id, err := strconv.ParseUint(pid, 10, 32)
	if err != nil {
		return ""
	}
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(id))
	if err != nil {
		return ""
	}
	defer func() { _ = windows.CloseHandle(h) }()
	var buf [windows.MAX_LONG_PATH]uint16
	size := uint32(windows.MAX_LONG_PATH)
	if windows.QueryFullProcessImageName(h, 0, &buf[0], &size) != nil {
		return ""
	}

	return windows.UTF16ToString(buf[:size])
}

// putOnPath adds ~/.local/bin to the user's PATH for new terminals when v2.exe runs from there, where
// the installer and the README put it, so a v2 installed without PowerShell is found too. It does so
// once per user: whoever takes it off PATH later keeps it off.
func putOnPath(home string, w io.Writer) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	bin := filepath.Join(home, ".local", "bin")
	if !sameFolder(filepath.Dir(exe), bin) {
		return nil
	}
	config, err := os.UserConfigDir()
	if err != nil {
		return err
	}
	done := filepath.Join(config, "v2", "path-set")
	if _, err := os.Stat(done); err == nil {
		return nil
	}
	added, err := addToUserPath(bin)
	if err != nil {
		return err
	}
	if added {
		announceEnvironmentChange()
		_, _ = fmt.Fprintf(w, "Added %s to your PATH for new terminals\n", bin)
	}
	if err := os.MkdirAll(filepath.Dir(done), 0o755); err != nil {
		return err
	}
	return os.WriteFile(done, nil, 0o644)
}

// addToUserPath appends dir to the user's Path unless it's there, keeping the value's type, and
// reports whether it did.
func addToUserPath(dir string) (bool, error) {
	k, err := registry.OpenKey(registry.CURRENT_USER, "Environment", registry.QUERY_VALUE|registry.SET_VALUE)
	if err != nil {
		return false, err
	}
	defer func() { _ = k.Close() }()
	path, kind, err := k.GetStringValue("Path")
	if errors.Is(err, registry.ErrNotExist) {
		kind = registry.EXPAND_SZ
	} else if err != nil {
		return false, err
	}
	for entry := range strings.SplitSeq(path, ";") {
		if entry, err := registry.ExpandString(entry); err == nil && sameFolder(entry, dir) {
			return false, nil
		}
	}
	path = strings.TrimRight(path, ";")
	if path != "" {
		path += ";"
	}
	if kind == registry.SZ {
		return true, k.SetStringValue("Path", path+dir)
	}
	return true, k.SetExpandStringValue("Path", path+dir)
}

// sameFolder compares the folders themselves, since Windows spells one many ways: short names like
// RUNNER~1, either case, a trailing \.
func sameFolder(a, b string) bool {
	x, errA := os.Stat(a)
	y, errB := os.Stat(b)
	return errA == nil && errB == nil && os.SameFile(x, y)
}

var sendMessageTimeout = windows.NewLazySystemDLL("user32.dll").NewProc("SendMessageTimeoutW")

// announceEnvironmentChange tells Explorer the user's variables changed, so terminals it opens next
// read the new PATH without signing out first.
func announceEnvironmentChange() {
	const hwndBroadcast, wmSettingChange, smtoAbortIfHung, waitMs = 0xffff, 0x001a, 0x0002, 5000
	environment, _ := windows.UTF16PtrFromString("Environment")
	//nolint:gosec,dogsled // G103: the message names the setting that changed, as Windows asks; its reply says nothing v2 acts on
	_, _, _ = sendMessageTimeout.Call(hwndBroadcast, wmSettingChange, 0, uintptr(unsafe.Pointer(environment)), smtoAbortIfHung, waitMs, 0)
}
