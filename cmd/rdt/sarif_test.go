package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestComposeLintSARIF(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("PATH", t.TempDir())
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(cwd, "compose #1.yaml")
	writeJSONFixture(t, file, `services:
  private-api: {image: private:2, healthcheck: {test: "true"}, ports: ["19081:80"]}
  private-web: {image: private:2, healthcheck: {test: "true"}, ports: ["19081:80"]}
`)
	var out bytes.Buffer
	if err := run([]string{"compose", "lint", "-f", file, "--format", "sarif"}, nil, &out); err == nil {
		t.Fatal("expected a failing lint status")
	}
	for _, value := range []string{"private", "19081", filepath.Base(cwd)} {
		if strings.Contains(out.String(), value) {
			t.Fatalf("report leaked %q", value)
		}
	}
	type location struct {
		PhysicalLocation struct {
			ArtifactLocation struct{ URI string }
			Region           struct{ StartLine, StartColumn int }
		}
	}
	var doc struct {
		Version string
		Runs    []struct {
			Tool struct {
				Driver struct {
					Name  string
					Rules []struct{ ID string }
				}
			}
			Results []struct {
				RuleID, Level               string
				Message                     struct{ Text string }
				Locations, RelatedLocations []location
			}
		}
	}
	if err := json.Unmarshal(out.Bytes(), &doc); err != nil || doc.Version != "2.1.0" || len(doc.Runs) != 1 {
		t.Fatalf("invalid SARIF document: %v %s", err, &out)
	}
	report := doc.Runs[0]
	driver := report.Tool.Driver
	if driver.Name == "" || len(driver.Rules) != 1 || driver.Rules[0].ID != "overlapping_port" || len(report.Results) != 1 {
		t.Fatalf("unexpected report: %s", &out)
	}
	finding := report.Results[0]
	if finding.RuleID != driver.Rules[0].ID || finding.Level != "error" || finding.Message.Text == "" {
		t.Fatalf("unexpected finding: %+v", finding)
	}
	for line, locations := range map[int][]location{3: finding.Locations, 2: finding.RelatedLocations} {
		if len(locations) != 1 {
			t.Fatalf("unexpected locations: %+v", locations)
		}
		got := locations[0].PhysicalLocation
		if got.ArtifactLocation.URI != "compose%20%231.yaml" || got.Region.StartLine != line || got.Region.StartColumn < 1 {
			t.Fatalf("unexpected location: %+v", got)
		}
	}
}

func TestComposeLintSARIFInputs(t *testing.T) {
	t.Chdir(t.TempDir())
	writeJSONFixture(t, "clean.yaml", "services: {app: {image: 'app:2', healthcheck: {test: true-check}}}\n")
	writeJSONFixture(t, "bad.yaml", "services: [")
	writeJSONFixture(t, "include.yaml", "include: [base.yaml]\nservices: {}\n")
	for _, tc := range []struct {
		file string
		fail bool
		want []string
	}{
		{"clean.yaml", false, []string{`"results":[]`}},
		{"include.yaml", false, []string{`"level":"warning"`, `"ruleId":"unsupported"`}},
		{"bad.yaml", true, []string{`"uri":"bad.yaml"`, `"uri":"clean.yaml"`, `"ruleId":"invalid_yaml"`, `"ruleId":"unsupported"`}},
	} {
		var out bytes.Buffer
		args := []string{"compose", "lint", "--format=sarif", "-f", tc.file}
		if tc.fail {
			args = append(args[:3], "-f", "clean.yaml", "-f", tc.file)
		}
		err := run(args, nil, &out)
		if (err != nil) != tc.fail || !json.Valid(out.Bytes()) {
			t.Fatalf("%v: %v %s", args, err, &out)
		}
		for _, want := range tc.want {
			if !strings.Contains(out.String(), want) {
				t.Errorf("want %s in %s", want, &out)
			}
		}
	}
	for _, args := range [][]string{{"--format", "xml", "-f", "clean.yaml"}, {"--format", "sarif", "-f", "../private.yaml"}} {
		var out bytes.Buffer
		if err := run(append([]string{"compose", "lint"}, args...), nil, &out); err == nil || out.Len() != 0 {
			t.Fatalf("invalid flags were accepted: %v %s", args, &out)
		}
	}
	response, err := callJSON(t, "compose", "lint", "--format=sarif", "-f", "clean.yaml")
	if err == nil || response.Error == nil || response.Error.Code != "invalid_arguments" {
		t.Fatalf("expected incompatible output error: %v %+v", err, response)
	}
}

func TestComposeLintSARIFRejectsOutsideSymlinks(t *testing.T) {
	outside := t.TempDir()
	writeJSONFixture(t, filepath.Join(outside, "bad.yaml"), "services: [")
	t.Chdir(t.TempDir())
	for _, tc := range []struct{ source, link, file string }{
		{outside, "dir", filepath.Join("dir", "bad.yaml")},
		{filepath.Join(outside, "bad.yaml"), "inside.yaml", "inside.yaml"},
	} {
		if err := os.Symlink(tc.source, tc.link); err != nil {
			t.Skipf("symlinks unavailable: %v", err)
		}
		var out bytes.Buffer
		err := run([]string{"compose", "lint", "-f", tc.file, "--format=sarif"}, nil, &out)
		if err == nil || !strings.Contains(out.String(), `"ruleId":"read_error"`) || strings.Contains(out.String(), "invalid_yaml") {
			t.Fatalf("expected a restricted read: %v %s", err, &out)
		}
	}
}
