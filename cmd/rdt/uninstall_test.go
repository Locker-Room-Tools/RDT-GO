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

func TestUninstallReleaseContract(t *testing.T) {
	switch runtime.GOOS {
	case "linux", "darwin", "windows":
	default:
		t.Skip("portable installers are unavailable on this platform")
	}
	releaseContract, err := os.ReadFile(filepath.Join("..", "..", "api", "rdt", "v1", "rdt.proto"))
	if err != nil {
		t.Fatal(err)
	}
	for _, modified := range []bool{false, true} {
		dir := t.TempDir()
		path := filepath.Join(dir, "rdt.proto")
		contents := releaseContract
		if modified {
			contents = append(bytes.Clone(releaseContract), []byte("\n// Local additions.\n")...)
		}
		if err := os.WriteFile(path, contents, 0o600); err != nil {
			t.Fatal(err)
		}
		var output bytes.Buffer
		err := run([]string{"uninstall", "rdt-grpc", "--bin-dir", dir}, nil, &output)
		if modified {
			if err == nil || !strings.Contains(strings.ToLower(err.Error()), "expected an unmodified rdt release contract") {
				t.Fatalf("expected a refusal for the modified contract, got %v", err)
			}
			if got, err := os.ReadFile(path); err != nil || !bytes.Equal(got, contents) {
				t.Fatalf("uninstall changed the modified contract: %v", err)
			}
		} else {
			if err != nil {
				t.Fatalf("uninstall refused the packaged contract: %v", err)
			}
			if _, err := os.Stat(path); !os.IsNotExist(err) {
				t.Fatalf("expected the packaged contract to be removed, stat returned %v", err)
			}
		}
	}
}
