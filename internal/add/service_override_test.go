package add

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"
)

func TestOverrideServicePreservesFiles(t *testing.T) {
	dir := t.TempDir()
	paths := ComposeFiles{Base: filepath.Join(dir, "compose.yaml"), Output: filepath.Join(dir, "compose.prod.yaml")}
	base := "x-apps: &apps {app: {image: nginx, ports: [\"8080:80\"]}}\nservices: *apps\n"
	override := "services:\n  app: &local_settings\n    # existing settings\n    restart: always\n"
	writeFixture(t, paths.Base, base)
	writeFixture(t, paths.Output, override)
	changes := ServiceOverride{Image: "nginx:alpine", ClearPorts: true}

	var diff bytes.Buffer
	if err := overrideWithDiff(paths, "app", changes, true, &diff); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"+++ b/compose.prod.yaml", "+    image: nginx:alpine", "+    ports: !reset []"} {
		if !strings.Contains(diff.String(), want) {
			t.Fatalf("preview missing %q: %s", want, &diff)
		}
	}
	if readFixture(t, paths.Output) != override || readFixture(t, paths.Base) != base {
		t.Fatal("preview edited the project")
	}

	if err := overrideWithDiff(paths, "app", changes, false, &diff); err != nil {
		t.Fatal(err)
	}

	got := readFixture(t, paths.Output)
	for _, want := range []string{"  app: &local_settings\n", "    image: nginx:alpine\n", "    ports: !reset []\n", "    # existing settings\n    restart: always\n"} {
		if !strings.Contains(got, want) {
			t.Fatalf("override missing %q: %s", want, got)
		}
	}
	if readFixture(t, paths.Base) != base {
		t.Fatal("base changed")
	}

	if err := overrideWithDiff(paths, "app", changes, false, &diff); err == nil ||
		!strings.Contains(err.Error(), `entry "image" already exists`) || readFixture(t, paths.Output) != got {
		t.Fatalf("expected a conflict with the already overridden image, got %v", err)
	}
}

func TestOverrideServiceRejectsUnsafeTargets(t *testing.T) {
	for _, tc := range []struct {
		name, service, override, want string
	}{
		{"missing service", "unknown", "", "does not exist in base Compose"},
		{"aliased override service", "app", "x-shared: &settings {restart: always}\nservices: {app: *settings}\n", "cannot safely extend"},
		{"shared override service", "app", "services: {app: &settings {restart: always}, other: *settings}\n", "cannot safely extend"},
		{"inherited image", "app", "x-image: &settings {image: nginx}\nservices: {app: {<<: *settings}}\n", `entry "image" already exists`},
		{"include", "app", "include: [other.yaml]\nservices: {}\n", "top-level include"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			paths := ComposeFiles{Base: filepath.Join(dir, "compose.yaml"), Output: filepath.Join(dir, "compose.prod.yaml")}
			base := "services: {app: {image: nginx}}\n"
			writeFixture(t, paths.Base, base)
			if tc.override != "" {
				writeFixture(t, paths.Output, tc.override)
			}

			var diff bytes.Buffer
			err := overrideWithDiff(paths, tc.service, ServiceOverride{Image: "nginx:alpine"}, false, &diff)
			if err == nil || !strings.Contains(err.Error(), tc.want) || diff.Len() != 0 {
				t.Fatalf("want %q, got %v and %q", tc.want, err, diff.String())
			}

			if tc.override == "" {
				requireMissing(t, paths.Output)
			} else if readFixture(t, paths.Output) != tc.override {
				t.Fatal("override changed after error")
			}
			if readFixture(t, paths.Base) != base {
				t.Fatal("base changed after error")
			}
		})
	}
}

func overrideWithDiff(paths ComposeFiles, service string, changes ServiceOverride, dryRun bool, diff *bytes.Buffer) error {
	result, err := OverrideService(paths, service, changes, dryRun)
	diff.WriteString(result.Diff)
	return err
}
