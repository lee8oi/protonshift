# Changelog

All notable changes to ProtonShift are documented here. Version numbers
follow the scheme in the README: every completed task bumps the patch;
meaningful milestones bump the minor and get a git tag + release.

## v1.1.0 (2026-12-10)

- Windows platform support verified end-to-end on Windows 11:
  installer (`update` subcommand) with SHA-512 verification, browser auth
  with Credential Manager session persistence, push/pull/list passthrough,
  conflict strategies, manifest fast-path (cold, warm, --deep), and the
  full unit test suite (21/21)
- Helper tests made platform-portable (runtime.GOOS branching) — the suite
  now runs green on both Linux and Windows
- MIT LICENSE file added (README previously declared MIT without the file)
- README: exit-code caveat on partially failed pushes documented; platform
  support statement corrected (Linux + Windows tested, macOS untested)

## v1.0.3

- `--manifest` flag and `PROTONSHIFT_MANIFEST` environment variable for
  push manifest path override — enables test isolation and per-workflow
  manifests

## v1.0.2

- Scan progress indicator (terminal inline counter, plain lines when
  redirected)
- Manifest save confirmation line ("Manifest updated: N entries")
- mtime/size hashing gate before hashing files; `--deep` flag for paranoid
  full re-hash verification

## v1.0.1

- CLI auto-install: interactive download offer when the proton-drive
  binary is missing; `update` subcommand with SHA-512 stream verification
  and atomic install
- Code audit fixes: pull flags-after-paths hang, auth scan race,
  mergePatterns aliasing
- Push manifest fast-path (skip unchanged files without remote calls)
- `--version` flag
