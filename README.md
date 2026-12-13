# ProtonShift

> **ProtonShift is an unofficial community tool and is not affiliated with or endorsed by Proton AG.**

A lightweight Go wrapper around the Proton Drive CLI that handles browser-based authentication and bidirectional file transfers with EMFILE-safe sequential processing and intra-directory batch uploads.

## Overview

ProtonShift wraps the `proton-drive` CLI binary, intercepting its OAuth authentication URL and opening it in your browser of choice, then managing file uploads and downloads with sequential directory processing and batched file uploads to avoid EMFILE (too many open files) errors on platforms with low handle limits.

Built with Go standard library only — no external dependencies.

## Features

- Browser-based auth interception — captures the auth URL from `proton-drive auth login` and opens it in a specified or system-default browser
- Session reuse — skips auth if a valid session is already stored in the OS credential manager. Failed session checks print the underlying reason (exit status and proton-drive output); login-required messages are detected even when the CLI exits 0
- Bidirectional transfers — push (upload) and pull (download) via simple subcommands
- EMFILE-safe processing — directories are processed one subdirectory at a time, each as a fresh process, preserving clean file handle state
- Intra-directory batching — large directories are automatically split into batches of 250 files per process, preventing file handle exhaustion within a single directory
- Recursive subdirectory walking — nested directories are discovered and uploaded as their own remote destinations
- File and directory exclusion — skip unwanted files via `--exclude` flag or `.psignore` file
- Dual conflict strategy support — separate directory and file conflict handling passed through to the CLI
- JSON config profiles — save recurring transfer configurations for repeated use
- Top-level config defaults — share binary path, conflict strategies, and browser across all profiles
- Cross-platform — works on Linux and Windows (both tested); macOS should build but is untested

## Installation

### Prerequisites

- Go 1.21 or later
- The `proton-drive` CLI binary — install it automatically with `protonshift update`, or download it manually from proton.me/drive/download

### Build from source

    git clone https://github.com/lee8oi/protonshift.git
    cd protonshift
    go build -o protonshift

(On Windows, use `go build -o protonshift.exe`.)

### Make proton-drive available

    protonshift update

This downloads the latest Proton Drive CLI from Proton's official release page into `~/.protonshift/bin/proton-drive` (named `proton-drive.exe` on Windows), verifying the published SHA-512 checksum before installing. ProtonShift finds binaries in this order:

1. `--binary` flag or `binary` config setting (used as-is)
2. The managed copy in `~/.protonshift/bin`
3. Your PATH

If resolution reaches step 3, ProtonShift prints a warning — a PATH copy may be stale or untrusted compared to the managed one. Run `protonshift update` to (re)install the managed copy.

If `proton-drive` is missing when you run `push`/`pull`/`list`, ProtonShift offers to download it for you (answer the prompt, or run `protonshift update` separately).

Other options:

    protonshift update --musl    # musl build (Alpine, some containers)

On Linux x64 without AVX2 support, use the musl build if the default one crashes at startup.

## Usage

    protonshift push <local> <remote> [flags]
    protonshift pull <remote> <local> [flags]
    protonshift list <path> [flags]
    protonshift update [--musl]

Check your version with `protonshift --version`.

Flags can appear anywhere in the command line — before, after, or interspersed with positional arguments.

### Examples

Upload a directory:

    protonshift push ~/DCIM /my-files

**Important: the folder name is not preserved.** `push ~/code /my-files/`
uploads the *contents* of `~/code` to the remote root — `/my-files`
will contain code's children directly, and no `code` folder is created
remotely. To keep the folder itself, append its name to the remote
path:

    protonshift push ~/code /my-files/code

Upload a single file:

    protonshift push ~/Documents/report.pdf /my-files/docs

Download from Proton Drive:

    protonshift pull /my-files/docs ~/Downloads

    Note: If the local destination already exists, the remote folder
    will be downloaded inside it. To merge into an existing folder,
    specify the parent directory as the destination.

List remote contents:

    protonshift list /my-files

Use a saved profile:

    protonshift push --profile dcim
    protonshift pull --profile dcim

Use profile with a flag override:

    protonshift push --profile dcim --verbose

Use the default profile (no args needed):

    protonshift push

Exclude files during upload:

    protonshift push ~/Projects /my-files --exclude "*.tmp,*.log,node_modules/"

Overwrite existing files on Proton Drive:

    protonshift push ~/Projects /my-files --file-conflict replace

### Flags

    --browser <path>        Browser executable to open auth URL
    --dir-conflict <str>    Folder conflict strategy (default: merge):
                             merge, rename, replace, skip
    --file-conflict <str>   File conflict strategy (default: skip):
                             create-new-revision, rename, replace, skip
    --binary <path>         Path to proton-drive executable
                            (default: proton-drive, assumes PATH)
    --profile <name>        Use a named profile from config file
    --config <path>         Path to config file (default: searched)
    --exclude <patterns>    Comma-separated glob patterns to skip
                            (e.g. "*.tmp,thumbnails/,*.cache")
    --manifest <path>       Path to push manifest
                            (default: $PROTONSHIFT_MANIFEST or
                             ~/.protonshift/manifest.json)
    --verbose               Show raw proton-drive CLI output
    --deep                 Hash all files even if manifest matches
                            (paranoid full verification)

### Incremental re-pushes

Push remembers what it has uploaded in `~/.protonshift/manifest.json` (keyed by source folder, per file: path, size, modification time, SHA-256). On re-push, files whose size and mtime match the manifest are skipped without being opened or sent to Proton Drive at all — large folders re-push in seconds. Only new or modified files are uploaded. Because timestamps can lie (files copied without preserving mtime, tools that rewrite metadata), you can force full verification of every file with `--deep`, which re-hashes everything and compares against the manifest before uploading only true changes. Deleting the manifest resets the baseline (next push is a full scan).

Things worth knowing:

- The manifest location can be overridden with the `--manifest <path>` flag or the `PROTONSHIFT_MANIFEST` environment variable — useful for keeping a real manifest and a test manifest separate, so test runs never read or overwrite your actual manifest.

- The manifest is keyed by the local source folder. Renaming or moving the source folder results in one full re-inspection on the next push, after which the new path is tracked normally. This never causes missed uploads — only a slower first push.
- The manifest tracks local files, not remote state. If you delete a file from Proton Drive (e.g. via the web app) and its identical local twin still matches the manifest, push will skip it — `--deep` cannot help here, since a hash match also means "already pushed." Modify the file locally (touching it suffices if content changes follow) or delete `manifest.json` to reset.
- Only successful batches are recorded. Files in a failed batch are retried on the next push automatically.
- The first push into a folder that already exists on the remote is slower than later pushes (every directory is inspected remotely, even though identical files transfer no data) — but it seeds the manifest so subsequent pushes hit the fast path.

### Conflict strategies

ProtonShift passes conflict strategies directly to the proton-drive CLI. Files with identical content are always skipped regardless of strategy.

**File conflict (`--file-conflict`):**

| Strategy               | Behavior                                             |
|------------------------|------------------------------------------------------|
| `skip`                 | Skip conflicting files (default)                     |
| `replace`              | Trash the remote file and upload the local copy      |
| `create-new-revision` | Create a new revision of the existing file            |
| `rename`               | Add a unique suffix to the name                       |

**Folder conflict (`--dir-conflict`):**

| Strategy   | Behavior                                             |
|------------|------------------------------------------------------|
| `merge`    | Merge folder contents (default)                      |
| `replace`  | Trash the remote folder and upload the local copy    |
| `skip`     | Skip conflicting folders                               |
| `rename`   | Add a unique suffix to the name                       |

These strategies apply to `push` (upload). For `pull` (download), the valid values differ — proton-drive's download command supports:

| Flag            | Values                                        |
|-----------------|-----------------------------------------------|
| `--file-conflict` | `skip`, `remove`, `rename`                    |
| `--dir-conflict`  | `merge`, `remove`, `rename`, `skip`           |

`remove` deletes the local copy and replaces it with the remote one; `replace`/`create-new-revision` are upload-only and have no effect on pulls.

## Configuration

ProtonShift looks for a JSON config file in the following locations (first match wins):

1. Path specified via `--config` flag
2. `./protonshift.json` in the current directory
3. `~/.protonshift/config.json` in the user home directory

### Config file format

    {
        "defaults": {
            "binary": "./proton-drive",
            "dir_conflict": "merge",
            "file_conflict": "skip",
            "browser": "/usr/bin/firefox"
        },
        "profiles": {
            "dcim": {
                "local": "~/DCIM",
                "remote": "/my-files"
            },
            "projects": {
                "local": "~/Projects",
                "remote": "/my-files/projects-backup",
                "file_conflict": "replace",
                "exclude": "*.tmp,*.log,node_modules/"
            }
        },
        "default_profile": "dcim"
    }

### Resolution priority

Configuration values are resolved in the following order (highest priority first):

1. Command-line flags
2. Named profile values
3. Config file `defaults` section
4. Built-in defaults (`dir_conflict=merge`, `file_conflict=skip`, `binary=proton-drive`)

### Config fields

| Field           | Profile key     | Description                              |
|-----------------|-----------------|------------------------------------------|
| local           | local           | Local path (push: source, pull: dest)   |
| remote          | remote          | Remote path (push: dest, pull: source)  |
| dir_conflict    | dir_conflict    | Folder conflict strategy                 |
| file_conflict   | file_conflict   | File conflict strategy                   |
| browser         | browser         | Browser executable path for auth         |
| binary          | binary          | Path to proton-drive CLI executable      |
| exclude         | exclude         | Comma-separated glob patterns to skip     |
| verbose         | verbose         | Show raw CLI output (true/false)         |

The `defaults` section accepts all the same fields except `local` and `remote`. Profiles inherit from `defaults` and can override any field.

## File exclusion

ProtonShift supports two methods for excluding files and directories during push operations. Both can be used independently or combined — patterns from all sources are merged.

### Method 1: `--exclude` flag

Pass comma-separated glob patterns on the command line:

    protonshift push ~/Projects /my-files --exclude "*.tmp,*.log,node_modules/"

### Method 2: `.psignore` file

Place a `.psignore` file in the root of your source directory. Patterns apply recursively to all subdirectories:

    # .psignore
    *.tmp
    *.log
    node_modules/
    .DS_Store
    Thumbs.db

### Method 3: Config profile

Set the `exclude` field in a saved profile:

    {
        "profiles": {
            "projects": {
                "local": "~/Projects",
                "remote": "/my-files/projects-backup",
                "exclude": "*.tmp,*.log,node_modules/"
            }
        }
    }

### Pattern syntax

Patterns use standard glob matching (Go `filepath.Match`):

| Pattern         | Matches                                    |
|-----------------|--------------------------------------------|
| `*.tmp`         | Any file ending in `.tmp`                  |
| `thumbnails/`   | Directory named `thumbnails` only          |
| `thumbnails`    | File or directory named `thumbnails`       |
| `debug_*`       | Anything starting with `debug_`            |
| `#` comment     | Lines starting with `#` are ignored       |
| (empty line)    | Skipped                                    |

Trailing slashes (`thumbnails/`) restrict the pattern to directories only. Without a trailing slash, the pattern matches both files and directories with that name.

### Combining sources

All three sources are merged into a single pattern list:

1. `.psignore` file (from source root)
2. `exclude` field from config profile or defaults
3. `--exclude` flag from command line

There is no precedence between sources — any match from any source excludes the file or directory.

Use `--verbose` to see excluded items in the output:

    [excluded] node_modules/
    [excluded] debug.log

## How EMFILE protection works

On some platforms, uploading directories with many files can exhaust available file handles (EMFILE error). This typically occurs when a single `proton-drive` process attempts to open hundreds or thousands of files simultaneously. Historically most common on Windows, but possible anywhere with low per-process handle limits. ProtonShift prevents this with a two-layer approach:

### Layer 1: Sequential directory processing

1. Enumerate subdirectories in the source path
2. For each subdirectory, process its contents as a separate operation
3. Nested subdirectories are discovered recursively and uploaded as their own remote destinations
4. After subdirectories, upload loose files in the root directory
5. If a subdirectory fails, the error is logged and processing continues to the next

### Layer 2: Intra-directory batch uploads

Within each directory, if the file count exceeds the batch size (default: 250), files are split into batches:

1. Enumerate all files in the directory
2. Split into batches of 250 files
3. Pass individual file paths to each `proton-drive filesystem upload` command
4. Each batch runs as a fresh process, releasing all file handles before the next batch starts
5. Failed batches are logged; processing continues to the next batch

**Note on exit codes:** if some batches fail, `protonshift push` exits
nonzero. The end-of-run summary prints the failed count, and failed
batches are not recorded in the manifest, so they are retried on the
next push. Partially successful pushes still record everything that
succeeded.

Example output for a 2,382-file directory:

    Uploading directory: Camera
      Found 2382 files in ~/DCIM/Camera
      2382 files — splitting into 10 batches of 250
      Batch 1/10 (250 files)...
      Batch 2/10 (250 files)...
      ...
      Batch 10/10 (232 files)...
    Done: Camera

### Tuning batch size

The batch size is defined as a constant in `upload.go`:

    const batchSize = 250

If EMFILE errors persist on your system, decrease this value. Typical safe ranges:

- 250 — works for most systems
- 100 — conservative, suitable for systems with lower handle limits
- 50 — very conservative, use if 100 still triggers EMFILE

## Development

Tests use only the Go standard library and never touch Proton Drive or the real manifest (`~/.protonshift/manifest.json`); each test runs against a temporary manifest via the same override mechanism as `--manifest`:

    go test ./...

## Project structure

    protonshift/
    ├── main.go                  # Entry point, subcommand dispatch, flag parsing
    ├── config.go                # Config file loading, profile resolution, defaults merging
    ├── auth.go                  # Session check, auth URL interception, browser launch
    ├── upload.go                # Push/pull/list operations, sequential + batched processing
    ├── exclude.go               # File exclusion patterns, .psignore loading, glob matching
    ├── manifest.go              # Push manifest tracking, incremental re-push logic
    ├── binary.go                # proton-drive binary discovery, missing-binary prompt
    ├── update.go                # CLI download, checksum verification, install
    ├── helpers.go               # Shared exec/output utilities
    ├── version.go               # Version constant (--version)
    ├── go.mod                   # Module definition
    ├── protonshift.json.example # Example config file
    ├── *_test.go                # Unit tests (stdlib-only, no Drive access)

## Acknowledgment

- Proton AG for the Proton Drive CLI and their broader open-source ecosystem

## License

MIT