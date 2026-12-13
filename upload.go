// upload.go
package main

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
)

// batchSize controls how many files are passed to a single
// proton-drive upload/download command. Keeping this bounded prevents
// EMFILE errors when a single directory contains thousands of files.
const batchSize = 250

// doPush handles the "push" subcommand — uploading files from
// a local source to Proton Drive.
func doPush(cfg *RuntimeConfig) error {
	info, err := os.Stat(cfg.Local)
	if err != nil {
		// A broken symlink stats as nonexistent; the walk path warns
		// and skips such files, so do the same here instead of a
		// hard error on a single-file push.
		if li, lerr := os.Lstat(cfg.Local); lerr == nil && li.Mode()&os.ModeSymlink != 0 {
			fmt.Fprintf(os.Stderr, "Warning: cannot hash %s: broken symlink — skipping\n", cfg.Local)
			return nil
		}
		return fmt.Errorf("cannot access source: %w", err)
	}

	if info.IsDir() {
		return pushDirectory(cfg)
	}
	return pushFile(cfg, info)
}

// singleFileAction classifies what a single-file push must do after
// consulting the manifest.
type singleFileAction int

const (
	singleHashNeeded singleFileAction = iota // hash, then re-compare
	singleSkipFast                           // size+mtime match, no hash
)

// consultManifestForFile applies the same skip logic the directory
// walk uses (manifestFilter) to one file: a size+mtime match skips
// without hashing unless --deep is set, in which case the caller
// must hash and compare content. The slow-path hash comparison
// itself lives in pushFile (it needs the freshly computed digest).
func consultManifestForFile(m pushManifest, root, rel string, size, mtime int64, deep bool) (action singleFileAction, old manifestEntry, known bool) {
	old, known = m[root][rel]
	if known && !deep && old.Size == size && old.ModTime == mtime {
		return singleSkipFast, old, known
	}
	return singleHashNeeded, old, known
}

func pushFile(cfg *RuntimeConfig, info os.FileInfo) error {
	// Key derivation matches the walk path: root is the resolved
	// parent directory, rel is the base name — so a file pushed alone
	// and the same file pushed as part of its parent directory share
	// one manifest entry.
	abs, err := filepath.Abs(cfg.Local)
	if err != nil {
		return fmt.Errorf("cannot resolve source path: %w", err)
	}
	root := filepath.Dir(abs)
	rel := filepath.Base(abs)
	mtime := info.ModTime().UnixNano()

	m, err := loadPushManifest()
	if err != nil {
		return err
	}

	action, old, known := consultManifestForFile(m, root, rel, info.Size(), mtime, cfg.Deep)
	if action == singleSkipFast {
		fmt.Printf("%s: unchanged skipped (matches manifest)\n", cfg.Local)
		return nil
	}

	// Slow path: new file, changed size/mtime, cold start, or --deep.
	// A hash match still means unchanged (lying mtimes only cost a
	// hash, never a miss), mirroring the walk path.
	sha, err := hashFile(abs)
	if err != nil {
		// Unhashable input (e.g. a broken symlink): warn and skip,
		// exactly like the walk path — never crash, never record.
		fmt.Fprintf(os.Stderr, "Warning: cannot hash %s: %v — skipping\n", cfg.Local, err)
		return nil
	}
	if known && old.Size == info.Size() && sha == old.SHA256 {
		fmt.Printf("%s: unchanged skipped (hash matches manifest)\n", cfg.Local)
		return nil
	}

	fmt.Printf("Uploading: %s → %s\n", cfg.Local, cfg.Remote)

	args := []string{
		"filesystem", "upload",
		"-d", cfg.DirConflict,
		"-f", cfg.FileConflict,
		cfg.Local, cfg.Remote,
	}

	if err := runProtonDrive(cfg, args); err != nil {
		// Failed uploads record nothing — the file is retried on the
		// next push, matching the directory-push rule.
		return err
	}

	m.recordSuccess(root, rel, info.Size(), mtime, sha)
	if err := savePushManifest(m); err != nil {
		fmt.Fprintf(os.Stderr, "Warning: could not save manifest: %v\n", err)
	} else {
		fmt.Printf("Manifest updated: 1 entry (%s)\n", rel)
	}
	return nil
}

// pushDirectory uploads a directory to Proton Drive.
//
// With the local manifest (manifest.go), the flow is:
//  1. Walk the source once, applying exclusions, hashing files, and
//     partitioning them into changed vs manifest-unchanged.
//  2. Unchanged files (already pushed before, byte-identical since)
//     are never handed to proton-drive at all.
//  3. Remaining files are grouped by directory and uploaded in
//     batches (batchSize), creating each remote folder first.
//  4. Files in batches that exit 0 are recorded in the manifest;
//     failed batches leave their entries unrecorded so the next
//     push re-inspects (and uploads) them.
func pushDirectory(cfg *RuntimeConfig) error {
	baseLocal := cfg.Local
	baseRemote := cfg.Remote

	root, err := filepath.Abs(baseLocal)
	if err != nil {
		return fmt.Errorf("cannot resolve source path: %w", err)
	}

	fmt.Printf("=== Pushing %s → %s ===\n", baseLocal, baseRemote)

	// Load exclusion patterns: .psignore from source root + --exclude flag
	ignorePatterns, err := loadIgnoreFile(baseLocal)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Warning: could not read .psignore: %v\n", err)
	}
	flagPatterns := parseExcludeFlag(cfg.Exclude)
	patterns := mergePatterns(flagPatterns, ignorePatterns)

	work, err := manifestFilter(cfg, root, patterns)
	if err != nil {
		return err
	}

	fmt.Printf("Scanned %d files: %d unchanged (skipped), %d to upload\n",
		work.Total, work.Unchanged, len(work.Changed))

	if len(work.Changed) == 0 {
		fmt.Println("Nothing to upload — remote is already up to date.")
		return nil
	}

	// Create the base remote folder before processing changed files.
	if err := createRemoteFolder(cfg, baseRemote); err != nil {
		return fmt.Errorf("failed to create base remote folder %s: %w", baseRemote, err)
	}

	// Group changed files by their directory so each directory's
	// files go to that directory's remote counterpart.
	type dirGroup struct {
		rel   string // "" for root, else slash-separated relative dir
		abs   string
		file  int // index into work.Changed
		depth int // number of path segments, for parent-first ordering
	}
	groupsMap := map[string][]int{} // rel dir -> changed indexes
	for i, cf := range work.Changed {
		relDir := filepath.ToSlash(filepath.Dir(cf.Rel))
		if relDir == "." {
			relDir = ""
		}
		groupsMap[relDir] = append(groupsMap[relDir], i)
	}

	// Order groups parents-before-children by path depth so remote
	// folders exist before their contents are addressed.
	rels := make([]string, 0, len(groupsMap))
	for rel := range groupsMap {
		rels = append(rels, rel)
	}
	sort.Slice(rels, func(a, b int) bool {
		return strings.Count(rels[a], "/") < strings.Count(rels[b], "/") ||
			(strings.Count(rels[a], "/") == strings.Count(rels[b], "/") && rels[a] < rels[b])
	})

	uploaded := []int{} // changed indexes confirmed by exit-0 batches
	failedBatches := 0

	for _, relDir := range rels {
		indexes := groupsMap[relDir]
		remoteDir := baseRemote
		if relDir != "" {
			remoteDir = fmt.Sprintf("%s/%s", baseRemote, relDir)
		}

		fmt.Printf("\nUploading directory: %s (%d files)\n",
			func() string {
				if relDir == "" {
					return "."
				}
				return relDir
			}(),
			len(indexes))

		if relDir != "" {
			// Create the full ancestor chain for this directory. Groups
			// with files may sit below intermediate directories that
			// have no changed files of their own; those still need to
			// exist remotely before contents can be uploaded. Duplicate
			// create-folder calls for existing levels are ignored by
			// createRemoteFolder (merge semantics).
			segs := strings.Split(relDir, "/")
			for i := 1; i <= len(segs); i++ {
				ancestorRel := strings.Join(segs[:i], "/")
				ancestorRemote := fmt.Sprintf("%s/%s", baseRemote, ancestorRel)
				if err := createRemoteFolder(cfg, ancestorRemote); err != nil {
					fmt.Fprintf(os.Stderr, "  Warning: could not ensure remote folder %s: %v\n", ancestorRemote, err)
				}
			}
		}

		// Batch by 250 as before, but from absolute paths.
		total := len(indexes)
		for i := 0; i < total; i += batchSize {
			end := i + batchSize
			if end > total {
				end = total
			}
			batchIdx := indexes[i:end]
			if total > batchSize {
				fmt.Printf("  Batch %d/%d (%d files)...\n", i/batchSize+1, (total+batchSize-1)/batchSize, len(batchIdx))
			}

			args := []string{
				"filesystem", "upload",
				"-d", cfg.DirConflict,
				"-f", cfg.FileConflict,
			}
			for _, idx := range batchIdx {
				args = append(args, work.Changed[idx].Abs)
			}
			args = append(args, remoteDir)

			if err := runProtonDrive(cfg, args); err != nil {
				fmt.Fprintf(os.Stderr, "  Upload failed for batch in %s (%v) — files not recorded\n", relDir, err)
				failedBatches++
			} else {
				uploaded = append(uploaded, batchIdx...)
			}
		}
	}

	// Persist manifest entries for confirmed files.
	recorded, added := 0, 0
	if len(uploaded) > 0 {
		m, err := loadPushManifest()
		if err == nil {
			for _, idx := range uploaded {
				cf := work.Changed[idx]
				if _, existed := m[work.Root][cf.Rel]; !existed {
					added++
				}
				m.recordSuccess(work.Root, cf.Rel, cf.Size, cf.ModTime, cf.SHA)
				recorded++
			}
			if err := savePushManifest(m); err != nil {
				fmt.Fprintf(os.Stderr, "Warning: could not save manifest: %v\n", err)
			} else {
				fmt.Printf("Manifest updated: %d entries (%d new, %d changed)\n",
					recorded, added, recorded-added)
			}
		}
	}

	fmt.Printf("\nPush complete. %d uploaded, %d unchanged skipped, %d failed.\n",
		recorded, work.Unchanged, len(work.Changed)-recorded)
	if failedBatches > 0 {
		return fmt.Errorf("push finished with %d failed batch(es); failed files were not recorded and will be retried on the next push", failedBatches)
	}
	return nil
}

// createRemoteFolder creates a folder on Proton Drive at the given
// remote path. It first splits the path into parent and name, then
// calls `proton-drive filesystem create-folder parentPath name`.
// If the folder already exists, the error is ignored (merge behavior).
func createRemoteFolder(cfg *RuntimeConfig, remotePath string) error {
	// Split remote path into parent and name
	idx := strings.LastIndex(remotePath, "/")
	if idx <= 0 || idx == len(remotePath)-1 {
		// Can't split root or malformed path — skip folder creation
		return nil
	}

	parent := remotePath[:idx]
	name := remotePath[idx+1:]

	args := []string{
		"filesystem", "create-folder",
		parent, name,
	}

	cmd := exec.Command(cfg.ProtonExe, args...)
	cmd.Stdout = io.Discard
	cmd.Stderr = io.Discard
	cmd.Run()

	// Ignore errors — if the folder already exists, that's fine.
	// If it genuinely can't be created, the upload will fail with
	// a more descriptive error anyway.
	return nil
}

// uploadFilesInBatches uploads a list of files from a local directory
// to a remote destination. If the file count exceeds batchSize,
// files are split into chunks and each chunk is uploaded as a
// separate proton-drive process. This prevents a single upload
// command from opening too many file handles at once (EMFILE).
func uploadFilesInBatches(cfg *RuntimeConfig, localDir string, files []string, remotePath string) error {
	total := len(files)

	if total > 0 {
		fmt.Printf("  Found %d files in %s\n", total, localDir)
	}

	if total <= batchSize {
		// Small enough to upload in one shot
		paths := make([]string, total)
		for i, f := range files {
			paths[i] = filepath.Join(localDir, f)
		}
		args := []string{
			"filesystem", "upload",
			"-d", cfg.DirConflict,
			"-f", cfg.FileConflict,
		}
		args = append(args, paths...)
		args = append(args, remotePath)

		return runProtonDrive(cfg, args)
	}

	// Split into batches
	batchCount := (total + batchSize - 1) / batchSize
	fmt.Printf("  %d files — splitting into %d batches of %d\n", total, batchCount, batchSize)

	for i := 0; i < total; i += batchSize {
		end := i + batchSize
		if end > total {
			end = total
		}

		batchNum := (i / batchSize) + 1
		fmt.Printf("  Batch %d/%d (%d files)...\n", batchNum, batchCount, end-i)

		paths := make([]string, end-i)
		for j, f := range files[i:end] {
			paths[j] = filepath.Join(localDir, f)
		}

		args := []string{
			"filesystem", "upload",
			"-d", cfg.DirConflict,
			"-f", cfg.FileConflict,
		}
		args = append(args, paths...)
		args = append(args, remotePath)

		if err := runProtonDrive(cfg, args); err != nil {
			fmt.Fprintf(os.Stderr, "  Batch %d failed (%v)\n", batchNum, err)
			// Continue to next batch rather than aborting
		}
	}

	return nil
}

// doPull handles the "pull" subcommand — downloading files from
// Proton Drive to a local destination. The proton-drive CLI manages
// its own download queue and file handle concurrency internally,
// so no batching or enumeration is needed on our side.
func doPull(cfg *RuntimeConfig) error {
	src := cfg.Remote
	dest := cfg.Local

	// Create parent directory only — let proton-drive create
	// the leaf folder to avoid nesting when the destination
	// doesn't already exist.
	parent := filepath.Dir(dest)
	if err := os.MkdirAll(parent, 0755); err != nil {
		return fmt.Errorf("failed to create parent directory: %w", err)
	}

	fmt.Printf("=== Pulling %s → %s ===\n", src, dest)

	args := []string{
		"filesystem", "download",
		"-d", cfg.DirConflict,
		"-f", cfg.FileConflict,
		src, dest,
	}

	if err := runProtonDrive(cfg, args); err != nil {
		return err
	}

	fmt.Println("Pull complete.")
	return nil
}

// doList handles the "list" subcommand — listing files and folders
// on Proton Drive at the given path.
func doList(cfg *RuntimeConfig) error {
	path := cfg.Remote

	args := []string{
		"filesystem", "list",
		path,
	}

	return runProtonDrive(cfg, args)
}

// runProtonDrive executes the proton-drive CLI with the given
// arguments. Output is streamed directly to the terminal.
func runProtonDrive(cfg *RuntimeConfig, args []string) error {
	cmd := exec.Command(cfg.ProtonExe, args...)

	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	cmd.Stdin = os.Stdin

	if cfg.Verbose {
		fmt.Printf("[DEBUG] Running: %s %v\n", cfg.ProtonExe, args)
	}

	return cmd.Run()
}
