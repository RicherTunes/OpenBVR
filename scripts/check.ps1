$ErrorActionPreference = "Stop"

$repoRoot = (Resolve-Path (Join-Path $PSScriptRoot "..")).Path
Set-Location $repoRoot

Write-Host "==> gofmt (check)"
$unformatted = (gofmt -l .) | Where-Object { $_ -ne "" }
if ($unformatted.Count -gt 0) {
  Write-Host "The following files need gofmt:"
  $unformatted | ForEach-Object { Write-Host "  $_" }
  exit 1
}

Write-Host "==> go test"
go test ./...

Write-Host "==> go vet"
go vet ./...

Write-Host "OK"

