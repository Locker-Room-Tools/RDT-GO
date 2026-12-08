package add

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestPrometheusURLs(t *testing.T) {
	const base = `x-monitoring: &monitoring
  image: prom/prometheus:v3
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
	}{
		{name: "inherited fields", want: []string{"http://another:9090", "http://metrics:9191"}},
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
		{name: "include cannot be inspected", override: "include: [external.yaml]\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			paths := ComposeFiles{Base: filepath.Join(dir, "compose.yaml"), Output: filepath.Join(dir, "override.yaml")}
			writeFixture(t, paths.Base, base)
			if tc.override != "" {
				writeFixture(t, paths.Output, tc.override)
			}
			if got := PrometheusURLs(paths); !slices.Equal(got, tc.want) {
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
		if got := PrometheusURLs(ComposeFiles{Output: link}); len(got) != 0 {
			t.Fatalf("discovered candidates through a symlink: %v", got)
		}
	})
}
