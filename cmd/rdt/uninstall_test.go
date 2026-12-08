package main

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestUninstallComponent(t *testing.T) {
	extension := ""
	switch runtime.GOOS {
	case "linux", "darwin":
	case "windows":
		extension = ".exe"
	default:
		t.Skip("portable installers are unavailable on this platform")
	}
	binDir := filepath.Join(t.TempDir(), "portable bin")
	blocked := filepath.Join(binDir, "rdt-grpc"+extension)
	if err := os.MkdirAll(blocked, 0700); err != nil {
		t.Fatal(err)
	}
	adapter := filepath.Join(binDir, "rdt-mcp"+extension)
	notice := filepath.Join(binDir, "rdt-LICENSE.txt")
	project := filepath.Join(binDir, "compose.yaml")
	for _, path := range []string{adapter, notice, project} {
		if err := os.WriteFile(path, []byte("fixture\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}

	var output bytes.Buffer
	if err := run([]string{"uninstall", "rdt-mcp", "--bin-dir", binDir}, nil, &output); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(output.String(), "RDT uninstall complete") {
		t.Fatalf("expected the completion message, got %q", output.String())
	}
	if _, err := os.Stat(adapter); !os.IsNotExist(err) {
		t.Fatalf("expected the adapter to be removed, stat returned %v", err)
	}
	if err := run([]string{"uninstall", "rdt-grpc", "--bin-dir", binDir}, nil, &output); err == nil || !strings.Contains(err.Error(), blocked) {
		t.Fatalf("expected an error naming the blocked path %q, got %v", blocked, err)
	}
	if info, err := os.Stat(blocked); err != nil || !info.IsDir() {
		t.Fatalf("expected the blocked directory to remain, stat returned %v", err)
	}
	for _, path := range []string{notice, project} {
		if contents, err := os.ReadFile(path); err != nil || string(contents) != "fixture\n" {
			t.Fatalf("expected %q to be preserved, got %q and error %v", path, contents, err)
		}
	}
}
