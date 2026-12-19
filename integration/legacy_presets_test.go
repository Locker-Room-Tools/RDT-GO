//go:build integration

package integration

import (
	"crypto/rand"
	"strings"
	"testing"
)

func TestLegacyPresetsInDocker(t *testing.T) {
	t.Run("web", func(t *testing.T) {
		compose := startCommonProject(t, "services: {}\n", map[string][]string{
			"nginx-static":  {"--set", "publish=false"},
			"nginx-spa":     {"--set", "publish=false", "--set", "site_dir=./ui/site", "--set", "config_dir=./ui"},
			"apache-static": {"--set", "publish=false"},
			"apache-php":    {"--set", "publish=false"},
			"traefik":       {"--set", "publish=false", "--set", "upstream=nginx-spa:80"},
		})

		for _, site := range []struct {
			address string
			want    string
		}{
			{"nginx-static/", "<h1>nginx-static</h1>"},
			{"apache-static/", "<h1>apache-static</h1>"},
			{"apache-php/", "apache-php"},
			{"traefik/client/route", "<h1>nginx-spa</h1>"},
		} {
			body := compose("exec", "-T", "nginx-static", "sh", "-ec",
				`for i in 1 2 3 4 5; do wget -qO- "$1" && exit 0; sleep 1; done; exit 1`,
				"sh", "http://"+site.address)
			if !strings.Contains(body, site.want) || strings.Contains(body, "<?php") {
				t.Fatalf("unexpected response from %s: %q", site.address, body)
			}
		}

		compose("exec", "-T", "nginx-static", "sh", "-ec",
			`response=$(wget -S -O- http://nginx-static/missing 2>&1 || true); printf '%s\n' "$response" | grep '404 Not Found'`)
	})

	t.Run("storage", func(t *testing.T) {
		t.Setenv("MARIADB_DATABASE", "rdt_test")
		t.Setenv("MARIADB_USER", "rdt_app")
		t.Setenv("MARIADB_PASSWORD", rand.Text())
		t.Setenv("MARIADB_ROOT_PASSWORD", rand.Text())
		compose := startCommonProject(t, "services: {}\n", map[string][]string{
			"mariadb": nil,
			"valkey":  nil,
			"kafka":   nil,
		})

		maria := func(sql string) string {
			return strings.TrimSpace(compose("exec", "-T", "mariadb", "sh", "-ec",
				`MYSQL_PWD="$MARIADB_PASSWORD" mariadb -h127.0.0.1 -u"$MARIADB_USER" -D"$MARIADB_DATABASE" -Nse "$1"`, "sh", sql))
		}
		if query := maria("SELECT DATABASE(), CURRENT_USER()"); query != "rdt_test\trdt_app@%" {
			t.Fatalf("unexpected MariaDB application query result: %q", query)
		}

		maria("CREATE TABLE probe (v INT); INSERT INTO probe VALUES (123)")
		compose("exec", "-T", "valkey", "valkey-cli", "SET", "rdt:check", "persisted")
		compose("exec", "-T", "kafka", "sh", "-ec", `
			/opt/kafka/bin/kafka-topics.sh --bootstrap-server kafka:9092 --create --topic rdt-check --partitions 1 --replication-factor 1
			printf 'rdt-persisted\n' | /opt/kafka/bin/kafka-console-producer.sh --bootstrap-server kafka:9092 --topic rdt-check`)

		recreate(t, compose, "mariadb", "valkey", "kafka")
		if got := maria("SELECT v FROM probe"); got != "123" {
			t.Fatalf("MariaDB row after recreation: %q", got)
		}
		if result := compose("exec", "-T", "valkey", "valkey-cli", "GET", "rdt:check"); strings.TrimSpace(result) != "persisted" {
			t.Fatalf("unexpected Valkey value after recreation: %q", result)
		}
		result := compose("exec", "-T", "kafka", "/opt/kafka/bin/kafka-console-consumer.sh",
			"--bootstrap-server", "kafka:9092", "--topic", "rdt-check", "--from-beginning", "--max-messages", "1", "--timeout-ms", "10000")
		if !strings.Contains(result, "rdt-persisted") {
			t.Fatalf("unexpected Kafka message after recreation: %q", result)
		}
	})
}

func TestKafkaInternalListener(t *testing.T) {
	compose := startCommonProject(t, "services: {}\n", map[string][]string{
		"kafka": {"--set", "internal_port=29092"},
	})

	compose("run", "--rm", "--no-deps", "-T", "--entrypoint", "/opt/kafka/bin/kafka-topics.sh",
		"kafka", "--bootstrap-server", "kafka:29092", "--create", "--topic", "rdt-internal-listener",
		"--partitions", "1", "--replication-factor", "1")
}
