# Push and clone

`v2 login` signs this computer in with a code approved in the browser. `v2 push` uploads every saved version, media once per file, and prints the project's private link. `v2 clone owner/project` downloads a project with all its versions. This is the only part of the map that needs a backend.

## Sub-features

- `login-code` prints a link and a code, then waits until the code is approved.
- `push-first` uploads every version and prints the project link.
- `push-again` uploads nothing when the backend is up to date.
- `push-signed-out` refuses with `not signed in; run v2 login first`.
- `clone-roundtrip` downloads the project; its files match the pushed folder.
- `logout` signs this computer out.

## How to get to it (user POV)

- `v2 login`, then approve the code in the browser.
- `v2 push` in a project with saved versions.
- `v2 clone <owner>/<project> [folder]`.

## Driving it with scripts/verify.sh

Preconditions:

- `V2_SERVER` is a non-production backend URL from a maintainer, exported in every command; `V2_SITE` is its site if they gave one. Doctor prints `V2_SERVER is set and is not production`.
- That backend runs site code as new as this build. An older one refuses this build's calls with a `Server Error` that says `Object contains extra field ...` (naming `branches` on `clone`, `parents` when a push holds a second version, `branch` or `id` on a branch's push, `sync` or `propose`). That is the backend, not the build: report the step as not verified, with that line.
- You can approve a login code there as a test user, by whatever means the maintainer gave you. Never approve with a real person's account.
- `P="$V2_VERIFY_DIR/work/push"` has one saved version with a media file under `assets/imported/` (see [save-and-log.md](./save-and-log.md)). Give it a `README.md` starting `# <unique name>`; the project is named after it, and a name already used on that account is refused.

- **Signed out.** Run `scripts/verify.sh run "$P" push`. Exit 1; output ``Error: not signed in; run `v2 login` first``.
- **Login.** Start `scripts/verify.sh run "$P" login` in the background (it waits up to 10 minutes; `scripts/verify.sh stop` ends it). Poll `evidence/transcript.txt` until it has `approve code <CODE>`. Approve that code at the printed link while signed in as a test user. The background command then prints `Signed in as <name> (<email>)` and `exit 0`. `evidence/opened.txt` has the link the stub caught.
- **Push.** Run `scripts/verify.sh run "$P" push`. Exit 0; output ends `pushed v1: <site>/<owner>/<project>` (several versions print as `pushed v1-v3: ...`). Run it again: exit 0, `already up to date: ...`.
- **Clone back.** Run `scripts/verify.sh run "$V2_VERIFY_DIR/work" clone <owner>/<project> copy`. Exit 0; `cloned 1 version(s) into copy` (`cloned <N> version(s)` for a project with N versions). Then `scripts/verify.sh snap "$P" pushed`, `scripts/verify.sh snap "$V2_VERIFY_DIR/work/copy" cloned`, and `scripts/verify.sh same pushed cloned`: exit 0 proves the round trip. `cloned.txt` has tag `v1`.
- **Logout.** Run `scripts/verify.sh run "$P" logout`. Exit 0 and it prints nothing; a following `push` is refused as signed out.

## Gotchas

- `scripts/verify.sh run` refuses every network command when `V2_SERVER` is unset or is production. Don't work around it; report the journey as not verified.
- Without `V2_SITE`, printed links start with the backend URL. They are labels then, not pages to open; use the `<owner>/<project>` part for `clone`.
- `login` with a still-valid login prints `Already signed in as ...` and returns at once.
- The pushed project stays on that backend after cleanup. Use a unique project name, and say in the report what you left there.
- The transcript holds the backend URL. Keep evidence out of the repo and out of anything you publish.
