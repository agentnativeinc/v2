# Folders on v2.video

`v2 folders` lists the user's folders on v2.video, with how many videos each holds (those in the folders inside it too), and marks the one this video is in. `v2 folders move "<name>"` puts the pushed video in that folder, making it when the user has none by that name; `v2 folders move "<name>" "<subfolder>"` names a folder inside a folder, one argument per level. `v2 folders remove` takes it out. `v2 push --folder "<name>"` pushes, then does the same move. These are the site's folders, not folders on disk. Needs a backend.

## Sub-features

- `folders-not-pushed` refuses `move` and `remove` before the first push: `this project isn't on v2.video yet. Run v2 push first, then try again`.
- `folders-empty` says `You have no folders on v2.video yet` on an account with none, and names the command that makes one.
- `folders-move-new` makes the folder and files the video: `made the folder <name> and moved this video into it: <link>`.
- `folders-move-nested` makes or reuses a folder inside a folder. It names only what it made: `made the folder <subfolder> and moved this video to <name> / <subfolder>: <link>`, or `made the folder <name> / <subfolder> and moved this video into it: <link>` when both are new.
- `folders-move-org` files an organization's video in the organization's folders when the user owns it, and refuses a member. `v2 folders` there is headed `<org>'s folders on v2.video:`; with none it says `<org> has no folders on v2.video yet.`, plus the command only for an owner.
- `folders-move-same` changes nothing when the video is already there: `already in <name>: <link>`.
- `folders-move-existing` reuses a folder whose name differs only by case or surrounding spaces: `moved to <stored name>: <link>`, no new folder.
- `folders-list` prints `Your folders on v2.video:`, one `<mark> <name> (<n> videos)` line each, A to Z, with `*` on this video's folder and on no other folder that reads the same, then `This video is in <name>.`
- `folders-remove` prints `taken out of its folder: <link>`, then `not in a folder: <link>` when run again.
- `folders-push` runs `push --folder "<name>"`: the push line, then the move line.
- `folders-not-owner` refuses a video the signed-in account doesn't own, for `move`, `remove` and the list alike: `Error: That project doesn't exist or you can't read it.`

## How to get to it (user POV)

- `v2 push` once, then `v2 folders`, `v2 folders move "Clients"`, `v2 folders remove` in the project folder.
- `v2 push --folder "Clients"` in one step.
- On the site, the folder's tile under Your videos holds the video, its card shows the folder chip, and the video page's path shows the folder.

## Driving it with scripts/verify.sh

Preconditions:

- Everything [push-and-clone.md](./push-and-clone.md) needs: a non-production `V2_SERVER` (and `V2_SITE`), and a login approved as a test user.
- `P="$V2_VERIFY_DIR/work/folders"` has one saved version and a `README.md` starting `# <unique name>`. Use folder names unique to this run, such as `verify-cli-$(date +%s)`, written `<A>` and `<B>` below; the test account is shared.

- **Not pushed.** Run `scripts/verify.sh run "$P" folders move "<A>"`. Exit 1 with the `Run v2 push first` error. `folders remove` says the same.
- **Push into a folder.** Run `scripts/verify.sh run "$P" push --folder "<A>"`. Exit 0; `pushed v1: <link>`, then `made the folder <A> and moved this video into it: <link>`.
- **List.** Run `scripts/verify.sh run "$P" folders`. The `<A>` line starts with `*` and says `(1 video)`; the last line is `This video is in <A>.`
- **Same folder.** Run `folders move "<A>"` again: `already in <A>`.
- **Case and spaces.** Run `folders move "  <A in upper case>  "`: `already in <A>`, and `folders` lists no second folder.
- **Move.** Run `folders move "<B>"`: `made the folder <B> ...`; `folders` now marks `<B>`, and `<A>` says `(0 videos)`.
- **Existing folder.** Run `folders move "  <A in upper case>  "` now: `moved to <A>: <link>`, and `folders` marks `<A>` again with no new folder. Run `folders move "<B>"` (`moved to <B>`) before the next step.
- **Nested.** Run `folders move "<A>" "Cuts"`: `made the folder Cuts and moved this video to <A> / Cuts`, and `folders` marks `<A> / Cuts`. Run `folders move "<A>/Cuts"`: a folder at the top with a slash in its name, not the nested one. Run `folders move "<B>"` before the next step.
- **Remove.** Run `folders remove`: `taken out of its folder`. Again: `not in a folder`. `folders` ends `This video isn't in a folder.`
- **Empty account.** `folders-empty` shows only on an account with no folders: run `folders` there before the first move. On an account that has some, report it as not run.
- **Not the owner.** With `D="$V2_VERIFY_DIR"`, sign a second test user in with a second new folder `D2`, running each command as `V2_VERIFY_DIR="$D2" V2_BIN="$D/bin/v2" scripts/verify.sh run ...` (login as in [push-and-clone.md](./push-and-clone.md)), and run its `folders move "<A>"`, `folders` and `folders remove` in `$P`: each exits 1 with `Error: That project doesn't exist or you can't read it.`
- **Second view.** Open Your videos on the site as the same test user: the `<A>` and `<B>` tiles exist, and after a move the card shows the folder chip. Delete both test folders on the site when done; the video stays.

## Gotchas

- `folders` outside a project, or in one never pushed, still lists the folders; it just marks none.
- Names match the way the site's New folder refuses a duplicate: trimmed, ignoring case. The stored spelling wins, so `move "clients"` prints `Clients`.
- `push --folder ""` (or only spaces) is refused before anything uploads: `Error: give the folder a name`.
- If the push succeeds and the move fails, push exits 1 with `pushed, but not moved to the folder`, and the upload is kept. It says to run `folders move` again only when the site couldn't be reached.
- Folders are only ever shown to their owner, so a signed-out second view can't see them.
