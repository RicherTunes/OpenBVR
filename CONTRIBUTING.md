# Contributing

Thanks for your interest in improving OpenBVR.

## Prerequisites

- Go 1.21+
- (Optional, runtime) VLC and/or FFmpeg

## Quick dev loop

```powershell
go test ./...
go vet ./...
gofmt -w .

# Build the CLI
go build -o dist/openbvr.exe ./cmd/openbvr
```

## Convenience scripts (Windows)

```powershell
./scripts/check.ps1
./scripts/build.ps1 -Arch both -Package
```

## Project layout

- `cmd/openbvr` - main CLI entrypoint
- `internal/sniff` - container/raw codec sniffing
- `internal/vlc` - VLC discovery + headless probe + launch
- `internal/ffmpeg` - FFmpeg discovery + salvage pipeline
- `packaging/windows/OpenBVR` - `.cmd` + PowerShell setup/install scripts

## Style

- Run `gofmt` on all Go code.
- Prefer small, focused PRs with a short rationale.
