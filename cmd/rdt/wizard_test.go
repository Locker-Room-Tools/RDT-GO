package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rdt/internal/add"
	"rdt/internal/preset"
)

func TestWizardLocalPreset(t *testing.T) {
	catalog := t.TempDir()
	writeJSONFixture(t, filepath.Join(catalog, "private", "preset.yaml"), `format_version: 1
id: private
compose: compose.tmpl
parameters:
  enabled: {type: boolean, default: true}
  label: {type: string, default: original}
  port: {type: integer, default: 8080, min: 1, max: 65535}
  token: {type: string, required: true, secret: true}
`)
	writeJSONFixture(t, filepath.Join(catalog, "private", "compose.tmpl"), `services:
  private:
    image: alpine:3
    ports:
      - "{{ .Params.port }}:80"
    environment:
      ENABLED: "{{ .Params.enabled }}"
      LABEL: {{ quote .Params.label }}
      TOKEN: {{ quote .Params.token }}
`)
	const secret = "synthetic-wizard-token"
	for _, test := range []struct {
		name, confirmation string
		applied            bool
	}{
		{name: "declined", confirmation: "n\n"},
		{name: "eof"},
		{name: "accepted", confirmation: "yes\n", applied: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			target := filepath.Join(t.TempDir(), "compose.yaml")
			base := filepath.Join(filepath.Dir(target), "base.yaml")
			writeJSONFixture(t, base, "services: {}\nnetworks: {backend: {}}\n")
			args := []string{"wizard", "private", "--preset-dir", catalog, "--base", base, "-f", target}
			answers := "\n\"\"\n70000\n8181\n" + secret + "\n" + test.confirmation
			var out bytes.Buffer
			if err := run(args, strings.NewReader(answers), &out); err != nil {
				t.Fatal(err)
			}
			for _, want := range []string{"default true", "between 1 and 65535", "[redacted]", "Apply this plan?"} {
				if !strings.Contains(out.String(), want) {
					t.Errorf("missing %q in wizard output: %s", want, &out)
				}
			}
			if strings.Contains(out.String(), secret) {
				t.Fatal("wizard output exposes the secret")
			}
			if strings.Contains(out.String(), "Network (name or quoted entry") {
				t.Fatal("wizard prompted for a network for a local preset")
			}

			data, err := os.ReadFile(target)
			if !test.applied {
				if !errors.Is(err, os.ErrNotExist) || !strings.Contains(out.String(), "Canceled.") {
					t.Fatalf("expected a safe cancellation: %v, %s", err, &out)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			for _, want := range []string{"8181:80", `ENABLED: "true"`, `LABEL: ""`, secret} {
				if !bytes.Contains(data, []byte(want)) {
					t.Fatalf("approved Compose plan is missing %q", want)
				}
			}
		})
	}

	t.Run("interrupted secret", func(t *testing.T) {
		target := filepath.Join(t.TempDir(), "compose.yaml")
		loaded, err := preset.Load("private", catalog)
		if err != nil {
			t.Fatal(err)
		}
		defer loaded.Close()

		var out bytes.Buffer
		answers := strings.NewReader("\r\r\r" + secret + "\x03")
		if err := configureTerminalPreset(add.ComposeFiles{Output: target}, loaded, answers, &out); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(out.String(), secret) || !strings.Contains(out.String(), "Canceled.") {
			t.Fatal("terminal must cancel without redrawing the interrupted secret")
		}
		if _, err := os.Stat(target); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("interrupted wizard wrote Compose: %v", err)
		}
	})
}

func TestWizardJSONIsRejected(t *testing.T) {
	var out bytes.Buffer
	err := run([]string{"--json", "wizard", "redis"}, nil, &out)
	var reported *reportedError
	if !errors.As(err, &reported) || reported.exitCode != 2 {
		t.Fatalf("expected a reported argument error, got %v", err)
	}
	if !strings.Contains(out.String(), `"code":"invalid_arguments"`) || strings.Count(out.String(), "\n") != 1 {
		t.Fatalf("expected one JSON error without prompts: %s", &out)
	}
}

func TestWizardSuggestsAdminAfterConfirmation(t *testing.T) {
	for _, confirm := range []string{"n", "y"} {
		t.Run(confirm, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "compose.yaml")
			loaded, err := preset.Load("mysql", "")
			if err != nil {
				t.Fatal(err)
			}
			defer loaded.Close()
			var out bytes.Buffer
			err = configurePreset(add.ComposeFiles{Output: path}, loaded, &out, func(prompt string, _ bool) (string, error) {
				if strings.HasPrefix(prompt, "Apply this plan?") {
					return confirm, nil
				}
				return "", nil
			})
			if err != nil {
				t.Fatal(err)
			}
			hint := strings.Contains(out.String(), "rdt wizard phpmyadmin")
			if hint != (confirm == "y") {
				t.Fatalf("wizard hint after %q: %s", confirm, &out)
			}
			data, err := os.ReadFile(path)
			if confirm == "n" {
				if !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("cancel wrote output: %v", err)
				}
			} else if err != nil || bytes.Contains(data, []byte("phpmyadmin")) || !bytes.Contains(data, []byte("mysql:")) {
				t.Fatalf("unexpected generated services: %s %v", data, err)
			}
		})
	}
}
