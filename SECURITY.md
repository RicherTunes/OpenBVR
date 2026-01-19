# Security Policy

OpenBVR is a small tool, but it does a few things that matter from a security perspective:

- It can **download third-party binaries** (VLC/FFmpeg) when you run `Setup.cmd`.
- It launches external programs (`vlc.exe`, `ffmpeg.exe`) based on discovery/config.

We take vulnerabilities seriously.

## Reporting a vulnerability

Please **do not** open a public GitHub issue for security reports.

Instead, use one of these options:

1) GitHub Security Advisories (preferred):
   - Go to the repo → **Security** tab → **Report a vulnerability**

2) Email the maintainers:
   - If the repo has an email listed in the GitHub profile / README, use that.

Include:

- A clear description of the issue
- Steps to reproduce (proof-of-concept is great)
- Expected vs actual behavior
- Affected versions
- Any mitigation you've found

## Supported versions

Security fixes are made for the latest released version. If you can reproduce on `main`, that’s even better.

## Responsible disclosure

We’ll coordinate a fix + release before public disclosure when possible.
