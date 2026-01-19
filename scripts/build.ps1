param(
  [ValidateSet("amd64", "arm64", "both")]
  [string]$Arch = "both",
  [string]$Version = "dev",
  [switch]$Package
)

$ErrorActionPreference = "Stop"

$repoRoot = (Resolve-Path (Join-Path $PSScriptRoot "..")).Path
Set-Location $repoRoot

function Get-GitShortCommit {
  try {
    $c = (git rev-parse --short HEAD 2>$null).Trim()
    if ($c) { return $c }
  } catch {}
  return ""
}

$commit = Get-GitShortCommit
$date = (Get-Date).ToString("yyyy-MM-dd")
$ldflags = "-X main.version=$Version"
if ($commit) { $ldflags += " -X main.commit=$commit" }
if ($date) { $ldflags += " -X main.date=$date" }

function Build-One([string]$goarch, [string]$outRoot) {
  Write-Host "==> Building windows/$goarch"
  New-Item -ItemType Directory -Force -Path $outRoot | Out-Null

  $env:GOOS = "windows"
  $env:GOARCH = $goarch
  go build -trimpath -ldflags $ldflags -o (Join-Path $outRoot "openbvr.exe") .\cmd\openbvr

  if (-not $Package) { return }

  Write-Host "==> Packaging windows/$goarch"
  $pkgDir = Join-Path $outRoot "OpenBVR"
  New-Item -ItemType Directory -Force -Path $pkgDir | Out-Null

  Copy-Item packaging\windows\OpenBVR\*.cmd $pkgDir -Force
  Copy-Item packaging\windows\OpenBVR\*.ps1 $pkgDir -Force
  Copy-Item packaging\windows\OpenBVR\README.txt $pkgDir -Force
  if (Test-Path -LiteralPath "LICENSE") {
    Copy-Item LICENSE $pkgDir -Force
  }
  Copy-Item (Join-Path $outRoot "openbvr.exe") (Join-Path $pkgDir "openbvr.exe") -Force

  $meta = @()
  $meta += "OpenBVR"
  $meta += "Version: $Version"
  if ($commit) { $meta += "Commit:  $commit" }
  if ($date) { $meta += "Date:    $date" }
  $meta += "Repo:    https://github.com/RicherTunes/OpenBVR"
  ($meta -join "`r`n") | Out-File -Encoding ascii -NoNewline (Join-Path $pkgDir "VERSION.txt")

  $zipName = "OpenBVR-Windows-$goarch.zip"
  if (Test-Path $zipName) { Remove-Item $zipName -Force }
  Compress-Archive -Path $pkgDir -DestinationPath $zipName -Force
  Write-Host "Wrote $zipName"
}

switch ($Arch) {
  "amd64" { Build-One "amd64" "dist" }
  "arm64" { Build-One "arm64" "dist_arm64" }
  "both"  { Build-One "amd64" "dist"; Build-One "arm64" "dist_arm64" }
}
