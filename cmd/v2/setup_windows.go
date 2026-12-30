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

// putOnPath adds ~/.local/bin to the user's PATH for new terminals when v2.exe runs from there, where
// the installer and the README put it, so a v2 installed without PowerShell is found too.
func putOnPath(home string, w io.Writer) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	bin := filepath.Join(home, ".local", "bin")
	if !sameFolder(filepath.Dir(exe), bin) {
		return nil
	}
	k, err := registry.OpenKey(registry.CURRENT_USER, "Environment", registry.QUERY_VALUE|registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer func() { _ = k.Close() }()
	path, kind, err := k.GetStringValue("Path")
	if errors.Is(err, registry.ErrNotExist) {
		kind = registry.EXPAND_SZ
	} else if err != nil {
		return err
	}
	for dir := range strings.SplitSeq(path, ";") {
		if dir, err := registry.ExpandString(dir); err == nil && sameFolder(dir, bin) {
			return nil
		}
	}
	path = strings.TrimRight(path, ";")
	if path != "" {
		path += ";"
	}
	if kind == registry.SZ {
		err = k.SetStringValue("Path", path+bin)
	} else {
		err = k.SetExpandStringValue("Path", path+bin)
	}
	if err != nil {
		return err
	}
	announceEnvironmentChange()
	_, _ = fmt.Fprintf(w, "Added %s to your PATH for new terminals\n", bin)
	return nil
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
