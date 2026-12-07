package main

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestMCPTools(t *testing.T) {
	project, catalog := t.TempDir(), t.TempDir()
	presetDir := filepath.Join(catalog, "private")
	if err := os.Mkdir(presetDir, 0o700); err != nil {
		t.Fatal(err)
	}
	const token = "synthetic-mcp-private-token"
	writeFixture(t, filepath.Join(presetDir, "preset.yaml"), `format_version: 1
id: private
compose: compose.tmpl
parameters:
  count: {type: integer, required: true, min: 9007199254740993, max: 9007199254740993}
  token: {type: string, default: `+token+`, secret: true}
files:
  config:
    source: config.tmpl
    path: custom/config.txt
`)
	writeFixture(t, filepath.Join(presetDir, "compose.tmpl"), `services:
  private:
    image: alpine:3
    environment:
      TOKEN: {{ quote .Params.token }}
      COUNT: "{{ .Params.count }}"
    volumes:
      - {{ .Files.config }}:/config.txt:ro
`)
	writeFixture(t, filepath.Join(presetDir, "config.tmpl"), "{{ .Params.token }}\n")
	const base = `# keep the base
services:
  app:
    image: alpine:3
    depends_on: [cache]
  cache:
    image: redis:alpine
`
	const override = `# keep the override
services:
  cache:
    environment:
      TOKEN: ` + token + `
`
	writeFixture(t, filepath.Join(project, "base.yaml"), base)
	writeFixture(t, filepath.Join(project, "compose.dev.yaml"), override)

	ctx := t.Context()
	args := []string{"--project-dir", project, "--preset-dir", catalog}
	var transport mcp.Transport
	if binary := os.Getenv("RDT_MCP_TEST_BIN"); binary != "" {
		cmd := exec.CommandContext(ctx, binary, args...)
		cmd.Env = append(os.Environ(), "PATH=")
		cmd.Stderr = os.Stderr
		transport = &mcp.CommandTransport{Command: cmd}
	} else {
		config, err := parseSettings(args, io.Discard)
		if err != nil {
			t.Fatal(err)
		}
		serverTransport, clientTransport := mcp.NewInMemoryTransports()
		session, err := newServer(config).Connect(ctx, serverTransport, nil)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = session.Close() })
		transport = clientTransport
	}

	client := mcp.NewClient(&mcp.Implementation{Name: "rdt-mcp-test", Version: "dev"}, nil)
	session, err := client.Connect(ctx, transport, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := session.Close(); err != nil {
			t.Errorf("close MCP session: %v", err)
		}
	}()

	list, err := session.ListTools(ctx, nil)
	if err != nil || len(list.Tools) != 5 {
		t.Fatalf("expected five MCP tools, got %v, %v", list, err)
	}
	for _, tool := range list.Tools {
		if tool.Annotations == nil || !tool.Annotations.ReadOnlyHint ||
			tool.Annotations.OpenWorldHint == nil || *tool.Annotations.OpenWorldHint {
			t.Errorf("%s is missing its local read-only annotation", tool.Name)
		}

		if tool.Name == "add_preview" || tool.Name == "preset_validate" {
			checkParameterSchema(t, tool)
		}
	}

	const params = `"preset":"private","params":{"count":9007199254740993}`
	for _, test := range []struct {
		name, tool, args, contains string
		isError                    bool
		alsoContains               []string
	}{
		{name: "catalog", tool: "preset_list", args: "{}", contains: `"presets":["private"]`},
		{name: "manifest", tool: "preset_show", args: `{"preset":"private"}`, contains: `"has_default":true`},
		{name: "exact integer", tool: "preset_validate", args: "{" + params + "}", contains: `"valid":true`},
		{name: "base and override", tool: "add_preview", args: "{" + params + `,"base_file":"base.yaml","compose_file":"compose.dev.yaml"}`, contains: "custom/config.txt"},
		{name: "redacted diff", tool: "add_preview", args: "{" + params + "}", contains: "[redacted]"},
		{name: "wrong type", tool: "preset_validate", args: `{"preset":"private","params":{"count":"9007199254740993"}}`, contains: "must be an integer", isError: true},
		{name: "duplicate keys", tool: "preset_validate", args: `{"preset":"private","params":{"count":1,"count":9007199254740993}}`, contains: "duplicate parameter name", isError: true},
		{name: "unknown parameter", tool: "preset_validate", args: `{"preset":"private","params":{"` + token + `":false}}`, contains: "unknown parameter", isError: true},
		{name: "unknown tool argument", tool: "add_preview", args: "{" + params + `,"apply":true}`, contains: "invalid or unknown tool arguments", isError: true},
		{name: "outside project", tool: "add_preview", args: "{" + params + `,"compose_file":"../outside.yaml"}`, contains: "in the configured project directory", isError: true},
		{name: "outside base", tool: "add_preview", args: "{" + params + `,"compose_file":"override.yaml","base_file":"../outside.yaml"}`, contains: "in the configured project directory", isError: true},
		{name: "base without override", tool: "add_preview", args: "{" + params + `,"base_file":"base.yaml"}`, contains: "requires an explicit compose_file", isError: true},
		{name: "invalid argument type", tool: "preset_list", args: `["` + token + `"]`, contains: "must be a JSON object", isError: true},
		{
			name: "remove explicit service", tool: "remove_preview",
			args:         `{"service":"cache","compose_file":"base.yaml"}`,
			contains:     `"service_present":false`,
			alsoContains: []string{`"status":"planned"`, `"scope":"compose"`, `"dependents":["app"]`},
		},
		{
			name: "remove override entry", tool: "remove_preview",
			args:         `{"service":"cache","compose_file":"compose.dev.yaml","base_file":"base.yaml"}`,
			contains:     `"service_present":true`,
			alsoContains: []string{`"status":"planned"`, `"scope":"override"`, "[redacted]"},
		},
		{name: "missing explicit entry", tool: "remove_preview", args: `{"service":"app","compose_file":"compose.dev.yaml","base_file":"base.yaml"}`, contains: "needs an explicit entry", isError: true},
		{name: "remove outside project", tool: "remove_preview", args: `{"service":"cache","compose_file":"../outside.yaml"}`, contains: "in the configured project directory", isError: true},
		{name: "remove refuses apply", tool: "remove_preview", args: `{"service":"cache","compose_file":"base.yaml","apply":true}`, contains: "invalid or unknown tool arguments", isError: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: test.tool, Arguments: json.RawMessage(test.args)})
			if err != nil {
				t.Fatal(err)
			}
			data, err := json.Marshal(result)
			if err != nil {
				t.Fatal(err)
			}
			if bytes.Contains(data, []byte(token)) {
				t.Fatal("MCP result exposed a secret value or an unknown parameter name")
			}
			if result.IsError != test.isError || !strings.Contains(string(data), test.contains) {
				t.Fatalf("unexpected MCP result: %s", data)
			}
			for _, want := range test.alsoContains {
				if !strings.Contains(string(data), want) {
					t.Errorf("missing %q in MCP result: %s", want, data)
				}
			}
			if !test.isError && result.StructuredContent == nil {
				t.Fatal("MCP result is missing structured content")
			}
		})
	}

	for name, want := range map[string]string{"base.yaml": base, "compose.dev.yaml": override} {
		data, err := os.ReadFile(filepath.Join(project, name))
		if err != nil || string(data) != want {
			t.Fatalf("%s changed: %v", name, err)
		}
	}
	entries, err := os.ReadDir(project)
	if err != nil || len(entries) != 2 {
		t.Fatalf("preview created files: %v, %v", entries, err)
	}

	t.Run("symlink target", func(t *testing.T) {
		outside := filepath.Join(t.TempDir(), "outside.yaml")
		writeFixture(t, outside, base)
		if err := os.Symlink(outside, filepath.Join(project, "linked.yaml")); err != nil {
			t.Skipf("symlinks are unavailable: %v", err)
		}
		for name, args := range map[string]string{
			"add_preview":    "{" + params + `,"compose_file":"linked.yaml"}`,
			"remove_preview": `{"service":"cache","compose_file":"linked.yaml"}`,
		} {
			result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: json.RawMessage(args)})
			if err != nil || !result.IsError {
				t.Fatalf("%s accepted a symlink target: %v, %v", name, result, err)
			}
		}
	})
}

func checkParameterSchema(t *testing.T, tool *mcp.Tool) {
	t.Helper()
	data, err := json.Marshal(tool.InputSchema)
	if err != nil {
		t.Fatal(err)
	}
	var schema jsonschema.Schema
	if err := json.Unmarshal(data, &schema); err != nil {
		t.Fatal(err)
	}
	params := schema.Properties["params"]
	if params == nil || params.Type != "object" || params.AdditionalProperties == nil {
		t.Fatalf("%s is missing its dynamic params schema", tool.Name)
	}
	value := params.AdditionalProperties
	var types []string
	for _, branch := range value.AnyOf {
		types = append(types, branch.Type)
	}
	if len(value.Types) != 0 || !slices.Equal(types, []string{"string", "boolean", "integer"}) {
		t.Fatalf("%s advertises unexpected parameter types: %v", tool.Name, types)
	}
}

func TestMCPSettings(t *testing.T) {
	config, err := parseSettings(nil, io.Discard)
	if err != nil || !filepath.IsAbs(config.projectDir) || config.presetDir != "" {
		t.Fatalf("unexpected default settings: %+v, %v", config, err)
	}

	for _, args := range [][]string{{"--project-dir", ""}, {"--preset-dir", filepath.Join(t.TempDir(), "missing")}, {"extra"}} {
		if _, err := parseSettings(args, io.Discard); err == nil {
			t.Errorf("expected argument error for %v", args)
		}
	}
	var out bytes.Buffer
	if err := run([]string{"--help"}, &out); err != nil || !strings.Contains(out.String(), "-project-dir") {
		t.Fatalf("expected help output on the diagnostics writer: %v, %s", err, &out)
	}
}

func writeFixture(t *testing.T, path, text string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}
