<#
Install-OpenBVR.ps1

Per-user install (no admin required):
  - Copies openbvr.exe to %LOCALAPPDATA%\OpenBVR\openbvr.exe
  - Registers OpenBVR ProgID (OpenBVR.BVRFile) and context menu entries
  - Optionally sets OpenBVR as default .bvr handler when Blue Iris is not installed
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

  # Set OpenBVR as default .bvr handler (HKCU\Software\Classes\.bvr -> OpenBVR.BVRFile).
  # If Blue Iris is detected, OpenBVR will NOT take over by default (unless -ForceDefaultAssociation is set).
  # Accepts $true/$false, 1/0, or strings like "true"/"false" (useful when called via .cmd wrappers).
  [object]$SetDefaultAssociation = $true,

  # Force taking over .bvr default association even if Blue Iris appears to be installed.
  [switch]$ForceDefaultAssociation,

  # Do not modify the registry or write files; only print what would happen.
  [switch]$DryRun
)


Set-StrictMode -Version Latest
$ErrorActionPreference = 'Stop'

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

function Get-UninstallDisplayNames([string]$root) {
  $names = @()
  try {
    if (Test-Path $root) {
      Get-ChildItem -Path $root -ErrorAction SilentlyContinue | ForEach-Object {
        try {
          $dn = (Get-ItemProperty -Path $_.PSPath -Name DisplayName -ErrorAction SilentlyContinue).DisplayName
          if (-not [string]::IsNullOrWhiteSpace($dn)) { $names += $dn }
        } catch {
          # ignore
        }
      }
    }
  } catch {
    # ignore
  }
  return $names
}

function Test-BlueIrisInstalled {
  $roots = @(
    "HKLM:\Software\Microsoft\Windows\CurrentVersion\Uninstall",
    "HKLM:\Software\WOW6432Node\Microsoft\Windows\CurrentVersion\Uninstall",
    "HKCU:\Software\Microsoft\Windows\CurrentVersion\Uninstall"
  )

  $all = @()
  foreach ($r in $roots) { $all += (Get-UninstallDisplayNames $r) }

  foreach ($dn in $all) {
    if ($dn -match "Blue\\s*Iris") { return $true }
  }
  return $false
}

function Get-CurrentBvrProgId {
  $paths = @(
    "HKCU:\Software\Classes\.bvr",
    "Registry::HKEY_CLASSES_ROOT\.bvr"
  )
  foreach ($p in $paths) {
    try {
      if (Test-Path $p) {
        $v = (Get-ItemProperty -Path $p -Name '(default)' -ErrorAction SilentlyContinue).'(default)'
        if (-not [string]::IsNullOrWhiteSpace($v)) { return $v }
      }
    } catch {
      # ignore
    }
  }
  return ""
}

if (-not (Test-Path -LiteralPath $SourceExe)) {
  throw @"
Cannot find openbvr.exe at '$SourceExe'.

If you're installing from a release zip:
  - Extract the zip
  - Run Install.cmd from the extracted OpenBVR folder (where openbvr.exe is next to Install.cmd)

If you're running from the repo source tree:
  - Build it first:
      go build -o dist\openbvr.exe .\cmd\openbvr
  - Then run:
      powershell -NoProfile -ExecutionPolicy Bypass -File .\Install-OpenBVR.ps1 -SourceExe ..\..\..\dist\openbvr.exe
"@
}

Write-Info "Installing OpenBVR (per-user)..."
Write-Info "  Source:  $SourceExe"
Write-Info "  Install: $InstallDir"

if ($DryRun) {
  Write-Warn "DryRun enabled: no files/registry will be modified."
}

$SetDefaultAssociation = Convert-ToBool -Value $SetDefaultAssociation -Default $true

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

# Always register our ProgID (does not change default association by itself).
New-Item -Path "HKCU:\Software\Classes\$progId" -Force | Out-Null
Set-ItemProperty -Path "HKCU:\Software\Classes\$progId" -Name '(default)' -Value 'BVR Video Clip'

New-Item -Path "HKCU:\Software\Classes\$progId\shell\open\command" -Force | Out-Null
$openCmd = ('"{0}" "%1"' -f $destExe)
Set-ItemProperty -Path "HKCU:\Software\Classes\$progId\shell\open\command" -Name '(default)' -Value $openCmd

# Optional icon (uses VLC icon if available? We'll just point to OpenBVR itself)
New-Item -Path "HKCU:\Software\Classes\$progId\DefaultIcon" -Force | Out-Null
Set-ItemProperty -Path "HKCU:\Software\Classes\$progId\DefaultIcon" -Name '(default)' -Value "$destExe,0"

# Decide whether to take over default association.
$blueIris = Test-BlueIrisInstalled
$currentProgId = Get-CurrentBvrProgId
if ($SetDefaultAssociation) {
  if ($blueIris -and -not $ForceDefaultAssociation) {
    Write-Warn "Blue Iris appears to be installed. Leaving the default .bvr association unchanged to avoid conflicts."
    if ($currentProgId) { Write-Warn "Current .bvr ProgID: $currentProgId" }
    Write-Warn "You can still right-click a .bvr and use the OpenBVR context menu entries."
    Write-Warn "To force OpenBVR as default anyway: re-run with -ForceDefaultAssociation."
  } else {
    New-Item -Path "HKCU:\Software\Classes\.bvr" -Force | Out-Null
    Set-ItemProperty -Path "HKCU:\Software\Classes\.bvr" -Name '(default)' -Value $progId
    if ($blueIris) {
      Write-Warn "Forced OpenBVR as default .bvr handler even though Blue Iris appears installed."
    } else {
      Write-Ok "Set OpenBVR as default handler for .bvr (per-user)."
    }
  }
} else {
  Write-Info "Skipping default .bvr association (SetDefaultAssociation=false)."
}

# Context menu entries (reliable even if default association doesn't stick)
$ctx = "HKCU:\Software\Classes\SystemFileAssociations\.bvr\shell\Open with OpenBVR (VLC)"
New-Item -Path "$ctx\command" -Force | Out-Null
Set-ItemProperty -Path "$ctx" -Name '(default)' -Value 'Open with OpenBVR (VLC)'
Set-ItemProperty -Path "$ctx" -Name 'Icon' -Value "$destExe,0"
Set-ItemProperty -Path "$ctx\command" -Name '(default)' -Value $openCmd

# Optional: force-remux entry (useful for stubborn files / better seeking)
$ctx2 = "HKCU:\Software\Classes\SystemFileAssociations\.bvr\shell\Open with OpenBVR (VLC, Remux)"
New-Item -Path "$ctx2\command" -Force | Out-Null
Set-ItemProperty -Path "$ctx2" -Name '(default)' -Value 'Open with OpenBVR (VLC, Remux)'
Set-ItemProperty -Path "$ctx2" -Name 'Icon' -Value "$destExe,0"
$remuxCmd = ('"{0}" -force-remux "%1"' -f $destExe)
Set-ItemProperty -Path "$ctx2\command" -Name '(default)' -Value $remuxCmd

# App Paths
$appPaths = "HKCU:\Software\Microsoft\Windows\CurrentVersion\App Paths\openbvr.exe"
New-Item -Path $appPaths -Force | Out-Null
Set-ItemProperty -Path $appPaths -Name '(default)' -Value $destExe
Set-ItemProperty -Path $appPaths -Name 'Path' -Value $InstallDir

Write-Host "" 
Write-Host "Done." -ForegroundColor Green
Write-Host "- You can now right-click a .bvr -> 'Open with OpenBVR (VLC)'."
Write-Host "- If OpenBVR was set as default, you can also double-click .bvr files."
Write-Host "- If Windows still asks what to use: pick OpenBVR and check 'Always'."
