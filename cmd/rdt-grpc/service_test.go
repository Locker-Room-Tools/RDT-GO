package main

import (
	"bufio"
	"context"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"

	rpc "rdt/internal/rpcv1"
)

func TestGRPC(t *testing.T) {
	project, catalog := t.TempDir(), t.TempDir()
	folder := filepath.Join(catalog, "private")
	if err := os.Mkdir(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(folder, "preset.yaml"), `format_version: 1
id: private
compose: compose.tmpl
parameters:
  count: {type: integer, min: 9007199254740993, max: 9007199254740993, required: true}
  label: {type: string, default: demo}
  enabled: {type: boolean, default: true}
  mode: {type: integer, default: 42}
  token: {type: string, secret: true}
`)
	write(t, filepath.Join(folder, "compose.tmpl"), `services:
  private:
    image: alpine:3
    environment:
      TOKEN: {{ quote .Params.token }}
      COUNT: "{{ .Params.count }}"
      ENABLED: "{{ .Params.enabled }}"
`)
	const base = "services:\n  app: {image: alpine:3, depends_on: [cache]}\n  cache: {image: redis:alpine}\n"
	const overlay = "services:\n  cache: {restart: always}\n"
	write(t, filepath.Join(project, "base.yaml"), base)
	write(t, filepath.Join(project, "compose.dev.yaml"), overlay)

	client := grpcClient(t, project, catalog, os.Stderr)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()

	catalogReply, err := client.ListPresets(ctx, &rpc.ListPresetsRequest{})
	if err != nil || len(catalogReply.GetPresetIds()) != 1 || catalogReply.GetPresetIds()[0] != "private" {
		t.Fatalf("unexpected catalog: %v, %v", catalogReply, err)
	}
	if _, err := client.DescribePreset(ctx, &rpc.DescribePresetRequest{}); status.Code(err) != codes.InvalidArgument {
		t.Fatalf("expected a missing ID error, got %v", err)
	}
	if _, err := client.DescribePreset(ctx, &rpc.DescribePresetRequest{PresetId: "missing"}); status.Code(err) != codes.FailedPrecondition {
		t.Fatalf("expected a catalog error, got %v", err)
	}
	metadata, err := client.DescribePreset(ctx, &rpc.DescribePresetRequest{PresetId: "private"})
	if err != nil {
		t.Fatal(err)
	}
	fields := make(map[string]*rpc.Parameter)
	for _, field := range metadata.Parameters {
		fields[field.Name] = field
	}
	const exact = 9007199254740993
	if fields["count"].GetMin() != exact || fields["count"].GetMax() != exact ||
		!fields["count"].GetRequired() || fields["label"].GetDefaultValue().GetStringValue() != "demo" ||
		!fields["enabled"].GetDefaultValue().GetBoolValue() || fields["mode"].GetDefaultValue().GetInt64Value() != 42 ||
		!fields["token"].GetSecret() || fields["token"].GetDefaultValue() != nil {
		t.Fatalf("unexpected parameter metadata: %v", fields)
	}

	values := map[string]*rpc.ParameterValue{
		"count":   {Value: &rpc.ParameterValue_Int64Value{Int64Value: exact}},
		"enabled": {Value: &rpc.ParameterValue_BoolValue{BoolValue: false}},
		"label":   {Value: &rpc.ParameterValue_StringValue{StringValue: "example"}},
	}
	if valid, err := client.ValidatePreset(ctx, &rpc.ValidatePresetRequest{PresetId: "private", Parameters: values}); err != nil || !valid.GetValid() {
		t.Fatalf("expected exact values to be valid: %v, %v", valid, err)
	}
	const secret = "synthetic-grpc-private-token"
	values["token"] = &rpc.ParameterValue{Value: &rpc.ParameterValue_StringValue{StringValue: secret}}
	if plan, err := client.PreviewAdd(ctx, &rpc.PreviewAddRequest{
		PresetId: "private", Parameters: values, BaseFile: "base.yaml", ComposeFile: "compose.dev.yaml",
	}); err != nil || !strings.Contains(plan.GetDiff(), "[redacted]") || strings.Contains(plan.GetDiff(), secret) ||
		len(plan.GetFiles()) != 1 || plan.GetFiles()[0].GetAction() != rpc.FileAction_FILE_ACTION_UPDATE {
		t.Fatal("expected a redacted update")
	}

	if remove, err := client.PreviewRemove(ctx, &rpc.PreviewRemoveRequest{
		Service: "cache", BaseFile: "base.yaml", ComposeFile: "compose.dev.yaml",
	}); err != nil || !remove.GetServicePresent() || remove.GetScope() != rpc.RemovalScope_REMOVAL_SCOPE_OVERRIDE ||
		len(remove.GetDependents()) != 1 || remove.GetDependents()[0] != "app" {
		t.Fatalf("unexpected removal preview: %v, %v", remove, err)
	}

	values["count"] = &rpc.ParameterValue{Value: &rpc.ParameterValue_StringValue{StringValue: secret}}
	if _, err := client.ValidatePreset(ctx, &rpc.ValidatePresetRequest{
		PresetId: "private", Parameters: values,
	}); status.Code(err) != codes.InvalidArgument || strings.Contains(err.Error(), secret) {
		t.Fatal("expected a safe manifest validation error")
	}
	values["count"] = &rpc.ParameterValue{}
	if _, err := client.PreviewAdd(ctx, &rpc.PreviewAddRequest{
		PresetId: "private", Parameters: values,
	}); status.Code(err) != codes.InvalidArgument {
		t.Fatalf("expected rejection of an empty oneof: %v", err)
	}
	if _, err := client.PreviewAdd(ctx, &rpc.PreviewAddRequest{PresetId: "private", ComposeFile: "../outside.yaml"}); status.Code(err) != codes.InvalidArgument {
		t.Fatalf("expected path rejection: %v", err)
	}
	const bundle = "format_version: 1\npresets: [{id: private, params: {count: 9007199254740993}}]"
	plan, err := client.PreviewBundle(ctx, &rpc.PreviewBundleRequest{Bundle: bundle})
	if err != nil || len(plan.GetFiles()) != 1 || plan.GetFiles()[0].GetPath() != "compose.yaml" ||
		plan.GetFiles()[0].GetAction() != rpc.FileAction_FILE_ACTION_CREATE || !strings.Contains(plan.GetDiff(), "9007199254740993") {
		t.Fatalf("unexpected bundle preview: %v, %v", plan, err)
	}
	for _, req := range []*rpc.PreviewBundleRequest{
		{Bundle: bundle, ComposeFile: "../outside.yaml"},
		{Bundle: bundle, ComposeFile: "nested/compose.yaml"},
		{Bundle: bundle, ComposeFile: "compose.dev.yaml", BaseFile: "../outside.yaml"},
		{Bundle: bundle, ComposeFile: filepath.Join(project, "compose.yaml")},
	} {
		if reply, err := client.PreviewBundle(ctx, req); status.Code(err) != codes.InvalidArgument ||
			!strings.Contains(status.Convert(err).Message(), "file names in the configured project directory") || reply != nil {
			t.Fatalf("expected bundle path rejection: %v, %v", reply, err)
		}
	}
	if _, err := client.PreviewRemove(ctx, &rpc.PreviewRemoveRequest{Service: "cache", ComposeFile: "missing.yaml"}); status.Code(err) != codes.FailedPrecondition {
		t.Fatalf("expected rejection of missing file: %v", err)
	}

	for file, want := range map[string]string{"base.yaml": base, "compose.dev.yaml": overlay} {
		got, err := os.ReadFile(filepath.Join(project, file))
		if err != nil || string(got) != want {
			t.Fatalf("preview changed %s: %v", file, err)
		}
	}
	entries, err := os.ReadDir(project)
	if err != nil || len(entries) != 2 {
		t.Fatalf("preview altered project inventory: %v, %v", entries, err)
	}
}

func TestGRPCFlags(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	for _, args := range [][]string{{"--listen", "0.0.0.0:0"}, {"--project-dir", ""}, {"--preset-dir", filepath.Join(t.TempDir(), "no-catalog")}, {"bad"}} {
		if err := run(ctx, args, io.Discard, io.Discard); err == nil {
			t.Errorf("expected startup error for %v", args)
		}
	}
	if err := run(ctx, []string{"--help"}, io.Discard, io.Discard); err != nil {
		t.Fatal(err)
	}
}

const previewStartupTimeout = 15 * time.Second

func grpcClient(t *testing.T, project, catalog string, stderr io.Writer) rpc.RdtPreviewClient {
	t.Helper()
	var address string
	if binary := os.Getenv("RDT_GRPC_TEST_BIN"); binary != "" {
		cmd := exec.CommandContext(t.Context(), binary, "--project-dir", project, "--preset-dir", catalog)
		cmd.WaitDelay = 5 * time.Second
		cmd.Env = append(os.Environ(), "PATH=")
		cmd.Stderr = stderr
		out, err := cmd.StdoutPipe()
		if err != nil {
			t.Fatal(err)
		}
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
		})
		startup := time.AfterFunc(previewStartupTimeout, func() { _ = out.Close() })
		endpoint, err := bufio.NewReader(out).ReadString('\n')
		if !startup.Stop() {
			t.Fatal("timed out waiting for the gRPC endpoint")
		}
		if err != nil {
			t.Fatal(err)
		}
		address = strings.TrimPrefix(strings.TrimSpace(endpoint), "http://")
	} else {
		listener, err := net.Listen("tcp4", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		server := grpc.NewServer()
		rpc.RegisterRdtPreviewServer(server, previewServer{projectDir: project, catalogDir: catalog})
		go func() { _ = server.Serve(listener) }()
		t.Cleanup(server.Stop)
		address = listener.Addr().String()
	}

	conn, err := grpc.NewClient(address, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	return rpc.NewRdtPreviewClient(conn)
}

func write(t *testing.T, path, text string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}
