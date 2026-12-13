# Changelog

All notable changes to ProtonShift are documented here. Version numbers
follow the scheme in the README: every completed task bumps the patch;
meaningful milestones bump the minor and get a git tag + release.

## v1.1.7

- Single-file pushes now participate fully in the push manifest: an
  unchanged file is skipped (size+mtime fast path, hash comparison
  otherwise, `--deep` forces re-hash exactly like directory pushes)
  and successful uploads are recorded — repeat pushes of the same
  file perform zero uploads, and a file pushed alone is skipped when
  its parent directory is pushed (and vice versa)
- Unhashable single-file input (broken symlink) warns and skips like
  the directory walk path

## v1.1.6

- Warning printed when proton-drive resolution falls through to an
  unmanaged PATH copy (points at ~/.protonshift/bin and suggests
  'protonshift update'); managed and explicit-path resolutions stay
  silent

## v1.1.5

- `push` now exits nonzero when any upload batch failed (previously
  exited 0; the summary counts told the truth but scripts watching the
  exit code did not). Failed files still skip the manifest and retry
  on the next push
- README: prominent callout that `push ~/code /my-files/` uploads the
  source's *contents*, not the folder itself (v1.1.4, docs-only)

## v1.1.3

- Extra positional arguments on push/pull/list are now rejected with a
  clear error naming the arguments instead of being silently ignored
- Passing the same source path twice on push (likely intending
  multiple sources) prints a loud warning that only the first is
  processed

## v1.1.2

- Failed session checks now print the underlying reason (exit status
  and captured proton-drive output) instead of failing silently
- Login-required messages are detected even when the CLI exits 0
  (upstream quirk observed on some 0.9.0 builds)
- Fixed data race in auth URL detection (the auth URL could open twice
  in the browser)

## v1.1.1

- Fixed temp-file leak on failed `update` runs (checksum mismatch or
  interrupted downloads no longer leave a `.proton-drive-*` file in
  ~/.protonshift/bin)
- Removed dead `pushSubdirectory` code path
- `--version` now only prints when it is the sole argument; embedded
  occurrences fall through to normal subcommand parsing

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
