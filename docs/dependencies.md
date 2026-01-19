# Dependencies

OpenBVR is intentionally a **small launcher + glue tool**.

It does not try to become a video decoder itself. Instead, it leans on two battle-tested tools:

- **VLC** for playback and demuxing (`vlc.exe`, `cvlc.exe`)
- **FFmpeg** for salvage/conversion when VLC can't directly open a `.bvr`

## What OpenBVR does (and does not) ship

- OpenBVR releases include **only OpenBVR** (the `openbvr.exe` binary + install scripts).
- OpenBVR **does not bundle VLC or FFmpeg** in releases.

Why?

- VLC and FFmpeg have their own licenses and distribution norms.
- Bundling them makes the release huge and adds legal/compliance overhead.
- Most users already have VLC installed, and FFmpeg is easy to install separately.

## Setup.cmd downloads

If you run `Setup.cmd`, it can download **portable builds** of VLC and FFmpeg into:

- `%LOCALAPPDATA%\OpenBVR\deps\vlc`
- `%LOCALAPPDATA%\OpenBVR\deps\ffmpeg`

You can disable downloads:

```bat
powershell -NoProfile -ExecutionPolicy Bypass -Command ^
  "& '.\\Setup-OpenBVR.ps1' -DownloadVLC:$false -DownloadFFmpeg:$false"
```

(Or run `Install.cmd` instead, which never downloads anything.)

## Licensing notes

VLC and FFmpeg are separate projects with separate licenses.

- VLC is published by the VideoLAN project.
- FFmpeg is published by the FFmpeg project; Windows binaries are usually provided by third-party builders.

If your organization has compliance requirements, you should:

1) Install VLC/FFmpeg via your approved channels (winget/IT packaging/internal mirrors), and
2) Point OpenBVR at those paths via `openbvr.ini` or environment variables.

## Security notes

Downloading binaries at install-time has trade-offs.

If you want maximum safety:

- Prefer installing VLC/FFmpeg through a package manager you already trust (winget, enterprise software catalog).
- Pin versions internally.
- Disable downloads in Setup.

If you use Setup downloads:

- They are fetched over HTTPS.
- OpenBVR writes the resolved paths into `openbvr.ini` so the runtime discovery is deterministic.
