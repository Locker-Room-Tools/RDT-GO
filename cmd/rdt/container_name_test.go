package main

import (
	"bytes"
	"errors"
	"os"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

func TestAddContainerName(t *testing.T) {
	t.Chdir(t.TempDir())
	for _, name := range []string{"", "a", "-cache", "cache name", "bad/name"} {
		response, err := callJSON(t, "add", "redis", "--container-name", name)
		if err == nil || response.Error == nil || response.Error.Code != "invalid_arguments" {
			t.Errorf("container name %q accepted: %+v, %v", name, response, err)
		}
	}

	var out bytes.Buffer
	if err := run([]string{"add", "redis", "--container-name", "123", "--dry-run"}, nil, &out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), `container_name: "123"`) {
		t.Fatalf("preview is missing the quoted container name:\n%s", &out)
	}
	if _, err := os.Stat("compose.yaml"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("preview or invalid input wrote Compose: %v", err)
	}

	for _, test := range []struct {
		name string
		args []string
		want any
	}{
		{name: "default"},
		{name: "specified", args: []string{"--container-name", "123"}, want: "123"},
	} {
		t.Run(test.name, func(t *testing.T) {
			path := test.name + ".yaml"
			args := append([]string{"add", "redis", "-f", path}, test.args...)
			if err := run(args, nil, &out); err != nil {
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
			name, present := model.Services["redis"]["container_name"]
			if name != test.want || present != (test.want != nil) {
				t.Fatalf("container_name = %v (%T), present = %t, want %v", name, name, present, test.want)
			}
		})
	}
}
