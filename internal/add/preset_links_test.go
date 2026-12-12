package add

import (
	"maps"
	"slices"
	"strings"
	"testing"

	"rdt/internal/preset"
)

func TestNamedLinkBindings(t *testing.T) {
	for _, tc := range []struct {
		consumer, provider, key, want string
		port                          int64
	}{
		{"pgadmin", "postgres", "db_host", "source", 5432},
		{"phpmyadmin", "mysql", "db_host", "source", 3306},
		{"phpmyadmin", "mariadb", "db_host", "source", 3306},
		{"mongo-express", "mongodb", "db_host", "source", 27017},
		{"grafana", "prometheus", "prometheus_url", "http://source:9090", 0},
		{"kafka-ui", "kafka", "bootstrap_servers", "source:9092", 0},
	} {
		t.Run(tc.provider, func(t *testing.T) {
			requests := []PresetRequest{
				{ID: tc.consumer, Name: "viewer", References: map[string]string{tc.key: "source"}, Overrides: map[string]any{"port": int64(18081)}},
				{ID: tc.provider, Name: "source", Overrides: map[string]any{"port": int64(28081)}},
			}
			expected := map[string]any{"port": int64(18081), tc.key: tc.want}
			if tc.port != 0 {
				expected["db_port"] = tc.port
			}
			for range 2 {
				_, bindings, err := resolveInstanceBindings(requests, "")
				if err != nil {
					t.Fatal(err)
				}
				got := bindings["viewer"]
				if got.dependency != "source" || !maps.Equal(got.overrides, expected) {
					t.Fatalf("binding: %+v", got)
				}
				if len(requests[0].Overrides) != 1 || len(requests[1].Overrides) != 1 {
					t.Fatal("derived settings escaped the render copy")
				}
				slices.Reverse(requests)
			}
		})
	}
}

func TestProfileLinkPortAndCandidates(t *testing.T) {
	requests := []PresetRequest{
		{ID: "kafka-ui", Name: "ui", References: map[string]string{"bootstrap_servers": "west"}},
		{ID: "kafka", Name: "west"},
		{ID: "postgres", Name: "unrelated"},
		{ID: "kafka", Name: "east"},
	}
	profiles := BundleProfiles{"dev": {"west": {"internal_port": preset.TextValue("19092"), "port": int64(29092)}}}
	for _, tc := range []struct{ profile, want string }{{"dev", "west:19092"}, {"", "west:9092"}} {
		selected, err := profiles.Select(requests, tc.profile)
		if err != nil {
			t.Fatal(err)
		}
		_, bindings, err := resolveInstanceBindings(selected, "")
		if err != nil || bindings["ui"].overrides["bootstrap_servers"] != tc.want {
			t.Fatalf("endpoint for %q: %+v, %v", tc.profile, bindings, err)
		}
	}
	requests[1].Overrides = map[string]any{"internal_port": preset.TextValue("DO_NOT_PRINT")}
	if _, _, err := resolveInstanceBindings(requests, ""); err == nil || strings.Contains(err.Error(), "DO_NOT_PRINT") {
		t.Fatalf("wrong listener diagnostic: %v", err)
	}
	for _, refs := range []map[string]string{nil, {"unknown": "east"}, {"bootstrap_servers": "unrelated"}, {"bootstrap_servers": "missing"}} {
		requests[0].References = refs
		_, _, err := resolveInstanceBindings(requests, "")
		if err == nil || !strings.Contains(err.Error(), "references.bootstrap_servers") || !strings.Contains(err.Error(), "east, west") || strings.Contains(err.Error(), "unrelated") {
			t.Fatalf("wrong candidates: %v", err)
		}
	}
	if _, _, err := resolveInstanceBindings(requests[:2], ""); err == nil || !strings.Contains(err.Error(), "Compatible instances: west") {
		t.Fatalf("sole candidate must remain explicit: %v", err)
	}
}

func TestReservedLinkInputs(t *testing.T) {
	const base = `format_version: 2
presets:
  - {id: pgadmin, name: admin, references: {db_host: db}}
  - {id: postgres, name: db}
profiles:
  local:
    admin: `
	for _, tc := range []struct{ profile, fields, want string }{
		{"", "{db_host: DO_NOT_PRINT}", "cannot override a reference"},
		{"", "{unknown: DO_NOT_PRINT}", "unknown bundle profile parameter"},
		{"local", "{db_port: 15432}", "internal port"},
	} {
		requests, err := ParseBundleWithProfile(strings.NewReader(base+tc.fields), tc.profile)
		if err == nil {
			_, _, err = resolveInstanceBindings(requests, "")
		}
		if err == nil || !strings.Contains(err.Error(), tc.want) || strings.Contains(err.Error(), "DO_NOT_PRINT") {
			t.Errorf("profile %q: %v", tc.profile, err)
		}
	}
}
