package add

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"

	"rdt/internal/preset"
)

func TestDeclaredNetworksUsesSelectedComposeFiles(t *testing.T) {
	dir := t.TempDir()
	paths := ComposeFiles{Base: filepath.Join(dir, "base.yaml"), Output: filepath.Join(dir, "override.yaml")}
	writeFixture(t, paths.Base, "services: {}\nx-nets: &nets {backend: {}, shared: {name: original}}\nnetworks: *nets\n")

	for _, tc := range []struct {
		name, override string
		want           []string
	}{
		{"missing override", "", []string{"backend", "shared"}},
		{"shared and external", "networks: {shared: {name: replacement}, external: {external: true}}", []string{"backend", "external", "shared"}},
		{"null retains base", "networks: null", []string{"backend", "shared"}},
		{"reset entry", "networks: {shared: !reset null, external: {external: true}}", []string{"backend", "external"}},
		{"reset aliased entry", "x-reset: &reset !reset {}\nnetworks: {shared: *reset}", []string{"backend"}},
		{"reset section", "networks: !reset {}", nil},
		{"replace section", "networks: !override {external: {external: true}}", []string{"external"}},
		{"merge keys in override", "x-nets: &nets {extra: {}}\nnetworks: {<<: *nets}", []string{"backend", "extra", "shared"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.override != "" {
				writeFixture(t, paths.Output, tc.override)
			}
			got, err := DeclaredNetworks(paths)
			if err != nil || !slices.Equal(got, tc.want) {
				t.Fatalf("declared networks = %q, %v, want %q", got, err, tc.want)
			}
		})
	}
}

func TestAddNetworkPreviewAndApply(t *testing.T) {
	for _, tc := range []struct {
		name, network, base, original, attachment string
	}{
		{name: "default", original: "services: {}\nnetworks: {shared: {}}\n"},
		{name: "declared", network: "shared", original: "networks: {shared: {}}\n", attachment: "shared"},
		{name: "external", network: "outside", original: "networks: {outside: {external: true, name: actual}}\n", attachment: "outside"},
		{name: "literal dollar", network: "shared$zone", original: "networks: {shared$zone: {name: actual}}\n", attachment: "shared$$zone"},
		{name: "base only", network: "shared", base: "services: {}\nnetworks: {shared: {}}\n", attachment: "shared"},
		{name: "override only", network: "outside", base: "services: {}\n", original: "networks: {outside: {external: true}}\n", attachment: "outside"},
		{name: "both files", network: "shared", base: "services: {}\nnetworks: {shared: {name: original}}\n",
			original: "networks: {shared: {external: true, name: replacement}}\n", attachment: "shared"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			paths := ComposeFiles{Output: filepath.Join(dir, "compose.yaml")}
			if tc.base != "" {
				paths.Base = filepath.Join(dir, "base.yaml")
				writeFixture(t, paths.Base, tc.base)
			}
			if tc.original != "" {
				writeFixture(t, paths.Output, tc.original)
			}

			plan, err := Run(paths, "redis", "", nil, Options{Network: tc.network}, true)
			if err != nil || plan.Status != Planned || plan.Network != tc.network {
				t.Fatalf("unexpected preview: %+v, %v", plan, err)
			}
			if tc.attachment != "" && !strings.Contains(plan.Diff, "- "+tc.attachment) {
				t.Fatalf("preview has no selected attachment: %s", plan.Diff)
			}
			if tc.original == "" {
				requireMissing(t, paths.Output)
			} else if readFixture(t, paths.Output) != tc.original {
				t.Fatal("preview edited Compose")
			}

			applied, err := Run(paths, "redis", "", nil, Options{Network: tc.network}, false)
			if err != nil || applied.Status != Applied || applied.Network != plan.Network {
				t.Fatalf("unexpected apply: %+v, %v", applied, err)
			}
			if paths.Base != "" && readFixture(t, paths.Base) != tc.base {
				t.Fatal("base Compose was edited")
			}
			var output struct {
				Services map[string]struct {
					Networks []string
				}
				Networks map[string]yaml.Node
			}
			data := readFixture(t, paths.Output)
			if err := yaml.Unmarshal([]byte(data), &output); err != nil {
				t.Fatal(err)
			}
			var want []string
			if tc.attachment != "" {
				want = []string{tc.attachment}
			}
			wantDefinitions := strings.Count("\n"+tc.original, "\nnetworks:")
			if !slices.Equal(output.Services["redis"].Networks, want) ||
				len(output.Networks) != wantDefinitions {
				t.Fatalf("unexpected network attachment or declaration in %s", data)
			}
			if tc.original != "" && strings.HasPrefix(tc.original, "networks:") && !strings.Contains(data, tc.original) {
				t.Fatalf("existing network definition changed: %s", data)
			}
		})
	}
}

func TestUnknownNetworkCreatesNothing(t *testing.T) {
	dir := t.TempDir()
	paths := ComposeFiles{Base: filepath.Join(dir, "base.yaml"), Output: filepath.Join(dir, "override.yaml")}
	const base = "services: {}\nnetworks: {outside: {external: true, name: actual}}\n"
	writeFixture(t, paths.Base, base)

	for _, name := range []string{"missing", "actual", "host", "none", "default"} {
		for _, dryRun := range []bool{true, false} {
			plan, err := Run(paths, "prometheus", "", nil, Options{Network: name}, dryRun)
			var failure *Failure
			if !errors.As(err, &failure) || failure.Kind != InputFailure || !strings.Contains(err.Error(), "unknown Compose network") || plan.Status != "" {
				t.Fatalf("network %q produced %+v and %v", name, plan, err)
			}
		}
	}
	files, err := os.ReadDir(dir)
	if err != nil || len(files) != 1 || readFixture(t, paths.Base) != base {
		t.Fatalf("rejected additions modified the project: %v, %v", files, err)
	}
}

func TestSelectedProjectNetworkReplacesPresetNetwork(t *testing.T) {
	catalog := t.TempDir()
	presetDir := filepath.Join(catalog, "custom")
	if err := os.Mkdir(presetDir, 0o700); err != nil {
		t.Fatal(err)
	}
	writeFixture(t, filepath.Join(presetDir, "preset.yaml"), "format_version: 1\nid: custom\ncompose: service.tmpl\n")
	writeFixture(t, filepath.Join(presetDir, "service.tmpl"), `services:
  app: {image: alpine, networks: [private, shared]}
networks:
  private: {}
  shared: {driver: bridge}
`)

	dir := t.TempDir()
	defaultPath := filepath.Join(dir, "standalone.yaml")
	if _, err := Run(ComposeFiles{Output: defaultPath}, "custom", catalog, nil, Options{}, false); err != nil {
		t.Fatal(err)
	}
	if data := readFixture(t, defaultPath); !strings.Contains(data, "networks: [private, shared]") || !strings.Contains(data, "  shared: {driver: bridge}") {
		t.Fatalf("preset default changed: %s", data)
	}

	paths := ComposeFiles{Base: filepath.Join(dir, "base.yaml"), Output: filepath.Join(dir, "override.yaml")}
	const base = "services: {}\nnetworks: {shared: {name: actual, external: true}}\n"
	writeFixture(t, paths.Base, base)
	if _, err := Run(paths, "custom", catalog, nil, Options{Network: "shared"}, false); err != nil {
		t.Fatal(err)
	}
	if data := readFixture(t, paths.Output); !strings.Contains(data, "networks: [shared]") || strings.Contains(data, "private") || strings.Contains(data, "\nnetworks:") {
		t.Fatalf("expected only the selected attachment in the override: %s", data)
	}
	if readFixture(t, paths.Base) != base {
		t.Fatal("project network definition changed")
	}

	writeFixture(t, filepath.Join(presetDir, "service.tmpl"), "services: {app: {image: alpine, network_mode: host}}\n")
	paths.Output = filepath.Join(dir, "host.yaml")
	if _, err := Run(paths, "custom", catalog, nil, Options{Network: "shared"}, false); err == nil ||
		!strings.Contains(err.Error(), "preset with network_mode") {
		t.Fatalf("network selection accepted an incompatible preset: %v", err)
	}
	requireMissing(t, paths.Output)
}

func TestConfirmedNetworkSelectionRejectsStaleDeclaration(t *testing.T) {
	dir := t.TempDir()
	paths := ComposeFiles{Base: filepath.Join(dir, "base.yaml"), Output: filepath.Join(dir, "override.yaml")}
	writeFixture(t, paths.Base, "services: {}\nnetworks: {shared: {}}\n")
	loaded, err := preset.Load("prometheus", "")
	if err != nil {
		t.Fatal(err)
	}
	defer loaded.Close()

	_, err = RunConfirmed(paths, loaded, nil, Options{Network: "shared"}, func(plan ChangeResult) (bool, error) {
		if plan.Network != "shared" || !strings.Contains(plan.Diff, "- shared") {
			t.Fatalf("unexpected preview: %+v", plan)
		}
		writeFixture(t, paths.Base, "services: {}\n")
		return true, nil
	})
	if err == nil || !strings.Contains(err.Error(), "check base Compose") {
		t.Fatalf("expected approval to fail after the network was removed: %v", err)
	}
	requireMissing(t, paths.Output)
	requireMissing(t, filepath.Join(dir, "prometheus"))
}
