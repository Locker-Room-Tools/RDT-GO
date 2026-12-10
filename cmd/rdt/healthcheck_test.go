package main

import (
	"bytes"
	"errors"
	"io"
	"os"
	"reflect"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

func TestAddHealthcheckTimings(t *testing.T) {
	t.Chdir(t.TempDir())
	for _, args := range [][]string{
		{"--healthcheck-interval", ""},
		{"--healthcheck-interval", "10"},
		{"--healthcheck-timeout", "999us"},
		{"--healthcheck-start-period", "-1s"},
		{"--healthcheck-start-interval", "999999999999h"},
		{"--healthcheck-retries", "-1"},
		{"--healthcheck-retries", "2147483648"},
	} {
		response, err := callJSON(t, append([]string{"add", "redis"}, args...)...)
		if err == nil || response.Error == nil || response.Error.Code != "invalid_arguments" {
			t.Errorf("expected invalid arguments for %v, got %+v and %v", args, response, err)
		}
	}

	var out bytes.Buffer
	if err := run([]string{"add", "nginx-static", "--healthcheck-retries", "4"}, nil, &out); err == nil ||
		!strings.Contains(err.Error(), "require an enabled healthcheck") {
		t.Fatalf("unexpected result for a preset without a healthcheck: %v", err)
	}
	if err := run([]string{"add", "redis", "--healthcheck-interval", "12s", "--dry-run"}, nil, &out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "interval: 12s") {
		t.Fatalf("preview is missing the new interval:\n%s", &out)
	}
	if _, err := os.Stat("compose.yaml"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("preview or invalid input wrote Compose: %v", err)
	}

	for _, test := range []struct {
		name string
		args []string
		want map[string]any
	}{
		{name: "default", want: map[string]any{"interval": "5s", "timeout": "3s", "retries": 5}},
		{name: "interval-only", args: []string{"--healthcheck-interval", "12s"}, want: map[string]any{"interval": "12s", "timeout": "3s", "retries": 5}},
		{
			name: "all-timings",
			args: []string{"--healthcheck-interval", "1m30s", "--healthcheck-timeout", "4s",
				"--healthcheck-start-period", "0s", "--healthcheck-start-interval", "500ms", "--healthcheck-retries", "7"},
			want: map[string]any{"interval": "1m30s", "timeout": "4s", "start_period": "0s", "start_interval": "500ms", "retries": 7},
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
			var model struct {
				Services map[string]struct{ Healthcheck map[string]any }
			}
			if err := yaml.Unmarshal(data, &model); err != nil {
				t.Fatal(err)
			}
			got := model.Services["redis"].Healthcheck
			test.want["test"] = []any{"CMD", "redis-cli", "ping"}
			if !reflect.DeepEqual(got, test.want) {
				t.Fatalf("healthcheck = %#v, want %#v", got, test.want)
			}
		})
	}
}
