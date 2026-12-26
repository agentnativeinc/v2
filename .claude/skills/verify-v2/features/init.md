# Start a project

`v2 init` turns the current folder into a v2 project: a git repo, v2's store in `.v2/`, ignore rules, and a v2 section in `AGENTS.md` that teaches coding agents to save versions. Running it again changes nothing the user wrote.

## Sub-features

- `init-new` sets up an empty folder.
- `init-existing` keeps an existing git history and `.gitignore` lines.
- `init-twice` is safe to run again.
- `guide` prints the agent instructions for this build, in any folder.

## How to get to it (user POV)

- `cd my-video && v2 init`.

## Driving it with scripts/verify.sh

Preconditions:

- Doctor exits 0. `P="$V2_VERIFY_DIR/work/init"` doesn't exist yet.

- **New folder.** Run `scripts/verify.sh run "$P" init`. Exit 0; output starts `v2 project ready in <P>`. `P` now has `.git/`, `.v2/objects/`, `.v2/assets.json` containing `{}`, `.gitignore` with a block from `# stored by v2, not git ...` to `# end v2` that holds `.v2/*` (with `!.v2/assets.json`, `!.v2/commit.json`, `!.v2/config.json` and `!.v2/ignore` kept), `/assets/` and `/out/`, `AGENTS.md` with one `<!-- v2: start -->` line, `CLAUDE.md` containing `@AGENTS.md`, folders `assets/imported/`, `assets/generated/`, `assets/scratch/`, `src/`, `scripts/` and `out/`, plus `README.md`, `.v2ignore` and `.v2/config.json`.
- **Twice.** Run the same command again. Exit 0; `grep -c '<!-- v2: start -->' "$P/AGENTS.md"` is still `1` and `grep -c '^# end v2$' "$P/.gitignore"` is still `1`.
- **Existing repo.** Set `Q="$V2_VERIFY_DIR/work/existing"`, run `mkdir -p "$Q" && git -C "$Q" init -q`, write `out/` to `$Q/.gitignore`, and commit it with `git -C "$Q" -c user.name=t -c user.email=t@t commit -qam x` after `git -C "$Q" add -A`. Record `git -C "$Q" log --format=%H`. Run `scripts/verify.sh run "$Q" init`. The log is unchanged and `.gitignore` still starts with `out/`.
- **Guide.** In an empty folder `G="$V2_VERIFY_DIR/work/guide"`, run `scripts/verify.sh run "$G" guide`. Exit 0; the output starts `<!-- v2: start -->`, and the same text is in `$P/AGENTS.md`. `G` is still empty.
- **Proof.** `scripts/verify.sh snap "$P" init` and cite `evidence/init.txt`; its `git log` section reads `(no commits)`.

## Gotchas

- init refuses a folder too broad to be one video: home, Desktop, Documents, Downloads, Movies, Music, Pictures, `/`, `/tmp` and the like (`Error: v2 won't track all of ...`). Under `scripts/verify.sh`, home is `$V2_VERIFY_DIR/home`. Use a folder under `work/`.
- init needs git, ffmpeg and ffprobe on `PATH`; without them it exits 1 with an install hint.
- `init` makes no version. `git tag` is empty until the first `save`.
