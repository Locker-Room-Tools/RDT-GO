package add

import (
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

func TestHealthcheckSettingsRejectDisabledChecks(t *testing.T) {
	fields := []serviceField{{"interval", yamlString("12s")}}
	for _, check := range []string{"{disable: true}", "{test: [NONE]}", "!reset {}"} {
		fragment := []byte("services:\n  app:\n    image: nginx\n    healthcheck: " + check + "\n")
		if _, err := setPresetServiceFields(fragment, nil, fields); err == nil || !strings.Contains(err.Error(), "require an enabled healthcheck") {
			t.Errorf("healthcheck %s returned %v", check, err)
		}
	}
}

func TestHealthcheckSettingsPreserveAliasedDefaults(t *testing.T) {
	const fragment = `services:
  app:
    image: nginx
    x-default-healthcheck: &default_check
      test: ["CMD", "true"]
      interval: 5s
      timeout: 1s
    healthcheck: *default_check
`
	interval, retries := "12s", "7"
	fields, err := (HealthcheckTimings{Interval: &interval, Retries: &retries}).fields()
	if err != nil {
		t.Fatal(err)
	}
	result, err := setPresetServiceFields([]byte(fragment), nil, fields)
	if err != nil {
		t.Fatal(err)
	}
	var model struct {
		Services map[string]struct {
			Healthcheck map[string]any
			Defaults    map[string]any `yaml:"x-default-healthcheck"`
		}
	}
	if err := yaml.Unmarshal(result, &model); err != nil {
		t.Fatal(err)
	}
	service := model.Services["app"]
	if service.Defaults["interval"] != "5s" || service.Defaults["retries"] != nil ||
		service.Healthcheck["interval"] != "12s" || service.Healthcheck["timeout"] != "1s" || service.Healthcheck["retries"] != 7 {
		t.Fatalf("unexpected healthcheck mappings:\n%s", result)
	}
}
