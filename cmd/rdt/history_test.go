package main

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"
)

func TestHistoryCommand(t *testing.T) {
	target := filepath.Join(t.TempDir(), "custom.yaml")
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"history", "--help"}, "Usage: rdt [--json] history"},
		{[]string{"history", "-f", target}, "No project history."},
		{[]string{"--json", "history", "-f", target}, `"entries":[]`},
		{[]string{"add", "redis", "-f", target}, ""},
		{[]string{"history", "-f", target}, `committed  add  "custom.yaml"`},
		{[]string{"--json", "history", "-f", target}, `"target":"custom.yaml"`},
	} {
		var out bytes.Buffer
		if err := run(tc.args, strings.NewReader(""), &out); err != nil || !strings.Contains(out.String(), tc.want) {
			t.Errorf("%v returned %q, %v", tc.args, out.String(), err)
		}
	}
	var out bytes.Buffer
	if err := run([]string{"history", "unexpected"}, strings.NewReader(""), &out); err == nil {
		t.Fatal("expected history to reject positional arguments")
	}
}
