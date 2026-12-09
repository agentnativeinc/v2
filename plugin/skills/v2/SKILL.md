---
name: v2
description: Save, compare and share versions of a video project with the v2 CLI and v2.video. Use when the user makes or edits a video with you (Remotion, ffmpeg, HyperFrames or any other tool) and when they ask to save a version, go back to an earlier cut, compare cuts, get a link, share or publish a video, read or fix comments, add people or clients, send a version for review, or use branches or folders. Use it in any folder that has a .v2 directory, and whenever the user mentions v2 or v2.video.
---

# v2: versions for a video project

`v2` is a command-line program. It saves every version of a video project on this computer, and `v2 push` puts them on v2.video, where the user watches, compares, comments and shares. Do these steps in order.

## 1. Check that v2 is installed

Run `command -v v2 && v2 --version`.

If it isn't there, tell the user you're installing it, then run:

```
curl -fsSL https://v2.video/install.sh | sh
```

It works on Mac and Linux, puts `v2` in `~/.local/bin` and needs no password. If `v2` still isn't found, call it as `~/.local/bin/v2`. It needs `git` and `ffmpeg`; the installer says if one is missing.

## 2. Read the guide for the installed version

Run `v2 guide`. It prints how to use the v2 that is installed here. If it says `guide` is an unknown command, run `v2 update` and try again. If it still is, the same guide is the `v2` section of `AGENTS.md` in any v2 project (`v2 init` writes it).

Read all of it before you run any other `v2` command, and follow it. It covers where files go, saving, going back, comparing, comments, pushing, publishing, people, review, folders, branches, syncing and merging. Commands change between versions, so trust the guide over what you remember.

## 3. Start or find the project

- A folder with a `.v2` directory is already a v2 project. Work in it.
- A new video gets its own new folder. Never start one in the home folder, Desktop, Documents or Downloads. In the video's folder, run `v2 init`.
- To work on a video that is on v2.video, run `v2 clone <its link> [folder]`.

`v2 init` and `v2 save` write to the `.git` folder inside the project. If a sandbox blocks that, ask the user to allow the command. Never point git at a folder outside the project: the versions would be lost.

## 4. Sign in only when a command asks

Saving, going back and comparing work without an account. When a command says the user isn't signed in, run `v2 login` in the background. It prints a link and a code and waits up to 10 minutes. Give the user the link and the code, ask them to approve it in the browser, and wait for the command to finish. Only the user can approve it. In a run with nobody watching, stop and say so.

## 5. Keep v2 current

When a command says a newer v2 is out, or that this v2 is too old, run `v2 update`, then read the guide again.
