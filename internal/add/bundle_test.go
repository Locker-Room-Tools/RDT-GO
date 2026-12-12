package add

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestParseBundleRejectsInvalidInput(t *testing.T) {
	const prefix = "format_version: 1\npresets:\n  - id: redis\n"
	const canary = "ExampleSecret123"
	for _, test := range []struct {
		name, input, want string
	}{
		{"empty", "", "YAML mapping"},
		{"version", "format_version: 3\npresets: [{id: redis}]", "format_version"},
		{"version 1 name", prefix + "    name: named", "unknown preset key"},
		{"version 1 references", prefix + "    references: {}", "unknown preset key"},
		{"root key", prefix + "other: ignored", "unknown bundle key"},
		{"item key", prefix + "    other: ignored", "unknown preset key"},
		{"no presets", "format_version: 1\npresets: []", "non-empty list"},
		{"no ID", prefix + "  - params: {}", "id must be a non-empty string"},
		{"numeric ID", prefix + "  - id: 8", "id must be a non-empty string"},
		{"repeated ID", prefix + "  - id: redis", "repeats a preset ID"},
		{"duplicate key", prefix + "    id: postgres", "invalid bundle YAML"},
		{"multiple documents", prefix + "---\n" + prefix, "invalid bundle YAML"},
		{"nonmapping params", prefix + "    params: null", "params must be a mapping"},
		{"nonscalar param", prefix + "    params: {port: [5432]}", "needs a string key"},
		{"too large integer", prefix + "    params: {port: 9223372036854775808}", "needs a string key"},
		{"alias", prefix + "  - id: &id postgres\n  - id: *id", "id must be a non-empty string"},
		{"undefined alias", prefix + "    params: {token: *" + canary + "}", "invalid bundle YAML"},
		{"duplicate key with secret", prefix + "    params: {" + canary + ": true, " + canary + ": false}", "invalid bundle YAML"},
		{"too large document", prefix + strings.Repeat(" ", maxBundleBytes), "exceeds 64 KiB"},
	} {
		t.Run(test.name, func(t *testing.T) {
			requests, err := ParseBundle(strings.NewReader(test.input))
			if err == nil || !strings.Contains(err.Error(), test.want) || requests != nil {
				t.Fatalf("want %q error and no requests, got %v, %v", test.want, requests, err)
			}
			if strings.Contains(err.Error(), canary) {
				t.Fatal("bundle error exposed the supplied secret")
			}
		})
	}
}

func TestBundleExamples(t *testing.T) {
	t.Setenv("GRAFANA_PASSWORD", "bundle-secret-marker")
	for _, test := range []struct {
		name       string
		manual     []PresetRequest
		compose    []string
		artifact   string
		datasource string
	}{
		{
			name: "prometheus-grafana",
			manual: []PresetRequest{
				{ID: "prometheus", Overrides: map[string]any{"publish": false}},
				{ID: "grafana", Overrides: map[string]any{"prometheus_url": "http://prometheus:9090"}},
			},
			compose: []string{
				"prometheus:", "grafana:", "${GRAFANA_PASSWORD:?set GRAFANA_PASSWORD}",
				"target: /etc/grafana/provisioning/datasources/prometheus.yaml",
			},
			artifact: "grafana/prometheus.yaml", datasource: "url: \"http://prometheus:9090\"",
		},
		{
			name: "kafka-ui",
			manual: []PresetRequest{
				{ID: "kafka", Overrides: map[string]any{"internal_port": int64(19092)}},
				{ID: "kafka-ui", Overrides: map[string]any{"bootstrap_servers": "kafka:19092"}},
			},
			compose: []string{
				"INTERNAL://:19092", "INTERNAL://kafka:19092",
				"KAFKA_CLUSTERS_0_BOOTSTRAPSERVERS: \"kafka:19092\"",
			},
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			example, err := os.Open(filepath.Join("..", "..", "examples", "bundles", test.name+".yaml"))
			if err != nil {
				t.Fatal(err)
			}
			defer example.Close()
			requests, err := ParseBundle(example)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(requests, test.manual) {
				t.Fatalf("parsed requests = %+v, want %+v", requests, test.manual)
			}

			if err := ValidateBundle("", requests); err != nil {
				t.Fatalf("standalone validation failed: %v", err)
			}

			dir := t.TempDir()
			paths := ComposeFiles{Output: filepath.Join(dir, "compose.yaml")}
			manual, err := RunBatch(paths, "", test.manual, true)
			if err != nil {
				t.Fatal(err)
			}
			bundle, err := RunBundle(paths, "", requests, true)
			if err != nil || !reflect.DeepEqual(bundle, manual) {
				t.Fatalf("bundle plan = %+v, %v, manual plan = %+v", bundle, err, manual)
			}
			requireMissing(t, paths.Output)

			result, err := RunBundle(paths, "", requests, false)
			if err != nil || result.Status != Applied {
				t.Fatalf("bundle apply = %+v, %v", result, err)
			}
			got := readFixture(t, paths.Output)
			for _, fragment := range test.compose {
				if !strings.Contains(got, fragment) {
					t.Fatalf("missing %q in Compose:\n%s", fragment, got)
				}
			}
			if strings.Contains(got, "bundle-secret-marker") || strings.Contains(bundle.Diff, "bundle-secret-marker") {
				t.Fatal("bundle resolved a Compose environment reference")
			}
			if test.artifact != "" && !strings.Contains(readFixture(t, filepath.Join(dir, test.artifact)), test.datasource) {
				t.Fatal("Grafana datasource did not target the Prometheus service")
			}
		})
	}
}

func TestBundlePreflightRejectsInvalidLaterPreset(t *testing.T) {
	for _, test := range []struct {
		name, item, services, want string
	}{
		{"unrecognized parameter", "    params: {unknown: 1}", "", "unknown parameter"},
		{"wrong parameter type", "    params: {port: \"3000\"}", "", "must be an integer"},
		{"port out of bounds", "    params: {port: 70000}", "", "must be between"},
		{"missing dependency", "", "    depends_on: [missing]\n", "depends on undefined service"},
		{"missing named volume", "", "    volumes: [missing:/data]\n", "refers to undefined volume"},
		{"missing network", "", "    networks: [missing]\n", "refers to undefined network"},
		{"cycle", "", "    depends_on: [later]\n", "dependency cycle"},
	} {
		t.Run(test.name, func(t *testing.T) {
			dir, catalog := t.TempDir(), t.TempDir()
			path := filepath.Join(dir, "compose.yaml")
			writeBatchPreset(t, catalog, "first", "first", "", "", "first/file.txt", "first")
			writeBatchPreset(t, catalog, "later", "later", test.services, "parameters: {port: {type: integer, min: 1, max: 65535, default: 3000}}\n", "later/file.txt", "later")
			requests, err := ParseBundle(strings.NewReader("format_version: 1\npresets:\n  - id: first\n  - id: later\n" + test.item))
			if err != nil {
				t.Fatal(err)
			}
			if err := ValidateBundle(catalog, requests); err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("standalone validation should fail with %q, got %v", test.want, err)
			}
			_, err = RunBundle(ComposeFiles{Output: path}, catalog, requests, false)
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("want %q error, got %v", test.want, err)
			}
			for _, name := range []string{"compose.yaml", "first", "later", lockName, cleanupRecordsDir} {
				requireMissing(t, filepath.Join(dir, name))
			}
		})
	}
}

func TestBundleResolvesDependencyAcrossSelectedFiles(t *testing.T) {
	dir, catalog := t.TempDir(), t.TempDir()
	base := filepath.Join(dir, "base.yaml")
	writeFixture(t, base, `services:
  db:
    image: alpine
    ports:
      - "${HTTP_PORT:?set HTTP_PORT}:80"
      - {published: "${HTTPS_PORT:?set HTTPS_PORT}", target: 443}
    read_only: "${READ_ONLY:?set READ_ONLY}"
    env_file: [nonexistent.env]
    label_file: [nonexistent.labels]
`)
	writeBatchPreset(t, catalog, "cache", "cache", "", "", "cache/file.txt", "cache")
	writeBatchPreset(t, catalog, "app", "app", "    depends_on: [db, cache]\n", "", "app/file.txt", "app")
	requests, err := ParseBundle(strings.NewReader("format_version: 1\npresets: [{id: cache}, {id: app}]"))
	if err != nil {
		t.Fatal(err)
	}
	if err := ValidateBundle(catalog, requests); err == nil || !strings.Contains(err.Error(), "undefined service") {
		t.Fatalf("standalone validation should reject a missing dependency: %v", err)
	}
	output := filepath.Join(dir, "override.yaml")
	result, err := RunBundle(ComposeFiles{Base: base, Output: output}, catalog, requests, true)
	if err != nil || result.Status != Planned {
		t.Fatalf("bundle preview = %+v, %v", result, err)
	}
	requireMissing(t, output)
}

func TestBundlePreservesParameterEnvironmentReference(t *testing.T) {
	t.Setenv("BUNDLE_IMAGE_TAG", "bundle-secret-marker")
	const image = "prom/prometheus:${BUNDLE_IMAGE_TAG:?set BUNDLE_IMAGE_TAG}"
	requests, err := ParseBundle(strings.NewReader("format_version: 1\npresets: [{id: prometheus, params: {image: '" + image + "'}}]"))
	if err != nil {
		t.Fatal(err)
	}
	output := filepath.Join(t.TempDir(), "compose.yaml")
	preview, err := RunBundle(ComposeFiles{Output: output}, "", requests, true)
	if err != nil || !strings.Contains(preview.Diff, image) || strings.Contains(preview.Diff, "bundle-secret-marker") {
		t.Fatalf("want Compose reference without the environment value, got %q, %v", preview.Diff, err)
	}
}
