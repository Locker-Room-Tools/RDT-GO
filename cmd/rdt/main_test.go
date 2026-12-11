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
		{"bare command with redirected streams", nil, ""},
		{"help", []string{"--help"}, ""},
		{"command help", []string{"add", "--help"}, ""},
		{"remove help", []string{"remove", "--help"}, ""},
		{"remove needs a service", []string{"remove"}, "requires a service name"},
		{"remove needs an explicit override path with a base", []string{"remove", "app", "--base", "compose.yaml"}, "explicit -f override path"},
		{"uninstall help", []string{"uninstall", "--help"}, ""},
		{"uninstall component help", []string{"uninstall", "all", "--help"}, ""},
		{"uninstall requires a selection", []string{"uninstall"}, "Usage: rdt uninstall"},
		{"uninstall rejects an unknown selection", []string{"uninstall", "unknown"}, "Usage: rdt uninstall"},
		{"uninstall rejects a missing bin directory value", []string{"uninstall", "all", "--bin-dir"}, "Usage: rdt uninstall"},
		{"uninstall rejects an empty bin directory", []string{"uninstall", "all", "--bin-dir", ""}, "Usage: rdt uninstall"},
		{"compose check help", []string{"compose", "check", "--help"}, ""},
		{"compose check requires files", []string{"compose", "check"}, "one or more non-empty -f"},
		{"compose check rejects an empty env file", []string{"compose", "check", "-f", "compose.yaml", "--env-file", ""}, "invalid compose check flags"},
		{"compose override help", []string{"compose", "override", "--help"}, ""},
		{"compose override requires a service", []string{"compose", "override"}, "service name"},
		{"compose override requires explicit paths", []string{"compose", "override", "app", "--clear-ports"}, "explicit base and override path"},
		{"compose override requires changes", []string{"compose", "override", "app", "--base", "compose.yaml", "-f", "compose.prod.yaml"}, "specify --image or --clear-ports"},
		{"compose override rejects an empty image", []string{"compose", "override", "app", "--image", "", "--clear-ports"}, "--image requires an image reference"},
		{"compose override rejects interpolation", []string{"compose", "override", "app", "--base", "compose.yaml", "-f", "prod.yaml", "--image", "${APP_IMAGE}"}, "requires a literal image reference"},
		{"preset help", []string{"preset", "--help"}, ""},
		{"list help", []string{"preset", "list", "--help"}, ""},
		{"show help", []string{"preset", "show", "--help"}, ""},
		{"show requires ID", []string{"preset", "show"}, "requires a preset ID"},
		{"list rejects positional arguments", []string{"preset", "list", "postgres"}, "unexpected positional arguments"},
		{"show rejects set", []string{"preset", "show", "postgres", "--set", "do-not-log"}, "invalid show flags"},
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
		{"positional argument after flags", []string{"add", "postgres", "--dry-run", "extra"}, "unexpected positional arguments"},
		{"unknown second preset", []string{"add", "postgres", "extra", "--dry-run"}, "preset \"extra\""},
		{"batch rejects set", []string{"add", "redis", "postgres", "--set", "port=do-not-log"}, "--set requires a single preset"},
		{"batch rejects explicit empty network", []string{"add", "redis", "postgres", "--network="}, "--network requires a single preset"},
		{"batch rejects parameter stdin", []string{"add", "redis", "postgres", "--params-stdin"}, "--params-stdin requires a single preset"},
		{"batch rejects list networks", []string{"add", "redis", "postgres", "--list-networks"}, "--list-networks requires a single preset"},
		{"valid add", []string{"add", "postgres", "--dry-run", "--set", "port=5433", "--set", "image=postgres:16"}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var output bytes.Buffer
			args := append([]string(nil), tc.args...)
			if tc.name == "valid add" {
				args = append(args, "-f", filepath.Join(t.TempDir(), "compose.yaml"))

			}
			err := run(args, nil, &output)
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
	if err := run(args, nil, &out); err == nil || !strings.Contains(err.Error(), `parameter "name" is required`) || out.Len() != 0 {
		t.Fatalf("want required parameter error without output, got %v and %q", err, out.String())
	}

	const secret = "synthetic-secret-marker"
	args = append(args, "--set", "name="+secret)
	if err := run(args, nil, &out); err != nil || out.String() != "Preset \"custom\" is valid.\n" {
		t.Fatalf("want project-independent success, got %v and %q", err, out.String())
	}

	out.Reset()
	writeFixture(templatePath, "services:\n  {{ quote .Params.name }}: {}\n  {{ quote .Params.name }}: {}\n")
	if err := run(args, nil, &out); err == nil || !strings.Contains(err.Error(), "cannot process Compose") ||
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

func TestPresetDiscovery(t *testing.T) {
	project, catalog := t.TempDir(), t.TempDir()
	t.Chdir(project)

	dir := filepath.Join(catalog, "custom")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	// The catalog commands work without the template or a value for the required parameter.
	const manifest = `format_version: 1
id: custom
compose: absent.tmpl
parameters:
  token: {type: string, default: synthetic-secret-marker, secret: true}
  port: {type: integer, default: 8080, min: 1, max: 65535}
  name: {type: string, required: true}
  implicit_port: {type: integer, min: 1}
`
	if err := os.WriteFile(filepath.Join(dir, "preset.yaml"), []byte(manifest), 0o600); err != nil {
		t.Fatal(err)
	}

	var out bytes.Buffer
	if err := run([]string{"preset", "list", "--preset-dir", catalog}, nil, &out); err != nil || out.String() != "custom\n" {
		t.Fatalf("unexpected local list: %q, %v", &out, err)
	}

	out.Reset()
	if err := run([]string{"--json", "preset", "list", "--preset-dir", catalog}, nil, &out); err != nil {
		t.Fatal(err)
	}
	if want := `{"schema_version":1,"ok":true,"result":{"presets":["custom"]}}` + "\n"; out.String() != want {
		t.Fatalf("JSON list = %q, want %q", out.String(), want)
	}

	out.Reset()
	if err := run([]string{"preset", "list", "--details", "--preset-dir", catalog}, nil, &out); err != nil {
		t.Fatal(err)
	}
	if want := "custom unavailable unavailable unavailable unavailable"; !strings.Contains(strings.Join(strings.Fields(out.String()), " "), want) {
		t.Fatalf("missing unavailable metadata row: %s", &out)
	}

	out.Reset()
	if err := run([]string{"preset", "show", "custom", "--preset-dir", catalog}, nil, &out); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 6 || strings.Contains(out.String(), "synthetic-secret-marker") {
		t.Fatalf("unexpected description: %q", &out)
	}
	for i, want := range []string{
		"implicit_port integer true false - 1 -",
		"name string true false - - -",
		"port integer false false 8080 1 65535",
		"token string false true <redacted> - -",
	} {
		if got := strings.Join(strings.Fields(lines[i+2]), " "); got != want {
			t.Errorf("parameter row = %q, want %q", got, want)
		}
	}

	entries, err := os.ReadDir(".")
	if err != nil || len(entries) != 0 {
		t.Fatalf("discovery changed the project: %v, %v", entries, err)
	}
}
