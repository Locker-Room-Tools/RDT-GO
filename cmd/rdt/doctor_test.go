package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"rdt/internal/history"
)

func TestDoctorCommand(t *testing.T) {
	dir := t.TempDir()
	state := t.TempDir()
	t.Chdir(dir)
	t.Setenv("XDG_STATE_HOME", state)
	writeTUIFile(t, "compose.yaml", "services: {app: {image: alpine}}\n")
	for _, tc := range []struct {
		args []string
		want []string
		exit int
	}{
		{[]string{"doctor", "--help"}, []string{doctorUsage}, 0},
		{[]string{"doctor"}, []string{"Project diagnostics healthy", "history  missing"}, 0},
		{[]string{"--json", "doctor"}, []string{`"ok":true`, `"status":"healthy"`, `"operations":[]`}, 0},
		{[]string{"--json", "doctor", "-f", "absent.yaml"}, []string{`"ok":false`, `"status":"needs_attention"`, `"check":"compose","status":"missing"`}, 1},
		{[]string{"--json", "doctor", "-f", "absent/compose.yaml"}, []string{`"check":"project","status":"missing"`}, 1},
		{[]string{"--json", "doctor", "-f", ""}, []string{`"ok":false`, doctorUsage}, 2},
	} {
		var out bytes.Buffer
		err := run(tc.args, strings.NewReader(""), &out)
		exit := 0
		if err != nil {
			exit = 1
			var reported *reportedError
			if errors.As(err, &reported) {
				exit = reported.exitCode
			}
		}
		if exit != tc.exit {
			t.Errorf("%v returned exit %d, want %d: %v", tc.args, exit, tc.exit, err)
		}
		for _, want := range tc.want {
			if !strings.Contains(out.String(), want) {
				t.Errorf("%v returned %q, want %q", tc.args, out.String(), want)
			}
		}
	}
	if _, err := os.Stat(filepath.Join(state, "rdt")); !os.IsNotExist(err) {
		t.Fatalf("doctor created missing state: %v", err)
	}
	if runtime.GOOS != "windows" {
		if err := os.Chmod("compose.yaml", 0); err != nil {
			t.Fatal(err)
		}
		var out bytes.Buffer
		err := run([]string{"--json", "doctor"}, strings.NewReader(""), &out)
		if err == nil || !strings.Contains(out.String(), `"check":"compose","status":"unavailable"`) {
			t.Errorf("doctor returned %q, %v for an unreadable Compose file", out.String(), err)
		}
	}
}

func TestDoctorProjectEffectiveAccess(t *testing.T) {
	if runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
		t.Skip("requires Darwin or Linux directory permissions")
	}
	if os.Geteuid() == 0 {
		t.Skip("privileged users can bypass directory mode bits")
	}

	dir := t.TempDir()
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	target := filepath.Join(dir, "compose.yaml")
	writeTUIFile(t, target, "services: {app: {image: alpine}}\n")
	if err := os.Chmod(dir, 0o507); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.Chmod(dir, 0o700); err != nil {
			t.Error(err)
		}
	})

	response, err := callJSON(t, "doctor", "-f", target)
	if err == nil || !strings.Contains(string(response.Result), `"check":"project","status":"restricted"`) ||
		!strings.Contains(string(response.Result), `"permissions":"0507"`) {
		t.Fatalf("want restricted project with mode 0507, got %s, %v", response.Result, err)
	}
}

func TestDoctorReportsRecoveryWithoutChanges(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	target := filepath.Join(dir, "compose.yaml")
	const contents = "services: {app: {image: alpine, environment: [TOKEN=local-private-value]}}\n"
	writeTUIFile(t, target, contents)
	lock := filepath.Join(dir, ".rdt-add.lock")
	if err := os.Mkdir(lock, 0o700); err != nil {
		t.Fatal(err)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	j, err := history.Open(root, true)
	if err != nil {
		t.Fatal(err)
	}
	for _, status := range []history.Status{history.Interrupted, history.Pending} {
		entry := history.Entry{Operation: history.Add, Target: "compose.yaml", FileCount: 1}
		if err := j.Begin(&entry); err != nil {
			t.Fatal(err)
		}
		if status == history.Interrupted {
			if err := j.Finish(entry.ID, status); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := j.Close(); err != nil {
		t.Fatal(err)
	}
	db := filepath.Join(j.Directory, "history.sqlite3")
	before, err := os.ReadFile(db)
	if err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"doctor", "-f", target}, {"--json", "doctor", "-f", target}} {
		var out bytes.Buffer
		if err := run(args, strings.NewReader(""), &out); err == nil {
			t.Fatalf("%v succeeded for an interrupted project", args)
		}
		for _, want := range []string{"active or interrupted", "pending", "rdt history", "recovery guide"} {
			if !strings.Contains(out.String(), want) {
				t.Errorf("%v returned %q, want %q", args, out.String(), want)
			}
		}
		for _, private := range []string{"local-private-value", `"fingerprint":`, `"inverse":`} {
			if strings.Contains(out.String(), private) {
				t.Errorf("%v exposed %q", args, private)
			}
		}
	}
	if after, err := os.ReadFile(db); err != nil || !bytes.Equal(before, after) {
		t.Fatalf("doctor changed the journal: %v", err)
	}
	if after, err := os.ReadFile(target); err != nil || string(after) != contents {
		t.Fatalf("doctor changed the Compose file: %v", err)
	}
	if info, err := os.Stat(lock); err != nil || !info.IsDir() {
		t.Fatalf("doctor changed the project lock: %v", err)
	}
}
