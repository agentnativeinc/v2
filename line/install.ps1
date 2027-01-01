# Installs or updates the v2 CLI on Windows, in PowerShell: irm https://v2.video/install.ps1 | iex
# Runs inside the caller's PowerShell, so it throws instead of calling exit.
& {
  $ErrorActionPreference = 'Stop'
  # Windows PowerShell 5.1 redraws a progress bar per chunk, which makes downloads many times slower.
  $ProgressPreference = 'SilentlyContinue'
  [Net.ServicePointManager]::SecurityProtocol = [Net.ServicePointManager]::SecurityProtocol -bor [Net.SecurityProtocolType]::Tls12

  $site = if ($env:V2_INSTALL_SITE) { $env:V2_INSTALL_SITE } else { 'https://v2.video/releases' }
  $file = 'v2-windows-amd64.zip'
  $bin = Join-Path (Join-Path $HOME '.local') 'bin'
  $exe = Join-Path $bin 'v2.exe'

  # A 32-bit PowerShell on 64-bit Windows reports the real architecture in PROCESSOR_ARCHITEW6432.
  $arch = if ($env:PROCESSOR_ARCHITEW6432) { $env:PROCESSOR_ARCHITEW6432 } else { $env:PROCESSOR_ARCHITECTURE }
  if ($arch -ne 'AMD64') { throw "v2 runs on 64-bit Intel and AMD Windows, not $arch." }

  $tmp = Join-Path ([IO.Path]::GetTempPath()) "v2-install-$([guid]::NewGuid())"
  $sums = Join-Path $tmp 'checksums.txt'
  $zip = Join-Path $tmp $file
  $unzipped = Join-Path $tmp 'unzipped'
  New-Item -ItemType Directory -Path $tmp | Out-Null
  try {
    Write-Host 'Downloading v2...'
    try {
      Invoke-WebRequest -UseBasicParsing -Uri "$site/latest/checksums.txt" -OutFile $sums
    } catch {
      throw 'Couldn''t download v2 from v2.video. Nothing was installed; try again in a few minutes.'
    }
    $want = Get-Content $sums | ForEach-Object { $sum, $name = -split $_; if ($name -ceq $file) { $sum } } | Select-Object -First 1
    if (-not $want) { throw 'The latest v2 has no Windows download yet. Nothing was installed; to build it yourself, see https://github.com/agentnativeinc/v2#install' }
    try {
      Invoke-WebRequest -UseBasicParsing -Uri "$site/latest/$file" -OutFile $zip
    } catch {
      throw "Couldn't download $file from v2.video. Nothing was installed; try again in a few minutes."
    }
    # Get-FileHash and Expand-Archive don't load in a Windows PowerShell started under PowerShell 7, which hands down its own module path.
    $hash = [Security.Cryptography.SHA256]::Create().ComputeHash([IO.File]::ReadAllBytes($zip))
    if ([BitConverter]::ToString($hash).Replace('-', '') -ne $want) {
      throw 'The download doesn''t match its checksum. Nothing was installed; try again.'
    }

    Add-Type -AssemblyName System.IO.Compression.FileSystem
    [IO.Compression.ZipFile]::ExtractToDirectory($zip, $unzipped)
    $new = Join-Path $unzipped 'v2.exe'
    $version = try { & $new --version } catch { '' }
    if ($LASTEXITCODE -ne 0 -or $version -notmatch '^v2 version ') { throw 'The downloaded v2 doesn''t run here. Nothing was installed.' }

    New-Item -ItemType Directory -Force -Path $bin | Out-Null
    # Windows won't replace a running v2.exe but will rename it.
    if (Test-Path $exe) {
      Remove-Item "$exe.old" -Force -ErrorAction SilentlyContinue
      if (Test-Path "$exe.old") { throw 'An older v2 is still running. Close it, often a v2 diff, then install again. Nothing was installed.' }
      Move-Item $exe "$exe.old"
    }
    try {
      Move-Item $new $exe
    } catch {
      if (Test-Path "$exe.old") { Move-Item "$exe.old" $exe }
      throw
    }
  } finally {
    Remove-Item -Recurse -Force $tmp -ErrorAction SilentlyContinue
  }

  if (($env:Path -split ';' | ForEach-Object { $_.TrimEnd('\') }) -notcontains $bin) { $env:Path = "$bin;$env:Path" }

  # A running agent keeps the PATH it started with, so a git installed since then is only in the saved one.
  $env:Path = (@($env:Path) + ('Machine', 'User' | ForEach-Object { [Environment]::GetEnvironmentVariable('Path', $_) })) -join ';'

  if (-not (Get-Command git -ErrorAction SilentlyContinue)) { Write-Warning 'v2 needs git: run winget install -s winget Git.Git, then v2 setup in a new terminal' }
  if (-not (Get-Command ffmpeg -ErrorAction SilentlyContinue)) { Write-Warning 'v2 needs ffmpeg: run winget install -s winget Gyan.FFmpeg, then open a new terminal' }

  # setup adds v2 to the saved PATH only once, and installing asks for it again.
  Remove-Item (Join-Path (Join-Path $env:APPDATA 'v2') 'path-set') -ErrorAction SilentlyContinue
  # A failed setup isn't a failed install, and powershell -Command exits 1 when its last command fails.
  $ErrorActionPreference = 'Continue'
  & $exe setup --refresh
  Write-Host "Installed $version to $exe"
}
