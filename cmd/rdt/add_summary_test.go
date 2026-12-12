package main

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestAppliedAddSummary(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("POSTGRES_PASSWORD", "DO_NOT_PRINT")
	summary := func(args ...string) string {
		t.Helper()
		var out bytes.Buffer
		result, err := execute(append(args, "--no-history"), nil, &out, false)
		if err != nil {
			t.Fatal(err)
		}
		if err := result.writeText(&out); err != nil || strings.Contains(out.String(), "Next step") {
			t.Fatalf("redirected output: %q, %v", &out, err)
		}
		return result.(changeResult).summary()
	}
	first := summary("add", "postgres", "redis")
	for _, want := range []string{"Added postgres, redis", `Created "compose.yaml"`, "  POSTGRES_DB\n  POSTGRES_PASSWORD\n  POSTGRES_USER\n", "rdt compose env -f 'compose.yaml' --write-example"} {
		if !strings.Contains(first, want) {
			t.Errorf("missing %q in %q", want, first)
		}
	}
	if strings.Contains(first, "DO_NOT_PRINT") {
		t.Fatal("environment value printed")
	}
	if _, err := os.Stat(".env.example"); !os.IsNotExist(err) {
		t.Fatalf("unexpected environment write: %v", err)
	}
	second := summary("add", "prometheus")
	if !strings.Contains(second, `Updated "compose.yaml"`) || !strings.Contains(second, "prometheus.yml") {
		t.Errorf("missing file summary: %s", second)
	}
	writeTUIFile(t, "stack.yaml", "format_version: 2\npresets: [{id: redis, name: cache}]\n")
	stack := summary("add", "--bundle", "stack.yaml", "-f", "stack output.yaml")
	if !strings.Contains(stack, "Added cache (redis)") || !strings.Contains(stack, "rdt compose check -f 'stack output.yaml'") {
		t.Errorf("bundle summary: %s", stack)
	}
}

func TestAddSummaryBaseAndOverride(t *testing.T) {
	t.Chdir(t.TempDir())
	base, target := "app's base.yaml", "app override.yaml"
	writeTUIFile(t, base, "services:\n  app:\n    image: 'app:${IMAGE_TAG:?set tag}'\n")
	result, err := execute([]string{"add", "redis", "--base", base, "-f", target, "--no-history"}, nil, &bytes.Buffer{}, false)
	if err != nil {
		t.Fatal(err)
	}
	change := result.(changeResult)
	want := "rdt compose env -f " + quoteComposePath(base, runtime.GOOS == "windows") + " -f 'app override.yaml' --write-example"
	if got := change.summary(); !strings.Contains(got, "IMAGE_TAG") || !strings.Contains(got, want) {
		t.Errorf("base and override: %s", got)
	}
	if err := os.Remove(target); err != nil {
		t.Fatal(err)
	}
	if got := change.summary(); !strings.Contains(got, "Could not determine") || strings.Contains(got, "--write-example") {
		t.Errorf("unavailable source: %s", got)
	}
	change.paths.Output = filepath.Join("sub", "bad\npath")
	if got := change.summary(); strings.Contains(got, "Next step") {
		t.Errorf("unsafe command: %s", got)
	}
}
