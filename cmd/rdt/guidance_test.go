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

func TestTerminalHelp(t *testing.T) {
	t.Setenv("TERM", "xterm-256color")
	t.Setenv("NO_COLOR", "")
	for _, tc := range []struct{ background, color string }{
		{"", "35"}, {"15;0", "38;2;210;164;255"}, {"0;15", "38;2;104;36;196"},
	} {
		t.Setenv("COLORFGBG", tc.background)
		got := terminalHelp(80)
		if !strings.HasPrefix(got, "\x1b["+tc.color+"m") || !strings.Contains(got, usage) || !strings.HasSuffix(got, "rdt add redis --dry-run") {
			t.Errorf("unexpected interactive help for COLORFGBG=%q", tc.background)
		}
	}
	if terminalHelp(79) != usage {
		t.Error("narrow terminal should keep plain usage")
	}
	t.Setenv("TERM", "dumb")
	if terminalHelp(80) != usage {
		t.Error("dumb terminal should keep plain usage")
	}
	t.Setenv("TERM", "xterm")
	t.Setenv("NO_COLOR", "1")
	if terminalHelp(80) != usage {
		t.Error("NO_COLOR should keep plain usage")
	}
}

func TestCommandHelpScope(t *testing.T) {
	t.Chdir(t.TempDir())
	for _, tc := range []struct {
		args       []string
		want, omit string
	}{
		{[]string{"add", "--help"}, "rdt add postgres redis --dry-run", "rdt compose"},
		{[]string{"add", "redis", "-h"}, "--healthcheck-retries", "rdt preset"},
		{[]string{"preset", "--help"}, "rdt preset init", "rdt catalog"},
		{[]string{"preset", "validate", "-h"}, "rdt preset validate redis", "rdt preset list"},
		{[]string{"preset", "show", "redis", "--help"}, "rdt preset show redis", "rdt preset init"},
		{[]string{"compose", "image-digests", "-h"}, "or -f", "image-updates"},
		{[]string{"bundle", "validate", "--help"}, "rdt bundle validate stack.yaml", "rdt bundle apply"},
		{[]string{"catalog", "add", "-h"}, "rdt catalog add team", "add-remote"},
		{[]string{"wizard", "redis", "--help"}, "rdt wizard redis", "rdt add"},
	} {
		var out bytes.Buffer
		if err := run(tc.args, nil, &out); err != nil || !strings.Contains(out.String(), tc.want) ||
			strings.Contains(out.String(), tc.omit) || !strings.Contains(out.String(), "Examples") {
			t.Errorf("%v: %s (%v)", tc.args, &out, err)
		}
	}
	var out bytes.Buffer
	if err := run([]string{"--help"}, nil, &out); err != nil || out.String() != usage+"\n" {
		t.Fatalf("global help changed: %v", err)
	}
	out.Reset()
	if err := run([]string{"add", "redis", "-f", "--help", "--dry-run"}, nil, &out); err != nil || !strings.Contains(out.String(), "+++ b/--help") {
		t.Fatalf("misread path: %q, %v", &out, err)
	}
	if files, err := os.ReadDir("."); err != nil || len(files) != 0 {
		t.Fatalf("unexpected writes: %v, %v", files, err)
	}
}

func TestPresetCorrections(t *testing.T) {
	t.Chdir(t.TempDir())
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"add", "postgresql"}, `Did you mean "postgres"?`},
		{[]string{"preset", "show", "redsi"}, `Did you mean "redis"?`},
		{[]string{"add", "redis", "postgre"}, `Did you mean "postgres"?`},
		{[]string{"add", "unrelated"}, "rdt preset list"},
		{[]string{"add", "redis", "--set", "prot=DO_NOT_PRINT"}, `Did you mean "port"?`},
		{[]string{"preset", "validate", "redis", "--set", "pubish=DO_NOT_PRINT"}, `Did you mean "publish"?`},
		{[]string{"add", "redis", "redis"}, "distinct names"},
		{[]string{"add", "apache-static", "apache-php"}, "--auto-port"},
	} {
		var out bytes.Buffer
		err := run(tc.args, nil, &out)
		var failure *add.Failure
		if !errors.As(err, &failure) || !strings.Contains(err.Error(), tc.want) || strings.Contains(err.Error(), "DO_NOT_PRINT") || out.Len() != 0 {
			t.Errorf("%v: %q %v", tc.args, &out, err)
		}
	}
	response, err := callJSON(t, "add", "postgresql")
	if err == nil || response.Error == nil || response.Error.Code != add.PresetFailure || response.Error.Message != `preset "postgresql": cannot read preset.yaml` {
		t.Fatalf("JSON error changed: %+v %v", response.Error, err)
	}
	err = run([]string{"add", "redis", "--params-stdin"}, strings.NewReader(`{"prot":"DO_NOT_PRINT"}`), &bytes.Buffer{})
	if err == nil || strings.Contains(err.Error(), "prot") || strings.Contains(err.Error(), "DO_NOT_PRINT") || strings.Contains(err.Error(), "Did you mean") {
		t.Fatalf("exposed supplied object: %v", err)
	}
	if files, err := os.ReadDir("."); err != nil || len(files) != 0 {
		t.Fatalf("unexpected writes: %v, %v", files, err)
	}
}

func TestPresetCorrectionUsesSelectedCatalog(t *testing.T) {
	dir := t.TempDir()
	check := func(id, want string, suggest bool) {
		t.Helper()
		err := run([]string{"preset", "show", id, "--preset-dir", dir}, nil, &bytes.Buffer{})
		if err == nil || !strings.Contains(err.Error(), want) || strings.Contains(err.Error(), "Did you mean") != suggest {
			t.Fatalf("%s: %v", id, err)
		}
	}
	if _, err := preset.Init("redix", dir); err != nil {
		t.Fatal(err)
	}
	check("redis", `Did you mean "redix"?`, true)
	if _, err := preset.Init("rediz", dir); err != nil {
		t.Fatal(err)
	}
	check("redis", "unknown preset", false)
	check("postgre", "unknown preset", false)
	if err := os.Mkdir(filepath.Join(dir, "redi"), 0700); err != nil {
		t.Fatal(err)
	}
	check("redi", "cannot read preset.yaml", false)
}

func TestArtifactCollisionGuidance(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.Mkdir("prometheus", 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join("prometheus", "prometheus.yml")
	writeTUIFile(t, path, "keep")
	err := run([]string{"add", "prometheus", "--no-history"}, nil, &bytes.Buffer{})
	if err == nil || !strings.Contains(err.Error(), "different directory") {
		t.Fatalf("collision: %v", err)
	}
	if got, err := os.ReadFile(path); err != nil || string(got) != "keep" {
		t.Fatalf("existing file: %q %v", got, err)
	}
}
