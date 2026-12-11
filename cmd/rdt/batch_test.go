package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"rdt/internal/add"
)

func TestAddBatchJSON(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	const base = "services: {existing: {image: busybox}}\n"
	if err := os.WriteFile("base.yaml", []byte(base), 0o600); err != nil {
		t.Fatal(err)
	}
	args := []string{"--json", "add", "redis", "postgres", "--base", "base.yaml", "-f", "override.yaml"}
	runBatch := func(args []string) add.ChangeResult {
		t.Helper()
		var output bytes.Buffer
		if err := run(args, nil, &output); err != nil {
			t.Fatalf("batch failed: %v, %s", err, &output)
		}
		var response struct {
			OK     bool
			Result add.ChangeResult
		}
		if err := json.Unmarshal(output.Bytes(), &response); err != nil || !response.OK {
			t.Fatalf("want a single successful JSON response, got %q, %v", &output, err)
		}
		return response.Result
	}

	files := []add.FileChange{{Path: "override.yaml", Action: "create"}}
	preview := runBatch(append(args, "--dry-run"))
	if preview.Status != add.Planned || !reflect.DeepEqual(preview.Files, files) ||
		strings.Count(preview.Diff, "+++ b/override.yaml") != 1 ||
		!strings.Contains(preview.Diff, "redis:") || !strings.Contains(preview.Diff, "postgres:") {
		t.Fatalf("unexpected batch preview: %+v", preview)
	}
	if _, err := os.Stat("override.yaml"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("preview wrote the target: %v", err)
	}

	applied := runBatch(args)
	if applied.Status != add.Applied || !reflect.DeepEqual(applied.Files, files) || applied.Diff != "" {
		t.Fatalf("unexpected batch apply: %+v", applied)
	}
	if actual, err := os.ReadFile("base.yaml"); err != nil || string(actual) != base {
		t.Fatalf("apply changed the base to %q, %v", actual, err)
	}
	actual, err := os.ReadFile(filepath.Join(dir, "override.yaml"))
	if err != nil || !strings.Contains(string(actual), "redis:") || !strings.Contains(string(actual), "postgres:") {
		t.Fatalf("want both presets in the override, got %q, %v", actual, err)
	}
}

func TestAddBatchFromLocalCatalog(t *testing.T) {
	t.Chdir(t.TempDir())
	catalog := t.TempDir()
	for _, id := range []string{"cache", "db"} {
		dir := filepath.Join(catalog, id)
		if err := os.Mkdir(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		manifest := "format_version: 1\nid: " + id + "\ncompose: service.tmpl\n"
		if err := os.WriteFile(filepath.Join(dir, "preset.yaml"), []byte(manifest), 0o600); err != nil {
			t.Fatal(err)
		}
		compose := "services: {" + id + ": {image: alpine}}"
		if err := os.WriteFile(filepath.Join(dir, "service.tmpl"), []byte(compose), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	var diff bytes.Buffer
	if err := run([]string{"add", "cache", "db", "--preset-dir", catalog, "--dry-run"}, nil, &diff); err != nil {
		t.Fatal(err)
	}
	if text := diff.String(); strings.Count(text, "+++ b/compose.yaml") != 1 ||
		!strings.Contains(text, "cache:") || !strings.Contains(text, "db:") {
		t.Fatalf("want one preview from the local catalog, got %q", text)
	}
}
