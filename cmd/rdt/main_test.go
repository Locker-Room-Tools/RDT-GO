package main

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"
)

func TestRun(t *testing.T) {
	for _, tc := range []struct {
		name string
		args []string
		want string
	}{
		{"help", []string{"--help"}, ""},
		{"command help", []string{"add", "--help"}, ""},
		{"flag help", []string{"add", "postgres", "--help"}, ""},
		{"unknown command", []string{"list"}, "Usage:"},
		{"unknown flag", []string{"add", "postgres", "--unknown"}, "invalid add flags"},
		{"malformed override", []string{"add", "postgres", "--set", "do-not-log"}, "--set expects key=value"},
		{"positional argument", []string{"add", "postgres", "extra"}, "Usage:"},
		{"valid add", []string{"add", "postgres", "--dry-run", "--set", "port=5433", "--set", "image=postgres:16"}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var output bytes.Buffer
			args := append([]string(nil), tc.args...)
			if tc.name == "valid add" {
				args = append(args, "-f", filepath.Join(t.TempDir(), "compose.yaml"))
			}
			err := run(args, &output)
			if tc.want == "" {
				if err != nil || output.Len() == 0 {
					t.Fatalf("expected output and no error, got %q, %v", &output, err)
				}
			} else if err == nil || !strings.Contains(err.Error(), tc.want) || strings.Contains(err.Error(), "do-not-log") {
				t.Fatalf("expected error containing %q, got %v", tc.want, err)
			}
		})
	}
}
