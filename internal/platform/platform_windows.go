package platform

import "runtime"

const (
	// ReleaseFile is a zip holding v2.exe, as the Mac's holds v2.
	ReleaseFile = "v2-windows-" + runtime.GOARCH + ".zip"
	// ReleaseBinary is the name of v2 inside ReleaseFile.
	ReleaseBinary = "v2.exe"
	// Opener opens a URL in the default browser. explorer exits 1 even when it worked, which
	// doesn't matter: v2 starts it best effort and prints the URL either way.
	Opener = "explorer"
)

var installs = map[string]string{"git": "winget install Git.Git", "ffmpeg": "winget install Gyan.FFmpeg"}

// InstallHint tells the user how to install pkg, as a sentence.
func InstallHint(pkg string) string {
	return "Install " + pkg + " with `" + installs[pkg] + "`, then open a new terminal"
}
