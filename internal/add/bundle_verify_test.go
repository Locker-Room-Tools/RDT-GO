package add

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestVerifyBundleOutputs(t *testing.T) {
	input, _ := bundlePlanFixture(t)
	config := filepath.Join(filepath.Dir(input.Path), "web.conf")
	check := func(want ...BundlePlanStatus) {
		t.Helper()
		report, err := VerifyBundle(input)
		if err != nil {
			t.Fatal(err)
		}
		assertBundleStatuses(t, report, want...)
	}
	check(BundleMissing, BundleMissing, BundleMissing)
	writeFixture(t, config, "baseline\n")
	const compose = `# Repository comment
services:
  helper: {image: busybox}
  web:
    environment: {DETAIL: stable, MODE: 'default'}
    image: 'nginx:1.27-alpine'
volumes: {web-data: {}}
`
	writeFixture(t, input.Paths.Output, compose)
	check(BundleUnchanged, BundleUnchanged, BundleUnchanged)
	assertBundleStatuses(t, mustPlanBundle(t, input), BundleConflict, BundleConflict, BundleConflict)
	if _, err := ApplyBundle(input, BundleApplyOptions{Update: true}); err == nil {
		t.Fatal("verification granted ownership")
	}
	if readFixture(t, input.Paths.Output) != compose {
		t.Fatal("verification or managed refusal changed the file")
	}
	writeFixture(t, config, "baseline")
	check(BundleChanged, BundleUnchanged, BundleUnchanged)
	writeFixture(t, config, "baseline\n")
	writeFixture(t, input.Paths.Output, strings.Replace(compose, "MODE: 'default'", "MODE: changed", 1))
	check(BundleUnchanged, BundleChanged, BundleUnchanged)
	writeFixture(t, input.Paths.Output, strings.Replace(compose, "image: busybox", "image: busybox, depends_on: [absent]", 1))
	check(BundleUnchanged, BundleUnchanged, BundleUnchanged, BundleConflict)
	writeFixture(t, input.Paths.Output, compose)
	if err := os.Remove(config); err != nil {
		t.Fatal(err)
	}
	other := filepath.Join(t.TempDir(), "private.conf")
	writeFixture(t, other, "baseline\n")
	if err := os.Symlink(other, config); err != nil {
		t.Skip(err)
	}
	check(BundleConflict, BundleUnchanged, BundleUnchanged)
}

func TestVerifyBundleRedaction(t *testing.T) {
	input, template := bundlePlanFixture(t)
	const marker = "private-token"
	writeFixture(t, filepath.Join(filepath.Dir(template), "preset.yaml"), `format_version: 1
id: web
compose: compose.yaml.tmpl
parameters:
  token: {type: string, secret: true}
files:
  config:
    source: web.conf.tmpl
    path: web.conf
`)
	writeFixture(t, template, "services:\n  {{ .Params.token }}:\n    image: app:1\n")
	input.Load = func(string) ([]PresetRequest, error) {
		return []PresetRequest{{ID: "web", Overrides: map[string]any{"token": marker}}}, nil
	}
	writeFixture(t, input.Paths.Output, "services: {private-token: {image: local-secret:1}}")
	report, err := VerifyBundle(input)
	if err != nil {
		t.Fatal(err)
	}
	assertBundleStatuses(t, report, BundleMissing, BundleChanged)
	data, err := json.Marshal(report)
	if err != nil || strings.Contains(string(data), marker) || strings.Contains(string(data), "local-secret") {
		t.Fatalf("unsafe report: %s (%v)", data, err)
	}
	for _, row := range report.Resources {
		if row.Target != "<redacted>" {
			t.Fatal(row)
		}
	}
}
