package main

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const authorStack = `format_version: 2
presets:
  - {id: probe, name: check, references: {host: web}}
  - {id: site, name: web}
profiles:
  slow: {check: {timeout: 30}}
  quick: {check: {timeout: 2}}
`

func TestPresetInitLinkedPair(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("PATH", t.TempDir())
	t.Setenv("XDG_STATE_HOME", filepath.Join(t.TempDir(), "state"))
	dir := t.TempDir()
	for _, tc := range []struct{ id, kind string }{{"site", "provider"}, {"probe", "consumer"}} {
		response, err := callJSON(t, "preset", "init", tc.id, "--type", tc.kind, "--preset-dir", dir)
		got := decodeResult[presetInitResult](t, response, err)
		if len(got.Files) != 2 || got.Preset != tc.id {
			t.Fatalf("starter: %+v", got)
		}
		if _, err := callJSON(t, "preset", "validate", tc.id, "--preset-dir", dir); err != nil {
			t.Fatal(err)
		}
	}
	writeTUIFile(t, "stack.yaml", authorStack)
	response, err := callJSON(t, "catalog", "validate", dir)
	validation := decodeResult[catalogValidationResult](t, response, err)
	if !validation.Valid || !slices.Equal(validation.Presets, []string{"probe", "site"}) {
		t.Fatalf("catalog: %+v", validation)
	}
	response, err = callJSON(t, "preset", "test", "site", "--preset-dir", dir)
	if r := decodeResult[presetTestResult](t, response, err); !r.Valid || r.Scenarios != 1 {
		t.Fatalf("defaults: %+v", r)
	}
	response, err = callJSON(t, "preset", "test", "probe", "--bundle", "stack.yaml", "--preset-dir", dir)
	r := decodeResult[presetTestResult](t, response, err)
	if !r.Valid || r.Scenarios != 3 || !slices.Equal(r.Profiles, []string{"quick", "slow"}) {
		t.Fatalf("scenarios: %+v", r)
	}
	var out bytes.Buffer
	if err := run([]string{"add", "--preset-dir", dir, "--bundle", "stack.yaml", "--profile", "quick", "--dry-run"}, nil, &out); err != nil {
		t.Fatal(err)
	}
	for _, part := range []string{"condition: service_healthy", `- "web"`, `- "80"`, `- "2"`} {
		if !strings.Contains(out.String(), part) {
			t.Errorf("missing %s in %s", part, out.String())
		}
	}
	if files, err := os.ReadDir("."); err != nil || len(files) != 1 {
		t.Fatalf("unexpected project writes: %v %v", files, err)
	}
	if _, err := os.Stat(os.Getenv("XDG_STATE_HOME")); !os.IsNotExist(err) {
		t.Fatalf("unexpected state: %v", err)
	}
}

func TestPresetAuthoringText(t *testing.T) {
	t.Chdir(t.TempDir())
	writeTUIFile(t, "stack.yaml", authorStack)
	dir := t.TempDir()
	var out bytes.Buffer
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"preset", "init", "site", "--type", "provider", "--preset-dir", dir}, "Created preset"},
		{[]string{"catalog", "validate", dir}, "Catalog is valid (1 preset)."},
		{[]string{"preset", "test", "site", "--preset-dir", dir}, "passed 1 scenario."},
		{[]string{"preset", "init", "probe", "--type", "consumer", "--preset-dir", dir}, "Created preset"},
		{[]string{"catalog", "validate", dir}, "Catalog is valid (2 presets)."},
		{[]string{"preset", "test", "probe", "--preset-dir", dir, "--bundle", "stack.yaml"}, "passed 3 scenarios (base + quick, slow)."},
	} {
		out.Reset()
		if err := run(tc.args, nil, &out); err != nil || !strings.Contains(out.String(), tc.want) {
			t.Fatalf("%v: %q, %v", tc.args, out.String(), err)
		}
	}
}

func TestPresetInitProviderSelection(t *testing.T) {
	dir := t.TempDir()
	initPreset := func(id, kind string, more ...string) error {
		args := []string{"preset", "init", id, "--preset-dir", dir, "--type", kind}
		_, err := callJSON(t, append(args, more...)...)
		return err
	}
	if err := initPreset("probe", "consumer"); err == nil {
		t.Fatal("created consumer without a provider")
	}
	for _, id := range []string{"true", "second"} {
		if err := initPreset(id, "provider"); err != nil {
			t.Fatal(err)
		}
	}
	for _, args := range [][]string{nil, {"--provider", "other"}, {"--provider", "team/web"}, {"--provider="}, {"--provider", "true", "--provider", "second"}} {
		if err := initPreset("probe", "consumer", args...); err == nil {
			t.Fatalf("accepted ambiguous or invalid provider: %v", args)
		}
	}
	if err := initPreset("probe", "provider", "--provider", "true"); err == nil {
		t.Fatal("accepted --provider for a provider")
	}
	if err := initPreset("probe", "unknown"); err == nil {
		t.Fatal("accepted invalid type")
	}
	if err := initPreset("probe", "consumer", "--provider", "true"); err != nil {
		t.Fatal(err)
	}
	if err := initPreset("probe", "consumer", "--provider", "second"); err == nil {
		t.Fatal("overwrote a preset")
	}
	data, err := os.ReadFile(filepath.Join(dir, "probe", "preset.yaml"))
	if err != nil || !bytes.Contains(data, []byte(`providers: ["true"]`)) {
		t.Fatalf("selected provider changed: %s %v", data, err)
	}
	if _, err := callJSON(t, "catalog", "validate", dir); err != nil {
		t.Fatal(err)
	}
}

func TestPresetTestRejectsInvalidScenarios(t *testing.T) {
	localStackProject(t)
	for _, tc := range []struct{ name, stack, want string }{
		{"absent", "format_version: 1\npresets: [{id: redis}]", "does not include"},
		{"bad base", "format_version: 2\npresets: [{id: cache-check, name: probe}]", "base bundle"},
		{"bad profile", `format_version: 2
presets:
  - {id: redis, name: db}
  - {id: cache-check, name: probe, references: {host: db}}
profiles:
  working: {db: {listener: 6379}}
  wrong: {db: {listener: DO_NOT_PRINT}}
`, `profile "wrong"`},
	} {
		writeTUIFile(t, "input.yaml", tc.stack)
		response, err := callJSON(t, "preset", "test", "cache-check", "--bundle", "input.yaml", "--preset-dir", "presets")
		if err == nil || response.Error == nil || !strings.Contains(response.Error.Message, tc.want) || strings.Contains(response.Error.Message, "DO_NOT_PRINT") {
			t.Errorf("%s: %+v, %v", tc.name, response.Error, err)
		}
	}
	for _, args := range [][]string{{"catalog", "validate"}, {"catalog", "validate", "presets", "other"}, {"preset", "test"}, {"preset", "test", "redis", "--bundle", "presets"}, {"preset", "test", "redis", "--bundle="}, {"preset", "test", "redis", "--bundle", "a", "--bundle", "b"}, {"preset", "test", "redis", "--set", "listener=1"}} {
		if _, err := callJSON(t, args...); err == nil {
			t.Errorf("accepted %q", args)
		}
	}
	if err := os.Remove(filepath.Join("presets", "redis", "preset.yaml")); err != nil {
		t.Fatal(err)
	}
	response, err := callJSON(t, "catalog", "validate", "presets")
	if err == nil || response.Error == nil || response.Error.Code != "catalog_error" || !strings.Contains(response.Error.Message, "providers") {
		t.Fatalf("missing provider: %+v %v", response.Error, err)
	}
}
