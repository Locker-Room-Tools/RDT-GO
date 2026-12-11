package add

import (
	"slices"
	"strings"

	"github.com/compose-spec/compose-go/v2/types"
	"go.yaml.in/yaml/v3"
)

type lintPort struct {
	publishedPort
	service string
	target  uint32
	node    *yaml.Node
}

func (lint *composeLinter) checkPorts(fields map[string]*yaml.Node, service string) {
	node := fields["ports"]
	if node == nil {
		return
	}
	if profiles := fields["profiles"]; profiles != nil && (profiles.Kind != yaml.SequenceNode || len(profiles.Content) > 0) {
		lint.skip(node, "Port overlap checks were skipped for a service with profiles.")
		return
	}
	if mode := fields["network_mode"]; mode != nil && (!lintString(mode) || mode.Value != "bridge") {
		lint.skip(node, "Port overlap checks were skipped for a custom network mode.")
		return
	}
	if node.Kind != yaml.SequenceNode {
		lint.skip(node, "The ports field cannot be read statically.")
		return
	}
	for _, entry := range node.Content {
		configs, ok := lintPortConfigs(entry)
		if !ok {
			lint.skip(entry, "A port declaration cannot be read statically.")
			continue
		}
		var conflict *yaml.Node
		for _, config := range configs {
			if config.Published == "" || config.Published == "0" {
				continue
			}
			port, ok := fixedPublishedPort(diagnosticPort{Published: config.Published, HostIP: config.HostIP, Protocol: config.Protocol}, "")
			if !ok || config.Target == 0 || config.Target > 65535 {
				lint.skip(entry, "Port overlap checks require a fixed TCP or UDP publication with a literal host address.")
				continue
			}

			for _, prior := range lint.ports[port.endpoint] {
				if service == prior.service && config.Target == prior.target && port.host == prior.host {
					// Compose deduplicates entries with identical binding and target keys.
					continue
				}
				if prior.node != entry && conflict == nil && hostsOverlap(port.host, prior.host) {
					conflict = prior.node
				}
			}
			lint.ports[port.endpoint] = append(lint.ports[port.endpoint], lintPort{port, service, config.Target, entry})
		}
		if conflict != nil {
			location := lint.location(conflict)
			lint.add(entry, "error", "overlapping_port", "A fixed published port overlaps another declaration.")
			lint.findings[len(lint.findings)-1].Related = &location
		}
	}
}

func lintPortConfigs(node *yaml.Node) ([]types.ServicePortConfig, bool) {
	switch node.Kind {
	case yaml.ScalarNode:
		if !lintString(node) && node.Tag != "!!int" {
			return nil, false
		}
		ports, err := types.ParsePortConfig(node.Value)
		return ports, err == nil
	case yaml.MappingNode:
		for entry := range slices.Chunk(node.Content, 2) {
			if !lintString(entry[0]) {
				return nil, false
			}
			switch entry[0].Value {
			case "host_ip", "mode", "protocol", "published", "target":
				if entry[1].Kind != yaml.ScalarNode || strings.Contains(entry[1].Value, "$") {
					return nil, false
				}
			}
		}
		var port types.ServicePortConfig
		if node.Decode(&port) != nil || (port.Mode != "" && port.Mode != "host" && port.Mode != "ingress") {
			return nil, false
		}
		return []types.ServicePortConfig{port}, true
	default:
		return nil, false
	}
}
