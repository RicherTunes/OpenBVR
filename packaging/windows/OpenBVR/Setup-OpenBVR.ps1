<#
Setup-OpenBVR.ps1

One-step setup (per-user; no admin required):
  - Installs OpenBVR to %LOCALAPPDATA%\OpenBVR
  - Adds context menu entries for .bvr files
  - If Blue Iris is not installed, OpenBVR can also become the default .bvr handler (per-user)
  - Optionally downloads portable VLC + FFmpeg into %LOCALAPPDATA%\OpenBVR\deps
  - Writes openbvr.ini so OpenBVR can find vlc.exe/ffmpeg.exe

Run:
  powershell -NoProfile -ExecutionPolicy Bypass -File .\Setup-OpenBVR.ps1

Notes:
  - VLC is downloaded from VideoLAN's official get.videolan.org.
  - FFmpeg Windows binaries are downloaded from gyan.dev (third-party builds).
#>

[CmdletBinding()]
param(
  # Path to openbvr.exe in the extracted folder. If omitted, we'll resolve it relative to this script.
  [string]$SourceExe,

  # Destination install directory. If omitted, defaults to %LOCALAPPDATA%\OpenBVR
  [string]$InstallDir,

  # Overwrite an existing install.
  [switch]$Force,

  # Download portable VLC + FFmpeg if they're not found.
  # Accepts $true/$false, 1/0, or strings like "true"/"false" (useful when called via .cmd wrappers).
  [object]$DownloadVLC = $true,
  [object]$DownloadFFmpeg = $true,

  # Do not download, write files, or touch registry; only print what would happen.
  [switch]$DryRun,

  # Verbose logs.
  [switch]$Trace
)

$ErrorActionPreference = 'Stop'
Set-StrictMode -Version Latest

function Convert-ToBool {
  param(
    [Parameter(ValueFromPipeline = $true)]
    [object]$Value,
    [bool]$Default
  )

  if ($null -eq $Value) { return $Default }
  if ($Value -is [bool]) { return [bool]$Value }
  if ($Value -is [int]) { return ([int]$Value -ne 0) }

  $s = ($Value.ToString()).Trim().ToLowerInvariant()
  switch ($s) {
    "1" { return $true }
    "0" { return $false }
    "true" { return $true }
    "false" { return $false }
    "yes" { return $true }
    "no" { return $false }
    default { return $Default }
  }
}

function Get-ScriptDir {
  # In some execution modes $PSScriptRoot may be empty during param binding.
  if ($PSScriptRoot) { return $PSScriptRoot }
  if ($PSCommandPath) { return (Split-Path -Parent $PSCommandPath) }
  if ($MyInvocation -and $MyInvocation.MyCommand -and $MyInvocation.MyCommand.Path) {
    return (Split-Path -Parent $MyInvocation.MyCommand.Path)
  }
  return (Get-Location).Path
}

function Write-DebugLog([string]$msg) {
  if ($Trace) { Write-Host "[trace] $msg" -ForegroundColor DarkGray }
}

$scriptDir = Get-ScriptDir

function Resolve-SourceExePath {
  param([string]$Value)

  if (-not [string]::IsNullOrWhiteSpace($Value)) {
    return $Value
  }

  # Default: expected layout in release zip (openbvr.exe next to scripts)
  $p = Join-Path $scriptDir 'openbvr.exe'
  if (Test-Path -LiteralPath $p) { return $p }

  # Dev-friendly fallback: look for dist/openbvr.exe when running from the repo
  $dir = $scriptDir
  for ($i = 0; $i -lt 6; $i++) {
    $d = Join-Path $dir 'dist\openbvr.exe'
    if (Test-Path -LiteralPath $d) { return $d }

    $d2 = Join-Path $dir 'dist_arm64\openbvr.exe'
    if (Test-Path -LiteralPath $d2) { return $d2 }

    $parent = Split-Path -Parent $dir
    if ([string]::IsNullOrWhiteSpace($parent) -or $parent -eq $dir) { break }
    $dir = $parent
  }

  return (Join-Path $scriptDir 'openbvr.exe')
}

if ([string]::IsNullOrWhiteSpace($SourceExe)) {
  $SourceExe = Resolve-SourceExePath $SourceExe
}
if ([string]::IsNullOrWhiteSpace($InstallDir)) {
  $InstallDir = Join-Path $env:LOCALAPPDATA 'OpenBVR'
}

function Write-Info([string]$msg) { Write-Host $msg -ForegroundColor Cyan }
function Write-Ok([string]$msg) { Write-Host $msg -ForegroundColor Green }
function Write-Warn([string]$msg) { Write-Host $msg -ForegroundColor Yellow }

# Ensure TLS 1.2 on older Windows PowerShell builds.
try {
  [Net.ServicePointManager]::SecurityProtocol = [Net.SecurityProtocolType]::Tls12 -bor [Net.ServicePointManager]::SecurityProtocol
} catch {
  # ignore
}

if ($DryRun) {
  Write-Warn "DryRun enabled: no downloads/files/registry will be modified."
}

$DownloadVLC = Convert-ToBool -Value $DownloadVLC -Default $true
$DownloadFFmpeg = Convert-ToBool -Value $DownloadFFmpeg -Default $true

if (-not (Test-Path -LiteralPath $SourceExe)) {
  throw @"
Cannot find openbvr.exe at '$SourceExe'.

If you're setting up from a release zip:
  - Extract the zip
  - Run Setup.cmd from the extracted OpenBVR folder (where openbvr.exe is next to Setup.cmd)

If you're running from the repo source tree:
  - Build it first:
      go build -o dist\openbvr.exe .\cmd\openbvr
  - Then run:
      powershell -NoProfile -ExecutionPolicy Bypass -File .\Setup-OpenBVR.ps1 -SourceExe ..\..\..\dist\openbvr.exe
"@
}

# 1) Install OpenBVR (file association + context menu)
Write-Info "Installing OpenBVR..."

if (-not $DryRun) {
  & (Join-Path $scriptDir 'Install-OpenBVR.ps1') -SourceExe $SourceExe -InstallDir $InstallDir -Force:$Force
} else {
  Write-Info "(DryRun) Would run Install-OpenBVR.ps1"
}

$depsDir = Join-Path $InstallDir 'deps'
if (-not $DryRun) {
  New-Item -ItemType Directory -Path $depsDir -Force | Out-Null
}

function Get-OsArch {
  # Try to detect real machine arch even from 32-bit PowerShell.
  $arch = $env:PROCESSOR_ARCHITECTURE
  if ($arch -eq 'x86' -and $env:PROCESSOR_ARCHITEW6432) {
    $arch = $env:PROCESSOR_ARCHITEW6432
  }
  return $arch
}

function Find-VLC {
  # PATH
  $cmd = Get-Command vlc.exe -ErrorAction SilentlyContinue
  if ($cmd) { return $cmd.Source }

  # Common install locations
  $pf = $env:ProgramFiles
  $pfx86 = ${env:ProgramFiles(x86)}
  $cands = @()
  if ($pf) { $cands += (Join-Path $pf 'VideoLAN\VLC\vlc.exe') }
  if ($pfx86) { $cands += (Join-Path $pfx86 'VideoLAN\VLC\vlc.exe') }
  foreach ($c in $cands) { if (Test-Path -LiteralPath $c) { return $c } }

  # Portable deps (if already downloaded)
  $portableRoot = Join-Path $depsDir 'vlc'
  if (Test-Path -LiteralPath $portableRoot) {
    $hit = Get-ChildItem -Path $portableRoot -Recurse -Filter vlc.exe -ErrorAction SilentlyContinue | Select-Object -First 1
    if ($hit) { return $hit.FullName }
  }

  # Registry (best-effort)
  $keys = @(
    'HKLM:\SOFTWARE\VideoLAN\VLC',
    'HKLM:\SOFTWARE\WOW6432Node\VideoLAN\VLC'
  )
  foreach ($k in $keys) {
    try {
      $p = (Get-ItemProperty -Path $k -Name InstallDir -ErrorAction Stop).InstallDir
      if ($p) {
        $exe = Join-Path $p 'vlc.exe'
        if (Test-Path -LiteralPath $exe) { return $exe }
      }
    } catch { }
  }

  return $null
}

function Download-PortableVLC {
  param([string]$DestRoot)

  $arch = Get-OsArch
  $isArm = $arch -match 'ARM64'

  if (-not $isArm) {
    $baseUrl = 'https://get.videolan.org/vlc/last/win64/'
    Write-Info "Fetching VLC index: $baseUrl"
    $html = (Invoke-WebRequest -UseBasicParsing -Uri $baseUrl).Content
    $m = [regex]::Match($html, 'vlc-[0-9\.]+-win64\.zip')
    if (-not $m.Success) { throw "Couldn't find VLC win64 zip in index." }
    $zipName = $m.Value
    $zipUrl = $baseUrl + $zipName
  } else {
    # No /last/winarm64 at the moment; infer latest version then use /<ver>/winarm64/
    $root = 'https://get.videolan.org/vlc/last/'
    Write-Info "Fetching VLC index: $root"
    $html = (Invoke-WebRequest -UseBasicParsing -Uri $root).Content
    $m = [regex]::Match($html, 'vlc-([0-9\.]+)\.tar\.xz')
    if (-not $m.Success) { throw "Couldn't infer latest VLC version from /vlc/last/." }
    $ver = $m.Groups[1].Value
    $baseUrl = "https://get.videolan.org/vlc/$ver/winarm64/"
    Write-Info "Fetching VLC ARM64 index: $baseUrl"
    $html2 = (Invoke-WebRequest -UseBasicParsing -Uri $baseUrl).Content
    $m2 = [regex]::Match($html2, "vlc-$ver-winarm64\\.zip")
    if (-not $m2.Success) {
      # Fallback: any winarm64 zip in that folder
      $m2 = [regex]::Match($html2, 'vlc-[0-9\.]+-winarm64\.zip')
    }
    if (-not $m2.Success) { throw "Couldn't find VLC winarm64 zip in index." }
    $zipName = $m2.Value
    $zipUrl = $baseUrl + $zipName
  }

  $tmp = Join-Path $env:TEMP $zipName
  Write-Info "Downloading VLC: $zipUrl"
  Invoke-WebRequest -UseBasicParsing -Uri $zipUrl -OutFile $tmp

  if (Test-Path -LiteralPath $DestRoot) {
    Remove-Item -LiteralPath $DestRoot -Recurse -Force
  }
  New-Item -ItemType Directory -Path $DestRoot -Force | Out-Null

  Write-Info "Extracting VLC to: $DestRoot"
  Expand-Archive -LiteralPath $tmp -DestinationPath $DestRoot -Force
  Remove-Item -LiteralPath $tmp -Force -ErrorAction SilentlyContinue
}

function Find-FFmpeg {
  $cmd = Get-Command ffmpeg.exe -ErrorAction SilentlyContinue
  if ($cmd) { return @{ ffmpeg=$cmd.Source; ffprobe=(Get-Command ffprobe.exe -ErrorAction SilentlyContinue).Source } }

  $portableRoot = Join-Path $depsDir 'ffmpeg'
  if (Test-Path -LiteralPath $portableRoot) {
    $ff = Get-ChildItem -Path $portableRoot -Recurse -Filter ffmpeg.exe -ErrorAction SilentlyContinue | Select-Object -First 1
    $fp = Get-ChildItem -Path $portableRoot -Recurse -Filter ffprobe.exe -ErrorAction SilentlyContinue | Select-Object -First 1
    if ($ff) {
      return @{ ffmpeg=$ff.FullName; ffprobe=($fp.FullName) }
    }
  }
  return $null
}

function Download-PortableFFmpeg {
  param([string]$DestRoot)

  $url = 'https://www.gyan.dev/ffmpeg/builds/ffmpeg-release-essentials.zip'
  $tmp = Join-Path $env:TEMP 'ffmpeg-release-essentials.zip'
  Write-Info "Downloading FFmpeg (release essentials): $url"
  Invoke-WebRequest -UseBasicParsing -Uri $url -OutFile $tmp

  if (Test-Path -LiteralPath $DestRoot) {
    Remove-Item -LiteralPath $DestRoot -Recurse -Force
  }
  New-Item -ItemType Directory -Path $DestRoot -Force | Out-Null

  Write-Info "Extracting FFmpeg to: $DestRoot"
  Expand-Archive -LiteralPath $tmp -DestinationPath $DestRoot -Force
  Remove-Item -LiteralPath $tmp -Force -ErrorAction SilentlyContinue
}

# 2) VLC
$vlcExe = Find-VLC
if ($vlcExe) {
  Write-Ok "VLC found: $vlcExe"
} elseif ($DownloadVLC) {
  if ($DryRun) {
    Write-Info "(DryRun) Would download portable VLC into: $(Join-Path $depsDir 'vlc')"
  } else {
    Write-Warn "VLC not found. Downloading portable VLC..."
    $vlcRoot = Join-Path $depsDir 'vlc'
    Download-PortableVLC -DestRoot $vlcRoot
    $vlcExe = Find-VLC
    if ($vlcExe) { Write-Ok "VLC installed (portable): $vlcExe" } else { Write-Warn "VLC download finished, but vlc.exe still not found." }
  }
} else {
  Write-Warn "VLC not found. (DownloadVLC=false)"
}

# 3) FFmpeg
$ff = Find-FFmpeg
$ffmpegExe = $null
$ffprobeExe = $null
if ($ff) {
  $ffmpegExe = $ff.ffmpeg
  $ffprobeExe = $ff.ffprobe
  Write-Ok "FFmpeg found: $ffmpegExe"
} elseif ($DownloadFFmpeg) {
  if ($DryRun) {
    Write-Info "(DryRun) Would download portable FFmpeg into: $(Join-Path $depsDir 'ffmpeg')"
  } else {
    Write-Warn "FFmpeg not found. Downloading portable FFmpeg..."
    $ffRoot = Join-Path $depsDir 'ffmpeg'
    Download-PortableFFmpeg -DestRoot $ffRoot
    $ff = Find-FFmpeg
    if ($ff) {
      $ffmpegExe = $ff.ffmpeg
      $ffprobeExe = $ff.ffprobe
      Write-Ok "FFmpeg installed (portable): $ffmpegExe"
    } else {
      Write-Warn "FFmpeg download finished, but ffmpeg.exe still not found."
    }
  }
} else {
  Write-Warn "FFmpeg not found. (DownloadFFmpeg=false)"
}

# 4) Write config
$cfgPath = Join-Path $InstallDir 'openbvr.ini'
$lines = @(
  '; OpenBVR config (auto-generated by Setup-OpenBVR.ps1)',
  '; You can edit this file manually.',
  ''
)
if ($vlcExe) { $lines += "vlc=$vlcExe" }
if ($ffmpegExe) { $lines += "ffmpeg=$ffmpegExe" }
if ($ffprobeExe) { $lines += "ffprobe=$ffprobeExe" }

if ($DryRun) {
  Write-Info "(DryRun) Would write config: $cfgPath"
} else {
  New-Item -ItemType Directory -Path $InstallDir -Force | Out-Null
  Set-Content -LiteralPath $cfgPath -Value $lines -Encoding UTF8
  Write-Ok "Wrote config: $cfgPath"
}

Write-Host "" 
Write-Ok "Done."
Write-Host "- Right-click any .bvr -> 'Open with OpenBVR (VLC)'."
Write-Host "- If OpenBVR is set as default, you can also double-click .bvr files."
Write-Host "- Cache output goes to: $(Join-Path $InstallDir 'cache')" 
