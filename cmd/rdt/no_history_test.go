package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAddWithoutHistory(t *testing.T) {
	t.Chdir(t.TempDir())
	state := filepath.Join(t.TempDir(), "state")
	t.Setenv("XDG_STATE_HOME", state)
	writeTUIFile(t, "stack.yaml", "format_version: 1\npresets: [{id: caddy}]\n")
	for _, args := range [][]string{{"redis"}, {"postgres", "mysql"}, {"--bundle", "stack.yaml"}} {
		if _, err := callJSON(t, append(append([]string{"add"}, args...), "-f", "compose.yaml", "--no-history")...); err != nil {
			t.Fatalf("add %v: %v", args, err)
		}
	}
	data, err := os.ReadFile("compose.yaml")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"redis", "postgres", "mysql", "caddy"} {
		if !strings.Contains(string(data), name+":") {
			t.Fatalf("missing service %s", name)
		}
	}
	if records, err := os.ReadDir(".rdt-cleanup"); err != nil || len(records) == 0 {
		t.Fatalf("missing cleanup records: %v", err)
	}
	if _, err := os.Stat(state); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("history state created: %v", err)
	}
	if _, err := callJSON(t, "undo", "-f", "compose.yaml"); err == nil {
		t.Fatal("unrecorded add was reversible")
	}
	checkTUIFile(t, "compose.yaml", string(data))
}

func TestAddUnavailableHistory(t *testing.T) {
	t.Chdir(t.TempDir())
	state := filepath.Join(t.TempDir(), "file")
	writeTUIFile(t, state, "unavailable")
	t.Setenv("XDG_STATE_HOME", state)
	args := []string{"add", "redis", "-f", "compose.yaml"}
	if _, err := callJSON(t, args...); err == nil {
		t.Fatal("silently skipped history")
	}
	if _, err := os.Stat("compose.yaml"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("failed add wrote output: %v", err)
	}
	if _, err := callJSON(t, append(args, "--no-history")...); err != nil {
		t.Fatal(err)
	}
	writeTUIFile(t, "stack.yaml", "format_version: 1\npresets: [{id: postgres}]\n")
	if out, err := callJSON(t, "bundle", "apply", "stack.yaml", "--no-history"); err == nil || out.Error == nil || out.Error.Code != "invalid_arguments" {
		t.Fatalf("unexpected result: %+v %v", out, err)
	}
	checkTUIFile(t, state, "unavailable")
}
