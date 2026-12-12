package main

import (
	"bytes"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"rdt/internal/add"
)

func TestShippedBundleExamples(t *testing.T) {
	skipHostPortProbes(t)
	t.Setenv("PATH", t.TempDir())
	root, err := filepath.Abs(filepath.Join("..", "..", "examples", "bundles"))
	if err != nil {
		t.Fatal(err)
	}
	files, err := filepath.Glob(filepath.Join(root, "*.yaml"))
	if err != nil || len(files) == 0 {
		t.Fatalf("find example bundles: %v", err)
	}
	for _, path := range files {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		_, profiles, err := add.ParseBundleDraft(bytes.NewReader(data))
		if err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		name := strings.TrimSuffix(filepath.Base(path), ".yaml")
		for _, profile := range append([]string{""}, slices.Sorted(maps.Keys(profiles))...) {
			label := name
			if profile != "" {
				label += "/" + profile
			}
			t.Run(label, func(t *testing.T) {
				t.Chdir(t.TempDir())
				state := filepath.Join(t.TempDir(), "state")
				t.Setenv("XDG_STATE_HOME", state)
				var args []string
				if profile != "" {
					args = []string{"--profile", profile}
				}
				for _, cmd := range [][]string{
					{"bundle", "validate", path},
					{"add", "--no-history", "--bundle", path},
					{"bundle", "verify", path},
				} {
					response, err := callJSON(t, append(cmd, args...)...)
					if err != nil {
						t.Fatalf("%v: %v (%+v)", cmd, err, response.Error)
					}
				}
				if _, err := os.Stat(state); !os.IsNotExist(err) {
					t.Fatalf("unexpected history state: %v", err)
				}
				var out bytes.Buffer
				err := run([]string{"bundle", "export", "-f", "compose.yaml"}, nil, &out)
				// Generated companions and custom image expressions are outside the export contract.
				switch label {
				case "queues", "prometheus-grafana", "inventory-profiles/development":
					if err == nil || out.Len() != 0 || !strings.Contains(err.Error(), "export catalog") {
						t.Fatalf("expected a safe refusal, got %v and %q", err, out.String())
					}
					return
				}
				if err != nil {
					t.Fatal(err)
				}
				writeJSONFixture(t, "recovered.yaml", out.String())
				if _, err := callJSON(t, "bundle", "verify", "recovered.yaml"); err != nil {
					t.Fatal(err)
				}
				if _, err := callJSON(t, "add", "--bundle", "recovered.yaml", "--no-history", "-f", "recreated.yaml"); err != nil {
					t.Fatal(err)
				}
				original, err := os.ReadFile("compose.yaml")
				if err != nil {
					t.Fatal(err)
				}
				checkTUIFile(t, "recreated.yaml", string(original))
			})
		}
	}
}
