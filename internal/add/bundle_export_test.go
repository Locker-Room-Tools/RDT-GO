package add

import (
	"bytes"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

func TestExportBundleRoundTrip(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	t.Setenv("RDT_ORDERS_DB_POSTGRES_PASSWORD", "never-include-this")
	for _, tc := range []struct {
		name  string
		input []PresetRequest
	}{
		{"v1", []PresetRequest{{ID: "redis", Overrides: map[string]any{"publish": true, "port": int64(16379)}}, {ID: "postgres"}, {ID: "mysql"}, {ID: "mariadb"}, {ID: "mongodb"}, {ID: "pgadmin"}}},
		{"v2", []PresetRequest{{ID: "postgres", Name: "orders-db", Overrides: map[string]any{"port": int64(15432)}}, {ID: "postgres", Name: "reports-db", Overrides: map[string]any{"publish": false}}, {ID: "pgadmin", Name: "reports-ui", References: map[string]string{"db_host": "reports-db"}}}},
		{"extra defaults", []PresetRequest{{ID: "phpmyadmin"}, {ID: "mysql"}, {ID: "mongo-express"}, {ID: "valkey", Overrides: map[string]any{"port": int64(16380), "publish": true}}}},
		{"SQL references", []PresetRequest{
			{ID: "phpmyadmin", Name: "admin", References: map[string]string{"db_host": "reports"}},
			{ID: "mysql", Name: "orders"},
			{ID: "mariadb", Name: "reports"},
			{ID: "phpmyadmin", Name: "orders-admin", References: map[string]string{"db_host": "orders"}, Overrides: map[string]any{"publish": false}},
		}},
		{"legacy cache", []PresetRequest{{ID: "redis"}, {ID: "valkey"}}},
		{"custom broker after client", []PresetRequest{
			{ID: "kafka-ui", Overrides: map[string]any{"bootstrap_servers": "kafka:19092"}},
			{ID: "kafka", Overrides: map[string]any{"internal_port": int64(19092), "publish": true, "port": int64(29092)}},
		}},
		{"legacy messaging", []PresetRequest{{ID: "kafka"}, {ID: "kafka-ui"}, {ID: "zookeeper"}}},
		{"logging", []PresetRequest{{ID: "elasticsearch"}, {ID: "kibana"}, {ID: "seq"}}},
		{"named cache", []PresetRequest{{ID: "redis", Name: "redis"}, {ID: "valkey", Name: "valkey"}}},
		{"named messaging", []PresetRequest{
			{ID: "kafka-ui", Name: "viewer", References: map[string]string{"bootstrap_servers": "events"}},
			{ID: "kafka", Name: "events", Overrides: map[string]any{"internal_port": int64(19092), "publish": true, "port": int64(29092)}},
		}},
		{"named documents", []PresetRequest{
			{ID: "mongodb", Name: "documents"},
			{ID: "mongo-express", Name: "browser", References: map[string]string{"db_host": "documents"}},
		}},
		{"same-name", []PresetRequest{{ID: "postgres", Name: "postgres"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "compose.yaml")
			if _, err := RunBundle(ComposeFiles{Output: path}, "", tc.input, false); err != nil {
				t.Fatal(err)
			}
			original, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			requests, err := ExportBundle(path)
			if err != nil {
				t.Fatal(err)
			}
			if len(requests) != len(tc.input) {
				t.Fatal(requests)
			}
			for i, request := range requests {
				if request.ID != tc.input[i].ID || request.Name != tc.input[i].Name || !maps.Equal(request.References, tc.input[i].References) {
					t.Fatalf("identity changed at %d: %+v", i, request)
				}
			}
			if err := ValidateBundle("", requests); err != nil {
				t.Fatal(err)
			}
			preview := filepath.Join(t.TempDir(), "compose.yaml")
			if _, err := RunBundle(ComposeFiles{Output: preview}, "", requests, true); err != nil {
				t.Fatal(err)
			}
			if _, err := RunBundle(ComposeFiles{Output: preview}, "", requests, false); err != nil {
				t.Fatal(err)
			}
			for _, file := range []string{path, preview} {
				data, err := os.ReadFile(file)
				if err != nil || !bytes.Equal(data, original) || bytes.Contains(data, []byte("never-include-this")) {
					t.Fatalf("mismatch on round trip for %s: %v", file, err)
				}
			}
		})
	}
}

func TestExportBundleFailClosed(t *testing.T) {
	plan, err := (composeProject{}).planBatch("", []PresetRequest{{ID: "redis"}}, Options{}, true)
	if err != nil {
		t.Fatal(err)
	}
	edited := strings.Replace(string(plan.merged), "redis-server", "custom-command", 1)
	if edited == string(plan.merged) {
		t.Fatal("expected to change the Redis command")
	}
	for _, input := range []string{
		"", "services: {}", "services: [private-value",
		"services: {bad: {image: private-value}}",
		"services: {bad: &alias {image: private-value}, other: *alias}",
		"services: {redis: {image: 'redis:8-alpine', environment: {PASSWORD: private-value}}}",
		"services: {redis: {image: 'redis:8-alpine', ports: ['123:6379']}}",
		"services: {redis: {image: 'redis:8-alpine', ports: ['127.0.0.1:private-value:6379']}}",
		"services: {redis: {image: 'redis:8-alpine', depends_on: {a: {}, b: {}}}}",
		"services: {private-value: !override {image: 'redis:8-alpine'}}",
		edited, string(plan.merged) + "secrets: {password: {file: /private-value}}\n",
	} {
		path := filepath.Join(t.TempDir(), "compose.yaml")
		if err := os.WriteFile(path, []byte(input), 0600); err != nil {
			t.Fatal(err)
		}
		requests, err := ExportBundle(path)
		if err == nil || requests != nil || strings.Contains(err.Error(), "private-value") {
			t.Fatalf("expected safe refusal: %v %+v", err, requests)
		}
		if data, err := os.ReadFile(path); err != nil || string(data) != input {
			t.Fatal("input modified")
		}
	}
	var definition yaml.Node
	if err := yaml.Unmarshal([]byte("image: shared"), &definition); err != nil {
		t.Fatal(err)
	}
	if _, err := exportService("web", definition.Content[0], map[string]string{"shared": ""}); err == nil || !strings.Contains(err.Error(), "multiple") {
		t.Fatal("expected ambiguous image refusal")
	}
}

func TestExportBundleRejectsSymlink(t *testing.T) {
	real := filepath.Join(t.TempDir(), "source.yaml")
	plan, err := (composeProject{}).planBatch("", []PresetRequest{{ID: "redis"}}, Options{}, true)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(real, plan.merged, 0600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(t.TempDir(), "compose.yaml")
	if err := os.Symlink(real, link); err != nil {
		t.Skip(err)
	}
	if _, err := ExportBundle(link); err == nil {
		t.Fatal("followed a symlink")
	}
}

func TestExportRejectsEditedSQLReferences(t *testing.T) {
	requests := []PresetRequest{
		{ID: "mysql", Name: "orders"},
		{ID: "mariadb", Name: "reports"},
		{ID: "phpmyadmin", Name: "ui", References: map[string]string{"db_host": "reports"}},
	}
	path := filepath.Join(t.TempDir(), "compose.yaml")
	if _, err := RunBundle(ComposeFiles{Output: path, NoHistory: true}, "", requests, false); err != nil {
		t.Fatal(err)
	}
	original := readFixture(t, path)
	for _, edit := range [][2]string{
		{`PMA_HOST: "reports"`, `PMA_HOST: "orders"`},
		{`PMA_PORT: "3306"`, `PMA_PORT: "13306"`},
		{"service_healthy", "service_started"},
		{"${RDT_REPORTS_MARIADB_PASSWORD:?set RDT_REPORTS_MARIADB_PASSWORD}", "private-value"},
	} {
		changed := strings.Replace(original, edit[0], edit[1], 1)
		if changed == original {
			t.Fatalf("missing fixture field %q", edit[0])
		}
		writeFixture(t, path, changed)
		if result, err := ExportBundle(path); err == nil || result != nil || strings.Contains(err.Error(), "private-value") {
			t.Fatalf("unsafe export: %v %v", result, err)
		}
	}
}

func TestExportKafkaRejectsUnrelatedSettings(t *testing.T) {
	requests := []PresetRequest{
		{ID: "kafka", Overrides: map[string]any{"internal_port": int64(19092)}},
		{ID: "kafka-ui", Overrides: map[string]any{"bootstrap_servers": "kafka:19092"}},
	}
	path := filepath.Join(t.TempDir(), "compose.yaml")
	if _, err := RunBundle(ComposeFiles{Output: path}, "", requests, false); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, change := range []struct{ from, to string }{
		{`KAFKA_CLUSTERS_0_BOOTSTRAPSERVERS: "kafka:19092"`, `KAFKA_CLUSTERS_0_BOOTSTRAPSERVERS: "kafka:29092"`},
		{`KAFKA_CLUSTERS_0_BOOTSTRAPSERVERS: "kafka:19092"`, `KAFKA_CLUSTERS_0_BOOTSTRAPSERVERS: "user:private-marker@other:19092"`},
		{`KAFKA_CLUSTERS_0_READONLY: "true"`, `KAFKA_CLUSTERS_0_READONLY: "false"`},
	} {
		edited := strings.Replace(string(data), change.from, change.to, 1)
		if edited == string(data) {
			t.Fatalf("fixture missing %q", change.from)
		}
		if err := os.WriteFile(path, []byte(edited), 0600); err != nil {
			t.Fatal(err)
		}
		if got, err := ExportBundle(path); err == nil || got != nil || strings.Contains(err.Error(), "private-marker") {
			t.Fatalf("unsafe export: %v, %v", got, err)
		}
	}
}
