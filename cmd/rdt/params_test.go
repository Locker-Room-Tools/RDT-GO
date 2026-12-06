package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/iotest"
)

func TestReadParams(t *testing.T) {
	values, err := readParams(strings.NewReader(`{"label":"007","port":9223372036854775807,"publish":false}`))
	if err != nil || values["label"] != "007" || values["port"] != int64(9223372036854775807) || values["publish"] != false {
		t.Fatalf("unexpected native parameters: %v, %v", values, err)
	}

	atLimit := "{}" + strings.Repeat(" ", maxParamsBytes-2)
	if _, err := readParams(strings.NewReader(atLimit)); err != nil {
		t.Fatalf("expected a document at the size limit to pass: %v", err)
	}
	if _, err := readParams(iotest.ErrReader(errors.New("synthetic-secret"))); err == nil ||
		!strings.Contains(err.Error(), "cannot read") || strings.Contains(err.Error(), "synthetic-secret") {
		t.Fatalf("expected a safe read error, got %v", err)
	}

	for _, test := range []struct {
		name, input, want string
	}{
		{"empty", "", "exactly one UTF-8 JSON object"},
		{"non-object", `["synthetic-secret"]`, "exactly one UTF-8 JSON object"},
		{"malformed", `{"token":"synthetic-secret"`, "exactly one UTF-8 JSON object"},
		{"extra document", `{} {"token":"synthetic-secret"}`, "exactly one UTF-8 JSON object"},
		{"duplicate", `{"synthetic-secret":0,"synthetic\u002dsecret":1}`, "duplicate parameter name"},
		{"null", `{"token":null}`, "must be strings, booleans, or integers"},
		{"array", `{"token":["synthetic-secret"]}`, "must be strings, booleans, or integers"},
		{"nested object", `{"token":{"secret":"synthetic-secret"}}`, "must be strings, booleans, or integers"},
		{"fraction", `{"port":1.5}`, "signed 64-bit integers"},
		{"exponent", `{"port":1e3}`, "signed 64-bit integers"},
		{"overflow", `{"port":9223372036854775808}`, "signed 64-bit integers"},
		{"over limit", atLimit + " ", "exceed 64 KiB"},
		{"invalid encoding", "{\"token\":\"\xff\"}", "exactly one UTF-8 JSON object"},
	} {
		t.Run(test.name, func(t *testing.T) {
			_, err := readParams(strings.NewReader(test.input))
			if err == nil || !strings.Contains(err.Error(), test.want) || strings.Contains(err.Error(), "synthetic-secret") {
				t.Errorf("expected safe diagnostic %q, got %v", test.want, err)
			}
		})
	}
}

func TestParamsStdinUsesPresetValidation(t *testing.T) {
	for _, test := range []struct {
		name, input, want string
	}{
		{"integer string", `{"port":"8181"}`, `parameter "port" must be an integer`},
		{"boolean string", `{"publish":"true"}`, `parameter "publish" must be a boolean`},
		{"string boolean", `{"image":false}`, `parameter "image" must be a string`},
		{"integer range", `{"port":65536}`, "must be between 1 and 65535"},
		{"unknown parameter", `{"synthetic-secret":"another-secret"}`, "unknown parameter"},
	} {
		t.Run(test.name, func(t *testing.T) {
			var out bytes.Buffer
			err := run([]string{"--json", "preset", "validate", "redis", "--params-stdin"}, strings.NewReader(test.input), &out)
			var response decodedResponse
			if parseErr := json.Unmarshal(out.Bytes(), &response); parseErr != nil {
				t.Fatal(parseErr)
			}
			var reported *reportedError
			if !errors.As(err, &reported) || reported.exitCode != 1 || response.Error == nil ||
				!strings.Contains(response.Error.Message, test.want) ||
				strings.Contains(out.String(), "synthetic-secret") || strings.Contains(out.String(), "another-secret") {
				t.Errorf("expected safe preset failure %q, got %v and %s", test.want, err, &out)
			}
		})
	}

	var out bytes.Buffer
	args := []string{"--json", "preset", "validate", "redis", "--params-stdin", "--set", "port=6379"}
	err := run(args, iotest.ErrReader(errors.New("stdin was read")), &out)
	var reported *reportedError
	if !errors.As(err, &reported) || reported.exitCode != 2 || !strings.Contains(out.String(), "cannot be combined") {
		t.Fatalf("expected incompatible flags, got %v and %s", err, &out)
	}
}

func TestParamsStdinRedactsSecrets(t *testing.T) {
	catalog := t.TempDir()
	writeJSONFixture(t, filepath.Join(catalog, "private", "preset.yaml"), `format_version: 1
id: private
compose: compose.tmpl
parameters:
  token: {type: string, required: true, secret: true}
`)
	writeJSONFixture(t, filepath.Join(catalog, "private", "compose.tmpl"), `services:
  private:
    image: alpine:3
    environment:
      TOKEN: {{ quote .Params.token }}
`)
	project := t.TempDir()
	target := filepath.Join(project, "compose.yaml")
	baseArgs := []string{"--json", "add", "private", "--preset-dir", catalog, "-f", target, "--params-stdin"}
	const secret = "synthetic-private-token"
	const document = `{"token":"` + secret + `"}`

	for _, test := range []struct {
		name, input string
		extra       []string
		want        string
	}{
		{"malformed", document + "false", nil, `"code":"invalid_arguments"`},
		{"preview", document, []string{"--dry-run"}, "[redacted]"},
	} {
		t.Run(test.name, func(t *testing.T) {
			var out bytes.Buffer
			_ = run(append(baseArgs, test.extra...), strings.NewReader(test.input), &out)
			if !strings.Contains(out.String(), test.want) || strings.Contains(out.String(), secret) {
				t.Fatalf("unexpected response: %s", &out)
			}
			if _, err := os.Stat(target); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("unexpected Compose file: %v", err)
			}
		})
	}

	if err := run(baseArgs, strings.NewReader(document), io.Discard); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(target)
	if err != nil || !bytes.Contains(data, []byte(secret)) {
		t.Fatalf("expected the explicit template output to contain the supplied value: %v", err)
	}
}
