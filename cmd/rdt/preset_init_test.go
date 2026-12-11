package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"rdt/internal/add"
)

func TestPresetInitCreatesUsableStarter(t *testing.T) {
	catalog := t.TempDir()
	response, err := callJSON(t, "preset", "init", "my-web", "--preset-dir", catalog)
	result := decodeResult[presetInitResult](t, response, err)
	if result.Preset != "my-web" || result.Directory != filepath.Join(catalog, "my-web") ||
		!slices.Equal(result.Files, []string{"preset.yaml", "compose.yaml.tmpl"}) {
		t.Fatalf("unexpected result: %+v", result)
	}
	entries, err := os.ReadDir(result.Directory)
	if err != nil || len(entries) != 2 || !entries[0].Type().IsRegular() || !entries[1].Type().IsRegular() {
		t.Fatalf("unexpected files: %v, %v", entries, err)
	}

	response, err = callJSON(t, "preset", "validate", "my-web", "--preset-dir", catalog)
	if validation := decodeResult[validationResult](t, response, err); !validation.Valid {
		t.Fatalf("validation = %+v", validation)
	}

	target := filepath.Join(t.TempDir(), "compose.yaml")
	var output bytes.Buffer
	err = run([]string{"add", "my-web", "--preset-dir", catalog, "-f", target, "--dry-run"}, nil, &output)
	if err != nil || !strings.Contains(output.String(), "nginx:stable-alpine") {
		t.Fatalf("dry-run = %q, %v", output.String(), err)
	}
	if _, err := os.Stat(target); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("dry-run target status = %v, want absence", err)
	}

	output.Reset()
	err = run([]string{"preset", "init", "true", "--preset-dir=" + catalog}, nil, &output)
	if err != nil || !strings.Contains(output.String(), `Created preset "true"`) {
		t.Fatalf("text init = %q, %v", output.String(), err)
	}
	if err := run([]string{"preset", "validate", "true", "--preset-dir", catalog}, nil, &output); err != nil {
		t.Fatalf("validate YAML-like ID: %v", err)
	}
}

func TestPresetInitHelpAndArguments(t *testing.T) {
	catalog := t.TempDir()
	for _, args := range [][]string{
		{"preset", "init", "--help"},
		{"preset", "init", "my-web", "-h"},
	} {
		response, err := callJSON(t, args...)
		if help := decodeResult[helpResult](t, response, err); help.Usage != presetInitUsage {
			t.Errorf("help = %q, want %q", help.Usage, presetInitUsage)
		}
	}
	for _, args := range [][]string{
		{"preset", "init"},
		{"preset", "init", "my-web"},
		{"preset", "init", "my-web", "--preset-dir="},
		{"preset", "init", "my-web", "--preset-dir", catalog, "extra"},
		{"preset", "init", "my-web", "--preset-dir", catalog, "--force"},
	} {
		response, err := callJSON(t, args...)
		if err == nil || response.Error == nil || response.Error.Code != add.InputFailure {
			t.Errorf("%q = %v, %+v, want an input error", args, err, response.Error)
		}
	}
	if entries, err := os.ReadDir(catalog); err != nil || len(entries) != 0 {
		t.Fatalf("catalog entries = %v, %v, want empty catalog", entries, err)
	}
}
