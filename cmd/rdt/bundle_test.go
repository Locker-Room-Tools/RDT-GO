package main

import (
	"bytes"
	"errors"
	"os"
	"strings"
	"testing"
)

func TestAddBundleJSON(t *testing.T) {
	t.Chdir(t.TempDir())
	const path = "bundle.yaml"
	bundle := "format_version: 1\npresets: [{id: redis}, {id: postgres}]"
	if err := os.WriteFile(path, []byte(bundle), 0o600); err != nil {
		t.Fatal(err)
	}
	var manual, preview, applied bytes.Buffer
	if err := run([]string{"--json", "add", "redis", "postgres", "--dry-run"}, nil, &manual); err != nil {
		t.Fatal(err)
	}
	if err := run([]string{"--json", "add", "--bundle=" + path, "--dry-run"}, nil, &preview); err != nil {
		t.Fatalf("preview failed: %v, %s", err, &preview)
	}
	if manual.String() != preview.String() {
		t.Fatalf("different JSON plans:\n%s\n%s", &manual, &preview)
	}
	if _, err := os.Stat("compose.yaml"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("preview wrote the target: %v", err)
	}
	if err := run([]string{"--json", "add", "--bundle", path}, nil, &applied); err != nil ||
		!strings.Contains(applied.String(), `"status":"applied"`) {
		t.Fatalf("apply failed: %v, %s", err, &applied)
	}
	for _, disallowed := range []string{"redis", "--params-stdin", "--bundle=" + path} {
		var output bytes.Buffer
		if err := run([]string{"--json", "add", "--bundle", path, disallowed}, nil, &output); err == nil ||
			!strings.Contains(output.String(), `"code":"invalid_arguments"`) {
			t.Fatalf("want invalid arguments for %q: %v, %s", disallowed, err, &output)
		}
	}
}
