package main

import (
	"bytes"
	"fmt"
	"strings"
	"testing"

	"github.com/gdamore/tcell/v2"

	"rdt/internal/preset"
)

func TestWizardAndTUIDiscoveryManualAndNoCandidate(t *testing.T) {
	for _, tc := range []struct {
		id, image, parameter, value, want string
	}{
		{"phpmyadmin", "mariadb:11", "db_host", "manual-db", `PMA_HOST: "manual-db"`},
		{"pgadmin", "postgres:17", "db_host", "manual-db", `"Host":"manual-db"`},
		{"mongo-express", "mongo:8", "db_host", "manual-db", "@manual-db:27017"},
		{"kafka-ui", "apache/kafka:3.9.1", "bootstrap_servers", "manual-broker:29092", "manual-broker:29092"},
		{"kibana", "elasticsearch:8.19.26", "elasticsearch_url", "http://manual-search:9200", "http://manual-search:9200"},
		{"logstash", "elasticsearch:8.19.26", "elasticsearch_url", "http://manual-search:9200", "http://manual-search:9200"},
		{"filebeat", "logstash:8.19.26", "logstash_address", "manual-logstash:5044", "manual-logstash:5044"},
	} {
		t.Run(tc.id, func(t *testing.T) {
			for _, candidate := range []bool{false, true} {
				name := "no candidate"
				if candidate {
					name = "explicit value with candidate"
				}
				t.Run(name, func(t *testing.T) {
					t.Chdir(t.TempDir())
					image := "busybox"
					if candidate {
						image = tc.image
					}
					original := "services:\n  backend:\n    image: " + image + "\n    environment:\n      PASSWORD: NEVER_COPY\n"
					if candidate && tc.id == "kafka-ui" {
						original += "      KAFKA_LISTENERS: INTERNAL://:9092\n      KAFKA_ADVERTISED_LISTENERS: INTERNAL://backend:9092\n      KAFKA_LISTENER_SECURITY_PROTOCOL_MAP: INTERNAL:PLAINTEXT\n"
					}
					writeTUIFile(t, "compose.yaml", original)
					params, err := preset.Describe(tc.id, "")
					if err != nil {
						t.Fatal(err)
					}
					var input strings.Builder
					for _, p := range params {
						if p.Name == tc.parameter {
							input.WriteString(tc.value)
						}
						input.WriteByte('\n')
					}
					input.WriteString("n\n")
					var output bytes.Buffer
					if err := run([]string{"wizard", tc.id}, strings.NewReader(input.String()), &output); err != nil {
						t.Fatalf("%v\n%s", err, output.String())
					}
					if !strings.Contains(output.String(), tc.want) || strings.Contains(output.String(), "NEVER_COPY") || !strings.Contains(output.String(), "Apply this plan?") {
						t.Fatalf("unexpected preview:\n%s", output.String())
					}
					if candidate && !strings.Contains(output.String(), "@1.") {
						t.Fatalf("candidate was not offered:\n%s", output.String())
					}
					if !candidate && strings.Contains(output.String(), "@1.") {
						t.Fatalf("unexpected candidate:\n%s", output.String())
					}
					checkTUIFile(t, "compose.yaml", original)
					ui := startTUITest(t)
					ui.waitFor("Presets · Built-in")
					ui.typeText("/" + tc.id)
					ui.press(tcell.KeyEnter)
					ui.waitFor(tc.id + " · Parameters")
					index := -1
					for i, p := range params {
						if p.Name == tc.parameter {
							index = i
							break
						}
						ui.press(tcell.KeyTab)
					}
					if index < 0 {
						t.Fatal("parameter not found")
					}
					if params[index].HasDefault {
						ui.press(tcell.KeyEnd)
						for range len(fmt.Sprint(params[index].Default)) {
							ui.press(tcell.KeyBackspace2)
						}
					}
					ui.typeText(tc.value)
					for i := index; i < len(params); i++ {
						ui.press(tcell.KeyTab)
					}
					ui.press(tcell.KeyEnter)
					frame := ui.waitFor(tc.id + " · Preview")
					if !strings.Contains(frame, tc.want) {
						ui.press(tcell.KeyEnd)
						frame = ui.waitFor(tc.want)
					}
					if strings.Contains(frame, "NEVER_COPY") {
						t.Fatal("preview exposed a discovered credential")
					}
					checkTUIFile(t, "compose.yaml", original)
					ui.press(tcell.KeyEscape, tcell.KeyEscape, tcell.KeyEscape, tcell.KeyEscape)
					ui.waitForExit()
				})
			}
		})
	}
}
