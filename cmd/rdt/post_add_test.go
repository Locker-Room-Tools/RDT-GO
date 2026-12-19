package main

import (
	"bytes"
	"strings"
	"testing"

	"github.com/gdamore/tcell/v2"
)

func TestProxyPublicationGuidance(t *testing.T) {
	for _, tc := range []struct {
		name string
		args []string
		warn bool
	}{
		{"default", nil, true},
		{"custom port", []string{"--set", "port=8080"}, true},
		{"batch", []string{"redis"}, true},
		{"internal only", []string{"--set", "publish=false"}, false},
		{"typed false", []string{"--params-stdin"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Chdir(t.TempDir())
			var out bytes.Buffer
			in := strings.NewReader(`{"publish":false}`)
			if err := run(append([]string{"add", "nginx-proxy"}, tc.args...), in, &out); err != nil {
				t.Fatal(err)
			}
			if got := out.String(); !strings.Contains(got, "nginx.conf") || strings.Contains(got, "all host interfaces") != tc.warn {
				t.Fatalf("unexpected proxy guidance: %q", got)
			}
		})
	}
}

func TestPostAddOutput(t *testing.T) {
	t.Chdir(t.TempDir())
	const guidance = "Review the generated logstash.conf"
	const envPassword = "synthetic-environment-password"
	const urlPassword = "synthetic-url-password"
	t.Setenv("LOGSTASH_ELASTICSEARCH_PASSWORD", envPassword)
	args := []string{"add", "logstash", "--set", "elasticsearch_url=http://test:" + urlPassword + "@elastic:9200"}
	var out bytes.Buffer
	if err := run(append(args, "--dry-run"), nil, &out); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.String(), guidance) {
		t.Fatalf("preview includes post-add instructions: %s", &out)
	}
	out.Reset()
	if err := run(args, nil, &out); err != nil {
		t.Fatal(err)
	}
	if got := out.String(); !strings.Contains(got, guidance) || strings.Contains(got, envPassword) || strings.Contains(got, urlPassword) {
		t.Fatalf("unexpected post-add output: %q", got)
	}

	out.Reset()
	if err := run(args, nil, &out); err == nil || out.Len() != 0 {
		t.Fatalf("expected the duplicate add to fail without guidance, got %q and %v", &out, err)
	}

	out.Reset()
	if err := run([]string{"add", "redis", "-f", "redis.yaml"}, nil, &out); err != nil {
		t.Fatal(err)
	}
	if out.Len() != 0 {
		t.Fatalf("preset without instructions printed %q", &out)
	}

	out.Reset()
	if err := run([]string{"--json", "add", "prometheus", "-f", "metrics.yaml"}, nil, &out); err != nil {
		t.Fatal(err)
	}
	const want = `{"schema_version":1,"ok":true,"result":{"status":"applied","project_dir":".","files":[{"path":"metrics.yaml","action":"create"},{"path":"prometheus/prometheus.yml","action":"create"}]}}` + "\n"
	if got := out.String(); got != want {
		t.Fatalf("JSON output = %q, want %q", got, want)
	}
}

func TestWizardPostAddGuidance(t *testing.T) {
	t.Chdir(t.TempDir())
	const guidance = "Add your scrape targets to the generated prometheus.yml"
	for _, confirm := range []string{"n", "y"} {
		var out bytes.Buffer
		input := strings.NewReader("\n\n\n\n\n" + confirm + "\n")
		if err := run([]string{"wizard", "prometheus"}, input, &out); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(out.String(), guidance) != (confirm == "y") {
			t.Fatalf("unexpected guidance with confirmation %q: %s", confirm, &out)
		}
	}
}

func TestServiceTUIPostAddGuidance(t *testing.T) {
	t.Chdir(t.TempDir())
	ui := startTUITest(t)
	ui.waitFor("Presets · Built-in")
	ui.typeText("/PROMETHEUS")
	ui.waitFor("Search ID: PROMETHEUS")
	ui.press(tcell.KeyEnter)
	ui.waitFor("prometheus · Parameters")
	ui.press(tcell.KeyBacktab, tcell.KeyBacktab, tcell.KeyBacktab, tcell.KeyEnter)
	ui.waitFor("prometheus · Preview")
	ui.press(tcell.KeyTab, tcell.KeyEnter)
	ui.waitFor("Add your scrape targets to the generated prometheus.yml")
	ui.press(tcell.KeyEscape)
	ui.waitFor("Applied prometheus.")
	ui.press(tcell.KeyEscape, tcell.KeyEscape)
	ui.waitForExit()
}
