package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"rdt/internal/add"
	"rdt/internal/preset"
	"rdt/internal/teamcatalog"
)

func TestTeamCatalogCLI(t *testing.T) {
	isolateCatalogConfig(t)
	t.Setenv("HTTP_PROXY", "http://127.0.0.1:1")
	t.Setenv("HTTPS_PROXY", "http://127.0.0.1:1")

	checkout, project := t.TempDir(), t.TempDir()
	catalog := filepath.Join(checkout, "team presets")
	writeCatalogPreset(t, catalog, "redis", "local-cache", "")
	marker := filepath.Join(project, "script-ran")
	script := fmt.Sprintf("#!/bin/sh\ntouch %q\n", marker)
	if err := os.WriteFile(filepath.Join(catalog, "setup.sh"), []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}

	t.Chdir(checkout)
	if out := catalogCommand(t, "catalog", "add", "company", "team presets"); !strings.Contains(out, "company/<preset>") {
		t.Fatalf("registration guidance = %q", out)
	}
	t.Chdir(project)
	out := catalogCommand(t, "--json", "catalog", "list")
	var listed struct {
		Result catalogListResult
	}
	if err := json.Unmarshal([]byte(out), &listed); err != nil {
		t.Fatal(err)
	}
	canonical, err := filepath.EvalSymlinks(catalog)
	if err != nil {
		t.Fatal(err)
	}
	entries := listed.Result.Catalogs
	if len(entries) != 1 || entries[0].Name != "company" || entries[0].Path != canonical {
		t.Fatalf("catalog list = %v, want company at %q", entries, canonical)
	}
	if out := catalogCommand(t, "catalog", "list"); !strings.Contains(out, "rdt catalog remove <name>") {
		t.Fatalf("missing removal guidance in %q", out)
	}
	ids := strings.Fields(catalogCommand(t, "preset", "list"))
	if !slices.Contains(ids, "company/redis") || !slices.Contains(ids, "redis") || !slices.IsSorted(ids) {
		t.Fatalf("default discovery = %v", ids)
	}
	if out := catalogCommand(t, "preset", "list", "--preset-dir", catalog); out != "redis\n" {
		t.Fatalf("explicit catalog = %q", out)
	}
	if out := catalogCommand(t, "preset", "list", "--details"); !strings.Contains(out, "company/redis") || !strings.Contains(out, "alpine:3") {
		t.Fatalf("registered preset details missing in %q", out)
	}
	if out := catalogCommand(t, "preset", "show", "company/redis"); !strings.Contains(out, `Preset "company/redis"`) {
		t.Fatalf("preset description = %q", out)
	}
	catalogCommand(t, "preset", "validate", "company/redis")
	if out := catalogCommand(t, "add", "company/redis", "--dry-run"); !strings.Contains(out, "local-cache:") {
		t.Fatalf("registered preset preview = %q", out)
	}
	if out := catalogCommand(t, "add", "redis", "--dry-run"); !strings.Contains(out, "redis:") || strings.Contains(out, "local-cache:") {
		t.Fatalf("built-in preview = %q", out)
	}
	if out := catalogCommand(t, "add", "company/redis", "redis", "--dry-run"); !strings.Contains(out, "local-cache:") || !strings.Contains(out, "redis:") {
		t.Fatalf("mixed preview = %q", out)
	}
	requests, err := resolveCatalogRequests("", []add.PresetRequest{{ID: "company/redis"}, {ID: "redis"}})
	if err != nil {
		t.Fatal(err)
	}
	bundle, err := add.MarshalCatalogBundle("", requests)
	if err != nil || !bytes.Contains(bundle, []byte("id: company/redis")) {
		t.Fatalf("encoded bundle = %s, %v", bundle, err)
	}
	if err := os.WriteFile("team.yaml", bundle, 0o600); err != nil {
		t.Fatal(err)
	}
	catalogCommand(t, "bundle", "validate", "team.yaml")
	catalogCommand(t, "add", "--bundle", "team.yaml")
	compose, err := os.ReadFile("compose.yaml")
	if err != nil || !bytes.Contains(compose, []byte("local-cache:")) || !bytes.Contains(compose, []byte("redis:")) {
		t.Fatalf("applied Compose = %s, %v", compose, err)
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatalf("catalog script marker: %v", err)
	}
	if loaded, err := preset.Load("company/redis", ""); err == nil {
		loaded.Close()
		t.Fatal("configured preset loader resolved a CLI catalog implicitly")
	}

	catalogError(t, "already registered", "catalog", "add", "company", catalog)
	catalogError(t, "cannot be used with --preset-dir", "preset", "show", "company/redis", "--preset-dir", catalog)
	catalogError(t, "requires a name", "catalog", "remove")
	out = catalogCommand(t, "--json", "catalog", "remove", "company")
	var removed struct {
		Result removedCatalogResult
	}
	if err := json.Unmarshal([]byte(out), &removed); err != nil || removed.Result.Name != "company" {
		t.Fatalf("remove result = %q, %v", out, err)
	}
	catalogError(t, "not registered", "preset", "show", "company/redis")
	catalogError(t, "not registered", "catalog", "remove", "company")
	catalogCommand(t, "preset", "show", "redis", "--preset-dir", catalog)
	if after, err := os.ReadFile("compose.yaml"); err != nil || !bytes.Equal(after, compose) {
		t.Fatalf("removing the catalog changed the project: %s, %v", after, err)
	}
}

func TestTeamCatalogRetainsProjectProtections(t *testing.T) {
	isolateCatalogConfig(t)
	catalog := t.TempDir()
	t.Chdir(t.TempDir())
	writeCatalogPreset(t, catalog, "internal-api", "api", `parameters:
  output:
    type: string
    required: true
files:
  config:
    source: compose.tmpl
    path: "{{ .Params.output }}"
`)
	catalogCommand(t, "catalog", "add", "company", catalog)
	catalogError(t, "invalid output path", "add", "company/internal-api", "--set", "output=../outside.txt")
	if err := os.WriteFile("existing.txt", []byte("keep this"), 0o600); err != nil {
		t.Fatal(err)
	}
	catalogError(t, "already exists", "add", "company/internal-api", "--set", "output=existing.txt")
	if data, err := os.ReadFile("existing.txt"); err != nil || string(data) != "keep this" {
		t.Fatalf("existing artifact = %q, %v", data, err)
	}
	if _, err := os.Stat("compose.yaml"); !os.IsNotExist(err) {
		t.Fatalf("Compose changed after rejected operations: %v", err)
	}
}

func TestTeamCatalogCompletionAndUnavailableSource(t *testing.T) {
	isolateCatalogConfig(t)
	catalog := t.TempDir()
	writeCatalogPreset(t, catalog, "internal-api", "api", "")
	catalogCommand(t, "catalog", "add", "company", catalog)
	for _, test := range []struct {
		cursor string
		words  []string
		want   string
	}{
		{"0", []string{"cat"}, "catalog\n"},
		{"1", []string{"li", "catalog"}, "list\n"},
		{"1", []string{"rem", "catalog"}, "remove\n"},
		{"2", []string{"co", "catalog", "remove"}, "company\n"},
		{"1", []string{"company/i", "add"}, "company/internal-api\n"},
		{"2", []string{"company/i", "add", "redis"}, "company/internal-api\n"},
		{"2", []string{"company/i", "preset", "show"}, "company/internal-api\n"},
		{"1", []string{"internal", "add", "--preset-dir", catalog}, "internal-api\n"},
		{"1", []string{"company/i", "add", "--preset-dir", catalog}, ""},
	} {
		t.Run(strings.Join(test.words, " "), func(t *testing.T) {
			var out bytes.Buffer
			input := strings.NewReader(strings.Join(test.words, "\x00") + "\x00")
			if err := run([]string{"__complete", test.cursor}, input, &out); err != nil || out.String() != test.want {
				t.Fatalf("completion = %q, %v; want %q", &out, err, test.want)
			}
		})
	}
	if err := os.RemoveAll(catalog); err != nil {
		t.Fatal(err)
	}
	ids := strings.Fields(catalogCommand(t, "preset", "list"))
	if slices.Contains(ids, "company/internal-api") || !slices.Contains(ids, "redis") {
		t.Fatalf("discovery with unavailable source = %v", ids)
	}
	catalogError(t, "source is unavailable", "preset", "show", "company/internal-api")
	if out := catalogCommand(t, "catalog", "list"); !strings.Contains(out, "company") {
		t.Fatalf("unavailable registration missing from %q", out)
	}
}

func TestTeamCatalogRejectsInvalidCatalogs(t *testing.T) {
	isolateCatalogConfig(t)
	catalog := t.TempDir()
	writeCatalogPreset(t, catalog, "internal-api", "api", "")
	for _, name := range []string{"builtin", "Company", "../company", "company/child", "company-"} {
		catalogError(t, "invalid catalog name", "catalog", "add", name, catalog)
	}
	catalogError(t, "invalid namespaced preset", "preset", "show", "company/../redis")
	catalogError(t, "at least one preset", "catalog", "add", "empty", t.TempDir())
	catalogError(t, "resolve catalog directory", "catalog", "add", "missing", filepath.Join(catalog, "missing"))

	for _, test := range []struct {
		name, file, text, failure string
	}{
		{"manifest-version", "preset.yaml", "format_version: 2\nid: internal-api\ncompose: compose.tmpl\n", "matching ID"},
		{"unknown-field", "preset.yaml", "format_version: 1\nid: internal-api\ncompose: compose.tmpl\ninit: setup.sh\n", "valid manifest"},
		{"template-escape", "preset.yaml", "format_version: 1\nid: internal-api\ncompose: ../compose.tmpl\n", "invalid template source path"},
		{"template-syntax", "compose.tmpl", "{{ end }}\n", "invalid template syntax"},
		{"artifact-escape", "preset.yaml", "format_version: 1\nid: internal-api\ncompose: compose.tmpl\nfiles:\n  config:\n    source: compose.tmpl\n    path: ../outside.yaml\n", "invalid output path"},
	} {
		t.Run(test.name, func(t *testing.T) {
			catalog := t.TempDir()
			writeCatalogPreset(t, catalog, "internal-api", "api", "")
			if err := os.WriteFile(filepath.Join(catalog, "internal-api", test.file), []byte(test.text), 0o600); err != nil {
				t.Fatal(err)
			}
			catalogError(t, test.failure, "catalog", "add", "company", catalog)
		})
	}
	t.Run("symlink-outside-preset", func(t *testing.T) {
		presetDir := filepath.Join(catalog, "internal-api")
		outside := filepath.Join(t.TempDir(), "compose.tmpl")
		if err := os.WriteFile(outside, []byte("services: {api: {image: alpine:3}}\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		template := filepath.Join(presetDir, "compose.tmpl")
		if err := os.Remove(template); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(outside, template); err != nil {
			t.Skipf("symlinks unavailable: %v", err)
		}
		catalogError(t, "readable regular file", "catalog", "add", "company", catalog)
	})
	if entries, err := teamcatalog.List(); err != nil || len(entries) != 0 {
		t.Fatalf("invalid catalogs were saved: %v, %v", entries, err)
	}
}

func isolateCatalogConfig(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("APPDATA", dir)
	t.Setenv("XDG_CONFIG_HOME", dir)
}

func writeCatalogPreset(t *testing.T, dir, id, service, fields string) {
	t.Helper()
	dir = filepath.Join(dir, id)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	manifest := "format_version: 1\nid: " + id + "\ncompose: compose.tmpl\n" + fields
	if err := os.WriteFile(filepath.Join(dir, "preset.yaml"), []byte(manifest), 0o600); err != nil {
		t.Fatal(err)
	}
	compose := "services:\n  " + service + ":\n    image: alpine:3\n"
	if err := os.WriteFile(filepath.Join(dir, "compose.tmpl"), []byte(compose), 0o600); err != nil {
		t.Fatal(err)
	}
}

func catalogCommand(t *testing.T, args ...string) string {
	t.Helper()
	var out bytes.Buffer
	if err := run(args, strings.NewReader(""), &out); err != nil {
		t.Fatalf("rdt %v: %v\n%s", args, err, &out)
	}
	return out.String()
}

func catalogError(t *testing.T, message string, args ...string) {
	t.Helper()
	var out bytes.Buffer
	if err := run(args, strings.NewReader(""), &out); err == nil || !strings.Contains(err.Error(), message) {
		t.Fatalf("rdt %v = %q, %v; want an error containing %q", args, &out, err, message)
	}
}
