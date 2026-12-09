# Restore a version

`v2 restore vN` puts every file back exactly as it was in version N, media included, and saves that as a new version, so nothing in between is lost. It refuses when unsaved changes would be lost.

## Sub-features

- `restore-exact` brings back version N byte for byte, files added since removed.
- `restore-new-version` saves the result as the next version, titled `restore vN`.
- `restore-dirty` refuses while there are unsaved changes, and changes nothing.
- `restore-missing` refuses a version that doesn't exist.
- `restore-release` reads across a release binary: each restores what the other saved.

## How to get to it (user POV)

- `v2 restore v1`, after finding the version with `v2 log`.

## Driving it with scripts/verify.sh

Preconditions:

- Doctor exits 0. `P="$V2_VERIFY_DIR/work/restore"`; `scripts/verify.sh run "$P" init` exited 0 (init makes `src/` and `assets/`).

- **Save v1.** Run `mkdir -p "$P/assets/imported" && echo one > "$P/src/edit.txt" && head -c 100000 /dev/urandom > "$P/assets/imported/clip.bin"; echo "rc=$?"`, then `scripts/verify.sh run "$P" save -m one --prompt "make it" --change "first cut"` (exit 0, `saved v1 (...)`) and `scripts/verify.sh snap "$P" v1`.
- **Change and save v2.** Run `echo two > "$P/src/edit.txt" && rm "$P/assets/imported/clip.bin" && echo new > "$P/src/new.txt"; echo "rc=$?"`, then `scripts/verify.sh run "$P" save -m two --prompt "change it" --change "second cut"` (exit 0, `saved v2 (...)`) and `scripts/verify.sh snap "$P" v2`.
- **The change is real.** Run `scripts/verify.sh same v1 v2`. Exit 1; it lists `clip.bin`, `src/edit.txt` and `src/new.txt`.
- **Restore.** Run `scripts/verify.sh run "$P" restore v1`. Exit 0; it prints `saved v3 (...)` (the restore's own save), then `restored v1 (saved as v3)`. In a project that was pushed or cloned, a line between them tells the agent to run `v2 push` so v2.video shows the new version; that line is expected.
- **Prove it.** Run `scripts/verify.sh snap "$P" after-restore`, then `scripts/verify.sh same v1 after-restore`. `identical: v1 and after-restore` and exit 0 mean byte-identical to v1: the media back and `src/new.txt` gone. `evidence/after-restore.txt` lists tags `v1 v2 v3`, the top commit `v3: restore v1`, and an empty `git status`.
- **Dirty folder.** Run `echo x >> "$P/src/edit.txt"` and `scripts/verify.sh run "$P" restore v2`. Exit 1; output starts `Error: can't restore v2:` and lists the unsaved change. Tags are unchanged and the edited file still has the `x`.
- **Missing version.** Run `scripts/verify.sh run "$P" restore v99`. Exit 1; output `Error: no version v99; run `v2 log` to see versions`.
- **Release binary.** With a checked release at `$V2_VERIFY_DIR/old/bin/v2` (see [../SKILL.md](../SKILL.md), Run the tests), in a new project `R`: `V2_BIN="$V2_VERIFY_DIR/old/bin/v2" scripts/verify.sh run "$R" init` and save `v1` with the release; save `v2` with the new build (no `V2_BIN`); then run `log` with each binary (both list both versions), `restore v1` with the new build and `restore v2` with the release, with snaps named `rel-v1` and `rel-v2` after the two saves and `rel-restored-v1` and `rel-restored-v2` after the two restores. Only `AGENTS.md` and `.gitignore` may differ (see Gotchas), so compare without them: `E="$V2_VERIFY_DIR/evidence"; for n in 1 2; do diff <(grep -v -e ' ./AGENTS.md$' -e ' ./.gitignore$' "$E/rel-v$n.hashes") <(grep -v -e ' ./AGENTS.md$' -e ' ./.gitignore$' "$E/rel-restored-v$n.hashes"); done` (bash or zsh) must print nothing.

## Gotchas

- `same` compares what is outside `.git/` and `.v2/` (contents, symlinks and executable bits); that is what restore promises to bring back.
- Restore brings back everything v2 saved. Today's `.v2ignore` and files git ignores stay as they are.
- `restore` of the latest version, with nothing unsaved, prints `nothing changed since the last save`, then `already at vN's state; nothing to restore`, and makes no new version. Restoring an older version the folder already matches still saves a new one.
- Every save and restore rewrites the v2 section of `AGENTS.md` and v2's block in `.gitignore` with the running binary's own text (a release such as v0.10.2 lists `.v2/objects/` and `.v2/hashcache` there; this build lists `.v2/*`). Across two binaries those two files differ by design; with one binary they match.
