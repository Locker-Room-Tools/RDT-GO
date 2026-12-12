package main

import (
	"bytes"
	"encoding/json"
	"os"
	"strings"
	"testing"
)

func TestPresetShowNamedLinks(t *testing.T) {
	for _, tc := range []struct {
		id     string
		fields []string
	}{
		{"kafka-ui", []string{"kafka:9092", "Required reference", "references.bootstrap_servers", "<instance>:<internal_port>"}},
		{"pgadmin", []string{"Optional reference", "references.db_host", "postgres", "db_port=5432"}},
		{"phpmyadmin", []string{"mysql", "mariadb", "db_port=3306"}},
		{"grafana", []string{"references.prometheus_url", "http://<instance>:9090"}},
		{"redis", []string{"No outgoing references"}},
	} {
		var out bytes.Buffer
		if err := run([]string{"preset", "show", tc.id}, nil, &out); err != nil {
			t.Fatal(err)
		}
		for _, field := range tc.fields {
			if !strings.Contains(out.String(), field) {
				t.Errorf("%s missing %q in %s", tc.id, field, out.String())
			}
		}
	}
	response, err := callJSON(t, "preset", "show", "kafka-ui")
	fields := decodeResult[map[string]json.RawMessage](t, response, err)
	if len(fields) != 2 || fields["preset"] == nil || fields["parameters"] == nil {
		t.Errorf("changed discovery JSON: %s", response.Result)
	}
	dir := t.TempDir()
	if err := os.Mkdir(dir+"/kafka-ui", 0700); err != nil {
		t.Fatal(err)
	}
	writeTUIFile(t, dir+"/kafka-ui/preset.yaml", "format_version: 1\nid: kafka-ui\ncompose: compose.yaml.tmpl\n")
	var out bytes.Buffer
	if err := run([]string{"preset", "show", "kafka-ui", "--preset-dir", dir}, nil, &out); err != nil || strings.Contains(out.String(), "Named instances") {
		t.Fatalf("shadowed built-in: %v %s", err, out.String())
	}
}

func TestInvalidLinkDiagnosticsBeforeWrites(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	writeTUIFile(t, "stack.yaml", `format_version: 2
presets:
  - {id: phpmyadmin, name: admin, references: {db_host: missing}}
  - {id: mysql, name: west, params: {image: DO_NOT_PRINT}}
  - {id: mariadb, name: east}
`)
	for _, args := range [][]string{{"add", "--bundle", "stack.yaml"}, {"bundle", "validate", "stack.yaml"}, {"bundle", "plan", "stack.yaml"}, {"bundle", "apply", "stack.yaml"}, {"bundle", "verify", "stack.yaml"}} {
		var out bytes.Buffer
		err := run(args, nil, &out)
		if err == nil || !strings.Contains(err.Error(), "references.db_host") || !strings.Contains(err.Error(), "east, west") || strings.Contains(err.Error()+out.String(), "DO_NOT_PRINT") {
			t.Errorf("%v returned %v %s", args, err, out.String())
		}
	}
	if files, err := os.ReadDir("."); err != nil || len(files) != 1 {
		t.Fatalf("unexpected writes: %v %v", files, err)
	}
}
