package preset

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestListLocalCatalog(t *testing.T) {
	dir := localPreset(t, localManifest, "")
	for _, name := range []string{"zeta", "alpha", "notes", "invalid_ID", "folder-marker"} {
		if err := os.Mkdir(filepath.Join(dir, name), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"zeta", "alpha", "invalid_ID"} {
		if err := os.WriteFile(filepath.Join(dir, name, "preset.yaml"), []byte(localManifest), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Mkdir(filepath.Join(dir, "folder-marker", "preset.yaml"), 0o700); err != nil {
		t.Fatal(err)
	}

	ids, err := List(dir)
	if err != nil || !slices.Equal(ids, []string{"alpha", "local", "zeta"}) {
		t.Fatalf("unexpected local catalog: %v, %v", ids, err)
	}
}

func TestDiscoveryRejectsManifestOutsidePreset(t *testing.T) {
	dir := localPreset(t, localManifest, "")
	escaped := filepath.Join(dir, "escaped")
	if err := os.Mkdir(escaped, 0o700); err != nil {
		t.Fatal(err)
	}
	data := strings.Replace(localManifest, "id: local", "id: escaped", 1)
	if err := os.WriteFile(filepath.Join(dir, "outside.yaml"), []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("../outside.yaml", filepath.Join(escaped, "preset.yaml")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}

	ids, err := List(dir)
	if err != nil || !slices.Equal(ids, []string{"local"}) {
		t.Fatalf("unexpected local catalog: %v, %v", ids, err)
	}
	if _, err := Describe("escaped", dir); err == nil || !strings.Contains(err.Error(), "cannot read preset.yaml") {
		t.Fatalf("expected escaped manifest to be rejected, got %v", err)
	}
}
