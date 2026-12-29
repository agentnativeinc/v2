---
name: verify-v2
description: Verification skill for the v2 CLI. Builds the real v2 binary, drives it the way a user does (init, save, log, restore, branch, switch, sync, merge, push, clone, propose) in a throwaway home with scripts/verify.sh, and captures a transcript, git state and file hashes as proof. Also says how to run the e2e suite and the release-binary compatibility check. Use it to prove a v2 change works, to reproduce a bug, or before opening a pull request.
---

# Verify v2

v2 is a CLI. A verification run builds the binary once, then runs each command through `scripts/verify.sh`, which gives it a home of its own, records what it printed and its exit code, and refuses anything that would reach production. Run every command below from the repo root.

## Safety: read this first

- `V2_SERVER` picks the backend and `V2_SITE` the site the printed links point at (`cmd/v2/api.go`, `envOr`). **When `V2_SERVER` is unset, v2 talks to production.**
- Never run `login`, `logout`, `push`, `clone`, `publish`, `unpublish`, `folders`, `comments`, `people`, `review`, `propose` or `update` against the default. `scripts/verify.sh run` refuses them unless `V2_SERVER` is set to a backend that isn't production. Use one only when a maintainer gives you its URL. If nobody has, verify offline and report the network part as not verified.
- Never run the v2 binary directly with your own `HOME`. Your real login lives in the OS user config folder under it, and a test could read, overwrite or sign it out. `scripts/verify.sh run` always sets `HOME` to `$V2_VERIFY_DIR/home`.
- Offline commands (`init`, `save`, `log`, `restore`, `import`, `diff --no-open`, and `branch`, `switch`, `sync` and `merge` in a folder never pushed) need no backend. With `V2_SERVER` unset, the script points them at a dead local address, so a stray call fails at once instead of reaching production.

## Setup

Pick a new folder that doesn't exist yet, outside the repo (under your own scratch or temp folder), and keep it for the whole run. The script marks the folder as its own on first use; it refuses a folder inside the repo or one that already holds files it didn't make, so `clean` can never delete someone else's `bin/` or `work/`. Shells may not keep variables between tool calls, so set it again in every command:

```sh
export V2_VERIFY_DIR="${TMPDIR:-/tmp}/v2-verify-$(date +%s)"   # once; reuse the printed value after
echo "$V2_VERIFY_DIR"
```

Layout under `$V2_VERIFY_DIR`: `bin/v2` (the build), `home/` (v2's throwaway home), `work/` (projects; put each one here), `evidence/` (proof, kept by cleanup).

## Launch

```sh
V2_VERIFY_DIR=<dir> scripts/verify.sh build
```

It builds the diff page if `cmd/v2/dist/index.html` is missing (`(cd web && npm ci && npm run build)`; the binary embeds `cmd/v2/dist`), then runs `go build -o $V2_VERIFY_DIR/bin/v2 ./cmd/v2`. Ready when it prints `built <dir>/bin/v2`. Rebuild after every code change: the script runs whatever is in `bin/`. There is no server to keep alive; each command is its own process.

## Doctor

```sh
V2_VERIFY_DIR=<dir> scripts/verify.sh doctor
```

Read-only. It exits 0 only if `V2_VERIFY_DIR` is usable, the binary runs (`v2 version dev` for a local build), git, ffmpeg and ffprobe are on `PATH`, and `V2_SERVER` is unset, the offline address `http://127.0.0.1:9`, or a backend that isn't production (compared by host, so a changed case, port or trailing slash is still production). Run it first, and again whenever something looks off.

## Drive

```sh
V2_VERIFY_DIR=<dir> scripts/verify.sh run <project dir> <v2 args...>
```

This runs `bin/v2 <args>` in `<project dir>` (made if missing) with: `HOME=$V2_VERIFY_DIR/home`, `XDG_CONFIG_HOME` unset, `GIT_CONFIG_GLOBAL=/dev/null`, `GIT_CONFIG_NOSYSTEM=1`, a git author and committer, and stub `open` and `xdg-open` first on `PATH`, so a link that v2 would open in the browser is written to `evidence/opened.txt` instead. These are the same things `e2e/main_test.go` and `e2e/fake_site_test.go` set. It prints v2's output, then `exit <code>`, exits with v2's code, and appends all of it to `evidence/transcript.txt`. v2 prints its errors as `Error: <message>`.

`V2_BIN=<path>` runs another binary, such as a release, under the same isolation.

To edit the project between commands, write files in `<project dir>` with ordinary shell commands. The feature map has a recipe for each command: [features/README.md](features/README.md).

## Evidence

```sh
V2_VERIFY_DIR=<dir> scripts/verify.sh snap <project dir> <label>
```

It writes `evidence/<label>.txt` (the `v*` tags, `git log` or `(no commits)`, `git status --porcelain`, the `.v2/` listing, `.v2/assets.json`, a sha256 for every file outside `.git/` and `.v2/`, every symlink with its target, and every executable file) and `evidence/<label>.hashes` (the last three only).

```sh
V2_VERIFY_DIR=<dir> scripts/verify.sh same <label> <label>
```

It diffs two snaps' `.hashes` files, prints `identical: <a> and <b>` or the differing lines, and exits 0 only when they match. The diff and its exit code go in the transcript too. For shell steps that aren't v2 (editing files), append `; echo "rc=$?"` so a failed step can't pass unnoticed.

Proof standards:

- Drive the real binary through `scripts/verify.sh run`. Don't call internal functions, write `.v2/` by hand or use test-only paths.
- Capture the action and the state after it: the transcript has the command, its output and exit code; a `snap` before and after shows what changed.
- Check side effects, not only messages. "restored v1" is a claim; `scripts/verify.sh same v1 <after>` exiting 0 is the proof, and a new `v*` tag shows a version was made.
- Show the change was real before proving it was undone: `same` between the two states you expect to differ must exit 1.
- For a network feature, read the result back from the backend in a second way (`clone` into a new folder and compare hashes), not only the push message.
- `same` only compares what is outside `.git/` and `.v2/`. Use the `.txt` file for versions and stored assets.

## Run the tests

The e2e suite builds its own binary and drives it in temp folders; there are no unit tests.

```sh
go test -count=1 ./...                    # everything, as CI does
go test -count=1 -run TestRestore ./e2e/   # tests whose name matches
```

The tests that talk to a backend start a fake one in the test (`e2e/fake_site_test.go`), with a temp `HOME`; none reach a real backend.

**Release compatibility.** A change to what v2 writes needs proof that a release binary reads it and the other way round. CI uses the release in `OLD_RELEASE` in `.github/workflows/ci.yml`. After `scripts/verify.sh build`, download that release and check it against `checksums.txt` before running it:

```sh
rel=<OLD_RELEASE from ci.yml>; old="$V2_VERIFY_DIR/old"; mkdir -p "$old"
curl -fsSL -o "$old/checksums.txt" "https://v2.video/releases/$rel/checksums.txt"
# macOS: v2-macos.zip, unzipped; the binary is v2. Linux: v2-linux-amd64 or v2-linux-arm64, used as is.
curl -fsSL -o "$old/v2-macos.zip" "https://v2.video/releases/$rel/v2-macos.zip"
(cd "$old" && grep ' v2-macos.zip$' checksums.txt | shasum -a 256 -c - && unzip -q v2-macos.zip -d bin)
export GOCACHE="$(go env GOCACHE)" GOMODCACHE="$(go env GOMODCACHE)" GOPATH="$(go env GOPATH)"   # before HOME changes
HOME="$V2_VERIFY_DIR/home-e2e" V2_OLD_BIN="$V2_VERIFY_DIR/old/bin/v2" V2_SERVER=http://127.0.0.1:9 \
  go test -count=1 -v -run TestReleaseBinaryAndThisOneShareAProject ./e2e/
```

Without `V2_OLD_BIN` that test skips, so look for `--- PASS`, not just `ok`. The test runs the release binary with the environment it was given, and a release build checks for updates once a day and notes that in its config folder. So the command gives it a throwaway `HOME` (keeping Go's caches) and the dead `V2_SERVER`, which keeps your real v2 folder untouched and the check away from production. Use the same three settings for a full `go test ./...` with `V2_OLD_BIN` set. To check by hand, use `V2_BIN="$V2_VERIFY_DIR/old/bin/v2" scripts/verify.sh run ...` for the release's turns: see [features/restore.md](features/restore.md).

**Windows.** `scripts/verify.sh` is POSIX shell. On Windows the e2e suite is the driver: see [features/windows.md](features/windows.md).

Before committing, run `scripts/check.sh` (every linter CI runs).

## Cleanup

```sh
V2_VERIFY_DIR=<dir> scripts/verify.sh clean
```

It first stops any v2 that `run` started and is still running, then removes `home/` (and any login in it), `home-e2e/`, `work/`, `bin/` and the browser stubs, and keeps `evidence/` (and `old/`). Check `evidence/transcript.txt` still exists afterwards.

Most commands exit on their own. `login` waits up to 10 minutes for approval and `diff` serves until stopped. Stop them with `V2_VERIFY_DIR=<dir> scripts/verify.sh stop`, which kills only the v2 processes this script started (it records their IDs), never by name. Killing the `scripts/verify.sh` process itself leaves v2 running. A push leaves its project on the backend you pushed to; say so in your report.
