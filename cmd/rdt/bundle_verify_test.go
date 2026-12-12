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

func TestBundleVerifyCLI(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("PATH", "")
	state := filepath.Join(t.TempDir(), "unavailable")
	writeTUIFile(t, state, "no SQLite")
	t.Setenv("XDG_STATE_HOME", state)
	writeTUIFile(t, "stack.yaml", `format_version: 2
presets:
  - {id: mariadb, name: db}
  - {id: phpmyadmin, name: admin, references: {db_host: db}}
profiles:
  local:
    admin: {port: 15051}
`)
	if _, err := callJSON(t, "add", "--bundle", "stack.yaml", "--no-history", "--profile", "local", "-f", "stack.yml"); err != nil {
		t.Fatal(err)
	}
	args := []string{"bundle", "verify", "stack.yaml", "-f", "stack.yml"}
	local := append(args, "--profile", "local")
	response, err := callJSON(t, local...)
	report := decodeResult[add.BundlePlan](t, response, err)
	if report.HasDrift() || len(report.Resources) != 3 {
		t.Fatalf("unexpected report: %s", response.Result)
	}
	before, err := os.ReadFile("stack.yml")
	if err != nil {
		t.Fatal(err)
	}
	wrong, err := callJSON(t, args...)
	var failure *reportedError
	if !errors.As(err, &failure) || failure.exitCode != 1 || wrong.Error.Code != add.ProjectFailure || !bytes.Contains(wrong.Result, []byte(`"status":"changed"`)) {
		t.Fatalf("drift: %s %v", wrong.Result, err)
	}
	var out bytes.Buffer
	if err := run(args, nil, &out); err == nil || !strings.Contains(out.String(), `service "admin"`) || !strings.Contains(out.String(), "changed") {
		t.Fatalf("text report: %s, %v", &out, err)
	}
	for _, tail := range [][]string{{"--update"}, {"--check"}, {"--diff"}, {"--profile", "missing"}, {"--profile", "local", "--profile", "local"}} {
		if _, err := callJSON(t, append(args, tail...)...); !errors.As(err, &failure) || failure.exitCode != 2 {
			t.Fatalf("accepted %q: %v", tail, err)
		}
	}
	checkTUIFile(t, "stack.yml", string(before))
	checkTUIFile(t, state, "no SQLite")
	entries, err := os.ReadDir(".")
	if err != nil || len(entries) != 2 {
		t.Fatalf("extra files %v %v", entries, err)
	}
}
