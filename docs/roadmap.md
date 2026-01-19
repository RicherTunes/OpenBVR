# Roadmap / next leaps

This project naturally wants three "next level" delivery options:

## 1) MSI installer (enterprise-friendly)

MSI is the best fit when you want:

- predictable per-user/per-machine installs
- clean uninstall
- Group Policy deployment
- IT-friendly packaging

Suggested approach:

- Use **WiX Toolset v4**
- Build a **per-user MSI** that installs into `%LOCALAPPDATA%\OpenBVR` by default
- Write registry keys under `HKCU\Software\Classes` for:
  - `.bvr` association (ProgID)
  - context menu entries
  - App Paths entry

Starter WiX files live in `packaging/msi/wix` (work in progress).

## 2) Code-signed single-click installer

Windows SmartScreen is far friendlier when:

- the EXE/MSI is **Authenticode-signed**
- the certificate has reputation (EV code signing helps)

Pipeline:

1. Build `openbvr.exe`
2. Sign with `signtool.exe`
3. Build MSI (or Inno Setup installer)
4. Sign the installer

This is usually automated in CI (GitHub Actions) but requires storing the signing cert securely.

## 3) Tray app (folder watcher + auto export)

A tray app is the "make it disappear into the OS" option:

- watch a folder (e.g. a share where Blue Iris writes clips)
- on new `.bvr`, auto-salvage to MP4 in a chosen output folder
- optional retention policy
- optional notifications on failures

Implementation options:

- **C# WinForms/WPF** tray app calling `openbvr.exe -convert-only` underneath (simplest, very Windows-native)
- Go tray app (needs a tray library; more moving parts)

The tray app should reuse the same conversion logic as the CLI; ideally it shells out to the CLI to keep one source of truth.
