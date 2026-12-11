package main

import (
	"bytes"
	"os"
	"strings"
	"testing"

	"github.com/gdamore/tcell/v2"
)

const portConflictFixture = "services: {existing: {image: alpine, ports: ['6379:80']}}\n"

func TestWizardResolvesPublishedPort(t *testing.T) {
	t.Setenv("DOCKER_CONTEXT", "")
	t.Setenv("DOCKER_HOST", "tcp://example.invalid:2376")
	for _, test := range []struct {
		name, resolution, want string
	}{
		{"manual", "65536\n6400\ny\n", "127.0.0.1:6400:6379"},
		{"disabled", "d\ny\n", "(publication disabled)"},
		{"canceled", "\n", "Canceled."},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Chdir(t.TempDir())
			writeTUIFile(t, "compose.yaml", portConflictFixture)
			var out bytes.Buffer
			input := strings.NewReader("\n\ntrue\n\n" + test.resolution)
			if err := run([]string{"wizard", "redis"}, input, &out); err != nil {
				t.Fatalf("%v\n%s", err, &out)
			}
			if !strings.Contains(out.String(), "No available alternate") || !strings.Contains(out.String(), test.want) {
				t.Fatalf("expected conflict and %q, got %s", test.want, &out)
			}
			data, err := os.ReadFile("compose.yaml")
			if err != nil {
				t.Fatal(err)
			}
			switch test.name {
			case "canceled":
				checkTUIFile(t, "compose.yaml", portConflictFixture)
			case "manual":
				if !strings.Contains(out.String(), "between 1 and 65535") || !bytes.Contains(data, []byte(test.want)) {
					t.Fatalf("expected rejected invalid input and applied mapping, got %q\n%s", data, &out)
				}
			case "disabled":
				if !bytes.Contains(data, []byte("redis:")) || bytes.Count(data, []byte("ports:")) != 1 {
					t.Fatalf("expected Redis without its publication, got %q", data)
				}
			}
		})
	}
}

func TestTUICancelsPortConflictAndDisablesPublication(t *testing.T) {
	t.Setenv("DOCKER_CONTEXT", "")
	t.Setenv("DOCKER_HOST", "tcp://example.invalid:2376")
	t.Chdir(t.TempDir())
	writeTUIFile(t, "compose.yaml", portConflictFixture)
	ui := startTUITest(t)
	ui.openRedis()
	ui.press(tcell.KeyTab, tcell.KeyTab)
	ui.typeText(" ")
	ui.press(tcell.KeyTab, tcell.KeyEnter)
	ui.waitFor("Disable publication")
	ui.press(tcell.KeyEscape)
	ui.waitFor("redis · Parameters")
	checkTUIFile(t, "compose.yaml", portConflictFixture)
	ui.press(tcell.KeyEnter)
	ui.waitFor("Disable publication")
	ui.press(tcell.KeyDown, tcell.KeyEnter)
	ui.waitFor("(publication disabled)")
	checkTUIFile(t, "compose.yaml", portConflictFixture)
	ui.press(tcell.KeyTab, tcell.KeyEnter)
	ui.waitFor("Applied redis.")
	data, err := os.ReadFile("compose.yaml")
	if err != nil || !bytes.Contains(data, []byte("redis:")) || bytes.Count(data, []byte("ports:")) != 1 {
		t.Fatalf("expected Redis without its publication, got %q (%v)", data, err)
	}
	ui.press(tcell.KeyEscape, tcell.KeyEscape)
	ui.waitForExit()
}

func TestCLIRequiresOptInForAutomaticPortSelection(t *testing.T) {
	t.Setenv("DOCKER_CONTEXT", "")
	t.Setenv("DOCKER_HOST", "unix:///rdt-test.sock")
	t.Chdir(t.TempDir())
	writeTUIFile(t, "compose.yaml", "services: {existing: {image: alpine, ports: ['5432:80']}}\n")
	var out bytes.Buffer
	args := []string{"add", "postgres", "--dry-run"}
	if err := run(args, nil, &out); err != nil || !strings.Contains(out.String(), "127.0.0.1:5432:5432") {
		t.Fatalf("default add should keep the original mapping, got %v\n%s", err, &out)
	}
	out.Reset()
	if err := run(append(args, "--auto-port"), nil, &out); err != nil ||
		!strings.Contains(out.String(), "previous host port 5432") || strings.Contains(out.String(), "127.0.0.1:5432:5432") {
		t.Fatalf("automatic add should choose and report a different mapping, got %v\n%s", err, &out)
	}
	out.Reset()
	if err := run([]string{"add", "postgres", "--auto-port"}, nil, &out); err != nil || !strings.Contains(out.String(), "previous host port 5432") {
		t.Fatalf("automatic add should apply and report a different mapping, got %v\n%s", err, &out)
	}
}
