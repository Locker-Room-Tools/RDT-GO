package add

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestEffectiveServiceChoices(t *testing.T) {
	dir := t.TempDir()
	paths := ComposeFiles{Base: filepath.Join(dir, "compose.yaml"), Output: filepath.Join(dir, "override.yaml")}
	writeFixture(t, paths.Base, `services:
  primary: {image: mariadb:11, environment: {PASSWORD: private}, healthcheck: {test: [CMD, ping]}}
  other: {image: mysql, healthcheck: {disable: true}}
  ledger: {image: mysql, healthcheck: {test: [NONE]}}
  store: {image: mongo}
  metrics: {image: prom/prometheus, ports: ["19090:9090"]}
  search: {image: docker.elastic.co/elasticsearch/elasticsearch:8.19.26}
  alt: {image: opensearchproject/opensearch:2.19.5}
  ingest: {image: logstash}
  dashboards: {image: kibana}
  events:
    image: apache/kafka:3.9.1
    ports: ["39182:9094"]
    environment:
      KAFKA_LISTENERS: INTERNAL://:29092,CONTROLLER://:9093,EXTERNAL://:9094
      KAFKA_ADVERTISED_LISTENERS: INTERNAL://events:29092,EXTERNAL://localhost:39182
      KAFKA_LISTENER_SECURITY_PROTOCOL_MAP: INTERNAL:PLAINTEXT,EXTERNAL:PLAINTEXT,CONTROLLER:PLAINTEXT
      KAFKA_CONTROLLER_LISTENER_NAMES: CONTROLLER
networks: {shared: {}}
`)
	writeFixture(t, paths.Output, `services:
  ledger: {image: postgres}
  metrics: {networks: !override [shared]}
`)
	for _, tc := range []struct{ id, key, network, want string }{
		{"grafana", "prometheus_url", "", ""}, {"grafana", "prometheus_url", "shared", "http://metrics:9090"},
		{"phpmyadmin", "db_host", "", "other,primary"}, {"pgadmin", "db_host", "", "ledger"}, {"mongo-express", "db_host", "", "store"},
		{"kafka-ui", "bootstrap_servers", "", "events:29092"}, {"logstash", "elasticsearch_url", "", "http://search:9200"},
		{"logstash", "opensearch_url", "", "https://alt:9200"}, {"filebeat", "logstash_address", "", "ingest:5044"},
		{"filebeat", "kibana_host", "", "http://dashboards:5601"}, {"filebeat", "elasticsearch_url", "", "http://search:9200"},
		{"kibana", "elasticsearch_url", "", "http://search:9200"},
	} {
		got, err := Suggestions(paths, tc.id, tc.key, tc.network)
		if err != nil || strings.Join(got, ",") != tc.want {
			t.Errorf("%+v: %v %v", tc, got, err)
		}
	}
	choices, err := StartupChoices(paths)
	if err != nil || len(choices) != 10 {
		t.Fatalf("%v %v", choices, err)
	}
	for _, dep := range choices {
		if (dep.Condition == "service_healthy") != (dep.Service == "primary") {
			t.Errorf("unexpected %+v", dep)
		}
	}
	writeFixture(t, paths.Output, "services:\n  ambiguous: {image: apache/kafka:3.9.1}\n")
	brokers, warning := Suggestions(paths, "kafka-ui", "bootstrap_servers", "")
	if !slices.Equal(brokers, []string{"events:29092"}) || warning == nil || !strings.Contains(warning.Error(), "ambiguous") {
		t.Fatalf("mixed brokers: %v %v", brokers, warning)
	}
	for _, value := range []string{"INTERNAL://localhost:29092", "CONTROLLER://events:9093", "INTERNAL://events:29092,PLAINTEXT://events:9092", "INTERNAL://events:${PORT}"} {
		writeFixture(t, paths.Output, "services:\n  events:\n    environment:\n      KAFKA_ADVERTISED_LISTENERS: "+value+"\n")
		if got, err := Suggestions(paths, "kafka-ui", "bootstrap_servers", ""); err == nil || len(got) > 0 {
			t.Errorf("unsafe suggestion for %s: %v", value, got)
		}
	}
}

func TestUniqueDataTarget(t *testing.T) {
	for _, id := range []string{"influxdb", "zookeeper"} {
		target := dataTargets[id]
		mounts := []string{"db:" + target, "config:/etc/example"}
		for range 2 {
			input := "services: {db: {volumes: [" + strings.Join(mounts, ", ") + "]}}\nvolumes: {db: {}, config: {external: true}}"
			got, err := selectDataMount([]byte(input), target, DataMount{BindMount, "./db"}, false)
			if err != nil || !strings.Contains(string(got), "config:/etc/example") || !strings.Contains(string(got), "external: true") {
				t.Fatalf("%s %v", got, err)
			}
			slices.Reverse(mounts)
		}
	}
	for _, mounts := range []string{"db:/data, other:/data", "./config:/data", "db:/config", "db:/data, {target: /data}"} {
		if _, err := selectDataMount([]byte("services: {db: {volumes: ["+mounts+"]}}\nvolumes: {db: {}}"), "/data", DataMount{BindMount, "./db"}, false); err == nil {
			t.Errorf("accepted %s", mounts)
		}
	}
}

func TestSuggestedAdmin(t *testing.T) {
	for _, tc := range []struct{ database, network, services, want string }{
		{"mysql", "", "mysql: {image: mysql:8.4}", "phpmyadmin"},
		{"mariadb", "", "mariadb: {image: mariadb:11}", "phpmyadmin"},
		{"postgres", "", "postgres: {image: postgres:17}", "pgadmin"},
		{"mongodb", "shared", "mongodb: {image: mongo, networks: [shared]}", "mongo-express"},
		{"mongodb", "", "mongodb: {image: mongo, networks: [shared]}", ""},
		{"postgres", "", "postgres: {image: postgres}, console: {image: dpage/pgadmin4:9}", ""},
		{"mysql", "", "mysql: {image: mysql}, phpmyadmin: {image: alpine}", ""},
		{"mysql", "", "mysql: {image: scratch}, other: {image: mysql}", ""},
		{"mariadb", "", "mariadb: {image: mariadb}, other: {image: '${UNKNOWN}'}", ""},
		{"redis", "", "redis: {image: redis}", ""},
	} {
		path := ComposeFiles{Output: filepath.Join(t.TempDir(), "compose.yaml")}
		writeFixture(t, path.Output, "services: {"+tc.services+"}\nnetworks: {shared: {}}\n")
		if got := SuggestedAdmin(path, tc.database, tc.network); got != tc.want {
			t.Errorf("%s on %q: got %q, want %q", tc.services, tc.network, got, tc.want)
		}
	}
}
