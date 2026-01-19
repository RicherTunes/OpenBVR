<#
Install-OpenBVR.ps1

Per-user install (no admin required):
  - Copies openbvr.exe to %LOCALAPPDATA%\OpenBVR\openbvr.exe
  - Registers .bvr file association (ProgID OpenBVR.BVRFile)
  - Adds a right-click context menu entry: "Open with OpenBVR"
  - Registers App Paths entry so you can run `openbvr.exe` from Win+R

Run:
  powershell -NoProfile -ExecutionPolicy Bypass -File .\Install-OpenBVR.ps1
#>

[CmdletBinding()]
param(
  # Path to openbvr.exe in the extracted folder. If omitted, we'll resolve it relative to this script.
  [string]$SourceExe,

  # Destination install directory. If omitted, defaults to %LOCALAPPDATA%\OpenBVR
  [string]$InstallDir,

  # Overwrite an existing install.
  [switch]$Force,

  # Do not modify the registry or write files; only print what would happen.
  [switch]$DryRun
)


Set-StrictMode -Version Latest
$ErrorActionPreference = 'Stop'

function Get-ScriptDir {
  # In some execution modes $PSScriptRoot may be empty during param binding.
  if ($PSScriptRoot) { return $PSScriptRoot }
  if ($PSCommandPath) { return (Split-Path -Parent $PSCommandPath) }
  if ($MyInvocation -and $MyInvocation.MyCommand -and $MyInvocation.MyCommand.Path) {
    return (Split-Path -Parent $MyInvocation.MyCommand.Path)
  }
  return (Get-Location).Path
}

$scriptDir = Get-ScriptDir

if ([string]::IsNullOrWhiteSpace($SourceExe)) {
  $SourceExe = Join-Path $scriptDir 'openbvr.exe'
}
if ([string]::IsNullOrWhiteSpace($InstallDir)) {
  $InstallDir = Join-Path $env:LOCALAPPDATA 'OpenBVR'
}

function Write-Info([string]$msg) { Write-Host $msg -ForegroundColor Cyan }
function Write-Ok([string]$msg) { Write-Host $msg -ForegroundColor Green }
function Write-Warn([string]$msg) { Write-Host $msg -ForegroundColor Yellow }

if (-not (Test-Path -LiteralPath $SourceExe)) {
  throw "Cannot find openbvr.exe at '$SourceExe'. Run Install.cmd from the extracted OpenBVR folder (or pass -SourceExe explicitly)."
}

Write-Info "Installing OpenBVR (per-user)..."
Write-Info "  Source:  $SourceExe"
Write-Info "  Install: $InstallDir"

if ($DryRun) {
  Write-Warn "DryRun enabled: no files/registry will be modified."
}

if (-not $DryRun) {
  New-Item -ItemType Directory -Path $InstallDir -Force | Out-Null
}

$destExe = Join-Path $InstallDir 'openbvr.exe'

if ((Test-Path -LiteralPath $destExe) -and -not $Force) {
  Write-Warn "openbvr.exe already exists at '$destExe'. Use -Force to overwrite."
} else {
  if (-not $DryRun) {
    Copy-Item -LiteralPath $SourceExe -Destination $destExe -Force
  }
  Write-Ok "Installed: $destExe"
}

if ($DryRun) {
  Write-Ok "DryRun complete."
  return
}

# --- Registry (per-user)
$progId = 'OpenBVR.BVRFile'

# File association
New-Item -Path "HKCU:\Software\Classes\.bvr" -Force | Out-Null
Set-ItemProperty -Path "HKCU:\Software\Classes\.bvr" -Name '(default)' -Value $progId

New-Item -Path "HKCU:\Software\Classes\$progId" -Force | Out-Null
Set-ItemProperty -Path "HKCU:\Software\Classes\$progId" -Name '(default)' -Value 'Blue Iris BVR File'

New-Item -Path "HKCU:\Software\Classes\$progId\shell\open\command" -Force | Out-Null
Set-ItemProperty -Path "HKCU:\Software\Classes\$progId\shell\open\command" -Name '(default)' -Value "\"$destExe\" \"%1\""

# Optional icon (uses VLC icon if available? We'll just point to OpenBVR itself)
New-Item -Path "HKCU:\Software\Classes\$progId\DefaultIcon" -Force | Out-Null
Set-ItemProperty -Path "HKCU:\Software\Classes\$progId\DefaultIcon" -Name '(default)' -Value "$destExe,0"

# Context menu entry (reliable even if default-app association doesn't stick)
$ctx = "HKCU:\Software\Classes\SystemFileAssociations\.bvr\shell\Open with OpenBVR"
New-Item -Path "$ctx\command" -Force | Out-Null
Set-ItemProperty -Path "$ctx" -Name '(default)' -Value 'Open with OpenBVR'
Set-ItemProperty -Path "$ctx\command" -Name '(default)' -Value "\"$destExe\" \"%1\""

# Optional: force-remux entry (useful for stubborn files / better seeking)
$ctx2 = "HKCU:\Software\Classes\SystemFileAssociations\.bvr\shell\Open with OpenBVR (Remux)"
New-Item -Path "$ctx2\command" -Force | Out-Null
Set-ItemProperty -Path "$ctx2" -Name '(default)' -Value 'Open with OpenBVR (Remux)'
Set-ItemProperty -Path "$ctx2\command" -Name '(default)' -Value "\"$destExe\" -force-remux \"%1\""

# App Paths
$appPaths = "HKCU:\Software\Microsoft\Windows\CurrentVersion\App Paths\openbvr.exe"
New-Item -Path $appPaths -Force | Out-Null
Set-ItemProperty -Path $appPaths -Name '(default)' -Value $destExe
Set-ItemProperty -Path $appPaths -Name 'Path' -Value $InstallDir

Write-Host "" 
Write-Host "Done." -ForegroundColor Green
Write-Host "- You can now double-click a .bvr (or right-click -> 'Open with OpenBVR')."
Write-Host "- If Windows still asks what to use: pick OpenBVR and check 'Always'."
