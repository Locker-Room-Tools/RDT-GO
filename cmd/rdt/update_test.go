package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"runtime"
	"strings"
	"testing"

	"rdt/internal/update"
	"rdt/internal/version"
)

func TestUpdateHelpAndArgumentErrors(t *testing.T) {
	for _, args := range [][]string{{"--help"}, {"update", "-h"}, {"--json", "update", "--help"}} {
		var out bytes.Buffer
		if err := run(args, nil, &out); err != nil || !strings.Contains(out.String(), "rdt update [--check | --yes]") {
			t.Fatalf("run(%v) = %q, %v", args, out.String(), err)
		}
	}
	for _, args := range [][]string{{"update", "extra"}, {"--json", "update"}, {"update", "--check", "--yes"}} {
		if err := run(args, nil, io.Discard); err == nil {
			t.Fatalf("run(%v) accepted invalid arguments", args)
		}
	}
	if err := run([]string{"update"}, nil, io.Discard); err == nil || !strings.Contains(err.Error(), "install a stable RDT release first") {
		t.Fatalf("update from development binary = %v", err)
	}
}

func TestUpdateCheckJSON(t *testing.T) {
	if (runtime.GOOS != "linux" && runtime.GOOS != "darwin" && runtime.GOOS != "windows") ||
		(runtime.GOARCH != "amd64" && runtime.GOARCH != "arm64") {
		t.Skip("no release archive for this platform")
	}
	arch, extension := runtime.GOARCH, ".tar.gz"
	if runtime.GOOS == "windows" {
		extension = ".zip"
		if arch == "amd64" {
			arch = "x86_64"
		}
	}
	name := "rdt-v1.2.3-" + runtime.GOOS + "-" + arch + extension
	original := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = original })
	http.DefaultTransport = updateRoundTripper(func(req *http.Request) (*http.Response, error) {
		if req.URL.String() != "https://api.github.com/repos/Locker-Room-Tools/RDT-GO/releases/latest" {
			t.Errorf("unexpected update check HTTP request for %s", req.URL)
		}
		const base = "https://github.com/Locker-Room-Tools/RDT-GO/releases/download/v1.2.3/"
		body := fmt.Sprintf(`{"tag_name":"v1.2.3","assets":[{"name":%q,"browser_download_url":%q,"size":1},{"name":"SHA256SUMS","browser_download_url":%q,"size":1}]}`, name, base+name, base+"SHA256SUMS")
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body)), ContentLength: int64(len(body))}, nil
	})
	var out bytes.Buffer
	if err := run([]string{"--json", "update", "--check"}, nil, &out); err != nil {
		t.Fatal(err)
	}
	var response struct {
		OK     bool          `json:"ok"`
		Result update.Result `json:"result"`
	}
	if err := json.Unmarshal(out.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if !response.OK || response.Result.Asset != name || response.Result.InstalledVersion != version.Value ||
		response.Result.Status != "unknown_installed_version" || response.Result.LatestVersion != "v1.2.3" {
		t.Fatalf("update response = %s", out.String())
	}

	isolateUpdatePreferences(t)
	if err := saveSkippedUpdate("v1.2.3"); err != nil {
		t.Fatal(err)
	}
	installed := version.Value
	t.Cleanup(func() { version.Value = installed })
	version.Value = "v1.2.2"
	out.Reset()
	if err := run([]string{"--json", "update", "--check"}, nil, &out); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(out.Bytes(), &response); err != nil || !response.OK || response.Result.Status != string(update.Skip) {
		t.Fatalf("skipped update response = %s, %v", out.String(), err)
	}
}

func TestUpdateConfirmation(t *testing.T) {
	isolateUpdatePreferences(t)
	result := update.Result{InstalledVersion: "v1.0.0", LatestVersion: "v1.1.0"}
	for _, test := range []struct {
		answer string
		want   update.Decision
	}{
		{"yes\n", update.Install},
		{"n\n", update.Defer},
		{"\n", update.Defer},
		{"", update.Defer},
		{"skip\n", update.Skip},
	} {
		var out bytes.Buffer
		decision, err := confirmUpdate(t.Context(), strings.NewReader(test.answer), &out, result)
		if err != nil || decision != test.want || !strings.Contains(out.String(), result.LatestVersion) {
			t.Fatalf("confirm %q = %s, %v, output %q", test.answer, decision, err, out.String())
		}
	}
	var out bytes.Buffer
	decision, err := confirmUpdate(t.Context(), strings.NewReader("yes\n"), &out, result)
	if err != nil || decision != update.Skip || out.Len() != 0 {
		t.Fatalf("saved skip = %s, %v, output %q", decision, err, out.String())
	}
	result.LatestVersion = "v1.2.0"
	decision, err = confirmUpdate(t.Context(), strings.NewReader("yes\n"), &out, result)
	if err != nil || decision != update.Install || !strings.Contains(out.String(), result.LatestVersion) {
		t.Fatalf("new release = %s, %v, output %q", decision, err, out.String())
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	input, writer := io.Pipe()
	defer writer.Close()
	if _, err := confirmUpdate(ctx, input, io.Discard, result); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled confirmation = %v", err)
	}
}

func isolateUpdatePreferences(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("APPDATA", dir)
	t.Setenv("XDG_CONFIG_HOME", dir)
}

func TestUpdateResultText(t *testing.T) {
	for status, want := range map[string]string{
		"unknown_installed_version":  "Cannot compare",
		"installed_version_is_newer": "newer",
		"up_to_date":                 "up to date",
		"update_available":           "available",
		string(update.Defer):         "deferred",
		string(update.Skip):          "marked as skipped",
		"updated":                    "Previous executables",
	} {
		r := updateResult{update.Result{InstalledVersion: "v1.0.0", LatestVersion: "v1.1.0", Status: status, Asset: "test-archive"}}
		var out bytes.Buffer
		if err := r.writeText(&out); err != nil || !strings.Contains(out.String(), want) || !strings.Contains(out.String(), r.Asset) {
			t.Errorf("%s text = %q, %v", status, out.String(), err)
		}
	}
}

func TestUpdateBackupCleanupWarning(t *testing.T) {
	const warning = "remove older update backup: access denied"
	r := updateResult{update.Result{
		InstalledVersion: "v1.0.0", LatestVersion: "v1.1.0", Status: "updated", Asset: "test-archive",
		Backup: ".rdt-backup-200", BackupCleanupWarning: warning,
	}}
	var out bytes.Buffer
	if err := r.writeText(&out); err != nil || !strings.Contains(out.String(), "Warning: "+warning) || !strings.Contains(out.String(), r.Backup) {
		t.Fatalf("update text = %q, %v", out.String(), err)
	}
	out.Reset()
	if err := writeJSONResponse(&out, r, nil); err != nil {
		t.Fatal(err)
	}
	var response struct {
		OK     bool
		Result struct {
			Status  string
			Backup  string `json:"backup_directory"`
			Warning string `json:"backup_cleanup_warning"`
		}
	}
	if err := json.Unmarshal(out.Bytes(), &response); err != nil || !response.OK || response.Result.Status != "updated" ||
		response.Result.Backup != r.Backup || response.Result.Warning != warning {
		t.Fatalf("update JSON = %q, %v", out.String(), err)
	}
}

type updateRoundTripper func(*http.Request) (*http.Response, error)

func (f updateRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }
