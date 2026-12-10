package main

import (
	"bytes"
	"errors"
	"io"
	"os"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

func TestAddResourceLimits(t *testing.T) {
	t.Chdir(t.TempDir())
	for flag, values := range map[string][]string{
		"--cpus":   {"", "0", "-1", "NaN", "1e99", "0.00000000001"},
		"--memory": {"", "0m", "-1m", "1MiB", "8589934592g", "9223372036854775808"},
	} {
		for _, value := range values {
			response, err := callJSON(t, "add", "redis", flag, value)
			if err == nil || response.Error == nil || response.Error.Code != "invalid_arguments" {
				t.Errorf("invalid %s %q accepted: %+v, %v", flag, value, response, err)
			}
		}
	}

	var out bytes.Buffer
	if err := run([]string{"add", "redis", "--cpus", "0.5", "--memory", "512m", "--dry-run"}, nil, &out); err != nil {
		t.Fatal(err)
	}
	if preview := out.String(); !strings.Contains(preview, "cpus: 0.5") || !strings.Contains(preview, "mem_limit: 512m") {
		t.Fatalf("preview is missing resource limits:\n%s", &out)
	}
	if _, err := os.Stat("compose.yaml"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("preview or invalid input wrote Compose: %v", err)
	}

	for _, test := range []struct {
		name string
		args []string
		want map[string]any
	}{
		{name: "default"},
		{name: "cpu-only", args: []string{"--cpus", ".5"}, want: map[string]any{"cpus": 0.5}},
		{name: "memory-only", args: []string{"--memory", "536870912"}, want: map[string]any{"mem_limit": "536870912"}},
		{
			name: "combined",
			args: []string{"--container-name", "local-cache", "--cpus", "2", "--memory", "1GB"},
			want: map[string]any{"container_name": "local-cache", "cpus": 2, "mem_limit": "1GB"},
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			path := test.name + ".yaml"
			args := append([]string{"add", "redis", "-f", path}, test.args...)
			if err := run(args, nil, io.Discard); err != nil {
				t.Fatal(err)
			}
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			var model struct{ Services map[string]map[string]any }
			if err := yaml.Unmarshal(data, &model); err != nil {
				t.Fatal(err)
			}
			for _, field := range []string{"cpus", "mem_limit", "container_name"} {
				got, gotPresent := model.Services["redis"][field]
				want, wantPresent := test.want[field]
				if got != want || gotPresent != wantPresent {
					t.Errorf("%s = %v (%T), want %v (%T)", field, got, got, want, want)
				}
			}
		})
	}
}
