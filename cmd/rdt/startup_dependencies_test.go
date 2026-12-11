package main

import (
	"bytes"
	"os"
	"strings"
	"testing"
)

func TestAddStartupDependencies(t *testing.T) {
	t.Chdir(t.TempDir())
	base := "services:\n  db:\n    image: postgres:alpine\n    healthcheck:\n      test: [CMD, pg_isready]\n"
	override := "services:\n  broker:\n    image: nats:alpine\n"
	for path, content := range map[string]string{"base.yaml": base, "dev.yaml": override} {
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	args := []string{"add", "redis", "--base", "base.yaml", "-f", "dev.yaml",
		"--depends-on", "db=service_healthy", "--depends-on", "broker"}

	var out bytes.Buffer
	if err := run(append(args, "--dry-run"), nil, &out); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"depends_on:", "db:", "condition: service_healthy", "broker:", "condition: service_started"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("preview lacks %q:\n%s", want, &out)
		}
	}
	unchanged, err := os.ReadFile("dev.yaml")
	if err != nil || string(unchanged) != override {
		t.Fatalf("preview changed the override: %q, %v", unchanged, err)
	}

	if err := run(args, nil, &out); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile("dev.yaml")
	if err != nil || !strings.Contains(string(got), "  broker:\n    image: nats:alpine\n") || !strings.Contains(string(got), "condition: service_healthy") {
		t.Fatalf("expected the original override and the new dependency: %q, %v", got, err)
	}
	unchanged, err = os.ReadFile("base.yaml")
	if err != nil || string(unchanged) != base {
		t.Fatalf("base changed: %q, %v", unchanged, err)
	}
}

func TestAddRejectsInvalidStartupDependenciesBeforeWriting(t *testing.T) {
	tests := []struct {
		name       string
		base       string
		override   string
		dependency string
		want       string
	}{
		{
			name: "missing service", dependency: "db", want: "unknown Compose service",
		},
		{
			name: "missing healthcheck", override: "services:\n  db:\n    image: postgres:alpine\n",
			dependency: "db=service_healthy", want: "needs an enabled Compose healthcheck",
		},
		{
			name:       "disabled base healthcheck",
			base:       "services:\n  db:\n    image: postgres:alpine\n    healthcheck:\n      test: [CMD, pg_isready]\n",
			override:   "services:\n  db:\n    healthcheck:\n      disable: true\n",
			dependency: "db=service_healthy", want: "needs an enabled Compose healthcheck",
		},
		{
			name:       "base healthcheck set to NONE in override",
			base:       "services:\n  db:\n    image: postgres:alpine\n    healthcheck:\n      test: [CMD, pg_isready]\n",
			override:   "services:\n  db:\n    healthcheck:\n      test: [NONE]\n",
			dependency: "db=service_healthy", want: "needs an enabled Compose healthcheck",
		},
		{
			name:       "self dependency",
			dependency: "redis", want: "dependency cycle",
		},
		{
			name:       "indirect cycle across files",
			base:       "services:\n  db:\n    image: postgres:alpine\n    depends_on: [broker]\n",
			override:   "services:\n  broker:\n    image: nats:alpine\n    depends_on: [redis]\n",
			dependency: "db", want: "dependency cycle",
		},
		{
			name:       "implicit Compose dependency causes a cycle",
			override:   "services:\n  db:\n    image: postgres:alpine\n    network_mode: service:redis\n",
			dependency: "db", want: "dependency cycle",
		},
		{
			name:       "services replaced in override",
			base:       "services:\n  db:\n    image: postgres:alpine\n",
			override:   "services: !override\n  broker:\n    image: nats:alpine\n",
			dependency: "db", want: "unknown Compose service",
		},
		{
			name: "unsupported condition", dependency: "db=service_completed_successfully", want: "condition must be",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Chdir(t.TempDir())
			args := []string{"add", "redis", "-f", "dev.yaml", "--depends-on", tt.dependency}
			if tt.base != "" {
				if err := os.WriteFile("base.yaml", []byte(tt.base), 0o600); err != nil {
					t.Fatal(err)
				}
				args = append(args, "--base", "base.yaml")
			}
			if err := os.WriteFile("dev.yaml", []byte(tt.override), 0o600); err != nil {
				t.Fatal(err)
			}
			var out bytes.Buffer
			err := run(args, nil, &out)
			if err == nil || !strings.Contains(err.Error(), tt.want) || out.Len() != 0 {
				t.Fatalf("expected %q and no success output, got %v and %q", tt.want, err, &out)
			}
			got, err := os.ReadFile("dev.yaml")
			if err != nil || string(got) != tt.override {
				t.Fatalf("failed add changed Compose: %q, %v", got, err)
			}
		})
	}
}
