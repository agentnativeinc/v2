<img src="plugin/.claude-plugin/icon.png" alt="v2 logo" width="96" height="96">

# v2

v2 saves every version of a video project. Code and text go through git. Footage, music and renders go into v2's own store. Any version comes back exactly.

It's built for making videos with a coding agent such as Claude Code or Codex. `v2 init` teaches the agent to save a version after each edit, with the prompt that asked for it. `v2 diff` opens every version in the browser, so you can watch one, compare two and leave timed comments for the agent to fix. `v2 push` shares them on [v2.video](https://v2.video).

## Install

macOS and Linux:

```sh
curl -fsSL https://v2.video/install.sh | sh
```

The installer also sets v2 up in every coding agent it finds (Claude Code, Codex, Cursor, OpenCode, Antigravity), so there is nothing to run after it.

Windows x64 (native, no WSL): v2.video has no Windows installer yet, so build v2 from source as below. The build sets up your coding agents the same way.

### Windows: build from source

In PowerShell:

```powershell
winget install Git.Git Gyan.FFmpeg GoLang.Go OpenJS.NodeJS.LTS
# open a new terminal so the tools are on PATH, then:
git clone --branch feat/windows-provider-setup https://github.com/agentnativeinc/v2; cd v2
cd web; npm ci; npm run build; cd ..
go build -o "$HOME\.local\bin\v2.exe" ./cmd/v2
[Environment]::SetEnvironmentVariable("Path", [Environment]::GetEnvironmentVariable("Path", "User") + ";$HOME\.local\bin", "User")
& "$HOME\.local\bin\v2.exe" setup --refresh   # sets up your coding agents, as the installer does
```

v2 needs git and ffmpeg. Releases are signed, and `v2 update` checks the signature before it replaces itself.

## Use

```sh
cd your-video-project   # or a new empty folder
v2 init                 # set up the project and teach your agent to use v2
claude                  # ask for edits as usual; the agent saves a version after each one
v2 log                  # list versions, newest first
v2 diff                 # watch, compare and comment in the browser
v2 restore v3            # bring back version 3 exactly, saved as a new version
v2 push                 # upload to v2.video and print a private link
v2 push --org acme      # the same for a new video that belongs to your organization
```

Run `v2 --help` for every command.

## Build from source

Go (see `go.mod`) and Node 24:

```sh
(cd web && npm ci && npm run build)   # the v2 diff page, embedded in the binary
go build -o v2 ./cmd/v2
```

`go install` doesn't work: the page has to be built first, and Go would name the binary `cmd`.

See [CONTRIBUTING.md](CONTRIBUTING.md) to run the checks and tests, and [docs/decisions.md](docs/decisions.md) for why v2 works the way it does.

## License

[MIT](LICENSE)
