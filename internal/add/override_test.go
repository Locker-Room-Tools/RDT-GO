package add

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rdt/internal/history"
	"rdt/internal/preset"
)

func TestAddToOverride(t *testing.T) {
	dir := t.TempDir()
	paths := ComposeFiles{
		Base: filepath.Join(dir, "compose.yaml"), Output: filepath.Join(dir, "compose.dev.yaml"),
	}
	base := "# original project\nx-apps: &apps {app: {image: nginx}}\nservices: *apps\n"
	override := "services:\n  # local settings\n  app:\n    environment: [DEBUG=1]\n"
	writeFixture(t, paths.Base, base)
	writeFixture(t, paths.Output, override)
	args := map[string]any{"config_dir": "./monitor"}
	config := filepath.Join(dir, "monitor", "prometheus.yml")

	var diff bytes.Buffer
	if err := runWithDiff(paths, "prometheus", "", args, true, &diff); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"+++ b/compose.dev.yaml", "+++ b/monitor/prometheus.yml"} {
		if !strings.Contains(diff.String(), want) {
			t.Fatalf("preview missing %q: %s", want, &diff)
		}
	}
	if strings.Contains(diff.String(), "+++ b/compose.yaml") || readFixture(t, paths.Output) != override {
		t.Fatal("preview edited the project")
	}
	requireMissing(t, config)

	if err := runWithDiff(paths, "prometheus", "", args, false, &diff); err != nil {
		t.Fatal(err)
	}
	if got := readFixture(t, paths.Base); got != base {
		t.Fatalf("base changed: %q", got)
	}

	output := readFixture(t, paths.Output)
	for _, want := range []string{"  # local settings\n  app:\n    environment: [DEBUG=1]\n", "source: \"./monitor/prometheus.yml\""} {
		if !strings.Contains(output, want) {
			t.Fatalf("override missing %q: %s", want, output)
		}
	}
	if !strings.Contains(readFixture(t, config), "scrape_configs:") {
		t.Fatal("generated config was not written where the override mounts it")
	}
}

func TestOverrideConflicts(t *testing.T) {
	for _, tc := range []struct {
		name, base, override, want string
	}{
		{"service in base", "x-apps: &apps {prometheus: {image: existing}}\nservices: *apps\n", "",
			`base Compose "compose.yaml": entry "prometheus" already exists`},
		{"resource in base", "services: {}\nvolumes: {prometheus-data: {}}\n", "",
			`base Compose "compose.yaml": entry "prometheus-data" already exists`},
		{"service in override", "services: {}\n", "services: {prometheus: {image: existing}}\n",
			`entry "prometheus" already exists`},
		{"base includes another file", "include: [other.yaml]\nservices: {}\n", "",
			"top-level include"},
		{"override includes another file", "services: {}\n", "include: [other.yaml]\nservices: {}\n",
			"top-level include"},
		{"override resets the services section", "services: {}\n", "services: !reset {}\n",
			`cannot add to a reset Compose section "services"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			paths := ComposeFiles{
				Base: filepath.Join(dir, "compose.yaml"), Output: filepath.Join(dir, "compose.dev.yaml"),
			}
			writeFixture(t, paths.Base, tc.base)
			if tc.override != "" {
				writeFixture(t, paths.Output, tc.override)
			}

			var diff bytes.Buffer
			for _, dryRun := range []bool{false, true} {
				err := runWithDiff(paths, "prometheus", "", nil, dryRun, &diff)
				if err == nil || !strings.Contains(err.Error(), tc.want) || diff.Len() != 0 {
					t.Fatalf("expected %q without diff, got %v and %q", tc.want, err, diff.String())
				}
			}

			requireMissing(t, filepath.Join(dir, "prometheus"))
			if got := readFixture(t, paths.Base); got != tc.base {
				t.Fatalf("base changed: %q", got)
			}
			if tc.override == "" {
				requireMissing(t, paths.Output)
			} else if readFixture(t, paths.Output) != tc.override {
				t.Fatal("override was changed")
			}
		})
	}
}

func TestOverrideRequiresDistinctFilesInSameDirectory(t *testing.T) {
	dir := t.TempDir()
	base := filepath.Join(dir, "compose.yaml")
	alias := filepath.Join(dir, "same-file.yaml")
	writeFixture(t, base, "services: {}\n")

	for _, tc := range []struct{ base, output, want string }{
		{base, base, "distinct Compose files"},
		{base, filepath.Join(t.TempDir(), "other.yaml"), "same project directory"},
		{filepath.Join(dir, "missing.yaml"), filepath.Join(dir, "compose.dev.yaml"), "does not exist"},
	} {
		if err := runWithDiff(ComposeFiles{Base: tc.base, Output: tc.output}, "redis", "", nil, false, &bytes.Buffer{}); err == nil ||
			!strings.Contains(err.Error(), tc.want) {
			t.Fatalf("expected %q, got %v", tc.want, err)
		}
	}

	if err := os.Link(base, alias); err != nil {
		t.Skipf("hard links unavailable: %v", err)
	}
	if err := runWithDiff(ComposeFiles{Base: base, Output: alias}, "redis", "", nil, false, &bytes.Buffer{}); err == nil ||
		!strings.Contains(err.Error(), "distinct Compose files") {
		t.Fatalf("expected same-file safety error, got %v", err)
	}
}

func TestOverrideRejectsPresetReplacingServices(t *testing.T) {
	base := composeSnapshot{name: "compose.yaml", data: []byte("services: {keep: {image: existing}}\n")}
	fragment := []byte("services: !override {new: {image: candidate}}\n")
	if _, _, err := mergeCompose(nil, fragment, &base, ""); err == nil ||
		!strings.Contains(err.Error(), "cannot use !reset or !override") {
		t.Fatalf("expected replacement directive error, got %v", err)
	}
}

func TestOverrideStopsIfBaseChangesAfterPlanning(t *testing.T) {
	dir := t.TempDir()
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()

	basePath := filepath.Join(dir, "compose.yaml")
	writeFixture(t, basePath, "services: {}\n")
	base, err := readCompose(root, "compose.yaml")
	if err != nil {
		t.Fatal(err)
	}

	newBase := "services: {redis: {image: different-writer}}\n"
	writeFixture(t, basePath, newBase)
	override := composeSnapshot{name: "compose.dev.yaml"}
	files := []preset.File{{Path: "custom/config", Data: []byte("config")}}

	if applied, err := apply(root, override, &base, []byte("override"), files, false, historyEntry(history.Add, override, 2, nil), writeOptions{}); applied || err == nil ||
		!strings.Contains(err.Error(), "changed while preparing the update") {
		t.Fatalf("expected stale base error, got %v", err)
	}

	if got := readFixture(t, basePath); got != newBase {
		t.Fatalf("base changed: %q", got)
	}
	requireMissing(t, filepath.Join(dir, override.name))
	requireMissing(t, filepath.Join(dir, "custom"))
	requireMissing(t, filepath.Join(dir, lockName))
}
