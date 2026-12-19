//go:build integration

package integration

import (
	"bytes"
	"context"
	"crypto/rand"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
)

func TestCommonPresetsInDocker(t *testing.T) {
	t.Run("proxy", func(t *testing.T) {
		compose := startCommonProject(t, `services:
  caddy:
    ports: !override
      - target: 80
        host_ip: 127.0.0.1
`, map[string][]string{
			"caddy":    {"--set", "upstream=wiremock:8080", "--set", "config_dir=./http"},
			"wiremock": {"--set", "config_dir=./stubs"},
		})
		checkHTTP(t, "http://"+strings.TrimSpace(compose("port", "caddy", "80"))+"/hello", "Hello from WireMock")
	})

	t.Run("mysql", func(t *testing.T) {
		t.Setenv("MYSQL_ROOT_PASSWORD", rand.Text())
		t.Setenv("MYSQL_DATABASE", "rdt_test")
		t.Setenv("MYSQL_USER", "rdt_app")
		t.Setenv("MYSQL_PASSWORD", rand.Text())
		compose := startCommonProject(t, "services: {}\n", map[string][]string{"mysql": nil})
		query := compose("exec", "-T", "mysql", "sh", "-ec",
			`MYSQL_PWD="$MYSQL_PASSWORD" mysql --protocol=TCP --host=127.0.0.1 --user="$MYSQL_USER" \
				--database="$MYSQL_DATABASE" --batch --skip-column-names --execute='SELECT DATABASE(), CURRENT_USER()'`)
		if strings.TrimSpace(query) != "rdt_test\trdt_app@%" {
			t.Fatalf("unexpected MySQL application query result: %q", query)
		}
	})

	t.Run("core", func(t *testing.T) {
		compose := startCommonProject(t, `services:
  nats:
    ports:
      - target: 4222
        host_ip: 127.0.0.1
`, map[string][]string{"nats": nil})
		nc := connectNATS(t, compose)
		if _, err := nc.Subscribe("rdt.echo", func(m *nats.Msg) {
			if err := m.Respond(m.Data); err != nil {
				t.Errorf("respond to Core NATS request: %v", err)
			}
		}); err != nil {
			t.Fatal(err)
		}
		reply, err := nc.Request("rdt.echo", []byte("hello"), 5*time.Second)
		if err != nil || string(reply.Data) != "hello" {
			t.Fatalf("Core NATS request/reply: %v, %v", reply, err)
		}
	})

	t.Run("jetstream", func(t *testing.T) {
		compose := startCommonProject(t, `services:
  nats:
    ports:
      - target: 4222
        host_ip: 127.0.0.1
`, map[string][]string{"nats": {"--set", "jetstream=true"}})

		nc := connectNATS(t, compose)
		js, err := jetstream.New(nc)
		if err != nil {
			t.Fatal(err)
		}

		ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
		defer cancel()
		_, err = js.CreateStream(ctx, jetstream.StreamConfig{
			Name: "RDT_TEST", Subjects: []string{"rdt.persist"}, Storage: jetstream.FileStorage,
		})
		if err != nil {
			t.Fatal(err)
		}
		ack, err := js.Publish(ctx, "rdt.persist", []byte("persisted"))
		if err != nil {
			t.Fatal(err)
		}
		nc.Close()

		recreate(t, compose, "nats")
		js, err = jetstream.New(connectNATS(t, compose))
		if err != nil {
			t.Fatal(err)
		}

		readCtx, cancelRead := context.WithTimeout(t.Context(), 15*time.Second)
		defer cancelRead()
		stream, err := js.Stream(readCtx, "RDT_TEST")
		if err != nil {
			t.Fatal(err)
		}
		message, err := stream.GetMsg(readCtx, ack.Sequence)
		if err != nil || !bytes.Equal(message.Data, []byte("persisted")) {
			t.Fatalf("JetStream message after recreation: %v, %v", message, err)
		}
	})
}

func startCommonProject(t *testing.T, override string, presets map[string][]string) func(...string) string {
	t.Helper()
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	dir := t.TempDir()
	base := filepath.Join(dir, "compose.yaml")
	testingOverride := filepath.Join(dir, "override.yaml")
	writeFile(t, testingOverride, []byte(override))

	for id, flags := range presets {
		args := append([]string{"add", id, "-f", base}, flags...)
		if image := os.Getenv("RDT_TEST_" + strings.ToUpper(strings.ReplaceAll(id, "-", "_")) + "_IMAGE"); image != "" {
			args = append(args, "--set", "image="+image)
		}
		command(t, 10*time.Second, "../bin/rdt", args...)
	}

	project := "rdt-common-" + strings.ToLower(rand.Text())
	options := []string{"compose", "-p", project, "-f", base, "-f", testingOverride}
	compose := func(args ...string) string {
		t.Helper()
		return command(t, 3*time.Minute, "docker", append(append([]string(nil), options...), args...)...)
	}

	t.Cleanup(func() { compose("down", "-v", "--remove-orphans") })
	t.Cleanup(func() {
		if t.Failed() {
			compose("logs", "--tail", "40")
		}
	})
	compose("up", "-d", "--wait", "--wait-timeout", "120")
	return compose
}

func recreate(t *testing.T, compose func(...string) string, services ...string) {
	t.Helper()
	id := func(service string) string {
		t.Helper()
		value := strings.TrimSpace(compose("ps", "-q", service))
		if value == "" {
			t.Fatalf("no running container for %s", service)
		}
		return value
	}
	before := make(map[string]string)
	for _, service := range services {
		before[service] = id(service)
	}
	compose(append([]string{"up", "-d", "--force-recreate", "--wait", "--wait-timeout", "120"}, services...)...)
	for _, service := range services {
		if id(service) == before[service] {
			t.Fatalf("%s container was not replaced", service)
		}
	}
}

func connectNATS(t *testing.T, compose func(...string) string) *nats.Conn {
	t.Helper()
	address := strings.TrimSpace(compose("port", "nats", "4222"))
	nc, err := nats.Connect("nats://"+address, nats.Timeout(5*time.Second))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(nc.Close)
	return nc
}

func checkHTTP(t *testing.T, url, want string) {
	t.Helper()
	client := &http.Client{Timeout: 2 * time.Second}
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		t.Fatal(err)
	}
	ticker := time.NewTicker(250 * time.Millisecond)
	defer ticker.Stop()

	var lastError error
	for {
		response, err := client.Do(req)
		if err == nil {
			body, readErr := io.ReadAll(io.LimitReader(response.Body, 4096))
			_ = response.Body.Close()
			if readErr == nil && response.StatusCode == http.StatusOK && bytes.Contains(body, []byte(want)) {
				return
			}
			err = fmt.Errorf("HTTP %s with body %q: %v", response.Status, body, readErr)
		}
		lastError = err

		select {
		case <-ctx.Done():
			t.Fatalf("GET %s did not return %q: %v", url, want, lastError)
		case <-ticker.C:
		}
	}
}
