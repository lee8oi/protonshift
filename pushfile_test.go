// pushfile_test.go — tests for single-file push manifest integration
// (todo item 20): consult decision, --deep bypass, and cross-hit key
// equality with the directory walk path.
package main

import (
	"os"
	"path/filepath"
	"testing"
)

// TestConsultManifestForFile covers the single-file skip decision:
// size+mtime match skips fast unless --deep; everything else hashes.
func TestConsultManifestForFile(t *testing.T) {
	root := mkTree(t, map[string]string{"a.txt": "hello"})
	path := filepath.Join(root, "a.txt")
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	size := info.Size()
	mtime := info.ModTime().UnixNano()

	sha, err := hashFile(path)
	if err != nil {
		t.Fatal(err)
	}

	m := pushManifest{}

	// Unknown file: must hash.
	action, _, known := consultManifestForFile(m, root, "a.txt", size, mtime, false)
	if action != singleHashNeeded || known {
		t.Errorf("unknown file: got action=%v known=%v, want hash-needed/unknown", action, known)
	}

	// Recorded file, matching size+mtime: fast skip.
	m.recordSuccess(root, "a.txt", size, mtime, sha)
	action, old, known := consultManifestForFile(m, root, "a.txt", size, mtime, false)
	if action != singleSkipFast || !known || old.SHA256 != sha {
		t.Errorf("matching entry: got action=%v known=%v, want skip-fast", action, known)
	}

	// Same entry under --deep: never fast-skips.
	action, _, _ = consultManifestForFile(m, root, "a.txt", size, mtime, true)
	if action != singleHashNeeded {
		t.Errorf("--deep: got action=%v, want hash-needed (deep bypasses fast skip)", action)
	}

	// Mtime drift (lying timestamps): no fast skip, hash needed.
	action, _, _ = consultManifestForFile(m, root, "a.txt", size, mtime+1, false)
	if action != singleHashNeeded {
		t.Errorf("mtime drift: got action=%v, want hash-needed", action)
	}

	// Size change: no fast skip.
	action, _, _ = consultManifestForFile(m, root, "a.txt", size+5, mtime, false)
	if action != singleHashNeeded {
		t.Errorf("size change: got action=%v, want hash-needed", action)
	}
}

// TestSingleFileCrossHitDirectoryKey pins the semantic guard: the key
// derivation for a lone file (parent dir + base name) must equal the
// walk path's key for the same file, so record-once means skip in both
// push styles. Uses manifestFilter on the parent directory with an
// entry recorded via the single-file key.
func TestSingleFileCrossHitDirectoryKey(t *testing.T) {
	withTestManifest(t)
	root := mkTree(t, map[string]string{"a.txt": "cross"})
	path := filepath.Join(root, "a.txt")
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	sha, err := hashFile(path)
	if err != nil {
		t.Fatal(err)
	}

	// Record exactly as pushFile would: root=parent, rel=base.
	m := pushManifest{}
	m.recordSuccess(filepath.Dir(path), filepath.Base(path), info.Size(), info.ModTime().UnixNano(), sha)
	if err := savePushManifest(m); err != nil {
		t.Fatal(err)
	}

	// Directory push of the parent must see the file as unchanged.
	work, err := manifestFilter(&RuntimeConfig{Deep: false}, root, nil)
	if err != nil {
		t.Fatal(err)
	}
	if work.Unchanged != 1 || len(work.Changed) != 0 {
		t.Fatalf("cross-hit failed: unchanged=%d changed=%d, want 1/0",
			work.Unchanged, len(work.Changed))
	}

	// And the reverse: with --deep the walk still hashes but the
	// content match keeps it unchanged (no re-upload).
	work, err = manifestFilter(&RuntimeConfig{Deep: true}, root, nil)
	if err != nil {
		t.Fatal(err)
	}
	if work.Unchanged != 1 || len(work.Changed) != 0 {
		t.Fatalf("deep cross-hit failed: unchanged=%d changed=%d, want 1/0",
			work.Unchanged, len(work.Changed))
	}
}

// TestSingleFileUnhashableWarnsNotCrashes: a broken symlink as the
// push argument warns and skips (nil error from doPush routing), no
// manifest entry created — mirroring the walk path's pinned behavior.
func TestSingleFileUnhashableWarnsNotCrashes(t *testing.T) {
	withTestManifest(t)
	root := t.TempDir()
	broken := filepath.Join(root, "broken.link")
	if err := os.Symlink(filepath.Join(root, "no-such-target"), broken); err != nil {
		t.Fatal(err)
	}

	// doPush must not error (warn-and-skip semantics).
	err := doPush(&RuntimeConfig{Local: broken, Remote: "/x"})
	if err != nil {
		t.Fatalf("broken symlink should warn and skip, got error: %v", err)
	}

	// Nothing recorded.
	m, err := loadPushManifest()
	if err != nil {
		t.Fatal(err)
	}
	if len(m) != 0 {
		t.Fatalf("broken symlink recorded a manifest entry: %+v", m)
	}
}
