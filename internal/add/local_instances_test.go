package add

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rdt/internal/preset"
)

func localStackFixture(t *testing.T) (string, string) {
	t.Helper()
	dir := t.TempDir()
	if err := os.CopyFS(dir, os.DirFS(filepath.Join("..", "..", "examples", "local-stack"))); err != nil {
		t.Fatal(err)
	}
	return filepath.Join(dir, "presets"), readFixture(t, filepath.Join(dir, "stack.yaml"))
}

func TestLocalNamedSource(t *testing.T) {
	dir, stack := localStackFixture(t)
	requests, err := ParseCatalogBundle(strings.NewReader(stack), "local", dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := ValidateBundle("", requests); err == nil {
		t.Fatal("local definitions used without selecting their source")
	}
	// A new operation sees edits, while the parsed requests retain their schema.
	manifest := filepath.Join(dir, "redis", "preset.yaml")
	writeFixture(t, manifest, strings.ReplaceAll(readFixture(t, manifest), "listener", "changed"))
	if err := ValidateBundle(dir, requests); err != nil {
		t.Fatalf("render reopened the manifest: %v", err)
	}
	if _, err := ParseCatalogBundle(strings.NewReader(stack), "", dir); err == nil || !strings.Contains(err.Error(), "unknown bundle profile parameter") {
		t.Fatalf("stale local schema: %v", err)
	}
	if err := os.Remove(manifest); err != nil {
		t.Fatal(err)
	}
	if _, err := preset.Instances(dir); err == nil || !strings.Contains(err.Error(), "providers") {
		t.Fatalf("inherited built-in redis: %v", err)
	}
}

func TestLocalNamedTemplateIsolation(t *testing.T) {
	for _, tc := range []struct{ name, from, to, want string }{
		{"static name", `{{ instanceService "redis" }}`, "redis", "requested service name"},
		{"extra service", "services:", "services:\n  extra: {image: redis}", "exactly one"},
		{"dependency", "    image:", "    depends_on: [unrelated]\n    image:", "depends_on"},
		{"alias", "    image:", "    networks: {default: {aliases: [other]}}\n    image:", "networks"},
		{"disabled", "    healthcheck:", "    healthcheck:\n      disable: true", "enabled healthcheck"},
		{"no test", "      test:", "      ignored:", "enabled healthcheck"},
		{"mount", "{{ $name }}-data:/data", "sessions-data:/data", "own instance data volume"},
		{"shared volume", "{{ $name }}-data: {}", "shared: {}", "instance-scoped data volume"},
		{"unscoped environment", "    image:", "    environment: {TOKEN: '${DO_NOT_PRINT}'}\n    image:", "instance-scoped environment"},
		{"inherited variable", "    image:", "    environment: [DO_NOT_PRINT]\n    image:", "explicit values"},
		{"additional resources", "volumes:\n  {{ $name }}-data: {}", "networks: {shared: {}}\nvolumes:\n  {{ $name }}-data: {}", "only services"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir, stack := localStackFixture(t)
			path := filepath.Join(dir, "redis", "compose.yaml.tmpl")
			writeFixture(t, path, strings.Replace(readFixture(t, path), tc.from, tc.to, 1))
			requests, err := ParseCatalogBundle(strings.NewReader(stack), "", dir)
			if err != nil {
				t.Fatal(err)
			}
			project := t.TempDir()
			_, err = RunBundle(ComposeFiles{Output: filepath.Join(project, "compose.yaml")}, dir, requests, false)
			if err == nil || !strings.Contains(err.Error(), tc.want) || strings.Contains(err.Error(), "DO_NOT_PRINT") {
				t.Fatalf("expected %q, got %v", tc.want, err)
			}
			if files, err := os.ReadDir(project); err != nil || len(files) != 0 {
				t.Fatalf("partial write: %v %v", files, err)
			}
		})
	}
}

func TestLocalNamedSourceRestrictions(t *testing.T) {
	dir, stack := localStackFixture(t)
	for _, input := range []string{
		strings.Replace(stack, "id: redis", "id: team/redis", 1),
		strings.Replace(stack, "listener: 6380", "port: 6380", 1),
		strings.Replace(stack, "listener: 6380", "listener: 65536", 1),
		strings.Replace(stack, "host: orders", "host: missing", 1),
	} {
		requests, err := ParseCatalogBundle(strings.NewReader(input), "local", dir)
		if err == nil {
			err = ValidateBundle(dir, requests)
		}
		if err == nil {
			t.Fatalf("accepted invalid stack: %s", input)
		}
	}
}

func TestLocalNamedScopedOutputs(t *testing.T) {
	dir, stack := localStackFixture(t)
	client := filepath.Join(dir, "cache-check")
	manifest := filepath.Join(client, "preset.yaml")
	source := readFixture(t, manifest)
	writeFixture(t, filepath.Join(client, "note.tmpl"), "{{ .Params.host }}:{{ .Params.server_port }}")
	for _, tc := range []struct {
		path string
		ok   bool
	}{{"shared.txt", false}, {"{{ .Instance }}/note.txt", true}} {
		writeFixture(t, manifest, source+"\nfiles:\n  note:\n    source: note.tmpl\n    path: '"+tc.path+"'\n")
		requests, err := ParseCatalogBundle(strings.NewReader(stack), "local", dir)
		if err != nil {
			t.Fatal(err)
		}
		project := t.TempDir()
		_, err = RunBundle(ComposeFiles{Output: filepath.Join(project, "compose.yaml"), NoHistory: true}, dir, requests, false)
		if !tc.ok {
			if err == nil || !strings.Contains(err.Error(), "instance directory") {
				t.Fatalf("unscoped output: %v", err)
			}
			if files, err := os.ReadDir(project); err != nil || len(files) != 0 {
				t.Fatalf("partial output: %v %v", files, err)
			}
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		if got := readFixture(t, filepath.Join(project, "probe", "note.txt")); got != "orders:6380" {
			t.Errorf("scoped file: %q", got)
		}
	}
}
