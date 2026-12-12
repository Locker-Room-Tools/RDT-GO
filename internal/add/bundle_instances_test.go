package add

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

const namedBundleFixture = `format_version: 2
presets:
  - id: pgadmin
    name: reports-admin
    references: {db_host: reports-db}
  - id: postgres
    name: orders-db
    params: {port: 15432}
  - id: prometheus
    name: metrics
    params: {publish: false}
  - id: grafana
    name: ops-ui
    params: {port: 13000}
    references: {prometheus_url: metrics}
  - id: grafana
    name: dash-ui
    params: {port: 13001}
    references: {prometheus_url: metrics}
  - id: postgres
    name: reports-db
    params: {port: 15433}
`

func TestNamedBundlePreviewAndApply(t *testing.T) {
	requests := parseNamedTestBundle(t, namedBundleFixture)
	if err := ValidateBundle("", requests); err != nil {
		t.Fatal(err)
	}
	const secretMarker = "named-bundle-secret-marker"
	t.Setenv("RDT_REPORTS_DB_POSTGRES_PASSWORD", secretMarker)
	dir := t.TempDir()
	paths := ComposeFiles{Output: filepath.Join(dir, "compose.yaml")}
	preview, err := RunBundle(paths, "", requests, true)
	if err != nil || preview.Status != Planned {
		t.Fatalf("preview = %+v, %v", preview, err)
	}
	for _, text := range []string{"orders-db-data", "reports-db-data", "RDT_ORDERS_DB_POSTGRES_PASSWORD",
		"RDT_REPORTS_DB_POSTGRES_PASSWORD", "grafana/ops-ui/prometheus.yaml", "grafana/dash-ui/prometheus.yaml"} {
		if !strings.Contains(preview.Diff, text) {
			t.Errorf("preview missing %q", text)
		}
	}
	if strings.Contains(preview.Diff, secretMarker) {
		t.Fatal("preview resolved a credential from the environment")
	}
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 0 {
		t.Fatalf("preview wrote into the project: %v, %v", entries, err)
	}
	change, err := RunBundle(paths, "", requests, false)
	if err != nil || change.Status != Applied {
		t.Fatalf("apply = %+v, %v", change, err)
	}
	data, err := os.ReadFile(paths.Output)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), secretMarker) {
		t.Fatal("apply persisted a credential from the environment")
	}
	var compose struct {
		Services map[string]struct {
			Ports       []string          `yaml:"ports"`
			Environment map[string]string `yaml:"environment"`
			Volumes     []any             `yaml:"volumes"`
			DependsOn   map[string]struct {
				Condition string `yaml:"condition"`
			} `yaml:"depends_on"`
		} `yaml:"services"`
		Volumes map[string]any `yaml:"volumes"`
		Configs map[string]struct {
			Content string `yaml:"content"`
		} `yaml:"configs"`
	}
	if err := yaml.Unmarshal(data, &compose); err != nil {
		t.Fatal(err)
	}
	for _, instance := range []struct{ name, port, password string }{
		{"orders-db", "15432", "RDT_ORDERS_DB_POSTGRES_PASSWORD"},
		{"reports-db", "15433", "RDT_REPORTS_DB_POSTGRES_PASSWORD"},
	} {
		service := compose.Services[instance.name]
		if len(service.Ports) != 1 || service.Ports[0] != "127.0.0.1:"+instance.port+":5432" ||
			len(service.Volumes) != 1 || service.Volumes[0] != instance.name+"-data:/var/lib/postgresql/data" ||
			!strings.Contains(service.Environment["POSTGRES_PASSWORD"], "${"+instance.password+":?") {
			t.Errorf("PostgreSQL instance %s has unexpected settings: %+v", instance.name, service)
		}
		if _, ok := compose.Volumes[instance.name+"-data"]; !ok {
			t.Errorf("missing independent data volume for %s", instance.name)
		}
	}
	if !strings.Contains(string(data), "$${POSTGRES_USER}") {
		t.Fatal("the PostgreSQL healthcheck lost its container environment reference")
	}
	if admin := compose.Services["reports-admin"]; admin.DependsOn["reports-db"].Condition != "service_healthy" || len(admin.DependsOn) != 1 {
		t.Fatalf("pgAdmin dependencies = %+v", admin.DependsOn)
	}
	if config := compose.Configs["reports-admin-servers"].Content; !strings.Contains(config, `"Host":"reports-db","Port":5432`) {
		t.Fatalf("pgAdmin configuration = %s", config)
	}
	for _, name := range []string{"ops-ui", "dash-ui"} {
		service := compose.Services[name]
		if service.DependsOn["metrics"].Condition != "service_healthy" || len(service.Volumes) != 2 {
			t.Fatalf("Grafana instance %s = %+v", name, service)
		}
		mount, _ := service.Volumes[1].(map[string]any)
		if mount["source"] != "./grafana/"+name+"/prometheus.yaml" || mount["read_only"] != true {
			t.Errorf("Grafana %s mount = %+v", name, mount)
		}
		artifact, err := os.ReadFile(filepath.Join(dir, "grafana", name, "prometheus.yaml"))
		if err != nil || !strings.Contains(string(artifact), `url: "http://metrics:9090"`) {
			t.Errorf("Grafana %s artifact = %q, %v", name, artifact, err)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "prometheus", "metrics", "prometheus.yml")); err != nil {
		t.Fatal(err)
	}
}

func TestNamedBundleLateConflictLeavesProjectUnchanged(t *testing.T) {
	requests := parseNamedTestBundle(t, strings.Replace(namedBundleFixture, "15433", "15432", 1))
	if err := ValidateBundle("", requests); err == nil || !strings.Contains(err.Error(), "fixed published port 15432") {
		t.Fatalf("validation = %v", err)
	}
	dir := t.TempDir()
	paths := ComposeFiles{Output: filepath.Join(dir, "compose.yaml")}
	const existing = "services: {existing: {image: alpine}}\n"
	writeFixture(t, paths.Output, existing)
	for _, dryRun := range []bool{true, false} {
		change, err := RunBundle(paths, "", requests, dryRun)
		if err == nil || !strings.Contains(err.Error(), "fixed published port 15432") || change.Status != "" {
			t.Fatalf("dry run %v = %+v, %v", dryRun, change, err)
		}
	}
	if data, err := os.ReadFile(paths.Output); err != nil || string(data) != existing {
		t.Fatalf("Compose file changed to %q, %v", data, err)
	}
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 1 {
		t.Fatalf("failed bundle wrote files: %v, %v", entries, err)
	}
}

func TestNamedBundleRejectsInvalidInstances(t *testing.T) {
	const header = "format_version: 2\npresets:\n"
	for _, test := range []struct{ name, input, want string }{
		{"missing name", "- id: postgres", "name is required"},
		{"unquoted boolean name", "- {id: postgres, name: true}", "lowercase instance name"},
		{"unsafe name", "- {id: postgres, name: ../db}", "lowercase instance name"},
		{"duplicate names", "- {id: postgres, name: db}\n- {id: pgadmin, name: db}", "repeats an instance name"},
		{"missing Kafka provider", "- {id: kafka-ui, name: ui}", "references.bootstrap_servers must select"},
		{"wrong Mongo provider", "- {id: mongo-express, name: ui, references: {db_host: db}}\n- {id: postgres, name: db}", "must name a mongodb instance"},
		{"unsupported preset", "- {id: nats, name: bus}", "does not support named instances"},
		{"phpMyAdmin needs a reference", "- {id: phpmyadmin, name: ui}", "references.db_host must select"},
		{"phpMyAdmin wrong provider", "- {id: phpmyadmin, name: ui, references: {db_host: db}}\n- {id: postgres, name: db}", "must name a mysql or mariadb instance"},
		{"phpMyAdmin literal host", "- {id: phpmyadmin, name: ui, params: {db_host: db}}", "use references.db_host"},
		{"phpMyAdmin host port", "- {id: phpmyadmin, name: ui, params: {db_port: 13306}, references: {db_host: db}}\n- {id: mysql, name: db}", "internal port"},
		{"missing reference", "- {id: grafana, name: dashboard}", "references.prometheus_url must select"},
		{"unknown reference target", "- {id: pgadmin, name: admin, references: {db_host: postgres}}\n- {id: postgres, name: db}", "must name a postgres instance"},
		{"wrong reference target type", "- {id: pgadmin, name: admin, references: {db_host: metrics}}\n- {id: prometheus, name: metrics}", "must name a postgres instance"},
		{"unsupported reference parameter", "- {id: postgres, name: db, references: {db_host: db}}", "unsupported instance reference parameter"},
		{"literal reference", "- {id: pgadmin, name: admin, params: {db_host: db}}\n- {id: postgres, name: db}", "use references.db_host"},
		{"explicit internal port", "- {id: pgadmin, name: admin, params: {db_port: 15432}}", "internal port"},
	} {
		t.Run(test.name, func(t *testing.T) {
			requests, err := ParseBundle(strings.NewReader(header + test.input))
			if err == nil {
				err = ValidateBundle("", requests)
			}
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("wanted %q, got %v", test.want, err)
			}
		})
	}
	requests := parseNamedTestBundle(t, header+"- {id: postgres, name: db}")
	if err := ValidateBundle(t.TempDir(), requests); err == nil || !strings.Contains(err.Error(), "does not support named instances") {
		t.Fatalf("validation accepted named instances in a local catalog: %v", err)
	}
}

func TestNamedBundlePreflightsExistingResources(t *testing.T) {
	requests := parseNamedTestBundle(t, "format_version: 2\npresets: [{id: postgres, name: orders-db}]")
	for _, test := range []struct{ name, contents, want string }{
		{"existing variable", "services: {existing: {image: '${rdt_orders_db_postgres_user}'}}", "already used"},
		{"implicit environment", "services: {existing: {image: alpine, environment: [RDT_ORDERS_DB_POSTGRES_DB]}}", "already used"},
		{"implicit default network service name", "services: {Orders-db: {image: alpine}}", "already an alias"},
		{"explicit default network service name", "services: {Orders-db: {image: alpine, networks: [default]}}", "already an alias"},
		{"default network alias", "services: {existing: {image: alpine, networks: {default: {aliases: [orders-db]}}}}", "already an alias"},
		{"interpolated network alias", "services: {existing: {image: alpine, networks: {default: {aliases: ['${SERVICE_ALIAS}']}}}}", "interpolated alias"},
		{"explicit container name", "services: {existing: {image: alpine, container_name: orders-db}}", "already an alias"},
		{"explicit volume name", "volumes: {legacy: {name: sandbox_orders-db-data}}", "may share storage"},
		{"implicit external name", "volumes: {sandbox_orders-db-data: {external: true}}", "may share storage"},
		{"interpolated volume", "volumes: {legacy: {name: '${CUSTOM_VOLUME}'}}", "cannot check named volume isolation"},
	} {
		t.Run(test.name, func(t *testing.T) {
			dir := t.TempDir()
			paths := ComposeFiles{Base: filepath.Join(dir, "base.yaml"), Output: filepath.Join(dir, "override.yaml")}
			base := test.contents
			if strings.HasPrefix(base, "volumes:") {
				base = "services: {}\n" + base
			}
			writeFixture(t, paths.Base, base)
			change, err := RunBundle(paths, "", requests, false)
			if err == nil || !strings.Contains(err.Error(), test.want) || change.Status != "" {
				t.Fatalf("want %q, got %+v, %v", test.want, change, err)
			}
			if _, err := os.Stat(paths.Output); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("conflict left an override: %v", err)
			}
		})
	}
	requests = parseNamedTestBundle(t, `format_version: 2
presets:
  - {id: postgres, name: orders-db}
  - id: pgadmin
    name: ui
    params: {image: 'pgadmin:${RDT_ORDERS_DB_POSTGRES_USER}'}
`)
	if err := ValidateBundle("", requests); err == nil || !strings.Contains(err.Error(), `also used by instance "ui"`) {
		t.Fatalf("validation accepted a cross-instance environment collision: %v", err)
	}
}

func TestNamedBundleAllowsCaseVariantOnSeparateNetwork(t *testing.T) {
	requests := parseNamedTestBundle(t, "format_version: 2\npresets: [{id: postgres, name: orders-db}]")
	dir := t.TempDir()
	paths := ComposeFiles{Base: filepath.Join(dir, "base.yaml"), Output: filepath.Join(dir, "override.yaml")}
	writeFixture(t, paths.Base, "services: {Orders-db: {image: alpine, networks: [other]}}\nnetworks: {other: {}}\n")
	change, err := RunBundle(paths, "", requests, true)
	if err != nil || change.Status != Planned {
		t.Fatalf("preview = %+v, %v", change, err)
	}
}

func TestNamedBundleAutoPortUsesInstanceNames(t *testing.T) {
	t.Setenv("DOCKER_CONTEXT", "")
	t.Setenv("DOCKER_HOST", "unix:///rdt-test.sock")
	requests := []PresetRequest{{ID: "postgres", Name: "orders-db", AutoPort: true}, {ID: "postgres", Name: "reports-db", AutoPort: true}}
	preview, err := RunBundle(ComposeFiles{Output: filepath.Join(t.TempDir(), "compose.yaml")}, "", requests, true)
	if err != nil || len(preview.Ports) != 2 {
		t.Fatalf("auto-port preview = %+v, %v", preview, err)
	}
	first, second := preview.Ports[0], preview.Ports[1]
	if first.Service != "orders-db" || second.Service != "reports-db" || first.Published == second.Published ||
		first.Target != 5432 || second.Target != 5432 {
		t.Fatalf("auto-port mappings = %+v", preview.Ports)
	}
}

func parseNamedTestBundle(t *testing.T, data string) []PresetRequest {
	t.Helper()
	requests, err := ParseBundle(strings.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	return requests
}

func TestNamedMessagingAndDocumentBundles(t *testing.T) {
	for _, test := range []struct {
		example, profile string
		want             []string
	}{
		{"events", "local", []string{"1@events:9093", "INTERNAL://events:19092", "EXTERNAL://localhost:29092", "events:19092", "service_healthy", "cache-data:/data", "sessions-data:/data"}},
		{"documents", "", []string{"RDT_DOCUMENTS_MONGO_DB:-rdt", "RDT_DOCUMENTS_MONGO_PASSWORD", "RDT_VIEWER_MONGO_USER", "RDT_VIEWER_MONGO_EXPRESS_PASSWORD", "@documents:27017", "service_healthy"}},
		{"queues", "", []string{"RDT_JOBS_RABBITMQ_USER", "RDT_NOTIFICATIONS_RABBITMQ_USER", "jobs-data:/var/lib/rabbitmq", "notifications-data:/var/lib/rabbitmq", "rabbitmq/jobs/rabbitmq.conf", "rabbitmq/notifications/rabbitmq.conf"}},
	} {
		t.Run(test.example, func(t *testing.T) {
			input, err := os.ReadFile(filepath.Join("..", "..", "examples", "bundles", test.example+".yaml"))
			if err != nil {
				t.Fatal(err)
			}
			requests, err := ParseBundleWithProfile(strings.NewReader(string(input)), test.profile)
			if err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(t.TempDir(), "compose.yaml")
			_, err = RunBundle(ComposeFiles{Output: path}, "", requests, false)
			if err != nil {
				t.Fatal(err)
			}
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			for _, want := range test.want {
				if !strings.Contains(string(data), want) {
					t.Errorf("missing %q in %s", want, data)
				}
			}
			if test.example == "events" && !strings.Contains(string(data), `KAFKA_CLUSTERS_0_BOOTSTRAPSERVERS: "events:19092"`) {
				t.Errorf("bootstrap endpoint: %s", data)
			}
		})
	}
}
