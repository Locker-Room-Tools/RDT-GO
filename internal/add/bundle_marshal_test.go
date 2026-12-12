package add

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"rdt/internal/preset"
)

func TestMarshalBundleRoundTrip(t *testing.T) {
	for _, test := range []struct {
		name, version string
		in, want      []PresetRequest
	}{
		{
			name: "v1", version: "1",
			in: []PresetRequest{
				{ID: "postgres", Overrides: map[string]any{"image": preset.TextValue("00123"), "port": preset.TextValue("15432"), "publish": preset.TextValue("true")}},
				{ID: "redis"},
			},
			want: []PresetRequest{
				{ID: "postgres", Overrides: map[string]any{"image": "00123", "port": int64(15432), "publish": true}},
				{ID: "redis"},
			},
		},
		{
			name: "v2", version: "2",
			in: []PresetRequest{
				{ID: "pgadmin", Name: "viewer", References: map[string]string{"db_host": "db"}},
				{ID: "postgres", Name: "db"},
			},
			want: []PresetRequest{
				{ID: "pgadmin", Name: "viewer", References: map[string]string{"db_host": "db"}},
				{ID: "postgres", Name: "db"},
			},
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			data, err := MarshalBundle(test.in)
			if err != nil || !bytes.HasPrefix(data, []byte("format_version: "+test.version+"\n")) {
				t.Fatalf("marshal = %q, %v", data, err)
			}
			parsed, err := ParseBundle(bytes.NewReader(data))
			if err != nil || !reflect.DeepEqual(parsed, test.want) {
				t.Fatalf("round trip = %#v, %v, want %#v", parsed, err, test.want)
			}
		})
	}
}

func TestMarshalBundleRejectsUnrepresentableSettings(t *testing.T) {
	catalog := t.TempDir()
	path := filepath.Join(catalog, "custom")
	if err := os.Mkdir(path, 0o700); err != nil {
		t.Fatal(err)
	}
	writeFixture(t, filepath.Join(path, "preset.yaml"), `format_version: 1
id: custom
compose: compose.tmpl
parameters:
  token: {type: string, secret: true}
`)
	writeFixture(t, filepath.Join(path, "compose.tmpl"), "services: {custom: {image: alpine}}\n")
	const marker = "runtime-only-secret-marker"
	for _, test := range []struct {
		name, dir, message string
		requests           []PresetRequest
	}{
		{"secret", catalog, `secret parameter "token"`, []PresetRequest{{ID: "custom", Overrides: map[string]any{"token": preset.TextValue(marker)}}}},
		{"automatic ports", "", "automatic ports", []PresetRequest{{ID: "postgres", AutoPort: true}}},
		{"missing reference", "", "must name a postgres instance", []PresetRequest{{ID: "pgadmin", Name: "viewer", References: map[string]string{"db_host": "missing"}}}},
		{"later port conflict", "", "fixed published port", []PresetRequest{{ID: "postgres", Name: "db"}, {ID: "postgres", Name: "other"}}},
	} {
		t.Run(test.name, func(t *testing.T) {
			data, err := MarshalCatalogBundle(test.dir, test.requests)
			if len(data) != 0 || err == nil || !strings.Contains(err.Error(), test.message) || strings.Contains(err.Error(), marker) {
				t.Fatalf("marshal = %q, %v", data, err)
			}
		})
	}
}

func TestBundleDraftProfiles(t *testing.T) {
	const input = `format_version: 2
presets:
  - {id: postgres, name: db, params: {port: 15432}}
profiles:
  dev: {db: {port: 25432}}
  demo: {db: {publish: false}}
`
	base, profiles, err := ParseBundleDraft(strings.NewReader(input))
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"dev", "demo", "", "dev"} {
		got, err := profiles.Select(base, name)
		want, parseErr := ParseBundleWithProfile(strings.NewReader(input), name)
		if err != nil || parseErr != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("profile %q = %v, %v, want %v, %v", name, got, err, want, parseErr)
		}
	}
	out, err := MarshalBundleDraft("", base, profiles)
	if err != nil {
		t.Fatal(err)
	}
	again, overlays, err := ParseBundleDraft(bytes.NewReader(out))
	if err != nil || !reflect.DeepEqual(again, base) || !reflect.DeepEqual(overlays, profiles) {
		t.Fatalf("round trip: %s (%v)", out, err)
	}
	profiles["demo"]["db"]["port"] = "invalid"
	if data, err := MarshalBundleDraft("", base, profiles); err == nil || data != nil {
		t.Fatal("invalid inactive profile saved")
	}
}
