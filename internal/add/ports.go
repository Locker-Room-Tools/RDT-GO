package add

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net"
	"slices"
	"strconv"

	"rdt/internal/diagnostics"
	"rdt/internal/preset"
)

// PortMapping describes the selected publication, including any change from the preset.
type PortMapping struct {
	Service   string `json:"service"`
	Host      string `json:"host,omitempty"`
	Protocol  string `json:"protocol"`
	Published uint16 `json:"published"`
	Target    uint32 `json:"target"`
	Previous  uint16 `json:"previous,omitempty"`
}

func (port PortMapping) String() string {
	host := port.Host
	if host == "" {
		host = "*"
	}
	mapping := func(number uint16) string {
		return fmt.Sprintf("%s → %s:%d/%s", net.JoinHostPort(host, strconv.Itoa(int(number))), port.Service, port.Target, port.Protocol)
	}
	switch {
	case port.Published == 0:
		return mapping(port.Previous) + " (publication disabled)"
	case port.Previous != 0:
		return fmt.Sprintf("%s (previous host port %d)", mapping(port.Published), port.Previous)
	default:
		return mapping(port.Published)
	}
}

// PortConflict carries the choices available to an interactive caller.
type PortConflict struct {
	Mapping    PortMapping
	Alternate  uint16
	Min, Max   uint16
	CanDisable bool
	reason     string
}

func (c *PortConflict) Error() string { return fmt.Sprintf("%s %s.", c.Mapping, c.reason) }

type portPlanner struct {
	project    map[diagnostics.PublishedEndpoint][]diagnostics.PublishedPort
	canModel   bool
	hostKnown  bool
	dockerHost string
	probe      func(context.Context, diagnostics.PublishedPort) error
	checked    []portCheck
	mappings   []PortMapping
	warnings   []string
}

type portCheck struct {
	port     diagnostics.PublishedPort
	verified bool
}

func (project composeProject) planPorts() *portPlanner {
	planner := &portPlanner{
		project: make(map[diagnostics.PublishedEndpoint][]diagnostics.PublishedPort),
		probe:   diagnostics.ProbePublishedPort,
	}
	data := project.target.data
	if root, err := parseMapping(data); root == nil && err == nil {
		data = []byte("services: {}\n")
	}
	model, err := project.model(data)
	if err != nil {
		return planner
	}
	planner.canModel = true
	services, _ := model["services"].(map[string]any)
	planner.reserve(configuredPorts(services))
	return planner
}

func (p *portPlanner) reserve(ports []configuredPort) {
	for _, entry := range ports {
		port := entry.PublishedPort
		p.project[port.Endpoint] = append(p.project[port.Endpoint], port)
	}
}

func (p *portPlanner) warn(message string) {
	if !slices.Contains(p.warnings, message) {
		p.warnings = append(p.warnings, message)
	}
}

func (p *portPlanner) conflict(port diagnostics.PublishedPort) (reason string, probeErr error) {
	for _, prior := range p.project[port.Endpoint] {
		if diagnostics.HostsOverlap(port.Host, prior.Host) {
			return "conflicts with " + prior.Location, nil
		}
	}
	if p.dockerHost != "" {
		err := p.probe(context.Background(), port)
		if diagnostics.AddressInUse(err) {
			return "is occupied on this machine", nil
		}
		return "", err
	}
	return "", nil
}

func (p *portPlanner) alternate(port diagnostics.PublishedPort, minPort, maxPort uint16) uint16 {
	if p.dockerHost == "" || !p.canModel {
		return 0
	}
	start := int(port.Endpoint.Port)
	// shortcut: search 100 nearby ports in each direction, expand if dense reservations are common.
	for offset := 1; offset <= 100; offset++ {
		for _, candidate := range [2]int{start + offset, start - offset} {
			if candidate < int(minPort) || candidate > int(maxPort) {
				continue
			}
			port.Endpoint.Port = uint16(candidate)
			if reason, err := p.conflict(port); reason == "" && err == nil {
				return port.Endpoint.Port
			}
		}
	}
	return 0
}

func fragmentPorts(compose []byte) ([]configuredPort, error) {
	root, err := validateFragment(compose)
	if err != nil {
		return nil, err
	}
	var model map[string]any
	if err := root.Decode(&model); err != nil {
		return nil, err
	}
	services, _ := model["services"].(map[string]any)
	return configuredPorts(services), nil
}

func (p *portPlanner) selectPort(loaded *preset.Loaded, overrides map[string]any, result preset.Result, auto bool, choice *uint16) (preset.Result, error) {
	// Local presets and multi-port configurations have no guaranteed mapping from port to publication.
	if !loaded.IsBuiltin() {
		return result, nil
	}
	ports, err := fragmentPorts(result.Compose)
	if err != nil {
		return result, safeComposeError(err, result.HasSecrets)
	}
	if len(ports) != 1 {
		return result, nil
	}
	port := ports[0]
	if port.service != loaded.ServiceName() || port.target == 0 || (loaded.ID() == "traefik" && port.target == 443) {
		return result, nil
	}
	parameters, err := loaded.Describe()
	if err != nil {
		return result, err
	}
	var portParam preset.ParameterInfo
	var canDisable bool
	for _, parameter := range parameters {
		switch parameter.Name {
		case "port":
			portParam = parameter
		case "publish":
			canDisable = parameter.Type == "boolean"
		}
	}
	if portParam.Type != "integer" || portParam.Secret || portParam.Min == nil || portParam.Max == nil {
		return result, nil
	}
	minimum, maximum := max(*portParam.Min, 1), min(*portParam.Max, 65535)
	if minimum > maximum {
		return result, nil
	}
	minPort, maxPort := uint16(minimum), uint16(maximum)
	original := port.Endpoint.Port
	mapping := PortMapping{Service: port.service, Protocol: port.Endpoint.Protocol, Published: original, Target: port.target}
	if port.Host.IsValid() {
		mapping.Host = port.Host.String()
	}
	if choice != nil {
		port.Endpoint.Port, mapping.Published = *choice, *choice
	}
	if mapping.Published == 0 && !canDisable {
		return result, errors.New("publication cannot be disabled for this preset")
	}
	if mapping.Published != 0 {
		if mapping.Published < minPort || mapping.Published > maxPort {
			return result, fmt.Errorf("enter a host port between %d and %d", minPort, maxPort)
		}
		if !p.hostKnown {
			p.dockerHost = diagnostics.LocalDockerEndpoint(context.Background(), "docker")
			p.hostKnown = true
		}
		if !p.canModel {
			p.warn("Project port checks skipped because the selected Compose files could not be modeled.")
		}
		reason, probeErr := p.conflict(port.PublishedPort)
		if reason != "" {
			conflict := &PortConflict{Mapping: mapping, Min: minPort, Max: maxPort, CanDisable: canDisable, reason: reason}
			if _, explicit := overrides["port"]; auto && (explicit || choice != nil) {
				return result, fmt.Errorf("%w Free the explicit port or supply a different one", conflict)
			}
			conflict.Alternate = p.alternate(port.PublishedPort, minPort, maxPort)
			if !auto {
				return result, conflict
			}
			if conflict.Alternate == 0 {
				return result, fmt.Errorf("%w No available alternate host port could be verified", conflict)
			}
			port.Endpoint.Port, mapping.Published = conflict.Alternate, conflict.Alternate
		}
		if p.dockerHost == "" {
			p.warn("Host port probes skipped because the Docker context is remote or could not be confirmed as local.")
		} else {
			p.checked = append(p.checked, portCheck{port: port.PublishedPort, verified: probeErr == nil})
			if probeErr != nil {
				p.warn(fmt.Sprintf("Could not probe %s on this machine.", mapping))
			}
		}
	}
	if mapping.Published != original {
		mapping.Previous = original
		updated := make(map[string]any, len(overrides)+1)
		maps.Copy(updated, overrides)
		if mapping.Published == 0 {
			updated["publish"] = false
		} else {
			updated["port"] = int64(mapping.Published)
		}
		result, err = loaded.Render(updated)
		if err != nil {
			return result, err
		}
	}
	p.mappings = append(p.mappings, mapping)
	return result, nil
}

func (p *portPlanner) recheck() error {
	if !p.hostKnown {
		return nil
	}
	if diagnostics.LocalDockerEndpoint(context.Background(), "docker") != p.dockerHost {
		return errors.New("the Docker endpoint changed after planning; build a new preview")
	}
	for _, check := range p.checked {
		port := check.port
		err := p.probe(context.Background(), port)
		if diagnostics.AddressInUse(err) || check.verified && err != nil {
			return fmt.Errorf("could not verify that host port %d/%s for %s is still available; build a new preview", port.Endpoint.Port, port.Endpoint.Protocol, port.Location)
		}
	}
	return nil
}
