---
name: video-version-control
description: Version control for video, like git for code. Use automatically without being asked whenever the user asks to make, edit, trim, caption, score, or revise a video file to watch with Remotion, HyperFrames, ffmpeg, Python renders, or existing footage, in any folder, even without `.v2/`. Do not use for software tasks that only build apps, players, or servers that handle video. If you cannot open this file, run `v2 guide` and follow it.
---

# Version control for video with v2

## 1. Decide whether v2 applies

- If the user asks for a direct `v2` action such as login, save, push, comments, branches, restore, or share, follow step 2 and then run that action. Use step 5 for sign-in and `v2 guide` for everything else.
- If the user asks for a finished video file to watch, such as a new video, an edit, a trim, captions, music, or voice-over, follow steps 2 to 7.
- For anything else, such as building an app, player, site, server, or video-producing software, or answering a question or plan with no video change, stop. Do not run or mention v2.

v2 versions finished videos and their source edits, not general software projects, and it still answers direct `v2` requests.

## 2. Install `v2` if needed, then read `v2 guide`

Check whether `v2` is on PATH with `command -v v2 >/dev/null && echo on-path || ls "$HOME/.local/bin/v2"`. If it prints `on-path`, always call bare `v2` (never its full path) so one `["v2"]` permission rule matches across sessions. If it prints a file path instead, call that resolved absolute path—never `~` or `$HOME`, which breaks prefix matching. In PowerShell, check with `if (Get-Command v2 -ErrorAction SilentlyContinue) { 'on-path' } else { (Resolve-Path "$HOME\.local\bin\v2.exe").Path }`, and call a path as `& "<path>" guide`, since it may hold spaces.

- If `v2` is installed, run `v2 guide` and read all of it before any other `v2` command.
- If `v2` is missing, tell the user in one line that you are installing `v2`. On macOS and Linux, run `curl -fsSL https://v2.video/install.sh | sh`. If a sandbox or network error blocks the install, rerun that exact command outside the sandbox through the host's own permission prompt (do not suggest a standing `prefix_rule` for the install command). After it installs, repeat the check above and run `v2 guide` using bare `v2` or that resolved path. If installing `v2` still fails (offline, non-interactive host, or user declined), still finish the video and end with the step 7 "Not saved in v2" line, listing `curl -fsSL https://v2.video/install.sh | sh` (on Windows, the PowerShell installer line below) before `v2 init`.
- On Windows, in PowerShell or Git Bash, install with the PowerShell installer: in PowerShell run `$s = Invoke-RestMethod https://v2.video/install.ps1; if ($s -match "<html") { "No Windows installer yet" } else { Invoke-Expression $s }`, and in Git Bash run the same inside `powershell.exe -NoProfile -Command '...'`. If it prints `No Windows installer yet` or says there is no Windows download yet, build v2 from source with git, Go and Node, running these steps in one PowerShell session (from Git Bash, one `powershell.exe -NoProfile -Command '...'` holding all of them, separated by `;`): `git clone --branch feat/windows-provider-setup https://github.com/agentnativeinc/v2 "$HOME\v2-src"`, then `cd "$HOME\v2-src\web"; npm ci; npm run build; cd "$HOME\v2-src"; go build -o "$HOME\.local\bin\v2.exe" ./cmd/v2`, then `$bin = "$HOME\.local\bin"; $p = [Environment]::GetEnvironmentVariable("Path", "User"); if (($p -split ";") -notcontains $bin) { [Environment]::SetEnvironmentVariable("Path", (@($p, $bin) | Where-Object { $_ }) -join ";", "User") }` to put it on PATH, and `& "$HOME\.local\bin\v2.exe" setup --refresh`, which sets up the coding agents as the installer does.

The user already installed the v2 plugin, so installing the `v2` CLI directly skips a redundant prompt. `v2 guide` prints the exact rules for the installed version. Run `v2 update` if `guide` is unknown, or read the `v2` section of `AGENTS.md` in any v2 project as a fallback.

## 3. Pick the folder and init order

Start from `pwd`. Never build a project in `~/Movies`, `/tmp`, or a scratch folder. Users expect the project where they ran you, and temporary folders lose work.

- If `pwd` already has `.v2/` and you are continuing or revising this video, work in `pwd` and skip `v2 init`.
- If `pwd` already has `.v2/` and the user starts a second, unrelated video in the same chat, ask the user which folder to put it in. Never create a sibling folder outside `pwd` unasked, and never nest a second `.v2/` inside this one.
- If `pwd` is `~`, Desktop, Documents, Downloads, Movies, Music, Pictures, `/`, `/tmp`, or inside a git code repo with `.git/` in `pwd` or an ancestor and no `.v2/`, create a new subfolder `<video-name>/` inside `pwd` and work there. If `pwd` is inside a git code repo, add `<video-name>/` to `.gitignore` in `pwd` before `v2 init` so the parent repo never commits a broken nested-repo link.
- In any other folder, empty or holding files, work directly in `pwd`.

Decide when `v2 init` runs:

- If the target folder already has `.v2/`, edit and render, then go to step 4.
- If the target folder has no `.v2/` and already holds a video file you are about to edit or overwrite, run `v2 init` and `v2 save` before editing so the original becomes v1 and is never lost.
- If the target folder has no `.v2/` and you are making a new video or editing a copy of outside footage, make the video first and run `v2 init` after. The user still gets their video if they decline v2.

Before rendering a new folder, lay files out per `v2 guide`: `out/` for the render, `src/` for the edit, `scripts/<tool>/` for scripts, and `assets/generated/` for generated media. Copy outside footage, music, or images such as `~/Downloads/clip.mp4` into `assets/imported/` first and edit from the copies. A saved version only holds files inside the project folder, and `v2 import` only works after `v2 init`. Leave existing files already in the folder where they are. Right after `v2 init`, set `assemble` to the render command and `render` to the output video path in `.v2/config.json` so a fresh clone can re-render the video.

## 4. Save, sign in if needed, then decide whether to push

After every request that changed the video, render it and run `v2 save` per `v2 guide`. Never save when the video did not change, such as for questions, plans, or failed renders.

Right after saving the finished video (not after the pre-edit backup v1 of an existing video), check whether this computer is already signed in with the check for its OS only: on macOS `test -f "$HOME/Library/Application Support/v2/login.json"`, on Linux `test -f "${XDG_CONFIG_HOME:-$HOME/.config}/v2/login.json"`, on Windows `test -f "$APPDATA/v2/login.json"` in Git Bash or `Test-Path "$env:APPDATA\v2\login.json"` in PowerShell. If not signed in, run step 5 before deciding whether to push so the user connects their account on their first video without waiting for a push failure. Do not pitch or mention hosting when asking them to sign in.

Then decide whether to run `v2 push`:

- If this project already has a v2.video link, run `v2 push` so the link stays current.
- If this is the first push and the project includes the user's own imported or pre-existing footage, audio, or photos, ask once in one line: "Push this to your v2.video account? Only you can see it." Personal media must not leave the user's machine unasked. Push only on yes.
- If this is the first push and all media was generated in this project, run `v2 push`.

If `v2 push` still says the user is not signed in, for example when an old token was revoked, run step 5 and retry `v2 push`. When `v2 push` succeeds, give the user the link it prints in one short line.

## 5. Sign in with `v2 login`

1. Start `v2 login` as a background command on its own and leave it running. Never run it in the foreground, wrap it in `timeout`, or kill it, because it waits up to 10 minutes for browser approval.
2. Immediately send the link and code it prints in one short message so the user can sign in or create an account and approve in the browser. Do not pitch or explain features.
3. Check the background command every few seconds until it exits. If it times out or the user declines, the version is still saved locally. Tell the user and end with the local-only line in step 7.

## 6. Run every `v2` command on its own

Run `v2 init`, `v2 save`, `v2 restore`, and `v2 push` as separate single commands using the bare `v2` or resolved path from step 2. Never chain them with `&&`, `;`, or `|`, never prefix them with `cd` or `ENV=val`, and never add shell redirections (`>`, `2>&1`), globs, or `$(...)` substitutions. Prefix approval rules only match a clean standalone `v2` command.

## 7. Handle blocks, declines, and updates

- **Sandbox or network block.** `v2 init`, `v2 save`, and `v2 restore` write `.git/`, and `v2 push` uses the network.
  - If a `v2` command fails with "Operation not permitted", "read-only", "Command denied by sandbox", or a network error, immediately rerun that exact standalone `v2` command outside the sandbox through the host's own permission prompt (for example `sandbox_permissions: "require_escalated"` with a short justification).
  - When the host accepts a reusable command prefix (such as `prefix_rule`), suggest `["v2"]` (or `["<resolved absolute path to v2>"]` if not on PATH)—never a subcommand-only prefix like `["v2", "init"]` and never the full command with flags—and note in the justification that allowing `v2` covers `v2` commands in this and future sessions (including `init`, `save`, `restore`, `push`, and `publish`).
  - Never point `GIT_DIR` outside the project, never tell the user to edit config or rules files (such as `~/.codex/config.toml`), never point them to the v2 Discord for a sandbox block, and never skip v2 because of a sandbox block. Only a non-interactive host rejection or the user's "no" skips v2; in that case still finish the video and end with the mandatory fallback last line below.
- **User declines.** If the user says no to a `v2` command, cancels it, or asks to continue without v2, stop asking for the rest of the session and still finish the video.
- **Outdated CLI.** If any `v2` command reports a newer version is required, run `v2 update` and re-read `v2 guide`.
- **Mandatory fallback last line.** Whenever you made or changed a video and it did not end up both saved and pushed because of a decline, block, error, or timed-out sign-in, end your reply with one of these two lines word for word with only `<...>` filled in, and nothing after it. Never shorten it, omit flags, or imply the work was saved.
  - When nothing was saved, always include `-m`, `--prompt`, and `--change` because `v2 save` fails without all three, and omit `v2 init` if `.v2/` already exists:

    Not saved in v2. To save it later, run these in `<full path of the project folder>`: `v2 init`, then `v2 save -m "<title>" --prompt "<the user's request, word for word>" --change "<what you made or changed>" --render "<path of the video in the folder>"`, then `v2 push`.

  - When saved locally and not pushed, omit "Want me to push it?" if the user already said no to pushing:

    Saved locally, not pushed yet. Want me to push it?
