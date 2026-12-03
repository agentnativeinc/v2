# Save and list versions

`v2 save` records the whole project as the next version (`v1`, `v2`, ...): text and code through git, media in `.v2/objects/`, plus the prompts and changes that explain it. `v2 log` lists versions newest first.

## Sub-features

- `save-first` makes `v1` with text and a media file.
- `save-next` makes `v2` after a change.
- `save-nothing` makes no version when nothing changed.
- `save-refuse` refuses a save without `--prompt`, `-m` or `--change`.
- `log-list` lists every version with its prompts, changes, recipe and assets.

## How to get to it (user POV)

- `v2 save -m "<title>" --prompt "<the user's words>" --change "<when> <what changed>"`, usually run by the coding agent after each edit.
- `v2 log`.

## Driving it with scripts/verify.sh

Preconditions:

- Doctor exits 0. `P="$V2_VERIFY_DIR/work/save"`; `scripts/verify.sh run "$P" init` exited 0.

- **First save.** Run `mkdir -p "$P/assets/imported" && echo one > "$P/src/edit.txt" && head -c 100000 /dev/urandom > "$P/assets/imported/clip.bin"`, then `scripts/verify.sh run "$P" save -m "first cut" --prompt "make it" --change "first cut"`. Exit 0; output `saved v1 (<n> files, 1 binaries)`. `git -C "$P" tag` lists `v1`; `.v2/assets.json` names `assets/imported/clip.bin` with its sha256 and size.
- **Next save.** Run `echo two > "$P/src/edit.txt"` and `scripts/verify.sh run "$P" save -m "second" --prompt "change it" --change "0:01-0:02 new line"`. Exit 0; `saved v2 ...`; tags are `v1 v2`.
- **Nothing changed.** Run the same save again. Exit 0; output `nothing changed since the last save`; tags are still `v1 v2`.
- **Refusals.** Run `scripts/verify.sh run "$P" save -m x --change y` (no `--prompt`). Exit 1; output starts `Error: save needs at least one --prompt`. Run `scripts/verify.sh run "$P" save --prompt x` (no `-m` or `--change`). Exit 1; output starts `Error: save needs -m`. Tags are unchanged after both.
- **Log.** Run `scripts/verify.sh run "$P" log`. Exit 0; `v2` comes before `v1`; each shows `prompts:`, `changes:`, `recipe:` and `assets:`, and `v1` shows `+ assets/imported/clip.bin`.
- **Proof.** `scripts/verify.sh snap "$P" saved`. `evidence/saved.txt` lists tags `v1 v2` and commits `v2: second`, `v1: first cut`.

## Gotchas

- A save never fails for lack of a git author: with none configured, git's own guess or v2's fallback (`v2 <v2@localhost>`) signs the commit. Don't expect a refusal there.
- Media outside `assets/imported/` or `assets/generated/` still saves, with a `warning: ... outside the project layout` line. Don't treat that warning as a failure.
- A `--prompt`, `-m` or `--change` that looks like a secret (an API key, say) is refused. Use plain words.
- `save` exits 0 when nothing changed. Check `git tag`, not the exit code, to know whether a version was made.
