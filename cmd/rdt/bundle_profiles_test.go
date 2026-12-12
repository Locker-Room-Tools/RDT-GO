package main

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"rdt/internal/add"
)

func TestBundleProfileValidationPreviewAndApply(t *testing.T) {
	bundle, err := filepath.Abs(filepath.Join("..", "..", "examples", "bundles", "inventory-profiles.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	const privateValue = "synthetic-bundle-profile-value"
	t.Setenv("COMPOSE_PROFILES", "development")
	t.Setenv("PROFILE_POSTGRES_TAG", privateValue)
	t.Setenv("RDT_INVENTORY_DB_POSTGRES_PASSWORD", privateValue)
	t.Setenv("XDG_STATE_HOME", t.TempDir())

	for _, test := range []struct {
		name, profile string
		want, absent  []string
	}{
		{
			name:   "base",
			want:   []string{"127.0.0.1:15432:5432", "127.0.0.1:5050:80"},
			absent: []string{"25432:5432", "35432:5432", "15050:80", "PROFILE_POSTGRES_TAG"},
		},
		{
			name: "development", profile: "development",
			want:   []string{"127.0.0.1:25432:5432", "${PROFILE_POSTGRES_TAG:-16-alpine}"},
			absent: []string{"15432:5432", "35432:5432", "127.0.0.1:5050:80", "15050:80"},
		},
		{
			name: "demo", profile: "demo",
			want:   []string{"127.0.0.1:35432:5432", "127.0.0.1:15050:80"},
			absent: []string{"15432:5432", "25432:5432", "127.0.0.1:5050:80", "PROFILE_POSTGRES_TAG"},
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			var profile []string
			if test.profile != "" {
				profile = []string{"--profile", test.profile}
			}
			target := filepath.Join(t.TempDir(), "compose.yaml")
			writeJSONFixture(t, filepath.Join(filepath.Dir(target), ".env"), "PROFILE_POSTGRES_TAG="+privateValue+"\n")
			response, err := callJSON(t, append([]string{"bundle", "validate", bundle}, profile...)...)
			validation := decodeResult[bundleValidationResult](t, response, err)
			if !validation.Valid || validation.PresetCount != 2 {
				t.Fatalf("unexpected validation result: %+v", validation)
			}
			args := append([]string{"add", "--bundle", bundle, "-f", target}, profile...)
			response, err = callJSON(t, append(slices.Clone(args), "--dry-run")...)
			preview := decodeResult[add.ChangeResult](t, response, err)
			if preview.Status != add.Planned {
				t.Fatalf("unexpected preview status: %s", preview.Status)
			}
			if _, err := os.Stat(target); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("validate or preview changed the project: %v", err)
			}

			response, err = callJSON(t, args...)
			applied := decodeResult[add.ChangeResult](t, response, err)
			if applied.Status != add.Applied || !slices.Equal(preview.Files, applied.Files) {
				t.Fatalf("apply diverged from preview: %+v", applied)
			}
			data, err := os.ReadFile(target)
			if err != nil {
				t.Fatal(err)
			}
			for _, content := range []string{preview.Diff, string(data)} {
				for _, marker := range append(slices.Clone(test.want), `"inventory-admin":`, `"inventory-db":`, "${RDT_INVENTORY_DB_POSTGRES_PASSWORD:?", "condition: service_healthy") {
					if !strings.Contains(content, marker) {
						t.Errorf("missing %q in bundle output:\n%s", marker, content)
					}
				}
				for _, marker := range append(slices.Clone(test.absent), privateValue) {
					if strings.Contains(content, marker) {
						t.Errorf("bundle output included an unexpected value or resolved a Compose reference")
					}
				}
			}
		})
	}
}

func TestBundleProfileRejectsInvalidInput(t *testing.T) {
	const canary = "synthetic-profile-secret"
	const base = "format_version: 2\npresets: [{id: postgres, name: db}, {id: pgadmin, name: admin, references: {db_host: db}}]\n"
	for _, test := range []struct {
		name, bundle, want string
		flags              []string
		kind               add.FailureKind
	}{
		{"unknown selection", base, "unknown bundle profile", []string{"--profile", canary}, add.InputFailure},
		{"unknown target", base + "profiles: {dev: {" + canary + ": {port: 15432}}}", "unknown bundle profile target", nil, add.InputFailure},
		{"unknown parameter in inactive profile", base + "profiles: {dev: {db: {" + canary + ": true}}}", "unknown bundle profile parameter", nil, add.InputFailure},
		{"reference override", base + "profiles: {dev: {admin: {db_host: " + canary + "}}}", "cannot override a reference", nil, add.InputFailure},
		{"invalid profile scalar", base + "profiles: {dev: {db: {port: [" + canary + "]}}}", "string, integer or boolean", nil, add.InputFailure},
		{"wrong parameter type", base + "profiles: {dev: {db: {port: " + canary + "}}}", "must be an integer", []string{"--profile", "dev"}, add.PresetFailure},
		{"parameter outside bounds", base + "profiles: {dev: {db: {port: 70000}}}", "must be between", []string{"--profile", "dev"}, add.PresetFailure},
		{"version one profile flag", "format_version: 1\npresets: [{id: redis}]", "require format_version 2", []string{"--profile", "dev"}, add.InputFailure},
		{"version one profiles key", "format_version: 1\npresets: [{id: redis}]\nprofiles: {}", "require format_version 2", nil, add.InputFailure},
		{"empty profile flag", base, "invalid bundle", []string{"--profile="}, add.InputFailure},
		{"duplicate profile flag", base, "invalid bundle", []string{"--profile", "dev", "--profile", "demo"}, add.InputFailure},
	} {
		t.Run(test.name, func(t *testing.T) {
			bundle := filepath.Join(t.TempDir(), "bundle.yaml")
			writeJSONFixture(t, bundle, test.bundle)
			project := t.TempDir()
			target := filepath.Join(project, "compose.yaml")
			for _, args := range [][]string{
				{"bundle", "validate", bundle},
				{"add", "--bundle", bundle, "-f", target, "--dry-run"},
				{"add", "--bundle", bundle, "-f", target},
			} {
				response, err := callJSON(t, append(args, test.flags...)...)
				if err == nil || response.Error == nil || response.Error.Code != test.kind {
					t.Fatalf("expected %s, got %v", test.kind, err)
				}
				if !strings.Contains(response.Error.Message, test.want) || strings.Contains(response.Error.Message, canary) {
					t.Fatal("expected a safe profile error")
				}
			}
			if entries, err := os.ReadDir(project); err != nil || len(entries) != 0 {
				t.Fatalf("invalid profile changed the project: %v, %v", entries, err)
			}
		})
	}
}
