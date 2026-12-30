# Windows x64

v2 runs natively on Windows x64 with the same commands. The `TestWindows*` e2e tests carry the Windows-only proof.

## Sub-features

- `win-build`: builds, vets and compiles the e2e tests for `windows/amd64` from any OS.
- `win-native`: the `TestWindows*` tests and the CI `windows` job's list pass on Windows.
- `win-install`: the README's Windows lines, copied as written, leave `v2` on PATH in a new terminal with the agents set up.

## How to get to it (user POV)

- Build `v2.exe` as the README's Windows section says.

## Driving it with scripts/verify.sh

Preconditions:

- `win-build` needs Go and the built page. `win-native` needs a Windows x64 machine with Git for Windows, ffmpeg, Go and Node. `scripts/verify.sh` is POSIX shell and not proven on Windows, so there the e2e suite is the driver.

- **Build.** `GOOS=windows GOARCH=amd64 go build -o "$V2_VERIFY_DIR/bin/v2.exe" ./cmd/v2 && GOOS=windows GOARCH=amd64 go vet ./... && GOOS=windows GOARCH=amd64 go test -c -o /dev/null ./e2e; echo "rc=$?"`. `rc=0`; keep `shasum -a 256 "$V2_VERIFY_DIR/bin/v2.exe"` with the evidence.
- **Install.** On a disposable Windows machine, never one with a real user: paste each README Windows block into the shell it names (PowerShell, Git Bash, cmd.exe), from a folder whose path holds a space. In a new terminal, `v2 --version` runs and `%APPDATA%\v2\setup-version` exists. Before a release has `v2-windows-amd64.zip`, the PowerShell line prints that there's no Windows installer or download yet and installs nothing, and the cmd.exe `curl.exe` line fails with 404.
- **Native.** On Windows, in PowerShell: `go test -count=1 -v -run '^TestWindows' ./e2e/`, then the `go test` line of the `windows` job in `.github/workflows/ci.yml` with its `WINDOWS_TESTS`. Every test prints `--- PASS`.

## Gotchas

- No release before the one that ships this has a Windows build, so the release-binary checks run on macOS and Linux only.
