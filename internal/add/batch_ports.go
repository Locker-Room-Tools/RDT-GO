package add

import (
	"fmt"
	"maps"
	"slices"
	"strconv"

	"github.com/compose-spec/compose-go/v2/types"
	"go.yaml.in/yaml/v3"

	"rdt/internal/diagnostics"
)

func (project composeProject) checkBatchPorts(merged []byte, incoming *yaml.Node) error {
	var added map[string]any
	if err := incoming.Decode(&added); err != nil {
		return err
	}
	model, err := project.model(merged)
	services, _ := model["services"].(map[string]any)
	// If existing Compose cannot be modeled, still check ports within the batch.
	if err != nil {
		services = added
	}
	type servicePort struct {
		diagnostics.PublishedPort
		added bool
	}
	byEndpoint := make(map[diagnostics.PublishedEndpoint][]servicePort)
	for _, entry := range configuredPorts(services) {
		port := entry.PublishedPort
		_, isAdded := added[entry.service]
		for _, prior := range byEndpoint[port.Endpoint] {
			if (isAdded || prior.added) && diagnostics.HostsOverlap(port.Host, prior.Host) {
				return &Conflict{
					Message: fmt.Sprintf("fixed published port %d/%s in %s conflicts with %s", port.Endpoint.Port, port.Endpoint.Protocol, port.Location, prior.Location),
					Hint:    "Choose distinct host ports. For built-in presets with default ports, try rdt add with --auto-port.",
				}
			}
		}
		byEndpoint[port.Endpoint] = append(byEndpoint[port.Endpoint], servicePort{port, isAdded})
	}
	return nil
}

type configuredPort struct {
	diagnostics.PublishedPort
	service string
	target  uint32
}

func configuredPorts(services map[string]any) []configuredPort {
	var fixed []configuredPort
	for _, name := range slices.Sorted(maps.Keys(services)) {
		service, _ := services[name].(map[string]any)
		ports, _ := service["ports"].([]any)
		for i, entry := range ports {
			location := fmt.Sprintf("services.%q.ports[%d]", name, i+1)
			for _, config := range batchPortConfigs(entry) {
				if port, ok := diagnostics.ParseFixedPublishedPort(config.Published, config.HostIP, config.Protocol, location); ok {
					fixed = append(fixed, configuredPort{port, name, config.Target})
				}
			}
		}
	}
	return fixed
}

func batchPortConfigs(entry any) []types.ServicePortConfig {
	switch value := entry.(type) {
	case string:
		// The Compose loader can leave a list in short syntax when interpolation is skipped.
		ports, _ := types.ParsePortConfig(value)
		configs := make([]types.ServicePortConfig, 0, len(ports))
		for _, port := range ports {
			configs = append(configs, types.ServicePortConfig{Published: port.Published, HostIP: port.HostIP, Protocol: port.Protocol, Target: port.Target})
		}
		return configs
	case map[string]any:
		host, _ := value["host_ip"].(string)
		protocol, _ := value["protocol"].(string)
		target, _ := strconv.ParseUint(fmt.Sprint(value["target"]), 10, 16)
		return []types.ServicePortConfig{{Published: fmt.Sprint(value["published"]), HostIP: host, Protocol: protocol, Target: uint32(target)}}
	default:
		return nil
	}
}
