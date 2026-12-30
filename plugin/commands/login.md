---
description: Sign in to v2 or create an account.
---

# Sign in to v2

1. Check that `v2` is installed by running `command -v v2 || ls ~/.local/bin/v2`. If it is missing, tell the user in one line that you are installing `v2`; on macOS and Linux, run `curl -fsSL https://v2.video/install.sh | sh`. Call it as `v2` when it is on PATH, or `~/.local/bin/v2` otherwise.
   In PowerShell, check with `Get-Command v2` or `Test-Path "$HOME\.local\bin\v2.exe"`, call it as `v2` or `& "$HOME\.local\bin\v2.exe"`. On Windows, in PowerShell or Git Bash, install with the PowerShell installer: in PowerShell run `$s = Invoke-RestMethod https://v2.video/install.ps1; if ($s -match "<html") { "No Windows installer yet" } else { Invoke-Expression $s }`, and in Git Bash run the same inside `powershell.exe -NoProfile -Command '...'`. If it prints `No Windows installer yet` or says there is no Windows download yet, build v2 from source with git, Go and Node, running these steps in one PowerShell session (from Git Bash, one `powershell.exe -NoProfile -Command '...'` holding all of them, separated by `;`): `git clone --branch feat/windows-provider-setup https://github.com/agentnativeinc/v2 "$HOME\v2-src"`, then `cd "$HOME\v2-src\web"; npm ci; npm run build; cd "$HOME\v2-src"; go build -o "$HOME\.local\bin\v2.exe" ./cmd/v2`, then `$bin = "$HOME\.local\bin"; $p = [Environment]::GetEnvironmentVariable("Path", "User"); if (($p -split ";") -notcontains $bin) { [Environment]::SetEnvironmentVariable("Path", (@($p, $bin) | Where-Object { $_ }) -join ";", "User") }` to put it on PATH, and `& "$HOME\.local\bin\v2.exe" setup --refresh`, which sets up the coding agents as the installer does.
2. Start `v2 login` as a background command on its own, without `&&`, `;`, `|`, `cd`, or `timeout`.
3. If it prints that the user is already signed in, tell them and stop.
4. Otherwise, immediately send the link and code it prints in one short message so the user can sign in or create an account and approve in the browser. Do not pitch or explain features.
5. Check the background command every few seconds until it exits, then confirm in one line that they are signed in.
