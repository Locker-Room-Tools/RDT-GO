package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rdt/internal/add"
)

func TestBundleExportCommand(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("PATH", t.TempDir())
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	t.Setenv("RDT_DB_POSTGRES_PASSWORD", "sensitive-value")
	file := "compose.yaml"
	if _, err := add.RunBundle(add.ComposeFiles{Output: file}, "", []add.PresetRequest{
		{ID: "postgres", Name: "db", Overrides: map[string]any{"port": int64(15432)}},
		{ID: "pgadmin", Name: "admin", References: map[string]string{"db_host": "db"}},
	}, false); err != nil {
		t.Fatal(err)
	}
	original, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	args := []string{"bundle", "export", "-f", file}
	var out bytes.Buffer
	if err := run(args, nil, &out); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.String(), "sensitive-value") || strings.Contains(out.String(), "PASSWORD") {
		t.Fatal("environment data leaked")
	}
	requests, err := add.ParseBundle(bytes.NewReader(out.Bytes()))
	if err != nil || len(requests) != 2 || requests[0].Name != "db" || requests[0].Overrides["port"] != int64(15432) || requests[1].References["db_host"] != "db" {
		t.Fatalf("bad exported bundle: %v %s", err, &out)
	}
	reply, err := callJSON(t, args...)
	var result bundleExportResult
	if err != nil || json.Unmarshal(reply.Result, &result) != nil || result.Bundle != out.String() {
		t.Fatalf("JSON and YAML differ: %v %s", err, reply.Result)
	}
	if err := os.WriteFile("export.yaml", out.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := callJSON(t, "bundle", "validate", "export.yaml"); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(t.TempDir(), "other.yaml")
	if _, err := callJSON(t, "add", "--bundle", "export.yaml", "-f", target, "--dry-run"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(target); !os.IsNotExist(err) {
		t.Fatal("preview wrote the target")
	}
	if data, err := os.ReadFile(file); err != nil || !bytes.Equal(data, original) {
		t.Fatal("export modified the source")
	}
}

func TestBundleExportRefusals(t *testing.T) {
	t.Chdir(t.TempDir())
	writeJSONFixture(t, "bad.yaml", "services: {private-value: {image: private-value}}")
	for _, args := range [][]string{{}, {"-f", "bad.yaml", "-f", "other.yaml"}, {"-f", "unknown.yaml"}, {"-f", "bad.yaml"}, {"--unexpected"}} {
		command := append([]string{"bundle", "export"}, args...)
		var out bytes.Buffer
		err := run(command, nil, &out)
		if err == nil || out.Len() != 0 || strings.Contains(err.Error(), "private-value") {
			t.Fatalf("unsafe export: %v %s", err, &out)
		}
		response, err := callJSON(t, command...)
		if err == nil || response.Error == nil || strings.Contains(response.Error.Message, "private-value") {
			t.Fatalf("unsafe error: %v %+v", err, response)
		}
	}
}
