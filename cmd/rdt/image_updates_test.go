package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"rdt/internal/add"
)

func TestComposeImageUpdatesOutput(t *testing.T) {
	path := filepath.Join(t.TempDir(), "compose.yaml")
	if err := os.WriteFile(path, []byte("services: {app: {image: nginx:latest}}"), 0o600); err != nil {
		t.Fatal(err)
	}
	args := []string{"compose", "image-updates", "-f", path}
	var out bytes.Buffer
	if err := run(args, strings.NewReader(""), &out); err != nil || !strings.Contains(out.String(), "ambiguous tag") {
		t.Fatalf("unexpected text output %q, %v", out.String(), err)
	}
	out.Reset()
	if err := run(append([]string{"--json"}, args...), strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	var response struct {
		OK     bool
		Result composeImageUpdatesResult
	}
	if err := json.Unmarshal(out.Bytes(), &response); err != nil || !response.OK ||
		len(response.Result.Images) != 1 || response.Result.Images[0].Status != "skipped" ||
		response.Result.Images[0].CurrentTag != "latest" || response.Result.Images[0].OverrideCommand != "" {
		t.Fatalf("unexpected JSON output %q, %v", out.String(), err)
	}
}

func TestImageOverridePreview(t *testing.T) {
	update := add.ImageUpdate{Service: "app", Registry: "docker.io", Image: "library/nginx", ProposedTag: "1.2.3"}
	path := "here's $(compose).yaml"
	const posix = "rdt compose override app --base 'here'\\''s $(compose).yaml' -f 'here'\\''s $(compose).image-updates.yaml' --image docker.io/library/nginx:1.2.3 --dry-run"
	const powerShell = "rdt compose override app --base 'here''s $(compose).yaml' -f 'here''s $(compose).image-updates.yaml' --image docker.io/library/nginx:1.2.3 --dry-run"
	if got := imageOverridePreview(path, update, false); got != posix {
		t.Errorf("POSIX preview = %q", got)
	}
	if got := imageOverridePreview(path, update, true); got != powerShell {
		t.Errorf("PowerShell preview = %q", got)
	}
}
