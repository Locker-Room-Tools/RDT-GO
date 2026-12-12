package main

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestComposeImageDigestsOfflineAndApply(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	const digest = "sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	const compose = "services: {app: {image: nginx:latest}}\n"
	path := filepath.Join(t.TempDir(), "compose.yaml")
	if err := os.WriteFile(path, []byte(compose), 0o600); err != nil {
		t.Fatal(err)
	}
	args := []string{"--json", "compose", "image-digests", "-f", path, "--service", "app"}
	var output bytes.Buffer
	if err := run(args, strings.NewReader(""), &output); err != nil ||
		!strings.Contains(output.String(), `"status":"unresolved"`) || !strings.Contains(output.String(), `"current_image":"nginx:latest"`) {
		t.Fatalf("unexpected inspection output: %s (%v)", &output, err)
	}
	apply := slices.Concat(args, []string{"--expect-image", "nginx:latest", "--apply", digest})
	for _, bad := range [][]string{
		slices.Concat(apply, []string{"--resolve"}), slices.Concat(args, []string{"--apply", digest}),
		slices.Concat(args, []string{"--expect-image", "nginx:latest"}),
	} {
		output.Reset()
		if err := run(bad, strings.NewReader(""), &output); err == nil || !strings.Contains(output.String(), `"code":"invalid_arguments"`) {
			t.Fatalf("invalid flags were accepted: %s (%v)", &output, err)
		}
	}
	data, err := os.ReadFile(path)
	if err != nil || string(data) != compose {
		t.Fatalf("inspection changed Compose: %q, %v", data, err)
	}
	for _, status := range []string{"applied", "unchanged"} {
		output.Reset()
		if err := run(apply, strings.NewReader(""), &output); err != nil || !strings.Contains(output.String(), `"status":"`+status+`"`) {
			t.Fatalf("unexpected apply output: %s (%v)", &output, err)
		}
	}
	data, err = os.ReadFile(path)
	if expected := strings.Replace(compose, "nginx:latest", "'nginx:latest@"+digest+"'", 1); err != nil || string(data) != expected {
		t.Fatalf("unexpected applied Compose: %q, %v", data, err)
	}
}
