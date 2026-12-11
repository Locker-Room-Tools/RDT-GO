package main

import (
	"bytes"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"testing"
)

func TestAddShowsLaunchCommandsForAppliedTextOutput(t *testing.T) {
	t.Chdir(t.TempDir())
	var out bytes.Buffer
	if err := run([]string{"add", "redis", "--show-launch-command"}, nil, &out); err != nil {
		t.Fatal(err)
	}
	want := "docker compose -f 'compose.yaml' up\ndocker compose -f 'compose.yaml' up -d\n"
	if out.String() != want {
		t.Fatalf("launch commands = %q, want %q", &out, want)
	}

	out.Reset()
	if err := run([]string{"add", "redis", "--show-launch-command"}, nil, &out); err == nil || out.Len() != 0 {
		t.Fatalf("failed add printed %q with error %v", &out, err)
	}
}

func TestAddLaunchCommandsRespectComposeOrderAndShellQuoting(t *testing.T) {
	t.Chdir(t.TempDir())
	base := "base team's $CACHE.yaml"
	override := "dev $(name).yaml"
	if err := os.WriteFile(base, []byte("services:\n  db:\n    image: alpine:latest\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	var out bytes.Buffer
	args := []string{"add", "redis", "--show-launch-command", "--base", base, "-f", override}
	if err := run(args, nil, &out); err != nil {
		t.Fatal(err)
	}

	baseArg := "'base team'\\''s $CACHE.yaml'"
	if runtime.GOOS == "windows" {
		baseArg = "'base team''s $CACHE.yaml'"
	}
	prefix := "docker compose -f " + baseArg + " -f 'dev $(name).yaml'"
	if want := prefix + " up\n" + prefix + " up -d\n"; out.String() != want {
		t.Fatalf("launch commands = %q, want %q", &out, want)
	}

	if runtime.GOOS != "windows" {
		line := strings.SplitN(out.String(), "\n", 2)[0]
		cmd := exec.Command("sh", "-c", "docker() { printf '%s\\n' \"$@\"; }\n"+line)
		argv, err := cmd.CombinedOutput()
		if want := "compose\n-f\n" + base + "\n-f\n" + override + "\nup\n"; err != nil || string(argv) != want {
			t.Fatalf("shell produced %q, %v; want %q", argv, err, want)
		}
	}
}

func TestAddLaunchOptionPreservesDefaultPreviewAndJSON(t *testing.T) {
	t.Chdir(t.TempDir())
	var out bytes.Buffer
	if err := run([]string{"add", "redis", "-f", "quiet.yaml"}, nil, &out); err != nil || out.Len() != 0 {
		t.Fatalf("default add printed %q with error %v", &out, err)
	}

	args := []string{"add", "redis", "--show-launch-command"}
	if err := run(append(args, "--dry-run"), nil, &out); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.String(), "docker compose") || !strings.Contains(out.String(), "services:") {
		t.Fatalf("unexpected preview: %q", &out)
	}

	out.Reset()
	if err := run(append([]string{"--json"}, args...), nil, &out); err != nil {
		t.Fatal(err)
	}
	want := "{\"schema_version\":1,\"ok\":true,\"result\":{\"status\":\"applied\",\"project_dir\":\".\",\"files\":[{\"path\":\"compose.yaml\",\"action\":\"create\"}]}}\n"
	if out.String() != want {
		t.Fatalf("JSON = %q, want %q", &out, want)
	}
}

func TestQuoteComposePathForPowerShell(t *testing.T) {
	if got := quoteComposePath("the team's $cache.yaml", true); got != "'the team''s $cache.yaml'" {
		t.Fatalf("PowerShell path = %q", got)
	}
}
