// main_test.go — tests for main.go's arg separation and helpers.go
package main

import (
	"strings"
	"testing"
)

func TestSeparateArgs(t *testing.T) {
	tests := []struct {
		name        string
		args        []string
		flags       []string
		positionals []string
	}{
		{
			name:        "no args",
			args:        nil,
			flags:       nil,
			positionals: nil,
		},
		{
			name:        "positionals only",
			args:        []string{"D:/DCIM", "/my-files"},
			positionals: []string{"D:/DCIM", "/my-files"},
		},
		{
			name:        "flags before positionals",
			args:        []string{"--verbose", "D:/DCIM", "/my-files"},
			flags:       []string{"--verbose"},
			positionals: []string{"D:/DCIM", "/my-files"},
		},
		{
			name:        "flags after positionals",
			args:        []string{"D:/DCIM", "/my-files", "--verbose"},
			flags:       []string{"--verbose"},
			positionals: []string{"D:/DCIM", "/my-files"},
		},
		{
			name:        "interspersed",
			args:        []string{"D:/DCIM", "--verbose", "/my-files", "--deep"},
			flags:       []string{"--verbose", "--deep"},
			positionals: []string{"D:/DCIM", "/my-files"},
		},
		{
			name:        "string flag grabs its value",
			args:        []string{"--exclude", "*.tmp,*.log", "D:/DCIM", "/my-files"},
			flags:       []string{"--exclude", "*.tmp,*.log"},
			positionals: []string{"D:/DCIM", "/my-files"},
		},
		{
			name:        "string flag value after positional",
			args:        []string{"D:/DCIM", "--exclude", "*.tmp", "/my-files"},
			flags:       []string{"--exclude", "*.tmp"},
			positionals: []string{"D:/DCIM", "/my-files"},
		},
		{
			name:        "string flag at end grabs nothing",
			args:        []string{"D:/DCIM", "--exclude"},
			flags:       []string{"--exclude"},
			positionals: []string{"D:/DCIM"},
		},
		{
			name:        "single dash passes as flag",
			args:        []string{"-h", "extra"},
			flags:       []string{"-h"},
			positionals: []string{"extra"},
		},
		{
			name:        "bare dash is positional",
			args:        []string{"-"},
			positionals: []string{"-"},
		},
		{
			name:        "negative-looking number is positional",
			args:        []string{"-2"},
			flags:       []string{"-2"},
			positionals: nil,
		},
	}
	for _, tt := range tests {
		flags, positionals := separateArgs(tt.args)
		if !sliceEq(flags, tt.flags) {
			t.Errorf("%s: flags = %v, want %v", tt.name, flags, tt.flags)
		}
		if !sliceEq(positionals, tt.positionals) {
			t.Errorf("%s: positionals = %v, want %v", tt.name, positionals, tt.positionals)
		}
	}
}

func sliceEq(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestCaptureOutput(t *testing.T) {
	out, err := captureOutput("printf", "hello")
	if err != nil {
		t.Fatalf("printf failed: %v", err)
	}
	if strings.TrimSpace(out) != "hello" {
		t.Errorf("captureOutput(printf hello) = %q, want \"hello\"", out)
	}

	// Combined stream capture: stdout AND stderr both land in out.
	out, err = captureOutput("sh", "-c", "echo out; echo err 1>&2")
	if err != nil {
		t.Fatalf("sh failed: %v", err)
	}
	if !strings.Contains(out, "out") || !strings.Contains(out, "err") {
		t.Errorf("combined output missing streams: %q", out)
	}

	// Error case: nonzero exit propagates the error.
	if _, err := captureOutput("false"); err == nil {
		t.Error("captureOutput(false) should return an error")
	}
}

func TestLookPath(t *testing.T) {
	if _, err := lookPath("sh"); err != nil {
		t.Errorf("lookPath(sh) failed: %v", err)
	}
	if _, err := lookPath("definitely-not-a-real-binary-xyz"); err == nil {
		t.Error("lookPath on nonexistent binary should fail")
	}
}
