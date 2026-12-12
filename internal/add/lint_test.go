package add

import (
	"errors"
	"fmt"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"rdt/internal/preset"
)

func TestLintComposeClean(t *testing.T) {
	file := filepath.Join(t.TempDir(), "compose.yaml")
	writeFixture(t, file, `services:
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
	findings, err := LintCompose([]string{file})
	if err != nil || len(findings) != 0 {
		t.Fatalf("expected a clean lint result: %v, %+v", err, findings)
	}
}

func TestLintComposeFindings(t *testing.T) {
	file := filepath.Join(t.TempDir(), "compose.yaml")
	writeFixture(t, file, `services:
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
	findings, err := LintCompose([]string{file})
	var failure *Failure
	if !errors.As(err, &failure) || failure.Kind != ProjectFailure {
		t.Fatalf("invalid lint must fail: %v (%+v)", err, findings)
	}
	want := []struct {
		code, severity string
		line           int
	}{
		{"missing_healthcheck", "note", 2},
		{"latest_image", "warning", 3},
		{"missing_dependency", "error", 4},
		{"undeclared_network", "error", 5},
		{"undeclared_volume", "error", 7},
		{"dependency_cycle", "error", 14},
		{"missing_dependency", "error", 15},
		{"overlapping_port", "error", 17},
	}
	if len(findings) != len(want) {
		t.Fatalf("unexpected findings: %+v", findings)
	}
	for i, expected := range want {
		finding := findings[i]
		if finding.Code != expected.code || finding.Severity != expected.severity ||
			finding.Location.File != file || finding.Location.Line != expected.line || finding.Location.Column < 1 {
			t.Fatalf("finding %d was %+v, want %+v", i, finding, expected)
		}
	}
	related := findings[len(want)-1].Related
	if related == nil || related.File != file || related.Line != 8 || related.Column < 1 {
		t.Fatalf("unexpected related location: %+v", related)
	}
	again, _ := LintCompose([]string{file})
	if !reflect.DeepEqual(again, findings) {
		t.Fatalf("findings changed across runs: %+v, %+v", findings, again)
	}
	if output := fmt.Sprint(findings, err); strings.Contains(output, "secret-") || strings.Contains(output, "19081") || strings.Contains(output, "127.0.0.1") {
		t.Fatalf("lint exposed a Compose value: %s", output)
	}
}

func TestLintComposeReportsUnsupportedInputs(t *testing.T) {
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
			writeFixture(t, file, tc.source)
			files := []string{file}
			if tc.override != "" {
				override := filepath.Join(dir, "override.yaml")
				writeFixture(t, override, tc.override)
				files = append(files, override)
			}
			findings, err := LintCompose(files)
			if err != nil {
				t.Fatalf("lint warnings must not fail: %v", err)
			}
			codes := []string{}
			for _, finding := range findings {
				severity := "warning"
				if finding.Code == "missing_healthcheck" {
					severity = "note"
				}
				if finding.Severity != severity || finding.Location.Line < 1 || finding.Location.Column < 1 {
					t.Fatalf("unexpected finding: %+v", finding)
				}
				codes = append(codes, finding.Code)
			}
			if !reflect.DeepEqual(codes, tc.want) || strings.Contains(fmt.Sprint(findings), "secret-") {
				t.Fatalf("unexpected warnings: %+v", findings)
			}
		})
	}
}

func TestLintComposeRejectsInvalidSourceWithoutExposingParserErrors(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "compose.yaml")
	writeFixture(t, file, "services:\n  secret: {}\n  secret: {}\n")
	for _, tc := range []struct {
		file, code string
		line       int
	}{
		{file, "invalid_yaml", 3},
		{dir, "read_error", 1},
	} {
		findings, err := LintCompose([]string{tc.file})
		if err == nil || len(findings) != 1 || findings[0].Code != tc.code ||
			findings[0].Location.Line != tc.line || strings.Contains(fmt.Sprint(findings, err), "secret") {
			t.Fatalf("unexpected error: %v, %+v", err, findings)
		}
	}
}

func TestLintHealthcheckSeverity(t *testing.T) {
	for _, reverse := range []bool{false, true} {
		file := filepath.Join(t.TempDir(), "compose.yaml")
		db := "  db: {image: db:1}\n"
		app := "  app: {image: app:1, depends_on: {db: {condition: service_healthy}}}\n"
		body := db + app
		if reverse {
			body = app + db
		}
		writeFixture(t, file, "services:\n"+body+"  other: {image: other:1, healthcheck: {disable: true}}\n")
		findings, err := LintCompose([]string{file})
		if err != nil || len(findings) != 3 {
			t.Fatalf("unexpected findings: %+v %v", findings, err)
		}
		expected := []string{"warning", "note", "warning"}
		if reverse {
			expected[0], expected[1] = expected[1], expected[0]
		}
		for i, f := range findings {
			if f.Code != "missing_healthcheck" || f.Severity != expected[i] {
				t.Fatalf("line %d: %+v", i+2, f)
			}
		}
	}
}

func TestLintBuiltinDefaults(t *testing.T) {
	ids, err := preset.List("")
	if err != nil || len(ids) == 0 {
		t.Fatalf("catalog: %v", err)
	}
	for _, id := range ids {
		t.Run(id, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "compose.yaml")
			if _, err := Run(ComposeFiles{Output: path, NoHistory: true}, id, "", nil, Options{}, false); err != nil {
				t.Fatal(err)
			}
			findings, err := LintCompose([]string{path})
			if err != nil {
				t.Fatal(err)
			}
			for _, finding := range findings {
				if finding.Code != "missing_healthcheck" || finding.Severity != "note" {
					t.Errorf("unexpected diagnostic: %+v", finding)
				}
			}
		})
	}
}
