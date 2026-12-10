// exclude_test.go
package main

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestParsePattern(t *testing.T) {
	tests := []struct {
		in      string
		pattern string
		dirOnly bool
	}{
		{"*.tmp", "*.tmp", false},
		{"thumbnails/", "thumbnails", true},
		{"  spaced  ", "spaced", false},
		{"dir//", "dir/", true}, // TrimSuffix removes only one slash
		{"#", "#", false},       // parsePattern itself does not handle comments
	}
	for _, tt := range tests {
		got := parsePattern(tt.in)
		if got.pattern != tt.pattern || got.dirOnly != tt.dirOnly {
			t.Errorf("parsePattern(%q) = {%q, dirOnly:%v}, want {%q, dirOnly:%v}",
				tt.in, got.pattern, got.dirOnly, tt.pattern, tt.dirOnly)
		}
	}
}

func TestParseExcludeFlag(t *testing.T) {
	tests := []struct {
		in    string
		count int
		first string
	}{
		{"", 0, ""},
		{"*.tmp", 1, "*.tmp"},
		{"*.tmp,*.log,node_modules/", 3, "*.tmp"},
		{" a , b ,,c", 3, "a"}, // trimmed, empties dropped
		{",,,", 0, ""},
	}
	for _, tt := range tests {
		got := parseExcludeFlag(tt.in)
		if len(got) != tt.count {
			t.Errorf("parseExcludeFlag(%q) returned %d patterns, want %d", tt.in, len(got), tt.count)
			continue
		}
		if tt.count > 0 && got[0].pattern != tt.first {
			t.Errorf("parseExcludeFlag(%q)[0] = %q, want %q", tt.in, got[0].pattern, tt.first)
		}
	}
}

func TestLoadIgnoreFile(t *testing.T) {
	dir := t.TempDir()

	// Absent file -> nil patterns, no error.
	pats, err := loadIgnoreFile(dir)
	if err != nil || len(pats) != 0 {
		t.Fatalf("absent .psignore: got %v, %v; want nil, nil", pats, err)
	}

	content := "# comment\n*.tmp\n\n   \nlogs/\nThumbs.db\n"
	if err := os.WriteFile(filepath.Join(dir, ".psignore"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	pats, err = loadIgnoreFile(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(pats) != 3 {
		t.Fatalf("got %d patterns, want 3: %+v", len(pats), pats)
	}
	if pats[0].pattern != "*.tmp" || pats[1].pattern != "logs" || !pats[1].dirOnly || pats[2].pattern != "Thumbs.db" {
		t.Errorf("unexpected patterns: %+v", pats)
	}
}

func TestMergePatterns(t *testing.T) {
	a := []excludePattern{{pattern: "a1"}, {pattern: "a2"}}
	b := []excludePattern{{pattern: "b1"}}

	both := mergePatterns(a, b)
	want := []excludePattern{{pattern: "a1"}, {pattern: "a2"}, {pattern: "b1"}}
	if !reflect.DeepEqual(both, want) {
		t.Errorf("merge both = %+v, want %+v", both, want)
	}

	// Semantics to remember: one side empty returns the OTHER slice
	// as-is (aliasing, not a copy). Pin that behavior here.
	if got := mergePatterns(nil, b); !reflect.DeepEqual(got, b) {
		t.Errorf("merge(nil, b) = %+v, want %+v", got, b)
	}
	if got := mergePatterns(a, nil); !reflect.DeepEqual(got, a) {
		t.Errorf("merge(a, nil) = %+v, want %+v", got, a)
	}
	if got := mergePatterns(nil, nil); len(got) != 0 {
		t.Errorf("merge(nil, nil) = %+v, want empty", got)
	}
}

func TestIsExcluded(t *testing.T) {
	patterns := []excludePattern{
		{pattern: "*.tmp"},
		{pattern: "logs", dirOnly: true},
		{pattern: "exact.bin"},
		{pattern: "debug_*"},
	}
	tests := []struct {
		name    string
		isDir   bool
		exclude bool
	}{
		{"x.tmp", false, true},
		{"x.tmp", true, true},
		{"keep.txt", false, false},
		{"logs", false, false}, // dirOnly pattern must not match a file
		{"logs", true, true},
		{"exact.bin", false, true},
		{"exact.bin", true, true}, // non-dirOnly matches both
		{"debug_2024.txt", false, true},
		{"Debug_2024.txt", false, false}, // filepath.Match is case-sensitive
		{"pre_debug_x", false, false},    // * does not cross whole names
	}
	for _, tt := range tests {
		if got := isExcluded(tt.name, tt.isDir, patterns); got != tt.exclude {
			t.Errorf("isExcluded(%q, isDir=%v) = %v, want %v", tt.name, tt.isDir, got, tt.exclude)
		}
	}

	if isExcluded("anything", false, nil) {
		t.Error("no patterns must never exclude")
	}
}
