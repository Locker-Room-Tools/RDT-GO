package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rdt/internal/add"
)

func TestBundlePlanCLI(t *testing.T) {
	t.Chdir(t.TempDir())
	state := filepath.Join(t.TempDir(), "absent")
	t.Setenv("XDG_STATE_HOME", state)
	writeTUIFile(t, "stack.yaml", `format_version: 2
presets:
  - id: postgres
    name: orders-db
profiles:
  local:
    orders-db: {port: 25432}
`)
	args := []string{"bundle", "plan", "stack.yaml", "--profile", "local", "-f", "target.yaml"}
	response, err := callJSON(t, args...)
	plan := decodeResult[add.BundlePlan](t, response, err)
	if len(plan.Resources) == 0 || !plan.HasDrift() {
		t.Fatalf("expected resources to create, got %s", response.Result)
	}
	for _, resource := range plan.Resources {
		if resource.Status != add.BundleCreate {
			t.Fatalf("unexpected resource: %+v", resource)
		}
	}
	again, err := callJSON(t, args...)
	if err != nil || !bytes.Equal(again.Result, response.Result) {
		t.Fatalf("plan changed on replay: %s (%v)", again.Result, err)
	}
	checked, err := callJSON(t, append(args, "--check")...)
	var reported *reportedError
	if !errors.As(err, &reported) || reported.exitCode != 1 || !bytes.Equal(response.Result, checked.Result) {
		t.Fatalf("--check lost the plan or returned the wrong status: %+v (%v)", checked, err)
	}
	var out bytes.Buffer
	if err := run(args, nil, &out); err != nil || !strings.Contains(out.String(), "create") {
		t.Fatalf("text plan = %q, %v", out.String(), err)
	}
	writeTUIFile(t, "target.yaml", "services:\n  orders-db:\n    image: postgres:16-alpine\n")
	out.Reset()
	if err := run(args, nil, &out); err == nil || !strings.Contains(out.String(), "conflict") {
		t.Fatalf("expected visible unowned conflict, got %q, %v", out.String(), err)
	}
	if _, err := os.Stat(state); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("preview created state: %v", err)
	}
}

func TestBundlePlanArguments(t *testing.T) {
	t.Chdir(t.TempDir())
	writeTUIFile(t, "stack.yaml", "format_version: 1\npresets: [{id: redis}]\n")
	for _, tail := range [][]string{
		{}, {"stack.yaml", "extra"}, {"stack.yaml", "--update"}, {"stack.yaml", "-f="},
		{"stack.yaml", "--profile", "a", "--profile", "b"}, {"stack.yaml", "--profile", "unknown"},
	} {
		result, err := callJSON(t, append([]string{"bundle", "plan"}, tail...)...)
		var reported *reportedError
		if !errors.As(err, &reported) || reported.exitCode != 2 || result.Error.Code != add.InputFailure {
			t.Fatalf("expected invalid arguments for %q: %+v, %v", tail, result, err)
		}
	}
	if out, err := callJSON(t, "bundle", "plan", "--help"); err != nil || !bytes.Contains(out.Result, []byte("--check")) {
		t.Fatalf("missing help: %+v, %v", out, err)
	}
}
