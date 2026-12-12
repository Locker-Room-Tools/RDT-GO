package preset

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/google/jsonschema-go/jsonschema"
	"go.yaml.in/yaml/v3"
)

func editorSchema(t *testing.T, name string) *jsonschema.Resolved {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "..", "docs", "schemas", name+".schema.json"))
	if err != nil {
		t.Fatal(err)
	}
	var schema jsonschema.Schema
	if err := json.Unmarshal(data, &schema); err != nil {
		t.Fatal(err)
	}
	resolved, err := schema.Resolve(nil)
	if err != nil {
		t.Fatal(err)
	}
	return resolved
}

func checkEditorYAML(t *testing.T, schema *jsonschema.Resolved, input []byte, valid bool) {
	t.Helper()
	var value any
	if err := yaml.Unmarshal(input, &value); err != nil {
		t.Fatal(err)
	}
	err := schema.Validate(value)
	if valid && err != nil {
		t.Error(err)
	}
	if !valid && err == nil {
		t.Errorf("accepted invalid YAML %s", input)
	}
}

func TestEditorSchemas(t *testing.T) {
	manifest := editorSchema(t, "preset")
	stack := editorSchema(t, "stack")
	examples := filepath.Join("..", "..", "examples")
	for _, pattern := range []string{"builtin/*/preset.yaml", filepath.Join(examples, "presets", "*", "preset.yaml"), filepath.Join(examples, "local-stack", "presets", "*", "preset.yaml"), filepath.Join(examples, "local-stack", "stack.yaml"), filepath.Join(examples, "bundles", "*.yaml")} {
		paths, err := filepath.Glob(pattern)
		if err != nil || len(paths) == 0 {
			t.Fatalf("%s: %v", pattern, err)
		}
		for _, path := range paths {
			t.Run(path, func(t *testing.T) {
				data, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				schema := stack
				if filepath.Base(path) == "preset.yaml" {
					schema = manifest
				}
				checkEditorYAML(t, schema, data, true)
			})
		}
	}
	for _, field := range []string{
		"extra: true", "parameters: {port: {type: string, default: 42}}", "parameters: {keep: {type: boolean, min: 1}}",
		"files: {data: {path: config.txt}}", "instance: {storage: data, service_port: 70000}",
		"instance: {storage: none, service_port: 88, service_port_parameter: listener}",
		"instance: {storage: none, reference: {providers: [other], value: host, required: true, parameter: db_host}}",
	} {
		checkEditorYAML(t, manifest, []byte("format_version: 1\nid: one\ncompose: service.tmpl\n"+field), false)
	}
	for _, invalid := range []string{
		"format_version: 2\npresets: []",
		"format_version: 1\npresets: [{id: web, name: demo}]",
		"format_version: 1\npresets: [{id: web}]\nprofiles: {}",
		"format_version: 2\npresets: [{id: web}]",
		"format_version: 2\npresets: [{id: team/web, name: demo}]",
		"format_version: 2\npresets: [{id: web, name: demo, params: {count: [1]}}]",
		"format_version: 2\npresets: [{id: web, name: demo, references: {host: other, host2: next}}]",
		"format_version: 2\npresets: [{id: web, name: Demo}]",
	} {
		checkEditorYAML(t, stack, []byte(invalid), false)
	}
}

func TestInitEditorSchemas(t *testing.T) {
	schema := editorSchema(t, "preset")
	dir := t.TempDir()
	for _, kind := range []string{"standalone", "provider", "consumer"} {
		if _, err := InitStarter(kind, dir, kind, ""); err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(filepath.Join(dir, kind, "preset.yaml"))
		if err != nil {
			t.Fatal(err)
		}
		checkEditorYAML(t, schema, data, true)
	}
}
