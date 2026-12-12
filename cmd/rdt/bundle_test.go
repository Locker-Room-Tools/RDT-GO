package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"rdt/internal/add"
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

func TestBundleValidateOffline(t *testing.T) {
	t.Chdir(t.TempDir())
	const existing = "invalid Compose input"
	writeTUIFile(t, "compose.yaml", existing)
	writeTUIFile(t, "grafana", "existing path that would block the generated artifact")
	writeTUIFile(t, "bundle.yaml", `format_version: 1
presets:
  - id: prometheus
    params: {publish: false}
  - id: grafana
    params: {prometheus_url: 'http://prometheus:9090'}
`)
	args := []string{"bundle", "validate", "bundle.yaml"}
	response, err := callJSON(t, args...)
	result := decodeResult[bundleValidationResult](t, response, err)
	if !result.Valid || result.PresetCount != 2 {
		t.Fatalf("unexpected validation result: %s", response.Result)
	}
	var text bytes.Buffer
	if err := run(args, nil, &text); err != nil || text.String() != "Bundle is valid.\n" {
		t.Fatalf("unexpected text validation result: %q, %v", &text, err)
	}

	writeTUIFile(t, "bundle.yaml", "format_version: 1\npresets: [{id: redis}, {id: postgres, params: {port: '5432'}}]")
	response, err = callJSON(t, args...)
	if err == nil || response.Error == nil || response.Error.Code != add.PresetFailure ||
		!strings.Contains(response.Error.Message, "must be an integer") {
		t.Fatalf("expected a typed error for the later preset: %+v, %v", response.Error, err)
	}
	checkTUIFile(t, "compose.yaml", existing)
	checkTUIFile(t, "grafana", "existing path that would block the generated artifact")
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	if !slices.Equal(names, []string{"bundle.yaml", "compose.yaml", "grafana"}) {
		t.Fatalf("unexpected project contents: %v", names)
	}
}

func TestBundleValidateRedactsSecret(t *testing.T) {
	catalog := t.TempDir()
	writeJSONFixture(t, filepath.Join(catalog, "private", "preset.yaml"), `format_version: 1
id: private
compose: compose.tmpl
parameters:
  token: {type: string, required: true, secret: true}
`)
	writeJSONFixture(t, filepath.Join(catalog, "private", "compose.tmpl"), `services:
  private: {image: alpine}
{{ quote .Params.token }}: {}
`)
	const secret = "bundle-private-marker"
	bundle := filepath.Join(t.TempDir(), "bundle.yaml")
	writeJSONFixture(t, bundle, "format_version: 1\npresets: [{id: private, params: {token: "+secret+"}}]")
	args := []string{"bundle", "validate", bundle, "--preset-dir", catalog}
	response, err := callJSON(t, args...)
	if err == nil || response.Error == nil || response.Error.Code != add.PresetFailure ||
		!strings.Contains(response.Error.Message, "secret-bearing preset") ||
		strings.Contains(response.Error.Message, secret) {
		t.Fatalf("expected a redacted error: %+v, %v", response.Error, err)
	}
	var text bytes.Buffer
	if err := run(args, nil, &text); err == nil || strings.Contains(err.Error(), secret) || text.Len() != 0 {
		t.Fatalf("expected a redacted text error: %v, %q", err, &text)
	}
}

func TestAddBundleFlagOrder(t *testing.T) {
	t.Chdir(t.TempDir())
	writeTUIFile(t, "stack.yaml", "format_version: 2\npresets: [{id: postgres, name: db}]\nprofiles: {local: {db: {port: 15432}}}\n")
	for _, prefix := range [][]string{nil, {"--json"}} {
		var expected string
		for i, args := range [][]string{
			{"add", "--bundle", "stack.yaml", "--profile", "local", "-f", "out.yaml", "--dry-run", "--no-history"},
			{"add", "--no-history", "--bundle", "stack.yaml", "-f", "out.yaml", "--profile=local", "--dry-run"},
			{"add", "--dry-run", "--profile", "local", "-f=out.yaml", "--no-history", "--bundle=stack.yaml"},
		} {
			var out bytes.Buffer
			if err := run(slices.Concat(prefix, args), nil, &out); err != nil {
				t.Fatal(err)
			}
			if i == 0 {
				expected = out.String()
			}
			if out.String() != expected || !strings.Contains(expected, "15432:5432") {
				t.Fatalf("unexpected preview for %v: %s", args, out.String())
			}
		}
	}
	if _, err := os.Stat("out.yaml"); !os.IsNotExist(err) {
		t.Fatalf("preview created output: %v", err)
	}
	if _, err := callJSON(t, "add", "-f", "--bundle", "--bundle=stack.yaml", "--no-history"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat("--bundle"); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"--dry-run", "--bundle"},
		{"--no-history", "--bundle=stack.yaml", "--bundle", "private-marker"},
		{"--dry-run", "--bundle=stack.yaml", "private-marker"},
		{"--dry-run", "--profile", "private-marker"},
		{"--no-history", "--set", "image=private-marker", "--bundle=stack.yaml"},
	} {
		reply, err := callJSON(t, append([]string{"add"}, args...)...)
		if err == nil || reply.Error == nil || reply.Error.Code != add.InputFailure || strings.Contains(reply.Error.Message, "private-marker") {
			t.Fatalf("unsafe or missing error for %v: %v %+v", args, err, reply.Error)
		}
	}
}
