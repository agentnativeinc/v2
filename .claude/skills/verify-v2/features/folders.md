# Folders on v2.video

`v2 folders` lists the user's folders on v2.video, with how many videos each holds, and marks the one this video is in. `v2 folders move "<name>"` puts the pushed video in that folder, making it when the user has none by that name; `v2 folders remove` takes it out. `v2 push --folder "<name>"` pushes, then does the same move. These are the site's folders, not folders on disk. Needs a backend.

## Sub-features

- `folders-not-pushed` refuses `move` and `remove` before the first push: `this project isn't on v2.video yet. Run v2 push first, then try again`.
- `folders-empty` says `You have no folders on v2.video yet` on an account with none.
- `folders-move-new` makes the folder and files the video: `made the folder <name> and moved this video into it: <link>`.
- `folders-move-same` changes nothing when the video is already there: `already in <name>: <link>`.
- `folders-move-existing` reuses a folder whose name differs only by case or surrounding spaces: `moved to <stored name>: <link>`, no new folder.
- `folders-list` prints `Your folders on v2.video:`, one `<mark> <name> (<n> videos)` line each, A to Z, with `*` on this video's folder, then `This video is in <name>.`
- `folders-remove` prints `taken out of its folder: <link>`, then `not in a folder: <link>` when run again.
- `folders-push` runs `push --folder "<name>"`: the push line, then the move line.
- `folders-not-owner` refuses a video the signed-in account doesn't own: `Error: That project doesn't exist or you can't read it.`

## How to get to it (user POV)

- `v2 push` once, then `v2 folders`, `v2 folders move "Clients"`, `v2 folders remove` in the project folder.
- `v2 push --folder "Clients"` in one step.
- On the site, the folder's tile under Your videos holds the video, its card shows the folder chip, and the video page's path shows the folder.

## Driving it with scripts/verify.sh

Preconditions:

- Everything [push-and-clone.md](./push-and-clone.md) needs: a non-production `V2_SERVER` (and `V2_SITE`), and a login approved as a test user.
- `P="$V2_VERIFY_DIR/work/folders"` has one saved version and a `README.md` starting `# <unique name>`. Use folder names unique to this run, such as `verify-cli-$(date +%s)`, written `<A>` and `<B>` below; the test account is shared.

- **Not pushed.** Run `scripts/verify.sh run "$P" folders move "<A>"`. Exit 1 with the `Run v2 push first` error. `folders remove` says the same.
- **Push into a folder.** Run `scripts/verify.sh run "$P" push --folder "<A>"`. Exit 0; `pushed v1-v1: <link>`, then `made the folder <A> and moved this video into it: <link>`.
- **List.** Run `scripts/verify.sh run "$P" folders`. The `<A>` line starts with `*` and says `(1 video)`; the last line is `This video is in <A>.`
- **Same folder.** Run `folders move "<A>"` again: `already in <A>`.
- **Case and spaces.** Run `folders move "  <A in upper case>  "`: `already in <A>`, and `folders` lists no second folder.
- **Move.** Run `folders move "<B>"`: `made the folder <B> ...`; `folders` now marks `<B>`, and `<A>` says `(0 videos)`.
- **Remove.** Run `folders remove`: `taken out of its folder`. Again: `not in a folder`. `folders` ends `This video isn't in a folder.`
- **Not covered by these steps.** `folders-empty` needs an account with no folders, and `folders-not-owner` needs a second test account signed in inside this project. The shared test account has folders, so check those two only when the maintainer gives you such accounts; otherwise report them as not run.
- **Second view.** Open Your videos on the site as the same test user: the `<A>` and `<B>` tiles exist, and after a move the card shows the folder chip. Delete both test folders on the site when done; the video stays.

## Gotchas

- `folders` outside a project, or in one never pushed, still lists the folders; it just marks none.
- Names match the way the site's New folder refuses a duplicate: trimmed, ignoring case. The stored spelling wins, so `move "clients"` prints `Clients`.
- `push --folder ""` (or only spaces) is refused before anything uploads: `Error: give the folder a name`.
- If the push succeeds and the move fails, push exits 1 with `pushed, but not moved to the folder`. The upload is kept; run `folders move` again.
- Folders are only ever shown to their owner, so a signed-out second view can't see them.
