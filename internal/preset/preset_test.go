package preset

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

func TestOptionalHostPortPublication(t *testing.T) {
	for _, tc := range []struct {
		name, id, domain string
		ports            []string
	}{
		{name: "postgres", id: "postgres", ports: []string{"127.0.0.1:5432:5432"}},
		{name: "nginx proxy", id: "nginx-proxy", ports: []string{"80:80"}},
		{name: "caddy loopback", id: "caddy", ports: []string{"127.0.0.1:8081:80"}},
		{name: "caddy with domain", id: "caddy", domain: "example.test", ports: []string{"80:80", "443:443"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			params := map[string]any{}
			if tc.domain != "" {
				params["domain"] = tc.domain
			}
			enabled, err := Render(tc.id, "", params)
			if err != nil {
				t.Fatal(err)
			}
			var published struct {
				Services map[string]struct{ Ports []string }
			}
			if err := yaml.Unmarshal(enabled.Compose, &published); err != nil {
				t.Fatal(err)
			}
			if got := published.Services[tc.id].Ports; !slices.Equal(got, tc.ports) {
				t.Fatalf("default ports = %v, want %v", got, tc.ports)
			}

			params["publish"] = TextValue("false")
			disabled, err := Render(tc.id, "", params)
			if err != nil {
				t.Fatal(err)
			}
			type composeModel struct {
				Services map[string]map[string]any
				Volumes  map[string]any
			}
			var before, after composeModel
			if err := yaml.Unmarshal(enabled.Compose, &before); err != nil {
				t.Fatal(err)
			}
			if err := yaml.Unmarshal(disabled.Compose, &after); err != nil {
				t.Fatal(err)
			}
			delete(before.Services[tc.id], "ports")
			if !reflect.DeepEqual(before, after) || !reflect.DeepEqual(enabled.Files, disabled.Files) {
				t.Fatalf("disabling publication should only remove ports:\n%s", disabled.Compose)
			}
		})
	}
}

func TestPostgres(t *testing.T) {
	result, err := Render("postgres", "", map[string]any{"port": TextValue("15432")})
	if err != nil {
		t.Fatal(err)
	}

	var compose struct {
		Services map[string]struct {
			Ports       []string
			Environment map[string]string
			Volumes     []string
			Healthcheck struct{ Test []string }
		}
		Volumes map[string]any
	}
	if err := yaml.Unmarshal(result.Compose, &compose); err != nil {
		t.Fatal(err)
	}

	service := compose.Services["postgres"]
	if len(service.Ports) != 1 || service.Ports[0] != "127.0.0.1:15432:5432" {
		t.Errorf("unexpected ports %v", service.Ports)
	}

	for _, key := range []string{"POSTGRES_USER", "POSTGRES_PASSWORD", "POSTGRES_DB"} {
		if service.Environment[key] != "${"+key+":?set "+key+"}" {
			t.Errorf("missing Compose environment reference for %s", key)
		}
	}

	if _, ok := compose.Volumes["postgres-data"]; !ok || len(service.Volumes) != 1 || service.Volumes[0] != "postgres-data:/var/lib/postgresql/data" {
		t.Errorf("unexpected volumes %v and %v", compose.Volumes, service.Volumes)
	}
	if len(service.Healthcheck.Test) != 2 || !strings.Contains(service.Healthcheck.Test[1], "pg_isready") {
		t.Errorf("unexpected healthcheck %v", service.Healthcheck.Test)
	}
}

func TestMountUsesRenderedFile(t *testing.T) {
	for _, tc := range []struct {
		id, catalog, file, target, content string
	}{
		{"nginx-proxy", "", "nginx.conf", "/etc/nginx/nginx.conf", `set $backend "http://app:8000";`},
		{"example-web", filepath.Join("..", "..", "examples", "presets"), "default.conf", "/etc/nginx/conf.d/default.conf", `return 200 "Hello from example-web\n";`},
	} {
		t.Run(tc.id, func(t *testing.T) {
			result, err := Render(tc.id, tc.catalog, map[string]any{
				"config_dir": "./custom", "image": "nginx:1.28-alpine", "port": int64(8081),
			})
			if err != nil {
				t.Fatal(err)
			}

			file := "custom/" + tc.file
			if len(result.Files) != 1 || result.Files[0].Path != file || !strings.Contains(string(result.Files[0].Data), tc.content) {
				t.Fatalf("unexpected rendered files %v", result.Files)
			}

			var compose struct {
				Services map[string]struct {
					Image   string
					Ports   []string
					Volumes []struct {
						Type, Source, Target string
						ReadOnly             bool `yaml:"read_only"`
					}
				}
			}
			if err := yaml.Unmarshal(result.Compose, &compose); err != nil {
				t.Fatal(err)
			}

			service := compose.Services[tc.id]
			if service.Image != "nginx:1.28-alpine" || len(service.Ports) != 1 || service.Ports[0] != "8081:80" || len(service.Volumes) != 1 {
				t.Fatalf("unexpected service %+v", service)
			}
			mount := service.Volumes[0]
			if mount.Type != "bind" || mount.Source != "./"+file || mount.Target != tc.target || !mount.ReadOnly {
				t.Errorf("unexpected mount %+v", mount)
			}
		})
	}
}

const localManifest = "format_version: 1\nid: local\ncompose: service.tmpl\n"

func TestValidation(t *testing.T) {
	for _, tc := range []struct {
		name, manifest, compose, want string
		overrides                     map[string]any
	}{
		{name: "version", manifest: strings.Replace(localManifest, "version: 1", "version: 2", 1), want: "format_version"},
		{name: "unknown field", manifest: localManifest + "hooks: {}\n", want: "valid manifest"},
		{name: "multiple documents", manifest: localManifest + "---\n{}\n", want: "valid manifest"},
		{name: "missing required", manifest: localManifest + "parameters: {port: {type: integer, required: true}}", want: "is required"},
		{name: "strict default", manifest: localManifest + "parameters: {port: {type: integer, default: '42'}}", want: "default must be a YAML integer", overrides: map[string]any{"port": TextValue("42")}},
		{name: "strict boolean", manifest: localManifest + "parameters: {enabled: {type: boolean}}", want: "must be a boolean", overrides: map[string]any{"enabled": TextValue("hidden-value")}},
		{name: "unknown override", manifest: localManifest, want: "unknown parameter", overrides: map[string]any{"other": "hidden-value"}},
		{name: "missing template key", manifest: localManifest, compose: "\n{{ .Params.missing }}", want: `template "service.tmpl": cannot execute template at line 2`},
		{name: "template syntax", manifest: localManifest, compose: "\n\n{{ hiddenValue }}", want: `template "service.tmpl": invalid template syntax at line 3`},
		{name: "secret path", manifest: localManifest + "parameters: {token: {type: string, secret: true}}\nfiles: {output: {source: service.tmpl, path: '{{ .Params.token }}'}}", want: "preset.yaml files.output.path: cannot execute template at line 1", overrides: map[string]any{"token": "hidden-value"}},
		{name: "secret template error", manifest: localManifest + "parameters: {token: {type: string, secret: true}}", compose: "{{ call .Params.token }}", want: "cannot execute template", overrides: map[string]any{"token": "hidden-value"}},
		{name: "duplicate normalized path", manifest: localManifest + "files: {a: {source: service.tmpl, path: './file'}, b: {source: service.tmpl, path: file}}", want: "duplicate file output path"},
		{name: "overlapping paths", manifest: localManifest + "files: {a: {source: service.tmpl, path: file}, b: {source: service.tmpl, path: file/child}}", want: "contains another file output path"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			catalog := localPreset(t, tc.manifest, tc.compose)
			result, err := Render("local", catalog, tc.overrides)
			if err == nil || !strings.Contains(err.Error(), tc.want) || strings.Contains(err.Error(), "hidden-value") || strings.Contains(err.Error(), "hiddenValue") {
				t.Fatalf("expected error containing %q without parameter values, got %v", tc.want, err)
			}

			if len(result.Compose) != 0 || len(result.Files) != 0 {
				t.Error("invalid preset returned output")
			}
		})
	}
}

func TestIntegerBounds(t *testing.T) {
	for _, tc := range []struct {
		name, declaration, input, want string
	}{
		{"lower endpoint", "type: integer, min: 1, max: 65535", "1", ""},
		{"upper endpoint", "type: integer, min: 1, max: 65535", "65535", ""},
		{"above range", "type: integer, min: 1, max: 65535", "70000", "must be between 1 and 65535 (inclusive)"},
		{"below range", "type: integer, min: 1, max: 65535", "0", "must be between 1 and 65535 (inclusive)"},
		{"min only", "type: integer, min: -2", "-3", "must be at least -2"},
		{"max only", "type: integer, max: 0", "1", "must be at most 0"},
		{"equal limits", "type: integer, min: 0, max: 0", "", ""},
		{"signed endpoints", "type: integer, min: -9223372036854775808, max: 9223372036854775807", "-9223372036854775808", ""},
		{"optional zero outside range", "type: integer, min: 1", "", "must be at least 1"},
		{"invalid default with override", "type: integer, min: 1, default: 0", "2", "default must be at least 1"},
		{"reversed limits", "type: integer, min: 2, max: 1", "", "min must be less than or equal to max"},
		{"fractional bound", "type: integer, min: 1.5", "", "min must be a YAML integer"},
		{"quoted bound", "type: integer, min: '1'", "", "min must be a YAML integer"},
		{"null bound", "type: integer, max: null", "", "max must be a YAML integer"},
		{"bound outside signed range", "type: integer, max: 9223372036854775808", "", "max must be a YAML integer"},
		{"string with bound", "type: string, min: 1", "", "min and max are only supported on integer parameters"},
		{"secret range", "type: integer, secret: true, min: 54321, max: 54321", "987654", "is outside the allowed integer range"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			manifest := localManifest + "parameters: {port: {" + tc.declaration + "}}\n"
			catalog := localPreset(t, manifest, "{{ .Params.port }}")

			overrides := make(map[string]any)
			if tc.input != "" {
				overrides["port"] = TextValue(tc.input)
			}

			result, err := Render("local", catalog, overrides)
			if tc.want == "" {
				want := tc.input
				if want == "" {
					want = "0"
				}
				if err != nil || string(result.Compose) != want {
					t.Fatalf("want value %q, got %q and %v", want, result.Compose, err)
				}
				return
			}

			if err == nil || !strings.Contains(err.Error(), `parameter "port" `+tc.want) ||
				strings.Contains(err.Error(), "987654") || strings.Contains(err.Error(), "54321") {
				t.Fatalf("want safe parameter error %q, got %v", tc.want, err)
			}
		})
	}
}

func TestRejectsUnsafeOutputPaths(t *testing.T) {
	manifest := localManifest + "parameters: {output: {type: string}}\nfiles: {out: {source: service.tmpl, path: '{{ .Params.output }}'}}"
	catalog := localPreset(t, manifest, "")
	for _, name := range []string{"", ".", "../hidden-value", "sub/../hidden-value", "/hidden-value", `C:\hidden-value`, "C:/hidden-value", "${hidden-value}/file", "hidden-value\n"} {
		t.Run(name, func(t *testing.T) {
			_, err := Render("local", catalog, map[string]any{"output": name})
			if err == nil || !strings.Contains(err.Error(), "invalid output path") || strings.Contains(err.Error(), "hidden-value") {
				t.Fatalf("expected safe output-path error, got %v", err)
			}
		})
	}
}

func TestSecretAndYAMLQuote(t *testing.T) {
	manifest := localManifest + "parameters: {token: {type: string, required: true, secret: true}, enabled: {type: boolean, default: true}}\n"
	catalog := localPreset(t, manifest, "token: {{ .Params.token | quote }}\nenabled: {{ .Params.enabled }}\n")

	token := "on: # \"quoted\"\nnull\t\\\u0001"
	result, err := Render("local", catalog, map[string]any{"token": token})
	if err != nil {
		t.Fatal(err)
	}

	var decoded struct {
		Token   string
		Enabled bool
	}
	if err := yaml.Unmarshal(result.Compose, &decoded); err != nil {
		t.Fatal(err)
	}

	if decoded.Token != token || !decoded.Enabled || !result.HasSecrets {
		t.Error("rendered values or secret flag were incorrect")
	}
}

func TestLocalTemplateCannotEscapePreset(t *testing.T) {
	catalog := localPreset(t, strings.Replace(localManifest, "service.tmpl", "link.tmpl", 1), "")
	if err := os.WriteFile(filepath.Join(catalog, "outside.tmpl"), []byte("outside"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("../outside.tmpl", filepath.Join(catalog, "local", "link.tmpl")); err != nil {
		t.Fatal(err)
	}

	if _, err := Render("local", catalog, nil); err == nil || !strings.Contains(err.Error(), "readable regular file") {
		t.Fatalf("expected escaping symlink to be rejected, got %v", err)
	}
}

func localPreset(t *testing.T, manifest, compose string) string {
	t.Helper()
	catalog := t.TempDir()
	dir := filepath.Join(catalog, "local")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}

	for name, data := range map[string]string{"preset.yaml": manifest, "service.tmpl": compose} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return catalog
}

func TestRejectParamUsesDeclaredNames(t *testing.T) {
	manifest := localManifest + "parameters: {token: {type: string, required: true, secret: true}}\n"
	const privateValue = "synthetic-template-secret"
	for _, test := range []struct {
		source, want string
	}{
		{`{{ rejectParam "token" }}`, `parameter "token" conflicts with the selected preset settings`},
		{`{{ rejectParam .Params.token }}`, "cannot execute template"},
	} {
		catalog := localPreset(t, manifest, test.source)
		_, err := Render("local", catalog, map[string]any{"token": privateValue})
		if err == nil || !strings.Contains(err.Error(), test.want) || strings.Contains(err.Error(), privateValue) {
			t.Fatalf("expected a safe rejection with %q, got %v", test.want, err)
		}
	}
}
