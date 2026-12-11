package main

import (
	"bytes"
	"os"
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

func TestHistoryShowCommand(t *testing.T) {
	const secret = "local-secret-never-print"
	target := filepath.Join(t.TempDir(), "custom.yaml")
	writeTUIFile(t, target, "services: {app: {image: alpine, environment: [TOKEN="+secret+"]}}\n")
	otherProject := filepath.Join(t.TempDir(), "compose.yaml")
	for _, tc := range []struct {
		args []string
		want []string
		fail bool
	}{
		{[]string{"history", "--help"}, []string{"history show <id>"}, false},
		{[]string{"--json", "history", "show", "--help"}, []string{historyShowUsage}, false},
		{[]string{"history", "show"}, []string{historyShowUsage}, true},
		{[]string{"history", "show", "0"}, []string{historyShowUsage}, true},
		{[]string{"history", "show", "9223372036854775808"}, []string{historyShowUsage}, true},
		{[]string{"history", "show", "1", "-f", ""}, []string{historyShowUsage}, true},
		{[]string{"add", "redis", "-f", target}, nil, false},
		{[]string{"history", "show", "1", "-f", target}, []string{`committed  add  "custom.yaml"`, "Files 1", "Undo eligible", "undo --dry-run"}, false},
		{[]string{"--json", "history", "show", "1", "-f", target}, []string{`"entry":{"id":1,`, `"reversible":true`, `"undo_eligible":true`, `"undo_reason":`}, false},
		{[]string{"--json", "history", "show", "999", "-f", target}, []string{`"ok":false`, "history entry 999 was not found in this project"}, true},
		{[]string{"history", "show", "1", "-f", otherProject}, []string{"history entry 1 was not found in this project"}, true},
		{[]string{"remove", "redis", "-f", target}, nil, false},
		{[]string{"history", "show", "1", "-f", target}, []string{"Undo ineligible", "latest entry, which is 2"}, false},
		{[]string{"--json", "history", "show", "2", "-f", target}, []string{`"undo_eligible":false`, "(remove) cannot be undone"}, false},
	} {
		var out bytes.Buffer
		err := run(tc.args, strings.NewReader(""), &out)
		if (err != nil) != tc.fail {
			t.Errorf("%v returned %q, %v", tc.args, out.String(), err)
		}
		output := out.String()
		if err != nil {
			output += err.Error()
		}
		for _, want := range tc.want {
			if !strings.Contains(output, want) {
				t.Errorf("%v returned %q, want %q", tc.args, output, want)
			}
		}
		if len(tc.args) > 2 && tc.args[0] == "--json" && tc.args[1] == "history" {
			for _, private := range []string{secret, `"before":`, `"after":`, `"inverse":`, `"publication":`, `"proof":`} {
				if strings.Contains(output, private) {
					t.Errorf("%v revealed private data %q", tc.args, private)
				}
			}
		}
	}
	if _, err := os.Stat(otherProject); !os.IsNotExist(err) {
		t.Errorf("history show touched an absent project file: %v", err)
	}
}
