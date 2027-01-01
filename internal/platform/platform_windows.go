package platform

import "runtime"

const (
	// ReleaseFile is a zip holding ReleaseMember.
	ReleaseFile = "v2-windows-" + runtime.GOARCH + ".zip"
	// ReleaseMember is v2's name inside ReleaseFile.
	ReleaseMember = "v2.exe"
	// Opener opens a URL in the default browser. explorer exits 1 even when it worked, which
	// doesn't matter: v2 starts it best effort and prints the URL either way.
	Opener = "explorer"
)

var installs = map[string]string{"git": "winget install -s winget Git.Git", "ffmpeg": "winget install -s winget Gyan.FFmpeg"}

// InstallHint tells the user how to install pkg, as a sentence.
func InstallHint(pkg string) string {
	return "Install " + pkg + " with `" + installs[pkg] + "`, then open a new terminal"
}
