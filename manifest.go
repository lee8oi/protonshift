// manifest.go
package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

// manifestEntry records the state of one successfully pushed file.
// RelativePath is relative to the resolved push source root, so
// renaming the source root invalidates entries gracefully (cold
// re-inspection) rather than mis-skipping. AbsolutePath is stored
// for informational/debug purposes only.
type manifestEntry struct {
	RelativePath string `json:"rel"`
	Size         int64  `json:"size"`
	SHA256       string `json:"sha256"`
	ModTime      int64  `json:"mtime"` // Unix nanoseconds at push time
}

// pushManifest maps resolved-source-root -> relative path -> entry.
// Keying by root means the same tree pushed under a renamed root
// starts cold (full inspection), never silently mis-skips.
type pushManifest map[string]map[string]manifestEntry

// manifestPath returns the manifest file path: --manifest flag if
// set, else the PROTONSHIFT_MANIFEST environment variable, else the
// default ~/.protonshift/manifest.json. The override exists so
// testing can use a throwaway manifest and never read or clobber a
// real one.
func manifestPath() (string, error) {
	if manifestOverride != "" {
		return manifestOverride, nil
	}
	if env := os.Getenv("PROTONSHIFT_MANIFEST"); env != "" {
		return env, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("cannot determine home directory: %w", err)
	}
	return filepath.Join(home, ".protonshift", "manifest.json"), nil
}

// manifestOverride holds the --manifest flag value. It is set once
// in run() before any manifest I/O and read via manifestPath().
var manifestOverride string

// loadPushManifest reads the manifest from disk. Returns an empty
// manifest if the file is absent or unparsable (with a warning for
// unparsable — corrupted manifests degrade to cold-start, never
// block a push).
func loadPushManifest() (pushManifest, error) {
	path, err := manifestPath()
	if err != nil {
		return pushManifest{}, nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return pushManifest{}, nil
		}
		return pushManifest{}, nil
	}

	var m pushManifest
	if err := json.Unmarshal(data, &m); err != nil {
		// Corrupt manifest: warn, start cold. Never fail the push.
		fmt.Fprintf(os.Stderr, "Warning: manifest unreadable (%v); doing full inspection\n", err)
		return pushManifest{}, nil
	}
	return m, nil
}

// savePushManifest writes the manifest to disk atomically
// (temp file + rename in the same directory).
func savePushManifest(m pushManifest) error {
	path, err := manifestPath()
	if err != nil {
		return err
	}

	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("cannot create manifest directory: %w", err)
	}

	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return fmt.Errorf("cannot serialize manifest: %w", err)
	}

	tmp, err := os.CreateTemp(filepath.Dir(path), ".manifest-*")
	if err != nil {
		return fmt.Errorf("cannot create manifest temp file: %w", err)
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName) // no-op after successful rename

	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return fmt.Errorf("cannot write manifest: %w", err)
	}
	tmp.Close()

	if err := os.Rename(tmpName, path); err != nil {
		return fmt.Errorf("cannot install manifest: %w", err)
	}
	return nil
}

// hashFile computes the SHA-256 of a file, streaming to bound memory.
func hashFile(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()

	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// unchangedByManifest reports whether the file at absPath (whose
// state is size/mtime as given) matches the manifest entry recorded
// for root/relPath after a prior successful push. Size is checked
// before hashing; a manifest entry for the path must exist.
func (m pushManifest) unchanged(root, relPath string, size int64) (bool, error) {
	entries, ok := m[root]
	if !ok {
		return false, nil
	}
	entry, ok := entries[relPath]
	if !ok {
		return false, nil
	}
	if entry.Size != size {
		return false, nil
	}

	actual, err := hashFile(filepath.Join(root, relPath))
	if err != nil {
		return false, err
	}
	return actual == entry.SHA256, nil
}

// recordSuccess stores the state of one uploaded (or confirmed)
// file into the manifest under the given root.
func (m pushManifest) recordSuccess(root, relPath string, size, mtime int64, sha string) {
	if m[root] == nil {
		m[root] = make(map[string]manifestEntry)
	}
	m[root][relPath] = manifestEntry{
		RelativePath: relPath,
		Size:         size,
		SHA256:       sha,
		ModTime:      mtime,
	}
}

// manifestFilter walks a local source tree, partitions files into
// (changed, unchanged), and returns a reusable per-root work set.
// Excluded names honor the caller's already-loaded patterns at every
// level. Only "changed" files are later handed to proton-drive;
// "unchanged" files match the manifest from the last successful push
// and are skipped entirely.
//
// The bool return indicates whether ANY file was inspected (i.e. the
// root is known to the manifest at all).
type pushWork struct {
	Changed   []changedFile // files proton-drive must see
	Unchanged int           // count of files skipped by manifest
	Total     int           // all non-excluded files seen
	Root      string        // resolved absolute source root
}

type changedFile struct {
	Abs     string // absolute local path
	Rel     string // path relative to root (slash-separated)
	Size    int64
	ModTime int64  // Unix nanoseconds
	SHA     string // computed lazily by manifestFilter; always set here
}

// scanProgress renders the local scan/hash phase visibly. On an
// interactive terminal it rewrites one line in place with the
// running counts; when stdout is redirected (scripts, logs) it
// prints a plain line every progressEvery files instead, so logs
// don't fill with control characters.
type scanProgress struct {
	terminal     bool
	scanned      int
	unchanged    int
	changed      int
	lastShown    int
	linesPrinted int
}

const progressEvery = 500 // files between non-terminal progress lines

func newScanProgress() *scanProgress {
	return &scanProgress{terminal: stdoutIsTerminal()}
}

// begin prints the initial status line.
func (p *scanProgress) begin() {
	fmt.Print("Scanning local files")
	if !p.terminal {
		fmt.Println("...")
		return
	}
	fmt.Println("...")
}

func (p *scanProgress) file(seen bool) { // seen = counted as unchanged
	p.scanned++
	if seen {
		p.unchanged++
	} else {
		p.changed++
	}
	p.maybeUpdate()
}

func (p *scanProgress) maybeUpdate() {
	const minDelta = 100
	if p.scanned-p.lastShown < minDelta {
		return
	}
	p.lastShown = p.scanned
	if p.terminal {
		fmt.Printf("\r  %d scanned: %d unchanged, %d new/changed...",
			p.scanned, p.unchanged, p.changed)
	} else if p.scanned%progressEvery == 0 {
		fmt.Printf("  %d scanned: %d unchanged, %d new/changed\n",
			p.scanned, p.unchanged, p.changed)
		p.linesPrinted++
	}
}

// done erases the inline progress line (terminal) or prints a final
// non-terminal status (redirected), leaving the summary line the
// caller prints next on a clean slate.
func (p *scanProgress) done() {
	if p.terminal {
		fmt.Printf("\r\033[K") // clear the progress line
		return
	}
	if p.linesPrinted > 0 {
		fmt.Printf("  scan complete: %d files\n", p.scanned)
	}
}

// manifestFilter scans the source tree applying exclusions and the
// manifest. Files that hash-match their manifest entry are counted
// unchanged; everything else is returned as Changed with its hash
// precomputed (so recordSuccess needs no re-read).
func manifestFilter(cfg *RuntimeConfig, root string, patterns []excludePattern) (*pushWork, error) {
	m, err := loadPushManifest()
	if err != nil {
		return nil, err
	}

	progress := newScanProgress()
	progress.begin()

	work := &pushWork{Root: root}

	var walk func(absDir, relDir string) error
	walk = func(absDir, relDir string) error {
		entries, err := os.ReadDir(absDir)
		if err != nil {
			return fmt.Errorf("failed to read directory %s: %w", absDir, err)
		}

		for _, entry := range entries {
			name := entry.Name()
			abs := filepath.Join(absDir, name)
			rel := name
			if relDir != "" {
				rel = relDir + "/" + name
			}

			if entry.IsDir() {
				if isExcluded(name, true, patterns) {
					if cfg.Verbose {
						fmt.Printf("  [excluded] %s/\n", rel)
					}
					continue
				}
				subRel := name
				if relDir != "" {
					subRel = relDir + "/" + name
				}
				if err := walk(abs, subRel); err != nil {
					fmt.Fprintf(os.Stderr, "  Warning: %v\n", err)
				}
				continue
			}

			if isExcluded(name, false, patterns) {
				if cfg.Verbose {
					fmt.Printf("  [excluded] %s\n", rel)
				}
				continue
			}

			info, err := entry.Info()
			if err != nil {
				fmt.Fprintf(os.Stderr, "  Warning: cannot stat %s: %v\n", abs, err)
				continue
			}

			work.Total++

			mtime := info.ModTime().UnixNano()

			// Fast path: manifest entry matches size AND mtime ->
			// consider unchanged without reading file content.
			// Skipped entirely under --deep (paranoid full hash).
			old, known := m[root][rel]
			if known && !cfg.Deep && old.Size == info.Size() && old.ModTime == mtime {
				work.Unchanged++
				progress.file(true)
				if cfg.Verbose {
					fmt.Printf("  [unchanged] %s\n", rel)
				}
				continue
			}

			// Slow path: new file, changed size/mtime, cold start, or
			// --deep. If a manifest entry exists, a hash match still
			// means unchanged (protects against lying mtimes only in
			// the reverse direction: content same, timestamps moved).
			sha, err := hashFile(abs)
			if err != nil {
				fmt.Fprintf(os.Stderr, "  Warning: cannot hash %s: %v\n", abs, err)
				continue
			}
			if known && old.Size == info.Size() && sha == old.SHA256 {
				work.Unchanged++
				progress.file(true)
				if cfg.Verbose {
					fmt.Printf("  [unchanged] %s\n", rel)
				}
				continue
			}

			progress.file(false)
			work.Changed = append(work.Changed, changedFile{
				Abs:     abs,
				Rel:     rel,
				Size:    info.Size(),
				ModTime: mtime,
				SHA:     sha,
			})
		}
		return nil
	}

	if err := walk(root, ""); err != nil {
		return nil, err
	}
	progress.done()
	return work, nil
}
