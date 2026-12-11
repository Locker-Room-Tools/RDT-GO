package main

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"
)

func TestUndoCommand(t *testing.T) {
	target := filepath.Join(t.TempDir(), "compose.yaml")
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"undo", "--help"}, "Usage: rdt [--json] undo"},
		{[]string{"add", "redis", "-f", target}, ""},
		{[]string{"undo", "-f", target, "--dry-run"}, "+++ /dev/null"},
		{[]string{"--json", "undo", "-f", target, "--dry-run"}, `"status":"planned"`},
		{[]string{"--json", "undo", "-f", target}, `"status":"applied"`},
	} {
		var out bytes.Buffer
		if err := run(tc.args, strings.NewReader(""), &out); err != nil || !strings.Contains(out.String(), tc.want) {
			t.Errorf("%v returned %q, %v", tc.args, out.String(), err)
		}
	}
	var out bytes.Buffer
	if err := run([]string{"undo", "-f", ""}, strings.NewReader(""), &out); err == nil {
		t.Fatal("expected undo to reject an empty file flag")
	}
}
