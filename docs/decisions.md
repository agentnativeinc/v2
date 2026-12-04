# v2: design decisions

This file records v2's design decisions and the reasons for them, newest at the bottom.

## Scope (2026-10-22)
- v2 started as a local version-control CLI for one user. Cloud, forking, sharing and a desktop app were out of scope.
- **Why:** the local tool is the part a user touches every day.

## Language and platform (2026-10-22)
- The CLI is called `v2` and written in Go. It shells out to the installed `git` and prints a clear error if git is missing.
- It runs on macOS and Linux (Linux added 2026-11-12). On the Mac, files are materialized with APFS clones (`clonefile`), so copies are instant and take no extra disk. Linux uses `FICLONE` (btrfs, XFS). ext4 has no reflink, so saves and imports there copy, like exFAT on the Mac. Restore and clone tell the hash cache what they placed, so the next save doesn't copy it again.
- **Why:** a single static binary, git does the hard text diffing, and clones keep huge video files from doubling disk use.

## Two trackers (2026-10-22)
- **git** tracks the "recipe". That is every text file (code, cut lists, transcripts, prompts, lockfiles).
- **The content store** (`.v2/objects/ab/cd…`) holds every binary exactly once, named by its sha256. git never sees these files.
- **`assets.json` is git-tracked.** It maps each binary's path to `{sha256, size, source}`, so git history knows which exact bytes belong to each version without storing them.
- `source` is `imported` (came in through `v2 import`) or `derived` (anything the agent made).
- **Why:** git chokes on GB-sized binaries. Hashing gives dedup for free and lets restore verify it got the exact bytes back.

## On-disk layout (2026-10-22)
```
project/
├── <agent's files, any layout>
├── .git/
└── .v2/
    ├── objects/      binaries by sha256          (git-excluded)
    ├── assets.json   path → {sha256,size,source} (git-tracked)
    ├── commit.json   per-save metadata           (git-tracked)
    ├── hashcache     path+size+mtime → sha256    (not tracked)
    └── ignore        node_modules, caches, .DS_Store
```

## Commits (2026-10-22)
- A save is called a "commit", not a "checkpoint". `commit.json` stores the prompt, a plain-language `--changes` summary with timestamps, the assembly command, the ffmpeg version and the preview path.
- Each save gets a git tag `vN`.
- Restore never rewrites history. It brings back exact bytes, then auto-saves as a new version.
- **Why:** history only moves forward, so every version stays restorable.

## Generated assets and previews (2026-10-22)
- Generated assets (Blender, ElevenLabs, FLUX, Suno) are never re-rendered. They're stored as bytes.
- Only the final assembly can be rebuilt from the recipe. Its output (`final.mp4`) is kept as a deletable preview cache.
- **Why:** generative tools aren't deterministic, and re-running them costs money.

## No operation schema (2026-10-22)
- Agents read raw diffs of ffmpeg and Remotion code, so there's no shared timeline format. Human-readable changes come from `--changes`. A framework layer is parked.
- **Why:** `v2` must work with whatever stack the agent uses.

## Agents learn the tool from a skill (2026-10-22)
- A skill file teaches agents to use `v2`, and `v2 init` also writes `AGENTS.md` as the fallback for Codex.

## CLI framework is cobra (2026-10-23)
- Use `cobra` (which brings `pflag`), not the stdlib `flag` package.
- **Why:** stdlib `flag` stops at the first positional argument, so `v2 import a.mp4 --to x` silently misreads `--to`. Cobra finds flags anywhere and leaves room to grow.

## Module path is `github.com/agentnativeinc/v2` (2026-11-24, org renamed 2026-11-25)
- It matches the repo.
- Go reads a path ending in `/v2` as "major version 2", so `go install ...@v0.x` fails. That costs nothing: `go install` never worked here (see README).

## CLI behaviour (2026-10-23)
- Bare `v2` prints help and exits 0.
- Unknown commands and errors print to stderr and exit 1.
- **Why:** agents decide success from the exit code.

## Importing across disks copies, and says so (2026-10-23)
- `clonefile` only works within one APFS volume. When importing from an SD card or external drive, v2 falls back to a real byte copy, prints `copying N GB from another disk…` and shows progress. On Linux it prints `copying N GB…`, because most Linux disks can't clone at all.
- **Why:** a silent fallback would make a 50 GB import look frozen for minutes.

## Put clones first, hashes the clone, always replaces (2026-10-23)
- `Put` clones the file into a temp name, hashes the clone, then atomically renames it to `objects/<sha>`, replacing any existing object.
- **Why:** hashing the original would race with an agent still writing it. You can't check whether an object exists before hashing, because the hash is its name. Replacing costs nothing extra and heals a corrupted object.
- `Get` re-hashes before placing the file, so corrupted bytes are never handed back.

## git errors show git's own message (2026-10-23)
- A failed git command returns `git <subcommand>: <git's message>`. It uses stderr, or stdout when stderr is empty (git prints "nothing to commit" to stdout).
- Missing git or ffmpeg says how to install it. On the Mac that is `xcode-select --install` and `brew install ffmpeg`. On Linux it is the command for the package manager on PATH (apt, dnf, pacman, apk, zypper), without `sudo` for root, else "with your package manager". The Mac message also covers the `/usr/bin/git` stub that exists without Command Line Tools.
- **Why:** agents act on git's exact wording, and the prefix tells them which step failed.

## init leaves an existing repo alone (2026-10-23)
- If `.git` exists, init keeps its history and never edits `.gitignore`. v2's exclusions go in `.git/info/exclude`, which is local and never committed.
- Init only creates files that are missing, so running it twice changes nothing.
- **Why:** a project may already be a git repo, and v2 must not rewrite it.

## assets.json paths are relative, fingerprints come from bytes only (2026-10-23)
- Keys in `assets.json` are paths relative to the project root, with forward slashes (`assets/intro.mp4`).
- The sha comes only from a file's bytes, never from its path or the machine it's on.
- **Why:** moving the project, cloning it to another machine or renaming a file never changes a fingerprint. Only the map key changes.

## Skip list is separate from .gitignore (2026-10-23)
- Media projects often gitignore `*.mp4` and footage folders because git can't handle them. v2 must still store those files, so it can't treat `.gitignore` as "don't save".
- v2's skip list (`node_modules/`, `.DS_Store`, caches) means "don't save anywhere".

## Imports land in assets/<name>, collisions refuse (2026-10-23)
- `v2 import <files>` puts each file at `assets/<basename>`.
- If `assets/<name>` already holds different bytes, import refuses and points to `--as <name>`. If the bytes are identical, it's a no-op that still makes sure the file is stored and recorded. `--as` takes one file and a plain name (no folders).
- **Why (collision default):** suffixing (`C0001-2.MP4`) would leave the agent's code pointing at the old clip, and overwriting would silently swap footage under the recipe. Refusing never does either, and `--as` unblocks the agent in one step.

## Copy fallback everywhere, not just import (2026-10-23)
- Tested on real disk images, `clonefile` returns `EXDEV` across volumes and `ENOTSUP` on exFAT even within one volume. It never copies by itself.
- `store.Clone` clones and falls back to a byte copy on exactly those two errors. Any other error stops. Import, `Put` and `Get` all use it, so a project on an exFAT drive works too. Files of 100 MB or more print `copying N from another disk…` (Linux prints `copying N…`) and a progress line every 10%.
- **Why:** working on any drive matters more than speed. The cost is that on exFAT every save copies bytes into `.v2/objects`, which takes extra disk and time.

## Binary means extension list, then NUL sniff (2026-10-23)
- Known media and asset extensions (`.mp4 .mov .wav .png .exr .blend …`, in `internal/walk`) are always binary. Anything else is binary if its first 8 KB contain a zero byte, which is git's rule.
- **Why:** the list catches media that happens to have no NUL bytes up front, and the sniff catches formats nobody listed (`.aep`, files with no extension). The speed difference doesn't matter. Hashing dominates.

## Hash cache key is size + mtime + ctime + inode (2026-10-23)
- A cached hash is trusted only if all four match. Otherwise the file is re-classified and re-hashed.
- **Why:** size + mtime misses a file replaced with the same size and a copied-back mtime (`cp -p`, `rsync -t`, unzip). That would save the wrong hash and make restore return the wrong bytes. The cost is that copying the project folder re-hashes everything once, which is slow anyway.
- Measured on a Mac, hashing 3 GB took 1.15 s (about 4 s per 10 GB, not the 10 to 30 s estimated earlier). A second scan takes 0.00 s. Touching one file re-hashes only that file.

## Hash cache: a file as new as the disk's clock is read again (2026-11-13)
- Each scan first asks the project's disk for its time. That is the mtime of `.v2/clock`, which it makes and deletes. It stays in `.v2/`, not `.v2/objects/`, because `.v2/objects` can be a link to another disk (a big store moved off a full disk), and that disk's clock is the wrong one. v2's `.gitignore` lists `.v2/clock` and `.v2/hashcache.tmp`, and the next scan reuses both names, so a file left by a killed v2 goes away.
- A file whose mtime is not older than the disk's time gets `Racy` in its cache entry. The next scan reads it and compares the hash instead of trusting the key, unless the file's mtime is still after the disk's time. No write made before then can give that mtime unless a tool copies the file's date (`cp -p`, `rsync -t`, unzip), so the key still holds. On FAT, the earlier code missed such a copy at any date, so this is no worse. When the hash matches and the mtime is now older than the disk's time, `Racy` goes away. This is git's "racily clean" rule, with the time taken before the files are read instead of after.
- **Why:** FAT steps mtime by 2 seconds and keeps the inode. So a render redone to the same size right after a save or a restore had the same key, and save said `nothing changed`. The disk's own time has the disk's precision and, on a network disk, the server's clock, so no number is assumed.
- The cost is that a file saved in the same step as its last write is read once more on a later save (150 MB took 0.07 s on a Linux FAT disk image and 0.06 s on a Mac). A file dated in the future (a camera with its clock ahead) is read once, on the first save after that date passes. The read happens in place, so a disk without clones doesn't copy the video into the store again.

## Skip list stays in .v2/ignore (2026-10-23)
- One pattern per line. `name/` skips folders with that name anywhere, a pattern with `/` matches from the project root, and anything else matches a file or folder name anywhere. `.git` and `.v2` are always skipped. Symlinks are left to git.
- Defaults are `node_modules/`, `.DS_Store` and `*.v2tmp` (leftovers from a crashed import).
- **Why:** `init` already writes this file, and `.gitignore` can't be used (see above).

## Assembly command is a config file, a flag overrides (2026-10-23)
- `init` writes `.v2/config.json` with `"assemble": ""` (git-tracked). `save --assemble "<cmd>"` overrides it for that one save only. If neither is set, save warns but still saves.
- **Why:** the config is set once and can't be forgotten. The flag covers a one-off render without editing the file.

## What save does (2026-10-23)
- `v2 save -m "<what was asked>" --changes "<what changed, with timestamps>"`. Both are required, because `log` and the user read them.
- Save walks the project. Every binary goes into the store (hashed once, through the walk's hash callback). Binaries whose cached object is missing get stored again.
- `assets.json` is rewritten to list exactly today's binaries. `source` stays `imported` only while the bytes match what was imported. Otherwise it is `derived`.
- Binary paths go into a v2-managed block in `.git/info/exclude`, rewritten every save and escaped literally (`[`, `*`, `?`, trailing spaces). **Why:** appending forever would keep a deleted binary's path hidden from git, so a text file created there later would be silently untracked.
- `commit.json` records version, message, changes, assemble, the ffmpeg on PATH (`ffmpeg version X`) and `saved_at` (UTC).
- If nothing changed, save prints `nothing changed since the last save`, exits 0 and makes no tag. Tags are `v<max+1>`.
- `--preview` was left for later, when the preview cache got its meaning.

## log shows what each version changed (2026-10-23)
- `v2 log` lists versions newest first, sorted by number (v10 after v9, not after v1). Each one shows the time, message, `--changes`, the recipe files it changed (`M src/Video.tsx`, `A …`, `D …`, leaving out `.v2/`), the binaries it added, changed or removed (`+ clip.mov`, `M …`, `- …`), and the assembly command.
- **Why:** the recipe is what ties a version together, so log puts recipe changes next to the plain-words summary. For full detail an agent can run `git diff v1 v3`.

## Prior art: git-lfs and git-annex (2026-10-23)
- Both already layer a content store on git, which is v2's storage half. They were tested side by side on a 2 GB clip (v1), replaced with 500 MB (v2), then a restore of v1.
- git-lfs and unlocked annex add about 4.3 GB (a store copy, then a full rewrite on checkout). Locked annex adds about 0 but makes files read-only symlinks, so an agent re-rendering in place gets `permission denied`. `annex.thin` adds about 0, but an in-place edit destroyed v1's stored bytes. v2 adds 0 MB with normal files, because of APFS clones.
- Neither has the "why" of a version (prompt, `--changes`, assembly command), automatic binary detection, or a `log` with recipe and asset changes.
- **Decision:** keep v2's own store.

## Restore (2026-10-23)
- `v2 restore vN` works in four steps.
  1. It refuses if anything is unsaved.
  2. It pulls every binary that differs out of the store into a temp file, verified by hash.
  3. Only then does it remove binaries vN doesn't have, run `git restore --source=vN` (no-overlay, so text files vN doesn't have are removed) and rename the binaries into place.
  4. It saves the result as a new version, "restore vN".
- **Unsaved changes are refused (2026-10-24, replacing an earlier auto-save).** Restore lists what is unsaved (`M src/Video.tsx`, `+ out/new.mp4`, `- clip.mov`, up to 10) and says to run `v2 save` first. It touches nothing and makes no version. **Why:** the user or agent has to decide consciously about unsaved work, and auto-saving hides that choice. AGENTS.md tells agents to ask the user before saving or discarding.
- **Failure modes tested.** (a) Files from later versions linger, or newer versions become unrestorable. (b) Unsaved work is overwritten (tested for edited, new and deleted text files and binaries). (c) A corrupted or missing object puts bad bytes in the folder, or leaves it half-restored. Each test was proven to fail when the matching safeguard is removed.
- Measured: restoring a 2 GB clip costs 0 MB of disk and leaves a normal, editable file.

## The preview is a stored binary plus a pointer (2026-10-23)
- `.v2/config.json` has `"preview": "out/final.mp4"`, and `save --preview` overrides it for one save. `commit.json` records the preview path only if that file exists at save time. Otherwise save warns that this version has no preview.
- The preview's bytes are stored like any other binary, so `restore vN` brings back vN's exact render. Deleting `final.mp4` to free disk is allowed. The next save simply has no preview.
- **Why:** no separate cache to keep in sync, and restore already guarantees exact bytes. Re-rendering a missing preview from the `assemble` command is left for later.

## Agents learn v2 from AGENTS.md, which CLAUDE.md imports (2026-10-23)
- `v2 init` appends a marked v2 section (`cmd/v2/agents_section.md`, embedded in the binary) to `AGENTS.md`, and an `@AGENTS.md` line to `CLAUDE.md`. Each is added only if missing, and the user's own content is never changed.
- **Changed from the plan:** there is no separate skill file. Claude Code always loads `CLAUDE.md` but loads a skill only when its description matches, and whether Codex reads Claude-style skills is unverified. Codex reads `AGENTS.md`. One text, two entry points.
- Checked with a fresh Claude Code agent (`claude -p`, project settings only). Asked to change a title and "bring in" a music file with no mention of v2, it ran `v2 import` and `v2 save` on its own, with a timestamped `--changes`. Not yet checked with Codex.

## End-to-end check with a real agent (2026-10-23)
- A throwaway Remotion hello-world project (already a git repo) got `v2 init`, then three agent sessions that never mention v2. (1) "use this clip as the background, render". (2) "new title, white, clip at 50%, render". (3) "I liked the very first version better, go back".
- The agent imported with `v2 import`, filled in `assemble` and `preview` in `.v2/config.json`, saved after each request with timestamped `--changes`, and used `v2 restore v1` for the third. Afterwards the render, footage and code matched v1 byte for byte, the tree was clean, and Remotion's own first commit was untouched.

## .v2/ignore is also git's ignore list (2026-10-24)
- `save` (and `init`) write the `.v2/ignore` patterns into v2's block in `.git/info/exclude`, ahead of the binary paths. The patterns already use `.gitignore` syntax, so they're copied as is.
- **Why:** found in a real project. v1 had no `.gitignore`, so `restore v1` deleted the later one, and git could see `node_modules` again. The next save would have committed about 1 GB of JavaScript into git, and the agent ran `rm -rf node_modules` to prevent it. Now skipped files stay out of git no matter which version's `.gitignore` is on disk, and nothing needs deleting.
- This was hidden on the development machine because a global gitignore already ignored `node_modules/`. The end-to-end tests now run with `GIT_CONFIG_GLOBAL=/dev/null` so they behave like a fresh machine.

## Timed changes at save, and `v2 diff` (2026-10-24)
- **Goal:** a timeline of the agent's changes, where they sit in the video, a link to view, and timestamped comments that feed the next version. Several page designs were prototyped. The chosen one puts versions first (one page, a dock of versions, latest by default), the compare menu on the side, and an accurate timeline.
- **Rejected page designs.** Round 1 had tracks (an editor's layer view, where 39 caption clips read as a technical diff), ribbon (right idea, but split by layer), filmstrip (no playback) and changelog (a list, not a timeline). Round 2 had chapters (only one version visible at a time) and stories (changes below the fold, a presentation rather than a review tool).
- **`save --change`, repeatable.** Each line is a span (`0:04-0:09 text`), a moment (`0:12 text`), a cut (`cut 0:03.4 3.4s text`) or, with no time, the whole video. Times are in the new version's own timeline. `commit.json` now stores `changes: [{from, to, text}]` and `cuts: [{at, removed, text}]`. A backwards span or a malformed cut is refused before anything is saved. **Why:** it is one shell command an agent can write without a temp file, and the shape is what the page needs to place changes and map time across cuts.
- **The old form still works.** `--changes "a; b"` (hidden) is split on `;`, and old `commit.json` files whose `changes` is a string are read the same way, so versions saved before this show up on the page. Old free text with times at the end ("subtitles (0:00-0:20)") lands as a whole-video line.
- **`v2 diff`** serves the page on `127.0.0.1` only and opens the browser. Each version's video is its stored render, streamed straight from `.v2/objects` with range requests (seeking works). Nothing is re-rendered. Durations come from `ffprobe` and dock stills from one `ffmpeg` frame per render, both cached per hash. A version's details are read from git once per run of the server, since a saved version never changes, so seeking doesn't run git. If ffmpeg is missing, the page reads the duration from the video and shows a blank still.
- **Comments stay in the browser (localStorage), and "Copy for Claude" builds the next prompt.** Saving them into the project, so an agent can read them directly, is left for later.
- **Known limit:** comparing across a restore (e.g. v4 = "restore v1", compared with v2) lists the in-between versions' changes, even though the restore undid them, and maps time 1:1.

## "preview" is now "render" (2026-10-24)
- `.v2/config.json`, `commit.json`, the `--render` flag and `v2 log` say `render`. It's the full final video, not a low-res copy, and "preview" suggested a draft. The old name is still read everywhere (config, old `commit.json`, a hidden `--preview` flag), and new saves write only `render`.
- A real low-res preview (e.g. 720p, made at save, only for `v2 diff`) is left for when renders get long or 4K.

## ffmpeg is required (2026-10-24)
- `init`, `save` and `diff` stop with "v2 needs ffmpeg … `brew install ffmpeg`" if ffmpeg or ffprobe is missing. `save` records the ffmpeg version and `diff` uses both for durations and dock stills, so running without it gave quietly worse results.

## `v2 init` refreshes the AGENTS.md section (2026-10-24)
- Running `init` again replaces the text between `<!-- v2: start -->` and `<!-- v2: end -->` with the current instructions. The user's text around it is untouched. Before, `init` skipped AGENTS.md if the section existed, so projects made before `--change`, `v2 diff` and `render` kept telling agents to use `--changes` and `preview`. It is not done on every save, because that would slip an unrelated AGENTS.md edit into a version.

## Finding: renders rebuild byte for byte from recipe + footage (2026-10-24)
- On an APFS clone of a real project, the stored renders were moved out of `.v2/objects` (restore and `v2 diff` then reported them missing). Each version's recipe was checked out, the footage cloned in, and its recorded `assemble` command run. All four came back with the **same sha256** as the stored render. v1 and v4 (`uv run scripts/render.py`, Homebrew ffmpeg 8.0.1) took 13.5 s each. v2 and v3 (`npm ci` from the lockfile, then `npx remotion render`) took 101 s and 108 s.
- This was only tested on the machine that made them. Remotion's renderer and ffmpeg come pinned through `package-lock.json` (`@remotion/compositor-darwin-arm64` 4.0.538), so v2 and v3 have a good chance elsewhere. v1 depends on the system ffmpeg version and macOS's Arial Bold. **Unverified on another machine.**
- So renders could be treated as a cache (dropped to save space, rebuilt on demand), as long as the footage and recipe are kept. Not built.

## Finding: a second project rebuilds too, except a step nobody wrote down (2026-10-25)
- The same test ran on an APFS clone of another project (4 versions, Remotion). With the stored renders removed, all four rebuilt **byte for byte** (about 1 min each) from recipe + footage.
- It also has a second derived file, `public/src.mp4`. That is a 1080p H.264 copy of the 4K HEVC footage that the Remotion code plays. The command that made it is recorded nowhere (not in `assemble`, the code or any commit), so with it removed the render fails (404 on `public/src.mp4`). The command could be recovered only because x264 writes its settings into the file (`crf=18`). `ffmpeg -i assets/IMG_0001.mov -vf scale=1920:1080 -c:v libx264 -crf 18 -c:a aac public/src.mp4` reproduces it byte for byte.
- Lesson: a version is rebuildable only if every step that makes a derived file is in the recipe. Options include an `agents_section.md` rule ("put every derived-file step in the assemble command or a build script") or keeping derived intermediates stored, as today.

## Renders stay as they are (2026-10-26)
- Keep storing every render and derived intermediate, as today. No `agents_section.md` rebuild rule, no renders-as-cache. Revisit later.

## End-to-end tests only, no unit tests (2026-10-26)
- The 4 unit test files (`cmd/v2/changes_test.go`, `internal/{gitx,store,walk}`) were removed. The end-to-end files (in `e2e/`) run the built binary. Never add unit tests. New behaviour gets an end-to-end test.
- Lost with the unit tests were `TestProbeShape` (rotated phone video shape) and the old-`commit.json` reading checks. Re-cover them end to end if those paths change.

## Framework layout for new projects (2026-10-27)
- `v2 init` in an empty folder makes `assets/imported/`, `assets/generated/`, `src/`, `scripts/`, `out/` and `README.md`, and sets `"layout": 1` in `.v2/config.json`. Existing folders are left as they are (like create-next-app). A test on 28 files showed footage and generated media can't be told apart reliably (10 of 28 placed with confidence, 1 wrong).
- `v2 save` refuses misplaced files and says where each belongs. The agent moves them and fixes references. There is no auto-move, because it could break paths. The top level holds config files only. Dot-folders (`.claude/`) are allowed. `public/` gets a hint to point Remotion or Vite at `assets/`.
- Files in `assets/` never change once saved, and a new version gets a new name. A restore is exempt, since it brings back older bytes on purpose.
- Source comes from the folder. `assets/imported/` is imported, and everything else is derived.
- `.gitignore` (committed) replaces `.git/info/exclude` in new projects, so the rules travel with the project.
- No tool lock. Projects pin packages with `package-lock.json` or `uv.lock`, and v2 stores every render and generated file, so old versions never need re-rendering. A refusing `v2.lock` and a `v2 render` were built, tested and removed as over-engineering. Tool-pinning options looked at were mise, Nix, Hermit, DotSlash and Pixi. Font determinism is out of scope.
- `commit.json` no longer records the ffmpeg version. Old files still read.

## Restore and ignored files; .v2ignore (2026-10-27)
- Bug: `v2 restore v1` brought back v1's `.gitignore`, so the restore's save committed a `.env` that was gitignored later (API keys into history), and restoring forward then deleted it from disk. Fix: restore records what git ignores before going back and keeps ignoring it in `.git/info/exclude` (local, never committed).
- `.v2ignore` at the project root lists what v2 never saves, in the same format as `.gitignore`. It is committed with the project, and agents may add tool caches to it. Older projects keep `.v2/ignore`, and both are read. A restore keeps today's `.v2ignore`. Defaults are `node_modules/ __pycache__/ .venv/ venv/ .env .env.* dist/ build/ .next/ .cache/ media/ .hyperframes/artifacts/` and temp files. `output/` and `renders/` are deliberately not ignored, so save points renders to `out/` instead of losing them.
- Why not just follow `.gitignore`? In new projects `.gitignore` lists every stored binary, so v2 would skip its own media.
- `.v2/objects/` and `.v2/hashcache` are now inside v2's block of `.gitignore`, so replacing `.gitignore` can't put the store into git.

## assets/ is media only; git skips assets/ and out/ whole (2026-10-27)
- Found in a fresh-agent test of a launch video. `agents_section.md` said scripts write to `assets/generated/`, so a Python script's `timeline.json` went there next to its wav, and the code imported it from `assets/`. Media and code are meant to stay apart.
- Now `assets/` holds media only and `out/` the render only. `v2 save` refuses text in either ("text the code reads goes in src/"), and `v2 import` refuses text files. `agents_section.md` says scripts write media to `assets/generated/` and text to `src/`.
- So the `.gitignore` block lists `/assets/` and `/out/` instead of one line per saved file. Per-file lines remain only for media elsewhere, e.g. a dot-folder.
- The default `.v2ignore` line `.hyperframes/artifacts/` only matched at the project root (the gitignore rule for a middle slash). Hyperframes kept its project in `src/hyperframes/`, so its check reports were saved. Now the line is `.hyperframes/`, which matches at any depth in both v2 and git.

## Stress test fixes (2026-10-27)
- A fresh agent used 12 tools (say, whisper, Rust, Pillow, cairosvg, Manim, MoviePy, ffmpeg, Hyperframes, Motion Canvas, node, Remotion) on one project. Nothing was lost. The friction was messages and placement.
- `.gitignore` lists only what v2 stores (`/assets/`, `/out/`, the store). The `.v2ignore` copy git needs goes to `.git/info/exclude`. One line per saved file was a mistake carried over from older projects.
- Refusals are one line per folder and reason (`music/ (312 files): …`). Media in `src/` or `scripts/` also suggests `.v2ignore` for tool scratch. `target/` is in the default `.v2ignore`.
- No big-file warning.
- `agents_section.md` gives each tool its own folder (`scripts/<tool>/` or `src/<tool>/`). A tool's working media (Manim's partial renders, Motion Canvas frames) goes in `assets/scratch/<tool>/`. That is inside the project, where it is easier to find than /tmp, and it is never saved, so every media file on disk lives in `assets/` or `out/`. Putting it in the tool's folder under `scripts/` was wrong, since that put media in `scripts/`. Starters' own `AGENTS.md` and `CLAUDE.md` are kept, because they help the agent use the tool.

## Independent review before v0.2.0 (2026-10-27)
An outside reviewer, given only the code, reproduced these. Each is fixed with an e2e test proven to fail without the fix.
- Default `.v2ignore` names like `media/`, `build/`, `dist/` matched at any depth, so `src/media/clips.ts` or `assets/generated/build/x.png` were silently never saved. Tool-output names are now anchored at the top (`/build/`), and v2's matcher understands a leading `/` like git.
- A starter that ran `git init` in `src/<tool>/` made git store a pointer, so its files were never versioned. Save now refuses gitlinks and says to delete that `.git/`. `agents_section.md` says the same.
- A symlink in `assets/` or `out/` was in neither git (ignored) nor v2 (links not followed). Save refuses it and suggests `v2 import`.
- `.svg` and `.cube` (LUTs) count as media, so they can live in `assets/`. Lottie `.json` is still treated as text. Open.
- Dotfiles (`.prettierrc.cjs`) and `bun.lockb` are allowed at the top.
- A hand-edited `.gitignore` missing v2's end marker kept losing the lines after it. Now they're kept.
- `init` says which mode it chose.
- Not fixed (pre-existing): saving in a fresh clone with no store drops assets from `assets.json` silently.

## Simplify after an outside review (2026-10-28)
Two outside reviewers, given only the code and docs, both said the core is right and the new layout layer is too heavy.
- Git matches `.v2ignore` now (`git ls-files --ignored --exclude-from`), so v2 and git always agree, and `**` and `!` work. The hand-written matcher is gone. Ignored folders come back whole (`--directory`), so `node_modules` is never listed file by file or opened.
- git 2.30 and older (Ubuntu 20.04, Debian 11) has a gap there. With `--directory` it reports nothing inside an untracked folder, and `assets/` is never tracked, so `assets/scratch/` was saved. Restore's listing of what `.gitignore` covers had the same gap. git 2.32 is fine (2.31 untested).
- So on git before 2.32 only, v2 also lists the untracked folders and asks for their ignored files one by one (`gitx.IgnoredOthers`, used by save and restore). Then it asks about each of their folders by name, which old git answers, so `remotion/node_modules/` stays one entry and not 80,000 files in restore's `.git/info/exclude` block (which made every later save 7x slower). The folder names go to git in batches, since tens of thousands of them overflow the command line, and `ls-files` has no `--pathspec-from-file`. The version check runs beside the first listing. Run before it, it cost 4.5 ms per save on macOS.
- Measured on a Remotion + Next project (80,012 files in `node_modules`), median no-change save before → after. macOS git 2.53 went 44 → 44 ms, Ubuntu 22.04 3.3 → 3.5 ms, Ubuntu 20.04 3.7 → 4.5 ms.
- Rejected: listing every ignored file one by one on every git. Save went to 423 ms on macOS and 120 ms on Ubuntu, and save failed on an ignored folder it can't read (a docker Postgres dir in `.cache/`), because v2 then opened it.
- Rejected: the extra untracked-folder listing on every git, without the version check. It cost 10 ms more per save on macOS (two more git runs), for nothing on current git.
- Rejected: pathspecs (`--directory -- assets/`), which git 2.25 answers with nothing too.
- Known limit on old git only: an unreadable ignored folder inside an untracked folder still fails save, as before.
- A save no longer fails because a file is out of place. It saves and notes where things belong. It still refuses only what a save would lose (text or links in `assets/` or `out/`, a nested `.git`) and a changed saved asset.
- `agents_section.md` went from 798 to 538 words. The per-tool recipes (Manim, Motion Canvas, Hyperframes, Revideo) are gone, and the save notes teach placement when it matters.
- Support for older projects was dropped before any public release. Every `v2 init` gives the layout, in an empty or existing folder (existing files stay put and save notes them). Gone are `.v2/ignore`, the old ignore markers, `--changes`, `--preview` and the old commit.json forms (string changes, `preview`, `ffmpeg`). Projects made before v0.2.0 need a fresh `v2 init` in a new folder.
- Files in `assets/` can be replaced under the same name. The never-change rule only forced renames like `manim-intro-v2.mp4` and code edits. Each version records its own fingerprint and the store keeps every copy, so restore brings back each version's bytes either way.

## Adversarial sweep on v0.2.1 (2026-10-28)
- A media file outside `assets/` and `out/` with a line break in its name is refused. Its `.gitignore` line split in two. The media went into git, and the second half (e.g. `Video.tsx`) hid every text file with that name. `.gitignore` has no way to escape a line break, so refusing is the only exact option, and it keeps saves deterministic.
- Known and accepted: restore stops halfway when a path in `assets/` is a file in one version and a folder in the other. It needs a media file with no extension, which tools don't write. The fix would delete empty folders a framework may expect, which is too risky for a case that doesn't happen. To recover, save, then restore the latest version.
- Dropped: text matched by the user's own `.gitignore` isn't saved. The sweep wrote the matching line itself. Real starters ignore `node_modules`, `dist`, `.env` and `*.log`, which should stay out.

## Still open
- Time mapping across a restore.
- Codex is untested, including whether it reads AGENTS.md the same way.
- Re-rendering a deleted preview from `assemble`.

## Comment mode, and the page moves to React (2026-10-29)
- **Comments the agent acts on.** The page's comments left localStorage. They live in `.v2/comments/` (`comments.json` plus each comment's drawing as a PNG). `v2 comments` lists the open ones for the agent. `v2 save --resolves c1` marks c1 done in the new version, and the save after that deletes it. An unknown or closed ID refuses the save before anything changes.
- **Temporary, never in git.** `.v2/comments/` carries its own `.gitignore` (`*`), so comments never count as unsaved changes and never block a restore, even in projects whose ignore block predates them.
- **Design.** The home page lists versions newest first, with the prompt as the title, "From v3 to v4" change strips and a Comment mode button per version. Comment mode shows the video, a composer under it, timed cards on the right with a done tick, and dots on the scrub bar. Drawing on the frame is kept. Voice comments, labels and filters are left out. The prompt shows above the comments. Compare side by side is kept as it was.
- **No screen recording.** It was built, then removed before merge as too hard to get right.
- **Change kinds are only what the data knows.** A span is "Changed", a cut is "Cut", and no time is "Whole video".
- **A drawing is saved as the frame with the marks on it**, at the video's full size, so the agent sees exactly what was circled (`v2 comments` tells it to look).
- **React + Vite.** It is the same stack as v2.video, so the player and comment column can move to the site later. Measured at 240 KB JS (75 KB gzipped) against the old 30 KB page. The binary grows by about that, and only `v2 diff` ever reads it. `dist/` isn't committed, and the build steps say to build it first.
- Checked with a fresh `claude -p` in a copy of a test project. It found both comments, read the drawing correctly ("circles the gap between the title and the card") and planned `--resolves c1 --resolves c2`.

## The change timeline: "Paper" (2026-10-29, decided from six prototype rounds)
- **Direction:** under each version's video sits an editor-style timeline. It has a lane per kind (Text, Captions, Graphics, Video, Voice, Music, SFX, plus "All" for whole-video changes) and one block per change showing what it is, not frames. Text blocks show the quoted words, sound blocks show the real loudness of that stretch, and the rest show an icon and a few words. It is dark, on the page's own surface.
- **It follows the video.** The playhead and the blocks on screen light up as it plays. Click or drag the ruler or an empty track to scrub, and click a block to play from it. One line under the lanes carries the words (full sentence, file, time) for what's playing, or for what you point at when paused. Overlaps stack into "Text 2" like an editor. Cuts are red marks on the ruler.
- **Kind and file are logged by the agent.** `--change "0:02-0:09.8 voice assets/generated/vo-intro.mp3: voice-over for the intro"`. Kinds are text, captions, graphics, video, voice, music and sfx. Save refuses a file the project doesn't have. Lines without a kind and file still work and land in a "Changes" lane (older versions, cuts).
- **Loudness comes from the server** (`/peaks/vN`). ffmpeg decodes the render's sound at 8 kHz and Go keeps the loudest sample per 10 ms, about 24 KB a minute, cached. The browser never decodes a whole render.
- **Rejected along the way:** whole-render filmstrips and before/after frames (cluttered), stacked old-vs-new strips and side-by-side compare as the main view (too busy, so compare stays behind its button), text rows with colored sticks (no meaning without reading), a dial-in panel of presets (none looked right), and changes floating on the video or a rail of cards (no overview of the whole version).
- **The old "From v3 to v4" bar and list are gone,** and so is the poster-then-play card. Each version has a real video player the timeline follows.

## Cuts are a kind of change (2026-11-02)
- **A cut is just a kind of change.** `commit.json` keeps one `changes` list. A cut is `{"from": at, "to": at, "kind": "cut", "removed": seconds, "text": ...}` in the order the agent typed it. The `--change "cut 0:03.4 3.4s ..."` syntax is unchanged.
- **Old versions still read.** `commitAt` folds an old `cuts` list into `changes` as kind "cut", so `log`, `diff` and the page see one shape. Nothing writes `cuts` anymore. The page splits cuts back out in `web/src/lib.ts`.

## Added and re-timed changes (2026-11-02)
- **A change can say it's new or only re-timed.** `--change "0:12-0:15 added video assets/generated/end.mp4: final screen"` or `"0:04-0:09 retimed runs 1.2x faster"`. `commit.json` stores `"type": "added"` or `"retimed"`. Everything else has no type and means changed. The word only counts right after a time, so "added grain everywhere" stays a whole-video change, and cuts never get one.
- **Why:** v2.video shows Added and Re-timed labels, and v2 is the only CLI that feeds the site. This replaces the earlier rule that change kinds are only Changed, Cut and Whole video.

## Title and prompts are separate (2026-11-02)
- **A version's title is not the user's prompt.** In older site uploads the title is the agent's one-line summary ("V10: opens on the logo, music 20% quieter") and the prompts are the user's exact words, often dictated, 1 to 15 per version, each shown with the model. `-m` used to say "what was asked for (the prompt)", which blurred the two.
- **`-m` is now the title.** `--prompt` (repeatable, word for word, in order) and `--model` are new and optional. `commit.json` keeps the key `message` for the title, so v0.2.2 binaries still read it, and adds `prompts` and `model` only when given. No timestamp per prompt.
- `v2 log` prints them. The page's comment mode shows the prompts above the comments, falling back to the title.

## Push sends code as readable files (2026-11-05)
- Bundles keep a version's code, but the site can't open them, so pushed videos showed media only. `v2 push` now also sends each version's git-tracked files with `source: "code"`, skipping `.v2/`.
- Re-pushing fills in versions already on the site. Nothing else on them changes.
- At most 1000 files go up per version, because the video page reads every listed file. The rest stay in the bundle, and push says so.
- Code on a public video can be read by anyone. `.env` is ignored by default, but a key committed in a script would be public.
- Code and bundles upload 8 at a time. Three round trips per file took a real project's code 46 s one by one and 10 s together. 1100 files took 155 s.

## Site comments reach the agent (2026-11-05)
- `v2 comments` now also lists open comments from v2.video, using the site's ids.
- `--resolves` queues a site id in `.v2/comments/site-done.json`, and the next `v2 push` closes it. The fixing version isn't on the site until then, and a save has to work offline.
- A comment from anyone but the owner is flagged, so a public video's comments can't instruct the agent.
- `save` tells the agent to push when the project has a link, after a fresh agent left a fix unpushed.
- `save` also refreshes the v2 section of `AGENTS.md`, so updating the binary is enough.

## A save that changes no file drops nothing silently (2026-11-13)
- **The bug:** an agent saved its fix, then ran `v2 save ... --resolves <id>` only to close the comment. Save printed `nothing changed since the last save`, exited 0 and returned before it looked at `--resolves`, so the comment stayed open.
- **Now it closes the comment in the last version** and still makes no version. A resolve was never part of a version. It lives in `.v2/comments/` (`done_in`, or `site-done.json` for the next push), and the site keeps it on the comment (`doneIn`). So nothing saved or pushed is rewritten, and `commit.json` is unchanged.
- **A comment left on the last version is refused,** exit 1. No file changed since, so no version can hold its fix. The message says to make the fix, or to tell the user when it needs none. Offline, save can't learn which version a site comment was left on, so it refuses site ids then too, and says to save again when online and signed in. It asks the site only when a site id is named, so local ids work offline.
- **It prints the same push line as a save** when it queued a site comment and the project has a link, since site comments close only on the next push.
- **Comments done earlier are not cleared by it.** Only a new version does that, so the page keeps showing what the last version fixed.
- **`--render` and `--assemble` fail instead,** exit 1, when nothing changed and they differ from what the last version recorded. They belong in `commit.json`, which is never rewritten. The message says to set them in `.v2/config.json` and save again, which is a change and makes a version. Flags the last version already has are not an error, and both flags are named when both differ. A flag that only repeats `.v2/config.json` can't be fixed by setting it, so then the message says to save again without the flag.
- `restore` now records the restored version's render and assemble, so an agent that passes them as flags isn't refused right after a restore. It reads them before it changes the folder.
- **`-m`, `--prompt`, `--model` and `--change` are still dropped** with the plain message. They describe a new version, and there is none.
- **Rejected:** an empty new version per resolve (the site would show a version with no changes, and nothing changed means no tag). Also rejected was refusing every `--resolves` without changes, because the fix can be recorded honestly and the agent shouldn't have to fake an edit.

## Review fixes (2026-11-07)
- **Restore never writes through a link.** A cloned project could hold `src/cache -> ../.git` and list `src/cache/config` in an old version. Restore wrote it and git ran the planted `core.fsmonitor`. Restore now refuses any media path that goes through a link (nothing changes), and clone refuses links into `.git` or `.v2`.
- **`v2 diff` answers only its own page.** Requests must name `127.0.0.1` or `localhost`, because DNS rebinding sends the attacker's name. A write's `Origin` must be local and its `Sec-Fetch-Site` same-origin. Any local port is allowed, since the Vite dev proxy rewrites the host to `127.0.0.1:7777` but keeps `Origin: http://localhost:5173`. A website can't send a local name or origin, so this costs nothing against it. Checked in headless Chrome, the page's own comment and tick still work.
- **Network waits are bounded.** Calls to the site time out after a minute. A part upload or download ends when no bytes move for 60 s, not after a total time, because a 200 MB part takes many minutes on a slow link. A rerun resumes as before. Not tested in e2e, since it would need a 60 s wait or a test-only setting.
- **Progress is one line per 10%** for copies, push and clone. Redrawing on every write printed 77 KB for a 100 MB push into agents' output.

## Distribution and self-update (2026-11-09)
- **Releases live in the site's storage.** `scripts/release.sh` uploads five files to `cli/<version>/`. They are `v2-macos.zip`, `v2-linux-amd64`, `v2-linux-arm64`, `checksums.txt` and `checksums.txt.sig`. It needs docker, to check the Linux builds start. The site redirects `/cli/<version>/<file>` to a signed storage link, and the server picks the current and oldest allowed version. A short stdlib updater (about 90 lines) and this shell script were picked over go-selfupdate and GoReleaser.
- **`v2 update` trusts a signature, not the server.** checksums.txt is signed with ed25519, and the key's public half is compiled in. A stolen storage or backend credential can serve any file, but not one that verifies. The new binary must also print the expected `--version` before it is renamed over the old one, so a failure at any step leaves the old binary as it was.
- **The test key goes in at link time.** e2e builds its old binary with `-X main.signingKey=<test key>`. A runtime override (an env var, even one honoured only by "dev" builds) would be code in every release that turns verification off. A link flag exists only in binaries built with it, and `release.sh` never passes it.
- **Every call to the site sends `version`.** The site refuses one below the oldest allowed version with the install line, and v2 prints that message as is. That error is how an old CLI learns it must update. There's no separate warning.
- **The update notice runs once a day, before the command,** with a 2 s timeout. It records the attempt even when it fails, so an offline day costs one short wait. `dev` builds skip it, since they have no release to compare with.

## Every version needs a prompt (2026-11-09)
- **Trigger:** a project's first two versions went up with no prompt. The agent followed an old local skill whose `v2 save` example had only `-m`, and save accepted it silently.
- **`v2 save` refuses without `--prompt`,** like it refuses without `--change`. The agent always has the user's message, and an error is the one thing agents reliably act on. `v2 restore` still saves without one, since there are no user words to copy.
- **No command to add a prompt after the fact.** `v2 prompt` and push's per-version warning were built, then removed. Once save refuses, only `v2 restore` makes a version without a prompt.
- **Save refuses what looks like a credential** in `--prompt`, `-m` or `--change` (OpenAI and Anthropic `sk-`, AWS, GitHub, Slack, Google, Replicate, Hugging Face, private keys, JWTs, `api_key=...`), and AGENTS.md tells the agent to write `[REDACTED]` instead. All three are pushed to v2.video, which can be public.

## Login when already signed in (2026-11-17)
- **Trigger:** agents following a tutorial prompt ran it against a test server. The prompt said "run v2 login, then v2 push", and `v2 login` printed a new code and waited for an approval even though the computer was signed in, so agents stalled for about two minutes each.
- **`v2 login` checks the saved login first.** If it is for the same server and `cli:whoami` still knows its token, login prints who is signed in and exits 0. A revoked token, a different `V2_SERVER`, or no answer from the site falls through to a normal login. Switching accounts is `v2 logout` then `v2 login`.
- **The login file is still one per computer,** not one per server, so a login to a test server replaces the prod one. Test scripts set `HOME` to a scratch folder.

## init refuses broad folders (2026-11-22)
- **Trigger:** agents sometimes run `v2 init` in the wrong folder, and in a home folder it starts tracking everything there.
- **No `V2_ROOT` setting** that limits v2 to one folder. It breaks v2 living inside an existing project (see "init leaves an existing repo alone"), and a setting in one shell protects nothing in the next one.
- **`init` refuses the folders that hold far more than one video.** These are `/`, `/Users`, `/home`, the temp folder, home, and its Desktop, Documents, Downloads, Movies, Music and Pictures. Folders inside them are fine. The same holds on Linux. A root user (home `/root`) is still refused in `/home`, and a desktop Linux has the same English folder names. The error says to make a folder and run init there, because agents act on errors. `clone` always makes a new folder, so it needs no check.
- **Agents are told too.** `v2 --help` and the AGENTS.md section say a new video gets its own folder. AGENTS.md arrives with init, so it helps an agent starting its next video. The refusal covers the first one.

## Pointing people to Discord (2026-11-25)
- **Trigger:** far fewer people are in the Discord than use v2, so bug reports don't reach the team. Users rarely visit v2.video, but their agent talks to them all the time.
- **The agent mentions Discord only when v2 fails or falls short.** AGENTS.md tells it to give the link when a `v2` command fails in a way it can't fix, or the user wants something v2 doesn't do, at most once per session. v2 can't tell who is already in the Discord, so a mention tied to a problem is the one that doesn't nag people who already joined.
- **`v2 login` prints the link once,** because login happens once per computer.
- **No per-push or per-session line.** Every push would repeat it to people already there.

## People on a project (2026-11-30)
- **Owners add people to one project by email.** A collaborator has a v2.video account and watches every version. A client has none: they sign in with a code sent to their email and watch only versions the owner sent for review. There is no shared password and no "anyone with the link" setting; removing someone ends their access.
- **Commands, not flags on push:** `v2 people`, `v2 people add <email> [--client]`, `v2 people remove <email>`, and `v2 review [vN]`. Each needs a pushed project, like `v2 publish`.
- **The agent adds or removes people only when the user names them,** because an email given to the wrong person shares unreleased work. It offers "send for review" once at the end of a session and never in an unattended run, the same rule as offering to publish.
- **Comments from added people reach the agent marked as not from the user.** AGENTS.md says to show them and wait for a yes. The site hides them from v2 older than v0.10.0, which can't mark them.
- **On a private project, collaborators see prompts and files and can download; clients only watch.** Collaborators are teammates (changed 2026-12-03). Nobody added can copy it. Collaborators push their own versions of it (2026-12-04, below).

## Replies in `v2 comments` (2026-12-02)
- **Replies print indented under their comment,** oldest first, so the agent reads the whole thread. They're context for the comment, not tasks of their own; a reply from someone other than the user follows the same ask-the-user-first rule.
- **The not-the-user label comes before the text,** on the same line, for comments and replies alike. A label after free text can be pushed out of sight by that text.
- **Roles are described by who people are, not by account.** A collaborator is a teammate; a client is someone outside the team who watches and gives feedback. The agent can't know who has an account.

## Checks for repeated mistakes (2026-12-02)
- **Trigger:** the same mistakes came back after a person fixed them by hand, such as unit tests written against the e2e-only rule.
- **Tests:** `depguard` refuses the `testing` package outside `e2e/`, and imports of v2's own packages inside it. golangci-lint already runs in `scripts/check.sh` and CI, so it needs no new script.
- **Names:** `scripts/public-words.sh` checks every tracked file for a list of words. The list is sha1 hashes, so the check doesn't publish what it hides. Hashing keeps the words out of plain text; it doesn't keep them secret from someone who guesses. A line that must keep a word, like the default server address, ends with `public-ok: reason`.

## Folders on v2.video from the CLI (2026-12-03)
- **Trigger:** people sort videos into folders on v2.video, and an agent had no way to file the video it just pushed.
- **Folders are named, not picked by id.** `v2 folders move "<name>"` uses the folder with that name under the site's own rule (trimmed, ignoring case) and makes it when there is none, so "clients" lands in "Clients" instead of a near-duplicate. The agent instructions also say to run `v2 folders` first.
- **`push --folder` pushes first, then files the video in a second call.** Push itself is unchanged, so older builds and the site's push code are untouched, and a failed filing never loses an upload.
- **Names follow the site.** A list people manage on the site is a plural group named by the site's word (`v2 folders`); see CONTRIBUTING.md.

## A collaborator's own versions (2026-12-04)
- **Trigger:** collaborators could watch, comment and download a video, but their agent couldn't save work back to it. Pushing made a separate private copy in their own account.
- **A collaborator's clone ties the folder to their own line on the video.** `.git/config` holds `v2.video` (the owner's video, the same key the owner's folder has) and `v2.line`, the owner's version the folder started from. No new file in `.v2`, so restore can never lose it.
- **Tags stay `v1, v2, ...`.** Tags up to `v2.line` are the owner's; the ones after it are the collaborator's. So save, restore, log and diff work unchanged, and a release binary reads the folder (it ignores `v2.line`).
- **Push sends `line: {fork}` and, on each version after it, `base`:** the newest owner version it holds. Until the folder can bring in the owner's newer versions, that is always `v2.line`.
- **Files a collaborator uploads are the owner's.** Versions point at files in the owner's account, so every storage call names the video and the site counts the file there. Push skips its own room check, which only knows the signed-in account; the site refuses when the owner is out of space.
- **The site decides who may push to a line.** The owner's versions never change; only the owner makes one of the collaborator's versions the video's next. A release binary in a collaborator's folder pushes without `line`, and the site refuses it as it refuses anyone pushing to a video they don't own.
- **Words:** "your version 2" in save, push and log, "the owner's" for the rest. Never branch, pull request or fork.

## The merged version is built at push time (2026-12-04)
- **Trigger:** the owner merges a collaborator's newest version on the site, which has no git. Every version needs a commit and a bundle, or clone can't rebuild it exactly.
- **A collaborator's push also sends `ready`:** the commit a merge of their newest version makes, and its bundle. Its files are their newest version's, its one parent is the owner's version their line holds (`base`), and its `commit.json` has the owner's next number, the prompts and change-log lines of the own versions since the owner's last merge of them, and `from: {by, n}`. Change maps are left out, as the site leaves them out: they compare each version with the one before it, not with the owner's. A merge on the site is then only rows: no git, no render.
- **The owner's versions stay a straight line.** The merged version has one parent, the owner's version before it, like every owner version. Clone builds each version as "this one minus the one before", so it needs that.
- **Same commit on every push.** It takes the author and dates of the newest own version, so pushing twice sends the same commit.
- **Built in an empty repository that borrows the folder's objects.** Clone fetches the bundle's tag by name, `v<owner's next>`, and in the collaborator's folder that tag is their own version. The folder's tags, index and files are never touched.
- **`by` is the name the site shows**, the line's name from `cli:lines` (from `cli:whoami` before the first push), so the owner's `v2 log` says whose version it was ("from Alice's v2"), and catch-up names each merged version it brings. Older binaries ignore `from`.
- **The review names what a removed file came from.** A collaborator who restores a version from before a catch-up removes what the owner's versions added since, maybe from someone else's merged versions. `v2 take <name>` marks each removed file with the owner's version that added it and, for a merge, whose version that was. Only the newest version can be taken; to take an earlier one, its owner restores it and pushes.
- **After a merge, the next one builds on it.** `cli:lines` lists the owner's merges of the line. The push rebuilds each one the way it was built, since the same inputs make the same commit, and the next `ready` takes the last as its parent, with `base` the owner's version it became. It checks the last against `cli:head` and sends no `ready` when they differ, because the owner's folder couldn't fetch a merge whose parent it lacks. A merge that follows one of the owner's own versions needs that version in the collaborator's folder, which their catch-up will bring.
- **The site refuses the merge when the owner has moved past `base`,** so a stale `ready` is never used.

## The owner's folder catches up (2026-12-04)
- **Trigger:** after a merge on the site, the owner's folder is one version behind. A save there would make a second, different V3 on top of the old V2, and push would then be refused.
- **Save, restore and push ask the site first** (`cli:head`, the video's newest version) and refuse when it is newer than the folder's, saying to run `v2 catchup`. Only in the owner's folder of a pushed video, and only when signed in. A collaborator's folder never asks: their saves are their own versions.
- **Saving must work offline.** The question waits at most 2 seconds; no answer, or any error, lets the command go on as before.
- **`v2 catchup` fetches the newer versions the way clone does,** checked the same way, into `refs/v2/catchup/` first. It moves the folder with restore's own code (media included, text files the version doesn't have removed, what git ignores now kept ignored), then moves HEAD, then makes the tags. Tags come last, so a run stopped halfway never leaves a tag the folder isn't on; running it again finishes.
- **Fetches use `--no-tags`.** Git otherwise copies a bundle's tag along with the refspec, which made the new version's tag before the folder was on it.
- **The owner's own work goes on top of the site's newer versions,** the way a collaborator's catch-up combines both sides. That work is the versions saved here after the newest one the folder and the site share (same number, same commit) and never pushed, plus anything unsaved. Unsaved work is first committed the way save would, as no version, so git can merge it; if the merge can't start, the folder is put back exactly. The versions saved here lose their tags, since the site's own take those numbers; their changes are in the merge, and the next save is the version after the site's newest. That save records their prompts before its own, read from the untagged commits that changed `commit.json`, so what the user asked for is never lost and no extra state is kept.
- **It is finished and undone like a collaborator's.** It uses the same `.git/v2-catchup` note, `--keep`, `--undo`, and the same save and restore refusals. What it changes besides git's merge (HEAD before it, the tags of the versions saved here, the site's versions it tags, and the files save rewrites when it committed unsaved work, kept as git objects) is written to `.git/v2-catchup-own` before anything changes. `--undo`, or a run stopped before git began merging, puts all of it back, unsaved work as unsaved; a run stopped while git merges gets the site's tags when it is run again.
- **Behind means a different commit, not only a higher number.** Save, restore and push compare the folder's version of the site's newest number with the site's commit, so a version saved here and never pushed, with a merge on the site since, is refused before push sends any file.
- **A new render alone is replaced.** When the only work here is a render of the edit before the site's versions, catch-up moves the folder to the site's newest, video and all: that render is of an edit the site has moved past.
- **Tests run with an empty HOME,** so no test reads the developer's own login now that save talks to the site.

## A collaborator's folder catches up (2026-12-04)
- **Trigger:** the site merges a collaborator's version only when it holds the owner's newest. Once the owner moved on, their versions could never be merged again.
- **`v2 catchup` in their folder merges the owner's newer versions into theirs, the way git merges a branch.** The owner's versions come in as `refs/v2/main/v<n>`, never as tags: the folder's own v3 isn't the owner's V3. The next save is a merge commit with both parents. Push then counts the owner's version as held (`base`), and builds `ready` on it.
- **Git merges the code; v2 settles its own files.** A merge test showed that only `.v2/commit.json` and `.v2/assets.json` clash. commit.json is rewritten by the next save. assets.json is merged path by path against the version both sides came from: a file one side changed comes from that side. The render is kept as the folder's own, because it is made again.
- **A media file both sides changed stops the catch-up, and nothing changes.** v2 never blends two versions of a media file, and has no way yet to let the user pick one. That comes next.
- **Lines both sides changed are left marked, as git marks them,** for the agent to fix. Save refuses while a marked file still has the markers, and while the render is still one side's old video when both sides changed something.
- **Nothing to render when only one side changed files.** Then the merge is committed at once and makes no version. That happens with a version the owner merged from this folder's own versions, which the folder records with `git merge -s ours`. Its files are already in the folder, so a later catch-up starts from it, and nothing the folder changed since is undone.
- **A folder with no versions of its own moves to the owner's newest**, as the owner's folder does. Before the first push the site offers a line from the owner's newest, not from the folder's start, so catch-up counts the owner's versions after `v2.line` as the ones to bring in, and `v2.line` stays as cloned.
- **Your own versions pushed from another folder come in first** (2026-12-04). One person can work in two folders (two agents, two computers); each saves its own v2, and the second push is refused because the site's v2 is the other folder's. Catch-up compares the folder's own versions with the line's on the site exactly as the owner's catch-up compares the owner's (same number, same commit): the line's versions after the newest both share are fetched under `refs/v2/catchup/`, and the ones saved here after it are combined with them by the owner's own path (`catchupOwn`): same `.git/v2-catchup-own` note, same merge, same marks, `--keep` and `--undo`, and the next save is the version after the site's newest and carries the prompts of the ones saved here. With nothing saved here since, the folder just moves to the line's newest. The owner's newer versions come in on the next catch-up, after that save, so one catch-up never combines three sides.
- **A push behind the owner sends no `ready`** and says to run `v2 catchup`. The site would refuse that merge.
- **A file one side deleted and the other changed is named, with who did which,** from git's list of files it couldn't combine (`git ls-files -u`), not from markers, since such a file has none. Save refuses until it is decided: deleting the file drops it, and `v2 catchup --keep <file>` keeps it as it is. The user decides, because neither side's change can be kept "both ways".
- **A catch-up stopped halfway is finished by running it again.** Before it fetches media, catch-up writes `.git/v2-catchup` (the owner's version it brings and what it will say) and removes it once v2's records and the media are settled. With that file there, catchup settles again from HEAD, MERGE_HEAD and the store, which gives the same result each time. If git hadn't yet said it was merging (a Ctrl-C reaches git too), catchup puts the folder back on HEAD and starts over: the folder had nothing unsaved when it began. Save and restore refuse while the file is there, or while git has files it couldn't combine.
- **`v2 catchup --undo` goes back to before a catch-up,** under way or stopped: git's merge is undone and media is put back to the newest version's, checked by hash. Restore during a catch-up points at finishing or undoing it, since the owner's changes aren't the user's unsaved work.

## The owner takes someone's versions with `v2 take` (2026-12-04)
- **Trigger:** the owner could merge a collaborator's version only on the site. An agent in the owner's folder had no way to show the user what a merge would bring, or to make it.
- **Two steps, so the user decides.** `v2 take <name>` only prints a review and changes nothing in the folder or on the site. `v2 take <name> vN` merges. The review ends by telling the agent to show it to the user and wait for their yes. The version is named in the merge, so a version pushed after the review is never taken unseen: the site refuses a version that isn't the newest, and take says to review again.
- **`vN` needs the "v"**, as in the review's own words, so a bare number is never read as the video's V-number.
- **The review shows what the site would make, not what the collaborator says.** It fetches their versions and the merge their push sent into `refs/v2/line/<name>/`, checks that the merge has the newest version's files on this folder's newest, and lists the changed files from git. It fetches into the same refs each time, so those fetches replace what an earlier review fetched.
- **Files that can run commands are listed first and marked, and the review shows what changed inside each.** One list, which the site uses too. At any depth, as a folder or file name anywhere in the path: `.claude .mcp.json .codex .cursor .vscode .zed .idea .envrc .gemini` (settings that run hooks, servers and tasks). At any depth, as the file name: `AGENTS.md AGENT.md CLAUDE.md CLAUDE.local.md GEMINI.md .cursorrules .windsurfrules` (instructions an agent follows), `package.json .npmrc .yarnrc.yml bunfig.toml` (installing runs what they say), and `.gitattributes` (which can hide a diff). From the top: `.github/copilot-instructions.md`, `.github/instructions/*.instructions.md`, `.v2/config.json` (its render command is run by the agent). Every symlink, since what it points to is read as if it were there. Names match after NFKC and lowercasing (see "Matching names after NFKC" below). The review's diff uses `--text` and no diff drivers, so a `.gitattributes` can't hide it. A risky file stored as a binary can't be shown, so it is refused.
- **The merge is rebuilt, not just compared.** Taking, catching up and cloning rebuild the merged version from the line's versions the way push builds it (ready.go), and require the same tree, commit.json included, and the owner's previous version as its only parent. A forged commit.json (other prompts, a symlink) is refused too. `v2 take <name> vN` sends the reviewed merge's commit with the merge, so the site can refuse one that changed since the review.
- **Push sends symlinks (source `symlink`, the path they point to as their content) and `.v2/config.json` with the code,** so the site can mark the same files with the same list.
- **Only in the owner's folder, and only when it is on the video's newest.** Behind, it says to run `v2 catchup`; ahead, `v2 push`. A merge on top of anything else would leave a version out.
- **A line that doesn't hold the owner's newest isn't reviewed.** It names the owner's versions the merge would leave out, and says the collaborator needs to catch up. If those versions were all merged from that person's own versions, they only need to push once more.
- **After the merge, take runs the owner's catch-up,** so the folder ends on the new version, as if `v2 catchup` had run. It refuses unsaved changes first, as catch-up does, so it never merges on the site and then stops halfway.
- **Every merged version is checked the way the review checks it, before it enters a folder.** A changed v2 could push a merge with a file the review never showed, or on an older version of the owner's than it claims. `v2 take <name> vN` runs the review's check again before it asks the site to merge; the owner's `v2 catchup` and clone check each version the site lists as a merge (from cli:lines' takes, not the version's own commit.json, which the pusher wrote) against the merge rebuilt from that line's versions. Anything else is refused and the folder doesn't change. A stranger's clone can't see who made the versions, so it has nothing to check against. A collaborator's catch-up and clone check the owner's merges they bring in the same way, so a `clone --from` folder never holds one that fails the check. cli:lines marks a merge it couldn't check (`ready.bad`); take refuses it. Right after a push the site may still be checking the merge, so take asks once more after a few seconds.

## A collaborator's versions are numbered 1, 2, 3 (2026-12-04)
- **Trigger:** a collaborator who started from V2 got versions numbered 3, 4 in their folder, shown as "your version 1, 2". The hidden number confused people.
- **In their folder the tags v1, v2, ... are their own versions.** The owner's versions live under `refs/v2/main/v<n>`, where catch-up already put the newer ones, never as tags, so the two sets of numbers can't clash. Clone rebuilds the owner's versions as it always did, moves them there, then fetches the collaborator's own as the tags. `v2.line` still names the owner's version they started from.
- **Every number the user sees is theirs:** save, log, push output, the review in `v2 take`, and `v2 take <name> vN`. Log lists their versions, then the owner's they hold as `V1`, `V2`, labelled the owner's.
- **Push sends only their own versions, numbered from 1,** and the first one's bundle leaves out the owner's version it starts from. The site numbers a line's versions from 1 in every call.
- **An older v2 in such a folder sees only the collaborator's own versions,** and restores them. This v2 also restores the owner's versions there by the name log gives them (`v2 restore V1`): the restore is a new version of their own, which the owner reviews like any other, so it changes none of the owner's versions.

## Opening someone's versions with `v2 clone --from` (2026-12-04)
- **Trigger:** the owner or another collaborator wants to watch, run and read a collaborator's newest version on their own computer.
- **`v2 clone <video> --from <name>` makes a separate folder** (`<slug>-<name>` by default) with that person's versions as v1, v2, ..., on their newest. `.git/config` says whose they are (`v2.from`).
- **Only they add to their versions.** Push there is refused and says to wait for the owner to take them, then catch up in one's own folder. Catch-up, save and restore there are refused too, so every version in it stays theirs. Nobody starts their own versions from another collaborator's; everyone starts from the owner's.
- **The site must say the answer is someone's versions (`readOnly`).** A site that doesn't know `from` answers with the caller's own clone, and the folder would be wrong, so without the marker nothing is cloned.

## Cloning when an earlier video is gone (2026-12-04)
- **Trigger:** once the owner takes someone's versions, v2.video stops keeping the videos of their earlier versions. A clone fetched every version's media and failed on the first one missing.
- **A version's render may be gone; nothing else may.** A render that v2.video doesn't list, or whose download answers 404, is left out, and the clone says which versions' videos weren't kept. Any other missing file still stops the clone as before, and a hash some other path also needs is never treated as a render.
- **Restoring such a version brings back its files without the video,** removes the newer video at that path so it can't pass for this version's, and says plainly to render it again and save.

## The site proves a collaborator's versions (2026-12-04)
- **Trigger:** the owner's review on the site was built from the list of files a collaborator's v2 sends, capped at 1000 text files. A file past the cap, or one a changed v2 left off, never showed in the review and still landed in the owner's folder after Merge. A merge with an extra file passed the site and left the owner's folder unable to catch up, save, push, take or clone.
- **Each line version and its merge carry a proof** (`proof`, `ready.proof`, `ready.parentProof`): an uploaded file with the raw commit, every file in its tree as `[mode, git id, path]`, and the text of `.v2/commit.json`, `.v2/assets.json` and every symlink. Git names each object by the SHA-1 of its bytes, so the site hashes the trees and the commit itself and refuses a proof that isn't the commit it names. What a merge brings in is then known file for file, without git on the site and whatever list of files was sent.
- **The site builds the review from the proofs:** the merge's files against the owner's version its bundle builds on. It refuses a merge whose files differ from the newest version's anywhere but `.v2/commit.json`, a `commit.json` other than the one v2 itself builds (ready.go), records not written exactly as v2 writes them, and anything clone would refuse to bring into a folder. So everything the site accepts passes the owner's own check.
- **Files that can run commands are always sent, past the cap,** and each sent file of a line version has its git id (`id`). The site shows a file only when its bytes have that id. A risky file the merge brings in but the push didn't send, or sent as media, blocks the merge. The cap now limits only how many other files' contents go up; every name is in the proof.
- **The owner's own pushes carry no proof.** The owner's folder is the source of truth for their versions, so a release binary keeps pushing them as before. Only a collaborator's versions and their merge need it, and the site already refuses a release binary there.
- **What the site can't check: git's data itself.** It reads a bundle's header, not its objects. A merge whose bundle doesn't hold what its header says passes the site, and the owner's v2 then refuses it. Rebuilding the merge in the owner's folder can't fix that: it needs the line's own commits, and their only copy is in the same kind of bundle. So the way out is on the site: the owner can undo the newest version when it came from a merge, and the collaborator's versions wait to be merged again. When catch-up, clone or a collaborator's catch-up fails on a version the site made from a merge, v2 says so and points the owner there.

## Matching names after NFKC, and more files that can run commands (2026-12-04)
- **Trigger:** `bunﬁg.toml` ("fi" as one letter) and `.github/copilot-inﬆructions.md` weren't flagged, but the Mac opens them as the real names, and `bun run` then ran a collaborator's preload. Folding letter by letter (simple case folding) can't turn one letter into two. A change to only `package-lock.json` made `npm ci` run a collaborator's install script, and `AGENTS.override.md`, `.pnpmfile.cjs` and `mise.toml` weren't on the list. A collaborator's `v2 save --assemble` set a render command that the review never showed and a later catch-up printed as the thing to run.
- **The rule, the same on the site:** a name is compared after Unicode NFKC normalization, then each letter lowercased on its own (İ becomes i). NFKC maps ﬁ to fi, ﬆ to st, ſ to s and fullwidth letters to plain ones. That is broader than the Mac's own folding, which is safe: it only flags more. Go needs `golang.org/x/text` for NFKC; the site uses the language's own `normalize("NFKC")`. Both repos test the same names.
- **Added, at any depth as a folder or file name:** `.devcontainer`, `.devcontainer.json` (commands run when the folder opens in a container), `.agents` (skills for Codex, Gemini CLI, Copilot and Cursor), `.claude-plugin` (a plugin marketplace Codex reads), `.grok` (the settings of the editor Cursor's docs now point to), `.env` (Gemini CLI loads it). **As the file name:** `AGENTS.override.md` (Codex reads it before `AGENTS.md`), `.pnpmfile.cjs` (runs on every pnpm install), `pnpm-workspace.yaml` (pnpm's settings, including which packages may run build scripts), `.yarnrc` (yarn 1's `yarn-path` runs any file), `mise.toml .mise.toml mise.local.toml .mise.local.toml` (mise's hooks run when a shell enters the folder), and the lockfiles `package-lock.json npm-shrinkwrap.json yarn.lock pnpm-lock.yaml bun.lock bun.lockb` (installing fetches what they pin and runs its install scripts). **From the top:** `.yarn/releases/` and `.yarn/plugins/` (yarn runs them on every command), and `.github/skills`, `.github/agents`, `.github/hooks`, `.github/copilot`, `.github/mcp.json` (Copilot's skills, agents, hooks, settings and servers).
- **Sources:** Codex: learn.chatgpt.com/docs/agent-configuration/agents-md, learn.chatgpt.com/docs/build-skills, developers.openai.com/plugins/build/plugins, github.com/openai/codex (codex-rs/config/src/config_toml.rs). Gemini CLI: geminicli.com/docs/cli/gemini-md, github.com/google-gemini/gemini-cli (packages/core/src/skills/skillManager.ts, packages/cli/src/config/settings.ts). Copilot: docs.github.com/en/copilot/concepts/agents/about-agent-skills, docs.github.com/en/copilot/reference/copilot-cli-reference/cli-config-dir-reference, docs.github.com/en/copilot/how-tos/copilot-cli/customize-copilot/create-custom-agents-for-cli, code.visualstudio.com/docs/copilot/customization/hooks. Cursor: docs.grok.com/build/settings/reference, docs.grok.com/build/agents-window/skills. Claude Code reads only `.claude/`, `CLAUDE*.md`, `AGENTS.md` and `.mcp.json`, all already listed. Not added: `.github/prompts/` (runs only when the user types its name).
- **A lockfile shows as the packages it changes, not its diff.** For `package-lock.json`/`npm-shrinkwrap.json` (version 2 on), `bun.lock`, `yarn.lock` and `pnpm-lock.yaml`, the review lists each package added, removed or changed with its version, where it comes from and its checksum, and marks one that now runs an install script (`hasInstallScript`, `requiresBuild`). A lockfile it can't read (npm's version 1, a broken file) shows its full diff instead, so nothing is hidden. The site's review names files without their contents, so there the lockfile is flagged by name.
- **`bun.lockb` is refused, not flagged and allowed.** It is binary, so nobody can read what it pins, and a risky file stored as a binary is already refused. bun has written the text `bun.lock` by default since 1.2, and `bun install --save-text-lockfile` converts one, so the fix for the collaborator is one command. The site refuses the merge with the same reason.
- **The render command shows old -> new.** When the merge's `commit.json` has another `assemble` than the owner's version, the review prints both and says the agent runs it. A change to `.v2/config.json` shows in its diff as before. The site reads the same change from the merge's proven `commit.json`; for a merge it hasn't proven, from each version's kept command, and for a version pushed before that it says "(not recorded)".
- **Catch-up prints no render command.** It says "render the video again the way this project renders". The newest version's `commit.json` may have come from a collaborator through a merge, and naming its command would tell the agent to run it.

## Named branches replace each person's own versions (2026-12-05)
- **Supersedes** the sections above on a collaborator's own versions, catch-up, `v2 take`, per-person numbering and `v2 clone --from`. Those never shipped in a release, so nothing was migrated.
- **One layout for every folder.** Main's versions are the tags `v1`, `v2`, ... in the owner's folder and every collaborator's, so a release binary reads main in any folder. A branch's versions are `refs/v2/branch/<name>/v<n>`, numbered from 1. `.git/config` keeps `v2.role` (owner or collaborator) and, per branch, the main version it started from (`v2fork`), that it is on v2.video (`v2video`) and the main version it became (`v2merged`).
- **Only the owner adds to main.** A collaborator's save, restore or push on main is refused with how to make a branch. Anyone on the video pushes to any open branch, so push checks the branch on v2.video first and refuses when someone pushed a newer version there.
- **Clone lists branches and downloads none.** `v2 switch <name>` brings a branch from v2.video: every version's history, and only the newest version's media. Restore and diff fetch an older version's media when they need it, so a branch with many renders costs one download.
- **`v2 sync` replaces `v2 catchup`.** On main it is the owner's old catch-up. On a branch it first brings in the branch's newer versions, combined with the work here the way the owner's catch-up combines (same note, marks, `--keep` and `--undo`), then main's newest, merged in like git merges a branch. A merged branch is closed; sync there moves the folder to main's merged version, which has the same files as the branch's newest, and leaves the work since in the files, unsaved, for a new branch. If the folder is behind the branch, it first brings the newest in; that one save is allowed on the closed branch so the next sync can move it.
- **`v2 propose` and `v2 merge <name>`.** A branch on v2.video merges only after someone proposes it, and only its newest version. The first `v2 merge` prints the review and keeps the merge it showed at `refs/v2/review/<name>`; the second sends that commit, so a push in between shows the review again instead of merging something unseen. The checks of the old take stay: the merge is rebuilt from the branch's versions and must match, risky files are marked and binary ones refused, and every merged main version is checked before it enters a folder. The merge is credited to everyone who pushed to the branch. A branch never pushed still merges in the folder, offline; one on v2.video needs v2.video to merge.
