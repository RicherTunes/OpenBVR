OpenBVR - Smart VLC launcher for Blue Iris .BVR files (with FFmpeg salvage)
=======================================================================

What this does
--------------
OpenBVR tries hard to open a .bvr file on a Windows machine that does NOT have Blue Iris.

Pipeline:
  1) Sniffs the file header to guess "container" vs raw H.264/HEVC (Annex-B).
  2) (Recommended) Probes candidate VLC demuxers using cvlc.exe (headless VLC) for ~2 seconds.
  3) If VLC can't open it directly, OpenBVR can "salvage" it via FFmpeg into a cached MP4/MKV,
     then opens the converted file in VLC.

Reality check (still true)
--------------------------
Some .bvr files are truly weird/corrupt or include Blue Iris-specific metadata.
Direct playback might fail.

FFmpeg salvage improves the odds dramatically, but if EVERYTHING fails, exporting to MP4
from Blue Iris remains the gold standard.

Quick usage (portable)
----------------------
1) Install VLC on the target PC (or run Setup.cmd in this folder).
2) Run:
     openbvr.exe "D:\BlueIris\Cam1\clip.bvr"

If your cameras are H.265/HEVC, you can bias the probe:
     openbvr.exe -prefer-h265 "clip.bvr"

If you're curious what it's doing:
     openbvr.exe -debug "clip.bvr"

If you want to ALWAYS remux to cache first (better seeking / stubborn files):
     openbvr.exe -force-remux "clip.bvr"

If you only want a converted file (no VLC launch):
     openbvr.exe -convert-only "clip.bvr"

One-step setup (recommended)
----------------------------
Run:
  Setup.cmd

This will:
  - Install OpenBVR per-user to %LOCALAPPDATA%\OpenBVR
  - (Optionally) download portable VLC + FFmpeg into %LOCALAPPDATA%\OpenBVR\deps
  - Write a config file openbvr.ini so OpenBVR knows where the tools live

Install (context menu + optional default handler)
-------------------------------------------------
Run:
  Install.cmd

This installs OpenBVR to:
  %LOCALAPPDATA%\OpenBVR\openbvr.exe

Then it:
  - adds right-click menu entries:
      "Open with OpenBVR (VLC)"
      "Open with OpenBVR (VLC, Remux)"
  - if Blue Iris is NOT installed, it may also associate .bvr files with OpenBVR (per-user)
    (if Blue Iris IS installed, OpenBVR avoids taking over by default to prevent conflicts)
    - to force it anyway, run:
        powershell -NoProfile -ExecutionPolicy Bypass -File .\\Install-OpenBVR.ps1 -ForceDefaultAssociation

Uninstall
---------
Run:
  Uninstall.cmd

Troubleshooting
---------------
- VLC not found:
    Install VLC or pass:
      openbvr.exe -vlc "C:\Program Files\VideoLAN\VLC\vlc.exe" "clip.bvr"

- FFmpeg not found (only needed when salvage is required):
    Install FFmpeg or pass:
      openbvr.exe -ffmpeg "C:\ffmpeg\bin\ffmpeg.exe" "clip.bvr"

- Probe skipped:
    If cvlc.exe isn't present, OpenBVR falls back to best-guess mode.

CLI options (high level)
------------------------
  -vlc <path>           Path to vlc.exe OR the VLC install folder
  -ffmpeg <path>        Path to ffmpeg.exe OR the FFmpeg folder
  -no-remux             Disable FFmpeg salvage
  -no-transcode         Never re-encode; only fast remux/copy attempts
  -force-remux          Always convert first, then play the converted file
  -convert-only         Convert only, print output path
  -remux-dir <path>     Cache folder (default: %LOCALAPPDATA%\OpenBVR\cache)
  -cache-keep-days <n>  Default 30; 0 disables cleanup
  -debug                Verbose logs
