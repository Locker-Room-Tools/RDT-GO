package add

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

func TestStartupDependenciesPreservePresetDependencies(t *testing.T) {
	tests := []struct {
		name      string
		existing  string
		condition string
	}{
		{"short form", "    depends_on: [broker]\n", "service_started"},
		{"long form", "    depends_on:\n      broker:\n        condition: service_completed_successfully\n", "service_completed_successfully"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fragment := []byte("services:\n  app:\n    image: alpine:latest\n" + tt.existing)
			got, err := setPresetServiceFields(fragment, nil, nil, StartupDependency{Service: "db", Condition: "service_healthy"})
			if err != nil {
				t.Fatal(err)
			}
			var model struct {
				Services map[string]struct {
					DependsOn map[string]struct {
						Condition string `yaml:"condition"`
					} `yaml:"depends_on"`
				} `yaml:"services"`
			}
			if err := yaml.Unmarshal(got, &model); err != nil {
				t.Fatal(err)
			}
			dependencies := model.Services["app"].DependsOn
			if dependencies["broker"].Condition != tt.condition || dependencies["db"].Condition != "service_healthy" {
				t.Fatalf("unexpected dependencies: %#v", dependencies)
			}
		})
	}
}

func TestPlanStartupDependenciesUsesSelectedFilesWithoutResolvingEnvironment(t *testing.T) {
	dir := t.TempDir()
	base := filepath.Join(dir, "base.yaml")
	override := filepath.Join(dir, "override.yaml")
	baseYAML := `services:
  db:
    image: ${DB_IMAGE:?set DB_IMAGE when running Compose}
    healthcheck:
      test: pg_isready
  broker:
    image: nats:alpine
    depends_on:
      metrics:
        condition: service_started
        required: false
`
	overrideYAML := `services:
  db:
    healthcheck:
      disable: false
`
	for path, content := range map[string]string{base: baseYAML, override: overrideYAML} {
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	paths := ComposeFiles{Base: base, Output: override}
	options := Options{Dependencies: []StartupDependency{{Service: "db", Condition: "service_healthy"}}}
	plan, err := Run(paths, "redis", "", nil, options, true)
	if err != nil {
		t.Fatal(err)
	}
	if plan.Status != Planned || !strings.Contains(plan.Diff, "condition: service_healthy") {
		t.Fatalf("unexpected plan: %#v", plan)
	}
}
