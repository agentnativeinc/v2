# Branches

`v2 branch <name>` makes a branch from main's newest version (or `v2 branch <name> vN` from an older one) and moves the folder onto it; saves there are `<name> v1`, `v2`, ... and leave main alone. `v2 switch` moves between branches and main. `v2 sync` brings in what's newer: other pushes to the same branch, then main's newer versions. On a pushed video, collaborators push branches, `v2 propose` asks the owner to merge one, and the owner's `v2 merge <name>` shows a review, then `v2 merge <name> --yes` makes the branch's newest version main's next one and closes the branch. Branches without a push work offline, merge included.

## Sub-features

- `branch-make`: `branch <name>` prints `on <name> now, a new branch from main's V<N>; its saves are <name> v1, v2, ...`. Plain `branch` lists `* <current>` first-column marked, each with its newest version or `no versions yet`.
- `branch-from-older`: `branch <name> v1` with main at V3 puts the folder at V1's files and adds `main is at V3, so <name> is 2 versions behind: it can't be merged until `v2 sync` on it brings main's V2-V3 in`. On a pushed video the count is from v2.video's main, even when the folder has fewer.
- `branch-refusals` (each exits 1 and changes nothing): a name like `v4` or `Bad_Name`, a name in use, a version main doesn't have, or a branch made from another branch (`nothing made: ...`), and `branch <name> vN` with unsaved changes (`can't start <name> from main's V<N>`, listing them).
- `switch`: `switch main` and `switch <name>` print `on <name> now (<newest>)` and the files are byte for byte that version's; `switch nope` is refused.
- `branch-save`: `save` on a branch prints `saved <name> v1`; `log` there lists only the branch's versions and ends `<name> started from main's V<N>`.
- `branch-sync-local`: on a branch never pushed, `sync` refuses unsaved changes, then brings main's newest in with both sides' changes in the files. With nothing new it prints `already up to date: <name> holds main's newest version, V<N>`.
- `merge-behind`: merging a branch that lacks main's newer versions is refused and names each one.
- `merge-review`: on main, `merge <name>` prints each branch version with its prompts, the files it changes, and `On their yes, run `v2 merge <name> --yes``. The folder doesn't change.
- `merge-yes`: `merge <name> --yes` prints `main's V<N+1> is <name> v<n> now, ...` (on v2.video: `V<N+1> is <name> v<n> now, credited to <who>, ...`); the files match the branch's newest version and `log` shows `(merged from a branch's v<n>)` with all its prompts.
- `merge-stale-review`: a save or push to the branch after the review makes `--yes` print the review again (now with the new version), and merge nothing.
- `branch-closed`: after the merge, `merge`, `switch` and `branch` with that name are refused; on v2.video `save` and `push` on it are refused too, and `sync` there moves the folder to main with the unpushed work left in the files.
- `added-clone`: a collaborator's `clone` says `you were added to this video` and to make a branch, sets `v2.video` and `v2.role` in `.git/config`, and lists the video's branches. `save` on main there is refused.
- `branch-push`: `push` on a branch prints `pushed <name> v<n>: <site>/<owner>/<video>/branch/<name>`; the owner's `branch` lists it under `on v2.video, not in this folder yet`.
- `branch-push-same`: after a second folder pushes the same branch, the first folder's `save` and `push` are refused and say to run `v2 sync`. `sync` brings their version in; `save` is refused until the video is rendered again; the next version has two parents.
- `propose`: the owner's `merge` refuses a branch nobody proposed. `propose` on a pushed branch prints `proposed <name> for merging into main: <branch page>`; `branch` then marks it `proposed`, and later pushes to it are part of the proposal.
- `stopped-move` (e2e only): a `switch`, `branch <name> vN`, local `merge <name> --yes`, `restore` or `sync` stopped while it moves the files makes `save`, `switch`, `restore`, `branch` and `merge` refuse with ``run `v2 <that command>` again to finish it``; running it again finishes, and the files are that version's. `sync --undo` puts a stopped sync's files back.
- `merge-unpushed`: with versions of the branch saved here and never pushed, the owner's `merge <name>` (and `--yes`) refuses with `here was saved and never pushed ... Run `v2 switch <name>` and `v2 push``. A collaborator's `sync` on main after such a merge says the branch was merged without them and leaves it open; `switch <name>` and `sync` there move that work to main, unsaved.
- `branch-merged-name`: `branch <name>` with the name of a branch merged on v2.video is refused (`was merged on v2.video as main's V<N> already`, or after a sync `was merged as v<N> already`).
- `sync-keep-media`: when both sides changed a media file, `sync` refuses and prints `v2 sync --keep mine <file>` and `v2 sync --keep theirs <file>`; each brings the sync in with that side's file.
- `review-imports`: a file CLAUDE.md or AGENTS.md imports (`@docs/style.md`), and a file that one imports, show in the review marked `<- an agent's instructions import it` with their diff.
- `merge-stuck` (e2e only): when a merge made on v2.video can't be brought into a folder, `sync` and `clone` name the merge and say it needs the v2 team.
- `release-branches`: a release older than branches reads a folder with branches as main only, and clones a merged video; it refuses to clone a video its user was added to.

## How to get to it (user POV)

- In a project folder: `v2 branch new-intro`, edit, `v2 save ...`, `v2 switch main`, `v2 merge new-intro`, then `v2 merge new-intro --yes` after saying yes.
- As a collaborator: `v2 clone <owner>/<video>`, `v2 branch <name>`, save, `v2 push`, `v2 sync` when told to, `v2 propose`.

## Driving it with scripts/verify.sh

Preconditions:

- Doctor exits 0. `scripts/verify.sh run` and `snap` below are run with `V2_VERIFY_DIR` exported. Write `E="$V2_VERIFY_DIR/evidence"`.
- Renders use ffmpeg; `<color>` is a word like `red`. Write the color itself into the command (in zsh, `$1:size` would be read as a modifier): `mkdir -p "$P/out" && ffmpeg -nostdin -loglevel error -y -f lavfi -i "color=c=<color>:size=320x180:rate=24:duration=2" -c:v libx264 -pix_fmt yuv420p "$P/out/final.mp4"; echo "rc=$?"`. Called **render `<dir>` `<color>`** below.

The e2e tests behind the new sub-features: `go test -count=1 -run 'TestStopped|TestASecondSync|TestMergeRefusesWhileTheBranch|TestSyncKeepsBranchVersionsTheMerge|TestBranchRefusesTheNameOf|TestSyncStopsWhereBothSides|TestMergeMarksFilesTheInstructionsImport|TestMergeShowsALockfileWithAValue' ./e2e/`.

### Offline: make, switch, sync and merge in one folder

`P="$V2_VERIFY_DIR/work/branches"`, no `V2_SERVER`.

- **Main V1-V3.** `scripts/verify.sh run "$P" init`; `echo one > "$P/src/edit.txt" && echo intro > "$P/src/intro.txt"; echo "rc=$?"`; `save -m one --prompt "make it" --change "first cut"`; then `echo two > "$P/src/edit.txt"` and `save -m two ...`, `echo three > "$P/src/edit.txt"` and `save -m three ...`. Each prints `saved v<N>`.
- **Make.** `branch` prints `* main (v3)`. `branch new-intro` prints `on new-intro now, a new branch from main's V3; ...`. `branch` now lists `  main (v3)` and `* new-intro (no versions yet)`.
- **Save on it.** `echo "new intro" > "$P/src/intro.txt"`, `save -m "new intro" --prompt "redo the intro" --change "new intro"` prints `saved new-intro v1`. `log` shows only `new-intro v1` and ends `new-intro started from main's V3`. `snap "$P" on-new-intro`.
- **Switch.** `switch main` prints `on main now (v3)`; `snap "$P" main-v3`; `same on-new-intro main-v3` exits 1 on `src/intro.txt`. `switch new-intro` prints `on new-intro now (new-intro v1)`; `snap "$P" back`; `same on-new-intro back` exits 0. `switch nope` exits 1: `nothing switched: there is no branch nope`.
- **From an older version.** `switch main`, then `branch old-cut v1`: it prints the `on old-cut now ... from main's V1` line and `main is at V3, so old-cut is 2 versions behind: ...`; `cat "$P/src/edit.txt"` prints `one`.
- **Refusals.** From old-cut: `branch other` exits 1, `this folder is on old-cut. Run `v2 switch main` first`. `switch main`, then each exits 1 with `nothing made`: `branch v4` (`v1, v2, ... are main's own versions`), `branch Bad_Name`, `branch new-intro` (`there is a branch called new-intro already`), `branch late v9` (`main has no V9`). `echo x >> "$P/src/edit.txt"`, `branch dirty v1` exits 1 with `can't start dirty from main's V1` listing `M src/edit.txt`, and the file keeps the `x`; undo it with `git -C "$P" checkout -- src/edit.txt`.
- **Behind main.** `switch old-cut`, `echo "old cut music" > "$P/src/music.txt"`, `save -m music --prompt "add music" --change music` (`saved old-cut v1`). `switch main`, `merge old-cut` exits 1: `old-cut was made from main's V1, so main's V2 "two", V3 "three" aren't in it ...`.
- **Sync.** `switch old-cut`. `echo y > "$P/src/music.txt"`, `sync` exits 1 (`save first`, listing `M src/music.txt`); undo it with `git -C "$P" checkout -- src/music.txt`. `sync` prints `brought in main's V3. Your changes and theirs are both in the files now.`; `src/edit.txt` is `three` and `src/music.txt` is still there. `save -m "with main's V3" --prompt "bring in main" --change synced` prints `saved old-cut v2`; `sync` again prints `already up to date: old-cut holds main's newest version, V3`. `snap "$P" old-cut-v2`.
- **Review.** `switch main`, `snap "$P" before-merge`, `merge old-cut`: it lists `old-cut v1` and `v2` with their prompts, `+ src/music.txt`, and ends `Merging makes old-cut v2 main's V4. ... On their yes, run `v2 merge old-cut --yes`.` `snap "$P" after-review`; `same before-merge after-review` exits 0 and `after-review.txt` still has tags `v1 v2 v3`.
- **Merge.** `merge old-cut --yes` prints `main's V4 is old-cut v2 now, with its prompts; this folder is on it, and old-cut is closed`. `snap "$P" merged`; `same old-cut-v2 merged` exits 0; `merged.txt` has tag `v4` and top commit `v4: with main's V3`. `log` shows `v4 ... (merged from a branch's v2)` with both prompts.
- **Closed.** Each exits 1: `merge old-cut` (`was merged as main's V4 already`), `switch old-cut` (`it's closed`), `branch old-cut` (`was merged as v4 already`).
- **A save after the review.** `branch outro`, `echo outro > "$P/src/outro.txt"`, `save -m outro --prompt "add an outro" --change outro`, `switch main`, `merge outro` (review ends `Merging makes outro v1 main's V5`). `switch outro`, `echo "outro 2" > "$P/src/outro.txt"`, `save -m "outro 2" --prompt "longer outro" --change "outro 2"`, `switch main`. `merge outro --yes` prints the review again, now listing `outro v2` and `Merging makes outro v2 main's V5`, and `git -C "$P" tag` still ends at `v4`. A second `merge outro --yes` prints `main's V5 is outro v2 now ...`.

### Network: a collaborator's branch, sync, propose and merge

Preconditions:

- Everything [push-and-clone.md](./push-and-clone.md) needs, for two test users: the owner, signed in with `V2_VERIFY_DIR="$D"` (your first folder), and a collaborator, signed in with a second new folder `D2` and `V2_BIN="$D/bin/v2"` (one home each). Run every collaborator command as `V2_VERIFY_DIR="$D2" V2_BIN="$D/bin/v2" scripts/verify.sh run ...`. `<collab>` is the collaborator's email.
- `P="$D/work/net"`: `init`, a `README.md` of `# <unique name>`, `.v2/config.json` of `{"assemble":"echo","render":"out/final.mp4"}`; render `$P` red and save `main one` (with `src/edit.txt` and `src/intro.txt`), render `$P` blue and save `main two`; `push`; `people add <collab>`.

- **Clone as collaborator.** `run "$D2/work" clone <owner>/<video> mine` (`C="$D2/work/mine"`) says `you were added to this video: cd mine, make a branch ...`; `git -C "$C" config --get-regexp '^v2\.'` lists `v2.video` and `v2.role`. `echo y >> "$C/src/edit.txt"` and `save -m x --prompt x --change x` exits 1: `on this video only its owner adds to main`; undo the edit with `git -C "$C" checkout -- src/edit.txt`.
- **Push a branch.** In `C`: `branch new-intro`, `echo "new intro" > "$C/src/intro.txt"`, render `$C` green, `save -m "new intro" --prompt "redo the intro" --change "0:00-0:02 new intro"`, `push`: `pushed new-intro v1: <site>/<owner>/<video>/branch/new-intro`. Again: `already up to date`. Second view: the owner's `branch` in `P` lists `new-intro (v2.video has v1, by <name>)` under `on v2.video, not in this folder yet`.
- **Not proposed, then propose.** In `P`: `merge new-intro` exits 1: `new-intro isn't proposed yet. Someone on it asks for a merge first, with `v2 propose` on that branch`. In `C`: `propose` prints `proposed new-intro for merging into main: <site>/<owner>/<video>/branch/new-intro`; `branch` shows `new-intro (v1; v2.video has v1, by <name>, proposed)`.
- **Two folders on one branch.** `run "$D2/work" clone <owner>/<video> mine2` (`C2`) says `branches on v2.video: new-intro (v1, by <name>)`. In `C2`: `switch new-intro` (`on new-intro now (new-intro v1)`), `echo "outro by the second folder" > "$C2/src/outro.txt"`, `save -m outro ...`, `push` (`pushed new-intro v2`). In `C`: `echo "longer intro" > "$C/src/intro.txt"`, render `$C` yellow, then `save -m "longer intro" --prompt "make the intro longer" --change "0:00-0:02 longer intro"` and `push` both exit 1: `new-intro has a newer version on v2.video (v2, <name>) ... Run `v2 sync``.
- **Sync the branch.** In `C`: `sync` prints `brought in new-intro v2 from v2.video. Your changes and theirs are both in the files now.`; `src/intro.txt` is `longer intro` and `src/outro.txt` is there. The same `save` exits 1 (`out/final.mp4 is still a video from before `v2 sync` ...`); render `$C` orange and `save` again: `saved new-intro v3`. `push`: `pushed new-intro v3`. `git -C "$C" rev-list --parents -n1 refs/v2/branch/new-intro/v3 | wc -w` prints 3 (two parents).
- **Main moves on.** In `P`: `echo "main three" > "$P/src/edit.txt"`, render `$P` purple, `save -m "main three" ...`, `push` (`pushed v3`). `merge new-intro` exits 1: `new-intro's newest version was made from main's V2, so V3 "main three" isn't in it ...`.
- **Sync main in.** In `C`: `sync` prints `brought in main's V3. ...`; render `$C` teal, `save -m "on main's V3" --prompt "bring in main" --change synced` (`saved new-intro v4`), `push`. `sync` again: `already up to date: new-intro holds main's newest version, V3`. `branch` shows `new-intro (v4; v2.video has v4, by <name>, proposed)`.
- **Review.** In `P`: `snap "$P" net-before-review`, `merge new-intro`: `new-intro's versions (4), made from main's V2 and pushed by <name>`, each version `(by <name>)` with its prompt, the changed files (a changed `AGENTS.md` first, marked `<- instructions an agent working here follows ...`, then its diff), ending `Merging makes new-intro v4 main's V4, credited to <name>. ... On their yes, run `v2 merge new-intro --yes`.` `snap "$P" net-after-review`; `same net-before-review net-after-review` exits 0.
- **A push after the review.** In `C`: `echo credits > "$C/src/credits.txt"`, render `$C` gray, `save -m credits --prompt "add credits" --change credits`, `push` (`pushed new-intro v5`). In `P`: `merge new-intro --yes` prints the review again with `new-intro v5` and `Merging makes new-intro v5 main's V4`; `snap "$P" net-after-second-review`; `same net-before-review net-after-second-review` exits 0.
- **Merge.** In `P`: `merge new-intro --yes` prints `V4 is new-intro v5 now, credited to <name>, with its prompts; this folder is on it, and new-intro is closed`. `snap "$P" net-merged`: tags `v1`-`v4`, top commit `v4: credits`. `snap "$C" collab-v5` with `V2_VERIFY_DIR="$D2"`; `diff "$E/net-merged.hashes" "$D2/evidence/collab-v5.hashes"` prints nothing.
- **Second view.** In `P`'s parent: `clone <owner>/<video> copy`, `snap "$D/work/copy" net-cloned`, `same net-merged net-cloned` exits 0. In `copy`, `log` shows `v4 ... credits` with all five prompts.
- **Closed on v2.video.** In `C`: `echo late > "$C/src/late.txt"`, `save -m late ...` and `push` exit 1: `new-intro was merged into main as V4, so it's closed. Run `v2 sync` ...`. `sync` prints `... this folder is on main's V4 now, with your work since in the files, unsaved. ...`; `branch` shows `* main (v4)` and `src/late.txt` is still there. In `C2`: `switch main`, `sync` (`brought in V3-V4 (V4 is new-intro v5, merged on v2.video)`), then `switch new-intro` and `branch new-intro` exit 1. In `P`: `merge new-intro` exits 1 (`was merged as main's V4 already`).
- **Behind, counted from v2.video.** In `P`: `echo "main five" > "$P/src/edit.txt"`, render `$P` navy, `save -m "main five" ...`, `push` (`pushed v5`). In `C2` (main at V4): `branch old-look v3` prints `main is at V5, so old-look is 2 versions behind: ... V4-V5 in`.

### A release without branches

Preconditions: a checked release older than branches at `$D/old/bin/v2` (download as in [../SKILL.md](../SKILL.md), Run the tests, with `rel=v0.11.3`). `OLD="$D/old/bin/v2"`.

- **Offline.** `R="$D/work/old"`: `init` and `mkdir -p "$R/assets/imported" && echo "main one" > "$R/src/edit.txt" && head -c 65536 /dev/urandom > "$R/assets/imported/a.bin"; echo "rc=$?"`, `save -m "main one" ...`, `snap "$R" old-v1`; `branch new-intro`, change both files the same way (`branch one`), `save -m "branch one" ...`. `V2_BIN="$OLD" scripts/verify.sh run "$R" log` lists only `v1 ... main one`, on the branch and again after `switch main`. On main: `echo "main two" > "$R/src/edit.txt"`, `save -m "main two" ...`, then `V2_BIN="$OLD" ... restore v1` prints `restored v1 (saved as v3)`; `snap "$R" old-restored`; `diff <(grep -v ' ./AGENTS.md$' "$E/old-v1.hashes") <(grep -v ' ./AGENTS.md$' "$E/old-restored.hashes")` prints nothing; `branch` (new build) lists `* main (v3)` and `new-intro (v1)`.
- **Network.** After the network section: `V2_BIN="$OLD" scripts/verify.sh run "$D/work" clone <owner>/<video> old-copy` clones 5 versions (V5 from the last step), and the merge is the same commit there: `git -C "$D/work/old-copy" rev-parse v4` equals `git -C "$D/work/copy" rev-parse v4`. As the collaborator, `V2_VERIFY_DIR="$D2" V2_BIN="$OLD" scripts/verify.sh run "$D2/work" clone <owner>/<video> old-mine` exits 1: `You're a collaborator on this video. Update v2 ...`.
- **e2e.** `merge-stuck` needs v2.video to fail on purpose, so prove it with the fake site: with the release settings from [../SKILL.md](../SKILL.md), `go test -count=1 -v -run 'TestAMergeTheFolderCantBringInIsNamed|TestReleaseBinarySeesMainOnlyWithBranches|TestOwnerSyncsUnderAReleaseSave' ./e2e/` shows three `--- PASS`.

## Gotchas

- Main's versions print as `v3` in `branch` and `switch` but `V3` in branch messages; `branch <merged name>` says `merged as v4`, the others `V4`.
- `branch <name>` from main's newest doesn't check v2.video; only `branch <name> vN` counts how far behind v2.video's main it is.
- `save` on a pushed video asks v2.video first, so it is refused with the same `Run `v2 sync`` as `push` when someone pushed the branch.
- After a sync that combined both sides, `save` refuses the old render; render again first.
- A release binary run in a folder that is on a branch saves main's next version from the branch's files (seen with v0.11.3): its `save` there tags the branch's work as `v<N+1>`, and `switch main` lands on it. Run release binaries on main only.
- The collaborator's folder gets the build's own `AGENTS.md` text, so a merge review shows `AGENTS.md` changed when the two folders' binaries differ.
- Both test users and the pushed video stay on that backend; say so in the report.
