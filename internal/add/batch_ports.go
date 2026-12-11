package add

import (
	"fmt"
	"maps"
	"slices"
	"strconv"

	"github.com/compose-spec/compose-go/v2/types"
	"go.yaml.in/yaml/v3"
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
		publishedPort
		added bool
	}
	byEndpoint := make(map[publishedEndpoint][]servicePort)
	for _, entry := range configuredPorts(services) {
		port := entry.publishedPort
		_, isAdded := added[entry.service]
		for _, prior := range byEndpoint[port.endpoint] {
			if (isAdded || prior.added) && hostsOverlap(port.host, prior.host) {
				return fmt.Errorf("fixed published port %d/%s in %s conflicts with %s", port.endpoint.port, port.endpoint.protocol, port.location, prior.location)
			}
		}
		byEndpoint[port.endpoint] = append(byEndpoint[port.endpoint], servicePort{port, isAdded})
	}
	return nil
}

type configuredPort struct {
	publishedPort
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
				if port, ok := fixedPublishedPort(config, location); ok {
					fixed = append(fixed, configuredPort{port, name, config.Target})
				}
			}
		}
	}
	return fixed
}

func batchPortConfigs(entry any) []diagnosticPort {
	switch value := entry.(type) {
	case string:
		// The Compose loader can leave a list in short syntax when interpolation is skipped.
		ports, _ := types.ParsePortConfig(value)
		configs := make([]diagnosticPort, 0, len(ports))
		for _, port := range ports {
			configs = append(configs, diagnosticPort{Published: port.Published, HostIP: port.HostIP, Protocol: port.Protocol, Target: port.Target})
		}
		return configs
	case map[string]any:
		host, _ := value["host_ip"].(string)
		protocol, _ := value["protocol"].(string)
		target, _ := strconv.ParseUint(fmt.Sprint(value["target"]), 10, 16)
		return []diagnosticPort{{Published: fmt.Sprint(value["published"]), HostIP: host, Protocol: protocol, Target: uint32(target)}}
	default:
		return nil
	}
}
