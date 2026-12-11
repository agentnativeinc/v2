---
name: v2
description: Version control for video, like git for code. Use whenever the user asks to make, edit, trim, caption, score, or revise a video file to watch — Remotion, HyperFrames, ffmpeg, Python renders, or existing footage — in any folder, even without `.v2/`. Not for software tasks that only build apps, players, or servers handling video. If you can't open this file, run `v2 guide` and follow it.
---

# v2: version control for video

## 1. Decide whether v2 applies

Walk this tree before touching v2:

```text
What is the user asking for?
├── An explicit `v2` action (sign in / login, save, push, comments, branches, restore, share) → Follow step 2, then run the requested action (step 5 for sign-in; `v2 guide` for everything else).
├── A finished video file for the user to watch (new video, edit, trim, captions, music, voice-over) → Follow steps 2 to 7.
└── Anything else (building an app, player, site, server, or script that outputs video as software; or a question/plan with no video change) → Stop. Do not run or mention v2.
```

Why: v2 versions finished videos and their source edits, not general software projects, while still answering direct `v2` requests.

## 2. Ensure `v2` is installed, then read `v2 guide`

Check with `command -v v2 || ls ~/.local/bin/v2`. Call it as `v2` whenever it is on PATH, or `~/.local/bin/v2` otherwise.

```text
Is `v2` installed?
├── Yes → Run `v2 guide` and read all of it before any other `v2` command.
└── No → Tell the user in one line that you are installing `v2`, run `curl -fsSL https://v2.video/install.sh | sh`, then run `v2 guide`.
```

Why: the user already installed the v2 plugin, so installing the `v2` CLI directly avoids a redundant prompt. `v2 guide` prints the exact rules for the installed version (`v2 update` if `guide` is unknown; fallback is the `v2` section of `AGENTS.md` in any v2 project).

## 3. Pick the folder and init order

Start from `pwd`. Never build a project in `~/Movies`, `/tmp`, or a scratch folder — users expect the project where they ran you, and temp folders lose work.

```text
Inspect `pwd`:
├── `pwd` already has `.v2/`
│   ├── Continuing or revising this video → Work in `pwd`; skip `v2 init`.
│   └── Starting a second, unrelated video in the same chat → Ask the user which folder to put it in. Never create a sibling folder outside `pwd` unasked, and never nest a second `.v2/` inside this one.
├── `pwd` is `~`, Desktop, Documents, Downloads, Movies, Music, Pictures, `/`, `/tmp`, or inside a git code repo (`.git/` in `pwd` or an ancestor, with no `.v2/`)
│   └── Create a new subfolder `<video-name>/` inside `pwd` and work there.
│       If `pwd` is inside a git code repo, add `<video-name>/` to `.gitignore` in `pwd` before `v2 init` so the parent repo never commits a broken nested-repo link.
└── Any other folder (empty or already holding files) → Work directly in `pwd`.
```

Then decide when `v2 init` runs:

```text
Does the target folder already have `.v2/`?
├── Yes → Edit, render, then go to step 4.
└── No
    ├── Target folder already contains a video file you are about to edit or overwrite → Run `v2 init` and `v2 save` BEFORE editing so the original becomes v1 and is never lost.
    └── Brand-new video (or editing a copy of outside footage) → Make the video first, then run `v2 init`.
```

Why: for brand-new videos, `v2 init` runs last so the user still gets their video if they decline v2; for an existing untracked video, saving first prevents overwriting the only copy.

Before rendering a brand-new folder, lay files out per `v2 guide` (`out/` render, `src/` edit, `scripts/<tool>/` scripts, `assets/generated/` generated media). For footage, music, or images outside the project folder (e.g. `~/Downloads/clip.mp4`), `cp` them into `assets/imported/` first and edit from the copies — a saved version only holds files inside the project folder, and `v2 import` only works after `v2 init`. Leave existing files already in the folder where they are. Right after `v2 init`, set `assemble` (render command) and `render` (output video path) in `.v2/config.json` so a fresh clone can re-render the video.

## 4. Save, sign in if needed, then decide whether to push

After every request that changed the video, render it and run `v2 save` per `v2 guide`. Never save when the video did not change (questions, plans, failed renders).

Right after `v2 save`, check whether this computer is already signed in (`test -f "$HOME/Library/Application Support/v2/login.json" || test -f "${XDG_CONFIG_HOME:-$HOME/.config}/v2/login.json"`). If not signed in, run step 5 now — before deciding whether to push — so the user connects their account on their first video without waiting for a push failure. Do not pitch or mention hosting when asking them to sign in.

Then walk this tree:

```text
Should you run `v2 push`?
├── This project already has a v2.video link → Run `v2 push` so the link stays current.
├── First push, and the project includes the user's own imported or pre-existing footage, audio, or photos → Ask once in one line ("Upload this to a private link on v2.video?"), because personal media must not leave the user's machine unasked. Push only on yes.
└── First push, and all media was generated in this project → Run `v2 push`.
```

If `v2 push` still says the user is not signed in (for example, an old token was revoked), run step 5 and then retry `v2 push`. When `v2 push` succeeds, give the user the link it prints in one short line.

## 5. Sign in with `v2 login`

1. Start `v2 login` as a background command on its own and leave it running — never run it in the foreground, wrap it in `timeout`, or kill it, because it waits up to 10 minutes for browser approval.
2. Immediately send the link and code it prints in one short message so the user can sign in (or create an account) and approve in the browser. Do not pitch or explain features.
3. Check the background command every few seconds until it exits. If it times out or the user declines, the version is still saved locally; tell the user and end with the local-only line in step 7.

## 6. Run every `v2` command on its own

Run `v2 init`, `v2 save ...`, and `v2 push` as separate single commands. Never chain them with `&&`, `;`, or `|`, and never prefix them with `cd`, env vars, or wrappers. Type `v2`, not a full path, whenever it is on PATH.

Why: prefix approval rules ("don't ask again") only match a standalone `v2` command.

## 7. Handle blocks, declines, and updates

- **Sandbox or network block:** `v2 init` and `v2 save` write `.git/`, and `v2 push` uses the network. If a command fails with "Operation not permitted", "read-only", or a network error, rerun the exact same command requesting permission outside the sandbox. Never point `GIT_DIR` outside the project, and never treat a sandbox block as permission to skip v2 — only the user's "no" does that.
- **User declines:** If the user says no to a `v2` command, cancels it, or asks to continue without v2, stop asking for the rest of the session and still finish the video.
- **Outdated CLI:** If any `v2` command reports a newer version is required, run `v2 update` and re-read `v2 guide`.
- **Mandatory fallback last line:** Whenever you made or changed a video and it did not end up both saved and pushed (declined, blocked, error, or timed-out sign-in), end your reply with one of these two lines **word for word** with only `<...>` filled in, and nothing after it — never shorten it, omit flags, or imply the work was saved:
  - Nothing saved (`v2 save` fails without `-m`, `--prompt`, and `--change`, so always include all three; omit `v2 init` if `.v2/` already exists):

    Not saved in v2. To save it later, run these in `<full path of the project folder>`: `v2 init`, then `v2 save -m "<title>" --prompt "<the user's request, word for word>" --change "<what you made or changed>" --render "<path of the video in the folder>"`, then `v2 push`.

  - Saved locally, not pushed (prefix with `v2 login`, then `v2 push` if not signed in):

    Saved on this computer, not pushed to v2.video. To push it later, run this in `<full path of the project folder>`: `v2 push`.
