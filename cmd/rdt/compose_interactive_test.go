package main

import (
	"bytes"
	"io"
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/gdamore/tcell/v2"

	"rdt/internal/add"
	"rdt/internal/preset"
)

func TestDefaultComposeTarget(t *testing.T) {
	for _, name := range []string{"compose.yml", "compose.yaml", "docker-compose.yml", "docker-compose.yaml"} {
		t.Run(name, func(t *testing.T) {
			t.Chdir(t.TempDir())
			const original = "services:\n  original: {image: busybox}\n"
			writeTUIFile(t, name, original)
			compare := func(count int) {
				if exec.CommandContext(t.Context(), "docker", "compose", "version").Run() != nil {
					return
				}
				for _, args := range [][]string{{"compose"}, {"compose", "-f", name}} {
					out, err := exec.CommandContext(t.Context(), "docker", append(args, "config", "--services")...).Output()
					if err != nil || len(strings.Fields(string(out))) != count || !bytes.Contains(out, []byte("original")) {
						t.Fatalf("%v %s", err, out)
					}
				}
			}
			compare(1)
			var out bytes.Buffer
			if err := run([]string{"add", "redis", "--dry-run"}, nil, &out); err != nil || !strings.Contains(out.String(), name) {
				t.Fatalf("%v %s", err, &out)
			}
			checkTUIFile(t, name, original)
			if err := run([]string{"add", "redis"}, nil, io.Discard); err != nil {
				t.Fatal(err)
			}
			compare(2)
			second := "compose.yaml"
			if name == second {
				second = "compose.yml"
			}
			writeTUIFile(t, second, original)
			for _, cmd := range []string{"wizard", "add"} {
				if err := run([]string{cmd, "mysql"}, strings.NewReader(""), io.Discard); err == nil || !strings.Contains(err.Error(), "multiple Compose") {
					t.Fatal(err)
				}
			}
			if err := run([]string{"add", "mysql", "-f", name}, nil, io.Discard); err != nil {
				t.Fatal(err)
			}
			checkTUIFile(t, second, original)
		})
	}
}

func TestWizardAndTUIBackendSelection(t *testing.T) {
	// Backend selection uses the Compose files. Skip unrelated Docker context and host port probes.
	t.Setenv("DOCKER_CONTEXT", "")
	t.Setenv("DOCKER_HOST", "tcp://example.invalid:2376")

	for _, tc := range []struct{ id, image, expected string }{
		{"phpmyadmin", "mariadb:11", "PMA_HOST: \"beta\""},
		{"pgadmin", "postgres:17", `"Host":"beta"`},
		{"mongo-express", "mongo:8", "@beta:27017"},
		{"kibana", "elasticsearch:8.19.26", "http://beta:9200"},
		{"logstash", "elasticsearch:8.19.26", "http://beta:9200"},
		{"filebeat", "logstash:8.19.26", "beta:5044"},
		{"kafka-ui", "apache/kafka:3.9.1", "beta:29092"},
	} {
		t.Run(tc.id, func(t *testing.T) {
			t.Chdir(t.TempDir())
			var base strings.Builder
			base.WriteString("services:\n")
			for _, name := range []string{"alpha", "beta", "ignored"} {
				base.WriteString("  " + name + ":\n    image: " + tc.image + "\n    environment:\n      PASSWORD: NEVER_COPY\n")
				if tc.id == "kafka-ui" {
					base.WriteString("      KAFKA_LISTENERS: INTERNAL://:29092\n      KAFKA_ADVERTISED_LISTENERS: INTERNAL://" + name + ":29092\n      KAFKA_LISTENER_SECURITY_PROTOCOL_MAP: INTERNAL:PLAINTEXT\n")
				}
			}
			writeTUIFile(t, "base.yaml", base.String())
			const override = "services:\n  ignored: {image: busybox}\n"
			writeTUIFile(t, "docker-compose.yml", override)
			params, err := preset.Describe(tc.id, "")
			if err != nil {
				t.Fatal(err)
			}
			var input strings.Builder
			for _, p := range params {
				switch p.Name {
				case "db_host", "bootstrap_servers", "logstash_address":
					input.WriteString("@2")
				case "elasticsearch_url":
					if tc.id != "filebeat" {
						input.WriteString("@2")
					}
				}
				input.WriteString("\n")
			}
			input.WriteString("n\n")
			var out bytes.Buffer
			if err := run([]string{"wizard", tc.id, "--base", "base.yaml", "-f", "docker-compose.yml"}, strings.NewReader(input.String()), &out); err != nil || !strings.Contains(out.String(), tc.expected) || strings.Contains(out.String(), "NEVER_COPY") || strings.Contains(out.String(), "@3.") {
				t.Fatalf("%v %s", err, &out)
			}
			checkTUIFile(t, "docker-compose.yml", override)
			ui := startTUITest(t)
			ui.waitFor("Presets · Built-in")
			ui.typeText("/" + tc.id)
			ui.press(tcell.KeyEnter)
			ui.waitFor(tc.id + " · Parameters")
			ui.press(tcell.KeyBacktab, tcell.KeyEnter)
			ui.waitFor("Base (optional)")
			ui.press(tcell.KeyTab)
			ui.typeText("base.yaml")
			ui.press(tcell.KeyTab, tcell.KeyEnter)
			ui.waitFor(tc.id + " · Parameters")
			ui.press(tcell.KeyBacktab, tcell.KeyEnter)
			frame := ui.waitFor("Choose ")
			if !strings.Contains(frame, "beta") || strings.Contains(frame, "ignored") {
				t.Fatal(frame)
			}
			ui.press(tcell.KeyDown, tcell.KeyDown, tcell.KeyDown, tcell.KeyEnter)
			frame = ui.waitFor(tc.id + " · Preview")
			if !strings.Contains(frame, tc.expected) {
				ui.press(tcell.KeyEnd)
				ui.waitFor(tc.expected)
			}
			checkTUIFile(t, "docker-compose.yml", override)
			ui.press(tcell.KeyEscape, tcell.KeyEscape, tcell.KeyEscape, tcell.KeyEscape)
			ui.waitForExit()
		})
	}
}

func TestAdvancedWizardMatchesCLI(t *testing.T) {
	t.Chdir(t.TempDir())
	const base = "services:\n  db: {image: postgres, healthcheck: {test: [CMD, ping]}}\n  queue: {image: redis}\n"
	writeTUIFile(t, "docker-compose.yml", base)
	writeTUIFile(t, "expected.yaml", base)
	args := []string{"add", "redis", "-f", "expected.yaml", "--cpus", "0.5", "--memory", "128m", "--container-name", "cache", "--healthcheck-interval", "3s", "--healthcheck-retries", "7", "--depends-on", "db=service_healthy", "--depends-on", "queue"}
	if err := run(args, nil, io.Discard); err != nil {
		t.Fatal(err)
	}
	input := "\n\n\n\na\n0.5\n128m\ncache\n3s\n\n\n\n7\nservice_healthy\nservice_started\ny\n"
	var out bytes.Buffer
	if err := run([]string{"wizard", "redis"}, strings.NewReader(input), &out); err != nil {
		t.Fatalf("%v %s", err, &out)
	}
	expected, err := os.ReadFile("expected.yaml")
	if err != nil {
		t.Fatal(err)
	}
	checkTUIFile(t, "docker-compose.yml", string(expected))
	for _, probe := range []string{"", "healthcheck: {disable: true}", "healthcheck: {test: [NONE]}"} {
		if add.HasProbe([]byte("services:\n  cache:\n    image: redis\n    " + probe + "\n")) {
			t.Fatal(probe)
		}
	}
}

func TestAdvancedTUI(t *testing.T) {
	t.Chdir(t.TempDir())
	const original = "services:\n  db: {image: postgres, healthcheck: {test: [CMD, ping]}}\n"
	writeTUIFile(t, "docker-compose.yml", original)
	ui := startTUITest(t)
	ui.openRedis()
	ui.press(tcell.KeyF3)
	ui.waitFor("Advanced settings")
	ui.typeText("0.5")
	for range 8 {
		ui.press(tcell.KeyTab)
	}
	ui.press(tcell.KeyEnter, tcell.KeyDown, tcell.KeyDown, tcell.KeyEnter, tcell.KeyTab, tcell.KeyEnter)
	ui.waitFor("redis · Parameters")
	ui.press(tcell.KeyBacktab, tcell.KeyBacktab, tcell.KeyBacktab, tcell.KeyEnter)
	frame := ui.waitFor("redis · Preview")
	if !strings.Contains(frame, "service_healthy") || !strings.Contains(frame, "cpus: 0.5") {
		t.Fatal(frame)
	}
	checkTUIFile(t, "docker-compose.yml", original)
	ui.press(tcell.KeyEscape, tcell.KeyEscape, tcell.KeyEscape, tcell.KeyEscape)
	ui.waitForExit()
}

func TestGrafanaFinalNetwork(t *testing.T) {
	for _, network := range []string{"shared", "isolated"} {
		t.Run(network, func(t *testing.T) {
			t.Chdir(t.TempDir())
			const original = "services:\n  metrics: {image: prom/prometheus, ports: ['19090:9090'], networks: [shared]}\nnetworks: {shared: {}, isolated: {}}\n"
			writeTUIFile(t, "compose.yaml", original)
			expected := "http://metrics:9090"
			if network == "isolated" {
				expected = "http://prometheus:9090"
			}
			var out bytes.Buffer
			if err := run([]string{"wizard", "grafana"}, strings.NewReader(network+"\n\n\n\n\n\n\nn\n"), &out); err != nil || !strings.Contains(out.String(), expected) {
				t.Fatalf("%v %s", err, &out)
			}
			ui := startTUITest(t)
			ui.openGrafana()
			ui.press(tcell.KeyBacktab, tcell.KeyBacktab, tcell.KeyBacktab, tcell.KeyEnter)
			ui.waitFor("grafana · Network")
			ui.press(tcell.KeyDown)
			if network == "shared" {
				ui.press(tcell.KeyDown)
			}
			ui.press(tcell.KeyEnter)
			ui.grafanaPreviewURL(expected)
			checkTUIFile(t, "compose.yaml", original)
			ui.press(tcell.KeyEscape, tcell.KeyEscape, tcell.KeyEscape, tcell.KeyEscape)
			ui.waitForExit()
		})
	}
}

func TestWizardRejectsAdvancedSettings(t *testing.T) {
	t.Chdir(t.TempDir())
	input := "\n\n\n\na\n-1" + strings.Repeat("\n", 8)
	if err := run([]string{"wizard", "redis"}, strings.NewReader(input), io.Discard); err == nil || !strings.Contains(err.Error(), "CPU limit") {
		t.Fatalf("invalid CPU: %v", err)
	}
	checkNoTUIFiles(t)
}

func TestLogstashOpenSearchRoute(t *testing.T) {
	t.Chdir(t.TempDir())
	args := []string{"add", "logstash", "--set", "opensearch_url=https://search:9200"}
	if err := run(append(args, "--set", "elasticsearch_url=http://es:9200"), nil, io.Discard); err == nil {
		t.Fatal("mixed outputs accepted")
	}
	if err := run(args, nil, io.Discard); err != nil {
		t.Fatal(err)
	}
	pipeline, err := os.ReadFile("logstash/logstash.conf")
	if err != nil || !bytes.Contains(pipeline, []byte("opensearch {")) || bytes.Contains(pipeline, []byte("ssl_certificate_verification => false")) {
		t.Fatalf("%v %s", err, pipeline)
	}
	compose, err := os.ReadFile("compose.yaml")
	if err != nil || !bytes.Contains(compose, []byte("logstash-oss-with-opensearch-output-plugin:8.9.0")) {
		t.Fatalf("%v %s", err, compose)
	}
}

func TestServiceTUIRequiresTargetWhenAmbiguous(t *testing.T) {
	t.Chdir(t.TempDir())
	const original = "services: {original: {image: busybox}}\n"
	for _, name := range []string{"compose.yaml", "docker-compose.yml"} {
		writeTUIFile(t, name, original)
	}
	ui := startTUITest(t)
	ui.openRedis()
	ui.press(tcell.KeyBacktab, tcell.KeyBacktab, tcell.KeyBacktab, tcell.KeyEnter)
	ui.waitFor("Base (optional)")
	ui.press(tcell.KeyTab, tcell.KeyTab, tcell.KeyEnter)
	ui.waitFor("multiple Compose files")
	ui.press(tcell.KeyBacktab, tcell.KeyBacktab)
	ui.typeText("docker-compose.yml")
	ui.press(tcell.KeyTab, tcell.KeyTab, tcell.KeyEnter)
	ui.waitFor("redis · Parameters")
	ui.press(tcell.KeyEnter)
	frame := ui.waitFor("redis · Preview")
	if !strings.Contains(frame, "docker-compose.yml") {
		t.Fatal(frame)
	}
	ui.press(tcell.KeyTab, tcell.KeyEnter)
	ui.waitFor("Applied redis.")
	checkTUIFile(t, "compose.yaml", original)
	data, err := os.ReadFile("docker-compose.yml")
	if err != nil || !bytes.Contains(data, []byte("original")) || !bytes.Contains(data, []byte("redis")) {
		t.Fatalf("%v %s", err, data)
	}
	ui.press(tcell.KeyEscape, tcell.KeyEscape)
	ui.waitForExit()
}

func TestWizardClearsAdvancedValue(t *testing.T) {
	t.Chdir(t.TempDir())
	input := "\n\n\n\na\n0.5" + strings.Repeat("\n", 8) + "a\n" + strings.Repeat("\n", 8) + "yes\n"
	var out bytes.Buffer
	if err := run([]string{"wizard", "redis"}, strings.NewReader(input), &out); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile("compose.yaml")
	if err != nil || bytes.Contains(data, []byte("cpus:")) || !strings.Contains(out.String(), "cpus: 0.5") {
		t.Fatalf("%v %s", err, &out)
	}
}
