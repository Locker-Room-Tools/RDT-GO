package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestComposeLintCleanWithoutDocker(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	file := filepath.Join(t.TempDir(), "compose.yaml")
	writeJSONFixture(t, file, `services:
  app:
    image: registry.example:5000/app:2
    healthcheck: {test: ["CMD", "true"]}
    depends_on:
      worker: {condition: service_started}
    networks: [default, shared]
    volumes:
      - store:/var/lib/app
      - ./settings:/etc/app:ro
      - /scratch
      - {type: volume, target: /tmp/app}
    ports: ["127.0.0.1:8080:80", "8080:80/udp", "80"]
  worker:
    image: worker:2
    healthcheck: {test: "true"}
    ports:
      - {host_ip: 127.0.0.2, published: 8080, target: 80}
      - "127.0.0.2:8080:80"
networks:
  shared: {external: true}
volumes:
  store: {external: true}
`)
	response, err := callJSON(t, "compose", "lint", "-f", file)
	if err != nil || string(response.Result) != `{"findings":[]}` {
		t.Fatalf("expected a clean lint result: %v, %s", err, response.Result)
	}
}

func TestComposeLintFindingsWithoutDocker(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	file := filepath.Join(t.TempDir(), "compose.yaml")
	writeJSONFixture(t, file, `services:
  secret-app:
    image: secret-registry/private:latest
    depends_on: [secret-worker, secret-missing]
    networks: {secret-network: {}}
    volumes:
      - {type: volume, source: secret-volume, target: /secret-mount}
    ports: ["19080-19081:80-81"]
    environment: {TOKEN: secret-env}
  secret-worker:
    image: worker:2
    healthcheck: {test: ["CMD", "true"]}
    depends_on:
      secret-app: {condition: service_started}
      secret-optional: {condition: service_started, required: false}
    ports:
      - {host_ip: "127.0.0.1", published: "19081", target: 8080}
`)
	args := []string{"compose", "lint", "-f", file}
	response, err := callJSON(t, args...)
	var reported *reportedError
	if !errors.As(err, &reported) || reported.exitCode != 1 || response.Error == nil {
		t.Fatalf("invalid lint must exit with status 1: %v (%+v)", err, response)
	}
	var result composeLintResult
	if err := json.Unmarshal(response.Result, &result); err != nil {
		t.Fatal(err)
	}
	want := []struct {
		code, severity string
		line           int
	}{
		{"missing_healthcheck", "warning", 2},
		{"latest_image", "warning", 3},
		{"missing_dependency", "error", 4},
		{"undeclared_network", "error", 5},
		{"undeclared_volume", "error", 7},
		{"dependency_cycle", "error", 14},
		{"missing_dependency", "error", 15},
		{"overlapping_port", "error", 17},
	}
	if len(result.Findings) != len(want) {
		t.Fatalf("unexpected findings: %s", response.Result)
	}
	var textOutput bytes.Buffer
	if err := run(args, nil, &textOutput); err == nil {
		t.Fatal("expected text lint to report errors")
	}
	for i, expected := range want {
		finding := result.Findings[i]
		if finding.Code != expected.code || finding.Severity != expected.severity ||
			finding.Location.File != file || finding.Location.Line != expected.line || finding.Location.Column < 1 {
			t.Fatalf("finding %d was %+v, want %+v", i, finding, expected)
		}
		if !strings.Contains(textOutput.String(), "["+finding.Code+"]") {
			t.Fatalf("text is missing finding %q: %s", finding.Code, &textOutput)
		}
	}
	related := result.Findings[len(want)-1].Related
	if related == nil || related.File != file || related.Line != 8 || related.Column < 1 {
		t.Fatalf("unexpected related location: %+v", related)
	}
	again, _ := callJSON(t, args...)
	if !bytes.Equal(again.Result, response.Result) {
		t.Fatalf("findings changed across runs: %s, %s", response.Result, again.Result)
	}
	for _, output := range []string{string(response.Result), textOutput.String()} {
		if strings.Contains(output, "secret-") || strings.Contains(output, "19081") || strings.Contains(output, "127.0.0.1") {
			t.Fatalf("lint exposed a Compose value: %s", output)
		}
	}
}

func TestComposeLintReportsUnsupportedInputs(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	for _, tc := range []struct {
		name, source, override string
		want                   []string
	}{
		{
			name: "overrides",
			source: `services:
  app: {depends_on: [other], ports: ["8080:80"]}
  web: {ports: ["8080:80"]}
`,
			override: "services: {app: {ports: !reset []}, other: {}}\n",
			want:     []string{"unsupported"},
		},
		{
			name:   "override tag alone",
			source: "services: {app: {depends_on: [other], ports: !override []}}\n",
			want:   []string{"unsupported"},
		},
		{
			name:   "include",
			source: "include: [not-opened.yaml]\nservices: {app: {depends_on: [other]}}\n",
			want:   []string{"unsupported"},
		},
		{
			name: "interpolation and inheritance",
			source: `services:
  app:
    image: "${IMAGE:-secret-image}"
    healthcheck: {test: "true"}
    depends_on: ["${SERVICE}"]
    networks: ["${NETWORK}"]
    volumes: ["${VOLUME}:/data"]
    ports: ["${PORT}:80", {published: "8090-8099", target: 80}]
  inherited: {extends: {file: not-opened.yaml, service: other}}
`,
			want: []string{"unsupported", "unsupported", "unsupported", "unsupported", "unsupported", "unsupported", "unsupported"},
		},
		{
			name: "reused YAML anchors",
			source: `x-first: &secret-anchor {A: one}
x-second: &secret-anchor {A: two}
services:
  app: {image: app:2, environment: *secret-anchor}
`,
			want: []string{"unsupported"},
		},
		{
			name: "profile-dependent cycle",
			source: `services:
  app:
    image: app:2
    healthcheck: {test: "true"}
    depends_on:
      db: {condition: service_started, required: false}
  db:
    image: db:2
    healthcheck: {test: "true"}
    profiles: [database]
    depends_on:
      app: {condition: service_started, required: false}
`,
			want: []string{"unsupported", "unsupported"},
		},
		{
			name: "implicit and unresolved dependencies",
			source: `x-dependency: &dependency other
services:
  app:
    image: app:2
    healthcheck: {test: "${CHECK}"}
    depends_on: [*dependency]
    links: [other]
`,
			want: []string{"unsupported", "unsupported", "unsupported"},
		},
		{
			name:   "advisory",
			source: "services: {app: {image: registry.example:5000/app}}\n",
			want:   []string{"missing_healthcheck", "latest_image"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			file := filepath.Join(dir, "compose.yaml")
			writeJSONFixture(t, file, tc.source)
			args := []string{"compose", "lint", "-f", file}
			if tc.override != "" {
				override := filepath.Join(dir, "override.yaml")
				writeJSONFixture(t, override, tc.override)
				args = append(args, "-f", override)
			}
			response, err := callJSON(t, args...)
			result := decodeResult[composeLintResult](t, response, err)
			codes := []string{}
			for _, finding := range result.Findings {
				if finding.Severity != "warning" || finding.Location.Line < 1 || finding.Location.Column < 1 {
					t.Fatalf("unexpected finding: %+v", finding)
				}
				codes = append(codes, finding.Code)
			}
			if !reflect.DeepEqual(codes, tc.want) || strings.Contains(string(response.Result), "secret-") {
				t.Fatalf("unexpected warnings: %s", response.Result)
			}
		})
	}
}

func TestComposeLintRejectsInvalidSourceWithoutExposingParserErrors(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "compose.yaml")
	writeJSONFixture(t, file, "services:\n  secret: {}\n  secret: {}\n")
	for _, tc := range []struct {
		file, code string
		line       int
	}{
		{file, "invalid_yaml", 3},
		{dir, "read_error", 1},
	} {
		response, err := callJSON(t, "compose", "lint", "-f", tc.file)
		var result composeLintResult
		if err == nil || json.Unmarshal(response.Result, &result) != nil ||
			len(result.Findings) != 1 || result.Findings[0].Code != tc.code ||
			result.Findings[0].Location.Line != tc.line || strings.Contains(string(response.Result), "secret") {
			t.Fatalf("unexpected error: %v, %s", err, response.Result)
		}
	}
}
