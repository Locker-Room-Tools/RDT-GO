package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestRPC(t *testing.T) {
	project, catalog := t.TempDir(), t.TempDir()
	fixture := filepath.Join(catalog, "private")
	if err := os.Mkdir(fixture, 0o700); err != nil {
		t.Fatal(err)
	}
	writeFixture(t, filepath.Join(fixture, "preset.yaml"), `format_version: 1
id: private
compose: compose.tmpl
parameters:
  count: {type: integer, min: 9007199254740993, max: 9007199254740993, required: true}
  token: {type: string, required: true, secret: true}
`)
	writeFixture(t, filepath.Join(fixture, "compose.tmpl"), `services:
  private:
    image: alpine:3
    environment:
      TOKEN: {{ quote .Params.token }}
      COUNT: "{{ .Params.count }}"
`)
	const base = "services:\n  app: {image: alpine:3, depends_on: [cache]}\n  cache: {image: redis:alpine}\n"
	const overlay = "services:\n  cache: {restart: always}\n"
	writeFixture(t, filepath.Join(project, "base.yaml"), base)
	writeFixture(t, filepath.Join(project, "compose.dev.yaml"), overlay)

	endpoint := startRPC(t, project, catalog)
	const secret = "synthetic-rpc-secret"
	const presetArgs = `"preset":"private","params":{"count":9007199254740993,"token":"` + secret + `"}`

	for _, test := range []struct {
		name, method, params string
		want                 string
		code                 int
		kind                 string
	}{
		{name: "catalog", method: "v1.preset.list", want: `"presets":["private"]`},
		{name: "show", method: "v1.preset.show", params: `{"preset":"private"}`, want: `"secret":true`},
		{name: "exact integer", method: "v1.preset.validate", params: "{" + presetArgs + "}", want: `"valid":true`},
		{name: "invalid type", method: "v1.preset.validate", params: `{"preset":"private","params":{"count":"` + secret + `"}}`, code: -32000, kind: "preset_error"},
		{name: "add preview", method: "v1.compose.addPreview", params: "{" + presetArgs + `,"compose_file":"compose.dev.yaml","base_file":"base.yaml"}`, want: "[redacted]"},
		{name: "remove preview", method: "v1.compose.removePreview", params: `{"service":"cache","compose_file":"compose.dev.yaml","base_file":"base.yaml"}`, want: `"service_present":true,"dependents":["app"]`},
		{name: "wrong project", method: "v1.compose.removePreview", params: `{"service":"cache","compose_file":"../outside.yaml"}`, code: -32602},
		{name: "missing file", method: "v1.compose.removePreview", params: `{"service":"cache"}`, code: -32000, kind: "project_error"},
		{name: "no preset", method: "v1.preset.show", code: -32602},
		{name: "no service", method: "v1.compose.removePreview", code: -32602},
		{name: "unknown catalog entry", method: "v1.preset.show", params: `{"preset":"missing"}`, code: -32000, kind: "catalog_error"},
		{name: "unknown property", method: "v1.preset.list", params: `{"` + secret + `":true}`, code: -32602},
		{name: "positional params", method: "v1.preset.list", params: `["` + secret + `"]`, code: -32602},
		{name: "duplicate dynamic key", method: "v1.preset.validate", params: `{"preset":"private","params":{"token":"","token":"` + secret + `"}}`, code: -32602},
		{name: "no write method", method: "v1.compose.remove", code: -32601},
	} {
		t.Run(test.name, func(t *testing.T) {
			request := fmt.Sprintf(`{"jsonrpc":"2.0","id":9007199254740993,"method":%q`, test.method)
			if test.params != "" {
				request += `,"params":` + test.params
			}
			status, body := post(t, endpoint, request+"}")
			if status != http.StatusOK || strings.Contains(body, secret) {
				t.Fatal("expected a safe JSON-RPC response")
			}
			var reply response
			if err := json.Unmarshal([]byte(body), &reply); err != nil {
				t.Fatal(err)
			}
			if reply.Version != "2.0" || string(reply.ID) != "9007199254740993" {
				t.Fatalf("unexpected protocol envelope: %s", body)
			}
			if test.code == 0 {
				if reply.Error != nil || !strings.Contains(body, test.want) {
					t.Fatalf("unexpected result: %s", body)
				}
			} else if reply.Error == nil || reply.Error.Code != test.code ||
				(test.kind != "" && (reply.Error.Data == nil || reply.Error.Data.Code != test.kind)) ||
				reply.Result != nil {
				t.Fatalf("unexpected error: %s", body)
			}
		})
	}

	t.Run("protocol", func(t *testing.T) {
		for _, test := range []struct {
			payload string
			want    string
			status  int
		}{
			{`{`, `"code":-32700`, 200},
			{`[]`, `"code":-32600`, 200},
			{`{"jsonrpc":"2.0","id":true,"method":"v1.preset.list"}`, `"id":null,"error":{"code":-32600`, 200},
			{`{"jsonrpc":"2.0","method":"v1.preset.list"}`, "", 204},
			{`[{"jsonrpc":"2.0","method":"v1.preset.list"}]`, "", 204},
			{`[{"jsonrpc":"2.0","method":"v1.preset.list","id":"catalog"},{"jsonrpc":"2.0","method":"v1.preset.list"},7]`, `"id":"catalog","result":`, 200},
			{strings.Repeat("x", maxBodyBytes+1), "256 KiB", 413},
		} {
			status, body := post(t, endpoint, test.payload)
			if status != test.status || !strings.Contains(body, test.want) || (status == 204 && body != "") {
				t.Errorf("unexpected response %d: %s", status, body)
			}
		}
	})

	for name, want := range map[string]string{"base.yaml": base, "compose.dev.yaml": overlay} {
		data, err := os.ReadFile(filepath.Join(project, name))
		if err != nil || !bytes.Equal(data, []byte(want)) {
			t.Fatalf("preview changed %s: %v", name, err)
		}
	}
	entries, err := os.ReadDir(project)
	if err != nil || len(entries) != 2 {
		t.Fatalf("preview changed project inventory: %v, %v", entries, err)
	}
}

func TestOpenRPCMethods(t *testing.T) {
	data, err := os.ReadFile("../../api/openrpc.json")
	if err != nil {
		t.Fatal(err)
	}
	var contract struct {
		Methods []struct {
			Name string `json:"name"`
		} `json:"methods"`
	}
	if err := json.Unmarshal(data, &contract); err != nil {
		t.Fatal(err)
	}
	var documented []string
	for _, method := range contract.Methods {
		documented = append(documented, method.Name)
	}
	slices.Sort(documented)
	if got := slices.Sorted(maps.Keys(methods(".", ""))); !slices.Equal(got, documented) {
		t.Fatalf("registered methods %v differ from OpenRPC %v", got, documented)
	}
}

func TestHTTPBoundary(t *testing.T) {
	const address = "127.0.0.1:51321"
	handler := newHandler(address, t.TempDir(), "")
	for _, test := range []struct {
		method, target, contentType string
		code                        int
	}{
		{http.MethodPost, "http://example.test:51321/rpc", "application/json", 400},
		{http.MethodPost, "http://" + address + "/api", "application/json", 404},
		{http.MethodGet, "http://" + address + "/rpc", "", 405},
		{http.MethodPost, "http://" + address + "/rpc", "text/plain", 415},
		{http.MethodPost, "http://" + address + "/rpc", "application/json;charset=iso-8859-1", 415},
		{http.MethodPost, "http://localhost:51321/rpc", "application/json;charset=UTF-8", 200},
	} {
		request := httptest.NewRequest(test.method, test.target, strings.NewReader("{}"))
		request.Header.Set("Content-Type", test.contentType)
		reply := httptest.NewRecorder()
		handler.ServeHTTP(reply, request)
		if reply.Code != test.code {
			t.Errorf("%s %s: status = %d, want %d", test.method, test.target, reply.Code, test.code)
		}
	}

	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := run(ctx, []string{"--listen", "0.0.0.0:0"}, io.Discard, io.Discard); err == nil ||
		!strings.Contains(err.Error(), "loopback") {
		t.Fatalf("expected rejection of non-loopback listener: %v", err)
	}
	var out bytes.Buffer
	if err := run(ctx, []string{"--project-dir", t.TempDir()}, &out, io.Discard); err != nil ||
		!strings.HasPrefix(out.String(), "http://127.0.0.1:") {
		t.Fatalf("expected a local endpoint and clean shutdown: %s, %v", &out, err)
	}
}

func startRPC(t *testing.T, project, catalog string) string {
	t.Helper()
	if binary := os.Getenv("RDT_RPC_TEST_BIN"); binary != "" {
		ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
		t.Cleanup(cancel)
		cmd := exec.CommandContext(ctx, binary, "--project-dir", project, "--preset-dir", catalog)
		cmd.Env = append(os.Environ(), "PATH=")
		cmd.Stderr = os.Stderr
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
		address, err := bufio.NewReader(out).ReadString('\n')
		if err != nil {
			t.Fatal(err)
		}
		return strings.TrimSpace(address)
	}

	server := httptest.NewUnstartedServer(nil)
	server.Config.Handler = newHandler(server.Listener.Addr().String(), project, catalog)
	server.Start()
	t.Cleanup(server.Close)
	return server.URL + "/rpc"
}

func post(t *testing.T, endpoint, body string) (int, string) {
	t.Helper()
	client := &http.Client{Timeout: 5 * time.Second}
	reply, err := client.Post(endpoint, "application/json", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	defer reply.Body.Close()
	data, err := io.ReadAll(reply.Body)
	if err != nil {
		t.Fatal(err)
	}
	return reply.StatusCode, string(data)
}

func writeFixture(t *testing.T, path, text string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}
