package teamcatalog_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"rdt/internal/preset"
	"rdt/internal/teamcatalog"
)

func TestLocalCatalogRegistrationPersistsInItsUserConfig(t *testing.T) {
	firstConfig, secondConfig := t.TempDir(), t.TempDir()
	setLocalCatalogConfig(t, firstConfig)
	if entries, err := teamcatalog.List(); err != nil || len(entries) != 0 {
		t.Fatalf("new registry = %v, %v", entries, err)
	}

	checkout := t.TempDir()
	source := filepath.Join(checkout, "team presets")
	writeLocalRegistryPreset(t, source, "redis")
	t.Chdir(checkout)
	entry, err := teamcatalog.AddLocal("company", "team presets")
	if err != nil {
		t.Fatal(err)
	}
	canonical, err := filepath.EvalSymlinks(source)
	if err != nil {
		t.Fatal(err)
	}
	if want := (teamcatalog.Entry{Name: "company", Path: canonical}); entry != want {
		t.Fatalf("registration = %+v, want %+v", entry, want)
	}
	registry := localRegistryDirectory(t)
	data, err := os.ReadFile(filepath.Join(registry, "company.json"))
	if err != nil {
		t.Fatal(err)
	}
	var persisted teamcatalog.Entry
	if err := json.Unmarshal(data, &persisted); err != nil || persisted != entry {
		t.Fatalf("persisted registration = %+v, %v", persisted, err)
	}
	t.Chdir(t.TempDir())

	setLocalCatalogConfig(t, secondConfig)
	requireRegistryError(t, "not registered", func() error {
		_, err := teamcatalog.Get("company")
		return err
	})
	if entries, err := teamcatalog.List(); err != nil || len(entries) != 0 {
		t.Fatalf("second user's registry = %v, %v", entries, err)
	}
	setLocalCatalogConfig(t, firstConfig)
	if got, err := teamcatalog.Get("company"); err != nil || got != entry {
		t.Fatalf("registration after changing directories = %+v, %v", got, err)
	}

	otherSource := t.TempDir()
	writeLocalRegistryPreset(t, otherSource, "cache")
	requireRegistryError(t, "already registered", func() error {
		_, err := teamcatalog.AddLocal("company", otherSource)
		return err
	})
	if got, err := teamcatalog.Get("company"); err != nil || got != entry {
		t.Fatalf("duplicate registration changed original source: %+v, %v", got, err)
	}
	if err := teamcatalog.Remove(t.Context(), "company"); err != nil {
		t.Fatal(err)
	}
	if entries, err := teamcatalog.List(); err != nil || len(entries) != 0 {
		t.Fatalf("registry after unregistering = %v, %v", entries, err)
	}
	requireRegistryError(t, "not registered", func() error {
		return teamcatalog.Remove(t.Context(), "company")
	})
	if _, err := os.Stat(filepath.Join(source, "redis", "preset.yaml")); err != nil {
		t.Fatalf("unregistering changed the source: %v", err)
	}
}

func TestLocalCatalogRejectsInvalidRegistrations(t *testing.T) {
	setLocalCatalogConfig(t, t.TempDir())
	valid := t.TempDir()
	writeLocalRegistryPreset(t, valid, "cache")
	incomplete := t.TempDir()
	writeLocalRegistryPreset(t, incomplete, "redis")
	if err := os.Remove(filepath.Join(incomplete, "redis", "compose.yaml.tmpl")); err != nil {
		t.Fatal(err)
	}

	tests := []struct{ label, name, path string }{
		{"reserved name", "builtin", valid},
		{"path in name", "../escape", valid},
		{"invalid character", "team name", valid},
		{"empty source", "empty", ""},
		{"missing source", "missing", filepath.Join(valid, "missing")},
		{"file source", "file", filepath.Join(valid, "cache", "preset.yaml")},
		{"empty catalog", "no-presets", t.TempDir()},
		{"missing template", "incomplete", incomplete},
	}
	for _, test := range tests {
		t.Run(test.label, func(t *testing.T) {
			if _, err := teamcatalog.AddLocal(test.name, test.path); err == nil {
				t.Fatal("invalid catalog was registered")
			}
		})
	}
	if entries, err := teamcatalog.List(); err != nil || len(entries) != 0 {
		t.Fatalf("invalid requests left registrations: %v, %v", entries, err)
	}
	if _, err := teamcatalog.Get("../escape"); err == nil {
		t.Fatal("lookup accepted a path outside the registry")
	}
	if err := teamcatalog.Remove(t.Context(), "../escape"); err == nil {
		t.Fatal("removal accepted a path outside the registry")
	}
	requireRegistryError(t, "not registered", func() error {
		return teamcatalog.Remove(t.Context(), "missing")
	})
}

func TestLocalCatalogDiscoveryResolvesNamespacesAndSkipsMissingSources(t *testing.T) {
	setLocalCatalogConfig(t, t.TempDir())
	active, stale := t.TempDir(), filepath.Join(t.TempDir(), "catalog")
	writeLocalRegistryPreset(t, active, "redis")
	writeLocalRegistryPreset(t, stale, "cache")
	for _, registration := range []struct{ name, path string }{{"moved", stale}, {"company", active}} {
		if _, err := teamcatalog.AddLocal(registration.name, registration.path); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Rename(stale, stale+"-moved"); err != nil {
		t.Fatal(err)
	}

	ids, err := teamcatalog.PresetIDs("")
	if err != nil || !slices.IsSorted(ids) || !slices.Contains(ids, "redis") ||
		!slices.Contains(ids, "company/redis") || slices.Contains(ids, "moved/cache") {
		t.Fatalf("default discovery = %v, %v", ids, err)
	}
	if ids, err := teamcatalog.PresetIDs(active); err != nil || !slices.Equal(ids, []string{"redis"}) {
		t.Fatalf("explicit directory discovery = %v, %v", ids, err)
	}
	if _, err := teamcatalog.PresetIDs(stale); err == nil {
		t.Fatal("discovery silently accepted a missing explicit directory")
	}

	if id, dir, err := teamcatalog.Resolve("redis", active); err != nil || id != "redis" || dir != active {
		t.Fatalf("unqualified ID with explicit source = %q, %q, %v", id, dir, err)
	}
	id, dir, err := teamcatalog.Resolve("company/redis", "")
	if err != nil {
		t.Fatal(err)
	}
	result, err := preset.Render(id, dir, nil)
	if err != nil || !strings.Contains(string(result.Compose), "image: alpine:3") {
		t.Fatalf("rendered the wrong catalog: %s, %v", result.Compose, err)
	}
	for _, test := range []struct{ id, dir, message string }{
		{"company/redis/extra", "", "invalid namespaced preset"},
		{"company/redis", active, "cannot be used with --preset-dir"},
		{"other/redis", "", "not registered"},
		{"moved/cache", "", "unavailable or has moved"},
	} {
		requireRegistryError(t, test.message, func() error {
			_, _, err := teamcatalog.Resolve(test.id, test.dir)
			return err
		})
	}
}

func TestLocalCatalogListsValidEntriesAlongsideDamagedRegistrations(t *testing.T) {
	setLocalCatalogConfig(t, t.TempDir())
	source := t.TempDir()
	writeLocalRegistryPreset(t, source, "cache")
	good, err := teamcatalog.AddLocal("company", source)
	if err != nil {
		t.Fatal(err)
	}
	registry := localRegistryDirectory(t)
	for filename, data := range map[string]string{
		"malformed.json": `{"name":`,
		"relative.json":  `{"name":"relative","path":"./catalog"}`,
		"mismatch.json":  `{"name":"other","path":"/catalog"}`,
		"builtin.json":   "ignored reserved name",
		"notes.txt":      "ignored unrelated file",
	} {
		if err := os.WriteFile(filepath.Join(registry, filename), []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Mkdir(filepath.Join(registry, "directory.json"), 0o700); err != nil {
		t.Fatal(err)
	}
	entries, err := teamcatalog.List()
	if err == nil || !slices.Equal(entries, []teamcatalog.Entry{good}) {
		t.Fatalf("listing with a damaged registry = %v, %v", entries, err)
	}
	for _, name := range []string{"malformed", "relative", "mismatch", "directory"} {
		if !strings.Contains(err.Error(), name) {
			t.Errorf("listing did not report damaged entry %q: %v", name, err)
		}
	}
	ids, err := teamcatalog.PresetIDs("")
	if err != nil || !slices.Contains(ids, "company/cache") {
		t.Fatalf("damaged registrations prevented unrelated discovery: %v, %v", ids, err)
	}
	requireRegistryError(t, "invalid catalog registration", func() error {
		_, err := teamcatalog.Get("relative")
		return err
	})
	if err := teamcatalog.Remove(t.Context(), "relative"); err != nil {
		t.Fatalf("remove malformed registration: %v", err)
	}
	requireRegistryError(t, "must be a regular file", func() error {
		return teamcatalog.Remove(t.Context(), "directory")
	})
	if _, err := os.Stat(filepath.Join(registry, "directory.json")); err != nil {
		t.Fatalf("removing a registration affected an unexpected directory: %v", err)
	}
}

func TestLocalCatalogReportsUnavailableRegistry(t *testing.T) {
	setLocalCatalogConfig(t, t.TempDir())
	registry := localRegistryDirectory(t)
	if err := os.MkdirAll(filepath.Dir(registry), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(registry, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	requireRegistryError(t, "read catalog registry", func() error {
		_, err := teamcatalog.List()
		return err
	})
	source := t.TempDir()
	writeLocalRegistryPreset(t, source, "cache")
	requireRegistryError(t, "create catalog registry", func() error {
		_, err := teamcatalog.AddLocal("company", source)
		return err
	})
}

func setLocalCatalogConfig(t *testing.T, dir string) {
	t.Helper()
	t.Setenv("HOME", dir)
	t.Setenv("XDG_CONFIG_HOME", dir)
	t.Setenv("APPDATA", dir)
}

func localRegistryDirectory(t *testing.T) string {
	t.Helper()
	dir, err := teamcatalog.Directory()
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

func writeLocalRegistryPreset(t *testing.T, root, id string) {
	t.Helper()
	dir := filepath.Join(root, id)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	for name, content := range map[string]string{
		"preset.yaml":       "format_version: 1\nid: " + id + "\ncategory: database\ncompose: compose.yaml.tmpl\n",
		"compose.yaml.tmpl": "services:\n  local-cache:\n    image: alpine:3\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func requireRegistryError(t *testing.T, message string, operation func() error) {
	t.Helper()
	if err := operation(); err == nil || !strings.Contains(err.Error(), message) {
		t.Fatalf("expected error containing %q, got %v", message, err)
	}
}
