package main

import (
	"errors"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/gdamore/tcell/v2"
)

func TestServiceTUIGrafanaMapping(t *testing.T) {
	for _, fixture := range grafanaMappingFixtures {
		t.Run(fixture.name, func(t *testing.T) {
			fixture.setup(t)
			ui := startTUITest(t)
			form := ui.openGrafana()
			if fixture.base != "" {
				ui.press(tcell.KeyBacktab)
				form = ui.setGrafanaTarget("compose.yaml", "base.yaml")
			}
			suggestion := fixture.url
			if fixture.answer != "" {
				suggestion = "http://metrics:9090"
				if fixture.compose == twoPrometheusServices {
					suggestion = ""
				}
			}
			switch {
			case fixture.incomplete:
				if !strings.Contains(form, "Discovery incomplete. Enter a URL") || strings.Contains(form, "http://metrics:9090") {
					t.Fatalf("form did not require an explicit URL:\n%s", form)
				}
				ui.press(tcell.KeyBacktab, tcell.KeyBacktab, tcell.KeyBacktab, tcell.KeyEnter)
				ui.waitFor("Prometheus discovery is incomplete")
				fixture.checkFiles(t)
				ui.typeText(fixture.answer)
				ui.press(tcell.KeyTab, tcell.KeyTab)
			case fixture.choices:
				if !strings.Contains(form, "Enter a URL or choose a service in Preview") {
					t.Fatalf("form is missing the choice prompt:\n%s", form)
				}
				ui.press(tcell.KeyBacktab, tcell.KeyBacktab, tcell.KeyBacktab, tcell.KeyEnter)
				if frame := ui.waitFor("Choose a Prometheus service"); !strings.Contains(frame, "http://metrics:9090") || !strings.Contains(frame, fixture.url) {
					t.Fatalf("missing Prometheus choices:\n%s", frame)
				}
				ui.press(tcell.KeyDown, tcell.KeyDown, tcell.KeyEnter)
				if frame := ui.waitFor("grafana · Parameters"); !strings.Contains(frame, fixture.url) {
					t.Fatalf("form is missing the selected URL:\n%s", frame)
				}
				ui.press(tcell.KeyTab, tcell.KeyTab)
			case fixture.answer != "":
				ui.enterGrafanaURL(suggestion, fixture.answer)
				ui.press(tcell.KeyTab, tcell.KeyTab)
			default:
				if !strings.Contains(form, suggestion) {
					t.Fatalf("form is missing %q:\n%s", suggestion, form)
				}
				if fixture.base == "" {
					ui.press(tcell.KeyBacktab)
				}
				ui.press(tcell.KeyBacktab, tcell.KeyBacktab)
			}
			ui.press(tcell.KeyEnter)
			fixture.checkPreview(t, ui.grafanaPreviewURL(fixture.url))
			ui.press(tcell.KeyEscape)
			ui.waitFor("grafana · Parameters")
			ui.press(tcell.KeyEscape)
			ui.waitFor("Presets · Built-in")
			ui.press(tcell.KeyEscape, tcell.KeyEscape)
			ui.waitForExit()
			fixture.checkFiles(t)
		})
	}
}

func TestServiceTUIGrafanaTargetChange(t *testing.T) {
	for _, tc := range []struct {
		name, target, typed, url string
		status                   string
	}{
		{name: "replace suggestion", target: strings.ReplaceAll(metricsCompose, "metrics", "alternate"), url: "http://alternate:9090"},
		{name: "clear stale suggestion", url: "http://prometheus:9090"},
		{name: "require a new choice", target: twoPrometheusServices},
		{name: "preserve typed URL", target: twoPrometheusServices, typed: "https://metrics.example.test", url: "https://metrics.example.test"},
		{name: "require URL for incomplete target", target: includePrometheus, status: "Prometheus discovery is incomplete"},
		{name: "preserve typed URL for incomplete target", target: includePrometheus, typed: "https://metrics.example.test", url: "https://metrics.example.test"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Chdir(t.TempDir())
			writeTUIFile(t, "compose.yaml", metricsCompose)
			if tc.target != "" {
				writeTUIFile(t, "next.yaml", tc.target)
			}
			ui := startTUITest(t)
			if frame := ui.openGrafana(); !strings.Contains(frame, "http://metrics:9090") {
				t.Fatalf("form is missing the initial suggestion:\n%s", frame)
			}
			if tc.typed != "" {
				ui.enterGrafanaURL("http://metrics:9090", tc.typed)
				ui.press(tcell.KeyTab, tcell.KeyTab, tcell.KeyTab, tcell.KeyTab)
			} else {
				ui.press(tcell.KeyBacktab)
			}
			form := ui.setGrafanaTarget("next.yaml", "")
			ui.press(tcell.KeyBacktab, tcell.KeyBacktab, tcell.KeyEnter)
			switch {
			case tc.status != "":
				ui.waitFor(tc.status)
			case tc.url == "":
				ui.waitFor("Choose a Prometheus service")
			default:
				if !strings.Contains(form, tc.url) {
					t.Fatalf("changed target form is missing %q:\n%s", tc.url, form)
				}
				ui.grafanaPreviewURL(tc.url)
			}
			checkTUIFile(t, "compose.yaml", metricsCompose)
			if tc.target != "" {
				checkTUIFile(t, "next.yaml", tc.target)
			} else {
				checkGrafanaFileAbsent(t, "next.yaml")
			}
			checkGrafanaFileAbsent(t, "grafana")
			checkGrafanaFileAbsent(t, ".rdt-add.lock")
			if tc.status == "" {
				ui.press(tcell.KeyEscape)
			}
			ui.press(tcell.KeyEscape, tcell.KeyEscape, tcell.KeyEscape)
			ui.waitForExit()
		})
	}
}

func TestServiceTUIGrafanaRefusedTarget(t *testing.T) {
	fixture := grafanaMappingFixture{compose: includePrometheus, base: metricsCompose}
	fixture.setup(t)
	ui := startTUITest(t)
	ui.openGrafana()
	ui.press(tcell.KeyBacktab)
	ui.setGrafanaTarget("compose.yaml", "base.yaml")
	ui.press(tcell.KeyBacktab, tcell.KeyBacktab, tcell.KeyEnter)
	ui.waitFor("--base cannot check Compose files with a top-level include")
	fixture.checkFiles(t)
	ui.press(tcell.KeyEscape, tcell.KeyEscape, tcell.KeyEscape)
	ui.waitForExit()
}

func (d *tuiTestDriver) openGrafana() string {
	d.t.Helper()
	d.waitFor("Presets · Built-in")
	d.typeText("/")
	d.waitFor("Search ID")
	d.typeText("grafana")
	d.press(tcell.KeyEnter)
	return d.waitFor("grafana · Parameters")
}

func (d *tuiTestDriver) setGrafanaTarget(output, base string) string {
	d.t.Helper()
	d.press(tcell.KeyEnter)
	d.waitFor("Base (optional)")
	d.typeText(output)
	d.press(tcell.KeyTab)
	d.typeText(base)
	d.press(tcell.KeyTab, tcell.KeyEnter)
	return d.waitFor("grafana · Parameters")
}

func (d *tuiTestDriver) enterGrafanaURL(old, replacement string) {
	d.t.Helper()
	d.press(tcell.KeyTab, tcell.KeyTab, tcell.KeyTab, tcell.KeyEnd)
	d.press(slices.Repeat([]tcell.Key{tcell.KeyBackspace2}, len(old))...)
	d.typeText(replacement)
	d.waitFor(replacement)
}

func (d *tuiTestDriver) grafanaPreviewURL(url string) string {
	d.t.Helper()
	frame := d.waitFor("grafana · Preview")
	line := `url: "` + url + `"`
	if strings.Contains(frame, line) {
		return frame
	}
	d.press(tcell.KeyEnd)
	return d.waitFor(line)
}

func checkGrafanaFileAbsent(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected %s to be absent: %v", path, err)
	}
}
