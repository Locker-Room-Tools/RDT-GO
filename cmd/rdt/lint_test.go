package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
)

func TestComposeLintCleanWithoutDocker(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	file := filepath.Join(t.TempDir(), "compose.yaml")
	writeJSONFixture(t, file, "services: {app: {image: app:2, healthcheck: {test: true-check}}}\n")
	response, err := callJSON(t, "compose", "lint", "-f", file)
	if err != nil || string(response.Result) != `{"findings":[]}` {
		t.Fatalf("expected a clean lint result: %v, %s", err, response.Result)
	}
}

func TestComposeLintFindingsWithoutDocker(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	file := filepath.Join(t.TempDir(), "compose.yaml")
	writeJSONFixture(t, file, `services:
  secret-app: {image: app:2, healthcheck: {test: "true"}, ports: ["19081:80"]}
  secret-worker: {image: app:2, healthcheck: {test: "true"}, ports: ["127.0.0.1:19081:80"]}
`)
	args := []string{"compose", "lint", "-f", file}
	response, err := callJSON(t, args...)
	var reported *reportedError
	if !errors.As(err, &reported) || reported.exitCode != 1 || response.Error == nil {
		t.Fatalf("invalid lint must exit with status 1: %v (%+v)", err, response)
	}
	var result composeLintResult
	if err := json.Unmarshal(response.Result, &result); err != nil || len(result.Findings) != 1 {
		t.Fatalf("expected one lint finding: %v, %s", err, response.Result)
	}
	finding := result.Findings[0]
	if finding.Code != "overlapping_port" || finding.Severity != "error" ||
		finding.Location.File != file || finding.Location.Line != 3 || finding.Location.Column < 1 ||
		finding.Related == nil || finding.Related.File != file || finding.Related.Line != 2 || finding.Related.Column < 1 {
		t.Fatalf("unexpected lint finding: %s", response.Result)
	}

	var textOutput bytes.Buffer
	if err := run(args, nil, &textOutput); err == nil {
		t.Fatal("expected text lint to report errors")
	}
	want := fmt.Sprintf("%q:3:%d: error [overlapping_port] %s See %q:2:%d.\n",
		file, finding.Location.Column, finding.Message, file, finding.Related.Column)
	if textOutput.String() != want {
		t.Fatalf("unexpected text finding: %s", &textOutput)
	}
	for _, output := range []string{string(response.Result), textOutput.String()} {
		if strings.Contains(output, "secret-") || strings.Contains(output, "19081") || strings.Contains(output, "127.0.0.1") {
			t.Fatalf("lint exposed a Compose value: %s", output)
		}
	}
}

func TestComposeLintRequiresFile(t *testing.T) {
	response, err := callJSON(t, "compose", "lint")
	var reported *reportedError
	if !errors.As(err, &reported) || reported.exitCode != 2 || response.Error == nil {
		t.Fatalf("expected invalid arguments: %v (%+v)", err, response)
	}
}
