package preset

import (
	"slices"
	"strings"
	"testing"
	"testing/fstest"
)

func TestBuiltinInstanceCatalog(t *testing.T) {
	ids, err := List("")
	if err != nil {
		t.Fatal(err)
	}
	var named []string
	for _, id := range ids {
		if SupportsInstances(id) {
			named = append(named, id)
		}
	}
	want := []string{"grafana", "kafka", "kafka-ui", "mariadb", "mongo-express", "mongodb", "mysql", "pgadmin", "phpmyadmin", "postgres", "prometheus", "rabbitmq", "redis", "valkey"}
	if !slices.Equal(named, want) {
		t.Fatalf("named presets: %v", named)
	}
	for id, consumer := range map[string]string{"postgres": "pgadmin", "mysql": "phpmyadmin", "mariadb": "phpmyadmin", "mongodb": "mongo-express", "kafka": "kafka-ui", "prometheus": "grafana"} {
		if got := InstanceConsumers(id); !slices.Equal(got, []string{consumer}) {
			t.Errorf("%s consumers: %v", id, got)
		}
		provider, err := LoadInstance(id, "", "source")
		if err != nil {
			t.Fatal(err)
		}
		result, err := provider.Render(nil)
		provider.Close()
		if err != nil || !strings.Contains(string(result.Compose), "healthcheck:") || strings.Contains(string(result.Compose), "disable: true") {
			t.Errorf("%s must render a healthcheck: %v", id, err)
		}
	}
	info, err := BuiltinInstance("phpmyadmin")
	if err != nil {
		t.Fatal(err)
	}
	info.Reference.Providers[0] = "changed"
	if !slices.Equal(InstanceConsumers("mysql"), []string{"phpmyadmin"}) {
		t.Fatal("caller mutated the embedded catalog")
	}
}

func TestInstanceDeclarations(t *testing.T) {
	const header = `format_version: 1
id: client
parameters:
  address: {type: string}
  password: {type: string, secret: true}
  listener: {type: integer, min: 1, max: 65535, default: 9000}
  token: {type: integer, min: 1, max: 65535, default: 42, secret: true}
  bad: {type: integer, min: 0, max: 65536}
instance:
  storage: none
`
	const link = "  reference: {parameter: address, providers: [server], required: false, value: host_port}\n"
	for _, tc := range []struct{ name, decl, field string }{
		{"storage", strings.Replace(header, "none", "other", 1), "storage"},
		{"unknown", header + "  extra: DO_NOT_PRINT\n", "manifest"},
		{"duplicate", header + "  storage: data\n", "manifest"},
		{"port range", header + "  service_port: 65536\n", "service_port"},
		{"quoted port", header + "  service_port: '80'\n", "service_port"},
		{"ambiguous port", header + "  service_port: 80\n  service_port_parameter: listener\n", "service_port"},
		{"bounds", header + "  service_port_parameter: bad\n", "service_port_parameter"},
		{"secret listener", header + "  service_port_parameter: token\n", "service_port_parameter"},
		{"missing provider", header + link, "providers"},
		{"empty providers", header + strings.Replace(link, "[server]", "[]", 1), "providers"},
		{"duplicate providers", header + strings.Replace(link, "server", "server, server", 1), "providers"},
		{"self", header + strings.Replace(link, "server", "client", 1), "providers"},
		{"wrong type", header + strings.Replace(link, "address", "listener", 1), "parameter"},
		{"secret", header + strings.Replace(link, "address", "password", 1), "parameter"},
		{"required missing", header + strings.Replace(link, "required: false, ", "", 1), "required"},
		{"required string", header + strings.Replace(link, "false", "'false'", 1), "required"},
		{"unknown format", header + strings.Replace(link, "host_port", "DO_NOT_PRINT", 1), "value"},
		{"host missing port", header + strings.Replace(link, "host_port", "host", 1), "port_parameter"},
		{"secret destination", header + strings.Replace(link, "host_port", "host, port_parameter: token", 1), "port_parameter"},
		{"extra destination", header + strings.Replace(link, "host_port", "http_url, port_parameter: listener", 1), "port_parameter"},
		{"consumer with endpoint", header + link + "  service_port: 80\n", "reference"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			source := fstest.MapFS{"preset.yaml": &fstest.MapFile{Data: []byte(tc.decl)}}
			m, err := readManifest(source, "client", true)
			if err == nil {
				var info InstanceInfo
				info, err = instanceInfo(m)
				if err == nil {
					err = validateProviders(map[string]InstanceInfo{"client": info})
				}
			}
			if err == nil || !strings.Contains(err.Error(), tc.field) || strings.Contains(err.Error(), "DO_NOT_PRINT") {
				t.Fatalf("expected safe %s diagnostic, got %v", tc.field, err)
			}
		})
	}
	source := fstest.MapFS{"preset.yaml": &fstest.MapFile{Data: []byte(header + link)}}
	if _, err := readManifest(source, "client", false); err == nil || !strings.Contains(err.Error(), "built-in") {
		t.Fatalf("local declaration: %v", err)
	}
}
