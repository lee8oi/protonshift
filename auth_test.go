// auth_test.go
package main

import "testing"

func TestLoginRequired(t *testing.T) {
	cases := []struct {
		name   string
		output string
		want   bool
	}{
		{"windows exit0 quirk", "You need to login first\n", true},
		{"please log in", "Please log in to continue", true},
		{"please login no space", "please login", true},
		{"not logged in", "Error: not logged in", true},
		{"unauthorized", "401 Unauthorized", true},
		{"unauthorised", "Unauthorised", true},
		{"case-insensitive", "YOU NEED TO LOGIN FIRST", true},
		{"normal listing", `- /my-files/photos (folder)\n- /my-files/docs (folder)\n`, false},
		{"empty", "", false},
		{"other error", "connection refused", false},
		{"login in unrelated word", "logins disabled", false},
	}
	for _, tc := range cases {
		if got := loginRequired(tc.output); got != tc.want {
			t.Errorf("%s: loginRequired(%q) = %v, want %v",
				tc.name, tc.output, got, tc.want)
		}
	}
}
