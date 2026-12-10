package preset

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDescribeMetadata(t *testing.T) {
	postgres := DescribeMetadata("postgres", "")
	if postgres.Category != "database" || postgres.Image == unavailable ||
		postgres.Ports != "127.0.0.1:5432:5432" || postgres.Healthcheck != "yes" {
		t.Fatalf("unexpected PostgreSQL metadata: %+v", postgres)
	}

	dir := t.TempDir()
	path := filepath.Join(dir, "custom")
	if err := os.Mkdir(path, 0o700); err != nil {
		t.Fatal(err)
	}
	manifest := "format_version: 1\nid: custom\ncategory: web\ncompose: compose.tmpl\n"
	const compose = `x-port: &http
  target: 80
  published: "8080"
  host_ip: "::1"
  protocol: tcp
x-test: &disabled [NONE]
services:
  custom:
    image: nginx:alpine
    ports:
      - *http
    healthcheck:
      test: *disabled
`
	write := func(name, contents string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(path, name), []byte(contents), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("preset.yaml", manifest)
	write("compose.tmpl", compose)
	want := Metadata{ID: "custom", Category: "web", Image: "nginx:alpine", Ports: "[::1]:8080:80/tcp", Healthcheck: "no"}
	if got := DescribeMetadata("custom", dir); got != want {
		t.Fatalf("metadata = %+v, want %+v", got, want)
	}

	write("preset.yaml", manifest+"parameters:\n  token: {type: string, default: synthetic-secret, secret: true}\n")
	write("compose.tmpl", "services:\n  custom:\n    image: '{{ .Params.token }}'\n")
	want = Metadata{ID: "custom", Category: "web", Image: unavailable, Ports: unavailable, Healthcheck: unavailable}
	if got := DescribeMetadata("custom", dir); got != want {
		t.Fatalf("unexpected metadata for a preset with a secret default: %+v", got)
	}
}
