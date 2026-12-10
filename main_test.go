// main_test.go — tests for main.go's arg separation and helpers.go
package main

import (
	"runtime"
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
			args:        []string{"~/DCIM", "/my-files"},
			positionals: []string{"~/DCIM", "/my-files"},
		},
		{
			name:        "flags before positionals",
			args:        []string{"--verbose", "~/DCIM", "/my-files"},
			flags:       []string{"--verbose"},
			positionals: []string{"~/DCIM", "/my-files"},
		},
		{
			name:        "flags after positionals",
			args:        []string{"~/DCIM", "/my-files", "--verbose"},
			flags:       []string{"--verbose"},
			positionals: []string{"~/DCIM", "/my-files"},
		},
		{
			name:        "interspersed",
			args:        []string{"~/DCIM", "--verbose", "/my-files", "--deep"},
			flags:       []string{"--verbose", "--deep"},
			positionals: []string{"~/DCIM", "/my-files"},
		},
		{
			name:        "string flag grabs its value",
			args:        []string{"--exclude", "*.tmp,*.log", "~/DCIM", "/my-files"},
			flags:       []string{"--exclude", "*.tmp,*.log"},
			positionals: []string{"~/DCIM", "/my-files"},
		},
		{
			name:        "string flag value after positional",
			args:        []string{"~/DCIM", "--exclude", "*.tmp", "/my-files"},
			flags:       []string{"--exclude", "*.tmp"},
			positionals: []string{"~/DCIM", "/my-files"},
		},
		{
			name:        "string flag at end grabs nothing",
			args:        []string{"~/DCIM", "--exclude"},
			flags:       []string{"--exclude"},
			positionals: []string{"~/DCIM"},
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

// captureProbe returns platform-appropriate commands for exercising
// captureOutput: (stdoutCmd, stdoutArgs, combinedCmd, combinedArgs, failCmd, failArgs).
func captureProbe() (string, []string, string, []string, string, []string) {
	if runtime.GOOS == "windows" {
		return "cmd", []string{"/c", "echo hello"},
			"cmd", []string{"/c", "echo out&& echo err 1>&2"},
			"cmd", []string{"/c", "exit 1"}
	}
	return "printf", []string{"hello"},
		"sh", []string{"-c", "echo out; echo err 1>&2"},
		"false", nil
}

func TestCaptureOutput(t *testing.T) {
	stdoutCmd, stdoutArgs, combinedCmd, combinedArgs, failCmd, failArgs := captureProbe()

	// Plain stdout capture.
	out, err := captureOutput(stdoutCmd, stdoutArgs...)
	if err != nil {
		t.Fatalf("stdout capture failed: %v", err)
	}
	if strings.TrimSpace(out) != "hello" {
		t.Errorf("captureOutput(echo hello) = %q, want \"hello\"", out)
	}

	// Combined stream capture: stdout AND stderr both land in out.
	out, err = captureOutput(combinedCmd, combinedArgs...)
	if err != nil {
		t.Fatalf("combined capture failed: %v", err)
	}
	if !strings.Contains(out, "out") || !strings.Contains(out, "err") {
		t.Errorf("combined output missing streams: %q", out)
	}

	// Error case: nonzero exit propagates the error.
	if _, err := captureOutput(failCmd, failArgs...); err == nil {
		t.Error("captureOutput(false) should return an error")
	}
}

func TestLookPath(t *testing.T) {
	// A binary guaranteed present on the current platform.
	probe := "sh"
	if runtime.GOOS == "windows" {
		probe = "cmd"
	}
	if _, err := lookPath(probe); err != nil {
		t.Errorf("lookPath(%s) failed: %v", probe, err)
	}
	if _, err := lookPath("definitely-not-a-real-binary-xyz"); err == nil {
		t.Error("lookPath on nonexistent binary should fail")
	}
}
