# Windows x64

v2 runs natively on Windows x64 (no WSL): the same commands, with files saved and restored byte for byte even when git is set to rewrite line endings, `.git` and `.v2` protected under every name Windows reads as them, and `v2 update` replacing the running `v2.exe` from the signed zip.

## Sub-features

- `win-build` builds and vets for `windows/amd64` from any OS.
- `win-roundtrip` runs `init`, `save`, `log` and `restore` in folders with spaces, with `core.autocrlf=true`, and gets media and CRLF and LF text back byte for byte.
- `win-aliases` refuses clones, syncs and switches whose files name `.git` or `.v2` under an alias (`.GIT`, `git~1`, `.git . `, `.git::$INDEX_ALLOCATION`, `.V2`), and symlinks whose target has `\` or a drive.
- `win-lock` makes a second `save` in the same folder wait on `.v2/.lock` and finish after the first.
- `win-update` replaces a running `v2.exe` from `v2-windows-amd64.zip`, leaves no `v2.exe.old` after the next command, and keeps the old `v2.exe` when the zip doesn't match its signed checksum.

## How to get to it (user POV)

- Build `v2.exe` as the README's Windows section says, then use v2 in PowerShell or an agent on Windows as anywhere else.

## Driving it with scripts/verify.sh

Preconditions:

- `win-build` runs anywhere with Go and the built page. Everything else needs a Windows x64 machine with Git for Windows, ffmpeg, Go and Node, the repo cloned and the page built. `scripts/verify.sh` is POSIX shell and is not proven on Windows, so there the e2e suite is the driver: each test drives the built `v2.exe` in temp folders with a fake site.

- **Build.** Run `GOOS=windows GOARCH=amd64 go build -o "$V2_VERIFY_DIR/bin/v2.exe" ./cmd/v2 && GOOS=windows GOARCH=amd64 go vet ./... && GOOS=windows GOARCH=amd64 go test -c -o /dev/null ./e2e; echo "rc=$?"`. `rc=0`. Keep `shasum -a 256 "$V2_VERIFY_DIR/bin/v2.exe"` with the evidence.
- **Windows tests.** On Windows, in PowerShell: `go test -count=1 -v -run '^TestWindows' ./e2e/`. Every `TestWindows...` test prints `--- PASS` (`win-roundtrip`, `win-aliases`, `win-lock`, `win-update`).
- **The rest of the suite.** On Windows, run the CI job's list: `go test -count=1 -v -run $env:WINDOWS_TESTS ./e2e/`, with `WINDOWS_TESTS` copied from the `windows` job in `.github/workflows/ci.yml`. Tests outside the list drive POSIX shell scripts or permissions and run only on macOS and Linux.

## Gotchas

- There is no Windows release before the one that ships this, so the release-binary checks (`restore-release`, `TestReleaseBinaryAndThisOneShareAProject`) run on macOS and Linux only.
- A folder named `C:\Users\<you>\Videos`, `Documents` or OneDrive's own folders is refused by `init`, as `~/Movies` is on the Mac.
- `v2 diff` opens the browser with `explorer`, which exits 1 even when it worked; v2 ignores that and prints the link.
