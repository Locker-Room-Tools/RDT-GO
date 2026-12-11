package preset

import (
	"net"
	"strings"

	"go.yaml.in/yaml/v3"
)

// Metadata describes the default settings shown in the preset catalog.
type Metadata struct {
	ID          string `json:"id"`
	Category    string `json:"category"`
	Image       string `json:"image"`
	Ports       string `json:"ports"`
	Healthcheck string `json:"healthcheck"`
}

const unavailable = "unavailable"

// DescribeMetadata reads a preset without requiring parameter values.
func DescribeMetadata(id, dir string) Metadata {
	metadata := Metadata{ID: id, Category: unavailable, Image: unavailable, Ports: unavailable, Healthcheck: unavailable}
	preset, err := Load(id, dir)
	if err != nil {
		return metadata
	}
	defer preset.Close()

	if category := strings.TrimSpace(preset.config.Category); category != "" {
		metadata.Category = category
	}
	rendered, err := preset.Render(nil)
	if err != nil || rendered.HasSecrets {
		return metadata
	}

	var compose struct {
		Services map[string]struct {
			Image       string      `yaml:"image"`
			Ports       []yaml.Node `yaml:"ports"`
			Healthcheck *struct {
				Disable bool      `yaml:"disable"`
				Test    yaml.Node `yaml:"test"`
			} `yaml:"healthcheck"`
		} `yaml:"services"`
	}
	if err := yaml.Unmarshal(rendered.Compose, &compose); err != nil || len(compose.Services) != 1 {
		return metadata
	}
	for _, service := range compose.Services {
		if service.Image != "" {
			metadata.Image = service.Image
		}
		metadata.Ports = "none"
		if len(service.Ports) > 0 {
			ports := make([]string, 0, len(service.Ports))
			for _, port := range service.Ports {
				ports = append(ports, describePort(port))
			}
			metadata.Ports = strings.Join(ports, ", ")
		}
		metadata.Healthcheck = "no"
		if check := service.Healthcheck; check != nil && !check.Disable {
			var test []string
			if err := check.Test.Decode(&test); err != nil || len(test) == 0 || test[0] != "NONE" {
				metadata.Healthcheck = "yes"
			}
		}
	}
	return metadata
}

func describePort(port yaml.Node) string {
	if port.Kind == yaml.AliasNode {
		port = *port.Alias
	}
	switch port.Kind {
	case yaml.ScalarNode:
		return port.Value
	case yaml.MappingNode:
		var mapping struct {
			HostIP    string `yaml:"host_ip"`
			Published string `yaml:"published"`
			Target    string `yaml:"target"`
			Protocol  string `yaml:"protocol"`
		}
		if err := port.Decode(&mapping); err != nil || mapping.Target == "" {
			return unavailable
		}
		address := mapping.Target
		switch {
		case mapping.HostIP != "":
			address = net.JoinHostPort(mapping.HostIP, mapping.Published) + ":" + address
		case mapping.Published != "":
			address = mapping.Published + ":" + address
		}
		if mapping.Protocol != "" {
			address += "/" + mapping.Protocol
		}
		return address
	default:
		return unavailable
	}
}
