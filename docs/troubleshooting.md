# Troubleshooting

OpenBVR is "smart", but `.bvr` files are sometimes... *not cooperative*.

This page is a practical checklist to get from "it failed" to "I have a playable clip".

## 0) Start with the built-in self-test

Run:

```bat
openbvr.exe -self-test
```

This tells you:

- where OpenBVR is reading config from
- which `vlc.exe` and `cvlc.exe` it found
- whether FFmpeg is available
- which cache folder it will use

If VLC isn't found, almost everything else will fail early.

## 1) VLC not found

Symptoms:

- `Error: VLC not found...`
- Nothing launches when you double-click

Fix options:

- Install VLC normally, *or*
- Point OpenBVR directly:

```bat
openbvr.exe -vlc "C:\Program Files\VideoLAN\VLC\vlc.exe" "clip.bvr"
```

Or set it in the config file:

- `%LOCALAPPDATA%\OpenBVR\openbvr.ini`

```ini
vlc=C:\Program Files\VideoLAN\VLC\vlc.exe
```

## 2) Probe skipped (no `cvlc.exe`)

OpenBVR uses `cvlc.exe` (headless VLC) for a short probe, because it makes demux selection much more reliable.

Symptoms:

- debug output indicates probe is skipped
- playback works for some files but not others

Fix:

- Make sure your VLC install includes `cvlc.exe` (it normally lives next to `vlc.exe`).
- If you're using a portable VLC, ensure OpenBVR points at the actual folder containing both.

## 3) VLC opens but seeking/timeline is broken

This usually happens when the `.bvr` behaves like a raw stream with weak timestamps.

Fix: force a remux first

```bat
openbvr.exe -force-remux "clip.bvr"
```

Or convert-only to produce a normal file:

```bat
openbvr.exe -convert-only -export-sidecar -output-format mp4 "clip.bvr"
```

## 4) FFmpeg not found / salvage disabled

FFmpeg is only required when OpenBVR decides it should salvage/remux.

Symptoms:

- `ffmpeg not found; cannot salvage`

Fix options:

- Install FFmpeg system-wide (or use your preferred package manager), *or*
- Run `Setup.cmd` which can download a portable FFmpeg into `%LOCALAPPDATA%\OpenBVR\deps`.

You can also point to it explicitly:

```bat
openbvr.exe -ffmpeg "C:\ffmpeg\bin\ffmpeg.exe" "clip.bvr"
```

## 5) FFmpeg salvage fails

Run with debug enabled so you see each attempt and the (truncated) ffmpeg log:

```bat
openbvr.exe -debug -force-remux "clip.bvr"
```

Common causes:

- The `.bvr` is still being written (incomplete file)
- Corrupted clip
- Codec edge case / non-Annex-B framing

Try:

- Copy the clip to a local temp folder and retry (avoids file locks and partial writes)
- Use a different assumed FPS for raw streams:

```bat
openbvr.exe -debug -force-remux -assume-fps 15 "clip.bvr"
```

- Allow transcode (don’t use `-no-transcode`) if you need the maximum compatibility path.

If salvage still fails, exporting from Blue Iris is the gold standard.

## 6) No audio

Sometimes there is genuinely no audio in the clip.

If the camera has audio enabled but the salvaged output has none:

- Try a transcode path (audio can be weird in raw recordings):

```bat
openbvr.exe -debug -force-remux "clip.bvr"
```

- If you were using `-no-transcode`, remove it.

## 7) Install scripts fail

Use dry-run + trace to see what the scripts would do:

```bat
Setup.cmd -DryRun -Trace
Install.cmd -DryRun
```

If you hit a PowerShell execution policy error, use:

```bat
powershell -NoProfile -ExecutionPolicy Bypass -File .\Setup-OpenBVR.ps1 -DryRun
```

## 8) Blue Iris is installed (default association conflicts)

If Blue Iris is installed, OpenBVR tries **not** to take over the default `.bvr` handler automatically.

Use the context menu entries instead:

- Right-click `.bvr` → `Open with OpenBVR (VLC)`

If you really want OpenBVR to become the default handler anyway, re-run install with:

```bat
Install.cmd -ForceDefaultAssociation
```

## 9) Filing an issue (what to include)

Please include:

```bat
openbvr.exe -version
openbvr.exe -self-test
openbvr.exe -debug -dry-run "clip.bvr"
```

And the non-sensitive clip metadata:

- file size
- camera codec (H.264/H.265)
- whether audio is enabled
- approximate fps

Do **not** upload private footage.
