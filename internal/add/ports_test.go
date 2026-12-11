package add

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"rdt/internal/diagnostics"
	"rdt/internal/preset"
)

func TestAutoPortProjectAndBatchReservations(t *testing.T) {
	t.Setenv("DOCKER_CONTEXT", "")
	t.Setenv("DOCKER_HOST", "unix:///rdt-test.sock")
	dir := t.TempDir()
	paths := ComposeFiles{Output: filepath.Join(dir, "override.yaml"), Base: filepath.Join(dir, "base.yaml")}
	writeFixture(t, paths.Base, "services: {existing: {image: alpine, ports: ['0.0.0.0:3306:80', '127.0.0.1:3307:80']}}\n")
	writeFixture(t, paths.Output, "services: {sidecar: {image: alpine, ports: ['127.0.0.1:3305:80']}}\n")

	requests := []PresetRequest{
		{ID: "mysql", Overrides: map[string]any{"publish": true}, AutoPort: true},
		{ID: "mariadb", Overrides: map[string]any{"publish": true}, AutoPort: true},
	}
	preview, err := RunBatch(paths, "", requests, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(preview.Ports) != len(requests) {
		t.Fatalf("want two selected mappings, got %+v", preview.Ports)
	}
	used := map[uint16]bool{3305: true, 3306: true, 3307: true}
	for i, port := range preview.Ports {
		if port.Service != requests[i].ID || used[port.Published] || port.Previous != uint16(3306+i) ||
			port.Host != "127.0.0.1" || port.Protocol != "tcp" || port.Target != 3306 {
			t.Errorf("unexpected publication %+v", port)
		}
		used[port.Published] = true
		rendered := fmt.Sprintf("127.0.0.1:%d:3306", port.Published)
		if !strings.Contains(preview.Diff, rendered) {
			t.Errorf("preview did not include %q", rendered)
		}
	}
	check, err := Run(paths, "mysql", "", map[string]any{"publish": true, "port": int64(3306)}, Options{AutoPort: true}, true)
	if err == nil || !strings.Contains(err.Error(), "explicit port") || check.Status != "" {
		t.Fatalf("explicit port should conflict without substitution: %+v, %v", check, err)
	}
}

func TestPortProbesAndConfirmedApply(t *testing.T) {
	t.Setenv("DOCKER_CONTEXT", "")
	t.Setenv("DOCKER_HOST", "unix:///rdt-test.sock")
	address := func(port uint16) string { return fmt.Sprintf("127.0.0.1:%d", port) }
	listener, err := net.Listen("tcp4", address(0))
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	port := uint16(listener.Addr().(*net.TCPAddr).Port)
	overrides := map[string]any{"port": int64(port)}
	loaded, err := preset.Load("postgres", "")
	if err != nil {
		t.Fatal(err)
	}
	defer loaded.Close()
	paths := ComposeFiles{Output: filepath.Join(t.TempDir(), "compose.yaml")}
	confirm := func(ChangeResult) (bool, error) {
		t.Fatal("a conflicting port should not reach confirmation")
		return false, nil
	}
	result, err := RunConfirmed(paths, loaded, overrides, Options{}, confirm)
	var conflict *PortConflict
	if !errors.As(err, &conflict) || conflict.Mapping.Published != port || conflict.Alternate == 0 || !conflict.CanDisable || result.Status != "" {
		t.Fatalf("expected a host conflict with choices, got %+v, %v", result, err)
	}
	alternate := conflict.Alternate
	result, err = RunConfirmed(paths, loaded, overrides, Options{PortChoice: &alternate}, func(plan ChangeResult) (bool, error) {
		if len(plan.Ports) != 1 || plan.Ports[0].Published != alternate || plan.Ports[0].Previous != port {
			t.Fatalf("unexpected preview %+v", plan.Ports)
		}
		return false, nil
	})
	if err != nil || result.Status != Planned {
		t.Fatalf("canceled plan returned %+v, %v", result, err)
	}
	if err := listener.Close(); err != nil {
		t.Fatal(err)
	}
	var newListener net.Listener
	t.Cleanup(func() {
		if newListener != nil {
			newListener.Close()
		}
	})
	result, err = RunConfirmed(paths, loaded, overrides, Options{}, func(plan ChangeResult) (bool, error) {
		if len(plan.Ports) != 1 || plan.Ports[0].Published != port || len(plan.PortWarnings) != 0 {
			t.Fatalf("expected available planned port, got %+v", plan)
		}
		newListener, err = net.Listen("tcp4", address(port))
		if err != nil {
			t.Fatal(err)
		}
		return true, nil
	})
	if err == nil || !strings.Contains(err.Error(), "still available") || result.Status != "" {
		t.Fatalf("apply should stop after the port was taken, got %+v, %v", result, err)
	}
	if _, err := os.Stat(paths.Output); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("plans wrote Compose even though they were canceled or stale: %v", err)
	}
}

func TestPortProbeSkippedAndNoCandidate(t *testing.T) {
	loaded, err := preset.Load("postgres", "")
	if err != nil {
		t.Fatal(err)
	}
	defer loaded.Close()
	fragment, err := loaded.Render(nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Run("remote", func(t *testing.T) {
		t.Setenv("DOCKER_CONTEXT", "")
		t.Setenv("DOCKER_HOST", "tcp://example.invalid:2376")
		paths := ComposeFiles{Output: filepath.Join(t.TempDir(), "compose.yaml")}
		change, err := Run(paths, "postgres", "", nil, Options{AutoPort: true}, true)
		if err != nil || len(change.PortWarnings) != 1 || !strings.Contains(change.PortWarnings[0], "remote") ||
			len(change.Ports) != 1 || change.Ports[0].Published != 5432 {
			t.Fatalf("expected skipped remote probe and default publication, got %+v, %v", change, err)
		}
	})
	t.Run("probe unavailable", func(t *testing.T) {
		planner := &portPlanner{
			canModel: true, hostKnown: true, dockerHost: "unix:///rdt-test.sock",
			probe: func(context.Context, diagnostics.PublishedPort) error { return syscall.EADDRNOTAVAIL },
		}
		if _, err := planner.selectPort(loaded, nil, fragment, true, nil); err != nil ||
			len(planner.warnings) != 1 || !strings.Contains(planner.warnings[0], "Could not probe") {
			t.Fatalf("expected a skipped probe, got %v, %v", planner.warnings, err)
		}
	})
	t.Run("all alternates occupied", func(t *testing.T) {
		planner := &portPlanner{
			canModel: true, hostKnown: true, dockerHost: "unix:///rdt-test.sock",
			probe: func(context.Context, diagnostics.PublishedPort) error { return syscall.EADDRINUSE },
		}
		if _, err := planner.selectPort(loaded, nil, fragment, true, nil); err == nil ||
			!strings.Contains(err.Error(), "No available alternate") {
			t.Fatalf("expected no verified alternate, got %v", err)
		}
	})
}
