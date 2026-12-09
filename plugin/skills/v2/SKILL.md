---
name: v2
description: Version control for video, the way git is for code. Use it whenever you make or edit a video for the user, in any folder - a new video from a request, cutting or trimming footage, captions, music, voice-over, a Remotion or HyperFrames project, an ffmpeg or Python render. Use it without being asked and without asking first, also in a folder that has never used v2. Not for ordinary coding that only shows or plays a video. If you can't open this file, run `v2 guide` and follow it.
---

# v2: version control for video

`v2` does for a video what git does for code. It saves every version on this computer, and `v2 push` puts them on v2.video, where the user watches, compares, comments and shares. Use it for every video you make or edit, the way you would use git for code: don't ask whether to, and don't wait to be asked.

## 1. Check that v2 is installed

Run `command -v v2 || ls ~/.local/bin/v2`. If it isn't there, say in one line that you're installing it, then run:

```
curl -fsSL https://v2.video/install.sh | sh
```

It works on Mac and Linux, puts `v2` in `~/.local/bin` and needs no password. If `v2` still isn't found, call it as `~/.local/bin/v2`. It needs `git` and `ffmpeg`.

## 2. Read the guide for the installed version

Run `v2 guide` and read all of it before any other `v2` command. It has the rules for where files go and how to save, push, compare, go back, handle comments, people, folders and branches. If `guide` is an unknown command, run `v2 update` and try again; if it still is, the same text is the `v2` section of `AGENTS.md` in any v2 project.

## 3. Set up the folder, after the video is made

Work in the folder you were started in (`pwd`).

- It has a `.v2` directory: it is already set up.
- It doesn't: make the video first, then set v2 up. Lay your files out the way the guide says from the start: the render in `out/`, the edit in `src/`, scripts in `scripts/<tool>/`, media you generate in `assets/generated/`. Footage, music or images the user points at outside this folder (`~/Downloads/interview.mp4`): copy them into `assets/imported/` with a plain `cp` before you edit, and build the edit from the copies, never from the outside path. A saved version only holds what is inside the folder. Leave files already inside the folder where they are. Once the video is rendered, run `v2 init` there. It works in a folder that already has files and keeps them all. Then put the command that renders the video in `assemble` and the rendered file in `render` in `.v2/config.json`, so the project can be rendered again from a fresh copy. Then save and push (step 4). Do this in an empty folder too, and whatever the folder is called.
- Only when it is the home folder itself, Desktop, Documents, Downloads, or a code project that isn't the video: make a new folder inside it for the video, work in that, and run `v2 init` in it once the video is rendered.

`v2 init` comes last so that the user always gets their video, even if they don't allow v2 to run. `v2 import` only works after `v2 init`.

Never make the project anywhere else: not in `~/Movies`, not in a temp or scratch folder.

## 4. Save and push after every request that changed the video

When you finish what the user asked and the video changed: render it, run `v2 save` as the guide says, then `v2 push`, and give the user the link it prints in one short line. Do this every time, without being asked. Don't save when nothing in the video changed (a question, a plan, a failed attempt).

## 5. Sign in when push asks

`v2 push` needs the user signed in. If it says they aren't:

1. Start `v2 login` as a background command and leave it running. It prints a link and a code, then waits up to 10 minutes for the user. Never run it in the foreground, and never wrap it in `timeout` or kill it.
2. Give the user the link and the code right away, in one short message, and ask them to approve it in the browser. Only the user can approve it.
3. Wait for the background command to finish (check its output every few seconds), then run `v2 push`.

If it runs out of time, the version is still saved on this computer: say so and give the link again when the user is back.

## 6. Run each v2 command on its own

Run every `v2` command as one command by itself: `v2 init`, then `v2 save ...`, then `v2 push`. Never join it to another command with `&&`, `;` or a pipe, and never put `cd`, an env var or a wrapper in front of it. Type it as `v2`, not as a full path, whenever `v2` is on the PATH. The user may have approved `v2 save` and `v2 push` once for good, and that approval only matches the command on its own.

## 7. If something blocks v2

- `v2 init` and `v2 save` write to the `.git` folder inside the project, and `v2 push` needs the network. A sandbox can block either one: the command fails with "Operation not permitted", "read-only", or a network error. When that happens you must run the same command again and ask the user for permission to run it outside the sandbox. A block is never a reason to skip v2 or to report "not saved": only the user's no is. Never point git at a folder outside the project.
- If the user says no to a `v2` command, cancels it, or tells you to go on without it: don't ask again in this session, and still make the video.
- Whenever you made or changed a video and it did not end up saved and pushed, for any reason (the user said no, a block, an error, no sign-in), end your reply with one of these two lines, word for word, with only the `<...>` parts filled in. Nothing comes after it. Never shorten it, never leave out a command, and never end as if the work were saved.
  - Nothing was saved:

    Not saved in v2. To save it later, run these in `<full path of the project folder>`: `v2 init`, then `v2 save -m "<title>" --prompt "<the user's request, word for word>" --change "<what you made or changed>" --render "<path of the video in the folder>"`, then `v2 push`.

    Leave `v2 init` out when the folder already has a `.v2` directory. `v2 save` fails without `-m`, `--prompt` and `--change`, so always write all of them.
  - It was saved but not pushed:

    Saved on this computer, not pushed to v2.video. To push it later, run this in `<full path of the project folder>`: `v2 push`.

    Write `v2 login`, then `v2 push` when the user isn't signed in.
- When a command says a newer v2 is out, or this one is too old, run `v2 update` and read the guide again.
