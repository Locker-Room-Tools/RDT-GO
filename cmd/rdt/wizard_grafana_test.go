package main

import (
	"bytes"
	"os"
	"slices"
	"strings"
	"testing"
)

const metricsCompose = "services:\n  metrics:\n    image: prom/prometheus:v3\n"
const twoPrometheusServices = metricsCompose + "  monitoring:\n    image: quay.io/prometheus/prometheus:v3\n"

type grafanaMappingFixture struct {
	name, compose, base, answer, url string
	choices                          bool
}

var grafanaMappingFixtures = []grafanaMappingFixture{
	{name: "nonstandard name", compose: metricsCompose, url: "http://metrics:9090"},
	{name: "host port differs", compose: metricsCompose + `    ports: ["127.0.0.1:19090:9090"]` + "\n", url: "http://metrics:9090"},
	{name: "no candidates", compose: "services:\n  metrics: {image: nginx}\n", url: "http://prometheus:9090"},
	{name: "explicit URL", compose: metricsCompose, answer: "https://metrics.example.test", url: "https://metrics.example.test"},
	{name: "two candidates", compose: twoPrometheusServices, choices: true, url: "http://monitoring:9090"},
	{name: "custom URL with two candidates", compose: twoPrometheusServices, answer: "https://metrics.example.test", url: "https://metrics.example.test"},
	{
		name:    "effective base and override",
		base:    twoPrometheusServices,
		compose: "services:\n  metrics:\n    command: [--web.listen-address=:9191]\n    ports: [{target: 9191, published: 19090}]\n  monitoring: {image: nginx}\n",
		url:     "http://metrics:9191",
	},
}

func TestWizardGrafanaMapping(t *testing.T) {
	for _, fixture := range grafanaMappingFixtures {
		t.Run(fixture.name, func(t *testing.T) {
			fixture.setup(t)
			args := []string{"wizard", "grafana", "-f", "compose.yaml"}
			if fixture.base != "" {
				args = append(args, "--base", "base.yaml")
			}
			answer := fixture.answer
			if fixture.choices {
				answer = "\n3\n2"
			}
			out := &grafanaWizardOutput{checkPreview: func(preview string) {
				fixture.checkPreview(t, preview)
			}}
			if err := run(args, strings.NewReader("\n\n\n"+answer+"\n\ny\n"), out); err != nil {
				t.Fatal(err)
			}
			if !out.previewed {
				t.Fatal("wizard did not request confirmation")
			}
			if fixture.choices {
				for _, want := range []string{"1. http://metrics:9090", "2. http://monitoring:9090", "Choose a listed service number or enter a custom URL."} {
					if !strings.Contains(out.String(), want) {
						t.Errorf("wizard output is missing %q", want)
					}
				}
			}
			fixture.checkApply(t)
		})
	}
}

func TestNoninteractiveGrafanaKeepsPresetDefault(t *testing.T) {
	fixture := grafanaMappingFixture{compose: metricsCompose, url: "http://prometheus:9090"}
	fixture.setup(t)
	var out bytes.Buffer
	if err := run([]string{"add", "grafana", "--dry-run"}, nil, &out); err != nil {
		t.Fatal(err)
	}
	fixture.checkPreview(t, out.String())
}

type grafanaWizardOutput struct {
	bytes.Buffer
	checkPreview func(string)
	previewed    bool
}

func (out *grafanaWizardOutput) WriteString(s string) (int, error) {
	if s == "Apply this plan? [y/N] " {
		out.previewed = true
		out.checkPreview(out.String())
	}
	return out.Buffer.WriteString(s)
}

func (fixture grafanaMappingFixture) setup(t *testing.T) {
	t.Helper()
	t.Chdir(t.TempDir())
	writeTUIFile(t, "compose.yaml", fixture.compose)
	if fixture.base != "" {
		writeTUIFile(t, "base.yaml", fixture.base)
	}
}

func (fixture grafanaMappingFixture) checkPreview(t *testing.T, preview string) {
	t.Helper()
	if !strings.Contains(preview, `url: "`+fixture.url+`"`) {
		t.Fatalf("preview is missing datasource URL %q:\n%s", fixture.url, preview)
	}
	checkTUIFile(t, "compose.yaml", fixture.compose)
	want := []string{"compose.yaml"}
	if fixture.base != "" {
		checkTUIFile(t, "base.yaml", fixture.base)
		want = []string{"base.yaml", "compose.yaml"}
	}
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	if !slices.Equal(names, want) {
		t.Fatalf("preview changed project files: %v, want %v", names, want)
	}
}

func (fixture grafanaMappingFixture) checkApply(t *testing.T) {
	t.Helper()
	compose, err := os.ReadFile("compose.yaml")
	if err != nil || !bytes.Contains(compose, []byte("  grafana:\n")) || !bytes.Contains(compose, []byte(strings.TrimPrefix(fixture.compose, "services:\n"))) {
		t.Fatalf("apply did not preserve existing services: %s (%v)", compose, err)
	}
	if fixture.base != "" {
		checkTUIFile(t, "base.yaml", fixture.base)
	}
	datasource, err := os.ReadFile("grafana/prometheus.yaml")
	if err != nil || !bytes.Contains(datasource, []byte(`url: "`+fixture.url+`"`)) {
		t.Fatalf("applied datasource is missing URL %q: %s (%v)", fixture.url, datasource, err)
	}
}
