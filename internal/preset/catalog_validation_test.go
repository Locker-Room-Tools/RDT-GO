package preset

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestValidateCatalogChecksSourcesWithoutParameterValues(t *testing.T) {
	const manifest = localManifest + `parameters:
  image: {type: string, required: true}
files:
  config:
    source: config.tmpl
    path: config/app.yaml
    when: '{{ .Params.image }}'
`
	dir := localPreset(t, manifest, "services: {app: {image: '{{ .Params.image }}'}}")
	if err := os.Mkdir(filepath.Join(dir, "notes"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "local", "config.tmpl"), []byte("{{ .Params.image }}"), 0o600); err != nil {
		t.Fatal(err)
	}
	if ids, err := ValidateCatalog(dir); err != nil || !slices.Equal(ids, []string{"local"}) {
		t.Fatalf("validation failed before parameter assignment: %v, %v", ids, err)
	}

	// A broken second preset must prevent registration of the entire catalog.
	if err := os.Mkdir(filepath.Join(dir, "other"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "other", "preset.yaml"), []byte(localManifest), 0o600); err != nil {
		t.Fatal(err)
	}
	if ids, err := ValidateCatalog(dir); err == nil || !strings.Contains(err.Error(), "other") || len(ids) != 0 {
		t.Fatalf("partial catalog accepted: %v, %v", ids, err)
	}
}

func TestValidateCatalogRejectsInvalidTemplates(t *testing.T) {
	for _, tc := range []struct{ name, compose, extra, want string }{
		{"compose", "{{", "", "invalid Compose template"},
		{"missing source", "ok", "source: missing.tmpl, path: app", "file \"config\""},
		{"escape", "ok", "source: service.tmpl, path: ../app", "invalid output path"},
		{"path syntax", "ok", "source: service.tmpl, path: '{{'", "output path for file"},
		{"condition", "ok", "source: service.tmpl, path: app, when: '{{'", "condition for file"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			manifest := localManifest
			if tc.extra != "" {
				manifest += "files: {config: {" + tc.extra + "}}\n"
			}
			dir := localPreset(t, manifest, tc.compose)
			if _, err := ValidateCatalog(dir); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("expected %q, got %v", tc.want, err)
			}
		})
	}
}
