# Push and clone

`v2 login` signs this computer in with a code approved in the browser. `v2 push` uploads every saved version, media once per file, and prints the project's private link. `v2 clone owner/project` downloads a project with all its versions. This is the only part of the map that needs a backend.

## Sub-features

- `login-code` prints a link and a code, then waits until the code is approved.
- `push-first` uploads every version and prints the project link.
- `push-again` uploads nothing when the backend is up to date.
- `push-only-new` sends only the new version's files on a later push, even after git repacks the folder.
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
- That backend runs site code as new as this build. An older one refuses this build's calls with a `Server Error` that says `Object contains extra field ...` (naming `branches` or `orgs` on `clone`, `parents` when a push holds a second version, `branch` or `id` on a branch's push, `sync` or `propose`). That is the backend, not the build: report the step as not verified, with that line.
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

## A later push sends only the new version

A push sends nothing of a version the backend already has: not its media, its 1080p copy or its git bundle. Git's routine cleanup (`git gc`) rewrites a bundle that spans several commits into new bytes, so a v2 that rebuilt every bundle sent old versions again.

Preconditions: signed in, as in **Login** above. `Q="$V2_VERIFY_DIR/work/push-again"` is a git folder with history before `v2 init`: commit a text file of about 1 MB six times, changing every line each time (`seq 1 40000 | sed "s/^/draft $i line /"`), and give it a `README.md` starting `# <unique name>`.

- **First push.** `scripts/verify.sh run "$Q" init`, `scripts/verify.sh run "$Q" save -m first --prompt p --change c`, then `scripts/verify.sh run "$Q" push`. Exit 0; `pushed v1: ...`.
- **Repack, save, push.** `git -C "$Q" gc -q --aggressive --prune=now`, change one small file, save `v2`, and push. Exit 0; the push prints `uploading <N> file(s), 0.0 MB`, where N is v2's bundle plus its changed files, then `pushed v2: ...`. A v2 that sends v1 again prints about `0.3 MB` here: run the same steps with `V2_BIN` set to a release from before the fix to see the difference.
- **Bytes on the wire.** The `uploading` line is v2's own count. To measure it independently, run the push with `HTTPS_PROXY` pointing at a local proxy that counts the bytes each connection sends. Go doesn't use a proxy for `localhost` or `127.0.0.1`, so a local backend's API calls bypass it; the uploads to storage still go through. Expect a few KB to storage for a one-line change, not the size of v1's bundle.

