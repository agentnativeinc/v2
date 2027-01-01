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

### Windows x64

v2 runs natively, without WSL. It needs Git for Windows and ffmpeg: run `winget install -s winget Git.Git Gyan.FFmpeg`, then open a new terminal. A coding agent keeps the PATH it started with, so restart it from there too.

In PowerShell (from Git Bash or cmd.exe, type `powershell` first):

```powershell
$s = Invoke-RestMethod https://v2.video/install.ps1; if ($s -match "<html") { "No Windows installer yet" } else { Invoke-Expression $s }
```

Like the macOS installer, it puts `v2.exe` in `%USERPROFILE%\.local\bin`, adds that to your PATH and sets up your coding agents. v2.video has no Windows download yet, so for now it prints `No Windows installer yet` or says there's no Windows download, and installs nothing: build from source below.

Where PowerShell can't run it, paste this into cmd.exe:

```bat
set "v2dl=%TEMP%\v2-download-%RANDOM%%RANDOM%"
mkdir "%v2dl%" && cd /d "%v2dl%" && curl.exe -fLO https://v2.video/releases/latest/v2-windows-amd64.zip && curl.exe -fLO https://v2.video/releases/latest/checksums.txt && certutil -hashfile v2-windows-amd64.zip SHA256 | findstr /x /r "[0-9a-f][0-9a-f]*" > sha256.txt
if not exist "%USERPROFILE%\.local\bin" mkdir "%USERPROFILE%\.local\bin"
cd /d "%v2dl%" && for /f %h in (sha256.txt) do for /f "delims=" %l in (checksums.txt) do if /i "%l"=="%h  v2-windows-amd64.zip" (tar -xf v2-windows-amd64.zip -C "%USERPROFILE%\.local\bin" && "%USERPROFILE%\.local\bin\v2.exe" setup --refresh)
```

It downloads into a new folder and stops at the first error. A 404 from curl means there's no Windows download yet. The last line installs only when a line of `checksums.txt` is exactly the download's SHA-256, two spaces and its name.

`setup` adds v2 to your PATH and sets up your coding agents. Open a new terminal, and restart your coding agent, to call it as `v2`.

### Windows: build from source

Until v2.video has a Windows download, build v2 yourself. This also needs Go and Node: run `winget install -s winget GoLang.Go OpenJS.NodeJS.LTS`, then open a new PowerShell and run:

```powershell
git clone https://github.com/agentnativeinc/v2 v2-src
cd v2-src\web; npm ci; npm run build; cd ..
go build -o "$HOME\.local\bin\v2.exe" ./cmd/v2
$bin = "$HOME\.local\bin"; $p = [Environment]::GetEnvironmentVariable("Path", "User")
if (($p -split ";") -notcontains $bin) { [Environment]::SetEnvironmentVariable("Path", (@($p, $bin) | Where-Object { $_ }) -join ";", "User") }
& "$bin\v2.exe" setup --refresh
```

The last two lines put v2 on your PATH and set up your coding agents, as the installer does.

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
