package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

const statusCanary = "synthetic-status-private-value"

func TestComposeStatusSnapshot(t *testing.T) {
	args, logPath := statusDockerFixture(t)
	const services = `[{"name":"absent","state":"absent","containers":[]},{"name":"api","state":"running","containers":[{"name":"chosen-project-api-1","state":"running","health":"healthy","ports":[]},{"name":"chosen-project-api-2","state":"running","health":"unhealthy","ports":[{"host_ip":"::1","published":18080,"target":80,"protocol":"tcp"}]}]},{"name":"db","state":"stopped","containers":[{"name":"chosen-project-db-1","state":"exited","health":"none","ports":[]}]}]`

	for _, scenario := range []string{"lines", "array"} {
		t.Run(scenario, func(t *testing.T) {
			t.Setenv("RDT_STATUS_SCENARIO", scenario)
			response, err := callJSON(t, args...)
			if err != nil || string(response.Result) != `{"status":"available","services":`+services+`}` {
				t.Fatalf("unexpected status JSON: %s (%v)", response.Result, err)
			}
		})
	}
	t.Setenv("RDT_STATUS_SCENARIO", "lines")
	var out bytes.Buffer
	const want = `absent  absent
api  running
  chosen-project-api-1  running  healthy
  chosen-project-api-2  running  unhealthy
    [::1]:18080 -> 80/tcp
db  stopped
  chosen-project-db-1  exited  none
`
	if err := run(args, nil, &out); err != nil || out.String() != want {
		t.Fatalf("unexpected text status: %s (%v)", &out, err)
	}
	checkTUIFile(t, logPath, strings.Repeat("context\ninfo\nconfig\nps\n", 3))
}

func TestComposeStatusFailures(t *testing.T) {
	for _, test := range []struct {
		scenario, status, calls string
	}{
		{"remote", "remote_context", "context\n"},
		{"context_error", "context_unavailable", "context\n"},
		{"daemon_error", "daemon_unavailable", "context\ninfo\n"},
		{"config_error", "model_unavailable", "context\ninfo\nconfig\n"},
		{"ps_error", "query_failed", "context\ninfo\nconfig\nps\n"},
		{"ps_invalid", "query_failed", "context\ninfo\nconfig\nps\n"},
		{"ps_large", "query_failed", "context\ninfo\nconfig\nps\n"},
	} {
		t.Run(test.scenario, func(t *testing.T) {
			args, logPath := statusDockerFixture(t)
			t.Setenv("RDT_STATUS_SCENARIO", test.scenario)
			response, err := callJSON(t, args...)
			var reported *reportedError
			if !errors.As(err, &reported) || reported.exitCode != 1 || response.Error == nil ||
				string(response.Result) != `{"status":"`+test.status+`","services":[]}` {
				t.Fatalf("unexpected failure: %s (%v)", response.Result, err)
			}
			if strings.Contains(response.Error.Message, statusCanary) {
				t.Fatal("status exposed Docker error output")
			}
			var out bytes.Buffer
			if err := run(args, nil, &out); err == nil || strings.Contains(err.Error()+out.String(), statusCanary) {
				t.Fatalf("unexpected text failure: %s (%v)", &out, err)
			}
			checkTUIFile(t, logPath, test.calls+test.calls)
		})
	}
}

func TestComposeStatusArguments(t *testing.T) {
	for _, args := range [][]string{{}, {"-f", ""}, {"-f", "compose.yaml", "extra"}} {
		response, err := callJSON(t, append([]string{"compose", "status"}, args...)...)
		var reported *reportedError
		if !errors.As(err, &reported) || reported.exitCode != 2 || response.Error == nil || response.Error.Code != "invalid_arguments" {
			t.Fatalf("expected invalid arguments for %q: %+v (%v)", args, response.Error, err)
		}
	}
	response, err := callJSON(t, "compose", "status", "--help")
	help := decodeResult[helpResult](t, response, err)
	if !strings.Contains(help.Usage, "rdt compose status -f <compose-file>") {
		t.Fatalf("status usage missing from help: %s", help.Usage)
	}
}

func statusDockerFixture(t *testing.T) ([]string, string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("requires a POSIX shell Docker fixture")
	}
	project := t.TempDir()
	base := filepath.Join(project, "base file.yaml")
	override := filepath.Join(project, "compose.override.yaml")
	const baseContents = "services: {api: {image: alpine}, absent: {image: alpine}}"
	const overrideContents = "services: {db: {image: alpine}}"
	writeTUIFile(t, base, baseContents)
	writeTUIFile(t, override, overrideContents)
	t.Cleanup(func() {
		checkTUIFile(t, base, baseContents)
		checkTUIFile(t, override, overrideContents)
		if entries, err := os.ReadDir(project); err != nil || len(entries) != 2 {
			t.Errorf("status altered project entries: %v (%v)", entries, err)
		}
	})
	bin := t.TempDir()
	logPath := filepath.Join(bin, "calls")
	t.Setenv("PATH", bin)
	t.Setenv("DOCKER_CONTEXT", "fixture")
	t.Setenv("DOCKER_HOST", "ssh://ignored-"+statusCanary)
	t.Setenv("RDT_STATUS_LOG", logPath)
	t.Setenv("RDT_STATUS_BASE", base)
	t.Setenv("RDT_STATUS_OVERRIDE", override)
	t.Setenv("RDT_STATUS_SECRET", statusCanary)
	if err := os.WriteFile(filepath.Join(bin, "docker"), []byte(`#!/bin/sh
set -eu
record() { printf '%s\n' "$1" >> "$RDT_STATUS_LOG"; }
fail() { printf '%s\n' "$RDT_STATUS_SECRET" >&2; exit 1; }
case "${1-}" in
	context)
		record context
		[ "$2" = inspect ] && [ "$DOCKER_CONTEXT" = fixture ] || fail
		case "$RDT_STATUS_SCENARIO" in
			remote) printf 'ssh://%s\n' "$RDT_STATUS_SECRET" ;;
			context_error) fail ;;
			*) printf 'unix:///rdt-test.sock\n' ;;
		esac
		;;
	--host)
		record info
		[ "$2" = unix:///rdt-test.sock ] && [ "$3" = info ] && [ -z "$DOCKER_CONTEXT" ] || fail
		[ "$RDT_STATUS_SCENARIO" != daemon_error ] || fail
		printf '%s\n' "$RDT_STATUS_SECRET"
		;;
	--host=unix:///rdt-test.sock)
		[ "$2" = compose ] && [ "$3" = --ansi ] && [ "$4" = never ] && [ -z "$DOCKER_CONTEXT" ] || fail
		[ "$5" = --project-name=chosen-project ] && [ "$6" = "--file=$RDT_STATUS_BASE" ] && [ "$7" = "--file=$RDT_STATUS_OVERRIDE" ] || fail
		shift 7
		record "$1"
		case "$*" in
			'config --services --no-env-resolution')
				[ "$RDT_STATUS_SCENARIO" != config_error ] || fail
				printf 'api\ndb\nabsent\n'
				;;
			'ps --all --orphans=false --format json')
				first='{"Name":"chosen-project-api-2","Service":"api","State":"running","Health":"unhealthy","Command":"'${RDT_STATUS_SECRET}'","Environment":"'${RDT_STATUS_SECRET}'","Publishers":[{"URL":"::1","TargetPort":80,"PublishedPort":18080,"Protocol":"tcp"},{"URL":"'${RDT_STATUS_SECRET}'","TargetPort":80,"PublishedPort":18081,"Protocol":"tcp"},{"TargetPort":80,"PublishedPort":0,"Protocol":"tcp"}]}'
				second='{"Name":"chosen-project-db-1","Service":"db","State":"exited","Health":"","Publishers":null}'
				third='{"Name":"chosen-project-api-1","Service":"api","State":"running","Health":"healthy"}'
				orphan='{"Name":"orphan","Service":"previous-service","State":"running"}'
				case "$RDT_STATUS_SCENARIO" in
					ps_error) fail ;;
					ps_invalid) printf '{"bad":"%s' "$RDT_STATUS_SECRET" ;;
					ps_large) printf '%1048577s' '' ;;
					array) printf '[%s,%s,%s,%s]\n' "$first" "$second" "$third" "$orphan" ;;
					*) printf '%s\n' "$first" "$second" "$third" "$orphan" ;;
				esac
				;;
			*) fail ;;
		esac
		;;
	*) fail ;;
esac
`), 0o700); err != nil {
		t.Fatal(err)
	}
	return []string{"compose", "status", "-f", base, "-f", override, "--project-name", "chosen-project"}, logPath
}
