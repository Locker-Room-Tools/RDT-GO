package main

import (
	"bytes"
	"os"
	"slices"
	"strings"
	"testing"

	"rdt/internal/add"
)

func TestComposeEnvOutput(t *testing.T) {
	t.Chdir(t.TempDir())
	writeJSONFixture(t, "compose.yaml", "services: {app: {image: alpine, environment: ['PASSWORD=${RDT_CLI_PASSWORD:?private-detail}']}}\n")
	writeJSONFixture(t, "compose.dev.yaml", "services: {app: {environment: ['TOKEN=${RDT_CLI_TOKEN}']}}\n")
	writeJSONFixture(t, ".env", "RDT_CLI_TOKEN=existing-credential\n")
	args := []string{"compose", "env", "-f", "compose.yaml", "-f", "compose.dev.yaml"}

	var out bytes.Buffer
	if err := run(args, nil, &out); err != nil || out.String() != "RDT_CLI_PASSWORD\nRDT_CLI_TOKEN\n" {
		t.Fatalf("unexpected environment listing: %q, %v", &out, err)
	}
	out.Reset()
	if err := run(append(args, "--write-example"), nil, &out); err != nil {
		t.Fatal(err)
	}
	example, err := os.ReadFile(".env.example")
	if err != nil || string(example) != "RDT_CLI_PASSWORD=\nRDT_CLI_TOKEN=\n" {
		t.Fatalf("unexpected example file: %q, %v", example, err)
	}

	out.Reset()
	generate := append([]string{"--json"}, args...)
	generate = append(generate, "--generate", "RDT_CLI_PASSWORD", "--generate", "RDT_CLI_TOKEN")
	if err := run(generate, nil, &out); err != nil {
		t.Fatal(err)
	}
	env, err := os.ReadFile(".env")
	if err != nil {
		t.Fatal(err)
	}
	_, after, ok := strings.Cut(string(env), "RDT_CLI_PASSWORD=")
	generated := strings.TrimSpace(after)
	if !ok || generated == "" {
		t.Fatal("expected a generated password")
	}
	for _, private := range []string{"private-detail", "existing-credential", generated} {
		if strings.Contains(out.String(), private) {
			t.Fatal("the JSON response exposed a value")
		}
	}
	response, err := callJSON(t, append(args, "--generate", "RDT_CLI_PASSWORD")...)
	result := decodeResult[add.EnvironmentResult](t, response, err)
	if !slices.Equal(result.Skipped, []string{"RDT_CLI_PASSWORD"}) || len(result.Added) != 0 {
		t.Fatalf("repeated generation should skip the existing entry: %+v", result)
	}
}
