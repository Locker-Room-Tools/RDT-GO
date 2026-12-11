package main

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	"rdt/internal/diagnostics"
	"rdt/internal/projecterror"
)

func TestComposeDiagnosePrintsChecksOnFailure(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	t.Setenv("PATH", dir)
	writeJSONFixture(t, "compose.yaml", "services: {app: {image: alpine}}\n")
	args := []string{"compose", "diagnose", "-f", "compose.yaml"}

	var out bytes.Buffer
	if err := run(args, nil, &out); err == nil {
		t.Fatal("diagnostics with no Docker CLI should fail")
	}
	for _, line := range []string{"docker_daemon [failed]", "compose_model [skipped]", "host_ports [skipped]", "bind_mounts [skipped]"} {
		if !strings.Contains(out.String(), line) {
			t.Errorf("missing %q in diagnostic output:\n%s", line, &out)
		}
	}

	response, err := callJSON(t, args...)
	if err == nil || response.Error == nil || response.Error.Code != diagnostics.DiagnosticFailure ||
		!bytes.Contains(response.Result, []byte(`"status":"skipped"`)) {
		t.Fatalf("unexpected JSON diagnostic failure: %+v, %v", response, err)
	}

	err = run([]string{"compose", "diagnose"}, nil, &out)
	var failure *projecterror.Error
	if !errors.As(err, &failure) || failure.Kind != projecterror.InvalidArguments {
		t.Fatalf("missing Compose inputs should be an argument error: %v", err)
	}
}
