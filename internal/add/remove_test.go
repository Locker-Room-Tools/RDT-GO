package add

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestRemovePreservesOtherProjectContent(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "compose.yaml")
	config := filepath.Join(dir, "existing.conf")
	env := filepath.Join(dir, ".env")
	const entry = `  cache:
    image: redis:8-alpine
    environment: {TOKEN: synthetic-embedded-secret}
    volumes: [cache-data:/data]
`
	const original = `# project settings
x-common: &common
  restart: unless-stopped
services:
` + entry + `  # app comment
  app:
    <<: *common
    image: ${APP_IMAGE}
    depends_on: [cache]
volumes:
  cache-data: {}
`
	writeFixture(t, path, original)
	writeFixture(t, config, "keep config\n")
	writeFixture(t, env, "TOKEN=leave-this-alone\n")

	paths := ComposeFiles{Output: path}
	plan, err := Remove(paths, "cache", true)
	if err != nil {
		t.Fatal(err)
	}
	if plan.Status != Planned || plan.Scope != "compose" || plan.ServicePresent ||
		!slices.Equal(plan.Dependents, []string{"app"}) || !strings.Contains(plan.Diff, "-[redacted]") ||
		strings.Contains(plan.Diff, "synthetic-embedded-secret") {
		t.Fatalf("unexpected removal plan: %+v", plan)
	}
	if text := readFixture(t, path); text != original {
		t.Fatalf("preview changed Compose: %s", text)
	}

	result, err := Remove(paths, "cache", false)
	if err != nil || result.Status != Applied || result.Diff != "" {
		t.Fatalf("unexpected apply result: %+v, %v", result, err)
	}
	for name, want := range map[string]string{
		path: strings.Replace(original, entry, "", 1), config: "keep config\n", env: "TOKEN=leave-this-alone\n",
	} {
		if text := readFixture(t, name); text != want {
			t.Errorf("%s changed unexpectedly:\n%s", name, text)
		}
	}
}

func TestRemoveUsesBaseAndOverride(t *testing.T) {
	dir := t.TempDir()
	base := filepath.Join(dir, "compose.yaml")
	overlay := filepath.Join(dir, "override.yaml")
	const baseText = `services:
  cache: {image: redis:8}
  app: {image: alpine:3, depends_on: [cache]}
  worker: {image: alpine:3, depends_on: [cache]}
  monitor: {image: alpine:3, depends_on: {cache: {condition: service_started}}}
`
	const overlayText = `services:
  cache:
    image: redis:8-alpine
  app:
    depends_on: !reset []
  monitor:
    depends_on: {cache: !reset null}
  another:
    image: alpine:3
    depends_on:
      cache: {condition: service_started}
`
	writeFixture(t, base, baseText)
	writeFixture(t, overlay, overlayText)

	result, err := Remove(ComposeFiles{Base: base, Output: overlay}, "cache", false)
	if err != nil || result.Status != Applied || result.Scope != "override" || !result.ServicePresent ||
		!slices.Equal(result.Dependents, []string{"another", "worker"}) {
		t.Fatalf("expected the base service and effective dependents to remain: %+v, %v", result, err)
	}
	if got := readFixture(t, base); got != baseText {
		t.Fatalf("base was changed: %s", got)
	}
	want := strings.Replace(overlayText, "  cache:\n    image: redis:8-alpine\n", "", 1)
	if got := readFixture(t, overlay); got != want {
		t.Fatalf("unexpected override: %s", got)
	}
}

func TestRemoveHonorsAReplacingOverride(t *testing.T) {
	dir := t.TempDir()
	base := filepath.Join(dir, "compose.yaml")
	overlay := filepath.Join(dir, "override.yaml")
	writeFixture(t, base, "services: {app: {image: alpine:3}}\n")
	writeFixture(t, overlay, "services: !override {app: {image: alpine:3}, worker: {image: alpine:3}}\n")

	result, err := Remove(ComposeFiles{Base: base, Output: overlay}, "app", false)
	if err != nil || result.Status != Applied || result.ServicePresent {
		t.Fatalf("the overriding services mapping should still hide the base service: %+v, %v", result, err)
	}
	if got := readFixture(t, overlay); got != "services: !override {worker: {image: alpine:3}}\n" {
		t.Fatalf("unexpected override: %s", got)
	}
}

func TestRemoveServiceLayouts(t *testing.T) {
	for _, test := range []struct {
		name, original, want string
	}{
		{
			"last block entry with CRLF and BOM",
			"\ufeffservices: # services\r\n  app: {image: alpine:3}\r\n# footer\r\n...\r\n",
			"\ufeffservices: # services\r\n  {}\r\n# footer\r\n...\r\n",
		},
		{
			"first flow entry",
			"services: {app: {image: alpine:3}, worker: {image: alpine:3}}\n",
			"services: {worker: {image: alpine:3}}\n",
		},
		{
			"last flow entry with a nested quoted delimiter",
			"services: {worker: {image: alpine:3}, app: {environment: {TOKEN: 'secret}value'}}}\n",
			"services: {worker: {image: alpine:3}, }\n",
		},
		{
			"only flow entry",
			"{services: {app: {image: alpine:3}}, volumes: {keep: {}}}\n",
			"{services: {}, volumes: {keep: {}}}\n",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "compose.yaml")
			writeFixture(t, path, test.original)
			if _, err := Remove(ComposeFiles{Output: path}, "app", false); err != nil {
				t.Fatal(err)
			}
			if got := readFixture(t, path); got != test.want {
				t.Errorf("Compose = %q, want %q", got, test.want)
			}
		})
	}
}

func TestRemoveRejectsIndirectOrSharedEntries(t *testing.T) {
	for _, test := range []struct {
		name, original, want string
	}{
		{"inherited", "x-services: &defaults\n  app: {image: alpine:3}\nservices:\n  <<: *defaults\n", "explicit entry"},
		{"shared anchor", "services:\n  app: &app {image: alpine:3}\n  worker: *app\n", "anchors are shared"},
		{"include", "include: [another.yaml]\nservices:\n  app: {image: alpine:3}\n", "top-level include"},
	} {
		t.Run(test.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "compose.yaml")
			writeFixture(t, path, test.original)
			if _, err := Remove(ComposeFiles{Output: path}, "app", false); err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("expected %q, got %v", test.want, err)
			}
			if got := readFixture(t, path); got != test.original {
				t.Fatalf("failed removal changed Compose: %s", got)
			}
		})
	}
}
