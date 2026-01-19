# FAQ

## What is a `.bvr` file?

A `.bvr` file is a clip format produced by the **Blue Iris** NVR software.

In practice, some `.bvr` files are close to “normal video containers”, while others behave more like raw camera streams with extra metadata.

OpenBVR treats `.bvr` as a **best-effort** format:

- try to open it directly in VLC
- if that’s unreliable, salvage it into a standard MP4/MKV using FFmpeg

## Is this official / affiliated with Blue Iris?

No. OpenBVR is an independent helper tool.

## Can OpenBVR do full Blue Iris timeline playback?

No. This is a **clip viewer** (file-in, video-out). It does not replicate Blue Iris’s database/timeline UI.

## Will OpenBVR replace Blue Iris as the default `.bvr` app?

If Blue Iris is installed, OpenBVR tries to avoid taking over the default `.bvr` file association to prevent conflicts.

Either way, OpenBVR adds right-click menu entries like:

- `Open with OpenBVR (VLC)`
- `Open with OpenBVR (VLC, Remux)`

You can also force OpenBVR to become the default handler:

```bat
Install.cmd -ForceDefaultAssociation
```

## Why does VLC sometimes fail to open a `.bvr`?

Because the file may not be a clean, standard container. Common issues:

- weak or missing timestamps
- partial/corrupt clips
- raw streams stored with unusual framing

OpenBVR tries to compensate via probing and FFmpeg salvage.

## Does OpenBVR re-encode my video?

Only as a **last resort**.

The default salvage strategy is:

1. remux/copy to MP4
2. remux/copy to MKV
3. (optional) transcode to H.264/AAC MP4 if copying fails

You can forbid re-encoding:

```bat
openbvr.exe -no-transcode "clip.bvr"
```

## Where does it put converted files?

By default, OpenBVR caches conversions in:

- `%LOCALAPPDATA%\OpenBVR\cache`

If you want the output next to the original clip:

```bat
openbvr.exe -convert-only -export-sidecar -output-format mp4 "clip.bvr"
```

## Is it safe?

OpenBVR launches external tools (VLC/FFmpeg) and optionally downloads portable binaries via `Setup.cmd`.

If you want maximum control:

- install VLC/FFmpeg yourself through your preferred method
- disable downloads in Setup
- point OpenBVR at known paths via `openbvr.ini`

See: [Dependencies](dependencies.md)
