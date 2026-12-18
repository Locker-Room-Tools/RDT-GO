//go:build integration

package integration

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"
)

func TestPostgresAndRedisPersistence(t *testing.T) {
	t.Setenv("POSTGRES_USER", "rdt_test")
	t.Setenv("POSTGRES_DB", "rdt_test")
	t.Setenv("POSTGRES_PASSWORD", rand.Text())

	compose := startCommonProject(t, "services: {}\n", map[string][]string{
		"postgres": {"--set", "publish=false"},
		"redis":    nil,
	})
	query := func(sql string) string {
		return strings.TrimSpace(compose("exec", "-T", "postgres", "sh", "-ec",
			`PGPASSWORD="$POSTGRES_PASSWORD" psql -h 127.0.0.1 -U "$POSTGRES_USER" -d "$POSTGRES_DB" -Atc "$1"`, "sh", sql))
	}
	query("CREATE TABLE probe (v INT); INSERT INTO probe VALUES (123)")
	if got := strings.TrimSpace(compose("exec", "-T", "redis", "redis-cli", "--raw", "CONFIG", "GET", "appendonly")); got != "appendonly\nyes" {
		t.Fatalf("unexpected Redis appendonly setting: %q", got)
	}
	if got := strings.TrimSpace(compose("exec", "-T", "redis", "redis-cli", "SET", "rdt:check", "persisted")); got != "OK" {
		t.Fatalf("Redis SET: %q", got)
	}

	recreate(t, compose, "postgres", "redis")
	if got := query("SELECT v FROM probe"); got != "123" {
		t.Fatalf("Postgres row after recreation: %q", got)
	}
	if got := strings.TrimSpace(compose("exec", "-T", "redis", "redis-cli", "GET", "rdt:check")); got != "persisted" {
		t.Fatalf("Redis key after recreation: %q", got)
	}
}

func TestPresetsInDocker(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	projectDir := t.TempDir()
	composePath := filepath.Join(projectDir, "compose.yaml")
	rdt, err := filepath.Abs("../bin/rdt")
	if err != nil {
		t.Fatal(err)
	}

	users := writeRPCDefinitions(t, projectDir)
	presets := []struct {
		id    string
		flags []string
	}{
		{"example-web", []string{"--preset-dir", "../examples/presets"}},
		{"nginx-proxy", []string{"--set", "upstream=example-web:80"}},
		{"prometheus", []string{"--set", "publish=false", "--set", "config_dir=./prom-config"}},
		{"rabbitmq", []string{"--set", "definitions_file=./rpc-definitions.json"}},
	}

	imageOverrides := map[string]string{
		"example-web": os.Getenv("RDT_TEST_NGINX_IMAGE"),
		"nginx-proxy": os.Getenv("RDT_TEST_NGINX_IMAGE"),
		"prometheus":  os.Getenv("RDT_TEST_PROMETHEUS_IMAGE"),
		"rabbitmq":    os.Getenv("RDT_TEST_RABBITMQ_IMAGE"),
	}

	for _, entry := range presets {
		args := append([]string{"add", entry.id, "-f", composePath}, entry.flags...)
		if image := imageOverrides[entry.id]; image != "" {
			args = append(args, "--set", "image="+image)
		}
		command(t, 10*time.Second, rdt, args...)
	}

	override := filepath.Join(projectDir, "override.yaml")
	writeFile(t, override, []byte(`services:
  nginx-proxy:
    ports: !override
      - target: 80
        host_ip: 127.0.0.1
  example-web:
    ports: !reset []
  rabbitmq:
    ports:
      - target: 5672
        host_ip: 127.0.0.1
`))

	project := "rdt-test-" + strings.ToLower(rand.Text())
	options := []string{"compose", "-p", project, "-f", composePath, "-f", override}
	compose := func(timeout time.Duration, args ...string) string {
		t.Helper()
		return command(t, timeout, "docker", append(append([]string(nil), options...), args...)...)
	}

	t.Cleanup(func() { compose(45*time.Second, "down", "-v", "--remove-orphans") })
	t.Cleanup(func() {
		if t.Failed() {
			compose(15*time.Second, "logs", "--tail", "60")
		}
	})

	compose(15*time.Second, "config", "--quiet")
	compose(4*time.Minute, "up", "-d", "--wait", "--wait-timeout", "120",
		"example-web", "nginx-proxy", "rabbitmq")

	check := func(want string, args ...string) {
		t.Helper()
		if result := compose(15*time.Second, args...); !strings.Contains(result, want) {
			t.Fatalf("want %q, got %q", want, result)
		}
	}

	proxy := strings.TrimSpace(compose(10*time.Second, "port", "nginx-proxy", "80"))
	if !strings.HasPrefix(proxy, "127.0.0.1:") {
		t.Fatalf("unexpected proxy binding: %q", proxy)
	}
	checkHTTP(t, "http://"+proxy+"/", "Hello from example-web")

	addr := strings.TrimSpace(compose(10*time.Second, "port", "rabbitmq", "5672"))
	check("guest", "exec", "-T", "rabbitmq", "rabbitmqctl", "-q", "eval",
		"application:get_env(rabbit, loopback_users).")
	verifyRPC(t, addr, users)

	compose(4*time.Minute, "up", "-d", "--wait", "--wait-timeout", "120", "prometheus")
	check("SUCCESS", "exec", "-T", "prometheus", "promtool", "check", "config", "/etc/prometheus/prometheus.yml")
	compose(30*time.Second, "exec", "-T", "prometheus", "sh", "-ec",
		`for i in $(seq 1 24); do
  wget -qO- 'http://127.0.0.1:9090/api/v1/query?query=up' | grep -Eq '"value":\[[^,]+,"1"\]' && exit 0
  sleep 1
done
exit 1`)
}

func verifyRPC(t *testing.T, addr string, users map[string]string) {
	t.Helper()
	dial := func(user, vhost string) (*amqp.Connection, error) {
		endpoint := url.URL{Scheme: "amqp", Host: addr, User: url.UserPassword(user, users[user]), Path: "/" + vhost}
		return amqp.DialConfig(endpoint.String(), amqp.Config{Dial: amqp.DefaultDial(5 * time.Second)})
	}

	connect := func(user string) *amqp.Connection {
		t.Helper()
		conn, err := dial(user, "rpc")
		if err != nil {
			t.Fatalf("connect as %s: %v", user, err)
		}
		t.Cleanup(func() { _ = conn.Close() })
		return conn
	}

	channel := func(conn *amqp.Connection) *amqp.Channel {
		t.Helper()
		ch, err := conn.Channel()
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = ch.Close() })
		return ch
	}

	worker := channel(connect("worker"))
	publish := func(ch *amqp.Channel, exchange, key string, request amqp.Publishing) {
		t.Helper()
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()
		if err := ch.PublishWithContext(ctx, exchange, key, false, false, request); err != nil {
			t.Fatal(err)
		}
	}

	get := func(ch *amqp.Channel, queue string) amqp.Delivery {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			message, ok, err := ch.Get(queue, true)
			if err != nil {
				t.Fatal(err)
			}
			if ok {
				return message
			}
			time.Sleep(50 * time.Millisecond)
		}
		t.Fatalf("no message arrived on %s", queue)
		return amqp.Delivery{}
	}

	alice, bob := connect("alice"), connect("bob")
	for _, caller := range []struct {
		name string
		conn *amqp.Connection
	}{{"alice", alice}, {"bob", bob}} {
		client := channel(caller.conn)
		publish(client, "rpc.requests", caller.name, amqp.Publishing{
			CorrelationId: caller.name, Body: []byte("request"), ReplyTo: "untrusted-client-input",
		})

		request := get(worker, "rpc.work")
		if request.RoutingKey != caller.name || string(request.Body) != "request" {
			t.Fatalf("unexpected request for %s", caller.name)
		}

		publish(worker, "rpc.replies", request.RoutingKey,
			amqp.Publishing{CorrelationId: request.CorrelationId, Body: []byte("reply")})
		reply := get(client, "rpc.replies."+caller.name)
		if reply.CorrelationId != caller.name || string(reply.Body) != "reply" {
			t.Fatalf("unexpected reply for %s", caller.name)
		}
	}

	denied := func(err error) {
		t.Helper()
		var protocolErr *amqp.Error
		if !errors.As(err, &protocolErr) || protocolErr == nil || protocolErr.Code != amqp.AccessRefused {
			t.Fatalf("expected AMQP ACCESS_REFUSED, got %v", err)
		}
	}

	_, _, err := channel(alice).Get("rpc.replies.bob", true)
	denied(err)
	_, err = channel(alice).QueueDeclare("rpc.unauthorized", false, false, false, false, nil)
	denied(err)

	spoof := channel(alice)
	closed := spoof.NotifyClose(make(chan *amqp.Error, 1))
	publish(spoof, "rpc.requests", "bob", amqp.Publishing{Body: []byte("denied")})
	select {
	case err := <-closed:
		denied(err)
	case <-time.After(5 * time.Second):
		t.Fatal("broker did not reject publishing with another caller's routing key")
	}

	if other, err := dial("alice", "rpc-other"); err == nil {
		_ = other.Close()
		t.Fatal("caller connected to a vhost without permissions")
	}
}

func writeRPCDefinitions(t *testing.T, projectDir string) map[string]string {
	t.Helper()
	example, err := os.ReadFile("../examples/rabbitmq-rpc/definitions.example.json")
	if err != nil {
		t.Fatal(err)
	}

	var definitions map[string]json.RawMessage
	if err := json.Unmarshal(example, &definitions); err != nil {
		t.Fatal(err)
	}
	definitions["vhosts"] = json.RawMessage(`[{"name":"rpc"},{"name":"rpc-other"}]`)
	example, err = json.Marshal(definitions)
	if err != nil {
		t.Fatal(err)
	}

	users := map[string]string{"alice": rand.Text(), "bob": rand.Text(), "worker": rand.Text()}
	for user, password := range users {
		// RabbitMQ SHA-256 hashes store the four-byte salt followed by SHA-256(salt || password).
		salt := make([]byte, 4)
		rand.Read(salt)
		hash := sha256.Sum256(append(salt, password...))
		encoded := base64.StdEncoding.EncodeToString(append(salt, hash[:]...))
		example = bytes.ReplaceAll(example, []byte("REPLACE_"+strings.ToUpper(user)+"_HASH"), []byte(encoded))
	}

	writeFile(t, filepath.Join(projectDir, "rpc-definitions.json"), example)
	return users
}

func writeFile(t *testing.T, path string, data []byte) {
	t.Helper()
	// The disposable RabbitMQ container runs under a different UID and needs to read its definitions.
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

func command(t *testing.T, timeout time.Duration, name string, args ...string) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	output, err := exec.CommandContext(ctx, name, args...).CombinedOutput()
	if err != nil {
		t.Fatalf("%s %s: %v\n%s", name, strings.Join(args, " "), err, output)
	}
	t.Logf("%s %s\n%s", name, strings.Join(args, " "), output)
	return string(output)
}
