// manifest_test.go
//
// All tests set manifestOverride so no test ever reads or writes the
// real ~/.protonshift/manifest.json — the exact isolation the
// --manifest flag / PROTONSHIFT_MANIFEST env var were added for.
package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// withTestManifest points the manifest machinery at a throwaway file
// for the duration of one test.
func withTestManifest(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "manifest.json")
	prev := manifestOverride
	manifestOverride = path
	t.Cleanup(func() { manifestOverride = prev })
	return path
}

// mkTree creates files with fixed content under a temp root and
// returns the root. Sizes/mtimes vary by OS; hashes are deterministic.
func mkTree(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	for rel, content := range files {
		full := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func TestManifestSaveLoadRoundTrip(t *testing.T) {
	withTestManifest(t)

	m := pushManifest{}
	m.recordSuccess("/fake/root", "a.txt", 42, 1700000000000000000, "abc123")
	m.recordSuccess("/fake/root", "sub/b.txt", 10, 1700000000000000001, "def456")
	if err := savePushManifest(m); err != nil {
		t.Fatal(err)
	}

	loaded, err := loadPushManifest()
	if err != nil {
		t.Fatal(err)
	}
	if len(loaded) != 1 || len(loaded["/fake/root"]) != 2 {
		t.Fatalf("round trip lost entries: %+v", loaded)
	}
	e := loaded["/fake/root"]["a.txt"]
	if e.Size != 42 || e.SHA256 != "abc123" || e.ModTime != 1700000000000000000 || e.RelativePath != "a.txt" {
		t.Errorf("round trip entry = %+v", e)
	}

	// Overwrite with a second save; must replace, not merge.
	m2 := pushManifest{}
	m2.recordSuccess("/other", "x", 1, 1, "h")
	if err := savePushManifest(m2); err != nil {
		t.Fatal(err)
	}
	loaded2, _ := loadPushManifest()
	if len(loaded2) != 1 || len(loaded2["/other"]) != 1 {
		t.Errorf("save should replace whole manifest, got %+v", loaded2)
	}
}

func TestManifestLoadAbsentAndCorrupt(t *testing.T) {
	withTestManifest(t)

	// Absent -> empty manifest, no error (cold start).
	m, err := loadPushManifest()
	if err != nil || len(m) != 0 {
		t.Fatalf("absent manifest: got %+v, %v; want empty, nil", m, err)
	}

	// Corrupt -> empty manifest with warning, NEVER an error.
	path, _ := manifestPath()
	if err := os.WriteFile(path, []byte("{corrupt"), 0o644); err != nil {
		t.Fatal(err)
	}
	m, err = loadPushManifest()
	if err != nil || len(m) != 0 {
		t.Errorf("corrupt manifest must degrade to cold start: got %+v, %v", m, err)
	}
}

func TestManifestPathOverride(t *testing.T) {
	// Flag form: manifestOverride set by withTestManifest.
	path := withTestManifest(t)
	got, err := manifestPath()
	if err != nil || got != path {
		t.Fatalf("manifestPath() = %q, %v; want %q", got, err, path)
	}

	// Env form: empty override falls through to PROTONSHIFT_MANIFEST.
	manifestOverride = ""
	t.Setenv("PROTONSHIFT_MANIFEST", "/tmp/env-manifest.json")
	got, err = manifestPath()
	if err != nil || got != "/tmp/env-manifest.json" {
		t.Errorf("env fallback: manifestPath() = %q, %v; want /tmp/env-manifest.json", got, err)
	}
}

func TestUnchangedLogic(t *testing.T) {
	withTestManifest(t)
	root := mkTree(t, map[string]string{
		"a.txt":     "alpha content",
		"sub/b.txt": "beta",
	})

	sha, err := hashFile(filepath.Join(root, "a.txt"))
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(filepath.Join(root, "a.txt"))
	if err != nil {
		t.Fatal(err)
	}

	m := pushManifest{}
	m.recordSuccess(root, "a.txt", info.Size(), info.ModTime().UnixNano(), sha)

	// Matching size + hash -> unchanged.
	ok, err := m.unchanged(root, "a.txt", info.Size())
	if err != nil || !ok {
		t.Errorf("identical file should be unchanged: %v, %v", ok, err)
	}

	// Different size -> changed.
	if ok, _ := m.unchanged(root, "a.txt", info.Size()+1); ok {
		t.Error("size change should mean changed")
	}

	// Unknown path -> changed.
	if ok, _ := m.unchanged(root, "nope.txt", 0); ok {
		t.Error("absent entry should mean changed")
	}

	// Unknown root -> changed (cold start).
	if ok, _ := m.unchanged("/elsewhere", "a.txt", info.Size()); ok {
		t.Error("absent root should mean changed")
	}

	// Tampered content, same size class -> hash catches it. The
	// recorded hash belongs to a.txt; the on-disk file has the same
	// size but different bytes.
	tampered := filepath.Join(root, "tampered")
	tamperBytes := []byte("XXXXXXXXXXXXXX")
	if err := os.WriteFile(tampered, tamperBytes, 0o644); err != nil {
		t.Fatal(err)
	}
	m.recordSuccess(root, "tampered", int64(len(tamperBytes)), 0, sha)
	if ok, err := m.unchanged(root, "tampered", int64(len(tamperBytes))); err != nil || ok {
		t.Errorf("hash mismatch must be detected: %v, %v", ok, err)
	}
}

func TestManifestFilterColdWarmCycle(t *testing.T) {
	withTestManifest(t)
	root := mkTree(t, map[string]string{
		"keep.txt":     "unchanged payload",
		"willgrow.txt": "old",
	})
	cfg := &RuntimeConfig{Subcommand: "push"}

	// Cold start: both files are changed, no manifest yet.
	work, err := manifestFilter(cfg, root, nil)
	if err != nil {
		t.Fatal(err)
	}
	if work.Total != 2 || work.Unchanged != 0 || len(work.Changed) != 2 {
		t.Fatalf("cold: total=%d unchanged=%d changed=%d, want 2/0/2",
			work.Total, work.Unchanged, len(work.Changed))
	}

	// Record the cold results as a successful push.
	m, err := loadPushManifest()
	if err != nil {
		t.Fatal(err)
	}
	for _, cf := range work.Changed {
		m.recordSuccess(work.Root, cf.Rel, cf.Size, cf.ModTime, cf.SHA)
	}
	if err := savePushManifest(m); err != nil {
		t.Fatal(err)
	}

	// Warm re-push: everything unchanged, nothing scheduled.
	work, err = manifestFilter(cfg, root, nil)
	if err != nil {
		t.Fatal(err)
	}
	if work.Unchanged != 2 || len(work.Changed) != 0 {
		t.Fatalf("warm: unchanged=%d changed=%d, want 2/0", work.Unchanged, len(work.Changed))
	}

	// Modify one file: warm push sees exactly that file as changed.
	if err := os.WriteFile(filepath.Join(root, "willgrow.txt"), []byte("brand new content"), 0o644); err != nil {
		t.Fatal(err)
	}
	// Add a third file.
	if err := os.WriteFile(filepath.Join(root, "added.txt"), []byte("new file"), 0o644); err != nil {
		t.Fatal(err)
	}
	work, err = manifestFilter(cfg, root, nil)
	if err != nil {
		t.Fatal(err)
	}
	if work.Total != 3 || work.Unchanged != 1 || len(work.Changed) != 2 {
		t.Fatalf("modified: total=%d unchanged=%d changed=%d, want 3/1/2",
			work.Total, work.Unchanged, len(work.Changed))
	}
	rels := map[string]bool{}
	for _, cf := range work.Changed {
		rels[cf.Rel] = true
	}
	if !rels["willgrow.txt"] || !rels["added.txt"] {
		t.Errorf("expected willgrow.txt and added.txt as changed, got %v", rels)
	}

	// --deep ignores the mtime fast path and re-hashes everything;
	// same-size, same-mtime untouched file stays unchanged (hash match).
	deepCfg := &RuntimeConfig{Subcommand: "push", Deep: true}
	work, err = manifestFilter(deepCfg, root, nil)
	if err != nil {
		t.Fatal(err)
	}
	if work.Unchanged != 1 || len(work.Changed) != 2 {
		t.Fatalf("deep: unchanged=%d changed=%d, want 1/2 (same outcome, full hashing)",
			work.Unchanged, len(work.Changed))
	}
}

func TestManifestFilterExcludes(t *testing.T) {
	withTestManifest(t)
	root := mkTree(t, map[string]string{
		"a.txt":                     "a",
		"b.tmp":                     "b",
		"node_modules/pkg/file.txt": "c",
		"sub/note.log":              "d",
	})
	patterns := parseExcludeFlag("*.tmp,node_modules/,*.log")
	cfg := &RuntimeConfig{Subcommand: "push"}

	work, err := manifestFilter(cfg, root, patterns)
	if err != nil {
		t.Fatal(err)
	}
	if work.Total != 1 {
		t.Errorf("total=%d, want 1 (only a.txt survives)", work.Total)
	}
	if len(work.Changed) != 1 || work.Changed[0].Rel != "a.txt" {
		t.Errorf("changed=%+v, want [a.txt]", work.Changed)
	}
}

func TestManifestFilterUnreadableDirWarnsNotFails(t *testing.T) {
	withTestManifest(t)
	root := mkTree(t, map[string]string{"ok.txt": "fine"})
	cfg := &RuntimeConfig{Subcommand: "push"}

	// A broken symlink appears as a ReadDir entry we cannot stat.
	if err := os.Symlink("/nonexistent/target", filepath.Join(root, "broken.link")); err != nil {
		t.Skip("symlinks not supported on this platform")
	}

	work, err := manifestFilter(cfg, root, nil)
	if err != nil {
		t.Fatalf("unreadable entry must warn, not fail the push: %v", err)
	}
	// Total counts files SEEN (post-exclusion); the unhashable symlink
	// was seen but could not be hashed, so it warns and is skipped —
	// but it still counts toward Total. Only the healthy file is queued.
	if work.Total != 2 {
		t.Errorf("total=%d, want 2 (symlink seen but unhashable)", work.Total)
	}
	if len(work.Changed) != 1 || work.Changed[0].Rel != "ok.txt" {
		t.Errorf("changed=%+v, want [ok.txt] (broken symlink skipped with warning)", work.Changed)
	}
}

func TestRecordSuccessReplacesEntry(t *testing.T) {
	m := pushManifest{}
	m.recordSuccess("/r", "f", 1, 1, "one")
	m.recordSuccess("/r", "f", 2, 2, "two")
	e := m["/r"]["f"]
	if e.Size != 2 || e.SHA256 != "two" {
		t.Errorf("recordSuccess should replace, got %+v", e)
	}
	if len(m["/r"]) != 1 {
		t.Errorf("duplicate recording grew the map: %+v", m["/r"])
	}
}

func TestManifestJSONShape(t *testing.T) {
	// Guard the on-disk format (root -> rel -> {rel,size,sha256,mtime}).
	path := withTestManifest(t)
	m := pushManifest{}
	m.recordSuccess("/root", "x/y.txt", 7, 99, "hash")
	if err := savePushManifest(m); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var probe map[string]map[string]map[string]interface{}
	if err := json.Unmarshal(data, &probe); err != nil {
		t.Fatalf("manifest shape changed — nested maps no longer parse: %v", err)
	}
	entry := probe["/root"]["x/y.txt"]
	if entry["rel"] != "x/y.txt" || entry["sha256"] != "hash" {
		t.Errorf("entry shape drifted: %+v", entry)
	}
	if entry["size"].(float64) != 7 || entry["mtime"].(float64) != 99 {
		t.Errorf("numeric fields drifted: %+v", entry)
	}
}
