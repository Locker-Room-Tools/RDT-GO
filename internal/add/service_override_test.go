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

func TestOverrideServiceReplacesOnlySelectedFields(t *testing.T) {
	for _, tc := range []struct {
		name, original, expected string
		changes                  ServiceOverride
	}{
		{
			name: "image only",
			original: "services:\n  app:\n    image: 'image-secret' # comment-secret\n" +
				"    ports: ['9000:80']\n  other: {image: sibling-secret}\n",
			expected: "services:\n  app:\n    image: nginx:alpine # comment-secret\n" +
				"    ports: ['9000:80']\n  other: {image: sibling-secret}\n",
			changes: ServiceOverride{Image: "nginx:alpine"},
		},
		{
			name: "ports only",
			original: "services:\n  app:\n    image: image-secret\n    ports:\n" +
				"      - target: 80\n        published: '8090' # port-secret\n" +
				"\n    # restart-secret\n    restart: always\n",
			expected: "services:\n  app:\n    image: image-secret\n    ports: !reset []\n" +
				"\n    # restart-secret\n    restart: always\n",
			changes: ServiceOverride{ClearPorts: true},
		},
		{
			name: "trailing standalone comments indented as port entries",
			original: "services:\n  app:\n    ports:\n      - '80:80'\n" +
				"      # keep this restart-secret comment\n\n        # also keep this secret comment\n    restart: always\n",
			expected: "services:\n  app:\n    ports: !reset []\n" +
				"      # keep this restart-secret comment\n\n        # also keep this secret comment\n    restart: always\n",
			changes: ServiceOverride{ClearPorts: true},
		},
		{
			name: "trailing comment after literal port item",
			original: "services:\n  app:\n    ports:\n      - |-\n        80:80\n" +
				"      # keep this restart-secret comment\n    restart: always\n",
			expected: "services:\n  app:\n    ports: !reset []\n" +
				"      # keep this restart-secret comment\n    restart: always\n",
			changes: ServiceOverride{ClearPorts: true},
		},
		{
			name: "folded image with explicit indentation and a trailing comment",
			original: "services:\n  app:\n    image: >2-\n        old-secret\n" +
				"      # image scalar data\n     # keep this comment-secret\n    restart: always\n",
			expected: "services:\n  app:\n    image: nginx:alpine\n" +
				"     # keep this comment-secret\n    restart: always\n",
			changes: ServiceOverride{Image: "nginx:alpine"},
		},
		{
			name: "flow with tags, inline bytes, Unicode and no newline",
			original: "services: {app: {image: old-secret, environment: {TOKEN: 'sëcret'}, " +
				"ports: !override ['9000:80']}, other: {image: sibling-secret}}",
			expected: "services: {app: {image: 'nginx:alpine', environment: {TOKEN: 'sëcret'}, " +
				"ports: !reset []}, other: {image: sibling-secret}}",
			changes: ServiceOverride{Image: "nginx:alpine", ClearPorts: true},
		},
		{
			name: "mixed with BOM and CRLF",
			original: "\ufeffservices:\r\n  app:\r\n    # image-secret\r\n    image: old-secret\r\n" +
				"    restart: always\r\n",
			expected: "\ufeffservices:\r\n  app:\r\n    ports: !reset []\r\n    # image-secret\r\n" +
				"    image: nginx:alpine\r\n    restart: always\r\n",
			changes: ServiceOverride{Image: "nginx:alpine", ClearPorts: true},
		},
		{
			name:     "block field before a new service and document end",
			original: "services:\n  app:\n    ports:\n    - '9000:80'\n  other: {image: sibling-secret}\n... # marker-secret\n",
			expected: "services:\n  app:\n    ports: !reset []\n  other: {image: sibling-secret}\n... # marker-secret\n",
			changes:  ServiceOverride{ClearPorts: true},
		},
		{
			name:     "indentless sequence with comment and absent image",
			original: "services:\n  app:\n    ports: # comment-secret\n    - '9000:80'\n",
			expected: "services:\n  app:\n    image: nginx:alpine\n    ports: # comment-secret\n      !reset []\n",
			changes:  ServiceOverride{Image: "nginx:alpine", ClearPorts: true},
		},
		{
			name:     "folded image with a comment and hash-prefixed scalar data",
			original: "services:\n  app:\n    image: >- # comment-secret\n      image-secret\n      # scalar-secret\n    restart: always\n",
			expected: "services:\n  app:\n    image: nginx:alpine # comment-secret\n    restart: always\n",
			changes:  ServiceOverride{Image: "nginx:alpine"},
		},
		{
			name:     "last block field before a document marker",
			original: "services:\n  app:\n    image: old-secret\n... # marker-secret\n",
			expected: "services:\n  app:\n    image: nginx:alpine\n... # marker-secret\n",
			changes:  ServiceOverride{Image: "nginx:alpine"},
		},
		{
			name:     "empty value",
			original: "services:\n  app:\n    image: # comment-secret\n",
			expected: "services:\n  app:\n    image: nginx:alpine # comment-secret\n",
			changes:  ServiceOverride{Image: "nginx:alpine"},
		},
		{
			name:     "explicit field takes precedence over merge",
			original: "x-template: &shared {image: inherited-secret}\nservices: {app: {<<: *shared, image: old-secret}}\n",
			expected: "x-template: &shared {image: inherited-secret}\nservices: {app: {<<: *shared, image: 'nginx:alpine'}}\n",
			changes:  ServiceOverride{Image: "nginx:alpine"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			paths := ComposeFiles{Base: filepath.Join(dir, "compose.yaml"), Output: filepath.Join(dir, "compose.prod.yaml")}
			base := "services: {app: {image: nginx, ports: ['8080:80']}}\n"
			writeFixture(t, paths.Base, base)
			writeFixture(t, paths.Output, tc.original)
			other := filepath.Join(dir, ".env")
			writeFixture(t, other, "PASSWORD=neighbor-secret\n")

			if _, err := OverrideService(paths, "app", tc.changes, false); err == nil ||
				!strings.Contains(err.Error(), "already exists") {
				t.Fatalf("want conflict by default, got %v", err)
			}
			tc.changes.Replace = true
			preview, err := OverrideService(paths, "app", tc.changes, true)
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(preview.Diff, "secret") || strings.Contains(preview.Diff, "sëcret") ||
				strings.Contains(preview.Diff, "9000:80") || strings.Contains(preview.Diff, "'8090'") ||
				!strings.Contains(preview.Diff, "-[redacted]") {
				t.Fatalf("unsafe preview: %q", preview.Diff)
			}
			for _, value := range []string{tc.changes.Image, "!reset []"} {
				if value != "" && (value != "!reset []" || tc.changes.ClearPorts) && !strings.Contains(preview.Diff, value) {
					t.Fatalf("preview missing %q in %q", value, preview.Diff)
				}
			}
			if preview.Status != Planned || readFixture(t, paths.Output) != tc.original {
				t.Fatalf("unexpected preview status or write: %v", preview.Status)
			}

			applied, err := OverrideService(paths, "app", tc.changes, false)
			if err != nil {
				t.Fatal(err)
			}
			if applied.Status != Applied || readFixture(t, paths.Output) != tc.expected {
				t.Fatalf("want %q, got %q with status %v", tc.expected, readFixture(t, paths.Output), applied.Status)
			}
			if readFixture(t, paths.Base) != base || readFixture(t, other) != "PASSWORD=neighbor-secret\n" {
				t.Fatal("apply changed a neighboring file")
			}
		})
	}
}

func TestOverrideServiceRejectsUnsafeReplacement(t *testing.T) {
	for _, tc := range []struct {
		name, override string
	}{
		{"inherited image", "x-template: &shared {image: nginx}\nservices: {app: {<<: *shared}}\n"},
		{"inherited service", "x-template: &shared {app: {image: nginx}}\nservices: {<<: *shared}\n"},
		{"shared service", "services: {app: &shared {image: nginx}, other: *shared}\n"},
		{"shared image", "services: {app: {image: &shared nginx}, other: {image: *shared}}\n"},
		{"aliased image", "x-image: &shared nginx\nservices: {app: {image: *shared}}\n"},
		{"shared port item", "services: {app: {image: old, ports: [&shared '8080:80']}, other: {ports: [*shared]}}\n"},
		{"duplicate keys", "services: {app: {image: nginx, image: other}}\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			paths := ComposeFiles{Base: filepath.Join(dir, "compose.yaml"), Output: filepath.Join(dir, "compose.prod.yaml")}
			writeFixture(t, paths.Base, "services: {app: {image: nginx}}\n")
			writeFixture(t, paths.Output, tc.override)

			result, err := OverrideService(paths, "app", ServiceOverride{Image: "nginx:alpine", ClearPorts: true, Replace: true}, false)
			if err == nil || result.Diff != "" || readFixture(t, paths.Output) != tc.override {
				t.Fatalf("want an error without a write, got %v and %+v", err, result)
			}
		})
	}
}
