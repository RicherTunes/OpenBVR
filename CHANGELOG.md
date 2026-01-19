# Changelog

All notable changes to this project will be documented in this file.

This project aims to follow **Keep a Changelog** and **Semantic Versioning**.

## Unreleased

- (Add your changes here)

## v0.1.0

- Initial public release.
- Smart `.bvr` playback pipeline:
  - header sniffing (container vs Annex-B)
  - optional headless `cvlc.exe` probe to pick a demuxer
  - FFmpeg salvage to MP4/MKV (remux first; optional transcode)
- Per-user Windows install scripts with context menu entries.
