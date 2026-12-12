package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	"rdt/internal/add"
	"rdt/internal/preset"
	rpc "rdt/internal/rpcv1"
)

const (
	defaultCanary = "synthetic-preview-secret-default"
	inputCanary   = "synthetic-preview-secret-input"
	projectCanary = "synthetic-preview-secret-project"
	largeInteger  = int64(9007199254740993)
)

type previewContractResult struct {
	ErrorMessage   string                 `json:"-"`
	Presets        []string               `json:"presets"`
	Preset         string                 `json:"preset"`
	Parameters     []preset.ParameterInfo `json:"parameters"`
	Valid          bool                   `json:"valid"`
	Files          []add.FileChange       `json:"files"`
	Diff           string                 `json:"diff"`
	Service        string                 `json:"service"`
	Scope          string                 `json:"scope"`
	ServicePresent bool                   `json:"service_present"`
	Dependents     []string               `json:"dependents"`
}

type previewContractCase struct {
	name, tool, preset, service, compose, base string
	bundle, profile                            string
	params                                     map[string]any
	want                                       previewContractResult
	diffContains                               []string
	cliError                                   string
	grpcError                                  codes.Code
	errorContains                              string
}

func TestPreviewContracts(t *testing.T) {
	bin := os.Getenv("RDT_PREVIEW_TEST_BIN_DIR")
	if bin == "" {
		t.Skip("run make preview-smoke to build and exercise all three binaries")
	}
	t.Setenv("RDT_GRPC_TEST_BIN", filepath.Join(bin, "rdt-grpc"))
	minPort, maxPort, count := int64(1), int64(65535), largeInteger
	const bundle = "format_version: 1\npresets: [{id: redis}, {id: postgres}]\n#"
	const profiled = "format_version: 2\npresets: [{id: postgres, name: demo-db, params: {port: 15432}}]\nprofiles: {demo: {demo-db: {port: 25432}}}"
	local, err := filepath.Abs(filepath.Join("..", "..", "examples", "local-stack"))
	if err != nil {
		t.Fatal(err)
	}
	localStack, err := os.ReadFile(filepath.Join(local, "stack.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	atBundleLimit := bundle + strings.Repeat("x", 64*1024-len(bundle))
	for _, catalog := range []struct {
		name, dir string
		cases     []previewContractCase
	}{
		{name: "embedded", cases: []previewContractCase{
			{name: "list", tool: "preset_list"},
			{name: "describe", tool: "preset_show", preset: "redis", want: previewContractResult{Preset: "redis", Parameters: []preset.ParameterInfo{
				{Name: "image", Type: "string", HasDefault: true, Default: "redis:8-alpine"},
				{Name: "port", Type: "integer", HasDefault: true, Default: json.Number("6379"), Min: &minPort, Max: &maxPort},
				{Name: "publish", Type: "boolean", HasDefault: true, Default: false},
			}}},
			{name: "validate defaults", tool: "preset_validate", preset: "redis", want: previewContractResult{Preset: "redis", Valid: true}},
			{name: "add", tool: "add_preview", preset: "redis", params: map[string]any{"port": int64(16379), "publish": true},
				want:         previewContractResult{Files: []add.FileChange{{Path: "compose.yaml", Action: "create"}}},
				diffContains: []string{"+++ b/compose.yaml", "redis:8-alpine", "127.0.0.1:16379:6379"}},
			{name: "stack preserves request order at the byte limit", tool: "stack_preview",
				bundle:       atBundleLimit,
				want:         previewContractResult{Files: []add.FileChange{{Path: "compose.yaml", Action: "create"}}},
				diffContains: []string{"+++ b/compose.yaml", "+    redis:", "+    postgres:"}},
			{name: "profiled stack defaults to base", tool: "stack_preview",
				bundle:       profiled,
				want:         previewContractResult{Files: []add.FileChange{{Path: "compose.yaml", Action: "create"}}},
				diffContains: []string{`+    "demo-db":`, "127.0.0.1:15432:5432"}},
			{name: "stack selects profile", tool: "stack_preview", bundle: profiled, profile: "demo",
				want:         previewContractResult{Files: []add.FileChange{{Path: "compose.yaml", Action: "create"}}},
				diffContains: []string{"127.0.0.1:25432:5432"}},
			{name: "stack resolves a forward reference using the selected internal listener", tool: "stack_preview",
				bundle: `format_version: 2
presets:
  - {id: kafka-ui, name: viewer, references: {bootstrap_servers: events}}
  - {id: kafka, name: events}
profiles:
  local:
    events: {internal_port: 19092, publish: true, port: 29092}
`, profile: "local",
				want:         previewContractResult{Files: []add.FileChange{{Path: "compose.yaml", Action: "create"}}},
				diffContains: []string{`KAFKA_CLUSTERS_0_BOOTSTRAPSERVERS: "events:19092"`, "condition: service_healthy", "127.0.0.1:29092:9094"}},
			{name: "stack rejects unknown profile", tool: "stack_preview", bundle: profiled, profile: "unknown",
				cliError: "invalid_arguments", grpcError: codes.InvalidArgument, errorContains: "unknown bundle profile"},
			{name: "stack rejects profile on version one", tool: "stack_preview", bundle: bundle, profile: "demo",
				cliError: "invalid_arguments", grpcError: codes.InvalidArgument, errorContains: "require format_version 2"},
			{name: "stack late port conflict", tool: "stack_preview",
				bundle:   "format_version: 1\npresets: [{id: redis, params: {port: 55432, publish: true}}, {id: postgres, params: {port: 55432}}]",
				cliError: "project_error", grpcError: codes.FailedPrecondition, errorContains: "fixed published port 55432/tcp"},
			{name: "stack exceeds the byte limit", tool: "stack_preview", bundle: atBundleLimit[:len(atBundleLimit)-1] + "é",
				cliError: "invalid_arguments", grpcError: codes.InvalidArgument, errorContains: "bundle exceeds 64 KiB"},
			{name: "stack requires a regular Compose path", tool: "stack_preview", bundle: bundle, compose: "directory.yaml",
				cliError: "project_error", grpcError: codes.FailedPrecondition, errorContains: "expected a regular file at the Compose path"},
		}},
		{name: "local instances", dir: filepath.Join(local, "presets"), cases: []previewContractCase{
			{name: "local forward reference with profile", tool: "stack_preview", bundle: string(localStack), profile: "local",
				want:         previewContractResult{Files: []add.FileChange{{Path: "compose.yaml", Action: "create"}}},
				diffContains: []string{`"orders", "-p", "6380"`, "condition: service_healthy", "sessions-data:/data", "orders-data:/data"}},
			{name: "inactive profile uses local schema", tool: "stack_preview", bundle: strings.Replace(string(localStack), "listener: 6380", "port: 6380", 1),
				cliError: "invalid_arguments", grpcError: codes.InvalidArgument, errorContains: "unknown bundle profile parameter"},
		}},
		{name: "custom", dir: writeContractCatalog(t), cases: []previewContractCase{
			{name: "list", tool: "preset_list", want: previewContractResult{Presets: []string{"private", "worker"}}},
			{name: "describe", tool: "preset_show", preset: "private", want: previewContractResult{Preset: "private", Parameters: []preset.ParameterInfo{
				{Name: "count", Type: "integer", Required: true, Min: &count, Max: &count},
				{Name: "enabled", Type: "boolean", HasDefault: true, Default: true},
				{Name: "label", Type: "string", HasDefault: true, Default: "demo"},
				{Name: "token", Type: "string", HasDefault: true, Secret: true},
			}}},
			{name: "validate typed values", tool: "preset_validate", preset: "private", params: map[string]any{"count": largeInteger, "enabled": false, "label": "sample"},
				want: previewContractResult{Preset: "private", Valid: true}},
			{name: "wrong type", tool: "preset_validate", preset: "private", params: map[string]any{"count": inputCanary},
				cliError: "preset_error", grpcError: codes.InvalidArgument, errorContains: "must be an integer"},
			{name: "out of range", tool: "add_preview", preset: "private", params: map[string]any{"count": largeInteger - 1},
				cliError: "preset_error", grpcError: codes.InvalidArgument, errorContains: "must be between"},
			{name: "add with secret default", tool: "add_preview", preset: "private", params: map[string]any{"count": largeInteger},
				want:         previewContractResult{Files: []add.FileChange{{Path: "compose.yaml", Action: "create"}, {Path: "custom/config.txt", Action: "create"}}},
				diffContains: []string{"+++ b/compose.yaml", "+[redacted]", "+++ b/custom/config.txt"}},
			{name: "add to override", tool: "add_preview", preset: "private", compose: "compose.dev.yaml", base: "base.yaml",
				params:       map[string]any{"count": largeInteger, "token": inputCanary},
				want:         previewContractResult{Files: []add.FileChange{{Path: "compose.dev.yaml", Action: "update"}, {Path: "custom/config.txt", Action: "create"}}},
				diffContains: []string{"+++ b/compose.dev.yaml", "+[redacted]", "+++ b/custom/config.txt\n@@ -0,0 +1,1 @@\n+[redacted]"}},
			{name: "stack redacts Compose and artifacts", tool: "stack_preview", compose: "compose.dev.yaml", base: "base.yaml",
				bundle:       "format_version: 1\npresets: [{id: private, params: {count: 9007199254740993, token: " + inputCanary + "}}, {id: worker}]",
				want:         previewContractResult{Files: []add.FileChange{{Path: "compose.dev.yaml", Action: "update"}, {Path: "custom/config.txt", Action: "create"}}},
				diffContains: []string{"+++ b/compose.dev.yaml", "+[redacted]", "+++ b/custom/config.txt\n@@ -0,0 +1,1 @@\n+[redacted]"}},
			{name: "stack malformed YAML does not reveal the input", tool: "stack_preview",
				bundle:   "format_version: 1\npresets: [{id: private, params: {token: *" + inputCanary + "}}]",
				cliError: "invalid_arguments", grpcError: codes.InvalidArgument, errorContains: "invalid bundle YAML"},
			{name: "stack invalid later preset", tool: "stack_preview",
				bundle:   "format_version: 1\npresets: [{id: private, params: {count: 9007199254740993}}, {id: worker, params: {unknown: true}}]",
				cliError: "preset_error", grpcError: codes.InvalidArgument, errorContains: "unknown parameter"},
			{name: "remove from override", tool: "remove_preview", service: "cache", compose: "compose.dev.yaml", base: "base.yaml",
				want:         previewContractResult{Files: []add.FileChange{{Path: "compose.dev.yaml", Action: "update"}}, Service: "cache", Scope: "override", ServicePresent: true, Dependents: []string{"app"}},
				diffContains: []string{"+++ b/compose.dev.yaml", "-[redacted]"}},
			{name: "remove from base", tool: "remove_preview", service: "cache", compose: "base.yaml",
				want:         previewContractResult{Files: []add.FileChange{{Path: "base.yaml", Action: "update"}}, Service: "cache", Scope: "compose", Dependents: []string{"app"}},
				diffContains: []string{"+++ b/base.yaml", "-[redacted]"}},
			{name: "missing service entry", tool: "remove_preview", service: "app", compose: "compose.dev.yaml", base: "base.yaml",
				cliError: "project_error", grpcError: codes.FailedPrecondition, errorContains: "needs an explicit entry"},
		}},
	} {
		t.Run(catalog.name, func(t *testing.T) {
			project := writeContractProject(t)
			before := snapshotContractProject(t, project)
			t.Cleanup(func() {
				if !reflect.DeepEqual(snapshotContractProject(t, project), before) {
					t.Error("the preview changed project files or metadata")
				}
			})
			var grpcStderr, mcpStderr bytes.Buffer
			t.Cleanup(func() { requireContractRedaction(t, grpcStderr.Bytes(), mcpStderr.Bytes()) })
			grpcSession := grpcClient(t, project, catalog.dir, &grpcStderr)
			mcpClient := contractMCPClient(t, filepath.Join(bin, "rdt-mcp"), project, catalog.dir, &mcpStderr)
			for _, fixture := range catalog.cases {
				t.Run(fixture.name, func(t *testing.T) {
					defer func() {
						if !reflect.DeepEqual(snapshotContractProject(t, project), before) {
							t.Error("the preview changed project files or metadata")
						}
					}()
					var cli previewContractResult
					t.Run("cli", func(t *testing.T) {
						cli = callContractCLI(t, filepath.Join(bin, "rdt"), project, catalog.dir, fixture)
						if err := checkContractResult(fixture, cli); err != nil {
							t.Fatal(err)
						}
					})
					t.Run("mcp", func(t *testing.T) {
						assertContractParity(t, cli, callContractMCP(t, mcpClient, project, fixture))
					})
					t.Run("grpc", func(t *testing.T) {
						assertContractParity(t, cli, callContractGRPC(t, grpcSession, fixture))
					})
				})
			}
		})
	}
}

func writeContractCatalog(t *testing.T) string {
	t.Helper()
	catalog := t.TempDir()
	dir := filepath.Join(catalog, "private")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(dir, "preset.yaml"), `format_version: 1
id: private
compose: compose.tmpl
parameters:
  count: {type: integer, required: true, min: 9007199254740993, max: 9007199254740993}
  enabled: {type: boolean, default: true}
  label: {type: string, default: demo}
  token: {type: string, secret: true, default: `+defaultCanary+`}
files:
  config: {source: config.tmpl, path: custom/config.txt}
`)
	write(t, filepath.Join(dir, "compose.tmpl"), `services:
  private:
    image: alpine:3
    environment:
      COUNT: "{{ .Params.count }}"
      ENABLED: "{{ .Params.enabled }}"
      LABEL: {{ quote .Params.label }}
      TOKEN: {{ quote .Params.token }}
`)
	write(t, filepath.Join(dir, "config.tmpl"), "{{ .Params.token }}\n")
	worker := filepath.Join(catalog, "worker")
	if err := os.Mkdir(worker, 0o700); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(worker, "preset.yaml"), "format_version: 1\nid: worker\ncompose: compose.tmpl\n")
	write(t, filepath.Join(worker, "compose.tmpl"), "services: {worker: {image: alpine:3}}\n")
	return catalog
}

func writeContractProject(t *testing.T) string {
	t.Helper()
	project, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(project, "base.yaml"), `services:
  app: {image: alpine:3, depends_on: [cache]}
  cache: {image: redis:alpine}
`)
	write(t, filepath.Join(project, "compose.dev.yaml"), `services:
  cache:
    environment: {TOKEN: `+projectCanary+`}
`)
	write(t, filepath.Join(project, ".env"), "TOKEN="+projectCanary+"\n")
	if err := os.Mkdir(filepath.Join(project, "directory.yaml"), 0o700); err != nil {
		t.Fatal(err)
	}
	return project
}

type contractFileState struct {
	mode     fs.FileMode
	modified time.Time
	content  string
}

func snapshotContractProject(t *testing.T, project string) map[string]contractFileState {
	t.Helper()
	state := make(map[string]contractFileState)
	if err := fs.WalkDir(os.DirFS(project), ".", func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		var data []byte
		if info.Mode().IsRegular() {
			data, err = os.ReadFile(filepath.Join(project, path))
		}
		state[path] = contractFileState{info.Mode(), info.ModTime(), string(data)}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return state
}

func checkContractResult(fixture previewContractCase, got previewContractResult) error {
	want := fixture.want
	if fixture.tool == "preset_list" && want.Presets == nil {
		if !slices.IsSorted(got.Presets) || !slices.Contains(got.Presets, "redis") {
			return fmt.Errorf("expected a sorted embedded catalog containing redis, got %v", got.Presets)
		}
		want.Presets = got.Presets
	}
	remainingDiff := got.Diff
	for _, marker := range fixture.diffContains {
		_, after, found := strings.Cut(remainingDiff, marker)
		if !found {
			return fmt.Errorf("diff is missing expected content in order %q: %s", marker, got.Diff)
		}
		remainingDiff = after
	}
	got.Diff, got.ErrorMessage = "", ""
	if !reflect.DeepEqual(got, want) {
		return fmt.Errorf("got %+v, want %+v", got, want)
	}
	return nil
}

func assertContractParity(t *testing.T, want, got previewContractResult) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v, CLI returned %+v", got, want)
	}
}

func checkContractRedaction(payloads ...[]byte) error {
	for _, payload := range payloads {
		for _, canary := range []string{defaultCanary, inputCanary, projectCanary} {
			if bytes.Contains(payload, []byte(canary)) {
				return fmt.Errorf("preview contract output exposed a secret canary")
			}
		}
	}
	return nil
}

func requireContractRedaction(t *testing.T, payloads ...[]byte) {
	t.Helper()
	if err := checkContractRedaction(payloads...); err != nil {
		t.Fatal(err)
	}
}

func TestPreviewContractGuards(t *testing.T) {
	want := previewContractResult{Preset: "private", Parameters: []preset.ParameterInfo{{Name: "enabled", Type: "boolean", HasDefault: true, Default: true}}}
	fixture := previewContractCase{tool: "preset_show", want: want}
	got := want
	got.Parameters = slices.Clone(want.Parameters)
	got.Parameters[0].Default = false
	if err := checkContractResult(fixture, got); err == nil {
		t.Error("the contract accepted a changed default")
	}
	if err := checkContractRedaction([]byte(`{"diff":"+[redacted]"}`), []byte(`{"content":"`+inputCanary+`"}`)); err == nil {
		t.Error("the contract accepted a canary leak in a secondary response channel")
	}
	text := &mcp.TextContent{Text: `{ "count": 9007199254740993 }`}
	reply := &mcp.CallToolResult{
		Content:           []mcp.Content{text},
		StructuredContent: map[string]any{"count": json.Number("9007199254740993")},
	}
	if !contractMCPTextMatches(reply) {
		t.Error("the contract rejected equivalent MCP content")
	}
	text.Text = `{"count":9007199254740992}`
	if contractMCPTextMatches(reply) {
		t.Error("the contract accepted a rounded integer in MCP text")
	}
}

func callContractCLI(t *testing.T, binary, project, catalog string, fixture previewContractCase) previewContractResult {
	t.Helper()
	args := []string{"--json"}
	switch fixture.tool {
	case "preset_list":
		args = append(args, "preset", "list")
	case "preset_show":
		args = append(args, "preset", "show", fixture.preset)
	case "preset_validate":
		args = append(args, "preset", "validate", fixture.preset)
	case "add_preview":
		args = append(args, "add", fixture.preset, "--dry-run")
	case "stack_preview":
		bundle := filepath.Join(t.TempDir(), "bundle.yaml")
		write(t, bundle, fixture.bundle)
		args = append(args, "add", "--bundle", bundle, "--dry-run")
		if fixture.profile != "" {
			args = append(args, "--profile", fixture.profile)
		}
	case "remove_preview":
		args = append(args, "remove", fixture.service, "--dry-run")
	}
	if catalog != "" && fixture.tool != "remove_preview" {
		args = append(args, "--preset-dir", catalog)
	}
	if fixture.compose != "" {
		args = append(args, "-f", filepath.Join(project, fixture.compose))
	} else if fixture.tool == "add_preview" || fixture.tool == "stack_preview" {
		args = append(args, "-f", filepath.Join(project, "compose.yaml"))
	}
	if fixture.base != "" {
		args = append(args, "--base", filepath.Join(project, fixture.base))
	}
	if fixture.params != nil {
		args = append(args, "--params-stdin")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, binary, args...)
	cmd.Dir, cmd.Env = project, []string{"PATH="}
	if fixture.params != nil {
		cmd.Stdin = bytes.NewReader(marshalContractJSON(t, fixture.params))
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	data, err := cmd.Output()
	requireContractRedaction(t, data, stderr.Bytes())
	if stderr.Len() != 0 {
		t.Fatalf("unexpected CLI stderr: %s", stderr.Bytes())
	}
	var output struct {
		SchemaVersion int             `json:"schema_version"`
		OK            bool            `json:"ok"`
		Result        json.RawMessage `json:"result"`
		Error         *struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if decodeErr := json.Unmarshal(data, &output); decodeErr != nil || output.SchemaVersion != 1 {
		t.Fatalf("invalid CLI v1 response %q: %v (command error: %v)", data, decodeErr, err)
	}
	if fixture.cliError != "" {
		exitCode := 1
		if fixture.cliError == "invalid_arguments" {
			exitCode = 2
		}
		var exit *exec.ExitError
		if !errors.As(err, &exit) || exit.ExitCode() != exitCode || output.OK || output.Error == nil ||
			output.Error.Code != fixture.cliError || !strings.Contains(output.Error.Message, fixture.errorContains) {
			t.Fatalf("expected %s, got %s (%v)", fixture.cliError, data, err)
		}
		if fixture.tool == "stack_preview" {
			return previewContractResult{ErrorMessage: output.Error.Message}
		}
		return previewContractResult{}
	}
	if err != nil || !output.OK || output.Error != nil {
		t.Fatalf("unexpected CLI result %s: %v", data, err)
	}
	return decodeContractJSON(t, output.Result, project, fixture)
}

func contractMCPClient(t *testing.T, binary, project, catalog string, stderr io.Writer) *mcp.ClientSession {
	t.Helper()
	// Close the session before canceling its subprocess during test cleanup.
	process, stopProcess := context.WithCancel(context.WithoutCancel(t.Context()))
	t.Cleanup(stopProcess)
	cmd := exec.CommandContext(process, binary, "--project-dir", project, "--preset-dir", catalog)
	cmd.WaitDelay = 5 * time.Second
	cmd.Env, cmd.Stderr = []string{"PATH="}, stderr
	client := mcp.NewClient(&mcp.Implementation{Name: "rdt-preview-contract-test", Version: "dev"}, nil)
	startup, cancel := context.WithTimeout(t.Context(), previewStartupTimeout)
	defer cancel()
	stopStartup := context.AfterFunc(startup, stopProcess)
	session, err := client.Connect(startup, &mcp.CommandTransport{Command: cmd}, nil)
	if !stopStartup() {
		t.Fatalf("MCP startup timed out: %v", startup.Err())
	}
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		shutdown := time.AfterFunc(5*time.Second, stopProcess)
		defer shutdown.Stop()
		if err := session.Close(); err != nil {
			t.Errorf("close MCP session: %v", err)
		}
	})
	return session
}

func callContractMCP(t *testing.T, session *mcp.ClientSession, project string, fixture previewContractCase) previewContractResult {
	t.Helper()
	args := make(map[string]any)
	for key, value := range map[string]string{"preset": fixture.preset, "service": fixture.service, "compose_file": fixture.compose, "base_file": fixture.base, "bundle": fixture.bundle, "profile": fixture.profile} {
		if value != "" {
			args[key] = value
		}
	}
	if fixture.params != nil {
		args["params"] = fixture.params
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: fixture.tool, Arguments: args})
	if err != nil {
		requireContractRedaction(t, []byte(err.Error()))
		t.Fatal(err)
	}
	data := marshalContractJSON(t, result)
	requireContractRedaction(t, data)
	if fixture.errorContains != "" {
		if !result.IsError || len(result.Content) == 0 || !bytes.Contains(data, []byte(fixture.errorContains)) {
			t.Fatalf("expected MCP tool error containing %q, got %s", fixture.errorContains, data)
		}
		if fixture.tool == "stack_preview" {
			message, ok := result.Content[0].(*mcp.TextContent)
			if !ok {
				t.Fatalf("expected MCP tool error text, got %s", data)
			}
			return previewContractResult{ErrorMessage: message.Text}
		}
		return previewContractResult{}
	}
	if result.IsError || result.StructuredContent == nil {
		t.Fatalf("expected MCP structured content, got %s", data)
	}
	if !contractMCPTextMatches(result) {
		t.Fatalf("MCP text does not match structured content: %s", data)
	}
	return decodeContractJSON(t, marshalContractJSON(t, result.StructuredContent), project, fixture)
}

func contractMCPTextMatches(result *mcp.CallToolResult) bool {
	if len(result.Content) != 1 {
		return false
	}
	text, ok := result.Content[0].(*mcp.TextContent)
	if !ok || !json.Valid([]byte(text.Text)) {
		return false
	}
	decoder := json.NewDecoder(strings.NewReader(text.Text))
	decoder.UseNumber()
	var value any
	return decoder.Decode(&value) == nil && reflect.DeepEqual(value, result.StructuredContent)
}

func marshalContractJSON(t *testing.T, value any) []byte {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func decodeContractJSON(t *testing.T, data []byte, project string, fixture previewContractCase) previewContractResult {
	t.Helper()
	var output struct {
		previewContractResult
		Status     string `json:"status"`
		ProjectDir string `json:"project_dir"`
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	if err := decoder.Decode(&output); err != nil {
		t.Fatal(err)
	}
	if fixture.tool == "add_preview" || fixture.tool == "remove_preview" || fixture.tool == "stack_preview" {
		if output.Status != "planned" || output.ProjectDir != filepath.ToSlash(project) {
			t.Fatalf("expected a plan for %s, got %q for %q", project, output.Status, output.ProjectDir)
		}
	}
	return output.previewContractResult
}

func callContractGRPC(t *testing.T, client rpc.RdtPreviewClient, fixture previewContractCase) previewContractResult {
	t.Helper()
	parameters := make(map[string]*rpc.ParameterValue)
	for name, value := range fixture.params {
		switch value := value.(type) {
		case int64:
			parameters[name] = &rpc.ParameterValue{Value: &rpc.ParameterValue_Int64Value{Int64Value: value}}
		case string:
			parameters[name] = &rpc.ParameterValue{Value: &rpc.ParameterValue_StringValue{StringValue: value}}
		case bool:
			parameters[name] = &rpc.ParameterValue{Value: &rpc.ParameterValue_BoolValue{BoolValue: value}}
		default:
			t.Fatalf("unsupported fixture parameter type %T", value)
		}
	}
	var reply proto.Message
	var err error
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	switch fixture.tool {
	case "preset_list":
		reply, err = client.ListPresets(ctx, &rpc.ListPresetsRequest{})
	case "preset_show":
		reply, err = client.DescribePreset(ctx, &rpc.DescribePresetRequest{PresetId: fixture.preset})
	case "preset_validate":
		reply, err = client.ValidatePreset(ctx, &rpc.ValidatePresetRequest{PresetId: fixture.preset, Parameters: parameters})
	case "add_preview":
		reply, err = client.PreviewAdd(ctx, &rpc.PreviewAddRequest{PresetId: fixture.preset, Parameters: parameters, ComposeFile: fixture.compose, BaseFile: fixture.base})
	case "stack_preview":
		reply, err = client.PreviewBundle(ctx, &rpc.PreviewBundleRequest{Bundle: fixture.bundle, Profile: fixture.profile, ComposeFile: fixture.compose, BaseFile: fixture.base})
	case "remove_preview":
		reply, err = client.PreviewRemove(ctx, &rpc.PreviewRemoveRequest{Service: fixture.service, ComposeFile: fixture.compose, BaseFile: fixture.base})
	}
	if err != nil {
		requireContractRedaction(t, []byte(err.Error()))
	}
	if status.Code(err) != fixture.grpcError || (err != nil && !strings.Contains(err.Error(), fixture.errorContains)) {
		t.Fatalf("expected gRPC status %s, got %v", fixture.grpcError, err)
	}
	if err != nil {
		if fixture.tool == "stack_preview" {
			return previewContractResult{ErrorMessage: status.Convert(err).Message()}
		}
		return previewContractResult{}
	}
	data, err := proto.Marshal(reply)
	if err != nil {
		t.Fatal(err)
	}
	requireContractRedaction(t, data)
	return normalizeContractGRPC(reply)
}

func normalizeContractGRPC(reply proto.Message) previewContractResult {
	switch result := reply.(type) {
	case *rpc.ListPresetsResponse:
		return previewContractResult{Presets: result.GetPresetIds()}
	case *rpc.DescribePresetResponse:
		output := previewContractResult{Preset: result.GetPresetId()}
		for _, field := range result.GetParameters() {
			parameter := preset.ParameterInfo{
				Name: field.GetName(), Type: strings.ToLower(strings.TrimPrefix(field.GetKind().String(), "PARAMETER_KIND_")),
				Required: field.GetRequired(), Secret: field.GetSecret(), HasDefault: field.GetHasDefault(), Min: field.Min, Max: field.Max,
			}
			switch value := field.GetDefaultValue().GetValue().(type) {
			case *rpc.ParameterValue_StringValue:
				parameter.Default = value.StringValue
			case *rpc.ParameterValue_BoolValue:
				parameter.Default = value.BoolValue
			case *rpc.ParameterValue_Int64Value:
				parameter.Default = json.Number(strconv.FormatInt(value.Int64Value, 10))
			}
			output.Parameters = append(output.Parameters, parameter)
		}
		return output
	case *rpc.ValidatePresetResponse:
		return previewContractResult{Preset: result.GetPresetId(), Valid: result.GetValid()}
	case *rpc.PreviewAddResponse:
		return previewContractResult{Files: normalizeContractFiles(result.GetFiles()), Diff: result.GetDiff()}
	case *rpc.PreviewBundleResponse:
		return previewContractResult{Files: normalizeContractFiles(result.GetFiles()), Diff: result.GetDiff()}
	case *rpc.PreviewRemoveResponse:
		return previewContractResult{
			Files: normalizeContractFiles(result.GetFiles()), Diff: result.GetDiff(), Service: result.GetService(),
			Scope:          strings.ToLower(strings.TrimPrefix(result.GetScope().String(), "REMOVAL_SCOPE_")),
			ServicePresent: result.GetServicePresent(), Dependents: result.GetDependents(),
		}
	default:
		panic(fmt.Sprintf("unsupported fixture reply type %T", reply))
	}
}

func normalizeContractFiles(files []*rpc.FileChange) []add.FileChange {
	changes := make([]add.FileChange, 0, len(files))
	for _, file := range files {
		changes = append(changes, add.FileChange{Path: file.GetPath(), Action: strings.ToLower(strings.TrimPrefix(file.GetAction().String(), "FILE_ACTION_"))})
	}
	return changes
}
