package add

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestPreviewCleanupTracksCommittedProjectOutputs(t *testing.T) {
	dir := t.TempDir()
	base := filepath.Join(dir, "compose.yaml")
	overlay := filepath.Join(dir, "local.yaml")
	paths := ComposeFiles{Base: base, Output: overlay}
	env := filepath.Join(dir, ".env")
	example := filepath.Join(dir, ".env.example")
	for _, name := range []string{"FILEBEAT_ELASTICSEARCH_USER", "FILEBEAT_ELASTICSEARCH_PASSWORD"} {
		t.Setenv(name, "")
		if err := os.Unsetenv(name); err != nil {
			t.Fatal(err)
		}
	}
	writeFixture(t, base, "services:\n  reader:\n    image: alpine\n    volumes: ['./filebeat/logs:/logs']\n")
	writeFixture(t, env, "FILEBEAT_ELASTICSEARCH_USER=preexisting\n")
	params := map[string]any{"elasticsearch_url": "http://elasticsearch:9200"}
	selected := []string{base, overlay}
	check := func(wantFiles []string, wantVars []CleanupVariable, files ...string) {
		t.Helper()
		expected := CleanupPreview{Files: wantFiles, Environment: wantVars}
		got, err := PreviewCleanup(files)
		if err != nil || !reflect.DeepEqual(got, expected) {
			t.Fatalf("cleanup preview = %+v, %v, want %v and %v", got, err, wantFiles, wantVars)
		}
		scoped := ComposeFiles{Output: files[len(files)-1]}
		if len(files) == 2 {
			scoped.Base = files[0]
		}
		got, err = PreviewProjectCleanup(scoped)
		if err != nil || !reflect.DeepEqual(got, expected) {
			t.Fatalf("scoped cleanup preview = %+v, %v, want %v and %v", got, err, wantFiles, wantVars)
		}
	}
	noFiles := []string{}
	noVars := []CleanupVariable{}
	if _, err := Run(paths, "filebeat", "", params, Options{}, true); err != nil {
		t.Fatal(err)
	}
	requireMissing(t, filepath.Join(dir, cleanupRecordsDir))
	if _, err := Run(paths, "filebeat", "", params, Options{}, false); err != nil {
		t.Fatal(err)
	}
	if _, err := PrepareEnvironment(selected, EnvironmentOptions{WriteExample: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := PrepareEnvironment(selected, EnvironmentOptions{Generate: []string{"FILEBEAT_ELASTICSEARCH_PASSWORD"}}); err != nil {
		t.Fatal(err)
	}
	check(noFiles, noVars, selected...)
	if _, err := Remove(paths, "filebeat", false); err != nil {
		t.Fatal(err)
	}
	check(noFiles, noVars, overlay)
	check([]string{"filebeat/filebeat.yml"}, []CleanupVariable{
		{".env", "FILEBEAT_ELASTICSEARCH_PASSWORD"},
		{".env.example", "FILEBEAT_ELASTICSEARCH_PASSWORD"},
		{".env.example", "FILEBEAT_ELASTICSEARCH_USER"},
	}, selected...)

	originalOverlay := readFixture(t, overlay)
	writeFixture(t, overlay, `services:
  app:
    environment: {include: enabled, path: filebeat/filebeat.yml}
`)
	if got, err := PreviewProjectCleanup(paths); err != nil || len(got.Files) != 0 {
		t.Fatalf("cleanup should preserve a file referenced as metadata: %+v, %v", got, err)
	}
	writeFixture(t, overlay, originalOverlay)

	artifact := filepath.Join(dir, "filebeat", "filebeat.yml")
	original := readFixture(t, artifact)
	writeFixture(t, artifact, original+"# user edit\n")
	writeFixture(t, env, readFixture(t, env)+"OTHER=${FILEBEAT_ELASTICSEARCH_PASSWORD}\n")
	writeFixture(t, example, "FILEBEAT_ELASTICSEARCH_USER=edited\n")
	check(noFiles, noVars, selected...)
}

func TestPreviewCleanupRequiresVerifiableComposeInputs(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "compose.yaml")
	if _, err := PreviewCleanup(nil); err == nil {
		t.Fatal("expected an error for missing Compose paths")
	}
	if _, err := PreviewCleanup([]string{path, path}); err == nil {
		t.Fatal("expected an error for duplicate Compose paths")
	}
	if _, err := PreviewCleanup([]string{path, filepath.Join(dir, "sub", "compose.yaml")}); err == nil {
		t.Fatal("expected an error for different Compose directories")
	}
	if _, err := PreviewCleanup([]string{path}); err == nil {
		t.Fatal("expected an error for a missing Compose file")
	}
	for _, test := range []struct{ compose, errorText string }{
		{"include: [base.yaml]\nservices: {}\n", "include or extends"},
		{"services:\n  app:\n    image: alpine\n    volumes: ['${SOURCE}:/app']\n", "dynamic Compose paths"},
		{"[invalid\n", "Compose mappings"},
	} {
		writeFixture(t, path, test.compose)
		if _, err := PreviewCleanup([]string{path}); err == nil || !strings.Contains(err.Error(), test.errorText) {
			t.Fatalf("expected error %q, got %v", test.errorText, err)
		}
	}
	writeFixture(t, path, "services: {}\n")
	if got, err := PreviewCleanup([]string{path}); err != nil || len(got.Files)+len(got.Environment) != 0 {
		t.Fatalf("expected an empty preview without provenance, got %+v, %v", got, err)
	}
	records := filepath.Join(dir, cleanupRecordsDir)
	if err := os.Mkdir(records, 0o700); err != nil {
		t.Fatal(err)
	}
	writeFixture(t, filepath.Join(records, "broken.json"), "invalid json")
	if _, err := PreviewCleanup([]string{path}); err == nil || !strings.Contains(err.Error(), "cleanup record") {
		t.Fatalf("expected a provenance error, got %v", err)
	}
	if err := os.Mkdir(filepath.Join(dir, lockName), 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := PreviewCleanup([]string{path}); err == nil || !strings.Contains(err.Error(), "project lock") {
		t.Fatalf("expected a lock error, got %v", err)
	}
}
