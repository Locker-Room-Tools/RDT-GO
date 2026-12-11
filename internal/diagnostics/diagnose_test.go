package diagnostics

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"

	"rdt/internal/projecterror"
)

func TestDiagnoseComposeWithUnavailableDaemon(t *testing.T) {
	dir := prepareDiagnosticDocker(t)
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { listener.Close() })
	port := strconv.Itoa(listener.Addr().(*net.TCPAddr).Port)
	secret := "synthetic-credential-marker"
	missing := filepath.Join(dir, secret)
	t.Setenv("RDT_TEST_MODEL", fmt.Sprintf(`{"services":{
		"api":{"ports":[{"published":%q,"host_ip":"127.0.0.1"}],"volumes":[{"type":"bind","source":%q}],"environment":{"TOKEN":%q}},
		"web":{"ports":[{"published":%q}]}
	}}`, port, missing, secret, port))
	t.Setenv("RDT_TEST_DAEMON", "down")

	checks, err := DiagnoseCompose(t.Context(), []string{"base.yaml", "override.yaml"}, "project.env")
	var failure *projecterror.Error
	if !errors.As(err, &failure) || failure.Kind != DiagnosticFailure {
		t.Fatalf("expected a diagnostic failure, got %v", err)
	}
	assertDiagnosticStatuses(t, checks, DiagnosticFailed, DiagnosticPassed, DiagnosticFailed, DiagnosticFailed, DiagnosticFailed)
	for _, needle := range []string{`services."web".ports[1]`, `services."api".ports[1]`, `services."api".volumes[1]`} {
		if !slices.ContainsFunc(checks, func(check DiagnosticCheck) bool {
			return strings.Contains(strings.Join(check.Findings, "\n"), needle)
		}) {
			t.Errorf("missing finding for %s", needle)
		}
	}
	output, err := json.Marshal(checks)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(output), secret) || strings.Contains(string(output), port) || strings.Contains(failure.Error(), secret) {
		t.Fatal("diagnostics exposed a resolved Compose value")
	}
}

func TestDiagnoseComposeSkipsUnavailableChecks(t *testing.T) {
	dir := prepareDiagnosticDocker(t)
	cfg := filepath.Join(dir, "server.conf")
	writeFixture(t, cfg, "")
	t.Setenv("RDT_TEST_DOCKER_ENDPOINT", "ssh://example.invalid")

	for _, test := range []struct {
		name  string
		model string
		fail  bool
		want  []DiagnosticStatus
	}{
		{
			name: "unresolved", model: "synthetic invalid Docker output",
			fail: true,
			want: []DiagnosticStatus{DiagnosticPassed, DiagnosticFailed, DiagnosticSkipped, DiagnosticSkipped, DiagnosticSkipped},
		},
		{
			name: "remote", model: fmt.Sprintf(`{"services":{"api":{"ports":[{"published":"8080"}],"volumes":[{"type":"bind","source":%q}]}}}`, cfg),
			want: []DiagnosticStatus{DiagnosticPassed, DiagnosticPassed, DiagnosticPassed, DiagnosticSkipped, DiagnosticPassed},
		},
		{
			name: "dynamic", model: `{"services":{"api":{"ports":[{"published":"8000-8010"},{"published":"0"}]}}}`,
			want: []DiagnosticStatus{DiagnosticPassed, DiagnosticPassed, DiagnosticSkipped, DiagnosticSkipped, DiagnosticPassed},
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Setenv("RDT_TEST_MODEL", test.model)
			checks, err := DiagnoseCompose(t.Context(), []string{"base.yaml", "override.yaml"}, "project.env")
			if (err != nil) != test.fail {
				t.Fatalf("unexpected error: %v", err)
			}
			assertDiagnosticStatuses(t, checks, test.want...)
		})
	}
}

func TestDiagnoseComposeWithoutDockerCLI(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	t.Setenv("PATH", dir)
	writeFixture(t, "compose.yaml", "")
	checks, err := DiagnoseCompose(t.Context(), []string{"compose.yaml"}, "")
	if err == nil {
		t.Fatal("expected a failure for the missing Docker CLI")
	}
	assertDiagnosticStatuses(t, checks, DiagnosticFailed, DiagnosticSkipped, DiagnosticSkipped, DiagnosticSkipped, DiagnosticSkipped)
}

func TestDiagnosePublishedPortsSeparatesProtocolsAndAddresses(t *testing.T) {
	services := map[string]diagnosticService{
		"api": {Ports: []diagnosticPort{
			{Published: "8080", HostIP: "127.0.0.1"},
			{Published: "8080", HostIP: "127.0.0.2"},
			{Published: "8080", HostIP: "::"},
			{Published: "8080", Protocol: "udp"},
		}},
	}
	ports, report := diagnosePublishedPorts(services)
	if len(ports) != 4 || report.Status != DiagnosticPassed {
		t.Fatalf("separate IP bindings or protocols should be accepted: %+v", report)
	}
	service := services["api"]
	service.Ports = append(service.Ports, diagnosticPort{Published: "8080", HostIP: "0.0.0.0"})
	services["api"] = service
	_, report = diagnosePublishedPorts(services)
	if report.Status != DiagnosticFailed || len(report.Findings) != 2 {
		t.Fatalf("IPv4 wildcard must overlap only the two IPv4 TCP entries: %+v", report)
	}
}

func TestDiagnoseHostPortsDetectsUDPListener(t *testing.T) {
	listener, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { listener.Close() })
	port := strconv.Itoa(listener.LocalAddr().(*net.UDPAddr).Port)
	entry, ok := ParseFixedPublishedPort(port, "127.0.0.1", "udp", "udp")
	if !ok {
		t.Fatal("expected a fixed UDP port")
	}
	t.Setenv("DOCKER_CONTEXT", "")
	t.Setenv("DOCKER_HOST", "unix:///var/run/docker.sock")
	report := diagnoseHostPorts(t.Context(), "", []PublishedPort{entry})
	if report.Status != DiagnosticFailed {
		t.Fatalf("expected the occupied UDP port to be found: %+v", report)
	}
}

func prepareDiagnosticDocker(t *testing.T) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the Docker command fixture uses /bin/sh")
	}
	dir := t.TempDir()
	t.Chdir(dir)
	t.Setenv("PATH", dir)
	t.Setenv("DOCKER_CONTEXT", "rdt-diagnostics-test")
	t.Setenv("DOCKER_HOST", "")
	t.Setenv("RDT_TEST_DOCKER_ENDPOINT", "unix:///var/run/docker.sock")
	t.Setenv("RDT_TEST_DAEMON", "up")
	for _, name := range []string{"base.yaml", "override.yaml", "project.env"} {
		writeFixture(t, name, "")
	}
	const script = `#!/bin/sh
case "$1" in
    info)
        printf 'synthetic-credential-marker\n' >&2
        [ "$RDT_TEST_DAEMON" != down ]
        ;;
    context)
        printf '%s\n' "$RDT_TEST_DOCKER_ENDPOINT"
        ;;
    compose)
        if [ "$*" != "compose --ansi never --file=base.yaml --file=override.yaml --env-file=project.env config --format json --no-env-resolution" ]; then
            exit 1
        fi
        printf 'synthetic-credential-marker\n' >&2
        printf '%s\n' "$RDT_TEST_MODEL"
        ;;
    *) exit 1 ;;
esac
`
	if err := os.WriteFile(filepath.Join(dir, "docker"), []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	return dir
}

func assertDiagnosticStatuses(t *testing.T, checks []DiagnosticCheck, want ...DiagnosticStatus) {
	t.Helper()
	var got []DiagnosticStatus
	for _, check := range checks {
		got = append(got, check.Status)
	}
	if !slices.Equal(got, want) {
		t.Fatalf("diagnostic statuses = %v, want %v. Checks: %+v", got, want, checks)
	}
}

func writeFixture(t *testing.T, path, data string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
}
