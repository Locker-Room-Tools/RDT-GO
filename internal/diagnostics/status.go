package diagnostics

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
)

const composeStatusOutputLimit = 1024 * 1024

type ComposeStatus struct {
	Status   string          `json:"status"`
	Services []ServiceStatus `json:"services"`
}

type ServiceStatus struct {
	Name       string            `json:"name"`
	State      string            `json:"state"`
	Containers []ContainerStatus `json:"containers"`
}

type ContainerStatus struct {
	Name   string                `json:"name"`
	State  string                `json:"state"`
	Health string                `json:"health"`
	Ports  []PublishedPortStatus `json:"ports"`
}

type PublishedPortStatus struct {
	HostIP    string `json:"host_ip"`
	Published uint16 `json:"published"`
	Target    uint16 `json:"target"`
	Protocol  string `json:"protocol"`
}

// ReadComposeStatus reports the selected project's containers on a local Docker endpoint.
func ReadComposeStatus(ctx context.Context, files []string, projectName string) (ComposeStatus, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()

	var args []string
	if projectName != "" {
		args = append(args, "--project-name="+projectName)
	}
	for _, path := range files {
		localPath, err := filepath.Abs(path)
		if path == "" || err != nil || !IsRegularFile(localPath) {
			return composeStatusFailure("model_unavailable", "Compose inputs must be local regular files.")
		}
		args = append(args, "--file="+localPath)
	}
	if len(files) == 0 {
		return composeStatusFailure("model_unavailable", "Select one or more Compose files with -f.")
	}
	docker, err := exec.LookPath("docker")
	if err != nil {
		return composeStatusFailure("daemon_unavailable", "Docker CLI is unavailable.")
	}
	host, err := selectedDockerEndpoint(ctx, docker)
	if err != nil || host == "" {
		return composeStatusFailure("context_unavailable", "The Docker context could not be resolved.")
	}
	if !isLocalDockerEndpoint(host) {
		return composeStatusFailure("remote_context", "Compose status requires a local Docker endpoint.")
	}
	if daemon := diagnoseDaemon(ctx, docker, host); daemon.Status != DiagnosticPassed {
		return composeStatusFailure("daemon_unavailable", "Docker did not reach the local daemon.")
	}

	services, err := queryComposeStatus(ctx, docker, host, args, "config", "--services", "--no-env-resolution")
	if err != nil {
		return composeStatusFailure("model_unavailable", "Docker Compose could not list services for the selected files.")
	}
	containers, err := queryComposeStatus(ctx, docker, host, args, "ps", "--all", "--orphans=false", "--format", "json")
	if err != nil {
		return composeStatusFailure("query_failed", "Docker Compose could not list containers for the selected project.")
	}
	result, err := parseComposeStatus(services, containers)
	if err != nil {
		return composeStatusFailure("query_failed", "Docker Compose returned an invalid status response.")
	}
	return result, nil
}

func composeStatusFailure(kind, message string) (ComposeStatus, error) {
	return ComposeStatus{Status: kind, Services: []ServiceStatus{}}, errors.New(message)
}

func queryComposeStatus(ctx context.Context, docker, host string, args []string, query ...string) ([]byte, error) {
	cmd := composeCommand(ctx, docker, append(slices.Clone(args), query...)...)
	cmd.Args = slices.Insert(cmd.Args, 1, "--host="+host)
	cmd.Env = append(os.Environ(), "DOCKER_CONTEXT=")
	return readDockerOutput(cmd, composeStatusOutputLimit)
}

type dockerOutputBuffer struct {
	data  bytes.Buffer
	limit int
}

func (b *dockerOutputBuffer) Write(data []byte) (int, error) {
	if len(data) > b.limit-b.data.Len() {
		return 0, errors.New("output from Docker exceeded its limit")
	}
	return b.data.Write(data)
}

func readDockerOutput(cmd *exec.Cmd, limit int) ([]byte, error) {
	output := dockerOutputBuffer{limit: limit}
	cmd.Stdout, cmd.Stderr = &output, io.Discard
	if err := cmd.Run(); err != nil {
		return nil, err
	}
	return output.data.Bytes(), nil
}

type composeContainer struct {
	Name       string
	Service    string
	State      string
	Health     string
	Publishers []struct {
		URL           string
		PublishedPort uint16
		TargetPort    uint16
		Protocol      string
	}
}

var composeStatusName = regexp.MustCompile(`^[a-zA-Z0-9._-]+$`)

func parseComposeStatus(services, containers []byte) (ComposeStatus, error) {
	project := make(map[string][]ContainerStatus)
	for line := range strings.Lines(string(services)) {
		name := strings.TrimSpace(line)
		if name == "" {
			continue
		}
		if !composeStatusName.MatchString(name) {
			return ComposeStatus{}, errors.New("invalid Compose service name")
		}
		project[name] = []ContainerStatus{}
	}
	if err := collectContainerStatus(project, containers); err != nil {
		return ComposeStatus{}, err
	}
	result := ComposeStatus{Status: "available", Services: make([]ServiceStatus, 0, len(project))}
	for _, name := range slices.Sorted(maps.Keys(project)) {
		instances := project[name]
		slices.SortFunc(instances, func(a, b ContainerStatus) int { return cmp.Compare(a.Name, b.Name) })
		result.Services = append(result.Services, ServiceStatus{Name: name, State: serviceState(instances), Containers: instances})
	}
	return result, nil
}

func collectContainerStatus(project map[string][]ContainerStatus, data []byte) error {
	data = bytes.TrimSpace(data)
	var rows []composeContainer
	if bytes.HasPrefix(data, []byte("[")) {
		if err := json.Unmarshal(data, &rows); err != nil {
			return err
		}
	} else {
		decoder := json.NewDecoder(bytes.NewReader(data))
		for {
			var row composeContainer
			err := decoder.Decode(&row)
			if err == io.EOF {
				break
			}
			if err != nil {
				return err
			}
			rows = append(rows, row)
		}
	}
	for _, row := range rows {
		if row.Service == "" {
			return errors.New("missing Compose service name in status response")
		}
		if instances, belongs := project[row.Service]; belongs {
			if !composeStatusName.MatchString(row.Name) {
				return errors.New("invalid Compose container name")
			}
			project[row.Service] = append(instances, row.status())
		}
	}
	return nil
}

func (row composeContainer) status() ContainerStatus {
	result := ContainerStatus{Name: row.Name, State: "unknown", Health: "unknown", Ports: []PublishedPortStatus{}}
	switch row.State {
	case "created", "running", "paused", "restarting", "removing", "exited", "dead":
		result.State = row.State
	}
	switch row.Health {
	case "", "none":
		result.Health = "none"
	case "healthy", "unhealthy", "starting":
		result.Health = row.Health
	}
	for _, port := range row.Publishers {
		if port.PublishedPort == 0 || port.TargetPort == 0 {
			continue
		}
		switch port.Protocol {
		case "tcp", "udp", "sctp":
			ip, err := netip.ParseAddr(port.URL)
			if port.URL == "" || (err == nil && ip.Zone() == "") {
				result.Ports = append(result.Ports, PublishedPortStatus{
					HostIP: port.URL, Published: port.PublishedPort, Target: port.TargetPort, Protocol: port.Protocol,
				})
			}
		}
	}
	slices.SortFunc(result.Ports, func(a, b PublishedPortStatus) int {
		return cmp.Or(cmp.Compare(a.Published, b.Published), cmp.Compare(a.HostIP, b.HostIP),
			cmp.Compare(a.Target, b.Target), cmp.Compare(a.Protocol, b.Protocol))
	})
	return result
}

func serviceState(containers []ContainerStatus) string {
	if len(containers) == 0 {
		return "absent"
	}
	state := aggregateState(containers[0].State)
	for _, container := range containers[1:] {
		if aggregateState(container.State) != state {
			return "mixed"
		}
	}
	return state
}

func aggregateState(state string) string {
	switch state {
	case "created", "dead", "exited":
		return "stopped"
	default:
		return state
	}
}
