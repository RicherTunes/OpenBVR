# Configuration

OpenBVR reads an optional `openbvr.ini` file.

Default location:

- Windows: `%LOCALAPPDATA%\\OpenBVR\\openbvr.ini`
- Other OSes: `$XDG_CONFIG_HOME/OpenBVR/openbvr.ini` (or `~/.config/OpenBVR/openbvr.ini`)

## Format

The file is a minimal INI-like format:

```ini
; comment
key=value
```

Supported keys (case-insensitive):

- `vlc` - path to `vlc.exe` or the VLC folder
- `ffmpeg` - path to `ffmpeg.exe` or the folder
- `ffprobe` - path to `ffprobe.exe` or the folder
- `cache` - cache folder for converted outputs
- `assume_fps` - assumed FPS for raw Annex-B streams (default is 30)

Values may include environment variables like `%LOCALAPPDATA%` or `$HOME`.

## Environment overrides

These override the config file:

- `OPENBVR_VLC`
- `OPENBVR_FFMPEG`
- `OPENBVR_FFPROBE`
- `OPENBVR_CACHE`

