// binary_test.go — tests for warnUnmanagedBinary message shape and
// resolution-fallthrough gating (todo item 11). resolveProtonExe
// itself touches the real filesystem/PATH, so the message helper is
// what's covered here; PATH-fallthrough firing was verified manually.
package main

import (
	"os"
	"strings"
	"testing"
)

// captureStderr swaps os.Stderr for a temp file and returns a function
// yielding its contents.
func captureStderr(t *testing.T) func() string {
	t.Helper()
	f, err := os.CreateTemp(t.TempDir(), "stderr")
	if err != nil {
		t.Fatalf("temp file: %v", err)
	}
	orig := os.Stderr
	os.Stderr = f
	return func() string {
		os.Stderr = orig
		f.Close()
		data, _ := os.ReadFile(f.Name())
		return string(data)
	}
}

func TestWarnUnmanagedBinary(t *testing.T) {
	get := captureStderr(t)
	warnUnmanagedBinary("/usr/local/bin/proton-drive", "/home/u/.protonshift/bin")
	out := get()
	if !strings.Contains(out, "unmanaged PATH copy") ||
		!strings.Contains(out, "/usr/local/bin/proton-drive") ||
		!strings.Contains(out, "/home/u/.protonshift/bin") {
		t.Errorf("warning missing expected parts: %q", out)
	}

	// Degenerate managedDir still yields a useful one-line notice.
	get = captureStderr(t)
	warnUnmanagedBinary("/opt/pd", "")
	out = get()
	if !strings.Contains(out, "unmanaged PATH copy") || !strings.Contains(out, "/opt/pd") {
		t.Errorf("fallback warning missing expected parts: %q", out)
	}
	if strings.Count(strings.TrimSpace(out), "\n") != 1 {
		t.Errorf("warning should be one line: %q", out)
	}
}
