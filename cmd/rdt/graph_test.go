package main

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"rdt/internal/add"
)

func TestComposeGraphOutput(t *testing.T) {
	dir := t.TempDir()
	base := filepath.Join(dir, "compose.yaml")
	override := filepath.Join(dir, "compose.dev.yaml")
	writeJSONFixture(t, base, `services:
  x.node:
    image: alpine
    environment: {TOKEN: sensitive-value}
    depends_on: [legacy, end]
  isolated:
    image: alpine
  legacy:
    image: alpine
  end:
    image: alpine
    depends_on:
      x.node: {condition: service_started}
      z-missing: {condition: service_started, required: false}
`)
	writeJSONFixture(t, override, `services:
  x.node:
    depends_on: !override [end]
  legacy: !reset null
`)

	var out bytes.Buffer
	single := []string{"compose", "graph", "-f", base}
	if err := run(single, nil, &out); err != nil || !strings.Contains(out.String(), "x.node -> legacy") {
		t.Fatalf("base graph should include the legacy dependency: %v\n%s", err, &out)
	}

	args := append(slices.Clone(single), "-f", override)
	const wantText = `Services
  end
  isolated
  x.node
  z-missing (missing)
Dependencies
  end -> x.node
  end -> z-missing
  x.node -> end
`
	out.Reset()
	if err := run(args, nil, &out); err != nil || out.String() != wantText {
		t.Fatalf("unexpected text graph: %v\n%s", err, &out)
	}

	const wantMermaid = `flowchart TD
  n0["end"]
  n1["isolated"]
  n2["x.node"]
  n3["z-missing (missing)"]
  n0 --> n2
  n0 --> n3
  n2 --> n0
`
	out.Reset()
	mermaidArgs := append(slices.Clone(args), "--format", "mermaid")
	if err := run(mermaidArgs, nil, &out); err != nil || out.String() != wantMermaid {
		t.Fatalf("unexpected Mermaid graph: %v\n%s", err, &out)
	}

	const wantJSON = `{"nodes":[{"name":"end","missing":false},{"name":"isolated","missing":false},{"name":"x.node","missing":false},{"name":"z-missing","missing":true}],"edges":[{"from":"end","to":"x.node"},{"from":"end","to":"z-missing"},{"from":"x.node","to":"end"}]}`
	response, err := callJSON(t, mermaidArgs...)
	if err != nil || string(response.Result) != wantJSON {
		t.Fatalf("unexpected JSON graph: %v\n%s", err, response.Result)
	}

	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 2 {
		t.Fatalf("unexpected project contents: %v, %v", entries, err)
	}
}

func TestComposeGraphRejectsUnsafeInput(t *testing.T) {
	for _, test := range []struct {
		name, source string
	}{
		{"include", "include: [sensitive-value.yaml]\n"},
		{"extends", "services: {app: {extends: {file: sensitive-value.yaml, service: app}}}\n"},
		{"outside project", "services: {app: {env_file: ../sensitive-value}}\n"},
		{"malformed YAML", "services: {sensitive-value: [}\n"},
		{"unsafe service name", `services: {'sensitive-value["injected"]': {image: alpine}}`},
		{"unsafe dependency name", `services: {app: {depends_on: ['sensitive-value["injected"]']}}`},
	} {
		t.Run(test.name, func(t *testing.T) {
			file := filepath.Join(t.TempDir(), "compose.yaml")
			writeJSONFixture(t, file, test.source)
			response, err := callJSON(t, "compose", "graph", "-f", file)
			if err == nil || response.Error == nil || response.Error.Code != add.ProjectFailure ||
				strings.Contains(response.Error.Message, "sensitive-value") || len(response.Result) != 0 {
				t.Fatalf("expected a safe read error: %+v, %v", response, err)
			}
		})
	}
}

func TestComposeGraphFlags(t *testing.T) {
	for _, args := range [][]string{
		{},
		{"-f"},
		{"-f", ""},
		{"-f", "base", "-f", "override", "-f", "third"},
		{"-f", "compose.yaml", "--format", "dot"},
		{"-f", "compose.yaml", "extra"},
	} {
		response, err := callJSON(t, append([]string{"compose", "graph"}, args...)...)
		if err == nil || response.Error == nil || response.Error.Code != add.InputFailure {
			t.Fatalf("expected invalid arguments for %q: %+v, %v", args, response.Error, err)
		}
	}
	response, err := callJSON(t, "compose", "graph", "--help")
	help := decodeResult[helpResult](t, response, err)
	if !strings.Contains(help.Usage, "rdt compose graph -f <compose-file> [-f <override-file>] [--format <text|mermaid>]") {
		t.Fatalf("graph usage missing from help: %s", help.Usage)
	}

	file := filepath.Join(t.TempDir(), "compose.yaml")
	writeJSONFixture(t, file, "services: {}\n")
	response, err = callJSON(t, "compose", "graph", "-f", file, "--format", "text")
	if err != nil || string(response.Result) != `{"nodes":[],"edges":[]}` {
		t.Fatalf("unexpected empty graph: %s, %v", response.Result, err)
	}
}
