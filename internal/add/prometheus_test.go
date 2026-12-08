package add

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestPrometheusURLs(t *testing.T) {
	const base = `x-monitoring: &monitoring
  image: 'prom/prometheus:${TAG:-v3}'
  command: --web.listen-address ":9191"
services:
  metrics:
    <<: *monitoring
  another:
    image: prom/prometheus:v3
`
	for _, tc := range []struct {
		name, override string
		want           []string
		wantErr        string
	}{
		{name: "inherited fields", want: []string{"http://another:9090", "http://metrics:9191"}},
		{
			name:     "interpolated config path",
			override: "services:\n  metrics: {command: ['--config.file=${CONFIG_PATH:-/etc/prometheus/prometheus.yml}']}\n",
			want:     []string{"http://another:9090", "http://metrics:9090"},
		},
		{
			name:     "separate interpolated config path and literal listen flag",
			override: "services:\n  metrics: {command: [--config.file, '${CONFIG_PATH}', '--web.listen-address=:9292']}\n",
			want:     []string{"http://another:9090", "http://metrics:9292"},
		},
		{
			name:     "reset fields",
			override: "services:\n  metrics: {command: !reset null}\n  another: {image: !reset null}\n",
			want:     []string{"http://metrics:9090"},
		},
		{
			name:     "replace services",
			override: "services: !override\n  monitoring: {image: 'registry.example:5000/prometheus@sha256:0123'}\n",
			want:     []string{"http://monitoring:9090"},
		},
		{name: "reset services", override: "services: !reset {}\n"},
		{name: "include rejected with base", override: "include: [external.yaml]\n", wantErr: "--base cannot check Compose files with a top-level include"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			paths := ComposeFiles{Base: filepath.Join(dir, "compose.yaml"), Output: filepath.Join(dir, "override.yaml")}
			writeFixture(t, paths.Base, base)
			if tc.override != "" {
				writeFixture(t, paths.Output, tc.override)
			}
			got, err := PrometheusURLs(paths)
			if tc.wantErr != "" {
				if err == nil || err.Error() != tc.wantErr {
					t.Fatalf("error = %v, want %q", err, tc.wantErr)
				}
			} else if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(got, tc.want) {
				t.Fatalf("URLs = %v, want %v", got, tc.want)
			}
		})
	}

	t.Run("symlink targets are ignored", func(t *testing.T) {
		dir := t.TempDir()
		original := filepath.Join(dir, "base.yaml")
		link := filepath.Join(dir, "compose.yaml")
		writeFixture(t, original, base)
		if err := os.Symlink(original, link); err != nil {
			t.Skipf("symlink unavailable: %v", err)
		}
		if got, err := PrometheusURLs(ComposeFiles{Output: link}); len(got) != 0 || err == nil || errors.Is(err, ErrIncompletePrometheusDiscovery) {
			t.Fatalf("expected a project error for a symlink, got %v, %v", got, err)
		}
	})
}

func TestPrometheusURLsIncomplete(t *testing.T) {
	const metrics = "services:\n  metrics: {image: prom/prometheus:v3}\n"
	for _, tc := range []struct {
		name, compose string
	}{
		{"include", "include: [extra.yaml]\n" + metrics},
		{"interpolated listen argument", metrics + "  other: {image: prom/prometheus:v3, command: ['${LISTEN_FLAG:---web.listen-address=:9191}']}\n"},
		{"interpolated flag name", metrics + "  other: {image: prom/prometheus:v3, command: ['--web.${LISTEN_FLAG:-listen-address}=:9191']}\n"},
		{"interpolated command", metrics + "  other: {image: prom/prometheus:v3, command: '$PROMETHEUS_COMMAND'}\n"},
		{"scalar interpolation can split into flags", metrics + "  other: {image: prom/prometheus:v3, command: '--config.file=${CONFIG_PATH}'}\n"},
		{"interpolated listen port", metrics + "  other: {image: prom/prometheus:v3, command: ['--web.listen-address=:${PORT:-9191}']}\n"},
		{"malformed listen port", metrics + "  other: {image: prom/prometheus:v3, command: [--web.listen-address, ':invalid']}\n"},
		{"missing listen address", metrics + "  other: {image: prom/prometheus:v3, command: --web.listen-address}\n"},
		{"interpolated image repository", metrics + "  other: {image: '${IMAGE:-prom/prometheus:v3}'}\n"},
		{"service inheritance", metrics + "  other: {extends: {service: metrics}}\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "compose.yaml")
			writeFixture(t, path, tc.compose)
			got, err := PrometheusURLs(ComposeFiles{Output: path})
			if len(got) != 0 || !errors.Is(err, ErrIncompletePrometheusDiscovery) {
				t.Fatalf("expected incomplete discovery with no candidates, got %v, %v", got, err)
			}
		})
	}
}
