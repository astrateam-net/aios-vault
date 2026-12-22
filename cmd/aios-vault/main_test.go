package main

import (
	"testing"
)

func TestInvokedName(t *testing.T) {
	t.Parallel()

	cases := []struct {
		arg0 string
		want string
	}{
		{"/usr/local/bin/claude", "claude"},
		{"/Users/mrk/.local/bin/aios-vault", "aios-vault"},
		{"aios-vault.exe", "aios-vault"},
		{"CLAUDE.EXE", "claude"},
		{"gh", "gh"},
	}

	for _, tc := range cases {
		if got := invokedName(tc.arg0); got != tc.want {
			t.Errorf("invokedName(%q) = %q, want %q", tc.arg0, got, tc.want)
		}
	}
}
