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

func TestAddBundleAutoPortRespectsParameters(t *testing.T) {
	t.Setenv("DOCKER_CONTEXT", "")
	t.Setenv("DOCKER_HOST", "unix:///rdt-test.sock")
	t.Chdir(t.TempDir())
	const compose = "services: {existing: {image: alpine, ports: ['5432:80']}}\n"
	writeTUIFile(t, "compose.yaml", compose)
	const bundle = "format_version: 1\npresets: [{id: postgres"
	writeTUIFile(t, "bundle.yaml", bundle+"}]\n")
	args := []string{"add", "--bundle", "bundle.yaml", "--dry-run"}
	var out bytes.Buffer
	if err := run(args, nil, &out); err == nil || !strings.Contains(err.Error(), "fixed published port 5432/tcp") {
		t.Fatalf("default bundle should reject the conflicting publication, got %v\n%s", err, &out)
	}
	out.Reset()
	args = append(args, "--auto-port")
	if err := run(args, nil, &out); err != nil || !strings.Contains(out.String(), "previous host port 5432") {
		t.Fatalf("auto-port bundle did not preview a different mapping: %v\n%s", err, &out)
	}
	writeTUIFile(t, "bundle.yaml", bundle+", params: {port: 5432}}]\n")
	if err := run(args, nil, &out); err == nil || !strings.Contains(err.Error(), "explicit port") {
		t.Fatalf("bundle port should remain explicit, got %v\n%s", err, &out)
	}
	checkTUIFile(t, "compose.yaml", compose)
}
