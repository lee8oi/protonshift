// positional_test.go — tests for validatePositionals (todo item 4)
package main

import (
	"strings"
	"testing"
)

func TestValidatePositionalsReject(t *testing.T) {
	tests := []struct {
		name       string
		subcommand string
		positional []string
		wantErr    bool
		wantSubstr string // in error message when wantErr
	}{
		{name: "push two positionals ok", subcommand: "push",
			positional: []string{"~/DCIM", "/my-files"}},
		{name: "pull two positionals ok", subcommand: "pull",
			positional: []string{"/my-files", "~/DCIM"}},
		{name: "push one positional ok (profile may supply rest)", subcommand: "push",
			positional: []string{"~/DCIM"}},
		{name: "pull zero positionals ok", subcommand: "pull"},
		{name: "list one positional ok", subcommand: "list",
			positional: []string{"/my-files"}},
		{name: "push three positionals rejected", subcommand: "push",
			positional: []string{"~/a", "~/b", "/my-files"},
			wantErr:    true, wantSubstr: "~/b"},
		{name: "pull three positionals rejected", subcommand: "pull",
			positional: []string{"/a", "/b", "~/dest"},
			wantErr:    true, wantSubstr: "at most 2"},
		{name: "list two positionals rejected", subcommand: "list",
			positional: []string{"/a", "/b"},
			wantErr:    true, wantSubstr: "at most 1"},
		{name: "push four positionals rejected", subcommand: "push",
			positional: []string{"a", "b", "c", "d"},
			wantErr:    true, wantSubstr: "got 4"},
	}
	for _, tt := range tests {
		err := validatePositionals(tt.subcommand, tt.positional)
		if tt.wantErr {
			if err == nil {
				t.Errorf("%s: expected error, got nil", tt.name)
			} else if !strings.Contains(err.Error(), tt.wantSubstr) {
				t.Errorf("%s: error %q does not contain %q", tt.name, err.Error(), tt.wantSubstr)
			}
		} else if err != nil {
			t.Errorf("%s: unexpected error: %v", tt.name, err)
		}
	}
}

func TestValidatePositionalsDuplicateWarning(t *testing.T) {
	// Duplicate source on push warns (loudly) but is not an error;
	// only the first occurrence would be processed. Capture stderr
	// by redirecting os.Stderr within the test process.
	// Note: validatePositionals writes directly to os.Stderr; the
	// warning behavior is asserted indirectly by the same-input case
	// returning nil (no error) — printing is verified manually with a
	// fresh binary per the task's done criteria.
	//
	// However, the decision must not break push with identical
	// <local> <remote> strings (pathologically legal):
	if err := validatePositionals("push", []string{"/same", "/same"}); err != nil {
		t.Errorf("duplicate source should warn, not error: %v", err)
	}
	// Non-duplicate push stays silent:
	if err := validatePositionals("push", []string{"/a", "/b"}); err != nil {
		t.Errorf("distinct positionals should not error: %v", err)
	}
}

// TestValidatePositionalsAfterSeparateArgs pins the flags-anywhere
// guarantee: interspersed flags must not be miscounted as positionals,
// and genuine extras must still be rejected after the split.
func TestValidatePositionalsAfterSeparateArgs(t *testing.T) {
	tests := []struct {
		name       string
		subcommand string
		args       []string
		wantErr    bool
	}{
		{name: "flags interspersed parse fine", subcommand: "push",
			args: []string{"~/DCIM", "--verbose", "/my-files", "--deep"}},
		{name: "string flag value not counted as positional", subcommand: "push",
			args: []string{"~/DCIM", "--exclude", "*.tmp", "/my-files"}},
		{name: "extras still rejected with flags present", subcommand: "push",
			args:    []string{"~/a", "--verbose", "b", "c", "/my-files"},
			wantErr: true},
		{name: "pull interspersed fine", subcommand: "pull",
			args: []string{"/my-files", "--deep", "~/dest"}},
	}
	for _, tt := range tests {
		_, positional := separateArgs(tt.args)
		err := validatePositionals(tt.subcommand, positional)
		if tt.wantErr && err == nil {
			t.Errorf("%s: expected error, got nil", tt.name)
		}
		if !tt.wantErr && err != nil {
			t.Errorf("%s: unexpected error: %v", tt.name, err)
		}
	}
}
