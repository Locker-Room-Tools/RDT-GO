package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"rdt/internal/add"
)

type decodedResponse struct {
	SchemaVersion int             `json:"schema_version"`
	OK            bool            `json:"ok"`
	Result        json.RawMessage `json:"result"`
	Error         *jsonFailure    `json:"error"`
}

func callJSON(t *testing.T, args ...string) (decodedResponse, error) {
	t.Helper()

	var out bytes.Buffer
	runErr := run(append([]string{"--json"}, args...), nil, &out)
	var response decodedResponse
	if err := json.Unmarshal(out.Bytes(), &response); err != nil {
		t.Fatalf("expected one JSON response, got %q: %v", out.String(), err)
	}
	if response.SchemaVersion != 1 || response.OK != (runErr == nil) {
		t.Fatalf("inconsistent response: %s (%v)", out.String(), runErr)
	}
	return response, runErr
}

func decodeResult[T any](t *testing.T, response decodedResponse, err error) T {
	t.Helper()

	if err != nil || response.Error != nil {
		t.Fatalf("expected success, got %v (%+v)", err, response.Error)
	}

	var result T
	if err := json.Unmarshal(response.Result, &result); err != nil {
		t.Fatalf("unexpected result %s: %v", response.Result, err)
	}
	return result
}

func writeJSONFixture(t *testing.T, path, data string) {
	t.Helper()

	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestJSONCatalogAndValidation(t *testing.T) {
	response, err := callJSON(t, "preset", "list")
	list := decodeResult[presetListResult](t, response, err)
	if !slices.Contains(list.Presets, "postgres") || !slices.IsSorted(list.Presets) {
		t.Fatalf("unexpected catalog: %v", list.Presets)
	}
	response, err = callJSON(t, "preset", "list", "--details")
	detailed := decodeResult[presetListResult](t, response, err)
	if !slices.Equal(detailed.Presets, list.Presets) || len(detailed.Details) != len(list.Presets) {
		t.Fatalf("unexpected embedded catalog details: %s", response.Result)
	}
	for i, id := range list.Presets {
		if got := detailed.Details[i].ID; got != id {
			t.Fatalf("embedded catalog detail %d has ID %q, want %q", i, got, id)
		}
	}

	catalog := t.TempDir()
	response, err = callJSON(t, "preset", "list", "--preset-dir", catalog)
	if err != nil || string(response.Result) != `{"presets":[]}` {
		t.Fatalf("expected an empty array, got %s (%v)", response.Result, err)
	}
	response, err = callJSON(t, "preset", "list", "--details", "--preset-dir", catalog)
	if err != nil || string(response.Result) != `{"presets":[],"details":[]}` {
		t.Fatalf("expected empty arrays, got %s (%v)", response.Result, err)
	}

	dir := filepath.Join(catalog, "private")
	writeJSONFixture(t, filepath.Join(dir, "preset.yaml"), `format_version: 1
id: private
compose: compose.tmpl
parameters:
  enabled: {type: boolean, default: false}
  token: {type: string, default: synthetic-secret, secret: true}
`)
	writeJSONFixture(t, filepath.Join(dir, "compose.tmpl"), `services:
  private:
    image: alpine:3
    environment:
      TOKEN: {{ quote .Params.token }}
`)
	writeJSONFixture(t, filepath.Join(catalog, "frontend", "preset.yaml"), `format_version: 1
id: frontend
category: web
compose: compose.tmpl
`)
	writeJSONFixture(t, filepath.Join(catalog, "frontend", "compose.tmpl"), `services:
  frontend:
    image: nginx:alpine
    ports: ['127.0.0.1:8080:80']
`)
	response, err = callJSON(t, "preset", "list", "--details", "--preset-dir", catalog)
	const wantDetails = `{"presets":["frontend","private"],"details":[` +
		`{"id":"frontend","category":"web","image":"nginx:alpine","ports":"127.0.0.1:8080:80","healthcheck":"no"},` +
		`{"id":"private","category":"unavailable","image":"unavailable","ports":"unavailable","healthcheck":"unavailable"}]}`
	if err != nil || string(response.Result) != wantDetails {
		t.Fatalf("unexpected catalog details: %s (%v)", response.Result, err)
	}

	response, err = callJSON(t, "preset", "show", "private", "--preset-dir", catalog)
	info := decodeResult[presetDescriptionResult](t, response, err)
	if info.Preset != "private" || len(info.Parameters) != 2 || info.Parameters[0].Default != false {
		t.Fatalf("unexpected parameter metadata: %s", response.Result)
	}
	token := info.Parameters[1]
	if !token.HasDefault || !token.Secret || token.Default != nil || strings.Contains(string(response.Result), "synthetic-secret") {
		t.Fatalf("secret default leaked or was not marked as present: %s", response.Result)
	}

	response, err = callJSON(t, "preset", "validate", "private", "--preset-dir", catalog)
	valid := decodeResult[validationResult](t, response, err)
	if valid.Preset != "private" || !valid.Valid {
		t.Fatalf("unexpected validation result: %+v", valid)
	}

	target := filepath.Join(t.TempDir(), "compose.yaml")
	response, err = callJSON(t, "add", "private", "--preset-dir", catalog, "-f", target, "--dry-run")
	plan := decodeResult[add.ChangeResult](t, response, err)
	if !strings.Contains(plan.Diff, "[redacted]") || strings.Contains(plan.Diff, "synthetic-secret") {
		t.Fatalf("unexpected secret handling in diff: %q", plan.Diff)
	}
}

func TestJSONMutationResults(t *testing.T) {
	project := t.TempDir()
	compose := filepath.Join(project, "compose.yaml")
	args := []string{"add", "nginx-proxy", "-f", compose, "--set", "config_dir=./proxy"}

	response, err := callJSON(t, append(slices.Clone(args), "--dry-run")...)
	plan := decodeResult[add.ChangeResult](t, response, err)
	want := []add.FileChange{{Path: "compose.yaml", Action: "create"}, {Path: "proxy/nginx.conf", Action: "create"}}
	if plan.Status != "planned" || plan.ProjectDir != filepath.ToSlash(project) || !slices.Equal(plan.Files, want) ||
		!strings.Contains(plan.Diff, "+++ b/proxy/nginx.conf") {
		t.Fatalf("unexpected plan: %+v", plan)
	}
	for _, file := range want {
		if _, err := os.Stat(filepath.Join(project, file.Path)); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("dry run wrote %s: %v", file.Path, err)
		}
	}

	response, err = callJSON(t, args...)
	applied := decodeResult[add.ChangeResult](t, response, err)
	if applied.Status != "applied" || !slices.Equal(applied.Files, want) || applied.Diff != "" {
		t.Fatalf("unexpected apply result: %+v", applied)
	}
	for _, file := range want {
		if _, err := os.Stat(filepath.Join(project, file.Path)); err != nil {
			t.Fatalf("missing applied file %s: %v", file.Path, err)
		}
	}

	override := filepath.Join(project, "override.yaml")
	args = []string{"compose", "override", "nginx-proxy", "--base", compose, "-f", override}
	response, err = callJSON(t, append(args, "--image", "nginx:stable-alpine", "--dry-run")...)
	overridePlan := decodeResult[add.ChangeResult](t, response, err)
	if overridePlan.Status != "planned" || !slices.Equal(overridePlan.Files, []add.FileChange{{Path: "override.yaml", Action: "create"}}) {
		t.Fatalf("unexpected override plan: %+v", overridePlan)
	}
}

func TestJSONFailures(t *testing.T) {
	project := t.TempDir()
	compose := filepath.Join(project, "compose.yaml")
	if err := os.Mkdir(filepath.Join(project, ".rdt-add.lock"), 0o700); err != nil {
		t.Fatal(err)
	}

	for _, test := range []struct {
		name string
		args []string
		code add.FailureKind
		exit int
	}{
		{"arguments", []string{"add", "redis", "--unknown", "do-not-export"}, add.InputFailure, 2},
		{"catalog", []string{"preset", "list", "--preset-dir", filepath.Join(project, "missing")}, add.CatalogFailure, 1},
		{"preset", []string{"preset", "validate", "redis", "--set", "port=bad"}, add.PresetFailure, 1},
		{"project", []string{"compose", "override", "redis", "--base", compose, "-f", filepath.Join(project, "override.yaml"), "--clear-ports"}, add.ProjectFailure, 1},
		{"apply", []string{"add", "redis", "-f", compose}, add.ApplyFailure, 1},
	} {
		t.Run(test.name, func(t *testing.T) {
			response, err := callJSON(t, test.args...)
			var reported *reportedError
			if !errors.As(err, &reported) || reported.exitCode != test.exit || response.Error == nil ||
				response.Error.Code != test.code || len(response.Result) != 0 ||
				strings.Contains(response.Error.Message, "do-not-export") {
				t.Fatalf("unexpected failure: %+v (%v)", response, err)
			}
		})
	}
}

func TestJSONKeepsCommittedResultOnCleanupFailure(t *testing.T) {
	failure := &add.Failure{Kind: add.ApplyFailure, Err: errors.New("could not remove project lock")}
	result, err := mutationResult(add.ChangeResult{
		Status: "applied",
		Files:  []add.FileChange{{Path: "compose.yaml", Action: "create"}},
	}, failure)

	var out bytes.Buffer
	if err := writeJSONResponse(&out, result, err); err == nil {
		t.Fatal("expected a reported failure")
	}

	var response decodedResponse
	if err := json.Unmarshal(out.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if response.OK || response.Error == nil || response.Error.Code != add.ApplyFailure ||
		!strings.Contains(string(response.Result), `"status":"applied"`) {
		t.Fatalf("expected committed result alongside failure: %s", &out)
	}
}
