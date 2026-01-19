<!-- Badges -->
[![build](https://github.com/RicherTunes/OpenBVR/actions/workflows/build.yml/badge.svg)](https://github.com/RicherTunes/OpenBVR/actions/workflows/build.yml)
[![release](https://img.shields.io/github/v/release/RicherTunes/OpenBVR?sort=semver)](https://github.com/RicherTunes/OpenBVR/releases)
[![license](https://img.shields.io/github/license/RicherTunes/OpenBVR)](LICENSE)

# OpenBVR

OpenBVR is a small Windows-first tool that tries very hard to play Blue Iris `.bvr` clips **without** installing Blue Iris on the viewing machine.

It works by:

1. **Sniffing** the file to guess whether it's a normal container (MP4/MKV/TS/...) or an Annex-B raw stream (H.264/HEVC).
2. **Probing VLC headlessly** (`cvlc.exe`) against a short list of demuxer candidates to pick the best `--demux=...`.
3. If VLC still can't open the file cleanly (or if you force it), **salvaging with FFmpeg** into MP4/MKV (remux/copy first; optional transcode as last resort), then opening the result in VLC.

This is not magic — some `.bvr` files are truly not VLC/FFmpeg-friendly — but this approach gets you as close to "just double-click it" as reality allows.

> **Not affiliated with Blue Iris.** “Blue Iris” is a product name/trademark of its respective owner. This project is an independent helper tool.

## Quick start (end-user)

Download a release zip, extract, then run:

```bat
openbvr.exe "D:\BlueIris\Cam1\clip.bvr"
```

Useful options:

```bat
openbvr.exe -debug "clip.bvr"
openbvr.exe -version
openbvr.exe -prefer-h265 "clip.bvr"
openbvr.exe -force-remux "clip.bvr"
openbvr.exe -convert-only -export-sidecar -output-format mp4 "clip.bvr"
```

## One-step setup (end-user, per-user install)

From the extracted release folder:

- `Setup.cmd` = install + optionally download portable VLC + portable FFmpeg + write `openbvr.ini`
- `Install.cmd` = install OpenBVR + context menu entries (and set default `.bvr` handler when Blue Iris is not installed)
- `Uninstall.cmd` = remove per-user install + registry entries

## Troubleshooting

If it fails, it’s usually one of:

- VLC not found / wrong path
- `cvlc.exe` missing (probe skipped)
- FFmpeg not found (salvage disabled)
- The `.bvr` is still being written / corrupt / “not really a plain stream”

Start here:

- [Troubleshooting guide](docs/troubleshooting.md)
- [FAQ](docs/faq.md)
- [Config file](docs/config.md)

When filing an issue, include:

```bat
openbvr.exe -version
openbvr.exe -self-test
openbvr.exe -debug -dry-run "yourclip.bvr"
```

## Dependencies and downloads

OpenBVR does **not** ship VLC or FFmpeg in releases.

- You can install them yourself (system-wide), or
- Run `Setup.cmd` to download *portable* builds into `%LOCALAPPDATA%\OpenBVR\deps`.

Notes, licenses, and why this is done this way:

- [Dependencies and licensing notes](docs/dependencies.md)

## Build (developers)

Requires Go 1.21+.

```bash
go test ./...

# Check formatting + vet (recommended)
go vet ./...
gofmt -w .

# Build for Windows x64
GOOS=windows GOARCH=amd64 go build -o dist/openbvr.exe ./cmd/openbvr

# Build for Windows ARM64
GOOS=windows GOARCH=arm64 go build -o dist/openbvr.exe ./cmd/openbvr
```

Windows convenience scripts:

```powershell
./scripts/check.ps1
./scripts/build.ps1 -Arch both -Package
```

Install the CLI from source (Go toolchain):

```bash
go install github.com/RicherTunes/OpenBVR/cmd/openbvr@latest
```

## Repository layout

- `cmd/openbvr` ... main executable
- `internal/sniff` ... file sniffing for container/raw codec
- `internal/vlc` ... VLC discovery + cvlc probe + launch
- `internal/ffmpeg` ... FFmpeg discovery + salvage pipeline
- `packaging/windows/OpenBVR` ... `.cmd` and PowerShell setup/install scripts
- `packaging/msi/wix` ... starter WiX files (MSI work-in-progress)
- `docs/config.md` ... config file and env overrides

## Support

- Please open a GitHub issue with:
  - `openbvr.exe -version`
  - `openbvr.exe -self-test`
  - `openbvr.exe -debug -dry-run "yourfile.bvr"` (if VLC is installed)
- **Do not** upload private footage. If you need to share a sample, redact/sanitize it first.

## License

MIT (see `LICENSE`).

## Security

Please see [SECURITY.md](SECURITY.md) for how to report vulnerabilities.
