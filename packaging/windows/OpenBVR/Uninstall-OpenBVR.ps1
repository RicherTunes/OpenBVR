<#
Uninstall-OpenBVR.ps1

Per-user uninstall (no admin required):
  - Removes registry entries created by Install-OpenBVR.ps1 (only if they point to OpenBVR)
  - Removes installed files from %LOCALAPPDATA%\OpenBVR

Run:
  powershell -NoProfile -ExecutionPolicy Bypass -File .\Uninstall-OpenBVR.ps1
#>

[CmdletBinding()]
param(
  [switch]$KeepFiles,
  [switch]$Trace
)

function Write-DebugLog([string]$msg) {
  if ($Trace) { Write-Host "[trace] $msg" -ForegroundColor DarkGray }
}

$InstallDir = Join-Path $env:LOCALAPPDATA "OpenBVR"
$ExePath = Join-Path $InstallDir "openbvr.exe"

$ProgId = "OpenBVR.BVRFile"
$ClassesRoot = "HKCU:\Software\Classes"

# Remove file association ONLY if it points to our ProgID
try {
  $extKey = Join-Path $ClassesRoot ".bvr"
  if (Test-Path $extKey) {
    $cur = (Get-ItemProperty -Path $extKey -Name '(default)' -ErrorAction SilentlyContinue).'(default)'
    Write-DebugLog "Current .bvr ProgID = '$cur'"
    if ($cur -eq $ProgId) {
      Remove-Item -Path $extKey -Recurse -Force -ErrorAction SilentlyContinue
      Write-Host "Removed .bvr association key."
    } else {
      Write-Host "Not removing .bvr association (it doesn't point to $ProgId)."
    }
  }
} catch {
  Write-Warning "Failed to remove .bvr association: $_"
}

# Remove ProgID
try {
  $progKey = Join-Path $ClassesRoot $ProgId
  if (Test-Path $progKey) {
    Remove-Item -Path $progKey -Recurse -Force -ErrorAction SilentlyContinue
    Write-Host "Removed ProgID $ProgId."
  }
} catch {
  Write-Warning "Failed to remove ProgID: $_"
}

# Remove context menu
try {
  $ctxKeys = @(
    "HKCU:\Software\Classes\SystemFileAssociations\.bvr\shell\Open with OpenBVR",
    "HKCU:\Software\Classes\SystemFileAssociations\.bvr\shell\Open with OpenBVR (Remux)",
    "HKCU:\Software\Classes\SystemFileAssociations\.bvr\shell\Open with OpenBVR (VLC)",
    "HKCU:\Software\Classes\SystemFileAssociations\.bvr\shell\Open with OpenBVR (VLC, Remux)"
  )
  foreach ($k in $ctxKeys) {
    if (Test-Path $k) {
      Remove-Item -Path $k -Recurse -Force -ErrorAction SilentlyContinue
      Write-Host "Removed context menu entry: $k"
    }
  }
} catch {
  Write-Warning "Failed to remove context menu entry: $_"
}

# Remove App Paths entry (only if it points to our exe)
try {
  $appKey = "HKCU:\Software\Microsoft\Windows\CurrentVersion\App Paths\openbvr.exe"
  if (Test-Path $appKey) {
    $curExe = (Get-ItemProperty -Path $appKey -Name '(default)' -ErrorAction SilentlyContinue).'(default)'
    Write-DebugLog "App Paths openbvr.exe = '$curExe'"
    if ($curExe -and (Resolve-Path -LiteralPath $curExe -ErrorAction SilentlyContinue)) {
      # Compare normalized paths when possible
      $curExeResolved = (Resolve-Path -LiteralPath $curExe -ErrorAction SilentlyContinue).Path
      $ourExeResolved = (Resolve-Path -LiteralPath $ExePath -ErrorAction SilentlyContinue).Path
      if ($curExeResolved -eq $ourExeResolved) {
        Remove-Item -Path $appKey -Recurse -Force -ErrorAction SilentlyContinue
        Write-Host "Removed App Paths entry."
      } else {
        Write-Host "Not removing App Paths entry (it doesn't point to this OpenBVR install)."
      }
    } else {
      # If it points nowhere, safe to remove
      Remove-Item -Path $appKey -Recurse -Force -ErrorAction SilentlyContinue
      Write-Host "Removed App Paths entry (was invalid)."
    }
  }
} catch {
  Write-Warning "Failed to remove App Paths entry: $_"
}

if (-not $KeepFiles) {
  try {
    if (Test-Path $InstallDir) {
      Remove-Item -Path $InstallDir -Recurse -Force -ErrorAction SilentlyContinue
      Write-Host "Removed $InstallDir."
    }
  } catch {
    Write-Warning "Failed to remove install directory: $_"
  }
} else {
  Write-Host "Keeping installed files (KeepFiles set)."
}

Write-Host "Done. If Explorer doesn't immediately pick up changes, sign out/in or restart Explorer."
