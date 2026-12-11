package add

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestBatchPreviewRollbackAndCleanup(t *testing.T) {
	dir, catalog := t.TempDir(), t.TempDir()
	path := filepath.Join(dir, "compose.yaml")
	paths := ComposeFiles{Output: path}
	const original = "services: {old: {image: busybox, environment: [VALUE=original-secret]}}\n"
	writeFixture(t, path, original)
	writeBatchPreset(t, catalog, "first", "first",
		"    environment: {TOKEN: {{ quote .Params.token }}}\n",
		"parameters:\n  token: {type: string, required: true, secret: true}\n",
		"first/one.txt", "{{ .Params.token }}")
	writeBatchPreset(t, catalog, "second", "second", "", "", "second/two.txt", "second artifact")
	requests := []PresetRequest{{ID: "first", Overrides: map[string]any{"token": "batch-secret"}}, {ID: "second"}}

	preview, err := RunBatch(paths, catalog, requests, true)
	wantFiles := []FileChange{{"compose.yaml", "update"}, {"first/one.txt", "create"}, {"second/two.txt", "create"}}
	if err != nil || preview.Status != Planned || !reflect.DeepEqual(preview.Files, wantFiles) {
		t.Fatalf("batch preview = %+v, %v", preview, err)
	}
	if diff := preview.Diff; strings.Count(diff, "+++ b/compose.yaml") != 1 ||
		!strings.Contains(diff, "+[redacted]") || strings.Contains(diff, "batch-secret") ||
		strings.Contains(diff, "original-secret") || strings.Contains(diff, "second artifact") {
		t.Fatalf("want one redacted batch diff, got %q", diff)
	}
	for _, name := range []string{"first", "second", lockName, cleanupRecordsDir} {
		requireMissing(t, filepath.Join(dir, name))
	}
	if got := readFixture(t, path); got != original {
		t.Fatalf("preview changed Compose: %q", got)
	}

	lock := filepath.Join(dir, lockName)
	if err := os.Mkdir(lock, 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := RunBatch(paths, catalog, requests, false); err == nil || !strings.Contains(err.Error(), "lock Compose project") {
		t.Fatalf("want the existing project lock to block the batch, got %v", err)
	}
	if err := os.Remove(lock); err != nil {
		t.Fatal(err)
	}

	// Recording provenance fails after both presets' artifacts have been written.
	provenance := filepath.Join(dir, cleanupRecordsDir)
	writeFixture(t, provenance, "user file")
	if change, err := RunBatch(paths, catalog, requests, false); err == nil || change.Status == Applied {
		t.Fatalf("want late apply failure, got %+v, %v", change, err)
	}
	for _, name := range []string{"first", "second", lockName} {
		requireMissing(t, filepath.Join(dir, name))
	}
	if readFixture(t, path) != original || readFixture(t, provenance) != "user file" {
		t.Fatal("rollback changed existing project files")
	}
	if err := os.Remove(provenance); err != nil {
		t.Fatal(err)
	}

	if change, err := RunBatch(paths, catalog, requests, false); err != nil || change.Status != Applied {
		t.Fatalf("batch apply = %+v, %v", change, err)
	}
	got := readFixture(t, path)
	if first, second := strings.Index(got, "first:"), strings.Index(got, "second:"); first < 0 || second < first {
		t.Fatalf("services out of request order: %s", got)
	}
	if readFixture(t, filepath.Join(dir, "first", "one.txt")) != "batch-secret" ||
		readFixture(t, filepath.Join(dir, "second", "two.txt")) != "second artifact" {
		t.Fatal("batch did not write both artifacts")
	}
	if _, err := Remove(paths, "first", false); err != nil {
		t.Fatal(err)
	}
	cleanup, err := PreviewCleanup([]string{path})
	if err != nil || !reflect.DeepEqual(cleanup.Files, []string{"first/one.txt"}) {
		t.Fatalf("want cleanup to identify only the removed service's artifact, got %+v, %v", cleanup, err)
	}
}

func TestBatchPreflightRejectsConflicts(t *testing.T) {
	for _, test := range []struct {
		name, service, path, firstRoot, secondRoot, want string
	}{
		{"service", "first", "output/two.txt", "", "", "already exists in Compose services"},
		{"volume", "second", "output/two.txt", "volumes: {data: {}}\n", "volumes: {data: {}}\n", "already exists in Compose volumes"},
		{"artifact", "second", "output/one.txt", "", "", "conflicting output path"},
		{"artifact-parent", "second", "output/one.txt/two", "", "", "output file as its parent"},
	} {
		t.Run(test.name, func(t *testing.T) {
			dir, catalog := t.TempDir(), t.TempDir()
			writeBatchPreset(t, catalog, "first", "first", test.firstRoot, "", "output/one.txt", "first")
			writeBatchPreset(t, catalog, "second", test.service, test.secondRoot, "", test.path, "second")
			path := filepath.Join(dir, "compose.yaml")
			for _, dryRun := range []bool{true, false} {
				change, err := RunBatch(ComposeFiles{Output: path}, catalog, []PresetRequest{{ID: "first"}, {ID: "second"}}, dryRun)
				if err == nil || !strings.Contains(err.Error(), test.want) || change.Status != "" {
					t.Fatalf("want preflight error about %q, got %+v, %v", test.want, change, err)
				}
			}
			for _, name := range []string{"compose.yaml", "output", lockName, cleanupRecordsDir} {
				requireMissing(t, filepath.Join(dir, name))
			}
		})
	}
}

func TestBatchFixedPublishedPortConflicts(t *testing.T) {
	requests := []PresetRequest{{ID: "redis"}, {ID: "postgres"}}
	t.Run("between preset requests", func(t *testing.T) {
		conflicting := []PresetRequest{
			{ID: "redis", Overrides: map[string]any{"publish": true, "port": int64(5555)}},
			{ID: "postgres", Overrides: map[string]any{"port": int64(5555)}},
		}
		path := filepath.Join(t.TempDir(), "compose.yaml")
		if _, err := RunBatch(ComposeFiles{Output: path}, "", conflicting, false); err == nil ||
			!strings.Contains(err.Error(), "fixed published port 5555/tcp") {
			t.Fatalf("want batch port collision, got %v", err)
		}
		requireMissing(t, path)
	})
	for _, test := range []struct {
		name, ports, override string
		conflict              bool
	}{
		{"short syntax", "['5432:80']", "", true},
		{"long syntax", "[{published: 5432, target: 80}]", "", true},
		{"mixed interpolation", "['${OTHER_PORT}:81', '5432:80']", "", true},
		{"different protocol", "['5432:80/udp']", "", false},
		{"different address", "['127.0.0.2:5432:80']", "", false},
		{"unrelated overlap", "['5555:80']", "services: {other: {image: alpine, ports: ['5555:80']}}\n", false},
		{"reset by override", "['5432:80']", "services: {existing: {ports: !reset []}}\n", false},
		{"replaced by override", "['5432:80']", "services: {existing: {ports: !override ['5433:80']}}\n", false},
	} {
		t.Run(test.name, func(t *testing.T) {
			dir := t.TempDir()
			base, output := filepath.Join(dir, "base.yaml"), filepath.Join(dir, "override.yaml")
			writeFixture(t, base, "services: {existing: {image: alpine, ports: "+test.ports+"}}\n")
			if test.override != "" {
				writeFixture(t, output, test.override)
			}
			preview, err := RunBatch(ComposeFiles{Base: base, Output: output}, "", requests, true)
			if test.conflict {
				if err == nil || !strings.Contains(err.Error(), "fixed published port 5432/tcp") {
					t.Fatalf("want conflict with existing port, got %v", err)
				}
			} else if err != nil || preview.Status != Planned {
				t.Fatalf("want a valid preview, got %+v, %v", preview, err)
			}
		})
	}
}

func writeBatchPreset(t *testing.T, catalog, id, service, compose, params, artifact, contents string) {
	t.Helper()
	dir := filepath.Join(catalog, id)
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	writeFixture(t, filepath.Join(dir, "preset.yaml"), fmt.Sprintf(
		"format_version: 1\nid: %s\ncompose: service.tmpl\n%sfiles:\n  config: {source: config.tmpl, path: %s}\n", id, params, artifact))
	writeFixture(t, filepath.Join(dir, "service.tmpl"), "services:\n  "+service+":\n    image: alpine\n"+compose)
	writeFixture(t, filepath.Join(dir, "config.tmpl"), contents)
}
