// Package diagnostics checks Compose configuration and runtime readiness.
package diagnostics

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"slices"
	"strings"
	"time"

	"rdt/internal/projecterror"
)

type DiagnosticStatus string

const (
	DiagnosticPassed  DiagnosticStatus  = "passed"
	DiagnosticFailed  DiagnosticStatus  = "failed"
	DiagnosticSkipped DiagnosticStatus  = "skipped"
	DiagnosticFailure projecterror.Kind = "diagnostics_failed"
)

// DiagnosticCheck reports readiness without displaying resolved Compose values.
type DiagnosticCheck struct {
	Name     string           `json:"name"`
	Status   DiagnosticStatus `json:"status"`
	Message  string           `json:"message"`
	Findings []string         `json:"findings,omitempty"`
}

type diagnosticService struct {
	Ports   []diagnosticPort `json:"ports"`
	Volumes []struct {
		Type   string `json:"type"`
		Source string `json:"source"`
	} `json:"volumes"`
}

// DiagnoseCompose checks Docker and the local inputs needed to start a Compose project.
func DiagnoseCompose(ctx context.Context, files []string, envFile string) ([]DiagnosticCheck, error) {
	if len(files) == 0 || slices.Contains(files, "") {
		return nil, &projecterror.Error{Kind: projecterror.InvalidArguments, Err: errors.New("compose diagnose requires one or more non-empty -f paths")}
	}
	docker, _ := exec.LookPath("docker")
	daemon := diagnoseDaemon(ctx, docker, "")
	model, modelCheck := loadDiagnosticModel(ctx, docker, files, envFile)
	checks := []DiagnosticCheck{daemon, modelCheck}
	if modelCheck.Status != DiagnosticPassed {
		for _, name := range []string{"published_ports", "host_ports", "bind_mounts"} {
			checks = append(checks, DiagnosticCheck{Name: name, Status: DiagnosticSkipped, Message: "The Compose model is unavailable."})
		}
	} else {
		ports, projectCheck := diagnosePublishedPorts(model)
		checks = append(checks, projectCheck, diagnoseHostPorts(ctx, docker, ports), diagnoseBindMounts(model))
	}
	for _, check := range checks {
		if check.Status == DiagnosticFailed {
			return checks, &projecterror.Error{Kind: DiagnosticFailure, Err: errors.New("one or more project diagnostics failed")}
		}
	}
	return checks, nil
}

func diagnoseDaemon(ctx context.Context, docker, host string) DiagnosticCheck {
	check := DiagnosticCheck{Name: "docker_daemon", Status: DiagnosticFailed, Message: "Docker CLI is unavailable."}
	if docker == "" {
		return check
	}
	probe, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	args := []string{"info", "--format", "{{.ServerVersion}}"}
	if host != "" {
		args = append([]string{"--host", host}, args...)
	}
	cmd := exec.CommandContext(probe, docker, args...)
	if host != "" {
		cmd.Env = append(os.Environ(), "DOCKER_CONTEXT=")
	}
	cmd.WaitDelay = 2 * time.Second
	if err := cmd.Run(); err != nil {
		check.Message = "Docker did not reach the daemon."
		return check
	}
	check.Status, check.Message = DiagnosticPassed, "Docker daemon is reachable."
	return check
}

// ProbeProjectDockerDaemon checks a local Docker endpoint without loading Compose.
func ProbeProjectDockerDaemon(ctx context.Context) DiagnosticCheck {
	check := DiagnosticCheck{Name: "docker_daemon", Status: DiagnosticSkipped, Message: "Docker CLI is unavailable."}
	docker, err := exec.LookPath("docker")
	if err != nil {
		return check
	}
	probe, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	host := LocalDockerEndpoint(probe, docker)
	if host == "" {
		check.Message = "A local Docker endpoint could not be verified."
		return check
	}
	return diagnoseDaemon(probe, docker, host)
}

func loadDiagnosticModel(ctx context.Context, docker string, files []string, envFile string) (map[string]diagnosticService, DiagnosticCheck) {
	check := DiagnosticCheck{Name: "compose_model", Status: DiagnosticFailed}
	var args []string
	for i, path := range files {
		if !IsRegularFile(path) {
			check.Message = fmt.Sprintf("Compose input %d must be a readable local regular file.", i+1)
			return nil, check
		}
		args = append(args, "--file="+path)
	}
	if envFile != "" {
		if !IsRegularFile(envFile) {
			check.Message = "The environment input must be a readable local regular file."
			return nil, check
		}
		args = append(args, "--env-file="+envFile)
	}
	if docker == "" {
		check.Status, check.Message = DiagnosticSkipped, "Docker CLI is unavailable."
		return nil, check
	}

	cmd := composeCommand(ctx, docker, append(args, "config", "--format", "json", "--no-env-resolution")...)
	cmd.Stderr = io.Discard
	data, err := cmd.Output()
	var model struct {
		Services map[string]diagnosticService `json:"services"`
	}
	if err != nil || json.Unmarshal(data, &model) != nil || model.Services == nil {
		check.Message = "Docker Compose could not resolve the model. Run rdt compose check for validation details."
		return nil, check
	}
	check.Status, check.Message = DiagnosticPassed, "Resolved the selected Compose files."
	return model.Services, check
}

func diagnoseBindMounts(services map[string]diagnosticService) DiagnosticCheck {
	check := DiagnosticCheck{Name: "bind_mounts", Status: DiagnosticPassed, Message: "Bind mount sources are available on this machine."}
	for _, name := range slices.Sorted(maps.Keys(services)) {
		for i, volume := range services[name].Volumes {
			if volume.Type != "bind" {
				continue
			}
			if _, err := os.Stat(volume.Source); err != nil {
				check.Findings = append(check.Findings, fmt.Sprintf("services.%q.volumes[%d] has a missing or inaccessible bind source.", name, i+1))
			}
		}
	}
	if len(check.Findings) != 0 {
		check.Status, check.Message = DiagnosticFailed, "Some bind mount sources are unavailable."
	}
	return check
}

// LocalDockerEndpoint returns the selected endpoint when it uses a local socket.
func LocalDockerEndpoint(ctx context.Context, docker string) string {
	host, err := selectedDockerEndpoint(ctx, docker)
	if err != nil || !isLocalDockerEndpoint(host) {
		return ""
	}
	return host
}

func selectedDockerEndpoint(ctx context.Context, docker string) (string, error) {
	if os.Getenv("DOCKER_CONTEXT") == "" {
		if host := os.Getenv("DOCKER_HOST"); host != "" {
			return host, nil
		}
	}
	probe, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(probe, docker, "context", "inspect", "--format", "{{.Endpoints.docker.Host}}")
	cmd.WaitDelay = 2 * time.Second
	data, err := readDockerOutput(cmd, 4*1024)
	return strings.TrimSpace(string(data)), err
}

func isLocalDockerEndpoint(host string) bool {
	return strings.HasPrefix(host, "unix://") || strings.HasPrefix(host, "npipe:////./")
}
