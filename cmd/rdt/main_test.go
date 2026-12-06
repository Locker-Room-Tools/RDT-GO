package main

import (
	"bytes"
	"os"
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
		{"compose override help", []string{"compose", "override", "--help"}, ""},
		{"compose override requires a service", []string{"compose", "override"}, "service name"},
		{"compose override requires explicit paths", []string{"compose", "override", "app", "--clear-ports"}, "explicit base and override path"},
		{"compose override requires changes", []string{"compose", "override", "app", "--base", "compose.yaml", "-f", "compose.prod.yaml"}, "specify --image or --clear-ports"},
		{"compose override rejects an empty image", []string{"compose", "override", "app", "--image", "", "--clear-ports"}, "--image requires an image reference"},
		{"compose override rejects interpolation", []string{"compose", "override", "app", "--base", "compose.yaml", "-f", "prod.yaml", "--image", "${APP_IMAGE}"}, "requires a literal image reference"},
		{"preset help", []string{"preset", "--help"}, ""},
		{"validate help", []string{"preset", "validate", "--help"}, ""},
		{"missing preset", []string{"preset", "validate"}, "Usage:"},
		{"validate rejects project flags", []string{"preset", "validate", "postgres", "-f", "other.yaml"}, "invalid validate flags"},
		{"base requires explicit override", []string{"add", "postgres", "--base", "compose.yaml"}, "explicit -f override path"},
		{"base path cannot be empty", []string{"add", "postgres", "--base", "", "-f", "override.yaml"}, "requires an existing Compose path"},
		{"validate checks bounds", []string{"preset", "validate", "postgres", "--set", "port=70000"}, "must be between 1 and 65535"},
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

func TestPresetValidate(t *testing.T) {
	root, catalog := t.TempDir(), t.TempDir()
	t.Chdir(root)

	writeFixture := func(path, contents string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(contents), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	const invalidProject = "services: [\n"
	writeFixture("compose.yaml", invalidProject)
	writeFixture("config.txt", "already here\n")

	writeFixture(filepath.Join(catalog, "custom/preset.yaml"), `format_version: 1
id: custom
compose: compose.tmpl
parameters:
  name: {type: string, required: true, secret: true}
files:
  config: {source: config.tmpl, path: config.txt}
`)
	writeFixture(filepath.Join(catalog, "custom/config.tmpl"), "{{ .Params.name }}\n")
	templatePath := filepath.Join(catalog, "custom/compose.tmpl")
	writeFixture(templatePath, "services:\n  custom: {image: alpine}\n")

	args := []string{"preset", "validate", "custom", "--preset-dir", catalog}
	var out bytes.Buffer
	if err := run(args, &out); err == nil || !strings.Contains(err.Error(), `parameter "name" is required`) || out.Len() != 0 {
		t.Fatalf("want required parameter error without output, got %v and %q", err, out.String())
	}

	const secret = "synthetic-secret-marker"
	args = append(args, "--set", "name="+secret)
	if err := run(args, &out); err != nil || out.String() != "Preset \"custom\" is valid.\n" {
		t.Fatalf("want project-independent success, got %v and %q", err, out.String())
	}

	out.Reset()
	writeFixture(templatePath, "services:\n  {{ quote .Params.name }}: {}\n  {{ quote .Params.name }}: {}\n")
	if err := run(args, &out); err == nil || !strings.Contains(err.Error(), "cannot process Compose") ||
		strings.Contains(err.Error(), secret) || out.Len() != 0 {
		t.Fatalf("want secret-safe Compose error without output, got %v and %q", err, out.String())
	}

	for path, want := range map[string]string{"compose.yaml": invalidProject, "config.txt": "already here\n"} {
		data, err := os.ReadFile(path)
		if err != nil || string(data) != want {
			t.Fatalf("validation changed %s: %v, %q", path, err, data)
		}
	}

	entries, err := os.ReadDir(".")
	if err != nil || len(entries) != 2 {
		t.Fatalf("validation left unexpected entries: %v, %v", entries, err)
	}
}
